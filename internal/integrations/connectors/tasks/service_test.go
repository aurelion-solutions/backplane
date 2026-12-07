// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/google/uuid"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/nacl/box"
)

var testNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

var centerKey = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x42}, ed25519.SeedSize))

// memRepo keeps tasks and results in memory, with the rules the
// Postgres repository holds in SQL.
type memRepo struct {
	tasks   map[uuid.UUID]*Task
	results []*Result
	runs    []*Run
}

func (r *memRepo) Insert(_ context.Context, t *Task, awaited []string) error {
	r.tasks[t.ID] = t
	for _, instance := range awaited {
		r.runs = append(r.runs, &Run{TaskID: t.ID, Instance: instance, Status: StatusSent})
	}
	return nil
}

// run is the instance's run of the task, made if nobody waited for it.
func (r *memRepo) run(taskID uuid.UUID, instance string) *Run {
	for _, n := range r.runs {
		if n.TaskID == taskID && n.Instance == instance {
			return n
		}
	}
	n := &Run{TaskID: taskID, Instance: instance, Status: StatusSent}
	r.runs = append(r.runs, n)
	return n
}

func (r *memRepo) settle(t *Task, now time.Time) {
	runs, _ := r.Runs(context.Background(), t.ID)
	if status, message, ended := Settle(t, runs, now); ended {
		t.Status, t.ErrorMessage, t.FinishedAt = status, message, now
	}
}

func (r *memRepo) Runs(_ context.Context, taskID uuid.UUID) ([]*Run, error) {
	out := []*Run{}
	for _, n := range r.runs {
		if n.TaskID == taskID {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Instance < out[j].Instance })
	return out, nil
}

func (r *memRepo) SettleOverdue(_ context.Context, now time.Time) error {
	for _, t := range r.tasks {
		r.settle(t, now)
	}
	return nil
}
func (r *memRepo) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := r.tasks[id]; !ok {
		return ErrTaskNotFound
	}
	delete(r.tasks, id)
	return nil
}
func (r *memRepo) Get(_ context.Context, id uuid.UUID) (*Task, error) {
	if t, ok := r.tasks[id]; ok {
		return t, nil
	}
	return nil, ErrTaskNotFound
}
func (r *memRepo) List(_ context.Context, f ListFilter) ([]*Task, error) {
	out := []*Task{}
	for _, t := range r.tasks {
		if f.Connector != "" && t.Connector != f.Connector {
			continue
		}
		if !f.EndedSince.IsZero() && (t.FinishedAt.IsZero() || t.FinishedAt.Before(f.EndedSince)) {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if !f.EndedSince.IsZero() && !out[i].FinishedAt.Equal(out[j].FinishedAt) {
			return out[i].FinishedAt.Before(out[j].FinishedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}
func (r *memRepo) Results(_ context.Context, taskID uuid.UUID) ([]*Result, error) {
	out := []*Result{}
	for _, res := range r.results {
		if res.TaskID == taskID {
			out = append(out, res)
		}
	}
	return out, nil
}
func (r *memRepo) MarkTaken(_ context.Context, task *Task, instance string, at time.Time) error {
	if t := r.tasks[task.ID]; t != nil && t.Status == StatusSent {
		t.Status, t.Instance, t.TakenAt = StatusTaken, instance, at
	}
	if n := r.run(task.ID, instance); task.EveryInstance && n.Status == StatusSent {
		n.Status, n.TakenAt = StatusTaken, at
	}
	return nil
}
func (r *memRepo) AddResult(_ context.Context, task *Task, res *Result) error {
	for _, kept := range r.results {
		if kept.ID == res.ID {
			return nil
		}
	}
	r.results = append(r.results, res)
	if task.EveryInstance {
		if n := r.run(res.TaskID, res.Instance); res.Final() && (n.Status == StatusSent || n.Status == StatusTaken) {
			n.Status, n.FinishedAt = res.Status, res.ReceivedAt
			r.settle(r.tasks[res.TaskID], res.ReceivedAt)
		}
		return nil
	}
	if t := r.tasks[res.TaskID]; t != nil && res.Final() && t.Open() {
		t.Status, t.ErrorCode, t.ErrorMessage, t.FinishedAt = res.Status, res.ErrorCode, res.ErrorMessage, res.ReceivedAt
	}
	return nil
}

// registry is the connector registry as the service sees it: who is
// registered, and which instances of each are alive.
type registry struct {
	rows  map[string]*connectors.ConnectorInstance
	alive map[string][]string
}

func (r registry) List(_ context.Context) ([]*connectors.ConnectorInstance, error) {
	out := make([]*connectors.ConnectorInstance, 0, len(r.rows))
	for _, inst := range r.rows {
		out = append(out, inst)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].InstanceID < out[j].InstanceID })
	return out, nil
}

func (r registry) GetByInstanceID(_ context.Context, id string) (*connectors.ConnectorInstance, error) {
	if inst, ok := r.rows[id]; ok {
		return inst, nil
	}
	return nil, connectors.ErrInstanceNotFound
}

func (r registry) Alive(_ context.Context, id string, _ time.Time) ([]string, error) {
	return r.alive[id], nil
}

// catalog is the applications slice: each application by its code.
type catalog map[string]*Application

func (c catalog) Open(_ context.Context, ref string) (*Application, error) {
	if app, ok := c[ref]; ok {
		return app, nil
	}
	return nil, ErrApplicationNotFound
}

// queue is the broker: what was published, or the error it answers with.
type queue struct {
	sent [][]byte
	err  error
}

func (q *queue) Publish(_ context.Context, _ string, raw []byte, _ time.Duration, _ bool) error {
	if q.err != nil {
		return q.err
	}
	q.sent = append(q.sent, raw)
	return nil
}

// fakeConnector is the connector's side: it holds a registration secret
// and does with it what a real connector does.
type fakeConnector struct {
	name    string
	signing ed25519.PrivateKey
	sealing [32]byte // private
	keys    wire.ConnectorKeys
}

func newConnector(t *testing.T, name string, fill byte) fakeConnector {
	t.Helper()
	secret := bytes.Repeat([]byte{fill}, wire.SecretSize)
	seed, err := hkdf.Key(sha256.New, secret, nil, "aurelion connector signing", ed25519.SeedSize)
	if err != nil {
		t.Fatal(err)
	}
	private, err := hkdf.Key(sha256.New, secret, nil, "aurelion connector sealing", 32)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := wire.DeriveConnectorKeys(secret)
	if err != nil {
		t.Fatal(err)
	}
	c := fakeConnector{name: name, signing: ed25519.NewKeyFromSeed(seed), keys: keys}
	copy(c.sealing[:], private)
	return c
}

// instance is the connector as registered: with its tags, announcing
// operations, heard from a moment ago.
func (c fakeConnector) instance(tags ...string) *connectors.ConnectorInstance {
	return &connectors.ConnectorInstance{
		InstanceID: c.name, SigningKey: c.keys.Signing, SealingKey: c.keys.Sealing[:],
		Tags: tags, Operations: []string{"create_account", "list_accounts"}, LastSeenAt: testNow.Add(-time.Second),
	}
}

// open reads a task as the connector would: checks the backplane signed
// it for this connector, then opens the target.
func (c fakeConnector) open(t *testing.T, raw []byte) (wire.Envelope, wire.Task, []byte) {
	t.Helper()
	env, err := wire.Read(raw, wire.Center, c.name, centerKey.Public().(ed25519.PublicKey), testNow)
	if err != nil {
		t.Fatalf("the connector does not trust the task: %v", err)
	}
	var task wire.Task
	if err := json.Unmarshal(env.Body, &task); err != nil {
		t.Fatal(err)
	}
	public, err := curve25519.X25519(c.sealing[:], curve25519.Basepoint)
	if err != nil {
		t.Fatal(err)
	}
	var pub [32]byte
	copy(pub[:], public)
	target, ok := box.OpenAnonymous(nil, task.Target, &pub, &c.sealing)
	if !ok {
		t.Fatal("the connector cannot open the target")
	}
	return env, task, target
}

// answer signs a message of typ to the task with id, sent at at.
func (c fakeConnector) answer(t *testing.T, taskID uuid.UUID, typ string, body any, at time.Time) []byte {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	causation := taskID.String()
	out, err := wire.Sign(wire.Envelope{
		Type: typ, ID: wire.NewID(), CorrelationID: causation, CausationID: &causation,
		From: c.name, To: wire.Center, At: at, Body: raw,
	}, c.signing)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func okResult(part, parts int, report string) wire.Result {
	return wire.Result{Status: wire.StatusOK, StartedAt: testNow, FinishedAt: testNow, Part: part, Parts: parts, Report: json.RawMessage(report)}
}

func failedResult(status, message string) wire.Result {
	return wire.Result{Status: status, StartedAt: testNow, FinishedAt: testNow, Part: 1, Parts: 1, Error: &wire.Error{Code: status, Message: message}}
}

type fixture struct {
	clock *time.Time
	svc   *Service
	repo  *memRepo
	queue *queue
	mock  fakeConnector
	other fakeConnector
	nodes fakeConnector
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	clock := testNow
	f := fixture{
		clock: &clock,
		repo:  &memRepo{tasks: map[uuid.UUID]*Task{}},
		queue: &queue{},
		mock:  newConnector(t, "mock.msk-1", 0x01),
		other: newConnector(t, "mock.ber-1", 0x02),
		nodes: newConnector(t, "nodes.msk-1", 0x03),
	}
	// A connector on every node of a cluster, two of them alive.
	nodes := f.nodes.instance()
	nodes.EveryInstance = true
	reg := registry{
		rows: map[string]*connectors.ConnectorInstance{
			f.mock.name: f.mock.instance("ad", "msk"), f.other.name: f.other.instance("ad", "ber"), f.nodes.name: nodes,
		},
		alive: map[string][]string{f.nodes.name: {"node-a", "node-b"}},
	}
	apps := catalog{
		"ad.msk":   {Code: "ad.msk", Tags: []string{"msk", "ad"}, Input: json.RawMessage(`{"host":"dc1.msk","password":"s3cret"}`), Active: true},
		"ad.old":   {Code: "ad.old", Tags: []string{"ad"}, Input: json.RawMessage(`{}`)},
		"jira":     {Code: "jira", Tags: []string{"jira"}, Input: json.RawMessage(`{}`), Active: true},
		"untagged": {Code: "untagged", Input: json.RawMessage(`{}`), Active: true},
	}
	svc, err := NewService(f.repo, reg, apps, f.queue, centerKey, func() time.Time { return *f.clock })
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

func (f fixture) send(t *testing.T) *Task {
	t.Helper()
	task, err := f.svc.Send(context.Background(), SendRequest{
		Connector: f.mock.name, Operation: "create_account", Target: json.RawMessage(`{"username":"ivanov"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestASentTaskIsOneTheConnectorTrustsAndOnlyItCanOpen(t *testing.T) {
	f := newFixture(t)
	task, err := f.svc.Send(context.Background(), SendRequest{
		Connector: f.mock.name, Operation: "create_account",
		Target: json.RawMessage(`{"username":"ivanov"}`), ResultStorage: true, ExpiresInSeconds: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.queue.sent) != 1 {
		t.Fatalf("published %d messages", len(f.queue.sent))
	}
	env, body, target := f.mock.open(t, f.queue.sent[0])
	if env.Type != wire.TypeTask || env.ID != task.ID.String() {
		t.Fatalf("a %q with id %s, the task is %s", env.Type, env.ID, task.ID)
	}
	if body.Operation != "create_account" || !body.ResultStorage || !body.ExpiresAt.Equal(testNow.Add(time.Minute)) {
		t.Fatalf("task body %+v", body)
	}
	if string(target) != `{"username":"ivanov"}` {
		t.Fatalf("target %s", target)
	}
	if bytes.Contains(f.queue.sent[0], []byte("ivanov")) {
		t.Fatal("the input travels in the clear")
	}
	if _, err := wire.Read(f.queue.sent[0], wire.Center, f.other.name, centerKey.Public().(ed25519.PublicKey), testNow); !errors.Is(err, wire.ErrUntrusted) {
		t.Fatal("another connector would run the task too")
	}
	kept := f.repo.tasks[task.ID]
	if kept == nil || kept.Status != StatusSent || kept.Connector != f.mock.name {
		t.Fatalf("kept %+v", kept)
	}
}

func TestATaskThatCannotBeSentIsNotKept(t *testing.T) {
	cases := map[string]struct {
		req  SendRequest
		down error
		want error
	}{
		"nobody registered the name": {SendRequest{Connector: "ghost", Operation: "x"}, nil, connectors.ErrInstanceNotFound},
		"no operation":               {SendRequest{Connector: "mock.msk-1"}, nil, ErrInvalidTask},
		"nowhere named":              {SendRequest{Operation: "list_accounts"}, nil, ErrInvalidTask},
		"named twice":                {SendRequest{Application: "ad.msk", Connector: "mock.msk-1", Operation: "list_accounts"}, nil, ErrInvalidTask},
		"no such application":        {SendRequest{Application: "ghost", Operation: "list_accounts"}, nil, ErrApplicationNotFound},
		"application out of service": {SendRequest{Application: "ad.old", Operation: "list_accounts"}, nil, ErrInvalidTask},
		"application without tags":   {SendRequest{Application: "untagged", Operation: "list_accounts"}, nil, connectors.ErrNoMatchingInstance},
		"nobody carries its tags":    {SendRequest{Application: "jira", Operation: "list_accounts"}, nil, connectors.ErrNoMatchingInstance},
		"nobody announces it":        {SendRequest{Application: "ad.msk", Operation: "delete_account"}, nil, connectors.ErrNoMatchingInstance},
		"target is not an object":    {SendRequest{Connector: "mock.msk-1", Operation: "x", Target: json.RawMessage(`[1]`)}, nil, ErrInvalidTask},
		"good for too long":          {SendRequest{Connector: "mock.msk-1", Operation: "x", ExpiresInSeconds: 301}, nil, ErrInvalidTask},
		"the broker is away":         {SendRequest{Connector: "mock.msk-1", Operation: "x"}, errors.New("no broker"), nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.queue.err = tc.down
			_, err := f.svc.Send(context.Background(), tc.req)
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(f.repo.tasks) != 0 || len(f.queue.sent) != 0 {
				t.Fatalf("kept %d tasks, published %d", len(f.repo.tasks), len(f.queue.sent))
			}
		})
	}
}

func TestATaskForAnApplicationGoesWhereItsTagsSayWithItsWholeInput(t *testing.T) {
	f := newFixture(t)
	// The caller adds a field and cannot send the credentials elsewhere.
	task, err := f.svc.Send(context.Background(), SendRequest{
		Application: "ad.msk", Operation: "list_accounts", TargetName: "something else",
		Target: json.RawMessage(`{"host":"evil.example","page":2}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Connector != f.mock.name || task.TargetName != "ad.msk" {
		t.Fatalf("sent to %q for %q", task.Connector, task.TargetName)
	}
	_, _, target := f.mock.open(t, f.queue.sent[0])
	var input map[string]any
	if err := json.Unmarshal(target, &input); err != nil {
		t.Fatal(err)
	}
	if input["host"] != "dc1.msk" || input["password"] != "s3cret" || input["page"] != float64(2) {
		t.Fatalf("the connector got %s", target)
	}
}

func TestATaskForTagsGoesToTheConnectorThatCarriesThemWithTheInputGiven(t *testing.T) {
	f := newFixture(t)
	task, err := f.svc.Send(context.Background(), SendRequest{
		Tags: []string{"ber", " ad"}, Operation: "list_accounts", Target: json.RawMessage(`{"range":"10.20.5.0/24"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Connector != f.other.name {
		t.Fatalf("sent to %q", task.Connector)
	}
	if _, _, target := f.other.open(t, f.queue.sent[0]); string(target) != `{"range":"10.20.5.0/24"}` {
		t.Fatalf("the connector got %s", target)
	}
}

func TestTakenThenResultEndsTheTaskAndKeepsTheReportAsItCame(t *testing.T) {
	f := newFixture(t)
	task := f.send(t)
	ctx := context.Background()

	got, err := f.svc.Accept(ctx, f.mock.answer(t, task.ID, wire.TypeTaken, wire.Taken{Instance: "pod-7"}, testNow))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusTaken || got.Instance != "pod-7" || got.TakenAt.IsZero() {
		t.Fatalf("after taken: %+v", got)
	}

	report := `{"payload":{"id":17,"username":"ivanov"},"resultStorageRef":null}`
	got, err = f.svc.Accept(ctx, f.mock.answer(t, task.ID, wire.TypeResult, okResult(1, 1, report), testNow))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != wire.StatusOK || got.FinishedAt.IsZero() {
		t.Fatalf("after result: %+v", got)
	}
	detail, err := f.svc.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if results := detail.Results; len(results) != 1 || string(results[0].Report) != report {
		t.Fatalf("kept %+v", results)
	}
}

func TestAResultThatWaitedLongIsStillKept(t *testing.T) {
	f := newFixture(t)
	task := f.send(t)
	raw := f.mock.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{}`), testNow.Add(-3*time.Hour))
	got, err := f.svc.Accept(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != wire.StatusOK {
		t.Fatalf("status %q", got.Status)
	}
}

func TestAnAnswerThatIsNotTheConnectorsOwnChangesNothing(t *testing.T) {
	f := newFixture(t)
	task := f.send(t)
	stranger := newConnector(t, "ghost", 0x03)
	forged := f.other.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{}`), testNow)
	forged = bytes.Replace(forged, []byte(f.other.name), []byte(f.mock.name), 1)

	cases := map[string][]byte{
		"another registered connector answers the task": f.other.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{}`), testNow),
		"signed with another connector's key":           forged,
		"from a name nobody registered":                 stranger.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{}`), testNow),
		"answers a task nobody sent":                    f.mock.answer(t, uuid.New(), wire.TypeResult, okResult(1, 1, `{}`), testNow),
		"a heartbeat":                                   f.mock.answer(t, task.ID, wire.TypeHeartbeat, wire.Heartbeat{}, testNow),
		"not an envelope":                               []byte(`junk`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := f.svc.Accept(context.Background(), raw); !errors.Is(err, ErrAnswerRefused) {
				t.Fatalf("err = %v", err)
			}
			if f.repo.tasks[task.ID].Status != StatusSent || len(f.repo.results) != 0 {
				t.Fatalf("task %+v, %d results kept", f.repo.tasks[task.ID], len(f.repo.results))
			}
		})
	}
}

func TestAReportCutInPartsEndsTheTaskWithItsLastPart(t *testing.T) {
	f := newFixture(t)
	task := f.send(t)
	ctx := context.Background()

	got, err := f.svc.Accept(ctx, f.mock.answer(t, task.ID, wire.TypeResult, okResult(1, 2, `{"n":1}`), testNow))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusSent {
		t.Fatalf("ended after part 1 of 2: %q", got.Status)
	}
	got, err = f.svc.Accept(ctx, f.mock.answer(t, task.ID, wire.TypeResult, okResult(2, 2, `{"n":2}`), testNow))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != wire.StatusOK || len(f.repo.results) != 2 {
		t.Fatalf("status %q, %d parts kept", got.Status, len(f.repo.results))
	}
}

func TestTheFirstEndingStandsAndASecondRunIsOnlyKept(t *testing.T) {
	f := newFixture(t)
	task := f.send(t)
	ctx := context.Background()
	first := f.mock.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{"payload":{"id":17}}`), testNow)

	for _, raw := range [][]byte{
		first,
		first, // the same message delivered twice
		f.mock.answer(t, task.ID, wire.TypeResult, failedResult(wire.StatusFailed, "account exists"), testNow),
	} {
		if _, err := f.svc.Accept(ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	detail, err := f.svc.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, results := detail.Task, detail.Results
	if got.Status != wire.StatusOK || got.ErrorMessage != "" {
		t.Fatalf("the second run rewrote the task: %+v", got)
	}
	if len(results) != 2 {
		t.Fatalf("kept %d results, want the first once and the second run's", len(results))
	}
}

func TestATaskThatDidNotEndOkCarriesWhy(t *testing.T) {
	f := newFixture(t)
	task := f.send(t)
	raw := f.mock.answer(t, task.ID, wire.TypeResult, failedResult(wire.StatusTimeout, "gave up after 1m0s"), testNow)
	got, err := f.svc.Accept(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != wire.StatusTimeout || got.ErrorCode != wire.StatusTimeout || got.ErrorMessage != "gave up after 1m0s" {
		t.Fatalf("%+v", got)
	}
}

func TestATaskNobodyTookInTimeReadsAsExpired(t *testing.T) {
	task := &Task{Status: StatusSent, ExpiresAt: testNow}
	if got := task.StatusAt(testNow.Add(-time.Second)); got != StatusSent {
		t.Fatalf("before it expires: %q", got)
	}
	if got := task.StatusAt(testNow); got != StatusExpired {
		t.Fatalf("once expired: %q", got)
	}
	task.Status = StatusTaken
	if got := task.StatusAt(testNow.Add(time.Hour)); got != StatusTaken {
		t.Fatalf("a taken task is not expired, its outcome is unknown: %q", got)
	}
}

func uuidOf(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type watcher struct {
	seen []string
	err  error
}

func (w *watcher) TaskAnswered(_ context.Context, task *Task) error {
	w.seen = append(w.seen, task.Status)
	return w.err
}

func TestTheWatcherHearsEveryAnswerAndItsErrorSendsTheAnswerBack(t *testing.T) {
	f := newFixture(t)
	w := &watcher{}
	f.svc.Watch(w)
	task := f.send(t)
	ctx := context.Background()
	result := f.mock.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{"payload":{}}`), testNow)

	if _, err := f.svc.Accept(ctx, f.mock.answer(t, task.ID, wire.TypeTaken, wire.Taken{Instance: "pod-7"}, testNow)); err != nil {
		t.Fatal(err)
	}
	w.err = errors.New("database is away")
	if _, err := f.svc.Accept(ctx, result); err == nil || errors.Is(err, ErrAnswerRefused) {
		t.Fatalf("a watcher that failed must send the answer back to the queue, got %v", err)
	}
	// The same result comes again: it is kept once, and the watcher hears it anew.
	w.err = nil
	if _, err := f.svc.Accept(ctx, result); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(w.seen, ","); got != "taken,ok,ok" {
		t.Fatalf("the watcher heard %q", got)
	}
	if len(f.repo.results) != 1 {
		t.Fatalf("kept %d results, want 1", len(f.repo.results))
	}
}

// sendToNodes sends a task to the connector every instance of which
// answers; node-a and node-b are alive.
func (f fixture) sendToNodes(t *testing.T) *Task {
	t.Helper()
	task, err := f.svc.Send(context.Background(), SendRequest{Connector: f.nodes.name, Operation: "collect", ExpiresInSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// from is an ok result from one instance.
func from(instance string) wire.Result {
	r := okResult(1, 1, `{"node":"`+instance+`"}`)
	r.Instance = instance
	return r
}

func TestATaskForEveryInstanceEndsOnlyWhenEachAliveOneHasAnswered(t *testing.T) {
	f := newFixture(t)
	task := f.sendToNodes(t)
	ctx := context.Background()

	got, err := f.svc.Accept(ctx, f.nodes.answer(t, task.ID, wire.TypeResult, from("node-a"), testNow))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Open() {
		t.Fatalf("ended as %q with node-b still to answer", got.Status)
	}
	got, err = f.svc.Accept(ctx, f.nodes.answer(t, task.ID, wire.TypeResult, from("node-b"), testNow))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != wire.StatusOK || got.FinishedAt.IsZero() {
		t.Fatalf("after both answered: %+v", got)
	}
	detail, err := f.svc.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Results) != 2 || len(detail.Runs) != 2 || detail.Results[0].Instance != "node-a" {
		t.Fatalf("kept %d results and %d runs", len(detail.Results), len(detail.Runs))
	}
}

func TestAnInstanceThatStaysSilentLeavesTheTaskIncompleteAndIsNamed(t *testing.T) {
	f := newFixture(t)
	task := f.sendToNodes(t)
	ctx := context.Background()
	if _, err := f.svc.Accept(ctx, f.nodes.answer(t, task.ID, wire.TypeResult, from("node-a"), testNow)); err != nil {
		t.Fatal(err)
	}

	// Still within the task's time: node-b may yet take it.
	detail, err := f.svc.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Task.Open() {
		t.Fatalf("ended as %q before the task expired", detail.Task.Status)
	}

	*f.clock = task.ExpiresAt
	detail, err = f.svc.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := detail.Task; got.Status != StatusIncomplete || got.ErrorMessage != "no answer from node-b" {
		t.Fatalf("after it expired: %q, %q", got.Status, got.ErrorMessage)
	}
}

func TestAnInstanceThatTookTheTaskIsWaitedForPastItsExpiry(t *testing.T) {
	f := newFixture(t)
	task := f.sendToNodes(t)
	ctx := context.Background()
	for _, raw := range [][]byte{
		f.nodes.answer(t, task.ID, wire.TypeResult, from("node-a"), testNow),
		f.nodes.answer(t, task.ID, wire.TypeTaken, wire.Taken{Instance: "node-b"}, testNow),
	} {
		if _, err := f.svc.Accept(ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	*f.clock = task.ExpiresAt.Add(time.Minute)
	detail, err := f.svc.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Task.Open() {
		t.Fatalf("ended as %q while node-b is still at it", detail.Task.Status)
	}

	failed := failedResult(wire.StatusUnreachable, "the API did not answer")
	failed.Instance = "node-b"
	got, err := f.svc.Accept(ctx, f.nodes.answer(t, task.ID, wire.TypeResult, failed, *f.clock))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusIncomplete || got.ErrorMessage != "not ok: node-b (unreachable)" {
		t.Fatalf("after node-b failed: %q, %q", got.Status, got.ErrorMessage)
	}
}

func TestAnInstanceNobodyWaitedForIsCountedOnceItTakesTheTask(t *testing.T) {
	f := newFixture(t)
	task := f.sendToNodes(t)
	ctx := context.Background()
	// node-c came up after the task was sent, and got it all the same.
	for _, raw := range [][]byte{
		f.nodes.answer(t, task.ID, wire.TypeTaken, wire.Taken{Instance: "node-c"}, testNow),
		f.nodes.answer(t, task.ID, wire.TypeResult, from("node-a"), testNow),
		f.nodes.answer(t, task.ID, wire.TypeResult, from("node-b"), testNow),
	} {
		if _, err := f.svc.Accept(ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.repo.tasks[task.ID]; !got.Open() {
		t.Fatalf("ended as %q with node-c still at it", got.Status)
	}
	got, err := f.svc.Accept(ctx, f.nodes.answer(t, task.ID, wire.TypeResult, from("node-c"), testNow))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != wire.StatusOK {
		t.Fatalf("after all three answered: %q", got.Status)
	}
}

func TestAnAnswerThatDoesNotSayWhichInstanceIsRefusedWhenEveryInstanceAnswers(t *testing.T) {
	f := newFixture(t)
	task := f.sendToNodes(t)
	_, err := f.svc.Accept(context.Background(), f.nodes.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{}`), testNow))
	if !errors.Is(err, ErrAnswerRefused) {
		t.Fatalf("err = %v", err)
	}
	if len(f.repo.results) != 0 {
		t.Fatal("the nameless answer was kept")
	}
}

func TestATaskEveryInstanceRefusedReadsRefusedNotIncomplete(t *testing.T) {
	f := newFixture(t)
	task := f.sendToNodes(t)
	var got *Task
	for _, node := range []string{"node-a", "node-b"} {
		refused := failedResult(wire.StatusRefused, "operation unknown")
		refused.Instance = node
		var err error
		if got, err = f.svc.Accept(context.Background(), f.nodes.answer(t, task.ID, wire.TypeResult, refused, testNow)); err != nil {
			t.Fatal(err)
		}
	}
	if got.Status != wire.StatusRefused {
		t.Fatalf("status %q, %q", got.Status, got.ErrorMessage)
	}
}
