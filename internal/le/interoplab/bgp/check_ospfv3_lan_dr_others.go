// Design: docs/architecture/testing/interop.md -- the OSPFv3 LAN scenario with four routers.
// Related: register_ospfv3_lan_dr_others.go -- its registration and its third FRR.
// RFC: standards/rfc/short/rfc5340.md Section 4.8.2.
// FRR: https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_neighbor.c
// ospf6_neighbor_show prints "<router-id> <priority> <dead> <state>/<role> ...", and
// ospf6_intra.c ospf6_intra_prefix_lsa_originate_stub advertises a loopback interface's address.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ospfv3LANPrefix  = "2001:db8:77::1"
	ospfv3LANWait    = 120 * time.Second
	ospfv3LANPoll    = time.Second
	ospfv3LANTwoWay  = "Twoway/DROther"
	ospfv3LANFullDR  = "Full/DR"
	ospfv3LANFullBDR = "Full/BDR"
)

// checkOSPFv3LANDROthers proves RFC 5340 Section 4.8.2 between two routers of a LAN that are
// neither Designated Router nor Backup. Assertion 1 establishes the condition on frr-other: it
// is Full with a Designated Router and a Backup, and 2-Way with Ze. Assertion 2 is the
// discriminating one: Ze's kernel routes frr-other's loopback prefix through frr-other's own
// link-local address on eth0. A Ze that takes a next hop from a Full adjacency alone installs
// no such route. Assertion 3 reads the condition again, so the route of assertion 2 was not
// one Ze computed over an adjacency.
func checkOSPFv3LANDROthers(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, ospfv3LANDROthersScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the OSPFv3 LAN lab has no selected IPv4 network"))
	}
	// The runner renders ze.conf's router-id onto the selected network.
	ze := networkHostAddress(check.Network, zeHostNumber)
	neighbors := []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}
	roles := func(output string) error { return ospfv3LANRoles(output, ze) }
	if err := waitOSPFv3LAN(ctx, check.Lab, peerFRROther, neighbors, roles); err != nil {
		return fail(1, err)
	}
	ifInet6, err := check.Lab.Query(ctx, peerFRROther, []string{cmdCat, "/proc/net/if_inet6"}, nil)
	if err != nil {
		return fail(2, fmt.Errorf("read the link-local address of frr-other: %w", err))
	}
	other, err := onlyLinkLocal(ifInet6, containerInterface)
	if err != nil {
		return fail(2, err)
	}
	route := []string{"ip", "-6", ipObjectRoute, ipActionShow, ospfv3LANPrefix}
	if err := waitOSPFv3LAN(ctx, check.Lab, "ze", route, func(output string) error {
		return ospfv3LANRoute(output, other)
	}); err != nil {
		return fail(2, err)
	}
	again, err := check.Lab.Query(ctx, peerFRROther, neighbors, nil)
	if err != nil {
		return fail(3, err)
	}
	if err := roles(again); err != nil {
		return fail(3, err)
	}
	return nil
}

// waitOSPFv3LAN asks peer the same question until judge accepts the answer. When it never
// does, the error holds the last refusal and the last answer.
func waitOSPFv3LAN(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, judge func(string) error) error {
	var last string
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: ospfv3LANWait, Interval: ospfv3LANPoll, Description: strings.Join(command, " ") + " on " + peer,
	}, func(ctx context.Context) (string, error) {
		output, err := lab.Query(ctx, peer, command, queryEnvironment(peer, command))
		last = output
		return output, err
	}, func(output string) bool { return judge(output) == nil })
	if err != nil {
		return errors.Join(err, judge(last), fmt.Errorf("last reply: %q", last))
	}
	return nil
}

// ospfv3LANRoles accepts frr-other's neighbor table when it is Full with one Designated Router
// and one Backup and 2-Way with the router ze, which is then neither.
func ospfv3LANRoles(output, ze string) error {
	states := make(map[string]string)
	roles := make(map[string]int)
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if _, err := netip.ParseAddr(fields[0]); err != nil {
			continue
		}
		states[fields[0]] = fields[3]
		roles[fields[3]]++
	}
	if got := states[ze]; got != ospfv3LANTwoWay {
		return fmt.Errorf("frr-other holds Ze %s as %q, want %s", ze, got, ospfv3LANTwoWay)
	}
	if roles[ospfv3LANFullDR] != 1 {
		return errors.New("frr-other is not Full with one Designated Router")
	}
	if roles[ospfv3LANFullBDR] != 1 {
		return errors.New("frr-other is not Full with one Backup")
	}
	return nil
}

// ospfv3LANRoute accepts one kernel route through nextHop on the LAN interface.
func ospfv3LANRoute(output string, nextHop netip.Addr) error {
	want := []string{ospfv3LANPrefix, kernelViaKeyword, nextHop.String(), "dev", containerInterface}
	fields := strings.Fields(output)
	if len(fields) < len(want) {
		return fmt.Errorf("no kernel route to %s on Ze", ospfv3LANPrefix)
	}
	for i, field := range want {
		if fields[i] != field {
			return fmt.Errorf("the kernel route on Ze is %q, want it to begin with %q", strings.TrimSpace(output), strings.Join(want, " "))
		}
	}
	if strings.Count(output, "via ") != 1 {
		return fmt.Errorf("the kernel route on Ze has several next hops: %q", strings.TrimSpace(output))
	}
	return nil
}
