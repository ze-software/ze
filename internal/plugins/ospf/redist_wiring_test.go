// VALIDATES: spec-ospf-10 engine ExternalInjector -- InjectExternal originates a
// Type 5 with the per-source metric/metric-type/tag from cfg.Redistribute (default
// metric 20 / type-2 when the source is unconfigured); WithdrawExternal MaxAge-purges.
// PREVENTS: regressions where redistribution ignores the configured external metric/
// type/tag, or a withdraw leaves a stale Type 5.
package ospf

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

// recordingInjector records the prefixes injected/withdrawn, standing in for the OSPFv2
// engine so a test can assert IPv4 redistribution did NOT reach it.
type recordingInjector struct {
	injected []netip.Prefix
}

func (r *recordingInjector) InjectExternal(p netip.Prefix, _ string, _ ospfredistribute.External) error {
	r.injected = append(r.injected, p)
	return nil
}
func (r *recordingInjector) WithdrawExternal(netip.Prefix) (bool, error) { return false, nil }

// selfV6ExternalCount counts self-originated OSPFv3 AS-External-LSAs (type 0x4005).
func selfV6ExternalCount(eng *engine, router types.RouterID) int {
	count := 0
	for _, h := range eng.lsdb.Summary(types.BackboneArea) {
		if h.Type == types.LSType(ospfv3types.LSTypeASExternal) && h.AdvertisingRouter == router && !h.Age.IsMaxAge() {
			count++
		}
	}
	return count
}

// TestRedistTargetsAFEngine pins AC-13/A-10: with an IPv4-unicast-over-OSPFv3 instance
// present, IPv4 redistribution originates an OSPFv3 AS-External-LSA on THAT instance and does
// not reach the OSPFv2 injector.
func TestRedistTargetsAFEngine(t *testing.T) {
	// A running IPv4-over-OSPFv3 engine (v6 codec, af ipv4-unicast).
	eng4, if4 := v4uEngine(t)
	defer eng4.shutdown()
	_ = if4

	v2 := &recordingInjector{}
	consumer := ospfredistribute.NewConsumer(v2)
	consumer.SetV4OverV3Injector(eng4)

	consumer.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: "10.5.0.0/24", Source: "connected"})

	if len(v2.injected) != 0 {
		t.Fatalf("IPv4 redistribution reached the OSPFv2 injector: %v (want it diverted to the v4-over-v3 engine)", v2.injected)
	}
	if n := selfV6ExternalCount(eng4, eng4.cfg.RouterID); n != 1 {
		t.Fatalf("v4-over-v3 engine originated %d OSPFv3 AS-External-LSA(s); want 1 for the redistributed IPv4 prefix", n)
	}
}

// TestRedistFallsBackToOSPFv2WhenNoV4AF is the ext-15 review-fix-1 regression guard: with an
// OSPFv2-only config (no address-family block, so no IPv4-unicast-over-OSPFv3 engine), the
// IPv4-over-v3 injector is wired but INACTIVE, so IPv4 redistribution must fall back to the
// base OSPFv2 engine and still originate a Type 5 AS-External-LSA -- never a silent no-op.
func TestRedistFallsBackToOSPFv2WhenNoV4AF(t *testing.T) {
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1","redistribute":{"connected":{"source":"connected"}}}}`)

	// An empty v6 engine set: the ipv4-unicast AF is NOT configured, so v6InjectorAF{af:
	// afIPv4Unicast}.Active() is false and injectorFor must skip it for the base injector.
	v6set := newV6EngineSet()
	inj := v6InjectorAF{set: v6set, af: afIPv4Unicast}
	if inj.Active() {
		t.Fatal("v6InjectorAF reports active with no IPv4-unicast AF engine configured")
	}

	consumer := ospfredistribute.NewConsumer(eng)
	consumer.SetV4OverV3Injector(inj)

	consumer.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: "10.5.0.0/24", Source: "connected"})

	if got := eng.lsdb.SelfExternalCount(rid); got != 1 {
		t.Fatalf("base OSPFv2 engine originated %d Type 5 AS-External-LSA(s); want 1 (IPv4 redistribution must fall back to OSPFv2 when no IPv4-over-v3 AF exists)", got)
	}
	if _, ok := externalBody(t, eng, rid, "10.5.0.0/24"); !ok {
		t.Fatal("no OSPFv2 Type 5 originated for the redistributed IPv4 prefix (silent no-op regression)")
	}
}

// newRedistEngine builds an OSPFv2 engine over a fake transport and applies
// cfgJSON. The engine is shut down when t ends: its SPF Computer installs into
// the process-wide Loc-RIB, its LSDB change hook arms SPF timers, and a
// `default-information originate` config subscribes it to that Loc-RIB's
// changes, so an engine left running fires timers into the tests that follow
// and answers their Loc-RIB changes.
// engine.shutdown is safe to run twice, so a test that also defers it stays
// correct.
func newRedistEngine(t *testing.T, cfgJSON string) (*engine, types.RouterID) {
	t.Helper()
	cfg, err := parseOSPFConfig(ospfSec(cfgJSON), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	eng := newEngine(transport.New(&fakeBackend{}))
	t.Cleanup(eng.shutdown)
	eng.setConfig(cfg)
	return eng, cfg.RouterID
}

func externalBody(t *testing.T, eng *engine, rid types.RouterID, prefix string) (packet.ExternalLSA, bool) {
	t.Helper()
	pfx := netip.MustParsePrefix(prefix)
	key := types.LSAKey{Type: types.LSTypeASExternal, LinkStateID: types.LinkStateID(pfx.Addr().As4()), AdvertisingRouter: rid}
	lsa, ok := eng.lsdb.LookupLSA(types.BackboneArea, key)
	if !ok {
		return packet.ExternalLSA{}, false
	}
	body, err := lsa.DecodeExternal()
	require.NoError(t, err)
	return body, true
}

func selfNSSACount(eng *engine, area types.AreaID, router types.RouterID) int {
	count := 0
	for _, h := range eng.lsdb.Summary(area) {
		if h.Type == types.LSTypeNSSA && h.AdvertisingRouter == router && !h.Age.IsMaxAge() {
			count++
		}
	}
	return count
}

func TestExternalScopeSelectsDeterministicNonZeroNSSAFA(t *testing.T) {
	eng, _ := newRedistEngine(t, `{"ospf":{"router-id":"10.0.3.1","areas":{"area":{"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa"}}}}}`)
	nssa := types.AreaID{0, 0, 0, 5}
	eng.forwardingAddress = func(name string) (netip.Addr, bool) {
		switch name {
		case "eth0":
			return netip.MustParseAddr("192.0.2.1"), true
		case "eth1":
			return netip.MustParseAddr("192.0.2.2"), true
		default:
			return netip.Addr{}, false
		}
	}
	running := []interfaceConfig{
		{Name: "eth2", AreaID: nssa},
		{Name: "eth0", AreaID: nssa},
		{Name: "eth1", AreaID: nssa},
	}
	first, _ := eng.externalScopeFor(eng.cfg, running, nil)
	second, _ := eng.externalScopeFor(eng.cfg, []interfaceConfig{
		{Name: "eth1", AreaID: nssa},
		{Name: "eth0", AreaID: nssa},
		{Name: "eth2", AreaID: nssa},
	}, nil)
	live, _ := eng.externalScopeFor(eng.cfg, running, map[string]bool{"eth1": true})

	require.Len(t, first, 1)
	require.Len(t, second, 1)
	require.Len(t, live, 1)
	assert.Equal(t, ip4Of("192.0.2.1"), first[0].fa)
	assert.Equal(t, first[0].fa, second[0].fa, "map iteration order does not change the selected FA")
	assert.Equal(t, ip4Of("192.0.2.2"), live[0].fa, "down interface FA is not selected")
}

// defaultExternal is the External the consumer hands the engine for a route no
// export filter sets anything on: metric 20, type 2, and the route's own tag.
func defaultExternal(tag uint32) ospfredistribute.External {
	return ospfredistribute.External{Metric: ospfredistribute.DefaultExternalMetric, Type2: true, Tag: tag}
}

func TestEngineInjectExternalConfiguredParams(t *testing.T) {
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1","redistribute":{"connected":{"source":"connected"}}}}`)

	require.NoError(t, eng.InjectExternal(netip.MustParsePrefix("10.5.0.0/24"), "connected", ospfredistribute.External{Metric: 33, Type2: false, Tag: 7}))
	body, ok := externalBody(t, eng, rid, "10.5.0.0/24")
	require.True(t, ok, "Type 5 originated for the injected prefix")
	assert.Equal(t, uint32(33), body.Metric, "metric the export chain set")
	assert.False(t, body.ExternalType2, "metric-type type-1 the export chain set -> E1 (ExternalType2 false)")
	assert.Equal(t, uint32(7), body.ExternalRouteTag, "route tag the export chain set")
	assert.Equal(t, [4]byte{255, 255, 255, 0}, body.NetworkMask)
}

func TestEngineInjectExternalDefaultParams(t *testing.T) {
	// No export filter sets anything on the route, so the consumer hands the
	// engine the default (metric 20, type-2).
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1","redistribute":{"connected":{"source":"connected"}}}}`)

	require.NoError(t, eng.InjectExternal(netip.MustParsePrefix("192.0.2.0/24"), "static", defaultExternal(0)))
	body, ok := externalBody(t, eng, rid, "192.0.2.0/24")
	require.True(t, ok)
	assert.Equal(t, ospfredistribute.DefaultExternalMetric, body.Metric, "default external metric")
	assert.True(t, body.ExternalType2, "default metric-type type-2 -> E2")
}

func TestEngineInjectExternalMetricBoundary(t *testing.T) {
	// The AS-External-LSA metric is a 24-bit field; the last valid value
	// (0xFFFFFF = 16777215) is preserved, not truncated (AC-15 boundary).
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1","redistribute":{"static":{"source":"static"}}}}`)
	require.NoError(t, eng.InjectExternal(netip.MustParsePrefix("10.8.0.0/16"), "static", ospfredistribute.External{Metric: 0xFFFFFF, Type2: true}))
	body, ok := externalBody(t, eng, rid, "10.8.0.0/16")
	require.True(t, ok)
	assert.Equal(t, uint32(0xFFFFFF), body.Metric, "24-bit max metric preserved")
}

func TestEngineInjectExternalNSSAOnly(t *testing.T) {
	// A router attached ONLY to an NSSA (no normal/backbone interface) is a pure NSSA-
	// internal ASBR: it originates a Type 7 into the NSSA and NO Type 5 (it cannot inject
	// Type 5 directly; the translator does that).
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.3.1","areas":{"area":{"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa"}}},"interfaces":{"interface":{"eth0":{"area":"0.0.0.5"}}},"redistribute":{"connected":{"source":"connected"}}}}`)
	nssa := types.AreaID{0, 0, 0, 5}
	eng.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: nssa}

	require.NoError(t, eng.InjectExternal(netip.MustParsePrefix("10.9.0.0/24"), "connected", defaultExternal(0)))
	assert.Equal(t, 1, selfNSSACount(eng, nssa, rid), "Type 7 originated into the attached NSSA")
	assert.Equal(t, 0, eng.lsdb.SelfExternalCount(rid), "an NSSA-only ASBR originates no Type 5")

	removed, err := eng.WithdrawExternal(netip.MustParsePrefix("10.9.0.0/24"))
	require.NoError(t, err)
	assert.True(t, removed)
	assert.Equal(t, 0, selfNSSACount(eng, nssa, rid), "Type 7 withdrawn")
}

func TestEngineInjectExternalNSSAandBackbone(t *testing.T) {
	// A router attached to BOTH the backbone and an NSSA originates the Type 5 AS-wide
	// (it can inject directly) and a Type 7 into the NSSA.
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.4.1","areas":{"area":{"0.0.0.0":{"area-id":"0.0.0.0","area-type":"normal"},"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa"}}},"interfaces":{"interface":{"eth0":{"area":"0.0.0.0"},"eth1":{"area":"0.0.0.5"}}},"redistribute":{"connected":{"source":"connected"}}}}`)
	nssa := types.AreaID{0, 0, 0, 5}
	eng.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: types.BackboneArea}
	eng.running["eth1"] = interfaceConfig{Name: "eth1", AreaID: nssa}

	require.NoError(t, eng.InjectExternal(netip.MustParsePrefix("10.9.0.0/24"), "connected", defaultExternal(0)))
	assert.Equal(t, 1, eng.lsdb.SelfExternalCount(rid), "Type 5 AS-wide (backbone attachment)")
	assert.Equal(t, 1, selfNSSACount(eng, nssa, rid), "Type 7 into the NSSA")
}

// TestEngineNSSAInternalDefaultOriginate verifies the operator-controlled
// P-set Type-7 default for an internal NSSA router with a usable address.
func TestEngineNSSAInternalDefaultOriginate(t *testing.T) {
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.5.1","areas":{"area":{"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa","default-cost":"7","nssa":{"default-originate":true}}}},"interfaces":{"interface":{"eth0":{"area":"0.0.0.5"}}}}}`)
	nssa := types.AreaID{0, 0, 0, 5}
	eng.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: nssa}
	eng.forwardingAddress = func(string) (netip.Addr, bool) { return netip.MustParseAddr("192.0.2.1"), true }

	eng.applyNSSADefaults()
	key := types.LSAKey{Type: types.LSTypeNSSA, AdvertisingRouter: rid}
	lsa, ok := eng.lsdb.LookupLSA(nssa, key)
	require.True(t, ok, "internal NSSA router originates a configured Type-7 default")
	body, err := lsa.DecodeExternal()
	require.NoError(t, err)
	assert.Equal(t, uint32(7), body.Metric, "default uses the area default-cost")
	assert.Equal(t, ip4Of("192.0.2.1"), body.ForwardingAddr)
	assert.True(t, lsa.Header.Options.Has(types.OptionNP), "usable forwarding address permits P-bit")

	offCfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.5.1","areas":{"area":{"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa"}}},"interfaces":{"interface":{"eth0":{"area":"0.0.0.5"}}}}}`), nil)
	require.NoError(t, err)
	eng.setConfig(offCfg)
	eng.applyNSSADefaults()
	assert.Equal(t, 0, selfNSSACount(eng, nssa, rid), "disabled default-originate withdraws the default")
}

func TestEngineNSSAInternalDefaultRequiresForwardingAddress(t *testing.T) {
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.5.1","areas":{"area":{"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa","nssa":{"default-originate":true}}}},"interfaces":{"interface":{"eth0":{"area":"0.0.0.5"}}}}}`)
	nssa := types.AreaID{0, 0, 0, 5}
	eng.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: nssa}
	eng.forwardingAddress = func(string) (netip.Addr, bool) { return netip.Addr{}, false }

	eng.applyNSSADefaults()

	assert.Equal(t, 0, selfNSSACount(eng, nssa, rid), "zero forwarding address suppresses the P-set default")
}

func TestEngineWithdrawExternal(t *testing.T) {
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1"}}`)

	require.NoError(t, eng.InjectExternal(netip.MustParsePrefix("10.6.0.0/16"), "connected", defaultExternal(0)))
	require.Equal(t, 1, eng.lsdb.SelfExternalCount(rid))

	removed, err := eng.WithdrawExternal(netip.MustParsePrefix("10.6.0.0/16"))
	require.NoError(t, err)
	assert.True(t, removed, "an injected prefix is reported removed")
	assert.Equal(t, 0, eng.lsdb.SelfExternalCount(rid), "ASBR cleared after the last external is withdrawn")

	again, err := eng.WithdrawExternal(netip.MustParsePrefix("10.7.0.0/16"))
	require.NoError(t, err)
	assert.False(t, again, "withdrawing a never-injected prefix is a no-op")
}
