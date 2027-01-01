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

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/component/iface"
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

	realVPPCatchAllStageEnv     = "ZE_VPP_IPSEC_CATCHALL_STAGE"
	realVPPCatchAllStageDiscard = "discard"
	realVPPCatchAllStageBypass  = "bypass"
	realVPPCatchAllStageRemove  = "remove"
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
func requireRealVPPSocket(t *testing.T) string {
	t.Helper()
	socket := os.Getenv(realVPPSocketEnv)
	if socket == "" {
		t.Skipf("%s is unset: this probe programs a running VPP (`./le test deployment vpp`)", realVPPSocketEnv)
	}
	return socket
}

func TestVPPRealCleartextProbe(t *testing.T) {
	socket := requireRealVPPSocket(t)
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

	deleteEarlierProbeSPD(t, reader)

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

// deleteEarlierProbeSPD takes the SPD away that TestVPPRealDataplaneInstalls left in
// this VPP for the checks of the lab, which run before this probe. Ze's SPD has one
// number, so VPP refuses the one of this probe while it is there. The delete also takes
// it off its interface.
func deleteEarlierProbeSPD(t *testing.T, ch api.Channel) {
	t.Helper()
	reply := &ipsec.IpsecSpdAddDelReply{}
	err := ch.SendRequest(&ipsec.IpsecSpdAddDel{IsAdd: false, SpdID: VPPSPDID}).ReceiveReply(reply)
	if vppAnswered(err, reply.Retval, api.NO_SUCH_ENTRY) {
		return
	}
	if err != nil {
		t.Fatalf("delete SPD %d of the earlier probe: %v", VPPSPDID, err)
	}
	if reply.Retval != 0 {
		t.Fatalf("delete SPD %d of the earlier probe: retval %d", VPPSPDID, reply.Retval)
	}
}

func realVPPCleartextNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, network, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatalf("ParseCIDR %s: %v", cidr, err)
	}
	return network
}

// TestVPPRealCleartextCatchAllProbe drives the bound-WAN catch-all lifecycle
// against the live VPP SPD created by TestVPPRealCleartextProbe across three
// stages controlled by ZE_VPP_IPSEC_CATCHALL_STAGE ("discard", "bypass", and
// "remove") so internal/le/test/deployment/vppevidencecleartext.go can trace
// unmatched inbound packets after each transition and confirm clean removal.
func TestVPPRealCleartextCatchAllProbe(t *testing.T) {
	socket := requireRealVPPSocket(t)
	ifaceName := os.Getenv(realVPPIfaceEnv)
	if ifaceName == "" {
		t.Fatalf("%s must name the VPP interface holding the cleartext probe SPD", realVPPIfaceEnv)
	}
	spdID := mustReadbackEnvUint32(t, realVPPSPDIDEnv)
	if spdID == 0 {
		t.Fatalf("%s must be non-zero", realVPPSPDIDEnv)
	}
	stage := os.Getenv(realVPPCatchAllStageEnv)
	if stage == "" {
		t.Fatalf("%s must be set to %q, %q, or %q",
			realVPPCatchAllStageEnv, realVPPCatchAllStageDiscard, realVPPCatchAllStageBypass, realVPPCatchAllStageRemove)
	}

	setupRealVPPContext(t, socket)
	b := newRealVPPBackend(t)
	// Close only the channel (never b.Close(), which would delete TestVPPRealCleartextProbe's SPD).
	t.Cleanup(func() {
		b.mu.Lock()
		if b.ch != nil {
			b.ch.Close()
			b.ch = nil
		}
		b.mu.Unlock()
	})

	swIfIndex, err := iface.ResolveVPPIndex(ifaceName)
	if err != nil {
		t.Fatalf("iface.ResolveVPPIndex(%q): %v", ifaceName, err)
	}
	if swIfIndex == 0 {
		t.Fatalf("iface.ResolveVPPIndex(%q) returned 0", ifaceName)
	}
	// Mark spdBound[swIfIndex] = true because TestVPPRealCleartextProbe already
	// bound spdID on ifaceName; otherwise InstallPolicy would re-send
	// IpsecInterfaceAddDelSpd and VPP would refuse with SYSCALL_ERROR_2.
	b.spdID = spdID
	b.policyIface = ifaceName
	b.policySwIfIndex = swIfIndex
	b.spdBound = map[uint32]bool{swIfIndex: true}

	any4 := realVPPCleartextNet(t, "0.0.0.0/0")
	discardParams := SPParams{
		Src:      any4,
		Dst:      any4,
		Dir:      SADirIn,
		IfIndex:  0,
		Action:   SPActionDiscard,
		Role:     PolicyRoleCatchAll,
		Priority: PriorityUnmatched,
		SrcPort:  AnyPortMatch(),
		DstPort:  AnyPortMatch(),
	}
	bypassParams := discardParams
	bypassParams.Action = SPActionBypass

	switch stage {
	case realVPPCatchAllStageDiscard:
		if err := b.CatchAllSupported(); err != nil {
			t.Fatalf("CatchAllSupported(): %v", err)
		}
		if err := b.InstallPolicy(discardParams); err != nil {
			t.Fatalf("InstallPolicy(PolicyRoleCatchAll discard): %v", err)
		}
		pols, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after discard catch-all install: %v", err)
		}
		got := requireOneRealVPPCatchAll(t, pols, ifaceName)
		if got.Role != PolicyRoleCatchAll {
			t.Fatalf("catch-all Role = %v, want PolicyRoleCatchAll", got.Role)
		}
		if got.Action != SPActionDiscard {
			t.Fatalf("catch-all Action = %v, want SPActionDiscard", got.Action)
		}
		if got.Priority != int(PriorityUnmatched) {
			t.Fatalf("catch-all Priority = %d, want %d", got.Priority, int(PriorityUnmatched))
		}
		fmt.Printf("%s catchall-discard-ok\n", vppcleartext.ReportPrefix)

	case realVPPCatchAllStageBypass:
		polsBefore, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies before bypass upsert: %v", err)
		}
		prev := requireOneRealVPPCatchAll(t, polsBefore, ifaceName)
		if prev.Action != SPActionDiscard {
			t.Fatalf("pre-upsert catch-all Action = %v, want SPActionDiscard", prev.Action)
		}
		seedRealVPPCatchAllEntry(t, b, discardParams)
		if err := b.InstallPolicy(bypassParams); err != nil {
			t.Fatalf("InstallPolicy(PolicyRoleCatchAll bypass upsert): %v", err)
		}
		polsAfter, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after bypass upsert: %v", err)
		}
		got := requireOneRealVPPCatchAll(t, polsAfter, ifaceName)
		if got.Role != PolicyRoleCatchAll {
			t.Fatalf("upserted catch-all Role = %v, want PolicyRoleCatchAll", got.Role)
		}
		if got.Action != SPActionBypass {
			t.Fatalf("upserted catch-all Action = %v, want SPActionBypass", got.Action)
		}
		if got.Priority != int(PriorityUnmatched) {
			t.Fatalf("upserted catch-all Priority = %d, want %d", got.Priority, int(PriorityUnmatched))
		}
		fmt.Printf("%s catchall-bypass-ok\n", vppcleartext.ReportPrefix)

	case realVPPCatchAllStageRemove:
		polsBefore, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies before catch-all remove: %v", err)
		}
		prev := requireOneRealVPPCatchAll(t, polsBefore, ifaceName)
		if prev.Action != SPActionBypass {
			t.Fatalf("pre-remove catch-all Action = %v, want SPActionBypass", prev.Action)
		}
		seedRealVPPCatchAllEntry(t, b, bypassParams)
		if err := b.RemovePolicyParams(bypassParams); err != nil {
			t.Fatalf("RemovePolicyParams(PolicyRoleCatchAll): %v", err)
		}
		polsAfter, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after catch-all remove: %v", err)
		}
		for i := range polsAfter {
			p := polsAfter[i]
			if p.Role == PolicyRoleCatchAll {
				t.Fatalf("found surviving PolicyRoleCatchAll entry after RemovePolicyParams: %+v", p)
			}
			if isRealVPPCatchAllEntry(p, ifaceName) {
				t.Fatalf("found surviving wildcard catch-all entry after RemovePolicyParams: %+v", p)
			}
		}
		fmt.Printf("%s catchall-remove-ok\n", vppcleartext.ReportPrefix)

	default:
		t.Fatalf("unknown %s %q", realVPPCatchAllStageEnv, stage)
	}
}

func seedRealVPPCatchAllEntry(t *testing.T, b *vppBackend, p SPParams) {
	t.Helper()
	entry, err := vppSPDSelector(p)
	if err != nil {
		t.Fatalf("vppSPDSelector: %v", err)
	}
	entry.SpdID = b.spdID
	b.mu.Lock()
	b.spdEntries = []ipsec_types.IpsecSpdEntryV2{entry}
	b.spdMeta = map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta{
		entry: vppSPDEntryMetaFor(p),
	}
	b.mu.Unlock()
}

func isRealVPPCatchAllEntry(p PolicyInfo, ifaceName string) bool {
	if p.SPDName() != ifaceName {
		return false
	}
	if p.Dir != SADirIn {
		return false
	}
	if p.Priority != int(PriorityUnmatched) {
		return false
	}
	if p.UpperProto != 0 {
		return false
	}
	if !p.SrcPort.IsAny() {
		return false
	}
	if !p.DstPort.IsAny() {
		return false
	}
	if p.Src == nil {
		return false
	}
	if p.Dst == nil {
		return false
	}
	if p.Src.String() != "0.0.0.0/0" {
		return false
	}
	return p.Dst.String() == "0.0.0.0/0"
}

func requireOneRealVPPCatchAll(t *testing.T, pols []PolicyInfo, ifaceName string) PolicyInfo {
	t.Helper()
	var matches []PolicyInfo
	for i := range pols {
		if isRealVPPCatchAllEntry(pols[i], ifaceName) {
			matches = append(matches, pols[i])
		}
	}
	if len(matches) != 1 {
		t.Fatalf("ListPolicies catch-all count on %s = %d, want 1", ifaceName, len(matches))
	}
	return matches[0]
}
