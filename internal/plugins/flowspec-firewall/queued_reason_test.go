// Design: docs/guide/flowspec-protected-router.md -- queued FlowSpec rule reasons
// Related: apply.go -- offer, applyConfirmed and queuedApplyError

package flowspecfirewall

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
	"github.com/ze-software/ze/internal/core/report"
)

type queuedReasonBackend struct {
	notReady bool
}

func (b *queuedReasonBackend) Apply([]firewall.Table) error {
	if b.notReady {
		return firewall.ErrBackendNotReady
	}
	return nil
}

func (*queuedReasonBackend) ListTables() ([]firewall.Table, error)                { return nil, nil }
func (*queuedReasonBackend) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }
func (*queuedReasonBackend) Close() error                                         { return nil }
func (*queuedReasonBackend) PrepareTableRestore(context.Context, []firewall.Table, []firewall.Table, string) (firewall.TableRestoreBackendPlan, error) {
	return nil, errors.New("this test prepares no restore")
}

func pendingWarningMessage(t *testing.T) string {
	t.Helper()
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source == reportSource && warnings[i].Code == codeRulesPending && warnings[i].Subject == tableOwner {
			return warnings[i].Message
		}
	}
	t.Fatalf("no active %s warning found in %+v", codeRulesPending, warnings)
	return ""
}

// VALIDATES: spec-firewall-vpp-apply-before-connect AC-19 -- flowspec-firewall's
// pending warning and log line name "VPP is not connected" when the backend
// answered ErrBackendNotReady, and "a filter restore is in progress" when a
// filter restore owns the firewall writer.
// PREVENTS: an operator seeing a filter-restore warning when VPP is disconnected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	const backendName = "flowspec-queued-reason"
	backend := &queuedReasonBackend{}
	require.NoError(t, firewall.RegisterBackend(backendName, func() (firewall.Backend, error) { return backend, nil }))
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(backendName); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	require.NoError(t, firewall.LoadBackend(backendName))
	t.Cleanup(func() {
		_ = firewall.RegisterTables(tableOwner, nil)
		_ = firewall.CloseBackend()
	})
	previous := bridgeMetricsPtr.Load()
	bindMetrics(newReasonRegistry())
	t.Cleanup(func() { bridgeMetricsPtr.Store(previous) })

	// Reason 1: VPP is not connected.
	backend.notReady = true
	var vppLog bytes.Buffer
	vppBridge := refusedRuleBridge(t, slog.New(slog.NewTextHandler(&vppLog, nil)))
	vppBridge.handleSelected(selectedFixture(t, "10.1.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoTCP)))
	vppWarning := pendingWarningMessage(t)

	require.Contains(t, vppWarning, "VPP is not connected")
	require.NotContains(t, vppWarning, "restore")
	require.Contains(t, vppLog.String(), "VPP is not connected")
	require.NotContains(t, vppLog.String(), "restore")

	// Reason 2: filter restore in progress.
	backend.notReady = false
	var restoreLog bytes.Buffer
	restoreBridge := refusedRuleBridge(t, slog.New(slog.NewTextHandler(&restoreLog, nil)))
	restore, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"flowspec-queued-reason-restore"}, backendName)
	require.NoError(t, err)
	restoreBridge.handleSelected(selectedFixture(t, "10.2.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoUDP)))
	require.NoError(t, restore.Settle())
	restoreWarning := pendingWarningMessage(t)

	require.Contains(t, restoreWarning, "a filter restore is in progress")
	require.NotContains(t, restoreWarning, "VPP")
	require.Contains(t, restoreLog.String(), "a filter restore is in progress")
	require.NotContains(t, restoreLog.String(), "VPP")

	require.NotEqual(t, vppWarning, restoreWarning)
	require.NotEqual(t, vppLog.String(), restoreLog.String())
}
