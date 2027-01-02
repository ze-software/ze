// Design: docs/architecture/bgp/interface-event-reactions.md -- bgp-rib is told every address of this router
// Related: local_addresses.go -- announceLocalAddresses
// Related: deferral_bound_test.go -- the other event of a start of BGP

package reactor

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// localAddressBus records the JSON of each bgp:local-addresses event, as a plugin
// process reads it, and what state answered when it was sent.
type localAddressBus struct {
	state func() bool

	mu     sync.Mutex
	bodies []string
	states []bool
}

func (b *localAddressBus) Emit(namespace, event string, payload any) (int, error) {
	if namespace != "bgp" {
		return 0, nil
	}
	if event != "local-addresses" {
		return 0, nil
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	state := b.state()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bodies = append(b.bodies, string(body))
	b.states = append(b.states, state)
	return 1, nil
}

func (b *localAddressBus) Subscribe(string, string, func(any)) func() { return func() {} }

// sent answers how many events were sent, and the last one.
func (b *localAddressBus) sent() (count int, last string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.bodies) == 0 {
		return 0, ""
	}
	return len(b.bodies), b.bodies[len(b.bodies)-1]
}

// TestReactorAnnouncesLocalAddresses runs one reactor with the default instance and
// blue, over an address table that the test changes.
//
// VALIDATES: the addresses of each network instance are sent before the first peer
// starts, on interfaces no peer uses too and with no link-local address. An address
// that arrives or leaves, an accepted reload and a replaced process each send them
// again. A table that cannot be read repeats what was last said.
// PREVENTS: a bgp-rib that elects a route whose next hop is an address of this
// router, because it knows the addresses of the sessions alone (RFC 4271
// Section 5.1.3).
// MUTATION: remove one call of announceLocalAddresses, or send a table that could not
// be read as an empty one.
func TestReactorAnnouncesLocalAddresses(t *testing.T) {
	table := &fakeAddressTable{}
	table.install(t)
	base := []netip.Prefix{
		netip.MustParsePrefix("192.0.2.254/24"), netip.MustParsePrefix("198.51.100.1/24"),
		netip.MustParsePrefix("fe80::1/64"), netip.MustParsePrefix("2001:db8::1/64"),
	}
	table.set(base)
	var mu sync.Mutex
	var unread error
	savedRead := readAddressTableInInstance
	t.Cleanup(func() { readAddressTableInInstance = savedRead })
	readAddressTableInInstance = func(instance string) ([]netip.Prefix, error) {
		mu.Lock()
		defer mu.Unlock()
		if unread != nil {
			return nil, unread
		}
		if canonicalInstance(instance) == "blue" {
			return []netip.Prefix{netip.MustParsePrefix("192.0.10.1/24")}, nil
		}
		return table.read()
	}

	r := New(&Config{ListenAddr: "127.0.0.1:0", ConfigTree: map[string]any{
		"network": map[string]any{"instance": map[string]any{"blue": map[string]any{"table": "1001"}}},
	}})
	bus := &localAddressBus{state: func() bool {
		r.mu.RLock()
		defer r.mu.RUnlock()
		return r.peersStarted
	}}
	r.SetEventBus(bus)
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	require.NoError(t, r.ConfigureInstance("blue", 1001, "", nil, &Config{LocalAS: 65000, RouterID: 0x01020304}))
	require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.93")))
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, srv.WaitForStartupComplete(t.Context()))
	require.NoError(t, r.StartPeers())

	const atStart = `{"instances":[{"addresses":["192.0.2.254","198.51.100.1","2001:db8::1"]},` +
		`{"network-instance":"blue","addresses":["192.0.10.1"]}]}`
	count, last := bus.sent()
	require.Positive(t, count, "a start of BGP sends the addresses")
	require.JSONEq(t, atStart, last)
	bus.mu.Lock()
	assert.False(t, bus.states[0], "the event comes before the first peer starts")
	bus.mu.Unlock()

	table.set(append(base, netip.MustParsePrefix("203.0.113.1/24")))
	table.signal()
	require.Eventually(t, func() bool {
		_, last := bus.sent()
		return strings.Contains(last, "203.0.113.1")
	}, 5*time.Second, time.Millisecond, "an address that arrives is sent")
	table.set(base)
	table.signal()
	require.Eventually(t, func() bool {
		_, last := bus.sent()
		return !strings.Contains(last, "203.0.113.1")
	}, 5*time.Second, time.Millisecond, "an address that leaves is sent")

	count, _ = bus.sent()
	r.CompleteExportReconcileTx("refused", false)
	after, _ := bus.sent()
	require.Equal(t, count, after, "a refused reload sends nothing")
	r.CompleteExportReconcileTx("accepted", true)
	after, last = bus.sent()
	require.Equal(t, count+1, after, "an accepted reload can have added a network instance")
	require.JSONEq(t, atStart, last)

	mu.Lock()
	unread = errors.New("netlink is out of buffers")
	mu.Unlock()
	require.NoError(t, r.attachReplacedProcess(t.Context(), "bgp-rib"))
	after, last = bus.sent()
	require.Equal(t, count+2, after, "a process that was replaced heard no earlier event")
	require.JSONEq(t, atStart, last, "a table that cannot be read repeats what was last said")
}

// TestReactorSendsTheSameAddressesOnce gives a second interface the address of the first,
// as a second subscriber session does with the gateway address.
//
// VALIDATES: a change of the table that leaves the addresses as they were sends nothing,
// and an event names each address once. A start, an accepted reload and a replaced process
// send the addresses also when they are the ones last sent.
// PREVENTS: one event with every address of the router for each subscriber session.
// MUTATION: addressSync.apply calls announceLocalAddresses, or a start calls
// announceChangedAddresses.
func TestReactorSendsTheSameAddressesOnce(t *testing.T) {
	gateway := netip.MustParsePrefix("192.0.2.254/32")
	table := &fakeAddressTable{}
	table.install(t)
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	bus := &localAddressBus{state: func() bool { return false }}
	r.SetEventBus(bus)
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.94")))
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, srv.WaitForStartupComplete(t.Context()))

	// The watch tells of the first session before the peers start.
	table.set([]netip.Prefix{gateway})
	table.signal()
	require.Eventually(t, func() bool {
		_, last := bus.sent()
		return strings.Contains(last, "192.0.2.254")
	}, 5*time.Second, time.Millisecond, "the first session brings an address")
	count, _ := bus.sent()
	require.NoError(t, r.StartPeers())
	after, last := bus.sent()
	require.Equal(t, count+1, after, "a start always sends the addresses")
	require.JSONEq(t, `{"instances":[{"addresses":["192.0.2.254"]}]}`, last)

	// The test applies the next changes itself, so that it knows when each one ended.
	watch := &addressSync{r: r}
	watch.apply()
	table.set([]netip.Prefix{gateway, gateway})
	watch.apply()
	table.set([]netip.Prefix{gateway})
	watch.apply()
	after, _ = bus.sent()
	require.Equal(t, count+1, after, "a second session on the same gateway address comes and goes: nothing is sent")

	table.set([]netip.Prefix{gateway, netip.MustParsePrefix("198.51.100.1/24"), gateway})
	watch.apply()
	const two = `{"instances":[{"addresses":["192.0.2.254","198.51.100.1"]}]}`
	after, last = bus.sent()
	require.Equal(t, count+2, after, "another address is sent")
	require.JSONEq(t, two, last, "each address is named once")

	r.CompleteExportReconcileTx("accepted", true)
	after, last = bus.sent()
	require.Equal(t, count+3, after, "an accepted reload always sends the addresses")
	require.JSONEq(t, two, last)
	require.NoError(t, r.attachReplacedProcess(t.Context(), "bgp-rib"))
	after, last = bus.sent()
	require.Equal(t, count+4, after, "a replaced process is always sent the addresses")
	require.JSONEq(t, two, last)
}

// TestAddressListenerOpensBeforeTheAnnouncement adds the local address of a peer.
//
// VALIDATES: the listener of an address that arrives is open when the event is sent.
// PREVENTS: a full queue of bgp-rib, which holds the send up, from holding up the listener.
// MUTATION: addressSync.apply announces before it handles the added addresses.
func TestAddressListenerOpensBeforeTheAnnouncement(t *testing.T) {
	table := &fakeAddressTable{}
	table.install(t)
	r := newIfaceTestReactor(t)
	local := netip.MustParseAddr("127.0.0.1")
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.9"), 65000, 65001, 0x01010101)
	settings.LocalAddress = local
	r.peers[settings.PeerKey()] = NewPeer(settings)
	bus := &localAddressBus{state: func() bool { return listening(r, local) }}
	r.SetEventBus(bus)

	watch := &addressSync{r: r}
	watch.apply()
	before, _ := bus.sent()
	table.set([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")})
	watch.apply()
	after, _ := bus.sent()
	require.Equal(t, before+1, after, "the address is sent")
	bus.mu.Lock()
	defer bus.mu.Unlock()
	assert.True(t, bus.states[len(bus.states)-1], "the listener was open when the event was sent")
}
