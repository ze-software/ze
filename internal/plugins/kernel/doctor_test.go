// Design: docs/architecture/doctor-and-health-checks.md -- what the kernel route importer reports
// Related: doctor.go -- the faults and the event under test
// Related: register_doctor_codes.go -- the codes and the check under test
// Related: follow_test.go -- fakeKernel, followingPrepared, pass
// Related: stop_test.go -- useEventBus, useTable, pluginStep

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func unprepared(*testing.T, *routeObserver) {}

// findingsNow is what the running importer answers the check.
func findingsNow(t *testing.T, importer *routeObserver) []rpc.DoctorCheckDiagnostic {
	t.Helper()
	found, err := importer.answerDoctorCheck(routeImportCheckName)
	require.NoError(t, err)
	return found
}

// oneFinding is the only finding of the running importer.
func oneFinding(t *testing.T, importer *routeObserver) rpc.DoctorCheckDiagnostic {
	t.Helper()
	found := findingsNow(t, importer)
	require.Len(t, found, 1)
	return found[0]
}

// VALIDATES: every code is described, the check declares the two that are
// findings, and the daemon takes the third as an event.
// PREVENTS: a report the daemon refuses, and a finding no command explains.
func TestKernelDoctorCodesAreRegistered(t *testing.T) {
	for _, code := range []string{codeRoutewatchDown, codeRoutesUnreadable, codeRouteEventsLost} {
		require.NotNil(t, diagnostic.Lookup(code), code)
	}
	require.Contains(t, diagnostic.EventCodes(), codeRouteEventsLost)
	require.Equal(t, rpc.DoctorCheckDecl{
		Name:  "kernel-route-import",
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeRoutewatchDown, codeRoutesUnreadable},
	}, routeImportCheckDecl)
}

// VALIDATES: a main table that cannot be opened is one error for both families,
// from the first refusal until the table was read, at the start and later.
// PREVENTS: imported routes going out of date with a healthy doctor report, and a
// finding that stays after the importer recovered.
func TestKernelDoctorReportsATableItCannotFollow(t *testing.T) {
	k := &fakeKernel{refuse: 5, routes: []routewatch.RouteEvent{mainTableAdd(replayPrefixA, "192.0.2.1", 100)}}
	followingPrepared(t, k, unprepared, func(t *testing.T, _ *replayBus, importer *routeObserver) {
		found := oneFinding(t, importer)
		require.Equal(t, codeRoutewatchDown, found.Code)
		require.Equal(t, string(diagnostic.SeverityError), found.Severity)
		require.Equal(t, fixUnknownCause, found.Fix)
		require.Contains(t, found.Message, "IPv4 and IPv6")
		require.Contains(t, found.Message, errFakeRefused.Error())

		pass(time.Second)
		require.Equal(t, found, oneFinding(t, importer), "the time is that of the first refusal")

		pass(time.Minute)
		require.Empty(t, findingsNow(t, importer))

		k.send(func(routewatch.TableHandler) error { return errFakeClosed })
		synctest.Wait()
		found = oneFinding(t, importer)
		require.Equal(t, codeRoutewatchDown, found.Code)
		require.Contains(t, found.Message, errFakeClosed.Error())

		pass(settled)
		require.Empty(t, findingsNow(t, importer))
	})
}

// VALIDATES: reads of one family that fail are a warning for that family, which
// the reads of the other do not clear and the next good one does.
// PREVENTS: IPv4 reads that hide an IPv6 table nobody can read.
func TestKernelDoctorReportsTheFamilyItCannotRead(t *testing.T) {
	k := &fakeKernel{routes: []routewatch.RouteEvent{mainTableAdd(replayPrefixA, "192.0.2.1", 100)}}
	var failing atomic.Bool
	failing.Store(true)
	k.answer = func(_ int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if read.v6 && failing.Load() {
			return nil, false, errFakeRefused
		}
		return routes, false, nil
	}
	followingPrepared(t, k, unprepared, func(t *testing.T, _ *replayBus, importer *routeObserver) {
		found := oneFinding(t, importer)
		require.Equal(t, codeRoutesUnreadable, found.Code)
		require.Equal(t, string(diagnostic.SeverityWarning), found.Severity)
		require.Equal(t, fixUnknownCause, found.Fix)
		require.Contains(t, found.Message, "so the IPv6 routes")
		require.Contains(t, found.Message, errFakeRefused.Error())

		before := len(k.readsMade())
		k.changeLink()
		pass(settled)
		require.Contains(t, k.readsMade()[before:], tableRead{protocol: k.routes[0].Protocol})
		require.Equal(t, found, oneFinding(t, importer))

		failing.Store(false)
		pass(settled)
		require.Empty(t, findingsNow(t, importer))
	})
}

// VALIDATES: with IPv4 routes of two protocols, a warning stands while the read of
// either fails, whichever is read last.
// PREVENTS: a warning that the read of the other protocol clears, in a round that
// failed.
func TestKernelDoctorKeepsAWarningUntilAWholeRoundSucceeds(t *testing.T) {
	first := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	second := mainTableAdd(replayPrefixB, "192.0.2.2", 100)
	second.Protocol = 4 // RTPROT_STATIC
	for _, refused := range []routewatch.RouteEvent{first, second} {
		k := &fakeKernel{routes: []routewatch.RouteEvent{first, second}}
		var failing atomic.Bool
		k.answer = func(_ int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
			if read.protocol == refused.Protocol && failing.Load() {
				return nil, false, errFakeRefused
			}
			return routes, false, nil
		}
		followingPrepared(t, k, unprepared, func(t *testing.T, _ *replayBus, importer *routeObserver) {
			require.NotEqual(t, first.Protocol, second.Protocol)
			require.Empty(t, findingsNow(t, importer))

			failing.Store(true)
			k.changeLink()
			synctest.Wait()
			found := oneFinding(t, importer)
			require.Contains(t, found.Message, "so the IPv4 routes")
			for range 10 {
				pass(readPause)
				require.Equal(t, found, oneFinding(t, importer))
			}

			failing.Store(false)
			pass(settled)
			require.Empty(t, findingsNow(t, importer))
		})
	}
}

// VALIDATES: a warning goes when the only route in doubt is removed by an event,
// although no read of the family succeeded.
// PREVENTS: a warning for ever: nothing is left to read, so no read can clear it.
func TestKernelDoctorClearsAWarningWithNothingLeftToRead(t *testing.T) {
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	k.answer = func(n int, _ tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if n >= 2*listsNeeded {
			return nil, false, errFakeRefused
		}
		return routes, false, nil
	}
	followingPrepared(t, k, unprepared, func(t *testing.T, _ *replayBus, importer *routeObserver) {
		k.changeLink()
		pass(settled)
		require.Equal(t, codeRoutesUnreadable, oneFinding(t, importer).Code)

		k.drop(route)
		k.sendEvent(removalOf(route))
		pass(settled)
		require.Empty(t, findingsNow(t, importer))
	})
}

// VALIDATES: a system with no such table is an error whose fix removes the
// section, and it stands as long as the plugin runs.
// PREVENTS: a plugin that can never import a route and looks healthy.
func TestKernelDoctorReportsASystemWithNoTable(t *testing.T) {
	prepare := func(_ *testing.T, importer *routeObserver) {
		importer.open = func() (mainTable, error) { return nil, errors.ErrUnsupported }
	}
	followingPrepared(t, &fakeKernel{}, prepare, func(t *testing.T, _ *replayBus, importer *routeObserver) {
		found := oneFinding(t, importer)
		require.Equal(t, codeRoutewatchDown, found.Code)
		require.Equal(t, string(diagnostic.SeverityError), found.Severity)
		require.Equal(t, fixNoKernelTable, found.Fix)
		require.Contains(t, found.Message, "imports no kernel routes")

		pass(time.Hour)
		require.Equal(t, found, oneFinding(t, importer))
	})
}

// VALIDATES: an importer that has not started, or has stopped, answers an error,
// with or without a fault when it stopped. So does a check it does not have.
// PREVENTS: "healthy" from an importer that looks at nothing.
func TestKernelDoctorRefusesWhenTheImporterDoesNotRun(t *testing.T) {
	refuses := func(t *testing.T, importer *routeObserver) {
		t.Helper()
		found, err := importer.answerDoctorCheck(routeImportCheckName)
		require.ErrorContains(t, err, "not running")
		require.ErrorContains(t, err, fixImporterDown)
		require.Empty(t, found)
	}
	for _, tc := range []struct {
		name   string
		refuse int
		faults int
	}{
		{"healthy when it stopped", 0, 0},
		{"at fault when it stopped", 5, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stopped *routeObserver
			followingPrepared(t, &fakeKernel{refuse: tc.refuse}, refuses,
				func(t *testing.T, _ *replayBus, importer *routeObserver) {
					require.Len(t, findingsNow(t, importer), tc.faults)
					_, err := importer.answerDoctorCheck("another-check")
					require.ErrorContains(t, err, "another-check")
					stopped = importer
				})
			refuses(t, stopped)
		})
	}
}

// VALIDATES: each cause has the fix that clears it, also when it is wrapped as
// the system calls wrap it.
// PREVENTS: a finding that sends the operator to the wrong limit.
func TestKernelDoctorFixesTheCause(t *testing.T) {
	for _, tc := range []struct {
		cause error
		fix   string
	}{
		{syscall.EMFILE, privilege.ServiceRemedy(privilege.DaemonCapabilitiesFix, fixFileLimit)},
		{syscall.ENFILE, fixFileTable},
		{syscall.ENOMEM, fixMemory},
		{syscall.ENOBUFS, fixMemory},
		{syscall.EPERM, fixUnknownCause},
	} {
		require.Equal(t, tc.fix, causeFix(os.NewSyscallError("socket", tc.cause)), tc.cause.Error())
	}
}

// issueRecorder is a daemon that takes every report.
type issueRecorder struct {
	mu     sync.Mutex
	raised []sdk.Issue
}

func (r *issueRecorder) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.raised = append(r.raised, issue)
	return nil
}

func (r *issueRecorder) ClearIssue(context.Context, string, string) error {
	return errors.New("BUG: an error event cannot be cleared")
}

func (r *issueRecorder) all() []sdk.Issue {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sdk.Issue(nil), r.raised...)
}

// VALIDATES: lost events are one error event on the report bus per
// lossEventInterval, with the count of losses, and never a finding.
// PREVENTS: a loss nobody is told of, a burst that fills the error ring all
// owners share, and a finding for what the importer already repaired.
func TestKernelReportsLostEventsOncePerInterval(t *testing.T) {
	daemon := &issueRecorder{}
	prepare := func(t *testing.T, importer *routeObserver) {
		importer.issues = issuequeue.Start(daemon)
		t.Cleanup(importer.issues.Stop)
	}
	k := &fakeKernel{}
	followingPrepared(t, k, prepare, func(t *testing.T, _ *replayBus, importer *routeObserver) {
		require.Empty(t, daemon.all())
		for range 3 {
			k.send(loseEvents)
			synctest.Wait()
			require.Empty(t, findingsNow(t, importer))
			pass(settled)
		}
		raised := daemon.all()
		require.Len(t, raised, 1)
		require.Equal(t, rpc.ReportError, raised[0].Severity)
		require.Equal(t, codeRouteEventsLost, raised[0].Code)
		require.Equal(t, subjectEventsLost, raised[0].Subject)
		require.Equal(t, fixEventsLost, raised[0].Fix)
		require.Contains(t, raised[0].Message, "since the importer started: 1")

		pass(lossEventInterval)
		require.Len(t, daemon.all(), 1, "time alone raises nothing")
		k.send(loseEvents)
		pass(settled)
		raised = daemon.all()
		require.Len(t, raised, 2)
		require.Contains(t, raised[1].Message, "since the importer started: 4")
	})
}

// VALIDATES: the plugin's entry point answers the daemon's check with the fault of
// the importer it runs, on both transports.
// METHOD: the second open begins after the first refusal was recorded.
// PREVENTS: a check declared and never answered.
func TestKernelPluginAnswersItsDoctorCheck(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			useEventBus(t, newReplayBus())
			reopened := make(chan struct{})
			var opens atomic.Int32
			useTable(t, func() (mainTable, error) {
				if opens.Add(1) == 2 {
					close(reopened)
				}
				return nil, errFakeRefused
			})
			engine := pluginengine.Start(t, transport, runKernelPlugin)
			select {
			case <-reopened:
			case <-time.After(pluginStep):
				t.Fatal("the plugin did not open the main table again")
			}

			found, err := engine.DoctorCheck(t.Context(), routeImportCheckName)
			require.NoError(t, err)
			require.Len(t, found, 1)
			require.Equal(t, codeRoutewatchDown, found[0].Code)
			require.Contains(t, found[0].Message, errFakeRefused.Error())
			require.NoError(t, engine.Bye(t.Context(), "removed"))
		})
	}
}

// VALIDATES: events lost by the importer the entry point runs reach the daemon as
// a report, on both transports.
// PREVENTS: a report queue the entry point never gives the importer.
func TestKernelPluginReportsLostEventsToTheDaemon(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			bus := newReplayBus()
			announced := make(chan struct{})
			var once sync.Once
			bus.onAnnounce = func(announcement) { once.Do(func() { close(announced) }) }
			useEventBus(t, bus)
			k := &fakeKernel{routes: []routewatch.RouteEvent{mainTableAdd(replayPrefixA, "192.0.2.1", 100)}}
			useTable(t, k.open)

			engine := pluginengine.Start(t, transport, runKernelPlugin)
			reported := make(chan json.RawMessage, 1)
			engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
				if method != rpc.MethodReportIssue {
					return nil, pluginengine.ErrUnhandledRPC
				}
				reported <- append(json.RawMessage(nil), params...)
				return struct{}{}, nil
			})
			select {
			case <-announced:
			case <-time.After(pluginStep):
				t.Fatal("the plugin did not announce the route the kernel holds")
			}
			k.send(loseEvents)

			var input rpc.ReportIssueInput
			select {
			case params := <-reported:
				require.NoError(t, json.Unmarshal(params, &input))
			case <-time.After(pluginStep):
				t.Fatal("the daemon received no report of the lost events")
			}
			require.NoError(t, rpc.ValidateReportIssue(&input))
			require.Equal(t, codeRouteEventsLost, input.Code)
			require.Equal(t, rpc.ReportError, input.Severity)
			require.NoError(t, engine.Bye(t.Context(), "removed"))
		})
	}
}
