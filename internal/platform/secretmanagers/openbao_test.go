// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package secretmanagers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeOpenBao stands in for OpenBao: a KV version 2 engine at `secret`
// and the Kubernetes auth method at `kubernetes`, which takes the
// service-account token saJWT for the role `backplane`.
type fakeOpenBao struct {
	mu      sync.Mutex
	secrets map[string]map[string]any // path in the engine → data
	tokens  map[string]bool
	logins  int
}

const saJWT = "pod-service-account-jwt"

func newFakeOpenBao(t *testing.T) (*fakeOpenBao, *httptest.Server) {
	t.Helper()
	f := &fakeOpenBao{secrets: map[string]map[string]any{}, tokens: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

// expire turns down every token given so far.
func (f *fakeOpenBao) expire() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens = map[string]bool{}
}

func (f *fakeOpenBao) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(code int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body) // a test server: a failed write shows as the client's error
	}
	denied := func() { answer(http.StatusForbidden, map[string]any{"errors": []string{"permission denied"}}) }

	if r.URL.Path == "/v1/auth/kubernetes/login" {
		var in struct{ JWT, Role string }
		_ = json.NewDecoder(r.Body).Decode(&in) // a bad body is the denial below
		if in.JWT != saJWT || in.Role != "backplane" {
			denied()
			return
		}
		f.logins++
		token := fmt.Sprintf("token-%d", f.logins)
		f.tokens[token] = true
		answer(http.StatusOK, map[string]any{"auth": map[string]any{"client_token": token, "lease_duration": 60}})
		return
	}
	if !f.tokens[r.Header.Get("X-Vault-Token")] {
		denied()
		return
	}
	meta := map[string]any{"version": 1, "created_time": "2026-12-08T10:00:00Z", "deletion_time": "", "destroyed": false}
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/secret/data/"):
		data, ok := f.secrets[strings.TrimPrefix(r.URL.Path, "/v1/secret/data/")]
		if !ok {
			answer(http.StatusNotFound, map[string]any{"errors": []string{}})
			return
		}
		answer(http.StatusOK, map[string]any{"data": map[string]any{"data": data, "metadata": meta}})
	case (r.Method == http.MethodPut || r.Method == http.MethodPost) && strings.HasPrefix(r.URL.Path, "/v1/secret/data/"):
		var in struct {
			Data map[string]any `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in) // a bad body is kept as no data and fails the test
		f.secrets[strings.TrimPrefix(r.URL.Path, "/v1/secret/data/")] = in.Data
		answer(http.StatusOK, map[string]any{"data": meta})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/secret/metadata/"):
		delete(f.secrets, strings.TrimPrefix(r.URL.Path, "/v1/secret/metadata/"))
		w.WriteHeader(http.StatusNoContent)
	default:
		answer(http.StatusNotFound, map[string]any{"errors": []string{}})
	}
}

func saTokenFile(t *testing.T, jwt string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte(jwt), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func openFake(t *testing.T, srv *httptest.Server, role string) (*OpenBao, error) {
	t.Helper()
	return NewOpenBao(OpenBaoConfig{
		Address: srv.URL, Mount: "secret", Path: "backplane",
		Auth: OpenBaoAuthKubernetes, Role: role, AuthMount: "kubernetes",
		ServiceAccountTokenFile: saTokenFile(t, saJWT),
	})
}

func TestOpenBaoGivesBackWhatWasSetAndForgetsWhatWasDeleted(t *testing.T) {
	fake, srv := newFakeOpenBao(t)
	p, err := openFake(t, srv, "backplane")
	if err != nil {
		t.Fatalf("NewOpenBao: %v", err)
	}

	if err := p.Set("applications/42", `{"password":"s3cret"}`); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, ok := fake.secrets["backplane/applications/42"]; !ok {
		t.Fatalf("Set kept nothing at backplane/applications/42; kept: %v", fake.secrets)
	}
	got, err := p.Get("applications/42")
	if err != nil || got != `{"password":"s3cret"}` {
		t.Fatalf("Get = %q, %v; want the value Set wrote", got, err)
	}

	if err := p.Delete("applications/42"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := p.Get("applications/42"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Delete: err = %v, want ErrNotFound", err)
	}
}

func TestOpenBaoGivesASectionPutByHandAsOneJSONObject(t *testing.T) {
	fake, srv := newFakeOpenBao(t)
	fake.secrets["backplane/postgres"] = map[string]any{"host": "postgres-rw", "port": 5432}
	p, err := openFake(t, srv, "backplane")
	if err != nil {
		t.Fatalf("NewOpenBao: %v", err)
	}
	got, err := p.Get("postgres")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	var section struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if err := json.Unmarshal([]byte(got), &section); err != nil || section.Host != "postgres-rw" || section.Port != 5432 {
		t.Fatalf("Get = %q (%v); want the section's fields, the port a number", got, err)
	}
}

func TestOpenBaoSaysAKeyThatIsNotThereIsNotFound(t *testing.T) {
	_, srv := newFakeOpenBao(t)
	p, err := openFake(t, srv, "backplane")
	if err != nil {
		t.Fatalf("NewOpenBao: %v", err)
	}
	if _, err := p.Get("nothing-here"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestOpenBaoLogsInAgainWhenItsTokenHasExpired(t *testing.T) {
	fake, srv := newFakeOpenBao(t)
	p, err := openFake(t, srv, "backplane")
	if err != nil {
		t.Fatalf("NewOpenBao: %v", err)
	}
	fake.expire()
	if err := p.Set("applications/7", "v"); err != nil {
		t.Fatalf("Set after the token expired: %v", err)
	}
	if fake.logins != 2 {
		t.Fatalf("logins = %d, want 2: one at start, one after the token expired", fake.logins)
	}
}

func TestOpenBaoTurnedDownAtStartFailsWithoutSayingTheToken(t *testing.T) {
	_, srv := newFakeOpenBao(t)
	_, err := openFake(t, srv, "someone-else")
	if err == nil {
		t.Fatal("NewOpenBao with a role OpenBao turns down: err = nil")
	}
	if strings.Contains(err.Error(), saJWT) {
		t.Fatalf("the error says the service-account token: %v", err)
	}
}

func TestFromEnvNamesWhatTheOpenBaoProviderIsMissing(t *testing.T) {
	t.Setenv("AURELION_SECRET_PROVIDER", "openbao")
	t.Setenv("AURELION_OPENBAO_ADDR", "http://127.0.0.1:1")
	t.Setenv("AURELION_OPENBAO_MOUNT", "secret")
	t.Setenv("AURELION_OPENBAO_PATH", "backplane")
	t.Setenv("AURELION_OPENBAO_AUTH", "kubernetes")
	t.Setenv("AURELION_OPENBAO_ROLE", "")
	t.Setenv("AURELION_OPENBAO_AUTH_MOUNT", "")
	_, err := FromEnv()
	if err == nil || !strings.Contains(err.Error(), "AURELION_OPENBAO_ROLE") || !strings.Contains(err.Error(), "AURELION_OPENBAO_AUTH_MOUNT") {
		t.Fatalf("err = %v, want it to name AURELION_OPENBAO_ROLE and AURELION_OPENBAO_AUTH_MOUNT", err)
	}
}
