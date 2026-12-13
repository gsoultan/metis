package model

import "github.com/gsoultan/storm/v2"

// ProjectPeopleScope says which of its organization's people a project can
// give work to: everyone, the people in some groups, or a hand-picked list.
//
// People belong to the organization; this is the project's view of them. It
// is what keeps one project's inbox apart from another's now that the records
// are shared. A project with no row can give work to nobody: an absent scope
// means deny, never everyone.
type ProjectPeopleScope struct {
	Project Project

	// Mode is everyone, groups or picked. The upgrade sets every project to
	// picked, with exactly the people it had, so no inbox changes that day.
	Mode string
}

func (s *ProjectPeopleScope) Schema(t *storm.Table) {
	t.PrimaryKey(&s.Project)
	t.Col(&s.Project).OnDelete(storm.Cascade)
	t.Col(&s.Mode).Size(16)
}
