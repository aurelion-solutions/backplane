// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Command pdp is the Policy Decision Point — the request/response
// process for any short-lived, low-latency identity-related
// evaluation. Today: skeleton. The real evaluation surface lands when
// the cedar mechanism handler (engines/policy_assessment/mechanisms/
// cedar) is wired in.
//
// The PDP is the SLO-isolated home for AuthZ (~10 ms p99) and the
// secondary home for AuthN (~5 s p99). It is *not* the home for batch
// / scan mechanisms — those live in cmd/worker.
//
// On boot the skeleton:
//  1. Loads config via the same secret-manager plumbing as the other
//     binaries (AURELION_SECRET_PROVIDER, AURELION_SECRETS_FILE).
//     Refuses to start without AURELION_PDP_INSTANCE_ID.
//  2. Connects to Postgres and RabbitMQ (so the future cedar handler
//     can load snapshots and subscribe to invalidations without
//     re-wiring).
//  3. Resolves the cartridges provider so future mechanism handlers
//     can load policies the same way every other consumer does.
//  4. Serves HTTP on :8100 — only /healthz today.
//
// HTTP surface (will grow):
//   - GET /healthz — instance metadata + cartridges root.
//   - POST /access/v1/evaluation — AuthZen evaluation (not yet
//     wired; will land with the cedar handler).
//
// Required env:
//   - AURELION_PDP_INSTANCE_ID — unique per replica.
//
// Optional env (defaults shown):
//   - AURELION_PDP_HTTP_ADDR (:8100) — HTTP bind address.
//   - AURELION_SECRET_PROVIDER (file)
//   - AURELION_SECRETS_FILE (.secrets.json)
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/aurelion-solutions/backplane/cmd/pdp/transport/authzen"
	logintransport "github.com/aurelion-solutions/backplane/cmd/pdp/transport/login"
	mfatransport "github.com/aurelion-solutions/backplane/cmd/pdp/transport/mfa"
	oauthtransport "github.com/aurelion-solutions/backplane/cmd/pdp/transport/oauth"
	passkeytransport "github.com/aurelion-solutions/backplane/cmd/pdp/transport/passkey"
	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/config"
	"github.com/aurelion-solutions/backplane/internal/core/crypto"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/core/logger"
	"github.com/aurelion-solutions/backplane/internal/core/postgres"
	"github.com/aurelion-solutions/backplane/internal/core/rabbitmq"
	"github.com/aurelion-solutions/backplane/internal/core/tunables"
	"github.com/aurelion-solutions/backplane/internal/core/webserver"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_magiclink"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_mfa"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_oauth"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_passkey"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_session"
	"github.com/aurelion-solutions/backplane/internal/engines/policy_assessment"
	cedarmech "github.com/aurelion-solutions/backplane/internal/engines/policy_assessment/mechanisms/cedar"
	"github.com/aurelion-solutions/backplane/internal/inventory/authorization_codes"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/login_tokens"
	"github.com/aurelion-solutions/backplane/internal/inventory/mfa_factors"
	"github.com/aurelion-solutions/backplane/internal/inventory/oauth_clients"
	"github.com/aurelion-solutions/backplane/internal/inventory/passkeys"
	"github.com/aurelion-solutions/backplane/internal/inventory/sessions"
	"github.com/aurelion-solutions/backplane/internal/inventory/sign_in_attempts"
	"github.com/aurelion-solutions/backplane/internal/platform/mail"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
	gowebauthn "github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

const (
	logLevel        = "info"
	defaultHTTPAddr = ":8100"
)

func main() {
	printBanner()
	log := logger.New(os.Stderr, logLevel)
	if err := run(log); err != nil {
		log.Error("pdp failed", slog.Any("err", err))
		os.Exit(1)
	}
}

func printBanner() {
	fmt.Println("pdp — Policy Decision Point (skeleton)")
	fmt.Println()
	fmt.Println("  The AuthZ / AuthN host process. Mechanism handlers")
	fmt.Println("  (cedar, future llm-driven mechanisms) wire in here.")
	fmt.Println()
	fmt.Println("  Required: AURELION_PDP_INSTANCE_ID")
	fmt.Println()
}

func run(log *slog.Logger) error {
	_ = godotenv.Load()

	instanceID := strings.TrimSpace(os.Getenv("AURELION_PDP_INSTANCE_ID"))
	if instanceID == "" {
		return errors.New("AURELION_PDP_INSTANCE_ID is required")
	}
	log = log.With(slog.String("instance_id", instanceID))

	providerName := envOr("AURELION_SECRET_PROVIDER", "file")
	secretsFile := envOr("AURELION_SECRETS_FILE", ".secrets.json")

	sf := secretmanagers.NewFactory()
	secretmanagers.RegisterFile(sf, secretsFile)
	secretmanagers.RegisterVault(sf)
	secretmanagers.RegisterOpenBao(sf)
	secretmanagers.RegisterAkeyless(sf)
	secretmanagers.RegisterConjur(sf)

	sm, err := sf.Get(providerName)
	if err != nil {
		return fmt.Errorf("secret provider: %w", err)
	}
	settings, err := config.Load(sm)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	db, err := postgres.New(ctx, postgres.Config{DSN: settings.Postgres.DSN(), Debug: settings.App.Debug})
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer func() { _ = db.Close() }()
	log.Info("postgres connected")

	mq, err := rabbitmq.New(rabbitmq.Config{
		URL: settings.RabbitMQ.URL(),
		Exchanges: []rabbitmq.Exchange{
			{Name: settings.RabbitMQ.EventsExchange, Type: rabbitmq.Topic},
		},
	})
	if err != nil {
		return fmt.Errorf("rabbitmq: %w", err)
	}
	defer func() { _ = mq.Close() }()
	log.Info("rabbitmq connected")

	cf := cartridges.NewFactory()
	cartridges.RegisterFilesystem(cf, settings.Cartridges.Root)
	cartridgesProvider, err := cf.Get(settings.Cartridges.Provider)
	if err != nil {
		return fmt.Errorf("cartridges provider: %w", err)
	}
	log.Info("cartridges provider selected",
		slog.String("provider", settings.Cartridges.Provider),
		slog.String("root", settings.Cartridges.Root),
	)

	// Engine wiring: dispatcher + cedar mechanism handler.
	dispatcher := policy_assessment.NewDispatcher()
	cedarHandler := cedarmech.New()
	dispatcher.Register(cedarHandler)
	log.Info("dispatcher registered handlers",
		slog.Any("mechanisms", dispatcher.Mechanisms()))

	// Policy store — in-memory catalogue rebuilt from cartridges. Boot
	// load is best-effort; reload retries every watcher tick.
	store := policy_assessment.NewStore()
	if n, err := store.Reload(ctx, cartridgesProvider); err != nil {
		log.Warn("initial policy store load failed", slog.Any("err", err))
	} else {
		log.Info("policy store loaded", slog.Int("entries", n))
		if okN, errs := dispatcher.PrepareAll(ctx, store.All()); len(errs) > 0 {
			log.Warn("initial handler prepare failures",
				slog.Int("ok", okN), slog.Int("failed", len(errs)))
			for _, e := range errs {
				log.Warn("prepare", slog.Any("err", e))
			}
		} else {
			log.Info("handlers prepared", slog.Int("ok", okN))
		}
	}

	// Watcher — rebuild store + re-prepare on cartridge change.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		policy_assessment.RunStoreWatcher(
			ctx,
			store,
			cartridgesProvider,
			settings.Cartridges.Root,
			cartridges.DefaultPollInterval,
			log.With(slog.String("component", "policy_store_watcher")),
		)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		runPreparePoller(ctx, store, dispatcher, cartridges.DefaultPollInterval, log)
	}()

	addr := envOr("AURELION_PDP_HTTP_ADDR", defaultHTTPAddr)
	e := webserver.New(webserver.Config{
		Debug:            settings.App.Debug,
		CORSAllowOrigins: settings.App.CORSAllowOrigins,
	}, log)
	registerHealthRoute(e, instanceID, settings.Cartridges.Root, store, dispatcher)

	authzen.RegisterRoutes(e.Group(""), authzen.Deps{
		Store:      store,
		Dispatcher: dispatcher,
	})

	// Human login ceremony: auth_password verifies the first factor,
	// auth_session mints the browser-bound SSO session. Session
	// timeouts come from the tunable config plane (ADR-011); the
	// auth_session engine registers the `session` section. Built before
	// the OAuth server so /authorize can resolve the SSO cookie.
	tunablesRegistry := tunables.NewRegistry()
	if err := auth_session.Register(tunablesRegistry); err != nil {
		return fmt.Errorf("tunables: register session schema: %w", err)
	}
	if err := auth_mfa.Register(tunablesRegistry); err != nil {
		return fmt.Errorf("tunables: register mfa schema: %w", err)
	}
	tunablesSvc, err := tunables.NewService(tunablesRegistry, cartridgesProvider,
		log.With(slog.String("component", "tunables")))
	if err != nil {
		return fmt.Errorf("tunables: build service: %w", err)
	}
	go func() {
		if err := tunablesSvc.RunRefreshLoop(ctx, tunables.DefaultRefreshInterval); err != nil {
			log.Error("tunables refresh loop terminated", slog.Any("err", err))
		}
	}()

	eventsSink := events.NewMQ(mq.Channel, settings.RabbitMQ.EventsExchange)
	passwordAdapter := userStoreAdapter{db: db, repo: directory_users.NewRepository()}
	passwordSvc := auth_password.NewService(passwordAdapter, passwordAdapter, passwordAdapter)
	sessionSvc := auth_session.NewService(auth_session.Deps{
		Store:  sessionStoreAdapter{db: db, repo: sessions.NewRepository()},
		Sink:   eventsSink,
		Config: func() auth_session.Config { return auth_session.Load(tunablesSvc) },
	})

	// Second factor (TOTP). The TOTP secret-sealing key is AES-256 from the
	// secret manager, or an ephemeral dev key (enrolled factors then stop
	// decrypting after a restart).
	mfaKey, err := mfaSealingKey(settings.MFA.EncryptionKeyB64)
	if err != nil {
		return fmt.Errorf("mfa key: %w", err)
	}
	if settings.MFA.EncryptionKeyB64 == "" {
		log.Warn("mfa sealing key is ephemeral — enrolled factors will not survive a restart")
	}
	mfaSvc, err := auth_mfa.NewService(
		mfaFactorStoreAdapter{db: db, repo: mfa_factors.NewRepository()},
		mfaKey,
		settings.OAuth.DisplayName,
	)
	if err != nil {
		return fmt.Errorf("mfa service: %w", err)
	}

	// Transactional email backend (internal/platform/mail). The active
	// profile is chosen by name from a set (same shape as LLM): default
	// "dev-file" writes sign-in links to the outbox file; flip to an "smtp"
	// / hosted-provider profile via the "mail" secret or AURELION_MAIL_PROVIDER.
	// The sender name is the profile's — the deploying operator's identity.
	mailProfile, err := settings.Mail.Active()
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	mailFrom := mail.Address{Name: mailProfile.FromName, Email: mailProfile.FromEmail}

	mailFactory := mail.NewFactory()
	mail.RegisterFile(mailFactory)
	mail.RegisterSMTP(mailFactory)
	mail.RegisterResend(mailFactory)
	mail.RegisterPostmark(mailFactory)
	mail.RegisterSES(mailFactory)
	mail.RegisterSendGrid(mailFactory)
	mail.RegisterMailgun(mailFactory)
	mailSender, err := mailFactory.Get(mailProfile.Backend, mail.Config{
		From:      mailFrom,
		OutboxDir: mailProfile.OutboxDir,
		SMTP: mail.SMTPConfig{
			Host:     mailProfile.SMTP.Host,
			Port:     mailProfile.SMTP.Port,
			Username: mailProfile.SMTP.Username,
			Password: mailProfile.SMTP.Password,
		},
		APIKey: mailProfile.APIKey,
	})
	if err != nil {
		return fmt.Errorf("mail backend: %w", err)
	}
	log.Info("mail backend selected",
		slog.String("profile", settings.Mail.Provider),
		slog.String("backend", mailProfile.Backend))

	// Passwordless email login (magic link) — the alternate first factor and
	// how an `invited` user (e.g. a Keycloak import without a credential)
	// first signs in. The sign-in link is delivered through the mail backend
	// (the dev "file" provider writes it to the outbox instead of emailing).
	magicLinkSvc := auth_magiclink.NewService(
		magicUserAdapter{db: db, repo: directory_users.NewRepository()},
		magicTokenAdapter{db: db, repo: login_tokens.NewRepository()},
		mailDelivery{
			sender:  mailSender,
			from:    mailFrom,
			product: settings.OAuth.DisplayName,
		},
		settings.OAuth.LoginURL+"/magic",
		auth_magiclink.DefaultTTL,
	)

	// Passkeys (WebAuthn) — phishing-resistant, passwordless first factor.
	// The relying party is the public IdP origin (Glyph): RPID is its host,
	// the allowed origin is the issuer — the same invariant as the OIDC
	// surface. Reuses mfaKey to sign the between-steps ceremony state.
	rpOrigin := settings.OAuth.Issuer
	rpID := "localhost"
	if u, perr := url.Parse(rpOrigin); perr == nil && u.Hostname() != "" {
		rpID = u.Hostname()
	}
	wa, err := gowebauthn.New(&gowebauthn.Config{
		RPID:          rpID,
		RPDisplayName: settings.OAuth.DisplayName,
		RPOrigins:     []string{rpOrigin},
	})
	if err != nil {
		return fmt.Errorf("webauthn config: %w", err)
	}
	passkeySvc := auth_passkey.NewService(
		wa,
		passkeyStoreAdapter{db: db, repo: passkeys.NewRepository()},
		passkeyUsersAdapter{db: db, repo: directory_users.NewRepository()},
		mfaKey,
	)
	log.Info("passkey relying party configured", slog.String("rp_id", rpID), slog.String("origin", rpOrigin))

	logintransport.RegisterRoutes(e.Group(""), logintransport.Deps{
		Password:      passwordSvc,
		Sessions:      sessionSvc,
		MFA:           mfaSvc,
		MagicLink:     magicLinkSvc,
		Passkey:       passkeySvc,
		DefaultTenant: devTenant,
		Recorder:      signInRecorderAdapter{db: db, repo: sign_in_attempts.NewRepository()},
		Secure:        !settings.App.Debug,
	})
	mfatransport.RegisterRoutes(e.Group(""), mfatransport.Deps{
		MFA:           mfaSvc,
		Sessions:      mfaSessionAdapter{svc: sessionSvc},
		DefaultTenant: devTenant,
	})
	passkeytransport.RegisterRoutes(e.Group(""), passkeytransport.Deps{
		Passkey:       passkeySvc,
		Sessions:      passkeySessionAdapter{svc: sessionSvc},
		DefaultTenant: devTenant,
		Secure:        !settings.App.Debug,
	})
	log.Info("human login ceremony mounted")

	// OAuth 2.1 authorization server: client_credentials + the
	// authorization_code (PKCE, OIDC id_token) keystone. The engine reads
	// clients and persists authorization codes through narrow inventory
	// ports; /authorize resolves the SSO session above.
	signer, err := auth_oauth.NewSigner(settings.OAuth.SigningKeyPEM, settings.OAuth.SigningKeyID)
	if err != nil {
		return fmt.Errorf("oauth signer: %w", err)
	}
	if settings.OAuth.SigningKeyPEM == "" {
		log.Warn("oauth signing key is ephemeral — tokens will not survive a restart")
	}
	oauthSvc := auth_oauth.NewService(
		clientStoreAdapter{db: db, repo: oauth_clients.NewRepository()},
		authorizationCodeStoreAdapter{db: db, repo: authorization_codes.NewRepository()},
		signer,
		settings.OAuth.Issuer,
		time.Duration(settings.OAuth.AccessTokenTTLSecs)*time.Second,
		time.Duration(settings.OAuth.AuthCodeTTLSecs)*time.Second,
	)
	oauthtransport.RegisterRoutes(e.Group(""), oauthtransport.Deps{
		Service:       oauthSvc,
		DefaultTenant: devTenant,
		Sessions:      oauthSessionAdapter{svc: sessionSvc},
		LoginURL:      settings.OAuth.LoginURL,
	})
	log.Info("oauth authorization server mounted", slog.String("issuer", settings.OAuth.Issuer))

	serveErr := make(chan error, 1)
	go func() {
		log.Info("http listening", slog.String("addr", addr))
		if err := e.Start(addr); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := e.Shutdown(shutdownCtx); err != nil {
		log.Warn("http shutdown error", slog.Any("err", err))
	}
	log.Info("pdp stopped")
	return nil
}

// registerHealthRoute mounts GET /healthz.
func registerHealthRoute(
	e *echo.Echo,
	instanceID string,
	cartridgesRoot string,
	store *policy_assessment.Store,
	dispatcher *policy_assessment.Dispatcher,
) {
	e.GET("/healthz", func(c echo.Context) error {
		entries := store.All()
		mechCounts := map[string]int{}
		for _, e := range entries {
			mechCounts[e.Manifest.Mechanism]++
		}
		return c.JSON(http.StatusOK, map[string]any{
			"status":            "ok",
			"instance_id":       instanceID,
			"role":              "pdp",
			"cartridges_root":   cartridgesRoot,
			"handlers":          dispatcher.Mechanisms(),
			"policies_total":    len(entries),
			"policies_per_mech": mechCounts,
		})
	})
}

// runPreparePoller re-runs Prepare on every store snapshot at a steady
// interval. The watcher already triggers store.Reload on mtime change,
// but preparing inside the watcher would couple two concerns; this
// goroutine just keeps handler caches in sync with whatever the store
// last published.
//
// Side note: Handler.Prepare is idempotent — re-running it with the
// same Entry is cheap (re-read file + re-compile). When we want to
// avoid the recompile cost we'll plumb a content hash into Entry; for
// now this is fine.
func runPreparePoller(
	ctx context.Context,
	store *policy_assessment.Store,
	dispatcher *policy_assessment.Dispatcher,
	interval time.Duration,
	log *slog.Logger,
) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		_, errs := dispatcher.PrepareAll(ctx, store.All())
		for _, err := range errs {
			log.Warn("prepare poll failure", slog.Any("err", err))
		}
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// devTenant scopes token requests until per-tenant issuer resolution
// lands (realm = tenant). It matches the seed client's tenant in the
// oauth_clients migration.
var devTenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// clientStoreAdapter bridges the inventory oauth_clients repository to
// the engine's narrow ClientStore port, so auth_oauth never imports
// inventory or bun.
type clientStoreAdapter struct {
	db   *bun.DB
	repo oauth_clients.Repository
}

func (a clientStoreAdapter) Lookup(ctx context.Context, tenantID uuid.UUID, clientID string) (*auth_oauth.Client, error) {
	row, err := a.repo.GetByClientID(ctx, a.db, tenantID, clientID)
	if err != nil {
		return nil, err
	}
	return &auth_oauth.Client{
		TenantID:     row.TenantID,
		ClientID:     row.ClientID,
		Type:         row.Type,
		SecretHash:   row.SecretHash,
		GrantTypes:   row.GrantTypes,
		Scopes:       row.Scopes,
		RedirectURIs: row.RedirectURIs,
	}, nil
}

// authorizationCodeStoreAdapter bridges inventory/authorization_codes to
// the auth_oauth.CodeStore port. Consume's atomic delete-returning maps a
// not-found (already used / never issued) to ErrInvalidGrant via the
// engine.
type authorizationCodeStoreAdapter struct {
	db   *bun.DB
	repo authorization_codes.Repository
}

func (a authorizationCodeStoreAdapter) Save(ctx context.Context, code *auth_oauth.StoredCode) error {
	return a.repo.Create(ctx, a.db, &authorization_codes.AuthorizationCode{
		TenantID:            code.TenantID,
		CodeHash:            code.CodeHash,
		ClientID:            code.ClientID,
		RedirectURI:         code.RedirectURI,
		SubjectID:           code.SubjectID,
		SubjectUsername:     code.SubjectUsername,
		Scope:               code.Scope,
		CodeChallenge:       code.CodeChallenge,
		CodeChallengeMethod: code.CodeChallengeMethod,
		Nonce:               code.Nonce,
		ExpiresAt:           code.ExpiresAt,
	})
}

func (a authorizationCodeStoreAdapter) Consume(ctx context.Context, tenantID uuid.UUID, codeHash string) (*auth_oauth.StoredCode, error) {
	row, err := a.repo.Consume(ctx, a.db, tenantID, codeHash)
	if err != nil {
		return nil, err
	}
	return &auth_oauth.StoredCode{
		TenantID:            row.TenantID,
		CodeHash:            row.CodeHash,
		ClientID:            row.ClientID,
		RedirectURI:         row.RedirectURI,
		SubjectID:           row.SubjectID,
		SubjectUsername:     row.SubjectUsername,
		Scope:               row.Scope,
		CodeChallenge:       row.CodeChallenge,
		CodeChallengeMethod: row.CodeChallengeMethod,
		Nonce:               row.Nonce,
		ExpiresAt:           row.ExpiresAt,
	}, nil
}

// oauthSessionAdapter bridges the auth_session engine to the oauth
// transport's SessionResolver port, so /authorize can turn the SSO cookie
// into the subject a code is minted for. An unresolvable token surfaces as
// an error, bouncing the browser to login.
type oauthSessionAdapter struct {
	svc *auth_session.Service
}

func (a oauthSessionAdapter) Resolve(ctx context.Context, tenantID uuid.UUID, token string) (*oauthtransport.Subject, error) {
	sess, err := a.svc.Resolve(ctx, tenantID, token)
	if err != nil {
		return nil, err
	}
	return &oauthtransport.Subject{ID: sess.SubjectID, Username: sess.Username}, nil
}

// userStoreAdapter bridges inventory/directory_users to the
// auth_password.UserStore port. A not-found user maps to (nil, nil) so
// the engine runs its no-enumeration dummy-compare path.
type userStoreAdapter struct {
	db   *bun.DB
	repo directory_users.Repository
}

func (a userStoreAdapter) Lookup(ctx context.Context, tenantID uuid.UUID, username string) (*auth_password.User, error) {
	row, err := a.repo.GetByUsername(ctx, a.db, tenantID, username)
	if err != nil {
		if errors.Is(err, directory_users.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &auth_password.User{
		ID:           row.ID,
		TenantID:     row.TenantID,
		Username:     row.Username,
		Email:        row.Email,
		DisplayName:  row.DisplayName,
		PasswordHash: row.PasswordHash,
		Status:       row.Status,
	}, nil
}

// UpgradeHash implements auth_password.Rehasher — the lazy-migration write
// path that replaces a verified PBKDF2 hash with bcrypt.
func (a userStoreAdapter) UpgradeHash(ctx context.Context, userID uuid.UUID, newHash string) error {
	return a.repo.UpdatePasswordHash(ctx, a.db, userID, newHash)
}

// SetCredential implements auth_password.CredentialSetter — stores a
// user-chosen password and activates the account in one write.
func (a userStoreAdapter) SetCredential(ctx context.Context, userID uuid.UUID, newHash string) error {
	return a.repo.SetCredential(ctx, a.db, userID, newHash)
}

// sessionStoreAdapter bridges inventory/sessions to the
// auth_session.SessionStore port, mapping the bun row to the
// engine's decoupled view. A not-found lookup maps to (nil, nil).
type sessionStoreAdapter struct {
	db   *bun.DB
	repo sessions.Repository
}

func (a sessionStoreAdapter) Create(ctx context.Context, s *auth_session.Session) error {
	row := &sessions.Session{
		ID:         s.ID,
		TenantID:   s.TenantID,
		SubjectID:  s.SubjectID,
		Username:   s.Username,
		TokenHash:  s.TokenHash,
		RememberMe: s.RememberMe,
		CreatedAt:  s.CreatedAt,
		LastSeenAt: s.LastSeenAt,
		ExpiresAt:  s.ExpiresAt,
		RevokedAt:  s.RevokedAt,
	}
	return a.repo.Create(ctx, a.db, row)
}

func (a sessionStoreAdapter) GetByTokenHash(ctx context.Context, tenantID uuid.UUID, tokenHash string) (*auth_session.Session, error) {
	row, err := a.repo.GetByTokenHash(ctx, a.db, tenantID, tokenHash)
	if err != nil {
		if errors.Is(err, sessions.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &auth_session.Session{
		ID:         row.ID,
		TenantID:   row.TenantID,
		SubjectID:  row.SubjectID,
		Username:   row.Username,
		TokenHash:  row.TokenHash,
		RememberMe: row.RememberMe,
		CreatedAt:  row.CreatedAt,
		LastSeenAt: row.LastSeenAt,
		ExpiresAt:  row.ExpiresAt,
		RevokedAt:  row.RevokedAt,
	}, nil
}

func (a sessionStoreAdapter) GetByID(ctx context.Context, tenantID, id uuid.UUID) (*auth_session.Session, error) {
	row, err := a.repo.GetByID(ctx, a.db, tenantID, id)
	if err != nil {
		if errors.Is(err, sessions.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &auth_session.Session{
		ID:         row.ID,
		TenantID:   row.TenantID,
		SubjectID:  row.SubjectID,
		Username:   row.Username,
		TokenHash:  row.TokenHash,
		RememberMe: row.RememberMe,
		CreatedAt:  row.CreatedAt,
		LastSeenAt: row.LastSeenAt,
		ExpiresAt:  row.ExpiresAt,
		RevokedAt:  row.RevokedAt,
	}, nil
}

func (a sessionStoreAdapter) Touch(ctx context.Context, id uuid.UUID, lastSeen time.Time) error {
	return a.repo.Touch(ctx, a.db, id, lastSeen)
}

func (a sessionStoreAdapter) Revoke(ctx context.Context, id uuid.UUID, revokedAt time.Time) error {
	return a.repo.Revoke(ctx, a.db, id, revokedAt)
}

func (a sessionStoreAdapter) ListActiveBySubject(ctx context.Context, tenantID, subjectID uuid.UUID, now time.Time) ([]*auth_session.Session, error) {
	rows, err := a.repo.ListActiveBySubject(ctx, a.db, tenantID, subjectID, now)
	if err != nil {
		return nil, err
	}
	out := make([]*auth_session.Session, 0, len(rows))
	for _, row := range rows {
		out = append(out, &auth_session.Session{
			ID:         row.ID,
			TenantID:   row.TenantID,
			SubjectID:  row.SubjectID,
			Username:   row.Username,
			TokenHash:  row.TokenHash,
			RememberMe: row.RememberMe,
			CreatedAt:  row.CreatedAt,
			LastSeenAt: row.LastSeenAt,
			ExpiresAt:  row.ExpiresAt,
			RevokedAt:  row.RevokedAt,
		})
	}
	return out, nil
}

// signInRecorderAdapter bridges the login ceremony's SignInRecorder port
// to the inventory/sign_in_attempts repository.
type signInRecorderAdapter struct {
	db   *bun.DB
	repo sign_in_attempts.Repository
}

func (a signInRecorderAdapter) Record(ctx context.Context, in logintransport.SignInRecord) error {
	return a.repo.Record(ctx, a.db, &sign_in_attempts.SignInAttempt{
		TenantID:  in.TenantID,
		Username:  in.Username,
		Method:    in.Method,
		Outcome:   in.Outcome,
		IP:        in.IP,
		UserAgent: in.UserAgent,
	})
}

// mfaSealingKey returns the 32-byte AES key for sealing TOTP secrets: the
// configured base64 key, or a fresh ephemeral one when none is set.
func mfaSealingKey(b64 string) ([]byte, error) {
	if b64 == "" {
		return crypto.NewEphemeralKey()
	}
	key, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("decode mfa key: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("mfa key must be 32 bytes, got %d", len(key))
	}
	return key, nil
}

// mfaSessionAdapter bridges auth_session to the mfa transport's
// SessionResolver — the self-service routes act for the cookie's subject.
type mfaSessionAdapter struct {
	svc *auth_session.Service
}

func (a mfaSessionAdapter) Resolve(ctx context.Context, tenantID uuid.UUID, token string) (*mfatransport.Subject, error) {
	sess, err := a.svc.Resolve(ctx, tenantID, token)
	if err != nil {
		return nil, err
	}
	return &mfatransport.Subject{ID: sess.SubjectID, Username: sess.Username}, nil
}

// passkeySessionAdapter bridges auth_session to the passkey transport's
// SessionResolver — the self-service routes act for the cookie's subject.
type passkeySessionAdapter struct {
	svc *auth_session.Service
}

func (a passkeySessionAdapter) Resolve(ctx context.Context, tenantID uuid.UUID, token string) (*passkeytransport.Subject, error) {
	sess, err := a.svc.Resolve(ctx, tenantID, token)
	if err != nil {
		return nil, err
	}
	return &passkeytransport.Subject{ID: sess.SubjectID, Username: sess.Username}, nil
}

// passkeyStoreAdapter bridges inventory/passkeys to the
// auth_passkey.CredentialStore port. The credential blob is opaque bytes on
// both sides; a not-found resolves to the engine's typed errors.
type passkeyStoreAdapter struct {
	db   *bun.DB
	repo passkeys.Repository
}

func (a passkeyStoreAdapter) Create(ctx context.Context, c *auth_passkey.StoredCredential) error {
	return a.repo.Create(ctx, a.db, &passkeys.Passkey{
		TenantID:     c.TenantID,
		SubjectID:    c.SubjectID,
		CredentialID: c.CredentialID,
		Credential:   json.RawMessage(c.Credential),
		Name:         c.Name,
	})
}

func (a passkeyStoreAdapter) ListBySubject(ctx context.Context, tenantID, subjectID uuid.UUID) ([]*auth_passkey.StoredCredential, error) {
	rows, err := a.repo.ListBySubject(ctx, a.db, tenantID, subjectID)
	if err != nil {
		return nil, err
	}
	out := make([]*auth_passkey.StoredCredential, 0, len(rows))
	for _, r := range rows {
		out = append(out, toStoredCredential(r))
	}
	return out, nil
}

func (a passkeyStoreAdapter) GetByCredentialID(ctx context.Context, credentialID []byte) (*auth_passkey.StoredCredential, error) {
	r, err := a.repo.GetByCredentialID(ctx, a.db, credentialID)
	if err != nil {
		if errors.Is(err, passkeys.ErrNotFound) {
			return nil, auth_passkey.ErrUnknownCredential
		}
		return nil, err
	}
	return toStoredCredential(r), nil
}

func (a passkeyStoreAdapter) UpdateAfterLogin(ctx context.Context, id uuid.UUID, credential []byte, at time.Time) error {
	return a.repo.UpdateAfterLogin(ctx, a.db, id, json.RawMessage(credential), at)
}

func (a passkeyStoreAdapter) Delete(ctx context.Context, tenantID, subjectID, id uuid.UUID) error {
	if err := a.repo.Delete(ctx, a.db, tenantID, subjectID, id); err != nil {
		if errors.Is(err, passkeys.ErrNotFound) {
			return auth_passkey.ErrNotFound
		}
		return err
	}
	return nil
}

func toStoredCredential(r *passkeys.Passkey) *auth_passkey.StoredCredential {
	return &auth_passkey.StoredCredential{
		ID:           r.ID,
		TenantID:     r.TenantID,
		SubjectID:    r.SubjectID,
		CredentialID: r.CredentialID,
		Credential:   r.Credential,
		Name:         r.Name,
		CreatedAt:    r.CreatedAt,
		LastUsedAt:   r.LastUsedAt,
	}
}

// passkeyUsersAdapter bridges inventory/directory_users to the
// auth_passkey.Users port — naming the owner of an asserted credential at
// login. A not-found maps to (nil, nil) so the ceremony fails cleanly.
type passkeyUsersAdapter struct {
	db   *bun.DB
	repo directory_users.Repository
}

func (a passkeyUsersAdapter) ByID(ctx context.Context, tenantID, subjectID uuid.UUID) (*auth_passkey.DirectoryUser, error) {
	row, err := a.repo.GetByID(ctx, a.db, tenantID, subjectID)
	if err != nil {
		if errors.Is(err, directory_users.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &auth_passkey.DirectoryUser{
		ID:          row.ID,
		TenantID:    row.TenantID,
		Username:    row.Username,
		DisplayName: row.DisplayName,
	}, nil
}

// mfaFactorStoreAdapter bridges inventory/mfa_factors to the
// auth_mfa.FactorStore port (TOTP only). Sealed secrets pass through
// untouched — the engine owns sealing; a not-found maps to ErrNoFactor.
type mfaFactorStoreAdapter struct {
	db   *bun.DB
	repo mfa_factors.Repository
}

func mapFactor(row *mfa_factors.MFAFactor) *auth_mfa.StoredFactor {
	return &auth_mfa.StoredFactor{
		ID:           row.ID,
		TenantID:     row.TenantID,
		SubjectID:    row.SubjectID,
		SecretSealed: row.SecretSealed,
		Status:       row.Status,
		ConfirmedAt:  row.ConfirmedAt,
	}
}

func (a mfaFactorStoreAdapter) Upsert(ctx context.Context, f *auth_mfa.StoredFactor) error {
	return a.repo.Upsert(ctx, a.db, &mfa_factors.MFAFactor{
		ID:           f.ID,
		TenantID:     f.TenantID,
		SubjectID:    f.SubjectID,
		Type:         mfa_factors.TypeTOTP,
		SecretSealed: f.SecretSealed,
		Status:       f.Status,
	})
}

func (a mfaFactorStoreAdapter) GetBySubject(ctx context.Context, tenantID, subjectID uuid.UUID) (*auth_mfa.StoredFactor, error) {
	row, err := a.repo.GetBySubject(ctx, a.db, tenantID, subjectID, mfa_factors.TypeTOTP)
	if err != nil {
		if errors.Is(err, mfa_factors.ErrNotFound) {
			return nil, auth_mfa.ErrNoFactor
		}
		return nil, err
	}
	return mapFactor(row), nil
}

func (a mfaFactorStoreAdapter) GetActive(ctx context.Context, tenantID, subjectID uuid.UUID) (*auth_mfa.StoredFactor, error) {
	row, err := a.repo.GetActive(ctx, a.db, tenantID, subjectID, mfa_factors.TypeTOTP)
	if err != nil {
		if errors.Is(err, mfa_factors.ErrNotFound) {
			return nil, auth_mfa.ErrNoFactor
		}
		return nil, err
	}
	return mapFactor(row), nil
}

func (a mfaFactorStoreAdapter) Activate(ctx context.Context, id uuid.UUID, confirmedAt time.Time) error {
	return a.repo.Activate(ctx, a.db, id, confirmedAt)
}

func (a mfaFactorStoreAdapter) TouchLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	return a.repo.TouchLastUsed(ctx, a.db, id, at)
}

func (a mfaFactorStoreAdapter) Delete(ctx context.Context, tenantID, subjectID uuid.UUID) error {
	return a.repo.Delete(ctx, a.db, tenantID, subjectID, mfa_factors.TypeTOTP)
}

// magicUserAdapter bridges inventory/directory_users to the
// auth_magiclink.UserLookup port. A not-found email maps to (nil, nil) so
// the engine's no-enumeration path sends nothing.
type magicUserAdapter struct {
	db   *bun.DB
	repo directory_users.Repository
}

func (a magicUserAdapter) ByEmail(ctx context.Context, tenantID uuid.UUID, email string) (*auth_magiclink.Subject, error) {
	row, err := a.repo.GetByEmail(ctx, a.db, tenantID, email)
	if err != nil {
		if errors.Is(err, directory_users.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &auth_magiclink.Subject{
		ID:       row.ID,
		TenantID: row.TenantID,
		Username: row.Username,
		Email:    row.Email,
	}, nil
}

// mailDelivery bridges the auth_magiclink.Delivery port to the
// platform/mail backend: it renders the sign-in link into a transactional
// email (plain + HTML) and hands it to the configured Sender. With the dev
// "file" provider the message lands in the outbox file, not a mailbox.
type mailDelivery struct {
	sender  mail.Sender
	from    mail.Address
	product string
}

func (d mailDelivery) Send(ctx context.Context, email, link string) error {
	subject := "Sign in to " + d.product
	text := "Use this link to sign in to " + d.product + ". It expires in 15 minutes.\n\n" +
		link + "\n\nIf you didn't request this, you can ignore this email."
	esc := html.EscapeString
	htmlBody := "<p>Use this link to sign in to " + esc(d.product) + ". It expires in 15 minutes.</p>" +
		`<p><a href="` + esc(link) + `">Sign in to ` + esc(d.product) + "</a></p>" +
		"<p>If you didn't request this, you can ignore this email.</p>"
	return d.sender.Send(ctx, mail.Message{
		From:    d.from,
		To:      []mail.Address{{Email: email}},
		Subject: subject,
		Text:    text,
		HTML:    htmlBody,
	})
}

// magicTokenAdapter bridges inventory/login_tokens to the
// auth_magiclink.TokenStore port. Consume's atomic delete maps a not-found
// (used / expired-swept) to the engine's invalid-token result.
type magicTokenAdapter struct {
	db   *bun.DB
	repo login_tokens.Repository
}

func (a magicTokenAdapter) Save(ctx context.Context, t *auth_magiclink.StoredToken) error {
	return a.repo.Create(ctx, a.db, &login_tokens.LoginToken{
		TenantID:  t.TenantID,
		SubjectID: t.SubjectID,
		Username:  t.Username,
		Email:     t.Email,
		TokenHash: t.TokenHash,
		Purpose:   "login",
		ExpiresAt: t.ExpiresAt,
	})
}

func (a magicTokenAdapter) Consume(ctx context.Context, tenantID uuid.UUID, tokenHash string) (*auth_magiclink.StoredToken, error) {
	row, err := a.repo.Consume(ctx, a.db, tenantID, tokenHash)
	if err != nil {
		return nil, err
	}
	return &auth_magiclink.StoredToken{
		TenantID:  row.TenantID,
		SubjectID: row.SubjectID,
		Username:  row.Username,
		Email:     row.Email,
		TokenHash: row.TokenHash,
		ExpiresAt: row.ExpiresAt,
	}, nil
}
