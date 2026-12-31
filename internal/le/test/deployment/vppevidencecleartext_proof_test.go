package testdeployment

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/test/vppcleartext"
)

// The cleartext proof's verdicts. These tests feed judgeCleartextFrame the text
// VPP v26.06 prints (show_errors' row layout, the trace node lines traceNodes
// reads) for upstream VPP and for VPP with Ze's patch
// (third_party/vpp-patches-v26.06), so a judge that accepts the upstream
// verdict, or a fate under the wrong rule, goes red here rather than in a real
// run.

// cleartextCounts renders ipsec4-input-feature rows of `show errors`, one per
// reason, in show_errors' "%10lu%=35v%=35s%=10s" layout.
func cleartextCounts(rows ...vppCleartextCount) string {
	var b strings.Builder
	for _, row := range rows {
		b.WriteString("         ")
		b.WriteString(strconv.FormatInt(row.count, 10))
		b.WriteString("            ipsec4-input-feature           ")
		b.WriteString(row.reason)
		b.WriteString("          error\n")
	}
	return b.String()
}

// decryptedProbeFrame answers the proof's frame the inbound SA decrypts.
func decryptedProbeFrame(t *testing.T) vppCleartextProbeFrame {
	t.Helper()
	for i := range vppCleartextProbeFrames {
		if vppCleartextProbeFrames[i].decrypt {
			return vppCleartextProbeFrames[i]
		}
	}
	t.Fatal("the proof sends no frame its SA decrypts")
	return vppCleartextProbeFrame{}
}

// The cleartext proof holds VPP to RFC 4301 Section 5.2: the verdict upstream
// VPP gave on 2026-11-20 (cleartext matching a PROTECT entry forwarded, counted
// 'not matched') fails, and only the owed fate under the owed rule passes.
func TestJudgeCleartextFrameHoldsVPPToTheOwedVerdict(t *testing.T) {
	protect := vppCleartextProbeFrames[0]
	forwarded := cleartextTrace("pg-input", "ethernet-input", "ip4-input", "ip4-lookup", "ip4-local")
	dropped := cleartextTrace("pg-input", "ethernet-input", "ip4-input", "ipsec4-input-feature", "error-drop")
	upstream := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 1}, vppCleartextCount{vppIPsecInputNoMatch, 1})
	patched := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 1}, vppCleartextCount{vppIPsecInputCleartextProtect, 1})

	if got := judgeCleartextFrame(protect, false, "", dropped, patched); got.Verdict != VPPProofFail {
		t.Fatalf("a frame the generator never sent was judged %v", got.Verdict)
	}
	if got := judgeCleartextFrame(protect, true, "", dropped, ""); got.Verdict != VPPProofFail {
		t.Fatalf("a frame ipsec4-input-feature never counted was judged %v", got.Verdict)
	}
	if got := judgeCleartextFrame(protect, true, "", cleartextTrace("pg-input"), patched); got.Verdict != VPPProofFail {
		t.Fatalf("a frame with no readable fate was judged %v", got.Verdict)
	}

	got := judgeCleartextFrame(protect, true, "", forwarded, upstream)
	if got.Verdict != VPPProofFail {
		t.Fatalf("upstream VPP's verdict (forwarded, 'not matched') was judged %v: %s", got.Verdict, got.Detail)
	}
	if !strings.Contains(got.Detail, "real VPP forwarded cleartext ICMP echo") {
		t.Fatalf("the failure %q does not say VPP forwarded the frame", got.Detail)
	}
	if got := judgeCleartextFrame(protect, true, "", dropped, upstream); got.Verdict != VPPProofFail {
		t.Fatalf("a drop no rule of the SPD counted was judged %v: %s", got.Verdict, got.Detail)
	}

	got = judgeCleartextFrame(protect, true, "", dropped, patched)
	if got.Verdict != VPPProofPass {
		t.Fatalf("the owed verdict was judged %v: %s", got.Verdict, got.Detail)
	}
	for _, want := range []string{"real VPP dropped cleartext ICMP echo", "'IPSec cleartext matched protect' 1", protect.owed} {
		if !strings.Contains(got.Detail, want) {
			t.Fatalf("detail %q lacks %q", got.Detail, want)
		}
	}

	bypass := vppCleartextProbeFrames[2]
	passed := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 1}, vppCleartextCount{vppIPsecInputBypass, 1})
	if got := judgeCleartextFrame(bypass, true, "", forwarded, passed); got.Verdict != VPPProofPass {
		t.Fatalf("a bypassed frame was judged %v: %s", got.Verdict, got.Detail)
	}
	if got := judgeCleartextFrame(bypass, true, "", dropped, passed); got.Verdict != VPPProofFail {
		t.Fatalf("a dropped BYPASS frame was judged %v", got.Verdict)
	}
}

// The decrypted frame passes ipsec4-input-feature twice, as ESP and as the
// datagram the SA decrypted, and is owed delivery on the decrypt node's mark.
func TestJudgeDecryptedFrameNeedsTheMark(t *testing.T) {
	frame := decryptedProbeFrame(t)
	delivered := cleartextTrace("pg-input", "ethernet-input", "ip4-input", "ipsec4-input-feature", "esp4-decrypt",
		"ip4-input-no-checksum", "ipsec4-input-feature", "ip4-lookup", "ip4-local")
	marked := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 2}, vppCleartextCount{vppIPsecInputMatch, 1},
		vppCleartextCount{vppIPsecInputDecrypted, 1})
	unmarked := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 2}, vppCleartextCount{vppIPsecInputMatch, 1},
		vppCleartextCount{vppIPsecInputNoMatch, 1})
	once := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 1}, vppCleartextCount{vppIPsecInputMatch, 1},
		vppCleartextCount{vppIPsecInputDecrypted, 1})

	if got := judgeCleartextFrame(frame, true, "", delivered, marked); got.Verdict != VPPProofPass {
		t.Fatalf("a decrypted, marked and delivered frame was judged %v: %s", got.Verdict, got.Detail)
	}
	if got := judgeCleartextFrame(frame, true, "", delivered, unmarked); got.Verdict != VPPProofFail {
		t.Fatalf("a delivery without the mark was judged %v", got.Verdict)
	}
	if got := judgeCleartextFrame(frame, true, "", delivered, once); got.Verdict != VPPProofFail {
		t.Fatalf("a frame counted once, so never decrypted, was judged %v", got.Verdict)
	}
}

// The decrypted frame must be ESP the probe's SA accepts: the SPI and tunnel
// source TestVPPRealCleartextProbe installs, and an AES-256-GCM payload under
// its key (RFC 4106: salt then IV as nonce, SPI and sequence number as AAD)
// whose plaintext is RFC 4303's trailer around a valid IPv4 echo.
func TestDecryptedProbePacketIsESPTheProbeSADecrypts(t *testing.T) {
	frame := decryptedProbeFrame(t)
	var packet [vppDecryptedFrameLen]byte
	if err := decryptedProbePacket(packet[:], frame); err != nil {
		t.Fatalf("build: %v", err)
	}
	ip := packet[14:34]
	if got := ipv4HeaderChecksum(ip); got != 0 {
		t.Fatalf("outer IPv4 header does not verify, residual %#x", got)
	}
	if ip[9] != 50 {
		t.Fatalf("outer protocol %d, want ESP 50", ip[9])
	}
	if got := int(binary.BigEndian.Uint16(ip[2:4])); got != vppDecryptedFrameLen-14 {
		t.Fatalf("outer length %d, want %d", got, vppDecryptedFrameLen-14)
	}
	if got := net.IP(ip[12:16]).String(); got != vppcleartext.TunnelRemote {
		t.Fatalf("outer source %s, want the tunnel's remote end %s", got, vppcleartext.TunnelRemote)
	}
	esp := packet[34:]
	if got := binary.BigEndian.Uint32(esp[0:4]); got != 0x45450001 {
		t.Fatalf("SPI %#x, want the probe SA's 0x45450001", got)
	}
	if got := binary.BigEndian.Uint32(esp[4:8]); got != 1 {
		t.Fatalf("sequence number %d, want 1", got)
	}

	// The probe SA's key, written out here rather than read from the builder.
	key := make([]byte, 36)
	for i := range key {
		key[i] = byte(0x40 + i)
	}
	block, err := aes.NewCipher(key[:32])
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := append(append([]byte{}, key[32:]...), esp[8:16]...)
	plaintext, err := aead.Open(nil, nonce, esp[16:], esp[0:8])
	if err != nil {
		t.Fatalf("the SA's key does not open the payload: %v", err)
	}
	n := len(plaintext)
	if plaintext[n-1] != 4 {
		t.Fatalf("Next Header %d, want 4 (IPv4)", plaintext[n-1])
	}
	pad := int(plaintext[n-2])
	for i := range pad {
		if plaintext[n-2-pad+i] != byte(i+1) {
			t.Fatalf("padding byte %d is %d, want %d", i, plaintext[n-2-pad+i], i+1)
		}
	}
	if n%4 != 0 {
		t.Fatalf("plaintext of %d octets does not end the ESP trailer on a 4-octet boundary", n)
	}
	inner := plaintext[:n-2-pad]
	if got := ipv4HeaderChecksum(inner[:20]); got != 0 {
		t.Fatalf("inner IPv4 header does not verify, residual %#x", got)
	}
	if inner[9] != 1 || inner[20] != 8 {
		t.Fatalf("inner protocol %d type %d, want an ICMP echo request", inner[9], inner[20])
	}
	if got := net.IP(inner[12:16]).String(); got != frame.source {
		t.Fatalf("inner source %s, want %s in the PROTECT entry's remote range", got, frame.source)
	}
	if got := int(binary.BigEndian.Uint16(inner[2:4])); got != len(inner) {
		t.Fatalf("inner length %d, want %d", got, len(inner))
	}
}

// VALIDATES: parseVPPSACounters extracts tx/rx packets, tx/rx bytes, inbound
// seq, and SA replayed packet counts from VPP v26.06 `show ipsec sa <index>`
// output and rejects missing or malformed lines.
// PREVENTS: silently defaulting missing or unparseable counter lines to zero.
func TestParseVPPSACountersReadsPacketsSeqAndReplay(t *testing.T) {
	zeroDetail := `[0] sa 3 (0x3) spi 1162149889 (0x45450001) protocol:esp flags:[anti-replay tunnel inbound ]
   locks 2
   salt 0x60616263
   inbound thread-index:0
   outbound thread-index:0
   inbound seq 0
   outbound seq 0
   crypto alg aes-gcm-256 key 40414243
   integrity alg none key [redacted]
   UDP:[src:0 dst:0]
   tx/rx:[packets:0 bytes:0]
   SA errors:
   "SA replayed packet":[packets:0]
   "Integrity check failed":[packets:0]
`
	got, err := parseVPPSACounters(zeroDetail)
	if err != nil {
		t.Fatalf("parse zero counters: %v", err)
	}
	wantZero := vppSACounters{Packets: 0, Bytes: 0, InboundSeq: 0, Replayed: 0}
	if got != wantZero {
		t.Fatalf("zero counters = %+v, want %+v", got, wantZero)
	}

	activeDetail := `[2] sa 3 (0x3) spi 1162149889 (0x45450001) protocol:esp flags:[anti-replay tunnel inbound ]
   locks 2
   inbound seq 3
   outbound seq 0
   tx/rx:[packets:3 bytes:240]
   SA errors:
   "SA replayed packet":[packets:1]
   "Integrity check failed":[packets:0]
`
	got, err = parseVPPSACounters(activeDetail)
	if err != nil {
		t.Fatalf("parse active counters: %v", err)
	}
	wantActive := vppSACounters{Packets: 3, Bytes: 240, InboundSeq: 3, Replayed: 1}
	if got != wantActive {
		t.Fatalf("active counters = %+v, want %+v", got, wantActive)
	}

	invalidCases := []struct {
		name   string
		detail string
	}{
		{"empty output", ""},
		{"missing tx/rx", strings.Replace(activeDetail, "tx/rx:[packets:3 bytes:240]", "", 1)},
		{"missing inbound seq", strings.Replace(activeDetail, "inbound seq 3", "", 1)},
		{"missing replayed counter", strings.Replace(activeDetail, `"SA replayed packet":[packets:1]`, "", 1)},
		{"malformed tx/rx packets", strings.Replace(activeDetail, "packets:3", "packets:three", 1)},
		{"malformed tx/rx bytes", strings.Replace(activeDetail, "bytes:240", "bytes:-5", 1)},
		{"unterminated tx/rx", strings.Replace(activeDetail, "bytes:240]", "bytes:240", 1)},
		{"missing tx/rx bytes field", strings.Replace(activeDetail, " bytes:240", "", 1)},
		{"malformed inbound seq", strings.Replace(activeDetail, "inbound seq 3", "inbound seq bad", 1)},
		{"malformed replayed count", strings.Replace(activeDetail, `"SA replayed packet":[packets:1]`, `"SA replayed packet":[packets:NaN]`, 1)},
		{"unterminated replayed count", strings.Replace(activeDetail, `"SA replayed packet":[packets:1]`, `"SA replayed packet":[packets:1`, 1)},
	}
	for _, tc := range invalidCases {
		if counters, err := parseVPPSACounters(tc.detail); err == nil {
			t.Errorf("%s: parsed %+v, want explicit error", tc.name, counters)
		}
	}
}

// VALIDATES: findVPPSAIndexBySPI resolves the VPP runtime SA index `[N]` by
// exact SPI for both SA #1 (vppcleartext.SPI) and SA #2 (vppcleartext.UDPEncapSPI).
// PREVENTS: selecting the wrong SA index or accepting missing, zero, duplicate,
// or malformed entries from `show ipsec sa`.
func TestFindVPPSAIndexBySPI(t *testing.T) {
	summary := `[0] sa 1 (0x1) spi 1 (0x1) protocol:esp flags:[outbound ]
[1] sa 4 (0x4) spi 139286958 (0x084d59ae) protocol:esp flags:[tunnel ]
[2] sa 2 (0x2) spi 1162149889 (0x45450001) protocol:esp flags:[anti-replay inbound ]
[3] sa 3 (0x3) spi 1162149890 (0x45450002) protocol:esp flags:[anti-replay inbound udp-encap ]
`
	idx1, err := findVPPSAIndexBySPI(summary, vppcleartext.SPI)
	if err != nil {
		t.Fatalf("find SA #1: %v", err)
	}
	if idx1 != "2" {
		t.Fatalf("SA #1 index = %q, want \"2\"", idx1)
	}

	idx2, err := findVPPSAIndexBySPI(summary, vppcleartext.UDPEncapSPI)
	if err != nil {
		t.Fatalf("find SA #2: %v", err)
	}
	if idx2 != "3" {
		t.Fatalf("SA #2 index = %q, want \"3\"", idx2)
	}

	// Leading-zero 8-digit hex SPI printed by VPP v26.06 format_ipsec_sa (`0x%08x`).
	idxPad, err := findVPPSAIndexBySPI(summary, 0x084d59ae)
	if err != nil {
		t.Fatalf("find zero-padded SPI 0x084d59ae: %v", err)
	}
	if idxPad != "1" {
		t.Fatalf("zero-padded SPI index = %q, want \"1\"", idxPad)
	}

	mismatchedHex := "[5] sa 5 (0x5) spi 139286958 (0x084d59af) protocol:esp flags:[tunnel ]\n"
	if got, err := findVPPSAIndexBySPI(mismatchedHex, 0x084d59ae); err == nil {
		t.Fatalf("mismatched decimal/hex SPI resolved to %q, want error", got)
	}

	if got, err := findVPPSAIndexBySPI(summary, 0xdeadbeef); err == nil {
		t.Fatalf("missing SPI resolved to %q, want error", got)
	}
	if got, err := findVPPSAIndexBySPI(summary, 0); err == nil {
		t.Fatalf("zero SPI resolved to %q, want error", got)
	}
	dupSummary := summary + "[4] sa 4 (0x4) spi 1162149889 (0x45450001) protocol:esp flags:[anti-replay inbound ]\n"
	if got, err := findVPPSAIndexBySPI(dupSummary, vppcleartext.SPI); err == nil {
		t.Fatalf("duplicate SPI resolved to %q, want error", got)
	}
	badIndex := "[bad] sa 2 (0x2) spi 1162149889 (0x45450001) protocol:esp flags:[inbound ]\n"
	if got, err := findVPPSAIndexBySPI(badIndex, vppcleartext.SPI); err == nil {
		t.Fatalf("non-numeric index resolved to %q, want error", got)
	}
}

// VALIDATES: parseVPPOutboundSACounters extracts tx/rx packet and byte counters
// from an outbound VPP `show ipsec sa <index>` detail block (which prints
// `outbound seq` and no `inbound seq`), and fails closed on missing or
// malformed counters.
// PREVENTS: rejecting valid outbound VPP SAs for lacking `inbound seq` or
// accepting unparseable counter lines.
func TestParseVPPOutboundSACounters(t *testing.T) {
	outboundDetail := `[1] sa 2 (0x2) spi 139286958 (0x084d59ae) protocol:esp flags:[tunnel ]
   outbound thread-index:0
   outbound seq 5
   crypto alg aes-gcm-256 key [redacted]
   tx/rx:[packets:5 bytes:420]
`
	got, err := parseVPPOutboundSACounters(outboundDetail)
	if err != nil {
		t.Fatalf("parse outbound detail: %v", err)
	}
	if got.Packets != 5 || got.Bytes != 420 {
		t.Fatalf("outbound counters = %+v, want packets=5 bytes=420", got)
	}
	for _, tc := range []struct {
		name   string
		detail string
	}{
		{"missing tx/rx", "outbound seq 5\n"},
		{"missing outbound seq", "tx/rx:[packets:5 bytes:420]\n"},
		{"invalid outbound seq", "outbound seq nope\ntx/rx:[packets:5 bytes:420]\n"},
	} {
		if counters, err := parseVPPOutboundSACounters(tc.detail); err == nil {
			t.Errorf("%s: parsed %+v, want error", tc.name, counters)
		}
	}
}

// VALIDATES: every frame in vppDualFormProbeFrames builds a valid outer IPv4
// header, optional RFC 3948 UDP-4500 header (non-zero checksum or zero
// checksum), SPI, sequence number, AES-256-GCM ciphertext/ICV, RFC 4303
// padding, and inner IPv4 ICMP echo request.
// PREVENTS: malformed outer lengths, stale UDP checksums, or broken ciphertexts
// from causing ip4-input or crypto drops before the dual-form path runs.
func TestDualFormProbePacketsAreValidAndDecryptable(t *testing.T) {
	if len(vppDualFormProbeFrames) != 5 {
		t.Fatalf("vppDualFormProbeFrames has %d frames, want 5", len(vppDualFormProbeFrames))
	}
	key := vppcleartext.Key()
	block, err := aes.NewCipher(key[:vppcleartext.KeyLen-vppcleartext.SaltLen])
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}

	for _, frame := range vppDualFormProbeFrames {
		packet := make([]byte, frame.frameLen())
		if err := decryptedProbePacket(packet, frame); err != nil {
			t.Fatalf("%s: build: %v", frame.check, err)
		}
		if got := binary.BigEndian.Uint16(packet[12:14]); got != 0x0800 {
			t.Fatalf("%s: ethertype %#x, want 0x0800", frame.check, got)
		}
		ip := packet[14:34]
		if got := ipv4HeaderChecksum(ip); got != 0 {
			t.Fatalf("%s: outer IPv4 checksum residual %#x, want 0", frame.check, got)
		}
		if got := int(binary.BigEndian.Uint16(ip[2:4])); got != len(packet)-14 {
			t.Fatalf("%s: outer IPv4 length %d, want %d", frame.check, got, len(packet)-14)
		}
		if got := net.IP(ip[12:16]).String(); got != frame.effectiveTunnelRemote() {
			t.Fatalf("%s: outer source %s, want %s", frame.check, got, frame.effectiveTunnelRemote())
		}
		if got := net.IP(ip[16:20]).String(); got != vppcleartext.Host {
			t.Fatalf("%s: outer destination %s, want %s", frame.check, got, vppcleartext.Host)
		}

		var esp []byte
		if frame.udpEncap {
			if len(packet) != vppDecryptedUDPFrameLen {
				t.Fatalf("%s: UDP-4500 frame length %d, want %d", frame.check, len(packet), vppDecryptedUDPFrameLen)
			}
			if ip[9] != 17 {
				t.Fatalf("%s: outer protocol %d, want UDP 17", frame.check, ip[9])
			}
			udp := packet[34:]
			if got := binary.BigEndian.Uint16(udp[0:2]); got != frame.effectiveUDPSrcPort() {
				t.Fatalf("%s: UDP src port %d, want %d", frame.check, got, frame.effectiveUDPSrcPort())
			}
			if got := binary.BigEndian.Uint16(udp[2:4]); got != vppIPsecNATTPort {
				t.Fatalf("%s: UDP dst port %d, want %d", frame.check, got, vppIPsecNATTPort)
			}
			if got := int(binary.BigEndian.Uint16(udp[4:6])); got != vppDecryptUDPLen+vppDecryptESPLen {
				t.Fatalf("%s: UDP length %d, want %d", frame.check, got, vppDecryptUDPLen+vppDecryptESPLen)
			}
			gotCsum := binary.BigEndian.Uint16(udp[6:8])
			if frame.udpZeroChecksum {
				if gotCsum != 0 {
					t.Fatalf("%s: UDP checksum %#x, want 0x0000 for RFC 3948 zero-checksum case", frame.check, gotCsum)
				}
			} else {
				if gotCsum == 0 {
					t.Fatalf("%s: UDP checksum is 0x0000, want computed RFC 768 checksum", frame.check)
				}
				udpCopy := append([]byte(nil), udp...)
				udpCopy[6] = 0
				udpCopy[7] = 0
				wantCsum := ipv4UDPChecksum(ip[12:16], ip[16:20], udpCopy)
				if gotCsum != wantCsum {
					t.Fatalf("%s: UDP checksum %#x, want %#x over sealed ESP", frame.check, gotCsum, wantCsum)
				}
			}
			esp = packet[42:]
		} else {
			if len(packet) != vppDecryptedFrameLen {
				t.Fatalf("%s: bare ESP frame length %d, want %d", frame.check, len(packet), vppDecryptedFrameLen)
			}
			if ip[9] != 50 {
				t.Fatalf("%s: outer protocol %d, want ESP 50", frame.check, ip[9])
			}
			esp = packet[34:]
		}

		if got := binary.BigEndian.Uint32(esp[0:4]); got != frame.effectiveSPI() {
			t.Fatalf("%s: SPI %#x, want %#x", frame.check, got, frame.effectiveSPI())
		}
		if got := binary.BigEndian.Uint32(esp[4:8]); got != frame.effectiveSeq() {
			t.Fatalf("%s: seq %d, want %d", frame.check, got, frame.effectiveSeq())
		}
		var nonce [vppcleartext.SaltLen + vppDecryptIVLen]byte
		copy(nonce[:vppcleartext.SaltLen], key[vppcleartext.KeyLen-vppcleartext.SaltLen:])
		copy(nonce[vppcleartext.SaltLen:], esp[8:16])
		plaintext, err := aead.Open(nil, nonce[:], esp[16:], esp[0:8])
		if err != nil {
			t.Fatalf("%s: AES-256-GCM open failed: %v", frame.check, err)
		}
		n := len(plaintext)
		if plaintext[n-1] != vppDecryptNextHeader {
			t.Fatalf("%s: Next Header %d, want %d", frame.check, plaintext[n-1], vppDecryptNextHeader)
		}
		pad := int(plaintext[n-2])
		for i := range pad {
			if plaintext[n-2-pad+i] != byte(i+1) {
				t.Fatalf("%s: padding byte %d = %d, want %d", frame.check, i, plaintext[n-2-pad+i], i+1)
			}
		}
		inner := plaintext[:n-2-pad]
		if got := ipv4HeaderChecksum(inner[:20]); got != 0 {
			t.Fatalf("%s: inner IPv4 checksum residual %#x, want 0", frame.check, got)
		}
		if inner[9] != 1 || inner[20] != 8 {
			t.Fatalf("%s: inner proto %d ICMP type %d, want ICMP echo request", frame.check, inner[9], inner[20])
		}
		if got := net.IP(inner[12:16]).String(); got != frame.source {
			t.Fatalf("%s: inner source %s, want %s", frame.check, got, frame.source)
		}
		if got := net.IP(inner[16:20]).String(); got != frame.target {
			t.Fatalf("%s: inner destination %s, want %s", frame.check, got, frame.target)
		}
	}
}

// VALIDATES: judgeCleartextFrame and judgeVPPSACounterDelta pass valid
// decrypted, replay, and unknown-SPI transitions and reject unchanged SA
// counters, wrong sequence numbers, missing replay increments, forwarded
// replays, or SA counter mutations on unknown-SPI frames.
// PREVENTS: vacuous passes when global `show errors` looks right but per-SA
// counters or cross-form anti-replay fail.
func TestJudgeDualFormFrameChecksCountersAndReplay(t *testing.T) {
	udpDec := vppDualFormProbeFrames[0]
	delivered := cleartextTrace("pg-input", "ethernet-input", "ip4-input", "ipsec4-input-feature", "esp4-decrypt",
		"ip4-input-no-checksum", "ipsec4-input-feature", "ip4-lookup", "ip4-local")
	marked := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 2}, vppCleartextCount{vppIPsecInputMatch, 1},
		vppCleartextCount{vppIPsecInputDecrypted, 1})
	if got := judgeCleartextFrame(udpDec, true, "", delivered, marked); got.Verdict != VPPProofPass {
		t.Fatalf("decrypted UDP-4500 frame judged %v: %s", got.Verdict, got.Detail)
	}
	before := vppSACounters{Packets: 1, Bytes: 72, InboundSeq: 1, Replayed: 0}
	afterGood := vppSACounters{Packets: 2, Bytes: 144, InboundSeq: 2, Replayed: 0}
	if msg := judgeVPPSACounterDelta(udpDec, before, afterGood); msg != "" {
		t.Fatalf("valid decrypted SA delta rejected: %s", msg)
	}
	if msg := judgeVPPSACounterDelta(udpDec, before, vppSACounters{Packets: 1, InboundSeq: 2, Replayed: 0}); msg == "" {
		t.Fatal("unchanged SA packets counter was accepted for decrypted frame")
	}
	if msg := judgeVPPSACounterDelta(udpDec, before, vppSACounters{Packets: 2, InboundSeq: 1, Replayed: 0}); msg == "" {
		t.Fatal("unchanged SA inbound seq was accepted for decrypted frame")
	}
	if msg := judgeVPPSACounterDelta(udpDec, before, vppSACounters{Packets: 2, InboundSeq: 2, Replayed: 1}); msg == "" {
		t.Fatal("unexpected SA replay increment was accepted for decrypted frame")
	}

	replay := vppDualFormProbeFrames[2]
	if replay.received() != 1 {
		t.Fatalf("replay frame received() = %d, want 1", replay.received())
	}
	replayDropped := cleartextTrace("pg-input", "ethernet-input", "ip4-input", "ipsec4-input-feature", "esp4-decrypt", "error-drop")
	replayCounts := cleartextCounts(vppCleartextCount{vppIPsecInputReceived, 1}, vppCleartextCount{vppIPsecInputMatch, 1})
	if got := judgeCleartextFrame(replay, true, "", replayDropped, replayCounts); got.Verdict != VPPProofPass {
		t.Fatalf("dropped replay frame judged %v: %s", got.Verdict, got.Detail)
	}
	if got := judgeCleartextFrame(replay, true, "", delivered, marked); got.Verdict != VPPProofFail {
		t.Fatalf("forwarded replay frame judged %v, want fail", got.Verdict)
	}
	replayBefore := vppSACounters{Packets: 3, Bytes: 216, InboundSeq: 3, Replayed: 0}
	replayAfterGood := vppSACounters{Packets: 4, Bytes: 288, InboundSeq: 3, Replayed: 1}
	if msg := judgeVPPSACounterDelta(replay, replayBefore, replayAfterGood); msg != "" {
		t.Fatalf("valid replay SA delta rejected: %s", msg)
	}
	if msg := judgeVPPSACounterDelta(replay, replayBefore, vppSACounters{Packets: 4, InboundSeq: 3, Replayed: 0}); msg == "" {
		t.Fatal("missing SA replayed packet increment was accepted on replay frame")
	}
	if msg := judgeVPPSACounterDelta(replay, replayBefore, vppSACounters{Packets: 4, InboundSeq: 1, Replayed: 1}); msg == "" {
		t.Fatal("mutated SA inbound seq was accepted on replay frame")
	}

	unknownSPI := vppAC10ProbeFrames[0]
	if msg := judgeVPPSACounterDelta(unknownSPI, replayBefore, replayBefore); msg != "" {
		t.Fatalf("unchanged counters rejected for unknown-SPI frame: %s", msg)
	}
	if msg := judgeVPPSACounterDelta(unknownSPI, replayBefore, vppSACounters{Packets: 4, InboundSeq: 3, Replayed: 0}); msg == "" {
		t.Fatal("SA packets increment accepted for unknown-SPI frame")
	}
	if msg := judgeVPPSACounterDelta(unknownSPI, replayBefore, vppSACounters{Packets: 3, InboundSeq: 4, Replayed: 0}); msg == "" {
		t.Fatal("SA inbound seq change accepted for unknown-SPI frame")
	}
	if msg := judgeVPPSACounterDelta(unknownSPI, replayBefore, vppSACounters{Packets: 3, InboundSeq: 3, Replayed: 1}); msg == "" {
		t.Fatal("SA replay increment accepted for unknown-SPI frame")
	}
}

// VALIDATES: judgeTwoSACounters enforces strict per-SA counter isolation across
// SA #1 (UDPEncap: false), SA #2 (UDPEncap: true), and unknown-SPI controls,
// and checksSACounters selects exactly the installed-SA and unknown-SPI ESP
// probe frames.
// PREVENTS: a cross-SA counter leak or an unknown-SPI mutation from passing
// silently during dual-form real-VPP runs.
func TestJudgeTwoSACountersEnforcesCrossSAIsolation(t *testing.T) {
	sa1 := vppSACounters{Packets: 1, Bytes: 72, InboundSeq: 1, Replayed: 0}
	sa1Next := vppSACounters{Packets: 2, Bytes: 144, InboundSeq: 2, Replayed: 0}
	sa2 := vppSACounters{Packets: 0, Bytes: 0, InboundSeq: 0, Replayed: 0}
	sa2Next := vppSACounters{Packets: 1, Bytes: 72, InboundSeq: 1, Replayed: 0}

	// SA #1 UDP-4500 decrypt: SA #1 advances, SA #2 stays untouched.
	sa1Frame := vppDualFormProbeFrames[0]
	summary, fault, failed := judgeTwoSACounters(sa1Frame, sa1, sa1Next, sa2, sa2)
	if fault != "" || failed != vppSATargetUnspecified {
		t.Fatalf("valid SA #1 frame rejected: fault=%q failed=%d", fault, failed)
	}
	if summary != "SA packets=2 seq=2 replayed=0" {
		t.Fatalf("SA #1 summary = %q, want %q", summary, "SA packets=2 seq=2 replayed=0")
	}
	if _, fault, failed := judgeTwoSACounters(sa1Frame, sa1, sa1, sa2, sa2); fault == "" || failed != vppSATargetPrimary {
		t.Fatalf("unchanged SA #1 returned fault=%q failed=%d, want SA #1 failure", fault, failed)
	}
	if _, fault, failed := judgeTwoSACounters(sa1Frame, sa1, sa1Next, sa2, sa2Next); fault == "" || failed != vppSATargetUDPEncap {
		t.Fatalf("mutated SA #2 during SA #1 frame returned fault=%q failed=%d, want SA #2 failure", fault, failed)
	}

	// SA #1 cross-form replay: SA #1 replay increments, SA #2 stays untouched.
	replayFrame := vppDualFormProbeFrames[2]
	sa1PreReplay := vppSACounters{Packets: 3, Bytes: 216, InboundSeq: 3, Replayed: 0}
	sa1PostReplay := vppSACounters{Packets: 4, Bytes: 288, InboundSeq: 3, Replayed: 1}
	if summary, fault, failed := judgeTwoSACounters(replayFrame, sa1PreReplay, sa1PostReplay, sa2, sa2); fault != "" || failed != vppSATargetUnspecified || summary != "SA packets=4 seq=3 replayed=1" {
		t.Fatalf("valid cross-form replay returned summary=%q fault=%q failed=%d", summary, fault, failed)
	}
	if _, fault, failed := judgeTwoSACounters(replayFrame, sa1PreReplay, sa1PostReplay, sa2, vppSACounters{Bytes: 72}); fault == "" || failed != vppSATargetUDPEncap {
		t.Fatalf("SA #2 byte mutation during SA #1 replay returned fault=%q failed=%d, want SA #2 failure", fault, failed)
	}

	// SA #2 UDP-4500 decrypt: SA #2 advances, SA #1 stays untouched.
	sa2Frame := vppDualFormProbeFrames[3]
	summary, fault, failed = judgeTwoSACounters(sa2Frame, sa1PostReplay, sa1PostReplay, sa2, sa2Next)
	if fault != "" || failed != vppSATargetUnspecified {
		t.Fatalf("valid SA #2 frame rejected: fault=%q failed=%d", fault, failed)
	}
	if summary != "SA packets=1 seq=1 replayed=0" {
		t.Fatalf("SA #2 summary = %q, want %q", summary, "SA packets=1 seq=1 replayed=0")
	}
	if _, fault, failed := judgeTwoSACounters(sa2Frame, sa1PostReplay, sa1PostReplay, sa2, sa2); fault == "" || failed != vppSATargetUDPEncap {
		t.Fatalf("unchanged SA #2 returned fault=%q failed=%d, want SA #2 failure", fault, failed)
	}
	if _, fault, failed := judgeTwoSACounters(sa2Frame, sa1PostReplay, vppSACounters{Packets: 5, Bytes: 360, InboundSeq: 3, Replayed: 1}, sa2, sa2Next); fault == "" || failed != vppSATargetPrimary {
		t.Fatalf("mutated SA #1 during SA #2 frame returned fault=%q failed=%d, want SA #1 failure", fault, failed)
	}

	// Unknown-SPI controls: neither SA #1 nor SA #2 may change.
	for _, frame := range []vppCleartextProbeFrame{vppAC10ProbeFrames[0], vppAC10ProbeFrames[5]} {
		if !frame.checksSACounters() {
			t.Fatalf("%s: checksSACounters() = false, want true", frame.check)
		}
		if _, fault, failed := judgeTwoSACounters(frame, sa1PostReplay, sa1PostReplay, sa2Next, sa2Next); fault != "" || failed != vppSATargetUnspecified {
			t.Fatalf("%s: unchanged SAs rejected: fault=%q failed=%d", frame.check, fault, failed)
		}
		if _, fault, failed := judgeTwoSACounters(frame, sa1PostReplay, vppSACounters{Packets: 4, Bytes: 299, InboundSeq: 3, Replayed: 1}, sa2Next, sa2Next); fault == "" || failed != vppSATargetPrimary {
			t.Fatalf("%s: SA #1 mutation returned fault=%q failed=%d, want SA #1 failure", frame.check, fault, failed)
		}
		if _, fault, failed := judgeTwoSACounters(frame, sa1PostReplay, sa1PostReplay, sa2Next, vppSACounters{Packets: 2, Bytes: 144, InboundSeq: 1, Replayed: 0}); fault == "" || failed != vppSATargetUDPEncap {
			t.Fatalf("%s: SA #2 mutation returned fault=%q failed=%d, want SA #2 failure", frame.check, fault, failed)
		}
	}

	// Fail closed if an installed-SA frame names an unrecognized SPI.
	bogusSAFrame := vppCleartextProbeFrame{check: "probe-bogus", decrypt: true, spi: 0xdeadbeef}
	if _, fault, failed := judgeTwoSACounters(bogusSAFrame, sa1, sa1, sa2, sa2); fault == "" || failed != vppSATargetBoth {
		t.Fatalf("unknown installed-SA SPI returned fault=%q failed=%d, want both-SA failure", fault, failed)
	}

	// Verify checksSACounters selects only installed-SA frames and unknown-SPI ESP controls.
	if !vppCleartextProbeFrames[5].checksSACounters() {
		t.Fatal("probe-esp-decrypted must check SA counters")
	}
	if vppCleartextProbeFrames[0].checksSACounters() {
		t.Fatal("probe-cleartext-protect must not check SA counters")
	}
	if vppAC10ProbeFrames[3].checksSACounters() {
		t.Fatal("probe-ike-udp4500-keepalive must not check SA counters")
	}
}

// VALIDATES: judgeCleartextFrame passes vppCatchAllProbeFrames[0] (DISCARD)
// only when VPP drops with IPSec policy discard = 1 (and not_matched = 0,
// bypass = 0), and passes vppCatchAllProbeFrames[1] (BYPASS) only when VPP
// forwards with IPSec policy bypass = 1 (and discard = 0, not_matched = 0).
// PREVENTS: silent fallbacks to no-match or reversed catch-all verdicts from
// passing the live VPP deployment probe.
func TestJudgeCatchAllProbeFrames(t *testing.T) {
	forwarded := cleartextTrace("pg-input", "ethernet-input", "ip4-input", "ipsec4-input-feature", "ip4-lookup", "ip4-local")
	dropped := cleartextTrace("pg-input", "ethernet-input", "ip4-input", "ipsec4-input-feature", "error-drop")

	discardCounts := cleartextCounts(
		vppCleartextCount{vppIPsecInputReceived, 1},
		vppCleartextCount{vppIPsecInputDiscard, 1},
	)
	bypassCounts := cleartextCounts(
		vppCleartextCount{vppIPsecInputReceived, 1},
		vppCleartextCount{vppIPsecInputBypass, 1},
	)
	noMatchCounts := cleartextCounts(
		vppCleartextCount{vppIPsecInputReceived, 1},
		vppCleartextCount{vppIPsecInputNoMatch, 1},
	)

	discardFrame := vppCatchAllProbeFrames[0]
	if got := judgeCleartextFrame(discardFrame, true, "", dropped, discardCounts); got.Verdict != VPPProofPass {
		t.Fatalf("DISCARD catch-all drop judged %v: %s", got.Verdict, got.Detail)
	}
	if got := judgeCleartextFrame(discardFrame, true, "", forwarded, discardCounts); got.Verdict != VPPProofFail {
		t.Fatalf("forwarded DISCARD catch-all frame judged %v, want fail", got.Verdict)
	}
	if got := judgeCleartextFrame(discardFrame, true, "", dropped, noMatchCounts); got.Verdict != VPPProofFail {
		t.Fatalf("DISCARD catch-all frame counted as no-match judged %v, want fail", got.Verdict)
	}
	if got := judgeCleartextFrame(discardFrame, true, "", dropped, bypassCounts); got.Verdict != VPPProofFail {
		t.Fatalf("DISCARD catch-all frame counted as bypass judged %v, want fail", got.Verdict)
	}

	bypassFrame := vppCatchAllProbeFrames[1]
	if got := judgeCleartextFrame(bypassFrame, true, "", forwarded, bypassCounts); got.Verdict != VPPProofPass {
		t.Fatalf("BYPASS catch-all forward judged %v: %s", got.Verdict, got.Detail)
	}
	if got := judgeCleartextFrame(bypassFrame, true, "", dropped, bypassCounts); got.Verdict != VPPProofFail {
		t.Fatalf("dropped BYPASS catch-all frame judged %v, want fail", got.Verdict)
	}
	if got := judgeCleartextFrame(bypassFrame, true, "", forwarded, noMatchCounts); got.Verdict != VPPProofFail {
		t.Fatalf("BYPASS catch-all frame counted as no-match judged %v, want fail", got.Verdict)
	}
	if got := judgeCleartextFrame(bypassFrame, true, "", forwarded, discardCounts); got.Verdict != VPPProofFail {
		t.Fatalf("BYPASS catch-all frame counted as discard judged %v, want fail", got.Verdict)
	}
}
