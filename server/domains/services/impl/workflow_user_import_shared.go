package impl

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
)

// splitShared sets apart the rows that name people other organizations share
// with the project's organization, and returns the project's own people for
// Plan to decide the rest against.
//
// A shared person is somebody else's to say who they are: the rows that name
// them are matched here, by the organization's id for them, email or
// username, and never written as a person of this organization.
func (s *workflowUserService) splitShared(ctx context.Context, projectID uuid.UUID, existing []entities.WorkflowUser, rows []userimport.Row) (userimport.SharedPlan, []entities.WorkflowUser, error) {
	if s.links == nil {
		return userimport.SharedPlan{Rest: rows}, existing, nil
	}
	shared, err := s.links.SharedWith(ctx, projectID)
	if err != nil {
		return userimport.SharedPlan{}, nil, err
	}
	if len(shared) == 0 {
		return userimport.SharedPlan{Rest: rows}, existing, nil
	}
	isShared := make(map[uuid.UUID]bool, len(shared))
	for _, person := range shared {
		isShared[person.ID] = true
	}
	own := make([]entities.WorkflowUser, 0, len(existing))
	for _, person := range existing {
		if !isShared[person.ID] {
			own = append(own, person)
		}
	}
	return userimport.MatchShared(shared, own, rows), own, nil
}

// writeShared applies the rows that name shared people: each is put on the
// project's list, linked to the organization's id for them when the row has
// one, and put in the groups the row names. Their name, email, whether they
// are active and their fields stay as their home organization has them; a
// row that says otherwise is noted.
func (s *workflowUserService) writeShared(ctx context.Context, projectID uuid.UUID, matches []userimport.SharedMatch, groups map[string]uuid.UUID, summary *entities.ImportSummary) {
	for _, m := range matches {
		if _, err := s.links.Link(ctx, projectID, m.Person.ID, m.Row.ExternalID); err != nil {
			summary.Problems = append(summary.Problems, entities.ImportProblem{Line: m.Row.Line, Username: m.Row.Username, Reason: reasonFor(err)})
			continue
		}
		summary.Shared++
		if note := m.Note(); note != "" {
			summary.Notes = append(summary.Notes, entities.ImportProblem{Line: m.Row.Line, Username: m.Row.Username, Reason: note})
		}
		if err := s.joinGroupsOf(ctx, projectID, m.Person.ID, m.Row.Groups, groups, summary); err != nil {
			summary.Problems = append(summary.Problems, entities.ImportProblem{Line: m.Row.Line, Username: m.Row.Username, Reason: reasonFor(err)})
		}
	}
}

// sharedRows are the matched rows as a source gave them, under the shared
// people's usernames, for placing them once every row is written.
func sharedRows(matches []userimport.SharedMatch) []userimport.Row {
	rows := make([]userimport.Row, 0, len(matches))
	for _, m := range matches {
		rows = append(rows, m.Row)
	}
	return rows
}

// checkedShared is what a check says of a row that names a shared person.
func checkedShared(m userimport.SharedMatch) entities.CheckedRow {
	return entities.CheckedRow{
		Line:        m.Row.Line,
		Outcome:     string(userimport.OutcomeShared),
		Username:    m.Row.Username,
		ExternalID:  m.Row.ExternalID,
		DisplayName: m.Person.DisplayName,
		Email:       m.Person.Email,
		Detail:      m.Detail(),
	}
}

// sharedIDs is the people other organizations share with the project's
// organization, by id: theirs to deactivate, never a sync's of this one.
func (s *workflowUserService) sharedIDs(ctx context.Context, projectID uuid.UUID) (map[uuid.UUID]bool, error) {
	if s.links == nil {
		return nil, nil
	}
	shared, err := s.links.SharedWith(ctx, projectID)
	if err != nil {
		return nil, err
	}
	ids := make(map[uuid.UUID]bool, len(shared))
	for _, person := range shared {
		ids[person.ID] = true
	}
	return ids, nil
}
