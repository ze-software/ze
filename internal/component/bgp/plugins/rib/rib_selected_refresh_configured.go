// Design: docs/architecture/plugin/rib-storage-design.md -- selected refresh settlement.
// Related: ribout_entry.go -- original configured SENT routes.
package rib

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type selectedConfiguredReplay func(context.Context, rpc.SelectRefreshInput, *selectedConfiguredRefresh) error

type configuredRefreshItem struct {
	key     ribOutKey
	addPath bool
}

// selectedConfiguredRefresh owns only one captured set of configured keys.
// Success consumes each key once. A retry reads the current SENT or pending
// desired entry again. Only the destination worker reads or changes this state.
type selectedConfiguredRefresh struct {
	pending   []configuredRefreshItem
	unsettled error
}

// configuredForSession reports whether entry belongs to the Configured phase
// of a selected refresh for session: every config-static or direct
// (non-selected) local-origin SENT row of the captured session (RFC 7313 §4).
// The final writer supplies LocalOrigin, ConfigStatic, and Selected from the
// actual Adj-RIB-Out write.
func (entry ribOutEntry) configuredForSession(session uint64) bool {
	return (entry.ConfigStatic || !entry.Selected) && entry.LocalOrigin && entry.DestinationSession == session
}

// bindSelectedRefresh binds what a selected refresh of d needs: the markers that
// send writes, the configured routes this RIB recorded, and whether all of those that
// left before the End-of-RIB, and before a BoRR, are recorded. It MUST precede
// destination admission.
func (r *RIBManager) bindSelectedRefresh(d *selectedDispatch, send selectedRefreshSender) error {
	d.sentUpdateApplied = func(owner, session, id uint64) bool {
		r.peerMu.RLock()
		defer r.peerMu.RUnlock()
		return r.sentUpdateAppliedLocked(replayDestSession{owner: owner, session: session}, id)
	}
	d.oweRefresh = r.oweSelectedRefresh
	d.endOfRIBApplied = func(owner, session uint64, fam family.Family) bool {
		return r.endOfRIBApplied(replayDestination{owner: owner, session: session}, fam)
	}
	return d.setRefreshWriters(send, r.replayConfiguredRefresh)
}

func (r *RIBManager) replayConfiguredRefresh(ctx context.Context, input rpc.SelectRefreshInput, state *selectedConfiguredRefresh) error {
	return r.replayConfiguredSent(ctx, input, state, r.sendUpdateRouteRequestResult)
}

// replayConfiguredSent runs after selected route receipts and before EoRR.
// Configured routes are initially sent by the session itself, so the selected
// table cannot replay them. Their original SENT receipts (or authenticated W
// denial proofs when policy-withdrawn) authorize only the same recipient,
// session and family. RFC 2918 Section 4.
func (r *RIBManager) replayConfiguredSent(ctx context.Context, input rpc.SelectRefreshInput, state *selectedConfiguredRefresh,
	send func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error),
) error {
	if state.unsettled != nil {
		return state.unsettled
	}
	peer, err := parsePeerAddr(input.Destination)
	if err != nil {
		return err
	}
	fam, known := family.LookupFamily(input.Family)
	if !known {
		return errors.New("configured refresh has an unknown address family")
	}
	target := replayDestination{peer: peer, owner: input.PeerOwner, session: input.DestinationSession}
	if state.pending == nil {
		r.peerMu.RLock()
		rows, live := r.configuredRefreshFamilyLocked(peer, input, fam)
		if live {
			state.pending = make([]configuredRefreshItem, 0)
			seen := make(map[configuredRefreshItem]struct{})
			rows.Range(func(key ribOutKey, entry ribOutEntry) bool {
				if entry.configuredForSession(input.DestinationSession) {
					item := configuredRefreshItem{key: key, addPath: entry.AddPath}
					seen[item] = struct{}{}
					state.pending = append(state.pending, item)
				}
				return true
			})
			pendingRows := r.collectConfiguredPendingLocked(input.PeerOwner, input.DestinationSession, fam)
			for _, p := range pendingRows {
				item := configuredRefreshItem{key: p.key, addPath: p.addPath}
				if _, dup := seen[item]; !dup {
					seen[item] = struct{}{}
					state.pending = append(state.pending, item)
				}
				p.release()
			}
		}
		r.peerMu.RUnlock()
		if !live {
			return errors.New("configured refresh's captured destination has ended")
		}
	}
	for len(state.pending) != 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := state.pending[0]
		r.peerMu.RLock()
		rows, live := r.configuredRefreshFamilyLocked(peer, input, fam)
		entry, hasHeld := rows.Get(item.key)
		if hasHeld && !entry.configuredForSession(input.DestinationSession) {
			hasHeld = false
		}
		var route *Route
		var heldCopy *ribOutEntry
		var pendingCopy *pendingDesiredEntry
		inputReadable := true
		if hasHeld {
			route = reconstructRoute(entry, fam, item.key)
			inputReadable = entry.stampReplayInput(route)
			if inputReadable && r.supportsReplayTransactions() {
				cp := entry
				cp.addRefs()
				heldCopy = &cp
			}
		} else {
			pk := replayPendingKey{
				dest:   replayDestSession{owner: input.PeerOwner, session: input.DestinationSession},
				family: fam,
				entry:  replayPendingEntryKey(item),
			}
			if p, found := r.lookupPendingDesiredLocked(pk); found && p.configuredRefreshEligible() {
				pendingCopy = p.clone()
			}
		}
		r.peerMu.RUnlock()

		releaseCopies := func() {
			if heldCopy != nil {
				heldCopy.release()
			}
			if pendingCopy != nil {
				pendingCopy.release()
			}
		}

		if !live {
			releaseCopies()
			return errors.New("configured refresh's captured destination has ended")
		}
		// An unrecorded or unreadable export input keeps the refresh open, as a
		// route with no complete SENT receipt does: its sent view is not what
		// export policy is owed.
		if !inputReadable {
			releaseCopies()
			return fmt.Errorf("configured refresh route %s has no readable export input", route.Prefix)
		}
		var stepErr error
		switch {
		case heldCopy != nil:
			stepErr = r.executeReplayTransition(ctx, &replayTransitionRequest{
				target:        target,
				family:        fam,
				key:           item.key,
				addPath:       heldCopy.AddPath,
				configuredKey: heldCopy.ConfigStatic && heldCopy.LocalOrigin,
				route:         route,
				held:          heldCopy,
			}, send)
		case route != nil:
			stepErr = sendConfiguredRefreshRoute(ctx, input, route, send)
			if _, retired := errors.AsType[*sessionRetiredRefusal](stepErr); retired {
				r.settleReplaySessionRetired(input.PeerOwner, input.DestinationSession, stepErr)
			}
		case pendingCopy != nil:
			pendingRoute := pendingCopy.toRoute(0)
			if pendingRoute == nil {
				releaseCopies()
				return errors.New("configured pending desired route has no readable export input")
			}
			stepErr = r.executeReplayTransition(ctx, &replayTransitionRequest{
				target:        target,
				family:        fam,
				key:           item.key,
				addPath:       pendingCopy.addPath,
				configuredKey: pendingCopy.configStatic && pendingCopy.localOrigin,
				route:         pendingRoute,
				pending:       pendingCopy,
			}, send)
		}
		releaseCopies()
		if stepErr != nil {
			if _, unsettled := errors.AsType[*rpc.CancellationUnsettledError](stepErr); unsettled {
				// The original writer may still complete. Keep this cut
				// unresolved until the original destination ends.
				state.unsettled = stepErr
			}
			return stepErr
		}
		state.pending = state.pending[1:]
	}
	return ctx.Err()
}

// configuredRefreshFamilyLocked borrows the exact active destination's SENT
// family while peerMu is held. The worker releases peerMu before the SDK call.
func (r *RIBManager) configuredRefreshFamilyLocked(peer netip.Addr, input rpc.SelectRefreshInput, fam family.Family) (ribOutFamilyView, bool) {
	meta := r.peerMeta[input.PeerOwner]
	if input.PeerOwner == 0 || input.DestinationSession == 0 || !r.peerUp[input.PeerOwner] || meta == nil {
		return ribOutFamilyView{}, false
	}
	if meta.Address != peer || !meta.refreshOrdinary || meta.refreshOwner != input.PeerOwner || meta.refreshSession != input.DestinationSession {
		return ribOutFamilyView{}, false
	}
	return r.ribOut.FamilyView(input.PeerOwner, fam), true
}

func sendConfiguredRefreshRoute(ctx context.Context, input rpc.SelectRefreshInput, route *Route,
	send func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error),
) error {
	if route.MsgID == 0 || route.RawAttrs == "" {
		return fmt.Errorf("configured refresh route %s has no complete SENT receipt", route.Prefix)
	}
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	deadline, _ := work.Deadline()
	// A configured route has no received-policy epoch. Leaving it zero also
	// makes the final SENT owner check reject any matching learned route,
	// regardless of the observations the plugin received.
	output, err := send(work, rpc.UpdateRouteInput{
		NetworkInstance: input.NetworkInstance, PeerSelector: input.Destination, DestinationOwner: input.PeerOwner, DestinationSession: input.DestinationSession,
		DeadlineMS: deadline.UnixMilli(), Command: formatRouteCommand(route),
		// A configured route carries no LLGR stale level on this rail.
		Meta: replayRequestMeta(route, route.MsgID, 0),
	})
	// The bound tuple above is the captured destination's own: a selector from
	// anywhere else could draw a retired-session refusal for a live Session.
	if refusal := classifyRetiredSession(input.DestinationSession, output, err); refusal != nil {
		return fmt.Errorf("replaying configured refresh route %s: %w", route.Prefix, refusal)
	}
	if err != nil {
		return fmt.Errorf("replaying configured refresh route %s: %w", route.Prefix, err)
	}
	if err := work.Err(); err != nil {
		return err
	}
	// Bound maintenance answers only after the final writer. An accepted
	// stale receipt or policy exclusion may correctly leave the wire alone.
	// Missing or refused completion must keep the refresh open.
	if output == nil || output.Announced != 1 || output.Withdrawn != 0 || output.Failure != "" || len(output.Warnings) != 0 {
		return fmt.Errorf("configured refresh route %s did not receive a clean bound replay result", route.Prefix)
	}
	return nil
}
