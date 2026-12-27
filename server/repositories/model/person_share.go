package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// PersonShare lets another organization give work to somebody whose home is
// one organization.
//
// The person stays one record, owned by their home organization. A share
// says only that the other organization may see them; it is pending until
// that organization accepts it, and nobody appears there before then. What
// the other organization keeps about them (its groups, its projects' lists)
// hangs off its own rows and ends with the share.
type PersonShare struct {
	storm.Model

	WorkflowUser     WorkflowUser
	FromOrganization Organization
	ToOrganization   Organization

	// SharedBy and AcceptedBy name who did it, for the record of what
	// crossed from one organization to another.
	SharedBy   string
	AcceptedBy *string
	AcceptedAt *time.Time

	// Fields is what the other organization records about them under its
	// own person fields, a JSON object keyed by the field's key like
	// WorkflowUser.Fields. Their home never sees it, and it ends with the
	// share.
	Fields storm.JSON
}

func (s *PersonShare) Schema(t *storm.Table) {
	t.Name("person_shares")
	t.Col(&s.WorkflowUser).OnDelete(storm.Cascade)
	t.Col(&s.FromOrganization).OnDelete(storm.Cascade).Index()
	t.Col(&s.ToOrganization).OnDelete(storm.Cascade).Index()
	t.Col(&s.SharedBy).Size(255)
	t.Col(&s.AcceptedBy).Size(255)
	t.Col(&s.Fields).Default(emptyJSONObject)
	// One share per person and organization: sharing again is the same share.
	t.Index(&s.WorkflowUser, &s.ToOrganization).Unique().Named("ux_person_shares_person_to")
}
