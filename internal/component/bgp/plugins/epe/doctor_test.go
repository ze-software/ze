// Design: docs/architecture/doctor-and-health-checks.md -- doctor tests for bgp-epe.
// Related: register.go -- RunsInProcessOnly registration (AC-38).
// Related: epe_plugin.go -- snapshot replay transient event (AC-39) and teardown code (AC-84).
// Related: register_doctor_codes.go -- codeDoctorBGPEPEReplayFailed registration.

package epe

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type epeDoctorLogBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *epeDoctorLogBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *epeDoctorLogBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureEPELogs(t *testing.T) *epeDoctorLogBuf {
	t.Helper()
	buf := &epeDoctorLogBuf{}
	prev := epeLogger
	epeLogger = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	t.Cleanup(func() { epeLogger = prev })
	return buf
}

type epeTestPublisher struct {
	mu     sync.Mutex
	raises []sdk.Issue
	err    error
}

func (p *epeTestPublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.raises = append(p.raises, issue)
	return nil
}

func (p *epeTestPublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

func (p *epeTestPublisher) snapshot() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]sdk.Issue(nil), p.raises...)
}

// TestDoctorEPERunsInProcessOnly proves AC-38: bgp-epe declares
// RunsInProcessOnly so plugin-external-in-process reports
// doctor-plugin-external-unsupported when configured external. It registers no
// CLI handler, so `ze plugin bgp-epe` is refused with the reason and the fix
// (cli.Run) before any connection.
//
// VALIDATES: AC-38 (epe/register.go).
// PREVENTS: bgp-epe accepted as an external plugin without a doctor error, or
// started as a process that connects first and then ends without the fix.
func TestDoctorEPERunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup(Name)
	require.NotNil(t, reg, "bgp-epe must be registered")
	assert.True(t, reg.RunsInProcessOnly, "bgp-epe must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "bgp-epe must leave the refusal of `ze plugin bgp-epe` to cli.Run")
}

// TestDoctorEPEReplayFailedRaisesEventAndLogsCode proves AC-39: when EPE
// snapshot replay fails, bgp-epe logs Error with doctor-bgp-epe-replay-failed
// and raises a transient error event through issuequeue with its registered code
// and fix command.
//
// VALIDATES: AC-39 (epe/epe_plugin.go).
// PREVENTS: silent EPE snapshot replay failures leaving bgp-ls-export stale without an event.
func TestDoctorEPEReplayFailedRaisesEventAndLogsCode(t *testing.T) {
	meta := diagnostic.Lookup(codeDoctorBGPEPEReplayFailed)
	require.NotNil(t, meta, "codeDoctorBGPEPEReplayFailed must be registered")
	assert.Equal(t, codeDoctorBGPEPEReplayFailed, meta.Code)

	logs := captureEPELogs(t)
	pub := &epeTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)

	cause := errors.New("event bus rejected snapshot")
	reportEPEReplayFailure(q, cause)
	q.Flush()

	issues := pub.snapshot()
	require.Len(t, issues, 1)
	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, codeDoctorBGPEPEReplayFailed, issues[0].Code)
	assert.Equal(t, Name, issues[0].Subject)
	assert.Contains(t, issues[0].Message, cause.Error())
	assert.Equal(t, fixEPEShowDoctor, issues[0].Fix)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPEPEReplayFailed)

	// When the daemon refuses the report, the callback logs Warn with the same code.
	pub.mu.Lock()
	pub.err = errors.New("report bus rate limit")
	pub.mu.Unlock()
	reportEPEReplayFailure(q, cause)
	q.Flush()
	assert.Contains(t, logs.String(), "level=WARN")
	assert.Contains(t, logs.String(), "did not reach the daemon's report bus")
}

// TestDoctorEPETeardownLogsInternalDefectCode proves AC-84: an EPE teardown
// failure at stop logs Error carrying doctor-internal-defect, while a clean
// stop logs nothing.
//
// VALIDATES: AC-84 (epe/epe_plugin.go).
// PREVENTS: an uncovered Error log on EPE teardown failure.
func TestDoctorEPETeardownLogsInternalDefectCode(t *testing.T) {
	writer := &refusingEPEWriter{refusal: errors.New("netlink writer unavailable")}
	source, _ := newRefusalSource(t, writer)

	logs := captureEPELogs(t)
	stopEPESource(source)
	assert.Contains(t, logs.String(), "BGP EPE teardown failed")
	assert.Contains(t, logs.String(), "code="+diagnostic.CodeDoctorInternalDefect)

	// Clean teardown emits no error log.
	writer.refusal = nil
	cleanLogs := captureEPELogs(t)
	stopEPESource(source)
	assert.Empty(t, cleanLogs.String())
}
