package segmentrouting

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestParseLocatorsValidAndCanonical validates canonical locator prefix
// acceptance across boundary lengths (/16, /48, /64, /126), sorted ordering,
// lookup helpers, and empty/absent sections.
//
// VALIDATES: spec-vpp-srv6-service-policy AC-2 -- valid canonical IPv6 locator
// prefixes from /16 through /126 parse into an immutable sorted LocatorSet.
// PREVENTS: false rejections of valid boundary prefixes or nondeterministic
// iteration order over Go maps.
func TestParseLocatorsValidAndCanonical(t *testing.T) {
	t.Run("missing and empty sections", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			candidate map[string]any
		}{
			{"nil candidate", nil},
			{"empty candidate", map[string]any{}},
			{"absent srv6", map[string]any{"segment-routing": map[string]any{}}},
			{"empty srv6", map[string]any{"segment-routing": map[string]any{"srv6": map[string]any{}}}},
			{"empty locator map", map[string]any{"segment-routing": map[string]any{"srv6": map[string]any{"locator": map[string]any{}}}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				set, err := ParseCandidate(tc.candidate)
				if err != nil {
					t.Fatalf("ParseCandidate returned unexpected error: %v", err)
				}
				if set.Len() != 0 {
					t.Fatalf("Len() = %d, want 0", set.Len())
				}
				if _, ok := set.Single(); ok {
					t.Fatal("Single() = true on empty set, want false")
				}
			})
		}
	})

	t.Run("single locator and boundary lengths", func(t *testing.T) {
		for _, raw := range []string{
			"2001::/16",
			"2001:db8:96::/48",
			"2001:db8:96::/64",
			"2001:db8:96::/126",
			"fc00:1::/48",
		} {
			t.Run(raw, func(t *testing.T) {
				got, err := ValidateLocatorPrefix(raw)
				if err != nil {
					t.Fatalf("ValidateLocatorPrefix(%q) failed: %v", raw, err)
				}
				want := netip.MustParsePrefix(raw)
				if got != want {
					t.Fatalf("ValidateLocatorPrefix(%q) = %s, want %s", raw, got, want)
				}
			})
		}
	})

	t.Run("multiple non-overlapping locators in deterministic sorted order", func(t *testing.T) {
		section := map[string]any{
			"locator": map[string]any{
				"zeta":  map[string]any{"prefix": "2001:db8:3::/126"},
				"alpha": map[string]any{"prefix": "2001:db8:1::/48"},
				"mid":   map[string]any{"prefix": "2001:db8:2::/64"},
			},
		}
		set, err := ParseSRv6Section(section)
		if err != nil {
			t.Fatalf("ParseSRv6Section failed: %v", err)
		}
		if set.Len() != 3 {
			t.Fatalf("Len() = %d, want 3", set.Len())
		}
		wantNames := []string{"alpha", "mid", "zeta"}
		if !slices.Equal(set.Names(), wantNames) {
			t.Fatalf("Names() = %v, want %v", set.Names(), wantNames)
		}
		if _, ok := set.Single(); ok {
			t.Fatal("Single() = true for 3 locators, want false")
		}
		loc, ok := set.Lookup("mid")
		if !ok {
			t.Fatal("Lookup(mid) = false, want true")
		}
		if loc.Name() != "mid" || loc.Prefix() != netip.MustParsePrefix("2001:db8:2::/64") {
			t.Fatalf("Lookup(mid) = (%q, %s), want (mid, 2001:db8:2::/64)", loc.Name(), loc.Prefix())
		}
	})

	t.Run("single locator helper", func(t *testing.T) {
		set, err := ParseCandidate(map[string]any{
			"segment-routing": map[string]any{
				"srv6": map[string]any{
					"locator": map[string]any{
						"local": map[string]any{"prefix": "2001:db8:96::/64"},
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("ParseCandidate failed: %v", err)
		}
		single, ok := set.Single()
		if !ok {
			t.Fatal("Single() = false, want true")
		}
		if single.Name() != "local" || single.Prefix() != netip.MustParsePrefix("2001:db8:96::/64") {
			t.Fatalf("Single() = (%q, %s)", single.Name(), single.Prefix())
		}
	})
}

// TestParseLocatorsRejectsInvalidAndOverlapping validates every boundary and
// security refusal for SRv6 locator prefixes and pairwise overlaps.
//
// VALIDATES: spec-vpp-srv6-service-policy AC-2 -- rejects /0../15, /127../128,
// host bits set, IPv4, IPv4-mapped, reserved ranges (::/96, fe80::/10,
// ff00::/8), missing prefix, and overlapping locators with operator errors.
// PREVENTS: silent acceptance of unusable or colliding locator prefixes.
func TestParseLocatorsRejectsInvalidAndOverlapping(t *testing.T) {
	prefixCases := []struct {
		name        string
		raw         string
		wantProblem string
		wantFix     string
	}{
		{
			name:        "too short /15",
			raw:         "2000::/15",
			wantProblem: "shorter than /16",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "too short /0",
			raw:         "::/0",
			wantProblem: "shorter than /16",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "too long /127",
			raw:         "2001:db8:96::/127",
			wantProblem: "longer than /126",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "too long /128",
			raw:         "2001:db8:96::1/128",
			wantProblem: "longer than /126",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "host bits set",
			raw:         "2001:db8:1::1/64",
			wantProblem: "host bits set",
			wantFix:     "set segment-routing srv6 locator test prefix 2001:db8:1::/64",
		},
		{
			name:        "IPv4 prefix",
			raw:         "192.0.2.0/24",
			wantProblem: "not an IPv6 prefix",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "IPv4-mapped IPv6 prefix",
			raw:         "::ffff:192.0.2.0/112",
			wantProblem: "IPv4-mapped",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "reserved unspecified range ::/64",
			raw:         "::/64",
			wantProblem: "overlaps reserved IPv6 range ::/96",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "reserved unspecified range ::/96",
			raw:         "::/96",
			wantProblem: "overlaps reserved IPv6 range ::/96",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "reserved link-local fe80::/64",
			raw:         "fe80::/64",
			wantProblem: "overlaps reserved IPv6 range fe80::/10",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "reserved link-local sub-prefix febf::/16",
			raw:         "febf::/16",
			wantProblem: "overlaps reserved IPv6 range fe80::/10",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "reserved multicast ff00::/16",
			raw:         "ff00::/16",
			wantProblem: "overlaps reserved IPv6 range ff00::/8",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
		{
			name:        "unparseable syntax",
			raw:         "not-a-prefix",
			wantProblem: "not a valid IPv6 CIDR prefix",
			wantFix:     "set segment-routing srv6 locator test prefix <ipv6-prefix>",
		},
	}

	for _, tc := range prefixCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSRv6Section(map[string]any{
				"locator": map[string]any{
					"test": map[string]any{"prefix": tc.raw},
				},
			})
			if err == nil {
				t.Fatalf("ParseSRv6Section(%q) succeeded, want error containing %q", tc.raw, tc.wantProblem)
			}
			var opErr *opererr.Error
			if !errors.As(err, &opErr) {
				t.Fatalf("error %T (%v) is not *opererr.Error", err, err)
			}
			if !strings.Contains(opErr.Problem(), tc.wantProblem) {
				t.Errorf("Problem() = %q, want substring %q", opErr.Problem(), tc.wantProblem)
			}
			if opErr.Fix() != tc.wantFix {
				t.Errorf("Fix() = %q, want %q", opErr.Fix(), tc.wantFix)
			}
		})
	}

	t.Run("overlapping locators", func(t *testing.T) {
		_, err := ParseSRv6Section(map[string]any{
			"locator": map[string]any{
				"wide":   map[string]any{"prefix": "2001:db8:96::/48"},
				"narrow": map[string]any{"prefix": "2001:db8:96:1::/64"},
			},
		})
		if err == nil {
			t.Fatal("overlapping locators succeeded, want error")
		}
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("error %T (%v) is not *opererr.Error", err, err)
		}
		if !strings.Contains(opErr.Problem(), "narrow") || !strings.Contains(opErr.Problem(), "wide") {
			t.Errorf("Problem() = %q, want both locator names", opErr.Problem())
		}
		if !strings.Contains(opErr.Problem(), "overlaps") {
			t.Errorf("Problem() = %q, want 'overlaps'", opErr.Problem())
		}
	})

	t.Run("missing prefix leaf", func(t *testing.T) {
		_, err := ParseSRv6Section(map[string]any{
			"locator": map[string]any{
				"empty": map[string]any{},
			},
		})
		if err == nil {
			t.Fatal("locator without prefix succeeded, want error")
		}
		if !strings.Contains(err.Error(), "has no prefix") {
			t.Errorf("err = %q, want 'has no prefix'", err.Error())
		}
	})
}

// TestCandidateVerifierRunsThroughConfigVerify proves init() registered the
// segment-routing candidate verifier with config.RegisterCandidateVerifier and
// that config.VerifyPluginConfigMap runs it on candidate maps.
//
// VALIDATES: spec-vpp-srv6-service-policy wiring -- candidate verifier reaches
// config.VerifyPluginConfigMap without a direct import from config.
// PREVENTS: an unregistered verifier that passes unit tests while config
// validation silently accepts invalid locator prefixes.
func TestCandidateVerifierRunsThroughConfigVerify(t *testing.T) {
	// Duplicate registration must fail, proving init() already registered it.
	if err := config.RegisterCandidateVerifier(verifierName, verifyCandidate); err == nil {
		t.Fatal("duplicate RegisterCandidateVerifier succeeded; init() did not register verifier")
	}

	valid := map[string]any{
		"segment-routing": map[string]any{
			"srv6": map[string]any{
				"locator": map[string]any{
					"local": map[string]any{"prefix": "2001:db8:96::/64"},
				},
			},
		},
	}
	if errs := config.RunCandidateVerifiers(nil, valid); len(errs) != 0 {
		t.Fatalf("RunCandidateVerifiers(valid) = %v, want none", errs)
	}

	invalid := map[string]any{
		"segment-routing": map[string]any{
			"srv6": map[string]any{
				"locator": map[string]any{
					"bad": map[string]any{"prefix": "2001:db8:96::/127"},
				},
			},
		},
	}
	errs := config.RunCandidateVerifiers(nil, invalid)
	if len(errs) == 0 {
		t.Fatal("RunCandidateVerifiers(invalid) returned no error, want /127 refusal")
	}
	if !strings.Contains(errs[0].Error(), "longer than /126") {
		t.Errorf("err = %q, want 'longer than /126'", errs[0].Error())
	}
}
