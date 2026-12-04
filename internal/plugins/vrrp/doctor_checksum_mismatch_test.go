package vrrp

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
	"github.com/ze-software/ze/internal/test/sim"
)

func buildV3IPv4Advert(t *testing.T, vrid, priority uint8, src netip.Addr, vip netip.Addr, mode packet.ChecksumMode) transport.RxItem {
	t.Helper()
	var buf [packet.MaxLenV3v4]byte
	adv := packet.Advertisement{
		Version:         packet.VersionV3,
		Family:          packet.V4,
		VRID:            vrid,
		Priority:        priority,
		AdverIntervalMS: 1000,
		VIPs:            []netip.Addr{vip},
	}
	if err := adv.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	n := adv.WriteTo(buf[:], 0)
	packet.FillChecksum(buf[:], 0, n, src, packet.MulticastV4, mode)
	return transport.RxItem{
		Payload: append([]byte(nil), buf[:n]...),
		Meta: packet.RxMeta{
			TTL:    255,
			Src:    src,
			Dst:    packet.MulticastV4,
			Family: packet.V4,
		},
	}
}

// VALIDATES: VRRP's runtime doctor check detects IPv4 VRRPv3 checksum-mode
// mismatches in both directions (RFC 9568 vs RFC 5798 pseudo-header), continues
// to discard mismatched packets, ignores truly corrupted checksums, and clears
// the finding once the peer sends a matching advertisement or the group is
// reconfigured to the peer's checksum mode.
// PREVENTS: silent VRRP split-brain when interoperating with keepalived or VyOS.
func TestVRRPChecksumMismatchDoctor(t *testing.T) {
	if meta := diagnostic.Lookup(codeVRRPChecksumMismatch); meta == nil || meta.Title == "" {
		t.Fatalf("diagnostic code %s not registered", codeVRRPChecksumMismatch)
	}

	clk := sim.NewFakeClock(time.Unix(0, 0).UTC())
	fd := &fakeDeps{}
	spec := GroupSpec{
		IfType:           "ethernet",
		Interface:        "eth0",
		Unit:             "0",
		Family:           familyIPv4,
		Name:             "lan-v4",
		ParentDevice:     "eth0",
		VRID:             10,
		VIPs:             []netip.Addr{netip.MustParseAddr("192.0.2.1")},
		Priority:         100,
		Preempt:          true,
		AdvertIntervalMs: 1000,
		Version:          versionV3,
		Checksum:         packet.ChecksumRFC9568,
	}
	tkey := transport.InstanceKey{Interface: "eth0", VRID: 10, Family: packet.V4}
	in := newInstance(spec, tkey, "zv4-2-10", clk, fd.deps())

	eng := newEngine(clk, enginePlatform{}, fd.deps())
	eng.instances[spec.Key()] = in

	peer := netip.MustParseAddr("192.0.2.2")
	vip := netip.MustParseAddr("192.0.2.1")

	// 1. Truly corrupted packet is discarded and produces NO mismatch finding.
	corrupt := buildV3IPv4Advert(t, 10, 200, peer, vip, packet.ChecksumRFC9568)
	corrupt.Payload[6] ^= 0xFF
	in.onPacket(corrupt)
	if got := eng.doctorChecksumMismatchFindings(); len(got) != 0 {
		t.Fatalf("corrupted packet produced unexpected mismatch finding: %+v", got)
	}

	// 2. Peer sends RFC 5798 pseudo-header checksum to our RFC 9568 group.
	compatItem := buildV3IPv4Advert(t, 10, 200, peer, vip, packet.ChecksumRFC5798Compatible)
	in.onPacket(compatItem)
	in.onPacket(compatItem)

	// Packet must still be discarded (FSM receives no event).
	if gotLen := len(in.events); gotLen != 0 {
		t.Fatalf("mismatched packet was admitted to FSM (%d events queued)", gotLen)
	}

	findings := eng.doctorChecksumMismatchFindings()
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(findings), findings)
	}
	f := findings[0]
	if f.Code != codeVRRPChecksumMismatch {
		t.Fatalf("code = %q, want %q", f.Code, codeVRRPChecksumMismatch)
	}
	if f.Severity != string(diagnostic.SeverityWarning) {
		t.Fatalf("severity = %q, want warning", f.Severity)
	}
	wantFix := "set interface ethernet eth0 unit 0 ipv4 vrrp group lan-v4 checksum rfc5798-compatible"
	if f.Fix != wantFix {
		t.Fatalf("fix = %q, want %q", f.Fix, wantFix)
	}
	if !strings.Contains(f.Message, "discarded 2 IPv4 VRRPv3 advertisement(s) from 192.0.2.2") ||
		!strings.Contains(f.Message, "rfc5798-compatible") ||
		!strings.Contains(f.Message, "rfc9568") {
		t.Fatalf("unexpected message: %q", f.Message)
	}

	// 3. Reconfiguring the group to rfc5798-compatible clears the finding.
	specCompat := spec
	specCompat.Checksum = packet.ChecksumRFC5798Compatible
	in.reconfigure(specCompat)
	if got := eng.doctorChecksumMismatchFindings(); len(got) != 0 {
		t.Fatalf("reconfigure did not clear mismatch finding: %+v", got)
	}

	// 4. Reverse direction: rfc5798-compatible group receiving RFC 9568 advert.
	rfc9568Item := buildV3IPv4Advert(t, 10, 200, peer, vip, packet.ChecksumRFC9568)
	in.onPacket(rfc9568Item)
	findings = eng.doctorChecksumMismatchFindings()
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding in reverse direction, got %d", len(findings))
	}
	wantReverseFix := "set interface ethernet eth0 unit 0 ipv4 vrrp group lan-v4 checksum rfc9568"
	if findings[0].Fix != wantReverseFix {
		t.Fatalf("reverse fix = %q, want %q", findings[0].Fix, wantReverseFix)
	}

	// 5. Receiving a valid advert from the same peer clears the finding.
	in.onPacket(compatItem)
	if got := eng.doctorChecksumMismatchFindings(); len(got) != 0 {
		t.Fatalf("valid packet from peer did not clear mismatch finding: %+v", got)
	}
}
