// Design: docs/architecture/api/commands.md -- the dispatcher forwards a line that selects a protocol provider to the provider's hidden command
// Related: command.go -- dispatchLine, which authorizes the line as read, then forwards it or refuses a typed hidden command
// Related: plugin_command_absence.go -- forwardRefusal, the answer when nothing holds the hidden command

package dispatch

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The words of the pipe stage by which a line selects a protocol provider,
// `| limit protocol <p>`, as the line reader reads that stage
// (command.isProtocolStage). They are copied here because the command package
// exports no spelling of them: TestProviderHiddenRPCRefusedWhenTyped
// dispatches the fix hiddenProviderRefusal builds and requires the line
// reader to select the same provider from it, so a change on either side
// turns that test red.
const (
	providerSelectOperation = "limit"
	providerSelectKey       = "protocol"
)

// forwardToProvider answers line, which selects the protocol provider
// protocol on its command (command.DispatchLine.Provider), once dispatchLine
// has authorized the line as read. hidden is the provider's hidden command,
// resolved as a typed line resolves a command: an engine-side RPC handler
// first (Dispatcher.Lookup), then a plugin command (ForwardToPluginWithPipe),
// and a name neither holds answers forwardRefusal's operator error. Either
// receives the line's declared operations in typed order, less the stage that
// selected the provider.
//
// It never calls Dispatch: the line is not read, authorized or
// provider-selected a second time, so the operator's authorization is the one
// on the canonical line and the hidden command's path never meets the
// operator's profile.
//
// name is the path of the command the line names. Whichever route answered,
// the finisher the owner of name registered completes the answer
// (finishProviderAnswer, provider_finish.go) before any caller reads it.
// Nothing here names a command or a protocol.
//
// handoff is told whether the provider got the line, for the report of a refusal.
func (d *Dispatcher) forwardToProvider(handoff *lineHandoff, ctx *CommandContext, name, protocol, hidden string, declared []command.PipeOperation) (*plugin.Response, error) {
	resp, err := d.providerAnswer(handoff, ctx, name, protocol, hidden, declared)
	finishProviderAnswer(name, resp, err)
	return resp, err
}

// providerAnswer is the answer of the provider's hidden command as it came,
// from either route of forwardToProvider.
//
// The provider answers in the instance of the line when its hidden command
// declares that it does, and refuses the line otherwise.
func (d *Dispatcher) providerAnswer(handoff *lineHandoff, ctx *CommandContext, name, protocol, hidden string, declared []command.PipeOperation) (*plugin.Response, error) {
	if ctx == nil {
		// The context carries the operations to the hidden command; without
		// one the provider would answer an unnarrowed table with no error.
		return nil, errors.New("a command line that selects a protocol provider needs a command context to carry its operations")
	}
	if ctx.Instance != "" {
		if !command.AnswersInInstance(hidden) {
			var bare textbuf.Buffer
			bare.Str(name).Str(" | ").Str(providerSelectOperation).Byte(' ').Str(providerSelectKey).Byte(' ').Str(protocol)
			// String empties the buffer, so the line is taken once.
			bareLine := bare.String()
			refusal := instanceUnsupported(ctx.Instance, bareLine, bareLine)
			return plugin.OperatorErrorResponse(refusal), refusal
		}
	}
	operations := withoutProviderSelection(declared, protocol)
	ctx.pipeOperations = operations
	builtin := d.Lookup(hidden)
	// A provider that cannot answer is no fault of the line.
	handoff.kind = RefusalUnavailable
	if builtin == nil {
		handoff.started = d.registry.Lookup(hidden) != nil
		resp, err := d.ForwardToPluginWithPipe(ctx, hidden, nil, operations, ctx.PeerSelector())
		if shapeErr := checkOverrideAnswer(hidden, operations, resp, err); shapeErr != nil {
			return plugin.OperatorErrorResponse(shapeErr), shapeErr
		}
		return resp, err
	}
	// The hidden command's own leaves judge its arguments, as dispatchLine
	// judges a builtin's: the forwarding hands it none, so a hidden command
	// that requires one is refused here rather than run without it.
	validated, argErr := command.ValidateCommandArgs(builtin.Name, nil, builtin.ArgDefs, nil)
	if argErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: argErr.Error()}, argErr
	}
	if builtin.Handler == nil {
		handoff.started = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	resp, err := d.invokeHandlerBounded(handoff, ctx, builtin, validated.WithPipeOperations(operations))
	if shapeErr := checkOverrideAnswer(builtin.Name, operations, resp, err); shapeErr != nil {
		return plugin.OperatorErrorResponse(shapeErr), shapeErr
	}
	return resp, err
}

// withoutProviderSelection answers declared without its first
// `| limit protocol <protocol>` stage, the one that selected the provider. The
// stages keep their typed order. A list without that stage is answered whole:
// nothing selected a provider from it, so nothing is taken.
func withoutProviderSelection(declared []command.PipeOperation, protocol string) []command.PipeOperation {
	for i := range declared {
		if !isProviderSelection(declared[i], protocol) {
			continue
		}
		operations := make([]command.PipeOperation, 0, len(declared)-1)
		operations = append(operations, declared[:i]...)
		return append(operations, declared[i+1:]...)
	}
	return declared
}

// isProviderSelection reports whether operation is the stage
// `limit protocol <protocol>`.
func isProviderSelection(operation command.PipeOperation, protocol string) bool {
	if !strings.EqualFold(operation.Name, providerSelectOperation) {
		return false
	}
	if len(operation.Args) != 2 {
		return false
	}
	if !strings.EqualFold(operation.Args[0], providerSelectKey) {
		return false
	}
	return strings.EqualFold(operation.Args[1], protocol)
}

// hiddenProviderRefusal refuses a line whose command, name, is the hidden
// command of a registered protocol provider, unless a plugin process sent it.
// It answers nil for a plugin's dispatch, which reaches any registered
// command, and for a name that is no provider's hidden command. A sender that
// names no process (the operator, or a path that said nothing) is refused: the
// hidden command answers a line that selects its protocol, read and
// authorized as that line, and the refusal's fix is that line.
func hiddenProviderRefusal(ctx *CommandContext, name string) *opererr.Error {
	if ctx != nil {
		if _, sentByProcess := ctx.Sender.Issuer(); sentByProcess {
			return nil
		}
	}
	provider, found := providerOfHiddenCommand(name)
	// refuse-by-default: guards Dispatcher.dispatchLine -- a command that is no provider's hidden command runs as typed, refused by nothing here.
	if !found {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("the command ").Quoted(name).Str(" is the hidden command of the ").Str(provider.Protocol).
		Str(" provider of ").Str(provider.Command).Str(", which is not typed directly")
	var why textbuf.Buffer
	why.Str("it answers only a line that selects the protocol ").Str(provider.Protocol).
		Str(" on ").Str(provider.Command).Str(", and that line is the one authorized and accounted")
	var fix textbuf.Buffer
	fix.Str(provider.Command).Str(" | ").Str(providerSelectOperation).Byte(' ').Str(providerSelectKey).Byte(' ').Str(provider.Protocol)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// providerOfHiddenCommand answers the registered protocol provider whose
// hidden command is name, and false when name is no provider's hidden
// command. Safe for concurrent use.
func providerOfHiddenCommand(name string) (command.ProtocolProvider, bool) {
	key := stage1.CommandPathKey(name)
	for _, provider := range command.ProtocolProviders() {
		if stage1.CommandPathKey(provider.HiddenCommand) == key {
			return provider, true
		}
	}
	return command.ProtocolProvider{}, false
}

// internalOnlyCommandRefusal refuses direct operator execution of an internal
// plugin-only plumbing command registered via command.RegisterInternalOnlyCommand,
// while permitting plugin process dispatches (ctx.Sender.Issuer()) and
// trusted in-process RPC callers (internalRPCIdentity).
func internalOnlyCommandRefusal(ctx *CommandContext, name string) *opererr.Error {
	if ctx != nil {
		if _, sentByProcess := ctx.Sender.Issuer(); sentByProcess {
			return nil
		}
		if ctx.Username == internalRPCIdentity {
			return nil
		}
	}
	fix, found := command.InternalOnlyCommandFix(name)
	// refuse-by-default: guards Dispatcher.dispatchLine -- a command not registered as internal-only runs as typed.
	if !found {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("the command ").Quoted(name).Str(" is an internal plugin command and cannot be run directly")
	return opererr.New(
		problem.String(),
		"it is internal plumbing for cross-plugin and provider forwarding, not an operator command",
		fix,
	)
}
