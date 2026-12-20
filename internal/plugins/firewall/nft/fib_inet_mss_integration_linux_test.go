//go:build linux && integration

// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Linux nf_tables family inet FIB address-type matching, masked TCP flags, and MSS clamping
// Related: lower_linux.go -- lowerDestinationLocalMatch, lowerFIBTypeMatch, lowerTCPFlagsMatch, lowerSetTCPMSS, lowerClampTCPMSSToPMTU
// Related: kernelcap_linux.go -- firewallFIBInetProbe
// Related: integration_linux_test.go -- newNftIntegrationBackend

package firewallnft

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/msslab"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	fibInetTestTable        = "ze_fib_inet"
	fibInetLocalPort        = "24810"
	fib6DiscardTableIP6     = "ze_fib6_discard"
	fib6DiscardTableInet    = "ze_fibinet6_discard"
	fib6DiscardPort         = 24820
	fib6DiscardPortStr      = "24820"
	tcpFlagsTestTable       = "ze_tcp_flags"
	tcpFlagsTestPort        = 24830
	tcpFlagsTestPortStr     = "24830"
	fibTestChainPrerouting  = "prerouting"
	fibTestChainInput       = "input"
	fibTestChainForward     = "forward"
	fibTestChainOutput      = "output"
	fibTestChainPostrouting = "postrouting"
	fibCounterWaitTimeout   = 2 * time.Second
	fibUDPWaitTimeout       = 1 * time.Second
	fibMSSForwardTimeout    = 3 * time.Second
	fibEtherTypeIPv4        = 0x0800
	fibEtherTypeIPv6        = 0x86dd
	fibEthHeaderLen         = 14
	fibIPv4HeaderLen        = 20
	fibIPv6HeaderLen        = 40
	fibUDPHeaderLen         = 8
	fibTCPHeaderLen         = 20
)

// VALIDATES: spec-tproxy-intercept-4 AC-1, AC-4, AC-5, AC-6, A-1, A-2 -- in
// an isolated Linux network namespace:
//  1. Dual-stack family inet destination-local, single-type fib, and multi-type
//     fib (normal and inverted) apply cleanly across all five hooks
//     (prerouting, input, forward, output, postrouting; settling A-1) and match
//     live IPv4 and IPv6 local and forwarded traffic.
//  2. IPv6 blackhole, unreachable (explicit route AND unrouted address), and
//     prohibit FIB lookups match accurately in both family ip6 and IPv6-only
//     family inet terms (settling A-2), while local addresses match none.
//  3. Live IPv4 and IPv6 TCP packets prove tcp-flags syn/syn,rst and
//     tcp-flags none/syn,rst (SYN matches syn/syn,rst only; SYN+RST and RST
//     match neither; ACK-only matches none/syn,rst only).
//  4. Dual-stack family inet forward chains with tcp-flags syn/syn,rst clamp
//     both IPv4 and IPv6 TCP SYN MSS options via tcp-mss-set 1360 and
//     tcp-mss-clamp-to-pmtu.
//  5. firewallFIBInetProbe reports StatePresent on Ze's runtime kernel.
//
// PREVENTS: broken CONFIG_NFT_FIB_INET hook support, wrong 4-byte native-endian
// RTN_* encoding in single compares or anonymous sets, unrouted IPv6 addresses
// missing unreachable, tcp-flags none/<mask> misfiring on SYN/RST/ACK, or
// dual-stack family inet MSS clamping regressions.
func TestFIBInetTCPFlagsAndMSSNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loopbackUp(t)

	// userns.Enter already isolated the entire test process in its own user,
	// network, and mount namespace; do not wrap subtests in withNftNetNS.
	t.Run("fib_inet_hooks_and_dual_stack", testFIBInetHooksAndDualStack)
	t.Run("fib_ipv6_discard_types", testFIBIPv6DiscardTypes)
	t.Run("tcp_flags_masked_and_none", testTCPFlagsMaskedAndNone)
	t.Run("mss_clamp_inet_parity", testMSSClampInetParity)
	t.Run("kernelcap_probe", testFIBInetKernelcapProbe)
}

func testFIBInetHooksAndDualStack(t *testing.T) {
	t.Helper()

	lab, err := msslab.Open("zefibin", "zefibout")
	if err != nil {
		t.Fatalf("msslab.Open: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := lab.Close(); closeErr != nil {
			t.Errorf("msslab.Close: %v", closeErr)
		}
	})

	const cfg = `{"firewall":{"table":{"fib_inet":{"family":"inet","chain":{` +
		`"prerouting":{"type":"filter","hook":"prerouting","priority":"-150","policy":"accept",` +
		`"@term":["pre-dst-local","pre-fib-dst-local","pre-fib-src-local","pre-local-not-lbm","pre-fib-dst-not-lbm"],"term":{` +
		`"pre-dst-local":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","destination-local":""},"then":{"counter":{}}},` +
		`"pre-fib-dst-local":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","fib":{"lookup":"destination-address","type":["local"]}},"then":{"counter":{}}},` +
		`"pre-fib-src-local":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","fib":{"lookup":"source-address","type":["local"]}},"then":{"counter":{}}},` +
		`"pre-local-not-lbm":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","fib":{"lookup":"destination-address","type":["local","broadcast","multicast"],"invert":true}},"then":{"counter":{}}},` +
		`"pre-fib-dst-not-lbm":{"when":{"protocol":"tcp","destination-port":"80","fib":{"lookup":"destination-address","type":["local","broadcast","multicast"],"invert":true}},"then":{"counter":{}}}}},` +
		`"input":{"type":"filter","hook":"input","priority":"0","policy":"accept",` +
		`"@term":["in-dst-local","in-fib-dst-lbm"],"term":{` +
		`"in-dst-local":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","destination-local":""},"then":{"counter":{}}},` +
		`"in-fib-dst-lbm":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","fib":{"lookup":"destination-address","type":["local","broadcast","multicast"]}},"then":{"counter":{}}}}},` +
		`"forward":{"type":"filter","hook":"forward","priority":"0","policy":"accept",` +
		`"@term":["fwd-fib-dst-unicast","fwd-fib-dst-not-lbm","fwd-dst-local"],"term":{` +
		`"fwd-fib-dst-unicast":{"when":{"protocol":"tcp","destination-port":"80","fib":{"lookup":"destination-address","type":["unicast"]}},"then":{"counter":{}}},` +
		`"fwd-fib-dst-not-lbm":{"when":{"protocol":"tcp","destination-port":"80","fib":{"lookup":"destination-address","type":["local","broadcast","multicast"],"invert":true}},"then":{"counter":{}}},` +
		`"fwd-dst-local":{"when":{"protocol":"tcp","destination-port":"80","destination-local":""},"then":{"counter":{}}}}},` +
		`"output":{"type":"filter","hook":"output","priority":"0","policy":"accept",` +
		`"@term":["out-dst-local","out-fib-src-local"],"term":{` +
		`"out-dst-local":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","destination-local":""},"then":{"counter":{}}},` +
		`"out-fib-src-local":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","fib":{"lookup":"source-address","type":["local"]}},"then":{"counter":{}}}}},` +
		`"postrouting":{"type":"filter","hook":"postrouting","priority":"0","policy":"accept",` +
		`"@term":["post-fib-dst-local","post-fib-dst-not-lbm"],"term":{` +
		`"post-fib-dst-local":{"when":{"protocol":"udp","destination-port":"` + fibInetLocalPort + `","fib":{"lookup":"destination-address","type":["local"]}},"then":{"counter":{}}},` +
		`"post-fib-dst-not-lbm":{"when":{"protocol":"tcp","destination-port":"80","fib":{"lookup":"destination-address","type":["local","broadcast","multicast"],"invert":true}},"then":{"counter":{}}}}}` +
		`}}}}}`

	tables := parseAndValidateDynamic(t, cfg, policygroup.FromSection(map[string]any{}))
	b := newNftIntegrationBackend(t)
	t.Cleanup(func() { _ = b.Apply(nil) })
	if err := b.Apply(tables); err != nil {
		t.Fatalf("Apply family inet FIB across 5 hooks: %v%s", err,
			kernelfeature.Explain("CONFIG_NFT_FIB_IPV4", "CONFIG_NFT_FIB_IPV6", "CONFIG_NFT_FIB_INET"))
	}

	ln4 := bindUDPListenerOn(t, "udp4", "127.0.0.1:"+fibInetLocalPort)
	ln6 := bindUDPListenerOn(t, "udp6", "[::1]:"+fibInetLocalPort)

	// 1. Local IPv4 traffic hits destination-local and fib local across output/postrouting/prerouting/input.
	if !sendAndCheckUDPOn(t, ln4, "udp4", "127.0.0.1", "127.0.0.1:"+fibInetLocalPort, fibUDPWaitTimeout) {
		t.Fatal("IPv4 local UDP packet was not received")
	}
	assertFIBInetLocalCounts(t, b, "after IPv4 local UDP", 1)

	// 2. Local IPv6 traffic increments the same dual-stack family inet rules from 1 to 2.
	if !sendAndCheckUDPOn(t, ln6, "udp6", "::1", "[::1]:"+fibInetLocalPort, fibUDPWaitTimeout) {
		t.Fatal("IPv6 local UDP packet was not received")
	}
	assertFIBInetLocalCounts(t, b, "after IPv6 local UDP", 2)

	// 3. Forwarded IPv4 traffic hits unicast and inverted {local,broadcast,multicast}, never destination-local.
	if _, err := lab.Forward(msslab.FamilyIPv4, msslab.Option{Present: true, Value: 1460}, fibMSSForwardTimeout); err != nil {
		t.Fatalf("lab.Forward IPv4: %v", err)
	}
	assertFIBInetForwardCounts(t, b, "after IPv4 forward", 1)

	// 4. Forwarded IPv6 traffic increments the same dual-stack family inet rules from 1 to 2.
	if _, err := lab.Forward(msslab.FamilyIPv6, msslab.Option{Present: true, Value: 1440}, fibMSSForwardTimeout); err != nil {
		t.Fatalf("lab.Forward IPv6: %v", err)
	}
	assertFIBInetForwardCounts(t, b, "after IPv6 forward", 2)
}

func assertFIBInetLocalCounts(t *testing.T, b *backend, stage string, want uint64) {
	t.Helper()

	pre := chainTermCounters(t, b, fibInetTestTable, fibTestChainPrerouting)
	in := chainTermCounters(t, b, fibInetTestTable, fibTestChainInput)
	out := chainTermCounters(t, b, fibInetTestTable, fibTestChainOutput)
	post := chainTermCounters(t, b, fibInetTestTable, fibTestChainPostrouting)

	checks := []struct {
		name string
		got  uint64
		want uint64
	}{
		{"prerouting/pre-dst-local", pre["pre-dst-local"].Packets, want},
		{"prerouting/pre-fib-dst-local", pre["pre-fib-dst-local"].Packets, want},
		{"prerouting/pre-fib-src-local", pre["pre-fib-src-local"].Packets, want},
		{"prerouting/pre-local-not-lbm", pre["pre-local-not-lbm"].Packets, 0},
		{"input/in-dst-local", in["in-dst-local"].Packets, want},
		{"input/in-fib-dst-lbm", in["in-fib-dst-lbm"].Packets, want},
		{"output/out-dst-local", out["out-dst-local"].Packets, want},
		{"output/out-fib-src-local", out["out-fib-src-local"].Packets, want},
		{"postrouting/post-fib-dst-local", post["post-fib-dst-local"].Packets, want},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: %s packets = %d, want %d", stage, c.name, c.got, c.want)
		}
	}
}

func assertFIBInetForwardCounts(t *testing.T, b *backend, stage string, want uint64) {
	t.Helper()

	pre := chainTermCounters(t, b, fibInetTestTable, fibTestChainPrerouting)
	fwd := chainTermCounters(t, b, fibInetTestTable, fibTestChainForward)
	post := chainTermCounters(t, b, fibInetTestTable, fibTestChainPostrouting)

	checks := []struct {
		name string
		got  uint64
		want uint64
	}{
		{"prerouting/pre-fib-dst-not-lbm", pre["pre-fib-dst-not-lbm"].Packets, want},
		{"forward/fwd-fib-dst-unicast", fwd["fwd-fib-dst-unicast"].Packets, want},
		{"forward/fwd-fib-dst-not-lbm", fwd["fwd-fib-dst-not-lbm"].Packets, want},
		{"forward/fwd-dst-local", fwd["fwd-dst-local"].Packets, 0},
		{"postrouting/post-fib-dst-not-lbm", post["post-fib-dst-not-lbm"].Packets, want},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: %s packets = %d, want %d", stage, c.name, c.got, c.want)
		}
	}
}

func testFIBIPv6DiscardTypes(t *testing.T) {
	t.Helper()

	routerMAC := net.HardwareAddr{0x02, 0x60, 0x00, 0x00, 0x00, 0x01}
	peerMAC := net.HardwareAddr{0x02, 0x60, 0x00, 0x00, 0x00, 0x02}
	peerIdx := setupInjectVeth(t, "zfib6r", "zfib6p", routerMAC, peerMAC, "", "fd00:60::1/64")

	if err := os.WriteFile("/proc/sys/net/ipv6/conf/all/forwarding", []byte("1\n"), 0o600); err != nil {
		t.Fatalf("enable ipv6 forwarding: %v", err)
	}

	lo, err := netlink.LinkByName("lo")
	if err != nil {
		t.Fatalf("find lo: %v", err)
	}
	loIdx := lo.Attrs().Index

	discardRoutes := []struct {
		cidr      string
		routeType int
	}{
		{"fd00:61::/64", unix.RTN_BLACKHOLE},
		{"fd00:62::/64", unix.RTN_UNREACHABLE},
		{"fd00:63::/64", unix.RTN_PROHIBIT},
	}
	for _, r := range discardRoutes {
		_, dstNet, parseErr := net.ParseCIDR(r.cidr)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", r.cidr, parseErr)
		}
		route := &netlink.Route{
			LinkIndex: loIdx,
			Dst:       dstNet,
			Type:      r.routeType,
		}
		if addErr := netlink.RouteAdd(route); addErr != nil {
			t.Fatalf("RouteAdd(%s, type=%d): %v", r.cidr, r.routeType, addErr)
		}
		t.Cleanup(func() {
			_ = netlink.RouteDel(route) //nolint:errcheck // namespace teardown
		})
	}

	const cfg = `{"firewall":{"table":{` +
		`"fib6_discard":{"family":"ip6","chain":{"prerouting":{"type":"filter","hook":"prerouting","priority":"-150","policy":"accept",` +
		`"@term":["match-blackhole","match-unreachable","match-prohibit","match-all-discard","seen-all"],"term":{` +
		`"match-blackhole":{"when":{"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["blackhole"]}},"then":{"counter":{}}},` +
		`"match-unreachable":{"when":{"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["unreachable"]}},"then":{"counter":{}}},` +
		`"match-prohibit":{"when":{"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["prohibit"]}},"then":{"counter":{}}},` +
		`"match-all-discard":{"when":{"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["blackhole","unreachable","prohibit"]}},"then":{"counter":{}}},` +
		`"seen-all":{"when":{"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `"},"then":{"counter":{}}}}}}},` +
		`"fibinet6_discard":{"family":"inet","chain":{"prerouting":{"type":"filter","hook":"prerouting","priority":"-140","policy":"accept",` +
		`"@term":["match-blackhole","match-unreachable","match-prohibit","match-all-discard","seen-all"],"term":{` +
		`"match-blackhole":{"when":{"source-address":["fd00:60::/64"],"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["blackhole"]}},"then":{"counter":{}}},` +
		`"match-unreachable":{"when":{"source-address":["fd00:60::/64"],"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["unreachable"]}},"then":{"counter":{}}},` +
		`"match-prohibit":{"when":{"source-address":["fd00:60::/64"],"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["prohibit"]}},"then":{"counter":{}}},` +
		`"match-all-discard":{"when":{"source-address":["fd00:60::/64"],"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `","fib":{"lookup":"destination-address","type":["blackhole","unreachable","prohibit"]}},"then":{"counter":{}}},` +
		`"seen-all":{"when":{"source-address":["fd00:60::/64"],"protocol":"udp","destination-port":"` + fib6DiscardPortStr + `"},"then":{"counter":{}}}}}}}` +
		`}}}`

	tables := parseAndValidateDynamic(t, cfg, policygroup.FromSection(map[string]any{}))
	b := newNftIntegrationBackend(t)
	t.Cleanup(func() { _ = b.Apply(nil) })
	if err := b.Apply(tables); err != nil {
		t.Fatalf("Apply IPv6 discard FIB tables: %v%s", err,
			kernelfeature.Explain("CONFIG_NFT_FIB_IPV4", "CONFIG_NFT_FIB_IPV6", "CONFIG_NFT_FIB_INET"))
	}

	sock := openRawInjectSocket(t)
	srcIP := netip.MustParseAddr("fd00:60::2")

	steps := []struct {
		name            string
		dst             string
		wantSeen        uint64
		wantBlackhole   uint64
		wantUnreachable uint64
		wantProhibit    uint64
		wantAllDiscard  uint64
	}{
		{"blackhole route", "fd00:61::1", 1, 1, 0, 0, 1},
		{"explicit unreachable route", "fd00:62::1", 2, 1, 1, 0, 2},
		{"unrouted address matches unreachable", "fd00:64::1", 3, 1, 2, 0, 3},
		{"prohibit route", "fd00:63::1", 4, 1, 2, 1, 4},
		{"local address matches no discard type", "fd00:60::1", 5, 1, 2, 1, 4},
	}

	for i, step := range steps {
		frame := buildIPv6UDPFrame(routerMAC, peerMAC, srcIP, netip.MustParseAddr(step.dst), uint16(41000+i), fib6DiscardPort)
		injectRawFrame(t, sock, peerIdx, fibEtherTypeIPv6, routerMAC, frame)

		for _, tbl := range []string{fib6DiscardTableIP6, fib6DiscardTableInet} {
			ctrs := waitForTermCounter(t, b, tbl, fibTestChainPrerouting, "seen-all", step.wantSeen)
			if ctrs["match-blackhole"].Packets != step.wantBlackhole {
				t.Errorf("%s (%s): match-blackhole = %d, want %d", step.name, tbl, ctrs["match-blackhole"].Packets, step.wantBlackhole)
			}
			if ctrs["match-unreachable"].Packets != step.wantUnreachable {
				t.Errorf("%s (%s): match-unreachable = %d, want %d", step.name, tbl, ctrs["match-unreachable"].Packets, step.wantUnreachable)
			}
			if ctrs["match-prohibit"].Packets != step.wantProhibit {
				t.Errorf("%s (%s): match-prohibit = %d, want %d", step.name, tbl, ctrs["match-prohibit"].Packets, step.wantProhibit)
			}
			if ctrs["match-all-discard"].Packets != step.wantAllDiscard {
				t.Errorf("%s (%s): match-all-discard = %d, want %d", step.name, tbl, ctrs["match-all-discard"].Packets, step.wantAllDiscard)
			}
		}
	}
}

func testTCPFlagsMaskedAndNone(t *testing.T) {
	t.Helper()

	routerMAC := net.HardwareAddr{0x02, 0x66, 0x00, 0x00, 0x00, 0x01}
	peerMAC := net.HardwareAddr{0x02, 0x66, 0x00, 0x00, 0x00, 0x02}
	peerIdx := setupInjectVeth(t, "ztcpfr", "ztcpfp", routerMAC, peerMAC, "10.251.0.1/24", "fd00:66::1/64")

	const cfg = `{"firewall":{"table":{"tcp_flags":{"family":"inet","chain":{"prerouting":{` +
		`"type":"filter","hook":"prerouting","priority":"-150","policy":"accept",` +
		`"@term":["match-syn-not-rst","match-none-syn-rst","seen-all"],"term":{` +
		`"match-syn-not-rst":{"when":{"protocol":"tcp","destination-port":"` + tcpFlagsTestPortStr + `","tcp-flags":"syn/syn,rst"},"then":{"counter":{}}},` +
		`"match-none-syn-rst":{"when":{"protocol":"tcp","destination-port":"` + tcpFlagsTestPortStr + `","tcp-flags":"none/syn,rst"},"then":{"counter":{}}},` +
		`"seen-all":{"when":{"protocol":"tcp","destination-port":"` + tcpFlagsTestPortStr + `"},"then":{"drop":""}}` +
		`}}}}}}}`

	tables := parseAndValidateDynamic(t, cfg, policygroup.FromSection(map[string]any{}))
	b := newNftIntegrationBackend(t)
	t.Cleanup(func() { _ = b.Apply(nil) })
	if err := b.Apply(tables); err != nil {
		t.Fatalf("Apply tcp-flags table: %v%s", err, kernelfeature.Explain("CONFIG_NF_TABLES"))
	}

	sock := openRawInjectSocket(t)
	src4 := netip.MustParseAddr("10.251.0.2")
	dst4 := netip.MustParseAddr("10.251.0.1")
	src6 := netip.MustParseAddr("fd00:66::2")
	dst6 := netip.MustParseAddr("fd00:66::1")

	cases := []struct {
		name          string
		flags         byte
		wantSynNotRst uint64
		wantNoneMatch uint64
	}{
		{"SYN only", byte(firewall.TCPFlagSYN), 1, 0},
		{"SYN+RST", byte(firewall.TCPFlagSYN | firewall.TCPFlagRST), 0, 0},
		{"RST only", byte(firewall.TCPFlagRST), 0, 0},
		{"ACK only", byte(firewall.TCPFlagACK), 0, 1},
	}

	var totalSeen, totalSynNotRst, totalNone uint64
	sport := uint16(42000)

	for _, isV6 := range []bool{false, true} {
		famLabel := "ipv4"
		ether := uint16(fibEtherTypeIPv4)
		if isV6 {
			famLabel = "ipv6"
			ether = fibEtherTypeIPv6
		}
		for _, tc := range cases {
			sport++
			var frame []byte
			if isV6 {
				frame = buildIPv6TCPFrame(routerMAC, peerMAC, src6, dst6, sport, tcpFlagsTestPort, tc.flags)
			} else {
				frame = buildIPv4TCPFrame(routerMAC, peerMAC, src4, dst4, sport, tcpFlagsTestPort, tc.flags)
			}
			injectRawFrame(t, sock, peerIdx, ether, routerMAC, frame)

			totalSeen++
			totalSynNotRst += tc.wantSynNotRst
			totalNone += tc.wantNoneMatch

			ctrs := waitForTermCounter(t, b, tcpFlagsTestTable, fibTestChainPrerouting, "seen-all", totalSeen)
			if ctrs["match-syn-not-rst"].Packets != totalSynNotRst {
				t.Errorf("%s %s: match-syn-not-rst = %d, want %d", famLabel, tc.name, ctrs["match-syn-not-rst"].Packets, totalSynNotRst)
			}
			if ctrs["match-none-syn-rst"].Packets != totalNone {
				t.Errorf("%s %s: match-none-syn-rst = %d, want %d", famLabel, tc.name, ctrs["match-none-syn-rst"].Packets, totalNone)
			}
		}
	}
}

func testMSSClampInetParity(t *testing.T) {
	t.Helper()

	lab, err := msslab.Open("zfmssin", "zfmssout")
	if err != nil {
		t.Fatalf("msslab.Open: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := lab.Close(); closeErr != nil {
			t.Errorf("msslab.Close: %v", closeErr)
		}
	})

	b := newNftIntegrationBackend(t)
	t.Cleanup(func() { _ = b.Apply(nil) })

	// 1. Explicit tcp-mss-set 1360 in family inet forward mangle with tcp-flags syn/syn,rst.
	const setCfg = `{"firewall":{"table":{"mss_set":{"family":"inet","chain":{"forward":{` +
		`"type":"filter","hook":"forward","priority":"-150","policy":"accept",` +
		`"term":{"clamp":{"when":{"protocol":"tcp","tcp-flags":"syn/syn,rst"},"then":{"tcp-mss-set":"1360"}}}}}}}}}`
	setTables := parseAndValidateDynamic(t, setCfg, policygroup.FromSection(map[string]any{}))
	if err := b.Apply(setTables); err != nil {
		t.Fatalf("Apply tcp-mss-set table: %v", err)
	}

	setCases := []struct {
		family msslab.Family
		sent   uint16
		want   uint16
	}{
		{msslab.FamilyIPv4, 1460, 1360},
		{msslab.FamilyIPv4, 1280, 1280},
		{msslab.FamilyIPv6, 1440, 1360},
		{msslab.FamilyIPv6, 1280, 1280},
	}
	for _, tc := range setCases {
		seen, fwdErr := lab.Forward(tc.family, msslab.Option{Present: true, Value: tc.sent}, fibMSSForwardTimeout)
		if fwdErr != nil {
			t.Fatalf("tcp-mss-set %s (sent %d): %v", tc.family, tc.sent, fwdErr)
		}
		wantOpt := msslab.Option{Present: true, Value: tc.want}
		if seen.MSS != wantOpt {
			t.Errorf("tcp-mss-set %s (sent %d): egress MSS = %+v, want %+v", tc.family, tc.sent, seen.MSS, wantOpt)
		}
	}

	// 2. tcp-mss-clamp-to-pmtu in family inet forward mangle with egress MTU 1400.
	if err := lab.SetMTU(1500, 1400); err != nil {
		t.Fatalf("lab.SetMTU(1500, 1400): %v", err)
	}
	const pmtuCfg = `{"firewall":{"table":{"mss_pmtu":{"family":"inet","chain":{"forward":{` +
		`"type":"filter","hook":"forward","priority":"-150","policy":"accept",` +
		`"term":{"clamp":{"when":{"protocol":"tcp","tcp-flags":"syn/syn,rst"},"then":{"tcp-mss-clamp-to-pmtu":""}}}}}}}}}`
	pmtuTables := parseAndValidateDynamic(t, pmtuCfg, policygroup.FromSection(map[string]any{}))
	if err := b.Apply(pmtuTables); err != nil {
		t.Fatalf("Apply tcp-mss-clamp-to-pmtu table: %v", err)
	}

	pmtuCases := []struct {
		family msslab.Family
		sent   uint16
		want   uint16
	}{
		{msslab.FamilyIPv4, 1460, 1360}, // 1400 - 20 (IPv4) - 20 (TCP)
		{msslab.FamilyIPv6, 1440, 1340}, // 1400 - 40 (IPv6) - 20 (TCP)
	}
	for _, tc := range pmtuCases {
		seen, fwdErr := lab.Forward(tc.family, msslab.Option{Present: true, Value: tc.sent}, fibMSSForwardTimeout)
		if fwdErr != nil {
			t.Fatalf("tcp-mss-clamp-to-pmtu %s (sent %d): %v", tc.family, tc.sent, fwdErr)
		}
		wantOpt := msslab.Option{Present: true, Value: tc.want}
		if seen.MSS != wantOpt {
			t.Errorf("tcp-mss-clamp-to-pmtu %s (sent %d): egress MSS = %+v, want %+v", tc.family, tc.sent, seen.MSS, wantOpt)
		}
	}
}

func testFIBInetKernelcapProbe(t *testing.T) {
	t.Helper()

	res := firewallFIBInetProbe()
	if res.State != kernelcap.StatePresent {
		t.Fatalf("firewallFIBInetProbe() = {State:%s Reason:%v}, want StatePresent%s",
			res.State, res.Reason, kernelfeature.Explain("CONFIG_NFT_FIB_IPV4", "CONFIG_NFT_FIB_IPV6", "CONFIG_NFT_FIB_INET"))
	}
	if res.Reason != nil {
		t.Fatalf("firewallFIBInetProbe().Reason = %v, want nil", res.Reason)
	}
}

func setupInjectVeth(t *testing.T, routerDev, peerDev string, routerMAC, peerMAC net.HardwareAddr, cidrV4, cidrV6 string) int {
	t.Helper()

	attrs := netlink.NewLinkAttrs()
	attrs.Name = routerDev
	attrs.HardwareAddr = routerMAC
	veth := &netlink.Veth{
		LinkAttrs:        attrs,
		PeerName:         peerDev,
		PeerHardwareAddr: peerMAC,
	}
	if err := netlink.LinkAdd(veth); err != nil {
		t.Fatalf("LinkAdd(%s/%s): %v", routerDev, peerDev, err)
	}
	t.Cleanup(func() {
		if link, err := netlink.LinkByName(routerDev); err == nil {
			_ = netlink.LinkDel(link) //nolint:errcheck // namespace teardown
		}
	})

	routerLink, err := netlink.LinkByName(routerDev)
	if err != nil {
		t.Fatalf("LinkByName(%s): %v", routerDev, err)
	}
	peerLink, err := netlink.LinkByName(peerDev)
	if err != nil {
		t.Fatalf("LinkByName(%s): %v", peerDev, err)
	}
	if cidrV4 != "" {
		addr4, parseErr := netlink.ParseAddr(cidrV4)
		if parseErr != nil {
			t.Fatalf("ParseAddr(%s): %v", cidrV4, parseErr)
		}
		if addErr := netlink.AddrAdd(routerLink, addr4); addErr != nil {
			t.Fatalf("AddrAdd(%s, %s): %v", routerDev, cidrV4, addErr)
		}
	}
	if cidrV6 != "" {
		addr6, parseErr := netlink.ParseAddr(cidrV6)
		if parseErr != nil {
			t.Fatalf("ParseAddr(%s): %v", cidrV6, parseErr)
		}
		addr6.Flags = unix.IFA_F_NODAD
		if addErr := netlink.AddrAdd(routerLink, addr6); addErr != nil {
			t.Fatalf("AddrAdd(%s, %s): %v", routerDev, cidrV6, addErr)
		}
	}
	if err := netlink.LinkSetUp(routerLink); err != nil {
		t.Fatalf("LinkSetUp(%s): %v", routerDev, err)
	}
	if err := netlink.LinkSetUp(peerLink); err != nil {
		t.Fatalf("LinkSetUp(%s): %v", peerDev, err)
	}
	return peerLink.Attrs().Index
}

func openRawInjectSocket(t *testing.T) int {
	t.Helper()

	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("open AF_PACKET inject socket: %v", err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) }) //nolint:errcheck // test cleanup
	return fd
}

func injectRawFrame(t *testing.T, fd, peerIfindex int, etherType uint16, dstMAC net.HardwareAddr, frame []byte) {
	t.Helper()

	target := &unix.SockaddrLinklayer{
		Ifindex:  peerIfindex,
		Halen:    6,
		Protocol: fibHtons(etherType),
	}
	copy(target.Addr[:], dstMAC)
	if err := unix.Sendto(fd, frame, 0, target); err != nil {
		t.Fatalf("Sendto raw frame (ifindex=%d ether=0x%04x): %v", peerIfindex, etherType, err)
	}
}

func waitForTermCounter(t *testing.T, b *backend, tableName, chainName, termName string, want uint64) map[string]firewall.TermCounter {
	t.Helper()

	deadline := time.Now().Add(fibCounterWaitTimeout)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		ctrs := chainTermCounters(t, b, tableName, chainName)
		if ctrs[termName].Packets >= want {
			return ctrs
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("timed out waiting for %s/%s/%s packets >= %d (got %d)",
				tableName, chainName, termName, want, ctrs[termName].Packets)
		}
		<-ticker.C
	}
}

func buildIPv6UDPFrame(dstMAC, srcMAC net.HardwareAddr, src, dst netip.Addr, sport, dport uint16) []byte {
	payload := []byte("ze6\n")
	udpLen := fibUDPHeaderLen + len(payload)
	frame := make([]byte, fibEthHeaderLen+fibIPv6HeaderLen+udpLen)
	copy(frame[0:6], dstMAC)
	copy(frame[6:12], srcMAC)
	binary.BigEndian.PutUint16(frame[12:14], fibEtherTypeIPv6)

	ip := frame[fibEthHeaderLen : fibEthHeaderLen+fibIPv6HeaderLen]
	ip[0] = 0x60
	binary.BigEndian.PutUint16(ip[4:6], uint16(udpLen))
	ip[6] = unix.IPPROTO_UDP
	ip[7] = 64
	s16 := src.As16()
	d16 := dst.As16()
	copy(ip[8:24], s16[:])
	copy(ip[24:40], d16[:])

	udp := frame[fibEthHeaderLen+fibIPv6HeaderLen:]
	binary.BigEndian.PutUint16(udp[0:2], sport)
	binary.BigEndian.PutUint16(udp[2:4], dport)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen))
	copy(udp[fibUDPHeaderLen:], payload)

	pseudo := fibChecksumSum(fibChecksumSum(0, s16[:]), d16[:]) + unix.IPPROTO_UDP + uint32(udpLen)
	csum := fibChecksumFinish(pseudo, udp)
	if csum == 0 {
		csum = 0xffff
	}
	binary.BigEndian.PutUint16(udp[6:8], csum)
	return frame
}

func buildIPv4TCPFrame(dstMAC, srcMAC net.HardwareAddr, src, dst netip.Addr, sport, dport uint16, flags byte) []byte {
	frame := make([]byte, fibEthHeaderLen+fibIPv4HeaderLen+fibTCPHeaderLen)
	copy(frame[0:6], dstMAC)
	copy(frame[6:12], srcMAC)
	binary.BigEndian.PutUint16(frame[12:14], fibEtherTypeIPv4)

	ip := frame[fibEthHeaderLen : fibEthHeaderLen+fibIPv4HeaderLen]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], fibIPv4HeaderLen+fibTCPHeaderLen)
	binary.BigEndian.PutUint16(ip[6:8], 0x4000)
	ip[8] = 64
	ip[9] = unix.IPPROTO_TCP
	s4 := src.As4()
	d4 := dst.As4()
	copy(ip[12:16], s4[:])
	copy(ip[16:20], d4[:])
	binary.BigEndian.PutUint16(ip[10:12], fibChecksumFinish(0, ip))

	tcp := frame[fibEthHeaderLen+fibIPv4HeaderLen:]
	fillTCPHeader(tcp, sport, dport, flags)
	pseudo := fibChecksumSum(fibChecksumSum(0, s4[:]), d4[:]) + unix.IPPROTO_TCP + fibTCPHeaderLen
	binary.BigEndian.PutUint16(tcp[16:18], fibChecksumFinish(pseudo, tcp))
	return frame
}

func buildIPv6TCPFrame(dstMAC, srcMAC net.HardwareAddr, src, dst netip.Addr, sport, dport uint16, flags byte) []byte {
	frame := make([]byte, fibEthHeaderLen+fibIPv6HeaderLen+fibTCPHeaderLen)
	copy(frame[0:6], dstMAC)
	copy(frame[6:12], srcMAC)
	binary.BigEndian.PutUint16(frame[12:14], fibEtherTypeIPv6)

	ip := frame[fibEthHeaderLen : fibEthHeaderLen+fibIPv6HeaderLen]
	ip[0] = 0x60
	binary.BigEndian.PutUint16(ip[4:6], fibTCPHeaderLen)
	ip[6] = unix.IPPROTO_TCP
	ip[7] = 64
	s16 := src.As16()
	d16 := dst.As16()
	copy(ip[8:24], s16[:])
	copy(ip[24:40], d16[:])

	tcp := frame[fibEthHeaderLen+fibIPv6HeaderLen:]
	fillTCPHeader(tcp, sport, dport, flags)
	pseudo := fibChecksumSum(fibChecksumSum(0, s16[:]), d16[:]) + unix.IPPROTO_TCP + fibTCPHeaderLen
	binary.BigEndian.PutUint16(tcp[16:18], fibChecksumFinish(pseudo, tcp))
	return frame
}

func fillTCPHeader(tcp []byte, sport, dport uint16, flags byte) {
	binary.BigEndian.PutUint16(tcp[0:2], sport)
	binary.BigEndian.PutUint16(tcp[2:4], dport)
	binary.BigEndian.PutUint32(tcp[4:8], 0x5a450001)
	binary.BigEndian.PutUint32(tcp[8:12], 0x5a450002)
	tcp[12] = (fibTCPHeaderLen / 4) << 4
	tcp[13] = flags
	binary.BigEndian.PutUint16(tcp[14:16], 64240)
}

func fibChecksumSum(acc uint32, data []byte) uint32 {
	for i := 0; i+1 < len(data); i += 2 {
		acc += uint32(binary.BigEndian.Uint16(data[i : i+2]))
	}
	if len(data)%2 == 1 {
		acc += uint32(data[len(data)-1]) << 8
	}
	return acc
}

func fibChecksumFinish(acc uint32, data []byte) uint16 {
	acc = fibChecksumSum(acc, data)
	for acc>>16 != 0 {
		acc = acc&0xffff + acc>>16
	}
	return ^uint16(acc)
}

func fibHtons(v uint16) uint16 {
	return v<<8 | v>>8
}

func bindUDPListenerOn(t *testing.T, network, addr string) net.PacketConn {
	t.Helper()

	pc, err := new(net.ListenConfig).ListenPacket(t.Context(), network, addr)
	if err != nil {
		t.Fatalf("listen %s %s: %v", network, addr, err)
	}
	t.Cleanup(func() { pc.Close() }) //nolint:errcheck // test namespace cleanup
	return pc
}

func sendAndCheckUDPOn(t *testing.T, listener net.PacketConn, network, srcIP, dstAddr string, wait time.Duration) bool {
	t.Helper()

	dialer := net.Dialer{
		LocalAddr: &net.UDPAddr{IP: net.ParseIP(srcIP)},
	}
	conn, err := dialer.DialContext(t.Context(), network, dstAddr)
	if err != nil {
		t.Fatalf("dial %s %s -> %s: %v", network, srcIP, dstAddr, err)
	}
	defer conn.Close() //nolint:errcheck // test socket cleanup

	if _, err := conn.Write([]byte("ze-udp-probe")); err != nil {
		t.Fatalf("send %s %s -> %s: %v", network, srcIP, dstAddr, err)
	}
	if err := listener.SetReadDeadline(time.Now().Add(wait)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	buf := make([]byte, 64)
	_, _, err = listener.ReadFrom(buf)
	if err == nil {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	t.Fatalf("unexpected %s read error: %v", network, err)
	return false
}
