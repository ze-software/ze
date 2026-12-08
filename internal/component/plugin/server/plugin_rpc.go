// Design: docs/architecture/api/process-protocol.md — plugin process management
// Overview: register.go — RPC registration hub

package server

import (
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// cmdPluginCommandList is the command that lists every plugin command, the fix
// an unknown plugin command name points the operator at.
const cmdPluginCommandList = "plugin command list"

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
	// Answer-shape and pipe-operation payload keys, spelled identically to
	// `ze help command --json` so every command-help caller reads one shape.
	fieldAnswerShape    = "answer-shape"
	fieldColumnOrders   = "column-orders"
	fieldAddressFields  = "address-fields"
	fieldPipeOperations = "pipe-operations"
	fieldFailures       = "failures"
	fieldExamples       = "examples"
)

func init() {
	RegisterRPCs(
		RPCRegistration{WireMethod: "ze-plugin:help", Handler: handlePluginHelp},
		RPCRegistration{WireMethod: "ze-plugin:command-list", Handler: handlePluginCommandList},
		RPCRegistration{WireMethod: "ze-plugin:command-help", Handler: handlePluginCommandHelp},
		RPCRegistration{WireMethod: "ze-plugin:command-complete", Handler: handlePluginCommandComplete},
	)
}

// handlePluginHelp returns list of plugin subcommands.
func handlePluginHelp(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"subcommands": []string{"session", fieldCommand},
		},
	}, nil
}

// handlePluginCommandList returns plugin-registered commands (not builtins).
func handlePluginCommandList(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	var commands []map[string]any

	if ctx.Dispatcher() != nil {
		for _, cmd := range ctx.Dispatcher().Registry().All() {
			commands = append(commands, map[string]any{
				"name":         cmd.Name,
				fieldShortHelp: cmd.ShortHelp,
			})
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCommands: commands,
		},
	}, nil
}

// handlePluginCommandHelp returns details for a plugin-registered command.
func handlePluginCommandHelp(ctx *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	args = ctx.ArgsOrSelector(args, leafName)
	if len(args) < 1 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: plugin command help name \"<name>\"",
		}, errMissingCommandName
	}

	name := args[0]

	if ctx.Dispatcher() != nil {
		if cmd := ctx.Dispatcher().Registry().Lookup(name); cmd != nil {
			return BuildCommandHelp(CommandHelpText{
				Name:        cmd.Name,
				ShortHelp:   cmd.ShortHelp,
				Description: cmd.Description,
				Source:      cmd.Process.Name(),
				Args:        cmd.Args,
				Timeout:     cmd.Timeout.String(),
			}), nil
		}
	}

	var problem textbuf.Buffer
	problem.Str("unknown plugin command: ").Str(name)
	refusal := opererr.New(problem.String(),
		"No plugin registered a command with this name, so the daemon has no help to show for it.",
		cmdPluginCommandList)
	return plugin.OperatorErrorResponse(refusal), refusal
}

// handlePluginCommandComplete returns completions for plugin commands.
func handlePluginCommandComplete(ctx *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	args = ctx.ArgsOrSelector(args, leafPartial)
	if len(args) < 1 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: plugin command complete partial \"<partial>\"",
		}, errMissingPartialInput
	}

	partial := args[0]
	var completions []Completion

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
