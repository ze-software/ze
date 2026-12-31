// Design: docs/architecture/fleet-config.md -- hub-side single-device relay commands and per-device dispatcher
// Design: docs/architecture/api/commands.md -- request fleet command device run and operate
// Related: hub/managed_relay.go -- ManagedRelayExecute, hub admission bounds, capped drain, and audit
// Related: hub/fleet_visibility.go -- ResolveFleetDeviceScope and AuthorizeFleetRelayClass
// Related: register.go -- calls registerRelayCommands at init

package managed

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	wireFleetCommandDeviceRun        = "ze-managed:fleet-command-device-run"
	wireFleetCommandDeviceOperate    = "ze-managed:fleet-command-device-operate"
	wireMonitorFleetCommandDeviceRun = "ze-managed:monitor-fleet-command-device-run"

	pathFleetCommandDeviceRun        = "request fleet command device run"
	pathFleetCommandDeviceOperate    = "request fleet command device operate"
	pathMonitorFleetCommandDeviceRun = "monitor fleet command device run"

	leafRelayDeviceName = "name"
	leafRelayCommand    = "command"

	// relayHubHandlerTimeout exceeds the hub's maximum relay wait (5m deadline
	// + 5s wait grace) so the hub's built-in dispatcher limit never cuts off
	// a valid five-minute relayed operation prematurely.
	relayHubHandlerTimeout = fleet.RelayDurationMax + 10*time.Second
)

func registerRelayCommands() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:          wireFleetCommandDeviceRun,
			Handler:             handleFleetCommandDeviceRun,
			HandlerTimeout:      relayCommandTimeout,
			ObserveRefusal:      observeRelayCommandRefusal,
			AnswersCallerAtOnce: true,
		},
		plugindispatch.RPCRegistration{
			WireMethod:          wireFleetCommandDeviceOperate,
			Handler:             handleFleetCommandDeviceOperate,
			HandlerTimeout:      relayCommandTimeout,
			ObserveRefusal:      observeRelayCommandRefusal,
			AnswersCallerAtOnce: true,
		},
		plugindispatch.RPCRegistration{
			WireMethod:     wireMonitorFleetCommandDeviceRun,
			Handler:        plugindispatch.StreamingOnlyRPC,
			ObserveRefusal: observeRelayCommandRefusal,
		},
	)
	plugindispatch.RegisterStreamingHandler(
		pathMonitorFleetCommandDeviceRun,
		plugindispatch.OneShotStreamingOnly,
		handleMonitorFleetCommandDeviceRun,
	)
	command.RegisterShape([]string{pathMonitorFleetCommandDeviceRun}, command.ShapeBlob)
}

func observeRelayCommandRefusal(refused plugindispatch.RefusedCommand) {
	managedhub.ManagedObserveRelayRefusal(managedhub.RelayRefusalReport{
		Path:      refused.Path,
		Device:    refused.Values[leafRelayDeviceName],
		Label:     refused.Values["label"],
		Username:  refused.Username,
		Surface:   refused.Surface,
		OpID:      refused.OpID,
		Kind:      refused.Kind.String(),
		RefusedAt: refused.RefusedAt,
	})
}

func relayCommandTimeout(command.ValidatedArgs) time.Duration {
	return relayHubHandlerTimeout
}

func handleFleetCommandDeviceRun(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return executeSingleDeviceRelay(cmdCtx, validated, managedhub.FleetRelayClassRead, pathFleetCommandDeviceRun)
}

func handleFleetCommandDeviceOperate(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return executeSingleDeviceRelay(cmdCtx, validated, managedhub.FleetRelayClassOperate, pathFleetCommandDeviceOperate)
}

func executeSingleDeviceRelay(
	cmdCtx *plugindispatch.CommandContext,
	validated command.ValidatedArgs,
	class managedhub.FleetRelayClass,
	cmdPath string,
) (*plugin.Response, error) {
	device, hasDevice := validated.Value(leafRelayDeviceName)
	innerLine, hasLine := validated.Value(leafRelayCommand)
	if !hasDevice {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdPath+": no managed device was named",
			"name the managed device before the action word",
			cmdPath+" <name> \"show fleet\"")), nil
	}
	if !hasLine {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdPath+": no command was given for device "+configtext.QuoteCommandWord(device),
			"specify a command line inside quotes to run on the device",
			"request fleet command device "+configtext.QuoteCommandWord(device)+" run \"show fleet\"")), nil
	}
	var actor, surface string
	var ctx context.Context
	if cmdCtx != nil {
		actor = cmdCtx.Username
		surface = cmdCtx.Surface
		ctx = cmdCtx.Context()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req := &managedhub.RelayExecuteRequest{
		Scope:       managedhub.ResolveFleetDeviceScope(cmdCtx),
		Actor:       actor,
		Surface:     surface,
		CommandPath: cmdPath,
		Device:      device,
		Class:       class,
		Command:     innerLine,
	}
	if refusal := streamingOnlyRelayRefusal(device, innerLine); refusal != nil {
		managedhub.ManagedRecordRelayRefusal(req, managedhub.FleetAuditOutcomeDenied, "streaming command requires monitor fleet command")
		return plugin.OperatorErrorResponse(refusal), nil
	}
	resp, err := managedhub.ManagedRelayExecute(ctx, req)
	if errors.Is(err, managedhub.ErrManagedNotServing) {
		return plugin.OperatorErrorResponse(notServingRelayRefusal()), nil
	}
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot run command on device "+configtext.QuoteCommandWord(device),
			"the hub relay could not send the command",
			"ze doctor")), nil
	}
	return resp, nil
}

func handleMonitorFleetCommandDeviceRun(
	ctx context.Context,
	rt plugindispatch.Runtime,
	w io.Writer,
	username string,
	validated command.ValidatedArgs,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	device, hasDevice := validated.Value(leafRelayDeviceName)
	innerLine, hasLine := validated.Value(leafRelayCommand)
	if !hasDevice {
		return opererr.New(
			pathMonitorFleetCommandDeviceRun+": no managed device was named",
			"name the managed device before the action word",
			pathMonitorFleetCommandDeviceRun+" <name> \"monitor event\"")
	}
	if !hasLine {
		return opererr.New(
			pathMonitorFleetCommandDeviceRun+": no monitor command was given for device "+configtext.QuoteCommandWord(device),
			"specify a monitor command line inside quotes to run on the device",
			"monitor fleet command device "+configtext.QuoteCommandWord(device)+" run \"monitor event\"")
	}
	req := &managedhub.RelayExecuteRequest{
		Actor:       username,
		Surface:     "stream",
		CommandPath: pathMonitorFleetCommandDeviceRun,
		Device:      device,
		Class:       managedhub.FleetRelayClassRead,
		Command:     innerLine,
	}
	callerAuth := plugin.CallerAuthorizer(ctx)
	if callerAuth == nil {
		if daemonHasAuthorizer(rt) {
			managedhub.ManagedRecordRelayRefusal(req, managedhub.FleetAuditOutcomeDenied, "missing stream caller authorizer")
			return opererr.New(
				"monitor fleet command refused: stream surface provided no caller authorizer",
				"every streaming relay requires the accepted session authorizer when authorization is enabled",
				"retry from a supported stream surface, or report this defect")
		}
		req.Scope = managedhub.ResolveFleetDeviceScope(streamScopeContext{username: username})
	} else {
		req.Scope = managedhub.ResolveFleetDeviceScope(streamScopeContext{authorizer: callerAuth, username: username})
	}
	err := managedhub.ManagedRelayMonitor(ctx, req, w)
	if errors.Is(err, managedhub.ErrManagedNotServing) {
		return notServingRelayRefusal()
	}
	return err
}

func daemonHasAuthorizer(rt plugindispatch.Runtime) bool {
	if rt == nil {
		return true
	}
	disp := rt.Dispatcher()
	if disp == nil {
		return true
	}
	return disp.HasAuthorizer()
}

type streamScopeContext struct {
	authorizer plugin.Authorizer
	username   string
}

func (c streamScopeContext) FleetScopeAuth() (aaa.Authorizer, string, bool) {
	return c.authorizer, c.username, true
}

// NewDeviceDispatcher returns a plugin.CommandDispatcher bound to one managed
// device and relay class using the running hub server. Callers written against
// a standard CommandDispatcher (workbench pages, console surfaces) inherit
// device visibility, class authorization, audit logging, and relay bounds
// automatically.
func NewDeviceDispatcher(device string, class managedhub.FleetRelayClass, fallback aaa.Authorizer) plugin.CommandDispatcher {
	return NewServerDeviceDispatcher(nil, device, class, fallback)
}

// NewServerDeviceDispatcher returns a plugin.CommandDispatcher bound to one
// managed device and relay class against srv (or the global serving hub when
// srv is nil).
func NewServerDeviceDispatcher(srv *managedhub.ManagedServer, device string, class managedhub.FleetRelayClass, fallback aaa.Authorizer) plugin.CommandDispatcher {
	return func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		req := &managedhub.RelayExecuteRequest{
			Scope:       managedhub.ResolveFleetDeviceScope(callerScopeContext{caller: caller, fallback: fallback}),
			Actor:       caller.Username,
			Surface:     caller.Surface,
			CommandPath: relayCommandPathForClass(class),
			Device:      device,
			Class:       class,
			Command:     line,
		}
		if refusal := streamingOnlyRelayRefusal(device, line); refusal != nil {
			if srv != nil {
				srv.RecordRelayRefusal(0, req, managedhub.FleetAuditOutcomeDenied, "streaming command requires monitor fleet command")
			} else {
				managedhub.ManagedRecordRelayRefusal(req, managedhub.FleetAuditOutcomeDenied, "streaming command requires monitor fleet command")
			}
			return plugin.OperatorErrorResponse(refusal), nil
		}
		var resp *plugin.Response
		var err error
		if srv != nil {
			resp, err = srv.RelayExecute(ctx, req)
		} else {
			resp, err = managedhub.ManagedRelayExecute(ctx, req)
		}
		if errors.Is(err, managedhub.ErrManagedNotServing) {
			return plugin.OperatorErrorResponse(notServingRelayRefusal()), nil
		}
		return resp, err
	}
}

type callerScopeContext struct {
	caller   plugin.CallerIdentity
	fallback aaa.Authorizer
}

func (c callerScopeContext) FleetScopeAuth() (aaa.Authorizer, string, bool) {
	effective := aaa.Authorizer(c.caller.Authorizer)
	if effective == nil {
		effective = c.fallback
	}
	return effective, c.caller.Username, true
}

func relayCommandPathForClass(class managedhub.FleetRelayClass) string {
	if class == managedhub.FleetRelayClassOperate {
		return pathFleetCommandDeviceOperate
	}
	return pathFleetCommandDeviceRun
}

// streamingOnlyRelayRefusal refuses on the finite path a command the hub
// already knows as streaming-only, directing the caller to monitor fleet
// command before anything is sent to the device.
func streamingOnlyRelayRefusal(device, innerLine string) *opererr.Error {
	if !plugindispatch.IsStreamingCommand(innerLine) {
		return nil
	}
	prefix := matchedStreamingOnlyPrefix(innerLine)
	if prefix == "" {
		return nil
	}
	quotedDevice := configtext.QuoteCommandWord(device)
	if quotedDevice == "" {
		quotedDevice = "<name>"
	}
	return opererr.New(
		configtext.QuoteCommandWord(prefix)+" is a streaming monitor command and cannot run as a single-answer request",
		"streaming monitors emit events until closed and are served through the monitor fleet command path",
		"monitor fleet command device "+quotedDevice+" run "+configtext.QuoteCommandWord(strings.TrimSpace(innerLine)))
}

func matchedStreamingOnlyPrefix(input string) string {
	bare, _ := command.BareLine(input)
	cmdPart := bare
	if _, pipeAt, err := command.ScanExecution(bare); err == nil && pipeAt >= 0 {
		cmdPart = bare[:pipeAt]
	}
	trimmed := strings.TrimSpace(cmdPart)
	lower := strings.ToLower(trimmed)
	var tokens []string
	var tokenized bool
	var best string
	for _, candidate := range plugindispatch.StreamingOnlyPrefixes() {
		if lower == candidate || strings.HasPrefix(lower, candidate+" ") {
			if len(candidate) > len(best) {
				best = candidate
			}
			continue
		}
		if !tokenized {
			tokenized = true
			tokens, _ = command.TypedLineTokens(trimmed)
		}
		if _, _, matched := command.MatchModelPath(tokens, candidate); matched {
			if len(candidate) > len(best) {
				best = candidate
			}
		}
	}
	return best
}

func notServingRelayRefusal() *opererr.Error {
	return opererr.New(
		"this daemon runs no managed hub server",
		"no hub server block declares a client on this daemon, or the managed server has not started",
		"ze doctor")
}
