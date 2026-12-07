// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/google/uuid"
)

// MaxLifetime is the longest a task may be good for. A connector drops
// a message sent more than wire.MaxSkew ago, so a task that waited
// longer would never run anyway.
const MaxLifetime = wire.MaxSkew

const (
	defaultListLimit = 100
	maxListLimit     = 500
)

// Instances is what the service needs of the connector registry: every
// registered connector to choose from, the keys a connector was
// registered with, and which of its instances are alive at now.
type Instances interface {
	List(ctx context.Context) ([]*connectors.ConnectorInstance, error)
	GetByInstanceID(ctx context.Context, instanceID string) (*connectors.ConnectorInstance, error)
	Alive(ctx context.Context, instanceID string, now time.Time) ([]string, error)
}

// Application is a governed system as a task for it needs it.
type Application struct {
	// Code is what the task is kept as being for.
	Code string
	// Tags are what a connector must carry, every one of them, to be
	// sent the application's tasks.
	Tags []string
	// Input is the whole input of a task for it, secrets included: a
	// JSON object.
	Input json.RawMessage
	// Active is false for an application out of service: it is sent nothing.
	Active bool
}

// Applications opens a governed system for a task, by its id or its
// code, or returns ErrApplicationNotFound.
type Applications interface {
	Open(ctx context.Context, ref string) (*Application, error)
}

// Publisher puts a signed task on the connector's queue, where it waits
// no longer than lifetime. With every, the task goes to the queue each
// running instance of the connector keeps for itself.
type Publisher interface {
	Publish(ctx context.Context, connector string, raw []byte, lifetime time.Duration, every bool) error
}

// Watcher is told where a task is each time a connector answers it. It
// is told again when the same answer comes twice, so it must not mind;
// an error from it sends the answer back to the queue.
type Watcher interface {
	TaskAnswered(ctx context.Context, task *Task) error
}

// Service holds the task use cases: send one, take in what connectors
// answer, read what is kept.
type Service struct {
	repo         Repository
	instances    Instances
	applications Applications
	publisher    Publisher
	key          ed25519.PrivateKey
	now          func() time.Time
	watcher      Watcher
	agents       Agents
	offers       Offers
}

// Watch names the one watcher of answered tasks. Call it before the
// first answer is accepted.
func (s *Service) Watch(w Watcher) { s.watcher = w }

// NewService wires the use cases. key is the backplane's signing key —
// the private half of the one in every registration string. now may be
// nil — the default is time.Now (UTC).
func NewService(repo Repository, instances Instances, applications Applications, publisher Publisher, key ed25519.PrivateKey, now func() time.Time) (*Service, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("tasks: the backplane's signing key must be an Ed25519 private key")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{repo: repo, instances: instances, applications: applications, publisher: publisher, key: key, now: now}, nil
}

// Send signs a task, seals its input for the connector and puts it on
// the connector's queue. It returns as soon as the task is out; the
// result comes later and is read with Get.
//
// The connector is the one named, or the one connectors.Choose picks by
// the tags of the application or the tags given: the first by name that
// carries every tag, announces the operation and is online.
//
// A connector whose every instance takes each task gets it once per
// instance: the instances alive now are the ones the task waits for.
//
// Errors: ErrInvalidTask, ErrApplicationNotFound,
// connectors.ErrInstanceNotFound for a name nobody registered,
// connectors.ErrNoMatchingInstance with why no connector fits. A task
// that could not be put on the queue is not kept.
func (s *Service) Send(ctx context.Context, req SendRequest) (*Task, error) {
	operation := strings.TrimSpace(req.Operation)
	if operation == "" {
		return nil, fmt.Errorf("%w: operation is required", ErrInvalidTask)
	}
	application, connector := strings.TrimSpace(req.Application), strings.TrimSpace(req.Connector)
	named := 0
	for _, given := range []bool{application != "", len(req.Tags) > 0, connector != ""} {
		if given {
			named++
		}
	}
	if named != 1 {
		return nil, fmt.Errorf("%w: name one of application, tags and connector", ErrInvalidTask)
	}
	target, err := object(req.Target)
	if err != nil {
		return nil, err
	}
	lifetime := time.Duration(req.ExpiresInSeconds) * time.Second
	switch {
	case lifetime == 0:
		lifetime = MaxLifetime
	case lifetime < 0 || lifetime > MaxLifetime:
		return nil, fmt.Errorf("%w: expires_in_seconds must be between 1 and %d", ErrInvalidTask, int(MaxLifetime/time.Second))
	}

	targetName := strings.TrimSpace(req.TargetName)
	var inst *connectors.ConnectorInstance
	switch {
	case application != "":
		app, err := s.application(ctx, application)
		if err != nil {
			return nil, err
		}
		if target, err = under(target, app.Input); err != nil {
			return nil, err
		}
		targetName = app.Code
		if inst, err = s.choose(ctx, app.Tags, operation); err != nil {
			return nil, err
		}
	case connector == "":
		tags, err := connectors.NormalizeTags(req.Tags)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidTask, err)
		}
		if inst, err = s.choose(ctx, tags, operation); err != nil {
			return nil, err
		}
	default:
		if inst, err = s.instances.GetByInstanceID(ctx, connector); err != nil {
			return nil, err
		}
	}
	return s.send(ctx, inst, operation, target, targetName, lifetime, req)
}

func (s *Service) application(ctx context.Context, ref string) (*Application, error) {
	if s.applications == nil {
		return nil, fmt.Errorf("%w: applications are not known here", ErrApplicationNotFound)
	}
	app, err := s.applications.Open(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !app.Active {
		return nil, fmt.Errorf("%w: %s is out of service", ErrInvalidTask, app.Code)
	}
	return app, nil
}

func (s *Service) choose(ctx context.Context, tags []string, operation string) (*connectors.ConnectorInstance, error) {
	all, err := s.instances.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("tasks: the connectors to choose from: %w", err)
	}
	return connectors.Choose(all, tags, operation, s.now())
}

// object reads a task's input: a JSON object, {} when there is none.
func object(raw json.RawMessage) (map[string]json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return nil, fmt.Errorf("%w: target must be a JSON object", ErrInvalidTask)
	}
	return out, nil
}

// under lays the application's input over what the caller gave: where
// both name a field, the application's stands, so a caller never
// sends its address or its credentials somewhere else.
func under(given map[string]json.RawMessage, input json.RawMessage) (map[string]json.RawMessage, error) {
	own, err := object(input)
	if err != nil {
		return nil, fmt.Errorf("tasks: the application's input: %w", err)
	}
	maps.Copy(given, own)
	return given, nil
}

func (s *Service) send(
	ctx context.Context,
	inst *connectors.ConnectorInstance,
	operation string,
	input map[string]json.RawMessage,
	targetName string,
	lifetime time.Duration,
	req SendRequest,
) (*Task, error) {
	target, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("tasks: encode the input: %w", err)
	}
	var sealing [32]byte
	if copy(sealing[:], inst.SealingKey) != len(sealing) {
		return nil, fmt.Errorf("tasks: %q has no sealing key", inst.InstanceID)
	}
	sealed, err := wire.SealTarget(target, sealing)
	if err != nil {
		return nil, err
	}

	now := s.now().Truncate(time.Millisecond)
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("tasks: new id: %w", err)
	}
	task := &Task{
		ID:            id,
		Connector:     inst.InstanceID,
		Operation:     operation,
		TargetName:    targetName,
		CorrelationID: strings.TrimSpace(req.CorrelationID),
		Status:        StatusSent,
		EveryInstance: inst.EveryInstance,
		SentAt:        now,
		ExpiresAt:     now.Add(lifetime),
	}
	if task.CorrelationID == "" {
		task.CorrelationID = id.String()
	}
	body, err := json.Marshal(wire.Task{
		Operation:     operation,
		ExpiresAt:     task.ExpiresAt,
		Target:        sealed,
		ResultStorage: req.ResultStorage,
	})
	if err != nil {
		return nil, fmt.Errorf("tasks: encode task: %w", err)
	}
	raw, err := wire.Sign(wire.Envelope{
		Type:          wire.TypeTask,
		ID:            id.String(),
		CorrelationID: task.CorrelationID,
		From:          wire.Center,
		To:            inst.InstanceID,
		At:            now,
		Body:          body,
	}, s.key)
	if err != nil {
		return nil, err
	}

	var awaited []string
	if task.EveryInstance {
		if awaited, err = s.instances.Alive(ctx, inst.InstanceID, now); err != nil {
			return nil, fmt.Errorf("tasks: instances of %s: %w", inst.InstanceID, err)
		}
	}
	// Kept before it is sent: the answer may come back before Publish returns.
	if err := s.repo.Insert(ctx, task, awaited); err != nil {
		return nil, fmt.Errorf("tasks: keep task: %w", err)
	}
	if err := s.publisher.Publish(ctx, inst.InstanceID, raw, lifetime, task.EveryInstance); err != nil {
		if derr := s.repo.Delete(ctx, task.ID); derr != nil {
			return nil, fmt.Errorf("tasks: send to %s: %w (and the unsent task is still kept: %v)", inst.InstanceID, err, derr)
		}
		return nil, fmt.Errorf("tasks: send to %s: %w", inst.InstanceID, err)
	}
	return task, nil
}

// Accept takes one message off the results exchange: a connector saying
// it took a task, or a result. It is acted on only when it is signed
// with the registered key of the connector the task was sent to.
// Anything else is ErrAnswerRefused and changes nothing.
//
// The message's age is not checked: a result that waited while the
// backplane was down is still the result. The same message delivered
// twice is kept once.
func (s *Service) Accept(ctx context.Context, raw []byte) (*Task, error) {
	from, err := wire.Sender(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: not an envelope", ErrAnswerRefused)
	}
	inst, err := s.instances.GetByInstanceID(ctx, from)
	if err != nil {
		if errors.Is(err, connectors.ErrInstanceNotFound) {
			return nil, fmt.Errorf("%w: %q is not registered", ErrAnswerRefused, from)
		}
		return nil, err
	}
	env, err := wire.ReadLate(raw, inst.InstanceID, wire.Center, inst.SigningKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAnswerRefused, err)
	}
	if env.CausationID == nil {
		return nil, fmt.Errorf("%w: answers no task", ErrAnswerRefused)
	}
	taskID, err := uuid.Parse(*env.CausationID)
	if err != nil {
		return nil, fmt.Errorf("%w: answers no task", ErrAnswerRefused)
	}
	task, err := s.repo.Get(ctx, taskID)
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			return nil, fmt.Errorf("%w: answers a task nobody sent", ErrAnswerRefused)
		}
		return nil, err
	}
	if task.Connector != inst.InstanceID {
		return nil, fmt.Errorf("%w: %q answers a task sent to %q", ErrAnswerRefused, inst.InstanceID, task.Connector)
	}

	now := s.now()
	switch env.Type {
	case wire.TypeTaken:
		var body wire.Taken
		if err := json.Unmarshal(env.Body, &body); err != nil {
			return nil, fmt.Errorf("%w: body does not parse", ErrAnswerRefused)
		}
		if task.EveryInstance && body.Instance == "" {
			return nil, fmt.Errorf("%w: does not say which instance took it", ErrAnswerRefused)
		}
		if err := s.repo.MarkTaken(ctx, task, body.Instance, now); err != nil {
			return nil, err
		}
	case wire.TypeResult:
		result, err := resultFrom(env, task.ID, now)
		if err != nil {
			return nil, err
		}
		if task.EveryInstance && result.Instance == "" {
			return nil, fmt.Errorf("%w: does not say which instance answers", ErrAnswerRefused)
		}
		if err := s.repo.AddResult(ctx, task, result); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%w: a %q, not an answer to a task", ErrAnswerRefused, env.Type)
	}
	task, err = s.repo.Get(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	if s.watcher != nil {
		if err := s.watcher.TaskAnswered(ctx, task); err != nil {
			return nil, fmt.Errorf("tasks: watcher of %s: %w", task.ID, err)
		}
	}
	return task, nil
}

func resultFrom(env wire.Envelope, taskID uuid.UUID, now time.Time) (*Result, error) {
	id, err := uuid.Parse(env.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: no message id", ErrAnswerRefused)
	}
	var body wire.Result
	if err := json.Unmarshal(env.Body, &body); err != nil || body.Status == "" {
		return nil, fmt.Errorf("%w: body does not parse", ErrAnswerRefused)
	}
	result := &Result{
		ID:         id,
		TaskID:     taskID,
		Instance:   body.Instance,
		Part:       body.Part,
		Parts:      body.Parts,
		Status:     body.Status,
		StartedAt:  body.StartedAt,
		FinishedAt: body.FinishedAt,
		ReceivedAt: now,
	}
	if len(body.Report) > 0 && !bytes.Equal(body.Report, []byte("null")) {
		result.Report = body.Report
	}
	if body.Error != nil {
		result.ErrorCode, result.ErrorMessage = body.Error.Code, body.Error.Message
	}
	return result, nil
}

// Detail is a task with every result kept for it and, when every
// instance was to answer, each instance's run.
type Detail struct {
	Task    *Task
	Results []*Result
	Runs    []*Run
}

// Get returns a task with what is kept for it, or ErrTaskNotFound.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Detail, error) {
	// No clock runs for the instances that never answer: a task they
	// leave half-answered is ended when somebody looks.
	if err := s.repo.SettleOverdue(ctx, s.now()); err != nil {
		return nil, err
	}
	task, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	results, err := s.repo.Results(ctx, id)
	if err != nil {
		return nil, err
	}
	runs, err := s.repo.Runs(ctx, id)
	if err != nil {
		return nil, err
	}
	return &Detail{Task: task, Results: results, Runs: runs}, nil
}

// List returns tasks newest first: of one connector, or of all when
// Connector is empty; for one thing, an application's code, when
// TargetName is given. With EndedSince it returns instead the tasks that
// ended at that moment or later, in the order they ended — what a
// reader that keeps its place asks for. A Limit outside 1..500 means
// the default, 100.
func (s *Service) List(ctx context.Context, filter ListFilter) ([]*Task, error) {
	if filter.Limit < 1 || filter.Limit > maxListLimit {
		filter.Limit = defaultListLimit
	}
	filter.Connector = strings.TrimSpace(filter.Connector)
	filter.TargetName = strings.TrimSpace(filter.TargetName)
	if err := s.repo.SettleOverdue(ctx, s.now()); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, filter)
}

// Now is the clock the service reads statuses by.
func (s *Service) Now() time.Time { return s.now() }
