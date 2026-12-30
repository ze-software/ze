// Design: docs/architecture/plugin/rib-storage-design.md -- current retained RS membership.
// Related: target_snapshot.go -- recheck at the actual bound relay capture.
package rs

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/sourcepolicy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func wireNoLLGR(attrs *attribute.AttributesWire) bool {
	if attrs == nil {
		return false
	}
	raw, err := attrs.GetRaw(attribute.AttrCommunity)
	if err != nil {
		return false
	}
	for off := 0; off+4 <= len(raw); off += 4 {
		if attribute.Community(binary.BigEndian.Uint32(raw[off:])) == attribute.CommunityNoLLGR {
			return true
		}
	}
	return false
}

// textNoLLGR examines only an actual COMMUNITY attribute value, never metadata,
// another attribute's value, or an NLRI token.
func textNoLLGR(text string) bool {
	scanner := textparse.NewScanner(strings.TrimRight(text, "\n"))
	for range 8 {
		if _, ok := scanner.Next(); !ok {
			return false
		}
	}
	for !scanner.Done() {
		raw, ok := scanner.Next()
		if !ok {
			break
		}
		switch textparse.ResolveAlias(raw) {
		case textparse.KWCommunity:
			for !scanner.Done() {
				next, ok := scanner.Peek()
				if !ok {
					break
				}
				if textparse.IsTopLevelKeyword(next) {
					break
				}
				values, _ := scanner.Next()
				trimmed := strings.Trim(values, "[]")
				for value := range strings.SplitSeq(trimmed, ",") {
					switch value {
					case "no-llgr", "65535:7", "4294901767", "0xffff0007":
						return true
					}
				}
			}
		case textparse.KWNLRI:
			for !scanner.Done() {
				next, ok := scanner.Peek()
				if !ok {
					break
				}
				if textparse.IsTopLevelKeyword(next) {
					break
				}
				scanner.Next()
			}
		case textparse.KWSourcePolicyEpoch, textparse.KWSourceReceipt, textparse.KWPeerOwner, textparse.KWConnectionID,
			textparse.KWNextHop, textparse.KWOrigin, textparse.KWMED, textparse.KWLocalPreference,
			textparse.KWAggregator, textparse.KWOriginatorID, textparse.KWAIGP,
			textparse.KWASPath, textparse.KWLargeCommunity, textparse.KWExtendedCommunity, textparse.KWClusterList:
			scanner.Next()
		case textparse.KWAtomicAggregate:
			// Flag with no value token.
		}
	}
	return false
}

func textInventoryEntry(fam family.Family, text string, pathID uint32, addPath, withdraw bool, entry withdrawalEntry) (withdrawalKey, withdrawalEntry, error) {
	if payload, raw := strings.CutPrefix(text, "raw "); raw {
		route := rpc.StoredRoute{Family: fam.String(), SourceOwner: entry.owner, NLRIHex: payload, PathID: pathID, NLRIFraming: rpc.NLRIFramingPrefixOnly, Withdraw: withdraw}
		native, err := storedKey(route, false)
		if err != nil {
			return withdrawalKey{}, entry, err
		}
		native.addPath = addPath
		wire, err := hex.DecodeString(payload)
		if err != nil {
			return withdrawalKey{}, entry, err
		}
		if addPath {
			framed := make([]byte, 4+len(wire))
			binary.BigEndian.PutUint32(framed, pathID)
			copy(framed[4:], wire)
			wire = framed
		}
		entry.wire = hex.EncodeToString(wire)
		entry.addPath = addPath
		return native, entry, nil
	}
	text = strings.TrimPrefix(text, "prefix ")
	prefix, err := netip.ParsePrefix(text)
	if err != nil {
		return withdrawalKey{}, entry, err
	}
	return withdrawalKey{owner: entry.owner, fam: fam, prefix: prefix.Masked(), pathID: pathID, addPath: addPath}, entry, nil
}

// storedKey uses registered native key and framing functions. source-wire is
// admitted only with this original actor's recorded ADD-PATH framing; absence
// never guesses from the current address or treats identifier zero as absent.
func storedKey(route rpc.StoredRoute, addPath bool) (withdrawalKey, error) {
	fam, known := family.LookupFamily(route.Family)
	if !known {
		return withdrawalKey{}, errors.New("route-server stored route has unknown family")
	}
	raw, err := hex.DecodeString(route.NLRIHex)
	if err != nil {
		return withdrawalKey{}, err
	}
	pathID := route.PathID
	switch route.NLRIFraming {
	case rpc.NLRIFramingPrefixOnly:
	case rpc.NLRIFramingSourceWire:
		pathID, raw, err = nlri.SplitPathID(raw, addPath)
		if err != nil {
			return withdrawalKey{}, err
		}
	case rpc.NLRIFramingUnrecorded:
		return withdrawalKey{}, errors.New("route-server stored route has no original framing")
	default:
		// The framing arrives over the plugin protocol, so the set is open.
		return withdrawalKey{}, errors.New("route-server stored route has no original framing")
	}
	walk := nlrisplit.Get(fam)
	if route.Withdraw {
		walk = nlrisplit.GetWithdraw(fam)
	}
	if walk == nil {
		return withdrawalKey{}, errors.New("route-server stored route has no registered native framer")
	}
	count, err := walk(raw, false, nil)
	if err != nil {
		return withdrawalKey{}, err
	}
	if count != 1 {
		return withdrawalKey{}, errors.New("route-server membership requires one original native route")
	}
	key := withdrawalKey{owner: route.SourceOwner, fam: fam, pathID: pathID}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	if isUnicast(fam) || fam == family.IPv4Multicast || fam == family.IPv6Multicast || nlrisplit.KeysByCIDR(fam) {
		cidr := raw
		if nlrisplit.KeysByCIDR(fam) {
			cidr, err = nlrisplit.RouteCIDR(fam, raw, scratch[:], route.Withdraw)
		}
		if err != nil {
			return withdrawalKey{}, err
		}
		prefix, ok := nlri.WirePrefixToKey(cidr, fam)
		if !ok {
			return withdrawalKey{}, errors.New("route-server stored route has invalid CIDR identity")
		}
		key.prefix = prefix
		return key, nil
	}
	{
		native, err := nlrisplit.GetPrefixKey(fam)(raw, scratch[:], route.Withdraw)
		if err != nil {
			return withdrawalKey{}, err
		}
		key.nlriStr = string(native)
		key.wireForm = true
		return key, nil
	}

}

func probeStoredKeyLocked(entries *peerWithdrawals, source workerKey, base withdrawalKey, matchEntryAddPath, wantEntryAddPath bool) (withdrawalKey, withdrawalEntry, bool) {
	wireFormCount := 1
	wireForms := [2]bool{base.wireForm, !base.wireForm}
	if !base.prefix.IsValid() {
		wireFormCount = 2
	}
	for i := range wireFormCount {
		for _, keyAddPath := range [2]bool{false, true} {
			candidate := base
			candidate.wireForm = wireForms[i]
			candidate.addPath = keyAddPath
			entry, exists := entries.Get(candidate)
			if !exists {
				continue
			}
			if entry.owner != source.owner {
				continue
			}
			if entry.connectionID != source.connectionID {
				continue
			}
			if matchEntryAddPath {
				if entry.addPath != wantEntryAddPath {
					continue
				}
			}
			return candidate, entry, true
		}
	}
	return withdrawalKey{}, withdrawalEntry{}, false
}

func lookupStoredMembershipLocked(entries *peerWithdrawals, source workerKey, route rpc.StoredRoute) (withdrawalKey, withdrawalEntry, bool) {
	if entries.Empty() {
		return withdrawalKey{}, withdrawalEntry{}, false
	}
	if route.NLRIFraming == rpc.NLRIFramingPrefixOnly {
		base, err := storedKey(route, false)
		if err != nil {
			return withdrawalKey{}, withdrawalEntry{}, false
		}
		return probeStoredKeyLocked(entries, source, base, false, false)
	}
	if route.NLRIFraming == rpc.NLRIFramingSourceWire {
		for _, entryAddPath := range [2]bool{false, true} {
			base, err := storedKey(route, entryAddPath)
			if err != nil {
				continue
			}
			if native, entry, found := probeStoredKeyLocked(entries, source, base, true, entryAddPath); found {
				return native, entry, true
			}
		}
	}
	return withdrawalKey{}, withdrawalEntry{}, false
}

// currentStoredRouteLocked is called with withdrawalMu. A SourceReceipt proves
// source facts only; the exact original physical route must still be current.
// A retained A cannot authorize removed B from the same receipt.
func (rs *routeServer) currentStoredRouteLocked(route rpc.StoredRoute) bool {
	source, err := newWorkerKey(route.SourcePeer, route.SourceOwner, route.SourceConnectionID)
	if err != nil {
		return false
	}
	rs.mu.RLock()
	actor := rs.peers[source]
	if actor == nil {
		rs.mu.RUnlock()
		return false
	}
	if !actor.RSClient {
		rs.mu.RUnlock()
		return false
	}
	if !actor.sourceLease || actor.sourceReceipt != route.SourceReceipt {
		rs.mu.RUnlock()
		return false
	}
	scopes := actor.cleanup
	up, pending, sourceRetained, keep := actor.Up, actor.downPending, actor.sourceRetained, actor.retainedFamilies
	rs.mu.RUnlock()
	native, entry, found := lookupStoredMembershipLocked(rs.withdrawals.Peer(source.address.String()), source, route)
	if !found {
		return false
	}
	if !up && !entry.retained {
		if !pending || !sourceRetained || !keep[native.fam] {
			return false
		}
	}
	if entry.sourceReceipt != route.SourceReceipt {
		return false
	}
	if entry.sourcePolicyEpoch != route.SourcePolicyEpoch {
		return false
	}
	if entry.msgID != route.MsgID {
		return false
	}
	for _, scope := range scopes {
		if cleanupMatches(scope, native, entry) {
			return false
		}
	}
	return true
}

// sourceReservation is one captured actor's pending cold admission. Only
// prepareStoredSources produces it. Its zero value owns no reservation.
type sourceReservation struct {
	source workerKey
	actor  *PeerState
}

// prepareStoredSources acquires only from a still-live original captured actor.
// It runs outside withdrawalMu, so a held engine call cannot block the finite
// cleanup handler. The admission decision is rechecked under that lock below.
// After success, the caller MUST call finishStoredReservations exactly once
// after its final adoption/output attempt, including an empty or refused page.
func (rs *routeServer) prepareStoredSources(ctx context.Context, routes []rpc.StoredRoute) ([]sourceReservation, error) {
	var reservations []sourceReservation
	seen := make(map[workerKey]bool)
	for _, route := range routes {
		if route.Withdraw {
			continue
		}
		source, err := newWorkerKey(route.SourcePeer, route.SourceOwner, route.SourceConnectionID)
		if err != nil {
			rs.warnLifecycle("stored route has no original physical source", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
			continue
		}
		if seen[source] {
			continue
		}
		seen[source] = true
		rs.mu.RLock()
		actor := rs.peers[source]
		rs.mu.RUnlock()
		if actor == nil {
			continue
		}
		actor.leaseMu.Lock()
		rs.mu.RLock()
		adopt := actor.Up && actor.RSClient && actor.adoptionOpen
		rs.mu.RUnlock()
		if adopt {
			err = rs.acquireSourceLocked(source, route.SourceReceipt)
			if err == nil {
				rs.mu.Lock()
				actor.pendingAdoptions++
				rs.mu.Unlock()
				reservations = append(reservations, sourceReservation{source: source, actor: actor})
			} else {
				rs.warnLifecycle("stored route source lease was not acquired", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err, "source-owner", source.owner, "source-connection", source.connectionID)
			}
		}
		actor.leaseMu.Unlock()
		if err := ctx.Err(); err != nil {
			releaseErr := rs.finishStoredReservations(ctx, reservations)
			return nil, errors.Join(err, releaseErr)
		}
	}
	return reservations, nil
}

// finishStoredReservations MUST pair every successful prepareStoredSources.
// It releases the same actor's zero-row lease after its last reservation; a
// stale page grants no reason to keep an empty source. RPCs hold no map lock.
func (rs *routeServer) finishStoredReservations(ctx context.Context, reservations []sourceReservation) error {
	rs.mu.Lock()
	for _, reservation := range reservations {
		if reservation.actor == nil {
			continue
		}
		if reservation.actor.pendingAdoptions != 0 {
			reservation.actor.pendingAdoptions--
		}
	}
	rs.mu.Unlock()
	var result error
	for _, reservation := range reservations {
		if reservation.actor == nil {
			continue
		}
		result = errors.Join(result, rs.releaseEmptySource(ctx, reservation.source))
	}
	return result
}

var errColdRevisionChanged = errors.New("route-server original inventory changed during cold receive lookup")

// coldRouteCheck is one query of one existing live actor revision. It is
// valid only while withdrawalMu proves that exact revision is still current.
type coldRouteCheck struct {
	actor    *PeerState
	source   workerKey
	revision uint64
}

func (rs *routeServer) noteGateCommands(text string) bool {
	flow, matched, err := ribevents.DecodeFlowSpecGate(text)
	if matched {
		if err != nil {
			rs.warnLifecycle("bgp-rs: flowspec-gate refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "err", err)
			return true
		}
		rs.mu.Lock()
		rs.flowSpecGate = flow.Command
		rs.mu.Unlock()
		rs.clearGateQueryFailure()
		ribevents.NoteFlowSpecGate(flow)
		return true
	}
	gate, matched, err := ribevents.DecodeValidationGate(text)
	if !matched {
		return false
	}
	if err != nil {
		rs.warnLifecycle("receive-store gate announcement refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
		return true
	}
	rs.mu.Lock()
	rs.receiveGate = gate.Command
	rs.mu.Unlock()
	ribevents.NoteValidationGate(gate)
	return true
}

type coldRouteSourceState struct {
	actor          *PeerState
	command        string
	flowCommand    string
	revision       uint64
	processed      uint64
	pendingUpdates uint64
	current        bool
	live           bool
}

func (rs *routeServer) readColdRouteSource(source workerKey, route rpc.StoredRoute) coldRouteSourceState {
	rs.withdrawalMu.Lock()
	current := rs.currentStoredRouteLocked(route)
	rs.mu.RLock()
	actor := rs.peers[source]
	state := coldRouteSourceState{
		actor:       actor,
		command:     rs.receiveGate,
		flowCommand: rs.flowSpecGate,
		current:     current,
		live:        actor != nil && actor.Up && actor.RSClient && actor.adoptionOpen && actor.sourceLease,
	}
	if state.live {
		state.revision = actor.inventoryRevision
		state.processed = actor.processedMsgID
		state.pendingUpdates = actor.pendingUpdates
	}
	rs.mu.RUnlock()
	rs.withdrawalMu.Unlock()
	return state
}

// waitColdRouteSource reads the current local inventory state for route's
// source actor. When the route is not yet in rs.withdrawals only because an
// already-admitted UPDATE on that source's worker has not finished applying
// its inventory update (pendingUpdates > 0 and processedMsgID < route.MsgID),
// it waits boundedly for the worker to catch up before classifying the route
// as cold and querying the optional receive store.
func (rs *routeServer) waitColdRouteSource(ctx context.Context, source workerKey, route rpc.StoredRoute) (coldRouteSourceState, error) {
	state := rs.readColdRouteSource(source, route)
	if state.current {
		return state, nil
	}
	if !state.live {
		return state, nil
	}
	if route.MsgID == 0 {
		return state, nil
	}
	if state.pendingUpdates == 0 {
		return state, nil
	}
	if state.processed >= route.MsgID {
		return state, nil
	}
	deadline := time.Now().Add(inFlightSourceWaitBudget)
	delay := inFlightSourcePollInitial
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		timer := time.NewTimer(min(delay, remaining))
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return state, ctx.Err()
		}
		delay = min(delay*2, replayConvergenceDelay)
		state = rs.readColdRouteSource(source, route)
		if state.current {
			break
		}
		if !state.live {
			break
		}
		if state.pendingUpdates == 0 {
			break
		}
		if state.processed >= route.MsgID {
			break
		}
	}
	return state, nil
}

// checkColdRoutes MUST run outside withdrawalMu. Its caller MUST recheck every
// returned actor revision under that lock before adoption/output enrollment.
// This asks the current store even when optional validation is disabled.
func (rs *routeServer) checkColdRoutes(ctx context.Context, routes []rpc.StoredRoute) (map[int]coldRouteCheck, error) {
	checked := make(map[int]coldRouteCheck)
	for index, route := range routes {
		if route.Withdraw {
			continue
		}
		source, err := newWorkerKey(route.SourcePeer, route.SourceOwner, route.SourceConnectionID)
		if err != nil {
			return nil, err
		}
		state, err := rs.waitColdRouteSource(ctx, source, route)
		if err != nil {
			return nil, err
		}
		if state.current {
			continue
		}
		if !state.live {
			continue
		}
		if _, bounded := ctx.Deadline(); !bounded {
			return nil, errors.New("route-server cold receive lookup requires a finite replay deadline")
		}
		if route.NLRIFraming != rpc.NLRIFramingPrefixOnly {
			return nil, errors.New("route-server cold replay requires the original prefix-only framing")
		}
		native, err := storedKey(route, false)
		if err != nil {
			return nil, err
		}
		raw, err := hex.DecodeString(route.NLRIHex)
		if err != nil {
			return nil, err
		}
		query := ribevents.ValidationRoute{Peer: source.address, PeerOwner: source.owner, ConnectionID: source.connectionID, Family: native.fam, Prefix: native.prefix, PathID: native.pathID, NLRI: string(raw)}
		if ribevents.IsFlowSpec(native.fam) {
			eligible, err := rs.currentColdFlowSpec(ctx, state.flowCommand, query, route, state.processed)
			if err != nil {
				return nil, err
			}
			if eligible {
				checked[index] = coldRouteCheck{actor: state.actor, source: source, revision: state.revision}
			}
			continue
		}
		if state.command == "" {
			return nil, &optionalReceiveReadError{cause: errors.New("route-server current receive-store command has not been announced")}
		}
		request := ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{{Route: query, MsgID: route.MsgID, AfterMsgID: state.processed}}}
		payload, err := json.Marshal(request)
		if err != nil {
			return nil, &optionalReceiveReadError{cause: err}
		}
		var answer ribevents.EligibilityAnswer
		// The finite replay context bounds catch-up. Pending is structured unknown,
		// not a verdict: neither a stale page nor another source's progress can win.
		delay := inFlightSourcePollInitial
		for {
			if err := ctx.Err(); err != nil {
				return nil, &optionalReceiveReadError{cause: err}
			}
			status, data, err := rs.dispatchCommand(ctx, state.command, string(payload))
			if err != nil {
				return nil, &optionalReceiveReadError{cause: err}
			}
			if status != statusDone {
				return nil, &optionalReceiveReadError{cause: errors.New("route-server current receive-store query did not complete")}
			}
			answer = ribevents.EligibilityAnswer{}
			if err := json.Unmarshal(data, &answer); err != nil {
				return nil, &optionalReceiveReadError{cause: err}
			}
			if !answer.Pending {
				break
			}
			if len(answer.Answers) != 0 {
				return nil, &optionalReceiveReadError{cause: errors.New("route-server pending eligibility query also carried a route verdict")}
			}
			if delay, err = pausePendingQuery(ctx, delay); err != nil {
				return nil, &optionalReceiveReadError{cause: err}
			}
		}
		if len(answer.Answers) != 1 {
			return nil, &optionalReceiveReadError{cause: errors.New("route-server eligibility answer does not match its one original path")}
		}
		if answer.Answers[0] {
			checked[index] = coldRouteCheck{actor: state.actor, source: source, revision: state.revision}
		}
	}
	return checked, nil
}

// pausePendingQuery waits for delay before a store that is still behind is asked the
// same question again, and answers the next pause: twice this one, up to
// replayConvergenceDelay. It returns the error of ctx when that ends first.
func pausePendingQuery(ctx context.Context, delay time.Duration) (time.Duration, error) {
	timer := time.NewTimer(delay)
	select {
	case <-timer.C:
		return min(delay*2, replayConvergenceDelay), nil
	case <-ctx.Done():
		timer.Stop()
		return delay, ctx.Err()
	}
}

// currentColdFlowSpec asks the mandatory selecting RIB rather than the optional
// receive store, which holds no FlowSpec route. Both stores use the caller's
// finite deadline and original-source progress before issuing a current answer.
func (rs *routeServer) currentColdFlowSpec(ctx context.Context, command string, key ribevents.ValidationRoute, route rpc.StoredRoute, processed uint64) (bool, error) {
	if command == "" {
		return false, errors.New("route-server mandatory FlowSpec command has not been announced")
	}
	request := ribevents.FlowSpecRequest{Queries: []ribevents.FlowSpecQuery{{Operation: ribevents.FlowSpecPathOf, Route: key, MsgID: route.MsgID, AfterMsgID: processed}}}
	payload, err := json.Marshal(request)
	if err != nil {
		return false, err
	}
	delay := inFlightSourcePollInitial
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		status, data, err := rs.dispatchCommand(ctx, command, string(payload))
		if err != nil {
			return false, err
		}
		if status != statusDone {
			return false, errors.New("route-server mandatory FlowSpec query did not complete")
		}
		var answer ribevents.FlowSpecAnswer
		if err := json.Unmarshal(data, &answer); err != nil {
			return false, err
		}
		if answer.Pending {
			if len(answer.Results) != 0 {
				return false, errors.New("route-server pending FlowSpec query also carried a route verdict")
			}
			if len(answer.Routes) != 0 {
				return false, errors.New("route-server pending FlowSpec query also carried routes")
			}
			if delay, err = pausePendingQuery(ctx, delay); err != nil {
				return false, err
			}
			continue
		}
		if len(answer.Results) != 1 {
			return false, errors.New("route-server FlowSpec answer does not match its one original path")
		}
		result := answer.Results[0]
		if !result.Verdict {
			return false, nil
		}
		if result.Path.MsgID != route.MsgID {
			return false, nil
		}
		if result.Path.SourceReceipt != route.SourceReceipt {
			return false, nil
		}
		if result.Path.SourcePolicyEpoch != route.SourcePolicyEpoch {
			return false, nil
		}
		return true, nil
	}
}

// adoptStoredRouteLocked admits an actual received-store PrefixOnly row while
// its original UP is live and this actor's cold admission is still open. B6's
// authenticated native producer splits and strips source framing before this
// page; ownerless/manual SourceWire data never enters this branch.
func (rs *routeServer) adoptStoredRouteLocked(source workerKey, route rpc.StoredRoute) bool {
	if route.NLRIFraming != rpc.NLRIFramingPrefixOnly || route.MsgID == 0 {
		return false
	}
	rs.mu.RLock()
	actor := rs.peers[source]
	admitted := actor != nil && actor.Up && actor.adoptionOpen && actor.sourceLease && actor.sourceReceipt == route.SourceReceipt
	rs.mu.RUnlock()
	if !admitted {
		return false
	}
	native, err := storedKey(route, false)
	if err != nil {
		return false
	}
	attrs, err := hex.DecodeString(route.AttrHex)
	if err != nil {
		return false
	}
	// Command framing is normalized explicitly: every native withdrawal carries
	// the original scalar identifier including zero, independent of whether the
	// source context negotiated it. This flag describes these command bytes.
	raw, err := hex.DecodeString(route.NLRIHex)
	// refuse-by-default: guards admitStoredRoutesLocked -- corrupt stored hex rejects adoption so the caller refuses the cold page.
	if err != nil {
		return false
	}
	framed := make([]byte, 4+len(raw))
	binary.BigEndian.PutUint32(framed, route.PathID)
	copy(framed[4:], raw)
	entry := withdrawalEntry{owner: source.owner, connectionID: source.connectionID, sourceReceipt: route.SourceReceipt, sourcePolicyEpoch: route.SourcePolicyEpoch, msgID: route.MsgID, noLLGR: wireNoLLGR(attribute.NewAttributesWire(attrs, 0)), wire: hex.EncodeToString(framed), addPath: true}
	rs.setWithdrawalLocked(source.address.String(), native, entry)
	return true
}

func (rs *routeServer) admitStoredRoutesLocked(ctx context.Context, routes []rpc.StoredRoute, checked map[int]coldRouteCheck) ([]rpc.StoredRoute, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Validate the whole copied page before putting any cold membership. A
	// concurrent UPDATE is safe to retry because no output was admitted yet.
	for _, check := range checked {
		rs.mu.RLock()
		same := rs.peers[check.source] == check.actor
		rs.mu.RUnlock()
		if !same {
			return nil, errColdRevisionChanged
		}
		if check.actor.inventoryRevision != check.revision {
			return nil, errColdRevisionChanged
		}
	}
	selected := make([]rpc.StoredRoute, 0, len(routes))
	for index, route := range routes {
		if route.Withdraw {
			if route.SourceOwner == 0 || route.SourceConnectionID == 0 {
				rs.warnLifecycle("stored withdrawal has no original source actor", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix)
				continue
			}
			selected = append(selected, route)
			continue
		}
		if rs.currentStoredRouteLocked(route) {
			selected = append(selected, route)
			continue
		}
		check, queried := checked[index]
		if !queried {
			continue
		}
		if rs.adoptStoredRouteLocked(check.source, route) {
			selected = append(selected, route)
		}
	}
	return selected, nil
}

const (
	rsOfferStaleMax         = 3
	rsOfferLLGRStale        = 2
	rsOfferPendingRetries   = 4
	rsOfferReplayPagesMax   = 64
	rsOfferRetryWaitDefault = 20 * time.Millisecond
)

type offerFetchOutcome uint8

const (
	offerFetchUnspecified offerFetchOutcome = iota
	offerFetchFound
	offerFetchIneligible
	offerFetchUnresolved
)

type offerRecheckOutcome uint8

const (
	offerRecheckUnspecified offerRecheckOutcome = iota
	offerRecheckCurrent
	offerRecheckDestGone
	offerRecheckSourceGone
	offerRecheckUnresolved
)

type rsOfferExclusion struct {
	roleExcluded bool
	owner        uint64
	hasOwner     bool
	addr         netip.Addr
	hasAddr      bool
}

type rsOfferKey struct {
	fam       family.Family
	prefix    netip.Prefix
	nativeKey string
	bareHex   string
	bareRaw   []byte
	pathID    uint32
	addPath   bool
}

type rsOfferCandidate struct {
	source    workerKey
	actor     *PeerState
	key       withdrawalKey
	entry     withdrawalEntry
	live      bool
	retained  bool
	inFlux    bool
	invRev    uint64
	processed uint64
}

type rsOfferDestSnapshot struct {
	actor     *PeerState
	replayGen uint64
	caps      map[string]bool
}

func (e rsOfferExclusion) matches(owner uint64, addr netip.Addr) bool {
	if e.hasOwner {
		if owner == e.owner {
			return true
		}
	}
	if e.hasAddr {
		if addr == e.addr {
			return true
		}
	}
	return false
}

func parseRSOfferExclusion(raw string) rsOfferExclusion {
	if raw == "" {
		return rsOfferExclusion{}
	}
	if raw == rsPluginName {
		return rsOfferExclusion{roleExcluded: true}
	}
	if id, err := strconv.ParseUint(raw, 10, 64); err == nil {
		if id != 0 {
			return rsOfferExclusion{owner: id, hasOwner: true}
		}
	}
	if addr, err := netip.ParseAddr(raw); err == nil {
		return rsOfferExclusion{addr: addr, hasAddr: true}
	}
	return rsOfferExclusion{}
}

func rsExportOfferStatus(input *rpc.CurrentExportOfferInput, status rpc.CurrentExportOfferStatus) *rpc.CurrentExportOfferOutput {
	return &rpc.CurrentExportOfferOutput{
		NetworkInstance:    normalizeRSInstance(input.NetworkInstance),
		Destination:        input.Destination,
		DestinationOwner:   input.DestinationOwner,
		DestinationSession: input.DestinationSession,
		TxID:               input.TxID,
		Cut:                input.Cut,
		Family:             input.Family,
		KeyNLRI:            bytes.Clone(input.KeyNLRI),
		Status:             status,
	}
}

func isRSSimplePrefixFamily(fam family.Family) bool {
	if isUnicast(fam) {
		return true
	}
	if fam == family.IPv4Multicast {
		return true
	}
	return fam == family.IPv6Multicast
}

func isRSCIDRFamily(fam family.Family) bool {
	if isRSSimplePrefixFamily(fam) {
		return true
	}
	return nlrisplit.KeysByCIDR(fam)
}

func parseRSOfferBareNLRI(fam family.Family, raw []byte) (rsOfferKey, bool) {
	if len(raw) == 0 {
		return rsOfferKey{}, false
	}
	withdraw := false
	parsed := raw
	walk := nlrisplit.Get(fam)
	if walk == nil {
		return rsOfferKey{}, false
	}
	count, err := walk(parsed, false, nil)
	if err != nil {
		count = 0
	}
	if count != 1 {
		if !nlrisplit.CarriesCompatibility(fam) {
			return rsOfferKey{}, false
		}
		wWalk := nlrisplit.GetWithdraw(fam)
		if wWalk == nil {
			return rsOfferKey{}, false
		}
		wCount, wErr := wWalk(parsed, false, nil)
		if wErr == nil && wCount == 1 {
			withdraw = true
		} else {
			buf := make([]byte, len(raw)+3)
			n, kErr := nlrisplit.WithdrawalNLRIFromKey(fam, raw, buf)
			if kErr != nil {
				return rsOfferKey{}, false
			}
			wCount, wErr = wWalk(buf[:n], false, nil)
			if wErr != nil {
				return rsOfferKey{}, false
			}
			if wCount != 1 {
				return rsOfferKey{}, false
			}
			parsed = buf[:n]
			withdraw = true
		}
	}
	key := rsOfferKey{
		fam:     fam,
		bareRaw: bytes.Clone(raw),
		bareHex: hex.EncodeToString(raw),
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	if isRSCIDRFamily(fam) {
		cidr := parsed
		if nlrisplit.KeysByCIDR(fam) {
			cidr, err = nlrisplit.RouteCIDR(fam, parsed, scratch[:], withdraw)
			if err != nil {
				return rsOfferKey{}, false
			}
		}
		prefix, ok := nlri.WirePrefixToKey(cidr, fam)
		if !ok {
			return rsOfferKey{}, false
		}
		key.prefix = prefix
		return key, true
	}
	native, err := nlrisplit.GetPrefixKey(fam)(parsed, scratch[:], withdraw)
	if err != nil {
		return rsOfferKey{}, false
	}
	key.nativeKey = string(native)
	return key, true
}

func decodeRSOfferKey(fam family.Family, raw []byte, destCaps map[string]bool) (rsOfferKey, error) {
	bareKey, bareOK := parseRSOfferBareNLRI(fam, raw)
	var apKey rsOfferKey
	apOK := false
	if len(raw) > 4 {
		if parsed, ok := parseRSOfferBareNLRI(fam, raw[4:]); ok {
			parsed.addPath = true
			parsed.pathID = binary.BigEndian.Uint32(raw[:4])
			apKey = parsed
			apOK = true
		}
	}
	if !bareOK && !apOK {
		return rsOfferKey{}, errors.New("route-server current-export-offer key is not a valid single native NLRI")
	}
	if bareOK && !apOK {
		return bareKey, nil
	}
	if !bareOK && apOK {
		return apKey, nil
	}
	if destCaps != nil && destCaps["addpath"] {
		return apKey, nil
	}
	return bareKey, nil
}

func rsKeyMatchesOffer(wKey withdrawalKey, offer rsOfferKey) bool {
	if wKey.fam != offer.fam {
		return false
	}
	if wKey.addPath != offer.addPath {
		return false
	}
	if wKey.pathID != offer.pathID {
		return false
	}
	if offer.prefix.IsValid() {
		return wKey.prefix == offer.prefix
	}
	if wKey.nlriStr == offer.nativeKey {
		return true
	}
	return strings.EqualFold(wKey.nlriStr, offer.bareHex)
}

func compareRSOfferCandidate(a, b rsOfferCandidate) int {
	if a.live != b.live {
		if a.live {
			return -1
		}
		return 1
	}
	if a.entry.msgID != b.entry.msgID {
		if a.entry.msgID > b.entry.msgID {
			return -1
		}
		return 1
	}
	if a.source.owner != b.source.owner {
		if a.source.owner < b.source.owner {
			return -1
		}
		return 1
	}
	if a.source.connectionID != b.source.connectionID {
		if a.source.connectionID > b.source.connectionID {
			return -1
		}
		return 1
	}
	return 0
}

func (rs *routeServer) rsOfferDestLocked(destAddr netip.Addr, destOwner, destSession uint64, fam family.Family) (rsOfferDestSnapshot, rpc.CurrentExportOfferStatus) {
	for key, peer := range rs.peers {
		if key.owner != destOwner {
			continue
		}
		if peer.DestinationSession != destSession {
			continue
		}
		if key.address != destAddr {
			return rsOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if !peer.updateTarget() {
			return rsOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if peer.downPending {
			return rsOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if peer.downApplied {
			return rsOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if !peer.SupportsFamily(fam) {
			return rsOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if peer.replayDone != nil {
			return rsOfferDestSnapshot{}, rpc.CurrentExportOfferUnresolved
		}
		return rsOfferDestSnapshot{actor: peer, replayGen: peer.ReplayGen, caps: peer.Capabilities}, rpc.CurrentExportOfferOffered
	}
	return rsOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
}

func (rs *routeServer) rsSourcePolicyStateLocked(source workerKey, epoch uint64) (excluded, inFlux bool) {
	txn := rs.sourcePolicy[source.owner]
	if txn == nil {
		return false, false
	}
	if txn.source != source {
		return false, false
	}
	if epoch > txn.ledger.Source().PolicyEpoch {
		return false, false
	}
	switch txn.ledger.Stage() {
	case sourcepolicy.StageApplied:
		return true, false
	case sourcepolicy.StagePrepared:
		return false, true
	case sourcepolicy.StageUnspecified, sourcepolicy.StageAborted, sourcepolicy.StageFinalized:
		return false, false
	default:
		panic("BUG: rs: unknown sourcepolicy stage")
	}
}

func (rs *routeServer) classifyRSOfferEntryLocked(source workerKey, actor *PeerState, wKey withdrawalKey, wEntry withdrawalEntry, fam family.Family, staleLevel uint8) (live, retained, inFlux, eligible bool) {
	if actor == nil {
		return false, false, false, false
	}
	if !actor.RSClient {
		return false, false, false, false
	}
	if actor.sourceReleaseOwed {
		return false, false, false, false
	}
	if !actor.sourceLease {
		return false, false, false, false
	}
	if wEntry.sourceReceipt == 0 {
		return false, false, false, false
	}
	if actor.sourceReceipt != wEntry.sourceReceipt {
		return false, false, false, false
	}
	for _, scope := range actor.cleanup {
		if cleanupMatches(scope, wKey, wEntry) {
			return false, false, false, false
		}
	}
	policyExcluded, policyFlux := rs.rsSourcePolicyStateLocked(source, wEntry.sourcePolicyEpoch)
	if policyExcluded {
		return false, false, false, false
	}
	live = actor.Up && !actor.downPending && !actor.downApplied
	retained = !live && wEntry.retained && actor.sourceRetained
	if actor.downPending {
		if !actor.sourceRetained {
			return false, false, false, false
		}
		if !actor.retainedFamilies[fam] {
			return false, false, false, false
		}
		inFlux = true
	}
	if !live && !retained && !inFlux {
		return false, false, false, false
	}
	// RFC 9494 Section 4.3: routes carrying NO_LLGR MUST NOT be retained as LLGR stale.
	if retained && wEntry.noLLGR && staleLevel >= rsOfferLLGRStale {
		return false, false, false, false
	}
	if policyFlux {
		inFlux = true
	}
	if actor.pendingUpdates > 0 {
		inFlux = true
	}
	return live, retained, inFlux, true
}

func lookupRSOfferEntryLocked(entries *peerWithdrawals, source workerKey, offer rsOfferKey) (withdrawalKey, withdrawalEntry, bool) {
	if entries.Empty() {
		return withdrawalKey{}, withdrawalEntry{}, false
	}
	if offer.prefix.IsValid() {
		wKey := withdrawalKey{owner: source.owner, fam: offer.fam, prefix: offer.prefix, pathID: offer.pathID, addPath: offer.addPath}
		if entry, exists := entries.Get(wKey); exists {
			if entry.owner == source.owner && entry.connectionID == source.connectionID {
				return wKey, entry, true
			}
		}
		return withdrawalKey{}, withdrawalEntry{}, false
	}
	for _, wireForm := range [2]bool{true, false} {
		for _, token := range [2]string{offer.nativeKey, offer.bareHex} {
			if token == "" {
				continue
			}
			wKey := withdrawalKey{owner: source.owner, fam: offer.fam, nlriStr: token, pathID: offer.pathID, wireForm: wireForm, addPath: offer.addPath}
			if entry, exists := entries.Get(wKey); exists {
				if entry.owner == source.owner && entry.connectionID == source.connectionID {
					return wKey, entry, true
				}
			}
		}
	}
	return withdrawalKey{}, withdrawalEntry{}, false
}

func (rs *routeServer) collectRSOfferCandidatesLocked(destOwner uint64, fam family.Family, offer rsOfferKey, excluded rsOfferExclusion, staleLevel uint8) []rsOfferCandidate {
	var candidates []rsOfferCandidate
	for sourceKey, actor := range rs.peers {
		if sourceKey.owner == destOwner {
			continue
		}
		if excluded.matches(sourceKey.owner, sourceKey.address) {
			continue
		}
		entries := rs.withdrawals.Peer(sourceKey.address.String())
		wKey, wEntry, found := lookupRSOfferEntryLocked(entries, sourceKey, offer)
		if !found {
			continue
		}
		live, retained, inFlux, ok := rs.classifyRSOfferEntryLocked(sourceKey, actor, wKey, wEntry, fam, staleLevel)
		if !ok {
			continue
		}
		candidates = append(candidates, rsOfferCandidate{
			source:    sourceKey,
			actor:     actor,
			key:       wKey,
			entry:     wEntry,
			live:      live,
			retained:  retained,
			inFlux:    inFlux,
			invRev:    actor.inventoryRevision,
			processed: actor.progressFloorLocked(),
		})
	}
	slices.SortFunc(candidates, compareRSOfferCandidate)
	return candidates
}

func (rs *routeServer) revalidateRSOfferLocked(destAddr netip.Addr, input *rpc.CurrentExportOfferInput, fam family.Family, dest rsOfferDestSnapshot, cand *rsOfferCandidate) offerRecheckOutcome {
	nowDest, destStatus := rs.rsOfferDestLocked(destAddr, input.DestinationOwner, input.DestinationSession, fam)
	if destStatus == rpc.CurrentExportOfferUnresolved {
		return offerRecheckUnresolved
	}
	if destStatus != rpc.CurrentExportOfferOffered {
		return offerRecheckDestGone
	}
	if nowDest.actor != dest.actor {
		return offerRecheckDestGone
	}
	if nowDest.replayGen != dest.replayGen {
		return offerRecheckDestGone
	}
	actor := rs.peers[cand.source]
	if actor != cand.actor {
		return offerRecheckSourceGone
	}
	nowEntry, present := rs.withdrawals.Get(cand.source.address.String(), cand.key)
	if !present {
		return offerRecheckSourceGone
	}
	live, retained, inFlux, ok := rs.classifyRSOfferEntryLocked(cand.source, actor, cand.key, nowEntry, fam, input.StaleLevel)
	if !ok {
		return offerRecheckSourceGone
	}
	if inFlux {
		return offerRecheckUnresolved
	}
	if nowEntry.msgID != cand.entry.msgID {
		return offerRecheckUnresolved
	}
	if nowEntry.sourceReceipt != cand.entry.sourceReceipt {
		return offerRecheckUnresolved
	}
	if nowEntry.sourcePolicyEpoch != cand.entry.sourcePolicyEpoch {
		return offerRecheckUnresolved
	}
	if live != cand.live {
		return offerRecheckUnresolved
	}
	if retained != cand.retained {
		return offerRecheckUnresolved
	}
	return offerRecheckCurrent
}

func (rs *routeServer) offerDestinationHasUnknownOutput(target rpc.ForwardTarget) bool {
	rs.dropEndedUnknownOutputs()
	rs.outputMu.Lock()
	defer rs.outputMu.Unlock()
	if rs.unknownOutputs == nil {
		return false
	}
	_, exists := rs.unknownOutputs[target]
	return exists
}

func (rs *routeServer) waitRSOfferRetry(ctx context.Context) error {
	timer := time.NewTimer(rsOfferRetryWaitDefault)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (rs *routeServer) checkRSOfferEligibility(ctx context.Context, command string, query ribevents.ValidationRoute, msgID, afterMsgID uint64) (offerFetchOutcome, error) {
	request := ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{{Route: query, MsgID: msgID, AfterMsgID: afterMsgID}}}
	payload, err := json.Marshal(request)
	if err != nil {
		return offerFetchUnresolved, err
	}
	for attempt := range rsOfferPendingRetries + 1 {
		if err := ctx.Err(); err != nil {
			return offerFetchUnresolved, err
		}
		status, data, err := rs.dispatchCommand(ctx, command, string(payload))
		if err != nil {
			return offerFetchUnresolved, err
		}
		if status != statusDone {
			return offerFetchUnresolved, nil
		}
		var answer ribevents.EligibilityAnswer
		if err := json.Unmarshal(data, &answer); err != nil {
			return offerFetchUnresolved, err
		}
		if answer.Pending {
			if len(answer.Answers) != 0 {
				return offerFetchUnresolved, nil
			}
			if attempt == rsOfferPendingRetries {
				return offerFetchUnresolved, nil
			}
			if err := rs.waitRSOfferRetry(ctx); err != nil {
				return offerFetchUnresolved, err
			}
			continue
		}
		if len(answer.Answers) != 1 {
			return offerFetchUnresolved, nil
		}
		if answer.Answers[0] {
			return offerFetchFound, nil
		}
		return offerFetchIneligible, nil
	}
	return offerFetchUnresolved, nil
}

func (rs *routeServer) fetchRSOfferFlowSpec(ctx context.Context, flowCommand string, fam family.Family, offer rsOfferKey, cand *rsOfferCandidate) (rpc.StoredRoute, offerFetchOutcome, error) {
	query := ribevents.ValidationRoute{
		Peer:         cand.source.address,
		PeerOwner:    cand.source.owner,
		ConnectionID: cand.source.connectionID,
		Family:       fam,
		PathID:       cand.key.pathID,
		NLRI:         string(offer.bareRaw),
	}
	req := ribevents.FlowSpecRequest{Queries: []ribevents.FlowSpecQuery{{
		Operation:  ribevents.FlowSpecPathOf,
		Route:      query,
		MsgID:      cand.entry.msgID,
		AfterMsgID: cand.processed,
	}}}
	for attempt := range rsOfferPendingRetries + 1 {
		if err := ctx.Err(); err != nil {
			return rpc.StoredRoute{}, offerFetchUnresolved, err
		}
		var answer ribevents.FlowSpecAnswer
		if flowCommand != "" || rs.dispatchCommandHook != nil {
			cmd := flowCommand
			if cmd == "" {
				cmd = "request bgp rib flowspec-gate"
			}
			payload, err := json.Marshal(req)
			if err != nil {
				return rpc.StoredRoute{}, offerFetchUnresolved, err
			}
			status, data, err := rs.dispatchCommand(ctx, cmd, string(payload))
			if err != nil {
				return rpc.StoredRoute{}, offerFetchUnresolved, err
			}
			if status != statusDone {
				return rpc.StoredRoute{}, offerFetchUnresolved, nil
			}
			if err := json.Unmarshal(data, &answer); err != nil {
				return rpc.StoredRoute{}, offerFetchUnresolved, err
			}
		} else {
			var err error
			answer, err = ribevents.LookupFlowSpecRequest(ctx, req)
			if err != nil {
				return rpc.StoredRoute{}, offerFetchUnresolved, err
			}
		}
		if answer.Pending {
			if len(answer.Results) != 0 {
				return rpc.StoredRoute{}, offerFetchUnresolved, nil
			}
			if len(answer.Routes) != 0 {
				return rpc.StoredRoute{}, offerFetchUnresolved, nil
			}
			if attempt == rsOfferPendingRetries {
				return rpc.StoredRoute{}, offerFetchUnresolved, nil
			}
			if err := rs.waitRSOfferRetry(ctx); err != nil {
				return rpc.StoredRoute{}, offerFetchUnresolved, err
			}
			continue
		}
		if len(answer.Results) != 1 {
			return rpc.StoredRoute{}, offerFetchUnresolved, nil
		}
		res := answer.Results[0]
		if !res.Verdict {
			return rpc.StoredRoute{}, offerFetchIneligible, nil
		}
		if res.Path.MsgID != cand.entry.msgID {
			return rpc.StoredRoute{}, offerFetchUnresolved, nil
		}
		if res.Path.SourceReceipt != cand.entry.sourceReceipt {
			return rpc.StoredRoute{}, offerFetchUnresolved, nil
		}
		if res.Path.SourcePolicyEpoch != cand.entry.sourcePolicyEpoch {
			return rpc.StoredRoute{}, offerFetchUnresolved, nil
		}
		return rpc.StoredRoute{
			SourcePeer:         cand.source.address.String(),
			SourceOwner:        cand.source.owner,
			SourceConnectionID: cand.source.connectionID,
			SourceReceipt:      cand.entry.sourceReceipt,
			SourcePolicyEpoch:  cand.entry.sourcePolicyEpoch,
			Family:             fam.String(),
			PathID:             cand.key.pathID,
			NLRIHex:            offer.bareHex,
			NLRIFraming:        rpc.NLRIFramingPrefixOnly,
			AttrHex:            hex.EncodeToString(res.Path.Attributes),
			MsgID:              cand.entry.msgID,
		}, offerFetchFound, nil
	}
	return rpc.StoredRoute{}, offerFetchUnresolved, nil
}

func (rs *routeServer) fetchRSOfferSimplePrefix(ctx context.Context, destination, receiveGate string, fam family.Family, offer rsOfferKey, cand *rsOfferCandidate) (rpc.StoredRoute, offerFetchOutcome, error) {
	if rs.dispatchCommandHook == nil && rs.plugin == nil {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	if receiveGate != "" {
		query := ribevents.ValidationRoute{
			Peer:         cand.source.address,
			PeerOwner:    cand.source.owner,
			ConnectionID: cand.source.connectionID,
			Family:       fam,
			Prefix:       offer.prefix,
			PathID:       cand.key.pathID,
		}
		outcome, err := rs.checkRSOfferEligibility(ctx, receiveGate, query, cand.entry.msgID, cand.processed)
		if err != nil {
			return rpc.StoredRoute{}, offerFetchUnresolved, err
		}
		if outcome != offerFetchFound {
			return rpc.StoredRoute{}, outcome, nil
		}
	}
	status, data, err := rs.dispatchCommand(ctx, ribevents.ReplayPathCommand,
		destination,
		cand.source.address.String(),
		fam.String(),
		offer.prefix.String(),
		textbuf.StringUint(uint64(cand.key.pathID)),
		textbuf.StringUint(cand.source.owner),
		textbuf.StringUint(cand.source.connectionID),
	)
	if err != nil {
		return rpc.StoredRoute{}, offerFetchUnresolved, err
	}
	if status != statusDone {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	var page ribevents.ReplayPage
	if err := json.Unmarshal(data, &page); err != nil {
		return rpc.StoredRoute{}, offerFetchUnresolved, err
	}
	if len(page.Routes) == 0 {
		return rpc.StoredRoute{}, offerFetchIneligible, nil
	}
	stored := page.Routes[0]
	if stored.Withdraw {
		return rpc.StoredRoute{}, offerFetchIneligible, nil
	}
	if stored.SourceOwner != cand.source.owner {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	if stored.SourceConnectionID != cand.source.connectionID {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	if stored.SourceReceipt != cand.entry.sourceReceipt {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	if stored.SourcePolicyEpoch != cand.entry.sourcePolicyEpoch {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	if stored.MsgID != cand.entry.msgID {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	storedFam, known := family.LookupFamily(stored.Family)
	if !known {
		return rpc.StoredRoute{}, offerFetchUnresolved, errors.New("route-server receive store returned an unknown family")
	}
	if storedFam != fam {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	if stored.NLRIHex == "" {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	stored.PathID = cand.key.pathID
	return stored, offerFetchFound, nil
}

func (rs *routeServer) fetchRSOfferComplex(ctx context.Context, destination string, fam family.Family, offer rsOfferKey, cand *rsOfferCandidate) (rpc.StoredRoute, offerFetchOutcome, error) {
	if rs.dispatchCommandHook == nil && rs.plugin == nil {
		return rpc.StoredRoute{}, offerFetchUnresolved, nil
	}
	var cursor uint64
	for range rsOfferReplayPagesMax {
		if err := ctx.Err(); err != nil {
			return rpc.StoredRoute{}, offerFetchUnresolved, err
		}
		status, data, err := rs.dispatchCommand(ctx, ribevents.ReplayRoutesCommand, destination, textbuf.StringUint(cursor))
		if err != nil {
			return rpc.StoredRoute{}, offerFetchUnresolved, err
		}
		if status != statusDone {
			return rpc.StoredRoute{}, offerFetchUnresolved, nil
		}
		var page ribevents.ReplayPage
		if err := json.Unmarshal(data, &page); err != nil {
			return rpc.StoredRoute{}, offerFetchUnresolved, err
		}
		for _, route := range page.Routes {
			if route.Withdraw {
				continue
			}
			routeFam, known := family.LookupFamily(route.Family)
			if !known {
				continue
			}
			if routeFam != fam {
				continue
			}
			if route.SourceOwner != cand.source.owner {
				continue
			}
			if route.SourceConnectionID != cand.source.connectionID {
				continue
			}
			if route.SourceReceipt != cand.entry.sourceReceipt {
				continue
			}
			if route.SourcePolicyEpoch != cand.entry.sourcePolicyEpoch {
				continue
			}
			if route.MsgID != cand.entry.msgID {
				continue
			}
			if route.PathID != cand.key.pathID {
				continue
			}
			native, err := storedKey(route, cand.key.addPath)
			if err != nil {
				continue
			}
			native.addPath = cand.key.addPath
			if !rsKeyMatchesOffer(native, offer) {
				continue
			}
			return route, offerFetchFound, nil
		}
		if !page.More {
			return rpc.StoredRoute{}, offerFetchIneligible, nil
		}
		if page.LastIndex <= cursor {
			return rpc.StoredRoute{}, offerFetchUnresolved, nil
		}
		cursor = page.LastIndex
	}
	return rpc.StoredRoute{}, offerFetchUnresolved, nil
}

func (rs *routeServer) fetchRSOfferRoute(ctx context.Context, destination, receiveGate, flowSpecGate string, fam family.Family, offer rsOfferKey, cand *rsOfferCandidate) (rpc.StoredRoute, offerFetchOutcome, error) {
	if ribevents.IsFlowSpec(fam) {
		return rs.fetchRSOfferFlowSpec(ctx, flowSpecGate, fam, offer, cand)
	}
	if isRSSimplePrefixFamily(fam) {
		return rs.fetchRSOfferSimplePrefix(ctx, destination, receiveGate, fam, offer, cand)
	}
	return rs.fetchRSOfferComplex(ctx, destination, fam, offer, cand)
}

// handleCurrentExportOffer answers ze-plugin-callback:current-export-offer on
// its independent SDK worker. It revalidates destination grant, role/owner
// exclusions, stored-route membership (including ADD-PATH presence and PathID
// zero), and current receive-store eligibility without awaiting any physical
// write or holding locks across RPCs. Safe for concurrent use.
func (rs *routeServer) handleCurrentExportOffer(ctx context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rs.stopping.Load() {
		return rsExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
	}
	destAddr, err := netip.ParseAddr(input.Destination)
	if err != nil {
		return nil, err
	}
	if input.DestinationOwner == 0 {
		return nil, errors.New("route-server current-export-offer destination owner is zero")
	}
	if input.DestinationSession == 0 {
		return nil, errors.New("route-server current-export-offer destination session is zero")
	}
	if len(input.KeyNLRI) == 0 {
		return nil, errors.New("route-server current-export-offer key is empty")
	}
	if input.StaleLevel > rsOfferStaleMax {
		return nil, errors.New("route-server current-export-offer stale-level is out of range")
	}
	fam, known := family.LookupFamily(input.Family)
	if !known {
		return nil, errors.New("route-server current-export-offer names an unknown family")
	}
	excluded := parseRSOfferExclusion(input.ExcludedOwner)
	if excluded.roleExcluded {
		return rsExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
	}
	if excluded.matches(input.DestinationOwner, destAddr) {
		return rsExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
	}

	done := make(chan struct{})
	workCtx, admitted := rs.outputs.begin(ctx, done)
	if !admitted {
		return nil, errors.New("route-server current-export-offer enrollment is stopped")
	}
	defer rs.outputs.finish(done)

	destTarget := rpc.ForwardTarget{
		Destination:        destAddr.String(),
		DestinationOwner:   input.DestinationOwner,
		DestinationSession: input.DestinationSession,
	}
	if rs.offerDestinationHasUnknownOutput(destTarget) {
		return rsExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
	}

	rs.withdrawalMu.Lock()
	rs.mu.RLock()
	destSnap, destStatus := rs.rsOfferDestLocked(destAddr, input.DestinationOwner, input.DestinationSession, fam)
	if destStatus != rpc.CurrentExportOfferOffered {
		rs.mu.RUnlock()
		rs.withdrawalMu.Unlock()
		return rsExportOfferStatus(&input, destStatus), nil
	}
	offerKey, keyErr := decodeRSOfferKey(fam, input.KeyNLRI, destSnap.caps)
	if keyErr != nil {
		rs.mu.RUnlock()
		rs.withdrawalMu.Unlock()
		return nil, keyErr
	}
	candidates := rs.collectRSOfferCandidatesLocked(input.DestinationOwner, fam, offerKey, excluded, input.StaleLevel)
	receiveGate := rs.receiveGate
	flowSpecGate := rs.flowSpecGate
	rs.mu.RUnlock()
	rs.withdrawalMu.Unlock()

	if len(candidates) == 0 {
		return rsExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
	}

	for i := range candidates {
		cand := &candidates[i]
		if err := workCtx.Err(); err != nil {
			return nil, err
		}
		if cand.inFlux {
			return rsExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		}
		stored, outcome, fetchErr := rs.fetchRSOfferRoute(workCtx, input.Destination, receiveGate, flowSpecGate, fam, offerKey, cand)
		if fetchErr != nil {
			return nil, fetchErr
		}
		switch outcome {
		case offerFetchIneligible:
			continue
		case offerFetchUnresolved:
			return rsExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		case offerFetchFound:
		case offerFetchUnspecified:
			return rsExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		default:
			panic("BUG: rs: unknown offer fetch outcome")
		}

		if err := workCtx.Err(); err != nil {
			return nil, err
		}

		rs.withdrawalMu.Lock()
		rs.mu.RLock()
		recheck := rs.revalidateRSOfferLocked(destAddr, &input, fam, destSnap, cand)
		rs.mu.RUnlock()
		rs.withdrawalMu.Unlock()

		switch recheck {
		case offerRecheckCurrent:
			revision := cand.entry.msgID
			if revision == 0 {
				revision = max(cand.invRev, 1)
			}
			expiresMS := input.DeadlineMS
			if deadline, ok := workCtx.Deadline(); ok {
				if ms := deadline.UnixMilli(); ms < expiresMS || expiresMS == 0 {
					expiresMS = ms
				}
			}
			if expiresMS < 0 {
				expiresMS = 0
			}
			out := rsExportOfferStatus(&input, rpc.CurrentExportOfferOffered)
			out.Revision = revision
			out.Offer = &rpc.CurrentExportOfferPayload{
				SourceReceipt: cand.entry.sourceReceipt,
				SourceAddPath: cand.key.addPath,
				Retained:      cand.retained,
				StaleLevel:    input.StaleLevel,
				ExpiresMS:     expiresMS,
				Route:         stored,
			}
			return out, nil
		case offerRecheckDestGone:
			return rsExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
		case offerRecheckSourceGone:
			continue
		case offerRecheckUnresolved, offerRecheckUnspecified:
			return rsExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		default:
			panic("BUG: rs: unknown offer recheck outcome")
		}
	}

	return rsExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
}
