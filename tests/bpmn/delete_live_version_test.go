package bpmn_test

import (
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

// Deleting a version must not change which version runs.
//
// The live version may have run nothing yet, so the instance checks pass it.
// Deleting it left the key resolving to the highest version remaining, which
// can be a draft staged so that it would not be live. Taking back a deploy,
// where the version left has been live before, stays allowed
// (TestDeletingAnUnscheduledVersionIsStillAllowed).

func oneTaskProcess(h *serviceTaskHarness, key, taskName string, extra ...*entities.Node) *entities.ProcessDefinition {
	nodes := []*entities.Node{
		{ID: "start", Type: entities.StartEvent},
		{ID: "t", Type: entities.UserTask, Name: taskName, Assignee: "carol"},
		{ID: "end", Type: entities.EndEvent},
	}
	return &entities.ProcessDefinition{
		Project: &entities.Project{ID: h.projectID}, Key: key, Name: taskName,
		Nodes: append(nodes, extra...),
		Flows: []*entities.SequenceFlow{
			{ID: "f1", SourceRef: "start", TargetRef: "t"},
			{ID: "f2", SourceRef: "t", TargetRef: "end"},
		},
	}
}

func TestDeleteDefinition_RefusesTheLiveVersionWhileADraftIsStaged(t *testing.T) {
	h := newServiceTaskHarness(t)
	liveID, err := h.defSvc.DeployDefinition(h.ctx, oneTaskProcess(h, "delete-live", "live"), true)
	if err != nil {
		t.Fatalf("deploy the live version: %v", err)
	}
	if _, err := h.defSvc.DeployDefinition(h.ctx, oneTaskProcess(h, "delete-live", "draft"), false); err != nil {
		t.Fatalf("stage the draft: %v", err)
	}

	err = h.defSvc.DeleteDefinition(h.ctx, liveID)
	if err == nil || !strings.Contains(err.Error(), "nobody has released") {
		t.Fatalf("deleting the live version returned %v, want a refusal naming it as live", err)
	}

	id, err := h.engine.StartProcess(h.ctx, h.projectID, "delete-live", nil)
	if err != nil {
		t.Fatalf("start the process: %v", err)
	}
	if tasks := h.tasksFor(t, id); len(tasks) != 1 || tasks[0].Name != "live" {
		t.Errorf("a new start runs %v, want the live version's task", taskNames(tasks))
	}
}

// The staged draft itself can go, and so can a process's only version.
func TestDeleteDefinition_AllowsTheDraftAndTheOnlyVersion(t *testing.T) {
	h := newServiceTaskHarness(t)
	if _, err := h.defSvc.DeployDefinition(h.ctx, oneTaskProcess(h, "delete-draft", "live"), true); err != nil {
		t.Fatalf("deploy the live version: %v", err)
	}
	draftID, err := h.defSvc.DeployDefinition(h.ctx, oneTaskProcess(h, "delete-draft", "draft"), false)
	if err != nil {
		t.Fatalf("stage the draft: %v", err)
	}
	if err := h.defSvc.DeleteDefinition(h.ctx, draftID); err != nil {
		t.Errorf("deleting the staged draft: %v", err)
	}

	onlyID, err := h.defSvc.DeployDefinition(h.ctx, oneTaskProcess(h, "delete-only", "only"), true)
	if err != nil {
		t.Fatalf("deploy the only version: %v", err)
	}
	if err := h.defSvc.DeleteDefinition(h.ctx, onlyID); err != nil {
		t.Errorf("deleting a process's only version: %v", err)
	}
}

func TestDeleteDefinition_RefusesAVersionACallActivityPins(t *testing.T) {
	h := newServiceTaskHarness(t)
	v1, err := h.defSvc.DeployDefinition(h.ctx, oneTaskProcess(h, "delete-called", "v1"), true)
	if err != nil {
		t.Fatalf("deploy version 1: %v", err)
	}
	if _, err := h.defSvc.DeployDefinition(h.ctx, oneTaskProcess(h, "delete-called", "v2"), true); err != nil {
		t.Fatalf("deploy version 2: %v", err)
	}
	caller := &entities.ProcessDefinition{
		Project: &entities.Project{ID: h.projectID}, Key: "delete-caller", Name: "Caller",
		Nodes: []*entities.Node{
			{ID: "start", Type: entities.StartEvent},
			{ID: "call", Type: entities.CallActivity, Properties: map[string]any{
				"called_process_key": "delete-called", "called_process_version": float64(1),
			}},
			{ID: "end", Type: entities.EndEvent},
		},
		Flows: []*entities.SequenceFlow{
			{ID: "f1", SourceRef: "start", TargetRef: "call"},
			{ID: "f2", SourceRef: "call", TargetRef: "end"},
		},
	}
	if _, err := h.defSvc.DeployDefinition(h.ctx, caller, true); err != nil {
		t.Fatalf("deploy the caller: %v", err)
	}

	err = h.defSvc.DeleteDefinition(h.ctx, v1)
	if err == nil || !strings.Contains(err.Error(), "is called by step") {
		t.Fatalf("deleting a version a call activity pins returned %v, want a refusal naming the step", err)
	}
}
