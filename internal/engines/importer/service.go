// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package importer

import (
	"context"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
)

// Service lands a provider's Payload into Glyph: users go to the directory;
// clients are generated as config-as-code (cartridge YAML + secret in the
// secret manager). It is provider-agnostic — it never decodes a source export.
type Service struct {
	sink       DirectorySink
	cartridges CartridgeWriter
	secrets    SecretWriter
}

// NewService wires the engine. cartridges / secrets may be nil — then clients
// are counted as skipped rather than written.
func NewService(sink DirectorySink, cartridges CartridgeWriter, secrets SecretWriter) *Service {
	return &Service{sink: sink, cartridges: cartridges, secrets: secrets}
}

// Import creates a directory user for every Payload user not already present
// (idempotent by username), generates cartridge scaffolding for every usable
// client, and reports what it did. provider names the source product (for the
// report and the customer clients land under).
func (s *Service) Import(ctx context.Context, tenantID uuid.UUID, provider string, p *Payload) (*ImportReport, error) {
	report := &ImportReport{
		Provider:    provider,
		Group:       p.Group,
		GroupsFound: p.GroupsFound,
	}

	for _, u := range p.Users {
		username := strings.TrimSpace(u.Username)
		if username == "" {
			continue
		}
		exists, err := s.sink.Exists(ctx, tenantID, username)
		if err != nil {
			return nil, err
		}
		if exists {
			report.UsersSkipped++
			continue
		}
		if err := s.sink.Create(ctx, &ImportedUser{
			TenantID:     tenantID,
			Username:     username,
			Email:        strings.TrimSpace(u.Email),
			DisplayName:  u.DisplayName,
			PasswordHash: u.PasswordHash,
			Status:       statusFor(u.Enabled, u.PasswordHash != ""),
		}); err != nil {
			return nil, err
		}
		report.UsersImported++
	}

	s.importClients(provider, p, report)
	return report, nil
}

// statusFor maps source enabled + whether a password migrated to a Glyph
// status: a disabled user is `suspended`; an enabled user with a migrated
// password is `active` (can sign in immediately); an enabled user without one
// is `invited` (must set a password).
func statusFor(enabled, hasPassword bool) string {
	switch {
	case !enabled:
		return statusSuspended
	case hasPassword:
		return statusActive
	default:
		return statusInvited
	}
}

// importClients generates a config-as-code cartridge manifest for every client
// carrying a usable grant, writing the YAML among the customer's cartridges and a confidential
// client's secret into the secret manager (never into git). Clients with no
// grant are skipped. A nil cartridge writer disables import entirely.
func (s *Service) importClients(provider string, p *Payload, report *ImportReport) {
	if s.cartridges == nil || len(p.Clients) == 0 {
		report.ClientsSkipped = len(p.Clients)
		return
	}
	customer := customerName(provider, p.Group)
	for _, c := range p.Clients {
		manifest, secret, ok := manifestFor(c, customer)
		if !ok {
			report.ClientsSkipped++
			continue
		}
		// A confidential client's secret goes to the secret manager; the
		// manifest only references it. Skip the client if we cannot store it.
		if manifest.SecretRef != "" {
			if s.secrets == nil || s.secrets.PutSecret(manifest.SecretRef, secret) != nil {
				report.ClientsSkipped++
				continue
			}
		}
		out, err := yaml.Marshal(manifest)
		if err != nil {
			report.ClientsSkipped++
			continue
		}
		if s.cartridges.WriteClient(customer, manifest.ClientID, string(out)) != nil {
			report.ClientsSkipped++
			continue
		}
		report.ClientsImported++
	}
	if report.ClientsImported > 0 {
		report.Customer = customer
	}
}

// manifestFor turns a neutral client into a cartridge manifest. Returns
// ok=false when the client carries no grant. For a confidential client,
// secret is the plaintext to stash in the secret manager.
func manifestFor(c ImportClient, customer string) (cartridges.ClientManifest, string, bool) {
	if len(c.GrantTypes) == 0 {
		return cartridges.ClientManifest{}, "", false
	}
	m := cartridges.ClientManifest{
		ClientID:     c.ClientID,
		Name:         c.Name,
		GrantTypes:   c.GrantTypes,
		Scopes:       c.Scopes,
		RedirectURIs: c.RedirectURIs,
	}
	if c.Public {
		m.Type = typePublic
		return m, "", true
	}
	m.Type = typeConfidential
	m.SecretRef = secretRef(customer, c.ClientID)
	return m, c.Secret, true
}

// secretRef is the deterministic secret-manager key for a confidential
// client's secret. Stable so a re-import overwrites the same key.
func secretRef(customer, clientID string) string {
	return "oauth_client_" + slug(customer) + "_" + slug(clientID) + "_secret"
}

// customerName is the customer a source's clients land under:
// "<provider>-<group>" (e.g. "keycloak-acme"), or "<provider>-import" when the
// payload carries no group.
func customerName(provider, group string) string {
	g := slug(group)
	if g == "" {
		return slug(provider) + "-import"
	}
	return slug(provider) + "-" + g
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slug lowercases and replaces runs of non-alphanumerics with a single dash.
func slug(s string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}
