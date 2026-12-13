package people_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/gsoultan/metis/server/repositories/pg"
)

// usernamesIn lists who a project can give work to, by username, sorted.
func (w world) usernamesIn(t *testing.T, project uuid.UUID) []string {
	t.Helper()
	people, err := pg.NewWorkflowUserRepository(w.conn).ListByProject(entities.WithSystemContext(t.Context()), project, 100)
	if err != nil {
		t.Fatalf("list the people of %s: %v", project, err)
	}
	names := make([]string, 0, len(people))
	for _, p := range people {
		names = append(names, p.Username)
	}
	slices.Sort(names)
	return names
}

func (w world) newProject(t *testing.T, org uuid.UUID, name string) uuid.UUID {
	t.Helper()
	system := entities.WithSystemContext(t.Context())
	tenant := entities.WithTenantContext(system, entities.TenantContext{TenantID: org.String()})
	project, err := w.svc.CreateProject(tenant, org, name, "")
	if err != nil {
		t.Fatalf("create project %s: %v", name, err)
	}
	return project.ID
}

func (w world) personIn(t *testing.T, project uuid.UUID, username string) uuid.UUID {
	t.Helper()
	system := entities.WithSystemContext(t.Context())
	if _, err := pg.NewWorkflowUserRepository(w.conn).Upsert(system, entities.WorkflowUser{
		Project: &entities.Project{ID: project}, Username: username, Active: true,
	}); err != nil {
		t.Fatalf("seed %s: %v", username, err)
	}
	var id uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		"SELECT id FROM workflow_users WHERE project_id = $1 AND username = $2", project, username).Scan(&id); err != nil {
		t.Fatalf("read %s: %v", username, err)
	}
	return id
}

func (w world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.conn.Main().Exec(t.Context(), sql, args); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// TestAProjectGivesWorkOnlyToThePeopleItsScopeNames: people belong to the
// organization, and each project says who of them it can give work to. A new
// project starts with its own people only; widening it is a deliberate step,
// and it never reaches into another organization.
func TestAProjectGivesWorkOnlyToThePeopleItsScopeNames(t *testing.T) {
	w := newWorld(t)
	other := w.newProject(t, w.org, "Hiring")
	cy := w.personIn(t, other, "cy")
	dee := w.personIn(t, other, "dee")

	// Another organization's people are never anyone's to pick.
	elsewhere := uuid.Must(uuid.NewV7())
	if err := w.repo.Organization().Create(entities.WithSystemContext(t.Context()), models.OrganizationModel{
		Base: models.Base{ID: models.UUID(elsewhere)}, Name: "Elsewhere",
	}); err != nil {
		t.Fatal(err)
	}
	foreign := w.newProject(t, elsewhere, "Foreign")
	eve := w.personIn(t, foreign, "eve")

	own := w.usernamesIn(t, w.project)
	if !slices.Equal(w.usernamesIn(t, other), []string{"cy", "dee"}) {
		t.Fatalf("a new project should see its own people only, got %v", w.usernamesIn(t, other))
	}

	t.Run("picked people from the same organization are added", func(t *testing.T) {
		w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2), ($1, $3)", w.project, dee, eve)
		want := slices.Sorted(slices.Values(append(slices.Clone(own), "dee")))
		if got := w.usernamesIn(t, w.project); !slices.Equal(got, want) {
			t.Fatalf("picked: got %v, want %v (eve is in another organization)", got, want)
		}
		w.exec(t, "DELETE FROM project_people_members WHERE project_id = $1 AND workflow_user_id IN ($2, $3)", w.project, dee, eve)
	})

	t.Run("everyone means the whole organization and nobody else", func(t *testing.T) {
		w.exec(t, "UPDATE project_people_scopes SET mode = 'everyone' WHERE project_id = $1", other)
		want := slices.Sorted(slices.Values(append(slices.Clone(own), "cy", "dee")))
		if got := w.usernamesIn(t, other); !slices.Equal(got, want) {
			t.Fatalf("everyone: got %v, want %v", got, want)
		}
	})

	t.Run("groups mean the people in those groups and the groups below them", func(t *testing.T) {
		var top, below uuid.UUID
		if err := w.conn.Main().QueryRow(t.Context(),
			"INSERT INTO workflow_groups (project_id, organization_id, name) VALUES ($1, $2, 'ops') RETURNING id", other, w.org).Scan(&top); err != nil {
			t.Fatal(err)
		}
		if err := w.conn.Main().QueryRow(t.Context(),
			"INSERT INTO workflow_groups (project_id, organization_id, parent_id, name) VALUES ($1, $2, $3, 'night') RETURNING id", other, w.org, top).Scan(&below); err != nil {
			t.Fatal(err)
		}
		w.exec(t, "INSERT INTO workflow_group_memberships (workflow_group_id, workflow_user_id) VALUES ($1, $2)", below, dee)
		w.exec(t, "UPDATE project_people_scopes SET mode = 'groups' WHERE project_id = $1", other)
		w.exec(t, "DELETE FROM project_people_members WHERE project_id = $1", other)
		w.exec(t, "INSERT INTO project_people_groups (project_id, workflow_group_id) VALUES ($1, $2)", other, top)
		if got := w.usernamesIn(t, other); !slices.Equal(got, []string{"dee"}) {
			t.Fatalf("groups: got %v, want dee only", got)
		}
	})

	t.Run("groups also let in the people picked by name", func(t *testing.T) {
		w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2)", other, cy)
		if got := w.usernamesIn(t, other); !slices.Equal(got, []string{"cy", "dee"}) {
			t.Fatalf("groups and cy: got %v, want cy and dee", got)
		}
	})

	t.Run("groups with none named let in only the people picked by name", func(t *testing.T) {
		w.exec(t, "DELETE FROM project_people_groups WHERE project_id = $1", other)
		if got := w.usernamesIn(t, other); !slices.Equal(got, []string{"cy"}) {
			t.Fatalf("no groups: got %v, want cy only", got)
		}
	})

	t.Run("a project without a scope sees only the people on its list", func(t *testing.T) {
		w.exec(t, "DELETE FROM project_people_scopes WHERE project_id = $1", other)
		if got := w.usernamesIn(t, other); !slices.Equal(got, []string{"cy"}) {
			t.Fatalf("no scope: got %v, want cy", got)
		}
	})

	t.Run("an unknown scope is refused rather than read wide", func(t *testing.T) {
		w.exec(t, "INSERT INTO project_people_scopes (project_id, mode) VALUES ($1, 'all')", other)
		_, err := pg.NewWorkflowUserRepository(w.conn).ListByProject(entities.WithSystemContext(t.Context()), other, 100)
		if err == nil {
			t.Fatal("an unknown scope was read")
		}
	})

	t.Run("a person taken off the list leaves the project that made them", func(t *testing.T) {
		w.exec(t, "UPDATE project_people_scopes SET mode = 'picked' WHERE project_id = $1", other)
		w.exec(t, "DELETE FROM project_people_members WHERE project_id = $1 AND workflow_user_id = $2", other, cy)
		if got := w.usernamesIn(t, other); len(got) != 0 {
			t.Fatalf("after taking cy off: got %v, want nobody", got)
		}
	})

	t.Run("a person written without an organization stays with their project", func(t *testing.T) {
		// What a replica of the release before writes: no organization, no list.
		w.exec(t, "INSERT INTO workflow_users (project_id, username, active) VALUES ($1, 'old', true)", other)
		if got := w.usernamesIn(t, other); !slices.Equal(got, []string{"old"}) {
			t.Fatalf("with a person from the release before: got %v, want old", got)
		}
		w.exec(t, "UPDATE project_people_scopes SET mode = 'everyone' WHERE project_id = $1", w.project)
		if got := w.usernamesIn(t, w.project); slices.Contains(got, "old") {
			t.Fatalf("a person with no organization reached another project: %v", got)
		}
		w.exec(t, "UPDATE project_people_scopes SET mode = 'picked' WHERE project_id = $1", w.project)
	})

	t.Run("a person is stamped with the organization of their project", func(t *testing.T) {
		var org uuid.UUID
		if err := w.conn.Main().QueryRow(t.Context(),
			"SELECT organization_id FROM workflow_users WHERE id = $1", eve).Scan(&org); err != nil {
			t.Fatal(err)
		}
		if org != elsewhere {
			t.Fatalf("eve's organization = %s, want %s", org, elsewhere)
		}
	})
}
