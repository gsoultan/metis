package model

import "github.com/gsoultan/storm/v2"

// PersonField is one fact an organization keeps about its people: a
// department, a location, a grade. An administrator defines the field; each
// person's value for it is in WorkflowUser.Fields, under Key.
//
// The organization's, not a project's: a person is the organization's, with
// one set of values, so a key means the same thing in every project.
//
// A process names a field by its key, so the key never changes once the field
// exists. The label is what people read and can be renamed freely.
type PersonField struct {
	storm.Model

	// Project is the project the field was made in, if it was made in one.
	// A project deleted later leaves the field, which is the organization's.
	Project *Project

	// Organization is the organization the field belongs to. Its key is
	// unique within it.
	Organization Organization

	// Key is what a process and a decision table refer to: starter.department.
	Key   string
	Label string
	// Kind is text, choice, yes_no, person or number.
	Kind string
	// Options is a JSON list of the values a choice field allows, in order.
	// The order is meaningful: "Grade is at or above Manager" reads it.
	Options storm.JSON
	// Position is where the field is shown among the organization's fields.
	Position int
	// Visibility is who may read people's values for the field, as JSON:
	// {"who": "admins", "roles": [], "show_in_matches": false}. {} is
	// everyone.
	Visibility storm.JSON
}

func (f *PersonField) Schema(t *storm.Table) {
	t.Col(&f.Key).Size(40)
	t.Col(&f.Organization).OnDelete(storm.Cascade).Index()
	t.Col(&f.Label).Size(100)
	t.Col(&f.Kind).Size(16)
	t.Col(&f.Options).Default(emptyJSONList)
	t.Col(&f.Position).Default(zero)
	t.Col(&f.Visibility).Default(emptyJSONObject)
	t.Unique(&f.Organization, &f.Key)
	// Kept beside the organization's, which implies it: a replica still on
	// the release before upserts on it while an upgrade rolls out.
	t.Unique(&f.Project, &f.Key)
	t.Col(&f.Project).OnDelete(storm.SetNull)
}
