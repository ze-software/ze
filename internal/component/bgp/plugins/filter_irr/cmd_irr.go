// Design: docs/architecture/bgp/filter-irr.md -- YANG command forwarding for IRR filter plugin.
// Owned by bgp-filter-irr so removing the plugin removes these command nodes.

package filter_irr

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	cmdShowIRR      = "show bgp irr"
	cmdShowIRRCheck = "show bgp irr check"
	columnASN       = "asn"
	columnFilter    = "filter"
)

// The column orders are the ones the producers write (appendIRREntries,
// showIRRCheck): which policy it is, then what it answers, then the detail.
var (
	irrEntryColumns = []string{
		columnASN, columnFilter, irrKeyASSet, "selected-by", "status", "reason", "error",
		"ipv4-count", "ipv6-count", "server", "generation", "checked-at", "refreshed-at", "peers",
	}
	irrCheckColumns = []string{
		"prefix", columnASN, columnFilter, irrKeyASSet, "selected-by", "accepted", "reason", "matched-entry",
	}
)

func init() {
	registerIRRShapes()

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-bgp:show-irr-status",
			Handler:       forwardShowIRR,
			PluginCommand: cmdShowIRR,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-bgp:show-irr-check",
			Handler:       forwardShowIRRCheck,
			PluginCommand: cmdShowIRRCheck,
		},
	)
}

// registerIRRShapes declares what the `show bgp irr` and `show bgp irr check`
// answers hold, matching commandDecls() so offline readers and the running
// daemon agree.
func registerIRRShapes() {
	command.RegisterChildBoundary(cmdShowIRR)
	command.RegisterShape([]string{cmdShowIRR}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowIRR}, command.ColumnOrder(irrEntryColumns))

	command.RegisterShape([]string{cmdShowIRRCheck}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowIRRCheck}, command.ColumnOrder(irrCheckColumns))

	// Neither command declares an address field: "peers" is an array inside an
	// entry row, and "prefix" is a CIDR prefix rather than a bare IP address.
	command.RegisterAddressFields([]string{cmdShowIRR, cmdShowIRRCheck})
	if err := command.RegisterDeclaredCommandDeclarations(commandDecls()); err != nil {
		panic("BUG: bgp-filter-irr: command declarations: " + err.Error())
	}
}

// forwardShowIRR forwards `show bgp irr` to the plugin. It reads no word typed
// after the command: the dispatcher has rewritten one word into
// `| limit peer <word>` or a view, or refused it, before this
// handler runs (commandDecls, DefaultSelector).
func forwardShowIRR(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowIRR, nil, ctx.PeerSelector())
}

func forwardShowIRRCheck(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowIRRCheck, args, ctx.PeerSelector())
}
