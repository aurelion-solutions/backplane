// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aurelion-solutions/backplane/internal/core/correlation"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
	"github.com/google/uuid"
	"github.com/uptrace/bun/driver/pgdriver"
)

// Connector tags are a handful of short words, the same rule the
// connector registry keeps for the tags it gives connectors.
const (
	maxTags      = 32
	maxTagLength = 64
)

// EventSink mirrors core/events.Sink — kept locally so tests can
// substitute a recording stub without depending on package internals.
type EventSink interface {
	Emit(ctx context.Context, env events.Envelope) error
}

// Service holds the Application use cases. Constructed once in the
// composition root with a repository + event sink + secret manager +
// clock.
type Service struct {
	repo    Repository
	events  EventSink
	secrets secretmanagers.FullManager
	objects Objects
	places  Places
	now     func() time.Time
}

// Places says where an instance of a module may stand: it gives the
// module's system, and whether that system stands in the environment.
// An unknown module is ErrInvalid.
type Places interface {
	SystemOf(ctx context.Context, moduleID uuid.UUID) (uuid.UUID, error)
	Stands(ctx context.Context, environmentID, systemID uuid.UUID) (bool, error)
}

// WithPlaces lets applications be instances of modules in environments.
func (s *Service) WithPlaces(places Places) *Service {
	s.places = places
	return s
}

// instance gives the system of the module, once it stands in the
// environment; nil for no instance.
func (s *Service) instance(ctx context.Context, environmentID, moduleID *uuid.UUID) (*uuid.UUID, error) {
	if environmentID == nil {
		return nil, nil
	}
	if s.places == nil {
		return nil, fmt.Errorf("%w: no environments here to stand an instance in", ErrInvalid)
	}
	systemID, err := s.places.SystemOf(ctx, *moduleID)
	if err != nil {
		return nil, err
	}
	ok, err := s.places.Stands(ctx, *environmentID, systemID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: system %s of module %s does not stand in environment %s",
			ErrInvalid, systemID, moduleID, environmentID)
	}
	return &systemID, nil
}

// Objects says where an estate object a system is made of is reached:
// its addresses, the likeliest first; ErrNoObject for none a system
// can be made of.
type Objects interface {
	Addresses(ctx context.Context, id string) ([]string, error)
}

// ErrNoObject is an estate object no system can be made of: there is
// none of that id, it is gone, or it is of a kind no system is.
var ErrNoObject = errors.New("applications: no such object found")

// WithObjects lets systems be made of estate objects found.
func (s *Service) WithObjects(objects Objects) *Service {
	s.objects = objects
	return s
}

// LinkedObjects are the estate objects systems are made of.
func (s *Service) LinkedObjects(ctx context.Context) (map[string]bool, error) {
	apps, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, a := range apps {
		if a.ObjectID != nil {
			out[*a.ObjectID] = true
		}
	}
	return out, nil
}

// fromObject reads the object a system is made of and gives the config
// its addresses as hosts, unless the config names some.
func (s *Service) fromObject(ctx context.Context, id string, config map[string]any) error {
	if s.objects == nil {
		return fmt.Errorf("%w: no estate here to make a system of", ErrInvalid)
	}
	linked, err := s.LinkedObjects(ctx)
	if err != nil {
		return err
	}
	if linked[id] {
		return ErrObjectLinked
	}
	addrs, err := s.objects.Addresses(ctx, id)
	if errors.Is(err, ErrNoObject) {
		return fmt.Errorf("%w: object_id names no object found: %s", ErrInvalid, id)
	}
	if err != nil {
		return err
	}
	if _, named := config["hosts"]; !named && len(addrs) > 0 {
		config["hosts"] = addrs
	}
	return nil
}

// NewService wires the use case. secrets keeps what applications are
// reached with; now may be nil — the default is time.Now (production
// clock). Tests inject a fake.
func NewService(repo Repository, sink EventSink, secrets secretmanagers.FullManager, now func() time.Time) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{repo: repo, events: sink, secrets: secrets, now: now}
}

// Create persists a fresh Application after validating the payload.
// Translates the (code) unique violation into ErrCodeAlreadyExists.
// Its secrets are kept first: an application is never kept as having
// secrets that are not there.
func (s *Service) Create(ctx context.Context, in CreatePayload) (*Application, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	tags, err := normalizeTags(in.RequiredConnectorTags)
	if err != nil {
		return nil, err
	}
	now := s.now()
	app := &Application{
		ID:                    uuid.New(),
		Name:                  strings.TrimSpace(in.Name),
		Code:                  in.Code,
		Config:                normalizeConfig(in.Config),
		RequiredConnectorTags: tags,
		IsActive:              true,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	if in.IsActive != nil {
		app.IsActive = *in.IsActive
	}
	systemID, err := s.instance(ctx, in.EnvironmentID, in.ModuleID)
	if err != nil {
		return nil, err
	}
	app.EnvironmentID, app.ModuleID, app.SystemID = in.EnvironmentID, in.ModuleID, systemID
	if in.ObjectID != nil {
		if err := s.fromObject(ctx, *in.ObjectID, app.Config); err != nil {
			return nil, err
		}
		id := *in.ObjectID
		app.ObjectID = &id
	}
	if len(in.Secrets) > 0 {
		if err := s.keepSecrets(app.ID, in.Secrets); err != nil {
			return nil, err
		}
		app.HasSecrets = true
	}
	if err := s.repo.Insert(ctx, app); err != nil {
		if app.HasSecrets {
			// Best effort: secrets of an application that was not kept
			// name nothing, and the insert's error is the one to report.
			_ = s.forgetSecrets(app.ID)
		}
		return nil, translateInsertError(err, app.Code)
	}
	return app, nil
}

// Get returns one Application by id, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Application, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns every Application ordered by name ASC.
func (s *Service) List(ctx context.Context) ([]*Application, error) {
	return s.repo.List(ctx)
}

// Modules returns the applications that are instances of modules, of
// that environment, system and module when they are given, ordered by
// name.
func (s *Service) Modules(ctx context.Context, environmentID, systemID, moduleID *uuid.UUID) ([]*Application, error) {
	all, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []*Application{}
	for _, a := range all {
		if a.EnvironmentID == nil ||
			environmentID != nil && *a.EnvironmentID != *environmentID ||
			systemID != nil && *a.SystemID != *systemID ||
			moduleID != nil && *a.ModuleID != *moduleID {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// OpenModule is Open of a module only: an application that is no module
// of a system in an environment is ErrNotFound.
func (s *Service) OpenModule(ctx context.Context, ref string) (*Application, json.RawMessage, error) {
	app, input, err := s.Open(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	if app.EnvironmentID == nil {
		return nil, nil, fmt.Errorf("%w: %s is no module of a system in an environment", ErrNotFound, app.Code)
	}
	return app, input, nil
}

// Update applies a partial patch and writes the result back. Errors:
// ErrNotFound, ErrNoFields, ErrCodeAlreadyExists, plus validation.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in PatchPayload) (*Application, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	app, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		app.Name = strings.TrimSpace(*in.Name)
	}
	if in.Code != nil {
		app.Code = *in.Code
	}
	if in.Config != nil {
		app.Config = normalizeConfig(in.Config)
	}
	if in.RequiredConnectorTags != nil {
		if app.RequiredConnectorTags, err = normalizeTags(in.RequiredConnectorTags); err != nil {
			return nil, err
		}
	}
	if in.IsActive != nil {
		app.IsActive = *in.IsActive
	}
	if in.Secrets != nil {
		if len(in.Secrets) == 0 {
			err = s.forgetSecrets(app.ID)
		} else {
			err = s.keepSecrets(app.ID, in.Secrets)
		}
		if err != nil {
			return nil, err
		}
		app.HasSecrets = len(in.Secrets) > 0
	}
	app.UpdatedAt = s.now()
	if err := s.repo.Update(ctx, app); err != nil {
		return nil, translateInsertError(err, app.Code)
	}
	return app, nil
}

// Decommission flips is_active to false and emits the
// inventory.application.decommissioned event. Idempotent: calling on an
// already-inactive Application is allowed (still emits the event).
func (s *Service) Decommission(ctx context.Context, id uuid.UUID) (*Application, error) {
	app, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	app.IsActive = false
	app.UpdatedAt = s.now()
	if err := s.repo.Update(ctx, app); err != nil {
		return nil, err
	}
	if s.events != nil {
		_, cid := correlation.Ensure(ctx)
		env, err := events.NewEnvelope(events.EnvelopeInput{
			EventType:     "inventory.application.decommissioned",
			CorrelationID: cid,
			Payload: map[string]any{
				"application_id": app.ID.String(),
				"code":           app.Code,
			},
			ActorKind:  events.ParticipantComponent,
			ActorID:    "integrations.applications",
			TargetKind: events.ParticipantApplication,
			TargetID:   app.ID.String(),
		})
		if err != nil {
			return nil, fmt.Errorf("applications: build event: %w", err)
		}
		if err := s.events.Emit(ctx, env); err != nil {
			return nil, fmt.Errorf("applications: emit event: %w", err)
		}
	}
	return app, nil
}

// Delete removes the Application and its secrets, or returns ErrNotFound.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	app, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	if !app.HasSecrets {
		return nil
	}
	return s.forgetSecrets(id)
}

// Open returns the application with that id or code and the whole
// input of a task for it: its config with its secrets laid over it —
// where both name a field, the secret one stands. Errors: ErrNotFound.
func (s *Service) Open(ctx context.Context, ref string) (*Application, json.RawMessage, error) {
	app, err := s.find(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	input := maps.Clone(normalizeConfig(app.Config))
	if app.HasSecrets {
		raw, err := s.secrets.Get(SecretKey(app.ID))
		if err != nil {
			return nil, nil, fmt.Errorf("applications: the secrets of %s: %w", app.Code, err)
		}
		var secrets map[string]any
		if err := json.Unmarshal([]byte(raw), &secrets); err != nil {
			return nil, nil, fmt.Errorf("applications: the secrets of %s are not a JSON object", app.Code)
		}
		maps.Copy(input, secrets)
	}
	whole, err := json.Marshal(input)
	if err != nil {
		return nil, nil, fmt.Errorf("applications: encode the input of %s: %w", app.Code, err)
	}
	return app, whole, nil
}

// Carrying returns the applications in service whose connector tags
// include every one of tags, ordered by name. With no tags it returns
// none.
func (s *Service) Carrying(ctx context.Context, tags []string) ([]*Application, error) {
	out := []*Application{}
	if len(tags) == 0 {
		return out, nil
	}
	all, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, app := range all {
		if !app.IsActive {
			continue
		}
		carries := true
		for _, tag := range tags {
			carries = carries && slices.Contains(app.RequiredConnectorTags, tag)
		}
		if carries {
			out = append(out, app)
		}
	}
	return out, nil
}

// find returns the application by its id or, failing that, its code.
func (s *Service) find(ctx context.Context, ref string) (*Application, error) {
	ref = strings.TrimSpace(ref)
	if id, err := uuid.Parse(ref); err == nil {
		return s.repo.GetByID(ctx, id)
	}
	return s.repo.GetByCode(ctx, ref)
}

func (s *Service) keepSecrets(id uuid.UUID, secrets map[string]any) error {
	if s.secrets == nil {
		return errors.New("applications: no secret manager to keep secrets in")
	}
	raw, err := json.Marshal(secrets)
	if err != nil {
		return fmt.Errorf("%w: secrets must be JSON", ErrInvalid)
	}
	if err := s.secrets.Set(SecretKey(id), string(raw)); err != nil {
		return fmt.Errorf("applications: keep the secrets of %s: %w", id, err)
	}
	return nil
}

func (s *Service) forgetSecrets(id uuid.UUID) error {
	if s.secrets == nil {
		return nil
	}
	if err := s.secrets.Delete(SecretKey(id)); err != nil && !errors.Is(err, secretmanagers.ErrNotFound) {
		return fmt.Errorf("applications: forget the secrets of %s: %w", id, err)
	}
	return nil
}

// translateInsertError maps a pgdriver unique-violation on
// uq_applications_code into ErrCodeAlreadyExists, and on
// uq_applications_instance_name into ErrNameTaken; everything else
// is returned verbatim so callers see the raw cause.
func translateInsertError(err error, code string) error {
	if err == nil {
		return nil
	}
	var pgErr pgdriver.Error
	if errors.As(err, &pgErr) {
		if pgErr.Field('C') == "23505" && strings.Contains(pgErr.Field('M'), "uq_applications_code") {
			return fmt.Errorf("%w: %s", ErrCodeAlreadyExists, code)
		}
		if pgErr.Field('C') == "23505" && strings.Contains(pgErr.Field('M'), "uq_applications_object_id") {
			return ErrObjectLinked
		}
		if pgErr.Field('C') == "23505" && strings.Contains(pgErr.Field('M'), "uq_applications_instance_name") {
			return ErrNameTaken
		}
	}
	return err
}

func normalizeConfig(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	return in
}

// normalizeTags trims the tags, drops the empty and the repeated ones
// and keeps the rest in the order given. Errors: ErrInvalid for more
// than 32 tags or one longer than 64 characters.
func normalizeTags(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, tag := range in {
		tag = strings.TrimSpace(tag)
		if tag == "" || slices.Contains(out, tag) {
			continue
		}
		if utf8.RuneCountInString(tag) > maxTagLength {
			return nil, fmt.Errorf("%w: a connector tag is at most %d characters", ErrInvalid, maxTagLength)
		}
		out = append(out, tag)
	}
	if len(out) > maxTags {
		return nil, fmt.Errorf("%w: at most %d connector tags", ErrInvalid, maxTags)
	}
	return out, nil
}
