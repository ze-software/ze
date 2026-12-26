// Design: docs/architecture/static-routes.md -- link identity recreation tracking and CheckResolvable
// Related: link.go -- linkWatch and ifaceLinks.state
// Related: locrib.go -- checkNextHopResolvable

package static

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

// VALIDATES: AC-6 -- static/link.go tracks device recreation through opaque
// iface.LinkIdentity (staying quiet when identity is unchanged, reprogramming
// when either the index or backend changes) and static/locrib.go checks
// interface existence via iface.CheckResolvable without reading a raw index.
// PREVENTS: comparing bare integer indices across backends or leaking an
// untyped index from ResolveIndex into Loc-RIB path validation.
func TestStaticLinkIdentityAndCheckResolvable(t *testing.T) {
	t.Run("link.go detects recreation via LinkIdentity and stays quiet when identical", func(t *testing.T) {
		const (
			dev           = "pppoe-id0"
			kernelBackend = "kernel"
			verbApply     = "apply"
		)
		route := staticRoute{
			Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
			Table:    120,
			Action:   actionForward,
			NextHops: []nextHop{{Interface: dev, Weight: 1, Dynamic: true}},
		}

		rec := newOpRecorder()
		links := newFakeLinks()
		links.up[dev] = true
		links.id[dev] = iface.NewTestBinding(dev, dev, kernelBackend, 7).LinkIdentity()
		mgr := newLinkTestManager(rec, links)
		t.Cleanup(mgr.shutdown)

		if err := mgr.applyRoutes([]staticRoute{route}); err != nil {
			t.Fatalf("applyRoutes: %v", err)
		}
		first := rec.next(t, 1)
		if first[0].verb != verbApply {
			t.Fatalf("initial write = %q, want %s", first[0].verb, verbApply)
		}
		rec.none(t)

		// Identical backend + index on LinkUp stays quiet (no spurious reprogram).
		links.sendBackend(t, dev, iface.LinkUp, kernelBackend, 7)
		mgr.mu.Lock()
		w := mgr.watches[dev]
		mgr.mu.Unlock()
		if w == nil {
			t.Fatalf("no linkWatch registered for %q", dev)
		}
		mgr.onLinkEvent(w, iface.NewTestLinkEvent(dev, iface.LinkUp, kernelBackend, 7))
		rec.none(t)

		// Different index on same backend triggers reprogram.
		links.sendBackend(t, dev, iface.LinkUp, kernelBackend, 11)
		moved := rec.next(t, 1)
		if moved[0].verb != verbApply {
			t.Fatalf("recreated index write = %q, want %s", moved[0].verb, verbApply)
		}
		rec.none(t)

		// Same index (11) on a different backend ("vpp") has a distinct
		// LinkIdentity and triggers reprogram.
		links.sendBackend(t, dev, iface.LinkUp, "vpp", 11)
		switched := rec.next(t, 1)
		if switched[0].verb != verbApply {
			t.Fatalf("backend-changed identity write = %q, want %s", switched[0].verb, verbApply)
		}
		rec.none(t)
	})

	t.Run("ifaceLinks.state reads LinkIdentity from iface.Resolve", func(t *testing.T) {
		const dev = "static-identity-state0"
		loadLinkTestIfaceBackend(t, map[string]int{dev: 19})

		up, id := (ifaceLinks{}).state(dev)
		if !up {
			t.Fatalf("ifaceLinks.state(%q) up = false, want true", dev)
		}
		want := iface.NewTestBinding(dev, dev, linkTestIfaceBackendName, 19).LinkIdentity()
		if id != want {
			t.Fatalf("ifaceLinks.state(%q) id = %+v, want %+v", dev, id, want)
		}

		absentUp, absentID := (ifaceLinks{}).state("static-identity-absent0")
		if absentUp {
			t.Fatal("ifaceLinks.state(absent) up = true, want false")
		}
		if absentID != (iface.LinkIdentity{}) {
			t.Fatalf("ifaceLinks.state(absent) id = %+v, want zero LinkIdentity", absentID)
		}
	})

	t.Run("locrib checkNextHopResolvable uses CheckResolvable", func(t *testing.T) {
		const dev = "static-check-resolvable0"

		// Without any loaded backend, CheckResolvable refuses with ErrNoBackendLoaded.
		if err := checkNextHopResolvable(nextHop{Interface: dev}); !errors.Is(err, iface.ErrNoBackendLoaded) {
			t.Fatalf("no-backend err = %v, want ErrNoBackendLoaded", err)
		}

		loadLinkTestIfaceBackend(t, map[string]int{dev: 23})

		if err := checkNextHopResolvable(nextHop{Interface: dev}); err != nil {
			t.Fatalf("resolvable interface returned error: %v", err)
		}
		if err := checkNextHopResolvable(nextHop{Interface: "static-check-missing0"}); err == nil {
			t.Fatal("missing interface resolved unexpectedly")
		}
	})
}
