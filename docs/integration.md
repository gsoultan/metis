# Integrating with Metis

Everything below is the real wire contract: each call is exercised end to end
by the Go SDK's `examples/quickstart`, which runs the whole journey against a
live server. If this document drifts from the API, that program is the test
that fails.

There are four ways an application integrates with the engine, and they
compose:

| You want to | Mechanism |
| :-- | :-- |
| Start work in Metis from your app | deploy a definition, start instances |
| Tell a running process something happened | messages and signals — or a RabbitMQ queue Metis consumes |
| Show Metis's human tasks in your own UI | the task API |
| Have *your* service do a process step | external-task workers — polling Metis, or fed from a RabbitMQ queue |

## Authentication

Every call except `/api/v1/login`, the steps after it and the setup
endpoints carries a bearer token.

A staff password sign-in takes two steps. The password answers with a
challenge, not a session:

```bash
curl -s -X POST $GOBPM/api/v1/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"…"}'
# {"second_factor":"code","challenge":"eyJ…","challenge_expires_at":"…"}
```

`second_factor` names the step still needed, and the challenge is good for
that step alone, for five minutes. It is not a session: every other route
refuses it.

- **`"code"`**: `POST /api/v1/login/code` with `{"challenge", "code"}`, where
  the code is the six digits the account's authenticator app shows, or one of
  its recovery codes. It answers `{"token", "user"}`.
- **`"enrol"`**: the account has no authenticator app yet. `POST
  /api/v1/login/enrol` with `{"challenge"}` answers `{"secret",
  "otpauth_uri"}` for the app (the URI is what a QR code carries); `POST
  /api/v1/login/enrol/confirm` with `{"challenge", "code"}` and the app's
  first code answers `{"token", "user", "recovery_codes"}`. The ten recovery
  codes are shown this once.

Each code is taken once, and wrong ones are slowed per account as wrong
passwords are. Where `METIS_TWO_FACTOR=optional` is honoured (a development
stack), an account without an app gets `{"token", "user"}` from the password
alone.

**A program does not sign in with a password.** It cannot answer the second
step, so it authenticates with an API key instead.

A signed-in account reads its own state at `GET /api/v1/users/me/two-factor`
and replaces its recovery codes with `POST
/api/v1/users/me/two-factor/recovery-codes` and a current code from the app.
An administrator removes somebody else's app with `DELETE
/api/v1/users/{id}/two-factor`: their sessions end and their next sign-in
sets up a new one. Nobody removes their own; `--reset-two-factor <username>`,
run on the server, is the way back for an installation's only administrator.

`POST /api/v1/logout` with the token ends every session the account has, on
every device; the token, and any other issued to it before then, is refused
from then on. An account that signs in through an identity provider signs out
there instead.

Accounts that belong to several organizations choose one per request with the
`X-Organization-ID` header. The server validates the choice against the
caller's actual memberships — it is a selection, never an assertion.

### Roles: in one organization, or in every one

A role — Administrator, Designer, Operator, Query author — is held in one of
two places:

- **On the account's membership of one organization**, where it acts in that
  organization alone. That organization's administrators grant and revoke it.
- **On the account**, where it acts in every organization the account belongs
  to — which is how every role was held before roles could be granted in one
  organization. Only a platform administrator grants or takes one away.

**What a request acts with.** The account's roles in every organization, and the
ones it holds in the organization the request is for: the one
`X-Organization-ID` chose, or its first membership without it — the
organization the request is then scoped to. A role held in another
organization counts for nothing, and so does a `roles` claim in a token: roles
are read from the account when the request is authenticated, never from the
token. What no organization owns — adding an organization, the platform
accounts, connector templates and manifests — counts only the roles held in
every organization.

**Granting one in an organization.** An administrator of the organization the
request is for replaces the roles an account holds there:

```bash
curl -X PUT $GOBPM/api/v1/users/$USER_ID/organization-roles \
  -H "Authorization: Bearer $TOKEN" -H "X-Organization-ID: $ORG_ID" \
  -H 'Content-Type: application/json' \
  -d '{"roles": ["DESIGNER", "OPERATOR"]}'
```

The organization is always the request's, never the body's. The account has to
be a member of it (404 otherwise), and the roles have to be the four above (400
otherwise); they are stored as the server spells them, each once. Nothing else
about the account changes, so an account another organization shares needs no
say from there. `POST /api/v1/users` takes the same list as
`organization_roles`, for an account created in the organization the request is
for. The Roles tab on Users and the account dialog do the same.

**Granting one in every organization.** `roles` on `PUT /api/v1/users/{id}` or
`POST /api/v1/users` — and deleting an account that holds one — takes a
**platform administrator**: an administrator of every organization who is on
the platform team (see *The platform team*), or whose account id the operator
lists in `METIS_PLATFORM_ADMINS`. Anybody else is refused with a 403 that names
the setting.

**Reading them.** An organization's list of accounts, `GET /api/v1/users/{id}`
and `GET /api/v1/users/me` give `roles`, held in every organization, and
`organization_roles`, held in the organization the request is for; what an
account holds in another organization is never written out. `/users/me` also
says `may_change_global_roles`, which the interface uses to decide what to
offer; the server checks again on every change.

**The last administrators are kept.** An organization's administrators are its
members holding Administrator there, in it alone or in every organization.
Taking the role from the last one, or deleting them, is refused with a 403 that
names the organization. The last account holding Administrator in every
organization is kept the same way: only such an account adds organizations and
manages the platform accounts, and no role granted in one organization can make
somebody one again.

**When a change takes effect.** At the next request. The server keeps the
account a token names for `METIS_AUTH_CACHE_TTL` (five seconds unless set) and
forgets it the moment its roles change, so the replica that made the change
uses the new roles at once, and any other within that time. A token issued
before the change carries nothing that outlives it.

**Signed in through an identity provider.** The account linked to the identity
holds roles in its organizations the same way. They live on its memberships, so
an organization the provider stops naming is left with the roles held there,
and joining it again starts with none.


### The platform team

The installation is run, above every organization, by its **platform team**:
one **owner**, and the **super administrators** the owner adds. A place on the
team is not a role: no organization's administrator can grant it.

The owner is the account that set the installation up, or the first account
`METIS_PLATFORM_ADMINS` lists. The accounts that setting lists have the
owner's authority whatever the team says.

| Route | Who | What |
| --- | --- | --- |
| `GET /api/v1/platform/me` | any signed-in account | `role` (`OWNER`, `SUPER_ADMIN`, or absent), `named_by_operator`, `ownership_offered` |
| `GET /api/v1/platform/team` | the team | `members`, the owner first: `account_id`, `username`, `display_name`, `email`, `role`, `granted_by`, `added_at`, `ownership_offered_at` |
| `POST /api/v1/platform/team` `{"account_id"}` | the owner | adds a super administrator; 400 if already on the team, 404 for no such account |
| `POST /api/v1/platform/team/accounts` `{"username", "password", "display_name", "email"}` | the owner | creates an account in no organization and makes it a super administrator: its home is Global; `account_id` |
| `DELETE /api/v1/platform/team/{account_id}` | the owner | removes a super administrator; the owner is removed only by handing on the ownership |
| `POST /api/v1/platform/ownership/offer` `{"account_id"}` | the owner | offers the ownership to a super administrator, withdrawing any offer standing |
| `DELETE /api/v1/platform/ownership/offer` | the owner | withdraws the offer |
| `POST /api/v1/platform/ownership/accept` | the account offered it | makes it the owner; the owner becomes a super administrator |

None of these takes an organization. The owner's account cannot be deleted
while it owns the platform.

**Global.** The team is no organization's. The platform pages (connector
manifests and templates, server settings, servers, upgrades, server
connections) admit the team and the accounts `METIS_PLATFORM_ADMINS` names,
whatever roles they hold, with no organization: a request there names none,
and one that names an organization in `X-Organization-ID` is held to the
caller's organizations as anywhere. An organization's data the team reaches
only by being assigned to it (see *Working in an organization*).

#### Suspending an organization

The team suspends an organization to stop it without losing anything, and
reactivates it to carry on where it stopped.

| Route | Who | What |
| --- | --- | --- |
| `GET /api/v1/platform/organizations` | the team | `organizations`: `id`, `name`, `description`, `created_at`, and while suspended `suspended_at`, `suspended_by`, `suspension_reason` |
| `POST /api/v1/platform/organizations/{id}/suspend` `{"reason"}` | the team | suspends it; the reason is required, at most 1024 characters; 400 if already suspended, 404 for no such organization |
| `POST /api/v1/platform/organizations/{id}/reactivate` | the team | reactivates it; 400 if it is not suspended |

While an organization is suspended:

- **Nobody works in it.** A request for it is refused with 403, whatever the
  token. An account in no other organization cannot sign in (403, said only
  after its password matched). An account in another organization too signs in
  and works there; it reaches the suspended one only by naming it in
  `X-Organization-ID`, and is refused. The platform team signs in as before.
- **Its processes pause.** Its due jobs and timers, start schedules, webhook
  deliveries and batch operations stay where they are, and its external tasks
  are not offered to workers. Nothing is failed or lost: on reactivation they
  run, oldest first, and a start schedule that came due meanwhile starts once.
- **Workers finish what they hold.** A worker that fetched a task before the
  suspension can still complete it, report its failure or extend its lock,
  within its lock as always. It fetches nothing new there.

A suspension reaches the replica that made it at once, and every other replica
within a few seconds: each reads the suspended organizations at most every two
seconds, and a signed-in account's memberships at most every five. A job
queued before migration 44 names no organization, and runs.

#### Working in an organization

The platform team belongs to no organization it did not join. A team member
sees or changes one organization's data only while **assigned** to it: with
one role, a reason, and an end, 7 days unless they choose 1 to 90. The
organization's administrators are each sent a notification, and read who of
the team was let in, and why, ended or not.

| Route | Who | What |
| --- | --- | --- |
| `POST /api/v1/platform/organizations/{id}/assignment` `{"role", "reason", "days"}` | the team | assigns the caller; `role` is one of the built-in roles; replaces an open assignment to the same organization; 400 for a suspended organization |
| `DELETE /api/v1/platform/organizations/{id}/assignment` | the team | ends the caller's assignment early; 404 if none is open |
| `GET /api/v1/platform/assignments` | the team | the caller's open assignments: `id`, `organization_id`, `organization_name`, `role`, `reason`, `assigned_at`, `expires_at` |
| `GET /api/v1/platform/organizations/{id}/assignments` | the team | the organization's record, newest first, with `username` and `ended_at` |
| `GET /api/v1/organizations/platform-access` | the organization's administrators | the same for the organization the request is for |

While it is open the organization is among the account's organizations, and
the role acts as one granted there: choose it with `X-Organization-ID` as any
other. It ends at its time, when its holder ends it, or when the owner takes
the holder off the team, within the few seconds a signed-in account is
cached. An assignment never makes the account a member: an organization's
administrators change only its own members, and the team member is not one.

#### Running organizations from Global

The team creates an organization, gives any organization an administrator and
deletes one without joining it. The administrator is an account that exists,
named by `account_id`, or a new one described by `username`, `password` and
optionally `display_name` and `email`; never both. A member of the platform
team cannot be one: it belongs to no organization, and works in one by being
assigned to it.

| Route | Who | What |
| --- | --- | --- |
| `POST /api/v1/platform/organizations` `{"name", "description", "administrator": {…}}` | the team | creates the organization and its first administrator in one step; `organization` and `administrator_id` come back. The caller does not join it |
| `POST /api/v1/platform/organizations/{id}/administrators` `{…}` | the team | makes the account an administrator there: a new account is made in it, an account elsewhere joins it, a member gains the role beside its own. The organization's other administrators are sent a notification. `account_id` comes back; 404 for no such organization |
| `DELETE /api/v1/platform/organizations/{id}` `{"confirm_name"}` | the team | deletes it, with its memberships, groups and assignments; 400 unless it is suspended, `confirm_name` is its name exactly, and it has no project left |

An organization with a project is not deleted: its instances are business
commitments and their history is kept until each project is removed, by its
administrators while the organization runs. Accounts are kept; one left in no
organization signs in to nothing until it is given one.

#### The overview

`GET /api/v1/platform/overview`, for the team, is what its landing page shows,
read as it stands at `at`:

- `servers`: every machine that reported in, as `GET /api/v1/machines` lists them.
- `databases`: the main database (`name` `main`) and each environment's, with
  `size_bytes`, `connections` and `max_connections` as PostgreSQL reports them,
  and this server's own pool (`pool_in_use`, `pool_size`). A database that
  cannot be read within three seconds says why in `error`, and the others are
  still read.
- `jobs`: background work in the main database: `waiting` (due and not taken),
  `oldest_waiting_since`, `running` and `failed`.
- `organizations`: each organization's `members`, `administrators`, `projects`,
  `running_processes` and `waiting_tasks`, and whether it is `suspended`.

CPU, memory, backups and API calls are not read yet.

### Signing in with OIDC

With `OIDC_ISSUER` and `OIDC_CLIENT_ID` set, the API accepts ID tokens from
that identity provider as the bearer token, beside the tokens `/api/v1/login`
issues to local accounts. Metis does not run the sign-in itself. The client
gets an ID token from the provider, for the client ID Metis is configured with,
and sends it as `Authorization: Bearer <id_token>`; Metis checks its signature,
issuer, audience and expiry.

**Which rules check a token** is decided by what the token says it is, before
anything in it is trusted, and those rules alone check it:

| The header's `alg` | The payload | The token is | Checked by |
| :-- | :-- | :-- | :-- |
| an HMAC — `HS256`, as `/api/v1/login` signs | names no `iss` | a local account's | `JWT_SECRET`, its expiry, and the account it names — exactly as without OIDC |
| a public-key signature — `RS256`, `PS256`, `ES256`, `EdDSA` and their kin | — | an ID token | the provider's published keys and algorithms, `OIDC_ISSUER`, `OIDC_CLIENT_ID` and its expiry; then the account linked to its issuer and subject, placed by the organization claim below |
| anything else — an HMAC that names an issuer, `none`, no `alg` | | neither | nothing: refused with 401 |

A token refused by its own rules is not tried against the other rules. So a
token that names the provider as its issuer cannot be signed with `JWT_SECRET`
instead — the provider's rules have no shared secret in them, and the local
rules, which never read an issuer, never see it — and an RS256 token is never
checked against `JWT_SECRET`. Trying one set of rules and falling back to the
other would do exactly that: whatever the stricter rules refused, the looser
ones would decide, and every refusal would carry the second check's reason
rather than the one that applied. What a token says about itself only chooses
the rules; it cannot get it accepted, because those rules read the same header
and claims again and verify them. A token that lies about its kind reaches
rules that refuse it.

**Keep a local administrator.** Because a local account's token works while OIDC
is on, an administrator with a password can still sign in when the provider is
unreachable. Keep one, with a strong password held offline. Turning OIDC on does
not switch local accounts off; delete the ones nobody should use.

**Which organizations somebody is in** comes from the token, in the claim
`METIS_OIDC_ORGANIZATION_CLAIM` names. The claim is one string or a list of
strings, and each value is an organization's **id** — the value
`X-Organization-ID` takes, shown on the Organizations page in Expert mode and
returned as `id` by `GET /api/v1/organizations`. An organization's name is not
matched: two organizations may share one, and a rename would silently move
people. A value that is not the id of an organization here is ignored. The
claim's name is matched exactly, at the top level of the token, so a namespaced
claim such as `https://metis.example.com/organizations` works as written.

```json
{
  "iss": "https://id.example.com/realms/acme",
  "aud": "metis",
  "sub": "f3c1d2e4-…",
  "preferred_username": "ada",
  "email": "ada@acme.example",
  "metis_organizations": ["0199a4c2-5e1b-7c3d-8f00-1a2b3c4d5e6f"]
}
```

Fill that claim at the provider from something your administrators control —
group membership, an attribute only they can set — and never from anything a
person can edit about themselves: whatever it says decides which organizations
they reach.

**The account.** A person's first sign-in creates an account linked to the
token's issuer and subject (`sub`). It is never matched to an existing account
by email or username — an email claim is no proof of the same person across
providers — so a local account with the same address stays a separate account.
The new account is named after `preferred_username`, else the email, else the
subject, with a short suffix when somebody already has that username, and takes
its name and email from the token. It holds **no role**: the task inbox —
listing, claiming and completing tasks — needs none. An administrator of one of
its organizations grants Designer, Operator or Administrator there afterwards,
and a platform administrator can grant one in every organization (see *Roles:
in one organization, or in every one*); a `roles` claim in the token grants
nothing. Changing the password in Metis is
refused with "change it at your identity provider", and so is setting one with
`--reset-password`, which names the provider to reset it at: a password here
would be a way in that the provider does not control.

**Memberships follow the claim.** A request is admitted only to the
organizations its own token's claim names; `X-Organization-ID` chooses among
them, and without it a request works in the first one the claim lists. Each
sign-in also makes the account's memberships match the claim: an organization
the provider stops naming is left, one it starts naming is joined. Every
membership such an account has came from its claim — Metis has no action that
adds an existing account to an organization — so nothing an administrator did
is undone, and local accounts are never touched. A token already issued still
names what it named until it expires, and organizations are never created from
a claim.

**Removing somebody** is done at the provider: take the organization out of
their claim, or take them out of the provider. Deleting their account in Metis
does not stop them — while the provider still places them in an organization
here, their next sign-in creates a new account under a new username, and the
deleted one's history stays with it.

**When somebody is refused.** A person whose claim places them in no
organization here is authenticated but not admitted, so the answer is **403**
with the reason, and no account is created for them:

| They are told | Cause | Fix |
| :-- | :-- | :-- |
| "…has not been told which ID-token claim lists their organizations…; an operator has to set METIS_OIDC_ORGANIZATION_CLAIM" | The setting is unset. The server also warns once at boot. | Set it to the claim's name and restart. |
| "the ID token from your identity provider has no \"metis_organizations\" claim…" | The provider does not send the claim, or sends it under another name. | Add the claim at the provider (a mapper, a rule, an action), or correct the setting. |
| "none of the organizations named in the \"metis_organizations\" claim of your ID token exists here…" | No value is the id of an organization here: a name instead of an id, a typo, another installation's ids, an organization since deleted. | Send the organization's id. |

The operator sees one warning per person and claim for as long as the refusal
is remembered, with the reason, the issuer and the claim — never the subject or
the email:

```json
{"level":"warn","issuer":"https://id.example.com/realms/acme","claim":"metis_organizations","reason":"forbidden: none of the organizations named in the \"metis_organizations\" claim of your ID token exists here; …","message":"Refused a sign-in through the identity provider: it does not place the person in any organization here"}
```

A token that does not verify — wrong issuer, audience or signature, or
expired — is still a 401.

Two things to know before changing anything. `METIS_AUTH_CACHE_TTL` (5s by
default) is also how long a sign-in's placement is reused, so an organization
deleted in Metis stops being reachable within it; a changed claim takes effect
with the first token that carries it. And the link is the issuer and the
subject together: pointing `OIDC_ISSUER` at a different issuer URL, even for
the same provider, gives everybody a new account at their next sign-in.

## The Go SDK

```bash
go get github.com/gsoultan/metis-sdk
```

The SDK lives in its own repository,
[gsoultan/metis-sdk](https://github.com/gsoultan/metis-sdk), and has **no
dependencies outside the standard library** — importing it does not pull the
engine's dependency graph into your build. It versions independently of the
server; see its README for the full client reference.

```go
client := metis.NewClient("https://bpm.example.com")
if err := client.Login(ctx, "admin", password); err != nil { … }
// or, when the token comes from a secret store:
client = metis.NewClient(url, metis.WithToken(token))
```

## Deploy and start a process

```go
projects, _ := client.ListProjects(ctx)                       // find the project ID
defID, _ := client.ImportDefinition(ctx, projectID, bpmnXML)  // BPMN 2.0 XML
instanceID, _ := client.StartProcess(ctx, projectID, "refund",
    metis.Variables{"amount": 42.50})
```

```bash
curl -X POST $GOBPM/api/v1/definitions/import \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"project_id\":\"$PROJECT\",\"xml\":\"$(base64 < refund.bpmn)\"}"

curl -X POST $GOBPM/api/v1/process/start \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"project_id\":\"$PROJECT\",\"definition_key\":\"refund\",\"variables\":{\"amount\":42.5}}"
```

Redeploying the same process key creates the next version; running instances
keep the version they started with.

**Give the instance your name for the case.** Send `"business_key"` with the
start, such as an order number or a claim reference, and find the instance by
it later with `GET /api/v1/instances?project_id=$PROJECT&business_key=ORDER-4411`.
The key is matched exactly. It is optional and not unique, because two
processes can work on one order. A sub-process started by a call activity
carries its caller's key, so the search finds the whole case. It is at most 255
characters with no control characters; anything else is a 400. It is stored
unencrypted, unlike the variables, because operators search by it, so keep
personal data out of it. REST only for now: the gRPC and Connect start messages
and the Go SDK do not carry it yet.

```bash
curl -X POST $GOBPM/api/v1/process/start \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"project_id\":\"$PROJECT\",\"definition_key\":\"refund\",\"business_key\":\"ORDER-4411\"}"
``` The import **requires** `project_id` — a
definition without a project would be invisible to its own organization under
tenant scoping.

## Messages and signals

A **message** is addressed: the correlation key picks which waiting instance
receives it. A **signal** is broadcast to every instance in the project
waiting on it.

```go
err := client.SendMessage(ctx, projectID, "payment.received", orderID,
    metis.Variables{"paid": true})
err = client.BroadcastSignal(ctx, projectID, "quarter.closed", nil)
```

A message with an empty correlation key reaches no waiting instance. It only
starts the processes whose message start event listens for its name, and is
refused with `400` when none does. To move an instance on, pass its key. A
broadcast to every waiting instance is a signal, which takes an operator.

## Human tasks in your own UI

```go
tasks, page, _ := client.ListTasks(ctx, metis.ListTasksOptions{PageSize: 50})
err := client.ClaimTask(ctx, task.ID)                 // so nobody works it twice
err = client.CompleteTask(ctx, task.ID, metis.Variables{"approved": true})
err = client.UnclaimTask(ctx, task.ID)                // or give it back
```

**Who acts is the token.** Claiming and completing take no user argument: the
server reads the acting user from the `Authorization` header and ignores any
override, so an application acting for many people needs a client per person
rather than one client passing user IDs around, or an inbox app key (below). To hand a task to somebody
specific there is `AssignTask` (`POST /api/v1/tasks/{id}/assign`), allowed for
an administrator or for whoever currently holds the task — and, for a task
nobody was named for, for an operator. The person it goes to must be an account
in the task's organization, must not be barred from the step by separation of
duties, and — when the step is offered to people or teams — must be one of
them, unless an administrator says why not. Whoever does not hold the task
sends a `reason` with an assign, a delegate, a release, a hand back or an edit;
it is kept in the audit trail beside who did it.

**Delegating** (`POST /api/v1/tasks/{id}/delegate`) is different from
assigning: the holder stays the task's `owner`, the delegate works on it and
hands it back with `POST /api/v1/tasks/{id}/resolve`, and only the owner
completes it. `GET /api/v1/tasks/delegated` lists what the caller delegated
that has not come back. These routes are REST only.

**Who may take a task.** A task with an assignee is its assignee's to
complete. One offered to candidate users or groups may be claimed and
completed by those people and the members of those groups. One that names
nobody — no assignee, no candidates — is an administrator's or an operator's:
anybody else claiming, completing or handing it on gets a 403 that says the
task has no assignee and no candidates and who can take it, and
`ListTasksByCandidates` lists it only for them. That holds for a manual task
as for a user task: a manual step names its assignee and candidates the same
way, in the designer and in a BPMN file (`camunda:assignee`,
`camunda:candidateUsers`, `camunda:candidateGroups`). `METIS_ALLOW_UNASSIGNED_TASK_CLAIMS=true`
brings back the old rule, where anybody signed in could take such a task, for
a migration window.

**What a completion may set.** Completing writes the variables back into the
process and the instance moves on — the variables the task's form declares,
and no others. A form declares the `id` of each of its fields, hidden ones
included; a task that names a stored form by its form key declares that form's
fields as well. A completion carrying any other variable is refused with a 400
that names it — *this task's form has no field named amount; a task can set
only the variables its form declares* — and nothing changes: the task stays
open and no variable is set. A task with no form sets no variables, and
completes with none. So the approver of a refund can answer the approval and
cannot rewrite the amount on the way past. To set something new from a step,
give its form the field. `METIS_ALLOW_UNDECLARED_TASK_VARIABLES=true` brings
back the old rule for a migration window.

### Inbox apps: one key that acts for the organization's people

A third-party app that shows people their inbox (a portal, a chat bot, a
mobile app) does not need a key per person. An organization's administrator
makes one key for the app, and each call names the person it acts for:

```
POST /api/v1/inbox-apps          {"name": "Approvals portal", "units": ["Finance"],
                                  "include_inside": true, "can_claim": true,
                                  "can_complete": true, "expires_at": "2027-12-31T00:00:00Z"}
GET  /api/v1/inbox-apps          the organization's apps, never their keys
POST /api/v1/inbox-apps/{id}/rotate   a second key with the same settings
DELETE /api/v1/inbox-apps/{id}   revoke it
```

The key, `mib_…`, is shown once, when it is made. The app then calls the
People routes with it and names the person in the `Metis-Act-As` header, by
person id, username or email:

```
GET  /api/v1/people/tasks              Authorization: Bearer mib_…   Metis-Act-As: ada@example.com
POST /api/v1/people/tasks/{id}/complete
```

Metis signs the call in as that person, as the directory has them now, so it
sees their inbox and may do no more than they may: claim and complete only
what is theirs, and only what the app was allowed (`can_claim`,
`can_complete`). An app reads `me`, `tasks`, `tasks/{id}` and `projects`, and
claims, releases and completes; every other People route, and every route
outside them, refuses its key. A call is refused with a 403 and the reason
when it names nobody, somebody of another organization, somebody deactivated,
or somebody outside the app's units (`all_people` lifts that limit; with
`include_inside` the units inside a named unit count too). A name two people
share is refused too: name them by their person id. A revoked or expired key
is a 401.

Every step the app takes is recorded as the person's, and says through what:
the audit entry's `data` carries `via` (`inbox app Approvals portal`) and
`via_id` (the app's id), and its sentence ends *…, through inbox app
Approvals portal*. A step taken with a person's own API key says *through
their personal API key*.

### A person's own keys: short-lived, and the organization's to allow

A person can still make keys for their own systems (`POST /api/v1/people/keys`
with a `name`, and `days` for how long it lives). Every key now ends: at most
30 days after it is made by default, or 7 or 14 when the organization says
so. A key works the person's inbox (`me`, `tasks`, `projects`, claiming,
releasing and completing) and their push devices, and nothing else. A key
past its end is a 401; make a new one.

An administrator sets the rule for the organization:

```
GET /api/v1/inbox-apps/personal-keys
PUT /api/v1/inbox-apps/personal-keys   {"keys_on": true, "max_days": 14}
```

Shortening the longest life brings forward the end of every key already
made, so none lives longer than the organization now allows; raising it again
gives none its days back. Turning keys off stops every key of the
organization's people at once; turned on again, each works until its own end.
Keys made before this release were given an end 30 days after the upgrade.

The instance's story is readable as plain language:

```go
entries, _ := client.GetTimeline(ctx, instanceID)
// "Task \"Approve the refund\" became available", "admin claimed …", …
```

## Your people: importing them, and your own user ids

A process assigns work to a **username**, and People sign in with project,
username and password. Your application has its own id for each person. Import
it as the person's **external ID** and Metis recognises them by it from then
on, so a rename in your application is a rename here, not a second person.

`POST /api/v1/participants/import` reads a directory from a CSV upload, a JSON
endpoint (`"kind": "http"`) or a query against your own PostgreSQL database
(`"kind": "postgres"`, which needs the Query author role). The fields Metis
reads are `external_id`, `username` (required), `display_name`, `email`,
`groups` and `active`. When your source names them differently, say which is
which instead of reshaping it; a nested JSON field is named by its path:

```bash
curl -X POST "$METIS/api/v1/participants/import/check" -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "project_id": "'"$PROJECT"'", "kind": "http",
    "url": "https://app.example.com/api/users",
    "headers": {"Authorization": "Bearer <your app token>"},
    "mapping": {"external_id": "id", "username": "login", "display_name": "profile.full_name"}
  }'
```

`/import/check` takes the same body as `/import` and writes nothing. It answers
how many rows were read, the fields your source used, and each row that is not
already as Metis has it, with its outcome:

| Outcome | Meaning |
| :-- | :-- |
| `new` | Nobody here has this external ID or username. |
| `update` | Their name, address or active flag changes. |
| `linked` | Found by username with no external ID yet; it is set. |
| `renamed` | Found by external ID under another username. `open_tasks` says how many open tasks name the old one. |
| `shared` | Somebody another organization shares with this one. `detail` says which organization and how the row was matched. |
| `confirm` | May be somebody another organization shares with this one: same username or home email, but nothing your organization recorded for them. `candidate` says who. Not imported until you answer. |
| `conflict` | The username or external ID belongs to somebody else here. Not imported. |
| `invalid` | No username, a bad address, a username named with two external IDs, or one person's rows disagreeing (see below). Not imported. |

**One person, several positions.** An HR export often lists somebody once per
position. Rows with the same external ID, or the same username when they have
none, are one person: the first row's unit, title and manager are their main
position, every other row's unit is one more position, and their teams and
roles are joined. A check lists them once, with `lines` (every line that named
them) and `positions` (`unit`, `title`, `reports_to`, `main`). Their rows must
agree on everything else (username, name, email, active and fields), and may
not put them in one unit twice; otherwise every one of their rows is
`invalid`, because nothing says which row is right. A sync ends a position it
gave before and no longer lists, and leaves positions given by hand alone.

A rename that would leave open tasks addressed to the old username is applied
only with `"move_open_tasks": true`, which readdresses those tasks, held and
offered, to the new one in the same transaction. Without it the row is reported
and nothing about that person changes.

**People shared with your organization.** A row can name somebody another
organization shares with yours and you accepted. The import then reaches that
person instead of making a second one: it puts them on the project's list and
in the groups the row names, and the summary counts them as `shared`.

Each organization has its own address for a person, and one name can be two
people, so a row is matched to a shared person only by what your organization
recorded for them: your external ID for them, then your email for them. A
username or home email in common is only a hint. `/import/check` lists such a
row as `confirm`, with a `candidate`: `id`, `username`, `display_name`,
`email`, `from` (their home organization), `hint` (`username`, `email` or
`username and email`) and `same_username`. An import leaves it out, counts it
as `confirm` and reports it as a problem, until the request answers it:

```json
"confirmations": [{"username": "budi.s", "person_id": "…", "same": true}]
```

As a multipart upload, `confirmations` is that list as a JSON form field.
`same: true` links the row to them and records your external ID and email for
them on the share, so later imports find them with no question, even renamed.
`same: false` brings the row in as somebody new, unless its username is the
shared person's: tasks name people by username, so that row is a `conflict`
until the source changes it. A scheduled sync has nobody to ask: it never
links anybody on a hint, and its run says how many rows wait for a decision.

Your own people come first: a row whose external ID or username is one of
theirs is theirs. Only people shared with your organization are matched, never
anybody else's. Who a shared person is stays with their home organization, so
a row's name, username and active flag are not applied to them, and the
summary's `notes` say where the row differed. The person-field values a row
gives are your organization's own for them: they are kept on the share, beside
the values their home organization keeps. A row that points at two people
(the email of one and the username of another, or your email for somebody you
know by another ID), or that a second row already matched, is a `conflict`. A
sync that stops naming a shared person does not deactivate them: their home
organization decides that.

The organization's People list (`GET /api/v1/organizations/{id}/people`)
gives each shared person a `link`: your `external_id` and `email` for them,
and `linked_at`, `linked_by` and `linked_via` (such as `import (csv)` or
`sync from HR database`), recorded the first time an import matched them.
`DELETE /api/v1/organizations/{id}/people/{person}/link` (an administrator's)
forgets all of it, so the next import asks again; they stay on your projects,
in your groups and with your field values. Their home organization never sees
your link. It sees instead, for each of its people, `elsewhere`: every
organization it shares them with, that organization's ID and email for them and
their positions there, read only and without whom they report to. Those
organizations each see only their own.

A shared person's own inbox (`GET /api/v1/people/projects`) gives each
project the `email` its organization's mail goes to: the address that
organization recorded for them, or their own when it recorded none. The links
a task sends them by mail go to the same address. `GET /api/v1/people/tasks`
answers, beside the tasks, `because`: by task id, `by_name` when the task
names them, and `positions`, their positions in the units the task is offered
to, each with the unit's `group_name`, `kind`, `head` and `title`. Only the
task's own organization's units are among them.

To find the username for one of your ids:
`GET /api/v1/participants?project_id=…&external_id=u-7` answers that person, or
an empty list.

To read the directory a page at a time:
`GET /api/v1/participants?project_id=…&page=2&page_size=50&q=smith` answers one
page, alphabetically by username, with
`"page": {"total": 340, "page": 2, "page_size": 50, "has_more": true}`. `q`
keeps the people whose username, display name or email contains it, ignoring
case, and is at most 200 characters. A page holds at most 200 people. Without
`page`, `page_size` or `q` the answer is the whole directory, as before, and
carries no `page`.

External IDs and usernames are unique **within a project**. Another project,
or another organization, may have its own `u-7`; they are different people, and
neither organization can read or write the other's directory.

## External-task workers: your service does the step

Mark a service task with a topic — in the designer, or in BPMN XML:

```xml
<serviceTask id="charge" name="Reverse the charge" topic="reverse-charge"/>
```

The engine then *publishes* that step as work instead of calling out, and your
service pulls it. The pull model means the engine never needs network access
to your workers — they can live behind any firewall that can reach the
server.

```go
worker := metis.NewWorker(client, "reverse-charge", "billing-service-1",
    metis.WorkerOptions{},          // sensible defaults; see WorkerOptions
    func(ctx context.Context, task *metis.ExternalTask) (metis.Variables, error) {
        // Typed accessors, because JSON has one number type: every number
        // the engine sends is a float64, so a .(int) assertion would panic.
        amount, ok := task.Variables.Float64("amount")
        if !ok {
            return nil, fmt.Errorf("task %s carries no amount", task.ID)
        }
        // … call your payment provider …
        return metis.Variables{"reversed": true}, nil
    })
log.Fatal(worker.Run(ctx))          // polls until ctx is cancelled
```

Semantics worth knowing before production:

- **The handler's budget is the lock.** Its context is cancelled when the
  lock would expire, because past that point another worker may hold the same
  task, and two workers charging the same card is the failure this model
  exists to prevent.
- **Handlers must be idempotent.** If the work succeeds but reporting back
  fails, the lock expires and the engine re-dispatches the task.
- A returned error fails the task with one retry spent; when retries run out
  it stays failed for an operator.
- A panicking handler fails that one task; the worker keeps serving the rest.
- **Work can be taken back while a worker holds it.** When its instance is
  cancelled, or its step is withdrawn, the task is gone, and a report on it is
  answered `{"error": "not found: no such external task"}`. When the instance
  ended some other way with the work still parked — a terminate end event on
  another branch — the report is answered `{"error": "invalid argument: This
  work belongs to an instance that has ended (completed); it is no longer
  wanted."}`, nothing the worker sent is written, and the work is taken off
  the list. Both arrive with HTTP 200 and the refusal in the reply's `error`
  field, on `/complete` and on `/failure`: check `error`, not the status, then
  stop and do not retry. Work of an instance that ended that second way can
  still be fetched until somebody reports on it. A worker whose lock has run
  out is refused for the lock first, whatever has become of the instance, so
  that work stays on the list and is offered again (read from the code, not
  run).

The raw protocol, for any language that speaks HTTP:

```bash
curl -X POST $GOBPM/api/v1/external-tasks/fetch-and-lock \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"topic":"reverse-charge","worker_id":"billing-1","max_tasks":5,"lock_duration_ms":60000}'

curl -X POST $GOBPM/api/v1/external-tasks/$TASK_ID/complete \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"worker_id":"billing-1","variables":{"reversed":true}}'

curl -X POST $GOBPM/api/v1/external-tasks/$TASK_ID/failure \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"worker_id":"billing-1","error_message":"card declined","retries":2,"retry_timeout_ms":10000}'
```

Durations on this API are always suffixed `_ms` — the unit is part of the
field name because an unsuffixed `lock_duration` has already been misread
once inside this codebase.

### Seeing who serves a topic

Each fetch records its worker against the topic. Send `worker_version` with the
fetch, such as your SDK's or your build's version, and it is shown beside the
worker; 64 characters at most and no control characters, or the fetch is
refused in its `error` field.

```bash
curl $GOBPM/api/v1/external-task-workers -H "Authorization: Bearer $TOKEN"
```

```json
{"live_window_seconds": 120, "topics": [
  {"topic": "reverse-charge", "waiting": 0, "locked": 2, "unserved": false,
   "workers": [{"worker_id": "billing-1", "version": "2.3.0",
                "last_seen_at": "2026-10-21T09:15:02Z", "live": true, "locked": 2}]}]}
```

A worker is `live` when it fetched in the last two minutes, so one that polls
is live even with nothing to do. A topic is `unserved` when tasks wait on it and
no live worker fetches it; an operator is alerted when one stays so for ten
minutes. The list is the caller's organization's, and a worker not seen for
seven days drops off it. Over Connect and gRPC, and from the Go SDK, fetches
are recorded but carry no version yet.

### Extending a lock

Work that can outlast its lock keeps it by extending it, before it runs out:

```bash
curl -X POST $GOBPM/api/v1/external-tasks/$TASK_ID/extend-lock \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"worker_id":"billing-1","lock_duration_ms":60000}'
```

The lock then runs out `lock_duration_ms` from now — not from when it would
have — and the reply says when: `{"lock_expiration":"2026-09-28T10:15:00.123456Z"}`.
So a lock can stay short, and a task whose worker died is offered again soon,
while a worker that is still at it extends for as long as it is working;
extending when half the lock has gone leaves room for a slow request.

- **Only the worker holding the lock, and only before it runs out.** Another
  `worker_id`, or a lock that has run out — even with nobody else holding the
  task yet — is refused with `400` and "… fetch it again". Stop the work: the
  task may already be with another worker, whose completion is the one that
  will be accepted. A lock knows its worker only by `worker_id`, so give each
  worker process its own.
- `lock_duration_ms` is from 1 to 86400000, a day. There is no default: `0`,
  or none, is refused rather than given fetch-and-lock's minute.
- Another organization's task, or one already completed, is `404`.
- Over Connect and gRPC it is `ExtendExternalTaskLock` on `ExternalTaskService`,
  with the same fields. As with that service's other methods, a refusal comes
  back in the reply's `error` field rather than as an error of the call, and
  with no `lock_expiration` beside it: check `error`.
- The Go SDK's worker does not extend locks yet; its handler's budget is still
  the lock it fetched with.

A worker taking tasks off a RabbitMQ bridge's queue extends the same way, with
the `worker_id` its message carries; see [What the bridge publishes, and what a
worker does with it](#what-the-bridge-publishes-and-what-a-worker-does-with-it).

## RabbitMQ: tasks out to a queue, messages in from one

A server can run two things against a RabbitMQ broker, and both are **off
unless whoever runs Metis turns them on**:

- a **bridge** publishes the external tasks of a topic to an exchange, for
  workers that consume from a queue rather than poll Metis;
- a **consumer** reads a queue and correlates each message on it as a BPMN
  message, for systems that already publish their events to RabbitMQ.

They are set in the server's environment, not through the API. A bridge sends
a project's work out of the installation, and that is for whoever runs the
servers to decide, not for any organization's administrator. This section is
not part of the SDK's quickstart; the path it describes is exercised against a
live broker by `internal/app/rabbitmq_broker_test.go`.

### Setting one up

1. On the project's **Connectors** page, an administrator adds a *RabbitMQ
   Publisher* connection whose URL names the broker, such as
   `amqps://metis:…@broker.example.com:5671/orders`. That is where the broker's
   password lives: encrypted at rest, never sent back to a browser, and changed
   there. The bridge and the consumer read it from the connection rather than
   from a second copy in the environment.
2. With **Expert Mode** on, the Projects page shows each project's id under its
   name, and the Connectors page each connection's. An entry needs both.
3. Name what to run, and restart:

```bash
METIS_RABBITMQ_BRIDGES='[
  {"project": "0192f0e4-5c1a-7d2e-8f3a-1b2c3d4e5f60", "connection": "0192f0e5-7a2b-7c3d-9e4f-5a6b7c8d9e0f",
   "topic": "reverse-charge", "exchange": "billing", "routing_key": "charges.reverse",
   "lock_seconds": 900}
]'
METIS_RABBITMQ_CONSUMERS='[
  {"project": "0192f0e4-5c1a-7d2e-8f3a-1b2c3d4e5f60", "connection": "0192f0e5-7a2b-7c3d-9e4f-5a6b7c8d9e0f",
   "queue": "payments", "message": "payment.received"}
]'
```

| Setting | |
| :-- | :-- |
| `project` | The project the bridge or consumer acts for. |
| `connection` | A RabbitMQ connection of that project. Another project's connection, or a connection to anything but RabbitMQ, is refused. |
| `topic` (bridge) | The external-task topic to publish, as set on the service task. |
| `exchange`, `routing_key` (bridge) | Where each task is published. Either may be empty, not both: with no exchange, the default exchange delivers to the queue the routing key names. Metis does not declare the exchange; it must exist. |
| `lock_seconds` (bridge) | How long each task the bridge publishes stays locked to it: whole seconds from 30 to 86400, and 300 (five minutes) when it is not set. It is the downstream worker's whole budget, queue time included — see [the worker's budget](#the-workers-budget-is-the-bridges-lock). A value out of range, or not a whole number, refuses the entry. Optional. |
| `queue` (consumer) | The queue to consume. Metis declares it — durable, no arguments — and a dead-letter queue beside it named `<queue>.dlq`. A queue that already exists with other arguments is refused by the broker. |
| `message` (consumer) | The BPMN message name each message is correlated as. |

One setting covers every bridge and consumer, and the *RabbitMQ Publisher*
connector as well: `METIS_RABBITMQ_CONFIRM_TIMEOUT`, how long a publish waits
for the broker to confirm it — a Go duration, `10s` when it is not set. A
publish not confirmed in time is treated as refused.

One bridge per project and topic, and one consumer per project and queue: a
repeat is refused. At start, each entry says so in the log — `Started a
RabbitMQ bridge` or `Started a RabbitMQ consumer`, with its project,
organization, topic or queue, the broker's host and virtual host (never its
password), and a bridge's lock — and then `A RabbitMQ bridge connected to its
broker` or `A RabbitMQ consumer is consuming from its queue`, which it says
again after every reconnection.

When something is wrong:

- **An entry that cannot be read** — not JSON, a setting misspelt or missing,
  an id that is not one, a `lock_seconds` out of range — is named by its
  position, as in `METIS_RABBITMQ_BRIDGES, bridge 2: "topic" is required`, and
  skipped. The others run, and the server starts either way.
- **A project or connection that does not exist, or a connection that cannot be
  used**, is logged with the reason and tried again after 5 seconds, then 10,
  20 and so on, up to every 5 minutes. Fix it and the bridge starts, with no
  restart. The connection is read once, when the bridge starts: a URL changed
  later takes effect at the next restart.
- **A broker that is down**, at start or later, is tried again after 5 seconds,
  then 10, 20 and so on, up to every 5 minutes, each wait varied by up to a
  quarter so that replicas do not come back in step. The log line gives the
  wait as `retryIn`. Once it connects the log says so, and once the connection
  has lasted — to a bridge's next round, or a task forwarded; through a
  consumer's first 5 seconds of consuming — the next outage starts again from
  5 seconds. A broker that takes each connection and drops it before then is
  waited for as if it were down. Nothing is lost meanwhile: tasks wait in
  Metis, and messages wait on the broker.
- **A connection the broker drops** — the broker restarting, the network
  cut — is noticed at once. A bridge connects again at its next round, a
  consumer after about 5 seconds.
- **An exchange that does not exist**, or that the broker's user may not
  publish to, makes the broker close the bridge's channel on the first publish.
  The task is handed back without spending a retry, the rest of that round's
  tasks go back unpublished, and the bridge opens a new channel on the same
  connection at its next round. Until the exchange is there each round hands
  the tasks back again; once it is, the next round forwards them. No restart.
- **A broker that takes a publish and does not confirm it** within
  `METIS_RABBITMQ_CONFIRM_TIMEOUT` — one out of memory or disk, say — is
  treated as having refused it: the task is handed back, the rest of the round
  goes back unpublished, and the next round publishes on a new channel, since
  the broker's late answer about the lost message could be read as its answer
  about the next. The broker may have delivered it all the same, so the worker
  can see it twice.
- **A consumer whose queue is deleted**, which makes the broker cancel it, or
  whose channel the broker closes, says why and consumes again on a new
  channel of the same connection about 5 seconds later, declaring the queue and
  its dead-letter queue again. A dead-letter publish the broker does not
  confirm in time puts the message back on the queue and replaces the channel.

Each problem is logged at `error` the first time, naming the bridge or
consumer and giving the broker's reason. The same problem again is logged at
`debug` until the bridge or consumer is working again — connected anew, a task
forwarded, consuming again — and the next problem after that is at `error`
afresh. What an operator sees:

| Line | Level | When |
| :-- | :-- | :-- |
| `A RabbitMQ bridge connected to its broker` | info | Every connection, the first and each after a loss. |
| `A RabbitMQ bridge could not connect to its broker` | error, then debug | The broker cannot be reached, or dropped the connection the bridge made before its next round; with the reason and `retryIn`. |
| `The broker closed a RabbitMQ bridge's channel or connection; the bridge opens a new one at its next round` | error, then debug | With the broker's reason, such as `the broker closed the channel: Exception (404) Reason: "NOT_FOUND - no exchange 'billing' in vhost '/'"`. |
| `A task was not accepted by the broker and was handed back` | error, then debug | With `taskID` and why: refused, returned as unroutable, or not confirmed in time. |
| `Tasks the bridge fetched and did not publish were handed back` | warn | The rest of a round after a closed channel or a missed confirm, or what was fetched when the bridge stopped. |
| `A RabbitMQ consumer is consuming from its queue` | info | Every time it starts consuming. |
| `A RabbitMQ consumer could not consume from its queue; retrying` | error, then debug | It could not connect, or declare the queue, or start consuming; with the reason and `retryIn`. |
| `A RabbitMQ consumer stopped receiving messages from its queue; it will consume again` | error, then debug | With the broker's reason, or that the broker cancelled the consumer, and `retryIn`. |

### What the bridge publishes, and what a worker does with it

Every 5 seconds each bridge takes up to ten tasks of its topic and publishes
each one as JSON — the task as the external-task API returns it, with its `id`,
`variables`, `worker_id` and `lock_expiration` — with a `task_id` header.
Publishes are confirmed and `mandatory`: a task the broker does not accept,
cannot route to a queue, or does not confirm within
`METIS_RABBITMQ_CONFIRM_TIMEOUT`, is handed back at once without spending one
of its retries, and is offered again at the next poll. So is a task the bridge
had fetched and not yet published when the server stops.

Every message Metis publishes — a bridge's task, a dead letter, a *RabbitMQ
Publisher* step's message — is persistent, so one the broker has confirmed
survives the broker restarting, **if the queue it sits in is durable**. The
queues Metis declares are. Bind a bridge's exchange to a durable queue: a
message in a queue that is not durable goes with the queue, whatever its
delivery mode.

The worker completes the task, or reports its failure, through the
external-task API like any other worker, with the `worker_id` the message
carries, which is `messaging-bridge`:

```bash
curl -X POST $GOBPM/api/v1/external-tasks/$TASK_ID/complete \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"worker_id":"messaging-bridge","variables":{"reversed":true}}'
```

Work that may outlast the bridge's lock extends it the same way, before the
message's `lock_expiration`, with the message's `id` — the `task_id` header
holds it too — and the same `worker_id`
([Extending a lock](#extending-a-lock)):

```bash
curl -X POST $GOBPM/api/v1/external-tasks/$TASK_ID/extend-lock \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"worker_id":"messaging-bridge","lock_duration_ms":600000}'
```

- **A topic is shared by an organization's projects.** A bridge publishes every
  task of its topic in the project's organization: the same tasks a worker of
  that organization fetching the topic through the API would get. Run one
  bridge per topic per organization, and no API worker on a bridged topic.
- A bridge reads the main runtime. Tasks of processes running in an
  environment of their own are not bridged.
- The message carries the task's variables. Use `amqps://` for a broker outside
  your network.

#### The worker's budget is the bridge's lock

The bridge locks each task when it fetches it, for its `lock_seconds` — five
minutes unless the entry says otherwise — and the lock covers the task's whole
trip: the time its message waits on the queue, and the time the worker takes,
unless the worker extends it. The message's `lock_expiration` says when it runs
out.

Extend before then, not after. Every bridge holds its locks under the one
worker id, `messaging-bridge`, so a lock cannot tell one delivery of a task
from the next. Once `lock_expiration` has passed, the bridge may have fetched
the task again and published it to another worker, and an extension that
arrives after that extends the new delivery's lock: its answer does not say the
task is still yours. A worker past its message's `lock_expiration` — or past
the time its last extension answered — should treat the task as lost.

A task still open when its lock runs out is published again at the bridge's
next round, and only one completion is accepted. So a worker that takes longer
without extending, or a queue that backs up for longer, means the same task
delivered twice and done twice — harmless only if the handler is idempotent,
which any external-task worker's must be. It was a fixed 30 seconds, which a
queue that backed up at all ran through, so the backlog multiplied itself.

Set `lock_seconds` above the longest the queue is expected to back up plus the
longest the work takes. A longer lock has one cost: a task whose message is
lost — the queue purged, or, since the bridge publishes its messages as
transient, a broker that restarted with them still queued — is published
again only once its lock runs out, and so is the task of a worker that died.

### What the consumer expects

Each message is a JSON object. Its `correlation_key` field — or, without one, a
`correlation_key` header — picks the waiting instance, and the whole object is
merged into that instance's variables, as with `SendMessage`. With no key at
all it reaches every instance waiting on that message name, and starts any
process whose message start event names it.

- A message is acknowledged once it has been correlated, or parked on
  `<queue>.dlq` with the reason: a body that is not a JSON object, or a correlation that
  failed three times. The parked copy keeps the original body. A message no
  instance is waiting for is acknowledged and dropped, as it is when sent
  through the API.
- Messages are taken one at a time and acknowledged only once handled. One
  interrupted by a shutdown goes back on the queue.

### More than one replica

Give every replica the same list. Replicas consuming one queue are competing
consumers, so each message reaches one of them, and a bridge's fetch locks the
tasks it takes, so two replicas never publish one task inside its lock. See
[`recovery.md`](recovery.md) §2.1.

## Watching instances

```bash
curl -H "Authorization: Bearer $TOKEN" $GOBPM/api/v1/instances/$ID        # status + variables
curl -H "Authorization: Bearer $TOKEN" $GOBPM/api/v1/instances/$ID/audit  # the timeline
curl -H "Authorization: Bearer $TOKEN" $GOBPM/api/v1/instances/$ID/path   # execution path + frequencies
curl -H "Authorization: Bearer $TOKEN" $GOBPM/api/v1/instances/$ID/deviations  # what was done outside its process
```

`/audit` answers `{"entries": [...], "total": N}`: at most 1,000 entries, the
newest of the trail, oldest first, and how many the trail holds in all.
`?limit=` asks for fewer, and `?offset=` skips that many of the newest, so the
page before is `?offset=1000`. A larger limit is given 1,000. `/path` counts
every visit however long the trail is.

`/deviations` answers `{"deviations": [...]}`, oldest first, with a row for each
thing done to the instance that its process did not decide — a hand-over by
somebody who did not hold the task, a migration's skip, cancel or hold, a
waive, cancel or hold of the one instance in place, a step
started inside an ad-hoc sub-process — saying who did it and why, and what
changed on the task or instance where something did, to anyone signed in to the instance's organization; another organization's
instance is a 404.

Five things about a row's shape, and about reading one, that a client can rely on:

- `actor` is a username, exactly as the account has it — a space at either end
  included, since that is a different name — and no account id is returned. The server acting with
  nobody signed in is written as `System`, which an account may also be called,
  so `actor_is_server` says which it was: `true` exactly when the row names no
  account, `false` for every row a signed-in account made, whatever its name.
  It is always present.
- `before`, `after` and `details` are always objects, `{}` when the row has
  nothing to put in one, so `row.before.tasks` can be read without asking
  first whether there is a `before`.
- The row of an act is written once and never changed. A `hold` row says the
  hold was placed; whether it is still open is the status of the incident it
  names in `after.incident.id`, read from `GET /api/v1/incidents/$ID`. What
  writes no row at all, and why, is in
  [Changing a process that is already running](process-change-in-flight.md#audit).
- **Read `status` before counting a row as something done.** A waive that
  waits for a second administrator has a row with `status: "pending_approval"`
  and a `request_id`. That one row is changed once, when its request is
  decided: to `applied`, with `approved_by` and `decided_at`, or to `rejected`,
  `expired` or `stale`, which say the waive was asked for and not made. Every
  other row is `applied`.
- **A waive that waits can be read before it is decided.** Anyone signed in to
  the instance's organization reads its row here: the reason, the values it
  asks for (`after.variables`), who asked and the request's id. Only an
  administrator can read or decide the request itself
  (`GET /api/v1/deviation-requests/{id}`). The rows of requests that were
  never carried out — rejected, expired, stale — stay in this answer too.

`GET /api/v1/events` is a server-sent-events stream for live updates, which
is how the built-in UI avoids polling.

## Waiving, cancelling or holding one instance

An administrator can deal with one running instance outside what its process
says: waive the step it waits at, cancel it, or hold it for somebody to
decide. What each does, and what each refuses, is in
[Changing a process that is already running](process-change-in-flight.md#in-place-waive-cancel-and-hold);
what an operator does with it is in
[the runbooks](runbooks.md#waiving-cancelling-or-holding-one-instance). This
is the request and the reply.

```bash
# Preview: what would it do, and can it be done? Nothing is changed.
curl -X POST $GOBPM/api/v1/instances/$ID/deviations \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"kind":"waive","node_id":"opsApprove","reason":"the operations manager is on leave","outputs":{"approved":true}}'

# Apply: the same request, with the plan's visit_key and "dry_run": false.
curl -X POST $GOBPM/api/v1/instances/$ID/deviations \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"kind":"waive","node_id":"opsApprove","reason":"the operations manager is on leave","outputs":{"approved":true},"visit_key":"dv1-…","dry_run":false}'
```

REST only. Connect and gRPC have no such call.

**Who may call it.** An account holding Administrator in the organization the
request is for: on its membership there, or on the account, for one that
belongs to that organization. A preview takes the same, because it reads the
instance. The roles legend (`GET /api/v1/roles`) lists the action as
`DeviateInstance`, under Administrator, among the instances' actions.

The organization the request is for is the one `X-Organization-ID` names, or
the account's first membership without it, so an account in several
organizations names the instance's:

| The header names | Answer |
| :-- | :-- |
| the instance's organization, where the account is an administrator | the plan, or the apply |
| the instance's organization, where the account is not an administrator | 403 |
| another organization the account administers | 404: the instance is not in it |
| an organization the account does not belong to | 401 |

**The request.**

| Field | |
| :-- | :-- |
| `kind` | `waive`, `cancel` or `hold`. |
| `node_id` | The step's id, at most 255 characters. Needed for a waive and a hold. A cancel names the step the instance is to be ended at, and leaves it out only for an instance that waits at no step. |
| `reason` | Why. Needed for all three, at most 2,000 characters, the spaces around it dropped. Kept with the record. |
| `outputs` | A waive only: what the waived step counts as, as an object of values by the id of a field of the step's form. At most 50 values, at most 64 KiB as JSON, no `null`, a name of at most 255 characters. |
| `visit_key` | The `visit_key` of the plan that was previewed. Needed to apply. At most 255 characters; the server's own are 36. |
| `dry_run` | Only the JSON boolean `false` applies. Left out, `true` or `null` is a preview. |

**How the body is read.** Strictly, because how it is read decides whether an
instance is changed:

- One JSON object and nothing after it, at most 256 KiB.
- Only those six fields, each named exactly as above and given once.
  `"DRY_RUN": false`, `"dryRun": false` and `dry_run` given twice are refused,
  not read as a preview. `instance_id` in the body is refused: the instance
  comes from the address.
- Inside `outputs`, a name given twice in one object is refused too, at any
  depth: `"outputs": {"amount": 250, "amount": 10}` is not read as 10. An
  output decides which branch a gateway takes.
- Each field holds the kind of value it takes. `"dry_run": "false"` and
  `"dry_run": 0` are refused.
- Anything else is a 400 with one sentence: *this request could not be read:
  send one JSON object with kind, reason, node_id (a cancel may leave it out),
  and for a waive outputs; to apply a plan add its visit_key and "dry_run":
  false; name each field exactly and once*. An empty body is that 400, never a
  preview. `{}` can be read, and is refused for its kind: *kind must be waive,
  cancel or hold*.
- The switch is the top-level field only. `?dry_run=false` in the address is
  ignored. A `dry_run` inside `outputs` is an output of that name (read from
  the code, not run).
- `Content-Type` is not examined: the body is read as JSON whatever the
  header says. A byte-order mark before the object is refused. (Both read
  from the code, not run.)

**The reply to a preview** is the plan:

```json
{
  "plan": {
    "instance_id": "0199…",
    "kind": "waive",
    "scope": "task",
    "node_id": "opsApprove",
    "node_name": "Operations approve",
    "visit_key": "dv1-…",
    "open_work": [
      { "task_id": "0199…", "name": "Operations approve", "node_id": "opsApprove",
        "node_name": "Operations approve", "status": "claimed", "assignee": "ollie" }
    ],
    "open_work_in_all": 1,
    "outputs": { "approved": true },
    "decision_points": [
      { "node_id": "decide", "node_name": "Approved?", "kind": "gateway",
        "reads": ["approved"], "reads_in_all": 1,
        "supplied": ["approved"], "missing": [], "missing_in_all": 0,
        "has_default_flow": false, "analysed": true }
    ],
    "decision_points_in_all": 1,
    "missing": [],
    "missing_in_all": 0,
    "called_instances": [], "called_instances_in_all": 0,
    "requires_second_approver": true,
    "refusals": [],
    "warnings": ["“Operations approve” is with ollie, who will be told it was withdrawn."],
    "applicable": true
  },
  "applied": false,
  "replayed": false
}
```

- **`applicable`** is the answer to "would an apply be made": nothing refuses
  the plan. Read it, and never infer it from an empty list.
- **`refusals`** is every reason the act cannot be made, each a sentence;
  **`warnings`** is what to know before applying. A plan that refuses is still
  a 200 to a preview.
- **`visit_key`** is what an apply sends back.
- **`open_work`** is the open tasks where the act is made: the step's for a
  waive and a hold, every open task of the instance for a cancel. A waive and
  a cancel take them; a hold takes none, and lists them to show what is
  waiting there. A holder is named
  by username; no account id is returned.
- **`outputs`** echoes the outputs as the server read them, in the preview and
  in the apply. It is where a client confirms what was read.
- **`decision_points`** is the places in the process that decide from a field
  the waived step's form declares, each with what it reads of those fields
  (`reads`), which of them the waive gives (`supplied`) and which it does not
  (`missing`). `kind` is `gateway`, `conditional_event`,
  `completion_condition`, `decision_table`, `collection` or `called_process`.
  `analysed: false` means what the place reads could not be told in full: its
  lists hold what could be told, and may be short.
- **`missing`** is the complete list of what a waive has still to supply, each
  name in full, whenever the waive can be made: at most 50 names, each to 255
  characters. A waive that would need more, or a longer name, is refused for
  that, and the list is then cut.
- **`called_instances`** is, for a cancel, the ids of the processes this
  instance started that have not ended: the 200 with the lowest ids, and
  `called_instances_in_all` is how many there are.
- **`requires_second_approver`** is `true` on every plan of a waive and
  `false` on a cancel's and a hold's. `true` means an apply will not make the
  act: it will ask for it, and answer 202.
- `scope` is `task` for a waive and `instance` for a cancel and a hold.
- Every list is `[]` and `outputs` is `{}` when empty; nothing is `null`. Left
  out when empty: the plan's `node_id` and `node_name` for a cancel that names
  no step, and a task's `assignee` and `iteration_id`.

**The lists are the first of what there is.** A plan has a size whatever the
process. It lists at most 100 decision points (those missing a value first,
then those that could not be read), 200 open tasks, 200 called instances, 50
missing names, and ten names in each of a point's lists, each shown to 64
characters. The counts beside them are of everything:
`decision_points_in_all`, `open_work_in_all`, `called_instances_in_all`,
`missing_in_all`, and a point's `reads_in_all` and `missing_in_all`. They are
exact, except that a point's own two counts may count a name twice where
several steps of a definition share an id; never too few. `refusals` and
`warnings` are bounded the same way: they speak of the first ten decision
points of a kind and of each task the plan lists, and count the rest in a
sentence.

**Read `applied`, not the status alone.** A waive needs a second
administrator. Its apply is answered **202**, with `applied: false` and
`pending_approval`, and nothing about the instance has changed. A client that
treats every 2xx as "done" will take a waive for made when it was only asked
for; one that treats only 200 as success will take the 202 for a failure. Read
`applied`. Until this release the field `requires_second_approver` was always
`false` and an apply of a waive answered 200 with `applied: true`.

**The reply to an apply of a waive** is the plan, `"applied": false`, the row
that waits under `deviation`, and the request under `pending_approval`:

```json
{
  "plan": { "…": "as above" },
  "applied": false,
  "replayed": false,
  "deviation": {
    "id": "0199…", "kind": "waive", "scope": "task", "origin": "in_place",
    "status": "pending_approval", "node_id": "opsApprove", "node_name": "Operations approve",
    "actor": "boss", "actor_is_server": false,
    "reason": "the operations manager is on leave",
    "before": {}, "after": { "variables": { "approved": true } },
    "details": { "open_work": 1, "decision_points": 1 },
    "run_id": "0199…", "request_id": "0199…", "created_at": "2026-10-04T09:12:00Z"
  },
  "pending_approval": {
    "request_id": "0199…",
    "status": "pending_approval",
    "requested_by": "boss",
    "expires_at": "2026-10-07T09:12:00Z",
    "because": ["“Operations approve” would be waived: nobody performs it, and the process moves on"]
  }
}
```

No task is named on the row and none is withdrawn: who holds the work is
recorded when the waive is made. `pending_approval` is absent from every other
reply of this route. What happens next is in
[Requests for a second administrator](#requests-for-a-second-administrator).

**The reply to an apply of a cancel or a hold** is the plan it was applied
with, `"applied": true`, and the record under `deviation`, exactly as
`GET …/deviations` returns that row. A waive that has been approved is
answered in the same shape when its apply is sent again, as a replay. This is
that reply; the record is the row that waited, now naming who approved:

```json
{
  "plan": { "…": "names the act and lists nothing, as every replay's does" },
  "applied": true,
  "replayed": true,
  "deviation": {
    "id": "0199…", "kind": "waive", "scope": "task", "origin": "in_place",
    "status": "applied", "node_id": "opsApprove", "node_name": "Operations approve",
    "task_id": "0199…", "actor": "boss", "actor_is_server": false,
    "reason": "the operations manager is on leave", "approved_by": "deputy",
    "before": { "tasks": { "0199…": { "status": "claimed", "assignee": "ollie" } } },
    "after": { "tasks": { "0199…": { "status": "canceled" } },
               "variables": { "approved": true } },
    "details": { "withdrawn": 1, "tasks_listed": 1, "decision_points": 1 },
    "run_id": "0199…", "request_id": "0199…", "audit_entry_id": "0199…",
    "created_at": "2026-10-04T09:12:00Z", "decided_at": "2026-10-04T11:40:00Z"
  }
}
```

`actor` is who asked, and `approved_by` who approved.

**A retried apply acts once.** The same request sent again — the same kind,
step, reason, values and `visit_key` — is answered `"replayed": true` with the
record the first one wrote, and nothing is done again. This does not expire.
For a waive that still waits, the answer is the 202 again with
`"replayed": true` and the same `request_id`, to the account that asked; once
it is approved, the same request is answered 200 with `"applied": true,
"replayed": true`. Anybody else asking for the same waive, and the requester
asking for something else on the visit, gets a 400 naming the request that
waits: *A request to waive “Operations approve” is already waiting for approval
(request 0199…, asked by boss); approve or reject that one.* A request that
waited past its deadline holds nothing: the same apply closes it and makes a
fresh one.
The plan of a replayed reply names the act and lists nothing: its lists are
empty and its counts are zero, and neither says there was nothing. A different
request naming a `visit_key` that has had its act is a 400 that says who
acted: *this step was already waived by boss*.

So the route is safe to retry with no `Idempotency-Key`. If a client sends one
anyway (`TestAnIdempotencyKeyOnADeviationFollowsTheHeadersOwnRules` runs the 409
and the replay of a 400 on this route; a replayed 403 or 500, and the last
point, are read from the header's code, not run here):

- A preview and its apply are different bodies. Sent under one key, the second
  is refused by the header's own check with a plain-text 409, before the
  route sees it. Use a new key for each request.
- The first answer under a key is kept for 15 minutes and returned again,
  with `Idempotency-Replayed: true`, whatever its status: a 400, a 403 or a
  500 comes back after its cause is fixed. Send a new key after fixing. A
  waive's 202 is kept the same way, and comes back as a 202 for those 15
  minutes **even after the request has been approved**. Do not poll an apply
  under one key to learn whether a waive was made: read the request.
- The header and the `replayed` field are different signals. The header's
  replay returns the first body unchanged, so its `replayed` may read `false`.
- A retry under the same key while the first is still waiting for the
  instance's lock waits up to ten seconds and is then answered 408, or 503 if
  the first was abandoned. Both are plain text.

**Statuses.** Branch on the status, never on the text of a reply.

| Status | When | Body |
| :-- | :-- | :-- |
| 200 | A preview, whether or not its plan refuses. An apply of a cancel or a hold. A replay of an act that was made, an approved waive among them. | as above |
| 202 | An apply of a waive that makes a request, and the same apply sent again by whoever asked while it waits. Nothing has changed. | as above, with `pending_approval` |
| 400 | The body could not be read, or is over 256 KiB. The id in the address is not an id. The command is malformed: no kind, no step for a waive or a hold, a `node_id` or a `visit_key` longer than 255 characters, outputs on a cancel or a hold, a `null` or unnamed output, more than 50, an apply with no `visit_key`. An apply whose plan refuses: the refusals, joined by a space. An apply that comes too late: *this instance has moved since you previewed it; preview again*, *this instance is cancelled, so it can no longer be waived; preview again*, *this step was already waived by boss*. A waive of a visit a request already waits for, asked by anybody but its requester or for something else. A suspended instance. (A waive whose value fits no branch of a gateway is no longer found here: it is the approval's 400.) | `{"error": "invalid argument: …"}` |
| 401 | No token. | the plain text `Unauthorized` |
| 403 | Signed in, and not an administrator of the organization the request is for. Or an administrator whose token names no account, applying a waive: *asking for and giving a second administrator's approval needs an account, and this request carries none*. | `{"error": "forbidden: this needs the ADMIN role, which your account does not hold in this organization; an administrator here can grant it"}` |
| 404 | The instance is not in the organization the request is for, or there is no such instance: the same words for both. | `{"error": "not found: no such process instance"}` |
| 500 | The server failed after the request was accepted. What the act had done is rolled back, unless the failure came at the commit itself. Send the same request again: it acts, asks or replays. | `{"error": "recording the request to waive “Review the claim”: …"}` |

Four things about them:

- **A 400 carries a sentence and no machine-readable code.** The same status
  covers a request to correct and an instance to preview again.
- **The route itself never answers a conflict status.** What was already
  done, and work that has moved, are 400s. A request sent with an
  `Idempotency-Key` can still meet the header's own 409 and 408 on this
  route, in plain text, before the route sees it.
- **A 500's text is not a status.** It keeps the cause as words, and may
  contain `not found:`, the instance's id, step ids and a decision's key.
- **The body is read before the caller is checked**, as on every route. A
  signed-in account that is not an administrator and sends a body that cannot
  be read gets the 400 for the body. Nothing of any instance has been read by
  then. With a readable body it gets the 403, whatever instance it names.

Answers from in front of every route are plain text, not JSON: 413 for a body
declared larger than 2 MiB (between 256 KiB and 2 MiB is the route's 400), 429
from the rate limit, 503 when the server is at its limit of requests in
flight (read from the code, not run on this route).

**Numbers.** `outputs` is decoded as a task completion's variables are: every
number is a float. Two spellings of one number (`250`, `250.0`, `2.5e2`) are
the same request, and replay. `"250"` is not `250`. Two whole numbers past
2^53 that round to the same float are the same request too
(`TestTwoWholeNumbersPastTheFloatsPrecisionAreOneRequest`): send a large
identifier as a string.

**No deadline on the server.** An apply waits for the instance's lock, and for
the rows of the tasks it withdraws, for as long as the client stays. While it
waits it holds one of the server's 128 slots for requests in flight. Set a
timeout in the client, and send the same request again afterwards: it either
acts or replays.

**What a worker meets.** A cancel withdraws the work an instance has parked
for outside workers. A worker that then reports on it is told, as of any
withdrawn work, HTTP 200 with `{"error": "not found: no such external task"}`.
See [External-task workers](#external-task-workers-your-service-does-the-step).

## Requests for a second administrator

Two applies do not make their change. They record a **request**, answer 202,
and the change is made when a different administrator approves — or, in an
organization the operator has named as having one administrator and that
nobody else administers, when the administrator who asked approves it with a
reason (`self_approved: true`):

- a waive of a step of one instance
  (`POST /api/v1/instances/{id}/deviations`, [above](#waiving-cancelling-or-holding-one-instance));
- a migration whose plan says `requires_second_approver: true`
  (`POST /api/v1/definitions/versions/migrate`,
  [below](#a-migration-that-waits)).

What asks, what an approval does and what the control does not cover are in
[Changing a process that is already running](process-change-in-flight.md#a-second-administrator);
what an approver does is in
[the runbooks](runbooks.md#approving-a-request-for-a-second-administrator).
This is the four routes that read and decide a request.

```bash
curl -H "Authorization: Bearer $TOKEN" "$GOBPM/api/v1/deviation-requests"            # what waits
curl -H "Authorization: Bearer $TOKEN" "$GOBPM/api/v1/deviation-requests/$REQUEST"   # one, whole
curl -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"reason":"checked with the process owner"}' "$GOBPM/api/v1/deviation-requests/$REQUEST/approve"
curl -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"reason":"the approver is back tomorrow"}' "$GOBPM/api/v1/deviation-requests/$REQUEST/reject"
```

REST only. Connect and gRPC have no such calls, and no migrate call either.

**Who may call them.** An administrator of the organization the request is
for, as on the route above: the role held there or on the account, and
`X-Organization-ID` for an account in several. The roles legend lists them as
`ListDeviationRequests`, `GetDeviationRequest`, `ApproveDeviationRequest` and
`RejectDeviationRequest`. The service asks the same again and also needs the
caller to have an account. A request of another organization, and one whose
project was deleted, is answered as one that does not exist: 404, *no such
request*.

**The requester cannot approve their own request.** They are told apart from
the approver by account id, not by name. The one exception is an organization
the operator has named as having one administrator, and only while nobody
else administers it
([the runbooks](runbooks.md#an-organization-with-one-administrator)). The
requester can reject their own request while it waits, which is a withdrawal
(`TestARequesterAloneInTheOrganizationMayAlwaysWithdraw`).

### The queue

`GET /api/v1/deviation-requests` answers
`{"requests": [...], "total": n}`, newest first.

| Query | |
| :-- | :-- |
| `status` | One of `pending_approval`, `approved`, `applied`, `interrupted`, `stale`, `rejected`, `expired`. **Left out or empty, it is `pending_approval`.** No call lists every status. |
| `project_id` | Narrows to one project. A project the organization does not have lists nothing. |
| `page`, `page_size` | Whole numbers, at most 1,000,000 each. The page size is 50 unless given and at most 200. |

- **`status` is as the request reads now**, not as it is stored. A request
  past its deadline is listed under `expired`, and not under
  `pending_approval`, before anything has recorded the expiry. `total` counts
  the same way.
- **A listed request is not whole.** It has `id`, `kind`, `status`,
  `project_id`, `requested_by`, `reason`, `expires_at`, `self_approved`,
  `outcome`, `created_at`, the ids its kind has and the decision when there is
  one. It never has `command`, `plan`, `because`, `instances`,
  `instances_in_all` or `unavailable`. Read the request by id for those. So a
  client that wants to show a step's name beside each row makes one read per
  row.
- `requests` is `[]` when there are none.

### One request

`GET /api/v1/deviation-requests/{id}` answers `{"request": {...}}`:

```json
{
  "request": {
    "id": "0199…",
    "kind": "instance_waive",
    "status": "pending_approval",
    "project_id": "0199…",
    "instance_id": "0199…",
    "requested_by": "boss",
    "reason": "the operations manager is on leave",
    "because": ["“Operations approve” would be waived: nobody performs it, and the process moves on"],
    "instances": [],
    "instances_in_all": 0,
    "command": { "instance_id": "0199…", "kind": "waive", "node_id": "opsApprove",
                 "reason": "the operations manager is on leave",
                 "visit_key": "dv1-…", "outputs": { "approved": true } },
    "plan": { "…": "the plan as the requester previewed it, and because" },
    "expires_at": "2026-10-07T09:12:00Z",
    "self_approved": false,
    "outcome": {},
    "created_at": "2026-10-04T09:12:00Z"
  }
}
```

| Field | |
| :-- | :-- |
| `kind` | `instance_waive` or `migration`. |
| `status` | As the request reads now. See [a request's life](process-change-in-flight.md#the-request). |
| `instance_id` | A waive only. |
| `source_definition_id`, `target_definition_id` | A migration only. |
| `requested_by` | A username. No view carries an account id. |
| `reason` | A waive's reason as typed. For a migration: the reasons its decisions gave, in the order of their steps' ids; then `acknowledged the loss of …`; then `redirected “a” to “b”, …`. Each part lists ten and counts the rest. A migration that types, acknowledges and redirects nothing says what its plan said. |
| `because` | Why it needs a second administrator, one sentence each. For a migration, the plan's `second_approver_reasons`. Always a list. |
| `command` | What an approval carries out. For a waive: `instance_id`, `kind`, `node_id`, `reason`, `visit_key`, and `outputs` when there were any. For a migration: `source_definition_id`, `target_definition_id`, `node_mapping`, `node_actions`, `instances`, `acknowledge` — and `instances_in_all` beside `instances`, which lists the first 200 the migration named, as the field of the same name below does. |
| `plan` | The plan **as the requester was shown it** when they asked, under the names the preview used, with `because` added. Every list it cuts short has its count beside it: for a waive, at most 100 decision points, ten names at a point, 200 open tasks and 50 missing names, as in any [plan](#waiving-cancelling-or-holding-one-instance). An approval does not act on it: it plans again. |
| `instances`, `instances_in_all` | A migration: the instances that had not ended when it was asked for, which are the only ones a run under this request may act on. The list holds the first 200; the count is of all. A waive: `[]` and `0`. |
| `expires_at` | Its deadline, fixed when it was made. |
| `decided_by`, `decided_at`, `decision_reason` | Left out until somebody decides. An expired request has none of them: the clock decided it. A stale request has `decided_at` alone; who found it stale is `outcome.attempted_by`, for a waive and for a migration (a waive says it on the instance's `deviation_stale` entry as well). |
| `self_approved` | Always present. `true` only for a request its own requester approved. |
| `outcome` | An object always, `{}` while it waits. See below. |
| `unavailable` | Only when a stored document can no longer be read. It names which of `command`, `plan` and `instances`; those fields, with `because` and `instances_in_all`, are then left out, not written empty. Such a request can still be read, rejected and withdrawn, and a rejection's answer names what the read names. Approving it is a 500. Why the document did not open is in the server's log, at each read of such a request: the warning *A stored document of a request for a second administrator could not be opened. The request is answered without it and can still be rejected or expire; it cannot be approved.*, with `request`, `document` and `error`. |

Nothing is `null`. The waive's `visit_key` is in `command` and `plan`. Nothing
else the server tells requests apart by is returned.

**`outcome`**, by what became of the request:

| Status | Keys |
| :-- | :-- |
| `applied`, a waive | `deviation_id`: the ledger row. |
| `applied`, a migration | `changed` and `passed_over`: how many instances the run acted on and how many it left alone. `note` when it changed nothing: *every instance the run reached was passed over* or *no instance was active on the version when it ran*. |
| `interrupted` | `changed`, `passed_over` and `error`: one sentence of the server's own. The failure's own words are not kept here; they are in the server's log. After a panic, `count_unknown: true` in place of the two counts: do not print zeros for it. For a run that never reported, `error` alone: *the run did not report back*. `reported_after_sweep: true` on a report a run wrote after it had been marked interrupted (an `applied` request can carry it too). |
| `stale` | `why`, `refusals` (what the plan made at the approval refused) and `attempted_by`, for both kinds. A migration's `refusals` hold at most ten, then one more entry that counts the rest, *and N more refusal(s), not listed here*; a waive's are the plan's own, whole. `why` is one of: the instance moved or ended; the plan now refuses; the migration can no longer be planned (of the instances that no longer run on the version, it names the first five, and a count of the rest); the migration is no longer the one asked for, or an instance arrived; or *boss, who asked for it, no longer administers this organization:* followed by *their account has been deleted*, *their account no longer belongs to it* or *their account no longer holds the administrator role in it*. |
| `rejected`, `expired` | `{}`. |
| any, when `self_approved` | also `self_approved: true`, `other_administrators: 0` and `organization_id`, on a waive's request and on a migration's. |

`passed_over` in an outcome is a count. Which instances they were is in the
reply to the approval and nowhere else.

### Approving

`POST /api/v1/deviation-requests/{id}/approve`. The body is `{"reason": "…"}`,
`{}`, or nothing at all: an approval's note is optional. A rejection takes the
same body, and its reason is required.

**How the body is read.** One JSON object and nothing after it, at most 16
KiB, holding the one field `reason`, named exactly and once, as text of at
most 2,000 characters. Any other field — a command, outputs, a visit key, an
approver's name — is a 400: *this request could not be read: send one JSON
object with a reason, or nothing; name the field exactly and once*. What is
approved is exactly what was asked for.

**Approving a waive** makes it. The reply is the request, `"applied": true`,
the ledger's record under `deviation` and the plan made under the instance's
lock under `plan`:

```json
{
  "request": { "…": "as above, status applied, decided_by, decided_at, outcome.deviation_id" },
  "applied": true,
  "deviation": { "…": "the record, status applied, approved_by" },
  "plan": { "…": "the plan as the instance stood when it was approved" }
}
```

**Approving a migration** runs it, in this call, for as long as the run takes.
The reply has no `deviation`. Its `plan` is the migration's plan as the
migrate route writes it, and it carries `passed_over` and
`passed_over_in_all` ([below](#the-instances-a-run-passed-over)):

```json
{
  "request": { "…": "status applied, outcome.changed, outcome.passed_over" },
  "applied": true,
  "plan": { "…": "the migration's plan" },
  "passed_over": [],
  "passed_over_in_all": 0
}
```

**Read `applied` beside the request's status.** `applied` keeps the migrate
route's meaning: `false` when the run passed instances over and acted on none.
The request reads `applied` all the same, because it is spent.

| Status | When |
| :-- | :-- |
| 200 | Approved and carried out. |
| 400 | The body could not be read, or is over 16 KiB. The id is not an id. The note is over 2,000 characters. |
| 400 | Already decided, nothing written: *deputy approved this on 4 October 2026 11:40 UTC, and it was applied.*, *… rejected this on ….*, *This request expired on ….*, *This request went stale on …: the instance has moved since it was asked for.* (it ends with why the request was closed, as `outcome.why` keeps it), *…; it is being applied.*, *…, and the run stopped part-way: … Ask again for what remains.* |
| 400 | **Recorded first, then refused.** The request is closed and the 400 follows: *This request expired on … before anybody approved it, so nothing was applied. Ask again if it is still needed.* (it now reads `expired`); for a waive *This request no longer holds — … — so nothing was applied. Preview again and ask afresh.*, for a migration *This request no longer holds, so nothing was applied: …. Ask again.* (it now reads `stale`). For a waive the closing is the request, its ledger row and one trail entry; for a migration the request alone. Also recorded first, for both kinds: *The administrator who asked for this, boss, no longer administers this organization, so nothing was applied. It has to be asked for afresh by somebody who does.* (it now reads `stale`). |
| 400 | A waive, nothing written, the request still waits: a gateway with no way out for the values, its sentence followed by *The request is still waiting: reject it, and the waive can be asked for again.*; a suspended instance. |
| 400 | A migration that was approved, whose run its own plan then refused: *invalid argument: the approved migration did not finish: …*. Nothing was moved. The request reads `interrupted`, with `outcome.error`: *the run was refused before it moved anything: the plan made when it came to start refused the migration*. |
| 400 | A self-approval with no reason, where one is allowed: *Say why you are approving your own request: with nobody else to approve it, the reason is the record.* |
| 401 | No token, or an `X-Organization-ID` naming an organization the caller does not belong to. |
| 403 | Not an administrator of the organization. The requester: *You asked for this. A different administrator has to approve it.*, or the longer sentence for an organization with nobody else. A token that names no account. |
| 403 | A migration that was approved and then refused at the gate before anything was moved: *forbidden: the approved migration did not finish: …*. The request reads `interrupted`. |
| 404 | *no such request*. |
| 500 | A migration's run stopped part-way, whatever its cause: `{"error": "the approved migration did not finish: …. Request … now reads interrupted; what its run had done stands, and what remains has to be asked for again"}` and nothing else. Instances were moved. Read the request for `outcome`. |
| 500 | Any other failure of the server's. For a waive nothing was written and the request still waits. |

A refusal carries no reply: a status of 400 or above has `error` and nothing
else, on all four routes (`TestADecidedOrExpiredRequestIsRefusedOverTheAPI`).

### Rejecting, and withdrawing

`POST /api/v1/deviation-requests/{id}/reject`, body `{"reason": "…"}`. Any
administrator of the organization may. Sent by whoever asked, it is a
withdrawal, and there is no other route for one. The reply is
`{"request": {...}}` with `status: "rejected"`, `decided_by`, `decided_at` and
`decision_reason`; a withdrawal reads the same, with `decided_by` the
requester and `self_approved: false`.

| Status | When |
| :-- | :-- |
| 200 | Rejected, or withdrawn. Nothing about any instance changed. |
| 400 | The body could not be read, as for an approval. No reason: *Say why: a rejection keeps its reason with the record.* A reason over 2,000 characters. |
| 400 | Already decided, in an approval's sentences. A migration that is running: *…; it is being applied.* |
| 400 | **Recorded first, then refused**: *This request already expired on ….* It now reads `expired`. |
| 401, 403, 404, 500 | As for an approval. |

### What every one of the four does

- **The body is read before the caller is checked**, as on every route. In
  order: the rate limit, the size of the body and the token (401); the
  `Idempotency-Key`; the body; whether the caller belongs to the organization
  (401); the role (403); and only then the id in the address and the request.
  So an account that is not an administrator and sends a decision that cannot
  be read gets the 400 for the body, which says nothing of any request. With
  a readable body it gets the 403, whether or not there is such a request.
- **`Idempotency-Key`** follows the header's own rules on the two decisions.
  A retry under the same key is the first answer again, with
  `Idempotency-Replayed: true`, for 15 minutes; the same key with another
  body is the header's plain-text 409. One of the refusals that records
  something first is kept like any answer: sent again under its key it is the
  same 400, and nothing is closed twice
  (`TestARefusalThatRecordedSomethingIsAnsweredOnceUnderAKey`). With no key, a
  second approval is the 400 that says who approved, and the first refusal
  that recorded an expiry is followed by the plain *This request expired on
  ….*
- **A 400 carries a sentence and no machine-readable code**, as on the route
  above. Branch on the status, and on the request's `status` read afterwards.
- **No deadline on the server.** An approval of a migration lasts as long as
  its run.

### A migration that waits

`POST /api/v1/definitions/versions/migrate` plans a migration, and applies it
when the body says `"dry_run": false`. Its fields are `source_definition_id`,
`target_definition_id`, `node_mapping`, `node_actions`, `instances`,
`acknowledge` and `dry_run`; what each does is in
[Changing a process that is already running](process-change-in-flight.md#5-what-the-engine-does-now).
Two fields of its plan say whether an apply will be made or asked for:

- **`requires_second_approver`**, always present.
- **`second_approver_reasons`**, left out when nobody is asked: at most ten
  sentences and, when there are more, one last sentence counting the rest.
  They are sentences to show. Do not parse them.

| Status | When | Reply |
| :-- | :-- | :-- |
| 200 | A dry run, whatever its plan says. | `plan`, `"applied": false`, `"passed_over": []`, `"passed_over_in_all": 0` |
| 200 | An apply that needs nobody else. | `plan`, `applied`, `passed_over`, `passed_over_in_all`. No `pending_approval`. |
| 200 | An apply over a version no instance is on, even one that names a skip. | `"applied": true`, nobody passed over, `plan.instances: 0`. Nothing was written and nobody was asked. |
| **202** | An apply whose plan needs a second administrator: the first ask, and the same apply sent again by whoever asked while it waits. | `plan`, `"applied": false`, `"passed_over": []`, `"passed_over_in_all": 0`, and `pending_approval` |
| 400 | The same apply by a different administrator while it waits: *The same migration is already waiting for approval (request …, asked by boss); approve or reject that one.* While its approved run is going: *The same migration was approved by deputy and is being applied now (request …); nothing new was asked for.* | `error` |
| 400 | An apply whose plan refuses: the refusals, joined by `; `. A plan that refuses is not sent for approval, and asks nobody. | `error` |
| 400 | Two asks that met: *The same migration was asked for at the same moment and is already waiting for approval; send this again to be answered with that request.*, or *The same migration has a request that is past its time and could not be closed just now (request …); ask again.* Sending it again answers it. | `error` |
| 400 | The other way round: the route read a plan that needed a second administrator, and by the time the service asked for one the plan no longer did — the instance it turned on finished or passed the step meanwhile: *This migration needs no second administrator; apply it.* Sent again, it applies. | `error` |
| 403 | An apply whose plan came to need a second administrator between the route's reading of it and the service's — an instance reached a step meanwhile: *This migration is not one administrator's to apply (…), so a second administrator has to approve it first; nothing was moved.* Sent again, it is a 202. | `error` |
| 500 | The server failed. An apply that stops part-way names the instance it stopped at and how many had been dealt with; what it had done stands. | `error` |
| 401, 403, 404 | No token; not an administrator of the organization; a version of another organization. The same answer whether or not a request waits. | |

`pending_approval` is the same object as on a waive:
`request_id`, `status`, `requested_by`, `expires_at` and `because`.

**An approval cannot be sent in the body.** A request id or an approver put
there is ignored, and the apply is sent for approval like any other. A
migration that needs a second administrator is applied only by the approve
route (`TestAnApprovalSentInTheBodyIsIgnoredAndMovesNothing`).

**Asking again.** The same migration is the same request: the two versions,
the mapping, each decision and its reason, what was acknowledged and the
instances named. Change any of them and it is another migration, with a
request of its own. A request that waited past its deadline, or was approved
and whose run never reported, holds nothing: the same apply closes it and
makes a fresh request.

### The instances a run passed over

The migrate route's reply, and the reply to an approval of a migration, say
which instances the run left alone:

```json
{
  "passed_over": [
    { "instance_id": "0199…",
      "cause": "left_the_step",
      "steps": [ { "node_id": "opsApprove", "name": "Operations approve" } ],
      "steps_in_all": 1,
      "reason": "It was no longer waiting at \"Operations approve\" when the migration reached it, …" }
  ],
  "passed_over_in_all": 1
}
```

- **`passed_over`** lists at most 200, in the order the run came to them.
  **`passed_over_in_all`** is how many there were. Both are always present on
  the migrate route, `[]` and `0` when the run left nobody. Until this release
  the list held every one and there was no count.
- **`cause`** is one of the eight codes below, never empty. **`reason`** is
  the same thing as an English sentence, and stays: say `reason` for a
  `cause` you do not know.
- **`steps`** is the steps the cause is about, as `{node_id, name}`: at most
  ten, in the order of their ids, `[]` for a cause about no step.
  **`steps_in_all`** is how many there were. `name` is the step's name in the
  version the instance runs, or its id where it has none. Each of the two is
  cut at 255 characters, so a `node_id` here is for showing, not a key to
  send back.

| `cause` | Given when | `steps` |
| :-- | :-- | :-- |
| `not_planned_for` | The instance was not on the version being migrated from when the migration was planned: it started there, or was moved there, afterwards. | none |
| `left_the_step` | A skip, a cancel or a hold found it, under its lock, no longer waiting at the step it decides. That includes an instance that finished meanwhile, in a migration that decides work. | the step |
| `already_moved` | Another run of a migration had moved it off the version. | none |
| `no_longer_running` | It finished, or was ended, after it was listed, in a migration that had nothing to decide for it. | none |
| `waiting_to_be_decided` | It held a token on steps this migration decides, and no decision had settled it. | those steps |
| `nowhere_to_land` | It held work on steps the new version has no step for and the mapping does not cover. | those steps |
| `left_where_nothing_decides` | It had an open task or a waiting event, and no token, on steps this migration decides. | those steps |
| `counters_would_merge` | It held progress counters on two steps the mapping puts onto one. | none |

An instance gets one cause: the first that applies, in that order. `applied`
can be `true` beside a list that is not empty, and even when no instance
changed version: a skip that was made counts as acting on an instance.

## Retrying your own calls safely

The write endpoints accept an `Idempotency-Key` header, so a client that loses a
response can retry without wondering whether the first attempt landed.

```
POST /api/v1/process/start
Idempotency-Key: order-4471-start
```

Send any value that identifies *the command you are issuing*, not the attempt: a
retry must carry the same one. A repeated request returns the original response
with `Idempotency-Replayed: true` and does not execute again. Reusing one key
with a *different* body is refused with `409 Conflict` — that is almost always a
client bug, and executing it would make the key meaningless.

A reply larger than 2 MB is sent but not kept. A retry of that request is
refused with `409 Conflict` and `Idempotency-Replayed: true` rather than run
again; `Idempotency-Original-Status` carries the status the first attempt
answered with, so a client can tell whether it succeeded.

Records are kept for 15 minutes, which is a retry window rather than a
deduplication guarantee; a retry an hour later is a new command.

**Keys are scoped to you.** They are namespaced by tenant and user, so choosing
an obvious value — an order number, `1` — cannot collide with another customer's
key. Only reads are exempt: `GET` and `HEAD` ignore the header entirely.

**One caveat:** these records live in the serving process, not the database, so
they hold for a single engine replica — the supported topology today. See
[`recovery.md` §2.1](recovery.md).

## Your endpoint will be called twice, eventually

A service task's call and the transaction that records its result cannot share a
transaction: the call is network I/O, and the record takes a row lock on the
process instance. Holding that lock across someone else's API is how one slow
partner stalls a whole engine. So they are separate — and a process that is
interrupted between them retries, because from the engine's side a request that
never arrived and a response that was lost look identical.

The engine does three things about it, and needs one thing from you.

**It remembers.** Every outbound call is recorded before it is made and completed
with its response afterwards. A retry that finds a completed record reuses the
response and makes no call at all. This is the common case and it is handled
entirely on our side.

**It sends a key.** Every call carries an `Idempotency-Key` header:

```
Idempotency-Key: Metis-<32 characters>
```

The key is derived from the unit of work — the process instance, the node, and
the iteration for a node that runs once per item — not from the attempt. It is
identical on every retry, survives a restart, and is different for every other
call the engine makes.

**It says so.** A repeated call is logged as a warning naming the instance, the
node, the attempt count and the key.

**What we need from you:** treat two requests carrying the same
`Idempotency-Key` as one. Store the key with the result, and when you see it
again return the first result rather than doing the work twice. This matters most
for anything that moves money, sends a message or creates a record — for a read,
it costs nothing to ignore.

If your API already implements the Stripe-style idempotency convention, it works
with no changes.

## When your endpoint is down

Five consecutive failures against the same target — a connector instance, or a
host for a plain HTTP task — and the engine stops calling it for thirty seconds.
Calls in that window fail immediately rather than waiting for a timeout, so an
outage in one integration does not fill the job pool and stall every unrelated
process. After the cooldown one call goes through to find out whether you are
back; if it works the breaker closes, if it does not the cooldown starts again.

Instances still fail and still retry — starting at 30 seconds, doubling, capped
at 15 minutes, with a quarter of each delay randomised so two thousand instances
that failed against the same outage do not all come back at the same moment.
When the attempts run out the job raises an incident, which is visible in the UI
and resolvable there.

## Holding to your rate limit

Set `rate_limit_per_minute` on a connector instance's configuration — or on a
service task's properties, for a plain HTTP call — and the engine will not exceed
it. The limit is a token bucket: a minute's worth of burst, refilling steadily,
which is the shape API quotas are usually written in.

A call held back by the limit is **deferred, not failed**. The job is put back
with a time on it and its retry count is untouched, because being over a quota is
compliance rather than an error — counting it as a failure would exhaust an
instance's three attempts for the crime of being popular.

A connector instance's setting covers every node that uses that connection, so a
limit agreed with a partner is set once. Leave it unset — the default — and
nothing is limited.

## Receiving events: webhooks

A partner announcing that something happened — a payment cleared, a ticket
closed — posts to an address you register:

```
POST /api/v1/hooks/<token>
Content-Type: application/json
X-Metis-Timestamp: 1767225600
X-Delivery-Id: evt_0001
X-Metis-Signature: v2=bb84c51b81746277520c49e834388c1fdaa0680755ef30bc087b6a7eba752675

{"order":{"id":"ORD-1"}}
```

The endpoint is public, because a partner's configuration screen has nowhere to
put a token this engine would recognise. What authenticates a delivery is its
signature, computed with the secret you were given when the webhook was
created. **The secret is shown once**; it is encrypted at rest and no read path
returns it. Use it exactly as shown — its characters are the key, it is not
base64 to be decoded.

### Signing a delivery

Three headers, all required:

| Header | Value |
| :-- | :-- |
| `X-Metis-Timestamp` | When this attempt is sent, in Unix **seconds** |
| `X-Delivery-Id` | Your own ID for the event: unique per event, **the same on every retry**, at most 191 characters and **without a dot** |
| `X-Metis-Signature` | `v2=` and the hex HMAC-SHA256, keyed with the secret, of `<timestamp>.<delivery id>.<raw body>` |

```
X-Metis-Signature = "v2=" + hex(hmac_sha256(secret, timestamp + "." + delivery_id + "." + raw_body))
```

- **Sign the exact bytes you send.** Serialise the JSON once, sign that, send
  that. Re-encoding after signing changes the bytes, and the signature no
  longer matches.
- **Sign every attempt when it is sent, retries included.** A delivery signed
  more than **5 minutes** from Metis's clock, either way, is refused, so a stored
  copy cannot be replayed later and a retry needs a fresh timestamp.
- **Keep `X-Delivery-Id` the same across retries of one event.** A delivery
  whose ID Metis has already acted on is answered `202` with
  `"duplicate": true` and not acted on again; IDs are remembered for 48 hours.
  Because the ID is signed, a captured delivery sent again under a new ID no
  longer matches its signature.
- **No dot in the ID.** The signed string is split by its dots, and a body has
  dots of its own: allowing one in the ID would let the same signature read as
  a longer ID and a shorter body. A UUID, a ULID or an `evt_…` ID is fine. An ID
  with a dot, or longer than 191 characters, is refused with a `400` that says
  so.

Check your code before sending anything: with the secret
`your-webhook-secret`, timestamp `1767225600`, delivery ID `evt_0001` and body
`{"order":{"id":"ORD-1"}}`, the signature is
`v2=bb84c51b81746277520c49e834388c1fdaa0680755ef30bc087b6a7eba752675`.

Go:

```go
func signV2(secret, timestamp, deliveryID string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + deliveryID + "."))
	mac.Write(body)
	return "v2=" + hex.EncodeToString(mac.Sum(nil))
}

// For each attempt, retries included:
timestamp := strconv.FormatInt(time.Now().Unix(), 10)
req.Header.Set("Content-Type", "application/json")
req.Header.Set("X-Metis-Timestamp", timestamp)
req.Header.Set("X-Delivery-Id", deliveryID)
req.Header.Set("X-Metis-Signature", signV2(secret, timestamp, deliveryID, body))
```

Node.js (18 or later):

```js
import { createHmac } from "node:crypto";

function signV2(secret, timestamp, deliveryId, body) {
  return "v2=" + createHmac("sha256", secret)
    .update(`${timestamp}.${deliveryId}.`)
    .update(body)
    .digest("hex");
}

// For each attempt, retries included:
const body = JSON.stringify(event); // sign and send these exact bytes
const timestamp = Math.floor(Date.now() / 1000).toString();
await fetch(url, {
  method: "POST",
  headers: {
    "Content-Type": "application/json",
    "X-Metis-Timestamp": timestamp,
    "X-Delivery-Id": event.id,
    "X-Metis-Signature": signV2(secret, timestamp, event.id, body),
  },
  body,
});
```

Python:

```python
import hashlib, hmac, json, time, urllib.request

def sign_v2(secret: str, timestamp: str, delivery_id: str, body: bytes) -> str:
    message = f"{timestamp}.{delivery_id}.".encode() + body
    return "v2=" + hmac.new(secret.encode(), message, hashlib.sha256).hexdigest()

# For each attempt, retries included:
body = json.dumps(event).encode()  # sign and send these exact bytes
timestamp = str(int(time.time()))
request = urllib.request.Request(url, data=body, method="POST", headers={
    "Content-Type": "application/json",
    "X-Metis-Timestamp": timestamp,
    "X-Delivery-Id": event["id"],
    "X-Metis-Signature": sign_v2(secret, timestamp, event["id"], body),
})
urllib.request.urlopen(request, timeout=10)
```

Each webhook names the BPMN message a delivery becomes, and optionally a FEEL
expression over the payload — `order.id` — picking the value that says which
waiting instance it concerns. Leave that empty and every delivery starts a
process instead of moving one.

Responses:

| Status | Meaning |
| :-- | :-- |
| `202` | Accepted — or, with `"duplicate": true`, already acted on and not acted on again |
| `400` | Signed correctly but not usable: the timestamp is missing or more than 5 minutes out, there is no delivery ID, the body is not a JSON object, the correlation value is missing, or the webhook no longer accepts legacy signatures. The body says which, and what to change |
| `401` | Anything about who sent it: an unknown address, a switched-off webhook, a signature that does not match. Deliberately indistinguishable, so the reply cannot be used to find addresses — a `400` explanation is only given to a delivery whose signature matched |

A `401` for a sender you believe is right is nearly always the wrong secret, a
body re-encoded after signing, a timestamp or delivery ID header that differs
from what was signed, or a timestamp in milliseconds.

### Trying a delivery before the partner sends one

Setting a sender up usually goes wrong in one of three places: the body is not
shaped the way the correlation rule expects, the value it finds is not the one
the process waits on, or the signature is computed over different bytes. Each
can be found without asking the partner to send again.

On **Connectors → Incoming webhooks**, *Try a delivery* takes the body the
partner would post and, optionally, its `X-Metis-Timestamp`, `X-Delivery-Id`
and `X-Metis-Signature`. It runs the checks a real delivery meets, in the same
order, and says what came of each: whether the webhook is switched on, whether
the signature matches its secret and is recent enough, what the correlation
rule finds, whether that delivery ID was already acted on, and which waiting
instances a real delivery would move on (or, with no correlation rule, which
processes it would start). When a real delivery would be refused it says so in
the words the sender would be answered with.

It is a dry run. No message is sent, so no process moves, and the delivery ID
is looked up rather than claimed, so the real delivery that follows is still
the first. The answer never contains the signature a body should have had:
that would let anybody allowed to simulate sign any body as the partner.

```
POST /api/v1/webhooks/<webhook id>/simulate
Authorization: Bearer <token of a designer>

{"body": "{\"data\":{\"order_ref\":\"PO-4182\"}}",
 "timestamp": "1767225600", "delivery_id": "evt_0001", "signature": "v2=…"}
```

`body` is the raw body as text, because the signature is over those bytes. The
signature fields may be left out; the answer then says the signature was not
checked. The answer is `{"simulation": {...}}` with `would_act`, `refusal`,
`signature`, `body_problem`, `correlation_key`, `already_received`, the first 20
`waiting` instances and `waiting_total`, and `starts`.

### Legacy signatures, and moving off them

Before v2 a signature was the HMAC of the body alone, sent as
`X-Signature-256` (or `X-Hub-Signature-256`, `X-Signature`,
`Stripe-Signature`, `X-Webhook-Signature`), optionally prefixed `sha256=`, with
the delivery ID in `X-Delivery-Id`, `X-GitHub-Delivery`, `X-Request-Id` or
`Idempotency-Key`. It says nothing about when a delivery was sent or under which
ID, so anyone who captured one could post it again under a new ID, as often as
they liked, and each copy was acted on.

- **Webhooks created from this release on accept v2 only.**
- **Webhooks that existed before it accept legacy signatures for 90 days from
  the upgrade**, so no sender is cut off on the day. The webhooks screen shows
  the date under each of them, and the reply to an accepted legacy delivery
  carries it as `legacy_signatures_until`.
- Inside that window a legacy signature works as it always did — replays
  included. That is the risk the window accepts; move senders early.
- After it, a legacy-signed delivery is refused with `400` and a message saying
  how to sign with v2. v2 is accepted throughout, and a delivery carrying
  `X-Metis-Signature` is judged by v2 alone, so a sender can switch whenever it
  is ready.

To move a sender:

1. On the Connectors page, under *Incoming webhooks*, find the webhooks that say
   *Still accepts legacy signatures until …*. The server logs each legacy
   delivery it accepts, with the webhook's name: *Accepted a webhook delivery
   signed the legacy way*.
2. Send the sender's developers this section, or the screen's *How to move the
   sender to v2*. The secret does not change.
3. They send `X-Metis-Timestamp`, a stable `X-Delivery-Id`, and
   `X-Metis-Signature` as above, signing each attempt as it is sent.
4. Their replies stop carrying `legacy_signatures_until`, and the log line stops
   naming that webhook. [`upgrading.md`](upgrading.md) shows how to close a webhook's
   window early once its sender has moved.

A sender that can only sign the body — a service whose webhook settings you
cannot change, such as GitHub's `X-Hub-Signature-256` — cannot produce v2.
Before its window closes, put a small relay in front of Metis that checks the
sender's own signature and re-signs each delivery with v2 as it forwards it.

## Sending events: outgoing webhooks

The other direction: Metis telling your system that something happened in a
project's processes. An administrator registers an address for the events it
wants, and every one of those events is posted to it, signed, until the
receiver accepts it.

```
POST /api/v1/projects/<project id>/outgoing-webhooks
{"name": "Finance ledger", "url": "https://ledger.example.com/hooks/metis",
 "events": ["process.completed", "task.completed"]}
```

The answer carries the webhook's `secret`. **It is shown once**; it is
encrypted at rest and no read path returns it. Put it in the receiver's
settings.

| Event | When |
| :-- | :-- |
| `process.started` | An instance of a process starts |
| `process.completed` | An instance finishes |
| `task.created` | A task is waiting for somebody |
| `task.completed` | Somebody completes a task |
| `incident.raised` | An incident is opened at a step: a call or a worker failed with no retries left, or somebody held the instance there |

An `incident.raised` delivery names the incident (`"incident": {"id": "…"}`)
and the step it is at, and does not say what went wrong. An incident's text
is the error of the call or worker that failed, which can quote what that
call sent and was answered, so a receiver that wants it reads
`GET /api/v1/incidents/{id}` with credentials of its own.

Routes, all under `/api/v1`:

| Route | Who |
| :-- | :-- |
| `GET /projects/{id}/outgoing-webhooks` | anyone signed in to the project's organization |
| `POST /projects/{id}/outgoing-webhooks` | an administrator |
| `POST /outgoing-webhooks/{id}/enabled` with `{"enabled": false}` | an administrator |
| `DELETE /outgoing-webhooks/{id}` | an administrator |
| `POST /outgoing-webhooks/{id}/test`, optionally with `{"event": "task.completed"}` | an administrator |
| `GET /outgoing-webhooks/{id}/deliveries?status=failed&limit=50&before=…` | an administrator |
| `POST /outgoing-webhook-deliveries/{id}/retry` | an administrator |
| `POST /outgoing-webhook-deliveries/{id}/stop` | an administrator |

Registering one is an administrator's act because it is a standing channel out
of the project: every event it is given goes to an address somebody typed.

### What a receiver gets

```
POST /hooks/metis
Content-Type: application/json
User-Agent: Metis-Webhook/2.0
X-Metis-Event: task.completed
X-Delivery-Id: 0192f3a1-7c4e-7b20-9d1a-3e5f6a7b8c9d
X-Metis-Timestamp: 1792577214
X-Metis-Signature: v2=6a1f0c…

{
  "event_id": "0192f3a1-7c4d-7f00-8b1e-2c3d4e5f6a7b",
  "event": "task.completed",
  "occurred_at": "2026-10-21T10:41:00Z",
  "project_id": "…",
  "instance": {"id": "…", "business_key": "PO-4182", "process_key": "purchase",
               "process_name": "Purchase approval", "process_version": 3, "status": "active"},
  "node": {"id": "approve", "name": "Manager approval"},
  "task": {"id": "…", "assignee": "alice"}
}
```

- **The signature is the one partners sign inbound deliveries with**
  ([Signing a delivery](#signing-a-delivery)): `v2=` and the hex HMAC-SHA256,
  keyed with the secret, of `<timestamp>.<delivery id>.<raw body>`. Verify it
  over the raw bytes before parsing them, and refuse a timestamp more than five
  minutes from your clock.
- **No process variables.** A delivery says what happened and to which case.
  The variables are the project's business data; a receiver that needs them
  asks the API with credentials of its own.
- **At least once.** A receiver that accepted an event and answered too late
  to be believed gets it again. `X-Delivery-Id` is the same on every attempt
  at one delivery, so remember the ones you have handled. `event_id` is the
  same in every webhook the event went to.
- **Not in order.** Retries interleave with new events. Order by
  `occurred_at` if order matters.

### Retries

Any `2xx` within 10 seconds is accepted. Anything else — another status, no
answer, a redirect, which is never followed — is tried again after 1, 5, 15
and 30 minutes, then 1, 2, 4, 6 and 8 hours: ten attempts over about a day,
each spread by up to a fifth either way. After the tenth the delivery is
failed and stays in the log. An address this installation refuses to call is
failed at once, since no retry changes that.

The queue is written in the same transaction as the step that raised the
event, so a step that rolled back is never announced, and one that committed
is announced even if the server stops a moment later. Switching a webhook off
holds what it is owed until it is switched on again; deleting one drops it.
Deliveries are kept for 30 days.

### Trying a receiver, and reading what it was sent

In the UI all of this is on **Connectors → Outgoing webhooks**: an
administrator adds a webhook there and is shown its secret once, and each
webhook has **Send test** and **Deliveries** beside it. Anybody else in the
project sees which webhooks there are, where they send and what.

**Send test** posts a sample of an event to the webhook now, signed exactly as
a real delivery is, and answers with the request as it went out — the URL,
every header including the signature, and the body — and what the receiver
said back. The sample is marked `"test": true`, names a made-up instance with
the business key `TEST-0001`, and is sent whether or not the webhook is
switched on, so a receiver can be checked before anything real reaches it.
Leave the event out and the webhook's first is sent. A test is logged like any
delivery and is never retried.

The **log** lists a webhook's deliveries newest first, 50 to a page by default
and at most 200. Filter it with `status` (`pending`, `delivered` or `failed`),
and pass the `next_before` of one page as `before` to read the next. Each
entry has the body that was posted, how many attempts were made, the last
answer's status and the start of its body, and, while it is pending, when the
next attempt is due.

From the log, **retry** makes a pending or failed delivery due at once. A
failed one gets one more attempt; its count is not reset, so if that attempt
is refused too it is failed again rather than starting the day of retries
over. **Stop** fails a pending delivery, so nothing more is sent of it; an
attempt already on its way when it is stopped is not recorded over it.

All four are an administrator's: a test posts to the address, and the log
holds what receivers answered, which is theirs to say and not every reader's
to see.

### Addresses Metis will post to

`https` only, with no user name or password in it. The address is checked
against the egress policy when it is saved, and the address it resolves to is
checked again on every attempt, so a name that is later pointed inside the
network is refused at the dial. Loopback, link-local, private and
carrier-grade NAT ranges are refused unless `METIS_HTTP_ALLOW_PRIVATE_NETWORKS`
is set or the host is in `METIS_HTTP_ALLOWED_HOSTS`; plain `http` is allowed
only where private networks are, which is a developer's machine.

A webhook lives in the database of the port it was registered on, like an
inbound one, and hears the events of the instances that run there.

For whoever runs Metis: `METIS_OUTGOING_WEBHOOK_WORKERS` (8 per database),
`METIS_OUTGOING_WEBHOOK_POLL_INTERVAL` (2s) and
`METIS_OUTGOING_WEBHOOK_TIMEOUT` (10s). `WEBHOOK_ENDPOINTS`, which posted
every event of every project to every address in it, unsigned and once, still
works and is deprecated: register each of its receivers as an outgoing webhook
of its project, then unset it.

## Letting a decision table say who approves

An approval matrix — "under 10k the team lead, over 10k the CFO, anything from a
new supplier goes to compliance" — changes when the organisation changes, which
is far more often than the process does. Written into a diagram, moving a
threshold takes a modeller and a redeploy.

Give a user task an `assignment_decision_key` property naming a decision table,
and its outputs set who does the work:

| Output column | Sets |
| :-- | :-- |
| `assignee` | the person it goes to |
| `candidate_users` | who may claim it — a list, or one comma-separated cell |
| `candidate_groups` | which groups may claim it |
| `priority` | a number |
| `due_date` | an instant, or an ISO-8601 duration such as `PT4H` from when the task appears |

Only what the table actually returns is applied — a table that decides the group
and not the priority leaves the priority as the diagram set it, and a task whose
table decides nothing behaves exactly as before. An empty output is a table with
nothing to say, not an instruction to unassign. If neither the table nor the
diagram names anybody, the task is an administrator's or an operator's to take,
as any task that names nobody is.

If the table cannot be evaluated the diagram's own assignment stands and the
failure is logged: a process that stops because an approval matrix could not be
read is worse than one that routes to the default approver.

The choice lands on the instance timeline, naming the table, its version and the
line that applied — "why did this land on the CFO's desk?" is the question asked
about approvals more than any other.

## Offering a step to the people who match

An organization keeps facts about its people: department, location, grade,
unit. Define them once, then a step can be offered to "the managers in the
starter's department" without a team for every grade and place. The fields
are the organization's, shared by all its projects: a person has one set of
values, so a key means the same thing in every project.

**Fields.** `PUT /api/v1/person-fields/{key}?project_id=…` defines one, with a
`label` and a `kind`: `text`, `choice` (with `options`, in order, so "at or
above Manager" means something), `yes_no` or `person` (a username, such as
Reports to) or `number` (tested with `above`, `below` and `between`, such as
an approval limit). `GET /api/v1/person-fields` lists them and `DELETE` removes one
with everybody's value for it. Each of these acts on the fields of the
project's organization; the same calls on the organization itself are
`GET /api/v1/organizations/{id}/person-fields` and
`PUT`/`DELETE /api/v1/organizations/{id}/person-fields/{key}`, with the same
bodies and roles. A key is one field in the organization: saving `grade` from
another project changes that field, and cannot change its kind. A person's values are set with
`PUT /api/v1/participants/{id}/fields` (`{"fields": {"department": "Finance"}}`,
an empty value clears one), or by an import or sync that maps a column as
`field.<key>`. Defining fields and setting values take the Designer role; a
person never sets their own.

**Who may read a field's values.** A field's `visibility` says who may read
people's values for it: `{"who": "everyone"}` (the default), `"designers"`
(designers and administrators), `"admins"`, or `"roles"` with `"roles":
["HR"]`. Only an administrator changes it; a save that leaves it out keeps
what the field had. Anyone else reads People without those values, cannot
set them, and cannot import a column that writes them. A run does not record
them in its `starter` variable, so a decision table cannot read them; a rule
still routes by them, reading People when the task is made. With
`"show_in_matches": true` the values may appear in the words a match is
described in (the timeline, Try it, "who would get this step"); otherwise
those say `hidden` in their place. Store a salary as a band (a choice field),
not an amount.

**The starter.** A run records who started it from their sign-in, as
`started_by`, and their details as they were then in the `starter` variable:
`starter.username`, `starter.display_name`, `starter.teams` and each field by
its key. A decision table can read them like any variable, and no caller can
send them.

**The rule.** A user task's `people_match` property offers it to everyone
active in the project whose fields satisfy every condition:

```json
"people_match": {
  "where": [
    {"field": "grade", "op": "at_least", "value": "Manager"},
    {"field": "department", "op": "same_as_starter"}
  ],
  "fallback_group": "finance-approvers"
}
```

| `op` | The person's field |
| :-- | :-- |
| `is` | holds `value` |
| `one_of` | holds one of `values` |
| `at_least` | a choice field holding `value` or an option after it |
| `same_as_starter` | holds what the starter's `starter_field` holds (the same field when not given) |
| `same_as_person` | holds what the same field holds for the person whose username is in the variable `variable` |
| `from_variable` | holds what the run's variable `variable` holds, such as the department a decision table chose |
| `is_yes`, `is_no` | a yes/no field |
| `above`, `below` | a number field above or below `value` |
| `between` | a number field from `value` to `to`, both included |

`field` may be `username`: `{"field": "username", "op": "same_as_starter",
"starter_field": "reports_to"}` is the starter's manager. Text compares
ignoring case.
Add `"levels": 2` to go further up the same field: the starter's manager's
manager (at most 10). A chain that ends early, or comes back on itself,
finds nobody, and the timeline says where it stopped.

**By group.** A condition can test the organization's groups instead of a
field. `field` is `group` or `group_role`, and `value` names a group the
project can name (its own, or one made for the whole organization):

| `field` | `op` | The person |
| :-- | :-- | :-- |
| `group` | `in` | is in the group `value` itself |
| `group` | `in_or_inside` | is in `value`, or in a group inside it at any depth |
| `group_role` | `head_of` | heads `value` |
| `group_role` | `head_of_starters` | heads the starter's main group, or with `value` a kind such as `Division`, the nearest group of that kind at or above it |

`{"field": "group_role", "op": "head_of_starters", "value": "Division"}` is
the head of the starter's division. A group with no head the project can give
work to is answered by the head of the group it sits in, and so on up. The
starter is passed over for the head above them unless `include_starter` is
set, so a head's own request goes up a level; with `exclude_deciders`, so is
whoever already decided on the run. Groups are read as they are when the task
is made. A group test combines with field tests, so `in_or_inside` Finance
and grade `at_least` Supervisor is everyone of that grade in Finance and its
teams. A group that does not exist, a starter in no group, or one in several
groups with none marked main finds nobody, and says why.

**People shared from another organization.** Once an organization accepts
somebody another organization shares with it, its groups can hold them with
a role of its own, its project scopes can pick them, and an `everyone` scope
includes them. Rules reach them through the receiving organization's groups
and the values it keeps about them under its own person fields: their home
organization's groups and field values never cross, and the receiving
organization's values are never shown to their home. It sets those values as
for its own people, with `PUT /api/v1/participants/{id}/fields?project_id=…`
from a project that can reach them; they are kept with the share, so deleting
one of its fields clears them too, and they end when the share ends. Their
name, password and time away change only at home.

**Who is above and below somebody.**
`GET /api/v1/participants/{id}/managers?project_id=…&field=reports_to` lists
their manager, their manager's manager and so on up to the top.
`GET /api/v1/participants/{id}/reports?project_id=…&field=reports_to&depth=1`
lists their direct reports, and `depth=all` (or a number) goes further down.
Each person comes with `level`, 1 being nearest. `field` defaults to
`reports_to` and must be a field of the kind `person`. A chain that loops, or
names somebody not in People, stops and says why in `ends`. A field whose
values the caller may not read is refused with 403.

| Option | Default |
| :-- | :-- |
| `starter_details` | `at_start` reads the starter as the run recorded them; `now` reads People when the task is made. |
| `include_starter` | `false`: the starter never approves their own request. |
| `exclude_deciders` | `false`; `true` leaves out whoever already completed a task on the run. |
| `fallback_group` | The team offered the task when nobody matches. With none, the task names nobody and falls to the people who run the system. |
| `skip_away` | `false`; `true` leaves out people marked away when the task is made. A rule that finds only people who are away finds nobody, and the next rule is tried. |
| `escalate_after` | None. An ISO 8601 duration such as `PT8H`: a task nobody claims in that time goes to the next rule that finds somebody, and so on down the list. Needs `pick` `first` and two or more rules; from one minute to a year. A task somebody claimed is left alone. |

**Marking somebody away.** `PUT /api/v1/participants/{id}/away?project_id=…`
with `{"away": {"from": "2027-01-02T00:00:00Z", "until": "2027-01-10T00:00:00Z",
"note": "annual leave"}}` marks them away. `from` left out means from now.
`{"away": null}` clears it. The person list returns `away` for each person.
Marking somebody away moves none of their tasks: offer a task again for
that.

**Rules in order.** In place of `where`, a match can list `rules`, each
with conditions on the request (`when`) and on the person (`where`). Rules
are tried top to bottom, and the first that is for this request and finds
somebody chooses: place a specific rule above a general one. With
`"pick": "all"` the task goes to everyone any rule finds instead. `team`
limits every rule to the members of one team, and a rule with no `where`
then means everyone in it.

```json
"people_match": {
  "team": "HR",
  "rules": [
    {"name": "Large amounts",
     "when": [{"variable": "amount", "op": "above", "value": "100000000"}],
     "where": [{"field": "grade", "op": "at_least", "value": "Director"}]},
    {"name": "HR at the starter's branch",
     "where": [{"field": "location", "op": "same_as_starter"}]},
    {"name": "Anyone in HR"}
  ]
}
```

A `when` condition names a `variable` of the run or a detail of the
`starter` (a field key, or `username`) and tests it with `is`, `one_of`,
`at_least` (a starter's choice field), `above`, `below`, `between`, `is_yes`
or `is_no`. A variable the run does not hold makes the rule not for the
request. The timeline says which rule chose, by number and name, and why
each rule above it chose nobody.

A step that should only happen for some requests, such as a director's
approval above 100M, is a gateway in front of it, not a rule: a rule decides
who, a gateway decides whether.

**Trying a rule.** `POST /api/v1/people-match/preview?project_id=…` with
`{"match": {...}, "starter": "fajar", "variables": {"amount": 25000000}}`
answers who the task would go to now, which rule chose them
(`rule_number`, `rule_name`) and why each rule above it did not (`tried`).
It takes the Designer role and refuses a rule a deploy would refuse.

**Who a later step would go to.** `GET /api/v1/instances/{id}/steps/{step}/candidates`
reads a user task of a running instance as if the run reached it now: for a
people match, the `match` outcome above; for a step that names people, its
`assignee`, `candidate_users` and `candidate_groups` with any lone variable
read from the run; for one a decision table assigns, the table's key under
`decided_by`, not run. Nothing is offered by asking, and a step between now
and then can change the answer. Anyone who may read the instance may ask.

[`docs/people-routing.md`](people-routing.md) works through a leave request
routed this way: one HR team for every office, a decision table between the
two approvals, and who each request reaches.

In a BPMN file the rule is an extension element of the user task, in the
`https://github.com/gsoultan/metis/schema/bpmn` namespace; import and export
carry it both ways:

```xml
<metis:match fallbackTeam="finance-approvers" starterDetails="at_start">
  <metis:where field="grade" op="at_least" value="Manager"/>
  <metis:where field="department" op="same_as_starter"/>
  <metis:where field="location" op="one_of"><metis:value>Jakarta</metis:value><metis:value>Bandung</metis:value></metis:where>
</metis:match>
```

`includeStarter` and `excludeDeciders` take `true`. Rules in order are
`<metis:rule name="…">` elements holding `<metis:when variable="amount"
op="above" value="100000000"/>` and `<metis:where …/>`, with `pick` and
`team` on `<metis:match>`.

The rule is read when the task is made, and the people it found are the
task's candidates from then on: editing someone's department later does not
move a task already offered. More than 200 matches counts as nobody matching,
since it almost always means a missing condition. Who the task was offered to,
and why, is on the run's timeline. A deploy refuses a rule naming a field the
project does not keep, or a choice the field does not offer.

## Looking something up in your own database

A decision is only as good as the data the process carries, and the data that
matters — a customer's tier, an account's balance, how many invoices are open —
usually lives in a database of your own. The **Database Lookup** connector reads
it directly, so a step can fetch it and the gateway or decision table after it
can use it, without an API written in front of the database first.

### Setting up the connection — an administrator, once per project

On the **Connectors** page, connect *Database Lookup*:

| Setting | |
| :-- | :-- |
| Database | `postgres`, `mysql` (MySQL or MariaDB), or `sqlserver` |
| Connection string | as that database's driver takes it — `postgres://user:pass@host/db`, `user:pass@tcp(host:3306)/db`, `sqlserver://user:pass@host:1433?database=db`. Stored encrypted, and never sent back to a browser. |
| Time limit | milliseconds, default 5000, at most 30000. The database stops a query that runs longer. |
| Most rows | default 500, at most 10000. |
| Most data | bytes, default 262144, at most 1048576. The answer is stored with the process. |

**Connect as a login that can read only the tables your lookups need.** The
queries are written by whoever designs the process, so that login's permissions
are the boundary that matters most — everything else below is a second line
behind it. On PostgreSQL:

```sql
CREATE ROLE metis_lookup LOGIN PASSWORD '...';
GRANT CONNECT ON DATABASE crm TO metis_lookup;
GRANT USAGE ON SCHEMA public TO metis_lookup;
GRANT SELECT ON customers, invoices TO metis_lookup;
```

A connection whose login can see Metis's own tables is refused before any
query runs: pointed at Metis's database, a lookup would read every project's
instances and every connection's settings.

**Test** on the Connectors page opens the connection with every check a lookup
gets — the host list, the settings it forces, the refusal above — and runs
nothing of anybody's. On the designer, **Try it** runs one step's real query
against the project's saved connection and shows what it would store; that
needs the Query author role, as deploying does.

### The step — whoever designs the process

Drag *Database Lookup* from the designer's **Connectors** group onto the canvas
and fill in:

- **Query** — one `SELECT` (or `WITH ... SELECT`). Write each value that comes
  from the process as `:name`:

  ```sql
  SELECT name, tier, credit_limit FROM customers WHERE id = :customer_id
  ```

- **Values** — for each `:name`, the process value it takes: a variable name,
  or a FEEL expression such as `order.customer.id`. The designer offers each
  `:name` the query uses as a one-click row. A value that is a list expands to
  one parameter per item, for `WHERE id IN (:ids)`; an empty list is refused
  rather than matching nothing, and a list may hold at most 1000 values.
- **Store the answer as** — one variable name, say `customer`.

The answer is one variable:

| | |
| :-- | :-- |
| `customer.row` | the first row — absent when nothing was found |
| `customer.rows` | every row |
| `customer.row_count` | how many |
| `customer.truncated` | whether a limit stopped the read |

So the gateway after it reads `customer.row.tier = "gold"`, and a decision
table takes `customer.row.credit_limit` as an input. Finding nothing is an
answer, not an incident: `customer.row_count = 0` is how a gateway asks.

Numbers stay numbers, so `credit_limit > 1000` compares numbers. An integer too
large for a JSON number, or a decimal of more than fifteen significant digits,
arrives as text rather than as a slightly different number. Dates arrive as
`2026-09-24`, timestamps as RFC 3339, and JSON columns as the structure they
hold.

### Who may deploy one

A lookup carries SQL its author wrote, so deploying a process with one in it
needs the **Query author** role, held beside Designer — an administrator has it
already. Grant it on the **Users** page. A designer without it can
still design the step; the deploy is refused, and says why.

### What is checked, and what that is worth

- Values from the process are only ever sent as parameters, never written into
  the query.
- The query must be one statement that reads. Anything that writes, changes a
  schema, runs other code, reads files or reaches another server is refused —
  anywhere in the query, not only at the start — and so are comments.
- On **PostgreSQL** and **MySQL** the query runs in a read-only transaction the
  database itself enforces, and one query can only ever be one statement.
- **SQL Server has no read-only transaction.** There the statement check and the
  login's own permissions are what stand in the way; every lookup's transaction
  is rolled back rather than committed, so a change to a table that got past
  both is undone, but one with effects outside the database is not. On SQL
  Server, a read-only login is not a recommendation.
- On SQL Server, the check for Metis's own tables sees only the database the
  connection opens. Do not give the lookup's login access to Metis's database on
  the same server.

### For whoever runs Metis

| Variable | Default | |
| :-- | :-- | :-- |
| `METIS_SQL_LOOKUP_MAX_CONNS` | 4 | connections one Metis node holds to one lookup database. Across a cluster, multiply by the nodes — that is the number to agree with whoever runs that database. |
| `METIS_SQL_LOOKUP_MAX_POOLS` | 32 | lookup databases one node keeps a pool open to. |
| `METIS_SQL_LOOKUP_ALLOWED_HOSTS` | any | comma-separated hosts a lookup may reach. On a shared installation the project administrator who sets up a connection is not whoever runs the servers; list the hosts to stop one project pointing a lookup at any database the server can reach. |

An idle node gives its connections back after two minutes.

## Writing a connector without writing Go

A connector is a document. It says what to call, how to authenticate, what goes
in, what comes back, and which failures are which:

```yaml
key: salesforce.create-lead
version: 2
name: Salesforce — Create Lead
auth:
  type: bearer
request:
  method: POST
  url: "{{config.instance_url}}/services/data/v60.0/sobjects/Lead"
  body:
    LastName: "{{input.last_name}}"
    Company:  "{{input.company}}"
response:
  success: "status >= 200 and status < 300"
  outputs:
    lead_id: "body.id"
errors:
  - when: "status = 401"
    bpmn_error: AUTH_FAILED
    retryable: false
  - when: "status = 429"
    bpmn_error: RATE_LIMITED
    retryable: true
    retry_after: "headers['Retry-After']"
```

**Authentication** is one of `none`, `basic`, `bearer`, `api_key` or
`oauth2_client_credentials`. The first four read what the tenant configured on
the connector instance (`username`/`password`, `token`, `api_key`). OAuth takes
its token URL from the manifest and its credentials from the instance:

```yaml
auth:
  type: oauth2_client_credentials
  token_url: "https://login.example.com/oauth2/token"
  scopes: [read, write]
```

with `client_id` and `client_secret` — plus `audience` for providers that need
one, and `scope` to narrow what the manifest asks for — configured on the
instance. Tokens are fetched once and reused until shortly before they expire,
and callers arriving during a refresh wait for it rather than each starting
their own. The token URL is deliberately not configurable: it is the connector
author describing the API, and letting an instance override it would let whoever
configures one redirect the credentials elsewhere.

`{{ … }}` is the only syntax this adds. Everything inside is FEEL — the same
language gateway conditions, input mappings and decision cells use.

**`config` is the tenant's, `input` is the node's.** Credentials come from
config and are unreachable from input, so a modeller cannot read one by mapping
it into a variable.

**A template that is entirely one expression keeps its type.** `{{input.amount}}`
is the number 500, not the text "500" — a body field arriving as a string is
rejected by most APIs that care. A template that resolves to nothing is omitted
rather than sent as null, because most APIs read an explicit null as "clear this
field".

**`errors[]` turns an HTTP failure into a BPMN error** a boundary event can
catch, so an integration failing becomes a modelled path rather than an incident
somebody has to read a stack trace to understand. Rules are checked before the
success condition, so a failure that arrives with a 200 and a body saying so is
still caught. A rule without `retryable: true` is final: the job fails after
that first attempt, with its incident, instead of spending its remaining
attempts on the same answer. `retry_after` is honoured, up to one hour —
being asked to wait two minutes and waiting two minutes is the difference
between backing off and being blocked. A failure no rule names is retried on
the engine's schedule, as any other.

Manifests are consulted before the built-in connectors, so one can replace a
built-in without a redeploy, where the operator allows it (below). Genuinely
code-shaped connectors — an SDK, a stream, anything stateful — keep the Go
interface.

## Installing a connector

`POST /api/v1/connector-manifests` with `{"document": "...", "format": "manifest"}`
installs one; `"format": "openapi"` installs one per operation in a
specification. Both are in the UI, on the Connectors page.

**Who may.** A manifest is installation-wide: a step in any organization that
names its key runs it, with that organization's connection attached. So
installing, importing, switching and removing one changes what every
organization runs, and it takes a **platform administrator** — an
administrator of every organization who is on the platform team, or whose
account id whoever operates the installation has listed in
`METIS_PLATFORM_ADMINS` (see *The platform team*). Anybody else is refused with
a 403 that names the setting and gives them their account id to pass on. The
Administrator role granted in one organization does not admit to this on any
installation (see *Roles: in one organization, or in every one*).

The same goes for **connector templates** (`/api/v1/connectors`), for the same
reason. A template has no organization: its key is unique across the
installation, and every organization's connections are configured through its
schema, which is what marks a setting as a password.

A manifest is stored as its author wrote it and read back the same way, comments
and all. Installing an existing key **replaces** it, because installing again is
how a manifest is fixed. It keeps the switch it had: a connector somebody
switched off stays off when its document is fixed, and only a new one is
installed switched on. A document whose `version` is lower than the installed
one is refused with a 400 naming both — the same version again is a fix and a
higher one an upgrade, but going back is almost always a stale copy.

**A built-in's key.** A manifest under the key of a connector built into Metis —
`http-json`, `slack-message`, `email-smtp`, `sendgrid-email`,
`discord-message`, `ms-teams-message`, `rabbitmq-publish`, `sql-query` or
`panmail-email` —
replaces that connector in every step, in every organization, that uses it. So
installing one is refused with a 400 naming the key unless the operator sets
`METIS_ALLOW_BUILTIN_CONNECTOR_OVERRIDE=true`. A manifest installed under a
built-in's key before this rule keeps answering; removing it hands the key back
to the built-in.

Manifests are read from the database on every call rather than cached, so a
connector installed on one replica is live on all of them immediately, and a
switched-off one stops being used everywhere at once. Switching off leaves the
document in place — deleting loses it.

Installing a connector adds it to the catalogue: on the Connectors page, where a
project connects it, and in the designer, where a step chooses it. A step
reaches a manifest only this way — it names a catalogue entry, the entry's
connection supplies `config`, and the entry's key finds the manifest. The
connection form asks for what the manifest reads from `config`: the credentials
its `auth` needs (`token`, `api_key`, `username` and `password`, or `client_id`
and `client_secret`), every property of `config_schema` — its `title`,
`description`, `type`, `enum`, `default` and `required` become the field — and
any other `{{config.…}}` a template reads. A setting that holds a credential is
kept from the browser by its **name**, so include `secret`, `password`, `token`
or `key` in it; `format: password` alone does not hide it, and the form does not
pretend otherwise.

Switching a connector off or removing it takes it out of the catalogue. The
steps and connections that use it are kept; while it is gone they fail saying
so, and they work again once it is switched back on or installed again. A
manifest under a built-in's key leaves the built-in's entry as it is. A manifest
installed before this behaviour arrived joins the catalogue the next time it is
installed — the same document again will do.

## Importing a connector from an OpenAPI document

Most APIs worth integrating with publish one, and a manifest is close enough to
one operation in that document that the translation is mechanical. Point the
importer at a spec and it produces one connector per operation:

- `/pets/{petId}` becomes `{{input.petId}}` in the URL, using the name the spec
  already uses;
- query and header parameters become templates, and every parameter joins the
  connector's input schema — which is what a form can be drawn from;
- a JSON request body becomes a body template, one level deep (a nested shape is
  left to you: guessing at it produces a template that looks right and is wrong);
- the success response's fields become outputs;
- the first security scheme becomes the auth;
- and both failures every API has — `AUTH_FAILED` and `RATE_LIMITED`, the second
  honouring `Retry-After` — are added as catchable BPMN errors.

The server URL becomes `{{config.base_url}}` when the spec gives none or gives
one with placeholders of its own, because the same spec is used against
production and a sandbox.

What comes out is a starting point, not a finished connector: you will rename
things and delete the nine operations in ten you do not want. But it already
calls the right endpoint with the right shape.

An operation the importer cannot read is skipped, not an error. What it did
generate is installed as one step: if any of it cannot be installed — an
operation you took further and gave a higher `version` than the import's 1, for
instance — none of it is, and the error names the operation that stopped it.

Each operation is its own entry in the catalogue, so a project connects each one
it uses — with the same `base_url` and credentials, which is one more reason to
delete the operations you will not call.

## Errors

Failures are JSON with an HTTP status: `{"error": "…"}`. The SDK surfaces
them as `*metis.APIError`, with four predicates that say what a status means
here rather than leaving you to compare codes:

```go
switch {
case metis.IsNotFound(err):     // gone — or, under tenant scoping, never yours
case metis.IsUnauthorized(err): // 401 or 403: expired, missing, or not allowed
case metis.IsInvalid(err):      // 400: the request was wrong; retrying will not help
case metis.IsServerError(err):  // 5xx: the engine faltered; worth retrying
}
```

Under tenant scoping, another organization's resource answers **404, not 403** —
"not yours" and "does not exist" are deliberately indistinguishable, because a
403 would confirm the thing exists. The engine does not answer 409.

## Run the whole journey

```bash
METIS_URL=http://localhost:8080 METIS_USERNAME=admin \
METIS_PASSWORD=… METIS_PROJECT="Default Project" \
  go run github.com/gsoultan/metis-sdk/examples/quickstart
```

It deploys a definition, starts an instance, serves its external task with a
worker, completes its human task, and prints the timeline.
