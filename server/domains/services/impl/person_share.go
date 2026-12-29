package impl

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

var errNoPersonShares = errors.New("this server does not share people between organizations")

// Every change below crosses from one organization to another, so each is
// written to the log with who made it and for which organization.

func (s *workflowUserService) SharePerson(ctx context.Context, organizationID, personID, to uuid.UUID) (entities.PersonShare, error) {
	if s.shares == nil {
		return entities.PersonShare{}, errNoPersonShares
	}
	if organizationID == uuid.Nil || personID == uuid.Nil || to == uuid.Nil {
		return entities.PersonShare{}, apierr.Invalidf("say who to share and with which organization")
	}
	share, err := s.shares.Share(ctx, organizationID, personID, to, callerName(ctx))
	if err != nil {
		return share, err
	}
	logShare(ctx, share, organizationID).Msg("A person was shared with another organization")
	return share, nil
}

func (s *workflowUserService) ListPersonShares(ctx context.Context, organizationID uuid.UUID) (entities.PersonShares, error) {
	if s.shares == nil {
		return entities.PersonShares{}, errNoPersonShares
	}
	if organizationID == uuid.Nil {
		return entities.PersonShares{}, apierr.Invalidf("an organization is required")
	}
	return s.shares.List(ctx, organizationID)
}

func (s *workflowUserService) AcceptPersonShare(ctx context.Context, organizationID, shareID uuid.UUID) (entities.PersonShare, error) {
	if s.shares == nil {
		return entities.PersonShare{}, errNoPersonShares
	}
	if organizationID == uuid.Nil || shareID == uuid.Nil {
		return entities.PersonShare{}, apierr.Invalidf("say which share to accept")
	}
	share, err := s.shares.Accept(ctx, organizationID, shareID, callerName(ctx))
	if err != nil {
		return share, err
	}
	logShare(ctx, share, organizationID).Msg("A person shared by another organization was accepted")
	return share, nil
}

func (s *workflowUserService) EndPersonShare(ctx context.Context, organizationID, shareID uuid.UUID, dryRun bool) (entities.ShareEnding, error) {
	if s.shares == nil {
		return entities.ShareEnding{}, errNoPersonShares
	}
	if organizationID == uuid.Nil || shareID == uuid.Nil {
		return entities.ShareEnding{}, apierr.Invalidf("say which share to end")
	}
	ending, err := s.shares.End(ctx, organizationID, shareID, !dryRun)
	if err != nil || !ending.Applied {
		return ending, err
	}
	logShare(ctx, ending.Share, organizationID).
		Int("groups_left", ending.Groups).
		Int("projects_left", ending.Projects).
		Msg("A person's share with another organization ended")
	return ending, nil
}

func logShare(ctx context.Context, share entities.PersonShare, actingFor uuid.UUID) *zerolog.Event {
	return log.Info().
		Str("share_id", share.ID.String()).
		Str("participant_id", share.Person.ID.String()).
		Str("from_organization_id", share.From.ID.String()).
		Str("to_organization_id", share.To.ID.String()).
		Str("acting_for_organization_id", actingFor.String()).
		Str("changed_by", callerName(ctx))
}

func (s *workflowUserService) UnlinkSharedPerson(ctx context.Context, organizationID, personID uuid.UUID) error {
	if s.shares == nil {
		return errNoPersonShares
	}
	if organizationID == uuid.Nil || personID == uuid.Nil {
		return apierr.Invalidf("say whom to unlink")
	}
	if err := s.shares.Unlink(ctx, organizationID, personID); err != nil {
		return err
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("person_id", personID.String()).
		Str("by", callerName(ctx)).
		Msg("A shared person was unlinked from the organization's own id and email")
	return nil
}
