// Design: docs/architecture/plugin/rib-storage-design.md -- current stored-route admission.
// Related: reflect.go -- original receive progress; actor.go -- the single relay request.
package rr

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

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/sourcepolicy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// admitStoredRoute judges exactly one current original row. A true answer admits
// no output: the caller MUST pass the route to enrollStoredRoutes, with the other
// routes of its page, before it may dispatch any.
// The loop is bounded by the caller's finite replay/validation deadline. A
// projection race retries only its read, before any output has been admitted.
// An eligibility read that did not give a verdict is an *eligibilityReadError.
func (rr *routeReflector) admitStoredRoute(ctx context.Context, route rpc.StoredRoute) (bool, error) {
	if _, bounded := ctx.Deadline(); !bounded {
		return false, errors.New("bgp-rr: current route admission requires a finite deadline")
	}
	source, err := newPeerIdentity(route.SourcePeer, route.SourceOwner, route.SourceConnectionID)
	if err != nil {
		return false, err
	}
	key, info, validation, err := storedInventory(route)
	if err != nil {
		return false, err
	}
	rr.mu.RLock()
	state := rr.peers[source]
	rr.mu.RUnlock()
	if state == nil {
		return false, nil
	}
	if removesPath(&route) {
		return true, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return false, &eligibilityReadError{cause: err}
		}
		rr.withdrawalMu.Lock()
		rr.mu.RLock()
		revision, afterMsgID := state.inventoryRevision, state.progressFloorLocked()
		rr.mu.RUnlock()
		member := rr.storedMemberLocked(route)
		rr.withdrawalMu.Unlock()
		if !route.Withdraw {
			verdict, err := rr.storedRouteEligibility(ctx, validation, route, afterMsgID, member)
			if err != nil {
				return false, &eligibilityReadError{cause: err}
			}
			switch verdict {
			case storedEligibilityRejected:
				return false, nil
			case storedEligibilityPending:
				if err := waitStoredEligibility(ctx); err != nil {
					return false, &eligibilityReadError{cause: err}
				}
				continue
			case storedEligibilityAccepted:
			case storedEligibilityUnspecified:
				return false, errors.New("bgp-rr: current eligibility has no verdict")
			default:
				return false, errors.New("bgp-rr: current eligibility has an unknown verdict")
			}
		}
		if err := rr.retainSource(ctx, source); err != nil {
			return false, err
		}
		if !member {
			if route.Withdraw {
				return false, nil
			}
			if err := rr.acquireSourceLease(ctx, source, route.SourceReceipt); err != nil {
				return false, err
			}
		}
		state.leaseMu.Lock()
		rr.mu.RLock()
		current := rr.peers[source] == state
		live, leased, receipt := state.Up, state.Leased, state.SourceReceipt
		rr.mu.RUnlock()
		if !current {
			state.leaseMu.Unlock()
			return false, nil
		}
		rr.withdrawalMu.Lock()
		if revision != state.inventoryRevision {
			rr.withdrawalMu.Unlock()
			state.leaseMu.Unlock()
			if err := waitStoredEligibility(ctx); err != nil {
				return false, &eligibilityReadError{cause: err}
			}
			continue
		}
		member = rr.storedMemberLocked(route)
		if !member {
			if !live {
				rr.withdrawalMu.Unlock()
				state.leaseMu.Unlock()
				return false, nil
			}
			if route.Withdraw {
				rr.withdrawalMu.Unlock()
				state.leaseMu.Unlock()
				return false, nil
			}
			rr.putWithdrawalLocked(route.SourcePeer, key, info)
			member = rr.storedMemberLocked(route)
		}
		if member {
			if !leased {
				rr.withdrawalMu.Unlock()
				state.leaseMu.Unlock()
				return false, errors.New("bgp-rr: stored membership has no process-owned source lease")
			}
			if receipt != route.SourceReceipt {
				rr.withdrawalMu.Unlock()
				state.leaseMu.Unlock()
				return false, errors.New("bgp-rr: stored membership names a different source receipt")
			}
		}
		rr.withdrawalMu.Unlock()
		state.leaseMu.Unlock()
		return member, nil
	}
}

// enrollStoredRoutes returns those of the judged routes that are still exact rows of
// the inventory, and enters the forward gate once for each source among them, so the
// departure of any of these sources waits for the page. The caller MUST leave the gate,
// with each returned entry, after the complete target request has joined. With no route
// left it enters nothing, and there is nothing to leave.
//
// It checks and enters under withdrawalMu, the lock that seals a row (cleanupSource,
// handleStateDown). So a route of a sealed or removed row is never sent, and the
// output of every other one is inside the gate before the row can be sealed. The
// withdrawal of a removed path needs no row (removesPath).
func (rr *routeReflector) enrollStoredRoutes(judged []rpc.StoredRoute) ([]rpc.StoredRoute, []forwardEntry) {
	rr.withdrawalMu.Lock()
	defer rr.withdrawalMu.Unlock()
	current := judged[:0]
	for i := range judged {
		route := &judged[i]
		if removesPath(route) {
			current = append(current, *route)
			continue
		}
		if rr.storedMemberLocked(*route) {
			current = append(current, *route)
		}
	}
	var entered []forwardEntry
	for i := range current {
		owner := current[i].SourceOwner
		if slices.ContainsFunc(entered, func(entry forwardEntry) bool { return entry.owner == owner }) {
			continue
		}
		entered = append(entered, rr.forwards.enter(owner))
	}
	return current, entered
}

// storedRouteEligibility checks whether a non-withdrawal stored route is still
// eligible to relay. Mandatory FlowSpec always queries the selecting-RIB gate.
// When no receive-store eligibility gate has been announced, an exact route
// already held in local live inventory needs no remote eligibility round-trip.
//
// The relay of a validation change of such a route needs none either, and MUST go out
// whatever the verdict is. The engine reads the verdict itself (forwardUpdateValidated in
// the reactor), and a route that is no longer eligible becomes a withdrawal toward a
// client that was sent it. A replay page has no such mark, so it leaves the route out.
func (rr *routeReflector) storedRouteEligibility(ctx context.Context, validation ribevents.ValidationRoute, route rpc.StoredRoute, afterMsgID uint64, member bool) (storedEligibility, error) {
	if ribevents.IsFlowSpec(validation.Family) {
		return currentStoredFlowSpec(ctx, validation, route, afterMsgID)
	}
	if member {
		if route.ValidationChange {
			return storedEligibilityAccepted, nil
		}
		if rr.currentReceiveGate() == "" {
			return storedEligibilityAccepted, nil
		}
	}
	return rr.currentStoredRoute(ctx, validation, route.MsgID, afterMsgID)
}

// waitStoredEligibility bounds projection catch-up polling by the existing
// replay convergence interval and caller deadline. It never retries output.
func waitStoredEligibility(ctx context.Context) error {
	timer := time.NewTimer(replayConvergenceDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

const (
	rrOfferPluginName     = "bgp-rr"
	rrOfferStaleMax       = 3
	rrOfferLLGRStale      = 2
	rrOfferPendingRetries = 4
	rrOfferReplayPagesMax = 64
)

type rrOfferFetchOutcome uint8

const (
	rrOfferFetchUnspecified rrOfferFetchOutcome = iota
	rrOfferFetchFound
	rrOfferFetchIneligible
	rrOfferFetchUnresolved
)

type rrOfferRecheckOutcome uint8

const (
	rrOfferRecheckUnspecified rrOfferRecheckOutcome = iota
	rrOfferRecheckCurrent
	rrOfferRecheckDestGone
	rrOfferRecheckSourceGone
	rrOfferRecheckUnresolved
)

type rrOfferExclusion struct {
	roleExcluded bool
	owner        uint64
	hasOwner     bool
	addr         netip.Addr
	hasAddr      bool
}

type rrOfferKey struct {
	fam       family.Family
	prefix    netip.Prefix
	nativeKey string
	bareHex   string
	bareRaw   []byte
	pathID    uint32
	addPath   bool
}

type rrOfferCandidate struct {
	source    peerIdentity
	actor     *peerState
	key       withdrawalKey
	info      withdrawalInfo
	live      bool
	retained  bool
	inFlux    bool
	invRev    uint64
	processed uint64
}

type rrOfferDestSnapshot struct {
	actor     *peerState
	replayGen uint64
	isClient  bool
	caps      map[string]bool
}

func (e rrOfferExclusion) matches(owner uint64, addr netip.Addr) bool {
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

func parseRROfferExclusion(raw string) rrOfferExclusion {
	if raw == "" {
		return rrOfferExclusion{}
	}
	if raw == rrOfferPluginName {
		return rrOfferExclusion{roleExcluded: true}
	}
	if id, err := strconv.ParseUint(raw, 10, 64); err == nil {
		if id != 0 {
			return rrOfferExclusion{owner: id, hasOwner: true}
		}
	}
	if addr, err := netip.ParseAddr(raw); err == nil {
		return rrOfferExclusion{addr: addr, hasAddr: true}
	}
	return rrOfferExclusion{}
}

func rrExportOfferStatus(input *rpc.CurrentExportOfferInput, status rpc.CurrentExportOfferStatus) *rpc.CurrentExportOfferOutput {
	return &rpc.CurrentExportOfferOutput{
		NetworkInstance:    normalizeRRInstance(input.NetworkInstance),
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

func isRRSimplePrefixFamily(fam family.Family) bool {
	if isUnicast(fam) {
		return true
	}
	if fam == family.IPv4Multicast {
		return true
	}
	return fam == family.IPv6Multicast
}

func parseRROfferBareNLRI(fam family.Family, raw []byte) (rrOfferKey, bool) {
	if len(raw) == 0 {
		return rrOfferKey{}, false
	}
	withdraw := false
	parsed := raw
	walk := nlrisplit.Get(fam)
	if walk == nil {
		return rrOfferKey{}, false
	}
	count, err := walk(parsed, false, nil)
	if err != nil {
		count = 0
	}
	if count != 1 {
		if !nlrisplit.CarriesCompatibility(fam) {
			return rrOfferKey{}, false
		}
		wWalk := nlrisplit.GetWithdraw(fam)
		if wWalk == nil {
			return rrOfferKey{}, false
		}
		wCount, wErr := wWalk(parsed, false, nil)
		if wErr == nil && wCount == 1 {
			withdraw = true
		} else {
			buf := make([]byte, len(raw)+3)
			n, kErr := nlrisplit.WithdrawalNLRIFromKey(fam, raw, buf)
			if kErr != nil {
				return rrOfferKey{}, false
			}
			wCount, wErr = wWalk(buf[:n], false, nil)
			if wErr != nil {
				return rrOfferKey{}, false
			}
			if wCount != 1 {
				return rrOfferKey{}, false
			}
			parsed = buf[:n]
			withdraw = true
		}
	}
	key := rrOfferKey{
		fam:     fam,
		bareRaw: bytes.Clone(raw),
		bareHex: hex.EncodeToString(raw),
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	native, err := nlrisplit.GetPrefixKey(fam)(parsed, scratch[:], withdraw)
	if err != nil {
		return rrOfferKey{}, false
	}
	key.nativeKey = string(native)
	if isRRSimplePrefixFamily(fam) || nlrisplit.KeysByCIDR(fam) {
		cidr := parsed
		if nlrisplit.KeysByCIDR(fam) {
			cidr, err = nlrisplit.RouteCIDR(fam, parsed, scratch[:], withdraw)
			if err != nil {
				return rrOfferKey{}, false
			}
		}
		prefix, ok := nlri.WirePrefixToKey(cidr, fam)
		if !ok {
			return rrOfferKey{}, false
		}
		key.prefix = prefix
	}
	return key, true
}

func decodeRROfferKey(fam family.Family, raw []byte, destCaps map[string]bool) (rrOfferKey, error) {
	bareKey, bareOK := parseRROfferBareNLRI(fam, raw)
	var apKey rrOfferKey
	apOK := false
	if len(raw) > 4 {
		if parsed, ok := parseRROfferBareNLRI(fam, raw[4:]); ok {
			parsed.addPath = true
			parsed.pathID = binary.BigEndian.Uint32(raw[:4])
			apKey = parsed
			apOK = true
		}
	}
	if !bareOK && !apOK {
		return rrOfferKey{}, errors.New("bgp-rr: current-export-offer key is not a valid single native NLRI")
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

func rrInfoMatchesOffer(info withdrawalInfo, offer rrOfferKey) (bool, error) {
	if info.Family != offer.fam {
		return false, nil
	}
	if info.AddPath != offer.addPath {
		return false, nil
	}
	if info.PathID != offer.pathID {
		return false, nil
	}
	if strings.EqualFold(info.NativeHex, offer.bareHex) {
		return true, nil
	}
	if info.NativeHex == "" {
		return false, nil
	}
	raw, err := hex.DecodeString(info.NativeHex)
	if err != nil {
		return false, err
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	native, err := nlrisplit.GetPrefixKey(info.Family)(raw, scratch[:], false)
	if err != nil {
		return false, err
	}
	return string(native) == offer.nativeKey, nil
}

func compareRROfferCandidate(a, b rrOfferCandidate) int {
	if a.live != b.live {
		if a.live {
			return -1
		}
		return 1
	}
	if a.info.MsgID != b.info.MsgID {
		if a.info.MsgID > b.info.MsgID {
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
	if a.source.connection != b.source.connection {
		if a.source.connection > b.source.connection {
			return -1
		}
		return 1
	}
	return 0
}

func (rr *routeReflector) rrOfferDestLocked(destAddr netip.Addr, destOwner, destSession uint64, fam family.Family) (rrOfferDestSnapshot, rpc.CurrentExportOfferStatus) {
	for id, state := range rr.peers {
		if id.owner != destOwner {
			continue
		}
		if state.DestinationSession != destSession {
			continue
		}
		if id.address != destAddr {
			return rrOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if !state.Up {
			return rrOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if state.DownSeen {
			return rrOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if !state.Internal {
			return rrOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if state.UpdateSendDenied {
			return rrOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
		}
		if state.Families != nil {
			if !state.Families[fam] {
				return rrOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
			}
		}
		// Only a replay that is due or running leaves the answer open. A replay that
		// failed is not reported, and MUST NOT refuse the offers of the rest of the
		// session.
		if state.replayStarting {
			return rrOfferDestSnapshot{}, rpc.CurrentExportOfferUnresolved
		}
		if state.replayCalls > 0 {
			return rrOfferDestSnapshot{}, rpc.CurrentExportOfferUnresolved
		}
		return rrOfferDestSnapshot{
			actor:     state,
			replayGen: state.ReplayGen,
			isClient:  state.RRClient,
			caps:      state.Capabilities,
		}, rpc.CurrentExportOfferOffered
	}
	return rrOfferDestSnapshot{}, rpc.CurrentExportOfferAbsent
}

func (rr *routeReflector) rrSourcePolicyStateLocked(source peerIdentity, epoch uint64) (excluded, inFlux bool) {
	txn := rr.sourcePolicy[source.owner]
	if txn == nil {
		return false, false
	}
	if txn.actor != source {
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
		panic("BUG: rr: unknown sourcepolicy stage")
	}
}

func (rr *routeReflector) classifyRROfferEntryLocked(source peerIdentity, actor *peerState, info withdrawalInfo, destClient bool, staleLevel uint8) (live, retained, inFlux, eligible bool) {
	if actor == nil {
		return false, false, false, false
	}
	if info.Closing {
		return false, false, false, false
	}
	// RFC 4456 Section 6: "If the route is received from a non-client peer,
	// reflect to all clients only."
	if actor.Internal && !actor.RRClient && !destClient {
		return false, false, false, false
	}
	if !actor.Leased {
		return false, false, false, false
	}
	if info.SourceReceipt == 0 {
		return false, false, false, false
	}
	if actor.SourceReceipt != info.SourceReceipt {
		return false, false, false, false
	}
	policyExcluded, policyFlux := rr.rrSourcePolicyStateLocked(source, info.SourcePolicyEpoch)
	if policyExcluded {
		return false, false, false, false
	}
	live = actor.Up && !actor.DownSeen && !info.Retained
	retained = !live && info.Retained
	if actor.RetainPending {
		inFlux = true
	}
	if !live && !retained && !inFlux {
		return false, false, false, false
	}
	// RFC 9494 Section 4.3: routes carrying NO_LLGR MUST NOT be retained as LLGR stale.
	if retained && info.NoLLGR && staleLevel >= rrOfferLLGRStale {
		return false, false, false, false
	}
	if policyFlux {
		inFlux = true
	}
	return live, retained, inFlux, true
}

func (rr *routeReflector) lookupRROfferEntryLocked(source peerIdentity, offer rrOfferKey) (withdrawalKey, withdrawalInfo, bool) {
	addr := source.address.String()
	entries := rr.withdrawals[addr]
	if len(entries) == 0 {
		return withdrawalKey{}, withdrawalInfo{}, false
	}
	if rr.addressTracked[addr] == len(entries) && !nlrisplit.CarriesCompatibility(offer.fam) {
		nk := nativeLookupKey{
			address:    addr,
			owner:      source.owner,
			connection: source.connection,
			fam:        offer.fam,
			pathID:     offer.pathID,
			nativeHex:  strings.ToLower(offer.bareHex),
		}
		if wKey, ok := rr.nativeIndex[nk]; ok {
			if info, present := entries[wKey]; present {
				if info.AddPath == offer.addPath {
					return wKey, info, true
				}
			}
		}
		return withdrawalKey{}, withdrawalInfo{}, false
	}
	for wKey, info := range entries {
		if wKey.owner != source.owner {
			continue
		}
		if wKey.connection != source.connection {
			continue
		}
		matched, matchErr := rrInfoMatchesOffer(info, offer)
		if matchErr != nil {
			continue
		}
		if matched {
			return wKey, info, true
		}
	}
	return withdrawalKey{}, withdrawalInfo{}, false
}

func (rr *routeReflector) collectRROfferCandidatesLocked(destOwner uint64, destClient bool, offer rrOfferKey, excluded rrOfferExclusion, staleLevel uint8) []rrOfferCandidate {
	var candidates []rrOfferCandidate
	for sourceID, actor := range rr.peers {
		if sourceID.owner == destOwner {
			continue
		}
		if excluded.matches(sourceID.owner, sourceID.address) {
			continue
		}
		wKey, info, found := rr.lookupRROfferEntryLocked(sourceID, offer)
		if !found {
			continue
		}
		live, retained, inFlux, ok := rr.classifyRROfferEntryLocked(sourceID, actor, info, destClient, staleLevel)
		if !ok {
			continue
		}
		candidates = append(candidates, rrOfferCandidate{
			source:    sourceID,
			actor:     actor,
			key:       wKey,
			info:      info,
			live:      live,
			retained:  retained,
			inFlux:    inFlux,
			invRev:    actor.inventoryRevision,
			processed: actor.progressFloorLocked(),
		})
	}
	slices.SortFunc(candidates, compareRROfferCandidate)
	return candidates
}

func (rr *routeReflector) revalidateRROfferLocked(destAddr netip.Addr, input *rpc.CurrentExportOfferInput, fam family.Family, dest rrOfferDestSnapshot, cand *rrOfferCandidate) rrOfferRecheckOutcome {
	nowDest, destStatus := rr.rrOfferDestLocked(destAddr, input.DestinationOwner, input.DestinationSession, fam)
	if destStatus == rpc.CurrentExportOfferUnresolved {
		return rrOfferRecheckUnresolved
	}
	if destStatus != rpc.CurrentExportOfferOffered {
		return rrOfferRecheckDestGone
	}
	if nowDest.actor != dest.actor {
		return rrOfferRecheckDestGone
	}
	if nowDest.replayGen != dest.replayGen {
		return rrOfferRecheckDestGone
	}
	actor := rr.peers[cand.source]
	if actor != cand.actor {
		return rrOfferRecheckSourceGone
	}
	entries := rr.withdrawals[cand.source.address.String()]
	nowInfo, present := entries[cand.key]
	if !present {
		return rrOfferRecheckSourceGone
	}
	live, retained, inFlux, ok := rr.classifyRROfferEntryLocked(cand.source, actor, nowInfo, nowDest.isClient, input.StaleLevel)
	if !ok {
		return rrOfferRecheckSourceGone
	}
	if inFlux {
		return rrOfferRecheckUnresolved
	}
	if nowInfo.MsgID != cand.info.MsgID {
		return rrOfferRecheckUnresolved
	}
	if nowInfo.SourceReceipt != cand.info.SourceReceipt {
		return rrOfferRecheckUnresolved
	}
	if nowInfo.SourcePolicyEpoch != cand.info.SourcePolicyEpoch {
		return rrOfferRecheckUnresolved
	}
	if live != cand.live {
		return rrOfferRecheckUnresolved
	}
	if retained != cand.retained {
		return rrOfferRecheckUnresolved
	}
	return rrOfferRecheckCurrent
}

func (rr *routeReflector) checkRROfferEligibility(ctx context.Context, query ribevents.ValidationRoute, msgID, afterMsgID uint64) (rrOfferFetchOutcome, error) {
	for attempt := range rrOfferPendingRetries + 1 {
		if err := ctx.Err(); err != nil {
			return rrOfferFetchUnresolved, err
		}
		verdict, err := rr.currentStoredRoute(ctx, query, msgID, afterMsgID)
		if err != nil {
			return rrOfferFetchUnresolved, err
		}
		switch verdict {
		case storedEligibilityAccepted:
			return rrOfferFetchFound, nil
		case storedEligibilityRejected:
			return rrOfferFetchIneligible, nil
		case storedEligibilityPending:
			if attempt == rrOfferPendingRetries {
				return rrOfferFetchUnresolved, nil
			}
			if err := waitStoredEligibility(ctx); err != nil {
				return rrOfferFetchUnresolved, err
			}
		case storedEligibilityUnspecified:
			return rrOfferFetchUnresolved, nil
		default:
			panic("BUG: rr: unknown stored eligibility verdict")
		}
	}
	return rrOfferFetchUnresolved, nil
}

func (rr *routeReflector) fetchRROfferFlowSpec(ctx context.Context, fam family.Family, offer rrOfferKey, cand *rrOfferCandidate) (rpc.StoredRoute, rrOfferFetchOutcome, error) {
	query := ribevents.ValidationRoute{
		Peer:         cand.source.address,
		PeerOwner:    cand.source.owner,
		ConnectionID: cand.source.connection,
		Family:       fam,
		PathID:       cand.info.PathID,
		NLRI:         string(offer.bareRaw),
	}
	req := ribevents.FlowSpecRequest{Queries: []ribevents.FlowSpecQuery{{
		Operation:  ribevents.FlowSpecPathOf,
		Route:      query,
		MsgID:      cand.info.MsgID,
		AfterMsgID: cand.processed,
	}}}
	for attempt := range rrOfferPendingRetries + 1 {
		if err := ctx.Err(); err != nil {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
		}
		var answer ribevents.FlowSpecAnswer
		if rr.dispatchCommandHook != nil {
			payload, err := json.Marshal(req)
			if err != nil {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
			}
			status, data, err := rr.dispatchCommand(ctx, "request bgp rib flowspec-gate", string(payload))
			if err != nil {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
			}
			if status != statusDone {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
			}
			if err := json.Unmarshal(data, &answer); err != nil {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
			}
		} else {
			var err error
			answer, err = ribevents.LookupFlowSpecRequest(ctx, req)
			if err != nil {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
			}
		}
		if answer.Pending {
			if len(answer.Results) != 0 {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
			}
			if len(answer.Routes) != 0 {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
			}
			if attempt == rrOfferPendingRetries {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
			}
			if err := waitStoredEligibility(ctx); err != nil {
				return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
			}
			continue
		}
		if len(answer.Results) != 1 {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
		}
		res := answer.Results[0]
		if !res.Verdict {
			return rpc.StoredRoute{}, rrOfferFetchIneligible, nil
		}
		if res.Path.MsgID != cand.info.MsgID {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
		}
		if res.Path.SourceReceipt != cand.info.SourceReceipt {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
		}
		if res.Path.SourcePolicyEpoch != cand.info.SourcePolicyEpoch {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
		}
		return rpc.StoredRoute{
			SourcePeer:         cand.source.address.String(),
			SourceOwner:        cand.source.owner,
			SourceConnectionID: cand.source.connection,
			SourceReceipt:      cand.info.SourceReceipt,
			SourcePolicyEpoch:  cand.info.SourcePolicyEpoch,
			Family:             fam.String(),
			PathID:             cand.info.PathID,
			NLRI:               offer.bareRaw,
			NLRIFraming:        rpc.NLRIFramingPrefixOnly,
			Attr:               res.Path.Attributes,
			MsgID:              cand.info.MsgID,
		}, rrOfferFetchFound, nil
	}
	return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
}

func (rr *routeReflector) fetchRROfferSimplePrefix(ctx context.Context, destination, receiveGate string, fam family.Family, offer rrOfferKey, cand *rrOfferCandidate) (rpc.StoredRoute, rrOfferFetchOutcome, error) {
	if rr.dispatchCommandHook == nil && rr.plugin == nil {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	if receiveGate != "" {
		query := ribevents.ValidationRoute{
			Peer:         cand.source.address,
			PeerOwner:    cand.source.owner,
			ConnectionID: cand.source.connection,
			Family:       fam,
			Prefix:       offer.prefix,
			PathID:       cand.info.PathID,
		}
		outcome, err := rr.checkRROfferEligibility(ctx, query, cand.info.MsgID, cand.processed)
		if err != nil {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
		}
		if outcome != rrOfferFetchFound {
			return rpc.StoredRoute{}, outcome, nil
		}
	}
	status, data, err := rr.dispatchCommand(ctx, ribevents.ReplayPathCommand,
		destination,
		cand.source.address.String(),
		fam.String(),
		offer.prefix.String(),
		textbuf.StringUint(uint64(cand.info.PathID)),
		textbuf.StringUint(cand.source.owner),
		textbuf.StringUint(cand.source.connection),
	)
	if err != nil {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
	}
	if status != statusDone {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	var page ribevents.ReplayPage
	if err := json.Unmarshal(data, &page); err != nil {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
	}
	if len(page.Routes) == 0 {
		return rpc.StoredRoute{}, rrOfferFetchIneligible, nil
	}
	stored := page.Routes[0]
	if stored.Withdraw {
		return rpc.StoredRoute{}, rrOfferFetchIneligible, nil
	}
	if stored.SourceOwner != cand.source.owner {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	if stored.SourceConnectionID != cand.source.connection {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	if stored.SourceReceipt != cand.info.SourceReceipt {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	if stored.SourcePolicyEpoch != cand.info.SourcePolicyEpoch {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	if stored.MsgID != cand.info.MsgID {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	storedFam, known := family.LookupFamily(stored.Family)
	if !known {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, errors.New("bgp-rr: receive store returned an unknown family")
	}
	if storedFam != fam {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	if len(stored.NLRI) == 0 {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	stored.PathID = cand.info.PathID
	return stored, rrOfferFetchFound, nil
}

func (rr *routeReflector) fetchRROfferComplex(ctx context.Context, destination string, fam family.Family, offer rrOfferKey, cand *rrOfferCandidate) (rpc.StoredRoute, rrOfferFetchOutcome, error) {
	if rr.dispatchCommandHook == nil && rr.plugin == nil {
		return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
	}
	var cursor uint64
	for range rrOfferReplayPagesMax {
		if err := ctx.Err(); err != nil {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
		}
		status, data, err := rr.dispatchCommand(ctx, ribevents.ReplayRoutesCommand, destination, textbuf.StringUint(cursor))
		if err != nil {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
		}
		if status != statusDone {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
		}
		var page ribevents.ReplayPage
		if err := json.Unmarshal(data, &page); err != nil {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, err
		}
		for i := range page.Routes {
			route := &page.Routes[i]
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
			if route.SourceConnectionID != cand.source.connection {
				continue
			}
			if route.SourceReceipt != cand.info.SourceReceipt {
				continue
			}
			if route.SourcePolicyEpoch != cand.info.SourcePolicyEpoch {
				continue
			}
			if route.MsgID != cand.info.MsgID {
				continue
			}
			if route.PathID != cand.info.PathID {
				continue
			}
			_, info, _, err := storedInventory(*route)
			if err != nil {
				continue
			}
			info.AddPath = cand.info.AddPath
			matched, matchErr := rrInfoMatchesOffer(info, offer)
			if matchErr != nil {
				continue
			}
			if !matched {
				continue
			}
			return *route, rrOfferFetchFound, nil
		}
		if !page.More {
			return rpc.StoredRoute{}, rrOfferFetchIneligible, nil
		}
		if page.LastIndex <= cursor {
			return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
		}
		cursor = page.LastIndex
	}
	return rpc.StoredRoute{}, rrOfferFetchUnresolved, nil
}

func (rr *routeReflector) fetchRROfferRoute(ctx context.Context, destination, receiveGate string, fam family.Family, offer rrOfferKey, cand *rrOfferCandidate) (rpc.StoredRoute, rrOfferFetchOutcome, error) {
	if ribevents.IsFlowSpec(fam) {
		return rr.fetchRROfferFlowSpec(ctx, fam, offer, cand)
	}
	if isRRSimplePrefixFamily(fam) {
		return rr.fetchRROfferSimplePrefix(ctx, destination, receiveGate, fam, offer, cand)
	}
	return rr.fetchRROfferComplex(ctx, destination, fam, offer, cand)
}

// handleCurrentExportOffer answers ze-plugin-callback:current-export-offer on
// its independent SDK worker. It revalidates destination grant, RFC 4456
// client/non-client reflection rules, role/owner exclusions, stored-route
// membership (including ADD-PATH presence and PathID zero), and current
// receive-store eligibility without awaiting any physical write or holding
// locks across RPCs. Safe for concurrent use.
func (rr *routeReflector) handleCurrentExportOffer(ctx context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rr.stopping.Load() {
		return rrExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
	}
	destAddr, err := netip.ParseAddr(input.Destination)
	if err != nil {
		return nil, err
	}
	if input.DestinationOwner == 0 {
		return nil, errors.New("bgp-rr: current-export-offer destination owner is zero")
	}
	if input.DestinationSession == 0 {
		return nil, errors.New("bgp-rr: current-export-offer destination session is zero")
	}
	if len(input.KeyNLRI) == 0 {
		return nil, errors.New("bgp-rr: current-export-offer key is empty")
	}
	if input.StaleLevel > rrOfferStaleMax {
		return nil, errors.New("bgp-rr: current-export-offer stale-level is out of range")
	}
	fam, known := family.LookupFamily(input.Family)
	if !known {
		return nil, errors.New("bgp-rr: current-export-offer names an unknown family")
	}
	excluded := parseRROfferExclusion(input.ExcludedOwner)
	if excluded.roleExcluded {
		return rrExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
	}
	if excluded.matches(input.DestinationOwner, destAddr) {
		return rrExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
	}

	done := make(chan struct{})
	workCtx, admitted := rr.replays.begin(ctx, done)
	if !admitted {
		return nil, errors.New("bgp-rr: current-export-offer enrollment is stopped")
	}
	defer rr.replays.finish(done)
	// The answer can name a route of any source.
	entered := rr.forwards.enterAll()
	defer rr.forwards.leave(entered)

	if rr.unsettledWork() != nil {
		return rrExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
	}

	rr.withdrawalMu.Lock()
	rr.mu.RLock()
	destSnap, destStatus := rr.rrOfferDestLocked(destAddr, input.DestinationOwner, input.DestinationSession, fam)
	if destStatus != rpc.CurrentExportOfferOffered {
		rr.mu.RUnlock()
		rr.withdrawalMu.Unlock()
		return rrExportOfferStatus(&input, destStatus), nil
	}
	offerKey, keyErr := decodeRROfferKey(fam, input.KeyNLRI, destSnap.caps)
	if keyErr != nil {
		rr.mu.RUnlock()
		rr.withdrawalMu.Unlock()
		return nil, keyErr
	}
	candidates := rr.collectRROfferCandidatesLocked(input.DestinationOwner, destSnap.isClient, offerKey, excluded, input.StaleLevel)
	receiveGate := rr.receiveGate
	rr.mu.RUnlock()
	rr.withdrawalMu.Unlock()

	if len(candidates) == 0 {
		return rrExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
	}

	for i := range candidates {
		cand := &candidates[i]
		if err := workCtx.Err(); err != nil {
			return nil, err
		}
		if cand.inFlux {
			return rrExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		}
		stored, outcome, fetchErr := rr.fetchRROfferRoute(workCtx, input.Destination, receiveGate, fam, offerKey, cand)
		if fetchErr != nil {
			return nil, fetchErr
		}
		switch outcome {
		case rrOfferFetchIneligible:
			continue
		case rrOfferFetchUnresolved:
			return rrExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		case rrOfferFetchFound:
		case rrOfferFetchUnspecified:
			return rrExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		default:
			panic("BUG: rr: unknown offer fetch outcome")
		}

		if err := workCtx.Err(); err != nil {
			return nil, err
		}

		rr.withdrawalMu.Lock()
		rr.mu.RLock()
		recheck := rr.revalidateRROfferLocked(destAddr, &input, fam, destSnap, cand)
		rr.mu.RUnlock()
		rr.withdrawalMu.Unlock()

		switch recheck {
		case rrOfferRecheckCurrent:
			revision := cand.info.MsgID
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
			out := rrExportOfferStatus(&input, rpc.CurrentExportOfferOffered)
			out.Revision = revision
			out.Offer = &rpc.CurrentExportOfferPayload{
				SourceReceipt: cand.info.SourceReceipt,
				SourceAddPath: cand.info.AddPath,
				Retained:      cand.retained,
				StaleLevel:    input.StaleLevel,
				ExpiresMS:     expiresMS,
				Route:         stored,
			}
			return out, nil
		case rrOfferRecheckDestGone:
			return rrExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
		case rrOfferRecheckSourceGone:
			continue
		case rrOfferRecheckUnresolved, rrOfferRecheckUnspecified:
			return rrExportOfferStatus(&input, rpc.CurrentExportOfferUnresolved), nil
		default:
			panic("BUG: rr: unknown offer recheck outcome")
		}
	}

	return rrExportOfferStatus(&input, rpc.CurrentExportOfferAbsent), nil
}
