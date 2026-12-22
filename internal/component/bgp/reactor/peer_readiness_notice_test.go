package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
)

// TestPeerReadinessNoticeWakesNamedPeers proves bgp:peer-readiness-changed
// reaches the peers it names, and only those, while the reactor lock is held.
//
// VALIDATES: a name and an address each wake their peer once however often the
// notice repeats; an unnamed peer, an unknown name and an empty notice wake
// nobody. The emit returns while a reader holds r.mu and a writer waits.
// PREVENTS: a filter plugin's fetch blocked behind a reload, and every waiting
// peer asking again on each notice.
func TestPeerReadinessNoticeWakesNamedPeers(t *testing.T) {
	bus := newFakeEventBus()
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	r.SetEventBus(bus)
	r.subscribePeerReadiness()
	t.Cleanup(r.releaseEventSubscriptions)

	add := func(name, address string) *Peer {
		settings := NewPeerSettings(mustParseAddr(address), 65000, 65001, 0x01020304)
		settings.Name = name
		settings.Connection = ConnectionPassive
		require.NoError(t, r.AddPeer(settings))
		r.mu.RLock()
		defer r.mu.RUnlock()
		return r.peers[settings.PeerKey()]
	}
	byName, byAddress, unnamed := add("first", "10.0.0.1"), add("second", "10.0.0.2"), add("third", "10.0.0.3")

	r.mu.RLock()
	writerRan := make(chan struct{})
	go func() {
		r.mu.Lock()
		close(writerRan)
		r.mu.Unlock()
	}()
	requireWriterQueued(t, r)

	emitted := make(chan error, 1)
	go func() {
		for _, peers := range [][]string{nil, {""}, {"nobody"}, {"first", "10.0.0.2"}, {"first", "10.0.0.2"}} {
			if _, err := peerReadinessChanged.Emit(bus, bgpevents.PeerReadinessChanged{Peers: peers}); err != nil {
				emitted <- err
				return
			}
		}
		emitted <- nil
	}()
	var emitErr error
	returned := true
	select {
	case emitErr = <-emitted:
	case <-time.After(filterNoticeBound):
		returned = false
	}
	r.mu.RUnlock()
	awaitSignal(t, writerRan, "the queued writer never took r.mu after the reader left")
	require.True(t, returned, "the readiness notice waited on the reactor lock")
	require.NoError(t, emitErr)

	assert.Len(t, byName.readinessWake, 1, "the peer named by name")
	assert.Len(t, byAddress.readinessWake, 1, "the peer named by address")
	assert.Empty(t, unnamed.readinessWake, "a peer the notice does not name")
}
