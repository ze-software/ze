// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds of the `show ospf*` `| limit` keys
// Related: limit_kinds.go -- the kinds under test
// Related: cmd_pipes.go -- the handlers whose accepted sets the kinds keep

package ospf

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// TestOSPFLimitKindsAcceptHandlerSets pins that each `show ospf*` `| limit` key
// kind accepts exactly the values its handler accepted before the dispatcher
// judged it, without regard to case as the handlers lowered them:
// ospf-address-family the four names afFromCanonicalName maps
// (parseOSPFV3SimpleLimit, selectInstances), ospf-lsa-type the keys of
// ospfDatabaseTypeMap (parseOSPFV2DatabaseLimit), ospfv3-lsa-type the keys of
// ospfV3DatabaseTypeMap and ospf-lsa-scope the words v3ScopeSelector maps
// (parseOSPFV3DatabaseLimits). The two LSA-type sets differ, so they are two
// kinds.
//
// VALIDATES: spec-cli-command-rationalization-families AC-13 for the OSPF keys.
// PREVENTS: the move of the judgment widening or narrowing an accepted set, or
// one LSA-type kind judging both OSPF versions.
func TestOSPFLimitKindsAcceptHandlerSets(t *testing.T) {
	v2Types := make([]string, 0, len(ospfDatabaseTypeMap))
	for name := range ospfDatabaseTypeMap {
		v2Types = append(v2Types, name)
	}
	v3Types := make([]string, 0, len(ospfV3DatabaseTypeMap))
	for name := range ospfV3DatabaseTypeMap {
		v3Types = append(v3Types, name)
	}
	cases := []struct {
		kind     string
		accepted []string
		refused  []string
	}{
		{
			kind:     valueKindAddressFamily,
			accepted: []string{afNameIPv6Unicast, afNameIPv6Multicast, afNameIPv4Unicast, "IPv4-Multicast"},
			refused:  []string{"bogus", "ipv6", "ipv4/unicast", ""},
		},
		{
			kind:     valueKindLSAType,
			accepted: append(v2Types, "ROUTER"),
			refused:  []string{"bogus", "inter-area-prefix", ospfV3TypeExtended, "grace", ""},
		},
		{
			kind:     valueKindV3LSAType,
			accepted: append(v3Types, "Extended"),
			refused:  []string{"bogus", dbTypeOpaqueArea, dbTypeOpaqueLink, ""},
		},
		{
			kind:     valueKindLSAScope,
			accepted: []string{"all", extRegistryLink, scopeLinkLocal, scopeAreaName, scopeASName, "AREA"},
			refused:  []string{"reserved", "global", ""},
		},
	}
	for _, tc := range cases {
		kind, found := command.LookupValueKind(tc.kind)
		if !found {
			t.Fatalf("value kind %s is not registered", tc.kind)
		}
		for _, value := range tc.accepted {
			got, verdict, _ := kind.Check(value)
			if verdict != command.ValueAccepted {
				t.Errorf("%s Check(%q) verdict = %v, want accepted", tc.kind, value, verdict)
				continue
			}
			want := strings.ToLower(value)
			if got != want {
				t.Errorf("%s Check(%q) = %q, want %q", tc.kind, value, got, want)
			}
		}
		for _, value := range append(tc.refused, strings.Repeat("x", 100)) {
			if _, verdict, _ := kind.Check(value); verdict == command.ValueAccepted {
				t.Errorf("%s Check(%q) accepted, want refused", tc.kind, value)
			}
		}
		for _, name := range kind.Enumerate() {
			if _, verdict, _ := kind.Check(name); verdict != command.ValueAccepted {
				t.Errorf("%s enumerates %q, which its check refuses", tc.kind, name)
			}
		}
	}
	for _, scope := range v3ScopeValues {
		if _, err := v3ScopeSelector(scope); err != nil {
			t.Errorf("v3ScopeValues holds %q, which v3ScopeSelector refuses: %v", scope, err)
		}
	}
}
