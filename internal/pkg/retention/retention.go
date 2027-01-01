// Package retention reads the installation's retention settings: how many
// days each kind of data is kept when nothing more specific says otherwise.
//
// Both the retention sweep and the organizations' retention page read them,
// so the defaults and the parsing live here once.
package retention

import (
	"strconv"
	"strings"

	"github.com/gsoultan/metis/internal/pkg/envvar"
	"github.com/rs/zerolog/log"
)

// The settings, in days.
const (
	EnvVariableSnapshotsDays   = "METIS_RETENTION_VARIABLE_SNAPSHOTS_DAYS"
	EnvCompletedJobsDays       = "METIS_RETENTION_COMPLETED_JOBS_DAYS"
	EnvFinishedInstancesDays   = "METIS_RETENTION_FINISHED_INSTANCES_DAYS"
	EnvArchiveDays             = "METIS_RETENTION_ARCHIVE_DAYS"
	EnvReadNotificationsDays   = "METIS_RETENTION_READ_NOTIFICATIONS_DAYS"
	EnvUnreadNotificationsDays = "METIS_RETENTION_UNREAD_NOTIFICATIONS_DAYS"
)

// The periods used where a setting with a default is not set. 0 in a setting
// keeps the rows for ever.
const (
	// DefaultArchiveAfterDays is how long a finished instance stays live.
	DefaultArchiveAfterDays = 90
	// DefaultCompletedJobsDays is how long a job that will never run again
	// is kept: long enough to look into a month's runs.
	DefaultCompletedJobsDays = 30
	// DefaultReadNotificationsDays is how long a notification its recipient
	// read or cleared is kept.
	DefaultReadNotificationsDays = 90
	// DefaultUnreadNotificationsDays is how long one nobody read is kept: a
	// year, so somebody back from a long leave still finds it.
	DefaultUnreadNotificationsDays = 365
)

// MaxDays bounds a setting so a typo of extra digits is refused rather than
// turned into a duration that overflows.
const MaxDays = 36_500

// Days reads one setting with no default. Anything that is not a whole
// number of days from 1 up is 0, off, and said to be: a setting that deletes
// rows must not take a guess at what was meant.
func Days(name string) int {
	raw := strings.TrimSpace(envvar.Get(name))
	if raw == "" || raw == "0" {
		return 0
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < 1 || days > MaxDays {
		log.Warn().Str("setting", name).Str("value", raw).
			Msgf("Ignoring a retention setting that is not a whole number of days between 1 and %d; nothing is removed by it.", MaxDays)
		return 0
	}
	return days
}

// DaysOr reads one setting that has a default: unset or blank, the default;
// set, what Days makes of it, so 0 keeps the rows for ever.
func DaysOr(name string, defaultDays int) int {
	if raw, set := envvar.Lookup(name); !set || strings.TrimSpace(raw) == "" {
		return defaultDays
	}
	return Days(name)
}
