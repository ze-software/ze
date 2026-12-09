// Design: docs/architecture/bgp/filter-irr.md -- YANG command forwarding for IRR filter plugin.
// Owned by bgp-filter-irr so removing the plugin removes these command nodes.

package filter_irr

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowIRR      = "show bgp irr"
	cmdShowIRRCheck = "show bgp irr check"
	columnASN       = "asn"
)

var (
	irrEntryColumns = []string{
		columnASN, "as-set", "status", "error",
		"ipv4-count", "ipv6-count", "server", "generation", "checked-at", "refreshed-at", "peers",
	}
	irrCheckColumns = []string{"prefix", columnASN, "accepted", "matched-entry"}
)

func init() {
	registerIRRShapes()

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod:    "ze-bgp:show-irr-status",
			Handler:       forwardShowIRR,
			PluginCommand: cmdShowIRR,
		},
		pluginserver.RPCRegistration{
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
	command.RegisterChildBoundary(cmdShowIRR, nil)
	command.RegisterShape([]string{cmdShowIRR}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowIRR}, command.ColumnOrder(irrEntryColumns))

	command.RegisterShape([]string{cmdShowIRRCheck}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowIRRCheck}, command.ColumnOrder(irrCheckColumns))

	// Neither command declares an address field: "peers" is an array inside an
	// entry row, and "prefix" is a CIDR prefix rather than a bare IP address.
	command.RegisterAddressFields([]string{cmdShowIRR, cmdShowIRRCheck})
}

func forwardShowIRR(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) > 0 {
		return plugin.OperatorErrorResponse(refuseIRRPositionalArgs(args)), nil
	}
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowIRR, nil, ctx.PeerSelector())
}

func forwardShowIRRCheck(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowIRRCheck, args, ctx.PeerSelector())
}

func refuseIRRPositionalArgs(args []string) *opererr.Error {
	if strings.EqualFold(args[0], "prefix") {
		fix := "show bgp irr | get prefixes | limit peer <peer>"
		if len(args) > 1 && args[1] != "" {
			fix = "show bgp irr | get prefixes | limit peer " + args[1]
		}
		return opererr.New(
			`"show bgp irr prefix" is retired`,
			"IRR prefix list queries moved onto show bgp irr with | get prefixes (or | prefixes) and | limit peer / | limit asn",
			fix,
		)
	}
	return opererr.New(
		"show bgp irr does not accept positional arguments",
		"narrow IRR entries or prefix lists with | limit asn <asn> or | limit peer <sel>, or use | prefixes",
		"show bgp irr | limit peer <peer>",
	)
}
