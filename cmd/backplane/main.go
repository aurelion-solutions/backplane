// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Command backplane is the single composition root for the
// aurelion-backplane service. Wiring order:
//
//	envvars → secretmanagers.Factory → secretmanagers.Manager → config.Settings →
//	logger → postgres.DB → rabbitmq.Conn → events sink → storage →
//	siem → llm → connector registry + tasks → heartbeat and results consumers →
//	integrations + inventory services → webserver → serve.
//
// Each factory fails fast: an unreachable dependency at startup aborts
// the boot with a non-zero exit. Hexagonal-style: domain packages
// receive their infra dependencies through constructor functions
// called from here, not via globals.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/aurelion-solutions/backplane/cmd/internal/wiring"
	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/config"
	"github.com/aurelion-solutions/backplane/internal/core/descriptor"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/core/logger"
	core_oauth_clients "github.com/aurelion-solutions/backplane/internal/core/oauth_clients"
	core_policies "github.com/aurelion-solutions/backplane/internal/core/policies"
	"github.com/aurelion-solutions/backplane/internal/core/postgres"
	"github.com/aurelion-solutions/backplane/internal/core/rabbitmq"
	"github.com/aurelion-solutions/backplane/internal/core/tunables"
	"github.com/aurelion-solutions/backplane/internal/core/webserver"
	"github.com/aurelion-solutions/backplane/internal/core/workflows"
	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_oauth"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_session"
	"github.com/aurelion-solutions/backplane/internal/engines/compliance_projection"
	"github.com/aurelion-solutions/backplane/internal/engines/finding_explanation"
	"github.com/aurelion-solutions/backplane/internal/engines/importer"
	keycloak_provider "github.com/aurelion-solutions/backplane/internal/engines/importer/providers/keycloak"
	"github.com/aurelion-solutions/backplane/internal/engines/inventory_discover"
	"github.com/aurelion-solutions/backplane/internal/engines/inventory_import"
	"github.com/aurelion-solutions/backplane/internal/engines/inventory_ingest"
	normalize_access_grant "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/access_grant_record"
	normalize_account "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/account"
	normalize_employee "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/employee"
	normalize_orgunit "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/orgunit"
	normalize_person "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/person"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/files"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/packages"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_profile"
	"github.com/aurelion-solutions/backplane/internal/inventory/accounts"
	"github.com/aurelion-solutions/backplane/internal/inventory/capability_grants"
	"github.com/aurelion-solutions/backplane/internal/inventory/capability_mappings"
	"github.com/aurelion-solutions/backplane/internal/inventory/consent"
	"github.com/aurelion-solutions/backplane/internal/inventory/customers"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/employee_provider_mappings"
	"github.com/aurelion-solutions/backplane/internal/inventory/employee_records"
	"github.com/aurelion-solutions/backplane/internal/inventory/employment_record_matches"
	"github.com/aurelion-solutions/backplane/internal/inventory/employments"
	"github.com/aurelion-solutions/backplane/internal/inventory/environments"
	"github.com/aurelion-solutions/backplane/internal/inventory/estate"
	"github.com/aurelion-solutions/backplane/internal/inventory/evidence_chain"
	"github.com/aurelion-solutions/backplane/internal/inventory/findings"
	"github.com/aurelion-solutions/backplane/internal/inventory/incidents"
	"github.com/aurelion-solutions/backplane/internal/inventory/oauth_clients"
	"github.com/aurelion-solutions/backplane/internal/inventory/org_units"
	"github.com/aurelion-solutions/backplane/internal/inventory/persons"
	inv_policies "github.com/aurelion-solutions/backplane/internal/inventory/policies"
	"github.com/aurelion-solutions/backplane/internal/inventory/policy_assessment_runs"
	"github.com/aurelion-solutions/backplane/internal/inventory/policy_evaluation_outcomes"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
	"github.com/aurelion-solutions/backplane/internal/inventory/secrets"
	"github.com/aurelion-solutions/backplane/internal/inventory/sessions"
	"github.com/aurelion-solutions/backplane/internal/inventory/shared"
	"github.com/aurelion-solutions/backplane/internal/inventory/sign_in_attempts"
	"github.com/aurelion-solutions/backplane/internal/inventory/teams"
	"github.com/aurelion-solutions/backplane/internal/inventory/workload_lineage"
	"github.com/aurelion-solutions/backplane/internal/inventory/workloads"
	"github.com/aurelion-solutions/backplane/internal/platform/llm"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
	"github.com/aurelion-solutions/backplane/internal/platform/siem"
	"github.com/aurelion-solutions/backplane/internal/platform/storage"
	"github.com/aurelion-solutions/backplane/internal/transports/ingest_mq"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

const (
	httpAddr        = ":8000"
	logLevel        = "info"
	storageProvider = "file"
)

var siemProviders = []string{"file", "stdout"}

// authAdminTenant scopes the Glyph auth admin read surfaces until
// per-tenant resolution lands (realm = tenant). Matches the seed tenant
// of the directory_users / oauth_clients migrations.
var authAdminTenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

func main() {
	printBanner()
	log := logger.New(os.Stderr, logLevel)
	if err := run(log); err != nil {
		log.Error("startup failed", slog.Any("err", err))
		os.Exit(1)
	}
}

func printBanner() {
	fmt.Println("backplane — Aurelion API composition root")
	fmt.Println()
	fmt.Printf("  HTTP listening on %s\n", httpAddr)
	fmt.Printf("  curl localhost%s/healthz\n", httpAddr)
	fmt.Printf("  curl localhost%s/api/v0/applications\n", httpAddr)
	fmt.Println()
}

func run(log *slog.Logger) error {
	_ = godotenv.Load()

	sm, err := secretmanagers.FromEnv()
	if err != nil {
		return err
	}

	settings, err := config.Load(sm)
	if err != nil {
		return err
	}
	log.Info("config loaded",
		slog.String("postgres_host", settings.Postgres.Host),
		slog.String("rabbitmq_host", settings.RabbitMQ.Host),
		slog.Bool("debug", settings.App.Debug),
	)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	pgCfg := postgres.Config{DSN: settings.Postgres.DSN(), Debug: settings.App.Debug}
	var db *bun.DB
	for attempt := 1; ; attempt++ {
		db, err = postgres.New(ctx, pgCfg)
		if err == nil {
			break
		}
		log.Warn("postgres connect failed; retrying", slog.Int("attempt", attempt), slog.Any("err", err))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	defer func() { _ = db.Close() }()
	log.Info("postgres connected")

	mqCfg := rabbitmq.Config{
		URL: settings.RabbitMQ.URL(),
		Exchanges: []rabbitmq.Exchange{
			{Name: settings.RabbitMQ.EventsExchange, Type: rabbitmq.Topic},
			{Name: settings.RabbitMQ.LogsExchange, Type: rabbitmq.Topic},
			{Name: settings.RabbitMQ.ConnectorTasksExchange, Type: rabbitmq.Direct},
			{Name: settings.RabbitMQ.ConnectorResultsExchange, Type: rabbitmq.Topic},
			{Name: settings.RabbitMQ.ConnectorHeartbeatsExchange, Type: rabbitmq.Topic},
			{Name: ingest_mq.DefaultExchange, Type: rabbitmq.Topic},
		},
	}
	var mq *rabbitmq.Conn
	for attempt := 1; ; attempt++ {
		mq, err = rabbitmq.New(mqCfg)
		if err == nil {
			break
		}
		log.Warn("rabbitmq connect failed; retrying", slog.Int("attempt", attempt), slog.Any("err", err))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	defer func() { _ = mq.Close() }()
	log.Info("rabbitmq connected")

	bootSink := siem.NewMQSink(mq.Channel, settings.RabbitMQ.LogsExchange)
	siem.EmitInfo(ctx, bootSink, "backplane", "backplane started")
	defer siem.EmitInfo(context.Background(), bootSink, "backplane", "backplane stopping")

	eventsSink := events.NewMQ(mq.Channel, settings.RabbitMQ.EventsExchange)
	log.Info("events sink ready")

	stf := storage.NewFactory()
	storage.RegisterFile(stf, storage.DefaultBasePath)
	storage.RegisterS3(stf)
	storage.RegisterIceberg(stf)
	st, err := stf.Get(storageProvider)
	if err != nil {
		return err
	}
	log.Info("storage selected", slog.String("provider", storageProvider))

	lsf := siem.NewFactory()
	siem.RegisterFile(lsf, siem.DefaultFilePath)
	siem.RegisterStdout(lsf)
	siem.RegisterMQ(lsf, mq.Channel, settings.RabbitMQ.LogsExchange)
	siem.RegisterELK(lsf)
	siem.RegisterFluentd(lsf)
	siem.RegisterLoki(lsf)
	siem.RegisterNagios(lsf)
	siem.RegisterQRadar(lsf)
	siem.RegisterRsyslog(lsf)
	siem.RegisterSeq(lsf)
	siem.RegisterSplunk(lsf)
	siem.RegisterZabbix(lsf)
	sinks := make([]siem.Sink, 0, len(siemProviders))
	for _, name := range siemProviders {
		s, err := lsf.Get(name)
		if err != nil {
			return err
		}
		sinks = append(sinks, s)
	}
	siemSink := siem.NewMulti(sinks...)
	_ = siemSink
	log.Info("siem selected", slog.Any("providers", siemProviders))

	cf := cartridges.NewFactory()
	cartridges.RegisterFilesystem(cf, settings.Cartridges.Root)
	cartridgesProvider, err := cf.Get(settings.Cartridges.Provider)
	if err != nil {
		return err
	}
	log.Info("cartridges provider selected",
		slog.String("provider", settings.Cartridges.Provider),
		slog.String("root", settings.Cartridges.Root),
	)

	// The actions an import runs by itself, beside the request. What a
	// workflow calls is the worker's.
	importActions := registry.New()
	normalize_account.Register(importActions, normalize_account.Deps{
		Lake: st,
		Repo: accounts.NewBunRepository(),
	})
	normalize_access_grant.Register(importActions, normalize_access_grant.Deps{
		Lake:     st,
		Accounts: accounts.NewLookupBunRepository(),
		Mappings: capability_mappings.NewBunRepository(),
		Grants:   capability_grants.NewBunRepository(),
	})
	normalize_employee.Register(importActions, normalize_employee.Deps{
		Lake:     st,
		Mappings: employee_provider_mappings.NewBunRepository(),
		Persons:  persons.NewAttributeLookupBunRepository(),
		OrgUnits: org_units.NewLookupBunRepository(),
		Matches:  employment_record_matches.NewBunRepository(),
	})
	normalize_orgunit.Register(importActions, normalize_orgunit.Deps{Lake: st})
	normalize_person.Register(importActions, normalize_person.Deps{Lake: st})
	llf := llm.NewFactory()
	llm.RegisterOpenAI(llf)
	llm.RegisterAnthropic(llf)
	llm.RegisterGemini(llf)
	llmActive, err := settings.LLM.Active()
	if err != nil {
		return err
	}
	llmClient, err := llf.Get(llmActive.Protocol, llm.Config{
		BaseURL: llmActive.BaseURL,
		APIKey:  llmActive.APIKey,
		Model:   llmActive.Model,
	})
	if err != nil {
		return err
	}
	_ = llmClient
	log.Info("llm selected",
		slog.String("provider", settings.LLM.Provider),
		slog.String("protocol", llmActive.Protocol),
		slog.String("model", llmActive.Model),
	)

	// Integrations -----------------------------------------------------
	appsRepo := applications.NewBunRepository(db)
	environmentsSvc := environments.NewService(environments.Deps{
		Repo: environments.NewRepository(),
		InTx: environments.InTx(directory_users.BunTx(db)),
		Sink: eventsSink,
		Log:  log,
	})
	appsSvc := applications.NewService(appsRepo, eventsSink, sm, nil).
		WithPlaces(placesAdapter{svc: environmentsSvc, tenant: authAdminTenant})

	connRepo := connectors.NewBunRepository(db)
	connKey, err := connectorSigningKey(settings.Connectors.SigningKeyB64)
	if err != nil {
		return fmt.Errorf("connector signing key: %w", err)
	}
	if settings.Connectors.SigningKeyB64 == "" {
		log.Warn("connector signing key is ephemeral — registration strings will not survive a restart")
	}
	connSvc, err := connectors.NewService(connRepo, connKey.Public().(ed25519.PublicKey), nil)
	if err != nil {
		return fmt.Errorf("connectors service: %w", err)
	}

	taskChan, err := mq.Conn.Channel()
	if err != nil {
		return fmt.Errorf("connector tasks channel: %w", err)
	}
	defer func() { _ = taskChan.Close() }()
	taskSvc, err := tasks.NewService(
		tasks.NewBunRepository(db),
		connRepo,
		applicationsForTasks{svc: appsSvc},
		tasks.NewAMQPPublisher(taskChan, settings.RabbitMQ.ConnectorTasksExchange),
		connKey,
		nil,
	)
	if err != nil {
		return fmt.Errorf("connector tasks service: %w", err)
	}
	fileSvc := files.NewService(files.NewBunRepository(db), connRepo, nil)
	estateSvc := estate.NewService(estate.NewBunRepository(), db, nil)
	appsSvc.WithObjects(objectsAdapter{estate: estateSvc})

	// Inventory --------------------------------------------------------
	personsRepo := persons.NewBunRepository(db)
	personsSvc := persons.NewService(personsRepo, eventsSink, nil)

	orgUnitsRepo := org_units.NewBunRepository(db, nil)
	orgUnitsSvc := org_units.NewService(orgUnitsRepo, eventsSink, nil, nil)

	empsRepo := employments.NewBunRepository(db)
	wlsRepo := workloads.NewBunRepository(db)
	custRepo := customers.NewBunRepository(db, nil)
	principalsRepo := principals.NewBunRepository(db)
	erRepo := employee_records.NewBunRepository(db)

	// Principals (subjects-replacement) depends on the body probes.
	principalsSvc := principals.NewService(principals.Deps{
		Repo: principalsRepo,
		Sink: eventsSink,
		Sources: principals.BodySources{
			Employments: principalEmploymentAdapter{repo: empsRepo},
			Workloads:   principalWorkloadAdapter{repo: wlsRepo},
			Customers:   principalCustomerAdapter{repo: custRepo},
		},
	})

	personsBridge := personsAdapter{repo: personsRepo}
	orgUnitsBridge := orgUnitsAdapter{repo: orgUnitsRepo}
	principalRecomputer := principalRecomputerAdapter{svc: principalsSvc}

	empsSvc := employments.NewService(employments.Deps{
		Repo:            empsRepo,
		Sink:            eventsSink,
		Persons:         personsBridge,
		OrgUnits:        orgUnitsBridge,
		Recomputer:      principalRecomputer,
		PersonResolver:  personsBridge,
		OrgUnitResolver: orgUnitsBridge,
	})

	wlsSvc := workloads.NewService(workloads.Deps{
		Repo:        wlsRepo,
		Sink:        eventsSink,
		Employments: workloadEmploymentAdapter{repo: empsRepo},
		Apps:        applicationCheckerAdapter{repo: appsRepo},
	})

	custSvc := customers.NewService(customers.Deps{
		Repo:       custRepo,
		Sink:       eventsSink,
		Recomputer: principalRecomputer,
	})

	personAPI := personAPIAdapter{
		personsRepo: personsRepo,
		personsSvc:  personsSvc,
		empsSvc:     empsSvc,
		empsRepo:    empsRepo,
	}
	resolver := employee_records.NewResolver(erRepo, personAPI)
	erSvc := employee_records.NewService(employee_records.Deps{
		Repo:         erRepo,
		Sink:         eventsSink,
		Apps:         applicationCheckerAdapter{repo: appsRepo},
		Persons:      erPersonsAdapter{repo: personsRepo},
		Employments:  erEmploymentsAdapter{repo: empsRepo},
		AppsResolver: applicationCodeResolver{repo: appsRepo},
		Resolver:     resolver,
	})

	// Engines ----------------------------------------------------------
	ingestRepo := inventory_ingest.NewBunRepository(db)
	ingestSvc := inventory_ingest.NewService(inventory_ingest.Deps{
		Repo: ingestRepo,
		Lake: ingestLakeAdapter{storage: st},
		Sink: eventsSink,
	})

	discoverRepo := inventory_discover.NewBunRepository(db)
	discoverSvc := inventory_discover.NewService(inventory_discover.Deps{
		Repo:     discoverRepo,
		Dispatch: discoverDispatchAdapter{tasks: taskSvc},
		Sink:     eventsSink,
		// A task not taken while it was good for will not be taken.
		TakeWithin: tasks.MaxLifetime + time.Minute,
	})
	// A discover run follows its connector task: taken → running, its
	// result → completed / failed.
	taskSvc.Watch(discoverTaskWatcher{runs: discoverSvc})
	go inventory_discover.RunSweeper(ctx, log.With(slog.String("component", "discover/sweeper")), discoverSvc)

	// Connector heartbeat consumer goroutine.
	hbChan, err := mq.Conn.Channel()
	if err != nil {
		return fmt.Errorf("heartbeat consumer channel: %w", err)
	}
	defer func() { _ = hbChan.Close() }()
	go func() {
		err := connectors.RunHeartbeatConsumer(ctx, log, connSvc, connectors.HeartbeatConsumerConfig{
			Channel:  hbChan,
			Exchange: settings.RabbitMQ.ConnectorHeartbeatsExchange,
			Queue:    settings.RabbitMQ.ConnectorHeartbeatsQueue,
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Error("heartbeat consumer terminated", slog.Any("err", err))
		}
	}()
	log.Info("heartbeat consumer running",
		slog.String("exchange", settings.RabbitMQ.ConnectorHeartbeatsExchange),
		slog.String("queue", settings.RabbitMQ.ConnectorHeartbeatsQueue),
	)

	pkgChan, err := mq.Conn.Channel()
	if err != nil {
		return fmt.Errorf("connector packages channel: %w", err)
	}
	defer func() { _ = pkgChan.Close() }()
	pkgPublisher, err := packages.NewAMQPPublisher(pkgChan, settings.RabbitMQ.ConnectorPackagesExchange)
	if err != nil {
		return err
	}
	pkgSvc, err := packages.NewService(packages.NewBunRepository(db), connRepo, pkgPublisher, connKey, nil)
	if err != nil {
		return fmt.Errorf("connector packages service: %w", err)
	}
	taskSvc.Installs(agentsAdapter{svc: connSvc}, offersAdapter{svc: pkgSvc})

	// Connector results consumer goroutine.
	resChan, err := mq.Conn.Channel()
	if err != nil {
		return fmt.Errorf("results consumer channel: %w", err)
	}
	defer func() { _ = resChan.Close() }()
	go func() {
		err := tasks.RunResultsConsumer(ctx, log, taskSvc, tasks.ResultsConsumerConfig{
			Channel:  resChan,
			Exchange: settings.RabbitMQ.ConnectorResultsExchange,
			Queue:    settings.RabbitMQ.ConnectorResultsQueue,
			Fetch: func(ctx context.Context, raw []byte) {
				sent, err := pkgSvc.Answer(ctx, raw)
				switch {
				case errors.Is(err, packages.ErrFetchRefused):
					log.Warn("connector fetch refused", slog.String("err", err.Error()))
				case err != nil:
					log.Error("connector package not sent", slog.String("err", err.Error()))
				case sent.Parts == 0:
					log.Warn("a connector asked for a package that is not kept",
						slog.String("connector", sent.Connector), slog.String("sha256", sent.SHA256))
				default:
					log.Info("connector package sent",
						slog.String("connector", sent.Connector), slog.String("instance", sent.Instance),
						slog.String("sha256", sent.SHA256), slog.Int("parts", sent.Parts))
				}
			},
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Error("results consumer terminated", slog.Any("err", err))
		}
	}()
	log.Info("results consumer running",
		slog.String("exchange", settings.RabbitMQ.ConnectorResultsExchange),
		slog.String("queue", settings.RabbitMQ.ConnectorResultsQueue),
	)

	e := webserver.New(webserver.Config{
		Debug:            settings.App.Debug,
		CORSAllowOrigins: settings.App.CORSAllowOrigins,
	}, log)

	// Workflows: what starts a run, and moves it on, is here; the steps are
	// carried out by the worker and by the products.
	workflowCatalog, err := workflows.NewCatalog(cartridgesProvider)
	if err != nil {
		return fmt.Errorf("workflows: %w", err)
	}
	workflowsLog := log.With(slog.String("component", "workflows"))
	workflowCatalog.Report(workflowsLog)
	go workflowCatalog.Watch(ctx, settings.Cartridges.Root, workflowsLog)
	workflowsSvc := workflows.NewService(workflows.Deps{
		Repo:    workflows.NewRepository(),
		InTx:    workflows.InTx(directory_users.BunTx(db)),
		Catalog: workflowCatalog,
		Sink:    eventsSink,
		Log:     workflowsLog,
		Modules: modulesForSteps{svc: appsSvc},
	})
	go workflowsSvc.RunBeat(ctx)
	workflowsChan, err := mq.Conn.Channel()
	if err != nil {
		return fmt.Errorf("workflows channel: %w", err)
	}
	defer func() { _ = workflowsChan.Close() }()
	go func() {
		err := workflowsSvc.Listen(ctx, workflowsChan, settings.RabbitMQ.EventsExchange, settings.RabbitMQ.WorkflowsQueue)
		if err != nil && !errors.Is(err, context.Canceled) {
			workflowsLog.Error("events are not heard any more", slog.Any("err", err))
		}
	}()

	// Cartridge → PG mirror sync loops. Cluster-wide singletons via
	// pg_try_advisory_lock so every backplane replica can tick safely.
	policiesRepo := inv_policies.NewBunRepository(db)
	assessmentRunsRepo := policy_assessment_runs.NewBunRepository(db)
	findingsRepo := findings.NewBunRepository(db)
	policyOutcomesRepo := policy_evaluation_outcomes.NewBunRepository(db)
	evidenceChainRepo := evidence_chain.NewBunRepository(db)

	complianceProjectionSvc, err := compliance_projection.NewService(
		cartridgesProvider, findingsRepo, policyOutcomesRepo, assessmentRunsRepo,
	)
	if err != nil {
		return fmt.Errorf("compliance_projection service: %w", err)
	}

	// finding_explanation reaches the model only through the
	// inference-gateway process — never an in-process provider.
	findingExplanationSvc := finding_explanation.NewService(finding_explanation.Deps{
		Findings:  findingsRepo,
		Evidence:  evidenceChainRepo,
		Inference: finding_explanation.NewGatewayClient(settings.LLM.GatewayURL, nil),
		Repo:      finding_explanation.NewBunRepository(db),
		Log:       log,
	})

	policiesSync := core_policies.New(core_policies.Deps{
		Provider: cartridgesProvider,
		Repo:     policiesRepo,
		Log:      log.With(slog.String("component", "policies-sync")),
	})
	go func() {
		if err := policiesSync.RunSyncLoop(ctx, db, core_policies.DefaultSyncInterval); err != nil {
			log.Error("policies sync loop terminated", slog.Any("err", err))
		}
	}()

	// OAuth clients declared as config-as-code (IaC/CaC): a cartridge's
	// client.yaml mirrored to the oauth_clients table so the auth_oauth
	// engine can authenticate them, deactivated when they leave git.
	oauthClientsSync := core_oauth_clients.New(core_oauth_clients.Deps{
		Provider: cartridgesProvider,
		Repo:     oauth_clients.NewRepository(),
		DB:       db,
		Secrets:  secretResolver{sm: sm},
		Tenant:   authAdminTenant,
		Log:      log.With(slog.String("component", "oauth-clients-sync")),
	})
	go func() {
		if err := oauthClientsSync.RunSyncLoop(ctx, core_oauth_clients.DefaultSyncInterval); err != nil {
			log.Error("oauth_clients sync loop terminated", slog.Any("err", err))
		}
	}()

	// Tunable platform config (ADR-011): each engine registers its
	// section schema, the service layers cartridge config.yaml fragments
	// over code defaults, the refresh loop hot-reloads, and the surface
	// is read-only with provenance.
	tunablesRegistry := tunables.NewRegistry()
	if err := auth_session.Register(tunablesRegistry); err != nil {
		return fmt.Errorf("tunables: register session schema: %w", err)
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

	// Every /api/v0 call carries a bearer token pdp issued: backplane:read
	// to read, backplane:write to change anything.
	tokens, err := auth_oauth.NewRemoteVerifier(ctx, settings.OAuth.JWKSURL, settings.OAuth.Issuer, 5*time.Minute)
	if err != nil {
		return fmt.Errorf("token verifier: %w", err)
	}
	apiV0 := e.Group("/api/v0", auth_oauth.RequireToken(tokens))
	auth_oauth.RegisterResourceMetadata(e, settings.OAuth.Issuer)
	cartridges.RegisterRoutes(apiV0, cartridgesProvider)
	tunables.RegisterRoutes(apiV0, tunablesSvc)
	// Glyph auth admin read surfaces (management plane). Secret-stripping
	// views; scoped to the dev tenant until per-tenant resolution lands.
	oauth_clients.RegisterRoutes(apiV0, db, oauth_clients.NewRepository(), authAdminTenant)
	peopleSvc := directory_users.NewService(directory_users.Deps{
		Repo:         directory_users.NewRepository(),
		InTx:         directory_users.BunTx(db),
		Products:     oauth_clients.NewRoles(directory_users.ErrUnknownClient),
		Sessions:     sessions.NewRepository(),
		Sink:         eventsSink,
		HashPassword: auth_password.HashPassword,
		Log:          log,
	})
	directory_users.RegisterRoutes(apiV0, peopleSvc, authAdminTenant)
	teamsSvc := teams.NewService(teams.Deps{
		Repo: teams.NewRepository(),
		InTx: teams.InTx(directory_users.BunTx(db)),
		Sink: eventsSink,
		Log:  log,
	})
	teams.RegisterRoutes(apiV0, teamsSvc, authAdminTenant)
	environments.RegisterRoutes(apiV0, environmentsSvc, authAdminTenant)
	outsideITSM, err := wiring.ITSM(settings.ITSM)
	if err != nil {
		return fmt.Errorf("itsm: %w", err)
	}
	incidentsSvc := incidents.NewService(incidents.Deps{
		Repo:    incidents.NewRepository(),
		InTx:    incidents.InTx(directory_users.BunTx(db)),
		People:  peopleSvc,
		Teams:   teamsSvc,
		Outside: outsideITSM,
		Sink:    eventsSink,
		Log:     log,
	})
	access_plans.RegisterRoutes(apiV0, access_plans.NewService(access_plans.Deps{
		Repo: access_plans.NewRepository(),
		InTx: access_plans.InTx(directory_users.BunTx(db)),
		Sink: eventsSink,
	}))
	incidents.RegisterRoutes(apiV0, incidentsSvc, authAdminTenant, incidentsCaller)
	go incidentsSvc.RunSyncLoop(ctx, authAdminTenant)
	importer.RegisterRoutes(apiV0,
		importer.NewService(
			importDirectoryAdapter{db: db, repo: directory_users.NewRepository()},
			cartridgeClientWriter{root: settings.Cartridges.Root},
			secretWriter{sm: sm},
		),
		importer.NewRegistry(keycloak_provider.New()),
		authAdminTenant)
	sessions.RegisterRoutes(apiV0, db, sessions.NewRepository(), authAdminTenant, nil)
	sign_in_attempts.RegisterRoutes(apiV0, db, sign_in_attempts.NewRepository(), authAdminTenant)
	// Session revoke is a state mutation that emits an event, so it goes
	// through the auth_session engine, not the inventory read routes.
	authSessionSvc := auth_session.NewService(auth_session.Deps{
		Store:  sessionStoreAdapter{db: db, repo: sessions.NewRepository()},
		Sink:   eventsSink,
		Config: func() auth_session.Config { return auth_session.Load(tunablesSvc) },
	})
	auth_session.RegisterAdminRoutes(apiV0, authSessionSvc, authAdminTenant)
	descriptor.RegisterRoutes(apiV0, cartridgesProvider)
	inv_policies.RegisterRoutes(apiV0, policiesRepo)
	workflows.RegisterRoutes(apiV0, workflowsSvc, callingProduct, workflowViewer(db, oauth_clients.NewRepository()))
	policy_assessment_runs.RegisterRoutes(apiV0, assessmentRunsRepo)
	findings.RegisterRoutes(apiV0, findingsRepo)
	policy_evaluation_outcomes.RegisterRoutes(apiV0, policyOutcomesRepo)
	evidence_chain.RegisterRoutes(apiV0, evidenceChainRepo)
	compliance_projection.RegisterRoutes(apiV0, complianceProjectionSvc)
	finding_explanation.RegisterRoutes(apiV0, findingExplanationSvc)
	workflows.RegisterWellKnownRoutes(e, workflowsSvc)
	applications.RegisterRoutes(apiV0, appsSvc, matchingAdapter{svc: connSvc},
		applications.NewTargets(appsSvc, targetsAdapter{svc: connSvc}))
	connectors.RegisterRoutes(apiV0, connSvc)
	tasks.RegisterRoutes(apiV0, taskSvc)
	files.RegisterRoutes(apiV0, fileSvc)
	estate.RegisterRoutes(apiV0, estateSvc, appsSvc, callingProduct)
	packages.RegisterRoutes(apiV0, pkgSvc)
	persons.RegisterRoutes(apiV0, personsSvc)
	accounts.RegisterRoutes(apiV0, db, accounts.NewBunRepository(), accounts.NewLookupBunRepository())
	secrets.RegisterRoutes(apiV0, db,
		secrets.NewPlainBunRepository(), secrets.NewPlainBunRepository(),
		secrets.NewCertBunRepository(), secrets.NewCertBunRepository())
	consent.RegisterRoutes(apiV0, db,
		consent.NewAppBunRepository(), consent.NewAppBunRepository(),
		consent.NewGrantBunRepository(), consent.NewGrantBunRepository())
	access_profile.RegisterRoutes(apiV0, access_profile.NewService(access_profile.NewBunRepository(db)))
	org_units.RegisterRoutes(apiV0, orgUnitsSvc)
	employments.RegisterRoutes(apiV0, empsSvc)
	workloads.RegisterRoutes(apiV0, wlsSvc)
	// Lineage resolver: read-only; NO snapshot writer passed here (R1).
	lineageResolver := workload_lineage.NewResolver(
		wlLineageWorkloadAdapter{repo: wlsRepo},
		wlLineageEmploymentAdapter{repo: empsRepo, orgUnits: orgUnitsRepo},
		wlLineagePersonAdapter{repo: personsRepo},
	)
	workload_lineage.RegisterRoutes(apiV0, lineageResolver)
	customers.RegisterRoutes(apiV0, custSvc)
	employee_records.RegisterRoutes(apiV0, erSvc)
	principals.RegisterRoutes(apiV0, principalsSvc)
	inventory_ingest.RegisterRoutes(apiV0, ingestSvc)
	inventory_discover.RegisterRoutes(apiV0, discoverSvc)

	importSvc, err := inventory_import.NewService(inventory_import.Deps{
		Ingest:  ingestSvc,
		Actions: importActions,
		DB:      db,
		Log:     log,
	})
	if err != nil {
		return fmt.Errorf("inventory_import: %w", err)
	}
	inventory_import.RegisterRoutes(apiV0, importSvc)

	serveErr := make(chan error, 1)
	go func() {
		log.Info("http listening", slog.String("addr", httpAddr))
		if err := e.Start(httpAddr); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-serveErr:
		if err != nil {
			return err
		}
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := e.Shutdown(shutdownCtx); err != nil {
		log.Warn("http shutdown error", slog.Any("err", err))
	}
	return nil
}

// deref returns the pointed-to string, or "" for a nil pointer.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// connectorSigningKey decodes the backplane's Ed25519 signing key from
// its base64 seed, or generates an ephemeral one when none is configured.
func connectorSigningKey(seedB64 string) (ed25519.PrivateKey, error) {
	if seedB64 == "" {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		return key, err
	}
	return wire.CenterKey(seedB64)
}

// -------- Cross-slice adapters --------

// applicationsForTasks lets the tasks slice open an application, by its
// id or its code, for a task.
type applicationsForTasks struct{ svc *applications.Service }

func (a applicationsForTasks) Open(ctx context.Context, ref string) (*tasks.Application, error) {
	app, input, err := a.svc.Open(ctx, ref)
	if errors.Is(err, applications.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s", tasks.ErrApplicationNotFound, ref)
	}
	if err != nil {
		return nil, err
	}
	return &tasks.Application{Code: app.Code, Tags: app.RequiredConnectorTags, Input: input, Active: app.IsActive}, nil
}

// modulesForSteps lets a product's step be given the module an arg
// names: its config with its secrets laid over it, and where it stands.
type modulesForSteps struct{ svc *applications.Service }

func (m modulesForSteps) Open(ctx context.Context, ref string) (map[string]any, error) {
	app, input, err := m.svc.OpenModule(ctx, ref)
	if err != nil {
		return nil, err
	}
	var config map[string]any
	if err := json.Unmarshal(input, &config); err != nil {
		return nil, fmt.Errorf("the input of %s: %w", app.Code, err)
	}
	return map[string]any{
		"id":             app.ID.String(),
		"code":           app.Code,
		"name":           app.Name,
		"environment_id": app.EnvironmentID.String(),
		"system_id":      app.SystemID.String(),
		"config":         config,
	}, nil
}

// placesAdapter tells applications which system a module is of, and
// whether it stands in an environment, so an instance stands only where
// its system does.
type placesAdapter struct {
	svc    *environments.Service
	tenant uuid.UUID
}

func (a placesAdapter) Stands(ctx context.Context, environmentID, systemID uuid.UUID) (bool, error) {
	return a.svc.Stands(ctx, a.tenant, environmentID, systemID)
}

func (a placesAdapter) SystemOf(ctx context.Context, moduleID uuid.UUID) (uuid.UUID, error) {
	m, err := a.svc.ModuleOf(ctx, a.tenant, moduleID)
	if errors.Is(err, environments.ErrModuleNotFound) {
		return uuid.Nil, fmt.Errorf("%w: no module %s", applications.ErrInvalid, moduleID)
	}
	if err != nil {
		return uuid.Nil, err
	}
	return m.SystemID, nil
}

// matchingAdapter bridges applications → connectors.
type matchingAdapter struct{ svc *connectors.Service }

func (m matchingAdapter) MatchingForTags(ctx context.Context, requiredTags []string, onlineOnly bool) (any, error) {
	insts, err := m.svc.MatchingForTags(ctx, requiredTags, onlineOnly)
	if err != nil {
		return nil, err
	}
	out := make([]connectors.InstanceWire, 0, len(insts))
	for _, inst := range insts {
		out = append(out, connectors.NewInstanceWire(inst))
	}
	return out, nil
}

// targetsAdapter bridges applications → connectors: what each connector
// an application's tags choose says its target holds.
// agentsAdapter registers the agent of a system as a connector.
type agentsAdapter struct{ svc *connectors.Service }

func (a agentsAdapter) RegisterAgent(ctx context.Context, name string) (string, error) {
	_, registration, err := a.svc.Register(ctx, name, nil)
	return registration, err
}

// offersAdapter offers the packages kept whose names say the machine
// they are for, the scanner's left out: it is no agent.
type offersAdapter struct{ svc *packages.Service }

func (a offersAdapter) AgentPackages(ctx context.Context) ([]tasks.Offer, error) {
	kept, err := a.svc.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []tasks.Offer{}
	for _, p := range kept {
		d, ok := packages.Describe(p.Name)
		if !ok || d.Product == "syft" {
			continue
		}
		out = append(out, tasks.Offer{Name: p.Name, Format: d.Format, Arch: d.Arch, Version: d.Version, SHA256: p.SHA256, Size: p.Size})
	}
	return out, nil
}

// objectsAdapter lets a system be made of an object the estate found.
type objectsAdapter struct{ estate *estate.Service }

func (a objectsAdapter) Addresses(ctx context.Context, id string) ([]string, error) {
	found, err := a.estate.Found(ctx, id)
	if errors.Is(err, estate.ErrNotFound) {
		return nil, applications.ErrNoObject
	}
	if err != nil {
		return nil, err
	}
	return found.Addresses, nil
}

type targetsAdapter struct{ svc *connectors.Service }

func (a targetsAdapter) TargetsForTags(ctx context.Context, requiredTags []string) ([]applications.ConnectorTarget, error) {
	insts, err := a.svc.MatchingForTags(ctx, requiredTags, false)
	if err != nil {
		return nil, err
	}
	out := make([]applications.ConnectorTarget, 0, len(insts))
	for _, inst := range insts {
		fields := make([]applications.TargetField, 0, len(inst.Target))
		for _, f := range inst.Target {
			fields = append(fields, applications.TargetField{Name: f.Name, Type: f.Type, Secret: f.Secret, Required: f.Required})
		}
		out = append(out, applications.ConnectorTarget{Kind: inst.Kind, LastSeenAt: inst.LastSeenAt, Fields: fields})
	}
	return out, nil
}

// ingestLakeAdapter implements inventory_ingest.Lake by delegating
// to the configured platform/storage backend.
type ingestLakeAdapter struct{ storage storage.Storage }

func (a ingestLakeAdapter) WriteBatch(ctx context.Context, datasetType string, records []map[string]any) (string, error) {
	return a.storage.WriteBatch(ctx, datasetType, records)
}

func (a ingestLakeAdapter) AntiJoin(ctx context.Context, datasetType string, candidates []storage.Candidate) (storage.AntiJoinResult, error) {
	return a.storage.AntiJoin(ctx, datasetType, candidates)
}

// discoverDispatchAdapter sends a discover run as a signed task for its
// application, in the run's story, and names the connector the
// application's tags chose. It does not wait for the result: the task
// and what the connector answers are kept by the tasks slice.
type discoverDispatchAdapter struct {
	tasks *tasks.Service
}

func (a discoverDispatchAdapter) Dispatch(ctx context.Context, cmd inventory_discover.Command) (string, error) {
	target := map[string]any{}
	for k, v := range cmd.Payload {
		target[k] = v
	}
	target["dataset_type"] = cmd.DatasetType
	raw, err := json.Marshal(target)
	if err != nil {
		return "", fmt.Errorf("discover/dispatch: marshal: %w", err)
	}
	task, err := a.tasks.Send(ctx, tasks.SendRequest{
		Application:   cmd.ApplicationID.String(),
		Operation:     cmd.Operation,
		Target:        raw,
		CorrelationID: cmd.CorrelationID,
	})
	if err != nil {
		return "", err
	}
	return task.Connector, nil
}

// discoverTaskWatcher tells the discover engine where a connector task
// got. The run is found by the task's correlation id; a task that is no
// run's is ignored there.
type discoverTaskWatcher struct {
	runs *inventory_discover.Service
}

func (w discoverTaskWatcher) TaskAnswered(ctx context.Context, task *tasks.Task) error {
	switch task.Status {
	case tasks.StatusSent:
		return nil
	case tasks.StatusTaken:
		return w.runs.Advance(ctx, task.CorrelationID, inventory_discover.StatusRunning, "")
	case wire.StatusOK:
		return w.runs.Advance(ctx, task.CorrelationID, inventory_discover.StatusCompleted, "")
	}
	why := "the connector answered " + task.Status
	if task.ErrorMessage != "" {
		why += ": " + task.ErrorMessage
	}
	return w.runs.Advance(ctx, task.CorrelationID, inventory_discover.StatusFailed, why)
}

// personsAdapter bridges persons-repo to the employments slice.
type personsAdapter struct{ repo persons.Repository }

func (a personsAdapter) PersonExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.GetByID(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, persons.ErrNotFound) {
		return false, nil
	}
	return false, err
}
func (a personsAdapter) PersonIDByExternalID(ctx context.Context, externalID string) (uuid.UUID, bool, error) {
	p, err := a.repo.GetByExternalID(ctx, externalID)
	if err == nil {
		return p.ID, true, nil
	}
	if errors.Is(err, persons.ErrNotFound) {
		return uuid.Nil, false, nil
	}
	return uuid.Nil, false, err
}

// orgUnitsAdapter bridges org_units-repo to the employments slice.
type orgUnitsAdapter struct{ repo org_units.Repository }

func (a orgUnitsAdapter) OrgUnitExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.GetByID(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, org_units.ErrNotFound) {
		return false, nil
	}
	return false, err
}
func (a orgUnitsAdapter) OrgUnitIDByExternalID(ctx context.Context, externalID string) (uuid.UUID, bool, error) {
	u, err := a.repo.GetByExternalID(ctx, externalID)
	if err == nil {
		return u.ID, true, nil
	}
	if errors.Is(err, org_units.ErrNotFound) {
		return uuid.Nil, false, nil
	}
	return uuid.Nil, false, err
}

// applicationCheckerAdapter is reused by workloads + employee_records.
type applicationCheckerAdapter struct{ repo applications.Repository }

func (a applicationCheckerAdapter) ApplicationExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.GetByID(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, applications.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// applicationCodeResolver lifts an application code → uuid for
// employee_records bulk upsert.
type applicationCodeResolver struct{ repo applications.Repository }

func (a applicationCodeResolver) ApplicationIDByCode(ctx context.Context, code string) (uuid.UUID, bool, error) {
	app, err := a.repo.GetByCode(ctx, code)
	if err == nil {
		return app.ID, true, nil
	}
	if errors.Is(err, applications.ErrNotFound) {
		return uuid.Nil, false, nil
	}
	return uuid.Nil, false, err
}

// workloadEmploymentAdapter implements workloads.EmploymentChecker.
type workloadEmploymentAdapter struct{ repo employments.Repository }

func (a workloadEmploymentAdapter) EmploymentExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.GetByID(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, employments.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// principalRecomputerAdapter bridges employments/customers → principals.
type principalRecomputerAdapter struct{ svc *principals.Service }

func (a principalRecomputerAdapter) RecomputeForBody(ctx context.Context, kind shared.PrincipalKind, bodyID uuid.UUID) error {
	err := a.svc.RecomputeForBody(ctx, kind, bodyID)
	if err != nil && errors.Is(err, principals.ErrPrincipalMissingForBody) {
		// No principal row yet — recompute is a no-op until one is
		// created. Expected steady state during bulk imports that
		// haven't reached the principals pass yet.
		return nil
	}
	return err
}

// principalEmploymentAdapter / principalWorkloadAdapter /
// principalCustomerAdapter wire principals → underlying body state.
type principalEmploymentAdapter struct{ repo employments.Repository }

func (a principalEmploymentAdapter) EmploymentCode(ctx context.Context, id uuid.UUID) (string, bool, error) {
	e, err := a.repo.GetByID(ctx, id)
	if err == nil {
		return e.Code, true, nil
	}
	if errors.Is(err, employments.ErrNotFound) {
		return "", false, nil
	}
	return "", false, err
}

type principalWorkloadAdapter struct{ repo workloads.Repository }

func (a principalWorkloadAdapter) WorkloadExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.GetByID(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, workloads.ErrNotFound) {
		return false, nil
	}
	return false, err
}

type principalCustomerAdapter struct{ repo customers.Repository }

func (a principalCustomerAdapter) CustomerState(ctx context.Context, id uuid.UUID) (principals.CustomerStateView, error) {
	c, err := a.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, customers.ErrNotFound) {
			return principals.CustomerStateView{Exists: false}, nil
		}
		return principals.CustomerStateView{}, err
	}
	return principals.CustomerStateView{
		Exists:        true,
		EmailVerified: c.EmailVerified,
	}, nil
}

// workload_lineage port adapters — map slice repos to the narrow
// reader ports declared in internal/inventory/workload_lineage/ports.go.

type wlLineageWorkloadAdapter struct{ repo workloads.Repository }

func (a wlLineageWorkloadAdapter) GetByID(ctx context.Context, id uuid.UUID) (*workload_lineage.WorkloadRef, error) {
	w, err := a.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, workloads.ErrNotFound) {
			return nil, workload_lineage.ErrReaderNotFound
		}
		return nil, err
	}
	return &workload_lineage.WorkloadRef{
		ID:                w.ID,
		ExternalID:        w.ExternalID,
		Name:              w.Name,
		OwnerEmploymentID: w.OwnerEmploymentID,
	}, nil
}

type wlLineageEmploymentAdapter struct {
	repo     employments.Repository
	orgUnits org_units.Repository
}

func (a wlLineageEmploymentAdapter) GetByID(ctx context.Context, id uuid.UUID) (*workload_lineage.EmploymentRef, error) {
	e, err := a.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, employments.ErrNotFound) {
			return nil, workload_lineage.ErrReaderNotFound
		}
		return nil, err
	}
	return &workload_lineage.EmploymentRef{
		ID:        e.ID,
		PersonID:  e.PersonID,
		Code:      e.Code,
		StartDate: e.StartDate,
		EndDate:   e.EndDate,
		Title:     deref(e.Description),
		OrgUnit:   a.orgUnitName(ctx, e.OrgUnitID),
	}, nil
}

func (a wlLineageEmploymentAdapter) ListByPerson(ctx context.Context, personID uuid.UUID) ([]*workload_lineage.EmploymentRef, error) {
	emps, err := a.repo.ListByPerson(ctx, personID)
	if err != nil {
		return nil, err
	}
	// Title is free (already loaded); OrgUnit is skipped here to avoid an
	// N+1 lookup — this list only feeds the person-termination calc, whose
	// links are not rendered with org-unit detail.
	out := make([]*workload_lineage.EmploymentRef, len(emps))
	for i, e := range emps {
		out[i] = &workload_lineage.EmploymentRef{
			ID:        e.ID,
			PersonID:  e.PersonID,
			Code:      e.Code,
			StartDate: e.StartDate,
			EndDate:   e.EndDate,
			Title:     deref(e.Description),
		}
	}
	return out, nil
}

// orgUnitName resolves an org-unit id to its display name, best-effort.
// A missing unit or lookup error yields an empty string — the chain still
// renders, just without the org-unit decoration.
func (a wlLineageEmploymentAdapter) orgUnitName(ctx context.Context, id *uuid.UUID) string {
	if id == nil || a.orgUnits == nil {
		return ""
	}
	u, err := a.orgUnits.GetByID(ctx, *id)
	if err != nil || u == nil {
		return ""
	}
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Name
}

type wlLineagePersonAdapter struct{ repo persons.Repository }

func (a wlLineagePersonAdapter) GetByID(ctx context.Context, id uuid.UUID) (*workload_lineage.PersonRef, error) {
	p, err := a.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, persons.ErrNotFound) {
			return nil, workload_lineage.ErrReaderNotFound
		}
		return nil, err
	}
	return &workload_lineage.PersonRef{
		ID:         p.ID,
		ExternalID: p.ExternalID,
		FullName:   p.FullName,
	}, nil
}

// erPersonsAdapter / erEmploymentsAdapter are the employee_records
// service's PersonChecker / EmploymentChecker.
type erPersonsAdapter struct{ repo persons.Repository }

func (a erPersonsAdapter) PersonExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.GetByID(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, persons.ErrNotFound) {
		return false, nil
	}
	return false, err
}

type erEmploymentsAdapter struct{ repo employments.Repository }

func (a erEmploymentsAdapter) EmploymentExistsForPerson(ctx context.Context, empID, personID uuid.UUID) (bool, error) {
	e, err := a.repo.GetByID(ctx, empID)
	if err != nil {
		if errors.Is(err, employments.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return e.PersonID == personID, nil
}

// personAPIAdapter is what the employee_records Resolver dispatches to:
// it lifts (find / create / propagate / primary-employment) onto the
// concrete persons + employments services and repos.
type personAPIAdapter struct {
	personsRepo persons.Repository
	personsSvc  *persons.Service
	empsRepo    employments.Repository
	empsSvc     *employments.Service
}

func (a personAPIAdapter) FindPersonByAttribute(ctx context.Context, key, value string) (uuid.UUID, bool, error) {
	rows, _, err := a.personsRepo.List(ctx, 0, 0)
	if err != nil {
		return uuid.Nil, false, err
	}
	// O(N*M) scan is fine for now — when the inventory grows we will
	// add a dedicated repo method backed by an index on
	// person_attributes(key, value).
	for _, p := range rows {
		attrs, err := a.personsRepo.ListAttributes(ctx, p.ID)
		if err != nil {
			return uuid.Nil, false, err
		}
		for _, attr := range attrs {
			if attr.Key == key && attr.Value == value {
				return p.ID, true, nil
			}
		}
	}
	return uuid.Nil, false, nil
}

func (a personAPIAdapter) CreatePersonWithEmployment(ctx context.Context, key, value string) (uuid.UUID, uuid.UUID, error) {
	stamp := uuid.New().String()
	p, err := a.personsSvc.Create(ctx, persons.CreatePayload{
		ExternalID: "resolver-" + stamp,
		FullName:   "resolver-created",
	})
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("resolver: person: %w", err)
	}
	if _, err := a.personsSvc.AddAttribute(ctx, p.ID, persons.AttributeCreatePayload{
		Key: strings.TrimSpace(key), Value: value,
	}); err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("resolver: seed person attribute: %w", err)
	}
	e, err := a.empsSvc.Create(ctx, employments.CreatePayload{
		PersonID:  p.ID,
		Code:      "active",
		StartDate: time.Now().UTC(),
	})
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("resolver: employment: %w", err)
	}
	return p.ID, e.ID, nil
}

func (a personAPIAdapter) PropagateAttribute(ctx context.Context, personID uuid.UUID, key, value string) error {
	_, err := a.personsSvc.AddAttribute(ctx, personID, persons.AttributeCreatePayload{
		Key: strings.TrimSpace(key), Value: value,
	})
	return err
}

func (a personAPIAdapter) PrimaryEmploymentForPerson(ctx context.Context, personID uuid.UUID) (uuid.UUID, bool, error) {
	active, err := a.empsRepo.ListActiveByPerson(ctx, personID, time.Now().UTC())
	if err != nil {
		return uuid.Nil, false, err
	}
	if len(active) == 0 {
		return uuid.Nil, false, nil
	}
	return active[0].ID, true, nil
}

// sessionStoreAdapter bridges inventory/sessions to the
// auth_session.SessionStore port for the admin revoke path. Mirrors the
// pdp adapter; composition-root glue, so the small duplication is
// intentional. A not-found lookup maps to (nil, nil).
type sessionStoreAdapter struct {
	db   *bun.DB
	repo sessions.Repository
}

func toEngineSession(row *sessions.Session) *auth_session.Session {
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
	}
}

func (a sessionStoreAdapter) Create(ctx context.Context, s *auth_session.Session) error {
	return a.repo.Create(ctx, a.db, &sessions.Session{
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
	})
}

func (a sessionStoreAdapter) GetByTokenHash(ctx context.Context, tenantID uuid.UUID, tokenHash string) (*auth_session.Session, error) {
	row, err := a.repo.GetByTokenHash(ctx, a.db, tenantID, tokenHash)
	if err != nil {
		if errors.Is(err, sessions.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toEngineSession(row), nil
}

func (a sessionStoreAdapter) GetByID(ctx context.Context, tenantID, id uuid.UUID) (*auth_session.Session, error) {
	row, err := a.repo.GetByID(ctx, a.db, tenantID, id)
	if err != nil {
		if errors.Is(err, sessions.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toEngineSession(row), nil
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
		out = append(out, toEngineSession(row))
	}
	return out, nil
}

// secretResolver bridges the secret manager to the oauth_clients sync's
// SecretResolver port, so a confidential cartridge client's secret_ref
// resolves to its plaintext secret without the core package importing
// platform/secretmanagers.
type secretResolver struct{ sm secretmanagers.Manager }

func (r secretResolver) Resolve(ref string) (string, error) { return r.sm.Get(ref) }

// importDirectoryAdapter bridges the importer engine's DirectorySink port to
// inventory/directory_users — imported users land in Glyph's own directory.
type importDirectoryAdapter struct {
	db   *bun.DB
	repo directory_users.Repository
}

func (a importDirectoryAdapter) Exists(ctx context.Context, tenantID uuid.UUID, username string) (bool, error) {
	_, err := a.repo.GetByLogin(ctx, a.db, tenantID, username)
	if err != nil {
		if errors.Is(err, directory_users.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (a importDirectoryAdapter) Create(ctx context.Context, u *importer.ImportedUser) error {
	return a.repo.Create(ctx, a.db, &directory_users.DirectoryUser{
		TenantID:     u.TenantID,
		Username:     u.Username,
		Email:        u.Email,
		DisplayName:  u.DisplayName,
		PasswordHash: u.PasswordHash, // migrated portable hash, or empty
		Status:       u.Status,
	})
}

// cartridgeClientWriter writes a generated client manifest into
// <cartridges-root>/clients/<customer>/apps/<clientID>/client.yaml —
// config-as-code scaffolding from an import. The operator reviews the
// generated files; the oauth_clients sync mirrors them to PG.
type cartridgeClientWriter struct{ root string }

var unsafeFileChars = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func (w cartridgeClientWriter) WriteClient(customer, clientID, yaml string) error {
	// Both name a folder, so neither may be "..", hidden or nothing.
	folder := func(s string) string { return strings.Trim(unsafeFileChars.ReplaceAllString(s, "-"), ".-") }
	customer, app := folder(customer), folder(clientID)
	if customer == "" || app == "" {
		return fmt.Errorf("client %q of %q makes no folder name", clientID, customer)
	}
	dir := filepath.Join(w.root, "clients", customer, "apps", app)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "client.yaml"), []byte(yaml), 0o644)
}

// secretWriter stores a confidential client's secret in the secret manager
// (never in git) for the importer engine.
type secretWriter struct{ sm secretmanagers.Mutator }

func (w secretWriter) PutSecret(ref, value string) error { return w.sm.Set(ref, value) }

// callingProduct is the product whose token the request carries; empty
// when it carries none.
func callingProduct(c echo.Context) string {
	claims, _ := c.Get(auth_oauth.ClaimsKey).(*auth_oauth.Claims)
	if claims == nil {
		return ""
	}
	return claims.ClientID
}

// workflowViewer says whose workflows a request may see and run: a product
// those shown to it; a client of the platform's own cartridge — Engineering
// Studio, the CLI, break-glass — every one. A client that cannot be looked
// up is taken for a product.
func workflowViewer(db bun.IDB, clients oauth_clients.Repository) func(echo.Context) workflows.Viewer {
	return func(c echo.Context) workflows.Viewer {
		product := callingProduct(c)
		if product == "" {
			return workflows.Viewer{}
		}
		cl, err := clients.GetByClientID(c.Request().Context(), db, authAdminTenant, product)
		if err == nil && cl.CartridgeRef == string(cartridges.KindPlatform) {
			return workflows.Everyone
		}
		return workflows.Viewer{Product: product}
	}
}

// incidentsCaller is the product whose token the request carries.
func incidentsCaller(c echo.Context) incidents.Caller {
	claims, _ := c.Get(auth_oauth.ClaimsKey).(*auth_oauth.Claims)
	if claims == nil {
		return incidents.Caller{}
	}
	return incidents.Caller{Product: claims.ClientID, Subject: claims.Subject}
}
