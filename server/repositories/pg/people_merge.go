package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/formername"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/personapikey"
	"github.com/gsoultan/metis/server/repositories/store/persondevice"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplemember"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

// MergePeople folds records that are one person into one of them, or with
// apply false says what that would do and changes nothing.
//
// Only records with the same username merge. A task names its assignee by
// username, so records that share one already share their tasks, and merging
// them moves no work. Records with different usernames wait for aliases.
//
// The kept record keeps every value it has. What it lacks it takes from the
// merged records, in the order they are named. It takes their group
// memberships, the projects that held them, their sign-in devices and their
// API keys. The merged records are marked deleted and point at the kept one,
// so an import that names one of them again lands on the kept record.
//
// The organization's row and every record are locked for the whole merge, so
// two merges, or a merge and an edit, cannot interleave.
func (r *organizationGroupRepository) MergePeople(ctx context.Context, organizationID uuid.UUID, merge entities.PeopleMerge, apply bool) (entities.PeopleMergeResult, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.PeopleMergeResult{}, err
	}
	var result entities.PeopleMergeResult
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if _, _, err := organization.New().Where(organization.ID.Eq(organizationID)).ForUpdate().One(txCtx, ex); err != nil {
			return fmt.Errorf("could not hold the organization's people: %w", err)
		}
		keep, merged, err := mergeRecords(txCtx, ex, organizationID, merge)
		if err != nil {
			return err
		}
		plan, err := planMerge(txCtx, ex, keep, merged)
		if err != nil {
			return err
		}
		result = plan.result
		if !apply {
			return nil
		}
		if err := plan.write(txCtx, ex); err != nil {
			return err
		}
		if err := syncUnitSharesOf(txCtx, ex, organizationID, append(plan.mergedIDs(), keep.ID)...); err != nil {
			return err
		}
		result.Applied = true
		return nil
	})
	return result, err
}

// mergeRecords reads and locks the kept record and the merged ones, and
// refuses a merge of records that are not all the organization's or do not
// share a username.
func mergeRecords(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, merge entities.PeopleMerge) (workflowuser.Row, []workflowuser.Row, error) {
	ids := append([]uuid.UUID{merge.Keep}, merge.Merge...)
	rows, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().
		Where(workflowuser.ID.In(asKeys(ids)...), workflowuser.OrganizationID.Eq(organizationID)).
		ForUpdate())
	if err != nil {
		return workflowuser.Row{}, nil, fmt.Errorf("could not read the people to merge: %w", err)
	}
	byID := make(map[[16]byte]workflowuser.Row, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	keep, ok := byID[merge.Keep]
	if !ok {
		return keep, nil, fmt.Errorf("%w: the person to keep is not one of this organization's", apierr.ErrNotFound)
	}
	merged := make([]workflowuser.Row, 0, len(merge.Merge))
	for _, id := range merge.Merge {
		row, ok := byID[id]
		if !ok {
			return keep, nil, fmt.Errorf("%w: person %s is not one of this organization's", apierr.ErrNotFound, id)
		}
		if row.Username != keep.Username {
			return keep, nil, apierr.Invalidf("%q and %q have different usernames; only records with the same username can be merged for now", keep.Username, row.Username)
		}
		merged = append(merged, row)
	}
	return keep, merged, nil
}

// mergePlan is a merge worked out and not yet written.
type mergePlan struct {
	keep   workflowuser.Row
	merged []workflowuser.Row
	update workflowuser.Mut
	// memberships are the merged records' memberships to give the kept
	// record, already settled against its own.
	memberships []workflowgroupmembership.Row
	// raise are groups the kept record is in and is to head, because a
	// merged record headed them.
	raise    [][16]byte
	projects [][16]byte
	result   entities.PeopleMergeResult
}

func planMerge(ctx context.Context, ex runtime.Executor, keep workflowuser.Row, merged []workflowuser.Row) (mergePlan, error) {
	plan := mergePlan{keep: keep, merged: merged}
	plan.result = entities.PeopleMergeResult{
		Kept:    personRefOf(keep),
		Merged:  make([]entities.PersonRef, 0, len(merged)),
		Filled:  []string{},
		Dropped: []string{},
	}
	for _, m := range merged {
		plan.result.Merged = append(plan.result.Merged, personRefOf(m))
	}
	if err := plan.settleValues(); err != nil {
		return plan, err
	}
	if err := plan.settleMemberships(ctx, ex); err != nil {
		return plan, err
	}
	if err := plan.settleProjects(ctx, ex); err != nil {
		return plan, err
	}
	ids := plan.mergedIDs()
	devices, err := persondevice.New().Where(persondevice.ParticipantID.In(ids...)).Count(ctx, ex)
	if err != nil {
		return plan, fmt.Errorf("could not count the devices to move: %w", err)
	}
	keys, err := personapikey.New().Where(personapikey.ParticipantID.In(ids...)).Count(ctx, ex)
	if err != nil {
		return plan, fmt.Errorf("could not count the API keys to move: %w", err)
	}
	plan.result.Devices, plan.result.APIKeys = int(devices), int(keys)
	return plan, nil
}

func (p *mergePlan) mergedIDs() [][16]byte {
	ids := make([][16]byte, 0, len(p.merged))
	for _, m := range p.merged {
		ids = append(ids, m.ID)
	}
	return ids
}

// settleValues decides each value of the kept record: its own when it has
// one, else the first merged record's that has one.
func (p *mergePlan) settleValues() error {
	text := func(name string, own runtime.Null[string], theirs func(workflowuser.Row) runtime.Null[string], set func(string)) {
		value, has := own.Get()
		for _, m := range p.merged {
			v, ok := theirs(m).Get()
			switch {
			case !ok || v == "":
			case !has || value == "":
				value, has = v, true
				set(v)
				p.filled(name)
			case v != value:
				p.dropped(name)
			}
		}
	}
	text("display_name", p.keep.DisplayName, func(r workflowuser.Row) runtime.Null[string] { return r.DisplayName }, p.update.SetDisplayName)
	text("email", p.keep.Email, func(r workflowuser.Row) runtime.Null[string] { return r.Email }, p.update.SetEmail)
	text("external_id", p.keep.ExternalID, func(r workflowuser.Row) runtime.Null[string] { return r.ExternalID }, p.update.SetExternalID)

	if _, has := p.keep.PasswordHash.Get(); !has {
		for _, m := range p.merged {
			if hash, ok := m.PasswordHash.Get(); ok {
				p.update.SetPasswordHash(hash)
				if since, ok := m.TokensValidFrom.Get(); ok {
					p.update.SetTokensValidFrom(since)
				}
				p.filled("password")
				break
			}
		}
	}
	if !p.keep.Active && slices.ContainsFunc(p.merged, func(m workflowuser.Row) bool { return m.Active }) {
		p.update.SetActive(true)
		p.filled("active")
	}
	return p.settleFields()
}

// settleFields keeps the kept record's field values and adds the keys it does
// not have.
func (p *mergePlan) settleFields() error {
	own := map[string]json.RawMessage{}
	if len(p.keep.Fields) > 0 {
		if err := json.Unmarshal(p.keep.Fields, &own); err != nil {
			return fmt.Errorf("could not read %s's fields: %w", p.keep.Username, err)
		}
	}
	added := false
	for _, m := range p.merged {
		theirs := map[string]json.RawMessage{}
		if len(m.Fields) > 0 {
			if err := json.Unmarshal(m.Fields, &theirs); err != nil {
				return fmt.Errorf("could not read a merged record's fields: %w", err)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(theirs)) {
			value, has := own[key]
			switch {
			case !has:
				own[key] = theirs[key]
				added = true
				p.filled("field:" + key)
			case string(value) != string(theirs[key]):
				p.dropped("field:" + key)
			}
		}
	}
	if added {
		raw, err := json.Marshal(own)
		if err != nil {
			return fmt.Errorf("could not write the merged fields: %w", err)
		}
		p.update.SetFields(raw)
	}
	return nil
}

func (p *mergePlan) filled(name string) {
	if !slices.Contains(p.result.Filled, name) {
		p.result.Filled = append(p.result.Filled, name)
	}
}

func (p *mergePlan) dropped(name string) {
	if !slices.Contains(p.result.Dropped, name) {
		p.result.Dropped = append(p.result.Dropped, name)
	}
}

// settleMemberships works out the groups the kept record joins. A group both
// are in keeps the kept record's membership, raised to head if a merged
// record headed it. A main group comes over only if the kept record has none.
func (p *mergePlan) settleMemberships(ctx context.Context, ex runtime.Executor) error {
	own, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.Eq(p.keep.ID)))
	if err != nil {
		return fmt.Errorf("could not read the kept person's groups: %w", err)
	}
	theirs, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.In(p.mergedIDs()...)))
	if err != nil {
		return fmt.Errorf("could not read the merged records' groups: %w", err)
	}
	in := make(map[[16]byte]workflowgroupmembership.Row, len(own))
	hasMain := false
	for _, m := range own {
		in[m.WorkflowGroupID] = m
		hasMain = hasMain || m.Main
	}
	for _, m := range theirs {
		if mine, ok := in[m.WorkflowGroupID]; ok {
			if m.Role == entities.GroupRoleHead && mine.Role != entities.GroupRoleHead && !slices.Contains(p.raise, m.WorkflowGroupID) {
				p.raise = append(p.raise, m.WorkflowGroupID)
			}
			continue
		}
		m.WorkflowUserID = p.keep.ID
		if m.Main {
			m.Main = !hasMain
			hasMain = true
		}
		in[m.WorkflowGroupID] = m
		p.memberships = append(p.memberships, m)
	}
	p.result.Groups = len(p.memberships)
	return nil
}

// settleProjects works out the projects that list the kept record after the
// merge: every project a merged record was made in or listed by, that does
// not list the kept record yet.
func (p *mergePlan) settleProjects(ctx context.Context, ex runtime.Executor) error {
	listed, err := everyRow[projectpeoplemember.Row](ctx, ex,
		projectpeoplemember.New().Where(projectpeoplemember.WorkflowUserID.In(append(p.mergedIDs(), p.keep.ID)...)))
	if err != nil {
		return fmt.Errorf("could not read the projects that hold them: %w", err)
	}
	has := map[[16]byte]bool{}
	wanted := map[[16]byte]bool{}
	for _, m := range p.merged {
		wanted[m.ProjectID] = true
	}
	for _, l := range listed {
		if l.WorkflowUserID == p.keep.ID {
			has[l.ProjectID] = true
		} else {
			wanted[l.ProjectID] = true
		}
	}
	for project := range wanted {
		if !has[project] {
			p.projects = append(p.projects, project)
		}
	}
	p.result.Projects = len(p.projects)
	return nil
}

// write makes the merge.
func (p *mergePlan) write(ctx context.Context, ex runtime.Executor) error {
	ids := p.mergedIDs()
	// The merged records' memberships and list rows go first: the kept
	// record takes their place in the same groups and projects.
	if _, err := workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.In(ids...)).DeleteAll(ctx, ex); err != nil {
		return fmt.Errorf("could not take the merged records out of their groups: %w", err)
	}
	if _, err := projectpeoplemember.New().Where(projectpeoplemember.WorkflowUserID.In(ids...)).DeleteAll(ctx, ex); err != nil {
		return fmt.Errorf("could not take the merged records off their projects: %w", err)
	}
	for _, m := range p.memberships {
		ins := workflowgroupmembership.Create()
		ins.SetWorkflowUserID(m.WorkflowUserID)
		ins.SetWorkflowGroupID(m.WorkflowGroupID)
		ins.SetRole(m.Role)
		ins.SetMain(m.Main)
		if _, err := ins.Insert(ctx, ex); err != nil {
			return fmt.Errorf("could not move a group membership: %w", err)
		}
	}
	if len(p.raise) > 0 {
		var head workflowgroupmembership.Mut
		head.SetRole(entities.GroupRoleHead)
		if _, err := workflowgroupmembership.New().Where(
			workflowgroupmembership.WorkflowUserID.Eq(p.keep.ID),
			workflowgroupmembership.WorkflowGroupID.In(p.raise...),
		).UpdateAll(ctx, ex, head); err != nil {
			return fmt.Errorf("could not make the kept person a head: %w", err)
		}
	}
	for _, project := range p.projects {
		if err := keepInProject(ctx, ex, project, p.keep.ID); err != nil {
			return err
		}
	}
	var device persondevice.Mut
	device.SetParticipantID(p.keep.ID)
	if _, err := persondevice.New().Where(persondevice.ParticipantID.In(ids...)).UpdateAll(ctx, ex, device); err != nil {
		return fmt.Errorf("could not move the devices: %w", err)
	}
	var key personapikey.Mut
	key.SetParticipantID(p.keep.ID)
	if _, err := personapikey.New().Where(personapikey.ParticipantID.In(ids...)).UpdateAll(ctx, ex, key); err != nil {
		return fmt.Errorf("could not move the API keys: %w", err)
	}

	// What a merged record was called before stays the person's: the
	// processes naming it mean the person kept.
	var former formername.Mut
	former.SetWorkflowUserID(p.keep.ID)
	former.SetUpdatedAtNow()
	if _, err := formername.New().Where(formername.WorkflowUserID.In(ids...)).UpdateAll(ctx, ex, former); err != nil {
		return fmt.Errorf("could not move the former names: %w", err)
	}

	var gone workflowuser.Mut
	gone.SetMergedIntoID(p.keep.ID)
	gone.SetDeletedAtNow()
	gone.SetUpdatedAtNow()
	if _, err := workflowuser.New().Where(workflowuser.ID.In(ids...)).UpdateAll(ctx, ex, gone); err != nil {
		return fmt.Errorf("could not mark the merged records: %w", err)
	}
	p.update.SetUpdatedAtNow()
	if _, err := workflowuser.New().Where(workflowuser.ID.Eq(p.keep.ID)).UpdateAll(ctx, ex, p.update); err != nil {
		if errors.Is(err, runtime.ErrConflict) {
			return apierr.Invalidf("the external id of a merged record is already another person's in %s's project", p.keep.Username)
		}
		return fmt.Errorf("could not update the kept person: %w", err)
	}
	return nil
}

func personRefOf(row workflowuser.Row) entities.PersonRef {
	return entities.PersonRef{ID: row.ID, Username: row.Username, DisplayName: valueOr(row.DisplayName)}
}
