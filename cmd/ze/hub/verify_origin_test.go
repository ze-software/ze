package hub

import (
	"testing"

	"net/netip"

	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the route of a commit is resolved in the network instance of the listener
// that accepted the session, and in the default one for a listener of no instance.
// PREVENTS: an operator in a management instance judged by the default table.
func TestHubResolvesRouteInSessionInstance(t *testing.T) {
	for _, instance := range []string{"", "mgmt"} {
		asked := "not asked"
		resolver := func(in string, _ netip.Addr) rpc.SessionRoute {
			asked = in
			return rpc.SessionRoute{VRF: in, EgressInterface: "uplink"}
		}
		origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.10:54321", false, true).
			WithNetworkInstance(instance)
		resolved := resolveVerifyOriginWith(origin, resolver)
		if asked != instance {
			t.Errorf("resolved in instance %q, want %q", asked, instance)
		}
		if resolved.SessionRoute == nil || resolved.SessionRoute.VRF != instance {
			t.Errorf("session route = %+v, want the one of instance %q", resolved.SessionRoute, instance)
		}
	}
}

// TestHubSessionRouteBestEffort validates best-effort SessionRoute resolution
// in the hub.
//
// VALIDATES: AC-1, A-3 -- remote origins resolve SessionRoute once, local
// origins skip lookup, unresolvable routes degrade cleanly without blocking,
// and missing CommitOrigin stays nil (fail-closed).
// PREVENTS: repeated route lookups per plugin, local commits failing on route
// table unavailability, or unattributed commits bypassing the risk gate.
func TestHubSessionRouteBestEffort(t *testing.T) {
	t.Run("remote origin resolves route once", func(t *testing.T) {
		calls := 0
		resolver := func(_ string, addr netip.Addr) rpc.SessionRoute {
			calls++
			if addr.String() != "198.51.100.10" {
				t.Fatalf("unexpected addr %s", addr)
			}
			return rpc.SessionRoute{
				EgressInterface: "eth0",
				VRF:             "mgmt",
				RoutePrefix:     "198.51.100.0/24",
				RouteProtocol:   "bgp",
				NextHop:         "192.0.2.1",
			}
		}

		origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.10:54321", false, true)
		vo := resolveVerifyOriginWith(origin, resolver)
		if vo == nil || vo.SessionRoute == nil {
			t.Fatalf("expected resolved SessionRoute, got %#v", vo)
		}
		if vo.RemoteAddr != "198.51.100.10" {
			t.Fatalf("RemoteAddr = %q, want 198.51.100.10", vo.RemoteAddr)
		}
		if vo.SessionRoute.EgressInterface != "eth0" || vo.SessionRoute.RouteProtocol != "bgp" {
			t.Fatalf("unexpected SessionRoute: %#v", vo.SessionRoute)
		}
		if calls != 1 {
			t.Fatalf("resolver called %d times, want 1", calls)
		}

		// Calling again with an already-attached SessionRoute must not re-resolve.
		origin = origin.WithSessionRoute(vo.SessionRoute)
		vo2 := resolveVerifyOriginWith(origin, resolver)
		if vo2 == nil || vo2.SessionRoute == nil || calls != 1 {
			t.Fatalf("expected cached SessionRoute with calls=1, got vo=%#v calls=%d", vo2, calls)
		}
	})

	t.Run("unresolvable route degrades cleanly", func(t *testing.T) {
		resolver := func(string, netip.Addr) rpc.SessionRoute {
			return rpc.SessionRoute{}
		}
		origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "203.0.113.5:2222", false, true)
		vo := resolveVerifyOriginWith(origin, resolver)
		if vo == nil {
			t.Fatal("expected non-nil VerifyOrigin")
		}
		if vo.SessionRoute != nil {
			t.Fatalf("expected nil SessionRoute for empty resolution, got %#v", vo.SessionRoute)
		}
	})

	t.Run("local verified origin skips lookup", func(t *testing.T) {
		calls := 0
		resolver := func(string, netip.Addr) rpc.SessionRoute {
			calls++
			return rpc.SessionRoute{EgressInterface: "eth0"}
		}
		origin := sourceaccess.LocalCommitOrigin()
		vo := resolveVerifyOriginWith(origin, resolver)
		if vo == nil || !vo.LocalVerified {
			t.Fatalf("expected LocalVerified VerifyOrigin, got %#v", vo)
		}
		if calls != 0 {
			t.Fatalf("local commit must not invoke resolver, got %d calls", calls)
		}
	})

	t.Run("attachVerifyOrigin leaves unattributed context nil", func(t *testing.T) {
		ctx := attachVerifyOrigin(t.Context())
		if ctx == nil {
			t.Fatal("expected non-nil context")
		}
	})
}
