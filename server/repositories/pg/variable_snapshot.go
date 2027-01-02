package pg

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/gsoultan/metis/server/repositories/payloads"
	"github.com/gsoultan/metis/server/repositories/store/processinstance"
	"github.com/gsoultan/metis/server/repositories/store/variablesnapshot"
	"github.com/gsoultan/storm/v2/runtime"
)

type variableSnapshotRepository struct{ conn }

// NewVariableSnapshotRepository returns the store of what an instance's
// variables were at a moment.
func NewVariableSnapshotRepository(c *db.Conn) contracts.VariableSnapshotRepository {
	return &variableSnapshotRepository{conn{conn: c}}
}

// Create records one snapshot.
//
// Unscoped for the same reason an audit entry is: it is written on the path of
// the thing it describes, and a snapshot that could be refused would leave a
// step with no record of what it saw.
func (r *variableSnapshotRepository) Create(ctx context.Context, m models.VariableSnapshotModel) (models.VariableSnapshotModel, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return models.VariableSnapshotModel{}, err
	}
	// A large value is kept once in its instance's payload directory, and
	// every snapshot of it refers to the one copy: this is what keeps a
	// snapshot per step from copying it per step.
	stored, err := payloads.Offload(ctx, uuid.UUID(m.InstanceID), m.Variables)
	if err != nil {
		return models.VariableSnapshotModel{}, err
	}
	variables, err := sealedJSONOf(stored)
	if err != nil {
		return models.VariableSnapshotModel{}, fmt.Errorf("could not encode the snapshot's variables: %w", err)
	}

	ins := variablesnapshot.Create()
	if id := uuid.UUID(m.ID); id != uuid.Nil {
		ins.SetID(id)
	}
	ins.SetInstanceID(uuid.UUID(m.InstanceID))
	ins.SetVariables(variables)
	ins.SetCapturedAt(m.CapturedAt)
	setOrNullString(ins.SetNodeID, ins.SetNodeIDNull, m.NodeID)
	row, err := ins.Insert(ctx, ex)
	if err != nil {
		return models.VariableSnapshotModel{}, fmt.Errorf("could not record the snapshot: %w", err)
	}
	return snapshotFrom(ctx, row)
}

// ListByInstance returns every one of an instance's snapshots, oldest first.
//
// Every one, not the store's oldest thousand: the history is read to answer
// "what did the instance see when it decided", and the decision being asked
// about is usually the latest. An instance that had looped past a thousand
// steps got history that stopped a thousand steps in, with no sign there was
// more. The id breaks ties in captured_at, so the keyset walk is a position:
// two snapshots taken in one step can share a moment.
//
// Scoped through the instance rather than directly: a snapshot has no project
// of its own, so the check is that the instance is one the caller may see.
func (r *variableSnapshotRepository) ListByInstance(ctx context.Context, instanceID uuid.UUID) ([]models.VariableSnapshotModel, error) {
	if err := r.requireInstanceInTenant(ctx, instanceID); err != nil {
		return nil, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := everyRow[variablesnapshot.Row](ctx, ex, variablesnapshot.New().
		Where(variablesnapshot.InstanceID.Eq(instanceID)).
		Order(variablesnapshot.CapturedAt.Asc(), variablesnapshot.ID.Asc()))
	if err != nil {
		return nil, fmt.Errorf("could not read the snapshots: %w", err)
	}
	out := make([]models.VariableSnapshotModel, 0, len(rows))
	for _, row := range rows {
		snapshot, err := snapshotFrom(ctx, row)
		if err != nil {
			return nil, err
		}
		out = append(out, snapshot)
	}
	return out, nil
}

// ForgetCapturedBefore deletes, a batch at a time, the snapshots captured
// before cutoff, marked deleted or not; captured_at is indexed, so each batch
// is a range of it.
//
// A snapshot names its instance and not its project, so a scoped sweep reads
// each batch's instances to learn their projects. A snapshot whose instance
// is gone belongs to no organization, and goes on the installation's period.
func (r *variableSnapshotRepository) ForgetCapturedBefore(ctx context.Context, cutoff time.Time, scope entities.RetentionScope) (int64, error) {
	if !entities.IsSystemContext(ctx) {
		return 0, fmt.Errorf("%w: forgetting variable snapshots spans every tenant", apierr.ErrForbidden)
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return 0, err
	}
	old := variablesnapshot.New().Where(variablesnapshot.CapturedAt.Lt(cutoff.UTC()))
	if len(scope.Only) == 0 && len(scope.Except) == 0 {
		removed, err := db.PruneInBatches(ctx, func(limit int64) (int64, error) {
			return old.Limit(limit).HardDeleteBatch(ctx, ex)
		})
		if err != nil {
			return removed, fmt.Errorf("could not forget old variable snapshots: %w", err)
		}
		return removed, nil
	}
	q := old.Order(variablesnapshot.CapturedAt.Asc(), variablesnapshot.ID.Asc()).Limit(db.PruneBatch)
	var removed int64
	for {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		rows, err := q.All(ctx, ex, nil)
		if err != nil {
			return removed, fmt.Errorf("could not read old variable snapshots: %w", err)
		}
		projects, err := projectsOfInstances(ctx, ex, rows)
		if err != nil {
			return removed, err
		}
		ids := make([][16]byte, 0, len(rows))
		for _, row := range rows {
			project, known := projects[row.InstanceID]
			if inRetentionScope(scope, project, known) {
				ids = append(ids, row.ID)
			}
		}
		if len(ids) > 0 {
			n, err := variablesnapshot.New().Where(variablesnapshot.ID.In(ids...)).HardDeleteAll(ctx, ex)
			removed += n
			if err != nil {
				return removed, fmt.Errorf("could not forget old variable snapshots: %w", err)
			}
		}
		if len(rows) < db.PruneBatch {
			return removed, nil
		}
		q = q.After(rows[len(rows)-1])
	}
}

// projectsOfInstances is the project of each snapshot's instance that is
// still in the working tables.
func projectsOfInstances(ctx context.Context, ex runtime.Executor, rows []variablesnapshot.Row) (map[[16]byte]uuid.UUID, error) {
	ids := make([][16]byte, 0, len(rows))
	seen := map[[16]byte]struct{}{}
	for _, row := range rows {
		if _, ok := seen[row.InstanceID]; !ok {
			seen[row.InstanceID] = struct{}{}
			ids = append(ids, row.InstanceID)
		}
	}
	projects := make(map[[16]byte]uuid.UUID, len(ids))
	if len(ids) == 0 {
		return projects, nil
	}
	instances, err := processinstance.New().WithDeleted().Where(processinstance.ID.In(ids...)).
		Limit(int64(len(ids))).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the snapshots' instances: %w", err)
	}
	for _, instance := range instances {
		projects[instance.ID] = instance.ProjectID
	}
	return projects, nil
}

// inRetentionScope is whether a row of project, known or not, is one scope
// names. A row of no known project is the installation's.
func inRetentionScope(scope entities.RetentionScope, project uuid.UUID, known bool) bool {
	switch {
	case len(scope.Only) > 0:
		return known && slices.Contains(scope.Only, project)
	case len(scope.Except) > 0:
		return !known || !slices.Contains(scope.Except, project)
	}
	return true
}

func snapshotFrom(ctx context.Context, row variablesnapshot.Row) (models.VariableSnapshotModel, error) {
	variables, err := sealedMapOf(row.Variables)
	if err != nil {
		return models.VariableSnapshotModel{}, fmt.Errorf("could not decode a snapshot's variables: %w", err)
	}
	variables, err = payloads.Resolve(ctx, row.InstanceID, variables)
	if err != nil {
		return models.VariableSnapshotModel{}, fmt.Errorf("could not read a snapshot's variables: %w", err)
	}
	return models.VariableSnapshotModel{
		Base: models.Base{
			ID:        models.UUID(row.ID),
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		},
		InstanceID: models.UUID(row.InstanceID),
		NodeID:     valueOr(row.NodeID),
		Variables:  variables,
		CapturedAt: row.CapturedAt,
	}, nil
}
