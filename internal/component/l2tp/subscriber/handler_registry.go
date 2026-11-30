// Design: docs/architecture/l2tp/subscriber-session-model.md -- transport-generic handler registries

package subscriber

import (
	"context"
	"sync"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// AuthRespondFunc delivers an auth decision asynchronously.
type AuthRespondFunc func(accept bool, message string, authResponseBlob []byte) error

// AuthResult carries the auth handler's decision.
type AuthResult struct {
	Accept           bool
	Message          string
	AuthResponseBlob []byte
	Handled          bool
}

// AuthPriority orders registered subscriber authentication handlers. Lower
// non-zero values take precedence, matching internal/component/aaa's priority
// convention. Zero (AuthPriorityUnspecified) is invalid so an unset priority
// cannot silently claim highest precedence.
type AuthPriority uint8

const (
	// AuthPriorityUnspecified marks an unset priority and is rejected on registration.
	AuthPriorityUnspecified AuthPriority = 0
	// AuthPriorityRemote is the precedence slot for a configured remote AAA
	// backend such as RADIUS.
	AuthPriorityRemote AuthPriority = 50
	// AuthPriorityLocal is the precedence slot for the local static user store.
	AuthPriorityLocal AuthPriority = 200
)

// AuthHandler validates PPP credentials and returns a decision.
type AuthHandler func(req ppp.EventAuthRequest, respond AuthRespondFunc) AuthResult

// PoolHandler allocates an IP address for a PPP session.
type PoolHandler func(req ppp.EventIPRequest) ppp.IPResponseArgs

// ShaperHandler is called on session-up to apply traffic shaping.
type ShaperHandler func(iface string, downloadRate, uploadRate uint64)

var (
	handlerMu         sync.RWMutex
	authHandlers      = make(map[AuthPriority]AuthHandler)
	activeAuthHandler AuthHandler
	poolHandler       PoolHandler
	shaperHndlr       ShaperHandler
)

// RegisterAuthHandler installs h at priority and recomputes the active auth
// handler (lowest non-zero priority wins). Nil handlers are ignored without
// altering existing slots. Passing AuthPriorityUnspecified panics with BUG.
// Safe for concurrent use.
func RegisterAuthHandler(priority AuthPriority, h AuthHandler) {
	if priority == AuthPriorityUnspecified {
		panic("BUG: subscriber: auth handler priority must be specified")
	}
	if h == nil {
		return
	}
	handlerMu.Lock()
	authHandlers[priority] = h
	activeAuthHandler = selectActiveAuthHandlerLocked()
	handlerMu.Unlock()
}

// GetAuthHandler returns the registered auth handler with the highest
// precedence (lowest non-zero AuthPriority), or nil when none is registered.
// Safe for concurrent use.
func GetAuthHandler() AuthHandler {
	handlerMu.RLock()
	h := activeAuthHandler
	handlerMu.RUnlock()
	return h
}

// UnregisterAuthHandler removes the auth handler at priority and recomputes
// the active auth handler from the remaining registered slots.
// Safe for concurrent use.
func UnregisterAuthHandler(priority AuthPriority) {
	if priority == AuthPriorityUnspecified {
		return
	}
	handlerMu.Lock()
	delete(authHandlers, priority)
	activeAuthHandler = selectActiveAuthHandlerLocked()
	handlerMu.Unlock()
}

func selectActiveAuthHandlerLocked() AuthHandler {
	var bestPriority AuthPriority
	var best AuthHandler
	for priority, handler := range authHandlers {
		if best == nil {
			bestPriority = priority
			best = handler
			continue
		}
		if priority < bestPriority {
			bestPriority = priority
			best = handler
		}
	}
	return best
}

func RegisterPoolHandler(h PoolHandler) {
	if h == nil {
		return
	}
	handlerMu.Lock()
	poolHandler = h
	handlerMu.Unlock()
}

func GetPoolHandler() PoolHandler {
	handlerMu.RLock()
	h := poolHandler
	handlerMu.RUnlock()
	return h
}

func UnregisterPoolHandler() {
	handlerMu.Lock()
	poolHandler = nil
	handlerMu.Unlock()
}

func RegisterShaperHandler(h ShaperHandler) {
	if h == nil {
		return
	}
	handlerMu.Lock()
	shaperHndlr = h
	handlerMu.Unlock()
}

func GetShaperHandler() ShaperHandler {
	handlerMu.RLock()
	h := shaperHndlr
	handlerMu.RUnlock()
	return h
}

func unregisterShaperHandler() {
	handlerMu.Lock()
	shaperHndlr = nil
	handlerMu.Unlock()
}

// CounterCapture reads the octet and packet counters of one network lifetime
// of one session. Counters answers the PPP driver's live reading while that
// network lives. TerminalCounters answers the sample PPP took when the network
// ended, so a Stop can carry the counters of a session that is already gone;
// it MUST be awaited off the EventBus publication callback, and its caller
// MUST bound it with ctx. Both answer an error rather than a zero counter
// when they cannot read.
type CounterCapture interface {
	Counters() (ppp.SessionCounters, error)
	TerminalCounters(ctx context.Context) (l2tpevents.TrafficSample, error)
}

// CounterSource binds the counter capture of session's network lifetime
// network. It answers an error when the transport cannot bind that network
// (the session is gone, or the lifetime is not the one it holds). The caller
// MUST NOT call it on the EventBus publication callback: a transport may
// take its own lock to bind the capture. session is lent for the call only:
// the source reads the fields that select the session and MUST NOT retain or
// mutate it, and the caller MUST NOT pass nil.
type CounterSource func(session *Session, network l2tpevents.NetworkLifetime) (CounterCapture, error)

// DisconnectHandler ends session, which a RADIUS Disconnect-Request named,
// with cause as its Acct-Terminate-Cause and reason in its log line. It
// answers nil once the transport has removed the session context, and an
// error when it could not (RFC 5176 Section 3.5, Error-Cause 504). The caller
// MUST bound it with ctx.
type DisconnectHandler func(
	ctx context.Context, session Session, cause l2tpevents.TerminateCause, reason string,
) error

// The counter sources and disconnect handlers are keyed by access type, so
// each transport owns its own slot. A one-slot registry, like the pool and
// shaper slots above, would be won by whichever transport registered last.
var (
	counterSources     = make(map[AccessType]CounterSource)
	disconnectHandlers = make(map[AccessType]DisconnectHandler)
)

// RegisterCounterSource installs source as the counter source of every
// session of access. The transport that owns access registers it, and MUST
// call UnregisterCounterSource when it stops. A nil source is ignored, as for
// the handlers above. An empty access type panics with BUG: only a Ze defect
// registers a source for no transport. Safe for concurrent use.
func RegisterCounterSource(access AccessType, source CounterSource) {
	if access == "" {
		panic("BUG: subscriber: counter source access type must be specified")
	}
	if source == nil {
		return
	}
	handlerMu.Lock()
	counterSources[access] = source
	handlerMu.Unlock()
}

// GetCounterSource answers the counter source registered for access. False
// means no transport registered one, and the caller MUST treat the session's
// counters as unreadable, never as zero. Safe for concurrent use.
func GetCounterSource(access AccessType) (CounterSource, bool) {
	handlerMu.RLock()
	source, found := counterSources[access]
	handlerMu.RUnlock()
	return source, found
}

// UnregisterCounterSource removes the counter source of access. It MUST be
// called by the transport that registered it, when that transport stops.
// Safe for concurrent use.
func UnregisterCounterSource(access AccessType) {
	handlerMu.Lock()
	delete(counterSources, access)
	handlerMu.Unlock()
}

// RegisterDisconnectHandler installs handler as the Disconnect-Request
// teardown of every session of access. The transport that owns access
// registers it, and MUST call UnregisterDisconnectHandler when it stops. A nil
// handler is ignored, as for the handlers above. An empty access type panics
// with BUG. Safe for concurrent use.
func RegisterDisconnectHandler(access AccessType, handler DisconnectHandler) {
	if access == "" {
		panic("BUG: subscriber: disconnect handler access type must be specified")
	}
	if handler == nil {
		return
	}
	handlerMu.Lock()
	disconnectHandlers[access] = handler
	handlerMu.Unlock()
}

// GetDisconnectHandler answers the disconnect handler registered for access.
// False means that transport registered none, and the caller ends the
// session by its own route or refuses the request. Safe for concurrent use.
func GetDisconnectHandler(access AccessType) (DisconnectHandler, bool) {
	handlerMu.RLock()
	handler, found := disconnectHandlers[access]
	handlerMu.RUnlock()
	return handler, found
}

// UnregisterDisconnectHandler removes the disconnect handler of access. It
// MUST be called by the transport that registered it, when that transport
// stops. Safe for concurrent use.
func UnregisterDisconnectHandler(access AccessType) {
	handlerMu.Lock()
	delete(disconnectHandlers, access)
	handlerMu.Unlock()
}
