# Changelog

Notable changes to Metis BPM. Entries describe what changed for somebody
running this, and name the behaviour that changed rather than the files.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- **A self-upgrade waits for a long migration instead of cutting it off.**
  The new release migrates the database before it answers its probes, and the
  upgrade gave it five minutes; on a large database it stopped the service
  part way through and left Metis stopped, needing the backup restored. It
  now waits as long as the schema moves or a migration holds
  `schema_migrations`, up to 75 minutes, and shows each change as a
  *migrating* step. Before stopping anything it records which changes the
  release will apply (*planned*), and after it the schema moved from and to
  (*migrated*).
- **A self-upgrade that fails after migrating restores its backup by itself.**
  The backup is now taken after Metis stops, so it holds every write and
  restoring it loses nothing. When the new release does not come up after
  changing the database, the upgrade restores the backup in one transaction,
  checks the schema and instance count match what was backed up, and starts
  the previous release again: the outcome is *rolled back* rather than
  *needs restore*. A restore that fails still leaves Metis stopped with the
  backup named. Downtime grows by the time the backup takes. `psql` is now
  needed beside `pg_dump`, and a host without the client tools is refused
  before anything is stopped.
- **The pre-upgrade backup is read back before it is trusted.** After
  `pg_dump`, the dump is read in full with `pg_restore`; one cut short by a
  full disk is removed and the upgrade is not started, with the reason on the
  Upgrades page. `pg_restore` comes with `pg_dump` in the PostgreSQL client
  tools.
- **An upgrade to a release older than the database's schema is refused**,
  where before a downgrade asked for by name would install a release that runs
  on tables it does not know.

- **Completed jobs and old notifications are removed by default.** Jobs that
  will never run again (completed, or failed with no open incident) are now
  removed 30 days after they last changed, where before they were kept unless
  `METIS_RETENTION_COMPLETED_JOBS_DAYS` was set; set it to `0` to keep them.
  Notifications about no instance (system messages, and those whose instance
  is gone) are removed 90 days after they were made once read or cleared, and
  after a year unread: `METIS_RETENTION_READ_NOTIFICATIONS_DAYS` and
  `METIS_RETENTION_UNREAD_NOTIFICATIONS_DAYS`, `0` to keep them. A
  notification about an instance is never removed by this; it stays while the
  instance is live and is archived with it. Both can be changed on the
  Settings page. Migration 89 adds the index the notification sweep reads.

### Added

- **An organization can delete its own archive on a period.** Three more
  kinds at `/api/v1/organization/retention/{kind}`: `archived_instances` and
  `archived_audit`, deleted that many days after they were archived (at least
  365), and `variable_snapshots`, the history of a live instance's variables
  (at least 30). Each deletes only the organization's own rows, and the
  installation's `METIS_RETENTION_ARCHIVE_DAYS` and
  `METIS_RETENTION_VARIABLE_SNAPSHOTS_DAYS` still apply to every other
  organization. The archived audit log is never deleted unless an organization
  sets a period.

- **One inbox says why each task is theirs, and where each organization
  writes.** `GET /api/v1/people/tasks` answers `because` beside the tasks: by
  task id, whether the task names the person (`by_name`) and their positions
  in the units it is offered to (`positions`, with the unit's name, kind,
  head and title). `GET /api/v1/people/projects` gives each project the
  `email` its organization's mail to them goes to. A task link to somebody
  another organization shares is now mailed to the address that organization
  recorded for them, when it recorded one, rather than to their home address.

- **The audit log's older months are archived.** The audit log keeps the last
  13 whole months live (`METIS_RETENTION_AUDIT_LIVE_MONTHS`, at least 13, `0`
  to keep everything). Earlier months move, per organization, into sealed parts
  with that month's finished batch operations and decided requests for a second
  administrator (migration 91), through the archive store. An organization's
  administrators list them at `GET /api/v1/audit/archive`, open one at
  `.../{id}` and export its entries at `.../{id}/csv`, and the audit log's
  reply says from when on it holds entries (`archived_before`). Nothing about
  an instance still in the working tables is archived.

- **Each organization can set its own retention periods.** An administrator
  of the organization sets how long finished instances, completed jobs and
  read and unread notifications are kept, with a reason, through `GET` and
  `PUT /api/v1/organization/retention/{kind}` and its `history`. `0` keeps a
  kind for ever and `null` returns to the installation's setting. Each kind
  has a floor, and a change that removes anything sooner waits 7 days before
  it applies. Every change is kept (migration 90).

- **How a shared person was linked, and their positions elsewhere.** The
  organization's People list gives somebody shared with it a `link`: its own
  ID and email for them and who linked them, when and through which import
  (migration 88 adds the three columns). `DELETE
  /api/v1/organizations/{id}/people/{person}/link` unlinks them, so the next
  import asks again. A person's home organization sees, in `elsewhere`, their
  positions in every organization it shares them with, with that
  organization's ID and email for them; each of those sees only its own.

- **Forward a task to several people or units.** `POST /api/v1/tasks/{id}/forward`
  offers an open task to the people and units an administrator names, with a
  reason, in place of whoever had it; any of them may claim it. Deactivating
  someone takes `"do": "forward"` with the same `people` and `units`.

### Fixed

- **Deactivating someone moves the tasks only they could take.** A task nobody
  held, offered to the person and to nobody else who could still take it, was
  left waiting for ever when they were deactivated, because only the tasks they
  held were moved. Those tasks are now listed in `held-tasks` with
  `offered_only` and moved with the rest.

### Security

- **An import or sync no longer makes a second record of a shared person.**
  A row naming somebody another organization shares with yours made a new
  person of the same username in your organization, so tasks naming them
  reached whichever record a read found first. A sync told to deactivate the
  people its source stops naming did the same to every shared person the
  project reached, writing them as an inactive person of your own. Now a row
  reaches the shared person (see *Added*), a sync leaves shared people to
  their home organization, and anything else that writes a person by username,
  such as bringing a user's account into People, puts the shared person of
  that name on the project's list instead. A sync no longer marks a shared
  person's home record as written by your source.

- **Removing a person from a project no longer deletes them.** People belong
  to the organization, and a project can reach somebody it did not make, by
  picking them, through a group or by giving work to everyone. Removing a
  person deleted their row, so an admin of one project could take them away
  from every other. Removing now takes them off that project only, and they
  stay in the organization's People. Deleting a person is the organization's
  call: `DELETE /api/v1/organizations/{id}/people/{person}`. A project that
  reaches somebody through its groups or through everyone is told to change its
  people scope instead.

- **Built with Go 1.27.5 and golang.org/x/net v0.64.0.** CI, the container
  image and go.mod move from Go 1.27.4 and x/net v0.63.0, which fixes
  GO-2026-7049 (an HTTP/2 connection through an HTTPS proxy pooled under the
  target's authority), GO-2026-7051 (excessive CPU in IDNA processing in
  net/http) and GO-2026-7052 (excessive CPU in ReverseProxy forwarding many
  trailers).

- **grpc moves to 1.85.0, which carries the GO-2026-6443 fix.** A request
  with no authority or Host header could crash the gRPC listener before any
  authentication. The fix was in 1.83.2 but not in 1.84.0, which sigstore-go
  1.4.0 had pulled in. 1.85.0 is the first stable release above 1.83 with it,
  so Dependabot no longer holds grpc back.

- **A People directory read from a database keeps the lookup connector's
  rules.** A participant source of kind `postgres` connected to whatever its
  connection string named and ran its query as given. A query that deleted or
  updated rows in the source database did so, a connection string naming
  Metis's own database read every organization's tables, and the hosts listed
  in `METIS_SQL_LOOKUP_ALLOWED_HOSTS` did not apply. The source now refuses a
  host outside that list, refuses a login that can see Metis's tables, runs
  one statement per query inside a read-only transaction, and ends a query on
  the server after 30 seconds. A source whose query writes now fails with the
  database's read-only error; a source reading another database with a
  narrow login is unchanged.

- **Importing people with a database query takes the Query author role.**
  `POST /api/v1/participants/import` with `kind: postgres` was open to
  designers, so a designer could run their own SQL against any database the
  server could reach. It now needs the Query author role or an administrator,
  as a database lookup in a process does, and is refused as forbidden
  otherwise. Importing a file or from an endpoint is unchanged.

- **A message with no correlation key no longer reaches waiting instances.**
  `POST /api/v1/messages` (and its Connect and gRPC twins) is open to any
  member of the project. Sent with no correlation key, a message advanced
  every instance waiting on its name, in every process of the project, and
  wrote the caller's variables into each. It now only starts the processes
  whose message start event listens for it, as a broker message with no key
  already did, and is refused as an invalid argument when none does. A waiting
  instance is reached only by its correlation key. Message throw events and
  webhooks, which an administrator configures, are unchanged.

### Added

- **Share a whole unit with another organization.** `POST /api/v1/organizations/{id}/people-groups/{unit}/shares` shares a unit and the units inside it; the other organization accepts at `POST /api/v1/organizations/{id}/unit-shares/{share}/accept`, lists both ways at `GET …/unit-shares`, and either side ends it at `DELETE …/unit-shares/{share}` (`?dry_run=true` says what goes first). While it stands, each of the home organization's people in the unit has a person share that names it: made when they join, ended when they leave or the unit moves out or is deleted, and kept as their own share if they were shared on their own. A person share made through a unit now carries `unit`, and cannot be ended on its own. Migration 87 adds `unit_shares` and `person_shares.unit_share_id`.

- **A person's own API keys are short-lived, and the organization's to
  allow.** Every key ends: 30 days at most by default, or 7 or 14 as the
  organization sets with `PUT /api/v1/inbox-apps/personal-keys`, which also
  turns people's own keys off. A shorter limit reaches keys already made. A
  key works only the person's inbox and push devices. Migration 86 adds
  `personal_key_policies` and `person_api_keys.expires_at`.

- **Inbox apps: one key per organization that acts for its people.** An
  administrator makes a key for a third-party app with `POST /api/v1/inbox-apps`
  (list, rotate and revoke beside it), limits it to chosen units or lets it
  act for everyone, and says whether it may claim and complete. Each call
  names the person in the `Metis-Act-As` header and works that person's inbox
  with their rights and no more. The audit trail records the person and the
  app (`via`, `via_id`). Migration 85 adds the `inbox_apps` table. See
  docs/integration.md.

- **An organization keeps its own field values for people shared with it.**
  `PUT /api/v1/participants/{id}/fields?project_id=…` on somebody another
  organization shares, from a project that can reach them, sets the values the
  receiving organization keeps under its own fields, and its projects list
  them and route by them. Their home organization never sees those values, and
  its own values for them never cross. They are kept with the share
  (migration 83 adds `person_shares.fields`), so they end when the share ends,
  and deleting one of the organization's fields clears them too.

- **A People import reads one person listed once per position.** Rows with the
  same external ID, or the same username when they have none, are one person:
  the first row is their main position, the others more positions, and their
  teams and roles are joined. A sync places each position and ends the ones the
  directory no longer lists. Rows of one person that disagree about who they are,
  or put them in one unit twice, are all refused. Before, the second row was
  refused as a duplicate and that position was lost. `/import/check` rows gain
  `lines` and `positions`.

- **A People import matches people shared with your organization, and asks
  first.** A row reaches somebody another organization shares with yours,
  accepted, by your own external ID for them, then your own email for them,
  after your own people. A username or home email in common is only a hint:
  `/import/check` lists the row as `confirm` with the `candidate`, and an
  import leaves it out until its `confirmations` say whether it is them. A
  confirmed row records your external ID and email on the share, so later
  imports find them with no question. A scheduled sync never links on a hint.
  A matched row puts them on the project's list and in its groups, counted as
  `shared`, and the person-field values it gives are kept on the share as
  your organization's own for them; their name, username and active flag
  stay as their home organization has them.
  Migration 82 adds the two columns.

- **The organization's People list says who each person reports to and where
  they work.** `GET /api/v1/organizations/{id}/people` gives each person
  `reports_to`, the manager of their main position (the one a rule means by
  "the starter's manager"), and `projects`, the organization's projects that
  can give them work as each project's people scope says: picked by name, in a
  chosen group or a group inside it, or everyone. The page reads every scope
  once, however many projects there are. Each person also carries `fields`, their
  values for the organization's person fields (such as `grade`), without the
  values of a field the caller may not read; for somebody another organization
  shares, they are the organization's own values for them, never their home's.

- **Person fields belong to the organization.** People are the
  organization's, with one set of values, so the fields that describe them are
  too: one list every project shares, a key unique in the organization. The
  project calls keep working and act on the project's organization's fields;
  `GET /api/v1/organizations/{id}/person-fields` and
  `PUT`/`DELETE /api/v1/organizations/{id}/person-fields/{key}` act on them
  directly. A field outlives the project it was made in. Upgrading merges
  copies that several projects of one organization defined under one key: the
  oldest copy keeps its label, kind and place, a choice offers every option
  any copy of its kind offered, and the values are read only by whoever every
  copy let read them.

- **Renamed units and people keep their former names.** A unit can now be
  renamed (`PATCH /api/v1/organizations/{id}/people-groups/{group}` with
  `{"name": "…"}`), and a person renamed by an import or a directory sync
  keeps their old username in the same way. The old name answers for them:
  a step that names it as assignee, candidate or candidate unit is offered to
  them as they are called now, and a people-match rule that names it (as a
  unit test, team, fallback team or username) finds them. The open tasks
  waiting for a unit move to its new name with the rename. Units and people
  list their `former_names`. Nobody else can be given a former name while it
  is kept; `DELETE …/people-groups/{group}/former-names/{name}` and
  `DELETE …/people/{person}/former-names/{name}` let one go, after which
  processes naming it reach nobody. An import naming a unit's former name
  puts people in that unit rather than making a new one. Merging people keeps
  the merged records' former names on the person kept.

- **Cleaning up People nothing needs.** `GET /api/v1/participants/uses`
  lists a project's people, each with what still needs them: open tasks they
  hold, are offered or delegated; live process models and decision tables that
  name them; people whose person field (such as reports to) names them; and
  runs they started that have not finished. `POST /api/v1/participants/clean-up`
  removes the named people nothing needs, at most 500 a call, checking each
  again at the time and saying why it kept the rest. Removal is the project's
  usual one: the record and history stay. Both need the designer role.

- **A directory sync puts people in their unit, title, manager and roles.**
  A participant source's mapping can now name `unit`, `title`, `reports_to`
  (the manager's username) and `roles`. Each person is given a main position
  in the unit of that name, marked as the directory's: the next sync moves it
  when the directory moves them and ends it when the directory names no unit.
  Roles the directory names are given and marked the same way; a role or
  position given by hand is left alone. A unit, manager or role the
  organization does not have places nobody and is listed in the sync's
  `notes`. The fields are read only when the mapping names them, so a
  source's own `title` column changes nothing on upgrade. Each sync now
  reports `moved` and up to 200 `changes`, and a person records which source
  last wrote them and when (`synced_from`, `synced_at`).
- **Sync one person now.** `POST /api/v1/participant-sources/{id}/people/{username}/sync`
  reads the source and writes only that person, found by username or, when
  the source renamed them, by external ID. Nobody else is touched and nobody
  is deactivated. Administrators only, as every source operation is.
- **People hold positions in units, and work roles.** A person's place in a
  unit is now a position with a title, who they report to (another person of
  the organization, never themselves) and optional `valid_from` and
  `valid_until` dates: `PUT .../people-groups/{group}/members/{person}`
  takes `title`, `reports_to_id`, `valid_from` and `valid_until` beside
  `role` and `main`. A person can hold several positions, one main. Work
  roles are made per organization (`GET`/`POST
  /api/v1/organizations/{id}/people-roles`, `PATCH`/`DELETE
  .../people-roles/{role}`) and given with `PUT
  /api/v1/organizations/{id}/people/{person}/roles`; they grant nothing and
  are only for routing work. The organization's People list and a project's
  People carry each person's `positions` and `roles`.
- **Who does a step can test title, roles and reports to without a field.**
  A rule tests `title` against every position a person holds now, `roles`
  against each of their roles, and `reports_to` against the manager of their
  main position; a run's starter records the title and manager of their main
  position. The chain endpoints (`.../managers`, `.../reports`) follow the
  built-in `reports_to` when the project has no field of that name. A project
  that already defined its own `title`, `roles` or `reports_to` field keeps
  it: its rules go on reading that field. A position past its `valid_until`
  no longer puts its person in the unit for who does a step.
- **A unit test names several units.** `in` and `in_or_inside` take
  `values` beside `value`, up to 20: a person in any of them matches, so
  "Unit is any of Accounting, Treasury" is one condition.

- **One sign-in sees the work of every project that gives it.** A person
  still signs in to their home project, and
  `GET /api/v1/people/projects` now lists every project that gives them
  work: the home project, other projects of their organization whose people
  scope reaches them, and projects of organizations that accepted a share of
  them. Each entry has its organization and `open`, the tasks it holds for
  them. `GET /api/v1/people/tasks?project_id=…` lists one project's tasks
  (no `project_id` is the home project, as before), and reading, claiming,
  releasing and completing a task by id work in whichever of those projects
  it is in. A project whose scope does not reach the person answers not
  found, as before. Candidate groups are matched only against the groups the
  task's project can name, so being in another organization's group of the
  same name offers nothing. Task links in mail follow the same rules.

- **A shared person works in the organization they are shared with.** Once
  it accepts a share, the receiving organization puts the person in its own
  groups with a role of its own (a head of Sales at home can be a Director
  there), picks them in its projects' people scopes, and its "everyone"
  scope includes them. Its project lists, task assignment by username and
  rules then reach them, including group conditions such as `head_of`.
  Of the person, only their name, username and email cross: a project list
  shows none of the home organization's fields, external ID or sign-in, and
  a rule that tests person fields passes shared people by. Their name,
  password, fields and time away change only at home; the receiving
  organization's writes find nobody. Accepting a share is refused while the
  organization already has somebody of that username, because a task names
  who does it by username. Signing in to the receiving organization's
  projects comes next.

- **Share a person with another organization.** An administrator of the
  person's home organization shares them with
  `POST /api/v1/organizations/{id}/people/{person}/shares`
  `{"organization_id": …}`. The share waits until an administrator of the
  other organization accepts it with
  `POST /api/v1/organizations/{id}/people-shares/{share}/accept`; before
  that, nobody appears there. `GET /api/v1/organizations/{id}/people-shares`
  lists the shares going out and coming in. Either side ends one with
  `DELETE …/people-shares/{share}`, and `?dry_run=true` first says how many
  of the receiving organization's groups and projects the person would
  leave. Ending a share removes only what the receiving organization kept;
  the person stays as they were at home. Only the person's name, username
  and email cross: the receiving organization's People list marks them
  `shared_from` and shows no home project or external ID. Each share, accept
  and end is logged with who did it and for which organization. Migration 78
  adds `person_shares`.

- **An import finds the person the organization already has.** Importing,
  syncing or adding somebody another project of the organization brought in
  puts that person on the project's list instead of making a second record.
  Their home project keeps deciding their name, email, external ID and
  whether they are active; the import summary counts them as `linked` and
  lists in `notes` the rows that said something different. Two records of
  the same username elsewhere are refused until they are merged, and a
  rename by external ID of somebody homed elsewhere is refused for the
  project that brought them in to make.
- **A sync deactivates only its own project's people.** A source set to
  deactivate the people it stops naming leaves alone anybody another project
  brought in, who used to be deactivated for every project.

- **Route a step by group.** A people match condition can test the
  organization's groups: `{"field": "group", "op": "in"}` or `"in_or_inside"`
  a group, `{"field": "group_role", "op": "head_of"}` a group, and
  `"head_of_starters"`, the head of the starter's main group or, with a kind
  as `value`, of their team, department or division. A group with no head is
  answered by the head of the group above it, and a head's own request goes
  to the head above them. See docs/integration.md, "By group".

- **Merge records that are one person.**
  `POST /api/v1/organizations/{id}/people/merge` with `{"keep": …, "merge":
  […]}` folds up to 20 records into the one kept. `?dry_run=true` says what
  the merge would do and changes nothing. The kept record keeps its own
  values and fills what it lacks from the others; the reply lists what was
  filled and what differed and is lost. Group memberships (a head stays a
  head), the projects that held the merged records, sign-in devices and API
  keys move to the kept record. The merged records are marked deleted and
  point at it (migration 77 adds `workflow_users.merged_into_id`), so an
  import that names one of them again updates the kept person instead of
  bringing the duplicate back. For now only records with the same username
  merge, since a task names its assignee by username.

- **An organization makes and deletes its own groups.**
  `POST /api/v1/organizations/{id}/people-groups` makes a group, such as a
  division, department or team, that belongs to the organization and no
  single project. Every project of the organization can name it in a task's
  candidate groups. A name any of the organization's groups already has is
  refused, so one name never means two groups.
  `DELETE /api/v1/organizations/{id}/people-groups/{group}` removes a group.
  The groups inside it move up and its memberships end. Deleting is refused
  while a project's people scope gives work to the group, or while a task
  waiting to be claimed is offered to it. Setting a person's teams in one
  project no longer takes them out of teams that another project made.

- **Find the people an organization has twice.** `GET
  /api/v1/organizations/{id}/people/duplicates` lists the sets of person
  records that are probably one person, made once in each of several
  projects: those sharing an external id, a username (ignoring case) or an
  email (ignoring case), joined transitively. Each set says the strongest
  reason and what the records disagree on (`username`, `email`,
  `external_id`, `display_name` or `field:<key>`). It changes nothing; it is
  the first step of merging them, and takes the role that manages People.

- **An organization's People in one list.** `GET
  /api/v1/organizations/{id}/people?q=&page=&page_size=` lists everybody in
  the organization, whichever project made them, by username, with the
  groups each is in and their main group. `q` finds a person by username,
  name or email. Person field values are a project's and are not listed.

- **An organization's groups nest and have heads.**
  `GET /api/v1/organizations/{id}/people-groups` lists the organization's
  People groups with where each sits, its kind and its heads.
  `PATCH …/people-groups/{group}` with `{"kind"}`, `{"parent_id"}` or
  `{"to_top": true}` sets a kind or moves a group; a move that would put a
  group inside itself, or more than 12 deep, is refused, and two moves at
  once are taken one after the other. `GET …/people-groups/{group}/members`
  lists who is in a group; `PUT …/members/{person}` with
  `{"role": "member" | "head", "main"}` puts somebody in it or makes them its
  head, and `main` makes it their only main group in the organization;
  `DELETE` takes them out. Reading takes the role that reads People, changes
  the role that manages them. Groups are still made, and still found by name,
  in their project.

- **Choose which of the organization's people a project gives work to.**
  `GET /api/v1/participants/scope?project_id=…` returns a project's setting:
  `everyone` in the organization, `groups` (the people in the chosen groups
  and the groups inside them, plus people chosen by name), or `picked` (people
  chosen by name). `PUT` with `{"mode", "groups", "people"}` changes it, and
  with `&dry_run=true` only reports what the change would do: how many people
  the project reaches before and after, who would be let in and left out, and
  how many open tasks the people left out hold. Those tasks are not moved.
  Reading takes the role that reads People, changing it the role that manages
  them, and groups or people of another organization are refused.

- **The database is ready for People at the organization level.** Migration 75
  gives every person, team, person field and directory source the organization
  its project belongs to, lets a team sit inside another and carry a kind
  (division, department, team or your own), lets a team member be its head and
  mark one team as their main one, and records which of the organization's
  people each project can give work to. Every project is set to exactly the
  people it has today, and nothing reads the new columns yet, so no inbox,
  routing rule or API answer changes with this release.

- **A project finds its people through the scope it keeps.** Every inbox,
  directory list, people match and People sign-in now reads a project's people
  through its setting: everyone in the organization, the people in chosen
  groups and the groups below them, or chosen people. Projects upgraded from
  an earlier release, and new projects, keep exactly their own people, so
  nobody new can be given work until an administrator widens a project. A
  project whose setting is missing reads as its own people only, and people
  from another organization are never included. New people, groups, person
  fields and directory sources now record their project's organization.

- **People who match can list rules in order.** A user task's people match
  takes `rules`, each with conditions on the request (`when`: a variable such
  as the amount, or a detail of the starter such as their grade) and on the
  person (`where`). The first rule that is for the request and finds somebody
  chooses, so one HR team can be routed by location without a team per
  branch; `"pick": "all"` offers the task to everyone any rule finds instead.
  `team` limits every rule to one team's members. A match written with
  `where` alone reads as one rule, as before. The timeline names the rule
  that chose, and why each rule above it did not. BPMN files carry rules as
  `<metis:rule>` elements.
- **Number person fields**, tested with `above`, `below` and `between`, and
  a `from_variable` test, so a person condition can read its value from the
  run, such as the department a decision table chose.
- **Trying a rule before deploying it.** `POST /api/v1/people-match/preview`
  answers who a request would go to now, and which rule chose them. It takes
  the Designer role.
- **Who may read a person field's values.** An administrator sets a field's
  `visibility` to everyone, designers, administrators or chosen roles. Other
  readers get People without those values, cannot set or import them, and
  runs leave them out of the `starter` variable; rules still route by them,
  and the words of a match say "hidden" in their place. Database migration 71
  adds `person_fields.visibility`, defaulting every existing field to
  everyone.
- **Who is above and below somebody.**
  `GET /api/v1/participants/{id}/managers` follows a person field such as
  `reports_to` up to the top, and `GET /api/v1/participants/{id}/reports`
  lists the people below, one level or every level, stopping on a loop. A
  people match condition `same_as_starter` takes `levels`, so a step can go
  to the starter's manager's manager (`levels` on `<metis:where>` too).

- **Skip people who are away, and escalate a task nobody takes.**
  `PUT /api/v1/participants/{id}/away` marks somebody away until a time,
  with an optional start and note; `{"away": null}` clears it. A people
  match with `skip_away` leaves them out, trying the next rule when everyone
  a rule finds is away. `escalate_after` (an ISO 8601 duration) offers a
  task nobody claimed in that time to the next rule that finds somebody.
  Both are also `skipAway` and `escalateAfter` on `<metis:match>`.
  Migration 72 adds the away columns.

- **Offer a task again to whoever its rule finds now.**
  `POST /api/v1/tasks/{id}/offer-again` with a reason runs the step's rule
  again, releases the task from its holder, and records the outcome on the
  timeline. Deactivating someone accepts `work.do: offer_again`. Changing
  someone's teams accepts the same `work`, which moves only the tasks they
  held through a team they left. Migrating with rebuilt tasks onto a step
  with a rule now offers the task by the rule instead of to nobody.

- **Who a later step would go to.** `GET /api/v1/instances/{id}/steps/{step}/candidates`
  answers, for a running instance, who a user task would be offered to if the
  run reached it now, without offering it.

- **A step can be offered to the people who match.** A user task's
  `people_match` property names conditions on people's fields (is, one of, at
  or above, the same as the starter's or as a named person's, yes/no), and the
  task is offered to everyone active in the project who meets them all. The
  starter's details are read as the run recorded them, or as People has them
  now when the step says `"starter_details": "now"`. The starter is left out
  unless the rule includes them; a rule can also leave out whoever already
  decided on the run. Nobody matching, or more than 200, offers the task to
  the rule's fallback team, or to nobody named. A deploy refuses a rule that
  names a field or a choice the project does not have. See
  *Offering a step to the people who match* in `docs/integration.md`.

- **People can carry your own fields, and a run keeps who started it.**
  A project defines up to 30 person fields (department, location, grade, unit
  and so on) at `GET /api/v1/person-fields` and
  `PUT`/`DELETE /api/v1/person-fields/{key}`. A field is text, a choice from a
  list the project keeps, yes/no, or a person; a field's kind stays what it
  was created as. Values are set with `PUT /api/v1/participants/{id}/fields`
  and come back as `fields` on each person; an import or directory sync fills
  them from a column mapped as `field.<key>`, and leaves a field it does not
  map alone. Defining fields and setting values take the Designer role.
  Each run now records `started_by`, taken from the sign-in and never from
  the request, and holds the starter's details as they were when it started
  in a `starter` variable (`starter.department`, `starter.teams`, ...). A
  call activity's run inherits its parent's starter. This is the ground for
  assigning tasks to "people who match", which comes next.

- **A person's teams are listed and can be set by hand.** The People
  directory (`GET /api/v1/participants`, whole or paged) now carries each
  person's teams under `groups`; before, it carried none, so the People page
  showed nobody in a team. `PUT /api/v1/participants/{id}/groups` with
  `{"groups": [...]}` makes a person's teams exactly the ones named: teams left
  out are left, teams the project lacks are created, `[]` is no team. A
  designer's, as an import is. Open tasks are untouched; a task offered to a
  team reaches whoever is in it when they look.

- **A process being designed is saved on the server as a draft.** Until now
  the designer kept unsaved work only in the browser that drew it, so nothing
  showed in the process list and nobody else could open it until it was
  deployed. `GET /api/v1/projects/{id}/process-drafts` lists a project's
  drafts without their canvases, and `GET`, `PUT` and `DELETE` on
  `/api/v1/projects/{id}/process-drafts/{key}` read, save and discard one, for
  administrators and designers. A save carries the `revision` it was made
  from (0 starts a draft); one made from a revision somebody has saved past,
  or starting a draft that exists, is answered **409** with who saved it, and
  a discard can name a revision in the same way. A draft is stored and never
  run, so it is checked only as one JSON object of at most about 2 MiB; a
  project keeps at most 200. Saving one changes nothing a runtime runs:
  deploying is still the only way a process reaches the engine. A conflict is
  answered 409 (`aborted` over Connect) wherever the API now says so.

- **A decision step can stop the process when no rule matches.** Set
  `"on_no_match": "fail"` on a business rule task and a table that matches
  nothing refuses the advance with an error naming the decision and the step,
  where the default carries on with empty outputs.

- **The People directory reads a page at a time.**
  `GET /api/v1/participants` takes `page`, `page_size` and `q`, and with any
  of them answers one page, alphabetically by username, with a `page` object
  saying how many there are in all. `q` searches usernames, display names and
  emails on the server, so a search finds people on pages the caller is not
  showing. A request without them answers the whole directory, as before.

### Documentation

- **Sizing the job worker** (`docs/runbooks.md`): how a replica's job
  throughput follows from `METIS_JOB_WORKERS` and the partner's answer time,
  with the audit's measurements, and what to change first.

### Performance

- **A decision is read once a second, not on every evaluation.** Each
  evaluation read the live pointer and the version, and again for each
  required decision; those reads were about 95% of its time. Tables read for
  an evaluation are now reused for `METIS_DECISION_CACHE_TTL` (default `1s`,
  `0` turns it off). A save, release or delete applies at once on the replica
  that made it and within the TTL on the others. A 100-rule table on
  PostgreSQL went from 1,008 evaluations a second to 13,973 with one worker,
  and from 4,249 to 12,673 with eight.

- **FEEL evaluation scales with cores.** Every cached expression was read
  through the LRU's one mutex, so a decision table's cells, a few hundred per
  evaluation, queued on it from every core. A hit is now read without a lock.
  A cached cell on every core of a 4-core machine took 460 ns and now takes
  69 ns; on one core, 285 ns and now 274 ns
  (`BenchmarkCachedCellsInParallel`).

- **A database lookup refuses a login that can see any of Metis's tables.**
  The check before a lookup's first query refused a connection only when its
  login could see all three Metis tables it named, so a login granted
  `connector_instances` alone, and with it every connection's settings, was
  accepted. It now names eight tables only Metis uses and refuses a login that
  can see any one of them.

### Fixed

- **An upgrade stopped by its backup now says why.** The Upgrades page said
  only that the database backup did not complete. It now says when `pg_dump`
  is not installed on the host, when it is older than the database server
  (naming both versions), and otherwise repeats `pg_dump`'s own error, with
  what to do on the host.

- **The deb and rpm packages recommend the PostgreSQL client tools**, which
  apt and dnf install by default, so the pre-upgrade backup finds `pg_dump`.

- **The Upgrades page stops reporting an upgrade the server has moved past,
  and says why one was refused in words.** A refused or rolled-back upgrade
  stayed on the page after the release it was going to had been installed
  another way, so a server running v0.3.0 still said "The upgrade to v0.3.0
  did not start". It is no longer shown once the running release is the one
  it was going to, or later; one that left the database for a restore always
  is. A refusal's detail is now a sentence for whoever asked for the upgrade,
  such as "v0.2.7 was downloaded, but its signature could not be checked",
  and the error behind it is kept as `cause` in the status, for diagnosis.

- **An upgrade reads the signature releases were published with.** Every
  release up to metis v0.9.9 and metis-server v0.2.8 was signed into the
  legacy cosign bundle, which the upgrade's verifier could not parse, so
  `metis upgrade` refused every release with "unknown field
  base64Signature" before changing anything. The verifier now reads the
  legacy bundle as well as the Sigstore one, with the same checks: Rekor's
  signed entry timestamp, the Fulcio certificate and its transparency log,
  the signature, and the release workflow's identity for the tag. Releases
  are signed with `--new-bundle-format` from now on, the format installations
  already out there can read, and the release workflow refuses to publish a
  legacy bundle.

- **A restarted or upgraded machine replaces its own row on the Servers
  page.** Each start of a process registers under a new id, so after a
  restart or an upgrade the row of the run before stayed beside the new one,
  shown as not heard from, for a week. On its second heartbeat a process now
  removes the rows with its name and address that were last heard from before
  it started. A process with the same name and address that is still running
  has said so since, and is kept.

- **A decision that matches no rule no longer leaves an earlier answer in
  place.** A process that came back to the same decision, on a send-back loop,
  and matched nothing the second time kept the first pass's outputs, and the
  gateway after it routed on them. The table's outputs are now set to empty
  when no rule matches, with or without an output mapping. The same holds for
  a connector step and a call activity: an output mapping whose source is
  missing sets its variable to empty and does not keep the earlier value. A
  process that relied on the earlier value surviving now reads nothing there.

- **A call activity's mappings read a path.** `"supplierName":
  "order.supplier"` passed nothing to the called process, because a call
  activity looked its sources up as plain names while a decision and a
  connector step evaluated them. All three now mean the same thing.

- **Deleting the live version cannot put an unreleased draft live.** A live
  version that had run nothing could be deleted while a draft was staged
  above it, and the next start ran the draft, which nobody had promoted. The
  delete is now refused with the version that would have gone live named in
  the error. Taking back a deploy, where the version left has been live
  before, still works. A version that a call activity of another process
  names by number is refused too, naming that step.

- **A program that embeds the engine reports its own version and upgrades from
  its own releases.** The engine's version was stamped only into the `metis`
  command, so metis-server, built from a release tag, still reported `dev`:
  the Upgrades page called it a development build and never offered it a
  release. The new-release check and the upgrade helper also read the `metis`
  command's releases and packages whatever program ran. `engine.WithBuild`
  now names the embedding program's version, package and GitHub repository;
  the release check reads that repository, and `upgrade` downloads that
  package and accepts only a signature from that repository's release
  workflow. The `metis` command is unchanged.

- **The sample installs again with script tasks off.** The expense approval in
  `docs/examples`, which `scripts/seed-sample.sh` and `docs/examples/import.sh`
  import, approved a small expense with a script step. Since script tasks are
  off by default its deploy was refused, so the seed stopped on a normal
  install. That step is now a decision table, `expense-auto-approval`, that
  writes the same two variables, `approved` and `approverNote`, and both
  scripts import every table an example has.

- **A slow partner is no longer called twice.** A job's lease was taken once
  and never renewed, `METIS_HTTP_TIMEOUT` had no upper bound, and a job's
  outcome was written whoever held it. A call slower than the lease let a
  second replica claim the job and call the partner again while the first was
  still waiting, and both recorded an outcome. The worker now renews the lease
  every third of its length while a job runs; every outcome is written only
  while the worker still holds the job, so a run that loses its lease records
  nothing and its work is rolled back; and `METIS_HTTP_TIMEOUT` is held to two
  minutes, the shortest lease the worker accepts.

### Upgrading

- **Personal API keys now end.** Migration 86 gives every live personal key an
  end 30 days after the upgrade. Tell people who use one to make a new key
  before then, or move the system to an inbox app.

- **Migration 84 adds `former_names`**, an empty table. A replica on the
  release before neither reads nor writes it: it cannot rename a unit, and an
  import it runs that renames somebody keeps no former name, as before.

- **`starter` is a name Metis keeps.** A start, message, signal, task
  completion or external task report that sends a variable named `starter`
  is now refused, because the run's starter is recorded from the sign-in. A
  process that used its own `starter` variable needs another name. Migration
  70 adds the `person_fields` table, `workflow_users.fields` and
  `process_instances.started_by`; it takes no long locks.

- **Migration 69 adds `definition_drafts`**, an empty table for the drafts
  above. It takes a brief lock on `projects` for its foreign key, bounded at
  two seconds. Rolling back to a release before it leaves the table unused.

- **The platform database runs on storm v2 and caduceus, not pgx.** storm
  v2 replaced pgx with caduceus, a PostgreSQL driver with no dependencies, and
  Metis moves with it: the main and environment pools, transactions, the
  migration runner, the advisory locks, `--reseal`, the drift report and the
  self-upgrade checks. Connection strings are read as before, pgxpool's
  `pool_max_conns` included, and one written for a pooler in transaction mode
  (`default_query_exec_mode=describe_exec`, `statement_cache_capacity=0`)
  still keeps no statement on the server. A `default_query_exec_mode` that
  asks for text results is no longer refused at start: the pool reads every
  column storm decodes in binary whatever the string says. Two differences:
  the pool connects once when it opens, so a database that is not there stops
  the start (the migrations stopped it a step later before); and a
  connection string naming several hosts is refused. The
  `metis_db_pool_*` metrics keep their names and meaning.

- **Data sources run on caduceus drivers too.** The DB lookup connector
  (PostgreSQL, MySQL, SQL Server) and the People directory's PostgreSQL source
  open through caduceus, so pgx, go-sql-driver/mysql and go-mssqldb leave the
  build. Connection strings keep their form, MySQL's go-sql-driver DSN
  included. The guards stay: the host policy (PostgreSQL's `hostaddr` and
  fallback hosts included), read-only PostgreSQL sessions, one statement per
  MySQL call, and the refusal of LOCAL INFILE. A PostgreSQL lookup keeps no
  statement on the server, so it works behind a pooler in transaction mode.
  A SQL Server `uniqueidentifier` still reads as its usual text form.

- **An instance's variables may not grow past 1 MiB.** Nothing bounded them,
  and every step wrote all of them again, to the instance and to a snapshot.
  A step that would take them past `METIS_MAX_INSTANCE_VARIABLES_BYTES`
  (default 1 MiB of JSON, `0` turns the cap off) now fails: a job is retried
  and then raises an incident, and an API call is refused as an invalid
  argument. Starting an instance over the cap is refused too. An instance
  already over it keeps running for as long as its variables do not grow.

- **Script tasks are off by default.** A script task with a script, and
  `POST /api/v1/processes/execute-script`, now run JavaScript only with
  `METIS_FEATURE_SCRIPT_TASKS=true`. goja has no memory limit: one script
  reached about 1.5 GB inside its five-second budget, and four run at once, so
  a single definition could have the server killed for every tenant. Off, a
  definition with a script is refused at deploy (and at release import and
  simulation), a stored one fails at its step with an error naming the
  variable, and `execute-script` answers 400. Before upgrading, read
  `GET /api/v1/definitions/script-tasks`; if it lists any, set the variable or
  rewrite them as FEEL mappings or service tasks.

### Added

- **An administrator switches a machine between web and worker from the
  Servers page.** `POST /api/v1/machines/{id}/role` with `{"role": "web"}`,
  `"worker"` or `"all"` asks a running machine to take that role; a platform
  administrator alone may ask. The machine hears it on its next heartbeat,
  writes the role into its `config.yaml`, finishes its work as a stop does,
  and starts itself again. The ask is refused when it would leave no running
  machine doing background work, when the machine's operator set its role
  with `METIS_ROLE` or it has no `config.yaml` (the Servers page shows these
  as fixed), and when the machine is not running. A program that embeds the
  engine sees `engine.ErrRestart` from `Run` and calls `engine.Restart()`
  once its own work is done; on Windows `Restart` returns an error and the
  service manager starts the program again. New columns: migration 65.

- **Grule rules import.** `POST /api/v1/decisions/import/grule` takes Grule
  rule files (`.grl`, or Grule's JSON form) and makes decision tables for the
  rules a table can answer exactly, and a process with one business rule step
  per table, in the order the rules chain. `preview: true` stores nothing and
  reports what would become of every rule; without it the tables are stored,
  and with `deploy: true` the process is deployed, in one transaction. A key
  the project already uses is refused rather than given a new version. Rules
  that loop, call functions FEEL has no form for, or depend on Grule's firing
  order are left out with the reason, and so are the rules that read what
  they would have set. Files are parsed by metis's own parser within size,
  count and depth limits and nothing in them is run. See
  `docs/grule-import.md`.

- **A decision can compute its answer.** An output column marked
  `computed: true` holds a FEEL expression on each line (`price * 0.1`,
  `applicant.limit + 500`, `"gold"`), evaluated with the decision's variables
  once the hit policy has chosen the line. Under FIRST only the chosen line is
  evaluated; PRIORITY, ANY and COLLECT see the computed values. A cell that
  cannot be evaluated fails the decision with the line and column named,
  never a null answer. Existing tables are unchanged: a column is a value
  column unless it says otherwise.

- **A machine is added with one command.** On the Servers page an
  administrator makes a one-time code for a machine that runs pages and API
  (`web`), background work (`worker`) or both (`all`). On the new machine,
  `metis join <address> <code>` (or `metis-server join`, which runs the same)
  shows four words; the page shows the same four beside the machine, and an
  administrator presses Accept. This installation's `config.yaml` — its
  database, `ENCRYPTION_KEY` and `JWT_SECRET`, and the new machine's role — is
  then sealed to a key the new machine made and holds alone, collected once,
  and written there readable by its user alone. The command also checks that
  the machine reaches the database it was given. Settings `config.yaml` does
  not hold, such as `METIS_PEOPLE_TOKEN_KEY`, are not handed over.
  New routes: `POST /api/v1/machines/joins`, `GET /api/v1/machines/joins`,
  `POST /api/v1/machines/joins/{id}/accept`, `DELETE /api/v1/machines/joins/{id}`,
  and the public `POST /api/v1/machines/join` and
  `POST /api/v1/machines/join/collect`.

- **People carry your application's own user id.** A person in a project's
  directory has an optional `external_id`, unique within the project. An
  import matches on it first and on the username after, so somebody renamed
  in your application is renamed here rather than added again; somebody
  imported before is linked on their username. A rename that would leave open
  tasks addressed to the old username is applied only with
  `move_open_tasks`, which readdresses them in the same transaction, and is
  reported otherwise. `GET /api/v1/participants?external_id=` finds one
  person. Database migration 64 adds the column; it is nullable, so it
  rewrites nothing.
- **Check an import before running it.** `POST
  /api/v1/participants/import/check` takes the same body as an import, writes
  nothing, and answers each row's outcome (new, update, linked, renamed,
  conflict, invalid), the fields the source used and a sample record.
- **Name a source's fields your way.** An import, a check and a saved
  directory source take a `mapping` from Metis's field names to the source's,
  nested JSON paths included, and an endpoint import takes `headers` for its
  authentication.

- **Every process says it is running.** Each process, web or worker, writes
  its host name, listen address, role, version and start time to the new
  `machines` table every 15 seconds. `GET /api/v1/machines` lists them for a
  platform administrator, with the server's own time to reckon how long ago
  each was heard from; `DELETE /api/v1/machines/{id}` removes one quiet for
  two minutes or more. Machines quiet for a week are removed by themselves.

- **The setup wizard asks what the server is for.** Setup takes
  `server_purpose` (development, staging or production) and `server_name`, and
  writes them to `config.yaml` as `server.purpose` and `server.name`, read as
  `METIS_SERVER_PURPOSE` and `METIS_SERVER_NAME`. An unknown purpose, or a name
  that is not one line, is refused before anything is written. The environment
  still wins over the file.

- **Releases are sent between connected servers.** A release is sent from the
  server it is on to a server after it, and that server collects it when it
  checks in, every minute: staged, as an imported file is, into the project
  with the same organization and project name, and only if it is signed by
  that connection's key. A staging's live note travels with it. The sending
  server shows how far each release got there, as of the last check-in.
  Nothing has to reach a production in a private network. Migration 61 adds
  the table.
- **`METIS_ROLE` splits serving from working.** `web` processes serve the API
  and run no jobs, timers, deliveries, syncs or sweeps; `worker` and the default
  `all` run them. Machines that answer people can then scale apart from the ones
  doing the work, on the same database. An unknown value stops the engine at
  start.

### Changed

- An import's `updated` counts only the people whose details changed or who
  were linked; people named exactly as they were are counted in the new
  `unchanged`. `renamed` and `tasks_moved` are new.

- **A release is checked where it is cut.** Cutting a release now runs its
  decisions' own tests and its processes' saved simulation cases in the
  runtime it is cut from, and refuses the cut, listing what failed, if any
  fail. What passed is recorded in the release as `checked` (when, how many
  decision tests and simulation cases), inside the hash and so inside what a
  release file's signature covers. A production that takes releases straight
  from development, with no staging between, can rely on that. Go live still
  runs the same checks again where the release goes live. Releases cut before
  this carry no `checked` and import as before. The release API's responses
  show `checked` too.

- **The server Metis runs in can keep the release keys itself.** The key a
  release file is signed with and the keys whose files are imported come from
  a `ReleaseKeys` the server supplies (`services.WithReleaseKeys`). Without
  one, they are read from `METIS_RELEASE_SIGNING_KEY` and
  `METIS_RELEASE_TRUSTED_KEYS` as before.

- **`POST /api/v1/login` answers with a challenge, not a session, when a code
  is needed.** The reply carries `second_factor` (`"code"` or `"enrol"`),
  `challenge` and `challenge_expires_at`, and the session comes from `POST
  /api/v1/login/code` or `/api/v1/login/enrol/confirm`. Sessions issued from a
  password alone are refused while two-factor sign-in is required, so everybody
  signs in again after upgrading. Scripts that sign in with a password move to
  an API key.

- **Metis is the engine only; the web app moved to
  [metis-server](https://github.com/gsoultan/metis-server).** This server
  serves the API and no pages: `/` and any other path outside the API answer a
  JSON 404 that says where the app went. The designer, inbox and
  administration pages, and the Playwright suite, are now in metis-server,
  which serves them and forwards the browser's API calls here; set
  `METIS_TRUSTED_PROXIES` to include metis-server's address so the engine sees
  each browser's own address. The `--build-ui` flag is gone, `go build` no
  longer needs a UI build first, and the image and Linux archives no longer
  carry the UI. The engine's Content-Security-Policy is now `default-src
  'none'`, since it serves nothing that loads.

### Added

- **Servers connect by a one-time code.** A development, staging or
  production server (`METIS_SERVER_PURPOSE`) makes a code; the server after it
  enters it with the first server's address, both show the same four words,
  and a second administrator there accepts the connection. Only then are the
  other server's releases and live notes trusted. Each server makes and keeps
  its own signing key, sealed with `ENCRYPTION_KEY`, and an acceptance is
  sealed too, so writing a row into the database is not enough to be trusted.
  A production that accepted a staging requires staging's live note.
  `METIS_RELEASE_SIGNING_KEY` and `METIS_RELEASE_TRUSTED_KEYS` still win when
  set, and the trusted keys then lock connecting from the pages. Migration 60.
  See docs/releases.md.

- **A production can require that a release went live in staging first.**
  Staging gives a signed live note for a release that went live there
  (`GET /api/v1/projects/{id}/releases/{name}/live-note`), and production
  attaches it to the staged release (`POST` on the same path). The note is
  refused unless it is for exactly that release and signed by a trusted key,
  and is checked again at go live. The server says which releases need one
  (`services.WithReleasePolicy`); without a policy none do. Migration 59 adds
  `releases.live_note`.
- **A program that embeds the engine can keep the release keys and say which
  releases need a live note**: `engine.WithReleaseKeys` and
  `engine.WithReleasePolicy`.
- **Staff sign-in asks for a second factor.** After the password, a staff
  account gives a six-digit code from an authenticator app, or one of ten
  one-use recovery codes. An account without an app sets one up at its next
  sign-in, the setup wizard's first administrator included. Each code is taken
  once, wrong codes are slowed per account, and the app's secret is sealed
  with `ENCRYPTION_KEY`. An administrator can remove somebody else's app, never
  their own, and `--reset-two-factor <username>` does it on the server. It is
  required by default; `METIS_TWO_FACTOR=optional` is honoured only beside
  `METIS_DEV_MODE=true`, which `scripts/dev.sh` sets. Migration 57 adds
  `user_second_factors`. See [upgrading](docs/upgrading.md#two-factor-sign-in-is-required-migration-57).

- **A start step's schedule is checked at deploy.** A start step can carry a
  `start_schedule`: every N minutes, every day, every weekday, chosen days of
  the week or a day of the month, at a time of day in a named time zone, with
  optional first and last dates. Deploy refuses one that could not run (an
  unknown rule or zone, a time that is not one, an interval under a minute),
  one on a step that is not the process's own start step, and one beside a
  message or signal name.
- **A start step's schedule starts runs.** At each scheduled time the engine
  starts one run of the process's live version, beginning at the scheduled
  start step. Only the live version's schedule counts: promoting, rolling back
  or an arranged cutover moves the schedule with the version, and a version
  starts nothing for the time before it was live. A scheduled time starts one
  run however many replicas are running. After a time nothing was running, a
  process catches up with one run, not one per missed time. A run starts
  within `METIS_JOB_POLL_INTERVAL` of its time. A scheduled start that fails
  is logged, kept on the process's row in the new `start_schedules` table
  (`failures`, `last_error`) and tried again after a minute, doubling up to an
  hour, with the run still owed. A scheduled run starts with no variables.
  Migration 56 adds the table.
- **A start step can declare what a run must be started with.** Its
  `start_form` property holds a form in the shape a task's form has: a list of
  fields, each with an `id`, a `type` (`text`, `textarea`, `number`,
  `boolean`, `date` or `select`), `required` and `defaultValue`. A start that
  leaves out a required input, or gives one the wrong kind of value, is now
  refused with 400 and a message naming each input, whether it comes from the
  API, a message or a signal. An input left out takes its default. Variables
  the step does not declare are still accepted, and a process that declares no
  inputs starts with anything, as before. A run started by a call activity is
  not held to the called process's inputs. Deploy refuses inputs it cannot
  read, and a schedule on a start step whose required input has no default.

- **A process's scheduled starts can be read and paused.**
  `GET /api/v1/definitions/start-schedule?project_id=&key=` says whether the
  process starts on a schedule, whether that is paused, when the next run is
  due, and the last failure if a scheduled start is failing. The next run is
  the first scheduled time that falls while its own version is live, so it
  follows an arranged cutover. `POST /api/v1/definitions/start-schedule/pause`
  and `/resume` take `{project_id, key}` and answer with the same status; they
  need the role that may promote a version. A pause belongs to the process,
  so it holds across deploys, promotions and cutovers. While paused, scheduled
  times pass and start nothing, and resuming starts nothing for them: the
  first run after a resume is the next scheduled time. Pausing a process that
  has no schedule is refused. Migration 58 adds `start_schedules.paused_at`.

- **Message steps show what they send.** A step that uses Slack, Teams,
  Discord, SMTP, Panmail, SendGrid or push now shows its fields in the step
  panel: the message, and the recipient, subject or device token where the
  connector needs one. Each field takes `{{variable}}` to put in a process
  value, such as `Approve {{po_number}}`. Before, a modeller had to know the
  hidden names (`text`, `content`, `to_email`, `token`) and type them into an
  input mapping, which still works. A field filled in wins over a variable of
  the same name, and changing a step's connector clears them.
- **An Upgrade button on the Upgrades page.** On a package install, a
  platform administrator can upgrade to the newest release from the page:
  they type the release again to confirm, and the server, which cannot
  install anything itself, leaves `/var/lib/metis/upgrade-request.json`. The
  new `metis-upgrade.path` unit, enabled on first install, starts
  `metis-upgrade.service` as root, which runs `metis upgrade` on the request
  with every check the command makes; a request cannot ask for a downgrade.
  The page then shows each step as it finishes, keeps asking through the
  restart, and every open tab reloads into the new version. A refusal, a
  rollback or a database that needs restoring is shown with what to do.
  The button is offered only when the release publishes `release.json`, the
  database can reach it and the trigger is enabled; otherwise the page says
  why. `systemctl disable --now metis-upgrade.path` keeps upgrades to the
  command line.
- **`sudo metis upgrade --to vX.Y.Z` installs a newer release.** On a host
  where the deb, rpm, apk or Arch package installed Metis, the command checks
  the release's signature (issued to this repository's release workflow for
  that exact tag, verified against Sigstore's public root), checks every file
  it downloads against the signed `checksums.txt`, refuses a database too old
  to reach the new release in one step, takes a `pg_dump` backup into
  `/var/lib/metis/backups`, then stops the service, installs the package with
  the host's package manager and waits for the new version to answer
  `/readyz`. If it does not come up and nothing migrated, the previous
  release (downloaded and verified before anything stopped) is reinstalled
  and started. If the database had already migrated, Metis is left stopped
  and the backup is named, because the older release cannot read the newer
  schema. Progress is written to `/var/lib/metis/upgrade/status.json`.
  A downgrade needs `--allow-downgrade`; two upgrades never run at once.
- **Metis says when a newer release is out.** Every six hours the server
  asks GitHub's public API for the release list, and a platform administrator
  sees a banner on every page and an **Upgrades** page: the version running,
  the newest release, its notes, which migrations it would apply to this
  database, whether the database can go straight to it, and how this
  installation (package, container or binary) is upgraded. **Check now** asks
  again, at most once a minute. Nothing is downloaded or installed, and
  nothing about the installation is sent. `METIS_UPGRADE_CHECK=false` turns
  it off; `METIS_UPGRADE_CHANNEL=prerelease` offers release candidates too.
- **Releases say what they do to a database, and sign their checksums.**
  Every tag now publishes `release.json` beside the packages: the schema
  version the release brings a database to, each migration it can apply, and
  the oldest schema it upgrades from without a stop on an earlier release.
  `checksums.txt`, which lists it, now carries a keyless cosign signature
  (`checksums.txt.sigstore.json`) issued to the release workflow, so a host
  can verify a download with `cosign verify-blob` and the identity in the
  release notes. This is the first part of letting an installation upgrade
  itself; nothing changes for an installation yet.
- **An open page notices when Metis has been upgraded.** A tab left open
  kept running the interface it was loaded with, against a server that had
  moved on, until somebody happened to reload it. Every open page now asks
  which build is serving it once a minute while it is in view, and again when
  it comes back into view or back online. When the answer changes it says
  "Metis is now v…", fetches the new version in the background, and reloads
  into it at the next move to another page, which is the moment a reload
  cannot cost anybody what they were typing. **Reload now** does it at once.
- **The database is chosen in the setup wizard.** A server started with no
  `config.yaml` and no `DATABASE_URL` no longer refuses to start: it serves
  the setup wizard and nothing else at `/setup` (behind the setup token in
  its log), answers every other API call with 503, and reports not ready on
  `/readyz`. Once the wizard has saved the database and the keys to
  `config.yaml`, the same process starts on them, with no restart. A Linux
  package install is now `systemctl enable --now metis` and a browser, with
  nothing to edit in `/etc/metis/metis.env` first. `--reset-password` and
  `--reseal` still refuse without a database.
- **The setup wizard sets where the server listens.** A new Server step
  writes the listen address (`METIS_HTTP_ADDRESS`) and the public address
  (`METIS_PUBLIC_URL`) to a `server:` section of `config.yaml`, checked
  before anything is written. The environment still wins over the file, and
  the Settings page shows the value in use. A `config.yaml` with a `server:`
  section is not read by an older release, which refuses unknown keys;
  remove the section before downgrading.

- **Notifications and task links through Panmail.** Metis's own mail — the
  notifications it emails and the task links it mails to People — can go
  through a Panmail gateway instead of an SMTP server. Set
  `NOTIFICATION_PANMAIL_URL`, `NOTIFICATION_PANMAIL_API_KEY` (with the
  `email:send` scope) and `NOTIFICATION_PANMAIL_PROVIDER_ID`, in the
  environment or on the Settings page; the From address stays
  `NOTIFICATION_SMTP_FROM`. Once the gateway URL is set the SMTP server is
  not used, and a gateway missing its key, provider or sender sends nothing
  and says so at start rather than quietly falling back to SMTP. Each message
  carries a key named after the notification or the link, so a send retried
  after a dropped connection is answered with the message already accepted.
  Nothing changes for an installation that sets none of these.
- **Metis sends pushes to a person's devices.** The server can now push to
  every device a person registered in their project, through the project's
  Firebase connection marked "Use for push" (the newest, if several are). A
  device Firebase reports gone is removed; a refused service account stops
  the send and is reported; nobody to reach (no connection, no devices) is an
  answer rather than an error, so a caller can fall back to email. Each send
  records the device's last push. Nothing is written to the notifications
  table. Approval reminders and push templates use this; nothing calls it on
  its own yet.
- **People register their phones for push notifications.** A person's app
  registers the device the Firebase SDK gave it a token for, with their
  People sign-in or one of their API keys: `POST /api/v1/people/devices`
  (`token`, `platform` of `android`, `ios` or `web`, an optional `label`),
  listed with `GET` and removed with `DELETE /api/v1/people/devices/{id}`.
  Registering the same token again changes nothing; registering a token
  another person had moves the device to whoever registered it last, so a
  phone that changes hands stops getting the first person's notifications.
  A person holds at most 20. The token is never sent back, only its last
  four characters. The People inbox lists the person's devices to remove
  one. On the People page, whoever manages the directory sees how many
  devices each person has and removes a lost one
  (`GET /api/v1/participants/device-counts`,
  `GET` and `DELETE /api/v1/participants/{id}/devices[/{device}]`, each with
  `project_id`). Migration 55 adds the table; see `docs/upgrading.md`.
- **Push notifications through Firebase Cloud Messaging.** A built-in
  **Firebase Cloud Messaging** connector (`fcm-push`) on the Connectors page
  sends a push to one device through FCM's HTTP v1 API. Its connection takes
  the Firebase service account key file, uploaded rather than typed and stored
  encrypted like every connector secret, and "Use for push in this project",
  which later reminders and push templates read. A step's payload is `token`,
  `title` and/or `body`, an optional `link` (passed to the app as data, and as
  the web push click target when it is https) and optional text `data`. It
  signs in to Google with the service account itself and adds no dependency;
  the sign-in is reused until shortly before it lapses. The key file's own
  `token_uri` is ignored, so a pasted file cannot send the signed assertion
  anywhere but Google. A device Firebase reports as gone (`UNREGISTERED`, or a
  token from another Firebase project) and a refused service account each come
  back with what to do about it.
- **Email through Panmail.** A built-in **Panmail Email** connector
  (`panmail-email`) sends a step's mail through a Panmail gateway. A
  connection takes the gateway URL, an API key with the `email:send` scope,
  the provider id and the From address, with an optional Reply-To. A step
  sends `to`, `cc` and `bcc` (comma-separated), a `subject`, and a plain
  `body`, an `html` body or both, the same keys the SMTP connector reads.
  The result is `status: sent` and Panmail's `message_id`, which its
  delivery events are keyed by. A send made by a job carries the job's
  idempotency key, so a job retried after a timeout is answered with the
  message already accepted rather than mailing the person twice. A gateway
  over plain `http` is refused unless it is on the same machine, because the
  API key would cross the network in the clear. A bad key, a suppressed
  recipient or a wrong provider id fails the step with what to fix.
- **`scripts/dev.sh` signs you in as `admin` / `admin`.** A fresh
  development database is set up on start with that administrator, instead of
  stopping at the setup wizard; `--wizard` keeps the old behaviour. The
  server's eight-character floor is unchanged: the script sets up with a long
  random password and writes the hash of `admin` into the development
  database. This also mends `./scripts/dev.sh --sample` on a fresh database,
  whose setup the floor had been refusing.

- **Requests on an older approval line can be moved to the new one.** A
  new version of a line never moves a running request; now an administrator
  can. `GET /api/v1/projects/{id}/approval-lines/{key}/behind` lists the open
  requests on each older version, with the migration preview of moving them.
  `POST …/approval-lines/{key}/move` moves the requests it names, all of them
  or a chosen few, through the same migration and its rules. A moved
  request's open step goes to the new line's approvers, so an approver who
  left and was replaced on the line no longer holds it, and a request sent
  back stays with its submitter. A request the migration would refuse (its
  step is gone, or the move would skip an approval) is left on its version
  with why. Both are an administrator's, as a migration is.
  In the UI, an approval line's **Version history** lists them, with where
  each is and who it waits for, to move the chosen ones to the live version.
- **A migration can rebuild tasks it keeps on the same step.**
  `WithTasksRederived` gives an open task on a node kept by id the target
  version's candidates, name, form and due date, as a task moved to another
  node already gets. Off by default, which is today's behaviour. When a
  task's assignee or candidates are a lone variable, a migration now keeps
  the person the task was made for, rather than carrying the variable's name
  across.
- **Approval lines, defined as data.** An approval line is a list of
  approvers in order, each a step offered to users and groups, written as
  JSON instead of BPMN: `POST /api/v1/projects/{id}/approval-lines` (a
  designer's, like an import). metis generates the process, with the gateways
  and the variables each decision is kept in. It is an ordinary definition, so
  versions, scheduled releases and migration work on it unchanged, and a
  request already running keeps the version it was submitted on.
  - `POST …/approval-lines/{key}/requests` submits a request. Who submitted
    it is whoever is signed in.
  - `POST /api/v1/approval-tasks/{id}/decision` approves, rejects or sends
    back a step. A sent-back request goes to its submitter, who resubmits it,
    correcting only the line's declared `fields`, or withdraws it. Rejecting,
    sending back and withdrawing need a comment. Who may decide is the task's
    own rule.
  - `GET /api/v1/approval-requests/{id}` says where a request is: each
    step's state, who decided what, who it waits on, and the whole trail
    across rounds.
- **An assignee or candidate written as a lone variable is read when the task
  is made.** `${submittedBy}` (or `${approvers}`, holding a list) now names
  the person or people the variable holds, as Camunda models expect. Before,
  the text was kept as written, and the task waited for a user literally
  called `${submittedBy}`. Anything other than a lone variable is still left
  as written.
- **People can be deactivated and activated again, and their work goes
  somewhere.** People has a Deactivate action on each person, which lists the
  open tasks they hold and asks what happens to them: handed to someone (with a
  reason, kept on each task's history), put back on offer, or left with them,
  where *Nobody can act on these* lists them until somebody hands them over. A
  hand-over the rules refuse leaves that task with them and says why. Activate
  moves nothing back. `GET /api/v1/participants/{id}/held-tasks` and
  `PUT /api/v1/participants/{id}/active`, a designer's.
- **Tasks nobody can act on are found and listed.** A task names who may do
  it by username and group name, so when that person is deactivated or
  deleted, or the group is deleted or left with nobody active, the task waited
  for ever and nothing said so. All tasks now opens with a *Nobody can act on
  these* list, saying for each task who it waits for and why they cannot act,
  with a **Hand over** that gives it to somebody who can (with a reason, kept
  on its history). The list is `GET /api/v1/participants/stranded-tasks`, an
  operator's to read. A task that names nobody, or names someone by an
  expression, is not listed: the first falls to operators, and who the second
  means was settled when the task was made.
- **A BPMN file carries what a decision step and a call step run.** Import
  reads a business rule task's `camunda:decisionRef` (and
  `camunda:decisionRefVersion`) as the decision it evaluates, and a service
  task's `metis:httpUrl` and `metis:httpMethod` as the web address it calls;
  export writes them back. Before, both were dropped: a decision step deployed
  from a file failed on its first token with no table to evaluate, and a call
  step ran as a step with nothing to call. A service task with a worker topic
  still waits for the worker. A user or manual task's Camunda form
  (`camunda:formData` under `extensionElements`) is read as its form and
  written back; before, it was dropped, and since a task may set only the
  variables its form declares, an imported approval could not record its
  decision. This is what lets a client that deploys BPMN,
  such as the Go SDK, deploy those two kinds of step at all.
- **Linux packages.** Every release now also ships `.deb`, `.rpm`, `.apk`
  and Arch `.pkg.tar.zst` packages for amd64 and arm64. Each creates a `metis`
  system account, installs a hardened systemd unit (OpenRC on Alpine) and
  `/etc/metis/metis.env`, and keeps state in `/var/lib/metis`. A package never
  starts or restarts the service on its own, on install or on upgrade; set
  `DATABASE_URL` and run `systemctl enable --now metis`.
- **Protected environments and the Releaser role.** An environment marked
  *protected* (production, usually) refuses a designer's deploy, delete,
  promote and schedule of a process or a decision; a new built-in role,
  `RELEASER`, may do them there, and an administrator still may everywhere.
  An installation that runs nothing but production marks its own runtime with
  `METIS_PROTECTED_RUNTIME=true`. Nothing is protected until somebody says so.
- **A step can name its connection by name.** A service task's `connection`
  property names the project's connection as it is called in the runtime the
  step runs in, so a model promoted from development to production reaches
  production's connection rather than an id that only exists in development.
  The name wins over `connector_instance_id` and `connector_id`; a name with
  no connection, or one two connections share, raises an incident.
- **Releases: design in development, make it live in production.** A release
  is a set of process and decision versions cut where they were tested and
  moved, unchanged, to the next environment of the project: imported there
  staged (stored, checked, not live), then made live in one step, decisions
  and processes together, and rolled back to the release before. A release
  carries the decisions its processes consult and the processes they call,
  names connections by name, and is refused at import where a connection it
  calls is missing or its content changed since it was cut. Staging is
  optional: import straight into production. See
  [Releases](docs/releases.md).
- **A release is checked before it goes live.** Its decisions must pass their
  own tests and its processes their saved simulation cases, against the
  release as it would be live; its connections must still exist. In a
  protected environment a second person, who neither cut nor imported it,
  approves it first.
- **Releases between installations.** A release exports as a file signed
  with `METIS_RELEASE_SIGNING_KEY`, and an installation imports it only when
  `METIS_RELEASE_TRUSTED_KEYS` names the key and the content is what was
  signed. For a production that is an installation of its own.
- **A Releases page, and a banner that says where you are.** Operate →
  Releases cuts, imports, approves, makes live and rolls back releases. Every
  page says which environment it is served from, in red when that one is
  protected.
- **A page for each organization.** Administer → Organizations → an
  organization's name opens it: an overview with its member and project
  counts, its members and their roles there (add one, change their roles),
  its projects, and, for its administrators, its name, description and
  deletion. Another organization's page offers to switch to it first, since
  the server answers for the organization being worked in.

### Security

- **PostgreSQL driver moves to pgx 5.12.0.** It fixes two advisories:
  GHSA-95fj-3fxw-g62g, where a server impersonating PostgreSQL could skip
  authentication despite `require_auth` or `channel_binding=require` when the
  connection did not verify the server's certificate, and GHSA-j38q-h3ph-jjpq,
  an injection in simple-protocol batches, which Metis did not use (database
  lookups already force the extended protocol). The AWS SDK and storm 1.12.1
  move with it; the generated store is regenerated and only its header changes.
- **golang.org/x/crypto moves to 0.59.0**, with its SSH fixes (peer-controlled
  strings quoted in errors, a lost connection fails `OpenChannel`, rejected
  public-key queries count towards `MaxAuthTries`). The AWS SDK, panmail-sdk
  0.1.2 and storm 1.12.2 move with it, and the generated store is regenerated
  for storm 1.12.2. grpc stays on 1.83.2 and sigstore-go on 1.3.0:
  sigstore-go 1.4.0 requires grpc 1.84.0, which does not carry the
  GO-2026-6443 fix.

### Fixed

- **Two refusals were in the wrong shape.** The 503 a server that is not set
  up yet answers on `/api/`, and the 404 for a path outside the API, were
  `{"err": …}`; every other refusal is `{"error": …}`, which is what
  metis-sdk and the web app read. They are `{"error": …}` now, so a client sees
  the message instead of raw JSON.

- **SMTP on port 465 works.** A connection on 465 now speaks TLS from the
  first byte, as servers on that port expect; it used to wait for a greeting
  until the step timed out. Messages also carry `Date` and `Message-ID`
  headers, a subject that is not plain ASCII is encoded so it reads as
  written, and a step can send `cc`, `bcc` and an `html` body beside the
  text. Username and password are optional on new installations, for relays
  that take mail without signing in.
- **SendGrid says what is missing before it calls SendGrid.** A send with no
  API key, sender, recipient, subject or content fails the step and names the
  value, instead of failing at SendGrid and being retried.
- **An HTTP connection with unreadable headers stops the call.** Headers that
  are not a JSON object used to be dropped with a log line, so a mistyped
  `Authorization` header sent the request unauthenticated. The step now fails
  and says to fix the headers on the Connectors page.
- **Discord and Teams steps with no message fail instead of posting filler.**
  They used to post "No content provided" or "No message text provided" and
  report the message sent. Like Slack, they now fail the step and say which
  field is missing. Both read the message from `text` or `content`.
- **Teams messages reach Workflows webhooks.** The Teams connector now sends
  an Adaptive Card, which the Workflows webhooks replacing Office 365
  connectors require; a plain `text` body posted nothing there. Office 365
  webhook URLs still work. A `title` in the step is shown in bold above the
  text, and a 202 answer counts as sent.
- **A connector's named failure takes the path drawn for it.** A connector
  manifest that names a failure (`bpmn_error: CARD_DECLINED`) is now caught
  by an error boundary event with that code. Before, only a boundary with no
  code caught it: the job was retried and raised an incident instead.
- **A failure the manifest calls final is not retried.** A matched error rule
  without `retryable: true` now fails the job after the first attempt, with
  its incident, instead of spending three attempts on the same answer. A
  retryable rule's `retry_after` is honoured, up to one hour. Failures no rule
  names are retried as before. Check manifests whose error rules name a
  temporary failure (a 503, say) and add `retryable: true` to them.
- **Complete on All Tasks opens the task's form.** It used to complete the
  task at once with no variables, so an approval could be finished without
  anybody answering it. It now opens the same form the inbox does. The server
  also refuses a completion that leaves out a field the form marks required
  (absent, null or empty; `false` and `0` are answers), unless a condition can
  hide that field, so an API or SDK caller can't skip it either. A client
  that completed such a task with no variables now gets an invalid-argument
  error naming the fields.
- **Opening a process no longer makes an unsaved draft.** The designer saved
  the canvas to the browser a few seconds after it opened, edited or not, so
  the next visit said "You have unsaved changes … never deployed" about a
  process nobody had changed, and the header said "Not deployed yet" on a live
  one. A draft is now kept only when the canvas differs from the deployed
  version (moved shapes count, measured sizes don't). A draft that matches the
  deployed version is forgotten, including ones left by earlier builds. The
  header names the version ("Version 3 · no unsaved changes", or "Changes to
  version 3 kept in this browser").
- **Built with Go 1.27.4.** CI and the container image move from Go 1.27.3
  to 1.27.4 (and go.mod requires it, so release builds use it too), which fixes GO-2026-6859: a race on a `MaxBytesReader` body's
  headers that can crash an HTTP/1 server. govulncheck finds it reachable
  from every Metis HTTP handler. The fix is in the standard library, so
  nothing in Metis's own code changes.
- **An ended session goes to the sign-in page, and back.** A page whose
  requests came back 401 because the person had signed out in another tab
  showed "Unauthorized" on every card and stayed there; it now signs out and
  opens the sign-in page, as an expired token already did. The sign-in page
  says the session ended, and signing in returns to the page and filters the
  person was on. The return address is only followed when it is a path inside
  the app.
- **Errors read as sentences.** A reply with no explanation of its own (the
  bare "Unauthorized", "Forbidden" or "Internal Server Error", a proxy's error
  page) and a request that never reached the server ("Failed to fetch") are
  now shown as what they mean and what to do, such as "Your session has
  ended. Sign in again to continue." or "Metis can't be reached right now.".
  The server's own explanations are shown as before.
- **An older GORM database upgrades without a stop on 0.6.0.** A database
  that stopped anywhere from migration 42 to 48 is converted to the storm
  model's tables directly, as one at 49 always was; before, it was refused
  and had to be started once on 0.6.0 first. Only a database before 42 still
  needs that, and the refusal now names 0.6.0 and the version it starts
  from. `scripts/dev.sh` checks a development database before starting the
  server and, at a terminal, offers to drop and recreate one that is too old.

- **Switching organization switches what the server works in.** The app never
  sent `X-Organization-ID`, so every request went to the account's first
  organization whatever the header showed; it now names the one chosen, and
  the page's data and live events are read again after a switch.
- **The organization picker lists every organization you are in, and always
  shows.** `ListOrganizations` answered only the organization a request was
  for, so somebody in three saw one, and the picker appeared only with two or
  more. It now lists the signed-in caller's memberships; a call with nobody
  signed in is unchanged. The picker offers the Organizations page and a new
  organization, the page has a *Switch to it* button and marks the one being
  worked in, and a new organization is switched to as soon as it is created.

### Upgrading

- **Upgrade to 0.6.0 first.** This release upgrades only a database at
  migration 49, the last one 0.6.0 applies. A database on 0.5.0 or earlier is
  refused at boot, with nothing changed, until 0.6.0 has been started against
  it once ([Migration 50](docs/upgrading.md#migration-50-the-database-takes-the-storm-models-shape)).
- **50** converts the database to the storm model's tables, in one
  transaction: text holding JSON becomes `jsonb`, columns the model declares
  NOT NULL become so, and GORM's index and key names give way to the model's.
  A row the new constraints refuse rolls the whole conversion back, and the
  server does not start. It rewrites tables, so plan a maintenance window
  sized by the rehearsal, and take a backup first.

- **51** adds `archived_instances`. A short step: it creates an empty table.
- **Environments archive their finished instances.** Until now only the main
  database's were archived. The first sweep after the upgrade archives every
  environment's instances finished longer ago than the period (90 days
  unless set), into that environment's own archive
  ([Environments archive their own finished instances](docs/upgrading.md#environments-archive-their-own-finished-instances)).
- **52** adds `environments.protected`, false for every environment already
  saved. A short step: nothing changes until somebody protects an environment.
- **53** adds the `releases` table, empty. A short step.
- **54** adds `releases.imported_by` and `approved_by`. A short step.
- **Finished instances are archived after 90 days.** With
  `METIS_RETENTION_FINISHED_INSTANCES_DAYS` unset, the first sweep after the
  upgrade moves every completed or cancelled instance finished more than 90
  days ago into the project's archive. Set it to `0` before upgrading to keep
  every instance live, as before
  ([Finished instances are archived](docs/upgrading.md#finished-instances-are-archived-migration-51)).

### Added

- **An archive of finished instances.** The retention sweep no longer deletes
  a finished instance past its period: it writes the instance, its tasks,
  service calls, incidents, notifications, variable history and audit trail
  to one sealed record in `archived_instances`, then removes the live rows.
  `GET /api/v1/projects/{id}/archived-instances` lists a project's archive,
  searchable by process and business key, and
  `GET /api/v1/archived-instances/{id}` opens one record; both are open to
  whoever may read the project's instances. `METIS_RETENTION_ARCHIVE_DAYS`
  removes archived instances after that many days; unset, they are kept.
- **Archive records can be kept outside the database.**
  `METIS_ARCHIVE_STORE=directory` with `METIS_ARCHIVE_DIR`, or
  `METIS_ARCHIVE_STORE=s3` with `METIS_ARCHIVE_S3_BUCKET` (and
  `_PREFIX`, `_REGION`, `_ENDPOINT`, `_PATH_STYLE` for an S3-compatible
  service), sends each record there once its archive commits. The database
  keeps the searchable index and, sealed with `ENCRYPTION_KEY`, each record's
  own key; a key rotation reseals the rows and never rewrites a stored record.
  Records written to an earlier store stay readable while its settings are
  set.

### Changed

- **GORM is gone.** The schema, its migrations and every query go through
  storm.
- **`METIS_RETENTION_FINISHED_INSTANCES_DAYS` archives instead of deleting**,
  and defaults to 90. The audit entries an archived instance's run wrote go
  into its record; the entries naming somebody who acted stay in the live
  audit log as well.

## [0.6.0] - 2026-10-29

A minor release whose upgrade is quiet unless you rely on one of the changes
under **Upgrading**. Tasks start moving from Users to People: People sign in
on their own page, work their tasks there or from a link they are mailed, and
give their own systems keys of their own; Users keep their tasks until you
switch over. Outgoing webhooks deliver process, task and incident events,
signed and retried. Server settings can be changed on the Settings page, and
setup asks for a token. The designer simulates the diagram being edited and
replays a real instance on another version.

**0.6.0 is the release every installation passes through.** The next release
upgrades only a database at migration 49, so an installation on 0.5.0 or
earlier starts 0.6.0 once before moving on. Migrations 37 to 49 run at the
first boot; several of them stop the upgrade on purpose rather than hold a busy
table behind a long read.

### Upgrading

Read [`docs/upgrading.md`](docs/upgrading.md) first, and rehearse on a copy of
your own data with `scripts/upgrade-rehearsal.sh`. What needs a decision or an
action, in the order it bites:

- **Migration 42 needs `ENCRYPTION_KEY`.** It seals every inbound webhook's
  secret and stops the upgrade if no key is configured while any secret is in
  the clear. Once it has run, the previous release refuses every signed
  delivery, so rolling back means restoring the backup ([Migration
  42](docs/upgrading.md#migration-42-inbound-webhook-secrets-are-sealed)).
- **Setup asks for a setup token.** A server with no administrator prints a
  one-time token in its log, or takes `METIS_SETUP_TOKEN`. Automation that
  runs the setup wizard must pass it.
- **Signing out ends every session of the account.** `POST /api/v1/logout`
  ends the account's sessions on every device; a token copied elsewhere stops
  working within `METIS_AUTH_CACHE_TTL`.
- **A new account's password must be 8 characters to 72 bytes.** Creating one
  through the API, Connect or the SDK with a shorter or longer one is a 400.
  Existing accounts are not touched.
- **Asking for another organization is a 403, not a 401.** An integration that
  signed in again on a 401 for this now gets a 403 with the reason.
- **An organization is deleted only once it is empty.** The delete is a 400
  that names what is still there.
- **Tasks move from Users to People, when you choose.**
  `METIS_TASKS_ALLOW_PLATFORM_ACTORS` is on by default, so nothing changes on
  upgrade; the log names each User who still acts on a task ([Tasks move from
  Users to People](docs/upgrading.md#tasks-move-from-users-to-people)).
- **`WEBHOOK_ENDPOINTS` is deprecated.** It still posts every event of every
  project to every address in it, unsigned and once, and now says so in the log
  at boot. Register each of its receivers as an outgoing webhook of its
  project, then unset it.
- **Retention holds and periods need every replica on 0.6.0.** With a
  retention setting set, finish a rolling upgrade before relying on a hold or
  a process's period: a replica on the previous release reads neither
  ([Migrations 37 and
  38](docs/upgrading.md#migrations-37-and-38-retention-holds-and-periods)).

Migrations 37 to 49 run at the first boot. Take a backup first: a rollback
does not undo a migration.

- **37** creates the retention holds, and stops if `projects` is held for
  more than two seconds; it finishes on the next start.
- **38** creates the processes' retention periods, and stops on the same
  bound.
- **39** gives every instance a business key column, and **stops the upgrade
  if `process_instances` is held for more than two seconds**. It then builds
  the index the search reads through concurrently ([Migration
  39](docs/upgrading.md#migration-39-an-instance-carries-a-business-key)).
- **40** adds the two tables outgoing webhooks are kept in. Nothing existing
  is rewritten ([Migration
  40](docs/upgrading.md#migration-40-outgoing-webhooks)).
- **41** creates the table of the workers that fetch external tasks. It is new
  and empty, so it holds nothing up ([Migration
  41](docs/upgrading.md#migration-41-the-workers-that-fetch-external-tasks)).
- **42** encrypts every inbound webhook's secret, and **stops the upgrade if
  no `ENCRYPTION_KEY` is configured** while any secret is still in the clear.
  Once it has run the previous release refuses every signed delivery, so a
  rollback means restoring the backup ([Migration
  42](docs/upgrading.md#migration-42-inbound-webhook-secrets-are-sealed)).
- **43** creates the simulation cases a process keeps, and stops if
  `projects` is held for more than two seconds; it finishes on the next start
  ([Migration
  43](docs/upgrading.md#migration-43-a-process-keeps-its-simulation-cases)).
- **44** gives every job the organization it is work for, and **stops the
  upgrade if `jobs` is held for more than two seconds**. It then builds the
  index the claim reads through concurrently. Jobs made before it carry no
  organization and share one turn until they have run ([Migration
  44](docs/upgrading.md#migration-44-a-job-carries-its-organization)).
- **45** creates the batch operations and their per-instance results, and
  stops if `projects` is held for more than two seconds; it finishes on the
  next start ([Migration
  45](docs/upgrading.md#migration-45-batch-operations)).
- **46** gives every audit entry a column naming who acted, and **stops the
  upgrade if `audit_logs` is held for more than two seconds**. It then builds
  the audit log's two indexes concurrently. Entries written before it keep
  their actor only on the instance's history ([Migration
  46](docs/upgrading.md#migration-46-an-audit-entry-names-who-acted)).
- **47** creates the task links People are mailed, and stops if `projects` is
  held for more than two seconds; it finishes on the next start ([Migration
  47](docs/upgrading.md#migration-47-task-links)).
- **48** creates the keys People give their own systems, and stops if
  `workflow_users` is held for more than two seconds; it finishes on the next
  start ([Migration 48](docs/upgrading.md#migration-48-personal-api-keys)).
- **49** creates the table server settings saved on the Settings page are
  kept in. It is new and empty and holds no lock on an existing table
  ([Migration
  49](docs/upgrading.md#migration-49-server-settings-saved-on-the-settings-page)).

### Security

- **The setup wizard asks for a setup token.** Setup is anonymous by
  necessity, so whoever reached a fresh installation first became its
  administrator, and its connection test answered anyone's network probes. A
  server with no administrator now prints a one-time token in its log, or takes
  `METIS_SETUP_TOKEN`, and refuses setup and the connection test without it.
  Ten wrong tokens a minute stop it comparing. `scripts/dev.sh` chooses the
  token and passes it to `scripts/seed-sample.sh`; run the seed script on its
  own with `METIS_SETUP_TOKEN` set.

- **A new account needs a password it can sign in with.** Creating an account
  through the API, Connect or the SDK took any password, an empty one
  included, and the account then signed in with it; only the UI's form
  refused one shorter than 8 characters. Creating an account, and the first
  administrator at setup, now take the floor a reset or a change does: at
  least 8 characters, at most 72 bytes, refused with a 400. A password over 72
  bytes was a 500. Accounts that already exist are not touched.

- **Signing out ends the session on the server.** Signing out cleared the
  token in the one browser it was in, and the token went on working for the
  rest of its 24 hours wherever else it had been copied. `POST /api/v1/logout`
  now ends every session a local account has, on every device, and the UI
  calls it when somebody signs out. An account that signs in through an
  identity provider is refused with a 400 and signs out there. On a server
  with replicas the other replicas refuse the old token within
  `METIS_AUTH_CACHE_TTL`, 5 seconds by default.

- **A project's People directory is its organization's alone.** Listing a
  project's participants, importing or syncing people into it and removing
  them checked only that the caller was signed in, not that the project was
  theirs: anybody signed in to any organization could read another
  organization's directory, names and addresses included, and add people to
  it, given the project's id. The directory now answers a project outside the
  caller's organization as not found, as every other per-project read does.

- **An inbound webhook's secret is encrypted at rest.** The secret a partner
  signs deliveries with was stored as it was, though it was documented as
  encrypted, so a backup, a read replica or a `SELECT` on `webhooks` was enough
  to forge any partner's deliveries. It is sealed with `ENCRYPTION_KEY` like
  every other credential now, and migration 42 seals the secrets already
  stored, deleted webhooks' included. Partners change nothing: the secret
  itself is the same. `metis --reseal` moves these secrets with the rest when
  the key is rotated.

### Added

- **Server settings can be changed on the Settings page.** A platform
  administrator sees every setting the server reads, grouped (email, sign-in,
  retention, workers, limits, caches, observability), where its value comes
  from, and changes one with a reason. Every change is kept with who made it
  and why (migration 49); a secret such as the mail password is stored sealed
  and never sent back to the browser. A value set in the environment still
  wins and is shown locked. Retention periods and execution limits apply
  without a restart; the rest say they wait for one. The database, keys,
  listen addresses and guardrails stay environment-only and are listed
  read-only with the reason.
- **An administrator can set a colleague's password.** Editing an account
  on Platform access now has a *New password* field: left empty, the
  password stays as it is; filled in, it replaces it and signs the account
  out everywhere. Before, a forgotten password on a running installation had
  one answer, `--reset-password` on the server. It asks what deleting the
  account asks: an administrator of every organization the account belongs
  to, and a platform administrator for an account holding a role in every
  organization. It is refused for your own account, which the Profile page
  changes with the current password, and for an account an identity provider
  signs in. Each one is logged with who set it, never the password
  (`PUT /api/v1/users/{id}/password`).

- **An administrator sets a person's password for the People login.** The
  People page has a key button on each row: the password set there is the one
  the person signs in to their tasks with, and it ends every People session
  they had. It takes the role an import takes, reaches only a person in the
  named project of the caller's own organization, and is logged with who set
  it, never the password (`PUT /api/v1/participants/{id}/password`). Until
  now a person imported without a password had no way to get one.

- **People can sign in, separately from Users.** `POST /api/v1/people/login`
  takes a project, the username a process names the person by, and the
  password an administrator set, and answers with a People token: PASETO
  `v4.local`, sealed with `METIS_PEOPLE_TOKEN_KEY`, good for 12 hours.
  `GET /api/v1/people/me` says who it signs in. A People token is accepted
  under `/api/v1/people/` and refused everywhere else; a User's token is
  refused under `/api/v1/people/`. Every request re-reads the person, so
  removing or deactivating them, or setting a new password, ends their
  sessions at once. Failed sign-ins are throttled per project and name and
  all read the same. Unset, `METIS_PEOPLE_TOKEN_KEY` leaves People unable to
  sign in and changes nothing else.

- **People work their tasks through their own routes.** With a People token,
  `GET /api/v1/people/tasks` lists the open tasks given to the person by name
  or offered to them or to a People group they are in, in their project only.
  `GET /api/v1/people/tasks/{id}` reads one, and `POST .../claim`,
  `.../release` and `.../complete` act on it under the same rules a User's
  claim and completion follow: candidate users and groups, separation of
  duties, and only the variables the form declares. The actor is the token's,
  never the body's. A task given to somebody else, or in another project,
  answers 404, so a person learns neither that it exists nor whose it is. A
  person may give back a task they took from a pool, not one given to them by
  name, and never takes a task that names nobody.

- **A person can give their own systems keys of their own.** On their page at
  `/p/`, a person makes a key for each system that works their tasks for them,
  named for that system, and revokes one without touching the others. A key is
  sent as `Authorization: Bearer mpk_…` to the People task API and acts as
  that person and nobody else: it reads, claims, releases and completes their
  tasks, and cannot make, list or revoke keys, which takes their sign-in. A key
  is shown once, when it is made; only its SHA-256 is stored. A person keeps at
  most 20 live keys. A key stops working when it is revoked or its person is
  removed or deactivated, and a platform route refuses it as it refuses a
  People token. Migration 48 adds the `person_api_keys` table.

- **A task link lets a person do a task without signing in.** With
  `METIS_PUBLIC_URL` and the notification mail settings set, a task created
  for, handed to, delegated to or handed back to somebody in the People
  directory mails each person it names a link to it, `<address>/p/t#<token>`.
  The page shows the task and its form and completes it as that person, under
  the same rules their own sign-in would. A link is good for one task and one
  person, once, for `METIS_TASK_LINK_LIFETIME` (7 days unless set). It stops
  working when its task is completed, withdrawn or given to somebody else, or
  its person is removed or deactivated; on a task offered to several people
  the first to submit wins. Opening a link changes nothing, so a mail scanner
  that opens it does not act on the task. The token is never stored, only its
  SHA-256, and travels after the `#`, which a browser does not send. Migration
  47 adds the `task_links` table.

- **The designer picks People, not Users, for a task.** A user task's
  assignee, candidate users and candidate groups now come from the project's
  People directory and its People groups, read from
  `GET /api/v1/participants` and the new
  `GET /api/v1/participant-groups?project_id=`. A name already in the
  definition that is not in the directory stays selectable and is labelled
  as such, and checking the process warns about each one before deploy;
  expressions such as `${initiator}` are left alone. Both reads answer only
  for a project in the caller's own organization.

- **People have a page of their own.** `<address>/p/?project=<id>` signs a
  person in with their username and password and lists the tasks given or
  offered to them. From there they take a task offered to several people,
  give back one they took, and complete one with its form. The People page
  shows the address to hand them. The People session lives in that browser
  tab only, apart from any User session, and signing out of one leaves the
  other alone.

- **A switch-over window for moving tasks from Users to People.**
  `METIS_TASKS_ALLOW_PLATFORM_ACTORS`, on by default, keeps today's
  behaviour: a User a task names can claim and complete it. Each time one
  does, the log names the User and the task, so whoever moves the
  installation over can see who still relies on it. Set to `false`, a User's
  claim and completion answer 403 and only People do tasks; setting it back
  is the rollback. The default becomes off in a later release.

- **The People page says what People lack before the switch-over.** *Check*
  lists every name the project's open tasks and live models use, as
  assignee, candidate user or candidate group, that is not a person or a
  People group of the project, with where it is used. A name a User of the
  organization has is added from their account, with no password; a group
  the organization has is made a People group with its members. One button
  adds all that can be added (`GET /api/v1/participants/gaps`,
  `POST /api/v1/participants/gaps/fill`). Expressions such as `${initiator}`
  are left out, and another organization's Users are never read.

- **An audit log of what people did, across the organization.** Who waived,
  cancelled, held, migrated, reassigned, activated, approved or rejected
  what was written down on each instance's own history and nowhere it could
  be searched. The Audit log page, under Administer, lists every entry a
  person's act wrote, newest first, filtered by who, which kind, which
  project and when, and links each to its instance. It is an
  administrator's, of their own organization, and outlives the instances it
  names: the retention sweep removes instances and never the trail. Acts
  recorded before migration 46 are not in it
  (`GET /api/v1/audit/operations`; [The audit
  log](docs/runbooks.md#reading-the-audit-log)).
- **Large variable values can be kept out of the instance's row.** With
  `METIS_PAYLOAD_DIR` set, a variable larger than
  `METIS_PAYLOAD_THRESHOLD_BYTES` (64 KiB by default) is sealed into a file
  once, and the instance row and each variable snapshot refer to it. An
  instance carrying a document used to write it again into its row and into a
  new snapshot at every step. Nothing that reads an instance sees the
  difference. Off unless set; the directory must be shared by every replica
  and backed up with the database, which `scripts/backup.sh` now does
  ([Large variable values](docs/postgresql.md#large-variable-values)).
- **Retry or cancel every instance a filter matches, in one request.** An
  operator retries, and an administrator cancels, the instances of a project
  that match the instance list's filter: status, process, business key, or
  needing attention. A dry run says how many match; one operation takes up to
  10,000. It is worked through in the background, each instance exactly as the
  single-instance retry or cancel does it, and keeps what came of each:
  succeeded, failed with why, or skipped. It acts as whoever asked, checked
  again every 50 instances, and stops itself if they lose the role. Anybody
  who runs the organization can stop it with a reason ([Retrying or cancelling
  many instances at
  once](docs/runbooks.md#retrying-or-cancelling-many-instances-at-once)).
- **Workers share their time between organizations.** The job claim took the
  oldest due jobs whoever they belonged to, so one organization that queued
  ten thousand timers at once held every worker until they had all run, and
  another's reminder due a second later waited behind them. Each organization
  with work due now has its oldest job in the first turn of a round, its
  second oldest in the second, and so on; one organization alone still gets a
  full round. A round looks at up to 1,000 organizations, from a random place
  each time, and fills whatever is left oldest first, so it is never smaller
  for being fair. Measured on PostgreSQL 16: 4ms a round with 50 organizations
  holding jobs, 10ms with 100,000.

- **Outgoing webhooks.** An administrator registers an address for a
  project's `process.started`, `process.completed`, `task.created` and
  `task.completed` events, and each one is posted to it signed with the
  webhook's own secret, with a delivery id that stays the same across retries.
  The event is queued in the transaction of the step that raised it, so a
  rolled-back step is never announced and a committed one is announced even if
  the server stops; a receiver that does not accept it is tried ten times over
  about a day. The address is checked against the egress policy when it is
  saved and at every dial, and no delivery carries process variables
  ([Sending events: outgoing
  webhooks](docs/integration.md#sending-events-outgoing-webhooks)).
- **Outgoing webhooks in the UI.** The connectors page lists a project's
  outgoing webhooks with the events each is sent. An administrator adds one
  there, choosing its events in plain words and copying its secret from the
  one dialog that shows it; sends it a test and sees the request, the
  receiver's answer and how the signature was made; and reads its delivery
  log, filtered by where deliveries stand, retrying or stopping one from it.
  A failure says what to do next, such as checking the signing secret on a
  401.
- **Try a delivery to an incoming webhook before the partner sends one.**
  Each incoming webhook on the connectors page has *Try a delivery*: paste the
  body the partner would post, optionally with its three signature headers,
  and see each check a real delivery meets, in order. Whether the signature
  matches the webhook's secret, which value the correlation rule finds, which
  waiting instances it would move on or which processes it would start, and
  why a real delivery would be refused. It is a dry run: no process moves and
  the delivery ID is not used up. The answer never contains the signature a
  body should have had. For a designer, as setting the webhook up is
  ([Trying a delivery](docs/integration.md#trying-a-delivery-before-the-partner-sends-one)).
- **Try an outgoing webhook, and read what it was sent.** An administrator can
  send a webhook a signed sample of any of its events and see the request as
  it went out, signature included, and the receiver's answer; the sample is
  marked as a test and names no real instance. Each webhook keeps a log of its
  deliveries, newest first and filtered by where they stand, from which a
  pending or failed delivery can be retried at once and a pending one stopped
  ([Trying a receiver](docs/integration.md#trying-a-receiver-and-reading-what-it-was-sent)).
- **An outgoing webhook can be told of incidents.** `incident.raised` is
  sent when a call or a worker fails with no retries left, and when somebody
  holds an instance at a step. It names the incident, the step and the case,
  and not the incident's text, which can quote what the failed call sent; a
  receiver reads that from the API. Incidents raised by a failed job or
  external task now also have an entry in the audit trail
  ([Sending events](docs/integration.md#sending-events-outgoing-webhooks)).
- **Simulate the diagram you are editing, without deploying it.** In the
  designer, Simulate now runs the canvas: the version you opened while the
  canvas still does what it does, and a draft once you change a step, a
  condition or a flow (moving shapes does not count). A draft is checked the
  way a deploy is, runs on the real engine inside the simulation's
  rolled-back transaction, and is never saved — no version, no gap in the
  numbering, nothing live changes. A never-deployed process can be simulated
  too. Simulating from the designer also now runs the version on screen
  rather than whichever one is live. Same permission as before (designer).
  - `POST /api/v1/simulations` and `/batch` accept the draft as `definition`
    (the body `POST /api/v1/definitions` takes) or as `bpmn_xml` (a `.bpmn`
    file), in place of `definition_key` and `version`. Both at once is a 400.
  - A batch case carrying `replay_instance_id` is now refused as the single
    endpoint refuses it. It was run against the live definition instead.

- **Simulation cases are saved with the process, and say what they expect.**
  A case built in the designer's Simulate mode can be saved with the process,
  so everybody who opens it gets the same cases, and **Expect this result**
  turns the run on screen into what the case must end with: how it ends,
  where, and the few values that matter. A run that differs says what
  differs in words ("It ended at CFO signs off, not Approved"), and **Run
  every case** marks each one passed or not against its own expectation. A
  process keeps at most 20 cases. Designers only, like simulation itself.
  - `GET` and `POST /api/v1/projects/{id}/simulation-cases/{process_key}`,
    `PUT` and `DELETE /api/v1/projects/{id}/simulation-cases/{process_key}/{case_id}`.

- **Replay a real instance on another version.** Open an instance in the
  designer, switch to Simulate and press **Replay the instance you opened**:
  the case is read off the instance — what it was started with, who did each
  step and how long they took, what they entered, what its services
  answered — and run on the diagram on screen or on whatever is live. The rail
  says where the run went somewhere the instance did not ("It reaches CFO
  signs off, which the instance never did"), and the case it read stays on
  screen to change and run again. Nothing about the instance is changed.
  Designers only, like simulation itself.
  - `POST /api/v1/simulations` runs `replay_instance_id`, which it used to
    refuse. With no `definition_key` it runs the instance's own process as it
    is live; the reply carries `replay`, with what was read and the steps
    only one of the two reached. Variables and answers sent beside it win
    over what was read.
  - A person's answer can carry `returns`, the values they entered, as a
    service's answer already could.
  - What people entered is not kept per task, so a replay reads it from what
    the instance holds now, for the fields each task's form declares, and says
    so. When a message arrived is not kept either, so a replay stops and asks
    at a message wait.

- **An administrator can keep an instance from being removed.** A hold is
  placed on one instance, with a reason, and the retention sweep then keeps
  the whole case it is part of: the instance that started the chain of calls
  and every instance started from it. The hold stands until an administrator
  releases it, also with a reason; both acts go on the instance's audit trail.
  Placing, releasing and listing are for administrators of the instance's
  organization; reading an instance's hold is for whoever may read the
  instance, and another organization's instance is a 404. A second hold on a
  held instance is a 400. A sweep that starts while a hold is being placed
  waits for it. Main database only, as the sweep is. REST only.
  - `GET /api/v1/instances/{id}/retention-hold` answers
    `{"held": false}` or `{"held": true, "hold": {...}}`.
  - `POST /api/v1/instances/{id}/retention-hold` with `{"reason": "..."}`
    places it.
  - `POST /api/v1/instances/{id}/retention-hold/release` with
    `{"reason": "..."}` releases it.
  - `GET /api/v1/projects/{id}/retention-holds` lists a project's holds,
    newest first, at most 1,000.

- **A process can keep its finished instances for a period of its own.** An
  administrator of the project's organization gives a process, by key and for
  every version of it, a number of days, with a reason. The retention sweep
  then removes that process's completed and cancelled instances once they are
  older than that, and every other process's by
  `METIS_RETENTION_FINISHED_INSTANCES_DAYS`. A period can be longer or shorter
  than the installation's, and works when the installation has none: then only
  the processes given one are swept. Sending `null` returns a process to the
  installation's setting. Every change is kept with who made it and why, since
  a project has no audit trail of its own. Holds, deviations, open incidents
  and running parents or children still keep an instance whatever its
  process's period. Main database only. REST only.
  - `PUT /api/v1/projects/{id}/retention-periods/{key}` with
    `{"days": 365, "reason": "..."}`, or `"days": null`, sets it. A body
    without `days` is a 400, so leaving it out never clears a period.
  - `GET /api/v1/projects/{id}/retention-periods` lists each process's current
    period, and `.../retention-periods/{key}/history` its changes, newest
    first. Both are for whoever may read the project.

- **An instance can carry your name for its case.** Send `business_key` with
  `POST /api/v1/process/start`, such as an order number or a claim reference.
  The instance shows it, and `GET /api/v1/instances` takes `business_key` to
  find a project's instances by it, matched exactly. It is optional and not
  unique. A sub-process started by a call activity carries its caller's key, so
  one search finds the whole case. A key longer than 255 characters, or one
  holding a control character, is a 400 and starts nothing. It is not
  encrypted, so it should not hold personal data. REST only for now: the gRPC
  and Connect messages, the Go SDK and the instance list's search box follow.

- **You can see which workers serve each external-task topic, and are told
  when a topic has none.** Every fetch-and-lock records its worker against the
  topic, at most once every ten seconds, with the version it says it is if it
  sends `worker_version` (64 characters at most, no control characters).
  `GET /api/v1/external-task-workers` lists the organization's topics: what
  waits on each, what is locked, and each worker with its version, when it
  last fetched, whether that was in the last two minutes, and how many tasks it
  holds. A topic with tasks on offer and no such worker is `unserved`;
  `metis_external_task_topics_unserved` counts those per database, and
  `MetisExternalTasksUnserved` fires when one stays so for ten minutes. A
  worker not seen for seven days is forgotten by the retention sweep. REST
  only for now: the gRPC and Connect fetch, and the Go SDK, do not send a
  version yet, though their fetches are recorded.

- **The HTTP admission limits can be set.** `METIS_HTTP_RATE_LIMIT` (calls a
  client address may make a minute, default `240`), `METIS_HTTP_MAX_IN_FLIGHT`
  (calls run at once, default `128`) and `METIS_HTTP_MAX_QUEUED` (calls that
  may wait, default `256`) were compiled in. The defaults are unchanged, and
  the values in force are logged at start-up. `cmd/metisload` drives up to
  1,000 clients against a server to size them ([A thousand concurrent
  clients](docs/performance.md#a-thousand-concurrent-clients)).

### Changed

- **The instance list's counts are reused for a second.** Every page of the
  list counted every instance in the project by state, which under load was
  most of what the database did for it. One count now serves every request
  for the same organization, environment, project and filter for a second,
  and requests that arrive while it is being taken wait for it instead of
  starting their own. The counts, and the page total read off them, can trail
  the page by up to that long; the page itself is read fresh.
  `METIS_INSTANCE_COUNT_CACHE_TTL` sets the window (`0` turns it off).

- **"Platform access" is now called Users.** The page and its entry in the
  navigation are renamed, and the page says what Users are for: running Metis
  by role (organizations, projects, People, process and decision models), never
  being given tasks. On the People page, a person without a password reads
  "No password yet" instead of "No sign-in yet", and an active person no
  longer claims they can sign in, because People have no sign-in yet.

- **`scripts/dev.sh` starts its PostgreSQL with Apple's `container`, and only
  with it.** It used to take whichever of docker, podman or `container` it
  found first. It now starts the container services when they are down
  (`container system start`), tells a stopped `metis-dev-pg` from a missing
  one instead of guessing from a failed start, and publishes the database on
  127.0.0.1 only. Without the CLI it says how to install it; `DATABASE_URL`
  and a PostgreSQL already listening on `DB_PORT` work as before. A
  `metis-dev-pg` left in Docker is not touched: stop it there and the next run
  creates a fresh one, which the setup wizard then configures.

- **The server holds one connection pool per database, not two.** GORM's pool,
  opened at boot to run the migrations, closes once they finish, for the main
  database and for each environment, instead of staying open beside the storm
  pool for the life of the process. `METIS_DB_MAX_OPEN_CONNS` no longer counts
  twice against `max_connections`. The `database` readiness check now pings the
  storm pool, and the `go_sql_*{db_name="gorm"}` metric series are gone.

- **The server starts without compressing the whole UI, and holds less of
  it.** Every asset was read, copied and gzipped at the best level when the
  server started: about 0.3 s of CPU and 170 MB allocated at each boot, and
  5 MB of heap held for the life of the process, mostly for fonts and pages
  a session never opens. An asset is now gzipped the first time a browser
  asks for it and kept, and the uncompressed bytes are streamed from the
  binary. Building the handler takes 4 ms and holds 0.5 MB; what browsers
  are sent is unchanged.

- **The live event stream encodes an event only for somebody who can
  receive it.** Every step of every instance raised an event that was encoded
  twice, even on a replica with no browser open for that organization and no
  bus to other replicas. Now an event nobody could receive costs about 0.1 µs
  instead of 11 µs, and one that is delivered is encoded once. An event that
  cannot be encoded is logged rather than dropped without a word.

- **A service task runs as soon as the step before it commits.** Each one
  waited for the job worker's next poll, two seconds at the default
  `METIS_JOB_POLL_INTERVAL`, so three service tasks in a row took six seconds
  to reach the person after them. The worker is now woken when work that is
  already due commits on its replica, and the same three take about 30 ms.
  Timers and retries that are due later still wait for the poll, and another
  replica's work is still picked up at its own poll.

### Fixed

- **Asking for somebody else's organization is a 403, not a 401.** A request
  for an organization the caller is not a member of, or one naming another
  organization in what it sends, answered 401, which says the token is no good:
  the UI signed out, and an integration would sign in again and repeat it. An
  account that belongs to no organization at all was a 500. All three are 403
  now, with the reason; 401 is kept for a token that proves nothing.

- **An organization is deleted only once it is empty.** Deleting an
  organization only hid it: its members went on signing in to it and its
  projects went on running, on one administrator's click. The delete is now
  refused with a 400 that names what is still there, while anybody but the
  caller is a member or any project is in it. Once it is empty it is deleted,
  and the caller stops being a member of it.

- **Whoever creates an organization administers it.** A new organization was
  created with nobody in it: its creator could not see it in their list,
  could not reach it, and was refused with "that organization is not yours"
  when they added its first member. Its creator is now an administrator of it,
  in the same transaction that creates it, and can reach it straight away.
  An organization created before this is left as it is: nobody is made a
  member of it on upgrade, so one that is still empty needs its first member
  added in the database, as before. An organization with no name is refused with a 400
  instead of a 500.

- **The REST organization calls report their failures.** Reading, creating,
  listing, renaming or deleting an organization answered 200 whatever happened:
  the error was sent as `"err":{}`. Asking for an organization that is not the
  caller's, or one that does not exist, looked like success to an integration.
  They now answer with the status the error calls for, as every other route
  does. The UI talks Connect, which already reported them.

- **A migration reports an instance it skipped once.** When two runs of one
  migration overlapped, and the second moved an instance in the moment after
  the first had skipped its step, the first counted the instance as changed
  and also passed it over as already moved by another run, "not decided or
  moved again". The instance itself was skipped once and moved once; only the
  report, and the outcome an approved request keeps of its run, named it
  twice. The skip stands, so the instance is counted as changed and is not
  passed over.

- **A step reached, a process started and a task created reach the browser
  and the webhooks.** An event about an instance the engine had in hand did
  not encode: a token it had just added points back at that instance, and the
  encoder followed the loop a thousand levels down before giving up. The
  event stream dropped those events without a word, so a new task appeared in
  an inbox only on the next refresh, and the deprecated installation-wide
  webhook (`WEBHOOK_ENDPOINTS`) was never sent them and logged an error for
  each. Following the loop was also most of what a request spent: a full
  journey through the API now sustains about 70% more per minute and
  allocates a fifth of what it did.

- **An outgoing webhook's delivery log and test result are readable.** A
  delivery's outcome was drawn as green or yellow text on its own tint, at
  3.81:1 and 2.69:1 in light mode, and a test's status as white on a filled
  green, at 3.45:1, all under the 4.5:1 AA asks. The outcome keeps the page's
  text colour beside a coloured dot, and the status is text beside an icon.

- **A simulation says which version it ran.** Every run reported version 0,
  whichever version it was of, because the version was read off the
  instance's own copy of its definition, which carries only the id.

- **A simulation run in the designer shows how it ended.** Every run was
  shown as stopped on an incident, with nothing under what happened, because
  the designer read the server's reply as the run instead of the run inside
  it. The API was right; only the designer misread it.

## [0.5.0] - 2026-10-14

A minor release that asks something of whoever upgrades, so read
**Upgrading** first. A group's roles start to grant what the group editor
says. Completing a task sets only what its form declares, and a manual task
that names nobody becomes an administrator's or an operator's. Handing a task
over is checked and needs a reason from anybody but its holder. A waive, and a
migration that loosens a control on running work, wait for a second
administrator. Migrations 31 to 36 run at the first boot; four of them stop
the upgrade on purpose rather than hold a busy table behind a long read.

The rest is reliability: one bad decision table, message or gRPC call can no
longer take the server down, the requests anybody could use to spend the
server's memory are bounded, a step repeated over a list refuses a missing or
oversized list, and the tables that only ever grew can be cut back.

### Upgrading

Read [`docs/upgrading.md`](docs/upgrading.md) first, and rehearse on a copy of
your own data with `scripts/upgrade-rehearsal.sh`. What needs a decision or an
action, in the order it bites:

- **Groups that list roles start granting them.** Find them before upgrading
  and remove any role that was never meant to apply ([A group's roles grant
  what they say](docs/upgrading.md#a-groups-roles-grant-what-they-say)).
- **Completing a task sets only the variables its form declares.** An
  integration that completes tasks with other variables is refused them. Give
  each such step's form the fields it sets;
  `METIS_ALLOW_UNDECLARED_TASK_VARIABLES=true` keeps the old rule for a
  migration window ([Completing a task sets only what its form
  declares](docs/upgrading.md#completing-a-task-sets-only-what-its-form-declares)).
- **A manual task that names nobody is an administrator's or an operator's.**
  Every manual step designed before this release names nobody, so give each one
  somebody under *Who does this*;
  `METIS_ALLOW_UNASSIGNED_TASK_CLAIMS=true` keeps the old rule for a migration
  window ([Tasks nobody was named
  for](docs/upgrading.md#tasks-nobody-was-named-for-are-the-administrators-and-operators)).
- **Handing a task over is checked and recorded.** An integration that assigns,
  delegates, releases or edits a task it does not hold must send a `reason`;
  a name that is not an account in the organization is refused; assigning a
  task to its holder is a 400. A webhook consumer that watched `TaskUpdated`
  for delegations must subscribe to `TaskDelegated` and `TaskResolved`
  ([Handing a task over](docs/upgrading.md#handing-a-task-over-is-checked-and-recorded)).
- **A waive, and a migration that loosens a control on running work, answer
  202 and wait for a second administrator.** A script that did either in one
  call must read `applied` and have a different administrator approve the
  request. An organization with one administrator appoints a second, or is
  named in `METIS_SOLE_ADMINISTRATOR_ORGANIZATIONS`. Finish a rolling upgrade
  or a canary before relying on the control, and reject every request that
  waits before rolling back ([A second administrator approves waivers and
  skips](docs/upgrading.md#a-second-administrator-approves-waivers-and-skips-migration-34)).
- **A step repeated over an empty list is skipped**, where it ran once with no
  item, and one over a missing or oversized list is refused ([A step repeated
  over a list](docs/upgrading.md#a-step-repeated-over-a-list)).
- **Four replies changed shape.** `GET /api/v1/instances/{id}/audit` returns the
  newest 1,000 entries and a `total`; `GET /api/v1/projects/{id}/ocel` refuses a
  project with more than 100,000 audit entries or instances; a migration's
  `passed_over` lists at most 200 beside `passed_over_in_all`; a retry whose
  first reply was over 2 MB is a 409 rather than a second run.
- **Retention is off unless you set it.** Nothing is removed by the upgrade.
  `METIS_RETENTION_FINISHED_INSTANCES_DAYS`,
  `METIS_RETENTION_VARIABLE_SNAPSHOTS_DAYS` and
  `METIS_RETENTION_COMPLETED_JOBS_DAYS` each start a sweep; the audit trail is
  never swept.

Migrations 31 to 36 run at the first boot. Take a backup first: a rollback
does not undo a migration.

- **31** gives a task the run of its step it was created for, and **stops the
  upgrade if `tasks` is held for more than two seconds**; it finishes on the
  next start ([Migration
  31](docs/upgrading.md#migration-31-a-task-records-which-run-of-its-step-it-is-for)).
- **32** gives a task the `owner` a delegation goes back to, **turns every task
  already `delegated` into a claim by its assignee**, and stops on the same
  two-second bound.
- **33** creates each instance's ledger of what was done to it, and stops if
  `projects` or `process_definitions` is held for more than two seconds
  ([Migration
  33](docs/upgrading.md#migration-33-an-instances-ledger-of-what-was-done-to-it)).
- **34** creates the requests that wait for a second administrator, and stops
  on the same bound.
- **35** and **36** add two indexes, built concurrently: one for the
  rate-limit sweep, one for a project's task list.

### Security

- **A group's roles now grant what they say.** The group editor said everyone
  in a group holds its roles, but nothing read them: giving a group a role
  granted nothing, and taking it away took nothing away. Now each member acts
  with the group's roles in the group's organization, and nowhere else: never
  in another organization, never for what every organization shares, and not
  once the member has left the organization. Adding or removing a member, or
  changing or deleting the group, applies on that member's next request.
  - **On upgrade, groups that already list roles start granting them.** Review
    each organization's groups before deploying if any were given roles that
    were never meant to apply.
  - A group is given only the roles the installation has, as an account is in
    an organization; anything else is refused with **400**.
  - A role held only through a group does not count toward keeping an
    organization's last administrator, so that guard refuses as before.

- **A waive, and a migration that loosens a rule on running work, no longer
  happen on one administrator's call.** One administrator could waive an
  approval on a running instance, or skip a control for every instance of a
  version, alone. Now the apply records a **request**, answers **202** and
  changes nothing, and the change is made when a **different** administrator
  of the same organization approves it. The one exception is off unless an
  operator switches it on for an organization by id
  (`METIS_SOLE_ADMINISTRATOR_ORGANIZATIONS`): where nobody else administers
  such an organization, the administrator who asked may approve, with a
  reason, and it is recorded as approved by nobody else.
  - **What waits.** A waive of a step of one instance
    (`POST /api/v1/instances/{id}/deviations`, `kind: waive`). And a migration
    (`POST /api/v1/definitions/versions/migrate`) that, over at least one
    instance that has not ended: skips a step; takes a step marked
    `compliance_relevant` from an instance that has not passed it (the apply
    is refused until the loss is acknowledged, and then waits); sends a
    step's work to a different step while some instance
    has not passed some step marked as a control; or moves instances onto a
    version that takes away part of a `separation_of_duties` rule on a step
    some instance has still to pass. The plan says so before the apply:
    `requires_second_approver`, and for a migration
    `second_approver_reasons`.
  - **What does not.** A cancel or a hold of one instance, a migration's
    `cancel` and `hold`, a migration that only moves work and does none of
    those four things, and any migration of a version nothing unfinished
    runs on. Each is one administrator's call and answers 200, as before.
  - **Who approves.** An administrator of the request's organization whose
    account is not the one that asked; the two are told apart by account id,
    so renaming an account does not make it another. The requester's own
    approval is a 403: *You asked for this. A different administrator has to
    approve it.* Any administrator may reject, with a reason; the requester
    rejecting their own request is a withdrawal.
  - **Only while whoever asked still administers the organization.** An
    approval asks whether the account that made the request is still there,
    still belongs to the organization and still holds the administrator role
    in it. If not, the request is recorded `stale` and the approval is a 400:
    *The administrator who asked for this, boss, no longer administers this
    organization, so nothing was applied. It has to be asked for afresh by
    somebody who does.* A second administrator does not carry out a request
    on behalf of somebody since removed. A rejection does not ask.
  - **An approval carries out what was asked, as things stand when it is
    given.** It carries a note and nothing else. A waive is made under the
    instance's lock, only if the instance is still running, still waits at
    the step and its plan is the one that was asked for; otherwise the
    request is recorded `stale` and refused (400). A migration is planned
    again at the approval and once more by the run, and runs only if it is
    still the migration that was asked for, over no unfinished instance the
    request did not list. Its decision applies to every listed instance
    waiting at the step when the migration runs, not only those waiting
    there when it was asked for.
  - **A request expires.** After 72 hours unless
    `METIS_DEVIATION_APPROVAL_TTL` says otherwise (1 to 720 hours). It then
    reads `expired`, cannot be approved, and the same thing can be asked for
    again.
  - **It is recorded.** A waive's request, approval, rejection, expiry and
    staleness are entries on the instance's trail (`deviation_requested`,
    `deviation_approved`, `deviation_rejected`, `deviation_expired`,
    `deviation_stale`) and its ledger row names who asked and who approved.
    The entries and ledger rows of a migration's approved run name the
    request and the approver.

  **What it protects against, and what it does not.** The second approver
  protects against a mistake, and against a decision nobody else looked at.
  **It does not protect against an administrator who creates, removes or
  displaces accounts**: an administrator who can manage accounts can create a
  second administrator account and approve as it. It checks that two accounts
  were used, not that two people used them. Each change to who holds which
  role is now written to the server's log with who made it — creating an
  account, changing its roles, changing its roles in one organization,
  deleting it, and, naming no actor, the first administrator set-up creates
  and a password set with `--reset-password` — and that log is the only
  record of such a change. Keep it.
  **Nor does anybody review the whole difference between two versions**: wider
  candidate groups, a lower completion condition, a changed gateway condition,
  the same step ids rearranged or a control bypassed, a redirect of a step a
  `separation_of_duties` rule names (in a process that marks no control), and
  an unmarked step that carries a rule removed outright are not detected, and
  such a migration still applies on one call. And one administrator can still, alone, cancel or hold an
  instance, or hand a task to somebody else with a reason. Both lists are in
  [A second administrator](docs/process-change-in-flight.md#a-second-administrator).

  **What you must do.** A script that waived, or migrated with a `skip`, in
  one call must read the 202 and have a second account approve the request
  (`POST /api/v1/deviation-requests/{id}/approve`). An organization with one
  administrator must appoint a second person, use a cancel or a hold, or be
  named in `METIS_SOLE_ADMINISTRATOR_ORGANIZATIONS` (next entry). Finish a
  rolling upgrade or a canary before relying on the control: a pod of the
  previous release still applies a waive and a skip on one call. Before
  rolling back, reject every request that still waits. See
  [A second administrator approves waivers and skips](docs/upgrading.md#a-second-administrator-approves-waivers-and-skips-migration-34).

- **An organization with one administrator can be named as one, and its
  administrator's own approval is then accepted and recorded as nobody
  else's.** By default nothing is relaxed: a sole administrator's request
  waits until a second administrator exists, or it is withdrawn or expires.
  `METIS_SOLE_ADMINISTRATOR_ORGANIZATIONS` takes organization ids,
  comma-separated, read once when the server starts. In a named organization
  the requester may approve their own request while no other account that is
  not deleted, belongs to the organization and holds the Administrator role
  exists, and must say why. The record says no second person approved: a
  `deviation_self_approved` trail entry for a waive, `self_approved: true`,
  `other_administrators: 0` and `organization_id` on the records, and
  `self_approved: true` on the request. The server warns at every start
  while any organization is named, and again when a named organization turns
  out to have a second administrator. **What this does not close:** in a
  named organization, an administrator who can change roles can take another
  administrator's role away, approve their own request and give the role
  back; the changes of roles are in the server's log and nowhere else. Name
  an organization only while it truly has one administrator. See
  [An organization with one administrator](docs/runbooks.md#an-organization-with-one-administrator).

- **A task could be handed to anybody, by an override nobody had to explain,
  and the trail named the wrong person.** Assigning or delegating a task took
  any name: one nobody has, one from another organization, somebody separation
  of duties bars from the step, somebody the step was never offered to. The
  audit entry named the person the task went to as the one who acted, a
  release named nobody, and an edit was recorded as *Event: TaskUpdated*.
  Now:
  - **The person it goes to is checked.** They must have an account in the
    task's organization — an unknown name and another organization's member
    are told the same thing, *there is nobody called "…" in this organization
    to hand the task to* — and must not have done a step the task's
    `separation_of_duties` names, which is refused for an administrator too.
    A task offered to people or teams goes only to one of them; an
    administrator may send it elsewhere with a reason, and the entry records
    that it went to somebody it was not offered to. If the step the task
    belongs to is no longer part of its process, so that the rule cannot be
    checked, the task cannot be handed to anyone until it is migrated.
    Assigning or delegating a task to the person who already holds it is
    refused (400, *… already holds this task*); it used to answer 200.
  - **Anyone but the task's holder says why.** `reason` is a new field on
    `POST /api/v1/tasks/{id}/assign`, `/delegate`, `/unclaim` and `/resolve`
    and on `PUT /api/v1/tasks/{id}`. It is optional for the person holding the
    task. From anyone else — an administrator, or an operator handing on a
    task nobody was named for — it is required (400, *say why you are …*),
    at most 1000 characters, and kept with the entry.
  - **The trail names who did it.** Each entry records the caller as `actor`,
    with `previous_holder`, `target` and `reason` beside it, and reads
    *boss reassigned task "Approve the refund" from alice to bob: alice is on
    leave*. An edit is a `task_edited` entry with each changed field's value
    before and after. The entry is written in the same transaction as the
    change: if it cannot be written, the task does not move.
  - **An edit changes only what it carries.** `PUT /api/v1/tasks/{id}` wrote
    name, priority and due date together, so a request carrying only
    `due_date` blanked the name and zeroed the priority. A field left out is
    now left as it is; `"due_date": null` (or `""`) removes the due date; a
    name is trimmed and a blank one is refused with a 400.
  - **The rule is decided on the task's locked row.** The service decides who
    may hand a task over after taking the row's lock, rather than the endpoint
    on an earlier read, so two hand-overs of one task at the same moment can
    no longer both be judged its holder's. A completion holds the row as
    well. It re-read the task without holding it, so a hand-over made in that
    moment was answered 200 and then undone: the task was completed by, and
    held again by, the person an administrator had just taken it from, or
    completed while it was with a delegate. Now one of the two is made and the
    other is told what the task has become.
  - **Separation of duties holds when two completions arrive together.** Two
    steps that `separation_of_duties` keeps apart, open at the same time on
    parallel branches, could both be completed by one person if the two
    completions were sent at once: each was checked before the other had
    committed. The rule is asked again once the completion holds the instance,
    so the second is refused with the 403 it would have had a moment later.
  - **Acting in somebody else's name is not acting as them.** The service
    took "the caller holds the task" from the name it was given. Every route
    passes the signed-in account's own name, so nothing reached it; a call
    made by one account naming another is now refused as a stranger is.
  - **A body the server cannot read is the caller's mistake.** A request body
    that is not JSON, or that carries a field of the wrong kind
    (`{"user_id": 5}`), is a 400 on assign, delegate, release, hand back and
    edit, in a sentence that does not repeat the decoder's error. On assign,
    delegate and edit it used to come back as a server error, and a release
    never read its body.
  - **Releasing a task that is not claimed is the caller's mistake too.** For
    its holder or an administrator, releasing a task nobody holds, one that is
    completed or withdrawn, or one that is with a delegate is a 400 saying
    which; it used to be a server error (500). Anybody else is refused with
    the 403 they always were.

  **Upgrading:** an integration that assigns, delegates, releases or edits
  tasks it does not hold — with an administrator's token, typically — is
  refused with a 400 until it sends a `reason`. One that assigns to names that
  are not accounts in the organization is refused those. One that assigns or
  delegates a task to the person already holding it — a retry, or a step that
  makes sure the assignee is somebody — gets a 400 where it got a 200, and can
  read *already holds this task* as done. One that releases a task that is not
  claimed gets a 400 where it got a 500. One that relied on
  `PUT` clearing a due date by leaving it out must send `"due_date": null`.
  An administrator who names nobody to hand a task to, on a task that does not
  exist or belongs to another organization, now gets a 404 rather than a 400.
  Releasing over Connect or gRPC carries no reason, so there only the holder
  can release; an administrator who does not hold the task uses the REST route.
  See [Handing a task
  over](docs/upgrading.md#handing-a-task-over-is-checked-and-recorded).
- **Completing a task could set any process variable.** A completion wrote
  every variable it carried into the process, so whoever completed a step
  could set business data beyond it: the approver of a refund could change the
  amount being refunded, or name somebody else as the approver. A completion
  now sets only the variables its task's form declares — the id of each of the
  form's fields, hidden ones included, and of the stored form a step's form key
  names. A task with no form completes only with no variables. Anything else is
  refused with a 400 that names it — *this task's form has no field named
  amount; a task can set only the variables its form declares* — and nothing
  changes: the task stays open and no variable is set. The inbox sends exactly
  the fields of the form it shows, so it is not affected, and neither are
  external tasks.

  **Upgrading:** an integration that completes tasks through the API with
  variables their forms do not have — any variable at all, on a task with no
  form — is refused them from the upgrade on. Give each such step's form the
  fields its completions set, and deploy; [Completing a task sets only what its
  form declares](docs/upgrading.md#completing-a-task-sets-only-what-its-form-declares)
  has how to find those steps, and a query for the tasks already waiting, which
  keep the form they were created with. Until then
  `METIS_ALLOW_UNDECLARED_TASK_VARIABLES=true` brings the old rule back for a
  migration window: a completion may set any variable, and the log names each
  step that sets one its form does not declare, once, with the variables. It
  is off by default, and the server warns at boot while it is on.
- **A manual task nobody was named for could be taken by anybody in its
  organization.** 0.4.0 made a user task with no assignee and no candidates
  the administrators' and operators' to take, and left manual tasks open,
  because the designer had no field to name anybody for one: any member
  could claim and confirm any manual step, and the inbox's board offered it
  to all of them. A manual step now names who does it the way a user step
  does — one person, or people and teams one of whom takes it, under *Who
  does this* — and one that names nobody is an administrator's or an
  operator's to claim, complete, delegate or assign. Anybody else gets the
  403 a user task gives, the board offers them neither Claim nor Done and
  says who can take it, and the designer warns about the step. A BPMN file
  carries a step's candidate users now (`camunda:candidateUsers`), on a
  manual task or a user task; import dropped them and export never wrote
  them.

  **Upgrading:** every manual step designed before this release names
  nobody — there was no way to name anybody — so after the upgrade its
  tasks stop being workable by the members who confirmed them: they are
  refused them and not offered them, and the work waits for an
  administrator or an operator, whose *Available to Claim* lists it. Give
  each manual step an assignee, candidate users or candidate groups in the
  designer, and deploy; *Tasks nobody was named for* in `docs/upgrading.md`
  has the query for the tasks already waiting. Until then
  `METIS_ALLOW_UNASSIGNED_TASK_CLAIMS=true` brings the old rule back for a
  migration window, for manual tasks as for user tasks: anybody signed in
  may claim and complete such a task. It is off by default, and the server
  warns at boot while it is on.
- **A secret named with a prefix was printed in logs and errors.** Errors and
  logs pass through a redactor that hides a credential by the name in front of
  it — `password=`, `"token":` — and it looked for the bare word between word
  boundaries. An underscore is part of a word, so `client_secret`, `id_token`,
  `db_password`, `aws_secret_access_key` and `clientSecret` were not names to
  it, and their values were printed in clear: in the log, and in the error text
  an incident or a response carries. A secret's name is now matched with
  whatever comes before it in the name, and `secret_key`, `access_key`,
  `private_key`, `signing_key` and `passphrase` are names too. A word that only
  begins like one — `token_type`, `tokenizer`, `password_policy` — is still
  left alone.

### Added

- **Finished instances can be removed after a set number of days.** Set
  `METIS_RETENTION_FINISHED_INSTANCES_DAYS` and every ten minutes the sweep
  removes completed and cancelled instances older than that, with their tasks,
  jobs, external tasks, service calls, incidents, event subscriptions,
  compensation records, variable snapshots and notifications. Off unless set.
  Kept whatever their age: the audit trail; any instance a deviation was
  recorded or asked for on; one with an open incident; a failed instance; a
  finished child of an instance still running, and a finished parent of one;
  and, for now, instances in an environment's own database.

- **Variable snapshots and finished jobs can be cut back, if you ask.** Both
  tables only ever grew. `METIS_RETENTION_VARIABLE_SNAPSHOTS_DAYS` removes
  snapshots captured more than that many days ago, and
  `METIS_RETENTION_COMPLETED_JOBS_DAYS` removes jobs that will never run
  again — completed, or failed with no unresolved incident naming them — that
  have been neither due nor changed for that long. **Both are off unless set**,
  so an upgrade removes nothing. They run in the existing retention sweep, on
  every database, 5,000 rows a statement. A pending or running job, a failed
  job an open incident names, and every incident are kept. The audit trail is
  never removed by the server at any setting, and finished instances and their
  tasks only under the setting in the entry above. See *What to watch* in
  `docs/postgresql.md`.
- **Four routes read and decide the requests that wait for a second
  administrator.** For administrators of the organization the request is for;
  another organization's request is a 404 in the words one that does not
  exist gets. REST only.
  - `GET /api/v1/deviation-requests` lists a page, newest first:
    `{"requests": [...], "total": n}`. `status` picks one status and is
    `pending_approval` when left out; no call lists every status. A request is
    listed as it reads now, so one past its deadline is under `expired` before
    anything has recorded that. A listed request leaves out what was asked,
    the plan and the instances.
  - `GET /api/v1/deviation-requests/{id}` reads one, whole: who asked, why it
    needs somebody else (`because`), what an approval would carry out
    (`command`), the plan as the requester was shown it (`plan`), the
    instances a migration's request covers (`instances`, the first 200 of
    `instances_in_all`), its deadline and what became of it (`outcome`).
  - `POST /api/v1/deviation-requests/{id}/approve` approves it and carries
    it out in that call: a waive is made; a migration is run, for as long as
    the run takes. The body is `{"reason": "…"}` or nothing, at most 16 KiB;
    any other field is a 400.
  - `POST /api/v1/deviation-requests/{id}/reject` ends it, with a required
    reason. Sent by whoever asked, it is a withdrawal.

  A request reads `pending_approval`, `approved` (a migration whose run is
  going), `applied`, `interrupted` (a migration whose approved run stopped
  part-way, was refused before it began or never reported), `rejected`,
  `expired` or `stale`. An approved migration whose run stops part-way is
  answered **500**, never 200; what the run had done stands, the request
  says how far it got, and what remains is asked for again. Statuses,
  bodies and shapes are in
  [Integrating with Metis](docs/integration.md#requests-for-a-second-administrator);
  what an approver does is in
  [the runbooks](docs/runbooks.md#approving-a-request-for-a-second-administrator).

  What it does not do, true as this ships:
  - There is no approval screen, and nobody is notified that a request
    waits. The requester passes the request's id on.
  - The plan an approver reads is the one the requester was shown. It is not
    made again until the approval is given.
  - A waiting request whose instance has moved on still reads
    `pending_approval` until somebody tries to approve it, or it expires.
  - A migration's request that is rejected, expires or goes stale leaves no
    entry on any instance's trail. The request is the record.
  - An approved redirect leaves no ledger row. Its `instance_migrated` entry
    names the approval and each step moved from and to.
  - A request whose ledger row can no longer be read cannot be closed by the
    server; the runbook has the repair.
  - Connect and gRPC have none of these calls.

- **Two settings.** `METIS_DEVIATION_APPROVAL_TTL`: how long a request
  waits, a Go duration, `72h` unless set, held between `1h` and `720h`; a
  value that cannot be used is a warning at start-up that says what is used
  instead. `METIS_SOLE_ADMINISTRATOR_ORGANIZATIONS`: Security, above.

- **Migration 34** creates `deviation_requests`, gives the ledger a
  `live_visit_key` and a reference to its request, and moves the rule of one
  live row per visit onto the new key, so a waive that was rejected can be
  asked for again. It waits two seconds for a lock and then stops, to be
  started again. See
  [A second administrator approves waivers and skips](docs/upgrading.md#a-second-administrator-approves-waivers-and-skips-migration-34).

- **The migration dialog says when an apply was sent for approval, and which
  instances an apply passed over.** A plan that needs an approval says so
  before the press, under *This has to be approved before anything moves*,
  with the rule — the administrator who asked cannot approve it, unless the
  organization has been set up as having one administrator and nobody else
  administers it — and its reasons, and the button reads *Send for
  approval*. Afterwards the dialog
  stays open under *Sent for approval*, with who asked, the rule, the
  deadline (which names its time zone), that it is approved or rejected
  through the API, the request's reference, and why; its button reads
  *Close*. Closing it over a waiting request raises a toast that says the
  same and stays until dismissed, naming the two versions the request was
  for; so does an answer that arrives after the form was edited. Without
  this change the dialog read a request that had been sent as *Nothing was
  moved*. An apply that passed instances over lists them under *Instances
  that were not moved* — or *This run moved no instance* — each with its
  cause, in English and in Indonesian; it used to show none of them. An
  answer that cannot be read is said as *The server's answer could not be
  read*, never as nothing moved. *Cancel* and *Move N instances* are in both
  languages. Approving, rejecting and listing requests are not in the
  dialog.

- **A reply says why each instance was passed over as a code.** Each entry
  of `passed_over`, on the migrate route and on the approval of a migration,
  carries `cause` (one of `not_planned_for`, `left_the_step`,
  `already_moved`, `no_longer_running`, `waiting_to_be_decided`,
  `nowhere_to_land`, `left_where_nothing_decides`, `counters_would_merge`),
  `steps` (the steps it is about, `{node_id, name}`, the first ten) and
  `steps_in_all`, beside the `reason` sentence it always had.

- **The server's log names who changed who administers.** *An account was
  created.*, *An account's roles were changed.*, *An account's roles in an
  organization were changed.* and *An account was deleted.*, at info level,
  each with `actor`, `actor_id`, `target`, `target_id`, the organization the
  request was for, and the roles before and after; the lines of an account
  created and deleted also say where it belongs (`member_of`). The first
  administrator that set-up creates is logged as an account created, and
  `--reset-password` as *An account's password was set from the server's
  command line.*: each names no actor and says what made it
  (`made_through`). A change that changes nothing writes no line. Nothing
  else records these changes.

- **An administrator can waive a step of one instance, cancel the instance or
  hold it, where it stands.** Dealing with one running instance outside what
  its process says took a second version of the process and a migration with
  a `skip`, a `cancel` or a `hold`. `POST /api/v1/instances/{id}/deviations`
  does each to one instance on the version it runs. The body is one JSON
  object: `kind` (`waive`, `cancel` or `hold`), `node_id` (the step; a cancel
  may leave it out), `reason` (required, at most 2,000 characters, kept with
  the record) and, for a waive, `outputs`. It is for administrators of the
  organization the request is for, a preview included: anybody else signed in
  gets a 403, and an instance of another organization is a 404 in the words
  an id that does not exist gets. REST only: Connect and gRPC have no such
  call. **A cancel and a hold are made by the apply. A waive is asked for by
  it and made when a second administrator approves** (Security, above): what
  is said of a waive below is what happens once it is approved.
  - **A request is a preview unless it says `"dry_run": false`.** A preview
    writes nothing and holds no row. The reply is the plan: the open tasks
    where the act is made (`open_work`; a waive and a cancel take them, a
    hold takes none), every reason it cannot be made
    (`refusals`), what to know first (`warnings`), and a `visit_key`. Only
    the JSON boolean `false`, in a top-level `dry_run`, applies. A request
    that leaves it out, or says `true` or `null`, is a preview; one that says
    it any other way (`"false"`, `0`, `"DRY_RUN": false`, the field twice) is
    a 400 and changes nothing. So is one that gives a name twice inside
    `outputs`. An apply sends the plan's `visit_key` back and
    is made only while the work is what the preview showed. A task opened,
    completed or withdrawn where the act would be made, or a token arrived or
    gone, and it is refused: *this instance has moved since you previewed it;
    preview again*. A plan that refuses is a 200 to a preview and a 400 to an
    apply, in the same sentences.
  - **A retried apply acts once.** The same request sent again (the same
    kind, step, reason, values and `visit_key`) is answered `replayed: true`
    with the record the first one wrote, whatever the instance has become
    since. A different request naming a visit that has had its act is refused
    with who made it: *this step was already waived by boss*.
  - **A waive ends a step somebody was to do, without anybody doing it.** The
    step is a user task or a manual task with a task open on it, that the
    instance waits at, with one way out (or none, inside an ad-hoc
    sub-process). Its open tasks are withdrawn (`canceled`, never
    `completed`), each holder is told theirs was withdrawn, and the instance
    moves on once. An approval several people give is ended whole: every open
    run is withdrawn and no further run starts. A step that does not repeat
    and that the instance reached more than once at the same moment is
    refused. The trail's entry is a `node_skipped` with `outcome: "waived"`
    and reads *“Operations approve” was waived — nobody performed it — by
    boss. Reason: ….*; the ledger row is a `waive` with `origin: "in_place"`.
  - **What a waived step counts as has to be said.** `outputs` gives values
    for fields the step's form declares, set as though somebody had filled
    them in: at most 50, at most 64 KiB as JSON, none of them `null`. Only a
    field the form of every open task of the step declares can be set, and
    `METIS_ALLOW_UNDECLARED_TASK_VARIABLES` does not widen that. Every place
    in the process that decides from one of the form's fields must be given
    its value: a gateway's conditions, a condition a step waits for, a
    completion condition, a decision table a business rule task or a task's
    assignment consults, the list a repeating step repeats over. That holds
    wherever in the process the place is, not only after the step, and
    whether or not a gateway has a default flow. A value the instance already
    holds from an earlier visit does not count. The plan lists those places
    in `decision_points`, and `missing` is the complete list of what has
    still to be supplied whenever the waive can be made (a waive that needs
    more than 50 values, or a name over 255 characters, is refused for that). Three things are not read, and are warned of
    instead of refused: a process a later step calls, a condition that could
    not be read, and, for an instance another process started, that process.
    Where the caller decides on a value this step would have set and the
    waive gives none, it decides on the value it already holds, or the waive
    is undone if it holds none. The instance's own list of completed steps
    includes a waived step, as after a migration's skip: to tell waived from
    performed, read the task (`canceled`), the trail or the ledger. A waive
    of a step marked `compliance_relevant` warns that it is a control, and
    its ledger row and trail entry carry `control: true`.
  - **A cancel ends the whole instance, whichever step it names.** Every open
    task is withdrawn and its holder told, work parked for outside workers is
    withdrawn, what the instance was waiting for is dropped, its open
    incidents are closed, and its status is `cancelled`. The plan lists every
    open task of the instance, not only the step's. A cancel that names no
    step closes an instance that is `active` and waits at no step, which
    nothing could close before; a task left open on such an instance, with
    no token under it, is withdrawn with it. A cancel may also name a step
    the instance holds a token on that its version no longer has, which an
    earlier release's migration could leave; the step is shown by its id.
    A called instance can be
    cancelled alone: its caller is not resumed, and the plan warns of a
    caller that is still waiting for it. Refused: an instance while a process
    it called has not ended, and a suspended instance. So a process and what
    it called are ended by cancelling the called instance first.
  - **A hold raises one incident at the step and changes nothing else.** The
    step's work can still be done. A step that already has an open incident
    keeps that one, and the hold is recorded all the same. The hold ends when
    an operator resolves the incident, which nothing records but the incident
    itself; after that the step can be held again.
  - **Each act is recorded in the transaction that makes it**: a ledger row
    (`waive`, `cancel` or `hold`, `origin: "in_place"`) and a trail entry
    (`node_skipped`, `instance_cancelled` or `instance_held`) that name each
    other. If either cannot be written, nothing is changed.

  What it does not do, true as this ships:
  - A call to another system already on its way when its instance is
    cancelled cannot be recalled. Its result is not written.
  - A pending timer of a cancelled instance is left and does nothing when it
    comes due. A queued call is left too, and is settled without calling when
    its turn comes.
  - No event says an instance was cancelled or held. The event stream and
    webhooks carry `TaskCanceled` for each task withdrawn, and nothing else.
  - A hold shows in the incident inbox under its step's name and the word
    *failed* (*Operations approve failed*), with a *Try again* button, which
    is how every incident is worded. On a step that calls a system or parks
    work for a worker, the incident a hold uses may be the engine's own
    failure, and *Try again* on that one retries the call.
  - A hold's incident stays open when the instance goes on to finish.
  - The lists in a plan are the first of what there is: at most 100 decision
    points, 200 open tasks, 200 called instances, 50 missing names, ten
    names at a point. The
    counts beside them (`…_in_all`) are of everything. The ledger row of a
    cancel or a waive names the 200 tasks with the lowest ids and counts them
    all.
  - A 400 carries a sentence and no machine-readable code.
  - An apply waits for the instance's lock, and for the rows of the tasks it
    withdraws, with no deadline on the server.
  - A cancel and a hold are one administrator's decision and stay so. A
    waive waits for a second administrator (Security, above). There is no
    screen: the command is made, and a request approved, through the API.

  The command and its rules are in [Changing a process that is already
  running](docs/process-change-in-flight.md#in-place-waive-cancel-and-hold),
  the request and reply in
  [Integrating with Metis](docs/integration.md#waiving-cancelling-or-holding-one-instance),
  and what an operator does in
  [the runbooks](docs/runbooks.md#waiving-cancelling-or-holding-one-instance).
  No schema migration.

- **An instance keeps a ledger of what was done to it outside its process.**
  A step waived by a migration, an instance a migration cancelled or held, a
  task handed on by somebody who did not hold it, a step started inside an
  ad-hoc sub-process: each left a line in the audit trail at most, and that
  cannot be asked for by instance, by kind of act or by person. Each now also
  writes a row in a new table, `instance_deviations` (migration 33): who did
  it, to which step or task, why, what changed before and after, and the
  audit entry that tells the same act. What writes a row today:
  - **A hand-over or an edit by somebody who is not the task's holder.**
    Assign, delegate, hand back, release and edit write `reassign`,
    `delegate`, `resolve`, `release` and `task_edit`: exactly when a reason is
    required. So does an administrator who holds a task and sends it to
    somebody it was not offered to. A holder passing on their own task writes
    none.
  - **A migration's decisions.** A `skip`, a `cancel` or a `hold` of a step
    writes `waive`, `cancel` or `hold`, carrying the migration's `run_id`, so a
    step waived on thirty instances reads as one act with thirty rows. Each
    control step an acknowledged migration takes from an instance that had not
    yet performed it writes a `control_waived` row on that instance, with no
    reason: the person who acknowledged it signed for every instance at once.
  - **A step started inside an ad-hoc sub-process** writes `adhoc_activation`.
    The reason is optional there; starting a step is what such a sub-process
    is for.
  - **The row is written in the same transaction as the change.** If it cannot
    be written the change is not made, and a change that is rolled back takes
    its row with it.

  What writes no row, by decision — the ledger is for what somebody did to an
  instance that its process did not decide:
  - **Resolving an incident**, the one a migration's `hold` raised included.
    It retries the failed work behind an incident when there is any, and
    decides nothing about the process. It leaves no trail entry and names
    nobody either: the incident's own `status` and `resolved_at` are all that
    say it happened. So **a `hold` row says the hold was placed, not that it
    is still open**. The row of an act is not rewritten once written, and its
    `after.incident.status` reads `open` for ever; to see whether the hold is
    still open, read the instance's incidents
    (`GET /api/v1/incidents/{instanceId}`) and find the one whose `id` is the
    row's `after.incident.id`. The hold of one instance in place, above, is
    released the same way, and releasing it is not a recorded act either.
  - **Sending a message or broadcasting a signal.** It is the event the
    process was modelled to wait for. The trail shows the instance moving on
    and not who sent it; governing that channel is its own piece of work.
  - **An operator or administrator claiming a task nobody was named for.**
    That is the modelled fallback for such a task, and the trail's claim entry
    names who took it.
  - **The engine withdrawing tasks**: approvals a met completion condition no
    longer needs, a task a boundary event interrupts, work parked for outside
    workers when an ad-hoc sub-process finishes. The process decided those,
    and the trail says each was withdrawn.
  - A holder's own hand-over or edit, and a migration that only moves work, as
    above.

  `GET /api/v1/instances/{id}/deviations` returns them, oldest first, as
  `{"deviations": [...]}`, to anyone signed in to the instance's organization,
  which is who may read its audit trail. An instance of another organization
  is a 404, so the route does not say whether it exists (the audit route
  answers 200 with an empty list there); a malformed id is a 400. The reply
  names people by username and carries no account ids. The server acting with
  nobody signed in is written as `System`, which an account may also be
  called, so each row says which it was: `actor_is_server` is `true` exactly
  when the row names no account. `before`, `after` and `details` are always
  objects, `{}` when a row has nothing to put in one. Only `before` and
  `after` are stored encrypted, as process variables are, and are shown to
  those readers; `reason`, `actor`, `node_name` and `details` are stored in
  plain text — the reason as the audit trail's sentence already keeps it — and
  `details` is not for business values. Every row is `applied`, with one
  exception: the row of a waive that waits for a second administrator reads
  `pending_approval`, and is rewritten once, when its request is decided, to
  `applied`, `rejected`, `expired` or `stale`. A client that counts each row
  as something done must read `status`.

  The audit entries of a hand-over that wrote a row (a holder's own writes none),
  of a migration's skip, cancel or hold, and of an activation name their row in
  `deviation_id`. A new `step_activated`
  entry says who started a step inside an ad-hoc sub-process, and why when
  they said, and the timeline tells it in English and in Indonesian. A
  migration's own `instance_migrated` entry does not name the control-loss
  rows; they name it.

  Waiving, cancelling or holding one instance in place, without a second
  version of its process, writes its rows here too: the entry above.

  **Upgrading:** migration 33 creates the table and its indexes. Nothing is
  backfilled, so what happened before stays in the audit trail where it was.
  It waits at most two seconds for `projects` and `process_definitions` and
  then stops, to be started again, rather than hold every writer of either
  behind a long query. See [Migration 33: an instance's ledger of what was
  done to it](docs/upgrading.md#migration-33-an-instances-ledger-of-what-was-done-to-it).
  What it costs, counted from the code and not measured: a hand-over or edit
  by somebody who does not hold the task, each migration decision and each
  ad-hoc activation do one read, that the instance is in the project, and one
  insert, inside the transaction already open, after a check of the project
  that is cached for the request; each accepted control loss is one more read
  and one more insert, and an activation also writes a `step_activated` entry,
  which it had none of before. See [Watching
  instances](docs/integration.md#watching-instances).

- **A delegated task goes back to whoever delegated it.** Delegating was a
  reassignment under another name: the delegate could complete an approval
  that was never theirs to give, and the person it had been given to could not
  get it back. `POST /api/v1/tasks/{id}/delegate` now keeps the holder as the
  task's `owner` and marks it `delegation_state: "pending"`. While it is
  pending nobody completes it — the delegate is told *hand it back to … first*
  (403) — and it is not released, assigned or delegated on (400).
  `POST /api/v1/tasks/{id}/resolve` hands it back (the delegate, or an
  administrator with a reason), after which it is the owner's claim again and
  they complete it. A task nobody holds cannot be delegated: claim or assign
  it first. `GET /api/v1/tasks/delegated` lists what the caller delegated that
  has not come back. The delegate is told when the task arrives and the owner
  when it returns or is withdrawn. A delegation is now the event `TaskDelegated`
  on the event stream and to webhooks, where it used to be a `TaskUpdated`;
  `TaskResolved`, for a hand-back, is new. An assignment's `TaskClaimed` now
  carries the person the task went to as `assignee`, beside
  `variables.assignee`, and an edit that changes nothing raises no
  `TaskUpdated`. `owner` and `delegation_state` are
  sent, over REST and over Connect and gRPC, only when they mean something, so
  a client reading `delegation_state: "pending"` can rely on the task being
  with a delegate; `resolved` is kept. In the inbox a task delegated to you says who delegated it
  and offers **Hand back** in place of Complete, in the table and on the
  board, where a delegated task is with the claimed ones; *Delegated by you* shows what
  is with a delegate, and Reassign, Edit, Release and Hand back are offered
  only to those the server lets use them, with a reason asked for when the
  signed-in user does not hold the task. The reason is optional for an
  administrator who holds the task, and needed when handing it to somebody it
  was not offered to. The timeline tells each hand-over in
  the reader's language, with the reason shown in full. There is no Delegate
  button yet — delegation is made through the API — and hand-over is REST
  only: Connect and gRPC carry the task's `owner` and `delegation_state` and
  nothing else.

  **Upgrading:** migration 32 adds `tasks.owner` and `tasks.delegation_state`,
  builds an index on `owner`, and turns every task already `delegated` — which
  has no owner to go back to — into a claim by its assignee, so nothing waits
  for a hand-back nobody can make. It waits at most two seconds for `tasks`,
  or for a delegated row another transaction holds, and then stops, to be
  started again, rather than hold every inbox behind a long query. A webhook
  consumer that keyed on `TaskUpdated` to see delegations must subscribe to
  `TaskDelegated` (and to `TaskResolved`, which is new). See [Handing a task
  over](docs/upgrading.md#handing-a-task-over-is-checked-and-recorded).
- **A worker can extend its lock on an external task.** Work that outlasted
  the lock it was fetched with was offered to the next worker to ask while the
  first was still doing it, and the step ran twice; the only way round it was
  a lock as long as the slowest run, which kept a dead worker's task out of
  reach for as long. `POST /api/v1/external-tasks/{id}/extend-lock` with the
  `worker_id` and a `lock_duration_ms` — named as fetch-and-lock names them —
  moves the lock to that long from now and answers when it now runs out;
  `ExtendExternalTaskLock` does the same over Connect and gRPC. Only the worker
  holding the lock, and only before it runs out: anything else is refused with
  400 and told to fetch the task again, and the check is part of the write, so
  an extension arriving after another worker has fetched the task can never
  take it back. At most a day, the same ceiling as a RabbitMQ bridge's
  `lock_seconds`. A worker consuming from a bridge's queue extends with the
  task's `id` and the `worker_id` its message carries, `messaging-bridge`,
  and must do so before the message's `lock_expiration`. See *Extending a
  lock* in `docs/integration.md`. The Go SDK does not call it yet.

### Changed

- **A step repeated over an empty list is skipped.** A step run once per item
  of a list that is empty used to run once anyway, with no item: a service
  call with nothing to send, an approval task nobody was listed for. Now the
  process moves straight past the step, as Camunda does. A step repeated a
  fixed number of times is unchanged. **On upgrade,** a process that relied on
  that one run (an approval left for somebody to pick up when nobody was
  listed) no longer gets it; give the step a list that is never empty, or route
  around it with a gateway.

- **`GET /api/v1/instances/{id}/audit` returns the newest 1,000 entries and
  how many there are.** It read and returned an instance's whole trail, so an
  instance that had looped for months answered with every entry it had ever
  written. The response now holds at most 1,000 entries, the newest, still
  oldest first, and a new `total`; `?limit=` and `?offset=` (counted back
  from the newest) reach the rest. The timeline says when it is showing only
  the latest events. `GET /api/v1/instances/{id}/path` is now counted by the
  database rather than from the whole trail, with the same answer.
- **`GET /api/v1/projects/{id}/ocel` refuses a project larger than one export
  can hold.** The export is built in memory, and it read the project's whole
  audit trail and every instance first, so one request for a long-running
  project's log could take the replica's memory with it. A project with more
  than 100,000 audit entries or 100,000 instances is now refused with a 400
  that names the limit, before the trail is read in full.
- **An apply of a waive answers 202 and makes nothing.**
  `POST /api/v1/instances/{id}/deviations` with `kind: waive` and
  `"dry_run": false` answers 202 with `applied: false`, the ledger row at
  `pending_approval` and `pending_approval {request_id, status, requested_by,
  expires_at, because}`. The same apply sent again by whoever asked is that
  202 again, with `replayed: true`; once approved it is a 200 with
  `applied: true, replayed: true`. Anybody else asking for the same waive is
  refused (400) with the request that waits. A waive's plan says
  `requires_second_approver: true`, and so does the plan beside a replay of
  one that was applied. A gateway with no way out for the values
  given, and the wait for the rows of the tasks withdrawn, are now met by
  the approval, not the apply. **Do:** read `applied`, not the status class.
- **A preview of a waive says when a request already waits for the same
  step.** To whoever made that request, previewing the same waive, the plan
  carries a warning — *A request to waive “…” is already waiting for approval
  (request …, asked by …, until …). Applying this again answers with that
  request and makes no second one.* — and still applies. To anybody else, and
  for anything else asked of that visit, the plan carries a refusal in the
  words the apply would give — *…; approve or reject that one.* — and
  `applicable: false`.
- **A waive's apply needs an account.** An administrator's token that names
  no account id is refused (403): *asking for and giving a second
  administrator's approval needs an account, and this request carries none*.
  The requester and the approver are told apart by account id, so a caller
  with none cannot be shown to be somebody else. A preview, a cancel and a
  hold do not ask. Against the in-place waive as it was first built this is
  a change — its apply accepted such a token — but that command is itself in
  this release, so nothing that shipped behaves differently.
- **`GET /api/v1/roles` lists four more actions under Administrator**, in
  the instances area: `ApproveDeviationRequest`, `GetDeviationRequest`,
  `ListDeviationRequests` and `RejectDeviationRequest`. In the built-in
  legend they read *Approve / Read / List / Reject a request(s) waiting for a
  second administrator* — what is approved, not whose it is — in English
  and in Indonesian. A client that renders every action the route lists
  shows four new rows.
- **An apply of a migration may answer 202.**
  `POST /api/v1/definitions/versions/migrate` with `"dry_run": false` answers
  202, with `applied: false` and `pending_approval`, for a plan that needs a
  second administrator, and moves nothing. Its plan always carries
  `requires_second_approver`, and `second_approver_reasons` when it is true:
  at most ten sentences and one counting the rest. Applying such a migration
  in process (`ApplyInstanceMigration`, and `MigrateInstances`, which wraps
  it) is refused as forbidden unless the call names an approved request,
  which is read from the database and never taken on the caller's word.
- **Migrations that applied on one call and now wait for a second
  administrator.** Besides a skip and an acknowledged control loss:
  - any mapping that sends a step to a different step, while some instance
    of the version that has not ended has not passed some step marked
    `compliance_relevant`. It asks whether or not the control is still ahead
    of where the instance lands;
  - a mapping onto a new id counts as such a redirect unless the step is
    renamed in place: its old id is gone from the new version, and the same
    steps lead to it and follow it. A renamed boundary event, event
    sub-process or step with no sequence flow always counts as redirected.
    **Do:** to rename a step without anybody being asked, give it a new id
    and change nothing else about where it stands;
  - a version that removes or shortens a step's `separation_of_duties` rule,
    or keeps the rule naming a step the old version has and the new one
    does not, while some instance has still to pass that step;
  - any of these over a version whose only instances are suspended.
- **A control mapped onto a different step is a hold, where it applied on
  one call.** A step marked `compliance_relevant` that a mapping sends to
  another step counted as carried across whenever the step it landed on was
  marked too. It is now listed in `compliance_holds` and refuses the plan
  until its id is in `acknowledge`; acknowledged, it waits for a second
  administrator, and the run writes a `control_waived` row for each instance
  that had not passed it. The same for a control mapped onto a new id that
  does not stand where the old step stood.
- **Finished work follows fewer mappings.** A finished task and the
  instance's list of completed steps take a step's new id only under a
  rename. A mapping of a step the new version still has under its old id is
  no longer one, and neither is a rename onto a step marked
  `compliance_relevant` that does not stand where the old step stood. Under
  either, finished work keeps the old id and the plan warns as for any
  redirect. The cost: a control really renamed while its neighbours changed
  is not carried for the instances that passed it, and a later migration
  that drops it holds for them too.
- **`passed_over` lists at most 200 instances, beside `passed_over_in_all`.**
  The migrate reply listed every instance a run passed over. It now lists
  the first 200 and always carries `passed_over_in_all`, the count of all of
  them, `0` when there were none and for a dry run. A client that counted
  the list must read the count.
- **A request's `reason`, for a migration,** is the reasons its decisions
  gave, then `acknowledged the loss of …`, then `redirected “a” to “b”, …`,
  each part listing ten and counting the rest. One that types, acknowledges
  and redirects nothing says what its plan said.
- **The ledger can hold a row for an act that was not made**, and one row
  that is rewritten: above, under *An instance keeps a ledger*.
- **The retention pass has more to say in the log.** Info: *Recorded the
  expiry of requests waiting for a second administrator that nobody decided
  in time*. Warnings: *Recorded that approved requests for a second
  administrator were interrupted: …*; *Could not record everything the clock
  has decided about requests for a second administrator; …*; *A pass over
  the requests … left some as they were; the next pass meets them again*,
  which counts apart the requests it could not close (`not_closed`) and
  those it left because another transaction held a row (`held`), and ends
  once it has waited out thirty of the second kind;
  and *Gave ledger rows written without it the key that holds their visit;
  a pod of an earlier release is, or was, writing to this database*. The
  last means two releases are sharing the database.

- **An instance is no longer migrated when its trail entry cannot be
  written.** This changes behaviour that shipped. The `instance_migrated`
  entry was written after an instance's rewrite had committed, and an entry
  that could not be written was logged and the instance left on the new
  version with nothing on its trail to say how. It is now the last write of
  the rewrite's own transaction, for every migrated instance, approved or
  not. While the trail cannot be written, a migration stops at the first
  instance it would move, names it and says how many had been dealt with,
  and that instance and the ones behind it stay on the version they were
  running; running the same migration again carries on. For a redirect, or
  a loosened `separation_of_duties` rule, that a second administrator
  approved — neither writes a ledger row — that entry is the only record on
  the instance of what was approved, so a lost one was a gap in the
  control's evidence.

- **A `control_waived` row says when a control was renamed rather than
  dropped.** A control mapped onto a step that is not the same step in place
  is a hold, and an instance waiting at it is moved onto the step the mapping
  names. Where the mapping is a rename by ids — the new id is new in the new
  version, nothing else is mapped onto it, the old id is gone — and the step
  under the new id is itself a control, the ledger row carries
  `details.mapped_to`, and the `instance_migrated` entry says the control
  *was not carried across as the same step: it was moved from there onto …*
  and carries `controls_mapped_to`. That step may be the same control renamed
  or another; the record does not say which. In every other shape — the old
  id still a step, the new one already a step, two controls onto one, a step
  that is no control, a control dropped — the row and the sentence are as
  they were: the instance *never will* pass it.

- **A mapping does not hide a loosened `separation_of_duties` rule.** Within
  this release's own work, not a change to anything that shipped: the check
  for a loosened rule is new in this release, and as first built a
  step that carries a rule was compared only with the step the mapping lands
  on. Where the new version keeps a step under the same id with no rule, and
  the mapping sends the step onto another that has the rule, an instance that
  had not reached the step yet came to the one under the old id, and whoever
  had performed the named step could then perform it; the migration applied
  on one call. The rule is now compared on every step such an instance can
  come to perform in its place, and the migration waits for a second
  administrator, as it does without the mapping.

- **A migration's skip, cancel and hold are no longer made when they cannot be
  recorded.** The trail entry for each was written and, if that failed, only
  logged: the step was waived, or the instance cancelled, with nothing to say
  who had done it. A cancel wrote its entry after its transaction had
  committed, and a hold ran in no transaction at all. Now the ledger row and
  the entry are written in the change's own transaction, and if either fails
  the change is not made. The migration stops there and the error names the
  instance and says how many had been dealt with, as it does for any other
  failure; running the same migration again carries on. Beside that:
  - A hold now takes the instance's lock, as a cancel does, so it waits behind
    a completion that is running and does nothing to an instance that finished
    meanwhile.
  - A cancel no longer writes `instance_cancelled` for an instance found, once
    locked, to be no longer running. It used to write the entry for an instance
    it had not cancelled.
  - A `skip`, `cancel` or `hold` with a reason of more than 2,000 characters is
    refused in the plan, and so by a dry run, where it was accepted. The ledger
    keeps that much, and a refusal at apply would have come after the
    instances ahead of it had been moved.
- **`POST /api/v1/processes/adhoc/activate` accepts a `reason`.** Optional, at
  most 2,000 characters (400 beyond that, before anything is read or started),
  and kept in the ledger and on the timeline. An activation now records who
  started the step, in the transaction that starts it and before the step
  runs, so the timeline reads the cause before what the step then did; a step
  that cannot be recorded, or fails to start, leaves neither a row nor an
  entry. The actor is the signed-in account; an account with no username is
  refused, not recorded as the system. *System* is recorded only when nobody
  is signed in, which the route never sees: it answers 401 to that, and 403
  to anybody who is not an operator or an administrator.

### Fixed

- **Work saved offline before the app recorded who did it is shown.** Changes
  queued on a device before each one carried its owner are never sent, since
  they could be anybody's, and they were never shown either: an approval made
  offline could sit on a phone with nothing saying it had not gone through.
  Whoever signs in on that device now sees them listed by name, with a
  **Discard** button, so the person who made them knows to do them again.

- **A retry no longer runs a request again because its reply was large.** A
  reply over 2 MB behind an `Idempotency-Key` was sent but not kept, and the
  key was released, so a client retrying after a lost connection ran the
  request a second time. A retry is now refused with **409** and
  `Idempotency-Replayed: true`; `Idempotency-Original-Status` says what the
  first attempt answered.

- **A step that repeats once per item no longer runs once when its list is
  missing, and no longer runs out of memory on a huge one.** A list variable
  that was missing, misspelled, or held something other than a list read as
  empty, so the step ran once with no item: one notification to nobody, one
  approval for nobody. That is now refused with an error naming the step and
  the variable. A list of more than 10,000 items is refused too, as a fixed
  repeat count of that size already was: every parallel run is created before
  any starts, so 10,001 items used to run for close to a minute and then fail
  on the engine's node limit, and a million exhausted memory. A list named the
  Camunda way, `${suppliers}`, is now read as the variable `suppliers`; it was
  never found and ran once. An empty list now skips the step (see Changed).

- **Opening the UI no longer locks a person out of it.** The UI's files were
  counted against the API's rate limit of 240 requests a minute per client
  address. Signing in and opening five pages in a browser with nothing cached
  makes about 330 requests, 285 of them for files, so the first visit after a release was refused
  part-way through with `Rate limit exceeded`, the sign-in page included, for
  the rest of the minute; every user behind one proxy address shared that
  minute. The limit now applies to `/api/` only, as authentication does. The
  files are still bounded by the in-flight request limit.

- **One bad step, message or call could take the whole server down.** A
  decision table with the ANY hit policy whose matching lines returned a list
  or an object panicked comparing them, and nothing above the job and inbound
  message workers recovered a panic, so the process exited — and the broker
  redelivered the same message to whichever replica came up next. The
  comparison is fixed, and a panic in a job, an inbound message or a gRPC call
  now fails that one piece of work: a job is retried and then raised as an
  incident (never caught by an error boundary), a message is dead-lettered
  after its retries, and a gRPC call answers `Internal`.
- **Memory anyone could spend.** An invented HTTP method was a new metrics
  series per method, recorded before sign-in; it is now `OTHER`. A failed
  sign-in kept the username as sent, up to the 2 MB body limit, for an hour;
  a long one is now kept as its digest. A gzip-compressed Connect message was
  inflated without bound — 2 MB of zeros became gigabytes — and is now refused
  past 2 MB as `resource_exhausted`. The event webhook started a goroutine per
  event per endpoint, holding its payload for up to ten seconds; at most 64
  sends are in flight, and an event past that is logged and not sent.
- **A request that trickled its body held its slot for as long as it liked.**
  A few hundred, from one address and inside its rate limit, answered every
  other call with 503 while `/readyz` stayed green. A request now has 30
  seconds to send its body; the event stream and slow handlers are unaffected.
- **An inbound message that always ran out of time was redelivered forever,**
  holding its queue up behind it. It gets one more delivery, and is
  dead-lettered as `dispatch_timeout` if that one runs out of time as well.
- **A failed variable snapshot failed the step it was recording.** The write
  was meant to be best-effort, but on PostgreSQL a failed statement aborts its
  transaction; it now runs under a savepoint.
- **Fetch-and-lock was unbounded over Connect and gRPC.** A zero lock offered
  the task again at once, so two workers ran the same step, and a huge
  `max_tasks` locked every task on a topic in one transaction. The lock must be
  from 1 ms to a day, and a fetch locks at most 100 tasks.
- **The task form wiped what was typed** whenever the inbox re-rendered — any
  colleague claiming a task was enough — and fetched its option lists again.
- **The designer sent a request on every mouse move,** sixty or more a second
  per person, fanned out to everyone in the project. The cursor is now sent at
  most ten times a second, and a remote edit is applied once rather than
  re-applying every earlier one.
- **Signing out left the last person's data on screen and in the cache,** so
  the next person to sign in in that tab was shown it. Signing out now goes to
  the sign-in page and empties the cache.

- **The rate-limit sweep scanned all of `shared_counters` for every 5,000
  rows it removed.** It removes the windows that started more than five
  minutes ago, and `window_start` is the last column of the table's primary
  key, so no index could answer the range. Migration 35 adds
  `ix_shared_counters_window_start`, built `CONCURRENTLY` on PostgreSQL so
  rate-limited requests are not held up while it builds. Which rows a sweep
  removes is unchanged.
- **A page of a project's tasks sorted every task the project had.** The list
  asks for a project's tasks newest first, and the only index on the way was
  `project_id` alone. Migration 36 adds `ix_tasks_project_created` over
  `(project_id, created_at DESC, id DESC)`, built `CONCURRENTLY` on
  PostgreSQL, and one project's tasks are now asked for by equality so the
  page is read from it already in order. A list across several projects still
  sorts.
- **Somebody in two organizations could be shown no notifications in one of
  them.** `GET /api/v1/notifications` read the person's newest
  thousand notifications across every organization and then dropped those the
  current one may not see, so a busy inbox elsewhere crowded out every
  notification here. The organization is now part of the query.
- **An instance's variable history stopped at its oldest thousand snapshots.**
  The history was read with the store's default limit, oldest first, so an
  instance that had looped past a thousand steps lost its newest snapshots —
  the ones that say what it saw when it last decided — with nothing to say
  there were more. Every snapshot is now returned, oldest first.
- **A mapping could take an instance past a control with nothing held and
  nobody asked.** Three shapes, each applied on one administrator's call and
  left no ledger row. Each was reproduced as a failing test before it was
  changed.
  - *A redirect past a control.* With a control between `prepare` and `sign`,
    the mapping `prepare → sign` moved an instance waiting at `prepare` beyond
    the control. Nothing was dropped, so nothing was held. It now waits for a
    second administrator
    (`TestARedirectPastAControlIsNotOneAdministratorsCall`).
  - *A control mapped onto another control.* The landing step was marked, so
    the first control read as carried across. It is now a hold
    (`TestAControlRedirectedOntoAnotherControlIsAControlNotCarriedAcross`).
  - *A mapping onto an id new in the target.* Any new id counted as a rename,
    wherever the new step stood: `prepare → file`, with `file` added after
    the control, took the instance past it with not even a warning. A new id
    is now a rename only where the step stands where it stood
    (`TestAMappingOntoANewStepThatStandsElsewhereIsARedirectThoughTheOldStepIsGone`).
- **A finished ordinary step could be recorded as a control performed.** A
  mapping of a finished step onto a new id that the new version marks as a
  control rewrote the instance's completed steps and the finished task to
  that id. A later migration that dropped the control then held nothing for
  that instance, and a separation-of-duties rule naming the control refused
  the person for a step they had not done. Finished work now follows such a
  mapping only where the step is renamed in place
  (`TestFinishedWorkDoesNotFollowARenameOntoAControlThatStandsElsewhere`).
- **A migration's skip of an approval several people give ended one run and
  left the rest.** A user task or a manual task that runs once per person
  keeps a token for each run. A `skip` withdrew every open task of the step
  and then advanced the instance as though one run had finished: one run was
  counted, the other runs' tokens stayed on the step with no task under them,
  and an approval that asks one person after another started its next run.
  The rewrite then found a token still on a step the migration decides and
  passed the instance over, so it took one run of the same migration for each
  remaining run to get the instance off the step. A skip of such a step now
  ends it whole, in one run of the migration: every open run is withdrawn and
  its holder told, the tokens and the count of runs go, no further run
  starts, and the instance moves on once and is migrated. An instance an
  earlier release left part-skipped, with tokens on the step and no task
  under them, is cleared by running the same migration once more. A user or
  manual task that runs once is skipped as before, and so is every other
  kind of step, whatever its loop.
- **A skip or a cancel could record a task as nobody's while taking it from
  somebody.** Claiming a task takes the task's row and not its instance, so a
  claim could land while a migration's skip or cancel held the instance. The
  withdrawal was announced and recorded from a read made before it: the
  ledger row said nobody held the task, and the person who had just claimed
  it was not told it was withdrawn. A skip of a user or manual task and a
  cancel now hold the row of each open task, after the instance and in the
  order of the tasks' ids, and announce and record the holder as that row has
  it. So a skip or a cancel waits for a claim, a hand-over or an edit of one
  of those tasks that is under way.
- **A migration's cancel left parked work and open incidents on the instance
  it ended.** A `cancel` withdrew the instance's tasks and dropped what it
  was waiting for, and left two things behind: work parked for outside
  workers, still on offer, and the instance's open incidents, still open,
  where resolving one put its work back on the queue for an instance that had
  ended. A cancel, a migration's and the one made in place alike, now
  withdraws the parked work,
  with one `parked_work_withdrawn` entry on the trail for each step that had
  any, and closes every open incident of the instance: its `status` becomes
  `resolved` and `resolved_at` is set, its text is left as it was, and
  nothing is retried or offered again as resolving one would. The cancel's
  record counts both, as `external_tasks_withdrawn` and `incidents_closed`,
  on the ledger row's `details` and on the `instance_cancelled` entry: for a
  migration's cancel only when the count is not zero, for one made in place
  always. An incident a cancel closed reads `resolved`, as one an operator
  resolved does; the count on the cancel's record is what says the cancel
  closed it.

  Read with the entry at the end of this section, which refuses a worker's
  report on an instance that has ended: a cancel now takes the parked work
  itself, so a worker that reports on work of a cancelled instance is told
  what it is told of any withdrawn work, HTTP 200 with *not found: no such
  external task* in `error`. *This work belongs to an instance that has ended
  (…)* is what it is told for an instance that ended on its own with work
  still parked.
- **A migration with a mapping reopened work that was already finished.** A
  node mapping says where work in progress goes. The rewrite applied it to
  every task and every job of the instance on a mapped step, whatever its
  status, and a task that changes step is rebuilt from the step it lands on
  and offered again. Nothing had to race: a quotation whose operations
  approval had been given, waiting for the sales manager and migrated with
  `opsApprove → salesApprove`, had two open sales approvals for one token
  afterwards, and no task said any longer that the operations approval had
  been given, or by whom; an instance further on got an open task with no
  token under it. 0.4.0 does this (read from its code); 0.3.0 changed only the
  step's id of a finished task and did not reopen it. [A task a migration
  reopened](docs/upgrading.md#a-task-a-migration-reopened) has the query that
  finds them and what can be done. Now only an open task (`unclaimed`,
  `claimed`, `delegated`) follows the mapping, and only a job that can still
  run (`pending`, `running`, `failed`). A completed job is not written at all
  and goes on naming the version and the step it ran on. A completed or
  cancelled task keeps everything that says what happened — status, assignee,
  name, form, timestamps — and the trail's `instance_migrated` entry lists as
  re-pointed only work that was in progress. Waiting events have no finished
  state, and incidents were never rewritten.
- **Finished work follows a mapping that renames a step, and not one that
  redirects it.** A mapping has two shapes: a rename (`submit → request`, where
  `request` is new to the version being left and nothing else is mapped onto
  it) and a redirect (`opsApprove → salesApprove`, where the old version has
  both, or several steps sent to one). Two things read an instance's record of
  finished work against the version it now runs, and each was wrong under one
  of them.
  - *After a rename, the person who did one half of a four-eyes check could do
    the other.* Separation of duties finds who performed a step by reading
    completed tasks by step id, and the rule on the new version names the step
    by its new id. With the finished task left under the old id (as an earlier
    commit of this unreleased work had it; 0.4.0 reopened the task, with the
    same result; 0.3.0 moved the id and held the rule), the submitter could
    claim and complete the approval, and the plan said nothing. A completed or
    cancelled task now takes its step's new id under a rename — that one
    column, written by a statement guarded by the status — and is not listed
    among the work re-pointed.
  - *After a redirect, a control read as passed that had not been.* The
    instance's lists of completed and compensated steps followed every mapping
    (0.4.0 too, read from its code; 0.3.0 did not rewrite the lists). A finished step redirected
    onto a control the instance was only waiting at put the control in the
    list, and a later migration that dropped the control held nothing, applied
    with nothing acknowledged and wrote no `control_waived` row. The lists now
    follow a rename only; under a redirect a finished task and the lists are
    not written at all.

  The plan gains a warning, and no existing text changes: when a mapping
  redirects a step that a running instance it covers has completed, or one
  that carries a control, it says that open work moves and that work already
  done on the old step does not count as done on the new one.
- **A migration could be refused for a timer that had already fired.** A job
  cannot be deleted, so a timer that fired stays behind as a completed row,
  and the landing check counted every job row as work parked on its step. An
  instance that had long since passed a wait the new version dropped was
  refused for "work parked" there until the wait was mapped or decided; 0.4.0
  counts them the same way (read from its code). The
  check — the same one in a plan, a dry run and under the instance's lock —
  now counts only a job that can still run, so `moves` in a plan no longer
  shows finished timers either. A deadline or a wait still running on a step
  the new version lacks is refused as before.
- **An apply could move an instance its plan was never made for, past a
  control nobody accepted the loss of.** An apply plans first and then lists
  the instances again to work through them. An instance that arrived on the
  source version between the two — started there while the new version was
  staged and not yet live, or moved there by another migration — was moved
  without anything having been asked about it. Where every planned instance
  had already passed a control step the new version drops, the plan held
  nothing and asked for no acknowledgement, and the late instance was moved
  past the step with no `control_waived` row. 0.4.0 plans and lists the same
  way (read from its code; it has no ledger, so there it is the
  acknowledgement that was never asked for). The apply now acts only on the
  instances its plan covered. One it did not is left untouched and listed in
  `passed_over`: *It was not on version 1 when this migration was planned… plan
  the migration again to include it.* A dry run then counts it and holds on
  the control. Nothing new is sent or returned; a dry run and an apply agree
  as before for every instance the plan covered.
- **A second run of a migration could move an instance the first had already
  moved, or decide it.** Under the instance's lock the rewrite asked whether
  the instance was still running and never whether it was still on the version
  being migrated from. A second run started while the first was working — a
  client retrying a slow apply — listed the instance on the old version and
  reached it after the first had moved it. With a mapping that chains
  (`opsApprove → supervisorReview`, `supervisorReview → salesApprove`) it moved
  the instance on again: the supervisor's review passed without anybody
  performing it, and a second `instance_migrated` entry. 0.4.0 asks the same
  single question of the rewrite (read from its code). The decisions had the
  gap too, in this unreleased work only, since a decision is now taken on the
  instance as read again (the entry below): one naming a step the moved
  instance then stood on, on the new version, was taken on it — skipped along
  the old version's graph, cancelled, or held. The rewrite and each decision
  now ask, under their locks, that the instance is still on the source
  version, and write nothing to one that is not; it is listed in `passed_over`
  as already moved.
- **A skip, cancel or hold naming a boundary event was accepted and never
  taken.** A decision acts on the instances holding a token on the step it
  names, and no instance holds a token on a boundary event: the token is on
  the step the event is attached to. The plan accepted the decision, nothing
  was skipped, ended or held and nothing recorded, and the apply reported an
  instance acted on — it had been moved, with the event's waiting message
  still on a step its new version does not have, because the plan excuses work
  on a decided step from having to land. 0.4.0 does the same (read from its
  code). So was a decision naming an embedded sub-process, whose token is on
  the steps inside it: nothing held or ended, nothing recorded, the instance
  moved. The plan now refuses a decision on every kind of node the engine
  never leaves a token on — read off each node type's handler: a boundary
  event on its own, an embedded or event sub-process, start and end events, a
  gateway that routes or only splits, script and business rule tasks, the
  events a process throws — in words that name the node and what to decide
  instead (for a sub-process, the steps inside it, found in one bounded walk
  however the definition nests or loops); a dry run shows it.
  Deliberately still accepted: a boundary event named *together with* the
  step it is attached to, which is how a migration that decides an approval
  says that the approval's deadline goes with it, and which the refusals now
  say to do. Under the instance's lock,
  an open task or a waiting event left on a decided step the new version
  lacks, with no token under it, now keeps the instance where it is. No
  existing refusal or warning changed its text.

  For all five: an instance the plan covered, still on the source version,
  whose work is all still open, is migrated exactly as before — the same
  result, tasks, ledger rows, incidents, trail entries, timers and waiting
  events (`unmoved_pins_test.go`, `live_rows_pins_test.go`,
  `decided_with_its_step_pins_test.go`, each written before the change it
  guards). No schema migration.
- **A boundary event could be mapped onto a step, and its timer then completed
  the step.** The planner looked at a mapped boundary event only when its
  target was a boundary event too. A deadline mapped onto the approval it
  watched — the new version keeps the approval and drops the deadline —
  passed the plan; when the deadline came due the approval was recorded as
  performed and the instance finished, with the approver's task still open.
  0.4.0 accepts the same mapping (read from its code). A boundary event
  may now be mapped only to a boundary event, refused in the dry run in words
  naming both; one mapped to a boundary event on another step still gets the
  refusal it always got. The refusal for a boundary event's work that has
  nowhere to land keeps its text and adds what works: decide the step the
  event is attached to and name the event in the same decision.
- **A migration could move an instance onto a version that cannot run it, and
  the instance then hung for ever.** A migration plans from one listing of the
  instances and then takes them one at a time. Whether everything an instance
  holds has somewhere to go on the new version was checked in the plan, from
  that listing, and not again when the instance was locked and rewritten. An
  instance that went on, in between, to a step the new version does not have —
  the step a `skip` was there to clear, reached a moment too late to be
  skipped, or any removed step in a migration that only moves work — was
  re-pointed at the new version with its token and its open task on a step
  that version lacks, and the apply answered `applied: true`. Its holder could
  still complete the task; the token then came off, nothing followed, and the
  instance stayed `active` with no token and no task, where nothing in the
  product could move it on, end it or hold it (the cancel of one instance in
  place, under *Added*, now closes it). 0.3.0 and 0.4.0 plan and apply
  the same way (read from their code), so an installation that has applied a
  migration may hold such an instance: [An instance a migration left with
  nothing to do](docs/upgrading.md#an-instance-a-migration-left-with-nothing-to-do)
  has the queries that find them and what can be done with each. Now:
  - **A decision reaches whoever holds the work.** Before it decides an
    instance's work the apply reads the instance again, so one that reached a
    step being skipped, cancelled at or held at after the listing is skipped,
    cancelled or held like the rest, with the same ledger row and trail entry.
  - **An instance is moved only if its work lands, asked under its lock.** In
    the rewrite's transaction, on the row its lock returned and before anything
    is written, the planner's own check runs again for that instance. One that
    holds work the new version has nowhere to put, or that still has a token on
    a step the migration decides rather than moves, is not rewritten: it stays
    on the version it is running, untouched, and the reply lists it in
    `passed_over` with a reason that names the step — *When the migration came
    to move it, it had work at "Operations approve", and version 2 has nowhere
    to put that, so it was not moved…*. Plan the migration again, or run it
    again, as the reason says.
  - **A skip no longer carries an instance onto a removed step.** A skip
    advances an instance to the step after the one skipped. When the new
    version lacks that step too and the migration neither maps nor decides it,
    or when the skip leaves part of a step that runs once per item behind, the
    skip stands and is recorded and the instance stays on the version it is
    running, listed in `passed_over`; it used to be moved. The same holds when
    the step it advances onto is another one the migration decides, whether
    or not the new version has it: the instance used to be moved there with
    that decision not made, and is now left for the next run of the same
    migration to decide.

  An instance that has not moved since it was listed is migrated exactly as
  before: the same result, ledger rows and trail entries. `applied` keeps its
  meaning. The plan, a dry run, every refusal and warning, and the shape of the
  reply are unchanged. The rewrite reads the instance's tasks, jobs and waiting
  events once more than it did, inside the transaction it already has open;
  a migration that decides work reads each instance before deciding it where
  it used to read it after.
- **A migration could advance an instance past a step its holder had just
  completed, and record the approval as waived.** A migration lists the
  instances once and then takes them one at a time. Whether an instance was
  waiting at a step being skipped, cancelled at or held at was asked of that
  list and not again once the instance was locked. When the step's holder
  completed it in between, a `skip` advanced the instance past it a second
  time — two tokens and two open tasks on the step after it — and the trail,
  and the new ledger, said the approval was waived; a `cancel` ended an
  instance that had left the step; a `hold` raised its incident at a step the
  instance was no longer on. Each now asks again under the instance's lock and
  acts only on an instance that is still running and still has a token on that
  step. One that has moved on, or finished, is left exactly as it is: nothing
  withdrawn, advanced, cancelled or raised, no ledger row, no trail entry, and
  it is not moved to the new version in that run, because the plan was made
  for where it used to be. It stays on the version it is running, and running
  the same migration again plans for where it now stands. **What a caller
  meets:** the reply to an apply now carries `passed_over`, the instances the
  run left alone, each as `{"instance_id", "reason"}` with the reason in plain
  words naming the step — *It was no longer waiting at "Operations approve"
  when the migration reached it, so nothing was decided there and it was not
  moved…*. It is always present, `[]` when the run left nobody behind and for
  a dry run. An instance that finished before a migration reached it, which
  was already left unmoved, is listed there as well. `applied` still says
  whether anything was written: it is `true` when the run acted on at least
  one instance, whatever it passed over, and is now `false` when it passed
  instances over and acted on none, where it used to say `true`.
- **A migration by an account with no username was recorded as the
  server's.** `POST /api/v1/definitions/versions/migrate` left the caller out
  when the signed-in account had no username, and its skip, cancel or hold was
  then recorded as made by `System`. Only nobody signed in is the server: such
  an account is now refused, for a dry run as for an apply, with the server
  error an ad-hoc activation answers for the same account.
- **An approval several people give never finished its process.** A user task
  or manual task that runs once per person — in parallel or one after another —
  keeps a token for each of them, and completing a task from the inbox did not
  say whose it was. The count went up and no token came off, so after the last
  approval the process moved on and then never completed: its end event found
  tokens still on the approval. A deadline on the approval could also fire
  after everybody had answered. A task now records which run of its step it is
  for (migration 31) and completing it retires that run.
- **"Two of three is enough" left the third approval open, and could run the
  rest of the process twice.** When the completion condition of such an
  approval was met the process moved on without withdrawing the approvals
  still open. They stayed in people's inboxes, and completing one could move
  the process on a second time when the condition was written on what an
  approver decided (*any rejection ends it*). The approvals nobody needs are
  now withdrawn — their holders are told, as when a deadline takes a task — and
  completing one is refused (400 over REST): *this task was withdrawn because
  its step no longer needs it, so it cannot be completed*. A task that is
  already completed or otherwise not open is refused the same way (it used to
  answer 403 over REST when it had been withdrawn). A condition is also no
  longer the only way such an approval ends: it finishes when everybody asked
  has answered, so "two of them" over a list of one no longer waits for ever.
- **A completion condition on an approval in an imported BPMN file was
  ignored.** Import kept `<completionCondition>` of a multi-instance step where
  nothing evaluates it, so a file that said two-of-three ran as all-of-three.
  On a user task or a manual task it is now read into the step and evaluated,
  and export writes it back. On every other repeating step — a service task, an
  external task, a call activity, a script — the condition is still kept as
  written, not evaluated and written back on export, as before: the step runs
  for every item. On an approval the condition is read in the
  engine's own expression language (FEEL comparisons such as
  `nrOfCompletedInstances >= 2`, or `nrOfCompletedInstances / nrOfInstances >=
  0.6`). The marking other modelers put around an expression is taken off on
  import — `${…}` and `#{…}` (Camunda 7, Flowable) and a leading `=`
  (Camunda 8) — but what is inside is not translated: a condition that still
  cannot be read, such as one written with `==`, `&&` or a method call, is
  refused when the file is imported (400 over REST), naming the step, rather
  than imported and left to read as "not yet" for ever. Rewrite it and import
  again. A file is not refused for a condition on a step that is not an
  approval. Conditions on sequence flows are imported as written, as before.
- **An ad-hoc sub-process that finished left its other steps running.** A step
  started inside it and still open when the sub-process finished — its
  completion condition was met, or it has none and its first step finished —
  kept its task in somebody's inbox, and the process could never complete. Those
  steps are now withdrawn, which is BPMN's default: tokens, open user tasks and
  external tasks, and the events they were waiting for, at any depth — a step
  that is itself a sub-process included. The process's history gets one
  `parked_work_withdrawn` entry for each step whose external tasks were
  withdrawn; a worker that still holds one and reports on it is told there is
  no such external task. A service call still queued for a withdrawn step is
  not made, and one that was under way and then fails is not retried and raises
  no incident. A sub-process that says `cancelRemainingInstances="false"` waits
  for its steps instead, and the attribute travels in a BPMN file both ways.
  So that a worker's report cannot deadlock with the withdrawal, completing an
  external task and reporting its failure now lock the instance before the
  task's row. A worker that does not hold the task's lock is answered as
  before. Two answers differ: a report whose task is withdrawn while it waits
  for the instance is told there is no such external task, where it used to
  fail on a deadlock or a missing row; and a failure report for an instance
  that cannot be read now fails, where it used to be recorded.

  **Not changed in this release:** every other step that runs once per item —
  a sub-process, an external task, a call activity, a service task, a script —
  is counted exactly as before, and keeps the looseness it had. A repeating
  external task or call activity still leaves its tokens on the step when it
  finishes, so its process still never completes; a completion condition met
  early on any of them (one designed here — an imported one is not evaluated on
  these steps), or a deadline that interrupts one, still does not withdraw the
  work the other runs have under way, and that work is still accepted when it
  comes back. The strict counting above cannot be applied to
  them yet: the runs of a sub-process that runs once per item share the tokens
  of the steps inside it, and counted strictly it stops finishing. The
  follow-up is to give each run of a repeating sub-process its own tokens, and
  then make the counting strict for every step.

  **Upgrading:** read [Migration 31: a task records which run of its step it is
  for](docs/upgrading.md#migration-31-a-task-records-which-run-of-its-step-it-is-for)
  — what happens to approvals already under way, to processes this defect has
  already stranded, and to versions imported before this release.
- **Two updates of the same table could write each other's columns.** The
  data layer (storm 0.15) kept each table's compiled UPDATE statements in a
  cache keyed by which columns change, and published the key and the statement
  as two separate steps. Two requests warming the cache for different column
  sets at the same moment — a burst after a start, typically — could leave one's
  key beside the other's statement, and the next update with that key wrote the
  wrong columns or failed to bind. No data race a detector sees: each step was
  atomic, only the pairing was not. storm 1.1.0 publishes the two together, and
  the store is regenerated against it.
- **A message the broker had confirmed could be lost when it restarted.** Every
  message Metis publishes to RabbitMQ — a bridge's task, a dead letter, a
  *RabbitMQ Publisher* step's message — went out with no delivery mode, which
  RabbitMQ keeps in memory only: a broker restart before a consumer took it
  lost it, from a durable queue too, after the confirm had said it was taken.
  They are published persistent now. Bind a bridge's exchange to a durable
  queue; the queues Metis declares already are.

- **An instance that had ended could be moved on by a worker, and calls were
  still made for it.** A step parked for an outside worker stayed on offer
  after its instance ended — cancelled by a migration, or finished by a
  terminate end event while that step was still waiting. When the worker
  reported the work done, the server checked the worker's lock and not the
  instance: the report's variables were written and the next step ran on an
  instance that was already `cancelled` or `completed`. A service call queued
  before the instance ended was still made to the other system afterwards, and
  if it failed, an incident was raised on the ended instance. Now:
  - **A worker's report on an ended instance is refused.** Nothing is written,
    nothing moves, and the parked work is removed so it is not offered again.
    The reply to `POST /api/v1/external-tasks/{id}/complete` and `/failure` is
    HTTP 200 with the refusal in `error`, as every refusal on those two routes
    is: *This work belongs to an instance that has ended (cancelled); it is no
    longer wanted.* A worker should treat that as "stop, do not retry". A
    worker whose lock has run out is refused for the lock first, and that
    work is offered again.
  - **No call is made for an instance that has ended.** The job is settled
    without calling. A call already on its way when the instance ends cannot
    be recalled; its result is not written and a failure raises no incident.
  - **What this does not change.** Work parked by an instance that ended on
    its own (not by a cancel) can still be fetched by a worker, and is refused
    only when the worker reports. A suspended instance is treated as before. A
    queued call for a step its instance has already left, on an instance that
    is still running, is still made.

## [0.4.0] - 2026-09-28

A minor release that closes twelve security holes, so anyone running 0.3.0
should take it — and one that asks something of whoever upgrades, so read
**Upgrading** first. With OIDC on, local accounts sign in again. A user task
that names nobody becomes an administrator's or an operator's. Roles can be
held in one organization. Migrations 21 to 30 run at the first boot: three stop
the upgrade on purpose rather than guess a timestamp or hold writes behind a
long read, and one deletes group memberships that cross organizations.

The holes worth knowing by name: any member could read and clear a colleague's
notifications; the administrator of one organization could change the
connectors every organization runs, and grant roles in all of them; any
signed-in account could make the server connect wherever it liked; and a
captured webhook delivery could be replayed as often as anyone liked.

### Upgrading

Read [`docs/upgrading.md`](docs/upgrading.md) first, and rehearse on a copy of
your own data with `scripts/upgrade-rehearsal.sh`. What needs a decision or an
action, in the order it bites:

- **Local accounts sign in again while OIDC is on.** Before upgrading, delete
  the ones nobody should use and keep one administrator offline ([With OIDC on,
  local accounts sign in again](docs/upgrading.md#with-oidc-on-local-accounts-sign-in-again)).
- **A user task that names nobody is an administrator's or an operator's.**
  Find those steps first; `METIS_ALLOW_UNASSIGNED_TASK_CLAIMS=true` keeps the
  old rule for a migration window ([Tasks nobody was named
  for](docs/upgrading.md#tasks-nobody-was-named-for-are-the-administrators-and-operators)).
- **A decision cell can name another input**, so a table whose cells already
  do can answer differently. Find them first ([Decision cells see the rest of
  the case](docs/upgrading.md#decision-cells-see-the-rest-of-the-case)).
- **An installation of several organizations** needs `METIS_PLATFORM_ADMINS`
  before anybody can change its connector manifests or templates again, or
  grant, take away or delete with a role held in every organization; the
  installed connectors keep running, and nobody's access changes.
- **Roles can be held in one organization.** The Roles tab and the account
  dialog now grant in the organization being worked in. Keep at least one
  administrator of every organization: only such an account can add an
  organization or manage the platform accounts ([Roles in one
  organization](docs/upgrading.md#roles-can-be-granted-in-one-organization)).
- **A manifest installed under a built-in connector's key** keeps answering;
  installing it again or switching it back on needs
  `METIS_ALLOW_BUILTIN_CONNECTOR_OVERRIDE=true`.
- **A definition with a service task set to run a script** is refused at
  deploy; versions already deployed still skip the step.
- **Webhooks set up before v2 signatures** accept the legacy ones for ninety
  days after the upgrade, then refuse them ([Migration
  25](docs/upgrading.md#migration-25-webhooks-have-ninety-days-to-move-to-v2-signatures)).
- **The stable Deployment's selector gained `track: stable`**, so replace the
  Deployment once (`deploy/kubernetes/README.md`, "Upgrading").
- **A refusal before the service runs reaches a Connect client with the code
  its REST twin answers** — `permission_denied` for a role the caller does not
  hold, `unauthenticated` for a token or an organization that does not admit
  them — where it was `unknown` and an HTTP 500. A client that retried on those
  should stop.

Migrations 21 to 30 run at the first boot. Take a backup first: a rollback
does not undo a migration.

- **21** gives every task a priority. **22** declares seventy-two columns non-null
  and **stops the upgrade, changing nothing, if a timestamp among them is
  NULL** ([Migration 22](docs/upgrading.md#migration-22-can-stop-the-upgrade-on-purpose)).
- **23** makes a service call one visit to a step; its indexes are built
  concurrently.
- **24 deletes every group membership that crosses organizations.**
- **25** opens the webhooks' ninety-day window. **26** records each decision's
  live version as the one that evaluated before the upgrade ([Migration
  26](docs/upgrading.md#migration-26-decisions-have-a-live-version)).
- **27** adds the identity-provider link to accounts; every existing account
  stays local.
- **28** numbers audit entries as they are written, and **stops the upgrade if
  `audit_logs` is held for more than two seconds**; it finishes on the next
  start ([Migration 28](docs/upgrading.md#migration-28-can-stop-the-upgrade-when-the-audit-table-is-busy)).
- **29** indexes notifications for the bell's count and paging.
- **30** gives every membership an empty list of roles of its own, and **stops
  the upgrade if `user_organizations` is held for more than two seconds** —
  signing in reads it; it finishes on the next start.

### Security

- **An organization's administrator granted roles in every organization.**
  Roles were held on the account, so each one acted in every organization the
  account belonged to: an administrator of one organization granting a role
  from the Users page, the role matrix or `PUT /api/v1/users/{id}` granted it
  on the whole installation, and an administrator of one organization who was
  also a member of another was an administrator there too. A role can now be
  granted in one organization — on the account's membership of it, with
  `PUT /api/v1/users/{id}/organization-roles` or the Roles tab — by that
  organization's administrators, and it acts only in requests for that
  organization: the one `X-Organization-ID` chooses among the caller's own,
  and the one the request is then scoped to. A role held on the account still
  acts in every organization, as every role did; granting one, taking one away,
  creating an account that holds one or deleting one takes a platform
  administrator — an administrator of every organization named in
  `METIS_PLATFORM_ADMINS` where there is more than one organization, any
  administrator of every organization where there is one. Anybody else gets a
  403 that names the setting. Adding an organization, the platform accounts,
  and connector templates and manifests count only a role held in every
  organization. The last administrator of an organization — in it alone or
  everywhere — still cannot be demoted or deleted, and neither can the last
  administrator of every organization. Roles are read from the account on each
  request, never from the token, so a revoked role stops acting at the next
  one: at once on the replica that made the change, within
  `METIS_AUTH_CACHE_TTL` (five seconds unless set) on any other.

  **Upgrading:** migration 30 gives every membership an empty list of roles of
  its own. Nothing is moved, and nobody's access changes until a role is
  granted in an organization. On an installation of more than one
  organization, set `METIS_PLATFORM_ADMINS` before anybody needs to grant or
  take away a role held everywhere — until then nobody can — and keep at least
  one administrator of every organization: only they add organizations and
  manage the platform accounts. To move a role into organizations, grant it in
  each organization it belongs in, then have a platform administrator take the
  one held everywhere away; *Roles can be granted in one organization* in
  `docs/upgrading.md` has the steps and a query that lists who holds what. The
  migration changes the table's definition only and waits at most two seconds
  for `user_organizations`: if a long query or transaction holds it longer, the
  upgrade stops with that reason rather than hold every sign-in behind it, and
  finishes when Metis is started again once that ends.
- **Any member could read and clear a colleague's notifications.** Two of the
  older notification routes, the list and "mark all read", took their
  recipient from a `user_id` on the query string. The routes that act on one
  notification (mark read, delete) checked its organization but not whose it
  was. Each is now the signed-in person's own. A `user_id` naming anybody else
  is refused with 403. Somebody else's notification is answered as not found,
  which tells nobody it exists. These routes also report a refusal with its
  status, where they used to answer 200 with an error in the body.
- **`--reset-password` could give an account that signs in through an
  identity provider a password here.** The maintenance command set one on
  whatever account it was named — including one linked to the provider, which
  has none — and printed it. That was a second way in that the provider did not
  control: it kept working after the provider disabled the person, and skipped
  whatever the provider asks for at sign-in. Such an account is now refused,
  with a message naming the provider to reset the password at, and nothing
  about it changes. Local accounts reset as before.
- **A task nobody was named for could be taken by anybody in its
  organization.** A user task with no assignee, no candidate users and no
  candidate groups could be claimed and completed by anybody signed in to
  its organization, with variables of their own — somebody in accounts
  payable could pick up an approval nobody had meant them to have. Such a
  task is now the administrators' and operators' to take: they may claim it,
  complete it, or give it to somebody by delegating or assigning it, and
  *Available to Claim* lists it for them. Anybody else gets a 403 that says
  the task has no assignee and no candidates and that an administrator or an
  operator can take it, and the inbox's board no longer offers them Claim on
  it. A manual task, which the designer has no field to name anybody for, is
  still anybody's. The designer warns about a user task that names nobody.

  **Upgrading:** a process whose user tasks name nobody stops being workable
  by the members who took those tasks from the board: they are refused them
  and not offered them, and the work waits for an administrator or an
  operator, whose *Available to Claim* lists it. Give each such step an
  assignee, candidate users or candidate groups — the designer points them
  out, and `docs/upgrading.md` has the query for the tasks already waiting —
  and deploy. Until then `METIS_ALLOW_UNASSIGNED_TASK_CLAIMS=true` brings the
  old rule back for a migration window: anybody signed in may claim and
  complete such a task, and it is offered to everybody. It is off by
  default, and the server warns at boot while it is on.
- **A captured webhook delivery could be replayed as often as anyone liked.**
  A webhook signature covered the body alone; the delivery ID that
  de-duplication keys on was unsigned, and nothing was timestamped. A delivery
  taken from any log between a sender and Metis could be posted again under a
  new `X-Delivery-Id`, and each copy sent the message or started the process
  again. Senders now sign with v2 — `X-Metis-Timestamp`, `X-Delivery-Id` and
  `X-Metis-Signature: v2=<HMAC-SHA256 of "<timestamp>.<delivery id>.<body>">` —
  and a delivery signed more than five minutes from the server's clock is
  refused. A v2 delivery ID has no dot and at most 191 characters, so the
  signed string has only one reading. **Webhooks created from now on accept v2 only. Existing webhooks
  keep accepting the old body-only signature for 90 days from the upgrade**
  (migration 25), then refuse it with a message saying how to sign with v2.
  Move your senders before then: the webhooks screen shows each webhook's date,
  *Receiving events: webhooks* in `docs/integration.md` has the scheme with Go,
  Node.js and Python examples. Once a sender has moved, close its webhook's
  window at once from the same screen (*Stop accepting legacy signatures now*),
  rather than leaving captured deliveries replayable until the date.
- **The administrator of any one organization could change the connectors
  every organization runs.** A connector manifest is installation-wide — a step
  in any organization that names its key runs it, with that organization's
  credentials attached — and roles are global, so an administrator of one
  organization could install, switch off or remove a connector for all of them,
  or put an address of their own under a key the others' steps call. On an
  installation with more than one organization, installing, importing,
  switching and removing a manifest now takes a platform administrator: an
  administrator whose account id the operator lists in `METIS_PLATFORM_ADMINS`.
  Anybody else is refused with a 403 that names the setting and their account
  id. An installation with one organization needs nothing configured; its
  administrators may, as before.

  Connector templates (`/api/v1/connectors`) are behind the same gate, for the
  same reason. A template has no organization, its key is unique across the
  installation, and its schema is what marks every organization's connection
  settings as passwords. One organization's administrator could rewrite or
  remove the templates every other organization's connections use.

  Upgrading an installation of several organizations: until
  `METIS_PLATFORM_ADMINS` is set, nobody can change its connector manifests or
  templates. The ones installed keep running.
- **A connector manifest could take over a built-in connector.** A manifest
  installed under the key of a connector built into Metis — `http-json`,
  `slack-message`, `email-smtp`, `sendgrid-email`, `discord-message`,
  `ms-teams-message`, `rabbitmq-publish`, `sql-query` — replaced it in every
  step, in every organization, that uses it, each step still sending its own
  organization's connection settings. Installing one is now refused with a 400
  that names the key, unless the operator sets
  `METIS_ALLOW_BUILTIN_CONNECTOR_OVERRIDE=true`.

  Upgrading: a manifest already installed under a built-in's key keeps
  answering. Installing it again to fix it needs the setting, and so does
  switching it back on once it has been switched off. Look for one among the
  installed connectors on the Connectors page; switching it off or removing it
  hands the key back to the built-in.
- **Anybody in an organization could edit a task somebody else held.**
  `PUT /api/v1/tasks/{id}` changes a task's name, priority and due date, and it
  needed only a login, so any member could push the due date of a colleague's
  task out or drop its priority. It now takes the person holding the task or
  an administrator — the rule releasing, delegating and assigning already
  followed — and a task nobody holds is an administrator's to edit. Anybody
  else gets a 403 that says so.
- **A group could hold another organization's account.** An administrator
  could add another organization's account to one of their groups by naming
  its id, and the member list then showed that person's username, name and
  email to everybody in the group's organization. Adding one is refused now,
  and upgrading removes the ones already there: migration 24 deletes every
  group membership whose account is not a member of the group's organization,
  and logs each removal by group and account id, then the count — zero when
  there were none. To put one back, make the account a member of the group's
  organization first, then add it to the group again.
- **Any signed-in account could make the server connect wherever it liked.**
  `POST /api/v1/connectors/execute` runs a connector with a configuration its
  caller writes, and it needed only a login. The SMTP and AMQP connectors dial
  their host directly, so an account that only ever opens the task inbox could
  point one at any host and port on the network Metis sits in — and read from
  the error whether something was listening. It now requires an administrator.
  The Connectors page's connection test, its only working caller, is an
  administrator's page already. The designer's "Try it" button was not working
  for any connector and is refused for non-administrators.
- The RabbitMQ connector kept one open connection per broker URL it was given,
  with no bound; it now keeps at most 32 and closes the rest.
- **A RabbitMQ connection's password was returned to every signed-in account.**
  The broker is configured with one `url` — `amqp://user:password@host` — and
  connection settings were masked by the names of their keys, which "url" is
  not. Listing a project's connections, which any signed-in account may do,
  returned it in clear. A URL carrying a password, or a query parameter named
  like a secret (`?api_key=`, `?token=`), is now masked whatever its key.
  Anyone with a RabbitMQ connection configured should rotate that broker
  password; saving the form unchanged keeps the stored URL.

- **A participant directory's database password was sent to the browser.** The
  participant sources page masked a source's settings by the names of their
  keys, and a PostgreSQL directory keeps its connection string — password
  included — under `dsn`, which no rule recognised. Connection strings are now
  masked however their key is spelled, and so are webhook URLs, which for
  Slack, Discord and Teams are the whole credential. Anyone who has configured
  a PostgreSQL participant directory should rotate that password: it has been
  readable by anybody who could open the page.

### Added

- **Who holds which role, and what each role is for, on one screen.** The
  Platform access page has a Roles tab beside Accounts: every account in the
  organization against the four roles, and beside each role a button listing
  the actions it is required for — read from the checks the server enforces,
  so it cannot say a role allows something the server refuses
  (`GET /api/v1/roles`, which anybody signed in may read), and marking the
  ones that need the role held in every organization. An administrator of the
  organization grants or revokes a role there by ticking its box, and each
  change is saved as it is made. A role held in every organization is shown as
  such, with no box: only a platform administrator changes those, from the
  account's dialog, which shows both kinds. A refusal — the organization's last
  administrator — is shown in the server's words and the box stays as it was.
  Anybody else sees who holds what, with no boxes to tick.
- **The RabbitMQ bridge and inbound consumer can be switched on.** Both were
  built and advertised, and nothing started either, so a running server held
  no broker connection at all. `METIS_RABBITMQ_BRIDGES` publishes a topic's
  external tasks to an exchange; `METIS_RABBITMQ_CONSUMERS` correlates the
  messages on a queue as a project's BPMN messages, parking what it cannot
  correlate on `<queue>.dlq`. Each entry names the project and one of its
  RabbitMQ connections from the Connectors page, which is where the broker's
  URL and password stay. Nothing changes unless one is set.

  An entry that cannot be read is named by its position and skipped; a project
  or connection that does not exist is logged and tried again, up to every
  five minutes, without holding up the server. Each bridge and consumer logs
  when it starts, when it connects and when it reconnects, naming itself.
  A bridge reads only its project's organization's tasks, and it gives a
  worker its `lock_seconds` (five minutes unless set) to complete one before
  publishing it again. See *RabbitMQ: tasks out to a queue, messages in from
  one* in `docs/integration.md`.

- **Signing in through OIDC places people in their organizations.** With
  `OIDC_ISSUER` and `OIDC_CLIENT_ID` set, everybody signing in through the
  identity provider was refused with 401 on every organization-scoped page: the
  token's claims carry no membership, so nothing could place them. The new
  `METIS_OIDC_ORGANIZATION_CLAIM` names the ID-token claim that lists a
  person's organizations — a string or a list, each value an organization's
  **id**; names are not matched, and organizations are never created from a
  claim. A first sign-in creates an account linked to the token's issuer and
  subject, never to an existing account by email, and gives it no role — the
  task inbox needs none; an administrator grants more in Metis, and a `roles`
  claim in the token grants nothing. A request is admitted only to the
  organizations its own token's claim names, and each sign-in makes the
  account's memberships match the claim, so an organization the provider stops
  naming is left. Somebody the claim places nowhere now gets a 403 naming the
  setting or claim that is missing, and the log says so; a token that does not
  verify is still a 401. Local accounts sign in beside it (see **Changed**).
  See *Signing in with OIDC* in `docs/integration.md`.

  Upgrading: migration 27 adds `identity_issuer` and `identity_subject` to
  `users`, nullable, with a unique index over the pair for accounts that are
  not deleted. Nothing is backfilled, and every existing account stays a local
  account.

- **Each environment's backlog is on the metrics endpoint.** The engine's
  gauges — `metis_engine_state_up`, `metis_jobs_due`,
  `metis_jobs_oldest_due_age_seconds`, `metis_jobs_lease_expired` and
  `metis_incidents_open` — read the main database only, so a job worker that
  stopped claiming in an environment, or incidents piling up there, looked like
  an environment with nothing to do. Every environment a replica serves now has
  its own set of these series, labelled `environment` (its id, which a rename
  does not change) and `environment_name`. The main database's series are
  unchanged: they carry neither label. An environment whose database cannot be
  read — or that could not be started at all — reports `metis_engine_state_up
  0` on its own and leaves the others alone, and the databases are read at
  once, so a scrape still takes at most two seconds. The engine alerts fire
  per environment and name it; the dashboard's incidents panel draws a line
  per environment. If your scrape configuration adds a target label called
  `environment`, Prometheus renames this one to `exported_environment`.
- **The dashboard prints as a report.** "Print or save as PDF", where a
  disabled "Generate Report" used to be, opens the browser's print dialog on a
  report of the project: the headline figures, every late task with who holds
  it and by how much, and every step where work is waiting. It lists all of
  them, where the dashboard shows the top few. The figures are the ones the
  dashboard read, the same as its CSV exports. "Save as PDF" in the dialog is
  the PDF export; nothing new is installed, and names print as text, whatever
  they contain.
- **The strict tenant scope's rollout is on the metrics endpoint.**
  `metis_strict_tenant_scope_enabled` says whether the flag is on, and
  `metis_strict_tenant_scope_denied_site` is one series per code path that
  reached a repository with no identity, labelled with that path. Staging soaks
  become a dashboard and an alert instead of reading logs for a line that
  appears once per site; `docs/strict-tenant-scope.md` has the alert rule.
- **What tenant scoping costs is on the metrics endpoint.**
  `metis_tenant_scope_reads_total` counts the reads of an organization's
  project list that scope a request's reads and writes. Each returns every
  project the organization has; against the request rate it is what each
  request pays for scoping. `docs/performance.md` has what one costs at ten
  thousand projects.

- **Database Lookup.** A process step can read rows from your own PostgreSQL,
  MySQL or SQL Server database into one process variable, so the gateway or
  decision table after it can decide on data the process does not carry. An
  administrator connects the database once per project on the Connectors page;
  the step's query uses `:named` values mapped from process variables; the
  answer arrives as `x.row`, `x.rows`, `x.row_count` and `x.truncated`. See
  *Looking something up in your own database* in `docs/integration.md`.

  The query is written by whoever designs the process, so the connection's
  login is the boundary that matters: give it SELECT on the tables lookups need
  and nothing else. Every value is sent as a parameter; the query must be one
  read; PostgreSQL and MySQL run it in a read-only transaction the database
  enforces. **SQL Server has no read-only transaction** — there the login's own
  permissions are what stop a write, and every lookup is rolled back rather
  than committed. A connection whose login can see Metis's own tables is
  refused.

  New settings: `METIS_SQL_LOOKUP_MAX_CONNS` (default 4 per database per node),
  `METIS_SQL_LOOKUP_MAX_POOLS` (default 32), and
  `METIS_SQL_LOOKUP_ALLOWED_HOSTS` to hold lookups to a list of database hosts
  — worth setting on a shared installation, where the project administrator who
  sets up a connection is not whoever runs the servers.

- **A database lookup takes a list.** A value that is a list expands to one
  parameter per item, for `WHERE id IN (:ids)`, still bound rather than written
  into the query. An empty list is refused, not treated as matching nothing.
- **Testing a database lookup's connection works.** The Connectors page's
  "Test" answered that a lookup cannot run on its own; it now opens the
  connection with every check a lookup gets and runs nothing of anybody's.
- **The Query author role.** Deploying a process with a database lookup in it
  needs `QUERY_AUTHOR`, held beside Designer; administrators have it already.
  It is created on the next start with no migration. Grant it on the Platform
  access page to anybody who should deploy lookups.
- **A release can be tried on a share of the traffic first.**
  `deploy/kubernetes/canary.yaml` runs the next image beside the stable pods,
  and two alerts compare the tracks over ten minutes:
  `MetisCanaryErrorsAboveStable` (5xx over 1% and twice stable's) and
  `MetisCanarySlowerThanStable` (read p95 over 150ms and twice stable's).
  `docs/runbooks.md` has the procedure, including the part a canary cannot
  undo: it runs the release's migrations when it starts. Prometheus has to copy
  the pods' new `track` label onto their series; `deploy/kubernetes/README.md`
  says how. **Upgrading:** the stable Deployment's selector gained
  `track: stable`, and a selector cannot change in place, so `kubectl apply`
  refuses it until the Deployment is replaced once (the README's "Upgrading").
- **Three runbook commands found no pods.** They selected `app=metis`, a label
  the manifest's pods never carried; they now select
  `app.kubernetes.io/name=metis`, and a drift test holds them to the manifest.

### Changed

- **Local accounts sign in while OIDC is on.** With `OIDC_ISSUER` and
  `OIDC_CLIENT_ID` set, the API took the identity provider's ID tokens and
  refused every local account's token with 401, so an installation that turned
  OIDC on lost its break-glass administrator whenever the provider was
  unreachable. Both kinds are accepted now, and each is checked by its own rules
  alone, chosen by what the token says it is: a token signed with an HMAC and
  naming no issuer is a local one, checked against `JWT_SECRET` exactly as
  before; one signed with a public key is an ID token, checked against the
  provider's keys, issuer, audience and expiry and signed in as the account
  linked to it, as before; anything else — an HMAC token that names an issuer,
  `alg: none` — is refused unchecked. A token its own rules refuse is not tried
  against the other's, so one signed with `JWT_SECRET` that names the provider
  as its issuer is refused. Without OIDC nothing changes. See *Signing in with
  OIDC* in `docs/integration.md`.

  **Upgrading:** if you turned OIDC on to keep local accounts out, it no longer
  does — every local account whose password works can sign in again, the
  administrator the setup wizard created included. Delete the ones nobody
  should use, and keep one administrator with a strong password held offline
  for the day the provider is down.
- **Saving a decision table adds a version; it no longer rewrites the one you
  opened.** Every save stores the edit as the decision's next version, and a
  stored version is never changed again, so what an instance decided under v3
  can always be read back as v3. A save that changes nothing stores nothing.
  When a version is live, the editor asks whether the new one goes live now or
  is staged beside it. `PUT /api/v1/decisions/{id}` takes `"stage": true` and
  answers with the `id`, `version`, `new_version` and `live` of the version the
  save produced — the id it was sent no longer names the edit.
- **A step with no version uses the decision's live version, not its newest.**
  Saving a version live, or making one live from the editor's Versions, records
  which version is in force, and any stored version can be made live again,
  including an older one (`POST /api/v1/decisions/versions/promote`, designers
  and administrators; `GET /api/v1/decisions/versions` reads a history).
  Business rule tasks and approval tables with no version binding,
  `POST /api/v1/decisions/evaluate` without a version, and decisions required by
  another decision all read the live version; a pinned version still evaluates
  exactly that version. A decision with no live version refuses an unpinned
  evaluation, and says so, rather than guessing the newest.
- **The decision list shows each decision once**, with its live version, a newer
  staged one, and when either last changed. `GET /api/v1/decisions/summaries`
  carries `live_version`, `newest_version`, `last_changed_at` and `hit_policy`,
  takes `q` to search, and its `id`, `name` and `version` are now the live
  version's rather than the newest's. `GET /api/v1/decisions` is unchanged and
  still lists every stored version.
- **Deleting a decision removes one version**, from its version history. The live
  version cannot be deleted while other versions remain — the refusal is a 400
  that says to make another version live first — and deleting a decision's only
  version deletes the decision.
- **Upgrading:** migration 26 creates `decision_releases` and records, for every
  decision, the version that was evaluating before the upgrade — its highest
  version not deleted — as live, so nothing a process decides changes on
  upgrade. It runs in one transaction, and running it again changes nothing.
  The table is part of the database backup; a restore that left it out would
  leave steps with no version binding with nothing to evaluate.

### Fixed

- **A refusal over Connect was answered as a server fault.** The Connect API
  handed on the refusals of the checks every call passes — signing in, the
  role check, the organization check — as errors Connect had not made, and
  Connect sends those as `unknown`, an HTTP 500. A member calling a method only
  an administrator may call was told the server had failed, the error budget
  counted it, and a client retried a call that could never succeed. Each now
  carries the code its REST twin answers with — `permission_denied`,
  `unauthenticated`, `invalid_argument` or `not_found` — and the message is
  redacted as REST redacts it. A service's own refusal still travels in the
  reply's `error` field, as it always has over Connect.
- **An instance's history could show a step before the step that led to it.**
  Everything one step of a process records carries the same time — the moment
  the step began — and nothing recorded the order among those entries, so the
  timeline, the path drawn on the diagram and the OCEL export listed them in
  whatever order the database returned them: the order the rows were stored in,
  which is the order they were written only until something moves a row.
  Rewriting an entry in place (as the reseal after a key rotation does),
  CLUSTER or pg_repack was enough to start a path at the first task instead of
  the start event. Each audit entry is now numbered as it is written, and all
  three read in that order. The business timeline, which re-sorted entries by
  their shared time and so showed a step's last entry below its first, now
  shows the newest first exactly.

  Upgrading: migration 28 adds `audit_logs.seq` and the sequence that numbers
  it. It changes the table's definition only — no row is rewritten, and the
  table is locked for milliseconds. It waits at most two seconds for the table:
  if a long query, transaction or vacuum holds `audit_logs` longer, the upgrade
  stops with that reason rather than hold every audit write behind it, and
  finishes when Metis is started again once that ends. Entries written before
  the upgrade are not numbered, because nothing recorded the order they were
  written in; they keep the order they had.
- **Every case in the OCEL export said it ran version 0 of a process with no
  name.** An instance records only which definition it runs, and the export
  used that as it came: each case carried an empty `definition_key` and a
  `definition_version` of `0`, and was related to no definition. A case of
  version 3 and one of version 4 looked the same to a mining tool, which then
  discovered one model from two different processes. Each case now carries its
  process's key and the version it runs, and is related to that version's
  definition object (`claim:3`), as the export always declared it would be. A
  case whose version has since been deleted carries neither, rather than an
  invented one. A migrated case carries the version it runs now; its
  `instance_migrated` event says which version it came from.
- **The close button of a dialog had no name.** Mantine draws the close button
  of a dialog, a drawer, a notification and an alert as an icon alone, so a
  screen reader announced it as "button" and nothing more — axe's
  `button-name`, rated critical, on every dialog in the app. Three dialogs on
  the webhooks card had been named one at a time. The theme now names every one
  of them, in the interface's language: "Close", or "Tutup" in Indonesian. A
  dialog that names its own close button keeps its name.
- **In dark mode the webhooks card's "Add a webhook" button and message badges
  could not be read.** axe measured the button's white label at 2.99:1 and the
  badges' text at 2.14:1, where AA asks for 4.5:1, and the red "Stop accepting
  legacy signatures now" in the card's dialog at 2.30:1. A button, badge or
  icon given no colour of its own fell back to the dark scheme's lighter blue
  under a label chosen for the light scheme's darker one, and every
  light-variant control kept, in dark mode, the dark text meant for a light
  tint. They now take the theme's filled shade in both schemes and the
  scheme's own text on a tint: 5.02:1, 11.77:1 and 11.75:1 in dark mode, and
  nothing changes in light mode. The same controls read on every other page
  too: across six pages scanned in dark mode, contrast failures fell from 70
  to 31, and the 31 left belong to other components and were there before.
- **The role legend on the Platform access page listed its actions in English
  whatever the interface's language.** In Indonesian, what a designer may do
  read "Proses: Create definition, Promote definition": the area headings were
  translated, and the actions under them, which the server words in English
  from its gates' method names, were not. The catalogues now word every action
  by its method name, all 61 of them in English and Indonesian, and a method
  they do not know yet — a gate added since — keeps the server's words rather
  than showing a blank or a key.
- **A refusal was shown with the server's error class in front of it.** A
  notification read "forbidden: qa-admin is the last administrator of QA Co;
  make somebody else an administrator first", and one refused over the app's
  RPC transport "Failed to save project: [unknown] forbidden: this needs the
  ADMIN role…" — the class the server words a refusal with so that it can
  answer 403, 400 or 404 (`forbidden`, `invalid argument`, `not found`), and
  the RPC code, printed as if they were part of the sentence. Notifications and
  inline errors now show the sentence alone. The class is dropped in one
  place, the shared error formatter, and only from the very start of a
  message, so a sentence that merely uses one of the words keeps it; logs and
  a failed page's "Technical details" keep the whole text.
- **A decision cell could not compare with another column, or with any other
  variable of the decision.** A cell was tested with its own column's value and
  nothing else, so `> minimum` beside a minimum column — or `> credit_limit`, a
  variable the table has no column for — compared with nothing: no error, the
  line just never matched. `!= minimum` matched every case, and a range between
  two columns, `[low..high]`, failed the decision with "cannot compare a number
  with a null". A cell now sees what DMN gives it: its own column's value as
  the implicit subject (`_input`, which no variable can shadow) and every
  variable the decision was evaluated with, by the names the columns read, the
  answers of required decisions included. A word on its own, with no operator,
  is still the word unless it names one of the table's columns: `manager` in an
  approval matrix stays the word even when the process holds a variable called
  manager, and `= manager` asks for the variable. `?` and names with spaces are
  still not part of the FEEL subset. **Upgrading:** a table with such cells
  decides as written from now on, rather than as if the value were missing, and
  a lone word that is another column's name now means that column.
  `docs/upgrading.md` (*Decision cells see the rest of the case*) has a query
  that lists them.
- **The decision editor misread a condition that names another column.** It
  took `minimum` on its own for the word, where the engine reads the minimum
  column, so a table could be refused on save for an overlap that is not there
  (`minimum` and `"minimum"` "both apply when Level is minimum"). Such a cell
  now reads back on hover as "Score is the same as Minimum", and `> minimum` as
  "Score is more than Minimum"; the coverage card says the column is compared
  with Minimum rather than calling the condition unreadable, and suggests Try it
  only when Try it can set what the condition names (it has a box for each of
  the table's conditions, so not for `credit_limit` in `> credit_limit`); a
  line under the grid says a condition can name another; and a cell holding
  `?`, Camunda's name for a condition's own value, which the engine cannot
  read, is marked with what to write instead.
- **A decision condition the engine cannot read was marked for sighted users
  only.** The cell drew a red wavy underline and set `aria-invalid`, which the
  input component replaced with its own, so a screen reader never heard that
  the condition was wrong. It is announced as invalid now.
- **The decision editor told an author to put working conditions in quotes.**
  When the table checks could not read a column (a cell calling a function,
  say) and the column also had a line with `-`, as every new line does, the
  coverage card said the column "has text the engine cannot read without
  quotes": it took the dash for unquoted text. Quoting the cells as told would
  have turned them into plain words. The dash no longer counts, and the card
  says only that it could not check the column.
- **A RabbitMQ broker that took a publish and never confirmed it stalled the
  bridge for good.** The bridge waited for the confirm with no deadline, so
  the task stayed locked and nothing else of its topic was forwarded until the
  server restarted; a *RabbitMQ Publisher* step held a job worker the same
  way. Every publish now waits at most `METIS_RABBITMQ_CONFIRM_TIMEOUT`
  (default `10s`). One not confirmed in time is treated as refused: the bridge
  hands the task back, and the rest of that round unpublished, and publishes
  on a new channel; a step fails and is retried.
- **A channel the broker closed stayed closed until a restart.** The broker
  closes a bridge's channel on the first publish to an exchange that does not
  exist, or that its user may not publish to. The bridge then handed back
  every task at every poll, and creating the exchange changed nothing. It now
  opens a new channel on the same connection at its next round, and dials
  again when the broker drops the connection. A consumer whose channel the
  broker closed, or which the broker cancelled because its queue was deleted,
  stopped without a word and dialled a new connection at once; it now says
  why and consumes again on a new channel, declaring the queue again. Each
  problem is logged at error once, naming the bridge or consumer and giving
  the broker's reason, and at debug while it lasts.
- **A broker that was down was dialled every 5 seconds for as long as it
  stayed down,** by every bridge and consumer of every replica, in step.
  Reconnecting now waits 5 seconds, then 10, 20 and so on up to 5 minutes,
  each wait varied by up to a quarter, and starts from 5 seconds again once a
  connection has lasted. A broker that takes each connection and drops it
  straight away is waited for the same way.
- **A bridge's worker had 30 seconds, time on the queue included.** Past that
  the bridge published the same task again, so a queue that backed up
  multiplied itself. Each bridge now takes `lock_seconds` in
  `METIS_RABBITMQ_BRIDGES`: whole seconds from 30 to 86400, 300 (five minutes)
  when not set. A worker cannot extend the lock, so it has to cover the task's
  time on the queue and in the worker; *The worker's budget is the bridge's
  lock* in `docs/integration.md` says how to size it. Tasks the bridge had
  fetched when the server stopped are handed back at once, rather than when
  their lock runs out.
- **The bell counted unread notifications among the newest thousand only.**
  Somebody with more than a thousand notifications was never told about the
  unread ones older than those, and the list could not reach them either. The
  bell's number is counted on the server now, over every notification the
  person has in the organization they are working in, and it is all the bell
  polls. The list is read when it is opened, twenty at a time and newest
  first, with *Load older notifications* for the rest; marking one or all of
  them read updates the count. For API clients,
  `GET /api/v1/users/me/notifications/unread-count` answers
  `{"unread_count": n}` and `GET /api/v1/users/me/notifications?page=&page_size=`
  answers `{"notifications": [...], "page": {"total", "page", "page_size",
  "has_more"}}`, both for the signed-in person; `GET /api/v1/notifications` is
  unchanged. Upgrading runs migration 29, which builds two indexes on
  `notifications` concurrently, so writes carry on while it runs (a million
  rows took 4.3 seconds here).
- **Authentication errors lost a word to the redactor.** Errors and logs pass
  through a redactor that hides whatever follows a secret's name and a colon,
  so `missing or invalid token: the ID token names no issuer` read
  `missing or invalid token: ***REDACTED*** ID token names no issuer`, and
  `invalid token: no such user` read `invalid token: ***REDACTED*** such user` —
  the first word of every such error, in the log, in the reply a client is shown
  and in stored incidents. It also spent itself on that word: in
  `token: jwt: <a token>` it hid `jwt:` and left the token in clear. What
  follows the colon is now kept only when it reads as the next word of a
  sentence: a space after the colon, a plain word, and more words after it on
  the same line. After a password's, a secret's or a key's name, the word must
  also open the next link of an error chain (`password: bcrypt: …`), because
  such a value can be a plain word with a sentence after it. Anything else is
  redacted as before, including a token or password after `token:`,
  `password=`, in JSON, in a URL's query and in an `Authorization` header.
- **An organization with thousands of projects paid for all of them on every
  call a request made.** Each repository call read the ids of every project
  in the organization again: six times for the dashboard's statistics, five
  for the instance list, nine to complete a task. At 10,000 projects a read
  is about 4ms and 10 MB, so the statistics took 26–201ms and allocated
  55 MB. A request reads the list once now — the ids alone, in one statement
  — and every call in it reuses that: the statistics take 3–6ms and allocate
  under 1 MB. Nothing is kept past the request, so a project created by one
  request is in scope for the next, as before. Reads that span the whole
  organization, such as a person's tasks, still pay for the size of the list
  inside the query; `docs/performance.md` has the numbers.
- **The setup wizard said to sign in when the server needed a restart first.**
  A server started with `DATABASE_URL` but without both secrets runs the whole
  wizard. The wizard writes `config.yaml` and seeds the database the form names,
  while the running server keeps the database and keys it started with until it
  restarts. So the new administrator could be refused, or signed in with a key
  that is thrown away at the restart. The last step now says to restart, and so
  does the log. The code that claimed to swap the database in place, and left the
  setup's connection pool open, is gone.
- **The Users page stopped at a thousand accounts.** An organization with more
  showed a thousand of them and said it was showing all, and the check that
  keeps one administrator, counting from the same list, could refuse to demote
  an administrator while another one existed past the thousandth. Every account
  is listed and counted now.
- **Refusing to change an account named no organization.** "ana is the last
  administrator of ; make somebody else an administrator first" now names the
  organization. For an account another organization shares, the refusal says
  "another organization" rather than naming one the administrator is not in.
- **The Operator role's description promised migrating running instances**,
  which only an administrator may do. It now says what an operator may do:
  resolve incidents, start ad hoc tasks and broadcast signals. The seeded role
  takes the new description on the next start.
- **Refusing to delete a decision that running instances still reach answered
  500.** It was a correct refusal reported as a server fault, spending the error
  budget; it is a 400 now, and names the version.
- **An identity provider that stopped answering could hold the server's boot
  for good.** With `OIDC_ISSUER` set, the server fetches the provider's
  configuration while it starts, and its keys whenever a token names one it
  has not seen, through a client with no deadline. Each request to the provider
  now gives up after 10 seconds: boot goes on without OIDC and says why, and
  a key fetch is retried on the next token that needs it.
- **No process could schedule work in an environment.** An environment's
  database was migrated with the schema migrations but never given what the
  engine's storage writes against: its own tables, and the column defaults it
  leaves to the database. The first job a process there scheduled failed on
  insert (`storm: not-null constraint violated (jobs)`), so no timer, service
  task or retry could run in any environment. Each environment's database now
  gets the same preparation as the main one, whenever the environment starts.
- **An environment is served without a restart.** Creating one, enabling one
  again, or giving one another port or database changed its row and nothing
  else: nothing listened on its port, and a re-pointed one went on reading and
  writing its old database, until every replica was restarted. Every replica
  now checks the environments every 15 seconds and starts, restarts or stops
  them to match. Boot is the first of those checks rather than a path of its
  own, so an environment created while the server runs is opened, migrated and
  served exactly as one that was there when it started — after the main port is
  up, where boot used to open them before it. One that cannot start (its
  database unreachable, its port taken) does not hold up the others, is tried
  again at every check, and is logged once per reason rather than every 15
  seconds. A re-pointed environment is stopped first and started on the new
  database once its old connections have closed, so work in flight finishes
  where it began. The settings page says when a change takes effect instead of
  asking for a restart.
- **A service task set to run a script said it did, and did nothing.** The
  designer offered "Run a script here" on a service task in Expert mode, and the
  engine runs scripts only on script tasks. It skipped the step and moved on as
  though the script had run. The option is gone. **Upgrading:** a definition
  with such a step is now refused at deploy with a 400 that names the step. Move
  its script into a script task; the designer shows the script read-only so it
  can be copied. Versions already deployed run as before, which means the step
  is still skipped.
- **A rollback was undone by the next scheduled change.** Making an older
  version live left in place the changes already scheduled for later, which
  had been planned from the version being rolled back from. The first to
  arrive silently replaced the rollback. A rollback now cancels them, and its
  confirmation says which. Going forward keeps them, as before.
- **A sub-process imported from a BPMN file opened empty**, and saving it from
  the designer dropped the steps it had never shown. The same reader dropped
  the diagram's sizes and an error boundary's code, which made the boundary
  catch every error.
- **A version that failed to load was compared as if it were empty.** The
  make-live confirmation and the migration dialog showed every step as
  removed or added, and the migration dialog built its mapping from that. Both
  now say which version could not be loaded.
- **Installing a connector's document again switched it back on.** An
  administrator who switched a connector off and then fixed its document found
  it running again. Installing over an installed manifest now keeps the switch
  it had; only a new one is installed switched on.
- **An older connector document could be installed over a newer one.** It
  replaced the newer version without a word, taking every step that uses the
  connector back to the older behaviour. A document whose `version` is lower
  than the installed one is now refused with a 400 that names both versions.
  The same version again, which is how a document is fixed, and higher ones
  install as before.
- **An OpenAPI import that failed part way left part of it installed.** The
  operations before the failure stayed installed and the ones after it did
  not, and the error did not say which operation had failed. The operations an
  import generates are now installed in one transaction: if one cannot be
  installed, none are, and the error names it. An operation the importer
  cannot read is still skipped rather than failing the import.
- **An installed connector could not be chosen in the designer, nor connected
  to a project.** Both offer the connector catalogue, and installing a manifest
  never added to it. A step reaches a manifest only through a catalogue entry,
  so an installed connector could not be used by any process unless somebody
  also built a matching template by hand in Expert Mode. Installing now adds
  the entry, with a connection form that asks for what the manifest reads:
  its credentials, its `config_schema`, and any other `{{config.…}}` its
  templates use. Switching a connector off or removing it takes the entry out
  of the catalogue. The steps and connections that use it are kept, fail
  saying the connector was switched off or removed, and work again once it is
  switched back on or installed again. A manifest under a built-in's key leaves
  the built-in's entry alone.

  Upgrading: a manifest installed before this version joins the catalogue the
  next time it is installed; installing the same document again will do. A
  template made by hand under a manifest's key becomes that manifest's entry,
  so its settings are replaced by the ones the manifest reads.
- **"Try it" on a connector step works.** It sent the connector's id where the
  server expected its key, and the step's mappings where it expected a
  connection, so it failed for every connector. It now runs the step once
  against the connection its project saved, with the step's mappings, and shows
  what the step would store (`POST /api/v1/connectors/try-step`, designers and
  administrators). It is real — a Slack step posts — and says so; nothing is
  recorded on any process. Trying a database lookup needs the Query author role,
  as deploying one does.
- **Mappings set on a connector step were ignored.** The designer's "If the
  names differ" tables saved them under names the server never read, so a step
  configured to rename a value did not. The engine now reads `input_mapping` and
  `output_mapping` on a connector step — the same target → source maps a
  decision uses, FEEL included — and with either set, only the listed fields are
  sent or kept, as an HTTP step's mappings have always worked. A definition
  already deployed is unaffected: its mappings move to the new names when it is
  opened in the designer, and take effect when it is next deployed.
- **Headers configured on an HTTP connection were never sent.** The Connectors
  page saves them as text and the connector read only an object, so an
  `Authorization` header typed into the form never left the server. A call that
  succeeded without it will now carry it.
- **A connector step dragged from the designer's palette had no circuit
  breaker and ignored the connection's rate limit.** A limit set with
  `rate_limit_per_minute` on a connection now applies to those steps too, so a
  process that was calling faster than its limit will now be held to it.
- A boolean setting on the connector form is a switch rather than a text box
  that had to be typed "true".

## [0.3.0] - 2026-09-14

A minor rather than a patch, and the largest release so far. It drops every
database engine except PostgreSQL, so read **Removed** before upgrading: an
installation on SQLite, MySQL or SQL Server cannot take this release as it
stands.

It also carries a privilege escalation fix. `PUT /api/v1/decisions/{id}` was
served without an authorization chain, so any authenticated account could
rewrite a decision table — proven on the shipped default configuration, leaving
the table with no rules. Anyone running 0.2.0 has it.

### Security

- **Five endpoints were routed and served without an authorization chain.**
  `MakeEndpoints` builds a struct of endpoints and the wiring then replaces each
  field with a wrapped copy that resolves the tenant and checks the role. A
  field nobody wraps is still routed: it simply reaches the repository with no
  identity and no role check, and nothing fails or logs.

  `PUT /api/v1/decisions/{id}` was the exploitable one. Creating a decision
  needed the designer role and deleting one did too, while rewriting one — the
  most powerful of the three — needed only a login. Proven against a running
  server on the shipped default configuration: the same account was refused a
  create with 401 and allowed an update with 200, leaving the decision table
  with zero rules and zero inputs. A DMN table with no rules matches nothing,
  and a decision point that matches nothing is an incident on every instance
  that reaches it.

  The connector template endpoints (`POST`, `PUT` and `DELETE
  /api/v1/connectors`) were the same shape: any authenticated account could add
  or rewrite what the engine calls out to and with which credentials, while
  creating an *instance* of the same connector already needed an administrator.
  `ExportOCEL` and the self-service password change were unwrapped too, though
  neither was exploitable.

  None of them was ever reachable anonymously — the transport chain still
  demanded a token — which is exactly why they survived: they pass any "is it
  behind a login?" check. Two further things hid them. `ExportOCEL` failed
  silently, answering 200 with an empty log on a project holding 105 events.
  And under `METIS_FEATURE_STRICT_TENANT_SCOPE` the unwrapped `UpdateDecision`
  returns 404 rather than 200, so the strict-scope soak masks the escalation
  instead of revealing it.

  A test now reads the source and fails on any declared endpoint with no chain,
  because hand-auditing this once is what let four of them ship.

- **The live event stream carried every organization's process variables to
  every signed-in browser.** The SSE client registry was a flat set with no
  record of who was listening, and a process event carries the instance's
  variables — an amount, an applicant's name, an approval decision. So anybody
  with the stream open received all of it, from every tenant, as it happened.
  Confirmed against the running handler before it was changed.

  Events are scoped now, by organization and by environment, compared for
  equality. There is no "unscoped means everybody": an event whose audience
  cannot be worked out reaches nobody, and the unscoped broadcast has been
  removed from the API so delivering to everyone is a compile error rather than
  an omission. The scope comes from the token and from the port a connection
  arrived on, never from anything a caller sends, and it travels with the event
  across the replica bus — a replica reading one back has no request context to
  recompute it from.


- **Connector credentials were returned to the browser and stored in clear
  text.** A connector instance's configuration holds whatever it needs to
  authenticate — a bearer token, an SMTP password, a signing secret — and the
  API returned that map verbatim. Opening the Connectors page put every
  third-party credential an organization had into the response and the browser's
  developer tools, and the column was plain JSON, so a database backup or a read
  replica carried them too.

  Secrets are now replaced with a placeholder at the API boundary and the column
  is encrypted at rest. Editing an unrelated field keeps the stored credential
  rather than overwriting it with the placeholder, clearing one is still
  possible, and the placeholder can never itself become a stored value. The
  executor is unaffected: it reads instances through the service, not the API.
  Existing rows are read as they are and re-encrypted on their next write, so no
  migration is needed.

- **A task could be completed by somebody who was not holding it.** The task
  endpoints took the acting user from a `user_id` field in the request body and
  the service then checked *that name* against the assignee. So any signed-in
  member of an organization could complete, claim or delegate a colleague's task
  by naming the colleague, and the audit trail recorded the colleague as having
  done it. In an engine that runs approvals and payments, that is impersonation
  with a forged record attached.

  The actor now comes from the verified token and any `user_id` on the wire is
  ignored. Handing a task to somebody else is still possible, and still a
  parameter, but only for the person holding it or an administrator. Proven end
  to end through the real HTTP chain.

- **The embedded UI is served with security headers.** A Content-Security-Policy
  written for exactly what the app loads, plus `X-Frame-Options`,
  `Referrer-Policy` and `X-Content-Type-Options`. There were none, on a UI whose
  session token lives in `localStorage`.

### Removed

- **PostgreSQL is the only supported database engine.** SQLite, MySQL and SQL
  Server are gone. An installation running one of them cannot upgrade to this
  release; move the data to PostgreSQL first.

  A config naming a removed driver is now an error at the point of opening. It
  used to fall back to SQLite for anything it did not recognise, which meant
  such a config would open a fresh empty file beside the real database and
  start serving from it — indistinguishable, to whoever restarted the service,
  from total data loss.

  One engine is also what makes the rest of this release checkable: a
  constraint has one spelling, and every test runs against what production
  runs.

### Added

- **The instance list filters in the database, so a project's failures are
  reachable.** The status filter narrowed the twenty-five rows already in the
  browser. A project with 500,000 instances and twelve failures therefore
  offered no way to reach those twelve and no hint that they existed — the list
  simply looked healthy, which is the one wrong answer this page must never
  give.

  `ListInstances` takes a state, a process and "needs attention", applied in
  SQL, and returns counts for the whole project beside the page. So "12 need
  attention" stays true while twenty-five completed runs are on screen, and the
  number is also the control that reaches them. A status it does not recognise
  is refused rather than dropped: dropping it answers "show me everything that
  failed" with every instance in the project.

  "Needs attention" is a separate axis from status because status cannot
  express it. A job that exhausts its retries raises an incident and stops, and
  the instance stays `active` — correctly, it has not failed, it is waiting for
  somebody. Nothing in the engine writes a failed status, so a list that looked
  for one would mark nothing, for ever.

  Two composite indexes come with it, built `CONCURRENTLY` so the upgrade does
  not hold a lock on the busiest table in the system while it runs.

- **A BPMN file exported from here now opens in other BPMN tools, and one
  imported from them keeps its layout.** Export wrote a `<definitions>` element
  with no namespace on it and no diagram interchange section at all. That is
  well-formed XML and this parser read it back, which is why the round trip
  looked healthy — but elements are resolved by namespace and bpmn-js needs a
  diagram to render anything, so every file this engine produced was a file only
  this engine could open. Import had the mirror problem: it read no geometry at
  all, so a diagram drawn in Camunda Modeler arrived with every shape at the
  origin and its author's layout was gone for good.

  Both directions carry the diagram now: shape bounds, whether a sub-process is
  drawn expanded, and the bends of every connector. A definition that was never
  drawn — created over the API, or by a test — is laid out in a row on the way
  out rather than stacked at the origin, so the file still opens legibly. The
  geometry has a field everywhere it has to survive: the node entity, the
  database model, the protobuf, and the designer's save request. That last one
  matters most, because without it the act that flattened an imported diagram
  was saving it.

- **Export stopped silently dropping parts of the process.** There was no case
  for a sub-process, so exporting a process containing one produced a valid file
  with the sub-process and every node inside it missing — and reported success.
  Pools, lanes, escalation and compensation throw events, and the terminate
  marker on an end event went the same way. Import gained the elements it could
  not read at all: `adHocSubProcess`, and escalation, compensation and
  conditional event definitions.

- **The attributes that decide what a process does now survive a round trip.** A
  gateway's `default` flow, a call activity's `calledElement`, a boundary event's
  `cancelActivity` and multi-instance loop characteristics were all dropped. The
  default flow is the one to notice: this engine refuses to guess at a decision
  point, so a gateway that had a default before an import raised an incident
  after it. External-task topics, assignees and form keys are written in the
  Camunda namespace, so a process exported from here is deployable by the engine
  most of these diagrams come from.

- **Conditional events.** A step can wait until something becomes true of the
  process's own data — "carry on once the total is over the limit" — with no
  clock and no inbound message. The condition is read when the token arrives, so
  one that already holds does not wait at all, and again every time the instance
  advances, because the only thing that can make it true is another part of the
  same process changing a variable. It is authorable in the designer and it
  round-trips through BPMN XML.

- **An ad-hoc sub-process can be built in the designer.** The engine has run
  these for a while — a group of steps a person drives in whatever order the
  work needs, until a completion condition says it is finished — but nothing in
  the designer could produce one, so the only way to get one was to import a
  file that already had one. A sub-process has a property panel now, and it
  refuses the two configurations that cannot work: an ad-hoc group with nothing
  in it, and one that is also event-triggered.

- **A project's history exports as an OCEL 2.0 event log**, at
  `GET /api/v1/projects/{id}/ocel`. The audit trail was already a complete record
  of what happened; what it was not was portable, so reading it meant using this
  application. OCEL 2.0 is the current standard for object-centric event data and
  is read by ProM, pm4py and the commercial mining tools. The activity is the
  node's name rather than the audit entry's kind, because a log whose every event
  is `node_reached` discovers a model with four boxes in it however large the
  process is. Instances relate to a definition *and its version*, so two versions
  are not mined as one. Process variables are **not** included unless
  `?include_variables=true` is asked for: an audit entry's data is the instance's
  business facts, and mining a control-flow model needs none of them.

- **A new version of a process no longer takes over the moment it is deployed.**
  Deploying used to make the new version live immediately, because "live" meant
  "the highest version number" and there was no way to say anything else. It is
  a choice now: promote it and let the old version drain — it keeps running the
  instances it has and takes nothing new until the last one finishes — or stage
  it and leave the old one live, or schedule the change for a chosen moment.

  Running instances are never moved. An instance finishes on the graph it
  started with, which is the only property an edit cannot break.

- **A project can have several environments, each with its own database and its
  own port.** Development, staging and production are configured from the UI and
  served on the same server. What one holds is absent from another rather than
  filtered out of it. Which runtime a request belongs to is decided by the port
  it arrived on, never by a header or a body — an environment a caller could
  name is one a staging user could set to production.

  A new environment is served from the next restart, which the settings page
  says.

- **Running instances can be moved onto another version, with a preview.** The
  supported way to change version is still to promote and drain; this is for the
  case drain cannot serve — work in flight on a version that must not continue.
  It shows what would move and where before it moves anything, refuses a mapping
  that would leave a task somewhere the new version has no node for, and is
  administrative, because every other action on that page decides what future
  instances do and this one rewrites instances that have already started.

- **The people who run Metis and the people a process assigns work to are now
  separate.** One table held both, so one role list served both and giving
  somebody a task inbox meant creating them an account on the platform.
  Participants belong to a project, have no roles, and arrive in bulk — from a
  CSV upload, an HTTP endpoint, or a PostgreSQL query, optionally on a schedule.
  An import is additive: somebody absent from the file is left alone rather than
  deactivated.

  Somebody can also be removed from a project's directory. The removal is
  reversible — importing a directory that names them again brings back the same
  person with their teams — and their open tasks stay where they are, because a
  task names its assignee rather than pointing at them.


- **The interface can be shown in another language.** There was no
  internationalization layer at all; every string was hardcoded English. There
  is now a small, tested one: interpolation and plurals, with plural categories
  taken from `Intl.PluralRules` so a language with four of them is handled by
  the platform rather than by a rule written here. English ships with the app
  and every other catalogue is fetched only when chosen, so a language nobody
  selects costs nothing at first paint. A missing key shows the key rather than
  falling back to English, which is what keeps a gap visible.

  **The shell is translated; the pages are not yet.** Navigation, the language
  menu and the offline and update messages go through it — the rest is still
  hardcoded English, which is the large majority of the strings. The machinery
  is proven by a second language that is not a copy of English, and
  `ui/src/i18n/README.md` states the convention and what remains.

- **Tasks can be completed and claimed offline.** They are kept on the device
  and sent when the connection returns. The idempotency key is generated when
  the button is pressed rather than when the request is sent, so a flush that
  succeeds on the server but loses the answer replays instead of completing the
  task twice. A queued action says "Saved on this device", never "Task
  completed". If the server refuses one on arrival — the task was claimed by
  somebody else while the phone was in a pocket — the person is told in a
  notification that does not disappear, and the entry is dropped rather than
  retried forever. Only completing and claiming queue; a write with wider
  consequences still fails outright.

  Offline *reading* is still limited to the application shell: the task list
  comes over Connect RPC, which is a POST, and the worker's cache is
  deliberately GET-only. `ui/src/pwa/README.md` says so and names the fix.

- **The task inbox says what a task is about.** Its widest column showed the
  first eight characters of the process instance's identifier — and those
  identifiers are time-ordered, so every approval created in the same period
  showed the same eight characters. It named nothing, and there was no way to
  tell one row from another. Rows now carry the description the process was
  started with ("Expense of GBP 1,750"), with a short reference code taken from
  the *end* of the identifier, where the characters actually differ. The same
  fix covers the All Tasks list, and a gateway's fallback badge on the canvas
  now says it has one rather than printing part of a flow's identifier.

- **A project is chosen for you.** Signing in left none selected, so the first
  thing after entering a password was "Choose a project to continue" — on every
  screen, every session, even for somebody who belongs to exactly one. The app
  now keeps whatever is already selected, falls back to the first available when
  there is nothing selected or the stored one has gone (deleted, or access
  withdrawn), and only asks when there is genuinely nothing to pick. The empty
  state says that instead of telling people to choose from a header with nothing
  in it.

- **The sample data is a working demo.** `./scripts/dev.sh --sample` created
  none of the groups its own approvals are offered to, so every seeded task sat
  unclaimed in a queue with no members: the inbox — the screen the demo most
  needs to show — was empty on a fresh install, while the script's own summary
  promised approvals waiting in it. It now creates the three groups, a person in
  each, and puts the admin in all of them. It also starts the supplier check,
  which fails on purpose, so the incident inbox has something in it too; the
  summary says the retries have to run out first rather than sending you to look
  at nothing.

- **Runbooks.** [`docs/runbooks.md`](docs/runbooks.md) covers every alerting
  rule plus the four incidents that were not written down: a stuck instance, a
  poison job, an expired connector credential and a database failover. Each
  entry gives the query to run rather than a description of one, and every
  destructive step is preceded by the `SELECT` that shows what it will touch.

- **PostgreSQL guidance.** [`docs/postgresql.md`](docs/postgresql.md): pool
  sizing against the in-flight limit, the three server timeouts that bound
  failures Metis cannot bound from outside (`statement_timeout`,
  `idle_in_transaction_session_timeout`, `lock_timeout`), what to watch, and a
  worked production secret.

- **Missing migrations are visible.** Schema drift is published as
  `metis_schema_drift_items` and alerted on by `MetisSchemaDrift`, with unit
  tests proving the rule fires and stays quiet. It was previously a log line
  only, on a failure that is silent by construction — `/readyz` only pings the
  database, so a feature returning 500 on every request never paged anybody.
  `METIS_REFUSE_SCHEMA_DRIFT=true` turns it into a refusal to start.

- **The supply chain is attestable.** The release now publishes a software bill
  of materials and a maximum-detail provenance attestation, and signs the image
  with cosign keyless — so there is no long-lived signing key to leak. CI scans
  the built image for critical vulnerabilities, and Dependabot proposes updates
  weekly rather than leaving them to be discovered during an incident.

- **The latency targets are measured on the database people deploy.** The SLO
  suite ran in a job with no DSN, so it measured SQLite; it now runs against
  PostgreSQL in the dialects job. The load test — a hundred thousand instances —
  had never run at all, and now runs weekly and on demand.

- **Job throughput is configurable, and a burst drains.** Five workers on a
  fixed two-second poll, claiming at most five jobs a tick, capped a replica at
  roughly 2.5 jobs a second regardless of the machine — and a burst of a
  thousand timers trickled out at that rate with the pool idle in between. The
  sizing is now `METIS_JOB_WORKERS`, `METIS_JOB_POLL_INTERVAL` and
  `METIS_JOB_LEASE`, the worker keeps claiming while rounds come back full, and
  the claim query is ordered oldest-due-first over a new composite index rather
  than returning whatever the database found convenient.

- **The connection pool is sized.** Only SQLite was ever configured. PostgreSQL,
  MySQL and SQL Server ran on `database/sql`'s defaults — unlimited open
  connections and two idle — so a burst could open more than PostgreSQL's
  default `max_connections` and fail every caller at once, while a steady load
  reconnected between bursts for no reason. See `METIS_DB_*` in the README.

- **Deployed process definitions are cached.** A definition is immutable once
  deployed but was read from the database and decoded on every job, every
  message, every timer and twice per task completion — each read a row whose
  node and flow columns are large JSON documents. The cache is bounded, evicts
  least-recently-used, drops on deletion, and is keyed by tenant so a cached
  copy cannot cross an organization boundary.

### Fixed

- **The RabbitMQ connector reported messages as sent that the broker never
  received.** Filling in a URL and a queue — the configuration the connector's
  own schema advertises as "Queue (Direct Publish)" — published to the default
  exchange with an *empty* routing key, which routes to nothing. The message was
  discarded, the service task returned `{"status": "published"}`, the token
  advanced, and the audit trail recorded a message that was sent. The fallback
  written to catch this was unreachable: it ran only when the publish returned an
  error, and an AMQP publish is fire-and-forget, so it never does.

  The queue is now used as the routing key it always was on the default
  exchange. Beyond that, publishes wait for a **publisher confirm** and are sent
  **mandatory**, so a broker that rejects a message, a connection that drops
  mid-publish, and a message nothing is bound to receive are all failures now
  rather than silent successes — which is what lets the retry and the incident
  do their jobs. This is a deliberate behaviour change: a publish that used to
  "succeed" into the void now fails and says why.

  Found by pointing the connector at a real broker for the first time. The suite
  is `tests/connector/broker_test.go`, gated on `METIS_TEST_RABBITMQ_URL`, with
  the service added to CI — the build fails on any skipped test, so the gate
  cannot quietly stop running.

- **The SMTP connector is tested against something that speaks SMTP.** Nothing
  proved an email was ever handed over or what was in it, so the envelope and the
  message could have been wrong in any way and the suite would have been green.
  `tests/connector/smtp_test.go` runs an in-process server and asserts the
  envelope sender, the recipient, the subject header and the body. It needs no
  broker and no gating, so it always runs.

- **A catch event with nothing to wait for hung the instance in silence.** The
  handler returned success while leaving the token where it was, so nothing in
  the system would ever move it: no incident, no log line, and the only symptom
  was a process that stopped. A catch event exists to wait for something, so one
  that names nothing to wait for is a modelling error, and it is refused by name
  now. The same branch handed a *condition* to the timer service as though the
  condition were a duration, which is what conditional events replace.

- **A user's inbox ignored the paging it was asked for.**
  `GET /api/v1/tasks/assignee/{assignee}` declared `page` and `page_size` and
  the endpoint handed them to `ListTasksByAssigneePaged`, but the decoder read
  only the path — so the listing most likely to outgrow one page answered its
  first and nothing could ask for the second. The same omission as the instance
  listing below, in the place it costs most.

- **The instance listing ignored the paging it was asked for.**
  `GET /api/v1/instances` declared `page` and `page_size`, and the query behind
  it ordered and windowed correctly — but the HTTP decoder read only
  `project_id`, so the parameters never reached the endpoint. Every caller got
  the first page at the server default, and a project with more instances than
  that page holds had no way to reach the rest. The decoder now reads them, as
  the task listing's already did.

### Added

- **`GET /api/v1/tasks?instance_id=` filters tasks to one process instance.**
  "What is this run waiting on" previously had no answer: the listing took a
  project and nothing else, so a client holding an instance id had to page the
  whole project and match, which worked only while the task it wanted was still
  on a reachable page. The filter is tenant-scoped like the other request-driven
  reads, so an id from another organization finds nothing rather than somebody
  else's work. It takes precedence over `project_id`, which an instance already
  implies, and a malformed one is refused rather than quietly widening the
  listing to the project.

- **Task responses carry the node's type.** Every task named its node by id
  alone, so a client could not tell a user task from a manual task from the
  node — only from `Task.Type`, and only by knowing that `Node.Type`, the
  obvious place, was never filled in. The type is on the task row already.

  `Node.Name` is deliberately still empty: `UpdateTask` can rename a task, after
  which its name is no longer the diagram's label for that node, and filling the
  field from it would hand callers the newer of the two with no way to tell.
  `Task.Name` is the label to display.

### Changed

- **Soft deletion is declared in the schema rather than remembered at each
  query.** Every read of a table that soft-deletes now carries `deleted_at IS
  NULL` because the model says so, not because the query did. One consequence is
  worth knowing before adding a table: a unique key on such a table covers only
  the live rows by default, so the value frees up when a row is removed. That is
  right for a connector key and wrong for a version number, an idempotency key or
  a participant's username, where reissuing the value would let a second subject
  inherit the first one's history — those declare that they cover the deleted
  rows too, and say on the line above why.

  A schema that has drifted from the model is reported at startup rather than
  altered. Existing tables belong to the numbered migrations; two things deciding
  the shape of one table means the one that ran last wins.


- **The Go SDK moved to its own repository.** It was already its own module —
  a client for an HTTP API has no business making consumers inherit GORM, goja,
  RabbitMQ and OpenTelemetry — and it is now published from
  [gsoultan/metis-sdk](https://github.com/gsoultan/metis-sdk), so it versions
  independently of the engine it talks to and its own CI fails the build if
  `go.mod` ever grows a `require` block.

  For anyone importing it, the package name and every exported symbol are
  unchanged; only the path moves:

  ```go
  github.com/gsoultan/metis/sdk  →  github.com/gsoultan/metis-sdk
  ```

  There is no fallback for this one — a nested module path cannot redirect — so
  it is an edit to make now rather than one with an expiry.
  [`docs/upgrading.md`](docs/upgrading.md) says so alongside the other renames.

### Fixed

- **The UI was served uncompressed and uncacheable.** The embedded assets went
  out through a bare file server: no compression and no `Cache-Control`, and the
  image has no reverse proxy to add either. A first paint was about 1.25 MB on
  the wire where the same bytes gzip to about 330 kB, and every reload refetched
  the whole application. Assets are now compressed once at startup, hashed
  bundles are immutable for a year, the shell revalidates, and conditional
  requests get a 304.

- **A corrupt config file booted the server onto an empty database.** An
  unreadable `config.yaml` was a warning, then the server fell back to the
  environment — and with no `DATABASE_URL` set, that meant creating a *fresh,
  empty SQLite file* and serving from it. The process passed its own readiness
  probe while every list in the product was empty and every write went somewhere
  nobody would look. It now refuses to start and says which file it could not
  read. Unknown keys are refused too: `databse:` used to parse cleanly as "no
  database configured".

- **Every deploy froze in-flight jobs for five minutes.** Shutdown cancelled the
  worker's context and returned. Anything already running was abandoned, and its
  final status write rode that cancelled context and failed — so the row stayed
  marked running, holding this worker's lock, until the lease expired. The
  shipped manifest uses a Recreate strategy, so this happened on every rollout.
  The worker now stops claiming and waits for what it holds
  (`METIS_SHUTDOWN_DRAIN`, 20s), and the status write is made on a context that
  survives the cancellation.

- **Every authenticated request cost about six queries before it started.**
  Validating a token read the account twice — once for the credential cutoff and
  once to build the caller — and each read preloaded the user's organizations
  and projects. One cached read now serves both. The lifetime is five seconds by
  default and deliberately not longer: the cached value carries the cutoff that
  ends sessions, so a stale entry would extend a compromised one. Password, role
  and membership changes drop the entry immediately, which the existing
  password-change tests prove by failing without it.

- **The interface failed WCAG AA on every screen.** Secondary text measured
  3.15:1 against the page background where AA asks for 4.5:1 — Mantine's default
  grey, chosen against pure white, on a page that is slightly grey. Badges and
  filled buttons were short too, and the shell emitted two `banner` landmarks
  and two `navigation` landmarks, one nested inside the other, so a screen
  reader offered indistinguishable duplicates and lost the ability to jump to
  the header. Section headings jumped from `h1` to `h4` or `h5`, breaking the
  outline people navigate by.

  Measured with axe across eleven pages: 12 to 33 violations each before, zero
  after. The colour values are asserted by a unit test against the same surfaces
  they are used on, so a future palette change fails a test rather than shipping.

- **The signed-webhook feature returned 500 on every installation.** Its two
  tables were declared by models and given a repository, but no migration
  created them, so every install newer than the versioning baseline answered the
  feature's endpoints with "no such table". `/readyz` only pings the database,
  so nothing ever paged. Migration 12 creates them.

- **The designer deployed processes that could not run.** Three separate ways,
  each silent: labelling a gateway path deployed the label as the path's
  *condition*, so a path captioned "Yes" carried the unbound condition `Yes` and
  was never taken; a "call a web address" step wrote its address and its
  external topic under names nothing reads, so the step deployed and did
  nothing at all; and the checks that would have caught an undecidable gateway
  lived in a module nothing imported, while the Deploy button consulted a much
  weaker one. Deploy is now held on a gateway whose paths carry no conditions
  and no fallback, and every message names the step and says what to do.

- **Unsaved work in the designer was thrown away.** The canvas autosaved to the
  browser every few seconds and never read it back, while the header said "last
  saved" — so a closed tab lost everything since the last *deploy*, which was
  the only way to save. The draft is offered back on open, Ctrl-S keeps it
  rather than publishing, and deploying clears it.

- **An outbound reply could exhaust the server's memory.** Service tasks and
  connectors read a whole HTTP response into memory with no ceiling, and the URL
  comes from a user-authored definition. Replies are now bounded and an
  oversized one is refused rather than truncated.

- **The expression cache stopped caching instead of evicting.** Past 4096
  distinct expressions nothing new was ever remembered again, so one tenant
  deploying that many conditions turned parsing back on for the whole
  installation, permanently and silently. It evicts least-recently-used now.

- **The decision editor had a dead end for a first-time author.** A new result
  column is created without a process variable, which is an error that disables
  Save — and the only control that fixed it was hidden behind Advanced → Expert.
  The variable is always visible now and fills itself in from the column
  heading. Saving also keeps you in the editor rather than returning to the
  list, so the try-fix-try loop is possible, and a trial run that matched
  nothing is no longer reported under a green tick.


- **Asking for something that is not there returned 500.** A well-formed
  identifier naming nothing reached GORM, came back as `ErrRecordNotFound`, and
  the HTTP encoder turns anything it does not recognise into a server error. So
  following a bookmark to a deleted instance, or asking for a task that had been
  completed and cleaned up, spent the roadmap's 0.1% 5xx budget and would page
  whoever is on call for a request the server had answered correctly.

  Measured: six of nine read endpoints did this. They return 404 now, and a
  caller can tell an empty answer from a missing one.

  This is the sibling of the malformed-identifier fix, which turned a caller's
  typo from a 500 into a 400. Absent and malformed are both the caller's
  business, and neither is the server failing.


## [0.2.0] - 2026-09-04

A minor rather than a patch because it changes which topologies are supported:
rate limits are now enforced across replicas, so raising the replica count is a
decision to make rather than something the product forbids. Circuit breakers
remain per-process, deliberately, and `docs/recovery.md` §2.1 says what that
costs.

### Added

- **Rate limits are enforced across replicas rather than per process.** Held in
  memory, N replicas each admitted the whole limit, so the installation admitted
  N times what was configured and a partner's per-minute quota was spent N times
  over. That was the specific cost that made a single replica the supported
  topology.

  Replicas now count locally and exchange totals every five seconds through a
  `shared_counters` table. The trade is a **bounded overshoot rather than an
  exact limit** — between exchanges a replica does not know what the others have
  counted, so up to one interval's worth per replica can slip through, roughly a
  twelfth of a per-minute limit. Reading a shared counter on every request would
  put a database round trip on the hottest path in the product, which would cost
  more than the limit protects.

  Measured across SQLite, PostgreSQL and MySQL: two replicas splitting one
  client's traffic admit 12 requests against a limit of 10, where before they
  admitted 20.

  **Circuit breakers remain per-process, deliberately.** They open on
  *consecutive* failures rather than on a rate — a downstream failing one call in
  ten is flaky, not down — and sharing a count would turn that back into a rate.

### Fixed

- **Feature flags are read at startup**, so the log states which are not at
  their default. They resolved lazily on first use, and their only two uses are
  deep in request paths, so an installation where nothing went wrong never
  logged what it had been configured with — and an operator turning on the
  strict tenant scope could not tell success from a mistyped variable name.


### Security

- **UI dependencies are audited in CI.** The Go side has had `govulncheck` from
  the beginning and the UI side had nothing. A first run reported 23 advisories,
  thirteen of them high — and every one was fixable within its existing range,
  which is the point: they were not unfixable, nobody had looked. Most were
  build-time (eslint, babel, vite) rather than shipped code, which lowers the
  severity and not the argument, since a compromised build tool ships
  compromised assets.

### Added

- **A security policy** ([`SECURITY.md`](SECURITY.md)). This repository is
  public and had no private way to report a vulnerability, so a finder's only
  option was an issue — which is a disclosure. It also states what counts as
  untrusted input, which deliberate decisions look alarming and are not, and
  what has already been audited.


## [0.1.4] - 2026-09-04

Two security fixes, both found by auditing rather than reported. The first is
the most serious this project has had: **upgrade past 0.1.3 if you accept
process definitions from anyone you would not give an approver's session to.**

### Security

- **A process definition could run JavaScript in the browser of whoever opened
  its task.** A user task's `form_definition` is a property of a node in a
  deployed definition, and its fields carry `logic.hiddenIf`,
  `logic.disabledIf`, `{{ … }}` defaults and a `validation.customJs` rule. All
  four were handed to `new Function` inside a `with` block and executed.

  The victim is normally an approver — by the nature of approval, someone with
  more authority than whoever modelled the form — and the code ran in their
  session, where the auth store and its token are reachable. Demonstrated
  against the previous build: a `hiddenIf` of
  `(globalThis.x = token, false)` read the session token, and the form rendered
  as though nothing had happened.

  The server has refused authored JavaScript in gateway conditions by default
  since FEEL landed, for exactly this reason. The browser is not a safer place
  to run it; it is where the session is.

  Form logic now goes through a bounded evaluator that can express comparisons,
  boolean logic and arithmetic over `data` and `vars`, and cannot express a
  function call, a property outside those two objects, an assignment, or any
  route to a global. A rule it cannot parse is refused and treated as false —
  the field stays visible and editable — rather than falling back to something
  that can run it. A test fails the build if `new Function` or `eval` reappears
  anywhere in the UI.

  **A `customJs` rule that is a comparison keeps working. One that is a program
  does not**, and the browser console says which rule was refused.


### Security

- **A connector's credentials could be written into an incident in plaintext.**
  A failed connector call carries the URL it was calling, and Go's `*url.Error`
  includes the query string — so a manifest that passes its API key as a query
  parameter, which many APIs require and which manifests are built to template,
  wrote that key into the incident table and the log on every connection
  failure. Incidents are kept and shown in the UI.

  The job service now redacts before storing or logging. The redactor already
  existed, already had patterns for `api_key=` and for URL userinfo, and was
  already applied to transport responses and setup — it was simply not called on
  the one path where a connector error becomes durable.


## [0.1.3] - 2026-09-03

Both entries below were found reviewing this session's own changes rather than
by a report — the setup one is a defect introduced by the secret validation in
0.1.2, and it is worth upgrading past.

### Fixed

- **The setup wizard could write a configuration the server refused to start
  with.** It applied a weaker rule than startup — sixteen characters for the
  encryption key, and nothing at all for the JWT secret beyond being present —
  so a wizard run could report success, save the config, and leave an
  installation that never came back after its first restart. Configured
  successfully and permanently unable to boot is a worse outcome than the weak
  secret the check was meant to prevent.

  Both paths now share one rule, and the wizard applies it *before* anything is
  encrypted with the key — which is the only moment the key can still be
  changed freely. `METIS_ALLOW_WEAK_SECRETS` is honoured in both places, so they
  cannot disagree in the other direction either.

- **Publishing an SSE event no longer starts a goroutine per event.** Fine while
  the database keeps up and unbounded when it does not: measured, five thousand
  events against a slow bus produced five thousand goroutines, each holding a
  payload and a pending write. The conditions that make a database slow are the
  conditions that make an engine busy, so it arrived when there was least room
  for it. Events now go through a bounded queue drained by a small pool, and
  what does not fit is dropped and counted — the same trade the local delivery
  already makes for a slow browser, and reported in the log rather than silently.


## [0.1.2] - 2026-09-03

### Security

- **Changing a password now ends every existing session.** It did not. The old
  password stopped working while every token minted with it stayed valid for the
  rest of its 24-hour life — so somebody changing their password *because they
  believed they were compromised* achieved nothing against the attacker already
  holding a session, and was told the change succeeded. Confirmed against the
  previous build: a token captured before the change still returned 200
  afterwards.

  Tokens issued before an account's last credential change are refused, for
  both the self-service change and `--reset-password`. The signed-in user is
  signed out too and asked to sign in again — that is the point rather than a
  side effect.

  Accounts that have not changed their password since upgrading are unaffected:
  the migration leaves the cutoff empty rather than filling it in, because
  filling it in would sign out every user on the installation at the moment of
  the upgrade.

### Added

- **The alerting rules are unit-tested.** `promtool check rules` proves the
  PromQL parses, not that it matches anything — a label that does not exist or a
  threshold on the wrong side parses perfectly and stays silent forever. Each
  rule is now asserted to fire on data that should trigger it and stay quiet on
  data that should not.

  Writing those tests found `MetisDown` matching `up{job=~".*metis.*"}`, which
  means an operator whose scrape job is named anything else gets an alert that
  never fires. `MetisMetricsMissing` is the backstop: it keys on a metric only
  Metis exports, so it holds whatever the job is called. **If it fires while
  `MetisDown` is silent, your scrape job is misnamed and `MetisDown` is not
  protecting you.**


## [0.1.1] - 2026-09-02

### Fixed

- **The published image is now `linux/amd64` and `linux/arm64`.** 0.1.0 shipped
  amd64 only, so Graviton and Ampere nodes — ordinary Kubernetes hardware — and
  every Apple Silicon developer had nothing to pull. The Dockerfile
  cross-compiles rather than emulating, so the second architecture costs almost
  nothing to build, and CI now builds it on every merge rather than leaving it
  to be discovered at tag time.

- **The release workflow could not publish at all.** It asked buildx for a
  provenance attestation, which the default `docker` driver cannot produce, so
  0.1.0 tagged and published nothing until the driver was set up. The workflow
  had never run before that tag: a release pipeline is not verified by existing.

## [0.1.0] - 2026-09-02

The first tagged release, and the first published image
(`ghcr.io/gsoultan/metis:0.1.0`).

**0.1.0 rather than 1.0.0, deliberately.** A single engine replica is the
supported topology — HTTP rate limiting and connector rate limits/circuit
breakers still hold per-process state, so with N replicas each of those limits
applies N times over ([`docs/recovery.md` §2.1](docs/recovery.md)). The strict
tenant scope, which makes a query carrying no identity return nothing instead of
everything, ships off pending a staged rollout
([`docs/strict-tenant-scope.md`](docs/strict-tenant-scope.md)). Both are written
down rather than discovered, and both are reasons the HTTP API and the metric
names are not yet being promised as stable.

What that number does *not* mean is untested. Read latency was measured at
500,000 instances and 500,000 tasks across 50 tenants and stayed under 5.2ms
against a 150ms target; the backup and restore procedure was rehearsed end to
end, including reading an encrypted variable back after a `DROP SCHEMA CASCADE`;
and every merge runs the suite against SQLite, PostgreSQL, MySQL and SQL Server,
builds the production image and boots it.

Everything below this heading shipped in it.

### Added

- **Signed-in users can change their own password**, from Profile → Change
  Password (`POST /api/v1/users/me/password`). Previously the only way was
  `--reset-password` from a shell on the server, so every rotation on a running
  installation needed access to the machine — including the administrator
  account the setup wizard creates, which could never be rotated by its owner.

  It asks for the current password, and that is the point rather than a
  formality: without it a stolen session token would be enough to lock the real
  owner out of their own account permanently. Accounts that sign in through
  OIDC are refused — their password lives at the identity provider, and Metis
  holds no hash their login consults, so "changing" it here would report
  success while altering nothing.

- **CI builds the image and boots it.** Nothing built the Dockerfile before,
  though the README calls it the supported artifact. The job now starts the
  built image against a real PostgreSQL with a read-only root filesystem and
  waits on `/readyz` — because the image is distroless, the failures that matter
  (a dynamically linked binary, a missing CA bundle, a moved entrypoint) all
  produce something that builds cleanly and exits on first run.

### Changed

- **GoBPM is now Metis.** The module path is `github.com/gsoultan/metis`, the
  binary and container entrypoint are `metis`, and the repository moved with
  them. Existing installations keep running without reconfiguration: `GOBPM_*`
  environment variables are still read (with a warning naming the replacement),
  an existing `gobpm.db` is still opened, and browser sessions are migrated
  rather than dropped. See [`docs/upgrading.md`](docs/upgrading.md) for what to
  change and when the fallbacks go.

  The one thing that does need editing is the import path, and the Go client's
  package name along with it — `gobpm.NewClient` is now `metis.NewClient`.

  **Metrics and traces are renamed with no fallback.** They are now
  `metis_http_requests_total`, `metis_http_request_duration_seconds`,
  `metis_http_requests_in_flight`, and the OTel service, span and attributes are
  `metis.*`. A dashboard or alert rule still written against `gobpm_` does not
  error — it matches nothing and stops firing, which is harder to notice than a
  break. Grep your alerting rules before upgrading.

  The `Idempotency-Key` sent on outbound service calls still begins with
  `gobpm-`, deliberately and permanently. It is derived fresh on every retry, so
  it is the only thing telling a downstream system that a retry is the request
  it already handled; renaming it would make a job caught mid-retry by the
  upgrade arrive looking new, and charge the card twice.

### Security

- **A weak `ENCRYPTION_KEY` or `JWT_SECRET` is refused at startup.** Both were
  accepted on the single condition of being non-empty, so `JWT_SECRET=secret`
  started a server whose administrator tokens could be forged offline.

  Both must now be at least 32 characters — what `openssl rand -hex 16`
  produces, which is what the documentation has always recommended — and must
  not be one of the placeholders published in this repository. That last check
  matters more than the length one: the evaluation `ENCRYPTION_KEY` in
  `docker-compose.yml` is exactly 32 characters, so it passes every length rule
  while being known to anyone with the repository, and a compose file is the
  easiest thing to carry from an evaluation into production.

  **Upgrading with a weak key is a real possibility, and `ENCRYPTION_KEY` cannot
  simply be rotated** — changing it does not re-encrypt anything, it makes
  existing variables unreadable. `METIS_ALLOW_WEAK_SECRETS=true` starts the
  server anyway, warning on every boot, so the remedy is a planned
  re-encryption rather than an outage.


- **Service tasks could reach internal addresses through a hostname.** The
  egress guard checked IP ranges, but only when a URL literally contained an IP:
  for a hostname `net.ParseIP` returned nil and the checks were skipped
  entirely. A process definition — untrusted input — naming a host whose address
  record pointed at `169.254.169.254` reached the cloud metadata endpoint, and
  one pointing at `127.0.0.1` reached anything bound to loopback. Confirmed
  against the previous code by reading the body of a loopback-only server
  through a public hostname.

  The check now runs on the resolved address immediately before connect, which
  also closes DNS rebinding: there is no second lookup between the check and the
  connection. `100.64.0.0/10` is refused as well — Go's `IsPrivate` does not
  cover it, and several Kubernetes CNIs put internal service networks there.

  A host named in `METIS_HTTP_ALLOWED_HOSTS` still reaches its private address:
  that is what the setting is for.


- **The HTTP rate limiter could be bypassed by setting a header.** The limiter
  keyed its buckets on `X-Forwarded-For` and believed it unconditionally. That
  header is set by the client, so sending a different value on every request
  bought a fresh allowance every time: measured against the previous code, one
  address took 30 requests through a limit of 3, and only stopped because the
  test stopped.

  The header is now consulted only when the request arrived from a peer allowed
  to set it — loopback and private space by default, configurable with
  `METIS_TRUSTED_PROXIES`, and `none` for a directly-exposed server. Anything
  else is charged to the address it actually connected from.

  **If your load balancer sits in public address space, set
  `METIS_TRUSTED_PROXIES` to its range**, or every client behind it will share
  one bucket.


- **`js:` gateway conditions are refused by default.** The JavaScript runtime
  behind them cannot be memory-bounded — a single native call ran for 37s
  against a 200ms budget, allocating throughout — so a default installation was
  one deployed definition away from memory exhaustion. FEEL has evaluated
  conditions natively since the expression layer landed.

  **Upgrading:** a definition still using `js:` will refuse to route, loudly,
  with an error naming the condition. `GET /api/v1/definitions/javascript-conditions`
  lists every affected definition. Set `METIS_FEATURE_JAVASCRIPT_CONDITIONS=true`
  to keep the old behaviour while migrating.

- **Idempotency keys are scoped to the caller.** The cache was keyed on method,
  path and the header value alone. Because clients choose their own keys and
  choose obvious ones, two tenants using the same value shared a cache entry:
  the second was served the first's response body and its own write never ran.
  Keys are now namespaced by tenant and user.

- **A malformed identifier is a 400, not a 500.** Forty-two endpoints returned
  the raw parse error for a bad UUID, which the transport mapped to a server
  error — spending the 0.1% 5xx error budget on client typos and paging whoever
  was on call for requests answered correctly.

### Fixed

- **FEEL's `matches()` was not a regular expression.** It matched literally, so
  a decision table written with `matches(code, "^ERR-[0-9]+$")` did not error
  and did not warn — it answered false for every input and the process took the
  other branch. A rule that never fires is a wrong answer delivered
  confidently, not a missing feature.

  It matched literally to avoid catastrophic backtracking on a pattern taken
  from a deployed definition. That reasoning does not apply to Go, whose
  `regexp` is RE2 and does not backtrack: the textbook `^(a+)+$` case measures
  119µs rather than hanging.

  **Patterns containing no metacharacters behave exactly as before** — Go's
  matching is unanchored, so a literal pattern is still a substring test. A
  definition using a real pattern starts working, which is a behaviour change if
  you were relying on the rule never firing. An uncompilable pattern is now an
  error rather than a silent false.


- **A client retry landing on another replica no longer re-executes the write.**
  Idempotency records were held in the serving process, so a second replica
  found an empty cache and ran the work again — a duplicate business action,
  which is what the header exists to prevent. Records now live in
  `idempotency_records` (migration 8), claimed with a single conditional insert
  so exactly one replica executes and the rest replay its answer. Proven across
  SQLite, PostgreSQL and MySQL.

  This closes the only multi-replica gap that could corrupt data. Four remain
  and are degradations rather than corruption — see `docs/recovery.md` §2.1.

- **The PostgreSQL advisory lock never released.** Advisory locks are
  session-scoped and the locker held a connection *pool*, so the release ran on
  a session that held nothing, reported success, and left the lock held on an
  idle pooled connection. It now pins a session per lock.

- **A job could be claimed and then stranded.** The claim wrote a five-minute
  lease before taking the distributed lock, so a refused lock left a job marked
  running that nobody was running. The lock is now taken first, and released if
  the row race is then lost.

- **The bundle budget was calibrated on the wrong platform.** The same tree
  measures ~2.4 kB larger on Linux than macOS, against a budget with 1.5 kB of
  headroom — so the check passed on a laptop and blocked the release image.

### Added

- **Connector manifests can authenticate with OAuth client credentials.** The
  schema accepted `oauth2_client_credentials` and the runtime then refused it,
  so a manifest could be written, validated and installed and would fail on its
  first call. Tokens are fetched once and reused until shortly before expiry;
  concurrent callers share one fetch rather than each starting their own.

- **A production image.** Three stages (bun builds the UI, Go builds a static
  binary, distroless runs it as non-root on a read-only root filesystem), plus
  a compose file for evaluation. `make docker`, `make docker-run`.

- **`/healthz` reports the running build**, so "which version is this" no longer
  depends on finding a startup log line.

- **Backup and restore scripts** (`scripts/backup.sh`, `scripts/restore.sh`)
  implementing the procedures in `docs/recovery.md`. The backup refuses to run
  without `ENCRYPTION_KEY`; the restore refuses to start until the operator
  confirms the engine is stopped.

- **The strict tenant scope says which path forgot an identity.** It answers an
  unidentified query with nothing rather than an error, which is the right
  contract but made the flag hard to adopt: a background path that forgets to
  mark itself does not fail, it goes quiet, and an operator evaluating it in
  staging had to notice an absence. Each denial now logs the repository method
  and its caller, once per site, so the rollout is reading a list instead.

- **CI now runs every dialect-gated suite, and a guard keeps it that way.**
  `tests/migrations`, `tests/replicas` and `tests/outage` need a real database
  but were absent from the dialects job, so they skipped for want of a DSN,
  reported ok, and were never run against PostgreSQL or MySQL by anything —
  including the conditional-insert claim that had a MySQL-only bug when it
  landed. `tests/ci` now fails when a dialect-gated package is missing from that
  job, so the next one cannot be forgotten silently.

- **Connector contract tests** (`tests/connector/contract_test.go`) — the test
  pyramid's last missing tier. They pin what each connector puts on the wire and
  how it reads what comes back, including that a manifest's error rules decide
  before its success condition, and that the outbound egress policy refuses a
  private address by default.

- **SLO tests** (`tests/slo`). The roadmap's targets now fail a build when
  missed. Measured against PostgreSQL 17: reads p95 11.1ms (target 150ms),
  workflow actions p95 13.8ms (target 500ms), 0.000% 5xx (budget 0.1%),
  170,569 process starts/min (target 10,000/min).

- **Strict-tenant-scope integration coverage** (`tests/strictscope`), entering
  through the real HTTP chain and job worker, so the flag can be turned on in
  staging with evidence behind it. `make strict-scope`.

### Changed

- **The supported topology is a single engine replica**, now stated in
  `docs/recovery.md` §2.1 along with what breaks with two and why. Job claiming,
  migrations, correlation and outbound-call idempotency are already
  replica-safe; rate limiting, the idempotency cache, SSE delivery, connector
  breakers and the AMQP bridge are not.

- The designer's condition builder emits FEEL rather than JavaScript, and shows
  an expression too complex for its three fields instead of silently replacing
  it.
