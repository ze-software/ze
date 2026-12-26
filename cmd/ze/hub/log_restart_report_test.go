// Design: docs/guide/logging.md -- doctor-log-syslog-restart and doctor-log-syslog-pending verification
// Related: log_restart_report.go -- recordBootSystemLog, reconcileLogSyslogRestartReport, checkLogSyslogRestart
// Related: log_syslog_pending.go -- syncSyslogPendingReports, checkLogSyslogPending

package hub

import (
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

type capturedLogRecord struct {
	level   slog.Level
	message string
	attrs   map[string]any
}

type capturedLogHandler struct {
	mu      sync.Mutex
	records []capturedLogRecord
}

func (h *capturedLogHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

func (h *capturedLogHandler) Handle(_ context.Context, r slog.Record) error { //nolint:gocritic // slog.Handler interface requires value receiver for Record.
	attrs := make(map[string]any)
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, capturedLogRecord{
		level:   r.Level,
		message: r.Message,
		attrs:   attrs,
	})
	h.mu.Unlock()
	return nil
}

func (h *capturedLogHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *capturedLogHandler) WithGroup(_ string) slog.Handler      { return h }

func (h *capturedLogHandler) snapshot() []capturedLogRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]capturedLogRecord, len(h.records))
	copy(out, h.records)
	return out
}

func syslogHostCfg(hosts ...slogutil.SyslogHostConfig) slogutil.SystemLogConfig {
	cfg := slogutil.DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Syslog.Enabled = len(hosts) > 0
	cfg.Syslog.Hosts = hosts
	return cfg
}

// TestLogSyslogRestartReport verifies AC-36: comparing boot-time active
// `system log` outputs against accepted reloaded configuration emits one WARN
// log line per new difference, surfaces doctor-log-syslog-restart in
// checkLogSyslogRestart and commit warnings across added, changed, deleted,
// restored, start-time override, and unconfigured-router scenarios.
//
// VALIDATES: AC-36 (doctor-log-syslog-restart on added/changed/deleted/override
// syslog configs, exact Section 6 wording, clearing on revert, silence on
// unconfigured routers, and deduplication across repeated unrelated reloads).
// PREVENTS: silent divergence between running syslog outputs and committed
// configuration or noisy duplicate restart warnings on unrelated commits.
func TestLogSyslogRestartReport(t *testing.T) {
	t.Cleanup(resetLogRestartReport)

	t.Run("changed_repeated_source_deleted_restored", func(t *testing.T) {
		resetLogRestartReport()
		handler := &capturedLogHandler{}
		logger := slog.New(handler)

		bootCfg := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.50", Port: 514})
		recordBootSystemLog(bootCfg, bootCfg, "", "", logger)
		assert.Empty(t, activeLogSyslogRestartWarnings())
		assert.Empty(t, checkLogSyslogRestart(diagnostic.DoctorCheckContext{}))
		assert.Empty(t, handler.snapshot())

		// Reload changes remote host from 192.0.2.50:514 to 192.0.2.60:514.
		changedCfg := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.60", Port: 514})
		reconcileLogSyslogRestartReport(changedCfg, logger)

		wantExact := "doctor-log-syslog-restart: system log syslog still sends to 192.0.2.50:514 until Ze is restarted; " +
			"the configuration says 192.0.2.60:514. fix: run request restart. " +
			"If the environment or CLI that starts Ze sets ze.system.log.syslog.host, " +
			"it wins over the configuration unless overridden on the CLI"
		warnings := activeLogSyslogRestartWarnings()
		require.Equal(t, []string{wantExact}, warnings)

		diags := checkLogSyslogRestart(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, codeDoctorLogSyslogRestart, diags[0].Code)
		assert.Equal(t, wantExact, diags[0].Message)
		assert.Equal(t, "run request restart", diags[0].Fix)

		records := handler.snapshot()
		require.Len(t, records, 1)
		assert.Equal(t, slog.LevelWarn, records[0].level)
		assert.Equal(t, wantExact, records[0].message)
		assert.Equal(t, codeDoctorLogSyslogRestart, records[0].attrs["code"])
		assert.Equal(t, "run request restart", records[0].attrs["fix"])

		// Repeated unrelated reload with the same difference emits no duplicate
		// WARN log line while keeping doctor and commit warnings active.
		reconcileLogSyslogRestartReport(changedCfg, logger)
		assert.Len(t, handler.snapshot(), 1)
		assert.Equal(t, []string{wantExact}, activeLogSyslogRestartWarnings())

		// Reload changes only source-address on the same host/port: new difference
		// includes detail in both sides and emits one new WARN log line.
		srcChangedCfg := syslogHostCfg(slogutil.SyslogHostConfig{
			Address:       "192.0.2.50",
			Port:          514,
			SourceAddress: "192.0.2.1",
		})
		reconcileLogSyslogRestartReport(srcChangedCfg, logger)
		assert.Len(t, handler.snapshot(), 2)
		warnings = activeLogSyslogRestartWarnings()
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "source-address 192.0.2.1")

		// Reload deletes the syslog host entirely (falls back to standard error).
		deletedCfg := syslogHostCfg()
		reconcileLogSyslogRestartReport(deletedCfg, logger)
		assert.Len(t, handler.snapshot(), 3)
		warnings = activeLogSyslogRestartWarnings()
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "192.0.2.50:514")
		assert.Contains(t, warnings[0], "standard error")

		// Reload restores the running host: warning and doctor finding clear.
		reconcileLogSyslogRestartReport(bootCfg, logger)
		assert.Empty(t, activeLogSyslogRestartWarnings())
		assert.Empty(t, checkLogSyslogRestart(diagnostic.DoctorCheckContext{}))
		assert.Len(t, handler.snapshot(), 3)
	})

	t.Run("added_syslog_after_default_boot", func(t *testing.T) {
		resetLogRestartReport()
		handler := &capturedLogHandler{}
		logger := slog.New(handler)

		bootCfg := slogutil.DefaultSystemLogConfig()
		recordBootSystemLog(bootCfg, bootCfg, "", "", logger)
		assert.Empty(t, activeLogSyslogRestartWarnings())

		addedCfg := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.60", Port: 514})
		reconcileLogSyslogRestartReport(addedCfg, logger)
		warnings := activeLogSyslogRestartWarnings()
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "standard error")
		assert.Contains(t, warnings[0], "192.0.2.60:514")
		assert.Contains(t, warnings[0], "fix: run request restart")
		assert.Len(t, handler.snapshot(), 1)
	})

	t.Run("buffer_setting_change", func(t *testing.T) {
		resetLogRestartReport()
		handler := &capturedLogHandler{}
		logger := slog.New(handler)

		bootCfg := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.50", Port: 514})
		recordBootSystemLog(bootCfg, bootCfg, "", "", logger)

		bufChanged := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.50", Port: 514})
		bufChanged.Buffer.MaxEntries = 8192
		reconcileLogSyslogRestartReport(bufChanged, logger)

		warnings := activeLogSyslogRestartWarnings()
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "system log buffer still uses")
		assert.Contains(t, warnings[0], "max-entries 8192")
		assert.Contains(t, warnings[0], "ze.system.log.buffer")
	})

	t.Run("start_time_env_override_vs_file_config", func(t *testing.T) {
		resetLogRestartReport()
		handler := &capturedLogHandler{}
		logger := slog.New(handler)

		// Startup ze.system.log.syslog.host overrides file config 192.0.2.60:514.
		runningCfg := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.50", Port: 514})
		fileCfg := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.60", Port: 514})
		recordBootSystemLog(runningCfg, fileCfg, "", "", logger)

		warnings := activeLogSyslogRestartWarnings()
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "192.0.2.50:514")
		assert.Contains(t, warnings[0], "192.0.2.60:514")
		assert.Contains(t, warnings[0], "ze.system.log.syslog.host")
		assert.Len(t, handler.snapshot(), 1)
	})

	t.Run("bootstrap_destination_override_and_local_match", func(t *testing.T) {
		resetLogRestartReport()
		handler := &capturedLogHandler{}
		logger := slog.New(handler)

		fileCfg := syslogHostCfg(slogutil.SyslogHostConfig{Address: "192.0.2.50", Port: 514})
		recordBootSystemLog(fileCfg, fileCfg, "192.0.2.50:514", "192.0.2.1", logger)

		warnings := activeLogSyslogRestartWarnings()
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "ze.log.source-address")

		// Matching destination and source-address clears the warning.
		matchedCfg := syslogHostCfg(slogutil.SyslogHostConfig{
			Address:       "192.0.2.50",
			Port:          514,
			SourceAddress: "192.0.2.1",
		})
		reconcileLogSyslogRestartReport(matchedCfg, logger)
		assert.Empty(t, activeLogSyslogRestartWarnings())

		// Local bootstrap destination matches configured local syslog cleanly.
		resetLogRestartReport()
		localCfg := slogutil.DefaultSystemLogConfig()
		localCfg.Configured = true
		localCfg.Syslog.Enabled = true
		localCfg.Syslog.Local = true
		recordBootSystemLog(localCfg, localCfg, "local", "", logger)
		assert.Empty(t, activeLogSyslogRestartWarnings())
	})

	t.Run("unconfigured_router_gets_no_report", func(t *testing.T) {
		resetLogRestartReport()
		handler := &capturedLogHandler{}
		logger := slog.New(handler)

		unconfigured := slogutil.DefaultSystemLogConfig()
		recordBootSystemLog(unconfigured, unconfigured, "192.0.2.50:514", "", logger)
		reconcileLogSyslogRestartReport(unconfigured, logger)

		assert.Empty(t, activeLogSyslogRestartWarnings())
		assert.Empty(t, checkLogSyslogRestart(diagnostic.DoctorCheckContext{}))
		assert.Empty(t, handler.snapshot())
	})
}

// TestDoctorLogSyslogPendingReportAndClear verifies AC-18 doctor and report
// bus integration for doctor-log-syslog-pending and confirms both new codes
// are registered in the diagnostic metadata registry.
//
// VALIDATES: AC-18 (doctor-log-syslog-pending registration, report bus raise
// naming host/state/buffered count/system name-server fix, update on
// state transition, and automatic clear once flushed).
// PREVENTS: stale doctor-log-syslog-pending warnings remaining on the report
// bus after a collector connects and flushes its backlog.
func TestDoctorLogSyslogPendingReportAndClear(t *testing.T) {
	t.Cleanup(func() { syncSyslogPendingReports(nil) })

	pendingMeta := diagnostic.Lookup(codeDoctorLogSyslogPending)
	require.NotNil(t, pendingMeta, "doctor-log-syslog-pending must be registered")
	assert.NotEmpty(t, pendingMeta.Title)

	restartMeta := diagnostic.Lookup(codeDoctorLogSyslogRestart)
	require.NotNil(t, restartMeta, "doctor-log-syslog-restart must be registered")
	assert.NotEmpty(t, restartMeta.Title)

	// Raise pending DNS target with no DNS server available.
	syncSyslogPendingReports([]slogutil.SyslogTargetPendingStatus{{
		Target:       "logs.example:514",
		Host:         "logs.example",
		State:        slogutil.SyslogPendingDNS,
		PendingCount: 3,
		NoDNSServer:  true,
	}})

	issue, found := findReportWarning(codeDoctorLogSyslogPending, "logs.example:514")
	require.True(t, found, "doctor-log-syslog-pending warning must be raised on report bus")
	assert.Contains(t, issue.Message, "logs.example:514")
	assert.Contains(t, issue.Message, "awaiting DNS resolution")
	assert.Contains(t, issue.Message, "3 buffered entries")
	assert.Contains(t, issue.Fix, "system name-server")

	// Transition to awaiting connection with 5 buffered entries and 1 dropped.
	syncSyslogPendingReports([]slogutil.SyslogTargetPendingStatus{{
		Target:       "logs.example:514",
		Host:         "logs.example",
		State:        slogutil.SyslogPendingConnect,
		PendingCount: 5,
		DroppedCount: 1,
	}})

	issue, found = findReportWarning(codeDoctorLogSyslogPending, "logs.example:514")
	require.True(t, found)
	assert.Contains(t, issue.Message, "awaiting connection")
	assert.Contains(t, issue.Message, "5 buffered entries")
	assert.Contains(t, issue.Message, "1 dropped")
	assert.Contains(t, issue.Fix, "ze show log recent")

	// Clearing all pending targets removes the warning from the report bus.
	syncSyslogPendingReports(nil)
	_, found = findReportWarning(codeDoctorLogSyslogPending, "logs.example:514")
	assert.False(t, found, "doctor-log-syslog-pending must clear once backlog flushes")
}

func findReportWarning(code, subject string) (report.Issue, bool) {
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Code == code && issue.Subject == subject {
			return *issue, true
		}
	}
	return report.Issue{}, false
}
