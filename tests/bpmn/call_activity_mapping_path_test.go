package bpmn_test

import (
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

// A call activity's mappings mean what a decision's and a connector's do: a
// source may be a path.
func TestCallActivity_MappingsReadAPath(t *testing.T) {
	h := newServiceTaskHarness(t)
	createChildProcess(t, h, "supplier-check-path")

	parent := h.runDefinition(t, &entities.ProcessDefinition{
		Key: "onboarding-path", Name: "Onboard a supplier",
		Nodes: []*entities.Node{
			{ID: "start", Type: entities.StartEvent},
			{ID: "check", Type: entities.CallActivity, Properties: map[string]any{
				"called_process_key": "supplier-check-path",
				"in_mapping":         map[string]any{"supplierName": "order.supplier"},
				"out_mapping":        map[string]any{"supplierApproved": "approved", "reviewNote": "note"},
			}},
			{ID: "sign", Type: entities.UserTask, Name: "Sign the contract", Assignee: "carol"},
			{ID: "end", Type: entities.EndEvent},
		},
		Flows: []*entities.SequenceFlow{
			{ID: "f1", SourceRef: "start", TargetRef: "check"},
			{ID: "f2", SourceRef: "check", TargetRef: "sign"},
			{ID: "f3", SourceRef: "sign", TargetRef: "end"},
		},
	}, map[string]any{"order": map[string]any{"supplier": "Northwind"}, "reviewNote": "from an earlier call"})

	children := h.subProcessesOf(t, parent.ID)
	if len(children) != 1 {
		t.Fatalf("the call activity started %d sub-processes", len(children))
	}
	if got := children[0].Variables["supplierName"]; got != "Northwind" {
		t.Fatalf("the called process was given supplierName = %#v, want \"Northwind\" from order.supplier", got)
	}

	childTasks := h.tasksFor(t, children[0].ID)
	if len(childTasks) != 1 {
		t.Fatalf("the called process is not waiting on its task: %v", taskNames(childTasks))
	}
	if err := h.taskSvc.CompleteTask(h.ctx, childTasks[0].ID, "carol", map[string]any{"approved": true}); err != nil {
		t.Fatalf("complete the called process's task: %v", err)
	}

	after, err := h.engine.GetInstance(h.ctx, parent.ID)
	if err != nil {
		t.Fatalf("reload the parent: %v", err)
	}
	if got := after.Variables["supplierApproved"]; got != true {
		t.Errorf("supplierApproved = %#v, want true from the called process", got)
	}
	// The called process produced no note, so the caller holds none: not the
	// one an earlier call left.
	if got := after.Variables["reviewNote"]; got != nil {
		t.Errorf("reviewNote = %#v, want nothing: the called process did not produce one", got)
	}
}
