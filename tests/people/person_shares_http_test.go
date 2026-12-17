package people_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/models"
)

// otherOrganization makes a second organization with a project and an
// administrator, and returns its id, project and the administrator's token.
func (w world) otherOrganization(t *testing.T, name, admin string) (uuid.UUID, uuid.UUID, string) {
	t.Helper()
	system := entities.WithSystemContext(t.Context())
	org := uuid.Must(uuid.NewV7())
	if err := w.repo.Organization().Create(system, models.OrganizationModel{Base: models.Base{ID: models.UUID(org)}, Name: name}); err != nil {
		t.Fatal(err)
	}
	project := w.newProject(t, org, name+" project")
	if err := w.svc.CreateUser(system, entities.User{
		ID: uuid.Must(uuid.NewV7()), Username: admin, Roles: []string{entities.RoleAdmin},
		Organizations: []*entities.Organization{{ID: org}},
	}, userPassword); err != nil {
		t.Fatalf("seed %s: %v", admin, err)
	}
	_, token, err := w.svc.Login(t.Context(), admin, userPassword)
	if err != nil {
		t.Fatalf("sign %s in: %v", admin, err)
	}
	return org, project, token
}

func sharesPath(org uuid.UUID, suffix string) string {
	return "/api/v1/organizations/" + org.String() + "/people-shares" + suffix
}

func (w world) shares(t *testing.T, org uuid.UUID, token string) entities.PersonShares {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, sharesPath(org, ""), token, nil)
	var out entities.PersonShares
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list shares: %d %s", code, raw)
	}
	return out
}

func (w world) peopleOf(t *testing.T, org uuid.UUID, token string) map[string]entities.OrganizationPerson {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+org.String()+"/people", token, nil)
	var out struct {
		People []entities.OrganizationPerson `json:"people"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list people: %d %s", code, raw)
	}
	byName := map[string]entities.OrganizationPerson{}
	for _, p := range out.People {
		byName[p.Username] = p
	}
	return byName
}

// TestAPersonIsSharedWithAnotherOrganization: the home organization shares
// one of its people; the other organization sees the share but not the
// person until it accepts; then the person is in its People as shared from
// home, with nothing of home's but who they are. Either side ends the share,
// after a preview of what the other organization loses.
func TestAPersonIsSharedWithAnotherOrganization(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	globex, globexProject, globexAdmin := w.otherOrganization(t, "Globex", "gina")
	sharePath := "/api/v1/organizations/" + w.org.String() + "/people/" + ada.String() + "/shares"

	t.Run("only an administrator shares", func(t *testing.T) {
		designer := w.tokenFor(t, "desi", entities.RoleDesigner)
		if code, raw := w.do(t, http.MethodPost, sharePath, designer, map[string]any{"organization_id": globex}); code != http.StatusForbidden {
			t.Fatalf("a designer shared ada: %d %s, want 403", code, raw)
		}
	})

	t.Run("what cannot be shared is refused", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodPost, sharePath, w.userToken, map[string]any{"organization_id": w.org}); code != http.StatusBadRequest {
			t.Fatalf("shared with her own organization: %d %s, want 400", code, raw)
		}
		if code, raw := w.do(t, http.MethodPost, sharePath, w.userToken, map[string]any{"organization_id": uuid.Must(uuid.NewV7())}); code != http.StatusNotFound {
			t.Fatalf("shared with nobody: %d %s, want 404", code, raw)
		}
		// Globex cannot share Acme's ada: she is not Globex's to share.
		theirs := "/api/v1/organizations/" + globex.String() + "/people/" + ada.String() + "/shares"
		if code, raw := w.do(t, http.MethodPost, theirs, globexAdmin, map[string]any{"organization_id": w.org}); code != http.StatusNotFound {
			t.Fatalf("globex shared acme's ada: %d %s, want 404", code, raw)
		}
	})

	var share entities.PersonShare
	t.Run("a share waits for the other organization", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPost, sharePath, w.userToken, map[string]any{"organization_id": globex})
		var out struct {
			Share entities.PersonShare `json:"share"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || out.Share.Accepted() || out.Share.To.Name != "Globex" || out.Share.SharedBy != "dana" {
			t.Fatalf("share ada: %d %s", code, raw)
		}
		share = out.Share
		if code, raw := w.do(t, http.MethodPost, sharePath, w.userToken, map[string]any{"organization_id": globex}); code != http.StatusBadRequest {
			t.Fatalf("shared twice: %d %s, want 400", code, raw)
		}
		if incoming := w.shares(t, globex, globexAdmin).Incoming; len(incoming) != 1 || incoming[0].Person.Username != "ada" || incoming[0].From.ID != w.org {
			t.Fatalf("globex's incoming shares = %+v, want ada from acme", incoming)
		}
		if _, listed := w.peopleOf(t, globex, globexAdmin)["ada"]; listed {
			t.Fatal("ada is in globex's people before globex accepted")
		}
	})

	t.Run("only the other organization accepts", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodPost, sharesPath(w.org, "/"+share.ID.String()+"/accept"), w.userToken, nil); code != http.StatusNotFound {
			t.Fatalf("acme accepted its own share: %d %s, want 404", code, raw)
		}
		code, raw := w.do(t, http.MethodPost, sharesPath(globex, "/"+share.ID.String()+"/accept"), globexAdmin, nil)
		if code != http.StatusOK {
			t.Fatalf("globex accepts: %d %s", code, raw)
		}
		got, listed := w.peopleOf(t, globex, globexAdmin)["ada"]
		if !listed || got.SharedFrom == nil || got.SharedFrom.ID != w.org || got.ProjectID != nil || got.Email != "ada@example.com" {
			t.Fatalf("ada in globex = %+v, want her shared from acme with no home project shown", got)
		}
		if mine := w.peopleOf(t, w.org, w.userToken)["ada"]; mine.SharedFrom != nil || mine.ProjectID == nil {
			t.Fatalf("ada at home = %+v, want her as acme's own", mine)
		}
	})

	t.Run("ending a share says what goes, then takes it", func(t *testing.T) {
		var group uuid.UUID
		if err := w.conn.Main().QueryRow(t.Context(),
			"INSERT INTO workflow_groups (organization_id, name) VALUES ($1, 'Board') RETURNING id", globex).Scan(&group); err != nil {
			t.Fatal(err)
		}
		w.exec(t, "INSERT INTO workflow_group_memberships (workflow_group_id, workflow_user_id) VALUES ($1, $2)", group, ada)
		w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2)", globexProject, ada)

		code, raw := w.do(t, http.MethodDelete, sharesPath(globex, "/"+share.ID.String()+"?dry_run=true"), globexAdmin, nil)
		var preview entities.ShareEnding
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &preview) != nil || preview.Applied || preview.Groups != 1 || preview.Projects != 1 {
			t.Fatalf("preview: %d %s, want one group and one project, nothing applied", code, raw)
		}
		if _, listed := w.peopleOf(t, globex, globexAdmin)["ada"]; !listed {
			t.Fatal("the preview ended the share")
		}

		code, raw = w.do(t, http.MethodDelete, sharesPath(w.org, "/"+share.ID.String()), w.userToken, nil)
		var ended entities.ShareEnding
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &ended) != nil || !ended.Applied {
			t.Fatalf("acme ends the share: %d %s", code, raw)
		}
		if _, listed := w.peopleOf(t, globex, globexAdmin)["ada"]; listed {
			t.Fatal("ada is still in globex's people")
		}
		if got := w.scalar(t, "SELECT count(*)::text FROM workflow_group_memberships WHERE workflow_user_id = $1", ada); got != "0" {
			t.Fatalf("ada is in %s groups, want none left of globex's", got)
		}
		if got := w.usernamesIn(t, w.project); !slices.Contains(got, "ada") {
			t.Fatalf("acme's project lost ada: %v", got)
		}
		if active := w.active(t, "ada"); !active {
			t.Fatal("ending the share deactivated ada at home")
		}
	})

	t.Run("a third organization sees none of it", func(t *testing.T) {
		initech, _, initechAdmin := w.otherOrganization(t, "Initech", "ivan")
		if got := w.shares(t, initech, initechAdmin); len(got.Incoming)+len(got.Outgoing) != 0 {
			t.Fatalf("initech sees %+v", got)
		}
		if code, raw := w.do(t, http.MethodGet, sharesPath(w.org, ""), initechAdmin, nil); code != http.StatusNotFound && code != http.StatusForbidden {
			t.Fatalf("initech read acme's shares: %d %s", code, raw)
		}
	})
}
