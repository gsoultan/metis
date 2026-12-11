package impl

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gsoultan/metis/internal/pkg/envvar"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/features"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	handlercontracts "github.com/gsoultan/metis/server/domains/handlers/contracts"
	"github.com/gsoultan/metis/server/domains/logic"
	observerContracts "github.com/gsoultan/metis/server/domains/observers/contracts"
	serviceContracts "github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/repositories"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/rs/zerolog/log"
)

// Engine is the concrete BPMN execution engine.  It is exported so that the
// composition root (service.go) can call the wiring helpers (SetJobService etc.)
// without exposing those methods on the ExecutionEngine interface, satisfying ISP.
// All other consumers should depend on the serviceContracts.ExecutionEngine interface.
type Engine struct {
	repo           repositories.Repository
	handlerFactory handlercontracts.NodeHandlerFactory
	dispatcher     observerContracts.EventDispatcher
	jobSvc         serviceContracts.JobEnqueuer
	varHistory     serviceContracts.VariableHistoryWriter
	// Decoded definitions, bounded and keyed by tenant. See definition_cache.go.
	definitions *definitionCache
	// The instance list's status counts, reused for a moment. See
	// instance_count_cache.go.
	instanceCounts *instanceCountCache
	// starters is the People directory a run's starter is read from. Nil
	// keeps who started a run and nothing more about them.
	starters starterDirectory
}

// EngineOption is a functional option for configuring an Engine after construction.
// Options are used by the composition root (service.go) to resolve circular
// dependencies (engine ↔ jobSvc, engine ↔ handlerFactory) without exposing
// mutable public setter methods on the Engine type.
type EngineOption func(*Engine)

// WithJobService injects the JobEnqueuer the engine queues timers through.
func WithJobService(js serviceContracts.JobEnqueuer) EngineOption {
	return func(e *Engine) { e.jobSvc = js }
}

// WithHandlerFactory injects the factory used to resolve BPMN node handlers.
func WithHandlerFactory(hf handlercontracts.NodeHandlerFactory) EngineOption {
	return func(e *Engine) { e.handlerFactory = hf }
}

// WithVariableHistoryService injects the snapshot writer for variable history.
func WithVariableHistoryService(vh serviceContracts.VariableHistoryWriter) EngineOption {
	return func(e *Engine) { e.varHistory = vh }
}

// NewExecutionEngine constructs an Engine with its mandatory dependencies.
// Pass EngineOption values (WithJobService, WithHandlerFactory, etc.) to inject
// collaborators that depend on the engine itself (circular dependencies).
// Returns the concrete *Engine so the composition root can apply options; assign
// the result to serviceContracts.ExecutionEngine at the public API boundary.
func NewExecutionEngine(
	repo repositories.Repository,
	dispatcher observerContracts.EventDispatcher,
	opts ...EngineOption,
) *Engine {
	e := &Engine{
		repo: repo, dispatcher: dispatcher,
		definitions: newDefinitionCache(), instanceCounts: newInstanceCountCache(),
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// Apply runs additional EngineOptions on an already-constructed Engine.
// This is used by the composition root to inject collaborators that couldn't
// be provided at construction time due to circular dependencies.
func (e *Engine) Apply(opts ...EngineOption) {
	for _, opt := range opts {
		opt(e)
	}
}

func (e *Engine) StartProcess(ctx context.Context, projectID uuid.UUID, definitionKey string, vars map[string]any) (uuid.UUID, error) {
	return e.StartSubProcess(ctx, projectID, definitionKey, 0, vars, uuid.Nil, "")
}

func (e *Engine) StartSubProcess(ctx context.Context, projectID uuid.UUID, definitionKey string, version int, vars map[string]any, parentInstanceID uuid.UUID, parentNodeID string) (uuid.UUID, error) {
	return e.StartInstance(ctx, entities.InstanceStart{
		ProjectID: projectID, DefinitionKey: definitionKey, Version: version, Variables: vars,
		ParentInstanceID: parentInstanceID, ParentNodeID: parentNodeID,
	})
}

// StartInstance starts an instance, refusing a business key it could not
// store or that would read as something else: longer than the column, or
// holding a control character, which a log line or a CSV export would show
// as a different key.
func (e *Engine) StartInstance(ctx context.Context, start entities.InstanceStart) (uuid.UUID, error) {
	if err := checkBusinessKey(start.BusinessKey); err != nil {
		return uuid.Nil, err
	}
	var instanceID uuid.UUID
	err := e.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		cmd := NewStartProcessCommand(e, start.ProjectID, start.DefinitionKey, start.Version, start.Variables, start.ParentInstanceID, start.ParentNodeID)
		cmd.businessKey = start.BusinessKey
		cmd.startedBy = start.StartedBy
		err := cmd.Execute(txCtx)
		instanceID = cmd.InstanceID
		return err
	})
	return instanceID, err
}

func (e *Engine) startProcessInternal(ctx context.Context, projectID uuid.UUID, definitionKey string, version int, vars map[string]any, parentInstanceID uuid.UUID, parentNodeID, startNodeID, businessKey, startedBy string) (uuid.UUID, error) {
	var m models.ProcessDefinitionModel
	var err error
	// Resolved within the project, not across the tenant: two projects in one
	// organization can both hold this key, and picking the wrong one would run
	// the wrong process model under the right name.
	if version > 0 {
		m, err = e.repo.Definition().GetByProjectKeyAndVersion(ctx, projectID, definitionKey, version)
	} else {
		m, err = e.repo.Definition().GetLiveByProjectKey(ctx, projectID, definitionKey)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not find definition: %w", err)
	}
	def := adapters.DefinitionEntityAdapter{Model: m}.ToEntity()

	startNode, err := startNodeOf(def, startNodeID)
	if err != nil {
		return uuid.Nil, err
	}
	// A run started by another run is given what its parent's step maps to
	// it, and that step was checked when the parent was deployed.
	if parentInstanceID == uuid.Nil {
		if err := refuseStarterVariable(vars); err != nil {
			return uuid.Nil, err
		}
		if vars, err = admittedStartVariables(def.Key, startNode, vars); err != nil {
			return uuid.Nil, err
		}
		if vars, err = e.withStarter(ctx, projectID, startedBy, vars); err != nil {
			return uuid.Nil, err
		}
	} else if startedBy, vars, err = e.inheritStarter(ctx, parentInstanceID, vars); err != nil {
		return uuid.Nil, err
	}

	idObj, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("generate instance id: %w", err)
	}

	instance := entities.ProcessInstance{
		ID:          idObj,
		Project:     &entities.Project{ID: projectID},
		Definition:  &entities.ProcessDefinition{ID: def.ID},
		Status:      entities.ProcessActive,
		BusinessKey: businessKey,
		StartedBy:   startedBy,
		Variables:   vars,
		CreatedAt:   time.Now(),
	}
	instance.AddToken(startNode)
	if err := refuseOversizedStart(vars, maxInstanceVariablesBytes()); err != nil {
		return uuid.Nil, err
	}

	if parentInstanceID != uuid.Nil {
		instance.ParentInstance = &entities.ProcessInstance{ID: parentInstanceID}
		instance.ParentNode = &entities.Node{ID: parentNodeID}
	}

	err = e.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		_, err := e.repo.Process().Create(txCtx, adapters.InstanceModelAdapter{Instance: instance}.ToModel())
		if err != nil {
			return err
		}

		// Activate Event Sub-processes start events for the process level
		for _, node := range def.Nodes {
			if !node.IsEventSubProcess || node.ParentID != "" {
				continue
			}
			// Find start event in this event sub-process
			for _, sn := range def.Nodes {
				if sn.ParentID != node.ID || sn.Type != entities.StartEvent {
					continue
				}
				if err := e.activateEventNode(txCtx, &instance, sn); err != nil {
					return fmt.Errorf("activate event sub-process start %s: %w", sn.ID, err)
				}
			}
		}

		e.dispatcher.Dispatch(txCtx, entities.ProcessEvent{
			Type:      entities.EventProcessStarted,
			Instance:  &instance,
			Project:   instance.Project,
			Timestamp: time.Now().Unix(),
			Variables: instance.Variables,
		})

		return e.ExecuteNode(txCtx, &instance, def, startNode.ID)
	})

	return idObj, err
}

func (e *Engine) GetInstance(ctx context.Context, id uuid.UUID) (entities.ProcessInstance, error) {
	m, err := e.repo.Process().Get(ctx, id)
	if err != nil {
		return entities.ProcessInstance{}, err
	}
	return adapters.InstanceEntityAdapter{Model: m}.ToEntity(), nil
}

func (e *Engine) GetInstanceForUpdate(ctx context.Context, id uuid.UUID) (entities.ProcessInstance, error) {
	m, err := e.repo.Process().GetForUpdate(ctx, id)
	if err != nil {
		return entities.ProcessInstance{}, err
	}
	return adapters.InstanceEntityAdapter{Model: m}.ToEntity(), nil
}

func (e *Engine) GetProcessDefinition(ctx context.Context, id uuid.UUID) (*entities.ProcessDefinition, error) {
	// Read through the bounded, tenant-keyed cache: a definition is immutable
	// once deployed, and this is read on every job, message and timer.
	return e.loadDefinition(ctx, id)
}

func (e *Engine) ListInstances(ctx context.Context, projectID uuid.UUID) ([]entities.ProcessInstance, error) {
	var ms []models.ProcessInstanceModel
	var err error
	if projectID != uuid.Nil {
		ms, err = e.repo.Process().ListByProject(ctx, projectID)
	} else {
		ms, err = e.repo.Process().List(ctx)
	}
	if err != nil {
		return nil, err
	}
	res := make([]entities.ProcessInstance, len(ms))
	for i, m := range ms {
		res[i] = adapters.InstanceEntityAdapter{Model: m}.ToEntity()
	}
	return res, nil
}

func (e *Engine) ListSubProcesses(ctx context.Context, parentInstanceID uuid.UUID) ([]entities.ProcessInstance, error) {
	ms, err := e.repo.Process().ListByParent(ctx, parentInstanceID)
	if err != nil {
		return nil, err
	}
	res := make([]entities.ProcessInstance, len(ms))
	for i, m := range ms {
		res[i] = adapters.InstanceEntityAdapter{Model: m}.ToEntity()
	}
	return res, nil
}

// GetExecutionPath is the nodes an instance has reached, in the order it first
// reached them, and how often it reached each.
//
// Counted by the repository rather than from the trail: reading the trail to
// count it held every entry the instance had ever written in memory, and the
// answer is only as long as the process is wide.
func (e *Engine) GetExecutionPath(ctx context.Context, instanceID uuid.UUID) (entities.ExecutionPath, error) {
	visits, err := e.repo.Audit().NodeVisits(ctx, instanceID, entities.EventNodeReached)
	if err != nil {
		return entities.ExecutionPath{}, err
	}
	var nodes []*entities.Node
	frequencies := make(map[string]int, len(visits))
	for _, v := range visits {
		nodes = append(nodes, &entities.Node{ID: v.NodeID})
		frequencies[v.NodeID] = v.Visits
	}
	return entities.ExecutionPath{
		Nodes:       nodes,
		Frequencies: frequencies,
	}, nil
}

// GetAuditLogs is an instance's whole trail, oldest first, for the callers that
// act on every entry. A screen reads GetLatestAuditLogs.
func (e *Engine) GetAuditLogs(ctx context.Context, instanceID uuid.UUID) ([]entities.AuditEntry, error) {
	ms, err := e.repo.Audit().ListByInstance(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	return auditEntities(ms), nil
}

// AuditPageMax is the most entries one read of an instance's trail returns,
// and what a caller that names no limit is given.
//
// The timeline used to read the whole trail, and an instance that loops for a
// year has written more than any page should hold: a few hundred bytes an
// entry, times every visit to every step. A thousand is more than a timeline
// can usefully show and far less than a replica can be made to hold.
const AuditPageMax = 1000

// GetLatestAuditLogs is a window of an instance's trail counted back from its
// newest entry, oldest first, and how many entries there are in all.
//
// limit is clamped to AuditPageMax, and zero or less means AuditPageMax:
// bounded whatever the caller asks, so the read cannot be widened from
// outside. offset counts back from the newest, so the next page further into
// the past is offset+limit.
func (e *Engine) GetLatestAuditLogs(ctx context.Context, instanceID uuid.UUID, limit, offset int) ([]entities.AuditEntry, int64, error) {
	if limit <= 0 || limit > AuditPageMax {
		limit = AuditPageMax
	}
	offset = max(offset, 0)
	ms, total, err := e.repo.Audit().LatestByInstance(ctx, instanceID, int64(limit), int64(offset))
	if err != nil {
		return nil, 0, err
	}
	return auditEntities(ms), total, nil
}

func auditEntities(ms []models.AuditModel) []entities.AuditEntry {
	res := make([]entities.AuditEntry, len(ms))
	for i, m := range ms {
		res[i] = adapters.AuditEntityAdapter{Model: m}.ToEntity()
	}
	return res
}

// maxExecutionDepth bounds how many nodes a single synchronous execution may
// traverse before the engine refuses to continue.
//
// ExecuteNode → handler → Proceed → followOutgoingFlows → ExecuteNode is
// mutually recursive with no natural base case: a definition that loops back to
// an earlier task — a retry loop, an entirely ordinary modelling pattern —
// recurses once per iteration inside a single transaction, and enough
// iterations overflow the stack and take down the whole server, since this runs
// on the HTTP handler goroutine.
//
// Raising an incident at a bound is not a fix for the recursion; it converts an
// unrecoverable crash into a diagnosable BPMN error naming the node that
// looped. The real fix is an async continuation model, which is tracked in the
// execution plan.
const maxExecutionDepth = 200

// envMaxExecutionDepth overrides maxExecutionDepth for deployments with
// legitimately deep synchronous processes.
const envMaxExecutionDepth = "METIS_MAX_EXECUTION_DEPTH"

type executionDepthKey struct{}

// executionDepthLimit returns the configured traversal bound.
func executionDepthLimit() int {
	if raw := envvar.Get(envMaxExecutionDepth); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return n
		}
	}
	return maxExecutionDepth
}

// maxExecutionNodes bounds how many nodes a single synchronous execution may
// run in total, across every branch.
//
// The depth bound only limits the longest path. followOutgoingFlows runs every
// outgoing flow, so a definition of thirty layers of two-way parallel splits is
// thirty deep and still runs 2^30 nodes, one after another on one worker and
// inside one transaction. Counting every node the execution enters, not just
// the ones on the current path, bounds that too.
const maxExecutionNodes = 10_000

// envMaxExecutionNodes overrides maxExecutionNodes for deployments with
// legitimately wide synchronous processes.
const envMaxExecutionNodes = "METIS_MAX_EXECUTION_NODES"

// executionBudgetKey holds the count of nodes the current synchronous
// execution has entered. It is a pointer shared by every branch, unlike the
// depth, which each branch carries as its own value.
type executionBudgetKey struct{}

// executionNodeLimit returns the configured per-execution node budget.
func executionNodeLimit() int64 {
	if raw := envvar.Get(envMaxExecutionNodes); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return maxExecutionNodes
}

// enterNode increments the traversal depth and the node count for this
// execution, returning an error once either bound is exceeded.
func enterNode(ctx context.Context, nodeID string) (context.Context, error) {
	// An absent depth means this is the first node of the execution.
	depth := 0
	if current, ok := ctx.Value(executionDepthKey{}).(int); ok {
		depth = current
	}
	depth++
	if limit := executionDepthLimit(); depth > limit {
		return nil, fmt.Errorf(
			"BPMN_ERROR:execution exceeded %d nodes at %q; the definition most likely contains an "+
				"unbounded loop. Break the cycle, or raise %s if the process is legitimately this deep",
			limit, nodeID, envMaxExecutionDepth)
	}

	// An absent counter likewise means this is the first node, and the
	// counter it creates is shared by every node this execution reaches.
	entered, ok := ctx.Value(executionBudgetKey{}).(*atomic.Int64)
	if !ok {
		entered = new(atomic.Int64)
		ctx = context.WithValue(ctx, executionBudgetKey{}, entered)
	}
	if limit := executionNodeLimit(); entered.Add(1) > limit {
		return nil, fmt.Errorf(
			"BPMN_ERROR:execution ran more than %d nodes in one pass at %q; the definition most likely "+
				"fans out without bound. Reduce the branching, or raise %s if the process is legitimately this wide",
			limit, nodeID, envMaxExecutionNodes)
	}
	return context.WithValue(ctx, executionDepthKey{}, depth), nil
}

func (e *Engine) ExecuteNode(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string) error {
	return e.ExecuteNodeIteration(ctx, instance, def, nodeID, "")
}

func (e *Engine) ExecuteNodeIteration(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string, iterationID string) error {
	ctx, err := enterNode(ctx, nodeID)
	if err != nil {
		return err
	}
	return e.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		cmd := NewExecuteNodeCommand(e, instance, def, nodeID, iterationID)
		return cmd.Execute(txCtx)
	})
}

func (e *Engine) executeNodeInternal(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string, iterationID string) error {
	node := def.FindNode(nodeID)
	if node == nil {
		return fmt.Errorf("node %s not found", nodeID)
	}

	e.dispatcher.Dispatch(ctx, entities.ProcessEvent{
		Type:      entities.EventNodeReached,
		Instance:  instance,
		Project:   instance.Project,
		Node:      node,
		Timestamp: time.Now().Unix(),
		Variables: instance.Variables,
	})

	handler, err := e.handlerFactory.GetHandler(node.Type)
	if err != nil {
		return err
	}

	// Boundary Events: activation.
	//
	// A failure here must abort the node. If a subscription or timer is not
	// persisted, the boundary event can never fire and the instance waits
	// forever with no incident raised — the failure would be invisible.
	events := def.GetBoundaryEvents(node.ID)
	for _, event := range events {
		if err := e.activateEventNode(ctx, instance, event); err != nil {
			return fmt.Errorf("activate boundary event %s on node %s: %w", event.ID, node.ID, err)
		}
	}

	err = handler.Execute(ctx, instance, def, *node, iterationID)
	if err != nil {
		bpmnError := ""
		if strings.HasPrefix(err.Error(), "BPMN_ERROR:") {
			bpmnError = strings.TrimPrefix(err.Error(), "BPMN_ERROR:")
		}

		// Boundary Events: check for error boundary events
		events := def.GetBoundaryEvents(node.ID)
		for _, event := range events {
			catchCode := event.GetStringProperty("error_code")
			if catchCode != "" {
				if bpmnError != "" && (catchCode == bpmnError || catchCode == "*") {
					return e.Proceed(ctx, instance, def, event.ID)
				}
				if bpmnError == "" && catchCode == "*" {
					return e.Proceed(ctx, instance, def, event.ID)
				}
			}
		}
		return err
	}

	return nil
}

func (e *Engine) Proceed(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string) error {
	return e.ProceedIteration(ctx, instance, def, nodeID, "")
}

func (e *Engine) ProceedIteration(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string, iterationID string) error {
	return e.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		cmd := NewProceedCommand(e, instance, def, nodeID, iterationID)
		return cmd.Execute(txCtx)
	})
}

// proceedInternal advances a process instance past nodeID at the end of the
// current transaction.  It is called by ProceedIteration via UnitOfWork.Do.
func (e *Engine) proceedInternal(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string, iterationID string) error {
	node := def.FindNode(nodeID)

	// Step 1: handle interrupting boundary events.
	if err := e.handleBoundaryInterrupt(ctx, instance, def, node); err != nil {
		return err
	}

	// Step 2: remove the token (simple case) or check multi-instance completion.
	done, err := e.removeOrCheckMultiInstance(ctx, instance, def, node, nodeID, iterationID)
	if err != nil || !done {
		return err // not done yet — wait for remaining iterations
	}

	// Steps 3–5: the activity is done; what follows is the same however it
	// became done.
	return e.continuePastFinished(ctx, instance, def, node, nodeID)
}

// conditionalSweepKey marks a conditional re-evaluation already in progress.
type conditionalSweepKey struct{}

// resumeSatisfiedConditionalEvents advances any conditional event in this
// instance whose condition has become true.
//
// A conditional event waits on the process's own data rather than on a clock or
// an inbound message, so nothing external will ever wake it: the only thing
// that can make its condition true is another part of this same instance
// changing a variable. This is that moment — the end of an advance, after the
// outgoing flows have run and whatever they set is visible.
//
// It reads the tokens rather than a subscription table. The token already
// records where the instance is waiting, so a conditional event needs no row of
// its own, no migration, and no way for the two to disagree.
//
// The context flag stops the sweep re-entering itself: proceeding a conditional
// event runs a full advance, which ends here again, and two conditional events
// that each satisfy the other would otherwise recurse until the stack gave out.
// One sweep per top-level advance is enough — anything a resumed event changes
// is picked up by the sweep at the end of *its* advance.
func (e *Engine) resumeSatisfiedConditionalEvents(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition) error {
	if ctx.Value(conditionalSweepKey{}) != nil {
		return nil
	}

	waiting := e.waitingConditionalNodes(instance, def)
	if len(waiting) == 0 {
		// The overwhelmingly common case, and it costs one pass over the
		// instance's tokens with no query and no allocation behind it.
		return nil
	}

	sweepCtx := context.WithValue(ctx, conditionalSweepKey{}, true)
	for _, node := range waiting {
		expr := node.GetStringProperty("condition_expression")
		if !logic.GetConditionEvaluatorChain().Evaluate(expr, instance.Variables) {
			continue
		}
		if err := e.Proceed(sweepCtx, instance, def, node.ID); err != nil {
			return fmt.Errorf("resume conditional event %s: %w", node.ID, err)
		}
	}
	return nil
}

// waitingConditionalNodes returns the conditional events this instance is
// currently parked on.
func (e *Engine) waitingConditionalNodes(instance *entities.ProcessInstance, def *entities.ProcessDefinition) []*entities.Node {
	// Both of these stay nil unless the instance actually holds a conditional
	// event. This runs at the end of every advance, so allocating a map on the
	// overwhelmingly common path — no conditional events anywhere — would be a
	// per-token-move allocation to answer "no".
	var waiting []*entities.Node
	var seen map[string]bool
	for i := range instance.Tokens {
		token := &instance.Tokens[i]
		if token.Node == nil || seen[token.Node.ID] {
			continue
		}
		// The token carries a node as it was when the token was made. The
		// definition is the authority on what that node is configured to do, so
		// the lookup is by id — a token holding a stale copy would be read with
		// whatever the condition used to say.
		node := def.FindNode(token.Node.ID)
		if node == nil {
			continue
		}
		if node.GetStringProperty("condition_expression") != "" {
			if seen == nil {
				seen = make(map[string]bool, 1)
			}
			seen[node.ID] = true
			waiting = append(waiting, node)
		}
	}
	return waiting
}

// handleBoundaryInterrupt removes the host activity token when an interrupting
// boundary event fires and cleans up related subscriptions.
//
// Deletion errors are returned, not ignored: a subscription that outlives its
// node can re-trigger an already-completed activity when a later signal or
// message arrives, producing duplicate execution.
func (e *Engine) handleBoundaryInterrupt(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, node *entities.Node) error {
	if node == nil || node.Type != entities.BoundaryEvent || node.AttachedToRef == "" {
		return nil
	}
	// A non-interrupting boundary event notifies and leaves the work running:
	// its activity keeps its token and its other boundary events stay armed.
	// That is what lets a repeating timer nag while an approval is still open.
	if node.IsNonInterrupting() {
		return nil
	}

	if err := e.endActivity(ctx, instance, def.FindNode(node.AttachedToRef)); err != nil {
		return err
	}
	for _, ev := range def.GetBoundaryEvents(node.AttachedToRef) {
		if err := e.repo.Subscription().DeleteByNode(ctx, instance.ID, ev.ID); err != nil {
			return fmt.Errorf("delete subscription for boundary event %s: %w", ev.ID, err)
		}
	}
	return nil
}

// cleanupEventBasedGatewaySiblings cancels competing tokens when one branch of
// an event-based gateway is taken.
func (e *Engine) cleanupEventBasedGatewaySiblings(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string) error {
	for _, inFlow := range def.GetIncomingFlows(nodeID) {
		src := def.FindNode(inFlow.SourceRef)
		if src == nil || src.Type != entities.EventBasedGateway {
			continue
		}
		for _, siblingFlow := range def.GetOutgoingFlows(src.ID) {
			if siblingFlow.TargetRef == nodeID {
				continue
			}
			if targetNode := def.FindNode(siblingFlow.TargetRef); targetNode != nil {
				instance.RemoveTokenByNode(targetNode)
			}
			if err := e.repo.Subscription().DeleteByNode(ctx, instance.ID, siblingFlow.TargetRef); err != nil {
				return fmt.Errorf("cancel event-gateway sibling %s: %w", siblingFlow.TargetRef, err)
			}
		}
	}
	return nil
}

// cleanupSubscriptions removes subscriptions for boundary events attached to
// nodeID and the catch-event subscription for nodeID itself.
func (e *Engine) cleanupSubscriptions(ctx context.Context, instance *entities.ProcessInstance, nodeID string, def *entities.ProcessDefinition) error {
	for _, ev := range def.GetBoundaryEvents(nodeID) {
		if err := e.repo.Subscription().DeleteByNode(ctx, instance.ID, ev.ID); err != nil {
			return fmt.Errorf("delete subscription for boundary event %s: %w", ev.ID, err)
		}
	}
	if err := e.repo.Subscription().DeleteByNode(ctx, instance.ID, nodeID); err != nil {
		return fmt.Errorf("delete subscription for node %s: %w", nodeID, err)
	}
	return nil
}

// followOutgoingFlows adds tokens to every target node and executes them.
func (e *Engine) followOutgoingFlows(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID string) error {
	flows := def.GetOutgoingFlows(nodeID)
	if len(flows) == 0 {
		return e.UpdateInstance(ctx, *instance)
	}
	for _, flow := range flows {
		targetNode := def.FindNode(flow.TargetRef)
		if targetNode != nil {
			instance.AddToken(targetNode)
		}
		if err := e.UpdateInstance(ctx, *instance); err != nil {
			return err
		}
		if err := e.ExecuteNode(ctx, instance, def, flow.TargetRef); err != nil {
			return err
		}
	}
	return nil
}

// activateEventNode registers the signal/message subscriptions and timer job
// that let a catching event node fire later.
//
// Every failure is returned rather than logged-and-ignored: an event node whose
// subscription was not persisted is a token that can never advance, and the
// process would hang with no incident to investigate.
func (e *Engine) activateEventNode(ctx context.Context, instance *entities.ProcessInstance, node *entities.Node) error {
	if signalName := node.GetStringProperty("signal_name"); signalName != "" {
		sub := entities.NewSignalSubscription(instance.Project, instance, node, signalName)
		if err := e.repo.Subscription().Create(ctx, adapters.SubscriptionModelAdapter{Subscription: sub}.ToModel()); err != nil {
			return fmt.Errorf("create signal subscription %q for node %s: %w", signalName, node.ID, err)
		}
	}
	if messageName := node.GetStringProperty("message_name"); messageName != "" {
		correlationKey, err := entities.ResolveCorrelationKey(node.GetStringProperty("correlation_key"), instance.Variables)
		if err != nil {
			return fmt.Errorf("resolve correlation key for message %q on node %s: %w", messageName, node.ID, err)
		}
		sub := entities.NewMessageSubscription(instance.Project, instance, node, messageName, correlationKey)
		if err := e.repo.Subscription().Create(ctx, adapters.SubscriptionModelAdapter{Subscription: sub}.ToModel()); err != nil {
			return fmt.Errorf("create message subscription %q for node %s: %w", messageName, node.ID, err)
		}
	}
	if duration := node.GetStringProperty("timer_duration"); duration != "" && e.jobSvc != nil {
		if err := e.jobSvc.EnqueueTimer(ctx, *instance, *node, duration); err != nil {
			return fmt.Errorf("enqueue timer %q for node %s: %w", duration, node.ID, err)
		}
	}
	return nil
}

func (e *Engine) UpdateInstance(ctx context.Context, instance entities.ProcessInstance) error {
	if err := e.refuseGrowthPastCap(ctx, instance.ID, instance.Variables, maxInstanceVariablesBytes()); err != nil {
		return err
	}
	if err := e.repo.Process().Update(ctx, adapters.InstanceModelAdapter{Instance: instance}.ToModel()); err != nil {
		return err
	}
	e.captureVariableSnapshot(ctx, instance)
	return nil
}

// captureVariableSnapshot writes a variable snapshot when a
// VariableHistoryWriter is configured.
//
// Snapshots are observability, not execution state, so a failure is logged
// rather than propagated — losing a history row must not fail a business
// transaction. It is logged, though: the previous version discarded the error
// while its comment claimed otherwise, so failures were invisible.
func (e *Engine) captureVariableSnapshot(ctx context.Context, instance entities.ProcessInstance) {
	if e.varHistory == nil {
		return
	}
	snap := entities.VariableSnapshot{
		Instance:   &instance,
		Variables:  maps.Clone(instance.Variables),
		CapturedAt: time.Now(),
	}
	// Attempt, so inside a transaction the write takes a savepoint. On
	// PostgreSQL a failed statement aborts the whole transaction, so logging
	// and carrying on — as this did — failed the business transaction anyway,
	// at its next statement, with "current transaction is aborted".
	if err := e.repo.UnitOfWork().Attempt(ctx, func(ctx context.Context) error {
		return e.varHistory.CaptureSnapshot(ctx, snap)
	}); err != nil {
		log.Warn().Err(err).
			Str("instanceId", instance.ID.String()).
			Msg("failed to capture variable snapshot")
	}
}

func (e *Engine) DispatchEvent(ctx context.Context, event entities.ProcessEvent) {
	e.dispatcher.Dispatch(ctx, event)
}

func (e *Engine) BroadcastSignal(ctx context.Context, projectID uuid.UUID, signalName string, vars map[string]any) error {
	if err := refuseStarterVariable(vars); err != nil {
		return err
	}
	ms, err := e.repo.Subscription().FindSignals(ctx, projectID, signalName)
	if err != nil {
		return err
	}

	// A signal is a broadcast: every waiting instance is entitled to it, so one
	// subscriber that fails must not silence the rest. Failures are collected and
	// reported together — the same choice TriggerCompensation makes, and for the
	// same reason. Returning on the first one delivered the signal to whichever
	// subscribers happened to sort earlier and skipped the others without a word.
	var errs []error
	for _, m := range ms {
		sub := adapters.SubscriptionEntityAdapter{Model: m}.ToEntity()
		if err := e.triggerSubscription(ctx, sub, vars); err != nil {
			errs = append(errs, fmt.Errorf("trigger signal subscription %s: %w", sub.ID, err))
		}
	}

	// Signal start events are a separate audience; a failed subscriber must not
	// stop the signal from starting the processes that wait for it.
	if _, err := e.triggerStartEvents(ctx, projectID, "signal_name", signalName, vars); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

func (e *Engine) SendMessage(ctx context.Context, projectID uuid.UUID, messageName, correlationKey string, vars map[string]any) error {
	if err := refuseStarterVariable(vars); err != nil {
		return err
	}
	ms, err := e.repo.Subscription().FindMessages(ctx, projectID, messageName, correlationKey)
	if err != nil {
		return err
	}

	// A correlated message normally has a single recipient, but an uncorrelated
	// one fans out to every instance waiting on that message name, so the same
	// all-or-report rule applies.
	var errs []error
	delivered := 0
	for _, m := range ms {
		sub := adapters.SubscriptionEntityAdapter{Model: m}.ToEntity()
		if err := e.triggerSubscription(ctx, sub, vars); err != nil {
			errs = append(errs, fmt.Errorf("trigger message subscription %s: %w", sub.ID, err))
			continue
		}
		delivered++
	}

	// Message start events carry no correlation key, so they are only in scope
	// for an uncorrelated message.
	if correlationKey == "" {
		started, err := e.triggerStartEvents(ctx, projectID, "message_name", messageName, vars)
		delivered += started
		if err != nil {
			errs = append(errs, err)
		}
	}

	return partlyDelivered(delivered, errors.Join(errs...))
}

// StartFromMessage starts the processes whose message start event listens for
// messageName, without reaching any instance already waiting on it.
//
// It is SendMessage for a message that names no instance and comes from a
// source that cannot be taken to mean "every waiting instance" — a broker
// message that simply carried no correlation key.
func (e *Engine) StartFromMessage(ctx context.Context, projectID uuid.UUID, messageName string, vars map[string]any) (int, error) {
	started, err := e.triggerStartEvents(ctx, projectID, "message_name", messageName, vars)
	return started, partlyDelivered(started, err)
}

// partlyDelivered marks err as ErrMessagePartlyDelivered when some of the
// message's recipients had already committed: each commits on its own, so
// sending the message again would repeat them.
func partlyDelivered(delivered int, err error) error {
	if err == nil || delivered == 0 {
		return err
	}
	return fmt.Errorf("%w (%d committed): %w", serviceContracts.ErrMessagePartlyDelivered, delivered, err)
}

// triggerSubscription advances the instance waiting on sub, merging vars into
// its variables.
//
// The whole read-modify-write runs inside one UnitOfWork. GetForUpdate takes a
// SELECT ... FOR UPDATE row lock, and outside a transaction that lock is
// released the instant the statement returns — so the previous version, which
// loaded the instance before opening the transaction, provided no protection at
// all. Two messages correlating to the same instance could each read the same
// state and the second write would silently discard the first one's variables.
func (e *Engine) triggerSubscription(ctx context.Context, sub entities.EventSubscription, vars map[string]any) error {
	if sub.Instance == nil || sub.Node == nil {
		return fmt.Errorf("subscription %s has no instance or node reference", sub.ID)
	}

	return e.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		m, err := e.repo.Process().GetForUpdate(txCtx, sub.Instance.ID)
		if err != nil {
			return fmt.Errorf("lock instance %s: %w", sub.Instance.ID, err)
		}
		instance := adapters.InstanceEntityAdapter{Model: m}.ToEntity()
		if instance.Definition == nil {
			return fmt.Errorf("instance %s has no definition reference", instance.ID)
		}

		def, err := e.loadDefinition(txCtx, instance.Definition.ID)
		if err != nil {
			return fmt.Errorf("load definition %s: %w", instance.Definition.ID, err)
		}

		for k, v := range vars {
			instance.SetVariable(k, v)
		}

		if err := e.repo.Subscription().Delete(txCtx, sub.ID); err != nil {
			return fmt.Errorf("delete subscription %s: %w", sub.ID, err)
		}
		return e.Proceed(txCtx, &instance, def, sub.Node.ID)
	})
}

// triggerStartEvents starts one instance of each process in the project whose
// live version has a top-level start event declaring propName == propValue — a
// message or signal start event — and starts it at that event.
//
// It used to walk every stored version of every process and start an instance
// for each version that matched, so a message started as many instances as
// the process had versions; each of them was the live version, whether or not
// the live version still listened; and each began at the definition's first
// start event rather than the one that matched. One process, one start, at the
// event that was triggered.
//
// A start event inside an event sub-process is not a way into a new instance —
// it belongs to one already running, and reaches it through its subscription.
//
// The processes are the project's keys, read once each. They were found by
// reading the project's definitions, every version of every process newest
// first, which stopped at a thousand rows: a process deployed before another
// had a thousand newer versions was never looked at, and the message or signal
// did not start it.
//
// Failures are collected rather than returned at the first: a broadcast owes
// every process that listens its start, and one that fails must not silence
// the rest.
func (e *Engine) triggerStartEvents(ctx context.Context, projectID uuid.UUID, propName, propValue string, vars map[string]any) (int, error) {
	keys, err := e.repo.Definition().ListKeysByProject(ctx, projectID)
	if err != nil {
		return 0, fmt.Errorf("list the processes of project %s: %w", projectID, err)
	}

	var errs []error
	started := 0
	for _, key := range keys {
		ok, err := e.startIfListening(ctx, projectID, key, propName, propValue, vars)
		if err != nil {
			errs = append(errs, err)
		}
		if ok {
			started++
		}
	}
	return started, errors.Join(errs...)
}

// startIfListening starts key's live version at its start event declaring
// propName == propValue, if it has one, and says whether it started.
func (e *Engine) startIfListening(ctx context.Context, projectID uuid.UUID, key, propName, propValue string, vars map[string]any) (bool, error) {
	live, err := e.repo.Definition().GetLiveByProjectKey(ctx, projectID, key)
	if errors.Is(err, apierr.ErrNotFound) {
		// Nothing of this process is live, so nothing of it can start.
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find the live version of %s: %w", key, err)
	}
	def := adapters.DefinitionEntityAdapter{Model: live}.ToEntity()
	start := listeningStartEvent(def, propName, propValue)
	if start == nil {
		return false, nil
	}
	// The version is pinned to the one just read, so a deploy landing between
	// this check and the start cannot swap in a version without this event.
	err = e.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		cmd := NewStartProcessCommand(e, projectID, key, def.Version, vars, uuid.Nil, "")
		cmd.startNodeID = start.ID
		return cmd.Execute(txCtx)
	})
	if err != nil {
		return false, fmt.Errorf("start process %s from %s %q: %w", key, propName, propValue, err)
	}
	return true, nil
}

// listeningStartEvent returns the definition's top-level start event that
// declares propName == propValue, or nil.
func listeningStartEvent(def *entities.ProcessDefinition, propName, propValue string) *entities.Node {
	for _, node := range def.Nodes {
		if node.Type == entities.StartEvent && node.ParentID == "" && node.GetStringProperty(propName) == propValue {
			return node
		}
	}
	return nil
}

// startNodeOf returns the start event an instance begins at: the one named, or
// the definition's default when none is.
func startNodeOf(def *entities.ProcessDefinition, startNodeID string) (*entities.Node, error) {
	if startNodeID == "" {
		if start := def.GetStartNode(); start != nil {
			return start, nil
		}
		return nil, fmt.Errorf("definition %s has no start event", def.Key)
	}
	start := def.FindNode(startNodeID)
	if start == nil || start.Type != entities.StartEvent {
		return nil, fmt.Errorf("definition %s has no start event %q", def.Key, startNodeID)
	}
	return start, nil
}

// TriggerEscalation walks from the throwing node up through its ancestors,
// offering the escalation to each level's boundary events and event
// sub-processes until one takes it.
//
// "Did a handler take it" and "did the handler fail" are separate answers. They
// used to share one error return, so a handler that failed for a real reason —
// a database error, a failure inside the handler path — read as "nothing here"
// and the escalation was passed up to an outer handler as well. That both hid
// the failure and ran a second handler for one escalation.
func (e *Engine) TriggerEscalation(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, node entities.Node, escalationCode string) error {
	currNodeID := node.ID
	if node.ParentID != "" {
		currNodeID = node.ParentID
	}

	for currNodeID != "" {
		handled, err := e.checkBoundaryEscalation(ctx, instance, def, currNodeID, escalationCode)
		if err != nil {
			return err
		}
		if handled {
			return nil
		}

		handled, err = e.checkEventSubProcessEscalation(ctx, instance, def, currNodeID, escalationCode)
		if err != nil {
			return err
		}
		if handled {
			return nil
		}

		parent := def.FindNode(currNodeID)
		if parent != nil {
			currNodeID = parent.ParentID
		} else {
			currNodeID = ""
		}
	}

	// BPMN 2.0 treats an escalation as a notification, not a fault: one that
	// reaches the top uncaught is tolerated rather than raised. It is logged so
	// a model that reports something nobody listens for is still visible.
	log.Warn().
		Str("instanceId", instance.ID.String()).
		Str("nodeId", node.ID).
		Str("escalationCode", escalationCode).
		Msg("Escalation reached the top of the process with no handler")
	return nil
}

// isEscalationBoundary reports whether be is an escalation catch event.
//
// GetBoundaryEvents returns boundary events of every kind attached to a node,
// and error, timer, message and compensation events all report an empty
// escalation_code. Without this check the "no code catches anything" rule below
// matched all of them, so an escalation was delivered to whichever boundary
// event happened to come first — routinely an error handler written for a
// completely different situation.
func isEscalationBoundary(be *entities.Node) bool {
	return be.GetStringProperty("event_type") == "escalation" ||
		be.GetStringProperty("escalation_code") != ""
}

// checkBoundaryEscalation offers the escalation to nodeID's boundary events.
// It reports whether one took it, separately from whether that handler failed.
func (e *Engine) checkBoundaryEscalation(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID, escalationCode string) (bool, error) {
	for _, be := range def.GetBoundaryEvents(nodeID) {
		if !isEscalationBoundary(be) {
			continue
		}
		// BPMN 2.0: an escalation boundary event with no escalationRef catches
		// any escalation. That catch-all belongs to escalation events only.
		if code := be.GetStringProperty("escalation_code"); code != escalationCode && code != "" {
			continue
		}
		if err := e.Proceed(ctx, instance, def, be.ID); err != nil {
			return true, fmt.Errorf("escalation boundary event %s on node %s: %w", be.ID, nodeID, err)
		}
		return true, nil
	}
	return false, nil
}

// checkEventSubProcessEscalation offers the escalation to event sub-processes at
// nodeID's level, matching on the start event's escalation code.
func (e *Engine) checkEventSubProcessEscalation(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, nodeID, escalationCode string) (bool, error) {
	siblings := def.Nodes
	if parent := def.FindNode(nodeID); parent != nil {
		siblings = parent.Nodes
	}

	for _, sib := range siblings {
		if !sib.IsEventSubProcess {
			continue
		}
		for _, sn := range sib.Nodes {
			if sn.Type != entities.StartEvent || sn.GetStringProperty("escalation_code") != escalationCode {
				continue
			}
			instance.AddToken(sn)
			if err := e.ExecuteNode(ctx, instance, def, sn.ID); err != nil {
				return true, fmt.Errorf("escalation event sub-process %s start %s: %w", sib.ID, sn.ID, err)
			}
			return true, nil
		}
	}
	return false, nil
}

// TriggerCompensation compensates either a single referenced activity or, when
// activityRef is empty, every completed activity in reverse order.
//
// A compensation that fails is a business rollback that did not happen, so the
// error is surfaced rather than discarded. Remaining activities are still
// attempted first — abandoning the loop on the first failure would leave the
// instance even less consistent — and the failures are then reported together.
func (e *Engine) TriggerCompensation(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, node entities.Node, activityRef string) error {
	if activityRef != "" {
		if refNode := def.FindNode(activityRef); refNode != nil {
			if err := e.compensateActivity(ctx, instance, def, refNode); err != nil {
				return fmt.Errorf("compensate activity %s: %w", activityRef, err)
			}
		}
		return e.Proceed(ctx, instance, def, node.ID)
	}

	// Compensate all in reverse order.
	var errs []error
	for i := len(instance.CompletedNodes) - 1; i >= 0; i-- {
		n := instance.CompletedNodes[i]
		if err := e.compensateActivity(ctx, instance, def, n); err != nil {
			errs = append(errs, fmt.Errorf("compensate activity %s: %w", n.ID, err))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return e.Proceed(ctx, instance, def, node.ID)
}

func (e *Engine) compensateActivity(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, node *entities.Node) error {
	if node == nil {
		return nil
	}
	if instance.IsCompensated(node) {
		return nil
	}
	boundaryEvents := def.GetBoundaryEvents(node.ID)
	for _, be := range boundaryEvents {
		// A boundary event is a compensation event if it has a specific property or type.
		if be.GetStringProperty("event_type") == "compensation" || be.GetStringProperty("compensation") == "true" {
			instance.MarkCompensated(node)
			return e.Proceed(ctx, instance, def, be.ID)
		}
	}
	return nil
}

func (e *Engine) ExecuteScript(ctx context.Context, script string, scriptFormat string, variables map[string]any) (map[string]any, error) {
	if scriptFormat != "javascript" && scriptFormat != "" {
		return nil, fmt.Errorf("unsupported script format: %s", scriptFormat)
	}
	if !features.Enabled(features.ScriptTasks) {
		return nil, fmt.Errorf("%w: %w", apierr.ErrInvalidArgument, logic.ErrScriptTasksOff(""))
	}

	return logic.RunScript(ctx, script, variables)
}

// ListInstancesPaged returns one page of process instances with the total.
//
// projectID of uuid.Nil lists across the active tenant; the repository applies
// tenant scoping either way, so an unscoped read is not reachable from here.
//
// The filter reaches the query rather than the result. Total therefore counts
// the instances that match, which is what makes "3 of 412 that need attention"
// a true sentence — filtering the page afterwards would leave Total describing
// a different population from the rows beside it.
func (e *Engine) ListInstancesPaged(ctx context.Context, projectID uuid.UUID, filter repocontracts.InstanceFilter, page repocontracts.Pagination) (repocontracts.Page[entities.ProcessInstance], error) {
	var result repocontracts.Page[models.ProcessInstanceModel]
	var err error
	if projectID != uuid.Nil {
		result, err = e.repo.Process().ListByProjectPaged(ctx, projectID, filter, page)
	} else {
		result, err = e.repo.Process().ListPaged(ctx, filter, page)
	}
	if err != nil {
		return repocontracts.Page[entities.ProcessInstance]{}, err
	}

	instances := make([]entities.ProcessInstance, len(result.Items))
	for i, m := range result.Items {
		instances[i] = adapters.InstanceEntityAdapter{Model: m}.ToEntity()
	}
	return repocontracts.NewPage(instances, result.Total, page), nil
}

// ListInstancesCounted reads the status counts first, and then the page.
//
// The list asks for both on every request, and both read every instance the
// filter matches: under load they were most of the database's time. When the
// counts are over the same instances as the page, the page's total is one of
// them, or their sum, and is not counted a second time. That holds when the
// counts drop only the page's status, and the page asks for nothing the
// counts cannot see: neither a business key nor "needs attention".
//
// The counts are reused for up to a second (instance_count_cache.go), so they
// and the total read off them can trail the page by that much; the page itself
// is always read fresh.
func (e *Engine) ListInstancesCounted(
	ctx context.Context,
	projectID uuid.UUID,
	filter, countFilter repocontracts.InstanceFilter,
	page repocontracts.Pagination,
) (repocontracts.Page[entities.ProcessInstance], map[models.ProcessStatus]int64, error) {
	counts, err := e.instanceCounts.get(ctx, countKey(ctx, projectID, countFilter),
		func(ctx context.Context) (map[models.ProcessStatus]int64, error) {
			return e.repo.Process().CountByStatuses(ctx, projectID, countFilter)
		})
	if err != nil {
		return repocontracts.Page[entities.ProcessInstance]{}, nil, err
	}
	var result repocontracts.Page[models.ProcessInstanceModel]
	if total, ok := totalFromCounts(filter, countFilter, counts); ok {
		result, err = e.repo.Process().ListPageOfTotal(ctx, projectID, filter, page, total)
	} else if projectID != uuid.Nil {
		result, err = e.repo.Process().ListByProjectPaged(ctx, projectID, filter, page)
	} else {
		result, err = e.repo.Process().ListPaged(ctx, filter, page)
	}
	if err != nil {
		return repocontracts.Page[entities.ProcessInstance]{}, nil, err
	}
	instances := make([]entities.ProcessInstance, len(result.Items))
	for i, m := range result.Items {
		instances[i] = adapters.InstanceEntityAdapter{Model: m}.ToEntity()
	}
	return repocontracts.NewPage(instances, result.Total, page), counts, nil
}

// totalFromCounts is how many instances filter matches, read off the status
// counts of the instances countFilter matches, when they say.
//
// CountByStatuses applies the definition and the status and nothing else, so
// the two filters have to agree on the definition, the counts must not have
// been narrowed to a status, and the page must ask for no business key and not
// for "needs attention".
func totalFromCounts(filter, countFilter repocontracts.InstanceFilter, counts map[models.ProcessStatus]int64) (int64, bool) {
	if filter.NeedsAttention || filter.BusinessKey != "" ||
		countFilter.Status != "" || countFilter.DefinitionID != filter.DefinitionID {
		return 0, false
	}
	if filter.Status != "" {
		return counts[filter.Status], true
	}
	var total int64
	for _, n := range counts {
		total += n
	}
	return total, true
}

// CountInstancesByStatus reports the project's instances per lifecycle state.
func (e *Engine) CountInstancesByStatus(ctx context.Context, projectID uuid.UUID, filter repocontracts.InstanceFilter) (map[models.ProcessStatus]int64, error) {
	return e.repo.Process().CountByStatuses(ctx, projectID, filter)
}

// InstanceAttention reports which instances are waiting on a person.
//
// Two reads, deliberately: one bounded by the page, for the marks beside the
// rows, and one across the project, for the number that answers "is anything
// broken?" without the answer depending on which page is open.
func (e *Engine) InstanceAttention(
	ctx context.Context,
	projectID uuid.UUID,
	filter repocontracts.InstanceFilter,
	onPage []uuid.UUID,
) (entities.InstanceAttention, error) {
	perInstance, err := e.repo.Process().OpenIncidentsByInstance(ctx, onPage)
	if err != nil {
		return entities.InstanceAttention{}, err
	}
	total, err := e.repo.Process().CountInstancesNeedingAttention(ctx, projectID, filter)
	if err != nil {
		return entities.InstanceAttention{}, err
	}
	return entities.InstanceAttention{OpenIncidents: perInstance, Total: total}, nil
}

// checkBusinessKey refuses a business key that is longer than the column or
// holds a control character. An empty key is none.
func checkBusinessKey(key string) error {
	if utf8.RuneCountInString(key) > entities.MaxBusinessKeyLength {
		return apierr.Invalidf("a business key is at most %d characters", entities.MaxBusinessKeyLength)
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return apierr.Invalidf("a business key cannot hold a control character, such as a line break or a tab")
		}
	}
	return nil
}
