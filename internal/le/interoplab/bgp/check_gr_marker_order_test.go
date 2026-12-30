// Design: docs/architecture/testing/interop.md -- unit tests for the restart marker scenarios.
// Related: check_gr_marker_order_predicate.go -- the predicates these tests feed good and bad observations.
// Related: prepare_gr_marker_order.go -- the preparation verified here.
// Related: speaker_gr_marker.go -- the frames of the source, used here as the frames of Ze.
package bgp

import (
	"bytes"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/le/interoplab"
)

var (
	grMarkerTestZe     = netip.MustParseAddr("172.30.0.2")
	grMarkerTestHelper = netip.MustParseAddr("172.30.0.3")
	grMarkerTestTable  = []netip.Prefix{grMarkerPrefix(0), grMarkerPrefix(1), grMarkerPrefix(300)}
)

const grMarkerTestAS = 65001

// grMarkerTestRefusal is one bad observation, the error it gave, and why it is refused.
type grMarkerTestRefusal struct {
	name   string
	err    error
	reason string
}

func requireGRMarkerRefusals(t *testing.T, cases []grMarkerTestRefusal) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(tc.err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", tc.err, tc.reason)
			}
		})
	}
}

// grMarkerTestOpen is an OPEN with code 64: flags octet, then the family octets.
func grMarkerTestOpen(value ...byte) []byte {
	capabilities := append([]byte{1, 4, 0, 1, 0, 1, 64, byte(len(value))}, value...)
	body := []byte{4, 0xfd, 0xe9, 0, 90, 172, 30, 0, 2, byte(len(capabilities) + 2), 2, byte(len(capabilities))}
	return speakerMessage(bgpOpen, append(body, capabilities...))
}

func grMarkerTestAnnounce(prefixes ...netip.Prefix) []byte {
	var frames bytes.Buffer
	for _, prefix := range prefixes {
		frames.Write(grMarkerUpdate(grMarkerTestZe, grMarkerTestAS, prefix))
	}
	return frames.Bytes()
}

// grMarkerTestCapture is a capture of the connections of Ze with the helper. Each one
// is a list of payloads, one packet each. The first port of Ze is 40000.
func grMarkerTestCapture(t *testing.T, connections ...[][]byte) []byte {
	t.Helper()
	var capture bytes.Buffer
	if err := pcap.WriteFileHeader(&capture, 65535, pcap.LinkTypeRaw); err != nil {
		t.Fatal(err)
	}
	framer := pcap.NewFramer()
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	write := func(flow pcap.Flow, payload []byte) {
		at = at.Add(time.Millisecond)
		if err := framer.WriteMessage(&capture, at, flow, payload, len(payload)); err != nil {
			t.Fatal(err)
		}
	}
	for index, payloads := range connections {
		flow := pcap.Flow{SourceAddr: grMarkerTestZe, TargetAddr: grMarkerTestHelper, SourcePort: uint16(40000 + index), TargetPort: 179}
		// What the helper sends must not count as sent by Ze.
		write(flow.Reverse(), speakerEOR())
		for _, payload := range payloads {
			write(flow, payload)
		}
	}
	return capture.Bytes()
}

// grMarkerTestJudge judges one capture as the checker does.
func grMarkerTestJudge(t *testing.T, open grMarkerRestartFlags, later []netip.Prefix, connections ...[][]byte) error {
	t.Helper()
	decoded, err := decodeGRMarkerWire(grMarkerTestCapture(t, connections...), grMarkerTestZe, grMarkerTestHelper)
	if err != nil {
		return err
	}
	session, err := grMarkerSession(decoded)
	if err != nil {
		return err
	}
	if err := requireGRMarkerOpen(session, open); err != nil {
		return err
	}
	return requireGRMarkerOrder(session, grMarkerTestTable, later)
}

// TestGRMarkerOrderWire feeds captures of Ze and a helper to the predicates.
// VALIDATES: a capture passes with one session whose OPEN has the wanted bits, whole
// table, one End-of-RIB and then only the prefixes that came later. A message that
// spans two packets, and a connection that lost a collision, change nothing.
// PREVENTS: a green run where the marker overtook a route, came twice or not at all,
// where Ze withdrew the dropped prefix itself, where it sent a NOTIFICATION, or where a
// bit of the OPEN was not read.
func TestGRMarkerOrderWire(t *testing.T) {
	cold := grMarkerRestartFlags{}
	restarted := grMarkerRestartFlags{restarted: true, forwarding: true}
	coldOpen := grMarkerTestOpen(0x01, 0x2c, 0, 1, 1, 0)
	restartOpen := grMarkerTestOpen(0x81, 0x2c, 0, 1, 1, 0x80)
	table := grMarkerTestAnnounce(grMarkerTestTable...)
	fence := grMarkerTestAnnounce(grMarkerFence)
	later := []netip.Prefix{grMarkerFence}
	notification := speakerMessage(bgpNotification, []byte{6, 4})
	withdrawal := speakerMessage(bgpUpdate, []byte{0, 4, 24, 10, 64, 2, 0, 0})
	loser := [][]byte{coldOpen, speakerMessage(bgpNotification, []byte{6, 7})}

	for name, err := range map[string]error{
		"first start": grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, speakerKeepalive(), table, speakerEOR(), speakerKeepalive()}),
		"restart":     grMarkerTestJudge(t, restarted, later, [][]byte{restartOpen, speakerKeepalive(), table, speakerEOR(), fence}),
		"split":       grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table[:100], table[100:], speakerEOR()}),
		"collision":   grMarkerTestJudge(t, cold, nil, loser, [][]byte{coldOpen, table, speakerEOR()}),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}

	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"marker before the last route", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, grMarkerTestAnnounce(grMarkerTestTable[:2]...), speakerEOR(), grMarkerTestAnnounce(grMarkerTestTable[2])}), "1 of 3 prefixes are missing, 10.65.44.0/24"},
		{"marker before every route", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, speakerEOR(), table}), "3 of 3 prefixes are missing"},
		{"no marker", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table}), "no End-of-RIB"},
		{"two markers", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table, speakerEOR(), speakerEOR()}), "second End-of-RIB"},
		{"a route again after the marker", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table, speakerEOR(), grMarkerTestAnnounce(grMarkerTestTable[0])}), "after its End-of-RIB: 1 prefixes, want 0"},
		{"no fence", grMarkerTestJudge(t, restarted, later, [][]byte{restartOpen, table, speakerEOR()}), "after its End-of-RIB: 1 of 1 prefixes are missing"},
		{"a prefix that is not of the source", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table, fence, speakerEOR()}), "10.80.0.0/24 is not one of them"},
		{"a withdrawal of ze", grMarkerTestJudge(t, restarted, nil, [][]byte{restartOpen, table, withdrawal, speakerEOR()}), "a withdrawal: 180a4002"},
		{"a notification", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table, speakerEOR(), notification}), "NOTIFICATION 0604"},
		{"two sessions", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table, speakerEOR()}, [][]byte{coldOpen, table, speakerEOR()}), "two connections"},
		{"no session", grMarkerTestJudge(t, cold, nil, loser), "no UPDATE on any of 1 connections"},
		{"no connection", grMarkerTestJudge(t, cold, nil), "no UPDATE on any of 0 connections"},
		{"a message that is not whole", grMarkerTestJudge(t, cold, nil, [][]byte{coldOpen, table, speakerEOR()[:20]}), "inside a BGP message"},
		{"R clear after the restart", grMarkerTestJudge(t, restarted, nil, [][]byte{grMarkerTestOpen(0x01, 0x2c, 0, 1, 1, 0x80), table, speakerEOR()}), "Restart State bit false, want true"},
		{"F clear after the restart", grMarkerTestJudge(t, restarted, nil, [][]byte{grMarkerTestOpen(0x81, 0x2c, 0, 1, 1, 0), table, speakerEOR()}), "Forwarding State bit false for IPv4 unicast, want true"},
		{"R set at the first start", grMarkerTestJudge(t, cold, nil, [][]byte{grMarkerTestOpen(0x81, 0x2c, 0, 1, 1, 0), table, speakerEOR()}), "Restart State bit true, want false"},
		{"F set for another family alone", grMarkerTestJudge(t, restarted, nil, [][]byte{grMarkerTestOpen(0x81, 0x2c, 0, 2, 1, 0x80), table, speakerEOR()}), "does not list IPv4 unicast"},
		{"no code 64", grMarkerTestJudge(t, cold, nil, [][]byte{speakerMessage(bgpOpen, []byte{4, 0xfd, 0xe9, 0, 90, 172, 30, 0, 2, 0}), table, speakerEOR()}), "no Graceful Restart capability"},
	})
}

// TestGRMarkerOrderWireRefusesLostPackets removes one packet from a capture that passes.
// VALIDATES: a capture with a hole is refused.
// PREVENTS: a lost packet that held a second End-of-RIB or a withdrawal, read as proof
// that Ze sent none.
func TestGRMarkerOrderWireRefusesLostPackets(t *testing.T) {
	flow := pcap.Flow{SourceAddr: grMarkerTestZe, TargetAddr: grMarkerTestHelper, SourcePort: 40000, TargetPort: 179}
	var capture, lost bytes.Buffer
	if err := pcap.WriteFileHeader(&capture, 65535, pcap.LinkTypeRaw); err != nil {
		t.Fatal(err)
	}
	framer := pcap.NewFramer()
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	for index, payload := range [][]byte{grMarkerTestOpen(0x01, 0x2c, 0, 1, 1, 0), speakerEOR(), speakerKeepalive()} {
		target := &capture
		if index == 1 {
			target = &lost
		}
		if err := framer.WriteMessage(target, at, flow, payload, len(payload)); err != nil {
			t.Fatal(err)
		}
	}
	_, err := decodeGRMarkerWire(capture.Bytes(), grMarkerTestZe, grMarkerTestHelper)
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{{"a hole", err, "incomplete capture"}})
}

// TestGRMarkerSinkRecord feeds records of the sink to the predicate.
// VALIDATES: a record passes with the table, one withdrawal of the dropped prefix, and
// the AS_PATH through the helper and Ze on every route.
// PREVENTS: a green run where the helper withdrew a prefix that the source still
// announces, even for a moment, where the dropped prefix never left, or where a route
// did not come through Ze.
func TestGRMarkerSinkRecord(t *testing.T) {
	const path = "65002 65001 65004"
	announce := func(prefix netip.Prefix) string { return "announce " + prefix.String() + " " + path + "\n" }
	withdraw := func(prefix netip.Prefix) string { return "withdraw " + prefix.String() + "\n" }
	kept, dropped := grMarkerTestTable[:2], grMarkerTestTable[2:]
	full := "established\n" + announce(kept[0]) + announce(kept[1]) + announce(dropped[0]) + "end-of-rib\n"

	if err := requireGRMarkerSink(full, grMarkerTestTable, nil); err != nil {
		t.Errorf("the first table refused: %v", err)
	}
	if err := requireGRMarkerSink(full+announce(kept[0])+withdraw(dropped[0]), kept, dropped); err != nil {
		t.Errorf("the table after the restart refused: %v", err)
	}

	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"a live prefix withdrawn and back", requireGRMarkerSink(full+withdraw(kept[0])+withdraw(dropped[0])+announce(kept[0]), kept, dropped), "withdrew 10.64.0.0/24, which the source still announces"},
		{"a withdrawal while ze is down", requireGRMarkerSink(full+withdraw(dropped[0]), grMarkerTestTable, nil), "which the source still announces"},
		{"the dropped prefix still held", requireGRMarkerSink(full, kept, dropped), "the sink read withdrawals: 1 of 1 prefixes are missing"},
		{"the dropped prefix back", requireGRMarkerSink(full+withdraw(dropped[0])+announce(dropped[0]), kept, dropped), "10.65.44.0/24 is not one of them"},
		{"withdrawn twice", requireGRMarkerSink(full+withdraw(dropped[0])+withdraw(dropped[0]), kept, dropped), "twice"},
		{"withdrawn and never announced", requireGRMarkerSink("established\n"+withdraw(dropped[0]), nil, dropped), "did not hold"},
		{"a route that did not pass ze", requireGRMarkerSink(strings.Replace(full, path, "65002 65004", 1), grMarkerTestTable, nil), `AS_PATH "65002 65004"`},
		{"a part of the table", requireGRMarkerSink("established\n"+announce(kept[0]), grMarkerTestTable, nil), "2 of 3 prefixes are missing"},
		{"no session", requireGRMarkerSink("", nil, nil), "no session"},
		{"half a line", requireGRMarkerSink(strings.TrimSuffix(full, "\n"), grMarkerTestTable, nil), "not complete"},
		{"another line", requireGRMarkerSink("established\nrefresh 10.64.0.0/24\n", nil, nil), `recorded "refresh`},
	})
}

// TestGRMarkerDaemonAnswers feeds what Ze, its kernel, FRR and BIRD print to the
// predicates.
// VALIDATES: each answer passes only when it says what its assertion claims.
// PREVENTS: a crash of Ze that passes as a planned restart, a kernel or a helper that
// lost a route, a route of another neighbor that passes as one of Ze, a helper that
// still holds the routes but does not retain them, and an empty answer that passes as a
// state.
func TestGRMarkerDaemonAnswers(t *testing.T) {
	const kernel = "10.64.0.0/24 via 172.30.0.10 dev eth0 metric 20 \n10.64.1.0/24 via 172.30.0.10 dev eth0 metric 20 \n10.65.44.0/24 via 172.30.0.10 dev eth0 metric 20 \n172.30.0.10 dev eth0 scope link \n"
	const frr = `{"vrfName":"default","routes":{"10.64.0.0/24":[{"valid":true,"peerId":"172.30.0.2"}],"10.64.1.0/24":[{"peerId":"172.30.0.2"}]}}`
	const bird = "BIRD 3.4.1 ready.\nTable master4:\n10.64.0.0/24         unicast [ze_peer 17:15:20.935] * (100) [AS65004i]\n\tvia 172.30.0.10 on eth0\n10.64.1.0/24         unicast [ze_peer 17:15:20.935] * (100) [AS65004i]\n\tvia 172.30.0.10 on eth0\n"
	table := func(read func(string, string) (map[netip.Prefix]bool, error), output string) error {
		held, err := read(output, "172.30.0.2")
		if err != nil {
			return err
		}
		return requireGRMarkerPrefixes("the helper holds from ze", held, grMarkerTestTable[:2])
	}

	const birdUp = "BIRD 3.4.1 ready.\nze_peer    BGP        ---        up     17:15:20.935  Established\n  BGP state:          Established\n    Neighbor AS:      65001\n"
	const birdRetains = "BIRD 3.4.1 ready.\nze_peer    BGP        ---        start  17:16:20.935  Connect\n  BGP state:          Connect\n    Neighbor graceful restart active\n    Restart timer:    270.000/300\n"
	frrStale := strings.ReplaceAll(frr, `"peerId"`, `"stale":true,"peerId"`)
	stale := func(output string) error {
		return requireGRMarkerFRRStale(output, "172.30.0.2", grMarkerTestTable[:2])
	}

	for name, err := range map[string]error{
		"FRR retains":       stale(frrStale),
		"BIRD retains":      requireGRMarkerBIRDActive(birdRetains, "", nil),
		"FRR stale table":   table(grMarkerFRRTable, frrStale),
		"planned restart":   requireGRMarkerStopped("75\n"),
		"kernel":            requireGRMarkerKernel(kernel, grMarkerTestTable),
		"FRR table":         table(grMarkerFRRTable, frr),
		"BIRD table":        table(grMarkerBIRDTable, bird),
		"selected":          requireGRMarkerSelected(`{"count":3000,"pipe":[{"op":"count"}]}`, 3000),
		"session is up":     requireGRMarkerState("Established", true),
		"session is not up": requireGRMarkerState("Active", false),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}

	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"a stop", requireGRMarkerStopped("0\n"), "status 0, want 75"},
		{"a kill", requireGRMarkerStopped("137\n"), "status 137"},
		{"no status", requireGRMarkerStopped(""), "read the exit status"},
		{"a kernel without one route", requireGRMarkerKernel(strings.Replace(kernel, "10.64.1.0/24", "10.99.1.0/24", 1), grMarkerTestTable), "10.64.1.0/24 the first"},
		{"an empty kernel", requireGRMarkerKernel("", grMarkerTestTable), "3 of 3"},
		{"FRR without one route", table(grMarkerFRRTable, `{"routes":{"10.64.0.0/24":[{"peerId":"172.30.0.2"}]}}`), "1 of 2"},
		{"FRR that is removing one route", table(grMarkerFRRTable, strings.Replace(frr, `"valid":true`, `"removed":true`, 1)), "1 of 2 prefixes are missing, 10.64.0.0/24"},
		{"FRR that is removing a route of another neighbor", table(grMarkerFRRTable, strings.Replace(frr, `"valid":true,"peerId":"172.30.0.2"`, `"removed":true,"peerId":"172.30.0.11"`, 1)), `from "172.30.0.11"`},
		{"FRR with no route", table(grMarkerFRRTable, `{"routes":{}}`), "2 of 2"},
		{"FRR with a route of another neighbor", table(grMarkerFRRTable, strings.Replace(frr, "172.30.0.2", "172.30.0.11", 1)), `from "172.30.0.11"`},
		{"FRR with a second path", table(grMarkerFRRTable, `{"routes":{"10.64.0.0/24":[{"peerId":"172.30.0.2"},{"peerId":"172.30.0.11"}]}}`), "2 paths"},
		{"FRR with no table", table(grMarkerFRRTable, `{}`), "no route table"},
		{"FRR with no stale route", stale(frr), "FRR marks stale: 2 of 2 prefixes are missing"},
		{"FRR with one route that is not stale", stale(strings.Replace(frrStale, `"stale":true,`, "", 1)), "FRR marks stale: 1 of 2"},
		{"FRR that lost a stale route", stale(`{"routes":{"10.64.0.0/24":[{"stale":true,"peerId":"172.30.0.2"}]}}`), "FRR marks stale: 1 of 2"},
		{"FRR with a stale route of another neighbor", stale(strings.Replace(frrStale, "172.30.0.2", "172.30.0.11", 1)), `from "172.30.0.11"`},
		{"BIRD with a session that is up", requireGRMarkerBIRDActive(birdUp, "", nil), "does not say"},
		{"BIRD that waits without a retention", requireGRMarkerBIRDActive(strings.Replace(birdRetains, "    Neighbor graceful restart active\n", "", 1), "", nil), "does not say"},
		{"BIRD with no protocol answer", requireGRMarkerBIRDActive("", "", nil), "does not say"},
		{"BIRD without one route", table(grMarkerBIRDTable, strings.Replace(bird, "10.64.1.0/24 ", "", 1)), "1 of 2"},
		{"BIRD with a route of another protocol", table(grMarkerBIRDTable, strings.Replace(bird, "[ze_peer", "[sink", 1)), "another protocol"},
		{"BIRD with no answer", table(grMarkerBIRDTable, ""), "2 of 2"},
		{"a part selected", requireGRMarkerSelected(`{"count":2999}`, 3000), "selected 2999 routes"},
		{"no count", requireGRMarkerSelected(`{}`, 0), "no count"},
		{"a session that is still up", requireGRMarkerState("Established", false), "want Established false"},
		{"a session that is not up yet", requireGRMarkerState("Connect", true), "want Established true"},
	})
}

// TestGRMarkerOrderPrepare prepares Ze for both scenarios.
// VALIDATES: the first capture listens before Ze starts and sees the helper of the
// scenario. Ze runs under a supervisor from a file it can write beside.
// PREVENTS: a first OPEN outside the capture, and a restart of the container, which
// would end the network namespace with the routes of the kernel in it.
func TestGRMarkerOrderPrepare(t *testing.T) {
	for scenario, octet := range map[string]string{scenarioGRMarkerOrderFRR: "3", scenarioGRMarkerOrderBIRD: "4"} {
		peers, err := prepareRegisteredPeers([]interoplab.PeerConfig{
			{Name: "ze", Arguments: []string{"--sysctl", "net.ipv6.conf.all.disable_ipv6=0"}, Command: []string{"start", zeMountedConfig}},
			{Name: peerSpeaker},
		}, t.TempDir(), scenario)
		if err != nil {
			t.Fatal(err)
		}
		ze := peers[0]
		if want := []string{"--sysctl", "net.ipv6.conf.all.disable_ipv6=0", dockerEntrypointFlag, "tini"}; !slices.Equal(ze.Arguments, want) {
			t.Errorf("%s: arguments %q, want %q", scenario, ze.Arguments, want)
		}
		if want := []string{"--", "/bin/sh", "-c", grMarkerSupervisor}; !slices.Equal(ze.Command, want) {
			t.Errorf("%s: command %q, want the supervisor", scenario, ze.Command)
		}
		for _, part := range []string{
			"cp /etc/ze/bgp.conf /run/ze/ze.conf\n",
			"(ip[15] = " + octet + " or ip[19] = " + octet + ")",
			"-w /tmp/gr-marker-first.pcap",
			"until grep -q '^tcpdump: listening on eth0,'",
		} {
			if !strings.Contains(ze.Prestart, part) {
				t.Errorf("%s: the prestart holds no %q:\n%s", scenario, part, ze.Prestart)
			}
		}
		if _, err := prepareRegisteredPeers([]interoplab.PeerConfig{{Name: peerFRR}}, t.TempDir(), scenario); err == nil {
			t.Errorf("%s: a scenario with no Ze was prepared", scenario)
		}
	}
}

// TestGRMarkerOrderScenarioFiles reads the committed speaker arguments.
// VALIDATES: each scenario starts the source against Ze and the sink against its helper,
// with the record where the checker reads it.
// PREVENTS: a sink that connects to Ze, whose record would say nothing of the helper.
func TestGRMarkerOrderScenarioFiles(t *testing.T) {
	for scenario, helper := range map[string]string{scenarioGRMarkerOrderFRR: "172.30.0.3", scenarioGRMarkerOrderBIRD: "172.30.0.4"} {
		directory := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", scenario)
		read := func(file string) speakerOptions {
			arguments, err := readArguments(directory, file)
			if err != nil {
				t.Fatal(err)
			}
			options, err := parseSpeakerOptions(arguments)
			if err != nil {
				t.Fatalf("%s %s: %v", scenario, file, err)
			}
			return options
		}
		source, sink := read(speakerArgsFile), read(speaker2ArgsFile)
		if source.test != grMarkerSourceOracle {
			t.Errorf("%s: the first speaker runs %q", scenario, source.test)
		}
		if source.peerAddress() != "172.30.0.2" {
			t.Errorf("%s: the source connects to %s, want Ze", scenario, source.peerAddress())
		}
		if sink.test != grMarkerSinkOracle {
			t.Errorf("%s: the second speaker runs %q", scenario, sink.test)
		}
		if sink.peerAddress() != helper {
			t.Errorf("%s: the sink connects to %s, want the helper %s", scenario, sink.peerAddress(), helper)
		}
		if sink.result != grMarkerSinkRecord {
			t.Errorf("%s: the sink records in %q, want %q", scenario, sink.result, grMarkerSinkRecord)
		}
	}
}
