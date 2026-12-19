// Design: docs/architecture/testing/interop.md -- the OSPFv3 LAN that Ze leads.
// Related: check_ospfv3_lan_dr_others.go -- waitOSPFv3LAN and the neighbor table states.
// Related: register_ospfv3_lan_ze_dr.go -- its registration.
// RFC: standards/rfc/short/rfc5340.md Section 4.5.2; standards/rfc/short/rfc2328.md Section 13.3.
// FRR: https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_zebra.c
// ospf6_zebra_if_address_update_add calls ospf6_interface_connected_route_update
// (ospf6_interface.c), which schedules a new Link-LSA when an address is added, and
// ospf6_intra.c ospf6_link_lsa_originate puts the prefix of each connected address in it.
// ospf6_intra.c ospf6_link_lsa_show prints "     LinkLocal Address: <address>" and one
// "     Prefix: <prefix>/<length>" per prefix.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ospfv3LANZeDRScenario = "ospfv3-lan-ze-dr-frr"
	// ospfv3LinkAddress is the address the scenario adds to frr's LAN interface, and
	// ospfv3LinkPrefix the prefix frr's Link-LSA then carries.
	ospfv3LinkAddress = "2001:db8:88::3/64"
	ospfv3LinkPrefix  = "2001:db8:88::/64"
)

// checkOSPFv3LANZeDR proves that a Ze Designated Router floods a received link-scope LSA to the
// rest of its link. Assertion 1 establishes the LAN: Ze leads it, and frr and frr-sink are 2-Way
// with each other, so neither sends its LSAs to the other. Assertion 2 reads frr's Link-LSA on
// frr-sink without the new prefix. Assertion 3 is the discriminating one: frr gets a second
// address, and the Link-LSA with its prefix must reach frr-sink, which only Ze can flood to it.
// Assertion 4 reads the LAN again, so no election gave frr-sink an adjacency with frr meanwhile.
func checkOSPFv3LANZeDR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, ospfv3LANZeDRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the OSPFv3 LAN lab has no selected IPv4 network"))
	}
	// The runner renders the router-ids of the configurations onto the selected network.
	ze := networkHostAddress(check.Network, zeHostNumber)
	frr := networkHostAddress(check.Network, frrHostNumber)
	neighbors := []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}
	leads := func(output string) error { return ospfv3LANZeLeads(output, ze, frr) }
	if err := waitOSPFv3LAN(ctx, check.Lab, peerFRRSink, neighbors, leads); err != nil {
		return fail(1, err)
	}
	link := []string{cmdVtysh, "-c", "show ipv6 ospf6 database link adv-router " + frr + " detail"}
	if err := waitOSPFv3LAN(ctx, check.Lab, peerFRRSink, link, func(output string) error {
		return ospfv3LinkLSAHolds(output, false)
	}); err != nil {
		return fail(2, err)
	}
	add := []string{cmdVtysh, "-c", frrConfigureTerminal, "-c", "interface " + containerInterface, "-c", "ipv6 address " + ospfv3LinkAddress}
	if _, err := check.Lab.Exec(ctx, peerFRR, add, nil); err != nil {
		return fail(3, err)
	}
	if err := waitOSPFv3LAN(ctx, check.Lab, peerFRRSink, link, func(output string) error {
		return ospfv3LinkLSAHolds(output, true)
	}); err != nil {
		return fail(3, err)
	}
	again, err := check.Lab.Query(ctx, peerFRRSink, neighbors, nil)
	if err != nil {
		return fail(4, err)
	}
	if err := leads(again); err != nil {
		return fail(4, err)
	}
	return nil
}

// ospfv3LANZeLeads accepts the neighbor table of an FRR router that is Full with the router ze
// as Designated Router and 2-Way with the router other.
func ospfv3LANZeLeads(output, ze, other string) error {
	states := make(map[string]string)
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if _, err := netip.ParseAddr(fields[0]); err != nil {
			continue
		}
		states[fields[0]] = fields[3]
	}
	if got := states[ze]; got != ospfv3LANFullDR {
		return fmt.Errorf("frr-sink holds Ze %s as %q, want %s", ze, got, ospfv3LANFullDR)
	}
	if got := states[other]; got != ospfv3LANTwoWay {
		return fmt.Errorf("frr-sink holds frr %s as %q, want %s", other, got, ospfv3LANTwoWay)
	}
	return nil
}

// ospfv3LinkLSAHolds judges the detail of one router's Link-LSA: it must be there, and carry
// ospfv3LinkPrefix when want is true and not carry it otherwise.
func ospfv3LinkLSAHolds(output string, want bool) error {
	if !strings.Contains(output, "LinkLocal Address: ") {
		return errors.New("frr-sink holds no Link-LSA of frr")
	}
	if got := strings.Contains(output, " Prefix: "+ospfv3LinkPrefix); got != want {
		return fmt.Errorf("the Link-LSA of frr carries %s = %v, want %v", ospfv3LinkPrefix, got, want)
	}
	return nil
}
