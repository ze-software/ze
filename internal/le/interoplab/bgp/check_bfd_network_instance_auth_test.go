// Design: docs/architecture/testing/interop.md -- the decisions of the authenticated BFD session of a network instance, in both directions.
// Related: check_bfd_network_instance_auth.go -- the predicates judged here.
package bgp

import (
	"strings"
	"testing"
)

// bfdInstanceAuthCheckerBranches drives every predicate of the scenario with an answer it
// must accept and with the wrong readings.
//
// VALIDATES: the checker reads the one session of the instance, takes only a silent one as quiet,
// and takes only the same session with new packets as back.
// PREVENTS: a green run on a session that was made again, on one that never went down, or on an
// answer that measured nothing.
// MUTATION: drop the comparison of LocalDiscr in requireBFDInstanceBack.
func bfdInstanceAuthCheckerBranches(t *testing.T) {
	const (
		neighbor = "172.30.0.4"
		good     = `[{"peer":"172.30.0.4","network-instance":"red","state":"up","local-discriminator":5,"tx-packets":40,"rx-packets":30}]`
	)
	row, err := parseBFDInstanceRow(good, neighbor)
	if err != nil {
		t.Fatal(err)
	}
	if want := (bfdInstanceRow{Peer: neighbor, Instance: bfdInstanceName, State: bfdSharedUp, LocalDiscr: 5, TxPackets: 40, RxPackets: 30}); row != want {
		t.Fatalf("row = %+v, want %+v", row, want)
	}
	parse := func(output string) error {
		_, err := parseBFDInstanceRow(output, neighbor)
		return err
	}
	one := strings.Trim(good, "[]")
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"another instance", parse(strings.Replace(good, `"red"`, `"default"`, 1)), false},
		{"another peer", parse(strings.Replace(good, neighbor, "172.30.0.3", 1)), false},
		{"no session", parse("[]"), false},
		{"two sessions", parse("[" + one + "," + one + "]"), false},
		{"no answer", parse(""), false},
	})

	down := row
	down.State = bfdSharedDown
	sent := down
	sent.TxPackets++
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"quiet", requireBFDInstanceQuiet(down, down), true},
		{"a packet sent", requireBFDInstanceQuiet(down, sent), false},
		{"up without a device", requireBFDInstanceQuiet(down, row), false},
	})

	back := row
	back.RxPackets = down.RxPackets + bfdInstanceNewPackets
	other := back
	other.LocalDiscr++
	stillDown := back
	stillDown.State = bfdSharedDown
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"the same session", requireBFDInstanceBack(row, down, back), true},
		{"another session", requireBFDInstanceBack(row, down, other), false},
		{"nothing received", requireBFDInstanceBack(row, down, row), false},
		{"still down", requireBFDInstanceBack(row, down, stillDown), false},
	})

	const (
		birdUp = "bfd1:\nIP address  Interface  State  Since\n172.30.0.2  eth0  Up  12:00:00\n"
		ze     = "172.30.0.2"
	)
	birdDown := strings.Replace(birdUp, birdBFDStateUp, "Down", 1)
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"BIRD up", requireBIRDBFDState(birdUp, ze, true), true},
		{"BIRD down", requireBIRDBFDState(birdDown, ze, false), true},
		{"BIRD down, want up", requireBIRDBFDState(birdDown, ze, true), false},
		{"BIRD up, want down", requireBIRDBFDState(birdUp, ze, false), false},
		{"BIRD up to another address", requireBIRDBFDState(birdUp, "172.30.0.22", true), false},
		{"BIRD without the session", requireBIRDBFDState("bfd1:\n", ze, false), false},
	})
}
