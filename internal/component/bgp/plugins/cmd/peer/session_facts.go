// Design: docs/architecture/api/commands.md — peer session-facts pipe operation and per-peer bus authorization
// Overview: peer.go — BGP peer detail command handler and pipe filter registration

package peer

import (
	"cmp"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/opererr"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pipeOpSessionFacts is the declared pipe operation on `show bgp peer`
// that projects structured, deterministically ordered per-session peer facts.
const pipeOpSessionFacts = "session-facts"

// Shared JSON field keys used across peer detail and session-facts responses.
const (
	fieldASN4                 = "asn4"
	fieldRouteRefresh         = "route-refresh"
	fieldEnhancedRouteRefresh = "enhanced-route-refresh"
	fieldExtendedMessage      = "extended-message"
	fieldGracefulRestart      = "graceful-restart"
	fieldReceived             = "received"
	fieldSent                 = "sent"
	fieldWithdrawn            = "withdrawn"
	fieldTotal                = "total"
)

// maxSnapshotRetries bounds retries when the active delivery graph or applied
// bus configuration settles while a read authorization check is running.
const maxSnapshotRetries = 2

// peerIdentityKey uniquely identifies a peer instance when joining live
// reactor peers with resolved applied static peers.
type peerIdentityKey struct {
	canonicalPath string
	address       netip.Addr
	port          uint16
}

// sessionFactEntry is one authorized row (either a live runtime peer or a
// configured-only static peer) ready for deterministic sorting and projection.
type sessionFactEntry struct {
	live           bool
	address        netip.Addr
	configuredPort uint16
	canonicalPath  string
	peer           *plugin.PeerInfo
	applied        *plugin.AppliedPeerInfo
}

func peerInspectionMissingSenderError() (*plugin.Response, error) {
	fault := opererr.New(
		"peer inspection requires a named sender",
		"the request arrived without an operator or plugin sender identity, so peer visibility cannot be authorized",
		"run the command from an authenticated CLI session or a declared bus endpoint",
	)
	return plugin.OperatorErrorResponse(fault), fault
}

// peerInspectionOtherInstanceError refuses the copy of a plugin that runs in
// another network instance than the one whose grants the bus holds. The grant
// of the plugin of that name is not its own.
func peerInspectionOtherInstanceError(issuer instancekey.Key) (*plugin.Response, error) {
	fault := opererr.New(
		"peer inspection refused for plugin "+issuer.Name()+" of network instance "+issuer.Scope().Name(),
		"the bus grants peers to the plugin of that name in the default network instance only",
		"ze show event delivery",
	)
	return plugin.OperatorErrorResponse(fault), fault
}

// showBGPPeerBusMessage is the bus message of `show bgp peer`, on which a
// plugin caller's peer visibility is granted.
const showBGPPeerBusMessage = "cli:show bgp peer"

// showBGPBusMessage is the bus message of bare `show bgp`, which answers every
// configured peer's row too. A grant of `cli:show bgp` covers it, and a grant
// of `cli:show bgp peer` does not, since a grant covers the paths below its own
// and not the shorter one above it.
const showBGPBusMessage = "cli:show bgp"

// admitsBusMessage reports whether msg, the bus message the dispatch gate
// admitted for the caller (CommandContext.BusCLIMessage), is the command's own
// message or one below it at a word boundary, as a grant covers the paths
// below its own. The gate builds msg from the line as the plugin sent it
// (Server.dispatchCommandPeerResponse), so a view word, a selector word or a
// pipe typed after the command follows the command's message: `show bgp
// summary` arrives as `cli:show bgp summary` and `show bgp | status` as
// `cli:show bgp | status`, and both are bare `show bgp`'s own lines.
func admitsBusMessage(commandMessage, msg string) bool {
	if msg == commandMessage {
		return true
	}
	return strings.HasPrefix(msg, commandMessage+" ")
}

func peerInspectionMissingBusContextError() (*plugin.Response, error) {
	fault := opererr.New(
		"peer inspection refused for plugin caller without bus authorization context",
		"the server delivery graph is missing, so the peers the caller's grant admits cannot be known",
		"ze show event delivery",
	)
	return plugin.OperatorErrorResponse(fault), fault
}

// peerInspectionBusMessageError refuses a plugin caller whose request carries
// no bus message at or below commandMessage, the message the command's peer
// visibility is granted on.
func peerInspectionBusMessageError(commandMessage string) (*plugin.Response, error) {
	fault := opererr.New(
		"peer inspection refused for plugin caller without bus authorization context",
		"the request carries no bus message at or below "+commandMessage+", the message this command's peer visibility is granted on",
		"ze show event delivery",
	)
	return plugin.OperatorErrorResponse(fault), fault
}

// peerInspectionUnsettledProblem opens every refusal of a peer inspection that
// succeeds once ze settles. What ze is doing follows it.
const peerInspectionUnsettledProblem = "peer inspection refused for now: "

// peerInspectionUnsettledError refuses a plugin caller while the peers
// its grant admits can still change. cause names what ze is doing when it is a
// *pluginserver.UnsettledConfigError. Any other cause is a configuration that
// changed on each attempt (pluginserver.ErrAppliedConfigChanged).
func peerInspectionUnsettledError(cause error) (*plugin.Response, error) {
	activity := "the applied configuration changed while the peers were being read"
	if unsettled, ok := errors.AsType[*pluginserver.UnsettledConfigError](cause); ok {
		activity = unsettled.Activity()
	}
	fault := opererr.Wrap(
		cause,
		peerInspectionUnsettledProblem+activity,
		"which peers the caller may see depends on the applied bus grants, and that work can still change them",
		"run the same command again once that work has ended",
	)
	return plugin.OperatorErrorResponse(fault), fault
}

func peerInspectionPreviewError(cause error) (*plugin.Response, error) {
	fault := opererr.Wrap(
		cause,
		"cannot authorize configured BGP peers for inspection",
		"compiling the read-only delivery graph preview failed, so unscoped configuration cannot be returned",
		"ze show event delivery",
	)
	return plugin.OperatorErrorResponse(fault), fault
}

// selectPeerEntries collects the peers one answer covers, authorized for the
// caller, narrowed by selectors and families, in deterministic order: the live
// peers, joined with the resolved applied static peers that have no live
// session, by canonical path, address and configured port. Every answer of
// `show bgp` and `show bgp peer` reads its peers here, so a configured static
// peer with no session is a row of every peer answer and not of the session
// facts alone, and every count of one answer is over this one set.
//
// Operator callers see every peer. A plugin caller is admitted only on a bus
// message at or below commandMessage (admitsBusMessage: `cli:show bgp peer`
// for `show bgp peer`, `cli:show bgp` for bare `show bgp`), and sees only the peers its compiled
// grant admits for that message on the active delivery graph; a zero-value
// Sender is refused fail-closed. Ordinary live-only queries authorize against
// the active delivery graph with zero preview compilation. Only when a
// selected resolved static peer has no live object does a plugin query capture
// applied inputs without acquiring txLock, compile one request-local read
// preview, and verify the applied snapshot before serializing.
//
// A name, IP or ASN selector that selects no peer the caller may see is refused
// rather than answered with no rows (selector_refusal.go). It is judged on the
// peers collected with no selector and no family, so a peer the caller's grant
// hides is neither matched nor listed, and a known peer that lacks a selected
// family still answers no rows.
func selectPeerEntries(
	ctx *pluginserver.CommandContext,
	selectors []peerLimit,
	families []family.Family,
	commandMessage string,
) ([]*sessionFactEntry, *plugin.Response, error) {
	if _, resp, err := pluginserver.RequireBGP(ctx, noBGPToShow); err != nil {
		return nil, resp, err
	}

	isOperator := ctx.Sender.IsOperator()
	senderPath := "" // The operator is no participant, and sees every peer.
	if !isOperator {
		issuer, isProc := ctx.Sender.Issuer()
		if !isProc {
			errResp, err := peerInspectionMissingSenderError()
			return nil, errResp, err
		}
		if ctx.Server == nil {
			errResp, err := peerInspectionMissingBusContextError()
			return nil, errResp, err
		}
		if !admitsBusMessage(commandMessage, ctx.BusCLIMessage) {
			errResp, err := peerInspectionBusMessageError(commandMessage)
			return nil, errResp, err
		}
		path, held := pluginserver.BusGrantPath(issuer)
		if !held {
			errResp, err := peerInspectionOtherInstanceError(issuer)
			return nil, errResp, err
		}
		senderPath = path
	}

	entries, errResp, err := collectAuthorizedSessionFacts(ctx, selectors, families, isOperator, senderPath)
	if errResp != nil {
		return nil, errResp, err
	}
	if len(entries) == 0 {
		if len(selectors) > 0 {
			visible, visibleResp, visibleErr := collectAuthorizedSessionFacts(ctx, nil, nil, isOperator, senderPath)
			if visibleResp != nil {
				return nil, visibleResp, visibleErr
			}
			if selector, unmatched := unmatchedSessionFactSelector(visible, selectors); unmatched {
				refusal, refusalErr := unmatchedSelectorResponse(selector, sessionFactKnownPeers(visible))
				return nil, refusal, refusalErr
			}
		}
	}

	slices.SortFunc(entries, compareSessionFactEntries)
	return entries, nil, nil
}

// buildSessionFactsResponse projects `show bgp peer | session-facts`: one
// neutral session row for each selected peer, in the order entries holds.
func buildSessionFactsResponse(entries []*sessionFactEntry) *plugin.Response {
	rows := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		if entry.live {
			rows = append(rows, buildSessionFactsRow(entry.peer))
		} else {
			rows = append(rows, buildConfiguredOnlyFactsRow(entry.applied))
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPeers: rows,
		},
	}
}

// collectAuthorizedSessionFacts returns the peers that the participant of
// senderPath may see, and every peer for the operator.
func collectAuthorizedSessionFacts(
	ctx *pluginserver.CommandContext,
	selectors []peerLimit,
	families []family.Family,
	isOperator bool,
	senderPath string,
) ([]*sessionFactEntry, *plugin.Response, error) {
	for attempt := range maxSnapshotRetries {
		if !isOperator {
			if unsettled := ctx.Server.ConfigUnsettled(); unsettled != nil {
				errResp, err := peerInspectionUnsettledError(unsettled)
				return nil, errResp, err
			}
		}

		var genBefore uint64
		var graphBefore *pluginserver.DeliveryGraph
		if !isOperator {
			genBefore = ctx.Server.AppliedGen()
			graphBefore = ctx.Server.DeliveryGraph()
			if graphBefore == nil {
				errResp, err := peerInspectionMissingBusContextError()
				return nil, errResp, err
			}
			if graphBefore.Compiled() == nil {
				errResp, err := peerInspectionMissingBusContextError()
				return nil, errResp, err
			}
		}

		allLive := ctx.Reactor().Peers()
		selectedLive := filterPeersByFamilies(filterSessionFactPeers(allLive, selectors), families)

		var allMissingStatic []plugin.AppliedPeerInfo
		var selectedMissingStatic []plugin.AppliedPeerInfo
		if provider, ok := ctx.Reactor().(plugin.AppliedPeerSettingsProvider); ok {
			allStatic, err := provider.AppliedStaticPeers()
			if err != nil {
				errResp, opErr := peerInspectionPreviewError(err)
				return nil, errResp, opErr
			}
			allMissingStatic = findMissingStaticPeers(allLive, allStatic)
			selectedStatic := filterAppliedStaticPeersByFamilies(filterAppliedStaticPeers(allStatic, selectors), families)
			selectedMissingStatic = findMissingStaticPeers(allLive, selectedStatic)
		}

		if isOperator {
			entries := make([]*sessionFactEntry, 0, len(selectedLive)+len(selectedMissingStatic))
			for i := range selectedLive {
				entries = append(entries, liveFactEntry(&selectedLive[i]))
			}
			for i := range selectedMissingStatic {
				entries = append(entries, appliedFactEntry(&selectedMissingStatic[i]))
			}
			return entries, nil, nil
		}

		if len(selectedMissingStatic) == 0 && !hasSharedIPWithMissing(selectedLive, allMissingStatic) {
			compiled := graphBefore.Compiled()
			entries := make([]*sessionFactEntry, 0, len(selectedLive))
			for i := range selectedLive {
				entry := liveFactEntry(&selectedLive[i])
				if entry.canonicalPath == "" {
					continue
				}
				if ok, _ := compiled.MaySend(senderPath, ctx.BusCLIMessage, entry.canonicalPath); ok {
					entries = append(entries, entry)
				}
			}
			if unsettled := ctx.Server.ConfigUnsettled(); unsettled != nil {
				errResp, err := peerInspectionUnsettledError(unsettled)
				return nil, errResp, err
			}
			if ctx.Server.AppliedGen() != genBefore {
				if attempt+1 < maxSnapshotRetries {
					continue
				}
				errResp, err := peerInspectionUnsettledError(pluginserver.ErrAppliedConfigChanged)
				return nil, errResp, err
			}
			if ctx.Server.DeliveryGraph() != graphBefore {
				if attempt+1 < maxSnapshotRetries {
					continue
				}
				errResp, err := peerInspectionUnsettledError(pluginserver.ErrAppliedConfigChanged)
				return nil, errResp, err
			}
			return entries, nil, nil
		}

		snap, err := ctx.Server.CaptureAppliedBusSnapshot(ctx, bgpevents.Namespace)
		if err != nil {
			errResp, opErr := peerInspectionUnsettledError(err)
			return nil, errResp, opErr
		}
		if snap.Gen() != genBefore {
			if attempt+1 < maxSnapshotRetries {
				continue
			}
			errResp, opErr := peerInspectionUnsettledError(pluginserver.ErrAppliedConfigChanged)
			return nil, errResp, opErr
		}
		// Compile the preview with every missing applied static peer (not only
		// the selector-filtered subset) so secondary IP alias collisions are
		// deduplicated identically whether the caller selects by `*`, IP, or name.
		preview, err := pluginserver.CompileReadOnlyDeliveryPreview(snap, deliveryPeersFromApplied(allMissingStatic))
		if err != nil {
			errResp, opErr := peerInspectionPreviewError(err)
			return nil, errResp, opErr
		}
		compiled := preview.Compiled()
		entries := make([]*sessionFactEntry, 0, len(selectedLive)+len(selectedMissingStatic))
		for i := range selectedLive {
			entry := liveFactEntry(&selectedLive[i])
			if entry.canonicalPath == "" {
				continue
			}
			if ok, _ := compiled.MaySend(senderPath, ctx.BusCLIMessage, entry.canonicalPath); ok {
				entries = append(entries, entry)
			}
		}
		for i := range selectedMissingStatic {
			entry := appliedFactEntry(&selectedMissingStatic[i])
			if entry.canonicalPath == "" {
				continue
			}
			if ok, _ := compiled.MaySend(senderPath, ctx.BusCLIMessage, entry.canonicalPath); ok {
				entries = append(entries, entry)
			}
		}
		if err := pluginserver.VerifyAppliedBusSnapshot(snap); err != nil {
			if errors.Is(err, pluginserver.ErrAppliedConfigChanged) {
				if attempt+1 < maxSnapshotRetries {
					continue
				}
			}
			errResp, opErr := peerInspectionUnsettledError(err)
			return nil, errResp, opErr
		}
		return entries, nil, nil
	}

	errResp, err := peerInspectionUnsettledError(pluginserver.ErrAppliedConfigChanged)
	return nil, errResp, err
}

func liveFactEntry(p *plugin.PeerInfo) *sessionFactEntry {
	return &sessionFactEntry{
		live:           true,
		address:        p.Address,
		configuredPort: effectiveConfiguredPort(p),
		canonicalPath:  canonicalPeerPath(p),
		peer:           p,
	}
}

func appliedFactEntry(sp *plugin.AppliedPeerInfo) *sessionFactEntry {
	return &sessionFactEntry{
		live:           false,
		address:        sp.Address,
		configuredPort: sp.ConfiguredPort,
		canonicalPath:  canonicalAppliedPeerPath(sp),
		applied:        sp,
	}
}

func effectiveConfiguredPort(p *plugin.PeerInfo) uint16 {
	if p.ConfiguredPort != 0 {
		return p.ConfiguredPort
	}
	return p.RemotePort
}

func hasSharedIPWithMissing(live []plugin.PeerInfo, missing []plugin.AppliedPeerInfo) bool {
	if len(live) == 0 {
		return false
	}
	if len(missing) == 0 {
		return false
	}
	for i := range live {
		for j := range missing {
			if live[i].Address == missing[j].Address {
				return true
			}
		}
	}
	return false
}

func findMissingStaticPeers(allLive []plugin.PeerInfo, selectedStatic []plugin.AppliedPeerInfo) []plugin.AppliedPeerInfo {
	if len(selectedStatic) == 0 {
		return nil
	}
	liveKeys := make(map[peerIdentityKey]struct{}, len(allLive))
	for i := range allLive {
		p := &allLive[i]
		liveKeys[peerIdentityKey{
			canonicalPath: canonicalPeerPath(p),
			address:       p.Address,
			port:          effectiveConfiguredPort(p),
		}] = struct{}{}
	}
	var missing []plugin.AppliedPeerInfo
	for i := range selectedStatic {
		sp := &selectedStatic[i]
		key := peerIdentityKey{
			canonicalPath: canonicalAppliedPeerPath(sp),
			address:       sp.Address,
			port:          sp.ConfiguredPort,
		}
		if _, present := liveKeys[key]; !present {
			missing = append(missing, *sp)
		}
	}
	return missing
}

func deliveryPeersFromApplied(peers []plugin.AppliedPeerInfo) []pluginserver.DeliveryPeer {
	out := make([]pluginserver.DeliveryPeer, 0, len(peers))
	for i := range peers {
		sp := &peers[i]
		path := sp.Bus.Path
		if path == "" {
			path = canonicalAppliedPeerPath(sp)
		}
		addr := ""
		secondary := slices.Clone(sp.Bus.SecondaryPaths)
		if sp.Address.IsValid() {
			addr = sp.Address.String()
			if len(secondary) == 0 {
				ipPath := "/bgp/ip/" + addr
				if path != ipPath {
					secondary = []string{ipPath}
				}
			}
		}
		origin := pluginserver.BusOriginWritten
		if sp.Bus.BusInherited {
			origin = pluginserver.BusOriginInherited
		}
		out = append(out, pluginserver.DeliveryPeer{
			Addr:            addr,
			Name:            sp.Name,
			Path:            path,
			ParentPath:      sp.Bus.ParentPath,
			SecondaryPaths:  secondary,
			Bus:             sp.Bus.Bus.Clone(),
			BusOrigin:       origin,
			BusSource:       sp.Bus.BusSource,
			OwnBus:          sp.Bus.OwnBus.Clone(),
			ParentBus:       sp.Bus.ParentBus.Clone(),
			ParentBusSource: sp.Bus.ParentBusSource,
			SessionFacts:    maps.Clone(sp.Bus.SessionFacts),
		})
	}
	return out
}

func filterSessionFactPeers(allPeers []plugin.PeerInfo, selectors []peerLimit) []plugin.PeerInfo {
	if len(selectors) == 0 {
		return slices.Clone(allPeers)
	}
	peers := allPeers
	for _, selector := range selectors {
		peers = selectSessionFactPeers(peers, selector.match)
	}
	return peers
}

func filterAppliedStaticPeers(allStatic []plugin.AppliedPeerInfo, selectors []peerLimit) []plugin.AppliedPeerInfo {
	if len(selectors) == 0 {
		return slices.Clone(allStatic)
	}
	peers := allStatic
	for _, selector := range selectors {
		peers = selectAppliedStaticPeers(peers, selector.match)
	}
	return peers
}

func filterAppliedStaticPeersByFamilies(allStatic []plugin.AppliedPeerInfo, families []family.Family) []plugin.AppliedPeerInfo {
	if len(families) == 0 {
		return allStatic
	}
	matched := make([]plugin.AppliedPeerInfo, 0, len(allStatic))
	for i := range allStatic {
		sp := &allStatic[i]
		ok := true
		for _, fam := range families {
			if !slices.Contains(sp.ConfiguredFamilies, fam) {
				ok = false
				break
			}
		}
		if ok {
			matched = append(matched, *sp)
		}
	}
	return matched
}

// selectSessionFactPeers filters allPeers by selector without collapsing
// multiple peers that share an IP address on different ports.
func selectSessionFactPeers(allPeers []plugin.PeerInfo, sel *peersel.Selector) []plugin.PeerInfo {
	var matched []plugin.PeerInfo
	for i := range allPeers {
		if peerMatchesSelector(&allPeers[i], sel) {
			matched = append(matched, allPeers[i])
		}
	}
	return matched
}

// selectAppliedStaticPeers filters resolved applied static peers by selector,
// preserving multiple peers sharing an IP on different ports.
func selectAppliedStaticPeers(allStatic []plugin.AppliedPeerInfo, sel *peersel.Selector) []plugin.AppliedPeerInfo {
	var matched []plugin.AppliedPeerInfo
	for i := range allStatic {
		if appliedPeerMatchesSelector(&allStatic[i], sel) {
			matched = append(matched, allStatic[i])
		}
	}
	return matched
}

// peerMatchesSelector reports whether peer matches sel, evaluating exclusions
// and allowing multiple peers to share an address or name.
func peerMatchesSelector(p *plugin.PeerInfo, sel *peersel.Selector) bool {
	switch sel.SelectorKind() {
	case peersel.KindAll:
		return true
	case peersel.KindAddr:
		match := p.Address == sel.IP()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindName:
		match := p.Name == sel.NameValue()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindASN:
		peerAS, known := p.PeerAS.ASN()
		match := known && peerAS == sel.ASNValue()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindAddrs, peersel.KindGlob:
		return sel.Matches(p.Address)
	default:
		panic("BUG: invalid parsed peer selector kind")
	}
}

func appliedPeerMatchesSelector(sp *plugin.AppliedPeerInfo, sel *peersel.Selector) bool {
	switch sel.SelectorKind() {
	case peersel.KindAll:
		return true
	case peersel.KindAddr:
		match := sp.Address == sel.IP()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindName:
		match := sp.Name == sel.NameValue()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindASN:
		match := sp.PeerAS != 0 && sp.PeerAS == sel.ASNValue()
		if sel.IsExclude() {
			return !match
		}
		return match
	case peersel.KindAddrs, peersel.KindGlob:
		return sel.Matches(sp.Address)
	default:
		panic("BUG: invalid parsed peer selector kind")
	}
}

// compareSessionFactEntries orders peer entries deterministically by numeric
// address, configured port, and canonical participant path.
func compareSessionFactEntries(a, b *sessionFactEntry) int {
	if c := a.address.Compare(b.address); c != 0 {
		return c
	}
	if c := cmp.Compare(a.configuredPort, b.configuredPort); c != 0 {
		return c
	}
	return cmp.Compare(a.canonicalPath, b.canonicalPath)
}

// canonicalPeerPath returns the resolved canonical bus participant path for a
// live peer, deriving it from group, name, and address when CanonicalPath was
// not pre-populated by a synthetic test fixture.
func canonicalPeerPath(p *plugin.PeerInfo) string {
	if p.CanonicalPath != "" {
		return p.CanonicalPath
	}
	return deriveCanonicalPeerPath(p.GroupName, p.Name, p.Address)
}

func canonicalAppliedPeerPath(sp *plugin.AppliedPeerInfo) string {
	if sp.CanonicalPath != "" {
		return sp.CanonicalPath
	}
	return deriveCanonicalPeerPath(sp.GroupName, sp.Name, sp.Address)
}

func deriveCanonicalPeerPath(groupName, name string, addr netip.Addr) string {
	var tb textbuf.Buffer
	if groupName != "" {
		if name != "" {
			return tb.Str("/bgp/group/").Str(groupName).Str("/peer/").Str(name).String()
		}
		if addr.IsValid() {
			return tb.Str("/bgp/group/").Str(groupName).Str("/peer/").Addr(addr).String()
		}
		return tb.Str("/bgp/group/").Str(groupName).String()
	}
	if name != "" {
		return tb.Str("/bgp/peer/").Str(name).String()
	}
	if addr.IsValid() {
		return tb.Str("/bgp/ip/").Addr(addr).String()
	}
	return ""
}

// buildSessionFactsRow projects one live PeerInfo snapshot into neutral
// kebab-case JSON fields. Authentication material is never included.
func buildSessionFactsRow(p *plugin.PeerInfo) map[string]any {
	fsm := p.FSMState.LowerString()
	if fsm == "" {
		fsm = fsmstate.Idle.LowerString()
	}
	reason := p.StateReason
	if reason == plugin.PeerStateReasonUnspecified {
		reason = plugin.PeerStateReasonNone
	}
	configuredPort := effectiveConfiguredPort(p)
	localHold := p.ConfiguredHoldTime
	if localHold == 0 {
		localHold = p.ReceiveHoldTime
	}
	localHoldSec := int(localHold / time.Second)
	passive := p.ConfiguredPassive || (!p.Connect && p.Accept)

	row := map[string]any{
		"live":                 true,
		"canonical-path":       canonicalPeerPath(p),
		fieldAddress:           p.Address.String(),
		"configured-port":      configuredPort,
		"remote-port":          p.RemotePort,
		fieldState:             fsm,
		fieldPeerState:         p.State.String(),
		fieldStateReason:       reason.String(),
		"uptime-seconds":       int64(p.Uptime / time.Second),
		"downtime-seconds":     int64(p.Downtime / time.Second),
		"has-established":      p.HasEstablished,
		"passive":              passive,
		"local-hold-time":      localHoldSec,
		"remote-open-received": p.RemoteOpenReceived,
		"local-capabilities":   capabilityOfferMap(p.ConfiguredCapabilities),
		"negotiated-capabilities": map[string]any{
			"complete":                p.NegotiationComplete,
			"as4":                     p.NegotiatedASN4,
			fieldRouteRefresh:         p.NegotiatedRouteRefresh,
			fieldEnhancedRouteRefresh: p.NegotiatedEnhancedRR,
			fieldExtendedMessage:      p.NegotiatedExtMsg,
			fieldGracefulRestart:      p.GracefulRestart,
			"graceful-restart-time":   p.GRRestartTime,
		},
		"session-messages": map[string]any{
			fieldReceived: sessionMessageDirMap(
				p.SessionMessageCounts.OpenReceived,
				p.SessionMessageCounts.NotificationReceived,
				p.SessionMessageCounts.KeepaliveReceived,
				p.SessionMessageCounts.UpdateReceived,
				p.SessionMessageCounts.RefreshReceived,
			),
			fieldSent: sessionMessageDirMap(
				p.SessionMessageCounts.OpenSent,
				p.SessionMessageCounts.NotificationSent,
				p.SessionMessageCounts.KeepaliveSent,
				p.SessionMessageCounts.UpdateSent,
				p.SessionMessageCounts.RefreshSent,
			),
		},
		"session-prefixes": map[string]any{
			fieldReceived:  p.SessionPrefixCounts.Received,
			fieldWithdrawn: p.SessionPrefixCounts.Withdrawn,
		},
	}

	if p.Name != "" {
		row[fieldName] = p.Name
	}
	if p.GroupName != "" {
		row[fieldGroup] = p.GroupName
	}
	if p.ReasonDetail != "" {
		row[fieldReasonDetail] = p.ReasonDetail
	}
	if p.LocalAddress.IsValid() {
		row["local-address"] = p.LocalAddress.String()
	}
	if p.ConfiguredLocalAddress.IsValid() {
		row["configured-local-address"] = p.ConfiguredLocalAddress.String()
	}
	if p.LocalAS != 0 {
		row[fieldLocalAS] = p.LocalAS
	}
	if peerAS, known := p.PeerAS.ASN(); known {
		row["peer-as"] = peerAS
	}
	if p.RouterID != 0 {
		row[fieldRouterID] = ipv4FromUint32(p.RouterID)
	}
	ttl := p.ConfiguredTTL
	if ttl == 0 {
		ttl = p.GTSMOutTTL
	}
	if ttl != 0 {
		row["ttl"] = ttl
	}
	if p.GTSMMinTTL != 0 {
		row["gtsm-min-ttl"] = p.GTSMMinTTL
	}
	if p.NegotiatedHoldTime > 0 {
		row["negotiated-hold-time"] = int(p.NegotiatedHoldTime / time.Second)
	}
	if p.RemoteOpenReceived {
		if p.RemoteRouterID != 0 {
			row["remote-router-id"] = ipv4FromUint32(p.RemoteRouterID)
		}
		row["remote-hold-time"] = p.RemoteHoldTime
		row["remote-capabilities"] = capabilityOfferMap(p.RemoteCapabilities)
		remoteFams := make([]string, len(p.RemoteFamilies))
		for i, f := range p.RemoteFamilies {
			remoteFams[i] = f.String()
		}
		row["remote-families"] = remoteFams
	}
	if len(p.ConfiguredFamilies) > 0 {
		fams := make([]string, len(p.ConfiguredFamilies))
		for i, f := range p.ConfiguredFamilies {
			fams[i] = f.String()
		}
		row["configured-families"] = fams
	}
	if p.NegotiationComplete {
		negFams := make([]string, len(p.NegotiatedFamilies))
		for i, f := range p.NegotiatedFamilies {
			negFams[i] = f.String()
		}
		row["negotiated-families"] = negFams
	}

	addPath := map[string]any{}
	if len(p.ConfiguredAddPath) > 0 {
		addPath["configured"] = addPathDirsMap(p.ConfiguredAddPath)
	}
	if p.RemoteOpenReceived {
		if len(p.RemoteAddPath) > 0 {
			addPath["remote"] = addPathDirsMap(p.RemoteAddPath)
		}
	}
	if p.NegotiationComplete {
		if len(p.NegotiatedAddPathDirs) > 0 {
			addPath["negotiated"] = addPathDirsMap(p.NegotiatedAddPathDirs)
		}
	}
	if len(addPath) > 0 {
		row["add-path"] = addPath
	}

	return row
}

// buildConfiguredOnlyFactsRow projects one authorized applied static peer that
// has no live runtime peer object into neutral non-secret kebab-case JSON fields.
func buildConfiguredOnlyFactsRow(sp *plugin.AppliedPeerInfo) map[string]any {
	holdSec := int(sp.ConfiguredHoldTime / time.Second)
	row := map[string]any{
		"live":               false,
		"canonical-path":     canonicalAppliedPeerPath(sp),
		fieldAddress:         sp.Address.String(),
		"configured-port":    sp.ConfiguredPort,
		"passive":            sp.ConfiguredPassive,
		"local-hold-time":    holdSec,
		"local-capabilities": capabilityOfferMap(sp.ConfiguredCapabilities),
	}
	if sp.Name != "" {
		row[fieldName] = sp.Name
	}
	if sp.GroupName != "" {
		row[fieldGroup] = sp.GroupName
	}
	if sp.ConfiguredLocalAddress.IsValid() {
		localAddr := sp.ConfiguredLocalAddress.String()
		row["configured-local-address"] = localAddr
	}
	if sp.LocalAS != 0 {
		row[fieldLocalAS] = sp.LocalAS
	}
	if sp.PeerAS != 0 {
		row["peer-as"] = sp.PeerAS
	}
	if sp.RouterID != 0 {
		row[fieldRouterID] = ipv4FromUint32(sp.RouterID)
	}
	if sp.ConfiguredTTL != 0 {
		row["ttl"] = sp.ConfiguredTTL
	}
	if sp.GTSMMinTTL != 0 {
		row["gtsm-min-ttl"] = sp.GTSMMinTTL
	}
	if len(sp.ConfiguredFamilies) > 0 {
		fams := make([]string, len(sp.ConfiguredFamilies))
		for i, f := range sp.ConfiguredFamilies {
			fams[i] = f.String()
		}
		row["configured-families"] = fams
	}
	if len(sp.ConfiguredAddPath) > 0 {
		row["add-path"] = map[string]any{
			"configured": addPathDirsMap(sp.ConfiguredAddPath),
		}
	}
	return row
}

func capabilityOfferMap(c plugin.PeerCapabilityOffer) map[string]any {
	return map[string]any{
		"as4":                     c.AS4,
		fieldRouteRefresh:         c.RouteRefresh,
		fieldEnhancedRouteRefresh: c.EnhancedRR,
		fieldExtendedMessage:      c.ExtendedMessage,
		fieldGracefulRestart:      c.GracefulRestart,
		"graceful-restart-time":   c.GRRestartTime,
	}
}

func addPathDirsMap(dirs []plugin.PeerAddPathDirections) map[string]any {
	out := make(map[string]any, len(dirs))
	for _, d := range dirs {
		out[d.Family.String()] = map[string]any{
			"send":    d.Send,
			"receive": d.Receive,
		}
	}
	return out
}

func sessionMessageDirMap(open, notification, keepalive, update, refresh uint64) map[string]any {
	// enumeration: exempt (these are the JSON keys of the message counters, one per counted type plus the total; show bgp decode's type leaf lists what that command decodes)
	return map[string]any{
		"open":         open,
		"notification": notification,
		"keepalive":    keepalive,
		"update":       update,
		"refresh":      refresh,
		fieldTotal:     open + notification + keepalive + update + refresh,
	}
}

// ipv4FromUint32 formats a 4-octet BGP identifier as dotted decimal.
func ipv4FromUint32(id uint32) string {
	return netip.AddrFrom4([4]byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}).String()
}
