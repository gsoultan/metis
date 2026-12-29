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

var errNoUnitShares = errors.New("this server does not share units between organizations")

// Every change below crosses from one organization to another, so each is
// written to the log with who made it and for which organization.

func (s *workflowUserService) ShareUnit(ctx context.Context, organizationID, unitID, to uuid.UUID) (entities.UnitShare, error) {
	if s.unitShares == nil {
		return entities.UnitShare{}, errNoUnitShares
	}
	if organizationID == uuid.Nil || unitID == uuid.Nil || to == uuid.Nil {
		return entities.UnitShare{}, apierr.Invalidf("say which unit to share and with which organization")
	}
	share, err := s.unitShares.Share(ctx, organizationID, unitID, to, callerName(ctx))
	if err != nil {
		return share, err
	}
	logUnitShare(ctx, share, organizationID).Msg("A unit was shared with another organization")
	return share, nil
}

func (s *workflowUserService) ListUnitShares(ctx context.Context, organizationID uuid.UUID) (entities.UnitShares, error) {
	if s.unitShares == nil {
		return entities.UnitShares{}, errNoUnitShares
	}
	if organizationID == uuid.Nil {
		return entities.UnitShares{}, apierr.Invalidf("an organization is required")
	}
	return s.unitShares.List(ctx, organizationID)
}

func (s *workflowUserService) AcceptUnitShare(ctx context.Context, organizationID, shareID uuid.UUID) (entities.UnitShare, error) {
	if s.unitShares == nil {
		return entities.UnitShare{}, errNoUnitShares
	}
	if organizationID == uuid.Nil || shareID == uuid.Nil {
		return entities.UnitShare{}, apierr.Invalidf("say which unit share to accept")
	}
	share, err := s.unitShares.Accept(ctx, organizationID, shareID, callerName(ctx))
	if err != nil {
		return share, err
	}
	logUnitShare(ctx, share, organizationID).
		Int("people", share.People).
		Int("not_shared", len(share.NotShared)).
		Msg("A unit shared by another organization was accepted")
	return share, nil
}

func (s *workflowUserService) EndUnitShare(ctx context.Context, organizationID, shareID uuid.UUID, dryRun bool) (entities.UnitShareEnding, error) {
	if s.unitShares == nil {
		return entities.UnitShareEnding{}, errNoUnitShares
	}
	if organizationID == uuid.Nil || shareID == uuid.Nil {
		return entities.UnitShareEnding{}, apierr.Invalidf("say which unit share to end")
	}
	ending, err := s.unitShares.End(ctx, organizationID, shareID, !dryRun)
	if err != nil || !ending.Applied {
		return ending, err
	}
	logUnitShare(ctx, ending.Share, organizationID).
		Int("people_unshared", ending.People).
		Int("groups_left", ending.Groups).
		Int("projects_left", ending.Projects).
		Msg("A unit's share with another organization ended")
	return ending, nil
}

func logUnitShare(ctx context.Context, share entities.UnitShare, actingFor uuid.UUID) *zerolog.Event {
	return log.Info().
		Str("unit_share_id", share.ID.String()).
		Str("unit_id", share.Unit.ID.String()).
		Str("from_organization_id", share.From.ID.String()).
		Str("to_organization_id", share.To.ID.String()).
		Str("acting_for_organization_id", actingFor.String()).
		Str("changed_by", callerName(ctx))
}
