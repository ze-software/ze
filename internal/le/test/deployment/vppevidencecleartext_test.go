package testdeployment

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/test/vppcleartext"
)

// The readers of the cleartext probe judge text VPP prints. These tests feed them
// that text in the layout VPP v26.06's formatters write (show_errors in
// src/vlib/error.c, the trace node lines traceNodes reads), so a reader that
// confuses two reasons or two nodes goes red here rather than in a real run.

const cleartextShowErrors = `   Count                  Node                              Reason               Severity
         1            ipsec4-input-feature              IPSec pkts received            error
         1            ipsec4-input-feature           IPSec policy not matched          error
         2            ipsec4-input-feature              IPSec pkts received            error
         7                 ip4-input                    IPSec pkts received            error
         4            ipsec6-input-feature              IPSec policy discard           error
`

func TestVPPErrorCountSumsOneNodesRowsForOneReason(t *testing.T) {
	// Two threads' rows for the same counter are summed; another node's row with the
	// same reason, and a different reason of the same node, are not.
	if got := vppErrorCount(cleartextShowErrors, vppIPsecInputReceived); got != 3 {
		t.Fatalf("received = %d, want 3", got)
	}
	if got := vppErrorCount(cleartextShowErrors, vppIPsecInputNoMatch); got != 1 {
		t.Fatalf("not matched = %d, want 1", got)
	}
	// "IPSec policy match" is a prefix of no row here: "IPSec policy not matched"
	// must not be read as it.
	if got := vppErrorCount(cleartextShowErrors, vppIPsecInputMatch); got != 0 {
		t.Fatalf("match = %d, want 0", got)
	}
	if got := vppErrorCount(cleartextShowErrors, vppIPsecInputDiscard); got != 0 {
		t.Fatalf("discard = %d, want 0: the ipsec6 row is another node", got)
	}
}

func cleartextTrace(nodes ...string) string {
	var b strings.Builder
	b.WriteString("------------------- Start of thread 0 vpp_main -------------------\nPacket 1\n\n")
	for _, node := range nodes {
		b.WriteString("00:00:12:345678: ")
		b.WriteString(node)
		b.WriteString("\n  detail line\n")
	}
	return b.String()
}

func TestTraceFateIsDecidedByTheFirstNodeAfterIPv4Input(t *testing.T) {
	cases := []struct {
		name  string
		nodes []string
		want  vppTraceFate
	}{
		{"forwarded, reply dropped later", []string{"pg-input", "ethernet-input", "ip4-input", "ip4-lookup",
			"ip4-local", "ip4-icmp-input", "ip4-icmp-echo-request", "ip4-load-balance", "error-drop"}, vppTraceFateForwarded},
		{"dropped by ipsec input", []string{"pg-input", "ethernet-input", "ip4-input", "ipsec4-input-feature",
			"error-drop", "drop"}, vppTraceFateDropped},
		{"no-checksum input", []string{"pg-input", "ethernet-input", "ip4-input-no-checksum", "ip4-lookup"},
			vppTraceFateForwarded},
		{"drop before ip4-input decides nothing", []string{"pg-input", "ethernet-input", "error-drop"},
			vppTraceFateUnspecified},
		{"neither after ip4-input", []string{"pg-input", "ethernet-input", "ip4-input"}, vppTraceFateUnspecified},
	}
	for _, tc := range cases {
		if got := traceFate(traceNodes(cleartextTrace(tc.nodes...))); got != tc.want {
			t.Errorf("%s: fate = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestCleartextProbePacketsAreValidIPv4Datagrams(t *testing.T) {
	// Every probe frame must reach ip4-input intact: ip4-input drops a datagram
	// whose header checksum or length is wrong, and that drop would read as VPP's
	// IPsec verdict.
	for _, frame := range vppCleartextProbeFrames {
		if frame.decrypt {
			// Built by decryptedProbePacket; TestDecryptedProbePacketIsESPTheProbeSADecrypts.
			continue
		}
		var packet [vppCleartextFrameLen]byte
		if err := cleartextProbePacket(packet[:], frame); err != nil {
			t.Fatalf("%s: %v", frame.check, err)
		}
		if got := binary.BigEndian.Uint16(packet[12:14]); got != 0x0800 {
			t.Fatalf("%s: ethertype %#x, want 0x0800", frame.check, got)
		}
		ip := packet[14:34]
		if got := ipv4HeaderChecksum(ip); got != 0 {
			t.Fatalf("%s: IPv4 header does not verify, residual %#x", frame.check, got)
		}
		length := int(binary.BigEndian.Uint16(ip[2:4]))
		if frame.esp {
			if ip[9] != 50 {
				t.Fatalf("%s: protocol %d, want ESP 50", frame.check, ip[9])
			}
			if length != 44 {
				t.Fatalf("%s: length %d, want 44", frame.check, length)
			}
			if got := binary.BigEndian.Uint32(packet[34:38]); got != vppCleartextESPSPI {
				t.Fatalf("%s: SPI %#x, want %#x", frame.check, got, vppCleartextESPSPI)
			}
			continue
		}
		if ip[9] != 1 {
			t.Fatalf("%s: protocol %d, want ICMP 1", frame.check, ip[9])
		}
		if length != 36 {
			t.Fatalf("%s: length %d, want 36", frame.check, length)
		}
		if packet[34] != 8 {
			t.Fatalf("%s: ICMP type %d, want echo request 8", frame.check, packet[34])
		}
		if got := ipv4HeaderChecksum(packet[34 : 34+16]); got != 0 {
			t.Fatalf("%s: ICMP checksum does not verify, residual %#x", frame.check, got)
		}
	}
}

func TestParseCleartextProbeAnswersOnlyAReportedSPDID(t *testing.T) {
	got, err := parseCleartextProbe("=== RUN TestVPPRealCleartextProbe\nze-vpp-cleartext: spd-id=4\n--- PASS")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got != "4" {
		t.Fatalf("parse = %q, want 4", got)
	}
	for _, output := range []string{
		"--- SKIP: TestVPPRealCleartextProbe\nze-vpp-cleartext: spd-id=4",
		"ze-vpp-cleartext: spd-id=four",
		"ze-vpp-ipsec: spd-id=4",
		"",
	} {
		if got, err := parseCleartextProbe(output); err == nil {
			t.Fatalf("parse(%q) = %q, want an error", output, got)
		}
	}
}

func TestCleartextSPDMissingNamesWhatVPPLacks(t *testing.T) {
	all := "spd 4\n  ip4-outbound:\n  [3] priority -2000 action protect type ip4-inbound-protect protocol any sa 1\n" +
		"  [4] priority -100 action discard type ip4-inbound-discard protocol any\n" +
		"  [5] priority -100 action bypass type ip4-inbound-bypass protocol any\nSPD Bindings:\n 4 -> pg1\n"
	if got := cleartextSPDMissing(all, "4"); got != "" {
		t.Fatalf("a complete SPD was refused: %s", got)
	}
	if got := cleartextSPDMissing(all, "5"); got == "" {
		t.Fatal("an SPD bound elsewhere was accepted")
	}
	if got := cleartextSPDMissing(strings.Replace(all, "type ip4-inbound-discard", "", 1), "4"); got == "" {
		t.Fatal("an SPD without its DISCARD entry was accepted")
	}
}

// The run on VPP v26.06 printed the stream "probe-cleartext-protect" as
// "probe-cleartext-" in `show packet-generator`, so pgGenerated never found it
// and the probe read a sent frame as unsent. Every probe stream name across
// all probe slices must fit what VPP prints and must be unique, or the sent
// count belongs to no frame.
func TestCleartextProbeStreamNamesFitShowPacketGenerator(t *testing.T) {
	seen := map[string]string{}
	slicesToCheck := [][]vppCleartextProbeFrame{
		vppCleartextProbeFrames,
		vppAC10ProbeFrames,
		vppDualFormProbeFrames,
		vppCatchAllProbeFrames,
	}
	for _, group := range slicesToCheck {
		for _, frame := range group {
			if frame.stream == "" || len(frame.stream) > vppPGStreamNameMax {
				t.Errorf("%s: stream name %q must be 1 to %d characters", frame.check, frame.stream, vppPGStreamNameMax)
			}
			if other, dup := seen[frame.stream]; dup {
				t.Errorf("%s and %s share the stream name %q", other, frame.check, frame.stream)
			}
			seen[frame.stream] = frame.check
		}
	}
	listing := "Name               Enabled        Count     Parameters\n" +
		"ct-protect           No             1       limit 1, rate 0.00e0 pps\n"
	if got := pgGenerated(listing, "ct-protect"); got != 1 {
		t.Errorf("pgGenerated on a sent stream = %d, want 1", got)
	}
}

// VALIDATES: parseCatchAllStageProbe accepts only non-skipped output holding
// the exact catchall-<stage>-ok report line for the requested stage.
// PREVENTS: skipped probes, silent failures, or wrong-stage lines from passing
// the live VPP catch-all deployment check.
func TestParseCatchAllStageProbe(t *testing.T) {
	for _, stage := range []string{"discard", "bypass", "remove"} {
		good := "=== RUN TestVPPRealCleartextCatchAllProbe\nze-vpp-cleartext: catchall-" + stage + "-ok\n--- PASS"
		if err := parseCatchAllStageProbe(good, stage); err != nil {
			t.Fatalf("parseCatchAllStageProbe(%q) returned unexpected error: %v", stage, err)
		}
	}
	badCases := []struct {
		name   string
		output string
		stage  string
	}{
		{"skipped test", "--- SKIP: TestVPPRealCleartextCatchAllProbe\nze-vpp-cleartext: catchall-discard-ok", "discard"},
		{"wrong stage", "ze-vpp-cleartext: catchall-bypass-ok\n", "discard"},
		{"wrong prefix", "ze-vpp-ipsec: catchall-discard-ok\n", "discard"},
		{"empty output", "", "remove"},
	}
	for _, tc := range badCases {
		if err := parseCatchAllStageProbe(tc.output, tc.stage); err == nil {
			t.Errorf("%s: expected error for output %q stage %q", tc.name, tc.output, tc.stage)
		}
	}
}

// VALIDATES: vppCatchAllProbeFrames builds identical valid IPv4 ICMP echo
// packets from vppAC10UnmatchedSource to vppcleartext.Host for both the
// DISCARD and BYPASS catch-all stages.
// PREVENTS: catch-all stages from probing different packets or malformed frames
// that drop before ipsec4-input-feature.
func TestCatchAllProbePacketsAreValidICMPDatagrams(t *testing.T) {
	if len(vppCatchAllProbeFrames) != 2 {
		t.Fatalf("vppCatchAllProbeFrames len = %d, want 2", len(vppCatchAllProbeFrames))
	}
	var packets [2][vppCleartextFrameLen]byte
	for i, frame := range vppCatchAllProbeFrames {
		if frame.kind != vppProbePacketICMP {
			t.Fatalf("%s: kind = %d, want vppProbePacketICMP", frame.check, frame.kind)
		}
		if frame.source != vppAC10UnmatchedSource {
			t.Fatalf("%s: source = %q, want %q", frame.check, frame.source, vppAC10UnmatchedSource)
		}
		if frame.target != vppcleartext.Host {
			t.Fatalf("%s: target = %q, want %q", frame.check, frame.target, vppcleartext.Host)
		}
		if err := cleartextProbePacket(packets[i][:], frame); err != nil {
			t.Fatalf("%s: cleartextProbePacket: %v", frame.check, err)
		}
		ip := packets[i][14:34]
		if residual := ipv4HeaderChecksum(ip); residual != 0 {
			t.Fatalf("%s: IPv4 header checksum residual = %#x, want 0", frame.check, residual)
		}
		if ip[9] != 1 {
			t.Fatalf("%s: IPv4 protocol = %d, want ICMP (1)", frame.check, ip[9])
		}
		if packets[i][34] != 8 {
			t.Fatalf("%s: ICMP type = %d, want Echo Request (8)", frame.check, packets[i][34])
		}
	}
	if !bytes.Equal(packets[0][:], packets[1][:]) {
		t.Fatal("discard and bypass catch-all probe packets differ on the wire; both stages must probe the exact same packet")
	}
}
