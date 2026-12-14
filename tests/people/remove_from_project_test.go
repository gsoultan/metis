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

// TestRemovingAPersonFromOneProjectLeavesThemToTheOthers: people are the
// organization's, so an admin of one project who removes somebody takes them
// out of that project only. The person is deleted when the last project that
// reaches them lets go, and not before.
func TestRemovingAPersonFromOneProjectLeavesThemToTheOthers(t *testing.T) {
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
	if w.removed(t, ada) {
		t.Fatal("removing ada from one project deleted her for every project")
	}

	// Her own project letting go while another still has her keeps her too.
	w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2)", sales, ada)
	if err := w.remove(t, w.project, ada); err != nil {
		t.Fatalf("remove from her own project: %v", err)
	}
	if slices.Contains(w.usernamesIn(t, w.project), "ada") {
		t.Fatal("ada is still in her own project after it removed her")
	}
	if !slices.Contains(w.usernamesIn(t, sales), "ada") || w.removed(t, ada) {
		t.Fatal("her own project removing ada took her from a project that still picks her")
	}

	// The last project to let go deletes her.
	if err := w.remove(t, sales, ada); err != nil {
		t.Fatalf("remove from the last project: %v", err)
	}
	if !w.removed(t, ada) {
		t.Fatal("ada is not deleted although no project reaches her any more")
	}

	// And a project that does not reach somebody cannot remove them.
	bo := w.personIn(t, w.project, "bo")
	if err := w.remove(t, sales, bo); !errors.Is(err, apierr.ErrNotFound) {
		t.Fatalf("removing somebody the project does not reach: got %v, want not found", err)
	}
	if w.removed(t, bo) {
		t.Fatal("a project that does not reach bo removed him")
	}
}

// TestAProjectThatReachesEveryoneCannotRemoveOnePerson: a project that gives
// work to the whole organization reaches a person through its scope, not its
// list. Removing them there would delete them for every project, so it is
// refused with the way to do it instead.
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
		t.Fatal("ada was deleted although a project that gives work to everyone still reaches her")
	}
}
