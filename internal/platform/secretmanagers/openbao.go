// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package secretmanagers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/openbao/openbao/api/auth/kubernetes/v2"
	"github.com/openbao/openbao/api/v2"
)

// OpenBao keeps secrets in an OpenBao KV version 2 engine: each key a
// secret of its own at <mount>/<path>/<key>.
//
// Set writes {"value": <string>}; Get gives that string back. A secret
// written by hand with fields of its own — a settings section such as
// postgres, put with `bao kv put` — is given back as its fields in one
// JSON object, the way File gives back a nested object. Delete forgets
// every version of a key.
//
// The token is had by logging in (Kubernetes: the pod's service-account
// token) or read from a file. When OpenBao turns a request down because
// the token has expired, it is had again once and the request repeated.
//
// Safe for concurrent use.
type OpenBao struct {
	client *api.Client
	kv     *api.KVv2
	prefix string
	login  func(ctx context.Context, c *api.Client) error

	mu sync.Mutex
}

// OpenBaoAuth is how the provider has its token.
type OpenBaoAuth string

const (
	// OpenBaoAuthToken reads the token from a file.
	OpenBaoAuthToken OpenBaoAuth = "token"
	// OpenBaoAuthKubernetes logs in with the pod's service-account token.
	OpenBaoAuthKubernetes OpenBaoAuth = "kubernetes"
)

// OpenBaoConfig says where the secrets are and how to reach them.
type OpenBaoConfig struct {
	// Address of OpenBao, such as https://openbao.aurelion:8200.
	Address string
	// Mount is the KV version 2 engine's mount, such as secret.
	Mount string
	// Path is the folder in the engine every key is under, such as backplane.
	Path string

	Auth OpenBaoAuth
	// TokenFile holds the token, for OpenBaoAuthToken.
	TokenFile string
	// Role and AuthMount are the Kubernetes auth method's role and mount,
	// for OpenBaoAuthKubernetes; ServiceAccountTokenFile is the pod's
	// token, or the default path in a pod when empty.
	Role                    string
	AuthMount               string
	ServiceAccountTokenFile string
}

// openBaoTimeout bounds every request, a login included.
const openBaoTimeout = 15 * time.Second

// NewOpenBao opens the store and has a token at once, so a store that
// cannot be reached or turns the token down fails at start.
func NewOpenBao(cfg OpenBaoConfig) (*OpenBao, error) {
	login, err := openBaoLogin(cfg)
	if err != nil {
		return nil, err
	}
	conf := api.DefaultConfig()
	if conf.Error != nil {
		return nil, fmt.Errorf("openbao: %w", conf.Error)
	}
	conf.Address = cfg.Address
	client, err := api.NewClient(conf)
	if err != nil {
		return nil, fmt.Errorf("openbao: %w", err)
	}
	client.ClearToken()

	p := &OpenBao{
		client: client,
		kv:     client.KVv2(cfg.Mount),
		prefix: strings.Trim(cfg.Path, "/"),
		login:  login,
	}
	ctx, cancel := context.WithTimeout(context.Background(), openBaoTimeout)
	defer cancel()
	if err := p.relogin(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

func openBaoLogin(cfg OpenBaoConfig) (func(context.Context, *api.Client) error, error) {
	switch cfg.Auth {
	case OpenBaoAuthToken:
		return func(_ context.Context, c *api.Client) error {
			raw, err := os.ReadFile(cfg.TokenFile)
			if err != nil {
				return fmt.Errorf("openbao: reading the token: %w", err)
			}
			token := strings.TrimSpace(string(raw))
			if token == "" {
				return fmt.Errorf("openbao: the token file %s is empty", cfg.TokenFile)
			}
			c.SetToken(token)
			return nil
		}, nil
	case OpenBaoAuthKubernetes:
		opts := []kubernetes.LoginOption{kubernetes.WithMountPath(cfg.AuthMount)}
		if cfg.ServiceAccountTokenFile != "" {
			opts = append(opts, kubernetes.WithServiceAccountTokenPath(cfg.ServiceAccountTokenFile))
		}
		return func(ctx context.Context, c *api.Client) error {
			method, err := kubernetes.NewKubernetesAuth(cfg.Role, opts...)
			if err != nil {
				return fmt.Errorf("openbao: %w", err)
			}
			if _, err := c.Auth().Login(ctx, method); err != nil {
				return fmt.Errorf("openbao: logging in as role %q: %w", cfg.Role, err)
			}
			return nil
		}, nil
	default:
		return nil, fmt.Errorf("openbao: auth %q is neither %q nor %q", cfg.Auth, OpenBaoAuthToken, OpenBaoAuthKubernetes)
	}
}

func (p *OpenBao) relogin(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.login(ctx, p.client)
}

// do runs op, and once more with a new token when OpenBao turned the
// one it had down.
func (p *OpenBao) do(op func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), openBaoTimeout)
	defer cancel()
	err := op(ctx)
	var re *api.ResponseError
	if !errors.As(err, &re) || re.StatusCode != http.StatusForbidden {
		return err
	}
	if err := p.relogin(ctx); err != nil {
		return err
	}
	return op(ctx)
}

func (p *OpenBao) path(key string) string {
	if p.prefix == "" {
		return key
	}
	return p.prefix + "/" + key
}

// Get implements Manager.
func (p *OpenBao) Get(key string) (string, error) {
	var out string
	err := p.do(func(ctx context.Context) error {
		s, err := p.kv.Get(ctx, p.path(key))
		if errors.Is(err, api.ErrSecretNotFound) || (err == nil && s.Data == nil) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("openbao: get %s: %w", key, err)
		}
		if v, ok := s.Data["value"].(string); ok && len(s.Data) == 1 {
			out = v
			return nil
		}
		raw, err := json.Marshal(s.Data)
		if err != nil {
			return fmt.Errorf("openbao: get %s: %w", key, err)
		}
		out = string(raw)
		return nil
	})
	return out, err
}

// Set implements Mutator.
func (p *OpenBao) Set(key, value string) error {
	return p.do(func(ctx context.Context) error {
		if _, err := p.kv.Put(ctx, p.path(key), map[string]any{"value": value}); err != nil {
			return fmt.Errorf("openbao: set %s: %w", key, err)
		}
		return nil
	})
}

// Delete implements Mutator. Every version of the key is forgotten; a
// key that is not there is no error.
func (p *OpenBao) Delete(key string) error {
	return p.do(func(ctx context.Context) error {
		if err := p.kv.DeleteMetadata(ctx, p.path(key)); err != nil {
			return fmt.Errorf("openbao: delete %s: %w", key, err)
		}
		return nil
	})
}

// openBaoConfigFromEnv reads the store's coordinates from the
// environment. Nothing is assumed: a variable that is needed and not
// set is an error naming it.
func openBaoConfigFromEnv() (OpenBaoConfig, error) {
	var missing []string
	need := func(name string) string {
		v := os.Getenv(name)
		if v == "" {
			missing = append(missing, name)
		}
		return v
	}
	cfg := OpenBaoConfig{
		Address: need("AURELION_OPENBAO_ADDR"),
		Mount:   need("AURELION_OPENBAO_MOUNT"),
		Path:    need("AURELION_OPENBAO_PATH"),
		Auth:    OpenBaoAuth(need("AURELION_OPENBAO_AUTH")),
	}
	switch cfg.Auth {
	case OpenBaoAuthToken:
		cfg.TokenFile = need("AURELION_OPENBAO_TOKEN_FILE")
	case OpenBaoAuthKubernetes:
		cfg.Role = need("AURELION_OPENBAO_ROLE")
		cfg.AuthMount = need("AURELION_OPENBAO_AUTH_MOUNT")
		cfg.ServiceAccountTokenFile = os.Getenv("AURELION_OPENBAO_SA_TOKEN_FILE")
	}
	if len(missing) > 0 {
		return cfg, fmt.Errorf("openbao: %s not set", strings.Join(missing, ", "))
	}
	return cfg, nil
}

// RegisterOpenBao wires the "openbao" provider, configured from the
// environment (AURELION_OPENBAO_*).
func RegisterOpenBao(f *Factory) {
	f.Register("openbao", func() (FullManager, error) {
		cfg, err := openBaoConfigFromEnv()
		if err != nil {
			return nil, err
		}
		return NewOpenBao(cfg)
	})
}
