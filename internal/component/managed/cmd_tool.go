// Design: docs/architecture/api/commands.md -- request fleet tool id <tool> run command and ordered start checks
// Design: docs/architecture/fleet-config.md -- diagnostic-run task execution and relay class enforcement
// Design: docs/architecture/aaa-tacacs.md -- 200-device TACACS+ argument bound and non-accounted per-device authorization checks
// Related: register.go -- init invokes registerToolCommands
// Related: cmd_relay.go -- ExecuteRelayGroupRead runs a label command through relayTaskExecution

package managed

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	reasonRelayTimedOut    = "the command reached its time limit before the device gave its whole answer"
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

func (r *relayTaskRegistry) cancel(taskID string, devices []string) {
	r.mu.Lock()
	exec := r.tasks[taskID]
	r.mu.Unlock()
	if exec != nil {
		exec.cancelDevices(devices)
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

// cancelActiveRelayTask stops the work of taskID on devices. The caller MUST
// have canceled those targets in the task store first (see register).
func cancelActiveRelayTask(taskID string, devices []string) {
	activeRelayTasks.cancel(taskID, devices)
}

func waitActiveRelayTask(taskID string) {
	activeRelayTasks.wait(taskID)
}

// relayTaskExecution runs one read command on the devices of one fleet task and
// records each outcome in its target. Every relay task goes through it: a tool
// run and a retry run it in the background, and a label command runs it in the
// request and answers with the rows of group. register MUST be called before
// runCoordinator.
type relayTaskExecution struct {
	srv          *managedhub.ManagedServer // nil means the serving hub
	store        *managedhub.ManagedTaskStore
	taskID       string
	cmdPath      string
	toolID       string
	label        string
	innerCommand string
	scope        managedhub.FleetDeviceScope
	actor        string
	surface      string
	devices      []string
	group        *relayGroupAnswers // nil when no caller waits for the rows
	ctx          context.Context
	cancel       context.CancelFunc
	done         chan struct{}

	deviceMu sync.Mutex
	canceled map[string]struct{}           // devices an operator canceled
	inFlight map[string]context.CancelFunc // devices a worker is asking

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
	}
	exec.register(context.Background())
	go exec.runCoordinator()
}

// register makes the execution reachable for a cancel, under the time limit of
// one relayed command. The task is visible before its execution is registered,
// so register then reads the task back for the targets canceled in between. A
// cancel writes the store before it looks for the execution, so each cancel is
// seen here or reaches cancelDevices.
func (r *relayTaskExecution) register(parent context.Context) {
	r.ctx, r.cancel = context.WithTimeout(parent, fleet.RelayDurationMax)
	r.done = make(chan struct{})
	r.canceled = make(map[string]struct{})
	r.inFlight = make(map[string]context.CancelFunc, relayGroupMaxConcurrent)
	activeRelayTasks.add(r)

	task, err := r.store.GetTask(r.taskID)
	// refuse-by-default: guards runCoordinator -- the store drops only ended tasks, so a missing one leaves no device to ask
	if err != nil {
		r.cancelDevices(r.devices)
		return
	}
	var canceled []string
	for _, target := range task.Targets {
		if target.State == managedhub.TaskTargetCanceled {
			canceled = append(canceled, target.Device)
		}
	}
	r.cancelDevices(canceled)
}

// cancelDevices ends the work on devices: one that waits is never asked, and one
// in flight ends now. The work on every other device goes on.
func (r *relayTaskExecution) cancelDevices(devices []string) {
	r.deviceMu.Lock()
	defer r.deviceMu.Unlock()
	for _, device := range devices {
		r.canceled[device] = struct{}{}
		if stop := r.inFlight[device]; stop != nil {
			stop()
		}
	}
}

// beginDevice answers the context of the work on device, or false when an
// operator canceled it. The check and the registration are one step, so a cancel
// either stops the start or ends the context. The caller MUST call endDevice
// after a true answer.
func (r *relayTaskExecution) beginDevice(device string) (context.Context, bool) {
	r.deviceMu.Lock()
	defer r.deviceMu.Unlock()
	if _, canceled := r.canceled[device]; canceled {
		return nil, false
	}
	ctx, stop := context.WithCancel(r.ctx)
	r.inFlight[device] = stop
	return ctx, true
}

func (r *relayTaskExecution) endDevice(device string) {
	r.deviceMu.Lock()
	defer r.deviceMu.Unlock()
	if stop := r.inFlight[device]; stop != nil {
		stop()
	}
	delete(r.inFlight, device)
}

func (r *relayTaskExecution) isCanceled(device string) bool {
	r.deviceMu.Lock()
	defer r.deviceMu.Unlock()
	_, canceled := r.canceled[device]
	return canceled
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
		r.runDevice(dev)
	}
}

func (r *relayTaskExecution) runDevice(dev string) {
	ctx, started := r.beginDevice(dev)
	if !started {
		r.answerCanceled(dev)
		return
	}
	defer r.endDevice(dev)
	if r.ctx.Err() != nil {
		r.recordNotReached(dev)
		return
	}
	if r.isOutputFull(dev) {
		r.updateTarget(dev, managedhub.TaskTargetFailed, reasonGroupBytes4MiB, "")
		return
	}
	resp, err := r.askDevice(ctx, dev)
	r.recordDeviceOutcome(dev, resp, err)
}

func (r *relayTaskExecution) askDevice(ctx context.Context, dev string) (*plugin.Response, error) {
	req := &managedhub.RelayExecuteRequest{
		Scope:       r.scope,
		Actor:       r.actor,
		Surface:     r.surface,
		CommandPath: r.cmdPath,
		Device:      dev,
		Label:       r.label,
		Tool:        r.toolID,
		Class:       managedhub.FleetRelayClassRead,
		Command:     r.innerCommand,
	}
	if r.srv != nil {
		return r.srv.RelayExecute(ctx, req)
	}
	return managedhub.ManagedRelayExecute(ctx, req)
}

// isOutputFull reports whether an answer of dev could not be kept any more, so
// the device is not asked.
func (r *relayTaskExecution) isOutputFull(dev string) bool {
	if r.group != nil {
		return r.group.isCut(dev)
	}
	return r.isBudgetExhausted()
}

func (r *relayTaskExecution) isBudgetExhausted() bool {
	r.budgetMu.Lock()
	exhausted := r.budgetExhausted
	r.budgetMu.Unlock()
	return exhausted
}

// answerCanceled gives the waiting caller the row of a canceled device. The
// target needs no update: CancelTaskForDevices already ended it.
func (r *relayTaskExecution) answerCanceled(dev string) {
	r.keepRow(groupDeviceFailure(dev, "an operator canceled this device in fleet task "+r.taskID))
}

func (r *relayTaskExecution) recordNotReached(dev string) {
	reason := "command canceled before reaching device " + configtext.QuoteCommandWord(dev)
	if errors.Is(r.ctx.Err(), context.DeadlineExceeded) {
		reason = "command timed out before reaching device " + configtext.QuoteCommandWord(dev)
	}
	r.keepRow(groupDeviceFailure(dev, reason))
	r.updateTarget(dev, managedhub.TaskTargetFailed, reason, "")
}

func (r *relayTaskExecution) keepRow(row RelayGroupDeviceResult) {
	if r.group != nil {
		r.group.keep(&row)
	}
}

func (r *relayTaskExecution) recordDeviceOutcome(dev string, resp *plugin.Response, err error) {
	if r.isCanceled(dev) {
		r.answerCanceled(dev)
		return
	}
	row := groupDeviceResultFromResponse(dev, resp, err)
	succeeded := relayRowSucceeded(row.Status)
	if !succeeded {
		if errors.Is(r.ctx.Err(), context.DeadlineExceeded) {
			row.Error = reasonRelayTimedOut
		}
	}
	r.keepRow(row)

	answer := string(row.Data)
	if r.group == nil {
		partial, exhaustedBefore, exhaustedNow := r.reserveBudget(int64(len(answer)), answer)
		if exhaustedBefore {
			r.updateTarget(dev, managedhub.TaskTargetFailed, reasonGroupBytes4MiB, "")
			return
		}
		if exhaustedNow {
			r.updateTarget(dev, managedhub.TaskTargetFailed, reasonGroupBytes4MiB, partial)
			return
		}
	}

	if succeeded {
		r.updateTarget(dev, managedhub.TaskTargetSucceeded, row.Error, answer)
		return
	}
	reason := row.Error
	if reason == "" {
		reason = "device returned status " + row.Status
	}
	r.updateTarget(dev, managedhub.TaskTargetFailed, reason, answer)
}

// updateTarget records one outcome. The store queues updates until its next
// write, so the texts are cut first to what it keeps: a queue of whole answers
// would grow with the number of devices.
func (r *relayTaskExecution) updateTarget(dev string, state managedhub.FleetTaskTargetState, reason, answer string) {
	// The store adds its truncation mark only to an answer above its limit, so
	// the cut leaves the answer just above it.
	answer = cutRelayText(answer, managedhub.FleetTaskAnswerBytesMax+utf8.UTFMax)
	_ = r.store.UpdateTarget(r.taskID, dev, managedhub.FleetTaskTargetUpdate{
		State:     state,
		Reason:    cutRelayText(reason, managedhub.FleetTaskReasonJSONMax),
		HasAnswer: answer != "",
		Answer:    answer,
	})
}

// cutRelayText bounds s and copies what it keeps, so the whole text is freed.
func cutRelayText(s string, maxBytes int) string {
	cut, truncated := boundJSONText(s, maxBytes)
	if truncated {
		return strings.Clone(cut)
	}
	return s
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
