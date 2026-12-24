package static

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPluginRiskWarnings validates static-route session-path risk warnings when
// RouteProtocol is "static".
//
// VALIDATES: AC-7 -- removing or changing next-hop/action of a static route
// covering SessionRoute.RoutePrefix (or RemoteAddr fallback) emits "risk"
// warnings; unrelated routes, description-only edits, wrong VRF, non-static
// protocols, and local commits emit zero warnings.
// PREVENTS: dropping a remote operator's static return route without warning.
func TestPluginRiskWarnings(t *testing.T) {
	baseRoutes := []staticRoute{
		{
			Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
			Table:    0,
			Action:   actionForward,
			NextHops: []nextHop{{Address: netip.MustParseAddr("192.0.2.1")}},
		},
		{
			Prefix:   netip.MustParsePrefix("203.0.113.0/24"),
			Table:    0,
			Action:   actionForward,
			NextHops: []nextHop{{Address: netip.MustParseAddr("192.0.2.2")}},
		},
	}

	origin := func(proto, prefix, vrf, remote string) *rpc.VerifyOrigin {
		return &rpc.VerifyOrigin{
			Surface:    "ssh",
			RemoteAddr: remote,
			SessionRoute: &rpc.SessionRoute{
				RouteProtocol: proto,
				RoutePrefix:   prefix,
				VRF:           vrf,
			},
		}
	}

	t.Run("unrelated route removal emits zero warnings", func(t *testing.T) {
		cand := []staticRoute{baseRoutes[0]}
		if got := checkStaticRiskWarnings(baseRoutes, cand, origin("static", "198.51.100.0/24", "", "198.51.100.9")); len(got) != 0 {
			t.Fatalf("expected 0 warnings, got %#v", got)
		}
	})

	t.Run("description-only change emits zero warnings", func(t *testing.T) {
		cand := []staticRoute{baseRoutes[0], baseRoutes[1]}
		cand[0].Description = "mgmt return"
		if got := checkStaticRiskWarnings(baseRoutes, cand, origin("static", "198.51.100.0/24", "", "198.51.100.9")); len(got) != 0 {
			t.Fatalf("expected 0 warnings, got %#v", got)
		}
	})

	t.Run("non-static route protocol emits zero warnings", func(t *testing.T) {
		if got := checkStaticRiskWarnings(baseRoutes, nil, origin("bgp", "198.51.100.0/24", "", "198.51.100.9")); len(got) != 0 {
			t.Fatalf("expected 0 warnings for bgp route, got %#v", got)
		}
	})

	t.Run("local verified commit emits zero warnings", func(t *testing.T) {
		vo := origin("static", "198.51.100.0/24", "", "198.51.100.9")
		vo.LocalVerified = true
		if got := checkStaticRiskWarnings(baseRoutes, nil, vo); len(got) != 0 {
			t.Fatalf("expected 0 warnings for local commit, got %#v", got)
		}
	})

	t.Run("wrong VRF emits zero warnings", func(t *testing.T) {
		if got := checkStaticRiskWarnings(baseRoutes, nil, origin("static", "198.51.100.0/24", "mgmt", "198.51.100.9")); len(got) != 0 {
			t.Fatalf("expected 0 warnings for unmatched VRF, got %#v", got)
		}
	})

	t.Run("removing covering route emits risk warning", func(t *testing.T) {
		cand := []staticRoute{baseRoutes[1]}
		warnings := checkStaticRiskWarnings(baseRoutes, cand, origin("static", "198.51.100.0/24", "", "198.51.100.9"))
		if len(warnings) != 1 || warnings[0].Code != riskCodeStaticRemoved || warnings[0].Severity != rpc.VerifyWarningSeverityRisk {
			t.Fatalf("unexpected warnings: %#v", warnings)
		}
	})

	t.Run("changing next-hop emits risk warning", func(t *testing.T) {
		cand := []staticRoute{
			{
				Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
				Table:    0,
				Action:   actionForward,
				NextHops: []nextHop{{Address: netip.MustParseAddr("192.0.2.254")}},
			},
			baseRoutes[1],
		}
		warnings := checkStaticRiskWarnings(baseRoutes, cand, origin("static", "198.51.100.0/24", "", "198.51.100.9"))
		if len(warnings) != 1 || warnings[0].Code != riskCodeStaticChanged || warnings[0].Severity != rpc.VerifyWarningSeverityRisk {
			t.Fatalf("unexpected warnings: %#v", warnings)
		}
	})

	t.Run("remote address fallback matches covering prefix", func(t *testing.T) {
		cand := []staticRoute{baseRoutes[1]}
		warnings := checkStaticRiskWarnings(baseRoutes, cand, origin("static", "", "", "198.51.100.9:4242"))
		if len(warnings) != 1 || warnings[0].Code != riskCodeStaticRemoved {
			t.Fatalf("unexpected warnings: %#v", warnings)
		}
	})
}
