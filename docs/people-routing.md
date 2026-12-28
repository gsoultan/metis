# Routing approvals by People: a worked example

One HR team serves head office and two branches. A leave request goes to the
requester's manager first, then to HR. Which HR person depends on the request
and on where the requester works. Nobody keeps a team per office: the routing
reads what People already knows.

The files are in [`docs/examples`](examples):

| File | What it is |
| :-- | :-- |
| `leave-request.people.json` | Five person fields and nine people, four of them in the HR team |
| `leave-request.decision.json` | The policy table: which HR office handles a request |
| `leave-request.definition.json` | The process |

`./docs/examples/import.sh` defines the fields, imports the people, then
deploys the table and the process. `tests/people/leave_example_test.go`
deploys the same files and checks every result in this page.

## The people

| Person | Department | Location | Grade | Reports to | Approves leave up to | Team |
| :-- | :-- | :-- | :-- | :-- | --: | :-- |
| fajar | Sales | Branch 2 | Staff | tono | | |
| lusi | Operations | Branch 1 | Staff | dodi | | |
| wati | Operations | Branch 3 | Staff | dodi | | |
| tono | Sales | Branch 2 | Manager | | | |
| dodi | Operations | Branch 1 | Manager | | | |
| budi | HR | HO | Head | | 30 days | HR |
| rina | HR | HO | Supervisor | | 15 days | HR |
| eka | HR | Branch 1 | Staff | | 5 days | HR |
| sari | HR | Branch 2 | Supervisor | | 10 days | HR |

*Location* and *Grade* are choice fields, *Reports to* names a person, and
*Approves leave up to* is a number field.

## The process

```
Leave requested ─► Manager approves ─► approved? ─► Which HR office? ─► HR approves ─► Leave approved
                                           └──────► Leave rejected
```

It starts with `leaveType` (Annual, Sick, Maternity) and `days`. Metis
records who started it as `starter`.

**Manager approves** is offered to the starter's *Reports to*:

```json
"people_match": {
  "where": [{"field": "username", "op": "same_as_starter", "starter_field": "reports_to"}],
  "fallback_group": "HR"
}
```

**Which HR office?** is a decision table between the two approvals. It reads
`leaveType` and `starter.location` and writes `hrLocation`:

| Leave type | Starter's location | HR location |
| :-- | :-- | :-- |
| Maternity | - | HO |
| - | Branch 1 | Branch 1 |
| - | Branch 2 | Branch 2 |
| - | - | HO |

**HR approves** has three rules, tried top to bottom. The first rule that
fits the request and finds somebody chooses.

```json
"people_match": {
  "team": "HR",
  "exclude_deciders": true,
  "fallback_group": "HR",
  "rules": [
    {"name": "Long leave: someone who may approve it",
     "when":  [{"variable": "days", "op": "above", "value": "10"}],
     "where": [{"field": "max_leave_days", "op": "above", "value": "10"}]},
    {"name": "HR at the office the policy names",
     "where": [{"field": "location", "op": "from_variable", "variable": "hrLocation"}]},
    {"name": "Anyone in HR"}
  ]
}
```

- `team` keeps every rule inside HR. Rule 3 names no person condition, so it
  means everyone in the team. It is the catch-all.
- Rule 1 is above rule 2 on purpose: the specific rule must come before the
  general one.
- `from_variable` lets the table between the approvals decide the office.
  The rule decides who in that office approves.
- `exclude_deciders` means whoever approved as manager is never asked again.

## Who gets each request

| Request | Manager step | HR step | Chosen by |
| :-- | :-- | :-- | :-- |
| fajar, Annual, 3 days | tono | sari | rule 2 (Branch 2) |
| fajar, Annual, 14 days | tono | budi, rina | rule 1 (more than 10 days) |
| fajar, Maternity, 5 days | tono | budi, rina | rule 2 (the table says HO) |
| lusi, Annual, 2 days | dodi | eka | rule 2 (Branch 1) |
| wati, Annual, 2 days | dodi | budi, rina | rule 2 (Branch 3 has no HR, so HO) |

When a step lists two people, both see the task in their inbox and either
can claim it. Whoever claims first takes it.

The run's timeline records the choice, for example: *Offered to sari, chosen
by rule 2 (HR at the office the policy names): Location is Branch 2 (from
hrLocation); in HR.* The same entry lists why each rule above the winner chose
nobody.

## Asking before the run gets there

The HR approver is not chosen while the manager decides, or while the table
runs. It is chosen when the run reaches **HR approves**, from People as it is
at that moment.

To try a rule before deploying it, or to see who a request would reach, send
the rule and the request:

```
POST /api/v1/people-match/preview?project_id=…
{
  "match": { …the HR step's people_match… },
  "starter": "fajar",
  "variables": {"leaveType": "Annual", "days": 14, "hrLocation": "Branch 2"}
}
```

```json
{"outcome": {
  "usernames": ["budi", "rina"],
  "rule": "Approves leave up to is above 10; in HR",
  "rule_number": 1,
  "rule_name": "Long leave: someone who may approve it"
}}
```

It takes the Designer role, and it refuses a rule that a deploy would refuse.

For a request already running, ask about the step itself. While fajar's
manager is still deciding:

```
GET /api/v1/instances/{id}/steps/hr-approves/candidates
```

answers the same `match` outcome, read from the run's variables and People as
they are now. The table between the approvals has not run yet, so until it
does `hrLocation` is not set: rule 2 finds nobody, and the answer is rule 3,
anyone in HR. Ask after the table has run, or read the answer as "as of now".

## When People changes

Rules read People when each task is made, so People is the one place to keep
up to date, by hand or with a scheduled sync that maps columns as
`field.<key>`.

- **Someone is promoted or moves office.** Tasks made after the change follow
  the new details. A task already offered stays with the people it was offered
  to, until somebody offers it again (below).
- **Someone leaves HR or the company.** Remove them from the team, or
  deactivate them. New tasks no longer reach them. Their history stays: every
  task they completed, and every timeline entry, still names them.
- **Several projects import the same person.** People belong to the
  organization. A project whose import or sync names somebody another project
  already brought in puts that person on its own list rather than making a
  second record, and sets their person fields. Their home project decides
  their name, email and whether they are active; the import's `notes` list
  where the two disagree. A sync that deactivates the people it stops naming
  only deactivates its own project's people.
- **The requester changes.** The run reads the requester as they were when
  they submitted. Set `starter_details` to `now` to read them as People has
  them when the task is made.

### Positions instead of a field

A project need not define *Reports to* or a title at all. When a person's
position in a unit names whom they report to, a rule reads `reports_to` from
their main position, and `title` from every position they hold now. A person's
work roles read as `roles`: `{"field": "roles", "op": "is", "value":
"Approver"}` offers a step to everyone holding Approver. A project that defined
its own `reports_to` field, as the table above does, keeps reading it.

A directory can keep positions up to date. Map `unit`, `title`, `reports_to`
and `roles` on the participant source, and each sync puts people in the unit
their directory names, as their main position, with that title and manager.
A position or role the directory gave is moved or taken away by the next sync;
one given by hand stays. `POST /api/v1/participant-sources/{id}/people/{username}/sync`
syncs one person now.

### Higher up the chain

`{"field": "username", "op": "same_as_starter", "starter_field": "reports_to",
"levels": 2}` offers a step to the requester's manager's manager, for
example for leave longer than 20 days. To see the chain itself, use
`GET /api/v1/participants/{id}/managers` and `.../reports?depth=all`.

### Leave, and a task nobody takes

- **Someone is on leave.** Mark them away with
  `PUT /api/v1/participants/{id}/away` and an `until`. A rule with
  `"skip_away": true` leaves them out while they are away. When everyone a
  rule finds is away, the next rule is tried, so HR's rule can fall through
  to "anyone in HR".
- **Nobody claims the task.** With `"escalate_after": "PT8H"`, a task still
  unclaimed after eight hours goes to the next rule that finds somebody, and
  after eight more to the one after that. The timeline says each move.

### Offering a task again

A task already made can be offered to whoever its step's rule finds now. The
holder, if any, lets go of it, and the timeline records who it went to and
why. A reason is required.

```sh
curl -X POST "$METIS/api/v1/tasks/$TASK/offer-again" \
  -H "Authorization: Bearer $TOKEN" -d '{"reason": "Rina joined HR Jakarta"}'
```

A step that names its people without a rule is refused with 400. Release it
or hand it over instead.

### Forwarding a task to several people

An administrator can offer an open task to people and units of their choosing,
in place of whoever held it or was offered it. Any of them may then claim it.
Use it when the person a task waits for cannot act, for example because they
resigned, and one hand-over to one person is not enough.

```sh
curl -X POST "$METIS/api/v1/tasks/$TASK/forward" \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"people": ["budi", "citra"], "units": ["Finance"], "reason": "Ana resigned"}'
```

A reason is always required. Every person must be an account of the
organization or an active person of the project, every unit must have somebody
who can take work, and nobody whom separation of duties bars from the step may
be named; one name that fails refuses the whole forward. At most 50 people and
units together. The deviation ledger and the run's history keep who forwarded
it, from whom, to whom and why.

Deactivating someone takes the same choice:
`{"active": false, "work": {"do": "forward", "people": ["budi", "citra"], "units": ["Finance"], "reason": "..."}}`.

The same choice is offered where People changes:

- **Deactivating someone.** `PUT /api/v1/participants/{id}/active` with
  `{"active": false, "work": {"do": "offer_again", "reason": "..."}}` offers each
  task they hold again. A task whose step has no rule is released instead.
  The work moved includes tasks nobody holds that are offered to them and to
  nobody else who can still take them (`offered_only` in
  `GET /api/v1/participants/{id}/held-tasks`). Releasing such a task changes
  nothing, so it stays, with why; hand it over, offer it again or forward it.
- **Taking someone out of a team.** `PUT /api/v1/participants/{id}/groups` takes
  the same `work`. It moves only the tasks they hold that were offered to a
  team they left, and the reply's `team_work` says how many moved and which
  stayed, with why.
- **Moving runs to a new version.** When a migration rebuilds open tasks from
  the new version (`rederive`) and lands one on a step with a rule, the task is
  offered to whoever the rule finds. It is not left offered to nobody.
