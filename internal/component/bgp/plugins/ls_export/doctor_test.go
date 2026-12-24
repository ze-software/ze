// Design: docs/architecture/doctor-and-health-checks.md -- doctor tests for bgp-ls-export.
// Related: register.go -- RunsInProcessOnly registration (AC-38).
// Related: doctor.go, export_state.go, export_plugin.go -- bgp-ls-export-state runtime check (AC-40).
// Related: register_doctor_codes.go -- codeDoctorBGPLSExportStale registration.

package ls_export

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type lsDoctorLogBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lsDoctorLogBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lsDoctorLogBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureLSExportLogs(t *testing.T) *lsDoctorLogBuf {
	t.Helper()
	buf := &lsDoctorLogBuf{}
	prev := exportLogger
	exportLogger = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	t.Cleanup(func() { exportLogger = prev })
	return buf
}

// TestDoctorLSExportRunsInProcessOnly proves AC-38: bgp-ls-export declares
// RunsInProcessOnly so plugin-external-in-process reports
// doctor-plugin-external-unsupported when configured external. It registers no
// CLI handler, so `ze plugin bgp-ls-export` is refused with the reason and the
// fix (cli.Run) before any connection.
//
// VALIDATES: AC-38 (ls_export/register.go).
// PREVENTS: bgp-ls-export accepted as an external plugin without a doctor error,
// or started as a process that connects first and then ends without the fix.
func TestDoctorLSExportRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup(exporterName)
	require.NotNil(t, reg, "bgp-ls-export must be registered")
	assert.True(t, reg.RunsInProcessOnly, "bgp-ls-export must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "bgp-ls-export must leave the refusal of `ze plugin bgp-ls-export` to cli.Run")
}

// TestDoctorLSExportCleanAndUnknownCheck proves a healthy exporter reports no
// findings, declares doctor-bgp-ls-export-stale in the runtime phase, and
// refuses unknown check names.
//
// VALIDATES: AC-40 clean state and check declaration.
// PREVENTS: false-positive warnings on a healthy exporter or silent acceptance of unknown check names.
func TestDoctorLSExportCleanAndUnknownCheck(t *testing.T) {
	meta := diagnostic.Lookup(codeDoctorBGPLSExportStale)
	require.NotNil(t, meta, "codeDoctorBGPLSExportStale must be registered")
	assert.Equal(t, codeDoctorBGPLSExportStale, meta.Code)

	decls := lsExportDoctorDeclarations()
	require.Len(t, decls, 1)
	assert.Equal(t, lsExportStateDoctorName, decls[0].Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, decls[0].Phase)
	assert.Equal(t, []string{codeDoctorBGPLSExportStale}, decls[0].Codes)

	delivery := &exportDelivery{commands: make(map[string][]string)}
	exporter := newTopologyExporter(delivery)
	findings, err := exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	_, err = exporter.doctorCheck("bgp-ls-export-unknown")
	require.Error(t, err)
	assert.Contains(t, err.Error(), fixLSExportShowDoctor)
}

// TestDoctorLSExportSourceSnapshotRefusedAndClears proves AC-40 source snapshot
// refusal: a refused snapshot (nil or conflicting) is reported under
// doctor-bgp-ls-export-stale naming source and reason, and clears once a valid
// snapshot from that source succeeds.
//
// VALIDATES: AC-40 per-source snapshot refusal tracking.
// PREVENTS: refused BGP-LS topology snapshots going unreported in show doctor.
func TestDoctorLSExportSourceSnapshotRefusedAndClears(t *testing.T) {
	delivery := &exportDelivery{commands: make(map[string][]string)}
	exporter := newTopologyExporter(delivery)
	exporter.configure(exportConfig{enabled: true})

	require.Error(t, exporter.replace("isis", nil))

	findings, err := exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPLSExportStale, findings[0].Code)
	assert.Equal(t, lsExportSeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "isis")
	assert.Contains(t, findings[0].Message, "nil native topology snapshot")
	assert.Equal(t, fixLSExportShowConfig, findings[0].Fix)

	// A subsequent valid snapshot from the same source clears the error.
	valid := &linkstateevents.Snapshot{
		Domain: linkstateevents.Domain{Protocol: linkstateevents.ISISLevel1},
		Nodes:  []linkstateevents.Node{{ID: nativeTestNode()}},
	}
	require.NoError(t, exporter.replace("isis", valid))
	findings, err = exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)
}

// TestDoctorLSExportPeerAdvertisementFailedAndClears proves AC-40 peer
// advertisement failure: a failing BGP-LS peer is reported under
// doctor-bgp-ls-export-stale naming peer and reason with clear-peer fix, and
// clears once advertisement succeeds or the peer session drops.
//
// VALIDATES: AC-40 per-peer advertisement error tracking.
// PREVENTS: stale BGP-LS peer views going unreported in show doctor.
func TestDoctorLSExportPeerAdvertisementFailedAndClears(t *testing.T) {
	delivery := &exportDelivery{refused: "192.0.2.8", commands: make(map[string][]string)}
	exporter := newTopologyExporter(delivery)
	exporter.configure(exportConfig{enabled: true})
	exporter.peerState("192.0.2.8", true)
	exporter.peerState("192.0.2.9", true)

	snapshot := &linkstateevents.Snapshot{
		Domain: linkstateevents.Domain{Protocol: linkstateevents.ISISLevel1},
		Nodes:  []linkstateevents.Node{{ID: nativeTestNode()}},
	}
	require.NoError(t, exporter.replace("isis", snapshot))
	require.Error(t, exporter.reconcile(context.Background()))

	findings, err := exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPLSExportStale, findings[0].Code)
	assert.Equal(t, lsExportSeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "192.0.2.8")
	assert.Contains(t, findings[0].Message, "collector unavailable")
	assert.Equal(t, "ze request peer 192.0.2.8 teardown 4", findings[0].Fix)

	// Successful reconcile clears the peer error.
	delivery.refused = ""
	require.NoError(t, exporter.reconcile(context.Background()))
	findings, err = exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	// A second failure clears when the peer goes down.
	delivery.refused = "192.0.2.8"
	exporter.peerRefresh("192.0.2.8")
	require.Error(t, exporter.reconcile(context.Background()))
	findings, err = exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)

	exporter.peerState("192.0.2.8", false)
	findings, err = exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)
}

// TestDoctorLSExportSnapshotRequestFailedAndWorkerLogCode proves AC-40 snapshot
// request failures are reported in doctor, cleared on recovery, and logged with
// doctor-bgp-ls-export-stale by the background worker.
//
// VALIDATES: AC-40 snapshot request tracking and coded worker Error logs.
// PREVENTS: failed snapshot requests or worker advertisement errors lacking doctor code coverage.
func TestDoctorLSExportSnapshotRequestFailedAndWorkerLogCode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureLSExportLogs(t)
		delivery := &exportDelivery{refused: "192.0.2.8", commands: make(map[string][]string)}
		exporter := newTopologyExporter(delivery)
		defer exporter.stopWorker()

		reqErr := errors.New("event bus unavailable")
		var failReq sync.Mutex
		failing := true
		request := func() error {
			failReq.Lock()
			defer failReq.Unlock()
			if failing {
				return reqErr
			}
			return nil
		}

		exporter.peerState("192.0.2.8", true)
		exporter.resume(context.Background(), exportConfig{enabled: true}, request)
		require.Error(t, exporter.start(request))

		findings, err := exporter.doctorCheck(lsExportStateDoctorName)
		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Equal(t, codeDoctorBGPLSExportStale, findings[0].Code)
		assert.Equal(t, lsExportSeverityWarning, findings[0].Severity)
		assert.Contains(t, findings[0].Message, reqErr.Error())
		assert.Equal(t, "ze show log recent", findings[0].Fix)

		// Trigger worker replay and failed reconcile to verify coded Error logs.
		snapshot := &linkstateevents.Snapshot{
			Domain: linkstateevents.Domain{Protocol: linkstateevents.ISISLevel1},
			Nodes:  []linkstateevents.Node{{ID: nativeTestNode()}},
		}
		exporter.configure(exportConfig{enabled: true})
		require.NoError(t, exporter.replace("isis", snapshot))
		synctest.Wait()

		out := logs.String()
		assert.Contains(t, out, "native topology snapshot request failed")
		assert.Contains(t, out, "native topology advertisement failed")
		assert.Contains(t, out, "code="+codeDoctorBGPLSExportStale)

		// Recovery clears snapshot request error.
		failReq.Lock()
		failing = false
		failReq.Unlock()
		require.NoError(t, exporter.start(request))
		findings, err = exporter.doctorCheck(lsExportStateDoctorName)
		require.NoError(t, err)
		for _, f := range findings {
			assert.NotContains(t, f.Message, "snapshot request failed")
		}
	})
}
