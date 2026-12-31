// Design: docs/architecture/hub-architecture.md -- what a start of BGP learned from the last run
// Related: restart_start.go -- keepRoutesForRestart

package reactor

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// VALIDATES: AC-16 (c), AC-15 (f): a planned restart closes the Loc-RIBs to BGP
// before it begins to stop a session, and an ordinary stop never does.
// PREVENTS: a session that closes for the restart taking its routes out of the
// kernel, which has to forward with them while Ze is down.
//
// Method: the refusal waits for a writer that already holds a shard. The test
// keeps one there, so StopForRestart waits between the refusal and the stop, and
// the reactor MUST NOT be stopping yet.
//
// RFC requirement: RFC4724-4.1-1 positive -- a planned restart closes the Loc-RIBs to BGP before it begins to stop a session, and a later withdrawal by BGP leaves the route in place.
func TestStopForRestartRefusesBGPBeforeFirstClose(t *testing.T) {
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	bgpPath := locrib.Path{Source: retainedroutes.Source, NextHop: netip.MustParseAddr("192.0.2.1"), IsBGP: true}

	build := func(t *testing.T) (*Reactor, *locrib.TableSet, *locrib.RIB) {
		t.Helper()
		r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
		tables := locrib.NewTableSet()
		blue, err := tables.Table(1001)
		require.NoError(t, err)
		r.SetRouteTables(tables)
		require.NoError(t, r.Start())
		t.Cleanup(func() {
			r.Stop()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			assert.NoError(t, r.Wait(ctx))
		})
		return r, tables, blue
	}
	// refused reports whether blue drops a new BGP route. Each call takes a prefix of its
	// own: a refusal that begins between an insert and its removal keeps that route.
	probe := netip.MustParseAddr("100.64.0.0")
	refused := func(blue *locrib.RIB) bool {
		probe = probe.Next()
		host := netip.PrefixFrom(probe, 32)
		blue.Insert(family.IPv4Unicast, host, bgpPath)
		_, stored := blue.Best(family.IPv4Unicast, host)
		blue.Remove(family.IPv4Unicast, host, retainedroutes.Source, 0)
		return !stored
	}

	t.Run("restart", func(t *testing.T) {
		r, tables, blue := build(t)
		tables.Main().Insert(family.IPv4Unicast, prefix, bgpPath)

		held, release := make(chan struct{}), make(chan struct{})
		unsubscribe := tables.Main().OnChange(func(locrib.Change) {
			close(held)
			<-release
		})
		written := make(chan struct{})
		go func() {
			defer close(written)
			tables.Main().Insert(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.0/24"),
				locrib.Path{Source: redistevents.RegisterProtocol("ospf"), NextHop: netip.MustParseAddr("192.0.2.9")})
		}()
		ended := func(done <-chan struct{}, what string) {
			t.Helper()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal(what)
			}
		}
		ended(held, "the writer never reached the Loc-RIB subscriber")

		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			r.StopForRestart()
		}()
		require.Eventually(t, func() bool { return refused(blue) }, 5*time.Second, time.Millisecond)
		r.mu.RLock()
		stopping := r.stopping
		r.mu.RUnlock()
		assert.False(t, stopping, "the sessions close before BGP is closed out of the Loc-RIB")

		close(release)
		ended(written, "the writer did not end")
		ended(stopped, "StopForRestart did not end")
		unsubscribe()
		tables.Main().Remove(family.IPv4Unicast, prefix, retainedroutes.Source, 0)
		_, stored := tables.Main().Best(family.IPv4Unicast, prefix)
		assert.True(t, stored, "a withdrawal after the refusal changes nothing")
	})
	t.Run("ordinary stop", func(t *testing.T) {
		r, _, blue := build(t)
		r.Stop()
		assert.False(t, refused(blue))
	})
}
