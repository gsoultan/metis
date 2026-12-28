// Package pg is the storm-backed repository layer: every repository reads and
// writes through the generated stores under server/repositories/store.
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
	"github.com/rs/zerolog/log"
)

type workflowUserRepository struct {
	conn *db.Conn
	// scope answers whether a project is the caller's. Every read and write
	// that names a project asks it first: a directory holds people's names
	// and addresses, and a project id is no secret.
	scope *conn
}

// NewWorkflowUserRepository returns the storm-backed participant directory.
func NewWorkflowUserRepository(c *db.Conn) contracts.WorkflowUserRepository {
	return &workflowUserRepository{conn: c, scope: &conn{conn: c}}
}

// ListByProject returns a project's participants, excluding those removed.
//
// The deleted_at filter is explicit. GORM applied it automatically and storm
// does not, which is the one behaviour the port cannot carry over silently —
// every read that should hide removed rows has to say so, here and everywhere
// else.
//
// A limit above zero is applied in the query, so asking whether a project has
// anybody reads one row rather than the directory.
//
// No limit means the whole directory, as the contract says — not the store's
// first thousand. A sync deactivating whoever its source stopped naming, and a
// removal checking that somebody is in this project, both act on what this
// returns, and past a thousand people they missed everyone after the window.
func (r *workflowUserRepository) ListByProject(ctx context.Context, projectID uuid.UUID, limit int) ([]entities.WorkflowUser, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	// The id breaks ties so the cursor is a position; a username is unique
	// within a project, so it never has to.
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return nil, err
	}
	query := people.reachable(workflowuser.New()).
		Order(workflowuser.Username.Asc(), workflowuser.ID.Asc())
	var rows []workflowuser.Row
	if limit > 0 {
		rows, err = query.Limit(int64(limit)).All(ctx, ex, nil)
	} else {
		rows, err = everyRow[workflowuser.Row](ctx, ex, query)
	}
	if err != nil {
		return nil, fmt.Errorf("could not list participants: %w", err)
	}

	out := make([]entities.WorkflowUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, people.participant(row))
	}
	if err := placePeople(ctx, ex, people.organization, out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListByProjectPaged returns one page of a project's participants and how
// many there are in all, for a list that says "51–100 of 4,000".
//
// The search runs here rather than in the browser: once the list is paged,
// filtering what the browser holds finds only the people on the page it is
// showing.
func (r *workflowUserRepository) ListByProjectPaged(ctx context.Context, projectID uuid.UUID, search string, p contracts.Pagination) (contracts.Page[entities.WorkflowUser], error) {
	empty := contracts.NewPage([]entities.WorkflowUser{}, 0, p)
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return empty, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return empty, err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return empty, err
	}
	query := people.reachable(workflowuser.New())
	if pattern, ok := containsPattern(search); ok {
		query = query.Any(
			workflowuser.Username.ILike(pattern),
			workflowuser.DisplayName.ILike(pattern),
			workflowuser.Email.ILike(pattern),
		)
	}
	total, err := query.Count(ctx, ex)
	if err != nil {
		return empty, fmt.Errorf("could not count participants: %w", err)
	}
	n := p.Normalize()
	rows, err := query.
		Order(workflowuser.Username.Asc(), workflowuser.ID.Asc()).
		Limit(int64(n.PageSize)).
		Offset(int64(p.Offset())).
		All(ctx, ex, nil)
	if err != nil {
		return empty, fmt.Errorf("could not list participants: %w", err)
	}
	out := make([]entities.WorkflowUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, people.participant(row))
	}
	if err := placePeople(ctx, ex, people.organization, out); err != nil {
		return empty, err
	}
	return contracts.NewPage(out, total, p), nil
}

// ListGroups returns every group of the project, by name. A project's groups
// are the teams its directory names, a handful to a few hundred, so the whole
// list is what a picker shows.
func (r *workflowUserRepository) ListGroups(ctx context.Context, projectID uuid.UUID) ([]entities.WorkflowGroup, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := projectGroups(ctx, ex, projectID, workflowgroup.New())
	if err != nil {
		return nil, err
	}
	rows, err := everyRow[workflowgroup.Row](ctx, ex, groups.Order(workflowgroup.Name.Asc(), workflowgroup.ID.Asc()))
	if err != nil {
		return nil, fmt.Errorf("could not list the project's groups: %w", err)
	}
	out := make([]entities.WorkflowGroup, 0, len(rows))
	for _, row := range rows {
		out = append(out, groupFrom(row))
	}
	return out, nil
}

// GetByExternalID finds one participant by their id in the customer's own
// application.
func (r *workflowUserRepository) GetByExternalID(ctx context.Context, projectID uuid.UUID, externalID string) (entities.WorkflowUser, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return entities.WorkflowUser{}, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	row, found, err := people.people(workflowuser.New()).
		Where(workflowuser.ExternalID.Eq(externalID)).
		One(ctx, ex)
	if err != nil {
		return entities.WorkflowUser{}, fmt.Errorf("could not read the participant with external ID %q: %w", externalID, err)
	}
	if !found {
		return entities.WorkflowUser{}, fmt.Errorf("%w: nobody in this project has external ID %q", apierr.ErrNotFound, externalID)
	}
	return participantFrom(row), nil
}

// GetByUsername finds one participant by the name a process would refer to.
func (r *workflowUserRepository) GetByUsername(ctx context.Context, projectID uuid.UUID, username string) (entities.WorkflowUser, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return entities.WorkflowUser{}, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	row, found, err := people.people(workflowuser.New()).
		Where(workflowuser.Username.Eq(username)).
		One(ctx, ex)
	if err != nil {
		return entities.WorkflowUser{}, fmt.Errorf("could not read participant %q: %w", username, err)
	}
	if !found {
		return entities.WorkflowUser{}, fmt.Errorf("%w: no participant %q in this project", apierr.ErrNotFound, username)
	}
	// Placed, so a rule reading the starter or the person a variable names
	// reads their title, their manager and their roles.
	person := []entities.WorkflowUser{participantFrom(row)}
	if err := placePeople(ctx, ex, people.organization, person); err != nil {
		return entities.WorkflowUser{}, err
	}
	return person[0], nil
}

// Matching returns the active people of a project a rule can narrow to by
// exact values, which the jsonb containment test reads in one query.
func (r *workflowUserRepository) Matching(ctx context.Context, projectID uuid.UUID, exact map[string]string, username string, among []uuid.UUID, limit int) ([]entities.WorkflowUser, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	if among != nil && len(among) == 0 {
		return nil, nil
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return nil, err
	}
	// A shared person has no fields here: their home's are not this
	// organization's to match on, so a rule that tests fields passes them by.
	query := people.reachable(workflowuser.New())
	if len(exact) > 0 {
		query = people.people(workflowuser.New())
	}
	query = query.
		Where(workflowuser.Active.Eq(true)).
		Order(workflowuser.Username.Asc(), workflowuser.ID.Asc())
	if username != "" {
		query = query.UsernameEq(username)
	}
	if among != nil {
		ids := make([][16]byte, 0, len(among))
		for _, id := range among {
			ids = append(ids, id)
		}
		query = query.Where(workflowuser.ID.In(ids...))
	}
	if len(exact) > 0 {
		encoded, err := json.Marshal(exact)
		if err != nil {
			return nil, fmt.Errorf("could not write the values to match: %w", err)
		}
		query = query.FieldsContains(encoded)
	}
	rows, err := query.Limit(int64(limit)).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the people who match: %w", err)
	}
	out := make([]entities.WorkflowUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, people.participant(row))
	}
	// Placed, so a rule's tests of title, manager and roles read what each
	// person holds. Four queries for the whole read, not one per person.
	if err := placePeople(ctx, ex, people.organization, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Upsert writes one participant, replacing the row with the same username in
// the same project.
//
// An upsert on the (project, username) unique index rather than a read followed
// by a write: an import of five hundred rows would otherwise be a thousand
// round trips, and two imports running at once would both read "absent" and one
// would be refused as a duplicate.
func (r *workflowUserRepository) Upsert(ctx context.Context, participant entities.WorkflowUser) (bool, error) {
	if participant.Project == nil || participant.Project.ID == uuid.Nil {
		return false, apierr.Invalidf("a participant belongs to a project")
	}
	if err := r.scope.requireProjectInTenant(ctx, participant.Project.ID); err != nil {
		return false, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return false, err
	}

	// Whether this is new has to be asked before the write: the upsert cannot
	// say which of the two it did, and "created" is the number an import
	// reports.
	//
	// This read does not see removed participants — the model declares soft
	// delete, so the predicate is compiled in — which is the right answer to
	// "is this person in the directory". Somebody being reinstated is reported
	// as created, because from the directory's point of view they were not
	// there and now they are.
	_, found, err := workflowuser.New().
		Where(
			workflowuser.ProjectID.Eq(participant.Project.ID),
			workflowuser.Username.Eq(participant.Username),
		).
		One(ctx, ex)
	if err != nil {
		return false, fmt.Errorf("could not check for participant %q: %w", participant.Username, err)
	}

	organization, err := organizationOf(ctx, ex, participant.Project.ID)
	if err != nil {
		return false, err
	}
	if !found {
		// The organization's people are one list: somebody another project
		// brought in is the same person here, not a second record of them.
		home, elsewhere, err := homedElsewhere(ctx, ex, organization, participant)
		if err != nil {
			return false, err
		}
		if elsewhere {
			return false, r.linkFromElsewhere(ctx, participant, home)
		}
		// Somebody another organization shares with this one is the same
		// person too: a second record of their name would leave a task
		// naming them to whichever of the two a read found first.
		shared, isShared, err := sharedNamed(ctx, ex, organization, participant.Username)
		if err != nil {
			return false, err
		}
		if isShared {
			return false, r.linkShared(ctx, participant, shared)
		}
		// Somebody new may not take a name a renamed person still answers
		// to: the processes naming it would offer the new person their work.
		if err := claimName(ctx, ex, organization, entities.FormerNamePerson, participant.Username, [16]byte{}); err != nil {
			return false, err
		}
	}
	ins := workflowuser.Create()
	ins.SetProjectID(participant.Project.ID)
	ins.SetOrganizationID(organization)
	ins.SetUsername(participant.Username)
	ins.SetActive(participant.Active)
	setOrNullString(ins.SetDisplayName, ins.SetDisplayNameNull, participant.DisplayName)
	setOrNullString(ins.SetEmail, ins.SetEmailNull, participant.Email)
	// Only when given: a source that does not carry the column says nothing
	// about the id, and clearing it would unlink the person from the
	// application that named them.
	if participant.ExternalID != "" {
		ins.SetExternalID(participant.ExternalID)
	}
	// Credentials are never written here. An import carries names, not
	// passwords, and overwriting a hash with nothing would lock out everybody
	// the file happened to mention.
	// Always, not only when the row was found: an import naming somebody is
	// somebody saying they are there, whether they were removed or never
	// existed. The read above cannot see a removed participant, so making this
	// conditional on it would upsert onto their row and leave it marked — the
	// person would be reported as created and still be invisible.
	//
	// The conflict lands on their existing row rather than making a second one
	// because the key is declared UniqueAcrossDeleted: their tasks and group
	// memberships hang off that id.
	ins.SetDeletedAtNull()
	ins.OnConflictProjectIDUsername()

	created := !found
	err = r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		row, err := ins.Insert(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not save participant %q: %w", participant.Username, err)
		}
		if into, merged := row.MergedIntoID.Get(); merged {
			// The import named a record that was merged into another person.
			// The upsert brought it back; it goes again, and the import
			// lands on the person it became.
			id, reached, err := r.landOnMerged(txCtx, ex, participant, row.ID, into)
			if err != nil {
				return err
			}
			row.ID, created = id, !reached
		}
		if err := keepInProject(txCtx, ex, participant.Project.ID, row.ID); err != nil {
			return err
		}
		if len(participant.Fields) > 0 {
			if _, err := r.SetFields(txCtx, participant.Project.ID, row.ID, participant.Fields); err != nil {
				return err
			}
		}
		return nil
	})
	return created, err
}

// homedElsewhere finds the live person of the organization with the
// participant's username whose home is another project. Two such records are
// one person kept twice, from before people belonged to the organization:
// writing to either would pick one at random, so the write is refused until
// they are merged.
func homedElsewhere(ctx context.Context, ex runtime.Executor, organization [16]byte, participant entities.WorkflowUser) (workflowuser.Row, bool, error) {
	rows, err := workflowuser.New().
		Where(
			workflowuser.OrganizationID.Eq(organization),
			workflowuser.Username.Eq(participant.Username),
			workflowuser.ProjectID.NotEq(participant.Project.ID),
		).
		Limit(2).
		All(ctx, ex, nil)
	if err != nil {
		return workflowuser.Row{}, false, fmt.Errorf("could not look for %q in the organization: %w", participant.Username, err)
	}
	switch len(rows) {
	case 0:
		return workflowuser.Row{}, false, nil
	case 1:
		return rows[0], true, nil
	}
	return workflowuser.Row{}, false, apierr.Invalidf("the organization keeps %q more than once; merge the records before bringing them into another project", participant.Username)
}

// linkFromElsewhere puts somebody another project brought in on this
// project's list and writes the person fields the participant carries.
//
// Their name, email, external ID and whether they are active are left as
// their home project has them: two projects' directories disagreeing about
// somebody must not take turns rewriting them, or deactivate them for every
// project because one feed stopped naming them.
func (r *workflowUserRepository) linkFromElsewhere(ctx context.Context, participant entities.WorkflowUser, home workflowuser.Row) error {
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if err := keepInProject(txCtx, ex, participant.Project.ID, home.ID); err != nil {
			return err
		}
		if len(participant.Fields) > 0 {
			if _, err := r.SetFields(txCtx, participant.Project.ID, home.ID, participant.Fields); err != nil {
				return err
			}
		}
		return nil
	})
}

// landOnMerged handles an import that named a record merged into another
// person: it marks the record deleted again and writes what the import said
// onto the person it was merged into, returning their id and whether the
// project already reached them.
func (r *workflowUserRepository) landOnMerged(ctx context.Context, ex runtime.Executor, participant entities.WorkflowUser, mergedID, into [16]byte) ([16]byte, bool, error) {
	var gone workflowuser.Mut
	gone.SetDeletedAtNow()
	if _, err := workflowuser.New().Where(workflowuser.ID.Eq(mergedID)).UpdateAll(ctx, ex, gone); err != nil {
		return into, false, fmt.Errorf("could not keep the merged record %q merged: %w", participant.Username, err)
	}
	reached, err := projectReaches(ctx, ex, participant.Project.ID, into)
	if err != nil {
		return into, false, err
	}
	var m workflowuser.Mut
	m.SetActive(participant.Active)
	setOrNullString(m.SetDisplayName, m.SetDisplayNameNull, participant.DisplayName)
	setOrNullString(m.SetEmail, m.SetEmailNull, participant.Email)
	m.SetUpdatedAtNow()
	n, err := workflowuser.New().Where(workflowuser.ID.Eq(into)).UpdateAll(ctx, ex, m)
	if err != nil {
		return into, false, fmt.Errorf("could not update %q: %w", participant.Username, err)
	}
	if n == 0 {
		// The person it was merged into is gone too: the import names
		// somebody who is no longer there, and bringing back a merged
		// record would split them again.
		return into, false, apierr.Invalidf("%q was merged into a person who has since been deleted", participant.Username)
	}
	return into, reached, nil
}

// SetFields applies changes to a participant's person-field values.
//
// A read under lock and a write, in one transaction: two edits of the same
// person at once, or an edit and a sync, would otherwise each read the old
// values and the second write would silently undo the first.
func (r *workflowUserRepository) SetFields(ctx context.Context, projectID, id uuid.UUID, changes map[string]string) (map[string]string, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	var fields map[string]string
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		people, err := resolveProjectPeople(txCtx, ex, projectID)
		if err != nil {
			return err
		}
		row, found, err := people.people(workflowuser.New()).
			Where(workflowuser.ID.Eq(id)).
			ForNoKeyUpdate().
			One(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not read the participant: %w", err)
		}
		if !found {
			// Somebody another organization shares with this one keeps the
			// values this one gives them on their share, not on their home's
			// record.
			fields, found, err = setSharedFields(txCtx, ex, people, id, changes)
			if err == nil && !found {
				err = fmt.Errorf("%w: no such participant in this project", apierr.ErrNotFound)
			}
			return err
		}
		current, err := participantFieldsOf(row.Fields)
		if err != nil {
			return err
		}
		fields = personfields.Merge(current, changes)
		encoded, err := json.Marshal(fields)
		if err != nil {
			return fmt.Errorf("could not encode the participant's fields: %w", err)
		}
		mut := workflowuser.Mutate(row)
		mut.SetFields(encoded)
		if err := mut.Update(txCtx, ex); err != nil {
			return fmt.Errorf("could not set the participant's fields: %w", err)
		}
		return nil
	})
	return fields, err
}

// setSharedFields applies changes to the values the project's organization
// keeps about a person another organization shares with it, on their share,
// when the project can reach them. found is false when it cannot.
func setSharedFields(ctx context.Context, ex runtime.Executor, people projectPeople, id uuid.UUID, changes map[string]string) (map[string]string, bool, error) {
	if _, shared := people.sharedFields[id]; !shared {
		return nil, false, nil
	}
	reached, err := people.reachable(workflowuser.New()).Where(workflowuser.ID.Eq(id)).Exists(ctx, ex)
	if err != nil {
		return nil, false, fmt.Errorf("could not read the participant: %w", err)
	}
	if !reached {
		return nil, false, nil
	}
	share, found, err := personshare.New().
		Where(personshare.WorkflowUserID.Eq(id), personshare.ToOrganizationID.Eq(people.organization), personshare.AcceptedAt.IsNotNull()).
		ForNoKeyUpdate().
		One(ctx, ex)
	if err != nil {
		return nil, false, fmt.Errorf("could not read the share: %w", err)
	}
	if !found {
		// The share ended since the scope was read.
		return nil, false, nil
	}
	current, err := participantFieldsOf(share.Fields)
	if err != nil {
		return nil, false, err
	}
	fields := personfields.Merge(current, changes)
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, false, fmt.Errorf("could not encode the participant's fields: %w", err)
	}
	mut := personshare.Mutate(share)
	mut.SetFields(encoded)
	if err := mut.Update(ctx, ex); err != nil {
		return nil, false, fmt.Errorf("could not set the participant's fields: %w", err)
	}
	return fields, true, nil
}

// ClearField removes one field's value from everybody in a project who has
// one, as deleting the field asks.
func (r *workflowUserRepository) ClearField(ctx context.Context, projectID uuid.UUID, key string) error {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		people, err := resolveProjectPeople(txCtx, ex, projectID)
		if err != nil {
			return err
		}
		rows, err := everyRow[workflowuser.Row](txCtx, ex, people.people(workflowuser.New()).
			Where(workflowuser.Fields.HasAnyKey(key)).
			Order(workflowuser.ID.Asc()))
		if err != nil {
			return fmt.Errorf("could not find who has %q: %w", key, err)
		}
		for _, row := range rows {
			if _, err := r.SetFields(txCtx, projectID, row.ID, map[string]string{key: ""}); err != nil {
				return err
			}
		}
		return nil
	})
}

// participantFieldsOf decodes a participant's fields column.
func participantFieldsOf(raw runtime.JSON) (map[string]string, error) {
	if len(raw) == 0 {
		return map[string]string{}, nil
	}
	fields := map[string]string{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("could not decode a participant's fields: %w", err)
	}
	return fields, nil
}

// SetPassword gives a project's participant a new credential and ends every
// People session issued before it.
//
// The project is part of the match, not only the id: an id from another
// project, or another organization, is no such participant.
// SetAway sets, or with nil clears, when one of the project's people is away.
func (r *workflowUserRepository) SetAway(ctx context.Context, projectID, id uuid.UUID, away *entities.Away) error {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return err
	}
	row, found, err := people.people(workflowuser.New()).
		Where(workflowuser.ID.Eq(id)).
		One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the participant: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: no such participant in this project", apierr.ErrNotFound)
	}
	mut := workflowuser.Mutate(row)
	if away == nil {
		mut.SetAwayFromNull()
		mut.SetAwayUntilNull()
		mut.SetAwayNoteNull()
	} else {
		if away.From.IsZero() {
			mut.SetAwayFromNull()
		} else {
			mut.SetAwayFrom(away.From.UTC())
		}
		mut.SetAwayUntil(away.Until.UTC())
		setOrNullString(mut.SetAwayNote, mut.SetAwayNoteNull, away.Note)
	}
	if err := mut.Update(ctx, ex); err != nil {
		return fmt.Errorf("could not set when the participant is away: %w", err)
	}
	return nil
}

func (r *workflowUserRepository) SetPassword(ctx context.Context, projectID, id uuid.UUID, passwordHash string) error {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return err
	}
	row, found, err := people.people(workflowuser.New()).
		Where(workflowuser.ID.Eq(id)).
		One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the participant: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: no such participant in this project", apierr.ErrNotFound)
	}
	mut := workflowuser.Mutate(row)
	mut.SetPasswordHash(passwordHash)
	mut.SetTokensValidFrom(nowUTC())
	if err := mut.Update(ctx, ex); err != nil {
		return fmt.Errorf("could not set the participant's password: %w", err)
	}
	return nil
}

// EnsureGroup returns a project's group of that name, creating it if absent.
func (r *workflowUserRepository) EnsureGroup(ctx context.Context, projectID uuid.UUID, name string) (entities.WorkflowGroup, bool, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return entities.WorkflowGroup{}, false, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return entities.WorkflowGroup{}, false, err
	}
	groups, err := projectGroups(ctx, ex, projectID, workflowgroup.New())
	if err != nil {
		return entities.WorkflowGroup{}, false, err
	}
	existing, found, err := groups.Where(workflowgroup.Name.Eq(name)).One(ctx, ex)
	if err != nil {
		return entities.WorkflowGroup{}, false, fmt.Errorf("could not look up group %q: %w", name, err)
	}
	if found {
		return groupFrom(existing), false, nil
	}

	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return entities.WorkflowGroup{}, false, err
	}
	// A name the group had before it was renamed is still that group: an
	// import naming the old team puts people in it, not in a new one.
	renamed, isFormer, err := groupFormerlyNamed(ctx, ex, projectID, organization, name)
	if err != nil || isFormer {
		return renamed, false, err
	}
	ins := workflowgroup.Create()
	ins.SetProjectID(projectID)
	ins.SetOrganizationID(organization)
	ins.SetName(name)
	ins.OnConflictProjectIDName()
	row, err := ins.Insert(ctx, ex)
	if err != nil {
		return entities.WorkflowGroup{}, false, fmt.Errorf("could not create group %q: %w", name, err)
	}
	return groupFrom(row), true, nil
}

// groupFormerlyNamed is the group a project can name that was called name
// before it was renamed. A former name of a group the project cannot name is
// refused, rather than made again beside it.
func groupFormerlyNamed(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, organization [16]byte, name string) (entities.WorkflowGroup, bool, error) {
	former, found, err := formerNameOf(ctx, ex, organization, entities.FormerNameGroup, name)
	if err != nil || !found {
		return entities.WorkflowGroup{}, false, err
	}
	groups, err := projectGroups(ctx, ex, projectID, workflowgroup.New())
	if err != nil {
		return entities.WorkflowGroup{}, false, err
	}
	row, nameable, err := groups.Where(workflowgroup.ID.Eq(ownerOf(former))).One(ctx, ex)
	if err != nil {
		return entities.WorkflowGroup{}, false, fmt.Errorf("could not look up the unit once called %q: %w", name, err)
	}
	if !nameable {
		return entities.WorkflowGroup{}, false, apierr.Invalidf("%q is a former name of a unit this project cannot use; forget that former name to make a new unit with it", name)
	}
	return groupFrom(row), true, nil
}

// AddToGroup puts a participant in a group, and says nothing if they are
// already in it — an import that runs twice must not fail the second time.
func (r *workflowUserRepository) AddToGroup(ctx context.Context, participantID, groupID uuid.UUID) error {
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return err
	}
	ins := workflowgroupmembership.Create()
	ins.SetWorkflowUserID(participantID)
	ins.SetWorkflowGroupID(groupID)
	ins.DoNothing()
	// ErrConflict is what a DO NOTHING insert returns when the row was already
	// there: DO NOTHING suppresses RETURNING, so there is no row to hand back.
	// It is the success case here — being in a group twice is being in it once.
	if _, err := ins.Insert(ctx, ex); err != nil {
		if errors.Is(err, runtime.ErrConflict) {
			return nil
		}
		return fmt.Errorf("could not add a participant to a group: %w", err)
	}
	return syncUnitSharesOfUnit(ctx, ex, groupID, participantID)
}

func participantFrom(row workflowuser.Row) entities.WorkflowUser {
	hash, hasHash := row.PasswordHash.Get()
	fields, err := participantFieldsOf(row.Fields)
	if err != nil {
		// Only this repository writes the column, as a JSON object of text.
		// A row that does not decode is shown with no fields and said so,
		// rather than taking the whole directory listing down with it.
		log.Warn().Err(err).Str("participant", uuid.UUID(row.ID).String()).Msg("A participant's person fields could not be read")
		fields = nil
	}
	return entities.WorkflowUser{
		Fields:         fields,
		ID:             row.ID,
		Project:        &entities.Project{ID: row.ProjectID},
		Username:       row.Username,
		ExternalID:     valueOr(row.ExternalID),
		DisplayName:    valueOr(row.DisplayName),
		Email:          valueOr(row.Email),
		Active:         row.Active,
		HasCredentials: hasHash && hash != "",
		Away:           awayFrom(row),
		CreatedAt:      row.CreatedAt,
		SyncedFrom:     uuidOrNil(row.SyncedFromID),
		SyncedAt:       timeOrNil(row.SyncedAt),
	}
}

// uuidOrNil is the id a nullable column holds, or nil.
func uuidOrNil(n runtime.Null[[16]byte]) *uuid.UUID {
	if id, ok := n.Get(); ok {
		u := uuid.UUID(id)
		return &u
	}
	return nil
}

// awayFrom reads the away columns: nil when no time away is set.
func awayFrom(row workflowuser.Row) *entities.Away {
	until, ok := row.AwayUntil.Get()
	if !ok {
		return nil
	}
	away := &entities.Away{Until: until, Note: valueOr(row.AwayNote)}
	if from, ok := row.AwayFrom.Get(); ok {
		away.From = from
	}
	return away
}

func groupFrom(row workflowgroup.Row) entities.WorkflowGroup {
	group := entities.WorkflowGroup{
		ID:          row.ID,
		Name:        row.Name,
		Description: valueOr(row.Description),
	}
	if project, ok := row.ProjectID.Get(); ok {
		group.Project = &entities.Project{ID: project}
	}
	return group
}

// valueOr reads a nullable column as the zero value when absent, which is what
// the entity layer means by an optional string.
func valueOr(n runtime.Null[string]) string {
	value, ok := n.Get()
	if !ok {
		return ""
	}
	return value
}

// setOrNullString writes a value, or SQL NULL when it is empty.
//
// The two are different in the database and the same in the entity: an empty
// display name is somebody with no display name, and storing "" would make a
// later "is it set" check answer yes.
func setOrNullString(set func(string), setNull func(), value string) {
	if value == "" {
		setNull()
		return
	}
	set(value)
}
