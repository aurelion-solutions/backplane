// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
)

var hashShape = regexp.MustCompile(`^[0-9a-f]{64}$`)

// maxInstance is the longest instance name answered: a host name's limit.
const maxInstance = 253

// Instances is what the service needs of the connector registry: the
// key a connector was registered with.
type Instances interface {
	GetByInstanceID(ctx context.Context, instanceID string) (*connectors.ConnectorInstance, error)
}

// Publisher sends one part of a package to the one instance of a
// connector that asked for it. A part nobody waits for is dropped.
type Publisher interface {
	Publish(ctx context.Context, connector, instance string, raw []byte) error
}

// Sent is what a fetch was answered with.
type Sent struct {
	Connector string
	Instance  string
	SHA256    string
	// Parts is how many parts went; 0 when the package is not kept.
	Parts int
}

// Service holds the package use cases: keep a file, list what is kept,
// answer a connector that asks for one.
type Service struct {
	repo      Repository
	instances Instances
	publisher Publisher
	key       ed25519.PrivateKey
	now       func() time.Time
}

// NewService wires the use cases. key is the backplane's signing key —
// the private half of the one in every registration string. now may be
// nil — the default is time.Now (UTC).
func NewService(repo Repository, instances Instances, publisher Publisher, key ed25519.PrivateKey, now func() time.Time) (*Service, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("packages: the backplane's signing key must be an Ed25519 private key")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{repo: repo, instances: instances, publisher: publisher, key: key, now: now}, nil
}

// Add keeps a file under the hash of its content and returns it as
// kept: a content already kept stays under the name it came with first.
//
// Errors: ErrInvalidPackage.
func (s *Service) Add(ctx context.Context, name string, content []byte) (*Package, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "" || len(name) > 255 || strings.ContainsAny(name, "/\\\x00") || name == "." || name == "..":
		return nil, fmt.Errorf("%w: the name must be a file's name, not a path", ErrInvalidPackage)
	case len(content) == 0:
		return nil, fmt.Errorf("%w: the file is empty", ErrInvalidPackage)
	case len(content) > MaxBytes:
		return nil, fmt.Errorf("%w: the file is larger than %d MiB", ErrInvalidPackage, MaxBytes>>20)
	}
	sum := sha256.Sum256(content)
	p := &Package{
		SHA256:  hex.EncodeToString(sum[:]),
		Name:    name,
		Size:    int64(len(content)),
		AddedAt: s.now().Truncate(time.Millisecond),
	}
	if err := s.repo.Add(ctx, p, content); err != nil {
		return nil, fmt.Errorf("packages: keep %s: %w", name, err)
	}
	return s.repo.Get(ctx, p.SHA256)
}

// List returns every package kept, newest first.
func (s *Service) List(ctx context.Context) ([]*Package, error) {
	return s.repo.List(ctx)
}

// Delete forgets the package with that hash, or returns ErrPackageNotFound.
func (s *Service) Delete(ctx context.Context, sha256 string) error {
	if !hashShape.MatchString(sha256) {
		return ErrPackageNotFound
	}
	return s.repo.Delete(ctx, sha256)
}

// Answer answers one fetch off the results exchange: the package it
// names, in signed parts, to the instance that asked and no other. A
// package that is not kept is answered with one message of no parts, so
// the connector says so at once and does not wait.
//
// A fetch is answered only when it is signed with the registered key of
// the connector it is from and was sent within wire.MaxSkew: the
// connector stopped waiting for an older one long ago. Anything else is
// ErrFetchRefused, and nothing is sent.
func (s *Service) Answer(ctx context.Context, raw []byte) (Sent, error) {
	from, err := wire.Sender(raw)
	if err != nil {
		return Sent{}, fmt.Errorf("%w: not an envelope", ErrFetchRefused)
	}
	inst, err := s.instances.GetByInstanceID(ctx, from)
	if err != nil {
		if errors.Is(err, connectors.ErrInstanceNotFound) {
			return Sent{}, fmt.Errorf("%w: %q is not registered", ErrFetchRefused, from)
		}
		return Sent{}, err
	}
	now := s.now()
	env, err := wire.Read(raw, inst.InstanceID, wire.Center, inst.SigningKey, now)
	if err != nil {
		return Sent{}, fmt.Errorf("%w: %v", ErrFetchRefused, err)
	}
	if env.Type != wire.TypeFetch {
		return Sent{}, fmt.Errorf("%w: a %q, not a fetch", ErrFetchRefused, env.Type)
	}
	var fetch wire.Fetch
	if err := json.Unmarshal(env.Body, &fetch); err != nil || !hashShape.MatchString(fetch.SHA256) || fetch.Instance == "" || len(fetch.Instance) > maxInstance {
		return Sent{}, fmt.Errorf("%w: names no package or no instance", ErrFetchRefused)
	}

	content, err := s.repo.Content(ctx, fetch.SHA256)
	if err != nil && !errors.Is(err, ErrPackageNotFound) {
		return Sent{}, fmt.Errorf("packages: read %s: %w", fetch.SHA256, err)
	}
	sent := Sent{Connector: inst.InstanceID, Instance: fetch.Instance, SHA256: fetch.SHA256}
	if err == nil {
		sent.Parts = max(1, (len(content)+PartBytes-1)/PartBytes)
	}
	send := func(part int, data []byte) error {
		body, err := json.Marshal(wire.PackagePart{SHA256: fetch.SHA256, Part: part, Parts: sent.Parts, Data: data})
		if err != nil {
			return fmt.Errorf("packages: encode part: %w", err)
		}
		msg, err := wire.Sign(wire.Envelope{
			Type:          wire.TypePackage,
			ID:            wire.NewID(),
			CorrelationID: env.CorrelationID,
			CausationID:   &env.ID,
			From:          wire.Center,
			To:            inst.InstanceID,
			At:            now,
			Body:          body,
		}, s.key)
		if err != nil {
			return err
		}
		if err := s.publisher.Publish(ctx, inst.InstanceID, fetch.Instance, msg); err != nil {
			return fmt.Errorf("packages: send part %d of %d to %s: %w", part, sent.Parts, inst.InstanceID, err)
		}
		return nil
	}
	if sent.Parts == 0 {
		return sent, send(0, []byte{})
	}
	for part := 1; part <= sent.Parts; part++ {
		if err := send(part, content[(part-1)*PartBytes:min(part*PartBytes, len(content))]); err != nil {
			return sent, err
		}
	}
	return sent, nil
}
