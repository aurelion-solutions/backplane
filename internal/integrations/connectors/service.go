// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
)

// Service holds the connector-registry use cases. The heartbeat
// consumer and HTTP handlers call into this layer.
type Service struct {
	repo   Repository
	center ed25519.PublicKey
	now    func() time.Time
}

// NewService wires the use case. center is the backplane's public
// signing key: it goes into every registration string, so a connector
// runs only what the backplane signed. now may be nil — the default is
// time.Now (UTC).
func NewService(repo Repository, center ed25519.PublicKey, now func() time.Time) (*Service, error) {
	if len(center) != ed25519.PublicKeySize {
		return nil, errors.New("connectors: the backplane's signing key must be an Ed25519 public key")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{repo: repo, center: center, now: now}, nil
}

// Register registers a connector under name and returns its row with
// the registration string. The string is returned this once: only the
// public keys derived from its secret are kept. Registering a name
// again gives a new string, and the old one stops working.
//
// tags say what the connector may be sent: a task goes only to a
// connector that carries every tag asked for. They are given here, by
// whoever registers it, never by the connector. With tags nil a name
// registered before keeps the tags it has.
//
// Errors: ErrInvalidName, ErrInvalidTags.
func (s *Service) Register(ctx context.Context, name string, tags []string) (*ConnectorInstance, string, error) {
	if tags != nil {
		var err error
		if tags, err = NormalizeTags(tags); err != nil {
			return nil, "", err
		}
	}
	reg, err := wire.NewRegistration(name, s.center)
	if err != nil {
		if errors.Is(err, wire.ErrBadName) {
			return nil, "", ErrInvalidName
		}
		return nil, "", err
	}
	inst, err := s.repo.Register(ctx, reg.Name, reg.Keys.Signing, reg.Keys.Sealing[:], tags, s.now())
	if err != nil {
		return nil, "", err
	}
	return inst, reg.Text, nil
}

// SetTags gives the connector registered as instanceID these tags in
// place of the ones it has. The registration and its keys stay.
//
// Errors: ErrInvalidTags, ErrInstanceNotFound.
func (s *Service) SetTags(ctx context.Context, instanceID string, tags []string) (*ConnectorInstance, error) {
	tags, err := NormalizeTags(tags)
	if err != nil {
		return nil, err
	}
	return s.repo.SetTags(ctx, instanceID, tags, s.now())
}

// Remove deletes a registration, or returns ErrInstanceNotFound. The
// connector's heartbeats are refused from then on.
func (s *Service) Remove(ctx context.Context, instanceID string) error {
	return s.repo.Delete(ctx, instanceID)
}

// AcceptHeartbeat takes one message off the heartbeat exchange. It is
// acted on only when it comes from a registered name, is signed with
// that name's registered key, and announces exactly the registered
// keys. Anything else is ErrHeartbeatRefused and changes nothing.
func (s *Service) AcceptHeartbeat(ctx context.Context, raw []byte) (*ConnectorInstance, error) {
	from, err := wire.Sender(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: not an envelope", ErrHeartbeatRefused)
	}
	inst, err := s.repo.GetByInstanceID(ctx, from)
	if err != nil {
		if errors.Is(err, ErrInstanceNotFound) {
			return nil, fmt.Errorf("%w: %q is not registered", ErrHeartbeatRefused, from)
		}
		return nil, err
	}
	now := s.now()
	env, err := wire.Read(raw, inst.InstanceID, wire.Center, inst.SigningKey, now)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHeartbeatRefused, err)
	}
	if env.Type != wire.TypeHeartbeat {
		return nil, fmt.Errorf("%w: a %q, not a heartbeat", ErrHeartbeatRefused, env.Type)
	}
	var body wire.Heartbeat
	if err := json.Unmarshal(env.Body, &body); err != nil {
		return nil, fmt.Errorf("%w: body does not parse", ErrHeartbeatRefused)
	}
	if !sameKey(body.SigningKey, inst.SigningKey) || !sameKey(body.SealingKey, inst.SealingKey) {
		return nil, fmt.Errorf("%w: announces other keys than the registered ones", ErrHeartbeatRefused)
	}
	if err := checkTarget(body.Target); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHeartbeatRefused, err)
	}
	return s.repo.RecordHeartbeat(ctx, inst.InstanceID, HeartbeatFacts{
		Kind:          body.Kind,
		Software:      body.Software,
		Operations:    body.Operations,
		Instance:      body.Instance,
		EveryInstance: body.EveryInstance,
		Target:        body.Target,
	}, now)
}

var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// checkTarget refuses a target description a form could not be drawn
// from: a field without a usable name, of an unknown type, or twice.
func checkTarget(fields []wire.TargetField) error {
	seen := make(map[string]bool, len(fields))
	for _, f := range fields {
		if !fieldName.MatchString(f.Name) {
			return fmt.Errorf("target field %q: a name is lowercase letters, digits and _", f.Name)
		}
		switch f.Type {
		case wire.FieldString, wire.FieldInteger, wire.FieldBoolean, wire.FieldList:
		default:
			return fmt.Errorf("target field %q: unknown type %q", f.Name, f.Type)
		}
		if seen[f.Name] {
			return fmt.Errorf("target field %q is announced twice", f.Name)
		}
		seen[f.Name] = true
	}
	return nil
}

func orNoFields(fields []wire.TargetField) []wire.TargetField {
	if fields == nil {
		return []wire.TargetField{}
	}
	return fields
}

func sameKey(announced string, registered []byte) bool {
	raw, err := base64.StdEncoding.DecodeString(announced)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(raw, registered) == 1
}

// Get returns the instance by external instance_id or ErrInstanceNotFound.
func (s *Service) Get(ctx context.Context, instanceID string) (*ConnectorInstance, error) {
	return s.repo.GetByInstanceID(ctx, instanceID)
}

// Alive names the instances of a connector that said they were alive
// lately, by the names they give themselves.
func (s *Service) Alive(ctx context.Context, instanceID string) ([]string, error) {
	return s.repo.Alive(ctx, instanceID, s.now())
}

// List returns every registered instance ordered by instance_id ASC.
func (s *Service) List(ctx context.Context) ([]*ConnectorInstance, error) {
	return s.repo.List(ctx)
}

// ListOnline returns instances within the online threshold of now().
func (s *Service) ListOnline(ctx context.Context) ([]*ConnectorInstance, error) {
	return s.repo.ListOnline(ctx, s.now())
}

// SelectFor names the connector a task for requiredTags and operation
// goes to: the first by name of those that carry every required tag,
// announce the operation and are online.
//
// Errors: ErrNoMatchingInstance, wrapped in why there is none.
func (s *Service) SelectFor(ctx context.Context, requiredTags []string, operation string) (*ConnectorInstance, error) {
	all, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	return Choose(all, requiredTags, operation, s.now())
}

// MatchingForTags returns every instance that carries all of
// requiredTags — only the online ones with onlineOnly. Implements the
// applications.MatchingProvider contract without forcing the
// applications package to import connectors directly.
func (s *Service) MatchingForTags(ctx context.Context, requiredTags []string, onlineOnly bool) ([]*ConnectorInstance, error) {
	now := s.now()
	var pool []*ConnectorInstance
	var err error
	if onlineOnly {
		pool, err = s.repo.ListOnline(ctx, now)
	} else {
		pool, err = s.repo.List(ctx)
	}
	if err != nil {
		return nil, err
	}
	return Matching(pool, requiredTags), nil
}
