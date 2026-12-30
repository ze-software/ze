// Design: docs/architecture/api/commands.md -- a registered plugin command that got no answer
// Related: command.go -- routeToProcessWithEvents, the route that meets these failures
// Related: command_answer.go -- documentPluginResponse, which reads a bounded answer
// Related: plugin_command_absence.go -- the refusals of a command no running plugin registered, and the fixes both use

package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// onlyThePluginAnswersWhy says why a stopped plugin leaves its command without
// an answer.
const onlyThePluginAnswersWhy = "only the running plugin answers a command it registered"

// A plugin session that connected by itself (HandleAdHocPluginSession) is not
// a configured plugin: request plugin restart refuses its name
// (pluginRestartRefusal), and show system subsystem list does not list it.
const (
	ownSessionNote = ". The configuration does not start this plugin, so ze cannot restart it"
	ownSessionFix  = "start the plugin program again, so that it opens a new session"
	// listCommandOwnersFix names the plugin that serves each command, a
	// session that connected by itself included, for as long as it is
	// connected.
	listCommandOwnersFix = `ze cli -c "system command list verbose"`
)

// errCommandOwnerReplaced is the drain failure of a command whose process
// ended while another process took the command over. It wraps
// ErrPluginProcessNotRunning, which callers branch on.
var errCommandOwnerReplaced = fmt.Errorf("another process serves the command now: %w", ErrPluginProcessNotRunning)

// startedByConfiguration reports whether ze can restart the plugin endpoint:
// only a configured plugin can be (pluginRestartRefusal). With no server in
// ctx nobody can tell, and the answer is true: the restart then names the
// plugin, and refuses with its own fix when no such plugin is configured.
func startedByConfiguration(ctx *CommandContext, endpoint string) bool {
	if ctx == nil {
		return true
	}
	if ctx.Server == nil {
		return true
	}
	pm := ctx.Server.ProcessManager()
	if pm == nil {
		return false // ze started no plugin, so this one connected by itself
	}
	return slices.Contains(pm.ConfiguredNames(), endpoint)
}

// pluginRepair answers what makes the plugin endpoint answer again: the fix,
// and the note the reason of the refusal ends with to explain it.
func PluginRepair(ctx *CommandContext, endpoint string) (note, fix string) {
	if startedByConfiguration(ctx, endpoint) {
		return "", restartPluginFix(endpoint)
	}
	return ownSessionNote, ownSessionFix
}

// stoppedPluginRefusal is the refusal of cmd, a command its plugin registered,
// when no process of that plugin runs. It wraps ErrPluginProcessNotRunning,
// which callers branch on.
func stoppedPluginRefusal(ctx *CommandContext, cmd *RegisteredCommand) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("the command ").Quoted(cmd.Name).Str(" was not run: ")
	if cmd.Process == nil {
		// The registration names no process, so ze cannot say which plugin to
		// restart. The list names each plugin and whether it runs.
		problem.Str("no plugin process serves it")
		return opererr.Wrap(ErrPluginProcessNotRunning, problem.String(), onlyThePluginAnswersWhy, ShowSubsystemListFix)
	}
	endpoint := cmd.Process.Name()
	problem.Str("plugin ").Quoted(endpoint).Str(" serves it and is not running")
	note, fix := PluginRepair(ctx, endpoint)
	return opererr.Wrap(ErrPluginProcessNotRunning, problem.String(), onlyThePluginAnswersWhy+note, fix)
}

// closedConnectionRefusal is the refusal of command, which the running plugin
// endpoint serves, when ze holds no connection to that plugin. It wraps
// ErrPluginConnectionClosed, which callers branch on.
func closedConnectionRefusal(ctx *CommandContext, command, endpoint string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("the command ").Quoted(command).Str(" was not run: the connection to plugin ").Quoted(endpoint).
		Str(", which serves it, is closed")
	note, fix := PluginRepair(ctx, endpoint)
	return opererr.Wrap(ErrPluginConnectionClosed, problem.String(),
		"ze sends a command to its plugin over that connection, and the plugin opens a new one when it starts"+note, fix)
}

// undrainedCommandRefusal is the refusal of cmd when the events queued for its
// plugin were not applied, so the command was not sent. err is what
// drainCommandEvents answered, and is the cause. A plugin that stopped or lost
// its connection meanwhile gets the refusal it gets when it was down before.
func undrainedCommandRefusal(ctx *CommandContext, cmd *RegisteredCommand, err error) *opererr.Error {
	endpoint := cmd.Process.Name()
	replaced := errors.Is(err, errCommandOwnerReplaced)
	if !replaced {
		if errors.Is(err, ErrPluginProcessNotRunning) {
			return stoppedPluginRefusal(ctx, cmd)
		}
		if errors.Is(err, ErrPluginConnectionClosed) {
			return closedConnectionRefusal(ctx, cmd.Name, endpoint)
		}
		if errors.Is(err, process.ErrConnectionClosed) {
			// The event queue ended with its plugin. It does not say which of
			// the two ended it, so the process does.
			if cmd.Process.Running() {
				return closedConnectionRefusal(ctx, cmd.Name, endpoint)
			}
			return stoppedPluginRefusal(ctx, cmd)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, process.ErrEventApplicationFailed) {
		var why textbuf.Buffer
		why.Str("The command runs after the events queued for the plugin, and the plugin did not handle them within ").
			Str(cmd.Timeout.String()).Str(", so the command was not sent")
		return opererr.Wrap(err, "Cannot run "+cmd.Name+" on plugin "+endpoint, why.String(), fixShowErrors)
	}
	return opererr.Wrap(err, "Cannot run "+cmd.Name+" on plugin "+endpoint,
		"Queued events were not successfully applied by the same plugin owner, so the command was not sent",
		fixShowErrors)
}

// unansweredCommandResponse is the answer of command when the call to the
// plugin endpoint returned err in place of an answer. callCtx is the context
// the call ran under, cmdCtx the command's own, and bridged says whether the
// plugin runs in this process.
//
// A refusal the plugin's own handler returned is answered in the plugin's
// words, with nothing added (pluginOwnRefusal). Any other err is a failure
// between ze and the plugin, which the plugin could not word: it is answered
// as an operator error.
func unansweredCommandResponse(callCtx context.Context, cmdCtx *CommandContext, command, endpoint string, bridged bool, err error) *plugin.Response {
	if refusal, own := pluginOwnRefusal(bridged, err); own {
		return &plugin.Response{Status: plugin.StatusError, Error: refusal}
	}
	var problem textbuf.Buffer
	if pluginHasNoHandler(err) {
		problem.Str("plugin ").Quoted(endpoint).Str(" registered the command ").Quoted(command).Str(" and cannot run it")
		return plugin.OperatorErrorResponse(opererr.Wrap(err, problem.String(),
			"the plugin sets no handler for the commands ze sends it, which is a defect in the plugin, so the command was not run",
			"contact the maintainer of plugin "+endpoint+" for a corrected build"))
	}
	if callEnded(callCtx, err) {
		// The plugin can still be running the command, so the fix reads its
		// state and does not restart it.
		fix := ShowSubsystemListFix
		if !startedByConfiguration(cmdCtx, endpoint) {
			fix = listCommandOwnersFix
		}
		problem.Str("ze stopped waiting for plugin ").Quoted(endpoint).Str(" to answer the command ").Quoted(command)
		return plugin.OperatorErrorResponse(opererr.Wrap(err, problem.String(),
			"the command reached its deadline or its caller left, and the plugin may still be running it, "+
				"so ze does not know whether the command took effect",
			fix))
	}
	problem.Str("the command ").Quoted(command).Str(" got no answer from plugin ").Quoted(endpoint)
	note, fix := PluginRepair(cmdCtx, endpoint)
	return plugin.OperatorErrorResponse(opererr.Wrap(err, problem.String(),
		"ze could not send the command or read the start of its answer, so it does not know whether the command took effect"+note,
		fix))
}

// pluginOwnRefusal answers the text of err when err is what the plugin's
// command handler returned. own is false when the call failed on its way to
// the plugin or back, or the plugin has no handler.
//
// A plugin on a connection writes its refusal as an error line, which arrives
// as *rpc.RPCCallError: its Message is the handler's text, and the "rpc error"
// label Error() adds is the transport's. A plugin in this process hands its
// error over marked as the handler's (*rpc.CommandHandlerError), because a
// handler's error can wrap the same bridge failures the bridge answers for
// itself. A refusal with no text says nothing to the operator, so it is not
// answered as one.
func pluginOwnRefusal(bridged bool, err error) (refusal string, own bool) {
	if bridged {
		handler, marked := errors.AsType[*rpc.CommandHandlerError](err)
		if !marked {
			return "", false
		}
		refusal = handler.Error()
		return refusal, refusal != ""
	}
	line, refused := errors.AsType[*rpc.RPCCallError](err)
	if !refused {
		return "", false
	}
	if line.Code == rpc.CodeNoHandler {
		return "", false
	}
	return line.Message, line.Message != ""
}

// pluginHasNoHandler reports whether err is the SDK's answer for a plugin that
// set no command handler: an error line of a plugin on a connection, and a
// coded error of one in this process.
func pluginHasNoHandler(err error) bool {
	if line, refused := errors.AsType[*rpc.RPCCallError](err); refused {
		return line.Code == rpc.CodeNoHandler
	}
	coded, isCoded := errors.AsType[*rpc.CodedError](err)
	if !isCoded {
		return false
	}
	return coded.Code == rpc.CodeNoHandler
}

// callEnded reports whether err is the end of ctx itself: its deadline, or the
// caller that left.
func callEnded(ctx context.Context, err error) bool {
	ended := ctx.Err()
	if ended == nil {
		return false
	}
	return errors.Is(err, ended)
}

// unreadableAnswerRefusal is the operator error of an answer the plugin
// endpoint gave to command and ze could not read, because the answer breaks
// the format every plugin answers in. It also logs the cause and raises it on
// the report bus, where its fix, show errors, finds it.
func unreadableAnswerRefusal(command, endpoint string, cause error) *opererr.Error {
	logger().Warn("plugin answer cannot be read",
		"command", command, "plugin", endpoint, "error", cause,
		"code", CodeDoctorPluginAnswerUndelivered)
	var event textbuf.Buffer
	event.Str("the answer of plugin ").Str(endpoint).Str(" cannot be read: ").Err(cause)
	raiseDispatchEvent(CodeDoctorPluginAnswerUndelivered, command, event.String())

	var problem textbuf.Buffer
	problem.Str("ze cannot read the answer of plugin ").Quoted(endpoint).Str(" to the command ").Quoted(command)
	return opererr.Wrap(cause, problem.String(),
		"the answer breaks the format every plugin answers in, so ze does not show it, and the command may have taken effect",
		fixShowErrors)
}
