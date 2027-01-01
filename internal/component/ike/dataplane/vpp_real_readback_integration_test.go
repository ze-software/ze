// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- live real-VPP v26.06 SAD and SPD readback proof
// Related: vpp_real_cleartext_integration_test.go -- installs the inbound SAs and SPD this probe reads back after ESP decryption
//
// VALIDATES: vppBackend.ListSAs and vppBackend.ListPolicies against a REAL
// VPP v26.06 process with /run/vpp/stats.sock pinned via runtimeStats:
//   - ListSAs(1) returns ErrNotSupported (VPP has no XFRM if_id filter)
//   - ListSAs(0) enumerates Ze's decrypted SAs (with exact /net/ipsec/sa
//     packet and byte counts matching vppctl show ipsec sa) and an untouched
//     foreign SA (0 packets, 0 bytes), with LimitsUnknown=true, IfID=0,
//     AntiReplayWindowSize, tunnel options, and zero key material in JSON
//   - ListPolicies() enumerates Ze's bound WAN SPD (including live Ze
//     Operator and owned Child-SA metadata round-trip plus inbound PROTECT
//     tunnel enrichment) alongside a foreign unbound SPD holding a non-CIDR
//     IPv4 range with a non-exact TCP port range, an inbound non-CIDR IPv6
//     DISCARD entry, and a foreign PROTECT entry linked to the foreign SA
//     (VPP v26.06 enforces ipsec_sa_find_and_lock on PROTECT add and returns
//     UNIMPLEMENTED on RESOLVE add; absent-SA PROTECT and RESOLVE decoding are
//     unit-tested in TestVPPListPoliciesMapsAllSPDsAndForeignRanges)
// PREVENTS: GoVPP CRC drift, unverified /net/ipsec/sa counter reads, key
// material leakage past VPP dump replies, dropped foreign/unbound SPDs,
// or widened IPv4/IPv6 selectors on real VPP.

//go:build ze_vpp && integration

package dataplane

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/tunnel_types"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/test/vppcleartext"
)

const (
	realVPPSPDIDEnv      = "ZE_VPP_IPSEC_SPD_ID"
	realVPPSA1PacketsEnv = "ZE_VPP_IPSEC_SA1_PACKETS"
	realVPPSA1BytesEnv   = "ZE_VPP_IPSEC_SA1_BYTES"
	realVPPSA2PacketsEnv = "ZE_VPP_IPSEC_SA2_PACKETS"
	realVPPSA2BytesEnv   = "ZE_VPP_IPSEC_SA2_BYTES"

	realVPPReadbackForeignSadID     = uint32(99001)
	realVPPReadbackForeignSPI       = uint32(0x0badf001)
	realVPPReadbackForeignSalt      = uint32(0xbaadf00d)
	realVPPReadbackForeignSPDID     = uint32(999)
	realVPPReadbackDefaultReplayWin = uint32(64)

	realVPPReadbackOwner            = "readback-probe"
	realVPPReadbackOpSrc            = "100.64.99.0/24"
	realVPPReadbackOpDst            = "100.64.98.0/24"
	realVPPReadbackAnyV6Src         = "::/0"
	realVPPReadbackAnyV6Dst         = "2001:db8:99::/64"
	realVPPReadbackOwnedSrc         = "100.64.97.0/24"
	realVPPReadbackOwnedDst         = "100.64.96.0/24"
	realVPPReadbackForeignTunSrc    = "198.51.100.9"
	realVPPReadbackForeignTunDst    = "192.0.2.9"
	realVPPReadbackForeignSPDName   = "vpp-spd-999"
	realVPPReadbackForeignSrcRange  = "10.0.0.1-10.0.0.5"
	realVPPReadbackForeignDstCIDR   = "10.0.9.0/24"
	realVPPReadbackForeignPortRange = "1000-2000"
	realVPPReadbackForeignV6SrcRng  = "2001:db8::1-2001:db8::5"
	realVPPReadbackForeignV6DstCIDR = "2001:db8:1::/64"
	realVPPReadbackForeignProtSrc   = "10.0.3.0/24"
	realVPPReadbackForeignProtDst   = "10.0.4.0/24"
	realVPPReadbackAESGCM256        = "aes-gcm-256"
)

// TestVPPRealReadbackProbe verifies live VPP SAD and SPD readback after
// TestVPPRealCleartextProbe's ESP frames have incremented /net/ipsec/sa.
func TestVPPRealReadbackProbe(t *testing.T) {
	socket := os.Getenv(realVPPSocketEnv)
	if socket == "" {
		t.Skipf("%s is unset: this probe reads live VPP IPsec state (`./le test deployment vpp`)", realVPPSocketEnv)
	}
	ifaceName := os.Getenv(realVPPIfaceEnv)
	if ifaceName == "" {
		t.Fatalf("%s must name the VPP WAN interface holding the cleartext probe SPD", realVPPIfaceEnv)
	}
	spdID := mustReadbackEnvUint32(t, realVPPSPDIDEnv)
	if spdID == 0 {
		t.Fatalf("%s must be non-zero", realVPPSPDIDEnv)
	}
	wantSA1Packets := mustReadbackEnvUint64(t, realVPPSA1PacketsEnv)
	wantSA1Bytes := mustReadbackEnvUint64(t, realVPPSA1BytesEnv)
	wantSA2Packets := mustReadbackEnvUint64(t, realVPPSA2PacketsEnv)
	wantSA2Bytes := mustReadbackEnvUint64(t, realVPPSA2BytesEnv)

	conn := setupRealVPPContext(t, socket)
	waitRealVPPStatsProvider(t, socket)

	reader, err := conn.NewChannel()
	if err != nil {
		t.Fatalf("VPP readback raw api channel: %v", err)
	}
	// Registered via t.Cleanup (not defer) before foreign-state cleanups so LIFO
	// deletes temporary foreign state while reader is still open.
	t.Cleanup(func() {
		reader.Close()
	})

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

	installReadbackZePolicies(t, b)
	foreignKey := installReadbackForeignSA(t, reader)
	installReadbackForeignSPD(t, reader)

	if _, err := b.ListSAs(1); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("ListSAs(1) err = %v, want ErrNotSupported", err)
	}

	sas, err := b.ListSAs(0)
	if err != nil {
		t.Fatalf("ListSAs(0) against real VPP: %v", err)
	}
	sa1, sa2 := assertReadbackSAs(t, sas, wantSA1Packets, wantSA1Bytes, wantSA2Packets, wantSA2Bytes)
	assertReadbackNoKeyLeak(t, sas, foreignKey)

	pols, err := b.ListPolicies()
	if err != nil {
		t.Fatalf("ListPolicies() against real VPP: %v", err)
	}
	assertReadbackPolicies(t, pols, ifaceName, swIfIndex)

	fmt.Printf("%s readback-ok sas=%d policies=%d sa1-packets=%d sa1-bytes=%d sa2-packets=%d sa2-bytes=%d\n",
		vppcleartext.ReportPrefix, len(sas), len(pols),
		sa1.PacketsCurrent, sa1.BytesCurrent, sa2.PacketsCurrent, sa2.BytesCurrent)
}

func waitRealVPPStatsProvider(t *testing.T, socket string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for vppcomp.GetActiveStatsProvider() == nil {
		if !time.Now().Before(deadline) {
			t.Fatalf("vppcomp.GetActiveStatsProvider() stayed nil for 5s after connecting to VPP at %s", socket)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func mustReadbackEnvUint32(t *testing.T, name string) uint32 {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		t.Fatalf("%s must be set", name)
	}
	v, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		t.Fatalf("%s=%q: %v", name, raw, err)
	}
	return uint32(v)
}

func mustReadbackEnvUint64(t *testing.T, name string) uint64 {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		t.Fatalf("%s must be set", name)
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		t.Fatalf("%s=%q: %v", name, raw, err)
	}
	return v
}

func installReadbackZePolicies(t *testing.T, b *vppBackend) {
	t.Helper()

	opBypass := SPParams{
		Src:      realVPPParseCIDR(t, realVPPReadbackOpSrc),
		Dst:      realVPPParseCIDR(t, realVPPReadbackOpDst),
		Dir:      SADirIn,
		Action:   SPActionBypass,
		Priority: testOperatorOrder,
		Owner:    realVPPReadbackOwner,
		Role:     PolicyRoleOperator,
	}
	if err := b.InstallPolicy(opBypass); err != nil {
		t.Fatalf("InstallPolicy temporary operator bypass: %v", err)
	}
	t.Cleanup(func() {
		if err := b.RemovePolicyParams(opBypass); err != nil {
			t.Errorf("RemovePolicyParams temporary operator bypass: %v", err)
		}
	})

	// VPP dumps the start of ::/0 as the IPv4 address 0.0.0.0, and its stop as
	// IPv6. The entry has to read back as Ze installed it, with its role.
	anyV6Bypass := SPParams{
		Src:      realVPPParseCIDR(t, realVPPReadbackAnyV6Src),
		Dst:      realVPPParseCIDR(t, realVPPReadbackAnyV6Dst),
		Dir:      SADirIn,
		Action:   SPActionBypass,
		Priority: testOperatorOrder,
		Role:     PolicyRoleOperator,
	}
	if err := b.InstallPolicy(anyV6Bypass); err != nil {
		t.Fatalf("InstallPolicy temporary bypass from all of IPv6: %v", err)
	}
	t.Cleanup(func() {
		if err := b.RemovePolicyParams(anyV6Bypass); err != nil {
			t.Errorf("RemovePolicyParams temporary bypass from all of IPv6: %v", err)
		}
	})

	// ownedEntry records Owner/OwnerKnown=true for Child-SA entries (not
	// node-wide operator entries), so installing a temporary PolicyRoleChildSA
	// bypass proves live Ze Owner + OwnerKnown + Role + SPDName() round-trip too.
	ownedBypass := SPParams{
		Src:      realVPPParseCIDR(t, realVPPReadbackOwnedSrc),
		Dst:      realVPPParseCIDR(t, realVPPReadbackOwnedDst),
		Dir:      SADirIn,
		Action:   SPActionBypass,
		Priority: PriorityChildSA,
		Owner:    realVPPReadbackOwner,
		Role:     PolicyRoleChildSA,
	}
	if err := b.InstallPolicy(ownedBypass); err != nil {
		t.Fatalf("InstallPolicy temporary owned bypass: %v", err)
	}
	t.Cleanup(func() {
		if err := b.RemovePolicyParams(ownedBypass); err != nil {
			t.Errorf("RemovePolicyParams temporary owned bypass: %v", err)
		}
	})
}

func installReadbackForeignSA(t *testing.T, ch api.Channel) []byte {
	t.Helper()
	foreignKey := bytes.Repeat([]byte{0xde, 0xad, 0xbe, 0xef, 0xca, 0xfe, 0xba, 0xbe}, 4)
	req := &ipsec.IpsecSadEntryAddV2{
		Entry: ipsec_types.IpsecSadEntryV4{
			SadID:              realVPPReadbackForeignSadID,
			Spi:                realVPPReadbackForeignSPI,
			Protocol:           ipsec_types.IPSEC_API_PROTO_ESP,
			CryptoAlgorithm:    ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256,
			CryptoKey:          vppKey(foreignKey),
			IntegrityAlgorithm: ipsec_types.IPSEC_API_INTEG_ALG_NONE,
			Flags: ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND |
				ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL |
				ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY,
			Tunnel: tunnel_types.Tunnel{
				Src: ip_types.NewAddress(net.ParseIP(realVPPReadbackForeignTunSrc).To4()),
				Dst: ip_types.NewAddress(net.ParseIP(realVPPReadbackForeignTunDst).To4()),
			},
			Salt:                 realVPPReadbackForeignSalt,
			AntiReplayWindowSize: realVPPReadbackDefaultReplayWin,
		},
	}
	reply := &ipsec.IpsecSadEntryAddV2Reply{}
	if err := ch.SendRequest(req).ReceiveReply(reply); err != nil {
		t.Fatalf("add foreign SA sad_id=%d: %v", realVPPReadbackForeignSadID, err)
	}
	if reply.Retval != 0 {
		t.Fatalf("add foreign SA sad_id=%d: retval %d", realVPPReadbackForeignSadID, reply.Retval)
	}
	t.Cleanup(func() {
		delReq := &ipsec.IpsecSadEntryAddDelV3{
			IsAdd: false,
			Entry: ipsec_types.IpsecSadEntryV3{SadID: realVPPReadbackForeignSadID},
		}
		delReply := &ipsec.IpsecSadEntryAddDelV3Reply{}
		if err := ch.SendRequest(delReq).ReceiveReply(delReply); err != nil {
			t.Errorf("delete foreign SA sad_id=%d: %v", realVPPReadbackForeignSadID, err)
			return
		}
		if delReply.Retval != 0 {
			t.Errorf("delete foreign SA sad_id=%d: retval %d", realVPPReadbackForeignSadID, delReply.Retval)
		}
	})
	return foreignKey
}

func installReadbackForeignSPD(t *testing.T, ch api.Channel) {
	t.Helper()

	addSPD := &ipsec.IpsecSpdAddDel{IsAdd: true, SpdID: realVPPReadbackForeignSPDID}
	addSPDReply := &ipsec.IpsecSpdAddDelReply{}
	if err := ch.SendRequest(addSPD).ReceiveReply(addSPDReply); err != nil {
		t.Fatalf("add foreign SPD %d: %v", realVPPReadbackForeignSPDID, err)
	}
	if addSPDReply.Retval != 0 {
		t.Fatalf("add foreign SPD %d: retval %d", realVPPReadbackForeignSPDID, addSPDReply.Retval)
	}
	// Registered BEFORE entry cleanups so LIFO removes both entries before deleting the SPD.
	t.Cleanup(func() {
		delSPD := &ipsec.IpsecSpdAddDel{IsAdd: false, SpdID: realVPPReadbackForeignSPDID}
		delSPDReply := &ipsec.IpsecSpdAddDelReply{}
		if err := ch.SendRequest(delSPD).ReceiveReply(delSPDReply); err != nil {
			t.Errorf("delete foreign SPD %d: %v", realVPPReadbackForeignSPDID, err)
			return
		}
		if delSPDReply.Retval != 0 {
			t.Errorf("delete foreign SPD %d: retval %d", realVPPReadbackForeignSPDID, delSPDReply.Retval)
		}
	})

	nonCIDREntry := ipsec_types.IpsecSpdEntryV2{
		SpdID:              realVPPReadbackForeignSPDID,
		Priority:           10,
		IsOutbound:         true,
		Policy:             ipsec_types.IPSEC_API_SPD_ACTION_BYPASS,
		Protocol:           6,
		LocalAddressStart:  ip_types.NewAddress(net.ParseIP("10.0.0.1").To4()),
		LocalAddressStop:   ip_types.NewAddress(net.ParseIP("10.0.0.5").To4()),
		RemoteAddressStart: ip_types.NewAddress(net.ParseIP("10.0.9.0").To4()),
		RemoteAddressStop:  ip_types.NewAddress(net.ParseIP("10.0.9.255").To4()),
		LocalPortStart:     1000,
		LocalPortStop:      2000,
		RemotePortStart:    443,
		RemotePortStop:     443,
	}
	addReadbackForeignSPDEntry(t, ch, "non-CIDR bypass", nonCIDREntry)

	// Inbound IPv6 non-CIDR DISCARD (VPP stores packet dst in Local, src in Remote).
	foreignV6DiscardEntry := ipsec_types.IpsecSpdEntryV2{
		SpdID:              realVPPReadbackForeignSPDID,
		Priority:           20,
		IsOutbound:         false,
		Policy:             ipsec_types.IPSEC_API_SPD_ACTION_DISCARD,
		Protocol:           vppAnyProtocol,
		LocalAddressStart:  ip_types.NewAddress(net.ParseIP("2001:db8:1::").To16()),
		LocalAddressStop:   ip_types.NewAddress(net.ParseIP("2001:db8:1::ffff:ffff:ffff:ffff").To16()),
		RemoteAddressStart: ip_types.NewAddress(net.ParseIP("2001:db8::1").To16()),
		RemoteAddressStop:  ip_types.NewAddress(net.ParseIP("2001:db8::5").To16()),
		LocalPortStart:     0,
		LocalPortStop:      math.MaxUint16,
		RemotePortStart:    0,
		RemotePortStop:     math.MaxUint16,
	}
	addReadbackForeignSPDEntry(t, ch, "foreign IPv6 non-CIDR discard", foreignV6DiscardEntry)

	foreignProtectEntry := ipsec_types.IpsecSpdEntryV2{
		SpdID:              realVPPReadbackForeignSPDID,
		Priority:           30,
		IsOutbound:         true,
		SaID:               realVPPReadbackForeignSadID,
		Policy:             ipsec_types.IPSEC_API_SPD_ACTION_PROTECT,
		Protocol:           vppAnyProtocol,
		LocalAddressStart:  ip_types.NewAddress(net.ParseIP("10.0.3.0").To4()),
		LocalAddressStop:   ip_types.NewAddress(net.ParseIP("10.0.3.255").To4()),
		RemoteAddressStart: ip_types.NewAddress(net.ParseIP("10.0.4.0").To4()),
		RemoteAddressStop:  ip_types.NewAddress(net.ParseIP("10.0.4.255").To4()),
		LocalPortStart:     0,
		LocalPortStop:      math.MaxUint16,
		RemotePortStart:    0,
		RemotePortStop:     math.MaxUint16,
	}
	addReadbackForeignSPDEntry(t, ch, "foreign protect", foreignProtectEntry)
}

func addReadbackForeignSPDEntry(t *testing.T, ch api.Channel, label string, entry ipsec_types.IpsecSpdEntryV2) {
	t.Helper()
	addReq := &ipsec.IpsecSpdEntryAddDelV2{IsAdd: true, Entry: entry}
	addReply := &ipsec.IpsecSpdEntryAddDelV2Reply{}
	if err := ch.SendRequest(addReq).ReceiveReply(addReply); err != nil {
		t.Fatalf("add foreign SPD %d %s entry: %v", entry.SpdID, label, err)
	}
	if addReply.Retval != 0 {
		t.Fatalf("add foreign SPD %d %s entry: retval %d", entry.SpdID, label, addReply.Retval)
	}
	t.Cleanup(func() {
		delReq := &ipsec.IpsecSpdEntryAddDelV2{IsAdd: false, Entry: entry}
		delReply := &ipsec.IpsecSpdEntryAddDelV2Reply{}
		if err := ch.SendRequest(delReq).ReceiveReply(delReply); err != nil {
			t.Errorf("delete foreign SPD %d %s entry: %v", entry.SpdID, label, err)
			return
		}
		if delReply.Retval != 0 {
			t.Errorf("delete foreign SPD %d %s entry: retval %d", entry.SpdID, label, delReply.Retval)
		}
	})
}

func findReadbackSA(t *testing.T, sas []SAInfo, spi uint32, label string) SAInfo {
	t.Helper()
	for i := range sas {
		if sas[i].SPI == spi {
			return sas[i]
		}
	}
	t.Fatalf("ListSAs(0) missing %s (spi=%#x); got %d SAs", label, spi, len(sas))
	return SAInfo{}
}

func assertReadbackSAs(t *testing.T, sas []SAInfo, wantSA1Packets, wantSA1Bytes, wantSA2Packets, wantSA2Bytes uint64) (sa1, sa2 SAInfo) {
	t.Helper()

	sa1 = findReadbackSA(t, sas, vppcleartext.SPI, "cleartext SA #1")
	if wantSA1Packets == 0 || wantSA1Bytes == 0 {
		t.Fatalf("expected non-zero post-decryption SA #1 counters, got packets=%d bytes=%d", wantSA1Packets, wantSA1Bytes)
	}
	if sa1.PacketsCurrent != wantSA1Packets || sa1.BytesCurrent != wantSA1Bytes {
		t.Errorf("SA #1 counters = (packets=%d, bytes=%d), want (packets=%d, bytes=%d)",
			sa1.PacketsCurrent, sa1.BytesCurrent, wantSA1Packets, wantSA1Bytes)
	}
	assertReadbackInboundAESGCM256SA(t, "SA #1", &sa1, vppcleartext.TunnelRemote, vppcleartext.Host)

	sa2 = findReadbackSA(t, sas, vppcleartext.UDPEncapSPI, "cleartext SA #2")
	if wantSA2Packets == 0 || wantSA2Bytes == 0 {
		t.Fatalf("expected non-zero post-decryption SA #2 counters, got packets=%d bytes=%d", wantSA2Packets, wantSA2Bytes)
	}
	if sa2.PacketsCurrent != wantSA2Packets || sa2.BytesCurrent != wantSA2Bytes {
		t.Errorf("SA #2 counters = (packets=%d, bytes=%d), want (packets=%d, bytes=%d)",
			sa2.PacketsCurrent, sa2.BytesCurrent, wantSA2Packets, wantSA2Bytes)
	}
	assertReadbackInboundAESGCM256SA(t, "SA #2", &sa2, vppcleartext.UDPEncapTunnelRemote, vppcleartext.Host)

	foreign := findReadbackSA(t, sas, realVPPReadbackForeignSPI, "foreign SA")
	if foreign.PacketsCurrent != 0 || foreign.BytesCurrent != 0 {
		t.Errorf("foreign SA counters = (packets=%d, bytes=%d), want (0, 0)",
			foreign.PacketsCurrent, foreign.BytesCurrent)
	}
	assertReadbackInboundAESGCM256SA(t, "foreign SA", &foreign, realVPPReadbackForeignTunSrc, realVPPReadbackForeignTunDst)

	return sa1, sa2
}

func assertReadbackInboundAESGCM256SA(t *testing.T, label string, sa *SAInfo, wantSrc, wantDst string) {
	t.Helper()
	if !sa.LimitsUnknown {
		t.Errorf("%s LimitsUnknown = false, want true", label)
	}
	if sa.CountersUnknown {
		t.Errorf("%s CountersUnknown = true, want false", label)
	}
	if sa.IfID != 0 {
		t.Errorf("%s IfID = %d, want 0", label, sa.IfID)
	}
	if sa.Proto != ProtoESP {
		t.Errorf("%s Proto = %d, want ProtoESP (%d)", label, sa.Proto, ProtoESP)
	}
	if sa.Mode != ModeTunnel {
		t.Errorf("%s Mode = %d, want ModeTunnel (%d)", label, sa.Mode, ModeTunnel)
	}
	if sa.Dir != SADirIn {
		t.Errorf("%s Dir = %d, want SADirIn (%d)", label, sa.Dir, SADirIn)
	}
	if !sa.Src.Equal(net.ParseIP(wantSrc)) || !sa.Dst.Equal(net.ParseIP(wantDst)) {
		t.Errorf("%s tunnel = %v -> %v, want %s -> %s", label, sa.Src, sa.Dst, wantSrc, wantDst)
	}
	if sa.Encryption != realVPPReadbackAESGCM256 || sa.EncryptionKeyBits != 256 || sa.Integrity != "" {
		t.Errorf("%s alg = (%q/%d, %q), want (%q/256, \"\")",
			label, sa.Encryption, sa.EncryptionKeyBits, sa.Integrity, realVPPReadbackAESGCM256)
	}
	// InstallSA sends IpsecSadEntryAddDelV3 (which has no AntiReplayWindowSize
	// field and lets VPP apply its default 64-packet window), and the foreign
	// SA requests 64 explicitly via IpsecSadEntryAddV2.
	if sa.ReplayWindow != realVPPReadbackDefaultReplayWin {
		t.Errorf("%s ReplayWindow = %d, want %d", label, sa.ReplayWindow, realVPPReadbackDefaultReplayWin)
	}
	if !sa.OptionsRead {
		t.Errorf("%s OptionsRead = false, want true", label)
	}
}

func assertReadbackNoKeyLeak(t *testing.T, sas []SAInfo, foreignKey []byte) {
	t.Helper()
	rawJSON, err := json.Marshal(sas)
	if err != nil {
		t.Fatalf("json.Marshal(sas): %v", err)
	}
	lowerJSON := strings.ToLower(string(rawJSON))

	cleartextKey := vppcleartext.Key()
	secrets := []struct {
		name string
		key  []byte
	}{
		{name: "cleartext SA cipher key", key: cleartextKey[:vppcleartext.KeyLen-vppcleartext.SaltLen]},
		{name: "foreign SA cipher key", key: foreignKey},
	}
	for _, secret := range secrets {
		fullHex := hex.EncodeToString(secret.key)
		prefixHex := hex.EncodeToString(secret.key[:16])
		fullB64 := base64.StdEncoding.EncodeToString(secret.key)
		if strings.Contains(lowerJSON, prefixHex) || strings.Contains(lowerJSON, fullHex) {
			t.Fatalf("serialized ListSAs JSON leaked hex bytes of %s", secret.name)
		}
		if strings.Contains(string(rawJSON), fullB64) {
			t.Fatalf("serialized ListSAs JSON leaked base64 bytes of %s", secret.name)
		}
		if bytes.Contains(rawJSON, secret.key[:16]) {
			t.Fatalf("serialized ListSAs JSON leaked raw bytes of %s", secret.name)
		}
	}
}

func assertReadbackPolicies(t *testing.T, pols []PolicyInfo, ifaceName string, swIfIndex uint32) {
	t.Helper()

	var sawOpBypass, sawAnyV6Bypass, sawOwnedBypass, sawProtect, sawForeignRange, sawForeignV6Discard, sawForeignProtect bool
	wantTunSrc := net.ParseIP(vppcleartext.TunnelRemote)
	wantTunDst := net.ParseIP(vppcleartext.Host)
	wantForeignTunSrc := net.ParseIP(realVPPReadbackForeignTunSrc)
	wantForeignTunDst := net.ParseIP(realVPPReadbackForeignTunDst)

	for i := range pols {
		p := pols[i]
		switch {
		case p.SPDName() == ifaceName && p.Dir == SADirIn && p.Src != nil && p.Dst != nil &&
			p.Src.String() == realVPPReadbackOpSrc && p.Dst.String() == realVPPReadbackOpDst:
			sawOpBypass = true
			if p.IfIndex != int(swIfIndex) {
				t.Errorf("operator bypass IfIndex = %d, want %d", p.IfIndex, swIfIndex)
			}
			if p.OwnerKnown || p.Owner != "" {
				t.Errorf("operator bypass owner = (%q, known=%v), want (\"\", false)", p.Owner, p.OwnerKnown)
			}
			if p.Role != PolicyRoleOperator || p.Action != SPActionBypass {
				t.Errorf("operator bypass role/action = (%v, %v), want (PolicyRoleOperator, SPActionBypass)", p.Role, p.Action)
			}

		case p.SPDName() == ifaceName && p.Dir == SADirIn && p.Dst != nil &&
			p.Dst.String() == realVPPReadbackAnyV6Dst:
			sawAnyV6Bypass = true
			if p.Src == nil || p.Src.String() != realVPPReadbackAnyV6Src {
				t.Errorf("bypass from all of IPv6 src = (%v, %q), want %s", p.Src, p.SrcRange, realVPPReadbackAnyV6Src)
			}
			if p.Role != PolicyRoleOperator || p.Action != SPActionBypass {
				t.Errorf("bypass from all of IPv6 role/action = (%v, %v), want (PolicyRoleOperator, SPActionBypass)", p.Role, p.Action)
			}

		case p.SPDName() == ifaceName && p.Dir == SADirIn && p.Src != nil && p.Dst != nil &&
			p.Src.String() == realVPPReadbackOwnedSrc && p.Dst.String() == realVPPReadbackOwnedDst:
			sawOwnedBypass = true
			if p.IfIndex != int(swIfIndex) {
				t.Errorf("owned bypass IfIndex = %d, want %d", p.IfIndex, swIfIndex)
			}
			if !p.OwnerKnown || p.Owner != realVPPReadbackOwner {
				t.Errorf("owned bypass owner = (%q, known=%v), want (%q, true)", p.Owner, p.OwnerKnown, realVPPReadbackOwner)
			}
			if p.Role != PolicyRoleChildSA || p.Action != SPActionBypass {
				t.Errorf("owned bypass role/action = (%v, %v), want (PolicyRoleChildSA, SPActionBypass)", p.Role, p.Action)
			}

		case p.SPDName() == ifaceName && p.Dir == SADirIn && p.Action == SPActionProtect &&
			p.Src != nil && p.Dst != nil && p.Src.String() == vppcleartext.Protect && p.Dst.String() == vppcleartext.Local:
			sawProtect = true
			if p.IfIndex != int(swIfIndex) {
				t.Errorf("cleartext protect IfIndex = %d, want %d", p.IfIndex, swIfIndex)
			}
			if p.Mode != ModeTunnel || !p.TunnelSrc.Equal(wantTunSrc) || !p.TunnelDst.Equal(wantTunDst) {
				t.Errorf("cleartext protect tunnel = mode:%d %v -> %v, want ModeTunnel %s -> %s",
					p.Mode, p.TunnelSrc, p.TunnelDst, vppcleartext.TunnelRemote, vppcleartext.Host)
			}

		case p.SPDName() == realVPPReadbackForeignSPDName && p.Action == SPActionBypass:
			sawForeignRange = true
			if p.IfIndex != 0 || p.OwnerKnown || p.Role != PolicyRoleUnspecified {
				t.Errorf("foreign range metadata = ifIndex:%d ownerKnown:%v role:%v", p.IfIndex, p.OwnerKnown, p.Role)
			}
			if p.Dir != SADirOut || p.UpperProto != 6 {
				t.Errorf("foreign range dir/proto = (%v, %d), want (SADirOut, 6)", p.Dir, p.UpperProto)
			}
			if p.Src != nil || p.SrcRange != realVPPReadbackForeignSrcRange {
				t.Errorf("foreign range src = (%v, %q), want (nil, %q)", p.Src, p.SrcRange, realVPPReadbackForeignSrcRange)
			}
			if p.Dst == nil || p.Dst.String() != realVPPReadbackForeignDstCIDR || p.DstRange != "" {
				t.Errorf("foreign range dst = (%v, %q), want (%q, \"\")", p.Dst, p.DstRange, realVPPReadbackForeignDstCIDR)
			}
			if !p.SrcPort.IsAny() || p.SrcPortRange != realVPPReadbackForeignPortRange {
				t.Errorf("foreign range src port = (%+v, %q), want (any, %q)", p.SrcPort, p.SrcPortRange, realVPPReadbackForeignPortRange)
			}
			if p.DstPort != ExactPortMatch(443) || p.DstPortRange != "" {
				t.Errorf("foreign range dst port = (%+v, %q), want (exact 443, \"\")", p.DstPort, p.DstPortRange)
			}

		case p.SPDName() == realVPPReadbackForeignSPDName && p.Action == SPActionDiscard:
			sawForeignV6Discard = true
			if p.IfIndex != 0 || p.OwnerKnown || p.Role != PolicyRoleUnspecified {
				t.Errorf("foreign IPv6 discard metadata = ifIndex:%d ownerKnown:%v role:%v", p.IfIndex, p.OwnerKnown, p.Role)
			}
			if p.Dir != SADirIn || p.UpperProto != 0 {
				t.Errorf("foreign IPv6 discard dir/proto = (%v, %d), want (SADirIn, 0)", p.Dir, p.UpperProto)
			}
			if p.Src != nil || p.SrcRange != realVPPReadbackForeignV6SrcRng {
				t.Errorf("foreign IPv6 discard src = (%v, %q), want (nil, %q)", p.Src, p.SrcRange, realVPPReadbackForeignV6SrcRng)
			}
			if p.Dst == nil || p.Dst.String() != realVPPReadbackForeignV6DstCIDR || p.DstRange != "" {
				t.Errorf("foreign IPv6 discard dst = (%v, %q), want (%q, \"\")", p.Dst, p.DstRange, realVPPReadbackForeignV6DstCIDR)
			}

		case p.SPDName() == realVPPReadbackForeignSPDName && p.Action == SPActionProtect:
			sawForeignProtect = true
			if p.IfIndex != 0 || p.OwnerKnown || p.Role != PolicyRoleUnspecified {
				t.Errorf("foreign protect metadata = ifIndex:%d ownerKnown:%v role:%v", p.IfIndex, p.OwnerKnown, p.Role)
			}
			if p.Dir != SADirOut {
				t.Errorf("foreign protect dir = %v, want SADirOut", p.Dir)
			}
			if p.Src == nil || p.Src.String() != realVPPReadbackForeignProtSrc || p.Dst == nil || p.Dst.String() != realVPPReadbackForeignProtDst {
				t.Errorf("foreign protect selector = %v -> %v, want %s -> %s",
					p.Src, p.Dst, realVPPReadbackForeignProtSrc, realVPPReadbackForeignProtDst)
			}
			if p.Mode != ModeTunnel || !p.TunnelSrc.Equal(wantForeignTunSrc) || !p.TunnelDst.Equal(wantForeignTunDst) {
				t.Errorf("foreign protect tunnel = mode:%d %v -> %v, want ModeTunnel %s -> %s",
					p.Mode, p.TunnelSrc, p.TunnelDst, realVPPReadbackForeignTunSrc, realVPPReadbackForeignTunDst)
			}
		}
	}

	if !sawOpBypass || !sawAnyV6Bypass || !sawOwnedBypass || !sawProtect || !sawForeignRange || !sawForeignV6Discard || !sawForeignProtect {
		t.Fatalf("ListPolicies missing expected entries: opBypass=%v anyV6Bypass=%v ownedBypass=%v protect=%v foreignRange=%v foreignV6Discard=%v foreignProtect=%v (total=%d)",
			sawOpBypass, sawAnyV6Bypass, sawOwnedBypass, sawProtect, sawForeignRange, sawForeignV6Discard, sawForeignProtect, len(pols))
	}
}
