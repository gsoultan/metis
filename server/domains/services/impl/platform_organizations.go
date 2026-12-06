package impl

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

// What the server's log says of an organization's suspension.
const (
	organizationSuspended   = "The platform team suspended an organization."
	organizationReactivated = "The platform team reactivated an organization."
)

// maxSuspensionReason is the longest reason kept, as the column holds it.
const maxSuspensionReason = 1024

func (s *platformTeamService) ListPlatformOrganizations(ctx context.Context) ([]entities.PlatformOrganization, error) {
	if _, err := s.requireTeam(ctx); err != nil {
		return nil, err
	}
	return s.orgs.ListForPlatform(ctx)
}

func (s *platformTeamService) SuspendOrganization(ctx context.Context, id uuid.UUID, reason string) error {
	caller, err := s.requireTeam(ctx)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return apierr.Invalidf("a reason is required: it is kept with the suspension, for whoever reactivates it")
	}
	if utf8.RuneCountInString(reason) > maxSuspensionReason || len(reason) > maxSuspensionReason {
		return apierr.Invalidf("a reason is at most %d characters", maxSuspensionReason)
	}
	if err := s.orgs.Suspend(ctx, id, caller.Username, reason, s.now()); err != nil {
		return err
	}
	s.suspensionChanged()
	log.Info().Str("actor_id", caller.ID.String()).Str("actor", caller.Username).
		Str("organization", id.String()).Str("reason", reason).Msg(organizationSuspended)
	return nil
}

func (s *platformTeamService) ReactivateOrganization(ctx context.Context, id uuid.UUID) error {
	caller, err := s.requireTeam(ctx)
	if err != nil {
		return err
	}
	since, err := s.orgs.Reactivate(ctx, id)
	if err != nil {
		return err
	}
	s.suspensionChanged()
	log.Info().Str("actor_id", caller.ID.String()).Str("actor", caller.Username).
		Str("organization", id.String()).Dur("suspended_for", s.now().Sub(since).Round(time.Second)).
		Msg(organizationReactivated)
	return nil
}
