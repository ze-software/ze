// Design: docs/architecture/bgp/replay-cursor.md -- grouped collection and cursor replay
// RFC: standards/rfc/short/rfc9494.md -- LLGR stale metadata on replay
// Overview: rib.go — replayRoutes, updateRoute
// Related: ribout_entry.go — ribOutEntry, reconstructRoute, pool.RibOut
// Related: ../cmd/update/cursor.go — handleUpdateCursor (engine side)
package rib

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/textparse"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// replayGroup represents a set of routes sharing the same attributes.
type replayGroup struct {
	Route         *Route
	Prefixes      []string
	MinMsgID      uint64
	Family        family.Family
	PathID        uint32
	StaleLevel    uint8
	SourceID      uint32
	SourceOwner   uint64
	SourcePath    uint32
	SourceAddPath bool
	LocalOrigin   bool
	// SourceMessageID is the received message ID of the source route the
	// group restates, carried as initial-source-message on a forwarded
	// initial replay.
	SourceMessageID   uint64
	SourcePolicyEpoch uint64
}

// pendingGroup is a replay group while its routes are collected. It names stored
// blocks and holds none of them, so it ends with the peerMu hold it was made in.
type pendingGroup struct {
	key      groupKey
	firstKey ribOutKey
	// firstEntry answers the group's export input: every entry of a group has the
	// same one, because the input is part of the group key. A drain replay needs no
	// input and leaves it zero.
	firstEntry ribOutEntry
	prefixes   []string
	minMsgID   uint64

	// What readPendingGroups read from the stored blocks. The route is shared by
	// every group of one sent block. The input belongs to this group alone, and
	// inputReadable is false when there is none to replay (ribOutEntry.replayInput).
	route         *Route
	input         wireu.PrePolicyInput
	inputMeta     map[string]any
	inputReadable bool
}

// readPendingGroups reads the stored blocks of one batch, each sent block once.
// Nothing in it waits or writes a log line, because it is one marked read. The
// caller MUST hold peerMu from before it collected groups, which keeps every
// block they name.
func readPendingGroups(groups map[groupKey]*pendingGroup) {
	mark := pool.Mark(attrtable.ReadReplay)
	defer mark.End()
	decoded := make(map[pool.SentRef]*Route)
	for _, pg := range groups {
		route, ok := decoded[pg.key.AttrHandle]
		if !ok {
			route = reconstructRoute(ribOutEntry{AttrHandle: pg.key.AttrHandle}, pg.key.Family, pg.firstKey)
			decoded[pg.key.AttrHandle] = route
		}
		pg.route = route
		pg.input, pg.inputMeta, pg.inputReadable = pg.firstEntry.replayInput()
	}
}

// groupKey identifies a unique attribute group for replay batching.
type groupKey struct {
	Family        family.Family
	AttrHandle    pool.SentRef
	PathID        uint32
	StaleLevel    uint8
	AddPath       bool
	NextHop       string
	SourcePeer    string
	MessageID     uint64
	SourceID      uint32
	SourceOwner   uint64
	SourcePath    uint32
	SourceAddPath bool
	LocalOrigin   bool
	// SourceMessage keeps two revisions of one source apart: each group
	// restates exactly one received revision.
	SourceMessage     uint64
	SourcePolicyEpoch uint64
	// Input keeps apart two entries that share a sent block and differ in the
	// export input their policy read: each group restates exactly one input.
	Input replayInputKey
}

// collectGroupedRibOutRoutes groups ribOut entries by (family, AttrHandle,
// pathID, StaleLevel, source identity, export input).
// Each distinct AttrHandle is decoded once. Returns groups ready for replay.
func (r *RIBManager) collectGroupedRibOutRoutes(destinationOwner uint64) []replayGroup {
	groups, _ := r.collectGroupedRibOutRoutesFiltered(destinationOwner, family.Family{}, false)
	return groups
}

// collectPeerUpReplay returns the Adj-RIB-Out groups to re-advertise to a peer
// that has just come up. seenBefore reports whether this plugin had a state
// record for the peer BEFORE this event, i.e. whether the peer has ever been up.
//
// A peer's FIRST session starts with an empty Adj-RIB-Out. RFC 4271 Section 3.2
// defines Adj-RIB-Out as the routes selected for advertisement TO a peer, and a
// session that has only just been established has been advertised nothing. So an
// entry already present for a peer this plugin has never seen up cannot be
// history to re-advertise: it was recorded from a send made on THIS session, by a
// rail that has already put it on the wire. Replaying it puts a second copy of the
// same route out, and because the replay travels the announce rail (no RFC 4456
// reflection, no LLGR stale depreference) the two copies do not even agree --
// which is what test/plugin/llgr-readvertise-multipeer.ci caught.
//
// The window is a genuine event reordering, not a lost event: the sent event that
// records the entry and the state event that reports the session are produced by
// different goroutines, so under load the send is recorded first. Nothing is lost
// by declining -- the rail that sent it is the one delivering it.
//
// Caller must hold peerMu.
func (r *RIBManager) collectPeerUpReplay(destinationOwner uint64, seenBefore bool) []replayGroup {
	if seenBefore {
		groups, leftOut := r.collectGroupedRibOutRoutesFiltered(destinationOwner, family.Family{}, true)
		total := 0
		for _, routes := range leftOut {
			total += routes
		}
		if total > 0 {
			// Nothing repeats this replay, so it ends and the End-of-RIB leaves:
			// waiting would keep every later change from the peer as well.
			address, _ := r.peerAddressLocked(destinationOwner)
			logger().Warn("bgp-rib does not send again all the routes that the peer had in its last session, because it could not keep what it sent. A route that a command announced is missing at the peer until it is announced again",
				"code", codeDoctorBGPSelectedOutput, "network-instance", r.networkInstance,
				"peer", address, "routes", total, "fix", fixShowRIBStatus)
		}
		return groups
	}
	// Say it rather than decline silently (ai/rules/evidence.md): a
	// non-empty Adj-RIB-Out here means the reordering actually happened and a
	// duplicate was suppressed, which is invisible everywhere else.
	if n := r.ribOut.PeerFamilyCount(destinationOwner); n > 0 {
		logger().Info("adj-rib-out replay skipped on a peer's first session: entries were recorded by this session's own sends",
			"peer", destinationOwner, "families", n)
	}
	return nil
}

// collectGroupedRibOutRoutesForFamily is like collectGroupedRibOutRoutes but
// restricted to a single address family. A zero fam means every family.
func (r *RIBManager) collectGroupedRibOutRoutesForFamily(destinationOwner uint64, fam family.Family) []replayGroup {
	groups, _ := r.collectGroupedRibOutRoutesFiltered(destinationOwner, fam, false)
	return groups
}

// refreshFamily is a family that a refresh of one destination covers, with the
// number of routes it had to offer when the refresh was asked for.
type refreshFamily struct {
	family family.Family
	routes int
}

// refreshFamiliesLocked answers the families that a refresh of target covers, in
// name order: those in which it was sent a route that validation did not refuse
// since, or in which policy withdrew a route that is offered again
// (eachWithdrawnRouteLocked, which reads excludedSource). A zero filterFam means
// every family. The routes are read later, once the BoRR left. Caller MUST hold
// peerMu.
func (r *RIBManager) refreshFamiliesLocked(target replayDestination, filterFam family.Family, excludedSource uint64) []refreshFamily {
	routes := make(map[family.Family]int)
	hasFilter := filterFam != (family.Family{})
	r.ribOut.RangePeerFamilies(target.owner, func(fam family.Family, rows ribOutFamilyView) bool {
		if hasFilter && fam != filterFam {
			return true
		}
		routes[fam] = rows.Len() - len(r.replaySourceRefused(fam, rows))
		return true
	})
	r.eachWithdrawnRouteLocked(target, filterFam, excludedSource, func(entry *pendingDesiredEntry) {
		routes[entry.family]++
	})
	var families []refreshFamily
	for fam, count := range routes {
		if count > 0 {
			families = append(families, refreshFamily{family: fam, routes: count})
		}
	}
	// Map iteration is not deterministic, and the marker order must be.
	slices.SortFunc(families, func(a, b refreshFamily) int { return strings.Compare(a.family.String(), b.family.String()) })
	return families
}

// collectGroupedRibOutRoutesFiltered groups ribOut entries for replay.
// When filterFam is zero-value, all families are included.
// Peer-up replay omits config-static entries: sendInitialRoutes owns them.
// leftOut counts, by family, the entries whose recorded export input cannot be
// read. The peer holds them, so a refresh of that family cannot end.
//
// CONTRACT: returns nil when there is nothing to replay, which is the normal
// state of a fresh peer. Callers MUST NOT read nil-ness as "this peer did not
// come up" or "do not replay" -- an empty result is a legitimate answer and
// still requires runPeerUpReplay to run, because that is what emits the
// "plugin session ready" report that lowers the peer's replay fence: without
// it, the live forwards parked behind the fence stay parked for the session.
// Test the emptiness you
// mean (len(groups) == 0), never the nil-ness of the return.
func (r *RIBManager) collectGroupedRibOutRoutesFiltered(destinationOwner uint64, filterFam family.Family, peerUp bool) (collected []replayGroup, leftOut map[family.Family]int) {
	if !r.ribOut.HasPeer(destinationOwner) {
		return nil, nil
	}

	groups := make(map[groupKey]*pendingGroup)
	hasFilter := filterFam != (family.Family{})

	r.ribOut.RangePeerFamilies(destinationOwner, func(fam family.Family, familyRoutes ribOutFamilyView) bool {
		if hasFilter && fam != filterFam {
			return true
		}
		refused := r.replaySourceRefused(fam, familyRoutes)
		familyRoutes.Range(func(key ribOutKey, entry ribOutEntry) bool {
			if peerUp && entry.ConfigStatic {
				return true
			}
			if peerUp && entry.DirectOrigin {
				// Reactor-tracked direct local-origin rows are replayed at session up
				// by the reactor from directOriginTable (spec design item 4).
				// Untracked local-origin rows (such as operator direct announces) are
				// NOT in directOriginTable and stay in RIB peer-up replay.
				// Legacy refresh (peerUp == false) keeps direct rows too.
				return true
			}
			// One source lookup answers both: whether the copy is still current
			// (peer-up only) and whether its source route arrived LLGR_STALE.
			current, receivedLLGRStale := r.sentSourceState(fam, key, entry)
			if peerUp && !current {
				return true
			}
			if _, ineligible := refused[key]; ineligible {
				return true
			}
			gk := groupKey{
				Family:     fam,
				AttrHandle: entry.AttrHandle,
				PathID:     key.PathID,
				// RFC 9494 Section 4.3: a copy of a route received with
				// LLGR_STALE is replayed at the LLGR stale level, so the
				// readvertise egress filters withhold it from a neighbor
				// without LLGR (storage.AdvertisedStaleLevel).
				StaleLevel:        storage.AdvertisedStaleLevel(entry.StaleLevel, receivedLLGRStale),
				AddPath:           entry.AddPath,
				NextHop:           entry.NextHop,
				SourcePeer:        entry.SourcePeer,
				MessageID:         entry.MsgID,
				SourceID:          entry.SourceID,
				SourceOwner:       entry.SourceOwner,
				SourcePath:        entry.SourcePath,
				SourceAddPath:     entry.SourceAddPath,
				LocalOrigin:       entry.LocalOrigin,
				SourceMessage:     entry.SourceMessageID,
				SourcePolicyEpoch: entry.SourcePolicyEpoch,
				Input:             entry.replayInputKey(),
			}
			pg, ok := groups[gk]
			if !ok {
				pg = &pendingGroup{
					key:        gk,
					firstKey:   key,
					firstEntry: entry,
					minMsgID:   entry.MsgID,
				}
				groups[gk] = pg
			}
			if key.Prefix.IsValid() {
				pg.prefixes = append(pg.prefixes, key.Prefix.String())
			} else {
				pg.prefixes = append(pg.prefixes, hex.EncodeToString([]byte(entry.NativeNLRI)))
			}
			if entry.MsgID < pg.minMsgID {
				pg.minMsgID = entry.MsgID
			}
			return true
		})
		return true
	})

	if len(groups) == 0 {
		return nil, nil
	}

	readPendingGroups(groups)
	result := make([]replayGroup, 0, len(groups))

	for _, pg := range groups {
		routeCopy := *pg.route
		routeCopy.Family = pg.key.Family
		routeCopy.PathID = pg.key.PathID
		routeCopy.AddPath = pg.key.AddPath
		routeCopy.SourcePeer = pg.key.SourcePeer
		if pg.key.NextHop != "" {
			routeCopy.NextHop = pg.key.NextHop
		}
		routeCopy.Prefix = pg.prefixes[0]
		routeCopy.RawNLRI = ""
		if !pg.firstKey.Prefix.IsValid() {
			routeCopy.RawNLRI = pg.prefixes[0]
		}
		routeCopy.MsgID = pg.minMsgID
		routeCopy.StaleLevel = pg.key.StaleLevel
		// A group whose recorded input cannot be read is left out
		// (stampReadInput logs it).
		if !pg.firstEntry.stampReadInput(&routeCopy, pg.input, pg.inputMeta, pg.inputReadable) {
			if leftOut == nil {
				leftOut = make(map[family.Family]int)
			}
			leftOut[pg.key.Family] += len(pg.prefixes)
			continue
		}

		result = append(result, replayGroup{
			Route:         &routeCopy,
			Prefixes:      pg.prefixes,
			MinMsgID:      pg.minMsgID,
			Family:        pg.key.Family,
			PathID:        pg.key.PathID,
			StaleLevel:    pg.key.StaleLevel,
			SourceID:      pg.key.SourceID,
			SourceOwner:   pg.key.SourceOwner,
			SourcePath:    pg.key.SourcePath,
			SourceAddPath: pg.key.SourceAddPath,
			LocalOrigin:   pg.key.LocalOrigin,
			// The ribOut entry's received revision, for initial-source-message.
			SourceMessageID:   pg.key.SourceMessage,
			SourcePolicyEpoch: pg.key.SourcePolicyEpoch,
		})
	}

	return result, leftOut
}

// sortGroupsForMinimalDeltas sorts replay groups to minimize attribute deltas.
func sortGroupsForMinimalDeltas(groups []replayGroup) {
	attrHashes := make([]uint64, len(groups))
	asPathStrs := make([]string, len(groups))
	for i := range groups {
		attrHashes[i] = attrHashSansASPath(groups[i].Route)
		asPathStrs[i] = asPathString(groups[i].Route.ASPath)
	}

	indices := make([]int, len(groups))
	for i := range indices {
		indices[i] = i
	}

	sort.SliceStable(indices, func(a, b int) bool {
		i, j := indices[a], indices[b]
		si, sj := groups[i].StaleLevel, groups[j].StaleLevel
		if si != sj {
			return si < sj
		}
		hi, hj := attrHashes[i], attrHashes[j]
		if hi != hj {
			return hi < hj
		}
		if asPathStrs[i] != asPathStrs[j] {
			return asPathStrs[i] < asPathStrs[j]
		}
		fi, fj := groups[i].Family, groups[j].Family
		if fi.AFI != fj.AFI {
			return fi.AFI < fj.AFI
		}
		if fi.SAFI != fj.SAFI {
			return fi.SAFI < fj.SAFI
		}
		return groups[i].PathID < groups[j].PathID
	})

	sorted := make([]replayGroup, len(groups))
	for i, idx := range indices {
		sorted[i] = groups[idx]
	}
	copy(groups, sorted)
}

// attrHashSansASPath hashes route attributes excluding AS_PATH.
func attrHashSansASPath(route *Route) uint64 {
	h := fnv.New64a()
	if route.Origin != nil {
		h.Write([]byte{byte(*route.Origin)}) //nolint:errcheck // hash.Write never errors
	}
	if route.MED != nil {
		var buf [4]byte
		buf[0] = byte(*route.MED >> 24)
		buf[1] = byte(*route.MED >> 16)
		buf[2] = byte(*route.MED >> 8)
		buf[3] = byte(*route.MED)
		h.Write(buf[:]) //nolint:errcheck // hash.Write never errors
	}
	if route.LocalPreference != nil {
		var buf [4]byte
		buf[0] = byte(*route.LocalPreference >> 24)
		buf[1] = byte(*route.LocalPreference >> 16)
		buf[2] = byte(*route.LocalPreference >> 8)
		buf[3] = byte(*route.LocalPreference)
		h.Write(buf[:]) //nolint:errcheck // hash.Write never errors
	}
	if route.NextHop != "" {
		h.Write([]byte(route.NextHop)) //nolint:errcheck // hash.Write never errors
	}
	for _, c := range route.Communities {
		var buf [4]byte
		v := uint32(c)
		buf[0] = byte(v >> 24)
		buf[1] = byte(v >> 16)
		buf[2] = byte(v >> 8)
		buf[3] = byte(v)
		h.Write(buf[:]) //nolint:errcheck // hash.Write never errors
	}
	for _, lc := range route.LargeCommunities {
		var buf [12]byte
		buf[0] = byte(lc.GlobalAdmin >> 24)
		buf[1] = byte(lc.GlobalAdmin >> 16)
		buf[2] = byte(lc.GlobalAdmin >> 8)
		buf[3] = byte(lc.GlobalAdmin)
		buf[4] = byte(lc.LocalData1 >> 24)
		buf[5] = byte(lc.LocalData1 >> 16)
		buf[6] = byte(lc.LocalData1 >> 8)
		buf[7] = byte(lc.LocalData1)
		buf[8] = byte(lc.LocalData2 >> 24)
		buf[9] = byte(lc.LocalData2 >> 16)
		buf[10] = byte(lc.LocalData2 >> 8)
		buf[11] = byte(lc.LocalData2)
		h.Write(buf[:]) //nolint:errcheck // hash.Write never errors
	}
	for _, ec := range route.ExtendedCommunities {
		h.Write(ec[:]) //nolint:errcheck // hash.Write never errors
	}
	return h.Sum64()
}

func asPathString(path []uint32) string {
	if len(path) == 0 {
		return ""
	}
	b := textbuf.Get()
	defer b.Release()
	for i, asn := range path {
		if i > 0 {
			b.Byte(' ')
		}
		b.Uint32(asn)
	}
	return b.String()
}

func (r *RIBManager) signalReplayReadyContext(parent context.Context, peerAddr string, initialReplay uint64) {
	var tb textbuf.Buffer
	command := tb.Str("request peer ").Str(peerAddr).Str(" plugin session ready session ").Uint(initialReplay).String()
	if r.dispatchHook != nil {
		r.dispatchHook(command)
		r.clearSessionReadyFailure(peerAddr)
		return
	}
	if r.plugin == nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	status, _, err := r.plugin.DispatchCommandInInstance(ctx, r.networkInstance, command)
	if err != nil {
		if parent.Err() != nil {
			r.clearSessionReadyFailure(peerAddr)
			return
		}
		r.recordSessionReadyFailure(peerAddr, initialReplay, status, err)
		return
	}
	if status == statusError {
		r.recordSessionReadyFailure(peerAddr, initialReplay, status, nil)
		return
	}
	r.clearSessionReadyFailure(peerAddr)
}

// replayGroupsContext replays groups under ctx and answers whether the caller may
// report the session: the engine sent or refused each group. It answers false when
// the session or the plugin ended, and when a request got no answer in time. In the
// last case the other groups went out, and it raised the error of the failed replay.
//
// The caller MUST NOT report the session on false: the peer's End-of-RIB would then
// say that an update is complete which is not.
//
// RFC 4724 Section 4: "once it completes the initial routing update"
func (r *RIBManager) replayGroupsContext(ctx context.Context, peerAddr string, groups []replayGroup, initialReplay uint64) bool {
	if len(groups) == 0 {
		return ctx.Err() == nil
	}

	// Clear any cursor state left over from a prior replay that aborted before
	// its terminating "update cursor done" (e.g. the peer dropped mid-replay,
	// which is best-effort and only logged). Without this reset, the first
	// group's full-attribute command merges against the stale cursor and
	// announces phantom attributes the new route does not carry. (I4)
	r.updateRouteContext(ctx, peerAddr)

	sortGroupsForMinimalDeltas(groups)

	var prev *Route
	total, unanswered := 0, 0 // routes
	var lost error            // of the first request that got no answer
groups:
	for i := range groups {
		if ctx.Err() != nil {
			return false
		}
		g := &groups[i]
		total += len(g.Prefixes)
		cmds := formatCursorCommands(g, prev)
		// A peer-up replay re-advertises Adj-RIB-Out through export policy as
		// a refresh does, so it carries the same export input.
		meta := replayRequestMeta(g.Route, g.MinMsgID, g.StaleLevel)
		var token textbuf.Buffer
		meta[bgptypes.InitialReplayMeta] = token.Uint(initialReplay).String()
		if g.LocalOrigin {
			meta[bgptypes.InitialLocalMeta] = true
		} else {
			meta[bgptypes.InitialSourcePeerMeta] = g.Route.SourcePeer
			meta[bgptypes.InitialSourceIDMeta] = strconv.FormatUint(uint64(g.SourceID), 10)
			meta[bgptypes.InitialSourceOwnerMeta] = strconv.FormatUint(g.SourceOwner, 10)
			meta[bgptypes.InitialSourceMessageMeta] = strconv.FormatUint(g.SourceMessageID, 10)
			if g.SourceAddPath {
				meta[bgptypes.InitialSourcePathMeta] = strconv.FormatUint(uint64(g.SourcePath), 10)
			}
		}
		for _, cmd := range cmds {
			if ctx.Err() != nil {
				return false
			}
			err := r.offerInitialReplay(ctx, rpc.UpdateRouteInput{
				PeerSelector: peerAddr, Command: cmd, Meta: meta, SourcePolicyEpoch: g.SourcePolicyEpoch,
			})
			if err != nil {
				if ctx.Err() != nil {
					return false
				}
				if isReplaySessionEnded(err) {
					return false // The next session has a replay and a report of its own.
				}
				if errors.Is(err, errReplayAnswerLost) {
					// The rest of the group is not offered: it is written against
					// a cursor that the engine may not have. The whole group
					// counts, an earlier command of it that was answered included.
					unanswered += len(g.Prefixes)
					if lost == nil {
						lost = err
					}
				}
				r.updateRouteContext(ctx, peerAddr)
				// A refused group is decided against, and it must not strand the
				// live-forward fence. Try the remaining independent groups with
				// full attributes after either failure.
				prev = nil
				continue groups
			}
		}
		if g.Route.RawAttrs == "" {
			prev = g.Route
		}
	}

	if ctx.Err() != nil {
		return false
	}
	r.updateRouteContext(ctx, peerAddr)
	if ctx.Err() != nil {
		return false
	}
	if lost != nil {
		r.reportReplayUnanswered(peerAddr, unanswered, total, lost)
		return false
	}
	return true
}

// offerInitialReplay sends one request of a peer-up replay. It reports a refusal
// of the engine here. It reports neither an answer that did not come in time, which
// is errReplayAnswerLost and which its caller counts, nor the end of the session.
func (r *RIBManager) offerInitialReplay(ctx context.Context, input rpc.UpdateRouteInput) error {
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := r.updateRouteRequestResult(work, input)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return err
	}
	if isReplaySessionEnded(err) {
		return err
	}
	// An answer that comes after the time of the request counts as none.
	late := errors.Is(err, context.DeadlineExceeded)
	if !late {
		late = isReplayAnswerLost(work, output, err)
	}
	if late {
		return fmt.Errorf("%w: %w", errReplayAnswerLost, err)
	}
	r.reportForwardRefused(forwardOpUpdateRoute, input.PeerSelector, "", err)
	return err
}

// replayFenceEffect says what a session that bgp-rib does not report holds back.
const replayFenceEffect = "an End-of-RIB and later changes that are still held for it leave when the replay fence falls"

// reportReplayUnanswered logs and raises the error of a peer-up replay in which the
// engine gave no answer in time for unanswered of its total routes. bgp-rib does not
// repeat that replay, so the fix is a new session of the peer.
func (r *RIBManager) reportReplayUnanswered(peerAddr string, unanswered, total int, cause error) {
	fix := bgp.ResetPeerCommand(r.networkInstance, peerAddr)
	var msgBuf textbuf.Buffer
	msg := msgBuf.Str("bgp-rib: peer-up replay for peer ").Str(bgp.PeerInInstance(r.networkInstance, peerAddr)).
		Str(" failed (the BGP engine gave no answer within 10 seconds for ").Int(int64(unanswered)).
		Str(" of ").Int(int64(total)).
		Str(" routes); the peer may be missing these routes; ").Str(replayFenceEffect).String()
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPForwardRefused, peerAddr, msg, fix)
	logger().Warn(msg,
		"code", codeDoctorBGPForwardRefused,
		"network-instance", r.networkInstance,
		"peer", peerAddr,
		"unanswered", unanswered,
		"routes", total,
		"error", cause,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// resendGroupsWithCursor replays routes using cursor mode for manual resend.
// Unlike runPeerUpReplay, it does not send "plugin session ready".
// Both replay paths build stale and replay metadata with replayRequestMeta:
// replayGroupsContext sends through offerInitialReplay and
// resendGroupsWithCursor sends through offerReplay.
//
// Every command carries meta["replay"], and it is what keeps this rail reaching
// the wire. The session is UP, so the destination peer's Adj-RIB-Out holds every
// route being resent and would withhold each one under RFC 4271 Section 9.2
// (reactor/adj_rib_out.go). This rail is what `clear bgp rib out` and the
// RFC 2918 Section 3 refresh behind it reach, and answering a request to re-send
// with silence is the failure the marker exists to prevent.
//
// Peer-up replay also carries the marker so its sent-event feedback preserves
// the stored source peer and stale level instead of claiming a new local route.
//
// resent counts the routes of every group the engine accepted whole. A group
// with a refused command is abandoned as replayGroupsContext abandons one:
// the cursor is reset so the next group carries full attributes rather than a
// delta against a state the engine never took, and the group's routes count
// in refused, including any an earlier command of that group delivered. A group
// the engine could not send yet counts in neither: its keys go to offers, as
// does each failure. Once the session ended, every group left counts in refused.
//
// Every route command is bound to target, the destination Session the caller
// captured (sendReplayResult), so a route of a source whose session is down but
// retained reaches the engine's retained source lease. The cursor resets stay
// selector-only: the cursor is keyed by process and selector, and the
// selector is the capture's own address.
func (r *RIBManager) resendGroupsWithCursor(target replayDestination, groups []replayGroup, offers *refreshOffers) (resent, refused int) {
	if len(groups) == 0 {
		return 0, 0
	}
	peerAddr := target.peer.String()

	// Reset stale cursor state from a prior aborted replay before the first
	// group merges against it (see replayGroupsContext). (I4)
	r.updateRoute(peerAddr)

	sortGroupsForMinimalDeltas(groups)

	var prev *Route
	for i := range groups {
		g := &groups[i]
		if offers.ended != nil {
			refused += len(g.Prefixes)
			continue
		}
		keys, err := replayGroupKeys(g)
		if err == nil {
			err = r.offerReplay(context.Background(), target, &replayOffer{
				commands: formatCursorCommands(g, prev), again: formatCursorCommands(g, nil),
				route: g.Route, sentID: g.MinMsgID, staleLevel: g.StaleLevel, epoch: g.SourcePolicyEpoch,
			}, offers)
		}
		offers.note(err, keys...)
		if err != nil {
			r.updateRoute(peerAddr)
			prev = nil
			if !isReplayUnsettled(err) {
				refused += len(g.Prefixes)
			}
			continue
		}
		resent += len(g.Prefixes)
		if g.Route.RawAttrs == "" {
			prev = g.Route
		}
	}

	r.updateRoute(peerAddr)
	return resent, refused
}

const maxNLRIBytesPerCommand = 4000

// formatCursorCommands builds one or more cursor commands for a replay group.
func formatCursorCommands(g *replayGroup, prev *Route) []string {
	if g.Route.RawAttrs != "" {
		return formatRawGroupCommands(g)
	}
	var b textbuf.Buffer
	b.Str("update cursor ")

	if prev == nil {
		appendAllAttrs(&b, g.Route)
	} else {
		appendAttrDelta(&b, prev, g.Route)
	}

	var tb textbuf.Buffer
	// RFC 4271 Section 4.3, RFC 4760 Section 2: the section keyword names the
	// UPDATE section the route travels in.
	if textparse.LegacyNLRISection(g.Family.String(), textparse.IPv6NextHopText(g.Route.NextHop)) {
		tb.Str("nlri")
	} else {
		tb.Str("mp ").Str(g.Family.String())
	}
	if g.Route.AddPath {
		tb.Str(" path-information ").Uint32(g.PathID)
	}
	tb.Str(" add")
	nlriSuffix := tb.String()

	header := b.String()

	totalSize := len(header) + len(nlriSuffix)
	for _, p := range g.Prefixes {
		totalSize += 1 + len(p)
	}

	if totalSize <= maxNLRIBytesPerCommand || len(g.Prefixes) == 1 {
		// header was extracted via b.String(), which detaches the heap-backed
		// buffer and leaves b empty; rebuild from header rather than appending
		// to b (textbuf.String() is not a non-destructive snapshot like
		// strings.Builder.String()).
		b.Reset().Str(header).Str(nlriSuffix)
		for _, p := range g.Prefixes {
			b.Byte(' ').Str(p)
		}
		return []string{b.String()}
	}

	var commands []string
	var cmdBuf textbuf.Buffer
	cmdBuf.Str(header).Str(nlriSuffix)
	currentSize := len(header) + len(nlriSuffix)
	count := 0

	for _, p := range g.Prefixes {
		entryLen := 1 + len(p)
		if count > 0 && currentSize+entryLen > maxNLRIBytesPerCommand {
			commands = append(commands, cmdBuf.String())
			cmdBuf.Reset().Str("update cursor ").Str(nlriSuffix)
			currentSize = len("update cursor ") + len(nlriSuffix)
			count = 0
		}
		cmdBuf.Byte(' ').Str(p)
		currentSize += entryLen
		count++
	}

	if count > 0 {
		commands = append(commands, cmdBuf.String())
	}
	return commands
}

// formatRawGroupCommands batches native NLRIs without interpreting attributes.
// Each command is self-contained and does not change the text cursor.
func formatRawGroupCommands(g *replayGroup) []string {
	var commands []string
	var b textbuf.Buffer
	size := 0
	route := *g.Route
	for _, prefix := range g.Prefixes {
		route.Prefix = prefix
		if g.Route.RawNLRI != "" {
			route.RawNLRI = prefix
		}
		raw := bgp.RouteNLRIHex(&route)
		if size > 0 && size+1+len(raw) > maxNLRIBytesPerCommand {
			commands = append(commands, b.String())
			size = 0
		}
		if size == 0 {
			command := formatRouteCommand(&route)
			b.Reset().Str(command)
			size = len(command)
		} else {
			b.Byte(' ').Str(raw)
			size += 1 + len(raw)
		}
	}
	if size > 0 {
		commands = append(commands, b.String())
	}
	return commands
}

func appendAllAttrs(b *textbuf.Buffer, route *Route) {
	if route.Origin != nil {
		b.Str("origin ")
		b.Str(route.Origin.LowerString())
		b.Byte(' ')
	}
	if len(route.ASPath) > 0 {
		b.Str("as-path [")
		for i, asn := range route.ASPath {
			if i > 0 {
				b.Byte(' ')
			}
			b.Str(textbuf.StringUint32(asn))
		}
		b.Str("] ")
	}
	if route.MED != nil {
		b.Str("med ")
		b.Str(textbuf.StringUint32(*route.MED))
		b.Byte(' ')
	}
	if route.LocalPreference != nil {
		b.Str("local-preference ")
		b.Str(textbuf.StringUint32(*route.LocalPreference))
		b.Byte(' ')
	}
	if len(route.Communities) > 0 {
		b.Str("community [")
		for i, c := range route.Communities {
			if i > 0 {
				b.Byte(' ')
			}
			b.Str(c.String())
		}
		b.Str("] ")
	}
	if len(route.LargeCommunities) > 0 {
		b.Str("large-community [")
		for i, lc := range route.LargeCommunities {
			if i > 0 {
				b.Byte(' ')
			}
			b.Str(lc.String())
		}
		b.Str("] ")
	}
	if len(route.ExtendedCommunities) > 0 {
		b.Str("extended-community [")
		for i, ec := range route.ExtendedCommunities {
			if i > 0 {
				b.Byte(' ')
			}
			b.Str(hex.EncodeToString(ec[:]))
		}
		b.Str("] ")
	}
	if route.NextHop != "" {
		b.Str("next-hop ")
		b.Str(route.NextHop)
		b.Byte(' ')
	}
}

func appendAttrDelta(b *textbuf.Buffer, prev, curr *Route) {
	if !originEqual(prev.Origin, curr.Origin) {
		if curr.Origin != nil {
			b.Str("origin ")
			b.Str(curr.Origin.LowerString())
			b.Byte(' ')
		} else {
			b.Str("del origin ")
		}
	}
	if !asPathEqual(prev.ASPath, curr.ASPath) {
		if len(curr.ASPath) > 0 {
			b.Str("as-path [")
			for i, asn := range curr.ASPath {
				if i > 0 {
					b.Byte(' ')
				}
				b.Str(textbuf.StringUint32(asn))
			}
			b.Str("] ")
		} else {
			b.Str("del as-path ")
		}
	}
	if !uint32PtrEqual(prev.MED, curr.MED) {
		if curr.MED != nil {
			b.Str("med ")
			b.Str(textbuf.StringUint32(*curr.MED))
			b.Byte(' ')
		} else {
			b.Str("del med ")
		}
	}
	if !uint32PtrEqual(prev.LocalPreference, curr.LocalPreference) {
		if curr.LocalPreference != nil {
			b.Str("local-preference ")
			b.Str(textbuf.StringUint32(*curr.LocalPreference))
			b.Byte(' ')
		} else {
			b.Str("del local-preference ")
		}
	}
	if !communitiesEqual(prev.Communities, curr.Communities) {
		if len(curr.Communities) > 0 {
			b.Str("community [")
			for i, c := range curr.Communities {
				if i > 0 {
					b.Byte(' ')
				}
				b.Str(c.String())
			}
			b.Str("] ")
		} else {
			b.Str("del community ")
		}
	}
	if !largeCommunitiesEqual(prev.LargeCommunities, curr.LargeCommunities) {
		if len(curr.LargeCommunities) > 0 {
			b.Str("large-community [")
			for i, lc := range curr.LargeCommunities {
				if i > 0 {
					b.Byte(' ')
				}
				b.Str(lc.String())
			}
			b.Str("] ")
		} else {
			b.Str("del large-community ")
		}
	}
	if !extCommunitiesEqual(prev.ExtendedCommunities, curr.ExtendedCommunities) {
		if len(curr.ExtendedCommunities) > 0 {
			b.Str("extended-community [")
			for i, ec := range curr.ExtendedCommunities {
				if i > 0 {
					b.Byte(' ')
				}
				b.Str(hex.EncodeToString(ec[:]))
			}
			b.Str("] ")
		} else {
			b.Str("del extended-community ")
		}
	}
	if prev.NextHop != curr.NextHop {
		if curr.NextHop == "" {
			b.Str("del next-hop ")
		} else {
			b.Str("next-hop ")
			b.Str(curr.NextHop)
			b.Byte(' ')
		}
	}
}

func originEqual(a, b *attribute.Origin) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func asPathEqual(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func uint32PtrEqual(a, b *uint32) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func communitiesEqual(a, b []attribute.Community) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func largeCommunitiesEqual(a, b []attribute.LargeCommunity) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func extCommunitiesEqual(a, b []attribute.ExtendedCommunity) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// collectDirectRefeedRowsLocked snapshots the direct locally originated
// Adj-RIB-Out rows (LocalOrigin && !ConfigStatic && !Selected) of one captured
// destination session and family, mapping NextHopSelf rows to route.NextHop =
// "self" so FormatAnnounceCommand emits "nhop set self". Caller MUST hold peerMu.
//
// leftOut counts the rows whose sent attributes are not stored
// (ribOutEntry.forgetBlocks): no announcement can be built from them.
func (r *RIBManager) collectDirectRefeedRowsLocked(owner, session uint64, fam family.Family) (routes []*Route, leftOut int) {
	familyRoutes := r.ribOut.FamilyView(owner, fam)
	// refuse-by-default: guards refeedLocal -- a peer/family with no sent routes has no direct rows to rebuild
	if familyRoutes.Empty() {
		return nil, 0
	}
	type directCandidate struct {
		key   ribOutKey
		entry ribOutEntry
		label string
	}
	var candidates []directCandidate
	familyRoutes.Range(func(key ribOutKey, entry ribOutEntry) bool {
		if !entry.LocalOrigin {
			return true
		}
		if entry.ConfigStatic {
			return true
		}
		if entry.Selected {
			return true
		}
		if entry.DestinationSession != session {
			return true
		}
		if entry.blocksRefused() {
			leftOut++
			return true
		}
		candidates = append(candidates, directCandidate{
			key:   key,
			entry: entry,
			label: ribOutKeyLabel(key, entry),
		})
		return true
	})
	// refuse-by-default: guards refeedLocal -- no matching direct rows in this family and session
	if len(candidates) == 0 {
		return nil, leftOut
	}
	slices.SortFunc(candidates, func(a, b directCandidate) int {
		if c := cmp.Compare(a.label, b.label); c != 0 {
			return c
		}
		if c := cmp.Compare(a.key.PathID, b.key.PathID); c != 0 {
			return c
		}
		return cmp.Compare(a.entry.MsgID, b.entry.MsgID)
	})
	routes = make([]*Route, 0, len(candidates))
	// peerMu keeps every block the candidates name, from before this mark.
	mark := pool.Mark(attrtable.ReadReplay)
	defer mark.End()
	for i := range candidates {
		cand := &candidates[i]
		route := reconstructRoute(cand.entry, fam, cand.key)
		if cand.entry.NextHopSelf {
			route.NextHop = "self"
		}
		routes = append(routes, route)
	}
	return routes, leftOut
}

// refeedLocal rebuilds every direct locally originated Adj-RIB-Out row of req
// through one bound Expected update-route write that carries no replay marker
// and no BoRR/EoRR/EoR markers.
//
// A row the engine held back is passed over and not counted as rebuilt: the
// election that owes the key, or the newer write that overtook the row, sends the
// current next hop. That holds only when this RIB applied every sent event from
// before the next hop changed, because a write it does not know yet can carry the
// old one. The caller MUST wait for those events first
// (Peer.runRefeedLocalIfAvailable in the reactor).
//
// A row whose sent attributes are not stored is passed over too. Nothing else
// sends it, so the answer then has "left-out", their number, beside "rebuilt". It
// is no error, because the pass of the caller would end there and leave the other
// families with the old next hop.
func (r *RIBManager) refeedLocal(ctx context.Context, req boundFamilyRequest, send replaySendFunc) (map[string]any, error) {
	if !r.currentRefreshSession(req.peer, req.owner, req.session, true) {
		return nil, opererr.New(
			"the captured destination session is no longer current",
			"Direct-row refeed must preserve the destination's live captured owner and session.",
			fixShowRIBStatus,
		)
	}
	r.peerMu.RLock()
	rows, leftOut := r.collectDirectRefeedRowsLocked(req.owner, req.session, req.family)
	r.peerMu.RUnlock()

	result := map[string]any{
		rowKeyPeer:     req.peer.String(),
		kwBoundOwner:   req.owner,
		kwBoundSession: req.session,
		rowKeyFamily:   req.family.String(),
		"rebuilt":      0,
	}
	if leftOut > 0 {
		result["left-out"] = leftOut
	}
	if len(rows) == 0 {
		return result, nil
	}
	if send == nil {
		return nil, opererr.New(
			"direct-row refeed has no bound update-route sender",
			"The RIB process cannot issue bound rebuild requests without an engine RPC sender.",
			r.advertiseRepair(),
		)
	}

	rebuilt := 0
	for _, route := range rows {
		if err := ctx.Err(); err != nil {
			return nil, opererr.Wrap(
				err,
				"direct-row refeed did not complete before the deadline",
				"The command deadline expired before every direct row was rebuilt.",
				fixShowRIBStatus,
			)
		}
		if !r.currentRefreshSession(req.peer, req.owner, req.session, true) {
			var fix textbuf.Buffer
			fix.Str(fixShowBGPPeerPrefix).Str(req.peer.String())
			return nil, opererr.New(
				"the captured destination session has ended",
				"The destination session ended before direct-row refeed completed; its replacement session advertises current routes from scratch.",
				fix.String(),
			)
		}
		err := r.refeedLocalRow(ctx, req, route, send)
		if isRouteHeldBack(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		rebuilt++
	}
	result["rebuilt"] = rebuilt
	return result, nil
}

// refeedLocalRow sends one bound Expected non-replay update-route write for a
// single direct row and validates the returned UpdateRouteOutput.
func (r *RIBManager) refeedLocalRow(ctx context.Context, req boundFamilyRequest, route *Route, send replaySendFunc) error {
	if route.MsgID == 0 {
		var problem textbuf.Buffer
		problem.Str("direct row ").Str(route.Prefix).Str(" has no stored sent receipt")
		return opererr.New(
			problem.String(),
			"A bound Expected rebuild requires the row's stored sent message receipt.",
			fixShowRIBStatus,
		)
	}
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	deadline, _ := work.Deadline()
	var receipt textbuf.Buffer
	input := rpc.UpdateRouteInput{
		PeerSelector:       req.peer.String(),
		DestinationOwner:   req.owner,
		DestinationSession: req.session,
		DeadlineMS:         deadline.UnixMilli(),
		Command:            formatRouteCommand(route),
		Meta: map[string]any{
			bgptypes.SentOwnerMessageMeta: receipt.Uint(route.MsgID).String(),
		},
	}
	output, err := send(work, input)
	if refusal := classifyRetiredSession(req.session, output, err); refusal != nil {
		r.settleReplaySessionRetired(req.owner, req.session, refusal)
		var fix textbuf.Buffer
		fix.Str(fixShowBGPPeerPrefix).Str(req.peer.String())
		return opererr.Wrap(
			refusal,
			"the captured destination session has ended",
			"The destination session retired before direct-row refeed completed; its replacement session advertises current routes from scratch.",
			fix.String(),
		)
	}
	if isRouteHeldBack(err) {
		return err // refeedLocal passes the row over, so no operator reads this.
	}
	if err != nil {
		var why textbuf.Buffer
		why.Str("The bound rebuild request for ").Str(route.Prefix).Str(" failed on the engine or transport.")
		return opererr.Wrap(err, "direct-row refeed request failed", why.String(), fixShowRIBStatus)
	}
	if output == nil {
		var why textbuf.Buffer
		why.Str("The bound rebuild for ").Str(route.Prefix).Str(" returned no writer output.")
		return opererr.New("direct-row refeed received no bound update-route output", why.String(), fixShowRIBStatus)
	}
	if output.Failure != "" {
		var problem textbuf.Buffer
		problem.Str("direct-row refeed failed for ").Str(route.Prefix).Str(": ").Str(output.Failure)
		return opererr.New(problem.String(), "The engine refused the bound rebuild for this direct row.", fixShowRIBStatus)
	}
	if len(output.Warnings) != 0 {
		var problem textbuf.Buffer
		problem.Str("direct row ").Str(route.Prefix).Str(" was not rebuilt: ").Str(strings.Join(output.Warnings, "; "))
		return opererr.New(
			problem.String(),
			"The final writer left the bound rebuild off the wire because its sent receipt was overtaken or its path is no longer current.",
			fixShowRIBStatus,
		)
	}
	return nil
}
