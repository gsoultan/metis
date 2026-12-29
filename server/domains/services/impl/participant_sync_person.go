package impl

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
	"github.com/rs/zerolog/log"
)

// SyncPerson reads the source and writes the one person asked for.
//
// The whole directory is read, because a source is a feed, not something
// that can be asked about one person; only that person's row is written.
// Nobody is deactivated: one person's sync says nothing about anybody else.
func (s *participantSyncService) SyncPerson(ctx context.Context, id uuid.UUID, username string) (entities.ImportSummary, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return entities.ImportSummary{}, apierr.Invalidf("say whom to sync")
	}
	source, err := s.sources.GetWithSecrets(ctx, id)
	if err != nil {
		return entities.ImportSummary{}, err
	}
	release, err := s.claim(ctx, source)
	if err != nil {
		return entities.ImportSummary{}, err
	}
	defer release()

	fetcher, err := fetcherFor(source)
	if err != nil {
		return entities.ImportSummary{}, err
	}
	parsed, err := fetcher.Fetch(ctx)
	if err != nil {
		return entities.ImportSummary{}, err
	}
	projectID := source.Project.ID
	externalID := ""
	if person, err := s.directory.GetByUsername(ctx, projectID, username); err == nil {
		externalID = person.ExternalID
	}
	one := onePerson(parsed, username, externalID)
	if len(one.Rows) == 0 && len(one.Problems) == 0 {
		return entities.ImportSummary{}, fmt.Errorf("%w: %s does not name %s", apierr.ErrNotFound, source.Name, username)
	}
	summary, err := s.participants.write(ctx, projectID, one, boolOf(source.Config, "move_open_tasks"), nil, "sync from "+source.Name)
	if err != nil {
		return summary, err
	}
	s.markSynced(ctx, source, written(one.Rows, summary))
	return summary, nil
}

// onePerson keeps what a source said about one person: their row, found by
// username or, when the source renamed them, by external ID, and any
// problem reading it.
func onePerson(parsed userimport.Result, username, externalID string) userimport.Result {
	var one userimport.Result
	for _, row := range parsed.Rows {
		if strings.EqualFold(row.Username, username) || (externalID != "" && row.ExternalID == externalID) {
			one.Rows = append(one.Rows, row)
			break
		}
	}
	for _, problem := range parsed.Problems {
		if strings.EqualFold(problem.Username, username) {
			one.Problems = append(one.Problems, problem)
		}
	}
	return one
}

// markSynced records which source last wrote the people it wrote, and when.
// The people are written either way: failing to record when only loses the
// date People shows.
func (s *participantSyncService) markSynced(ctx context.Context, source entities.ParticipantSource, usernames []string) {
	if s.participants.placement == nil {
		return
	}
	if err := s.participants.placement.MarkSynced(ctx, source.Project.ID, source.ID, usernames, time.Now().UTC()); err != nil {
		log.Warn().Err(err).Str("source", source.Name).Msg("Could not record which people a sync wrote")
	}
}
