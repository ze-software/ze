// Design: docs/architecture/doctor-and-health-checks.md -- the warning that a configured aggregate is not created
// Related: aggregate_report.go -- aggregateSuppressedDoctorCheck, runAggregateReports, aggregateReporter
//
// VALIDATES: each aggregate that is not formed is a doctor finding and one
// active warning, and both go when the aggregate is formed or its rule removed.
// PREVENTS: an operator who sees no route for a configured aggregate and finds
// the reason only in the log, and a warning that outlives its problem.

package rib

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// connectAggregateReportBus gives r an engine that hands each report-issue
// request to answer. A request sent with aggregateMu or peerMu held is refused:
// that lock stays held for as long as the request waits. Another goroutine can
// hold one for a moment, so a held lock is asked again for a second.
func connectAggregateReportBus(t *testing.T, r *RIBManager, answer func(rpc.ReportIssueInput) error) {
	t.Helper()
	becomesFree := func(tryLock func() bool, unlock func()) bool {
		for range 1000 {
			if tryLock() {
				unlock()
				return true
			}
			time.Sleep(time.Millisecond)
		}
		return false
	}
	clientSide, engineSide := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDeliverEvents(func([]string) error { return nil })
	bridge.SetDispatchRPC(func(_ context.Context, method string, body json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodReportIssue {
			return nil, errors.New("unexpected engine request " + method)
		}
		if !becomesFree(r.aggregateMu.TryLock, r.aggregateMu.Unlock) {
			return nil, errors.New("reported with aggregateMu held")
		}
		if !becomesFree(r.peerMu.TryLock, r.peerMu.Unlock) {
			return nil, errors.New("reported with peerMu held")
		}
		var issue rpc.ReportIssueInput
		if err := json.Unmarshal(body, &issue); err != nil {
			return nil, err
		}
		if err := answer(issue); err != nil {
			return nil, err
		}
		return json.RawMessage(`{}`), nil
	})
	bridge.SetReady()
	r.plugin = sdk.NewWithConn("bgp-rib", rpc.NewBridgedConn(clientSide, bridge))
	t.Cleanup(func() {
		_ = r.plugin.Close()
		_ = engineSide.Close()
	})
}

// Fails when doctorCheck does not know the check, when a finding leaves out the
// prefix, the reason or the fix, or when a formed aggregate keeps its finding.
func TestAggregateSuppressedIsADoctorFinding(t *testing.T) {
	r, _, _ := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())
	withMED := func(prefix netip.Prefix, med uint32) {
		insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, prefix,
			aggTestRoute([]uint32{aggTestPeerAS}, med))
	}
	check := func() []rpc.DoctorCheckDiagnostic {
		findings, err := r.doctorCheck(aggregateSuppressedDoctorName)
		require.NoError(t, err)
		return findings
	}

	withMED(aggTestContributor, 10)
	require.Empty(t, check(), "the aggregate stands")
	withMED(aggTestSecond, 20)
	findings := check()
	require.Len(t, findings, 1)
	require.Equal(t, codeDoctorBGPAggregateSuppressed, findings[0].Code)
	require.Equal(t, "warning", findings[0].Severity)
	require.Equal(t, "ze show rib bgp", findings[0].Fix)
	require.Contains(t, findings[0].Message, aggTestPrefix.String())
	require.Contains(t, findings[0].Message, errAggregateDifferentMED.Error())

	r.noteAggregateReason(netip.MustParsePrefix("9.0.0.0/8"), errAggregateNoLocalNextHop)
	findings = check()
	require.Len(t, findings, 2)
	require.Contains(t, findings[0].Message, "9.0.0.0/8", "the findings are not in prefix order")
	r.noteAggregateReason(netip.MustParsePrefix("9.0.0.0/8"), nil)

	withMED(aggTestSecond, 10)
	require.Empty(t, check(), "the aggregate stands and keeps its finding")
}

// Fails when startRIBWorkers does not run the worker, when noteAggregateReason
// or recomputeAllAggregates does not wake it, or when the code is not one the
// report bus accepts.
func TestAggregateWarningIsRaisedOnceAndCleared(t *testing.T) {
	r, _, _ := newAggregateTestRIB(t, nil, aggTestPeer)
	issues := make(chan rpc.ReportIssueInput, 16)
	connectAggregateReportBus(t, r, func(issue rpc.ReportIssueInput) error {
		if issue.Code == codeDoctorBGPAggregateSuppressed {
			issues <- issue
		}
		return nil
	})
	next := func(action rpc.ReportAction) {
		t.Helper()
		select {
		case issue := <-issues:
			require.Equal(t, action, issue.Action)
			require.Equal(t, "bgp aggregate "+aggTestPrefix.String(), issue.Subject)
			if action == rpc.ReportRaise {
				require.Equal(t, rpc.ReportWarning, issue.Severity)
				require.Contains(t, issue.Message, errAggregateDifferentMED.Error())
				require.Equal(t, "ze show rib bgp", issue.Fix)
			}
		case <-time.After(10 * time.Second):
			require.FailNow(t, "the report bus was sent nothing", "expected %s", action)
		}
	}
	require.NotNil(t, diagnostic.Lookup(codeDoctorBGPAggregateSuppressed))
	require.Contains(t, diagnostic.EventCodes(), codeDoctorBGPAggregateSuppressed)

	installAggregateTestConfig(t, r, aggTestConfig())
	require.NoError(t, r.startRIBWorkers(t.Context()))
	t.Cleanup(func() { r.shutdownReceivedSources() })
	withMED := func(prefix netip.Prefix, med uint32) {
		insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, prefix,
			aggTestRoute([]uint32{aggTestPeerAS}, med))
	}

	withMED(aggTestContributor, 10)
	withMED(aggTestSecond, 20)
	next(rpc.ReportRaise)
	// The same reason again: a second raise would be read by the next call.
	withMED(aggTestSecond, 30)
	withMED(aggTestSecond, 10)
	next(rpc.ReportClear)

	withMED(aggTestSecond, 20)
	next(rpc.ReportRaise)
	without := aggTestConfig()
	delete(without, "aggregate")
	installAggregateTestConfig(t, r, without)
	next(rpc.ReportClear)
}

// Fails when a refused report is dropped, when it is repeated on every wake, or
// when a refused clear leaves the warning active for good.
func TestAggregateWarningRefusedByTheBusIsRetried(t *testing.T) {
	r, _, _ := newAggregateTestRIB(t, nil, aggTestPeer)
	refuse := true
	var asked []rpc.ReportAction
	connectAggregateReportBus(t, r, func(issue rpc.ReportIssueInput) error {
		asked = append(asked, issue.Action)
		if refuse {
			return errors.New("controlled refusal")
		}
		return nil
	})
	reporter := newAggregateReporter(r)
	now := time.Now()
	later := now.Add(rpc.ReportRaiseWindow)

	r.noteAggregateReason(aggTestPrefix, errAggregateDifferentMED)
	require.True(t, reporter.settle(t.Context(), now))
	require.True(t, reporter.settle(t.Context(), now), "a delayed report is still owed")
	require.Equal(t, []rpc.ReportAction{rpc.ReportRaise}, asked)

	refuse = false
	require.False(t, reporter.settle(t.Context(), later))
	require.Equal(t, []rpc.ReportAction{rpc.ReportRaise, rpc.ReportRaise}, asked)

	refuse = true
	r.noteAggregateReason(aggTestPrefix, nil)
	require.True(t, reporter.settle(t.Context(), later))
	refuse = false
	require.False(t, reporter.settle(t.Context(), later.Add(rpc.ReportRaiseWindow)))
	require.Equal(t, []rpc.ReportAction{rpc.ReportRaise, rpc.ReportRaise, rpc.ReportClear, rpc.ReportClear}, asked)
	require.Empty(t, reporter.reported)
	require.Empty(t, reporter.notBefore)
}
