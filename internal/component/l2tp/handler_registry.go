// Design: docs/research/l2tpv2-ze-integration.md -- handler registration pattern
// Related: handler.go -- AuthHandler, PoolHandler types

package l2tp

import (
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
)

// Prefix handlers remain L2TP-scoped (they use TunnelID/SessionID tuples).
// Auth and pool delegate to subscriber.
var (
	handlerMu      sync.RWMutex
	prefixHandler  PrefixHandler
	prefixReleaser PrefixReleaser
)

// AuthPriority orders registered subscriber authentication handlers. Lower
// non-zero values take precedence.
type AuthPriority = subscriber.AuthPriority

const (
	// AuthPriorityUnspecified marks an unset priority and is rejected on registration.
	AuthPriorityUnspecified = subscriber.AuthPriorityUnspecified
	// AuthPriorityRemote is the precedence slot for a configured remote AAA
	// backend such as RADIUS.
	AuthPriorityRemote = subscriber.AuthPriorityRemote
	// AuthPriorityLocal is the precedence slot for the local static user store.
	AuthPriorityLocal = subscriber.AuthPriorityLocal
)

// loginEndedRefusal answers a login that ended before its handler read it.
const loginEndedRefusal = "the login ended before it was decided"

// clearEarlierProfile removes the profile that an earlier login of the same
// session stored. An original login decides anew what the session may use. LCP can
// restart before the network phase, and then no teardown cleared the profile of
// the login before. A periodic re-authentication keeps the profile of its session.
func clearEarlierProfile(req ppp.EventAuthRequest) error {
	if !req.OriginalLogin() {
		return nil
	}
	return req.StoreProfile(func() { ClearSessionMetadata(req.SubscriberID) })
}

// RegisterAuthHandler delegates to subscriber.RegisterAuthHandler at priority,
// adapting the L2TP-typed handler to the subscriber type system. An original
// login reaches h with no profile stored for its session, whichever handler
// answered the login before. Safe for concurrent use.
func RegisterAuthHandler(priority AuthPriority, h AuthHandler) {
	if h == nil {
		subscriber.RegisterAuthHandler(priority, nil)
		return
	}
	subscriber.RegisterAuthHandler(priority, func(req ppp.EventAuthRequest, respond subscriber.AuthRespondFunc) subscriber.AuthResult {
		// refuse-by-default: guards EventAuthRequest -- the login ended or has an answer, so nothing is stored for it and the auth drain logs why PPP does not take the refusal.
		if err := clearEarlierProfile(req); err != nil {
			return subscriber.AuthResult{Accept: false, Message: loginEndedRefusal}
		}
		l2tpRespond := AuthRespondFunc(respond)
		r := h(req, l2tpRespond)
		return subscriber.AuthResult{
			Accept:           r.Accept,
			Message:          r.Message,
			AuthResponseBlob: r.AuthResponseBlob,
			Handled:          r.Handled,
		}
	})
}

// GetAuthHandler returns the highest-precedence registered auth handler
// adapted from the subscriber registry, or nil if none.
// Safe for concurrent use.
func GetAuthHandler() AuthHandler {
	sh := subscriber.GetAuthHandler()
	if sh == nil {
		return nil
	}
	return func(req ppp.EventAuthRequest, respond AuthRespondFunc) AuthResult {
		subRespond := subscriber.AuthRespondFunc(respond)
		r := sh(req, subRespond)
		return AuthResult{
			Accept:           r.Accept,
			Message:          r.Message,
			AuthResponseBlob: r.AuthResponseBlob,
			Handled:          r.Handled,
		}
	}
}

// UnregisterAuthHandler removes the auth handler registered at priority.
// Safe for concurrent use.
func UnregisterAuthHandler(priority AuthPriority) {
	subscriber.UnregisterAuthHandler(priority)
}

// RegisterPoolHandler delegates to subscriber.RegisterPoolHandler.
func RegisterPoolHandler(h PoolHandler) {
	if h == nil {
		return
	}
	subscriber.RegisterPoolHandler(subscriber.PoolHandler(h))
}

// GetPoolHandler returns the registered pool handler, or nil if none.
func GetPoolHandler() PoolHandler {
	sh := subscriber.GetPoolHandler()
	if sh == nil {
		return nil
	}
	return PoolHandler(sh)
}

// UnregisterPoolHandler removes the pool handler. Only for use in tests.
func UnregisterPoolHandler() {
	subscriber.UnregisterPoolHandler()
}

// RegisterPrefixHandler registers the production IPv6 prefix handler.
// Called from plugin init(). Ignores nil handlers.
func RegisterPrefixHandler(h PrefixHandler) {
	if h == nil {
		return
	}
	handlerMu.Lock()
	prefixHandler = h
	handlerMu.Unlock()
}

// GetPrefixHandler returns the registered prefix handler, or nil if none.
func GetPrefixHandler() PrefixHandler {
	handlerMu.RLock()
	h := prefixHandler
	handlerMu.RUnlock()
	return h
}

// RegisterPrefixReleaser registers the function that releases an IPv6
// prefix on a DHCPv6 Release or session teardown. Called from plugin init().
func RegisterPrefixReleaser(r PrefixReleaser) {
	if r == nil {
		return
	}
	handlerMu.Lock()
	prefixReleaser = r
	handlerMu.Unlock()
}

// GetPrefixReleaser returns the registered prefix releaser, or nil if none.
func GetPrefixReleaser() PrefixReleaser {
	handlerMu.RLock()
	r := prefixReleaser
	handlerMu.RUnlock()
	return r
}

// BindPrefixDelegation binds one session's DHCPv6-PD server to the registered
// prefix handler and releaser, keyed by req.SubscriberID: the pool records
// each allocation under that ID and releases by it, so a DHCPv6 Release
// returns the prefix at once and the pool's session-down release then finds
// nothing left to free. With no handler registered it binds nothing, and the
// session answers every Solicit NoPrefixAvail. A DHCPv6 answer cannot carry
// the pool's reason for a refusal, so the refusal is logged and raised on the
// report bus with it, at most once per prefixRefusalWindow for the session.
// Safe for concurrent use.
func BindPrefixDelegation(req PrefixRequest, logger *slog.Logger) ppp.PrefixDelegation {
	handler := GetPrefixHandler()
	if handler == nil {
		return ppp.PrefixDelegation{}
	}
	refusals := &prefixRefusalLimiter{}
	delegation := ppp.PrefixDelegation{
		Allocate: func() (netip.Prefix, bool) {
			result := handler(req)
			if !result.OK {
				refusals.report(logger, req, result.Reason, time.Now())
				return netip.Prefix{}, false
			}
			return result.Prefix, true
		},
	}
	if releaser := GetPrefixReleaser(); releaser != nil {
		delegation.Release = func(netip.Prefix) { releaser(req.SubscriberID) }
	}
	return delegation
}
