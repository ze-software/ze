// Design: docs/architecture/l2tp/l2tp-9-observer.md -- PPP tells the observer when it sends echoes
// Related: reactor_kernel.go -- handleSessionUp, handleSessionParamsChanged, handleEchoUnsupported
// Related: session_capture_observer_linux_test.go -- cqmAPINativeAdmission
//go:build linux

package l2tp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// TestReactorTellsTheObserverWhenEchoesAreSent follows one real PPP session
// through the reactor. No echo is answered, so a loss of one means that the
// observer counts echoes, and an unknown loss that it does not.
//
// VALIDATES: session-up starts the count of due echoes, a renegotiated LCP
// starts it again, and a peer that rejects Echo-Request ends it.
// PREVENTS: an observer that never hears one of the three from the reactor.
func TestReactorTellsTheObserverWhenEchoesAreSent(t *testing.T) {
	observer, _ := newObserverFixture(t, observerConfig{
		MaxSessions: 1, EventRingSize: 4, MaxLogins: 1, BucketCount: 2, EchoInterval: time.Millisecond,
	})
	bus := newCQMNativeBus(t)
	(&Subsystem{observer: observer}).wireObserverSubscriptions(bus)
	admitted := cqmAPINativeAdmission(t, observer, bus)
	birth := admitted.session.Birth()
	control := admitted.wire.opened.Control
	require.Eventually(t, func() bool {
		loss := observer.EchoState("alice").LossRatio
		if loss == nil {
			return false
		}
		return *loss == 1
	}, orderTestBound, time.Millisecond, "session-up did not start the count")

	startedAt := func() time.Time {
		observer.mu.Lock()
		defer observer.mu.Unlock()
		return observer.logins["alice"].echoFrom
	}
	first := startedAt()
	admitted.reactor.handlePPPEvent(ppp.EventSessionParamsChanged{
		TunnelID: 17, SessionID: 7, Birth: birth, SubscriberID: birth.String(), Control: control, MTU: 1400,
	})
	require.True(t, startedAt().After(first), "the renegotiated LCP did not start the count again")

	admitted.reactor.handlePPPEvent(ppp.EventEchoUnsupported{
		TunnelID: 17, SessionID: 7, Birth: birth, SubscriberID: birth.String(), Control: control,
	})
	require.Nil(t, observer.EchoState("alice").LossRatio, "the rejected Echo-Request did not end the count")
}
