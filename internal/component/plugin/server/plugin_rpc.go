// Design: docs/architecture/api/process-protocol.md — plugin process management
// Overview: register.go — RPC registration hub

package server

import (
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errMissingCommandName  = errors.New("missing command name")
	errMissingPartialInput = errors.New("missing partial input")
)

// The YANG leaves the command-introspection builtins declare on their -cmd
// containers (ze-system-cmd.yang, ze-plugin-cmd.yang). The dispatcher binds
// the keyword form by these names, and the handlers recover the value by them.
const (
	leafName    = "name"
	leafPartial = "partial"
)

// The JSON keys the plugin and system RPC handlers answer with. One spelling
// for each, so the two handler families cannot drift apart on a rename.
const (
	fieldArgs        = "args"
	fieldCommand     = "command"
	fieldCommands    = "commands"
	fieldCompletions = "completions"
	fieldCount       = "count"
	fieldShortHelp   = "short-help"
	// fieldDescription is the response payload key carrying the long explanation.
	// fieldShortHelp carries the summary beside it, and neither is derived
	// from the other.
	fieldDescription = "description"
	fieldMessage     = "message"
	fieldSource      = "source"
	fieldSubsystems  = "subsystems"
	fieldTimeout     = "timeout"
	fieldUsage       = "usage"
	// Answer-shape and pipe-operation payload keys, spelled identically to
	// `ze help command '|' json` so every command-help caller reads one shape.
	fieldAnswerShape    = "answer-shape"
	fieldColumnOrders   = "column-orders"
	fieldAddressFields  = "address-fields"
	fieldPipeOperations = "pipe-operations"
	fieldFailures       = "failures"
	fieldExamples       = "examples"
)

func init() {
	dispatch.RegisterRPCs(
		dispatch.RPCRegistration{WireMethod: "ze-plugin:help", Handler: handlePluginHelp},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:command-help", Handler: handlePluginCommandHelp},
		dispatch.RPCRegistration{WireMethod: "ze-plugin:command-complete", Handler: handlePluginCommandComplete},
	)
}

// handlePluginHelp returns list of plugin subcommands.
func handlePluginHelp(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"subcommands": []string{"session", fieldCommand},
		},
	}, nil
}

// handlePluginCommandHelp returns details for a plugin-registered command.
func handlePluginCommandHelp(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// Every word of the name, as the model bound the rest-of-line leaf: an
	// unquoted multi-word name is looked up whole, not by its first word.
	name := boundLeafText(ctx, validated, leafName)
	if name == "" {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: plugin command help name \"<name>\"",
		}, errMissingCommandName
	}

	if ctx.Dispatcher() != nil {
		if cmd := ctx.Dispatcher().Registry().Lookup(name); cmd != nil {
			return BuildCommandHelp(CommandHelpText{
				Name:        cmd.Name,
				ShortHelp:   cmd.ShortHelp,
				Description: cmd.Description,
				Source:      cmd.Process.Name(),
				Usage:       ctx.Dispatcher().Registry().UsageLine(cmd.Name),
				Timeout:     cmd.Timeout.String(),
			}), nil
		}
	}

	var problem textbuf.Buffer
	problem.Str("unknown plugin command: ").Str(name)
	refusal := opererr.New(problem.String(),
		"No plugin registered a command with this name, so the daemon has no help to show for it.",
		cmdSystemCommandList)
	return plugin.OperatorErrorResponse(refusal), refusal
}

// handlePluginCommandComplete returns completions for plugin commands.
func handlePluginCommandComplete(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// Every word of the partial line, as the model bound the rest-of-line
	// leaf: an unquoted partial of several words is completed whole. The leaf
	// is mandatory, so a bound empty partial asks for every command.
	partial, bound := boundLeaf(ctx, validated, leafPartial)
	if !bound {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: plugin command complete partial \"<partial>\"",
		}, errMissingPartialInput
	}

	var completions []dispatch.Completion

	if ctx.Dispatcher() != nil {
		completions = ctx.Dispatcher().Registry().Complete(partial)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCompletions: completions,
		},
	}, nil
}
