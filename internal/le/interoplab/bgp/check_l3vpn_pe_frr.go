// Design: docs/architecture/testing/interop.md -- RFC 4364 / RFC 4659 dual-stack L3VPN PE interop against FRR 10.7.1.
// Related: register_l3vpn_pe_frr.go -- capability and peer preparation registration.
// Related: prepare_l3vpn_pe_frr.go -- FRR VRF setup and MPLS sysctls.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	l3vpnWaitTimeout       = 90 * time.Second
	l3vpnFamilyIPv6        = "ipv6"
	l3vpnFRRShowIPv4VPN    = "show bgp ipv4 vpn"
	l3vpnFRRShowNexthop    = "show bgp nexthop"
	l3vpnFRRShowLDPBinding = "show mpls ldp ipv4 binding"
	l3vpnFRRRouterVRF      = "router bgp 65000 vrf "
)

// l3vpnZeLDPNeighborRow is one entry returned by `show ldp neighbor | format json`.
type l3vpnZeLDPNeighborRow struct {
	LSRID         string `json:"lsr-id"`
	TransportAddr string `json:"transport-address"`
	State         string `json:"state"`
}

// l3vpnZeBGPPeerRow is one entry returned by `show bgp peer | format json`.
type l3vpnZeBGPPeerRow struct {
	Name         string                 `json:"name"`
	Address      string                 `json:"address"`
	PeerState    string                 `json:"peer-state"`
	State        string                 `json:"state"`
	Capabilities l3vpnZeBGPCapabilities `json:"capabilities"`
}

type l3vpnZeBGPCapabilities struct {
	Families []string `json:"families"`
}

// l3vpnMPLSForwardingRow is one entry returned by `show mpls forwarding | json`.
type l3vpnMPLSForwardingRow struct {
	InLabel   int     `json:"in-label"`
	FEC       string  `json:"fec"`
	TableID   *uint32 `json:"table-id"`
	Operation string  `json:"operation"`
	OutLabels []int   `json:"out-labels"`
	NextHop   string  `json:"next-hop"`
	Device    string  `json:"device"`
}

// l3vpnFRRNeighbor is one neighbor object inside FRR's `show bgp neighbors <ip> json`.
type l3vpnFRRNeighbor struct {
	BGPState string `json:"bgpState"`
}

// checkL3VPNPEFRR validates RFC 4364 and RFC 4659 L3VPN PE behavior on Linux
// against FRR 10.7.1. It verifies LDP, VPNv4/VPNv6 BGP, MPLS OpPop, VRF
// isolation, and MPLS pings.
//
// MUTATION: revert RT import or omit VRF OpPop install. Ze fails to learn FRR
// customer routes into tables 1001 and 1002 (assertion 4). End-to-end VRF
// pings fail (assertion 5).
func checkL3VPNPEFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, l3vpnPEFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("l3vpn-pe-frr requires an IPv4 lab subnet"))
	}
	if !check.Network.IPv6.IsValid() {
		return fail(1, errors.New("l3vpn-pe-frr requires an IPv6 lab subnet"))
	}
	zeBackbone := networkHostAddress(check.Network, zeHostNumber)
	frrBackbone := networkHostAddress(check.Network, frrHostNumber)

	// RFC4364-4.3.2-1: L3VPN PE MUST establish an operational LDP session with
	// the remote PE over eth0 so backbone MPLS transport is ready.
	if err := waitL3VPNLDPOperational(ctx, check.Lab, zeBackbone, frrBackbone); err != nil {
		return fail(1, err)
	}

	// RFC4364-4.3.3-1: MP-BGP VPNv4 and RFC4659-3.2-1 VPNv6 session MUST reach
	// Established on both Ze and FRR with both VPN families negotiated.
	if err := waitL3VPNBGPEstablished(ctx, check.Lab, l3vpnFRRLoopbackIP, l3vpnZeLoopbackIP); err != nil {
		return fail(2, err)
	}

	// RFC4364-4.1-1 / RFC4659-3.2-1: MPLS forwarding MUST hold both LDP transport
	// labels and distinct VRF OpPop entries for red (1001) and blue (1002).
	if err := waitL3VPNZeMPLSForwarding(ctx, check.Lab, 1001, 1002); err != nil {
		return fail(3, err)
	}

	// RFC4364-4.3.1-1 / RFC4659-3.2.1.2-1: RT-matched VPNv4 and VPNv6 routes MUST
	// land exclusively in their owning VRF tables (and FRR VRFs) with strict
	// isolation and overlapping customer prefix support.
	if err := waitL3VPNFRRVRFConvergence(ctx, check.Lab); err != nil {
		return fail(4, err)
	}
	if err := waitL3VPNKernelVRFIsolation(ctx, check.Lab); err != nil {
		return fail(4, err)
	}

	// RFC4364-4.3.2-1 / RFC4659-4-1: Real end-to-end IPv4 and IPv6 packet
	// forwarding across MPLS MUST succeed inside red and blue (distinct and
	// overlapping customer subnets) and MUST fail across VRF boundaries.
	if err := requireL3VPNKernelEndToEndPings(ctx, check.Lab); err != nil {
		return fail(5, err)
	}
	return nil
}

func waitL3VPNLDPOperational(ctx context.Context, lab interoplab.CheckerLab, zeTransport, frrTransport string) error {
	if err := waitPeerVerdict(ctx, lab, peerFRR, frrShowLDPNeighborJSON, l3vpnWaitTimeout, time.Second,
		"FRR LDP neighbor OPERATIONAL at "+zeTransport,
		func(output string) error {
			neighbor, err := frrLDPNeighborAt(output, zeTransport)
			if err != nil {
				return err
			}
			if !strings.EqualFold(neighbor.state, "OPERATIONAL") {
				return fmt.Errorf("FRR LDP neighbor %s state = %q, want OPERATIONAL", zeTransport, neighbor.state)
			}
			return nil
		}); err != nil {
		return err
	}
	return waitPeerVerdict(ctx, lab, "ze", zeCommand(zeShowLDPNeighbor), l3vpnWaitTimeout, time.Second,
		"Ze LDP neighbor OPERATIONAL at "+frrTransport,
		func(output string) error {
			return requireZeLDPNeighborOperational(output, frrTransport)
		})
}

func requireZeLDPNeighborOperational(output, wantTransport string) error {
	var rows []l3vpnZeLDPNeighborRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode ze show ldp neighbor: %w", err)
	}
	for _, row := range rows {
		if row.TransportAddr != wantTransport {
			continue
		}
		if strings.EqualFold(row.State, "OPERATIONAL") {
			return nil
		}
		return fmt.Errorf("ze LDP neighbor %s state = %q, want OPERATIONAL", wantTransport, row.State)
	}
	return fmt.Errorf("ze lists no LDP neighbor at transport address %s", wantTransport)
}

func waitL3VPNBGPEstablished(ctx context.Context, lab interoplab.CheckerLab, remoteLoopback, localLoopback string) error {
	if err := waitPeerVerdict(ctx, lab, peerFRR,
		[]string{cmdVtysh, "-c", "show bgp neighbors " + localLoopback + frrJSONSuffix},
		l3vpnWaitTimeout, time.Second, "FRR MP-BGP VPN session Established to "+localLoopback,
		func(output string) error {
			return requireFRRBGPNeighborEstablished(output, localLoopback)
		}); err != nil {
		return err
	}
	return waitPeerVerdict(ctx, lab, "ze", zeCommand("show bgp peer"),
		l3vpnWaitTimeout, time.Second, "Ze MP-BGP VPNv4+VPNv6 session Established to "+remoteLoopback,
		func(output string) error {
			return requireZeVPNPeerEstablished(output, remoteLoopback)
		})
}

func requireFRRBGPNeighborEstablished(output, peerIP string) error {
	var envelope map[string]l3vpnFRRNeighbor
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		return fmt.Errorf("decode FRR BGP neighbors JSON: %w", err)
	}
	entry, ok := envelope[peerIP]
	if !ok {
		return fmt.Errorf("FRR lists no BGP neighbor %s", peerIP)
	}
	if !strings.EqualFold(entry.BGPState, "Established") {
		return fmt.Errorf("FRR BGP neighbor %s state = %q, want Established", peerIP, entry.BGPState)
	}
	return nil
}

func requireZeVPNPeerEstablished(output, remoteIP string) error {
	var rows []l3vpnZeBGPPeerRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return fmt.Errorf("decode ze show bgp peer JSON: %w", err)
	}
	for _, row := range rows {
		if row.Address != remoteIP {
			continue
		}
		if !strings.EqualFold(row.PeerState, "established") && !strings.EqualFold(row.State, "established") {
			return fmt.Errorf("ze BGP peer %s state = %q/%q, want established", remoteIP, row.PeerState, row.State)
		}
		if !slices.Contains(row.Capabilities.Families, "ipv4/mpls-vpn") {
			return fmt.Errorf("ze BGP peer %s missing negotiated ipv4/mpls-vpn family: %v", remoteIP, row.Capabilities.Families)
		}
		if !slices.Contains(row.Capabilities.Families, "ipv6/mpls-vpn") {
			return fmt.Errorf("ze BGP peer %s missing negotiated ipv6/mpls-vpn family: %v", remoteIP, row.Capabilities.Families)
		}
		return nil
	}
	return fmt.Errorf("ze lists no BGP peer at %s", remoteIP)
}

func waitL3VPNZeMPLSForwarding(ctx context.Context, lab interoplab.CheckerLab, redTable, blueTable uint32) error {
	return waitPeerVerdict(ctx, lab, "ze", zeCommand("show mpls forwarding"),
		l3vpnWaitTimeout, time.Second, "Ze MPLS forwarding holds LDP and red/blue VRF OpPop labels",
		func(output string) error {
			_, err := requireZeMPLSForwardingL3VPN(output, redTable, blueTable)
			return err
		})
}

type l3vpnMPLSLabels struct {
	redPop  []int
	bluePop []int
}

func requireZeMPLSForwardingL3VPN(output string, redTable, blueTable uint32) (l3vpnMPLSLabels, error) {
	var rows []l3vpnMPLSForwardingRow
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return l3vpnMPLSLabels{}, fmt.Errorf("decode ze show mpls forwarding: %w", err)
	}
	var found l3vpnMPLSLabels
	hasLDPLabel := false
	for _, row := range rows {
		if row.Operation != "pop" {
			continue
		}
		if row.InLabel < 16 {
			continue
		}
		if row.TableID == nil {
			hasLDPLabel = true
			continue
		}
		if *row.TableID == 0 {
			hasLDPLabel = true
			continue
		}
		if *row.TableID == 254 {
			hasLDPLabel = true
			continue
		}
		switch *row.TableID {
		case redTable:
			found.redPop = append(found.redPop, row.InLabel)
		case blueTable:
			found.bluePop = append(found.bluePop, row.InLabel)
		}
	}
	if !hasLDPLabel {
		return l3vpnMPLSLabels{}, errors.New("ze MPLS forwarding holds no LDP pop label")
	}
	// Dual-stack VRFs require both an IPv4 and an IPv6 OpPop label per VRF (FEC 0.0.0.0/0 and ::/0).
	if len(found.redPop) < 2 {
		return l3vpnMPLSLabels{}, fmt.Errorf("ze MPLS forwarding holds %d VRF red (table %d) OpPop labels, want at least 2 (IPv4 + IPv6)", len(found.redPop), redTable)
	}
	if len(found.bluePop) < 2 {
		return l3vpnMPLSLabels{}, fmt.Errorf("ze MPLS forwarding holds %d VRF blue (table %d) OpPop labels, want at least 2 (IPv4 + IPv6)", len(found.bluePop), blueTable)
	}
	return found, nil
}

// waitL3VPNFRRVRFConvergence waits for FRR BGP NHT to resolve Ze's loopback,
// re-triggers FRR VRF VPN import/export (working around FRR 10.7.1's startup race
// where vpn_leak_to_vrf_update runs before zebra connects and resolves NHT),
// verifies each VRF table holds valid best paths without sibling leaks, and
// confirms Zebra installed Ze's IPv4/IPv6 routes in both VRFs.
func waitL3VPNFRRVRFConvergence(ctx context.Context, lab interoplab.CheckerLab) error {
	if err := waitL3VPNFRRNexthopValid(ctx, lab); err != nil {
		return err
	}
	if err := waitL3VPNFRRVPNPresent(ctx, lab); err != nil {
		return err
	}
	if err := waitL3VPNFRRLDPTransportActive(ctx, lab); err != nil {
		return err
	}
	if err := reimportFRRVPN(ctx, lab); err != nil {
		return err
	}
	for _, want := range []struct {
		vrf, af, present, absent string
	}{
		{l3vpnRedName, gobgpFamilyIPv4, l3vpnRedZeV4Prefix, l3vpnBlueZeV4Prefix},
		{l3vpnRedName, gobgpFamilyIPv4, l3vpnOverlapZeV4Prefix, ""},
		{l3vpnRedName, l3vpnFamilyIPv6, l3vpnRedZeV6Prefix, l3vpnBlueZeV6Prefix},
		{l3vpnRedName, l3vpnFamilyIPv6, l3vpnOverlapZeV6Prefix, ""},
		{l3vpnBlueName, gobgpFamilyIPv4, l3vpnBlueZeV4Prefix, l3vpnRedZeV4Prefix},
		{l3vpnBlueName, gobgpFamilyIPv4, l3vpnOverlapZeV4Prefix, ""},
		{l3vpnBlueName, l3vpnFamilyIPv6, l3vpnBlueZeV6Prefix, l3vpnRedZeV6Prefix},
		{l3vpnBlueName, l3vpnFamilyIPv6, l3vpnOverlapZeV6Prefix, ""},
	} {
		cmd := []string{cmdVtysh, "-c", "show bgp vrf " + want.vrf + " " + want.af + " unicast json"}
		desc := "FRR VRF " + want.vrf + " " + want.af + " holds valid " + want.present
		if err := waitPeerVerdict(ctx, lab, peerFRR, cmd, l3vpnWaitTimeout, time.Second, desc,
			func(output string) error {
				return requireFRRVRFTableRoutes(output, want.vrf, want.present, want.absent)
			}); err != nil {
			return fmt.Errorf("%w\n%s\n%s", err, l3vpnConvergenceDiagnostics(ctx, lab), l3vpnDataPlaneDiagnostics(ctx, lab))
		}
	}
	return waitL3VPNFRRZebraVRFRoutes(ctx, lab)
}

func waitL3VPNFRRNexthopValid(ctx context.Context, lab interoplab.CheckerLab) error {
	cmd := []string{cmdVtysh, "-c", l3vpnFRRShowNexthop}
	desc := "FRR BGP nexthop " + l3vpnZeLoopbackIP + " valid"
	if err := waitPeerVerdict(ctx, lab, peerFRR, cmd, l3vpnWaitTimeout, time.Second, desc,
		func(output string) error {
			for line := range strings.SplitSeq(output, "\n") {
				if !strings.Contains(line, l3vpnZeLoopbackIP) {
					continue
				}
				if strings.Contains(line, " valid") {
					return nil
				}
			}
			return fmt.Errorf("FRR BGP nexthop %s not yet valid", l3vpnZeLoopbackIP)
		}); err != nil {
		return fmt.Errorf("%w\n%s\n%s", err, l3vpnConvergenceDiagnostics(ctx, lab), l3vpnDataPlaneDiagnostics(ctx, lab))
	}
	return nil
}

func waitL3VPNFRRVPNPresent(ctx context.Context, lab interoplab.CheckerLab) error {
	for _, want := range []struct {
		showCmd string
		prefix  string
	}{
		{l3vpnFRRShowIPv4VPN, l3vpnRedZeV4Prefix},
		{frrShowBGPIPv6VPN, l3vpnRedZeV6Prefix},
	} {
		cmd := []string{cmdVtysh, "-c", want.showCmd}
		desc := "FRR " + want.showCmd + " holds " + want.prefix
		if err := waitPeerVerdict(ctx, lab, peerFRR, cmd, l3vpnWaitTimeout, time.Second, desc,
			func(output string) error {
				if !strings.Contains(output, want.prefix) {
					return fmt.Errorf("missing %s in %s", want.prefix, want.showCmd)
				}
				return nil
			}); err != nil {
			return fmt.Errorf("%w\n%s\n%s", err, l3vpnConvergenceDiagnostics(ctx, lab), l3vpnDataPlaneDiagnostics(ctx, lab))
		}
	}
	return nil
}

// waitL3VPNFRRLDPTransportActive waits until FRR's LDP daemon marks the MPLS
// transport binding for Ze's loopback FEC In Use ("yes"), proving FRR has
// bound its LDP label to the eth0 RIB next hop before VRF VPN import runs.
func waitL3VPNFRRLDPTransportActive(ctx context.Context, lab interoplab.CheckerLab) error {
	cmd := []string{cmdVtysh, "-c", l3vpnFRRShowLDPBinding}
	target := l3vpnZeLoopbackIP + "/32"
	desc := "FRR LDP binding " + target + " in use"
	if err := waitPeerVerdict(ctx, lab, peerFRR, cmd, l3vpnWaitTimeout, time.Second, desc,
		func(output string) error {
			return requireFRRLDPBindingInUse(output, target)
		}); err != nil {
		return fmt.Errorf("%w\n%s\n%s", err, l3vpnConvergenceDiagnostics(ctx, lab), l3vpnDataPlaneDiagnostics(ctx, lab))
	}
	return nil
}

func requireFRRLDPBindingInUse(output, fecPrefix string) error {
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, fecPrefix) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[len(fields)-1] == "yes" {
			return nil
		}
	}
	return fmt.Errorf("FRR LDP binding %s not yet in use", fecPrefix)
}

// reimportFRRVPN re-triggers FRR VRF-to-VPN and VPN-to-VRF processing once NHT
// has resolved Ze's loopback, clearing FRR 10.7.1's startup invalid/no-best-path state.
func reimportFRRVPN(ctx context.Context, lab interoplab.CheckerLab) error {
	for _, vrf := range []string{l3vpnRedName, l3vpnBlueName} {
		for _, af := range []string{gobgpFamilyIPv4, l3vpnFamilyIPv6} {
			cmd := []string{
				cmdVtysh, "-c", frrConfigureTerminal,
				"-c", l3vpnFRRRouterVRF + vrf,
				"-c", "address-family " + af + " unicast",
				"-c", "no import vpn",
				"-c", "import vpn",
				"-c", "no export vpn",
				"-c", "export vpn",
			}
			if _, err := lab.Exec(ctx, peerFRR, cmd, nil); err != nil {
				return fmt.Errorf("re-trigger FRR VPN import/export (%s %s): %w\n%s", vrf, af, err, l3vpnDataPlaneDiagnostics(ctx, lab))
			}
		}
	}
	softIn := []string{cmdVtysh, "-c", "clear bgp " + l3vpnZeLoopbackIP + " soft in"}
	if _, err := lab.Exec(ctx, peerFRR, softIn, nil); err != nil {
		return fmt.Errorf("clear FRR BGP soft in: %w\n%s", err, l3vpnDataPlaneDiagnostics(ctx, lab))
	}
	return nil
}

func waitL3VPNFRRZebraVRFRoutes(ctx context.Context, lab interoplab.CheckerLab) error {
	for _, want := range []struct {
		showCmd string
		prefix  string
	}{
		{"show ip route vrf " + l3vpnRedName + " bgp", l3vpnRedZeV4Prefix},
		{"show ipv6 route vrf " + l3vpnRedName + " bgp", l3vpnRedZeV6Prefix},
		{"show ip route vrf " + l3vpnBlueName + " bgp", l3vpnBlueZeV4Prefix},
		{"show ipv6 route vrf " + l3vpnBlueName + " bgp", l3vpnBlueZeV6Prefix},
	} {
		cmd := []string{cmdVtysh, "-c", want.showCmd}
		desc := "FRR Zebra " + want.showCmd + " holds " + want.prefix
		if err := waitPeerVerdict(ctx, lab, peerFRR, cmd, l3vpnWaitTimeout, time.Second, desc,
			func(output string) error {
				return requireFRRZebraRouteInstalled(output, want.prefix)
			}); err != nil {
			return fmt.Errorf("%w\n%s", err, l3vpnDataPlaneDiagnostics(ctx, lab))
		}
	}
	return nil
}

// requireFRRZebraRouteInstalled verifies that prefix appears in FRR's Zebra
// BGP VRF table as a selected FIB route ("B>*" or recursive "B>" followed by an
// indented "*" nexthop line) rather than rejected ("B>r") or queued.
func requireFRRZebraRouteInstalled(output, prefix string) error {
	lines := strings.Split(output, "\n")
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "B>") {
			continue
		}
		if !strings.Contains(line, prefix) {
			continue
		}
		if strings.HasPrefix(line, "B>r") {
			return fmt.Errorf("FRR Zebra rejected route %s in kernel FIB", prefix)
		}
		if strings.HasPrefix(line, "B>*") {
			return nil
		}
		for j := i + 1; j < len(lines); j++ {
			next := lines[j]
			if !strings.HasPrefix(next, " ") {
				break
			}
			if strings.Contains(next, "*") {
				return nil
			}
		}
		return fmt.Errorf("FRR Zebra route %s not installed in kernel FIB", prefix)
	}
	return fmt.Errorf("FRR Zebra route %s missing", prefix)
}

func l3vpnConvergenceDiagnostics(ctx context.Context, lab interoplab.CheckerLab) string {
	probes := []struct {
		label string
		peer  string
		cmd   []string
	}{
		{"frr ipv4 vpn", peerFRR, []string{cmdVtysh, "-c", l3vpnFRRShowIPv4VPN}},
		{"frr ipv6 vpn", peerFRR, []string{cmdVtysh, "-c", frrShowBGPIPv6VPN}},
		{"frr mpls table", peerFRR, []string{cmdVtysh, "-c", "show mpls table"}},
		{"ze show rib", "ze", zeCommand("show rib")},
		{"ze show bgp peer", "ze", zeCommand("show bgp peer")},
		{"ze show network instance", "ze", zeCommand("show network instance")},
		{"ze show doctor", "ze", zeCommand("show doctor")},
	}
	var out textbuf.Buffer
	out.Str("--- l3vpn convergence diagnostics ---")
	for _, p := range probes {
		out.Byte('\n').Str("=== ").Str(p.label).Str(" ===\n")
		ans, qerr := queryAnswered(ctx, lab, p.peer, p.cmd)
		if qerr != nil {
			out.Str("error: ").Err(qerr)
			if ans != "" {
				out.Byte('\n').Str(ans)
			}
			continue
		}
		out.Str(ans)
	}
	return out.String()
}

type frrVRFPathStatus struct {
	Valid bool `json:"valid"`
}

func requireFRRVRFTableRoutes(output, vrf, present, absent string) error {
	var envelope niBGPFRRTableEnvelope
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		return fmt.Errorf("decode FRR VRF %s BGP table: %w", vrf, err)
	}
	raw, ok := envelope.Routes[present]
	if !ok {
		return fmt.Errorf("FRR VRF %s lacks %s", vrf, present)
	}
	var paths []frrVRFPathStatus
	if err := json.Unmarshal(raw, &paths); err != nil {
		return fmt.Errorf("decode FRR VRF %s paths for %s: %w", vrf, present, err)
	}
	hasValid := false
	for _, p := range paths {
		if p.Valid {
			hasValid = true
			break
		}
	}
	if !hasValid {
		return fmt.Errorf("FRR VRF %s prefix %s has %d path(s), none valid (no best path)", vrf, present, len(paths))
	}
	if absent != "" {
		if _, leaked := envelope.Routes[absent]; leaked {
			return fmt.Errorf("FRR VRF %s leaked sibling prefix %s", vrf, absent)
		}
	}
	return nil
}

func waitL3VPNKernelVRFIsolation(ctx context.Context, lab interoplab.CheckerLab) error {
	checks := []struct {
		family, table, vrf, present, absent string
	}{
		{"-4", l3vpnRedTable, l3vpnRedName, l3vpnRedFRRV4Prefix, l3vpnBlueFRRV4Prefix},
		{"-4", l3vpnRedTable, l3vpnRedName, l3vpnOverlapFRRV4Prefix, ""},
		{"-6", l3vpnRedTable, l3vpnRedName, l3vpnRedFRRV6Prefix, l3vpnBlueFRRV6Prefix},
		{"-6", l3vpnRedTable, l3vpnRedName, l3vpnOverlapFRRV6Prefix, ""},
		{"-4", l3vpnBlueTable, l3vpnBlueName, l3vpnBlueFRRV4Prefix, l3vpnRedFRRV4Prefix},
		{"-4", l3vpnBlueTable, l3vpnBlueName, l3vpnOverlapFRRV4Prefix, ""},
		{"-6", l3vpnBlueTable, l3vpnBlueName, l3vpnBlueFRRV6Prefix, l3vpnRedFRRV6Prefix},
		{"-6", l3vpnBlueTable, l3vpnBlueName, l3vpnOverlapFRRV6Prefix, ""},
	}
	for _, c := range checks {
		cmd := []string{"ip", c.family, ipObjectRoute, ipActionShow, ipOptionTable, c.table}
		desc := "Ze kernel VRF " + c.vrf + " holds " + c.present + " with MPLS encap"
		if err := waitPeerVerdict(ctx, lab, "ze", cmd, l3vpnWaitTimeout, time.Second, desc,
			func(output string) error {
				return requireKernelVRFRouteMPLS(output, c.vrf, c.present, c.absent)
			}); err != nil {
			return fmt.Errorf("%w\n%s", err, l3vpnConvergenceDiagnostics(ctx, lab))
		}
	}
	main4, err := lab.Exec(ctx, "ze", []string{"ip", "-4", ipObjectRoute, ipActionShow, ipOptionTable, ipTableMain}, nil)
	if err != nil {
		return err
	}
	for _, forbidden := range []string{l3vpnRedFRRV4Prefix, l3vpnBlueFRRV4Prefix, l3vpnOverlapFRRV4Prefix} {
		if strings.Contains(main4.Stdout, forbidden) {
			return fmt.Errorf("ze kernel main table leaked L3VPN prefix %s", forbidden)
		}
	}
	main6, err := lab.Exec(ctx, "ze", []string{"ip", "-6", ipObjectRoute, ipActionShow, ipOptionTable, ipTableMain}, nil)
	if err != nil {
		return err
	}
	for _, forbidden := range []string{l3vpnRedFRRV6Prefix, l3vpnBlueFRRV6Prefix, l3vpnOverlapFRRV6Prefix} {
		if strings.Contains(main6.Stdout, forbidden) {
			return fmt.Errorf("ze kernel main table leaked L3VPN prefix %s", forbidden)
		}
	}
	return nil
}

func requireKernelVRFRouteMPLS(output, vrf, present, absent string) error {
	var matchedLine string
	for line := range strings.Lines(output) {
		if strings.Contains(line, present) {
			matchedLine = line
			break
		}
	}
	if matchedLine == "" {
		return fmt.Errorf("ze kernel VRF %s table lacks %s", vrf, present)
	}
	if !strings.Contains(matchedLine, "encap mpls") {
		return fmt.Errorf("ze kernel VRF %s route %s lacks MPLS encapsulation: %q", vrf, present, strings.TrimSpace(matchedLine))
	}
	if absent != "" && strings.Contains(output, absent) {
		return fmt.Errorf("ze kernel VRF %s table leaked sibling prefix %s", vrf, absent)
	}
	return nil
}

func l3vpnVRFPingCommand(vrf, src, dst string, count int, timeout string) []string {
	return []string{l3vpnLeBinaryTarget, "test", "fixture", "interop/vrf-ping", vrf, src, dst, strconv.Itoa(count), timeout}
}

func requireL3VPNKernelEndToEndPings(ctx context.Context, lab interoplab.CheckerLab) error {
	pings := []struct {
		peer, vrf, afFlag, src, dst, desc string
	}{
		{"ze", l3vpnRedName, "-4", l3vpnRedZeV4IP, l3vpnRedFRRV4IP, "Ze->FRR VRF red IPv4 distinct"},
		{"ze", l3vpnRedName, "-6", l3vpnRedZeV6IP, l3vpnRedFRRV6IP, "Ze->FRR VRF red IPv6 distinct"},
		{"ze", l3vpnRedName, "-4", l3vpnOverlapZeV4IP, l3vpnOverlapFRRV4IP, "Ze->FRR VRF red IPv4 overlap"},
		{"ze", l3vpnRedName, "-6", l3vpnOverlapZeV6IP, l3vpnOverlapFRRV6IP, "Ze->FRR VRF red IPv6 overlap"},
		{"ze", l3vpnBlueName, "-4", l3vpnBlueZeV4IP, l3vpnBlueFRRV4IP, "Ze->FRR VRF blue IPv4 distinct"},
		{"ze", l3vpnBlueName, "-6", l3vpnBlueZeV6IP, l3vpnBlueFRRV6IP, "Ze->FRR VRF blue IPv6 distinct"},
		{"ze", l3vpnBlueName, "-4", l3vpnOverlapZeV4IP, l3vpnOverlapFRRV4IP, "Ze->FRR VRF blue IPv4 overlap"},
		{"ze", l3vpnBlueName, "-6", l3vpnOverlapZeV6IP, l3vpnOverlapFRRV6IP, "Ze->FRR VRF blue IPv6 overlap"},
		{peerFRR, l3vpnRedName, "-4", l3vpnRedFRRV4IP, l3vpnRedZeV4IP, "FRR->Ze VRF red IPv4 distinct"},
		{peerFRR, l3vpnRedName, "-6", l3vpnRedFRRV6IP, l3vpnRedZeV6IP, "FRR->Ze VRF red IPv6 distinct"},
		{peerFRR, l3vpnBlueName, "-4", l3vpnBlueFRRV4IP, l3vpnBlueZeV4IP, "FRR->Ze VRF blue IPv4 distinct"},
		{peerFRR, l3vpnBlueName, "-6", l3vpnBlueFRRV6IP, l3vpnBlueZeV6IP, "FRR->Ze VRF blue IPv6 distinct"},
	}
	for _, p := range pings {
		cmd := l3vpnVRFPingCommand(p.vrf, p.src, p.dst, 3, "2s")
		if err := waitPeerVerdict(ctx, lab, p.peer, cmd, 30*time.Second, time.Second, p.desc,
			func(_ string) error { return nil }); err != nil {
			return fmt.Errorf("%s (%s -> %s): %w\n%s", p.desc, p.src, p.dst, err, l3vpnDataPlaneDiagnostics(ctx, lab))
		}
	}
	// Negative isolation check: cross-VRF traffic MUST fail.
	for _, isolated := range []struct {
		vrf, src, dst string
	}{
		{l3vpnRedName, l3vpnRedZeV4IP, l3vpnBlueFRRV4IP},
		{l3vpnBlueName, l3vpnBlueZeV4IP, l3vpnRedFRRV4IP},
	} {
		cmd := l3vpnVRFPingCommand(isolated.vrf, isolated.src, isolated.dst, 1, "1s")
		if _, err := lab.Query(ctx, "ze", cmd, nil); err == nil {
			return fmt.Errorf("VRF %s leaked packet to sibling VRF destination %s", isolated.vrf, isolated.dst)
		}
	}
	return nil
}

func l3vpnDataPlaneDiagnostics(ctx context.Context, lab interoplab.CheckerLab) string {
	probes := []struct {
		label string
		peer  string
		cmd   []string
	}{
		{"ze mpls route", "ze", []string{"ip", "-f", ipFamilyMPLS, ipObjectRoute, ipActionShow}},
		{"ze table 1001 v4", "ze", []string{"ip", "-4", ipObjectRoute, ipActionShow, ipOptionTable, l3vpnRedTable}},
		{"ze table 1001 v6", "ze", []string{"ip", "-6", ipObjectRoute, ipActionShow, ipOptionTable, l3vpnRedTable}},
		{"ze sysctl", "ze", []string{"sysctl", "net.mpls.conf.eth0.input", "net.mpls.conf.lo.input", "net.ipv4.conf.all.rp_filter", "net.ipv4.conf.eth0.rp_filter", "net.ipv4.conf.red.rp_filter"}},
		{"frr mpls route", peerFRR, []string{"ip", "-f", ipFamilyMPLS, ipObjectRoute, ipActionShow}},
		{"frr table 1001 v4", peerFRR, []string{"ip", "-4", ipObjectRoute, ipActionShow, ipOptionTable, l3vpnRedTable}},
		{"frr table 1001 v6", peerFRR, []string{"ip", "-6", ipObjectRoute, ipActionShow, ipOptionTable, l3vpnRedTable}},
		{"frr sysctl", peerFRR, []string{"sysctl", "net.mpls.conf.eth0.input", "net.mpls.conf.lo.input", "net.ipv4.conf.all.rp_filter", "net.ipv4.conf.eth0.rp_filter", "net.ipv4.conf.red.rp_filter"}},
		{"frr bgp ipv4 vpn", peerFRR, []string{cmdVtysh, "-c", l3vpnFRRShowIPv4VPN}},
		{"frr bgp ipv6 vpn", peerFRR, []string{cmdVtysh, "-c", frrShowBGPIPv6VPN}},
		{"frr bgp vrf red v4", peerFRR, []string{cmdVtysh, "-c", "show bgp vrf red ipv4 unicast 10.201.1.0/24"}},
		{"frr bgp vrf red v6", peerFRR, []string{cmdVtysh, "-c", "show bgp vrf red ipv6 unicast fd00:201:1::/64"}},
		{"frr bgp nexthop", peerFRR, []string{cmdVtysh, "-c", l3vpnFRRShowNexthop}},
		{"frr bgp vrf red nexthop", peerFRR, []string{cmdVtysh, "-c", "show bgp vrf red nexthop"}},
		{"frr ip route vrf red", peerFRR, []string{cmdVtysh, "-c", "show ip route vrf red"}},
		{"frr ipv6 route vrf red", peerFRR, []string{cmdVtysh, "-c", "show ipv6 route vrf red"}},
		{"frr ip route default", peerFRR, []string{cmdVtysh, "-c", "show ip route 10.255.0.2/32"}},
		{"frr ldp binding", peerFRR, []string{cmdVtysh, "-c", l3vpnFRRShowLDPBinding}},
		{"frr log tail", peerFRR, []string{"sh", "-c", "tail -n 60 " + frrLogPath}},
	}
	var out textbuf.Buffer
	out.Str("--- l3vpn data-plane diagnostics ---")
	for _, p := range probes {
		out.Byte('\n').Str("=== ").Str(p.label).Str(" ===\n")
		ans, qerr := queryAnswered(ctx, lab, p.peer, p.cmd)
		if qerr != nil {
			out.Str("error: ").Err(qerr)
			if ans != "" {
				out.Byte('\n').Str(ans)
			}
			continue
		}
		out.Str(ans)
	}
	return out.String()
}
