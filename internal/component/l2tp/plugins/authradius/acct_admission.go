// Design: docs/architecture/l2tp/subscriber-session-model.md -- original authentication to accounting transfer
// Related: acct.go -- radiusAcct lifecycle, event subscriptions, and task body
// Related: handler.go -- reserves accounting capacity before Accept

package l2tpauthradius

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

const (
	// defaultMaxAccountingCapacity bounds the sum of active accounting
	// sessions, sessions whose Accounting-Stop is in flight, and provisional
	// admission reservations. It matches the 65535 session ceiling so finite
	// capacity is enforced before Accept without unbounded table growth.
	defaultMaxAccountingCapacity = 65535

	accountingCapacityRefusal = "accounting capacity exhausted"
	accountingCapacityFix     = "ze show subscriber"
)

var (
	errAccountingCapacityExhausted = errors.New("l2tp-auth-radius: accounting capacity exhausted")
	errAccountingStopped           = errors.New("l2tp-auth-radius: accounting stopped during admission reservation")
	errReservationMismatch         = errors.New("l2tp-auth-radius: session IP assignment did not match reserved birth and network lifetime")
)

type acctStartHeader struct {
	subscriber       subscriber.Session
	tunnelID         uint16
	sessionID        uint16
	username         string
	peerAddr         string
	callingStationID string
	class            [][]byte
	fromAccept       uint32
	network          l2tpevents.NetworkLifetime
	startTime        time.Time
}

type acctReservation struct {
	subscriberID    string
	tunnelID        uint16
	sessionID       uint16
	receipt         ppp.AuthAdmissionReceipt
	approval        ppp.AuthAssignmentApproval
	endpoint        *acctEndpoint
	interval        time.Duration
	nasPortIDFormat string
	ctx             context.Context
	cancel          context.CancelFunc
	finished        chan struct{}

	// Mutable fields guarded by radiusAcct.mu.
	header       *acctStartHeader
	detached     bool
	earlyDown    bool
	earlyCause   l2tpevents.TerminateCause
	earlyAt      time.Time
	earlyAtValid bool
}

// acctAdmission retains the provisional accounting reservation acquired before
// Accept so an undelivered or aborted answer releases it immediately.
type acctAdmission struct {
	owner *radiusAcct
	res   *acctReservation
}

func (adm acctAdmission) cancel() {
	if adm.owner == nil {
		return
	}
	if adm.res == nil {
		return
	}
	adm.owner.cancelReservation(adm.res)
}

func (a *radiusAcct) capacityLocked() int {
	if a.maxCapacity > 0 {
		return a.maxCapacity
	}
	return defaultMaxAccountingCapacity
}

func (a *radiusAcct) usedLocked() int {
	return len(a.sessions) + len(a.ending) + len(a.pending)
}

// setMaxCapacity sets a test capacity bound on active, ending, and pending
// accounting records. Zero restores defaultMaxAccountingCapacity.
func (a *radiusAcct) setMaxCapacity(limit int) {
	a.mu.Lock()
	a.maxCapacity = limit
	a.mu.Unlock()
}

func (a *radiusAcct) removePendingLocked(res *acctReservation) {
	delete(a.pending, res.receipt)
	list := a.pendingByID[res.subscriberID]
	for idx, entry := range list {
		if entry != res {
			continue
		}
		list[idx] = list[len(list)-1]
		list[len(list)-1] = nil
		list = list[:len(list)-1]
		break
	}
	if len(list) == 0 {
		delete(a.pendingByID, res.subscriberID)
		return
	}
	a.pendingByID[res.subscriberID] = list
}

// reserveAdmission claims the accounting ownership for one initial L2TP
// authentication round after verifying finite accounting capacity, before
// sending Access-Accept. PPPoE, existing-network reauthentication, synthetic
// requests, and auth-only instances without an accounting endpoint return a
// zero acctAdmission and nil error.
func (a *radiusAcct) reserveAdmission(req ppp.EventAuthRequest) (acctAdmission, error) {
	receipt := req.AccountingAdmission()
	if !receipt.IsValid() {
		return acctAdmission{}, nil
	}

	a.mu.Lock()
	if !a.accepting {
		a.mu.Unlock()
		return acctAdmission{}, nil
	}
	if a.endpoint == nil {
		a.mu.Unlock()
		return acctAdmission{}, nil
	}
	if a.usedLocked() >= a.capacityLocked() {
		a.mu.Unlock()
		return acctAdmission{}, errAccountingCapacityExhausted
	}
	if _, exists := a.pending[receipt]; exists {
		a.mu.Unlock()
		return acctAdmission{}, ppp.ErrAuthAssignmentClaimed
	}
	endpoint := a.endpoint
	interval := a.interval
	portIDFormat := a.nasPortIDFormat
	endpoint.acquire()
	ctx, cancel := context.WithCancel(context.Background())
	res := &acctReservation{
		subscriberID:    req.SubscriberID,
		tunnelID:        req.TunnelID,
		sessionID:       req.SessionID,
		receipt:         receipt,
		endpoint:        endpoint,
		interval:        interval,
		nasPortIDFormat: portIDFormat,
		ctx:             ctx,
		cancel:          cancel,
		finished:        make(chan struct{}),
	}
	a.pending[receipt] = res
	a.mu.Unlock()

	approval, err := req.ClaimAccountingAssignment()
	if err != nil {
		a.mu.Lock()
		if !res.detached {
			delete(a.pending, receipt)
		}
		a.mu.Unlock()
		cancel()
		endpoint.release()
		close(res.finished)
		return acctAdmission{}, err
	}

	a.mu.Lock()
	if res.detached {
		a.mu.Unlock()
		cancel()
		endpoint.release()
		close(res.finished)
		return acctAdmission{}, errAccountingStopped
	}
	res.approval = approval
	a.pendingByID[res.subscriberID] = append(a.pendingByID[res.subscriberID], res)
	go a.runReservedAccounting(res)
	a.mu.Unlock()

	return acctAdmission{owner: a, res: res}, nil
}

func (a *radiusAcct) cancelReservation(res *acctReservation) {
	a.mu.Lock()
	if res.detached {
		a.mu.Unlock()
		return
	}
	res.detached = true
	a.removePendingLocked(res)
	a.mu.Unlock()
	res.cancel()
}

func (a *radiusAcct) matchPendingLocked(
	key string,
	birth subscriberid.L2TPBirth,
	lifetime l2tpevents.NetworkLifetime,
) (*acctReservation, ppp.AuthNetworkAssignment, bool) {
	if !birth.IsValid() {
		return nil, ppp.AuthNetworkAssignment{}, false
	}
	if !lifetime.IsValid() {
		return nil, ppp.AuthNetworkAssignment{}, false
	}
	for _, candidate := range a.pendingByID[key] {
		prepared, ok := candidate.receipt.PreparedAssignment()
		if !ok {
			continue
		}
		if prepared.Birth != birth {
			continue
		}
		if prepared.NetworkLifetime != lifetime {
			continue
		}
		return candidate, prepared, true
	}
	return nil, ppp.AuthNetworkAssignment{}, false
}

// queueReservedAssignment handles SessionIPAssigned for any subscriber that
// currently holds provisional admission reservations. It matches BOTH typed
// Birth and NetworkLifetime against PreparedAssignment, queues the immutable
// initial header off-wire, and approves the exact binding without performing
// any RADIUS exchange on the EventBus callback. Returns true when key has
// pending reservations so a mismatched assignment never falls through to the
// unreserved path (it returns errReservationMismatch instead).
func (a *radiusAcct) queueReservedAssignment(
	payload *subevents.SessionIPAssignedPayload,
	key string,
	tunnelID, sessionID uint16,
	peerAddr string,
) (bool, error) {
	a.mu.Lock()
	if len(a.pendingByID[key]) == 0 {
		a.mu.Unlock()
		return false, nil
	}
	matched, prepared, ok := a.matchPendingLocked(key, payload.Session.L2TPBirth, payload.NetworkLifetime)
	if !ok {
		a.mu.Unlock()
		return false, errReservationMismatch
	}
	if matched.header == nil {
		var fromAccept uint32
		var class [][]byte
		if meta := l2tp.LoadSessionMetadata(key); meta != nil {
			fromAccept = meta.AcctInterimInterval
			class = slices.Clone(meta.Class)
		}
		matched.header = &acctStartHeader{
			subscriber:       payload.Session,
			tunnelID:         tunnelID,
			sessionID:        sessionID,
			username:         payload.Session.Username,
			peerAddr:         peerAddr,
			callingStationID: payload.CallingStationID,
			class:            class,
			fromAccept:       fromAccept,
			network:          prepared.NetworkLifetime,
			startTime:        time.Now(),
		}
	} else if peerAddr != "" {
		matched.header.peerAddr = peerAddr
	}
	approval := matched.approval
	a.mu.Unlock()

	approval.Approve(prepared.Birth, prepared.NetworkLifetime)
	return true, nil
}

func (a *radiusAcct) clearPendingIPv4Locked(key string, lifetime l2tpevents.NetworkLifetime) {
	for _, res := range a.pendingByID[key] {
		if res.header == nil {
			continue
		}
		if lifetime.IsValid() {
			if res.header.network != lifetime {
				continue
			}
		}
		res.header.peerAddr = ""
	}
}

func (a *radiusAcct) recordPendingDownLocked(
	key string,
	lifetime l2tpevents.NetworkLifetime,
	cause l2tpevents.TerminateCause,
) {
	for _, res := range a.pendingByID[key] {
		if res.header == nil {
			continue
		}
		if lifetime.IsValid() {
			if res.header.network != lifetime {
				continue
			}
		}
		if res.earlyDown {
			continue
		}
		res.earlyDown = true
		res.earlyCause = cause
		res.earlyAt, res.earlyAtValid = acctNow(), true
	}
}

func (a *radiusAcct) newSessionFromReservedLocked(
	res *acctReservation,
	header *acctStartHeader,
	assignment ppp.AuthNetworkAssignment,
) (*acctSession, context.Context, time.Duration) {
	acctSessID := a.genSessionID(header.tunnelID, header.sessionID)
	interval := acctInterval(res.interval, header.fromAccept)
	ctx, cancel := context.WithCancel(context.Background())
	sess := &acctSession{
		subscriber:       header.subscriber,
		tunnelID:         header.tunnelID,
		sessionID:        header.sessionID,
		username:         header.username,
		peerAddr:         header.peerAddr,
		callingStationID: header.callingStationID,
		class:            header.class,
		acctSessID:       acctSessID,
		nasPortID:        resolveNASPortID(res.nasPortIDFormat, nasPortIDFacts{nasID: res.endpoint.nasID, tunnelID: header.tunnelID, sessionID: header.sessionID}),
		network:          assignment.NetworkLifetime,
		endpoint:         res.endpoint,
		startTime:        header.startTime,
		cancel:           cancel,
		ended:            make(chan struct{}),
		finished:         res.finished,
	}
	base, err := assignment.BaselineCounters.Counters()
	if err != nil {
		sess.countersInvalid.Store(true)
		recordCountersOmitted(sess, "PPP could not read the counter baseline when the session's network started", err)
	} else {
		sess.counterBase = acctTotals(base)
	}
	return sess, ctx, interval
}

func (a *radiusAcct) runReservedAccounting(res *acctReservation) {
	defer close(res.finished)
	defer res.endpoint.release()
	defer res.cancel()

	_, err := res.receipt.Assignment(res.ctx)
	if err != nil {
		a.mu.Lock()
		if !res.detached {
			a.removePendingLocked(res)
		}
		a.mu.Unlock()
		return
	}

	// Re-read the confirmed assignment metadata cleanly once promotion locks
	// a.mu so no EventBus callback can mutate header concurrently.
	assignment, assignErr := res.receipt.Assignment(context.Background())
	if assignErr != nil {
		a.mu.Lock()
		if !res.detached {
			a.removePendingLocked(res)
		}
		a.mu.Unlock()
		return
	}

	a.mu.Lock()
	if res.detached {
		a.mu.Unlock()
		return
	}
	header := res.header
	a.removePendingLocked(res)
	if header == nil {
		a.mu.Unlock()
		return
	}
	sess, sessCtx, interval := a.newSessionFromReservedLocked(res, header, assignment)
	earlyDown := res.earlyDown
	earlyCause := res.earlyCause
	earlyAt := res.earlyAt
	earlyAtValid := res.earlyAtValid
	if earlyDown {
		a.ending[sess] = struct{}{}
	} else {
		recordIssuedID(res.subscriberID, sess.acctSessID)
		a.sessions[res.subscriberID] = sess
	}
	a.mu.Unlock()

	if earlyDown {
		sess.endAt(earlyCause, earlyAt, earlyAtValid)
	}
	defer a.forgetEnding(sess)
	a.runAccountingBody(sessCtx, sess, interval)
}

func reportUnreservedCapacityRefusal(subscriberID string, limit int) {
	logger().Warn("l2tp-auth-radius: accounting capacity exhausted; rejecting unreserved assignment",
		"code", codeRADIUSAccountingCapacity,
		"subscriber", subscriberID,
		"limit", limit,
		"fix", accountingCapacityFix)
	report.RaiseErrorFixOnce(Name, codeRADIUSAccountingCapacity, subscriberID,
		report.FitMessage("RADIUS accounting capacity is exhausted; assignment skipped"),
		accountingCapacityFix, framedRouteEventWindow)
}
