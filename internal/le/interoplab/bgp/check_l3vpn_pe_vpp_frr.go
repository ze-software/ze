// Design: docs/architecture/testing/interop.md -- RFC 4364 / RFC 4659 dual-stack L3VPN PE interop on VPP v26.06 against FRR 10.7.1.
// Related: register_l3vpn_pe_vpp_frr.go -- VLAN link, kernel capabilities, and peer prep registration.
// Related: prepare_l3vpn_pe_vpp_frr.go -- VPP deployment container and af_packet setup.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// checkL3VPNPEVPPFRR validates RFC 4364 and RFC 4659 L3VPN PE behavior on VPP
// v26.06 against FRR 10.7.1. It checks LDP, VPNv4/VPNv6 BGP, DEAG OpPop, VPP
// VRF MPLS push, and VPP pings.
//
// MUTATION: revert RT import or omit VPP DEAG table preservation. VPP tables
// 1001 and 1002 miss remote prefixes or DEAG targets (assertions 3 and 4).
// End-to-end VRF pings fail (assertion 5).
func checkL3VPNPEVPPFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, l3vpnPEVPPFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("l3vpn-pe-vpp-frr requires an IPv4 lab subnet"))
	}
	if !check.Network.IPv6.IsValid() {
		return fail(1, errors.New("l3vpn-pe-vpp-frr requires an IPv6 lab subnet"))
	}

	// RFC4364-4.3.2-1: L3VPN PE on VPP MUST establish an operational LDP
	// session with the remote FRR PE across LCP TAP bb0 <-> eth1.
	if err := waitL3VPNLDPOperational(ctx, check.Lab, l3vpnVPPBackboneZeIP, l3vpnVPPBackboneFRRIP); err != nil {
		return fail(1, err)
	}

	// RFC4364-4.3.3-1: MP-BGP VPNv4 and RFC4659-3.2-1 VPNv6 session MUST reach
	// Established on both Ze and FRR with both VPN families negotiated.
	if err := waitL3VPNBGPEstablished(ctx, check.Lab, l3vpnFRRLoopbackIP, l3vpnZeLoopbackIP); err != nil {
		return fail(2, err)
	}

	// RFC4364-4.1-1 / RFC4659-3.2-1: `show mpls forwarding` and VPP's own
	// `vppctl show mpls fib` MUST confirm both LDP labels and per-(VRF, AF)
	// DEAG OpPop entries for red (1001) and blue (1002).
	if err := waitL3VPNVPPDEAGPop(ctx, check.Lab); err != nil {
		return fail(3, err)
	}

	// RFC4364-4.3.1-1 / RFC4659-3.2.1.2-1: FRR VRFs and VPP IPv4/IPv6 FIB
	// tables 1001/1002 MUST converge with MPLS label imposition and strict VRF
	// isolation (no cross-VRF or table-0 leaks).
	if err := waitL3VPNFRRVRFConvergence(ctx, check.Lab); err != nil {
		return fail(4, err)
	}
	if err := waitL3VPNVPPFIBIsolation(ctx, check.Lab); err != nil {
		return fail(4, err)
	}

	// RFC4364-4.3.2-1 / RFC4659-4-1: Real end-to-end IPv4 and IPv6 ICMP
	// traffic from FRR's red and blue VRFs MUST traverse MPLS through VPP
	// (distinct and overlapping customer targets) and fail across VRFs.
	if err := requireL3VPNVPPEndToEndPings(ctx, check.Lab); err != nil {
		return fail(5, err)
	}
	return nil
}

func vppctlCommand(args ...string) []string {
	cmd := make([]string, 0, 3+len(args))
	cmd = append(cmd, l3vpnVPPCtlBin, "-s", l3vpnVPPCLISocket)
	return append(cmd, args...)
}

func waitL3VPNVPPDEAGPop(ctx context.Context, lab interoplab.CheckerLab) error {
	var labels l3vpnMPLSLabels
	if err := waitPeerVerdict(ctx, lab, "ze", zeCommand("show mpls forwarding"),
		l3vpnWaitTimeout, time.Second, "Ze VPP MPLS forwarding holds LDP and red/blue VRF OpPop labels",
		func(output string) error {
			parsed, err := requireZeMPLSForwardingL3VPN(output, 1001, 1002)
			if err != nil {
				return err
			}
			labels = parsed
			return nil
		}); err != nil {
		return err
	}
	for _, label := range append(append([]int(nil), labels.redPop...), labels.bluePop...) {
		var labelBuf textbuf.Buffer
		labelText := labelBuf.Int(int64(label)).String()
		if err := waitPeerVerdict(ctx, lab, "ze", vppctlCommand(ipActionShow, "mpls", vppCommandFIB, labelText),
			30*time.Second, time.Second, "vppctl show mpls fib "+labelText+" confirms DEAG pop",
			func(output string) error {
				return requireVPPDEAGEntry(output, labelText)
			}); err != nil {
			return err
		}
	}
	return nil
}

func requireVPPDEAGEntry(output, labelText string) error {
	if !strings.Contains(output, labelText+":eos") {
		return fmt.Errorf("VPP MPLS FIB lacks %s:eos entry", labelText)
	}
	if !strings.Contains(output, "deag") {
		return fmt.Errorf("VPP MPLS FIB entry %s is not a DEAG lookup", labelText)
	}
	if !strings.Contains(output, "ip4") && !strings.Contains(output, vppFamilyIP6) {
		return fmt.Errorf("VPP MPLS FIB DEAG entry %s names neither ip4 nor ip6 payload table", labelText)
	}
	return nil
}

func waitL3VPNVPPFIBIsolation(ctx context.Context, lab interoplab.CheckerLab) error {
	checks := []struct {
		vppFamily, table, present, absent string
	}{
		{"ip", l3vpnRedTable, l3vpnRedFRRV4Prefix, l3vpnBlueFRRV4Prefix},
		{"ip", l3vpnRedTable, l3vpnOverlapFRRV4Prefix, ""},
		{vppFamilyIP6, l3vpnRedTable, l3vpnRedFRRV6Prefix, l3vpnBlueFRRV6Prefix},
		{vppFamilyIP6, l3vpnRedTable, l3vpnOverlapFRRV6Prefix, ""},
		{"ip", l3vpnBlueTable, l3vpnBlueFRRV4Prefix, l3vpnRedFRRV4Prefix},
		{"ip", l3vpnBlueTable, l3vpnOverlapFRRV4Prefix, ""},
		{vppFamilyIP6, l3vpnBlueTable, l3vpnBlueFRRV6Prefix, l3vpnRedFRRV6Prefix},
		{vppFamilyIP6, l3vpnBlueTable, l3vpnOverlapFRRV6Prefix, ""},
	}
	for _, c := range checks {
		cmd := vppctlCommand(ipActionShow, c.vppFamily, vppCommandFIB, ipOptionTable, c.table)
		desc := "VPP " + c.vppFamily + " table " + c.table + " holds " + c.present + " with MPLS label push"
		if err := waitPeerVerdict(ctx, lab, "ze", cmd, l3vpnWaitTimeout, time.Second, desc,
			func(output string) error {
				return requireVPPFIBRouteMPLS(output, c.table, c.present, c.absent)
			}); err != nil {
			return fmt.Errorf("%w\n%s", err, l3vpnConvergenceDiagnostics(ctx, lab))
		}
	}
	// Default VPP table 0 MUST hold no customer VRF prefixes.
	for _, famCheck := range []struct {
		vppFamily string
		forbidden []string
	}{
		{"ip", []string{l3vpnRedZeV4Prefix, l3vpnBlueZeV4Prefix, l3vpnRedFRRV4Prefix, l3vpnBlueFRRV4Prefix, l3vpnOverlapFRRV4Prefix}},
		{vppFamilyIP6, []string{l3vpnRedZeV6Prefix, l3vpnBlueZeV6Prefix, l3vpnRedFRRV6Prefix, l3vpnBlueFRRV6Prefix, l3vpnOverlapFRRV6Prefix}},
	} {
		out, err := lab.Query(ctx, "ze", vppctlCommand(ipActionShow, famCheck.vppFamily, vppCommandFIB, ipOptionTable, "0"), nil)
		if err != nil {
			return err
		}
		for _, prefix := range famCheck.forbidden {
			if strings.Contains(out, prefix) {
				return fmt.Errorf("VPP table 0 (%s) leaked customer VRF prefix %s", famCheck.vppFamily, prefix)
			}
		}
	}
	return nil
}

func requireVPPFIBRouteMPLS(output, table, present, absent string) error {
	block := vppFIBEntryBlock(output, present)
	if block == "" {
		return fmt.Errorf("VPP FIB table %s lacks %s", table, present)
	}
	if !strings.Contains(block, "mpls") {
		return fmt.Errorf("VPP FIB table %s route %s lacks MPLS label push", table, present)
	}
	if absent != "" && strings.Contains(output, absent) {
		return fmt.Errorf("VPP FIB table %s leaked sibling prefix %s", table, absent)
	}
	return nil
}

// vppFIBEntryBlock returns the single VPP FIB entry block starting with an
// unindented header line containing prefix through its indented via/path lines.
func vppFIBEntryBlock(output, prefix string) string {
	var block textbuf.Buffer
	capturing := false
	for line := range strings.Lines(output) {
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		if !indented {
			if capturing {
				break
			}
			if strings.Contains(line, prefix) {
				capturing = true
				block.Str(line)
			}
			continue
		}
		if capturing {
			block.Str(line)
		}
	}
	return block.String()
}

func requireL3VPNVPPEndToEndPings(ctx context.Context, lab interoplab.CheckerLab) error {
	pings := []struct {
		vrf, afFlag, src, dst, desc string
	}{
		{l3vpnRedName, "-4", l3vpnRedFRRV4IP, l3vpnRedZeV4IP, "FRR->ZeVPP VRF red IPv4 distinct"},
		{l3vpnRedName, "-6", l3vpnRedFRRV6IP, l3vpnRedZeV6IP, "FRR->ZeVPP VRF red IPv6 distinct"},
		{l3vpnRedName, "-4", l3vpnOverlapFRRV4IP, l3vpnOverlapZeV4IP, "FRR->ZeVPP VRF red IPv4 overlap"},
		{l3vpnRedName, "-6", l3vpnOverlapFRRV6IP, l3vpnOverlapZeV6IP, "FRR->ZeVPP VRF red IPv6 overlap"},
		{l3vpnBlueName, "-4", l3vpnBlueFRRV4IP, l3vpnBlueZeV4IP, "FRR->ZeVPP VRF blue IPv4 distinct"},
		{l3vpnBlueName, "-6", l3vpnBlueFRRV6IP, l3vpnBlueZeV6IP, "FRR->ZeVPP VRF blue IPv6 distinct"},
		{l3vpnBlueName, "-4", l3vpnOverlapFRRV4IP, l3vpnOverlapZeV4IP, "FRR->ZeVPP VRF blue IPv4 overlap"},
		{l3vpnBlueName, "-6", l3vpnOverlapFRRV6IP, l3vpnOverlapZeV6IP, "FRR->ZeVPP VRF blue IPv6 overlap"},
	}
	for _, p := range pings {
		cmd := []string{"ip", l3vpnIPVRF, l3vpnIPVRFExec, p.vrf, cmdPing, p.afFlag, "-n", "-c", "3", "-W", "2", "-I", p.src, p.dst}
		if err := waitPeerVerdict(ctx, lab, peerFRR, cmd, 30*time.Second, time.Second, p.desc,
			func(_ string) error { return nil }); err != nil {
			return fmt.Errorf("%s (%s -> %s): %w", p.desc, p.src, p.dst, err)
		}
	}
	// Negative isolation check: cross-VRF probes MUST fail across VPP VRFs.
	for _, isolated := range []struct {
		vrf, src, dst string
	}{
		{l3vpnRedName, l3vpnRedFRRV4IP, l3vpnBlueZeV4IP},
		{l3vpnBlueName, l3vpnBlueFRRV4IP, l3vpnRedZeV4IP},
	} {
		cmd := []string{"ip", l3vpnIPVRF, l3vpnIPVRFExec, isolated.vrf, cmdPing, "-4", "-n", "-c", "1", "-W", "1", "-I", isolated.src, isolated.dst}
		if _, err := lab.Query(ctx, peerFRR, cmd, nil); err == nil {
			return fmt.Errorf("FRR VRF %s reached VPP sibling VRF target %s", isolated.vrf, isolated.dst)
		}
	}
	return nil
}
