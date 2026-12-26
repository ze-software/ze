// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- queued drop change reasons
// Related: drop.go -- publishDrop and queuedDropError
// Related: doctor_drop.go -- answerDropCheck

package local

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/ddosevent"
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

// VALIDATES: spec-firewall-vpp-apply-before-connect AC-19 -- ddos-local's queued
// status, doctor finding, and log name "VPP is not connected" when the backend
// answered ErrBackendNotReady, and "a filter restore is in progress" when a filter
// restore owns the firewall writer.
// PREVENTS: an operator seeing a filter-restore message when VPP is disconnected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	useRealFirewall(t)

	const backendName = "ddos-local-queued-reason"
	backend := &queuedReasonBackend{}
	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) { return backend, nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(backendName); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	if err := firewall.LoadBackend(backendName); err != nil {
		t.Fatal(err)
	}
	prevLog := logger()
	var logBuf bytes.Buffer
	setLogger(slogutil.LoggerWithOutput("ddos.local", "error", &logBuf))
	t.Cleanup(func() {
		setLogger(prevLog)
		_ = firewall.RegisterTables(tableName, nil)
		_ = firewall.CloseBackend()
	})

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newTestResponder := func() *responder {
		r := newResponder(enforcing(), nil)
		r.now = func() time.Time { return now }
		publishResponder(t, r)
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
	vppResp.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	vppShowErr, _ := shown(t)["error"].(string)
	vppFindings, err := answerDropCheck(dropCheck, vppResp)
	if err != nil {
		t.Fatal(err)
	}
	if len(vppFindings) != 1 {
		t.Fatalf("doctor findings while VPP not connected = %+v, want 1", vppFindings)
	}
	vppDiag := vppFindings[0].Message
	vppLog := logBuf.String()

	if !strings.Contains(vppShowErr, vppReason) {
		t.Errorf("VPP show error = %q, want VPP reason", vppShowErr)
	}
	if strings.Contains(vppShowErr, forbidRestore) {
		t.Errorf("VPP show error = %q, must not mention restore", vppShowErr)
	}
	if !strings.Contains(vppDiag, vppReason) {
		t.Errorf("VPP diagnostic = %q, want VPP reason", vppDiag)
	}
	if strings.Contains(vppDiag, forbidRestore) {
		t.Errorf("VPP diagnostic = %q, must not mention restore", vppDiag)
	}
	if !strings.Contains(vppLog, vppReason) {
		t.Errorf("VPP log = %q, want VPP reason", vppLog)
	}
	if strings.Contains(vppLog, forbidRestore) {
		t.Errorf("VPP log = %q, must not mention restore", vppLog)
	}

	// Reason 2: filter restore in progress.
	backend.notReady = false
	logBuf.Reset()
	restoreResp := newTestResponder()
	restore, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"ddos-local-queued-reason-restore"}, backendName)
	if err != nil {
		t.Fatal(err)
	}
	restoreResp.onDetected(&ddosevent.AttackDetected{Target: narrow()})
	if err := restore.Settle(); err != nil {
		t.Fatal(err)
	}

	restoreShowErr, _ := shown(t)["error"].(string)
	restoreFindings, err := answerDropCheck(dropCheck, restoreResp)
	if err != nil {
		t.Fatal(err)
	}
	if len(restoreFindings) != 1 {
		t.Fatalf("doctor findings during filter restore = %+v, want 1", restoreFindings)
	}
	restoreDiag := restoreFindings[0].Message
	restoreLog := logBuf.String()

	if !strings.Contains(restoreShowErr, restoreReason) {
		t.Errorf("restore show error = %q, want filter restore reason", restoreShowErr)
	}
	if strings.Contains(restoreShowErr, forbidVPP) {
		t.Errorf("restore show error = %q, must not mention VPP", restoreShowErr)
	}
	if !strings.Contains(restoreDiag, restoreReason) {
		t.Errorf("restore diagnostic = %q, want filter restore reason", restoreDiag)
	}
	if strings.Contains(restoreDiag, forbidVPP) {
		t.Errorf("restore diagnostic = %q, must not mention VPP", restoreDiag)
	}
	if !strings.Contains(restoreLog, restoreReason) {
		t.Errorf("restore log = %q, want filter restore reason", restoreLog)
	}
	if strings.Contains(restoreLog, forbidVPP) {
		t.Errorf("restore log = %q, must not mention VPP", restoreLog)
	}
	if vppShowErr == restoreShowErr {
		t.Errorf("both queued reasons produced identical show error %q", vppShowErr)
	}
	if vppDiag == restoreDiag {
		t.Errorf("both queued reasons produced identical diagnostic %q", vppDiag)
	}
}
