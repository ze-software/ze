// Design: docs/guide/route-policy.md -- pure-data prefix-list with named entries and exact-match default
// Related: config.go -- parsePrefixListEntries
// Related: condition.go -- compileRouteCondition

package filter_prefix

import (
	"fmt"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// TestPrefixListExactDefaultAndMultiRangeOnSameBase verifies that pure-data
// named prefix-list entries allow multiple length ranges on the same base
// prefix (0.0.0.0/0 le 7 and 0.0.0.0/0 ge 25) and default omitted ge/le to
// exact prefix length matching.
//
// VALIDATES: Named entries avoid key collision on identical base CIDRs,
// le-only matches prefixLen..le, ge-only matches ge..familyMax, and omitted
// ge/le matches only the exact prefix length.
// PREVENTS: Key collision on 0.0.0.0/0 multi-range lists and accidental
// match-all behavior when 0.0.0.0/0 is written without le.
func TestPrefixListExactDefaultAndMultiRangeOnSameBase(t *testing.T) {
	const cfgText = `
policy {
	prefix-list BAD-LENGTH-V4 {
		entry too-big {
			prefix 0.0.0.0/0;
			le 7;
		}
		entry too-small {
			prefix 0.0.0.0/0;
			ge 25;
		}
	}
	prefix-list EXACT-DEFAULT {
		entry exact-default {
			prefix 0.0.0.0/0;
		}
	}
	prefix-list BAD-LENGTH-V6 {
		entry too-big {
			prefix ::/0;
			le 15;
		}
		entry too-small {
			prefix ::/0;
			ge 49;
		}
	}
	prefix-list EXACT-DEFAULT-V6 {
		entry exact-default {
			prefix ::/0;
		}
	}
}
`
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	policyTree := tree.GetContainer(policy.RootName)
	if policyTree == nil {
		t.Fatal("parsed config missing policy container")
	}
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}
	policySchema, ok := schema.Get(policy.RootName).(*config.ContainerNode)
	if !ok {
		t.Fatal("policy root is not a container in loaded schema")
	}
	reg, err := policy.BuildRegistry(policyTree, policySchema)
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}
	resolve := func(name, listType string) (map[string]any, error) {
		if cfg, found := reg.LookupData(listType, name); found {
			return cfg, nil
		}
		return nil, fmt.Errorf("pure-data list %s %q not found in registry", listType, name)
	}

	badLenCheck, err := compileRouteCondition("BAD-LENGTH-V4", resolve)
	if err != nil {
		t.Fatalf("compile BAD-LENGTH-V4: %v", err)
	}
	for _, tc := range []struct {
		prefix string
		want   bool
	}{
		{"0.0.0.0/0", true},
		{"10.0.0.0/7", true},
		{"10.0.0.0/8", false},
		{"192.0.2.0/24", false},
		{"192.0.2.0/25", true},
		{"192.0.2.1/32", true},
	} {
		t.Run("bad-length/"+tc.prefix, func(t *testing.T) {
			r := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix(tc.prefix)}
			got, evalErr := badLenCheck(&r)
			if evalErr != nil {
				t.Fatalf("evaluate %s: %v", tc.prefix, evalErr)
			}
			if got != tc.want {
				t.Errorf("BAD-LENGTH-V4 match(%s) = %v, want %v", tc.prefix, got, tc.want)
			}
		})
	}

	exactCheck, err := compileRouteCondition("EXACT-DEFAULT", resolve)
	if err != nil {
		t.Fatalf("compile EXACT-DEFAULT: %v", err)
	}
	for _, tc := range []struct {
		prefix string
		want   bool
	}{
		{"0.0.0.0/0", true},
		{"10.0.0.0/8", false},
	} {
		t.Run("exact-default/"+tc.prefix, func(t *testing.T) {
			r := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix(tc.prefix)}
			got, evalErr := exactCheck(&r)
			if evalErr != nil {
				t.Fatalf("evaluate %s: %v", tc.prefix, evalErr)
			}
			if got != tc.want {
				t.Errorf("EXACT-DEFAULT match(%s) = %v, want %v", tc.prefix, got, tc.want)
			}
		})
	}

	badLenV6Check, err := compileRouteCondition("BAD-LENGTH-V6", resolve)
	if err != nil {
		t.Fatalf("compile BAD-LENGTH-V6: %v", err)
	}
	for _, tc := range []struct {
		prefix string
		want   bool
	}{
		{"::/0", true},
		{"2000::/15", true},
		{"2001:db8::/32", false},
		{"2001:db8::/48", false},
		{"2001:db8::/49", true},
		{"2001:db8::1/128", true},
	} {
		t.Run("bad-length-v6/"+tc.prefix, func(t *testing.T) {
			r := ribpolicy.Route{Family: family.IPv6Unicast, Prefix: netip.MustParsePrefix(tc.prefix)}
			got, evalErr := badLenV6Check(&r)
			if evalErr != nil {
				t.Fatalf("evaluate %s: %v", tc.prefix, evalErr)
			}
			if got != tc.want {
				t.Errorf("BAD-LENGTH-V6 match(%s) = %v, want %v", tc.prefix, got, tc.want)
			}
		})
	}

	exactV6Check, err := compileRouteCondition("EXACT-DEFAULT-V6", resolve)
	if err != nil {
		t.Fatalf("compile EXACT-DEFAULT-V6: %v", err)
	}
	for _, tc := range []struct {
		prefix string
		want   bool
	}{
		{"::/0", true},
		{"2001:db8::/32", false},
	} {
		t.Run("exact-default-v6/"+tc.prefix, func(t *testing.T) {
			r := ribpolicy.Route{Family: family.IPv6Unicast, Prefix: netip.MustParsePrefix(tc.prefix)}
			got, evalErr := exactV6Check(&r)
			if evalErr != nil {
				t.Fatalf("evaluate %s: %v", tc.prefix, evalErr)
			}
			if got != tc.want {
				t.Errorf("EXACT-DEFAULT-V6 match(%s) = %v, want %v", tc.prefix, got, tc.want)
			}
		})
	}
}
