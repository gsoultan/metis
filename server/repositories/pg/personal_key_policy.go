package pg

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/personalkeypolicy"
	"github.com/gsoultan/metis/server/repositories/store/project"
)

type personalKeyPolicyRepository struct {
	conn *db.Conn
}

// NewPersonalKeyPolicyRepository keeps organizations' personal key policies
// in the main database.
//
// Not scoped by tenant: the policy is read when a person's key is presented,
// before there is a tenant. Every read and write names the organization.
func NewPersonalKeyPolicyRepository(conn *db.Conn) contracts.PersonalKeyPolicyRepository {
	return &personalKeyPolicyRepository{conn: conn}
}

func (r *personalKeyPolicyRepository) Get(ctx context.Context, organizationID uuid.UUID) (entities.PersonalKeyPolicy, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return entities.PersonalKeyPolicy{}, err
	}
	row, found, err := personalkeypolicy.New().
		Where(personalkeypolicy.OrganizationID.Eq(organizationID)).
		One(ctx, ex)
	if err != nil {
		return entities.PersonalKeyPolicy{}, fmt.Errorf("could not read the personal key policy: %w", err)
	}
	if !found {
		return entities.DefaultPersonalKeyPolicy(organizationID), nil
	}
	policy := entities.PersonalKeyPolicy{
		OrganizationID: organizationID,
		KeysOn:         !row.KeysOff,
		MaxDays:        int(row.MaxDays),
		UpdatedBy:      row.UpdatedBy,
	}
	updated := row.UpdatedAt
	policy.UpdatedAt = &updated
	if at, ok := row.CapFrom.Get(); ok {
		policy.CapFrom = &at
	}
	if at, ok := row.CappedAt.Get(); ok {
		policy.CappedAt = &at
	}
	return policy, nil
}

func (r *personalKeyPolicyRepository) Put(ctx context.Context, policy entities.PersonalKeyPolicy) error {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	row, found, err := personalkeypolicy.New().
		Where(personalkeypolicy.OrganizationID.Eq(policy.OrganizationID)).
		One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the personal key policy: %w", err)
	}
	if !found {
		ins := personalkeypolicy.Create()
		ins.SetID(uuid.Must(uuid.NewV7()))
		ins.SetOrganizationID(policy.OrganizationID)
		ins.SetKeysOff(!policy.KeysOn)
		ins.SetMaxDays(int64(policy.MaxDays))
		ins.SetUpdatedBy(policy.UpdatedBy)
		if policy.CapFrom != nil && policy.CappedAt != nil {
			ins.SetCapFrom(policy.CapFrom.UTC())
			ins.SetCappedAt(policy.CappedAt.UTC())
		}
		if _, err := ins.Insert(ctx, ex); err != nil {
			return fmt.Errorf("could not record the personal key policy: %w", err)
		}
		return nil
	}
	mut := personalkeypolicy.Mutate(row)
	mut.SetKeysOff(!policy.KeysOn)
	mut.SetMaxDays(int64(policy.MaxDays))
	mut.SetUpdatedBy(policy.UpdatedBy)
	mut.SetUpdatedAtNow()
	if policy.CapFrom != nil && policy.CappedAt != nil {
		mut.SetCapFrom(policy.CapFrom.UTC())
		mut.SetCappedAt(policy.CappedAt.UTC())
	}
	if err := mut.Update(ctx, ex); err != nil {
		return fmt.Errorf("could not record the personal key policy: %w", err)
	}
	return nil
}

func (r *personalKeyPolicyRepository) OrganizationOf(ctx context.Context, projectID uuid.UUID) (uuid.UUID, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	row, found, err := project.New().Where(project.ID.Eq(projectID)).One(ctx, ex)
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not read the project: %w", err)
	}
	if !found {
		return uuid.Nil, fmt.Errorf("%w: no such project", apierr.ErrNotFound)
	}
	return row.OrganizationID, nil
}
