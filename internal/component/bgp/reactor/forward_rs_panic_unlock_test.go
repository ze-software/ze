// Design: docs/architecture/bgp/structural-forwarding.md — reactor-native RS forwarding
// Related: forward_rs.go — reactorForwardRSSectionResult, deferred r.mu.RUnlock()

package reactor

import (
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// TestReactorForwardRSSectionPanicReleasesReadLock verifies that a recovered
// panic inside reactorForwardRSSectionResult's r.mu.RLock() span releases the
// read lock so subsequent r.mu writers do not deadlock.
//
// VALIDATES: AC-9 — deferred r.mu.RUnlock() in reactorForwardRSSectionResult
// releases r.mu even when a panic unwinds the peer-selection span.
// PREVENTS: a recovered panic on the session delivery goroutine leaving r.mu
// read-held and stalling every subsequent reactor writer and reader.
func TestReactorForwardRSSectionPanicReleasesReadLock(t *testing.T) {
	sourceAddr := netip.MustParseAddr("192.0.2.1")
	update := &ReceivedUpdate{
		WireUpdate:   wireu.NewWireUpdate([]byte{0, 0, 0, 0}, 0),
		SourcePeerIP: sourceAddr,
	}

	cases := []struct {
		name  string
		peers map[netip.AddrPort]*Peer
		only  []*Peer
	}{
		{
			name: "panic-in-reactor-peers-scan",
			peers: map[netip.AddrPort]*Peer{
				netip.MustParseAddrPort("192.0.2.2:179"): {}, // nil settings panics on peer.Settings().Address
			},
		},
		{
			name:  "panic-in-retry-only-scan",
			peers: map[netip.AddrPort]*Peer{},
			only:  []*Peer{{}}, // nil settings panics on settings.PeerKey()
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &Reactor{peers: tc.peers}

			var recovered any
			func() {
				defer func() { recovered = recover() }()
				reactorForwardRSSection(r, update, update.WireUpdate, tc.only, 1, sourceAddr, nil)
			}()
			require.NotNil(t, recovered, "test must trigger a panic inside the r.mu.RLock() span")

			// TryLock fails immediately if the recovered panic left r.mu read-held.
			require.True(t, r.mu.TryLock(), "r.mu must be released after a recovered panic in reactorForwardRSSectionResult")
			r.mu.Unlock()

			// Exercise concurrent readers and a writer under -race to confirm the lock stays healthy.
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				r.mu.Lock()
				r.peers[netip.MustParseAddrPort("192.0.2.9:179")] = nil
				r.mu.Unlock()
			}()
			go func() {
				defer wg.Done()
				r.mu.RLock()
				_ = len(r.peers)
				r.mu.RUnlock()
			}()
			wg.Wait()
		})
	}
}
