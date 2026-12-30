// Design: docs/architecture/plugin/rib-storage-design.md -- exact destination exclusion.
// Related: rib_selected_refresh.go -- the existing ordinary destination worker.
// Related: rib_replay.go -- immutable SENT group encoding for auxiliary replay.
package rib

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	ownerExcludedResendCommand = "clear bgp rib out-excluding-owner"
	ownerExcludedRetryDelay    = time.Second
	allFamiliesScopeLabel      = "all families"
)

// ownerExcludedResend is a parsed, nonzero destination exclusion. Its zero is
// invalid. A zero family is the explicit optional all-family scope; it is not
// permission to choose a destination or bypass the captured UP receipt.
type ownerExcludedResend struct {
	owner  uint64
	family family.Family
}

// excludedDestinationFailure captures one failed destination of an
// owner-excluded resend so buildFailureError can render one operator error
// listing every failed destination and choosing one repair command by
// precedence.
type excludedDestinationFailure struct {
	peer         netip.Addr
	family       family.Family
	cause        error
	fatal        bool
	sessionEnded bool
}

// excludedResendError carries the single operator error for groups (3) and (4)
// alongside the underlying destination causes so errors.Is/errors.As callers
// inspect either.
type excludedResendError struct {
	refusal *opererr.Error
	causes  []error
}

func (e *excludedResendError) Error() string {
	return e.refusal.Error()
}

func (e *excludedResendError) Unwrap() []error {
	out := make([]error, 0, 1+len(e.causes))
	if e.refusal != nil {
		out = append(out, e.refusal)
	}
	return append(out, e.causes...)
}

// excludedSentKey binds one captured prefix label to its native ribOut key for
// non-transactional overtaken-receipt retries inside the same bracket.
type excludedSentKey struct {
	key    ribOutKey
	prefix string
}

// excludedLegacyRow holds one re-read SENT row for a non-transactional retry
// inside an open BoRR/EoRR bracket.
type excludedLegacyRow struct {
	key        excludedSentKey
	route      *Route
	staleLevel uint8
}

// excludedOvertakenError reports that one captured row stayed overtaken by a
// newer write until the command deadline expired, leaving the family bracket
// open with no EoRR.
type excludedOvertakenError struct {
	peer   netip.Addr
	family family.Family
	row    string
	cause  error
}

func (e *excludedOvertakenError) Error() string {
	var tb textbuf.Buffer
	tb.Str("overtaken row ").Str(e.row).Str(" for ").Str(e.peer.String()).Byte(' ').Str(e.family.String()).Str(" did not settle before the command deadline")
	if e.cause != nil {
		tb.Str(" (").Err(e.cause).Byte(')')
	}
	return tb.String()
}

func (e *excludedOvertakenError) Unwrap() []error {
	if e.cause == nil {
		return []error{errReplayReceiptOvertaken}
	}
	return []error{errReplayReceiptOvertaken, e.cause}
}

func ownerExcludedResendRefusal(cause error) error {
	return opererr.Wrap(cause, "The owner-excluded route replay could not complete",
		"Replay must preserve each destination's original owner and live UP receipt",
		fixShowRIBStatus)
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
	if args[0] != kwBoundOwner {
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
		if args[2] != kwBoundFamily {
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
		if multi, ok := errors.AsType[*excludedResendError](err); ok {
			return statusError, result, multi.refusal
		}
		return statusError, result, ownerExcludedResendRefusal(err)
	}
	return statusDone, result, nil
}

// excludedSentReplay is one auxiliary destination's captured control
// observation and the families that its refresh covers. It narrows output only.
// The final engine writer still grants or refuses each captured owner/session
// pair. The routes are read later, once the BoRR of their family left
// (resendExcludedFamily). Snapshot collection MUST hold peerMu and MUST finish
// before any RPC, selected lock or worker join begins.
type excludedSentReplay struct {
	destination replayDestination
	families    []family.Family
}
type excludedSelectedReplay struct {
	destination *selectedDestination
	families    []family.Family
}

var errExcludedNoSnapshot = errors.New("a retained sent route has no immutable attribute snapshot")

func (request *ownerExcludedResend) capture(r *RIBManager) ([]replayDestination, []excludedSentReplay, error) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	var selected []replayDestination
	var sent []excludedSentReplay
	// This operation-local cut is bounded by the existing live peer population.
	for owner, up := range r.peerUp {
		if !up {
			continue
		}
		if owner == 0 {
			return nil, nil, errors.New("a live destination has no original owner")
		}
		if owner == request.owner {
			continue
		}
		meta := r.peerMeta[owner]
		if meta == nil {
			return nil, nil, errors.New("a live destination has no captured control metadata")
		}
		destination := replayDestination{peer: meta.Address, owner: owner, session: meta.refreshSession}
		var families []family.Family
		if !meta.refreshOrdinary {
			for _, covered := range r.refreshFamiliesLocked(destination, request.family, request.owner) {
				families = append(families, covered.family)
			}
			// A live receive-only peer without any retained SENT state or
			// eligible pending desired entry is not an output recipient.
			if len(families) == 0 {
				continue
			}
		}
		if !meta.Address.IsValid() {
			return nil, nil, errors.New("a live destination has no observed address")
		}
		if meta.refreshOwner != owner {
			return nil, nil, errors.New("a live destination has no matching original owner")
		}
		if meta.refreshSession == 0 {
			return nil, nil, errors.New("a live destination has no captured UP receipt")
		}
		if meta.refreshOrdinary {
			selected = append(selected, destination)
			continue
		}
		// Refused here as well as after the BoRR, so that such a row leaves the
		// peer without open markers.
		if !excludedGroupsHoldSnapshots(r.collectGroupedRibOutRoutesForFamily(owner, request.family)) {
			return nil, nil, errExcludedNoSnapshot
		}
		slices.SortFunc(families, resendFamilyOrder)
		sent = append(sent, excludedSentReplay{destination: destination, families: families})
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

// excludedGroupsHoldSnapshots reports whether every group holds the attributes
// that were sent. Without them a command would restate parsed fields only.
func excludedGroupsHoldSnapshots(groups []replayGroup) bool {
	for i := range groups {
		if groups[i].Route.RawAttrs == "" {
			return false
		}
	}
	return true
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
		r.ribOut.RangePeerFamilies(target.owner, func(fam family.Family, routes ribOutFamilyView) bool {
			routes.Range(func(_ ribOutKey, route ribOutEntry) bool {
				if route.configuredForSession(target.session) {
					families[fam] = struct{}{}
					return false
				}
				return true
			})
			return true
		})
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
	selected := make([]excludedSelectedReplay, 0, len(targets))
	for _, target := range targets {
		snapshot, err := request.selected(r, target)
		if err != nil {
			return nil, err
		}
		selected = append(selected, snapshot)
	}
	refreshed, refused := 0, 0
	var failures []excludedDestinationFailure
	// Admit all ordinary workers before joining one, so a held recipient does not
	// prevent unrelated destination workers from making useful progress.
	queueFailures := make([]error, len(selected))
	queueFamilies := make([]family.Family, len(selected))
	for i, snapshot := range selected {
		for _, fam := range snapshot.families {
			if err := ctx.Err(); err != nil {
				if queueFamilies[i] == (family.Family{}) {
					queueFamilies[i] = fam
				}
				queueFailures[i] = errors.Join(queueFailures[i], err)
				break
			}
			destination := snapshot.destination
			if err := r.selectedDispatch.requestRefresh(destination.peer, destination.owner, destination.session, fam); err != nil {
				if queueFamilies[i] == (family.Family{}) {
					queueFamilies[i] = fam
				}
				queueFailures[i] = errors.Join(queueFailures[i], err)
			}
		}
	}
	// A refresh kept for a family that this command sends starts once it ended.
	var held []*refreshBracket
	defer func() { releaseExcludedRefreshes(held) }()
	for _, snapshot := range sent {
		failedFam, err := request.resendExcludedSent(ctx, r, snapshot, &held)
		if err != nil {
			refused++
			failures = append(failures, excludedDestinationFailure{
				peer:         snapshot.destination.peer,
				family:       failedFam,
				cause:        err,
				sessionEnded: isExcludedSessionEnded(err),
			})
		} else {
			refreshed++
		}
	}
	for i, snapshot := range selected {
		err := errors.Join(queueFailures[i], r.selectedDispatch.barrierDestinations(ctx, []*selectedDestination{snapshot.destination}))
		if err != nil {
			refused++
			d := r.selectedDispatch
			d.mu.Lock()
			fatalErr := d.fatal
			failedFam := failedSelectedFamilyLocked(request.family, queueFamilies[i], snapshot)
			d.mu.Unlock()
			fatal := fatalErr != nil && errors.Is(err, fatalErr)
			sessionEnded := false
			if !fatal {
				if isExcludedSessionEnded(err) {
					sessionEnded = true
				} else if !r.currentRefreshSession(snapshot.destination.peer, snapshot.destination.owner, snapshot.destination.session, true) {
					sessionEnded = true
				}
			}
			failures = append(failures, excludedDestinationFailure{
				peer:         snapshot.destination.peer,
				family:       failedFam,
				cause:        err,
				fatal:        fatal,
				sessionEnded: sessionEnded,
			})
		} else if !r.selectedDispatch.negotiatedNone(snapshot.destination, snapshot.families) {
			// A destination that negotiated none of the families was sent
			// nothing and failed nothing, so neither count names it.
			refreshed++
		}
	}
	result := map[string]any{"refreshed-destinations": refreshed, "refused-destinations": refused}
	if len(failures) == 0 {
		return result, nil
	}
	return result, request.buildFailureError(r, failures)
}

func isExcludedSessionEnded(err error) bool {
	if isReplaySessionEnded(err) {
		return true
	}
	_, retired := errors.AsType[*sessionRetiredRefusal](err)
	return retired
}

func failedSelectedFamilyLocked(reqFam, queueFam family.Family, snapshot excludedSelectedReplay) family.Family {
	if reqFam != (family.Family{}) {
		return reqFam
	}
	if queueFam != (family.Family{}) {
		return queueFam
	}
	if snapshot.destination != nil {
		if active := snapshot.destination.refreshActive; active != nil {
			if fam, known := family.LookupFamily(active.input.Family); known {
				return fam
			}
		}
		if len(snapshot.destination.refreshOrder) != 0 {
			return snapshot.destination.refreshOrder[0]
		}
	}
	if len(snapshot.families) != 0 {
		return snapshot.families[0]
	}
	return family.Family{}
}

func singleLineText(s string) string {
	cleaned := strings.ReplaceAll(s, "\r\n", "; ")
	cleaned = strings.ReplaceAll(cleaned, "\n", "; ")
	cleaned = strings.ReplaceAll(cleaned, "\r", "; ")
	return strings.TrimSpace(cleaned)
}

func (request *ownerExcludedResend) buildFailureError(r *RIBManager, failures []excludedDestinationFailure) *excludedResendError {
	scope := allFamiliesScopeLabel
	if request.family != (family.Family{}) {
		scope = request.family.String()
	}
	var problem textbuf.Buffer
	problem.Str("The owner-excluded route replay failed for ").Int(int64(len(failures)))
	if len(failures) == 1 {
		problem.Str(" destination (")
	} else {
		problem.Str(" destinations (")
	}
	problem.Str(scope).Byte(')')

	var why textbuf.Buffer
	causes := make([]error, 0, len(failures))
	hasFatal := false
	var liveFailures []excludedDestinationFailure
	for i, failure := range failures {
		causes = append(causes, failure.cause)
		if failure.fatal {
			hasFatal = true
		}
		if !failure.sessionEnded {
			liveFailures = append(liveFailures, failure)
		}
		if i > 0 {
			why.Byte('\n')
		}
		famText := allFamiliesScopeLabel
		if failure.family != (family.Family{}) {
			famText = failure.family.String()
		}
		why.Str("- ").Str(failure.peer.String()).Str(" (").Str(famText).Str("): ").Str(singleLineText(failure.cause.Error()))
		switch {
		case failure.fatal:
			why.Str("; the dispatcher stopped deciding output for every destination, so no refresh can settle and the bracket was left open with no EoRR (the peer may hold stale routes of this family until they are sent again)")
		case failure.sessionEnded:
			why.Str("; the captured session ended, and the new session's initial advertisement sends this family again")
		case errors.Is(failure.cause, rpc.ErrEndOfRIBNotSent):
			why.Str("; nothing of this family was sent to this peer, and this command does not send it later")
		case errors.Is(failure.cause, errBoRRNotSent):
			why.Str("; nothing of this family was sent to this peer, which keeps the routes it has, and no EoRR follows")
		case errors.Is(failure.cause, errBoRRUnanswered):
			why.Str("; no EoRR follows, and if the BoRR left, the peer may hold stale routes of this family until they are sent again")
		default:
			why.Str("; the bracket was left open with no EoRR, so the peer may hold stale routes of this family until they are sent again")
		}
	}

	var fix string
	switch {
	case hasFatal:
		fix = r.advertiseRepair()
	case len(liveFailures) == 1:
		var fb textbuf.Buffer
		fb.Str("ze clear bgp rib out ").Str(liveFailures[0].peer.String())
		// The family leaf of clear bgp rib out is keyword-only: a bare family
		// after the selector is refused, so the fix types its keyword.
		if liveFailures[0].family != (family.Family{}) {
			fb.Str(" family ").Str(liveFailures[0].family.String())
		}
		fix = fb.String()
	case len(liveFailures) >= 2:
		var fb textbuf.Buffer
		fb.Str("ze ").Str(ownerExcludedResendCommand).Str(" owner ").Uint(request.owner)
		if request.family != (family.Family{}) {
			fb.Str(" family ").Str(request.family.String())
		}
		fix = fb.String()
	default:
		var fb textbuf.Buffer
		fb.Str(fixShowBGPPeerPrefix).Str(failures[0].peer.String())
		fix = fb.String()
	}

	return &excludedResendError{
		refusal: opererr.New(problem.String(), why.String(), fix),
		causes:  causes,
	}
}

func (r *RIBManager) waitExcludedReplayRetry(ctx context.Context) error {
	timer := r.deferClock().NewTimer(ownerExcludedRetryDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C():
		return nil
	}
}

func (r *RIBManager) usesLegacyExcludedHooks(hasMarker bool) bool {
	if r.updateRefuseHook != nil {
		return true
	}
	if r.updateHook != nil {
		return true
	}
	if hasMarker {
		return r.dispatchHook != nil
	}
	return false
}

// sendExcludedReplay sends one bound replay request on target and returns the
// full UpdateRouteOutput so non-transactional callers observe overtaken-receipt
// warnings without altering updateRouteRequest for its other callers.
func (r *RIBManager) sendExcludedReplay(ctx context.Context, target replayDestination, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !r.currentRefreshSession(target.peer, target.owner, target.session, false) {
		return nil, errReplayDestinationEnded
	}
	input.PeerSelector = target.peer.String()
	work := ctx
	if target.session != 0 {
		var cancel context.CancelFunc
		work, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		deadline, _ := work.Deadline()
		input.DestinationOwner = target.owner
		input.DestinationSession = target.session
		input.DeadlineMS = deadline.UnixMilli()
	}
	if r.replaySendHook != nil {
		output, err := r.replaySendHook(work, input)
		if refusal := classifyRetiredSession(target.session, output, err); refusal != nil {
			r.settleReplaySessionRetired(target.owner, target.session, refusal)
			return output, refusal
		}
		if errors.Is(err, rpc.ErrTargetSessionRetired) {
			r.settleReplaySessionRetired(target.owner, target.session, err)
		}
		return output, err
	}
	if r.usesLegacyExcludedHooks(input.PeerMarker != "") {
		err := r.updateRouteRequest(work, input)
		if errors.Is(err, rpc.ErrTargetSessionRetired) {
			r.settleReplaySessionRetired(target.owner, target.session, err)
		}
		return nil, err
	}
	if r.plugin == nil {
		return nil, errors.New("owner-excluded replay has no bound update-route sender")
	}
	output, err := r.sendUpdateRouteRequestResult(work, input)
	if refusal := classifyRetiredSession(target.session, output, err); refusal != nil {
		r.settleReplaySessionRetired(target.owner, target.session, refusal)
		return output, refusal
	}
	if err != nil {
		r.reportForwardRefused(forwardOpUpdateRoute, input.PeerSelector, "", err)
		if errors.Is(err, rpc.ErrTargetSessionRetired) {
			r.settleReplaySessionRetired(target.owner, target.session, err)
		}
		return output, err
	}
	return output, nil
}

// resendExcludedSent MUST use only the captured destination. Every route and
// marker MUST preserve that same tuple through the bounded SDK request. No
// readiness report belongs to a same-session operational resend. held collects
// each family whose BoRR left (openExcludedRefresh).
func (request *ownerExcludedResend) resendExcludedSent(ctx context.Context, r *RIBManager, snapshot excludedSentReplay, held *[]*refreshBracket) (family.Family, error) {
	for _, fam := range snapshot.families {
		turn, err := r.openExcludedRefresh(ctx, snapshot.destination, fam, held)
		if err != nil {
			return fam, err
		}
		if err := request.resendExcludedFamily(ctx, r, snapshot.destination, fam); err != nil {
			return fam, err
		}
		// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
		err = turn.close(func() error {
			_, sendErr := r.sendExcludedReplay(ctx, snapshot.destination, rpc.UpdateRouteInput{PeerMarker: peerMarkerEoRR, MarkerFamily: fam.String()})
			return sendErr
		})
		// The same command running beside this one sent a later BoRR, and its EoRR
		// ends both.
		if err != nil && !errors.Is(err, errRefreshBracketTaken) {
			return fam, err
		}
	}
	return family.Family{}, nil
}

// resendExcludedFamily offers the routes of fam to target. It reads them, so the
// BoRR MUST have left before the call: that BoRR marked each route sent before it,
// and the peer would remove at the EoRR one that an earlier read missed. An error
// means that no EoRR may follow. Caller MUST NOT hold peerMu.
func (request *ownerExcludedResend) resendExcludedFamily(ctx context.Context, r *RIBManager, target replayDestination, fam family.Family) error {
	r.peerMu.RLock()
	if !r.replayDestinationHeldLocked(target) {
		r.peerMu.RUnlock()
		return errReplayDestinationEnded
	}
	groups, leftOut := r.collectGroupedRibOutRoutesFiltered(target.owner, fam, false)
	withdrawn := r.collectWithdrawnRoutesLocked(target, fam, request.owner)
	r.peerMu.RUnlock()
	defer releasePendingDesired(withdrawn)
	if !excludedGroupsHoldSnapshots(groups) {
		return errExcludedNoSnapshot
	}

	var number textbuf.Buffer
	excludedOwner := number.Uint(request.owner).String()
	send := r.refreshTransactions(target)
	for i := range groups {
		if send != nil {
			if err := r.resendExcludedGroupTransactional(ctx, target, excludedOwner, &groups[i], send); err != nil {
				return err
			}
			continue
		}
		if err := r.resendExcludedGroupLegacy(ctx, target, &groups[i]); err != nil {
			return err
		}
	}

	// Only the withdrawn routes share these offers: a held row has its own tries.
	offers := &refreshOffers{excludedOwner: excludedOwner}
	r.offerWithdrawnRoutes(ctx, target, fam, withdrawn, offers)
	offers.logStillWithdrawn(target, fam)
	if offers.ended != nil {
		return offers.ended
	}
	if offers.refused != nil {
		return offers.refused // The answer to an offer was lost.
	}
	// A row whose export input cannot be read is in no group, and the peer holds
	// it: an EoRR would remove a route that Ze records as sent.
	if routes := leftOut[fam]; routes != 0 {
		return leftOutError(routes)
	}
	return nil
}

// rebuildExcludedRowLocked reads the current SENT row for (owner, fam, key)
// under peerMu and builds a fresh Route and ref-counted ribOutEntry copy.
// Caller MUST hold peerMu.
func (r *RIBManager) rebuildExcludedRowLocked(owner uint64, fam family.Family, key ribOutKey) (*Route, uint8, ribOutEntry, bool, error) {
	entry, exists := r.ribOut.Get(owner, fam, key)
	if !exists {
		return nil, 0, ribOutEntry{}, false, nil
	}
	_, receivedLLGRStale := r.sentSourceState(fam, key, entry)
	staleLevel := storage.AdvertisedStaleLevel(entry.StaleLevel, receivedLLGRStale)
	route := reconstructRoute(entry, fam, key)
	route.StaleLevel = staleLevel
	if route.RawAttrs == "" {
		return nil, 0, ribOutEntry{}, true, errors.New("a retained sent route has no immutable attribute snapshot")
	}
	if !entry.stampReplayInput(route) {
		return nil, 0, ribOutEntry{}, true, errors.New("a retained sent route has no readable export input")
	}
	heldCopy := entry
	heldCopy.addRefs()
	return route, staleLevel, heldCopy, true, nil
}

// resendExcludedGroupLegacy replays a held auxiliary group on the
// non-transactional fallback, retrying overtaken-receipt warnings inside the
// same BoRR/EoRR bracket until every surviving row settles cleanly or the
// command budget expires.
func (r *RIBManager) resendExcludedGroupLegacy(ctx context.Context, target replayDestination, group *replayGroup) error {
	keys := make([]excludedSentKey, 0, len(group.Prefixes))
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
		keys = append(keys, excludedSentKey{key: key, prefix: prefix})
	}
	// The sent hex stays the command; the original export input rides in the
	// same bound request, and the engine picks the view. Immutable SENT
	// attributes use self-contained hex groups and never inherit a cursor.
	meta := replayRequestMeta(group.Route, group.MinMsgID, group.StaleLevel)
	warned := false
	for _, command := range formatCursorCommands(group, nil) {
		output, err := r.sendExcludedReplay(ctx, target, rpc.UpdateRouteInput{
			Command:           command,
			Meta:              meta,
			SourcePolicyEpoch: group.SourcePolicyEpoch,
		})
		if isRouteHeldBack(err) {
			warned = true // Offered again below, as after a warning.
			continue
		}
		if err != nil {
			return err
		}
		if output != nil {
			if output.Failure != "" {
				return errors.New(output.Failure)
			}
			if len(output.Warnings) != 0 {
				warned = true
			}
		}
	}
	if !warned {
		return nil
	}

	pending := keys
	// Bounded by ctx (rpc.CancellableRequestTimeout, 30 s) and 1 s retry wait.
	for len(pending) != 0 {
		if waitErr := r.waitExcludedReplayRetry(ctx); waitErr != nil {
			return &excludedOvertakenError{
				peer:   target.peer,
				family: group.Family,
				row:    joinExcludedPrefixes(pending),
				cause:  waitErr,
			}
		}
		if err := ctx.Err(); err != nil {
			return &excludedOvertakenError{
				peer:   target.peer,
				family: group.Family,
				row:    joinExcludedPrefixes(pending),
				cause:  err,
			}
		}
		if !r.currentRefreshSession(target.peer, target.owner, target.session, false) {
			return errReplayDestinationEnded
		}
		rows, readErr := r.collectLegacyRetryRows(target.owner, group.Family, pending)
		if readErr != nil {
			return readErr
		}
		if len(rows) == 0 {
			return nil
		}
		var stillOvertaken []excludedSentKey
		for _, row := range rows {
			singleGroup := replayGroup{
				Route:             row.route,
				Prefixes:          []string{row.key.prefix},
				MinMsgID:          row.route.MsgID,
				Family:            group.Family,
				PathID:            row.route.PathID,
				StaleLevel:        row.staleLevel,
				SourcePolicyEpoch: row.route.SourcePolicyEpoch,
			}
			rowMeta := replayRequestMeta(row.route, row.route.MsgID, row.staleLevel)
			rowWarned := false
			for _, command := range formatCursorCommands(&singleGroup, nil) {
				output, err := r.sendExcludedReplay(ctx, target, rpc.UpdateRouteInput{
					Command:           command,
					Meta:              rowMeta,
					SourcePolicyEpoch: row.route.SourcePolicyEpoch,
				})
				if isRouteHeldBack(err) {
					rowWarned = true
					continue
				}
				if err != nil {
					if ctx.Err() != nil {
						return &excludedOvertakenError{
							peer:   target.peer,
							family: group.Family,
							row:    joinExcludedPrefixes(pending),
							cause:  err,
						}
					}
					return err
				}
				if output != nil {
					if output.Failure != "" {
						return errors.New(output.Failure)
					}
					if len(output.Warnings) != 0 {
						rowWarned = true
					}
				}
			}
			if rowWarned {
				stillOvertaken = append(stillOvertaken, row.key)
			}
		}
		pending = stillOvertaken
	}
	return nil
}

func (r *RIBManager) collectLegacyRetryRows(owner uint64, fam family.Family, keys []excludedSentKey) ([]excludedLegacyRow, error) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	rows := make([]excludedLegacyRow, 0, len(keys))
	for _, item := range keys {
		route, staleLevel, heldCopy, exists, err := r.rebuildExcludedRowLocked(owner, fam, item.key)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		heldCopy.release()
		rows = append(rows, excludedLegacyRow{key: item, route: route, staleLevel: staleLevel})
	}
	return rows, nil
}

func joinExcludedPrefixes(keys []excludedSentKey) string {
	var tb textbuf.Buffer
	for i, item := range keys {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(item.prefix)
	}
	return tb.String()
}

// resendExcludedGroupTransactional splits a held auxiliary group into bounded
// single-NLRI transactional replay transitions on the captured destination,
// retrying overtaken-receipt cancellations inside the same BoRR/EoRR bracket.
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
		if err := r.resendExcludedKeyTransactional(ctx, target, excludedOwner, group.Family, prefix, key, send); err != nil {
			return err
		}
	}
	return nil
}

// isExcludedRowOwed reports whether the transaction of a held row ended with err
// because the engine left the route alone, so that the row is read and offered again
// after ownerExcludedRetryDelay. An engine that gave no answer fails the family.
func isExcludedRowOwed(err error) bool {
	if errors.Is(err, errReplayAnswerLost) {
		return false
	}
	return isReplayUnsettled(err)
}

// resendExcludedKeyTransactional offers the row of key until it is sent, has no row
// any more, or ctx ends. Caller MUST NOT hold peerMu.
func (r *RIBManager) resendExcludedKeyTransactional(ctx context.Context, target replayDestination, excludedOwner string, fam family.Family, prefix string, key ribOutKey, send replaySendFunc) error {
	// overtaken is set once the engine left the row alone.
	overtaken := false
	// Bounded by ctx (rpc.CancellableRequestTimeout, 30 s) and 1 s retry wait.
	for {
		if err := ctx.Err(); err != nil {
			if overtaken {
				return &excludedOvertakenError{peer: target.peer, family: fam, row: prefix, cause: err}
			}
			return err
		}
		if !r.currentRefreshSession(target.peer, target.owner, target.session, false) {
			return errReplayDestinationEnded
		}
		r.peerMu.RLock()
		route, staleLevel, heldCopy, exists, err := r.rebuildExcludedRowLocked(target.owner, fam, key)
		r.peerMu.RUnlock()
		if err != nil {
			return err
		}
		// refuse-by-default: guards resendExcludedGroupTransactional -- a SENT row removed from ribOut was already withdrawn, so the bracket moves on cleanly
		if !exists {
			return nil
		}

		txErr := r.executeReplayTransition(ctx, &replayTransitionRequest{
			target:        target,
			family:        fam,
			key:           key,
			addPath:       heldCopy.AddPath,
			configuredKey: heldCopy.ConfigStatic && heldCopy.LocalOrigin,
			excludedOwner: excludedOwner,
			staleLevel:    staleLevel,
			route:         route,
			held:          &heldCopy,
		}, send)
		heldCopy.release()
		if txErr == nil {
			return nil
		}
		if !isExcludedRowOwed(txErr) {
			if overtaken && ctx.Err() != nil {
				return &excludedOvertakenError{peer: target.peer, family: fam, row: prefix, cause: txErr}
			}
			return txErr
		}
		overtaken = true
		if waitErr := r.waitExcludedReplayRetry(ctx); waitErr != nil {
			return &excludedOvertakenError{peer: target.peer, family: fam, row: prefix, cause: waitErr}
		}
	}
}
