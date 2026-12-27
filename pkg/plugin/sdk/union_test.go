package sdk

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// VALIDATES: Union correlates two event streams by message ID
// PREVENTS: Events delivered uncorrelated or lost

func TestUnionBothArrive(t *testing.T) {
	// Both primary and secondary arrive -- handler called with both.
	var mu sync.Mutex
	var gotPrimary, gotSecondary string

	u := NewUnion("update", "rpki", 5*time.Second, func(primary, secondary string) {
		mu.Lock()
		gotPrimary = primary
		gotSecondary = secondary
		mu.Unlock()
	})
	defer u.Stop()

	u.OnEvent("update", "10.0.0.1", 42, `{"update":"data"}`)
	u.OnEvent("rpki", "10.0.0.1", 42, `{"rpki":"valid"}`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return gotPrimary == `{"update":"data"}` && gotSecondary == `{"rpki":"valid"}`
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotPrimary != `{"update":"data"}` {
		t.Fatalf("expected primary, got %q", gotPrimary)
	}
	if gotSecondary != `{"rpki":"valid"}` {
		t.Fatalf("expected secondary, got %q", gotSecondary)
	}
}

func TestUnionPrimaryFirst(t *testing.T) {
	// Primary arrives first, secondary follows -- handler called when secondary arrives.
	var mu sync.Mutex
	var called int

	u := NewUnion("update", "rpki", 5*time.Second, func(_, _ string) {
		mu.Lock()
		called++
		mu.Unlock()
	})
	defer u.Stop()

	u.OnEvent("update", "10.0.0.1", 1, `primary`)

	// Handler should NOT be called with only the primary.
	require.Never(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return called != 0
	}, 50*time.Millisecond, time.Millisecond)

	u.OnEvent("rpki", "10.0.0.1", 1, `secondary`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return called == 1
	}, 2*time.Second, time.Millisecond)
}

func TestUnionSecondaryFirst(t *testing.T) {
	// Secondary arrives before primary -- handler called when primary arrives.
	var mu sync.Mutex
	var gotPrimary, gotSecondary string

	u := NewUnion("update", "rpki", 5*time.Second, func(primary, secondary string) {
		mu.Lock()
		gotPrimary = primary
		gotSecondary = secondary
		mu.Unlock()
	})
	defer u.Stop()

	u.OnEvent("rpki", "10.0.0.1", 7, `sec`)
	u.OnEvent("update", "10.0.0.1", 7, `pri`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return gotPrimary == `pri` && gotSecondary == `sec`
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotPrimary != `pri` || gotSecondary != `sec` {
		t.Fatalf("expected (pri, sec), got (%q, %q)", gotPrimary, gotSecondary)
	}
}

func TestUnionTimeout(t *testing.T) {
	// Secondary never arrives -- handler called with empty secondary after timeout.
	var mu sync.Mutex
	var gotPrimary, gotSecondary string
	var handlerCalled bool

	u := newUnion("update", "rpki", 100*time.Millisecond, func(primary, secondary string) {
		mu.Lock()
		gotPrimary = primary
		gotSecondary = secondary
		handlerCalled = true
		mu.Unlock()
	}, 100*time.Millisecond, defaultMaxPending)
	defer u.Stop()

	u.OnEvent("update", "10.0.0.1", 99, `timeout-test`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return handlerCalled
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotPrimary != `timeout-test` {
		t.Fatalf("expected primary after timeout, got %q", gotPrimary)
	}
	if gotSecondary != "" {
		t.Fatalf("expected empty secondary on timeout, got %q", gotSecondary)
	}
}

func TestUnionFlushPeer(t *testing.T) {
	// FlushPeer delivers all pending for that peer with empty secondary.
	var mu sync.Mutex
	var calls int

	u := NewUnion("update", "rpki", 5*time.Second, func(_, _ string) {
		mu.Lock()
		calls++
		mu.Unlock()
	})
	defer u.Stop()

	u.OnEvent("update", "10.0.0.1", 1, `a`)
	u.OnEvent("update", "10.0.0.1", 2, `b`)
	u.OnEvent("update", "10.0.0.2", 3, `c`) // different peer

	u.FlushPeer("10.0.0.1")

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls == 2
	}, 2*time.Second, time.Millisecond)
}

func TestUnionMaxPending(t *testing.T) {
	// Oldest entries evicted when max pending reached.
	var mu sync.Mutex
	var evictedPrimary string

	u := newUnion("update", "rpki", 5*time.Second, func(primary, secondary string) {
		mu.Lock()
		evictedPrimary = primary
		mu.Unlock()
	}, time.Second, 2)
	defer u.Stop()

	u.OnEvent("update", "10.0.0.1", 1, `first`)
	u.OnEvent("update", "10.0.0.1", 2, `second`)
	// Third should evict first
	u.OnEvent("update", "10.0.0.1", 3, `third`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return evictedPrimary == `first`
	}, 2*time.Second, time.Millisecond)
}

func TestUnionOrphanSecondary(t *testing.T) {
	// VALIDATES: Orphan secondary (no primary ever arrives) is discarded after sweep timeout
	// PREVENTS: Handler called with empty primary for orphan secondary events
	var mu sync.Mutex
	var called int

	u := newUnion("update", "rpki", 100*time.Millisecond, func(_, _ string) {
		mu.Lock()
		called++
		mu.Unlock()
	}, 100*time.Millisecond, defaultMaxPending)
	defer u.Stop()

	// Send only secondary -- no primary ever arrives.
	u.OnEvent("rpki", "10.0.0.1", 50, `orphan-secondary`)

	// Handler should NOT be called for orphan secondary, even after sweep runs.
	require.Never(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return called != 0
	}, 500*time.Millisecond, 10*time.Millisecond)
}

func TestUnionFlushPeerSecondaryOnly(t *testing.T) {
	// VALIDATES: FlushPeer with secondary-only entries does not call handler
	// PREVENTS: Handler called with empty primary when only secondary exists
	var mu sync.Mutex
	var called int

	u := NewUnion("update", "rpki", 5*time.Second, func(_, _ string) {
		mu.Lock()
		called++
		mu.Unlock()
	})
	defer u.Stop()

	// Send only secondary for a peer.
	u.OnEvent("rpki", "10.0.0.1", 60, `sec-only`)

	u.FlushPeer("10.0.0.1")

	// Handler should NOT be called for secondary-only flush.
	require.Never(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return called != 0
	}, 50*time.Millisecond, time.Millisecond)
}

func TestUnionCorrelationKey(t *testing.T) {
	// Same message ID + different peers are separate entries.
	var mu sync.Mutex
	var calls int

	u := NewUnion("update", "rpki", 5*time.Second, func(_, _ string) {
		mu.Lock()
		calls++
		mu.Unlock()
	})
	defer u.Stop()

	u.OnEvent("update", "10.0.0.1", 42, `p1`)
	u.OnEvent("update", "10.0.0.2", 42, `p2`)
	u.OnEvent("rpki", "10.0.0.1", 42, `r1`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls == 1
	}, 2*time.Second, time.Millisecond)

	u.OnEvent("rpki", "10.0.0.2", 42, `r2`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls == 2
	}, 2*time.Second, time.Millisecond)
}

// TestSDKUnionIsolatesOverlappingVRFs verifies that Union keys correlation by
// (network-instance, peer, msg-id) so identical peer IPs and message IDs across
// default, red, and blue never cross-correlate, and FlushPeerInInstance only
// flushes the target network instance.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine sdk.Union multi-VRF isolation.
// PREVENTS: RPKI verdicts from VRF red decorating an UPDATE in default or blue
// when both VRFs share the same neighbor IP and message ID.
func TestSDKUnionIsolatesOverlappingVRFs(t *testing.T) {
	type pair struct {
		primary   string
		secondary string
	}
	var mu sync.Mutex
	var got []pair

	u := NewUnion("update", "rpki", 5*time.Second, func(primary, secondary string) {
		mu.Lock()
		got = append(got, pair{primary: primary, secondary: secondary})
		mu.Unlock()
	})
	defer u.Stop()

	const sharedPeer = "192.0.2.2"
	const sharedMsgID = uint64(42)

	// Primary arrives for both default and red with identical peer IP and msg-id.
	u.OnEventInInstance("", "update", sharedPeer, sharedMsgID, `pri-default`)
	u.OnEventInInstance("red", "update", sharedPeer, sharedMsgID, `pri-red`)

	// Secondary for red must correlate ONLY with red's primary, never default's.
	u.OnEventInInstance("red", "rpki", sharedPeer, sharedMsgID, `sec-red`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	if got[0] != (pair{primary: "pri-red", secondary: "sec-red"}) {
		mu.Unlock()
		t.Fatalf("red secondary correlated with wrong primary: got %+v", got[0])
	}
	mu.Unlock()

	// Explicit "default" normalizes to "" and correlates with default's pending primary.
	u.OnEventInInstance("default", "rpki", sharedPeer, sharedMsgID, `sec-default`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 2
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	if got[1] != (pair{primary: "pri-default", secondary: "sec-default"}) {
		mu.Unlock()
		t.Fatalf("default secondary correlated with wrong primary: got %+v", got[1])
	}
	mu.Unlock()

	// FlushPeerInInstance flushes only the targeted VRF's pending entries.
	u.OnEventInInstance("", "update", sharedPeer, 99, `flush-default`)
	u.OnEventInInstance("red", "update", sharedPeer, 99, `flush-red`)
	u.FlushPeerInInstance("red", sharedPeer)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 3
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	if got[2] != (pair{primary: "flush-red", secondary: ""}) {
		mu.Unlock()
		t.Fatalf("FlushPeerInInstance flushed wrong VRF: got %+v", got[2])
	}
	mu.Unlock()

	// Default's msg 99 is still pending and correlates normally.
	u.OnEventInInstance("", "rpki", sharedPeer, 99, `sec-flush-default`)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 4
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if got[3] != (pair{primary: "flush-default", secondary: "sec-flush-default"}) {
		t.Fatalf("default msg 99 lost after red flush: got %+v", got[3])
	}
}
