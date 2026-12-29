package entities

import (
	"time"

	"github.com/google/uuid"
)

// RetentionKind names one kind of data an organization can set a retention
// period for.
type RetentionKind string

// The kinds an organization can set. Each is swept by the retention pass on
// its own period; see OrganizationRetention.
const (
	// RetentionFinishedInstances is how long a completed or cancelled
	// instance stays live before it is archived.
	RetentionFinishedInstances RetentionKind = "finished_instances"
	// RetentionCompletedJobs is how long a job that will never run again is
	// kept.
	RetentionCompletedJobs RetentionKind = "completed_jobs"
	// RetentionReadNotifications is how long a read or cleared notification
	// about no instance is kept.
	RetentionReadNotifications RetentionKind = "read_notifications"
	// RetentionUnreadNotifications is how long an unread notification about
	// no instance is kept.
	RetentionUnreadNotifications RetentionKind = "unread_notifications"
	// RetentionVariableSnapshots is how long the history of a live
	// instance's variables is kept. The values the instance holds now are on
	// the instance and never swept.
	RetentionVariableSnapshots RetentionKind = "variable_snapshots"
	// RetentionArchivedInstances is how long an archived instance is kept
	// after it was archived, before it is deleted.
	RetentionArchivedInstances RetentionKind = "archived_instances"
	// RetentionArchivedAudit is how long an archived part of the audit log
	// is kept after it was archived, before it is deleted.
	RetentionArchivedAudit RetentionKind = "archived_audit"
)

// RetentionKinds is every kind, in the order a page lists them.
var RetentionKinds = []RetentionKind{
	RetentionFinishedInstances, RetentionArchivedInstances, RetentionArchivedAudit,
	RetentionVariableSnapshots, RetentionCompletedJobs,
	RetentionReadNotifications, RetentionUnreadNotifications,
}

// retentionFloorDays is the shortest period an organization may give each
// kind, in days: short enough for any real schedule, long enough that a typo
// of one digit cannot clear what people still read. What is deleted rather
// than archived, from the archive itself, is kept at least a year.
var retentionFloorDays = map[RetentionKind]int{
	RetentionFinishedInstances:   1,
	RetentionArchivedInstances:   365,
	RetentionArchivedAudit:       365,
	RetentionVariableSnapshots:   30,
	RetentionCompletedJobs:       1,
	RetentionReadNotifications:   7,
	RetentionUnreadNotifications: 30,
}

// RetentionFloorDays is the shortest period an organization may give kind,
// and false for a kind there is none of.
func RetentionFloorDays(kind RetentionKind) (int, bool) {
	days, ok := retentionFloorDays[kind]
	return days, ok
}

// RetentionShorteningDelay is how long a change that makes a period shorter
// waits before the sweep acts on it, so a mistaken change can be undone
// before any row goes. A longer period applies at once.
const RetentionShorteningDelay = 7 * 24 * time.Hour

// OrganizationRetention is one change to how long an organization keeps one
// kind of data. It applies from EffectiveAt.
//
// Days nil returns the kind to the installation's setting; 0 keeps the data
// for ever; otherwise the data is kept that many days. A process's own
// period, where it has one, still wins over its organization's for finished
// instances.
//
// Rows are never changed. The period in force is the newest change, by when
// it was made, whose EffectiveAt has come; a newer change supersedes one
// still waiting, so undoing a shorter period is setting it again.
type OrganizationRetention struct {
	ID           uuid.UUID
	CreatedAt    time.Time
	Organization *Organization
	Kind         RetentionKind
	Days         *int
	EffectiveAt  time.Time

	Reason  string
	SetBy   string
	SetByID uuid.UUID
}

// RetentionPolicy is the organizations' periods in force, by organization and
// kind: for each, the days (0 keeps for ever). An organization or a kind with
// no entry follows the installation.
type RetentionPolicy map[uuid.UUID]map[RetentionKind]int

// RetentionSetting is one kind's period as an organization's administrator
// sees it.
type RetentionSetting struct {
	Kind RetentionKind
	// InForce is the organization's change the sweep acts on now, nil when
	// the kind follows the installation.
	InForce *OrganizationRetention
	// Waiting is a newer change whose time has not come, nil when there is
	// none.
	Waiting *OrganizationRetention
	// InstallationDays is the installation's period, 0 keeping for ever.
	InstallationDays int
	// FloorDays is the shortest period the organization may set.
	FloorDays int
}

// RetentionScope narrows one run of a sweep to some owners' rows, or to every
// row but theirs. The owners are organizations or projects, as the table
// records them. A row that names no owner belongs to the installation, so it
// is outside Only and inside Except.
//
// The zero scope is every row.
type RetentionScope struct {
	Only   []uuid.UUID
	Except []uuid.UUID
}

// Everyone reports whether the scope is every row.
func (s RetentionScope) Everyone() bool { return len(s.Only) == 0 && len(s.Except) == 0 }
