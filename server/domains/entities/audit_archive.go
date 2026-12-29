package entities

import (
	"time"

	"github.com/google/uuid"
)

// AuditArchiveRecordVersion is the shape of the audit archive record this
// release writes. A record says which shape it is, so a later release can
// still read one written now.
const AuditArchiveRecordVersion = 1

// AuditArchivePart is one sealed part of an organization's archived audit log
// for one calendar month: what the list shows, without the record.
//
// A month is archived in parts. Each pass archives at most a bounded number
// of entries in one part, and a request or an entry that could not be
// archived when the month first was, because its instance was still in the
// working tables, goes into a later part of the same month.
type AuditArchivePart struct {
	ID           uuid.UUID `json:"id"`
	Organization uuid.UUID `json:"organization_id"`
	// Month is the first moment of the calendar month, in UTC.
	Month time.Time `json:"month"`
	Part  int       `json:"part"`
	// ArchivedAt is when the part was written.
	ArchivedAt time.Time `json:"archived_at"`

	Entries           int `json:"entries"`
	BatchOperations   int `json:"batch_operations"`
	DeviationRequests int `json:"deviation_requests"`
	// FirstAt and LastAt are when the part's earliest and latest entry,
	// operation or request was made.
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
}

// AuditArchiveRecord is everything one part keeps, as it last stood in the
// live tables.
type AuditArchiveRecord struct {
	Version           int                      `json:"version"`
	Organization      uuid.UUID                `json:"organization_id"`
	Month             time.Time                `json:"month"`
	Entries           []ArchivedAuditEntry     `json:"entries"`
	BatchOperations   []ArchivedBatchOperation `json:"batch_operations"`
	DeviationRequests []DeviationRequest       `json:"deviation_requests"`
}

// ArchivedAuditEntry is one line of the audit log, whole.
type ArchivedAuditEntry struct {
	ID         uuid.UUID      `json:"id"`
	CreatedAt  time.Time      `json:"created_at"`
	Seq        int64          `json:"seq"`
	ProjectID  uuid.UUID      `json:"project_id"`
	InstanceID uuid.UUID      `json:"instance_id,omitzero"`
	Type       string         `json:"type"`
	NodeID     string         `json:"node_id,omitzero"`
	NodeName   string         `json:"node_name,omitzero"`
	Message    string         `json:"message"`
	Narrative  string         `json:"narrative,omitzero"`
	Data       map[string]any `json:"data,omitzero"`
	Actor      string         `json:"actor"`
}

// ArchivedBatchOperation is one finished batch operation and what came of it
// on each instance.
type ArchivedBatchOperation struct {
	Operation BatchOperation `json:"operation"`
	Items     []BatchItem    `json:"items"`
}

// AuditArchiveScope is what one pass of the audit archive may take, by the
// main database's projects: the organization each project belongs to.
// A row of a project the map does not name is left where it is.
type AuditArchiveScope struct {
	// Before is the first moment that stays live: the start of a month.
	Before time.Time
	// Organizations is each project's organization.
	Organizations map[uuid.UUID]uuid.UUID
}

// MonthStart is the first moment of at's calendar month, in UTC.
func MonthStart(at time.Time) time.Time {
	at = at.UTC()
	return time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// AuditArchiveBefore is the first moment the audit log keeps live when it
// keeps months whole months, counted back from the start of now's month.
// 0 months keeps everything: the zero time.
func AuditArchiveBefore(now time.Time, months int) time.Time {
	if months <= 0 {
		return time.Time{}
	}
	return MonthStart(now).AddDate(0, -months, 0)
}
