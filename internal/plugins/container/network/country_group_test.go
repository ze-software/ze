// Design: docs/architecture/container/network.md -- container network check with country address groups
// Related: policy.go -- detectLiveDestinationTokens

package network

import (
	"testing"

	"github.com/ze-software/ze/internal/core/policygroup"
	_ "github.com/ze-software/ze/internal/plugins/addressgroup" // Register real country source identity extractor.
)

// VALIDATES: spec-no-built-in-servers AC-6 -- the container network check
// accepts a firewall rule naming a valid country address group when no
// system/rir section reaches it (partial SourceIdentity is a non-error result),
// and still refuses a country group with an invalid country code.
// PREVENTS: container network policy verification rejecting valid country
// groups after built-in RIR addresses are removed.
func TestContainerNetworkAcceptsCountryGroup(t *testing.T) {
	t.Run("valid country group accepted without RIR section", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			policygroup.KindAddress: map[string]any{
				"eu-sample": map[string]any{
					"country": []any{"NL", "DE"},
				},
			},
		})
		sourced, dynamic, hasLive, err := detectLiveDestinationTokens(
			"firewall table wan chain forward term allow-nl when destination-address",
			[]string{"@eu-sample"},
			groups,
		)
		if err != nil {
			t.Fatalf("detectLiveDestinationTokens refused valid country group: %v", err)
		}
		if !hasLive {
			t.Fatal("expected hasLive=true for country address-group")
		}
		if len(dynamic) != 0 {
			t.Fatalf("expected no dynamic groups, got %v", dynamic)
		}
		if len(sourced) != 1 || sourced[0] != "eu-sample" {
			t.Fatalf("sourced = %v, want [eu-sample]", sourced)
		}
	})

	t.Run("invalid country code still refused", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			policygroup.KindAddress: map[string]any{
				"bad-cc": map[string]any{
					"country": []any{"XX"},
				},
			},
		})
		_, _, _, err := detectLiveDestinationTokens(
			"firewall table wan chain forward term allow-bad when destination-address",
			[]string{"@bad-cc"},
			groups,
		)
		if err == nil {
			t.Fatal("detectLiveDestinationTokens accepted invalid country code XX; want error")
		}
	})
}
