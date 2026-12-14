package people_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

// removed reports whether a person's row is marked deleted.
func (w world) removed(t *testing.T, id uuid.UUID) bool {
	t.Helper()
	var gone bool
	if err := w.conn.Main().QueryRow(t.Context(),
		"SELECT deleted_at IS NOT NULL FROM workflow_users WHERE id = $1", id).Scan(&gone); err != nil {
		t.Fatalf("read the person: %v", err)
	}
	return gone
}

func (w world) remove(t *testing.T, project, person uuid.UUID) error {
	t.Helper()
	return w.svc.RemoveWorkflowUser(entities.WithSystemContext(t.Context()), project, person)
}

// TestRemovingAPersonFromAProjectNeverDeletesThem: people are the
// organization's. Removing somebody from a project takes them off that
// project only; they stay in the organization's People. Deleting them is the
// organization's call.
func TestRemovingAPersonFromAProjectNeverDeletesThem(t *testing.T) {
	w := newWorld(t)
	sales := w.newProject(t, w.org, "Sales")
	ada := w.personIn(t, w.project, "ada")
	w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2)", sales, ada)

	if err := w.remove(t, sales, ada); err != nil {
		t.Fatalf("remove from the project that picked her: %v", err)
	}
	if slices.Contains(w.usernamesIn(t, sales), "ada") {
		t.Fatal("ada is still in the project that removed her")
	}
	if !slices.Contains(w.usernamesIn(t, w.project), "ada") {
		t.Fatal("removing ada from a project that picked her took her out of her own project")
	}

	// Her own project letting go leaves her in no project, and still in the
	// organization.
	if err := w.remove(t, w.project, ada); err != nil {
		t.Fatalf("remove from her own project: %v", err)
	}
	if slices.Contains(w.usernamesIn(t, w.project), "ada") {
		t.Fatal("ada is still in her own project after it removed her")
	}
	if w.removed(t, ada) {
		t.Fatal("removing ada from the last project deleted her; only the organization may")
	}

	// Removing her again is not found: the project no longer reaches her.
	if err := w.remove(t, w.project, ada); !errors.Is(err, apierr.ErrNotFound) {
		t.Fatalf("removing somebody the project does not reach: got %v, want not found", err)
	}

	// A project can pick her again; she is the same person.
	w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2)", sales, ada)
	if !slices.Contains(w.usernamesIn(t, sales), "ada") {
		t.Fatal("picking ada again did not bring her back")
	}
}

// TestOnlyTheOrganizationDeletesAPerson: deleting takes the person out of
// every project at once, and another organization cannot delete them.
func TestOnlyTheOrganizationDeletesAPerson(t *testing.T) {
	w := newWorld(t)
	sales := w.newProject(t, w.org, "Sales")
	ada := w.personIn(t, w.project, "ada")
	w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2)", sales, ada)
	system := entities.WithSystemContext(t.Context())

	if err := w.svc.DeleteOrganizationPerson(system, uuid.Must(uuid.NewV7()), ada); err == nil {
		t.Fatal("an organization that is not hers deleted ada")
	}
	if w.removed(t, ada) {
		t.Fatal("the refused delete took ada out anyway")
	}

	if err := w.svc.DeleteOrganizationPerson(system, w.org, ada); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !w.removed(t, ada) {
		t.Fatal("ada is not deleted")
	}
	if slices.Contains(w.usernamesIn(t, w.project), "ada") || slices.Contains(w.usernamesIn(t, sales), "ada") {
		t.Fatal("a deleted person is still in a project")
	}
	if err := w.svc.DeleteOrganizationPerson(system, w.org, ada); !errors.Is(err, apierr.ErrNotFound) {
		t.Fatalf("deleting twice: got %v, want not found", err)
	}
}

// TestAProjectThatReachesEveryoneCannotRemoveOnePerson: a project that gives
// work to the whole organization reaches a person through its scope, not its
// list, so removing them there would change nothing. It is refused with the
// way to do it instead.
func TestAProjectThatReachesEveryoneCannotRemoveOnePerson(t *testing.T) {
	w := newWorld(t)
	sales := w.newProject(t, w.org, "Sales")
	ada := w.personIn(t, w.project, "ada")
	w.exec(t, "UPDATE project_people_scopes SET mode = 'everyone' WHERE project_id = $1", sales)

	err := w.remove(t, sales, ada)
	if !errors.Is(err, apierr.ErrInvalidArgument) {
		t.Fatalf("removing one person from an everyone project: got %v, want invalid", err)
	}
	if w.removed(t, ada) || !slices.Contains(w.usernamesIn(t, w.project), "ada") {
		t.Fatal("the refused removal took ada out anyway")
	}

	// Her own project can still let go of her; the everyone project keeps her.
	if err := w.remove(t, w.project, ada); err != nil {
		t.Fatalf("remove from her own project: %v", err)
	}
	if w.removed(t, ada) || !slices.Contains(w.usernamesIn(t, sales), "ada") {
		t.Fatal("her own project letting go took ada from a project that gives work to everyone")
	}
}
