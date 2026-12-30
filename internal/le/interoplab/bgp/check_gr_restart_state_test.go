// Design: docs/architecture/testing/interop.md -- unit tests for the scenarios on what Ze does after its own restart.
// Related: check_gr_restart_state_predicate.go -- the predicates these tests feed good and bad observations.
// Related: check_gr_default_deferral_predicate.go -- the predicates of the scenario with two neighbors.
// Related: prepare_gr_restart_state.go -- the preparations verified here.
// Related: check_gr_marker_order_test.go -- the frames and the table of refusals these tests share.
package bgp

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/le/interoplab"
)

var (
	grStateTestFRR  = grMarkerTestHelper
	grStateTestBIRD = netip.MustParseAddr("172.30.0.4")
)

// grStateTestFrame is what one side sent in one packet, at seconds after the start of the
// capture. The connections of one neighbor differ in port.
type grStateTestFrame struct {
	at       float64
	neighbor netip.Addr
	port     uint16
	fromZe   bool
	payload  []byte
}

// grStateTestCapture answers the base64 text of a capture that holds frames.
func grStateTestCapture(t *testing.T, frames []grStateTestFrame) string {
	t.Helper()
	var capture bytes.Buffer
	if err := pcap.WriteFileHeader(&capture, 65535, pcap.LinkTypeRaw); err != nil {
		t.Fatal(err)
	}
	framer := pcap.NewFramer()
	start := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	for _, frame := range frames {
		flow := pcap.Flow{SourceAddr: grMarkerTestZe, TargetAddr: frame.neighbor, SourcePort: 40000 + frame.port, TargetPort: 179}
		if !frame.fromZe {
			flow = flow.Reverse()
		}
		at := start.Add(time.Duration(frame.at * float64(time.Second)))
		if err := framer.WriteMessage(&capture, at, flow, frame.payload, len(frame.payload)); err != nil {
			t.Fatal(err)
		}
	}
	return base64.StdEncoding.EncodeToString(capture.Bytes())
}

// TestGRRestartStateWire feeds captures of Ze and one neighbor to the judges of a session.
// VALIDATES: a session passes when the OPEN of Ze has the wanted bits and the routes and
// End-of-RIB of the neighbor come promptly, before Ze sends anything. A connection that
// lost a collision changes nothing.
// PREVENTS: a green run where a bit of Ze is wrong, where the neighbor waited for the
// End-of-RIB of Ze or for its own timer, where it sent a part of its routes, or where it
// had not restarted itself and so waited for nobody.
func TestGRRestartStateWire(t *testing.T) {
	cold := grMarkerTestOpen(0x00, 0x00, 0, 1, 1, 0)
	restarted := grMarkerTestOpen(0x80, 0x00, 0, 1, 1, 0)
	forwarding := grMarkerTestOpen(0x80, 0x00, 0, 1, 1, 0x80)
	own := grMarkerTestAnnounce(grStateOwn...)
	table := grMarkerTestAnnounce(grMarkerTestTable...)
	notification := speakerMessage(bgpNotification, []byte{6, 4})
	ze := func(at float64, payload []byte) grStateTestFrame {
		return grStateTestFrame{at: at, neighbor: grStateTestFRR, fromZe: true, payload: payload}
	}
	peer := func(at float64, payload []byte) grStateTestFrame {
		return grStateTestFrame{at: at, neighbor: grStateTestFRR, payload: payload}
	}
	judge := func(judge func(*grStateSession) error, frames ...grStateTestFrame) error {
		t.Helper()
		run := &grStateRun{grMarkerRun: &grMarkerRun{ze: grMarkerTestZe.String(), helperAddr: grStateTestFRR.String()}}
		return run.judgeSession(grStateTestCapture(t, frames), judge)
	}
	loser := []grStateTestFrame{
		{at: 0.1, neighbor: grStateTestFRR, port: 1, fromZe: true, payload: restarted},
		{at: 0.2, neighbor: grStateTestFRR, port: 1, payload: restarted},
		{at: 0.3, neighbor: grStateTestFRR, port: 1, payload: speakerMessage(bgpNotification, []byte{6, 7})},
	}

	for name, err := range map[string]error{
		"first start":       judge(requireGRStateFirst, ze(1, cold), peer(1, cold), ze(2, table), ze(3, speakerEOR()), peer(4, own), peer(5, speakerEOR())),
		"ze still silent":   judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(2, own), peer(3, speakerEOR())),
		"ze follows":        judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(2, own), peer(3, speakerEOR()), ze(90, table), ze(91, speakerEOR())),
		"collision":         judge(requireGRStateReturn, append(slices.Clone(loser), ze(1, restarted), peer(1, cold), peer(2, own), peer(3, speakerEOR()))...),
		"stopped later":     judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(2, own), peer(3, speakerEOR()), ze(90, notification)),
		"neighbor restarts": judge(requireGRStateNeighborRestarted, ze(1, restarted), peer(1, forwarding), peer(3, speakerEOR())),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}

	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"R clear after the restart", judge(requireGRStateReturn, ze(1, cold), peer(1, cold), peer(2, own), peer(3, speakerEOR())), "Restart State bit false, want true"},
		{"F set after a crash", judge(requireGRStateReturn, ze(1, forwarding), peer(1, cold), peer(2, own), peer(3, speakerEOR())), "Forwarding State bit true for IPv4 unicast, want false"},
		{"R set at the first start", judge(requireGRStateFirst, ze(1, restarted), peer(1, cold), peer(2, own), peer(3, speakerEOR())), "Restart State bit true, want false"},
		{"the neighbor waited for the marker of ze", judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), ze(20, speakerEOR()), peer(21, own), peer(22, speakerEOR())), "ze sent its first UPDATE 2s before the End-of-RIB of the neighbor"},
		{"the neighbor waited for its own timer", judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(70, own), peer(70, speakerEOR())), "1m9s after its OPEN"},
		{"a part of the routes", judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(2, grMarkerTestAnnounce(grStateOwn[0])), peer(3, speakerEOR())), "1 of 2 prefixes are missing, 10.90.2.0/24"},
		{"routes behind the marker", judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(2, speakerEOR()), peer(3, own)), "2 of 2 prefixes are missing"},
		{"no marker of the neighbor", judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(2, own)), "no End-of-RIB after 2 prefixes"},
		{"no UPDATE of the neighbor", judge(requireGRStateReturn, ze(1, restarted), peer(1, cold)), "no UPDATE on any of 1 connections"},
		{"no connection", judge(requireGRStateReturn), "no UPDATE on any of 0 connections"},
		{"ze sent nothing", judge(requireGRStateReturn, peer(1, cold), peer(2, own), peer(3, speakerEOR())), "ze sent 172.30.0.3 nothing"},
		{"two sessions", judge(requireGRStateReturn, ze(1, restarted), peer(1, cold), peer(3, speakerEOR()),
			grStateTestFrame{at: 4, neighbor: grStateTestFRR, port: 1, fromZe: true, payload: restarted},
			grStateTestFrame{at: 4, neighbor: grStateTestFRR, port: 1, payload: cold},
			grStateTestFrame{at: 5, neighbor: grStateTestFRR, port: 1, payload: speakerEOR()}), "two connections"},
		{"a notification of ze before the kill", judge(requireGRStateFirst, ze(1, cold), peer(1, cold), peer(3, speakerEOR()), ze(9, notification)), "ze sent NOTIFICATION 0604"},
		{"a neighbor that did not restart", judge(requireGRStateNeighborRestarted, ze(1, restarted), peer(1, cold), peer(3, speakerEOR())), "did not start as a restarting router"},
		{"an FRR on which -K had no effect", judge(requireGRStateNeighborRestarted, ze(1, restarted), peer(1, restarted), peer(3, speakerEOR())), "Forwarding State bit clear for IPv4 unicast"},
	})
}

// grStateTestFRRNeighbor is the part of a recorded answer of FRR 10.7.1 to `show bgp
// neighbor 172.30.0.2 json` that the checker reads, after a restart of Ze.
const grStateTestFRRNeighbor = `{"172.30.0.2":{"bgpState":"Established","gracefulRestartInfo":{"endOfRibSend":{"ipv4Unicast":true},"endOfRibRecv":{},"localGrMode":"Helper*","remoteGrMode":"Restart","rBit":true,"nBit":false,"timers":{"receivedRestartTimer":300},"ipv4Unicast":{"fBit":false,"endOfRibStatus":{"endOfRibSend":true}}}}}`

// grStateTestBIRDNeighbor is the same part of the answer of BIRD 3.4.1 to `show protocols
// all ze_peer`. The lines under `Neighbor capabilities` have the form of the recorded lab
// runs of bgp-gr-restart-marker-order-bird. The lines under `Local capabilities` are
// INFERRED: they say that BIRD itself restarted too, and no recorded run shows that.
const grStateTestBIRDNeighbor = `BIRD 3.4.1+branch..no.branch..55eefb619e37 ready.
Name       Proto      Table      State  Since         Info
ze_peer    BGP        ---        up     11:30:21.926  Established
  BGP state:          Established
    Neighbor address: 172.30.0.2
    Local capabilities
      Multiprotocol
        AF announced: ipv4
      Graceful restart
        Restart time: 120
        Restart recovery
        AF supported: ipv4
        AF preserved: ipv4
      4-octet AS numbers
    Neighbor capabilities
      Multiprotocol
        AF announced: ipv4
      Graceful restart
        Restart time: 300
        Restart recovery
        AF supported: ipv4
        AF preserved:
      4-octet AS numbers
    Session:          external AS4
`

// TestGRRestartStateRead feeds what FRR and BIRD print of the OPEN of Ze to the readers.
// VALIDATES: each reader answers the two bits of the OPEN of Ze.
// PREVENTS: a missing key or line read as a clear bit, and the capabilities of BIRD itself
// read as those of Ze.
func TestGRRestartStateRead(t *testing.T) {
	const ze = "172.30.0.2"
	want := grMarkerRestartFlags{restarted: true}
	read := func(reader func(string, string) (grMarkerRestartFlags, error), output string) error {
		got, err := reader(output, ze)
		if err != nil {
			return err
		}
		return requireGRStateRead(got, want)
	}
	if err := read(grStateFRRFlags, grStateTestFRRNeighbor); err != nil {
		t.Errorf("FRR refused: %v", err)
	}
	if err := read(grStateBIRDFlags, grStateTestBIRDNeighbor); err != nil {
		t.Errorf("BIRD refused: %v", err)
	}

	_, neighborPart, _ := strings.Cut(grStateTestBIRDNeighbor, "    Neighbor capabilities\n")
	withNeighbor := func(old, replacement string) string {
		return strings.Replace(grStateTestBIRDNeighbor, neighborPart, strings.Replace(neighborPart, old, replacement, 1), 1)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"FRR read R clear", read(grStateFRRFlags, strings.Replace(grStateTestFRRNeighbor, `"rBit":true`, `"rBit":false`, 1)), "Restart State bit of ze as false, want true"},
		{"FRR read F set", read(grStateFRRFlags, strings.Replace(grStateTestFRRNeighbor, `"fBit":false`, `"fBit":true`, 1)), "IPv4 unicast as true, want false"},
		{"FRR printed no R", read(grStateFRRFlags, strings.Replace(grStateTestFRRNeighbor, `"rBit":true,`, "", 1)), "no rBit"},
		{"FRR printed no F", read(grStateFRRFlags, strings.Replace(grStateTestFRRNeighbor, `"fBit":false,`, "", 1)), "no fBit"},
		{"FRR with another neighbor", read(grStateFRRFlags, strings.Replace(grStateTestFRRNeighbor, ze, "172.30.0.9", 1)), "holds no neighbor"},
		{"FRR with no answer", read(grStateFRRFlags, ""), "decode FRR neighbor JSON"},
		{"BIRD read R clear", read(grStateBIRDFlags, withNeighbor("        Restart recovery\n", "")), "Restart State bit of ze as false, want true"},
		{"BIRD read F set", read(grStateBIRDFlags, withNeighbor("AF preserved:", "AF preserved: ipv4")), "IPv4 unicast as true, want false"},
		{"BIRD read another family", read(grStateBIRDFlags, withNeighbor("AF supported: ipv4", "AF supported: ipv6")), "did not list IPv4 unicast"},
		{"BIRD read no code 64", read(grStateBIRDFlags, withNeighbor("      Graceful restart\n", "      Route refresh\n")), "read no Graceful Restart capability"},
		{"BIRD with no session", read(grStateBIRDFlags, "BIRD 3.4.1 ready.\n  BGP state:          Active\n"), "no capabilities of ze"},
	})
}

// TestGRRestartStateTables feeds the tables of FRR and BIRD to the readers of the
// scenarios in which they originate routes themselves.
// VALIDATES: the routes of Ze are answered without the ones of the neighbor, and a
// neighbor that dropped every route of Ze still proves that its table was read.
// PREVENTS: an empty or unread answer that passes as "holds no route of Ze", and a kept
// route that is not marked stale.
func TestGRRestartStateTables(t *testing.T) {
	const ze = "172.30.0.2"
	const ownFRR = `"10.90.1.0/24":[{"valid":true,"peerId":"(unspec)","path":""}],"10.90.2.0/24":[{"valid":true,"peerId":"(unspec)","path":""}]`
	const ownBIRD = "10.90.1.0/24         blackhole [own 11:30:06.392] * (200)\n10.90.2.0/24         blackhole [own 11:30:06.392] * (200)\n"
	const banner = "BIRD 3.4.1 ready.\nTable master4:\n"
	fromZe := func(stale string) string {
		return `{"routes":{` + ownFRR + `,"10.64.0.0/24":[{` + stale + `"peerId":"172.30.0.2","path":"65001 65004"}]}}`
	}
	birdRoute := "10.64.0.0/24         unicast [ze_peer 11:30:09.919] * (100) [AS65004i]\n\tvia 172.30.0.2 on eth0\n"
	kept := grMarkerTestTable[:1]
	table := func(read func(string, string) (map[netip.Prefix]bool, error), output string, want []netip.Prefix) error {
		held, err := read(output, ze)
		if err != nil {
			return err
		}
		return requireGRMarkerPrefixes("the neighbor holds from ze", held, want)
	}
	for name, err := range map[string]error{
		"FRR keeps":    table(grStateFRRTable, fromZe(""), kept),
		"FRR stale":    requireGRStateFRRStale(fromZe(`"stale":true,`), ze, kept),
		"FRR dropped":  table(grStateFRRTable, `{"routes":{`+ownFRR+`}}`, nil),
		"FRR removes":  table(grStateFRRTable, fromZe(`"removed":true,`), nil),
		"BIRD keeps":   table(grStateBIRDTable, banner+ownBIRD+birdRoute, kept),
		"BIRD dropped": table(grStateBIRDTable, banner+ownBIRD, nil),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"FRR still holds a route", table(grStateFRRTable, fromZe(""), nil), "10.64.0.0/24 is not one of them"},
		{"FRR route that is not stale", requireGRStateFRRStale(fromZe(""), ze, kept), "FRR marks stale: 1 of 1"},
		{"FRR that is removing its own route", table(grStateFRRTable, `{"routes":{`+strings.Replace(ownFRR, `"valid":true`, `"removed":true`, 1)+`}}`, nil), "does not hold 10.90.1.0/24"},
		{"FRR with an empty table", table(grStateFRRTable, `{"routes":{}}`, nil), "does not hold 10.90.1.0/24"},
		{"FRR with a route of a third router", table(grStateFRRTable, strings.Replace(fromZe(""), ze, "172.30.0.9", 1), kept), `from "172.30.0.9"`},
		{"BIRD still holds a route", table(grStateBIRDTable, banner+ownBIRD+birdRoute, nil), "10.64.0.0/24 is not one of them"},
		{"BIRD with no answer", table(grStateBIRDTable, "", nil), "BIRD originates: 2 of 2"},
	})
}

// TestGRRestartStateHold feeds answers of `show bgp update-delay` to the predicate.
// VALIDATES: a hold for the default time and the wanted number of neighbors passes.
// PREVENTS: a Ze that holds nothing back, one that holds for a time somebody wrote, and an
// answer without a key that passes as a hold.
func TestGRRestartStateHold(t *testing.T) {
	const holding = `{"configured":true,"holding":true,"released":false,"reason":"not-released","expected-peers":2,"peers-held":1,"peers-converged":1,"max-delay-seconds":120,"max-delay-default":true,"establish-wait-seconds":0}`
	if err := requireGRStateHold(holding, 2); err != nil {
		t.Errorf("refused: %v", err)
	}
	changed := func(old, replacement string) error {
		return requireGRStateHold(strings.Replace(holding, old, replacement, 1), 2)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"no hold", changed(`"holding":true`, `"holding":false`), "holds nothing back"},
		{"a written bound", changed(`"max-delay-default":true`, `"max-delay-default":false`), "not the default one"},
		{"another default", changed(`"max-delay-seconds":120`, `"max-delay-seconds":360`), "360 seconds, want 120"},
		{"another number of neighbors", changed(`"expected-peers":2`, `"expected-peers":1`), "waits for 1 neighbors, want 2"},
		{"a neighbor that ze does not count", requireGRStateHold(holding, 3), "waits for 2 neighbors, want 3"},
		{"no holding key", changed(`"holding":true,`, ""), "does not say whether it holds"},
		{"no default key", changed(`"max-delay-default":true,`, ""), "whether the bound is the default"},
		{"no bound", changed(`"max-delay-seconds":120,`, ""), "does not say its bound"},
		{"no number of neighbors", changed(`"expected-peers":2,`, ""), "how many neighbors"},
		{"no answer", requireGRStateHold("", 2), "decode the answer"},
	})
}

// TestGRRestartStateReleased feeds answers of `show bgp update-delay` after the wait.
// VALIDATES: a wait that ended because every neighbor was done passes.
// PREVENTS: a green run where the default bound ended the wait, where Ze still waits or
// never waited, and an answer without a key that passes as the end of a wait.
func TestGRRestartStateReleased(t *testing.T) {
	const released = `{"configured":false,"holding":false,"released":true,"reason":"converged","expected-peers":2,"peers-held":2,"peers-converged":2,"max-delay-seconds":120,"max-delay-default":true,"establish-wait-seconds":0}`
	if err := requireGRStateReleased(released); err != nil {
		t.Errorf("refused: %v", err)
	}
	changed := func(old, replacement string) error {
		return requireGRStateReleased(strings.Replace(released, old, replacement, 1))
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"ended by the bound", changed(`"reason":"converged"`, `"reason":"max-delay"`), `ended by "max-delay", want "converged"`},
		{"still holding", changed(`"holding":false,"released":true,"reason":"converged"`, `"holding":true,"released":false,"reason":"not-released"`), "still holds back"},
		{"never waited", changed(`"released":true,"reason":"converged"`, `"released":false,"reason":"not-released"`), "never ended a wait"},
		{"no holding key", changed(`"holding":false,`, ""), "does not say whether it holds"},
		{"no released key", changed(`"released":true,`, ""), "whether its wait ended"},
		{"no reason", changed(`"reason":"converged",`, ""), "why its wait ended"},
		{"no answer", requireGRStateReleased(""), "decode the answer"},
	})
}

// TestGRRestartStateExit feeds the exit status that the supervisor records.
// VALIDATES: the status of a kill and that of a stop pass for their own end alone.
// PREVENTS: a Ze that ends by a crash or a planned restart, judged as the end the checker
// asked for.
func TestGRRestartStateExit(t *testing.T) {
	if err := requireZeExitStatus("137\n", grStateKilledStatus, "a kill"); err != nil {
		t.Errorf("a kill refused: %v", err)
	}
	if err := requireZeExitStatus("0\n", grStateStoppedStatus, "a stop"); err != nil {
		t.Errorf("a stop refused: %v", err)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"a stop that was a kill", requireZeExitStatus("137\n", grStateStoppedStatus, "a stop"), "status 137, want 0, the one of a stop"},
		{"a kill that was a restart", requireZeExitStatus("75\n", grStateKilledStatus, "a kill"), "status 75, want 137"},
		{"no status", requireZeExitStatus("", grStateStoppedStatus, "a stop"), "read the exit status"},
	})
}

// grDeferralTestUpdate announces prefix (RFC 4271 Section 4.3) with one AS_SEQUENCE.
func grDeferralTestUpdate(prefix string, path ...uint32) []byte {
	attributes := []byte{0x40, 1, 1, 0, 0x40, 2, byte(2 + 4*len(path)), 2, byte(len(path))}
	for _, as := range path {
		attributes = binary.BigEndian.AppendUint32(attributes, as)
	}
	attributes = append(attributes, 0x40, 3, 4, 172, 30, 0, 2)
	body := binary.BigEndian.AppendUint16([]byte{0, 0}, uint16(len(attributes)))
	body = append(body, attributes...)
	address := netip.MustParsePrefix(prefix).Addr().As4()
	return speakerMessage(bgpUpdate, append(body, 24, address[0], address[1], address[2]))
}

// TestGRDefaultDeferralWire feeds captures of Ze with two neighbors to the predicates.
// VALIDATES: a capture passes when Ze sends neither neighbor an UPDATE before both sent
// their End-of-RIB, and then each the routes that won. A route sent back to the neighbor
// it came from changes nothing.
// PREVENTS: a green run where Ze sent a route or its End-of-RIB as soon as one neighbor
// was done, where a neighbor saw a route that lost, or where one of them got a part.
func TestGRDefaultDeferralWire(t *testing.T) {
	open := grMarkerTestOpen(0x81, 0x2c, 0, 1, 1, 0)
	frame := func(at float64, neighbor netip.Addr, fromZe bool, payload []byte) grStateTestFrame {
		return grStateTestFrame{at: at, neighbor: neighbor, fromZe: fromZe, payload: payload}
	}
	// FRR is done at 3 seconds and BIRD at 9.
	neighbors := []grStateTestFrame{
		frame(1, grStateTestFRR, true, open), frame(1, grStateTestFRR, false, open), frame(3, grStateTestFRR, false, speakerEOR()),
		frame(7, grStateTestBIRD, true, open), frame(7, grStateTestBIRD, false, open), frame(9, grStateTestBIRD, false, speakerEOR()),
	}
	first := grDeferralTestUpdate("10.91.1.0/24", 65001, 65003)
	fourth := grDeferralTestUpdate("10.91.4.0/24", 65001, 65003)
	second := grDeferralTestUpdate("10.91.2.0/24", 65001, 65002)
	third := grDeferralTestUpdate("10.91.3.0/24", 65001, 65002)
	run := &grDeferralRun{
		grMarkerRun: &grMarkerRun{ze: grMarkerTestZe.String(), helperAddr: grStateTestFRR.String()},
		bird:        grStateTestBIRD.String(),
	}
	both := func(frames ...grStateTestFrame) error {
		t.Helper()
		return run.judgeBoth(grStateTestCapture(t, append(slices.Clone(neighbors), frames...)))
	}
	toFRR := func(at float64, payloads ...[]byte) grStateTestFrame {
		return frame(at, grStateTestFRR, true, slices.Concat(payloads...))
	}
	toBIRD := func(at float64, payloads ...[]byte) grStateTestFrame {
		return frame(at, grStateTestBIRD, true, slices.Concat(payloads...))
	}

	for name, err := range map[string]error{
		"both wait":         both(toFRR(10, first, fourth, speakerEOR()), toBIRD(10, second, third, speakerEOR())),
		"a route goes back": both(toFRR(10, first, fourth, second, speakerEOR()), toBIRD(10, second, third, speakerEOR())),
		"FRR alone":         run.judgeFRRAlone(grStateTestCapture(t, neighbors)),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"a marker while BIRD is away", run.judgeFRRAlone(grStateTestCapture(t, append(slices.Clone(neighbors), toFRR(4, speakerEOR())))), "ze sent FRR an UPDATE"},
		{"a capture without FRR", run.judgeFRRAlone(grStateTestCapture(t, neighbors[3:])), "172.30.0.3 sent ze no UPDATE"},
		{"a marker before BIRD was done", both(toFRR(4, speakerEOR()), toBIRD(10, second, third, speakerEOR())), "ze sent FRR an UPDATE 5s before the End-of-RIB of BIRD"},
		{"a route to BIRD before it was done", both(toBIRD(8, second), toFRR(10, first, fourth, speakerEOR()), toBIRD(10, third, speakerEOR())), "ze sent BIRD an UPDATE 1s before the End-of-RIB of BIRD"},
		{"a route that lost", both(toFRR(10, first, fourth, speakerEOR()), toBIRD(10, grDeferralTestUpdate("10.91.1.0/24", 65001, 65002, 65002, 65002), second, third, speakerEOR())), `10.91.1.0/24 to BIRD with AS_PATH "65001 65002 65002 65002", want ""`},
		{"a part of the choice", both(toFRR(10, first, speakerEOR()), toBIRD(10, second, third, speakerEOR())), "ze sent FRR its End-of-RIB after 1 routes, want 2"},
		{"no marker", both(toFRR(10, first, fourth), toBIRD(10, second, third, speakerEOR())), "ze sent FRR no End-of-RIB after 2 routes"},
		{"a withdrawal", both(toFRR(10, speakerMessage(bgpUpdate, []byte{0, 4, 24, 10, 91, 1, 0, 0})), toBIRD(10, second, third, speakerEOR())), "ze withdrew a route from FRR"},
		{"ze silent toward BIRD", both(toFRR(10, first, fourth, speakerEOR())), "ze sent BIRD no UPDATE"},
	})
}

// TestGRDefaultDeferralTables feeds the final tables of FRR and BIRD to the predicates.
// VALIDATES: each table passes with the routes that Ze chose, beside the neighbor's own
// path of the same prefix.
// PREVENTS: a green run where a neighbor is left without a route, with one that lost, or
// with one that Ze did not have to send it.
func TestGRDefaultDeferralTables(t *testing.T) {
	const frr = `{"routes":{"10.91.1.0/24":[{"peerId":"172.30.0.2","path":"65001 65003"},{"peerId":"(unspec)","path":""}],"10.91.2.0/24":[{"peerId":"(unspec)","path":""}],"10.91.4.0/24":[{"peerId":"172.30.0.2","path":"65001 65003"}]}}`
	const bird = `BIRD 3.4.1 ready.
Table master4:
10.91.2.0/24         blackhole [own 11:30:06.392] * (200)
	preference: 200
	source: static
	Internal route handling values: 0L 1G 0S id 1
                     unicast [ze_peer 11:30:09.919] (100) [AS65002i]
	via 172.30.0.2 on eth0
	bgp_path: 65001 65002
	Internal route handling values: 0L 2G 0S id 2
10.91.3.0/24         unicast [ze_peer 11:30:09.919] * (100) [AS65002i]
	via 172.30.0.2 on eth0
	bgp_path: 65001 65002
	Internal route handling values: 0L 2G 0S id 3
`
	table := func(neighbor *grDeferralNeighbor, read func(string, string) (map[netip.Prefix]string, error), output string) error {
		held, err := read(output, "172.30.0.2")
		if err != nil {
			return err
		}
		return requireGRDeferralTable(neighbor, held)
	}
	if err := table(&grDeferralFRR, grDeferralFRRTable, frr); err != nil {
		t.Errorf("FRR refused: %v", err)
	}
	if err := table(&grDeferralBIRD, grDeferralBIRDTable, bird); err != nil {
		t.Errorf("BIRD refused: %v", err)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"FRR with no answer", table(&grDeferralFRR, grDeferralFRRTable, ""), "decode the table of FRR"},
		{"FRR with no table", table(&grDeferralFRR, grDeferralFRRTable, `{}`), "no route table"},
		{"FRR with no route of ze", table(&grDeferralFRR, grDeferralFRRTable, `{"routes":{}}`), "FRR does not hold"},
		{"FRR with a route too many", table(&grDeferralFRR, grDeferralFRRTable, strings.Replace(frr, `"10.91.2.0/24":[{"peerId":"(unspec)"`, `"10.91.2.0/24":[{"peerId":"172.30.0.2"`, 1)), "10.91.2.0/24 from ze, which is not the choice"},
		{"BIRD with no answer", table(&grDeferralBIRD, grDeferralBIRDTable, ""), "BIRD does not hold"},
		{"BIRD with a route that lost", table(&grDeferralBIRD, grDeferralBIRDTable, strings.Replace(bird, "bgp_path: 65001 65002", "bgp_path: 65001 65003", 1)), `10.91.2.0/24 from ze with AS_PATH "65001 65003", want "65001 65002"`},
	})
}

// TestGRRestartStatePrepare prepares the five scenarios.
// VALIDATES: Ze runs under the supervisor in each, its first OPEN is captured where the
// scenario judges it, and BIRD can be started again with -R.
// PREVENTS: a restart of the container, which would end the kernel routes, and a BIRD that
// starts cold beside a restarting Ze, which would wait for nobody.
func TestGRRestartStatePrepare(t *testing.T) {
	for scenario, neighbor := range map[string]string{
		scenarioGRStatePlannedFRR: "3", scenarioGRStatePlannedBIRD: "4", scenarioGRStateCrashFRR: "3", scenarioGRStateCrashBIRD: "4",
		scenarioGRDefaultDeferral: "",
	} {
		peers, err := prepareRegisteredPeers([]interoplab.PeerConfig{
			{Name: "ze", Command: []string{"start", zeMountedConfig}}, {Name: peerFRR}, {Name: peerBIRD},
		}, t.TempDir(), scenario)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"--", "/bin/sh", "-c", grMarkerSupervisor}; !slices.Equal(peers[0].Command, want) {
			t.Errorf("%s: command %q, want the supervisor", scenario, peers[0].Command)
		}
		captured := neighbor != "" && strings.Contains(peers[0].Prestart, "(ip[15] = "+neighbor+" or ip[19] = "+neighbor+")")
		if captured != (neighbor != "") {
			t.Errorf("%s: the prestart does not capture the neighbor:\n%s", scenario, peers[0].Prestart)
		}
		recovers := strings.Contains(strings.Join(peers[2].Command, " "), "exec bird -f -R -c "+grRetentionBIRDRunningConfig)
		if recovers != (scenario == scenarioGRStatePlannedBIRD) {
			t.Errorf("%s: the command of BIRD is %q", scenario, peers[2].Command)
		}
		if _, err := prepareRegisteredPeers([]interoplab.PeerConfig{{Name: peerFRR}, {Name: peerBIRD}}, t.TempDir(), scenario); err == nil {
			t.Errorf("%s: a scenario with no Ze was prepared", scenario)
		}
	}
	if _, err := prepareRegisteredPeers([]interoplab.PeerConfig{{Name: "ze"}}, t.TempDir(), scenarioGRStatePlannedBIRD); err == nil {
		t.Error("a scenario with no BIRD was prepared")
	}
}

// TestGRRestartStateScenarioFiles reads the committed files of the scenarios.
// VALIDATES: the source of each scenario connects to Ze, and the FRR that restarts beside
// Ze is started with -K.
// PREVENTS: a source that Ze does not wait for, and an FRR that waits for nobody.
func TestGRRestartStateScenarioFiles(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios")
	for _, scenario := range []string{scenarioGRStatePlannedFRR, scenarioGRStatePlannedBIRD, scenarioGRStateCrashFRR, scenarioGRStateCrashBIRD} {
		arguments, err := readArguments(filepath.Join(root, scenario), speakerArgsFile)
		if err != nil {
			t.Fatal(err)
		}
		options, err := parseSpeakerOptions(arguments)
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		if options.test != grMarkerSourceOracle {
			t.Errorf("%s: the speaker runs %q", scenario, options.test)
		}
		if options.peerAddress() != "172.30.0.2" {
			t.Errorf("%s: the source connects to %s, want Ze", scenario, options.peerAddress())
		}
	}
	daemons, err := os.ReadFile(filepath.Join(root, scenarioGRStatePlannedFRR, "daemons"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(daemons), "\nbgpd_options=\"-K\"\n") {
		t.Errorf("%s starts bgpd without -K:\n%s", scenarioGRStatePlannedFRR, daemons)
	}
}
