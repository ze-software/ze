// Design: docs/architecture/anomaly/anomaly-2-shape.md -- queued rule change reasons
// Related: rules.go -- settle and queuedChangeError
// Related: doctor_rules.go -- answerRulesCheck

package shape

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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

// VALIDATES: spec-firewall-vpp-apply-before-connect AC-19 -- anomaly-shape's
// queued status, doctor finding, and log name "VPP is not connected" when the
// backend answered ErrBackendNotReady, and "a filter restore is in progress"
// when a filter restore owns the firewall writer.
// PREVENTS: an operator seeing a filter-restore message when VPP is disconnected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	const backendName = "anomaly-shape-queued-reason"
	backend := &queuedReasonBackend{}
	require.NoError(t, firewall.RegisterBackend(backendName, func() (firewall.Backend, error) { return backend, nil }))
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(backendName); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	require.NoError(t, firewall.LoadBackend(backendName))

	prevApply := applyTables
	applyTables = productionApplyTables
	prevLog := logger()
	var logBuf bytes.Buffer
	setLogger(slogutil.LoggerWithOutput("anomaly.shape", "error", &logBuf))
	metricsPtr.Store(&shapeMetrics{
		armed: fakeGauge{}, reverted: &fakeCounter{}, armRefused: &fakeCounter{}, killswitch: &fakeCounter{},
	})
	t.Cleanup(func() {
		applyTables = prevApply
		setLogger(prevLog)
		metricsPtr.Store(nil)
		setGlobalResponder(nil)
		_ = firewall.RegisterTables(owner, nil)
		_ = firewall.CloseBackend()
	})

	newTestResponder := func() *responder {
		r := newResponder(armedCfg())
		r.afterFunc = func(d time.Duration, fn func()) stopper {
			return &clockTimer{after: d, fn: fn}
		}
		setGlobalResponder(r)
		return r
	}

	const (
		vppReason     = "VPP is not connected"
		restoreReason = "a filter restore is in progress"
		forbidRestore = "restore"
		forbidVPP     = "VPP"
	)

	// Reason 1: VPP is not connected.
	backend.notReady = true
	logBuf.Reset()
	vppResp := newTestResponder()
	vppResp.onDetected(det(srcA))
	vppShowErr, _ := showData(t)["error"].(string)
	vppFindings, err := answerRulesCheck(rulesCheck, vppResp)
	require.NoError(t, err)
	require.Len(t, vppFindings, 1)
	vppDiag := vppFindings[0].Message
	vppLog := logBuf.String()

	require.Contains(t, vppShowErr, vppReason)
	require.NotContains(t, vppShowErr, forbidRestore)
	require.Contains(t, vppDiag, vppReason)
	require.NotContains(t, vppDiag, forbidRestore)
	require.Contains(t, vppLog, vppReason)
	require.NotContains(t, vppLog, forbidRestore)

	// Reason 2: filter restore in progress.
	backend.notReady = false
	logBuf.Reset()
	restoreResp := newTestResponder()
	restore, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"anomaly-queued-reason-restore"}, backendName)
	require.NoError(t, err)
	restoreResp.onDetected(det(srcB))
	require.NoError(t, restore.Settle())

	restoreShowErr, _ := showData(t)["error"].(string)
	restoreFindings, err := answerRulesCheck(rulesCheck, restoreResp)
	require.NoError(t, err)
	require.Len(t, restoreFindings, 1)
	restoreDiag := restoreFindings[0].Message
	restoreLog := logBuf.String()

	require.Contains(t, restoreShowErr, restoreReason)
	require.NotContains(t, restoreShowErr, forbidVPP)
	require.Contains(t, restoreDiag, restoreReason)
	require.NotContains(t, restoreDiag, forbidVPP)
	require.Contains(t, restoreLog, restoreReason)
	require.NotContains(t, restoreLog, forbidVPP)

	require.NotEqual(t, vppShowErr, restoreShowErr)
	require.NotEqual(t, strings.TrimSpace(vppDiag), strings.TrimSpace(restoreDiag))
}
