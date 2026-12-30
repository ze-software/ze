package plugin

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPluginRiskWarnings validates BGP session-path risk warnings when
// RouteProtocol is "bgp".
//
// VALIDATES: AC-7 -- peer removal/disable, policy/group changes, and global
// BGP removal/disable emit "risk" warnings with zero secret leakage; unrelated
// peer edits, non-BGP routes, and local commits emit zero warnings.
// PREVENTS: dropping a remote session's BGP-learned return path silently or
// leaking peer credentials into warning text.
func TestPluginRiskWarnings(t *testing.T) {
	baseTree := func() map[string]any {
		return map[string]any{
			"peer": map[string]any{
				"transit-a": map[string]any{
					"group": "upstreams",
					"connection": map[string]any{
						"remote": map[string]any{"ip": "192.0.2.1", "as": "65002"},
						"md5":    map[string]any{"password": "bgp-secret-value"},
					},
					"policy": map[string]any{"import": []any{"accept-all"}},
				},
				"unrelated": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "192.0.2.99", "as": "65099"},
					},
					"description": "old",
				},
			},
			"group": map[string]any{
				"upstreams": map[string]any{
					"policy": map[string]any{"import": []any{"upstream-in"}},
				},
			},
		}
	}

	origin := func(proto, nextHop, prefix string) *rpc.VerifyOrigin {
		return &rpc.VerifyOrigin{
			Surface:    "ssh",
			RemoteAddr: "198.51.100.10",
			SessionRoute: &rpc.SessionRoute{
				RouteProtocol: proto,
				NextHop:       nextHop,
				RoutePrefix:   prefix,
			},
		}
	}

	t.Run("unrelated peer edit emits zero warnings", func(t *testing.T) {
		cand := baseTree()
		unrelated := mapAt(t, cand, "peer", "unrelated")
		unrelated["description"] = "new"
		unrelated["disable"] = "true"
		if got := checkBGPRiskWarnings(baseTree(), cand, origin("bgp", "192.0.2.1", "198.51.100.0/24")); len(got) != 0 {
			t.Fatalf("expected 0 warnings, got %#v", got)
		}
	})

	t.Run("non-bgp route emits zero warnings", func(t *testing.T) {
		cand := map[string]any{}
		if got := checkBGPRiskWarnings(baseTree(), cand, origin("static", "192.0.2.1", "198.51.100.0/24")); len(got) != 0 {
			t.Fatalf("expected 0 warnings for static route, got %#v", got)
		}
	})

	t.Run("md5 password change alone emits zero warnings and leaks no secret", func(t *testing.T) {
		cand := baseTree()
		mapAt(t, cand, "peer", "transit-a", "connection", "md5")["password"] = "rotated-secret-value"
		if got := checkBGPRiskWarnings(baseTree(), cand, origin("bgp", "192.0.2.1", "198.51.100.0/24")); len(got) != 0 {
			t.Fatalf("expected 0 warnings for md5-only change, got %#v", got)
		}
	})

	cases := []struct {
		name     string
		mutate   func(*testing.T, map[string]any) map[string]any
		wantCode string
	}{
		{
			name: "remove matching peer",
			mutate: func(t *testing.T, c map[string]any) map[string]any {
				delete(mapAt(t, c, "peer"), "transit-a")
				return c
			},
			wantCode: riskCodeBGPPeerRemoved,
		},
		{
			name: "disable matching peer",
			mutate: func(t *testing.T, c map[string]any) map[string]any {
				mapAt(t, c, "peer", "transit-a")["disable"] = "true"
				return c
			},
			wantCode: riskCodeBGPPeerDisabled,
		},
		{
			name: "modify policy on matching peer",
			mutate: func(t *testing.T, c map[string]any) map[string]any {
				mapAt(t, c, "peer", "transit-a")["policy"] = map[string]any{"import": []any{"reject-all"}}
				return c
			},
			wantCode: riskCodeBGPPolicyChanged,
		},
		{
			name: "modify group used by matching peer",
			mutate: func(t *testing.T, c map[string]any) map[string]any {
				mapAt(t, c, "group", "upstreams")["policy"] = map[string]any{"import": []any{"deny"}}
				return c
			},
			wantCode: riskCodeBGPGroupChanged,
		},
		{
			name: "remove entire bgp root",
			mutate: func(*testing.T, map[string]any) map[string]any {
				return map[string]any{}
			},
			wantCode: riskCodeBGPRootRemoved,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cand := tc.mutate(t, baseTree())
			warnings := checkBGPRiskWarnings(baseTree(), cand, origin("bgp", "192.0.2.1", "198.51.100.0/24"))
			if len(warnings) == 0 {
				t.Fatalf("expected risk warning %q, got none", tc.wantCode)
			}
			found := false
			for _, w := range warnings {
				if w.Severity != rpc.VerifyWarningSeverityRisk {
					t.Fatalf("expected risk severity, got %#v", w)
				}
				if w.Code == tc.wantCode {
					found = true
				}
				combined := w.Subject + " " + w.Message + " " + w.Fix
				if strings.Contains(combined, "bgp-secret-value") || strings.Contains(combined, "rotated-secret-value") {
					t.Fatalf("warning leaked secret: %#v", w)
				}
			}
			if !found {
				t.Fatalf("expected code %q in %#v", tc.wantCode, warnings)
			}
		})
	}
}

func mapAt(t *testing.T, root map[string]any, keys ...string) map[string]any {
	t.Helper()
	cur := root
	for _, key := range keys {
		next, ok := cur[key].(map[string]any)
		if !ok {
			t.Fatalf("key %q is %T, want map[string]any", key, cur[key])
		}
		cur = next
	}
	return cur
}
