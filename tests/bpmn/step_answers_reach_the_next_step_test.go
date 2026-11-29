package bpmn_test

import (
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/tests/testutils"
)

// What a step decides has to be what the next step reads.
//
// A step wrote only the values it got back. A process that came round to the
// same decision again, and matched no line the second time, still held the
// first pass's answer, and the gateway after it routed on that.

// levelTable answers for under 100 and for 1000 and over, and for nothing in
// between.
func createLevelTable(t *testing.T, h *serviceTaskHarness, key string) {
	t.Helper()
	if _, err := h.decisionSvc.CreateDecision(h.ctx, entities.DecisionDefinition{
		Project: &entities.Project{ID: h.projectID}, Key: key, Name: "Approval level",
		HitPolicy: entities.HitPolicyFirst,
		Inputs:    []entities.DecisionInput{{ID: "in", Label: "Amount", Expression: "amount", Type: "number"}},
		Outputs:   []entities.DecisionOutput{{ID: "out", Label: "Level", Name: "approvalLevel", Type: "string"}},
		Rules: []entities.DecisionRule{
			{ID: "r1", Inputs: []string{"< 100"}, Outputs: []any{"auto"}},
			{ID: "r2", Inputs: []string{">= 1000"}, Outputs: []any{"director"}},
		},
	}); err != nil {
		t.Fatalf("create the decision: %v", err)
	}
}

// start → decide → revise (a person changes the amount) → decide again → wait
func decideTwice(key, table string, second map[string]any) *entities.ProcessDefinition {
	properties := map[string]any{"decision_key": table}
	for name, value := range second {
		properties[name] = value
	}
	return &entities.ProcessDefinition{
		Key: key, Name: "Decide, revise, decide again",
		Nodes: []*entities.Node{
			{ID: "start", Type: entities.StartEvent},
			{ID: "decide", Type: entities.BusinessRuleTask, Properties: map[string]any{"decision_key": table}},
			{ID: "revise", Type: entities.UserTask, Name: "Revise", Assignee: "carol", Properties: testutils.FormDeclaring("amount")},
			{ID: "decideAgain", Type: entities.BusinessRuleTask, Properties: properties},
			{ID: "after", Type: entities.UserTask, Name: "After", Assignee: "carol"},
			{ID: "end", Type: entities.EndEvent},
		},
		Flows: []*entities.SequenceFlow{
			{ID: "f1", SourceRef: "start", TargetRef: "decide"},
			{ID: "f2", SourceRef: "decide", TargetRef: "revise"},
			{ID: "f3", SourceRef: "revise", TargetRef: "decideAgain"},
			{ID: "f4", SourceRef: "decideAgain", TargetRef: "after"},
			{ID: "f5", SourceRef: "after", TargetRef: "end"},
		},
	}
}

func reviseTo(t *testing.T, h *serviceTaskHarness, instance entities.ProcessInstance, amount float64) error {
	t.Helper()
	tasks := h.tasksFor(t, instance.ID)
	if len(tasks) != 1 || tasks[0].Name != "Revise" {
		t.Fatalf("the instance is not waiting on Revise: %v", taskNames(tasks))
	}
	return h.taskSvc.CompleteTask(h.ctx, tasks[0].ID, "carol", map[string]any{"amount": amount})
}

// DMN 1.3 §8.2.11: a table with no matching rule gives no result. The step
// keeps that, not the result of an earlier evaluation.
func TestBusinessRuleTask_NoMatchClearsWhatAnEarlierPassDecided(t *testing.T) {
	h := newServiceTaskHarness(t)
	createLevelTable(t, h, "level-clears")

	instance := h.runDefinition(t, decideTwice("decide-twice", "level-clears", nil), map[string]any{"amount": float64(2400)})
	if got := instance.Variables["approvalLevel"]; got != "director" {
		t.Fatalf("approvalLevel = %#v after the first decision, want \"director\"", got)
	}
	if err := reviseTo(t, h, instance, 500); err != nil {
		t.Fatalf("complete Revise: %v", err)
	}

	after, err := h.engine.GetInstance(h.ctx, instance.ID)
	if err != nil {
		t.Fatalf("reload the instance: %v", err)
	}
	if got := after.Variables["approvalLevel"]; got != nil {
		t.Errorf("approvalLevel = %#v after a decision that matched no rule for 500: the next step reads the first pass's answer", got)
	}
	if names := taskNames(h.tasksFor(t, instance.ID)); !strings.Contains(strings.Join(names, ","), "After") {
		t.Errorf("the process did not carry on past the decision: %v", names)
	}
}

// The same with the answer renamed by an output mapping.
func TestBusinessRuleTask_NoMatchClearsAMappedAnswer(t *testing.T) {
	h := newServiceTaskHarness(t)
	createLevelTable(t, h, "level-mapped")

	mapped := map[string]any{"output_mapping": map[string]any{"approvalLevel": "approvalLevel"}}
	instance := h.runDefinition(t, decideTwice("decide-twice-mapped", "level-mapped", mapped), map[string]any{"amount": float64(2400)})
	if err := reviseTo(t, h, instance, 500); err != nil {
		t.Fatalf("complete Revise: %v", err)
	}
	after, err := h.engine.GetInstance(h.ctx, instance.ID)
	if err != nil {
		t.Fatalf("reload the instance: %v", err)
	}
	if got := after.Variables["approvalLevel"]; got != nil {
		t.Errorf("approvalLevel = %#v after a mapped decision that matched no rule", got)
	}
}

// A step set to stop when nothing matches refuses the advance and leaves the
// instance where it was.
func TestBusinessRuleTask_NoMatchStopsAStepSetToStop(t *testing.T) {
	h := newServiceTaskHarness(t)
	createLevelTable(t, h, "level-stops")

	stop := map[string]any{"on_no_match": "fail"}
	instance := h.runDefinition(t, decideTwice("decide-twice-stops", "level-stops", stop), map[string]any{"amount": float64(2400)})
	err := reviseTo(t, h, instance, 500)
	if err == nil || !strings.Contains(err.Error(), "matched no rule") {
		t.Fatalf("completing Revise returned %v, want the decision's refusal", err)
	}
	if tasks := h.tasksFor(t, instance.ID); len(tasks) != 1 || tasks[0].Name != "Revise" {
		t.Errorf("the instance moved although the decision stopped it: %v", taskNames(tasks))
	}
}
