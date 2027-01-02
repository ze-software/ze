// Design: docs/architecture/api/commands.md -- request fleet task cancel & retry commands
// Design: docs/architecture/fleet-config.md -- task cancel/retry rights, preconditions, and audit links
// Related: cmd_tasks.go -- registerTaskCommands calls registerTaskActionCommands

package managed

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	pathFleetTaskCancel = "request fleet task id cancel"
	pathFleetTaskRetry  = "request fleet task id retry"

	wireFleetTaskCancel = "ze-managed:fleet-task-cancel"
	wireFleetTaskRetry  = "ze-managed:fleet-task-retry"
)

var lookupDiagnosticToolCommandFn func(toolID string) (string, bool)

type fleetTaskCancelDoc struct {
	plugin.DataMarker
	ID       string   `json:"id"`
	State    string   `json:"state"`
	Canceled int      `json:"canceled"`
	Devices  []string `json:"devices"`
}

type fleetTaskRetryDoc struct {
	plugin.DataMarker
	ID        string                             `json:"id"`
	RetryOf   string                             `json:"retry-of"`
	State     string                             `json:"state"`
	Retried   int                                `json:"retried"`
	Devices   []string                           `json:"devices"`
	LeftOut   []managedhub.FleetTaskRetryLeftOut `json:"left-out,omitempty"`
	CoveredBy []string                           `json:"covered-by,omitempty"`
}

const (
	colFleetDevices          = "devices"
	colTaskRetryOf           = "retry-of"
	divergenceModeNotifyOnly = "notify-only"
)

type retryDevicePlan struct {
	divergenceMode string // "revert", "adopt", or "notify-only"
}

func registerTaskActionCommands() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: wireFleetTaskCancel, Handler: handleFleetTaskCancel},
		plugindispatch.RPCRegistration{
			WireMethod:     wireFleetTaskRetry,
			Handler:        handleFleetTaskRetry,
			ObserveRefusal: observeTaskRetryRefusal,
		},
	)
	command.RegisterShape([]string{pathFleetTaskCancel, pathFleetTaskRetry}, command.ShapeDoc)
	command.RegisterAddressFields([]string{pathFleetTaskCancel, pathFleetTaskRetry})
	command.RegisterColumns([]string{pathFleetTaskCancel},
		command.ColumnOrder{colAlarmID, pipeOpTaskState, "canceled", colFleetDevices},
	)
	command.RegisterColumns([]string{pathFleetTaskRetry},
		command.ColumnOrder{colAlarmID, colTaskRetryOf, pipeOpTaskState, "retried", colFleetDevices, "left-out", "covered-by"},
	)
}

// startRelayedLabelTask runs innerLine on the devices of label as one
// relayed-command task and answers their rows when the last device ended.
func startRelayedLabelTask(cmdCtx *plugindispatch.CommandContext, label, innerLine string) (*plugin.Response, error) {
	actor, surface, ctx := relayCallerContext(cmdCtx)
	result, refusal := ExecuteRelayGroupRead(
		ctx, nil, managedhub.ResolveFleetDeviceScope(cmdCtx), actor, surface, label, innerLine)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	return plugin.NewResponse(plugin.StatusDone, result), nil
}

// relayGroupTaskSpec describes the task of one group command. The command line
// goes into LabelLine alone: the summary is copied into notices whose readers
// may not hold the relay read right.
func relayGroupTaskSpec(actor, label, innerLine string, devices []string) managedhub.FleetTaskStartSpec {
	shownLine := config.DisplayCommand(innerLine)
	clippedLine, truncated := boundJSONText(shownLine, managedhub.FleetTaskLabelLineJSONMax)
	targets := make([]managedhub.FleetTaskTargetInput, 0, len(devices))
	for _, device := range devices {
		targets = append(targets, managedhub.FleetTaskTargetInput{
			Device: device,
			State:  managedhub.TaskTargetRunning,
		})
	}
	return managedhub.FleetTaskStartSpec{
		Kind:           managedhub.TaskKindRelayedCommand,
		Actor:          actor,
		Summary:        "Run a read command on " + label,
		LabelLine:      clippedLine,
		LabelMasked:    shownLine != innerLine,
		LabelTruncated: truncated,
		Targets:        targets,
	}
}

func boundJSONText(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && (s[cut]&0xc0) == 0x80 {
		cut--
	}
	return s[:cut], true
}

func handleFleetTaskCancel(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	taskID, hasID := validated.Value(pipeOpTaskID)
	if !hasID {
		return plugin.OperatorErrorResponse(opererr.New(
			pathFleetTaskCancel+": no task identifier was named",
			"name a fleet task identifier before cancel",
			"request fleet task id task-1 cancel",
		)), nil
	}
	if !managedhub.IsValidTaskIDFormat(taskID) {
		return plugin.OperatorErrorResponse(opererr.New(
			"invalid fleet task identifier "+taskID,
			"a fleet task identifier must be task-<n> or task-x<32 hex>",
			"request fleet task id task-1 cancel",
		)), nil
	}

	store, _, err := managedhub.ManagedTasks()
	if err != nil {
		return taskQueryRefusal(pathFleetTaskCancel, err), nil
	}

	orig, err := store.GetTask(taskID)
	// refuse-by-default: guards plugindispatch.Dispatcher -- unknown task returns structured operator refusal
	if err != nil {
		if !errors.Is(err, managedhub.ErrTaskNotFound) {
			return taskQueryRefusal(pathFleetTaskCancel, err), nil
		}
		return unknownFleetTaskRefusal(taskID), nil //nolint:nilerr // missing task returns structured operator refusal
	}

	scope := managedhub.ResolveFleetDeviceScope(cmdCtx)
	allowed := readableDeviceSet(orig.Targets, scope)
	if len(allowed) == 0 {
		return unknownFleetTaskRefusal(taskID), nil
	}

	actor, surface := taskActionAuditContext(cmdCtx)
	updated, canceledDevs, cancelErr := store.CancelTaskForDevices(taskID, actor, allowed)
	if errors.Is(cancelErr, managedhub.ErrTaskNotFound) {
		return unknownFleetTaskRefusal(taskID), nil
	}
	if errors.Is(cancelErr, managedhub.ErrTaskCancelRefused) {
		return plugin.OperatorErrorResponse(opererr.New(
			"fleet task "+taskID+" cannot be canceled",
			"this task cannot stop once started, or has no active target you may see",
			fleetTaskPath+" "+taskID,
		)), nil
	}
	if cancelErr != nil {
		return taskQueryRefusal(pathFleetTaskCancel, cancelErr), nil
	}
	// Only the devices this account canceled stop: the work on the others goes on.
	cancelActiveRelayTask(taskID, canceledDevs)

	for _, dev := range canceledDevs {
		managedhub.ManagedRecordAudit(managedhub.FleetAuditEntry{
			Type:     managedhub.FleetAuditTaskCancel,
			Device:   dev,
			Actor:    actor,
			Surface:  surface,
			Outcome:  managedhub.FleetAuditOutcomeSuccess,
			Metadata: map[string]string{"task": taskID},
		})
	}

	// The state is the one `show fleet task` gives this account: the state of the whole
	// task would say how devices ended that the account may not see.
	projected, visible := projectTaskForScope(cmdCtx, store, &updated, nil, scope)
	// refuse-by-default: guards plugindispatch.Dispatcher -- a task with no readable device answers the structured operator refusal
	if !visible {
		return unknownFleetTaskRefusal(taskID), nil
	}
	return plugin.NewResponse(plugin.StatusDone, fleetTaskCancelDoc{
		ID:       updated.ID,
		State:    string(projected.derivedState),
		Canceled: len(canceledDevs),
		Devices:  canceledDevs,
	}), nil
}

func handleFleetTaskRetry(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	taskID, hasID := validated.Value(pipeOpTaskID)
	if !hasID {
		return plugin.OperatorErrorResponse(opererr.New(
			pathFleetTaskRetry+": no task identifier was named",
			"name a fleet task identifier before retry",
			"request fleet task id task-1 retry",
		)), nil
	}
	if !managedhub.IsValidTaskIDFormat(taskID) {
		return plugin.OperatorErrorResponse(opererr.New(
			"invalid fleet task identifier "+taskID,
			"a fleet task identifier must be task-<n> or task-x<32 hex>",
			"request fleet task id task-1 retry",
		)), nil
	}

	store, _, err := managedhub.ManagedTasks()
	if err != nil {
		return taskQueryRefusal(pathFleetTaskRetry, err), nil
	}

	orig, err := store.GetTask(taskID)
	// refuse-by-default: guards plugindispatch.Dispatcher -- unknown task returns structured operator refusal
	if err != nil {
		if !errors.Is(err, managedhub.ErrTaskNotFound) {
			return taskQueryRefusal(pathFleetTaskRetry, err), nil
		}
		return unknownFleetTaskRefusal(taskID), nil //nolint:nilerr // missing task returns structured operator refusal
	}

	scope := managedhub.ResolveFleetDeviceScope(cmdCtx)
	allowed := readableDeviceSet(orig.Targets, scope)
	if len(allowed) == 0 {
		return unknownFleetTaskRefusal(taskID), nil
	}

	toolCmd, wholeRefusal := validateRetryWholeTaskPreconditions(&orig)
	if wholeRefusal != nil {
		if orig.Kind == managedhub.TaskKindDiagnosticRun || orig.Kind == managedhub.TaskKindRelayedCommand {
			recordToolWholeStartRefusal(cmdCtx, pathFleetTaskRetry, orig.ToolID, managedhub.FleetAuditOutcomeDenied, "retry preconditions refused")
		}
		return wholeRefusal, nil
	}

	actor, surface := taskActionAuditContext(cmdCtx)
	plans := make(map[string]retryDevicePlan)
	var authRefusedDevice string

	rightCheck := func(device string) (bool, string) {
		if !allowed[device] {
			return false, "device not in caller scope"
		}
		ok, reason, plan, authDenied := checkRetryDeviceRightAndPrecondition(cmdCtx, scope, &orig, device, toolCmd)
		if authDenied {
			if authRefusedDevice == "" {
				authRefusedDevice = device
			}
			return false, reason
		}
		if ok {
			plans[device] = plan
		}
		return ok, reason
	}

	managedhub.ManagedDrainPushTaskQueue()
	res, retryErr := store.RetryTask(managedhub.FleetTaskRetryRequest{
		TaskID:         taskID,
		Actor:          actor,
		ReadableDevice: func(device string) bool { return allowed[device] },
		RightCheck:     rightCheck,
		// A device the request authorizer refuses ends the whole retry before a task exists.
		Refuse: func() error {
			if authRefusedDevice != "" {
				return managedhub.ErrTaskRetryRefused
			}
			return nil
		},
	})
	if authRefusedDevice != "" {
		if orig.Kind == managedhub.TaskKindDiagnosticRun || orig.Kind == managedhub.TaskKindRelayedCommand {
			recordToolWholeStartRefusal(cmdCtx, pathFleetTaskRetry, orig.ToolID, managedhub.FleetAuditOutcomeDenied, "retry request authorizer refused "+authRefusedDevice)
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"retry refused for device "+authRefusedDevice,
			"the request authorizer denied running this command on "+authRefusedDevice,
			"request fleet command device "+configtext.QuoteCommandWord(authRefusedDevice)+" run \"show version\"",
		)), nil
	}
	if retryErr != nil {
		if orig.Kind == managedhub.TaskKindDiagnosticRun || orig.Kind == managedhub.TaskKindRelayedCommand {
			recordToolWholeStartRefusal(cmdCtx, pathFleetTaskRetry, orig.ToolID, managedhub.FleetAuditOutcomeDenied, retryErr.Error())
		}
		if errors.Is(retryErr, managedhub.ErrTaskNotFound) {
			return unknownFleetTaskRefusal(taskID), nil
		}
		if refusal, stated := errors.AsType[*opererr.Error](retryErr); stated {
			return plugin.OperatorErrorResponse(refusal), nil // A bound of the store: it names the limit and the way out.
		}
		visibleLeftOut := filterReadableLeftOut(res.LeftOut, allowed)
		if len(visibleLeftOut) > 0 {
			var detail strings.Builder
			for i, item := range visibleLeftOut {
				if i > 0 {
					detail.WriteString("; ")
				}
				detail.WriteString(item.Device)
				detail.WriteString(": ")
				detail.WriteString(item.Reason)
			}
			return plugin.OperatorErrorResponse(opererr.New(
				"cannot retry fleet task "+taskID,
				detail.String(),
				fleetTaskPath+" "+taskID,
			)), nil
		}
		return plugin.OperatorErrorResponse(opererr.Wrap(retryErr,
			"cannot retry fleet task "+taskID,
			"no retryable target you may see is eligible for retry",
			fleetTaskPath+" "+taskID,
		)), nil
	}

	retriedDevs := make([]string, 0, len(res.Task.Targets))
	for _, target := range res.Task.Targets {
		retriedDevs = append(retriedDevs, target.Device)
		executeRetrySideEffect(store, cmdCtx, scope, &orig, &res.Task, target.Device, actor, plans[target.Device])
		managedhub.ManagedRecordAudit(managedhub.FleetAuditEntry{
			Type:    managedhub.FleetAuditTaskRetry,
			Device:  target.Device,
			Actor:   actor,
			Surface: surface,
			Outcome: managedhub.FleetAuditOutcomeSuccess,
			Metadata: map[string]string{
				"task":         res.Task.ID,
				colTaskRetryOf: orig.ID,
			},
		})
	}
	_ = store.Flush(retryRequestContext(cmdCtx))
	if orig.Kind == managedhub.TaskKindDiagnosticRun || orig.Kind == managedhub.TaskKindRelayedCommand {
		startRelayTaskExecution(store, res.Task.ID, pathFleetTaskRetry, orig.ToolID, toolCmd, scope, actor, surface, retriedDevs)
	}

	latest, getErr := store.GetTask(res.Task.ID)
	if getErr == nil {
		res.Task = latest
	}

	return plugin.NewResponse(plugin.StatusDone, fleetTaskRetryDoc{
		ID:        res.Task.ID,
		RetryOf:   orig.ID,
		State:     string(res.Task.State),
		Retried:   len(retriedDevs),
		Devices:   retriedDevs,
		LeftOut:   filterReadableLeftOut(res.LeftOut, allowed),
		CoveredBy: res.CoveredBy,
	}), nil
}

func validateRetryWholeTaskPreconditions(orig *managedhub.FleetTask) (string, *plugin.Response) {
	if orig.Kind == managedhub.TaskKindRelayedCommand {
		if orig.LabelMasked {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"cannot retry fleet task "+orig.ID,
				"The command is not kept whole: type it again",
				pathFleetCommandLabelRun,
			))
		}
		if orig.LabelTruncated {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"cannot retry fleet task "+orig.ID,
				"The command is not kept whole: type it again",
				pathFleetCommandLabelRun,
			))
		}
		return orig.LabelLine, nil
	}
	if orig.Kind == managedhub.TaskKindDiagnosticRun {
		if lookupDiagnosticToolCommandFn == nil {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"The tool "+orig.ToolID+" no longer exists on this hub, so this task cannot be retried",
				"only tools currently declared by the hub schema can be retried",
				fleetTaskPath+" "+orig.ID,
			))
		}
		toolCmd, ok := lookupDiagnosticToolCommandFn(orig.ToolID)
		if !ok {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"The tool "+orig.ToolID+" no longer exists on this hub, so this task cannot be retried",
				"only tools currently declared by the hub schema can be retried",
				fleetTaskPath+" "+orig.ID,
			))
		}
		return toolCmd, nil
	}
	return "", nil
}

func checkRetryDeviceRightAndPrecondition(
	cmdCtx *plugindispatch.CommandContext,
	scope managedhub.FleetDeviceScope,
	orig *managedhub.FleetTask,
	device string,
	toolCmd string,
) (allowed bool, reason string, plan retryDevicePlan, authDenied bool) {
	switch orig.Kind {
	case managedhub.TaskKindConfigPush:
		line := "config set " + managedhub.ClientConfigKey(device)
		if !authorizeLineForRetry(cmdCtx, line) {
			return false, "caller lacks permission to change configuration for " + device, retryDevicePlan{}, false
		}
		return true, "", retryDevicePlan{}, false

	case managedhub.TaskKindDivergenceResolution:
		return checkDivergenceRetryPrecondition(cmdCtx, orig, device)

	case managedhub.TaskKindRelayedCommand, managedhub.TaskKindDiagnosticRun:
		if !scope.AllowsRelayClass(device, managedhub.FleetRelayClassRead) {
			return false, "caller lacks relay read class on " + device, retryDevicePlan{}, false
		}
		relayLine := "request fleet command device " + configtext.QuoteCommandWord(device) + " run " + configtext.QuoteCommandWord(toolCmd)
		if !authorizeLineForRetry(cmdCtx, relayLine) {
			return false, "request authorizer refused " + device, retryDevicePlan{}, true
		}
		return true, "", retryDevicePlan{}, false

	default:
		return false, "task kind " + orig.Kind + " cannot be retried", retryDevicePlan{}, false
	}
}

func checkDivergenceRetryPrecondition(
	cmdCtx *plugindispatch.CommandContext,
	orig *managedhub.FleetTask,
	device string,
) (bool, string, retryDevicePlan, bool) {
	dt := divergenceTarget.Load()
	if dt == nil {
		return false, "the daemon runs no managed store for divergence resolution", retryDevicePlan{}, false
	}
	if dt.Store == nil {
		return false, "the daemon runs no managed store for divergence resolution", retryDevicePlan{}, false
	}

	switch orig.DivergenceAction {
	case managedhub.DivergenceActionRevert:
		line := "request fleet divergence name " + device + " revert version " +
			orig.DivergenceDeviceVersion + " hub-version " + orig.DivergenceHubVersion
		if !authorizeLineForRetry(cmdCtx, line) {
			return false, "caller lacks permission to revert divergence for " + device, retryDevicePlan{}, false
		}
		rec, kept, readErr := managedhub.ReadHeldRecord(dt.Store, device)
		if readErr != nil {
			return false, "held configuration copy cannot be read; see " + divergenceShowCommand(device), retryDevicePlan{}, false
		}
		hubData, hubErr := dt.Store.ReadFile(managedhub.ClientConfigKey(device))
		if hubErr != nil {
			return false, "hub configuration cannot be read; see " + divergenceShowCommand(device), retryDevicePlan{}, false
		}
		hubHash := fleet.VersionHash(hubData)
		if kept {
			if rec.Version() == orig.DivergenceDeviceVersion && hubHash == orig.DivergenceHubVersion {
				return true, "", retryDevicePlan{divergenceMode: managedhub.DivergenceActionRevert}, false
			}
			return false, "device or hub configuration changed since decision; see " + divergenceShowCommand(device), retryDevicePlan{}, false
		}
		if hubHash == orig.DivergenceHubVersion {
			return true, "", retryDevicePlan{divergenceMode: divergenceModeNotifyOnly}, false
		}
		return false, "hub configuration changed since decision; see " + divergenceShowCommand(device), retryDevicePlan{}, false

	case managedhub.DivergenceActionAdopt:
		line := "update fleet divergence name " + device + " adopt version " + orig.DivergenceDeviceVersion
		if !authorizeLineForRetry(cmdCtx, line) {
			return false, "caller lacks permission to adopt divergence for " + device, retryDevicePlan{}, false
		}
		rec, kept, readErr := managedhub.ReadHeldRecord(dt.Store, device)
		if readErr != nil {
			return false, "held configuration copy cannot be read; see " + divergenceShowCommand(device), retryDevicePlan{}, false
		}
		if kept {
			if rec.Version() == orig.DivergenceDeviceVersion {
				return true, "", retryDevicePlan{divergenceMode: managedhub.DivergenceActionAdopt}, false
			}
			return false, "held configuration changed since decision; see " + divergenceShowCommand(device), retryDevicePlan{}, false
		}
		hubData, hubErr := dt.Store.ReadFile(managedhub.ClientConfigKey(device))
		if hubErr == nil && fleet.VersionHash(hubData) == orig.DivergenceDeviceVersion {
			return true, "", retryDevicePlan{divergenceMode: divergenceModeNotifyOnly}, false
		}
		return false, "held copy is gone and hub serves another version; see " + divergenceShowCommand(device), retryDevicePlan{}, false

	default:
		return false, "unknown divergence action", retryDevicePlan{}, false
	}
}

func executeRetrySideEffect(
	store *managedhub.ManagedTaskStore,
	cmdCtx *plugindispatch.CommandContext,
	scope managedhub.FleetDeviceScope,
	orig *managedhub.FleetTask,
	newTask *managedhub.FleetTask,
	device string,
	actor string,
	plan retryDevicePlan,
) {
	switch orig.Kind {
	case managedhub.TaskKindConfigPush:
		if managedhub.ManagedDeviceConnected(device) {
			managedhub.ManagedNotifyConfigChanged(device)
			return
		}
		_ = store.UpdateTarget(newTask.ID, device, managedhub.FleetTaskTargetUpdate{
			State:  managedhub.TaskTargetWaiting,
			Reason: "Waiting for the device: it takes this version when it connects",
		})

	case managedhub.TaskKindDivergenceResolution:
		dt := divergenceTarget.Load()
		if dt == nil {
			return
		}
		switch plan.divergenceMode {
		case managedhub.DivergenceActionRevert:
			_, refusal := revertHeld(dt.Store, func(name string) bool {
				return scope.AllowsDevice(name) && dt.ServesClient(name)
			}, device, orig.DivergenceDeviceVersion, orig.DivergenceHubVersion, actor, time.Now())
			if refusal != nil {
				_ = store.UpdateTarget(newTask.ID, device, managedhub.FleetTaskTargetUpdate{
					State:  managedhub.TaskTargetFailed,
					Reason: refusal.Problem(),
				})
				return
			}
			dt.NotifyConfigChanged(device)
		case managedhub.DivergenceActionAdopt:
			var adoptErr *opererr.Error
			_ = managedhub.ManagedSuppressAdoptPush(device, actor, func() (string, error) {
				adopted, innerErr := adoptHeld(dt.Store, func(name string) bool {
					return scope.AllowsDevice(name) && dt.ServesClient(name)
				}, device, orig.DivergenceDeviceVersion)
				if innerErr != nil {
					adoptErr = innerErr
					return "", innerErr
				}
				return adopted.DeviceVersion, nil
			})
			if adoptErr != nil {
				_ = store.UpdateTarget(newTask.ID, device, managedhub.FleetTaskTargetUpdate{
					State:  managedhub.TaskTargetFailed,
					Reason: adoptErr.Problem(),
				})
				return
			}
		case divergenceModeNotifyOnly:
			dt.NotifyConfigChanged(device)
		}
		if !managedhub.ManagedDeviceConnected(device) {
			_ = store.UpdateTarget(newTask.ID, device, managedhub.FleetTaskTargetUpdate{
				State:  managedhub.TaskTargetWaiting,
				Reason: "Waiting for the device: it takes this version when it connects",
			})
		}
	}
	_ = cmdCtx
}

func authorizeLineForRetry(cmdCtx *plugindispatch.CommandContext, line string) bool {
	if cmdCtx == nil {
		return false
	}
	if d := cmdCtx.Dispatcher(); d != nil {
		return d.IsAuthorized(cmdCtx, line, false)
	}
	auth, username, ok := cmdCtx.FleetScopeAuth()
	if !ok {
		return false
	}
	// refuse-by-default: guards authorizeLineForRetry -- explicit policy-free installation operates without an authorizer
	if auth == nil {
		return true
	}
	return auth.Authorize(username, cmdCtx.RemoteAddr, line, false)
}

func observeTaskRetryRefusal(refused plugindispatch.RefusedCommand) {
	taskID := refused.Values[pipeOpTaskID]
	if !managedhub.IsValidTaskIDFormat(taskID) {
		return
	}
	store, _, err := managedhub.ManagedTasks()
	if err != nil {
		return
	}
	orig, err := store.GetTask(taskID)
	if err != nil {
		return
	}
	if orig.Kind != managedhub.TaskKindDiagnosticRun && orig.Kind != managedhub.TaskKindRelayedCommand {
		return
	}
	managedhub.ManagedObserveRelayRefusal(managedhub.RelayRefusalReport{
		Path:      refused.Path,
		Tool:      orig.ToolID,
		Username:  refused.Username,
		Surface:   refused.Surface,
		OpID:      refused.OpID,
		Kind:      refused.Kind.String(),
		RefusedAt: refused.RefusedAt,
	})
}

func readableDeviceSet(targets []*managedhub.FleetTaskTarget, scope managedhub.FleetDeviceScope) map[string]bool {
	out := make(map[string]bool, len(targets))
	for _, t := range targets {
		if scope.AllowsDevice(t.Device) {
			out[t.Device] = true
		}
	}
	return out
}

func filterReadableLeftOut(items []managedhub.FleetTaskRetryLeftOut, allowed map[string]bool) []managedhub.FleetTaskRetryLeftOut {
	if len(items) == 0 {
		return nil
	}
	out := make([]managedhub.FleetTaskRetryLeftOut, 0, len(items))
	for _, item := range items {
		if allowed[item.Device] {
			out = append(out, item)
		}
	}
	return out
}

func taskActionAuditContext(cmdCtx *plugindispatch.CommandContext) (actor, surface string) {
	actor = auditReceiptDefaultActor
	surface = "system"
	if cmdCtx == nil {
		return actor, surface
	}
	if cmdCtx.Username != "" {
		actor = cmdCtx.Username
	}
	if cmdCtx.Surface != "" {
		surface = cmdCtx.Surface
	}
	return actor, surface
}

func retryRequestContext(cmdCtx *plugindispatch.CommandContext) context.Context {
	if cmdCtx != nil && cmdCtx.RequestContext != nil {
		return cmdCtx.RequestContext
	}
	return context.Background()
}
