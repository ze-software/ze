// Design: docs/architecture/isis/isis-9-spf-rib.md -- receiver-side proof for IS-IS Q-8 drain prefix metrics.
// Related: route.go -- BuildRoutes (IPv4)
// Related: ipv6.go -- BuildRoutesV6 (IPv6)
//
// VALIDATES: spec-daemon-drain-before-stop AC-33 / Q-8: at a receiver three
// links away from a drained node (each link at 0xfffffe, the largest usable
// wide link metric), wide IPv4 (TLV 135) and IPv6 (TLV 236) prefixes at
// 0x7f000000 (including the drained node's loopback) and a narrow prefix
// (TLV 128) at 63 remain installed through the drained node when it is the
// sole originator, while an alternate originator at its configured metric is
// preferred when present.
// PREVENTS: choosing a drain metric (such as MAX_PATH_METRIC 0xfe000000) that
// causes distant receivers to withdraw Ze's prefixes and loopback mid-drain
// instead of steering traffic onto alternates.

package spf

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

func tlv236(prefix netip.Prefix, metric uint32) packet.TLV {
	tlv := packet.IPv6ReachabilityTLV{Entries: []packet.IPv6ReachEntry{{
		Metric: types.NewPrefixMetric(metric),
		Prefix: prefix,
	}}}
	buf := make([]byte, tlv.EncodedLen())
	n := tlv.WriteTo(buf, 0)
	return packet.TLV{Type: packet.TLVIPv6Reachability, Value: buf[packet.TLVHeaderLen:n]}
}

func tlv128(prefix netip.Prefix, metric uint8) packet.TLV {
	tlv := packet.NarrowIPReachTLV{Entries: []packet.NarrowIPReachEntry{{
		DefaultMetricValue: metric,
		Prefix:             prefix,
		DelayMetric:        0x80,
		ExpenseMetric:      0x80,
		ErrorMetric:        0x80,
	}}}
	buf := make([]byte, tlv.EncodedLen())
	n := tlv.WriteTo(buf, 0)
	return packet.TLV{Type: packet.TLVIPInternalReachability, Value: buf[packet.TLVHeaderLen:n]}
}

func appendRecordTLVs(src *stubSource, id types.SourceID, overload bool, tlvs ...packet.TLV) {
	for i := range src.byLevel[Level1] {
		if src.byLevel[Level1][i].Source == id {
			src.byLevel[Level1][i].Overload = src.byLevel[Level1][i].Overload || overload
			src.byLevel[Level1][i].LSP.TLVs = append(src.byLevel[Level1][i].LSP.TLVs, tlvs...)
			return
		}
	}
	src.add(Level1, LSPRecord{
		Source:   id,
		Overload: overload,
		LSP:      packet.LSP{TLVs: tlvs},
	})
}

// TestISISDrainPrefixStaysRoutable proves AC-33 / Q-8 over a hand-built LSDB
// where the receiver is three links away from the drained node, each link at
// 0xfffffe (RFC 5305 Section 3 largest usable link metric).
func TestISISDrainPrefixStaysRoutable(t *testing.T) {
	const (
		maxUsableLink uint32 = 0xfffffe
		drainWide     uint32 = 0x7f000000
		drainNarrow   uint8  = 63
		configMetric  uint32 = 10
		configNarrow  uint8  = 10
	)

	wideV4 := netip.MustParsePrefix("198.51.100.0/24")
	loopbackV4 := netip.MustParsePrefix("192.0.2.1/32")
	narrowV4 := netip.MustParsePrefix("198.51.101.0/24")
	wideV6 := netip.MustParsePrefix("2001:db8:1::/64")
	loopbackV6 := netip.MustParsePrefix("2001:db8::1/128")
	withdrawnV4 := netip.MustParsePrefix("198.51.102.0/24")
	withdrawnV6 := netip.MustParsePrefix("2001:db8:bad::/64")

	// Chain: R(1) -- H1(2) -- H2(3) -- D(4), three links of 0xfffffe each.
	// Distance from R to D is 3 * 0xfffffe = 50,331,642 (0x02fffffa).
	buildSoleOriginator := func() *stubSource {
		src := newStubSource()
		src.bidir(srcID(1), srcID(2), maxUsableLink)
		src.bidir(srcID(2), srcID(3), maxUsableLink)
		src.bidir(srcID(3), srcID(4), maxUsableLink)
		appendRecordTLVs(src, srcID(4), true,
			tlv135(wideV4, drainWide, false),
			tlv135(loopbackV4, drainWide, false),
			tlv128(narrowV4, drainNarrow),
			tlv236(wideV6, drainWide),
			tlv236(loopbackV6, drainWide),
			// Control entries at MAX_PATH_METRIC (0xfe000000): must be withdrawn.
			tlv135(withdrawnV4, uint32(MaxPathMetric), false),
			tlv236(withdrawnV6, uint32(MaxV6PathMetric)),
		)
		return src
	}

	hopDrainedV4 := netip.MustParseAddr("10.0.0.2")
	hopDrainedV6 := netip.MustParseAddr("fe80::2")
	hopAltV4 := netip.MustParseAddr("10.0.0.5")
	hopAltV6 := netip.MustParseAddr("fe80::5")
	threeLinkDist := uint64(3) * uint64(maxUsableLink)

	t.Run("sole originator stays installed and MAX_PATH_METRIC control withdraws", func(t *testing.T) {
		src := buildSoleOriginator()
		g := BuildGraph(src, Level1)
		res := Compute(g, sysID(1), Level1)

		v4 := IndexByPrefix(BuildRoutes([]*Result{res}, map[Level]*Graph{Level1: g}, stubResolver{}))
		v6 := IndexByPrefix(BuildRoutesV6([]*Result{res}, map[Level]*Graph{Level1: g}, stubResolverV6{}))

		for _, tc := range []struct {
			name   string
			pfx    netip.Prefix
			metric uint64
		}{
			{"wide IPv4", wideV4, threeLinkDist + uint64(drainWide)},
			{"loopback IPv4", loopbackV4, threeLinkDist + uint64(drainWide)},
			{"narrow IPv4", narrowV4, threeLinkDist + uint64(drainNarrow)},
		} {
			r, ok := v4[tc.pfx]
			if !ok {
				t.Fatalf("%s (%s) was withdrawn when drained node is sole originator", tc.name, tc.pfx)
			}
			if r.Metric != tc.metric {
				t.Errorf("%s metric = %d, want %d", tc.name, r.Metric, tc.metric)
			}
			if len(r.NextHops) != 1 || r.NextHops[0].Addr != hopDrainedV4 {
				t.Errorf("%s next-hops = %+v, want [%s]", tc.name, r.NextHops, hopDrainedV4)
			}
		}

		for _, tc := range []struct {
			name string
			pfx  netip.Prefix
		}{
			{"wide IPv6", wideV6},
			{"loopback IPv6", loopbackV6},
		} {
			r, ok := v6[tc.pfx]
			if !ok {
				t.Fatalf("%s (%s) was withdrawn when drained node is sole originator", tc.name, tc.pfx)
			}
			wantMetric := threeLinkDist + uint64(drainWide)
			if r.Metric != wantMetric {
				t.Errorf("%s metric = %d, want %d", tc.name, r.Metric, wantMetric)
			}
			if len(r.NextHops) != 1 || r.NextHops[0].Addr != hopDrainedV6 {
				t.Errorf("%s next-hops = %+v, want [%s]", tc.name, r.NextHops, hopDrainedV6)
			}
		}

		// Control: wide prefixes at 0xfe000000 are NOT installed, proving why
		// Q-8 uses 0x7f000000 rather than MAX_PATH_METRIC.
		if r, ok := v4[withdrawnV4]; ok {
			t.Errorf("control IPv4 %s at 0xfe000000 was installed (metric %d), want withdrawn", withdrawnV4, r.Metric)
		}
		if r, ok := v6[withdrawnV6]; ok {
			t.Errorf("control IPv6 %s at 0xfe000000 was installed (metric %d), want withdrawn", withdrawnV6, r.Metric)
		}
	})

	t.Run("alternate originator at configured metric wins", func(t *testing.T) {
		src := buildSoleOriginator()
		// Second path of equal 3-link length: R(1) -- A1(5) -- A2(6) -- A(7).
		src.bidir(srcID(1), srcID(5), maxUsableLink)
		src.bidir(srcID(5), srcID(6), maxUsableLink)
		src.bidir(srcID(6), srcID(7), maxUsableLink)
		appendRecordTLVs(src, srcID(7), false,
			tlv135(wideV4, configMetric, false),
			tlv128(narrowV4, configNarrow),
			tlv236(wideV6, configMetric),
		)

		g := BuildGraph(src, Level1)
		res := Compute(g, sysID(1), Level1)

		v4 := IndexByPrefix(BuildRoutes([]*Result{res}, map[Level]*Graph{Level1: g}, stubResolver{}))
		v6 := IndexByPrefix(BuildRoutesV6([]*Result{res}, map[Level]*Graph{Level1: g}, stubResolverV6{}))

		for _, tc := range []struct {
			name   string
			pfx    netip.Prefix
			metric uint64
		}{
			{"wide IPv4", wideV4, threeLinkDist + uint64(configMetric)},
			{"narrow IPv4", narrowV4, threeLinkDist + uint64(configNarrow)},
		} {
			r, ok := v4[tc.pfx]
			if !ok {
				t.Fatalf("%s (%s) missing with alternate originator", tc.name, tc.pfx)
			}
			if r.Metric != tc.metric {
				t.Errorf("%s metric = %d, want %d", tc.name, r.Metric, tc.metric)
			}
			if len(r.NextHops) != 1 || r.NextHops[0].Addr != hopAltV4 {
				t.Errorf("%s next-hops = %+v, want alternate [%s]", tc.name, r.NextHops, hopAltV4)
			}
		}

		rV6, ok := v6[wideV6]
		if !ok {
			t.Fatalf("wide IPv6 (%s) missing with alternate originator", wideV6)
		}
		if rV6.Metric != threeLinkDist+uint64(configMetric) {
			t.Errorf("wide IPv6 metric = %d, want %d", rV6.Metric, threeLinkDist+uint64(configMetric))
		}
		if len(rV6.NextHops) != 1 || rV6.NextHops[0].Addr != hopAltV6 {
			t.Errorf("wide IPv6 next-hops = %+v, want alternate [%s]", rV6.NextHops, hopAltV6)
		}

		// Drained node's own loopback (sole originator) still routes via D.
		if lb, ok := v4[loopbackV4]; !ok || len(lb.NextHops) != 1 || lb.NextHops[0].Addr != hopDrainedV4 {
			t.Errorf("drained node loopback IPv4 = (%v, %+v), want installed via [%s]", ok, lb.NextHops, hopDrainedV4)
		}
		if lb6, ok := v6[loopbackV6]; !ok || len(lb6.NextHops) != 1 || lb6.NextHops[0].Addr != hopDrainedV6 {
			t.Errorf("drained node loopback IPv6 = (%v, %+v), want installed via [%s]", ok, lb6.NextHops, hopDrainedV6)
		}
	})
}
