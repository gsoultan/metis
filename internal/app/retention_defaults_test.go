package app

import (
	"testing"
	"time"
)

// Completed jobs and notifications about no instance are swept on a default
// period when unset; 0 still keeps them for ever. Variable history and the
// archive stay kept unless an operator sets a period.
func TestTheRetentionDefaults(t *testing.T) {
	tests := []struct {
		name  string
		env   string
		value string
		set   bool
		read  func(optInRetention) time.Duration
		want  time.Duration
	}{
		{"completed jobs, unset", envRetainCompletedJobsDays, "", false, func(k optInRetention) time.Duration { return k.finishedJobs }, 30 * day},
		{"completed jobs, 0", envRetainCompletedJobsDays, "0", true, func(k optInRetention) time.Duration { return k.finishedJobs }, 0},
		{"completed jobs, 7", envRetainCompletedJobsDays, "7", true, func(k optInRetention) time.Duration { return k.finishedJobs }, 7 * day},
		{"read notifications, unset", envRetainReadNotificationsDays, "", false, func(k optInRetention) time.Duration { return k.readNotifications }, 90 * day},
		{"read notifications, 0", envRetainReadNotificationsDays, "0", true, func(k optInRetention) time.Duration { return k.readNotifications }, 0},
		{"unread notifications, unset", envRetainUnreadNotificationsDays, "", false, func(k optInRetention) time.Duration { return k.unreadNotifications }, 365 * day},
		{"unread notifications, not a number", envRetainUnreadNotificationsDays, "a year", true, func(k optInRetention) time.Duration { return k.unreadNotifications }, 0},
		{"variable history, unset", envRetainVariableSnapshotsDays, "", false, func(k optInRetention) time.Duration { return k.variableSnapshots }, 0},
		{"archive, unset", envRetainArchiveDays, "", false, func(k optInRetention) time.Duration { return k.archive }, 0},
	}
	every := []string{envRetainCompletedJobsDays, envRetainReadNotificationsDays, envRetainUnreadNotificationsDays,
		envRetainVariableSnapshotsDays, envRetainArchiveDays}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, env := range every {
				t.Setenv(env, "")
			}
			if tt.set {
				t.Setenv(tt.env, tt.value)
			}
			if got := tt.read(resolveOptInRetention()); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// A read notification is never kept longer than an unread one, and a period
// that is off removes nothing.
func TestNotificationCutoffs(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name               string
		read, unread       time.Duration
		wantRead, wantUnrd time.Time
	}{
		{"both on", 90 * day, 365 * day, now.Add(-90 * day), now.Add(-365 * day)},
		{"read longer than unread", 400 * day, 365 * day, now.Add(-365 * day), now.Add(-365 * day)},
		{"unread off", 90 * day, 0, now.Add(-90 * day), time.Time{}},
		{"read off", 0, 365 * day, now.Add(-365 * day), now.Add(-365 * day)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read, unread := optInRetention{readNotifications: tt.read, unreadNotifications: tt.unread}.notificationCutoffs(now)
			if !read.Equal(tt.wantRead) || !unread.Equal(tt.wantUnrd) {
				t.Errorf("got read %v unread %v, want %v and %v", read, unread, tt.wantRead, tt.wantUnrd)
			}
		})
	}
}
