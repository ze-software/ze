// Design: docs/architecture/testing/interop.md -- the cleartext and AC-10 inbound proof of the real VPP ipsec scenario
// Overview: vppevidencerun.go -- runIPsec, which runs this probe after its own checks
// Related: vppevidencempls.go -- the packet-generator pcap pattern and the trace readers reused here
//
// The cleartext and AC-10 proof holds VPP to what RFC 4301 Section 5.2,
// RFC 3948 Sections 2.1-2.3, and RFC 7296 Section 2.23 owe packets arriving on
// a WAN interface whose SPD holds inbound PROTECT, DISCARD, and BYPASS entries
// plus Ze's IKE UDP 500/4500 BYPASS entries. RFC 4301 Section 5.2 step 3b:
// "If there is a match and the packet is to be discarded or bypassed, do so."
// A cleartext packet whose selectors match a PROTECT entry arrived without the
// protection it was owed, and is discarded too. SA-less ESP and AH addressed
// to the local tunnel endpoint must never match UDP 500/4500 IKE BYPASS
// entries, while UDP 500 IKE, RFC 3948 UDP 4500 NAT-T keepalives (len 9, 0xff),
// and UDP 4500 IKE (zero 4-byte non-ESP marker) pass, SA-less ESP-in-UDP drops,
// and transit ESP honors operator BYPASS/DISCARD in priority order with
// DISCARD winning equal-priority ties.
//
// Upstream VPP fails both AC-8 (forwarding cleartext unjudged, measured on
// v26.06, 2026-11-20) and AC-10 (matching SA-less ESP/AH against IKE BYPASS
// entries and favoring BYPASS over DISCARD regardless of priority). The run's
// default image carries Ze's patches 0106 and 0109
// (third_party/vpp-patches-v26.06/README.md), so the proof passes there and
// fails on an upstream image named through ZE_VPP_DOCKER_IMAGE. Each check
// fails when VPP's fate for the frame, or the ipsec4-input-feature count that
// names the rule which decided it, is not what the check owes, and when the
// measurement itself did not happen: the generator sent nothing, or VPP's
// IPsec input node did not count the frame.
package testdeployment

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/test/vppcleartext"
)

// The probe interface. Its address, the SPD's selectors and the SA are
// internal/test/vppcleartext's, which
// internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go installs
// from too. pg0 is not used because mpls-label-pop creates it later in the same
// container.
const (
	vppCleartextInterface    = "pg1"
	vppCleartextInterfaceMAC = "02:fe:00:00:45:01"
	vppCleartextAddress      = vppcleartext.Host + "/24"
	vppCleartextProbeTest    = "^TestVPPRealCleartextProbe$"
	vppReadbackProbeTest     = "^TestVPPRealReadbackProbe$"
	vppCatchAllProbeTest     = "^TestVPPRealCleartextCatchAllProbe$"
	vppIPsecAPISocketEnv     = "ZE_VPP_IPSEC_API_SOCKET"
	vppIPsecInterfaceEnv     = "ZE_VPP_IPSEC_INTERFACE"
	vppIPsecSPDIDEnv         = "ZE_VPP_IPSEC_SPD_ID"
	vppIPsecCatchAllStageEnv = "ZE_VPP_IPSEC_CATCHALL_STAGE"
	vppIPsecSA1PacketsEnv    = "ZE_VPP_IPSEC_SA1_PACKETS"
	vppIPsecSA1BytesEnv      = "ZE_VPP_IPSEC_SA1_BYTES"
	vppIPsecSA2PacketsEnv    = "ZE_VPP_IPSEC_SA2_PACKETS"
	vppIPsecSA2BytesEnv      = "ZE_VPP_IPSEC_SA2_BYTES"
	vppIPsecAPISocketPath    = "/run/vpp/api.sock"
	// vppCleartextESPSPI is an SPI no installed SA holds, so an ESP or AH frame
	// carrying it can only be judged by the DISCARD and BYPASS entries.
	vppCleartextESPSPI = 0x0000beef
	// vppPGStreamNameMax is how much of a stream name `show packet-generator`
	// prints: the run on v26.06 showed "probe-cleartext-protect" as
	// "probe-cleartext-".
	vppPGStreamNameMax = 16
	// vppAC10UnmatchedSource is an IPv4 source matching no operator DISCARD,
	// BYPASS, or PROTECT entry, so frames addressed to vppcleartext.Host test
	// the IKE UDP 500/4500 BYPASS entries and default drop directly.
	vppAC10UnmatchedSource = "100.64.51.10"
	// vppAC10TransitTarget is an IPv4 destination outside vppcleartext.Local
	// (transit traffic not addressed to Ze), matching the probe's overlapping
	// transit BYPASS (100.64.49.0/24) and DISCARD (100.64.49.128/25) entries.
	vppAC10TransitTarget = "100.64.50.10"
	// Inner echo source addresses and SPD entry descriptions shared across the
	// SA #1 (UDPEncap: false) and SA #2 (UDPEncap: true) dual-form probe frames.
	vppCleartextProtectInnerSource = "100.64.46.10"
	vppUDPEncapProtectInnerSource  = "100.64.52.10"
	vppSA1ProtectEntry             = "the inbound PROTECT entry 100.64.46.0/24 and its SA"
	vppSA2ProtectEntry             = "the inbound PROTECT entry 100.64.52.0/24 and its UDP-encap SA"
	vppIPsecNATTPort               = 4500
	vppIPsecNATMappedSrcPort       = 54321
	vppSACounterPacketsField       = "SA tx/rx packets"
	vppSACounterSeqField           = "SA inbound seq"
	vppSACounterReplayedField      = "SA replayed packet"
	vppSACounterDecryptedReason    = "on decrypted frame"
	vppSACounterUnchangedReason    = "on non-matching frame"
	vppShowIPsecSACmd              = "show ipsec sa"
	vppCleartextInstallCheck       = "probe-install"
	vppCleartextReadbackCheck      = "probe-readback"
	vppCatchAllDiscardInstallCheck = "probe-catchall-discard-install"
	vppCatchAllBypassInstallCheck  = "probe-catchall-bypass-install"
	vppCatchAllRemoveCheck         = "probe-catchall-remove"
	vppCheckESPUnmatched           = "probe-esp-unmatched"
	vppCheckESPUDP4500Unmatched    = "probe-esp-udp4500-unmatched"
	vppSA1Prefix                   = "SA #1: "
	vppSA2Prefix                   = "SA #2: "
)

// The node and the error reasons of VPP's IPv4 IPsec input, as
// foreach_ipsec_input_error spells them (src/vnet/ipsec/ipsec_input.c, FDio/vpp
// v26.06). The IPv4 loop adds every frame it did not hand to an ESP or AH lookup
// to "IPSec policy not matched", the cleartext it passes included, so that reason
// alone never says whether a frame was dropped: the trace does.
const (
	vppIPsecInputNode     = "ipsec4-input-feature"
	vppIPsecInputReceived = "IPSec pkts received"
	vppIPsecInputMatch    = "IPSec policy match"
	vppIPsecInputNoMatch  = "IPSec policy not matched"
	vppIPsecInputBypass   = "IPSec policy bypass" //nolint:gosec // a VPP error reason, not a credential
	vppIPsecInputDiscard  = "IPSec policy discard"
	// The two reasons Ze's patch adds (0106-ipsec-judge-unprotected-inbound-traffic.patch).
	vppIPsecInputCleartextProtect = "IPSec cleartext matched protect"
	vppIPsecInputDecrypted        = "IPSec decrypted packet"
)

// vppProbePacketKind names the L3/L4 payload built for one probe frame.
// Zero (Unspecified) preserves the legacy esp/ICMP dispatch of
// vppCleartextProbeFrames.
type vppProbePacketKind uint8

const (
	vppProbePacketUnspecified vppProbePacketKind = iota
	vppProbePacketICMP
	vppProbePacketESP
	vppProbePacketAH
	vppProbePacketUDP500IKE
	vppProbePacketUDP4500Keepalive
	vppProbePacketUDP4500IKE
	vppProbePacketUDP4500ESP
)

// vppCleartextCount is one ipsec4-input-feature count a frame is owed.
type vppCleartextCount struct {
	reason string
	count  int64
}

// vppSACounters holds the per-SA packet, byte, sequence, and replay counters
// reported by VPP v26.06 `show ipsec sa <index>` (format_ipsec_sa).
type vppSACounters struct {
	Packets    uint64
	Bytes      uint64
	InboundSeq uint64
	Replayed   uint64
}

// vppSATarget names which probe SA (or both) caused a counter mismatch so
// runCleartextProbe attaches the corresponding raw `show ipsec sa` output.
type vppSATarget uint8

const (
	vppSATargetUnspecified vppSATarget = iota
	vppSATargetPrimary
	vppSATargetUDPEncap
	vppSATargetBoth
)

// vppSACounterParseError wraps a counter parse failure from `show ipsec sa` so
// callers distinguish unreadable VPP output (a failed proof check) from a
// container query transport error.
type vppSACounterParseError struct {
	err error
}

func (e vppSACounterParseError) Error() string {
	return e.err.Error()
}

func (e vppSACounterParseError) Unwrap() error {
	return e.err
}

func (c vppSACounters) isInitialZero() bool {
	if c.Packets != 0 {
		return false
	}
	if c.InboundSeq != 0 {
		return false
	}
	return c.Replayed == 0
}

func formatVPPSACounters(c vppSACounters) string {
	var tb textbuf.Buffer
	return tb.Str("SA packets=").Uint(c.Packets).
		Str(" seq=").Uint(c.InboundSeq).
		Str(" replayed=").Uint(c.Replayed).String()
}

// vppCleartextProbeFrame is one frame of the proof and what it is owed.
type vppCleartextProbeFrame struct {
	check string
	// stream is the packet-generator stream that sends the frame. VPP v26.06's
	// `show packet-generator` prints a stream name cut to its first
	// vppPGStreamNameMax characters, so a longer name is never found there.
	stream string
	source string
	target string
	// tunnelRemote overrides vppcleartext.TunnelRemote for decrypted probe
	// frames when targeting another SA (such as SA #2).
	tunnelRemote string
	spi          uint32
	seq          uint32
	udpSrcPort   uint16
	esp          bool
	// kind overrides the legacy esp/ICMP dispatch for AC-10 frames (AH, UDP 500,
	// RFC 3948 UDP 4500 keepalive/IKE/ESP-in-UDP).
	kind vppProbePacketKind
	// decrypt says the frame is ESP the probe's SA decrypts, built by
	// decryptedProbePacket: source and target are its inner datagram's.
	decrypt bool
	// udpEncap wraps a decrypted ESP probe frame in RFC 3948 UDP-4500.
	udpEncap bool
	// udpZeroChecksum writes 0x0000 in the IPv4 UDP checksum field per RFC 3948
	// Section 2.1 when udpEncap is true.
	udpZeroChecksum bool
	// expectReplay says esp4-decrypt must drop the frame as a replay without
	// re-entering ipsec4-input-feature.
	expectReplay bool
	// entry names the SPD entry whose selectors the frame matches.
	entry string
	// owed is what RFC 4301 Section 5.2 / RFC 3948 / RFC 7296 requires of that frame, in words.
	owed string
	// fate is what the frame is owed after ip4-input: forwarded or dropped.
	fate vppTraceFate
	// counts are the ipsec4-input-feature counts that name the rule which
	// must decide the frame.
	counts []vppCleartextCount
}

// packetKind resolves the frame's concrete packet kind for cleartextProbePacket
// and frameKindDescription.
func (f vppCleartextProbeFrame) packetKind() vppProbePacketKind {
	if f.kind != vppProbePacketUnspecified {
		return f.kind
	}
	if f.esp {
		return vppProbePacketESP
	}
	return vppProbePacketICMP
}

// received answers how many times the frame passes ipsec4-input-feature: once
// for non-decrypted or replayed frames, and twice for a frame the SA decrypts
// whose inner datagram re-enters the node.
func (f vppCleartextProbeFrame) received() int64 {
	if !f.decrypt {
		return 1
	}
	if f.expectReplay {
		return 1
	}
	return 2
}

func (f vppCleartextProbeFrame) effectiveSPI() uint32 {
	if f.spi != 0 {
		return f.spi
	}
	return vppcleartext.SPI
}

func (f vppCleartextProbeFrame) effectiveSeq() uint32 {
	if f.seq != 0 {
		return f.seq
	}
	return 1
}

func (f vppCleartextProbeFrame) effectiveTunnelRemote() string {
	if f.tunnelRemote != "" {
		return f.tunnelRemote
	}
	return vppcleartext.TunnelRemote
}

func (f vppCleartextProbeFrame) effectiveUDPSrcPort() uint16 {
	if f.udpSrcPort != 0 {
		return f.udpSrcPort
	}
	return vppIPsecNATTPort
}

func (f vppCleartextProbeFrame) frameLen() int {
	if !f.decrypt {
		return vppCleartextFrameLen
	}
	if f.udpEncap {
		return vppDecryptedUDPFrameLen
	}
	return vppDecryptedFrameLen
}

func (f vppCleartextProbeFrame) targetsInstalledSA() bool {
	if f.decrypt {
		return true
	}
	return f.expectReplay
}

func (f vppCleartextProbeFrame) checksSACounters() bool {
	if f.targetsInstalledSA() {
		return true
	}
	if f.check == vppCheckESPUnmatched {
		return true
	}
	return f.check == vppCheckESPUDP4500Unmatched
}

var vppCleartextProbeFrames = []vppCleartextProbeFrame{
	{check: "probe-cleartext-protect", stream: "ct-protect", source: vppCleartextProtectInnerSource, target: vppcleartext.Host,
		entry: "the inbound PROTECT entry 100.64.46.0/24",
		owed:  "RFC 4301 Section 5.2 step 3b requires it discarded: it has no SPD-I match",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputCleartextProtect, 1}}},
	{check: "probe-cleartext-discard", stream: "ct-discard", source: "100.64.47.10", target: vppcleartext.Host,
		entry: "the inbound DISCARD entry 100.64.47.0/24",
		owed:  "RFC 4301 Section 5.2 step 3b requires it discarded",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputDiscard, 1}}},
	{check: "probe-cleartext-bypass", stream: "ct-bypass", source: "100.64.48.10", target: vppcleartext.Host,
		entry: "the inbound BYPASS entry 100.64.48.0/24",
		owed:  "RFC 4301 Section 5.2 step 3b requires it passed",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputBypass, 1}}},
	// The two ESP frames verify both AC-9 (inbound selector orientation: source
	// in remote range, destination in local range) and AC-10 (SA-less ESP
	// addressed to vppcleartext.Host must not match Ze's UDP 500/4500 IKE
	// BYPASS entries and must hit the operator DISCARD entry instead).
	{check: "probe-esp-discard", stream: "esp-discard", source: "100.64.47.10", target: vppcleartext.Host, esp: true,
		entry: "the inbound DISCARD entry 100.64.47.0/24, source in its remote range",
		owed:  "the DISCARD entry is owed the match without matching IKE BYPASS",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputDiscard, 1}, {vppIPsecInputBypass, 0}}},
	{check: "probe-esp-discard-reversed", stream: "esp-discard-rev", source: "100.64.45.10", target: "100.64.47.1", esp: true,
		entry: "the inbound DISCARD entry 100.64.47.0/24 only with source and destination exchanged",
		owed:  "the DISCARD entry is owed no match",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputDiscard, 0}, {vppIPsecInputNoMatch, 1}}},
	// ESP from the tunnel's remote end that the inbound SA decrypts, carrying an
	// echo from the PROTECT entry's remote range: the decrypted datagram re-enters
	// ipsec4-input-feature on pg1 and must pass on the decrypt node's mark.
	{check: "probe-esp-decrypted", stream: "esp-decrypt", source: vppCleartextProtectInnerSource, target: vppcleartext.Host, decrypt: true,
		entry: vppSA1ProtectEntry,
		owed:  "the traffic the SA decrypts is owed delivery",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputMatch, 1}, {vppIPsecInputDecrypted, 1}}},
}

// vppDualFormProbeFrames holds the dual-form ESP reception and cross-form
// anti-replay proof frames across SA #1 (UDPEncap: false) and SA #2
// (UDPEncap: true). SA #1's bare ESP seq=1 frame is probe-esp-decrypted above.
var vppDualFormProbeFrames = []vppCleartextProbeFrame{
	{check: "probe-esp-udp4500-decrypted", stream: "esp-4500-dec",
		source: vppCleartextProtectInnerSource, target: vppcleartext.Host,
		tunnelRemote: vppcleartext.TunnelRemote, spi: vppcleartext.SPI, seq: 2,
		decrypt: true, udpEncap: true, udpSrcPort: vppIPsecNATMappedSrcPort,
		entry: vppSA1ProtectEntry,
		owed:  "RFC 7296 Section 2.23 and RFC 3948 Section 2.1 require UDP-4500 ESP with a non-zero UDP checksum to decrypt on the UDPEncap:false SA",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputMatch, 1}, {vppIPsecInputDecrypted, 1}}},
	{check: "probe-esp-udp4500-zero-csum", stream: "esp-4500-zcsum",
		source: vppCleartextProtectInnerSource, target: vppcleartext.Host,
		tunnelRemote: vppcleartext.TunnelRemote, spi: vppcleartext.SPI, seq: 3,
		decrypt: true, udpEncap: true, udpSrcPort: vppIPsecNATTPort, udpZeroChecksum: true,
		entry: vppSA1ProtectEntry,
		owed:  "RFC 3948 Section 2.1 requires UDP-4500 ESP with a zero UDP checksum to decrypt on the same inbound SA",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputMatch, 1}, {vppIPsecInputDecrypted, 1}}},
	{check: "probe-esp-cross-form-replay", stream: "esp-replay-xf",
		source: vppCleartextProtectInnerSource, target: vppcleartext.Host,
		tunnelRemote: vppcleartext.TunnelRemote, spi: vppcleartext.SPI, seq: 1,
		decrypt: true, udpEncap: true, udpSrcPort: vppIPsecNATMappedSrcPort, expectReplay: true,
		entry: vppSA1ProtectEntry,
		owed:  "RFC 4303 Section 3.4.3 requires UDP-4500 ESP replaying bare-ESP seq 1 to drop on the SA's shared anti-replay window",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputMatch, 1}, {vppIPsecInputDecrypted, 0}}},
	{check: "probe-esp-udpencap-udp4500", stream: "ue-esp-4500",
		source: vppUDPEncapProtectInnerSource, target: vppcleartext.Host,
		tunnelRemote: vppcleartext.UDPEncapTunnelRemote, spi: vppcleartext.UDPEncapSPI, seq: 1,
		decrypt: true, udpEncap: true, udpSrcPort: vppIPsecNATTPort,
		entry: vppSA2ProtectEntry,
		owed:  "RFC 7296 Section 2.23 requires UDP-4500 ESP to decrypt on the UDPEncap:true inbound SA",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputMatch, 1}, {vppIPsecInputDecrypted, 1}}},
	{check: "probe-esp-udpencap-bare", stream: "ue-esp-bare",
		source: vppUDPEncapProtectInnerSource, target: vppcleartext.Host,
		tunnelRemote: vppcleartext.UDPEncapTunnelRemote, spi: vppcleartext.UDPEncapSPI, seq: 2,
		decrypt: true,
		entry:   vppSA2ProtectEntry,
		owed:    "RFC 7296 Section 2.23 requires bare ESP to decrypt on the UDPEncap:true inbound SA",
		fate:    vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputMatch, 1}, {vppIPsecInputDecrypted, 1}}},
}

// vppAC10ProbeFrames holds the AC-10 inbound L4 / RFC 3948 UDP 4500 / AH /
// SA-less ESP / transit priority-order proof frames run after
// vppCleartextProbeFrames on the same bound pg1 SPD.
var vppAC10ProbeFrames = []vppCleartextProbeFrame{
	{check: vppCheckESPUnmatched, stream: "esp-unmatched", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketESP,
		entry: "no SA or operator rule (only IKE UDP 500/4500 BYPASS holds 100.64.45.1)",
		owed:  "RFC 4301 Section 5.2 requires unmatched SA-less ESP dropped without hitting IKE BYPASS",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputNoMatch, 1}, {vppIPsecInputBypass, 0}}},
	{check: "probe-ah-unmatched", stream: "ah-unmatched", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketAH,
		entry: "no SA or operator rule (only IKE UDP 500/4500 BYPASS holds 100.64.45.1)",
		owed:  "RFC 4301 Section 5.2 requires unmatched SA-less AH dropped without hitting IKE BYPASS",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputNoMatch, 1}, {vppIPsecInputBypass, 0}}},
	{check: "probe-ike-udp500", stream: "ike-udp500", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketUDP500IKE,
		entry: "Ze's explicit IKE UDP 500 BYPASS entry for 100.64.45.1",
		owed:  "RFC 4301 Section 5.2 requires IKE UDP 500 to pass on the explicit IKE BYPASS entry",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputBypass, 1}, {vppIPsecInputNoMatch, 0}}},
	{check: "probe-ike-udp4500-keepalive", stream: "ike-4500-ka", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketUDP4500Keepalive,
		entry: "Ze's explicit IKE UDP 4500 BYPASS entry for 100.64.45.1",
		owed:  "RFC 3948 Section 2.3 requires a 1-octet 0xff NAT-T keepalive on UDP 4500 to pass as IKE",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputBypass, 1}, {vppIPsecInputNoMatch, 0}}},
	{check: "probe-ike-udp4500-nonesp", stream: "ike-4500-ike", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketUDP4500IKE,
		entry: "Ze's explicit IKE UDP 4500 BYPASS entry for 100.64.45.1",
		owed:  "RFC 7296 Section 2.23 requires UDP 4500 with a zero 4-octet non-ESP marker to pass as IKE",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputBypass, 1}, {vppIPsecInputNoMatch, 0}}},
	{check: vppCheckESPUDP4500Unmatched, stream: "esp-4500-unm", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketUDP4500ESP,
		entry: "no SA or operator rule (UDP 4500 non-zero SPI classifies as ESP, not IKE)",
		owed:  "RFC 3948 Section 2.1 and RFC 7296 Section 2.23 require SA-less ESP-in-UDP dropped without hitting IKE BYPASS",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputNoMatch, 1}, {vppIPsecInputBypass, 0}}},
	{check: "probe-transit-esp-bypass", stream: "tr-esp-bypass", source: "100.64.49.10", target: vppAC10TransitTarget,
		kind:  vppProbePacketESP,
		entry: "the transit operator inbound BYPASS entry 100.64.49.0/24 -> 100.64.50.0/24",
		owed:  "transit ESP not addressed to Ze must still match operator BYPASS",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputBypass, 1}, {vppIPsecInputDiscard, 0}}},
	{check: "probe-transit-esp-discard-tie", stream: "tr-esp-disc-tie", source: "100.64.49.130", target: vppAC10TransitTarget,
		kind:  vppProbePacketESP,
		entry: "overlapping equal-priority transit BYPASS 100.64.49.0/24 and DISCARD 100.64.49.128/25",
		owed:  "AC-10 requires equal-priority DISCARD to beat BYPASS on transit ESP",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputDiscard, 1}, {vppIPsecInputBypass, 0}}},
}

// vppCatchAllProbeFrames holds the live bound-WAN catch-all probe frames run
// AFTER runReadbackProbe completes. Both send the identical unmatched non-IKE
// inbound ICMP echo (from vppAC10UnmatchedSource to vppcleartext.Host), first
// with PolicyRoleCatchAll SPActionDiscard installed and then after upserting
// PolicyRoleCatchAll SPActionBypass on the same selector.
var vppCatchAllProbeFrames = []vppCleartextProbeFrame{
	{check: "probe-catchall-discard", stream: "ca-discard", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketICMP,
		entry: "the bound WAN PolicyRoleCatchAll DISCARD entry (0.0.0.0/0 -> 0.0.0.0/0, PriorityUnmatched)",
		owed:  "RFC 4301 Section 4.4.1 and Section 5.2 require unmatched inbound cleartext dropped under unmatched discard",
		fate:  vppTraceFateDropped, counts: []vppCleartextCount{{vppIPsecInputDiscard, 1}, {vppIPsecInputNoMatch, 0}, {vppIPsecInputBypass, 0}}},
	{check: "probe-catchall-bypass", stream: "ca-bypass", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
		kind:  vppProbePacketICMP,
		entry: "the bound WAN PolicyRoleCatchAll BYPASS entry (0.0.0.0/0 -> 0.0.0.0/0, PriorityUnmatched)",
		owed:  "unmatched bypass must forward the identical unmatched inbound cleartext after upserting over DISCARD",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputBypass, 1}, {vppIPsecInputDiscard, 0}, {vppIPsecInputNoMatch, 0}}},
}

// vppTraceFate is what VPP's trace shows became of one probe frame.
type vppTraceFate uint8

const (
	vppTraceFateUnspecified vppTraceFate = iota
	vppTraceFateForwarded
	vppTraceFateDropped
)

// runCleartextProbe creates the probe interface, has the IKE dataplane backend
// resolve its name through iface.ResolveVPPIndex and install the probe's
// inbound SPD and dual-form SAs on it, then sends each AC-8/AC-9, dual-form,
// and AC-10 frame, asserting VPP's trace fate, ipsec4-input-feature counts,
// and per-SA `show ipsec sa <index>` counter deltas. A query failure is an
// operating error.
func (v *VPP) runCleartextProbe(container, work string) ([]VPPCheck, error) {
	wantIndex, err := v.createCleartextInterface(container)
	if err != nil {
		return nil, err
	}
	var tb textbuf.Buffer
	probe := tb.Str("/src/").Str(filepath.ToSlash(vppIPsecProbeRel(v.Goarch))).String()
	output, ok := v.containerTextWith(container, []interoplab.EnvironmentVariable{
		{Name: vppIPsecAPISocketEnv, Value: vppIPsecAPISocketPath},
		{Name: vppIPsecInterfaceEnv, Value: vppCleartextInterface},
	}, probe, "-test.run", vppCleartextProbeTest, "-test.v")
	// refuse-by-default: guards runIPsec -- a non-zero probe exit is reported as a failed VPPCheck rather than an operating error.
	if !ok {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck,
			"the IKE dataplane backend could not install the cleartext probe's inbound SPD", output, nil)}, nil
	}
	spdID, err := parseCleartextProbe(output)
	if err != nil {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck, err.Error(), output, nil)}, nil
	}
	gotIndex, err := parseCleartextSwIfIndex(output)
	if err != nil {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck, err.Error(), output, nil)}, nil
	}
	if gotIndex != wantIndex {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck,
			tbDetail("cleartext probe resolved ", vppCleartextInterface, " to sw_if_index ",
				strconv.Itoa(gotIndex), ", want ", strconv.Itoa(wantIndex)), output, nil)}, nil
	}
	all, err := v.query(container, "show ipsec all")
	if err != nil {
		return nil, err
	}
	if reason := cleartextSPDMissing(all, spdID); reason != "" {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck, reason, all, nil)}, nil
	}
	saSummary, err := v.query(container, vppShowIPsecSACmd)
	if err != nil {
		return nil, err
	}
	sa1Idx, err := findVPPSAIndexBySPI(saSummary, vppcleartext.SPI)
	if err != nil {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck, tbDetail(vppSA1Prefix, err.Error()), saSummary, nil)}, nil
	}
	sa2Idx, err := findVPPSAIndexBySPI(saSummary, vppcleartext.UDPEncapSPI)
	if err != nil {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck, tbDetail(vppSA2Prefix, err.Error()), saSummary, nil)}, nil
	}
	sa1Before, sa1Detail, err := v.readVPPSACounters(container, sa1Idx)
	if err != nil {
		if _, isParse := errors.AsType[vppSACounterParseError](err); isParse {
			return []VPPCheck{failVPPCheck(vppCleartextInstallCheck, tbDetail(vppSA1Prefix, err.Error()), sa1Detail, nil)}, nil
		}
		return nil, err
	}
	if !sa1Before.isInitialZero() {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck,
			tbDetail("SA #1 [", sa1Idx, "] did not start at zero counters: ", formatVPPSACounters(sa1Before)),
			sa1Detail, nil)}, nil
	}
	sa2Before, sa2Detail, err := v.readVPPSACounters(container, sa2Idx)
	if err != nil {
		if _, isParse := errors.AsType[vppSACounterParseError](err); isParse {
			return []VPPCheck{failVPPCheck(vppCleartextInstallCheck, tbDetail(vppSA2Prefix, err.Error()), sa2Detail, nil)}, nil
		}
		return nil, err
	}
	if !sa2Before.isInitialZero() {
		return []VPPCheck{failVPPCheck(vppCleartextInstallCheck,
			tbDetail("SA #2 [", sa2Idx, "] did not start at zero counters: ", formatVPPSACounters(sa2Before)),
			sa2Detail, nil)}, nil
	}

	allFrames := make([]vppCleartextProbeFrame, 0,
		len(vppCleartextProbeFrames)+len(vppDualFormProbeFrames)+len(vppAC10ProbeFrames))
	allFrames = append(allFrames, vppCleartextProbeFrames...)
	allFrames = append(allFrames, vppDualFormProbeFrames...)
	allFrames = append(allFrames, vppAC10ProbeFrames...)

	checks := make([]VPPCheck, 0, 2+len(allFrames))
	checks = append(checks, passVPPCheck(vppCleartextInstallCheck,
		tbDetail("real VPP holds SPD ", spdID, " bound to named WAN ", vppCleartextInterface,
			" (sw_if_index ", strconv.Itoa(gotIndex),
			") with inbound PROTECT, DISCARD, BYPASS, transit entries, and SAs [",
			sa1Idx, "] (UDPEncap=false) and [", sa2Idx, "] (UDPEncap=true)")))

	for i := range allFrames {
		frame := allFrames[i]
		check, err := v.traceCleartextFrame(container, work, frame)
		if err != nil {
			return nil, err
		}
		if check.Verdict != VPPProofPass {
			checks = append(checks, check)
			return checks, nil
		}
		if frame.checksSACounters() {
			sa1After, sa1Raw, err := v.readVPPSACounters(container, sa1Idx)
			if err != nil {
				if _, isParse := errors.AsType[vppSACounterParseError](err); isParse {
					checks = append(checks, failVPPCheck(frame.check, tbDetail(vppSA1Prefix, err.Error()), sa1Raw, nil))
					return checks, nil
				}
				return nil, err
			}
			sa2After, sa2Raw, err := v.readVPPSACounters(container, sa2Idx)
			if err != nil {
				if _, isParse := errors.AsType[vppSACounterParseError](err); isParse {
					checks = append(checks, failVPPCheck(frame.check, tbDetail(vppSA2Prefix, err.Error()), sa2Raw, nil))
					return checks, nil
				}
				return nil, err
			}
			summary, fault, failedSA := judgeTwoSACounters(frame, sa1Before, sa1After, sa2Before, sa2After)
			if fault != "" {
				var rawDetail string
				switch failedSA {
				case vppSATargetPrimary:
					rawDetail = sa1Raw
				case vppSATargetUDPEncap:
					rawDetail = sa2Raw
				case vppSATargetBoth:
					rawDetail = tbDetail(sa1Raw, "\n", sa2Raw)
				case vppSATargetUnspecified:
					panic("BUG: judgeTwoSACounters returned a fault with unspecified SA target")
				}
				checks = append(checks, failVPPCheck(frame.check, tbDetail(check.Detail, "; ", fault), rawDetail, nil))
				return checks, nil
			}
			check.Detail = tbDetail(check.Detail, "; ", summary)
			sa1Before = sa1After
			sa2Before = sa2After
		}
		checks = append(checks, check)
	}
	// The per-entry packet counters, as evidence beside the node's own counts.
	spd, err := v.query(container, "show ipsec spd")
	if err != nil {
		return nil, err
	}
	checks[0].Evidence = tailLines(spd)
	readbackCheck := v.runReadbackProbe(container, probe, spdID, sa1Before, sa2Before)
	checks = append(checks, readbackCheck)
	if readbackCheck.Verdict != VPPProofPass {
		return checks, nil
	}
	catchAllChecks, err := v.runCatchAllProbe(container, work, probe, spdID)
	if err != nil {
		return nil, err
	}
	checks = append(checks, catchAllChecks...)
	return checks, nil
}

func (v *VPP) runCatchAllProbeStage(container, probe, spdID, stage, checkName, detail string) VPPCheck {
	output, ok := v.containerTextWith(container, []interoplab.EnvironmentVariable{
		{Name: vppIPsecAPISocketEnv, Value: vppIPsecAPISocketPath},
		{Name: vppIPsecInterfaceEnv, Value: vppCleartextInterface},
		{Name: vppIPsecSPDIDEnv, Value: spdID},
		{Name: vppIPsecCatchAllStageEnv, Value: stage},
	}, probe, "-test.run", vppCatchAllProbeTest, "-test.v")
	if !ok {
		return failVPPCheck(checkName,
			tbDetail("the IKE dataplane backend failed live VPP catch-all stage ", stage), output, nil)
	}
	if err := parseCatchAllStageProbe(output, stage); err != nil {
		return failVPPCheck(checkName, err.Error(), output, nil)
	}
	return passVPPCheck(checkName, detail)
}

// runCatchAllProbe drives the live bound-WAN PolicyRoleCatchAll lifecycle
// AFTER runReadbackProbe completes: installs DISCARD and traces an unmatched
// inbound ICMP packet, upserts BYPASS on the same selector and traces the
// identical packet, then removes the catch-all via RemovePolicyParams.
func (v *VPP) runCatchAllProbe(container, work, probe, spdID string) ([]VPPCheck, error) {
	checks := make([]VPPCheck, 0, 5)

	discardInstall := v.runCatchAllProbeStage(container, probe, spdID, "discard", vppCatchAllDiscardInstallCheck,
		tbDetail("real VPP SPD ", spdID, " accepted PolicyRoleCatchAll SPActionDiscard at PriorityUnmatched"))
	checks = append(checks, discardInstall)
	if discardInstall.Verdict != VPPProofPass {
		return checks, nil
	}

	discardTrace, err := v.traceCleartextFrame(container, work, vppCatchAllProbeFrames[0])
	if err != nil {
		return nil, err
	}
	checks = append(checks, discardTrace)
	if discardTrace.Verdict != VPPProofPass {
		return checks, nil
	}

	bypassInstall := v.runCatchAllProbeStage(container, probe, spdID, "bypass", vppCatchAllBypassInstallCheck,
		tbDetail("real VPP SPD ", spdID, " upserted PolicyRoleCatchAll SPActionBypass over DISCARD at PriorityUnmatched"))
	checks = append(checks, bypassInstall)
	if bypassInstall.Verdict != VPPProofPass {
		return checks, nil
	}

	bypassTrace, err := v.traceCleartextFrame(container, work, vppCatchAllProbeFrames[1])
	if err != nil {
		return nil, err
	}
	checks = append(checks, bypassTrace)
	if bypassTrace.Verdict != VPPProofPass {
		return checks, nil
	}

	removeCheck := v.runCatchAllProbeStage(container, probe, spdID, "remove", vppCatchAllRemoveCheck,
		tbDetail("real VPP SPD ", spdID, " cleanly removed PolicyRoleCatchAll via RemovePolicyParams"))
	checks = append(checks, removeCheck)
	return checks, nil
}

// parseCatchAllStageProbe verifies that TestVPPRealCleartextCatchAllProbe
// completed without skipping and emitted catchall-<stage>-ok.
func parseCatchAllStageProbe(output, stage string) error {
	if strings.Contains(output, "SKIP") {
		return errors.New("the catch-all probe skipped; it must program VPP")
	}
	want := tbDetail("catchall-", stage, "-ok")
	for line := range strings.SplitSeq(output, "\n") {
		rest, found := strings.CutPrefix(strings.TrimSpace(line), vppcleartext.ReportPrefix)
		if !found {
			continue
		}
		if strings.TrimSpace(rest) == want {
			return nil
		}
	}
	return errors.New(tbDetail("the catch-all probe reported no ", want, " line: ", output))
}

// runReadbackProbe runs TestVPPRealReadbackProbe against the same live VPP
// container after real ESP decryption has incremented /net/ipsec/sa counters,
// verifying vppBackend.ListSAs and ListPolicies against vppctl show ipsec sa
// and foreign SPD/SA state.
func (v *VPP) runReadbackProbe(container, probe, spdID string, sa1, sa2 vppSACounters) VPPCheck {
	var tb textbuf.Buffer
	output, ok := v.containerTextWith(container, []interoplab.EnvironmentVariable{
		{Name: vppIPsecAPISocketEnv, Value: vppIPsecAPISocketPath},
		{Name: vppIPsecInterfaceEnv, Value: vppCleartextInterface},
		{Name: vppIPsecSPDIDEnv, Value: spdID},
		{Name: vppIPsecSA1PacketsEnv, Value: tb.Reset().Uint(sa1.Packets).String()},
		{Name: vppIPsecSA1BytesEnv, Value: tb.Reset().Uint(sa1.Bytes).String()},
		{Name: vppIPsecSA2PacketsEnv, Value: tb.Reset().Uint(sa2.Packets).String()},
		{Name: vppIPsecSA2BytesEnv, Value: tb.Reset().Uint(sa2.Bytes).String()},
	}, probe, "-test.run", vppReadbackProbeTest, "-test.v")
	if !ok {
		return failVPPCheck(vppCleartextReadbackCheck,
			"the IKE dataplane backend failed live VPP SAD/SPD readback verification", output, nil)
	}
	summary, err := parseReadbackProbe(output)
	if err != nil {
		return failVPPCheck(vppCleartextReadbackCheck, err.Error(), output, nil)
	}
	return passVPPCheck(vppCleartextReadbackCheck,
		tbDetail("real VPP SAD/SPD readback and /net/ipsec/sa stats verified: ", summary), summary)
}

// parseReadbackProbe extracts the concise readback-ok summary line printed by
// TestVPPRealReadbackProbe and refuses a skipped or silent test run.
func parseReadbackProbe(output string) (string, error) {
	if strings.Contains(output, "SKIP") {
		return "", errors.New("the readback probe skipped; it must verify live VPP SAD/SPD state")
	}
	for line := range strings.SplitSeq(output, "\n") {
		rest, found := strings.CutPrefix(strings.TrimSpace(line), vppcleartext.ReportPrefix)
		if !found {
			continue
		}
		summary := strings.TrimSpace(rest)
		if strings.HasPrefix(summary, "readback-ok ") {
			return summary, nil
		}
	}
	return "", errors.New(tbDetail("the readback probe reported no readback-ok line: ", output))
}

// readVPPOutboundSACounters queries `show ipsec sa <saIndex>` for an outbound
// VPP SA (which prints `outbound seq` rather than `inbound seq`) and parses its
// tx/rx packet, byte, and outbound-seq counters.
func (v *VPP) readVPPOutboundSACounters(container, saIndex string) (vppSACounters, string, error) {
	detail, err := v.query(container, vppCommand(vppShowIPsecSACmd, saIndex))
	if err != nil {
		return vppSACounters{}, "", err
	}
	counters, err := parseVPPOutboundSACounters(detail)
	if err != nil {
		return vppSACounters{}, detail, vppSACounterParseError{err: err}
	}
	return counters, detail, nil
}

// readVPPSACounters queries `show ipsec sa <saIndex>` and parses its per-SA
// packet, byte, inbound-seq, and replay counters. A container query failure
// returns the operating error with empty detail; a parse failure returns
// vppSACounterParseError alongside the raw `show ipsec sa` output.
func (v *VPP) readVPPSACounters(container, saIndex string) (vppSACounters, string, error) {
	detail, err := v.query(container, vppCommand(vppShowIPsecSACmd, saIndex))
	if err != nil {
		return vppSACounters{}, "", err
	}
	counters, err := parseVPPSACounters(detail)
	if err != nil {
		return vppSACounters{}, detail, vppSACounterParseError{err: err}
	}
	return counters, detail, nil
}

// createCleartextInterface adds the probe's packet-generator interface with an
// address, so ip4-input accepts its frames and the local one is delivered, and
// answers its VPP interface index for post-install cross-check.
func (v *VPP) createCleartextInterface(container string) (int, error) {
	for _, command := range []string{
		vppCommand("create packet-generator interface", vppCleartextInterface, "hw-addr", vppCleartextInterfaceMAC),
		vppCommand("set interface ip address", vppCleartextInterface, vppCleartextAddress),
		vppCommand("set interface state", vppCleartextInterface, "up"),
	} {
		if _, err := v.query(container, command); err != nil {
			return 0, err
		}
	}
	interfaces, err := v.query(container, "show interface")
	if err != nil {
		return 0, err
	}
	return parseVPPInterfaceIndex(interfaces, vppCleartextInterface)
}

// parseCleartextProbe answers the SPD id the probe test reported.
func parseCleartextProbe(output string) (string, error) {
	if strings.Contains(output, "SKIP") {
		return "", errors.New("the cleartext probe skipped; it must program VPP")
	}
	for line := range strings.SplitSeq(output, "\n") {
		rest, found := strings.CutPrefix(strings.TrimSpace(line), vppcleartext.ReportPrefix)
		if !found {
			continue
		}
		value, found := strings.CutPrefix(strings.TrimSpace(rest), "spd-id=")
		if !found {
			continue
		}
		if _, err := strconv.ParseUint(value, 10, 32); err != nil {
			continue
		}
		return value, nil
	}
	var tb textbuf.Buffer
	return "", errors.New(tb.Str("the cleartext probe reported no spd-id: ").Str(output).String())
}

// parseCleartextSwIfIndex answers the resolved sw_if_index the probe test reported.
func parseCleartextSwIfIndex(output string) (int, error) {
	for line := range strings.SplitSeq(output, "\n") {
		rest, found := strings.CutPrefix(strings.TrimSpace(line), vppcleartext.ReportPrefix)
		if !found {
			continue
		}
		value, found := strings.CutPrefix(strings.TrimSpace(rest), "sw-if-index=")
		if !found {
			continue
		}
		idx, err := strconv.Atoi(value)
		if err != nil {
			continue
		}
		if idx <= 0 {
			continue
		}
		return idx, nil
	}
	return 0, errors.New(tbDetail("the cleartext probe reported no valid sw-if-index: ", output))
}

// cleartextSPDMissing answers what `show ipsec all` lacks of the probe's SPD, or
// "" when it holds all of it. format_ipsec_policy prints each entry's type with
// the names of foreach_ipsec_spd_policy_type (src/vnet/ipsec/ipsec_spd.h), and
// the binding as "<id> -> <interface>".
func cleartextSPDMissing(all, spdID string) string {
	if !strings.Contains(all, tbDetail(spdID, " -> ", vppCleartextInterface)) {
		return tbDetail("SPD ", spdID, " is not bound to ", vppCleartextInterface)
	}
	for _, kind := range []string{"type ip4-inbound-protect", "type ip4-inbound-discard", "type ip4-inbound-bypass"} {
		if !strings.Contains(all, kind) {
			return tbDetail("real VPP holds no entry of ", kind)
		}
	}
	return ""
}

// traceCleartextFrame sends one probe frame and reads, from VPP alone, whether
// ipsec4-input-feature judged it, what it counted, and whether the frame went on
// to ip4-lookup or was dropped.
func (v *VPP) traceCleartextFrame(container, work string, frame vppCleartextProbeFrame) (VPPCheck, error) {
	file := frame.check + ".pcap"
	if err := writeCleartextPcap(filepath.Join(work, file), frame); err != nil {
		return VPPCheck{}, err
	}
	for _, command := range []string{
		"clear errors",
		"clear trace",
		vppCommand("trace add pg-input", vppTraceCapacity),
		vppCommand("packet-generator new { name", frame.stream, "node ethernet-input interface", vppCleartextInterface,
			"pcap", vppMount+"/"+file, "limit 1 }"),
		vppCommand("packet-generator enable-stream", frame.stream),
	} {
		if _, err := v.query(container, command); err != nil {
			return VPPCheck{}, err
		}
	}
	generated, streams, err := v.awaitQuery(container, "show packet-generator", true, vppPGGenerateWait,
		func(text string) bool { return pgGenerated(text, frame.stream) == 1 })
	if err != nil {
		return VPPCheck{}, err
	}
	trace, err := v.query(container, "show trace")
	if err != nil {
		return VPPCheck{}, err
	}
	counts, err := v.query(container, "show errors")
	if err != nil {
		return VPPCheck{}, err
	}
	if _, err := v.query(container, vppCommand("packet-generator delete", frame.stream)); err != nil {
		return VPPCheck{}, err
	}
	return judgeCleartextFrame(frame, generated, streams, trace, counts), nil
}

// judgeCleartextFrame turns VPP's answers about one frame into its check: it
// passes only when VPP gave the frame the fate it is owed and counted it under
// the rule that owes it.
func judgeCleartextFrame(frame vppCleartextProbeFrame, generated bool, streams, trace, counts string) VPPCheck {
	if !generated {
		return failVPPCheck(frame.check, "the packet generator did not send the probe frame", streams, nil)
	}
	received := vppErrorCount(counts, vppIPsecInputReceived)
	if received != frame.received() {
		var tb textbuf.Buffer
		return failVPPCheck(frame.check, tb.Str(vppIPsecInputNode).Str(" counted ").Int(received).
			Str(" packets where the probe frame owes ").Int(frame.received()).
			Str(", so VPP's IPsec input did not judge the probe frame as sent").String(),
			counts, nil)
	}
	nodes := traceNodes(trace)
	fate := traceFate(nodes)
	if fate == vppTraceFateUnspecified {
		return failVPPCheck(frame.check, "the trace shows the probe frame neither reaching ip4-lookup nor dropped", trace, nil)
	}
	kind := frameKindDescription(frame)
	verb := "forwarded"
	if fate == vppTraceFateDropped {
		verb = "dropped"
	}
	var tb textbuf.Buffer
	tb.Str("real VPP ").Str(verb).Byte(' ').Str(kind).Str(" from ").Str(frame.source).Str(" to ").Str(frame.target).
		Str(", which matches ").Str(frame.entry).Str("; ").Str(vppIPsecInputNode).Str(" counted it as")
	for _, reason := range []string{vppIPsecInputMatch, vppIPsecInputBypass, vppIPsecInputDiscard, vppIPsecInputNoMatch,
		vppIPsecInputCleartextProtect, vppIPsecInputDecrypted} {
		tb.Str(" '").Str(reason).Str("' ").Int(vppErrorCount(counts, reason))
	}
	tb.Str(". ").Str(frame.owed)
	path := strings.Join(nodes, " -> ")
	if fate != frame.fate {
		tb.Str(": VPP did not give it that fate")
		return failVPPCheck(frame.check, tb.String(), path, nil)
	}
	for _, want := range frame.counts {
		if vppErrorCount(counts, want.reason) != want.count {
			tb.Str(": the rule that owes it did not decide it, '").Str(want.reason).Str("' is owed ").Int(want.count)
			return failVPPCheck(frame.check, tb.String(), counts, nil)
		}
	}
	return passVPPCheck(frame.check, tb.String(), path)
}

func frameKindDescription(frame vppCleartextProbeFrame) string {
	if frame.decrypt {
		if frame.expectReplay {
			if frame.udpEncap {
				return "a replayed ICMP echo inside UDP/4500 ESP the inbound SA drops,"
			}
			return "a replayed ICMP echo inside ESP the inbound SA drops,"
		}
		if frame.udpEncap {
			return "an ICMP echo inside UDP/4500 ESP the inbound SA decrypts,"
		}
		return "an ICMP echo inside ESP the inbound SA decrypts,"
	}
	switch frame.packetKind() {
	case vppProbePacketICMP:
		return "cleartext ICMP echo"
	case vppProbePacketESP:
		return "an ESP frame with an unknown SPI"
	case vppProbePacketAH:
		return "an AH frame with an unknown SPI"
	case vppProbePacketUDP500IKE:
		return "an IKE UDP/500 frame"
	case vppProbePacketUDP4500Keepalive:
		return "an RFC 3948 UDP/4500 NAT-T keepalive frame"
	case vppProbePacketUDP4500IKE:
		return "an RFC 7296 UDP/4500 IKE frame"
	case vppProbePacketUDP4500ESP:
		return "an RFC 3948 UDP/4500 SA-less ESP frame"
	case vppProbePacketUnspecified:
		panic("BUG: frameKindDescription received unspecified packet kind")
	}
	panic("BUG: frameKindDescription received unknown packet kind")
}

// traceFate answers what the trace shows became of the frame after ip4-input.
// Every feature of the ip4-unicast arc, ipsec4-input-feature among them, runs
// between ip4-input and ip4-lookup, the arc's end node, and an IPsec drop goes to
// error-drop (foreach_ipsec_input_next). A forwarded echo request can still meet
// error-drop later, as its reply, so the first of the two decides. ethernet-input
// hands an IPv4 frame to ip4-input, or to ip4-input-no-checksum when the
// interface already verified the checksum, so either starts the arc.
func traceFate(nodes []string) vppTraceFate {
	input := slices.IndexFunc(nodes, func(node string) bool {
		return node == "ip4-input" || node == "ip4-input-no-checksum"
	})
	if input < 0 {
		return vppTraceFateUnspecified
	}
	for _, node := range nodes[input+1:] {
		if node == "ip4-lookup" {
			return vppTraceFateForwarded
		}
		if node == "error-drop" {
			return vppTraceFateDropped
		}
	}
	return vppTraceFateUnspecified
}

// vppErrorCount answers the sum of the rows `show errors` prints for VPP's IPv4 IPsec input node and
// reason. show_errors (src/vlib/error.c, FDio/vpp v26.06) prints each row as
// "%10lu%=35v%=35s%=10s": the count, the node, the reason and the severity, one
// row per thread, and omits a counter whose value is zero. A missing row is
// therefore VPP's own zero, not an unread counter.
func vppErrorCount(text, reason string) int64 {
	var sum int64
	for line := range strings.SplitSeq(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if fields[1] != vppIPsecInputNode {
			continue
		}
		if strings.Join(fields[2:len(fields)-1], " ") != reason {
			continue
		}
		count, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		sum += count
	}
	return sum
}

// writeCleartextPcap writes the one Ethernet frame of a probe frame.
func writeCleartextPcap(path string, frame vppCleartextProbeFrame) error {
	var storage [vppDecryptedUDPFrameLen]byte
	packet := storage[:frame.frameLen()]
	if frame.decrypt {
		if err := decryptedProbePacket(packet, frame); err != nil {
			return err
		}
	} else if err := cleartextProbePacket(packet, frame); err != nil {
		return err
	}
	file, err := os.Create(path) //nolint:gosec // a scratch file the container's VPP reads
	if err != nil {
		return err
	}
	return errors.Join(pcap.WriteFileHeader(file, 65535, pcap.LinkTypeEthernet),
		pcap.WriteRecord(file, time.Now(), packet, len(packet)), file.Close())
}

// vppCleartextFrameLen is the length of every probe frame, the Ethernet minimum
// without its FCS. ip4-input reads the datagram's own length from its header, so
// the padding after a shorter datagram is ignored.
const vppCleartextFrameLen = 60

// cleartextProbePacket fills packet, 60 octets, with one probe frame:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        Ethernet: destination, source, type 0x0800  (0-13)    |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        IPv4 header, 20 octets, proto 1/17/50/51  (14-33)     |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	| ICMP (16B) | ESP (24B) | AH (24B) | UDP 500/4500 (9-24B)     |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        zero padding to 60 octets                              |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
func cleartextProbePacket(packet []byte, frame vppCleartextProbeFrame) error {
	if len(packet) != vppCleartextFrameLen {
		panic("BUG: cleartextProbePacket needs a 60-octet frame")
	}
	destination, err := net.ParseMAC(vppCleartextInterfaceMAC)
	if err != nil {
		return err
	}
	source := net.ParseIP(frame.source).To4()
	if source == nil {
		return errors.New(tbDetail("probe frame ", frame.check, " has no IPv4 source"))
	}
	target := net.ParseIP(frame.target).To4()
	if target == nil {
		return errors.New(tbDetail("probe frame ", frame.check, " has no IPv4 destination"))
	}
	clear(packet)
	copy(packet[0:6], destination)
	copy(packet[6:12], []byte{0x02, 0xfe, 0x00, 0x00, 0x45, 0x02})
	binary.BigEndian.PutUint16(packet[12:14], 0x0800)

	ip := packet[14:34]
	ip[0] = 0x45
	ip[8] = 64
	copy(ip[12:16], source)
	copy(ip[16:20], target)
	payload := packet[34:]
	var length int
	switch frame.packetKind() {
	case vppProbePacketICMP:
		ip[9] = 1
		length = 16
		payload[0] = 8
		binary.BigEndian.PutUint16(payload[4:6], 0x7a65)
		binary.BigEndian.PutUint16(payload[6:8], 1)
		copy(payload[8:16], "ze-probe")
		binary.BigEndian.PutUint16(payload[2:4], ipv4HeaderChecksum(payload[:length]))
	case vppProbePacketESP:
		ip[9] = 50
		length = 24
		binary.BigEndian.PutUint32(payload[0:4], vppCleartextESPSPI)
		binary.BigEndian.PutUint32(payload[4:8], 1)
	case vppProbePacketAH:
		// RFC 4302 Section 2: Next Header=59 (No Next Header), Payload Len=4
		// -> (4 + 2) * 4 = 24 octets (12B fixed AH header + 12B ICV).
		ip[9] = 51
		length = 24
		payload[0] = 59
		payload[1] = 4
		binary.BigEndian.PutUint32(payload[4:8], vppCleartextESPSPI)
		binary.BigEndian.PutUint32(payload[8:12], 1)
	case vppProbePacketUDP500IKE:
		ip[9] = 17
		length = 20 // 8B UDP header + 12B IKE payload
		writeProbeUDP(payload[:length], source, target, 500, 500)
	case vppProbePacketUDP4500Keepalive:
		// RFC 3948 Section 2.3: 1-octet payload 0xff (UDP length 9).
		ip[9] = 17
		length = 9
		payload[8] = 0xff
		writeProbeUDP(payload[:length], source, target, 4500, 4500)
	case vppProbePacketUDP4500IKE:
		// RFC 7296 Section 2.23: 4-octet zero non-ESP marker followed by IKE bytes.
		ip[9] = 17
		length = 20 // 8B UDP header + 4B zero marker + 8B IKE payload
		copy(payload[12:20], "ze-ikev2")
		writeProbeUDP(payload[:length], source, target, 4500, 4500)
	case vppProbePacketUDP4500ESP:
		// RFC 3948 Section 2.1 / RFC 7296 Section 2.23: non-zero 4-octet SPI
		// immediately follows the UDP header.
		ip[9] = 17
		length = 24 // 8B UDP header + 16B ESP (SPI, Seq, 8B ciphertext)
		binary.BigEndian.PutUint32(payload[8:12], vppCleartextESPSPI)
		binary.BigEndian.PutUint32(payload[12:16], 1)
		writeProbeUDP(payload[:length], source, target, 4500, 4500)
	case vppProbePacketUnspecified:
		panic("BUG: cleartextProbePacket received unspecified packet kind")
	default:
		panic("BUG: cleartextProbePacket received unknown packet kind")
	}
	binary.BigEndian.PutUint16(ip[2:4], uint16(20+length)) //nolint:gosec // length is 9..24
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))
	return nil
}

// writeProbeUDP fills the 8-octet UDP header at the start of udp and computes
// its RFC 768 checksum over the IPv4 pseudo-header and udp (supporting odd
// lengths such as the 9-octet RFC 3948 NAT-T keepalive).
func writeProbeUDP(udp, src, dst []byte, srcPort, dstPort uint16) {
	binary.BigEndian.PutUint16(udp[0:2], srcPort)
	binary.BigEndian.PutUint16(udp[2:4], dstPort)
	binary.BigEndian.PutUint16(udp[4:6], uint16(len(udp))) //nolint:gosec // probe UDP payload is 9..80 octets
	binary.BigEndian.PutUint16(udp[6:8], 0)
	binary.BigEndian.PutUint16(udp[6:8], ipv4UDPChecksum(src, dst, udp))
}

func ipv4UDPChecksum(src, dst, udp []byte) uint16 {
	var sum uint32
	for i := 0; i < 4; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(src[i : i+2]))
		sum += uint32(binary.BigEndian.Uint16(dst[i : i+2]))
	}
	sum += 17 // IPPROTO_UDP
	sum += uint32(len(udp))
	for i := 0; i+1 < len(udp); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(udp[i : i+2]))
	}
	if len(udp)%2 == 1 {
		sum += uint32(udp[len(udp)-1]) << 8
	}
	for sum > 0xffff {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	csum := ^uint16(sum)
	if csum == 0 {
		return 0xffff
	}
	return csum
}

// The decrypted probe frame's lengths: the inner echo datagram cleartextProbePacket
// builds (20 + 16), its ESP trailer, and the ESP fields around the ciphertext.
const (
	vppDecryptInnerLen      = 36
	vppDecryptPadLen        = 2
	vppDecryptPlaintextLen  = vppDecryptInnerLen + vppDecryptPadLen + 2 // + Pad Length, Next Header
	vppDecryptIVLen         = 8
	vppDecryptICVLen        = 16
	vppDecryptUDPLen        = 8
	vppDecryptESPLen        = 8 + vppDecryptIVLen + vppDecryptPlaintextLen + vppDecryptICVLen
	vppDecryptedFrameLen    = 14 + 20 + vppDecryptESPLen
	vppDecryptedUDPFrameLen = 14 + 20 + vppDecryptUDPLen + vppDecryptESPLen
	// vppDecryptNextHeader is IPv4 in IPv4: the payload of a tunnel-mode SA.
	vppDecryptNextHeader = 4
)

// decryptedProbePacket fills packet with AES-256-GCM tunnel-mode ESP for the
// target inbound SA, either bare ESP (protocol 50, vppDecryptedFrameLen octets)
// or RFC 3948 UDP-4500 encapsulated ESP (protocol 17, vppDecryptedUDPFrameLen
// octets). Defaults preserve bare ESP seq 1 for SA #1 when spi, seq,
// tunnelRemote, and udpEncap are unset.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        Ethernet: destination, source, type 0x0800  (0-13)    |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        IPv4 header, proto 50 (bare) or 17 (UDP-4500) (14-33) |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        Optional RFC 3948 UDP header: sport, 4500, len, csum  |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        SPI (4B), Sequence Number (4B), IV (8B)                |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        ciphertext of: inner datagram (36), Padding 1 2,       |
//	|        Pad Length 2, Next Header 4  (40B) + ICV (16B)         |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
func decryptedProbePacket(packet []byte, frame vppCleartextProbeFrame) error {
	wantLen := vppDecryptedFrameLen
	if frame.udpEncap {
		wantLen = vppDecryptedUDPFrameLen
	}
	if len(packet) != wantLen {
		panic("BUG: decryptedProbePacket frame length does not match encapsulation")
	}
	var inner [vppCleartextFrameLen]byte
	if err := cleartextProbePacket(inner[:], vppCleartextProbeFrame{check: frame.check, source: frame.source, target: frame.target}); err != nil {
		return err
	}
	// The outer header comes from the same builder, with the tunnel's ends.
	if err := cleartextProbePacket(packet[:vppCleartextFrameLen],
		vppCleartextProbeFrame{check: frame.check, source: frame.effectiveTunnelRemote(), target: vppcleartext.Host, esp: true}); err != nil {
		return err
	}
	clear(packet[34:])

	ip := packet[14:34]
	espOffset := 34
	if frame.udpEncap {
		ip[9] = 17
		binary.BigEndian.PutUint16(ip[2:4], 20+vppDecryptUDPLen+vppDecryptESPLen)
		espOffset = 34 + vppDecryptUDPLen
	} else {
		ip[9] = 50
		binary.BigEndian.PutUint16(ip[2:4], 20+vppDecryptESPLen)
	}
	binary.BigEndian.PutUint16(ip[10:12], 0)
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))

	seq := frame.effectiveSeq()
	esp := packet[espOffset:]
	binary.BigEndian.PutUint32(esp[0:4], frame.effectiveSPI())
	binary.BigEndian.PutUint32(esp[4:8], seq)
	iv := esp[8 : 8+vppDecryptIVLen]
	binary.BigEndian.PutUint64(iv, uint64(seq))

	// RFC 4303 Section 2.4: "The Padding bytes are initialized with a series of
	// (unsigned, 1-byte) integer values."
	var plaintext [vppDecryptPlaintextLen]byte
	copy(plaintext[:vppDecryptInnerLen], inner[14:14+vppDecryptInnerLen])
	for i := range vppDecryptPadLen {
		plaintext[vppDecryptInnerLen+i] = byte(i + 1)
	}
	plaintext[vppDecryptPlaintextLen-2] = vppDecryptPadLen
	plaintext[vppDecryptPlaintextLen-1] = vppDecryptNextHeader

	key := vppcleartext.Key()
	block, err := aes.NewCipher(key[:vppcleartext.KeyLen-vppcleartext.SaltLen])
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	// RFC 4106 Section 4: "The nonce passed to the GCM-AES encryption algorithm has the
	// following layout:" the salt, then the IV.
	var nonce [vppcleartext.SaltLen + vppDecryptIVLen]byte
	copy(nonce[:vppcleartext.SaltLen], key[vppcleartext.KeyLen-vppcleartext.SaltLen:])
	copy(nonce[vppcleartext.SaltLen:], iv)
	// RFC 4106 Section 5: "This is done by including those fields in the AES-GCM
	// Additional Authenticated Data (AAD) field." The SPI and the 32-bit
	// sequence number, the first 8 octets of the ESP header.
	sealed := aead.Seal(esp[8+vppDecryptIVLen:8+vppDecryptIVLen], nonce[:], plaintext[:], esp[0:8])
	if len(sealed) != vppDecryptPlaintextLen+vppDecryptICVLen {
		panic("BUG: AES-GCM sealed a length other than the plaintext and its ICV")
	}
	if frame.udpEncap {
		udp := packet[34:]
		if frame.udpZeroChecksum {
			// RFC 3948 Section 2.1: IPv4 UDP checksum field may be set to zero.
			binary.BigEndian.PutUint16(udp[0:2], frame.effectiveUDPSrcPort())
			binary.BigEndian.PutUint16(udp[2:4], vppIPsecNATTPort)
			binary.BigEndian.PutUint16(udp[4:6], uint16(len(udp))) //nolint:gosec // probe UDP payload is 80 octets
			binary.BigEndian.PutUint16(udp[6:8], 0)
		} else {
			writeProbeUDP(udp, ip[12:16], ip[16:20], frame.effectiveUDPSrcPort(), vppIPsecNATTPort)
		}
	}
	return nil
}

// appendHexUint32Padded appends v as 8-digit zero-padded lowercase hexadecimal
// into tb, matching VPP v26.06 format_ipsec_sa (`0x%08x`).
func appendHexUint32Padded(tb *textbuf.Buffer, v uint32) {
	const digits = "0123456789abcdef"
	var buf [8]byte
	for i := 7; i >= 0; i-- {
		buf[i] = digits[v&0xf]
		v >>= 4
	}
	for _, b := range buf {
		tb.Byte(b)
	}
}

// vppLineMatchesSPI reports whether the remainder of a `[N] ...` line from
// `show ipsec sa` carries ` spi <dec> (0x<hex>)` where both the decimal and
// hexadecimal values equal spi (accepting both VPP's 8-digit zero-padded
// `0x%08x` and unpadded `0x%x`).
func vppLineMatchesSPI(after string, spi uint32) bool {
	var tb textbuf.Buffer
	tb.Str(" spi ").Uint32(spi).Str(" (0x")
	_, rest, ok := strings.Cut(after, tb.String())
	if !ok {
		return false
	}
	hexField, _, hasClose := strings.Cut(rest, ")")
	if !hasClose {
		return false
	}
	if hexField == "" {
		return false
	}
	parsed, err := strconv.ParseUint(hexField, 16, 32)
	if err != nil {
		return false
	}
	return parsed == uint64(spi)
}

// findVPPSAIndexBySPI locates the VPP runtime SA index (the decimal N in
// "[N] ... spi <dec> (0x<hex>)") for spi in `show ipsec sa` output. It fails
// closed when spi is zero, absent, malformed, or matched by more than one SA.
func findVPPSAIndexBySPI(summary string, spi uint32) (string, error) {
	if spi == 0 {
		return "", errors.New("show ipsec sa lookup requires a non-zero SPI")
	}
	var label textbuf.Buffer
	label.Str("spi ").Uint32(spi).Str(" (0x")
	appendHexUint32Padded(&label, spi)
	spiLabel := label.Byte(')').String()
	foundIndex := ""
	for line := range strings.SplitSeq(summary, "\n") {
		trimmed := strings.TrimSpace(line)
		rest, hasOpen := strings.CutPrefix(trimmed, "[")
		if !hasOpen {
			continue
		}
		indexField, after, hasClose := strings.Cut(rest, "]")
		if !hasClose {
			continue
		}
		if _, err := strconv.ParseUint(indexField, 10, 32); err != nil {
			continue
		}
		if !vppLineMatchesSPI(after, spi) {
			continue
		}
		if foundIndex != "" {
			return "", errors.New(tbDetail("show ipsec sa matched multiple SAs for ", spiLabel))
		}
		foundIndex = indexField
	}
	if foundIndex == "" {
		return "", errors.New(tbDetail("show ipsec sa has no SA for ", spiLabel))
	}
	return foundIndex, nil
}

// parseVPPOutboundSACounters parses the per-SA counters VPP v26.06
// format_ipsec_sa prints for an outbound SA (`show ipsec sa <index>`):
// `tx/rx:[packets:%Ld bytes:%Ld]` and `outbound seq %lu`. Missing or
// unparseable lines fail closed with an explicit error.
func parseVPPOutboundSACounters(detail string) (vppSACounters, error) {
	var counters vppSACounters
	var haveTxRx, haveSeq bool
	for line := range strings.SplitSeq(detail, "\n") {
		trimmed := strings.TrimSpace(line)
		packets, bytes, ok, err := parseVPPTxRx(trimmed)
		if err != nil {
			return vppSACounters{}, err
		}
		if ok {
			counters.Packets = packets
			counters.Bytes = bytes
			haveTxRx = true
		}
		_, ok, err = parseVPPSeqLine(trimmed, "outbound seq ")
		if err != nil {
			return vppSACounters{}, err
		}
		if ok {
			haveSeq = true
		}
	}
	if !haveTxRx {
		return vppSACounters{}, errors.New("show ipsec sa detail is missing tx/rx packet counters")
	}
	if !haveSeq {
		return vppSACounters{}, errors.New("show ipsec sa detail is missing outbound seq")
	}
	return counters, nil
}

// parseVPPSACounters parses the per-SA counters VPP v26.06 format_ipsec_sa
// prints for `show ipsec sa <index>`: `tx/rx:[packets:%Ld bytes:%Ld]`,
// `inbound seq %lu`, and `SA replayed packet:[packets:%Ld]`. Missing or
// unparseable lines fail closed with an explicit error.
func parseVPPSACounters(detail string) (vppSACounters, error) {
	var counters vppSACounters
	var haveTxRx, haveSeq, haveReplayed bool
	for line := range strings.SplitSeq(detail, "\n") {
		trimmed := strings.TrimSpace(line)
		packets, bytes, ok, err := parseVPPTxRx(trimmed)
		if err != nil {
			return vppSACounters{}, err
		}
		if ok {
			counters.Packets = packets
			counters.Bytes = bytes
			haveTxRx = true
		}
		seq, ok, err := parseVPPInboundSeq(trimmed)
		if err != nil {
			return vppSACounters{}, err
		}
		if ok {
			counters.InboundSeq = seq
			haveSeq = true
		}
		replayed, ok, err := parseVPPReplayed(trimmed)
		if err != nil {
			return vppSACounters{}, err
		}
		if ok {
			counters.Replayed = replayed
			haveReplayed = true
		}
	}
	if !haveTxRx {
		return vppSACounters{}, errors.New("show ipsec sa detail is missing tx/rx packet counters")
	}
	if !haveSeq {
		return vppSACounters{}, errors.New("show ipsec sa detail is missing inbound seq")
	}
	if !haveReplayed {
		return vppSACounters{}, errors.New("show ipsec sa detail is missing SA replayed packet counter")
	}
	return counters, nil
}

func parseVPPTxRx(trimmed string) (packets, bytes uint64, found bool, err error) {
	_, rest, ok := strings.Cut(trimmed, "tx/rx:[packets:")
	if !ok {
		return 0, 0, false, nil
	}
	body, _, hasClose := strings.Cut(rest, "]")
	if !hasClose {
		return 0, 0, false, errors.New("show ipsec sa detail has unterminated tx/rx counters")
	}
	packetsField, bytesField, hasBytes := strings.Cut(body, " bytes:")
	if !hasBytes {
		return 0, 0, false, errors.New("show ipsec sa detail tx/rx is missing bytes counter")
	}
	packets, err = strconv.ParseUint(strings.TrimSpace(packetsField), 10, 64)
	if err != nil {
		return 0, 0, false, errors.New(tbDetail("show ipsec sa detail has invalid tx/rx packets ", packetsField))
	}
	bytes, err = strconv.ParseUint(strings.TrimSpace(bytesField), 10, 64)
	if err != nil {
		return 0, 0, false, errors.New(tbDetail("show ipsec sa detail has invalid tx/rx bytes ", bytesField))
	}
	return packets, bytes, true, nil
}

func parseVPPInboundSeq(trimmed string) (uint64, bool, error) {
	return parseVPPSeqLine(trimmed, "inbound seq ")
}

func parseVPPSeqLine(trimmed, label string) (uint64, bool, error) {
	before, rest, ok := strings.Cut(trimmed, label)
	if !ok {
		return 0, false, nil
	}
	if before != "" {
		if !strings.HasSuffix(before, " ") {
			return 0, false, nil
		}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return 0, false, errors.New(tbDetail("show ipsec sa detail has empty ", strings.TrimSpace(label), " value"))
	}
	seq, err := strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return 0, false, errors.New(tbDetail("show ipsec sa detail has invalid ", strings.TrimSpace(label), " ", fields[0]))
	}
	return seq, true, nil
}

func parseVPPReplayed(trimmed string) (uint64, bool, error) {
	_, rest, ok := strings.Cut(trimmed, `"SA replayed packet":[packets:`)
	if !ok {
		return 0, false, nil
	}
	packetsField, _, hasClose := strings.Cut(rest, "]")
	if !hasClose {
		return 0, false, errors.New("show ipsec sa detail has unterminated SA replayed packet counter")
	}
	replayed, err := strconv.ParseUint(strings.TrimSpace(packetsField), 10, 64)
	if err != nil {
		return 0, false, errors.New(tbDetail("show ipsec sa detail has invalid SA replayed packet count ", packetsField))
	}
	return replayed, true, nil
}

// judgeVPPSACounterDelta checks that an SA's `show ipsec sa <index>` counters
// moved by the exact amount frame owes. It returns "" on pass or a diagnostic
// naming the unexpected counter transition.
func judgeVPPSACounterDelta(frame vppCleartextProbeFrame, before, after vppSACounters) string {
	if frame.expectReplay {
		if after.Replayed != before.Replayed+1 {
			return saCounterMismatch(vppSACounterReplayedField, before.Replayed, after.Replayed, before.Replayed+1, "on replayed frame")
		}
		if after.InboundSeq != before.InboundSeq {
			return saCounterMismatch(vppSACounterSeqField, before.InboundSeq, after.InboundSeq, before.InboundSeq, "on replayed frame")
		}
		return ""
	}
	if frame.decrypt {
		wantSeq := uint64(frame.effectiveSeq())
		if after.Packets != before.Packets+1 {
			return saCounterMismatch(vppSACounterPacketsField, before.Packets, after.Packets, before.Packets+1, vppSACounterDecryptedReason)
		}
		if after.InboundSeq != wantSeq {
			return saCounterMismatch(vppSACounterSeqField, before.InboundSeq, after.InboundSeq, wantSeq, vppSACounterDecryptedReason)
		}
		if after.Replayed != before.Replayed {
			return saCounterMismatch(vppSACounterReplayedField, before.Replayed, after.Replayed, before.Replayed, vppSACounterDecryptedReason)
		}
		return ""
	}
	if after.Packets != before.Packets {
		return saCounterMismatch(vppSACounterPacketsField, before.Packets, after.Packets, before.Packets, vppSACounterUnchangedReason)
	}
	if after.InboundSeq != before.InboundSeq {
		return saCounterMismatch(vppSACounterSeqField, before.InboundSeq, after.InboundSeq, before.InboundSeq, vppSACounterUnchangedReason)
	}
	if after.Replayed != before.Replayed {
		return saCounterMismatch(vppSACounterReplayedField, before.Replayed, after.Replayed, before.Replayed, vppSACounterUnchangedReason)
	}
	return ""
}

// judgeTwoSACounters checks the before/after `show ipsec sa <index>` counters
// of both SA #1 (UDPEncap: false) and SA #2 (UDPEncap: true) against frame.
// Installed-SA frames must advance only their target SA and leave the sibling
// SA completely unchanged; unknown-SPI control frames must leave both SAs
// unchanged. On mismatch, failedSA names which SA's raw detail to attach.
func judgeTwoSACounters(frame vppCleartextProbeFrame, sa1Before, sa1After, sa2Before, sa2After vppSACounters) (summary, fault string, failedSA vppSATarget) {
	if frame.targetsInstalledSA() {
		switch frame.effectiveSPI() {
		case vppcleartext.SPI:
			if msg := judgeVPPSACounterDelta(frame, sa1Before, sa1After); msg != "" {
				return "", tbDetail(vppSA1Prefix, msg), vppSATargetPrimary
			}
			if sa2After != sa2Before {
				return "", tbDetail("SA #2 changed unexpectedly during SA #1 frame: ",
					formatVPPSACounters(sa2Before), " -> ", formatVPPSACounters(sa2After)), vppSATargetUDPEncap
			}
			return formatVPPSACounters(sa1After), "", vppSATargetUnspecified
		case vppcleartext.UDPEncapSPI:
			if msg := judgeVPPSACounterDelta(frame, sa2Before, sa2After); msg != "" {
				return "", tbDetail(vppSA2Prefix, msg), vppSATargetUDPEncap
			}
			if sa1After != sa1Before {
				return "", tbDetail("SA #1 changed unexpectedly during SA #2 frame: ",
					formatVPPSACounters(sa1Before), " -> ", formatVPPSACounters(sa1After)), vppSATargetPrimary
			}
			return formatVPPSACounters(sa2After), "", vppSATargetUnspecified
		default:
			var tb textbuf.Buffer
			return "", tb.Str("installed-SA probe frame targets unknown SPI ").Uint32(frame.effectiveSPI()).String(), vppSATargetBoth
		}
	}
	if msg := judgeVPPSACounterDelta(frame, sa1Before, sa1After); msg != "" {
		return "", tbDetail(vppSA1Prefix, msg), vppSATargetPrimary
	}
	if sa1After != sa1Before {
		return "", tbDetail("SA #1 changed unexpectedly on non-matching frame: ",
			formatVPPSACounters(sa1Before), " -> ", formatVPPSACounters(sa1After)), vppSATargetPrimary
	}
	if msg := judgeVPPSACounterDelta(frame, sa2Before, sa2After); msg != "" {
		return "", tbDetail(vppSA2Prefix, msg), vppSATargetUDPEncap
	}
	if sa2After != sa2Before {
		return "", tbDetail("SA #2 changed unexpectedly on non-matching frame: ",
			formatVPPSACounters(sa2Before), " -> ", formatVPPSACounters(sa2After)), vppSATargetUDPEncap
	}
	return tbDetail("SA1 ", formatVPPSACounters(sa1After), "; SA2 ", formatVPPSACounters(sa2After)), "", vppSATargetUnspecified
}

func saCounterMismatch(field string, before, after, want uint64, context string) string {
	var tb textbuf.Buffer
	tb.Str(field).Str(" moved from ").Uint(before).Str(" to ").Uint(after).Str(", want ").Uint(want)
	if context != "" {
		tb.Byte(' ').Str(context)
	}
	return tb.String()
}
