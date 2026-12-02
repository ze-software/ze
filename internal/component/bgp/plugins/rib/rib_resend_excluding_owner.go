// Design: docs/architecture/plugin/rib-storage-design.md -- exact destination exclusion.
// Related: rib_selected_refresh.go -- the existing ordinary destination worker.
// Related: rib_replay.go -- immutable SENT group encoding for auxiliary replay.
package rib

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const ownerExcludedResendCommand = "clear bgp rib out-excluding-owner"

// ownerExcludedResend is a parsed, nonzero destination exclusion. Its zero is
// invalid. A zero family is the explicit optional all-family scope; it is not
// permission to choose a destination or bypass the captured UP receipt.
type ownerExcludedResend struct {
	owner  uint64
	family family.Family
}

func ownerExcludedResendRefusal(cause error) error {
	return opererr.Wrap(cause, "The owner-excluded route replay could not complete",
		"Replay must preserve each destination's original owner and live UP receipt",
		"ze show bgp rib status")
}

func parseOwnerExcludedResend(args []string) (*ownerExcludedResend, error) {
	refuse := func() (*ownerExcludedResend, error) {
		return nil, opererr.New("The owner-excluded route replay has an invalid scope",
			"Supply one nonzero original owner and an optional registered address family",
			"ze clear bgp rib out-excluding-owner owner <nonzero-owner> [family <afi/safi>]")
	}
	if len(args) != 2 {
		if len(args) != 4 {
			return refuse()
		}
	}
	if args[0] != "owner" {
		return refuse()
	}
	owner, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil {
		return refuse()
	}
	if owner == 0 {
		return refuse()
	}
	request := &ownerExcludedResend{owner: owner}
	if len(args) == 4 {
		if args[2] != "family" {
			return refuse()
		}
		fam, known := family.LookupFamily(args[3])
		if !known {
			return refuse()
		}
		request.family = fam
	}
	return request, nil
}

func (r *RIBManager) ownerExcludedResendCommand(_ string, args []string) (string, any, error) {
	request, err := parseOwnerExcludedResend(args)
	if err != nil {
		return statusError, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rpc.CancellableRequestTimeout)
	defer cancel()
	result, err := request.resend(ctx, r)
	if err != nil {
		return statusError, result, ownerExcludedResendRefusal(err)
	}
	return statusDone, result, nil
}

// excludedSentReplay is one auxiliary destination's captured control
// observation and its SENT groups. It narrows output only. The final engine
// writer still grants or refuses each captured owner/session pair. Snapshot
// collection MUST hold peerMu and MUST finish before any RPC, selected lock or
// worker join begins.
type excludedSentReplay struct {
	destination   replayDestination
	excludedOwner string
	groups        []replayGroup
	pending       []*pendingDesiredEntry
}
type excludedSelectedReplay struct {
	destination *selectedDestination
	families    []family.Family
}

func releaseExcludedPending(sent []excludedSentReplay) {
	for i := range sent {
		for _, p := range sent[i].pending {
			p.release()
		}
		sent[i].pending = nil
	}
}

func (request *ownerExcludedResend) capture(r *RIBManager) ([]replayDestination, []excludedSentReplay, error) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	var selected []replayDestination
	var sent []excludedSentReplay
	var excludedBuf textbuf.Buffer
	excludedStr := excludedBuf.Uint(request.owner).String()
	// This operation-local cut is bounded by the existing live peer population.
	for owner, up := range r.peerUp {
		if !up {
			continue
		}
		if owner == 0 {
			releaseExcludedPending(sent)
			return nil, nil, errors.New("a live destination has no original owner")
		}
		if owner == request.owner {
			continue
		}
		meta := r.peerMeta[owner]
		if meta == nil {
			releaseExcludedPending(sent)
			return nil, nil, errors.New("a live destination has no captured control metadata")
		}
		var groups []replayGroup
		var pending []*pendingDesiredEntry
		if !meta.refreshOrdinary {
			if request.family == (family.Family{}) {
				groups = r.collectGroupedRibOutRoutes(owner)
			} else {
				groups = r.collectGroupedRibOutRoutesForFamily(owner, request.family)
			}
			if meta.refreshSession != 0 {
				allPending := r.collectPendingDesiredLocked(owner, meta.refreshSession, request.family, false)
				for _, p := range allPending {
					if p.sourceOwner == request.owner {
						p.release()
						continue
					}
					pending = append(pending, p)
				}
			}
			// A live receive-only peer without any retained SENT state or
			// eligible pending desired entry is not an output recipient.
			if len(groups) == 0 && len(pending) == 0 {
				continue
			}
		}
		if !meta.Address.IsValid() {
			for _, p := range pending {
				p.release()
			}
			releaseExcludedPending(sent)
			return nil, nil, errors.New("a live destination has no observed address")
		}
		if meta.refreshOwner != owner {
			for _, p := range pending {
				p.release()
			}
			releaseExcludedPending(sent)
			return nil, nil, errors.New("a live destination has no matching original owner")
		}
		if meta.refreshSession == 0 {
			for _, p := range pending {
				p.release()
			}
			releaseExcludedPending(sent)
			return nil, nil, errors.New("a live destination has no captured UP receipt")
		}
		destination := replayDestination{peer: meta.Address, owner: owner, session: meta.refreshSession}
		if meta.refreshOrdinary {
			selected = append(selected, destination)
			continue
		}
		for i := range groups {
			if groups[i].Route.RawAttrs == "" {
				for _, p := range pending {
					p.release()
				}
				releaseExcludedPending(sent)
				return nil, nil, errors.New("a retained sent route has no immutable attribute snapshot")
			}
		}
		if len(groups) != 0 || len(pending) != 0 {
			sent = append(sent, excludedSentReplay{
				destination:   destination,
				excludedOwner: excludedStr,
				groups:        groups,
				pending:       pending,
			})
		}
	}
	slices.SortFunc(selected, func(a, b replayDestination) int {
		if a.owner < b.owner {
			return -1
		}
		if a.owner > b.owner {
			return 1
		}
		return 0
	})
	slices.SortFunc(sent, func(a, b excludedSentReplay) int {
		if a.destination.owner < b.destination.owner {
			return -1
		}
		if a.destination.owner > b.destination.owner {
			return 1
		}
		return 0
	})
	return selected, sent, nil
}

func (request *ownerExcludedResend) selected(r *RIBManager, target replayDestination) (excludedSelectedReplay, error) {
	if r.selectedDispatch == nil {
		return excludedSelectedReplay{}, errors.New("an ordinary destination has no deciding refresh worker")
	}
	families := make(map[family.Family]struct{})
	if request.family == (family.Family{}) {
		// The configured writer also serves families with no selected route.
		// Finish reading SENT state before taking the dispatcher lock.
		r.peerMu.RLock()
		for fam, routes := range r.ribOut[target.owner] {
			for _, route := range routes {
				if route.configuredForSession(target.session) {
					families[fam] = struct{}{}
					break
				}
			}
		}
		for _, fam := range r.configuredPendingFamiliesLocked(target.owner, target.session) {
			families[fam] = struct{}{}
		}
		r.peerMu.RUnlock()
	} else {
		families[request.family] = struct{}{}
	}
	d := r.selectedDispatch
	d.mu.Lock()
	defer d.mu.Unlock()
	destination := d.destinations[selectedDestinationID{peer: target.peer, session: target.session}]
	if destination == nil {
		return excludedSelectedReplay{}, errors.New("the captured ordinary destination has ended")
	}
	if destination.owner != target.owner {
		return excludedSelectedReplay{}, errors.New("the captured ordinary destination has another owner")
	}
	if request.family == (family.Family{}) {
		for key := range d.current {
			families[key.family] = struct{}{}
		}
		for key := range d.scoped[originScope{peer: target.peer, owner: target.owner}] {
			families[key.family] = struct{}{}
		}
		for key := range destination.acknowledged {
			families[key.family] = struct{}{}
		}
	}
	result := excludedSelectedReplay{destination: destination}
	for fam := range families {
		result.families = append(result.families, fam)
	}
	slices.SortFunc(result.families, resendFamilyOrder)
	return result, nil
}

func resendFamilyOrder(a, b family.Family) int {
	if a.AFI != b.AFI {
		return cmp.Compare(a.AFI, b.AFI)
	}
	return cmp.Compare(a.SAFI, b.SAFI)
}

func (request *ownerExcludedResend) resend(ctx context.Context, r *RIBManager) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	targets, sent, err := request.capture(r)
	if err != nil {
		return nil, err
	}
	defer releaseExcludedPending(sent)
	selected := make([]excludedSelectedReplay, 0, len(targets))
	for _, target := range targets {
		snapshot, err := request.selected(r, target)
		if err != nil {
			return nil, err
		}
		selected = append(selected, snapshot)
	}
	refreshed, refused := 0, 0
	var failures []error
	// Admit all ordinary workers before joining one, so a held recipient does not
	// prevent unrelated destination workers from making useful progress.
	queueFailures := make([]error, len(selected))
	for i, snapshot := range selected {
		for _, fam := range snapshot.families {
			if err := ctx.Err(); err != nil {
				queueFailures[i] = errors.Join(queueFailures[i], err)
				break
			}
			destination := snapshot.destination
			if err := r.selectedDispatch.requestRefresh(destination.peer, destination.owner, destination.session, fam); err != nil {
				queueFailures[i] = errors.Join(queueFailures[i], err)
			}
		}
	}
	for _, snapshot := range sent {
		if err := r.resendExcludedSent(ctx, snapshot); err != nil {
			refused++
			failures = append(failures, err)
		} else {
			refreshed++
		}
	}
	for i, snapshot := range selected {
		err := errors.Join(queueFailures[i], r.selectedDispatch.barrierDestinations(ctx, []*selectedDestination{snapshot.destination}))
		if err != nil {
			refused++
			failures = append(failures, err)
		} else {
			refreshed++
		}
	}
	return map[string]any{"refreshed-destinations": refreshed, "refused-destinations": refused}, errors.Join(failures...)
}

// resendExcludedSent MUST use only the captured destination. Every route and
// marker MUST preserve that same tuple through the bounded SDK request. No
// readiness report belongs to a same-session operational resend.
func (r *RIBManager) resendExcludedSent(ctx context.Context, snapshot excludedSentReplay) error {
	byFamily := make(map[family.Family][]replayGroup)
	pendingByFamily := make(map[family.Family][]*pendingDesiredEntry)
	seenFamily := make(map[family.Family]struct{})
	var families []family.Family
	addFamily := func(fam family.Family) {
		if _, seen := seenFamily[fam]; !seen {
			seenFamily[fam] = struct{}{}
			families = append(families, fam)
		}
	}
	for _, group := range snapshot.groups {
		addFamily(group.Family)
		byFamily[group.Family] = append(byFamily[group.Family], group)
	}
	for _, pending := range snapshot.pending {
		addFamily(pending.family)
		pendingByFamily[pending.family] = append(pendingByFamily[pending.family], pending)
	}
	slices.SortFunc(families, resendFamilyOrder)
	send := func(input rpc.UpdateRouteInput) error {
		return r.sendReplay(ctx, snapshot.destination, input)
	}
	sendTx := r.defaultReplaySend()
	useTx := r.supportsReplayTransactions() && sendTx != nil
	for _, fam := range families {
		if err := send(rpc.UpdateRouteInput{PeerMarker: peerMarkerBoRR, MarkerFamily: fam.String()}); err != nil {
			if errors.Is(err, rpc.ErrTargetSessionRetired) {
				r.settleReplaySessionRetired(snapshot.destination.owner, snapshot.destination.session, err)
			}
			return err
		}
		for i := range byFamily[fam] {
			group := &byFamily[fam][i]
			if useTx {
				if err := r.resendExcludedGroupTransactional(ctx, snapshot.destination, snapshot.excludedOwner, group, sendTx); err != nil {
					return err
				}
				continue
			}
			// The sent hex stays the command; the original export input rides
			// in the same bound request, and the engine picks the view.
			meta := replayRequestMeta(group.Route, group.MinMsgID, group.StaleLevel)
			// Immutable SENT attributes use self-contained hex groups. They never
			// inherit the process/address delta cursor of another alias or operation.
			for _, command := range formatCursorCommands(group, nil) {
				if err := send(rpc.UpdateRouteInput{Command: command, Meta: meta, SourcePolicyEpoch: group.SourcePolicyEpoch}); err != nil {
					if errors.Is(err, rpc.ErrTargetSessionRetired) {
						r.settleReplaySessionRetired(snapshot.destination.owner, snapshot.destination.session, err)
					}
					return err
				}
			}
		}
		for _, pending := range pendingByFamily[fam] {
			r.peerMu.RLock()
			staleLevel := r.pendingStaleLevelLocked(pending)
			r.peerMu.RUnlock()
			route := pending.toRoute(staleLevel)
			if route == nil {
				return errors.New("auxiliary pending desired route has no readable export input")
			}
			err := r.executeReplayTransition(ctx, &replayTransitionRequest{
				target:        snapshot.destination,
				family:        fam,
				key:           pending.key,
				addPath:       pending.addPath,
				configuredKey: pending.configStatic && pending.localOrigin,
				excludedOwner: snapshot.excludedOwner,
				staleLevel:    staleLevel,
				route:         route,
				pending:       pending,
			}, sendTx)
			if err != nil {
				return err
			}
		}
		if err := send(rpc.UpdateRouteInput{PeerMarker: peerMarkerEoRR, MarkerFamily: fam.String()}); err != nil {
			if errors.Is(err, rpc.ErrTargetSessionRetired) {
				r.settleReplaySessionRetired(snapshot.destination.owner, snapshot.destination.session, err)
			}
			return err
		}
	}
	return nil
}

// resendExcludedGroupTransactional splits a held auxiliary group into bounded
// single-NLRI transactional replay transitions on the captured destination.
func (r *RIBManager) resendExcludedGroupTransactional(ctx context.Context, target replayDestination, excludedOwner string, group *replayGroup, send replaySendFunc) error {
	for _, prefix := range group.Prefixes {
		routeCopy := *group.Route
		routeCopy.Prefix = prefix
		if group.Route.RawNLRI != "" {
			routeCopy.RawNLRI = prefix
		}
		key, ok := ribOutKeyForFamilyRoute(&routeCopy)
		if !ok {
			return errors.New("auxiliary replay route has an invalid native key")
		}
		r.peerMu.RLock()
		entry, exists := r.ribOut[target.owner][group.Family][key]
		if !exists {
			r.peerMu.RUnlock()
			continue
		}
		heldCopy := entry
		heldCopy.addRefs()
		r.peerMu.RUnlock()

		err := r.executeReplayTransition(ctx, &replayTransitionRequest{
			target:        target,
			family:        group.Family,
			key:           key,
			addPath:       heldCopy.AddPath,
			configuredKey: heldCopy.ConfigStatic && heldCopy.LocalOrigin,
			excludedOwner: excludedOwner,
			staleLevel:    group.StaleLevel,
			route:         &routeCopy,
			held:          &heldCopy,
		}, send)
		heldCopy.release()
		if err != nil {
			return err
		}
	}
	return nil
}
