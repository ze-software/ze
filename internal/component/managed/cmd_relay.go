// Design: docs/architecture/fleet-config.md -- hub-side single-device relay commands and per-device dispatcher
// Design: docs/architecture/api/commands.md -- request fleet command device run and operate
// Related: hub/managed_relay.go -- ManagedRelayExecute, hub admission bounds, capped drain, and audit
// Related: hub/fleet_visibility.go -- ResolveFleetDeviceScope and AuthorizeFleetRelayClass
// Related: register.go -- calls registerRelayCommands at init

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	wireFleetCommandDeviceRun        = "ze-managed:fleet-command-device-run"
	wireFleetCommandDeviceOperate    = "ze-managed:fleet-command-device-operate"
	wireFleetCommandDeviceHelp       = "ze-managed:fleet-command-device-help"
	wireFleetCommandLabelRun         = "ze-managed:fleet-command-label-run"
	wireMonitorFleetCommandDeviceRun = "ze-managed:monitor-fleet-command-device-run"

	pathFleetCommandDeviceRun        = "request fleet command device run"
	pathFleetCommandDeviceOperate    = "request fleet command device operate"
	pathFleetCommandDeviceHelp       = "request fleet command device help"
	pathFleetCommandLabelRun         = "request fleet command label run"
	pathMonitorFleetCommandDeviceRun = "monitor fleet command device run"

	leafRelayDeviceName  = "name"
	leafRelayLabel       = "label"
	leafRelayCommand     = "command"
	leafRelayCommandLine = "line"

	relayCompletionMaxCandidates = 1024
	relayCompletionMaxBytes      = 256
	relayGroupMaxConcurrent      = 8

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
			CompleteWithContext: completeRelayDeviceRead,
			CompleteOnRequest:   true,
			ArgumentCommandLine: true,
			CompletePathValues:  []string{leafRelayDeviceName},
		},
		plugindispatch.RPCRegistration{
			WireMethod:          wireFleetCommandDeviceOperate,
			Handler:             handleFleetCommandDeviceOperate,
			HandlerTimeout:      relayCommandTimeout,
			ObserveRefusal:      observeRelayCommandRefusal,
			AnswersCallerAtOnce: true,
			CompleteWithContext: completeRelayDeviceOperate,
			CompleteOnRequest:   true,
			ArgumentCommandLine: true,
			CompletePathValues:  []string{leafRelayDeviceName},
		},
		plugindispatch.RPCRegistration{
			WireMethod:          wireFleetCommandDeviceHelp,
			Handler:             handleFleetCommandDeviceHelp,
			HandlerTimeout:      relayCommandTimeout,
			ObserveRefusal:      observeRelayCommandRefusal,
			AnswersCallerAtOnce: true,
			CompleteWithContext: completeRelayDeviceRead,
			CompleteOnRequest:   true,
			ArgumentCommandLine: true,
			CompletePathValues:  []string{leafRelayDeviceName},
		},
		plugindispatch.RPCRegistration{
			WireMethod:          wireFleetCommandLabelRun,
			Handler:             handleFleetCommandLabelRun,
			HandlerTimeout:      relayCommandTimeout,
			ObserveRefusal:      observeRelayCommandRefusal,
			CompleteWithContext: completeRelayLabelRun,
			CompleteOnRequest:   true,
			ArgumentCommandLine: true,
			CompletePathValues:  []string{leafRelayLabel},
		},
		plugindispatch.RPCRegistration{
			WireMethod:          wireMonitorFleetCommandDeviceRun,
			Handler:             plugindispatch.StreamingOnlyRPC,
			ObserveRefusal:      observeRelayCommandRefusal,
			CompleteWithContext: completeRelayDeviceMonitor,
			CompleteOnRequest:   true,
			ArgumentCommandLine: true,
			CompletePathValues:  []string{leafRelayDeviceName},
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
	return executeSingleDeviceRelay(cmdCtx, validated, managedhub.FleetRelayClassRead, pathFleetCommandDeviceRun, false)
}

func handleFleetCommandDeviceOperate(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return executeSingleDeviceRelay(cmdCtx, validated, managedhub.FleetRelayClassOperate, pathFleetCommandDeviceOperate, false)
}

func handleFleetCommandDeviceHelp(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return executeSingleDeviceRelay(cmdCtx, validated, managedhub.FleetRelayClassRead, pathFleetCommandDeviceHelp, true)
}

func relayCallerContext(cmdCtx *plugindispatch.CommandContext) (actor, surface string, ctx context.Context) {
	if cmdCtx != nil {
		actor = cmdCtx.Username
		surface = cmdCtx.Surface
		ctx = cmdCtx.Context()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return actor, surface, ctx
}

func executeSingleDeviceRelay(
	cmdCtx *plugindispatch.CommandContext,
	validated command.ValidatedArgs,
	class managedhub.FleetRelayClass,
	cmdPath string,
	helpMode bool,
) (*plugin.Response, error) {
	device, hasDevice := validated.Value(leafRelayDeviceName)
	innerLine, hasLine := validated.Value(leafRelayCommandLine)
	if !hasDevice {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdPath+": no managed device was named",
			"name the managed device before the action word",
			cmdPath+" <name> \"show fleet\"")), nil
	}
	if !helpMode {
		if !hasLine {
			return plugin.OperatorErrorResponse(opererr.New(
				cmdPath+": no command was given for device "+configtext.QuoteCommandWord(device),
				"specify a command line inside quotes to run on the device",
				"request fleet command device "+configtext.QuoteCommandWord(device)+" run \"show fleet\"")), nil
		}
	}
	actor, surface, ctx := relayCallerContext(cmdCtx)
	req := &managedhub.RelayExecuteRequest{
		Scope:       managedhub.ResolveFleetDeviceScope(cmdCtx),
		Actor:       actor,
		Surface:     surface,
		CommandPath: cmdPath,
		Device:      device,
		Class:       class,
		Command:     innerLine,
	}
	if !helpMode {
		if refusal := streamingOnlyRelayRefusal(device, innerLine); refusal != nil {
			managedhub.ManagedRecordRelayRefusal(req, managedhub.FleetAuditOutcomeDenied, "streaming command requires monitor fleet command")
			return plugin.OperatorErrorResponse(refusal), nil
		}
	}
	var resp *plugin.Response
	var err error
	if helpMode {
		resp, err = managedhub.ManagedRelayHelp(ctx, req)
	} else {
		resp, err = managedhub.ManagedRelayExecute(ctx, req)
	}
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
	innerLine, hasLine := validated.Value(leafRelayCommandLine)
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

// SanitizeRelayCompletions enforces relay candidate bounds: answers exceeding
// 1,024 candidates are refused, entries with empty, over-long (>256B), non-UTF-8
// or non-printable Value are dropped, and invalid ShortHelp strings are cleared
// while preserving the candidate.
func SanitizeRelayCompletions(items []plugindispatch.Completion) ([]plugindispatch.Completion, *opererr.Error) {
	if len(items) > relayCompletionMaxCandidates {
		var problem textbuf.Buffer
		problem.Str("too many completion candidates (").Int(int64(len(items))).Str(")")
		return nil, opererr.New(
			problem.String(),
			"completion lists are bounded to 1024 entries so interactive CLI prompts stay responsive",
			"type more letters and press Tab again")
	}
	out := make([]plugindispatch.Completion, 0, len(items))
	for _, item := range items {
		if !validRelayCompletionText(item.Value, false) {
			continue
		}
		clean := item
		if !validRelayCompletionText(clean.ShortHelp, true) {
			clean.ShortHelp = ""
		}
		out = append(out, clean)
	}
	return out, nil
}

func validRelayCompletionText(s string, allowEmpty bool) bool {
	if s == "" {
		return allowEmpty
	}
	if len(s) > relayCompletionMaxBytes {
		return false
	}
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == utf8.RuneError {
			return false
		}
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func sanitizeRelayValueCompletions(values []string, err error) ([]plugindispatch.Completion, error) {
	if errors.Is(err, managedhub.ErrManagedNotServing) {
		// No hub is serving on this daemon, so there are no local device or
		// label candidates to suggest; leave static subcommands completable.
		return []plugindispatch.Completion{}, nil
	}
	if err != nil {
		return nil, err
	}
	raw := make([]plugindispatch.Completion, len(values))
	for i, val := range values {
		raw[i] = plugindispatch.Completion{Value: val}
	}
	clean, refusal := SanitizeRelayCompletions(raw)
	if refusal != nil {
		return nil, refusal
	}
	return clean, nil
}

func completeRelayDeviceRead(cmdCtx *plugindispatch.CommandContext, req plugindispatch.ArgCompletionRequest) ([]plugindispatch.Completion, error) {
	return completeRelayDeviceWithClass(cmdCtx, req, managedhub.FleetRelayClassRead, false, pathFleetCommandDeviceRun)
}

func completeRelayDeviceOperate(cmdCtx *plugindispatch.CommandContext, req plugindispatch.ArgCompletionRequest) ([]plugindispatch.Completion, error) {
	return completeRelayDeviceWithClass(cmdCtx, req, managedhub.FleetRelayClassOperate, false, pathFleetCommandDeviceOperate)
}

func completeRelayDeviceMonitor(cmdCtx *plugindispatch.CommandContext, req plugindispatch.ArgCompletionRequest) ([]plugindispatch.Completion, error) {
	return completeRelayDeviceWithClass(cmdCtx, req, managedhub.FleetRelayClassRead, true, pathMonitorFleetCommandDeviceRun)
}

func completeRelayDeviceWithClass(
	cmdCtx *plugindispatch.CommandContext,
	req plugindispatch.ArgCompletionRequest,
	class managedhub.FleetRelayClass,
	monitor bool,
	cmdPath string,
) ([]plugindispatch.Completion, error) {
	scope := managedhub.ResolveFleetDeviceScope(cmdCtx)
	if req.Leaf == leafRelayDeviceName {
		return sanitizeRelayValueCompletions(managedhub.ManagedCompleteRelayDevices(scope, class))
	}
	device := ""
	if cmdCtx != nil {
		if cmdCtx.Selectors != nil {
			device = cmdCtx.Selectors[leafRelayDeviceName]
		}
	}
	if device == "" {
		return nil, opererr.New(
			cmdPath+": no managed device was named",
			"name the managed device before completing an inner command",
			cmdPath+" <name> \"show \"")
	}
	actor, surface, ctx := relayCallerContext(cmdCtx)
	relayReq := &managedhub.RelayExecuteRequest{
		Scope:       scope,
		Actor:       actor,
		Surface:     surface,
		CommandPath: cmdPath,
		Device:      device,
		Class:       class,
		Command:     req.InnerLine,
	}
	resp, err := managedhub.ManagedRelayComplete(ctx, relayReq, monitor)
	return decodeRelayCompletions(resp, err)
}

func completeRelayLabelRun(cmdCtx *plugindispatch.CommandContext, req plugindispatch.ArgCompletionRequest) ([]plugindispatch.Completion, error) {
	scope := managedhub.ResolveFleetDeviceScope(cmdCtx)
	if req.Leaf == leafRelayLabel {
		return sanitizeRelayValueCompletions(managedhub.ManagedCompleteRelayLabels(scope))
	}
	label := ""
	if cmdCtx != nil {
		if cmdCtx.Selectors != nil {
			label = cmdCtx.Selectors[leafRelayLabel]
		}
	}
	if label == "" {
		return nil, opererr.New(
			pathFleetCommandLabelRun+": no label selector was named",
			"specify a key=value label before completing an inner command",
			pathFleetCommandLabelRun+" site=lon \"show \"")
	}
	device, refusal := managedhub.ManagedSelectRelayDeviceForLabel(scope, label)
	if refusal != nil {
		return nil, refusal
	}
	actor, surface, ctx := relayCallerContext(cmdCtx)
	relayReq := &managedhub.RelayExecuteRequest{
		Scope:       scope,
		Actor:       actor,
		Surface:     surface,
		CommandPath: pathFleetCommandLabelRun,
		Device:      device,
		Label:       label,
		Class:       managedhub.FleetRelayClassRead,
		Command:     req.InnerLine,
	}
	resp, err := managedhub.ManagedRelayComplete(ctx, relayReq, false)
	items, decodeErr := decodeRelayCompletions(resp, err)
	if decodeErr != nil {
		return nil, decodeErr
	}
	for i := range items {
		if items[i].ShortHelp == "" {
			items[i].ShortHelp = device
		} else {
			items[i].ShortHelp = device + ": " + items[i].ShortHelp
		}
	}
	return items, nil
}

func decodeRelayCompletions(resp *plugin.Response, err error) ([]plugindispatch.Completion, error) {
	if errors.Is(err, managedhub.ErrManagedNotServing) {
		return nil, notServingRelayRefusal()
	}
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("empty completion answer from relay")
	}
	if resp.Status == plugin.StatusError {
		return nil, relayResponseFailure(resp)
	}
	if resp.Error != "" {
		return nil, relayResponseFailure(resp)
	}
	rawJSON, jsonErr := plugin.ResponseJSON(resp, nil)
	if jsonErr != nil {
		return nil, jsonErr
	}
	var payload struct {
		Completions []plugindispatch.Completion `json:"completions"`
	}
	if unmarshalErr := json.Unmarshal([]byte(rawJSON), &payload); unmarshalErr != nil {
		return nil, opererr.Wrap(unmarshalErr,
			"device returned unreadable completion candidates",
			"the relay completion answer did not contain a valid candidate list",
			"request fleet command device <name> help")
	}
	clean, refusal := SanitizeRelayCompletions(payload.Completions)
	if refusal != nil {
		return nil, refusal
	}
	return clean, nil
}

func relayResponseFailure(resp *plugin.Response) error {
	if parsed, parseErr := opererr.FromRendered(resp.Error); parseErr == nil {
		return parsed
	}
	if resp.Error != "" {
		return errors.New(resp.Error)
	}
	return errors.New("completion request failed")
}

// RelayGroupDeviceResult is the answer or refusal returned for one device in a
// group read operation.
type RelayGroupDeviceResult struct {
	Device    string          `json:"device"`
	Status    string          `json:"status"`
	Data      json.RawMessage `json:"data,omitempty"`
	Error     string          `json:"error,omitempty"`
	Truncated bool            `json:"truncated,omitempty"`
}

// RelayGroupResult holds all per-device outcomes of one group read command in
// deterministic device-name order.
type RelayGroupResult struct {
	plugin.DataMarker
	Label     string                   `json:"label"`
	Command   string                   `json:"command"`
	Devices   []RelayGroupDeviceResult `json:"devices"`
	Truncated bool                     `json:"truncated,omitempty"`
}

// ExecuteRelayGroupRead fans a read-class command out across every declared
// visible device matching label permitted to scope, keeping deterministic name
// order, bounding concurrency to eight in-flight devices, and capping the total
// result payload at 4 MiB. When srv is nil the currently serving ManagedServer
// is used.
func ExecuteRelayGroupRead(
	ctx context.Context,
	srv *managedhub.ManagedServer,
	scope managedhub.FleetDeviceScope,
	actor, surface, label, innerLine string,
) (*RelayGroupResult, *opererr.Error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var targets []string
	var resolveErr *opererr.Error
	if srv != nil {
		targets, resolveErr = srv.ResolveRelayLabelDevices(scope, label)
	} else {
		targets, resolveErr = managedhub.ManagedResolveRelayLabelDevices(scope, label)
	}
	if resolveErr != nil {
		recordGroupRefusal(srv, scope, actor, surface, label, "label resolution refused")
		return nil, resolveErr
	}
	if strings.TrimSpace(innerLine) == "" {
		refusal := opererr.New(
			pathFleetCommandLabelRun+": no command was given for label "+configtext.QuoteCommandWord(label),
			"specify a read-only command line inside quotes to run on matching devices",
			"request fleet command label "+configtext.QuoteCommandWord(label)+" run \"show fleet\"")
		recordGroupRefusal(srv, scope, actor, surface, label, "empty command line")
		return nil, refusal
	}
	if refusal := streamingOnlyRelayRefusal("", innerLine); refusal != nil {
		recordGroupRefusal(srv, scope, actor, surface, label, "streaming command requires monitor fleet command")
		return nil, refusal
	}

	results := make([]RelayGroupDeviceResult, len(targets))
	work := make(chan relayGroupTarget, len(targets))
	for i, device := range targets {
		work <- relayGroupTarget{index: i, device: device}
	}
	close(work)

	workerCount := min(len(targets), relayGroupMaxConcurrent)
	pool := relayGroupPool{
		ctx:       ctx,
		srv:       srv,
		scope:     scope,
		actor:     actor,
		surface:   surface,
		label:     label,
		innerLine: innerLine,
		work:      work,
		results:   results,
	}
	var wg sync.WaitGroup
	wg.Add(workerCount)
	for range workerCount {
		go runRelayGroupWorker(&pool, &wg)
	}
	wg.Wait()

	result := &RelayGroupResult{
		Label:   label,
		Command: innerLine,
		Devices: results,
	}
	boundGroupResultBytes(result)
	return result, nil
}

type relayGroupTarget struct {
	index  int
	device string
}

type relayGroupPool struct {
	ctx       context.Context //nolint:containedctx // bounded worker pool carries caller deadline/cancellation
	srv       *managedhub.ManagedServer
	scope     managedhub.FleetDeviceScope
	actor     string
	surface   string
	label     string
	innerLine string
	work      <-chan relayGroupTarget
	results   []RelayGroupDeviceResult
}

func runRelayGroupWorker(pool *relayGroupPool, wg *sync.WaitGroup) {
	defer wg.Done()
	for target := range pool.work {
		if pool.ctx.Err() != nil {
			pool.results[target.index] = RelayGroupDeviceResult{
				Device: target.device,
				Status: plugin.StatusError,
				Error:  "group command canceled before reaching device " + configtext.QuoteCommandWord(target.device),
			}
			continue
		}

		req := &managedhub.RelayExecuteRequest{
			Scope:       pool.scope,
			Actor:       pool.actor,
			Surface:     pool.surface,
			CommandPath: pathFleetCommandLabelRun,
			Device:      target.device,
			Label:       pool.label,
			Class:       managedhub.FleetRelayClassRead,
			Command:     pool.innerLine,
		}
		var resp *plugin.Response
		var err error
		if pool.srv != nil {
			resp, err = pool.srv.RelayExecute(pool.ctx, req)
		} else {
			resp, err = managedhub.ManagedRelayExecute(pool.ctx, req)
		}
		pool.results[target.index] = groupDeviceResultFromResponse(target.device, resp, err)
	}
}

func groupDeviceResultFromResponse(device string, resp *plugin.Response, err error) RelayGroupDeviceResult {
	if errors.Is(err, managedhub.ErrManagedNotServing) {
		return RelayGroupDeviceResult{
			Device: device,
			Status: plugin.StatusError,
			Error:  notServingRelayRefusal().Error(),
		}
	}
	if err != nil {
		return RelayGroupDeviceResult{
			Device: device,
			Status: plugin.StatusError,
			Error:  err.Error(),
		}
	}
	if resp == nil {
		return RelayGroupDeviceResult{
			Device: device,
			Status: plugin.StatusError,
			Error:  "empty answer from hub relay",
		}
	}
	row := RelayGroupDeviceResult{
		Device: device,
		Status: resp.Status,
		Error:  resp.Error,
	}
	if resp.Data != nil {
		if raw, jsonErr := plugin.ResponseJSON(resp, nil); jsonErr == nil {
			row.Data = json.RawMessage(raw)
		} else {
			if encoded, mErr := json.Marshal(resp.Data); mErr == nil {
				row.Data = json.RawMessage(encoded)
			}
		}
	}
	if row.Status == "" {
		if row.Error == "" {
			row.Status = plugin.StatusDone
		} else {
			row.Status = plugin.StatusError
		}
	}
	return row
}

func boundGroupResultBytes(result *RelayGroupResult) {
	var usedBytes int64
	for i := range result.Devices {
		if result.Truncated {
			result.Devices[i] = truncatedGroupRow(result.Devices[i].Device)
			continue
		}
		encoded, err := json.Marshal(result.Devices[i])
		rowBytes := int64(len(encoded) + 1)
		if err != nil {
			rowBytes = int64(len(result.Devices[i].Data) + len(result.Devices[i].Error) + len(result.Devices[i].Device) + 64)
		}
		if usedBytes+rowBytes > fleet.RelayOutputBytesMax {
			result.Truncated = true
			result.Devices[i] = truncatedGroupRow(result.Devices[i].Device)
			continue
		}
		usedBytes += rowBytes
	}
}

func truncatedGroupRow(device string) RelayGroupDeviceResult {
	return RelayGroupDeviceResult{
		Device:    device,
		Status:    rpc.VerdictTruncated,
		Truncated: true,
		Error:     "group output exceeded 4 MiB limit; remaining device answers were omitted",
	}
}

func recordGroupRefusal(srv *managedhub.ManagedServer, scope managedhub.FleetDeviceScope, actor, surface, label, reason string) {
	req := &managedhub.RelayExecuteRequest{
		Scope:       scope,
		Actor:       actor,
		Surface:     surface,
		CommandPath: pathFleetCommandLabelRun,
		Label:       label,
		Class:       managedhub.FleetRelayClassRead,
	}
	if srv != nil {
		srv.RecordRelayRefusal(0, req, managedhub.FleetAuditOutcomeDenied, reason)
		return
	}
	managedhub.ManagedRecordRelayRefusal(req, managedhub.FleetAuditOutcomeDenied, reason)
}

var labelTaskStarter func(cmdCtx *plugindispatch.CommandContext, label, innerLine string) (*plugin.Response, error)

func handleFleetCommandLabelRun(cmdCtx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	label, hasLabel := validated.Value(leafRelayLabel)
	innerLine, hasLine := validated.Value(leafRelayCommandLine)
	if !hasLabel {
		return plugin.OperatorErrorResponse(opererr.New(
			pathFleetCommandLabelRun+": no label selector was named",
			"specify a key=value label before run",
			pathFleetCommandLabelRun+" site=lon run \"show fleet\"")), nil
	}
	if !hasLine {
		return plugin.OperatorErrorResponse(opererr.New(
			pathFleetCommandLabelRun+": no command was given for label "+configtext.QuoteCommandWord(label),
			"specify a read-only command line inside quotes to run on matching devices",
			"request fleet command label "+configtext.QuoteCommandWord(label)+" run \"show fleet\"")), nil
	}
	if labelTaskStarter != nil {
		return labelTaskStarter(cmdCtx, label, innerLine)
	}
	return executeLabelBatchDirect(cmdCtx, label, innerLine)
}

func executeLabelBatchDirect(cmdCtx *plugindispatch.CommandContext, label, innerLine string) (*plugin.Response, error) {
	actor, surface, ctx := relayCallerContext(cmdCtx)
	result, refusal := ExecuteRelayGroupRead(
		ctx,
		nil,
		managedhub.ResolveFleetDeviceScope(cmdCtx),
		actor,
		surface,
		label,
		innerLine,
	)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	return plugin.NewResponse(plugin.StatusDone, result), nil
}
