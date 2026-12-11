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
	cmdRibShow                   = "show bgp rib"
	cmdRibClearIn                = "clear bgp rib in"
	cmdRibClearOut               = "clear bgp rib out"
	cmdRibClearOutExcludingOwner = "clear bgp rib out-excluding-owner"
	cmdRibInject                 = "request bgp rib inject"
	cmdRibWithdraw               = "request bgp rib withdraw"
	cmdRibRPF                    = "show bgp rib rpf"
	cmdRibFastpath               = "request bgp rib fastpath"
	// Hidden internal plumbing commands served by bgp-adj-rib-in and reached
	// from show bgp rib via | adj-rib-in, | pre-policy, and | adj-rib-in | status.
	cmdAdjRIBInQueryRoutes    = "request bgp adj-rib-in query-routes"
	cmdAdjRIBInQueryPrePolicy = "request bgp adj-rib-in query-pre-policy"
	cmdAdjRIBInQueryStatus    = "request bgp adj-rib-in query-status"
	// cmdFleetSourceBGPRIB is the hidden read-only fleet metric source forwarded
	// to the live bgp-rib plugin process.
	cmdFleetSourceBGPRIB = "show fleet source bgp-rib"
)

// Pipe operation names declared on show bgp rib.
const (
	pipeOpLimit        = "limit"
	pipeOpReceived     = "received"
	pipeOpAdvertised   = "advertised"
	pipeOpSent         = "sent"
	pipeOpSentReceived = "sent-received"
	pipeOpCandidates   = "candidates"
	pipeOpBest         = "best"
	pipeOpReason       = "reason"
	pipeOpAdjRIBIn     = "adj-rib-in"
	pipeOpPrePolicy    = "pre-policy"
	pipeOpStatus       = "status"
	pipeOpSummary      = "summary"
	pipeOpCount        = "count"
	pipeOpFirst        = "first"
	pipeOpLast         = "last"
	pipeOpMatch        = "match"
	pipeOpDepth        = "depth"
	pipeOpRecursive    = "recursive"
	pipeOpCIDROnly     = "cidr-only"
	pipeOpTotals       = "totals"
	pipeOpHistogram    = "histogram"
	pipeOpGraph        = "graph"
)

// The keys of a route row and status row, as the bgp-rib and bgp-adj-rib-in
// plugins write them and as the column orders and address-field lists below
// declare them.
const (
	fieldAddress     = "address"
	fieldPeer        = "peer"
	fieldBestPeer    = "best-peer"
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
	fieldAttributes  = "attributes"
)

// attributeValueKey is the key, inside a route attribute's JSON object, of the
// value a table column shows for that attribute.
const attributeValueKey = "value"

// rpfFamilyLeaf and rpfAddressLeaf are the mandatory leaves ze-rib-cmd.yang
// declares on show bgp rib rpf.
const (
	rpfFamilyLeaf  = "family"
	rpfAddressLeaf = "address"
)

// The `| limit` keys of show bgp rib that are not route-row field names.
const (
	limitKeyExact         = "exact"
	limitKeyCovering      = "covering"
	limitKeyPath          = "path"
	limitKeyRegexp        = "regexp"
	limitKeyCommunityList = "community-list"
	limitKeyASPathList    = "as-path-list"
	limitKeyProtocol      = "protocol"
)

// The value kinds the `| limit` keys of show bgp rib name, as
// internal/component/bgp/plugin registers them (ValueKindPeerSelection,
// ValueKindAddressFamily, ValueKindRoutePrefixText, ValueKindExactPrefix,
// ValueKindRIBPathPattern, ValueKindASPathRegexp, ValueKindCommunity,
// ValueKindRouteProtocol). A kind is named, never imported: the dispatcher
// resolves the name when it judges a value, and refuses a value whose key
// names a kind no package registered. `prefix` is the RIB's text filter (the
// routes whose prefix begins with the text), not an IP prefix.
const (
	valueKindPeerSelection   = "peer-selection"
	valueKindAddressFamily   = "address-family"
	valueKindRoutePrefixText = "route-prefix-text"
	valueKindExactPrefix     = "exact-prefix"
	valueKindRIBPathPattern  = "rib-path-pattern"
	valueKindASPathRegexp    = "as-path-regexp"
	valueKindCommunity       = "community"
	valueKindRouteProtocol   = "route-protocol"
)

// The why sentences of show bgp rib's retired spellings, as the handler gave
// them before the dispatcher judged the words typed after the command. The
// old scope words `in` and `out` had no sentence of their own: the handler
// refused them as words naming no subcommand, and as one word they would now
// be the `| limit prefix` text and answer no rows, so they are retired with
// the views that replaced them.
const (
	whyRetiredBestStatus = "Best-path status moved onto show bgp rib as | best | status"
	whyRetiredProtocol   = "Per-protocol RIB filtering moved onto show bgp rib with | limit protocol <proto>"
	whyRetiredHelp       = "RIB introspection subcommands were retired in favor of the standard command help and status views"
	whyRetiredIn         = "Received routes are selected on show bgp rib with the | received view"
	whyRetiredOut        = "Advertised routes are selected on show bgp rib with the | advertised view"
	fixRetiredProtocol   = "show bgp rib | limit protocol <proto>"
	fixRetiredHelp       = `show command help "show bgp rib"`
	fixRetiredIn         = "show bgp rib | received"
	fixRetiredOut        = "show bgp rib | advertised"
)

func init() {
	registerPipeFilters()
	registerTailJudgment()

	pluginserver.RegisterRPCs(
		// Read-only commands (exposed via "ze show")
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-routes", Handler: forwardRibRoutes, PluginCommand: cmdRibShow},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-rpf", Handler: forwardRibRPF, PluginCommand: cmdRibRPF},
		// Write commands (never under "ze show")
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-clear-in", Handler: forwardRibClearIn, PluginCommand: cmdRibClearIn, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-clear-out", Handler: forwardRibClearOut, PluginCommand: cmdRibClearOut, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-clear-out-excluding-owner", Handler: forwardRibClearOutExcludingOwner, PluginCommand: cmdRibClearOutExcludingOwner},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-inject", Handler: forwardRibInject, PluginCommand: cmdRibInject},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-withdraw", Handler: forwardRibWithdraw, PluginCommand: cmdRibWithdraw},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-fastpath", Handler: forwardRibFastpath, PluginCommand: cmdRibFastpath},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:fleet-source-bgp-rib", Handler: forwardFleetSourceBGPRIB, PluginCommand: cmdFleetSourceBGPRIB},
	)
}

// registerPipeFilters declares the Stage 3 unified pipe operations, answer
// shapes, column orders, address fields, and canonical examples for show bgp rib
// and show bgp rib rpf. RegisterChildBoundary isolates show bgp rib so child
// commands such as show bgp rib rpf never inherit route filters or shapes.
func registerPipeFilters() {
	command.RegisterChildBoundary(cmdRibShow, nil)

	command.RegisterPipeFilters([]string{cmdRibShow},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow routes by peer, family, prefix, exact, covering, path, regexp, community, policy list, or protocol",
			Argument:    command.ArgText,
			Keys: []string{
				fieldPeer, fieldFamily, fieldPrefix, limitKeyExact, limitKeyCovering,
				limitKeyPath, limitKeyRegexp, fieldCommunities, limitKeyCommunityList, limitKeyASPathList, limitKeyProtocol,
			},
			KeyKinds: map[string]string{
				fieldPeer:             valueKindPeerSelection,
				fieldFamily:           valueKindAddressFamily,
				fieldPrefix:           valueKindRoutePrefixText,
				limitKeyExact:         valueKindExactPrefix,
				limitKeyCovering:      command.ValueKindIPAddressNoZone,
				limitKeyPath:          valueKindRIBPathPattern,
				limitKeyRegexp:        valueKindASPathRegexp,
				fieldCommunities:      valueKindCommunity,
				limitKeyCommunityList: command.ValueKindName,
				limitKeyASPathList:    command.ValueKindName,
				limitKeyProtocol:      valueKindRouteProtocol,
			},
		},
		command.PipeFilter{Name: pipeOpReceived, Description: "Select received routes"},
		command.PipeFilter{Name: pipeOpAdvertised, Description: "Select advertised routes"},
		command.PipeFilter{Name: pipeOpSent, Description: "Select advertised routes, another spelling of advertised"},
		command.PipeFilter{Name: pipeOpSentReceived, Description: "Select received and advertised routes, the default"},
		command.PipeFilter{Name: pipeOpCandidates, Description: "Select accepted and locally originated route candidates"},
		command.PipeFilter{Name: pipeOpBest, Description: "Show the winning best path for each prefix"},
		command.PipeFilter{Name: pipeOpReason, Description: "Explain best-path selection (RFC 4271 Section 9.1.2)"},
		command.PipeFilter{Name: pipeOpAdjRIBIn, Description: "Show raw Adj-RIB-In routes from bgp-adj-rib-in"},
		command.PipeFilter{Name: pipeOpPrePolicy, Description: "Show pre-import routes retained by bgp-adj-rib-in"},
		command.PipeFilter{Name: pipeOpStatus, Description: "Show RIB or Adj-RIB-In status, peer counts, and graceful restart state", Argument: command.ArgNone},
		command.PipeFilter{Name: pipeOpSummary, Description: "Show compact RIB totals without dumping routes", Argument: command.ArgNone},
		command.PipeFilter{Name: pipeOpCount, Description: "Count matching routes without serializing rows", Argument: command.ArgNone},
		command.PipeFilter{Name: pipeOpFirst, Description: "Take first N routes", Argument: command.ArgCount},
		command.PipeFilter{Name: pipeOpLast, Description: "Take last N routes", Argument: command.ArgCount},
		command.PipeFilter{Name: pipeOpMatch, Description: "Cross-field structured match", Argument: command.ArgText},
		command.PipeFilter{Name: pipeOpDepth, Description: "Expand nested structures and route provenance up to depth N", Argument: command.ArgCount},
		command.PipeFilter{Name: pipeOpRecursive, Description: "Expand all nested structures including route provenance", Argument: command.ArgNone},
		command.PipeFilter{Name: pipeOpCIDROnly, Description: "Select IPv4 unicast routes with non-classful masks"},
		command.PipeFilter{Name: pipeOpTotals, Description: "Count distinct destinations and individual matching paths"},
		command.PipeFilter{Name: pipeOpHistogram, Description: "Count routes by family and prefix length"},
		command.PipeFilter{Name: pipeOpGraph, Description: "Render AS-path topology graph"},
	)

	// show bgp rib rpf answers a single Loc-RIB lookup document and takes no
	// RIB route filters.
	command.RegisterPipeFilters([]string{cmdRibRPF})

	command.RegisterShape([]string{cmdRibShow}, command.ShapeTab)
	command.RegisterColumns([]string{cmdRibShow},
		command.ColumnOrder{
			fieldAddress, fieldPeer, fieldDirection, fieldFamily, fieldPrefix,
			fieldPathID, fieldNextHop, fieldASPath, fieldOrigin, fieldLocalPref,
			fieldMED, fieldCommunities, fieldAttributes,
		},
		command.ColumnOrder{
			fieldFamily, fieldPrefix, fieldBestPeer, "multipath-peers", fieldAttributes,
		},
		command.ColumnOrder{
			"running", "peers", "routes-in", "routes-out", "stale-routes",
			"route-counts", "route-counts-by-owner", "gr-state",
		},
	)
	command.RegisterTableColumnValues([]string{cmdRibShow},
		map[string]string{
			fieldASPath: attributeValueKey, fieldOrigin: attributeValueKey, fieldLocalPref: attributeValueKey,
			fieldMED: attributeValueKey, fieldCommunities: attributeValueKey,
			"large-community": attributeValueKey, "extended-community": attributeValueKey,
		})
	command.RegisterTableColumnValues([]string{cmdRibRPF}, nil)

	// Declare address fields covering route rows, best-path rows, Adj-RIB-In
	// rows, and status row arrays so | resolve and | origin walk them uniformly.
	command.RegisterAddressFields([]string{cmdRibShow}, fieldAddress, fieldPeer, fieldBestPeer, fieldNextHop)
	command.RegisterExamples([]string{cmdRibShow},
		command.CommandExample{
			Command: "show bgp rib | best | limit family ipv4/unicast | reason",
			Summary: "Explain best-path selection for IPv4 unicast routes",
		},
		command.CommandExample{
			Command: "show bgp rib | limit peer edge1 | limit prefix 192.0.2.0/24",
			Summary: "Show routes for one peer matching a prefix",
		},
		command.CommandExample{
			Command: "show bgp rib | limit exact 192.0.2.0/24 | recursive",
			Summary: "Show route provenance, advertisements, and best-path detail for one prefix",
		},
		command.CommandExample{
			Command: "show bgp rib | status",
			Summary: "Show RIB peer counts, route totals, and graceful restart state",
		},
		command.CommandExample{
			Command: "show bgp rib | adj-rib-in | limit peer edge1",
			Summary: "Show raw Adj-RIB-In routes for one peer",
		},
	)

	command.RegisterShape([]string{cmdRibRPF}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdRibRPF},
		command.ColumnOrder{
			"source", fieldFamily, "found",
			"matched-prefix", fieldNextHop, "distance", "metric",
		},
	)
	command.RegisterAddressFields([]string{cmdRibRPF}, "source", fieldNextHop)
	command.RegisterExamples([]string{cmdRibRPF},
		command.CommandExample{
			Command: "show bgp rib rpf family ipv4/unicast address 192.0.2.1",
			Summary: "Run a reverse-path forwarding lookup in the Loc-RIB",
		},
	)

	// Hidden fleet source returns one SourceSnapshot document with no address
	// fields.
	command.RegisterShape([]string{cmdFleetSourceBGPRIB}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdFleetSourceBGPRIB})
}

// registerTailJudgment declares what the dispatcher needs to judge a word
// typed after show bgp rib (command.CanonicalLine): its default selector, the
// `| limit prefix` key, so `show bgp rib 192.0.2.0/24` runs as
// `show bgp rib | limit prefix 192.0.2.0/24` and `show bgp rib 10.0.` as
// `| limit prefix 10.0.` (the key is a text filter), and its retired
// spellings. A lone `status` or `best` is a view of the command and runs as
// `| status` or `| best`; a retired spelling and a second word are refused by
// the dispatcher, so no word reaches forwardRibRoutes. The retired spellings
// are matched before the default selector, so the old scope words `in` and
// `out` are refused with their views rather than taken as prefix text.
func registerTailJudgment() {
	command.RegisterDefaultSelector([]string{cmdRibShow}, command.SelectByKey(fieldPrefix))
	command.RegisterRetiredSpellings([]string{cmdRibShow},
		command.RetiredSpelling{Pattern: "best status", Why: whyRetiredBestStatus, Replacement: "show bgp rib | best | status"},
		command.RetiredSpelling{Pattern: "protocol", Why: whyRetiredProtocol, Replacement: fixRetiredProtocol},
		command.RetiredSpelling{Pattern: "protocol <protocol>", Why: whyRetiredProtocol, Replacement: "show bgp rib | limit protocol <protocol>"},
		command.RetiredSpelling{Pattern: "protocol *", Why: whyRetiredProtocol, Replacement: fixRetiredProtocol},
		command.RetiredSpelling{Pattern: "commands", Why: whyRetiredHelp, Replacement: fixRetiredHelp},
		command.RetiredSpelling{Pattern: "events", Why: whyRetiredHelp, Replacement: fixRetiredHelp},
		command.RetiredSpelling{Pattern: "help", Why: whyRetiredHelp, Replacement: fixRetiredHelp},
		command.RetiredSpelling{Pattern: "in", Why: whyRetiredIn, Replacement: fixRetiredIn},
		command.RetiredSpelling{Pattern: "out", Why: whyRetiredOut, Replacement: fixRetiredOut},
	)
}

// forwardRibRoutes dispatches `show bgp rib` across `bgp-rib` and
// `bgp-adj-rib-in` according to the validated pipe operations. show bgp rib
// declares no leaf, and the dispatcher rewrites or refuses every word typed
// after it (registerTailJudgment), so the handler reads only the pipes.
func forwardRibRoutes(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	if len(ops) == 0 && ctx != nil {
		ops = ctx.PipeOperations()
	}
	hasPrePolicy := command.HasPipeOperation(ops, pipeOpPrePolicy)
	hasAdjRIBIn := command.HasPipeOperation(ops, pipeOpAdjRIBIn)
	hasStatus := command.HasPipeOperation(ops, pipeOpStatus)
	hasSummary := command.HasPipeOperation(ops, pipeOpSummary)

	if hasPrePolicy {
		return forwardToAdjRIBIn(ctx, cmdAdjRIBInQueryPrePolicy)
	}
	if hasAdjRIBIn && (hasStatus || hasSummary) {
		return forwardToAdjRIBIn(ctx, cmdAdjRIBInQueryStatus)
	}
	if hasAdjRIBIn {
		return forwardToAdjRIBIn(ctx, cmdAdjRIBInQueryRoutes)
	}
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibShow, nil, ctx.PeerSelector())
}

// forwardToAdjRIBIn forwards an Adj-RIB-In view from show bgp rib to one of
// bgp-adj-rib-in's hidden internal plumbing commands and turns an absent plugin
// into an actionable opererr naming bgp-adj-rib-in.
func forwardToAdjRIBIn(ctx *pluginserver.CommandContext, targetCmd string) (*plugin.Response, error) {
	resp, err := ctx.Dispatcher().ForwardToPlugin(ctx, targetCmd, nil, ctx.PeerSelector())
	if err != nil && isAdjRIBInPluginAbsentError(err) {
		fault := opererr.Wrap(err,
			"Cannot inspect Adj-RIB-In because plugin bgp-adj-rib-in is not running",
			"Adj-RIB-In and pre-policy views require the bgp-adj-rib-in plugin process to be loaded and running",
			"Enable bgp-adj-rib-in in your BGP configuration and check its status with: ze show plugin list",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	return resp, err
}

func isAdjRIBInPluginAbsentError(err error) bool {
	if isRIBPluginAbsentError(err) {
		return true
	}
	return errors.Is(err, pluginserver.ErrPluginConnectionClosed)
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
	fam, hasFamily := validated.Value(rpfFamilyLeaf)
	if !hasFamily {
		fault := opererr.New(
			"show bgp rib rpf requires mandatory family and address leaves",
			"RPF lookup requires both an address family and a source IP address",
			"show bgp rib rpf family ipv4/unicast address 192.0.2.1",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	addr, hasAddr := validated.Value(rpfAddressLeaf)
	if !hasAddr {
		fault := opererr.New(
			"show bgp rib rpf requires mandatory family and address leaves",
			"RPF lookup requires both an address family and a source IP address",
			"show bgp rib rpf family ipv4/unicast address 192.0.2.1",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	args := []string{rpfFamilyLeaf, fam, rpfAddressLeaf, addr}
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibRPF, args, ctx.PeerSelector())
}

func forwardRibFastpath(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdRibFastpath, args, ctx.PeerSelector())
}

func forwardFleetSourceBGPRIB(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdFleetSourceBGPRIB, args, ctx.PeerSelector())
}
