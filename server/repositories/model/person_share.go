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

	// ExternalID is the receiving organization's own id for the person: the
	// id its directory gives them. Its import matches a row to the shared
	// person by it, once a first import matched them by email or username,
	// so a later rename in that directory still finds them.
	ExternalID *string
	// Email is the address the receiving organization's directory gives
	// the person, which may be its own rather than their home's. Recorded
	// by its import, and matched on as their home's email is.
	Email *string
	// LinkedAt, LinkedBy and LinkedVia say when the receiving organization's
	// id or email was first recorded for the person, by whom and through
	// which import. Cleared when an admin unlinks them.
	LinkedAt  *time.Time
	LinkedBy  *string
	LinkedVia *string
	// Fields is what the other organization records about them under its
	// own person fields, a JSON object keyed by the field's key like
	// WorkflowUser.Fields. Their home never sees it, and it ends with the
	// share.
	Fields storm.JSON
	// UnitShare is the unit share the person is shared through, nil for a
	// share of the person alone. Such a share comes and goes with their
	// place in the unit.
	UnitShare *UnitShare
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
	t.Col(&s.ExternalID).Size(255)
	// One shared person per id in the receiving organization's directory.
	t.Index(&s.ToOrganization, &s.ExternalID).Unique().Named("ux_person_shares_to_external_id")
	t.Col(&s.Email).Size(255)
	t.Col(&s.LinkedBy).Size(255)
	t.Col(&s.LinkedVia).Size(255)
	// Ending a unit share ends the shares made through it first, so this
	// only matters when the unit itself goes.
	t.Col(&s.UnitShare).OnDelete(storm.SetNull).Index()
}
