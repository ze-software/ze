// Design: docs/architecture/api/commands.md -- the observer a command declares for its refusals
// Related: refusal_observer.go -- the reports these tests collect
// Related: refusal_reporter.go -- the worker that delivers them

package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The test commands: one that takes a line, one that takes nothing, one that
// takes its selector after the path, and one that holds a session. The first
// three carry a value in their path.
const (
	kioskRun     = "request kiosk name run"
	kioskReset   = "request kiosk name reset"
	kioskBadge   = "request kiosk name badge"
	kioskConsole = "request kiosk-console"

	kioskResetLine = "request kiosk name edge-01 reset"
	kioskSecret    = "sesame"
)

var errKioskFailed = errors.New("the kiosk did not answer")

// kioskDispatcher answers a dispatcher whose four commands declare observe and
// run handler.
func kioskDispatcher(t *testing.T, handler Handler, observe RefusalObserver) *Dispatcher {
	t.Helper()
	d := NewDispatcher()
	name := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))
	for path, defs := range map[string][]command.ArgDef{
		kioskRun: {
			name,
			commandtest.Must(command.NewStringArg("line", nil, nil, command.ArgOptions{Mandatory: true, Rest: true})),
		},
		kioskReset:   {name},
		kioskBadge:   {name, commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true}))},
		kioskConsole: {commandtest.Must(command.NewStringArg("timeout", nil, nil, command.ArgOptions{KeywordOnly: true}))},
	} {
		require.NoError(t, d.RegisterWithOptions(path, handler, "Act on one kiosk", RegisterOptions{
			ArgDefs: defs, ObserveRefusal: observe, RequiresSelector: path == kioskBadge,
		}))
	}
	return d
}

func kioskDone(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusDone}, nil
}

func kioskCaller() *CommandContext {
	return &CommandContext{Username: "operator", Surface: "ssh", RemoteAddr: "192.0.2.7:2222"}
}

// observedRefusals runs act on a test dispatcher and answers what the observer
// got once no goroutine has work left.
func observedRefusals(t *testing.T, handler Handler, act func(t *testing.T, d *Dispatcher)) []RefusedCommand {
	t.Helper()
	commandPanics() // Built outside the bubble, because it outlives it.
	var got []RefusedCommand
	synctest.Test(t, func(t *testing.T) {
		d := kioskDispatcher(t, handler, func(refused RefusedCommand) { got = append(got, refused) })
		act(t, d)
		synctest.Wait()
	})
	return got
}

// holdConsole registers the session command of the test for as long as it runs.
func holdConsole(t *testing.T, handler InteractiveHandler) {
	t.Helper()
	require.NoError(t, RegisterInteractiveHandler(kioskConsole, InteractiveOneShotBounded, handler))
	t.Cleanup(func() { UnregisterInteractiveHandler(kioskConsole) })
}

// streamReset makes the reset command one that only streams.
func streamReset(t *testing.T) {
	t.Helper()
	RegisterStreamingHandler(kioskReset, OneShotStreamingOnly, func(context.Context, Runtime, io.Writer, string, command.ValidatedArgs) error {
		return errKioskFailed
	})
	t.Cleanup(func() { UnregisterStreamingHandler(kioskReset) })
}

func openKiosk(t *testing.T, d *Dispatcher, line string) {
	t.Helper()
	_, err := d.sessions.openWithDispatcher(kioskCaller(), nil, d, InteractiveOpenOptions{CommandLine: line})
	require.Error(t, err)
}

// TestCommandRefusalObserver asks what a command that declares an observer is told
// of the lines that name it.
//
// Method: each case runs one line in a synctest bubble and reads the observer once
// every goroutine is idle, so no case waits on a clock.
//
// VALIDATES: spec-fleet-9 AC-8 in the dispatcher: one report for each refusal,
// with the path, its values, the caller and the kind, and none for a line that
// was started or that names no command.
// PREVENTS: a refused relay with no audit entry, one with two, and an argument in
// a record.
// MUTATION: drop the deferred report of Dispatch, and every refused case of it
// turns red. Drop handoff.started before RunBounded, and the session case has two.
// Drop a handoff.kind, and the case of that kind reads `line`: the one beside
// internalOnlyCommandRefusal turns the internal command red. Bind the adopted word
// in the map of the match, with no maps.Clone, and the selector typed after the
// path reaches Values.
func TestCommandRefusalObserver(t *testing.T) {
	edge := map[string]string{"name": "edge-01"}
	refused := func(path string, values map[string]string, kind RefusalKind) []RefusedCommand {
		return []RefusedCommand{{Path: path, Values: values, Username: "operator", Surface: "ssh", RemoteAddr: "192.0.2.7:2222", Kind: kind}}
	}
	dispatchRefused := func(line string) func(*testing.T, *Dispatcher) {
		return func(t *testing.T, d *Dispatcher) {
			_, err := d.Dispatch(kioskCaller(), line)
			require.Error(t, err)
		}
	}

	for _, tt := range []struct {
		name  string
		setup func(*testing.T)
		act   func(*testing.T, *Dispatcher)
		want  []RefusedCommand
	}{
		{"policy", nil, func(t *testing.T, d *Dispatcher) {
			d.SetAuthorizer(&captureCommandArgsAuthorizer{allow: false})
			_, err := d.Dispatch(kioskCaller(), "request kiosk name edge-01 run "+kioskSecret)
			require.ErrorIs(t, err, ErrUnauthorized)
		}, refused(kioskRun, edge, RefusalAuthorization)},
		{"selector typed after the path", nil, func(t *testing.T, d *Dispatcher) {
			d.SetAuthorizer(&captureCommandArgsAuthorizer{allow: false})
			ctx := kioskCaller()
			_, err := d.Dispatch(ctx, "request kiosk name edge-01 badge "+kioskSecret)
			require.ErrorIs(t, err, ErrUnauthorized)
			require.Equal(t, kioskSecret, ctx.Selectors[SelectorLeaf], "the word was not taken as the selector, so this case proves nothing")
		}, refused(kioskBadge, edge, RefusalAuthorization)},
		{"internal command typed by an operator", func(t *testing.T) {
			t.Cleanup(command.EmptyInternalOnlyCommandsForTest())
			command.RegisterInternalOnlyCommand(kioskReset, "show kiosk")
		}, dispatchRefused(kioskResetLine), refused(kioskReset, edge, RefusalEndpoint)},
		{"missing word", nil, dispatchRefused("request kiosk name edge-01 run"), refused(kioskRun, edge, RefusalLine)},
		{"word left over", nil, dispatchRefused(kioskResetLine + " " + kioskSecret), refused(kioskReset, edge, RefusalLine)},
		{"bad pipe", nil, dispatchRefused(kioskResetLine + " | " + kioskSecret), refused(kioskReset, edge, RefusalLine)},
		{"four hung handlers", nil, func(t *testing.T, d *Dispatcher) {
			for range maxActiveHungPerCommand {
				d.hungHandlers.addActive(kioskReset)
			}
			resp, err := d.Dispatch(kioskCaller(), kioskResetLine)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
		}, refused(kioskReset, edge, RefusalUnavailable)},
		{"monitor given to Dispatch", streamReset, dispatchRefused(kioskResetLine), refused(kioskReset, edge, RefusalEndpoint)},
		{"finite command given to a session", nil, func(t *testing.T, d *Dispatcher) {
			openKiosk(t, d, kioskResetLine)
		}, refused(kioskReset, edge, RefusalEndpoint)},
		{"monitor given to a session", streamReset, func(t *testing.T, d *Dispatcher) {
			openKiosk(t, d, kioskResetLine)
		}, refused(kioskReset, edge, RefusalEndpoint)},
		{"session refused after Dispatch handed it on", func(t *testing.T) { holdConsole(t, refuseConsole) }, func(t *testing.T, d *Dispatcher) {
			d.sessions.stopped = true
			_, err := d.Dispatch(kioskCaller(), kioskConsole)
			require.ErrorIs(t, err, ErrServerStopped)
		}, refused(kioskConsole, map[string]string{}, RefusalUnavailable)},
		{"bad timeout of a session", func(t *testing.T) { holdConsole(t, refuseConsole) },
			dispatchRefused(kioskConsole + " timeout soon"), refused(kioskConsole, map[string]string{}, RefusalLine)},
		{"session that started and failed", func(t *testing.T) { holdConsole(t, refuseConsole) }, dispatchRefused(kioskConsole), nil},
		{"command that ran", nil, func(t *testing.T, d *Dispatcher) {
			_, err := d.Dispatch(kioskCaller(), kioskResetLine)
			require.NoError(t, err)
		}, nil},
		{"request that ended before", nil, func(t *testing.T, d *Dispatcher) {
			caller := kioskCaller()
			ended, cancel := context.WithCancel(context.Background())
			cancel()
			caller.RequestContext = ended
			_, _ = d.Dispatch(caller, kioskResetLine) //nolint:errcheck // whichever of the two ends first answers, and neither is a refusal
		}, nil},
		{"unknown command", nil, dispatchRefused("request kiosk title edge-01 reset"), nil},
		{"open quote", nil, dispatchRefused(`request kiosk name "edge-01 reset`), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setup != nil {
				tt.setup(t)
			}
			got := observedRefusals(t, kioskDone, tt.act)
			assert.NotContains(t, fmt.Sprintf("%+v", got), kioskSecret, "an argument reached the observer")
			for i := range got {
				got[i].OpID = ""
				got[i].RefusedAt = time.Time{} // TestRefusalCarriesItsOwnTime reads it.
			}
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("handler that failed", func(t *testing.T) {
		assert.Empty(t, observedRefusals(t, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			return nil, errKioskFailed
		}, func(t *testing.T, d *Dispatcher) {
			_, err := d.Dispatch(kioskCaller(), kioskResetLine)
			require.ErrorIs(t, err, errKioskFailed)
		}))
	})
	t.Run("handler that timed out", func(t *testing.T) {
		assert.Empty(t, observedRefusals(t, func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			<-ctx.Context().Done()
			return nil, ctx.Context().Err()
		}, func(t *testing.T, d *Dispatcher) {
			d.SetHandlerTimeout(time.Second)
			_, _ = d.Dispatch(kioskCaller(), kioskResetLine) //nolint:errcheck // the text of the timeout is another test's
		}))
	})
	t.Run("operation of the dispatch", func(t *testing.T) {
		got := observedRefusals(t, kioskDone, dispatchRefused("request kiosk name edge-01 run"))
		require.Len(t, got, 1)
		assert.NotEmpty(t, got[0].OpID)
	})
}

func refuseConsole(context.Context, Runtime, InteractiveRequest, InteractiveSessionIO) (InteractiveSessionHandle, error) {
	return nil, errKioskFailed
}

// TestReportRefusedLineReadsAsDispatch asks what the method the other surfaces
// call finds in a line.
//
// VALIDATES: it names the command and the values a dispatch of the line names, in
// any letters, and nothing for a line that names no command. A nil dispatcher and
// a missing caller are no fault.
// PREVENTS: one refused line recorded for two devices, by the surface that
// refused it.
// MUTATION: drop placeValues from reportRefusal; the line with its value after the
// command loses it.
func TestReportRefusedLineReadsAsDispatch(t *testing.T) {
	for _, line := range []string{kioskResetLine, "Request KIOSK name edge-01 Reset", "request kiosk name reset name edge-01"} {
		t.Run(line, func(t *testing.T) {
			got := observedRefusals(t, kioskDone, func(t *testing.T, d *Dispatcher) {
				d.SetAuthorizer(&captureCommandArgsAuthorizer{allow: false})
				_, err := d.Dispatch(kioskCaller(), line)
				require.ErrorIs(t, err, ErrUnauthorized)
				d.ReportRefusedLine(kioskCaller(), line, RefusalAuthorization)
			})
			require.Len(t, got, 2)
			got[0].OpID = ""
			assert.Equal(t, got[0], got[1])
			assert.Equal(t, map[string]string{"name": "edge-01"}, got[1].Values)
		})
	}
	assert.Empty(t, observedRefusals(t, kioskDone, func(_ *testing.T, d *Dispatcher) {
		d.ReportRefusedLine(kioskCaller(), "show nothing", RefusalLine)
		(*Dispatcher)(nil).ReportRefusedLine(kioskCaller(), kioskResetLine, RefusalLine)
	}))
	assert.Len(t, observedRefusals(t, kioskDone, func(_ *testing.T, d *Dispatcher) {
		d.ReportRefusedLine(nil, kioskResetLine, RefusalLine)
	}), 1)
}

// TestRefusedPathValuesAreFitForARecord asks which values of a path reach an
// observer.
//
// VALIDATES: a value its leaf refuses is left out, and a credential reads as the
// placeholder.
// PREVENTS: free text in a field a record shows as a name, and a secret in clear.
// MUTATION: drop the ValidateArgString check, or the check of the leaf's name in
// recordedPathValue.
func TestRefusedPathValuesAreFitForARecord(t *testing.T) {
	cmd := &Command{Name: "request kiosk name password reset", ArgDefs: []command.ArgDef{
		commandtest.Must(command.NewStringArg("name", nil, []*regexp.Regexp{regexp.MustCompile(`^[a-z0-9-]+$`)}, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("password", nil, nil, command.ArgOptions{Mandatory: true})),
	}}
	got := refusedPathValues(&lineMatch{cmd: cmd, builtin: true, selectors: map[string]string{"name": "NOT valid", "password": kioskSecret}})
	assert.Equal(t, map[string]string{"password": redact.Placeholder}, got)
}

// TestRefusalObserverNeverHoldsACommand asks what an observer with a defect does to
// the commands.
//
// VALIDATES: a refusal answers while an earlier report hangs, the reports of one
// account are bounded, and an observer that panics or ends its goroutine loses its
// own report alone.
// PREVENTS: one observer that blocks on a full disk stopping every operator, or
// ending the daemon.
// MUTATION: call the observer from add; the first case deadlocks the bubble. Drop
// Contain from deliver; the panic ends the test binary. Drop the restart in
// endWork; the reports after the ended goroutine are missing.
func TestRefusalObserverNeverHoldsACommand(t *testing.T) {
	commandPanics()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Run("hangs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			release := make(chan struct{})
			calls := 0
			d := kioskDispatcher(t, kioskDone, func(RefusedCommand) {
				<-release
				calls++
			})
			_, err := d.Dispatch(kioskCaller(), "request kiosk name edge-01 run")
			require.Error(t, err)
			synctest.Wait() // The worker holds the first report.
			_, err = d.Dispatch(kioskCaller(), kioskResetLine)
			require.NoError(t, err, "a hanging observer held another command")

			const lost = 3
			for range refusalAccountMax + lost {
				d.ReportRefusedLine(kioskCaller(), kioskResetLine, RefusalLine)
			}
			d.refusals.mu.Lock()
			assert.Len(t, d.refusals.waiting, refusalAccountMax)
			assert.Equal(t, uint64(lost), d.refusals.lost)
			d.refusals.mu.Unlock()

			close(release)
			synctest.Wait()
			assert.Equal(t, refusalAccountMax+1, calls)
		})
	})
	for _, defect := range []struct {
		name string
		end  func()
	}{
		{"panics", func() { panic("BUG: a test observer that panics") }},
		{"ends its goroutine", runtime.Goexit},
	} {
		t.Run(defect.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				d := kioskDispatcher(t, kioskDone, func(RefusedCommand) {
					calls++
					if calls == 1 {
						defect.end()
					}
				})
				for range 3 {
					d.ReportRefusedLine(kioskCaller(), kioskResetLine, RefusalLine)
				}
				synctest.Wait()
				assert.Equal(t, 3, calls)
			})
		})
	}
}

// TestRefusalObserverOfAProviderLine asks what is reported when a protocol
// provider would answer the line.
//
// Method: `show rib testproto` selects a provider whose hidden command nothing
// holds, and then that hidden command exists and an operator types it.
//
// VALIDATES: the first is reported to the command typed, as `unavailable`, because
// the line has no fault. The second is reported as `endpoint`.
// PREVENTS: a record that blames the operator for a plugin that is not there.
// MUTATION: drop handoff.kind from providerAnswer, or the one beside
// hiddenProviderRefusal; the case reads `line`.
func TestRefusalObserverOfAProviderLine(t *testing.T) {
	commandPanics()
	for _, tt := range []struct {
		name, line, path string
		held             bool // something holds the provider's hidden command
		kind             RefusalKind
	}{
		{"absent provider", "show rib testproto", forwardCommand, false, RefusalUnavailable},
		{"hidden command typed by an operator", forwardEngineRPC, forwardEngineRPC, true, RefusalEndpoint},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, own := openForwardCommand(t)
			registerForwardProvider(t, forwardEngineRPC)
			var got []RefusedCommand
			observe := func(refused RefusedCommand) { got = append(got, refused) }
			d.Lookup(forwardCommand).ObserveRefusal = observe
			if tt.held {
				require.NoError(t, d.RegisterWithOptions(forwardEngineRPC, kioskDone, "the provider's hidden command", RegisterOptions{ObserveRefusal: observe}))
			}
			synctest.Test(t, func(t *testing.T) {
				_, err := d.Dispatch(operatorContext(), tt.line)
				require.Error(t, err)
				synctest.Wait()
			})
			require.Len(t, got, 1)
			assert.Equal(t, tt.path, got[0].Path)
			assert.Equal(t, tt.kind, got[0].Kind)
			assert.Zero(t, own.Load())
		})
	}
}

// TestRefusalCarriesItsOwnTime asks which time a report that waited holds.
//
// Method: the observer holds the first report while the clock of the synctest
// bubble moves on by an hour, so nothing waits in real time.
//
// VALIDATES: each report holds the time of its refusal, in UTC, and not the time
// the observer got it.
// PREVENTS: an audit log that lists a refusal at the hour a slow disk recovered.
// MUTATION: drop RefusedAt from reportRefusal, or set it in deliver.
func TestRefusalCarriesItsOwnTime(t *testing.T) {
	commandPanics()
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var got []RefusedCommand
		d := kioskDispatcher(t, kioskDone, func(refused RefusedCommand) {
			<-release
			got = append(got, refused)
		})
		first := time.Now()
		d.ReportRefusedLine(kioskCaller(), kioskResetLine, RefusalLine)
		<-time.After(time.Minute)
		second := time.Now()
		_, err := d.Dispatch(kioskCaller(), "request kiosk name edge-01 run")
		require.Error(t, err)
		<-time.After(time.Hour)

		close(release)
		synctest.Wait()
		require.Len(t, got, 2)
		assert.WithinDuration(t, first, got[0].RefusedAt, 0)
		assert.WithinDuration(t, second, got[1].RefusedAt, 0)
		assert.Equal(t, time.UTC, got[1].RefusedAt.Location())
	})
}

// overflowEvents answers the events about lost reports that the bus holds.
func overflowEvents() []report.Issue {
	return slices.DeleteFunc(report.Errors(0), func(issue report.Issue) bool { return issue.Subject != refusalObserverSubject })
}

// TestRefusalQueueSharesItsRoomAndSaysWhatItDrops asks who loses reports when an
// observer is slow, and what the operator reads about it.
//
// Method: the observer takes one report for each token, so the test holds the
// queue full, frees one place at a time, and empties it. The clock is the one of
// the synctest bubble.
//
// VALIDATES: one account holds at most its share, and so do the callers with no
// name together; the queue is bounded for all; the first loss is logged once with
// its account until the queue was empty, then the number lost; and the bus holds
// one event for a window however often the queue fills.
// PREVENTS: one account that hides the refusal of another, and one that empties
// the ring behind `ze show errors`.
// MUTATION: drop the share from hasRoomFor; the other accounts lose reports. Reset
// lost in take; each freed place logs a first loss. Call RaiseErrorFix in place of
// RaiseErrorFixOnce; the second overflow adds an event.
func TestRefusalQueueSharesItsRoomAndSaysWhatItDrops(t *testing.T) {
	commandPanics()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var log bytes.Buffer
	captured := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn}))
	t.Cleanup(SetLogger(func() *slog.Logger { return captured }))
	// The line about the first loss alone names an account.
	firstLosses := func() int { return strings.Count(log.String(), " account=") }

	const greedy = "greedy" // The account that repeats its refused line.
	synctest.Test(t, func(t *testing.T) {
		tokens := make(chan struct{})
		delivered := map[string]int{}
		d := kioskDispatcher(t, kioskDone, func(refused RefusedCommand) {
			<-tokens
			delivered[refused.Username]++
		})
		refuse := func(account string, count int) {
			for range count {
				d.ReportRefusedLine(&CommandContext{Username: account}, kioskResetLine, RefusalLine)
			}
		}
		// takeOne lets the observer finish the report it holds, and the worker
		// hands it the next one.
		takeOne := func() {
			tokens <- struct{}{}
			synctest.Wait()
		}
		drain := func() {
			for d.refusals.working {
				takeOne()
			}
		}

		refuse("holder", 1)
		synctest.Wait() // The observer holds this report, so none leaves the queue.
		refuse(greedy, refusalAccountMax+3)
		assert.Equal(t, 1, firstLosses())
		assert.Contains(t, log.String(), " account="+greedy+" ")
		refuse("", refusalAccountMax+1)
		refuse("third", refusalAccountMax)
		refuse("fourth", refusalAccountMax)
		assert.Len(t, d.refusals.waiting, refusalQueueMax)
		refuse("fifth", 1)
		assert.Equal(t, uint64(5), d.refusals.lost)

		const freed = 3
		for range freed {
			takeOne()
			refuse(greedy, 2)
		}
		assert.Equal(t, 1, firstLosses(), "a freed place was read as an empty queue:\n%s", log.String())
		require.Len(t, overflowEvents(), 1)
		event := overflowEvents()[0]
		assert.Equal(t, diagnostic.CodeDoctorInternalDefect, event.Code)
		assert.Equal(t, hungHandlerFix, event.Fix)
		assert.Contains(t, event.Message, kioskReset)

		drain()
		// Each of the freed places took one of the two reports sent for it.
		assert.Contains(t, log.String(), "lost="+strconv.Itoa(5+freed)+" ")
		assert.Equal(t, map[string]int{
			"holder": 1, greedy: refusalAccountMax + freed, "": refusalAccountMax,
			"third": refusalAccountMax, "fourth": refusalAccountMax,
		}, delivered)

		overflow := func() {
			refuse(greedy, 1)
			synctest.Wait()
			refuse(greedy, refusalAccountMax+1)
			drain()
		}
		overflow()
		assert.Equal(t, 2, firstLosses(), "a loss after an empty queue is a new one")
		assert.Len(t, overflowEvents(), 1, "one event for a window")
		<-time.After(rpc.ReportRaiseWindow)
		overflow()
		assert.Len(t, overflowEvents(), 2)
	})
}

// TestObserverIsDeclaredInTheRegistration asks how a command gets its observer and
// what one without it answers.
//
// VALIDATES: both loaders hand the registration's observer to the command, and a
// command that declares none answers a refused line as before.
// PREVENTS: a declared observer that is never called.
// MUTATION: drop ObserveRefusal from LoadBuiltins, or from
// LoadBuiltinsWithAliases.
func TestObserverIsDeclaredInTheRegistration(t *testing.T) {
	const wire, path = "ze-test:kiosk-loaded", "request kiosk-loaded"
	declared := []RPCRegistration{{WireMethod: wire, Handler: kioskDone, ObserveRefusal: func(RefusedCommand) {}}}
	tree := &command.Node{Children: map[string]*command.Node{}}
	t.Cleanup(SwapBuiltinRPCs(declared))
	for name, load := range map[string]func(*Dispatcher) error{
		"LoadBuiltins": func(d *Dispatcher) error {
			return LoadBuiltins(d, map[string]string{wire: path}, nil, nil, nil, tree)
		},
		"LoadBuiltinsWithAliases": func(d *Dispatcher) error {
			return LoadBuiltinsWithAliases(d, declared, map[string][]string{wire: {path}}, nil, nil, nil, tree)
		},
	} {
		d := NewDispatcher()
		require.NoError(t, load(d), name)
		loaded := d.Lookup(path)
		require.NotNil(t, loaded, name)
		assert.NotNil(t, loaded.ObserveRefusal, name)
	}

	const line = "request kiosk name edge-01 run"
	silent := kioskDispatcher(t, kioskDone, nil)
	resp, err := silent.Dispatch(kioskCaller(), line)
	require.Error(t, err)
	observedRefusals(t, kioskDone, func(t *testing.T, d *Dispatcher) {
		observedResp, observedErr := d.Dispatch(kioskCaller(), line)
		require.Error(t, observedErr)
		assert.Equal(t, err.Error(), observedErr.Error())
		assert.Equal(t, resp, observedResp)
	})
}

func TestWaitRefusals(t *testing.T) {
	var nilDisp *Dispatcher
	require.NoError(t, nilDisp.WaitRefusals(context.Background()))

	started := make(chan struct{})
	release := make(chan struct{})
	var delivered []RefusedCommand
	d := kioskDispatcher(t, kioskDone, func(refused RefusedCommand) {
		close(started)
		<-release
		delivered = append(delivered, refused)
	})
	require.NoError(t, d.WaitRefusals(context.Background()), "idle WaitRefusals")

	d.ReportRefusedLine(kioskCaller(), kioskResetLine, RefusalAuthorization)
	<-started

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, d.WaitRefusals(cancelCtx), context.Canceled)

	waitDone := make(chan error, 1)
	go func() { waitDone <- d.WaitRefusals(context.Background()) }()
	close(release)
	require.NoError(t, <-waitDone)
	require.Len(t, delivered, 1)
	assert.Equal(t, kioskReset, delivered[0].Path)
	require.NoError(t, d.WaitRefusals(context.Background()))
}
