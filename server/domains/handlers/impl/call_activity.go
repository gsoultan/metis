package impl

import (
	"context"
	"fmt"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/mapping"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
)

type CallActivityHandler struct {
	engine servicecontracts.EngineRunner
}

func (h *CallActivityHandler) DoExecute(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, node entities.Node, iterationID string) error {
	// BPMN calls it calledElement; the property panel asks for "the process to
	// call" and writes called_process_key. Both are accepted, because a process
	// imported from BPMN XML and one drawn in the designer are the same thing
	// and neither should be told it has no process to call. Without this a call
	// activity built in the designer failed on its first run with "has no
	// called_element property".
	calledElement := node.GetStringProperty("called_element")
	if calledElement == "" {
		calledElement = node.GetStringProperty("called_process_key")
	}
	if calledElement == "" {
		return fmt.Errorf("call activity %s does not say which process to call", node.ID)
	}

	version := intProperty(node, "called_element_version")
	if version == 0 {
		version = intProperty(node, "called_process_version")
	}

	// What the called process is given: everything, or only what the step
	// maps. Resolved the way a decision's and a connector's inputs are, so a
	// source may be a path or a calculation here too; this read bare names
	// only, and "order.supplier" handed the called process nothing.
	vars := instance.Variables
	if in, ok := node.Properties["in_mapping"].(map[string]any); ok && len(in) > 0 {
		vars = mapping.Resolve(in, instance.Variables)
	}

	// We start the sub-process and DO NOT call Proceed yet.
	// The sub-process completion will trigger resumption of this process.
	// It carries its caller's business key: it is work on the same case, and
	// searching by the key finds every instance of it.
	_, err := h.engine.StartInstance(ctx, entities.InstanceStart{
		ProjectID: instance.Project.ID, DefinitionKey: calledElement, Version: version, Variables: vars,
		BusinessKey: instance.BusinessKey, ParentInstanceID: instance.ID, ParentNodeID: node.ID,
	})
	return err
}

// intProperty reads a whole number from the free-form property bag.
//
// It arrives as a float when it has been through JSON and as an int when it has
// not, and a version of zero means "the current one" either way.
func intProperty(node entities.Node, key string) int {
	switch v := node.Properties[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int32:
		return int(v)
	case int64:
		return int(v)
	default:
		return 0
	}
}
