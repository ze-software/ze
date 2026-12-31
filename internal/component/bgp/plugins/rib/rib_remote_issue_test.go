// Design: docs/architecture/route-selection.md -- bounded forked next-hop lookups
// Related: rib_remote.go -- the existing worker coalesces and clears lookup issues
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRemoteMetricWorkerRaisesAndClearsBothTransports proves repeated admission
// failures produce one registered warning and a successful feed clears it. The
// engine callback takes both locks, so a report sent under either cannot pass.
func TestRemoteMetricWorkerRaisesAndClearsBothTransports(t *testing.T) {
	for _, direct := range []bool{false, true} {
		name := "socket"
		if direct {
			name = "direct"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			clientSide, engineSide := net.Pipe()
			issues := make(chan rpc.ReportIssueInput, 4)
			var manager *RIBManager
			handle := func(_ context.Context, method string, body json.RawMessage) (json.RawMessage, error) {
				switch method {
				case rpc.MethodRouteMetrics:
					var input rpc.RouteMetricsInput
					if err := json.Unmarshal(body, &input); err != nil {
						return nil, err
					}
					if len(input.Addresses) != 0 {
						return nil, errors.New("controlled next-hop lookup failure")
					}
					return json.Marshal(rpc.RouteMetricsOutput{})
				case rpc.MethodReportIssue:
					if !manager.peerMu.TryLock() {
						return nil, errors.New("report called while peer admission is locked")
					}
					manager.peerMu.Unlock()
					if !manager.forkRIB.mu.TryLock() {
						return nil, errors.New("report called while remote metrics are locked")
					}
					manager.forkRIB.mu.Unlock()
					var issue rpc.ReportIssueInput
					if err := json.Unmarshal(body, &issue); err != nil {
						return nil, err
					}
					select {
					case issues <- issue:
						return json.RawMessage(`{}`), nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				default:
					return nil, errors.New("unexpected engine request")
				}
			}
			conn := clientSide
			serverDone := make(chan struct{})
			var engine *rpc.MuxConn
			if direct {
				bridge := rpc.NewDirectBridge()
				bridge.SetDeliverEvents(func([]string) error { return nil })
				bridge.SetDispatchRPC(handle)
				bridge.SetReady()
				conn = rpc.NewBridgedConn(clientSide, bridge)
				close(serverDone)
			} else {
				engine = rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
				go func() {
					defer close(serverDone)
					for request := range engine.Requests() {
						result, err := handle(ctx, request.Method, request.Params)
						if err != nil {
							if engine.SendError(ctx, request.ID, err.Error()) != nil {
								return
							}
						} else if engine.SendResult(ctx, request.ID, result) != nil {
							return
						}
					}
				}()
			}
			client := sdk.NewWithConn("bgp-rib", conn)
			manager = newRIBManager(client)
			manager.setupRemoteRIB(ctx)
			workerDone := make(chan struct{})
			t.Cleanup(func() {
				cancel()
				<-workerDone
				require.NoError(t, client.Close())
				if engine != nil {
					require.NoError(t, engine.Close())
				} else {
					require.NoError(t, engineSide.Close())
				}
				<-serverDone
			})
			go func() {
				defer close(workerDone)
				manager.runRemoteMetrics(ctx)
			}()
			path := locrib.Path{Source: bgpProtocolID, Instance: bgpLocRIBInstance,
				IsBGP: true, NextHop: netip.MustParseAddr("198.51.100.1")}
			for range 3 {
				distance := manager.forkRIB.prospectiveDistance(family.IPv4Unicast,
					netip.MustParsePrefix("10.48.0.0/24"), path)
				require.False(t, distance.Resolved)
			}
			for _, action := range []rpc.ReportAction{rpc.ReportRaise, rpc.ReportClear} {
				select {
				case issue := <-issues:
					require.Equal(t, action, issue.Action)
					require.Equal(t, codeRemoteMetricFailure, issue.Code)
					require.NotNil(t, diagnostic.Lookup(issue.Code))
					require.Contains(t, diagnostic.EventCodes(), issue.Code)
					if action == rpc.ReportRaise {
						require.Equal(t, rpc.ReportWarning, issue.Severity)
						require.Equal(t, "ze show doctor", issue.Fix)
					}
				case <-ctx.Done():
					t.Fatal("the metric worker did not raise and clear the lookup issue")
				}
			}
			select {
			case extra := <-issues:
				t.Fatalf("repeated failures produced an extra report: %+v", extra)
			default:
			}
		})
	}
}

// lateMetricWorker runs the metric worker over a pipe whose engine end the test
// answers by hand. One stored path has the next hop 198.51.100.1 and no election yet.
// next returns the next engine request. The caller MUST run in a synctest bubble, whose
// clock moves only while every goroutine waits.
func lateMetricWorker(t *testing.T) (ctx context.Context, manager *RIBManager, engine *rpc.MuxConn, next func() *rpc.Request) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine = rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	manager = newRIBManager(client)
	manager.setupRemoteRIB(ctx)
	const owner = uint64(1)
	purgeTestPeer(manager, owner, 11, netip.MustParseAddr("192.0.2.1"), 65001)
	manager.bgpPeers[owner].Insert(family.IPv4Unicast, makeAttrBytes([4]byte{198, 51, 100, 1}), ipv4Prefix(24, 10, 48, 0))
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		manager.runRemoteMetrics(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		_ = client.Close() //nolint:errcheck // the worker can have closed it
		require.NoError(t, engine.Close())
		<-workerDone
		manager.bgpPeers[owner].Release()
	})
	next = func() *rpc.Request {
		t.Helper()
		request, err := prospectiveMetricRequest(ctx, engine)
		require.NoError(t, err, "the metric worker ended its connection")
		return request
	}
	return ctx, manager, engine, next
}

// requireMetricPoll asserts that request polls the routing revision, so it names no
// next hop.
func requireMetricPoll(t *testing.T, request *rpc.Request) {
	t.Helper()
	require.Equal(t, rpc.MethodRouteMetrics, request.Method, "body %s", request.Params)
	var input rpc.RouteMetricsInput
	require.NoError(t, json.Unmarshal(request.Params, &input))
	require.Empty(t, input.Addresses)
}

// requireMetricIssue asserts that request reports the metric problem with action.
func requireMetricIssue(t *testing.T, request *rpc.Request, action rpc.ReportAction) {
	t.Helper()
	require.Equal(t, rpc.MethodReportIssue, request.Method, "body %s", request.Params)
	var issue rpc.ReportIssueInput
	require.NoError(t, json.Unmarshal(request.Params, &issue))
	require.Equal(t, action, issue.Action)
	require.Equal(t, codeRemoteMetricFailure, issue.Code)
	if action == rpc.ReportRaise {
		require.Equal(t, rpc.ReportWarning, issue.Severity, "a late answer is a warning, not a failed feed")
	}
}

// TestRemoteMetricLateAnswerKeepsTheFeed withholds the answer of the first poll past
// its deadline, then sends it, and answers the next poll with the SAME revision.
//
// VALIDATES: a late answer raises one warning and leaves the connection open. The next
// answered poll clears the warning, keeps the cached distances and asks for no next hop.
// PREVENTS: a stall of the engine ending a forked bgp-rib for good, and a poll that
// asks a loaded engine for every next hop again.
func TestRemoteMetricLateAnswerKeepsTheFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, manager, engine, next := lateMetricWorker(t)
		cached := netip.MustParseAddr("198.51.100.9")
		remote := manager.forkRIB
		remote.mu.Lock()
		remote.keepCostLocked(cached, igpcost.Distance{Resolved: true, Cost: 7})
		remote.keepProspectiveLocked(sharedMetricKey(cached), igpcost.Distance{Resolved: true, Cost: 7})
		remote.mu.Unlock()

		late := next()
		requireMetricPoll(t, late)
		raise := next()
		requireMetricIssue(t, raise, rpc.ReportRaise)
		require.NoError(t, engine.SendResult(ctx, late.ID, &rpc.RouteMetricsOutput{}))
		require.NoError(t, engine.SendOK(ctx, raise.ID))
		poll := next()
		requireMetricPoll(t, poll)
		require.NoError(t, engine.SendResult(ctx, poll.ID, &rpc.RouteMetricsOutput{}))

		// A selection would ask for the next hop of the stored path here.
		clearing := next()
		requireMetricIssue(t, clearing, rpc.ReportClear)
		require.NoError(t, engine.SendOK(ctx, clearing.ID))
		// The feed polls on, and does not report the same outage again.
		for range 2 {
			poll = next()
			requireMetricPoll(t, poll)
			require.NoError(t, engine.SendResult(ctx, poll.ID, &rpc.RouteMetricsOutput{}))
		}
		require.Nil(t, manager.feedFailure.Load())
		require.True(t, remote.igpDistanceCached(cached).Resolved, "a late poll dropped a distance that is still good")
		remote.mu.Lock()
		defer remote.mu.Unlock()
		require.Len(t, remote.prospective, 1, "a late poll dropped an answer that is still good")
	})
}

// TestRemoteMetricFailedLookupIsRetried refuses one next-hop lookup and answers another
// while a poll waits, then answers that poll with the SAME revision. So only the failed
// lookup can make the worker select again.
//
// VALIDATES: a failed lookup makes the next answered poll select the retained paths
// again, also after another lookup was answered, and the cached distances stay.
// PREVENTS: a path that a failed lookup excluded staying out until the next routing
// change.
func TestRemoteMetricFailedLookupIsRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, manager, engine, next := lateMetricWorker(t)
		resolved := &rpc.RouteMetricsOutput{Distances: []rpc.RouteMetric{{Resolved: true}}}
		poll := next()
		requireMetricPoll(t, poll)
		lookUp := func(addr string, answer func(id uint64) error) bool {
			found := make(chan bool, 1)
			go func() { found <- manager.igpDistance(netip.MustParseAddr(addr)).Resolved }()
			lookup := next()
			require.Equal(t, rpc.MethodRouteMetrics, lookup.Method)
			require.NoError(t, answer(lookup.ID))
			return <-found
		}
		require.False(t, lookUp("198.51.100.8", func(id uint64) error {
			return engine.SendError(ctx, id, "controlled lookup refusal")
		}))
		require.True(t, lookUp("198.51.100.9", func(id uint64) error {
			return engine.SendResult(ctx, id, resolved)
		}))
		require.False(t, manager.forkRIB.metricFailureActive())
		require.NoError(t, engine.SendResult(ctx, poll.ID, &rpc.RouteMetricsOutput{}))

		requireReselection(ctx, t, engine, next)
		require.True(t, manager.forkRIB.igpDistanceCached(netip.MustParseAddr("198.51.100.9")).Resolved,
			"the retry dropped a distance that is still good")
	})
}

// requireReselection answers the election of the stored path of lateMetricWorker: it
// asks for the next hop and installs the path. Then the worker clears the warning.
func requireReselection(ctx context.Context, t *testing.T, engine *rpc.MuxConn, next func() *rpc.Request) {
	t.Helper()
	request := next()
	for request.Method == rpc.MethodRouteMetrics {
		var input rpc.RouteMetricsInput
		require.NoError(t, json.Unmarshal(request.Params, &input))
		require.Equal(t, []string{"198.51.100.1"}, input.Addresses, "the answered poll did not select the retained path again")
		require.NoError(t, engine.SendResult(ctx, request.ID, &rpc.RouteMetricsOutput{Distances: []rpc.RouteMetric{{Resolved: true}}}))
		request = next()
	}
	require.Equal(t, rpc.MethodRouteInstall, request.Method, "the answered poll did not select the retained path again")
	require.NoError(t, engine.SendResult(ctx, request.ID, &rpc.RouteInstallOutput{Installed: 1}))
	clearing := next()
	requireMetricIssue(t, clearing, rpc.ReportClear)
	require.NoError(t, engine.SendOK(ctx, clearing.ID))
}

// TestRemoteMetricOutageEndsWithAChangedRevision leaves one poll unanswered and answers
// the next one with another revision. No lookup failed.
//
// VALIDATES: the first answer after an outage drops the cached distances and selects the
// retained paths again when the routing table changed meanwhile.
// PREVENTS: a distance of the time before the outage that stays in use after it.
func TestRemoteMetricOutageEndsWithAChangedRevision(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, manager, engine, next := lateMetricWorker(t)
		cached := netip.MustParseAddr("198.51.100.9")
		remote := manager.forkRIB
		remote.mu.Lock()
		remote.keepCostLocked(cached, igpcost.Distance{Resolved: true, Cost: 7})
		remote.keepProspectiveLocked(sharedMetricKey(cached), igpcost.Distance{Resolved: true, Cost: 7})
		remote.mu.Unlock()

		requireMetricPoll(t, next())
		raise := next()
		requireMetricIssue(t, raise, rpc.ReportRaise)
		require.NoError(t, engine.SendOK(ctx, raise.ID))
		poll := next()
		requireMetricPoll(t, poll)
		require.NoError(t, engine.SendResult(ctx, poll.ID, &rpc.RouteMetricsOutput{Revision: 5}))
		requireReselection(ctx, t, engine, next)
		require.False(t, remote.igpDistanceCached(cached).Resolved, "a changed revision kept an old distance")
		remote.mu.Lock()
		defer remote.mu.Unlock()
		require.NotContains(t, remote.prospective, sharedMetricKey(cached), "a changed revision kept an old answer")
	})
}

// silentRoute is the route of the requests that the engine leaves unanswered.
var silentRoute = netip.MustParsePrefix("10.20.0.0/24")

func silentRoutePath() locrib.Path {
	return locrib.Path{Source: bgpProtocolID, NextHop: netip.MustParseAddr("198.51.100.1"), IsBGP: true}
}

// TestUnansweredRouteInstallEndsThePlugin drops one route install or one route removal
// and answers every poll, so only that request is silent. The request leaves through the
// sink of a RIB, or through the sink that ensureForkSink makes for a VRF with no BGP.
//
// VALIDATES: after 60 seconds the plugin keeps the cause, sends the error report and
// closes the connection. The request is sent once, whatever the sink tries.
// PREVENTS: a bgp-rib that waits for ever for a request which the engine dropped, and a
// second copy of a batch that overtakes a later change of the same route.
func TestUnansweredRouteInstallEndsThePlugin(t *testing.T) {
	t.Run("install", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, manager, engine, _ := lateMetricWorker(t)
			requireSilentRequestEndsThePlugin(ctx, t, engine, manager.feedFailure, rpc.MethodRouteInstall,
				"route table 254: the engine did not answer a route install for 1m0s",
				func() { manager.insertLocRIB(family.IPv4Unicast, silentRoute, silentRoutePath(), nil) })
		})
	})
	t.Run("remove", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, manager, engine, _ := lateMetricWorker(t)
			requireSilentRequestEndsThePlugin(ctx, t, engine, manager.feedFailure, rpc.MethodRouteRemove,
				"route table 254: the engine did not answer a route remove for 1m0s",
				func() { manager.removeLocRIB(family.IPv4Unicast, silentRoute) })
		})
	})
	t.Run("VRF_with_no_BGP", func(t *testing.T) {
		// ensureForkSink makes a sink only in a process with no Loc-RIB of its own.
		if locrib.DefaultTables() != nil {
			runTestForked(t)
			return
		}
		synctest.Test(t, func(t *testing.T) {
			ctx, manager, engine, _ := lateMetricWorker(t)
			rp := newRIBPlugin(ctx, manager.plugin, false)
			ctrl := newL3VPNPEController(rp)
			t.Cleanup(ctrl.cancel)
			sink, made, err := ctrl.ensureForkSink(1007)
			require.NoError(t, err)
			require.True(t, made, "a VRF with no BGP got no sink")
			requireSilentRequestEndsThePlugin(ctx, t, engine, &rp.feedFailure, rpc.MethodRouteRemove,
				"route table 1007: the engine did not answer a route remove for 1m0s",
				func() {
					sink.Remove(family.IPv4Unicast, silentRoute, bgpProtocolID, vpnLocRIBInstance)
					sink.Flush()
				})
		})
	})
}

// runTestForked runs the calling test again in a process that has no Loc-RIB of its own,
// as a forked plugin has none (locrib.DefaultTables).
func runTestForked(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pattern := "^" + strings.ReplaceAll(t.Name(), "/", "$/^") + "$"
	child := exec.CommandContext(ctx, os.Args[0], "-test.run="+pattern, "-test.v") //nolint:gosec // the test binary itself
	child.Env = append(os.Environ(), "ZE_PLUGIN_HUB_TOKEN=test")
	output, err := child.CombinedOutput()
	require.NoError(t, err, "output of the forked test:\n%s", output)
	require.Contains(t, string(output), "--- PASS: "+t.Name(), "the forked process did not run the test")
}

// requireSilentRequestEndsThePlugin runs act, which sends one request of method and waits
// for its answer. It leaves that request unanswered and answers everything else. The
// plugin MUST then end after 60 seconds, with an error report and a cause that holds want.
func requireSilentRequestEndsThePlugin(ctx context.Context, t *testing.T, engine *rpc.MuxConn, failure *atomic.Pointer[error], method, want string, act func()) {
	t.Helper()
	start := time.Now()
	acted := make(chan struct{})
	go func() {
		defer close(acted)
		act()
	}()
	sent := 0
	reported := false
	for {
		request, err := prospectiveMetricRequest(ctx, engine)
		if err != nil {
			require.ErrorIs(t, err, io.EOF, "the plugin did not close its connection")
			break
		}
		if request.Method == method {
			sent++
			continue
		}
		if request.Method == rpc.MethodReportIssue {
			require.False(t, reported, "the plugin reported one failure twice")
			requireFailureReport(t, request, routeRequestProblem, pluginName)
			require.NotNil(t, failure.Load(), "the cause must stand before the plugin ends")
			reported = true
			require.NoError(t, engine.SendOK(ctx, request.ID))
			continue
		}
		requireMetricPoll(t, request)
		// The plugin can close its connection between its poll and this answer. The next
		// read then MUST find the end of the connection.
		if err := engine.SendResult(ctx, request.ID, &rpc.RouteMetricsOutput{}); !errors.Is(err, io.ErrClosedPipe) {
			require.NoError(t, err)
		}
	}
	<-acted
	require.Equal(t, 60*time.Second, time.Since(start))
	require.Equal(t, 1, sent)
	require.True(t, reported, "the plugin ended with no error report")
	cause := failure.Load()
	require.NotNil(t, cause)
	require.ErrorContains(t, *cause, want)
}

// TestRefusedRouteRequestEndsThePlugin refuses every try of one route install, or only
// the first one, or closes the connection, or stops the plugin.
//
// VALIDATES: when the sink gives up on a refused request, the plugin keeps the refusal as
// its cause and sends one error report before it closes the connection. A refusal and
// then a silence are one failure. A connection that ended and a stop of the plugin are
// none: no cause, and no text that asks for a restart.
// PREVENTS: a bgp-rib that ends for a refusal and reads as an orderly stop.
func TestRefusedRouteRequestEndsThePlugin(t *testing.T) {
	install := func(manager *RIBManager) (done chan struct{}) {
		done = make(chan struct{})
		go func() {
			defer close(done)
			manager.insertLocRIB(family.IPv4Unicast, silentRoute, silentRoutePath(), nil)
		}()
		return done
	}
	t.Run("refused", func(t *testing.T) {
		logs := captureRIBLogs(t)
		synctest.Test(t, func(t *testing.T) {
			ctx, manager, engine, _ := lateMetricWorker(t)
			done := install(manager)
			sent, reports := 0, 0
			for {
				request, err := prospectiveMetricRequest(ctx, engine)
				if err != nil {
					require.ErrorIs(t, err, io.EOF, "the plugin did not close its connection")
					break
				}
				if request.Method == rpc.MethodRouteInstall {
					sent++
					require.NoError(t, engine.SendError(ctx, request.ID, "controlled route refusal"))
					continue
				}
				requireFailureReport(t, request, routeRefusedProblem, pluginName)
				require.NotNil(t, manager.feedFailure.Load(), "the cause must stand before the plugin ends")
				reports++
				require.NoError(t, engine.SendOK(ctx, request.ID))
			}
			<-done
			require.Equal(t, 3, sent, "a refused request is repeated twice")
			require.Equal(t, 1, reports)
			cause := manager.feedFailure.Load()
			require.NotNil(t, cause)
			require.ErrorContains(t, *cause, "route table 254: the engine did not accept a route install: ")
			require.ErrorContains(t, *cause, "controlled route refusal")
		})
		require.Contains(t, logs.String(), routeRefusedProblem)
	})
	t.Run("refused_then_silent", func(t *testing.T) {
		logs := captureRIBLogs(t)
		synctest.Test(t, func(t *testing.T) {
			ctx, manager, engine, next := lateMetricWorker(t)
			done := install(manager)
			first := next()
			require.Equal(t, rpc.MethodRouteInstall, first.Method)
			require.NoError(t, engine.SendError(ctx, first.ID, "controlled route refusal"))
			requireSilentRequestEndsThePlugin(ctx, t, engine, manager.feedFailure, rpc.MethodRouteInstall,
				"route table 254: the engine did not answer a route install for 1m0s", func() { <-done })
		})
		require.Equal(t, 1, strings.Count(logs.String(), restartRequest), "one failure is logged once:\n%s", logs.String())
	})
	t.Run("plugin_stops", func(t *testing.T) {
		clientSide, engineSide := net.Pipe()
		defer func() { require.NoError(t, engineSide.Close()) }()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		failure := new(atomic.Pointer[error])
		client := &routeClient{ctx: ctx, plugin: sdk.NewWithConn("bgp-rib", clientSide), failure: failure,
			refused: errors.New("controlled route refusal")}
		require.NoError(t, client.Close())
		require.Nil(t, failure.Load(), "a stop of the plugin is no failure")
	})
	t.Run("connection_ended", func(t *testing.T) {
		logs := captureRIBLogs(t)
		synctest.Test(t, func(t *testing.T) {
			_, manager, engine, next := lateMetricWorker(t)
			done := install(manager)
			require.Equal(t, rpc.MethodRouteInstall, next().Method)
			require.NoError(t, engine.Close())
			<-done
			require.Nil(t, manager.feedFailure.Load(), "an ended connection is no failure of the plugin")
		})
		require.NotContains(t, logs.String(), restartRequest)
	})
}

// TestEndedConnectionAsksForNoRestart closes the connection while a poll waits, as a
// daemon stop does.
//
// VALIDATES: the feed ends with no cause and no error in the log.
// PREVENTS: a daemon stop that tells the operator to start bgp-rib again.
func TestEndedConnectionAsksForNoRestart(t *testing.T) {
	logs := captureRIBLogs(t)
	synctest.Test(t, func(t *testing.T) {
		_, manager, engine, next := lateMetricWorker(t)
		requireMetricPoll(t, next())
		require.NoError(t, engine.Close())
		synctest.Wait()
		require.Nil(t, manager.feedFailure.Load())
	})
	require.Contains(t, logs.String(), metricFeedClosed)
	require.NotContains(t, logs.String(), restartRequest)
	require.NotContains(t, logs.String(), `"level":"ERROR"`)
}

// restartRequest starts the sentence that tells the operator to restart the plugin.
const restartRequest = "Start it again"

// requireFailureReport asserts that request reports problem, which ends the plugin that
// the operator configured as name, with the command that starts it again.
func requireFailureReport(t *testing.T, request *rpc.Request, problem, name string) {
	t.Helper()
	require.Equal(t, rpc.MethodReportIssue, request.Method, "body %s", request.Params)
	restart := "ze request plugin restart " + name
	var issue rpc.ReportIssueInput
	require.NoError(t, json.Unmarshal(request.Params, &issue))
	require.Equal(t, rpc.ReportRaise, issue.Action)
	require.Equal(t, rpc.ReportError, issue.Severity)
	require.Equal(t, codeRemoteMetricFailure, issue.Code)
	require.Equal(t, problem+" Start it again with "+restart+".", issue.Message)
	require.Equal(t, restart, issue.Fix)
}

// overdueContext is a context whose deadline has passed and which has not ended, so a
// request under it is refused before its write. It stands for a request whose time ran
// out while other messages held the connection.
type overdueContext struct {
	context.Context
	deadline time.Time
}

func (c overdueContext) Deadline() (time.Time, bool) { return c.deadline, true }

// TestRouteRequestThatWasNotSent lets the time of a route request run out before its
// write begins.
//
// VALIDATES: the first such request ends the plugin. It sends one error report, which says
// that the routes could not be sent, keeps a cause that names the connection, and closes
// the connection. The caller gets the rpc.NotSentError, and so does its next try, which
// sends nothing.
// PREVENTS: a sink that waits again and again for an engine that takes no message, and a
// report that blames the engine for a refusal it never made.
//
// MUTATION: return err for a requestNotSent before the deadline check of
// routeClient.send: no report comes. Drop its case in the switch there: the cause says
// that the request was cut.
func TestRouteRequestThatWasNotSent(t *testing.T) {
	live, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	clientSide, engineSide := net.Pipe()
	plugin := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() {
		cancel()
		_ = plugin.Close() //nolint:errcheck // the client can have closed it
		require.NoError(t, engine.Close())
	})
	client := &routeClient{ctx: live, plugin: plugin, table: rpc.DefaultRouteTableID, failure: new(atomic.Pointer[error])}

	answered := make(chan error, 1)
	go func() {
		late := overdueContext{Context: live, deadline: time.Now().Add(-time.Millisecond)}
		_, err := client.RouteInstall(late, nil)
		answered <- err
	}()
	report, err := prospectiveMetricRequest(live, engine)
	require.NoError(t, err, "the plugin ended with no error report")
	requireFailureReport(t, report, routeSendProblem, pluginName)
	cause := client.failure.Load()
	require.NotNil(t, cause, "the cause must stand before the plugin ends")
	require.ErrorContains(t, *cause, "route table 254: a route install was not sent, because other messages held the connection for ")
	require.NoError(t, engine.SendOK(live, report.ID))
	var unsent *rpc.NotSentError
	require.ErrorAs(t, <-answered, &unsent)

	_, err = client.RouteInstall(live, nil)
	require.ErrorAs(t, err, &unsent, "the next try must answer the first cause")
	_, err = prospectiveMetricRequest(live, engine)
	require.ErrorIs(t, err, io.EOF, "the plugin did not close its connection")
}

// heldConn holds its first Write until release closes. begun closes when that Write
// starts, and the connection then carries no other message.
type heldConn struct {
	net.Conn
	first   sync.Once
	begun   chan struct{}
	release chan struct{}
}

func (c *heldConn) Write(frame []byte) (int, error) {
	c.first.Do(func() {
		close(c.begun)
		<-c.release
	})
	return c.Conn.Write(frame)
}

// observedContext closes asked when its deadline is first read, which
// context.WithTimeout does after it computed the deadline of the new context.
type observedContext struct {
	context.Context
	once  *sync.Once
	asked chan struct{}
}

func (c observedContext) Deadline() (time.Time, bool) {
	c.once.Do(func() { close(c.asked) })
	return c.Context.Deadline()
}

// TestRemoteMetricPollThatWasNotSentKeepsTheFeed lets the first poll expire while a route
// request holds the connection, then answers the next poll.
//
// VALIDATES: a poll that was never sent raises the warning that a late answer raises. The
// connection stays open, the feed polls again, and the answered poll clears the warning.
// PREVENTS: a bgp-rib that withdraws every route because one poll waited for five seconds
// behind other messages.
// METHOD: real time, because the poll waits for the mutex of the connection, which stops
// the clock of a synctest bubble. The second timeout starts after the poll has its
// deadline, so that deadline has passed when the connection is released.
//
// MUTATION: dropping requestNotSent from the condition in runRemoteMetrics ends the feed.
// The engine then gets the error report of a failed feed in place of the warning, and the
// severity check of requireMetricIssue reddens.
func TestRemoteMetricPollThatWasNotSentKeepsTheFeed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	clientSide, engineSide := net.Pipe()
	conn := &heldConn{Conn: clientSide, begun: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(conn.release) })
	client := sdk.NewWithConn("bgp-rib", conn)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	manager := newRIBManager(client)
	manager.setupRemoteRIB(ctx)
	workerDone := make(chan struct{})
	held := make(chan error, 1)
	go func() {
		_, err := client.RouteInstall(ctx, nil)
		held <- err
	}()
	<-conn.begun
	polling := observedContext{Context: ctx, once: &sync.Once{}, asked: make(chan struct{})}
	go func() {
		defer close(workerDone)
		manager.runRemoteMetrics(polling)
	}()
	t.Cleanup(func() {
		cancel()
		release()
		_ = client.Close() //nolint:errcheck // the worker can have closed it
		require.NoError(t, engine.Close())
		<-workerDone
	})

	select {
	case <-polling.asked:
	case <-ctx.Done():
		t.Fatal("the metric worker sent no poll")
	}
	expired, cancelExpired := context.WithTimeout(ctx, nextHopMetricTimeout)
	defer cancelExpired()
	<-expired.Done()
	release()

	next := func() *rpc.Request {
		t.Helper()
		request, err := prospectiveMetricRequest(ctx, engine)
		require.NoError(t, err, "the metric worker ended its connection")
		return request
	}
	install := next()
	require.Equal(t, rpc.MethodRouteInstall, install.Method)
	require.NoError(t, engine.SendResult(ctx, install.ID, &rpc.RouteInstallOutput{}))
	require.NoError(t, <-held)
	raise := next()
	requireMetricIssue(t, raise, rpc.ReportRaise)
	require.NoError(t, engine.SendOK(ctx, raise.ID))
	poll := next()
	requireMetricPoll(t, poll)
	require.NoError(t, engine.SendResult(ctx, poll.ID, &rpc.RouteMetricsOutput{}))
	clearing := next()
	requireMetricIssue(t, clearing, rpc.ReportClear)
	require.NoError(t, engine.SendOK(ctx, clearing.ID))
	require.Nil(t, manager.feedFailure.Load())
}

// timedOutConn fails every write at once with the transport's own timeout, as a socket
// does whose peer reads nothing. The rpc connection closes after the first one.
type timedOutConn struct{ net.Conn }

func (timedOutConn) Write([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }

// TestUnsentRouteRequestNamesTheConnection sends a route install whose write times out.
//
// VALIDATES: the plugin ends at once. The cause gives the time that really passed, and
// the log says that the route changes could not be sent.
// PREVENTS: a log that blames the engine for 60 seconds of silence when nothing was asked.
func TestUnsentRouteRequestNamesTheConnection(t *testing.T) {
	logs := captureRIBLogs(t)
	synctest.Test(t, func(t *testing.T) {
		clientSide, engineSide := net.Pipe()
		client := sdk.NewWithConn("bgp-rib", timedOutConn{clientSide})
		manager := newRIBManager(client)
		manager.setupRemoteRIB(t.Context())
		t.Cleanup(func() {
			_ = client.Close() //nolint:errcheck // the failed request has closed it
			require.NoError(t, engineSide.Close())
		})
		start := time.Now()
		manager.insertLocRIB(family.IPv4Unicast, silentRoute, silentRoutePath(), nil)
		require.Zero(t, time.Since(start))
		cause := manager.feedFailure.Load()
		require.NotNil(t, cause, "a request whose write timed out did not end the plugin")
		require.ErrorContains(t, *cause, "route table 254: a route install could not be sent whole, tried for 0s: ")
	})
	require.Equal(t, 1, strings.Count(logs.String(), restartRequest), "one failure is logged once:\n%s", logs.String())
	require.Contains(t, logs.String(), routeSendProblem)
}

// TestRemovedInstanceClearsItsMetricWarning removes a network instance from a plugin that
// goes on, as a reload does, once during an outage and once without one.
//
// VALIDATES: the removal clears the warning that the metric worker raised, for that
// instance, and sends nothing when no warning was raised.
// PREVENTS: a warning of a removed instance that stays until bgp-rib ends, because the
// next RIB of the instance does not know of it.
func TestRemovedInstanceClearsItsMetricWarning(t *testing.T) {
	for _, late := range []bool{true, false} {
		name := "no warning"
		if late {
			name = "warning"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				clientSide, engineSide := net.Pipe()
				client := sdk.NewWithConn("bgp-rib", clientSide)
				engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
				t.Cleanup(func() {
					cancel()
					require.NoError(t, client.Close())
					require.NoError(t, engine.Close())
				})
				next := func() *rpc.Request {
					request, err := prospectiveMetricRequest(ctx, engine)
					require.NoError(t, err)
					return request
				}
				rp := newRIBPlugin(ctx, client, false)
				manager := newRIBManagerForInstance(client, "red", 1001)
				manager.setupRemoteRIB(ctx)
				require.NoError(t, manager.startInstanceWorkers(ctx))
				poll := next()
				requireMetricPoll(t, poll)
				if late {
					raise := next()
					requireMetricIssue(t, raise, rpc.ReportRaise)
					require.NoError(t, engine.SendOK(ctx, raise.ID))
					requireMetricPoll(t, next())
				} else {
					require.NoError(t, engine.SendResult(ctx, poll.ID, &rpc.RouteMetricsOutput{}))
				}

				removed := make(chan struct{})
				go func() {
					defer close(removed)
					rp.retireManager(manager)
				}()
				if late {
					clearing := next()
					requireMetricIssue(t, clearing, rpc.ReportClear)
					var issue rpc.ReportIssueInput
					require.NoError(t, json.Unmarshal(clearing.Params, &issue))
					require.Equal(t, "red", issue.NetworkInstance)
					require.NoError(t, engine.SendOK(ctx, clearing.ID))
				}
				<-removed
				synctest.Wait()
				select {
				case extra := <-engine.Requests():
					t.Fatalf("the removal sent one more request: %s %s", extra.Method, extra.Params)
				default:
				}
			})
		})
	}
}

// TestRemoteMetricSilentEngineEndsTheFeed answers one poll after 40 seconds, and no
// other request at all. The connection stays open on the engine side.
//
// VALIDATES: the feed fails when no poll was answered for 60 seconds, counted from the
// last answered one. It keeps the cause, sends the error report, polls no more, and
// closes the connection.
// PREVENTS: a forked bgp-rib that holds its routes for ever beside an engine that
// never answers.
func TestRemoteMetricSilentEngineEndsTheFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, manager, engine, _ := lateMetricWorker(t)
		heard := time.Now()
		answered := false
		reported := false
		for {
			request, err := prospectiveMetricRequest(ctx, engine)
			if err != nil {
				require.ErrorIs(t, err, io.EOF, "the plugin did not close its connection")
				break
			}
			if request.Method == rpc.MethodReportIssue {
				var issue rpc.ReportIssueInput
				require.NoError(t, json.Unmarshal(request.Params, &issue))
				if issue.Severity == rpc.ReportError {
					requireFailureReport(t, request, metricFeedProblem, pluginName)
					require.NotNil(t, manager.feedFailure.Load(), "the cause must stand before the plugin ends")
					reported = true
				}
				continue
			}
			requireMetricPoll(t, request)
			require.False(t, reported, "a failed feed polled again")
			if answered {
				continue
			}
			if time.Since(heard) < 40*time.Second {
				continue
			}
			require.NoError(t, engine.SendResult(ctx, request.ID, &rpc.RouteMetricsOutput{}))
			heard = time.Now()
			answered = true
		}
		silence := time.Since(heard)
		require.True(t, answered, "the feed ended before the engine was silent for 60 seconds")
		require.True(t, reported, "the feed ended with no error report")
		require.GreaterOrEqual(t, silence, 60*time.Second)
		require.Less(t, silence, 80*time.Second)
		cause := manager.feedFailure.Load()
		require.NotNil(t, cause)
		require.ErrorContains(t, *cause, "next-hop metric feed of network instance default: the engine answered no poll in time for 1m")
	})
}

// TestRemoteMetricLateEngineEndsTheFeed answers every poll, each one only after the
// plugin gave it up, and answers every report at once. So the engine is never silent,
// and no poll is answered in time.
//
// VALIDATES: the feed fails after the same 60 seconds as beside a silent engine
// (TestRemoteMetricSilentEngineEndsTheFeed), with the same cause, one warning, one error
// report and a closed connection. A late answer is not taken for the answer of the poll
// after it.
// PREVENTS: a forked bgp-rib that selects with old distances for ever, because an
// engine that is always too late still sends something.
// MUTATION: in runRemoteMetrics, put `if true {` in place of `if silence < metricSilenceMax {`.
func TestRemoteMetricLateEngineEndsTheFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, manager, engine, _ := lateMetricWorker(t)
		start := time.Now()
		var waiting *rpc.Request // the poll that has no answer yet
		var asked time.Time
		late, warnings, failures := 0, 0, 0
		for {
			request, err := prospectiveMetricRequest(ctx, engine)
			if err != nil {
				require.ErrorIs(t, err, io.EOF, "the plugin did not close its connection")
				break
			}
			// The worker sends one request at a time, so it gave the last poll up.
			if waiting != nil {
				require.GreaterOrEqual(t, time.Since(asked), nextHopMetricTimeout, "the plugin did not wait for the poll")
				require.NoError(t, engine.SendResult(ctx, waiting.ID, &rpc.RouteMetricsOutput{}))
				waiting = nil
				late++
			}
			if request.Method != rpc.MethodReportIssue {
				requireMetricPoll(t, request)
				require.Zero(t, failures, "a failed feed polled again")
				waiting, asked = request, time.Now()
				continue
			}
			var issue rpc.ReportIssueInput
			require.NoError(t, json.Unmarshal(request.Params, &issue))
			if issue.Severity == rpc.ReportError {
				requireFailureReport(t, request, metricFeedProblem, pluginName)
				require.NotNil(t, manager.feedFailure.Load(), "the cause must stand before the plugin ends")
				failures++
			} else {
				requireMetricIssue(t, request, rpc.ReportRaise)
				warnings++
			}
			require.NoError(t, engine.SendOK(ctx, request.ID))
		}
		elapsed := time.Since(start)
		require.Nil(t, waiting, "one poll was never answered")
		require.Greater(t, late, 5, "the engine answered too few polls to be late and not silent")
		require.Equal(t, 1, warnings, "a late answer must not end the outage")
		require.Equal(t, 1, failures, "the feed ended without its one error report")
		require.GreaterOrEqual(t, elapsed, 60*time.Second)
		require.Less(t, elapsed, 80*time.Second)
		cause := manager.feedFailure.Load()
		require.NotNil(t, cause)
		require.ErrorContains(t, *cause, "next-hop metric feed of network instance default: the engine answered no poll in time for 1m")
	})
}

// TestRemoteMetricHalfWrittenPollIsFatal reads one octet of the poll and no more, so
// the deadline ends the write and not the wait for an answer.
//
// VALIDATES: a poll that was not written whole ends the feed and keeps its cause.
// PREVENTS: a worker that polls for ever on a stream which a partial request broke.
func TestRemoteMetricHalfWrittenPollIsFatal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		clientSide, engineSide := net.Pipe()
		client := sdk.NewWithConn("bgp-rib", clientSide)
		manager := newRIBManager(client)
		manager.setupRemoteRIB(ctx)
		workerDone := make(chan struct{})
		go func() {
			defer close(workerDone)
			manager.runRemoteMetrics(ctx)
		}()
		t.Cleanup(func() {
			cancel()
			_ = client.Close() //nolint:errcheck // the worker can have closed it
			require.NoError(t, engineSide.Close())
			<-workerDone
		})
		start := time.Now()
		_, err := engineSide.Read(make([]byte, 1))
		require.NoError(t, err)
		<-workerDone
		// One tick, the poll and the error report, long before the bound of a silent engine.
		require.Less(t, time.Since(start), 20*time.Second)
		cause := manager.feedFailure.Load()
		require.NotNil(t, cause, "a poll that was never written whole did not end the feed")
		require.ErrorIs(t, *cause, context.DeadlineExceeded)
	})
}

// TestMetricFeedKeepsNoCauseForAnEndedConnection gives failMetricFeed each error that a
// call answers when a daemon stop closes the connection, and the refusal of a live engine.
//
// VALIDATES: only the refusal is kept, so only it makes the exit status 1.
// PREVENTS: an orderly stop that reads as a failed bgp-rib.
func TestMetricFeedKeepsNoCauseForAnEndedConnection(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		kept bool
	}{
		{name: "end of the stream", err: io.EOF},
		{name: "closed pipe", err: io.ErrClosedPipe},
		{name: "closed socket", err: net.ErrClosed},
		{name: "closed mux", err: rpc.ErrMuxConnClosed},
		{name: "reset", err: syscall.ECONNRESET},
		{name: "broken pipe", err: syscall.EPIPE},
		{name: "refusal", err: &rpc.RPCCallError{Message: "EOF"}, kept: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := &RIBManager{feedFailure: new(atomic.Pointer[error])}
			manager.failMetricFeed(fmt.Errorf("mux conn read error: %w", tc.err))
			require.Equal(t, tc.kept, manager.feedFailure.Load() != nil)
		})
	}
}

// TestRIBPluginExitNamesTheFailedMetricFeed runs the real plugin with the metric feed
// of a forked one, which the operator configured under another name. The engine answers
// the check at start. Then it refuses the first poll, or refuses a route install, or
// closes the connection as a daemon stop does.
//
// VALIDATES: a refused feed and a refused route end the plugin with status 1. The log
// names the refusal, and the report names the plugin as it is configured. A connection
// that the engine closes stays a clean stop.
// PREVENTS: a bgp-rib that ended by its own failure reading as a normal shutdown, and a
// restart command that names no configured plugin.
func TestRIBPluginExitNamesTheFailedMetricFeed(t *testing.T) {
	const (
		closed       = "the engine closes the connection"
		pollRefused  = "the engine refuses the poll"
		routeRefused = "the engine refuses a route"
	)
	for _, name := range []string{closed, pollRefused, routeRefused} {
		t.Run(name, func(t *testing.T) {
			logs := captureRIBLogs(t)

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			pluginEnd, engineEnd := net.Pipe()
			engine := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
			status := make(chan int, 1)
			exited := make(chan struct{})
			go func() {
				defer close(exited)
				status <- runRIBPlugin(pluginEnd)
			}()
			t.Cleanup(func() {
				cancel()
				require.NoError(t, engine.Close())
				<-exited
			})

			declare := readMuxRequestTimeout(t, ctx, engine)
			require.Equal(t, rpc.MethodDeclareRegistration, declare.Method)
			require.NoError(t, engine.SendResult(ctx, declare.ID, &rpc.DeclareRegistrationOutput{
				ProtocolVersion: rpc.ProtocolVersion, PluginName: testConfiguredRIBInstanceName,
			}))
			_, err := engine.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{})
			require.NoError(t, err)
			// The test process has a Loc-RIB of its own, so the RIB is not on the feed
			// yet. Its workers start after the ready answer below.
			manager := activeManager.Load()
			require.NotNil(t, manager)
			manager.setupRemoteRIB(ctx)
			if name == routeRefused {
				manager.SetLocRIB(nil) // The route then goes to the engine.
			}
			capabilities := readMuxRequestTimeout(t, ctx, engine)
			require.NoError(t, engine.SendOK(ctx, capabilities.ID))
			_, err = engine.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{})
			require.NoError(t, err)
			ready := readMuxRequestTimeout(t, ctx, engine)
			require.NoError(t, engine.SendOK(ctx, ready.ID))

			// next answers what the RIB announces at its start.
			next := func() *rpc.Request {
				for {
					request, err := prospectiveMetricRequest(ctx, engine)
					require.NoError(t, err)
					if request.Method == rpc.MethodDispatchCommand {
						require.NoError(t, rpc.WriteDocumentAnswer(engine.AnswerWriter(ctx), request.ID, rpc.AnswerTail{}, nil))
						continue
					}
					answer, err := quiesceRIBEngineAnswer(request.Method)
					if err != nil {
						return request
					}
					require.NoError(t, engine.SendResult(ctx, request.ID, answer))
				}
			}
			check := next()
			requireMetricPoll(t, check)
			require.NoError(t, engine.SendResult(ctx, check.ID, &rpc.RouteMetricsOutput{}))
			want := 1
			// takeReport takes the error report that MUST come before the plugin ends.
			takeReport := func(report *rpc.Request, problem string) {
				requireFailureReport(t, report, problem, testConfiguredRIBInstanceName)
				require.Empty(t, status, "the plugin ended before its error report was taken")
				require.NoError(t, engine.SendOK(ctx, report.ID))
			}
			switch name {
			case closed:
				want = 0
				requireMetricPoll(t, next())
				require.NoError(t, engine.Close())
			case pollRefused:
				poll := next()
				requireMetricPoll(t, poll)
				require.NoError(t, engine.SendError(ctx, poll.ID, "controlled metric refusal"))
				takeReport(next(), metricFeedProblem)
			case routeRefused:
				installed := make(chan struct{})
				go func() {
					defer close(installed)
					manager.insertLocRIB(family.IPv4Unicast, silentRoute, silentRoutePath(), nil)
				}()
				request := next()
				for request.Method != rpc.MethodReportIssue {
					if request.Method == rpc.MethodRouteInstall {
						require.NoError(t, engine.SendError(ctx, request.ID, "controlled route refusal"))
					} else {
						requireMetricPoll(t, request)
						require.NoError(t, engine.SendResult(ctx, request.ID, &rpc.RouteMetricsOutput{}))
					}
					request = next()
				}
				takeReport(request, routeRefusedProblem)
				<-installed
			}

			select {
			case got := <-status:
				require.Equal(t, want, got, "log:\n%s", logs.String())
			case <-ctx.Done():
				t.Fatal("the plugin did not end")
			}
			if name == closed {
				require.NotContains(t, logs.String(), restartRequest)
				return
			}
			require.Contains(t, logs.String(), "bgp rib plugin failed")
			require.Contains(t, logs.String(), restartRequest+" with ze request plugin restart "+testConfiguredRIBInstanceName+".")
			if name == pollRefused {
				require.Contains(t, logs.String(), "next-hop metric feed of network instance default: ")
				require.Contains(t, logs.String(), "controlled metric refusal")
			} else {
				require.Contains(t, logs.String(), "route table 254: the engine did not accept a route install: ")
				require.Contains(t, logs.String(), "controlled route refusal")
			}
		})
	}
}

// TestFirstFailedMetricFeedNamesTheCause fails the feed of the network instance
// "first", then the feeds of eight others at the same time. All share one plugin.
//
// VALIDATES: the first cause stands, and the feeds do not race for it.
// PREVENTS: an exit that names a feed which failed later.
func TestFirstFailedMetricFeedNamesTheCause(t *testing.T) {
	var shared atomic.Pointer[error]
	first := &RIBManager{networkInstance: "first", feedFailure: &shared}
	first.failMetricFeed(errors.New("refused"))
	var feeds sync.WaitGroup
	for range 8 {
		feeds.Go(func() {
			later := &RIBManager{networkInstance: "later", feedFailure: &shared}
			later.failMetricFeed(errors.New("refused too"))
		})
	}
	feeds.Wait()
	require.EqualError(t, *shared.Load(), "next-hop metric feed of network instance first: refused")
}

// TestRemoteMetricRevisionFeedUnansweredRequestIsBounded leaves one
// poll unanswered on a live socket. The worker must give it up within an
// independently fixed response bound, warn, and poll again on the same connection.
// TestRemoteMetricSilentEngineEndsTheFeed proves the end of the feed and its error
// report.
func TestRemoteMetricRevisionFeedUnansweredRequestIsBounded(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	manager := newRIBManager(client)
	manager.setupRemoteRIB(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		manager.runRemoteMetrics(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		require.NoError(t, client.Close())
		require.NoError(t, engine.Close())
		<-workerDone
	})
	poll, err := prospectiveMetricRequest(ctx, engine)
	require.NoError(t, err)
	require.Equal(t, rpc.MethodRouteMetrics, poll.Method)
	// No response to poll: a live connection must not disable the deadline.
	request, err := prospectiveMetricRequest(ctx, engine)
	require.NoError(t, err, "the unanswered poll must produce a bounded warning")
	require.Equal(t, rpc.MethodReportIssue, request.Method)
	var issue rpc.ReportIssueInput
	require.NoError(t, json.Unmarshal(request.Params, &issue))
	require.Equal(t, rpc.ReportRaise, issue.Action)
	require.Equal(t, rpc.ReportWarning, issue.Severity)
	require.Equal(t, codeRemoteMetricFailure, issue.Code)
	require.NoError(t, engine.SendOK(ctx, request.ID))
	again, err := prospectiveMetricRequest(ctx, engine)
	require.NoError(t, err, "one unanswered poll must not end the feed")
	require.Equal(t, rpc.MethodRouteMetrics, again.Method)
	require.NotEqual(t, poll.ID, again.ID)
	select {
	case <-workerDone:
		t.Fatal("one unanswered poll ended the feed")
	default:
	}
}
