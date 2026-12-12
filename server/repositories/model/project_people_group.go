package model

import "github.com/gsoultan/storm/v2"

// ProjectPeopleGroup is a group whose people a project in groups mode can
// give work to, together with everyone in the groups inside it.
type ProjectPeopleGroup struct {
	Project       Project
	WorkflowGroup WorkflowGroup
}

func (g *ProjectPeopleGroup) Schema(t *storm.Table) {
	t.PrimaryKey(&g.Project, &g.WorkflowGroup)
	t.Col(&g.Project).OnDelete(storm.Cascade)
	t.Col(&g.WorkflowGroup).OnDelete(storm.Cascade).Index()
}
