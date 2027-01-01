package pg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/clamp"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/organizationretention"
	"github.com/gsoultan/metis/server/repositories/store/project"
)

type organizationRetentionRepository struct{ conn }

// NewOrganizationRetentionRepository returns the store of the retention
// periods organizations give their data.
//
// The rows are kept in the main database, whichever runtime the data is in:
// an organization's periods are its, not an environment's, and the sweep
// reads them once a pass and applies them to every runtime.
func NewOrganizationRetentionRepository(c *db.Conn) contracts.OrganizationRetentionRepository {
	return &organizationRetentionRepository{conn{conn: c}}
}

// errRetentionInAnEnvironment refuses a change made through an environment's
// port, whose database the sweep does not read the periods from.
var errRetentionInAnEnvironment = apierr.Invalidf("an organization's retention periods are set on the main port, and apply to every environment")

// Set records one change.
func (r *organizationRetentionRepository) Set(ctx context.Context, change entities.OrganizationRetention) (entities.OrganizationRetention, error) {
	if _, bound := db.EnvironmentFrom(ctx); bound {
		return entities.OrganizationRetention{}, errRetentionInAnEnvironment
	}
	if change.Organization == nil || change.Organization.ID == uuid.Nil || change.Kind == "" {
		return entities.OrganizationRetention{}, errors.New("a retention change names an organization and a kind")
	}
	if err := r.requireOwnOrganization(ctx, change.Organization.ID); err != nil {
		return entities.OrganizationRetention{}, err
	}
	ins, err := stageOrganizationRetention(change)
	if err != nil {
		return entities.OrganizationRetention{}, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return entities.OrganizationRetention{}, err
	}
	row, err := ins.Insert(ctx, ex)
	if err != nil {
		return entities.OrganizationRetention{}, fmt.Errorf("could not record the retention period: %w", err)
	}
	return organizationRetentionFrom(row), nil
}

// History lists one kind's changes, newest first.
func (r *organizationRetentionRepository) History(ctx context.Context, organizationID uuid.UUID, kind entities.RetentionKind, limit int64) ([]entities.OrganizationRetention, error) {
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return nil, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := organizationretention.New().
		Where(organizationretention.OrganizationID.Eq(organizationID), organizationretention.Kind.Eq(string(kind))).
		Order(organizationretention.CreatedAt.Desc(), organizationretention.ID.Desc()).
		Limit(limit).
		All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the retention periods: %w", err)
	}
	history := make([]entities.OrganizationRetention, 0, len(rows))
	for _, row := range rows {
		history = append(history, organizationRetentionFrom(row))
	}
	return history, nil
}

// InForce reads, for each organization and kind, the newest change whose
// time has come. A newer change supersedes an older one still waiting, so
// setting a period again undoes a shorter one before it applies.
//
// A page at a time, by offset, because a keyset cursor cannot follow an order
// that mixes directions; there is a row per organization and kind, so there
// is rarely a second page.
func (r *organizationRetentionRepository) InForce(ctx context.Context, now time.Time) (entities.RetentionPolicy, error) {
	if !entities.IsSystemContext(ctx) {
		return nil, fmt.Errorf("%w: the retention periods in force span every tenant", apierr.ErrForbidden)
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	newest := organizationretention.New().
		Where(organizationretention.EffectiveAt.Lte(now.UTC())).
		Order(organizationretention.OrganizationID.Asc(), organizationretention.Kind.Asc(),
			organizationretention.CreatedAt.Desc(), organizationretention.ID.Desc()).
		Limit(db.PruneBatch)
	policy := entities.RetentionPolicy{}
	var rows []organizationretention.Row
	for offset := int64(0); ; offset += db.PruneBatch {
		rows, err = newest.Offset(offset).AllDistinctOn(ctx, ex, 2, rows[:0])
		if err != nil {
			return nil, fmt.Errorf("could not read the organizations' retention periods: %w", err)
		}
		for _, row := range rows {
			if !row.Days.Valid {
				continue // returned to the installation's setting
			}
			if policy[row.OrganizationID] == nil {
				policy[row.OrganizationID] = map[entities.RetentionKind]int{}
			}
			policy[row.OrganizationID][entities.RetentionKind(row.Kind)] = int(row.Days.V)
		}
		if len(rows) < db.PruneBatch {
			return policy, nil
		}
	}
}

// stageOrganizationRetention sets every column of a new row. Its id is a v7:
// rows written in one transaction share a creation time, and the newest is
// told by id. Days outside what the service allows are refused here too.
func stageOrganizationRetention(change entities.OrganizationRetention) (organizationretention.Ins, error) {
	id := change.ID
	if id == uuid.Nil {
		id = uuid.Must(uuid.NewV7())
	}
	ins := organizationretention.Create()
	ins.SetID(id)
	ins.SetOrganizationID(change.Organization.ID)
	ins.SetKind(string(change.Kind))
	if change.Days != nil {
		days := *change.Days
		if days < 0 || days > entities.MaxRetentionPeriodDays {
			return ins, apierr.Invalidf("a retention period is from 0 to %d days", entities.MaxRetentionPeriodDays)
		}
		ins.SetDays(clamp.Int32(days))
	}
	ins.SetEffectiveAt(change.EffectiveAt.UTC())
	ins.SetReason(change.Reason)
	ins.SetSetBy(change.SetBy)
	ins.SetSetByID(change.SetByID)
	return ins, nil
}

func organizationRetentionFrom(row organizationretention.Row) entities.OrganizationRetention {
	change := entities.OrganizationRetention{
		ID:           row.ID,
		CreatedAt:    row.CreatedAt,
		Organization: &entities.Organization{ID: row.OrganizationID},
		Kind:         entities.RetentionKind(row.Kind),
		EffectiveAt:  row.EffectiveAt,
		Reason:       row.Reason,
		SetBy:        row.SetBy,
		SetByID:      row.SetByID,
	}
	if row.Days.Valid {
		days := int(row.Days.V)
		change.Days = &days
	}
	return change
}

// ProjectsOf reads the projects of organizations, deleted ones too: a
// deleted project's instances still belong to its organization.
func (r *organizationRetentionRepository) ProjectsOf(ctx context.Context, organizations []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	if !entities.IsSystemContext(ctx) {
		return nil, fmt.Errorf("%w: the projects of several organizations span every tenant", apierr.ErrForbidden)
	}
	projects := make(map[uuid.UUID][]uuid.UUID, len(organizations))
	if len(organizations) == 0 {
		return projects, nil
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	q := project.New().WithDeleted().
		Where(project.OrganizationID.In(uuidsToRaw(organizations)...)).
		Order(project.ID.Asc()).
		Limit(db.PruneBatch)
	for {
		rows, err := q.All(ctx, ex, nil)
		if err != nil {
			return nil, fmt.Errorf("could not read the organizations' projects: %w", err)
		}
		for _, row := range rows {
			projects[row.OrganizationID] = append(projects[row.OrganizationID], row.ID)
		}
		if len(rows) < db.PruneBatch {
			return projects, nil
		}
		q = q.After(rows[len(rows)-1])
	}
}

// OrganizationsOfProjects reads the organization of every project, deleted
// ones too: a deleted project's audit log still belongs to its organization.
func (r *organizationRetentionRepository) OrganizationsOfProjects(ctx context.Context) (map[uuid.UUID]uuid.UUID, error) {
	if !entities.IsSystemContext(ctx) {
		return nil, fmt.Errorf("%w: the projects of every organization span every tenant", apierr.ErrForbidden)
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	organizations := map[uuid.UUID]uuid.UUID{}
	q := project.New().WithDeleted().Order(project.ID.Asc()).Limit(db.PruneBatch)
	for {
		rows, err := q.All(ctx, ex, nil)
		if err != nil {
			return nil, fmt.Errorf("could not read the projects' organizations: %w", err)
		}
		for _, row := range rows {
			organizations[row.ID] = row.OrganizationID
		}
		if len(rows) < db.PruneBatch {
			return organizations, nil
		}
		q = q.After(rows[len(rows)-1])
	}
}
