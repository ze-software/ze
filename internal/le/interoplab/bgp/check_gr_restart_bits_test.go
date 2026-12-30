// Design: docs/architecture/testing/interop.md -- unit tests for the scenarios on the Forwarding State bit of a restarted Ze.
// Related: check_gr_restart_bits_predicate.go -- the predicates these tests feed good and bad observations.
// Related: check_gr_restart_bits.go -- the assertions whose number is checked here.
// Related: prepare_gr_restart_bits.go -- the preparation verified here.
// Related: check_gr_restart_state_test.go -- the timed captures these tests share.
package bgp

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// grBitsTestOpen is an OPEN with the capabilities 64 and 71. A nil value leaves its
// capability out.
func grBitsTestOpen(short, long []byte) []byte {
	capabilities := []byte{1, 4, 0, 1, 0, 1}
	if short != nil {
		capabilities = append(capabilities, 64, byte(len(short)))
		capabilities = append(capabilities, short...)
	}
	if long != nil {
		capabilities = append(capabilities, 71, byte(len(long)))
		capabilities = append(capabilities, long...)
	}
	body := []byte{4, 0xfd, 0xe9, 0, 90, 172, 30, 0, 2, byte(len(capabilities) + 2), 2, byte(len(capabilities))}
	return speakerMessage(bgpOpen, append(body, capabilities...))
}

// grBitsTestLong is one family of code 71, with a stale time of 3600 seconds.
func grBitsTestLong(afi, safi, flags byte) []byte { return []byte{0, afi, safi, flags, 0, 0x0e, 0x10} }

// TestGRRestartBitsOpen feeds OPENs of Ze to the judge.
// VALIDATES: an OPEN passes with the wanted Restart State bit, Restart Time, families and
// Forwarding State bits, also when code 64 lists no family.
// PREVENTS: a green run where FlowSpec or EVPN claims to be kept, where the capabilities
// 64 and 71 disagree, where a family is missing, or where a capability was not read.
func TestGRRestartBitsOpen(t *testing.T) {
	long := slices.Concat(grBitsTestLong(1, 1, 0x80), grBitsTestLong(1, 133, 0), grBitsTestLong(25, 70, 0))
	short := []byte{0x80, 0, 0, 1, 1, 0x80, 0, 1, 133, 0, 0, 25, 70, 0}
	preserved := map[grBitsFamily]bool{grBitsIPv4: true, grBitsFlowSpec: false, grBitsEVPN: false}
	both := grBitsBoth(true, 0, preserved)
	alone := grBitsOpen{restarted: true, short: map[grBitsFamily]bool{}, long: preserved}
	judge := func(want grBitsOpen, frame []byte) error {
		messages, err := grMarkerMessages(frame)
		if err != nil {
			t.Fatal(err)
		}
		return requireGRBitsOpen(&grStateSession{ze: []grStateMessage{{grMarkerMessage: messages[0]}}}, want)
	}
	changed := func(value []byte, index int, octet byte) []byte {
		value = slices.Clone(value)
		value[index] = octet
		return value
	}
	for name, err := range map[string]error{
		"both capabilities":           judge(both, grBitsTestOpen(short, long)),
		"code 64 without a family":    judge(alone, grBitsTestOpen([]byte{0x80, 0}, long)),
		"another order of families":   judge(alone, grBitsTestOpen([]byte{0x80, 0}, slices.Concat(long[14:], long[:14]))),
		"a Restart Time of 300":       judge(grBitsBoth(false, 300, map[grBitsFamily]bool{grBitsIPv4: true}), grBitsTestOpen([]byte{0x01, 0x2c, 0, 1, 1, 0x80}, long[:7])),
		"a flag that is not F is set": judge(both, grBitsTestOpen(changed(short, 9, 0x40), long)),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"R clear", judge(both, grBitsTestOpen(changed(short, 0, 0), long)), "Restart State bit false, want true"},
		{"another Restart Time", judge(both, grBitsTestOpen(changed(short, 1, 120), long)), "Restart Time of 120 seconds, want 0"},
		{"F clear in code 64", judge(both, grBitsTestOpen(changed(short, 5, 0), long)), "code 64 of ze"},
		{"F clear in code 71", judge(both, grBitsTestOpen(short, changed(long, 3, 0))), "code 71 of ze"},
		{"F set for FlowSpec in code 64", judge(both, grBitsTestOpen(changed(short, 9, 0x80), long)), "code 64 of ze"},
		{"F set for EVPN in code 71", judge(both, grBitsTestOpen(short, changed(long, 17, 0x80))), "code 71 of ze"},
		{"a family missing in code 71", judge(both, grBitsTestOpen(short, long[:14])), "code 71 of ze"},
		{"a family in code 64 of long-lived alone", judge(alone, grBitsTestOpen(short, long)), "code 64 of ze"},
		{"a family twice", judge(both, grBitsTestOpen(short, slices.Concat(long, long[:7]))), "listed twice"},
		{"no code 64", judge(both, grBitsTestOpen(nil, long)), "no code 64"},
		{"no code 71", judge(both, grBitsTestOpen(short, nil)), "no code 71"},
	})
	if _, err := grBitsTuples(long[:9], grBitsLongTuple); err == nil {
		t.Error("a family that is cut short was accepted")
	}
}

// grBitsTestRefresh is a ROUTE-REFRESH for one family.
func grBitsTestRefresh(subtype, safi byte) []byte {
	return speakerMessage(bgpRouteRefresh, []byte{0, 1, subtype, safi})
}

// TestGRRestartBitsRefresh feeds captures of a neighbor that asks for a refresh to the
// judge.
// VALIDATES: a capture passes when Ze sends the table and its End-of-RIB, then BoRR, the
// table and EoRR, also when it sends BoRR again before the first route of the answer.
// PREVENTS: a green run where Ze answers before its End-of-RIB, leaves the answer or a
// part of it out, answers twice, or where nobody asked in time.
func TestGRRestartBitsRefresh(t *testing.T) {
	open := grMarkerTestOpen(0x80, 0, 0, 1, 1, 0)
	table := grMarkerTestAnnounce(grMarkerTestTable...)
	part := grMarkerTestAnnounce(grMarkerTestTable[:2]...)
	request, begin, end := grBitsTestRefresh(0, 1), grBitsTestRefresh(1, 1), grBitsTestRefresh(2, 1)
	withdrawal := speakerMessage(bgpUpdate, []byte{0, 4, 24, 10, 64, 0, 0, 0})
	run := &grStateRun{grMarkerRun: &grMarkerRun{ze: grMarkerTestZe.String(), helperAddr: grStateTestFRR.String()}}
	// asked is when the neighbor sends ask. Ze starts to send at 10 seconds.
	judgeAsked := func(judge func(*grStateSession) error, asked float64, ask []byte, sent ...[]byte) error {
		t.Helper()
		frames := []grStateTestFrame{
			{at: 1, neighbor: grStateTestFRR, fromZe: true, payload: open},
			{at: 1, neighbor: grStateTestFRR, payload: open},
			{at: 2, neighbor: grStateTestFRR, payload: speakerEOR()},
		}
		answer := make([]grStateTestFrame, 0, len(sent))
		for index, payload := range sent {
			answer = append(answer, grStateTestFrame{at: 10 + float64(index), neighbor: grStateTestFRR, fromZe: true, payload: payload})
		}
		question := grStateTestFrame{at: asked, neighbor: grStateTestFRR, payload: ask}
		if asked < 10 {
			frames = append(append(frames, question), answer...)
		} else {
			frames = append(append(frames, answer...), question)
		}
		return run.judgeSession(grStateTestCapture(t, frames), judge)
	}
	refresh := func(session *grStateSession) error { return requireGRBitsRefresh(session, grMarkerTestTable) }
	judge := func(sent ...[]byte) error { return judgeAsked(refresh, 5, request, sent...) }
	eor := speakerEOR()

	for name, err := range map[string]error{
		"the answer follows":          judge(table, eor, begin, table, end),
		"a KEEPALIVE in between":      judge(table, eor, speakerKeepalive(), begin, table, speakerKeepalive(), end),
		"two BoRR before the answer":  judge(table, eor, begin, begin, table, end),
		"a KEEPALIVE between the two": judge(table, eor, begin, speakerKeepalive(), begin, table, end),
		"asked, and ze silent":        judgeAsked(requireGRBitsAsked, 5, request),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"BoRR before the End-of-RIB", judge(begin, table, end, eor), "before its End-of-RIB"},
		{"EoRR before the End-of-RIB", judge(table, end, eor), "before its End-of-RIB"},
		{"a part of the table first", judge(part, eor, begin, table, end), "ze announced before its End-of-RIB: 1 of 3"},
		{"a part of the table in the answer", judge(table, eor, begin, part, end), "between BoRR and EoRR: 1 of 3"},
		{"no answer", judge(table, eor), "no BoRR after its End-of-RIB"},
		{"no EoRR", judge(table, eor, begin, table), "no EoRR after 3 prefixes"},
		{"EoRR alone", judge(table, eor, end), "no BoRR before it"},
		{"the table without BoRR", judge(table, eor, table), "between its End-of-RIB and its BoRR"},
		{"two answers", judge(table, eor, begin, table, end, begin, table, end), "a BoRR after the EoRR"},
		{"BoRR after a part of the table", judge(table, eor, begin, part, begin, table, end), "a BoRR after a route"},
		{"two BoRR and no route", judge(table, eor, begin, begin, end), "between BoRR and EoRR: 3 of 3"},
		{"two EoRR", judge(table, eor, begin, table, end, end), "a second EoRR"},
		{"a route after the answer", judge(table, eor, begin, table, end, part), "after its EoRR"},
		{"a second End-of-RIB", judge(table, eor, begin, table, eor, end), "a second End-of-RIB"},
		{"a withdrawal in the answer", judge(table, eor, begin, withdrawal, table, end), "ze withdrew"},
		{"a NOTIFICATION", judge(table, eor, speakerMessage(bgpNotification, []byte{6, 4})), "NOTIFICATION 0604"},
		{"no End-of-RIB", judge(table), "no End-of-RIB"},
		{"asked too late", judgeAsked(refresh, 60, request, table, eor, begin, table, end), "after the End-of-RIB of ze"},
		{"nobody asked", judgeAsked(refresh, 5, speakerKeepalive(), table, eor, begin, table, end), "asked ze for no refresh"},
		{"asked for another family", judgeAsked(requireGRBitsAsked, 5, grBitsTestRefresh(0, 128)), "SAFI 128"},
		{"BoRR for another family", judge(table, eor, grBitsTestRefresh(1, 128)), "SAFI 128"},
	})
}

// TestGRRestartBitsRead feeds what BIRD prints of code 64 and code 71 to its reader.
// VALIDATES: the bits come from the block of code 64 alone.
// PREVENTS: the lines of code 71 read as those of code 64, and an OPEN whose code 64 lists
// no family read as one with clear bits.
//
// The lines of code 71 are INFERRED from the source of BIRD 3.4.1 (interop.md, Facts). No
// recorded run shows them.
func TestGRRestartBitsRead(t *testing.T) {
	const (
		neighborBlock = "    Neighbor capabilities\n"
		next          = "      4-octet AS numbers\n"
		longLived     = "      Long-lived graceful restart\n        AF supported: ipv4\n        AF preserved: ipv4\n"
		listed        = "        Restart time: 300\n        Restart recovery\n        AF supported: ipv4\n        AF preserved:\n"
	)
	local, neighbor, found := strings.Cut(grStateTestBIRDNeighbor, neighborBlock)
	if !found {
		t.Fatal("the recorded answer has no capabilities of the neighbor")
	}
	if !strings.Contains(neighbor, listed+next) {
		t.Fatal("the recorded answer has no family in code 64")
	}
	read := func(neighbor string) (grMarkerRestartFlags, error) {
		return grStateBIRDFlags(local+neighborBlock+neighbor, "172.30.0.2")
	}
	flags, err := read(strings.Replace(neighbor, next, longLived+next, 1))
	if err != nil {
		t.Fatal(err)
	}
	if want := (grMarkerRestartFlags{restarted: true}); flags != want {
		t.Errorf("read %+v with the bit set in code 71 alone, want %+v", flags, want)
	}
	_, err = read(strings.Replace(neighbor, listed+next, longLived+next, 1))
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"no family in code 64", err, "did not list IPv4 unicast"},
	})
}

// TestGRRestartBitsRoutes feeds the messages of one session of Ze to the judge.
// VALIDATES: the table and then one End-of-RIB passes.
// PREVENTS: a green run where the End-of-RIB came before a route that the helper still
// held, or where Ze withdrew the dropped prefix itself.
func TestGRRestartBitsRoutes(t *testing.T) {
	judge := func(frames ...[]byte) error {
		messages, err := grMarkerMessages(slices.Concat(frames...))
		if err != nil {
			t.Fatal(err)
		}
		session := &grStateSession{}
		for _, message := range messages {
			session.ze = append(session.ze, grStateMessage{grMarkerMessage: message})
		}
		return requireGRBitsRoutes(session, grMarkerTestTable)
	}
	table := grMarkerTestAnnounce(grMarkerTestTable...)
	if err := judge(table, speakerEOR()); err != nil {
		t.Errorf("refused: %v", err)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"the marker first", judge(speakerEOR(), table), "ze announced before its End-of-RIB: 3 of 3"},
		{"no marker", judge(table), "no End-of-RIB"},
		{"a withdrawal", judge(table, speakerMessage(bgpUpdate, []byte{0, 4, 24, 10, 64, 0, 0, 0}), speakerEOR()), "a withdrawal"},
	})
}

// TestGRRestartBitsKernel feeds listings of `ip route show` to the predicate.
// VALIDATES: an empty listing passes.
// PREVENTS: a run that says nothing of forwarding-state-always, because a FIB writer ran.
func TestGRRestartBitsKernel(t *testing.T) {
	if err := requireGRBitsNoKernelRoute("\n"); err != nil {
		t.Errorf("refused: %v", err)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"a route of ze", requireGRBitsNoKernelRoute("10.64.0.0/24 via 172.30.0.10 dev eth0\n10.64.1.0/24 via 172.30.0.10 dev eth0\n"), "10.64.0.0/24 via"},
	})
}

// TestGRRestartBitsPrepare prepares both scenarios from their committed files.
// VALIDATES: Ze runs under the supervisor with its second configuration mounted, the source
// connects to Ze, and each line that the checker takes out is one statement on one line of
// the configuration it is taken out of. Both rendered configurations have the user of the
// `ze` commands.
// PREVENTS: a start with the setting still there or with half a block, an assertion whose
// number is not the one the comment of steps gives it, and a start whose every `ze` command
// is refused.
func TestGRRestartBitsPrepare(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios")
	network := interoplab.Network{IPv4: netip.MustParsePrefix("172.30.0.0/24")}
	for _, neighbor := range []*grStateNeighbor{grStateFRR(scenarioGRRestartBitsFRR), grStateBIRD(scenarioGRRestartBitsBIRD)} {
		scenario := neighbor.helper.scenario
		directory := filepath.Join(root, scenario)
		ze := func() []interoplab.PeerConfig {
			return []interoplab.PeerConfig{{Name: "ze", Command: []string{"start", zeMountedConfig}}}
		}
		peers, err := prepareRegisteredPeers(ze(), directory, scenario)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"--", "/bin/sh", "-c", grMarkerSupervisor}; !slices.Equal(peers[0].Command, want) {
			t.Errorf("%s: command %q, want the supervisor", scenario, peers[0].Command)
		}
		mounted := interoplab.Mount{Source: filepath.Join(directory, grBitsKernelFile), Target: grBitsKernelMounted, ReadOnly: true}
		if !slices.Contains(peers[0].Mounts, mounted) {
			t.Errorf("%s: mounts %v, want %v", scenario, peers[0].Mounts, mounted)
		}
		if _, err := prepareRegisteredPeers(ze(), t.TempDir(), scenario); err == nil {
			t.Errorf("%s: prepared without %s", scenario, grBitsKernelFile)
		}
		rendered := t.TempDir()
		if _, err := renderScenario(directory, rendered, network); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{zeConfigFile, grBitsKernelFile} {
			raw, err := os.ReadFile(filepath.Join(rendered, file))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), "user interop") {
				t.Errorf("%s: the rendered %s has no user interop", scenario, file)
			}
		}
		for file, removed := range map[string][2]string{
			zeConfigFile:     {grBitsAlwaysLine, "forwarding-state-always [ ipv4/unicast ];"},
			grBitsKernelFile: {grBitsShortLine, "short-lived { restart-time 0; }"},
		} {
			raw, err := os.ReadFile(filepath.Join(directory, file))
			if err != nil {
				t.Fatal(err)
			}
			found := 0
			for line := range strings.SplitSeq(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "#") || !strings.Contains(line, removed[0]) {
					continue
				}
				found++
				if line != removed[1] {
					t.Errorf("%s: %s: the removed line is %q, want %q alone", scenario, file, line, removed[1])
				}
			}
			if found != 1 {
				t.Errorf("%s: %s holds %q on %d lines, want 1", scenario, file, removed[0], found)
			}
		}
		arguments, err := readArguments(directory, speakerArgsFile)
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
		run := &grBitsRun{grStateRun: &grStateRun{grMarkerRun: &grMarkerRun{helper: &neighbor.helper}, neighbor: neighbor}}
		if got := len(run.steps()); got != 48 {
			t.Errorf("%s: %d assertions, and the comment of steps counts 48", scenario, got)
		}
	}
}

// TestGRRestartBitsTableChange guards the prefix that the source drops in assertion 32.
// VALIDATES: the table before the drop has one prefix more than the one after it.
// PREVENTS: a long-lived phase in which the End-of-RIB removes nothing.
func TestGRRestartBitsTableChange(t *testing.T) {
	gone := grMarkerPrefix(grMarkerDroppedIndex)
	all, kept := grMarkerTable(false), grMarkerTable(true)
	held := make(map[netip.Prefix]bool, len(all))
	for _, prefix := range all {
		held[prefix] = true
	}
	if err := requireGRMarkerPrefixes("held", held, kept); err == nil {
		t.Error("the whole table passes as the one after the drop")
	}
	delete(held, gone)
	if err := requireGRMarkerPrefixes("held", held, kept); err != nil {
		t.Errorf("the table without %s refused: %v", gone, err)
	}
}
