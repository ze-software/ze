// Design: docs/architecture/dns/geodns.md -- GeoDNS source expansion and longest-prefix matching
// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: source.go -- parseGeoDNSSources, validateGeoDNSSources, expandGeoDNSSources

package geodns

import (
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	geodnsTestLiveSourceNode = "geodns-test-live-source"
	geodnsTestHostEU         = "198.51.100.10"
	geodnsTestHostUS         = "198.51.100.20"
	geodnsTestHostPin        = "198.51.100.30"
	geodnsTestHostDefault    = "198.51.100.99"
)

var geodnsLiveSourceOnce sync.Once

func ensureGeoDNSTestLiveSource(t *testing.T) {
	t.Helper()
	var regErr error
	geodnsLiveSourceOnce.Do(func() {
		regErr = policygroup.RegisterSource(geodnsTestLiveSourceNode, func(string, map[string]any) ([]netip.Prefix, error) {
			return []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, nil
		})
	})
	require.NoError(t, regErr)
}

func geodnsMultiSetServiceJSON(sourcesJSON string) string {
	return `{"service":{"geodns":{"enabled":"true","zone":["geo.test."],"nameserver":["127.0.0.1"],` +
		`"host-set":{` +
		`"eu":{"host":{"app.geo.test.":{"address":["` + geodnsTestHostEU + `"]}}},` +
		`"us":{"host":{"app.geo.test.":{"address":["` + geodnsTestHostUS + `"]}}},` +
		`"pin":{"host":{"app.geo.test.":{"address":["` + geodnsTestHostPin + `"]}}},` +
		`"fallback":{"host":{"app.geo.test.":{"address":["` + geodnsTestHostDefault + `"]}}}` +
		`},"source":{` + sourcesJSON + `}}}}`
}

func geodnsSectionsWithPolicy(serviceJSON, policyJSON string) []sdk.ConfigSection {
	return []sdk.ConfigSection{
		{Root: configRootService, Data: serviceJSON},
		{Root: policy.RootName, Data: policyJSON},
	}
}

func askGeoDNSFromIP(t *testing.T, srcIP string) *dns.Msg {
	t.Helper()
	h := dnsserver.Authoritative(nil, answerQuery)
	req := new(dns.Msg)
	req.SetQuestion("app.geo.test.", dns.TypeA)
	w := &accessCaptureWriter{remote: &net.UDPAddr{IP: net.ParseIP(srcIP), Port: 53000}}
	h(w, req)
	require.NotNil(t, w.written, "GeoDNS must answer query")
	return w.written
}

func buildGeoDNSTree(sources map[string]string, groups map[string]func(*config.Tree)) *config.Tree {
	tree := config.NewTree()
	g := tree.GetOrCreateContainer(configRootService).GetOrCreateContainer(pluginName)
	g.Set("enabled", "true")
	g.AddMultiValueMember("zone", "geo.test.")
	euSet := config.NewTree()
	host := config.NewTree()
	host.AddMultiValueMember("address", geodnsTestHostEU)
	euSet.AddListEntry("host", "app.geo.test.", host)
	g.AddListEntry("host-set", "eu", euSet)
	usSet := config.NewTree()
	usHost := config.NewTree()
	usHost.AddMultiValueMember("address", geodnsTestHostUS)
	usSet.AddListEntry("host", "app.geo.test.", usHost)
	g.AddListEntry("host-set", "us", usSet)

	for key, hostSet := range sources {
		entry := config.NewTree()
		if hostSet != "" {
			entry.Set(sourceFieldHostSet, hostSet)
		}
		g.AddListEntry(sourceListKey, key, entry)
	}
	if len(groups) > 0 {
		pol := tree.GetOrCreateContainer(policy.RootName)
		for name, fill := range groups {
			ag := config.NewTree()
			if fill != nil {
				fill(ag)
			}
			pol.AddListEntry("address-group", name, ag)
		}
	}
	return tree
}

// VALIDATES: spec-address-group-consumers-3-services-protocols AC-5 -- a GeoDNS
// source keyed by @eu expands to one sourceEntry per member across IPv4 and
// IPv6, bare host keys normalize to /32 and /128, longest-prefix matching wins
// over expanded groups, and invert-yes groups expand to their complement.
// PREVENTS: GeoDNS ignoring @group source keys, dropping IPv6 members, or
// breaking longest-prefix precedence after expansion.
func TestSourceGroupExpands(t *testing.T) {
	t.Run("ipv4 and ipv6 answers from @eu with longest-prefix override", func(t *testing.T) {
		t.Cleanup(func() { storeState(nil) })
		svc := geodnsMultiSetServiceJSON(
			`"@eu":{"host-set":"eu"},` +
				`"192.0.2.99":{"host-set":"pin"},` +
				`"2001:db8:e::99":{"host-set":"pin"},` +
				`"0.0.0.0/0":{"host-set":"fallback"},` +
				`"::/0":{"host-set":"fallback"}`,
		)
		pol := `{"policy":{"address-group":{"eu":{"cidr":["192.0.2.0/24","2001:db8:e::/48"]}}}}`
		cfg, present, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
		require.NoError(t, err)
		require.True(t, present)
		require.Len(t, cfg.Sources, 6)
		storeApplied(cfg, 1)

		v4 := askGeoDNSFromIP(t, "192.0.2.9")
		require.Equal(t, dns.RcodeSuccess, v4.Rcode)
		require.Equal(t, geodnsTestHostEU, firstA(v4))

		v6 := askGeoDNSFromIP(t, "2001:db8:e::1")
		require.Equal(t, dns.RcodeSuccess, v6.Rcode)
		require.Equal(t, geodnsTestHostEU, firstA(v6))

		// Bare host keys normalized to /32 and /128 override the broader @eu prefixes.
		pin4 := askGeoDNSFromIP(t, "192.0.2.99")
		require.Equal(t, geodnsTestHostPin, firstA(pin4))
		pin6 := askGeoDNSFromIP(t, "2001:db8:e::99")
		require.Equal(t, geodnsTestHostPin, firstA(pin6))

		// Clients outside @eu draw the catch-all fallback host-set.
		other := askGeoDNSFromIP(t, "203.0.113.5")
		require.Equal(t, geodnsTestHostDefault, firstA(other))
	})

	t.Run("nonempty invert yes group expands to complement", func(t *testing.T) {
		t.Cleanup(func() { storeState(nil) })
		svc := geodnsMultiSetServiceJSON(`"@outside":{"host-set":"eu"}`)
		pol := `{"policy":{"address-group":{"outside":{"cidr":["192.0.2.0/24"],"invert":"yes"}}}}`
		cfg, present, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
		require.NoError(t, err)
		require.True(t, present)
		require.NotEmpty(t, cfg.Sources)
		storeApplied(cfg, 1)

		// Inside excluded prefix: no host-set matched -> NOERROR with empty answer.
		excluded := askGeoDNSFromIP(t, "192.0.2.9")
		require.Equal(t, dns.RcodeSuccess, excluded.Rcode)
		require.Empty(t, excluded.Answer)

		// Outside excluded IPv4 prefix: answered from host-set eu.
		admitted := askGeoDNSFromIP(t, "203.0.113.9")
		require.Equal(t, dns.RcodeSuccess, admitted.Rcode)
		require.Equal(t, geodnsTestHostEU, firstA(admitted))
	})
}

// VALIDATES: spec-address-group-consumers-3-services-protocols AC-14 --
// conflicting host-sets for the same canonical prefix are refused naming both
// keys, the prefix, why there is no unique answer, and the delete fix; equal
// (prefix, host-set) duplicates merge cleanly.
// PREVENTS: silent last-writer-wins overrides when two source keys map one
// prefix to different host-sets, or false refusals on identical mappings.
func TestSourceCollisionRefused(t *testing.T) {
	t.Run("conflicting groups refused naming both keys and fix", func(t *testing.T) {
		svc := geodnsMultiSetServiceJSON(`"@east":{"host-set":"eu"},"@west":{"host-set":"us"}`)
		pol := `{"policy":{"address-group":{"east":{"cidr":["192.0.2.0/24"]},"west":{"cidr":["192.0.2.0/24","203.0.113.0/24"]}}}}`

		_, _, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
		require.Error(t, err)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "collision error must be an *opererr.Error, got %T: %v", err, err)
		require.Contains(t, opErr.Problem(), "@east")
		require.Contains(t, opErr.Problem(), "@west")
		require.Contains(t, opErr.Problem(), "192.0.2.0/24")
		require.Contains(t, opErr.Why(), "unique answer")
		require.Equal(t, "delete service geodns source @west", opErr.Fix())

		// Scoped tree validator enforces the exact same refusal.
		tree := buildGeoDNSTree(
			map[string]string{"@east": "eu", "@west": "us"},
			map[string]func(*config.Tree){
				"east": func(ag *config.Tree) { ag.AddMultiValueMember("cidr", "192.0.2.0/24") },
				"west": func(ag *config.Tree) {
					ag.AddMultiValueMember("cidr", "192.0.2.0/24")
					ag.AddMultiValueMember("cidr", "203.0.113.0/24")
				},
			},
		)
		treeErr := validateGeoDNSSources(tree)
		require.Error(t, treeErr)
		treeOp, ok := errors.AsType[*opererr.Error](treeErr)
		require.True(t, ok)
		require.Equal(t, opErr.Problem(), treeOp.Problem())
		require.Equal(t, opErr.Fix(), treeOp.Fix())
	})

	t.Run("conflicting bare host and /32 refused", func(t *testing.T) {
		svc := geodnsMultiSetServiceJSON(`"192.0.2.5":{"host-set":"eu"},"192.0.2.5/32":{"host-set":"us"}`)
		_, err := parseConfig(svc)
		require.Error(t, err)
		require.ErrorContains(t, err, "192.0.2.5")
		require.ErrorContains(t, err, "192.0.2.5/32")
		require.ErrorContains(t, err, "delete service geodns source 192.0.2.5/32")
	})

	t.Run("identical prefix and host-set duplicates merge cleanly", func(t *testing.T) {
		svc := geodnsMultiSetServiceJSON(
			`"@eu-a":{"host-set":"eu"},` +
				`"@eu-b":{"host-set":"eu"},` +
				`"192.0.2.5":{"host-set":"eu"},` +
				`"192.0.2.5/32":{"host-set":"eu"}`,
		)
		pol := `{"policy":{"address-group":{` +
			`"eu-a":{"cidr":["192.0.2.0/24","192.0.2.0/24"]},` +
			`"eu-b":{"cidr":["192.0.2.0/24"]}` +
			`}}}`
		cfg, present, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, []sourceEntry{
			{Prefix: netip.MustParsePrefix("192.0.2.0/24"), HostSet: "eu"},
			{Prefix: netip.MustParsePrefix("192.0.2.5/32"), HostSet: "eu"},
		}, cfg.Sources)
	})
}

// VALIDATES: spec-address-group-consumers-3-services-protocols AC-13 -- host
// bits on GeoDNS source keys are refused with the canonical network correction
// instead of silently masked, bare host keys normalize to /32 or /128, and
// bare none keys and zone identifiers are refused.
// PREVENTS: silent host-bit masking hiding operator typos or bare none keys
// slipping into the source list.
func TestHostBitsRefusedInGeoDNSSource(t *testing.T) {
	t.Run("ipv4 host bits refused with network correction", func(t *testing.T) {
		_, err := parseConfig(geodnsMultiSetServiceJSON(`"192.0.2.9/24":{"host-set":"eu"}`))
		require.Error(t, err)
		require.ErrorContains(t, err, "service geodns source")
		require.ErrorContains(t, err, "192.0.2.9/24")
		require.ErrorContains(t, err, "192.0.2.0/24")
		require.ErrorContains(t, err, "rename service geodns source 192.0.2.9/24 to 192.0.2.0/24")
	})

	t.Run("ipv6 host bits refused with network correction", func(t *testing.T) {
		_, err := parseConfig(geodnsMultiSetServiceJSON(`"2001:db8::1/64":{"host-set":"eu"}`))
		require.Error(t, err)
		require.ErrorContains(t, err, "2001:db8::/64")
		require.ErrorContains(t, err, "rename service geodns source 2001:db8::1/64 to 2001:db8::/64")
	})

	t.Run("bare ipv4 and ipv6 hosts normalize to /32 and /128", func(t *testing.T) {
		cfg, err := parseConfig(geodnsMultiSetServiceJSON(`"192.0.2.9":{"host-set":"eu"},"2001:db8::9":{"host-set":"us"}`))
		require.NoError(t, err)
		require.Equal(t, []sourceEntry{
			{Prefix: netip.MustParsePrefix("192.0.2.9/32"), HostSet: "eu"},
			{Prefix: netip.MustParsePrefix("2001:db8::9/128"), HostSet: "us"},
		}, cfg.Sources)
	})

	t.Run("zone identifier and bare none key refused", func(t *testing.T) {
		_, err := parseConfig(geodnsMultiSetServiceJSON(`"fe80::1%eth0":{"host-set":"eu"}`))
		require.Error(t, err)
		require.ErrorContains(t, err, "zone")

		_, err = parseConfig(geodnsMultiSetServiceJSON(`"none":{"host-set":"eu"}`))
		require.Error(t, err)
		require.ErrorContains(t, err, "cannot use none as a key")

		_, err = parseConfig(geodnsMultiSetServiceJSON(`"none":{"host-set":"eu"},"192.0.2.0/24":{"host-set":"us"}`))
		require.Error(t, err)
		require.ErrorContains(t, err, "cannot use none as a key")
	})
}

// VALIDATES: spec-address-group-consumers-3-services-protocols AC-14 and AC-19
// -- an empty @standby key beside a real key succeeds while an all-empty key
// set is refused; @nobody (cidr [ none ]) and EmptyComplements (@empty-v4,
// @empty-v6) contribute zero source entries while still validating their
// host-set presence and YANG leafref target.
// PREVENTS: rejecting standby placeholders beside real keys, accepting an
// all-empty key set, or skipping host-set validation on dormant source entries.
func TestStandbyAndEmptyComplementGeoDNSSource(t *testing.T) {
	t.Run("empty standby beside real key succeeds", func(t *testing.T) {
		svc := geodnsMultiSetServiceJSON(`"@standby":{"host-set":"eu"},"192.0.2.0/24":{"host-set":"us"}`)
		pol := `{"policy":{"address-group":{"standby":{}}}}`
		cfg, present, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
		require.NoError(t, err)
		require.True(t, present)
		require.Equal(t, []sourceEntry{
			{Prefix: netip.MustParsePrefix("192.0.2.0/24"), HostSet: "us"},
		}, cfg.Sources)
	})

	t.Run("all-empty key set refused", func(t *testing.T) {
		svc := geodnsMultiSetServiceJSON(`"@standby":{"host-set":"eu"}`)
		pol := `{"policy":{"address-group":{"standby":{}}}}`
		_, _, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
		require.Error(t, err)
		require.ErrorContains(t, err, "only empty address groups")
		require.ErrorContains(t, err, "@standby")
	})

	t.Run("nobody and empty complements contribute no source entries", func(t *testing.T) {
		pol := `{"policy":{"address-group":{` +
			`"nobody":{"cidr":["none"]},` +
			`"empty-v4":{"cidr":["0.0.0.0/0"],"invert":"yes"},` +
			`"empty-v6":{"cidr":["::/0"],"invert":"yes"}` +
			`}}}`
		for _, key := range []string{"@nobody", "@empty-v4", "@empty-v6"} {
			svc := geodnsMultiSetServiceJSON(`"` + key + `":{"host-set":"eu"}`)
			cfg, present, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
			require.NoError(t, err, "key %s", key)
			require.True(t, present)
			require.Empty(t, cfg.Sources, "dormant key %s must contribute no source entry", key)
		}
	})

	t.Run("missing host-set on dormant keys refused", func(t *testing.T) {
		pol := `{"policy":{"address-group":{` +
			`"standby":{},` +
			`"nobody":{"cidr":["none"]},` +
			`"empty-v4":{"cidr":["0.0.0.0/0"],"invert":"yes"},` +
			`"empty-v6":{"cidr":["::/0"],"invert":"yes"}` +
			`}}}`
		cases := []struct {
			name    string
			sources string
			wantKey string
		}{
			{"standby beside real", `"@standby":{},"192.0.2.0/24":{"host-set":"us"}`, "@standby"},
			{"nobody", `"@nobody":{}`, "@nobody"},
			{"empty-v4", `"@empty-v4":{}`, "@empty-v4"},
			{"empty-v6", `"@empty-v6":{}`, "@empty-v6"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := geodnsMultiSetServiceJSON(tc.sources)
				_, _, err := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
				require.Error(t, err)
				require.ErrorContains(t, err, tc.wantKey)
				require.ErrorContains(t, err, "has no host-set")
			})
		}
	})

	t.Run("undeclared host-set leafref on dormant keys refused", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			conf string
		}{
			{
				name: "nobody",
				conf: `policy {
	address-group nobody { cidr [ none ]; }
}
service {
	geodns {
		enabled true;
		zone geo.test.;
		host-set eu { host app.geo.test. { address 198.51.100.10; } }
		source @nobody { host-set nonexistent; }
	}
}`,
			},
			{
				name: "empty-v4",
				conf: `policy {
	address-group empty-v4 { cidr [ 0.0.0.0/0 ]; invert yes; }
}
service {
	geodns {
		enabled true;
		zone geo.test.;
		host-set eu { host app.geo.test. { address 198.51.100.10; } }
		source @empty-v4 { host-set nonexistent; }
	}
}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tree, err := config.ParseTreeWithYANG(tc.conf, nil)
				require.NoError(t, err)
				failures, walkErr := config.ValidateCustomSections(tree)
				require.NoError(t, walkErr)
				require.NotEmpty(t, failures, "dormant key with unknown host-set must fail leafref validation")
				require.Contains(t, failures[0].Message(), "nonexistent")
			})
		}
	})
}

// VALIDATES: spec-address-group-consumers-3-services-protocols AC-14, AC-15,
// and AC-19 -- unrelated policy edits publish no new resolverState snapshot,
// group-only edits atomically publish expanded sources and matcher in one
// generation, transaction rollback restores the previous generation, standby
// fill/empty updates live answers, and deleting the service root clears state.
// PREVENTS: stale DNS answers after group-only edits, broken rollback leaving
// candidate groups active, or unrelated policy edits churning SOA serials.
func TestGeoDNSGroupOnlyEditAndRollback(t *testing.T) {
	tx := newTestGeoDNSConfigTx(t)
	svc := geodnsMultiSetServiceJSON(`"@eu":{"host-set":"eu"},"@standby":{"host-set":"pin"}`)
	polInitial := `{"policy":{"address-group":{"eu":{"cidr":["192.0.2.0/24"]},"standby":{},"other":{"cidr":["198.51.100.0/24"]}}}}`

	require.NoError(t, tx.Configure(geodnsSectionsWithPolicy(svc, polInitial)))
	initialState := loadState()
	require.NotNil(t, initialState)
	require.Equal(t, geodnsTestHostEU, firstA(askGeoDNSFromIP(t, "192.0.2.9")))
	require.Empty(t, askGeoDNSFromIP(t, "2001:db8:e::1").Answer)

	// Unrelated policy edit produces identical effective geodnsConfig -> no new snapshot.
	polUnrelated := `{"policy":{"address-group":{"eu":{"cidr":["192.0.2.0/24"]},"standby":{},"other":{"cidr":["198.51.100.0/24","203.0.113.0/24"]}}}}`
	require.NoError(t, tx.Verify(geodnsSectionsWithPolicy(svc, polUnrelated)))
	require.NoError(t, tx.Apply())
	require.Same(t, initialState, loadState(), "unrelated policy edit must not publish a new resolver snapshot")

	// Group-only edit: add IPv6 member to @eu and fill @standby.
	polExpanded := `{"policy":{"address-group":{"eu":{"cidr":["192.0.2.0/24","2001:db8:e::/48"]},"standby":{"cidr":["203.0.113.0/24"]},"other":{"cidr":["198.51.100.0/24"]}}}}`
	require.NoError(t, tx.Verify(geodnsSectionsWithPolicy(svc, polExpanded)))
	require.Same(t, initialState, loadState(), "verify must not mutate live state")

	require.NoError(t, tx.Apply())
	expandedState := loadState()
	require.NotSame(t, initialState, expandedState)
	require.Len(t, expandedState.cfg.Sources, 3)
	require.Equal(t, geodnsTestHostEU, firstA(askGeoDNSFromIP(t, "192.0.2.9")))
	require.Equal(t, geodnsTestHostEU, firstA(askGeoDNSFromIP(t, "2001:db8:e::1")))
	require.Equal(t, geodnsTestHostPin, firstA(askGeoDNSFromIP(t, "203.0.113.7")))

	// Rollback after another participant fails restores the previous generation.
	require.NoError(t, tx.Rollback())
	rolledBack := loadState()
	require.Len(t, rolledBack.cfg.Sources, 1)
	require.Equal(t, geodnsTestHostEU, firstA(askGeoDNSFromIP(t, "192.0.2.9")))
	require.Empty(t, askGeoDNSFromIP(t, "2001:db8:e::1").Answer)
	require.Empty(t, askGeoDNSFromIP(t, "203.0.113.7").Answer)

	// Reload from nonempty @eu to EmptyComplement withdraws old match cleanly.
	polEmptyComp := `{"policy":{"address-group":{"eu":{"cidr":["0.0.0.0/0"],"invert":"yes"},"standby":{}}}}`
	require.NoError(t, tx.Verify(geodnsSectionsWithPolicy(svc, polEmptyComp)))
	require.NoError(t, tx.Apply())
	require.Empty(t, loadState().cfg.Sources)
	require.Empty(t, askGeoDNSFromIP(t, "192.0.2.9").Answer)

	// Deleting the service root clears state back to disabled defaults.
	require.NoError(t, tx.Verify([]sdk.ConfigSection{
		{Root: configRootService, Data: `{}`},
		{Root: policy.RootName, Data: polInitial},
	}))
	require.NoError(t, tx.Apply())
	cleared := loadState()
	require.False(t, cleared.cfg.Enabled)
	require.Empty(t, cleared.cfg.Sources)
	require.Equal(t, dns.RcodeRefused, askGeoDNSFromIP(t, "192.0.2.9").Rcode)
}

// VALIDATES: spec-address-group-consumers-3-services-protocols AC-15 -- the
// scoped original-tree validator defers shared member, reference, and
// definition errors to referenceFailures so startup exclusion preserves
// ExcludedBlock.LeftOut cause propagation, while refusing valid live sources
// and source collisions under service/geodns.
// PREVENTS: preempting Pass-0 definition exclusion, losing LeftOut provenance,
// or letting live-source groups and source collisions slip past startup.
func TestGeoDNSScopedValidatorDefersReferenceErrors(t *testing.T) {
	ensureGeoDNSTestLiveSource(t)

	t.Run("defers unknown, host bits, bare none, all-empty, and malformed group", func(t *testing.T) {
		cases := []struct {
			name string
			tree *config.Tree
		}{
			{
				name: "unknown group",
				tree: buildGeoDNSTree(map[string]string{"@missing": "eu"}, nil),
			},
			{
				name: "host bits",
				tree: buildGeoDNSTree(map[string]string{"192.0.2.9/24": "eu"}, nil),
			},
			{
				name: "bare none key",
				tree: buildGeoDNSTree(map[string]string{"none": "eu"}, nil),
			},
			{
				name: "all-empty group list",
				tree: buildGeoDNSTree(
					map[string]string{"@standby": "eu"},
					map[string]func(*config.Tree){"standby": nil},
				),
			},
			{
				name: "malformed cidr definition",
				tree: buildGeoDNSTree(
					map[string]string{"@broken": "eu"},
					map[string]func(*config.Tree){
						"broken": func(ag *config.Tree) { ag.AddMultiValueMember("cidr", "192.0.2.9/24") },
					},
				),
			},
			{
				name: "malformed invert empty definition",
				tree: buildGeoDNSTree(
					map[string]string{"@broken": "eu"},
					map[string]func(*config.Tree){
						"broken": func(ag *config.Tree) { ag.Set("invert", "yes") },
					},
				),
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				require.NoError(t, validateGeoDNSSources(tc.tree),
					"validateGeoDNSSources must defer %s to referenceFailures", tc.name)
			})
		}
	})

	t.Run("live-source group deferred by validator, refused by reference walk and parser", func(t *testing.T) {
		tree := buildGeoDNSTree(
			map[string]string{"@live": "eu"},
			map[string]func(*config.Tree){
				"live": func(ag *config.Tree) { ag.Set(geodnsTestLiveSourceNode, "active") },
			},
		)
		require.NoError(t, validateGeoDNSSources(tree),
			"validateGeoDNSSources must defer a live-source group to referenceFailures")
		failures, walkErr := config.ValidateCustomSections(tree)
		require.NoError(t, walkErr, "the refusal must come from the reference walk")
		messages := make([]string, 0, len(failures))
		for _, failure := range failures {
			messages = append(messages, failure.Message())
		}
		refusals := strings.Join(messages, "\n")
		require.Contains(t, refusals, "address group live uses member source "+geodnsTestLiveSourceNode)
		require.Contains(t, refusals, "@live")

		svc := geodnsMultiSetServiceJSON(`"@live":{"host-set":"eu"}`)
		pol := `{"policy":{"address-group":{"live":{"` + geodnsTestLiveSourceNode + `":"active"}}}}`
		_, _, parseErr := parseGeoDNSSections(geodnsSectionsWithPolicy(svc, pol))
		require.Error(t, parseErr)
		require.ErrorContains(t, parseErr, "@live")
		require.ErrorContains(t, parseErr, geodnsTestLiveSourceNode)
	})

	t.Run("startup excludes broken definition first and propagates LeftOut to service/geodns", func(t *testing.T) {
		conf := `policy {
	address-group broken { cidr [ 192.0.2.9/24 ]; }
}
service {
	geodns {
		enabled true;
		zone geo.test.;
		host-set eu { host app.geo.test. { address 198.51.100.10; } }
		source @broken { host-set eu; }
	}
}`
		// Strict load refuses the broken group.
		_, strictErr := config.ReadConfig(conf, "", nil)
		require.Error(t, strictErr)
		require.ErrorContains(t, strictErr, "192.0.2.0/24")

		// Startup load excludes policy/address-group[broken] then service/geodns with LeftOut.
		startRes, startErr := config.ReadConfigForStart(conf, "", nil)
		require.NoError(t, startErr)
		var defBlock, svcBlock *config.ExcludedBlock
		for i := range startRes.ExcludedBlocks {
			b := &startRes.ExcludedBlocks[i]
			switch b.Path {
			case "policy/address-group[broken]":
				defBlock = b
			case geodnsBlock:
				svcBlock = b
			}
		}
		require.NotNil(t, defBlock, "expected policy/address-group[broken] excluded, got %+v", startRes.ExcludedBlocks)
		require.NotNil(t, svcBlock, "expected service/geodns excluded, got %+v", startRes.ExcludedBlocks)
		require.NotNil(t, svcBlock.LeftOut, "service/geodns must retain LeftOut provenance")
		require.Equal(t, defBlock.Path, svcBlock.LeftOut.Path)
		require.Nil(t, startRes.Tree.GetContainerPath(geodnsBlock))
	})

	t.Run("startup excludes only service/geodns on source collision and unknown group", func(t *testing.T) {
		cases := []struct {
			name string
			conf string
			want string
		}{
			{
				name: "source collision",
				conf: `policy {
	address-group east { cidr [ 192.0.2.0/24 ]; }
	address-group west { cidr [ 192.0.2.0/24 ]; }
}
service {
	geodns {
		enabled true;
		zone geo.test.;
		host-set eu { host app.geo.test. { address 198.51.100.10; } }
		host-set us { host app.geo.test. { address 198.51.100.20; } }
		source @east { host-set eu; }
		source @west { host-set us; }
	}
}`,
				want: "delete service geodns source @west",
			},
			{
				name: "unknown group",
				conf: `service {
	geodns {
		enabled true;
		zone geo.test.;
		host-set eu { host app.geo.test. { address 198.51.100.10; } }
		source @missing { host-set eu; }
	}
}`,
				want: "@missing",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, strictErr := config.ReadConfig(tc.conf, "", nil)
				require.Error(t, strictErr)
				require.ErrorContains(t, strictErr, tc.want)

				startRes, startErr := config.ReadConfigForStart(tc.conf, "", nil)
				require.NoError(t, startErr)
				require.Len(t, startRes.ExcludedBlocks, 1)
				require.Equal(t, geodnsBlock, startRes.ExcludedBlocks[0].Path)
				require.ErrorContains(t, startRes.ExcludedBlocks[0].Cause, tc.want)
				require.Nil(t, startRes.Tree.GetContainerPath(geodnsBlock))
			})
		}
	})
}

// VALIDATES: spec-address-group-consumers-3-services-protocols AC-15 --
// parseGeoDNSSections handles both section orders identically, fails closed on
// missing policy delivery when @group is referenced, refuses deleted policy
// groups, ignores policy-only deliveries without activating GeoDNS, clears
// state on deleted service root, and matches verifyGeoDNSConfig.
// PREVENTS: order-dependent section parsing, silent fail-open when policy is
// not delivered, or policy-only files activating GeoDNS.
func TestGeoDNSSectionOrderAndMissingPolicy(t *testing.T) {
	svc := geodnsMultiSetServiceJSON(`"@eu":{"host-set":"eu"}`)
	pol := `{"policy":{"address-group":{"eu":{"cidr":["192.0.2.0/24","2001:db8:e::/48"]}}}}`

	t.Run("both section orders produce identical expanded config", func(t *testing.T) {
		forward := []sdk.ConfigSection{
			{Root: configRootService, Data: svc},
			{Root: policy.RootName, Data: pol},
		}
		reversed := []sdk.ConfigSection{
			{Root: policy.RootName, Data: pol},
			{Root: configRootService, Data: svc},
		}
		cfgA, presentA, errA := parseGeoDNSSections(forward)
		require.NoError(t, errA)
		require.True(t, presentA)

		cfgB, presentB, errB := parseGeoDNSSections(reversed)
		require.NoError(t, errB)
		require.True(t, presentB)
		require.Equal(t, cfgA.Sources, cfgB.Sources)
		require.Len(t, cfgA.Sources, 2)
	})

	t.Run("missing policy section fails closed on @group and succeeds on literals", func(t *testing.T) {
		_, _, err := parseGeoDNSSections([]sdk.ConfigSection{
			{Root: configRootService, Data: svc},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "policy section was not delivered")

		literalSvc := geodnsMultiSetServiceJSON(`"192.0.2.0/24":{"host-set":"eu"}`)
		cfg, present, err := parseGeoDNSSections([]sdk.ConfigSection{
			{Root: configRootService, Data: literalSvc},
		})
		require.NoError(t, err)
		require.True(t, present)
		require.Len(t, cfg.Sources, 1)
	})

	t.Run("empty delivered policy section refuses unknown group", func(t *testing.T) {
		_, _, err := parseGeoDNSSections([]sdk.ConfigSection{
			{Root: configRootService, Data: svc},
			{Root: policy.RootName, Data: `{}`},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "@eu")
		require.ErrorContains(t, err, "no address group eu is defined")
	})

	t.Run("policy-only delivery does not activate geodns", func(t *testing.T) {
		_, present, err := parseGeoDNSSections([]sdk.ConfigSection{
			{Root: policy.RootName, Data: pol},
		})
		require.NoError(t, err)
		require.False(t, present)
	})

	t.Run("deleted service root clears config", func(t *testing.T) {
		cfg, present, err := parseGeoDNSSections([]sdk.ConfigSection{
			{Root: configRootService, Data: `{}`},
			{Root: policy.RootName, Data: pol},
		})
		require.NoError(t, err)
		require.True(t, present)
		require.False(t, cfg.Enabled)
		require.Empty(t, cfg.Sources)
	})

	t.Run("static verifier matches reload verify for group and collision", func(t *testing.T) {
		reg := registry.Lookup(pluginName)
		require.NotNil(t, reg)
		require.NotNil(t, reg.InProcessConfigVerifier)
		require.NoError(t, reg.InProcessConfigVerifier(geodnsSectionsWithPolicy(svc, pol)))

		conflictSvc := geodnsMultiSetServiceJSON(`"@east":{"host-set":"eu"},"@west":{"host-set":"us"}`)
		conflictPol := `{"policy":{"address-group":{"east":{"cidr":["192.0.2.0/24"]},"west":{"cidr":["192.0.2.0/24"]}}}}`
		require.ErrorContains(t, reg.InProcessConfigVerifier(geodnsSectionsWithPolicy(conflictSvc, conflictPol)),
			"delete service geodns source @west")
	})
}
