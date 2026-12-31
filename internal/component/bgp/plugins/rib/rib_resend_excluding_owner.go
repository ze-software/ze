// Design: docs/architecture/plugin/rib-storage-design.md -- exact destination exclusion.
// Related: rib_selected_refresh.go -- the existing ordinary destination worker.
// Related: rib_replay.go -- immutable SENT group encoding for auxiliary replay.
package rib

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp"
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

// excludedDestinationFailure captures one failed family of one destination of an
// owner-excluded resend so buildFailureError can render one operator error
// listing every failure and choosing one repair command by precedence.
type excludedDestinationFailure struct {
	owner        uint64
	peer         netip.Addr
	family       family.Family
	cause        error
	fatal        bool
	sessionEnded bool
	// unoffered counts the held rows that the command never came to.
	unoffered int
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

// excludedSentKey binds the label of one captured prefix to its native ribOut key,
// so that each offer reads the row of that moment. Both the transactions and the
// plain commands use it.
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

// excludedOvertakenError reports that captured rows stayed overtaken by a newer
// write until the command deadline expired, leaving the family bracket open with
// no EoRR. A family can hold a full table, so it names the first row and counts
// the others.
type excludedOvertakenError struct {
	peer   netip.Addr
	family family.Family
	row    string
	others int
	cause  error
}

// newExcludedOvertakenError reports rows, which MUST hold at least one.
func newExcludedOvertakenError(peer netip.Addr, fam family.Family, rows []excludedSentKey, cause error) *excludedOvertakenError {
	return &excludedOvertakenError{peer: peer, family: fam, row: rows[0].prefix, others: len(rows) - 1, cause: cause}
}

func (e *excludedOvertakenError) Error() string {
	var tb textbuf.Buffer
	tb.Str("overtaken row ").Str(e.row)
	if e.others != 0 {
		appendCounted(tb.Str(" and "), e.others, "other")
	}
	tb.Str(" for ").Str(e.peer.String()).Byte(' ').Str(e.family.String()).Str(" did not settle before the command deadline")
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
	failures := request.resendExcludedSent(ctx, r, sent, &held)
	refused := failedDestinations(failures)
	refreshed := len(sent) - refused
	for i, snapshot := range selected {
		err := errors.Join(queueFailures[i], r.selectedDispatch.barrierDestinations(ctx, []*selectedDestination{snapshot.destination}))
		if err == nil {
			if fam, unrecorded := r.selectedDispatch.unrecordedRefresh(snapshot.destination, snapshot.families); unrecorded {
				queueFamilies[i], err = fam, errSentRoutesUnrecorded
			}
		}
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
				owner:        snapshot.destination.owner,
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

// appendCounted writes count and noun, in the plural unless count is 1.
func appendCounted(tb *textbuf.Buffer, count int, noun string) {
	tb.Int(int64(count)).Byte(' ').Str(noun)
	if count != 1 {
		tb.Byte('s')
	}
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
	destinations := failedDestinations(failures)
	appendCounted(problem.Str("The owner-excluded route replay failed for "), destinations, "destination")
	problem.Str(" (").Str(scope).Byte(')')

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
		if failure.unoffered != 0 && !failure.sessionEnded {
			appendCounted(why.Str("; the command never offered "), failure.unoffered, "held route")
			why.Str(" of this family")
		}
		switch {
		case failure.fatal:
			why.Str("; the dispatcher stopped deciding output for every destination, so no refresh can settle and the bracket was left open with no EoRR (the peer may hold stale routes of this family until they are sent again)")
		case failure.sessionEnded:
			why.Str("; the captured session ended, and the new session's initial advertisement sends this family again")
		case errors.Is(failure.cause, rpc.ErrEndOfRIBNotSent):
			why.Str("; nothing of this family was sent to this peer, and this command does not send it later")
		case errors.Is(failure.cause, errBoRRHeldForSentRoutes):
			// The repair is named here too. With several failed peers the fix is to repeat
			// this command, which does not end the wait for an event that never comes.
			why.Str("; nothing of this family was sent to this peer, and this command does not send it later; ").
				Str(bgp.ResendCommand(r.networkInstance, failure.peer.String(), famText)).Str(" waits for those routes, and with graceful restart for the End-of-RIB of Ze, and then sends it")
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
	case failedDestinations(liveFailures) == 1:
		failedFamily := ""
		// The command takes one family, so several failed ones are repaired without
		// it. The family leaf is keyword-only: a bare family after the selector is
		// refused, so the fix types its keyword.
		if len(liveFailures) == 1 && liveFailures[0].family != (family.Family{}) {
			failedFamily = liveFailures[0].family.String()
		}
		fix = bgp.ResendCommand(r.networkInstance, liveFailures[0].peer.String(), failedFamily)
	case len(liveFailures) >= 2:
		askedFamily := ""
		if request.family != (family.Family{}) {
			askedFamily = request.family.String()
		}
		fix = bgp.ResendExcludingOwnerCommand(r.networkInstance, request.owner, askedFamily)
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

// failedDestinations counts the destinations that failures name.
func failedDestinations(failures []excludedDestinationFailure) int {
	owners := make(map[uint64]struct{}, len(failures))
	for i := range failures {
		owners[failures[i].owner] = struct{}{}
	}
	return len(owners)
}

// excludedFamily is one family whose BoRR left. NOT safe for concurrent use.
type excludedFamily struct {
	target replayDestination
	family family.Family
	turn   refreshTurn
	// rows holds the held rows that are not sent again yet. Once again is set, the
	// engine left each of them alone in an earlier pass.
	rows  []excludedSentKey
	again bool
	// unoffered counts the rows that the first pass never came to.
	unoffered int
	offers    *refreshOffers
	// unread says that the routes are not read yet, because a sent event is missing
	// (refreshUnread). rows is empty then.
	unread bool
	// failed is the first failure, or the end of the session. No EoRR follows it.
	failed error
}

// fail records err. The end of the session replaces an earlier failure, because
// the next session gets the family again and nothing is left to repair.
func (e *excludedFamily) fail(err error) {
	if e.failed == nil || isExcludedSessionEnded(err) {
		e.failed = err
	}
}

// waits reports whether the family needs another pass.
func (e *excludedFamily) waits() bool {
	if e.unread {
		return true
	}
	return len(e.rows) != 0
}

// expire fails the family because the time of the command ended: its routes could
// not be read, or the engine left its rows alone until then. The family MUST wait
// (waits).
func (e *excludedFamily) expire(cause error) {
	if e.unread {
		e.unread = false
		e.fail(fmt.Errorf("%w: %w", errSentRoutesUnrecorded, cause))
		return
	}
	e.fail(newExcludedOvertakenError(e.target.peer, e.family, e.rows, cause))
	e.rows = nil
}

// resendExcludedSent refreshes every family of every auxiliary destination, and
// goes on past one that failed. A held row that the engine left alone is offered
// again each second until ctx ends. So is a family whose routes cannot be read yet, and
// no second BoRR leaves for it. With replay transactions every other route has its
// turn first. Without them only the rows of the same group do
// (resendExcludedGroupLegacy). Each route and marker keeps the captured tuple of its destination. No readiness
// report belongs to a same-session operational resend. held collects each family
// whose BoRR left (openExcludedRefresh).
func (request *ownerExcludedResend) resendExcludedSent(ctx context.Context, r *RIBManager, sent []excludedSentReplay, held *[]*refreshBracket) []excludedDestinationFailure {
	var failures []excludedDestinationFailure
	fail := func(target replayDestination, fam family.Family, err error, unoffered int) {
		failures = append(failures, excludedDestinationFailure{owner: target.owner, peer: target.peer, family: fam,
			cause: err, sessionEnded: isExcludedSessionEnded(err), unoffered: unoffered})
	}
	var waiting []*excludedFamily
	for _, snapshot := range sent {
		for _, fam := range snapshot.families {
			unoffered := 0
			turn, err := r.openExcludedRefresh(ctx, snapshot.destination, fam, held)
			if err == nil {
				open := &excludedFamily{target: snapshot.destination, family: fam, turn: turn}
				request.resendExcludedFamily(ctx, r, open)
				if open.waits() {
					waiting = append(waiting, open)
					continue
				}
				unoffered = open.unoffered
				err = r.endExcludedFamily(ctx, open)
			}
			if err == nil {
				continue
			}
			fail(snapshot.destination, fam, err, unoffered)
			if isExcludedSessionEnded(err) {
				break // The other families went with the session.
			}
		}
	}
	// Bounded by ctx (rpc.CancellableRequestTimeout, 30 s) and 1 s retry wait.
	for len(waiting) != 0 {
		waitErr := r.waitExcludedReplayRetry(ctx)
		var still []*excludedFamily
		for _, open := range waiting {
			switch {
			case waitErr != nil:
				open.expire(waitErr)
			case open.unread:
				request.resendExcludedFamily(ctx, r, open)
			default: // Its rows wait.
				r.offerExcludedRows(ctx, open)
			}
			if open.waits() {
				still = append(still, open)
				continue
			}
			if err := r.endExcludedFamily(ctx, open); err != nil {
				fail(open.target, open.family, err, open.unoffered)
			}
		}
		waiting = still
	}
	r.markEndedDestinations(failures, sent)
	return failures
}

// markEndedDestinations marks every failure of a destination whose session ended,
// also one of a family that failed before the end. Caller MUST NOT hold peerMu.
func (r *RIBManager) markEndedDestinations(failures []excludedDestinationFailure, sent []excludedSentReplay) {
	if len(failures) == 0 {
		return
	}
	ended := make(map[uint64]bool, len(sent))
	for i := range failures {
		if failures[i].sessionEnded {
			ended[failures[i].owner] = true
		}
	}
	for i := range sent {
		target := sent[i].destination
		if !r.currentRefreshSession(target.peer, target.owner, target.session, false) {
			ended[target.owner] = true
		}
	}
	for i := range failures {
		failures[i].sessionEnded = ended[failures[i].owner]
	}
}

// endExcludedFamily sends the EoRR of a family with no row left, or answers its
// failure.
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
// The peer removes at the EoRR each route it was not sent again, so none follows a
// failed route.
func (r *RIBManager) endExcludedFamily(ctx context.Context, open *excludedFamily) error {
	if open.failed != nil {
		return open.failed
	}
	err := open.turn.close(func() error {
		_, sendErr := r.sendExcludedReplay(ctx, open.target, rpc.UpdateRouteInput{PeerMarker: peerMarkerEoRR, MarkerFamily: open.family.String()})
		return sendErr
	})
	if errors.Is(err, errRefreshBracketTaken) {
		return nil // The same command beside this one sent a later BoRR, and its EoRR ends both.
	}
	return err
}

// resendExcludedFamily offers every route of open once. It reads them, so the
// BoRR MUST have left before the call: that BoRR marked each route sent before it,
// and the peer would remove at the EoRR one that an earlier read missed. While the
// sent event of such a route is not applied it only sets open.unread, and the caller
// calls it again. Caller MUST NOT hold peerMu.
func (request *ownerExcludedResend) resendExcludedFamily(ctx context.Context, r *RIBManager, open *excludedFamily) {
	target, fam := open.target, open.family
	open.unread = false
	if err := r.refreshReadable(target, open.turn); err != nil {
		if _, unread := errors.AsType[*refreshUnread](err); unread {
			open.unread = true
			return
		}
		open.fail(err)
		return
	}
	r.peerMu.RLock()
	if !r.replayDestinationHeldLocked(target) {
		r.peerMu.RUnlock()
		open.fail(errReplayDestinationEnded)
		return
	}
	groups, leftOut := r.collectGroupedRibOutRoutesFiltered(target.owner, fam, false)
	withdrawn := r.collectWithdrawnRoutesLocked(target, fam, request.owner)
	r.peerMu.RUnlock()
	defer releasePendingDesired(withdrawn)
	if !excludedGroupsHoldSnapshots(groups) {
		open.fail(errExcludedNoSnapshot)
		return
	}

	var number textbuf.Buffer
	open.offers = &refreshOffers{excludedOwner: number.Uint(request.owner).String()}
	if r.refreshTransactions(target) == nil {
		for i := range groups {
			err := r.resendExcludedGroupLegacy(ctx, target, &groups[i], open.offers)
			if err == nil {
				continue
			}
			open.fail(err)
			if endsExcludedOffers(ctx, err) {
				return
			}
		}
	} else {
		for i := range groups {
			rows, err := excludedGroupRows(&groups[i])
			if err != nil {
				open.fail(err)
				continue
			}
			open.rows = append(open.rows, rows...)
		}
		r.offerExcludedRows(ctx, open)
		if open.failed != nil && endsExcludedOffers(ctx, open.failed) {
			return
		}
	}

	r.offerWithdrawnRoutes(ctx, target, fam, withdrawn, open.offers)
	open.offers.logStillWithdrawn(r.networkInstance, target, fam)
	if open.offers.ended != nil {
		open.fail(open.offers.ended)
	}
	if open.offers.refused != nil {
		open.fail(open.offers.refused) // The answer to an offer was lost.
	}
	// A row whose export input cannot be read is in no group, and the peer holds
	// it: an EoRR would remove a route that Ze records as sent.
	if routes := leftOut[fam]; routes != 0 {
		open.fail(leftOutError(routes))
	}
	if open.failed != nil {
		open.rows = nil // Nothing is offered again for a family that failed.
	}
}

// endsExcludedOffers reports whether no later route of the family is offered after
// err: the session ended, or no time is left.
func endsExcludedOffers(ctx context.Context, err error) bool {
	if isExcludedSessionEnded(err) {
		return true
	}
	if ctx.Err() != nil {
		return true
	}
	return isReplayAnswerLost(ctx, nil, err)
}

// offerExcludedRows offers each row of open once under a transaction of its own.
// The rows that the engine left alone stay in open.rows, unless another one failed.
// Rows that no pass came to are counted apart from those.
func (r *RIBManager) offerExcludedRows(ctx context.Context, open *excludedFamily) {
	rows, again := open.rows, open.again
	open.rows, open.again = nil, true
	var stopped error // Why no later row is offered.
	next := 0
	for next < len(rows) && stopped == nil {
		if stopped = ctx.Err(); stopped != nil {
			break
		}
		row := rows[next]
		next++
		err := r.resendExcludedKeyTransactional(ctx, open, row)
		if err == nil {
			continue
		}
		if isExcludedRowOwed(err) {
			open.rows = append(open.rows, row)
			continue
		}
		if !endsExcludedOffers(ctx, err) {
			open.fail(err)
			continue
		}
		stopped = err
		if again || len(open.rows) != 0 {
			open.rows = append(open.rows, row) // It did not settle either.
		}
	}
	if again {
		open.rows = append(open.rows, rows[next:]...)
	} else {
		open.unoffered = len(rows) - next
	}
	if stopped != nil {
		if ctx.Err() != nil && len(open.rows) != 0 {
			open.expire(stopped)
		} else {
			open.fail(stopped)
		}
	}
	if open.failed != nil {
		open.rows = nil
	}
}

// resendExcludedKeyTransactional offers the current row of one key. Nil says that
// it was sent, withdrawn, or has no row any more. Caller MUST NOT hold peerMu.
func (r *RIBManager) resendExcludedKeyTransactional(ctx context.Context, open *excludedFamily, item excludedSentKey) error {
	target := open.target
	if !r.currentRefreshSession(target.peer, target.owner, target.session, false) {
		return errReplayDestinationEnded
	}
	r.peerMu.RLock()
	route, staleLevel, held, exists, err := r.rebuildExcludedRowLocked(target.owner, open.family, item.key)
	r.peerMu.RUnlock()
	if err != nil {
		return err
	}
	// refuse-by-default: guards offerExcludedRows -- a SENT row removed from ribOut was already withdrawn, so the family moves on cleanly
	if !exists {
		return nil
	}
	defer held.release()
	return r.executeReplayTransition(ctx, &replayTransitionRequest{
		target:        target,
		family:        open.family,
		key:           item.key,
		addPath:       held.AddPath,
		configuredKey: held.ConfigStatic && held.LocalOrigin,
		excludedOwner: open.offers.excludedOwner,
		staleLevel:    staleLevel,
		route:         route,
		held:          &held,
		offers:        open.offers,
	}, r.refreshTransactions(target))
}

// excludedGroupRows names each row of group by its native key.
func excludedGroupRows(group *replayGroup) ([]excludedSentKey, error) {
	keys, err := replayGroupKeys(group)
	if err != nil {
		return nil, err
	}
	rows := make([]excludedSentKey, len(keys))
	for i := range keys {
		rows[i] = excludedSentKey{key: keys[i], prefix: group.Prefixes[i]}
	}
	return rows, nil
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
func (r *RIBManager) resendExcludedGroupLegacy(ctx context.Context, target replayDestination, group *replayGroup, offers *refreshOffers) error {
	keys, err := excludedGroupRows(group)
	if err != nil {
		return err
	}
	// The sent hex stays the command; the original export input rides in the
	// same bound request, and the engine picks the view. Immutable SENT
	// attributes use self-contained hex groups and never inherit a cursor.
	meta := replayRequestMeta(group.Route, group.MinMsgID, group.StaleLevel)
	warned := false
	for _, command := range formatCursorCommands(group, nil) {
		offers.stamp(meta)
		output, err := r.sendExcludedReplay(ctx, target, rpc.UpdateRouteInput{
			Command:           command,
			Meta:              meta,
			SourcePolicyEpoch: group.SourcePolicyEpoch,
		})
		offers.learn(ctx, output, err)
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
			return newExcludedOvertakenError(target.peer, group.Family, pending, waitErr)
		}
		if err := ctx.Err(); err != nil {
			return newExcludedOvertakenError(target.peer, group.Family, pending, err)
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
		for i, row := range rows {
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
				offers.stamp(rowMeta)
				output, err := r.sendExcludedReplay(ctx, target, rpc.UpdateRouteInput{
					Command:           command,
					Meta:              rowMeta,
					SourcePolicyEpoch: row.route.SourcePolicyEpoch,
				})
				offers.learn(ctx, output, err)
				if isRouteHeldBack(err) {
					rowWarned = true
					continue
				}
				if err != nil {
					if ctx.Err() != nil {
						unsettled := stillOvertaken
						for _, later := range rows[i:] {
							unsettled = append(unsettled, later.key)
						}
						return newExcludedOvertakenError(target.peer, group.Family, unsettled, err)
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

// isExcludedRowOwed reports whether the transaction of a held row ended with err
// because the engine left the route alone, so that the row is read and offered again
// after ownerExcludedRetryDelay. An engine that gave no answer fails the family.
func isExcludedRowOwed(err error) bool {
	if errors.Is(err, errReplayAnswerLost) {
		return false
	}
	return isReplayUnsettled(err)
}
