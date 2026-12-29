// Design: docs/architecture/doctor-and-health-checks.md -- event codes
// Related: server_events.go -- coverTransactionEvents, coverRefusedReloads, reloadRefusalFix

package server

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// openErrorEvents answers the error events nothing covers.
func openErrorEvents() []report.Issue {
	var open []report.Issue
	raised := report.Errors(0)
	for i := range raised {
		if !raised[i].Covered {
			open = append(open, raised[i])
		}
	}
	return open
}

// TestRefusedCommitIsOneOpenEvent refuses a commit through a plugin, then accepts
// the next one.
//
// Method: a real reload under an operation id, refused by a plugin whose text is a
// whole operator error, then a reload the plugin accepts, finished as the hub does.
//
// VALIDATES: of the two events of the refusal, the one of the reload stays open,
// with the plugin's own command as its fix. The accepted reload covers it. Both stay
// on the bus.
// PREVENTS: one failure shown twice by doctor, for as long as ze runs.
func TestRefusedCommitIsOneOpenEvent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	const fix = "set bgp router-id 192.0.2.1"
	refused := &rpc.ConfigVerifyOutput{Status: plugin.StatusError, Error: "wrong router-id\nno interface has it\nfix: " + fix}
	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, []pluginDef{{name: "rib", roots: []string{"bgp"}, verifyResp: refused}})

	ctx, _ := opid.Ensure(context.Background())
	scope, finish := s.DeferReloadAcceptance(ctx)
	require.Error(t, s.ReloadConfig(scope, newTree))
	require.NoError(t, finish(false))
	open := openErrorEvents()
	require.Len(t, open, 1)
	require.Equal(t, CodeDoctorConfigReloadRefused, open[0].Code)
	require.Equal(t, fix, open[0].Fix)
	raised := report.Errors(0)
	require.Greater(t, len(raised), 1, "prerequisite: the transaction raised its own event")
	require.Contains(t, []string{raised[0].Source, raised[1].Source}, transaction.ReportSource)

	accepted, _ := opid.Ensure(context.Background())
	_, finish = s.DeferReloadAcceptance(accepted)
	require.NoError(t, finish(true))
	require.Empty(t, openErrorEvents())
	require.Len(t, report.Errors(0), len(raised), "the history stays")
}

// TestTransactionEventWithNoOperationStaysOpen checks a refusal that no operation id
// ties to its transaction.
//
// VALIDATES: both events stay open.
// PREVENTS: the event of another transaction hidden by a guess.
func TestTransactionEventWithNoOperationStaysOpen(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	report.RaiseError(transaction.ReportSource, "commit-rollback", "tx-1", "rolled back")
	coverTransactionEvents(context.Background())
	require.Len(t, openErrorEvents(), 1)
}

// TestRestoredConfigurationIsNoCommitThatWorks refuses a commit, then rejects another
// one that was applied, so ze puts the earlier configuration back.
//
// VALIDATES: the refusal stays open over the restoration.
// PREVENTS: a commit that hides its own refusal, because the restoration is accepted.
func TestRestoredConfigurationIsNoCommitThatWorks(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	s, _ := newLifecycleStartupServer(t)
	initial := map[string]any{"revision": 1}
	reactor := &removalRecoveryReactor{}
	reactor.tree = initial
	s.reactor = reactor
	raiseReloadRefused("refused", errors.New("refused"))

	ctx, finish := s.DeferReloadAcceptance(t.Context())
	require.NoError(t, s.ReloadConfig(ctx, map[string]any{"revision": 2}))
	require.NoError(t, finish(false))
	require.Equal(t, initial, reactor.GetConfigTree(), "prerequisite: the earlier configuration is back")
	require.Len(t, openErrorEvents(), 1)
}

// TestLeftoverStateStaysOpen accepts a reload after a plugin can have left state behind.
//
// VALIDATES: the event stays open, because the accepted reload does not remove that state.
// PREVENTS: a route of a refused commit that nothing tells the operator to look for.
func TestLeftoverStateStaysOpen(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	s := newTestReloadServer(t, &mockReloadReactor{tree: map[string]any{}}, nil)
	report.RaiseErrorFix(serverEventSource, CodeDoctorConfigReloadRefused, reloadLeftoverSubject, "left behind", fixShowErrors)
	_, finish := s.DeferReloadAcceptance(t.Context())
	require.NoError(t, finish(true))
	require.Len(t, openErrorEvents(), 1)
}

// lateReturnReactor misses the first return it is told of, as a reactor does that the
// restoration starts after it.
type lateReturnReactor struct {
	removalRecoveryReactor
	told, open int
	inReturn   []bool // for each ApplyConfigDiff
}

func (r *lateReturnReactor) BeginConfigReturn() func() {
	r.told++
	if r.told == 1 {
		return func() {}
	}
	r.open++
	return func() { r.open-- }
}

func (r *lateReturnReactor) ApplyConfigDiff(tree map[string]any) error {
	r.inReturn = append(r.inReturn, r.open > 0)
	return r.removalRecoveryReactor.ApplyConfigDiff(tree)
}

// TestRestorationTellsTheReactorItStarted rejects a commit that was applied, over a
// reactor that was not there when the restoration began.
//
// VALIDATES: the earlier configuration is applied inside a return, and each return ends.
// PREVENTS: an undo of `delete bgp` refused for a peer that the start left down.
func TestRestorationTellsTheReactorItStarted(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	reactor := &lateReturnReactor{}
	reactor.tree = map[string]any{"revision": 1}
	s.reactor = reactor
	ctx, finish := s.DeferReloadAcceptance(t.Context())
	require.NoError(t, s.ReloadConfig(ctx, map[string]any{"revision": 2}))
	require.NoError(t, finish(false))
	require.Equal(t, []bool{false, true}, reactor.inReturn)
	require.Zero(t, reactor.open)
}
