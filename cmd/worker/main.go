// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Command worker carries out the steps of workflows that call the
// backplane's own actions. It moves no run and decides nothing of one: it
// takes a step that waits, does it, and says how it ended.
//
// Run as many as there is work for: they share one line of steps, and a
// step is taken by one of them. AURELION_WORKER_SLOTS is how many steps a
// worker carries out at once, AURELION_WORKER_TAGS the labels it wears.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aurelion-solutions/backplane/cmd/internal/wiring"
	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/config"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/core/logger"
	"github.com/aurelion-solutions/backplane/internal/core/postgres"
	"github.com/aurelion-solutions/backplane/internal/core/rabbitmq"
	"github.com/aurelion-solutions/backplane/internal/core/workflows"
	"github.com/aurelion-solutions/backplane/internal/core/workflows/actions/http"
	"github.com/aurelion-solutions/backplane/internal/core/workflows/actions/noop"
	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/engines/access_apply"
	access_apply_action "github.com/aurelion-solutions/backplane/internal/engines/access_apply/action"
	"github.com/aurelion-solutions/backplane/internal/engines/access_generate"
	access_generate_run "github.com/aurelion-solutions/backplane/internal/engines/access_generate/actions/run"
	"github.com/aurelion-solutions/backplane/internal/engines/access_plan"
	access_plan_action "github.com/aurelion-solutions/backplane/internal/engines/access_plan/action"
	normalize_access_grant "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/access_grant_record"
	normalize_account "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/account"
	normalize_employee "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/employee"
	normalize_estate "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/estate"
	normalize_orgunit "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/orgunit"
	normalize_person "github.com/aurelion-solutions/backplane/internal/engines/inventory_normalize/actions/person"
	"github.com/aurelion-solutions/backplane/internal/engines/policy_assessment"
	"github.com/aurelion-solutions/backplane/internal/engines/policy_assessment/actions/assess"
	cedarmech "github.com/aurelion-solutions/backplane/internal/engines/policy_assessment/mechanisms/cedar"
	opamech "github.com/aurelion-solutions/backplane/internal/engines/policy_assessment/mechanisms/opa"
	sodmech "github.com/aurelion-solutions/backplane/internal/engines/policy_assessment/mechanisms/sod"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	connector_keepfiles "github.com/aurelion-solutions/backplane/internal/integrations/connectors/actions/keepfiles"
	connector_send "github.com/aurelion-solutions/backplane/internal/integrations/connectors/actions/send"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/files"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/accounts"
	"github.com/aurelion-solutions/backplane/internal/inventory/capabilities"
	"github.com/aurelion-solutions/backplane/internal/inventory/capability_grants"
	"github.com/aurelion-solutions/backplane/internal/inventory/capability_mappings"
	"github.com/aurelion-solutions/backplane/internal/inventory/consent"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/employee_provider_mappings"
	"github.com/aurelion-solutions/backplane/internal/inventory/employment_record_matches"
	"github.com/aurelion-solutions/backplane/internal/inventory/employments"
	"github.com/aurelion-solutions/backplane/internal/inventory/estate"
	estate_labels "github.com/aurelion-solutions/backplane/internal/inventory/estate/actions"
	"github.com/aurelion-solutions/backplane/internal/inventory/evidence_chain"
	"github.com/aurelion-solutions/backplane/internal/inventory/findings"
	"github.com/aurelion-solutions/backplane/internal/inventory/incidents"
	incidents_keyed "github.com/aurelion-solutions/backplane/internal/inventory/incidents/actions"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/oauth_clients"
	"github.com/aurelion-solutions/backplane/internal/inventory/org_units"
	"github.com/aurelion-solutions/backplane/internal/inventory/persons"
	"github.com/aurelion-solutions/backplane/internal/inventory/policy_assessment_runs"
	"github.com/aurelion-solutions/backplane/internal/inventory/policy_evaluation_outcomes"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
	"github.com/aurelion-solutions/backplane/internal/inventory/secrets"
	"github.com/aurelion-solutions/backplane/internal/inventory/shared"
	"github.com/aurelion-solutions/backplane/internal/inventory/teams"
	"github.com/aurelion-solutions/backplane/internal/inventory/workload_lineage"
	"github.com/aurelion-solutions/backplane/internal/inventory/workloads"
	mail_send "github.com/aurelion-solutions/backplane/internal/platform/mail/actions"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
	"github.com/aurelion-solutions/backplane/internal/platform/siem"
	"github.com/aurelion-solutions/backplane/internal/platform/storage"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

const (
	logLevel           = "info"
	defaultWorkerSlots = 4
	storageProvider    = "file"
)

// tenant is the one tenant there is.
var tenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

func main() {
	printBanner()
	log := logger.New(os.Stderr, logLevel)
	if err := run(log); err != nil {
		log.Error("worker failed", slog.Any("err", err))
		os.Exit(1)
	}
}

func printBanner() {
	fmt.Println("worker — carries out the steps of workflows")
	fmt.Println()
	fmt.Println("  AURELION_WORKER_SLOTS  steps at once (default 4)")
	fmt.Println("  AURELION_WORKER_TAGS   labels it wears, comma-separated")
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
			{Name: settings.RabbitMQ.LogsExchange, Type: rabbitmq.Topic},
			{Name: settings.RabbitMQ.EventsExchange, Type: rabbitmq.Topic},
			{Name: settings.RabbitMQ.ConnectorTasksExchange, Type: rabbitmq.Direct},
		},
	})
	if err != nil {
		return err
	}
	defer func() { _ = mq.Close() }()
	log.Info("rabbitmq connected")

	bootSink := siem.NewMQSink(mq.Channel, settings.RabbitMQ.LogsExchange)
	siem.EmitInfo(ctx, bootSink, "worker", "worker started")
	defer siem.EmitInfo(context.Background(), bootSink, "worker", "worker stopping")

	eventsSink := events.NewMQ(mq.Channel, settings.RabbitMQ.EventsExchange)
	log.Info("events sink ready")

	// Cartridges: the policies and what access is given for.
	cf := cartridges.NewFactory()
	cartridges.RegisterFilesystem(cf, settings.Cartridges.Root)
	provider, err := cf.Get(settings.Cartridges.Provider)
	if err != nil {
		return err
	}
	log.Info("cartridges provider selected",
		slog.String("provider", settings.Cartridges.Provider),
		slog.String("root", settings.Cartridges.Root),
	)

	// Storage (data lake) — needed by inventory_normalize actions that
	// read raw records from lake batches by storage_key.
	stf := storage.NewFactory()
	storage.RegisterFile(stf, storage.DefaultBasePath)
	storage.RegisterS3(stf)
	storage.RegisterIceberg(stf)
	st, err := stf.Get(storageProvider)
	if err != nil {
		return err
	}
	log.Info("storage selected", slog.String("provider", storageProvider))

	// Every action a workflow may call of the backplane.
	reg := registry.New()
	noop.Register(reg)
	http.Register(reg)
	mailSender, mailFrom, err := wiring.Mail(settings.Mail)
	if err != nil {
		return err
	}
	mail_send.Register(reg, mailSender, mailFrom)
	normalize_account.Register(reg, normalize_account.Deps{
		Lake: st,
		Repo: accounts.NewBunRepository(),
	})
	normalize_access_grant.Register(reg, normalize_access_grant.Deps{
		Lake:     st,
		Accounts: accounts.NewLookupBunRepository(),
		Mappings: capability_mappings.NewBunRepository(),
		Grants:   capability_grants.NewBunRepository(),
	})
	normalize_employee.Register(reg, normalize_employee.Deps{
		Lake:     st,
		Mappings: employee_provider_mappings.NewBunRepository(),
		Persons:  persons.NewAttributeLookupBunRepository(),
		OrgUnits: org_units.NewLookupBunRepository(),
		Matches:  employment_record_matches.NewBunRepository(),
	})
	normalize_orgunit.Register(reg, normalize_orgunit.Deps{Lake: st})
	normalize_person.Register(reg, normalize_person.Deps{Lake: st})

	// policy_assessment engine: store of cartridge-loaded policies +
	// dispatcher with the mechanism handlers this worker supports.
	policyStore := policy_assessment.NewStore()
	if n, err := policyStore.Reload(ctx, provider); err != nil {
		return fmt.Errorf("policy_assessment: store reload: %w", err)
	} else {
		log.Info("policy store loaded", slog.Int("entries", n))
	}
	policyDispatcher := policy_assessment.NewDispatcher()
	policyDispatcher.Register(opamech.New())
	policyDispatcher.Register(cedarmech.New())
	policyDispatcher.Register(sodmech.New())
	if ok, errs := policyDispatcher.PrepareAll(ctx, policyStore.All()); len(errs) > 0 {
		for _, e := range errs {
			log.Warn("policy prepare failed", slog.Any("err", e))
		}
		log.Info("policy prepare done", slog.Int("ok", ok), slog.Int("errors", len(errs)))
	} else {
		log.Info("policy prepare done", slog.Int("ok", ok))
	}

	// Lineage resolver + snapshot repo for the NHI assessment pass.
	wlsRepo := workloads.NewBunRepository(db)
	empsRepo := employments.NewBunRepository(db)
	personsRepo := persons.NewBunRepository(db)
	lineageRepo := workload_lineage.NewBunRepository(db)
	lineageResolver := workload_lineage.NewResolver(
		workerLineageWorkloadAdapter{repo: wlsRepo},
		workerLineageEmploymentAdapter{repo: empsRepo, orgUnits: org_units.NewBunRepository(db, nil)},
		workerLineagePersonAdapter{repo: personsRepo},
	)

	// policy_assessment.assess evaluates the active policy catalogue against the inventory
	// snapshot and persists findings.
	assess.Register(reg, assess.Deps{
		DB:             db,
		AccountsRepo:   accounts.NewBunRepository(),
		WorkloadsRepo:  wlsRepo,
		PrincipalsRepo: principals.NewBunRepository(db),
		SecretsPlain:   secrets.NewPlainBunRepository(),
		SecretsCert:    secrets.NewCertBunRepository(),
		ConsentApps:    consent.NewAppBunRepository(),
		ConsentGrants:  consent.NewGrantBunRepository(),
		OwnerTerminus: workerOwnerTerminusAdapter{
			principals: principals.NewBunRepository(db),
			emps:       empsRepo,
			resolver:   lineageResolver,
		},
		Lineage:      workerLineageResolverAdapter{resolver: lineageResolver},
		Snapshots:    workerSnapshotWriterAdapter{resolver: lineageResolver, repo: lineageRepo},
		RunsRepo:     policy_assessment_runs.NewBunRepository(db),
		FindingsRepo: findings.NewBunRepository(db),
		OutcomesSvc:  policy_evaluation_outcomes.NewService(policy_evaluation_outcomes.NewBunRepository(db)),
		EvidenceSvc:  evidence_chain.NewService(evidence_chain.NewBunRepository(db)),
		Store:        policyStore,
		Dispatcher:   policyDispatcher,
	})

	// connectors.send — a task for each application
	// named, to the connector its tags choose. Tasks are signed with the
	// backplane's key, so a worker without the key in its settings sends
	// none.
	connRepo := connectors.NewBunRepository(db)
	appsSvc := applications.NewService(applications.NewBunRepository(db), nil, sm, nil)
	sendDeps := connector_send.Deps{
		Applications: workerApplicationsCarrying{svc: appsSvc},
		Unable:       "the connector signing key is not in this worker's settings (connectors.signing_key_b64)",
	}
	var taskSvc *tasks.Service
	if settings.Connectors.SigningKeyB64 != "" {
		connKey, err := wire.CenterKey(settings.Connectors.SigningKeyB64)
		if err != nil {
			return fmt.Errorf("connector signing key: %w", err)
		}
		taskChan, err := mq.Conn.Channel()
		if err != nil {
			return fmt.Errorf("connector tasks channel: %w", err)
		}
		defer func() { _ = taskChan.Close() }()
		taskSvc, err = tasks.NewService(
			tasks.NewBunRepository(db),
			connRepo,
			workerApplicationsForTasks{svc: appsSvc},
			tasks.NewAMQPPublisher(taskChan, settings.RabbitMQ.ConnectorTasksExchange),
			connKey,
			nil,
		)
		if err != nil {
			return fmt.Errorf("connector tasks service: %w", err)
		}
		sendDeps.Tasks = taskSvc
	}
	connector_send.Register(reg, sendDeps)

	// connectors.keep_files — what agents say of their files, from the
	// lake into connector_files.
	connector_keepfiles.Register(reg, connector_keepfiles.Deps{
		Lake:  st,
		Files: files.NewService(files.NewBunRepository(db), connRepo, nil),
	})

	// inventory_normalize.estate — what connectors' collects brought,
	// from the kept task results into the estate.
	estateSvc := estate.NewService(estate.NewBunRepository(), db, nil)
	normalize_estate.Register(reg, normalize_estate.Deps{Tasks: tasks.NewBunRepository(db), Estate: estateSvc})

	// labels.set, labels.remove.
	estate_labels.Register(reg, estateSvc)

	// access_generate.run, access_plan.plan, access_apply.run and .due —
	// who is to have which accounts, what is to be done for it, and doing it.
	inTx := directory_users.BunTx(db)
	accountsRepo := accounts.NewBunRepository()
	principalsRepo := principals.NewBunRepository(db)
	orgUnitsRepo := org_units.NewBunRepository(db, nil)
	applicationsRepo := applications.NewBunRepository(db)
	accessRules := policy_assessment.NewDispatcher()
	accessRules.Register(opamech.New())
	accessEngine, err := access_generate.New(access_generate.Deps{
		Cartridges:   provider,
		Rules:        wiring.AccessRules{Dispatcher: accessRules},
		Initiatives:  initiatives.NewBunRepository(),
		Principals:   principalsRepo,
		Employments:  empsRepo,
		OrgUnits:     orgUnitsRepo,
		Applications: applicationsRepo,
		Capabilities: capabilities.NewBunRepository(db),
		DB:           db,
		Events:       eventsSink,
		Actor:        "engine:access_generate",
	})
	if err != nil {
		return fmt.Errorf("access_generate engine: %w", err)
	}
	access_generate_run.Register(reg, access_generate_run.Deps{Engine: accessEngine})
	accessPlans := access_plans.NewService(access_plans.Deps{
		Repo: access_plans.NewRepository(),
		InTx: access_plans.InTx(inTx),
		Sink: eventsSink,
	})
	access_plan_action.Register(reg, access_plan.New(access_plan.Deps{
		InTx:         access_plans.InTx(inTx),
		Lock:         wiring.LockAccess,
		Generator:    wiring.Generator{Engine: accessEngine},
		Plans:        accessPlans,
		Initiatives:  initiatives.NewBunRepository(),
		Accounts:     accountsRepo,
		Principals:   principalsRepo,
		Employments:  empsRepo,
		Persons:      personsRepo,
		OrgUnits:     orgUnitsRepo,
		Applications: applicationsRepo,
		Cartridges:   provider,
	}))
	applyDeps := access_apply.Deps{
		InTx:        access_plans.InTx(inTx),
		Lock:        wiring.HoldAccess(db),
		Plans:       accessPlans,
		Initiatives: initiatives.NewBunRepository(),
		Principals:  principalsRepo,
		Accounts:    accountsRepo,
	}
	if taskSvc != nil {
		applyDeps.Tasks = taskSvc
	}
	access_apply_action.Register(reg, access_apply.New(applyDeps))

	// incidents.keep, incidents.move, incidents.update.
	outsideITSM, err := wiring.ITSM(settings.ITSM)
	if err != nil {
		return fmt.Errorf("itsm: %w", err)
	}
	incidents_keyed.Register(reg, incidents.NewService(incidents.Deps{
		Repo: incidents.NewRepository(),
		InTx: incidents.InTx(inTx),
		People: directory_users.NewService(directory_users.Deps{
			Repo:     directory_users.NewRepository(),
			InTx:     inTx,
			Products: oauth_clients.NewRoles(directory_users.ErrUnknownClient),
			Sink:     eventsSink,
			Log:      log,
		}),
		Teams:   teams.NewService(teams.Deps{Repo: teams.NewRepository(), InTx: teams.InTx(inTx), Sink: eventsSink, Log: log}),
		Outside: outsideITSM,
		Sink:    eventsSink,
		Log:     log,
	}), tenant)

	host, err := os.Hostname()
	if err != nil {
		return fmt.Errorf("the name of this host: %w", err)
	}
	executor := &workflows.Executor{
		Service: workflows.NewService(workflows.Deps{
			Repo: workflows.NewRepository(),
			InTx: workflows.InTx(inTx),
			Sink: eventsSink,
			Log:  log,
		}),
		Actions: reg,
		Secrets: settings.Workflows.Secrets,
		Name:    fmt.Sprintf("%s-%d", host, os.Getpid()),
		Labels:  envTags("AURELION_WORKER_TAGS"),
		Slots:   envInt("AURELION_WORKER_SLOTS", defaultWorkerSlots),
		Log:     log,
	}
	log.Info("worker ready",
		slog.String("name", executor.Name),
		slog.Int("actions", len(reg.All())),
		slog.Int("slots", executor.Slots),
		slog.Any("labels", executor.Labels),
	)
	if err := executor.Run(ctx); err != nil {
		return err
	}
	log.Info("worker stopped")
	return nil
}

func envInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// envTags parses a CSV env var (e.g. "gpu,llm,prod") into a deduped,
// trimmed slice of non-empty entries. Returns nil for unset/empty vars.
func envTags(key string) []string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return nil
	}
	seen := map[string]struct{}{}
	out := []string{}
	for _, raw := range strings.Split(v, ",") {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

// -------- workload_lineage port adapters --------

// workerLineageWorkloadAdapter maps workloads.Repository → workload_lineage.WorkloadReader.
// workerApplicationsForTasks lets the tasks slice open an application,
// by its id or its code, for a task.
type workerApplicationsForTasks struct{ svc *applications.Service }

func (a workerApplicationsForTasks) Open(ctx context.Context, ref string) (*tasks.Application, error) {
	app, input, err := a.svc.Open(ctx, ref)
	if errors.Is(err, applications.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s", tasks.ErrApplicationNotFound, ref)
	}
	if err != nil {
		return nil, err
	}
	return &tasks.Application{Code: app.Code, Tags: app.RequiredConnectorTags, Input: input, Active: app.IsActive}, nil
}

// workerApplicationsCarrying names, for connectors.send, the
// applications in service that carry every one of the tags.
type workerApplicationsCarrying struct{ svc *applications.Service }

func (a workerApplicationsCarrying) Carrying(ctx context.Context, tags []string) ([]string, error) {
	apps, err := a.svc.Carrying(ctx, tags)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(apps))
	for _, app := range apps {
		codes = append(codes, app.Code)
	}
	return codes, nil
}

type workerLineageWorkloadAdapter struct{ repo workloads.Repository }

func (a workerLineageWorkloadAdapter) GetByID(ctx context.Context, id uuid.UUID) (*workload_lineage.WorkloadRef, error) {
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

// workerLineageEmploymentAdapter maps employments.Repository → workload_lineage.EmploymentReader.
type workerLineageEmploymentAdapter struct {
	repo     employments.Repository
	orgUnits org_units.Repository
}

func (a workerLineageEmploymentAdapter) GetByID(ctx context.Context, id uuid.UUID) (*workload_lineage.EmploymentRef, error) {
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
		Title:     derefStr(e.Description),
		OrgUnit:   a.orgUnitName(ctx, e.OrgUnitID),
	}, nil
}

func (a workerLineageEmploymentAdapter) ListByPerson(ctx context.Context, personID uuid.UUID) ([]*workload_lineage.EmploymentRef, error) {
	emps, err := a.repo.ListByPerson(ctx, personID)
	if err != nil {
		return nil, err
	}
	out := make([]*workload_lineage.EmploymentRef, len(emps))
	for i, e := range emps {
		out[i] = &workload_lineage.EmploymentRef{
			ID:        e.ID,
			PersonID:  e.PersonID,
			Code:      e.Code,
			StartDate: e.StartDate,
			EndDate:   e.EndDate,
			Title:     derefStr(e.Description),
		}
	}
	return out, nil
}

// orgUnitName resolves an org-unit id to its display name, best-effort.
func (a workerLineageEmploymentAdapter) orgUnitName(ctx context.Context, id *uuid.UUID) string {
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

// derefStr returns the pointed-to string, or "" for a nil pointer.
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// workerLineagePersonAdapter maps persons.Repository → workload_lineage.PersonReader.
type workerLineagePersonAdapter struct{ repo persons.Repository }

func (a workerLineagePersonAdapter) GetByID(ctx context.Context, id uuid.UUID) (*workload_lineage.PersonRef, error) {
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

// workerLineageResolverAdapter maps workload_lineage.Resolver → assess.LineageResolver.
// It adapts the full OwnershipChain to assess's local ResolvedChain view.
// workerOwnerTerminusAdapter resolves a secret owner's terminus for the
// assess secret pass: workload principals route through the lineage
// resolver; employment principals are terminated when the person holds
// no active employment.
type workerOwnerTerminusAdapter struct {
	principals principals.Repository
	emps       employments.Repository
	resolver   *workload_lineage.Resolver
}

func (a workerOwnerTerminusAdapter) Resolve(ctx context.Context, principalID uuid.UUID) (string, error) {
	p, err := a.principals.GetByID(ctx, principalID)
	if err != nil {
		if errors.Is(err, principals.ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	switch p.Kind {
	case shared.PrincipalKindWorkload:
		if p.PrincipalWorkloadID == nil {
			return "", nil
		}
		chain, rerr := a.resolver.Resolve(ctx, *p.PrincipalWorkloadID)
		if rerr != nil {
			return "", rerr
		}
		return chain.Terminus, nil
	case shared.PrincipalKindEmployment:
		if p.PrincipalEmploymentID == nil {
			return "", nil
		}
		emp, eerr := a.emps.GetByID(ctx, *p.PrincipalEmploymentID)
		if eerr != nil {
			return "", eerr
		}
		all, aerr := a.emps.ListByPerson(ctx, emp.PersonID)
		if aerr != nil {
			return "", aerr
		}
		active, cerr := a.emps.ListActiveByPerson(ctx, emp.PersonID, time.Now().UTC())
		if cerr != nil {
			return "", cerr
		}
		if len(all) > 0 && len(active) == 0 {
			return "terminated_human", nil
		}
		return "active_human", nil
	}
	return "", nil
}

type workerLineageResolverAdapter struct{ resolver *workload_lineage.Resolver }

func (a workerLineageResolverAdapter) Resolve(ctx context.Context, workloadID uuid.UUID) (assess.ResolvedChain, error) {
	chain, err := a.resolver.Resolve(ctx, workloadID)
	if err != nil {
		return assess.ResolvedChain{}, err
	}
	rc := assess.ResolvedChain{
		WorkloadID: chain.WorkloadID,
		Terminus:   chain.Terminus,
	}
	// Extract owner details from the person link if present.
	for _, l := range chain.Links {
		if l.Kind == "person" {
			rc.OwnerPersonID = l.RefID
			rc.OwnerLabel = l.Label
			rc.LastTerminationDate = l.EndDate
		}
	}
	return rc, nil
}

// workerSnapshotWriterAdapter satisfies assess.SnapshotWriter by re-resolving
// the full OwnershipChain and persisting it via the lineage repository.
// This is the ONLY path that writes snapshots (R1).
type workerSnapshotWriterAdapter struct {
	resolver *workload_lineage.Resolver
	repo     *workload_lineage.BunRepository
}

func (a workerSnapshotWriterAdapter) RecordSnapshot(ctx context.Context, workloadID uuid.UUID) error {
	chain, err := a.resolver.Resolve(ctx, workloadID)
	if err != nil {
		return err
	}
	return a.repo.RecordSnapshot(ctx, chain)
}

// Suppress unused-import warning when one of the imports isn't yet
// reached on a particular code path during refactors.
var _ = errors.New
