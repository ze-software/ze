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
	errNoMatchingPeers       = errors.New("no matching peers")
)

func init() {
	registerPeerRowShapes()
	registerFleetSourceBGPPeer()

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:overview", Handler: handleBgpOverview},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:overview-family", Handler: handleBgpFamilyOverview},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-capabilities", Handler: handleBgpPeerCapabilities},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-statistics", Handler: handleBgpPeerStatistics},
	)
}

// registerPeerRowShapes declares what the two per-peer answers below hold.
//
// Both answer one row for each matched peer under "peers", whatever the number
// matched, so both are `tab` and the row operators apply on a one-peer router
// exactly as they do on a hundred-peer one. That is the property the handlers
// were changed to hold: before it, `show bgp peer statistics | count` answered
// on a three-peer router and was refused on a one-peer router, and no
// declaration could describe both.
//
// The two rows name the peer address differently, "peer" here and "address"
// there. Each declaration names the field its own handler writes, so the
// inconsistency costs the declaration channel nothing.
func registerPeerRowShapes() {
	command.RegisterShape([]string{cmdBgpPeerCapabilities}, command.ShapeTab)
	command.RegisterShape([]string{cmdBgpPeerStatistics}, command.ShapeTab)

	// Which peer, is it up, did the negotiation finish, and what came out of
	// it. "negotiated" is absent until the negotiation completes, and an order
	// never hides or invents a key: it sequences the keys the record has.
	command.RegisterColumns([]string{cmdBgpPeerCapabilities},
		command.ColumnOrder{
			fieldPeer, fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry,
			fieldNegotiationComplete, "negotiated",
		},
	)
	// Which peer, is it up, then the cumulative counters, then the rates those
	// counters divide into. The rates come last because pairing each rate with
	// its counter would put four rate columns between "uptime" and the counts.
	command.RegisterColumns([]string{cmdBgpPeerStatistics},
		command.ColumnOrder{
			fieldAddress, fieldRemoteAS, fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail,
			fieldNextRetry, fieldUptime,
			fieldUpdatesReceived, fieldUpdatesSent,
			fieldKeepalivesReceived, fieldKeepalivesSent,
			fieldEORReceived, fieldEORSent,
			fieldRateUpdatesReceived, fieldRateUpdatesSent,
			fieldRateKeepalivesReceived, fieldRateKeepalivesSent,
		},
	)

	// One field of each row holds the peer address as a bare string, which is
	// the one form `| resolve` and `| origin` decorate.
	command.RegisterAddressFields([]string{cmdBgpPeerCapabilities}, fieldPeer)
	command.RegisterAddressFields([]string{cmdBgpPeerStatistics}, fieldAddress)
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

// cmdRibStatus is the bgp-rib plugin's status command. Kept as a string
// constant, not an import: cmd/peer reaches the RIB plugin's per-peer route
// counts by runtime dispatch (ForwardToPlugin), preserving plugin
// self-containment, exactly as cmd/rib does. See ai/rules/plugins.md.
const cmdRibStatus = "show bgp rib status"

// ribRouteCount is a peer's Adj-RIB-In (in) and Adj-RIB-Out (out) size.
type ribRouteCount struct {
	In               int  `json:"in"`
	Out              int  `json:"out"`
	AcceptedPrefixes *int `json:"accepted-prefixes"`
	SentPrefixes     *int `json:"sent-prefixes"`
}

type ribSummary struct {
	RouteCounts        map[string]ribRouteCount `json:"route-counts"`
	RouteCountsByOwner map[string]ribRouteCount `json:"route-counts-by-owner"`
	RIBEntries         *uint64                  `json:"rib-entries"`
	RIBRecordBytes     *uint64                  `json:"rib-record-bytes"`
	TableVersion       *uint64                  `json:"table-version"`
}

// fetchRIBSummary asks the bgp-rib plugin for its per-peer and table counts.
// famFilter (the summary's expanded afi/safi filter, or "") scopes the counts to
// one family so a family-filtered summary reports family-scoped, not all-family,
// counts. Returns an empty snapshot when the plugin is not loaded
// (ForwardToPlugin -> ErrUnknownCommand) or on any error, so the summary still
// renders — the route-count keys are omitted, never faked to 0.
func fetchRIBSummary(ctx *pluginserver.CommandContext, famFilter string) ribSummary {
	d := ctx.Dispatcher()
	if d == nil {
		return ribSummary{}
	}
	args := make([]string, 0, 2)
	if famFilter != "" {
		args = append(args, famFilter)
	}
	args = append(args, "prefix-counts")
	resp, err := d.ForwardToPlugin(ctx, cmdRibStatus, args, "")
	if err != nil || resp == nil || resp.Status != plugin.StatusDone {
		return ribSummary{}
	}
	raw, ok := resp.Data.(plugin.RawJSON)
	// refuse-by-default: guards handleBgpSummary -- unavailable RIB snapshot leaves pointer fields nil so summary omits counts rather than faking zero
	if !ok {
		return ribSummary{}
	}
	return parseRIBSummary([]byte(raw))
}

func parseRIBSummary(raw []byte) ribSummary {
	var payload ribSummary
	// refuse-by-default: guards handleBgpSummary -- unavailable RIB snapshot leaves pointer fields nil so summary omits counts rather than faking zero
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ribSummary{}
	}
	return payload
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

// handleBgpOverview answers the all-family view and diagnoses retired spellings.
func handleBgpOverview(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) == 0 {
		return handleBgpSummary(ctx, family.Family{})
	}
	if strings.EqualFold(args[0], "summary") {
		path := retiredFamilyPath(args[1:])
		return unknownBgpPath(args[:min(len(args), 2)], "uses a retired summary spelling; use "+path+" | summary")
	}
	if path := retiredFamilyPath(args); path != cmdBgp {
		return unknownBgpPath(args[:min(len(args), 2)], "uses a retired family spelling; use "+path)
	}
	return unknownBgpPath(args[:1], "names no subcommand; see ze help command")
}

func retiredFamilyPath(args []string) string {
	if len(args) == 0 {
		return cmdBgp
	}
	if !isFamilyArg(args[0]) {
		return cmdBgp
	}
	selected := expandFamilyShorthand(strings.ToLower(args[0]))
	if len(args) > 1 && validateFamilyArg(args[1]) == nil {
		pair := strings.ToLower(args[0] + "/" + args[1])
		if _, ok := family.LookupFamily(pair); ok {
			selected = pair
		}
	}
	afi, safi, _ := strings.Cut(selected, "/")
	return cmdBgpFamily + " " + afi + " " + safi
}

// unknownBgpPath answers the refusal for tokens below `show bgp` that name no
// command, quoting the path the operator typed and why it resolves to nothing.
//
// Every token lands in the response envelope, so each is bounded here.
// validateFamilyArg bounds its own for the same reason: it is operator input of
// any length. %q escapes whatever charset survives the clamp.
func unknownBgpPath(tokens []string, why string) (*plugin.Response, error) {
	var path textbuf.Buffer
	path.Str("show bgp")
	for _, token := range tokens {
		if len(token) > maxFamilyArgLen {
			token = token[:maxFamilyArgLen]
		}
		path.Byte(' ').Str(token)
	}
	err := fmt.Errorf("%q %s: %w", path.String(), why, pluginserver.ErrUnknownCommand)
	return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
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

func handleBgpFamilyOverview(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	afi, _ := validated.Value("afi")
	safi, _ := validated.Value("safi")
	selected, ok := family.LookupFamily(strings.ToLower(afi + "/" + safi))
	if !ok {
		known := family.RegisteredFamilyNames()
		slices.Sort(known)
		err := opererr.New("unknown BGP family "+afi+"/"+safi,
			"Registered address families are "+textbuf.Join(known, ", ")+".",
			"show bgp family ipv4 unicast")
		return plugin.OperatorErrorResponse(err), err
	}
	return handleBgpSummary(ctx, selected)
}

// handleBgpSummary builds the same peer rows for all families or one selected
// family. The family view includes configured peers before negotiation.
func handleBgpSummary(ctx *pluginserver.CommandContext, selected family.Family) (*plugin.Response, error) {
	if ctx == nil || ctx.Reactor() == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  errReactorNotAvailable.Error(),
		}, errReactorNotAvailable
	}

	scoped := selected != (family.Family{})
	var familyFilter string
	if scoped {
		familyFilter = selected.String()
	}
	reactor := ctx.Reactor()
	allPeers := reactor.Peers()
	stats := reactor.Stats()
	rib := fetchRIBSummary(ctx, familyFilter)
	established := 0
	var peerOutgoingBufferBytes uint64
	peerOutgoingBuffersMeasured := true
	peerRows := make([]map[string]any, 0, len(allPeers))
	for i := range allPeers {
		p := &allPeers[i]
		negotiated := scoped && slices.Contains(p.NegotiatedFamilies, selected)
		if scoped && !negotiated && !slices.Contains(p.ConfiguredFamilies, selected) {
			continue
		}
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
		// Until 2026-11-18 that key carried the group name, which `group` now
		// does. Both keys are always present, so every row has one shape.
		row := map[string]any{
			fieldAddress:            p.Address.String(),
			fieldName:               p.Name,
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
		addSummarySessionFields(row, p)
		if scoped {
			row["family-negotiated"] = negotiated
		}
		setRemoteAS(row, p)
		addPeerFQDNRowFields(row, p.PeerHostname, p.PeerDomainName)
		mergeRibPeerCounts(row, p, &rib)
		peerRows = append(peerRows, row)
	}

	// Convert uint32 router-id to dotted-quad IP string. Note: 0 renders
	// as 0.0.0.0 before the reactor has chosen a router-id; inherited
	// behavior, not a regression.
	rid := stats.RouterID
	routerID := netip.AddrFrom4([4]byte{byte(rid >> 24), byte(rid >> 16), byte(rid >> 8), byte(rid)}).String()

	// The aggregates and the peer rows are siblings at the top level, which is
	// the shape every other multi-view handler answers with (handleBgpHealth in
	// health.go). A `| display peers` therefore selects a sibling key rather
	// than descending into an envelope.
	summary := plugin.Map{
		fieldRouterID:       routerID,
		fieldLocalAS:        asn.Of(stats.LocalAS), // global BGP local AS, kept as "local-as" for summary context
		fieldUptime:         stats.Uptime.Truncate(time.Second).String(),
		"peers-configured":  len(allPeers),
		"peers-established": established,
		fieldPeers:          peerRows,
	}
	if scoped {
		summary["family"] = familyFilter
		summary["peers-in-family"] = len(peerRows)
	}
	if peerOutgoingBuffersMeasured {
		summary[fieldPeerOutgoingBufferBytes] = peerOutgoingBufferBytes
	}
	if stats.PeerRecordSizeBytes != 0 {
		summary[fieldPeerRecordBytes] = uint64(len(peerRows)) * stats.PeerRecordSizeBytes
	}
	mergeRIBTableStats(summary, &rib)
	return &plugin.Response{Status: plugin.StatusDone, Data: summary}, nil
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
	row["connections-established"] = p.ConnectionsEstablished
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

// handleBgpPeerCapabilities returns negotiated capabilities for matched peers.
// If no OPEN exchange completed, returns negotiation-complete=false per peer.
//
// The answer is one row for each matched peer, under "peers", whatever the
// number matched. It used to be a flat object for one peer and an array for
// several, so its shape followed its input and no declaration could describe
// it: `show bgp peer capabilities | count` answered on a router with several
// peers and was refused on a router with one.
func handleBgpPeerCapabilities(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	peers, errResp, err := filterPeersByArgs(ctx, args)
	if errResp != nil {
		return errResp, err
	}

	if len(peers) == 0 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "no matching peers",
		}, errNoMatchingPeers
	}

	reactor := ctx.Reactor()
	rows := make(plugin.Slice[plugin.Map], len(peers))
	for i := range peers {
		peer := &peers[i]
		caps := reactor.PeerNegotiatedCapabilities(peer.Address)

		entry := plugin.Map{fieldPeer: peer.Address.String()}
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

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{fieldPeers: rows}}, nil
}

// handleBgpPeerStatistics returns per-peer update statistics with rates.
// Rate is computed from cumulative counters and uptime: counter / uptime_seconds.
// Returns 0 for all rates when uptime is zero (peer not established).
//
// The answer is one row for each matched peer, under "peers", whatever the
// number matched, for the reason handleBgpPeerCapabilities states.
func handleBgpPeerStatistics(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	peers, errResp, err := filterPeersByArgs(ctx, args)
	if errResp != nil {
		return errResp, err
	}

	if len(peers) == 0 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "no matching peers",
		}, errNoMatchingPeers
	}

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

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{fieldPeers: rows}}, nil
}
