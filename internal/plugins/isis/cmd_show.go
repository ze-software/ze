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
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Plugin command names -- used in both RPCRegistration.PluginCommand and
// forwardToISIS so the two cannot diverge. They match the CommandDecl names the
// IS-IS engine registers in runISISEngine's sdk.Registration.
const (
	cmdShowISIS       = "show isis"
	cmdShowNeighbor   = "show isis neighbor"
	cmdShowDatabase   = "show isis database"
	cmdShowInterface  = "show isis interface"
	cmdShowHostname   = "show isis hostname"
	cmdShowSPFLog     = "show isis spf-log"
	cmdClearAdjacency = "clear isis adjacency all"
	cmdClearCounters  = "clear isis counters"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:show-isis", Handler: forwardShowISIS, PluginCommand: cmdShowISIS},
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:show-neighbor", Handler: forwardShowNeighbor, PluginCommand: cmdShowNeighbor},
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:show-database", Handler: forwardShowDatabase, PluginCommand: cmdShowDatabase},
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:show-interface", Handler: forwardShowInterface, PluginCommand: cmdShowInterface},
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:show-hostname", Handler: forwardShowHostname, PluginCommand: cmdShowHostname},
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:show-spf-log", Handler: forwardShowSPFLog, PluginCommand: cmdShowSPFLog},
		// The hidden command `show rib isis` is forwarded to (show_rib_provider.go).
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:show-rib", Handler: forwardShowRIBProvider, PluginCommand: cmdShowRIBProvider},
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:clear-adjacency", Handler: forwardClearAdjacency, PluginCommand: cmdClearAdjacency},
		plugindispatch.RPCRegistration{WireMethod: "ze-isis:clear-counters", Handler: forwardClearCounters, PluginCommand: cmdClearCounters},
	)
}

// Each proxy below reads no word typed after its command: no `show isis*` or
// `clear isis*` command declares a leaf, so the dispatcher rewrites a lone view
// word, or a declared default selector's value, into its pipe
// stage, and refuses every other word before the proxy runs. The pipe operations reach
// the engine through ForwardToPlugin.

func forwardShowISIS(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowISIS)
}

func forwardShowNeighbor(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowNeighbor)
}

func forwardShowDatabase(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowDatabase)
}

func forwardShowInterface(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowInterface)
}

func forwardShowHostname(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowHostname)
}

func forwardShowSPFLog(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowSPFLog)
}

// forwardShowRIBProvider is reached only by the dispatcher's provider
// forwarding of a `show rib` line that selects isis, which hands it the
// line's operations; typed directly, the dispatcher refuses it first.
func forwardShowRIBProvider(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdShowRIBProvider)
}

func forwardClearAdjacency(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdClearAdjacency)
}

func forwardClearCounters(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToISIS(ctx, cmdClearCounters)
}

// forwardToISIS routes a fixed plugin command to the IS-IS engine. The proxied
// commands take no argument (narrowing and detail expansion live in pipe
// operations, carried automatically by ForwardToPlugin), so no word is sent.
func forwardToISIS(ctx *plugindispatch.CommandContext, cmd string) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"IS-IS command dispatcher unavailable",
			"the daemon command dispatcher is not wired in this context",
			"ze show status",
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmd, nil, ctx.PeerSelector())
}
