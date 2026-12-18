// Design: docs/architecture/testing/interop.md -- BFD session sharing over two addresses against FRR.
// Related: check_bfd_shared_addresses.go -- the decisions these drive
package bgp

import (
	"strings"
	"testing"
)

const (
	sharedPinned = "172.30.44.249"
	sharedOther  = "172.30.44.2"
	sharedFRR    = "172.30.44.3"
)

// sharedReading is a settled reading: ze Up for two clients, FRR's session to
// the pinned address Up and the other Down, which has sent sent packets.
func sharedReading(sent uint64) bfdSharedReading {
	return bfdSharedReading{
		ze: zeSharedBFDSession{
			Peer: sharedFRR, Local: sharedPinned, State: bfdSharedUp, Refcount: 2,
			Transitions: []zeBFDTransition{{When: "t1", From: "down", To: "init"}, {When: "t2", From: "init", To: "up"}},
		},
		frr: [2]frrSharedBFDSession{
			{address: sharedPinned, status: bfdSharedUp, ups: 1, sent: 100},
			{address: sharedOther, status: bfdSharedDown, sent: sent},
		},
	}
}

// VALIDATES: the decisions of the bfd-shared-two-addresses-frr checker, each in
// both polarities: which answers are read, when a start has settled, and what a
// start cost. Method: hand-written answers in the shape ze and FRR 10.7.1 print.
// PREVENTS: a checker that passes on two ze sessions, on a session that flaps
// between two readings, or while no packet arrived for ze to ignore.
func TestBFDSharedAddressesReads(t *testing.T) {
	const (
		peers = `[{"multihop":false,"peer":"172.30.44.249","vrf":"default","interface":"eth0","id":7,"remote-id":1,"status":"up"},` +
			`{"multihop":false,"peer":"172.30.44.2","vrf":"default","interface":"eth0","id":8,"remote-id":0,"status":"down"}]`
		counters = `[{"peer":"172.30.44.249","id":7,"control-packet-output":40,"session-up":2,"session-down":1},` +
			`{"peer":"172.30.44.2","id":8,"control-packet-output":30,"session-up":0,"session-down":0}]`
	)
	got, err := parseFRRSharedBFD(peers, counters, sharedPinned)
	if err != nil {
		t.Fatal(err)
	}
	if want := (frrSharedBFDSession{address: sharedPinned, status: "up", ups: 2, downs: 1, sent: 40}); got != want {
		t.Errorf("FRR session = %+v, want %+v", got, want)
	}
	for _, refused := range []struct{ name, peers, counters, want string }{
		{"peer missing", `[]`, counters, "no BFD status"},
		{"counter missing", peers, `[{"peer":"172.30.44.249","session-up":2,"session-down":1}]`, "control-packet-output"},
		{"not JSON", "% Unknown command", counters, "decode FRR BFD peers JSON"},
	} {
		if _, err := parseFRRSharedBFD(refused.peers, refused.counters, sharedPinned); err == nil || !strings.Contains(err.Error(), refused.want) {
			t.Errorf("%s: error = %v, want it to contain %q", refused.name, err, refused.want)
		}
	}

	const one = `{"peer":"172.30.44.3","local":"172.30.44.249","state":"up","refcount":2,"transitions":[{"when":"t2","from":"init","to":"up","diag":"no-diagnostic"}]}`
	session, err := parseZeSharedBFD(`[`+one+`,{"peer":"172.30.44.9","state":"down"}]`, sharedFRR)
	if err != nil {
		t.Fatal(err)
	}
	if session.Local != sharedPinned || session.Refcount != 2 || len(session.Transitions) != 1 {
		t.Errorf("ze session = %+v, want the one to %s", session, sharedFRR)
	}
	if _, err := parseZeSharedBFD(`[`+one+`,`+one+`]`, sharedFRR); err == nil || !strings.Contains(err.Error(), "2 BFD sessions") {
		t.Errorf("two sessions to the neighbor: error = %v, want a refusal", err)
	}
}

func TestBFDSharedAddressesSettles(t *testing.T) {
	// holds feeds readings whose Down session sends sentEach packets between
	// two of them, changed by edit at reading at, and reports the verdict.
	holds := func(sentEach uint64, at int, edit func(*bfdSharedReading)) (bool, error) {
		hold := bfdSharedHold{pinned: sharedPinned}
		settled := false
		for probe := range bfdSharedHoldProbes {
			reading := sharedReading(uint64(probe) * sentEach)
			if probe >= at && edit != nil {
				edit(&reading)
			}
			settled = hold.observe(reading)
		}
		return settled, hold.refusal
	}
	if settled, refusal := holds(1, 0, nil); !settled {
		t.Errorf("a steady session did not settle: %v", refusal)
	}
	for _, refused := range []struct {
		name     string
		sentEach uint64
		at       int
		edit     func(*bfdSharedReading)
	}{
		{"ze flapped and came back", 1, 5, func(r *bfdSharedReading) {
			r.ze.Transitions = append(r.ze.Transitions, zeBFDTransition{When: "t3", From: "up", To: "down"}, zeBFDTransition{When: "t4", From: "down", To: "up"})
		}},
		{"FRR flapped and came back", 1, 5, func(r *bfdSharedReading) { r.frr[0].ups++ }},
		{"both FRR sessions up", 1, 0, func(r *bfdSharedReading) { r.frr[1].status = bfdSharedUp }},
		{"one client", 1, 0, func(r *bfdSharedReading) { r.ze.Refcount = 1 }},
		{"sends from the other address", 1, 0, func(r *bfdSharedReading) { r.ze.Local = sharedOther }},
		{"nothing to ignore", 0, 0, nil},
	} {
		if settled, _ := holds(refused.sentEach, refused.at, refused.edit); settled {
			t.Errorf("%s: settled, want a refusal", refused.name)
		}
	}
}

func TestBFDSharedAddressesCounts(t *testing.T) {
	before := sharedReading(0)
	after := sharedReading(0)
	after.ze.Transitions = append(after.ze.Transitions,
		zeBFDTransition{When: "t3", From: "up", To: "down"}, zeBFDTransition{When: "t4", From: "down", To: "up"},
		zeBFDTransition{When: "t5", From: "up", To: "down"}, zeBFDTransition{When: "t6", From: "down", To: "up"})
	after.frr[0].ups, after.frr[1].ups, after.frr[1].downs = 2, 1, 1
	got, err := countBFDSharedStart(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if want := (bfdSharedStart{FRRUpTowards: sharedPinned, ZeUps: 2, ZeDowns: 2, FRRUps: 2, FRRDowns: 1}); got != want {
		t.Errorf("a start that flapped once = %+v, want %+v", got, want)
	}

	if got, err = countBFDSharedStart(bfdSharedReading{}, before); err != nil || got.ZeUps != 1 || got.FRRUps != 1 || got.ZeHistoryLost {
		t.Errorf("first start = %+v, %v, want one Up on each side", got, err)
	}
	after.ze.Transitions = after.ze.Transitions[2:]
	if got, err = countBFDSharedStart(before, after); err != nil || !got.ZeHistoryLost {
		t.Errorf("transitions dropped from the list = %+v, %v, want the history marked lost", got, err)
	}
	if _, err = countBFDSharedStart(after, before); err == nil {
		t.Error("counters that went back were counted")
	}
}
