// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

// memCodeStore is an in-memory CodeStore. Consume deletes on read, so a
// replay finds nothing — the single-use property under test.
type memCodeStore struct {
	mu sync.Mutex
	m  map[string]*StoredCode
}

func newMemCodeStore() *memCodeStore { return &memCodeStore{m: map[string]*StoredCode{}} }

func (s *memCodeStore) Save(_ context.Context, code *StoredCode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *code
	s.m[code.CodeHash] = &cp
	return nil
}

func (s *memCodeStore) Consume(_ context.Context, _ uuid.UUID, codeHash string) (*StoredCode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.m[codeHash]
	if !ok {
		return nil, errors.New("not found")
	}
	delete(s.m, codeHash)
	return c, nil
}

// fakePeople says every subject is this person.
type fakePeople Person

func (f fakePeople) Person(context.Context, uuid.UUID, uuid.UUID, string) (*Person, error) {
	p := Person(f)
	return &p, nil
}

// authCodeService wires a service with a real code store + a public client
// that allows the authorization_code grant.
func authCodeService(t *testing.T, tenant uuid.UUID, codes CodeStore) *Service {
	t.Helper()
	signer, err := NewSigner("")
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	client := &Client{
		TenantID:     tenant,
		ClientID:     "app",
		Type:         TypePublic,
		GrantTypes:   []string{GrantAuthorizationCode},
		Scopes:       []string{"openid", "profile"},
		RedirectURIs: []string{"https://app.example/cb"},
	}
	return NewService(fakeStore{c: client}, codes, fakePeople{Username: "alice"}, signer, "https://issuer.test", time.Hour, time.Minute)
}

// pkce returns a verifier and its S256 challenge.
func pkce() (verifier, challenge string) {
	verifier = "verifier-0123456789-abcdefghijklmnop"
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func sampleAuthorize(tenant uuid.UUID, challenge string) AuthorizeRequest {
	return AuthorizeRequest{
		TenantID:            tenant,
		ClientID:            "app",
		RedirectURI:         "https://app.example/cb",
		ResponseType:        ResponseTypeCode,
		Scope:               "openid profile",
		State:               "xyz",
		CodeChallenge:       challenge,
		CodeChallengeMethod: pkceMethodS256,
		Nonce:               "n-123",
		SubjectID:           uuid.New(),
		SessionID:           uuid.New(),
	}
}

func TestAuthorizeAndExchangeRoundtrip(t *testing.T) {
	tenant := uuid.New()
	codes := newMemCodeStore()
	svc := authCodeService(t, tenant, codes)
	verifier, challenge := pkce()

	req := sampleAuthorize(tenant, challenge)
	res, err := svc.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if res.Code == "" || res.State != "xyz" {
		t.Fatalf("bad authorize result: %+v", res)
	}

	tok, err := svc.ExchangeCode(context.Background(), CodeExchangeRequest{
		TenantID:     tenant,
		Code:         res.Code,
		RedirectURI:  "https://app.example/cb",
		ClientID:     "app",
		CodeVerifier: verifier,
	})
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if tok.AccessToken == "" {
		t.Error("no access token")
	}
	if tok.IDToken == "" {
		t.Fatal("openid scope but no id_token")
	}

	// id_token must verify and carry the OIDC claims.
	parsed, err := jwt.Parse([]byte(tok.IDToken),
		jwt.WithKeySet(svc.JWKS()), jwt.WithValidate(true))
	if err != nil {
		t.Fatalf("id_token parse: %v", err)
	}
	sub, _ := parsed.Subject()
	if sub != req.SubjectID.String() {
		t.Errorf("id_token sub = %q, want %q", sub, req.SubjectID)
	}
	aud, _ := parsed.Audience()
	if len(aud) != 1 || aud[0] != "app" {
		t.Errorf("id_token aud = %v, want [app]", aud)
	}
	var nonce, pu, sid string
	_ = parsed.Get("sid", &sid)
	if sid != req.SessionID.String() {
		t.Errorf("id_token sid = %q, want %q", sid, req.SessionID)
	}
	_ = parsed.Get("nonce", &nonce)
	_ = parsed.Get("preferred_username", &pu)
	if nonce != "n-123" {
		t.Errorf("id_token nonce = %q, want n-123", nonce)
	}
	if pu != "alice" {
		t.Errorf("id_token preferred_username = %q, want alice", pu)
	}
}

func TestExchangeCodeSingleUse(t *testing.T) {
	tenant := uuid.New()
	svc := authCodeService(t, tenant, newMemCodeStore())
	verifier, challenge := pkce()
	res, err := svc.Authorize(context.Background(), sampleAuthorize(tenant, challenge))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	exchange := func() error {
		_, err := svc.ExchangeCode(context.Background(), CodeExchangeRequest{
			TenantID: tenant, Code: res.Code, RedirectURI: "https://app.example/cb",
			ClientID: "app", CodeVerifier: verifier,
		})
		return err
	}
	if err := exchange(); err != nil {
		t.Fatalf("first exchange: %v", err)
	}
	if err := exchange(); !errors.Is(err, ErrInvalidGrant) {
		t.Errorf("replay err = %v, want ErrInvalidGrant", err)
	}
}

func TestExchangeCodePKCEMismatch(t *testing.T) {
	tenant := uuid.New()
	svc := authCodeService(t, tenant, newMemCodeStore())
	_, challenge := pkce()
	res, err := svc.Authorize(context.Background(), sampleAuthorize(tenant, challenge))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	_, err = svc.ExchangeCode(context.Background(), CodeExchangeRequest{
		TenantID: tenant, Code: res.Code, RedirectURI: "https://app.example/cb",
		ClientID: "app", CodeVerifier: "wrong-verifier",
	})
	if !errors.Is(err, ErrInvalidGrant) {
		t.Errorf("err = %v, want ErrInvalidGrant", err)
	}
}

func TestExchangeCodeRedirectMismatch(t *testing.T) {
	tenant := uuid.New()
	svc := authCodeService(t, tenant, newMemCodeStore())
	verifier, challenge := pkce()
	res, err := svc.Authorize(context.Background(), sampleAuthorize(tenant, challenge))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	_, err = svc.ExchangeCode(context.Background(), CodeExchangeRequest{
		TenantID: tenant, Code: res.Code, RedirectURI: "https://evil.example/cb",
		ClientID: "app", CodeVerifier: verifier,
	})
	if !errors.Is(err, ErrInvalidGrant) {
		t.Errorf("err = %v, want ErrInvalidGrant", err)
	}
}

func TestAuthorizeRejectsUnregisteredRedirect(t *testing.T) {
	tenant := uuid.New()
	svc := authCodeService(t, tenant, newMemCodeStore())
	_, challenge := pkce()
	req := sampleAuthorize(tenant, challenge)
	req.RedirectURI = "https://evil.example/cb"
	_, err := svc.Authorize(context.Background(), req)
	if !errors.Is(err, ErrInvalidRedirectURI) {
		t.Errorf("err = %v, want ErrInvalidRedirectURI", err)
	}
}

func TestRedirectOnLoopbackTakesAnyPort(t *testing.T) {
	registered := []string{"http://127.0.0.1/callback", "http://[::1]/callback"}
	for _, uri := range []string{
		"http://127.0.0.1:53682/callback",
		"http://[::1]:8080/callback",
	} {
		if !redirectRegistered(registered, uri) {
			t.Errorf("%s refused, want accepted", uri)
		}
	}
	for _, uri := range []string{
		"http://127.0.0.1:53682/other",        // another path
		"http://127.0.0.1:53682/callback?x=1", // a query added
		"https://127.0.0.1:53682/callback",    // another scheme
		"http://localhost:53682/callback",     // a name, not the address
		"http://127.0.0.1.evil.example:80/callback",
		"http://user@127.0.0.1:53682/callback",
	} {
		if redirectRegistered(registered, uri) {
			t.Errorf("%s accepted, want refused", uri)
		}
	}
	if redirectRegistered([]string{"https://app.example/cb"}, "https://app.example:8443/cb") {
		t.Error("a port added to a non-loopback redirect was accepted")
	}
}

func TestAuthorizeRequiresPKCE(t *testing.T) {
	tenant := uuid.New()
	svc := authCodeService(t, tenant, newMemCodeStore())
	req := sampleAuthorize(tenant, "")
	req.CodeChallenge = ""
	_, err := svc.Authorize(context.Background(), req)
	if !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("err = %v, want ErrInvalidRequest", err)
	}
}

func TestAuthorizeRejectsUnauthorizedGrant(t *testing.T) {
	tenant := uuid.New()
	// Client without authorization_code in its grant list.
	signer, _ := NewSigner("")
	client := &Client{
		TenantID: tenant, ClientID: "app", Type: TypePublic,
		GrantTypes:   []string{GrantClientCredentials},
		Scopes:       []string{"openid"},
		RedirectURIs: []string{"https://app.example/cb"},
	}
	svc := NewService(fakeStore{c: client}, newMemCodeStore(), fakePeople{}, signer, "https://issuer.test", time.Hour, time.Minute)
	_, challenge := pkce()
	_, err := svc.Authorize(context.Background(), sampleAuthorize(tenant, challenge))
	if !errors.Is(err, ErrUnauthorizedClient) {
		t.Errorf("err = %v, want ErrUnauthorizedClient", err)
	}
}

func TestExchangeCodeExpired(t *testing.T) {
	tenant := uuid.New()
	codes := newMemCodeStore()
	svc := authCodeService(t, tenant, codes)
	verifier, challenge := pkce()
	// Mint normally, then rewind the clock so the code is past expiry.
	res, err := svc.Authorize(context.Background(), sampleAuthorize(tenant, challenge))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	svc.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	_, err = svc.ExchangeCode(context.Background(), CodeExchangeRequest{
		TenantID: tenant, Code: res.Code, RedirectURI: "https://app.example/cb",
		ClientID: "app", CodeVerifier: verifier,
	})
	if !errors.Is(err, ErrInvalidGrant) {
		t.Errorf("err = %v, want ErrInvalidGrant", err)
	}
}

// roleService is a service whose client lets in only its admins and
// viewers; the person is whoever *who is at the moment.
func roleService(t *testing.T, who *Person) *Service {
	t.Helper()
	signer, err := NewSigner("")
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{
		ClientID: "app", Type: TypePublic, GrantTypes: []string{GrantAuthorizationCode},
		Scopes: []string{"openid", "profile", "email"}, RedirectURIs: []string{"https://app.example/cb"},
		Roles: []string{"admin", "viewer"},
	}
	return NewService(fakeStore{c: client}, newMemCodeStore(), currentPerson{who}, signer,
		"https://issuer.test", time.Hour, time.Minute)
}

type currentPerson struct{ p *Person }

func (c currentPerson) Person(context.Context, uuid.UUID, uuid.UUID, string) (*Person, error) {
	p := *c.p
	return &p, nil
}

func TestAPersonWithoutARoleInTheProductIsNotLetIn(t *testing.T) {
	_, challenge := pkce()
	for _, role := range []string{"", "a role the product dropped"} {
		svc := roleService(t, &Person{Username: "alice", Role: role})
		if _, err := svc.Authorize(context.Background(), sampleAuthorize(uuid.New(), challenge)); !errors.Is(err, ErrAccessDenied) {
			t.Errorf("role %q: err = %v, want ErrAccessDenied", role, err)
		}
	}
}

func TestIDTokenTellsTheRoleAndWhatTheScopesAskFor(t *testing.T) {
	svc := roleService(t, &Person{Username: "alice", Email: "alice@example.com", DisplayName: "Alice", Role: "viewer"})
	verifier, challenge := pkce()
	for scope, want := range map[string]map[string]string{
		"openid":               {"role": "viewer"},
		"openid profile email": {"role": "viewer", "name": "Alice", "email": "alice@example.com"},
	} {
		req := sampleAuthorize(uuid.New(), challenge)
		req.Scope = scope
		res, err := svc.Authorize(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		tok, err := svc.ExchangeCode(context.Background(), CodeExchangeRequest{
			Code: res.Code, RedirectURI: "https://app.example/cb", ClientID: "app", CodeVerifier: verifier,
		})
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := jwt.Parse([]byte(tok.IDToken), jwt.WithKeySet(svc.JWKS()))
		if err != nil {
			t.Fatal(err)
		}
		for _, claim := range []string{"role", "name", "email"} {
			var got string
			_ = parsed.Get(claim, &got)
			if got != want[claim] {
				t.Errorf("scope %q: %s = %q, want %q", scope, claim, got, want[claim])
			}
		}
	}
}

func TestACodeIsNoGoodOnceThePersonLostTheirRole(t *testing.T) {
	who := &Person{Username: "alice", Role: "admin"}
	svc := roleService(t, who)
	verifier, challenge := pkce()
	res, err := svc.Authorize(context.Background(), sampleAuthorize(uuid.New(), challenge))
	if err != nil {
		t.Fatal(err)
	}
	who.Role = ""
	_, err = svc.ExchangeCode(context.Background(), CodeExchangeRequest{
		Code: res.Code, RedirectURI: "https://app.example/cb", ClientID: "app", CodeVerifier: verifier,
	})
	if !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("err = %v, want ErrInvalidGrant", err)
	}
}
