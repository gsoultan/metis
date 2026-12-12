package model

import "github.com/gsoultan/storm/v2"

// ProjectPeopleMember is one person a project can give work to by name: the
// whole list in picked mode, and the people added on top of the groups in
// groups mode.
type ProjectPeopleMember struct {
	Project      Project
	WorkflowUser WorkflowUser
}

func (m *ProjectPeopleMember) Schema(t *storm.Table) {
	t.PrimaryKey(&m.Project, &m.WorkflowUser)
	t.Col(&m.Project).OnDelete(storm.Cascade)
	t.Col(&m.WorkflowUser).OnDelete(storm.Cascade).Index()
}
