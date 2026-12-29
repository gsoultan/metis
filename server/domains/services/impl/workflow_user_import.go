package impl

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
	"github.com/gsoultan/metis/server/domains/services/impl/participantsource"
)

// maxCheckedRows bounds the rows a check lists. The counts cover every row;
// the list is for reading, and past a few thousand nobody reads it.
const maxCheckedRows = 2000

// csvSource reads an uploaded file, so a file is a source like the others.
type csvSource struct {
	body    []byte
	mapping userimport.Mapping
}

func (c csvSource) Fetch(context.Context) (userimport.Result, error) {
	return userimport.ParseWith(bytes.NewReader(c.body), c.mapping)
}

// sourceFor builds the reader a request describes.
//
// A database source needs a caller allowed to write queries: an
// administrator, or somebody holding the Query author role. The import is open
// to designers, and the other two sources read only what a file or a URL
// returns; this one runs the caller's SQL against a database the caller names,
// which is the power a database lookup keeps behind that role. A check asks
// the same, because it runs the same query.
func sourceFor(ctx context.Context, req entities.DirectoryImport) (participantsource.Source, error) {
	mapping := userimport.Mapping(req.Mapping)
	if err := mapping.Validate(); err != nil {
		return nil, apierr.Invalidf("%s", err.Error())
	}
	switch req.Kind {
	case "csv", "":
		if len(req.CSV) == 0 {
			return nil, apierr.Invalidf("no file was uploaded")
		}
		return csvSource{body: req.CSV, mapping: mapping}, nil
	case string(participantsource.KindHTTP):
		return participantsource.NewHTTPSource(participantsource.HTTPConfig{
			URL: req.URL, Method: req.Method, Headers: req.Headers, Mapping: mapping,
		}), nil
	case string(participantsource.KindPostgres):
		if !mayAuthorQueries(ctx) {
			return nil, apierr.Forbiddenf("importing people with a database query needs the " +
				"Query author role; ask an administrator to grant it, or to run the import")
		}
		return participantsource.NewPostgresSource(participantsource.PostgresConfig{
			DSN: req.DSN, Query: req.Query, Mapping: mapping,
		}), nil
	default:
		return nil, apierr.Invalidf("%q is not a directory source; use csv, http or postgres", req.Kind)
	}
}

// fetch reads a request's source. A source that cannot be read at all is a
// refusal, not a list of problems: nothing was read, so nothing lands.
func fetch(ctx context.Context, projectID uuid.UUID, req entities.DirectoryImport) (userimport.Result, error) {
	if projectID == uuid.Nil {
		return userimport.Result{}, apierr.Invalidf("a project is required")
	}
	if len(req.Confirmations) > userimport.MaxRows {
		return userimport.Result{}, apierr.Invalidf("at most %d confirmations, one per row", userimport.MaxRows)
	}
	source, err := sourceFor(ctx, req)
	if err != nil {
		return userimport.Result{}, err
	}
	parsed, err := source.Fetch(ctx)
	if err != nil {
		return userimport.Result{}, apierr.Invalidf("%s", err.Error())
	}
	return parsed, nil
}

// cleanRowFields checks the person-field values each row gives against the
// project's fields. A row with a value that does not fit is a problem, as a
// bad address is, and the rest still import. With no field in the mapping
// nothing is read, and a server keeping no fields is never asked.
func (s *workflowUserService) cleanRowFields(ctx context.Context, projectID uuid.UUID, parsed userimport.Result) (userimport.Result, error) {
	if !slices.ContainsFunc(parsed.Rows, func(row userimport.Row) bool { return len(row.Fields) > 0 }) {
		return parsed, nil
	}
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return parsed, err
	}
	rows := make([]userimport.Row, 0, len(parsed.Rows))
	for _, row := range parsed.Rows {
		cleaned, err := personfields.Clean(fields, row.Fields)
		if err != nil {
			parsed.Problems = append(parsed.Problems, userimport.Problem{Line: row.Line, Username: row.Username, Reason: err.Error()})
			continue
		}
		row.Fields = cleaned
		rows = append(rows, row)
	}
	parsed.Rows = rows
	return parsed, nil
}

// ImportDirectory reads a directory into a project.
//
// Deliberately not one transaction. A file is a list of independent facts about
// independent people, and rolling the whole import back because row four
// hundred had a malformed address would discard three hundred and ninety-nine
// rows that were fine. What is atomic is each person: a rename and the tasks
// it moves commit together.
func (s *workflowUserService) ImportDirectory(ctx context.Context, projectID uuid.UUID, req entities.DirectoryImport) (entities.ImportSummary, error) {
	parsed, err := fetch(ctx, projectID, req)
	if err != nil {
		return entities.ImportSummary{}, err
	}
	return s.write(ctx, projectID, parsed, req.MoveOpenTasks, req.Confirmations, importVia(req.Kind))
}

// CheckDirectoryImport works out what ImportDirectory would do with the same
// request, and writes nothing.
//
// The same fetch and the same plan an import makes, so what a check reports is
// what an import does — unless the source or the directory changes in
// between, which is why the import reports its own counts again.
func (s *workflowUserService) CheckDirectoryImport(ctx context.Context, projectID uuid.UUID, req entities.DirectoryImport) (entities.ImportCheck, error) {
	parsed, err := fetch(ctx, projectID, req)
	if err != nil {
		return entities.ImportCheck{}, err
	}
	if parsed, err = s.cleanRowFields(ctx, projectID, parsed); err != nil {
		return entities.ImportCheck{}, err
	}
	existing, err := s.participants.ListByProject(ctx, projectID, 0)
	if err != nil {
		return entities.ImportCheck{}, err
	}
	shared, existing, err := s.splitShared(ctx, projectID, existing, parsed.Rows, req.Confirmations)
	if err != nil {
		return entities.ImportCheck{}, err
	}

	check := entities.ImportCheck{
		Read:   len(parsed.Rows) + len(parsed.Problems),
		Counts: map[string]int{},
		Fields: parsed.Fields,
		Sample: parsed.Sample,
		Rows:   []entities.CheckedRow{},
	}
	if check.Fields == nil {
		check.Fields = []string{}
	}
	var rows []entities.CheckedRow
	for _, problem := range parsed.Problems {
		check.Counts["invalid"]++
		rows = append(rows, entities.CheckedRow{Line: problem.Line, Outcome: "invalid", Username: problem.Username, Detail: problem.Reason})
	}
	for _, conflict := range shared.Conflicts {
		check.Counts[string(userimport.OutcomeConflict)]++
		rows = append(rows, entities.CheckedRow{Line: conflict.Line, Outcome: string(userimport.OutcomeConflict), Username: conflict.Username, Detail: conflict.Reason})
	}
	for _, m := range shared.Matches {
		check.Counts[string(userimport.OutcomeShared)]++
		rows = append(rows, checkedShared(m))
	}
	for _, q := range shared.Questions {
		check.Counts[string(userimport.OutcomeConfirm)]++
		rows = append(rows, checkedQuestion(q))
	}
	for _, plan := range userimport.Plan(existing, shared.Rest) {
		check.Counts[string(plan.Outcome)]++
		if plan.Outcome == userimport.OutcomeUnchanged {
			continue
		}
		row := entities.CheckedRow{
			Line:        plan.Row.Line,
			Outcome:     string(plan.Outcome),
			Username:    plan.Row.Username,
			ExternalID:  plan.Row.ExternalID,
			DisplayName: plan.Row.DisplayName,
			Email:       plan.Row.Email,
			Detail:      detailOf(plan),
		}
		if plan.Outcome == userimport.OutcomeRenamed {
			if row.OpenTasks, err = s.participants.CountOpenTasksNaming(ctx, projectID, plan.Person.Username); err != nil {
				return entities.ImportCheck{}, err
			}
		}
		rows = append(rows, row)
	}
	withPositions(rows, parsed.Rows)
	sortCheckedRows(rows)
	if len(rows) > maxCheckedRows {
		rows, check.Truncated = rows[:maxCheckedRows], true
	}
	check.Rows = append(check.Rows, rows...)
	return check, nil
}

// write applies what a source produced, row by row.
//
// An import is additive: somebody absent from the source is left alone, not
// deactivated. A partial file is far more common than a complete one, and
// taking people's work away because a file did not mention them is a change
// nobody asked for and nobody would see.
//
// answers confirm, or deny, that rows are the shared people a check asked
// about. A sync gives none: its rows that need one are reported and left
// out until an import answers.
//
// via names the import or sync, for the record of how somebody shared with
// the organization was linked.
func (s *workflowUserService) write(ctx context.Context, projectID uuid.UUID, parsed userimport.Result, moveOpenTasks bool, answers []entities.SharedConfirmation, via string) (entities.ImportSummary, error) {
	parsed, err := s.cleanRowFields(ctx, projectID, parsed)
	if err != nil {
		return entities.ImportSummary{}, err
	}
	existing, err := s.participants.ListByProject(ctx, projectID, 0)
	if err != nil {
		return entities.ImportSummary{Problems: problemsFrom(parsed.Problems)}, err
	}
	shared, existing, err := s.splitShared(ctx, projectID, existing, parsed.Rows, answers)
	if err != nil {
		return entities.ImportSummary{Problems: problemsFrom(parsed.Problems)}, err
	}
	summary := entities.ImportSummary{Problems: problemsFrom(append(parsed.Problems, shared.Conflicts...))}
	// Groups already ensured in this source, so a directory where four
	// hundred people are in "approvers" looks the group up once.
	groups := map[string]uuid.UUID{}

	refuse := func(row userimport.Row, reason string) {
		summary.Problems = append(summary.Problems, entities.ImportProblem{Line: row.Line, Username: row.Username, Reason: reason})
	}

	askShared(shared.Questions, &summary)
	s.writeShared(ctx, projectID, shared.Matches, groups, via, &summary)
	for _, plan := range userimport.Plan(existing, shared.Rest) {
		row := plan.Row
		elsewhere := plan.Person != nil && plan.Person.Project != nil && plan.Person.Project.ID != projectID
		switch plan.Outcome {
		case userimport.OutcomeConflict:
			refuse(row, plan.Reason)
			continue
		case userimport.OutcomeRenamed:
			if elsewhere {
				refuse(row, fmt.Sprintf("renamed from %q in the source, but another project of the organization brought them in; rename them there", plan.Person.Username))
				continue
			}
			moved, err := s.rename(ctx, projectID, plan, moveOpenTasks)
			if err != nil {
				refuse(row, err.Error())
				continue
			}
			summary.Renamed++
			summary.TasksMoved += moved
		}

		created, err := s.participants.Upsert(ctx, entities.WorkflowUser{
			Project:     &entities.Project{ID: projectID},
			Username:    row.Username,
			ExternalID:  row.ExternalID,
			DisplayName: row.DisplayName,
			Email:       row.Email,
			Active:      row.Active,
			Fields:      row.Fields,
		})
		if err != nil {
			// One person failing is that row's problem, reported where
			// somebody can find it. The source carries on.
			refuse(row, reasonFor(err))
			continue
		}
		if !created && (elsewhere || plan.Person == nil) {
			// The row landed on somebody another project brought in: their
			// home project decides who they are, and this row only adds
			// them here and sets their fields.
			note, linked, err := s.homedElsewhere(ctx, projectID, row, plan.Person)
			if err != nil {
				refuse(row, reasonFor(err))
				continue
			}
			if linked {
				summary.Linked++
			} else {
				summary.Unchanged++
			}
			if note != "" {
				summary.Notes = append(summary.Notes, entities.ImportProblem{Line: row.Line, Username: row.Username, Reason: note})
			}
			if err := s.joinGroups(ctx, projectID, row, groups, &summary); err != nil {
				refuse(row, reasonFor(err))
			}
			continue
		}
		switch {
		case created:
			summary.Created++
		case plan.Outcome == userimport.OutcomeUnchanged:
			summary.Unchanged++
		case plan.Outcome == userimport.OutcomeUpdate, plan.Outcome == userimport.OutcomeLinked:
			summary.Updated++
		}

		if err := s.joinGroups(ctx, projectID, row, groups, &summary); err != nil {
			refuse(row, reasonFor(err))
		}
	}
	if err := s.place(ctx, projectID, append(shared.Rest, sharedRows(shared.Matches)...), &summary); err != nil {
		return summary, err
	}
	sortProblems(summary.Problems)
	sortProblems(summary.Notes)
	return summary, nil
}

// homedElsewhere reads who a row landed on when the write made nobody new
// and the project had no record of its own: somebody another project of the
// organization brought in. linked is true when the project did not reach
// them before; note says what the row said differently from their record.
func (s *workflowUserService) homedElsewhere(ctx context.Context, projectID uuid.UUID, row userimport.Row, before *entities.WorkflowUser) (note string, linked bool, err error) {
	person, err := s.participants.GetByUsername(ctx, projectID, row.Username)
	if err != nil {
		return "", false, err
	}
	if person.Project == nil || person.Project.ID == projectID {
		// The project's own record after all, written as any other.
		return "", false, nil
	}
	var differs []string
	if row.DisplayName != "" && row.DisplayName != person.DisplayName {
		differs = append(differs, "name")
	}
	if row.Email != "" && !strings.EqualFold(row.Email, person.Email) {
		differs = append(differs, "email")
	}
	if row.Active != person.Active {
		differs = append(differs, "active")
	}
	if row.ExternalID != "" && row.ExternalID != person.ExternalID {
		differs = append(differs, "external ID")
	}
	if len(differs) > 0 {
		note = fmt.Sprintf("the %s differs from the record in their home project, which decides it; change it there", strings.Join(differs, ", "))
	}
	return note, before == nil, nil
}

// rename applies a rename the source reported. One that would leave open
// tasks addressed to the old username is applied only when the caller said to
// move them: otherwise that work would sit in nobody's inbox.
func (s *workflowUserService) rename(ctx context.Context, projectID uuid.UUID, plan userimport.Planned, moveOpenTasks bool) (int, error) {
	from := plan.Person.Username
	open, err := s.participants.CountOpenTasksNaming(ctx, projectID, from)
	if err != nil {
		return 0, err
	}
	if open > 0 && !moveOpenTasks {
		return 0, fmt.Errorf("renamed from %q in the source, but %d open task(s) name %q; import again with their tasks moved to rename them", from, open, from)
	}
	return s.participants.Rename(ctx, projectID, plan.Person.ID, plan.Row.Username, open > 0)
}

// detailOf says, in words, what importing a planned row would do.
func detailOf(plan userimport.Planned) string {
	if plan.Outcome == userimport.OutcomeConflict {
		return plan.Reason
	}
	detail := ""
	for i, change := range plan.Changes {
		if i > 0 {
			detail += "; "
		}
		detail += change
	}
	return detail
}

// withPositions adds to each checked person the lines that named them and
// the positions their rows give, so a check of a source listing people once
// per position shows one person with each of them.
func withPositions(checked []entities.CheckedRow, rows []userimport.Row) {
	byLine := make(map[int]userimport.Row, len(rows))
	for _, row := range rows {
		byLine[row.Line] = row
	}
	for i := range checked {
		row, ok := byLine[checked[i].Line]
		if !ok || checked[i].Outcome == "invalid" {
			continue
		}
		checked[i].Lines = row.Lines
		if !row.Place.Placed || row.Place.Unit == "" {
			continue
		}
		checked[i].Positions = append(checked[i].Positions, entities.CheckedPosition{Unit: row.Place.Unit, Title: row.Place.Title, ReportsTo: row.Place.ReportsTo, Main: true})
		for _, also := range row.Place.Also {
			checked[i].Positions = append(checked[i].Positions, entities.CheckedPosition{Unit: also.Unit, Title: also.Title, ReportsTo: also.ReportsTo})
		}
	}
}

func sortCheckedRows(rows []entities.CheckedRow) {
	slices.SortStableFunc(rows, func(a, b entities.CheckedRow) int { return a.Line - b.Line })
}

func sortProblems(problems []entities.ImportProblem) {
	slices.SortStableFunc(problems, func(a, b entities.ImportProblem) int { return a.Line - b.Line })
}

// importVia names an import by hand for the record of how somebody shared
// with the organization was linked: "import (csv)".
func importVia(kind string) string {
	if kind == "" {
		return "import"
	}
	return "import (" + kind + ")"
}
