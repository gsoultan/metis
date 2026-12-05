package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories"
	"github.com/gsoultan/metis/tests/testutils"
)

// An assignment lets its holder in until its time, and not after; a new one
// to the same organization replaces the open one, which stays on record.
func TestAnAssignmentLetsInUntilItsTime(t *testing.T) {
	repo := repositories.NewRepository(testutils.SetupTestDB(t))
	ctx := entities.WithSystemContext(t.Context())
	_, home := testutils.ScopedContext(t, repo)
	_, visited := testutils.ScopedContext(t, repo)
	account := uuid.Must(uuid.NewV7())
	if err := testutils.EnrolAdministrator(t.Context(), repo, home, account, "rina"); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	assign := func(at time.Time, days int) {
		t.Helper()
		if _, err := repo.PlatformAssignment().Assign(ctx, entities.PlatformAssignment{
			AccountID: account, OrganizationID: visited, Role: entities.RoleAdmin, Reason: "audit",
			AssignedAt: at, ExpiresAt: at.Add(time.Duration(days) * 24 * time.Hour),
		}); err != nil {
			t.Fatalf("assign: %v", err)
		}
	}
	assign(now, 7)
	open, err := repo.PlatformAssignment().Open(ctx, account, now)
	if err != nil || len(open) != 1 {
		t.Fatalf("open now: %+v, %v; want the one", open, err)
	}
	if after, _ := repo.PlatformAssignment().Open(ctx, account, now.Add(8*24*time.Hour)); len(after) != 0 {
		t.Errorf("open after its time: %+v, want none", after)
	}

	assign(now.Add(time.Minute), 1)
	open, _ = repo.PlatformAssignment().Open(ctx, account, now.Add(2*time.Minute))
	if len(open) != 1 || !open[0].ExpiresAt.Equal(now.Add(time.Minute).Add(24*time.Hour).Truncate(time.Microsecond)) {
		t.Errorf("after a second assignment the open ones are %+v, want the new one alone", open)
	}
	record, err := repo.PlatformAssignment().ForOrganization(ctx, visited, 10)
	if err != nil || len(record) != 2 || record[1].EndedAt == nil || record[0].Username != "rina" {
		t.Errorf("the organization's record is %+v (%v), want the new one and the replaced one, ended", record, err)
	}

	if _, err := repo.PlatformAssignment().Assign(ctx, entities.PlatformAssignment{
		AccountID: account, OrganizationID: uuid.New(), Role: entities.RoleAdmin, Reason: "x",
		AssignedAt: now, ExpiresAt: now.Add(time.Hour),
	}); !errors.Is(err, apierr.ErrNotFound) {
		t.Errorf("assigning to no organization: %v, want not found", err)
	}
	if err := repo.PlatformAssignment().EndAll(ctx, account, now.Add(3*time.Minute)); err != nil {
		t.Fatalf("end all: %v", err)
	}
	if open, _ := repo.PlatformAssignment().Open(ctx, account, now.Add(4*time.Minute)); len(open) != 0 {
		t.Errorf("open after ending them all: %+v", open)
	}
}
