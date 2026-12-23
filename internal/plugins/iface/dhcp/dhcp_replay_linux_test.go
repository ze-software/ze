//go:build linux

package ifacedhcp

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

// replayBus records events as recordingBus does, and lets the test ask for the held
// leases.
type replayBus struct {
	*recordingBus

	mu    sync.Mutex
	asked func(any) // the subscription to the request; nil when there is none
}

func (b *replayBus) Subscribe(_, event string, handler func(any)) func() {
	if event != ifaceevents.EventDHCPReplayRequest {
		return func() {}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = handler
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.asked = nil
	}
}

// held asks for the leases and returns those the client published for it.
func (b *replayBus) held(t *testing.T) []iface.DHCPPayload {
	t.Helper()
	b.mu.Lock()
	ask := b.asked
	b.mu.Unlock()
	require.NotNil(t, ask, "the client does not listen to the request")
	b.recordingBus.mu.Lock()
	before := len(b.events)
	b.recordingBus.mu.Unlock()
	ask(nil)
	b.recordingBus.mu.Lock()
	defer b.recordingBus.mu.Unlock()
	var leases []iface.DHCPPayload
	for _, event := range b.events[before:] {
		require.Equal(t, ifaceevents.EventDHCPHeld, event.eventType)
		var payload iface.DHCPPayload
		require.NoError(t, json.Unmarshal([]byte(event.payload), &payload))
		leases = append(leases, payload)
	}
	return leases
}

// VALIDATES: a running client repeats the lease it holds, with the NTP servers of the
// last ACK, and repeats nothing once the lease has expired. A stopped client no longer
// listens.
// PREVENTS: a consumer that starts after the lease was announced never learning it,
// and a consumer being told of a lease that is gone.
func TestDHCPv4RepeatsTheLeaseItHolds(t *testing.T) {
	r := newV4Rig(t)
	bus := &replayBus{recordingBus: r.bus}
	r.client.eventBus = bus
	withNTP := dhcpv4.WithOption(dhcpv4.OptNTPServers(loopServerA))
	r.exch.acquireAnswer = firstAckThenFail(testAck(t, loopServerA, 120*time.Second, loopRouter1, withNTP))
	r.exch.extendAnswer = func(int, v4Attempt) v4Reply { return v4Reply{outcome: v4OutcomeNoAnswer} }
	r.startWorker()
	r.runUntil(seconds(10))

	leases := bus.held(t)
	require.Len(t, leases, 1)
	assert.Equal(t, r.client.ifaceName, leases[0].Name)
	assert.Equal(t, "192.0.2.50", leases[0].Address)
	assert.Equal(t, []string{loopServerA.String()}, leases[0].NTPServers)
	assert.Equal(t, 1, r.countEvents(evAcquired), "the replay looked like a new lease")

	r.runUntil(seconds(130))
	require.Equal(t, 1, r.countEvents(evExpired))
	assert.Empty(t, bus.held(t), "an expired lease was repeated")

	r.stop()
	bus.mu.Lock()
	defer bus.mu.Unlock()
	assert.Nil(t, bus.asked, "a stopped client still listens")
}

// VALIDATES: a renewal that grants another IPv4 address replaces the lease, and each
// IPv6 address or prefix is a lease of its own.
func TestHeldLeasesKeepOneIPv4Lease(t *testing.T) {
	var held heldLeases
	held.note(evAcquired, iface.DHCPPayload{Address: "192.0.2.50", PrefixLength: 24})
	held.note(evRenewed, iface.DHCPPayload{Address: "192.0.2.60", PrefixLength: 24})
	held.note(evAcquired, iface.DHCPPayload{Address: "2001:db8::1", PrefixLength: 128})
	held.note(evAcquired, iface.DHCPPayload{Address: "2001:db8:1::", PrefixLength: 56, Delegated: true})
	held.note(evExpired, iface.DHCPPayload{Address: "2001:db8::1", PrefixLength: 128})

	var addresses []string
	for _, lease := range held.all() {
		addresses = append(addresses, lease.Address)
	}
	assert.Equal(t, []string{"2001:db8:1::", "192.0.2.60"}, addresses)
}

// VALIDATES: a client that is stopping repeats no lease.
// PREVENTS: a consumer being told of a lease the client is giving back.
func TestAStoppedClientRepeatsNoLease(t *testing.T) {
	r := newV4Rig(t)
	r.startWorker()
	r.stop()
	r.client.held.note(evAcquired, iface.DHCPPayload{Address: "192.0.2.50", PrefixLength: 24})
	require.Len(t, r.client.held.all(), 1)
	r.client.replayLeases()
	assert.Zero(t, r.countEvents(ifaceevents.EventDHCPHeld))
}
