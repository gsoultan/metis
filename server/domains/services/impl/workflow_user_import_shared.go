package impl

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
)

// splitShared sets apart the rows that name people other organizations share
// with the project's organization, and returns the project's own people for
// Plan to decide the rest against.
//
// A shared person is somebody else's to say who they are: the rows that name
// them are matched here, by the organization's own id or email for them, or
// by email or username only once somebody confirmed it, and never written
// as a person of this organization.
func (s *workflowUserService) splitShared(ctx context.Context, projectID uuid.UUID, existing []entities.WorkflowUser, rows []userimport.Row, answers []entities.SharedConfirmation) (userimport.SharedPlan, []entities.WorkflowUser, error) {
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
	return userimport.MatchShared(shared, own, rows, answers), own, nil
}

// writeShared applies the rows that name shared people: each is put on the
// project's list, linked to the organization's id for them when the row has
// one, and the row's email recorded as the organization's own address for
// them, and put in the groups the row names. The person-field values the
// row gives are the organization's own for them, kept on the share. Their
// name and whether they are active stay as their home organization has
// them; a row that says otherwise is noted.
//
// via names the import, for the record of how somebody was linked.
func (s *workflowUserService) writeShared(ctx context.Context, projectID uuid.UUID, matches []userimport.SharedMatch, groups map[string]uuid.UUID, via string, summary *entities.ImportSummary) {
	by := callerName(ctx)
	for _, m := range matches {
		if _, err := s.links.Link(ctx, projectID, m.Person.ID, m.Row.ExternalID, strings.TrimSpace(m.Row.Email), by, via); err != nil {
			summary.Problems = append(summary.Problems, entities.ImportProblem{Line: m.Row.Line, Username: m.Row.Username, Reason: reasonFor(err)})
			continue
		}
		if len(m.Row.Fields) > 0 {
			if _, err := s.participants.SetFields(ctx, projectID, m.Person.ID, m.Row.Fields); err != nil {
				// They are on the list already; the row's groups still apply.
				summary.Problems = append(summary.Problems, entities.ImportProblem{Line: m.Row.Line, Username: m.Row.Username,
					Reason: "their fields were not set: " + reasonFor(err)})
			}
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

// askShared reports the rows an import left out because nobody has said
// whether they are the shared person they may be. A scheduled sync never
// answers, so its rows wait here until an import with an answer.
func askShared(questions []userimport.SharedQuestion, summary *entities.ImportSummary) {
	for _, q := range questions {
		summary.Confirm++
		summary.Problems = append(summary.Problems, entities.ImportProblem{Line: q.Row.Line, Username: q.Row.Username,
			Reason: q.Detail() + " in an import before it is brought in"})
	}
}

// checkedQuestion is what a check says of a row to confirm.
func checkedQuestion(q userimport.SharedQuestion) entities.CheckedRow {
	candidate := q.Candidate()
	return entities.CheckedRow{
		Line:        q.Row.Line,
		Outcome:     string(userimport.OutcomeConfirm),
		Username:    q.Row.Username,
		ExternalID:  q.Row.ExternalID,
		DisplayName: q.Row.DisplayName,
		Email:       q.Row.Email,
		Detail:      q.Detail(),
		Candidate:   &candidate,
	}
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
