// Design: docs/architecture/plugin/rib-storage-design.md — committed export-policy local Adj-RIB-Out reconciliation
// RFC: standards/rfc/short/rfc4271.md — Section 9.1.3 exclusion withdrawal and Section 9.2 duplicate suppression
// Overview: rib.go — RIBManager, ribOut, commandDecls
// Related: rib_replay_input.go — stampReplayInput, replayRequestMeta
// Related: rib_selected_dispatch.go — selectedDispatch ownership
package rib

import (
	"context"
	"encoding/hex"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	reconcileKeyReplayed          = "replayed"
	reconcileKeyRefused           = "refused"
	reconcileKeySkippedUnrecorded = "skipped_unrecorded"
)

// reconcileExportLocalRequest carries the validated arguments of
// "request bgp rib reconcile-export-local <destination> <peer-owner> <session-id>".
type reconcileExportLocalRequest struct {
	peer    netip.Addr
	owner   uint64
	session uint64
}

// reconcileExportLocalCommand handles the hidden internal command
// "request bgp rib reconcile-export-local <destination> <peer-owner> <session-id>".
func (r *RIBManager) reconcileExportLocalCommand(_ string, args []string) (string, any, error) {
	req, err := parseReconcileExportLocalArgs(args)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, r.reconcileExportLocal(req), nil
}

// parseReconcileExportLocalArgs parses "<destination> <peer-owner> <session-id>".
func parseReconcileExportLocalArgs(args []string) (reconcileExportLocalRequest, error) {
	refuse := func(detail string) (reconcileExportLocalRequest, error) {
		var problem textbuf.Buffer
		problem.Str(ribevents.ReconcileExportLocalCommand).Str(": ").Str(detail)
		return reconcileExportLocalRequest{}, opererr.New(
			problem.String(),
			"Local export reconciliation requires a peer IP address, a nonzero peer owner ID, and a session ID.",
			"request bgp rib reconcile-export-local 192.0.2.1 1 1",
		)
	}
	if len(args) != 3 {
		return refuse("expected <destination> <peer-owner> <session-id>")
	}
	peer, err := netip.ParseAddr(args[0])
	if err != nil {
		return refuse("destination must be a valid IP address")
	}
	owner, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil {
		return refuse("peer owner must be an unsigned integer")
	}
	if owner == 0 {
		return refuse("peer owner must be nonzero")
	}
	session, err := strconv.ParseUint(args[2], 10, 64)
	if err != nil {
		return refuse("session ID must be an unsigned integer")
	}
	return reconcileExportLocalRequest{
		peer:    peer,
		owner:   owner,
		session: session,
	}, nil
}

func reconcileExportLocalResult(replayed, refused, skippedUnrecorded int) map[string]any {
	return map[string]any{
		reconcileKeyReplayed:          replayed,
		reconcileKeyRefused:           refused,
		reconcileKeySkippedUnrecorded: skippedUnrecorded,
	}
}

// reconcileExportLocal snapshots matching non-selected, non-config-static
// LocalOrigin ribOut entries for req and replays each recorded entry through
// update-route carrying its pre-policy export input, SentOwnerMessageMeta,
// replay marker, and ReconcileMeta. Entries with unrecorded export inputs fail
// closed under doctor-bgp-selected-output without falling back to sent bytes.
func (r *RIBManager) reconcileExportLocal(req reconcileExportLocalRequest) map[string]any {
	// Snapshot selectedDispatch ownership outside peerMu so d.mu and peerMu
	// never nest (rib_selected_dispatch.go lock-ordering contract).
	selectedKeys := r.selectedDispatch.selectedKeysForDestination(req.peer, req.owner, req.session)

	r.peerMu.RLock()
	if !r.reconcileLocalSessionLiveLocked(req.peer, req.owner, req.session) {
		r.peerMu.RUnlock()
		return reconcileExportLocalResult(0, 0, 0)
	}
	groups, skippedUnrecorded := r.collectReconcileExportLocalLocked(req.owner, req.session, selectedKeys)
	r.peerMu.RUnlock()

	if len(groups) == 0 {
		return reconcileExportLocalResult(0, 0, skippedUnrecorded)
	}

	target := replayDestination(req)
	replayed, refused := r.resendReconcileLocalGroups(target, groups)
	return reconcileExportLocalResult(replayed, refused, skippedUnrecorded)
}

// selectedKeysForDestination returns every advertiseKey currently owned by
// selectedDispatch for the destination (peer, owner, session). When session is
// nonzero, it checks that exact admitted destination session; when session is
// zero, it checks any admitted destination matching peer and owner.
//
// Safe for concurrent use; acquires only d.mu and never peerMu.
func (d *selectedDispatch) selectedKeysForDestination(peer netip.Addr, owner, session uint64) map[advertiseKey]struct{} {
	// refuse-by-default: guards reconcileExportLocal -- passive RIBs without selectedDispatch own no selected keys
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	var matching []*selectedDestination
	if session > 0 {
		dest := d.destinations[selectedDestinationID{peer: peer, session: session}]
		if dest != nil {
			if dest.owner == owner {
				matching = append(matching, dest)
			}
		}
	} else {
		for _, dest := range d.destinations {
			if dest.peer != peer {
				continue
			}
			if dest.owner != owner {
				continue
			}
			matching = append(matching, dest)
		}
	}
	// refuse-by-default: guards reconcileExportLocal -- non-selected destinations own no selected keys
	if len(matching) == 0 {
		return nil
	}

	scope := originScope{peer: peer, owner: owner}
	owned := make(map[advertiseKey]struct{})
	for key := range d.current {
		owned[key] = struct{}{}
	}
	for key := range d.scoped[scope] {
		owned[key] = struct{}{}
	}
	for key, origins := range d.origins {
		for _, members := range origins {
			if members[scope] != nil {
				owned[key] = struct{}{}
				break
			}
		}
	}
	for _, dest := range matching {
		for key := range dest.acknowledged {
			owned[key] = struct{}{}
		}
		for key := range dest.pending {
			owned[key] = struct{}{}
		}
		for i := range dest.inFlight {
			owned[dest.inFlight[i].key] = struct{}{}
		}
	}
	return owned
}

// ribOutAdvertiseKey maps one stored ribOut key to the advertiseKey identity
// used by selectedDispatch so reconcile-export-local skips keys already owned
// by ordinary selected output.
func ribOutAdvertiseKey(fam family.Family, key ribOutKey, entry ribOutEntry) (advertiseKey, bool) {
	if key.Prefix.IsValid() {
		return advertiseKey{family: fam, prefix: key.Prefix}, true
	}
	if entry.NativeNLRI != "" {
		raw := []byte(entry.NativeNLRI)
		if entry.AddPath {
			if len(raw) < 4 {
				return advertiseKey{}, false
			}
			raw = raw[4:]
		}
		advKey, err := selectedDispatchKey(fam.String(), raw)
		if err != nil {
			return advertiseKey{}, false
		}
		return advKey, true
	}
	if key.Native != "" {
		return advertiseKey{family: fam, native: key.Native}, true
	}
	return advertiseKey{}, false
}

// ribOutKeyLabel formats key for diagnostic logs and replay prefix lists.
func ribOutKeyLabel(key ribOutKey, entry ribOutEntry) string {
	if key.Prefix.IsValid() {
		return key.Prefix.String()
	}
	if entry.NativeNLRI != "" {
		return hex.EncodeToString([]byte(entry.NativeNLRI))
	}
	return hex.EncodeToString([]byte(key.Native))
}

// collectReconcileExportLocalLocked collects non-selected, non-config-static
// LocalOrigin ribOut entries for destinationOwner (matching sessionID when
// nonzero) and stamps their pre-policy export inputs. Entries without a
// readable pre-policy export input fail closed via stampReplayInput (logged
// under doctor-bgp-selected-output) and are counted in skippedUnrecorded.
//
// Caller MUST hold r.peerMu.
func (r *RIBManager) collectReconcileExportLocalLocked(destinationOwner, sessionID uint64, selectedKeys map[advertiseKey]struct{}) ([]replayGroup, int) {
	// refuse-by-default: guards reconcileExportLocal -- a peer with zero advertised routes has no ribOut bucket yet
	if !r.ribOut.HasPeer(destinationOwner) {
		return nil, 0
	}

	type pendingGroup struct {
		key        groupKey
		firstKey   ribOutKey
		firstEntry ribOutEntry
		prefixes   []string
		minMsgID   uint64
	}

	groups := make(map[groupKey]*pendingGroup)
	skippedUnrecorded := 0

	r.ribOut.RangePeer(destinationOwner, func(fam family.Family, key ribOutKey, entry ribOutEntry) bool {
		if !entry.LocalOrigin {
			return true
		}
		if entry.ConfigStatic {
			return true
		}
		if sessionID > 0 {
			if entry.DestinationSession != sessionID {
				return true
			}
		}
		if len(selectedKeys) > 0 {
			if advKey, ok := ribOutAdvertiseKey(fam, key, entry); ok {
				if _, owned := selectedKeys[advKey]; owned {
					return true
				}
			}
		}
		if entry.InputKind == ribOutInputUnrecorded {
			// Fail closed: never read or replay post-policy AttrHandle bytes
			// when no pre-policy export input was recorded.
			unrecorded := Route{
				Family: fam,
				Prefix: ribOutKeyLabel(key, entry),
				MsgID:  entry.MsgID,
			}
			entry.stampReplayInput(&unrecorded)
			skippedUnrecorded++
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
		pg.prefixes = append(pg.prefixes, ribOutKeyLabel(key, entry))
		if entry.MsgID < pg.minMsgID {
			pg.minMsgID = entry.MsgID
		}
		return true
	})

	if len(groups) == 0 {
		return nil, skippedUnrecorded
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
		if !pg.firstEntry.stampReplayInput(&routeCopy) {
			skippedUnrecorded += len(pg.prefixes)
			continue
		}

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

	return result, skippedUnrecorded
}

// resendReconcileLocalGroups replays collected local export-reconcile groups
// through the cursor update-route path with pre-policy input metadata,
// SentOwnerMessageMeta, replay=true, and ReconcileMeta=true.
//
// A route the engine held back is not offered again: the election that owes it, or
// the newer write that overtook it, applies the export policy itself. A group with
// such a route counts in neither replayed nor refused.
func (r *RIBManager) resendReconcileLocalGroups(target replayDestination, groups []replayGroup) (replayed, refused int) {
	if len(groups) == 0 {
		return 0, 0
	}
	peerAddr := target.peer.String()

	r.updateRoute(peerAddr)
	sortGroupsForMinimalDeltas(groups)

	var prev *Route
	for i := range groups {
		g := &groups[i]
		meta := replayRequestMeta(g.Route, g.MinMsgID, g.StaleLevel)
		meta[bgptypes.ReconcileMeta] = true
		heldBack, err := offerGroupCommands(formatCursorCommands(g, prev), func(command string) error {
			return r.sendReconcileLocal(context.Background(), target, rpc.UpdateRouteInput{
				Command: command, Meta: meta, SourcePolicyEpoch: g.SourcePolicyEpoch,
			})
		})
		if err != nil {
			r.updateRoute(peerAddr)
			if isReplaySessionEnded(err) {
				for j := i; j < len(groups); j++ {
					refused += len(groups[j].Prefixes)
				}
				return replayed, refused
			}
			refused += len(g.Prefixes)
			prev = nil
			continue
		}
		if !heldBack {
			replayed += len(g.Prefixes)
		}
		if g.Route.RawAttrs == "" {
			prev = g.Route
		}
	}

	r.updateRoute(peerAddr)
	return replayed, refused
}

// sendReconcileLocal dispatches one export-reconcile update-route request bound
// to target. Unlike sendReplay (which excludes ordinary selected destinations),
// this permits ordinary destinations because collectReconcileExportLocalLocked
// already excluded every key owned by selectedDispatch.
//
// Caller MUST NOT hold r.peerMu.
func (r *RIBManager) sendReconcileLocal(ctx context.Context, target replayDestination, input rpc.UpdateRouteInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !r.currentReconcileLocalSession(target.peer, target.owner, target.session) {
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

// currentReconcileLocalSession reports whether target still names a live up
// destination of owner at peer. Caller MUST NOT hold r.peerMu.
func (r *RIBManager) currentReconcileLocalSession(peer netip.Addr, owner, session uint64) bool {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	return r.reconcileLocalSessionLiveLocked(peer, owner, session)
}

// reconcileLocalSessionLiveLocked checks peer up state, address identity, and
// live session match. Caller MUST hold r.peerMu.
func (r *RIBManager) reconcileLocalSessionLiveLocked(peer netip.Addr, owner, session uint64) bool {
	if owner == 0 {
		return false
	}
	if !r.peerUp[owner] {
		return false
	}
	meta := r.peerMeta[owner]
	if meta == nil {
		return session == 0
	}
	if meta.Address.IsValid() {
		if meta.Address != peer {
			return false
		}
	}
	if session == 0 {
		return meta.refreshSession == 0
	}
	if meta.refreshSession != 0 {
		if meta.refreshSession != session {
			return false
		}
		return meta.refreshOwner == owner
	}
	if meta.Session != 0 {
		return meta.Session == session
	}
	return true
}
