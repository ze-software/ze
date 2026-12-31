// Design: docs/architecture/api/commands.md -- request fleet tool id <tool> run command and ordered start checks
// Design: docs/architecture/fleet-config.md -- diagnostic-run task execution and relay class enforcement
// Design: docs/architecture/aaa-tacacs.md -- 200-device TACACS+ argument bound and non-accounted per-device authorization checks
// Related: register.go -- init invokes registerToolCommands

package managed

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	pathFleetToolRun = "request fleet tool id run"
	wireFleetToolRun = "ze-managed:fleet-tool-run"

	leafToolID      = "id"
	leafToolDevices = "devices"

	colTool         = "tool"
	colToolCommand  = "command"
	colToolTargets  = "targets"
	colNoReadFailed = "failed-without-read"

	reasonNoRelayReadClass = "caller lacks relay read class on this device"
	reasonGroupBytes4MiB   = "relay group output reached 4 MiB limit"
)

// DeviceWideTool describes one registered read-only diagnostic tool usable
// across a set of managed devices without entity placeholders.
type DeviceWideTool struct {
	ID          string
	Label       string
	Command     string
	Declaration string
}

type fleetToolRunDoc struct {
	plugin.DataMarker
	ID                string   `json:"id"`
	Tool              string   `json:"tool"`
	Command           string   `json:"command"`
	State             string   `json:"state"`
	Targets           int      `json:"targets"`
	Devices           []string `json:"devices"`
	FailedWithoutRead []string `json:"failed-without-read,omitempty"`
}

func registerToolCommands() {
	lookupDiagnosticToolCommandFn = lookupDeviceWideToolCommand
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:          wireFleetToolRun,
			Handler:             handleFleetToolRun,
			ObserveRefusal:      observeToolRunRefusal,
			CompleteWithContext: completeFleetToolRun,
			CompleteOnRequest:   true,
			CompletePathValues:  []string{leafToolID},
		},
	)
	command.RegisterShape([]string{pathFleetToolRun}, command.ShapeDoc)
	command.RegisterAddressFields([]string{pathFleetToolRun})
	command.RegisterColumns([]string{pathFleetToolRun},
		command.ColumnOrder{colAlarmID, colTool, colToolCommand, pipeOpTaskState, colToolTargets, colFleetDevices, colNoReadFailed},
	)
}

// DeviceWideTools discovers all usable fleet diagnostic tools from the built
// configuration schema: ze:related declarations of class inspect or diagnose
// whose command takes no ${...} placeholder. Any identifier declared more than
// once with different commands is excluded and returned in conflicts.
func DeviceWideTools() (tools []DeviceWideTool, conflicts []string, err error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, nil, err
	}
	tools, conflicts = collectDeviceWideToolsWithConflicts(schema)
	return tools, conflicts, nil
}

type schemaChildLister interface {
	Children() []string
	Get(string) config.Node
}

func collectDeviceWideToolsWithConflicts(root schemaChildLister) ([]DeviceWideTool, []string) {
	if root == nil {
		return nil, nil
	}
	byID := make(map[string]DeviceWideTool)
	conflicted := make(map[string]struct{})
	visitChildListerTools(root, "", byID, conflicted)

	conflicts := make([]string, 0, len(conflicted))
	for id := range conflicted {
		delete(byID, id)
		conflicts = append(conflicts, id)
	}
	slices.Sort(conflicts)

	tools := make([]DeviceWideTool, 0, len(byID))
	for _, tool := range byID {
		tools = append(tools, tool)
	}
	slices.SortFunc(tools, func(a, b DeviceWideTool) int {
		return strings.Compare(a.ID, b.ID)
	})
	return tools, conflicts
}

func visitChildListerTools(
	lister schemaChildLister,
	path string,
	byID map[string]DeviceWideTool,
	conflicted map[string]struct{},
) {
	if lister == nil {
		return
	}
	names := slices.Clone(lister.Children())
	slices.Sort(names)
	for _, name := range names {
		child := lister.Get(name)
		if child == nil {
			continue
		}
		visitSchemaNodeTools(child, joinSchemaPath(path, name), byID, conflicted)
	}
}

func visitSchemaNodeTools(
	node config.Node,
	path string,
	byID map[string]DeviceWideTool,
	conflicted map[string]struct{},
) {
	switch typed := node.(type) {
	case *config.ContainerNode:
		recordQualifyingRelatedTools(typed.Related, path, byID, conflicted)
		visitChildListerTools(typed, path, byID, conflicted)
	case *config.ListNode:
		recordQualifyingRelatedTools(typed.Related, path, byID, conflicted)
		visitChildListerTools(typed, path, byID, conflicted)
	case *config.LeafNode:
		recordQualifyingRelatedTools(typed.Related, path, byID, conflicted)
	}
}

func joinSchemaPath(prefix, segment string) string {
	if prefix == "" {
		return segment
	}
	return prefix + " " + segment
}

func recordQualifyingRelatedTools(
	related []*config.RelatedTool,
	declaration string,
	byID map[string]DeviceWideTool,
	conflicted map[string]struct{},
) {
	for _, rt := range related {
		if rt == nil {
			continue
		}
		if rt.Class != config.RelatedClassInspect && rt.Class != config.RelatedClassDiagnose {
			continue
		}
		if strings.Contains(rt.Command, "${") {
			continue
		}
		if _, isConflict := conflicted[rt.ID]; isConflict {
			continue
		}
		if existing, exists := byID[rt.ID]; exists {
			if existing.Command != rt.Command {
				conflicted[rt.ID] = struct{}{}
			}
			continue
		}
		byID[rt.ID] = DeviceWideTool{
			ID:          rt.ID,
			Label:       rt.Label,
			Command:     rt.Command,
			Declaration: declaration,
		}
	}
}

func lookupDeviceWideToolCommand(toolID string) (string, bool) {
	tools, _, err := DeviceWideTools()
	if err != nil {
		return "", false
	}
	for i := range tools {
		if tools[i].ID == toolID {
			return tools[i].Command, true
		}
	}
	return "", false
}

func findDeviceWideTool(toolID string) (DeviceWideTool, []DeviceWideTool, *opererr.Error) {
	tools, _, err := DeviceWideTools()
	if err != nil {
		return DeviceWideTool{}, nil, opererr.Wrap(err,
			pathFleetToolRun+": cannot read registered diagnostic tools",
			"the hub configuration schema did not load",
			pathFleetToolRun)
	}
	if len(tools) == 0 {
		return DeviceWideTool{}, nil, opererr.New(
			"no diagnostic tool exists on this hub",
			"no registered tool declares inspect or diagnose without placeholders",
			"show fleet devices")
	}
	for i := range tools {
		if tools[i].ID == toolID {
			return tools[i], tools, nil
		}
	}
	names := make([]string, len(tools))
	for i := range tools {
		names[i] = tools[i].ID
	}
	return DeviceWideTool{}, tools, opererr.New(
		"diagnostic tool "+configtext.QuoteCommandWord(toolID)+" does not exist",
		"registered diagnostic tools: "+strings.Join(names, ", "),
		"request fleet tool id "+names[0]+" run <device>")
}

func completeFleetToolRun(cmdCtx *plugindispatch.CommandContext, req plugindispatch.ArgCompletionRequest) ([]plugindispatch.Completion, error) {
	if req.Leaf == leafToolID {
		tools, _, err := DeviceWideTools()
		if err != nil {
			return nil, err
		}
		items := make([]plugindispatch.Completion, 0, len(tools))
		for i := range tools {
			items = append(items, plugindispatch.Completion{
				Value:     tools[i].ID,
				ShortHelp: tools[i].Label + " (" + tools[i].Command + ")",
			})
		}
		return items, nil
	}
	scope := managedhub.ResolveFleetDeviceScope(cmdCtx)
	return sanitizeRelayValueCompletions(managedhub.ManagedCompleteRelayDevices(scope, managedhub.FleetRelayClassRead))
}

func parseToolRunDevices(validated command.ValidatedArgs) []string {
	var raw []string
	if val, ok := validated.Keyed(leafToolDevices); ok {
		raw = append(raw, strings.Fields(val)...)
	}
	for _, token := range validated.PositionalTokens() {
		raw = append(raw, strings.Fields(token)...)
	}

	seen := make(map[string]struct{}, len(raw))
	devices := make([]string, 0, len(raw))
	for _, token := range raw {
		if token == "" {
			continue
		}
		if _, dup := seen[token]; dup {
			continue
		}
		seen[token] = struct{}{}
		devices = append(devices, token)
	}
	return devices
}

func handleFleetToolRun(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	toolID, hasID := validated.Value(leafToolID)
	if !hasID {
		toolID = ""
	}
	if toolID == "" {
		return plugin.OperatorErrorResponse(opererr.New(
			pathFleetToolRun+": no tool identifier was named",
			"name a registered diagnostic tool identifier before run",
			"request fleet tool id system-version run edge-01",
		)), nil
	}

	// Check 1: Tool exists and qualifies.
	tool, _, toolRefusal := findDeviceWideTool(toolID)
	if toolRefusal != nil {
		recordToolWholeStartRefusal(cmdCtx, pathFleetToolRun, toolID, "unknown-tool", toolRefusal.Problem())
		return plugin.OperatorErrorResponse(toolRefusal), nil
	}

	// Check 2: 1 to 200 devices after deduplication.
	devices := parseToolRunDevices(validated)
	if countRefusal := validateToolDeviceCount(cmdCtx, tool, len(devices)); countRefusal != nil {
		return countRefusal, nil
	}

	// Obtain serving task store before querying declared devices so a non-serving
	// daemon reports the standard fleet-tasks unavailability refusal.
	store, _, err := managedhub.ManagedTasks()
	if err != nil {
		return taskQueryRefusal(pathFleetToolRun, err), nil
	}

	// Check 3: Every device is declared and visible to caller; identical refusal for unknown or hidden.
	scope := managedhub.ResolveFleetDeviceScope(cmdCtx)
	for _, dev := range devices {
		if !scope.AllowsDevice(dev) {
			return refusedUnknownOrHiddenToolDevice(cmdCtx, tool.ID, dev), nil
		}
		_, devErr := managedhub.ManagedDeviceByName(dev)
		if errors.Is(devErr, managedhub.ErrManagedNotServing) {
			return taskQueryRefusal(pathFleetToolRun, devErr), nil
		}
		// refuse-by-default: guards plugindispatch.Dispatcher -- unknown and hidden devices return identical structured operator refusal
		if devErr != nil {
			return refusedUnknownOrHiddenToolDevice(cmdCtx, tool.ID, dev), nil //nolint:nilerr // unknown and hidden devices return identical structured operator refusal
		}
	}

	// Check 4: Relay read class per device.
	runnable := make([]string, 0, len(devices))
	deniedRead := make([]string, 0)
	for _, dev := range devices {
		if scope.AllowsRelayClass(dev, managedhub.FleetRelayClassRead) {
			runnable = append(runnable, dev)
			continue
		}
		deniedRead = append(deniedRead, dev)
	}
	if len(runnable) == 0 {
		recordToolWholeStartRefusal(cmdCtx, pathFleetToolRun, tool.ID, "relay-read-denied", "caller lacks relay read class on all targets")
		return plugin.OperatorErrorResponse(opererr.New(
			"diagnostic tool run refused: caller lacks relay read class on the target devices",
			reasonNoRelayReadClass,
			"request fleet command device "+configtext.QuoteCommandWord(devices[0])+" run "+configtext.QuoteCommandWord(tool.Command),
		)), nil
	}

	// Check 5: Per-device IsAuthorized (writes no accounting record; checks ctx between each call).
	ctx := retryRequestContext(cmdCtx)
	for _, dev := range runnable {
		if ctxErr := ctx.Err(); ctxErr != nil {
			recordToolWholeStartRefusal(cmdCtx, pathFleetToolRun, tool.ID, "request-ended", ctxErr.Error())
			return plugin.OperatorErrorResponse(opererr.Wrap(ctxErr,
				"diagnostic tool start ended before all devices could be authorized",
				"the request deadline elapsed or the caller disconnected before authorization finished",
				pathFleetToolRun,
			)), nil
		}
		relayLine := "request fleet command device " + configtext.QuoteCommandWord(dev) + " run " + configtext.QuoteCommandWord(tool.Command)
		if !authorizeLineForRetry(cmdCtx, relayLine) {
			recordToolWholeStartRefusal(cmdCtx, pathFleetToolRun, tool.ID, "authz-denied", "request authorizer refused "+dev)
			return plugin.OperatorErrorResponse(opererr.New(
				"diagnostic tool run refused for device "+configtext.QuoteCommandWord(dev),
				"the request authorizer denied running "+tool.Command+" on "+dev,
				relayLine,
			)), nil
		}
	}

	// Check 6: Store the task under active task bounds.
	actor, surface := taskActionAuditContext(cmdCtx)
	targets := make([]managedhub.FleetTaskTargetInput, 0, len(devices))
	for _, dev := range devices {
		if scope.AllowsRelayClass(dev, managedhub.FleetRelayClassRead) {
			targets = append(targets, managedhub.FleetTaskTargetInput{
				Device: dev,
				State:  managedhub.TaskTargetRunning,
			})
			continue
		}
		targets = append(targets, managedhub.FleetTaskTargetInput{
			Device: dev,
			State:  managedhub.TaskTargetFailed,
			Reason: reasonNoRelayReadClass,
		})
	}
	task, startErr := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindDiagnosticRun,
		Actor:   actor,
		Summary: "Run " + tool.Label + " (" + tool.Command + ")",
		ToolID:  tool.ID,
		Targets: targets,
	})
	if startErr != nil {
		recordToolWholeStartRefusal(cmdCtx, pathFleetToolRun, tool.ID, "task-bounds", startErr.Error())
		if opErr, ok := errors.AsType[*opererr.Error](startErr); ok {
			return plugin.OperatorErrorResponse(opErr), nil
		}
		return taskQueryRefusal(pathFleetToolRun, startErr), nil
	}

	for _, dev := range deniedRead {
		recordToolDeviceRefusal(cmdCtx, pathFleetToolRun, tool.ID, dev, "relay-read-denied")
	}
	_ = store.Flush(ctx)

	startRelayTaskExecution(store, task.ID, pathFleetToolRun, tool.ID, tool.Command, scope, actor, surface, runnable)

	return plugin.NewResponse(plugin.StatusDone, fleetToolRunDoc{
		ID:                task.ID,
		Tool:              tool.ID,
		Command:           tool.Command,
		State:             string(task.State),
		Targets:           len(devices),
		Devices:           devices,
		FailedWithoutRead: deniedRead,
	}), nil
}

func refusedUnknownOrHiddenToolDevice(cmdCtx *plugindispatch.CommandContext, toolID, device string) *plugin.Response {
	recordToolWholeStartRefusal(cmdCtx, pathFleetToolRun, toolID, "unknown-device", "managed device "+device+" is not known on this hub")
	return plugin.OperatorErrorResponse(opererr.New(
		"managed device "+configtext.QuoteCommandWord(device)+" is not known on this hub",
		"name only declared managed devices that this account may view",
		"show fleet devices",
	))
}

func validateToolDeviceCount(cmdCtx *plugindispatch.CommandContext, tool DeviceWideTool, count int) *plugin.Response {
	if count > 0 {
		if count <= managedhub.FleetTaskToolDevicesMax {
			return nil
		}
	}
	countStr := strconv.Itoa(count)
	var fix textbuf.Buffer
	fix.Str("narrow the selection to at most ").Int(managedhub.FleetTaskToolDevicesMax).
		Str(" devices, or run: request fleet command label <label> run ").Str(configtext.QuoteCommandWord(tool.Command))
	recordToolWholeStartRefusal(cmdCtx, pathFleetToolRun, tool.ID, "device-count", "device count "+countStr+" outside 1..200")
	return plugin.OperatorErrorResponse(opererr.New(
		"diagnostic tool start names "+countStr+" devices (allowed: 1 to "+strconv.Itoa(managedhub.FleetTaskToolDevicesMax)+")",
		"one diagnostic task accepts 1 to "+strconv.Itoa(managedhub.FleetTaskToolDevicesMax)+" unique devices so authorization and relay bounds fit in one request",
		fix.String(),
	))
}

func observeToolRunRefusal(refused plugindispatch.RefusedCommand) {
	managedhub.ManagedObserveRelayRefusal(managedhub.RelayRefusalReport{
		Path:      refused.Path,
		Tool:      refused.Values[leafToolID],
		Username:  refused.Username,
		Surface:   refused.Surface,
		OpID:      refused.OpID,
		Kind:      refused.Kind.String(),
		RefusedAt: refused.RefusedAt,
	})
}

func recordToolWholeStartRefusal(cmdCtx *plugindispatch.CommandContext, cmdPath, toolID, kind, _ string) {
	actor, surface := taskActionAuditContext(cmdCtx)
	managedhub.ManagedObserveRelayRefusal(managedhub.RelayRefusalReport{
		Path:      cmdPath,
		Tool:      toolID,
		Username:  actor,
		Surface:   surface,
		Kind:      kind,
		RefusedAt: time.Now().UTC(),
	})
}

func recordToolDeviceRefusal(cmdCtx *plugindispatch.CommandContext, cmdPath, toolID, device, kind string) {
	actor, surface := taskActionAuditContext(cmdCtx)
	managedhub.ManagedObserveRelayRefusal(managedhub.RelayRefusalReport{
		Path:      cmdPath,
		Device:    device,
		Tool:      toolID,
		Username:  actor,
		Surface:   surface,
		Kind:      kind,
		RefusedAt: time.Now().UTC(),
	})
}

type relayTaskRegistry struct {
	mu    sync.Mutex
	tasks map[string]*relayTaskExecution
}

var activeRelayTasks = &relayTaskRegistry{
	tasks: make(map[string]*relayTaskExecution),
}

func (r *relayTaskRegistry) add(exec *relayTaskExecution) {
	r.mu.Lock()
	r.tasks[exec.taskID] = exec
	r.mu.Unlock()
}

func (r *relayTaskRegistry) remove(taskID string, exec *relayTaskExecution) {
	r.mu.Lock()
	if r.tasks[taskID] == exec {
		delete(r.tasks, taskID)
	}
	r.mu.Unlock()
}

func (r *relayTaskRegistry) cancel(taskID string) {
	r.mu.Lock()
	exec := r.tasks[taskID]
	r.mu.Unlock()
	if exec != nil {
		exec.requestCancel()
	}
}

func (r *relayTaskRegistry) wait(taskID string) {
	r.mu.Lock()
	exec := r.tasks[taskID]
	r.mu.Unlock()
	if exec != nil {
		<-exec.done
	}
}

func cancelActiveRelayTask(taskID string) {
	activeRelayTasks.cancel(taskID)
}

func waitActiveRelayTask(taskID string) {
	activeRelayTasks.wait(taskID)
}

type relayTaskExecution struct {
	store        *managedhub.ManagedTaskStore
	taskID       string
	cmdPath      string
	toolID       string
	innerCommand string
	scope        managedhub.FleetDeviceScope
	actor        string
	surface      string
	devices      []string
	ctx          context.Context
	cancel       context.CancelFunc
	done         chan struct{}

	canceled atomic.Bool

	budgetMu        sync.Mutex
	usedBytes       int64
	budgetExhausted bool
}

func startRelayTaskExecution(
	store *managedhub.ManagedTaskStore,
	taskID, cmdPath, toolID, innerCommand string,
	scope managedhub.FleetDeviceScope,
	actor, surface string,
	devices []string,
) {
	if store == nil {
		return
	}
	if taskID == "" {
		return
	}
	if len(devices) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), fleet.RelayDurationMax)
	exec := &relayTaskExecution{
		store:        store,
		taskID:       taskID,
		cmdPath:      cmdPath,
		toolID:       toolID,
		innerCommand: innerCommand,
		scope:        scope,
		actor:        actor,
		surface:      surface,
		devices:      slices.Clone(devices),
		ctx:          ctx,
		cancel:       cancel,
		done:         make(chan struct{}),
	}
	activeRelayTasks.add(exec)
	go exec.runCoordinator()
}

func (r *relayTaskExecution) requestCancel() {
	r.canceled.Store(true)
	r.cancel()
}

func (r *relayTaskExecution) runCoordinator() {
	defer func() {
		r.cancel()
		activeRelayTasks.remove(r.taskID, r)
		close(r.done)
	}()

	work := make(chan string, len(r.devices))
	for _, dev := range r.devices {
		work <- dev
	}
	close(work)

	workerCount := min(len(r.devices), relayGroupMaxConcurrent)
	var wg sync.WaitGroup
	for range workerCount {
		wg.Add(1)
		go r.runWorker(work, &wg)
	}
	wg.Wait()
	_ = r.store.Flush(context.Background())
}

func (r *relayTaskExecution) runWorker(work <-chan string, wg *sync.WaitGroup) {
	defer wg.Done()
	for dev := range work {
		if r.canceled.Load() {
			r.markInterrupted(dev)
			continue
		}
		if r.ctx.Err() != nil {
			r.markInterrupted(dev)
			continue
		}
		if r.isBudgetExhausted() {
			_ = r.store.UpdateTarget(r.taskID, dev, managedhub.FleetTaskTargetUpdate{
				State:  managedhub.TaskTargetFailed,
				Reason: reasonGroupBytes4MiB,
			})
			continue
		}
		req := &managedhub.RelayExecuteRequest{
			Scope:       r.scope,
			Actor:       r.actor,
			Surface:     r.surface,
			CommandPath: r.cmdPath,
			Device:      dev,
			Tool:        r.toolID,
			Class:       managedhub.FleetRelayClassRead,
			Command:     r.innerCommand,
		}
		resp, err := managedhub.ManagedRelayExecute(r.ctx, req)
		r.recordDeviceOutcome(dev, resp, err)
	}
}

func (r *relayTaskExecution) isBudgetExhausted() bool {
	r.budgetMu.Lock()
	exhausted := r.budgetExhausted
	r.budgetMu.Unlock()
	return exhausted
}

func (r *relayTaskExecution) markInterrupted(dev string) {
	if r.canceled.Load() {
		// store.CancelTaskForDevices already marked Pending/Running targets Canceled.
		return
	}
	reason := "diagnostic tool execution ended before running"
	if errors.Is(r.ctx.Err(), context.DeadlineExceeded) {
		reason = "diagnostic tool execution timed out after 5m"
	}
	_ = r.store.UpdateTarget(r.taskID, dev, managedhub.FleetTaskTargetUpdate{
		State:  managedhub.TaskTargetFailed,
		Reason: reason,
	})
}

func (r *relayTaskExecution) recordDeviceOutcome(dev string, resp *plugin.Response, err error) {
	if r.canceled.Load() {
		return
	}
	if err != nil && errors.Is(r.ctx.Err(), context.DeadlineExceeded) {
		_ = r.store.UpdateTarget(r.taskID, dev, managedhub.FleetTaskTargetUpdate{
			State:  managedhub.TaskTargetFailed,
			Reason: "diagnostic tool execution timed out after 5m",
		})
		return
	}
	row := groupDeviceResultFromResponse(dev, resp, err)
	answer := ""
	if len(row.Data) > 0 {
		answer = string(row.Data)
	}

	partial, exhaustedBefore, exhaustedNow := r.reserveBudget(int64(len(answer)), answer)
	if exhaustedBefore {
		_ = r.store.UpdateTarget(r.taskID, dev, managedhub.FleetTaskTargetUpdate{
			State:  managedhub.TaskTargetFailed,
			Reason: reasonGroupBytes4MiB,
		})
		return
	}
	if exhaustedNow {
		_ = r.store.UpdateTarget(r.taskID, dev, managedhub.FleetTaskTargetUpdate{
			State:     managedhub.TaskTargetFailed,
			Reason:    reasonGroupBytes4MiB,
			HasAnswer: partial != "",
			Answer:    partial,
		})
		return
	}

	st := managedhub.TaskTargetFailed
	if row.Status == plugin.StatusDone || row.Status == "ok" {
		st = managedhub.TaskTargetSucceeded
	}
	reason := row.Error
	if st == managedhub.TaskTargetFailed && reason == "" {
		reason = "device returned status " + row.Status
	}
	_ = r.store.UpdateTarget(r.taskID, dev, managedhub.FleetTaskTargetUpdate{
		State:     st,
		Reason:    reason,
		HasAnswer: answer != "",
		Answer:    answer,
	})
}

func (r *relayTaskExecution) reserveBudget(answerBytes int64, answer string) (partial string, alreadyExhausted, hitNow bool) {
	r.budgetMu.Lock()
	defer r.budgetMu.Unlock()

	if r.budgetExhausted {
		return "", true, false
	}
	if r.usedBytes+answerBytes <= fleet.RelayOutputBytesMax {
		r.usedBytes += answerBytes
		return answer, false, false
	}
	remaining := int(fleet.RelayOutputBytesMax - r.usedBytes)
	r.usedBytes = fleet.RelayOutputBytesMax
	r.budgetExhausted = true
	if remaining <= 0 {
		return "", false, true
	}
	if answer == "" {
		return "", false, true
	}
	if remaining < len(answer) {
		cut := remaining
		for cut > 0 && !utf8.RuneStart(answer[cut]) {
			cut--
		}
		partial = answer[:cut]
	} else {
		partial = answer
	}
	return partial, false, true
}
