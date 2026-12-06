// VALIDATES: spec-ospf-10 redistribution consumer -- RouteEntry (connected/static/
// bgp) injected as Type 5 via the ExternalInjector seam, withdraw purges, malformed
// prefixes rejected, source label recovered on withdraw, self-import name match.
// PREVENTS: regressions where the consumer swallows a failed origination, mislabels
// the source, or originates a Type 5 for a malformed/non-IPv4 prefix.
package ospfredistribute

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

type fakeInjector struct {
	injected    map[netip.Prefix]string
	tags        map[netip.Prefix]uint32
	externals   map[netip.Prefix]External
	withdrawn   map[netip.Prefix]bool
	injectErr   error
	withdrawErr error
}

func newFakeInjector() *fakeInjector {
	return &fakeInjector{
		injected:  map[netip.Prefix]string{},
		tags:      map[netip.Prefix]uint32{},
		externals: map[netip.Prefix]External{},
		withdrawn: map[netip.Prefix]bool{},
	}
}

func (f *fakeInjector) InjectExternal(p netip.Prefix, source string, ext External) error {
	if f.injectErr != nil {
		return f.injectErr
	}
	f.injected[p] = source
	f.tags[p] = ext.Tag
	f.externals[p] = ext
	return nil
}

func (f *fakeInjector) WithdrawExternal(p netip.Prefix) (bool, error) {
	if f.withdrawErr != nil {
		return false, f.withdrawErr
	}
	_, ok := f.injected[p]
	delete(f.injected, p)
	f.withdrawn[p] = true
	return ok, nil
}

func TestOSPFRedistConsumerName(t *testing.T) {
	c := NewConsumer(newFakeInjector())
	assert.Equal(t, "ospf", c.Name())
	// The consumer name MUST equal the source name so the generic loop-prevention
	// evaluator auto-rejects self-import (AC-13).
	assert.Equal(t, ConsumerName, c.Name())
}

func TestOSPFRedistConsumerConnected(t *testing.T) {
	f := newFakeInjector()
	c := NewConsumer(f)
	c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: "10.1.0.0/24", Source: "connected"})
	pfx := netip.MustParsePrefix("10.1.0.0/24")
	assert.Equal(t, "connected", f.injected[pfx], "connected prefix injected as Type 5 with source label")
}

func TestOSPFRedistConsumerStatic(t *testing.T) {
	f := newFakeInjector()
	c := NewConsumer(f)
	c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: "192.0.2.0/24", Source: "static"})
	assert.Equal(t, "static", f.injected[netip.MustParsePrefix("192.0.2.0/24")])
}

func TestOSPFRedistConsumerBGP(t *testing.T) {
	f := newFakeInjector()
	c := NewConsumer(f)
	c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: "203.0.113.0/24", Source: "bgp"})
	assert.Equal(t, "bgp", f.injected[netip.MustParsePrefix("203.0.113.0/24")])
}

func TestOSPFRedistConsumerWithdraw(t *testing.T) {
	f := newFakeInjector()
	c := NewConsumer(f)
	ctx := context.Background()
	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{Prefix: "10.2.0.0/16", Source: "connected"})
	require.NoError(t, c.WithdrawRoute(ctx, family.IPv4Unicast, configredist.RouteRemoval{Prefix: "10.2.0.0/16"}))
	pfx := netip.MustParsePrefix("10.2.0.0/16")
	assert.True(t, f.withdrawn[pfx], "withdraw purges the Type 5")
	_, still := f.injected[pfx]
	assert.False(t, still, "prefix removed from the injected set")
}

func TestOSPFRedistConsumerLogsFailure(t *testing.T) {
	f := newFakeInjector()
	f.injectErr = errors.New("origination failed")
	c := NewConsumer(f)
	// Must not panic; a failed origination is not remembered, so a later withdraw
	// resolves source="unknown" (the bookkeeping was never recorded).
	c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: "10.3.0.0/16", Source: "connected"})
	assert.Equal(t, "unknown", c.forgetSource(netip.MustParsePrefix("10.3.0.0/16")))
}

func TestOSPFRedistConsumerMalformedPrefix(t *testing.T) {
	f := newFakeInjector()
	c := NewConsumer(f)
	c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: "not-a-prefix", Source: "connected"})
	assert.Empty(t, f.injected, "malformed prefix is rejected, no Type 5 originated")
}

func TestOSPFRedistConsumerNonIPv4(t *testing.T) {
	f := newFakeInjector()
	c := NewConsumer(f)
	c.InjectRoute(context.Background(), family.IPv6Unicast, configredist.RouteEntry{Prefix: "2001:db8::/32", Source: "connected"})
	assert.Empty(t, f.injected, "OSPFv2 is IPv4-only; IPv6 inject is a no-op")
}

func TestOSPFRedistConsumerV6Injector(t *testing.T) {
	// I8: with a wired v6 injector (SetV6Injector), an IPv6 redistribution forwards to it; the
	// cross-family guard (prefix.Addr().Is4() == want6) rejects an IPv4 prefix on the IPv6 path
	// and an IPv6 prefix on the IPv4 path, so a route never reaches the wrong-family injector.
	v4 := newFakeInjector()
	v6 := newFakeInjector()
	c := NewConsumer(v4)
	c.SetV6Injector(v6)
	ctx := context.Background()

	// IPv6 family + IPv6 prefix -> forwarded to the v6 injector only.
	c.InjectRoute(ctx, family.IPv6Unicast, configredist.RouteEntry{Prefix: "2001:db8:6::/48", Source: "bgp"})
	assert.Equal(t, "bgp", v6.injected[netip.MustParsePrefix("2001:db8:6::/48")], "IPv6 prefix injected via the v6 injector")
	assert.Empty(t, v4.injected, "IPv6 prefix must not reach the v4 injector")

	// IPv6 family + IPv4 prefix -> rejected by the cross-family guard.
	c.InjectRoute(ctx, family.IPv6Unicast, configredist.RouteEntry{Prefix: "10.9.0.0/16", Source: "connected"})
	if _, got := v6.injected[netip.MustParsePrefix("10.9.0.0/16")]; got {
		t.Fatal("an IPv4 prefix on the IPv6 path must be rejected (cross-family guard)")
	}

	// IPv4 family + IPv6 prefix -> rejected by the cross-family guard.
	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{Prefix: "2001:db8:4::/48", Source: "connected"})
	if _, got := v4.injected[netip.MustParsePrefix("2001:db8:4::/48")]; got {
		t.Fatal("an IPv6 prefix on the IPv4 path must be rejected (cross-family guard)")
	}

	// Withdraw the v6 route through the v6 injector.
	require.NoError(t, c.WithdrawRoute(ctx, family.IPv6Unicast, configredist.RouteRemoval{Prefix: "2001:db8:6::/48"}))
	assert.True(t, v6.withdrawn[netip.MustParsePrefix("2001:db8:6::/48")], "v6 withdraw purges via the v6 injector")
}

func TestOSPFRedistConsumer4in6Guard(t *testing.T) {
	// An IPv4-mapped IPv6 prefix (::ffff:a.b.c.d) must not slip past the family guard: it is
	// canonicalized to its IPv4 form, so the IPv6 injector rejects it (it is really IPv4) and the
	// IPv4 injector receives the unmapped v4 prefix.
	v4 := newFakeInjector()
	v6 := newFakeInjector()
	c := NewConsumer(v4)
	c.SetV6Injector(v6)
	ctx := context.Background()

	c.InjectRoute(ctx, family.IPv6Unicast, configredist.RouteEntry{Prefix: "::ffff:10.8.0.0/120", Source: "connected"})
	assert.Empty(t, v6.injected, "a 4-in-6 (IPv4-mapped) prefix must not be injected as IPv6")

	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{Prefix: "::ffff:10.9.0.0/120", Source: "connected"})
	assert.Equal(t, "connected", v4.injected[netip.MustParsePrefix("10.9.0.0/24")], "a 4-in-6 prefix on the v4 path is injected as the unmapped /24")
}

func TestOSPFRedistSelfImportRejected(t *testing.T) {
	// Self-import rejection is enforced by the generic evaluator (origin ==
	// importing protocol). The precondition the consumer guarantees is that its name
	// equals the redistribution source name, both "ospf".
	require.Equal(t, "ospf", ConsumerName)
	RegisterOSPFSources()
	_, ok := configredist.LookupSource("ospf")
	assert.True(t, ok, "source 'ospf' registered; matches consumer name so self-import is auto-rejected")
}

// staticTagChain is what the export chain `filters [ static-e1 ]; final deny;`
// compiles to when static-e1 is a policy statement whose one rule is
// `when { tag [ 7 ]; } set { metric 50; metric-type type-1; tag 900; } action accept;`:
// it accepts only those routes, with those sets.
type staticTagChain struct{}

func (staticTagChain) Evaluate(r ribpolicy.Route) ribpolicy.Verdict {
	if r.Tag != 7 {
		return ribpolicy.Verdict{Action: ribpolicy.ActionReject}
	}
	return ribpolicy.Verdict{Action: ribpolicy.ActionAccept, Sets: ribpolicy.Sets{
		Metric: 50, HasMetric: true, MetricType: ribpolicy.ExternalMetricType1, Tag: 900, HasTag: true,
	}}
}

// TestOSPFExportSetMetric proves AC-13 at the consumer: the `ospf filter
// export` chain's set metric, metric-type and tag reach the AS-external LSA
// the engine originates, a route the chain rejects is not originated, and a
// route it originated before and now rejects is withdrawn. Method: a fake
// injector records the External the consumer hands the engine.
func TestOSPFExportSetMetric(t *testing.T) {
	SetExportChain(staticTagChain{})
	t.Cleanup(func() { SetExportChain(nil) })

	f := newFakeInjector()
	c := NewConsumer(f)
	ctx := context.Background()
	tagged := netip.MustParsePrefix("192.0.2.0/24")
	untagged := netip.MustParsePrefix("198.51.100.0/24")
	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{
		Prefix: tagged.String(), Source: "static", Tag: 7,
		Route: ribpolicy.Route{Prefix: tagged, Tag: 7, HasTag: true},
	})
	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{
		Prefix: untagged.String(), Source: "static",
		Route: ribpolicy.Route{Prefix: untagged, HasTag: true},
	})

	require.Contains(t, f.externals, tagged, "the accepted route is originated")
	assert.Equal(t, External{Metric: 50, Type2: false, Tag: 900}, f.externals[tagged],
		"the chain's metric 50, type-1 (E-bit clear) and tag 900 reach the LSA")
	assert.NotContains(t, f.externals, untagged, "the rejected route is not originated")

	// The chain narrows to reject everything: the originated route is withdrawn.
	SetExportChain(rejectAllChain{})
	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{
		Prefix: tagged.String(), Source: "static", Tag: 7,
		Route: ribpolicy.Route{Prefix: tagged, Tag: 7, HasTag: true},
	})
	assert.NotContains(t, f.injected, tagged, "a route the chain now rejects is withdrawn")
	assert.True(t, f.withdrawn[tagged])
}

// rejectAllChain is an export chain whose final rejects every route.
type rejectAllChain struct{}

func (rejectAllChain) Evaluate(ribpolicy.Route) ribpolicy.Verdict {
	return ribpolicy.Verdict{Action: ribpolicy.ActionReject}
}

// TestOSPFExportNoChainDefaults proves the guard on the other side: with no
// export chain every route is originated at metric 20, type 2, with its own tag.
func TestOSPFExportNoChainDefaults(t *testing.T) {
	SetExportChain(nil)
	f := newFakeInjector()
	c := NewConsumer(f)
	p := netip.MustParsePrefix("203.0.113.0/24")
	c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{Prefix: p.String(), Source: "static", Tag: 5})
	assert.Equal(t, External{Metric: DefaultExternalMetric, Type2: true, Tag: 5}, f.externals[p])
}

// TestOSPFExportReloadRejudges proves a reload re-judges the routes already
// offered to OSPF. A reload delivers no route again, so without Rejudge a
// chain that widens never originates what the old one rejected, and one that
// narrows leaves a rejected LSA in the LSDB. Method: offer two routes under a
// reject-all chain, then swap the chain and call Rejudge, checking the
// AS-external fields after each swap, and that a withdrawn route stays gone.
func TestOSPFExportReloadRejudges(t *testing.T) {
	SetExportChain(rejectAllChain{})
	t.Cleanup(func() { SetExportChain(nil) })

	f := newFakeInjector()
	c := NewConsumer(f)
	ctx := context.Background()
	tagged := netip.MustParsePrefix("192.0.2.0/24")
	untagged := netip.MustParsePrefix("198.51.100.0/24")
	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{
		Prefix: tagged.String(), Source: "static", Tag: 7,
		Route: ribpolicy.Route{Prefix: tagged, Tag: 7, HasTag: true},
	})
	c.InjectRoute(ctx, family.IPv4Unicast, configredist.RouteEntry{
		Prefix: untagged.String(), Source: "static",
		Route: ribpolicy.Route{Prefix: untagged, HasTag: true},
	})
	require.Empty(t, f.injected, "the reject-all chain originates nothing")

	// The chain widens to accept the tagged route: the reload originates it.
	SetExportChain(staticTagChain{})
	c.Rejudge(ctx)
	require.Contains(t, f.externals, tagged, "a route the new chain accepts is originated on reload")
	assert.Equal(t, External{Metric: 50, Type2: false, Tag: 900}, f.externals[tagged])
	assert.NotContains(t, f.injected, untagged, "the route the new chain rejects stays out")

	// No chain: both routes are originated at the defaults, the tagged one's
	// set metric, type and tag replaced by metric 20, type 2 and its own tag.
	SetExportChain(nil)
	c.Rejudge(ctx)
	assert.Equal(t, External{Metric: DefaultExternalMetric, Type2: true, Tag: 7}, f.externals[tagged],
		"a changed set replaces the originated AS-external fields")
	require.Contains(t, f.injected, untagged)
	assert.Equal(t, External{Metric: DefaultExternalMetric, Type2: true, Tag: 0}, f.externals[untagged])

	// A route the orchestrator withdrew is no longer offered: a reload that
	// would accept it does not bring it back.
	require.NoError(t, c.WithdrawRoute(ctx, family.IPv4Unicast, configredist.RouteRemoval{Prefix: untagged.String()}))
	require.NotContains(t, f.injected, untagged)
	SetExportChain(rejectAllChain{})
	c.Rejudge(ctx)
	assert.NotContains(t, f.injected, tagged, "a route the new chain rejects is withdrawn on reload")
	SetExportChain(nil)
	c.Rejudge(ctx)
	assert.Contains(t, f.injected, tagged, "a route rejected by the previous chain is still offered")
	assert.NotContains(t, f.injected, untagged, "a withdrawn route is never re-originated by a reload")
}

// setsChain is an export chain that accepts every route with sets.
type setsChain struct{ sets ribpolicy.Sets }

func (c setsChain) Evaluate(ribpolicy.Route) ribpolicy.Verdict {
	return ribpolicy.Verdict{Action: ribpolicy.ActionAccept, Sets: c.sets}
}

// TestOSPFExportKeepsImportMetric proves the metric precedence at the
// consumer: the redistribute import chain's `set metric` (RouteEntry.HasMetric)
// and `set tag` (RouteEntry.Tag) reach the AS-external LSA when no export chain
// is configured and when the export chain sets neither, and an export chain's
// set metric and set tag replace them. Method: inject one entry carrying an
// import metric and tag under each chain shape and read the External the fake
// injector holds.
func TestOSPFExportKeepsImportMetric(t *testing.T) {
	t.Cleanup(func() { SetExportChain(nil) })
	p := netip.MustParsePrefix("203.0.113.0/24")
	cases := []struct {
		name  string
		chain ribpolicy.Chain
		want  External
	}{
		{"no export chain", nil, External{Metric: 30, Type2: true, Tag: 7}},
		{"export chain sets nothing", setsChain{}, External{Metric: 30, Type2: true, Tag: 7}},
		{"export chain sets metric and tag",
			setsChain{sets: ribpolicy.Sets{Metric: 10, HasMetric: true, Tag: 900, HasTag: true}},
			External{Metric: 10, Type2: true, Tag: 900}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			SetExportChain(tc.chain)
			f := newFakeInjector()
			c := NewConsumer(f)
			c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{
				Prefix: p.String(), Source: "static", Tag: 7, Metric: 30, HasMetric: true,
				Route: ribpolicy.Route{Prefix: p, Tag: 7, HasTag: true, Metric: 30},
			})
			assert.Equal(t, tc.want, f.externals[p])
		})
	}
}

// TestOSPFExportSaturatesMetric proves a metric above the 24-bit AS-external
// field originates LSInfinity (0xffffff, RFC 2328 Appendix B), never the low
// 24 bits: 0x1000000 would otherwise wrap to metric 0, the cheapest route.
// Method: hand the consumer an import metric and, separately, an export set
// metric of 0x1000000 and read the External the fake injector holds.
func TestOSPFExportSaturatesMetric(t *testing.T) {
	t.Cleanup(func() { SetExportChain(nil) })
	p := netip.MustParsePrefix("203.0.113.0/24")
	cases := []struct {
		name     string
		chain    ribpolicy.Chain
		imported uint32
	}{
		{"import metric", nil, 0x1000000},
		{"export set metric", setsChain{sets: ribpolicy.Sets{Metric: 0x1000000, HasMetric: true}}, 30},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			SetExportChain(tc.chain)
			f := newFakeInjector()
			c := NewConsumer(f)
			c.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{
				Prefix: p.String(), Source: "static", Metric: tc.imported, HasMetric: true,
				Route: ribpolicy.Route{Prefix: p, HasTag: true, Metric: tc.imported},
			})
			assert.Equal(t, uint32(0xffffff), f.externals[p].Metric)
		})
	}
}
