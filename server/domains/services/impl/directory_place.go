package impl

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
)

// place puts the people a source placed in their unit, title, manager and
// roles, once every row is written, so a manager the same source brought in
// is there to report to. Only rows that were imported are placed: a row
// refused is somebody this import did not write.
func (s *workflowUserService) place(ctx context.Context, projectID uuid.UUID, rows []userimport.Row, summary *entities.ImportSummary) error {
	refused := map[string]bool{}
	for _, problem := range summary.Problems {
		refused[problem.Username] = true
	}
	lines := map[string]int{}
	var places []entities.DirectoryPlace
	for _, row := range rows {
		if refused[row.Username] || (!row.Place.Placed && !row.Place.RolesSet) {
			continue
		}
		lines[row.Username] = row.Line
		place := entities.DirectoryPlace{
			Username: row.Username, Placed: row.Place.Placed, Unit: row.Place.Unit,
			Title: row.Place.Title, ReportsTo: row.Place.ReportsTo,
			RolesSet: row.Place.RolesSet, Roles: row.Place.Roles,
		}
		for _, also := range row.Place.Also {
			place.Also = append(place.Also, entities.DirectoryPosition{Unit: also.Unit, Title: also.Title, ReportsTo: also.ReportsTo})
		}
		places = append(places, place)
	}
	if len(places) == 0 {
		return nil
	}
	if s.placement == nil {
		summary.Notes = append(summary.Notes, entities.ImportProblem{
			Reason: "the source names units or roles, but this server does not keep them, so nobody was placed",
		})
		return nil
	}
	outcomes, err := s.placement.Place(ctx, projectID, places)
	for _, outcome := range outcomes {
		if outcome.Moved {
			summary.Moved++
		}
		for _, note := range outcome.Notes {
			summary.Notes = append(summary.Notes, entities.ImportProblem{Line: lines[outcome.Username], Username: outcome.Username, Reason: note})
		}
		if len(outcome.Changes) == 0 {
			continue
		}
		if len(summary.Changes) >= entities.MaxImportChanges {
			summary.ChangesCut = true
			continue
		}
		summary.Changes = append(summary.Changes, entities.ImportChange{Username: outcome.Username, Change: strings.Join(outcome.Changes, "; ")})
	}
	return err
}

// written is the usernames of the rows an import wrote: every row but the
// ones refused.
func written(rows []userimport.Row, summary entities.ImportSummary) []string {
	refused := map[string]bool{}
	for _, problem := range summary.Problems {
		refused[problem.Username] = true
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if !refused[row.Username] {
			out = append(out, row.Username)
		}
	}
	return out
}
