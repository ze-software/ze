// Design: docs/architecture/bgp/filter-path-asn.md -- YANG command forwarding for the reject-asn filter
// Detail: command.go -- the answers these two commands forward to
// Related: yang/ze-filter-path-asn-cmd.yang -- the command nodes these wire methods serve
//
// The two `show bgp reject-asn` command nodes, owned by this plugin so
// removing it removes the commands with the handlers and the config schema.
//
// The spec calls this file cmd_path_asn.go. It is named register_command.go
// because the pretool-writeedit gate refuses a Register call inside init()
// outside a file whose name starts with "register", and register.go already
// carries the plugin registration.

package filter_path_asn

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	columnASN  = "asn"
	columnName = "name"

	pipeOpLimit = "limit"
)

func init() {
	registerRejectASNShapes()
	registerRejectASNPipeFilters()

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod:    "ze-bgp:show-reject-asn",
			Handler:       forwardShowRejectASN,
			PluginCommand: cmdShowRejectASN,
		},
		pluginserver.RPCRegistration{
			WireMethod:    "ze-bgp:show-reject-asn-known-transit-free",
			Handler:       forwardShowRejectASNTransitFree,
			PluginCommand: cmdShowRejectASNTransitFree,
		},
	)
}

// registerRejectASNPipeFilters registers `| limit name <name>` on
// `show bgp reject-asn` and installs an empty filter floor on
// `show bgp reject-asn known transit-free` so longest-prefix inheritance does
// not offer `| limit` on the curated-table command.
func registerRejectASNPipeFilters() {
	command.RegisterPipeFilters([]string{cmdShowRejectASN}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow reject-asn listing by list name",
		Argument:    command.ArgText,
		Keys:        []string{columnName},
		KeyKinds:    map[string]string{columnName: command.ValueKindName},
	})
	// One word typed after show bgp reject-asn is the list name: the
	// dispatcher rewrites `show bgp reject-asn transit` into
	// `show bgp reject-asn | limit name transit`, so showRejectASN reads only
	// the pipes. The child `known transit-free` wins its own word.
	command.RegisterDefaultSelector([]string{cmdShowRejectASN}, command.SelectByKey(columnName))
	command.RegisterPipeFilters([]string{cmdShowRejectASNTransitFree})
}

// registerRejectASNShapes declares what each answer holds, so the pipe
// operators it cannot support are refused before it runs and the ones it can are
// published.
//
// The commands are served by the bgp-filter-path-asn plugin PROCESS and
// declared here by an in-core shim, because a declaration is read in the process
// that holds the command registry (filter_irr's registerIRRShapes takes the same
// route for the same reason).
func registerRejectASNShapes() {
	// `show bgp reject-asn` answers one row per configured list, under "lists"
	// (showRejectASN, command.go), or a single list record when narrowed with
	// `| limit name <name>`. Each row carries its own nested entry rows,
	// so two column orders are declared and the renderer applies the one naming
	// the most keys of the record in hand (bestColumnOrder,
	// internal/component/command/pipe_table.go).
	command.RegisterShape([]string{cmdShowRejectASN}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowRejectASN},
		// The list row reads as the answer to "what is this list, and is it
		// doing anything": its name, then the peers that name it, then what it
		// holds. A list attached to no peer is the case the two counts exist
		// for, so they come before the contents.
		command.ColumnOrder{columnName, "import-peers", "export-peers", "entries", "patterns"},
		// The entry row is one ASN: which one, where it is refused, and which
		// network it is. The annotation is last because it is context for a
		// decision the first two columns state.
		command.ColumnOrder{columnASN, "positions", "network"},
	)

	// `show bgp reject-asn known transit-free` answers one document: the curated
	// provenance, the networks, and the block to paste (showKnownTransitFree,
	// command.go). "block" is an array of config LINES and "sources" an array of
	// URLs, so neither is a record a column order can be read against, and a row
	// operator would cut the block in half.
	command.RegisterShape([]string{cmdShowRejectASNTransitFree}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowRejectASNTransitFree},
		command.ColumnOrder{"curated", "sources", "networks", "block"},
		// The network row, for the `| json` consumer and for the table an
		// operator gets by selecting it.
		command.ColumnOrder{columnASN, columnName, "contested"},
	)

	// Neither command carries an address field. `| resolve` and `| origin`
	// decorate a map value that parses as an address (pipe_resolve.go,
	// pipe_origin.go), and every value here is an ASN, a network name, a
	// position word or a config line. Declaring one would publish two operators
	// on an answer neither can change.
	command.RegisterAddressFields([]string{cmdShowRejectASN, cmdShowRejectASNTransitFree})
}

// forwardShowRejectASN forwards `show bgp reject-asn` and any declared
// `| limit name <name>` pipe operation (carried automatically by
// ForwardToPlugin from ctx.PipeOperations()). Stray positional arguments are
// refused with the pipe form as the fix.
func forwardShowRejectASN(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show bgp reject-asn: unexpected positional argument",
			"narrow reject-asn lists through the limit pipe operation",
			fixShowRejectASNPipe,
		)), nil
	}
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowRejectASN, nil, ctx.PeerSelector())
}

func forwardShowRejectASNTransitFree(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowRejectASNTransitFree, args, ctx.PeerSelector())
}
