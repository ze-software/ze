// Design: docs/architecture/api/commands.md — the show bgp and show bgp peer answers and their views
// RFC: standards/rfc/short/rfc4271.md — NOTIFICATION code/subcode rendered as last-error (Section 4.5)
// Overview: peer.go — BGP peer lifecycle and introspection handlers
// Related: health.go — the show bgp | status health rollup
// Related: session_facts.go — the peer set every answer covers, and its bus authorization

package peer

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The wire methods of the two answers: bare `show bgp`, the whole BGP data,
// and `show bgp peer`, the peer rows (the YANG command nodes in
// yang/ze-peer-cmd.yang name them).
const (
	wireBgpOverview = "ze-bgp:overview"
	wireBgpPeers    = "ze-bgp:peers"
)

func init() {
	registerFleetSourceBGPPeer()

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: wireBgpOverview, Handler: handleBgpOverview},
		plugindispatch.RPCRegistration{WireMethod: wireBgpPeers, Handler: handleBgpPeers},
	)
}

// selectViewPipe answers the one view of views that validated carries, or ""
// when it carries none. Each view replaces the answer (the catalog's `| status`
// and `| summary`, and `| history` and `| session-facts`, marked ReplacesAnswer
// where peer.go registers them), so the dispatcher's partition hands the
// command one view at most: it refuses a second view of the command's own name
// with the later one as the fix, and runs a catalog view typed after a view as
// its generic over that view's answer. A second, different view handed anyway
// is a fault between the dispatcher and this handler, answered as one
// (command.TwoViewsFault) rather than with one view dropped; the same view
// twice is one view.
func selectViewPipe(validated command.ValidatedArgs, commandName string, views ...string) (string, *opererr.Error) {
	selected := ""
	for _, op := range validated.PipeOperations() {
		name := strings.ToLower(op.Name)
		if !slices.Contains(views, name) {
			continue
		}
		if selected == "" {
			selected = name
			continue
		}
		if selected != name {
			return "", command.TwoViewsFault(commandName, selected, name)
		}
	}
	return selected, nil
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
// last-notification.direction on `show bgp peer <address>`.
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

// ribStatusCommand is the canonical line that selects BGP's table on show rib,
// the bgp provider bgp/plugins/cmd/rib registers. Kept as a
// string constant, not an import: cmd/peer reaches the RIB plugin's per-peer
// route counts by runtime dispatch (`show rib | limit protocol bgp | status`,
// narrowed by
// `| limit peer` and `| limit family`), preserving plugin self-containment,
// exactly as cmd/rib does. See ai/rules/plugins.md.
const ribStatusCommand = "show rib | limit protocol bgp"

// ribRouteCount is a peer's Adj-RIB-In (in) and Adj-RIB-Out (out) size.
type ribRouteCount struct {
	In               int  `json:"in"`
	Out              int  `json:"out"`
	AcceptedPrefixes *int `json:"accepted-prefixes"`
	SentPrefixes     *int `json:"sent-prefixes"`
}

// ribRouteCountRow is one Stage 3 row emitted under `route-counts` (address)
// or `route-counts-by-owner` (owner) by `show rib | limit protocol bgp | status`.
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

// ribStatusLine is the line fetchRIBSummary dispatches: `show rib | limit
// protocol bgp`, the canonical line authorization judges,
// narrowed to the selected peers' addresses when selected is non-nil and to
// famFilter when it is non-empty, then `| status`. A nil selected asks for
// every peer: bare `show bgp` covers every configured peer. A selection asks
// for its own peers only, so the RIB works out the figures of the peers the
// answer shows and of no other.
func ribStatusLine(famFilter string, selected []netip.Addr) string {
	return ribStatusLineInInstance("", famFilter, selected)
}

func ribStatusLineInInstance(instance, famFilter string, selected []netip.Addr) string {
	var line textbuf.Buffer
	line.Str(instanceCommand("show rib", instance)).Str(" | limit protocol bgp")
	if selected != nil {
		line.Str(" | limit peer ")
		for i, addr := range selected {
			if i > 0 {
				line.Byte(',')
			}
			line.Addr(addr)
		}
	}
	if famFilter != "" {
		line.Str(" | limit family ").Str(famFilter)
	}
	line.Str(" | status")
	return line.String()
}

// fetchRIBSummary asks the bgp-rib plugin for its per-peer and table counts via
// the line ribStatusLine builds. Returns an empty snapshot when the plugin is
// not loaded or on any error, so the answer still renders — the route-count
// keys are omitted, never faked to 0. A plugin whose bus profile does not
// admit the line gets the same answer without the line being dispatched: the
// plugin asked for the peers and not for the RIB, so a refusal logged against
// it would report a request it never made.
func fetchRIBSummary(ctx *plugindispatch.CommandContext, famFilter string, selected []netip.Addr) ribSummary {
	d := ctx.Dispatcher()
	if d == nil {
		return ribSummary{}
	}
	inst := effectiveInstance(ctx)
	line := ribStatusLineInInstance(inst, famFilter, selected)
	if !pluginMayRun(ctx.Username, ribStatusLine(famFilter, selected)) {
		return ribSummary{}
	}
	subCtx := &plugindispatch.CommandContext{
		Server:               ctx.Server,
		RequestContext:       ctx.Context(),
		Sender:               plugin.OperatorSender(),
		Username:             ctx.Username,
		RemoteAddr:           ctx.RemoteAddr,
		Authorizer:           ctx.Authorizer,
		Instance:             inst,
		NetworkInstance:      inst,
		RendersResidualChain: true,
	}
	resp, err := d.Dispatch(subCtx, line)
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
	// refuse-by-default: guards buildPeerRows -- unavailable RIB snapshot leaves pointer fields nil so the answer omits counts rather than faking zero
	if err != nil {
		return ribSummary{}
	}
	return parseRIBSummary(encoded)
}

// pluginMayRun reports whether username may have line dispatched in its name.
// It answers false only for a plugin whose published bus profile does not admit
// line. It grants nothing: the dispatcher judges every line it answers true
// for, an operator's included.
func pluginMayRun(username, line string) bool {
	endpoint, isPlugin := aaa.PluginEndpointFromIdentity(username)
	// refuse-by-default: guards fetchRIBSummary -- the dispatcher judges the line for every identity that is not a plugin's
	if !isPlugin {
		return true
	}
	profile, published := aaa.LookupPluginCommandProfile(endpoint)
	if !published {
		return false
	}
	if profile.AllowNone {
		return false
	}
	return aaa.NewCommandPrefixAuthorizer(profile.AllowedPrefixes)(line)
}

func parseRIBSummary(raw []byte) ribSummary {
	var payload ribStatusPayload
	// refuse-by-default: guards buildPeerRows -- unavailable RIB snapshot leaves pointer fields nil so the answer omits counts rather than faking zero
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

// mergeRibRouteCounts writes the RIB's path counts for one peer. The RIB's
// "in" is the paths it holds from the peer (RIBManager.statusWithPrefixCounts,
// peerRIB.Len), and the RIB holds only what the import policy accepted: the
// reactor dispatches no UPDATE the import chain denied, only the withdrawal of
// the routes it names (Reactor.notifyOneMessage, enqueueFilteredIngress). So
// "in" is the accepted count, written as "routes-accepted", never as
// "routes-received": the count before import policy is the peer session's
// (addSessionRoutesReceived), and writing "in" under its name would present a
// post-policy count as a pre-policy one. "out" is the paths the RIB holds to
// the peer, "routes-sent".
func mergeRibRouteCounts(row map[string]any, key string, counts map[string]ribRouteCount) {
	c, ok := counts[key]
	if !ok {
		return
	}
	row[fieldRoutesAccepted] = c.In
	row[fieldRoutesSent] = c.Out
	if c.AcceptedPrefixes != nil {
		row[summaryFieldAcceptedPrefixes] = *c.AcceptedPrefixes
	}
	if c.SentPrefixes != nil {
		row[summaryFieldSentPrefixes] = *c.SentPrefixes
	}
}

// handleBgpPeers answers `show bgp peer`: the peer rows themselves, a list, so
// every pipe acts on the rows (docs/architecture/api/commands.md, Design
// decisions, the second and third 2026-12-14 rows). It serves the two views
// that work out data of their own for the selected peers, `| history` and
// `| session-facts`, the lazy branches `| get`, `| depth` and `| recursive`
// expand, and the server-side filters `| limit name`, `| limit ip`, `| limit asn` and `| limit family`.
// `| capabilities` and `| statistics` are pipe aliases of a `| select` over the
// rows, expanded before the chain reaches this handler (peer.go).
// It reads pipes only: the dispatcher judges every word typed after
// `show bgp peer` (a view word, the default name/ip selector, or a refusal) and
// every `| limit` value before this runs. A name, IP or ASN selector that
// selects no peer the caller may see is refused here, on every view, because
// only the handler holds the peers (selector_refusal.go).
func handleBgpPeers(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	inst := effectiveInstance(ctx)
	peerCmd := instanceCommand(cmdBgpPeer, inst)
	families, errResp, err := parseLimitFamilies(validated, inst)
	if err != nil {
		return errResp, err
	}
	view, viewFault := selectViewPipe(validated, peerCmd, pipeOpHistory, pipeOpSessionFacts)
	if viewFault != nil {
		return plugin.OperatorErrorResponse(viewFault), viewFault
	}
	ops := validated.PipeOperations()
	getPaths := command.PipeGetPaths(ops)
	depth, recursive := command.PipeDepth(ops)

	selectors, fault := peerLimitSelectorsInInstance(ops, inst)
	if fault != nil {
		return plugin.OperatorErrorResponse(fault), fault
	}
	entries, errResp, err := selectPeerEntries(ctx, selectors, families, showBGPPeerBusMessage)
	if errResp != nil {
		return errResp, err
	}

	var resp *plugin.Response
	switch view {
	case pipeOpSessionFacts:
		resp = buildSessionFactsResponse(entries)
	case pipeOpHistory:
		resp, err = buildPeerHistoryResponse(ctx.Reactor(), entries)
		if err != nil {
			return resp, err
		}
	default:
		opts := peerRowOptions{
			history:      wantsLazyBranch(depth, recursive, getPaths, fieldHistory),
			sessionFacts: wantsLazyBranch(depth, recursive, getPaths, fieldSessionFacts),
		}
		if len(families) == 1 {
			opts.family = families[0]
		}
		rib := fetchSelectedRIBSummary(ctx, entries, opts.family)
		resp = &plugin.Response{Status: plugin.StatusDone, Data: buildPeerRows(ctx, entries, opts, &rib)}
	}
	return applyOverviewGetPaths(resp, getPaths, peerCmd)
}

// handleBgpOverview answers bare `show bgp`: the whole BGP data, the speaker
// figures and every configured peer's row, and its two views, `| summary` (the
// BGP summary as the other NOSes answer it) and `| status` (the health check),
// each over every configured peer the caller may see. It takes no peer word
// and no `| limit` key (docs/architecture/api/commands.md, Design decisions,
// the second and third 2026-12-14 rows).
func handleBgpOverview(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	inst := effectiveInstance(ctx)
	overviewCmd := instanceCommand(cmdBgp, inst)
	view, viewFault := selectViewPipe(validated, overviewCmd, pipeOpSummary, pipeOpStatus)
	if viewFault != nil {
		return plugin.OperatorErrorResponse(viewFault), viewFault
	}
	ops := validated.PipeOperations()
	getPaths := command.PipeGetPaths(ops)
	depth, recursive := command.PipeDepth(ops)

	entries, errResp, err := selectPeerEntries(ctx, nil, nil, showBGPBusMessage)
	if errResp != nil {
		return errResp, err
	}

	var resp *plugin.Response
	switch view {
	case pipeOpStatus:
		resp = buildBgpStatusResponse(statsForInstance(ctx), entries)
	case pipeOpSummary:
		resp = buildBgpSummaryResponse(ctx, entries)
	default:
		resp = buildBgpOverviewResponse(ctx, entries, peerRowOptions{
			history:      wantsLazyBranch(depth, recursive, getPaths, fieldHistory),
			sessionFacts: wantsLazyBranch(depth, recursive, getPaths, fieldSessionFacts),
		})
	}
	return applyOverviewGetPaths(resp, getPaths, overviewCmd)
}

// parseLimitFamilies converts the `| limit family` values to families. The
// dispatcher judged each value by the key's address-family kind before the
// handler ran and handed it the registered name, so this converts and never
// judges: a name the registry does not hold here reached the handler past the
// dispatcher, a Ze defect, refused as such rather than as a second operator
// refusal of the value (ai/rules/no-layering.md). The value is not echoed,
// because nothing bounded it.
func parseLimitFamilies(validated command.ValidatedArgs, instance string) ([]family.Family, *plugin.Response, error) {
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyFamily)
	if len(names) == 0 {
		return nil, nil, nil
	}
	families := make([]family.Family, 0, len(names))
	for _, name := range names {
		fam, ok := family.LookupFamily(name)
		if !ok {
			fault := opererr.New(
				"show bgp peer received a | limit family value the dispatcher did not judge",
				"the dispatcher answers every | limit family value of show bgp peer as a registered family name "+
					"before the handler runs, so this value took a route past it, which is a Ze defect",
				instanceCommand(cmdBgpPeer, instance)+" | limit family ipv4/unicast",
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
// over resp.Data, matching generic `| get` semantics. commandName is the
// command whose answer it walks, named in the fix of a path that is not there.
func applyOverviewGetPaths(resp *plugin.Response, getPaths []string, commandName string) (*plugin.Response, error) {
	if len(getPaths) == 0 {
		return resp, nil
	}
	if resp == nil {
		return nil, opererr.New("response is empty", "the "+commandName+" handler produced no response", commandName)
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
		next, errResp, walkErr := traverseOverviewGetPath(current, path, commandName)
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

func traverseOverviewGetPath(root any, path, commandName string) (any, *plugin.Response, error) {
	segments := strings.Split(path, ".")
	current := root
	var prefix textbuf.Buffer
	for i, seg := range segments {
		switch node := current.(type) {
		case map[string]any:
			val, found := lookupOverviewMapKey(node, seg)
			if !found {
				errResp, err := overviewGetMissingKey(seg, prefix.String(), node, commandName)
				return nil, errResp, err
			}
			current = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				errResp, idxErr := overviewGetIndexError(seg, prefix.String(), len(node), commandName)
				return nil, errResp, idxErr
			}
			if idx < 0 {
				errResp, idxErr := overviewGetIndexError(seg, prefix.String(), len(node), commandName)
				return nil, errResp, idxErr
			}
			if idx >= len(node) {
				errResp, idxErr := overviewGetIndexError(seg, prefix.String(), len(node), commandName)
				return nil, errResp, idxErr
			}
			current = node[idx]
		default:
			errResp, err := overviewGetScalarError(seg, prefix.String(), commandName)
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

func overviewGetMissingKey(seg, prefix string, obj map[string]any, commandName string) (*plugin.Response, error) {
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
		fix.Str(commandName).Str(" | json")
	} else {
		why.Str("Available keys at this level: ").Join(keys, ", ")
		fix.Str(commandName).Str(" | get ")
		if prefix != "" {
			fix.Str(prefix).Byte('.')
		}
		fix.Str(keys[0])
	}
	fault := opererr.New(problem.String(), why.String(), fix.String())
	return plugin.OperatorErrorResponse(fault), fault
}

func overviewGetIndexError(seg, prefix string, length int, commandName string) (*plugin.Response, error) {
	var problem, why, fix textbuf.Buffer
	problem.Str("get could not index list with ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	if length == 0 {
		why.Str("The list at this level is empty")
		fix.Str(commandName).Str(" | json")
	} else {
		why.Str("The list has ").Int(int64(length)).Str(" entries; valid indices are 0 to ").Int(int64(length - 1))
		fix.Str(commandName).Str(" | get ")
		if prefix != "" {
			fix.Str(prefix).Byte('.')
		}
		fix.Str("0")
	}
	fault := opererr.New(problem.String(), why.String(), fix.String())
	return plugin.OperatorErrorResponse(fault), fault
}

func overviewGetScalarError(seg, prefix, commandName string) (*plugin.Response, error) {
	var problem, why, fix textbuf.Buffer
	problem.Str("get cannot descend into ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	why.Str("The value at this level is a scalar and has no child fields")
	if prefix == "" {
		fix.Str(commandName).Str(" | json")
	} else {
		fix.Str(commandName).Str(" | get ").Str(prefix)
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
	summaryFieldFlapCount          = "flap-count"
	summaryFieldLastError          = "last-error"
)

// bgpSummaryPeerFields lists the per-peer fields of the compact table
// `show bgp | summary` answers: the fields the table carried, less
// family-negotiated, plus the flap count and the last error the third
// 2026-12-14 row of docs/architecture/api/commands.md adds (administrative-down
// was already there). family-negotiated is written only under `| limit family`,
// a key bare `show bgp` does not take, so it lives on `show bgp peer`'s rows.
// The free-text reason-detail stays on the full peer row and is not a summary
// column. The three route counts follow the prefix counts: the routes the peer
// holds before import policy, after it, and the routes sent to it (the fourth
// 2026-12-14 row).
var bgpSummaryPeerFields = []string{
	fieldAddress, fieldName, fieldRemoteAS, summaryFieldBGPVersion,
	fieldState, fieldPeerState, fieldStateReason,
	summaryFieldUpDown, summaryFieldEstablishedAt, summaryFieldMessagesReceived, summaryFieldMessagesSent,
	fieldIncomingQueueUpdates, fieldOutgoingQueueWorkItems, fieldOutgoingBufferBytes,
	summaryFieldAcceptedPrefixes, summaryFieldSentPrefixes,
	fieldRoutesReceived, fieldRoutesAccepted, fieldRoutesSent,
	summaryFieldAdministrativeDown,
	summaryFieldFlapCount, summaryFieldLastError, fieldDescription,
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

// peerRowOptions says what a peer row carries beyond its own fields.
type peerRowOptions struct {
	// family is the one `| limit family` value, or the zero Family when the
	// answer is not scoped to one family.
	family family.Family
	// history and sessionFacts expand the lazy branches of each live row.
	history      bool
	sessionFacts bool
}

// peerCounts counts one answer's peers, every count over the same set: the
// peers that answer covers (bare `show bgp`, its `| summary` and its
// `| status` cover every configured peer the caller may see).
type peerCounts struct {
	configured  int
	established int
	// adminDown counts the peers an operator shut down, which are not
	// established and are not failed either, so they are counted apart.
	adminDown int
}

// down counts the configured peers that are neither established nor
// administratively down: the failed peers, and the configured peers with no
// live session.
func (c peerCounts) down() int {
	return c.configured - c.established - c.adminDown
}

func countPeers(entries []*sessionFactEntry) peerCounts {
	counts := peerCounts{configured: len(entries)}
	for _, entry := range entries {
		if !entry.live {
			continue
		}
		if entry.peer.State == plugin.PeerStateEstablished {
			counts.established++
			continue
		}
		if entry.peer.AdministrativeDown {
			counts.adminDown++
		}
	}
	return counts
}

// liveAddresses lists the addresses of the live peers among entries, the
// selection fetchRIBSummary narrows the RIB query to.
func liveAddresses(entries []*sessionFactEntry) []netip.Addr {
	addrs := make([]netip.Addr, 0, len(entries))
	for _, entry := range entries {
		if !entry.live {
			continue
		}
		if !slices.Contains(addrs, entry.peer.Address) {
			addrs = append(addrs, entry.peer.Address)
		}
	}
	return addrs
}

// fetchSelectedRIBSummary asks the RIB for the figures of the live peers of a
// selection alone, in the family the answer is scoped to. A selection with no
// live peer asks nothing: the RIB holds no route of a peer with no session.
func fetchSelectedRIBSummary(ctx *plugindispatch.CommandContext, entries []*sessionFactEntry, selected family.Family) ribSummary {
	addrs := liveAddresses(entries)
	if len(addrs) == 0 {
		return ribSummary{}
	}
	var familyFilter string
	if selected != (family.Family{}) {
		familyFilter = selected.String()
	}
	return fetchRIBSummary(ctx, familyFilter, addrs)
}

// buildPeerRows builds one row per entry: the full row of a live peer and the
// configured-only row of a configured static peer with no live session. rib
// holds the RIB figures of the entries' peers.
func buildPeerRows(ctx *plugindispatch.CommandContext, entries []*sessionFactEntry, opts peerRowOptions, rib *ribSummary) plugin.Slice[plugin.Map] {
	rows := make(plugin.Slice[plugin.Map], 0, len(entries))
	var historyProvider plugin.FSMHistoryProvider
	if opts.history {
		if hp, ok := ctx.Reactor().(plugin.FSMHistoryProvider); ok {
			historyProvider = hp
		}
	}
	for _, entry := range entries {
		if !entry.live {
			rows = append(rows, plugin.Map(buildConfiguredOnlyPeerRow(entry.applied)))
			continue
		}
		row := buildPeerRow(entry.peer, rib, opts.family)
		addPeerDetailFields(row, entry.peer)
		if historyProvider != nil {
			if history, held := buildPeerHistoryRows(historyProvider, entry.peer); held {
				row[fieldHistory] = history
			}
		}
		if opts.sessionFacts {
			row[fieldSessionFacts] = buildSessionFactsRow(entry.peer)
		}
		rows = append(rows, plugin.Map(row))
	}
	return rows
}

// buildPeerRow builds the fields of a live peer's row that the full row and
// the compact `| summary` row share. Every row holds its IP under "address" and
// its configured name under "name" when it has one.
func buildPeerRow(p *plugin.PeerInfo, rib *ribSummary, selected family.Family) map[string]any {
	// The description is what the operator wrote and nothing else: a peer
	// with no `description` leaf answers "", never its group or its name.
	row := map[string]any{
		fieldAddress:            p.Address.String(),
		fieldDescription:        p.Description,
		fieldGroup:              p.GroupName,
		fieldPeerType:           p.PeerType,
		"state-changed":         stateChangedString(p),
		summaryFieldLastError:   lastErrorString(p),
		summaryFieldFlapCount:   p.FlapCount,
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
		row[fieldName] = p.Name
	}
	addSummarySessionFields(row, p)
	if selected != (family.Family{}) {
		row[summaryFieldFamilyNegotiated] = slices.Contains(p.NegotiatedFamilies, selected)
	}
	setRemoteAS(row, p)
	addPeerFQDNRowFields(row, p.PeerHostname, p.PeerDomainName)
	mergeRibPeerCounts(row, p, rib)
	addSessionRoutesReceived(row, p, selected)
	return row
}

// addSessionRoutesReceived writes "routes-received", the routes the peer holds
// at Ze before import policy: the size of the peer session's received route
// set (plugin.SessionPrefixCounts.RoutesReceived, one count per family),
// summed over the families the answer is scoped to, every family when selected
// is the zero Family, so a `| limit family` answer pairs the family's
// received count with the family's "routes-accepted". A family the session
// lists no count for holds an empty set, a measured 0.
func addSessionRoutesReceived(row map[string]any, p *plugin.PeerInfo, selected family.Family) {
	// refuse-by-default: guards buildPeerRow -- a peer with no session holds no received set, so its row carries no count rather than a 0; SessionMessagesMeasured records that the snapshot read the session that also filled SessionPrefixCounts (populateSessionFactsSnapshot)
	if !p.SessionMessagesMeasured {
		return
	}
	var routes uint64
	for _, held := range p.SessionPrefixCounts.RoutesReceived {
		if selected == (family.Family{}) {
			routes += held.Routes
			continue
		}
		if held.Family == selected {
			routes += held.Routes
		}
	}
	row[fieldRoutesReceived] = routes
}

// configuredOnlyReason is the reason a configured static peer with no live
// session is not running, as far as the reactor can tell: it holds no peer for
// the configured address and port. Nothing records why, so the row says what
// is known rather than a reason code no producer wrote.
const configuredOnlyReason = "configured, but the reactor runs no session for this peer"

// buildConfiguredOnlyPeerRow is the row of a configured static peer that has no
// live session: state idle, no running session, and the reason it is not
// running, so the peer list shows every configured peer and not only the ones
// the reactor runs. Fields only a session produces are left out, never zeroed.
func buildConfiguredOnlyPeerRow(sp *plugin.AppliedPeerInfo) map[string]any {
	row := map[string]any{
		fieldAddress:      sp.Address.String(),
		fieldState:        fsmstate.Idle.LowerString(),
		fieldPeerState:    plugin.PeerStateStopped.String(),
		fieldReasonDetail: configuredOnlyReason,
	}
	if sp.Name != "" {
		row[fieldName] = sp.Name
	}
	if sp.GroupName != "" {
		row[fieldGroup] = sp.GroupName
	}
	if sp.PeerAS != 0 {
		row[fieldRemoteAS] = asn.Of(sp.PeerAS)
	}
	if sp.LocalAS != 0 {
		row[fieldLocalAS] = asn.Of(sp.LocalAS)
	}
	return row
}

// speakerFigures writes the router-level figures every `show bgp` answer
// carries: the router id, the local AS and the daemon uptime.
func speakerFigures(stats plugin.ReactorStats) plugin.Map {
	return plugin.Map{
		fieldRouterID: ipv4FromUint32(stats.RouterID),
		fieldLocalAS:  asn.Of(stats.LocalAS),
		fieldUptime:   stats.Uptime.Truncate(time.Second).String(),
	}
}

// addPeerMemoryFigures writes the memory the peers of entries hold: their
// buffered outbound bytes when every live peer measured them, and their
// records' size when the reactor knows a record's size.
func addPeerMemoryFigures(figures plugin.Map, stats plugin.ReactorStats, entries []*sessionFactEntry) {
	var outgoing uint64
	measured := true
	live := 0
	for _, entry := range entries {
		if !entry.live {
			continue
		}
		live++
		if !entry.peer.OutgoingBufferMeasured {
			measured = false
			continue
		}
		outgoing += entry.peer.OutgoingBufferBytes
	}
	if measured {
		figures[fieldPeerOutgoingBufferBytes] = outgoing
	}
	if stats.PeerRecordSizeBytes != 0 {
		figures[fieldPeerRecordBytes] = uint64(live) * stats.PeerRecordSizeBytes
	}
}

// buildBgpOverviewResponse builds bare `show bgp`: the speaker figures, the
// peer counts and the RIB figures over every configured peer, and every
// configured peer's full row under "peers".
func buildBgpOverviewResponse(ctx *plugindispatch.CommandContext, entries []*sessionFactEntry, opts peerRowOptions) *plugin.Response {
	stats := statsForInstance(ctx)
	counts := countPeers(entries)
	data := speakerFigures(stats)
	data[fieldPeersConfigured] = counts.configured
	data[fieldPeersEstablished] = counts.established
	data[fieldPeersNotEstablished] = counts.configured - counts.established
	data[fieldPeersAdminDown] = counts.adminDown
	addPeerMemoryFigures(data, stats, entries)
	rib := fetchRIBSummary(ctx, "", nil)
	data[fieldPeers] = buildPeerRows(ctx, entries, opts, &rib)
	mergeRIBTableStats(data, rib)
	return &plugin.Response{Status: plugin.StatusDone, Data: data}
}

// buildBgpSummaryResponse builds `show bgp | summary`: the speaker header (the
// router id, the local AS, the table version, the RIB entries, and the peers
// configured, established, down and administratively down) above the compact
// table of every configured peer.
func buildBgpSummaryResponse(ctx *plugindispatch.CommandContext, entries []*sessionFactEntry) *plugin.Response {
	stats := statsForInstance(ctx)
	counts := countPeers(entries)
	rib := fetchRIBSummary(ctx, "", nil)
	rows := make(plugin.Slice[plugin.Map], 0, len(entries))
	for _, entry := range entries {
		if !entry.live {
			rows = append(rows, plugin.Map(projectSummaryPeerRow(buildConfiguredOnlyPeerRow(entry.applied))))
			continue
		}
		rows = append(rows, plugin.Map(projectSummaryPeerRow(buildPeerRow(entry.peer, &rib, family.Family{}))))
	}
	data := speakerFigures(stats)
	data[fieldPeersConfigured] = counts.configured
	data[fieldPeersEstablished] = counts.established
	data[fieldPeersDown] = counts.down()
	data[fieldPeersAdminDown] = counts.adminDown
	addPeerMemoryFigures(data, stats, entries)
	data[fieldPeers] = rows
	mergeRIBTableStats(data, rib)
	return &plugin.Response{Status: plugin.StatusDone, Data: data}
}

func mergeRIBTableStats(summary plugin.Map, rib ribSummary) {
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
	fieldRoutesReceived          = "routes-received"
	fieldRoutesAccepted          = "routes-accepted"
	fieldRoutesSent              = "routes-sent"
)

func addSummarySessionFields(row map[string]any, p *plugin.PeerInfo) {
	const bgpVersion = 4
	row[summaryFieldBGPVersion] = bgpVersion
	addPeerStateFields(row, p)
	row[fieldLocalAS] = asn.Of(p.LocalAS)
	row[summaryFieldAdministrativeDown] = p.AdministrativeDown
	row[fieldConnectionsEstablished] = p.ConnectionsEstablished
	if p.WireMessagesMeasured {
		row[summaryFieldMessagesReceived] = p.WireMessagesReceived
		row[summaryFieldMessagesSent] = p.WireMessagesSent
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
	if !p.EstablishedAt.IsZero() {
		row[summaryFieldEstablishedAt] = p.EstablishedAt.UTC().Format(time.RFC3339Nano)
	}
	row[summaryFieldUpDown] = peerUpDown(p)
}

// peerUpDown is the time since the session last went up or down: the session
// uptime while it is established, the time since it ended once it has been up,
// "never" for a peer that has never established, and "unavailable" for an
// established session whose start was not recorded.
func peerUpDown(p *plugin.PeerInfo) string {
	switch {
	case !p.EstablishedAt.IsZero():
		return p.Uptime.Truncate(time.Second).String()
	case p.State == plugin.PeerStateEstablished:
		return "unavailable"
	case p.HasEstablished:
		return p.Downtime.Truncate(time.Second).String()
	}
	return "never"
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
		row[summaryFieldAcceptedPrefixes] = 0
		row[summaryFieldSentPrefixes] = 0
	}
}
