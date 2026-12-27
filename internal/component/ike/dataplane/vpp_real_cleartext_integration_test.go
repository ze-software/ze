// MEASURES: what a REAL VPP does with cleartext, bare ESP, RFC 3948 UDP-4500
// encapsulated ESP, AH, IKE UDP 500/4500, and transit ESP packets arriving on
// an interface whose SPD holds inbound PROTECT, DISCARD, and BYPASS entries
// plus the backend's IKE UDP 500/4500 BYPASS entries, and with dual-form ESP
// reception across both inbound tunnel-mode SA configurations Ze's IKE engine
// installs (UDPEncap: false and UDPEncap: true, both with AcceptBothESPForms:
// true). This test resolves the named WAN interface via the real "vpp" iface
// backend (iface.ResolveVPPIndex), binds Ze's SPD through SetPolicyInterface,
// installs all policies with IfIndex: 0 (IKE-shaped), verifies the binding
// through IpsecSpdInterfaceDump, and leaves the state installed for
// internal/le/test/deployment/vppevidencecleartext.go (`./le test deployment vpp`).
// PREVENTS: RFC 4301 Section 5.2 and RFC 3948 / RFC 7296 Section 2.23 claims
// about VPP inbound and dual-form ESP processing that rest on a reading of
// VPP's source alone.

//go:build ze_vpp && integration

package dataplane

import (
	"fmt"
	"net"
	"os"
	"testing"

	"github.com/ze-software/ze/internal/test/vppcleartext"
)

// Transit ESP selectors used by AC-10 to prove equal-priority DISCARD beats
// BYPASS (and transit ESP not addressed to vppcleartext.Host matches operator
// BYPASS/DISCARD in priority order). The two source ranges overlap on
// 100.64.49.128/25 without sharing an identical selector, so VPP's upsert does
// not coalesce them.
const (
	realVPPTransitDst        = "100.64.50.0/24"
	realVPPTransitBypassSrc  = "100.64.49.0/24"
	realVPPTransitDiscardSrc = "100.64.49.128/25"
)

// TestVPPRealCleartextProbe resolves the named VPP interface ZE_VPP_IPSEC_INTERFACE
// through the live "vpp" iface backend, binds Ze's SPD through
// SetPolicyInterface, and installs (with IfIndex: 0) two inbound tunnel-mode
// SAs with AcceptBothESPForms: true for dual-form ESP reception (SA #1 with
// UDPEncap: false for 100.64.46.0/24 and SA #2 with UDPEncap: true on port
// 4500 for 100.64.52.0/24), their inbound PROTECT policies, the AC-8/AC-9
// inbound DISCARD (100.64.47.0/24) and BYPASS (100.64.48.0/24) entries toward
// 100.64.45.0/24, and the two AC-10 overlapping transit entries (BYPASS
// 100.64.49.0/24 and equal-priority DISCARD 100.64.49.128/25 toward
// 100.64.50.0/24).
//
// SetPolicyInterface and the PROTECT entry install Ze's four IKE UDP 500/4500
// BYPASS entries for vppcleartext.Host (100.64.45.1). Under patch 0109,
// inbound BYPASS/DISCARD honor protocol and L4 ports, so SA-less ESP and AH
// addressed to 100.64.45.1 never match those IKE BYPASS entries while UDP 500
// and RFC 3948 UDP 4500 IKE/keepalive packets do.
//
// It leaves everything installed and prints the SPD id and resolved
// sw_if_index because the measurement runs against VPP after this process exits.
func TestVPPRealCleartextProbe(t *testing.T) {
	socket := os.Getenv(realVPPSocketEnv)
	if socket == "" {
		t.Skipf("%s is unset: this probe programs a running VPP (`./le test deployment vpp`)", realVPPSocketEnv)
	}
	ifaceName := os.Getenv(realVPPIfaceEnv)
	if ifaceName == "" {
		t.Fatalf("%s must name the VPP interface to bind the SPD to", realVPPIfaceEnv)
	}

	conn := setupRealVPPContext(t, socket)
	reader, err := conn.NewChannel()
	if err != nil {
		t.Fatalf("VPP readback api channel: %v", err)
	}
	defer reader.Close()

	// Close is deliberately not called: it would delete the SPD the measurement reads.
	b := newRealVPPBackend(t)
	if err := b.SetPolicyInterface(ifaceName); err != nil {
		t.Fatalf("SetPolicyInterface(%q) against real VPP: %v", ifaceName, err)
	}
	if b.policySwIfIndex == 0 {
		t.Fatalf("SetPolicyInterface(%q) left policySwIfIndex == 0", ifaceName)
	}
	realVPPAssertSPDBoundOnly(t, reader, b.spdID, b.policySwIfIndex)

	encKey := vppcleartext.Key()
	tunnelRemote, tunnelLocal := net.ParseIP(vppcleartext.TunnelRemote), net.ParseIP(vppcleartext.Host)
	sa := SAParams{
		SPI:                vppcleartext.SPI,
		Src:                tunnelRemote,
		Dst:                tunnelLocal,
		Dir:                SADirIn,
		Proto:              ProtoESP,
		Mode:               ModeTunnel,
		ReplayWin:          32,
		EncAlgo:            algoAES256GCM,
		EncKey:             encKey[:],
		IsAEAD:             true,
		AcceptBothESPForms: true,
	}
	if err := b.InstallSA(sa); err != nil {
		t.Fatalf("InstallSA inbound against a real VPP: %v", err)
	}

	udpEncapRemote := net.ParseIP(vppcleartext.UDPEncapTunnelRemote)
	saUDPEncap := SAParams{
		SPI:                vppcleartext.UDPEncapSPI,
		Src:                udpEncapRemote,
		Dst:                tunnelLocal,
		Dir:                SADirIn,
		Proto:              ProtoESP,
		Mode:               ModeTunnel,
		ReplayWin:          32,
		EncAlgo:            algoAES256GCM,
		EncKey:             encKey[:],
		IsAEAD:             true,
		UDPEncap:           true,
		UDPEncapSPort:      4500,
		UDPEncapDPort:      4500,
		AcceptBothESPForms: true,
	}
	if err := b.InstallSA(saUDPEncap); err != nil {
		t.Fatalf("InstallSA inbound udp-encap against a real VPP: %v", err)
	}

	local := realVPPCleartextNet(t, vppcleartext.Local)
	protect := SPParams{
		Src:       realVPPCleartextNet(t, vppcleartext.Protect),
		Dst:       local,
		Dir:       SADirIn,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		IfIndex:   0,
		Action:    SPActionProtect,
		Priority:  PriorityChildSA,
		TunnelSrc: tunnelRemote,
		TunnelDst: tunnelLocal,
		SAID:      vppcleartext.SPI,
	}
	if err := b.InstallPolicy(protect); err != nil {
		t.Fatalf("InstallPolicy inbound protect against a real VPP: %v", err)
	}
	protectUDPEncap := SPParams{
		Src:       realVPPCleartextNet(t, vppcleartext.UDPEncapProtect),
		Dst:       local,
		Dir:       SADirIn,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		IfIndex:   0,
		Action:    SPActionProtect,
		Priority:  PriorityChildSA,
		TunnelSrc: udpEncapRemote,
		TunnelDst: tunnelLocal,
		SAID:      vppcleartext.UDPEncapSPI,
	}
	if err := b.InstallPolicy(protectUDPEncap); err != nil {
		t.Fatalf("InstallPolicy inbound udp-encap protect against a real VPP: %v", err)
	}
	discard := SPParams{
		Src:      realVPPCleartextNet(t, vppcleartext.Discard),
		Dst:      local,
		Dir:      SADirIn,
		IfIndex:  0,
		Action:   SPActionDiscard,
		Priority: testOperatorOrder,
	}
	if err := b.InstallPolicy(discard); err != nil {
		t.Fatalf("InstallPolicy inbound discard against a real VPP: %v", err)
	}
	bypass := SPParams{
		Src:      realVPPCleartextNet(t, vppcleartext.Bypass),
		Dst:      local,
		Dir:      SADirIn,
		IfIndex:  0,
		Action:   SPActionBypass,
		Priority: testOperatorOrder,
	}
	if err := b.InstallPolicy(bypass); err != nil {
		t.Fatalf("InstallPolicy inbound bypass against a real VPP: %v", err)
	}

	// AC-10 transit ESP priority tie: BYPASS covers 100.64.49.0/24 -> 100.64.50.0/24
	// and equal-priority DISCARD covers 100.64.49.128/25 -> 100.64.50.0/24.
	transitDst := realVPPCleartextNet(t, realVPPTransitDst)
	if err := b.InstallPolicy(SPParams{
		Src:      realVPPCleartextNet(t, realVPPTransitBypassSrc),
		Dst:      transitDst,
		Dir:      SADirIn,
		IfIndex:  0,
		Action:   SPActionBypass,
		Priority: testOperatorOrder,
	}); err != nil {
		t.Fatalf("InstallPolicy inbound transit bypass against a real VPP: %v", err)
	}
	if err := b.InstallPolicy(SPParams{
		Src:      realVPPCleartextNet(t, realVPPTransitDiscardSrc),
		Dst:      transitDst,
		Dir:      SADirIn,
		IfIndex:  0,
		Action:   SPActionDiscard,
		Priority: testOperatorOrder,
	}); err != nil {
		t.Fatalf("InstallPolicy inbound transit discard against a real VPP: %v", err)
	}

	realVPPAssertSPDBoundOnly(t, reader, b.spdID, b.policySwIfIndex)
	fmt.Printf("%s spd-id=%d\n", vppcleartext.ReportPrefix, b.spdID)
	fmt.Printf("%s sw-if-index=%d\n", vppcleartext.ReportPrefix, b.policySwIfIndex)
}

func realVPPCleartextNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, network, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatalf("ParseCIDR %s: %v", cidr, err)
	}
	return network
}
