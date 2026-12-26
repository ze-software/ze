// Design: docs/architecture/api/commands.md — command discovery handlers

package cmd

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
)

const (
	// keyAnswerShape, keyColumnOrders and keyAddressFields are the response
	// payload keys describing what a command's ANSWER holds. They are spelled
	// exactly as `ze help command '|' json` spells them (cmd/ze/help_command.go,
	// commandEntry), so one reader parses either surface.
	keyAnswerShape   = "answer-shape"
	keyColumnOrders  = "column-orders"
	keyAddressFields = "address-fields"
	// keyPipeOperations is the key of the one list of what may follow a pipe,
	// spelled as `ze help command '|' json` spells it.
	keyPipeOperations = "pipe-operations"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-meta:bgp-help", Handler: handleBgpHelp},
		plugindispatch.RPCRegistration{WireMethod: "ze-meta:bgp-command-help", Handler: handleBgpCommandHelp},
		plugindispatch.RPCRegistration{WireMethod: "ze-meta:bgp-command-complete", Handler: handleBgpCommandComplete},
		plugindispatch.RPCRegistration{WireMethod: "ze-meta:bgp-event-list", Handler: handleBgpEventList},
		plugindispatch.RPCRegistration{WireMethod: "ze-meta:event-monitor", Handler: plugindispatch.StreamingOnlyRPC},
	)
	// The help answer is one record about one command, whose lists vary with
	// the command asked about; without the declaration `| count` would count
	// the pipe operations of a record that holds one list.
	command.RegisterShape([]string{cmdShowCommandHelp}, command.ShapeDoc)
	command.RegisterShape([]string{cmdShowCommandComplete}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowCommandComplete}, command.ColumnOrder{"value", "short-help"})
	command.RegisterShape([]string{cmdShowEventList}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowEventList}, command.ColumnOrder{"events"})
}

const (
	// cmdShowCommandHelp is the command path of ze-meta:bgp-command-help.
	cmdShowCommandHelp = "show command help"
	// leafCommandPath is the rest-of-line leaf show command help binds the
	// looked-up command to (ze-command-meta-cmd.yang).
	leafCommandPath = "path"
	// cmdShowCommandComplete is the command path of ze-meta:bgp-command-complete.
	cmdShowCommandComplete = "show command complete"
	// cmdShowEventList is the command path of ze-meta:bgp-event-list.
	cmdShowEventList = "show event list"
)

func bgpEventTypes() []string {
	names := events.ValidEventNames(bgpevents.Namespace)
	if names == "" {
		return nil
	}
	return strings.Split(names, ", ")
}

func handleBgpHelp(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return pluginserver.HelpResponse(ctx)
}

func handleBgpCommandHelp(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return pluginserver.CommandHelpResponse(ctx, validated, leafCommandPath)
}

type commandHelpText = pluginserver.CommandHelpText

func commandHelp(cmd commandHelpText) *plugin.Response {
	return pluginserver.BuildCommandHelp(cmd)
}

func handleBgpCommandComplete(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return pluginserver.CommandCompleteResponse(ctx, validated)
}

func handleBgpEventList(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"events": bgpEventTypes(),
		},
	}, nil
}
