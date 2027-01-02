// Design: docs/architecture/firewall/README.md -- the device of each interface that a table names
// Related: backend_linux.go -- applyTable and applyTableInPlace, which write a table on its devices
// Related: network_instance_integration_linux_test.go -- the namespaces and the senders

//go:build linux

package firewallnft

import (
	"maps"
	"net"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: a table with a dynamic set is written in place on the devices of its interfaces. A
// rule that learns senders on uplink follows uplink from one device to another and back, and
// what it learned before stays.
// PREVENTS: a card that changes and a rule in such a table that names uplink or the old card,
// and learned senders that are lost with each change.
func TestNewDeviceKeepsLearnedEntries(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loopbackUp(t)
	groups := policygroup.FromSection(map[string]any{"address-group": map[string]any{
		"recent": map[string]any{"dynamic": map[string]any{"family": "ipv4", "timeout": 60, "size": 8}},
	}})
	const cfg = `{"firewall":{"table":{"bound":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"accept","term":{` +
		`"learn":{"when":{"input-interface":"uplink","protocol":"udp","destination-port":"24801"},` +
		`"then":{"add-to-group":{"group":"@recent","field":"source"},"accept":""}}}}}}}}}`
	b := newNftIntegrationBackend(t)
	listener := bindUDPListener(t, "127.0.0.1:24801")

	// Linux calls the device of these packets lo. No device has the name zecard9.
	for _, step := range []struct {
		device, sender string
		learned        []string
	}{
		{"lo", "127.0.0.2", []string{"127.0.0.2"}},
		{"zecard9", "127.0.0.3", []string{"127.0.0.2"}},
		{"lo", "127.0.0.4", []string{"127.0.0.2", "127.0.0.4"}},
	} {
		tables := parseAndValidateDynamic(t, cfg, groups)
		if len(tables) != 1 {
			t.Fatalf("the configuration makes %d tables, want 1", len(tables))
		}
		tables[0].Binding = map[string]firewall.BoundDevice{"uplink": {Name: step.device}}
		if err := b.Apply(tables); err != nil {
			t.Fatalf("apply with uplink on %s: %v", step.device, err)
		}
		if !sendAndCheckUDP(t, listener, step.sender, "127.0.0.1:24801", 500*time.Millisecond) {
			t.Fatalf("the packet of %s did not arrive", step.sender)
		}
		held := slices.Sorted(maps.Keys(dynamicSetElemMap(t, b, "ze_bound", firewall.FamilyInet, "pg4_recent")))
		if !slices.Equal(held, step.learned) {
			t.Errorf("with uplink on %s the set holds %v, want %v", step.device, held, step.learned)
		}
	}
}

// VALIDATES: AC-2 on the kernel and the absent card of AC-3. uplink is the card that Linux
// calls zecard0, lan is zecard1 in the network instance red, and uplink.100 is a VLAN of the
// first. Each form of a rule counts the packets of its card. printer is absent, and no rule on
// it counts a packet of the card that Linux calls printer, nor one that the router sends. A
// second name of a card, an absent card and a device that is gone do not spoil a set or a
// flowtable.
// PREVENTS: a rule for a name that no device has, and a rule on a missing card that takes
// another card or what the router sends.
//
// The kernel decides here and no expression is compared. The counters of the rules on uplink
// are the control for those that stay at zero.
func TestBoundNamesReachTheKernelRule(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		loopbackUp(t)
		red := vrftest.AddDevice(t, "red", 1001, "")
		enableNetnsForwardingAndVRF(t)
		peerUplink := newPeerNetNSWithVeth(t, "up", "zecard0", "zpeer0", "10.10.0.1/24", "10.10.0.2/24", "10.10.0.1", nil)
		peerLan := newPeerNetNSWithVeth(t, "lan", "zecard1", "zpeer1", "10.20.0.1/24", "10.20.0.2/24", "10.20.0.1", red)
		peerPrinter := newPeerNetNSWithVeth(t, "prn", "printer", "zpeer2", "10.30.0.1/24", "10.30.0.2/24", "10.30.0.1", nil)
		vlanAttrs := netlink.NewLinkAttrs()
		card, err := netlink.LinkByName("zecard0")
		if err != nil {
			t.Fatalf("read zecard0: %v", err)
		}
		vlanAttrs.Name, vlanAttrs.ParentIndex = "zecard0.100", card.Attrs().Index
		if err := netlink.LinkAdd(&netlink.Vlan{LinkAttrs: vlanAttrs, VlanId: 100}); err != nil {
			t.Fatalf("create zecard0.100: %v", err)
		}
		vlan, err := netlink.LinkByName("zecard0.100")
		if err != nil {
			t.Fatalf("read zecard0.100: %v", err)
		}
		if err := netlink.LinkSetUp(vlan); err != nil {
			t.Fatalf("set zecard0.100 up: %v", err)
		}
		vrftest.AddAddress(t, vlan, "10.40.0.1/24")

		const port = 24201
		startUDPSinkInCurrentNS(t, net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
		startUDPSinkInNS(t, peerUplink, net.JoinHostPort("10.10.0.2", strconv.Itoa(port)))
		startUDPSinkInNS(t, peerPrinter, net.JoinHostPort("10.30.0.2", strconv.Itoa(port)))

		term := func(name string, matches ...firewall.Match) firewall.Term {
			matches = append(matches, firewall.MatchProtocol{Protocol: "udp"},
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: port, Hi: port}}})
			return firewall.Term{Name: name, Matches: matches, Actions: []firewall.Action{firewall.SetMark{Value: 1, Mask: 1}}}
		}
		in := func(name string) firewall.Match { return firewall.MatchInputInterface{Name: name} }
		out := func(name string) firewall.Match { return firewall.MatchOutputInterface{Name: name} }
		inSet := firewall.MatchInSet{SetName: "pgi_lan", MatchField: firewall.SetFieldInputIface}
		chain := func(name string, hook firewall.ChainHook, terms ...firewall.Term) firewall.Chain {
			return firewall.Chain{Name: name, IsBase: true, Type: firewall.ChainFilter, Hook: hook, Policy: firewall.PolicyAccept, Terms: terms}
		}
		masquerade := term("masquerade-uplink", out("uplink"))
		masquerade.Actions = []firewall.Action{firewall.Masquerade{}}
		tables := []firewall.Table{{
			Name: "ze_bound", Family: firewall.FamilyInet, ConfiguredNames: true,
			Binding: map[string]firewall.BoundDevice{
				"uplink":     {Name: "zecard0", Index: card.Attrs().Index},
				"wan":        {Name: "zecard0", Index: card.Attrs().Index},
				"uplink.100": {Name: "zecard0.100"},
				"lan":        {Name: "zecard1"},
				"isp":        {Name: "isp", Index: 9999, Gone: true},
				"printer":    {},
			},
			Topology: &firewall.NetworkTopology{Instances: []firewall.NetworkInstanceTopology{
				{Name: "red", TableID: 1001, Members: []string{"lan", "printer"}},
			}},
			Sets: []firewall.Set{{Name: "pgi_lan", Type: firewall.SetTypeIfname,
				Elements: []firewall.SetElement{{Value: "printer"}, {Value: "uplink"}, {Value: "wan"}}}},
			Flowtables: []firewall.Flowtable{{Name: "fast", Hook: firewall.HookIngress, Devices: []string{"uplink", "wan", "isp", "printer"}}},
			Chains: []firewall.Chain{
				chain("raw", firewall.HookPrerouting, term("raw-uplink", in("uplink"))),
				chain("input", firewall.HookInput, term("in-uplink", in("uplink")), term("in-group", inSet),
					term("in-member", in("lan")), term("in-absent", in("printer"))),
				chain("output", firewall.HookOutput, term("out-uplink", out("uplink")), term("out-vlan", out("uplink.100")),
					term("out-absent", out("printer")), term("sent-absent", in("printer"))),
				{Name: "post", IsBase: true, Type: firewall.ChainNAT, Hook: firewall.HookPostrouting, Priority: 100,
					Policy: firewall.PolicyAccept, Terms: []firewall.Term{masquerade}},
			},
		}}
		b := newNftIntegrationBackend(t)
		if err := b.Apply(tables); err != nil {
			t.Fatalf("apply: %v", err)
		}

		sendUDPDatagramsFromNS(t, peerUplink, "10.10.0.2", "10.10.0.1", port)
		sendUDPDatagramsFromNS(t, peerLan, "10.20.0.2", "10.20.0.1", port)
		sendUDPDatagramsFromNS(t, peerPrinter, "10.30.0.2", "10.30.0.1", port)
		sendUDPBoundToDevice(t, "zecard0", "10.10.0.1", "10.10.0.2", port, niTestPacketCount)
		sendUDPBoundToDevice(t, "printer", "10.30.0.1", "10.30.0.2", port, niTestPacketCount)
		// Nobody is on the VLAN. The output chain reads a packet before Linux looks for its neighbor.
		sendUDPBoundToDevice(t, "zecard0.100", "10.40.0.1", "10.40.0.2", port, niTestPacketCount)

		for _, want := range []struct {
			chain, term string
			packets     uint64
		}{
			{"raw", "raw-uplink", niTestPacketCount},
			{"input", "in-uplink", niTestPacketCount},
			{"input", "in-group", niTestPacketCount},
			{"input", "in-member", niTestPacketCount},
			{"input", "in-absent", 0},
			{"output", "out-uplink", niTestPacketCount},
			{"output", "out-vlan", niTestPacketCount},
			{"output", "out-absent", 0},
			{"output", "sent-absent", 0},
			{"post", "masquerade-uplink", 1}, // A NAT chain sees the first packet of a connection.
		} {
			counters := chainTermCounters(t, b, "ze_bound", want.chain)
			counter, ok := counters[want.term]
			if !ok {
				t.Errorf("chain %s has no counter for %s: %v", want.chain, want.term, counters)
				continue
			}
			if counter.Packets != want.packets {
				t.Errorf("%s in %s counted %d packets, want %d", want.term, want.chain, counter.Packets, want.packets)
			}
		}

		held, err := b.ListTables()
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		if len(held) != 1 {
			t.Fatalf("the kernel holds %+v, want one table", held)
		}
		if len(held[0].Flowtables) != 1 {
			t.Fatalf("the table holds %+v, want one flowtable", held[0].Flowtables)
		}
		if devices := held[0].Flowtables[0].Devices; !slices.Equal(devices, []string{"zecard0"}) {
			t.Errorf("the flowtable holds %v, want zecard0 alone", devices)
		}
	})
}
