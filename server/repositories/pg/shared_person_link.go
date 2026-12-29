package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

type sharedPersonLinkRepository struct {
	conn
}

// NewSharedPersonLinkRepository lets a directory import reach the people
// other organizations share with a project's organization.
func NewSharedPersonLinkRepository(c *db.Conn) contracts.SharedPersonLinkRepository {
	return &sharedPersonLinkRepository{conn: conn{conn: c}}
}

// SharedWith returns the people shared with the project's organization that
// it accepted: who they are, their home organization, and the organization's
// own id for them. A share still waiting is nobody here yet.
func (r *sharedPersonLinkRepository) SharedWith(ctx context.Context, projectID uuid.UUID) ([]entities.SharedPerson, error) {
	if err := r.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return nil, err
	}
	shares, err := everyRow[personshare.Row](ctx, ex, personshare.New().
		Where(personshare.ToOrganizationID.Eq(organization), personshare.AcceptedAt.IsNotNull()))
	if err != nil {
		return nil, fmt.Errorf("could not read the people shared with the organization: %w", err)
	}
	if len(shares) == 0 {
		return nil, nil
	}
	return sharedPeopleFrom(ctx, ex, shares)
}

// sharedPeopleFrom reads the people and home organizations of shares. A
// person deleted at home is left out: the share outlives them only until the
// cascade, and nobody is matched to somebody who is gone.
func sharedPeopleFrom(ctx context.Context, ex runtime.Executor, shares []personshare.Row) ([]entities.SharedPerson, error) {
	from := make(map[[16]byte][16]byte, len(shares))
	ids := make([][16]byte, 0, len(shares))
	for _, share := range shares {
		from[share.WorkflowUserID] = share.FromOrganizationID
		ids = append(ids, share.WorkflowUserID)
	}
	people, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().Where(workflowuser.ID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the shared people: %w", err)
	}
	homes, err := organizationNames(ctx, ex, from)
	if err != nil {
		return nil, err
	}
	byPerson := make(map[[16]byte]workflowuser.Row, len(people))
	for _, p := range people {
		byPerson[p.ID] = p
	}
	out := make([]entities.SharedPerson, 0, len(shares))
	for _, share := range shares {
		person, ok := byPerson[share.WorkflowUserID]
		if !ok {
			continue
		}
		out = append(out, entities.SharedPerson{
			ID: person.ID, Username: person.Username, DisplayName: valueOr(person.DisplayName),
			Email: valueOr(person.Email), Active: person.Active,
			From:              entities.OrganizationRef{ID: share.FromOrganizationID, Name: homes[share.FromOrganizationID]},
			ExternalID:        valueOr(share.ExternalID),
			OrganizationEmail: valueOr(share.Email),
		})
	}
	return out, nil
}

// Link puts a shared person on the project's list, so the project keeps
// reaching them whatever its scope is set to later, and records externalID
// and email as the organization's own for them when they are given.
//
// Nothing of the person's own record is written: who they are is their home
// organization's to say.
func (r *sharedPersonLinkRepository) Link(ctx context.Context, projectID, personID uuid.UUID, externalID, email string, by, via string) (bool, error) {
	if err := r.requireProjectInTenant(ctx, projectID); err != nil {
		return false, err
	}
	var linked bool
	err := r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		share, err := acceptedShareOf(txCtx, ex, projectID, personID)
		if err != nil {
			return err
		}
		reached, err := projectReaches(txCtx, ex, projectID, personID)
		if err != nil {
			return err
		}
		if err := keepInProject(txCtx, ex, projectID, personID); err != nil {
			return err
		}
		linked = !reached
		return recordOwn(txCtx, ex, share, externalID, email, by, via)
	})
	return linked, err
}

// acceptedShareOf reads the accepted share of a person with the project's
// organization, under lock, so the id it records is not raced.
func acceptedShareOf(ctx context.Context, ex runtime.Executor, projectID, personID uuid.UUID) (personshare.Row, error) {
	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return personshare.Row{}, err
	}
	share, found, err := personshare.New().
		Where(
			personshare.WorkflowUserID.Eq(personID),
			personshare.ToOrganizationID.Eq(organization),
			personshare.AcceptedAt.IsNotNull(),
		).
		ForNoKeyUpdate().
		One(ctx, ex)
	if err != nil {
		return personshare.Row{}, fmt.Errorf("could not read the share: %w", err)
	}
	if !found {
		return personshare.Row{}, fmt.Errorf("%w: nobody of that id is shared with the organization", apierr.ErrNotFound)
	}
	return share, nil
}

// recordOwn keeps the organization's own id and email for a shared person.
// An empty one says nothing, and leaves the one recorded before. The first
// one recorded also records who linked them, when and how; a later change
// to either keeps that.
func recordOwn(ctx context.Context, ex runtime.Executor, share personshare.Row, externalID, email, by, via string) error {
	newID := externalID != "" && valueOr(share.ExternalID) != externalID
	newEmail := email != "" && valueOr(share.Email) != email
	if !newID && !newEmail {
		return nil
	}
	var m personshare.Mut
	if newID {
		m.SetExternalID(externalID)
	}
	if newEmail {
		m.SetEmail(email)
	}
	if _, linked := share.LinkedAt.Get(); !linked {
		m.SetLinkedAtNow()
		setOrNullString(m.SetLinkedBy, m.SetLinkedByNull, by)
		setOrNullString(m.SetLinkedVia, m.SetLinkedViaNull, via)
	}
	m.SetUpdatedAtNow()
	_, err := personshare.New().Where(personshare.ID.Eq(share.ID)).UpdateAll(ctx, ex, m)
	if errors.Is(err, runtime.ErrConflict) {
		return apierr.Invalidf("another person shared with the organization already has external ID %q", externalID)
	}
	if err != nil {
		return fmt.Errorf("could not record the external ID of the shared person: %w", err)
	}
	return nil
}
