// Design: docs/architecture/api/commands.md — BGP summary and capability handlers
// RFC: standards/rfc/short/rfc4271.md — NOTIFICATION code/subcode rendered as last-error (Section 4.5)
// Overview: peer.go — BGP peer lifecycle and introspection handlers

package peer

import (
	"encoding/json"
	"net/netip"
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

// handleBgpOverview answers the unified `show bgp` tree, all of its declared
// pipe views (`| status`, `| summary`, `| extensive`, `| capabilities`,
// `| statistics`, `| history`, `| session-facts`, `| get`, `| depth`,
// `| recursive`) and server-side narrowing (`| limit peer`, `| limit family`).
// It reads pipes only: the dispatcher judges every word typed after `show bgp`
// (a view word, a retired spelling declared in show_bgp_retired.go, the
// default `peer` key, or a refusal) and every `| limit` value before this runs.
// A `| limit peer` selector that selects no peer the caller may see is refused
// here, on every view, because only the handler holds the peers
// (selector_refusal.go).
func handleBgpOverview(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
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
	if len(peers) == 0 {
		// A selector that names no peer the caller may see is refused rather
		// than answered with no rows. It is judged before the family
		// narrowing, so a known peer that lacks the family still answers
		// no rows, and against authorizedPeers, so a peer the caller's grant
		// hides is neither matched nor listed.
		if selector, unmatched := unmatchedLivePeerSelector(authorizedPeers, selectors); unmatched {
			return unmatchedSelectorResponse(selector, liveKnownPeers(authorizedPeers))
		}
	}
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

// parseLimitFamilies converts the `| limit family` values to families. The
// dispatcher judged each value by the key's address-family kind before the
// handler ran and handed it the registered name, so this converts and never
// judges: a name the registry does not hold here reached the handler past the
// dispatcher, a Ze defect, refused as such rather than as a second operator
// refusal of the value (ai/rules/no-layering.md). The value is not echoed,
// because nothing bounded it.
func parseLimitFamilies(validated command.ValidatedArgs) ([]family.Family, *plugin.Response, error) {
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyFamily)
	if len(names) == 0 {
		return nil, nil, nil
	}
	families := make([]family.Family, 0, len(names))
	for _, name := range names {
		fam, ok := family.LookupFamily(name)
		if !ok {
			fault := opererr.New(
				"show bgp received a | limit family value the dispatcher did not judge",
				"the dispatcher answers every | limit family value of show bgp as a registered family name "+
					"before the handler runs, so this value took a route past it, which is a Ze defect",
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
