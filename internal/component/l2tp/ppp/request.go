// Design: docs/architecture/l2tp/subscriber-session-model.md -- exact provider-request lifetimes
// Related: auth.go, ncp.go -- request minting and retirement at each wait
// Related: manager.go -- admitted-worker check before delivering any answer

package ppp

import (
	"errors"
	"slices"
	"sync"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

// Each wait owns a fresh buffered-one channel. A retained provider capability
// never acquires another wait's channel, even when the PPP worker is unchanged.
// The actual emitter alone constructs these private immutable bindings.
type authRequest struct {
	control      SessionControl
	subscriberID string
	// Immutable link to the actual initial L2TP auth round, not its answer wait.
	admission *authAdmissionBinding
	// original marks a login that decides what the session may use: its network
	// phase has not started. It is the first round, and also a round after LCP
	// restarted before then. A round of an established session is periodic.
	original bool
	// profileAllowed marks the original credentialed round, the only one
	// whose answer may carry a subscriber profile (framed routes, Framed-MTU).
	profileAllowed bool
	answers        chan authResponseMsg
	mu             sync.Mutex
	waiting        bool
	answered       bool
	framedRoutes   []l2tpevents.FramedRoute
	// framedMTU is the staged RFC 2865 Section 5.12 Framed-MTU, from 68 to
	// 65535; zero means the provider staged none.
	framedMTU uint16
}

// ErrFramedMTUBelowIPv4 refuses a staged Framed-MTU below the IPv4 minimum:
// the provider MUST resolve the value to at least MinIPv4MRU first, so the
// session never configures an interface IPv4 cannot use.
var ErrFramedMTUBelowIPv4 = errors.New("ppp: staged Framed-MTU is below the IPv4 minimum 68")

type ipRequest struct {
	control      SessionControl
	subscriberID string
	family       AddressFamily
	answers      chan ipResponseMsg
	mu           sync.Mutex
	waiting      bool
	answered     bool
}

func newAuthRequest(control SessionControl, subscriberID string) *authRequest {
	return &authRequest{control: control, subscriberID: subscriberID,
		answers: make(chan authResponseMsg, 1), waiting: true}
}

func newIPRequest(control SessionControl, subscriberID string, family AddressFamily) *ipRequest {
	return &ipRequest{control: control, subscriberID: subscriberID, family: family,
		answers: make(chan ipResponseMsg, 1), waiting: true}
}

// Retirement runs on every wait exit, including LCP interruption, timeout,
// cancellation and a consumed decision. Channels stay open: a retained provider
// receives an explicit expired result instead of racing a close or future wait.
func (pending *authRequest) retire() {
	pending.mu.Lock()
	pending.waiting = false
	pending.framedRoutes = nil
	pending.framedMTU = 0
	pending.mu.Unlock()
}

func (pending *ipRequest) retire() {
	pending.mu.Lock()
	pending.waiting = false
	pending.mu.Unlock()
}

// validLocked checks the immutable binding and its public event snapshot.
// Caller MUST hold pending.mu and MUST distinguish an already answered wait.
func (request EventAuthRequest) validLocked() bool {
	if request.Control != request.pending.control {
		return false
	}
	if request.SubscriberID != request.pending.subscriberID {
		return false
	}
	return request.pending.waiting
}

func (request EventIPRequest) validLocked() bool {
	if request.Control != request.pending.control {
		return false
	}
	if request.SubscriberID != request.pending.subscriberID {
		return false
	}
	if request.Family != request.pending.family {
		return false
	}
	return request.pending.waiting
}

// expiredLocked answers why a request that validLocked refuses takes no answer:
// it had its answer, or its wait ended without one. Caller MUST hold pending.mu.
func (request EventAuthRequest) expiredLocked() error {
	if request.pending.answered {
		return ErrLoginAnswered
	}
	return ErrRequestExpired
}

// Active reports whether this exact emitted request can still accept its first
// answer on a live admitted worker. It grants no authority by itself: delivery
// rechecks under the pending mutex. Synthetic and retired requests are inactive.
func (request EventAuthRequest) Active() bool {
	if request.pending == nil {
		return false
	}
	request.pending.mu.Lock()
	defer request.pending.mu.Unlock()
	if !request.validLocked() {
		return false
	}
	if request.pending.answered {
		return false
	}
	return request.Control.Active()
}

// OriginalLogin reports whether this request decides what its session may use,
// so nothing an earlier login of the same session was given applies any more.
// It is false for a periodic round, and for a request PPP did not emit.
func (request EventAuthRequest) OriginalLogin() bool {
	if request.pending == nil {
		return false
	}
	return request.pending.original
}

// StageFramedRoutes copies the bounded, validated profile for the original
// credentialed authentication round of an L2TP or PPPoE session, which the
// session installs through its interface. The provider MUST call this before
// replying Accept. Other kinds of authentication do not stage a route profile.
// Safe for concurrent use. A zero or expired eligible request cannot stage.
func (request EventAuthRequest) StageFramedRoutes(framedRoutes []l2tpevents.FramedRoute) error {
	return request.stageProfile(func(pending *authRequest) {
		pending.framedRoutes = slices.Clone(framedRoutes)
	})
}

// StageFramedMTU stages the RFC 2865 Section 5.12 Framed-MTU of the original
// credentialed authentication round, which the session uses to lower the IP
// MTU of its interface (pppSession.interfaceMTU). The provider MUST resolve
// the value to at least MinIPv4MRU and MUST call this before replying Accept.
// Other kinds of authentication do not stage it. Safe for concurrent use.
func (request EventAuthRequest) StageFramedMTU(mtu uint16) error {
	if mtu < MinIPv4MRU {
		return ErrFramedMTUBelowIPv4
	}
	return request.stageProfile(func(pending *authRequest) {
		pending.framedMTU = mtu
	})
}

// stageProfile runs store under the wait's mutex when this exact request may
// still carry a profile. A round that may not carry one stages nothing and is
// no error, so a provider stages the same way for every round.
func (request EventAuthRequest) stageProfile(store func(*authRequest)) error {
	pending := request.pending
	if pending == nil {
		return ErrRequestExpired
	}
	if !pending.profileAllowed {
		return nil
	}
	pending.mu.Lock()
	defer pending.mu.Unlock()
	if err := request.acceptableLocked(); err != nil {
		return err
	}
	store(pending)
	return nil
}

// acceptableLocked reports why this exact request can no longer take its first
// answer, and nil while it can. Caller MUST hold pending.mu.
func (request EventAuthRequest) acceptableLocked() error {
	if !request.validLocked() {
		return request.expiredLocked()
	}
	if request.pending.answered {
		return ErrAuthResponsePending
	}
	if !request.Control.Active() {
		return ErrRequestExpired
	}
	return nil
}

// LoginEnded reports whether err says that a login no longer waits for an answer
// because its round, its session or the PPP driver ended. A subscriber who leaves
// while its login is decided causes that, so it is no fault. err comes from
// Driver.AuthResponse, StoreProfile or a Stage call. ErrAuthResponsePending and
// ErrLoginAnswered are not such errors: a second answer to one login is a defect
// of its handler, also when the wait or the session ended after the first.
func LoginEnded(err error) bool {
	if errors.Is(err, ErrLoginAnswered) {
		return false
	}
	for _, ended := range [...]error{ErrRequestExpired, ErrSessionNotFound, ErrSessionAttemptCanceled, ErrDriverStopped} {
		if errors.Is(err, ended) {
			return true
		}
	}
	return false
}

// StoreProfile runs store, which records this login's Access-Accept profile
// outside PPP under SubscriberID, or clears the one before it. It runs only
// while the login still waits for its answer. After an error store did not run:
// the session ended or was answered, so the profile has no session, and a later
// session can hold the same ID.
//
// The session's end cannot fall between the check and store. PPP retires the
// wait before it publishes the end, and a transport cancels the attempt before
// it removes the session. Each takes a mutex held here, so the transport clears
// the profile after store returned. store MUST NOT block or call into PPP.
// Safe for concurrent use.
func (request EventAuthRequest) StoreProfile(store func()) error {
	if request.pending == nil {
		return ErrRequestExpired
	}
	request.pending.mu.Lock()
	defer request.pending.mu.Unlock()
	if err := request.acceptableLocked(); err != nil {
		return err
	}
	return request.Control.Attempt().whileNotCanceled(store)
}

func (request EventIPRequest) Active() bool {
	if request.pending == nil {
		return false
	}
	request.pending.mu.Lock()
	defer request.pending.mu.Unlock()
	if !request.validLocked() {
		return false
	}
	if request.pending.answered {
		return false
	}
	return request.Control.Active()
}

// answer enqueues only for the actual emitted request. Driver first validates
// admitted-worker authority; no request constructor or current-key fallback is
// exported. The private mutex serializes answers with the wait's retirement.
func (request EventAuthRequest) answer(decision authResponseMsg) error {
	if request.pending == nil {
		return ErrRequestExpired
	}
	request.pending.mu.Lock()
	defer request.pending.mu.Unlock()
	if !request.validLocked() {
		return request.expiredLocked()
	}
	if request.pending.answered {
		return ErrAuthResponsePending
	}
	if decision.accept {
		decision.framedRoutes = request.pending.framedRoutes
		decision.framedMTU = request.pending.framedMTU
	}
	select {
	case request.pending.answers <- decision:
		request.pending.answered = true
		request.pending.framedRoutes = nil
		request.pending.framedMTU = 0
		return nil
	default:
		return ErrAuthResponsePending
	}
}

func (request EventIPRequest) answer(decision ipResponseMsg) error {
	if request.pending == nil {
		return ErrRequestExpired
	}
	request.pending.mu.Lock()
	defer request.pending.mu.Unlock()
	if !request.validLocked() {
		return ErrRequestExpired
	}
	if request.pending.answered {
		return ErrIPResponsePending
	}
	if decision.family != request.pending.family {
		return ErrIPResponseFamilyMismatch
	}
	select {
	case request.pending.answers <- decision:
		request.pending.answered = true
		return nil
	default:
		return ErrIPResponsePending
	}
}

// lockAuthRequest fences a request-derived relay action against retirement.
// Success leaves pending.mu held. The caller MUST unlock it after the action,
// before joining a worker whose wait's deferred retirement takes this mutex.
func (d *Driver) lockAuthRequest(request EventAuthRequest) (*pppSession, error) {
	if request.pending == nil {
		return nil, ErrRequestExpired
	}
	request.pending.mu.Lock()
	if !request.validLocked() {
		request.pending.mu.Unlock()
		return nil, ErrRequestExpired
	}
	if request.pending.answered {
		request.pending.mu.Unlock()
		return nil, ErrRequestExpired
	}
	session, err := d.liveSession(request.Control)
	if err != nil {
		request.pending.mu.Unlock()
		return nil, err
	}
	return session, nil
}

// retireProviderRequests runs on the PPP worker before LCP-down cleanup or final
// down publication can block. Retirement only at the await's return would let
// a provider enqueue after a timeout was published or teardown had begun.
// Callers outside the worker cancel via SessionControl.
func (session *pppSession) retireProviderRequests() {
	if session.authRequest != nil {
		session.authRequest.retire()
	}
	if session.ipRequest != nil {
		session.ipRequest.retire()
	}
}
