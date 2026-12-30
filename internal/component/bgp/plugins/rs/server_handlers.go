// Design: docs/architecture/core-design.md — peer event handlers for route server
// RFC: standards/rfc/short/rfc4724.md — End-of-RIB marker, sent per negotiated family once peer-up replay terminates (sendEOR)
// RFC: standards/rfc/short/rfc4760.md — Section 1: ipv4/unicast is implicit only when the peer advertises no MP capability (handleOpen)
// Overview: server.go — route server plugin orchestration

package rs

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// errUnknownCommandMarker is the engine's ErrUnknownCommand text ("unknown
// command"), surfaced here as a string sentinel because errors cross the
// plugin IPC boundary as serialized strings and lose their wrap chain --
// errors.Is cannot reach through to the sentinel declared in
// internal/component/plugin/server/command.go. If that text ever changes, the
// soft-dep fallback silently reverts to ERROR logging; the
// TestRSSoftDepSkipsReplay unit test uses the same marker and would start
// failing, which is the detection signal.
const errUnknownCommandMarker = "unknown command"

// cmdAdjRIBInReplay is the dispatch-command that reads, page by page, the
// stored routes bgp-adj-rib-in holds for a peer-up replay. This plugin relays
// each page itself (relayReplayRoutes), under its own send grant. Args carry the
// peer address, the cursor index and the cut.
const cmdAdjRIBInReplay = ribevents.ReplayRoutesCommand

// ClaimPeerUpReplay is the exclusive-role token this plugin declares in its
// registration (registry.Registration.Claims, see register.go). The engine
// unions the claims of every plugin in the startup set and delivers the result
// on the Stage-2 configure callback, so bgp-adj-rib-in learns that peer-up
// replay is owned BEFORE it sends Stage 5 ready -- i.e. before the engine starts
// peers, with no timing window against session establishment.
//
// This is the ordering that matters, because the claim does NOT gate the live
// forward. A replaying peer IS still a selectForwardTargets destination
// (TestReplayingPeerIncludedInForwardTargets pins that -- excluding replaying
// peers loses routes); its live sends only WAIT for its replay to end
// (PeerState.replayDone). So the claim landing before a peer establishes is the
// ONLY thing standing between that peer and a doubled replay.
//
// bgp-adj-rib-in reads this same spelling; the two plugins agree on the token,
// the engine treats it as opaque.
const ClaimPeerUpReplay = "bgp-peer-up-replay"

// cmdAdjRIBInClaimReplay takes ownership of peer-up replay from bgp-adj-rib-in
// for a bgp-adj-rib-in that joined AFTER this plugin was configured -- a
// mid-life auto-load or respawn, where the Stage-2 declaration above could not
// have reached it. It is a late-join corrective, no longer the startup path.
//
// It must never be relied on for startup ordering: it is dispatched from
// OnAllPluginsReady, which plugin/server/startup.go sendPostStartupToAll fans
// out on detached goroutines immediately before starting peers. Measured margin
// on an idle darwin host when it WAS the startup path: 1-2 ms, 6/6 runs of
// test/plugin/rfc7606-relay-one-field.
const cmdAdjRIBInClaimReplay = "request bgp adj-rib-in claim-replay"

// now reports the current time from this plugin's injected clock.
//
// A nil clk means real time, so a RouteServer built as a struct literal (the
// test helpers do) is usable without wiring one. Kept as a helper rather than a
// clock.Clock accessor so the default path costs no interface dispatch.
func (rs *routeServer) now() time.Time {
	if rs.clk == nil {
		return time.Now()
	}
	return rs.clk.Now()
}

// sleep pauses using this plugin's injected clock. See now for the nil case.
//
// Under a fake clock this returns immediately and time advances only where the
// test says it does, which is what makes replayForPeer's catch-up budget
// testable without a real wait.
func (rs *routeServer) sleep(d time.Duration) {
	if rs.clk == nil {
		time.Sleep(d)
		return
	}
	rs.clk.Sleep(d)
}

// isDispatchUnknownCommand reports whether err from rs.dispatchCommand comes
// from the engine's ErrUnknownCommand -- i.e. no plugin handled the command.
// Used as the soft-dep "adj-rib-in is not loaded" signal by claimReplayOwnership
// and replayForPeer. Every command rs dispatches is a bgp-adj-rib-in command
// (claim-replay, replay routes, replay path), so an unknown command means that
// plugin is absent; this helper does not re-verify the command text.
func isDispatchUnknownCommand(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), errUnknownCommandMarker)
}

// handleState processes peer state changes.
// The state event retains the initial replay receipt captured at peer-up.
func (rs *routeServer) handleState(event *Event) {
	if event.PeerOwner == 0 {
		rs.warnLifecycle("state has no original Peer owner", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "peer", event.PeerAddr)
		return
	}
	if event.Reason == rpc.ReasonPeerRemoved {
		if event.ConnectionID == 0 {
			rs.handleOwnerRemoved(event)
			return
		}
	}
	key, err := newWorkerKey(event.PeerAddr, event.PeerOwner, event.ConnectionID)
	if err != nil {
		rs.warnLifecycle("state has no physical actor", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
		return
	}
	if event.State == "up" {
		if err := rs.retained.Begin(key.owner, key.connectionID); err != nil {
			rs.warnLifecycle("retention lifetime refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
			return
		}
		if !event.RSClient {
			rs.handleUpWithoutReplay(key, event)
			return
		}
		if event.Reason == rpc.ReasonAttached {
			rs.handleUpWithoutReplay(key, event)
			return
		}
		if event.UpdateSendDenied {
			rs.handleUpWithoutReplay(key, event)
			return
		}
		if event.PeerName != "" {
			rs.mu.Lock()
			if peer := rs.peers[key]; peer != nil {
				peer.Name = event.PeerName
			} else {
				rs.peers[key] = &PeerState{Address: key.address.String(), Name: event.PeerName}
			}
			rs.mu.Unlock()
		}
		rs.handleStateUp(key, event.InitialReplay, event.DestinationSession, event.SessionGeneration)
		return
	}
	rs.mu.Lock()
	if peer := rs.peers[key]; peer != nil {
		if event.State == "down" {
			if peer.downApplied {
				rs.mu.Unlock()
				return
			}
			peer.downApplied = true
		}
		peer.Up = false
		peer.StateSeen = true
	}
	rs.mu.Unlock()
	if event.State == "down" {
		rs.handleStateDown(key, event.SessionGeneration)
	}
}

// handleOwnerRemoved answers only an actual owner-terminal removal. It
// enumerates that owner's existing physical rows, never treating connection
// zero as a wildcard transport DOWN or selecting a peer by address.
func (rs *routeServer) handleOwnerRemoved(event *Event) {
	if err := rs.retained.End(event.PeerOwner); err != nil {
		rs.warnLifecycle("terminal retention lifetime refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
		return
	}
	rs.mu.Lock()
	var keys []workerKey
	for key, actor := range rs.peers {
		if key.owner != event.PeerOwner {
			continue
		}
		actor.Up = false
		actor.StateSeen = true
		actor.downApplied = true
		actor.downPending = true
		actor.downGeneration = event.SessionGeneration
		actor.retainedFamilies = nil
		actor.adoptionOpen = false
		actor.replayFailure = nil
		actor.replayWalk = replayWalk{}
		delete(rs.pausedPeers, key)
		delete(rs.pausedSince, key)
		keys = append(keys, key)
	}
	rs.mu.Unlock()
	rs.clearOwnerDoctorState(event.PeerOwner)
	rs.dropEndedUnknownOutputs()
	for _, key := range keys {
		if !rs.enqueueDeparture(key, nil) {
			rs.warnLifecycle("terminal original departure was not admitted", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "peer-owner", key.owner, "connection-id", key.connectionID)
		}
	}
}

// withdrawalBatchSize is the number of prefixes per batched withdrawal RPC.
// Batching reduces per-RPC overhead (tokenize, JSON, command registry) from
// 100k individual calls to ~200 batched calls for a typical 100k-route teardown.
// Sized to keep each text command under ~50KB while providing 500x fewer RPCs.
const withdrawalBatchSize = 500

// handleStateDown processes peer session teardown.
// Reconciles sent ownership asynchronously on the plugin's departure workers
// (enqueueDeparture), never on the event delivery goroutine. Every entry is
// stamped with generation, the down's session-generation, which the engine
// bounds the departure by.
// Batches native/text identities by family; the RIB elects any replacement.
func (rs *routeServer) handleStateDown(key workerKey, generation uint64) {
	keep, err := rs.retained.Take(key.owner, key.connectionID)
	if err != nil {
		rs.warnLifecycle("physical retention verdict refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
		return
	}
	rs.mu.Lock()
	peer := rs.peers[key]
	if peer == nil {
		rs.mu.Unlock()
		return
	}
	peer.Up = false
	peer.downPending = true
	peer.downGeneration = generation
	peer.retainedFamilies = keep
	peer.replayFailure = nil
	peer.replayWalk = replayWalk{}
	destSession := peer.DestinationSession
	delete(rs.pausedPeers, key)
	delete(rs.pausedSince, key)
	rs.mu.Unlock()
	rs.clearPeerDoctorState(key, destSession)
	// This peer as a destination: an unknown outcome toward its ended session
	// can no longer reach it, so it stops gating every other source's work.
	rs.dropEndedUnknownOutputs()
	rs.withdrawalMu.Lock()
	if txn := rs.sourcePolicy[key.owner]; txn != nil && txn.source == key {
		delete(rs.sourcePolicy, key.owner)
	}
	rs.withdrawalMu.Unlock()
	if err := rs.retainSource(key); err != nil {
		rs.warnLifecycle("original source retain remains owed", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
	}
	// Empty is a real DOWN marker, not a synthetic route. The existing fixed
	// departure workers perform the actual close, retain and reconciliation.
	if !rs.enqueueDeparture(key, nil) {
		rs.warnLifecycle("original source DOWN was not admitted", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "peer-owner", key.owner, "connection-id", key.connectionID)
	}
}

// takeWithdrawalEntriesLocked removes only the original RECEIVE owner's entries.
// Caller MUST hold withdrawalMu. Zero is unrecorded, so it selects nothing.
func (rs *routeServer) takeWithdrawalEntriesLocked(source string, owner, connection uint64) map[withdrawalKey]withdrawalEntry {
	if owner == 0 {
		return nil
	}
	if connection == 0 {
		return nil
	}
	var taken map[withdrawalKey]withdrawalEntry
	rs.deleteMatchingWithdrawalsLocked(source, func(native withdrawalKey, entry withdrawalEntry) bool {
		if entry.owner != owner {
			return false
		}
		if entry.connectionID != connection {
			return false
		}
		if taken == nil {
			taken = make(map[withdrawalKey]withdrawalEntry)
		}
		taken[native] = entry
		return true
	})
	return taken
}

// departureWorkers bounds how many sources' departures the route server sends
// at once. The engine answers a departure request only once every owed key is
// decided at every destination, so one source's full table, or one
// destination slow to take its writes, holds its worker for as long as that
// takes. Several workers keep that from holding every other source's
// departure behind it, and the bound keeps a burst of downs from opening one
// recovery per source against the engine at once.
const departureWorkers = 8

// enqueueDeparture queues a departed source's routes for the departure
// workers, starting them on first use. A source that goes down again before a
// worker took its waiting departure is merged into it, the later announcement
// of a route winning, so the queue holds at most one departure per source; a
// source's departures are sent one at a time, in order. It never blocks the
// event delivery goroutine: blocking it would hold back the events the
// engine's recovery of an earlier departure may wait on. It answers false,
// queuing nothing, once stopDepartures was called.
func (rs *routeServer) enqueueDeparture(key workerKey, entries *peerWithdrawals) bool {
	rs.departureMu.Lock()
	defer rs.departureMu.Unlock()
	if rs.departuresStopped {
		return false
	}
	if rs.departures == nil {
		rs.departures = syncutil.NewCoalescer(departureWorkers,
			func(waiting, next departureWork) departureWork {
				waiting.entries = mergePeerWithdrawals(waiting.entries, next.entries)
				waiting.revision = next.revision
				return waiting
			},
			rs.sendDepartureWork,
		)
	}
	if rs.departureRevisions == nil {
		rs.departureRevisions = make(map[workerKey]uint64)
	}
	revision := rs.departureRevisions[key] + 1
	rs.departureRevisions[key] = revision
	return rs.departures.Enqueue(key, departureWork{entries: entries, revision: revision})
}

// stopDepartures refuses further departures and, when the workers were
// started, stops them after they sent every queued departure. With no
// departure ever queued it starts nothing. MUST be called after downCtx is
// canceled, so a request the engine has not answered ends rather than holding
// shutdown, and before the plugin connection is released.
func (rs *routeServer) stopDepartures() {
	rs.departureMu.Lock()
	rs.departuresStopped = true
	departures := rs.departures
	rs.departureMu.Unlock()
	if departures == nil {
		return
	}
	departures.Stop()
}

// withdrawalGroup names one batched withdrawal command: every entry in it
// shares a family AND a command form, because those two together decide the
// command's opening tokens.
type withdrawalGroup struct {
	owner    uint64
	fam      family.Family
	wireForm bool
	addPath  bool
	// generation is the departed session the group's entries belong to: a
	// merged departure sends each session's entries under its own bound.
	generation uint64
}

// withdrawalItem holds one route identity queued for a batched departure
// command. Plain unicast prefixes keep their netip.Prefix directly so grouping
// and sorting allocate no per-route string; wire hex and non-prefix text NLRIs
// carry their pre-formatted text in raw.
type withdrawalItem struct {
	prefix   netip.Prefix
	raw      string
	isPrefix bool
}

// departureCommand is one pre-built batched withdrawal command ready to send
// to every live target peer without rebuilding or re-sorting the NLRI list.
type departureCommand struct {
	owner      uint64
	generation uint64
	command    string
}

// compareWithdrawalGroup orders batched departure groups deterministically so
// multi-family or multi-generation peer-downs emit the same sequence every run.
func compareWithdrawalGroup(a, b withdrawalGroup) int {
	if c := cmp.Compare(a.owner, b.owner); c != 0 {
		return c
	}
	if c := cmp.Compare(a.generation, b.generation); c != 0 {
		return c
	}
	if a.fam != b.fam {
		if c := cmp.Compare(a.fam.String(), b.fam.String()); c != 0 {
			return c
		}
	}
	if a.wireForm != b.wireForm {
		if a.wireForm {
			return 1
		}
		return -1
	}
	if a.addPath != b.addPath {
		if a.addPath {
			return 1
		}
		return -1
	}
	return 0
}

// compareWithdrawalItem orders items within a departure batch deterministically
// without allocating strings for plain unicast prefixes.
func compareWithdrawalItem(a, b withdrawalItem) int {
	if a.isPrefix != b.isPrefix {
		var ta, tb textbuf.Buffer
		return cmp.Compare(withdrawalItemText(a, &ta), withdrawalItemText(b, &tb))
	}
	if a.isPrefix {
		if c := a.prefix.Addr().Compare(b.prefix.Addr()); c != 0 {
			return c
		}
		return cmp.Compare(a.prefix.Bits(), b.prefix.Bits())
	}
	return cmp.Compare(a.raw, b.raw)
}

func withdrawalItemText(item withdrawalItem, tb *textbuf.Buffer) string {
	if item.isPrefix {
		return tb.Reset().Str("prefix ").Prefix(item.prefix).Slice()
	}
	return item.raw
}

// departureBatchCap returns an upper-bound byte size for one formatted batch
// command so textbuf.Buffer allocates once with zero growth copies.
func departureBatchCap(g withdrawalGroup, famStr string, legacy bool, batch []withdrawalItem) int {
	const (
		ipv4PrefixCap = 18 // "255.255.255.255/32"
		ipv6PrefixCap = 43 // full IPv6 CIDR
	)
	size := len("update text")
	switch {
	case g.wireForm:
		size = len("update hex nlri ") + len(famStr)
		if g.addPath {
			size += len(" addpath")
		}
	case legacy:
		size += len(" nlri")
	default:
		size += len(" mp ") + len(famStr)
	}
	for _, item := range batch {
		if item.isPrefix {
			size += len(" del prefix ")
			if item.prefix.Addr().Is4() {
				size += ipv4PrefixCap
			} else {
				size += ipv6PrefixCap
			}
			continue
		}
		size += len(" del ") + len(item.raw)
	}
	return size
}

// sendBatchedWithdrawals groups withdrawal entries by family and command form
// and sends them in batched RPCs. Each batch packs up to withdrawalBatchSize
// NLRIs into a single "update text nlri del <p1> del <p2> ..." command for
// IPv4 unicast, or "update text mp <family> del <p1> del <p2> ..." for any
// other family, reducing the number of RPC roundtrips by ~500x compared to
// one-prefix-per-RPC.
//
// A family ze holds only as opaque wire bytes has no text NLRI spelling, so its
// batch goes out as "update hex nlri <family> [addpath] del <hex1> del <hex2>"
// instead. RFC 9552 Section 5.2 requires ze to keep an unknown Link-State NLRI
// type as an opaque object, and that is exactly what the text form cannot
// carry: sending it as text failed with route.ErrFamilyNotSupported and left
// the departing peer's Link-State routes announced to every other client.
//
// An ADD-PATH unicast route goes out in hex too: the text form has no Path
// Identifier in a batch, so its group is "update hex nlri <family> addpath del
// <hex1> ...", carrying the source's identifier.
func (rs *routeServer) sendBatchedWithdrawals(key workerKey, entries *peerWithdrawals) {
	rs.mu.RLock()
	nativeActor := rs.peers[key]
	rs.mu.RUnlock()
	if nativeActor == nil {
		return
	}
	nativeActor.nativeMu.Lock()
	defer nativeActor.nativeMu.Unlock()
	if rs.hasPendingDown(key) {
		rs.workers.PeerDown(key)
		selected, err := rs.finishSourceDown(rs.replayParent(), key)
		if err != nil {
			rs.warnLifecycle("original source DOWN remains unsettled", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
			return
		}
		entries = mergePeerWithdrawals(entries, selected)
	}
	rs.recordDeparture(key, entries)
	if err := rs.settleDepartureLocked(rs.replayParent(), key); err != nil {
		rs.warnLifecycle("original source native departure remains owed", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
	}
}

// buildDepartureCommands groups, sorts, and formats withdrawal entries into
// batched departure commands once across all target peers.
func buildDepartureCommands(entries map[withdrawalKey]withdrawalEntry) []departureCommand {
	if len(entries) == 0 {
		return nil
	}

	// Group by family and form for batched commands. Plain unicast prefixes stay
	// as netip.Prefix until final batch serialization, avoiding per-route string
	// allocations across large table teardowns.
	byGroup := make(map[withdrawalGroup][]withdrawalItem, 2)
	for wk, entry := range entries {
		appendWithdrawalItem(byGroup, wk, entry)
	}
	return formatDepartureGroups(byGroup)
}

// buildDepartureCommandsFromPeer groups, sorts, and formats a compact
// peerWithdrawals bucket into batched departure commands without materializing
// a withdrawalEntry for CIDR routes.
func buildDepartureCommandsFromPeer(p *peerWithdrawals) []departureCommand {
	if p.Empty() {
		return nil
	}
	byGroup := make(map[withdrawalGroup][]withdrawalItem, len(p.families))
	singleMeta := len(p.metaIndex) <= 1 && p.zeroMetaRefs == 0
	for of, f := range p.families {
		appendCIDRDepartures(byGroup, p, of, f.v4, f.wire4, singleMeta)
		appendCIDRDepartures(byGroup, p, of, f.v6, f.wire6, singleMeta)
		for wk, entry := range f.opaque {
			appendWithdrawalItem(byGroup, wk, entry)
		}
	}
	return formatDepartureGroups(byGroup)
}

// rsCIDRKey is the compact map key of one IP version's CIDR withdrawal
// entries: rsCIDR4Key or rsCIDR6Key.
type rsCIDRKey interface {
	comparable
	withdrawalKey(of rsOwnerFamily) withdrawalKey
}

// appendCIDRDepartures groups the compact CIDR entries of one IP version of
// one owner family into byGroup. A route that kept its announcement's hex, or
// that carries an ADD-PATH identifier, departs in wire form; any other departs
// as its prefix. wire holds the kept hex of the entries flagged rsFlagHasWire.
func appendCIDRDepartures[K rsCIDRKey](byGroup map[withdrawalGroup][]withdrawalItem, p *peerWithdrawals,
	of rsOwnerFamily, entries map[K]rsCompactEntry, wire map[K]string, singleMeta bool,
) {
	for key, ce := range entries {
		meta := p.metaOf(ce.metaID)
		if ce.flags&rsFlagHasWire != 0 {
			g := withdrawalGroup{fam: of.fam, wireForm: true, addPath: meta.addPath,
				owner: meta.owner, generation: meta.generation}
			byGroup[g] = append(byGroup[g], withdrawalItem{raw: wire[key]})
			continue
		}
		route := key.withdrawalKey(of)
		if route.addPath {
			g := withdrawalGroup{fam: of.fam, wireForm: true, addPath: true,
				owner: meta.owner, generation: meta.generation}
			byGroup[g] = append(byGroup[g], withdrawalItem{raw: addPathUnicastHex(route.pathID, route.prefix)})
			continue
		}
		g := withdrawalGroup{fam: of.fam, owner: meta.owner, generation: meta.generation}
		items := byGroup[g]
		if items == nil && singleMeta && len(wire) == 0 {
			items = make([]withdrawalItem, 0, len(entries))
		}
		byGroup[g] = append(items, withdrawalItem{prefix: route.prefix, isPrefix: true})
	}
}

func appendWithdrawalItem(byGroup map[withdrawalGroup][]withdrawalItem, wk withdrawalKey, entry withdrawalEntry) {
	// CIDR and native VPN identities retain the latest announcement's hex.
	if entry.wire != "" {
		g := withdrawalGroup{fam: wk.fam, wireForm: true, addPath: entry.addPath,
			owner: entry.owner, generation: entry.generation}
		byGroup[g] = append(byGroup[g], withdrawalItem{raw: entry.wire})
		return
	}
	// An ADD-PATH unicast route has no text spelling that keeps its Path
	// Identifier in a batch, so it goes out as its native NLRI.
	if wk.nlriStr == "" && wk.addPath {
		g := withdrawalGroup{fam: wk.fam, wireForm: true, addPath: true,
			owner: entry.owner, generation: entry.generation}
		byGroup[g] = append(byGroup[g], withdrawalItem{raw: addPathUnicastHex(wk.pathID, wk.prefix)})
		return
	}
	g := withdrawalGroup{fam: wk.fam, wireForm: wk.wireForm, addPath: wk.addPath,
		owner: entry.owner, generation: entry.generation}
	if wk.nlriStr == "" {
		byGroup[g] = append(byGroup[g], withdrawalItem{prefix: wk.prefix, isPrefix: true})
	} else {
		byGroup[g] = append(byGroup[g], withdrawalItem{raw: wk.nlriStr})
	}
}

func formatDepartureGroups(byGroup map[withdrawalGroup][]withdrawalItem) []departureCommand {
	groups := make([]withdrawalGroup, 0, len(byGroup))
	totalCommands := 0
	for g, nlris := range byGroup {
		groups = append(groups, g)
		totalCommands += (len(nlris) + withdrawalBatchSize - 1) / withdrawalBatchSize
	}
	slices.SortFunc(groups, compareWithdrawalGroup)

	commands := make([]departureCommand, 0, totalCommands)
	var buf textbuf.Buffer

	for _, g := range groups {
		nlris := byGroup[g]
		// Map iteration is unordered, so without sorting groups and NLRIs the
		// same peer-down emits a different byte sequence on every run:
		// unreadable in a log, and untestable on the wire. Cold path, once per
		// peer-down across all targets.
		slices.SortFunc(nlris, compareWithdrawalItem)
		famStr := g.fam.String()
		legacy := !g.wireForm && textparse.LegacyNLRISection(famStr, false)
		for i := 0; i < len(nlris); i += withdrawalBatchSize {
			end := min(i+withdrawalBatchSize, len(nlris))
			batch := nlris[i:end]

			buf.Reset(departureBatchCap(g, famStr, legacy, batch))
			if g.wireForm {
				buf.Str("update hex nlri ").Str(famStr)
				if g.addPath {
					// RFC 7911 Section 3: tells the receiving sizer that each
					// NLRI opens with a 4-octet path identifier.
					buf.Str(" addpath")
				}
			} else {
				// RFC 4271 Section 4.3: IPv4 unicast is withdrawn in the Withdrawn Routes
				// field, ze's `nlri` section; every other family in MP_UNREACH_NLRI (`mp`).
				buf.Str("update text")
				if legacy {
					buf.Str(" nlri")
				} else {
					buf.Str(" mp ").Str(famStr)
				}
			}
			for _, item := range batch {
				if item.isPrefix {
					buf.Str(" del prefix ").Prefix(item.prefix)
				} else {
					buf.Str(" del ").Str(item.raw)
				}
			}
			commands = append(commands, departureCommand{
				owner:      g.owner,
				generation: g.generation,
				command:    buf.String(),
			})
		}
	}
	return commands
}

// sendDepartureRoutes builds departure commands for entries and delivers them
// to targets.
func (rs *routeServer) sendDepartureRoutes(ctx context.Context, key workerKey, entries map[withdrawalKey]withdrawalEntry, targets []rpc.ForwardTarget) error {
	commands := buildDepartureCommands(entries)
	return rs.sendDepartureCommands(ctx, key.address.String(), commands, targets)
}

// sendDepartureCommands delivers pre-built departure commands to targets.
func (rs *routeServer) sendDepartureCommands(ctx context.Context, peerAddr string, commands []departureCommand, targets []rpc.ForwardTarget) error {
	for _, cmd := range commands {
		// The engine chooses replacement or withdrawal from the selecting
		// RIB, then queues it behind this destination's prior forwards.
		for _, target := range targets {
			if err := rs.recoverBound(ctx, target, cmd.command, peerAddr, cmd.owner, cmd.generation); err != nil {
				return err
			}
		}
	}
	return nil
}

// claimReplayOwnership re-affirms to bgp-adj-rib-in that this plugin drives
// peer-up replay, for a bgp-adj-rib-in that was not present when this plugin's
// claim was declared.
//
// It is a BACKSTOP, not the ordering mechanism. Startup ordering comes from the
// declaration in register.go (Registration.Claims = ClaimPeerUpReplay): the
// engine delivers that on bgp-adj-rib-in's Stage-2 configure callback, which
// completes before it sends Stage 5 ready and therefore before peers start.
//
// Config reload and post-startup restart deliver OnAllPluginsReady through
// sendPostStartupToNames (plugin/server/poststartup.go), so this command also
// reaches a receive store that was already running when this owner joined.
// A newly loaded or restarted receive store gets the declarative claim from
// its own Stage-2 configure handshake. The callback remains a corrective, not
// the ordering mechanism for the daemon's first peer-up.
//
// Called from OnAllPluginsReady, which guarantees the dispatcher's command
// registry is frozen so the dispatch resolves. That callback is NOT ordered
// against session establishment -- sendPostStartupToAll fans out on detached
// goroutines and signalStartupComplete then starts peers
// (internal/component/plugin/server/startup.go), and waiting there deadlocks.
// So nothing that must hold for the first peer may depend on this call; the
// declaration is what covers that peer. Standing down is idempotent, so the two
// paths overlapping is harmless.
//
// A missing adj-rib-in is not an error -- it is an OptionalDependency, and with
// it absent there is no self-replay to stand down.
func (rs *routeServer) claimReplayOwnership() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	status, _, err := rs.dispatchCommand(ctx, cmdAdjRIBInClaimReplay)
	switch {
	case isDispatchUnknownCommand(err):
		// adj-rib-in not loaded; nothing replays but this plugin anyway.
		rs.noteReplayStore(true)
		rs.clearReplayClaimFailure()
	case err != nil || status != statusDone:
		// Not fatal, but the duplicate-announce this claim prevents is now
		// possible, so say so rather than fail silently.
		rs.recordReplayClaimFailure(status, err)
		logger().Warn("could not claim adj-rib-in replay ownership; peer-up routes may be announced twice",
			"code", codeDoctorBGPReplayUnclaimed,
			"status", status, "error", err,
			"fix", lifecycleDoctorFix)
	default:
		rs.noteReplayStore(false)
		rs.clearReplayClaimFailure()
	}
}

// noteReplayStore records whether bgp-adj-rib-in is absent, from the last
// command it was sent: the ownership claim, a peer-up replay's question about
// its sources (waitReplaySources), or the replay's first page. The last two
// also find a store loaded after the claim.
func (rs *routeServer) noteReplayStore(absent bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.replayStoreAbsent = absent
}

// handleStateUp processes peer session establishment.
//
// Replays existing routes to the newly-connected peer via DispatchCommand
// to bgp-adj-rib-in, replacing the previous ROUTE-REFRESH approach which
// caused a thundering herd (N peers × M families). The replay runs in a
// per-peer lifecycle goroutine (not blocking the event loop).
// The replay first waits until adj-rib-in has taken in what every source had
// sent by now (waitReplaySources): the two plugins take the UPDATE stream on
// independent deliveries, so adj-rib-in can be behind this one.
func (rs *routeServer) handleStateUp(key workerKey, initialReplay, destinationSession, generation uint64) {
	peerAddr := key.address.String()
	// ONE critical section makes the peer a live forward target, captures its
	// cut, and shuts its replay gate. selectForwardTargets reads them under
	// rs.mu, so no live forward can select this peer without the matching
	// ForwardFrom (PeerState.replayDone). The live forwards themselves are ordered
	// behind the replay by the engine's replay fence, which this plugin lowers
	// with signalSessionReady at the end of the replay.
	//
	// The generation increment lets a stale goroutine from a previous session
	// (rapid reconnect) tell that it no longer owns this peer's replay.
	rs.mu.Lock()
	peer := rs.peers[key]
	if peer == nil {
		peer = &PeerState{Address: peerAddr}
		rs.peers[key] = peer
	}
	for siblingKey, sibling := range rs.peers {
		if siblingKey.owner == key.owner && siblingKey != key {
			sibling.Up = false
		}
	}
	peer.downApplied = false
	peer.adoptionOpen = true
	peer.replayFailure = nil
	peer.replayWalk = replayWalk{}
	peer.SessionGeneration = generation
	peer.DestinationSession = destinationSession
	peer.Up = true
	// refuse-by-default: guards selectForwardTargets -- handleStateUp is called only for state-up events with event.RSClient true
	peer.RSClient = true
	peer.updateSendDenied = false
	peer.StateSeen = true
	// THE CUT. Every UPDATE at or below it is the replay's to deliver, every
	// UPDATE above it the live rail's (PeerState.ForwardFrom). The sources the
	// replay waits for are taken with it.
	peer.ForwardFrom = rs.seenMsgID
	peer.forwardFromTaken = rs.updatesTaken
	peer.replaySources = rs.replaySourcesLocked(key)
	peer.InitialReplay = initialReplay
	peer.ReplayGen++
	gen := peer.ReplayGen
	cut := peer.ForwardFrom
	done := make(chan struct{})
	peer.replayDone = done
	target, targetErr := targetOf(key, peer)
	if targetErr != nil {
		peer.replayDone = nil
		rs.mu.Unlock()
		close(done)
		rs.warnLifecycle("peer-up replay target refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", targetErr)
		return
	}
	rs.mu.Unlock()

	// Logged outside the critical section: the same lock gates every
	// forward-target selection.
	logger().Debug("peer state applied", "peer", peerAddr, "state", "up", "cut", cut)

	// Spawn per-peer lifecycle goroutine for replay (not blocking event loop).

	replayCtx, admitted := rs.replays.begin(rs.downCtx, done)
	if !admitted {
		rs.endReplay(key, done)
		return
	}
	go rs.replayForPeer(context.WithValue(replayCtx, replayTargetKey{}, target), key, gen, cut, initialReplay, done)
}

// handleUpWithoutReplay records a source actor even when it owes no initial
// output. An attached peer with a send grant can receive live output from the
// current cut. A receive-only peer contributes routes without becoming a target.
func (rs *routeServer) handleUpWithoutReplay(key workerKey, event *Event) {
	peerAddr := key.address.String()
	rs.mu.Lock()
	peer := rs.peers[key]
	if peer == nil {
		peer = &PeerState{Address: peerAddr}
		rs.peers[key] = peer
	}
	if event.PeerName != "" {
		peer.Name = event.PeerName
	}
	for siblingKey, sibling := range rs.peers {
		if siblingKey.owner == key.owner && siblingKey != key {
			sibling.Up = false
		}
	}
	peer.downApplied = false
	peer.adoptionOpen = event.RSClient
	peer.SessionGeneration = event.SessionGeneration
	peer.DestinationSession = event.DestinationSession
	peer.Up = true
	peer.RSClient = event.RSClient
	peer.updateSendDenied = event.UpdateSendDenied
	peer.StateSeen = true
	peer.ForwardFrom = rs.seenMsgID
	peer.forwardFromTaken = rs.updatesTaken
	peer.replaySources = nil
	peer.InitialReplay = 0
	peer.ReplayGen++
	peer.replayDone = nil
	cut := peer.ForwardFrom
	rs.mu.Unlock()

	logger().Debug("peer state applied", "peer", peerAddr, "state", "up", "reason", event.Reason,
		"rs-client", event.RSClient, "update-send-denied", event.UpdateSendDenied, "cut", cut)
}

// endReplay opens the replay gate of one peer-up replay. The replay goroutine
// that owns done MUST call it exactly once, when that replay has sent
// everything it will send, End-of-RIB included. A stale goroutine leaves the
// gate alone, because the peer's newer session owns it. done is closed either
// way.
func (rs *routeServer) endReplay(key workerKey, done chan struct{}) {
	defer rs.replays.finish(done)
	rs.mu.Lock()
	defer rs.mu.Unlock()
	p := rs.peers[key]
	if p == nil {
		return
	}
	if p.replayDone == done {
		p.replayDone = nil
	}
}

// replayForPeer runs the full+delta replay sequence for a newly-connected peer.
// Runs in a per-peer lifecycle goroutine — not blocking the event loop.
// The gen parameter is the replay generation at the time handleStateUp was called.
// If the peer's ReplayGen has changed (rapid reconnect), this goroutine is stale
// and sends nothing more. On every exit it opens done (endReplay).
//
// The whole run has one time budget (ribevents.ReplayTimeBudget): from here to the
// first written page, the wait for the sources included, then from each written
// page to the next, and from the last one to the report. So a replay that makes
// progress has no limit on its length, and one that does not gives up before the
// engine's replay fence can fall. A read that fails ends it with no report
// (endFailedReplay).
// initialReplay MUST be the receipt captured by this replay's peer-up event.
func (rs *routeServer) replayForPeer(parent context.Context, key workerKey, gen, cut, initialReplay uint64, done chan struct{}) {
	peerAddr := key.address.String()
	defer rs.endReplay(key, done)
	run := rs.startReplayRun(key, gen)
	defer rs.keepReplayWalk(run, key, gen)
	ctx := context.WithValue(parent, replayRunKey{}, run)

	// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
	// routes for which there is no replacement route SHALL be advertised to its
	// peers by means of an UPDATE message."
	// The live rail sends this client no withdrawal at or below its cut, so the
	// first page MUST NOT hold a route such a withdrawal removed.
	current, waitErr := rs.waitReplaySources(ctx, run, key, gen)
	if waitErr != nil {
		rs.endFailedReplay(ctx, run, key, gen, cut, initialReplay, waitErr)
		return
	}
	if !current {
		return
	}

	// Full replay from index 0. A repeat goes on after the last page that was written.

	// "<peer> <from-index> <max-msg-id>": resume from the walk, stop at the cut.
	from := run.walk.cursor
	cutArg := textbuf.StringUint(cut)

	first, err := ribevents.RelayReplay(ctx, rs.storeDispatch(run), rs.relayReplayRead, peerAddr, from, cutArg)
	run.walk.cursor = max(from, first.LastIndex)
	if err != nil {
		rs.endFailedReplay(ctx, run, key, gen, cut, initialReplay, err)
		return
	}

	rs.noteReplayStore(false)
	progress := replayProgressOf(first, from)

	// A rapid reconnect made this goroutine stale: the newer one owns the
	// peer's replay, and nothing more is sent from here.
	rs.mu.RLock()
	stale := rs.peers[key] == nil || rs.peers[key].ReplayGen != gen
	rs.mu.RUnlock()

	if stale {
		return
	}

	// Two convergence phases, because there are two different things to wait for.
	// Each plugin has its OWN delivery goroutine and event queue
	// (plugin/process/delivery.go: one eventChan per Process), so adj-rib-in
	// routinely trails this plugin by several UPDATEs, and replay commands arrive
	// on a different path again (MuxConn).
	//
	// PHASE 1, catch up to the cut. waitReplaySources covered every source the
	// store answers for. The store keeps no progress for a source that ended,
	// whose routes graceful restart can retain, and its position over the whole
	// stream covers them. A forked store reports no position, and this phase then waits for
	// nothing (coversCut).
	//
	// The cut suppressed every UPDATE at or below it on the live rail
	// (server_forward.go selectForwardTargets) on the promise that this replay
	// carries them, and adj-rib-in can only carry them once it has consumed the
	// stream that far. Nothing here can be inferred from "did that call return
	// routes": an empty answer means either "level with the cut, genuinely
	// nothing left" or "not there yet". A replay that reads both as done loses
	// routes on both rails: test/plugin/forward-overflow-two-tier.ci catches it as
	// an UPDATE dropped with why="below-cut(N)" and the destination peer missing
	// 10.0.0.0/24.
	//
	// PHASE 2, drain. Once adj-rib-in is level with the cut, an empty answer is
	// unambiguous, so the original "stop when a call adds nothing" is sound and
	// unchanged.
	deadline := rs.now().Add(replayCatchUpBudget)
	for !progress.coversCut(cut) {
		if rs.now().After(deadline) {
			// Say it rather than let the peer look complete: past this point the
			// cut is knowingly suppressing UPDATEs the replay could not cover
			// (ai/rules/evidence.md).
			logger().Warn("peer-up replay gave up waiting for adj-rib-in to reach the cut; routes at or below it may be missing",
				"code", lifecycleDoctorCode,
				"peer", peerAddr, "cut", cut, "ingested", progress.ingestedString(), "budget", replayCatchUpBudget,
				"fix", lifecycleDoctorFix)
			rs.endFailedReplay(ctx, run, key, gen, cut, initialReplay, errReplayCutNotCovered)
			return
		}
		rs.sleep(replayConvergenceDelay)
		next, deltaErr := rs.deltaReplay(ctx, peerAddr, cutArg, progress)
		if deltaErr != nil {
			logger().Warn("catch-up replay failed",
				"code", lifecycleDoctorCode,
				"peer", peerAddr, "error", deltaErr,
				"fix", lifecycleDoctorFix)
			rs.endFailedReplay(ctx, run, key, gen, cut, initialReplay, deltaErr)
			return
		}
		progress = next
	}

	for i := range replayConvergenceMax {
		if progress.replayed == 0 {
			break
		}
		if i > 0 {
			rs.sleep(replayConvergenceDelay)
		}
		next, deltaErr := rs.deltaReplay(ctx, peerAddr, cutArg, progress)
		if deltaErr != nil {
			logger().Warn("delta replay failed",
				"code", lifecycleDoctorCode,
				"peer", peerAddr, "attempt", i, "error", deltaErr,
				"fix", lifecycleDoctorFix)
			rs.endFailedReplay(ctx, run, key, gen, cut, initialReplay, deltaErr)
			return
		}
		progress = next
		if progress.replayed > 0 {
			logger().Debug("delta replay caught new routes", "peer", peerAddr, "attempt", i, "replayed", progress.replayed)
		}
	}

	// Send End-of-RIB per negotiated family (RFC 4271).
	// sendEOR checks the generation again: the peer may have reconnected meanwhile.
	rs.finishReplay(ctx, run, key, gen, cut, initialReplay)
}

// sendEOR sends End-of-RIB markers for each of the peer's negotiated families.
// Checks generation to avoid sending EOR from a stale replay goroutine.
func (rs *routeServer) sendEOR(ctx context.Context, key workerKey, gen, initialReplay uint64) error {
	target, ok := ctx.Value(replayTargetKey{}).(rpc.ForwardTarget)
	if !ok {
		return errors.New("EOR has no captured destination UP")
	}
	rs.mu.RLock()
	peer := rs.peers[key]
	if peer == nil {
		rs.mu.RUnlock()
		return errors.New("EOR original actor ended")
	}
	if peer.ReplayGen != gen {
		rs.mu.RUnlock()
		return errors.New("EOR original replay was superseded")
	}
	families := make([]string, 0, len(peer.Families))
	for fam := range peer.Families {
		families = append(families, fam.String())
	}
	rs.mu.RUnlock()
	slices.Sort(families)
	for _, fam := range families {
		command := "update text mp " + fam + " eor"
		if textparse.LegacyNLRISection(fam, false) {
			command = "update text nlri eor"
		}
		if rs.updateRouteHook != nil {
			rs.updateRouteHook(target.Destination, command)
		}
		work, cancel := context.WithTimeout(ctx, forwardCachedTimeout)
		output, finish, admitErr := rs.beginTargetOutput(work, []rpc.ForwardTarget{target})
		if admitErr != nil {
			cancel()
			return admitErr
		}
		_, _, err := rs.plugin.UpdateRouteRequest(output, rpc.UpdateRouteInput{NetworkInstance: rs.networkInstance, PeerSelector: target.Destination, Command: command, Meta: map[string]any{bgptypes.ReplayEORMeta: true}, DestinationOwner: target.DestinationOwner, DestinationSession: target.DestinationSession})
		cancel()
		if err != nil {
			rs.rememberUnknownOutput([]rpc.ForwardTarget{target}, err)
			finish()
			return err
		}
		finish()
	}
	return rs.signalSessionReady(ctx, target, initialReplay)
}

// signalSessionReady reports completion of this plugin's initial replay so the
// engine can release what it holds behind that replay. A replay that missed a
// stored route MUST NOT be reported.
// initialReplay MUST come from the replay's peer-up event, never a current-session lookup.
func (rs *routeServer) signalSessionReady(ctx context.Context, target rpc.ForwardTarget, initialReplay uint64) error {
	if initialReplay == 0 {
		err := errors.New("replay readiness has no original receipt")
		rs.recordSessionReadyFailure(target, initialReplay, err)
		return err
	}
	var action textbuf.Buffer
	err := rs.peerDestinationAction(ctx, target, action.Str("plugin session ready session ").Uint(initialReplay).String())
	if err != nil {
		rs.recordSessionReadyFailure(target, initialReplay, err)
		return err
	}
	rs.clearSessionReadyFailure(target.DestinationOwner, target.DestinationSession)
	return nil
}

// replayProgress preserves the receive store's page cursor, delivered count,
// and optional ingest position. An absent position differs from a real zero.
type replayProgress struct {
	cursor   uint64
	replayed int
	ingested *uint64
}

// coversCut reports whether adj-rib-in has consumed the UPDATE stream far enough
// for a replay bounded at cut to be ABLE to carry every route the live rail
// suppressed on the promise that this replay would.
//
// No signal (ingested == nil) reads as covered: a forked adj-rib-in reports no
// position over the whole stream, and waiting for one would hold every peer-up
// for the whole budget. What a forked store owes its live sources was settled by
// waitReplaySources before the first page.
func (p replayProgress) coversCut(cut uint64) bool {
	return p.ingested == nil || *p.ingested >= cut
}

// ingestedString renders the ingest position for a log line, printing the VALUE
// rather than the pointer and naming the absent case explicitly. Cold path (the
// give-up branch only), so the allocation is not on any hot path.
func (p replayProgress) ingestedString() string {
	if p.ingested == nil {
		return tokenNone
	}
	return textbuf.StringUint(*p.ingested)
}

// replayProgressOf folds one ribevents.RelayReplay walk into a progress. A
// walk that relayed nothing keeps the previous cursor: LastIndex is the highest
// sequence RELAYED, so an empty walk reports 0, and adopting that as the cursor
// would rewind the next call to the start of the store.
//
// ingested stays a pointer so the store's "untracked" (nil) stays distinct from
// the real position 0, the case this whole signal exists for (coversCut).
func replayProgressOf(walk ribevents.ReplayProgress, prevCursor uint64) replayProgress {
	cursor := walk.LastIndex
	if walk.Replayed == 0 {
		cursor = prevCursor
	}
	return replayProgress{cursor: cursor, replayed: walk.Replayed, ingested: walk.IngestedMsgID}
}

// deltaReplay relays whatever adj-rib-in has stored since prev.cursor, still
// bounded by the same cut, and folds the walk into a new progress. Its reads and
// relays run inside the budget of the replay in ctx (replayRunOf).
func (rs *routeServer) deltaReplay(ctx context.Context, peerAddr, cutArg string, prev replayProgress) (replayProgress, error) {
	run := replayRunOf(ctx)
	ctx = context.WithValue(ctx, replayRunKey{}, run)
	walk, err := ribevents.RelayReplay(ctx, rs.storeDispatch(run), rs.relayReplayRead, peerAddr, prev.cursor, cutArg)
	run.walk.cursor = max(run.walk.cursor, walk.LastIndex)
	if err != nil {
		return prev, err
	}
	return replayProgressOf(walk, prev.cursor), nil
}

// handleOpen processes OPEN events to capture peer capabilities.
// Text format capabilities: "cap <code> <name> [<value>]" tokens parsed by parseTextOpen.
func (rs *routeServer) handleOpen(event *Event) {
	key, err := newWorkerKey(event.PeerAddr, event.PeerOwner, event.ConnectionID)
	if err != nil {
		rs.warnLifecycle("OPEN has no physical actor", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
		return
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.peers[key] == nil {
		rs.peers[key] = &PeerState{Address: key.address.String()}
	}
	peer := rs.peers[key]
	if event.PeerName != "" {
		peer.Name = event.PeerName
	}

	peer.ASN = event.PeerASN

	if event.Open != nil {
		peer.Capabilities = make(map[string]bool)
		peer.Families = make(map[family.Family]bool)

		// RFC 4760 Section 1: ipv4/unicast is the implicit default only when
		// the peer sends no Multiprotocol capability. If the peer advertises
		// MP but omits ipv4/unicast, it explicitly declines it.
		hasMP := capabilityPresent(event.Open.Capabilities, 1) // RFC 4760: multiprotocol

		for _, cap := range event.Open.Capabilities {
			peer.Capabilities[cap.Name] = true

			if cap.Name == "multiprotocol" && cap.Value != "" {
				if fam, ok := family.LookupFamily(cap.Value); ok {
					peer.Families[fam] = true
				}
			}
		}

		if !hasMP {
			peer.Families[family.IPv4Unicast] = true
		}
	}
}

// handleCommand processes command requests without declared pipe operations.
func (rs *routeServer) handleCommand(command string) (string, any, error) {
	return rs.handleCommandWithPipes(command, nil)
}

// handleCommandWithPipes processes command requests via SDK execute-command callback.
// It takes no words typed after the command: the dispatcher has already
// rewritten or refused them (showRSCommand). Returns (status, data, error) for
// the SDK to send back to the engine.
func (rs *routeServer) handleCommandWithPipes(command string, pipes []sdk.PipeOperation) (string, any, error) {
	switch command {
	case cmdShowBGPRS:
		return rs.showRSCommand(pipes)
	default:
		return statusError, "", opererr.New(
			"unknown command: "+command,
			"bgp-rs serves show bgp rs",
			cmdShowBGPRS,
		)
	}
}

// showRSCommand answers `show bgp rs` and its declared pipes. It reads no word
// typed after the command: the dispatcher rewrites one word into
// `| limit peer <word>` or a view, and refuses any other word, before the
// command reaches this plugin (commandDecls, DefaultSelector).
func (rs *routeServer) showRSCommand(pipes []sdk.PipeOperation) (string, any, error) {
	selectors, err := parseRSLimitPeers(pipes)
	if err != nil {
		return statusError, "", err
	}
	if refusal := rs.unknownPeerRefusal(selectors); refusal != nil {
		return statusError, "", refusal
	}

	wantStatus := rsHasPipeOp(pipes, pipeOpStatus)
	wantSummary := rsHasPipeOp(pipes, pipeOpSummary)
	// Each view replaces the answer, so the dispatcher's partition hands the
	// command one of them at most and runs one typed after the other as the
	// catalog's generic over the first one's answer. Both handed anyway are a
	// fault between the dispatcher and this plugin, answered as one rather
	// than with one view dropped.
	if wantStatus {
		if wantSummary {
			return statusError, "", command.TwoViewsFault(cmdShowBGPRS, pipeOpStatus, pipeOpSummary)
		}
	}

	rows, peersUp := rs.peerRows(selectors)
	peersTotal := len(rows)
	peersDown := peersTotal - peersUp

	if wantStatus {
		return statusDone, map[string]any{
			tokenRunning:  true,
			"lifecycle":   rs.lifecycleStatus(),
			"peers-total": peersTotal,
			"peers-up":    peersUp,
			"peers-down":  peersDown,
		}, nil
	}
	if wantSummary {
		return statusDone, map[string]any{
			tokenRunning:  true,
			"peers-total": peersTotal,
			"peers-up":    peersUp,
			"peers-down":  peersDown,
		}, nil
	}

	return statusDone, map[string]any{
		tokenRunning: true,
		"lifecycle":  rs.lifecycleStatus(),
		tokenPeers:   rows,
	}, nil
}

func rsHasPipeOp(pipes []sdk.PipeOperation, name string) bool {
	for _, op := range pipes {
		if strings.EqualFold(op.Name, name) {
			return true
		}
	}
	return false
}

// parseRSLimitPeers reads the `| limit peer` values. The dispatcher has already
// judged each operation: its arity and key against the declared keys
// (pipeDecls) and its value against the `peer-selector` kind, so the value
// arrives in its canonical form. An operation it did not judge means the
// declaration and this reader disagree, a Ze defect answered as an internal
// fault, never as a second operator refusal (ai/rules/no-layering.md).
func parseRSLimitPeers(pipes []sdk.PipeOperation) ([]string, error) {
	var selectors []string
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return nil, rsLimitFault(op.Args)
		}
		if !strings.EqualFold(op.Args[0], tokenPeer) {
			return nil, rsLimitFault(op.Args)
		}
		selectors = append(selectors, op.Args[1])
	}
	return selectors, nil
}

// rsLimitFault is the internal fault of a `| limit` operation the dispatcher
// passed and this plugin cannot read. The words are bounded before they are
// quoted.
func rsLimitFault(args []string) error {
	const echoMax = 64
	var tb textbuf.Buffer
	tb.Str("BUG: bgp-rs: show bgp rs | limit")
	for _, arg := range args {
		tb.Byte(' ').Quoted(arg[:min(len(arg), echoMax)])
	}
	tb.Str(" passed the dispatcher's judgment but this plugin does not read it")
	return errors.New(tb.String())
}

// rsPeersShownMax bounds the peers an unknown-peer refusal lists, so a large
// route server cannot flood the operator's terminal.
const rsPeersShownMax = 16

// unknownPeerRefusal answers the refusal of the first `| limit peer` value no
// route-server peer matches, or nil when every value names one. The
// dispatcher's peer-selector kind judges the value's form; only this plugin
// holds its peers, so only it can tell a peer it serves from one it does not,
// and an unknown peer is refused here rather than answered with no rows
// (spec-cli-command-rationalization-families AC-13). A word the default
// selector made a peer (`show bgp rs staus`) meets the same refusal.
//
// Safe for concurrent use: it holds rs.mu for reading.
func (rs *routeServer) unknownPeerRefusal(selectors []string) error {
	if len(selectors) == 0 {
		return nil
	}
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	for _, selector := range selectors {
		if rs.anyPeerMatchesLocked(selector) {
			continue
		}
		return unknownRSPeerError(selector, rs.heldPeersLocked())
	}
	return nil
}

// anyPeerMatchesLocked reports whether a peer of the route server matches
// selector. The caller MUST hold rs.mu.
func (rs *routeServer) anyPeerMatchesLocked(selector string) bool {
	one := []string{selector}
	for _, p := range rs.peers {
		if matchesRSPeerSelector(p, one) {
			return true
		}
	}
	return false
}

// heldPeersLocked answers each route-server peer once, by its configured name
// or, when it has none, its address, sorted. The caller MUST hold rs.mu.
func (rs *routeServer) heldPeersLocked() []string {
	var held []string
	for _, p := range rs.peers {
		label := p.Name
		if label == "" {
			label = p.Address
		}
		if !slices.Contains(held, label) {
			held = append(held, label)
		}
	}
	slices.Sort(held)
	return held
}

// unknownRSPeerError words the refusal of a peer the route server does not
// hold: the value, the peers it holds (at most rsPeersShownMax of them), and a
// fix that narrows to a held peer, or shows the route server when it holds none.
func unknownRSPeerError(selector string, held []string) error {
	const echoMax = 64
	var problem, why, fix textbuf.Buffer
	problem.Str("no route-server peer matches ").
		Quoted(selector[:min(len(selector), echoMax)]).Str(" in | limit peer")
	if len(held) == 0 {
		why.Str("the route server holds no peer yet, so no peer has rows to show")
		return opererr.New(problem.String(), why.String(), cmdShowBGPRS)
	}
	why.Str("the route-server peers are ")
	shown := held[:min(len(held), rsPeersShownMax)]
	why.Str(strings.Join(shown, ", "))
	if more := len(held) - len(shown); more > 0 {
		why.Str(" and ").Int(int64(more)).Str(" more")
	}
	fix.Str(cmdShowBGPRS).Str(" | limit peer ").Str(held[0])
	return opererr.New(problem.String(), why.String(), fix.String())
}

func matchesRSPeerSelector(p *PeerState, selectors []string) bool {
	if len(selectors) == 0 {
		return true
	}
	peerIP, peerIPErr := netip.ParseAddr(p.Address)
	for _, sel := range selectors {
		if p.Name != "" && strings.EqualFold(p.Name, sel) {
			return true
		}
		if p.Address == sel {
			return true
		}
		if peerIPErr == nil {
			if selIP, err := netip.ParseAddr(sel); err == nil && selIP == peerIP {
				return true
			}
		}
	}
	return false
}

// peerStatus returns peer state, one row for each peer, in ascending peer
// address order.
//
// The order is sorted rather than the Go map iteration order so that the row
// operators of a shaped answer -- "first", "last", "select" -- select the same
// peer on every call (internal/component/command/answer_shape.go, rowSet).
func (rs *routeServer) peerStatus() any {
	rows, _ := rs.peerRows(nil)
	return map[string]any{tokenPeers: rows}
}

func (rs *routeServer) peerRows(selectors []string) (rows []map[string]any, peersUp int) {
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	keys := make([]workerKey, 0, len(rs.peers))
	for key := range rs.peers {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b workerKey) int {
		if n := a.address.Compare(b.address); n != 0 {
			return n
		}
		if a.owner < b.owner {
			return -1
		}
		if a.owner > b.owner {
			return 1
		}
		if a.connectionID < b.connectionID {
			return -1
		}
		if a.connectionID > b.connectionID {
			return 1
		}
		return 0
	})
	rows = make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		p := rs.peers[key]
		if !matchesRSPeerSelector(p, selectors) {
			continue
		}
		if p.Up {
			peersUp++
		}
		row := map[string]any{
			tokenName:         p.Name,
			tokenAddress:      p.Address,
			tokenRemote:       map[string]any{"as": p.ASN},
			"up":              p.Up,
			tokenPeerOwner:    textbuf.StringUint(key.owner),
			tokenConnectionID: textbuf.StringUint(key.connectionID),
		}
		if p.Up {
			if p.Families != nil {
				row["families"] = recordedFamilyNames(p.Families)
			}
		}
		rows = append(rows, row)
	}
	return rows, peersUp
}

// recordedFamilyNames is the recorded family set as sorted family names.
func recordedFamilyNames(families map[family.Family]bool) []string {
	names := make([]string, 0, len(families))
	for f := range families {
		names = append(names, f.String())
	}
	slices.Sort(names)
	return names
}

// comparePeerAddress orders two peer address keys the way an operator reads a
// peer list: by parsed address, so 192.0.2.2 comes before 192.0.2.10 where the
// text order puts it after, and every IPv4 peer comes before every IPv6 one.
//
// A key arrives from the engine as a string, so this cannot assume it parses. A
// key that does not parse sorts after every key that does, and the text breaks
// any remaining tie. The order is therefore total for whatever the engine sent,
// which is what a row selector needs.
func comparePeerAddress(left, right string) int {
	leftAddr, leftErr := netip.ParseAddr(left)
	rightAddr, rightErr := netip.ParseAddr(right)
	if leftErr != nil {
		if rightErr != nil {
			return strings.Compare(left, right)
		}
		return 1
	}
	if rightErr != nil {
		return -1
	}
	if order := leftAddr.Compare(rightAddr); order != 0 {
		return order
	}
	return strings.Compare(left, right)
}
