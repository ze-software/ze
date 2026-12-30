// Design: docs/architecture/plugin/rib-storage-design.md — BGP stop-drain Adj-RIB-Out replay
// RFC: standards/rfc/short/rfc8326.md — Section 4.2 re-advertisement on graceful shutdown
// RFC: standards/rfc/short/rfc4271.md — Section 9.2 duplicate suppression (cut skip)
// Overview: rib.go — RIBManager, ribOut, commandDecls
// Related: rib_replay.go — groupKey, replayGroup, formatCursorCommands
// Related: rib_commands.go — outboundResend, doRegisterBuiltinCommands
package rib

import (
	"context"
	"encoding/hex"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	kwDrainGeneration = "generation"
	kwDrainEpoch      = "epoch"
	kwDrainCut        = "cut"
	kwDrainInstance   = "instance"
	jsonKeyResent     = "resent"
)

// drainReplayRequest carries the validated arguments of
// "request bgp rib drain-replay generation <G> epoch <N> [cut <M>] [instance <name...>]".
type drainReplayRequest struct {
	epoch     drainverdict.Epoch
	cut       uint64
	instances []string
}

// drainReplayCommand handles the hidden internal command
// "request bgp rib drain-replay generation <G> epoch <N> [cut <M>] [instance <name...>]".
func (r *RIBManager) drainReplayCommand(_ string, args []string) (string, any, error) {
	req, err := parseDrainReplayArgs(args)
	if err != nil {
		return statusError, nil, err
	}
	if !drainReplayMatchesInstance(r.networkInstance, req.instances) {
		return statusDone, map[string]any{jsonKeyResent: 0, reconcileKeyRefused: 0, jsonKeyPeers: 0}, nil
	}
	result, err := r.drainReplayWalk(req)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, result, nil
}

// drainReplayMatchesInstance reports whether mgrInstance is targeted by a
// parsed instance filter (empty filter targets every instance).
func drainReplayMatchesInstance(mgrInstance string, instances []string) bool {
	if len(instances) == 0 {
		return true
	}
	return slices.Contains(instances, normalizeInstanceName(mgrInstance))
}

// parseDrainReplayArgs parses "generation <G> epoch <N> [cut <M>] [instance <name...>]".
func parseDrainReplayArgs(args []string) (drainReplayRequest, error) {
	refuse := func(detail string) (drainReplayRequest, error) {
		var problem textbuf.Buffer
		problem.Str(cmdDrainReplay).Str(": ").Str(detail)
		return drainReplayRequest{}, opererr.New(
			problem.String(),
			"Drain replay requires unsigned integer arguments: generation <G> epoch <N> [cut <M>] [instance <name...>].",
			"request bgp rib drain-replay generation 0 epoch 1 cut 0",
		)
	}
	if len(args) < 4 {
		return refuse("expected generation <G> epoch <N> [cut <M>] [instance <name...>]")
	}
	if args[0] != kwDrainGeneration {
		return refuse("expected generation keyword")
	}
	gen, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil {
		return refuse("generation must be an unsigned integer")
	}
	if args[2] != kwDrainEpoch {
		return refuse("expected epoch keyword")
	}
	counter, err := strconv.ParseUint(args[3], 10, 64)
	if err != nil {
		return refuse("epoch must be an unsigned integer")
	}
	pos := 4
	var cut uint64
	if pos < len(args) && args[pos] == kwDrainCut {
		if pos+1 >= len(args) {
			return refuse("expected cut value")
		}
		parsedCut, cutErr := strconv.ParseUint(args[pos+1], 10, 64)
		if cutErr != nil {
			return refuse("cut must be an unsigned integer")
		}
		cut = parsedCut
		pos += 2
	}
	var instances []string
	if pos < len(args) {
		if args[pos] != kwDrainInstance {
			return refuse("expected cut or instance keyword")
		}
		instances = parseDrainReplayInstances(args[pos+1:])
		if len(instances) == 0 {
			return refuse("expected at least one instance name after instance keyword")
		}
	}
	return drainReplayRequest{
		epoch:     drainverdict.Epoch{Generation: gen, Counter: counter},
		cut:       cut,
		instances: instances,
	}, nil
}

// parseDrainReplayInstances normalizes and deduplicates instance names supplied
// either as separate trailing tokens or a single space-separated rest-of-line value.
func parseDrainReplayInstances(raw []string) []string {
	var out []string
	for _, token := range raw {
		for field := range strings.FieldsSeq(token) {
			norm := normalizeInstanceName(field)
			if !slices.Contains(out, norm) {
				out = append(out, norm)
			}
		}
	}
	return out
}

// drainReplayWalk snapshots every up peer's ribOut under the peerMu write lock,
// checks and advances drainSnapshotEpoch inside that same critical section,
// and dispatches cursor replay commands carrying meta["replay"] = "drain".
func (r *RIBManager) drainReplayWalk(req drainReplayRequest) (map[string]any, error) {
	r.peerMu.Lock()
	if r.drainSnapshotTaken {
		if req.epoch.Before(r.drainSnapshotEpoch) {
			stored := r.drainSnapshotEpoch
			r.peerMu.Unlock()
			var problem textbuf.Buffer
			problem.Str(cmdDrainReplay).Str(" refused older epoch (").Str(req.epoch.String()).
				Str(") behind snapshot epoch (").Str(stored.String()).Byte(')')
			return nil, opererr.New(
				problem.String(),
				"A newer drain replay snapshot has already been taken, so an older reordered request cannot run.",
				fixShowRIBStatus,
			)
		}
	}
	r.drainSnapshotTaken = true
	r.drainSnapshotEpoch = req.epoch

	var peersToResend []uint64
	groupsToResend := make(map[uint64][]replayGroup)
	destinations := make(map[uint64]replayDestination)

	r.ribOut.RangePeers(func(peer uint64) bool {
		if !r.peerUp[peer] {
			return true
		}
		address, known := r.peerAddressLocked(peer)
		if !known {
			return true
		}
		target, captured := r.replayDestinationLocked(peer, address)
		if !captured {
			logger().Warn("bgp drain replay skipped a destination whose captured session names another peer",
				"peer", address, "code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
			return true
		}
		groups := r.collectGroupedRibOutRoutesForDrainLocked(peer, req.cut)
		if len(groups) > 0 {
			peersToResend = append(peersToResend, peer)
			destinations[peer] = target
			groupsToResend[peer] = groups
		}
		return true
	})
	r.peerMu.Unlock()

	slices.Sort(peersToResend)

	resent, refused := 0, 0
	for _, peer := range peersToResend {
		peerResent, peerRefused := r.resendDrainRoutesWithCursor(destinations[peer], groupsToResend[peer])
		resent += peerResent
		refused += peerRefused
	}

	return map[string]any{"resent": resent, "refused": refused, jsonKeyPeers: len(peersToResend)}, nil
}

// collectGroupedRibOutRoutesForDrainLocked collects every ribOut entry for
// destinationOwner whose MsgID is at or below cut (when cut > 0).
//
// Unlike peer-up and ROUTE-REFRESH walks, it skips NO entry for RPKI
// eligibility or ConfigStatic: the path is already advertised on the peer and
// the drain replay only re-advertises it so the session writer can apply
// f(U, scope).
//
// Caller MUST hold r.peerMu.
func (r *RIBManager) collectGroupedRibOutRoutesForDrainLocked(destinationOwner, cut uint64) []replayGroup {
	// refuse-by-default: guards drainReplayCommand -- a peer with zero advertised routes has no ribOut bucket yet
	if !r.ribOut.HasPeer(destinationOwner) {
		return nil
	}

	type pendingGroup struct {
		key      groupKey
		firstKey ribOutKey
		prefixes []string
		minMsgID uint64
	}

	groups := make(map[groupKey]*pendingGroup)

	r.ribOut.RangePeer(destinationOwner, func(fam family.Family, key ribOutKey, entry ribOutEntry) bool {
		if cut > 0 && entry.MsgID > cut {
			// RFC 4271 Section 9.2: a write whose sent receipt carries a
			// message ID above the cut M already went out under the new
			// drain scope, so skipping it avoids a duplicate UPDATE.
			return true
		}
		_, receivedLLGRStale := r.sentSourceState(fam, key, entry)
		gk := groupKey{
			Family:            fam,
			AttrHandle:        entry.AttrHandle,
			PathID:            key.PathID,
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
		}
		pg, ok := groups[gk]
		if !ok {
			pg = &pendingGroup{
				key:      gk,
				firstKey: key,
				minMsgID: entry.MsgID,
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

	if len(groups) == 0 {
		return nil
	}

	decoded := make(map[attrpool.Handle]*Route)
	result := make([]replayGroup, 0, len(groups))

	for _, pg := range groups {
		route, ok := decoded[pg.key.AttrHandle]
		if !ok {
			route = reconstructRoute(ribOutEntry{AttrHandle: pg.key.AttrHandle}, pg.key.Family, pg.firstKey)
			decoded[pg.key.AttrHandle] = route
		}

		routeCopy := *route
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

		result = append(result, replayGroup{
			Route:             &routeCopy,
			Prefixes:          pg.prefixes,
			MinMsgID:          pg.minMsgID,
			Family:            pg.key.Family,
			PathID:            pg.key.PathID,
			StaleLevel:        pg.key.StaleLevel,
			SourceID:          pg.key.SourceID,
			SourceOwner:       pg.key.SourceOwner,
			SourcePath:        pg.key.SourcePath,
			SourceAddPath:     pg.key.SourceAddPath,
			LocalOrigin:       pg.key.LocalOrigin,
			SourceMessageID:   pg.key.SourceMessage,
			SourcePolicyEpoch: pg.key.SourcePolicyEpoch,
		})
	}

	return result
}

// drainReplayRequestMeta builds the metadata of one drain-replay update-route
// request: meta["replay"] = "drain", the sent-owner receipt, and the LLGR
// stale level when present.
func drainReplayRequestMeta(sentMessage uint64, staleLevel uint8) map[string]any {
	var receipt textbuf.Buffer
	meta := map[string]any{
		metaKeyReplay:                 metaReplayDrain,
		bgptypes.SentOwnerMessageMeta: receipt.Uint(sentMessage).String(),
	}
	if staleLevel > 0 {
		meta[metaKeyStale] = staleLevel
	}
	return meta
}

// offerGroupCommands sends the commands of one group in order. One that the engine
// held a route back from does not stop the others: the engine took its attributes,
// so the cursor holds them for the next command. Any other error ends the group and
// is returned.
func offerGroupCommands(commands []string, send func(command string) error) (heldBack bool, err error) {
	for _, command := range commands {
		sendErr := send(command)
		if sendErr == nil {
			continue
		}
		if !isRouteHeldBack(sendErr) {
			return heldBack, sendErr
		}
		heldBack = true
	}
	return heldBack, nil
}

// updateHeldRoute is updateRouteRequest for the offer of a route the destination
// holds. An answer that the engine held the route back raises no doctor issue:
// another write settles that route.
func (r *RIBManager) updateHeldRoute(ctx context.Context, input rpc.UpdateRouteInput) error {
	_, err := r.updateRouteRequestResult(ctx, input)
	if err == nil {
		return nil
	}
	if isRouteHeldBack(err) {
		return err
	}
	r.reportForwardRefused(forwardOpUpdateRoute, input.PeerSelector, "", err)
	return err
}

// resendDrainRoutesWithCursor replays a peer's drain groups using cursor mode
// without BoRR/EoRR markers. Every command carries meta["replay"] = "drain"
// beside sent-owner-message.
//
// A route the engine held back is not offered again. The election that owes it, the
// newer write that overtook it, or the RIB's replacement of a route whose source
// ended goes through the session writer, which adds what the drain scope asks for.
//
// resent counts the routes of every group the engine accepted whole, and refused
// those of every group it refused. A group with a route held back counts in neither.
func (r *RIBManager) resendDrainRoutesWithCursor(target replayDestination, groups []replayGroup) (resent, refused int) {
	if len(groups) == 0 {
		return 0, 0
	}
	peerAddr := target.peer.String()

	r.updateRoute(peerAddr)
	sortGroupsForMinimalDeltas(groups)

	var prev *Route
	for i := range groups {
		g := &groups[i]
		meta := drainReplayRequestMeta(g.MinMsgID, g.StaleLevel)
		heldBack, err := offerGroupCommands(formatCursorCommands(g, prev), func(command string) error {
			return r.sendDrainReplay(context.Background(), target, rpc.UpdateRouteInput{
				Command: command, Meta: meta, SourcePolicyEpoch: g.SourcePolicyEpoch,
			})
		})
		if err != nil {
			r.updateRoute(peerAddr)
			refused += len(g.Prefixes)
			prev = nil
			continue
		}
		if !heldBack {
			resent += len(g.Prefixes)
		}
		if g.Route.RawAttrs == "" {
			prev = g.Route
		}
	}

	r.updateRoute(peerAddr)
	return resent, refused
}

// sendDrainReplay dispatches one drain-replay request to target. Unlike
// sendReplay (which excludes ordinary selected-output destinations handled by
// selectedDispatch), drain replay covers every up destination, ordinary and
// RS/RR alike. Caller MUST NOT hold r.peerMu.
func (r *RIBManager) sendDrainReplay(ctx context.Context, target replayDestination, input rpc.UpdateRouteInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !r.currentDrainSession(target.peer, target.owner, target.session) {
		return errReplayDestinationEnded
	}
	input.PeerSelector = target.peer.String()
	if target.session == 0 {
		return r.updateHeldRoute(ctx, input)
	}
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	deadline, _ := work.Deadline()
	input.DestinationOwner = target.owner
	input.DestinationSession = target.session
	input.DeadlineMS = deadline.UnixMilli()
	return r.updateHeldRoute(work, input)
}

// currentDrainSession reports whether target still names an up destination
// session of owner at peer. Caller MUST NOT hold r.peerMu.
func (r *RIBManager) currentDrainSession(peer netip.Addr, owner, session uint64) bool {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	if !r.peerUp[owner] {
		return false
	}
	metadata := r.peerMeta[owner]
	if session == 0 {
		return metadata == nil || metadata.refreshSession == 0
	}
	if owner == 0 {
		return false
	}
	if metadata == nil {
		return false
	}
	if metadata.Address != peer {
		return false
	}
	if metadata.refreshSession != session {
		return false
	}
	return metadata.refreshOwner == owner
}
