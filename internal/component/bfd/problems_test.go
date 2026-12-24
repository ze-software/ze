// Design: docs/architecture/bfd.md -- tests of the problems of the loops of a named instance
// Related: problems.go -- the reports under test
// Related: instance_device_missing_test.go -- newMissingDeviceFixture

package bfd

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

// redSubject is the subject of the reports about redLoop.
const redSubject = "network instance red multi-hop"

// redSession is a config with one session, in the instance red.
const redSession = `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"}}}}`

// raisedReport is one report a reportRecorder took.
type raisedReport struct{ code, subject, message, fix string }

// reportRecorder is the report bus of a daemon. It keeps the reports about network instances,
// and leaves out those of the engine, whose loops report through it too. It refuses a warning
// while refuse is set. Safe for concurrent use.
type reportRecorder struct {
	mu       sync.Mutex
	warnings map[string]raisedReport // that stand, by subject
	raises   int                     // of warnings, the refused ones too
	errors   []raisedReport
	refuse   error
}

func (r *reportRecorder) RaiseWarning(code, subject, message, fix string, _ func(error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if code != instanceLoopCode {
		return nil
	}
	r.raises++
	if r.refuse != nil {
		return r.refuse
	}
	r.warnings[subject] = raisedReport{code, subject, message, fix}
	return nil
}

func (r *reportRecorder) RaiseError(code, subject, message, fix string, _ func(error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if code == instanceLoopCode || code == diagnostic.CodeDoctorInternalDefect {
		r.errors = append(r.errors, raisedReport{code, subject, message, fix})
	}
	return nil
}

func (r *reportRecorder) ClearWarning(code, subject string, _ func(error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if code == instanceLoopCode {
		delete(r.warnings, subject)
	}
	return nil
}

// refuseWith makes the recorder refuse each warning with err, and take them again after nil.
func (r *reportRecorder) refuseWith(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refuse = err
}

// standing answers the warnings that stand, and how many times a warning was raised.
func (r *reportRecorder) standing() (warnings map[string]raisedReport, raises int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.warnings), r.raises
}

// events answers the error events.
func (r *reportRecorder) events() []raisedReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.errors)
}

// report makes the runtime of f report to the recorder it answers.
func (f *instanceFixture) report() *reportRecorder {
	recorder := &reportRecorder{warnings: map[string]raisedReport{}}
	f.state.issues = recorder
	return recorder
}

// VALIDATES: `ze show diagnostic` describes each code, and the daemon accepts a raise under it.
// PREVENTS: a raise that the daemon refuses because nothing declares its code.
// MUTATION: remove one RegisterEventCode call of register.go.
func TestInstanceProblemCodesAreDeclared(t *testing.T) {
	for _, code := range []string{instanceLoopCode, transport.PortSharedCode} {
		if diagnostic.Lookup(code) == nil {
			t.Errorf("%s has no description", code)
		}
		if !slices.Contains(diagnostic.EventCodes(), code) {
			t.Errorf("%s is no event code", code)
		}
	}
}

// VALIDATES: the warning of a session with no VRF device stands until the session is open, or
// until the config no longer has it, or BFD stops.
// PREVENTS: a warning that stays in `ze show warnings` after its state ended.
// MUTATION: drop the settleWaitingLoops call of openOnDevice ("device appears"), of
// applyPinned ("session removed") or of stopAll ("bfd disabled").
func TestWaitingInstanceWarningEndsWithItsState(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *instanceFixture){
		"device appears": func(t *testing.T, f *instanceFixture) {
			f.indexes["red"] = 11
			if err := f.look(); err != nil {
				t.Fatalf("look: %v", err)
			}
		},
		"session removed": func(t *testing.T, f *instanceFixture) { f.apply(t, `{"bfd":{"enabled":"true"}}`) },
		"bfd disabled":    func(t *testing.T, f *instanceFixture) { f.apply(t, `{"bfd":{"enabled":"false"}}`) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newMissingDeviceFixture(t)
			bus := f.report()
			f.apply(t, redSession)

			warnings, _ := bus.standing()
			got, stands := warnings[redSubject]
			if !stands {
				t.Fatalf("no warning about %q: %+v", redSubject, warnings)
			}
			if got.code != instanceLoopCode || got.fix != instanceFix || !strings.Contains(got.message, errNoLoopDevice.Error()) {
				t.Errorf("warning = %+v, want code %s, fix %q and the cause", got, instanceLoopCode, instanceFix)
			}
			if !strings.Contains(got.message, "VRF device red") {
				t.Errorf("the message does not name the device: %q", got.message)
			}
			if err := f.look(); err != nil {
				t.Fatalf("look with no device: %v", err)
			}
			if warnings, _ := bus.standing(); len(warnings) != 1 {
				t.Fatalf("warnings while the session still waits = %+v, want one", warnings)
			}

			end(t, f)
			if warnings, _ := bus.standing(); len(warnings) != 0 {
				t.Errorf("warnings left: %+v", warnings)
			}
		})
	}
}

// failLook runs one look of the worker that fails, at now.
func (f *instanceFixture) failLook(t *testing.T, now time.Time) {
	t.Helper()
	err := f.look()
	if err == nil {
		t.Fatal("the look succeeded, want an error")
	}
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	f.state.reportFailedLook(err, now)
}

// VALIDATES: a loop that cannot be opened on the new device gives one log line and one raise,
// whatever the number of tries, and another cause gives another. A raise the daemon refused is
// repeated after a minute.
// PREVENTS: a log line each minute for one problem, and a problem that `ze show warnings`
// never lists because the daemon was busy once.
// MUTATION: make `reported` false in reportFailedLook (each try logs), or drop its RetryDue
// guard (each try raises), or its last raiseFailedLook call (the refused raise is lost).
func TestFailedLookIsReportedOnce(t *testing.T) {
	f := newInstanceFixture(t, "")
	bus := f.report()
	log := captureLog(t)
	lines := func() int { return strings.Count(log.String(), "code="+instanceLoopCode) }
	start := time.Unix(1_000_000, 0)
	f.indexes["red"] = 9
	f.refuse = true

	for try := range 3 {
		f.failLook(t, start.Add(time.Duration(try)*reopenRetryMax))
	}
	warnings, raises := bus.standing()
	if got := warnings[lookSubject]; got.code != instanceLoopCode || !strings.Contains(got.message, errNoSuchDevice.Error()) {
		t.Errorf("warning = %+v, want code %s and the cause", got, instanceLoopCode)
	}
	if raises != 1 || lines() != 1 {
		t.Errorf("three tries gave %d raises and %d log lines, want 1 and 1: %s", raises, lines(), log)
	}

	errOther := errors.New("another cause")
	bus.refuseWith(errors.New("the queue is full"))
	f.state.reportFailedLook(errOther, start)
	bus.refuseWith(nil)
	f.state.reportFailedLook(errOther, start.Add(reopenRetryMax-time.Second))
	if _, raises := bus.standing(); raises != 2 {
		t.Errorf("%d raises within a minute of the refusal, want 2", raises)
	}
	f.state.reportFailedLook(errOther, start.Add(reopenRetryMax))
	warnings, _ = bus.standing()
	if got := warnings[lookSubject]; !strings.Contains(got.message, errOther.Error()) {
		t.Errorf("warning = %+v, want the raise of %q repeated", got, errOther)
	}
	if lines() != 2 {
		t.Errorf("%d log lines for two causes, want 2: %s", lines(), log)
	}
}

// VALIDATES: the warning of a failed look ends when no session of a named instance is left, by
// a commit or a stop.
// PREVENTS: a warning about an instance that the config no longer has.
// MUTATION: drop the clearFailedLook call of settleWaitingLoops.
func TestFailedLookWarningEndsWithItsInstance(t *testing.T) {
	for name, section := range map[string]string{
		"session removed": `{"bfd":{"enabled":"true"}}`,
		"bfd disabled":    `{"bfd":{"enabled":"false"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newInstanceFixture(t, "")
			bus := f.report()
			f.indexes["red"] = 9
			f.refuse = true
			f.failLook(t, time.Unix(1_000_000, 0))
			if warnings, _ := bus.standing(); len(warnings) != 1 {
				t.Fatalf("warnings about the failed look = %+v, want one", warnings)
			}
			f.apply(t, section)
			if warnings, _ := bus.standing(); len(warnings) != 0 {
				t.Errorf("warnings left: %+v", warnings)
			}
		})
	}
}

// VALIDATES: a device that goes away before its sessions could be opened again gives the
// warning of a session that waits, once.
// PREVENTS: sessions that are down with no warning, because the next look finds no device and
// ends without an error.
// MUTATION: drop the r.loopIndexes[key] = 0 line of openOnDevice (no warning), or the
// waitingLoops guard of settleWaitingLoops (two raises).
func TestLostDeviceGivesTheWaitingWarning(t *testing.T) {
	f := newInstanceFixture(t, "")
	bus := f.report()
	f.indexes["red"] = 9
	f.refuse = true
	if err := f.look(); err == nil {
		t.Fatal("setup: the loop was opened")
	}
	delete(f.indexes, "red")
	for range 2 {
		if err := f.look(); err != nil {
			t.Fatalf("look with no device: %v", err)
		}
	}
	warnings, raises := bus.standing()
	if _, stands := warnings[redSubject]; !stands || raises != 1 {
		t.Errorf("%d raises, warnings %+v, want one about %q", raises, warnings, redSubject)
	}
}

// VALIDATES: AC-103: with no event bus, a session with no VRF device gives the warning of a
// session that waits and no error event. The look after the device appears opens the sockets
// and clears the warning.
// PREVENTS: a report that asks for a restart of Ze, which no session needs.
// MUTATION: drop the settleWaitingLoops call of applyPinned (no raise before the first look),
// or the openSockets call of openOnDevice (no socket after the device appears).
func TestInstanceWithNoEventBusRaisesOnlyTheWait(t *testing.T) {
	f := newMissingDeviceFixture(t)
	bus := f.report()
	f.apply(t, redSession)
	if _, raises := bus.standing(); raises != 1 {
		t.Fatalf("%d raises after the commit, want 1", raises)
	}
	clk := newStepClock()
	stop := f.state.startReopener(nil, clk)
	defer stop()
	clk.awaitLook(t)

	warnings, raises := bus.standing()
	got, stands := warnings[redSubject]
	if !stands || raises != 1 {
		t.Fatalf("%d raises, warnings %+v, want one about %q", raises, warnings, redSubject)
	}
	if got.code != instanceLoopCode || got.fix != instanceFix {
		t.Errorf("warning = %+v, want code %s and fix %q", got, instanceLoopCode, instanceFix)
	}

	f.indexes["red"] = 9
	clk.tick(t)
	if session := f.onlySession(t); session.VRF != "red" {
		t.Errorf("the open session is in %s, want red", session.VRF)
	}
	if f.opened != 1 {
		t.Errorf("sockets opened %d times, want once, on the new device", f.opened)
	}
	if warnings, _ := bus.standing(); len(warnings) != 0 {
		t.Errorf("warnings left: %+v", warnings)
	}
	if events := bus.events(); len(events) != 0 {
		t.Errorf("error events = %+v, want none", events)
	}
}

// VALIDATES: an interface event that cannot be read is raised as a defect of Ze.
// PREVENTS: a defect that only an uncoded log line tells of.
// MUTATION: drop the raiseUnreadLinkEvent call of unreadLinkEvent.
func TestUnreadLinkEventIsRaised(t *testing.T) {
	f := newInstanceFixture(t, "")
	bus := f.report()
	links := newLinkBus()
	stop := f.state.startReopener(links, clock.RealClock{})
	defer stop()
	links.publish(t, ifaceevents.EventCreated, "not json")
	if events := bus.events(); len(events) != 1 || events[0].code != diagnostic.CodeDoctorInternalDefect {
		t.Errorf("error events = %+v, want one under %s", events, diagnostic.CodeDoctorInternalDefect)
	}
}
