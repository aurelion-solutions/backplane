# Changelog

All notable changes to this project are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/);
this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- `GET /products/{product}/settings`: the `settings.yaml` of a product's cartridges, the shared one first, as the product is to read them.
- `GET /products/{product}/settings` also hands over the YAML files under a cartridge's `defs/` and `sets/`, by their path, so a product keeps its definitions one a file.

#### A step for each item

- `type: for_each` in a workflow: steps done for each item of a list, each item a chain of its own, `at_once` of them under way together; `${item}` in their args. A step row says its `item`. Migration `20261218140000_workflow_items`.

#### Modules

- An application may be a module of a system in an environment: `environment_id` and `system_id` on `POST /applications`; `GET /applications?modules=true&environment=&system=`. Migration `20261218100000_modules`.
- A product's action may `opens` args: the worker that claims the step is given each named module, its secrets laid over its config. The step keeps only the module's id.
- Three levels: a system is made of modules, the same in every environment (`POST /systems/{id}/modules`, `PATCH`/`DELETE /modules/{id}`, `modules` of each system in `GET /environments`); an application with `environment_id` and `module_id` is an instance of a module, several of one module may stand in one environment. An application's `name` is no longer unique. `?module=` on `GET /applications`. Events `inventory.module.added`, `.renamed`, `.removed`. Migration `20261221120000_modules` makes a module of every instance there is, its name without the «in <environment>».
- Two instances in one environment have different names, case aside (`409`, `applications: another instance in this environment has this name`); in another environment a name is free again. Migration `20261221140000_instance_names`.
- Resources: the objects of the estate that serve a system in an environment, or one instance of a module of it there, many to many. `PUT /resources` puts a whole list in place, `GET /resources` reads it; event `inventory.resources.set`. Migration `20261222100000_resources`.

#### Workflows shown to a product

- A workflow's file may say `shown_to: [<product>]`: products that see it and start it besides those whose actions it calls — a platform's workflow a product asks for. `policy_assessment` is shown to Lens; migration `20261222120000_policy_assessment_lens` gives Lens the runs it made before.

#### Environments

- `inventory/environments`: the environments a customer runs and the systems that stand in each, the same for every product. `/environments`, `/environments/{id}/systems` and `PATCH /systems/{id}`; events `inventory.environment.*` and `inventory.system.renamed`. Migration `20261217120000_environments`.
- `DELETE /environments/{id}/systems/{systemID}` takes a system out of an environment, 409 while a module of it is there; the system stays in the other environments. Event `inventory.environment.system_removed`. A module now has to be of a system that stands in its environment. Migration `20261221100000_modules_stand`.

#### Access by rules, carried out

- `engines/access_plan`: compares the accounts a principal is to have by the cartridges' rules with those it has, and writes the difference down as a plan: what to create, block, unblock or delete, by which rule, and on what day. Action `access_plan.plan`.
- `engines/access_apply`: carries a plan out through the connectors. It looks into the system before and after each change, drops what is no longer wanted, and goes on past an item that fails. Actions `access_apply.run` and `access_apply.due`.
- `inventory/access_plans`: `GET /access-plans`, `GET /access-plans/{id}`, `POST /access-plans/{id}/approval`. A plan that blocks or deletes anything is not carried out until a person approved it. Events `access.plan.approved`, `.done`, `.failed`.
- Rules that give access: a cartridge's policy with `"gives": "access"`. What it gives may start and end on a day, and may be an account kept and blocked. Initiatives have `state`, and the kinds `birthright` and `grace`.
- `GET /principals?employment_id=`.
- Migration `20261217100000_access_plans`.

#### What a run saw, and how urgent it is

- `finding_sightings` keeps which findings each assessment run saw, new and known alike. `GET /findings?seen_in_run_id=` asks by it, in place of `last_seen_run_id`, and the compliance projections of a run no longer lose findings a later run saw again. Migration `20261217110000_finding_sightings`.
- `finding.priority_factors` of a policy's manifest: the points a rule adds to the priority of its findings. The engine knows no kind of finding by name.
- `POST /inventory/import` always brings every record to its tables. Sending a file again after a failure used to do nothing: the lake already knew the records.
- Letters are signed "Aurelion" unless `mail.from_name` says otherwise.

#### Workflows

- `internal/core/workflows`: runs processes written as files of the cartridges (`<cartridge>/workflows/*.yaml`). A step calls an action or waits for an event or a person's decision; `next` leads to the steps after it, always, by `if` or by `else`, and branches run side by side. A run starts by hand, by a schedule or by an event. The contract is the package's `README.md`.
- `/workflows`, `/workflow-runs`, `/workflow-steps`, `/workflow-workers` and `/workflow-actions` under `/api/v0`; `GET /.well-known/workflow-schema.json`, the JSON Schema of a file with the args of every action there is.
- A file that does not read is listed with why (`problem`), and the others work.
- Products carry out their own steps over HTTP: a product declares its actions (`PUT /workflow-actions/{product}`), asks for work (`POST /workflow-steps/claim`), says it is still at it and answers (`/heartbeat`, `/result`), and tells its events (`POST /workflow-events`). The backplane never calls a product.
- `keep_runs: true` in a workflow's file: its runs are never cleared away. Any other run is, 30 days after it ends.
- `cause` on `POST /workflows/{name}/runs` names the occasion: said again, it starts nothing and answers with the run it started.
- A run's end is the event `workflow.run.completed`, `.failed` or `.cancelled`, written in the transaction that ends the run and told once the broker takes it. Another workflow may start by it; a chain ends at sixteen.
- Actions: `http.request` calls an outside service, `mail.send` writes a letter, `incidents.keep`, `.move` and `.update` keep incidents by a key, `labels.set` and `.remove` label objects of the estate.
- Settings `workflows.secrets`: what a file names as `${secrets.X}` in the args of `http.request`. The worker fills them in just before the call; runs and answers hold the name.
- `cmd/worker` needs the `mail`, `itsm` and `workflows` settings too.
- Migration `20261216230000_workflows`: tables `workflow_actions`, `workflow_runs`, `workflow_steps`, `workflow_fires`, `workflow_workers`, `workflow_outbox`. It drops the tables of the pipelines with the runs in them.

#### Incidents

- `inventory/incidents`: the incidents of every product, each with the product that opened it, its stages, team, assignee, the objects it touches and its whole history. `/incidents`, `/incident-stages`, `/incident-people`, `/incident-teams`.
- An incident a workflow keeps goes by a key: `PUT /incidents/keyed` opens, updates or closes it by what is wrong now.
- `platform/itsm`: Jira Service Management, ServiceNow and BMC Helix ITSM keep the incidents in place of the backplane when the secret `itsm` names one; the backplane keeps copies and syncs them every 10 minutes.
- Migration `20261216200000_incidents`.

#### What products expect to be there

- `PUT /estate/expected`: a product says all it expects and no report has brought, such as the VMs of a plan. Each waits in the estate under an id `expected:…`, takes labels and a site like any object, and is told in the feed with `expected`, who expects it and since when. Once a report brings one of its name, what it was given passes to that one.
- The feed tells an object taken out as `"object": null`.
- Migration `20261216220000_estate_expected`.

#### Labels on the estate

- Labels people and products put on objects of the estate are the backplane's: `PATCH /estate/labels` sets and removes them on many objects at once and answers which changed. The feed tells them with each object (`labels`), so every product sees the same ones; a found device's pass to the one it turns out to be.
- Migration `20261216210000_estate_labels`.

#### People, their roles in products, and teams

- `inventory/directory_users` gets a service and a write API: `POST /directory-users`, `GET`/`PATCH /directory-users/{id}`, and search, team, product and status filters on the list. A person signs in with a username or an email, whatever its case.
- A person has one role in each product (`PUT`/`DELETE /directory-users/{id}/roles/{client_id}`). A product declares its roles in its client cartridge (`roles:`), and one that does lets in only people given one of them: `/authorize` answers `access_denied` to the rest.
- The id_token carries `role`, and `email` and `name` with the `email` and `profile` scopes.
- `GET /sign-ins/{sid}` on pdp: a product asks, with its own client secret, who the person behind a session (`sid` of the id_token) is now; `404` once they are signed out, suspended or without a role in it. `DELETE` signs them out of the platform.
- `/token` reads `client_secret_basic` credentials form-encoded, as RFC 6749 §2.3.1 has them.
- The `kid` of pdp's signing key is the key's thumbprint; `oauth.signing_key_id` is gone.
- A session asked to be kept signed in has no idle limit.
- A sign-in link carries on to the page the person was going to (`return_to`).
- `GET /session` names the session (`sid`).
- `inventory/teams`: teams shared by every product, `/teams`.
- `admin user set` takes `--role <product>=<role>` and lets a suspended user back in.
- Migration `20261216100000_people_teams`.

- `GET /.well-known/oauth-protected-resource` (RFC 9728): the backplane's address and the issuer its tokens come from (`oauth.issuer`); a 401's `WWW-Authenticate` carries `resource_metadata` pointing at it.
- `cmd/admin`: `admin user set <username>` gives a user of the platform tenant the password read from standard input, creating the user when absent and making it active.
- `auth_oauth.Verifier` and `RequireToken`: check a token pdp issued against its public keys (`oauth.jwks_url`, fetched in the background) and the scope a request needs.
- `Dockerfile`: one image with every program of `cmd/`; the container's command picks the program (`/app/backplane` by default). Built with cgo for DuckDB, on `distroless/cc-debian13`.
- The `openbao` secret provider: secrets in an OpenBao KV version 2 engine, a secret a key under `<mount>/<path>/`, logged in by the pod's Kubernetes service account or with a token from a file; a token turned down as expired is had again once and the request repeated. Configured by `AURELION_OPENBAO_*` (`internal/platform/secretmanagers/README.md`). An application's secrets (`applications/<id>`) can now be kept where a cluster can write them.
- CI: every push is checked (`gofmt -s`, `go vet`); a push to `main` or a `v*` tag publishes the image to `ghcr.io/aurelion-solutions/backplane` for `linux/amd64` and `linux/arm64`, each built on a runner of its own architecture.
- `POST /api/v0/connector-tasks/install`: installs the agent on an application's machine — registers it anew as `agent.<code>` and sends the application's connector an `install` task with the registration and every agent package kept. `409` when no agent package is kept.
- Connector packages say the machine they are for: `format`, `arch` and `version`, read from the file's name (`packages.Describe`).
- A sweep's report lands in the estate: each device found is a `netdevice` known by the id it answered with (`snmpv3:<engine id>`), with the addresses it answered on.
- A network device a collect brings for the first time absorbs the device the same connector's sweep found at one of its addresses: the found id becomes its alias, its sightings and given site pass over, and the found one is gone. A later sweep finding it again lands on the walked device.
- `GET /api/v0/estate/discovered`: the VMs, hosts and network devices found that no application is made of, with the addresses each answers at.
- An application can be made of an estate object: `object_id` on `POST /api/v0/applications` links it, and the object's addresses become `config.hosts` unless the config names them. One application an object (`409`); an object not found is refused (`400`). Migration `20261207180000_application_object` adds `applications.object_id`.
#### A system's connection block, as its connector describes it

- Connector heartbeats carry `target`: each field a system the connector is
  sent to holds — `name`, `type` (`string`, `integer`, `boolean`, `list`),
  `secret`, `required`. Kept on the connector instance (`target` column,
  migration `20261207150000_connector_target`) and served in its JSON. A
  heartbeat with a malformed `target` is refused.
- `GET/PUT /api/v0/applications/{id}/target`: the connection block of a
  system, described by the connector its tags choose. Open fields go to
  `config`, secret ones to the secret manager; a secret left out is kept,
  `null` clears it. Unknown fields, wrong types and missing required fields
  are `400`; no connector heard from, or connectors of different kinds, `409`.

#### The estate — what connectors found, as objects and relations

- `internal/inventory/estate/` — the objects of the infrastructure (hosts, VMs, machines, containers, components, the groups they are filed under and the networks they are on) and the relations between them, landed from connectors' `collect` reports. An object two connectors report is one object; a machine cloned with another's machine-id is a machine of its own; a relation to an object no report has brought yet waits for it; a complete report forgets what its source no longer carries, and an object no source sees any more is marked `gone`. A machine's packages are kept apart from its attributes.
- A site is given to the lowest thing seen of a column and everything standing on it is there too: `PUT /api/v0/estate/sites`, `POST /api/v0/estate/sites/rename`.
- `GET /api/v0/estate/changes?since=<seconds>&limit=` / `?after=<next>` — the estate as a feed for a program that keeps a copy: each object once, as it is now, in the order it last changed.
- The feed tells, with each object, who gave it its site (`given`), when each source saw it (`seen_by`) and who brought each relation (`source`).
- `GET /api/v0/estate/sightings?since=<seconds>&limit=` / `?after=<next>` — who still sees what and when each last brought it: a scan that finds an object as it was changes nothing in the feed, and is told here.
- `GET /api/v0/estate/landings?task=<id>` — what became of a task's reports: how many objects and relations they carried, how many relations wait, the objects new to the estate, those that stand otherwise, those no longer carried, or why the reports could not be read.
- Pipeline action `inventory_normalize.estate` and the pipeline `inventory.normalize.estate` in the `popular` cartridge: every 30 seconds it reads the connector tasks that ended since the reading before and lands each collect once.
- Migration `20261206190000_estate`: tables `estate_objects`, `estate_relations`, `estate_aliases`, `estate_presence`, `estate_packages`, `estate_waiting`, `estate_landed`, `estate_reading`.

#### Agents' files messages — signed, with no task asking for them

- `internal/integrations/connectors/files/` — an agent's `files` message, published to `au.ingest` under the routing key `connector_files`, is taken only when signed with the key its sender is registered with; its age is not checked. It lands in the lake whole and is then kept in `connector_files`, one row a message, the body untouched. `GET /api/v0/connector-files?after=<seq>&limit=` lists what was kept after a message, oldest first — for a program that remembers where it stopped.
- `ingest_mq`: `Config.Signed` names the dataset types that travel signed, each with the `Opener` that checks its messages. For such a type the `source` header is not believed and an unsigned record is dropped.
- Pipeline action `connectors.keep_files` and the pipeline of that name in the `popular` cartridge: on `inventory.ingest.batch_received` for `connector_files` it reads the batch from the lake, checks every message again and keeps the new ones. Idempotent.
- `wire.TypeFiles`.
- Migration `20261206180000_connector_files`: table `connector_files`.

#### Connector tasks for readers that keep their place

- A task remembers what it was sent for: `target_name` on `POST /api/v0/connector-tasks` and in every task answer — for a task sent for an application, the application's code. The name is kept with the task and is not sent to the connector. `?target_name=` lists the tasks of one.
- `GET /api/v0/connector-tasks?ended_since=<RFC 3339 time>` lists the tasks that ended at that moment or later, in the order they ended — for a program that reads the answers as they come and remembers where it stopped. A time that does not parse is `400`.
- Migration `20261206170000_connector_task_target`: column `connector_tasks.target_name`, index on `(finished_at, id)`.

#### Signed connector protocol — envelope, registration string, sealed targets

- `internal/integrations/connectors/wire/` — the signed connector protocol, version 2, on the backplane's side: `Sign` / `Read` for the envelope every message travels in (Ed25519 over RFC 8785 canonical JSON; another version, a wrong sender or receiver, a time more than five minutes off, or a bad signature is `ErrUntrusted`), `NewRegistration` / `ParseRegistration` for the string an admin hands to a connector (`au_v1:<name>:<secret>:<key>`; the backplane keeps only the public keys derived from the secret), and `SealTarget`, which seals a task's address and credentials for the one connector they go to. Pure package: no broker, no database. Checked against the vectors the Atlas connectors are checked against, so a connector built for that protocol reads a task this package signs. The registry and the task transport use it (below).
- `POST /api/v0/connector-instances` registers a connector by name and answers its registration string, once; `DELETE /api/v0/connector-instances/:instance_id` removes a registration. `GET` answers gain `kind`, `software` and `operations`.
- `internal/integrations/connectors/tasks/` — the backplane sends signed tasks to connectors and keeps what they answer. `POST /api/v0/connector-tasks` signs a task, seals its input for the one connector and puts it on that connector's queue (declared by the backplane too, so a task sent before the connector's first start waits for it); it answers `202` with the task. A new consumer reads the results exchange: "taken" stamps which instance has the task, and every result is stored as it came in `connector_task_results` — one row per result message, `report` untouched. `GET /api/v0/connector-tasks` and `GET /api/v0/connector-tasks/:task_id` read tasks and their results. An answer is acted on only when it is signed with the registered key of the connector the task was sent to; its age is not checked, so results that waited while the backplane was down are still stored. The first ending of a task stands: what a second run of a redelivered task answers is stored and does not change the task. A task's input is not stored.
- `wire`: bodies of `task`, `taken` and `result` messages, the result statuses, and `ReadLate` — `Read` without the clock check.
- Settings `connector_tasks_exchange` (default `au.connectors.tasks`, direct), `connector_results_exchange` (default `au.connectors.results`, topic) and `connector_results_queue` (default `au.connectors.backplane.results`).
- Migration `20261206130000_connector_tasks`: tables `connector_tasks` and `connector_task_results`.
- Settings section `connectors` with `signing_key_b64`, the 32-byte seed of the backplane's Ed25519 signing key. Without it the key is ephemeral and registration strings do not survive a restart.
- New dependency: `github.com/gowebpki/jcs` (RFC 8785 canonicalisation).

#### Connector packages — the files connectors ask for

- `internal/integrations/connectors/packages/` — the backplane keeps the files connectors install on the machines they reach (an agent's installers, a scanner) and hands one to the connector that asks. `POST /api/v0/connector-packages` takes a multipart upload (part `file`, at most 64 MiB) and keeps it under the SHA-256 of its content; `GET /api/v0/connector-packages` lists what is kept, without content; `DELETE /api/v0/connector-packages/:sha256` removes one. A connector's signed `fetch`, read off the results exchange, is answered with the content in signed `package` parts of one mebibyte, sent to the instance that asked; a package that is not kept is answered with one message of no parts. A fetch is answered only when signed with the registered key of the connector it is from and sent within five minutes.
- `wire`: bodies of `fetch` and `package` messages, and `TypeOf`.
- Setting `connector_packages_exchange` (default `au.connectors.packages`, direct).
- Migration `20261206140000_connector_packages`: table `connector_packages`.

#### Connectors that run on every machine

- A connector may say in its heartbeat that every running instance of it takes each task and answers for itself (`everyInstance`), and which instance sent the heartbeat (`instance`) — an agent on every node of a cluster, each seeing its own node. The registry remembers the instances seen within the last two minutes (`connector_seen_instances`); `GET /api/v0/connector-instances` answers gain `every_instance`.
- A task for such a connector is published without declaring a shared queue — each instance keeps its own — and waits for every instance alive when it was sent. Each instance's run is kept in `connector_task_runs` and listed as `runs` by `GET /api/v0/connector-tasks/:task_id`; task answers gain `every_instance`, results gain `instance`. The task ends `ok` when every run is ok, and with the new status `incomplete` — naming who did not answer and who did not end ok — when an instance had not taken it by `expires_at` or did not end ok. A task left half-answered is ended when it is next read.
- `wire`: `Heartbeat.Instance`, `Heartbeat.EveryInstance`, `Result.Instance`.
- Migration `20261206150000_connector_every_instance`: tables `connector_seen_instances` and `connector_task_runs`; columns `connector_instances.every_instance`, `connector_tasks.every_instance`, `connector_task_results.instance`.

#### Applications are what connectors are sent to, and walks on a schedule

- A task goes where tags say: `POST /api/v0/connector-tasks` takes `application` (an id or a code) or `tags` in place of `connector`. It goes to the first connector, by name, that carries every tag, announces the operation and is online (`connectors.Choose`); when none fits, `409` says why — no tags, nobody carries them, nobody that does announces the operation, or those are silent. A task for an application carries the application's whole input — its `config` with its secrets laid over it — and its code as `target_name`; fields given in `target` only add to it, so a caller cannot send the application's credentials elsewhere. An application out of service is sent nothing. A connector named by name — an agent — is reached as before.
- An application keeps the secret half of what a connector is sent: `secrets` on `POST /api/v0/applications` and `PATCH /api/v0/applications/:id`, kept by the secret manager under `applications/<id>` and never answered back; `has_secrets` says there are some; `{}` forgets them, and so does deleting the application.
- Pipeline action `connectors.send` (`internal/integrations/connectors/actions/send/`): one task for each application named, or for every application in service carrying all the tags named, under the pipeline run's id as the correlation id. With a `schedule` trigger it is a walk that comes round by itself. Registered in `cmd/backplane` and `cmd/worker`; the worker now declares the connector tasks exchange and signs tasks with `connectors.signing_key_b64`.
- `wire.CenterKey` — the backplane's signing key from the base64 of its seed.
- Migration `20261207100000_applications_for_connectors`: columns `applications.has_secrets` and `inventory_discover_runs.application_id`.

### Changed

- **Breaking — nothing is configured by environment variables but the way to the secret store.** What they said is
  in the settings:
  - `AURELION_PDP_HTTP_ADDR`, `AURELION_INFERENCE_GATEWAY_HTTP_ADDR` → `http.pdp_addr`, `http.inference_gateway_addr`,
    and `http.backplane_addr` beside them. Without the section: `:8100`, `:8090`, `:8000`.
  - `AURELION_CARTRIDGES_ROOT` → `cartridges.root`; `AURELION_OAUTH_ISSUER` → `oauth.issuer`;
    `AURELION_MAIL_PROVIDER` → `mail.provider`.
  - `AURELION_WORKER_SLOTS`, `AURELION_WORKER_TAGS` → `workers.<name>`, the worker started as `worker <name>`.
  - `AURELION_PDP_INSTANCE_ID`, `AURELION_INGESTER_INSTANCE_ID` are gone: a process goes by its host and process id.
- The default issuer is Glyph at `http://localhost:4110`; the local example listens on `:4010` and `:4020`.
- **Breaking — a product sees only its own workflows.** `GET /workflows/{name}`, `POST /workflows/{name}/runs`, `GET /workflow-runs/{id}`, its `/cancel` and `/again`, and `POST /workflow-steps/{id}/decision` answer `404` to a product the workflow or run is not shown to; `?product=` of `GET /workflows`, `/workflow-runs` and `/workflow-steps` is always the asking product's own. The platform's own clients — `studio`, `cli`, `break-glass` — see every one.
- **Breaking — Glyph's OAuth client is `glyph`**, like every product's by the product's name alone; its secret is `glyph_client_secret`. Migration `20261222110000_glyph_client` moves the client, the roles people hold in it and what it owns to the new name.
- **Breaking — a cartridge's place says what it is.** Under the cartridges root stand `shared/` (for every customer) and `clients/<customer>/` (for one), each with the shelves `platform`, `products`, `apps`, `checks` and `frameworks`. An id is the place joined by dots: `checks.identity`, `products.lens`, `acme.checks.identity`. `GET /cartridges` tells `customer`, `kind` and `name` too. A folder off the shelves is an error.
- **Breaking** — an OAuth client is `client.yaml` of a cartridge, or `<name>.client.yaml`; an application is a cartridge of its own: `GET /cartridges/:id/app` and `POST /cartridges/:id/app/descriptor` replace `/cartridges/:id/apps/:app_id…`. A customer's cartridge of an application stands in for the shared one.
- Rules are named after their cartridge: `identity.access_risk.orphaned_access`, `credentials.…`, `consents.…`, `workloads.…`, `data_quality.…`. `workload_unowned` is among `workloads`.
- The policies of a cartridge that is gone leave the catalogue; they used to stay active.
- A workflow belongs to the product whose cartridge it came in, a customer's cartridge of that product included.
- Client import writes `clients/<customer>/apps/<client>/client.yaml`; its report says `customer` in place of `bundle`.
- **Breaking — cartridges carry workflows.** Files move from `<cartridge>/pipelines/` to `<cartridge>/workflows/` and begin with `workflow:`; steps lead on by `next` in place of `requires`. `GET /cartridges/:id/pipelines` is `GET /cartridges/:id/workflows`, and `pipeline_count` of a cartridge is `workflow_count`.
- **Breaking — setting `rabbitmq.matcher_queue` is `rabbitmq.workflows_queue`** (default `au.workflows`). The queue `au.orchestrator.matcher` is not read any more: delete it on the broker.
- `AURELION_WORKER_TAGS` are the worker's labels: a step with `worker: <label>` goes only to a worker that has it.
- A suspended person gets no session whichever way they sign in: a sign-in link and a passkey no longer let them in.
- Another email, another password and being suspended end every session the person has.
- `auth_oauth`: a redirect URI registered on a loopback address (`http://127.0.0.1/...`, `http://[::1]/...`) matches with any port, everything else unchanged (RFC 8252 §7.3), so a program on the person's machine can sign in through the browser.
- **Breaking — `/api/v0` needs a token.** Every call carries a bearer token from pdp: `backplane:read` for GET and HEAD, `backplane:write` for the rest. Without one the answer is 401, without the scope 403. `/healthz` and `/.well-known/pipeline-schema.json` stay open. New setting `oauth.jwks_url` (default `http://localhost:8100/jwks.json`).
- `cmd/pdp`: the package doc, start banner and README describe what pdp serves — AuthZen with cedar, sign-in, the OAuth server — and the keys it takes from the settings.
- **Breaking — no default secret store.** Every binary refuses to start without `AURELION_SECRET_PROVIDER`, and the `file` provider without `AURELION_SECRETS_FILE`; nothing falls back to `file` and `.secrets.json`. The binaries open the store through `secretmanagers.FromEnv`.
- `cmd/ingester`: a consumer error that arrives while draining is returned, not dropped.
- **Breaking — a connector's tags are the admin's.** They say what the connector may be sent, so they are given with its registration (`tags` on `POST /api/v0/connector-instances`; registering again without them keeps them) and changed with `PATCH /api/v0/connector-instances/:instance_id` `{"tags": [...]}`, which keeps the registration. The tags a heartbeat carries are not read. Tags are trimmed and kept once, at most 32 of 64 characters each.
- **Breaking — an application without `required_connector_tags` matches no connector.** `GET /api/v0/applications/:id/matching-connector-instances` answers `[]` for it, and none of its tasks is sent. `required_connector_tags` are trimmed and kept once. An invalid application is `400`, a failure to keep it `500`.
- **Breaking — a discover run names an application.** `POST /api/v0/discover/runs` takes `application_id` in place of `connector_instance_id`; the run's task goes to the connector the application's tags choose, with the application's input, and `connector_instance_id` records that connector. Runs and their events carry `application_id`.
- **Breaking — connectors no longer register themselves.** `internal/integrations/connectors` acts only on a heartbeat that comes from a name a person registered, is signed with the key derived from that registration, and announces exactly the registered keys; anything else is logged and dropped. Registering a name again cuts the old registration off. A silent connector stays registered and merely goes offline: rows are no longer deleted after 24 hours.
- **Breaking — heartbeat topology.** Settings `connector_registration_exchange` / `connector_registration_queue` are now `connector_heartbeats_exchange` (default `au.connectors.heartbeats`, routing key = the connector's name) and `connector_heartbeats_queue` (default `au.connectors.backplane.heartbeats`).
- **Breaking — the backplane's connector queues are its own.** The default of `connector_heartbeats_queue` is `au.connectors.backplane.heartbeats`. The `au.connectors.dashboard.*` names are the ones the Atlas dashboard reads on the same broker; sharing a queue gave each of the two only part of the messages.
- `inventory_discover` sends its "go discover" command as a signed task, in the run's story (`correlation_id`); `dataset_type` travels in the task's input.
- `connectors/tasks`: `bun.List` in place of the deprecated `bun.In`.
- **Breaking — a discover run ends by its task's result.** `inventory_discover` no longer listens for `connector.discover.started|completed|failed` events (queue `aurelion.discover.connector_events`): `taken` makes the run `running`, a result `ok` — `completed`, any other result — `failed` with the connector's status and message. A run that has ended is not rewritten and its event is not emitted twice. The run no longer expects records on `au.ingest`; the connector's raw report stays with the task.
- `inventory_discover` times out silent runs: a sweep every minute marks `timed_out` a run not taken within 6 minutes of its start and a taken run not answered within an hour, and emits `inventory.discover.run_timed_out`. An answer that arrives later still moves the run to what it says.
- `connectors/tasks`: `Service.Watch` names a watcher told of every answered task; a watcher's error sends the answer back to the queue.
- `last_seen_at` of a connector instance is `null` until its first accepted heartbeat.
- Migration `20261206120000_connector_registration`: adds `signing_key`, `sealing_key`, `kind`, `software`, `operations` to `connector_instances`, makes `last_seen_at` nullable, and **deletes the existing rows** — they registered themselves without keys.

### Removed

- **Breaking — the pipeline orchestrator**: `internal/core/orchestrator`, `internal/core/pipelines`, `internal/inventory/pipelines`, the routes `/pipelines`, `/pipelines/runs`, `/actions` and `/workers`, `/.well-known/pipeline-schema.json`, the events `pipeline.run.*` and `pipeline.step.*`, and the tables `pipelines`, `pipeline_runs`, `step_runs`, `pipeline_event_waiters` and `worker_slots`. Workflows take its place; its runs are not carried over.
- **Breaking — the unsigned command transport.** `connectors.RPCClient`, `InvokeRequest` / `InvokeResult`, `ErrRPCStatus`, `LakeReader`, the generic `core/rabbitmq.RPCClient`, and the settings `connector_commands_exchange` / `connector_responses_exchange`. Nothing in the backplane called it; a connector is reached through `connectors/tasks`.
- The unsigned `connector.registered` / `connector.heartbeat` messages, `RegistrationMessage`, `Service.RegisterFromMessage`, `Service.CleanupStale` and `RunRegistrationConsumer`. Connectors built from `aurelion-connector-templates` no longer come online until they speak the signed protocol.

### Fixed

- Landing a container's report no longer fails on the query for its image's packages (`operator does not exist: jsonb ?? unknown`).

## [0.9.0] — 2026-06-12

### Added

#### Passkeys — WebAuthn passwordless, phishing-resistant sign-in (Glyph)

- `internal/engines/auth_passkey/` — new engine wrapping `github.com/go-webauthn/webauthn` behind narrow ports (the rest of the system never imports the library). Two begin/finish ceremonies: **registration** (the signed-in user adds an authenticator) and **usernameless discoverable login** (pick a resident credential, no username typed). Resident keys are required at registration so login can be usernameless; sign counts are tracked for clone detection. The between-steps `SessionData` (challenge) is not stored in a table — `Begin*` returns an opaque **HMAC-signed `state`** the transport round-trips through a short-lived cookie (mirroring the MFA pending token). Attestation is accepted as-is (no MDS / AAGUID allow-listing — a separate authenticator-policy concern). Every verification failure collapses to one error (no oracle).
- `internal/inventory/passkeys/` — new state slice (migration `20260610120000_passkeys`): one row per credential, the full go-webauthn record as `jsonb` plus the raw `credential_id` (unique-indexed) so a discoverable assertion resolves its owner. No secret material — a passkey is a public key. `inventory/directory_users` gains `GetByID` (resolve the owner of an asserted credential).
- `cmd/pdp/transport/login` — the passkey **login** ceremony (`POST /login/passkey/begin|finish`), minting the SSO session like the other first factors (recorded as the `passkey` method). `cmd/pdp/transport/passkey` — self-service **register + manage** (`GET /passkeys`, `POST /passkeys/register/begin|finish`, `DELETE /passkeys/:id`), session-authenticated. The relying party is the public IdP origin (RPID = the issuer's host, origin = the issuer) — the same invariant as the OIDC surface.
- Glyph: a **Passkeys** card on the Security page (add — the browser prompts the platform authenticator / security key — list, remove) and a **"Sign in with a passkey"** button on the login page; the browser ceremony uses `@github/webauthn-json`, the BFF proxies pdp and re-emits the ceremony-state / session cookies. Proven live end to end with a Chrome virtual authenticator: registered a resident credential through the UI, then signed in usernameless to the console (sign count advanced 1 → 2, `last_used_at` stamped, logged as `passkey`).

#### Set / change password — a passwordless user adds one (Glyph)

- `internal/engines/auth_password/` — gains `SetPassword` and `HasPassword`. `SetPassword` sets a password for a passwordless / `invited` user with **no current password** (the case the Keycloak import + magic-link create), or **requires and verifies the current one** for a change — a hijacked session alone must not silently overwrite a known credential. A weak password (`< 8`) is rejected; a suspended account cannot self-serve. The write goes through a new `CredentialSetter` port that **stores the bcrypt hash and activates the account in one step**, so an `invited` user who sets a password becomes `active` and can then sign in with it. The lazy-migration `Rehasher` port is unchanged (it must not touch status).
- `internal/inventory/directory_users/` — gains `SetCredential` (password hash + `status = active` in one update), distinct from `UpdatePasswordHash` (migration rehash, status untouched).
- `cmd/pdp/transport/login` — `GET /account/security` (`{has_password}`, so the UI shows "set" vs "change") and `POST /account/password`, both authenticated by the session cookie; the body never names a user (the session identifies the account). Glyph: a **Password** card on the Security page — "Set a password" for a passwordless user (no current-password field), "Change password" once one exists. Proven live end to end: an `invited` user signed in via magic-link, set a password in the UI (`invited` → `active`, hash → bcrypt), then signed in with username + password.

#### Transactional email backend — `platform/mail` factory

- `internal/platform/mail/` — a new pluggable-backend factory in the shape of `platform/siem` / `platform/storage` / `platform/secretmanagers`: a `Sender` contract, a name → constructor `Factory`, and one file per backend. `Message` carries `From` / `To` / `Subject` / `Text` / `HTML` (both bodies → `multipart/alternative`); `message.go` builds the RFC 5322 / MIME wire form (quoted-printable bodies, MIME-word-encoded non-ASCII subjects) deterministically.
- Backends: **`file`** — the dev outbox, writes each message as a self-contained RFC 5322 `.eml` file into a local directory (`../.mail`, i.e. `<monorepo>/.mail`) so a developer opens it in a mail client or greps it for the magic link / OTP. Bodies are rendered **8bit** (not quoted-printable), so a long link in the dev `.eml` isn't `=`-escaped or soft-wrapped and copies/pastes intact; the **`smtp`** path keeps quoted-printable for 7-bit-safe wire transport. **`smtp`** — the vendor-neutral real transport via the standard library (PLAIN auth over STARTTLS when credentialled, unauthenticated relay otherwise). **`resend` / `postmark` / `ses` / `sendgrid` / `mailgun`** are registered stubs (`ErrNotImplemented`) until a real client needs one. The delivery adapter holds a `mail.Sender` and never learns the provider.
- A new `Mail` bootstrap section (`core/config`) selects the backend the **same way as `LLM`**: a set of named `profiles` plus the active `provider`, so an operator defines several mail setups (a `dev-file`, an `smtp-relay`, a `resend-prod`, …) and flips between them by name — or via the `AURELION_MAIL_PROVIDER` env override — with no code change. Each profile names a `backend` (the platform/mail implementation) and carries its own `from_name` / `from_email` / `outbox_dir` / `smtp` / `api_key`; `Mail.Active()` resolves the chosen one. The factory takes the active profile's `Config` at `Get(backend, cfg)` time (mirrors `llm.Factory.Get`). **Magic-link delivery is wired to it** — the passwordless sign-in link now renders into a transactional email through `pdp`'s active profile instead of a dev log line (default profile `dev-file` → an `.eml` file in `../.mail`).

#### Passwordless email login (magic link) — and the way `invited` users get in (Glyph)

- `internal/engines/auth_magiclink/` — new engine: the alternate first factor. `Start` looks a user up by email, mints a single-use token, and hands a sign-in link to a `Delivery` port; `Verify` consumes the token (single-use, ~15m) and returns the subject for the session ceremony. **No enumeration** — `Start` always succeeds whether or not the email exists, sending a link only when it does. Reads users / tokens through narrow ports (no inventory / bun). **This is how an `invited` user — e.g. one imported from Keycloak without a credential — first signs in** (proven live: a passwordless-imported user logged in via the link).
- Delivery goes through the `platform/mail` backend (config-selected): the dev `file` provider writes the rendered email — plain + HTML, with the sign-in link — as an `.eml` file in the local outbox directory (`../.mail`), while `smtp` / a hosted provider actually mails it. The composition root holds a `mail.Sender` behind the engine's `Delivery` port; the sender name is the mail profile's `from_name`. `internal/inventory/login_tokens/` — new state slice (hashed token, single-use via `DELETE … RETURNING`, ~15m TTL; migration `20260609100000_login_tokens`). `inventory/directory_users` gains `GetByEmail`.
- `cmd/pdp/transport/login` — `POST /login/magic-link/start` (always 200) and `POST /login/magic-link/verify` (→ session, logged as the `magic_link` method). Glyph: an "Email me a sign-in link" option on the login page + a `/login/magic` landing that verifies the token and continues to the console / an interrupted `return_to`. Proven live end to end in a browser (request link → open it → signed in), plus single-use replay → 401 and no-enumeration for unknown addresses.

#### Lazy credential migration — Keycloak passwords, no reset (Glyph)

- `internal/engines/auth_password/` — first-factor verification is now **multi-format**: bcrypt (native) and **Keycloak PBKDF2** (`pbkdf2-<algo>$iter$salt$value`, algo `sha256`/`sha512`/`sha1`). When a PBKDF2 hash verifies, the engine **lazily re-hashes the password to bcrypt** through a new `Rehasher` port (best-effort — a failure never fails login), so the legacy format upgrades away on first sign-in. The PBKDF2 derived-key length is taken from the stored value, so Keycloak's key-size choice never has to be guessed.
- `internal/engines/importer/providers/keycloak/` — the realm import now **migrates password credentials**: a Keycloak user's `password` credential (`secretData` value+salt, `credentialData` iterations+algorithm) is re-encoded into Glyph's portable PBKDF2 hash string, and the user lands **`active`** (signs in immediately with their existing Keycloak password) instead of `invited`. No password is reset; the secret never leaves the hash. Users without a migratable credential still land `invited`.
- `internal/inventory/directory_users/` — gains `UpdatePasswordHash` (the rehash write path). Proven live end to end — a user imported with a PBKDF2 credential signed in with their Keycloak password (HTTP 200), and the stored hash flipped from `pbkdf2-sha256…` to `$2a$…` (bcrypt) on that first login.

#### Product import — the migration wedge, provider-based (Glyph)

- `internal/engines/importer/` — new migration-tooling engine: ingests another product's identity export into Glyph. **Provider-based** — one provider per real source product (`providers/keycloak/` today) decodes that product's export into the neutral `Payload` (an IR); the engine lands it (users → directory, clients → config-as-code) knowing no source product. Adding a product is a new provider, not a new engine; providers are wired at the composition root, so the engine never imports them. Acquisition (an export file the operator uploads, or — for a product with no export — a separate browser-automation scraper) is decoupled from ingestion. `POST /api/v0/import/{provider}` takes the raw export and returns an `ImportReport` (`provider`, `group`, `users_imported`/`_skipped`, `clients_imported`/`_skipped`, `groups_found`, `bundle`). Writes the directory through a narrow `DirectorySink` port and clients/secrets through `CartridgeWriter` / `SecretWriter` ports (no inventory / bun import).
- `internal/engines/importer/providers/keycloak/` — the Keycloak provider: decodes a `realm-export.json` into the `Payload` (username, email, first+last → display name, `enabled`, migrated PBKDF2 credential; clients with their flow flags mapped to grants; realm → group). Reached at `POST /api/v0/import/keycloak`.
- **Client import is config-as-code.** Each Keycloak client with a Glyph-supported grant (`standardFlowEnabled` → `authorization_code`, `serviceAccountsEnabled` → `client_credentials`; implicit / direct-grant-only clients are skipped) is generated as a cartridge `clients/*.yaml` under a `keycloak-<realm>` bundle; a confidential client's secret is written to the **secret manager** (referenced by `secret_ref`, **never in git**). The `oauth_clients` sync then mirrors them to PG. Proven live end to end — a confidential `acme-backend` imported, synced, and issued a `client_credentials` token with its **original Keycloak secret**; the operator reviews + commits the generated bundle.
- **Groups are counted, not imported** — no auth-group model yet (they would be data without an authorisation consumer until product-rbac). Glyph **Import** screen (Developer nav): upload, see the report (users + clients imported/skipped) with a "review + commit `cartridges/<bundle>`" prompt.

#### Product identity stays out of the platform (Glyph)

- The platform has **no branding concept** — the kernel knows nothing about product names, initials, or accents. Each Aurelion product owns its brand in its own frontend (like Journey / Lens / Pulse). Glyph's name + initial are a static constant in `src/lib/branding.tsx` (a partner OEMing the kit forks it), and the accent is the hand-tuned default in `globals.css`, where every accent surface — nav pill, buttons, tabs, focus ring, combobox, flash, scrollbar, brand tile, aurora — reads from one `--accent` via `color-mix(in srgb, var(--accent) …)`.
- Where the backend must mint an **identity-bearing artifact server-side** — the TOTP `otpauth` issuer, the passkey relying-party name, the magic-link email sender — it uses `config.OAuth.DisplayName`: the deploying operator's identity (a partner running a rebranded IdP sets their own), so it is deployment config, not platform knowledge. Defaults to the reference product for local dev.

#### OAuth clients as config-as-code — cartridge sync (Glyph)

- `internal/core/oauth_clients/` — new cartridge → PG sync loop, the sibling of `core/policies` / `core/pipelines`: a bundle's `clients/*.yaml` declarations are mirrored into the `oauth_clients` table so the `auth_oauth` engine (which reads PG) can authenticate them, and deactivated when they leave git. Removal is detected by sweeping **all** active cartridge-managed clients against what bundles currently declare — so a client deactivates whether it is dropped from a bundle or its **whole bundle is deleted** (a vanished bundle owns nothing, so its clients can't authenticate). Runs in `backplane` under a `pg_try_advisory_lock` (cluster-wide singleton). **client_id is globally unique, so a client_id declared by two cartridges is fail-closed** — not synced, and any previously-managed row deactivated (mirrors the ADR-011 tunable-config conflict discipline). Public (PKCE) and **confidential** clients are both supported: a confidential client names a `secret_ref` resolved through the secret manager (via a narrow `SecretResolver` port — the core package never imports `platform/secretmanagers`), hashed to `secret_hash`; **the secret itself never lives in git.** A missing / unresolvable `secret_ref` is fail-closed — the client is skipped, not registered without a credential.
- `internal/core/cartridges/` — `Provider.Clients(ref)` reads `clients/*.yaml` (one client per file) into `client_id → ClientManifest`; duplicate / missing-id files fail with `ErrInvalidClient`.
- `internal/inventory/oauth_clients/` — gains `cartridge_ref` / `is_active` / `removed_at` columns (migration `20260608140000_oauth_clients_cartridge`) and `Upsert` / `ListActiveByCartridge` / `MarkRemoved`. `GetByClientID` and `List` now filter `is_active` — a deactivated client cannot authenticate. The read view carries `source` (`cartridge:<ref>` or `manual`). The sync **adopts** an existing seed row by natural key, so the seeded clients become cartridge-managed without a duplicate (and the recomputed hash matches, so `client_credentials` keeps working).
- `cartridges/glyph/clients/{glyph-spa,glyph-demo}.yaml` — the demo public SPA and the demo confidential `client_credentials` client, both declared as config-as-code (a new `glyph` bundle); the confidential one's secret lives in `.secrets.json` (`glyph_demo_client_secret`, added to `.secrets.example.json`). The Clients admin screen shows each client's source as a badge — the quickstart's "clients are registered in a cartridge" is now true and visible. Registration stays git-only; there is still no create-client form (IaC/CaC).

#### TOTP second factor — engine + two-step login (Glyph)

- `internal/engines/auth_mfa/` — new L2 engine: TOTP enrolment, confirmation, and login-time verification (RFC 6238, via `pquerna/otp`). Sole authority on a factor's lifecycle (`pending` → `active`) and the only place a TOTP secret is sealed / opened. `BeginEnroll` mints a secret + otpauth URL and stores it sealed as pending; `ConfirmEnroll` activates it once a code proves possession; `Verify` checks a login code; `HasActive` is the login gate. Issues / verifies a stateless HMAC-signed **pending token** that carries the "password done, awaiting second factor" state between the two login steps. Registers the `mfa` tunable section (`required` knob, ADR-011). Reads / writes through a narrow `FactorStore` port (no inventory / bun import).
- `internal/inventory/mfa_factors/` — new state slice (model + repository, no routes). The TOTP shared secret is stored **AES-256-GCM sealed, never plaintext, never hashed** — a code is verified by recomputing it, so the secret must be recoverable; it is the one auth secret that is encrypted rather than hashed. Unique `(tenant, subject, type)`; re-enrol resets to pending. Migration `20260608130000_mfa_factors` (no seed).
- `internal/core/crypto/` — platform symmetric envelope (AES-256-GCM, random nonce per message, base64) for secrets that must be recoverable at rest. Key from the secret manager (new `mfa` config section, `encryption_key_b64`), or an ephemeral dev key. Passwords stay one-way (bcrypt) — they do not belong here.
- **Two-step login.** `cmd/pdp/transport/login` — after a correct password, if the subject has an active factor the session is deferred: `POST /login` returns `{mfa_required:true}` + a short-lived `aurelion_mfa_pending` cookie (no session yet), and `POST /login/mfa` verifies the code and mints the session. A wrong code after a correct password is recorded in the sign-in log (method `totp`) — the signal that log exists to catch. Password-only login is unchanged when no factor is enrolled.
- **Self-service MFA.** `cmd/pdp/transport/mfa` — `POST /mfa/totp/enroll` (secret + otpauth URL for a QR), `POST /mfa/totp/confirm`, `GET /mfa` (status), `DELETE /mfa/totp` (disable). Every route acts for the caller's own SSO session.
- **MFA in the browser (Glyph UI).** The login page gains a TOTP step (Mantine `PinInput`) shown only when the account has an active factor; a new **Security** screen (`/security`, under an Account nav section) enrols with a QR code (`qrcode.react` over the otpauth URL) + manual key, confirms a code, and disables. BFF routes (`/api/auth/login/mfa`, `/api/auth/mfa[/enroll|/confirm|/disable]`) proxy pdp with the session cookie. Proven live in a browser end to end: enrol (QR → code → "On") → sign out → sign in (password → code → console) → disable.

#### OIDC browser flow — Glyph fronts the IdP, issuer = Glyph (Glyph)

- The `authorization_code` keystone now runs **end to end in a browser**, with the prod-correct topology: **Glyph (:3004) is the IdP's public face and pdp (:8100) becomes an internal kernel** (signing + ceremony), never reached directly by a browser or a relying party. Glyph's BFF fronts the whole OIDC surface — `GET /authorize` (front channel: owns the session check so the login bounce carries a Glyph `return_to`, then forwards to pdp with the cookie to mint the code), `POST /token`, `GET /jwks.json`, and `/.well-known/openid-configuration` — plus the login ceremony (`POST /api/auth/login|logout`, `GET /api/auth/session`) which re-emits pdp's session cookie on Glyph's own origin. The browser only ever talks to Glyph; no cross-origin, no dev cookie-sharing hack.
- **Issuer is now the IdP's public origin** (`http://localhost:3004`), not pdp's bind address — every `iss` claim and every discovered endpoint points at Glyph. (`internal/core/config/oauth.go`.)
- Glyph's login page is wired to the real ceremony (replacing the U1 mock): username + password → cookie → resumes an interrupted `/authorize` via `return_to`, or lands on the console. A built-in OIDC demo (`/api/oidc/demo-start` → PKCE + `/authorize`, `/callback` exchanges server-side and shows the decoded `id_token`) lets an operator run the full round trip from the Developer / Quickstart screen (live discovery + sample client + copy-paste config). Client registration stays config-as-code (cartridges), never a console form. Proven live in a browser (login → `/authorize` → code → `/callback` → `id_token` with `iss=http://localhost:3004`, matching `nonce`, `preferred_username`).

#### OAuth 2.1 authorization_code + PKCE + OIDC id_token — the IdP keystone (Glyph)

- `internal/engines/auth_oauth/` — the `authorization_code` grant, making Glyph a real OpenID Connect provider: a human with an SSO session authorizes a third-party client and the client receives a signed `id_token`. `Authorize` validates the client, exact-matches the `redirect_uri` against the registered set (no prefix/wildcard — OAuth 2.1 §1.5), requires PKCE (`S256` only; `plain` is forbidden), and mints a single-use code bound to the subject, client, redirect_uri, PKCE challenge, scope, and OIDC nonce. `ExchangeCode` consumes the code, verifies the PKCE `code_verifier` and the client secret (confidential clients) or PKCE alone (public clients), then mints an access token (subject = the human's directory-user id) plus, when `openid` is granted, a signed `id_token` (`iss`, `sub`, `aud` = client, `exp`, `iat`, `auth_time`, `nonce`, `preferred_username`). Every binding failure collapses to `invalid_grant`.
- `internal/inventory/authorization_codes/` — new short-lived state slice (model + repository, no routes). `code_hash` is the SHA-256 hex of the opaque code — **the raw code lives only in the redirect, never stored.** `Consume` is a `DELETE ... RETURNING`, so single-use is atomic: a replay deletes zero rows and gets `invalid_grant`. ~60s TTL. Migration `20260608110000_authorization_codes` (no seed); `20260608120000_oauth_code_client` seeds a public PKCE demo client `glyph-spa`.
- `cmd/pdp/transport/oauth/` — front-channel `GET /authorize` (resolves the SSO-session cookie via a narrow `SessionResolver`; bounces an unauthenticated browser to the login UI with `?return_to=`, redirects an authorized one back to the client with `code` + `state`; an unknown client or unregistered `redirect_uri` is a fatal 400, never a redirect, while other errors are RFC 6749 §4.1.2.1 error redirects). The token endpoint gains the `authorization_code` branch. Discovery now advertises `authorization_endpoint`, `response_types_supported: [code]`, `code_challenge_methods_supported: [S256]`, and the `authorization_code` grant.
- Bootstrap config gains `auth_code_ttl_seconds` (default 60) and `login_url` (default Glyph's dev login). The signing key, issuer, and access-token TTL are unchanged.

#### Sign-in log — authentication attempt audit (Glyph)

- `internal/inventory/sign_in_attempts/` — new audit slice (model + repository + admin read route). One row per login attempt, **success or failure, including failures against unknown usernames** (seeing those is the point of a sign-in log). No credential material stored. Migration `20260608100000_sign_in_attempts` (no seed). `GET /sign-in-attempts` on backplane, newest first.
- `cmd/pdp/transport/login/` — the login ceremony records every attempt through a narrow `SignInRecorder` port (best-effort: a recording failure never affects the login; captures the submitted username, outcome, IP, and user-agent). This is a direct audit write at the source — there is no general event store to project from yet (that is the audit-stream capability; this slice becomes one of its projections when it lands).
- A real sign-in log replaces the previous "demo data" placeholder; failed attempts are visible to operators (the data a brute-force / spray investigation needs).

#### Auth admin read surfaces + session revoke (Glyph)

- Management-plane read APIs on `backplane` (`/api/v0`), the data behind the Glyph admin console: `GET /oauth-clients`, `GET /directory-users`, `GET /sessions` (active only). Each returns a **secret-stripping view** — `secret_hash`, `password_hash`, and `token_hash` never leave the process, even hashed (covered by tests). Tenant-scoped to the dev tenant until per-tenant resolution lands. The three inventory slices (`oauth_clients`, `directory_users`, `sessions`) gain a tenant-scoped `List` and a `routes.go`.
- `POST /sessions/:id/revoke` — kills a session. Routed through the `auth_session` engine (not the inventory read routes) because it mutates state and emits `auth.session.revoked` — only the engine may. Idempotent: revoking an unknown / already-dead session is a 204 no-op with no event. The engine gains `RevokeByID` + a `GetByID` store-port method; `inventory/sessions` gains the matching `GetByID` repository method.
- The admin surfaces are management-plane and live on `backplane` (:8000), distinct from the hot auth ceremony on `pdp` (:8100). They are currently unauthenticated like the rest of `/api/v0`; operator gating waits on product-rbac.

#### Human login — session store + password sign-in (Glyph)

- `internal/inventory/sessions/` — new state slice for browser-bound SSO sessions (model + repository). `token_hash` is the SHA-256 hex of the opaque cookie token — **the bearer secret is never stored**, so a leaked row cannot be replayed as a cookie. `last_seen_at` drives idle-timeout, `expires_at` the absolute / remember-me ceiling, non-null `revoked_at` means dead. No Principal FK (same reconciliation boundary as `directory_users`). Migration `20260608090000_sessions` (no seed — sessions are minted by logging in).
- `internal/engines/auth_session/` — grows from a config-schema holder into the full session engine: the `Service` is the sole writer of session state and sole emitter of session events. `Create` (mint on login; absolute ceiling from `absolute_timeout`, or `remember_me_timeout` when remember-me is requested and config-enabled), `Resolve` (validate cookie token against store + live timeouts, advancing the idle clock; fails closed to `ErrInvalidSession` / `ErrSessionExpired`), `Revoke`, `ListActive`. Reads/writes through the narrow `SessionStore` port (no inventory/bun import) and reads session timeouts live from the tunable-config plane on every call. Emits `auth.session.created` / `auth.session.revoked`.
- `cmd/pdp/transport/login/` — the human authentication ceremony, hosted in the SLO-isolated `pdp` process: `POST /login` (username + password → `Set-Cookie` httpOnly session, returns the user), `POST /logout` (revoke + clear cookie, idempotent), `GET /session` (whoami — resolve the cookie or 401). Wraps `auth_password` (first factor) + `auth_session` (session). Every first-factor failure collapses to one 401 (no oracle).
- `internal/engines/auth_password/` — `Subject` / `User` now carry `UserID`, the directory user's stable id the session binds to (and a future token's subject).

#### Runtime-tunable platform config — layered cartridge fragments (ADR-011)

- `internal/core/tunables/` — new platform config plane, the third alongside the immutable bootstrap `core/config.Settings` and the declarative `core/policies`/`core/pipelines` rule mirrors. Carries operator-tunable **settings** (session timeouts, browser-binding mode, token TTLs) sourced from cartridge `config.yaml` fragments layered over code defaults, hot-reloaded every 5s. **Read-only at runtime — config changes through git only (IaC/CaC); there is no mutation endpoint, by design.** Each engine registers the schema for its own section (central mechanism, decentralised schemas — no god-schema). Resolution is fail-closed: a fragment overriding a default is normal, two cartridges agreeing on a key is idempotent, two cartridges disagreeing is `ErrConflict` naming both cartridges + the key + both values (no last-writer-wins); unknown section/key or an uncoercible value fails at resolve. The effective config is provenance-bearing — every key carries `{value, source}` (`default` or `cartridge:<ref>`) so an operator can answer "why is my timeout 45m, and which cartridge set it". On a resolution error the Service keeps the last good snapshot — a bad cartridge change never silently takes effect.
- `internal/core/cartridges/` — `Provider.Config(ref)` returns a cartridge's `config.yaml` as a raw section→key fragment (the cartridges layer parses YAML but does not interpret it). A missing file yields an empty fragment.
- `internal/engines/auth_session/` — new L2 engine; the **first consumer** of the tunable-config plane. Registers the `session` section (idle/absolute timeouts, remember-me + its timeout, browser-binding mode `cookie`/`device`/`token_binding`/`off`) with code defaults, and exposes a typed `Config` read from the resolved values. The engine vendors every binding mode; which one is active is a config choice, not a code change. Session store, login flow, and revoke surface are a later cut.
- `GET /api/v0/config` — read-only effective-config surface with provenance, served by `backplane`.

#### OAuth 2.1 authorization server — client_credentials cut (Glyph)

- `internal/engines/auth_oauth/` — new L2 engine: the OAuth 2.1 / OIDC authorization server, **the only place in Aurelion that signs a token.** First cut is the `client_credentials` grant: authenticate a confidential client (`client_id` + secret), mint an RS256 JWS access token, and validate tokens against the public key set. Reads clients through the narrow `ClientStore` port (the composition root wires the inventory repository in), so the engine imports neither inventory nor bun. Signing key comes from config or an ephemeral dev key; `Validate` collapses every failure to `ErrInvalidToken`, issuance collapses unknown-client / wrong-secret / wrong-type to `ErrInvalidClient` (never reveal which).
- `internal/inventory/oauth_clients/` — new state slice (model + repository) for OAuth client registrations. Natural key `(tenant_id, client_id)`; `secret_hash` is the SHA-256 hex digest of the client secret (high-entropy → fast digest, constant-time compared at the engine), empty for public clients. Migration `20260607120000_oauth_clients` creates the table and seeds one confidential `client_credentials` demo client (`glyph-demo`).
- `cmd/pdp/transport/oauth/` — the authorization-server HTTP surface, hosted in the SLO-isolated `pdp` process: `POST /token` (client_credentials; `client_secret_post` + `client_secret_basic` auth), `POST /introspect` (RFC 7662), `GET /jwks.json`, `GET /.well-known/openid-configuration` + `/oauth-authorization-server` (RFC 8414 metadata). Engine errors map to RFC 6749 codes.
- `internal/core/config/oauth.go` — `OAuth` bootstrap section (issuer, access-token TTL, optional signing-key PEM + kid). Wired into `pdp`.

#### Password authentication — directory + first-factor verification (Glyph)

- `internal/inventory/directory_users/` — new state slice: the human side of Glyph's authentication directory (the machine side is `oauth_clients`). The auth **source of truth**, distinct from the governance warehouse (`principals` / `accounts`) and living in the platform per brainstorm L3. Natural key `(tenant_id, username)`; `password_hash` is a bcrypt hash, empty for passwordless / invited users. **No principal FK** — the tie to a governed identity is produced by reconciliation (directory → `Account(app = Glyph)` → `Principal`), never stored on the row. Migration `20260607130000_directory_users` seeds an active demo user (`alex.rivera`).
- `internal/engines/auth_password/` — new L2 engine that verifies a human's first factor against the directory and returns an authenticated **subject** (an assertion, not a token). Separate from `auth_oauth` by design (the AS consumes auth assertions, it does not store credentials). bcrypt-hashed, constant-time compared; unknown user / wrong password / disabled account all collapse to `ErrInvalidCredentials`, and the unknown-user path still runs a bcrypt compare against a dummy hash so timing does not leak account existence. Reads users through the narrow `UserStore` port (no inventory / bun import). The login ceremony and token issuance that consume this assertion are a later cut (needs the session model).

## [0.8.0] — 2026-06-04

### Added

#### External evidence projection (compliance control mapping)

- `internal/engines/compliance_projection/` — new L2 engine that projects identity-posture findings onto external compliance control languages. **A projection is a view over a single assessment run, never a source of truth, and carries no policies of its own** — it reads a declarative projection definition from a cartridge (control → the finding kinds that violate it) and rolls the run's existing findings and policy-evaluation outcomes up into per-control coverage. Computation is read-time; nothing is persisted (no table, no migration).
- **Coverage is honest about what cannot be proven.** A control is `covered` only on positive evidence — its population was evaluated and produced neither a violation nor a gap. `failed` = a violation with no gap; `partial` = a violation and a gap; `not_evaluable` = a gap with no violation, or a population no rule reached. Blind spots are attributed precisely via `rule_id → finding.kind` read from cartridge manifests, never guessed.
- `GET /api/v0/policy-assessment-runs/:id/projections` (frameworks available for the run + coverage roll-up), `.../projections/:projection` (per-control coverage table), `.../projections/:projection/controls/:controlID` (one control: state + supporting findings + blind spots), `.../projections/:projection/packet` (evidence packet; `?format=csv` for working papers). All read-only — every endpoint recomputes from the run.
- Projection cartridges carry a single `projection.json` at their root and **no** `policies/` directory; enabling another projection is dropping another cartridge, with no engine change. The bundled `ispm-soc2-logical-access` cartridge maps the SOC 2 Common Criteria for logical access (CC6.1–CC6.8) onto existing posture / credential / consent / workload finding kinds. The packet carries a disclaimer; the engine asserts no audit opinion.
- Additional projection cartridges ship as pure mappings (zero engine change), each declaring its `type` so consumers can keep the external-language shelves distinct: `ispm-nist-800-53-access` (`control_catalog` — AC/IA families), `ispm-iso-27001-access` (`certifiable_standard` — Annex A / 27002 access controls), `ispm-cis-controls-access` (`prescriptive_baseline` — Controls 5/6/15). An attestation (SOC 2) is not the same kind of artifact as a control catalog / standard / baseline; the `type` field carries the distinction.

#### Finding explanation (domain engine)

- `internal/engines/finding_explanation/` — new L2 engine that turns an
  already-proven finding into a human-readable narrative. **It explains
  findings; it never creates them.** The finding, severity, evidence
  chain and policy are decided upstream; this engine only packages those
  facts into prose. The deterministic boundary is enforced: it collects
  the finding + evidence chain + policy into labelled references, renders
  a prompt that requires every claim to cite a label, calls the model
  through the inference-gateway port, then **drops any citation whose
  label was not in the input** — the model cannot anchor a claim to
  something it was not given, and cannot mint a finding, score, severity
  or remediation.
- The explanation is a **persisted, cited artifact** (unlike the
  read-time compliance projection): generation is expensive, so it is
  cached and reused. Cache key is `input_hash`, a digest over the prompt
  inputs (finding + evidence refs + policy + template version +
  provider); a change in any of them invalidates. A `failed` artifact is
  a generation failure, never a finding failure — the finding stays
  deterministic.
- `internal/migrations/20260604120000_finding_explanations.go` —
  `finding_explanations` table (FK to `findings` ON DELETE CASCADE,
  status CHECK, `UNIQUE (finding_id, input_hash)` cache key, finding /
  run indexes).
- HTTP surface: `POST /findings/:id/explanations` (generate or reuse),
  `GET /findings/:id/explanations/latest`, `GET /explanation-jobs/:id`,
  wired into the backplane composition root. Model execution reaches
  `cmd/inference-gateway` through the `InferenceClient` port —
  `GatewayClient` (HTTP+SSE to the gateway, assembles the stream into one
  result) is the production implementation; the engine wires no provider
  of its own. Gateway address is `config.LLM.GatewayURL`
  (`gateway_url`, default `http://localhost:8090`).
- `internal/inventory/evidence_chain/` — `Repository` gains
  `ListByFinding` so an explanation can read the evidence a finding rests
  on.

#### Inference gateway

- `cmd/inference-gateway/` — new binary: the single network entry point
  for LLM inference. Callers (backplane, worker, pdp) reach a model
  through this process, never through an in-process provider of their
  own — GPU concerns never leak into the API binaries. HTTP surface:
  `POST /v1/inference/stream` (Server-Sent Events token stream) and
  `GET /healthz` (active backend metadata). Boots like every other
  binary (secret manager → config) and needs no Postgres / RabbitMQ /
  cartridges — it is pure transport over the `llm` platform.
- Inside, an `Executor` is the swap point: today one `LocalExecutor`
  resolves the requested named backend to a protocol + `Config` and
  streams in-process via `internal/platform/llm`. A `DistributedExecutor`
  fanning out to a tagged inference-worker pool slots in behind the same
  HTTP contract when GPU slots need scaling — gateway-first, workers
  later, no caller change. Default bind `:8090`
  (`AURELION_INFERENCE_GATEWAY_HTTP_ADDR`).

### Changed

#### LLM provider factory — sorted by wire protocol, configured centrally

- `internal/platform/llm/` factory is now keyed by **wire protocol**, not
  brand. One protocol is one client; a brand (qwen-local, deepseek,
  claude…) is a named config entry pointing at a protocol plus its
  endpoint. The OpenAI-compatible client (`openai.go`, `OpenAICompat`)
  alone serves the local llama-server (Qwen), OpenAI, DeepSeek and
  Mistral — they differ only by base URL / key / model. `anthropic` and
  `gemini` get their own clients. `Constructor` and `Factory.Get` now
  take a `Config{BaseURL, APIKey, Model}`; the chosen named entry
  resolves to a protocol + `Config`.
- `internal/core/config/llm.go` — new `LLM` config section (secret key
  `llm`): a `provider` naming the active entry and a `providers` map of
  name → `{protocol, base_url, api_key, model}`. Optional — absent
  config defaults to a local llama-server (`qwen-local`, OpenAI
  protocol) so on-prem data never leaves the perimeter.
  `.secrets.example.json` carries qwen-local / openai / deepseek /
  claude / gemini examples.
- `internal/platform/llm/llamacpp.go` removed; the local model is served
  by the OpenAI-compatible client pointed at a self-hosted llama-server
  (not Ollama), so a separate llama.cpp client is unnecessary.
  `internal/platform/llm/gemini.go` added.
- All three protocol clients are now real HTTP+SSE streamers, each on
  its own wire format: `OpenAICompat` (`/chat/completions`), `Anthropic`
  (`/v1/messages`, system as a top-level field, `anthropic-version`
  header), `Gemini` (`…/models/{model}:streamGenerateContent`, roles
  `user`/`model`, `systemInstruction`). Each emits one terminal `Chunk`
  with assembled output even on context cancellation. `Stub` stays as the
  embed-able no-op for a future protocol. `config.LLM` gains
  `gateway_url` for callers to reach the inference-gateway.

## [0.7.0] — 2026-05-26

### Added

#### Consent inventory + consent-grant posture

- `internal/inventory/consent/` — new L1 inventory slice. **A consent grant is evidence of delegated access, not identity truth.** Two entities: `consented_application` is the application as it *presented itself* in a consent flow — keyed on the verifiable anchor `(source, client_id)`, with `display_name` / `publisher` / `home_tenant` / `redirect_uris` held as untrusted self-asserted claims beside the one confirmed datum `verified_publisher`; `consent_grant` records that a subject granted an app a set of `scopes` (natural key `(source, external_id)`). Scopes live on the **grant**, not the app — one app receives different scopes from different subjects — and are stored raw; "high risk" is a policy verdict, not a stored fact.
- **Resolution, not promotion**: a resolver may link a presented app to an already-governed identity via `resolved_principal_id` + `resolution_confidence` (`resolved` / `likely_same` / `ambiguous` / `unresolved` / `spoofing_suspected`); `origin` (`first_party` / `third_party` / `unknown`) is **derived** from that resolution, never asserted by the app. An unresolved app is never minted into a principal of its own — it stays a posture signal, and `principals` keeps meaning "an identity we govern".
- `internal/migrations/20260525140000_consent.go` — `consented_application` + `consent_grant` tables (resolution/origin/grant_type CHECKs, `(source, client_id)` / `(source, external_id)` unique keys, resolved-principal + app/subject indexes); widens `findings.target_type` and `evidence_chains.normalized_kind` to admit `consented_application` / `consent_grant`.
- `GET /api/v0/consented-applications[/:id]` and `GET /api/v0/consent-grants[/:id]` — read-only list (app filters: `origin`, `resolution_confidence`, `verified_publisher`, `resolved`, `resolved_principal_id`; grant filters: `grant_type`, `active`, `owned`, `consented_application_id`, `consenting_principal_id`) + lookup-by-id. The `Upsert` write path stays internal to connector/ingest actions.
- `internal/engines/policy_assessment/actions/assess/` — **consent pass** (`runConsentPass`): evaluates app-level posture against each presented app and grant-level posture against each grant, denormalising the owning app's `origin` / `verified_publisher` into the grant facts so a grant policy can reason about both the scope and who received it. Emits the `scope:consent` facet (disjoint from `scope:account` / `scope:workload` / `scope:secret`), reuses the `OwnerTerminusResolver` port to resolve a consenting principal's terminus, and records findings keyed to the app or the grant on the `(target_type, target_id)` axis.
- `cartridges/ispm-consent-grants/` — new cartridge, OPA, namespaces `ispm_consent_grants.application.*` and `.grant.*` (8 policies): display-name collision, unverified reputable publisher; plus grant sensitive-scope-to-unresolved-app, high-risk-consent-to-unverified-publisher, consent-without-owner, consent-owner-terminated, stale consent (Blind Spot via `stack_check` on `last_used_evidence`), and critical app-only privileged scope to a third party.
- `scripts/seed_consent_demo.py` — idempotent demo fabric (uuid5 + ON CONFLICT) seeding both entities against real workloads/humans with a coherent posture story (a resolved first-party app; an unresolved third-party app; a spoofing app impersonating a governed app's name under a foreign anchor; an app claiming an unverified reputable publisher; plus grants covering sensitive scopes, consent by a terminated human, an app-only privileged grant with no last-use Blind Spot, and an orphaned delegated grant).

#### Secret inventory + credential posture

- `internal/inventory/secrets/` — new L1 inventory slice owning two secret entities, split by shape. **Secrets are authentication evidence, not identities.** `secret_plain` holds opaque material (`password` / `connstring` / `token` / `api_key`) with token `scopes` and a value `fingerprint`; `secret_certificate` holds PKI material (`x509` / `openssh`) with `usage[]` and structured PKI columns (subject, issuer, serial, key algorithm/size, `self_signed`, `is_ca`, validity window). Natural key `(source, external_id)` on both.
- A secret is an **edge, not a node**: `found_in_application_id` / `found_in_location` (the holder / client) → `target_application_id` + `account_id` (what it authenticates to / as), with `principal_id` as the owner/subject. All ends are nullable; a `CHECK` forbids a secret with no locus. A token is usually found in its own target app, while a password / connection string / key is found in a client app's config. A system token vs a PAT is read from the linked principal's kind, not stored as a sub-kind.
- `internal/migrations/20260524100000_secrets.go` — `secret_plain` + `secret_certificate` tables (kind/format CHECKs, locus CHECK, `(source, external_id)` unique, locus + principal indexes).
- `GET /api/v0/secrets/plain[/:id]` and `GET /api/v0/secrets/certificates[/:id]` — read-only list (filters: `type`/`format`, `privileged`, `linked`, `target_application_id`, `found_in_application_id`, `principal_id`, `account_id`) + lookup-by-id. The `Upsert` write path stays internal to connector/ingest actions.
- `internal/engines/policy_assessment/actions/assess/` — **secret pass** (`runSecretPass`): lists both secret tables, builds `Facts` with secret facts in `resource.properties` (lifecycle math precomputed in Go), emits the `scope:secret` facet (never `scope:account`/`scope:workload`, so account/workload policies cannot cross-evaluate secrets), dispatches via the shared `evaluateTarget`, and records findings keyed to the secret. New `OwnerTerminusResolver` port resolves a secret owner's terminus (`employment` principal → person-terminated; `workload` principal → lineage) for the owner-terminated check; implemented in the worker composition root.
- `cartridges/ispm-credential-posture/` — new cartridge, OPA, namespaces `ispm_credential_posture.credential.*` and `.certificate.*` (11 policies): long-lived secret, expiring/expired, no-owner linkage, owner-terminated, stale/unverifiable use (Blind Spot via `stack_check` on `last_used_evidence`); plus certificate weak-key, self-signed, expiring/expired, over-long validity, owner-terminated, stale. Findings target the secret on the `(target_type, target_id)` axis.
- `internal/inventory/evidence_chain/` — `normalized_kind` widened to admit `secret_plain` / `secret_certificate` (`internal/migrations/20260525100000_evidence_chain_secret_kinds.go`) so a secret finding's evidence chain can name the secret as its normalized fact.
- `scripts/seed_secrets_demo.py` — idempotent demo fabric (uuid5 + ON CONFLICT) seeding both secret types against real apps/accounts/principals with a coherent posture story (long-lived API key found in a client repo, healthy workload token, PAT owned by a terminated human, connection string with no owner, expired password, reused-fingerprint key; TLS/SAML/SSH certs covering expiring/expired, weak 1024-bit self-signed, over-long validity, owner-terminated, and missing-last-use Blind Spots).

#### Findings polymorphic target (`target_type` / `target_id`)

- `internal/inventory/findings/model.go` — a finding now carries two independent axes: `principal_id` (the **identity** it concerns — an account's owner or a workload's own principal) and `target_type` + `target_id` (the **artifact** the problem sits on: `account` / `workload` / `secret_plain` / `secret_certificate`). This retires the old `account_id` XOR `principal_id` encoding, which overloaded `principal_id` (it held the workload's principal as a target) and left account findings' owner principal unset.
- `internal/migrations/20260524140000_findings_polymorphic_target.go` — adds `target_type` (CHECK) + `target_id`, backfills existing rows (`account` → the account, `workload` → the workload behind its principal), fixes the identity axis for account findings (`principal_id` = the account's owner), drops `account_id`, and recreates the idempotency unique key + "anchor to identity or artifact" CHECK over the new axes. `target_id` is a polymorphic reference (no FK — findings are run-scoped snapshots tracked by `last_seen_run_id`); the identity axis keeps its FK.
- `GET /api/v0/findings?target_type=&target_id=` — findings filter on the new axes.

#### Fixed — data-quality policy scope leak

- The `ispm-data-quality` account-evidence policies (`missing_mfa_evidence`, `missing_owner_evidence`, `missing_last_used_evidence`) carried no `scope:` tag, so their empty tag set was a subset of every facet set and they fired `not_evaluable` (Blind Spot) gaps against the workload and secret populations as well as accounts. Tagged them `scope:account` so they evaluate accounts only; account evaluability is unchanged, the spurious workload/secret gaps are gone.

#### Account-assignment edge + human access-profile projection

- `accounts.principal_id` — new nullable FK (`accounts → principals`, `ON DELETE SET NULL`): the account-assignment edge recording which governed identity holds a mailbox. NULL = unassigned (an orphan account). Mirrors `workloads.owner_employment_id` on the human side. `internal/migrations/20260523140000_accounts_principal_assignment.go` (additive column + partial index).
- `internal/inventory/access_profile/` — new read-only L1 projection slice. Walks `person → employments → employment-principals → accounts → capability_grants`, plus principal-scoped `initiatives`, joining the catalog (capabilities, scope keys, applications) for labels, and folds it into one nested document grouped by application. Owns no table, emits no events. `terminated`/`active`/`expired` are computed at read time.
- `GET /api/v0/persons/{id}/access-profile` — assembled human-access tree (read-only; safe on prefetch/HEAD). 404 on unknown person.
- `GET /api/v0/accounts/{id}` and `GET /api/v0/accounts?application_id=` — read-only account lookup-by-id and paginated list (optionally narrowed to one application) (`internal/inventory/accounts/routes.go` + `Lookup.GetByID` + `Repository.List`). The list also accepts `privileged` / `mfa` / `assigned` boolean filters (cheap posture-count queries — privileged, privileged-without-MFA, unassigned). The account write path (Upsert / Set*State) stays internal to the pipeline; only these reads are exposed. Expose account labels and per-application account posture (privileged / MFA / assignment counts) to read consumers.
- `GET /api/v0/workloads?application_id=` — the workloads list now accepts an `application_id` filter (`Repository.ListByApplication`), so a single application's NHI population can be paginated server-side instead of filtered client-side. Feeds the Application detail page's paginated workloads table.
- `scripts/seed_employee_access_demo.py` — idempotent demo fabric (uuid5 + ON CONFLICT): catalog (capabilities, scope keys, one mapping per capability), employment principals + assigned accounts + capability grants + initiatives (with `valid_until` deadlines) for showcase persons — including terminated employees who still hold privileged accounts (the human-side mirror of the orphaned-workload story).

#### Workload owner-chain resolver + workload_owned_by_terminated finding

- `internal/inventory/workload_lineage/` — new L1 inventory slice: recursive ownership chain resolver (workload → owning employment → person → all person's employments). Classifies terminus as `active_human`, `terminated_human`, `unowned`, or `broken_link`. Append-only `workload_lineage_snapshots` table with `(workload_id, chain_hash)` idempotent unique constraint. Snapshot writes happen exclusively in the assess pass (R1 — GET is read-only).
- `GET /api/v0/workloads/{id}/lineage` — read-only endpoint returning the resolved `OwnershipChain`. No snapshot write on GET.
- `internal/engines/policy_assessment/schemas.go` — additive `Subject *SubjectFacts` field (json `subject`, omitempty) on `Facts`. Nil in the account path; populated only in the workload assessment pass. `SubjectFacts` carries the resolved lineage view; `PrincipalFacts.Owner` remains the raw direct-owner reference — distinct views (F3 contract documented in Go doc).
- `internal/engines/policy_assessment/actions/assess/` — workload assessment pass (`runWorkloadPass`): iterates workloads, resolves ownership chain via injected `LineageResolver` port, writes snapshot via `SnapshotWriter` port, resolves workload → principal, builds `factsForWorkload` (F1: `scope:workload` + `subject:workload`, never `scope:account`), evaluates workload policies via the same dispatcher, records findings keyed to `principal_id`. `targetRef` generalisation preserves account-path `evidence_hash` byte-for-byte (F2).
- `internal/inventory/findings/model.go` — `KindWorkloadOwnedByTerminated = "workload_owned_by_terminated"` constant.
- `internal/inventory/policy_evaluation_outcomes/` — `TargetWorkload = "workload"` target type; DB CHECK is `('account','subject','workload','source','pipeline')`.
- `internal/migrations/20260522100000_workload_lineage_snapshots.go` — additive migration: `workload_lineage_snapshots` table + `(workload_id, chain_hash)` unique constraint + workload_id index.
- `cartridges/ispm-workload-posture/` — new cartridge bundle with `lifecycle/workload_owned_by_terminated` OPA policy. Tags `["assessment","scope:workload","subject:workload"]` — disjoint from account population by construction (F1). Fires when `input.subject.ownership.terminus == "terminated_human"`; `stack_check.requires: ["subject_linkage","ownership_resolved"]` → `not_evaluable` (Blind Spot) when chain is unowned/broken.
- Posture-domain vocabulary is **workload** throughout (resolver, facts, facets, finding kind, PEO target type, cartridge id, rego packages). The core-identity cartridge's `nhi_unowned` policy is renamed to `workload_unowned` to match.

#### Findings current-posture tracking (`last_seen_run_id`)

- `internal/inventory/findings/model.go` — new `last_seen_run_id` column: the most recent run that re-confirmed a finding. `assessment_run_id` stays pinned to first detection; the two diverge once a finding survives a re-run. `Repository.TouchLastSeen` advances it (and `evaluated_at`) on the idempotent-reuse path so a finding stays visible to current-posture views across re-runs. `GET /api/v0/findings?last_seen_run_id=` filters on it.
- `internal/migrations/20260522140000_findings_last_seen_run.go` — adds the column (backfilled from `assessment_run_id`), NOT NULL, indexed.
- `internal/migrations/20260523100000_nhi_to_workload_rename.go` — renames existing data: PEO `target_type` `nhi`→`workload` (+ CHECK), finding kinds `nhi_owned_by_terminated`→`workload_owned_by_terminated` and `nhi_unowned`→`workload_unowned`.

#### Risk-engine and owner-assignment capabilities

- `internal/engines/risk` — minimal factor-decomposed priority scorer.
  Pure, deterministic `Score(Input) Scored` turning finding attributes
  (severity, kind, privilege, MFA, active) into a capped 0..100 score
  plus the named factor contributions that produced it.
- `internal/engines/owner_assignment` — minimal owner resolver. Builds
  an application→owner map from the `applications.owner` column once per
  run; a finding inherits its account's application owner for routing.
- Findings gain triage denormalisation, stamped at assess time so a
  finding is self-describing without joins: `application_id`, `source`,
  `cartridge_ref`, `owner_ref`, `priority_score`, `priority_factors`
  (jsonb), plus `recommended_action` + `remediation` sourced from the
  cartridge finding metadata.
- `applications` gains a nullable `owner` column (inventory data, not
  UI-managed config).
- Findings list API adds `application_id`, `source`, `cartridge`,
  `owner`, and `exclude_kind` filters; results sort by `priority_score`
  DESC then `detected_at` DESC.
- Cartridge manifest parses the `finding` block (`FindingMeta`) and
  `default_recommendation`.

#### Honest canonical ISPM posture

- `policy_assessment` facts envelope adds `target.account_mfa_enabled`
  and three not-yet-fed truth-presence keys (`subject_linkage`,
  `activity_telemetry`, `initiative_state`), all false, so posture
  policies that need relational/temporal truth surface as honest
  `not_evaluable` blind spots instead of silently passing.

### Fixed

#### `ispm-core-identity-posture` policies now evaluate honestly

- `privileged_access` no longer falls back to `null` (silent
  `not_matched`) on an account-level match: its decision object read the
  optional `input.action` / `input.target.privilege_level` directly, and
  an undefined reference undefined the whole rule. Now read via
  `object.get`. Regression-locked in the OPA mechanism test.
- `mfa_less_privileged` reads observed MFA from `target.account_mfa_enabled`
  (was the never-populated `input.subject.mfa_enabled`) and is gated by a
  `stack_check` on `mfa_evidence`.
- The six data-dependent core policies (orphaned, terminated, dormant,
  unused, drift, nhi) declare `stack_check` + scoping `tags`, so they
  emit honest `not_evaluable` blind spots rather than silent passes.

## [0.6.0] — 2026-05-17

### Added

#### `engines/inventory_normalize.person` action (`internal/engines/inventory_normalize/actions/person/`)

- New minimal normalize action that reads the lake batch, pulls
  `external_id` + `payload.full_name`, upserts the `persons` table
  directly via `ctx.Tx`. Wires `dataset_type=person` end-to-end
  through `inventory_import` (added to the dataset whitelist) so
  a synchronous CSV import can hit it in one request.
- Registered in `cmd/backplane/main.go` alongside the other
  normalize actions.

#### `engines/inventory_import` — synchronous CSV-import façade (`internal/engines/inventory_import/`)

- New endpoint `POST /api/v0/inventory/import`. Body:
  `{source, dataset_type, correlation_id?, records[]}`. Response:
  `{ingest: {…verbatim ingest counters…}, normalize: {…action result…}}`.
  Status codes: 200 on success, 400 on envelope validation
  failures, 500 otherwise.
- Pipeline inside one request:
  1. `inventory_ingest.Process` with `SkipEvent=true` — writes
     lake + audit row, MQ trigger is suppressed so the async
     pipeline does not race against the same batch.
  2. Look up the normalize action for `dataset_type` against the
     internal whitelist (`employee`, `account`, `orgunit`,
     `access_grant_record`). Unknown values rejected.
  3. Dispatch the action via `actionReg.Dispatch` inside a single
     `bun.DB.RunInTx`. Action failure rolls back every PG write.
- `inventory_ingest.Request` extended with `SkipEvent bool`. Default
  `false` keeps existing callers (HTTP `/ingest`, MQ consumer)
  emitting the event as before; `inventory_import` is the only
  caller that flips it true.
- Wired into `cmd/backplane/main.go` alongside the other
  RegisterRoutes calls. Async path (`/ingest` + MQ + pipelines)
  remains untouched.

#### `engines/access_generate.run` action + wiring (`internal/engines/access_generate/actions/run/`, `cmd/backplane/main.go`)

- New orchestrator action `access_generate.run` — thin wrapper that
  parses `principal_id` + optional `application_id` / `capability_id`
  from pipeline args, calls `Engine.Recompute`, returns counters.
  Pipeline YAML:
  ```yaml
  steps:
    - name: regenerate
      engine: access_generate
      action: run
      args:
        principal_id: "{{ event.principal_id }}"
  ```
- Engine wired in `cmd/backplane/main.go`: constructs the
  `capabilities.Repository` (new — see below) and the new
  `initiatives` repository, then builds `access_generate.Engine`
  against the existing principals / employments / org_units /
  applications repositories and registers the action in the
  orchestrator registry.
- `Engine.EventSink` aliased to `events.Sink` so the composition
  root passes its real sink in directly — no adapter shim.
  `Recompute` stamps a single `correlation_id` on every envelope it
  publishes in one pass, so consumers can tie all creates / tombstones
  from one run together.

#### `inventory/capabilities` — read-side repository (`internal/inventory/capabilities/repository.go`)

- `Repository` interface with `GetByID(ctx, uuid)` and
  `GetBySlug(ctx, string)`. `BunRepository` implementation;
  `ErrNotFound` returned for missing rows. Catalog mutation surfaces
  stay where the catalog import flow lives — this slice exposes
  read paths only.

#### `engines/access_generate` — generative observer (`internal/engines/access_generate/`)

- `inheritance.go` fully wired: Principal (kind=employment) →
  Employment (IsActiveAt now) → OrgUnit → walk parent chain →
  distinguished name (`corp/europe/engineering`). Match
  `rule.SourceOrgUnitDN` exactly (prefix-match TBD).
- `expandGrant` resolves `application_slug` via
  `applications.GetByCode` and optional `capability_slug` via
  `capabilities.GetBySlug`; populates `Justification` with
  `source_rule_id`, `source_org_unit_dn`, and `capability_slug`
  when present.
- `buildOrgUnitDN` walks up to 64 levels deep (safety cap), joins
  names with `/`.
- Pure-function unit tests: 8 for `diff` (covering empty inputs,
  all-new, all-removed, match-noop, same-target-different-rules,
  account-vs-grant distinct keys, partial overlap, empty
  source_rule_id matching) + 6 for `ParseInheritanceRule` (happy,
  empty body, missing dn, no grants, missing application_slug,
  malformed types).

#### `engines/access_generate` — generative observer skeleton (`internal/engines/access_generate/`)

- Single entry point `Engine.Recompute(ctx, principalID, RecomputeFilter)`.
  Every trigger (orchestrator pipeline action, beat-scheduled pass,
  ad-hoc REST call) reduces to a Recompute call. `RecomputeFilter`
  narrows scope by application_id / capability_id; empty filter
  rebuilds the whole (principal, ∀ apps, ∀ capabilities) scope.
- Three sources fan into a single `[]plannedInitiative`:
  - `inheritance` — cartridge rules (`Mechanism == "inheritance"`)
    against the principal's Employment + OrgUnit. Rule loading via
    `cartridges.Provider.Policies(BundleRef)` — never walks the
    filesystem directly. Rule body shape:
    `{source_org_unit_dn, grants: [{application_slug, capability_slug?}]}`.
    Skeleton stops short of DN-walking + slug → id resolution —
    marked TODO in `inheritance.go`.
  - `requested` — stub with detailed contract comments. Reads
    approved ITSM requests once the ITSM Gateway lands; returns nil
    today.
  - `delegated` — stub, same shape. Reads active delegations from the
    ITSM Gateway when ready; returns nil today.
- Diff key `(kind, application_id, capability_id, source_rule_id)`;
  `source_rule_id` travels in `Justification`. Two rules accidentally
  pointing at the same target produce two separate initiatives —
  matches the user's "access ⇐ any single active justification".
- Transactional: collect → filter → load current → diff → Create +
  Tombstone all run inside one `bun.DB.RunInTx`. MQ events
  (`inventory.initiative.created`, `inventory.initiative.tombstoned`)
  are staged inside the tx and published after commit so a broker
  outage cannot leave subscribers ahead of the DB.
- Topic constants `TopicInitiativeCreated`,
  `TopicInitiativeTombstoned` exported for the future `access_validate`
  and `access_promote` engines to subscribe by symbol.

#### `inventory/initiatives` — desired-state audit slice (`internal/inventory/initiatives/`, migration `20260513100000`)

- New `initiatives` table holds the justification behind every
  desired-state decision. Target shape: `capability_id IS NULL` →
  account-initiative ("principal needs an account in this
  application"); `capability_id IS NOT NULL` → grant-initiative
  ("principal needs this capability").
- Multiple active initiatives per target are normal — access ⇐ any
  single active justification. No partial unique index on the
  active set.
- Audit-only: rows are **never** deleted. Closure is expressed by
  stamping `tombstoned_at`. No `closed_by`, no `closure_reason` —
  the source of the justification is revoked in its own system
  (org-unit transfer, request cancellation), the platform reacts
  by tombstoning the initiative.
- Repository (`internal/inventory/initiatives/repository.go`):
  `Create` / `Tombstone` / `GetByID` / `List`. No `Delete` method
  by design. `Tombstone` is idempotent — repeat calls on an
  already-tombstoned row return nil; `ErrNotFound` only surfaces
  when the id does not exist.
- `ListFilter` supports filters on principal / application /
  capability plus mutually-exclusive flags `AccountInits /
  GrantInits` and `ActiveOnly / TombstonedOnly`, plus `Kind`.
- Kind values closed list: `KindInheritance` (from org-unit today,
  project later), `KindRequested` (approval workflow), `KindDelegated`.
  Grace-period extensions are not a separate kind — they are
  expressed as a follow-up initiative with a bounded `valid_until`
  or as `valid_until` being pushed out on an existing row.
- `valid_from` and `valid_until` columns carry the planned validity
  window. `valid_from` defaults to NOW() on insert (column default
  + Go fallback in `Repository.Create`); `valid_until` NULL means
  open-ended. `Initiative.IsActiveAt(t)` / `IsActive()` combine the
  window check with the tombstone check; `ListFilter.ActiveOnly`
  does the same in SQL.

#### `inventory/accounts` — three-column state machine (`internal/inventory/accounts/`, migration `20260513090000`)

- New columns `desired_state`, `validated_state`, `effective_state` on
  the `accounts` table. Vocabulary: `not_exist / pending / blocked /
  invited / active`, enforced by per-column CHECK constraints.
  Defaults to `pending` so new rows always satisfy the constraint.
- Backfill: existing rows derive `effective_state` from `is_active`
  (true → `active`, false → `blocked`); `desired_state` and
  `validated_state` start as `pending` so generative and the PDP
  validator assess each row on the next pass.
- Indexes: single-column index on each state column plus the
  composite `ix_accounts_state_divergence (application_id,
  validated_state, effective_state)` for the access_apply working-set
  scan (`validated_state <> effective_state`).
- Repository: single-writer setters `SetDesiredState`,
  `SetValidatedState`, `SetEffectiveState` so each column has a
  clearly-owned writer. `Upsert` writes `effective_state` on
  conflict (connector data tells us what *is*) but leaves the other
  two columns untouched.
- `ListFilter` extended with `DesiredState`, `ValidatedState`,
  `EffectiveState` filters plus a `NeedsApply` shortcut for
  `validated_state <> effective_state`.
- `inventory_normalize.account` now derives `EffectiveState` from
  the connector-supplied `status` / `is_active` payload at write
  time, so freshly ingested accounts land with a correct
  effective state instead of the `pending` default.
- Canonical state constants exported as `accounts.StateNotExist /
  StatePending / StateBlocked / StateInvited / StateActive`.

#### App cartridge HTTP surface (`internal/core/cartridges/routes.go`, `internal/core/descriptor/routes.go`)

- `GET /api/v0/cartridges/{id}/apps` — list app cartridges in the
  bundle. Each entry carries id, name, version, target connector,
  states count, descriptor fields count.
- `GET /api/v0/cartridges/{id}/apps/{app_id}` — full app cartridge
  (manifest + account state machine + descriptor recipe). Server-local
  `BasePath` is suppressed in JSON output.
- `POST /api/v0/cartridges/{id}/apps/{app_id}/descriptor` — render the
  descriptor for a (principal, target_state) pair. Request body lets
  callers overlay manifest config values via `application`; keys not
  overridden fall through to the cartridge defaults. Status codes:
  200 success / 400 missing target_state / 404 unknown bundle or app
  / 422 render failure (template, transform, resolver) / 500 compile
  failure (cycle, undeclared ref, unknown transform).
- The render endpoint lives in `core/descriptor` to keep the
  dependency direction one-way (`descriptor → cartridges`).
- Wired into `cmd/backplane/main.go` alongside the existing
  `cartridges.RegisterRoutes`.

#### `core/descriptor` — app descriptor renderer (`internal/core/descriptor/`)

- `Renderer` compiles an `AppCartridge.Descriptor` recipe once and
  renders the per-state descriptor for as many (principal, target
  state) pairs as needed. Safe for concurrent use after construction.
- Bindings exposed to every template: `.Principal` (arbitrary
  inventory record), `.Application` (typically `manifest.Config`),
  `.Descriptor` (cross-field references to already-rendered fields).
  Templates are strict — `missingkey=error` makes a reference to an
  undefined key fail loudly instead of producing `<no value>`.
- Post-template transforms pipeline: `lower`, `upper`,
  `remove_diacritics` (NFD + drop combining marks), `truncate:N`
  (rune-aware, never splits multibyte sequences). Same `lower` /
  `upper` are also reachable from inside templates via FuncMap.
- `ResolverRegistry` resolves `on_collision`. The default
  `StubResolver` returns the value unchanged so the renderer is
  exercisable end-to-end before the database-backed collision
  handlers are wired. Unknown resolver names fall back to the stub.
- Cross-field references (`{{ .Descriptor.<name> }}`) are extracted
  at compile time and topologically sorted; cycles and references
  to undeclared fields are rejected by `NewRenderer`, not at render
  time. Sort is deterministic (alphabetical tiebreak).
- `by_state` recipes with no entry for the target state are omitted
  from the result entirely (rather than set to nil). YAML scalar
  values inside `by_state` (e.g. `userAccountControl.active: 512`)
  pass through with their original type — no template execution, no
  transforms.

#### `core/cartridges` — app cartridge loader (`internal/core/cartridges/apps.go`)

- New `apps/` subdir convention inside a bundle:
  `<bundle>/apps/<app_id>/{manifest.yaml,account.yaml,descriptor.yaml}`.
  Each directory describes one integrated application — identity
  (`manifest.yaml`), account state machine (`account.yaml`), and
  per-state descriptor recipe (`descriptor.yaml`).
- `AppCartridge`, `AppManifest`, `AccountStateMachine`,
  `AccountTransition`, `Descriptor`, `DescriptorField` typed
  projections of the three YAML files.
- `Provider.Apps(ref) (map[string]AppCartridge, error)` lists every
  app cartridge in the bundle. `FilesystemProvider` implements it
  with a flat scan of `apps/`, hidden entries skipped, missing
  subdir tolerated.
- Cross-file validator: `manifest.id` matches directory name,
  `manifest.connector` non-empty, `account.initial_state` is one of
  `states`, every `transition` references known states, every
  descriptor field is exclusively template-shaped or by_state-shaped,
  every `by_state` key references a known state. Failures wrap
  `ErrInvalidApp`.
- Initial app cartridge lives in the existing `popular` bundle at
  `<cartridges-root>/popular/apps/microsoft_ad/` (Microsoft Active
  Directory). Five-state account machine, descriptor for
  `userPrincipalName` / `samAccountName` / `mail` / `displayName` /
  `ou` / `distinguishedName` / `userAccountControl`, including
  `username_numeric_suffix` collision resolver and by-state OU +
  `userAccountControl` bitmask.
- README files explaining the `apps/` layer convention plus the
  per-app README live alongside the cartridge content in the
  cartridges repo, not inside the backplane subrepo.

#### `engines/policy_assessment/mechanisms/sod` — Segregation-of-Duties handler (`internal/engines/policy_assessment/mechanisms/sod/`)

- Detects toxic combinations of capabilities held by a single
  principal. Rule body shape (parsed from `Manifest.Body`):
  `{"conditions": [{"capability_slugs": [...], "min_count": N},
  ...]}`. Every condition must satisfy its `min_count` against the
  principal's `CapabilitySlugs` set for the rule to fire — partial
  matches do not surface a finding.
- `Prepare` JSON-roundtrips the body through a typed `[]condition`
  slice, rejecting empty `conditions`, empty `capability_slugs`, or
  `min_count <= 0` so the catalogue never ships a rule that can
  never fire. Parsed conditions are cached per
  `<cartridge>/<rule_id>`.
- `Evaluate` reads `req.Facts.Principal.CapabilitySlugs`, intersects
  each condition deterministically, and emits the Decision when
  every condition meets `min_count`. Output shape:
  - `Decision.Effect` empty (this is an anomaly, not a gate).
  - `Decision.RiskLevel` = `"high"` for now; future revisions may
    scale by privilege level of matched capabilities.
  - `Decision.Signals` polymorphic — `"sod_conflict"` string code +
    a structured dict `{"kind": "sod_conflict", "principal": ...,
    "conditions": [{"required": [...], "min_count": N, "matched":
    [...]}, ...]}`.
  - `Decision.Reasons` carries `rule_id`, `rule_kind: "anomaly"`,
    `matched_conditions`, `fact_values`
    (`principal.capability_slugs`), and `produced.matched_per_condition`.
- `scope_mode` (`global` / `per_application` / `by_scope_key`) is
  not honoured in this revision — the engine input does not carry
  per-grant scope context yet. Conditions evaluate over the full
  CapabilitySlugs set as if `scope_mode: global`.
- 5 unit tests: all conditions met fires with polymorphic signal +
  structured payload, single-condition shortfall does not fire,
  `min_count > 1` requires that many matches, nil/empty principal
  is graceful (no panic, no fire), Prepare rejects empty / malformed
  bodies.
- Wired in `cmd/worker/main.go` alongside `opa` and `cedar` handlers
  via `sodmech.New()` → `policyDispatcher.Register(...)`. The SoD
  handler is goroutine-safe and prepared once per snapshot reload
  by the worker's `PrepareAll` pass.

#### `engines/policy_assessment/actions/assess` — policy-assessment action + first end-to-end demo cartridges (`internal/engines/policy_assessment/actions/assess/`, `cartridges/popular/`)

- `policy_assessment.assess` action — orchestrator-registrable unit
  of work. One invocation = one assessment run row. The action walks
  the active accounts population (`accounts.Repository.List`, new
  method exposing a paginated snapshot keyed off `bun.IDB`), builds
  `Facts` per account, dispatches every applicable policy through
  the engine, and writes one finding row per matched policy.
- Args: `triggered_by`, optional `application_id` scope narrowing,
  `mechanisms` allowlist, `created_by` audit field. Result:
  `assessment_run_id` plus counters
  (`accounts_evaluated`/`policies_applied`/`matched`/
  `findings_created`/`findings_reused`).
- Idempotency: `evidence_hash` is a stable SHA-256 of
  `(cartridge_ref, rule_id, account_id, first_string_signal)`.
  A re-run that produces the same finding hits the DB unique
  constraint on the evidence tuple; the action catches the
  duplicate-key signal (PG SQLSTATE 23505 / constraint name
  `uq_findings_evidence`) and increments `findings_reused` instead
  of failing.
- Finding kind defaults to the first string entry in
  `Decision.Signals` — the kernel convention — falling back to
  manifest rule_id, then "anomaly". Severity prefers the manifest's
  static value and falls back to `Decision.RiskLevel`. Account
  anchor populates `account_id`; principal anchor stays nil for now
  (account-only assessments).
- Worker composition root (`cmd/worker/main.go`) wires the engine:
  `policy_assessment.Store` boot-loaded from the cartridges
  provider, dispatcher with `opa` + `cedar` handlers registered,
  `PrepareAll` over the snapshot, then `assess.Register` injecting
  store + dispatcher + repos for accounts, assessment_runs, and
  findings.
- First end-to-end demo cartridges (`cartridges/popular/`):
  - `pipelines/policy_assessment.yaml` — one-step pipeline,
    schedule trigger `every: 1h`, calls
    `policy_assessment.assess` with passthrough args.
  - `policies/access_risk/privileged_accounts.{meta.json,rego}` —
    OPA-mechanism cartridge. Surfaces every account flagged
    `account_is_privileged=true` as a finding with `risk_level:
    medium`, `signals: ["privileged_account"]`, reasoned audit
    payload. Tags `["assessment", "scope:account",
    "resource:Account", "account:privileged"]` line up with the
    facets the action emits per account.

#### `engines/policy_assessment/mechanisms/opa` — Rego predicate evaluator (`internal/engines/policy_assessment/mechanisms/opa/`)

- Embedded OPA (`github.com/open-policy-agent/opa@v1.17.0`) is back in
  the dependency tree, in-process eval via `rego.PreparedEvalQuery`,
  no sidecar. Cedar stays for AuthZ gates; OPA covers anomaly findings
  + generative rules (orphan accounts, terminated access, birthright
  joiner, leaver grace).
- `Handler.Prepare` reads the sibling `.rego` file (default name =
  manifest basename with `.rego`; override via `body.policy_file`),
  parses the module via `ast.ParseModule` to extract the package path,
  and compiles a `PreparedEvalQuery` targeting `data.<package>`. The
  cache is keyed by `<cartridge_ref>/<rule_id>` and refreshed on every
  Prepare so a reloaded policy supersedes the previous version.
- `Handler.Evaluate` marshals `Facts` through JSON into the
  snake_case input shape the kernel `RULE_CONTRACT.md` documents
  (`input.principal`, `input.target`, `input.action`,
  `input.context`, `input.threat`, `input.now`, …) and runs the
  prepared query. The result map is split into `decision` and
  `projected_facts`, mapped 1-to-1 to
  `policy_assessment.RuleResult`:
  - `Decision.Effect` / `RiskLevel` / `Reasons` are typed.
  - `Decision.Signals` and `ProjectedFact.Signals` stay polymorphic
    `[]any` — string codes and structured dicts coexist in the same
    list, matching the kernel `Signal = str | dict` union.
  - `ProjectedFact.Target` re-encodes through JSON so snake_case Rego
    output populates the typed `TargetFacts` struct.
  - `ProjectedFact.ValidFrom` / `ValidUntil` parse RFC 3339 strings.
- `Matched` flips true when the policy fires (`Decision != nil` or
  `len(ProjectedFacts) > 0`); a rule whose body did not satisfy
  returns `Matched=false` with a nil Decision and empty
  ProjectedFacts — the dispatcher / caller treats this as "policy not
  applicable", not as a deny.
- `handler_test.go` covers five cases: reactive gate allow (kernel
  RULE_CONTRACT case 2), reactive anomaly with polymorphic signals
  mixing a string code and a structured `{"kind": ..., "extra": ...}`
  dict (kernel case 1), generative birthright with two projected
  facts (kernel case 3), no-match (rule body unsatisfied), and
  explicit `body.policy_file` override.

#### `inventory/findings` + `inventory/policy_assessment_runs` — persistence for policy-assessment output (`internal/inventory/{findings,policy_assessment_runs}/`)

- New migration `20260508100000_findings_and_assessment_runs` creates
  two tables in one transaction with `UUID` primary keys.
- `policy_assessment_runs` — one row per policy-assessment pass.
  Carries `status` (pending / running / completed / failed) and
  `triggered_by` (manual / api / schedule) as `VARCHAR(32)` with
  `CHECK` constraints; scope narrowing via optional
  `scope_principal_id` / `scope_application_id` FKs; counters
  `findings_total`, `findings_by_severity` (`jsonb`),
  `findings_created_count`, `findings_reused_count`; operator
  timestamps `started_at` / `completed_at` / `created_at` with
  terminal-state and pending-state `CHECK`s.
- `findings` — one row per detected violation or anomaly. References
  `policy_assessment_runs(id)` via `assessment_run_id` (required)
  plus optional anchors `principal_id` → `principals(id)`,
  `account_id` → `accounts(id)`, `policy_id` → `policies(id)`,
  `scope_key_id` → `capability_scope_keys(id)`. `kind` is a free
  `VARCHAR(64)` — vocabulary owned by the emitting policy.
  `severity` and `status` are `VARCHAR(32)` with `CHECK` constraints
  (`critical/high/medium/low` and
  `open/acknowledged/resolved/mitigated`).
  `matched_capability_grant_ids`, `matched_effective_grant_ids`,
  `matched_access_fact_ids` are `jsonb` lists. `evidence_hash` is the
  canonical idempotency key, baked into a `UNIQUE NULLS NOT DISTINCT`
  constraint over `(kind, principal_id, account_id, policy_id,
  scope_key_id, scope_value, evidence_hash)`. `active_mitigation_id`
  / `proposed_mitigation_id` are plain `UUID` columns with no FK; the
  constraint lands when the mitigations slice ships. `CHECK
  ck_findings_principal_or_account` enforces at least one anchor.
- Indexes: `ix_findings_principal_status`,
  `ix_findings_policy_status`, `ix_findings_kind_status_detected`,
  `ix_findings_severity_status`, `ix_findings_active_mitigation_id`,
  `ix_findings_proposed_mitigation_id`, `ix_findings_assessment_run_id`.
  Same idea for `policy_assessment_runs`: status, scope,
  `created_at DESC`.
- Both slices follow the standard pattern: `doc.go`, `errors.go`,
  `model.go`, `repository.go` (bun-backed with an in-process mock
  for tests), `routes.go`, `routes_test.go`. Repository interfaces
  expose `GetByID` / `List` (paginated, filtered) plus write methods
  reserved for the future policy-assessment action — `Insert` /
  `Update` on assessment runs, `Insert` on findings.
- Read-only HTTP surface, mounted on `/api/v0`:
  - `GET /policy-assessment-runs` (filters: `status`,
    `triggered_by`, `scope_principal_id`, `scope_application_id`,
    `limit`, `offset`), `GET /policy-assessment-runs/:id`.
  - `GET /findings` (filters: `principal_id`, `account_id`,
    `policy_id`, `assessment_run_id`, `kind`, `status`, `severity`,
    `limit`, `offset`), `GET /findings/:id`.
  - No `POST` / `PATCH` / `DELETE`: findings are written by the
    policy-assessment action (next milestone), status transitions
    will arrive through dedicated action endpoints in their own
    slice.
- Both slices wired in `cmd/backplane/main.go` alongside the existing
  policies and pipelines mirrors.

#### `engines/policy_assessment` — engine + dispatcher + Cedar mechanism + kernel `RULE_CONTRACT` mirror (`internal/engines/policy_assessment/`)

- Single engine, one dispatcher, N mechanism handlers. Callers
  (`cmd/pdp` AuthZen transport, future policy-assessment action in `cmd/worker`)
  build a `policy_assessment.Request` (carrying typed `Facts`) and
  dispatch by Mechanism. Handlers return a uniform `Output` carrying
  a `RuleResult` (kernel-canonical: `Decision` and/or
  `ProjectedFacts`) plus engine-side diagnostics (Matched + Signals +
  Evidence + Confidence + Payload); aggregation rules belong to the
  caller, not the engine.
- `schemas.go` mirrors the kernel rule contract
  (`aurelion-kernel/src/engines/policy_assessment/RULE_CONTRACT.md`)
  1-to-1: `RuleResult{Decision?, ProjectedFacts[]}`,
  `Decision{Effect, RiskLevel, Signals, Reasons}`,
  `ProjectedFact{Target, Initiative, ValidFrom, ValidUntil,
  DesiredState, RiskLevel, Signals, Reasons}`, `Reason`, `Facts`
  with typed sub-sections (`PrincipalFacts`, `TargetFacts`,
  `ContextFacts`, `PrincipalContextFacts`, `ThreatFacts`,
  `OwnerFacts`, `InitiativeFact`). Go-side adds two transport
  extensions for Cedar / REST AuthZ: `Resource{Type, ID, Properties}`
  and `EntityRecord{UID, Attrs, Parents}` — these have no kernel
  counterpart because the kernel never had a Cedar mechanism.
- Rule-level `Signals` is **polymorphic `[]any`** — each entry is
  either a plain string code (`"orphaned_account_recent_login"`) or
  a structured dict (`{"kind": "sod_conflict", ...}`) — mirroring
  the kernel `Signal = str | dict[str, Any]` union. Engine-side
  Output exposes a typed `AssessmentSignal{Code, Severity, Message,
  Payload}` for dispatcher telemetry; it is **not** part of the
  rule contract.
- Terminology: the actor is `Principal` everywhere in the Aurelion
  contract (`Facts.Principal`, `PrincipalFacts`,
  `PrincipalContextFacts`, `TargetFacts.PrincipalID`). AuthZen wire
  format calls it `subject`; the transport layer translates it in
  `buildFacts`.
- `Store` is the in-memory catalogue — `Reload(provider)` rebuilds
  via `cartridges.Provider`, swapped via `atomic.Pointer`. Reads
  (`All`, `SelectByFacets`, `SelectByMechanism`) are lock-free.
  `RunStoreWatcher` polls `.meta.json` / `.cedar` / `.prompt`
  mtimes (default 5 s) and triggers reload on diff; failures leave
  the previous snapshot in effect.
- **Tag-based pre-filter** is the contract for coarse policy
  selection. Manifest grows a `tags []string` field; the request
  caller derives "facets" (action / resource type / principal type +
  caller-supplied context); `SelectByFacets` keeps every entry whose
  `Manifest.Tags` are a subset of facets. An untagged policy matches
  every request by default. Implemented as a column on the PG
  `policies` mirror too (`text[]` + GIN index, migration
  `20260508090000_policies_tags`).
- `mechanisms/cedar` handler — backed by `github.com/cedar-policy/cedar-go`.
  Reads a sibling `.cedar` text file (default name = manifest
  basename, override via `body.policy_file`), compiles a Cedar
  PolicySet at Prepare-time, runs `IsAuthorized` per Evaluate.
  Result mapping is semantics-correct:
  - Allow + Reasons ≠ ∅ → effect=allow.
  - Deny + Reasons ≠ ∅ → effect=deny (a forbid policy fired).
  - Deny + Reasons = ∅ → "not applicable" (no Decision emitted);
    the aggregator does not treat this as a verdict.
- Cedar handler reads from `Request.Facts`: `Principal` (auto-built
  as Cedar entity with attrs `is_active = (Status == "active")`,
  `mfa_enabled`, `tenant_id`, `email_verified`, …), `Action` →
  `Action::"<name>"` UID, `Resource` (falls back to
  `Target.ResourceType+Resource`), `Context` + `Threat` flattened
  into the Cedar Context Record, `Entities` mounted as graph for
  ABAC / ReBAC `in`-checks. Diagnostic reasons map to
  `Reason{RuleID, RuleKind, Produced: {cedar_policy_id, position}}`.

#### `cmd/pdp` — AuthZen 1.0 transport + Cedar wiring

- `cmd/pdp/transport/authzen` — thin HTTP adapter:
  1. Parse the AuthZen request envelope.
  2. Derive facets — `["authz", "action:<name>", "resource:<type>",
     "principal:<subject.type>"]` plus flattened `context.*` (nested
     map values join with `:`). AuthZen wire calls the actor
     `subject`; the facet is normalized to `principal:` to match the
     Aurelion contract.
  3. `Store.SelectByFacets(facets)` — coarse pre-filter; tags ⊆
     facets ⇒ candidate.
  4. `buildFacts(req)` translates the AuthZen envelope into a
     `policy_assessment.Facts`: `req.Subject` → `Facts.Principal`
     (with typed mapping for `status` / `org_unit` / `tenant_id` /
     `mfa_enabled` / `email_verified`, the rest into
     `Principal.Attributes`); `context.entities` → `Facts.Entities`;
     `context.transport` / `country` / `ip` → `ContextFacts`.
  5. Dispatch each candidate through the engine dispatcher.
  6. Aggregate per AuthZen rules: deny-wins; ≥1 allow with no deny
     → allow; otherwise default deny. Obligations are not part of
     the kernel rule contract; `Response.Context.Obligations` stays
     in the AuthZen wire shape but is left empty (transports may
     populate it by extracting structured signals from
     `Decision.Signals` matching `{"kind": "obligation", ...}`).
  7. Marshal `Response` with `decision` + `context.{reasons,
     obligations, rules_count}`.
- `cmd/pdp/main.go` wired through: dispatcher, `Store` boot-load +
  watcher goroutine, prepare poller (re-runs `Prepare` against the
  current snapshot every tick), AuthZen transport mounted on
  `POST /access/v1/evaluation`. `GET /healthz` reports
  `policies_total`, `policies_per_mech`, `handlers`.

#### `policies` + `pipelines` PG mirror with cartridge sync (`internal/inventory/{policies,pipelines}/`, `internal/core/{policies,pipelines}/`)

- New inventory tables `policies` and `pipelines` mirror the
  current set of cartridge-defined rules and pipeline
  definitions. Cartridges remain the source of truth; the
  tables are projections rebuilt by the backplane sync loop
  so callers (Studio, future REST query surfaces) can
  reference rules / pipelines by stable id without walking
  the cartridge tree. Rego bodies and pipeline YAMLs are
  NOT mirrored — only metadata.
- Natural key `(cartridge_ref, rule_id)` for policies and
  `(cartridge_ref, name)` for pipelines. Mechanism is a
  free-form `VARCHAR(64)` that names a class-of-evaluation
  handler (cedar / sod / risk_scoring / llm_classification /
  graph_analysis / …); no enum on the platform layer.
- Soft-delete semantics: when a cartridge stops shipping a
  rule / pipeline, the sync loop sets `is_active=false` and
  stamps `removed_at`. The row stays — findings already in
  flight can still reference it. Bringing the rule back
  resurrects the same id in place via
  `ON CONFLICT ... DO UPDATE`.
- `core/policies.Manager` and `core/pipelines.Manager` own
  the reconciliation passes; each `RunSyncLoop(ctx, db,
  interval)` wraps every tick in a `pg_try_advisory_lock`
  so N backplane replicas can all tick on schedule and only
  one reconciles — same pattern as
  `orchestrator/beat`. Default cadence: 5 s.
- Read-only HTTP surface for both projections:
  - `GET /api/v0/policies` (filters: `cartridge_ref`,
    `mechanism`, `include_inactive`, `limit`, `offset`);
    `GET /api/v0/policies/:id`.
  - `GET /api/v0/pipelines` (filters: `cartridge_ref`,
    `include_inactive`, `limit`, `offset`);
    `GET /api/v0/pipelines/:id`.
  - No `POST` / `PATCH` / `DELETE`: every change lands via
    a cartridge edit picked up by the next sync tick.

#### `core/cartridges/watcher.go` — mtime-based change detector (`internal/core/cartridges/`)

- New `cartridges.Watcher` polls the cartridges root and
  reports when any tracked file's mtime, presence, or
  identity differs from the previous scan. `Run(ctx,
  interval, onChange)` seeds the state on the first tick
  (no reload) and invokes the callback on every subsequent
  diff. Failures are logged; the previous catalogue stays
  in effect. Suffix filter (`.rego`, `.meta.json`,
  `.yaml`, …) lets each consumer narrow what counts as a
  "change" for them. Default cadence: 5 s.
- Per-process reload paths wired up:
  - `orchestrator.RunCatalogWatcher` rebuilds the pipeline
    catalog in `cmd/worker` and `cmd/backplane` when
    cartridge YAML changes. The catalog itself gains
    `Catalog.Reload(provider, loader, ids)` plus internal
    `sync.RWMutex` so Get / All / Sources stay
    goroutine-safe across the swap.
  - Future mechanism-hosting processes (Cedar PDP, scan
    workers) wire their own watchers using the same helper.
- No MQ events on cartridge changes — mtime polling at 5 s
  is enough for the design baseline. PG mirror sync and
  per-process catalog reload tick independently; no
  coordination needed.

#### `engines/policy_assessment` — single engine, dispatched per mechanism (`internal/engines/policy_assessment/`)

- One engine, one dispatcher, many mechanisms — each mechanism owns
  one class-of-evaluation problem end-to-end (manifest body schema,
  backing infrastructure, native result → `policy_assessment.Output`
  translation, where Output carries a `RuleResult`).
- Mechanism index — every entry is a README contract; no Go
  implementation yet:
  - `cedar` — Cedar policies for AuthZ (RBAC + ABAC + ReBAC
    in one language). Author writes Cedar text in a sibling
    `.cedar` file; backend is `cedar-go`.
  - `sod` — Segregation of Duties; DB-backed combinatorial
    evaluator, pure Go.
  - `risk_scoring` — Signal collectors + weighted
    aggregation + threshold tiers.
  - `behavioral` — Baseline / anomaly score against a
    sliding window.
  - `llm_classification` — Prompt + retrieval + structured
    LLM response (via `core/llm`).
  - `graph_analysis` — Toxic-path / cycle / closure
    traversal.
  - `compliance_scorecard`, `quorum`, `windowed_threshold`
    — placeholders.
- Cartridge `Manifest` simplified to a mechanism-neutral
  shape: `rule_id`, `version`, `name`, `mechanism`,
  `severity`, `owner_team`, plus an open-ended `body`
  (`map[string]any`) carrying mechanism-specific fields
  (`policy_file` for cedar, `prompt_template_file` for LLM,
  weights / thresholds for risk_scoring, etc.). Platform
  layer no longer interprets body contents.
- `Manifest.BasePath` carries the absolute path of the
  `.meta.json` itself; mechanism handlers resolve their own
  sibling files (`.cedar`, `.prompt`, …) from it. The
  filesystem provider no longer requires (or knows about)
  any specific sibling extension.
- Sample Rego cartridges `sample_authz/` removed; the
  reference path for AuthZ becomes Cedar text policies once
  the `cedar` handler lands.

### Removed

- **`internal/core/opa/`** — Rego evaluator wrapper around
  `github.com/open-policy-agent/opa/v1/rego`. The
  `policy_assessment` engine targets domain-specific
  mechanisms (cedar / sod / llm / graph / …) rather than a
  generic Rego pipeline; OPA is no longer a dependency.
- **`internal/engines/auth_decisions/`** — the previous
  Rego-only PDP engine. Functionally absorbed by the future
  `cedar` mechanism + an AuthZ runtime caller.
- **`cmd/pdp/` reset to a skeleton.** The binary stays —
  it remains the SLO-isolated host for AuthZ and AuthN.
  All Rego / OPA / auth_decisions imports were stripped; it
  now boots config + PG + RabbitMQ + cartridges and serves
  `GET /healthz`. AuthZen evaluation and mechanism handlers
  land when `cedar` and the other mechanisms are
  implemented.
- **`cartridges/popular/policies/sample_authz/`** — the two
  Rego demo rules. Will be re-shipped as Cedar policies once
  the `cedar` handler lands.
- **`github.com/open-policy-agent/opa`** dropped from
  `go.mod`; `go mod tidy` removed the transitive set.

### Changed

#### Orchestrator-owned action primitives (`internal/core/orchestrator/actions/`)

- Moved `noop` package from `internal/actions/noop` to
  `internal/core/orchestrator/actions/noop`. It is not test-only —
  these are pipeline-shape primitives any cartridge may use.
- Added three new primitives:
  - `noop.fail` — deliberate handler error wrapping `ErrDeliberate`;
    replaces the template-resolver hack in `smoke.fail.yaml`.
  - `noop.constant` — returns an arbitrary JSON object verbatim;
    stubs a producer step before the real action exists.
  - `noop.emit` — publishes a domain envelope through
    `ActionContext.Events`. Falls back to the pipeline run ID for
    `correlation_id`. Non-idempotent: a retried dispatch produces
    a fresh envelope with a new `event_id`.
- `ActionContext` gains `Events events.Sink`. The runner threads it
  through; handlers that don't emit are unaffected. Composition
  root passes the sink at `runner.New`.
- `cmd/worker` now declares the events exchange on the rabbitmq
  connection and constructs an `events.NewMQ` sink — worker
  becomes a first-class producer of domain envelopes alongside
  backplane.
- `smoke.fail.yaml` rewritten to use `noop.fail` honestly instead
  of relying on an unfilled template raising at resolve time.

#### Secret contracts collapsed into the platform package (`internal/platform/secretmanagers/`)

- Removed `internal/core/secret/`. Its `Manager` / `Mutator` /
  `FullManager` interfaces and `ErrNotFound` / `ErrNotImplemented`
  sentinels moved into `internal/platform/secretmanagers/interface.go`.
- Brings secrets in line with the other platform services (`siem`,
  `storage`, `llm`) — every package holds its own contracts +
  factory + one file per backend.
- All consumers (`core/config/*`, every provider in
  `platform/secretmanagers/`, `cmd/backplane/main.go`) updated.
  Direction `core/config → platform/secretmanagers` is the
  legitimate `core → platform` lean; nothing in `platform`
  imports `core` upward.

## [0.5.0] — 2026-04-27

### Added

#### `inventory_normalize` engine — orchestrator-action transforms from lake → typed inventory (`internal/engines/inventory_normalize/`)

- Action-per-dataset model: every supported `dataset_type`
  binds to one Go action registered against the orchestrator
  action registry. Trigger is automatic via the matcher: an
  `inventory.ingest.batch_received` MQ event with
  `dataset_type=X` fires the `inventory.normalize.X` pipeline
  with `batch_id`, `source`, `lake_ref` plumbed in through
  `args_from_payload`. No YAML cartridge schema, no separate
  normalize_runs audit table — orchestrator pipeline_runs
  already records the run lifecycle.
- `account` action: `dataset_type=account` → `accounts`
  upsert keyed by `(application_id, username)`. Carries
  `display_name`, `email`, `is_active`, `is_privileged`,
  `mfa_enabled`, `status`, plus open-ended `attrs` jsonb.
- `employee` action: `dataset_type=employee` → `persons` +
  `employments` + EAV attribute sidecars. One incoming
  record can carry multiple employment periods via
  `payload.employments[]`; each period becomes its own
  Employment row keyed by `(person_id, code, start_date)`.
  `code` derives from `end_date` (`active` if null, else
  `former`). Org-unit linkage resolves a contract-level
  `org_unit_id` first, then falls back to `org_unit_name`
  via display-name lookup; the result is a typed FK on the
  Employment row plus the original name preserved in
  `employment_attributes` when the FK didn't resolve.
- `orgunit` action: `dataset_type=orgunit` → `org_units`
  tree. Walks the contract's `children[]` top-down,
  upserting each node keyed by `external_id` with
  `RETURNING id`, then threads the resolved id down as
  `parent_id` for the next level. Idempotent across
  re-ingests.
- `access_grant_record` action: `dataset_type=access_grant_record`
  → `capability_grants` projection. Per record, resolves
  the account via `(application_id, username)` lookup
  (orphan grants — username with no matching account —
  bump `unresolved_acct` and skip), then walks every
  active `capability_mappings` rule. The projector is a
  pure function: filter by `(application_id, action_slug)`,
  match resource via XOR over
  `(resource_id, resource_kind, resource_path_glob)`,
  resolve scope value, upsert the resulting Grant.
- `resource_external_id` scope-source kind: the projector's
  `resolveScopeValue` gained a fourth discriminator that
  pulls the resource external_id straight off the grant
  record — the common case for "scope IS the thing"
  rules (AD `group_member` → group SID, ACL
  `file_access` → share id, SAP `role_assignment` → role
  code). No lake lookup needed; the value is already on
  the projector input.

#### Inventory model: identity + access pillars

- `persons` slice gains `AttributeLookup` — narrow port
  for cross-app determinator matching (resolves a person
  by `(key, value)` pairs across the `person_attributes`
  EAV sidecar).
- `employments` slice — per-person work-history rows.
  Natural key `(person_id, code, start_date)` plus
  `code='active'` partial unique index that enforces "at
  most one active period per person." `employment_attributes`
  is the EAV sidecar for per-period scalars (`title_id`,
  `title_name`, `org_unit_name` fallback).
- `employment_record_matches` slice — lineage table tying
  one upstream `(source, external_id, period_start_date)`
  triple to one Employment. The `period_start_date` in
  the unique key is what lets the same HRIS record carry
  multiple historical periods without colliding.
- `employee_provider_mappings` slice — per-application
  rules indexing which payload keys feed Person /
  Employment fields. Carries `IsDeterminator` so the
  resolver knows which keys to use for cross-application
  identity resolution vs which to merely upsert as
  attributes.
- `org_units` slice — tree-shaped org structure with
  recursive `parent_id`. Adds `display_name` and
  `is_active` columns. `Lookup` port exposes both stable
  (`GetIDByExternalID`) and fallback (`GetIDByDisplayName`)
  paths for downstream actions.
- `accounts` slice — provider user-mailbox inventory.
  Natural key `(application_id, username)`. `Lookup` port
  fronts the access-projection path. Account → principal
  matching is deliberately deferred to a separate engine.
- `capabilities`, `capability_scope_keys`,
  `capability_mappings`, `capability_grants` slices —
  the access-projection vocabulary and storage. Mappings
  are admin-managed rules (`scope_value_source` is a
  discriminated-union JSONB); grants are the projected
  `(account, capability, scope_key, scope_value)` tuples
  that downstream UIs / detection / certification consume.

#### `inventory_ingest` engine — REST + MQ entrypoint to the data lake (`internal/engines/inventory_ingest/`)

- Atomic responsibility: accept a batch of raw records,
  hash them, anti-join against what the lake already
  knows, write only the changed ones to JSONL, persist a
  metadata row, emit an event. No normalisation, no
  per-entity reasoning. Two transports share the same
  service: REST `POST /api/v0/ingest` for synchronous
  callers with batches in memory, and a separate
  `cmd/ingester` binary that consumes one-record-per-message
  AMQP traffic, windows by `(source, dataset_type,
  correlation_id)`, and calls Process per window.
- `inventory_ingest_batches` table — one row per accepted
  batch with `source`, `dataset_type`, item count,
  `lake_ref`, status (`pending` → `stored` / `failed`),
  per-record counts (`received`, `written`, `skipped`,
  `new`, `changed`), error, `received_at`,
  `completed_at`.
- DuckDB-driven hash anti-join (`internal/platform/storage/
  file_antijoin.go`) reads existing batch JSONL on disk
  and compares SHA-256 of canonical-JSON payloads — same
  external_id with same hash is a no-op, same external_id
  with different hash is a `changed`, fresh external_id
  is `new`.
- Events: `inventory.ingest.batch_received` on success
  (carries `batch_id`, `source`, `dataset_type`,
  `lake_ref`); `inventory.ingest.batch_failed` on lake
  write error. The orchestrator matcher pipes these into
  the dataset-specific normalize pipelines.
- REST surface: `POST /ingest`, `GET /ingest/batches`,
  `GET /ingest/batches/:id`. 50 000-record cap, payload
  stored as `[]map[string]any`, 502 on lake-write
  failure so the client can distinguish bad envelopes
  from unreachable storage.

#### `inventory_discover` engine — pull-side entrypoint for raw inventory data (`internal/engines/inventory_discover/`)

- Active-side counterpart to `inventory_ingest`. Instead of
  waiting for a push, asks a registered connector instance
  to produce a fresh snapshot via the existing AMQP RPC
  channel, then routes the records through the ingest
  engine so the lake-write path stays single-source.
- `inventory_discover_runs` table — one row per Fetch call
  with `connector_instance_id`, `operation`, `dataset_type`,
  lifecycle (`running` → `completed` / `failed`),
  `ingest_batch_id` link, item count, error, timestamps.
- REST surface under `/api/v0/discover/runs`: `POST` to
  trigger a fetch synchronously (envelope validation +
  RPC + ingest in one HTTP roundtrip); `GET` list paginated
  by `started_at DESC`; `GET /:id` for a single run.
  Connector / ingest failures return 502 with the run
  marked failed; envelope errors return 400.
- Reuses the connectors RPCClient unchanged: connectors
  may reply inline or via `result_storage_ref`, and the
  RPC client resolves either shape into a uniform record
  list before discover sees it.
- Events: `inventory.discover.run.started` (on Insert),
  `inventory.discover.run.completed` (on success, includes
  `ingest_batch_id`), `inventory.discover.run.failed` (on
  any failure). Normalize subscribes to
  `inventory.ingest.batch_received`, NOT to these — push
  and pull paths produce one canonical "new batch" event.
- Composition root wires a thin `discoverConnectorAdapter`
  so the engine package has no direct dependency on the
  `integrations/connectors` API surface.

#### Platform / infra

- `internal/transports/ingest_mq` — durable AMQP ingest
  consumer that connects the `cmd/ingester` binary to
  `inventory_ingest.Process`. Per-window aggregation
  (`source`, `dataset_type`, `correlation_id`) batches
  one-record-per-message traffic into single Service
  calls so the lake-write path stays one path.
- `internal/platform/storage/file_antijoin.go` — DuckDB
  scan over batch JSONL with SHA-256 hashing of canonical
  payload JSON. Powers the ingest path's "only write
  changed records" semantic.
- Default lake and SIEM-log paths now live one level
  above each binary's cwd (`../.lake` and
  `../.logs/aurelion.log.jsonl`). Lake and event stream
  are monorepo-wide artifacts, not subrepo-local clutter.
- Six migrations land for the new tables and columns:
  `inventory_ingest`, `inventory_discover`, `accounts`,
  `capability_model` (capabilities + scope_keys +
  mappings + grants), `employee_normalize` (persons +
  employments + matches + provider_mappings),
  `org_units_normalize` (`display_name`, `is_active`).
- `cmd/ingester` — the second runtime binary. Claims
  `AURELION_INGESTER_INSTANCE_ID`, opens N worker
  goroutines (`AURELION_INGESTER_SLOTS`), each consuming
  off the same durable queue with prefetch=1 for fair
  cross-replica distribution.

## [0.4.0] — 2026-04-08

### Added

#### Worker slot registry + `/workers` endpoint (`internal/core/orchestrator/runner/`, `internal/core/orchestrator/routes_workers.go`)

- New `worker_slots` table — one row per live runner slot,
  upserted on slot start, refreshed by a dedicated 5 s
  heartbeat goroutine, deleted on graceful shutdown. The
  `/workers` endpoint reads this registry directly (not
  derived from `pipeline_runs`), so idle slots are visible
  alongside busy ones — derived-from-runs view never showed
  idle workers and that was the gap.
- `WorkerStaleThreshold = 15 s` (3× heartbeat interval)
  filters rows whose heartbeat is older — a crashed process
  disappears within one threshold window.
- Readonly process tags via `AURELION_WORKER_TAGS=gpu,llm,…`
  env var. Worker startup parses the CSV (trim + dedupe),
  shares the same set across every slot of the process, and
  upserts into `worker_slots.tags TEXT[]`. Purely
  informational for now — surfaced in the Studio overview
  panel as chips next to the PID header.
- `GET /api/v0/workers` returns the registry joined with
  per-`worker_id` active-run aggregates (count, earliest
  start, representative current run + pipeline) so the
  Studio overview can render busy/idle status + drill into
  the currently-held run without N+1 lookups.

#### Orchestrator MQ matcher (`internal/core/orchestrator/matcher/`)

- Async RabbitMQ consumer that drives two effects per delivery on
  `aurelion.events`:
  1. Waiter resolution: every wait_for_event step parked in
     `pipeline_event_waiters` whose `match` JSONB is contained in the
     incoming payload (`match <@ payload`) is resolved via the same
     `Service.ResolveEventWaiter` the HITL endpoint uses, so the
     parked run wakes up and the runner re-claims it.
  2. MQ-trigger firing: every pipeline definition with a
     `type: mq` trigger whose `routing_key` matches the delivery AND
     whose `match` predicate is contained in the payload spawns a
     fresh run via `Service.CreateRun(TriggerMQ)`. The partial-UNIQUE
     idempotency index plus `content_hash` dedupe automatically
     squashes RabbitMQ at-least-once redeliveries — re-firing the
     same event for the same in-flight run returns the existing row.
- Effects (1) and (2) run in **independent transactions** so a
  failure in one cannot roll the other back.
- Cluster-wide single-active: matcher holds a session-level
  `pg_advisory_lock` (key `0x4155_5245_4C4D_4154` = "AURELMAT") on a
  dedicated PG connection. Siblings that cannot acquire become warm
  standbys retrying every second.
- New bootstrap settings:
  `RabbitMQ.MatcherQueue` (default `aurelion.orchestrator.matcher`) —
  the durable queue the matcher binds to `aurelion.events` with
  catch-all routing key.

#### Orchestrator Beat (`internal/core/orchestrator/beat/`)

- Periodic scheduler + waiter timeout sweeper, ticking every 10 s.
- Per-tick `pg_try_advisory_lock` (key `0x4155_5245_4C42_4541` =
  "AURELBEA7") so several backplane replicas can run the goroutine
  without double-firing schedules.
- `PreviousFirePoint(now, cron, every)` returns the most recent
  fire-point of a schedule. `every` uses an epoch-anchored floor for
  determinism across restarts; `cron` is parsed by
  `robfig/cron/v3`. `Service.IsScheduleAlreadyFired` dedupes within
  the cron window using a count over `pipeline_runs` filtered by
  `trigger_source=schedule` AND `created_at >= fire_point`.
- Each tick also walks `pipeline_event_waiters` for `expires_at < now`
  and transitions the parked step + run from `awaiting_event` →
  `failed_timeout` via the new `Service.ExpireEventWaiter`
  (`Repository.ScheduleAlreadyFired` is the matching new repo method).
- Launched as a goroutine from `cmd/backplane`; safe to run in every
  replica thanks to the advisory lock.

#### Orchestrator runner + run-mutating REST surface (`internal/core/orchestrator/runner/`, `internal/core/orchestrator/routes_runs.go`, `cmd/worker/`)

- `runner.Runner` is the PG-claim work loop driver. Each instance owns
  one slot inside `cmd/worker`; the loop reclaims stale runs at the
  head of every tick, claims one pending run via the Service's
  `SELECT … FOR UPDATE SKIP LOCKED` + guarded UPDATE, then drives every
  step. Three-transaction-per-step protocol: Tx A claims, Tx B inserts
  the StepRun (committed so failure transactions can see it), Tx C
  runs the action and commits the success transition atomically. On
  action error a fresh Tx D writes step + run failure.
- Heartbeat goroutine refreshes `pipeline_runs.last_heartbeat_at`
  every 3 s and watches for a status flip to `cancelling`; when it
  spots one it cancels the action's context so the handler unwinds
  cleanly, after which the run is marked `cancelled`.
- Resume on re-claim: the runner loads every prior `completed` step
  row before executing the loop and skips steps already done. This
  closes the loop with `wait_for_event` parking — once a waiter is
  resolved, the worker re-claims the run and continues from the next
  step instead of re-running already-done work (which would otherwise
  hit `uq_step_runs_run_step_attempt`).
- Mutating REST surface under `/api/v0`:
  - `POST /pipelines/{name}/runs` — create a run; 201 on fresh insert,
    200 on idempotency dedupe.
  - `GET /pipelines/{name}/runs` — list runs for one pipeline.
  - `GET /pipelines/runs` — global list with `?pipeline=`, `?status=`,
    `?limit=`, `?offset=` filters.
  - `GET /pipelines/runs/{id}` — detail + ordered steps.
  - `GET /pipelines/runs/{id}/steps` — every step attempt for one run.
  - `GET /pipelines/runs/{id}/steps/{step}` — latest attempt for a
    named step.
  - `POST /pipelines/runs/{id}/cancel` — synchronous for pending /
    awaiting_event runs, asynchronous (`cancelling`) for running ones.
  - `POST /pipelines/runs/{id}/retry` — terminal-only.
  - **`POST /pipelines/runs/{id}/steps/{step}/resolve`** — the HITL
    endpoint. An operator passes `{payload: {…}}`; the same
    `Service.ResolveEventWaiter` the matcher will use later marks the
    step complete, deletes the waiter, and re-activates the run.
- `cmd/worker` is now a real runner-bootstrap process: it boots the
  same composition root as `cmd/backplane` (secrets → postgres →
  cartridges → action registry → catalog), spawns
  `AURELION_WORKER_SLOTS` goroutines (default 4), and waits up to 60 s
  for them to drain on SIGINT/SIGTERM.

#### Pipeline discovery + read-only REST surface (`internal/core/orchestrator/`)

- `orchestrator.Catalog` is the immutable in-memory snapshot of every
  pipeline definition discovered at startup. `LoadFromCartridges`
  iterates the configured cartridge ids (or every cartridge the
  provider knows about when the list is empty) and feeds each
  `<cartridge>/pipelines/` directory through the loader. Duplicate
  pipeline names across cartridges fail boot fast.
- `BuildMergedSchema` deep-copies the embedded grammar and injects
  per-action arg / result schemas under
  `$defs.action_args["<engine>.<action>"]` and
  `$defs.action_results[…]`. Merge is purely additive — existing
  schema entries are preserved.
- `BuildActionCatalogue` enumerates every registered action with its
  idempotent flag and both schemas; consumed by `GET /api/v0/actions`.
- New read-only REST surface:
  - `GET /api/v0/pipelines` — sorted summary list.
  - `GET /api/v0/pipelines/{name}` — full definition.
  - `GET /api/v0/actions` — registered action catalogue.
  - `GET /.well-known/pipeline-schema.json` — merged JSON Schema for
    the VSCode YAML completion in aurelion-engineering-studio.
- Composition root wires the catalog after `cartridges.Provider` and
  before `webserver`. Action-ref validation is intentionally OFF
  (`loader.Loader.Actions = nil`) — flip it on once the engine
  packages register their actions.

#### Orchestrator state tables + Service (`internal/core/orchestrator/`)

- Migration `20260530090000_orchestrator` creates the three pipeline
  state tables — `pipeline_runs`, `step_runs`, `pipeline_event_waiters`
  — plus four PG enum types
  (`pipeline_run_status`, `step_run_status`, `pipeline_event_waiter_status`,
  `pipeline_trigger_source`). Partial UNIQUE index
  `uq_pipeline_runs_inflight_idempotency` blocks duplicate in-flight runs
  for the same (pipeline_name, pipeline_version, content_hash) while
  retries (retry_of_run_id NOT NULL) and terminal rows bypass.
- `orchestrator.Service` is the sole writer to all three tables.
  Every status-changing UPDATE WHERE-guards on the expected source
  status; a 0-rowcount triggers refresh-and-branch logic rather than a
  silent retry. The full lifecycle: `CreateRun` with
  partial-UNIQUE dedupe + retry-of bypass, `CreateRetry` (terminal-only
  guard), `ClaimPendingRun` via `SELECT … FOR UPDATE SKIP LOCKED` +
  guarded `pending → running` UPDATE, `RefreshHeartbeat` /
  `ReclaimStaleRun` / `ListStaleRunIDs` (10 s hard-coded threshold),
  the `pending/awaiting_event/running` cancel branches with the
  cancel-vs-complete race silently transitioning to `cancelled`,
  step lifecycle (`CreateStepRun`, `MarkStepSucceeded`,
  `MarkStepFailed`, `MarkStepAwaitingEvent`), and the shared
  `ResolveEventWaiter` consumed by both the matcher and the HITL
  `POST /pipelines/runs/{id}/steps/{step}/resolve` endpoint.
- `Repository` interface keeps Service decoupled from bun for unit
  tests. `BunRepository` ships the production implementation;
  `memRepo` in tests covers idempotency dedupe, retry guards, all
  three cancel branches, complete-vs-cancelling race, waiter resolve
  + run re-activation, and oldest-first claim ordering.

#### Action registry + `noop` actions (`internal/core/orchestrator/registry/`, `internal/actions/noop/`)

- Generic in-memory action registry keyed by `(engine, action)`. Engines
  call `registry.Register[A, R](r, engine, action, idempotent, h)` at
  composition time. Args / result JSON Schemas are derived
  automatically from the handler's input / output struct definitions
  via `invopop/jsonschema`, then compiled with
  `santhosh-tekuri/jsonschema` for runtime validation.
- `Registry.Dispatch` does the full pipeline: args-schema validation →
  JSON-roundtrip into the handler's struct → handler invocation →
  result-schema validation → struct-to-map for storage. The runner
  (Step 6) is the only caller.
- `Registry.Has` implements `loader.ActionLookup` so Step 5's discovery
  step can flip on action-ref validation in the YAML loader.
- `internal/actions/noop` ships two trivial smoke actions —
  `noop.echo` and `noop.sleep` (bounded to 60 s; respects context
  cancellation) — used by the integration test harness and by the
  default smoke pipeline.

#### Pipeline grammar + loader (`internal/core/orchestrator/{grammar,loader}/`)

- Embedded JSON Schema 2020-12 grammar for pipeline YAML
  (`grammar/schema.json`) — the single source of truth for both the
  loader and the well-known endpoint (Step 5). `runs` is reserved as a
  pipeline name to avoid collision with the
  `/api/v0/pipelines/runs/...` route family.
- `loader.Loader` reads YAML, validates against the embedded grammar,
  then runs fail-fast checks: requires order (no forward / self /
  unknown deps), templating (`${args.X}` against declared properties
  and `${steps.S.result.X}` against the transitive requires closure),
  triggers (at most one schedule, mq `args_from_payload` keys +
  values shape).
- `LoadFile` / `LoadDir` / `LoadMany` cover single-file, directory,
  and multi-source loading. Each loaded definition carries an
  immutable `content_hash` = sha256 of canonicalised JSON so the
  runner can detect args drift.
- Optional `ActionLookup` hook (no-op by default; wired to the
  registry on Step 3) lets the loader reject step `(engine, action)`
  refs that aren't registered. Smoke-test passes for every YAML
  currently shipped in `cartridges/journey/pipelines/`.

#### Cartridges provider (`internal/core/cartridges/`)

- Source-agnostic provider for the external cartridges bundle that
  lives outside the backplane git repo (default path: `../cartridges`,
  overridable via `AURELION_CARTRIDGES_ROOT` env or the `cartridges`
  bootstrap secret). A cartridge is a directory containing
  `pipelines/*.yaml` and `policies/<bucket>/<rule>.meta.json` +
  `<rule>.rego` files. The provider only enumerates ids and exposes
  files on disk — it knows nothing about pipeline grammar or rego
  semantics.
- `Provider` interface (`List`, `Materialize`, `Policies`, `Pipelines`)
  plus `Manifest` projection of one `.meta.json` sidecar. `Factory`
  registers named provider constructors mirroring `storage.Factory` /
  `siem.Factory`. `FilesystemProvider` is the only registered source
  today; git / OCI / zip drop in next to it without touching consumers.
- Read-only REST surface under `/api/v0/cartridges`:
  - `GET /cartridges` — list every cartridge id with pipeline / policy
    counts.
  - `GET /cartridges/{id}` — detail with materialized root path.
  - `GET /cartridges/{id}/policies` — list of `Manifest` records.
  - `GET /cartridges/{id}/pipelines` — list of pipeline YAML files
    (filename + absolute path).
- `config.Cartridges` bootstrap section with sane defaults; existing
  deployments without a `cartridges` secret continue to boot.

## [0.3.0] — 2026-03-30

### Added

#### Inventory layer (`internal/inventory/`)

- New `inventory/` layer between `platform/` and `engines/` for the
  core domain entities Aurelion governs. Two foundational shapes:
  - **Employment, not Employee.** A single human can hold several
    concurrent or sequential masks at the same legal entity (e.g.
    full-time developer + part-time QA), each with its own org unit,
    manager, and access posture. Each mask is a row in
    `employments`; the canonical human is a `persons` row. Employment
    state is `Employment.code` — a tenant-defined free-text label
    (`active`, `probation`, `maternity_leave`, `notice_period`,
    `sabbatical`, …) so every company can label their working states
    in their own vocabulary without the platform pretending otherwise.
  - **Principal as the unified identity row.** `Principal` is the
    canonical IAM term and the single point where access decisions
    land: it points at one body (employment / workload / customer) via
    partial FK columns and carries two orthogonal axes — `status`
    (lifecycle posture) and `is_locked` (operational/admin access
    lock). `is_locked` lives ONLY here; no employment / workload /
    customer table carries its own lock column. Locking any kind of
    identity is one and the same operation:
    `POST /principals/:id/lock`.
- `inventory/shared/` — vocabulary constants: `PrincipalKind`
  (`employment`, `workload`, `customer`), kind-specific status enums
  (`WorkloadStatus`, `CustomerStatus`; employment status is free
  text), `CustomerTenantRole`, `CustomerPlanTier`, plus the
  routing-key catalog for every event the inventory layer emits.

#### Slice — persons

- `Person` domain entity with `(id, external_id, full_name)`, unique
  on `external_id`, plus `PersonAttribute` 1→N (cascade) with unique
  `(person_id, key)` — stable per-human attributes (name, primary
  email, phone).
- REST surface under `/api/v0/persons`: list (paginated), create,
  get by id, bulk upsert (cap 500), list/add/remove attributes.
- Events: `inventory.person.{created, bulk_upserted,
  attribute_added, attribute_removed}`.

#### Slice — org_units

- `OrgUnit` self-referencing tree with `external_id`, `name`,
  `parent_id` (SET NULL), `description`, `is_internal`, `created_at`,
  `updated_at`. Internal hierarchy (seeded by deployment) and external
  hierarchies (synced via REST) coexist.
- Service enforces the `is_internal` invariant in code (no SQL
  trigger): API-created nodes are external, internal rows reject
  patch/delete, an external child may not attach to an internal parent.
- REST under `/api/v0/org-units`: list, create, bulk upsert with
  two-pass parent resolution by `parent_external_id`, get, patch,
  delete.
- Events: `inventory.org_unit.{created, updated, deleted,
  bulk_upserted}`.

#### Slice — employments

- `Employment` is a period of work for a single Person: `id`,
  `person_id` (FK CASCADE), `code` (free text, varchar 64),
  `start_date`, `end_date` (nullable = open), `org_unit_id` (SET NULL),
  `description`, timestamps. Partial unique index
  `WHERE end_date IS NULL` for active-employment lookups.
- `EmploymentAttribute` 1→N — period-specific tags (job_title,
  manager_external_id, headcount allocation). Stable per-human
  attributes live on PersonAttribute instead.
- REST surface under `/api/v0/employments`: list, create (with
  arbitrary code), bulk upsert (resolves person/org_unit by
  external_id), get, aggregate patch with `changes`-event, `POST
  /employments/:id/end` (sets end_date and emits ended), list/add/
  remove attributes; plus person-scoped listings under
  `/api/v0/persons/:personID/employments(/active)`.
- Code transitions trigger Principal status recompute via a
  cross-slice adapter; ended employments do the same so a terminated
  mask becomes inactive on its Principal.
- Events: `inventory.employment.{created, updated, ended,
  bulk_upserted, attribute_added, attribute_removed}`.

#### Slice — workloads

- `Workload` is a non-human identity body (service accounts, machine
  identities): id, external_id, name, description,
  `owner_employment_id` (SET NULL — owned by a specific Employment
  mask, not the human, so a workload tied to the developer mask goes
  with the developer mask), `application_id` (SET NULL),
  `WorkloadAttribute`. No is_locked column — that's on Principal.
- REST under `/api/v0/workloads`: list, create, bulk upsert, get,
  patch (no expire endpoint — locking goes through Principal), list/
  add/remove attributes.
- Events: `inventory.workload.{created, updated, bulk_upserted,
  attribute_added, attribute_removed}`.

#### Slice — customers

- `Customer` end-user body: id, external_id, email_verified,
  tenant_id, tenant_role (`admin|member|viewer`), plan_tier
  (`free|basic|pro|enterprise`), mfa_enabled, description,
  timestamps. `CustomerAttribute` 1→N with its own timestamps. No
  is_locked column — that's on Principal.
- Strict 3-field PATCH (email_verified, mfa_enabled, plan_tier).
  PATCH emits a single `updated` event listing the sorted set of
  changed field names. email_verified transitions trigger Principal
  status recompute.
- REST under `/api/v0/customers`: list, create, bulk upsert, get,
  patch, list/add/remove attributes.
- Events: `inventory.customer.{created, updated, bulk_upserted,
  attribute_added, attribute_removed}`.

#### Slice — employee_records (records, attribute mappings, matches, resolver)

- `EmployeeRecord` source-side row keyed on `(application_id,
  external_id)`, with cascading `EmployeeRecordAttribute`.
- `EmployeeProviderAttributeMapping` — per-application mapping from
  a record source key to a **canonical Person attribute key**
  (`person_key`), with `is_determinator` (drives resolver lookup) and
  `allow_upstream` (peer-record traversal edge). Unique on
  `(application_id, employee_record_key)`.
- `EmployeeRecordMatch` — 1:1 with EmployeeRecord, binding a record
  to a canonical **(Person, Employment)** pair plus a flag for
  whether the bridge was a direct determinator or upstream peer.
- REST under `/api/v0/employee-records`: list, create, bulk upsert
  (application referenced by `application_code`), get, list/add/
  remove attributes, manual match management
  (`GET/PUT/DELETE /employee-records/:id/match`), automated resolve
  (`POST /employee-records/:id/resolve`). Mapping CRUD lives under
  `/api/v0/applications/:appID/employee-record-mappings` and
  `/api/v0/employee-record-mappings/:id`.
- Resolver (`resolver.go`) two-pass matching:
  - Pass 1 — direct determinator (ANY-match). For each
    `is_determinator=true` mapping whose source key is present, look
    up a Person by `(person_key, value)`; if none exists, materialise
    a fresh Person seeded with the determinator attribute AND a fresh
    Employment (`code='active'`, `start_date=today`, no end_date) as
    the mask the record binds to.
  - For an existing Person, the resolver picks the first currently-
    active Employment as the binding mask
    (`PrimaryEmploymentForPerson`).
  - Pass 2 — upstream peer traversal: walk peer records sharing a
    `(key, value)` under an `allow_upstream=true` mapping, recurse
    with a visited-set to guard cycles.
  - Non-determinator mapped attributes propagate to the canonical
    Person on every successful match.
- The resolver itself never writes EmployeeRecordMatch — the service
  does, then emits
  `inventory.employee_record.{matched, unmatched}`.
- Events: `inventory.employee_record.{created, bulk_upserted,
  attribute_added, attribute_removed, matched, unmatched}`.

#### Slice — principals

- `Principal` polymorphic identity row over Employment / Workload /
  Customer with a `kind` discriminator, three partial FK columns
  (`principal_employment_id`, `principal_workload_id`,
  `principal_customer_id`), kind-specific `status` vocabulary,
  `is_locked` boolean, and `(kind, external_id)` uniqueness.
- Check constraints in the migration: exactly one `principal_*_id`
  set, `kind` ↔ matching FK, `status` ∈ kind vocabulary (employment
  status accepts any non-empty 64-char string; workload + customer
  bound to their universal vocabularies). Partial unique indexes on
  each `principal_*_id` enforce 1:1 body binding.
- `status_derivation.go` derives lifecycle status from current body
  state:
  - employment → `Employment.code` verbatim (or `terminated` when
    the row is gone)
  - workload   → `active` when the row exists, `expired` otherwise
  - customer   → `active` when email_verified, `registered` otherwise
  Lock is intentionally NOT part of derivation; it is a separate axis
  set explicitly via `POST /principals/:id/lock`.
- `RecomputeForBody(kind, bodyID)` is the cross-slice entry point:
  employments / customers call it on lifecycle / verification changes;
  it diffs current vs derived status and writes-back + emits
  `inventory.principal.status_recomputed` only on actual change.
- REST under `/api/v0/principals`: list, create (with derive-on-omit),
  get, `POST /:id/lock` (with optional reason), `POST /:id/unlock`.
  Lock/unlock are idempotent: re-locking an already-locked principal
  emits no event.
- Events: `inventory.principal.{created, status_recomputed, locked,
  unlocked}`.

#### Migrations

- Seven new bun migrations applied as a single group: `persons`,
  `org_units`, `employments` (`person_id`, `code`, `start_date`,
  `end_date`, partial index on active rows), `workloads`
  (`owner_employment_id`), `customers`, `employee_records` (+ record
  attribute / provider attribute mapping with `person_key` / 1:1
  match table with `person_id + employment_id`), `principals` (+
  `principal_attributes`, full check-constraint set, `is_locked`
  column, partial unique indexes on each body column).
- Eighth migration backfills `created_at` / `updated_at` columns on
  `persons` and `workloads` (DEFAULT NOW()) plus
  `(updated_at DESC)` indexes so paginated lists are stably ordered
  newest-first.

#### Additional endpoints

- `GET /api/v0/employee-record-matches` — returns every
  `EmployeeRecordMatch` row in one shot so clients can enrich a
  records list with its resolved (person, employment) without N+1
  per-record lookups.
- `GET /api/v0/principals/:id/attributes` — exposes the existing
  `principal_attributes` table (the row-level cross-body tagging) over
  REST, mirroring the persons / employments / workloads attribute
  surfaces.

### Changed

- `cmd/backplane/main.go` — composition root wires eight inventory
  slices end-to-end with cross-slice adapters that keep each slice
  decoupled:
  - `persons.Service`, `org_units.Service`, `employments.Service`,
    `workloads.Service`, `customers.Service`,
    `employee_records.Service` + `Resolver`, `principals.Service`.
  - Adapters bridge persons ↔ employments, org_units ↔ employments,
    applications ↔ workloads/employee_records, employments ↔
    workloads (owner-checks) and employee_records (employment
    membership), employments/customers ↔ principals (status
    recompute), and the employee_records resolver to a composed
    persons + employments API (the resolver materialises Person +
    Employment in one shot when no canonical row exists yet).
  - All inventory routes mounted under `/api/v0`.
- `internal/inventory/` replaces the previous empty
  `internal/domain/.gitkeep` placeholder.
- Persons / workloads / customers / principals List repositories now
  sort by `(updated_at DESC, id ASC)` instead of `external_id ASC`,
  so paginated UIs see the freshest rows first with stable
  tiebreaking. Other slices keep their previous orderings.
- Persons and Workloads gain `created_at` / `updated_at` columns and
  their services stamp `now()` on Create / Patch / BulkUpsert paths
  (workloads also propagate `updated_at` through the conflict upsert
  set).

## [0.2.0] — 2026-03-17

### Added

#### Integrations layer (`internal/integrations/`)

- New `integrations/` layer between `platform/` and `engines/` for the
  catalog of governed systems and the runtime registry of adapters that
  serve them.
- `integrations/applications/` — `Application` domain entity (bun model
  on Postgres) with CRUD service, partial-patch payloads, REST handlers
  under `/api/v0/applications`, decommission flow that emits
  `inventory.application.decommissioned`, and a matching helper that
  surfaces eligible connectors for an application's required tag set.
- `integrations/connectors/` — `ConnectorInstance` registry,
  `CapabilityDescriptor` (operations, status transitions, supported
  fact kinds, account-disable cascades), pure tag-set `Selector`,
  `RegistrationConsumer` (durable topic consumer for self-registration
  and heartbeat messages), and REST handlers under
  `/api/v0/connector-instances`. Online window: 2 minutes; stale
  cutoff: 24 hours.
- Connector-specific `RPCClient` over the generic AMQP request/reply
  primitive: encodes the connector command shape (correlation_id,
  reply_exchange / reply_routing_key, operation, payload, optional
  trace fields, `result_storage_requested`); decodes the response
  envelope; handles non-ok status as typed `*ErrRPCStatus`; pulls large
  results out of the data lake via a `LakeReader` adapter when the
  remote peer returns `result_storage_ref`.

#### Core additions (`internal/core/`)

- `core/correlation/` — `X-Correlation-ID` carrier on `context.Context`
  with `WithID` / `ID` / `Ensure` helpers, so service code can stamp
  events / log entries / RPC calls with one trace id.
- `core/webserver/` — `X-Correlation-ID` HTTP middleware: echoes the
  header when present, generates a fresh UUID v4 otherwise, attaches
  to the request context, propagates into slog access logs.
- `core/rabbitmq/rpc_client.go` — generic AMQP request/reply primitive.
  Opens its own dedicated channel on the shared `*amqp.Connection`,
  declares the responses exchange and a private exclusive auto-delete
  reply queue, correlates outgoing publishes with incoming replies by
  `correlation_id`, surfaces explicit timeouts (default 60 s), and
  exposes `ReplyTarget()` so protocol wrappers can encode the reply
  target into the command body when the wire shape requires it.

#### Migration tooling

- `internal/migrations/` — central bun migration registry
  (`migrations.Migrations`). Schemas land as raw SQL inside Go
  migration files so future model edits do not retroactively change
  historical migrations.
- Initial migrations: `applications` and `connector_instances` tables
  with their full column shape, indexes, and unique constraints.
- `cmd/migrate/` — stand-alone runner with `init` / `up` / `down` /
  `status` commands. Reuses the same secret store as backplane.
- Makefile targets: `migrate-init`, `migrate-up`, `migrate-down`,
  `migrate-status`.

### Changed

- `cmd/backplane/main.go` — composition root now wires the
  integrations layer end-to-end: applications + connectors
  repositories, the connector RPC client, the registration consumer
  goroutine, the `/api/v0` router group, and the cross-slice
  `applications.MatchingProvider` adapter.
- `internal/core/config/rabbitmq.go` — adds
  `connector_registration_exchange` (default `aurelion.connectors.registry`)
  and `connector_registration_queue` (default `aurelion.connectors.registration`).
- `internal/core/webserver/webserver.go` — installs the
  correlation-id middleware and threads `correlation_id` into every
  access-log line.

### Fixed

- `integrations/applications/Repository.List` and
  `integrations/connectors/Repository.{List,ListOnline}` return a
  non-nil empty slice on empty result sets so JSON encoders emit `[]`
  instead of `null` — clients that pin to array shape (typed
  `ApplicationFromApi[]` / `ConnectorInstanceFromApi[]`) no longer
  crash on first refresh of an empty registry.

## [0.1.0] — 2026-03-13

Initial bootstrap skeleton of `aurelion-backplane`: a single-process Go
backend covering API, persistence, messaging, audit log delivery, and
orchestrator scaffolding.

### Added

#### Project

- Go 1.26 module `github.com/aurelion-solutions/backplane`.
- `LICENSE` (BUSL-1.1) and `CLA.md` carried over from the Aurelion
  trunk; SPDX headers on every Go file.
- `.env.example`, `.secrets.example.json`, `.gitignore`, `Makefile`,
  top-level `README.md` with layout and dependency-direction rules.
- File-based `.secrets.json` stores native JSON objects per key —
  hand-editable, no escaped strings.

#### Core layer (`internal/core/`)

- `config/` — `Settings` aggregate with one file per section
  (`postgres.go`, `rabbitmq.go`, `app.go`), pure value types and a
  central `loader.go` with `decodeRequired` / `decodeOptional` helpers.
- `secret/` — `Manager` (read-only), `Mutator` (write), and
  `FullManager` (union) contracts; `ErrNotFound`, `ErrNotImplemented`.
- `logger/` — `slog.JSONHandler` factory with string-level parsing.
- `postgres/` — `bun.DB` factory with pgdriver pool, fail-fast `Ping`.
- `rabbitmq/` — connection + channel factory, typed `Exchange{Name, Type}`
  declarations (`Topic` / `Direct` / `Fanout` / `Headers` constants);
  generic `Consume` helper that declares queue, binds keys, and
  dispatches deliveries to a callback with ack/nack semantics.
- `webserver/` — `echo.Echo` factory with recover, request-id, CORS
  middleware, slog access log, and `/healthz`.
- `events/` — domain `Envelope` schema with `<domain>.<entity>.<operation>`
  routing-key grammar, `ParticipantKind`, `NewEnvelope` / `NewRoot` /
  `NewDownstream` constructors with validation; `Sink` interface, MQ
  publisher, and `Tee` fan-out helper.

#### Platform layer (`internal/platform/`)

- `secretmanagers/` — `Factory` registry, `File` provider with
  live-read + atomic temp/rename writes, `Stub` base, and stubs for
  `Vault`, `OpenBao`, `Akeyless`, `Conjur`.
- `siem/` — structured audit-log `Event` with frozen schema,
  trace/correlation propagation, `Sink` / `Reader` contracts, `Factory`
  registry, `Stub` base, real `File` (JSONL append + mutex) and `MQ`
  (topic publish with routing key `<component>.<level>`) sinks,
  `Stdout` (JSON-per-line), `MultiSink` fan-out, `EmitInfo` lifecycle
  helper, plus stubs for `ELK`, `Fluentd`, `Loki`, `Nagios`, `QRadar`,
  `Rsyslog`, `Seq`, `Splunk`, `Zabbix`.
- `storage/` — data-lake batch contract (`WriteBatch` / `ReadBatch` /
  `DeleteBatch`), `Factory`, `Stub` base, `File` provider writing
  per-dataset JSONL batches with path-traversal validation, and stubs
  for `S3` and `Iceberg`.
- `llm/` — chat-streaming `Provider` interface (channel-based
  `Stream`), `Message`, `Chunk`, `Role`, `Factory`, `Stub` base, and
  stubs for `LlamaCpp` (on-prem GGUF), `Anthropic`, `OpenAI`.

#### Engines (`internal/engines/`)

- `orchestrator/` — skeleton with domain `types` (`Pipeline`, `Step`,
  `Run`, `RunStep`, `RunStatus`, `StepStatus`), ports (`Repository`,
  `Loader`, `Dispatcher`, `StepExecutor`), `Service` API with
  `ErrNotImplemented` stubs (`StartRun`, `GetRun`, `CancelRun`,
  `ReportStepResult`), and `Runner` heartbeat loop.

#### Binaries (`cmd/`)

- `backplane/` — composition root. Wires secrets → config → Postgres
  → RabbitMQ → events → storage → SIEM (multi-sink: file + stdout) →
  LLM → webserver. Retries Postgres and RabbitMQ connection in a loop
  on failure (5 s interval, cancellable). Emits lifecycle Events
  through MQ on start/stop.
- `worker/` — stand-alone orchestrator runner. Skeleton heartbeat loop;
  emits lifecycle Events through MQ on start/stop.
- `log-siem-transmitter/` — bridges the `aurelion.logs` topic
  exchange (queue `aurelion.logs.siem`, `#` binding) to the configured
  `siem.Sink`. Multi-sink ready (default: `file`-only — `stdout` is
  excluded on purpose since this consumer's terminal is not the
  publisher's). Includes `README.md` and start-time banner.
- `log-dev-projector/` — in-memory log viewer for local development.
  Consumes `aurelion.logs.buffer` queue into a fixed-size ring with
  FIFO eviction and serves `GET /buffer?limit=N` + `GET /healthz` on
  `:8001`. Includes `README.md` and start-time banner.

### Architectural rules established

- **Module layering**. `cmd/*` is the only composition root; `core/*`
  holds single-implementation infrastructure; `platform/*` holds
  switchable backends; `engines/*` holds capability engines.
- **Dependency direction**. `cmd → engines → platform → core`. Core
  packages never import `core/config`; the composition root assembles
  every `Config` value and hands it in.
- **Env-vars budget**. The only env reads in the whole service are
  `AURELION_SECRET_PROVIDER` and `AURELION_SECRETS_FILE`. Everything
  else lives in code constants or in the secret store.
- **Secret-vs-app split**. Secret store holds credentials for external
  systems; application settings live inside the application.
- **Port/adapter split for switchable infra**. The contract lives in
  `core/secret`; implementations live alongside the factory inside
  `platform/secretmanagers/`.
