// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP

package testdeployment

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: VPP `show errors` RA rows for `ip6-icmp-input` are parsed and
// summed across worker threads, while missing or non-numeric rows fail.
// PREVENTS: a missing or garbled VPP counter reading as zero or silently
// summing unrelated error nodes.
func TestParseVPPRACount(t *testing.T) {
	const header = "   Count                  Node                              Reason               Severity\n"
	const single = header +
		"         2                arp-input            ARP replies sent                   info\n" +
		"         5              ip6-icmp-input         router advertisements received     info\n"
	got, err := parseVPPRACount(single)
	if err != nil {
		t.Fatalf("single-thread output failed: %v", err)
	}
	if got != 5 {
		t.Fatalf("single-thread count = %d, want 5", got)
	}

	const multiWorker = header +
		"         3              ip6-icmp-input         router advertisements received     info\n" +
		"         9              other-node             router advertisements received     info\n" +
		"         4              ip6-icmp-input         router advertisements received     info\n"
	got, err = parseVPPRACount(multiWorker)
	if err != nil {
		t.Fatalf("multi-worker output failed: %v", err)
	}
	if got != 7 {
		t.Fatalf("multi-worker count = %d, want 7", got)
	}

	const missingRow = header +
		"         2                arp-input            ARP replies sent                   info\n"
	if _, err := parseVPPRACount(missingRow); !errors.Is(err, errVPPRACountMissing) {
		t.Fatalf("missing row error = %v, want %v", err, errVPPRACountMissing)
	}

	for _, tc := range []struct {
		name   string
		output string
	}{
		{"empty output", ""},
		{"refused command", "unknown input `show errors'\n"},
		{"non-numeric count", header + "       abc              ip6-icmp-input         router advertisements received     info\n"},
		{"negative count", header + "        -1              ip6-icmp-input         router advertisements received     info\n"},
		{"truncated line", header + "         5 router advertisements received\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseVPPRACount(tc.output); err == nil {
				t.Fatalf("%s unexpectedly succeeded", tc.name)
			}
		})
	}
}

// VALIDATES: `/proc/net/snmp6` counters parse exact zero and positive values
// and reject missing keys, malformed rows, and non-numeric values.
// PREVENTS: a missing or corrupt snmp6 counter silently reading as zero.
func TestParseSNMP6Counter(t *testing.T) {
	const snmp6 = "Ip6InReceives                   \t123\n" +
		"Icmp6InRouterAdvertisements     \t0\n" +
		"Icmp6OutRouterAdvertisements    \t14\n"

	got, err := parseSNMP6Counter(snmp6, snmp6Icmp6InRAs)
	if err != nil {
		t.Fatalf("zero counter failed: %v", err)
	}
	if got != 0 {
		t.Fatalf("zero counter = %d, want 0", got)
	}

	got, err = parseSNMP6Counter(snmp6, snmp6Icmp6OutRAs)
	if err != nil {
		t.Fatalf("positive counter failed: %v", err)
	}
	if got != 14 {
		t.Fatalf("positive counter = %d, want 14", got)
	}

	for _, tc := range []struct {
		name   string
		output string
		key    string
	}{
		{"missing key", snmp6, "Icmp6InRouterSolicits"},
		{"empty key", snmp6, ""},
		{"empty output", "", snmp6Icmp6InRAs},
		{"non-numeric value", "Icmp6InRouterAdvertisements\tabc\n", snmp6Icmp6InRAs},
		{"negative value", "Icmp6InRouterAdvertisements\t-2\n", snmp6Icmp6InRAs},
		{"missing value", "Icmp6InRouterAdvertisements\n", snmp6Icmp6InRAs},
		{"extra token", "Icmp6InRouterAdvertisements 1 2\n", snmp6Icmp6InRAs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseSNMP6Counter(tc.output, tc.key); err == nil {
				t.Fatalf("%s unexpectedly succeeded", tc.name)
			}
		})
	}
}

// VALIDATES: VPP `show interface <ifName>` rx packet counts are parsed for the
// named interface on either the interface row or continuation lines, while
// missing interfaces, missing rx counters, and non-numeric values fail.
// PREVENTS: reading another interface's counter or accepting missing rx rows.
func TestParseVPPInterfaceRxPackets(t *testing.T) {
	const header = "              Name               Idx    State  MTU (L3/IP4/IP6/MPLS)     Counter          Count\n"
	const sameLine = header +
		"tap2.100                          4      up           0/0/0/0       rx packets                    12\n" +
		"                                                                    rx bytes                    1032\n" +
		"                                                                    ip6                           12\n"
	got, err := parseVPPInterfaceRxPackets(sameLine, bgpVLANVPP)
	if err != nil {
		t.Fatalf("same-line output failed: %v", err)
	}
	if got != 12 {
		t.Fatalf("same-line rx packets = %d, want 12", got)
	}

	const continuationLine = header +
		"tap2                              1      up          9000/0/0/0     rx packets                    50\n" +
		"tap2.100                          4      up           0/0/0/0       tx packets                     2\n" +
		"                                                                    rx packets                     7\n"
	got, err = parseVPPInterfaceRxPackets(continuationLine, bgpVLANVPP)
	if err != nil {
		t.Fatalf("continuation-line output failed: %v", err)
	}
	if got != 7 {
		t.Fatalf("continuation-line rx packets = %d, want 7", got)
	}

	const noRxYet = header +
		"tap2                              1      up          9000/0/0/0     rx packets                    50\n" +
		"tap2.100                          4      up           0/0/0/0\n"
	if _, err := parseVPPInterfaceRxPackets(noRxYet, bgpVLANVPP); !errors.Is(err, errVPPRxPacketsMissing) {
		t.Fatalf("missing rx line error = %v, want %v", err, errVPPRxPacketsMissing)
	}

	for _, tc := range []struct {
		name   string
		output string
		ifName string
	}{
		{"empty output", "", bgpVLANVPP},
		{"empty interface name", sameLine, ""},
		{"missing interface", sameLine, "tap2.200"},
		{"non-numeric count", header + "tap2.100 4 up 0/0/0/0 rx packets nope\n", bgpVLANVPP},
		{"negative count", header + "tap2.100 4 up 0/0/0/0 rx packets -4\n", bgpVLANVPP},
		{"missing count", header + "tap2.100 4 up 0/0/0/0 rx packets\n", bgpVLANVPP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseVPPInterfaceRxPackets(tc.output, tc.ifName); err == nil {
				t.Fatalf("%s unexpectedly succeeded", tc.name)
			}
		})
	}
}

// VALIDATES: global IPv6 addresses inside an advertised prefix are matched,
// while static addresses outside the prefix, IPv4 addresses, link-local
// addresses, and empty links are ignored.
// PREVENTS: confusing a configured static address or link-local address for a
// learned SLAAC address.
func TestLinuxLinkAddrInPrefix(t *testing.T) {
	prefixA1 := netip.MustParsePrefix(bgpSLAACPrefixPort)
	prefixA3 := netip.MustParsePrefix(bgpSLAACPrefixCtl)

	links, err := decodeLinuxLinks(`[
		{"ifindex":1,"ifname":"empty0","addr_info":[]},
		{"ifindex":2,"ifname":"port0","addr_info":[
			{"local":"198.18.77.1","prefixlen":24,"scope":"global"},
			{"local":"2001:db8:77::1","prefixlen":64,"scope":"global"},
			{"local":"fe80::1","prefixlen":64,"scope":"link"}
		]},
		{"ifindex":3,"ifname":"ctl1","addr_info":[
			{"local":"fe80::200:ff:fe00:1","prefixlen":64,"scope":"link"},
			{"local":"2001:db8:a3::200:ff:fe00:1","prefixlen":64,"scope":"global"}
		]}
	]`)
	if err != nil {
		t.Fatal(err)
	}

	if addr, ok := linuxLinkAddrInPrefix(links["empty0"], prefixA1); ok {
		t.Fatalf("empty link matched %q", addr)
	}
	if addr, ok := linuxLinkAddrInPrefix(links["port0"], prefixA1); ok {
		t.Fatalf("static-only link matched %q", addr)
	}
	linkLocalPrefix := netip.MustParsePrefix("fe80::/64")
	if addr, ok := linuxLinkAddrInPrefix(links["port0"], linkLocalPrefix); ok {
		t.Fatalf("link-local address matched %q", addr)
	}
	addr, ok := linuxLinkAddrInPrefix(links["ctl1"], prefixA3)
	if !ok {
		t.Fatal("global SLAAC address in advertised prefix did not match")
	}
	if addr != "2001:db8:a3::200:ff:fe00:1/64" {
		t.Fatalf("matched %q, want 2001:db8:a3::200:ff:fe00:1/64", addr)
	}
}

// VALIDATES: `ZE_VPP_IFACE_SCENARIO=vpp-slaac-tap` selects only `vpp-slaac-tap`
// and carries the four distinct SLAAC prefix advertisements for FRR.
// PREVENTS: an unregistered scenario name or missing FRR RA interface stanza.
func TestVPPIfaceSelectionIncludesSLAACTap(t *testing.T) {
	selected, err := selectVPPIfaceScenarios("vpp-slaac-tap")
	if err != nil {
		t.Fatal(err)
	}
	if len(selected.shared) != 0 {
		t.Fatalf("selected %d shared scenarios, want 0", len(selected.shared))
	}
	if len(selected.standalone) != 0 {
		t.Fatalf("selected %d standalone scenarios, want 0", len(selected.standalone))
	}
	if len(selected.bgp) != 1 {
		t.Fatalf("selected %d BGP scenarios, want 1", len(selected.bgp))
	}
	one := selected.bgp[0]
	if one.feature != "vpp-slaac-tap" {
		t.Fatalf("selected %q, want vpp-slaac-tap", one.feature)
	}
	for _, want := range []string{
		"interface cable0\n",
		"interface cable0.100\n",
		"interface ctl0\n",
		"interface ctl0.100\n",
		"ipv6 nd prefix " + bgpSLAACPrefixPort,
		"ipv6 nd prefix " + bgpSLAACPrefixVLAN,
		"ipv6 nd prefix " + bgpSLAACPrefixCtl,
		"ipv6 nd prefix " + bgpSLAACPrefixCtlVLAN,
	} {
		if !strings.Contains(one.frr, want) {
			t.Errorf("vpp-slaac-tap FRR config lacks %q", want)
		}
	}
}
