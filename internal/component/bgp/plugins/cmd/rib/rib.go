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
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Plugin command names — used in both RPCRegistration.PluginCommand and ForwardToPlugin
// to prevent divergence between the two.
const (
	cmdRibClearIn                = "clear bgp rib in"
	cmdRibClearOut               = "clear bgp rib out"
	cmdRibClearOutExcludingOwner = "clear bgp rib out-excluding-owner"
	cmdRibInject                 = "request bgp rib inject"
	cmdRibWithdraw               = "request bgp rib withdraw peer"
	cmdRibFastpath               = "request bgp rib fastpath"
	// cmdRibProviderQuery is the hidden RPC of the bgp provider of show rib
	// (show_rib_provider.go): the dispatcher forwards a show rib line that
	// selects the protocol bgp to it, and refuses it typed. It is this
	// package's engine-side registration alone; no plugin declares it.
	cmdRibProviderQuery = "request bgp rib provider-query"
	// cmdRibQueryRoutes is the hidden plugin command bgp-rib declares and
	// answers with BGP's own table. forwardRibRoutes forwards every line but
	// the Adj-RIB-In views to it through ForwardToPlugin, which finds the
	// plugin's command and never an engine handler, so the forward never lands
	// back on forwardRibRoutes or on the proxy of the same name that serves its
	// hidden node (positionalCommands), as for the bgp-adj-rib-in queries.
	cmdRibQueryRoutes = "request bgp rib query-routes"
	// Hidden internal plumbing commands served by bgp-adj-rib-in and reached
	// from show rib bgp via | adj-rib-in, | pre-policy, and | adj-rib-in | status.
	cmdAdjRIBInQueryRoutes    = "request bgp adj-rib-in query-routes"
	cmdAdjRIBInQueryPrePolicy = "request bgp adj-rib-in query-pre-policy"
	cmdAdjRIBInQueryStatus    = "request bgp adj-rib-in query-status"
	// cmdFleetSourceBGPRIB is the hidden read-only fleet metric source forwarded
	// to the live bgp-rib plugin process.
	cmdFleetSourceBGPRIB = "show fleet source bgp-rib"
)

func effectiveInstance(ctx *plugindispatch.CommandContext) string {
	if ctx == nil {
		return ""
	}
	inst := ctx.Instance
	if inst == "" {
		inst = ctx.NetworkInstance
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

func instanceCommand(bare, instance string) string {
	if instance == "" {
		return bare
	}
	words := strings.Fields(bare)
	if len(words) == 0 {
		return bare
	}
	return textbuf.Join(command.WithInstance(words, instance), " ")
}

func init() {
	// BGP's table is the bgp provider of show rib (show_rib_provider.go).
	command.RegisterProtocolProvider(ribProvider())
	registerProviderAnswer()
	command.RegisterInstanceCommand(
		cmdRibProviderQuery,
		cmdRibClearIn,
		cmdRibClearOut,
		cmdRibClearOutExcludingOwner,
		cmdRibFastpath,
	)
	for _, positional := range positionalCommands() {
		command.RegisterInstanceCommand(positional.path)
	}
	// The hidden fleet source returns one SourceSnapshot document with no
	// address fields.
	command.RegisterShape([]string{cmdFleetSourceBGPRIB}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdFleetSourceBGPRIB})

	plugindispatch.RegisterRPCs(
		// The hidden RPC of the bgp provider of show rib. It is no proxy of
		// one plugin command, so it names none (PluginCommand): its handler
		// routes each line by its operations to bgp-rib's request bgp rib
		// query-routes or to one of the hidden bgp-adj-rib-in commands, each
		// of which has its own node and its own proxy, and no plugin declares
		// its own name, which the dispatcher therefore keeps as a builtin.
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:rib-provider-query", Handler: forwardRibRoutes},
		// Write commands (never under "ze show")
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:rib-clear-in", Handler: forwardRibClearIn, PluginCommand: cmdRibClearIn, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:rib-clear-out", Handler: forwardRibClearOut, PluginCommand: cmdRibClearOut, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:rib-clear-out-excluding-owner", Handler: forwardRibClearOutExcludingOwner, PluginCommand: cmdRibClearOutExcludingOwner},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:rib-fastpath", Handler: forwardRibFastpath, PluginCommand: cmdRibFastpath},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:fleet-source-bgp-rib", Handler: forwardFleetSourceBGPRIB, PluginCommand: cmdFleetSourceBGPRIB},
	)
	plugindispatch.RegisterRPCs(positionalRPCs()...)
}

// The fields of the bgp provider's answer that its declarations name beside
// the core keys of a show rib row (registerProviderAnswer).
const (
	fieldAddress     = "address"
	fieldPeer        = "peer"
	fieldASPath      = "as-path"
	fieldOrigin      = "origin"
	fieldLocalPref   = "local-preference"
	fieldMED         = "med"
	fieldCommunities = "community"
	// attributeValueKey is the child of an attribute object a table cell shows.
	attributeValueKey = "value"
)

// registerProviderAnswer declares what the answer of the bgp provider of show
// rib holds, on its hidden command: a line that selects the provider renders,
// binds `| resolve` and `| origin`, and admits the chain by these declarations
// alone, never by show rib's (the command package's renderCommand). The column
// orders are one per row shape the answer can carry: the route rows (the core
// keys of a show rib row, which `| best` answers too, one row per member path)
// and the record of `| status`. The address fields are the ones the route and
// status rows keep; no best-peer field and no best-path envelope remain.
// The table cells show each attribute's value child in `| text` and `| table`.
func registerProviderAnswer() {
	command.RegisterShape([]string{cmdRibProviderQuery}, command.ShapeTab)
	command.RegisterColumns([]string{cmdRibProviderQuery},
		command.ColumnOrder(ribrows.CoreColumns()),
		command.ColumnOrder{
			"running", "peers", "routes-in", "routes-out", "stale-routes",
			"route-counts", "route-counts-by-owner", "gr-state",
		},
	)
	command.RegisterAddressFields([]string{cmdRibProviderQuery}, fieldAddress, fieldPeer, ribrows.KeyNextHop)
	command.RegisterTableCells([]string{cmdRibProviderQuery},
		command.ChildFieldCell(fieldASPath, attributeValueKey),
		command.ChildFieldCell(fieldOrigin, attributeValueKey),
		command.ChildFieldCell(fieldLocalPref, attributeValueKey),
		command.ChildFieldCell(fieldMED, attributeValueKey),
		command.ChildFieldCell(fieldCommunities, attributeValueKey),
		command.ChildFieldCell("large-community", attributeValueKey),
		command.ChildFieldCell("extended-community", attributeValueKey),
	)
}

// positionalCommand is a bgp-rib or bgp-adj-rib-in command whose handler reads
// its arguments by position. ze-rib-cmd.yang declares them as the leaves of the
// command's node, in the order the handler reads them, so the dispatcher judges
// every word and refuses one left over; the forwarder hands the plugin the
// bound values back in that order (positionalArgs).
type positionalCommand struct {
	wireMethod string
	// path is the command's node in ze-rib-cmd.yang and the name its plugin
	// registers, one spelling: a plugin-originated dispatch is judged against
	// the node of the name it sends, so a plugin name that is no node path
	// would have every forwarded word refused.
	path   string
	leaves []positionalLeaf
	// adjRIBIn is true for a command bgp-adj-rib-in serves, whose absence
	// is answered with the fix that loads it (forwardToAdjRIBIn).
	adjRIBIn bool
}

// positionalLeaf is one leaf of a positionalCommand as its handler reads it:
// a value in its place, a keyword followed by its value, or a flag's keyword
// alone. The name is the leaf's name in ze-rib-cmd.yang, which is also the
// keyword the handler reads for a keyword or flag leaf.
type positionalLeaf struct {
	name string
	form leafForm
}

// leafForm is how a positionalLeaf reaches the plugin's handler.
type leafForm uint8

const (
	formUnspecified leafForm = iota
	// formValue is a value in its place, typed bare or after the leaf's keyword.
	formValue
	// formKeyword is the leaf's keyword then its value (ze:keyword-only).
	formKeyword
	// formFlag is the leaf's keyword alone (a YANG empty leaf).
	formFlag
	// formRest is the words of a ze:rest-of-line leaf, each in its place.
	formRest
	// formRestKeyword is the leaf's keyword then the words of its
	// ze:rest-of-line value, for a handler that reads the keyword.
	formRestKeyword
)

// Leaves the bgp-rib and bgp-adj-rib-in handlers read, named as
// ze-rib-cmd.yang declares them.
const (
	leafPeer         = "peer"
	leafFamily       = "family"
	leafPrefix       = "prefix"
	leafProtocol     = "protocol"
	leafCommunity    = "community"
	leafPathID       = "path-id"
	leafMsgID        = "msg-id"
	leafPeerOwner    = "peer-owner"
	leafConnectionID = "connection-id"
	leafOwner        = "owner"
	leafConnection   = "connection"
	leafSession      = "session"
	leafDestination  = "destination"
	leafOnDown       = "on-down"
	leafIfHeld       = "if-held"
)

// positionalCommands lists the commands of this package's YANG module whose
// handler reads positional words, each with its leaves in the handler's order,
// and the bgp-adj-rib-in and bgp-rib commands whose handler reads none, with
// no leaf.
func positionalCommands() []positionalCommand {
	value := func(name string) positionalLeaf { return positionalLeaf{name: name, form: formValue} }
	keyword := func(name string) positionalLeaf { return positionalLeaf{name: name, form: formKeyword} }
	flag := func(name string) positionalLeaf { return positionalLeaf{name: name, form: formFlag} }
	rest := func(name string) positionalLeaf { return positionalLeaf{name: name, form: formRest} }
	restKeyword := func(name string) positionalLeaf { return positionalLeaf{name: name, form: formRestKeyword} }
	routeTarget := []positionalLeaf{value(leafPeer), value(leafFamily), value(leafPrefix)}
	decision := []positionalLeaf{value(leafMsgID), value(leafPeerOwner), value(leafConnectionID)}
	physicalSource := []positionalLeaf{keyword(leafOwner), keyword(leafConnection)}
	boundSession := []positionalLeaf{value(leafPeer), keyword(leafOwner), keyword(leafSession), keyword(leafFamily)}
	return []positionalCommand{
		{wireMethod: "ze-bgp:rib-retain-routes", path: "request bgp rib retain-routes",
			leaves: []positionalLeaf{value("selector"), flag(leafOnDown), rest(leafFamily)}},
		{wireMethod: "ze-bgp:rib-source-retain-routes", path: "request bgp rib source retain-routes",
			leaves: slices.Concat(physicalSource, []positionalLeaf{flag(leafOnDown), restKeyword("families")})},
		{wireMethod: "ze-bgp:rib-source-release-routes", path: "request bgp rib source release-routes", leaves: physicalSource},
		{wireMethod: "ze-bgp:rib-source-mark-stale", path: "request bgp rib source mark-stale",
			leaves: slices.Concat(physicalSource, []positionalLeaf{keyword("restart-time"), keyword("stale-level"), keyword("long-lived-remaining"), keyword(leafFamily)})},
		{wireMethod: "ze-bgp:rib-source-purge-stale", path: "request bgp rib source purge-stale",
			leaves: slices.Concat(physicalSource, []positionalLeaf{keyword(leafFamily), flag(leafIfHeld)})},
		{wireMethod: "ze-bgp:rib-source-attach-community", path: "request bgp rib source attach-community",
			leaves: slices.Concat(physicalSource, []positionalLeaf{keyword(leafFamily), keyword(leafCommunity)})},
		{wireMethod: "ze-bgp:rib-source-delete-with-community", path: "request bgp rib source delete-with-community",
			leaves: slices.Concat(physicalSource, []positionalLeaf{keyword(leafFamily), keyword(leafCommunity)})},
		{wireMethod: "ze-bgp:rib-source-readvertise", path: "request bgp rib source readvertise",
			leaves: slices.Concat(physicalSource, []positionalLeaf{keyword(leafFamily)})},
		{wireMethod: "ze-bgp:rib-recovery", path: "request bgp rib recovery", leaves: []positionalLeaf{
			value(leafDestination), value("destination-owner"), value(leafFamily), value("add-path"), value("sent-add-path"),
			keyword("limit"), rest("key"),
		}},
		{wireMethod: "ze-bgp:rib-drain-replay", path: "request bgp rib drain-replay",
			leaves: []positionalLeaf{keyword("generation"), keyword("epoch"), keyword("cut"), restKeyword("instance")}},
		{wireMethod: "ze-bgp:rib-reconcile-export-local", path: "request bgp rib reconcile-export-local",
			leaves: []positionalLeaf{value(leafDestination), value(leafPeerOwner), value("session-id")}},
		{wireMethod: "ze-bgp:rib-refeed-local", path: "request bgp rib refeed-local", leaves: boundSession},
		{wireMethod: "ze-bgp:rib-refresh-selected", path: "request bgp rib refresh-selected",
			leaves: slices.Concat(boundSession, []positionalLeaf{restKeyword(leafPrefix)})},
		{wireMethod: "ze-bgp:rib-flowspec-gate", path: "request bgp rib flowspec-gate", leaves: []positionalLeaf{value("query")}},
		{wireMethod: "ze-bgp:rib-query-selected", path: ribinspect.CommandQuerySelected, leaves: []positionalLeaf{value("query")}},
		{wireMethod: "ze-bgp:rib-query-retained", path: ribevents.QueryRetainedCommand, leaves: []positionalLeaf{value(leafPeer)}},
		{wireMethod: "ze-bgp:rib-purge-retained", path: ribevents.PurgeRetainedCommand,
			leaves: []positionalLeaf{value(leafPeer), value(leafFamily), value("level")}},
		{wireMethod: "ze-bgp:adj-rib-in-replay-routes", path: "request bgp adj-rib-in replay routes",
			adjRIBIn: true, leaves: []positionalLeaf{
				value(leafDestination), value("cursor"), value("max-msg-id"), keyword("source-progress"), keyword(leafFamily),
			}},
		{wireMethod: "ze-bgp:adj-rib-in-replay-path", path: "request bgp adj-rib-in replay path",
			adjRIBIn: true, leaves: []positionalLeaf{
				value(leafDestination), value("source"), value(leafFamily), value(leafPrefix), value(leafPathID),
				value(leafPeerOwner), value(leafConnectionID),
			}},
		{wireMethod: "ze-bgp:adj-rib-in-eligibility", path: "request bgp adj-rib-in eligibility", adjRIBIn: true,
			leaves: []positionalLeaf{value("query")}},
		{wireMethod: "ze-bgp:adj-rib-in-batch-validate", path: "request bgp adj-rib-in batch-validate", adjRIBIn: true,
			leaves: []positionalLeaf{rest("decision")}},
		{wireMethod: "ze-bgp:rib-inject", path: cmdRibInject, leaves: slices.Concat(routeTarget, []positionalLeaf{
			keyword("origin"), keyword("nhop"), keyword("nexthop"), keyword("aspath"), keyword("localpref"), keyword("med"),
		})},
		{wireMethod: "ze-bgp:rib-withdraw", path: cmdRibWithdraw, leaves: routeTarget},
		{wireMethod: "ze-bgp:rib-mark-stale", path: "request bgp rib mark-stale",
			leaves: []positionalLeaf{value(leafPeer), value("restart-time"), value("level"), value(leafFamily)}},
		{wireMethod: "ze-bgp:rib-purge-stale", path: "request bgp rib purge-stale",
			leaves: []positionalLeaf{value(leafPeer), value(leafFamily), value("level")}},
		{wireMethod: "ze-bgp:rib-release-routes", path: "request bgp rib release-routes",
			leaves: []positionalLeaf{value("selector")}},
		{wireMethod: "ze-bgp:rib-attach-community", path: "request bgp rib attach-community",
			leaves: []positionalLeaf{value(leafPeer), value(leafFamily), value(leafCommunity)}},
		{wireMethod: "ze-bgp:rib-delete-with-community", path: "request bgp rib delete-with-community",
			leaves: []positionalLeaf{value(leafPeer), value(leafFamily), value(leafCommunity)}},
		{wireMethod: "ze-bgp:rib-withdraw-protocol", path: "request bgp rib withdraw protocol",
			leaves: []positionalLeaf{value(leafProtocol), value("peer-key")}},
		{wireMethod: "ze-bgp:rib-withdraw-router", path: "request bgp rib withdraw router",
			leaves: []positionalLeaf{value(leafProtocol), value("router-prefix")}},
		{wireMethod: "ze-bgp:adj-rib-in-replay", path: "request bgp adj-rib-in replay peer",
			adjRIBIn: true,
			leaves:   []positionalLeaf{value(leafPeer), value("from-index"), value("max-msg-id")}},
		{wireMethod: "ze-bgp:adj-rib-in-accept-routes", path: "request bgp adj-rib-in accept-routes", adjRIBIn: true,
			leaves: slices.Concat(routeTarget, []positionalLeaf{value(leafPathID), value("state")}, decision)},
		{wireMethod: "ze-bgp:adj-rib-in-reject-routes", path: "request bgp adj-rib-in reject-routes", adjRIBIn: true,
			leaves: slices.Concat(routeTarget, []positionalLeaf{value(leafPathID)}, decision)},
		{wireMethod: "ze-bgp:adj-rib-in-revalidate", path: "request bgp adj-rib-in revalidate", adjRIBIn: true,
			leaves: []positionalLeaf{value(leafFamily), value(leafPrefix)}},
		{wireMethod: "ze-bgp:adj-rib-in-enable-validation", path: "request bgp adj-rib-in enable-validation", adjRIBIn: true,
			leaves: []positionalLeaf{{name: "refresh", form: formFlag}, keyword("timeout")}},
		// The bgp-adj-rib-in commands whose handler reads no word: their nodes
		// declare no leaf, so the dispatcher refuses every word typed after
		// one. The query commands take their peer from the selector.
		{wireMethod: "ze-bgp:adj-rib-in-disable-validation", path: "request bgp adj-rib-in disable-validation", adjRIBIn: true},
		{wireMethod: "ze-bgp:adj-rib-in-claim-replay", path: "request bgp adj-rib-in claim-replay", adjRIBIn: true},
		{wireMethod: "ze-bgp:adj-rib-in-query-routes", path: cmdAdjRIBInQueryRoutes, adjRIBIn: true},
		{wireMethod: "ze-bgp:adj-rib-in-query-pre-policy", path: cmdAdjRIBInQueryPrePolicy, adjRIBIn: true},
		{wireMethod: "ze-bgp:adj-rib-in-query-status", path: cmdAdjRIBInQueryStatus, adjRIBIn: true},
		// bgp-rib's hidden query command: pipe operations travel with the
		// request from show rib providers, and internal callers such as
		// bgp-bmp's `show bmp | rib` pass the optional `protocol <name>`
		// keyword leaf via DispatchCommandArgs. Its proxy serves the node
		// every ze:command needs a handler for; forwardRibRoutes forwards to
		// the plugin command itself, never to this proxy.
		{wireMethod: "ze-bgp:rib-query-routes", path: cmdRibQueryRoutes,
			leaves: []positionalLeaf{keyword("protocol")}},
		{wireMethod: "ze-bgp:rib-wire-inject", path: "request bgp rib wire-inject",
			leaves: []positionalLeaf{value("table-id"), value("protocol"), value("peer-key"), value("update-body")}},
	}
}

// positionalRPCs answers one proxy registration per positionalCommand.
func positionalRPCs() []plugindispatch.RPCRegistration {
	commands := positionalCommands()
	registrations := make([]plugindispatch.RPCRegistration, 0, len(commands))
	for _, positional := range commands {
		registrations = append(registrations, plugindispatch.RPCRegistration{
			WireMethod:    positional.wireMethod,
			Handler:       forwardPositional(positional),
			PluginCommand: positional.path,
		})
	}
	return registrations
}

// forwardPositional answers the proxy handler of one positionalCommand: it
// hands the plugin the values the dispatcher bound, in the handler's order, and
// no bound selector beside them (boundValuesHandoff).
func forwardPositional(positional positionalCommand) plugindispatch.Handler {
	target := positional.path
	return func(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args, fault := positionalArgs(positional.path, validated, positional.leaves)
		if fault != nil {
			return plugin.OperatorErrorResponse(fault), fault
		}
		// args state every value the dispatcher bound, so the plugin's path is
		// judged on them alone (boundValuesHandoff).
		handoff := boundValuesHandoff(ctx)
		if positional.adjRIBIn {
			return forwardToAdjRIBIn(handoff, target, args)
		}
		return ctx.Dispatcher().ForwardToPlugin(handoff, target, args, ctx.PeerSelector())
	}
}

// positionalArgs answers the words a positional handler reads, rebuilt from
// what the dispatcher bound against leaves. A formValue leaf is its value in its
// place: the value typed after its keyword when there was one, else the next
// word typed bare, in the order typed, because the handler reads values by
// position and which leaf a bare word fills is the handler's grammar. A
// formKeyword leaf that was given is its keyword then its value, and a formFlag
// leaf that was typed is its keyword. A formRest leaf is the words of its
// rest-of-line value, and a formRestKeyword leaf its keyword then those words.
// A leaf not given is left out, so an optional trailing value stays absent.
//
// A bare word left once every leaf took its own is refused by the dispatcher
// before this runs, on every route (its leftover refusal, judgeTail, reads
// the same leaves). One that still arrives here is a Ze defect, a route that
// skipped that judgment: it is answered as one rather than dropped, because no
// leaf holds it and the plugin would answer a line the operator did not type.
func positionalArgs(path string, validated command.ValidatedArgs, leaves []positionalLeaf) ([]string, *opererr.Error) {
	bare := validated.PositionalTokens()
	args := make([]string, 0, len(validated.Tokens()))
	for _, leaf := range leaves {
		switch leaf.form {
		case formValue:
			if value, keyed := validated.Keyed(leaf.name); keyed {
				args = append(args, value)
				continue
			}
			if len(bare) == 0 {
				continue
			}
			args = append(args, bare[0])
			bare = bare[1:]
		case formKeyword:
			if value, keyed := validated.Keyed(leaf.name); keyed {
				args = append(args, leaf.name, value)
			}
		case formFlag:
			if validated.Flag(leaf.name) {
				args = append(args, leaf.name)
			}
		case formRest:
			if text, given := validated.Keyed(leaf.name); given {
				args = append(args, strings.Fields(text)...)
			}
		case formRestKeyword:
			if text, given := validated.Keyed(leaf.name); given {
				args = append(args, leaf.name)
				args = append(args, strings.Fields(text)...)
			}
		case formUnspecified:
			panic("BUG: cmd/rib: positional leaf " + leaf.name + " declares no form")
		}
	}
	if len(bare) > 0 {
		var problem, why, fix textbuf.Buffer
		problem.Str(path).Str(" reached its handler holding a word none of its arguments takes")
		why.Str("the dispatcher refuses such a word before any handler runs, so a route skipped that judgment: a Ze defect")
		fix.Str("show command help ").Quoted(path)
		return nil, opererr.New(problem.String(), why.String(), fix.String())
	}
	return args, nil
}

// forwardRibRoutes is the handler of request bgp rib provider-query, the
// hidden RPC of the bgp provider of show rib: the dispatcher forwards it a
// show rib line that selects bgp, with the line's operations less the stage
// that selected the provider. It routes the line across bgp-adj-rib-in and
// bgp-rib by those operations: | pre-policy, | adj-rib-in and their | status
// or | summary to the hidden bgp-adj-rib-in commands, every other line to
// bgp-rib's hidden plugin command request bgp rib query-routes. The node of
// request bgp rib provider-query declares no leaf, and show rib's tail
// judgment refuses every word typed after show rib bgp, so the handler reads
// only the operations.
func forwardRibRoutes(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	if len(ops) == 0 && ctx != nil {
		ops = ctx.PipeOperations()
	}
	hasPrePolicy := command.HasPipeOperation(ops, pipeOpPrePolicy)
	hasAdjRIBIn := command.HasPipeOperation(ops, pipeOpAdjRIBIn)
	hasStatus := command.HasPipeOperation(ops, pipeOpStatus)
	hasSummary := command.HasPipeOperation(ops, pipeOpSummary)

	if hasPrePolicy {
		return forwardToAdjRIBIn(ctx, cmdAdjRIBInQueryPrePolicy, nil)
	}
	if hasAdjRIBIn && (hasStatus || hasSummary) {
		return forwardToAdjRIBIn(ctx, cmdAdjRIBInQueryStatus, nil)
	}
	if hasAdjRIBIn {
		return forwardToAdjRIBIn(ctx, cmdAdjRIBInQueryRoutes, nil)
	}
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibQueryRoutes, nil, ctx.PeerSelector())
}

// forwardToAdjRIBIn forwards a command bgp-adj-rib-in serves, with args: an
// Adj-RIB-In view from show rib bgp to one of its hidden plumbing commands, or
// one of the request bgp adj-rib-in commands (positionalCommands).
//
// The forward's own refusal of an absent plugin names targetCmd, a hidden
// command the operator of a view never typed. So the problem is worded here,
// and the rest of that refusal is kept: its fix, which is the exact command
// for this configuration, and its cause, which callers branch on.
func forwardToAdjRIBIn(ctx *plugindispatch.CommandContext, targetCmd string, args []string) (*plugin.Response, error) {
	resp, err := ctx.Dispatcher().ForwardToPlugin(ctx, targetCmd, args, ctx.PeerSelector())
	if err == nil {
		return resp, nil
	}
	if !isAdjRIBInPluginAbsentError(err) {
		return resp, err
	}
	refusal, operator := errors.AsType[*opererr.Error](err)
	if !operator {
		return resp, err
	}
	fault := opererr.Wrap(refusal.Unwrap(),
		"Cannot reach the Adj-RIB-In because plugin bgp-adj-rib-in does not answer",
		"The Adj-RIB-In and pre-policy views and the request bgp adj-rib-in commands are answered by the bgp-adj-rib-in plugin process, which must be loaded and running",
		refusal.Fix(),
	)
	return plugin.OperatorErrorResponse(fault), fault
}

func isAdjRIBInPluginAbsentError(err error) bool {
	if isRIBPluginAbsentError(err) {
		return true
	}
	return errors.Is(err, plugindispatch.ErrPluginConnectionClosed)
}

// ribClearSelector answers the peer selector a clear bgp rib command was given:
// the mandatory selector leaf the dispatcher bound (ze-rib-cmd.yang), or the
// selector an RPC caller passed out of band. Both registrations require a
// selector, so the dispatcher refuses the bare prefix before a handler runs;
// found is false only for a route that skipped that guard, and the caller then
// refuses rather than reading ctx.PeerSelector, whose "*" would clear every peer.
func ribClearSelector(ctx *plugindispatch.CommandContext) (selector string, found bool) {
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

// selectorEveryPeer is the selector of every peer of the network instance.
const selectorEveryPeer = "*"

// restrictRibClearSelector enforces the sender's compiled bus send > to target
// scope on the bound peer selector before forwarding clear bgp rib in/out to
// bgp-rib (Q-T5, AC-33).
func restrictRibClearSelector(ctx *plugindispatch.CommandContext, rawSel string) (string, *plugin.Response, error) {
	if plugindispatch.SenderCLIToAll(ctx) {
		return rawSel, nil, nil
	}
	if rawSel == selectorEveryPeer {
		r := ctx.Reactor()
		if r == nil {
			errResp, err := plugindispatch.RefuseSenderAllPeers(ctx)
			return "", errResp, err
		}
		var peers []plugin.PeerInfo
		if inst := effectiveInstance(ctx); inst == "" {
			peers = r.Peers()
		} else if ii, ok := r.(plugin.ReactorInstanceIntrospector); ok {
			peers = ii.PeersInInstance(inst)
		} else {
			peers = r.Peers()
		}
		allowed := make([]string, 0, len(peers))
		for i := range peers {
			if _, permErr := plugindispatch.PermitSenderPeer(ctx, peers[i].Address); permErr != nil {
				continue
			}
			allowed = append(allowed, peers[i].Address.String())
		}
		if len(allowed) == 0 {
			errResp, err := plugindispatch.RefuseSenderAllPeers(ctx)
			return "", errResp, err
		}
		return textbuf.Join(allowed, ","), nil, nil
	}
	found := plugindispatch.PeersMatching(ctx, peersel.ParseDefault(rawSel))
	if len(found) > 0 {
		for i := range found {
			if errResp, permErr := plugindispatch.PermitSenderPeer(ctx, found[i].Address); permErr != nil {
				return "", errResp, permErr
			}
		}
		return rawSel, nil, nil
	}
	if ip, perr := netip.ParseAddr(rawSel); perr == nil {
		if errResp, permErr := plugindispatch.PermitSenderPeer(ctx, ip); permErr != nil {
			return "", errResp, permErr
		}
	}
	return rawSel, nil, nil
}

// forwardRibClearIn hands the bgp-rib plugin the bound selector as its first
// argument, which is where the plugin reads it (rib_commands.go).
func forwardRibClearIn(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args, refusal := ribClearArgs(ctx, validated, cmdRibClearIn)
	if refusal != nil {
		return refusal, nil
	}
	sel, errResp, err := restrictRibClearSelector(ctx, args[0])
	if err != nil {
		return errResp, err
	}
	args[0] = sel
	return ctx.Dispatcher().ForwardToPlugin(boundValuesHandoff(ctx), cmdRibClearIn, args, args[0])
}

const (
	fieldClearOutResent  = "resent"
	fieldClearOutRefused = "refused"
	fieldClearOutPeers   = "peers"
)

// ribFromDisabledResender is the narrow optional reactor capability satisfied
// by *reactorAPIAdapter to re-advertise Adj-RIB-Out for peers with `rib from
// disable` during `clear bgp rib out` (C-14, AC-20). instance is the network
// instance of the command, "" for the default one.
type ribFromDisabledResender interface {
	ResendRIBFromDisabledPeers(ctx context.Context, instance, rawSel string) (resent, refused, peers int, err error)
	ResendRIBFromDisabledPeersFamily(ctx context.Context, instance, rawSel string, filterFam family.Family) (resent, refused, peers int, err error)
}

// forwardRibClearOut hands the bgp-rib plugin the bound selector, then
// `family <name>` when a family was given, the words the plugin reads, and
// also asks the reactor to re-advertise matching peers with `rib from disable`
// (C-14, AC-20), summing resent, refused, and peers counts across both. A
// selector that names no peer of the network instance is refused, except
// selectorEveryPeer, which answers zero counts.
func forwardRibClearOut(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args, refusal := ribClearArgs(ctx, validated, cmdRibClearOut)
	if refusal != nil {
		return refusal, nil
	}
	sel, errResp, err := restrictRibClearSelector(ctx, args[0])
	if err != nil {
		return errResp, err
	}
	args[0] = sel
	fwdResp, fwdErr := ctx.Dispatcher().ForwardToPluginAfterEvents(boundValuesHandoff(ctx), cmdRibClearOut, args, args[0])

	resender, hasResender := ctx.Reactor().(ribFromDisabledResender)
	if !hasResender {
		return fwdResp, fwdErr
	}
	reactorResent, reactorRefused, reactorPeers, reactorErr := resendRIBFromDisabledForClearOut(ctx, resender, args)
	resp, err := combineClearOutResults(fwdResp, fwdErr, reactorResent, reactorRefused, reactorPeers, reactorErr)
	if err != nil {
		return resp, err
	}
	if resp.Status != plugin.StatusDone {
		return resp, nil
	}
	if reactorPeers > 0 {
		return resp, nil
	}
	// Every peer can be none: an instance that has only dynamic groups has no peer
	// until a member connects. No name was mistyped then.
	if args[0] == selectorEveryPeer {
		return resp, nil
	}
	// bgp-rib resends to configured peers alone, so a selector that names none of
	// them matched nothing there either.
	if len(plugindispatch.PeersMatching(ctx, peersel.ParseDefault(args[0]))) > 0 {
		return resp, nil
	}
	fault := clearOutNoPeer(effectiveInstance(ctx), args[0])
	return plugin.OperatorErrorResponse(fault), fault
}

// clearOutNoPeer is the refusal of a clear bgp rib out whose selector names no
// peer of the network instance it ran in.
func clearOutNoPeer(instance, rawSel string) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str(instanceCommand(cmdRibClearOut, instance)).Str(": no peer matches ").Str(rawSel)
	why.Str("no peer of the ")
	if instance == "" {
		why.Str("default network instance")
	} else {
		why.Str("network instance ").Str(instance)
	}
	why.Str(" has that address, name or AS, so nothing was resent")
	fix.Str("ze ").Str(instanceCommand("show bgp peer", instance))
	return opererr.New(problem.String(), why.String(), fix.String())
}

func resendRIBFromDisabledForClearOut(
	ctx *plugindispatch.CommandContext,
	resender ribFromDisabledResender,
	args []string,
) (resent, refused, peers int, err error) {
	reqCtx := ctx.RequestContext
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	instance := effectiveInstance(ctx)
	// args is the selector, then `family <name>` when one was given
	// (ribClearArgs), so the family name is the third word.
	if len(args) == 3 {
		filterFam, ok := family.LookupFamily(args[2])
		if !ok {
			cmdName := instanceCommand(cmdRibClearOut, instance)
			var problem, why, fix textbuf.Buffer
			problem.Str(cmdName).Str(": unknown address family ").Quoted(args[2])
			why.Str("the family argument must name a registered BGP address family")
			fix.Str(cmdName).Byte(' ').Str(args[0]).Str(" family ipv4/unicast")
			return 0, 0, 0, opererr.New(problem.String(), why.String(), fix.String())
		}
		return resender.ResendRIBFromDisabledPeersFamily(reqCtx, instance, args[0], filterFam)
	}
	return resender.ResendRIBFromDisabledPeers(reqCtx, instance, args[0])
}

func isRIBPluginAbsentError(err error) bool {
	if errors.Is(err, plugindispatch.ErrPluginProcessNotRunning) {
		return true
	}
	return errors.Is(err, plugindispatch.ErrUnknownCommand)
}

// clearOutBothFailed is the refusal of a clear bgp rib out that neither
// bgp-rib (fwdErr) nor the reactor (reactorErr) completed. Each failure may
// carry a fix of its own, and a refusal has one: bgp-rib's when it has one,
// because it holds the routes of every other peer, then the reactor's.
//
// bgp-rib's failure can be an answer that was lost or could not be read, after
// it resent the routes, so the reason says only what ze knows.
func clearOutBothFailed(fwdErr, reactorErr error) *opererr.Error {
	fix := "ze show errors"
	if refusal, operator := operatorErrorOf(reactorErr); operator {
		fix = refusal.Fix()
	}
	if refusal, operator := operatorErrorOf(fwdErr); operator {
		fix = refusal.Fix()
	}
	return opererr.Wrap(&clearOutFailures{forward: fwdErr, resend: reactorErr},
		"clear bgp rib out did not resend every route",
		"bgp-rib did not confirm that it resent its routes, and the reactor did not resend the routes of the peers with rib from disable",
		fix)
}

// operatorErrorOf answers the operator error err is, native or as the text an
// answer of bgp-rib carried.
func operatorErrorOf(err error) (refusal *opererr.Error, operator bool) {
	if native, found := errors.AsType[*opererr.Error](err); found {
		return native, true
	}
	rendered, notOne := opererr.FromRendered(err.Error())
	return rendered, notOne == nil
}

// clearOutFailures is the evidence of clearOutBothFailed: both failures, each
// without the fix line it may carry, so the refusal prints one.
type clearOutFailures struct {
	forward error
	resend  error
}

func (f *clearOutFailures) Error() string {
	var tb textbuf.Buffer
	return tb.Str("bgp-rib: ").Str(clearOutEvidence(f.forward)).
		Str("; reactor: ").Str(clearOutEvidence(f.resend)).String()
}

// Unwrap answers both failures, so a caller still finds the cause of each.
func (f *clearOutFailures) Unwrap() []error { return []error{f.forward, f.resend} }

// clearOutEvidence is the text of err. An operator error is its problem, then
// its reason and its cause in brackets, without its fix. The recursion ends
// with the chain of causes, which ze builds and never reads from outside.
func clearOutEvidence(err error) string {
	refusal, operator := operatorErrorOf(err)
	if !operator {
		return err.Error()
	}
	var tb textbuf.Buffer
	tb.Str(refusal.Problem()).Str(" (").Str(refusal.Why())
	if cause := refusal.Unwrap(); cause != nil {
		tb.Str(": ").Str(clearOutEvidence(cause))
	}
	return tb.Byte(')').String()
}

// noRIBConfigured reports whether fwdErr says that ze knows of no bgp-rib to
// run the command: no plugin registered it, and ze found none configured. A
// configured bgp-rib that stopped is refused with another cause, both before ze
// has released its commands and after.
func noRIBConfigured(fwdErr error) bool {
	if errors.Is(fwdErr, plugindispatch.ErrConfiguredPluginNotRunning) {
		return false
	}
	return errors.Is(fwdErr, plugindispatch.ErrUnknownCommand)
}

// stoppedRIBWarning is the warning beside the reactor's counts when the
// configured bgp-rib does not run: the counts then leave out every peer whose
// routes bgp-rib holds. A daemon that runs no bgp-rib has no such peer, so it
// gets no warning.
func stoppedRIBWarning(fwdErr error) []string {
	if noRIBConfigured(fwdErr) {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("bgp-rib did not resend its routes: ").Str(clearOutEvidence(fwdErr))
	if refusal, operator := operatorErrorOf(fwdErr); operator {
		tb.Str(". Run ").Str(refusal.Fix()).Str(", then run the clear again")
	}
	return []string{tb.String()}
}

// answeredFailure is the failure resp states, or nil when it states none. A
// command bgp-rib refused, and one that got no answer from it, come back as an
// error response with no Go error beside it.
func answeredFailure(resp *plugin.Response) error {
	if resp == nil {
		return nil
	}
	if resp.Error == "" {
		return nil
	}
	return errors.New(resp.Error)
}

// combineClearOutResults answers clear bgp rib out from bgp-rib's answer and the
// reactor's. A refresh the reactor postponed is not a failure: it is listed beside
// the counts, as bgp-rib lists its own.
func combineClearOutResults(
	fwdResp *plugin.Response,
	fwdErr error,
	reactorResent, reactorRefused, reactorPeers int,
	reactorErr error,
) (*plugin.Response, error) {
	var postponed []ribevents.PostponedRefresh
	if waits, waiting := errors.AsType[*ribevents.PostponedRefreshError](reactorErr); waiting {
		if waits.Failure == nil {
			postponed, reactorErr = waits.Postponed, nil
		}
	}
	if reactorErr != nil {
		if fwdErr == nil {
			fwdErr = answeredFailure(fwdResp)
		}
		if fwdErr != nil && !noRIBConfigured(fwdErr) {
			refusal := clearOutBothFailed(fwdErr, reactorErr)
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		return &plugin.Response{Status: plugin.StatusError, Error: reactorErr.Error()}, reactorErr
	}
	if fwdErr != nil {
		if reactorPeers > 0 && isRIBPluginAbsentError(fwdErr) {
			counts := clearOutCountsResponse(reactorResent, reactorRefused, reactorPeers, postponed)
			counts.Warnings = stoppedRIBWarning(fwdErr)
			return counts, nil
		}
		return fwdResp, fwdErr
	}
	if fwdResp == nil {
		return clearOutCountsResponse(reactorResent, reactorRefused, reactorPeers, postponed), nil
	}
	if fwdResp.Status != plugin.StatusDone {
		return fwdResp, nil
	}
	if reactorPeers == 0 && reactorResent == 0 && reactorRefused == 0 {
		return fwdResp, nil
	}
	merged, err := mergeClearOutResponse(fwdResp, reactorResent, reactorRefused, reactorPeers, postponed)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	return merged, nil
}

func clearOutCountsResponse(resent, refused, peers int, postponed []ribevents.PostponedRefresh) *plugin.Response {
	data := plugin.Map{
		fieldClearOutResent:  resent,
		fieldClearOutRefused: refused,
		fieldClearOutPeers:   peers,
	}
	if len(postponed) > 0 {
		data[ribevents.PostponedRefreshesKey] = postponed
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: data}
}

// appendPostponedRefreshes adds the reactor's postponed refreshes after those
// bgp-rib's answer lists. An answer with neither gets no list.
func appendPostponedRefreshes(answer plugin.Map, postponed []ribevents.PostponedRefresh) error {
	if len(postponed) == 0 {
		return nil
	}
	var rows []any
	if listed, present := answer[ribevents.PostponedRefreshesKey]; present {
		held, isList := listed.([]any)
		if !isList {
			return errors.New(`clear bgp rib out: the "postponed" field of bgp-rib's answer is not a list`)
		}
		rows = slices.Clone(held)
	}
	for _, row := range postponed {
		rows = append(rows, row)
	}
	answer[ribevents.PostponedRefreshesKey] = rows
	return nil
}

func mergeClearOutResponse(
	fwdResp *plugin.Response,
	reactorResent, reactorRefused, reactorPeers int,
	postponed []ribevents.PostponedRefresh,
) (*plugin.Response, error) {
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
	if err := appendPostponedRefreshes(merged, postponed); err != nil {
		return nil, err
	}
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
func forwardRibClearOutExcludingOwner(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args, refusal := ribClearOutExcludingOwnerArgsInInstance(validated, effectiveInstance(ctx))
	if refusal != nil {
		return refusal, nil
	}
	return ctx.Dispatcher().ForwardToPluginAfterEvents(boundValuesHandoff(ctx), cmdRibClearOutExcludingOwner, args, "*")
}

func ribClearOutExcludingOwnerArgs(validated command.ValidatedArgs) ([]string, *plugin.Response) {
	return ribClearOutExcludingOwnerArgsInInstance(validated, "")
}

func ribClearOutExcludingOwnerArgsInInstance(validated command.ValidatedArgs, instance string) ([]string, *plugin.Response) {
	owner, given := validated.Value("owner")
	if !given {
		return nil, ribClearOutExcludingOwnerRefusal(instance)
	}
	args := []string{"owner", owner}
	tokensMax := 2
	if family, given := validated.Value("family"); given {
		args = append(args, "family", family)
		tokensMax += 2
	}
	if len(validated.Tokens()) > tokensMax {
		return nil, ribClearOutExcludingOwnerRefusal(instance)
	}
	return args, nil
}

func ribClearOutExcludingOwnerRefusal(instance string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New("The original-owner replay exclusion is incomplete or has an unbound argument",
		"Replay must keep the exact original owner through both command judgements",
		"Use "+instanceCommand(cmdRibClearOutExcludingOwner, instance)+" owner <nonzero owner> [family <afi/safi>]"))
}

// boundValuesHandoff answers the context a forwarder hands the plugin when the
// forwarded arguments state every value the dispatcher bound: the caller's,
// with no selector bound. The clear forwarders state the selector first, then
// `family <name>` on clear bgp rib out (rib_commands.go), and a positional
// proxy (positionalArgs) states each leaf's value, one typed inside the
// command's path included (`request bgp adj-rib-in replay peer 127.0.0.2 0`
// binds the peer leaf from the path word peer).
// The hand-off judges those arguments against the plugin's path with the
// context's bound selectors too (routeToProcess, route R9), and a value stated
// twice leaves its positional copy for the next leaf: `clear bgp rib out *` was
// refused as an invalid family, and `replay peer 127.0.0.2 0` as an invalid
// max-msg-id. The copy keeps the caller's own binding intact for anything that
// reads it after the handler.
func boundValuesHandoff(ctx *plugindispatch.CommandContext) *plugindispatch.CommandContext {
	handoff := *ctx
	handoff.Selectors = nil
	return &handoff
}

// ribClearArgs answers the arguments the bgp-rib plugin reads for a clear bgp
// rib command: the bound selector first, then `family <name>` when a family
// was given (only clear bgp rib out declares one). A call with no selector
// answers the refusal instead, and no arguments.
func ribClearArgs(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs, path string) ([]string, *plugin.Response) {
	cmdName := instanceCommand(path, effectiveInstance(ctx))
	selector, found := ribClearSelector(ctx)
	if !found {
		return nil, ribClearMissingSelector(cmdName)
	}
	args := []string{selector}
	// The tokens a whole form leaves are the selector, then `family <name>`
	// when one was given. A token beyond those was bound to no leaf, so the
	// forwarder cannot say what it means: dropping it would replay every
	// family for an operator who named one, so the call is refused instead.
	// The family is forwarded after its keyword: the hand-off judges these
	// arguments against the plugin's path, whose family leaf is keyword-only
	// (ze-rib-cmd.yang), so a bare family would be refused there as a word
	// the command does not take.
	tokensMax := 1
	if family, given := validated.Value(ribClearFamilyLeaf); given {
		args = append(args, ribClearFamilyLeaf, family)
		tokensMax = 3
	}
	if len(validated.Tokens()) > tokensMax {
		return nil, ribClearExtraToken(cmdName, path == cmdRibClearOut)
	}
	return args, nil
}

// ribClearExtraToken refuses a clear whose tail holds a token no leaf took,
// the shape `clear bgp rib out * ipv4/unicast` has, and names the form that
// states the family by its keyword.
func ribClearExtraToken(cmdName string, hasFamily bool) *plugin.Response {
	var tb textbuf.Buffer
	tb.Str(cmdName).Str(" takes a peer selector")
	if hasFamily {
		tb.Str(" and an optional family typed after its keyword: ").Str(cmdName).Str(" * family ipv4/unicast")
	} else {
		tb.Str(" and nothing after it: ").Str(cmdName).Str(" *")
	}
	return &plugin.Response{Status: plugin.StatusError, Error: tb.String()}
}

func forwardRibFastpath(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibFastpath, args, ctx.PeerSelector())
}

func forwardFleetSourceBGPRIB(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdFleetSourceBGPRIB, args, ctx.PeerSelector())
}
