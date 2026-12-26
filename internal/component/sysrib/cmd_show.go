// Design: docs/architecture/api/commands.md -- system RIB show proxy handlers
// Related: register.go -- registers these proxies beside the plugin's command declarations
// Related: show_rib_children.go -- what show rib rpf and show rib nexthop answer
//
// Owned by the system RIB plugin, so removing it removes the show rib, show rib
// rpf and show rib nexthop command nodes (yang/ze-sysrib-cmd.yang), these
// proxies and the handlers together (ai/rules/plugins.md).

package sysrib

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// The commands the system RIB serves, each the path of its node. show rib rpf
// and show rib nexthop are children of show rib behind its child boundary, so
// neither inherits show rib's `| limit` keys or views.
const (
	cmdShowRIB        = "show rib"
	cmdShowRIBRPF     = "show rib rpf"
	cmdShowRIBNexthop = "show rib nexthop"
)

// showCommandRPCs answers the builtins that serve the system RIB's show
// command nodes by forwarding to the plugin process. show rib and show rib
// nexthop declare no leaf, so the dispatcher refuses every word typed after
// them, except the one word show rib takes, a view it registers or the value
// of its default selector (its first accepting `| limit` key,
// show_rib_pipes.go), which it rewrites into a pipe operation and hands on.
// show rib rpf declares its two keyword leaves, family and address, which the
// dispatcher judges against their YANG types before the proxy forwards them.
func showCommandRPCs() []plugindispatch.RPCRegistration {
	return []plugindispatch.RPCRegistration{
		{WireMethod: "ze-sysrib:show-rib", Handler: forwardShowRIB, PluginCommand: cmdShowRIB},
		{WireMethod: "ze-sysrib:show-rib-rpf", Handler: forwardShowRIBRPF, PluginCommand: cmdShowRIBRPF},
		{WireMethod: "ze-sysrib:show-rib-nexthop", Handler: forwardShow(cmdShowRIBNexthop), PluginCommand: cmdShowRIBNexthop},
	}
}

// forwardShow answers the proxy handler of one system RIB show command: it
// forwards no word, and the declared operations travel with the context
// (CommandContext.PipeOperations).
func forwardShow(name string) plugindispatch.Handler {
	return func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return forwardShowWords(ctx, name, nil)
	}
}

// forwardShowRIB forwards show rib with its declared operations. It names the
// table of `| limit table` by its number (ribrows.NumberedTable): the system RIB
// reads no name of a table, a row of another table than the main one has a
// number alone, and a forked system RIB holds no names at all. So the name lists
// the table that `| limit table-id` lists, and `show network instance <name>
// rib` refuses the name of another table as it refuses its number.
func forwardShowRIB(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return forwardShow(cmdShowRIB)(ctx, validated)
	}
	operations := ctx.PipeOperations()
	for i := range operations {
		args, err := ribrows.NumberedTable(operations[i].Name, operations[i].Args)
		if err != nil {
			return nil, err
		}
		operations[i].Args = args
	}
	return d.ForwardToPluginWithPipe(ctx, cmdShowRIB, nil, operations, ctx.PeerSelector())
}

// forwardShowRIBRPF forwards show rib rpf with its two leaves, keyword before
// value, in the order the plugin reads them (rpfArgs).
func forwardShowRIBRPF(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	familyName, hasFamily := validated.Value(rpfLeafFamily)
	// refuse-by-default: guards forwardShowRIBRPF -- the family leaf is mandatory in the YANG node, so a line without it reached the proxy unjudged.
	if !hasFamily {
		fault := rpfUnjudged("the family leaf is missing")
		return plugin.OperatorErrorResponse(fault), fault
	}
	address, hasAddress := validated.Value(rpfLeafAddress)
	// refuse-by-default: guards forwardShowRIBRPF -- the address leaf is mandatory in the YANG node, so a line without it reached the proxy unjudged.
	if !hasAddress {
		fault := rpfUnjudged("the address leaf is missing")
		return plugin.OperatorErrorResponse(fault), fault
	}
	return forwardShowWords(ctx, cmdShowRIBRPF, []string{rpfLeafFamily, familyName, rpfLeafAddress, address})
}

// forwardShowWords forwards one system RIB show command with the words its
// plugin handler reads.
func forwardShowWords(ctx *plugindispatch.CommandContext, name string, words []string) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			name+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running system RIB plugin.",
			"ze "+strings.Join(append([]string{name}, words...), " "),
		)), nil
	}
	return d.ForwardToPlugin(ctx, name, words, ctx.PeerSelector())
}
