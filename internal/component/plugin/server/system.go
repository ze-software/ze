// Design: docs/architecture/api/process-protocol.md — plugin process management
// Overview: register.go — RPC registration hub

package server

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errDispatcherNotAvailable      = errors.New("dispatcher not available")
	errRebootFunctionNotConfigured = errors.New("reboot function not configured")
	errShutdownNotConfigured       = errors.New("shutdown not available: no daemon shutdown function configured")
)

const (
	// messageConfigReloaded is the answer every reload path gives once the new
	// configuration is in force, whichever of the three routes applied it.
	messageConfigReloaded = "configuration reloaded"
	sourceBuiltin         = "builtin"
	argVerbose            = "verbose"
)

func init() {
	dispatch.RegisterRPCs(
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-help", Handler: handleSystemHelp},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-version-software", Handler: handleSystemVersionSoftware},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-version-api", Handler: handleSystemVersionAPI},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-daemon-shutdown", Handler: handleDaemonShutdown},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-daemon-restart", Handler: handleDaemonRestart},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-daemon-reboot", Handler: handleDaemonReboot},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-daemon-quit", Handler: handleDaemonQuit},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-daemon-status", Handler: handleDaemonStatus},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-daemon-reload", Handler: handleDaemonReload, AuditAction: audit.ActionDaemonReload},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-command-list", Handler: handleSystemCommandList},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-command-help", Handler: handleSystemCommandHelp},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-command-complete", Handler: handleSystemCommandComplete},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:system-dispatch", Handler: handleSystemDispatch},
	)
	// The help answer is one record about one command. Its lists
	// (pipe-operations, column-orders, address-fields, failures, examples) vary
	// with the command asked about, so the shape derived from the answer would
	// read a record holding one list as that list's rows, and `| count`
	// would count pipe operations. The declaration states it is a document.
	command.RegisterShape([]string{cmdSystemCommandHelp}, command.ShapeDoc)
	command.RegisterExamples(
		[]string{cmdSystemCommandHelp},
		command.CommandExample{
			Command: `system command help name "system command list"`,
			Summary: "Show detailed help, arguments, and pipe operations for system command list.",
		},
		command.CommandExample{
			Command: `system command help name "system command list" | json`,
			Summary: "Show detailed help for system command list as JSON.",
		},
	)
}

// cmdSystemCommandHelp is the command path of ze-plugin:system-command-help.
const cmdSystemCommandHelp = "system command help"

// fixSystemDispatch is a complete system dispatch line, the fix of a dispatch
// that names no command line.
const fixSystemDispatch = "system dispatch command show version"

// handleSystemDispatch dispatches a text command through the standard command dispatcher.
// This enables API socket clients to invoke any command reachable through the text
// dispatcher, including plugin-registered commands (e.g., "request bgp watchdog announce dnsr").
// Args are joined into a single command string for the dispatcher.
func handleSystemDispatch(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// The line is the value of the `command` leaf, a ze:rest-of-line leaf
	// (ze-system-cmd.yang), bound by command.ValidateArgs whether typed after
	// its keyword (`system dispatch command show version`) or alone.
	line, found := validated.Value("command")
	if !found {
		refusal := opererr.New(
			"system dispatch: missing command",
			"system dispatch runs the command line typed after it, and none was typed",
			fixSystemDispatch,
		)
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	d := ctx.Dispatcher()
	if d == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "dispatcher not available",
		}, errDispatcherNotAvailable
	}

	return d.Dispatch(ctx, line)
}

// handleSystemHelp returns the list of visible builtin and plugin commands.
func handleSystemHelp(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return HelpResponse(ctx)
}

// HelpResponse lists every visible builtin and plugin command, skipping hidden
// commands. Shared by `system help` and `help` so both report the same surface.
func HelpResponse(ctx *dispatch.CommandContext) (*plugin.Response, error) {
	var commands []string

	// Use dispatcher if available
	if ctx != nil {
		if d := ctx.Dispatcher(); d != nil {
			var tb textbuf.Buffer
			for row := range d.DiscoveredCommands() {
				if row.Hidden {
					continue
				}
				commands = append(commands, tb.Reset().Str(d.Registry().UsageLine(row.Value)).Str(" - ").Str(row.ShortHelp).String())
			}
		}
	}

	// Fallback if no dispatcher
	if len(commands) == 0 {
		commands = []string{
			"request shutdown - Gracefully shutdown",
			"request reboot - Gracefully shutdown then reboot the system",
			"request halt - Dump goroutine stacks and terminate",
			"show status - Show process status",
			"show bgp peer - BGP speaker overview and peer table",
			"system help - Show available commands",
			"system version software - Show ze version",
			"system version api - Show IPC protocol version",
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCommands: commands,
		},
	}, nil
}

// handleSystemVersionSoftware returns ze version information alongside the IPC protocol version.
func handleSystemVersionSoftware(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	version, buildDate := dispatch.GetVersion()
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"version":     version,
			"build-date":  buildDate,
			"api-version": dispatch.APIVersion,
		},
	}, nil
}

// handleSystemVersionAPI returns IPC protocol version.
func handleSystemVersionAPI(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"version": dispatch.APIVersion,
		},
	}, nil
}

// handleDaemonShutdown accepts a daemon stop. Command transports defer the
// lifecycle action until after they have written the accepted response, so
// teardown cannot close the requesting process connection first.
//
// It stops nothing itself, with or without a BGP reactor: it hands the stop to
// the daemon through shutdownFunc, the route SIGTERM takes, so the hub fences
// config, runs the stop drain while every session is still up, and only then
// tears down, where BGP sends its Cease. Stopping the reactor here first would
// send the Cease before the drain could make Ze unattractive
// (spec-daemon-drain-before-stop AC-8).
func handleDaemonShutdown(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	srv := serverOf(ctx)
	if srv == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "shutdown not available: no daemon shutdown function configured",
		}, errShutdownNotConfigured
	}
	complete, err := srv.acceptStop(ctx.Context(), stopShutdown, "")
	if err != nil {
		if errors.Is(err, errShutdownNotConfigured) {
			opErr := opererr.Wrap(errShutdownNotConfigured,
				"shutdown not available",
				"no daemon shutdown function is configured on this server",
				"ze status")
			return plugin.OperatorErrorResponse(opErr), opErr
		}
		return lifecycleRefusal(err)
	}
	return shutdownInitiated(complete), nil
}

func shutdownInitiated(action func()) *plugin.Response {
	resp := &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldMessage: "shutdown initiated",
		},
	}
	resp.OnTransportComplete(action)
	return resp
}

// handleDaemonReboot accepts a system reboot after graceful shutdown. The
// reboot function and Server.Wait notification run only after the requesting
// command transport has written the accepted response.
func handleDaemonReboot(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	srv := serverOf(ctx)
	if srv == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "reboot not available",
		}, errRebootFunctionNotConfigured
	}
	complete, err := srv.acceptStop(ctx.Context(), stopReboot, "")
	if err != nil {
		return lifecycleRefusal(err)
	}
	resp := &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldMessage: "reboot initiated",
		},
	}
	resp.OnTransportComplete(complete)
	return resp, nil
}

// SetShutdownFunc sets a reactor-independent daemon-shutdown callback. The
// daemon wires it (ungated by BGP) to the same signal-based teardown SIGTERM
// triggers, so `request shutdown` stops a reactorless daemon (OSPF-only, etc.).
func (s *Server) SetShutdownFunc(fn func()) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.shutdownFunc = fn
}

// SetRebootFunc sets the lifecycle action accepted by "daemon reboot".
// Command transports run it after writing the accepted response.
func (s *Server) SetRebootFunc(fn func()) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.rebootFunc = fn
}

// handleDaemonQuit dumps all goroutine stacks and accepts daemon shutdown. The
// lifecycle action follows the written accepted response. The stack dump is its
// only difference from handleDaemonShutdown: the stop goes to the daemon through
// shutdownFunc, so the stop drain runs before any teardown.
func handleDaemonQuit(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	buf := make([]byte, 1<<20) // 1MB
	n := runtime.Stack(buf, true)
	slog.Info("goroutine dump (quit)", "stacks", string(buf[:n]))

	srv := serverOf(ctx)
	if srv == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "quit not available: no daemon shutdown function configured",
		}, errShutdownNotConfigured
	}
	complete, err := srv.acceptStop(ctx.Context(), stopShutdown, "")
	if err != nil {
		if errors.Is(err, errShutdownNotConfigured) {
			opErr := opererr.Wrap(errShutdownNotConfigured,
				"quit not available",
				"no daemon shutdown function is configured on this server",
				"ze status")
			return plugin.OperatorErrorResponse(opErr), opErr
		}
		return lifecycleRefusal(err)
	}
	return quitInitiated(complete), nil
}

func quitInitiated(action func()) *plugin.Response {
	resp := &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldMessage: "quit initiated (goroutines dumped)",
		},
	}
	resp.OnTransportComplete(action)
	return resp
}

// handleDaemonStatus returns daemon status.
func handleDaemonStatus(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := dispatch.RequireDaemon(ctx)
	if err != nil {
		return errResp, err
	}
	stats := ctx.Reactor().Stats()
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"uptime":     stats.Uptime.Truncate(time.Second).String(),
			"peer-count": stats.PeerCount,
			"start-time": stats.StartTime.Format("2006-01-02T15:04:05Z07:00"),
		},
	}, nil
}

// handleDaemonReload reloads the configuration.
// Routes through the coordinator (verify→apply across all plugins) when a config loader
// is available. Falls back to direct Reactor.Reload() when no coordinator is configured
// (e.g., no Server, or no config loader set).
func handleDaemonReload(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := dispatch.RequireDaemon(ctx)
	if err != nil {
		return errResp, err
	}
	reloadCtx := contextWithReloadCaller(ctx.Context(), ctx.Process)
	srv := serverOf(ctx)
	if srv != nil && srv.hasFullReloadFunc() {
		if err := srv.reloadFull(reloadCtx); err != nil {
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  func() string { var tb textbuf.Buffer; return tb.Str("reload failed: ").Err(err).String() }(),
			}, err
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				fieldMessage: messageConfigReloaded,
			},
		}, nil
	}

	// Use coordinator path when available: reloads config from disk, verifies with
	// all plugins that registered WantsConfigRoots, then applies to each.
	if srv != nil && srv.HasConfigLoader() {
		if err := srv.ReloadFromDisk(reloadCtx); err != nil {
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  func() string { var tb textbuf.Buffer; return tb.Str("reload failed: ").Err(err).String() }(),
			}, err
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				fieldMessage: messageConfigReloaded,
			},
		}, nil
	}

	// Fallback: direct reactor reload (BGP peer reconciliation only).
	if err := ctx.Reactor().Reload(); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  func() string { var tb textbuf.Buffer; return tb.Str("reload failed: ").Err(err).String() }(),
		}, err
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldMessage: messageConfigReloaded,
		},
	}, nil
}

// SystemSubsystemListResponse returns every registered subsystem with its
// stage, running flag, registered command count, and process mode ("internal"
// or "external"). A forked external process also carries its live OS PID.
// Used by `show system subsystem list`.
func SystemSubsystemListResponse(ctx *dispatch.CommandContext) *plugin.Response {
	if ctx == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldSubsystems: []any{}, fieldCount: 0},
		}
	}
	if ctx.Server == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldSubsystems: []any{}, fieldCount: 0},
		}
	}
	pm := ctx.Server.ProcessManager()
	if pm == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldSubsystems: []any{}, fieldCount: 0},
		}
	}
	// The dispatcher's registry is what command-count counts. A per-Process list
	// was the source until 2026-08-18 and nothing had fed it since the YANG RPC
	// migration, so every operator read 0.
	var counts map[string]int
	if d := ctx.Server.Dispatcher(); d != nil {
		counts = d.Registry().CommandCountsByProcess()
	}
	procs := pm.AllProcesses()
	out := make([]map[string]any, 0, len(procs))
	for _, p := range procs {
		row := map[string]any{
			"name":          p.Name(),
			"stage":         p.Stage().String(),
			"running":       p.Running(),
			"command-count": counts[p.Name()],
			"process-mode":  pluginProcessMode(p),
		}
		if p.IsExternal() {
			if pid := p.PID(); pid > 0 {
				row["pid"] = pid
			}
		}
		out = append(out, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldSubsystems: out, fieldCount: len(out)},
	}
}

// handleSystemCommandList returns all commands (builtin + plugin).
func handleSystemCommandList(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return commandListResponse(ctx, validated)
}

// commandListResponse returns every builtin and plugin command as a lazy row
// generator (`plugin.Records`), carrying hidden, description, completable, and
// optional source on `verbose`. Used by `system command list`.
//
// It answers with a row generator rather than a built collection, because this
// is the longest answer the daemon has: every builtin command and every command
// every plugin registered, each with its help text. A consumer that reads it
// through `| first 10` or `| match bgp` pays for the rows it keeps, and one that
// wants the whole list still receives the document it always received
// (rpc.CollapseRecords, pkg/plugin/rpc/collapse.go).
func commandListResponse(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	verbose := validated.Flag(argVerbose)
	var dispatcher *dispatch.Dispatcher
	if ctx != nil {
		dispatcher = ctx.Dispatcher()
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Records{
			Key:  fieldCommands,
			Rows: commandRows(dispatcher, verbose),
		},
	}, nil
}

// commandRows reads the registry when the walk runs so the answer describes
// the providers registered at the time it is written.
func commandRows(dispatcher *dispatch.Dispatcher, verbose bool) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		if dispatcher == nil {
			return
		}
		// One row carries every row of the walk in turn. The encoder appends it
		// before the yield returns and keeps no reference to it (rpc.Row), so
		// the walk states each row through the same value instead of a value of
		// its own.
		var encoded rpc.RawRow

		for row := range dispatcher.DiscoveredCommands() {
			if verbose {
				if row.Source == "" {
					row.Source = sourceBuiltin
				}
			} else {
				row.Source = ""
			}
			if !yieldCompletion(yield, &encoded, row) {
				return
			}
		}
	}
}

// yieldCompletion encodes one row into encoded and hands it to the walk, and
// reports whether the walk wants another. A row that cannot be encoded is
// yielded as a rejected row. The answer then names the command it cannot
// report, instead of being one row shorter than the registry.
//
// The encoding happens HERE rather than inside the row's AppendTo, because a
// row that cannot be encoded is a rejected row and an appender has no way to
// say so. What the walk hands on is the appender over the bytes this produced
// (rpc.RawRow), so the encoder copies them into its own buffer and allocates
// nothing for the row.
func yieldCompletion(yield func(rpc.RowRecord) bool, encoded *rpc.RawRow, row dispatch.Completion) bool {
	item, err := json.Marshal(row)
	if err != nil {
		fault, faultErr := json.Marshal(completionFault{Command: row.Value, Message: err.Error()})
		if faultErr != nil {
			return false
		}
		*encoded = fault
		return yield(rpc.RowRecord{Fault: encoded})
	}
	*encoded = item
	return yield(rpc.RowRecord{Item: encoded})
}

// completionFault is the rejected row that stands in for a command whose row
// cannot be encoded. Its fields are written in the order a reader meets
// them, which is the order the map it replaces happened to sort into.
type completionFault struct {
	Command string `json:"command"`
	Message string `json:"message"`
}

// CommandHelpText is what one command says about itself: its two help texts,
// who provides it, its full usage line, and its plugin timeout when set.
//
// ShortHelp is the one-line SUMMARY and Description is the explanation the
// command's own help page prints. Neither is derived from the other, and an
// empty Description is a command nobody has written an explanation for. The
// answer carries the key either way, beside the summary it is the twin of, so
// a reader meets one shape rather than two.
type CommandHelpText struct {
	Name        string
	ShortHelp   string
	Description string
	Source      string
	Usage       string
	Timeout     string
}

// BuildCommandHelp answers for one command: what it is, what its answer holds,
// everything it answers to after a pipe, any operational failures it declares,
// and any canonical examples it declares. Shared by `system command help`,
// `show command help`, and `plugin command help` so every help surface reports
// the same complete shape.
func BuildCommandHelp(cmd CommandHelpText) *plugin.Response {
	data := map[string]any{
		fieldCommand:     cmd.Name,
		fieldShortHelp:   cmd.ShortHelp,
		fieldDescription: cmd.Description,
		fieldSource:      cmd.Source,
	}
	if cmd.Usage != "" {
		data[fieldUsage] = cmd.Usage
	}
	if cmd.Timeout != "" {
		data[fieldTimeout] = cmd.Timeout
	}
	if shape, declared := command.ShapeForCommand(cmd.Name); declared {
		data[fieldAnswerShape] = shape.String()
	}
	if orders := command.ColumnNames(command.ColumnsForCommand(cmd.Name)); len(orders) > 0 {
		data[fieldColumnOrders] = orders
	}
	if fields := command.AddressFieldsForCommand(cmd.Name); len(fields) > 0 {
		data[fieldAddressFields] = fields
	}
	if operations := command.PipeOperationsForCommand(cmd.Name); len(operations) > 0 {
		data[fieldPipeOperations] = operations
	}
	if failures := command.FailuresForCommand(cmd.Name); len(failures) > 0 {
		data[fieldFailures] = failures
	}
	if examples := command.ExamplesForCommand(cmd.Name); len(examples) > 0 {
		data[fieldExamples] = examples
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(data),
	}
}

// handleSystemCommandHelp returns detailed help for a specific command.
func handleSystemCommandHelp(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return CommandHelpResponse(ctx, validated, leafName)
}

// CommandHelpResponse returns detailed help for a specific builtin or plugin
// command, carrying its help text, arguments, timeout, answer shape, column
// orders, address fields, and pipe operations. Shared by `system command help`
// (leaf `name`) and `show command help` (leaf `path`): leaf is the
// rest-of-line leaf the command's model binds the looked-up command to, so
// every word of it is looked up, however the operator spelled it.
func CommandHelpResponse(ctx *dispatch.CommandContext, validated command.ValidatedArgs, leaf string) (*plugin.Response, error) {
	name := boundLeafText(ctx, validated, leaf)
	if name == "" {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: system command help name \"<name>\"",
		}, errMissingCommandName
	}

	return lookupCommandHelp(ctx, name)
}

// boundLeafText answers the text the model bound to leaf: a rest-of-line
// leaf's every word, after its keyword or bare, or the value the dispatcher
// pre-matched as a typed selector of the same name (CommandContext.Selector).
// Empty when the line bound none, which its caller refuses with its usage.
func boundLeafText(ctx *dispatch.CommandContext, validated command.ValidatedArgs, leaf string) string {
	text, _ := boundLeaf(ctx, validated, leaf)
	return text
}

// boundLeaf answers the text the model bound to leaf, as boundLeafText does,
// and whether the line bound the leaf at all. A completion handler needs the
// second answer: a bound empty partial asks for every command, while a line
// that bound no partial is refused with its usage.
func boundLeaf(ctx *dispatch.CommandContext, validated command.ValidatedArgs, leaf string) (text string, bound bool) {
	if value, found := validated.Value(leaf); found {
		return value, true
	}
	text = ctx.Selector(leaf)
	return text, text != ""
}

// cmdSystemCommandList is the command that prints every name lookupCommandHelp
// accepts. It is the fix line of the refusal for a name no registry holds.
const cmdSystemCommandList = "system command list"

// lookupCommandHelp names the registered provider of a proxied command.
// The builtin still supplies help when the plugin has no registration.
//
// A name neither registry holds that is a strict word prefix of visible
// commands (`show`, `show bgp` when no command is registered under it) answers
// the commands below it (commandPrefixHelp): it is the help the unknown-command
// refusal names as its fix (unknownCommandRefusal), so that fix answers.
//
// Any other name answers an operator error. Its first line stays
// "unknown command: <name>", the text ze-system-cmd.yang states for the help
// command, and its fix line is the command that lists the names it accepts
// (ai/rules/user-facing-errors.md).
func lookupCommandHelp(ctx *dispatch.CommandContext, name string) (*plugin.Response, error) {
	if ctx != nil {
		if d := ctx.Dispatcher(); d != nil {
			if cmd := d.Lookup(name); cmd != nil {
				help := CommandHelpText{
					Name:        cmd.Name,
					ShortHelp:   cmd.ShortHelp,
					Description: cmd.Description,
					Source:      sourceBuiltin,
					Usage:       d.Registry().UsageLine(cmd.Name),
				}
				if provider := d.Registry().ProviderAt(strings.ToLower(name)); provider != nil {
					help.Source = provider.Process.Name()
					help.Timeout = provider.Timeout.String()
				}
				return BuildCommandHelp(help), nil
			}

			if cmd := d.Registry().Lookup(name); cmd != nil {
				return BuildCommandHelp(CommandHelpText{
					Name:        cmd.Name,
					ShortHelp:   cmd.ShortHelp,
					Description: cmd.Description,
					Source:      cmd.Process.Name(),
					Usage:       d.Registry().UsageLine(cmd.Name),
					Timeout:     cmd.Timeout.String(),
				}), nil
			}

			prefix := strings.ToLower(strings.TrimSpace(name))
			if forms := dispatch.CommandsBelow(d.VisibleCommandNames(), prefix); len(forms) > 0 {
				return commandPrefixHelp(prefix, forms), nil
			}
		}
	}

	var problem textbuf.Buffer
	problem.Str("unknown ").Str(fieldCommand).Str(": ").Str(name)
	refusal := opererr.New(problem.String(),
		"No built-in command and no plugin command has this name, so the daemon has no help to show for it.",
		cmdSystemCommandList)
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commandPrefixHelp answers the help of prefix, a strict word prefix of the
// visible commands forms, which no registry holds as a command: the prefix
// under `command`, and every visible command below it under `commands`,
// sorted.
func commandPrefixHelp(prefix string, forms []string) *plugin.Response {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCommand:  prefix,
			fieldCommands: forms,
		},
	}
}

// handleSystemCommandComplete returns completions for partial input.
func handleSystemCommandComplete(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return CommandCompleteResponse(ctx, validated)
}

// CommandCompleteResponse returns completions for partial command or argument
// input, covering visible builtins, plugin commands, and dynamic `args`
// completion. Shared by `system command complete` and `show command complete`.
//
// Usage:
//
//	system command complete partial "<partial>"           - command completion
//	system command complete "<partial>"                   - the same, positional
//	system command complete args "<cmd>"                  - every arg candidate
//	system command complete args "<cmd>" "<partial>"      - arg completion
//	system command complete args "<cmd>" <done...> "<partial>"
func CommandCompleteResponse(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	args = ctx.ArgsOrSelector(args, leafPartial)
	if len(args) < 1 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: system command complete partial \"<partial>\"",
		}, errMissingPartialInput
	}

	// Arg completion: the keyword must come before the free-form command string.
	if args[0] == fieldArgs {
		if len(args) < 2 {
			return plugin.OperatorErrorResponse(opererr.New(
				"system command complete args names no command",
				"argument completion needs the command whose arguments are being completed",
				`system command complete args "<cmd>" [<completed>...] ["<partial>"]`,
			)), errMissingPartialInput
		}
		cmdName := args[1]
		// No partial typed yet answers every candidate: the interactive trees
		// ask this once and match the typed prefix themselves.
		partialArg := ""
		if len(args) > 2 {
			partialArg = args[len(args)-1]
		}
		var completedArgs []string
		if len(args) > 3 {
			completedArgs = args[2 : len(args)-1]
		}
		return handleArgComplete(ctx, cmdName, completedArgs, partialArg)
	}

	// Every word of the partial line, as the model bound it: an unquoted
	// partial of several words is completed whole, not by its first word. A
	// line that bound no partial is refused rather than read as an empty
	// one, which would answer every command.
	partial, bound := boundLeaf(ctx, validated, leafPartial)
	if !bound {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: system command complete partial \"<partial>\"",
		}, errMissingPartialInput
	}

	var completions []dispatch.Completion

	if d := ctx.Dispatcher(); d != nil {
		lowerPartial := strings.ToLower(partial)
		for row := range d.DiscoveredCommands() {
			if row.Hidden {
				continue
			}
			if strings.HasPrefix(strings.ToLower(row.Value), lowerPartial) {
				completions = append(completions, dispatch.Completion{
					Value:     row.Value,
					ShortHelp: row.ShortHelp,
					Source:    row.Source,
				})
			}
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCompletions: completions,
		},
	}, nil
}

// handleArgComplete handles argument completion for a specific command.
// Tab completion runs no command, so handleArgComplete never calls the refusal
// observer and a refused Tab writes no relay audit entry.
func handleArgComplete(ctx *dispatch.CommandContext, cmdName string, completedArgs []string, partial string) (*plugin.Response, error) {
	emptyResult := &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldCompletions: []dispatch.Completion{}},
	}

	if ctx.Dispatcher() == nil {
		return emptyResult, nil
	}
	if err := ctx.Context().Err(); err != nil {
		return emptyResult, err
	}
	cmdTokens, pipeAt, scanErr := command.ScanExecution(cmdName)
	if scanErr != nil {
		return errorOrOperatorResponse(scanErr)
	}
	if pipeAt >= 0 {
		refusal := opererr.New(
			"system command complete args names no valid command",
			"argument completion accepts a command path without a pipe",
			`system command complete args "<cmd>" [<completed>...] ["<partial>"]`,
		)
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	if len(cmdTokens) == 0 {
		refusal := opererr.New(
			"system command complete args names no command",
			"argument completion requires a command name",
			`system command complete args "<cmd>" [<completed>...] ["<partial>"]`,
		)
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	d := ctx.Dispatcher()
	bareTokens, instance := command.SplitInstance(cmdTokens)
	var builtin *dispatch.Command
	var selectors map[string]string
	if len(bareTokens) > 0 {
		matched, leftover, bound, ok := d.MatchBuiltinTokens(bareTokens)
		if ok && len(leftover) == 0 {
			builtin = matched
			selectors = bound
		}
	}
	if builtin == nil {
		targets := d.MatchPathValueCompletionTargets(bareTokens)
		if len(targets) > 0 {
			return handlePathValueComplete(ctx, d, targets, instance, completedArgs, partial)
		}
		return handlePluginOnlyArgComplete(ctx, d, cmdName, completedArgs, partial)
	}

	if err := validatePathSelectors(builtin, selectors); err != nil {
		return plugin.OperatorErrorResponse(err), err
	}

	typedPathTokens := dispatch.SpellTypedPathTokens(builtin.Name, bareTokens)
	authzArgs, innerLine, filterPrefix, err := prepareBuiltinArgAuthz(builtin, completedArgs, partial, selectors)
	if err != nil {
		return errorOrOperatorResponse(err)
	}
	fullPathTokens := command.WithInstance(typedPathTokens, instance)
	fullName := strings.Join(fullPathTokens, " ")
	var authorized bool
	switch {
	case len(selectors) > 0, builtin.ArgumentCommandLine:
		fullAuthzTokens := make([]string, 0, len(fullPathTokens)+len(authzArgs))
		fullAuthzTokens = append(fullAuthzTokens, fullPathTokens...)
		fullAuthzTokens = append(fullAuthzTokens, authzArgs...)
		authorized = d.AuthorizeTypedLine(ctx, builtin.Name, fullAuthzTokens, builtin.ReadOnly, builtin.RequireExplicitAuthz)
	case builtin.RequireExplicitAuthz:
		typedTokens := aaa.CanonicalCommandTokens(dispatch.InstanceCommandName(builtin.Name, instance), authzArgs, "*")
		authorized = d.IsAuthorizedExplicit(ctx, builtin.Name, typedTokens, builtin.ReadOnly)
	default:
		authorized = d.IsAuthorizedCommandArgs(ctx, fullName, authzArgs, "*", builtin.ReadOnly)
	}
	if !authorized {
		refusal := opererr.Wrap(dispatch.ErrUnauthorized,
			"argument completion is not permitted for "+fullName,
			"your session cannot access this command's runtime values",
			"show authz",
		)
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	bareTypedLine := strings.Join(typedPathTokens, " ")
	if refusal := d.InstanceRefusal(ctx, instance, builtin.Name, bareTypedLine); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	instance = dispatch.RunningInstance(ctx, instance, builtin.Name)
	instanceTable, refusal := d.InstanceTableOf(ctx, instance, builtin.Name)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	if builtin.CompleteWithContext != nil {
		completeCtx := cloneContextWithSelectors(ctx, selectors, instance)
		candidates, compErr := builtin.CompleteWithContext(&completeCtx, dispatch.ArgCompletionRequest{
			Completed: completedArgs,
			Partial:   partial,
			InnerLine: innerLine,
		})
		if compErr != nil {
			return errorOrOperatorResponse(compErr)
		}
		filtered := make([]dispatch.Completion, 0, len(candidates))
		for _, candidate := range candidates {
			if strings.HasPrefix(candidate.Value, filterPrefix) {
				filtered = append(filtered, candidate)
			}
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldCompletions: filtered},
		}, nil
	}

	// A builtin that declares an argument completer answers from the daemon's
	// own state (arg_completion.go). It takes no instance, so it has no value to
	// offer for one.
	if instance != "" {
		if builtin.Complete != nil {
			return emptyResult, nil
		}
	}
	if candidates, ok := d.BuiltinArgCompletions(ctx.Server, builtin.Name, completedArgs, partial); ok {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldCompletions: candidates},
		}, nil
	}
	if len(selectors) > 0 {
		return emptyResult, nil
	}
	return completeFromPluginProvider(ctx, d, d.Registry().ProviderAt(strings.ToLower(builtin.Name)), builtin.Name, completedArgs, partial, instance, instanceTable)
}

func prepareBuiltinArgAuthz(builtin *dispatch.Command, completedArgs []string, partial string, selectors map[string]string) (authzArgs []string, innerLine, filterPrefix string, err error) {
	if !builtin.ArgumentCommandLine {
		return completedArgs, "", partial, nil
	}
	allArgs := make([]string, 0, len(completedArgs)+1)
	allArgs = append(allArgs, completedArgs...)
	allArgs = append(allArgs, partial)
	start, from, end := command.CommandLineArgRange(strings.Fields(builtin.Name), allArgs, builtin.ArgDefs, selectors)
	if start < 0 {
		return completedArgs, "", partial, nil
	}
	innerLine = strings.Join(allArgs[from:end], " ")
	innerAuthz, err := command.ScanInvocationAuthzTokens(innerLine)
	if err != nil {
		return nil, "", "", err
	}
	innerPartial, err := command.IncompleteInvocationWord(innerLine)
	if err != nil {
		return nil, "", "", err
	}
	combined := make([]string, 0, start+len(innerAuthz))
	combined = append(combined, allArgs[:start]...)
	combined = append(combined, innerAuthz...)
	return combined, innerLine, innerPartial, nil
}

func handlePathValueComplete(
	ctx *dispatch.CommandContext,
	d *dispatch.Dispatcher,
	targets []dispatch.PathValueCompletionTarget,
	instance string,
	completedArgs []string,
	partial string,
) (*plugin.Response, error) {
	primary := targets[0]
	if err := validatePathSelectors(primary.Command, primary.Selectors); err != nil {
		return plugin.OperatorErrorResponse(err), err
	}
	if refusal := d.InstanceRefusal(ctx, instance, primary.Command.Name, strings.Join(primary.PrefixWords, " ")); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	instance = dispatch.RunningInstance(ctx, instance, primary.Command.Name)
	if _, refusal := d.InstanceTableOf(ctx, instance, primary.Command.Name); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	completeCtx := cloneContextWithSelectors(ctx, primary.Selectors, instance)
	candidates, compErr := primary.Command.CompleteWithContext(&completeCtx, dispatch.ArgCompletionRequest{
		Leaf:      primary.Leaf,
		Completed: completedArgs,
		Partial:   partial,
	})
	if compErr != nil {
		return errorOrOperatorResponse(compErr)
	}

	authorizer := d.EffectiveAuthorizer(ctx)
	filtered := make([]dispatch.Completion, 0, len(candidates))
	for _, candidate := range candidates {
		if !strings.HasPrefix(candidate.Value, partial) {
			continue
		}
		if authorizer == nil {
			filtered = append(filtered, candidate)
			continue
		}
		allowed, supported := pathValueCandidateAuthorized(authorizer, ctx.Username, targets, instance, candidate.Value)
		// refuse-by-default: guards handleArgComplete -- an authorizer that cannot project a local scope leaves no path-value candidate without calling remote servers.
		if !supported {
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data:   plugin.Map{fieldCompletions: []dispatch.Completion{}},
			}, nil
		}
		if allowed {
			filtered = append(filtered, candidate)
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldCompletions: filtered},
	}, nil
}

func pathValueCandidateAuthorized(
	authorizer aaa.Authorizer,
	username string,
	targets []dispatch.PathValueCompletionTarget,
	instance string,
	candidate string,
) (allowed, supported bool) {
	for _, target := range targets {
		fullWords := make([]string, 0, len(target.PrefixWords)+1+len(target.SuffixWords))
		fullWords = append(fullWords, target.PrefixWords...)
		fullWords = append(fullWords, candidate)
		fullWords = append(fullWords, target.SuffixWords...)
		ok, sup := aaa.AuthorizeLocalScope(authorizer, username, fullWords[0], fullWords[1:], target.Command.ReadOnly)
		if !sup {
			return false, false
		}
		if !ok {
			continue
		}
		if instance != "" {
			if aaa.DeniesFullLine(authorizer, username, fullWords, command.WithInstance(fullWords, instance), target.Command.ReadOnly) {
				continue
			}
		}
		return true, true
	}
	return false, true
}

func handlePluginOnlyArgComplete(
	ctx *dispatch.CommandContext,
	d *dispatch.Dispatcher,
	cmdName string,
	completedArgs []string,
	partial string,
) (*plugin.Response, error) {
	cmdName, instance := dispatch.SplitInstanceName(cmdName)
	cmdName = d.CommandSpelling(cmdName)
	fullName := dispatch.InstanceCommandName(cmdName, instance)
	if !d.IsAuthorizedCommandArgs(ctx, fullName, completedArgs, "*", false) {
		refusal := opererr.Wrap(dispatch.ErrUnauthorized,
			"argument completion is not permitted for "+fullName,
			"your session cannot access this command's runtime values",
			"show authz",
		)
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	if refusal := d.InstanceRefusal(ctx, instance, cmdName, cmdName); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	instance = dispatch.RunningInstance(ctx, instance, cmdName)
	instanceTable, refusal := d.InstanceTableOf(ctx, instance, cmdName)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	return completeFromPluginProvider(ctx, d, d.Registry().Lookup(cmdName), cmdName, completedArgs, partial, instance, instanceTable)
}

func completeFromPluginProvider(
	ctx *dispatch.CommandContext,
	d *dispatch.Dispatcher,
	cmd *dispatch.RegisteredCommand,
	cmdName string,
	completedArgs []string,
	partial string,
	instance string,
	instanceTable uint32,
) (*plugin.Response, error) {
	emptyResult := &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldCompletions: []dispatch.Completion{}},
	}
	if cmd == nil {
		return emptyResult, nil
	}
	if !cmd.Completable {
		return emptyResult, nil
	}

	// Route completion request to process
	proc := cmd.Process
	if proc == nil {
		unavailable := opererr.New("argument completion has no process for "+cmdName, "the plugin's runtime values are unavailable", dispatch.ShowSubsystemListFix)
		return plugin.OperatorErrorResponse(unavailable), unavailable
	}
	if !proc.Running() {
		note, fix := dispatch.PluginRepair(ctx, proc.Name())
		unavailable := opererr.New("argument completion's plugin is stopped: "+proc.Name(), "the plugin's runtime values are unavailable"+note, fix)
		return plugin.OperatorErrorResponse(unavailable), unavailable
	}

	// Create response channel
	respCh := make(chan *plugin.Response, 1)

	// Add pending request with completion timeout
	serial := d.Pending().Add(&dispatch.PendingRequest{
		Command:  cmd.Name,
		Process:  proc,
		Timeout:  dispatch.CompletionTimeout,
		RespChan: respCh,
	})

	if serial == "" {
		unavailable := opererr.New("argument completion could not start for "+cmdName, "the daemon cannot admit another request", dispatch.ShowSubsystemListFix)
		return plugin.OperatorErrorResponse(unavailable), unavailable
	}

	// Send completion request via RPC
	conn := proc.Conn()
	completion := emptyResult
	var queryErr error
	if conn != nil {
		rpcCtx, cancel := context.WithTimeout(ctx.Context(), dispatch.CompletionTimeout)
		defer cancel()
		input := &rpc.ExecuteCommandInput{Serial: serial, Command: cmd.Name, Args: completedArgs, Peer: partial, Instance: instance, InstanceTable: instanceTable}
		rpcOut, rpcErr := conn.SendExecuteCommand(rpcCtx, input)
		switch {
		case rpcErr != nil:
			queryErr = rpcErr
		case rpcOut != nil && rpcOut.Status == plugin.StatusError:
			completion = &plugin.Response{Status: plugin.StatusError, Error: string(rpcOut.Data)}
		case rpcOut != nil:
			completion = &plugin.Response{Status: rpcOut.Status, Data: plugin.RawJSON(rpcOut.Data)}
		}
	} else {
		note, fix := dispatch.PluginRepair(ctx, proc.Name())
		queryErr = opererr.New("argument completion's plugin has no connection: "+proc.Name(), "the plugin's runtime values are unavailable"+note, fix)
	}

	if err := d.Pending().Complete(serial, completion); err != nil {
		slog.Warn("plugin completion: answer not delivered",
			"command", cmd.Name, "serial", serial, "error", err,
			"code", dispatch.CodeDoctorPluginAnswerUndelivered)
		// deliver raised an answer the caller did not take; a serial the timeout
		// already removed reached no raise.
		if !errors.Is(err, dispatch.ErrPendingUndeliverable) {
			raiseServerEvent(dispatch.CodeDoctorPluginAnswerUndelivered, cmd.Name, "plugin completion: answer not delivered: "+err.Error())
		}
	}

	// The pending request holds respCh, so the answer is already in it: the one
	// Complete just delivered, or the timeout error that removed the request
	// before it. A completion is best-effort, so a request that left nothing
	// behind answers empty rather than waiting for a write nobody will make.
	select {
	case resp := <-respCh:
		return resp, queryErr
	default:
		return emptyResult, queryErr
	}
}

func validatePathSelectors(cmd *dispatch.Command, selectors map[string]string) *opererr.Error {
	if cmd == nil {
		return nil
	}
	if len(selectors) == 0 {
		return nil
	}
	for i := range cmd.ArgDefs {
		value, bound := selectorValueFold(selectors, cmd.ArgDefs[i].Name())
		if !bound {
			continue
		}
		if err := command.ValidateArgString(value, &cmd.ArgDefs[i]); err != nil {
			return opererr.Wrap(err,
				"invalid argument "+cmd.ArgDefs[i].Name()+" for "+cmd.Name,
				"the value typed inside the command path does not satisfy the command's model",
				cmd.Name,
			)
		}
	}
	return nil
}

func selectorValueFold(selectors map[string]string, name string) (string, bool) {
	if value, ok := selectors[name]; ok {
		return value, true
	}
	return valueOrMissing(selectors, strings.ToLower(name))
}

func valueOrMissing(m map[string]string, key string) (string, bool) {
	v, ok := m[key]
	return v, ok
}

func cloneContextWithSelectors(ctx *dispatch.CommandContext, selectors map[string]string, instance string) dispatch.CommandContext {
	cloned := *ctx
	cloned.Instance = instance
	if len(selectors) == 0 {
		cloned.Selectors = nil
		return cloned
	}
	cloned.Selectors = make(map[string]string, len(selectors))
	for k, v := range selectors {
		cloned.Selectors[strings.ToLower(k)] = v
	}
	if peer, ok := cloned.Selectors[dispatch.SelectorLeaf]; ok {
		cloned.Peer = peer
	}
	return cloned
}

func errorOrOperatorResponse(err error) (*plugin.Response, error) {
	if opErr, isOp := errors.AsType[*opererr.Error](err); isOp {
		return plugin.OperatorErrorResponse(opErr), opErr
	}
	return &plugin.Response{
		Status: plugin.StatusError,
		Error:  err.Error(),
	}, err
}
