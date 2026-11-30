// Design: docs/architecture/l2tp/subscriber-session-model.md -- handler registry tests

package subscriber

import (
	"context"
	"sync"
	"testing"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

func clearAuthHandlersForTest(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		UnregisterAuthHandler(AuthPriorityRemote)
		UnregisterAuthHandler(AuthPriorityLocal)
	})
}

func TestAuthHandlerRegistration(t *testing.T) {
	clearAuthHandlersForTest(t)

	if GetAuthHandler() != nil {
		t.Fatal("expected nil auth handler before registration")
	}

	called := false
	RegisterAuthHandler(AuthPriorityLocal, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		called = true
		return AuthResult{Accept: true}
	})

	h := GetAuthHandler()
	if h == nil {
		t.Fatal("expected non-nil auth handler after registration")
	}

	h(ppp.EventAuthRequest{}, nil)
	if !called {
		t.Fatal("auth handler was not called")
	}

	UnregisterAuthHandler(AuthPriorityLocal)
	if GetAuthHandler() != nil {
		t.Fatal("expected nil after unregister")
	}
}

func TestAuthHandlerNilIgnored(t *testing.T) {
	clearAuthHandlersForTest(t)

	called := false
	RegisterAuthHandler(AuthPriorityLocal, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		called = true
		return AuthResult{}
	})
	RegisterAuthHandler(AuthPriorityLocal, nil)

	h := GetAuthHandler()
	if h == nil {
		t.Fatal("nil registration should not clear existing handler")
	}
	h(ppp.EventAuthRequest{}, nil)
	if !called {
		t.Fatal("original handler should still be active")
	}
}

// VALIDATES: AuthPriorityRemote wins over AuthPriorityLocal when local
// registers first, and unregistering remote immediately falls back to local.
// PREVENTS: a single-slot auth registry where removing RADIUS leaves no
// handler or requires snapshotting a prior closure.
func TestAuthHandlerPrecedenceLocalThenRemote(t *testing.T) {
	clearAuthHandlersForTest(t)

	RegisterAuthHandler(AuthPriorityLocal, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		return AuthResult{Accept: true, Message: "local"}
	})
	RegisterAuthHandler(AuthPriorityRemote, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		return AuthResult{Accept: true, Message: "radius"}
	})

	got := GetAuthHandler()
	if got == nil {
		t.Fatal("expected active auth handler")
	}
	if res := got(ppp.EventAuthRequest{}, nil); res.Message != "radius" {
		t.Fatalf("got handler %q, want radius", res.Message)
	}

	UnregisterAuthHandler(AuthPriorityRemote)
	got = GetAuthHandler()
	if got == nil {
		t.Fatal("expected local fallback after unregistering remote")
	}
	if res := got(ppp.EventAuthRequest{}, nil); res.Message != "local" {
		t.Fatalf("after removing remote got handler %q, want local", res.Message)
	}

	UnregisterAuthHandler(AuthPriorityLocal)
	if GetAuthHandler() != nil {
		t.Fatal("expected nil when no auth handlers are registered")
	}
}

// VALIDATES: AuthPriorityRemote still wins when AuthPriorityLocal registers
// AFTER AuthPriorityRemote, proving precedence does not depend on init or
// configure timing.
// PREVENTS: last-write-wins where a late local registration silently steals
// subscriber authentication from configured RADIUS.
func TestAuthHandlerPrecedenceRemoteThenLocal(t *testing.T) {
	clearAuthHandlersForTest(t)

	RegisterAuthHandler(AuthPriorityRemote, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		return AuthResult{Accept: true, Message: "radius"}
	})
	RegisterAuthHandler(AuthPriorityLocal, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		return AuthResult{Accept: true, Message: "local"}
	})

	got := GetAuthHandler()
	if got == nil {
		t.Fatal("expected active auth handler")
	}
	if res := got(ppp.EventAuthRequest{}, nil); res.Message != "radius" {
		t.Fatalf("remote-then-local got handler %q, want radius", res.Message)
	}

	UnregisterAuthHandler(AuthPriorityRemote)
	got = GetAuthHandler()
	if got == nil {
		t.Fatal("expected local fallback after unregistering remote")
	}
	if res := got(ppp.EventAuthRequest{}, nil); res.Message != "local" {
		t.Fatalf("after removing remote got handler %q, want local", res.Message)
	}
}

// VALIDATES: AuthPriorityUnspecified (zero) is rejected with a BUG panic so
// an unset priority can never claim the lowest numeric value.
func TestAuthHandlerUnspecifiedPriorityPanics(t *testing.T) {
	clearAuthHandlersForTest(t)

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for AuthPriorityUnspecified")
		}
	}()
	RegisterAuthHandler(AuthPriorityUnspecified, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		return AuthResult{}
	})
}

// VALIDATES: concurrent registration, unregistration and lookup of prioritized
// auth handlers are race-free under -race.
func TestAuthHandlerConcurrentAccess(t *testing.T) {
	clearAuthHandlersForTest(t)

	RegisterAuthHandler(AuthPriorityLocal, func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		return AuthResult{Accept: true, Message: "local"}
	})
	remote := func(_ ppp.EventAuthRequest, _ AuthRespondFunc) AuthResult {
		return AuthResult{Accept: true, Message: "radius"}
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200 {
			RegisterAuthHandler(AuthPriorityRemote, remote)
			UnregisterAuthHandler(AuthPriorityRemote)
		}
	})
	wg.Go(func() {
		for range 200 {
			h := GetAuthHandler()
			if h == nil {
				t.Error("local handler should always remain active while remote toggles")
				return
			}
			msg := h(ppp.EventAuthRequest{}, nil).Message
			if msg != "local" && msg != "radius" {
				t.Errorf("unexpected handler message %q", msg)
				return
			}
		}
	})
	wg.Wait()
}

func TestPoolHandlerRegistration(t *testing.T) {
	defer UnregisterPoolHandler()

	if GetPoolHandler() != nil {
		t.Fatal("expected nil pool handler before registration")
	}

	called := false
	RegisterPoolHandler(func(_ ppp.EventIPRequest) ppp.IPResponseArgs {
		called = true
		return ppp.IPResponseArgs{Accept: true}
	})

	h := GetPoolHandler()
	if h == nil {
		t.Fatal("expected non-nil pool handler after registration")
	}
	h(ppp.EventIPRequest{})
	if !called {
		t.Fatal("pool handler was not called")
	}
}

func TestShaperHandlerRegistration(t *testing.T) {
	defer unregisterShaperHandler()

	if GetShaperHandler() != nil {
		t.Fatal("expected nil shaper handler before registration")
	}

	called := false
	RegisterShaperHandler(func(_ string, _, _ uint64) {
		called = true
	})

	h := GetShaperHandler()
	if h == nil {
		t.Fatal("expected non-nil shaper handler after registration")
	}
	h("ppp0", 1000, 500)
	if !called {
		t.Fatal("shaper handler was not called")
	}
}

// transportCapture is a CounterCapture that names the transport whose source
// bound it, so a test can tell which registered source answered.
type transportCapture struct {
	access  AccessType
	session string
	network l2tpevents.NetworkLifetime
}

func (c transportCapture) Counters() (ppp.SessionCounters, error) {
	return ppp.SessionCounters{}, nil
}

func (c transportCapture) TerminalCounters(context.Context) (l2tpevents.TrafficSample, error) {
	return l2tpevents.TrafficSample{}, nil
}

func clearAccessRegistriesForTest(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		UnregisterCounterSource(AccessL2TP)
		UnregisterCounterSource(AccessPPPoE)
		UnregisterDisconnectHandler(AccessL2TP)
		UnregisterDisconnectHandler(AccessPPPoE)
	})
}

func captureSourceFor(access AccessType) CounterSource {
	return func(session *Session, network l2tpevents.NetworkLifetime) (CounterCapture, error) {
		return transportCapture{access: access, session: session.ID, network: network}, nil
	}
}

// VALIDATES: AC-24 -- L2TP and PPPoE register their counter sources side by
// side, each lookup answers the source of its own access type with the session
// and network lifetime it was asked for, and an access type no transport
// registered answers "no source" rather than a zero counter.
// PREVENTS: one transport's registration replacing the other's, as a one-slot
// registry won by link order would, so one transport's records would carry the
// other's counters or none.
func TestCounterSourceKeyedByAccessType(t *testing.T) {
	clearAccessRegistriesForTest(t)

	if _, found := GetCounterSource(AccessPPPoE); found {
		t.Fatal("a PPPoE counter source answered before any registration")
	}

	RegisterCounterSource(AccessL2TP, captureSourceFor(AccessL2TP))
	if _, found := GetCounterSource(AccessPPPoE); found {
		t.Fatal("the L2TP registration answered a PPPoE lookup")
	}
	RegisterCounterSource(AccessPPPoE, captureSourceFor(AccessPPPoE))

	network, err := l2tpevents.NetworkLifetime{}.Next()
	if err != nil {
		t.Fatalf("network lifetime: %v", err)
	}
	for _, access := range []AccessType{AccessL2TP, AccessPPPoE} {
		source, found := GetCounterSource(access)
		if !found {
			t.Fatalf("%s: no counter source after registration", access)
		}
		captured, err := source(&Session{ID: string(access) + "-session", AccessType: access}, network)
		if err != nil {
			t.Fatalf("%s: bind: %v", access, err)
		}
		bound, ok := captured.(transportCapture)
		if !ok {
			t.Fatalf("%s: capture is %T, want transportCapture", access, captured)
		}
		if bound.access != access {
			t.Fatalf("%s lookup answered the %s source", access, bound.access)
		}
		if bound.session != string(access)+"-session" {
			t.Fatalf("%s: source bound session %q", access, bound.session)
		}
		if bound.network != network {
			t.Fatalf("%s: source bound network %v, want %v", access, bound.network, network)
		}
	}

	if _, found := GetCounterSource(AccessType("ipoe")); found {
		t.Fatal("an unregistered access type answered a counter source")
	}

	UnregisterCounterSource(AccessPPPoE)
	if _, found := GetCounterSource(AccessPPPoE); found {
		t.Fatal("the PPPoE counter source survived its unregistration")
	}
	if _, found := GetCounterSource(AccessL2TP); !found {
		t.Fatal("unregistering PPPoE removed the L2TP counter source")
	}
}

// VALIDATES: AC-15 -- a DisconnectHandler registered for PPPoE answers a
// PPPoE lookup only and receives the session, cause and reason it is called
// with; L2TP registers none, so its lookup answers "no handler" and the CoA
// listener keeps its own captured-session teardown for it.
// PREVENTS: a PPPoE registration answering an L2TP Disconnect-Request, which
// would send PADT teardown to a session PPPoE does not own.
func TestDisconnectHandlerKeyedByAccessType(t *testing.T) {
	clearAccessRegistriesForTest(t)

	var ended Session
	var endedCause l2tpevents.TerminateCause
	RegisterDisconnectHandler(AccessPPPoE, func(
		_ context.Context, session Session, cause l2tpevents.TerminateCause, _ string,
	) error {
		ended = session
		endedCause = cause
		return nil
	})

	if _, found := GetDisconnectHandler(AccessL2TP); found {
		t.Fatal("the PPPoE disconnect handler answered an L2TP lookup")
	}
	handler, found := GetDisconnectHandler(AccessPPPoE)
	if !found {
		t.Fatal("no PPPoE disconnect handler after registration")
	}
	target := Session{ID: "pppoe-3-7", AccessType: AccessPPPoE}
	if err := handler(context.Background(), target, l2tpevents.TerminateCauseAdminReset, "test"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if ended.ID != target.ID {
		t.Fatalf("handler ended session %q, want %q", ended.ID, target.ID)
	}
	if endedCause != l2tpevents.TerminateCauseAdminReset {
		t.Fatalf("handler got cause %v, want Admin Reset", endedCause)
	}

	UnregisterDisconnectHandler(AccessPPPoE)
	if _, found := GetDisconnectHandler(AccessPPPoE); found {
		t.Fatal("the PPPoE disconnect handler survived its unregistration")
	}
}

// VALIDATES: a registration that names no access type is a Ze defect and
// panics with BUG, as an unspecified auth priority does.
// PREVENTS: a source or handler filed under the empty access type, which no
// session lookup could reach.
func TestAccessKeyedRegistrationRefusesEmptyAccessType(t *testing.T) {
	clearAccessRegistriesForTest(t)

	for name, register := range map[string]func(){
		"counter source": func() { RegisterCounterSource("", captureSourceFor(AccessPPPoE)) },
		"disconnect handler": func() {
			RegisterDisconnectHandler("", func(context.Context, Session, l2tpevents.TerminateCause, string) error {
				return nil
			})
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("%s: registration under an empty access type did not panic", name)
				}
			}()
			register()
		}()
	}
}
