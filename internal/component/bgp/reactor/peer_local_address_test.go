// Design: docs/architecture/bgp/interface-event-reactions.md -- a peer starts when this host has its local address
// Related: peer_local_address.go -- awaitLocalAddress
// Related: peer_readiness_test.go -- waitingPeer, the peer these tests run

package reactor

import (
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// addressQuestion is one call of askLocalAddress.
type addressQuestion struct {
	addr   netip.Addr
	device string
}

// scriptedAddress stands in for askLocalAddress. Safe for concurrent use.
type scriptedAddress struct {
	mu       sync.Mutex
	presence network.AddressPresence
	err      error
	asked    []addressQuestion
}

// scriptLocalAddress puts a scriptedAddress in place of askLocalAddress. The
// caller MUST call it before it registers the stop of its peer: a cleanup that
// is registered later runs earlier, so the peer ends before the question is
// restored.
func scriptLocalAddress(t *testing.T, presence network.AddressPresence, err error) *scriptedAddress {
	t.Helper()
	script := &scriptedAddress{presence: presence, err: err}
	before := askLocalAddress
	t.Cleanup(func() { askLocalAddress = before })
	askLocalAddress = script.ask
	return script
}

// HaveEveryLocalAddress answers yes to each question about a local address, for
// a test whose peers run on an address that this host does not have. Its caller
// is bound as that of scriptLocalAddress is. It is exported for the tests of
// package reactor_test.
func HaveEveryLocalAddress(t *testing.T) {
	t.Helper()
	scriptLocalAddress(t, network.AddressPresent, nil)
}

func (s *scriptedAddress) ask(addr netip.Addr, device string) (network.AddressPresence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, addressQuestion{addr: addr, device: device})
	return s.presence, s.err
}

// answer sets what the next questions get, with no error.
func (s *scriptedAddress) answer(presence network.AddressPresence) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.presence, s.err = presence, nil
}

func (s *scriptedAddress) questions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asked)
}

// TestPeerAsksForLocalAddressBeforeStart runs a peer whose local address is
// absent at first, and whose import filter has its data.
//
// VALIDATES: spec-bgp-local-address-lifecycle Phase 1: the run loop asks for the
// local address, in the default network instance, before it asks the import
// filters and before it dials. While the answer is no it asks again after
// localAddressAskInterval. The answer yes starts the peer with no backoff.
// PREVENTS: a gate that is built and that no start of a peer goes through, and
// one that comes after the plugins or after the dial.
//
// MUTATION: remove the call of awaitLocalAddress from Peer.run, and the peer
// dials. Move it below awaitFilterData, and the filters are asked.
func TestPeerAsksForLocalAddressBeforeStart(t *testing.T) {
	script := scriptLocalAddress(t, network.AddressAbsent, nil)
	peer, source, dialed := waitingPeer(t)
	source.answer(rpc.PeerReadyStart, false)
	local := mustParseAddr("127.0.0.1")
	peer.settings.LocalAddress = local
	clk := newBackoffClock()
	peer.SetClock(clk)
	t.Cleanup(startAndStop(t, peer))

	for range 2 {
		require.Equal(t, localAddressAskInterval, clk.awaitWait(t), "the peer waits for its address")
		assert.Equal(t, PeerStateIdleHold, peer.State())
		assert.Empty(t, source.questions(), "no plugin is asked about a peer that cannot start")
		assert.Zero(t, dialed(), "a peer without its address must not dial")
		clk.release()
	}
	require.Equal(t, localAddressAskInterval, clk.awaitWait(t))
	require.Equal(t, 3, script.questions(), "one question for each wait")

	script.answer(network.AddressPresent)
	clk.release()
	require.Eventually(t, func() bool { return dialed() > 0 },
		5*time.Second, 5*time.Millisecond, "a peer that has its address dials at once")
	assert.NotEmpty(t, source.questions(), "the filters are asked once the address is there")
	script.mu.Lock()
	defer script.mu.Unlock()
	for _, question := range script.asked {
		assert.Equal(t, addressQuestion{addr: local}, question)
	}
}

// TestPeerAbsentAddressEndsAtOnce stops and disables a peer that waits for its
// local address.
//
// VALIDATES: spec-bgp-local-address-lifecycle Phase 1: a stop ends the wait, and
// so does a disable, each without the interval passing. An enabled peer asks
// again.
// PREVENTS: a commit or a shutdown that hangs behind a peer with no address.
//
// MUTATION: remove the ctx.Done case of awaitLocalAddress, and the stop times
// out. Remove its adminWake case, and the run loop never takes the token of the
// disable.
func TestPeerAbsentAddressEndsAtOnce(t *testing.T) {
	start := func(t *testing.T) (*Peer, *scriptedAddress, *backoffClock) {
		t.Helper()
		script := scriptLocalAddress(t, network.AddressAbsent, nil)
		peer, _, _ := waitingPeer(t)
		peer.settings.LocalAddress = mustParseAddr("127.0.0.1")
		clk := newBackoffClock()
		peer.SetClock(clk)
		t.Cleanup(startAndStop(t, peer))
		require.Equal(t, localAddressAskInterval, clk.awaitWait(t))
		return peer, script, clk
	}
	t.Run("stop", func(t *testing.T) {
		peer, _, _ := start(t)
		peer.Stop()
		done := make(chan error, 1)
		go func() { done <- peer.Wait(t.Context()) }()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("the peer did not stop while it waited for its address")
		}
	})
	t.Run("disable and enable", func(t *testing.T) {
		peer, script, clk := start(t)
		require.NoError(t, peer.Disable("maintenance"))
		// The hold takes the token of the disable or finds it taken. An empty
		// channel says that the run loop left the wait.
		require.Eventually(t, func() bool { return len(peer.adminWake) == 0 }, 5*time.Second, time.Millisecond)
		require.Equal(t, 1, script.questions(), "a disabled peer asks nothing")
		peer.Enable()
		require.Equal(t, localAddressAskInterval, clk.awaitWait(t), "an enabled peer asks and waits again")
		// The token of Enable can wake that wait once more, so the count has no upper bound.
		require.GreaterOrEqual(t, script.questions(), 2)
	})
}

// TestPeerStartsWithoutAnAbsentAnswer runs a peer whose question about its
// address failed, and peers that name no address to ask about.
//
// VALIDATES: spec-bgp-local-address-lifecycle Phases 1 and 2: only the answer
// "absent" holds a peer back. A failed question lets it dial, and a peer whose
// local address is `auto` or unspecified is not asked about.
// PREVENTS: a peer that stays down because Ze ran out of descriptors or runs on
// a system that Ze cannot ask.
//
// MUTATION: answer false for AddressPresenceUnknown in localAddressAllowsStart,
// and "a failed question" never dials. Remove the check of an invalid or
// unspecified address there, and the last two ask.
func TestPeerStartsWithoutAnAbsentAnswer(t *testing.T) {
	loopback := mustParseAddr("127.0.0.1")
	for _, tc := range []struct {
		name     string
		local    netip.Addr
		presence network.AddressPresence
		err      error
		asks     bool
	}{
		{"a failed question", loopback, network.AddressPresenceUnknown, errors.New("too many open files"), true},
		{"auto", netip.Addr{}, network.AddressAbsent, nil, false},
		{"unspecified", netip.IPv4Unspecified(), network.AddressAbsent, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := scriptLocalAddress(t, tc.presence, tc.err)
			peer, source, dialed := waitingPeer(t)
			source.answer(rpc.PeerReadyStart, false)
			peer.settings.LocalAddress = tc.local
			t.Cleanup(startAndStop(t, peer))
			require.Eventually(t, func() bool { return dialed() > 0 },
				5*time.Second, 5*time.Millisecond, "the peer dials")
			assert.Equal(t, tc.asks, script.questions() > 0, "the peer asks about its address")
		})
	}
}
