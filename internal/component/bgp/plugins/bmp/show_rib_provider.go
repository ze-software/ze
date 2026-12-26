// Design: docs/architecture/api/commands.md -- per-command declarations: protocol providers (the bmp provider of show rib)
// Related: cmd_show.go -- engine-side RPC registrations of the BMP package
// Related: cmd_show_view.go -- show bmp | rib branch dispatching the same bgp-rib command

package bmp

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ribProviderCommand is the command BMP answers for as a protocol provider;
// its owner, sysrib, opened it to providers.
const ribProviderCommand = "show rib"

// cmdBMPRIBProviderQuery is the hidden RPC of the bmp provider of show rib:
// the dispatcher forwards a show rib line that selects protocol bmp to it, and
// refuses it when typed directly. It is this package's engine-side registration
// alone; no plugin declares it, so it answers whenever ze_bmp is linked, even
// when bgp-bmp is not running.
const cmdBMPRIBProviderQuery = "request bmp rib provider-query"

// wireBMPRIBProviderQuery is the wire method bound to cmdBMPRIBProviderQuery
// in ze-bmp-cmd.yang.
const wireBMPRIBProviderQuery = "ze-bgp:bmp-rib-provider-query"

// cmdBGPRIBQueryRoutes is the hidden plugin command bgp-rib serves for route
// queries. Both forwardBMPRIBProviderQuery and the `show bmp | rib` branch
// target it with `| limit protocol bmp` so the two spellings share one
// producer and never recurse.
const cmdBGPRIBQueryRoutes = "request bgp rib query-routes"

// The views the bmp provider adds to show rib: BMP's own status, summary,
// count and AS-path graph reductions answered by bgp-rib over the bmp protocol
// namespace. show rib's shared views (| best, | hidden, | ecmp, | totals,
// | histogram) belong to show rib and are forwarded without being declared
// here; BGP-only views (| received, | advertised, | reason, | adj-rib-in,
// | pre-policy, | candidates, | sent-received) stay absent so partition
// refuses them naming bgp as owner.
const (
	pipeOpCount = "count"
	pipeOpGraph = "graph"
)

// The `| limit` keys the bmp provider adds to show rib's shared keys
// (ribrows.KeyFamily and the rest, which a provider may not declare again).
const (
	limitKeyPeer      = "peer"
	limitKeyASN       = "asn"
	limitKeyPath      = "path"
	limitKeyRegexp    = "regexp"
	limitKeyCommunity = "community"
)

// The value kinds the provider's keys and redirect name, registered by
// internal/component/bgp/plugin and internal/component/sysrib. A kind is named
// rather than imported; the registry walk refuses any unregistered kind.
const (
	valueKindPeerSelection    = "peer-selection"
	valueKindASNumber         = "as-number"
	valueKindRIBPathPattern   = "rib-path-pattern"
	valueKindASPathRegexp     = "as-path-regexp"
	valueKindCommunity        = "community"
	valueKindAddressFamily    = "address-family"
	valueKindIPPrefixFragment = "ip-prefix-fragment"
	valueKindMistypedIPForm   = "mistyped-ip-form"
)

// The sentences the entries of the provider's leftover-word redirect give a
// refusal's why.
const (
	whyWordIsAddress   = "An IP address selects the routes of the longest prefix containing it with | limit longest-match"
	whyWordIsPrefix    = "An IP prefix selects the routes of exactly that prefix with | limit exact"
	whyWordIsFragment  = "The start of an IP prefix selects the routes whose prefix begins with it with | limit prefix"
	whyWordIsASN       = "A number that cannot begin an IP prefix is read as an AS number, and | limit asn selects the routes learned from the peers in that AS"
	whyWordIsFamily    = "An address family selects routes with | limit family"
	whyWordIsCommunity = "A community selects routes with | limit community"
	whyWordIsPeer      = "A word that is not an IP address, an IP prefix or the start of one is read as a peer, and | limit peer selects the routes of the peers it names"
)

// The fields of the bmp provider's answer named beside the core keys of a
// show rib row (registerBMPProviderAnswer).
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

// bmpRIBProvider is the bmp provider of show rib: keyed by the protocol name
// registered with redistevents (`bmp`), answering through
// cmdBMPRIBProviderQuery. Families stays empty because BMP carries BGP UPDATEs
// of any address family bgp-rib stores, so show rib's `| limit family` accepts
// every registered family in the build without narrowing to an init-order
// snapshot.
func bmpRIBProvider() command.ProtocolProvider {
	return command.ProtocolProvider{
		Command:       ribProviderCommand,
		Protocol:      protocolBMP,
		HiddenCommand: cmdBMPRIBProviderQuery,
		Keys:          bmpRIBProviderKeys(),
		Views:         bmpRIBProviderViews(),
		Redirect:      bmpRIBProviderRedirect(),
	}
}

// bmpRIBProviderKeys answers the `| limit` keys BMP adds, each with the value
// kind that judges its value.
func bmpRIBProviderKeys() []command.ProviderKey {
	return []command.ProviderKey{
		{Key: limitKeyPeer, Kind: valueKindPeerSelection},
		{Key: limitKeyASN, Kind: valueKindASNumber},
		{Key: limitKeyPath, Kind: valueKindRIBPathPattern},
		{Key: limitKeyRegexp, Kind: valueKindASPathRegexp},
		{Key: limitKeyCommunity, Kind: valueKindCommunity},
	}
}

// bmpRIBProviderViews answers the views BMP adds to show rib.
func bmpRIBProviderViews() []command.PipeFilter {
	return []command.PipeFilter{
		{Name: pipeOpStatus, Description: "Show BMP RIB status and route counts", Argument: command.ArgNone},
		{Name: pipeOpSummary, Description: "Show compact BMP RIB totals without dumping routes", Argument: command.ArgNone},
		{Name: pipeOpCount, Description: "Count matching BMP routes without serializing rows", Argument: command.ArgNone},
		{Name: pipeOpGraph, Description: "Render AS-path topology graph", ReplacesAnswer: true},
	}
}

// bmpRIBProviderRedirect answers BMP's leftover-word redirect: show rib's IP
// forms first, then BMP's narrowing keys, matching the bgp provider's order.
func bmpRIBProviderRedirect() []command.RedirectEntry {
	return []command.RedirectEntry{
		{Key: ribrows.KeyLongestMatch, Why: whyWordIsAddress},
		{Key: ribrows.KeyExact, Why: whyWordIsPrefix},
		{Key: ribrows.KeyPrefix, Kind: valueKindIPPrefixFragment, Why: whyWordIsFragment},
		{Key: limitKeyASN, Kind: valueKindASNumber, Why: whyWordIsASN},
		{Key: ribrows.KeyFamily, Kind: valueKindAddressFamily, Why: whyWordIsFamily},
		{Key: limitKeyCommunity, Kind: valueKindCommunity, Why: whyWordIsCommunity},
		{Kind: valueKindMistypedIPForm},
		{Key: limitKeyPeer, Kind: valueKindPeerSelection, Why: whyWordIsPeer},
	}
}

// registerBMPProviderAnswer declares the shape, column orders, address fields
// and attribute table cells of the bmp provider's hidden command, matching the
// show rib row contract and bgp-rib's status/route answers.
func registerBMPProviderAnswer() {
	command.RegisterShape([]string{cmdBMPRIBProviderQuery}, command.ShapeTab)
	command.RegisterColumns([]string{cmdBMPRIBProviderQuery},
		command.ColumnOrder(ribrows.CoreColumns()),
		command.ColumnOrder{
			"running", "peers", "routes-in", "routes-out", "stale-routes",
			"route-counts", "route-counts-by-owner", "gr-state",
		},
	)
	command.RegisterAddressFields([]string{cmdBMPRIBProviderQuery}, fieldAddress, fieldPeer, ribrows.KeyNextHop)
	command.RegisterTableCells([]string{cmdBMPRIBProviderQuery},
		command.ChildFieldCell(fieldASPath, attributeValueKey),
		command.ChildFieldCell(fieldOrigin, attributeValueKey),
		command.ChildFieldCell(fieldLocalPref, attributeValueKey),
		command.ChildFieldCell(fieldMED, attributeValueKey),
		command.ChildFieldCell(fieldCommunities, attributeValueKey),
		command.ChildFieldCell("large-community", attributeValueKey),
		command.ChildFieldCell("extended-community", attributeValueKey),
	)
}

// bmpNoMatchingPeerSentinel is forwarded as `| limit peer` to bgp-rib when
// `| limit asn` matches zero monitored peers (or bgp-bmp is not running) so
// bgp-rib returns the exact empty answer for rows, `| count`, `| totals`,
// `| histogram`, `| status`, and `| summary`. Leading NUL cannot appear in any
// real BMP peer key.
const bmpNoMatchingPeerSentinel = "\x00bmp-no-matching-peer"

// bmpASNFilter is a parsed `| limit asn` expression supporting RFC 5396
// notation (asn.Parse) and optional leading `!` negation.
type bmpASNFilter struct {
	number  uint32
	negated bool
}

func parseBMPASNFilter(raw string) (bmpASNFilter, error) {
	expr := strings.TrimSpace(raw)
	negated := false
	if strings.HasPrefix(expr, "!") {
		negated = true
		expr = expr[1:]
	}
	num, err := asn.Parse(expr)
	if err != nil {
		var problem textbuf.Buffer
		problem.Str("invalid AS number in | limit asn: ").Quoted(boundedBMPWord(raw))
		return bmpASNFilter{}, opererr.New(
			problem.String(),
			"An AS number is a 32-bit unsigned number in plain decimal (such as 65001) or asdot (such as 1.10), optionally prefixed with ! to exclude it.",
			"show rib bmp | limit asn 65001",
		)
	}
	return bmpASNFilter{number: num, negated: negated}, nil
}

func (f bmpASNFilter) matches(peerAS uint32) bool {
	if f.negated {
		return peerAS != f.number
	}
	return peerAS == f.number
}

// matchBMPPeerKeys resolves the sorted, deduplicated set of bgp-rib peer keys
// (both `rib-peer` and every `rib-feeds` stream key) belonging to monitored
// peers that satisfy every filter in asnExprs and every peer selector in
// peerSelectors. Returns []string{bmpNoMatchingPeerSentinel} when zero keys
// match so bgp-rib produces the exact empty answer for every view.
func matchBMPPeerKeys(peers []monitoredPeer, asnExprs, peerSelectors []string) ([]string, error) {
	asnFilters := make([]bmpASNFilter, 0, len(asnExprs))
	for _, raw := range asnExprs {
		parsed, err := parseBMPASNFilter(raw)
		if err != nil {
			return nil, err
		}
		asnFilters = append(asnFilters, parsed)
	}
	parsedPeers := make([]*selector.Selector, 0, len(peerSelectors))
	for _, raw := range peerSelectors {
		parsedPeers = append(parsedPeers, selector.ParseDefault(raw))
	}

	seen := make(map[string]struct{})
	var keys []string
	addKey := func(key string) {
		if key == "" {
			return
		}
		for _, sel := range parsedPeers {
			if sel.SelectorKind() == selector.KindASN {
				continue
			}
			if !sel.MatchesPeerKey(key) {
				return
			}
		}
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}

	for i := range peers {
		p := &peers[i]
		matched := true
		for _, af := range asnFilters {
			if !af.matches(p.PeerAS) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		for _, sel := range parsedPeers {
			if sel.SelectorKind() != selector.KindASN {
				continue
			}
			if !sel.MatchesPeerAS(p.PeerAS, true) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		addKey(p.RIBPeer)
		for _, feed := range p.RIBFeeds {
			addKey(feed.RIBPeer)
		}
	}
	if len(keys) == 0 {
		return []string{bmpNoMatchingPeerSentinel}, nil
	}
	slices.Sort(keys)
	return keys, nil
}

// queryBMPMonitoredPeers asks the running bgp-bmp plugin (internal or forked)
// for its monitored peer table via `show bmp | get peers`. Returns (nil, false,
// nil) when bgp-bmp is not running so `| limit asn` answers an empty route set
// rather than failing with ErrUnknownCommand for show bmp.
func queryBMPMonitoredPeers(d *plugindispatch.Dispatcher, ctx *plugindispatch.CommandContext) ([]monitoredPeer, bool, error) {
	resp, err := d.ForwardToPluginWithPipe(ctx, cmdShowBMP, nil, []command.PipeOperation{
		{Name: pipeOpGet, Args: []string{branchPeers}},
	}, "")
	if err != nil {
		// refuse-by-default: guards forwardBMPRIBProviderQuery -- bgp-bmp not running means zero monitored peers, which matchBMPPeerKeys maps to bmpNoMatchingPeerSentinel
		if errors.Is(err, plugindispatch.ErrUnknownCommand) {
			return nil, false, nil
		}
		return nil, false, err
	}
	raw, err := plugin.ResponseJSON(resp, nil)
	if err != nil {
		return nil, false, err
	}
	var envelope struct {
		Peers []monitoredPeer `json:"peers"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil, false, err
	}
	return envelope.Peers, true, nil
}

// forwardBMPRIBProviderQuery is the engine-side handler of
// request bmp rib provider-query. The dispatcher already stripped the selecting
// `| limit protocol bmp` stage before invoking this handler; we prepend it
// ahead of every received operation (shared keys, BMP keys, and shared/BMP
// views such as | best, | hidden, | ecmp, | totals, | count, | status,
// | summary, | histogram, | graph) and forward directly to bgp-rib's
// request bgp rib query-routes via ForwardToPluginWithPipe, never Dispatch.
//
// When received holds `| limit asn`, bgp-bmp owns the monitored peer AS table
// that bgp-rib lacks, so this handler queries `show bmp | get peers` (working
// identically whether bgp-bmp runs internal or forked), intersects any
// user-supplied `| limit peer`, and rewrites them into explicit `| limit peer`
// keys (including pre- and post-policy feeds, or bmpNoMatchingPeerSentinel when
// zero peers match or bgp-bmp is not running). When received holds no
// `| limit asn`, bgp-bmp is never contacted so show rib bmp answers even when
// bgp-bmp is not running.
func forwardBMPRIBProviderQuery(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if ctx == nil {
		return bmpRIBDispatcherUnavailable(), nil
	}
	d := ctx.Dispatcher()
	if d == nil {
		return bmpRIBDispatcherUnavailable(), nil
	}
	received := validated.PipeOperations()
	if len(received) == 0 {
		received = ctx.PipeOperations()
	}

	var asnExprs []string
	var peerSelectors []string
	for _, op := range received {
		if !strings.EqualFold(op.Name, ribrows.OperationLimit) {
			continue
		}
		if len(op.Args) != 2 {
			continue
		}
		switch strings.ToLower(op.Args[0]) {
		case limitKeyASN:
			asnExprs = append(asnExprs, op.Args[1])
		case limitKeyPeer:
			peerSelectors = append(peerSelectors, op.Args[1])
		}
	}

	if len(asnExprs) == 0 {
		ops := make([]command.PipeOperation, 0, len(received)+1)
		ops = append(ops, command.PipeOperation{
			Name: ribrows.OperationLimit,
			Args: []string{ribrows.KeyProtocol, protocolBMP},
		})
		ops = append(ops, received...)
		return d.ForwardToPluginWithPipe(ctx, cmdBGPRIBQueryRoutes, nil, ops, ctx.PeerSelector())
	}

	peers, _, err := queryBMPMonitoredPeers(d, ctx)
	if err != nil {
		return nil, err
	}
	matchedKeys, err := matchBMPPeerKeys(peers, asnExprs, peerSelectors)
	if err != nil {
		if oe, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(oe), nil
		}
		return nil, err
	}

	ops := make([]command.PipeOperation, 0, 1+len(matchedKeys)+len(received))
	ops = append(ops, command.PipeOperation{
		Name: ribrows.OperationLimit,
		Args: []string{ribrows.KeyProtocol, protocolBMP},
	})
	for _, key := range matchedKeys {
		ops = append(ops, command.PipeOperation{
			Name: ribrows.OperationLimit,
			Args: []string{limitKeyPeer, key},
		})
	}
	for _, op := range received {
		if strings.EqualFold(op.Name, ribrows.OperationLimit) && len(op.Args) == 2 {
			key := strings.ToLower(op.Args[0])
			if key == limitKeyASN {
				continue
			}
			if key == limitKeyPeer {
				continue
			}
		}
		ops = append(ops, op)
	}
	return d.ForwardToPluginWithPipe(ctx, cmdBGPRIBQueryRoutes, nil, ops, ctx.PeerSelector())
}

func bmpRIBDispatcherUnavailable() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"bmp: dispatcher unavailable",
		"the command context holds no dispatcher to reach the bgp-rib plugin",
		"ze show doctor",
	))
}
