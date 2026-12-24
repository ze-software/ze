// Design: docs/architecture/bgp/interface-event-reactions.md -- a listener waits for an address that is on its way

package reactor

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
)

// startWindowPrefix is startWindowLocal as the address table lists it.
var startWindowPrefix = netip.MustParsePrefix("127.0.0.1/8")

// scriptedListenerFactory refuses each bind with refusal while one is set, and
// opens the socket otherwise.
type scriptedListenerFactory struct {
	mu      sync.Mutex
	refusal error
}

func (f *scriptedListenerFactory) refuse(errno syscall.Errno) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refusal = refusedBind(errno)
}

func (f *scriptedListenerFactory) allow() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refusal = nil
}

func (f *scriptedListenerFactory) Listen(ctx context.Context, protocol, address string) (net.Listener, error) {
	f.mu.Lock()
	refusal := f.refusal
	f.mu.Unlock()
	if refusal != nil {
		return nil, refusal
	}
	return network.RealListenerFactory{}.Listen(ctx, protocol, address)
}

// answerAddressQuestions replaces what the reactor asks about an address the
// kernel cannot bind, until the test ends.
func answerAddressQuestions(t *testing.T, owed, detecting func() bool) {
	t.Helper()
	savedOwed, savedDetection := addressOwed, addressInDetection
	addressOwed = func(netip.Addr) bool { return owed() }
	addressInDetection = func(netip.Addr) (bool, error) { return detecting(), nil }
	t.Cleanup(func() { addressOwed, addressInDetection = savedOwed, savedDetection })
}

func answersYes() bool { return true }
func answersNo() bool  { return false }

// listenRoute is one route that opens a listener. open runs it for a passive
// peer on startWindowLocal, and answers the reactor and what the route answered.
type listenRoute struct {
	name string
	open func(t *testing.T, factory network.ListenerFactory) (*Reactor, *PeerSettings, error)
}

// listenRoutes is the start of the reactor, and a peer that a reload adds to a
// running one.
var listenRoutes = []listenRoute{
	{name: "start", open: func(t *testing.T, factory network.ListenerFactory) (*Reactor, *PeerSettings, error) {
		r := New(&Config{Standalone: true, Port: freePort(t)})
		r.SetListenerFactory(factory)
		peer := startWindowPeer("127.0.0.2", r.config.Port)
		require.NoError(t, r.AddPeer(peer))
		err := r.StartWithContext(context.Background())
		// A start that failed ends its workers too, and they read what the
		// test replaced until they are gone.
		t.Cleanup(func() { stopAndWait(t, r) })
		return r, peer, err
	}},
	{name: "reload", open: func(t *testing.T, factory network.ListenerFactory) (*Reactor, *PeerSettings, error) {
		r := New(&Config{Standalone: true, Port: freePort(t)})
		r.SetListenerFactory(factory)
		require.NoError(t, r.StartWithContext(context.Background()))
		t.Cleanup(func() { stopAndWait(t, r) })
		peer := startWindowPeer("127.0.0.2", r.config.Port)
		return r, peer, r.AddPeer(peer)
	}},
}

// listenerFinding answers the doctor finding about the listener of r.
func listenerFinding(r *Reactor) (diagnostic.Diagnostic, bool) {
	snapshot := r.doctorSnapshot()
	return findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPListenerDown, startWindowEndpoint(r.config.Port))
}

// VALIDATES: spec-bgp-netns AC-12 -- a listener on an address the interfaces
// still owe stops neither the start nor a reload. Doctor reports that it waits,
// and it opens when the address appears.
// PREVENTS: a router whose BGP does not start because VPP is still starting.
//
// MUTATION: answer listenerWaitNone for an owed address and both routes are
// refused.
func TestListenerWaitsForOwedAddress(t *testing.T) {
	for _, route := range listenRoutes {
		t.Run(route.name, func(t *testing.T) {
			table := &fakeAddressTable{}
			table.install(t)
			answerAddressQuestions(t, answersYes, answersNo)
			factory := &scriptedListenerFactory{}
			factory.refuse(syscall.EADDRNOTAVAIL)

			r, peer, err := route.open(t, factory)
			require.NoError(t, err)
			assert.True(t, reactorHasPeer(r, peer), "the peer stays")
			assert.False(t, listening(r, startWindowLocal))
			row, found := listenerFinding(r)
			require.True(t, found, "a listener that waits is reported")
			assert.Equal(t, diagnostic.SeverityError, row.Severity)
			assert.Contains(t, row.Message, "BGP waits")
			assert.Equal(t, "ze show interface", row.Fix)

			factory.allow()
			table.set([]netip.Prefix{startWindowPrefix})
			table.signal()

			require.Eventually(t, func() bool { return listening(r, startWindowLocal) }, 5*time.Second, time.Millisecond)
			_, found = listenerFinding(r)
			assert.False(t, found, "the finding clears when the listener opens")
		})
	}
}

// VALIDATES: spec-bgp-netns AC-12 -- a listener that cannot bind for any other
// reason is refused, at the start and at a reload: an address nobody owes, and a
// refusal that is not about the address.
// PREVENTS: a mistake in the configuration that Ze accepts and waits on for ever.
//
// MUTATION: drop the test of EADDRNOTAVAIL from startListenerForAddressPort and
// the owed rows wait. Answer listenerWaitOwed always and the first row waits.
func TestListenerRefusesUnownedAddress(t *testing.T) {
	tests := []struct {
		name  string
		errno syscall.Errno
		owed  func() bool
	}{
		{name: "no interface owes it", errno: syscall.EADDRNOTAVAIL, owed: answersNo},
		{name: "owed and in use", errno: syscall.EADDRINUSE, owed: answersYes},
		{name: "owed and not permitted", errno: syscall.EACCES, owed: answersYes},
	}
	for _, test := range tests {
		for _, route := range listenRoutes {
			t.Run(test.name+" at the "+route.name, func(t *testing.T) {
				table := &fakeAddressTable{}
				table.install(t)
				answerAddressQuestions(t, test.owed, answersNo)
				factory := &scriptedListenerFactory{}
				factory.refuse(test.errno)

				r, _, err := route.open(t, factory)

				require.ErrorIs(t, err, test.errno)
				assert.Empty(t, r.awaitedAddresses())
			})
		}
	}
}

// VALIDATES: spec-bgp-netns AC-13 -- an address in duplicate address detection
// is in the table BGP reads first, and its listener opens when the kernel
// reports the detection over, at the start and at a reload.
// PREVENTS: a listener that never opens, because the watch counts the address as
// one it has acted on.
//
// MUTATION: drop the deletion of awaited addresses from addressSync.apply and
// the listener never opens.
func TestListenerOpensAfterDuplicateAddressDetection(t *testing.T) {
	for _, route := range listenRoutes {
		t.Run(route.name, func(t *testing.T) {
			table := &fakeAddressTable{prefixes: []netip.Prefix{startWindowPrefix}}
			table.install(t)
			answerAddressQuestions(t, answersNo, answersYes)
			factory := &scriptedListenerFactory{}
			factory.refuse(syscall.EADDRNOTAVAIL)

			r, _, err := route.open(t, factory)
			require.NoError(t, err)
			assert.False(t, listening(r, startWindowLocal))
			row, found := listenerFinding(r)
			require.True(t, found)
			assert.Contains(t, row.Message, "duplicate address detection")

			factory.allow()
			table.signal()

			require.Eventually(t, func() bool { return listening(r, startWindowLocal) }, 5*time.Second, time.Millisecond)
		})
	}
}

// VALIDATES: spec-bgp-netns AC-13 -- the detection ends right after the bind was
// refused, before the worker heard of the wait, and the kernel signals nothing
// later. The wake of the wait opens the listener.
// PREVENTS: a listener that stays closed until some other address changes.
//
// MUTATION: drop the send on addressAwaited, or the wake from tableWatch.follow,
// and the listener never opens.
func TestWaitingListenerNeedsNoLaterSignal(t *testing.T) {
	table := &fakeAddressTable{prefixes: []netip.Prefix{startWindowPrefix}}
	table.install(t)
	var reads atomic.Int32
	readAddressTable = func() ([]netip.Prefix, error) {
		defer reads.Add(1)
		return table.read()
	}
	factory := &scriptedListenerFactory{}
	factory.refuse(syscall.EADDRNOTAVAIL)
	answerAddressQuestions(t, answersNo, func() bool {
		factory.allow()
		return true
	})
	r := New(&Config{Standalone: true, Port: freePort(t)})
	r.SetListenerFactory(factory)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	// The read of the start, then the one the worker makes once its watch runs.
	// After it, only a wake makes the worker look for waits.
	require.Eventually(t, func() bool { return reads.Load() >= 2 }, 5*time.Second, time.Millisecond)

	require.NoError(t, r.AddPeer(startWindowPeer("127.0.0.2", r.config.Port)))

	require.Eventually(t, func() bool { return listening(r, startWindowLocal) }, 5*time.Second, time.Millisecond)
}

// VALIDATES: spec-bgp-netns AC-13 -- when the detection fails, the listener stays
// closed and doctor goes on saying that another host has the address.
// PREVENTS: a finding that says no interface holds the address, once the wait is
// over.
//
// MUTATION: answer false from waitGoesOnLocked and the message changes.
func TestFailedDetectionStaysReported(t *testing.T) {
	r := newIfaceTestReactor(t)
	table := &fakeAddressTable{prefixes: []netip.Prefix{startWindowPrefix}}
	table.install(t)
	detecting := true
	answerAddressQuestions(t, answersNo, func() bool { return detecting })
	r.SetListenerFactory(startupFailingListenerFactory{err: refusedBind(syscall.EADDRNOTAVAIL)})
	require.NoError(t, r.AddPeer(startWindowPeer("127.0.0.2", r.config.Port)))
	r.mu.Lock()
	err := r.startMultiListeners()
	r.mu.Unlock()
	require.NoError(t, err)

	detecting = false
	watched := &addressSync{r: r}
	watched.apply()

	assert.False(t, listening(r, startWindowLocal))
	assert.NotContains(t, watched.applied, startWindowLocal, "the next signal tries the address again")
	row, found := listenerFinding(r)
	require.True(t, found)
	assert.Contains(t, row.Message, "another host has the address")
}

// VALIDATES: spec-bgp-netns AC-12 -- BGP tells nobody that a listener is ready
// while it waits.
// PREVENTS: an interface migration that removes the old address on the word of a
// listener that is not open.
//
// MUTATION: drop waits from handleAddressAdded and it answers true.
func TestWaitingListenerIsNotReady(t *testing.T) {
	r := newIfaceTestReactor(t)
	answerAddressQuestions(t, answersYes, answersNo)
	r.SetListenerFactory(startupFailingListenerFactory{err: refusedBind(syscall.EADDRNOTAVAIL)})
	require.NoError(t, r.AddPeer(startWindowPeer("127.0.0.2", r.config.Port)))

	assert.False(t, r.handleAddressAdded(startWindowLocal), "the address is not acted on yet")
	assert.False(t, listening(r, startWindowLocal))
}
