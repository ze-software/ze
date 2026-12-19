package cmd

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func TestFormatTablesEmpty(t *testing.T) {
	got := FormatTables(nil)
	if got != "No firewall tables configured." {
		t.Errorf("got %q, want empty message", got)
	}
}

func TestFormatTablesWithChain(t *testing.T) {
	tables := []firewall.Table{{
		Name:   "ze_wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:     "input",
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     firewall.HookInput,
			Priority: 0,
			Policy:   firewall.PolicyDrop,
			Terms: []firewall.Term{{
				Name:    "allow-ssh",
				Matches: []firewall.Match{firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 22, Hi: 22}}}},
				Actions: []firewall.Action{firewall.Accept{}},
			}},
		}},
	}}
	got := FormatTables(tables)
	if !strings.Contains(got, "table inet wan") {
		t.Errorf("missing table header in output:\n%s", got)
	}
	if !strings.Contains(got, "chain input") {
		t.Errorf("missing chain in output:\n%s", got)
	}
	if !strings.Contains(got, "when {") || !strings.Contains(got, "then {") {
		t.Errorf("missing when/then blocks in output:\n%s", got)
	}
	if !strings.Contains(got, "destination port 22") {
		t.Errorf("missing match in output:\n%s", got)
	}
	if !strings.Contains(got, "accept") {
		t.Errorf("missing action in output:\n%s", got)
	}
	if !strings.Contains(got, "policy drop") {
		t.Errorf("missing policy in output:\n%s", got)
	}
}

func TestFormatMatchTypes(t *testing.T) {
	tests := []struct {
		name string
		m    firewall.Match
		want string
	}{
		{"source addr", firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}, "source address 10.0.0.0/8"},
		{"dest port", firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}}, "destination port 443"},
		{"port range", firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 90}}}, "destination port 80-90"},
		{"port list", firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 5060, Hi: 5061}, {Lo: 16384, Hi: 32767}}}, "destination port 5060-5061, 16384-32767"},
		{"protocol", firewall.MatchProtocol{Protocol: "tcp"}, "protocol tcp"},
		{"connstate", firewall.MatchConnState{States: firewall.ConnStateEstablished | firewall.ConnStateRelated}, "connection state established,related"},
		{"mark", firewall.MatchMark{Value: 0x10, Mask: 0xFF}, "mark 0x10/0xff"},
		{"set ref src addr", firewall.MatchInSet{SetName: "blocked", MatchField: firewall.SetFieldSourceAddr}, "source address @blocked"},
		{"set ref dst addr", firewall.MatchInSet{SetName: "peers", MatchField: firewall.SetFieldDestAddr}, "destination address @peers"},
		{"set ref src port", firewall.MatchInSet{SetName: "voip", MatchField: firewall.SetFieldSourcePort}, "source port @voip"},
		{"set ref dst port", firewall.MatchInSet{SetName: "web", MatchField: firewall.SetFieldDestPort}, "destination port @web"},
		{"set ref in iface", firewall.MatchInSet{SetName: "lan-ifs", MatchField: firewall.SetFieldInputIface}, "input interface @lan-ifs"},
		{"set ref out iface", firewall.MatchInSet{SetName: "wan-ifs", MatchField: firewall.SetFieldOutputIface}, "output interface @wan-ifs"},
		{"set ref src-dst pair", firewall.MatchInSet{SetName: "pg2v4_pairs", MatchField: firewall.SetFieldSrcDstAddr}, "source-destination address @pg2v4_pairs"},
		{"set ref src-dst pair inv", firewall.MatchInSet{SetName: "pg2v4_pairs", MatchField: firewall.SetFieldSrcDstAddr, Invert: true}, "source-destination address != @pg2v4_pairs"},
		{"hop limit", firewall.MatchHopLimit{Value: 255}, "hop limit 255"},
		{"icmp type", firewall.MatchICMPType{Type: 8}, "icmp type 8"},
		{"icmpv6 type", firewall.MatchICMPv6Type{Type: 128}, "icmpv6 type 128"},
		{"input iface exact", firewall.MatchInputInterface{Name: "eth0"}, "input interface eth0"},
		{"link-layer unicast", firewall.MatchUnicast{}, "link-layer unicast"},
		{"input iface wildcard", firewall.MatchInputInterface{Name: "l2tp", Wildcard: true}, "input interface l2tp*"},
		{"output iface wildcard", firewall.MatchOutputInterface{Name: "veth", Wildcard: true}, "output interface veth*"},
		{"tcp flags syn", firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN, Mask: firewall.TCPFlagSYN}, "tcp flags syn"},
		{"tcp flags syn,ack", firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN | firewall.TCPFlagACK, Mask: firewall.TCPFlagSYN | firewall.TCPFlagACK}, "tcp flags syn,ack"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatMatch(tt.m)
			if got != tt.want {
				t.Errorf("formatMatch = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatActionTypes(t *testing.T) {
	tests := []struct {
		name string
		a    firewall.Action
		want string
	}{
		{"accept", firewall.Accept{}, "accept"},
		{"drop", firewall.Drop{}, "drop"},
		{"reject", firewall.Reject{Type: "icmp"}, "reject with icmp"},
		{"jump", firewall.Jump{Target: "helper"}, "jump helper"},
		{"counter", firewall.Counter{Name: "my-ctr"}, "counter my-ctr"},
		{"limit packets", firewall.Limit{Rate: 10, Unit: "second", Burst: 5, Dimension: firewall.RateDimensionPackets}, "limit rate 10/second burst 5"},
		{"limit bytes 1M", firewall.Limit{Rate: 1024 * 1024, Unit: "second", Burst: 5, Dimension: firewall.RateDimensionBytes}, "limit rate 1mbytes/second burst 5"},
		{"limit bytes 500K", firewall.Limit{Rate: 500 * 1024, Unit: "minute", Burst: 0, Dimension: firewall.RateDimensionBytes}, "limit rate 500kbytes/minute burst 0"},
		{"limit bytes bare", firewall.Limit{Rate: 12345, Unit: "second", Burst: 0, Dimension: firewall.RateDimensionBytes}, "limit rate 12345bytes/second burst 0"},
		// An inverted limiter matches the packets ABOVE the rate, which is the
		// opposite set. Rendering it like the plain form would show an operator
		// a rule that accepts the traffic it drops. copp writes it for
		// over-limit-policy drop.
		{"limit packets, inverted", firewall.Limit{Rate: 100, Unit: "second", Burst: 20, Over: true, Dimension: firewall.RateDimensionPackets}, "limit rate over 100/second burst 20"},
		{"limit bytes, inverted", firewall.Limit{Rate: 1024 * 1024, Unit: "second", Burst: 5, Over: true, Dimension: firewall.RateDimensionBytes}, "limit rate over 1mbytes/second burst 5"},
		{"mark set", firewall.SetMark{Value: 0x10}, "mark set 0x10"},
		{"connmark set", firewall.SetConnMark{Value: 0x20, Mask: 0xFF}, "connection-mark set 0x20"},
		{"dscp set", firewall.SetDSCP{Value: 46}, "dscp set 46"},
		{"tcp-mss set", firewall.SetTCPMSS{Size: 1400}, "tcp-mss set 1400"},
		{"tcp-mss clamp to pmtu", firewall.ClampTCPMSSToPMTU{}, "tcp-mss set rt mtu"},
		{"redirect port", firewall.Redirect{Port: 8080}, "redirect to 8080"},
		{"redirect bare", firewall.Redirect{}, "redirect"},
		{"masquerade", firewall.Masquerade{}, "masquerade"},
		{"masquerade ports", firewall.Masquerade{Port: 1024, PortEnd: 65535}, "masquerade port-range 1024-65535"},
		{"masquerade single port", firewall.Masquerade{Port: 8080}, "masquerade port-range 8080"},
		{"masquerade random", firewall.Masquerade{Flags: firewall.MasqFlagRandom}, "masquerade random"},
		{"masquerade random full", firewall.Masquerade{Flags: firewall.MasqFlagFullyRandom}, "masquerade random full"},
		{"masquerade persistent", firewall.Masquerade{Flags: firewall.MasqFlagPersistent}, "masquerade persistent"},
		{"masquerade random+persistent", firewall.Masquerade{Flags: firewall.MasqFlagRandom | firewall.MasqFlagPersistent}, "masquerade random persistent"},
		{"snat single", firewall.SNAT{Address: netip.MustParseAddr("10.0.0.1")}, "snat to 10.0.0.1"},
		{"snat single + port", firewall.SNAT{Address: netip.MustParseAddr("10.0.0.1"), Port: 80}, "snat to 10.0.0.1:80"},
		{"snat range", firewall.SNAT{Address: netip.MustParseAddr("10.0.0.1"), AddressEnd: netip.MustParseAddr("10.0.0.10")}, "snat to 10.0.0.1-10.0.0.10"},
		{"snat range + port", firewall.SNAT{Address: netip.MustParseAddr("10.0.0.1"), AddressEnd: netip.MustParseAddr("10.0.0.10"), Port: 80}, "snat to 10.0.0.1-10.0.0.10:80"},
		{"dnat range + port range", firewall.DNAT{Address: netip.MustParseAddr("10.0.0.1"), AddressEnd: netip.MustParseAddr("10.0.0.10"), Port: 1024, PortEnd: 2048}, "dnat to 10.0.0.1-10.0.0.10:1024-2048"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatAction(tt.a)
			if got != tt.want {
				t.Errorf("formatAction = %q, want %q", got, tt.want)
			}
		})
	}
}

// VALIDATES: gap-6 -- formatSet renders per-element entries with their
// optional timeout. Elements with Timeout=0 render without the braces;
// elements with Timeout>0 render as `element <value> { timeout N; }`
// so `show firewall` round-trips the shape the operator wrote.
// PREVENTS: a non-zero timeout silently disappearing from `show` output.
func TestFormatSetElementsTimeout(t *testing.T) {
	set := &firewall.Set{
		Name: "blocked",
		Type: firewall.SetTypeIPv4,
		Elements: []firewall.SetElement{
			{Value: "10.0.0.1", Timeout: 3600},
			{Value: "10.0.0.2"},
		},
	}
	var b textbuf.Buffer
	formatSet(&b, set)
	out := b.String()
	if !strings.Contains(out, "element 10.0.0.1 { timeout 3600; }") {
		t.Errorf("missing 10.0.0.1 with timeout in:\n%s", out)
	}
	if !strings.Contains(out, "element 10.0.0.2;") {
		t.Errorf("missing 10.0.0.2 bare in:\n%s", out)
	}
}

func TestFormatCountersEmpty(t *testing.T) {
	got := FormatCounters(nil)
	if got != "No counters." {
		t.Errorf("got %q, want empty message", got)
	}
}

func TestFormatCounters(t *testing.T) {
	counters := []firewall.ChainCounters{{
		Chain: "input",
		Terms: []firewall.TermCounter{
			{Name: "allow-ssh", Packets: 42, Bytes: 1234},
		},
	}}
	got := FormatCounters(counters)
	if !strings.Contains(got, "chain input") {
		t.Errorf("missing chain header:\n%s", got)
	}
	if !strings.Contains(got, "allow-ssh") {
		t.Errorf("missing term name:\n%s", got)
	}
	if !strings.Contains(got, "packets 42") {
		t.Errorf("missing packet count:\n%s", got)
	}
}

func TestStripPrefix(t *testing.T) {
	if got := StripPrefix("ze_wan"); got != "wan" {
		t.Errorf("StripPrefix = %q, want %q", got, "wan")
	}
	if got := StripPrefix("other"); got != "other" {
		t.Errorf("StripPrefix = %q, want %q", got, "other")
	}
}

// VALIDATES: AC-1 -- formatMatch, matchTypeName, formatAction, and FormatTables
// render MatchSocketTransparent and TProxy (port-only, IPv4, and bracketed IPv6).
// PREVENTS: show firewall printing <firewall.Match> or <unknown action> for
// socket-transparent and tproxy rules.
func TestFormatTProxyAndSocketTransparent(t *testing.T) {
	const wantSocketTransparent = "socket-transparent"
	if got := formatMatch(firewall.MatchSocketTransparent{}); got != wantSocketTransparent {
		t.Errorf("formatMatch(MatchSocketTransparent) = %q, want %q", got, wantSocketTransparent)
	}
	const wantSocketTransparentType = "firewall.MatchSocketTransparent"
	if got := matchTypeName(firewall.MatchSocketTransparent{}); got != wantSocketTransparentType {
		t.Errorf("matchTypeName(MatchSocketTransparent) = %q, want %q", got, wantSocketTransparentType)
	}

	actionCases := []struct {
		name   string
		action firewall.TProxy
		want   string
	}{
		{
			name:   "port only",
			action: firewall.TProxy{Port: 12345},
			want:   "tproxy to :12345",
		},
		{
			name:   "ipv4 address and port",
			action: firewall.TProxy{Address: netip.MustParseAddr("127.0.0.1"), Port: 12345},
			want:   "tproxy to 127.0.0.1:12345",
		},
		{
			name:   "ipv6 address and port",
			action: firewall.TProxy{Address: netip.MustParseAddr("::1"), Port: 12345},
			want:   "tproxy to [::1]:12345",
		},
	}
	for _, tc := range actionCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatAction(tc.action); got != tc.want {
				t.Errorf("formatAction(%+v) = %q, want %q", tc.action, got, tc.want)
			}
		})
	}

	tables := []firewall.Table{{
		Name:   "ze_intercept",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:     "prerouting",
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     firewall.HookPrerouting,
			Priority: -150,
			Policy:   firewall.PolicyAccept,
			Terms: []firewall.Term{
				{
					Name:    "existing",
					Matches: []firewall.Match{firewall.MatchProtocol{Protocol: "tcp"}, firewall.MatchSocketTransparent{}},
					Actions: []firewall.Action{firewall.SetMark{Value: 0x1, Mask: 0xFFFFFFFF}, firewall.Accept{}},
				},
				{
					Name:    "redirect-to-proxy",
					Matches: []firewall.Match{firewall.MatchProtocol{Protocol: "tcp"}, firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}}},
					Actions: []firewall.Action{firewall.TProxy{Port: 12345}, firewall.SetMark{Value: 0x1, Mask: 0xFFFFFFFF}, firewall.Accept{}},
				},
			},
		}},
	}}
	out := FormatTables(tables)
	if !strings.Contains(out, "socket-transparent;") {
		t.Errorf("FormatTables missing socket-transparent:\n%s", out)
	}
	if !strings.Contains(out, "tproxy to :12345;") {
		t.Errorf("FormatTables missing tproxy to :12345:\n%s", out)
	}
}

// VALIDATES: spec-tproxy-intercept-3 -- formatSet renders correlated
// PairElements as `element <src> . <dst>;`.
// PREVENTS: static pair sets rendering empty in `ze firewall show`.
func TestFormatSetPairElements(t *testing.T) {
	set := &firewall.Set{
		Name: "pg2v4_pairs",
		Type: firewall.SetTypeIPv4Pair,
		PairElements: []firewall.SetElementPair{
			{Src: netip.MustParsePrefix("192.0.2.0/24"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
		},
	}
	var b textbuf.Buffer
	formatSet(&b, set)
	out := b.String()
	if !strings.Contains(out, "element 192.0.2.0/24 . 198.51.100.0/24;") {
		t.Errorf("formatSet missing pair element in:\n%s", out)
	}
}

// VALIDATES: AC-1, AC-4 -- formatMatch and matchTypeName render MatchFIBType
// (single/multi-type, saddr/daddr, normal/inverted) and render MatchTCPFlags
// with its mask (<flags>, <flags>/<mask>, none/<mask>).
// PREVENTS: show firewall dropping the TCP flag mask or printing empty flags
// for none/<mask> or <firewall.Match> for MatchFIBType.
func TestFormatFIBAndMaskedTCPFlags(t *testing.T) {
	if got := matchTypeName(firewall.MatchFIBType{}); got != "firewall.MatchFIBType" {
		t.Errorf("matchTypeName(MatchFIBType) = %q, want firewall.MatchFIBType", got)
	}

	cases := []struct {
		name string
		m    firewall.Match
		want string
	}{
		{
			name: "fib saddr single",
			m:    firewall.MatchFIBType{Side: firewall.FIBSideSrc, Types: firewall.FIBTypeLocal},
			want: "fib saddr type local",
		},
		{
			name: "fib daddr multi inverted",
			m:    firewall.MatchFIBType{Side: firewall.FIBSideDst, Types: firewall.FIBTypeLocal | firewall.FIBTypeUnicast, Invert: true},
			want: "fib daddr type != { local, unicast }",
		},
		{
			name: "fib daddr single inverted",
			m:    firewall.MatchFIBType{Side: firewall.FIBSideDst, Types: firewall.FIBTypeLocal, Invert: true},
			want: "fib daddr type != local",
		},
		{
			name: "fib saddr discard types",
			m:    firewall.MatchFIBType{Side: firewall.FIBSideSrc, Types: firewall.FIBTypeBlackhole | firewall.FIBTypeUnreachable | firewall.FIBTypeProhibit},
			want: "fib saddr type { blackhole, unreachable, prohibit }",
		},
		{
			name: "tcp flags mask zero shorthand",
			m:    firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN, Mask: 0},
			want: "tcp flags syn",
		},
		{
			name: "tcp flags masked syn/syn,rst",
			m:    firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN, Mask: firewall.TCPFlagSYN | firewall.TCPFlagRST},
			want: "tcp flags syn/syn,rst",
		},
		{
			name: "tcp flags none/syn,rst",
			m:    firewall.MatchTCPFlags{Flags: 0, Mask: firewall.TCPFlagSYN | firewall.TCPFlagRST},
			want: "tcp flags none/syn,rst",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatMatch(tc.m); got != tc.want {
				t.Errorf("formatMatch = %q, want %q", got, tc.want)
			}
		})
	}
}
