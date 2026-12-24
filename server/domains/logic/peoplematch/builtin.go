package peoplematch

import (
	"slices"

	"github.com/gsoultan/metis/server/domains/entities"
)

// builtinFields are the details every person has without the project
// defining a field: their title, who they report to and their roles. They
// read as fields so every test a rule makes of a field, same_as_starter and
// a chain of levels among them, works on them unchanged.
//
// Their position is builtinPosition, which no field a project defines has, so
// a rule tells the built-in detail from a project's own field of that key.
var builtinFields = []entities.PersonField{
	{Key: entities.MatchTitle, Label: "Title", Kind: entities.PersonFieldText, Position: builtinPosition},
	{Key: entities.MatchReportsTo, Label: "Reports to", Kind: entities.PersonFieldPerson, Position: builtinPosition},
	{Key: entities.MatchRoles, Label: "Roles", Kind: entities.PersonFieldText, Position: builtinPosition},
}

const builtinPosition = -1

// BuiltinFields lists the built-in details, for a picker of what a rule can
// test.
func BuiltinFields() []entities.PersonField { return slices.Clone(builtinFields) }

// isBuiltin reports whether key reads a built-in detail here: one of them,
// and not a field the project defined under the same key.
func isBuiltin(byKey map[string]entities.PersonField, key string) bool {
	field, ok := byKey[key]
	return ok && field.Position == builtinPosition
}

// builtinValues is what a person holds for a built-in detail: every title of
// a position they hold now, the manager of their main position, or each of
// their roles.
func builtinValues(person entities.WorkflowUser, key string) []string {
	switch key {
	case entities.MatchTitle:
		var titles []string
		for _, p := range person.Positions {
			if p.Held && p.Title != "" {
				titles = append(titles, p.Title)
			}
		}
		return titles
	case entities.MatchReportsTo:
		if manager := mainManager(person); manager != "" {
			return []string{manager}
		}
		return nil
	case entities.MatchRoles:
		return person.Roles
	}
	return nil
}

// mainManager is the username of who a person reports to in their main
// position, or empty.
func mainManager(person entities.WorkflowUser) string {
	main, ok := entities.MainPosition(person.Positions)
	if !ok || main.ReportsTo == nil {
		return ""
	}
	return main.ReportsTo.Username
}

// mainTitle is a person's title in their main position, or empty.
func mainTitle(person entities.WorkflowUser) string {
	main, ok := entities.MainPosition(person.Positions)
	if !ok {
		return ""
	}
	return main.Title
}

// withBuiltins adds to a person's details, in the shape a rule reads a
// starter or a named person, the built-in ones the project has no field
// for: the title and manager of their main position. Roles are a list and a
// starter's detail is one value, so they are not added.
func withBuiltins(out map[string]string, person entities.WorkflowUser, fields []entities.PersonField) map[string]string {
	byKey := fieldsByKey(fields)
	if isBuiltin(byKey, entities.MatchTitle) {
		if title := mainTitle(person); title != "" {
			out[entities.MatchTitle] = title
		}
	}
	if isBuiltin(byKey, entities.MatchReportsTo) {
		if manager := mainManager(person); manager != "" {
			out[entities.MatchReportsTo] = manager
		}
	}
	return out
}
