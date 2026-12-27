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

// vppCleartextProbeFrame is one frame of the proof and what it is owed.
type vppCleartextProbeFrame struct {
	check string
	// stream is the packet-generator stream that sends the frame. VPP v26.06's
	// `show packet-generator` prints a stream name cut to its first
	// vppPGStreamNameMax characters, so a longer name is never found there.
	stream string
	source string
	target string
	esp    bool
	// kind overrides the legacy esp/ICMP dispatch for AC-10 frames (AH, UDP 500,
	// RFC 3948 UDP 4500 keepalive/IKE/ESP-in-UDP).
	kind vppProbePacketKind
	// decrypt says the frame is ESP the probe's SA decrypts, built by
	// decryptedProbePacket: source and target are its inner datagram's.
	decrypt bool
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

// received answers how many times the frame passes ipsec4-input-feature: once,
// and twice for a frame the SA decrypts, whose inner datagram re-enters it.
func (f vppCleartextProbeFrame) received() int64 {
	if f.decrypt {
		return 2
	}
	return 1
}

var vppCleartextProbeFrames = []vppCleartextProbeFrame{
	{check: "probe-cleartext-protect", stream: "ct-protect", source: "100.64.46.10", target: vppcleartext.Host,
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
	{check: "probe-esp-decrypted", stream: "esp-decrypt", source: "100.64.46.10", target: vppcleartext.Host, decrypt: true,
		entry: "the inbound PROTECT entry 100.64.46.0/24 and its SA",
		owed:  "the traffic the SA decrypts is owed delivery",
		fate:  vppTraceFateForwarded, counts: []vppCleartextCount{{vppIPsecInputMatch, 1}, {vppIPsecInputDecrypted, 1}}},
}

// vppAC10ProbeFrames holds the AC-10 inbound L4 / RFC 3948 UDP 4500 / AH /
// SA-less ESP / transit priority-order proof frames run after
// vppCleartextProbeFrames on the same bound pg1 SPD.
var vppAC10ProbeFrames = []vppCleartextProbeFrame{
	{check: "probe-esp-unmatched", stream: "esp-unmatched", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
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
	{check: "probe-esp-udp4500-unmatched", stream: "esp-4500-unm", source: vppAC10UnmatchedSource, target: vppcleartext.Host,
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

// vppTraceFate is what VPP's trace shows became of one probe frame.
type vppTraceFate uint8

const (
	vppTraceFateUnspecified vppTraceFate = iota
	vppTraceFateForwarded
	vppTraceFateDropped
)

// runCleartextProbe creates the probe interface, has the IKE dataplane backend
// resolve its name through iface.ResolveVPPIndex and install the probe's
// inbound SPD on it, then sends each AC-8/AC-9/AC-10 frame and reads VPP's
// verdict on it. A query failure is an operating error.
func (v *VPP) runCleartextProbe(container, work string) ([]VPPCheck, error) {
	wantIndex, err := v.createCleartextInterface(container)
	if err != nil {
		return nil, err
	}
	var tb textbuf.Buffer
	probe := tb.Str("/src/").Str(filepath.ToSlash(vppIPsecProbeRel(v.Goarch))).String()
	output, ok := v.containerTextWith(container, []interoplab.EnvironmentVariable{
		{Name: "ZE_VPP_IPSEC_API_SOCKET", Value: "/run/vpp/api.sock"},
		{Name: "ZE_VPP_IPSEC_INTERFACE", Value: vppCleartextInterface},
	}, probe, "-test.run", vppCleartextProbeTest, "-test.v")
	if !ok {
		return []VPPCheck{failVPPCheck("probe-install",
			"the IKE dataplane backend could not install the cleartext probe's inbound SPD", output, nil)}, nil
	}
	spdID, err := parseCleartextProbe(output)
	if err != nil {
		return []VPPCheck{failVPPCheck("probe-install", err.Error(), output, nil)}, nil
	}
	gotIndex, err := parseCleartextSwIfIndex(output)
	if err != nil {
		return []VPPCheck{failVPPCheck("probe-install", err.Error(), output, nil)}, nil
	}
	if gotIndex != wantIndex {
		return []VPPCheck{failVPPCheck("probe-install",
			tbDetail("cleartext probe resolved ", vppCleartextInterface, " to sw_if_index ",
				strconv.Itoa(gotIndex), ", want ", strconv.Itoa(wantIndex)), output, nil)}, nil
	}
	all, err := v.query(container, "show ipsec all")
	if err != nil {
		return nil, err
	}
	if reason := cleartextSPDMissing(all, spdID); reason != "" {
		return []VPPCheck{failVPPCheck("probe-install", reason, all, nil)}, nil
	}
	checks := []VPPCheck{passVPPCheck("probe-install",
		tbDetail("real VPP holds SPD ", spdID, " bound to named WAN ", vppCleartextInterface,
			" (sw_if_index ", strconv.Itoa(gotIndex), ") with inbound PROTECT, DISCARD, BYPASS, and transit entries"))}

	allFrames := make([]vppCleartextProbeFrame, 0, len(vppCleartextProbeFrames)+len(vppAC10ProbeFrames))
	allFrames = append(allFrames, vppCleartextProbeFrames...)
	allFrames = append(allFrames, vppAC10ProbeFrames...)
	for _, frame := range allFrames {
		check, err := v.traceCleartextFrame(container, work, frame)
		if err != nil {
			return nil, err
		}
		checks = append(checks, check)
		if check.Verdict != VPPProofPass {
			return checks, nil
		}
	}
	// The per-entry packet counters, as evidence beside the node's own counts.
	spd, err := v.query(container, "show ipsec spd")
	if err != nil {
		return nil, err
	}
	checks[0].Evidence = tailLines(spd)
	return checks, nil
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
	var storage [vppDecryptedFrameLen]byte
	packet := storage[:vppCleartextFrameLen]
	if frame.decrypt {
		packet = storage[:]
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
	binary.BigEndian.PutUint16(udp[4:6], uint16(len(udp))) //nolint:gosec // probe UDP payload is 9..24 octets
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
	vppDecryptInnerLen     = 36
	vppDecryptPadLen       = 2
	vppDecryptPlaintextLen = vppDecryptInnerLen + vppDecryptPadLen + 2 // + Pad Length, Next Header
	vppDecryptIVLen        = 8
	vppDecryptICVLen       = 16
	vppDecryptESPLen       = 8 + vppDecryptIVLen + vppDecryptPlaintextLen + vppDecryptICVLen
	vppDecryptedFrameLen   = 14 + 20 + vppDecryptESPLen
	// vppDecryptNextHeader is IPv4 in IPv4: the payload of a tunnel-mode SA.
	vppDecryptNextHeader = 4
)

// decryptedProbePacket fills packet, vppDecryptedFrameLen octets, with ESP the
// probe's inbound tunnel-mode SA decrypts: AES-256-GCM with a 16-octet ICV, from
// the tunnel's remote end vppcleartext.TunnelRemote to pg1, sequence number 1. Its
// payload is the echo datagram cleartextProbePacket builds for frame's inner
// source and target.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        Ethernet: destination, source, type 0x0800  (0-13)    |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        IPv4 header, protocol 50  (14-33)                      |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        SPI  (34-37)                                           |
//	|        Sequence Number  (38-41)                               |
//	|        IV, 8 octets  (42-49)                                  |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        ciphertext of: inner datagram (36), Padding 1 2,       |
//	|        Pad Length 2, Next Header 4  (50-89)                   |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|        ICV, 16 octets  (90-105)                               |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
func decryptedProbePacket(packet []byte, frame vppCleartextProbeFrame) error {
	if len(packet) != vppDecryptedFrameLen {
		panic("BUG: decryptedProbePacket needs a vppDecryptedFrameLen-octet frame")
	}
	var inner [vppCleartextFrameLen]byte
	if err := cleartextProbePacket(inner[:], vppCleartextProbeFrame{check: frame.check, source: frame.source, target: frame.target}); err != nil {
		return err
	}
	// The outer header comes from the same builder, with the tunnel's ends.
	if err := cleartextProbePacket(packet[:vppCleartextFrameLen],
		vppCleartextProbeFrame{check: frame.check, source: vppcleartext.TunnelRemote, target: vppcleartext.Host, esp: true}); err != nil {
		return err
	}
	ip := packet[14:34]
	binary.BigEndian.PutUint16(ip[2:4], 20+vppDecryptESPLen)
	binary.BigEndian.PutUint16(ip[10:12], 0)
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))

	esp := packet[34:]
	binary.BigEndian.PutUint32(esp[0:4], vppcleartext.SPI)
	binary.BigEndian.PutUint32(esp[4:8], 1)
	iv := esp[8 : 8+vppDecryptIVLen]
	clear(iv)
	iv[vppDecryptIVLen-1] = 1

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
	return nil
}
