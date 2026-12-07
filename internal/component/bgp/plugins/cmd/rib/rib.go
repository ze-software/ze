// Design: docs/architecture/api/commands.md — RIB CLI proxy handlers
// Overview: doc.go — bgp-cmd-rib plugin registration
//
// Package rib registers CLI proxy handlers that forward RIB commands to
// the bgp-rib plugin process. Each handler bridges the compile-time builtin
// RPC path (AllBuiltinRPCs → BuildCommandTree → ze show/run) to the runtime
// plugin command path (CommandRegistry → routeToProcess → bgp-rib SDK).
//
// Without these proxies, RIB commands are only reachable through the
// interactive CLI's plugin dispatch fallback, not through ze show/run.
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Plugin command names — used in both RPCRegistration.PluginCommand and ForwardToPlugin
// to prevent divergence between the two.
const (
	cmdRibStatus                 = "show bgp rib status"
	cmdRibShow                   = "show bgp rib"
	cmdRibBest                   = "show bgp rib best"
	cmdRibBestStatus             = "show bgp rib best status"
	cmdRibClearIn                = "clear bgp rib in"
	cmdRibClearOut               = "clear bgp rib out"
	cmdRibClearOutExcludingOwner = "clear bgp rib out-excluding-owner"
	cmdRibInject                 = "request bgp rib inject"
	cmdRibWithdraw               = "request bgp rib withdraw"
	cmdRibRPF                    = "show bgp rib rpf"
	cmdRibProtocol               = "show bgp rib protocol"
	cmdRibFastpath               = "request bgp rib fastpath"
	// The three META-commands. This package forwards none of them: they are
	// dispatched through the plugin, and they are named here because a
	// declaration resolves by command PATH and these three sit under
	// cmdRibShow.
	cmdRibHelp     = "show bgp rib help"
	cmdRibCommands = "show bgp rib commands"
	cmdRibEvents   = "show bgp rib events"
	// cmdBgpPeerRib is the peer-scoped spelling of cmdRibShow. It forwards to
	// the same plugin command with a selector, so it answers the same rows.
	cmdBgpPeerRib = "show bgp peer rib"
	// cmdFleetSourceBGPRIB is the hidden read-only fleet metric source forwarded
	// to the live bgp-rib plugin process.
	cmdFleetSourceBGPRIB = "show fleet source bgp-rib"
)

// The keys of a route row, as the bgp-rib plugin writes them and as the column
// orders and address-field lists below declare them.
//
// `show bgp rib` and `show bgp peer rib` answer the SAME rows and so declare
// the same eleven columns twice. Naming each key once is what stops the two
// declarations drifting apart: the renderer pairs a declared name with a row
// key by exact spelling (commandRegistry.lookup in
// internal/component/command/column_order.go), so a name that only one of them
// misspells is a column ordered on one command and not the other, with nothing
// reporting it.
//
// The pipe filter names in registerPipeFilters are a different vocabulary and
// stay literal: a filter name is what an OPERATOR types, and `| limit peer`
// reaching the "peer" field is the bgp-rib pipeline's business, not this file's.
const (
	fieldPeer        = "peer"
	fieldDirection   = "direction"
	fieldFamily      = "family"
	fieldPrefix      = "prefix"
	fieldNextHop     = "next-hop"
	fieldPathID      = "path-id"
	fieldASPath      = "as-path"
	fieldOrigin      = "origin"
	fieldLocalPref   = "local-preference"
	fieldMED         = "med"
	fieldCommunities = "community"
)

func init() {
	registerPipeFilters()

	pluginserver.RegisterRPCs(
		// Read-only commands (exposed via "ze show")
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-status", Handler: forwardRibStatus, PluginCommand: cmdRibStatus},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-routes", Handler: forwardRibRoutes, PluginCommand: cmdRibShow},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-rib", Handler: forwardRibRoutes, PluginCommand: cmdRibShow},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-best", Handler: forwardRibBest, PluginCommand: cmdRibBest},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-best-status", Handler: forwardRibBestStatus, PluginCommand: cmdRibBestStatus},
		// Write commands (never under "ze show")
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-clear-in", Handler: forwardRibClearIn, PluginCommand: cmdRibClearIn, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-clear-out", Handler: forwardRibClearOut, PluginCommand: cmdRibClearOut, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-clear-out-excluding-owner", Handler: forwardRibClearOutExcludingOwner, PluginCommand: cmdRibClearOutExcludingOwner},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-inject", Handler: forwardRibInject, PluginCommand: cmdRibInject},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-withdraw", Handler: forwardRibWithdraw, PluginCommand: cmdRibWithdraw},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-rpf", Handler: forwardRibRPF, PluginCommand: cmdRibRPF},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-protocol", Handler: forwardRibProtocol, PluginCommand: cmdRibProtocol},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-fastpath", Handler: forwardRibFastpath, PluginCommand: cmdRibFastpath},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:fleet-source-bgp-rib", Handler: forwardFleetSourceBGPRIB, PluginCommand: cmdFleetSourceBGPRIB},
	)
}

// registerPipeFilters declares the pipe operations each RIB reader runs in the
// bgp-rib plugin. The engine hands them to the reader as its declared list, in
// the order typed (command.ValidatedArgs.PipeOperations); none of them is ever
// a word of the command line, and the argument validator refuses one typed as
// an argument, with the pipe form as its fix (command.RefusePipeOperationWords).
//
// Each reader states its own set, because each reads a different table:
//   - `show bgp rib` and `show bgp peer rib` forward to the same plugin command
//     (forwardRibRoutes), so they declare one set, the scope words included.
//     `show bgp peer rib` inherits nothing: it sits under `show bgp peer`.
//   - `show bgp rib protocol` reads the Adj-RIB-In tables one protocol feeds,
//     which hold received routes only, so it declares no scope word and a
//     scope typed there is refused with its valid set. Without its own set it
//     would inherit the scope words of `show bgp rib` by prefix and accept
//     them to do nothing.
//   - `show bgp rib best` reads best paths, which are received routes too, and
//     declares neither a scope nor covering and exact, which its reader
//     refuses (rib_pipeline_covering.go). It adds reason.
//
// count, first, last and match are overrides of the generic operations of the
// same names: each keeps the generic's argument kind, which RegisterPipeFilters
// refuses otherwise, and its meaning and answer shape.
func registerPipeFilters() {
	command.RegisterPipeFilters([]string{cmdRibShow, cmdBgpPeerRib},
		slices.Concat(ribScopeFilters(), ribAttributeFilters(), ribSourceFilters(), ribRouteReducers(), []command.PipeFilter{
			{Name: "detail", Description: "Show paths for one exact prefix or longest address match", Argument: command.ArgText},
			{Name: "totals", Description: "Count distinct destinations and individual matching paths"},
			{Name: "community-list", Description: "Select routes permitted by a configured community-match list", Argument: command.ArgText},
			{Name: "as-path-list", Description: "Select routes permitted by a configured AS-path list", Argument: command.ArgText},
		})...)
	command.RegisterPipeFilters([]string{cmdRibProtocol},
		slices.Concat(ribAttributeFilters(), ribSourceFilters(), ribRouteReducers())...)
	command.RegisterPipeFilters([]string{cmdRibBest},
		slices.Concat(ribAttributeFilters(), ribBestReducers())...)
	// Scalar-result commands: an EMPTY filter set, not an absent one. Filter
	// lookup is longest-prefix (command.commandMatchesPrefix), so without this
	// they would inherit cmdRibShow's route filters via the "show bgp rib"
	// prefix and offer `| limit`, `| histogram`, `| graph` on output that
	// has no routes to filter. Registering empty overrides that inheritance.
	command.RegisterPipeFilters([]string{cmdRibStatus, cmdRibBestStatus, cmdRibRPF})

	// The three meta-commands answer names, not routes, so they take the same
	// empty declaration for the same reason. ribHelp and ribEventList answer a
	// list of subcommand and event names and ribCommandList one row for each
	// command (internal/component/bgp/plugins/rib/rib_commands.go): not one of
	// them has a peer, a family, a prefix or an AS path to filter on, and each
	// was offering all thirteen route filters through the cmdRibShow prefix.
	//
	// The other three registries take their declaration from the plugin, which
	// declares a shape for each (commandDecls, same package). A pipe filter has
	// no such channel: rpc.CommandDecl carries Shape, Columns and AddressFields
	// and no filter list, so the barrier is written here.
	command.RegisterPipeFilters([]string{cmdRibHelp, cmdRibCommands, cmdRibEvents})

	// `show bgp rib` answers FLAT ROWS: one envelope, one row per route, each
	// row carrying `peer` and `direction` as fields (owner ruling, 2026-08-23).
	// It answered an object keyed by direction and then by peer before, which
	// no row operator could act on: `| peer 10.0.0.1 | direction in` cannot be
	// expressed against two levels of envelope, and that is why the shape
	// changed.
	//
	// The order below is the one an operator reads a route in: whose it is and
	// which way it went, then which route, then what it carries.
	command.RegisterShape([]string{cmdRibShow}, command.ShapeTab)
	command.RegisterColumns([]string{cmdRibShow},
		command.ColumnOrder{
			fieldPeer, fieldDirection, fieldFamily, fieldPrefix,
			fieldNextHop, fieldPathID, fieldASPath, fieldOrigin, fieldLocalPref, fieldMED, fieldCommunities,
		},
	)
	command.RegisterTableColumnValues([]string{cmdRibShow, cmdBgpPeerRib, cmdRibProtocol, cmdRibBest},
		map[string]string{
			fieldASPath: "value", fieldOrigin: "value", fieldLocalPref: "value",
			fieldMED: "value", fieldCommunities: "value", "large-community": "value", "extended-community": "value",
		})
	command.RegisterTableColumnValues([]string{
		cmdRibStatus, cmdRibBestStatus, cmdRibRPF, cmdRibHelp, cmdRibCommands, cmdRibEvents,
	}, nil)

	// The peer address is what `| resolve` and `| origin` act on. Nothing else
	// in the row is declared an address, so neither operator decorates a field
	// by coincidence.
	command.RegisterAddressFields([]string{cmdRibShow}, fieldPeer, fieldNextHop)

	registerRibAnswerShapes()
}

// ribScopeFilters answers scope operations, as scopeKeywords
// (internal/component/bgp/plugins/rib/rib_pipeline.go) resolves them:
// advertised and sent are two spellings of one scope. The reader accepts one
// scope at any position of the declared list and refuses a second.
func ribScopeFilters() []command.PipeFilter {
	return []command.PipeFilter{
		{Name: "received", Description: "Select received routes"},
		{Name: "advertised", Description: "Select advertised routes"},
		{Name: "sent", Description: "Select advertised routes, another spelling of advertised"},
		{Name: "sent-received", Description: "Select received and advertised routes, the default"},
		{Name: "candidates", Description: "Select accepted and locally originated route candidates"},
	}
}

// ribAttributeFilters answers the selections every RIB reader runs over the
// routes it reads: by peer (`| limit peer <sel>`), family, prefix, AS path,
// community, or a match across the route's fields.
func ribAttributeFilters() []command.PipeFilter {
	return []command.PipeFilter{
		{Name: "limit", Description: "Narrow routes by peer selector", Argument: command.ArgText, Keys: []string{fieldPeer}},
		{Name: "family", Description: "Filter by AFI/SAFI", Argument: command.ArgText},
		{Name: "prefix", Description: "Filter by prefix", Argument: command.ArgText},
		{Name: "path", Description: "Filter by AS path", Argument: command.ArgText},
		{Name: "aspath", Description: "Filter by AS path, another spelling of path", Argument: command.ArgText},
		{Name: "regexp", Description: "Match an AS-path regular expression", Argument: command.ArgText},
		{Name: "cidr-only", Description: "Select IPv4 unicast routes with non-classful masks"},
		{Name: "community", Description: "Filter by standard community", Argument: command.ArgText},
		{Name: "match", Description: "Cross-field structured match", Argument: command.ArgText},
	}
}

// ribSourceFilters answers the two source selections the received walk reads
// (rib_pipeline_covering.go). `show bgp rib best` refuses both, so it does not
// declare them.
func ribSourceFilters() []command.PipeFilter {
	return []command.PipeFilter{
		{Name: "covering", Description: "Received routes whose prefix contains an IP address", Argument: command.ArgText},
		{Name: "exact", Description: "Received routes of exactly one prefix", Argument: command.ArgText},
	}
}

// ribRouteReducers answers the operations that reduce or present the routes a
// route reader selected.
func ribRouteReducers() []command.PipeFilter {
	return []command.PipeFilter{
		{Name: "count", Description: "Count matching routes without serializing rows"},
		{Name: "first", Description: "Take first N routes", Argument: command.ArgCount},
		{Name: "last", Description: "Take last N routes", Argument: command.ArgCount},
		{Name: "histogram", Description: "Count routes by family and prefix length"},
		{Name: "graph", Description: "Render AS-path topology graph"},
	}
}

// ribBestReducers answers the reductions of `show bgp rib best`, whose rows are
// best paths, and reason, which only a best-path answer can give.
func ribBestReducers() []command.PipeFilter {
	return []command.PipeFilter{
		{Name: "count", Description: "Count matching best paths without serializing rows"},
		{Name: "first", Description: "Take first N best paths", Argument: command.ArgCount},
		{Name: "last", Description: "Take last N best paths", Argument: command.ArgCount},
		{Name: "histogram", Description: "Count routes by family and prefix length"},
		{Name: "graph", Description: "Render AS-path topology graph"},
		{Name: "reason", Description: "Explain best-path selection"},
	}
}

// registerRibAnswerShapes declares what the rib commands OTHER than
// `show bgp rib` answer. That one declares beside its own pipe filters above,
// because the filters and the shape describe the same route rows.
//
// Each path here declares for ITSELF, and that is the whole point. A shape, a
// column order and an address-field list all resolve by the longest registered
// command path that is a prefix of the command (commandRegistry.lookup in
// internal/component/command/column_order.go), so the route declaration above
// reached the four paths beneath `show bgp rib` through that prefix. Each was
// published as supporting the row operators, was offered eleven route columns
// it never writes, and `| resolve` was accepted on a "peer" field none of them
// has. The empty filter set above already answered the same problem for the
// pipe-filter registry; these three registries needed the same answer.
func registerRibAnswerShapes() {
	// `show bgp peer rib` forwards to cmdRibShow with a peer selector
	// (forwardRibRoutes), so it answers the same route rows and declares the
	// same three things. It inherits none of them: it sits under
	// `show bgp peer`, and the BGP peer command plugin declares that path empty.
	command.RegisterShape([]string{cmdBgpPeerRib}, command.ShapeTab)
	command.RegisterColumns([]string{cmdBgpPeerRib},
		command.ColumnOrder{
			fieldPeer, fieldDirection, fieldFamily, fieldPrefix,
			fieldNextHop, fieldPathID, fieldASPath, fieldOrigin, fieldLocalPref, fieldMED, fieldCommunities,
		},
	)
	command.RegisterAddressFields([]string{cmdBgpPeerRib}, fieldPeer, fieldNextHop)

	// `show bgp rib best` answers one row for each best path, under
	// "best-path". The row is bestResult
	// (internal/component/bgp/plugins/rib/rib_pipeline_best.go) and it shares
	// only "family" and "prefix" with a route row, so the route order above
	// would have named nine columns it never writes.
	//
	// The order is the one an operator reads a best path in: which family and
	// which prefix, then who won it, then who tied with the winner, then what
	// the winning path carries.
	command.RegisterShape([]string{cmdRibBest}, command.ShapeTab)
	command.RegisterColumns([]string{cmdRibBest},
		command.ColumnOrder{fieldFamily, fieldPrefix, "best-peer", "multipath-peers", "attributes"},
	)
	// Two values of the row hold a bare IP address: the winning peer, and the
	// next hop inside "attributes" (enrichRouteMapFromEntry, rib_attr_format.go).
	// "prefix" and "multipath-peers" hold neither, and declaring either would
	// publish an operator that decorates nothing: resolveJSON and originJSON
	// decorate a map value that passes netip.ParseAddr
	// (internal/component/command/pipe_resolve.go, pipe_origin.go), a prefix
	// string does not parse, and an array element is walked past.
	command.RegisterAddressFields([]string{cmdRibBest}, "best-peer", fieldNextHop)

	// The three scalar commands answer ONE document, so every row operator is
	// refused by name before the command runs rather than after it.
	command.RegisterShape([]string{cmdRibStatus, cmdRibBestStatus, cmdRibRPF}, command.ShapeDoc)

	// `show bgp rib status` (RIBManager.status,
	// internal/component/bgp/plugins/rib/rib_commands.go) carries the totals,
	// then the per-peer counts, then the graceful-restart state that only a
	// restarting peer produces.
	//
	// Its two per-peer maps are also why the declaration matters more here than
	// anywhere else in this file. Each is keyed by peer address and each reads
	// as a row set, so the shape DERIVED from the answer was rows while no peer
	// was restarting and no rows once one was (rowsInKeyed refuses two). The
	// declared shape is the same answer in both.
	command.RegisterColumns([]string{cmdRibStatus},
		command.ColumnOrder{
			"running", "peers", "routes-in", "routes-out", "stale-routes",
			"route-counts", "gr-state",
		},
	)
	// RIBManager.bestPathStatus, same file.
	command.RegisterColumns([]string{cmdRibBestStatus},
		command.ColumnOrder{"running", "peers-with-rib", "total-routes"},
	)
	// RIBManager.rpfLookup, same file. The four keys after "found" are written
	// only when the lookup matched, and a declared order never hides or invents
	// a key, so one order serves both branches.
	command.RegisterColumns([]string{cmdRibRPF},
		command.ColumnOrder{
			"source", fieldFamily, "found",
			"matched-prefix", fieldNextHop, "distance", "metric",
		},
	)

	// "source" and "next-hop" hold a bare address, so the rpf answer says so
	// even though its `doc` shape refuses both operators on its own: the
	// refusal an operator reads then names the real reason, which is that the
	// answer has no rows, rather than claiming no field holds an address.
	// "matched-prefix" is a prefix and fails netip.ParseAddr, so it is not one.
	command.RegisterAddressFields([]string{cmdRibRPF}, "source", fieldNextHop)
	// The two status answers hold peer addresses as the KEYS of a map and in no
	// field, so neither operator has anything to decorate.
	command.RegisterAddressFields([]string{cmdRibStatus, cmdRibBestStatus})

	// Hidden fleet source returns one SourceSnapshot document with no address
	// fields.
	command.RegisterShape([]string{cmdFleetSourceBGPRIB}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdFleetSourceBGPRIB})
}

func forwardRibStatus(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibStatus, args, ctx.PeerSelector())
}

// forwardRibRoutes forwards `show bgp rib` and `show bgp peer rib`
// to the plugin's route read. The selection is not in the arguments: it is the
// list of pipe operations the engine declared for the line, which Dispatch
// puts on ctx beside validated (CommandContext.PipeOperations) and which
// ForwardToPlugin writes into the request (routeToProcess,
// ExecuteCommandInput.Pipe), the same for an internal and a forked bgp-rib.
// The route read builds its stages from that list alone. A token left on the
// path is forwarded as it stands, so the plugin refuses it by its one
// refusal (refuseRouteReadArguments) rather than this forwarder dropping it.
func forwardRibRoutes(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibShow, args, ctx.PeerSelector())
}

// forwardRibBest forwards `show bgp rib best`, its declared pipe operations
// carried on ctx as forwardRibRoutes states.
func forwardRibBest(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibBest, args, ctx.PeerSelector())
}

func forwardRibBestStatus(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibBestStatus, args, ctx.PeerSelector())
}

// ribClearSelector answers the peer selector a clear bgp rib command was given:
// the mandatory selector leaf the dispatcher bound (ze-rib-cmd.yang), or the
// selector an RPC caller passed out of band. Both registrations require a
// selector, so the dispatcher refuses the bare prefix before a handler runs;
// found is false only for a route that skipped that guard, and the caller then
// refuses rather than reading ctx.PeerSelector, whose "*" would clear every peer.
func ribClearSelector(ctx *pluginserver.CommandContext) (selector string, found bool) {
	if selector = ctx.Selector(ribClearSelectorLeaf); selector != "" {
		return selector, true
	}
	if ctx.Peer != "" {
		return ctx.Peer, true
	}
	return "", false
}

// ribClearSelectorLeaf and ribClearFamilyLeaf are the leaves ze-rib-cmd.yang
// declares under clear bgp rib in and out.
const (
	ribClearSelectorLeaf = "selector"
	ribClearFamilyLeaf   = "family"
)

// ribClearMissingSelector is the refusal for a clear with no selector. It names
// the explicit forms, so the operator learns that * is how every peer is said.
func ribClearMissingSelector(path string) *plugin.Response {
	var tb textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusError,
		Error: tb.Str(path).Str(" needs a peer selector: ").Str(path).
			Str(" * for every peer, or an address, a peer name or an AS pattern for the peers it matches").String(),
	}
}

// restrictRibClearSelector enforces the sender's compiled bus send > to target
// scope on the bound peer selector before forwarding clear bgp rib in/out to
// bgp-rib (Q-T5, AC-33).
func restrictRibClearSelector(ctx *pluginserver.CommandContext, rawSel string) (string, *plugin.Response, error) {
	if pluginserver.SenderCLIToAll(ctx) {
		return rawSel, nil, nil
	}
	if rawSel == "*" {
		r := ctx.Reactor()
		if r == nil {
			errResp, err := pluginserver.RefuseSenderAllPeers(ctx)
			return "", errResp, err
		}
		peers := r.Peers()
		allowed := make([]string, 0, len(peers))
		for i := range peers {
			if _, permErr := pluginserver.PermitSenderPeer(ctx, peers[i].Address); permErr != nil {
				continue
			}
			allowed = append(allowed, peers[i].Address.String())
		}
		if len(allowed) == 0 {
			errResp, err := pluginserver.RefuseSenderAllPeers(ctx)
			return "", errResp, err
		}
		return textbuf.Join(allowed, ","), nil, nil
	}
	found := pluginserver.PeersMatching(ctx, peersel.ParseDefault(rawSel))
	if len(found) > 0 {
		for i := range found {
			if errResp, permErr := pluginserver.PermitSenderPeer(ctx, found[i].Address); permErr != nil {
				return "", errResp, permErr
			}
		}
		return rawSel, nil, nil
	}
	if ip, perr := netip.ParseAddr(rawSel); perr == nil {
		if errResp, permErr := pluginserver.PermitSenderPeer(ctx, ip); permErr != nil {
			return "", errResp, permErr
		}
	}
	return rawSel, nil, nil
}

// forwardRibClearIn hands the bgp-rib plugin the bound selector as its first
// argument, which is where the plugin reads it (rib_commands.go).
func forwardRibClearIn(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args, refusal := ribClearArgs(ctx, validated, cmdRibClearIn)
	if refusal != nil {
		return refusal, nil
	}
	sel, errResp, err := restrictRibClearSelector(ctx, args[0])
	if err != nil {
		return errResp, err
	}
	args[0] = sel
	return ctx.Dispatcher().ForwardToPlugin(ribClearHandoff(ctx), cmdRibClearIn, args, args[0])
}

const (
	fieldClearOutResent  = "resent"
	fieldClearOutRefused = "refused"
	fieldClearOutPeers   = "peers"
)

// ribFromDisabledResender is the narrow optional reactor capability satisfied
// by *reactorAPIAdapter to re-advertise Adj-RIB-Out for peers with `rib from
// disable` during `clear bgp rib out` (C-14, AC-20).
type ribFromDisabledResender interface {
	ResendRIBFromDisabledPeers(ctx context.Context, rawSel string) (resent, refused, peers int, err error)
	ResendRIBFromDisabledPeersFamily(ctx context.Context, rawSel string, filterFam family.Family) (resent, refused, peers int, err error)
}

// forwardRibClearOut hands the bgp-rib plugin the bound selector, then the
// bound family when one was given, the two positions the plugin reads, and
// also asks the reactor to re-advertise matching peers with `rib from disable`
// (C-14, AC-20), summing resent, refused, and peers counts across both.
func forwardRibClearOut(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args, refusal := ribClearArgs(ctx, validated, cmdRibClearOut)
	if refusal != nil {
		return refusal, nil
	}
	sel, errResp, err := restrictRibClearSelector(ctx, args[0])
	if err != nil {
		return errResp, err
	}
	args[0] = sel
	fwdResp, fwdErr := ctx.Dispatcher().ForwardToPluginAfterEvents(ribClearHandoff(ctx), cmdRibClearOut, args, args[0])

	resender, hasResender := ctx.Reactor().(ribFromDisabledResender)
	if !hasResender {
		return fwdResp, fwdErr
	}
	reactorResent, reactorRefused, reactorPeers, reactorErr := resendRIBFromDisabledForClearOut(ctx, resender, args)
	return combineClearOutResults(fwdResp, fwdErr, reactorResent, reactorRefused, reactorPeers, reactorErr)
}

func resendRIBFromDisabledForClearOut(
	ctx *pluginserver.CommandContext,
	resender ribFromDisabledResender,
	args []string,
) (resent, refused, peers int, err error) {
	reqCtx := ctx.RequestContext
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	if len(args) >= 2 {
		filterFam, ok := family.LookupFamily(args[1])
		if !ok {
			var problem, why, fix textbuf.Buffer
			problem.Str("clear bgp rib out: unknown address family ").Quoted(args[1])
			why.Str("the family argument must name a registered BGP address family")
			fix.Str("clear bgp rib out ").Str(args[0]).Str(" family ipv4/unicast")
			return 0, 0, 0, opererr.New(problem.String(), why.String(), fix.String())
		}
		return resender.ResendRIBFromDisabledPeersFamily(reqCtx, args[0], filterFam)
	}
	return resender.ResendRIBFromDisabledPeers(reqCtx, args[0])
}

func isRIBPluginAbsentError(err error) bool {
	if errors.Is(err, pluginserver.ErrPluginProcessNotRunning) {
		return true
	}
	return errors.Is(err, pluginserver.ErrUnknownCommand)
}

func combineClearOutResults(
	fwdResp *plugin.Response,
	fwdErr error,
	reactorResent, reactorRefused, reactorPeers int,
	reactorErr error,
) (*plugin.Response, error) {
	if reactorErr != nil {
		combined := reactorErr
		if fwdErr != nil && !isRIBPluginAbsentError(fwdErr) {
			combined = errors.Join(fwdErr, reactorErr)
		}
		return &plugin.Response{Status: plugin.StatusError, Error: combined.Error()}, combined
	}
	if fwdErr != nil {
		if reactorPeers > 0 && isRIBPluginAbsentError(fwdErr) {
			return clearOutCountsResponse(reactorResent, reactorRefused, reactorPeers), nil
		}
		return fwdResp, fwdErr
	}
	if fwdResp == nil {
		return clearOutCountsResponse(reactorResent, reactorRefused, reactorPeers), nil
	}
	if fwdResp.Status != plugin.StatusDone {
		return fwdResp, nil
	}
	if reactorPeers == 0 && reactorResent == 0 && reactorRefused == 0 {
		return fwdResp, nil
	}
	merged, err := mergeClearOutResponse(fwdResp, reactorResent, reactorRefused, reactorPeers)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	return merged, nil
}

func clearOutCountsResponse(resent, refused, peers int) *plugin.Response {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldClearOutResent:  resent,
			fieldClearOutRefused: refused,
			fieldClearOutPeers:   peers,
		},
	}
}

func mergeClearOutResponse(fwdResp *plugin.Response, reactorResent, reactorRefused, reactorPeers int) (*plugin.Response, error) {
	merged := make(plugin.Map, 3)
	switch existing := fwdResp.Data.(type) {
	case plugin.Map:
		maps.Copy(merged, existing)
	case plugin.RawJSON:
		if len(existing) > 0 {
			var decoded map[string]any
			if err := json.Unmarshal([]byte(existing), &decoded); err != nil {
				return nil, err
			}
			maps.Copy(merged, decoded)
		}
	}
	baseResent, err := readClearOutCount(merged, fieldClearOutResent)
	if err != nil {
		return nil, err
	}
	baseRefused, err := readClearOutCount(merged, fieldClearOutRefused)
	if err != nil {
		return nil, err
	}
	basePeers, err := readClearOutCount(merged, fieldClearOutPeers)
	if err != nil {
		return nil, err
	}
	merged[fieldClearOutResent] = baseResent + reactorResent
	merged[fieldClearOutRefused] = baseRefused + reactorRefused
	merged[fieldClearOutPeers] = basePeers + reactorPeers
	out := *fwdResp
	out.Data = merged
	return &out, nil
}

func readClearOutCount(m map[string]any, key string) (int, error) {
	raw, ok := m[key]
	// refuse-by-default: guards mergeClearOutResponse -- an omitted count key in bgp-rib clear-out output contributes zero to the summed total.
	if !ok {
		return 0, nil
	}
	switch v := raw.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case int32:
		return int(v), nil
	case uint:
		return int(v), nil //nolint:gosec // bounded route/peer count
	case uint64:
		return int(v), nil //nolint:gosec // bounded route/peer count
	case uint32:
		return int(v), nil
	case float64:
		return int(v), nil
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0, err
		}
		return int(n), nil
	default:
		var tb textbuf.Buffer
		return 0, errors.New(tb.Str("clear bgp rib out: non-numeric count for ").Quoted(key).String())
	}
}

// forwardRibClearOutExcludingOwner retains the exact original-owner exclusion
// through both actual model judgements. It narrows the existing replay right;
// it does not bind a peer or grant source/send authority.
func forwardRibClearOutExcludingOwner(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args, refusal := ribClearOutExcludingOwnerArgs(validated)
	if refusal != nil {
		return refusal, nil
	}
	return ctx.Dispatcher().ForwardToPluginAfterEvents(ribClearHandoff(ctx), cmdRibClearOutExcludingOwner, args, "*")
}

func ribClearOutExcludingOwnerArgs(validated command.ValidatedArgs) ([]string, *plugin.Response) {
	owner, given := validated.Value("owner")
	if !given {
		return nil, ribClearOutExcludingOwnerRefusal()
	}
	args := []string{"owner", owner}
	tokensMax := 2
	if family, given := validated.Value("family"); given {
		args = append(args, "family", family)
		tokensMax += 2
	}
	if len(validated.Tokens()) > tokensMax {
		return nil, ribClearOutExcludingOwnerRefusal()
	}
	return args, nil
}

func ribClearOutExcludingOwnerRefusal() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New("The original-owner replay exclusion is incomplete or has an unbound argument",
		"Replay must keep the exact original owner through both command judgements",
		"Use clear bgp rib out-excluding-owner owner <nonzero owner> [family <afi/safi>]"))
}

// ribClearHandoff answers the context the clear forwarders hand the bgp-rib
// plugin: the caller's, with no selector bound. The plugin reads a positional
// grammar, `<selector> [<family>]` (rib_commands.go), the form gr.go sends on
// the args route, so the forwarded arguments state the selector themselves.
// The hand-off judges those arguments against the plugin's path with the
// context's bound selectors too (routeToProcess, route R9), and a selector
// stated twice leaves the positional one for the family leaf:
// `clear bgp rib out *` was refused as an invalid family. The copy keeps the
// caller's own binding intact for anything that reads it after the handler.
func ribClearHandoff(ctx *pluginserver.CommandContext) *pluginserver.CommandContext {
	handoff := *ctx
	handoff.Selectors = nil
	return &handoff
}

// ribClearArgs answers the arguments the bgp-rib plugin reads for a clear bgp
// rib command: the bound selector first, then the bound family when one was
// given (only clear bgp rib out declares one). A call with no selector answers
// the refusal instead, and no arguments.
func ribClearArgs(ctx *pluginserver.CommandContext, validated command.ValidatedArgs, path string) ([]string, *plugin.Response) {
	selector, found := ribClearSelector(ctx)
	if !found {
		return nil, ribClearMissingSelector(path)
	}
	args := []string{selector}
	// The tokens a whole form leaves are the selector, then `family <name>`
	// when one was given. A token beyond those was bound to no leaf, so the
	// forwarder cannot say what it means: dropping it would replay every
	// family for an operator who named one, so the call is refused instead.
	tokensMax := 1
	if family, given := validated.Value(ribClearFamilyLeaf); given {
		args = append(args, family)
		tokensMax = 3
	}
	if len(validated.Tokens()) > tokensMax {
		return nil, ribClearExtraToken(path)
	}
	return args, nil
}

// ribClearExtraToken refuses a clear whose tail holds a token no leaf took,
// the shape `clear bgp rib out * ipv4/unicast` has, and names the form that
// states the family by its keyword.
func ribClearExtraToken(path string) *plugin.Response {
	var tb textbuf.Buffer
	tb.Str(path).Str(" takes a peer selector")
	if path == cmdRibClearOut {
		tb.Str(" and an optional family typed after its keyword: ").Str(path).Str(" * family ipv4/unicast")
	} else {
		tb.Str(" and nothing after it: ").Str(path).Str(" *")
	}
	return &plugin.Response{Status: plugin.StatusError, Error: tb.String()}
}

func forwardRibInject(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibInject, args, ctx.PeerSelector())
}

func forwardRibWithdraw(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibWithdraw, args, ctx.PeerSelector())
}

func forwardRibRPF(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibRPF, args, ctx.PeerSelector())
}

// protocolLeaf is the leaf `show bgp rib protocol` declares (ze-rib-cmd.yang).
// It repeats the keyword it follows, so the dispatcher binds the token after
// `protocol` to it and lifts that token out of the tail (matchCommandTokens,
// internal/component/plugin/server).
const protocolLeaf = "protocol"

// protocolArgs puts the bound protocol back in front of the tokens left on the
// path, which is where the bgp-rib plugin reads it: the plugin's own dispatch
// route (`DispatchCommandArgs`, used by bmp) hands the protocol as the first
// argument, and the handler holds one reading for both routes. The selection
// travels as the declared pipe operations on ctx (forwardRibRoutes), so after
// the protocol the plugin expects no token and refuses one.
func protocolArgs(ctx *pluginserver.CommandContext, args []string) []string {
	out := make([]string, 0, len(args)+1)
	out = append(out, ctx.Selector(protocolLeaf))
	return append(out, args...)
}

func forwardRibProtocol(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibProtocol, protocolArgs(ctx, args), ctx.PeerSelector())
}

func forwardRibFastpath(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibFastpath, args, ctx.PeerSelector())
}

func forwardFleetSourceBGPRIB(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdFleetSourceBGPRIB, args, ctx.PeerSelector())
}
