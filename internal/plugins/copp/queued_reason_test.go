// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- queued apply log reasons
// Related: apply.go -- logPolicy and queuedPolicyLog

package copp

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/slogutil"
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

// VALIDATES: spec-firewall-vpp-apply-before-connect AC-19 -- copp's queued log
// line names "VPP is not connected" when the backend answered ErrBackendNotReady,
// and "a filter restore is in progress" when a filter restore owns the firewall
// writer.
// PREVENTS: an operator seeing a filter-restore log line when VPP is disconnected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	const backendName = "copp-queued-reason"
	backend := &queuedReasonBackend{}
	require.NoError(t, firewall.RegisterBackend(backendName, func() (firewall.Backend, error) { return backend, nil }))
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(backendName); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	require.NoError(t, firewall.LoadBackend(backendName))

	prevLog := logger()
	var logBuf bytes.Buffer
	setLogger(slogutil.LoggerWithOutput("copp", "info", &logBuf))
	t.Cleanup(func() {
		setLogger(prevLog)
		_ = firewall.RegisterTables(coppOwner, nil)
		_ = firewall.CloseBackend()
	})

	// Reason 1: VPP is not connected.
	backend.notReady = true
	logBuf.Reset()
	require.NoError(t, startPolicy(policyWithRate(100)))
	vppLog := logBuf.String()
	require.Contains(t, vppLog, "VPP is not connected")
	require.NotContains(t, vppLog, "restore")

	// Reason 2: filter restore in progress.
	backend.notReady = false
	logBuf.Reset()
	restore, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"copp-queued-reason-restore"}, backendName)
	require.NoError(t, err)
	applyErr := startPolicy(policyWithRate(50))
	require.NoError(t, restore.Settle())
	require.NoError(t, applyErr)
	restoreLog := logBuf.String()
	require.Contains(t, restoreLog, "a filter restore is in progress")
	require.NotContains(t, restoreLog, "VPP")

	require.NotEqual(t, vppLog, restoreLog)
}
