package ntp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

// VALIDATES: a live event that names no NTP server, as every DHCPv6 one, leaves the
// held DHCPv4 lease of the same unit in use.
// PREVENTS: a DHCPv6 lease that arrives at the start hiding the servers of DHCPv4.
func TestALiveEventWithoutServersKeepsTheHeldLease(t *testing.T) {
	bus := newLeaseBus()
	l := newLearnedServers()
	bus.held = func() {
		bus.deliver(t, ifaceevents.EventDHCPAcquired)
		bus.deliver(t, ifaceevents.EventDHCPHeld, "192.0.2.1")
	}
	defer l.subscribe(bus)()
	servers, _ := l.snapshot()
	assert.Equal(t, []string{"192.0.2.1"}, servers)
}

// requestBus records the events the plugin emits.
type requestBus struct {
	*leaseBus
	emitted []string
}

func (b *requestBus) Emit(namespace, event string, payload any) (int, error) {
	b.emitted = append(b.emitted, namespace+":"+event)
	return b.leaseBus.Emit(namespace, event, payload)
}

// VALIDATES: NTP asks for the leases and for the DNS servers, and the bus of the
// daemon knows the event that carries a held lease.
// PREVENTS: the first change of the DNS servers being taken for the answer to a request
// that was never sent, and a DHCP client whose answer the bus refuses.
func TestNTPAsksForWhatItMissed(t *testing.T) {
	bus := &requestBus{leaseBus: newLeaseBus()}
	newLearnedServers().subscribe(bus)()
	assert.Equal(t, []string{
		ifaceevents.Namespace + ":" + ifaceevents.EventDHCPReplayRequest,
		dnssource.Namespace + ":" + dnssource.SnapshotRequestEventType,
	}, bus.emitted)
	assert.True(t, events.IsValidEvent(ifaceevents.Namespace, ifaceevents.EventDHCPHeld))
}

// VALIDATES: a lease that DHCP obtained before NTP started gives NTP its servers in
// the first round, and a later renewal still replaces them.
// PREVENTS: a router whose NTP servers come only from DHCP having none from its boot
// until the lease is renewed, which can take hours.
func TestALeaseFromBeforeTheStartNamesTheServers(t *testing.T) {
	l := newNTPLab(t)
	l.bus.held = func() {
		assert.Equal(t, 1, l.bus.deliver(t, ifaceevents.EventDHCPHeld, "192.0.2.1"),
			"NTP asked before it listened to the answer")
	}
	l.engine = startNTPEngine(l.ctx, t, labEnabled, testNow.Add(-time.Hour))
	l.expect(t, "at the start", time.Hour, "192.0.2.1")

	l.renew(t, "192.0.2.2")
	l.expect(t, "after a renewal that names another server", time.Hour, "192.0.2.2")
	l.bye(t)
}

// VALIDATES: a held lease never replaces what a live event said since the request,
// and it does replace a list from before the request.
// PREVENTS: an answer that crosses a renewal bringing back the servers the renewal
// removed, and a restarted plugin keeping servers of a lease that has changed.
func TestAHeldLeaseIsOlderThanALiveEvent(t *testing.T) {
	bus := newLeaseBus()
	l := newLearnedServers()
	bus.held = func() {
		bus.deliver(t, ifaceevents.EventDHCPRenewed, "192.0.2.2")
		bus.deliver(t, ifaceevents.EventDHCPHeld, "192.0.2.1")
	}
	unsubscribe := l.subscribe(bus)
	servers, _ := l.snapshot()
	require.Equal(t, []string{"192.0.2.2"}, servers, "the older answer won")
	unsubscribe()

	bus.held = func() { bus.deliver(t, ifaceevents.EventDHCPHeld, "192.0.2.3") }
	defer l.subscribe(bus)()
	servers, leases := l.snapshot()
	assert.Equal(t, []string{"192.0.2.3"}, servers, "the list from before the request stayed")
	assert.Zero(t, leases, "a held lease was counted as a new one")
}
