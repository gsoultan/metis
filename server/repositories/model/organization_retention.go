package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// OrganizationRetention is one change to how long an organization keeps one
// kind of data: an administrator said how many days, that it is kept for
// ever (0), or that the installation's setting applies again (null).
//
// Rows are never changed or removed. The period in force is the newest row
// whose effective_at has come; the rows before it are the history of who
// changed it, when and why. A change that makes a period shorter takes effect
// a week after it was made; see entities.RetentionShorteningDelay.
type OrganizationRetention struct {
	storm.Model

	Organization Organization
	// Kind names the data, as entities.RetentionKind does.
	Kind string
	// Days is the period: null follows the installation, 0 keeps for ever.
	Days *int32
	// EffectiveAt is when the sweep starts acting on the change.
	EffectiveAt time.Time

	Reason string
	SetBy  string
	// SetByUser is the account that made the change, kept as set_by_id. It
	// has no foreign key: the history outlives the account.
	SetByUser User
}

func (o *OrganizationRetention) Schema(t *storm.Table) {
	t.Name("organization_retention")
	t.Col(&o.Kind).Size(64)
	t.Col(&o.SetBy).Size(255)
	t.Col(&o.SetByUser).Named("set_by_id").NoIndex().AcknowledgeNoFK("the history outlives the account that made the change")
	// The history of one kind of one organization, newest first; and the
	// rows in force, which the sweep reads once a pass.
	// They go with the organization.
	t.Col(&o.Organization).NoIndex().OnDelete(storm.Cascade)
	t.Index(&o.Organization, &o.Kind, &o.CreatedAt, &o.ID).Named("ix_organization_retention_kind")
}
