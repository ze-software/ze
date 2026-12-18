// Design: docs/architecture/config/yang-config-design.md -- Address pair group and external source tests

package policy

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func init() {
	err := policygroup.RegisterPacketSetSource("fixture-ext", func(_, name string, group map[string]any) (policygroup.PacketSetSpec, error) {
		cfg, ok := group["fixture-ext"].(map[string]any)
		if !ok {
			return policygroup.PacketSetSpec{}, errors.New("fixture-ext requires map")
		}
		fam, _ := cfg["family"].(string)
		if fam != "ipv4" && fam != "ipv6" {
			return policygroup.PacketSetSpec{}, errors.New("fixture-ext requires ipv4 or ipv6")
		}
		interval := true
		if raw, ok := cfg["interval"]; ok {
			if raw == false || raw == "false" {
				interval = false
			}
		}
		return policygroup.PacketSetSpec{
			Name:     name,
			Source:   "fixture-ext",
			Family:   fam,
			Interval: interval,
			External: true,
		}, nil
	})
	if err != nil {
		panic("BUG: policy: fixture external packet-set source registration failed: " + err.Error())
	}
}

// TestParseAndValidatePairAndExternalGroups validates policy-level parsing,
// normalization, mutual exclusivity, inversion refusals, reference completion,
// and prefix-only reader rejections for address-pair-group and external sources.
//
// VALIDATES: spec-tproxy-intercept-3-composite-and-external-sets AC-1, AC-3.
// PREVENTS: mixed-family pairs, inverted empty or external groups, external
// sources leaking into prefix-only readers or add-to-group targets, and
// missing normalization of bare host addresses or host-bit rejection on CIDRs.
func TestParseAndValidatePairAndExternalGroups(t *testing.T) {
	t.Run("static_pairs_normalize_hosts_and_cidrs", func(t *testing.T) {
		group := map[string]any{
			"description": "intercept matrix",
			"pair": map[string]any{
				"p1": map[string]any{
					"source":      "192.0.2.0/24",
					"destination": "198.51.100.7",
				},
				"p2": map[string]any{
					"source":      "2001:db8:1::1",
					"destination": "2001:db8:2::/48",
				},
			},
		}
		pg, err := policygroup.ParsePairGroup("intercept-pairs", group)
		require.NoError(t, err)
		require.False(t, pg.Empty())
		require.False(t, pg.External)
		require.False(t, pg.Inverted)
		require.True(t, pg.HasIPv4())
		require.True(t, pg.HasIPv6())
		require.Len(t, pg.IPv4, 1)
		require.Equal(t, netip.MustParsePrefix("192.0.2.0/24"), pg.IPv4[0].Src)
		require.Equal(t, netip.MustParsePrefix("198.51.100.7/32"), pg.IPv4[0].Dst)
		require.Len(t, pg.IPv6, 1)
		require.Equal(t, netip.MustParsePrefix("2001:db8:1::1/128"), pg.IPv6[0].Src)
		require.Equal(t, netip.MustParsePrefix("2001:db8:2::/48"), pg.IPv6[0].Dst)
	})

	t.Run("refuses_host_bits_in_pair_cidrs", func(t *testing.T) {
		srcHostBits := map[string]any{
			"pair": map[string]any{
				"p1": map[string]any{
					"source":      "192.0.2.5/24",
					"destination": "198.51.100.7",
				},
			},
		}
		_, err := policygroup.ParsePairGroup("bad-src-host", srcHostBits)
		require.Error(t, err)
		opErr, isOp := errors.AsType[*opererr.Error](err)
		require.True(t, isOp, "expected *opererr.Error, got %T: %v", err, err)
		require.Contains(t, opErr.Problem(), `policy address-pair-group bad-src-host pair p1 source "192.0.2.5/24" has host bits set`)
		require.Contains(t, opErr.Why(), "192.0.2.0/24")
		require.Contains(t, opErr.Fix(), "set policy address-pair-group bad-src-host pair p1 source 192.0.2.0/24")

		dstHostBits := map[string]any{
			"pair": map[string]any{
				"p2": map[string]any{
					"source":      "2001:db8:1::1",
					"destination": "2001:db8::1/64",
				},
			},
		}
		_, err = policygroup.ParsePairGroup("bad-dst-host", dstHostBits)
		require.Error(t, err)
		opErr, isOp = errors.AsType[*opererr.Error](err)
		require.True(t, isOp, "expected *opererr.Error, got %T: %v", err, err)
		require.Contains(t, opErr.Problem(), `policy address-pair-group bad-dst-host pair p2 destination "2001:db8::1/64" has host bits set`)
		require.Contains(t, opErr.Why(), "2001:db8::/64")
		require.Contains(t, opErr.Fix(), "set policy address-pair-group bad-dst-host pair p2 destination 2001:db8::/64")
	})

	t.Run("refuses_mixed_ipv4_ipv6_pair", func(t *testing.T) {
		group := map[string]any{
			"pair": map[string]any{
				"bad": map[string]any{
					"source":      "192.0.2.0/24",
					"destination": "2001:db8::/32",
				},
			},
		}
		_, err := policygroup.ParsePairGroup("mixed", group)
		require.Error(t, err)
		require.ErrorContains(t, err, "mixes IPv4 and IPv6")
	})

	t.Run("refuses_invert_yes_on_empty_static_pair_group", func(t *testing.T) {
		group := map[string]any{
			"invert": "yes",
		}
		_, err := policygroup.ParsePairGroup("empty-inv", group)
		require.Error(t, err)
		require.ErrorContains(t, err, "cannot invert an empty address-pair-group")
	})

	t.Run("accepts_invert_yes_on_nonempty_static_pair_group", func(t *testing.T) {
		group := map[string]any{
			"invert": "yes",
			"pair": map[string]any{
				"p1": map[string]any{
					"source":      "192.0.2.0/24",
					"destination": "198.51.100.0/24",
				},
			},
		}
		pg, err := policygroup.ParsePairGroup("nonempty-inv", group)
		require.NoError(t, err)
		require.True(t, pg.Inverted)
	})

	t.Run("external_pair_group_rules", func(t *testing.T) {
		validExt := map[string]any{
			"fixture-ext": map[string]any{"family": "ipv4"},
		}
		pg, err := policygroup.ParsePairGroup("ext-pairs", validExt)
		require.NoError(t, err)
		require.True(t, pg.External)
		require.True(t, pg.Spec.Interval)
		require.True(t, pg.HasIPv4())
		require.False(t, pg.HasIPv6())
		require.False(t, pg.Empty())

		// invert yes refused on external pair group
		invExt := map[string]any{
			"invert":      "yes",
			"fixture-ext": map[string]any{"family": "ipv4"},
		}
		_, err = policygroup.ParsePairGroup("ext-inv", invExt)
		require.Error(t, err)
		require.ErrorContains(t, err, "NFT_LOOKUP_F_INV")

		// mutual exclusivity between pair and external
		both := map[string]any{
			"pair": map[string]any{
				"p1": map[string]any{"source": "192.0.2.0/24", "destination": "198.51.100.0/24"},
			},
			"fixture-ext": map[string]any{"family": "ipv4"},
		}
		_, err = policygroup.ParsePairGroup("both", both)
		require.Error(t, err)
		require.ErrorContains(t, err, "both pair and fixture-ext")

		// non-external packet-set (dynamic) refused on address-pair-group
		dynPair := map[string]any{
			"fixture-dyn": map[string]any{"family": "ipv4"},
		}
		_, err = policygroup.ParsePairGroup("dyn-pair", dynPair)
		require.Error(t, err)
		require.ErrorContains(t, err, "external")
	})

	t.Run("external_address_group_exclusivity_invert_and_reader_refusal", func(t *testing.T) {
		// Mutual exclusivity with cidr
		_, err := policygroup.Source("both", map[string]any{
			"cidr":        []any{"192.0.2.0/24"},
			"fixture-ext": map[string]any{"family": "ipv4"},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "both cidr and fixture-ext")

		// Mutual exclusivity with dynamic
		_, err = policygroup.Source("dyn-ext", map[string]any{
			"fixture-dyn": map[string]any{"family": "ipv4"},
			"fixture-ext": map[string]any{"family": "ipv4"},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "both fixture-dyn and fixture-ext")

		// invert yes refused on external address-group
		_, err = policygroup.Source("ext-inv", map[string]any{
			"invert":      "yes",
			"fixture-ext": map[string]any{"family": "ipv4"},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "NFT_LOOKUP_F_INV")

		// Prefix-only readers (BGP prefix-list, service ACLs) refuse external address-groups
		lookup := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"ext-targets": map[string]any{
					"fixture-ext": map[string]any{"family": "ipv4"},
				},
				"dyn-targets": map[string]any{
					"fixture-dyn": map[string]any{"family": "ipv4"},
				},
			},
		})
		_, err = policygroup.Resolve("service ssh allow-from", []string{"@ext-targets"}, lookup)
		require.Error(t, err)
		require.ErrorContains(t, err, "packet-set source fixture-ext")

		_, err = policygroup.ResolveStatic("policy prefix-list p entry 10 prefix", []string{"@ext-targets"}, lookup)
		require.Error(t, err)
		require.ErrorContains(t, err, "packet-set source fixture-ext")

		root := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"ext-targets": map[string]any{
						"fixture-ext": map[string]any{"family": "ipv4"},
					},
					"dyn-targets": map[string]any{
						"fixture-dyn": map[string]any{"family": "ipv4"},
					},
				},
			},
		}

		// Non-packet-set reader refuses @ext-targets and omits it from completion
		nonReader := addressGroupReference(root, []string{"service", "ssh", "allow-from"}, yang.ReferenceContext{
			Completion:                  true,
			ReadsPacketSetAddressGroups: false,
		})
		require.False(t, slices.Contains(nonReader.Names, "@ext-targets"))
		require.ErrorContains(t, nonReader.Check("@ext-targets"), "packet-set source fixture-ext")

		// Packet-set reader accepts and completes @ext-targets
		reader := addressGroupReference(root, []string{"firewall", "table", "t", "source-address"}, yang.ReferenceContext{
			Completion:                  true,
			ReadsPacketSetAddressGroups: true,
			Values:                      []string{"@ext-targets"},
			SiblingCount:                1,
		})
		require.True(t, slices.Contains(reader.Names, "@ext-targets"))
		require.NoError(t, reader.Check("@ext-targets"))

		// PacketSetTargetOnly (add-to-group) completes ONLY dynamic, refusing external
		target := addressGroupReference(root, []string{"firewall", "table", "t", "add-to-group", "group"}, yang.ReferenceContext{
			Completion:          true,
			PacketSetTargetOnly: true,
		})
		require.True(t, slices.Contains(target.Names, "@dyn-targets"))
		require.False(t, slices.Contains(target.Names, "@ext-targets"))
		require.NoError(t, target.Check("@dyn-targets"))
		require.ErrorContains(t, target.Check("@ext-targets"), "fixture-ext")
	})

	t.Run("pair_group_reference_completion_and_validation", func(t *testing.T) {
		root := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"unary-only": map[string]any{"cidr": []any{"192.0.2.0/24"}},
				},
				"address-pair-group": map[string]any{
					"intercept-pairs": map[string]any{
						"pair": map[string]any{
							"p1": map[string]any{"source": "192.0.2.0/24", "destination": "198.51.100.0/24"},
						},
					},
					"empty-pairs": map[string]any{},
					"ext-pairs": map[string]any{
						"fixture-ext": map[string]any{"family": "ipv4"},
					},
				},
			},
		}
		at := []string{"firewall", "table", "t", "chain", "c", "term", "r", "when", "source-destination-address"}
		ans := pairGroupReference(root, at, yang.ReferenceContext{
			Completion:   true,
			Values:       []string{"@intercept-pairs"},
			SiblingCount: 1,
		})
		require.Contains(t, ans.Names, "@intercept-pairs")
		require.Contains(t, ans.Names, "@ext-pairs")
		require.NoError(t, ans.Check("@intercept-pairs"))
		require.NoError(t, ans.Check("@ext-pairs"))

		// Non-@ token refused
		require.ErrorContains(t, ans.Check("192.0.2.0/24"), "not a valid address pair group name")

		// Reference to unary address-group names the wrong kind in diagnostics
		err := ans.Check("@unary-only")
		require.Error(t, err)
		require.ErrorContains(t, err, "address-group")

		// Sole empty static pair group refused
		emptyAns := pairGroupReference(root, at, yang.ReferenceContext{
			Values:       []string{"@empty-pairs"},
			SiblingCount: 1,
		})
		require.ErrorContains(t, emptyAns.Check("@empty-pairs"), "only empty address-pair-groups")

		// Empty placeholder beside populated pair group accepted
		mixedAns := pairGroupReference(root, at, yang.ReferenceContext{
			Values:       []string{"@empty-pairs", "@intercept-pairs"},
			SiblingCount: 2,
		})
		require.NoError(t, mixedAns.Check("@empty-pairs"))
		require.NoError(t, mixedAns.Check("@intercept-pairs"))
	})

	t.Run("refuses_nested_and_duplicate_pairs_naming_both", func(t *testing.T) {
		nestedV4 := map[string]any{
			"pair": map[string]any{
				"wide":   map[string]any{"source": "10.0.0.0/8", "destination": "198.51.100.0/24"},
				"narrow": map[string]any{"source": "10.1.0.0/16", "destination": "198.51.100.0/24"},
			},
		}
		_, err := policygroup.ParsePairGroup("nested-v4", nestedV4)
		require.Error(t, err)
		opErr, isOp := errors.AsType[*opererr.Error](err)
		require.True(t, isOp, "expected *opererr.Error, got %T: %v", err, err)
		for _, want := range []string{"nested-v4", "wide", "10.0.0.0/8 -> 198.51.100.0/24", "narrow", "10.1.0.0/16 -> 198.51.100.0/24", "delete policy address-pair-group nested-v4 pair narrow"} {
			require.Contains(t, opErr.Error(), want)
		}

		nestedDstV4 := map[string]any{
			"pair": map[string]any{
				"p1": map[string]any{"source": "10.0.0.0/8", "destination": "198.51.100.0/24"},
				"p2": map[string]any{"source": "10.0.0.0/8", "destination": "198.51.100.128/25"},
			},
		}
		_, err = policygroup.ParsePairGroup("nested-dst-v4", nestedDstV4)
		require.Error(t, err)
		require.ErrorContains(t, err, "p1")
		require.ErrorContains(t, err, "p2")

		dupV4 := map[string]any{
			"pair": map[string]any{
				"first":  map[string]any{"source": "192.0.2.0/24", "destination": "198.51.100.0/24"},
				"second": map[string]any{"source": "192.0.2.0/24", "destination": "198.51.100.0/24"},
			},
		}
		_, err = policygroup.ParsePairGroup("dup-v4", dupV4)
		require.Error(t, err)
		require.ErrorContains(t, err, "first")
		require.ErrorContains(t, err, "second")
		require.ErrorContains(t, err, "duplicates")

		nestedV6 := map[string]any{
			"pair": map[string]any{
				"wide6":   map[string]any{"source": "2001:db8::/32", "destination": "2001:db8:100::/48"},
				"narrow6": map[string]any{"source": "2001:db8:1::/48", "destination": "2001:db8:100::/48"},
			},
		}
		_, err = policygroup.ParsePairGroup("nested-v6", nestedV6)
		require.Error(t, err)
		opErr, isOp = errors.AsType[*opererr.Error](err)
		require.True(t, isOp, "expected *opererr.Error, got %T: %v", err, err)
		for _, want := range []string{"nested-v6", "wide6", "2001:db8::/32 -> 2001:db8:100::/48", "narrow6", "2001:db8:1::/48 -> 2001:db8:100::/48", "delete policy address-pair-group nested-v6 pair narrow6"} {
			require.Contains(t, opErr.Error(), want)
		}

		// Disjoint destinations under nested source, and crossing rectangles (neither sits inside the other), remain accepted.
		nonNested := map[string]any{
			"pair": map[string]any{
				"p1": map[string]any{"source": "10.0.0.0/8", "destination": "198.51.100.0/25"},
				"p2": map[string]any{"source": "10.1.0.0/16", "destination": "198.51.100.0/24"},
				"p3": map[string]any{"source": "10.1.0.0/16", "destination": "198.51.101.0/24"},
				"p4": map[string]any{"source": "2001:db8::/32", "destination": "2001:db8:100::/48"},
				"p5": map[string]any{"source": "2001:db8:1::/48", "destination": "2001:db8:200::/48"},
			},
		}
		pg, err := policygroup.ParsePairGroup("non-nested", nonNested)
		require.NoError(t, err)
		require.Len(t, pg.IPv4, 3)
		require.Len(t, pg.IPv6, 2)
	})
}
