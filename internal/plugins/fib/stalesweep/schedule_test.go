// Design: docs/architecture/fib/README.md -- one stale sweep for each network instance
// Related: schedule.go -- Schedule
// The tests of each writer prove when its routes go: rfc4724_sweep_instance_test.go
// and rfc4724_sweep_replay_test.go of fib-kernel, rfc4724_stale_sweep_test.go of
// fib-vpp. These prove what the writers cannot see.

package stalesweep

import (
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/test/sim"
)

const testDelay = 30 * time.Second

// plan records what a schedule asked its writer to do, in order.
type plan struct {
	clock *sim.FakeClock
	steps []string
	asked []uint64
}

func newPlan(t *testing.T, change func(config *Config)) (*plan, *Schedule) {
	t.Helper()
	instances, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "blue", TableID: 1001}})
	if err != nil {
		t.Fatal(err)
	}
	p := &plan{clock: sim.NewFakeClock(time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC))}
	config := Config{
		Clock: p.clock, Instances: instances, SweepDelay: testDelay,
		Ask:         func(token uint64) { p.asked = append(p.asked, token) },
		Sweep:       func(due Due) { p.steps = append(p.steps, "sweep "+due.Instance) },
		SweepShared: func() { p.steps = append(p.steps, "shared") },
		Settle:      func() bool { p.steps = append(p.steps, "settle"); return true },
	}
	if change != nil {
		change(&config)
	}
	schedule := New(&config)
	t.Cleanup(schedule.Close)
	return p, schedule
}

func (p *plan) require(t *testing.T, when string, want ...string) {
	t.Helper()
	if !slices.Equal(p.steps, want) {
		t.Fatalf("%s: steps %q, want %q", when, p.steps, want)
	}
}

// VALIDATES: what is due is settled first, then swept, and what no instance owns
// goes last. A schedule with nothing left ends.
// PREVENTS: a route still queued in the writer going as a stale one.
func TestStepSettlesBeforeItSweeps(t *testing.T) {
	p, schedule := newPlan(t, nil)
	if !schedule.Step() {
		t.Fatal("the schedule ended before its first sweep")
	}
	p.require(t, "at the start")
	p.clock.Add(testDelay)
	select {
	case <-schedule.Wake():
	default:
		t.Fatal("the deadline did not wake the writer")
	}
	if schedule.Step() {
		t.Fatal("the schedule goes on after its last sweep")
	}
	p.require(t, "at the sweep delay", "settle", "sweep blue", "sweep default", "shared")
	if len(p.asked) != 0 {
		t.Fatalf("a schedule with no opening request asked for %v", p.asked)
	}
}

// VALIDATES: a writer that could not program its queue sweeps nothing.
// PREVENTS: a writer that stops removing the routes its queue still held.
func TestFailedSettleSweepsNothing(t *testing.T) {
	p, schedule := newPlan(t, func(config *Config) { config.Settle = func() bool { return false } })
	schedule.Step()
	p.clock.Add(testDelay)
	if schedule.Step() {
		t.Fatal("the schedule goes on after a failed settle")
	}
	p.require(t, "the queue was not programmed")
}

// VALIDATES: no instance is swept before the answer to the opening request, or
// before ReplayWait without one. The request outlives the sweeps, and its answer
// is given to the writer once, after the queue is settled.
// PREVENTS: a writer that replaces another removing a route the system RIB did not
// pass on yet, and a second retry loop in the writer for the request it starts with.
func TestOpeningRequestOutlivesTheSweeps(t *testing.T) {
	const token = 7
	var p *plan
	p, schedule := newPlan(t, func(config *Config) {
		config.Opening = Opening{Token: token, Answered: func() { p.steps = append(p.steps, "answered") }}
	})
	schedule.Step()
	p.clock.Add(testDelay)
	schedule.Step()
	p.require(t, "at the sweep delay, with no answer")
	p.clock.Add(ReplayWait - testDelay)
	if !schedule.Step() {
		t.Fatal("the schedule ended with its opening request unanswered")
	}
	p.require(t, "at the bound", "settle", "sweep blue", "sweep default", "shared")
	if !slices.Equal(p.asked, []uint64{token, token, token}) {
		t.Fatalf("asked %v, want the opening request three times", p.asked)
	}
	schedule.replayComplete(&replay.Request{ReplayID: token + 1})
	schedule.replayComplete(&replay.Request{ReplayID: token})
	schedule.replayComplete(&replay.Request{ReplayID: token})
	if schedule.Step() {
		t.Fatal("the schedule goes on with nothing left")
	}
	p.require(t, "answered", "settle", "sweep blue", "sweep default", "shared", "settle", "answered")
}

// VALIDATES: a table of no configured instance is swept with the default one.
// PREVENTS: a leftover in the table of a deleted instance staying for ever.
func TestInstanceOfATable(t *testing.T) {
	_, schedule := newPlan(t, nil)
	for table, want := range map[uint32]string{
		networkinstance.DefaultTableID: networkinstance.DefaultName,
		1001:                           "blue",
		1002:                           networkinstance.DefaultName,
		0:                              networkinstance.DefaultName,
	} {
		if got := schedule.InstanceOf(table); got != want {
			t.Errorf("table %d is swept with %q, want %q", table, got, want)
		}
	}
}

// VALIDATES: the two times an operator reads in docs/architecture/fib/README.md.
// The tests of both writers step by the constants, so they cannot see a change.
// PREVENTS: a wait for the system RIB that grows without its page.
func TestReplayTimesAreTheDocumentedOnes(t *testing.T) {
	if ReplayRetry != 30*time.Second {
		t.Errorf("a request without an answer is sent again after %s, documented as 30s", ReplayRetry)
	}
	if ReplayWait != 5*time.Minute {
		t.Errorf("the wait for the answer ends after %s, documented as 5m", ReplayWait)
	}
}
