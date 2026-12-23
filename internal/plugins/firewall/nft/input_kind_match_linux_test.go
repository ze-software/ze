//go:build linux

// Design: docs/architecture/firewall/README.md -- lowering of the match on the kind of the input device

package firewallnft

import (
	"net"
	"reflect"
	"testing"

	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: spec-vrf-3-linux-instances AC-5 -- the kernel form of the match is
// `meta iifkind`: key 26 of the kernel header, and the kind padded to 16 bytes.
// PREVENTS: a compare of the kind alone, which would take every kind that starts so,
// and an empty kind that matches nothing without a word.
func TestInputKindMatchReaders(t *testing.T) {
	got, err := lowerMatch(nil, firewall.MatchInputInterfaceKind{Kind: "vrf"})
	if err != nil {
		t.Fatal(err)
	}
	want := []expr.Any{
		&expr.Meta{Key: 26, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte("vrf\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lowered match = %#v, want %#v", got, want)
	}
	if _, err := lowerMatch(nil, firewall.MatchInputInterfaceKind{}); err == nil {
		t.Error("an empty kind is lowered")
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-5 -- the kernel takes the rule, the rule
// counts the packets of a device of that kind only, and the read back has every term,
// so the drift check compares equal.
// Method: a veth pair in a namespace, a broadcast that arrives on it, and packets over
// the loopback, which has no kind. The rule for the kind dummy is the negative control.
// PREVENTS: a wrong key number, which the kernel refuses or reads as another field.
func TestNftIntegrationInputInterfaceKind(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const table, chain, packets = "ze_fw_iifkind", "arrival", 4
	withNftNetNS(t, func() {
		loopbackUp(t)
		attrs := netlink.NewLinkAttrs()
		attrs.Name = "zekind0"
		if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: attrs, PeerName: "zekind1"}); err != nil {
			t.Fatalf("create the veth pair: %v", err)
		}
		for _, name := range []string{"zekind0", "zekind1"} {
			link, err := netlink.LinkByName(name)
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			if err := netlink.LinkSetUp(link); err != nil {
				t.Fatalf("bring %s up: %v", name, err)
			}
			if name != "zekind0" {
				continue
			}
			addr, err := netlink.ParseAddr("192.0.2.1/24")
			if err != nil {
				t.Fatal(err)
			}
			if err := netlink.AddrAdd(link, addr); err != nil {
				t.Fatalf("add an address to %s: %v", name, err)
			}
		}

		term := func(name string, matches ...firewall.Match) firewall.Term {
			return firewall.Term{Name: name, Matches: matches, Actions: []firewall.Action{firewall.Accept{}}}
		}
		b := newNftIntegrationBackend(t)
		if err := b.Apply([]firewall.Table{{
			Name: table, Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{
				Name: chain, IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookPrerouting, Policy: firewall.PolicyAccept,
				Terms: []firewall.Term{
					term("kind-dummy", firewall.MatchInputInterfaceKind{Kind: "dummy"}),
					term("kind-veth", firewall.MatchInputInterfaceKind{Kind: "veth"}),
					term("rest"),
				},
			}},
		}}); err != nil {
			t.Fatalf("apply: %v", err)
		}

		conn, err := new(net.Dialer).DialContext(t.Context(), "udp4", "192.0.2.255:9")
		if err != nil {
			t.Fatalf("dial the broadcast address: %v", err)
		}
		defer conn.Close() //nolint:errcheck // the namespace goes away with the test
		for i := range packets {
			if _, err := conn.Write([]byte("ze-kind-probe")); err != nil {
				t.Fatalf("send packet %d: %v", i, err)
			}
		}
		sendLoopbackPackets(t, packets)

		counters := chainTermCounters(t, b, table, chain)
		if got := counters["kind-veth"].Packets; got < packets {
			t.Errorf("the rule for the kind veth counted %d packets, want at least %d", got, packets)
		}
		if got := counters["kind-dummy"].Packets; got != 0 {
			t.Errorf("the rule for the kind dummy counted %d packets, want 0", got)
		}
		if got := counters["rest"].Packets; got < packets {
			t.Errorf("the last rule counted %d packets, want at least the %d of the loopback, which has no kind", got, packets)
		}

		tables, err := b.ListTables()
		if err != nil {
			t.Fatalf("read back: %v", err)
		}
		for i := range tables {
			if tables[i].Name == table {
				if len(tables[i].Chains) != 1 || len(tables[i].Chains[0].Terms) != 3 {
					t.Errorf("read back %+v, want one chain with three terms", tables[i])
				}
				return
			}
		}
		t.Errorf("table %q is not in the read back", table)
	})
}
