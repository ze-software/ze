// Design: docs/functional-tests.md -- drivers for a VPP firewall on an interface that finds its port by mac match
// Related: vpp_fixture_firewall_wait.go -- shared stub/daemon rig, and the ports of VPP it offers
// Related: vpp_fixture_firewall_wait_log.go -- readers of the stub log
// Related: vpp_fixture_ni_firewall.go -- vppNIFWExtractState, the ACLs each interface has
// Related: register_vpp_firewall_wait.go -- fixture names used by test/vpp/firewall-vpp-*.ci

package fixture

import (
	"context"
	"fmt"
	"os"
	"slices"
)

const (
	vppMsgNat44IfaceAddr    = "nat44_add_del_interface_addr"
	vppMsgNat44IfaceFeature = "nat44_interface_add_del_feature"

	vppFieldExternalSwIfIndex = "external_sw_if_index"
	vppFieldRevealed          = "revealed"
	vppFieldPortName          = "name"
	vppFieldPortMAC           = "mac"

	// vppNoSwIfIndex is the index of a static mapping that is on no interface.
	vppNoSwIfIndex = ^uint32(0)

	vppFWCodeNATPending = "doctor-firewall-vpp-nat-pending"

	vppFWNameUplink  = "uplink"
	vppFWNamePrinter = "printer"
	vppFWPortUplink  = "GigabitEthernet0/8/0"
	vppFWPortPrinter = "GigabitEthernet0/9/0"

	// The stub gives a port the MAC address of its index, and the indexes follow the order of
	// vppFWStartOpts.ports. vppFWPortIndex checks both against what the stub says.
	vppFWFirstPortMAC  = "02:fe:00:00:00:01"
	vppFWSecondPortMAC = "02:fe:00:00:00:02"
	vppFWThirdPortMAC  = "02:fe:00:00:00:03"

	vppFWTagPortForward = "ze/ze_wan/in/web"
	vppFWTagLobby       = "ze/ze_guests/in/lobby"
)

// vppFWUplink is an interface that finds its port by mac, and by nothing else.
func vppFWUplink(mac string) string {
	return "\tethernet uplink { mac { match " + mac + "; } unit 0 { ipv4 { address [ 203.0.113.10/24 ]; } } }\n"
}

const vppFWPrinter = "\tethernet printer { mac { match " + vppFWThirdPortMAC + "; } unit 0 { ipv4 { address [ 10.0.0.1/24 ]; } } }\n"

const vppFWLobby = `network {
	instance lobby { table 1001; interface [ printer ]; }
}
`

// vppFWNATBlock is a masquerade and a port forward on uplink, with other in the same block.
func vppFWNATBlock(other string) string {
	return `firewall {
	backend vpp;
	table wan {
		family ip;
		chain out {
			type nat; hook postrouting; priority 100; policy accept;
			term hide { when { output-interface uplink; } then { masquerade; } }
		}
		chain in {
			type nat; hook prerouting; priority -100; policy accept;
			term web {
				when { input-interface uplink; destination-address 203.0.113.10/32; protocol tcp; destination-port 443; }
				then { dnat { to "10.0.0.5:8443"; } }
			}
		}
	}
` + other + "}\n"
}

// vppFWLobbyTable is a filter on the members of the instance lobby alone.
const vppFWLobbyTable = `	table guests {
		family inet;
		chain in {
			type filter; hook input; priority 0; policy accept;
			term no-ping { when { input-network-instance lobby; protocol icmp; } then { drop; } }
		}
	}
`

// vppFWPortIndex answers the index that VPP gave the port it calls name. It fails when VPP has
// no such port yet, and when the port has another MAC address than the configuration names:
// the verdict of the test would then be about another port.
func vppFWPortIndex(entries []plugin16VPPEntry, name, mac string) (uint32, error) {
	for _, entry := range entries {
		ports, _ := entry.Fields[vppFieldRevealed].([]any)
		for _, item := range ports {
			port, _ := item.(map[string]any)
			if port[vppFieldPortName] != name {
				continue
			}
			if port[vppFieldPortMAC] != mac {
				return 0, fmt.Errorf("the stub gave port %s the MAC address %v, and the test needs %s", name, port[vppFieldPortMAC], mac)
			}
			index, ok := port[vppFieldSwIfIndex].(float64)
			if !ok {
				return 0, fmt.Errorf("the stub gave port %s no index: %v", name, port)
			}
			return uint32(index), nil
		}
	}
	return 0, fmt.Errorf("the stub never offered port %s", name)
}

// vppFWNATPorts answers the index of every interface that a request put NAT on, sorted. A
// request that the stub refused counts too: Ze asked for it.
func vppFWNATPorts(entries []plugin16VPPEntry) []uint32 {
	var ports []uint32
	for _, entry := range entries {
		field := vppFieldSwIfIndex
		switch entry.Message {
		case vppMsgNat44IfaceAddr, vppMsgNat44OutputIface, vppMsgNat44IfaceFeature:
		case vppMsgNat44StaticMapping:
			field = vppFieldExternalSwIfIndex
		default:
			continue
		}
		if entry.Fields[vppFieldNatIsAdd] != true {
			continue
		}
		index, ok := vppEntryUint32(entry, field)
		if !ok {
			continue
		}
		if index != vppNoSwIfIndex {
			ports = append(ports, index)
		}
	}
	slices.Sort(ports)
	return slices.Compact(ports)
}

// vppFWAsked reports whether VPP was asked to add what message names on port.
func vppFWAsked(entries []plugin16VPPEntry, message string, port uint32) bool {
	return slices.ContainsFunc(entries, func(entry plugin16VPPEntry) bool {
		if entry.Message != message {
			return false
		}
		if entry.Fields[vppFieldNatIsAdd] != true {
			return false
		}
		index, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		return ok && index == port
	})
}

// vppFWHasPortForward reports whether VPP was asked for the port forward of vppFWNATBlock.
// It is the last NAT write of a load, so every other NAT request of that load is before it.
func vppFWHasPortForward(entries []plugin16VPPEntry) bool {
	return slices.ContainsFunc(entries, func(entry plugin16VPPEntry) bool {
		if entry.Message != vppMsgNat44StaticMapping {
			return false
		}
		if entry.Fields[vppFieldNatIsAdd] != true {
			return false
		}
		return entry.Fields[vppFieldTag] == vppFWTagPortForward
	})
}

// vppFWPortsWithLobbyACL answers the index of every interface that VPP was asked to put the ACL
// vppFWTagLobby on, sorted, at any time in entries.
func vppFWPortsWithLobbyACL(entries []plugin16VPPEntry) []uint32 {
	acl, made := vppNIFWExtractState(entries).byTag[vppFWTagLobby]
	// refuse-by-default: guards vppFWFollowsMACMatch -- an ACL that VPP never got is on no port, and the poll goes on
	if !made {
		return nil
	}
	var ports []uint32
	for _, entry := range entries {
		if !vppEntryIsNonEmptyACLBind(entry) {
			continue
		}
		acls, _ := vppEntryACLs(entry)
		if !slices.Contains(acls, acl) {
			continue
		}
		if port, ok := vppEntryUint32(entry, vppFieldSwIfIndex); ok {
			ports = append(ports, port)
		}
	}
	slices.Sort(ports)
	return slices.Compact(ports)
}

// awaitNATOnUplink waits for the port forward, which ends the NAT of a load, and requires the
// masquerade on the port of uplink, and NAT on no other port since the start.
func (rig *vppFWRig) awaitNATOnUplink(ctx context.Context, what, mac string) error {
	entries, err := rig.awaitLog(ctx, 30, 200, what, vppFWHasPortForward)
	if err != nil {
		return err
	}
	port, err := vppFWPortIndex(entries, vppFWPortUplink, mac)
	if err != nil {
		return err
	}
	if got := vppFWNATPorts(entries); !slices.Equal(got, []uint32{port}) {
		return fmt.Errorf("NAT is on the ports %s, want [%d] alone, which VPP calls %s and which has the MAC address of uplink",
			vppFWFormatIndexes(got), port, vppFWPortUplink)
	}
	for _, message := range []string{vppMsgNat44IfaceAddr, vppMsgNat44OutputIface} {
		if !vppFWAsked(entries, message, port) {
			return fmt.Errorf("the masquerade is not complete: VPP never got %s for port %d", message, port)
		}
	}
	return nil
}

// vppFWFollowsMACMatch proves AC-2 on VPP at a start: a masquerade, a port forward and a member
// of a network instance act on the port that has the MAC address of their interface. Two other
// ports carry the names of the two interfaces, and get none of it.
func vppFWFollowsMACMatch(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "firewall-vpp-follows-mac-match"); err != nil {
		return err
	}
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		ports: []vppFWStubPort{{name: vppFWPortUplink}, {name: vppFWNameUplink}, {name: vppFWPortPrinter}, {name: vppFWNamePrinter}},
		body:  vppFWConfigBody(vppFWUplink(vppFWFirstPortMAC)+vppFWPrinter, vppFWLobby+vppFWNATBlock(vppFWLobbyTable)),
	})
	if err != nil {
		return err
	}
	defer stop()

	if err := rig.awaitNATOnUplink(ctx, "waiting for NAT at the start", vppFWFirstPortMAC); err != nil {
		return err
	}
	entries, err := rig.awaitLog(ctx, 20, 200, "waiting for the filter of the instance lobby on a port", func(log []plugin16VPPEntry) bool {
		return len(vppFWPortsWithLobbyACL(log)) > 0
	})
	if err != nil {
		return err
	}
	port, err := vppFWPortIndex(entries, vppFWPortPrinter, vppFWThirdPortMAC)
	if err != nil {
		return err
	}
	if got := vppFWPortsWithLobbyACL(entries); !slices.Equal(got, []uint32{port}) {
		return fmt.Errorf("the filter of the instance lobby is on the ports %s, want [%d] alone, which VPP calls %s and which has the MAC address of printer",
			vppFWFormatIndexes(got), port, vppFWPortPrinter)
	}
	return importSay("NAT and the instance filter are on the ports with the MAC addresses of uplink and printer, and on no other port")
}

// vppFWCardArrives proves AC-7 on VPP: NAT waits while no port has the MAC address of uplink,
// also when VPP calls another port uplink, and is on the port once VPP has it. The driver
// commits nothing in between.
func vppFWCardArrives(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "firewall-vpp-card-arrives"); err != nil {
		return err
	}
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		ports: []vppFWStubPort{{name: vppFWNameUplink}, {name: vppFWPortUplink, late: true}},
		body:  vppFWConfigBody(vppFWUplink(vppFWSecondPortMAC), vppFWNATBlock("")),
	})
	if err != nil {
		return err
	}
	defer stop()

	// The finding comes from a load that VPP took, so the log holds what that load wrote.
	_, pendingErr := rig.awaitFinding(ctx, vppFWCodeNATPending, vppFWNameUplink)
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if got := vppFWNATPorts(entries); len(got) != 0 {
		return fmt.Errorf("NAT is on the ports %s while no port has the MAC address of uplink", vppFWFormatIndexes(got))
	}
	if vppFWHasPortForward(entries) {
		return fmt.Errorf("VPP has the port forward %s while no port has the MAC address of uplink", vppFWTagPortForward)
	}
	if pendingErr != nil {
		return pendingErr
	}

	if err := os.WriteFile(rig.latePortFile(), nil, 0o600); err != nil {
		return err
	}
	if err := rig.awaitNATOnUplink(ctx, "waiting for NAT after the card arrived, with no commit", vppFWSecondPortMAC); err != nil {
		return err
	}
	if err := rig.awaitNoFinding(ctx, vppFWCodeNATPending); err != nil {
		return err
	}
	return importSay("NAT waited for the card of uplink, and was put on it with no commit when it arrived")
}
