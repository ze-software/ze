// Design: docs/architecture/l2tp/subscriber-session-model.md -- prefix allocation and release by subscriber ID
// Related: register.go -- handlePrefix, releasePrefixBySubscriberID, onSessionDown

package l2tppool

import (
	"log/slog"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
)

// VALIDATES: the binding L2TP hands each PPP session reaches this plugin
// through its init() registration, and the Release a DHCPv6 Release triggers
// returns the delegated prefix to the pool at once: a second subscriber of a
// one-slot pool gets it while the first session is still up.
// PREVENTS: a released prefix held until session end because nothing read the
// registered releaser, and a session-down after the Release freeing the same
// slot again while another subscriber holds it.
func TestBoundPrefixDelegationReleasesThroughRegisteredPool(t *testing.T) {
	pool, err := newIPv6PrefixPool(netip.MustParsePrefix("2001:db8::/48"), 48)
	if err != nil {
		t.Fatal(err)
	}
	const tunnel uint16 = 71
	first := subscriber.SessionID(subscriber.AccessL2TP, uint64(tunnel), 1)
	second := subscriber.SessionID(subscriber.AccessL2TP, uint64(tunnel), 2)
	poolInstance.v6mu.Lock()
	previous := poolInstance.v6pool
	poolInstance.v6pool = pool
	poolInstance.v6mu.Unlock()
	t.Cleanup(func() {
		poolInstance.releasePrefixBySubscriberID(first)
		poolInstance.releasePrefixBySubscriberID(second)
		poolInstance.v6mu.Lock()
		poolInstance.v6pool = previous
		poolInstance.v6mu.Unlock()
	})

	logger := slog.New(slog.DiscardHandler)
	firstBinding := l2tp.BindPrefixDelegation(l2tp.PrefixRequest{SubscriberID: first, TunnelID: tunnel, SessionID: 1}, logger)
	secondBinding := l2tp.BindPrefixDelegation(l2tp.PrefixRequest{SubscriberID: second, TunnelID: tunnel, SessionID: 2}, logger)
	if firstBinding.Allocate == nil {
		t.Fatal("the registered prefix handler was not bound to the session")
	}
	if firstBinding.Release == nil {
		t.Fatal("the registered prefix releaser was not bound to the session")
	}

	prefix, ok := firstBinding.Allocate()
	if !ok {
		t.Fatal("the first subscriber got no prefix from a free one-slot pool")
	}
	if _, ok := secondBinding.Allocate(); ok {
		t.Fatal("a one-slot pool delegated a second prefix")
	}

	firstBinding.Release(prefix)
	got, ok := secondBinding.Allocate()
	if !ok {
		t.Fatal("the released prefix did not return to the pool before session end")
	}
	if got != prefix {
		t.Fatalf("second subscriber got %s, want the released %s", got, prefix)
	}

	reloadSessionDown(poolInstance, tunnel, 1)
	if _, allocated, _ := pool.stats(); allocated != 1 {
		t.Fatalf("after the first session's teardown: allocated = %d, want 1 (the second subscriber's prefix)", allocated)
	}
	third := l2tp.BindPrefixDelegation(l2tp.PrefixRequest{
		SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(tunnel), 3), TunnelID: tunnel, SessionID: 3,
	}, logger)
	if _, ok := third.Allocate(); ok {
		t.Fatal("the first session's teardown freed the prefix the second subscriber holds")
	}

	secondBinding.Release(got)
	reloadSessionDown(poolInstance, tunnel, 2)
	if _, allocated, _ := pool.stats(); allocated != 0 {
		t.Fatalf("after the second subscriber's Release and teardown: allocated = %d, want 0", allocated)
	}
}
