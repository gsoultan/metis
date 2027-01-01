package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// ArchivedAuditPart is one sealed part of an organization's audit log for one
// calendar month, moved out of the live tables after the months the audit
// log keeps live.
//
// The retention pass writes one when it archives a month: the entries that
// name who acted, the finished batch operations with their results, and the
// decided requests for a second administrator, as they last stood, in one
// sealed record. The live rows then go. A month can take several parts: one
// per pass of a bounded size, and a later one for what could not go when the
// month first did, because its instance was still in the working tables.
//
// The columns beside Record are what the list shows; none of them is
// personal data. CreatedAt is when the part was archived.
type ArchivedAuditPart struct {
	storm.Model

	// Organization has no key: the archive is the record of what was done in
	// the organization, and its deletion is a choice of its own.
	Organization Organization
	// Month is the first moment of the calendar month, in UTC.
	Month time.Time
	Part  int32

	Entries           int32
	BatchOperations   int32
	DeviationRequests int32
	FirstAt           time.Time
	LastAt            time.Time

	// RecordStore and Record are as ArchivedInstance's: the record in the row,
	// sealed, or the sealed name and key of the object that holds it.
	RecordStore string
	Record      string
}

func (a *ArchivedAuditPart) Schema(t *storm.Table) {
	t.Name("archived_audit_parts")
	t.Col(&a.Organization).NoIndex().AcknowledgeNoFK("the archived audit log outlives the organization it records")
	t.Col(&a.RecordStore).Size(32)
	// An organization's parts, newest month first; and one part of a month
	// once, which two replicas archiving the same month race on.
	t.Index(&a.Organization, &a.Month, &a.Part).Unique().Named("ux_archived_audit_parts_month")
	// The archive deletion sweep reads parts by when they were archived.
	t.Col(&a.CreatedAt).Index()
}

// Projections declares Summary: every column but the record, for the list.
func (a *ArchivedAuditPart) Projections(p *storm.Projections) {
	p.Named("Summary", &a.ID, &a.CreatedAt, &a.Organization, &a.Month, &a.Part,
		&a.Entries, &a.BatchOperations, &a.DeviationRequests, &a.FirstAt, &a.LastAt)
}
