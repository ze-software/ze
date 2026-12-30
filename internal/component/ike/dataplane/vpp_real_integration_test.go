// VALIDATES: the VPP IPsec backend against a REAL VPP. It starts an external
// VPPManager, loads the real "vpp" iface backend, resolves the named WAN
// interface through iface.ResolveVPPIndex (SetPolicyInterface), installs every
// policy with IfIndex 0 (IKE-shaped), and proves against live VPP dumps:
//   - AC-1 & AC-4: SPD bound to the resolved sw_if_index (IpsecSpdInterfaceDump)
//   - AC-6: IKE UDP 500/4500 bypass entries present at WAN SPD bind before any
//     PROTECT entry, and operator BYPASS/DISCARD entries in that same WAN SPD
//   - AC-7: SetPolicyInterface rebinding the SPD to a second interface and back
//   - AC-5: make-before-break Child SA rekey (outbound upsert, inbound PROTECT
//     coexistence per RFC 7296 Section 2.8.1, and RemoveSA retiring SA #1 and
//     its PROTECT entry cleanly without RemovePolicyParams)
//   - Close teardown leaving zero Ze SAs, zero Ze SPD entries, and an unbound WAN
//
// internal/le/test/deployment/vppevidencerun.go runs this probe inside a
// container and then checks persistent VPP state through vppctl.
// PREVENTS: a green unit suite standing in for a working backend. Every unit
// test agrees with the generated binapi by construction; only a running VPP can
// prove binary API acceptance, interface resolution, SPD binding, and rekey
// teardown across the real socket boundary (ai/rules/testing.md).

//go:build ze_vpp && integration

package dataplane

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	_ "github.com/ze-software/ze/internal/plugins/iface/vpp" // registers the real "vpp" iface backend for live iface.ResolveVPPIndex
)

// The VPP API socket and the logical VPP interface names to bind Ze's SPD to.
// Both are absent outside `./le test deployment vpp`, so the test skips.
const (
	realVPPSocketEnv    = "ZE_VPP_IPSEC_API_SOCKET"
	realVPPIfaceEnv     = "ZE_VPP_IPSEC_INTERFACE"
	realVPPAltIfaceEnv  = "ZE_VPP_IPSEC_ALT_INTERFACE"
	realVPPReportPrefix = "ze-vpp-ipsec:"
	realVPPBypassCIDR   = "203.0.113.0/24"
)

// The values the vppctl assertions look for. The salt is the last four octets of the
// AEAD key material, so a backend that sent the whole 36 octets as the key, or a zero
// salt, reports a different number.
var (
	realVPPSPI        = uint32(0x11223344)
	realVPPInboundSPI = uint32(0x55667788)
	realVPPSalt       = []byte{0xde, 0xad, 0xbe, 0xef}
	realVPPLocal      = net.ParseIP("192.0.2.1")
	realVPPRemote     = net.ParseIP("198.51.100.1")
)

// Distinct SPIs for the cleanup and rekey half so it never collides with the
// persistent AEAD SAs installed afterwards.
const (
	realVPPRekeyOutSPI1 = uint32(0x0bad0001)
	realVPPRekeyInSPI1  = uint32(0x0bad0002)
	realVPPRekeyInSPI2  = uint32(0x0bad0003)
	realVPPClosedSPI    = uint32(0x0badcafe)
	realVPPESNOutSPI    = uint32(0x0e500001)
	realVPPESNInSPI     = uint32(0x0e500002)
	realVPPNoESNOutSPI  = uint32(0x0e500003)
)

// setupRealVPPContext starts an external VPPManager against socket and loads
// the real "vpp" iface backend so newVPPBackend, iface.ResolveVPPIndex, and
// iface.Addresses run against the live VPP binary API socket.
func setupRealVPPContext(t *testing.T, socket string) *vppcomp.Connector {
	t.Helper()
	settings := &vppcomp.VPPSettings{
		Enabled:   true,
		APISocket: socket,
		Memory:    vppcomp.MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
		Stats:     vppcomp.StatsSettings{SegmentSize: "512M", SocketPath: "/run/vpp/stats.sock", PollInterval: 30},
	}
	mgr := vppcomp.NewVPPManager(settings, t.TempDir(), "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- mgr.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Logf("VPPManager stopped: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Errorf("VPPManager did not stop within 15s")
		}
	})

	conn := mgr.GetConnector()
	waitCtx, waitCancel := context.WithTimeout(ctx, 30*time.Second)
	defer waitCancel()
	if err := conn.WaitConnected(waitCtx, 30*time.Second); err != nil {
		t.Fatalf("connect to VPP at %s: %v", socket, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for vppcomp.GetActiveConnector() == nil {
		if !time.Now().Before(deadline) {
			t.Fatalf("vppcomp.GetActiveConnector() stayed nil after connecting to VPP at %s", socket)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := iface.LoadBackend("vpp"); err != nil {
		t.Fatalf("load real vpp iface backend: %v", err)
	}
	// Registered after VPPManager stop so LIFO t.Cleanup closes the iface
	// backend while the GoVPP connection is still alive.
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Errorf("close vpp iface backend: %v", err)
		}
	})
	return conn
}

// newRealVPPBackend constructs the shipped *vppBackend wired to the live
// VPPManager connector and real iface.ResolveVPPIndex / iface.Addresses.
func newRealVPPBackend(t *testing.T) *vppBackend {
	t.Helper()
	dp, err := newVPPBackend()
	if err != nil {
		t.Fatalf("newVPPBackend against live VPP: %v", err)
	}
	b, ok := dp.(*vppBackend)
	if !ok {
		t.Fatalf("newVPPBackend returned %T, want *vppBackend", dp)
	}
	return b
}

// TestVPPRealDataplaneInstalls programs a running VPP using named WAN interface
// resolution (SetPolicyInterface) and IKE-shaped policies (IfIndex: 0).
func TestVPPRealDataplaneInstalls(t *testing.T) {
	socket := os.Getenv(realVPPSocketEnv)
	if socket == "" {
		t.Skipf("%s is unset: this test programs a running VPP (`./le test deployment vpp`)", realVPPSocketEnv)
	}
	ifaceName := os.Getenv(realVPPIfaceEnv)
	if ifaceName == "" {
		t.Fatalf("%s must name the VPP WAN interface to bind the SPD to", realVPPIfaceEnv)
	}
	altIfaceName := os.Getenv(realVPPAltIfaceEnv)

	conn := setupRealVPPContext(t, socket)
	reader, err := conn.NewChannel()
	if err != nil {
		t.Fatalf("VPP readback api channel: %v", err)
	}
	defer reader.Close()

	// The CLEANUP + REKEY + REBIND + OPERATOR-SPD half runs FIRST against the
	// same VPP and leaves zero state behind. Everything the persistent install
	// half programs below must survive this process for vppctl assertions.
	realVPPCloseRemovesWhatItInstalled(t, reader, ifaceName, altIfaceName)
	realVPPESNInstallAndReadback(t, reader, socket)

	b := newRealVPPBackend(t)
	if err := b.SetPolicyInterface(ifaceName); err != nil {
		t.Fatalf("SetPolicyInterface(%q) against real VPP: %v", ifaceName, err)
	}
	if b.policySwIfIndex == 0 {
		t.Fatalf("SetPolicyInterface(%q) left policySwIfIndex == 0", ifaceName)
	}
	realVPPAssertSPDBoundOnly(t, reader, b.spdID, b.policySwIfIndex)

	// One AEAD SA. AES-GCM-256 KEYMAT is the 32 octet cipher key followed by the four
	// octet salt (RFC 4106 Section 8.1), and VPP takes the two in separate fields.
	encKey := make([]byte, 32, 36)
	for i := range encKey {
		encKey[i] = byte(i)
	}
	sa := SAParams{
		SPI:       realVPPSPI,
		Src:       realVPPLocal,
		Dst:       realVPPRemote,
		Dir:       SADirOut,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		ReplayWin: 32,
		EncAlgo:   algoAES256GCM,
		EncKey:    append(encKey, realVPPSalt...),
		IsAEAD:    true,
	}
	if err := b.InstallSA(sa); err != nil {
		t.Fatalf("InstallSA against a real VPP: %v", err)
	}
	identity, err := saIdentityOf(sa.SPI, sa.Dst, sa.Proto)
	if err != nil {
		t.Fatalf("saIdentityOf: %v", err)
	}
	fmt.Printf("%s sad-id=%d\n", realVPPReportPrefix, b.sadIDs[identity])

	// The INBOUND half of the same pair, so `show ipsec sa` reports what VPP does with
	// IPSEC_API_SAD_FLAG_IS_INBOUND (vppSAFlags, vpp.go).
	inbound := sa
	inbound.SPI = realVPPInboundSPI
	inbound.Src, inbound.Dst = realVPPRemote, realVPPLocal
	inbound.Dir = SADirIn
	if err := b.InstallSA(inbound); err != nil {
		t.Fatalf("InstallSA inbound against a real VPP: %v", err)
	}

	// Two OUTBOUND policies with IfIndex: 0 (IKE-shaped) whose Ze priorities differ.
	// Both land in the WAN SPD bound by SetPolicyInterface above.
	_, protectSrc, err := net.ParseCIDR("192.0.2.0/24")
	if err != nil {
		t.Fatalf("ParseCIDR: %v", err)
	}
	_, protectDst, err := net.ParseCIDR("198.51.100.0/24")
	if err != nil {
		t.Fatalf("ParseCIDR: %v", err)
	}
	protect := SPParams{
		Src:       protectSrc,
		Dst:       protectDst,
		Dir:       SADirOut,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		IfIndex:   0,
		Action:    SPActionProtect,
		Priority:  PriorityChildSA,
		TunnelSrc: realVPPLocal,
		TunnelDst: realVPPRemote,
		SAID:      realVPPSPI,
	}
	if err := b.InstallPolicy(protect); err != nil {
		t.Fatalf("InstallPolicy protect against a real VPP: %v", err)
	}

	_, bypassSrc, err := net.ParseCIDR(realVPPBypassCIDR)
	if err != nil {
		t.Fatalf("ParseCIDR: %v", err)
	}
	_, bypassDst, err := net.ParseCIDR(realVPPBypassCIDR)
	if err != nil {
		t.Fatalf("ParseCIDR: %v", err)
	}
	bypass := SPParams{
		Src:        bypassSrc,
		Dst:        bypassDst,
		Dir:        SADirOut,
		IfIndex:    0,
		Action:     SPActionBypass,
		Priority:   testOperatorOrder,
		UpperProto: 17, // UDP
		DstPort:    ExactPortMatch(500),
	}
	if err := b.InstallPolicy(bypass); err != nil {
		t.Fatalf("InstallPolicy bypass against a real VPP: %v", err)
	}
	realVPPAssertSPDBoundOnly(t, reader, b.spdID, b.policySwIfIndex)
	fmt.Printf("%s spd-id=%d\n", realVPPReportPrefix, b.spdID)
	fmt.Printf("%s sw-if-index=%d\n", realVPPReportPrefix, b.policySwIfIndex)
}

// realVPPCloseRemovesWhatItInstalled proves against a REAL VPP:
//   - AC-1, AC-4, AC-6: SetPolicyInterface resolves ifaceName via live
//     iface.ResolveVPPIndex, installs IKE UDP 500/4500 BYPASS entries before
//     any PROTECT entry, binds the SPD, and lands operator BYPASS/DISCARD
//     entries (IfIndex: 0) in that same WAN SPD;
//   - AC-7: SetPolicyInterface moves the SPD to altIfaceName and back,
//     unbinding the old interface each time;
//   - AC-5: make-before-break Child SA rekey upserts outbound PROTECT, keeps
//     both inbound PROTECT entries coexistent (RFC 7296 Section 2.8.1), and
//     retires SA #1 cleanly via RemoveSA without RemovePolicyParams;
//   - Close deletes every remaining SA, SPD entry, and SPD, and unbinds the WAN.
func realVPPCloseRemovesWhatItInstalled(t *testing.T, reader api.Channel, ifaceName, altIfaceName string) {
	t.Helper()

	b := newRealVPPBackend(t)

	// AC-1, AC-4, AC-6: bind WAN interface and verify pre-PROTECT IKE bypass.
	if err := b.SetPolicyInterface(ifaceName); err != nil {
		t.Fatalf("cleanup/rekey SetPolicyInterface(%q): %v", ifaceName, err)
	}
	primarySwIfIndex := b.policySwIfIndex
	spdID := b.spdID
	if primarySwIfIndex == 0 {
		t.Fatalf("SetPolicyInterface(%q) left policySwIfIndex == 0", ifaceName)
	}
	if spdID == 0 {
		t.Fatalf("SetPolicyInterface(%q) left spdID == 0", ifaceName)
	}
	realVPPAssertSPDBoundOnly(t, reader, spdID, primarySwIfIndex)

	preProtectEntries := realVPPSPDEntries(t, reader, spdID)
	localAddr := netip.MustParseAddr(realVPPLocal.String())
	if got := realVPPCountIKEBypassEntries(preProtectEntries, localAddr); got != 4 {
		t.Fatalf("pre-PROTECT SPD %d holds %d IKE UDP 500/4500 BYPASS entries for %s, want 4 (AC-6)", spdID, got, localAddr)
	}

	// AC-6: operator BYPASS and DISCARD with IfIndex: 0 land in the bound WAN SPD
	// before any PROTECT entry exists.
	opBypassNet := realVPPParseCIDR(t, realVPPBypassCIDR)
	if err := b.InstallPolicy(SPParams{
		Src:        opBypassNet,
		Dst:        opBypassNet,
		Dir:        SADirOut,
		IfIndex:    0,
		Action:     SPActionBypass,
		Priority:   testOperatorOrder,
		UpperProto: 17,
		DstPort:    ExactPortMatch(500),
	}); err != nil {
		t.Fatalf("operator BYPASS InstallPolicy: %v", err)
	}
	opDiscardSrc := realVPPParseCIDR(t, "198.18.0.0/24")
	opDiscardDst := realVPPParseCIDR(t, "192.0.2.0/24")
	if err := b.InstallPolicy(SPParams{
		Src:      opDiscardSrc,
		Dst:      opDiscardDst,
		Dir:      SADirIn,
		IfIndex:  0,
		Action:   SPActionDiscard,
		Priority: testOperatorOrder,
	}); err != nil {
		t.Fatalf("operator DISCARD InstallPolicy: %v", err)
	}
	opEntries := realVPPSPDEntries(t, reader, spdID)
	if !realVPPSPDHasAction(opEntries, ipsec_types.IPSEC_API_SPD_ACTION_BYPASS, true, vppPriority(testOperatorOrder)) {
		t.Fatalf("SPD %d dump missing operator outbound BYPASS entry (AC-6)", spdID)
	}
	if !realVPPSPDHasAction(opEntries, ipsec_types.IPSEC_API_SPD_ACTION_DISCARD, false, vppPriority(testOperatorOrder)) {
		t.Fatalf("SPD %d dump missing operator inbound DISCARD entry (AC-6)", spdID)
	}
	fmt.Printf("%s operator-spd-verified=true\n", realVPPReportPrefix)

	// AC-7: rebind SPD to altIfaceName and back, verifying IpsecSpdInterfaceDump.
	if altIfaceName != "" {
		if err := b.SetPolicyInterface(altIfaceName); err != nil {
			t.Fatalf("rebind SetPolicyInterface(%q): %v", altIfaceName, err)
		}
		altSwIfIndex := b.policySwIfIndex
		if altSwIfIndex == 0 {
			t.Fatalf("rebind to %q resolved to sw_if_index 0", altIfaceName)
		}
		if altSwIfIndex == primarySwIfIndex {
			t.Fatalf("rebind to %q resolved to primary sw_if_index %d", altIfaceName, primarySwIfIndex)
		}
		realVPPAssertSPDBoundOnly(t, reader, spdID, altSwIfIndex)

		if err := b.SetPolicyInterface(ifaceName); err != nil {
			t.Fatalf("rebind back SetPolicyInterface(%q): %v", ifaceName, err)
		}
		if b.policySwIfIndex != primarySwIfIndex {
			t.Fatalf("rebind back to %q resolved to %d, want %d", ifaceName, b.policySwIfIndex, primarySwIfIndex)
		}
		realVPPAssertSPDBoundOnly(t, reader, spdID, primarySwIfIndex)
		fmt.Printf("%s rebind-verified=true\n", realVPPReportPrefix)
	}

	// AC-5: make-before-break Child SA rekey.
	protectLocal := realVPPParseCIDR(t, "192.0.2.0/24")
	protectRemote := realVPPParseCIDR(t, "198.51.100.0/24")
	outSA1 := realVPPRekeySA(realVPPRekeyOutSPI1, realVPPLocal, realVPPRemote, SADirOut)
	inSA1 := realVPPRekeySA(realVPPRekeyInSPI1, realVPPRemote, realVPPLocal, SADirIn)
	if err := b.InstallSA(outSA1); err != nil {
		t.Fatalf("rekey InstallSA outSA1: %v", err)
	}
	if err := b.InstallSA(inSA1); err != nil {
		t.Fatalf("rekey InstallSA inSA1: %v", err)
	}
	outSAD1 := realVPPMustSADID(t, reader, outSA1.SPI)
	inSAD1 := realVPPMustSADID(t, reader, inSA1.SPI)

	if err := b.InstallPolicy(realVPPProtectParams(protectLocal, protectRemote, SADirOut, realVPPLocal, realVPPRemote, outSA1.SPI)); err != nil {
		t.Fatalf("rekey InstallPolicy out1: %v", err)
	}
	if err := b.InstallPolicy(realVPPProtectParams(protectRemote, protectLocal, SADirIn, realVPPRemote, realVPPLocal, inSA1.SPI)); err != nil {
		t.Fatalf("rekey InstallPolicy in1: %v", err)
	}
	afterSA1 := realVPPSPDEntries(t, reader, spdID)
	if got := realVPPProtectSAIDs(afterSA1, true); !slices.Equal(got, []uint32{outSAD1}) {
		t.Fatalf("after SA #1 outbound PROTECT SA IDs = %v, want [%d]", got, outSAD1)
	}
	if got := realVPPProtectSAIDs(afterSA1, false); !slices.Equal(got, []uint32{inSAD1}) {
		t.Fatalf("after SA #1 inbound PROTECT SA IDs = %v, want [%d]", got, inSAD1)
	}

	// Rekey to Child SA #2: outbound upserts to outSA2 while both inbound
	// PROTECT entries coexist (RFC 7296 Section 2.8.1).
	outSA2 := realVPPRekeySA(realVPPClosedSPI, realVPPLocal, realVPPRemote, SADirOut)
	inSA2 := realVPPRekeySA(realVPPRekeyInSPI2, realVPPRemote, realVPPLocal, SADirIn)
	if err := b.InstallSA(outSA2); err != nil {
		t.Fatalf("rekey InstallSA outSA2: %v", err)
	}
	if err := b.InstallSA(inSA2); err != nil {
		t.Fatalf("rekey InstallSA inSA2: %v", err)
	}
	outSAD2 := realVPPMustSADID(t, reader, outSA2.SPI)
	inSAD2 := realVPPMustSADID(t, reader, inSA2.SPI)

	if err := b.InstallPolicy(realVPPProtectParams(protectLocal, protectRemote, SADirOut, realVPPLocal, realVPPRemote, outSA2.SPI)); err != nil {
		t.Fatalf("rekey InstallPolicy out2: %v", err)
	}
	if err := b.InstallPolicy(realVPPProtectParams(protectRemote, protectLocal, SADirIn, realVPPRemote, realVPPLocal, inSA2.SPI)); err != nil {
		t.Fatalf("rekey InstallPolicy in2: %v", err)
	}
	duringRekey := realVPPSPDEntries(t, reader, spdID)
	if got := realVPPProtectSAIDs(duringRekey, true); !slices.Equal(got, []uint32{outSAD2}) {
		t.Fatalf("during rekey outbound PROTECT SA IDs = %v, want [%d] (upserted)", got, outSAD2)
	}
	wantCoexist := []uint32{inSAD1, inSAD2}
	slices.Sort(wantCoexist)
	if got := realVPPProtectSAIDs(duringRekey, false); !slices.Equal(got, wantCoexist) {
		t.Fatalf("during rekey inbound PROTECT SA IDs = %v, want %v (RFC 7296 Section 2.8.1 coexistence)", got, wantCoexist)
	}

	// Retire Child SA #1 via RemoveSA WITHOUT calling RemovePolicyParams first
	// (matching removeChildSAExcept with dropPolicy=false).
	if err := b.RemoveSA(inSA1.SPI, inSA1.Dst, inSA1.Proto); err != nil {
		t.Fatalf("rekey RemoveSA inSA1: %v", err)
	}
	if err := b.RemoveSA(outSA1.SPI, outSA1.Dst, outSA1.Proto); err != nil {
		t.Fatalf("rekey RemoveSA outSA1: %v", err)
	}
	afterRetire := realVPPSPDEntries(t, reader, spdID)
	if got := realVPPProtectSAIDs(afterRetire, true); !slices.Equal(got, []uint32{outSAD2}) {
		t.Fatalf("after retiring SA #1 outbound PROTECT SA IDs = %v, want [%d]", got, outSAD2)
	}
	if got := realVPPProtectSAIDs(afterRetire, false); !slices.Equal(got, []uint32{inSAD2}) {
		t.Fatalf("after retiring SA #1 inbound PROTECT SA IDs = %v, want [%d]", got, inSAD2)
	}
	if realVPPHoldsSPI(t, reader, inSA1.SPI) {
		t.Fatalf("VPP still holds retired inbound SA spi=%#x after RemoveSA (AC-5 leak)", inSA1.SPI)
	}
	if realVPPHoldsSPI(t, reader, outSA1.SPI) {
		t.Fatalf("VPP still holds retired outbound SA spi=%#x after RemoveSA (AC-5 leak)", outSA1.SPI)
	}
	if !realVPPHoldsSPI(t, reader, inSA2.SPI) {
		t.Fatalf("VPP dropped live inbound SA #2 spi=%#x while retiring SA #1", inSA2.SPI)
	}
	if !realVPPHoldsSPI(t, reader, outSA2.SPI) {
		t.Fatalf("VPP dropped live outbound SA #2 spi=%#x while retiring SA #1", outSA2.SPI)
	}
	fmt.Printf("%s rekey-verified=true\n", realVPPReportPrefix)

	if !realVPPHoldsSPI(t, reader, realVPPClosedSPI) {
		t.Fatalf("VPP does not hold the SA spi=%#x this half just installed, so its absence after Close proves nothing", realVPPClosedSPI)
	}
	if !realVPPHoldsSPD(t, reader, spdID) {
		t.Fatalf("VPP does not hold SPD %d this half just created, so its absence after Close proves nothing", spdID)
	}

	if err := b.Close(); err != nil {
		t.Fatalf("close backend against a real VPP: %v", err)
	}
	if realVPPHoldsSPI(t, reader, realVPPClosedSPI) {
		t.Errorf("VPP still holds SA spi=%#x after Close: a restarted ze would leave a dead session's SA installed", realVPPClosedSPI)
	}
	if realVPPHoldsSPI(t, reader, inSA2.SPI) {
		t.Errorf("VPP still holds inbound SA spi=%#x after Close", inSA2.SPI)
	}
	if realVPPHoldsSPD(t, reader, spdID) {
		t.Errorf("VPP still holds SPD %d after Close, bound to interface %q and enforcing entries that name a deleted SA", spdID, ifaceName)
	}
	if bindings := realVPPSPDIfaceBindings(t, reader); len(bindings) != 0 {
		t.Errorf("VPP still binds SPD interfaces %+v after Close", bindings)
	}
	fmt.Printf("%s close-removed-spi=%#x\n", realVPPReportPrefix, realVPPClosedSPI)
	fmt.Printf("%s close-removed-spd-id=%d\n", realVPPReportPrefix, spdID)
}

// realVPPESNInstallAndReadback validates Assumption A-2 against a real VPP
// v26.06 instance: outbound ESN without USE_ANTI_REPLAY (ReplayWin 0) and
// inbound ESN with USE_ANTI_REPLAY (ReplayWin 64) install with retval 0,
// ListSAs(0) reads back ESN == true on both and ESN == false on a non-ESN
// control SA, and Close leaves zero state behind before the persistent probe
// half runs.
func realVPPESNInstallAndReadback(t *testing.T, reader api.Channel, socket string) {
	t.Helper()
	waitRealVPPStatsProvider(t, socket)

	b := newRealVPPBackend(t)
	encKey := make([]byte, 32, 36)
	for i := range encKey {
		encKey[i] = byte(i + 1)
	}
	encKey = append(encKey, realVPPSalt...)

	outESN := SAParams{
		SPI:       realVPPESNOutSPI,
		Src:       realVPPLocal,
		Dst:       realVPPRemote,
		Dir:       SADirOut,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		ReplayWin: 0,
		EncAlgo:   algoAES256GCM,
		EncKey:    encKey,
		IsAEAD:    true,
		ESN:       true,
	}
	inESN := SAParams{
		SPI:       realVPPESNInSPI,
		Src:       realVPPRemote,
		Dst:       realVPPLocal,
		Dir:       SADirIn,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		ReplayWin: 64,
		EncAlgo:   algoAES256GCM,
		EncKey:    encKey,
		IsAEAD:    true,
		ESN:       true,
	}
	outNoESN := outESN
	outNoESN.SPI = realVPPNoESNOutSPI
	outNoESN.ESN = false

	sasToInstall := []SAParams{outESN, inESN, outNoESN}
	for i := range sasToInstall {
		sa := &sasToInstall[i]
		if err := b.InstallSA(*sa); err != nil {
			t.Fatalf("ESN probe InstallSA spi=%#x dir=%d esn=%v: %v", sa.SPI, sa.Dir, sa.ESN, err)
		}
	}

	sas, err := b.ListSAs(0)
	if err != nil {
		t.Fatalf("ESN probe ListSAs(0): %v", err)
	}
	gotOutESN := findReadbackSA(t, sas, realVPPESNOutSPI, "VPP outbound ESN SA")
	if !gotOutESN.ESN || gotOutESN.Dir != SADirOut || gotOutESN.ReplayWindow != 0 {
		t.Errorf("VPP outbound ESN SA = (ESN=%v Dir=%d ReplayWindow=%d), want (true, SADirOut, 0)",
			gotOutESN.ESN, gotOutESN.Dir, gotOutESN.ReplayWindow)
	}
	gotInESN := findReadbackSA(t, sas, realVPPESNInSPI, "VPP inbound ESN SA")
	if !gotInESN.ESN || gotInESN.Dir != SADirIn || gotInESN.ReplayWindow == 0 {
		t.Errorf("VPP inbound ESN SA = (ESN=%v Dir=%d ReplayWindow=%d), want (true, SADirIn, >0)",
			gotInESN.ESN, gotInESN.Dir, gotInESN.ReplayWindow)
	}
	gotOutNoESN := findReadbackSA(t, sas, realVPPNoESNOutSPI, "VPP outbound non-ESN SA")
	if gotOutNoESN.ESN || gotOutNoESN.Dir != SADirOut {
		t.Errorf("VPP outbound non-ESN SA = (ESN=%v Dir=%d), want (false, SADirOut)",
			gotOutNoESN.ESN, gotOutNoESN.Dir)
	}

	if err := b.Close(); err != nil {
		t.Fatalf("ESN probe Close: %v", err)
	}
	for _, spi := range []uint32{realVPPESNOutSPI, realVPPESNInSPI, realVPPNoESNOutSPI} {
		if realVPPHoldsSPI(t, reader, spi) {
			t.Fatalf("VPP still holds temporary ESN probe SA spi=%#x after Close", spi)
		}
	}
	fmt.Printf("%s esn-verified=true\n", realVPPReportPrefix)
}

func realVPPRekeySA(spi uint32, src, dst net.IP, dir SADir) SAParams {
	return SAParams{
		SPI:       spi,
		Src:       src,
		Dst:       dst,
		Dir:       dir,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		ReplayWin: 32,
		EncAlgo:   "aes256",
		EncKey:    make([]byte, 32),
		AuthAlgo:  "sha256",
		AuthKey:   make([]byte, 32),
	}
}

func realVPPProtectParams(src, dst *net.IPNet, dir SADir, tunSrc, tunDst net.IP, spi uint32) SPParams {
	return SPParams{
		Src:       src,
		Dst:       dst,
		Dir:       dir,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		IfIndex:   0,
		Action:    SPActionProtect,
		Priority:  PriorityChildSA,
		TunnelSrc: tunSrc,
		TunnelDst: tunDst,
		SAID:      spi,
	}
}

func realVPPParseCIDR(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, network, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatalf("ParseCIDR %q: %v", cidr, err)
	}
	return network
}

func realVPPHoldsSPI(t *testing.T, ch api.Channel, spi uint32) bool {
	t.Helper()
	req := ch.SendMultiRequest(&ipsec.IpsecSaV3Dump{})
	for {
		details := &ipsec.IpsecSaV3Details{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			t.Fatalf("ipsec sa dump: %v", err)
		}
		if stop {
			return false
		}
		if details.Entry.Spi == spi {
			return true
		}
	}
}

func realVPPMustSADID(t *testing.T, ch api.Channel, spi uint32) uint32 {
	t.Helper()
	req := ch.SendMultiRequest(&ipsec.IpsecSaV3Dump{})
	for {
		details := &ipsec.IpsecSaV3Details{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			t.Fatalf("ipsec sa dump: %v", err)
		}
		if stop {
			t.Fatalf("VPP SA dump does not contain spi=%#x", spi)
		}
		if details.Entry.Spi == spi {
			return details.Entry.SadID
		}
	}
}

func realVPPHoldsSPD(t *testing.T, ch api.Channel, spdID uint32) bool {
	t.Helper()
	req := ch.SendMultiRequest(&ipsec.IpsecSpdsDump{})
	for {
		details := &ipsec.IpsecSpdsDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			t.Fatalf("ipsec spds dump: %v", err)
		}
		if stop {
			return false
		}
		if details.SpdID == spdID {
			return true
		}
	}
}

// realVPPSPDIfaceBindings reads VPP's ipsec_spd_interface_dump. Note that VPP
// v26.06 returns each binding's 0-based pool index (spd_index), not its
// user-assigned spd_id, so callers check realVPPHoldsSPD alongside the bound
// sw_if_index set.
func realVPPSPDIfaceBindings(t *testing.T, ch api.Channel) []ipsec.IpsecSpdInterfaceDetails {
	t.Helper()
	req := ch.SendMultiRequest(&ipsec.IpsecSpdInterfaceDump{})
	var bound []ipsec.IpsecSpdInterfaceDetails
	for {
		details := &ipsec.IpsecSpdInterfaceDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			t.Fatalf("ipsec spd interface dump: %v", err)
		}
		if stop {
			return bound
		}
		bound = append(bound, *details)
	}
}

func realVPPAssertSPDBoundOnly(t *testing.T, ch api.Channel, spdID, wantSwIfIndex uint32) {
	t.Helper()
	if !realVPPHoldsSPD(t, ch, spdID) {
		t.Fatalf("VPP IpsecSpdsDump does not hold SPD %d", spdID)
	}
	bindings := realVPPSPDIfaceBindings(t, ch)
	var targetSpdIndex uint32
	found := false
	for _, b := range bindings {
		if uint32(b.SwIfIndex) == wantSwIfIndex {
			targetSpdIndex = b.SpdIndex
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("VPP IpsecSpdInterfaceDump has no binding for sw_if_index %d (SPD %d, bindings=%+v)", wantSwIfIndex, spdID, bindings)
	}
	got := make([]uint32, 0, len(bindings))
	for _, b := range bindings {
		if b.SpdIndex == targetSpdIndex {
			got = append(got, uint32(b.SwIfIndex))
		}
	}
	slices.Sort(got)
	want := []uint32{wantSwIfIndex}
	if !slices.Equal(got, want) {
		t.Fatalf("VPP IpsecSpdInterfaceDump bound sw_if_indexes for SPD %d (spd_index=%d) = %v, want %v", spdID, targetSpdIndex, got, want)
	}
}

func realVPPSPDEntries(t *testing.T, ch api.Channel, spdID uint32) []ipsec_types.IpsecSpdEntry {
	t.Helper()
	req := ch.SendMultiRequest(&ipsec.IpsecSpdDump{
		SpdID: spdID,
		SaID:  ^uint32(0),
	})
	var entries []ipsec_types.IpsecSpdEntry
	for {
		details := &ipsec.IpsecSpdDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			t.Fatalf("ipsec spd dump (spd=%d): %v", spdID, err)
		}
		if stop {
			return entries
		}
		entries = append(entries, details.Entry)
	}
}

func realVPPCountIKEBypassEntries(entries []ipsec_types.IpsecSpdEntry, localAddr netip.Addr) int {
	want4 := localAddr.As4()
	count := 0
	for i := range entries {
		e := entries[i]
		if e.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
			continue
		}
		if e.Priority != vppIKEBypassPriority {
			continue
		}
		if e.Protocol != 17 {
			continue
		}
		if e.LocalPortStart != e.LocalPortStop {
			continue
		}
		if e.LocalPortStart != 500 && e.LocalPortStart != 4500 {
			continue
		}
		if e.LocalAddressStart.Af != ip_types.ADDRESS_IP4 {
			continue
		}
		if e.LocalAddressStart.Un.GetIP4() != want4 {
			continue
		}
		if e.LocalAddressStop.Un.GetIP4() != want4 {
			continue
		}
		count++
	}
	return count
}

func realVPPSPDHasAction(entries []ipsec_types.IpsecSpdEntry, action ipsec_types.IpsecSpdAction, isOutbound bool, priority int32) bool {
	for i := range entries {
		e := entries[i]
		if e.Policy == action && e.IsOutbound == isOutbound && e.Priority == priority {
			return true
		}
	}
	return false
}

func realVPPProtectSAIDs(entries []ipsec_types.IpsecSpdEntry, isOutbound bool) []uint32 {
	var ids []uint32
	for i := range entries {
		e := entries[i]
		if e.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT && e.IsOutbound == isOutbound {
			ids = append(ids, e.SaID)
		}
	}
	slices.Sort(ids)
	return ids
}
