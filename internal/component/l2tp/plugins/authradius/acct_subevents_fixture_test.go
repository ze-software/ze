// Design: docs/architecture/l2tp/subscriber-session-model.md -- PPPoE accounting on subscriber events
// Related: acct_unit_capture_test.go -- the unit capture a registered source answers
// Related: acct_subevents_test.go -- the tests that drive accounting through these fixtures

package l2tpauthradius

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/pkg/ze"
)

// useCounterSource registers source as the counter source of access until t
// ends, then restores what was registered before. Install it before the
// accountant, so it is restored after the accounting tasks join.
func useCounterSource(t *testing.T, access subscriber.AccessType, source subscriber.CounterSource) {
	t.Helper()
	saved, registered := subscriber.GetCounterSource(access)
	subscriber.RegisterCounterSource(access, source)
	t.Cleanup(func() {
		if registered {
			subscriber.RegisterCounterSource(access, saved)
			return
		}
		subscriber.UnregisterCounterSource(access)
	})
}

// fixedCounterSource answers capture for every bind, and counts the binds.
func fixedCounterSource(capture subscriber.CounterCapture, binds *atomic.Int32) subscriber.CounterSource {
	return func(*subscriber.Session, l2tpevents.NetworkLifetime) (subscriber.CounterCapture, error) {
		binds.Add(1)
		return capture, nil
	}
}

// settableUnit is a unit capture whose live reading the test sets.
type settableUnit struct {
	*acctUnitCapture
	mu      sync.Mutex
	current ppp.SessionCounters
}

func newSettableUnit(current ppp.SessionCounters) *settableUnit {
	unit := &settableUnit{current: current}
	unit.acctUnitCapture = newAcctUnitCapture(func() (ppp.SessionCounters, error) {
		unit.mu.Lock()
		defer unit.mu.Unlock()
		return unit.current, nil
	})
	return unit
}

func (u *settableUnit) set(current ppp.SessionCounters) {
	u.mu.Lock()
	u.current = current
	u.mu.Unlock()
}

// pppoeAcctSession is the registry entry the PPPoE subsystem publishes for a
// session admitted on ifName (ifindex) under PPPoE session ID sid.
func pppoeAcctSession(ifindex int, ifName string, sid uint16, username string) subscriber.Session {
	return subscriber.Session{
		ID: subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifindex), sid), AccessType: subscriber.AccessPPPoE,
		State: subscriber.StateConfiguring, MAC: net.HardwareAddr{2, 0, 0, 0, byte(ifindex), byte(sid)},
		Username: username, AccessInterface: ifName, PPPoESID: sid, AccessIfIndex: ifindex,
		PppInterface: "ppp" + ifName,
	}
}

// l2tpAcctSession is the registry entry the L2TP bridge publishes for a
// session with subscriber ID id, tunnel tid and session sid.
func l2tpAcctSession(id string, tid, sid uint16, username string) subscriber.Session {
	return subscriber.Session{
		ID: id, AccessType: subscriber.AccessL2TP, State: subscriber.StateConfiguring,
		Username: username, TunnelID: tid, SessionID: sid, PppInterface: "ppp-l2tp",
	}
}

// acctBus delivers each emit synchronously to its subscribers, as the
// engine's bus delivers to an in-process plugin.
type acctBus struct {
	mu       sync.Mutex
	handlers map[string][]func(any)
}

var _ ze.EventBus = (*acctBus)(nil)

func newAcctBus() *acctBus { return &acctBus{handlers: make(map[string][]func(any))} }

func (b *acctBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	handlers := slices.Clone(b.handlers[namespace+"/"+eventType])
	b.mu.Unlock()
	for _, handler := range handlers {
		handler(payload)
	}
	return 0, nil
}

func (b *acctBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	b.mu.Lock()
	b.handlers[namespace+"/"+eventType] = append(b.handlers[namespace+"/"+eventType], handler)
	b.mu.Unlock()
	return func() {}
}

var acctFixtureAddress = netip.MustParseAddr("198.51.100.7")

// errCounterFixtureGone is what a source that cannot bind the network answers.
var errCounterFixtureGone = errors.New("fixture: the session is gone")
