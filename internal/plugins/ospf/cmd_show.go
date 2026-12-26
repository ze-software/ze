// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- `show ospf ...` under the
// top-level show grammar.
// Related: register.go -- runOSPFEngine registers the matching CommandDecl/PipeDecl sets.
// Related: cmd_pipes.go -- Stage 4 pipe handling and named envelopes.
// Related: yang/ze-ospf-cmd.yang -- the owner command tree binding these wire methods.
//
// The OSPF introspection data lives in the engine plugin process, reachable via the
// commands the component registers ("show ospf neighbor", ...). These builtin RPCs
// are plugin proxies (the LDP/IS-IS model): each declares the plugin command it fronts
// via PluginCommand so the OSPF engine can register the same command name (instead of a
// builtin conflict), and the handler forwards straight to the plugin via
// ForwardToPlugin -- it must NOT re-Dispatch the command string (that would re-match
// this builtin and recurse). The ze-ospf:show-* methods are builtin RPCs under the ospf prefix,
// registered here in Go; ze-ospf-cmd.yang ships the command-tree nodes that bind them.

package ospf

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// Plugin command names -- shared by RPCRegistration.PluginCommand and forwardToOSPF so
// the two cannot diverge. They match the CommandDecl names runOSPFEngine registers.
// 13 OSPFv2 + 9 OSPFv3 = 22 `show ospf*` commands; OSPF's routes are answered by
// `show rib ospf` through the hidden cmdShowRIBProvider (show_rib_provider.go).
const (
	// OSPFv2 (13 commands).
	cmdShowProcess         = "show ospf"
	cmdShowInstance        = "show ospf instance"
	cmdShowGracefulRestart = "show ospf graceful-restart"
	cmdShowSegmentRouting  = "show ospf segment-routing"
	cmdShowNeighbor        = "show ospf neighbor"
	cmdShowInterface       = "show ospf interface"
	cmdShowDatabase        = "show ospf database"
	cmdShowDatabaseRI      = "show ospf database router-information"
	cmdShowTEDatabase      = "show ospf te-database"
	cmdShowVirtualLinks    = "show ospf virtual-links"
	cmdShowBorderRouters   = "show ospf border-routers"
	cmdShowSPF             = "show ospf spf"
	cmdShowLDPSync         = "show ospf ldp-sync"

	// OSPFv3 (9 commands).
	cmdShowIPv6                = "show ospf ipv6"
	cmdShowIPv6Instance        = "show ospf ipv6 instance"
	cmdShowIPv6Interface       = "show ospf ipv6 interface"
	cmdShowIPv6GracefulRestart = "show ospf ipv6 graceful-restart"
	cmdShowIPv6SegmentRouting  = "show ospf ipv6 segment-routing"
	cmdShowIPv6Database        = "show ospf ipv6 database"
	cmdShowIPv6DatabaseRI      = "show ospf ipv6 database router-information"
	cmdShowIPv6Neighbor        = "show ospf ipv6 neighbor"
	cmdShowIPv6SPF             = "show ospf ipv6 spf"

	// Operational clear / request / debug commands.
	cmdClearProcess       = "clear ospf process all"
	cmdClearNeighbor      = "clear ospf neighbor all"
	cmdClearCounters      = "clear ospf counters"
	cmdGRPrepare          = "request ospf graceful-restart"
	cmdDebugInjectOpaque  = "debug ip ospf inject opaque"
	cmdDebugInjectLSA     = "debug ipv6 ospf inject lsa"
	cmdDebugInjectEnable  = "debug ospf inject enable"
	cmdDebugInjectDisable = "debug ospf inject disable"
)

// keywordAddressFamily is the limit key and row identity key every OSPFv3 view uses
// (`| limit address-family <af>`).
const keywordAddressFamily = "address-family"

// The names OSPF uses for one concept across its metric labels, its YANG leaves
// and its CLI keywords. One spelling each, so a metric and the leaf it reports
// on cannot drift apart.
const (
	labelArea            = "area"
	labelDirection       = "direction"
	labelFamily          = "family"
	labelInterface       = "interface"
	labelKind            = "kind"
	labelNetworkInstance = "network_instance"
	labelOpaqueType      = "opaque_type"
	labelReason          = "reason"
	labelScope           = "scope"
	labelState           = "state"
	labelTransitArea     = "transit_area"
)

// dependencyConfigTree is the plugin every OSPF doctor check reads its input from.
const dependencyConfigTree = "config-tree"

// exampleDoctorJSON is the command every OSPF diagnostic code offers first.
const exampleDoctorJSON = "ze doctor '|' json"

func init() {
	// Confine parent subject metadata and pipe declarations so parent pipes never
	// leak to distinct child subjects.
	for _, parent := range []string{
		cmdShowProcess,
		cmdShowIPv6,
		cmdShowDatabase,
		cmdShowIPv6Database,
	} {
		command.RegisterChildBoundary(parent)
	}

	plugindispatch.RegisterRPCs(
		// OSPFv2 show proxies (13).
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ospf", Handler: ospfViewForwarder(cmdShowProcess), PluginCommand: cmdShowProcess},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-instance", Handler: ospfViewForwarder(cmdShowInstance), PluginCommand: cmdShowInstance},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-graceful-restart", Handler: ospfViewForwarder(cmdShowGracefulRestart), PluginCommand: cmdShowGracefulRestart},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-segment-routing", Handler: ospfViewForwarder(cmdShowSegmentRouting), PluginCommand: cmdShowSegmentRouting},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-neighbor", Handler: ospfViewForwarder(cmdShowNeighbor), PluginCommand: cmdShowNeighbor},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-interface", Handler: ospfViewForwarder(cmdShowInterface), PluginCommand: cmdShowInterface},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-database", Handler: ospfViewForwarder(cmdShowDatabase), PluginCommand: cmdShowDatabase},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-database-router-information", Handler: ospfViewForwarder(cmdShowDatabaseRI), PluginCommand: cmdShowDatabaseRI},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-te-database", Handler: ospfViewForwarder(cmdShowTEDatabase), PluginCommand: cmdShowTEDatabase},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-virtual-links", Handler: ospfViewForwarder(cmdShowVirtualLinks), PluginCommand: cmdShowVirtualLinks},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-border-routers", Handler: ospfViewForwarder(cmdShowBorderRouters), PluginCommand: cmdShowBorderRouters},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-spf", Handler: ospfViewForwarder(cmdShowSPF), PluginCommand: cmdShowSPF},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ldp-sync", Handler: ospfViewForwarder(cmdShowLDPSync), PluginCommand: cmdShowLDPSync},

		// OSPFv3 show proxies (9).
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ipv6", Handler: ospfViewForwarder(cmdShowIPv6), PluginCommand: cmdShowIPv6},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ospfv3-instance", Handler: ospfViewForwarder(cmdShowIPv6Instance), PluginCommand: cmdShowIPv6Instance},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ipv6-interface", Handler: ospfViewForwarder(cmdShowIPv6Interface), PluginCommand: cmdShowIPv6Interface},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ipv6-graceful-restart", Handler: ospfViewForwarder(cmdShowIPv6GracefulRestart), PluginCommand: cmdShowIPv6GracefulRestart},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ipv6-segment-routing", Handler: ospfViewForwarder(cmdShowIPv6SegmentRouting), PluginCommand: cmdShowIPv6SegmentRouting},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ospfv3-database", Handler: ospfViewForwarder(cmdShowIPv6Database), PluginCommand: cmdShowIPv6Database},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ospfv3-database-router-information", Handler: ospfViewForwarder(cmdShowIPv6DatabaseRI), PluginCommand: cmdShowIPv6DatabaseRI},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ospfv3-neighbor", Handler: ospfViewForwarder(cmdShowIPv6Neighbor), PluginCommand: cmdShowIPv6Neighbor},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-ospfv3-spf", Handler: ospfViewForwarder(cmdShowIPv6SPF), PluginCommand: cmdShowIPv6SPF},

		// The hidden command `show rib ospf` is forwarded to (show_rib_provider.go).
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:show-rib", Handler: forwardShowRIBProvider, PluginCommand: cmdShowRIBProvider},

		// Operational clear / request proxies.
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:clear-process", Handler: ospfViewForwarder(cmdClearProcess), PluginCommand: cmdClearProcess},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:clear-neighbor", Handler: ospfViewForwarder(cmdClearNeighbor), PluginCommand: cmdClearNeighbor},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:clear-counters", Handler: ospfViewForwarder(cmdClearCounters), PluginCommand: cmdClearCounters},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:graceful-restart-prepare", Handler: ospfViewForwarder(cmdGRPrepare), PluginCommand: cmdGRPrepare},

		// Guarded LSA injection (both families). The inject proxies pass trailing
		// keyword-value tokens through as args; the read-only authz `deny debug`
		// blocks them before dispatch and the engine debug-enablement is the 2nd gate.
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:debug-inject", Handler: forwardOSPFInjectV4, PluginCommand: cmdDebugInjectOpaque},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:debug-ospfv3-inject", Handler: forwardOSPFInjectV6, PluginCommand: cmdDebugInjectLSA},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:debug-inject-enable", Handler: ospfViewForwarder(cmdDebugInjectEnable), PluginCommand: cmdDebugInjectEnable},
		plugindispatch.RPCRegistration{WireMethod: "ze-ospf:debug-inject-disable", Handler: ospfViewForwarder(cmdDebugInjectDisable), PluginCommand: cmdDebugInjectDisable},
	)
}

// forwardOSPFInjectV4 proxies `debug ip ospf inject opaque ...` to the OSPF engine, passing
// the trailing scope/id/type/hex tokens through as args (the inject grammar is variable).
func forwardOSPFInjectV4(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToOSPFArgs(ctx, cmdDebugInjectOpaque, args)
}

// forwardOSPFInjectV6 proxies `debug ipv6 ospf inject lsa ...` to the OSPF engine.
func forwardOSPFInjectV6(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return forwardToOSPFArgs(ctx, cmdDebugInjectLSA, args)
}

// forwardToOSPFArgs proxies a command AND its trailing arguments to the OSPF engine (unlike
// forwardToOSPF, which rejects extra args for the fixed-noun show/clear commands).
func forwardToOSPFArgs(ctx *plugindispatch.CommandContext, cmd string, args []string) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "dispatcher unavailable"}, nil
	}
	return d.ForwardToPlugin(ctx, cmd, args, ctx.PeerSelector())
}

// forwardShowRIBProvider is reached only by the dispatcher's protocol provider
// forwarding of a `show rib` line that selects ospf, which hands it the line's
// operations; typed directly, the dispatcher refuses it first.
func forwardShowRIBProvider(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return forwardToOSPF(ctx, cmdShowRIBProvider, nil)
}

// ospfViewForwarder builds a handler that proxies one fixed OSPF show/clear/request
// command to the OSPF engine. Narrowing and expansion arrive through ctx.PipeOperations().
// A command that declares a default selector reads no positional word: the
// dispatcher has rewritten or refused every word typed after it.
func ospfViewForwarder(pluginCommand string) plugindispatch.Handler {
	if ospfDefaultSelectorCommands[pluginCommand] {
		return func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return forwardToOSPF(ctx, pluginCommand, nil)
		}
	}
	return func(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		return forwardToOSPF(ctx, pluginCommand, validated.Tokens())
	}
}

// forwardToOSPF routes a fixed plugin command to the OSPF engine. Narrowing and detail
// expansion travel in pipes (`| limit`, `| depth`, `| recursive`), so any positional
// arguments are refused with an actionable replacement command.
func forwardToOSPF(ctx *plugindispatch.CommandContext, cmd string, args []string) (*plugin.Response, error) {
	if len(args) > 0 {
		return plugin.OperatorErrorResponse(refuseOSPFArgs(cmd, args)), nil
	}
	d := ctx.Dispatcher()
	if d == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "dispatcher unavailable"}, nil
	}
	return d.ForwardToPlugin(ctx, cmd, args, ctx.PeerSelector())
}
