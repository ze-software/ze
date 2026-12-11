// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- `show isis ...` / `clear isis
// ...` surfaced under the top-level show/clear grammar.
// Related: register.go -- runISISEngine registers the matching CommandDecl set
// Related: show.go -- the engine-side render/clear OnExecuteCommand dispatches to
// Related: yang/ze-isis-cmd.yang -- the owner command tree binding these wire methods
//
// The IS-IS introspection data lives in the engine plugin process, reachable via
// the commands the component registers ("show isis neighbor", ...). These builtin
// RPCs are plugin proxies (the LDP model, internal/plugins/ldp/cmd_show.go):
// each declares the plugin command it fronts via PluginCommand, which lets the
// IS-IS engine register the same command name (instead of being rejected as a
// builtin conflict) and marks the builtin so it does NOT claim the command name
// in the registry. The handler then forwards straight to the plugin process
// through ForwardToPlugin -- it must NOT re-Dispatch the command string, which
// would re-match this same builtin and recurse until the stack overflows. Both
// the show methods (ze-isis:show-*) and the clear actions (ze-isis:clear-*) are
// builtin RPCs under the isis prefix, registered here in Go (no per-component ze-isis-api
// module); the owner command YANG (yang/ze-isis-cmd.yang) ships the command-tree
// nodes that bind them. Owned by the isis component so removing it removes the
// `show isis ...` / `clear isis ...` commands, their schema, and these handlers
// together (ai/rules/plugins.md).

package isis

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Plugin command names -- used in both RPCRegistration.PluginCommand and
// forwardToISIS so the two cannot diverge. They match the CommandDecl names the
// IS-IS engine registers in runISISEngine's sdk.Registration.
const (
	cmdShowISIS       = "show isis"
	cmdShowNeighbor   = "show isis neighbor"
	cmdShowDatabase   = "show isis database"
	cmdShowRoute      = "show isis route"
	cmdShowInterface  = "show isis interface"
	cmdShowHostname   = "show isis hostname"
	cmdShowSPFLog     = "show isis spf-log"
	cmdClearAdjacency = "clear isis adjacency all"
	cmdClearCounters  = "clear isis counters"
)

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-isis:show-isis", Handler: forwardShowISIS, PluginCommand: cmdShowISIS},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:show-neighbor", Handler: forwardShowNeighbor, PluginCommand: cmdShowNeighbor},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:show-database", Handler: forwardShowDatabase, PluginCommand: cmdShowDatabase},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:show-route", Handler: forwardShowRoute, PluginCommand: cmdShowRoute},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:show-interface", Handler: forwardShowInterface, PluginCommand: cmdShowInterface},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:show-hostname", Handler: forwardShowHostname, PluginCommand: cmdShowHostname},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:show-spf-log", Handler: forwardShowSPFLog, PluginCommand: cmdShowSPFLog},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:clear-adjacency", Handler: forwardClearAdjacency, PluginCommand: cmdClearAdjacency},
		pluginserver.RPCRegistration{WireMethod: "ze-isis:clear-counters", Handler: forwardClearCounters, PluginCommand: cmdClearCounters},
	)
}

func forwardShowISIS(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdShowISIS, args)
}

func forwardShowNeighbor(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdShowNeighbor, args)
}

func forwardShowDatabase(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdShowDatabase, args)
}

// forwardShowRoute reads no positional word: `show isis route` declares a
// default selector, so the dispatcher has rewritten the one word typed after
// it into `| limit family <family>`, or refused it, before this runs.
func forwardShowRoute(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowRoute, nil)
}

func forwardShowInterface(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdShowInterface, args)
}

func forwardShowHostname(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdShowHostname, args)
}

func forwardShowSPFLog(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdShowSPFLog, args)
}

func forwardClearAdjacency(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdClearAdjacency, args)
}

func forwardClearCounters(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToISIS(ctx, cmdClearCounters, args)
}

// refuseISISExtraArgs refuses stray positional arguments (including the
// retired `database detail` subcommand) with the exact pipe form as the fix.
// `show isis route` never reaches it: its default selector makes the
// dispatcher judge every word typed after it.
func refuseISISExtraArgs(cmd string, args []string) *opererr.Error {
	if cmd == cmdShowDatabase && strings.EqualFold(args[0], "detail") {
		return opererr.New(
			`unexpected argument "detail"; show isis database detail is retired`,
			"TLV detail expansion moved onto show isis database via | depth 2 or | recursive",
			"ze "+cmdShowDatabase+" | depth 2",
		)
	}
	return opererr.New(
		"unexpected argument; "+cmd+" takes none",
		"this IS-IS command accepts no positional arguments",
		"ze "+cmd,
	)
}

// forwardToISIS routes a fixed plugin command to the IS-IS engine. The proxied
// commands accept no positional arguments (narrowing and detail expansion live
// in pipe operations carried automatically by ForwardToPlugin), so any extra
// args are rejected.
func forwardToISIS(ctx *pluginserver.CommandContext, cmd string, args []string) (*plugin.Response, error) {
	if len(args) > 0 {
		return plugin.OperatorErrorResponse(refuseISISExtraArgs(cmd, args)), nil
	}
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"IS-IS command dispatcher unavailable",
			"the daemon command dispatcher is not wired in this context",
			"ze show status",
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmd, args, ctx.PeerSelector())
}
