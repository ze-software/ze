// Design: docs/architecture/plugin/rib-storage-design.md -- a selected refresh waits for the sent event of the End-of-RIB.
// Related: rib_selected_first.go -- noteBegin, sentEventOwed, postponeRefreshLocked
// Related: rib_selected_refresh_configured.go -- bindSelectedRefresh, replayConfiguredSent
package rib

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	bgpformat "github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	sentEventOwner   uint64 = 1191
	sentEventSession uint64 = 2191

	wireBoRR       = "BoRR"
	wireEoRR       = "EoRR"
	wireConfigured = "configured"
	wireReady      = "ready"
)

var sentEventPeer = netip.MustParseAddr("192.0.2.191")

// sentEventEngine stands for the engine toward one ordinary destination. The reactor
// wrote one configured route on the session. bgp-rib learns of it, and of the
// End-of-RIB, only when the test delivers the sent events.
type sentEventEngine struct {
	t      *testing.T
	rib    *RIBManager
	native bool // structured events, or the JSON events of a forked bgp-rib

	mu sync.Mutex
	// gracefulRestart refuses a BoRR until endOfRIB is true. plain is a neighbor
	// without enhanced route refresh. manual leaves the End-of-RIB to the test;
	// otherwise it leaves with the readiness report.
	gracefulRestart, plain, manual, endOfRIB bool
	// wire is what the neighbor was sent, and the readiness report between.
	wire []string
	// raised counts the selected-output warnings, and cleared the reports that they ended.
	raised, cleared int
	// broken fails every route batch and BoRR while it is set. writing is how long a
	// route batch is on its way.
	broken  error
	writing time.Duration
}

// newSentEventEngine binds the refresh of a real RIB through bindSelectedRefresh, as
// the runtime does. It MUST run in a synctest bubble: the waits are the worker's own.
func newSentEventEngine(t *testing.T, native bool, set func(e *sentEventEngine)) *sentEventEngine {
	t.Helper()
	family.RegisterTestFamilies()
	r := newTestRIBManager(t)
	t.Cleanup(r.shutdownReceivedSources)
	e := &sentEventEngine{t: t, rib: r, native: native, gracefulRestart: true}
	set(e)
	d, err := newSelectedDispatch(t.Context(), func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		if err := e.write(); err != nil {
			return nil, err
		}
		if input.Refresh {
			e.put("replay")
		} else {
			e.put("route")
		}
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, func(context.Context, string, uint64) error {
		e.put(wireReady)
		if !e.manual {
			e.leaveEndOfRIB()
		}
		return nil
	}, func(_ context.Context, cause error) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		if cause != nil {
			e.raised++
		} else {
			e.cleared++
		}
		return nil
	})
	require.NoError(t, err)
	r.selectedDispatch = d
	require.NoError(t, r.bindSelectedRefresh(d, e.marker))
	require.NoError(t, d.setRefreshWriters(e.marker, func(work context.Context, input rpc.SelectRefreshInput, state *selectedConfiguredRefresh) error {
		return r.replayConfiguredSent(work, input, state, func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			e.put(wireConfigured)
			return &rpc.UpdateRouteOutput{Announced: 1}, nil
		})
	}))
	return e
}

// write passes the time of one route batch, and answers why it does not leave.
func (e *sentEventEngine) write() error {
	e.mu.Lock()
	writing := e.writing
	e.mu.Unlock()
	time.Sleep(writing) // sleep(test-clock): advance synctest bubble clock for one route batch
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.broken
}

// fail makes every route batch and BoRR fail with cause, and lets them leave for nil.
func (e *sentEventEngine) fail(cause error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.broken = cause
}

// reports answers how often the warning was raised and cleared, once every worker is idle.
func (e *sentEventEngine) reports() (raised, cleared int) {
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.raised, e.cleared
}

// requireWaitingRefresh requires that the refresh waits for its sent event, and that the
// status names nothing else. The doctor has no finding.
func (e *sentEventEngine) requireWaitingRefresh() {
	e.t.Helper()
	sent := e.sent()
	require.Contains(e.t, sent, wireBoRR)
	require.NotContains(e.t, sent, wireEoRR)
	status := e.rib.selectedDispatch.unsettledStatus()
	require.Len(e.t, status, 1)
	require.Equal(e.t, errRefreshEventsPending.Error(), status[0].Failure)
	require.Empty(e.t, e.rib.selectedDispatch.doctorFailures())
}

func (e *sentEventEngine) put(sent string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.wire = append(e.wire, sent)
}

// sent answers what the neighbor was sent once every worker is idle.
func (e *sentEventEngine) sent() []string {
	synctest.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.wire)
}

func (e *sentEventEngine) leaveEndOfRIB() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.endOfRIB = true
}

func (e *sentEventEngine) marker(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.broken != nil {
		return nil, e.broken
	}
	output := selectedRefreshReceipt(input)
	if e.plain {
		output.Outcome = rpc.SelectedRefreshNotNegotiated
		return output, nil
	}
	if input.Action == rpc.SelectedRefreshEnd {
		e.wire = append(e.wire, wireEoRR)
		return output, nil
	}
	if e.gracefulRestart && !e.endOfRIB {
		output.Outcome, output.FailureCause = rpc.SelectedRefreshOutcomeUnspecified, rpc.SelectedFailureEndOfRIBNotSent
		refusal := output.Err()
		return output, refusal
	}
	e.wire = append(e.wire, wireBoRR)
	return output, nil
}

func (e *sentEventEngine) up() {
	e.t.Helper()
	earlyRefreshState(e.t, e.rib, e.native, true, sentEventPeer, sentEventOwner, sentEventSession, true)
}

// ask delivers a ROUTE-REFRESH of the neighbor for IPv4 unicast.
func (e *sentEventEngine) ask() {
	e.t.Helper()
	ordinaryRefresh(e.t, e.rib, e.native, sentEventPeer, sentEventOwner, sentEventSession, true, family.IPv4Unicast)
}

// applyConfigured delivers the sent event of the configured route.
func (e *sentEventEngine) applyConfigured() {
	e.t.Helper()
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}
	nlri := []byte{24, 198, 51, 100}
	input := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true}
	if !e.native {
		e.rib.handleSent(&Event{
			PeerOwner: sentEventOwner, DestinationSession: sentEventSession,
			Message:       &MessageInfo{Type: rpc.EventKindSent, ID: 3191},
			Peer:          mustMarshal(e.t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: sentEventPeer.String(), AS: 65002}}),
			RawAttributes: hex.EncodeToString(attrs),
			RawNLRI:       map[family.Family]string{family.IPv4Unicast: hex.EncodeToString(nlri)},
			RouteMeta:     map[string]any{bgptypes.SourceLocalMeta: true, bgptypes.ConfigStaticMeta: true},
			PrePolicy:     input,
		})
		return
	}
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(e.t, err)
	update := wireu.NewWireUpdate(buildTestIPv4UpdateBody(nil, attrs, nlri), encoding)
	parsed, err := update.Attrs()
	require.NoError(e.t, err)
	e.rib.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: sentEventPeer.String(), PeerOwner: sentEventOwner, DestinationSession: sentEventSession, MessageID: 3191,
		RawMessage: &bgptypes.RawMessage{WireUpdate: update, AttrsWire: parsed, SourceLocal: true, ConfigStatic: true, PrePolicy: input},
	})
}

// applyEndOfRIB delivers the sent event of the End-of-RIB.
func (e *sentEventEngine) applyEndOfRIB() {
	marker := []byte{0, 0, 0, 0}
	if !e.native {
		e.rib.handleSent(&Event{PeerOwner: sentEventOwner, DestinationSession: sentEventSession, RawUpdateBytes: marker})
		return
	}
	e.rib.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: sentEventPeer.String(), PeerOwner: sentEventOwner, DestinationSession: sentEventSession,
		RawMessage: &bgptypes.RawMessage{WireUpdate: wireu.NewWireUpdate(marker, 0)},
	})
}

// eventsSettled asks for the settlement that a change of an export policy asks for.
func (e *sentEventEngine) eventsSettled() error {
	d := e.rib.selectedDispatch
	return d.settleOwed(e.t.Context(), d.admittedDestinations(), d.eventsSettledLocked)
}

// TestRefreshWaitsForSentConfiguredRoute lets the engine accept the BoRR of an ordinary
// neighbor while bgp-rib has not applied the sent event of a configured route.
//
// VALIDATES: no EoRR leaves before that route is in the answer, with and without graceful
// restart, on both delivery rails. The neighbor gets one BoRR. Meanwhile the readiness
// report and a new route leave, and an event settlement ends. The answer follows the
// sent event of the End-of-RIB within one second.
// PREVENTS: an EoRR on which the neighbor removes a configured route that it holds, and
// that nothing sends again.
// Break: in refreshStep, never return errRefreshEventsPending.
func TestRefreshWaitsForSentConfiguredRoute(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, gracefulRestart := range []bool{false, true} {
			t.Run(fmt.Sprintf("native=%t, graceful restart=%t", native, gracefulRestart), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					e := newSentEventEngine(t, native, func(e *sentEventEngine) { e.gracefulRestart = gracefulRestart })
					e.ask()
					e.up()
					start := []string{wireBoRR, wireReady}
					if gracefulRestart {
						start = []string{wireReady, wireBoRR}
					}
					require.Equal(t, start, e.sent())
					time.Sleep(2500 * time.Millisecond)
					require.Equal(t, start, e.sent(), "the sent event of the configured route is still on its way")

					before := time.Now()
					require.NoError(t, e.eventsSettled())
					require.Equal(t, before, time.Now(), "an event settlement waited for the refresh")
					route := selectedDispatchRoute(19, 0x1191)
					require.NoError(t, e.rib.selectedDispatch.publish(&route))
					require.Equal(t, append(slices.Clone(start), "route"), e.sent(), "the refresh holds back no route")

					e.applyConfigured()
					e.applyEndOfRIB()
					time.Sleep(time.Second)
					whole := append(slices.Clone(start), "route", "replay", wireConfigured, wireEoRR)
					require.Equal(t, whole, e.sent())
					time.Sleep(time.Minute)
					require.Equal(t, whole, e.sent(), "one answer")
				})
			})
		}
	}
}

// TestRefreshIsAnsweredWithoutSentEndOfRIB delivers no sent event of the End-of-RIB: it
// left as a raw packet, or manual-eor withheld it on a session without graceful restart.
//
// VALIDATES: the neighbor is answered 10 seconds after its BoRR, with no second BoRR. The
// caller of `request bgp rib refresh-selected` is answered then too, within its 30
// seconds. A later refresh of the same session is answered at once.
// PREVENTS: a neighbor that is never answered, and one that waits at each refresh.
// Break: in sentEventOwed, drop the test of wait.until for "never answered"; in noteBegin,
// drop the startingLocked test for "answered at once".
func TestRefreshIsAnsweredWithoutSentEndOfRIB(t *testing.T) {
	whole := []string{wireBoRR, wireConfigured, wireEoRR}
	for _, gracefulRestart := range []bool{false, true} {
		t.Run(fmt.Sprintf("graceful restart=%t", gracefulRestart), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newSentEventEngine(t, true, func(e *sentEventEngine) { e.gracefulRestart = gracefulRestart })
				e.up()
				require.Equal(t, []string{wireReady}, e.sent())
				e.ask()
				e.applyConfigured()
				time.Sleep(9500 * time.Millisecond)
				require.Equal(t, []string{wireReady, wireBoRR}, e.sent())

				command, cancel := context.WithTimeout(t.Context(), rpc.CancellableRequestTimeout)
				defer cancel()
				_, err := e.rib.refreshSelected(command, boundFamilyRequest{peer: sentEventPeer, owner: sentEventOwner,
					session: sentEventSession, family: family.IPv4Unicast})
				require.NoError(t, err)
				require.Equal(t, append([]string{wireReady}, whole...), e.sent(), "the command joined the refresh that waits")

				time.Sleep(time.Minute)
				before := time.Now()
				e.ask()
				require.Equal(t, append(append([]string{wireReady}, whole...), whole...), e.sent())
				require.Equal(t, before, time.Now())
			})
		})
	}
}

// TestRefreshAfterLateEndOfRIB withholds the End-of-RIB for a minute, as manual-eor does,
// on a session with graceful restart. A route is configured in that minute.
//
// VALIDATES: nothing of the refresh leaves before the End-of-RIB. The refresh then waits
// for the sent event as it does at the start of a session, and is answered without one.
// PREVENTS: an EoRR that leaves out what was sent just before a late End-of-RIB, because
// the session is old.
// Break: in noteBegin, ignore that the BoRR was refused before.
func TestRefreshAfterLateEndOfRIB(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(fmt.Sprintf("sent event=%t", published), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newSentEventEngine(t, true, func(e *sentEventEngine) { e.manual = true })
				e.up()
				e.ask()
				time.Sleep(time.Minute)
				require.Equal(t, []string{wireReady}, e.sent())

				e.leaveEndOfRIB()
				time.Sleep(2500 * time.Millisecond)
				require.Equal(t, []string{wireReady, wireBoRR}, e.sent())
				e.applyConfigured()
				if published {
					e.applyEndOfRIB()
					time.Sleep(time.Second)
				} else {
					time.Sleep(5 * time.Second)
					require.Equal(t, []string{wireReady, wireBoRR}, e.sent())
					time.Sleep(5 * time.Second)
				}
				require.Equal(t, []string{wireReady, wireBoRR, wireConfigured, wireEoRR}, e.sent())
			})
		})
	}
}

// TestRefreshThatWaitsForNoSentEvent asks at the start of a session where the wait has no
// use: the neighbor has no enhanced route refresh, or bgp-rib joined the running session.
//
// VALIDATES: the answer leaves at once. Without enhanced route refresh it carries no
// marker, so the neighbor removes nothing.
// PREVENTS: a refresh that is delayed for an event that changes nothing or never comes.
// Break: in noteBegin, drop the outcome test for the first case; in settlePeerTransition,
// drop the noteAttached call for the second.
func TestRefreshThatWaitsForNoSentEvent(t *testing.T) {
	t.Run("no enhanced route refresh", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newSentEventEngine(t, true, func(e *sentEventEngine) { e.plain = true })
			e.up()
			require.Equal(t, []string{wireReady}, e.sent())
			before := time.Now()
			e.applyConfigured()
			e.ask()
			require.Equal(t, []string{wireReady, wireConfigured}, e.sent())
			require.Equal(t, before, time.Now())
		})
	})
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("attached to a running session, native=%t", native), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newSentEventEngine(t, native, func(e *sentEventEngine) { e.endOfRIB = true })
				selectedRefreshState(t, e.rib, native, sentEventPeer, sentEventOwner, sentEventSession)
				require.Equal(t, []string{wireReady}, e.sent())
				before := time.Now()
				e.applyConfigured()
				e.ask()
				require.Equal(t, []string{wireReady, wireBoRR, wireConfigured, wireEoRR}, e.sent())
				require.Equal(t, before, time.Now())
			})
		})
	}
}

// TestRefreshAskedAgainWhileItWaits asks a second time between the BoRR and the answer.
//
// VALIDATES: the neighbor gets one BoRR, one answer and one EoRR for both requests.
// PREVENTS: a second refresh, or an EoRR for each request.
// Break: in requestRefreshTarget, queue a family that is queued already.
func TestRefreshAskedAgainWhileItWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newSentEventEngine(t, true, func(*sentEventEngine) {})
		e.up()
		require.Equal(t, []string{wireReady}, e.sent())
		e.ask()
		require.Equal(t, []string{wireReady, wireBoRR}, e.sent())
		e.ask()
		time.Sleep(1500 * time.Millisecond)
		e.ask()
		e.applyConfigured()
		e.applyEndOfRIB()
		time.Sleep(time.Minute)
		require.Equal(t, []string{wireReady, wireBoRR, wireConfigured, wireEoRR}, e.sent())
	})
}

// TestPrefixRequestPassesWaitingRefresh asks for one prefix, as the reactor does before
// it sends a direct withdrawal, while a refresh of the same destination waits.
//
// VALIDATES: the prefix is written and the command answers at once. The refresh still
// waits: for the sent event of the End-of-RIB, or for a withheld End-of-RIB.
// PREVENTS: a direct withdrawal that is held for 10 seconds or more, while the neighbor
// forwards to a prefix that is gone.
// Break: in refreshSelected, wait with barrierDestinations for a prefix request too.
func TestPrefixRequestPassesWaitingRefresh(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("End-of-RIB withheld=%t", manual), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newSentEventEngine(t, true, func(e *sentEventEngine) { e.manual = manual })
				route := selectedDispatchRoute(20, 0x1192)
				require.NoError(t, e.rib.selectedDispatch.publish(&route))
				e.up()
				e.ask()
				before := e.sent()
				require.NotContains(t, before, wireEoRR)

				start := time.Now()
				command, cancel := context.WithTimeout(t.Context(), rpc.CancellableRequestTimeout)
				defer cancel()
				answer, err := e.rib.refreshSelected(command, boundFamilyRequest{peer: sentEventPeer, owner: sentEventOwner,
					session: sentEventSession, family: family.IPv4Unicast, prefixes: []advertiseKey{route.key}})
				require.NoError(t, err)
				require.Equal(t, true, answer["settled"])
				require.Equal(t, start, time.Now(), "the command waited for a refresh it did not ask for")
				require.Equal(t, append(slices.Clone(before), "route"), e.sent(), "one ordinary write of the prefix")
			})
		})
	}
}

// TestWaitForSentEventIsNoFault reads what Ze reports while a refresh waits.
//
// VALIDATES: the status names the wait. No warning is raised and the doctor has no
// finding. A real failure that comes meanwhile is raised at once.
// PREVENTS: a warning at the start of each session that asks for a refresh, and a real
// failure that is held back for the raise window which that warning started.
// Break: in faultLocked, drop the errRefreshEventsPending test.
func TestWaitForSentEventIsNoFault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newSentEventEngine(t, true, func(*sentEventEngine) {})
		e.up()
		e.ask()
		time.Sleep(2500 * time.Millisecond)
		require.NotContains(t, e.sent(), wireEoRR)
		d := e.rib.selectedDispatch
		status := d.unsettledStatus()
		require.Len(t, status, 1)
		require.Contains(t, status[0].Failure, errRefreshEventsPending.Error())
		require.Empty(t, d.doctorFailures())
		raised := func() int {
			synctest.Wait()
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.raised
		}
		require.Zero(t, raised())

		d.mu.Lock()
		d.destinations[selectedDestinationID{peer: sentEventPeer, session: sentEventSession}].failure = errors.New("controlled output failure")
		d.signalReportLocked()
		d.mu.Unlock()
		require.Equal(t, 1, raised())
	})
}

// TestWaitingRefreshKeepsRealFailure fails every route batch, while a refresh of the same
// destination waits for its sent event and is tried each second, and after that wait.
//
// VALIDATES: the warning is raised once and is not cleared, also while the next batch is
// on its way, and when the wait ends and the refresh goes on. The status and the doctor
// name the real failure. The warning is cleared once when the batches leave again.
// PREVENTS: a real failure that the wait or its end hides: its warning ends, and the
// next raise waits for a minute.
// Break: in run, store the reason of the wait over a real failure too; for the end of the
// wait, let a refresh that only began end the failure.
func TestWaitingRefreshKeepsRealFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newSentEventEngine(t, true, func(e *sentEventEngine) { e.writing = 100 * time.Millisecond })
		e.up()
		require.Equal(t, []string{wireReady}, e.sent())
		e.ask()
		e.requireWaitingRefresh()

		broken := errors.New("controlled output failure")
		e.fail(broken)
		route := selectedDispatchRoute(21, 0x1193)
		require.NoError(t, e.rib.selectedDispatch.publish(&route))
		time.Sleep(5 * time.Second)
		require.NotContains(t, e.sent(), wireEoRR, "the refresh still waits")
		raised, cleared := e.reports()
		require.Equal(t, 1, raised)
		require.Zero(t, cleared, "the failure never ended")
		status := e.rib.selectedDispatch.unsettledStatus()
		require.Len(t, status, 1)
		require.Contains(t, status[0].Failure, broken.Error())
		findings := e.rib.selectedDispatch.doctorFailures()
		require.Len(t, findings, 1)
		require.Contains(t, findings[0].Message, broken.Error())

		e.applyEndOfRIB() // The wait ends, and the routes of the refresh fail too.
		time.Sleep(5 * time.Second)
		require.NotContains(t, e.sent(), wireEoRR)
		raised, cleared = e.reports()
		require.Equal(t, 1, raised)
		require.Zero(t, cleared, "the end of the wait did not end the failure")

		e.fail(nil)
		time.Sleep(2500 * time.Millisecond)
		require.Contains(t, e.sent(), wireEoRR)
		raised, cleared = e.reports()
		require.Equal(t, 1, raised)
		require.Equal(t, 1, cleared)
	})
}

// TestFailureBesideWaitingRefreshEnds ends a real failure while the refresh still waits:
// one of a route batch, and one of the BoRR of that refresh, with no route to send.
//
// VALIDATES: the warning is cleared once. The status names the wait again, and the doctor
// has no finding.
// PREVENTS: a failure that is reported for as long as the refresh waits, after its cause
// is gone.
// Break: in run, let an empty batch change the failure only when buildError is set.
func TestFailureBesideWaitingRefreshEnds(t *testing.T) {
	for _, marker := range []bool{false, true} {
		t.Run(fmt.Sprintf("BoRR fails=%t", marker), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newSentEventEngine(t, true, func(*sentEventEngine) {})
				e.up()
				require.Equal(t, []string{wireReady}, e.sent())
				if marker {
					e.fail(errors.New("controlled output failure"))
					e.ask()
				} else {
					e.ask()
					e.requireWaitingRefresh()
					e.fail(errors.New("controlled output failure"))
					route := selectedDispatchRoute(22, 0x1194)
					require.NoError(t, e.rib.selectedDispatch.publish(&route))
				}
				raised, cleared := e.reports()
				require.Equal(t, 1, raised)
				require.Zero(t, cleared)

				e.fail(nil)
				time.Sleep(2500 * time.Millisecond)
				e.requireWaitingRefresh()
				raised, cleared = e.reports()
				require.Equal(t, 1, raised)
				require.Equal(t, 1, cleared)
			})
		})
	}
}

// TestSourceReleaseConvergesBesideWaitingRefresh asks whether the last use of a source can
// be released, while a route is on its way to a neighbor whose refresh waits: for the sent
// event of the End-of-RIB, or for a withheld End-of-RIB.
//
// VALIDATES: the answer is that the output converges, which the source lease does not
// report. It is a failure once the route cannot leave.
// PREVENTS: doctor-bgp-selected-output for a source that is lost shortly after the start
// of another session, although every route leaves.
// Break: in sourceReleaseReady, count each failure of the destination as a real one.
func TestSourceReleaseConvergesBesideWaitingRefresh(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("End-of-RIB withheld=%t", manual), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newSentEventEngine(t, true, func(e *sentEventEngine) {
					e.manual, e.writing = manual, 100*time.Millisecond
				})
				e.up()
				require.Equal(t, []string{wireReady}, e.sent())
				e.ask()
				require.NotContains(t, e.sent(), wireEoRR)
				d := e.rib.selectedDispatch
				status := d.unsettledStatus()
				require.Len(t, status, 1)
				require.NotEmpty(t, status[0].Failure, "the reason of the wait")

				route := selectedDispatchRoute(23, 0x1195)
				require.NoError(t, d.publish(&route))
				require.NotContains(t, e.sent(), "route", "it is on its way")
				require.ErrorIs(t, d.sourceReleaseReady(d.admittedDestinations()), errSelectedOutputConverging)

				e.fail(errors.New("controlled output failure"))
				time.Sleep(500 * time.Millisecond)
				err := d.sourceReleaseReady(d.admittedDestinations())
				require.ErrorContains(t, err, "controlled output failure")
				require.NotErrorIs(t, err, errSelectedOutputConverging)
			})
		})
	}
}

// TestWaitingRefreshIsNoFailedDestination reads ze_rib_selected_failed_destinations while
// a refresh waits for its sent event.
//
// VALIDATES: the metric is 0 during the wait, and 1 once a route batch fails.
// PREVENTS: an alert on the metric at the start of each session that asks for a refresh.
// Break: in updateSelectedMetrics, count every failure that is not nil.
func TestWaitingRefreshIsNoFailedDestination(t *testing.T) {
	previous := metricsPtr.Load()
	t.Cleanup(func() { metricsPtr.Store(previous) })
	synctest.Test(t, func(t *testing.T) {
		registry := metrics.NewPrometheusRegistry()
		SetMetricsRegistry(registry)
		e := newSentEventEngine(t, true, func(*sentEventEngine) {})
		scrape := func() string {
			e.rib.updateSelectedMetrics(metricsPtr.Load())
			answer := httptest.NewRecorder() // A server would leave goroutines in the bubble.
			registry.Handler().ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
			return answer.Body.String()
		}
		e.up()
		require.Equal(t, []string{wireReady}, e.sent())
		e.ask()
		e.requireWaitingRefresh()
		require.Contains(t, scrape(), `ze_rib_selected_failed_destinations{network_instance="default"} 0`)

		e.fail(errors.New("controlled output failure"))
		route := selectedDispatchRoute(24, 0x1196)
		require.NoError(t, e.rib.selectedDispatch.publish(&route))
		synctest.Wait()
		require.Contains(t, scrape(), `ze_rib_selected_failed_destinations{network_instance="default"} 1`)
	})
}

// negotiateRefresh delivers the negotiated event of the session of owner 703, as the
// engine writes it, with route refresh negotiated as kind.
func negotiateRefresh(e *endOfRIBEngine, kind string) {
	peer := netip.MustParseAddr(postponedTestPeer)
	e.rib.dispatchText(bgpformat.NewJSONEncoder("test").Negotiated(
		&plugin.PeerInfo{Address: peer, AddressStr: postponedTestPeer, PeerAS: rpc.RemoteASOf(65002), PeerOwner: postponedTestOwner},
		bgpformat.DecodedNegotiated{ASN4: true, RouteRefresh: kind, Families: []string{"ipv4/unicast"}}))
}

// unrecordedRouteRIB is postponedRefreshRIB whose engine accepts the BoRR of owner 703,
// while bgp-rib has no route of it: the sent events are behind the ROUTE-REFRESH.
func unrecordedRouteRIB(t *testing.T) *endOfRIBEngine {
	t.Helper()
	e := postponedRefreshRIB(t)
	e.endOfRIB[postponedTestOwner] = true
	e.rib.ribOut.ReleaseAndDeletePeer(postponedTestOwner)
	return e
}

// TestRefreshWithoutSelectingOwnerWaitsForSentEvent asks on a session whose routes and
// End-of-RIB the engine wrote after the request, where bgp-rib is not the selecting owner.
//
// VALIDATES: nothing leaves before the sent events are applied, on both delivery rails,
// also while bgp-rib defers its route selection. Then one BoRR, the route and one EoRR.
// PREVENTS: a BoRR and an EoRR with no route, on which the neighbor removes every
// configured route it was just sent.
// Break: in replayLegacyRefresh, drop the postponeForSentEvent call. For the deferral
// alone: in handleSelectionDeferralText, drop the noteRouteRefresh call.
func TestRefreshWithoutSelectingOwnerWaitsForSentEvent(t *testing.T) {
	for _, forked := range []bool{false, true} {
		for _, deferring := range []bool{false, true} {
			t.Run(fmt.Sprintf("forked=%t, deferring=%t", forked, deferring), func(t *testing.T) {
				e := unrecordedRouteRIB(t)
				if deferring {
					require.True(t, e.rib.selectionDefer.arm(e.clock, time.Hour,
						[]netip.Addr{netip.MustParseAddr("192.0.2.99")}, func(family.Family) {}, func() {}))
				}
				negotiateRefresh(e, routeRefreshEnhanced)
				e.refresh(forked)
				e.refresh(forked)
				e.after(time.Second)
				require.Zero(t, e.asked)
				require.Empty(t, e.wire[postponedTestOwner])

				resendRow(t, e.rib, postponedTestOwner, 0, 0, "198.51.100.0/24", 7031)
				e.deliverEndOfRIB(forked, postponedTestSession)
				e.after(0)
				whole := []string{peerMarkerBoRR, "route", peerMarkerEoRR}
				require.Equal(t, whole, e.wire[postponedTestOwner])

				e.refresh(forked)
				require.Equal(t, append(slices.Clone(whole), whole...), e.wire[postponedTestOwner], "a later refresh is answered at once")
			})
		}
	}
}

// TestClearRIBOutWaitsForSentEvent runs `clear bgp rib out` for a neighbor whose
// End-of-RIB is sent, while its sent event is not applied.
//
// VALIDATES: nothing leaves. The answer lists the family once as postponed, because the
// routes that Ze sent are not recorded yet, and counts no route. So does the answer of a
// second command. Once the event is applied, one BoRR, the route and one EoRR leave, and
// the next command is answered at once.
// PREVENTS: an EoRR on which the neighbor removes a route that Ze sent it after the
// command applied the queued events.
// Break: in resendFamiliesBracketed, drop the postponeForSentEvent call.
func TestClearRIBOutWaitsForSentEvent(t *testing.T) {
	e := postponedRefreshRIB(t)
	e.endOfRIB[postponedTestOwner] = true
	negotiateRefresh(e, routeRefreshEnhanced)
	clearOut := func() map[string]any {
		t.Helper()
		status, data, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		answer, ok := data.(map[string]any)
		require.True(t, ok)
		return answer
	}
	waits := []ribevents.PostponedRefresh{ribevents.NewPostponedRefresh(
		netip.MustParseAddr(postponedTestPeer), family.IPv4Unicast, ribevents.RefreshPostponedForSentRoutes)}
	require.Contains(t, waits[0].Reason, "has not recorded all the routes")
	for range 2 {
		answer := clearOut()
		require.Equal(t, waits, answer[ribevents.PostponedRefreshesKey])
		require.Equal(t, 0, answer["resent"])
		require.Equal(t, 0, answer["refused"])
	}
	require.Zero(t, e.asked)
	require.Empty(t, e.wire[postponedTestOwner])

	e.deliverEndOfRIB(false, postponedTestSession)
	e.after(0)
	whole := []string{peerMarkerBoRR, "route", peerMarkerEoRR}
	require.Equal(t, whole, e.wire[postponedTestOwner])

	answer := clearOut()
	require.NotContains(t, answer, ribevents.PostponedRefreshesKey)
	require.Equal(t, 1, answer["resent"])
	require.Equal(t, append(slices.Clone(whole), whole...), e.wire[postponedTestOwner])
}

// TestRefreshOfEndedSessionIsNotPostponed asks for a refresh on a session that ended after
// the command chose it, while the neighbor is already back on the next one.
//
// VALIDATES: `clear bgp rib out` lists no postponed family, and
// `clear bgp rib out-excluding-owner` says that the session ended.
// PREVENTS: an answer that promises a refresh which nothing keeps, and a repair for a
// neighbor that needs none.
// Break: in awaitsSentEvent, drop the replayDestinationHeldLocked test.
func TestRefreshOfEndedSessionIsNotPostponed(t *testing.T) {
	e := postponedRefreshRIB(t)
	e.endOfRIB[postponedTestOwner] = true
	negotiateRefresh(e, routeRefreshEnhanced)
	ended := replayDestination{peer: netip.MustParseAddr(postponedTestPeer), owner: postponedTestOwner, session: postponedTestSession - 1}

	resent, _, postponed, _ := e.rib.resendFamiliesBracketed(ended, []refreshFamily{{family: family.IPv4Unicast, routes: 1}})
	require.Zero(t, resent)
	require.Empty(t, postponed)
	require.Empty(t, e.rib.postponed.kept)

	var held []*refreshBracket
	_, err := e.rib.openExcludedRefresh(t.Context(), ended, family.IPv4Unicast, &held)
	require.True(t, isExcludedSessionEnded(err), "answered %v", err)
	require.Empty(t, e.wire[postponedTestOwner])
}

// TestRefreshWithoutSelectingOwnerWaitsOnce never delivers the sent event.
//
// VALIDATES: the neighbor is answered after 11 seconds, with one more BoRR that no route
// follows. Each later refresh of the session is answered at once, with one BoRR.
// PREVENTS: a neighbor that waits 11 seconds at every refresh of a session whose
// End-of-RIB a raw packet carried.
// Break: in attemptPostponedRefresh, drop the endSentEventWait call.
func TestRefreshWithoutSelectingOwnerWaitsOnce(t *testing.T) {
	e := unrecordedRouteRIB(t)
	negotiateRefresh(e, routeRefreshEnhanced)
	e.refresh(false)
	resendRow(t, e.rib, postponedTestOwner, 0, 0, "198.51.100.0/24", 7031)
	e.after(9 * time.Second)
	require.Empty(t, e.wire[postponedTestOwner])
	e.after(time.Second)
	require.Equal(t, []string{peerMarkerBoRR}, e.wire[postponedTestOwner])
	e.after(time.Second)
	first := []string{peerMarkerBoRR, peerMarkerBoRR, "route", peerMarkerEoRR}
	require.Equal(t, first, e.wire[postponedTestOwner])
	e.refresh(false)
	require.Equal(t, append(first, peerMarkerBoRR, "route", peerMarkerEoRR), e.wire[postponedTestOwner])
}

// TestRefreshWithoutSelectingOwnerThatDoesNotWait asks where the sent event changes
// nothing or cannot come.
//
// VALIDATES: a neighbor whose session negotiated plain route refresh is answered at once,
// also when an earlier session of it had enhanced route refresh. So is a neighbor whose
// session ran before bgp-rib joined it.
// PREVENTS: a refresh that is delayed for nothing.
// Break: in noteRouteRefresh, drop the delete for the first case; in awaitsSentEvent,
// drop the attached test for the second.
func TestRefreshWithoutSelectingOwnerThatDoesNotWait(t *testing.T) {
	t.Run("plain route refresh", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		e.plain = true
		negotiateRefresh(e, routeRefreshEnhanced)
		negotiateRefresh(e, "normal")
		e.refresh(false)
		require.Equal(t, []string{"route"}, e.wire[postponedTestOwner])
	})
	t.Run("attached to a running session", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		e.endOfRIB[postponedTestOwner] = true
		negotiateRefresh(e, routeRefreshEnhanced)
		e.rib.peerMeta[postponedTestOwner].attachedObserver = true
		e.refresh(false)
		require.Equal(t, []string{peerMarkerBoRR, "route", peerMarkerEoRR}, e.wire[postponedTestOwner])
	})
}
