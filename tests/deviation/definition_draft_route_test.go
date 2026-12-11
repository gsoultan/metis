package deviation_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

type draftReply struct {
	Draft struct {
		ID         string          `json:"id"`
		ProcessKey string          `json:"process_key"`
		Name       string          `json:"name"`
		Revision   int64           `json:"revision"`
		SavedBy    string          `json:"saved_by"`
		Content    json.RawMessage `json:"content"`
	} `json:"draft"`
}

type draftsReply struct {
	Drafts []struct {
		ProcessKey string          `json:"process_key"`
		Name       string          `json:"name"`
		Revision   int64           `json:"revision"`
		Content    json.RawMessage `json:"content"`
	} `json:"drafts"`
}

func draftBody(name string, revision int64, steps int) map[string]any {
	nodes := make([]map[string]any, steps)
	for i := range nodes {
		nodes[i] = map[string]any{"id": "step" + string(rune('a'+i)), "position": map[string]any{"x": i * 100, "y": 0}}
	}
	return map[string]any{
		"name":     name,
		"revision": revision,
		"content":  map[string]any{"nodes": nodes, "edges": []any{}},
	}
}

func readDraft(t *testing.T, body string) draftReply {
	t.Helper()
	var reply draftReply
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatalf("read the draft: %v (%s)", err, body)
	}
	return reply
}

// A process being designed is saved on the server before anybody deploys it:
// by a designer, never by anybody else, and invisible to another
// organization. A list of a project's drafts shows each without its canvas.
func TestADraftIsSavedForDesignersBeforeItIsDeployed(t *testing.T) {
	h := newDeviationHarness(t)
	drafts := "/api/v1/projects/" + h.projID.String() + "/process-drafts"
	one := drafts + "/purchase-approval"

	designer := h.signIn(t, "designer", entities.RoleDesigner)
	outsider := h.signInElsewhere(t, "outsider-designer", entities.RoleDesigner)

	if status, body := h.do(t, http.MethodPut, "", one, draftBody("Purchase approval", 0, 2)); status != http.StatusUnauthorized {
		t.Fatalf("saving a draft signed out answered %d (%s), want 401", status, body)
	}
	for _, role := range []string{entities.RoleUser, entities.RoleOperator} {
		token := h.signIn(t, "not-a-designer-"+role, role)
		if status, body := h.do(t, http.MethodPut, token, one, draftBody("Purchase approval", 0, 2)); status != http.StatusForbidden {
			t.Errorf("a %s saving a draft answered %d (%s), want 403", role, status, body)
		}
		if status, body := h.do(t, http.MethodGet, token, drafts, nil); status != http.StatusForbidden {
			t.Errorf("a %s listing drafts answered %d (%s), want 403", role, status, body)
		}
	}
	if status, body := h.do(t, http.MethodPut, outsider, one, draftBody("Purchase approval", 0, 2)); status != http.StatusNotFound {
		t.Errorf("another organization's designer saving a draft answered %d (%s), want 404", status, body)
	}

	status, body := h.do(t, http.MethodPut, designer, one, draftBody("Purchase approval", 0, 2))
	if status != http.StatusOK {
		t.Fatalf("starting a draft answered %d (%s), want 200", status, body)
	}
	started := readDraft(t, body)
	if started.Draft.Revision != 1 || started.Draft.ProcessKey != "purchase-approval" || started.Draft.SavedBy == "" {
		t.Fatalf("the draft started as %+v; want revision 1 under its key, with who saved it", started.Draft)
	}

	status, body = h.do(t, http.MethodPut, designer, one, draftBody("Purchase approval", 1, 3))
	if status != http.StatusOK || readDraft(t, body).Draft.Revision != 2 {
		t.Fatalf("saving the draft again answered %d (%s), want revision 2", status, body)
	}

	status, body = h.do(t, http.MethodGet, designer, one, nil)
	if status != http.StatusOK {
		t.Fatalf("reading the draft answered %d (%s), want 200", status, body)
	}
	var content struct {
		Nodes []any `json:"nodes"`
	}
	if err := json.Unmarshal(readDraft(t, body).Draft.Content, &content); err != nil || len(content.Nodes) != 3 {
		t.Fatalf("the draft read back with %d steps (%v); want the 3 last saved", len(content.Nodes), err)
	}
	if status, body := h.do(t, http.MethodGet, outsider, one, nil); status != http.StatusNotFound {
		t.Errorf("another organization's designer reading the draft answered %d (%s), want 404", status, body)
	}

	status, body = h.do(t, http.MethodGet, designer, drafts, nil)
	if status != http.StatusOK {
		t.Fatalf("listing drafts answered %d (%s), want 200", status, body)
	}
	var list draftsReply
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("read the list: %v (%s)", err, body)
	}
	if len(list.Drafts) != 1 || list.Drafts[0].Name != "Purchase approval" || list.Drafts[0].Revision != 2 {
		t.Fatalf("the list is %+v; want the one draft at revision 2", list.Drafts)
	}
	if len(list.Drafts[0].Content) != 0 {
		t.Errorf("the list carries the canvas (%d bytes); it is read one draft at a time", len(list.Drafts[0].Content))
	}
}

// Two people editing the same process cannot overwrite each other without
// being told: a save made from a revision somebody has saved past is refused
// as a conflict, naming who saved, and so is starting a draft that exists.
func TestADraftSavedSinceIsNotOverwritten(t *testing.T) {
	h := newDeviationHarness(t)
	one := "/api/v1/projects/" + h.projID.String() + "/process-drafts/purchase-approval"
	first := h.signIn(t, "first-designer", entities.RoleDesigner)
	second := h.signIn(t, "second-designer", entities.RoleDesigner)

	if status, body := h.do(t, http.MethodPut, first, one, draftBody("Purchase approval", 0, 1)); status != http.StatusOK {
		t.Fatalf("starting the draft answered %d (%s)", status, body)
	}
	if status, body := h.do(t, http.MethodPut, second, one, draftBody("Purchase approval", 0, 1)); status != http.StatusConflict {
		t.Errorf("starting a draft that exists answered %d (%s), want 409", status, body)
	}
	if status, body := h.do(t, http.MethodPut, second, one, draftBody("Purchase approval", 1, 2)); status != http.StatusOK {
		t.Fatalf("the second designer saving from revision 1 answered %d (%s)", status, body)
	}
	status, body := h.do(t, http.MethodPut, first, one, draftBody("Purchase approval", 1, 4))
	if status != http.StatusConflict || !strings.Contains(body, "second-designer") {
		t.Errorf("saving from a revision saved past answered %d (%s), want 409 naming who saved", status, body)
	}
	if status, body := h.do(t, http.MethodDelete, first, one+"?revision=1", nil); status != http.StatusConflict {
		t.Errorf("discarding a revision saved past answered %d (%s), want 409", status, body)
	}
	if status, body := h.do(t, http.MethodDelete, first, one+"?revision=2", nil); status != http.StatusOK {
		t.Fatalf("discarding the current revision answered %d (%s), want 200", status, body)
	}
	if status, body := h.do(t, http.MethodGet, first, one, nil); status != http.StatusNotFound {
		t.Errorf("reading a discarded draft answered %d (%s), want 404", status, body)
	}
	if status, body := h.do(t, http.MethodPut, second, one, draftBody("Purchase approval", 2, 2)); status != http.StatusConflict {
		t.Errorf("saving onto a discarded draft answered %d (%s), want 409", status, body)
	}
	if status, body := h.do(t, http.MethodDelete, first, one, nil); status != http.StatusOK {
		t.Errorf("discarding a draft that is not there answered %d (%s), want 200: it is already so", status, body)
	}
}

// A draft is stored, never run, so it is checked only for what storing it
// needs: one JSON object, of a bounded size, under a key.
func TestADraftThatCannotBeKeptIsRefused(t *testing.T) {
	h := newDeviationHarness(t)
	one := "/api/v1/projects/" + h.projID.String() + "/process-drafts/purchase-approval"
	designer := h.signIn(t, "designer", entities.RoleDesigner)

	tests := []struct {
		name string
		body any
	}{
		{"content that is not an object", map[string]any{"name": "P", "revision": 0, "content": []any{1, 2}}},
		{"no content", map[string]any{"name": "P", "revision": 0}},
		{"a negative revision", map[string]any{"name": "P", "revision": -1, "content": map[string]any{}}},
		{"a field nobody declared", map[string]any{"name": "P", "revison": 1, "content": map[string]any{}}},
		{"a canvas past the bound", map[string]any{"name": "P", "revision": 0,
			"content": map[string]any{"pad": strings.Repeat("x", entities.MaxDefinitionDraftBytes)}}},
	}
	for _, tc := range tests {
		if status, body := h.do(t, http.MethodPut, designer, one, tc.body); status != http.StatusBadRequest {
			t.Errorf("%s answered %d (%s), want 400", tc.name, status, body)
		}
	}
}
