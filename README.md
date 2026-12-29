# Metis BPM

Metis BPM (formerly GoBPM) is a professional, production-ready BPMN orchestrator and DMN decision engine built with **Go**. It provides a powerful engine for executing complex workflows and the API to manage them; the visual designer and the rest of the web app are [`gsoultan/metis-server`](https://github.com/gsoultan/metis-server).

> **This repository is the engine.** It serves the API and no pages. The web app
> (designer, inbox, administration) and the server that serves it are
> [`gsoultan/metis-server`](https://github.com/gsoultan/metis-server); programs use
> [`gsoultan/metis-sdk`](https://github.com/gsoultan/metis-sdk).

## 🚀 Key Features

- **BPMN 2.0 Engine**: Supports essential BPMN elements including:
  - **Tasks**: User Tasks, Service Tasks (HTTP/Connectors), Script Tasks (JavaScript), Business Rule Tasks (DMN), Manual Tasks, and Call Activities.
  - **Gateways**: Exclusive, Parallel, Inclusive and Event-Based Gateways.
  - **Events**: Start, End and Terminate; Timer, Message, Signal and **Conditional** catch events; Escalation and Compensation throws; boundary events, interrupting or not.
  - **Sub-processes**: ordinary, event-triggered, and **ad-hoc** — a group of steps a person runs in whatever order the work needs, until a completion condition says it is finished.
- **BPMN XML interop**: import and export round-trip the **diagram**, not just the model — shape bounds, expanded sub-processes and connector routing — so a file from Camunda Modeler or bpmn.io keeps the layout its author drew, and a file exported from here opens in them. Execution-affecting attributes travel too: a gateway's default flow, a call activity's `calledElement`, multi-instance loop characteristics, and external-task topics written in the Camunda namespace.
- **Grule rules import**: rule sets written for the [Grule](https://github.com/hyperjumptech/grule-rule-engine) rule engine, in GRL or Grule JSON, become decision tables and a process that consults them in order (`POST /api/v1/decisions/import/grule`). A preview reports every rule that cannot be translated exactly, and why, before anything is stored. See [`docs/grule-import.md`](docs/grule-import.md).
- **RabbitMQ Integration**: Every publish waits for a publisher confirm and is sent `mandatory`, so a message the broker cannot route is a failure rather than a silent success. Proven against a real broker in `tests/connector/broker_test.go` and `internal/app/rabbitmq_broker_test.go`.
  - **Outbound Connectors**: Publish messages to RabbitMQ exchanges directly from Service Tasks.
  - **Inbound Message Correlation**: Correlate the messages on a RabbitMQ queue to a project's BPMN Message Events, with a dead-letter queue for what cannot be. **Off unless configured** with `METIS_RABBITMQ_CONSUMERS`.
  - **External Task Bridge**: Publish a topic's External Tasks to a RabbitMQ exchange, for workers that consume from a queue, each locked for as long as the bridge's `lock_seconds` gives its worker (five minutes unless set). A task the broker does not take, or does not confirm in time, is handed back at once. **Off unless configured** with `METIS_RABBITMQ_BRIDGES`.
  - Both reach the broker through a RabbitMQ connection on the project's Connectors page, and are set by whoever runs the servers, not through the API. See [`docs/integration.md`](docs/integration.md), *RabbitMQ: tasks out to a queue, messages in from one*.
- **Connector Framework**: Plug-and-play architecture for third-party integrations (HTTP, Slack, Microsoft Teams, Discord, SMTP, SendGrid and Panmail email, RabbitMQ, SQL lookups, Firebase Cloud Messaging push). A step that sends a message shows its fields — the message, recipient and subject — and fills in `{{variable}}` from the process.
- **Visual Designer**: Drag-and-drop BPMN modeler powered by React Flow, featuring:
  - **Edit Mode**: Load and modify existing process definitions.
  - **Drafts**: work in progress is saved on the server as a draft before anybody deploys it (`/api/v1/projects/{id}/process-drafts`), one per process, so it shows in the process list and outlives the browser tab. A save names the revision it was made from, and one made from a revision somebody else has saved past is refused (409) rather than overwriting their work. Deploying is still the only way a process runs.
  - **Property Panel**: Context-aware configuration for all BPMN nodes.
  - **Auto-Layout**: Integrated view centering for complex diagrams.
- **Asynchronous Execution**: A robust job worker system for Service Tasks and Timers with:
  - **Reliability**: Persistent job storage and execution.
  - **Error Handling**: Automatic retries with exponential backoff and jitter, then an incident when the attempts run out.
  - **Incident Management**: Capture execution failures as "Incidents" for manual resolution and retry.
- **Expressions**: **FEEL** (the DMN expression language) evaluates gateway conditions, completion conditions, input/output mappings and decision-table cells. A decision output column marked `computed` holds a FEEL expression per line (`price * 0.1`), evaluated once the line is chosen.
  - Legacy `js:` gateway conditions are **refused by default** — the JavaScript runtime cannot be memory-bounded. Installations still migrating can set `METIS_FEATURE_JAVASCRIPT_CONDITIONS=true`; `GET /api/v1/definitions/javascript-conditions` lists every stored condition that still needs rewriting.
- **Scripting Engine**: Integrated **Goja** (JavaScript engine) for **Script Tasks**, under a wall-clock budget and interrupt. **Off by default**: goja has no memory limit, and one script reached about 1.5 GB inside its five-second budget. Set `METIS_FEATURE_SCRIPT_TASKS=true` to run them; `GET /api/v1/definitions/script-tasks` lists every script task.
- **Task Inbox**: A dedicated view for users to manage, claim, and complete their assigned tasks.
- **People fields**: an organization gives its People fields (department, location, grade, unit), one list all its projects share (`/api/v1/organizations/{id}/person-fields`), filled by hand, by import or by a directory sync (an organization keeps its own values for people other organizations share with it), and every run records who started it with their details as they were then, in the `starter` variable. A step can be offered to the **people who match** a rule on those fields, such as "a manager or above in the starter's department", never to the starter themselves.
- **Cleaning up People**: `GET /api/v1/participants/uses` says, for each of a project's people, what still needs them (open tasks, live process models and decision tables that name them, people who report to them, runs they started that are still going), and `POST /api/v1/participants/clean-up` removes the ones nothing needs, checking each again and saying why it kept the rest. Removal keeps the record and its history.
- **People shared across organizations**: an organization can share one of its people with another, which accepts before they appear there. The receiving organization puts them in its own groups and projects, and its People import and directory syncs match their rows to that person by its own external ID or email for them instead of making a second record. A shared username or home email is only a hint: an admin confirms it once in the import, and a sync never links on a hint. The receiving organization sees what it linked them by and can unlink them; their home sees their positions in every organization it shares them with. Who they are stays with their home organization. The person signs in once and sees the work of every organization, each task with the position it came through, and each organization's mail goes to the address it recorded for them.
- **Whole units shared across organizations**: an organization can share a unit, and every unit inside it, with another organization in one step (`POST /api/v1/organizations/{id}/people-groups/{unit}/shares`, then `/unit-shares`). Once the other organization accepts, everybody in the unit is shared; people who join later are shared too, and people who leave stop being shared, unless they were also shared on their own. Somebody whose username the other organization already uses is left out and named, rather than refusing the whole unit.
- **Units, positions and roles**: an organization's People sit in **units** (`/api/v1/organizations/{id}/people-groups`) that nest inside one another. A person holds one or more **positions**, each in a unit with its own title, who they report to and optional from/until dates, one of them main. A person also holds **work roles** such as Approver or Buyer (`/api/v1/organizations/{id}/people-roles`), which grant no access. Without defining any field, a rule can test `title` (any position held now), `roles` (any role) and `reports_to` (the manager of the main position), so "the starter's manager" is `{"field": "username", "op": "same_as_starter", "starter_field": "reports_to"}`. An ended position stops counting for units and titles. A directory sync can keep positions current: map `unit`, `title`, `reports_to` and `roles` on the participant source, and each person is placed where their directory says, with anything given by hand left alone. A directory that lists somebody once per position gives them every one of those positions, the first as main. One person can be synced on their own (`POST /api/v1/participant-sources/{id}/people/{username}/sync`). The organization's People list (`GET /api/v1/organizations/{id}/people`) gives each person `reports_to`, the manager of their main position, `projects`, the projects whose people scope can give them work, and `fields`, their person field values that the caller may read. A unit or a person that is renamed keeps its old name as a **former name**, so processes written against the old name still reach them; a former name is listed on the unit or person, and stays theirs until it is forgotten (`DELETE …/former-names/{name}`). A project's people scope (`PUT /api/v1/participants/scope`) takes `{"mode": "units", "units": [...]}` as well as the older `{"mode": "groups", "groups": [...]}`, and answers with the older names.
- **Process mining**: a project's audit trail exports as an **OCEL 2.0** object-centric event log (`GET /api/v1/projects/{id}/ocel`), readable by ProM, pm4py and the commercial mining tools. Process variables are excluded unless explicitly asked for — a control-flow model does not need them.
- **Enterprise Persistence**:
  - **Audit Logging**: Comprehensive, persistent audit trail for every state change and node transition.
  - **Security**: **AES-256-GCM encryption** for process and task variables at rest, and for every copy the engine keeps of them — variable history, audit trail, the ledger of what was done to an instance, queued jobs, external tasks, compensation records, recorded partner responses, events broadcast between replicas, and answers kept for idempotent retries. Requires `ENCRYPTION_KEY`; the server refuses to start without it once configured. Rows written by a version before 2026-09-25 keep the form they were written in until they are next written; audit entries are never rewritten, so an older installation's history before that date stays as it was.
  - **PostgreSQL**: one engine, so a constraint has one spelling and every test runs against what production runs.
- **Development, staging and production from the browser**: each is its own server, with its own address, API and database; staging is optional, so development can release straight to production. Two administrators connect a pair of servers with a one-time code and four words both screens must show, and the server releases go to is the one that calls, so a production on a private network needs no address anyone outside can reach. Releases are signed, and checked before they go live. See [`docs/releases.md`](docs/releases.md#between-installations).
- **Machines from the Servers page**: an administrator adds a machine to an installation with a one-time code it runs once, accepts it when it shows up, and switches any running machine between serving pages and the API (web), background work (worker) or both. A switch is refused when no machine would be left doing background work, or when the machine's operator set its role with `METIS_ROLE`; the machine finishes its work and starts again in the new role. See [`docs/upgrading.md`](docs/upgrading.md#machine-role-change-migration-65).
- **Topology**: job claiming, migrations, correlation, idempotency, live UI updates and rate limits are all safe across replicas. What remains per-process is circuit breakers, which open on consecutive failures by design — so a failing partner sees up to the threshold per replica before all back off, rather than in total. See [`docs/recovery.md` §2.1](docs/recovery.md) before raising the replica count.

## 🏗️ Architecture & Design Patterns

The project is built following **Clean Code** principles and **SOLID** design, utilizing several advanced design patterns:

- **Structural Patterns**: Facade (Service Layer), Adapter (Transports), Composite (BPMN Sub-processes), Decorator/Middleware (Logging/Auth).
- **Behavioral Patterns**: Strategy (Node Handlers), Command (Execution Steps), Observer (Event Dispatching), State (Process/Task Lifecycle), Visitor (Definition Validation), Chain of Responsibility (Condition Evaluation).
- **Creational Patterns**: Factory (Handler Creation), Builder (Test Data Setup), Singleton (DB Initialization).

## 🛠️ Technology Stack

- **Backend**: Go (1.27.0+), Go Kit, GORM, Connect RPC (gRPC-compatible).
- **Web app**: in [`gsoultan/metis-server`](https://github.com/gsoultan/metis-server) (React, Vite, Mantine UI, React Flow).
- **Integrations**: Goja (JS Runtime), Protobuf, AES-GCM Encryption.

## 📂 Project Structure

```text
├── api/              # Protocol Buffer definitions and generated code
├── cmd/metis/        # Main entry point (Server)
├── engine/           # The engine as a Go library, for programs that embed it
├── internal/pkg/     # Shared internal packages (Crypto, Logger)
├── server/           # Backend Implementation
│   ├── domains/      # Core entities and business logic
│   ├── endpoints/    # Go Kit endpoint definitions
│   ├── repositories/ # Persistence layer (GORM Models & Implementations)
│   ├── services/     # Workflow engine, handlers, and business services
│   ├── transports/   # HTTP and gRPC transport layers
│   └── interceptors/ # Centralized interceptors (Logging, Auth)
└── tests/            # Integration and scenario tests
```

The web app lives in [`gsoultan/metis-server`](https://github.com/gsoultan/metis-server).

## 🚦 Getting Started

### Prerequisites

- **Go**: 1.27.0 or higher
- **PostgreSQL**: (Optional) For production-grade persistence

### Development

One command runs the engine on a development database:

```bash
./scripts/dev.sh          # or: make dev
```

- API on **:8273**, gRPC on **:8274**
- Deliberately not 8080/8081: those are what every other project on a
  developer's machine is already using. Production listens on 8080, and on a
  gRPC port only when `METIS_GRPC_ADDRESS` names one — the development script
  does. Override with `API_PORT` or `GRPC_PORT`
- Development secrets are generated once into `.env.development` (gitignored)
- A fresh database is set up for you: sign in as **`admin` / `admin`**.
  The server refuses passwords under eight characters, so the script sets the
  installation up with a long random one and then writes the hash of `admin`
  into the development database itself. Nothing in the server is changed by
  it, and no other installation accepts `admin`
- `Ctrl-C` stops it

```bash
./scripts/dev.sh --reset    # wipe the local database and set up admin / admin again
./scripts/dev.sh --sample   # set up and fill it with worked examples
./scripts/dev.sh --wizard   # leave a fresh database to the setup wizard instead
API_PORT=9000 GRPC_PORT=9001 ./scripts/dev.sh   # different ports
```

For the web app as well, run `make dev` in a checkout of
[`gsoultan/metis-server`](https://github.com/gsoultan/metis-server) next to this
one: it starts this script for the engine and the web app beside it.

Install [air](https://github.com/air-verse/air) for backend hot reload; the
script uses it automatically when present:

```bash
go install github.com/air-verse/air@latest
```

Outside `scripts/dev.sh` (or with `--wizard`), the first run walks through the setup wizard. A server started
with `DATABASE_URL`, `ENCRYPTION_KEY` and `JWT_SECRET` already has its database
and keys, so the wizard asks only for the organization and first administrator
and writes no `config.yaml`. Either way it closes once the database holds an
account.

A server started with **no database at all** — no `config.yaml` and no
`DATABASE_URL` — serves the wizard and nothing else at `/setup`, and reports
itself not ready on `/readyz` the whole time. The wizard chooses the database,
the keys, the listen address and the public address, writes them to
`config.yaml`, and the server starts on them straight away, with no restart.

The wizard asks first for a **setup token**. A fresh server prints one in its
log (`Metis is not set up yet … enter this setup token`), or takes the one in
`METIS_SETUP_TOKEN`. Without it, whoever reached a new installation first
would become its administrator. `scripts/dev.sh` chooses one for you, and with
`--wizard` prints it beside the address.

Release notes are in [`CHANGELOG.md`](CHANGELOG.md). On a host the Linux package installed, `sudo metis upgrade --to vX.Y.Z` installs a newer release: it verifies the release's signature and checksums, backs the database up with `pg_dump` (the PostgreSQL client tools must be installed), installs the package and waits for the new version to answer, putting the previous one back if it does not come up before migrating. A platform administrator can start the same upgrade from the **Upgrades** page; the package's `metis-upgrade.path` unit runs it as root, and `systemctl disable --now metis-upgrade.path` turns that off. What to check before and during an upgrade — from GoBPM, or from one release to the next — is [`docs/upgrading.md`](docs/upgrading.md); how a release is rehearsed, tagged and verified is [`docs/releasing.md`](docs/releasing.md). Moving a project's processes and decisions from development to production — cut, import staged, go live, roll back — is [`docs/releases.md`](docs/releases.md).

### Configuration

Most of the settings below can also be changed after sign-in under **Settings → Server settings**, by a platform administrator, with a reason that is kept with every change. A variable set in the environment always wins and shows there as locked. Database, keys, listen addresses and the guardrails (`METIS_ALLOW_*`, allow-lists, `METIS_PLATFORM_ADMINS`) are environment-only; the page lists them read-only with the reason.

| Variable | Purpose |
| :-- | :-- |
| `ENCRYPTION_KEY` | **Required.** Encrypts process and task variables at rest. The server refuses to start without it once configured, and refuses a weak one — see below. Changing it alone makes existing variables unreadable; rotate it with `ENCRYPTION_KEY_PREVIOUS` and `metis --reseal` ([`docs/runbooks.md`](docs/runbooks.md), "Rotating secrets"). |
| `ENCRYPTION_KEY_PREVIOUS` | The key being rotated away from. Read with, never written with, so data sealed under it still opens while `metis --reseal` seals it again under `ENCRYPTION_KEY`. Remove it once `metis --reseal-check` passes. |
| `JWT_SECRET` | **Required** once configured. Rotating it invalidates every session. A weak one is forgeable into an administrator's token. |
| `METIS_PEOPLE_TOKEN_KEY` | The secret People sign-in tokens are sealed with (PASETO `v4.local`). Separate from `JWT_SECRET`, so one leaked secret never opens both the platform and People's tasks. Unset, People cannot sign in; set but weak, the server refuses to start. Generate one with `openssl rand -base64 48`. Rotating it signs every person out. |
| `METIS_PEOPLE_TOKEN_KEY_PREVIOUS` | The People key being rotated away from. Tokens it sealed are still read until they expire (12 hours); nothing new is sealed with it. Remove it after that. |
| `METIS_PUBLIC_URL` | The address people reach this server at, such as `https://metis.example.com`. The setup wizard can write it to `config.yaml`; the environment wins over the file. Task links mailed to People are written against it, as `<address>/p/t#<token>`. Unset, no links are sent; set but not an absolute `http`/`https` address, the server refuses to start. Links are mailed through the `NOTIFICATION_SMTP_*` settings, or through Panmail when `NOTIFICATION_PANMAIL_URL` is set. |
| `NOTIFICATION_PANMAIL_URL`, `NOTIFICATION_PANMAIL_API_KEY`, `NOTIFICATION_PANMAIL_PROVIDER_ID` | Send notification and task-link mail through a Panmail gateway instead of the SMTP server. The URL is the gateway's origin, the key needs the `email:send` scope, and the provider id names the Panmail provider the mail goes out through; the From address is still `NOTIFICATION_SMTP_FROM`. **Once the URL is set, the `NOTIFICATION_SMTP_HOST` server is not used**: with the key, the provider or the sender missing, no mail is sent and the server logs which is missing. A gateway over plain `http` is refused unless it is on the same machine. Each message carries a key named after the notification or link, so a send retried after a dropped connection does not mail the person twice. Changeable from the Settings page; applied at restart. |
| `METIS_UPGRADE_CHECK` | `true` (the default) asks GitHub's public API for new releases of Metis every six hours, and shows a platform administrator the newest one on **Upgrades**, with what it would change in the database. Only the release list and the newest release's `release.json` are read; nothing about the installation is sent, and nothing is downloaded or installed. `false` turns it off, for a host with no way out or no wish for one. Environment-only. |
| `METIS_UPGRADE_CHANNEL` | `stable` (the default) offers final releases; `prerelease` offers release candidates too. Environment-only. |
| `METIS_TASK_LINK_LIFETIME` | How long a task link is good for, as a duration from `1h` to `2160h`. Default `168h` (7 days). A link also stops working once used, or once its task is completed, withdrawn or given to somebody else, or its person is removed or deactivated. |
| `METIS_SETUP_TOKEN` | The setup token the first-run wizard asks for, instead of the one a fresh server generates and prints in its log. Set it to automate installs, or when several replicas share one address and would each print a different token. Refused if weak, which closes the wizard rather than leaving it open. Useless once an administrator exists. |
| `METIS_TWO_FACTOR` | `required` (the default): every staff password sign-in asks for a code from an authenticator app, and an account without one sets it up at its next sign-in. `optional` asks only accounts that set one up, and is honoured **only beside `METIS_DEV_MODE=true`**; anything else keeps it required and says so at boot. Environment-only. Accounts signing in through OIDC rely on the provider's own second factor. |
| `METIS_DEV_MODE` | `true` marks a development stack, which is what lets `METIS_TWO_FACTOR=optional` count. `scripts/dev.sh` sets both. Never set it on a server people use. |
| `METIS_ALLOW_WEAK_SECRETS` | Start anyway with a secret that would be refused, while a weak `ENCRYPTION_KEY` is rotated to a strong one; warns on every boot. |
| `DATABASE_URL` | PostgreSQL DSN. When neither it nor `config.yaml` names a database, the server serves only the setup wizard, which chooses one; there is no local-file fallback, because one that appears silently is one somebody starts using and then loses. |
| `METIS_HTTP_ADDRESS` | HTTP listen address (default `:8080`, which is every interface; `127.0.0.1:8080` limits it to this machine). The setup wizard can also write it to `config.yaml`; the environment wins over the file. |
| `METIS_ROLE` | What this process does of the engine's work: `all` (default) serves the API and runs the jobs, timers, deliveries and sweeps; `web` serves the API and runs none of them; `worker` runs them (and still serves the API, for health checks and an embedding program). Run at least one `all` or `worker` process beside any `web` ones. Also read from `server.role` in `config.yaml`; the environment wins. Anything else stops the engine at start. |
| `METIS_GRPC_ADDRESS` | gRPC listen address. **Unset means no gRPC listener**, which is the default: it applies none of the HTTP chain — no authentication, rate or body limit — so only the calls that need no sign-in answer on it. The same services are served over HTTP through Connect. |
| `METIS_CORS_ORIGINS` | Comma-separated allowed origins, or `*`. Unset means no CORS, which is correct behind metis-server: it serves the web app and forwards its API calls from the same origin. |
| `METIS_HTTP_ALLOW_PRIVATE_NETWORKS` | Allow service tasks to call loopback/RFC1918 addresses. Blocked by default to prevent SSRF via user-authored definitions. |
| `METIS_HTTP_ALLOWED_HOSTS` | Explicit outbound egress allowlist. |
| `METIS_PROTECTED_RUNTIME` | `true` marks this installation's own runtime as **protected**, for an installation that runs nothing but production: a designer may not deploy, delete, promote or schedule a process or a decision there; a `RELEASER` or an administrator may. An environment on a shared installation is protected from its own settings instead (**Settings → Environments → Protect this environment**). Unset or `false`: unprotected, as before. Any other value refuses those changes until it is fixed. Environment-only, so an administrator cannot unlock their own production from the Settings page. |
| `METIS_RELEASE_SIGNING_KEY` | An Ed25519 seed, 32 bytes base64 (`openssl rand -base64 32`), that this installation signs the releases it exports with. Unset, releases cannot be exported as files; moving one between environments of this installation needs nothing. See [Releases](docs/releases.md#between-installations). |
| `METIS_RELEASE_TRUSTED_KEYS` | The Ed25519 public keys, base64 and comma-separated, of the installations whose release files this one imports. Unset, no release file is imported. A value that is not a key refuses every import until it is fixed. |
| `METIS_PLATFORM_ADMINS` | Account ids, comma-separated, that the operator puts above the **platform team**. The team — the installation's one **owner** and the **super administrators** the owner adds from `/api/v1/platform/team` — is who may change what every organization shares: install, import, switch on or off and remove connector manifests; add, change and remove connector templates; the server settings, servers and upgrades; and grant or take away a role held in every organization, including by creating or deleting an account that holds one. The team also suspends an organization, which closes it and pauses its processes until it is reactivated, from `/api/v1/platform/organizations`, where it also creates an organization with its first administrator, gives any organization an administrator, and deletes a suspended one that has no project left; `/api/v1/platform/overview` shows its servers, databases, background work and each organization's use. A team member works in an organization only while assigned to it, with a role, a reason and an end of at most 90 days, and its administrators are told. The accounts listed here have the owner's authority whatever the team says, which is the way back in when the owner's account is lost, and the first of them that exists becomes the owner of an installation that has none. Unset, the owner is the account that set the installation up. An organization's administrators are not admitted, however many organizations there are; one who is refused is told their account id to pass on. No role admits to any of this, and none is needed: the team works from Global, in no organization, and the owner can create a super administrator who belongs to none (`POST /api/v1/platform/team/accounts`). Ids rather than usernames, because an administrator can rename accounts in their own organization. See *The platform team* in [`docs/integration.md`](docs/integration.md#the-platform-team). |
| `METIS_ALLOW_BUILTIN_CONNECTOR_OVERRIDE` | Let a connector manifest take the key of a connector built into Metis (`http-json`, `slack-message`, `email-smtp`, `sendgrid-email`, `discord-message`, `ms-teams-message`, `rabbitmq-publish`, `sql-query`, `panmail-email`, `fcm-push`). **Off by default**: such a manifest replaces the built-in in every step, in every organization, that uses it, so installing one is refused with a 400 naming the key. A manifest installed under a built-in's key before this setting existed keeps answering; removing it hands the key back to the built-in. |
| `METIS_SCRIPT_TIMEOUT` | Wall-clock budget for script tasks, gateway conditions and DMN cells (default `5s`). |
| `METIS_SCRIPT_CONCURRENCY` | How many scripts may execute at once (default `4`, below `METIS_JOB_WORKERS`). The sandbox bounds a script's wall-clock time, recursion and host capability, and it cannot bound its memory — goja exposes no heap limit — so the quantity that *is* bounded is how many scripts allocate simultaneously. A slot is held until the script actually finishes, so a runaway that ignored its interrupt keeps being counted; when every slot is held, further scripts are refused with a message naming this variable rather than piling up. Set the container memory limit as the backstop ([`deploy/kubernetes/`](deploy/kubernetes/) uses `1Gi`): a pod the kernel kills is retried on its lease, a node that degrades is not. |
| `METIS_MAX_EXECUTION_DEPTH` | Nodes traversed per synchronous execution before the engine refuses to continue (default `200`). |
| `METIS_MAX_EXECUTION_NODES` | Nodes run in total, across every branch, per synchronous execution before the engine refuses to continue (default `10000`). The depth bound limits only the longest path; this one stops a definition that splits at every step from running exponentially many nodes on one worker. |
| `METIS_FEATURE_SCRIPT_TASKS` | Let script tasks and `POST /api/v1/processes/execute-script` run JavaScript. **Off by default** — goja has no memory limit, so one script can run the server out of memory for every tenant (measured: about 1.5 GB in its 5 s budget, four running at once). Off, a script is refused at deploy, a stored one fails at its step naming this variable, and `execute-script` answers 400. `GET /api/v1/definitions/script-tasks` is the worklist. |
| `METIS_FEATURE_JAVASCRIPT_CONDITIONS` | Allow `js:` gateway conditions. **Off by default** — goja cannot be pre-empted mid-call (measured: 37s against a 200ms budget), so authored JavaScript is a memory-exhaustion vector FEEL does not have. Turn on only while migrating; `GET /api/v1/definitions/javascript-conditions` is the worklist. |
| `METIS_FEATURE_STRICT_TENANT_SCOPE` | Make a repository query carrying neither a tenant nor a system identity return nothing instead of everything. Off by default pending a staged rollout — its failure mode is silence, not an error. Seven suites covering the real interceptor chain pass under it (`make strict-scope`). [`docs/strict-tenant-scope.md`](docs/strict-tenant-scope.md) is the rollout. |
| `METIS_ALLOW_IMPLICIT_DEFAULT_FLOW` | Restores the legacy behaviour where a gateway with no matching condition took its first outgoing flow. Off by default — that silently routed processes down arbitrary branches. |
| `METIS_ALLOW_UNASSIGNED_TASK_CLAIMS` | Restores the legacy rule where a task with no assignee and no candidates could be claimed and completed by anybody signed in to its organization. **Off by default**: such a task is an administrator's or an operator's to take, and anybody else is refused with a 403 that says so. For a migration window while those steps are given an assignee or candidates; the server warns at boot while it is on. User and manual tasks alike. |
| `METIS_TASKS_ALLOW_PLATFORM_ACTORS` | Whether Users can still claim and complete the tasks that name them, through the platform's routes. **On by default** for this release, as a switch-over window: tasks are People's, and each User who still does one is named in the log (`"setting":"METIS_TASKS_ALLOW_PLATFORM_ACTORS"`). `false` refuses a User's claim and completion with a 403, and People keep working through `/api/v1/people/` and task links. Setting it back is the rollback. The default becomes off in a later release. |
| `METIS_ALLOW_UNDECLARED_TASK_VARIABLES` | Restores the legacy rule where completing a task could set any process variable. **Off by default**: a completion sets only the variables its task's form declares — the `id` of each of its fields, hidden ones included, and of the stored form its form key names — and one carrying any other is refused with a 400 naming them, with nothing changed. A task with no form completes with no variables. For a migration window while those steps' forms are given the fields their completions set: while it is on, the log names each step that sets one its form does not declare, once, with the variables, and the server warns at boot. |
| `METIS_DEVIATION_APPROVAL_TTL` | How long a request for a second administrator's approval waits before it expires: a Go duration (default `72h`). A value shorter than `1h` is read as `1h` and one longer than `720h` as `720h`; one that is not a duration, or is not positive, is read as the default — each with a warning at boot that names what is used instead. Read when a request is made, and the deadline is stored with the request: changing the setting does not move the deadline of a request already waiting. |
| `METIS_SOLE_ADMINISTRATOR_ORGANIZATIONS` | The organizations whose **only** administrator may approve a request they asked for themselves — a waive, or a migration that waits for a second administrator (one that skips a step, does not carry a control across, redirects a step past a control or takes a separation-of-duties rule away): organization ids, comma-separated. **Unset by default**, and then such a request always waits for a different administrator of its organization — where there is one administrator, until a second is appointed, or until it is withdrawn or expires. In an organization named here the requester's own approval is still refused while another account that is not deleted, belongs to the organization and holds the Administrator role — in that organization or on the account — exists; where none does, it needs a reason and is recorded as approved by nobody else: for a waive, a `deviation_self_approved` entry on the instance's trail; `self_approved: true`, `other_administrators: 0` and the `organization_id` in that entry's data and in the ledger row's details; `self_approved: true` on the request in the reply; and a warning in the server's log naming the setting, the organization, the request and the account. A migration's request is for a version, not an instance, so it has no entry of its own: every entry the approved run writes on an instance (`node_skipped`, `instance_migrated`) ends "No second administrator approved this migration: … approved their own request" and carries the same three keys, as do the run's ledger rows and the request's `outcome`. If a named organization turns out to have another administrator, the requester is refused and the log says the list is out of date. An entry that is not an organization id names no organization and is ignored, with a warning at boot that quotes it; the other entries still apply, and there is no value that names every organization. Read once, when the server starts, under this name only; the server warns at boot while any organization is named, listing them, and again if an id on the list names no organization of the installation. **What this does not prevent:** in a named organization, an administrator who can change roles can take another administrator's role away, approve their own request as the only administrator, and give the role back. Each change of roles is recorded in the server's log with who made it and whose roles changed, and nowhere else. Name an organization only while it truly has one administrator, and take it off the list once it has a second. See [An organization with one administrator](docs/runbooks.md#an-organization-with-one-administrator). |
| `METIS_TRUSTED_PROXIES` | Which peers may set `X-Forwarded-For`, as comma-separated CIDRs. Defaults to loopback and private space, which is where a load balancer or sidecar connects from. Set it to `none` when the server is exposed directly. **Requests from anywhere else have the header ignored** — it is a client-set header, and believing it unconditionally let one address take 30 requests through a limit of 3 by varying it. |
| `METIS_PPROF_ENABLED` | Expose pprof on `127.0.0.1:6060`. |
| `METIS_HTTP_RATE_LIMIT` | API calls each client address may make a minute (default `240`). Per address, so it is four a second for one integration posting work from one host, and it is the first limit a load test from one machine meets. Behind a proxy the address comes from `X-Forwarded-For`, as `METIS_TRUSTED_PROXIES` allows. |
| `METIS_HTTP_MAX_IN_FLIGHT` | API calls run at once (default `128`). Beyond it calls wait, up to `METIS_HTTP_MAX_QUEUED`. Raising it past what the database can serve moves the queue into the connection pool, where nobody can see it; see *A thousand concurrent clients* in [`docs/performance.md`](docs/performance.md). |
| `METIS_HTTP_MAX_QUEUED` | API calls that may wait for a slot (default `256`); one more is refused with `503` and `Retry-After: 1`. A deeper queue turns those refusals into latency: at 1,000 concurrent clients, `1024` refused nothing and put the p95 of a start at 4.8s. |
| `METIS_DB_MAX_OPEN_CONNS` | Connection pool ceiling (default `25`), applied to the storm pool that serves every request, and to the pool GORM opens at boot to run migrations and closes once they finish. Previously unset, which means *unlimited* — a burst could open more connections than PostgreSQL's default `max_connections` of 100 and fail every caller at once. |
| `METIS_DB_MAX_IDLE_CONNS` | Idle connections kept open (defaults to the open ceiling). The `database/sql` default of 2 closes the rest as soon as a burst subsides and pays a fresh handshake on the next one. |
| `METIS_DB_CONN_MAX_LIFETIME` | How long a connection may live (default `30m`). Bounded so a database failover or rolling restart is picked up without restarting Metis. |
| `METIS_DB_CONN_MAX_IDLE_TIME` | How long an unused connection is kept (default `5m`). |
| `METIS_DEFINITION_CACHE_SIZE` | Decoded process definitions held in memory (default `256`). A definition is immutable once deployed but is read on every job, message and timer; the cache is bounded, evicts least-recently-used, and is keyed by tenant so a cached copy can never cross an organization boundary. |
| `METIS_INSTANCE_COUNT_CACHE_TTL` | How long the instance list reuses its per-state counts (default `1s`, at most `1m`, `0` turns it off). The count reads every instance in the project on every page; within this window one count serves every request for the same organization, environment, project and filter, and requests arriving while it is taken wait for it. The counts and the total read off them can trail the page by up to this long. |
| `METIS_DECISION_CACHE_TTL` | How long a decision table read for an evaluation is reused (default `1s`, at most `1m`, `0` turns it off). Every evaluation read the live pointer and the version from the database, again for each required decision, and those reads were about 95% of its time. A save, a release or a delete clears the cache on the replica that made it; other replicas apply it within this long. |
| `METIS_JOB_WORKERS` | Jobs run at once (default `10`). Was a compile-time 5, which with a fixed 2-second poll capped a replica at about 2.5 jobs a second whatever the hardware. Keep it at or below the database pool: above that, workers queue on connections instead of working. |
| `METIS_JOB_POLL_INTERVAL` | How long an idle worker waits before looking again (default `2s`). It bounds how late the *first* job of a quiet period starts; once work exists the worker keeps claiming without waiting. |
| `METIS_JOB_LEASE` | How long a claim is held before another worker may take the job (default `5m`). The worker renews it every third of its length while the job runs, so a job may run longer than the lease; a run that loses it anyway is stopped and records nothing over the worker that took the job over. Values under 2 minutes are refused, so the lease always outlasts the longest outbound call. |
| `METIS_HTTP_TIMEOUT` | How long one outbound call may take (default `30s`, at most `2m`; a longer value is held to `2m`). The cap is the shortest lease the worker accepts, so a call ends before its job could be claimed by another worker even if every renewal of the lease failed. |
| `METIS_MAX_INSTANCE_VARIABLES_BYTES` | How large an instance's variables may grow, as JSON (default `1048576`, 1 MiB; `0` turns the cap off). A step that would take them past it fails — a job is retried and then raises an incident, an API call is refused as an invalid argument — and so does a start over it. An instance already over the cap keeps running for as long as its variables do not grow. |
| `METIS_AUTH_CACHE_TTL` | How long a resolved caller is reused (default `5s`, `0s` disables). Validating a token read the account twice with associations preloaded — about six queries before a request reached its handler. Deliberately seconds: the cached value carries the credential cutoff that invalidates tokens, so a stale entry extends a compromised session. Password, role and membership changes drop the entry immediately. It is also how long an OIDC sign-in's placement in its organizations is reused; a changed claim is placed afresh at once. |
| `METIS_AUTH_CACHE_SIZE` | Accounts held (default `10000`, evicting least-recently-used). |
| `OIDC_ISSUER` | The OpenID Connect issuer URL. With `OIDC_CLIENT_ID`, turns on sign-in through that identity provider: the API then takes the provider's ID tokens as bearer tokens, beside the local accounts' tokens `/api/v1/login` issues. Each token is checked by the rules of the kind it says it is and by no others — its header's algorithm and whether it names an issuer decide which — so a local administrator can still sign in while the provider is unreachable, and turning OIDC on does not switch local accounts off. See [Signing in with OIDC](docs/integration.md#signing-in-with-oidc). |
| `OIDC_CLIENT_ID` | The client ID the provider issues ID tokens to; a token for any other audience is refused. |
| `METIS_OIDC_ORGANIZATION_CLAIM` | The ID-token claim that lists the organizations a person signing in through OIDC belongs to: a string or a list of strings, each an organization's **id**, matched exactly — names are not matched. **Unset, every OIDC sign-in is refused with 403** naming this setting. A first sign-in creates an account linked to the token's issuer and subject — never by email — with no role; each sign-in makes its memberships match the claim. Fill the claim from something only administrators control. |
| `METIS_REFUSE_SCHEMA_DRIFT` | Refuse to start when a model change has no migration (default off, a warning). The drift count is published as `metis_schema_drift_items` and alerted on either way — features behind a missing table return 500 while `/readyz` stays green, so this is not otherwise visible. Useful in staging to fail the deploy rather than discover it in production. |
| `METIS_RETENTION_VARIABLE_SNAPSHOTS_DAYS` | Remove variable snapshots captured more than this many days ago (whole days, from 1). **Unset, none is removed.** An instance's variable history then starts at the period's beginning. See *What to watch* in [`docs/postgresql.md`](docs/postgresql.md#what-to-watch). An organization's administrator can set its own period in place of this one. |
| `METIS_RETENTION_COMPLETED_JOBS_DAYS` | Remove jobs that will never run again — completed, or failed with no unresolved incident — that have been neither due nor changed for this many days. **Unset, 30 days; `0` keeps every one.** Pending and running jobs, and failed ones an open incident names, are never removed. An organization's administrator can set its own period in place of this one. |
| `METIS_RETENTION_READ_NOTIFICATIONS_DAYS` | Remove read or cleared notifications about no instance made more than this many days ago. **Unset, 90 days; `0` keeps every one.** A notification about an instance stays while the instance is live and is archived with it. An organization's administrator can set its own period in place of this one. |
| `METIS_RETENTION_UNREAD_NOTIFICATIONS_DAYS` | Remove unread notifications about no instance made more than this many days ago. **Unset, 365 days; `0` keeps every one.** A read notification is never kept longer than an unread one. An organization's administrator can set its own period in place of this one. |
| `METIS_RETENTION_AUDIT_LIVE_MONTHS` | Whole months the audit log stays live. Earlier months are archived per organization into sealed parts, with that month's finished batch operations and decided requests for a second administrator, and can be opened and exported as CSV from `/api/v1/audit/archive`. **Unset, 13; at least 13; `0` keeps every entry live.** Nothing about an instance still in the working tables is archived. |
| `METIS_RETENTION_FINISHED_INSTANCES_DAYS` | Archive completed and cancelled instances unchanged for this many days: each is moved, with its tasks, service calls, incidents, notifications, variable history and audit trail, into the project's archive, where it can still be opened. **Unset, 90 days; `0` keeps every instance live.** Any instance with a deviation, an open incident, or a running parent or child, and every instance of a case under a retention hold stay live. An organization's administrator can set a period for its own instances, and an administrator can give one process a period of its own; either applies in place of this one, the process's first. See [`docs/postgresql.md`](docs/postgresql.md#what-to-watch). |
| `METIS_RETENTION_ARCHIVE_DAYS` | Remove archived instances this many days after they were archived. **Unset, none is removed.** An organization's administrator can set its own period in place of this one. |
| `METIS_ARCHIVE_STORE` | Where archived instances' records are kept: `database` (default), `directory` or `s3`. The searchable index is always in the database. See [`docs/postgresql.md`](docs/postgresql.md#where-archive-records-are-kept). |
| `METIS_ARCHIVE_DIR` | The directory store's directory. Every replica must see the same one. |
| `METIS_ARCHIVE_S3_BUCKET`, `_PREFIX`, `_REGION`, `_ENDPOINT`, `_PATH_STYLE` | The S3 store's bucket, a key prefix, its region, an S3-compatible service's address (MinIO, Ceph, R2), and `true` to address the bucket in the path. Credentials are the AWS SDK's usual ones: `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`, a profile, or the machine's role. |
| `METIS_SHUTDOWN_DRAIN` | How long a stopping process waits for jobs it has already claimed (default `20s`). Shutdown used to abandon them: the final status write rode the cancelled context and failed, so the row kept its lock until the five-minute lease expired — and the shipped manifest uses a Recreate strategy, so that was every deploy. Keep it inside your termination grace period. |
| `METIS_RABBITMQ_CONFIRM_TIMEOUT` | How long a RabbitMQ publish — by the external-task bridge, by the consumer to its dead-letter queue, or by a *RabbitMQ Publisher* step — waits for the broker to confirm it (default `10s`). One not confirmed in time is treated as refused: the bridge hands the task back and publishes on a new channel, a step fails and is retried. It used to wait for ever, so a broker that took a publish and never answered held a bridge, or a job worker, until a restart. |
| `METIS_PAYLOAD_DIR` | A directory to keep large variable values in, out of the instance's row. **Unset, every value stays in its row**, as before. Set, a top-level variable whose JSON is larger than `METIS_PAYLOAD_THRESHOLD_BYTES` is sealed with `ENCRYPTION_KEY` into a file of its instance's, once, and the row and each variable snapshot refer to it: an instance that carries a document no longer writes it again at every step. Every replica must see the same directory, it must be writable (the server will not start otherwise), and it is part of the backup: see [Large variable values](docs/postgresql.md#large-variable-values). Once set, do not unset it while any instance refers to it: such an instance cannot be read without it. |
| `METIS_PAYLOAD_THRESHOLD_BYTES` | The size above which a value goes to `METIS_PAYLOAD_DIR` (default `65536`, 64 KiB; at least `1024`). |
| `METIS_HTTP_MAX_RESPONSE_BYTES` | Ceiling on a single outbound reply a service task or connector reads into memory (default `8388608`, 8 MiB). Exceeding it is refused rather than truncated: a process must not act on half a document it believes is whole. Without a bound, a partner streaming an unbounded body exhausts the pod's memory. |

### Production build

The image is the supported artifact. It compiles a static binary and ships it
on a distroless base with no shell — one file plus certificates, running as a
non-root user against a read-only root filesystem. It serves the API; run
metis-server's image in front of it for the web app.

Every tagged release also publishes **Linux archives** — `amd64` and `arm64`,
each a static binary — for anyone putting Metis on
a host under systemd rather than in a scheduler. They are the same build as the
image, stamped with the same version, and carry a bill of materials, build
provenance and a `checksums.txt`. There is no macOS or Windows build: Metis
compiles on both and nothing tests it there, and publishing a binary is a claim
to support it.

The same binary also ships as **Linux packages** for both architectures:
`.deb` (Debian, Ubuntu), `.rpm` (RHEL, Fedora, Rocky, SUSE), `.apk` (Alpine)
and `.pkg.tar.zst` (Arch). Each creates a `metis` system account, installs a
hardened systemd unit (an OpenRC service on Alpine) and an environment file at
`/etc/metis/metis.env`, and keeps state in `/var/lib/metis`. A package never
starts or restarts the service itself — not on install, and not on upgrade,
where [`docs/upgrading.md`](docs/upgrading.md) asks for a backup first:

```bash
sudo apt install ./metis_<version>_amd64.deb   # or dnf / apk / pacman -U
sudo systemctl enable --now metis              # listens on every interface, port 8080
sudo journalctl -u metis | grep "setup token"  # the token the wizard asks for
# then open http://<server-address>:8080/setup and choose the database there
```

Nothing has to be edited first: with no database configured the server serves
only the setup wizard, which writes the database, the keys and the server's
address to `/var/lib/metis/config.yaml` and then starts on them. Settings in
`/etc/metis/metis.env` still win over the file, for an install that would
rather keep them there. If the page does not open from another machine, the
port is closed in a firewall (`sudo ufw allow 8080/tcp`, or `firewall-cmd
--add-port=8080/tcp --permanent && firewall-cmd --reload`).

Removing the package stops the service but keeps `/etc/metis`,
`/var/lib/metis` and the account: `config.yaml` there may hold the at-rest
encryption key.

```bash
make docker                # stamps the image with `git describe`
```

Try it, with a PostgreSQL alongside:

```bash
make docker-run            # http://localhost:8080
```

For Kubernetes, [`deploy/kubernetes/`](deploy/kubernetes/) is a complete
deployment rather than a skeleton — read-only root, non-root user, the right
probe on the right endpoint, and comments saying what each field prevents.

Both secrets must be at least 32 characters, and must not be one of the
placeholders published in this repository. Generate them:

```bash
openssl rand -hex 24     # ENCRYPTION_KEY
openssl rand -base64 48  # JWT_SECRET
```

The server refuses to start otherwise. A weak secret is not a degraded mode —
it behaves exactly like a strong one until somebody guesses it offline, and
then it is total: a `JWT_SECRET` becomes an administrator's token, an
`ENCRYPTION_KEY` turns a stolen backup back into plaintext. If you are upgrading
an installation with a weak `ENCRYPTION_KEY`, rotate it to a strong one — the
old key goes in `ENCRYPTION_KEY_PREVIOUS` and `metis --reseal` moves the data
([`docs/runbooks.md`](docs/runbooks.md), "Rotating secrets").
`METIS_ALLOW_WEAK_SECRETS=true` starts it on the weak key in the meantime.

`docker-compose.yml` is for evaluation: the secrets in it are literals. Generate
real ones for anything else, and back `ENCRYPTION_KEY` up separately from the
database — a backup without it restores unreadable rows
([`docs/recovery.md`](docs/recovery.md)).

The published image is `ghcr.io/gsoultan/metis:v0.4.0`, for `linux/amd64` and `linux/arm64`. Pin a digest for a real
deployment — a moving tag makes a rollback ambiguous, which is the one moment it
needs not to be.

Ask a running server which build it is:

```bash
curl -s localhost:8080/healthz     # {"status":"ok","version":"v1.2.3"}
```

Building without Docker, which is also what CI does:

```bash
go build ./cmd/metis
ENCRYPTION_KEY=... JWT_SECRET=... ./metis
```

### Something to look at

A new installation is empty, which shows that it works but not what it does.
To start it already carrying the examples from `docs/data-flow.md`:

```bash
./scripts/dev.sh --sample          # or --reset --sample to start over
```

That runs the setup wizard for you, imports an expense approval and a new
supplier check with the decision tables they consult, creates the people and
groups those approvals are offered to, and starts five instances — so the
process list, the decision list, the instance list, the task inbox and the
incident inbox all have something in them.

Sign in as `admin` / `admin`, which belongs to every group and so sees
everything. The others use the password `sample-password`:

| Account | Sees |
| :-- | :-- |
| `manager` | Approvals under GBP 1,000 |
| `director` | Approvals above it |
| `reviewer` | The supplier compliance review, once the incident below is resolved |

The amount decides who approves: under 100 needs nobody, under 1000 a manager,
anything more a director. `docs/data-flow.md` follows one through, value by
value.

One supplier check **fails on purpose** — its first step calls a web address
that does not exist. It retries with backoff first, so give it a couple of
minutes; the incident appears once the retries are spent. Then open Instances,
pick the failed one and choose "Show what failed" to read the cause and retry
it. That is the operator's half of the product, and showing it needs something
broken.

For approvals routed by People rather than by team, `docs/examples/import.sh`
also imports a leave request whose HR step reaches one HR team by office,
grade and the number of days asked for. [`docs/people-routing.md`](docs/people-routing.md)
shows who each request reaches, and how to ask before the run gets there.
A step's People rules run in order: each says which requests it is for and
which people it offers the task to, by text, choice, yes/no, number or person
fields, a team, or the starter's manager several levels up. A step can skip
people who are away and move a task nobody takes to the next rule after a
time; a task can be offered again to whoever its rules find now. The same
document covers who may read which field and how to ask who is above and
below somebody.

To seed an installation that is already set up, give it the password you chose:

```bash
SAMPLE_ADMIN_PASS='...' ./scripts/seed-sample.sh
```

### Signing in, and getting back in

There is no default account. The administrator username and password are the
ones typed into the setup wizard on first run. `admin/admin` is only what
`scripts/dev.sh` gives a development database, which also sets
`METIS_TWO_FACTOR=optional` and `METIS_DEV_MODE=true` so it signs in without
an authenticator app; the wizard and the API refuse a password that short.

Every staff sign-in with a password asks for a second factor: a six-digit
code from an authenticator app (Google Authenticator, 1Password, Authy and
the like). An account without one sets it up at its next sign-in — the first
administrator from the setup wizard included — and is given ten recovery
codes, each good once, for the day the phone is lost. An administrator can
remove somebody's app so they set up a new one; nobody can remove their own.
If the only administrator has lost both, run on the server:

```bash
./metis --reset-two-factor admin
```

Programs that call the API authenticate with an API key, not a password.

An app that works people's inboxes for a whole organization, such as a chat
bot or a mobile app, uses one **inbox app** key (`mib_…`) instead of a key per
person. An administrator makes it with `POST /api/v1/inbox-apps`, and can limit
it to chosen units. Each call names the person it acts for in the
`Metis-Act-As` header; the engine checks that person may do the step, and the
audit log records both the person and the app. A person's own API key is
optional, works only on their own inbox and devices, and expires: 30 days by
default, which the organization can lower or turn off at
`/api/v1/inbox-apps/personal-keys`. See [docs/integration.md](docs/integration.md).

An administrator can forward an open task to other people or units with
`POST /api/v1/tasks/{id}/forward`, giving a reason, and can forward the work of
someone who leaves when deactivating them.

#### When metis-server signs people in

What this section describes is the engine signing its own callers in, as it
does when it runs on its own. A program that embeds the engine as a library
can take sign-in over with `engine.WithIdentity`, and
[`gsoultan/metis-server`](https://github.com/gsoultan/metis-server) does: it
keeps passwords, sessions, authenticator apps and organizations' integration
API keys (`mik_…`) in tables of its own, and tells the engine who each request
is from. The engine then:

- refuses a request whose caller the Identity cannot name (401), and one it
  could not check (503), rather than treating it as anonymous;
- still decides what each caller may do, from the account's roles and
  organizations;
- refuses a key on the routes only a signed-in person may use (403), and
  leaves a person's own sign-in and credential routes to the embedding
  program (404 here);
- hands `--reset-password` and `--reset-two-factor` to the Identity, and keeps
  no password of its own for the accounts it signs in.

`METIS_TWO_FACTOR` and `METIS_DEV_MODE` mean the same there. See
[metis-server's README](https://github.com/gsoultan/metis-server#who-signs-people-in).

Signed-in users change their own password from **Profile → Change Password**,
which asks for the current one — a session alone is not enough, so a stolen
token cannot lock the owner out of their own account. **Changing it ends every
session, including the one making the change**, because the usual reason to
change a password is that somebody else may have it. The same applies to
`--reset-password`. Accounts that sign in through OIDC have no password here;
theirs lives at the identity provider.

With `OIDC_ISSUER` and `OIDC_CLIENT_ID` set, people sign in through your
identity provider as well, and `METIS_OIDC_ORGANIZATION_CLAIM` names the claim
that says which organizations each of them is in. Somebody that claim places
nowhere is refused with a 403 that names what is missing.
[Signing in with OIDC](docs/integration.md#signing-in-with-oidc) has the
details: what the claim must hold, the account a first sign-in creates, and
what to do when somebody is refused.

Local accounts keep signing in with their passwords while OIDC is on. Keep one
administrator among them, with a strong password held offline, for the day the
provider is unreachable — and delete the local accounts nobody should use:
turning OIDC on does not switch them off.

If nobody can sign in at all, reset one from the machine running the server:

```bash
./metis --reset-password admin
# Password updated for "admin".
# New password: M6vY8yCdp879cTsmmWxp
```

It generates one and prints it. To choose your own without leaving it in the
shell history, pass it in the environment instead — nothing is printed then:

```bash
METIS_NEW_PASSWORD='...' ./metis --reset-password admin
```

This runs against the configured database and exits without starting a server,
so it works on an installation nobody can log into. It needs access to the
machine and the database, which is the same access a backup restore would.

It refuses an account that signs in through an identity provider, and names the
provider: that password is the provider's to reset, and one set here would be a
way in that the provider does not control.

## 🔌 Integrating from your application

Metis is built to be driven by other systems: deploy definitions, start
instances, correlate messages, work human tasks from your own UI, bring your
people in under your own user ids, and serve process steps with external
workers — over plain HTTP or the Go SDK:

```bash
go get github.com/gsoultan/metis-sdk
```

The SDK has no dependencies outside the Go standard library and lives in its
own repository, [gsoultan/metis-sdk](https://github.com/gsoultan/metis-sdk),
so it versions independently of the server. Start with
[`docs/integration.md`](docs/integration.md); the SDK's `examples/quickstart`
runs the whole journey against a live server.

### Embedding the engine

The `engine` package runs the whole engine inside another Go program, the way
[metis-server](https://github.com/gsoultan/metis-server) does to add the web app
around it. It reads the same environment and `config.yaml` as the `metis`
command, and `cmd/metis` is the smallest program that uses it:

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()
if err := engine.New().Run(ctx, os.Args[1:]); err != nil {
	log.Fatal(err)
}
```

A program published on its own passes `engine.WithBuild` with its version,
package name and GitHub repository. The liveness probe and the Upgrades page
then report that version, the new-release check reads that repository's
releases, and `<name> upgrade` installs that program's packages, accepting
only a `checksums.txt` signed by that repository's release workflow. Without
it, all of these are the `metis` command's.

## 🧪 Testing

Run the full verification gate (build, vet, tests, race, strict tenant scope):
```bash
make gate
```

Individual steps:
```bash
make test    # full Go suite — note ./server/... alone SKIPS the tests/ tree
make race    # race detector
make vet     # go vet, module-wide
```

End-to-end tests drive the web app in Chromium against an engine built from this
repository. They live with the web app, in
[`gsoultan/metis-server`](https://github.com/gsoultan/metis-server) (`make e2e` there).

## 🔒 Security

Reporting a vulnerability, what counts as untrusted input, and which
alarming-looking decisions are deliberate: [`SECURITY.md`](SECURITY.md). It also
lists what has already been audited, so a reviewer does not re-tread it.
[`docs/security-review.md`](docs/security-review.md) is the scope for the next
external review, with what is known and still open.

## 📜 License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.