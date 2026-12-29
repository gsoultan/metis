package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// UnitShare lets another organization give work to everybody in one of an
// organization's units, the units inside it included, without sharing them
// one at a time.
//
// It is a standing share, not a copy of today's members: once accepted, each
// home person in the unit has a PersonShare that names it, made when they
// join and ended when they leave. Somebody shared on their own before keeps
// that share when they leave the unit.
type UnitShare struct {
	storm.Model

	WorkflowGroup    WorkflowGroup
	FromOrganization Organization
	ToOrganization   Organization

	SharedBy   string
	AcceptedBy *string
	AcceptedAt *time.Time
}

func (s *UnitShare) Schema(t *storm.Table) {
	t.Name("unit_shares")
	t.Col(&s.WorkflowGroup).OnDelete(storm.Cascade)
	t.Col(&s.FromOrganization).OnDelete(storm.Cascade).Index()
	t.Col(&s.ToOrganization).OnDelete(storm.Cascade).Index()
	t.Col(&s.SharedBy).Size(255)
	t.Col(&s.AcceptedBy).Size(255)
	// One share per unit and organization: sharing again is the same share.
	t.Index(&s.WorkflowGroup, &s.ToOrganization).Unique().Named("ux_unit_shares_unit_to")
}
