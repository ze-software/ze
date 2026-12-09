// Design: docs/architecture/api/commands.md — BGP summary and capability handlers
// RFC: standards/rfc/short/rfc4271.md — NOTIFICATION code/subcode rendered as last-error (Section 4.5)
// Overview: peer.go — BGP peer lifecycle and introspection handlers

package peer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errFamilyArgumentIsEmpty = errors.New("family argument is empty")
)

func init() {
	registerFleetSourceBGPPeer()

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:overview", Handler: handleBgpOverview},
	)
}

// selectPeerViewPipe picks the single mutually exclusive view pipe operation
// (`status`, `summary`, `extensive`, `capabilities`, `statistics`, `history`,
// or `session-facts`) carried by validated, returning an operator error when
// two different views are chained.
func selectPeerViewPipe(validated command.ValidatedArgs, baseCommand string) (string, *plugin.Response, error) {
	selected := ""
	for _, op := range validated.PipeOperations() {
		name := strings.ToLower(op.Name)
		switch name {
		case pipeOpStatus, pipeOpSummary, pipeOpExtensive,
			pipeOpCapabilities, pipeOpStatistics, pipeOpHistory, pipeOpSessionFacts:
		default:
			continue
		}
		if selected != "" {
			if selected != name {
				fault := opererr.New(
					"conflicting peer view pipes: "+selected+" and "+name,
					"status, summary, extensive, capabilities, statistics, history, and session-facts each build a different view and cannot be combined in one pipe chain",
					baseCommand+" | "+selected,
				)
				return "", plugin.OperatorErrorResponse(fault), fault
			}
		}
		selected = name
	}
	return selected, nil, nil
}

// lastErrorString renders a peer's last NOTIFICATION for the "last-error"
// field. Returns "" when the peer has never sent or received one, so a healthy
// peer reports no error rather than a fabricated "none".
//
// A reason ze built and could not write carries the " (not sent)" qualifier.
// RFC 9384 Section 4: "When there is a total loss of connectivity between two
// BGP speakers, it may not have been possible for the Cease NOTIFICATION
// message to have been sent.  Even so, BGP speakers SHOULD provide this reason
// as part of their operational state." The qualifier is in the STRING because
// this field is also birdwatcher's `last_error`
// (internal/component/lg/handler_api.go), whose schema holds one string and no
// room for a second key. A caller that wants the distinction structured reads
// last-notification.direction on `show bgp | limit peer <address>`.
//
// RFC 4271 Section 4.5: "Error code / Error subcode". The rendering goes through
// message.Notification, whose NotifyErrorCode.String() maps unknown codes to
// "Unknown(N)" and unknown subcodes to "Subcode(N)" instead of echoing them, and
// which emits no Data bytes here because PeerInfo does not carry them. That
// bounding is load-bearing: last-error reaches the PUBLIC looking glass
// (lg/server.go query path), and code/subcode originate from a remote peer.
//
// A session ze closed by itself with no NOTIFICATION built, because the peer
// accepted no data for the write budget, has no NOTIFICATION to render. Its
// cause is the last error when it is the newer of the two records, in the
// fixed words of plugin.CloseCause, which carry no peer input.
func lastErrorString(p *plugin.PeerInfo) string {
	if closedWithoutNotification(p) {
		return p.LastCloseCause.String()
	}
	if p.LastNotifDirection == plugin.NotifNone {
		return ""
	}
	n := message.Notification{
		ErrorCode:    message.NotifyErrorCode(p.LastNotifCode),
		ErrorSubcode: p.LastNotifSubcode,
	}
	if p.LastNotifDirection == plugin.NotifSendFailed {
		return n.String() + " (not sent)"
	}
	return n.String()
}

// closedWithoutNotification reports whether the peer's last error is a close
// ze made with no NOTIFICATION built: such a close is recorded, and no
// NOTIFICATION record is newer than it.
func closedWithoutNotification(p *plugin.PeerInfo) bool {
	if p.LastCloseCause == plugin.CloseCauseNone {
		return false
	}
	if p.LastNotifDirection == plugin.NotifNone {
		return true
	}
	return !p.LastCloseCauseTime.Before(p.LastNotifTime)
}

// stateChangedString renders a peer's most recent FSM transition time as
// RFC3339. Returns "" for a peer that has never transitioned, so consumers show
// a blank rather than the zero epoch ("0001-01-01T00:00:00Z").
func stateChangedString(p *plugin.PeerInfo) string {
	if p.LastStateChange.IsZero() {
		return ""
	}
	return p.LastStateChange.Format(time.RFC3339)
}

// cmdRibShow is the bgp-rib plugin's unified inspection command. Kept as a
// string constant, not an import: cmd/peer reaches the RIB plugin's per-peer
// route counts by runtime dispatch (`show bgp rib | status` with optional
// `| limit family <fam>`), preserving plugin self-containment, exactly as
// cmd/rib does. See ai/rules/plugins.md.
const cmdRibShow = "show bgp rib"

// ribRouteCount is a peer's Adj-RIB-In (in) and Adj-RIB-Out (out) size.
type ribRouteCount struct {
	In               int  `json:"in"`
	Out              int  `json:"out"`
	AcceptedPrefixes *int `json:"accepted-prefixes"`
	SentPrefixes     *int `json:"sent-prefixes"`
}

// ribRouteCountRow is one Stage 3 row emitted under `route-counts` (address)
// or `route-counts-by-owner` (owner) by `show bgp rib | status`.
type ribRouteCountRow struct {
	Address          string `json:"address"`
	Owner            string `json:"owner"`
	Peer             string `json:"peer"`
	In               int    `json:"in"`
	Out              int    `json:"out"`
	AcceptedPrefixes *int   `json:"accepted-prefixes"`
	SentPrefixes     *int   `json:"sent-prefixes"`
}

type ribStatusPayload struct {
	RouteCounts        []ribRouteCountRow `json:"route-counts"`
	RouteCountsByOwner []ribRouteCountRow `json:"route-counts-by-owner"`
	RIBEntries         *uint64            `json:"rib-entries"`
	RIBRecordBytes     *uint64            `json:"rib-record-bytes"`
	TableVersion       *uint64            `json:"table-version"`
}

type ribSummary struct {
	RouteCounts        map[string]ribRouteCount
	RouteCountsByOwner map[string]ribRouteCount
	RIBEntries         *uint64
	RIBRecordBytes     *uint64
	TableVersion       *uint64
}

// fetchRIBSummary asks the bgp-rib plugin for its per-peer and table counts via
// `show bgp rib | status` (or `show bgp rib | limit family <fam> | status` when
// famFilter is non-empty). Returns an empty snapshot when the plugin is not
// loaded or on any error, so the overview still renders — the route-count keys
// are omitted, never faked to 0.
func fetchRIBSummary(ctx *pluginserver.CommandContext, famFilter string) ribSummary {
	d := ctx.Dispatcher()
	if d == nil {
		return ribSummary{}
	}
	var line textbuf.Buffer
	line.Str(cmdRibShow)
	if famFilter != "" {
		line.Str(" | limit family ").Str(famFilter)
	}
	line.Str(" | status")

	subCtx := &pluginserver.CommandContext{
		Server:               ctx.Server,
		RequestContext:       ctx.Context(),
		Sender:               plugin.OperatorSender(),
		Username:             ctx.Username,
		RemoteAddr:           ctx.RemoteAddr,
		Authorizer:           ctx.Authorizer,
		RendersResidualChain: true,
	}
	resp, err := d.Dispatch(subCtx, line.String())
	if err != nil {
		return ribSummary{}
	}
	if resp == nil {
		return ribSummary{}
	}
	if resp.Status != plugin.StatusDone {
		return ribSummary{}
	}
	if raw, ok := resp.Data.(plugin.RawJSON); ok {
		return parseRIBSummary([]byte(raw))
	}
	if resp.Data == nil {
		return ribSummary{}
	}
	encoded, err := json.Marshal(resp.Data)
	// refuse-by-default: guards buildBgpOverviewResponse -- unavailable RIB snapshot leaves pointer fields nil so overview omits counts rather than faking zero
	if err != nil {
		return ribSummary{}
	}
	return parseRIBSummary(encoded)
}

func parseRIBSummary(raw []byte) ribSummary {
	var payload ribStatusPayload
	// refuse-by-default: guards buildBgpOverviewResponse -- unavailable RIB snapshot leaves pointer fields nil so overview omits counts rather than faking zero
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ribSummary{}
	}
	out := ribSummary{
		RIBEntries:     payload.RIBEntries,
		RIBRecordBytes: payload.RIBRecordBytes,
		TableVersion:   payload.TableVersion,
	}
	if payload.RouteCounts != nil {
		out.RouteCounts = make(map[string]ribRouteCount, len(payload.RouteCounts))
		for _, row := range payload.RouteCounts {
			if row.Address == "" {
				continue
			}
			out.RouteCounts[row.Address] = ribRouteCount{
				In:               row.In,
				Out:              row.Out,
				AcceptedPrefixes: row.AcceptedPrefixes,
				SentPrefixes:     row.SentPrefixes,
			}
		}
	}
	if payload.RouteCountsByOwner != nil {
		out.RouteCountsByOwner = make(map[string]ribRouteCount, len(payload.RouteCountsByOwner))
		for _, row := range payload.RouteCountsByOwner {
			if row.Owner == "" {
				continue
			}
			out.RouteCountsByOwner[row.Owner] = ribRouteCount{
				In:               row.In,
				Out:              row.Out,
				AcceptedPrefixes: row.AcceptedPrefixes,
				SentPrefixes:     row.SentPrefixes,
			}
		}
	}
	return out
}

// mergeRibRouteCounts keeps the birdwatcher compatibility names for path
// counts. Both received and accepted describe the post-import paths held by
// this RIB. The summary uses distinct accepted and sent prefixes instead.
func mergeRibRouteCounts(row map[string]any, key string, counts map[string]ribRouteCount) {
	c, ok := counts[key]
	if !ok {
		return
	}
	row["routes-received"] = c.In
	row["routes-accepted"] = c.In
	row["routes-sent"] = c.Out
	if c.AcceptedPrefixes != nil {
		row["accepted-prefixes"] = *c.AcceptedPrefixes
	}
	if c.SentPrefixes != nil {
		row["sent-prefixes"] = *c.SentPrefixes
	}
}

// maxFamilyArgLen caps the address-family argument echoed back in
// rejection messages so an unbounded operator string cannot be mirrored
// into the JSON response envelope.
const maxFamilyArgLen = 32

// familyArgRE constrains the address-family argument to the shape of
// an AFI/SAFI or a short form: lowercase letters, digits, slash,
// hyphen. Blocks shell meta, whitespace, and control chars from
// reaching the rejection message.
var familyArgRE = regexp.MustCompile(`^[a-z0-9/_-]+$`)

// handleBgpOverview answers the unified `show bgp` tree, all of its declared
// pipe views (`| status`, `| summary`, `| extensive`, `| capabilities`,
// `| statistics`, `| history`, `| session-facts`, `| get`, `| depth`,
// `| recursive`), server-side narrowing (`| limit peer`, `| limit family`),
// and actionable refusals for retired command paths.
func handleBgpOverview(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) > 0 {
		return refuseRetiredOrUnknownBgpPath(args)
	}

	families, errResp, err := parseLimitFamilies(validated)
	if err != nil {
		return errResp, err
	}
	selectors := peerLimitSelectors(validated)
	view, errResp, err := selectPeerViewPipe(validated, bgpBaseCommandWithLimits(selectors, families))
	if err != nil {
		return errResp, err
	}

	ops := validated.PipeOperations()
	getPaths := command.PipeGetPaths(ops)
	depth, recursive := command.PipeDepth(ops)

	// Top-level lazy branch re-rooting: `| get capabilities`, `| get statistics`,
	// `| get history`, and `| get session-facts` return identical data to their
	// short view names (`| capabilities`, `| statistics`, `| history`, `| session-facts`).
	if view == "" && len(getPaths) > 0 {
		switch strings.ToLower(getPaths[0]) {
		case pipeOpCapabilities, pipeOpStatistics, pipeOpHistory, pipeOpSessionFacts:
			view = strings.ToLower(getPaths[0])
			getPaths = getPaths[1:]
		}
	}

	if view == pipeOpSessionFacts {
		resp, sfErr := handleBgpPeerSessionFacts(ctx, selectors, families)
		if sfErr != nil {
			return resp, sfErr
		}
		return applyOverviewGetPaths(resp, getPaths)
	}

	authorizedPeers, authResp, authErr := authorizeLiveOverviewPeers(ctx)
	if authResp != nil {
		return authResp, authErr
	}
	peers := filterPeersBySelectors(authorizedPeers, selectors)
	peers = filterPeersByFamilies(peers, families)

	var selectedFamily family.Family
	if len(families) == 1 {
		selectedFamily = families[0]
	}

	var resp *plugin.Response
	switch view {
	case pipeOpStatus:
		resp = buildBgpStatusResponse(ctx.Reactor().Stats(), len(authorizedPeers), peers, selectedFamily)
	case pipeOpSummary:
		resp = buildBgpOverviewResponse(ctx, len(authorizedPeers), peers, selectedFamily, bgpOverviewOptions{
			compact: true,
		})
	case pipeOpCapabilities:
		resp = buildPeerCapabilitiesResponse(ctx.Reactor(), peers)
	case pipeOpStatistics:
		resp = buildPeerStatisticsResponse(peers)
	case pipeOpHistory:
		resp, err = buildPeerHistoryResponse(ctx.Reactor(), peers)
		if err != nil {
			return resp, err
		}
	default:
		opts := bgpOverviewOptions{
			includeHistory:      wantsLazyBranch(depth, recursive, getPaths, fieldHistory),
			includeSessionFacts: wantsLazyBranch(depth, recursive, getPaths, fieldSessionFacts),
		}
		resp = buildBgpOverviewResponse(ctx, len(authorizedPeers), peers, selectedFamily, opts)
	}

	return applyOverviewGetPaths(resp, getPaths)
}

func bgpBaseCommandWithLimits(selectors []string, families []family.Family) string {
	var tb textbuf.Buffer
	tb.Str(cmdBgp)
	for _, sel := range selectors {
		tb.Str(" | limit peer ").Str(sel)
	}
	for _, fam := range families {
		tb.Str(" | limit family ").Str(fam.String())
	}
	return tb.String()
}

func parseLimitFamilies(validated command.ValidatedArgs) ([]family.Family, *plugin.Response, error) {
	rawValues := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyFamily)
	if len(rawValues) == 0 {
		return nil, nil, nil
	}
	families := make([]family.Family, 0, len(rawValues))
	for _, raw := range rawValues {
		if err := validateFamilyArg(raw); err != nil {
			fault := opererr.Wrap(err,
				"invalid BGP family in | limit family",
				"Address family must use registered afi/safi notation such as ipv4/unicast.",
				"show bgp | limit family ipv4/unicast",
			)
			return nil, plugin.OperatorErrorResponse(fault), fault
		}
		fam, ok := family.LookupFamily(strings.ToLower(raw))
		if !ok {
			known := family.RegisteredFamilyNames()
			slices.Sort(known)
			fault := opererr.New(
				"unknown BGP family "+raw,
				"Registered address families are "+textbuf.Join(known, ", ")+".",
				"show bgp | limit family ipv4/unicast",
			)
			return nil, plugin.OperatorErrorResponse(fault), fault
		}
		if !slices.Contains(families, fam) {
			families = append(families, fam)
		}
	}
	return families, nil, nil
}

// filterPeersByFamilies returns allPeers unchanged when families is empty, or
// only the peers that configured or negotiated every family in families.
func filterPeersByFamilies(allPeers []plugin.PeerInfo, families []family.Family) []plugin.PeerInfo {
	if len(families) == 0 {
		return allPeers
	}
	matched := make([]plugin.PeerInfo, 0, len(allPeers))
	for i := range allPeers {
		p := &allPeers[i]
		ok := true
		for _, fam := range families {
			if !slices.Contains(p.NegotiatedFamilies, fam) && !slices.Contains(p.ConfiguredFamilies, fam) {
				ok = false
				break
			}
		}
		if ok {
			matched = append(matched, allPeers[i])
		}
	}
	return matched
}

// wantsLazyBranch reports whether the caller asked to expand branch via
// `| recursive`, `| depth >= 2`, or a `| get` dot-path referencing branch.
func wantsLazyBranch(depth int, recursive bool, getPaths []string, branch string) bool {
	if recursive {
		return true
	}
	if depth >= 2 {
		return true
	}
	for _, p := range getPaths {
		for seg := range strings.SplitSeq(p, ".") {
			if strings.EqualFold(seg, branch) {
				return true
			}
		}
	}
	return false
}

// refuseRetiredOrUnknownBgpPath refuses retired `show bgp` subcommands with
// actionable `opererr` errors naming their exact Stage 3 replacement, and
// refuses any other unknown token with a bounded path quoting operator input.
func refuseRetiredOrUnknownBgpPath(args []string) (*plugin.Response, error) {
	first := strings.ToLower(args[0])
	switch first {
	case "peer":
		return refuseRetiredPeerPath(args)
	case "health":
		return retiredBgpPathError(args[:1],
			"BGP speaker health moved onto show bgp as the | status pipe view",
			"show bgp | status",
		)
	case fieldFamily:
		fix := retiredFamilyFix(args[1:])
		return retiredBgpPathError(args[:min(len(args), 3)],
			"BGP address-family scoping moved onto show bgp with | limit family <afi/safi>",
			fix,
		)
	case pipeOpSummary:
		fix := "show bgp | summary"
		if fam := retiredFamilyToken(args[1:]); fam != "" {
			fix = "show bgp | limit family " + fam + " | summary"
		}
		return retiredBgpPathError(args[:min(len(args), 2)],
			"BGP summary moved onto show bgp as the | summary pipe view",
			fix,
		)
	case "adj-rib-in":
		return refuseRetiredAdjRIBInPath(args)
	case "rpki":
		if r, ok := matchRetiredRPKIPath(args); ok {
			return retiredBgpPathError(r.tokens, r.why, r.fix)
		}
	case "rs":
		if r, ok := matchRetiredRSPath(args); ok {
			return retiredBgpPathError(r.tokens, r.why, r.fix)
		}
	case "irr":
		if r, ok := matchRetiredIRRPath(args); ok {
			return retiredBgpPathError(r.tokens, r.why, r.fix)
		}
	}
	if fam := retiredBareFamilyToken(args); fam != "" {
		return retiredBgpPathError(args[:min(len(args), 2)],
			"BGP address-family scoping moved onto show bgp with | limit family <afi/safi>",
			"show bgp | limit family "+fam,
		)
	}
	return unknownBgpPath(args[:min(len(args), 2)])
}

func refuseRetiredAdjRIBInPath(args []string) (*plugin.Response, error) {
	if len(args) >= 2 && strings.EqualFold(args[1], pipeOpStatus) {
		return retiredBgpPathError(args[:2],
			"Adj-RIB-In status moved onto show bgp rib as | adj-rib-in | status",
			"show bgp rib | adj-rib-in | status",
		)
	}
	if len(args) >= 2 && strings.EqualFold(args[1], "pre-policy") {
		return retiredBgpPathError(args[:2],
			"Pre-policy Adj-RIB-In routes moved onto show bgp rib as | pre-policy",
			"show bgp rib | pre-policy",
		)
	}
	return retiredBgpPathError(args[:1],
		"Adj-RIB-In inspection moved onto show bgp rib as the | adj-rib-in pipe view",
		"show bgp rib | adj-rib-in",
	)
}

type retiredPathRefusal struct {
	tokens []string
	why    string
	fix    string
}

func matchRetiredRPKIPath(args []string) (retiredPathRefusal, bool) {
	if len(args) < 2 {
		return retiredPathRefusal{}, false
	}
	switch strings.ToLower(args[1]) {
	case pipeOpStatus:
		return retiredPathRefusal{
			tokens: args[:2],
			why:    "RPKI status moved onto show bgp rpki as the | status pipe view",
			fix:    "show bgp rpki | status",
		}, true
	case pipeOpSummary:
		return retiredPathRefusal{
			tokens: args[:2],
			why:    "RPKI summary moved onto show bgp rpki as the | summary pipe view",
			fix:    "show bgp rpki | summary",
		}, true
	case "cache":
		return retiredPathRefusal{
			tokens: args[:2],
			why:    "RPKI cache servers moved onto show bgp rpki as the | cache pipe view",
			fix:    "show bgp rpki | cache",
		}, true
	case "roa":
		fix := "show bgp rpki | roas"
		if len(args) >= 3 {
			if tok := boundedBgpToken(args[2]); tok != "" {
				fix = "show bgp rpki | roas | limit prefix " + tok
			}
		}
		return retiredPathRefusal{
			tokens: args[:min(len(args), 3)],
			why:    "RPKI ROA inspection moved onto show bgp rpki | roas; narrow with | limit prefix <pfx> or | limit asn <asn>",
			fix:    fix,
		}, true
	case "aspa":
		fix := "show bgp rpki | aspas"
		if len(args) >= 3 {
			if tok := boundedBgpToken(args[2]); tok != "" {
				fix = "show bgp rpki | aspas | limit asn " + tok
			}
		}
		return retiredPathRefusal{
			tokens: args[:min(len(args), 3)],
			why:    "RPKI ASPA inspection moved onto show bgp rpki | aspas; narrow with | limit asn <asn>",
			fix:    fix,
		}, true
	default:
		return retiredPathRefusal{}, false
	}
}

func matchRetiredRSPath(args []string) (retiredPathRefusal, bool) {
	if len(args) < 2 {
		return retiredPathRefusal{}, false
	}
	switch strings.ToLower(args[1]) {
	case fieldPeers:
		return retiredPathRefusal{
			tokens: args[:2],
			why:    "Route server peer inspection moved onto bare show bgp rs",
			fix:    "show bgp rs",
		}, true
	case pipeOpStatus:
		return retiredPathRefusal{
			tokens: args[:2],
			why:    "Route server status moved onto show bgp rs as the | status pipe view",
			fix:    "show bgp rs | status",
		}, true
	default:
		return retiredPathRefusal{}, false
	}
}

func matchRetiredIRRPath(args []string) (retiredPathRefusal, bool) {
	if len(args) < 2 {
		return retiredPathRefusal{}, false
	}
	if !strings.EqualFold(args[1], "prefix") {
		return retiredPathRefusal{}, false
	}
	fix := "show bgp irr | get prefixes | limit peer <peer>"
	if len(args) >= 3 {
		if tok := boundedBgpToken(args[2]); tok != "" {
			fix = "show bgp irr | get prefixes | limit peer " + tok
		}
	}
	return retiredPathRefusal{
		tokens: args[:min(len(args), 3)],
		why:    "IRR per-peer prefix lists moved onto show bgp irr with | get prefixes | limit peer <peer>",
		fix:    fix,
	}, true
}

func boundedBgpToken(token string) string {
	token = strings.TrimSpace(token)
	if len(token) > maxFamilyArgLen {
		token = token[:maxFamilyArgLen]
	}
	for i := range len(token) {
		if token[i] < 0x21 {
			return ""
		}
		if token[i] == 0x7f {
			return ""
		}
	}
	return token
}

func refuseRetiredPeerPath(args []string) (*plugin.Response, error) {
	if len(args) >= 2 && strings.EqualFold(args[1], pipeOpHistory) {
		return retiredBgpPathError(args[:2],
			"peer FSM history moved onto show bgp; narrow by peer with | limit peer <sel>",
			"show bgp | history",
		)
	}
	if len(args) >= 3 && strings.EqualFold(args[2], pipeOpHistory) {
		return retiredBgpPathError(args[:3],
			"peer FSM history moved onto show bgp; narrow by peer with | limit peer <sel>",
			"show bgp | history",
		)
	}
	if len(args) >= 2 && strings.EqualFold(args[1], "rib") {
		return retiredBgpPathError(args[:2],
			"per-peer RIB inspection moved onto show bgp rib narrowed by | limit peer <sel>",
			"show bgp rib | limit peer <sel>",
		)
	}
	if len(args) >= 3 && strings.EqualFold(args[2], "rib") {
		return retiredBgpPathError(args[:3],
			"per-peer RIB inspection moved onto show bgp rib narrowed by | limit peer <sel>",
			"show bgp rib | limit peer <sel>",
		)
	}
	return retiredBgpPathError(args[:min(len(args), 2)],
		"peer inspection moved onto show bgp; narrow by peer with | limit peer <sel>",
		cmdBgp,
	)
}

func retiredFamilyFix(args []string) string {
	if fam := retiredFamilyToken(args); fam != "" {
		return "show bgp | limit family " + fam
	}
	return "show bgp | limit family <afi/safi>"
}

func retiredFamilyToken(args []string) string {
	if len(args) == 0 {
		return ""
	}
	if len(args) >= 2 && validateFamilyArg(args[0]) == nil && validateFamilyArg(args[1]) == nil {
		pair := strings.ToLower(args[0] + "/" + args[1])
		if _, ok := family.LookupFamily(pair); ok {
			return pair
		}
	}
	if isFamilyArg(args[0]) {
		return expandFamilyShorthand(strings.ToLower(args[0]))
	}
	return ""
}

func retiredBareFamilyToken(args []string) string {
	if len(args) == 1 && isFamilyArg(args[0]) {
		return expandFamilyShorthand(strings.ToLower(args[0]))
	}
	if len(args) == 2 && validateFamilyArg(args[0]) == nil && validateFamilyArg(args[1]) == nil {
		pair := strings.ToLower(args[0] + "/" + args[1])
		if _, ok := family.LookupFamily(pair); ok {
			return pair
		}
	}
	return ""
}

func boundedBgpPath(tokens []string) string {
	var path textbuf.Buffer
	path.Str(cmdBgp)
	for _, token := range tokens {
		if len(token) > maxFamilyArgLen {
			token = token[:maxFamilyArgLen]
		}
		path.Byte(' ').Str(token)
	}
	return path.String()
}

func retiredBgpPathError(tokens []string, why, fix string) (*plugin.Response, error) {
	var problem textbuf.Buffer
	problem.Quoted(boundedBgpPath(tokens)).Str(" is retired")
	fault := opererr.Wrap(pluginserver.ErrUnknownCommand, problem.String(), why, fix)
	return plugin.OperatorErrorResponse(fault), fault
}

// unknownBgpPath answers the refusal for tokens below `show bgp` that name no
// command, quoting the bounded path the operator typed.
//
// Every token lands in the response envelope, so each is bounded here.
// validateFamilyArg bounds its own for the same reason: it is operator input of
// any length.
func unknownBgpPath(tokens []string) (*plugin.Response, error) {
	var problem textbuf.Buffer
	problem.Quoted(boundedBgpPath(tokens)).Str(" names no subcommand")
	fault := opererr.Wrap(
		pluginserver.ErrUnknownCommand,
		problem.String(),
		"show bgp takes no positional arguments; use pipe views or check available commands",
		"ze help command",
	)
	return plugin.OperatorErrorResponse(fault), fault
}

// isFamilyArg reports whether in names a registered address family, in the full
// afi/safi form or in one of the shorthands expandFamilyShorthand accepts.
func isFamilyArg(in string) bool {
	if validateFamilyArg(in) != nil {
		return false
	}
	_, ok := family.LookupFamily(expandFamilyShorthand(strings.ToLower(in)))
	return ok
}

// applyOverviewGetPaths traverses any remaining `| get <dot-path>` operations
// over resp.Data, matching generic `| get` semantics.
func applyOverviewGetPaths(resp *plugin.Response, getPaths []string) (*plugin.Response, error) {
	if len(getPaths) == 0 {
		return resp, nil
	}
	if resp == nil {
		return nil, opererr.New("response is empty", "the overview handler produced no response", "ze show bgp")
	}
	if resp.Status != plugin.StatusDone {
		return resp, nil
	}
	raw, err := json.Marshal(resp.Data)
	if err != nil {
		return nil, err
	}
	var current any
	if err := json.Unmarshal(raw, &current); err != nil {
		return nil, err
	}
	for _, path := range getPaths {
		next, errResp, walkErr := traverseOverviewGetPath(current, path)
		if walkErr != nil {
			return errResp, walkErr
		}
		current = next
	}
	out, err := json.Marshal(current)
	if err != nil {
		return nil, err
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(out)}, nil
}

func traverseOverviewGetPath(root any, path string) (any, *plugin.Response, error) {
	segments := strings.Split(path, ".")
	current := root
	var prefix textbuf.Buffer
	for i, seg := range segments {
		switch node := current.(type) {
		case map[string]any:
			val, found := lookupOverviewMapKey(node, seg)
			if !found {
				errResp, err := overviewGetMissingKey(seg, prefix.String(), node)
				return nil, errResp, err
			}
			current = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				errResp, idxErr := overviewGetIndexError(seg, prefix.String(), len(node))
				return nil, errResp, idxErr
			}
			if idx < 0 {
				errResp, idxErr := overviewGetIndexError(seg, prefix.String(), len(node))
				return nil, errResp, idxErr
			}
			if idx >= len(node) {
				errResp, idxErr := overviewGetIndexError(seg, prefix.String(), len(node))
				return nil, errResp, idxErr
			}
			current = node[idx]
		default:
			errResp, err := overviewGetScalarError(seg, prefix.String())
			return nil, errResp, err
		}
		if i > 0 {
			prefix.Byte('.')
		}
		prefix.Str(seg)
	}
	return current, nil, nil
}

func lookupOverviewMapKey(m map[string]any, key string) (any, bool) {
	if val, ok := m[key]; ok {
		return val, true
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

func overviewGetMissingKey(seg, prefix string, obj map[string]any) (*plugin.Response, error) {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var problem, why, fix textbuf.Buffer
	problem.Str("get could not find field ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	if len(keys) == 0 {
		why.Str("The object at this level has no fields")
		fix.Str("show bgp | json")
	} else {
		why.Str("Available keys at this level: ").Join(keys, ", ")
		fix.Str("show bgp | get ")
		if prefix != "" {
			fix.Str(prefix).Byte('.')
		}
		fix.Str(keys[0])
	}
	fault := opererr.New(problem.String(), why.String(), fix.String())
	return plugin.OperatorErrorResponse(fault), fault
}

func overviewGetIndexError(seg, prefix string, length int) (*plugin.Response, error) {
	var problem, why, fix textbuf.Buffer
	problem.Str("get could not index list with ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	if length == 0 {
		why.Str("The list at this level is empty")
		fix.Str("show bgp | json")
	} else {
		why.Str("The list has ").Int(int64(length)).Str(" entries; valid indices are 0 to ").Int(int64(length - 1))
		fix.Str("show bgp | get ")
		if prefix != "" {
			fix.Str(prefix).Byte('.')
		}
		fix.Str("0")
	}
	fault := opererr.New(problem.String(), why.String(), fix.String())
	return plugin.OperatorErrorResponse(fault), fault
}

func overviewGetScalarError(seg, prefix string) (*plugin.Response, error) {
	var problem, why, fix textbuf.Buffer
	problem.Str("get cannot descend into ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	why.Str("The value at this level is a scalar and has no child fields")
	if prefix == "" {
		fix.Str("show bgp | json")
	} else {
		fix.Str("show bgp | get ").Str(prefix)
	}
	fault := opererr.New(problem.String(), why.String(), fix.String())
	return plugin.OperatorErrorResponse(fault), fault
}

const (
	summaryFieldBGPVersion         = "bgp-version"
	summaryFieldUpDown             = "up-down"
	summaryFieldEstablishedAt      = "established-at"
	summaryFieldMessagesReceived   = "messages-received"
	summaryFieldMessagesSent       = "messages-sent"
	summaryFieldAcceptedPrefixes   = "accepted-prefixes"
	summaryFieldSentPrefixes       = "sent-prefixes"
	summaryFieldAdministrativeDown = "administrative-down"
	summaryFieldFamilyNegotiated   = "family-negotiated"
)

// bgpSummaryPeerFields lists the 19 per-peer fields kept by the `| summary`
// override on `show bgp`.
var bgpSummaryPeerFields = []string{
	fieldAddress, fieldPeer, fieldRemoteAS, summaryFieldBGPVersion,
	fieldState, fieldPeerState, fieldStateReason,
	summaryFieldUpDown, summaryFieldEstablishedAt, summaryFieldMessagesReceived, summaryFieldMessagesSent,
	fieldIncomingQueueUpdates, fieldOutgoingQueueWorkItems, fieldOutgoingBufferBytes,
	summaryFieldAcceptedPrefixes, summaryFieldSentPrefixes, summaryFieldAdministrativeDown, summaryFieldFamilyNegotiated,
	fieldDescription,
}

func projectSummaryPeerRow(full map[string]any) map[string]any {
	projected := make(map[string]any, len(bgpSummaryPeerFields))
	for _, key := range bgpSummaryPeerFields {
		if val, ok := full[key]; ok {
			projected[key] = val
		}
	}
	return projected
}

type bgpOverviewOptions struct {
	compact             bool
	includeHistory      bool
	includeSessionFacts bool
}

// buildBgpOverviewResponse builds the unified `show bgp` speaker-and-peers tree
// (or its compact `| summary` projection). `peers` is always a JSON array where
// every row holds its IP under "address" and its configured name under "peer"
// when present.
func buildBgpOverviewResponse(
	ctx *pluginserver.CommandContext,
	peersConfigured int,
	peers []plugin.PeerInfo,
	selected family.Family,
	opts bgpOverviewOptions,
) *plugin.Response {
	scoped := selected != (family.Family{})
	var familyFilter string
	if scoped {
		familyFilter = selected.String()
	}
	reactor := ctx.Reactor()
	stats := reactor.Stats()
	rib := fetchRIBSummary(ctx, familyFilter)

	var historyProvider plugin.FSMHistoryProvider
	if opts.includeHistory {
		if hp, ok := reactor.(plugin.FSMHistoryProvider); ok {
			historyProvider = hp
		}
	}

	established := 0
	var peerOutgoingBufferBytes uint64
	peerOutgoingBuffersMeasured := true
	peerRows := make([]map[string]any, 0, len(peers))
	for i := range peers {
		p := &peers[i]
		negotiated := scoped && slices.Contains(p.NegotiatedFamilies, selected)
		if p.State == plugin.PeerStateEstablished {
			established++
		}
		if p.OutgoingBufferMeasured {
			peerOutgoingBufferBytes += p.OutgoingBufferBytes
		} else {
			peerOutgoingBuffersMeasured = false
		}
		// The description is what the operator wrote and nothing else: a peer
		// with no `description` leaf answers "", never its group or its name.
		row := map[string]any{
			fieldAddress:            p.Address.String(),
			fieldDescription:        p.Description,
			fieldGroup:              p.GroupName,
			fieldPeerType:           p.PeerType,
			"state-changed":         stateChangedString(p),
			"last-error":            lastErrorString(p),
			fieldUptime:             p.Uptime.Truncate(time.Second).String(),
			fieldUpdatesReceived:    p.UpdatesReceived,
			fieldUpdatesSent:        p.UpdatesSent,
			fieldKeepalivesReceived: p.KeepalivesReceived,
			fieldKeepalivesSent:     p.KeepalivesSent,
			fieldEORReceived:        p.EORReceived,
			fieldEORSent:            p.EORSent,
			fieldConnectionsDropped: p.ConnectionsDropped,
		}
		if p.Name != "" {
			row[fieldPeer] = p.Name
		}
		addSummarySessionFields(row, p)
		if scoped {
			row[summaryFieldFamilyNegotiated] = negotiated
		}
		setRemoteAS(row, p)
		addPeerFQDNRowFields(row, p.PeerHostname, p.PeerDomainName)
		mergeRibPeerCounts(row, p, &rib)
		if opts.compact {
			row = projectSummaryPeerRow(row)
		} else {
			addPeerDetailFields(row, p)
			if historyProvider != nil {
				row[fieldHistory] = buildPeerHistoryRows(historyProvider, p)
			}
			if opts.includeSessionFacts {
				row[fieldSessionFacts] = buildSessionFactsRow(p)
			}
		}
		peerRows = append(peerRows, row)
	}

	// Convert uint32 router-id to dotted-quad IP string. Note: 0 renders
	// as 0.0.0.0 before the reactor has chosen a router-id; inherited
	// behavior, not a regression.
	rid := stats.RouterID
	routerID := netip.AddrFrom4([4]byte{byte(rid >> 24), byte(rid >> 16), byte(rid >> 8), byte(rid)}).String()

	summary := plugin.Map{
		fieldRouterID:            routerID,
		fieldLocalAS:             asn.Of(stats.LocalAS),
		fieldUptime:              stats.Uptime.Truncate(time.Second).String(),
		fieldPeersConfigured:     peersConfigured,
		fieldPeersEstablished:    established,
		fieldPeersNotEstablished: len(peerRows) - established,
		fieldPeers:               peerRows,
	}
	if scoped {
		summary[fieldFamily] = familyFilter
		summary["peers-in-family"] = len(peerRows)
	}
	if peerOutgoingBuffersMeasured {
		summary[fieldPeerOutgoingBufferBytes] = peerOutgoingBufferBytes
	}
	if stats.PeerRecordSizeBytes != 0 {
		summary[fieldPeerRecordBytes] = uint64(len(peerRows)) * stats.PeerRecordSizeBytes
	}
	mergeRIBTableStats(summary, &rib)
	return &plugin.Response{Status: plugin.StatusDone, Data: summary}
}

func mergeRIBTableStats(summary plugin.Map, rib *ribSummary) {
	if rib.RIBEntries != nil {
		summary["rib-entries"] = *rib.RIBEntries
	}
	if rib.RIBRecordBytes != nil {
		summary[fieldRIBRecordBytes] = *rib.RIBRecordBytes
	}
	if rib.TableVersion != nil {
		summary["table-version"] = *rib.TableVersion
	}
}

const (
	fieldIncomingQueueUpdates    = "incoming-queue-updates"
	fieldOutgoingQueueWorkItems  = "outgoing-queue-work-items"
	fieldOutgoingBufferBytes     = "outgoing-buffer-bytes"
	fieldPeerOutgoingBufferBytes = "peer-outgoing-buffer-bytes"
	fieldPeerRecordBytes         = "peer-record-bytes"
	fieldRIBRecordBytes          = "rib-record-bytes"
)

func addSummarySessionFields(row map[string]any, p *plugin.PeerInfo) {
	const bgpVersion = 4
	row["bgp-version"] = bgpVersion
	addPeerStateFields(row, p)
	row[fieldLocalAS] = asn.Of(p.LocalAS)
	row["administrative-down"] = p.AdministrativeDown
	row[fieldConnectionsEstablished] = p.ConnectionsEstablished
	if p.WireMessagesMeasured {
		row["messages-received"] = p.WireMessagesReceived
		row["messages-sent"] = p.WireMessagesSent
	}
	if p.SessionMessagesMeasured {
		row["session-messages-received"] = p.SessionMessagesReceived
		row["session-messages-sent"] = p.SessionMessagesSent
	}
	if p.IncomingQueueMeasured {
		row[fieldIncomingQueueUpdates] = p.IncomingQueueUpdates
	}
	if p.OutgoingQueueMeasured {
		row[fieldOutgoingQueueWorkItems] = p.OutgoingQueueWorkItems
	}
	if p.OutgoingBufferMeasured {
		row[fieldOutgoingBufferBytes] = p.OutgoingBufferBytes
	}
	row["up-down"] = "never"
	switch {
	case !p.EstablishedAt.IsZero():
		row["established-at"] = p.EstablishedAt.UTC().Format(time.RFC3339Nano)
		row["up-down"] = p.Uptime.Truncate(time.Second).String()
	case p.State == plugin.PeerStateEstablished:
		row["up-down"] = "unavailable"
	case p.HasEstablished:
		row["up-down"] = p.Downtime.Truncate(time.Second).String()
	}
}

func mergeRibPeerCounts(row map[string]any, p *plugin.PeerInfo, rib *ribSummary) {
	if p.PeerOwner == 0 {
		mergeRibRouteCounts(row, p.Address.String(), rib.RouteCounts)
		return
	}
	// Address aggregates can combine sessions to the same transport address.
	var tb textbuf.Buffer
	tb.Uint(p.PeerOwner)
	owner := tb.String()
	mergeRibRouteCounts(row, owner, rib.RouteCountsByOwner)
	if _, found := rib.RouteCountsByOwner[owner]; !found && rib.RouteCountsByOwner != nil {
		row["accepted-prefixes"] = 0
		row["sent-prefixes"] = 0
	}
}

// validateFamilyArg caps length + charset on the operator-supplied
// address-family argument before it reaches any formatter or log.
//
// Ordering matters: the length check runs BEFORE strings.ToLower so a
// malicious caller cannot force a multi-megabyte allocation by passing
// a huge input (ToLower would otherwise allocate a full copy before we
// ever reach the charset check). Do not reorder.
func validateFamilyArg(in string) error {
	if in == "" {
		return errFamilyArgumentIsEmpty
	}
	if len(in) > maxFamilyArgLen {
		return fmt.Errorf("family argument too long (%d > %d chars)", len(in), maxFamilyArgLen)
	}
	lowered := strings.ToLower(in)
	if !familyArgRE.MatchString(lowered) {
		return fmt.Errorf("invalid family %q: expected afi/safi (e.g. ipv4/unicast)", in)
	}
	return nil
}

// expandFamilyShorthand expands only former spellings for the migration hint.
func expandFamilyShorthand(in string) string {
	switch strings.ToLower(in) {
	case "ipv4":
		return family.IPv4Unicast.String()
	case "ipv6":
		return family.IPv6Unicast.String()
	case "l2vpn":
		return family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}.String()
	}
	return in
}

// buildPeerCapabilitiesResponse builds the negotiated capabilities response
// for peers. If no OPEN exchange completed, negotiation-complete is false per
// peer.
//
// The answer is one row for each matched peer, under "peers", whatever the
// number matched, so row operators such as `| count` behave identically for
// one peer and for several.
func buildPeerCapabilitiesResponse(reactor plugin.ReactorLifecycle, peers []plugin.PeerInfo) *plugin.Response {
	rows := make(plugin.Slice[plugin.Map], len(peers))
	for i := range peers {
		peer := &peers[i]
		caps := reactor.PeerNegotiatedCapabilities(peer.Address)

		entry := plugin.Map{fieldAddress: peer.Address.String()}
		if peer.Name != "" {
			entry[fieldPeer] = peer.Name
		}
		addPeerStateFields(entry, peer)

		if caps != nil {
			entry[fieldNegotiationComplete] = true
			neg := map[string]any{
				"families":               caps.Families,
				"extended-message":       caps.ExtendedMessage,
				"enhanced-route-refresh": caps.EnhancedRouteRefresh,
				"asn4":                   caps.ASN4,
			}
			if caps.AddPath != nil {
				neg["add-path"] = caps.AddPath
			}
			addPathsLimitFields(neg, caps.PathsLimitSend, caps.PathsLimitReceive)
			addFQDNFields(neg, caps.Hostname, caps.DomainName)
			entry["negotiated"] = neg
		} else {
			entry[fieldNegotiationComplete] = false
		}
		rows[i] = entry
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{fieldPeers: rows}}
}

// buildPeerStatisticsResponse builds per-peer update statistics with rates.
// Rate is computed from cumulative counters and uptime: counter / uptime_seconds.
// Returns 0 for all rates when uptime is zero (peer not established).
//
// The answer is one row for each matched peer, under "peers", whatever the
// number matched, for the reason buildPeerCapabilitiesResponse states.
func buildPeerStatisticsResponse(peers []plugin.PeerInfo) *plugin.Response {
	rows := make(plugin.Slice[plugin.Map], len(peers))
	for i := range peers {
		p := &peers[i]
		uptimeSec := p.Uptime.Seconds()

		entry := plugin.Map{
			fieldAddress:            p.Address.String(),
			fieldUptime:             p.Uptime.Truncate(time.Second).String(),
			fieldUpdatesReceived:    p.UpdatesReceived,
			fieldUpdatesSent:        p.UpdatesSent,
			fieldKeepalivesReceived: p.KeepalivesReceived,
			fieldKeepalivesSent:     p.KeepalivesSent,
			fieldEORReceived:        p.EORReceived,
			fieldEORSent:            p.EORSent,
		}
		if p.Name != "" {
			entry[fieldPeer] = p.Name
		}
		addPeerStateFields(entry, p)
		setRemoteAS(entry, p)

		// Compute rates from cumulative counters / uptime.
		// Zero uptime (not established) → zero rates.
		if uptimeSec > 0 {
			entry[fieldRateUpdatesReceived] = float64(p.UpdatesReceived) / uptimeSec
			entry[fieldRateUpdatesSent] = float64(p.UpdatesSent) / uptimeSec
			entry[fieldRateKeepalivesReceived] = float64(p.KeepalivesReceived) / uptimeSec
			entry[fieldRateKeepalivesSent] = float64(p.KeepalivesSent) / uptimeSec
		} else {
			entry[fieldRateUpdatesReceived] = 0.0
			entry[fieldRateUpdatesSent] = 0.0
			entry[fieldRateKeepalivesReceived] = 0.0
			entry[fieldRateKeepalivesSent] = 0.0
		}

		rows[i] = entry
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{fieldPeers: rows}}
}
