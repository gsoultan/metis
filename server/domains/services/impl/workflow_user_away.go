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

// Bounds on a time away: a note fits its column, and a time away ends within
// two years, so a mistyped year does not take somebody out of every rule for
// good.
const (
	maxAwayNoteLength = 500
	maxAwayLength     = 2 * 366 * 24 * time.Hour
)

// SetWorkflowUserAway sets, or with nil clears, when one of the project's
// people is away. It moves none of their tasks: a task already offered stays
// offered, and is offered again only when somebody asks.
func (s *workflowUserService) SetWorkflowUserAway(ctx context.Context, projectID, id uuid.UUID, away *entities.Away) error {
	if projectID == uuid.Nil {
		return apierr.Invalidf("a project is required")
	}
	if id == uuid.Nil {
		return apierr.Invalidf("a participant is required")
	}
	if away != nil {
		cleaned, err := cleanAway(*away, time.Now())
		if err != nil {
			return err
		}
		away = &cleaned
	}
	if err := s.participants.SetAway(ctx, projectID, id, away); err != nil {
		return err
	}
	by := ""
	if caller := signedIn(ctx); caller != nil {
		by = caller.Username
	}
	event := log.Info().
		Str("project_id", projectID.String()).
		Str("participant_id", id.String()).
		Str("set_by", by)
	if away == nil {
		event.Msg("A person is no longer marked away")
		return nil
	}
	event.Time("away_from", away.From).Time("away_until", away.Until).Msg("A person was marked away")
	return nil
}

// cleanAway refuses a time away that ends before it starts, has already
// ended, or runs past the bound, and trims the note.
func cleanAway(away entities.Away, now time.Time) (entities.Away, error) {
	if away.Until.IsZero() {
		return entities.Away{}, apierr.Invalidf("say when they are back: {\"away\": {\"until\": \"2027-01-10T00:00:00Z\"}}")
	}
	if !away.Until.After(now) {
		return entities.Away{}, apierr.Invalidf("the time away ends at %s, which has passed", away.Until.Format(time.RFC3339))
	}
	start := away.From
	if start.IsZero() {
		start = now
	}
	if !away.Until.After(start) {
		return entities.Away{}, apierr.Invalidf("the time away ends before it starts")
	}
	if away.Until.Sub(start) > maxAwayLength {
		return entities.Away{}, apierr.Invalidf("a time away lasts at most two years")
	}
	away.Note = strings.TrimSpace(away.Note)
	if len(away.Note) > maxAwayNoteLength || !utf8.ValidString(away.Note) {
		return entities.Away{}, apierr.Invalidf("the note is longer than %d bytes or is not text", maxAwayNoteLength)
	}
	return away, nil
}
