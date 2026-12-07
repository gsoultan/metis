package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// Organization is the tenant. Every scoped read in the system ultimately asks
// whether a row belongs to one of these.
type Organization struct {
	storm.Model

	Name        string
	Description *string

	// Projects is the has-many. Reading it requires a declared plan, so an
	// N+1 is not something this can do by accident.
	Projects []Project

	// SuspendedAt is when the platform team suspended the organization, or
	// nil while it runs. While it is set nobody in the organization signs in,
	// nothing new starts, and its running processes wait: their timers, jobs,
	// scheduled starts and webhook deliveries are not taken until it is
	// reactivated.
	SuspendedAt *time.Time
	// SuspendedBy is the username of who suspended it, and SuspensionReason
	// what they said, for the organizations list; the log keeps the act.
	SuspendedBy      string
	SuspensionReason string

	DeletedAt *time.Time
}

func (o *Organization) Schema(t *storm.Table) {
	// What a database GORM created holds where these are NULL: the value GORM
	// read a NULL as. See fill.go.
	t.Col(&o.Name).FillNulls(blank)
	t.Col(&o.Name).Size(255)
	t.Col(&o.DeletedAt).Index()
	t.Col(&o.SuspendedBy).Size(255).Default(blankText)
	t.Col(&o.SuspensionReason).Size(1024).Default(blankText)
	// Every claim of due work reads the suspended organizations first; the
	// index holds only them, so the read stays a few rows however many
	// organizations run.
	t.Index(&o.SuspendedAt).Where("(suspended_at IS NOT NULL)").Named("ix_organizations_suspended")
	// Declared, so the predicate is compiled into every read of this table
	// rather than written out at each call site. See the note in doc.go.
	t.SoftDelete(&o.DeletedAt)
}
