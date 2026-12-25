// Design: docs/architecture/isis/isis-4-component-config.md -- multi-instance IS-IS config parsing, validation, and connected prefix scoping.
// Related: config.go -- instanceConfigPath, instanceISISBlocks, validateConfigWithPrefix.
// Related: config_tx.go -- parseRuntimeConfig, parseInstanceISISSections.
// Related: redist_wiring.go -- refreshConnectedPrefixes, interfaceIPv4Prefixes.

package isis

import (
	"errors"
	"maps"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/opererr"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestISISInstanceConnectedPrefixesScoped proves A-2: connected IPv4 (TLV 135)
// and IPv6 (TLV 236) prefixes, plus TLV 132 IPv4 interface addresses, come
// strictly from each VRF's own member circuits with zero cross-VRF leakage.
//
// VALIDATES: spec-vrf-4g A-2 and RFC 1195 Section 5.2 / RFC 5308 -- a default
// instance engine configured on `isis-conn-a` and a named-instance `red` engine
// configured on `isis-conn-b` originate only their own member circuits' global
// IPv4/IPv6 prefixes in TLV 135/236 (excluding link-local IPv6) and their own
// interface IPv4 address in TLV 132.
// PREVENTS: connected prefixes or interface addresses of one network instance
// leaking into another instance's originated LSPs.
func TestISISInstanceConnectedPrefixesScoped(t *testing.T) {
	require.NoError(t, registerConnectedPrefixBackend())
	previous := iface.ActiveBackendName()
	require.NoError(t, iface.LoadBackend("isis-connected-prefix-test"))
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Error(err)
		}
		if previous != "" {
			if err := iface.LoadBackend(previous); err != nil {
				t.Error(err)
			}
		}
	})

	sections := []sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l1-l2","interfaces":{"interface":{` +
				`"isis-conn-a":{"circuit-type":"point-to-point","hello-interval":"3600","level":"l1-l2","metric":"10","address-family":{"ipv4-unicast":{},"ipv6-unicast":{}}}}}}}`,
		},
		{
			Root:            instanceRoot,
			NetworkInstance: "red",
			Table:           1001,
			Interfaces:      []string{"isis-conn-b"},
			Data: `{"network":{"instance":{"red":{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l1-l2","interfaces":{"interface":{` +
				`"isis-conn-b":{"circuit-type":"point-to-point","hello-interval":"3600","level":"l1-l2","metric":"25","address-family":{"ipv4-unicast":{},"ipv6-unicast":{}}}}}}}}}}`,
		},
	}

	parsed, present, err := parseRuntimeConfig(sections)
	require.NoError(t, err)
	require.True(t, present)
	require.True(t, parsed.hasDefault)
	redCfg, ok := parsed.instances["red"]
	require.True(t, ok, "red named-instance config must be parsed")

	defaultEng := newEngine(transport.New(&fakeBackend{}))
	t.Cleanup(defaultEng.shutdown)
	defaultEng.setConfig(Config{})
	require.NoError(t, defaultEng.reconcile(parsed.cfg).err)

	redEng := newEngine(transport.New(&fakeBackend{}))
	t.Cleanup(redEng.shutdown)
	redEng.setConfig(Config{})
	require.NoError(t, redEng.reconcile(redCfg.cfg).err)

	wantDefault := map[netip.Prefix]uint32{
		netip.MustParsePrefix("192.0.2.0/24"):    10,
		netip.MustParsePrefix("2001:db8:1::/64"): 10,
	}
	wantRed := map[netip.Prefix]uint32{
		netip.MustParsePrefix("198.51.100.0/24"): 25,
		netip.MustParsePrefix("2001:db8:2::/64"): 25,
	}
	for _, level := range []lsdb.Level{lsdb.Level1, lsdb.Level2} {
		gotDefault := connectedLSPPrefixes(t, defaultEng, level)
		assert.Truef(t, maps.Equal(gotDefault, wantDefault),
			"default %s prefixes = %v, want %v", level, gotDefault, wantDefault)

		gotRed := connectedLSPPrefixes(t, redEng, level)
		assert.Truef(t, maps.Equal(gotRed, wantRed),
			"red %s prefixes = %v, want %v", level, gotRed, wantRed)

		assert.Equal(t, []netip.Addr{netip.MustParseAddr("192.0.2.9")},
			lspIPv4InterfaceAddrs(t, defaultEng, level), "default %s TLV 132", level)
		assert.Equal(t, []netip.Addr{netip.MustParseAddr("198.51.100.9")},
			lspIPv4InterfaceAddrs(t, redEng, level), "red %s TLV 132", level)
	}
}

func lspIPv4InterfaceAddrs(t *testing.T, eng *engine, level lsdb.Level) []netip.Addr {
	t.Helper()
	var addrs []netip.Addr
	for _, raw := range eng.lsdb.RawSnapshot(level) {
		pdu, err := packet.DecodePDU(raw)
		require.NoError(t, err)
		for _, tlv := range pdu.LSP.TLVs {
			if tlv.Type != packet.TLVIPInterfaceAddress {
				continue
			}
			decoded, err := packet.DecodeIPv4InterfaceAddrTLV(tlv.Value)
			require.NoError(t, err)
			addrs = append(addrs, decoded.Addresses...)
		}
		packet.ReleaseTLVs(pdu.LSP.TLVs)
	}
	return addrs
}

// TestISISInstanceConfigValidationAndErrorPaths verifies multi-instance config
// parsing, export chain compilation, removal/presence handling, and full
// `network instance <name> isis ...` refusal and fix paths across every
// validation check.
//
// VALIDATES: spec-vrf-4g Phase 2 config parsing and validation -- named
// instances parse independently alongside default, compile per-VRF export
// chains against top-level `policy`, refuse invalid drain-on-shutdown,
// incompatible interface levels, narrow metrics > 63, system-id mismatches,
// key-chain defects, send-window gaps, and mismatched or duplicate sections
// with full `network instance <name> isis ...` paths.
// PREVENTS: named-instance validation errors pointing operators at top-level
// `isis` paths or silently skipping checks on named instances.
func TestISISInstanceConfigValidationAndErrorPaths(t *testing.T) {
	t.Run("default and two named instances parse with independent export chains", func(t *testing.T) {
		sections := []sdk.ConfigSection{
			{
				Root: configRoot,
				Data: `{"isis":{"net":"49.0001.0000.0000.0001.00","filter":{"export":{"filters":["T7"],"final":"deny"}}}}`,
			},
			{
				Root:            instanceRoot,
				NetworkInstance: "red",
				Table:           1001,
				Interfaces:      []string{"eth1"},
				Data:            `{"network":{"instance":{"red":{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l1","filter":{"export":{"filters":["T8"],"final":"deny"}}}}}}}`,
			},
			{
				Root:            instanceRoot,
				NetworkInstance: "blue",
				Table:           1002,
				Interfaces:      []string{"eth2"},
				Data:            `{"network":{"instance":{"blue":{"isis":{"net":"49.0002.0000.0000.0002.00","level":"l2"}}}}}`,
			},
			{
				Root: policy.RootName,
				Data: `{"policy":{"statement":{` +
					`"T7":{"default":"deny","rule":{"r":{"when":{"tag":["7"]},"action":"accept"}}},` +
					`"T8":{"default":"deny","rule":{"r":{"when":{"tag":["8"]},"action":"accept"}}}}}}`,
			},
		}

		parsed, present, err := parseRuntimeConfig(sections)
		require.NoError(t, err)
		require.True(t, present)
		assert.True(t, parsed.hasDefault)
		require.Len(t, parsed.instances, 2)

		pfx := netip.MustParsePrefix("198.51.100.0/24")
		require.NotNil(t, parsed.export.chain)
		assert.Equal(t, ribpolicy.ActionAccept, parsed.export.chain.Evaluate(ribpolicy.Route{Prefix: pfx, Tag: 7, HasTag: true}).Action)
		assert.Equal(t, ribpolicy.ActionReject, parsed.export.chain.Evaluate(ribpolicy.Route{Prefix: pfx, Tag: 8, HasTag: true}).Action)

		red := parsed.instances["red"]
		assert.Equal(t, uint32(1001), red.table)
		assert.Equal(t, []string{"eth1"}, red.interfaces)
		assert.Equal(t, LevelL1, red.cfg.Level)
		require.NotNil(t, red.export.chain)
		assert.Equal(t, ribpolicy.ActionReject, red.export.chain.Evaluate(ribpolicy.Route{Prefix: pfx, Tag: 7, HasTag: true}).Action)
		assert.Equal(t, ribpolicy.ActionAccept, red.export.chain.Evaluate(ribpolicy.Route{Prefix: pfx, Tag: 8, HasTag: true}).Action)

		blue := parsed.instances["blue"]
		assert.Equal(t, uint32(1002), blue.table)
		assert.Equal(t, LevelL2, blue.cfg.Level)
		assert.Nil(t, blue.export.chain)
	})

	t.Run("removed instance section and bare presence flag", func(t *testing.T) {
		removed, present, err := parseRuntimeConfig([]sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "red",
			Data:            "{}",
		}})
		require.NoError(t, err)
		assert.True(t, present)
		assert.Empty(t, removed.instances)

		// Bare presence flag (`isis;`) validates table bounds and stages idle config.
		idle, present, err := parseRuntimeConfig([]sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "red",
			Table:           1001,
			Data:            `{"network":{"instance":{"red":{"isis":"true"}}}}`,
		}})
		require.NoError(t, err)
		assert.True(t, present)
		require.Contains(t, idle.instances, "red")
		assert.False(t, idle.instances["red"].cfg.Present())

		err = verifyISISConfig([]sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "red",
			Table:           999,
			Data:            `{"network":{"instance":{"red":{"isis":"true"}}}}`,
		}})
		require.Error(t, err, "bare presence flag with out-of-range table must still be refused")
	})

	t.Run("mismatched and duplicate instance sections refused", func(t *testing.T) {
		err := verifyISISConfig([]sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "red",
			Table:           1001,
			Data:            `{"network":{"instance":{"blue":{"isis":{"net":"49.0001.0000.0000.0001.00"}}}}}`,
		}})
		require.ErrorContains(t, err, "red")

		err = verifyISISConfig([]sdk.ConfigSection{
			{
				Root:            instanceRoot,
				NetworkInstance: "red",
				Table:           1001,
				Data:            testRedISISData,
			},
			{
				Root:            instanceRoot,
				NetworkInstance: "red",
				Table:           1001,
				Data:            testRedISISData,
			},
		})
		require.ErrorContains(t, err, "duplicate")
	})

	t.Run("validation refusals carry full network instance red isis paths", func(t *testing.T) {
		overBudget := strconv.Itoa(rpc.DrainCeilingSeconds + 1)
		budget := strconv.Itoa(rpc.DrainCeilingSeconds)

		cases := []struct {
			name      string
			isisJSON  string
			wantParts []string
			wantIs    error
		}{
			{
				name:     "system-id mismatch",
				isisJSON: `{"net":"49.0001.0000.0000.0001.00","system-id":"0000.0000.0002"}`,
				wantParts: []string{
					"network instance red isis system-id",
					"delete network instance red isis system-id",
				},
				wantIs: ErrSystemIDMismatch,
			},
			{
				name:     "incompatible interface level",
				isisJSON: `{"net":"49.0001.0000.0000.0001.00","level":"l1","interfaces":{"interface":{"eth1":{"level":"l2"}}}}`,
				wantParts: []string{
					"network instance red isis interfaces interface eth1 level l2",
					"set network instance red isis interfaces interface eth1 level l1-l2",
				},
			},
			{
				name:     "drain-on-shutdown over budget",
				isisJSON: `{"net":"49.0001.0000.0000.0001.00","drain-on-shutdown":"` + overBudget + `"}`,
				wantParts: []string{
					"network instance red isis drain-on-shutdown " + overBudget,
					"set network instance red isis drain-on-shutdown " + budget,
				},
			},
			{
				name:     "narrow metric over 63",
				isisJSON: `{"net":"49.0001.0000.0000.0001.00","metric-style":"narrow","interfaces":{"interface":{"eth1":{"metric":"100"}}}}`,
				wantParts: []string{
					"network instance red isis interfaces interface eth1 metric 100",
					"set network instance red isis interfaces interface eth1 metric 63",
				},
			},
			{
				name:     "empty key chain in use",
				isisJSON: `{"net":"49.0001.0000.0000.0001.00","key-chains":{"area":{}},"level-1":{"key-chain":"area"}}`,
				wantParts: []string{
					"network instance red isis key-chains area has no key",
				},
			},
			{
				name:     "export chain missing final",
				isisJSON: `{"net":"49.0001.0000.0000.0001.00","filter":{"export":{"filters":["missing"]}}}`,
				wantParts: []string{
					"network instance red isis",
					"final accept",
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				sections := []sdk.ConfigSection{{
					Root:            instanceRoot,
					NetworkInstance: "red",
					Table:           1001,
					Data:            `{"network":{"instance":{"red":{"isis":` + tc.isisJSON + `}}}}`,
				}}
				err := verifyISISConfig(sections)
				require.Error(t, err)
				if tc.wantIs != nil {
					assert.ErrorIs(t, err, tc.wantIs)
				}
				for _, part := range tc.wantParts {
					assert.Contains(t, err.Error(), part)
				}
			})
		}
	})

	t.Run("send-window gap in named instance refused with full path", func(t *testing.T) {
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		sections := []sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "red",
			Table:           1001,
			Data: `{"network":{"instance":{"red":{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l1",` +
				`"key-chains":{"area":{"key":{` +
				`"1":{"algorithm":"hmac-sha-256","secret":"first","send-lifetime":{"end":"2026-06-01T00:00:00Z"}},` +
				`"2":{"algorithm":"hmac-sha-256","secret":"second","send-lifetime":{"start":"2026-06-02T00:00:00Z"}}}}},` +
				`"level-1":{"key-chain":"area"}}}}}}`,
		}}
		_, _, err := parseRuntimeConfigAt(sections, now)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "want operator refusal for send gap, got %v", err)
		assert.Contains(t, refusal.Problem(), "network instance red isis key-chains area key 2 send-lifetime start")
		assert.Contains(t, refusal.Fix(), "set network instance red isis key-chains area key 2 send-lifetime start")
	})
}
