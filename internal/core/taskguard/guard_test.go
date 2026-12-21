package taskguard

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/badpacket"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/flightrec"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

const testRestart = "the session reconnects after the connect-retry backoff"

// logRecords decodes every JSON log line written to buf.
func logRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line is not JSON: %v: %q", err, line)
		}
		records = append(records, record)
	}
	return records
}

// scrape returns the Prometheus text exposition of reg.
func scrape(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	return rec.Body.String()
}

// guardedTask runs a task that defers task.Contain at its top, the way a
// production task does, and panics with value when value is non-nil. It
// returns every *Panic end received and the task's named error result.
func guardedTask(task Task, value any) ([]*Panic, error) {
	var ended []*Panic
	describe := func() Context { return Context{Unit: "192.0.2.1", MessageType: "UPDATE"} }
	run := func() (err error) {
		defer task.Contain(describe, func(p *Panic) {
			ended = append(ended, p)
			err = p
		})
		if value != nil {
			panic(value)
		}
		return nil
	}
	err := run()
	return ended, err
}

// TestGuardRecordsPanic proves AC-2: a recovered panic stops at the boundary,
// writes one ERROR line with every field the operator needs, counts one in
// ze_task_panics_total{component,task}, writes a crash record the listing
// returns, and hands the unit's teardown the panic as an error.
func TestGuardRecordsPanic(t *testing.T) {
	restore := crashlog.SetCrashDirForTest(t.TempDir())
	t.Cleanup(restore)

	var logs bytes.Buffer
	guard := New("bgp", slog.New(slog.NewJSONHandler(&logs, nil)))
	reg := metrics.NewPrometheusRegistry()
	guard.SetMetricsRegistry(reg)
	task := guard.Task("read", testRestart)

	ended, err := guardedTask(task, "boom")

	var p *Panic
	if !errors.As(err, &p) {
		t.Fatalf("task returned %v, want the *Panic end set", err)
	}
	if len(ended) != 1 {
		t.Fatalf("end ran %d times, want 1", len(ended))
	}
	if p.Value != "boom" || p.Unit != "192.0.2.1" || p.MessageType != "UPDATE" {
		t.Fatalf("panic = %+v, want value boom for unit 192.0.2.1 on UPDATE", p)
	}
	if !strings.Contains(string(p.Stack), "guardedTask") {
		t.Errorf("stack does not reach the panicking frame:\n%s", p.Stack)
	}

	records := logRecords(t, &logs)
	if len(records) != 1 {
		t.Fatalf("got %d log lines, want 1: %v", len(records), records)
	}
	line := records[0]
	want := map[string]string{
		"level":        "ERROR",
		"component":    "bgp",
		"task":         "read",
		"unit":         "192.0.2.1",
		"message-type": "UPDATE",
		"panic":        "boom",
		"restart":      testRestart,
		"next":         "ze show crashes | limit name " + p.Report,
	}
	for key, value := range want {
		if line[key] != value {
			t.Errorf("log field %s = %v, want %q", key, line[key], value)
		}
	}
	if msg, _ := line["msg"].(string); !strings.Contains(msg, "internal Ze defect") {
		t.Errorf("log message %q does not say an internal Ze defect ended the unit", msg)
	}
	if stack, _ := line["stack"].(string); !strings.Contains(stack, "guardedTask") {
		t.Errorf("log stack does not reach the panicking frame: %q", stack)
	}

	if got, declared := guard.Panics("read"); got != 1 || !declared {
		t.Errorf("Panics(read) = %d, %v, want 1, true", got, declared)
	}
	if _, declared := guard.Panics("raed"); declared {
		t.Error("Panics answered for a task that was never declared")
	}
	if exposition := scrape(t, reg); !strings.Contains(exposition, `ze_task_panics_total{component="bgp",task="read"} 1`) {
		t.Errorf("metric not incremented once:\n%s", exposition)
	}

	crashes := crashlog.ListCrashes()
	if len(crashes) != 1 {
		t.Fatalf("ListCrashes returned %d records, want 1", len(crashes))
	}
	if crashes[0].Name != p.Report || crashes[0].Kind != crashlog.KindRecovered {
		t.Fatalf("crash record %+v, want %s of kind %s", crashes[0], p.Report, crashlog.KindRecovered)
	}
	if report := crashlog.ReadCrash(p.Report); !strings.Contains(report, "Origin: bgp read, unit 192.0.2.1, message UPDATE") {
		t.Errorf("crash record does not name the unit:\n%s", report)
	}
}

// TestGuardNoPanicIsSilent proves AC-9: with no panic the boundary logs
// nothing, counts nothing, records nothing, raises no report errors and never
// calls end.
func TestGuardNoPanicIsSilent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	restore := crashlog.SetCrashDirForTest(t.TempDir())
	t.Cleanup(restore)

	var logs bytes.Buffer
	guard := New("bgp", slog.New(slog.NewJSONHandler(&logs, nil)))
	reg := metrics.NewPrometheusRegistry()
	guard.SetMetricsRegistry(reg)
	task := guard.Task("read", testRestart)

	ended, err := guardedTask(task, nil)

	if err != nil {
		t.Fatalf("task returned %v with no panic", err)
	}
	if len(ended) != 0 {
		t.Fatalf("end ran %d times with no panic", len(ended))
	}
	if logs.Len() != 0 {
		t.Fatalf("logged with no panic: %s", logs.String())
	}
	if got, declared := guard.Panics("read"); got != 0 || !declared {
		t.Fatalf("Panics(read) = %d, %v with no panic, want 0, true", got, declared)
	}
	if exposition := scrape(t, reg); !strings.Contains(exposition, `ze_task_panics_total{component="bgp",task="read"} 0`) {
		t.Errorf("declared task has no zero series:\n%s", exposition)
	}
	if crashes := crashlog.ListCrashes(); len(crashes) != 0 {
		t.Fatalf("crash records written with no panic: %+v", crashes)
	}
	if errs := report.Errors(0); len(errs) != 0 {
		t.Fatalf("report errors raised with no panic: %+v", errs)
	}
}

// TestGuardCountsBeforeRegistry proves a panic recovered before the component
// had a metrics registry is not lost: the registry, when it arrives, shows it.
func TestGuardCountsBeforeRegistry(t *testing.T) {
	restore := crashlog.SetCrashDirForTest(t.TempDir())
	t.Cleanup(restore)

	guard := New("ospf", slog.New(slog.DiscardHandler))
	task := guard.Task("receive", testRestart)
	_, err := guardedTask(task, 42)
	var p *Panic
	if !errors.As(err, &p) {
		t.Fatalf("task returned %v after a panic, want *Panic", err)
	}
	// A panic value that is neither a string nor an error still reaches the
	// crash record as itself.
	if report := crashlog.ReadCrash(p.Report); !strings.Contains(report, "\n=== Panic ===\n42\n") {
		t.Errorf("integer panic value missing from the crash record:\n%s", report)
	}

	reg := metrics.NewPrometheusRegistry()
	guard.SetMetricsRegistry(reg)
	if exposition := scrape(t, reg); !strings.Contains(exposition, `ze_task_panics_total{component="ospf",task="receive"} 1`) {
		t.Errorf("panic before the registry is missing from the metric:\n%s", exposition)
	}
}

// TestGuardNoCrashDirSaysSo proves the log line tells the operator when no
// crash record could be written, instead of pointing at a record that does not
// exist.
func TestGuardNoCrashDirSaysSo(t *testing.T) {
	restore := crashlog.SetCrashDirForTest("")
	t.Cleanup(restore)

	var logs bytes.Buffer
	guard := New("bgp", slog.New(slog.NewJSONHandler(&logs, nil)))
	task := guard.Task("read", testRestart)
	_, err := guardedTask(task, errors.New("boom"))

	var p *Panic
	if !errors.As(err, &p) {
		t.Fatalf("task returned %v, want *Panic", err)
	}
	if p.Report != "" {
		t.Fatalf("Report = %q with no crash directory", p.Report)
	}
	records := logRecords(t, &logs)
	if len(records) != 1 {
		t.Fatalf("got %d log lines, want 1", len(records))
	}
	if reason, _ := records[0]["crash-record-error"].(string); !strings.Contains(reason, "ze.crash.dir") {
		t.Errorf("log does not say why no record was written: %v", records[0])
	}
	if next, _ := records[0]["next"].(string); strings.Contains(next, "show crashes") {
		t.Errorf("log points at a crash record that was never written: %q", next)
	}
}

// TestGuardRaisesReportErrorAndLogsDoctorCode proves a recovered panic logs
// the doctor-internal-defect code and raises a matching error event on the
// operational report bus with structured detail and crash-report fix command.
//
// VALIDATES: AC-5 -- Task.Contain logs "code": report.CodeInternalDefect and
// raises an error event on internal/core/report with source, code, fix, and
// detail fields so show errors, show doctor, and show system diagnostics surface it.
// PREVENTS: recovered network-input panics staying invisible to show errors
// and show doctor's recent-events check.
func TestGuardRaisesReportErrorAndLogsDoctorCode(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	restore := crashlog.SetCrashDirForTest(t.TempDir())
	t.Cleanup(restore)

	var logs bytes.Buffer
	guard := New("bgp", slog.New(slog.NewJSONHandler(&logs, nil)))
	task := guard.Task("read", testRestart)

	_, err := guardedTask(task, "boom")
	var p *Panic
	if !errors.As(err, &p) {
		t.Fatalf("task returned %v, want *Panic", err)
	}

	records := logRecords(t, &logs)
	if len(records) != 1 {
		t.Fatalf("got %d log lines, want 1", len(records))
	}
	if got := records[0]["code"]; got != report.CodeInternalDefect {
		t.Errorf("log field code = %v, want %q", got, report.CodeInternalDefect)
	}

	errs := report.Errors(0)
	if len(errs) != 1 {
		t.Fatalf("report.Errors(0) returned %d issues, want 1", len(errs))
	}
	issue := errs[0]
	if issue.Source != "bgp" {
		t.Errorf("issue.Source = %q, want %q", issue.Source, "bgp")
	}
	if issue.Code != report.CodeInternalDefect {
		t.Errorf("issue.Code = %q, want %q", issue.Code, report.CodeInternalDefect)
	}
	if issue.Severity != report.SeverityError {
		t.Errorf("issue.Severity = %v, want %v", issue.Severity, report.SeverityError)
	}
	wantFix := "ze show crashes | limit name " + p.Report
	if issue.Fix != wantFix {
		t.Errorf("issue.Fix = %q, want %q", issue.Fix, wantFix)
	}
	wantDetail := map[string]string{
		"task":         "read",
		"unit":         "192.0.2.1",
		"message-type": "UPDATE",
		"panic":        "boom",
		"crash-report": p.Report,
	}
	for k, want := range wantDetail {
		if got := issue.Detail[k]; got != want {
			t.Errorf("issue.Detail[%q] = %v, want %q", k, got, want)
		}
	}
}

// TestGuardReportRaiseFallbackFixWithoutCrashDir proves a recovered panic
// without a writable crash directory still raises an internal-defect error on
// the report bus using the log-inspection fallback fix instead of pointing at
// a nonexistent crash record.
//
// VALIDATES: AC-5 -- when crashDir is empty, report.Errors(0) contains one
// doctor-internal-defect issue with Fix == "ze show log recent | limit level err"
// and no "crash-report" detail key.
// PREVENTS: a report-bus fix command directing operators to a crash file that
// was never written.
func TestGuardReportRaiseFallbackFixWithoutCrashDir(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	restore := crashlog.SetCrashDirForTest("")
	t.Cleanup(restore)

	var logs bytes.Buffer
	guard := New("bgp", slog.New(slog.NewJSONHandler(&logs, nil)))
	task := guard.Task("read", testRestart)

	_, err := guardedTask(task, "boom")
	var p *Panic
	if !errors.As(err, &p) {
		t.Fatalf("task returned %v, want *Panic", err)
	}
	if p.Report != "" {
		t.Fatalf("Report = %q with no crash directory, want empty", p.Report)
	}

	records := logRecords(t, &logs)
	if len(records) != 1 {
		t.Fatalf("got %d log lines, want 1", len(records))
	}
	if got := records[0]["code"]; got != report.CodeInternalDefect {
		t.Errorf("log field code = %v, want %q", got, report.CodeInternalDefect)
	}

	errs := report.Errors(0)
	if len(errs) != 1 {
		t.Fatalf("report.Errors(0) returned %d issues, want 1", len(errs))
	}
	issue := errs[0]
	if issue.Code != report.CodeInternalDefect {
		t.Errorf("issue.Code = %q, want %q", issue.Code, report.CodeInternalDefect)
	}
	if issue.Fix != fallbackFixCommand {
		t.Errorf("issue.Fix = %q, want %q", issue.Fix, fallbackFixCommand)
	}
	if _, hasCrash := issue.Detail["crash-report"]; hasCrash {
		t.Errorf("issue.Detail unexpectedly contains crash-report: %v", issue.Detail["crash-report"])
	}
}

// TestGuardReportRaiseBoundsOversizedFields proves empty component/unit fields
// and oversized multi-byte UTF-8 panic/unit values are bounded cleanly so
// report.RaiseErrorFix always accepts the issue and preserves valid UTF-8.
//
// VALIDATES: AC-5, R-3 -- empty source/subject fall back to "unknown" and
// oversized multi-byte UTF-8 fields truncate at UTF-8 rune boundaries within
// report.SourceMax, report.SubjectMax, report.MessageMax, and report.FixMax.
// PREVENTS: report.validFields silently dropping a recovered panic when a
// panic value or unit identifier is empty or exceeds report bus limits.
func TestGuardReportRaiseBoundsOversizedFields(t *testing.T) {
	t.Run("empty component and unit", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		restore := crashlog.SetCrashDirForTest(t.TempDir())
		t.Cleanup(restore)

		guard := New("", slog.New(slog.DiscardHandler))
		task := guard.Task("read", testRestart)
		func() {
			defer task.Contain(func() Context { return Context{} }, nil)
			panic("nil deref")
		}()

		errs := report.Errors(0)
		if len(errs) != 1 {
			t.Fatalf("report.Errors(0) returned %d issues, want 1", len(errs))
		}
		issue := errs[0]
		if issue.Source != unknownField {
			t.Errorf("issue.Source = %q, want %q", issue.Source, unknownField)
		}
		if issue.Code != report.CodeInternalDefect {
			t.Errorf("issue.Code = %q, want %q", issue.Code, report.CodeInternalDefect)
		}
		if issue.Subject == "" || len(issue.Subject) > report.SubjectMax || !utf8.ValidString(issue.Subject) {
			t.Errorf("issue.Subject invalid: len=%d valid=%v value=%q", len(issue.Subject), utf8.ValidString(issue.Subject), issue.Subject)
		}
		if _, hasMsgType := issue.Detail["message-type"]; hasMsgType {
			t.Errorf("issue.Detail unexpectedly contains message-type: %v", issue.Detail["message-type"])
		}
	})

	t.Run("oversized multi-byte UTF-8 fields", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		restore := crashlog.SetCrashDirForTest(t.TempDir())
		t.Cleanup(restore)

		longComponent := strings.Repeat("é", 100)
		longUnit := strings.Repeat("日", 700)
		longPanic := strings.Repeat("🔥", 600)

		guard := New(longComponent, slog.New(slog.DiscardHandler))
		task := guard.Task("read", testRestart)
		func() {
			defer task.Contain(func() Context { return Context{Unit: longUnit, MessageType: "UPDATE"} }, nil)
			panic(longPanic)
		}()

		errs := report.Errors(0)
		if len(errs) != 1 {
			t.Fatalf("report.Errors(0) returned %d issues, want 1", len(errs))
		}
		issue := errs[0]
		if issue.Source == "" || len(issue.Source) > report.SourceMax || !utf8.ValidString(issue.Source) {
			t.Errorf("issue.Source invalid: len=%d valid=%v", len(issue.Source), utf8.ValidString(issue.Source))
		}
		if issue.Subject == "" || len(issue.Subject) > report.SubjectMax || !utf8.ValidString(issue.Subject) {
			t.Errorf("issue.Subject invalid: len=%d valid=%v", len(issue.Subject), utf8.ValidString(issue.Subject))
		}
		if issue.Message == "" || len(issue.Message) > report.MessageMax || !utf8.ValidString(issue.Message) {
			t.Errorf("issue.Message invalid: len=%d valid=%v", len(issue.Message), utf8.ValidString(issue.Message))
		}
		if issue.Fix == "" || len(issue.Fix) > report.FixMax || !utf8.ValidString(issue.Fix) {
			t.Errorf("issue.Fix invalid: len=%d valid=%v", len(issue.Fix), utf8.ValidString(issue.Fix))
		}
	})

	t.Run("boundReportField boundary cases", func(t *testing.T) {
		if got := boundReportField("", 16, unknownField); got != unknownField {
			t.Errorf("boundReportField empty = %q, want %q", got, unknownField)
		}
		if got := boundReportField("exact", 5, unknownField); got != "exact" {
			t.Errorf("boundReportField exact = %q, want %q", got, "exact")
		}
		if got := boundReportField("🔥", 2, unknownField); got != unknownField {
			t.Errorf("boundReportField rune wider than max = %q, want %q", got, unknownField)
		}
		got := boundReportField("a日b", 3, unknownField)
		if got != "a" || !utf8.ValidString(got) {
			t.Errorf("boundReportField mid-rune = %q (valid=%v), want %q", got, utf8.ValidString(got), "a")
		}
	})
}

// TestGuardTriggersFlightRecorderCapture verifies that a recovered panic
// triggers an automatic flight-recorder snapshot when enabled and stays clean
// with no snapshot when the flight recorder is stopped.
//
// VALIDATES: AC-4 -- Guard.record calls flightrec.CaptureAuto("taskguard-panic",
// p.origin()), capturing a trace snapshot when flightrec is started and
// performing a silent no-op when flightrec is stopped.
// PREVENTS: recovered panics failing to preserve the pre-incident execution
// trace or failing recovery when flight recording is disabled.
func TestGuardTriggersFlightRecorderCapture(t *testing.T) {
	flightrec.ResetForTest()
	t.Cleanup(flightrec.ResetForTest)
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	restore := crashlog.SetCrashDirForTest(t.TempDir())
	t.Cleanup(restore)

	guard := New("bgp", slog.New(slog.DiscardHandler))
	task := guard.Task("read", testRestart)

	_, err := guardedTask(task, "boom-stopped")
	var p *Panic
	if !errors.As(err, &p) {
		t.Fatalf("stopped recorder: task returned %v, want *Panic", err)
	}
	if snaps := flightrec.Snapshots(); len(snaps) != 0 {
		t.Fatalf("stopped recorder captured %d snapshots, want 0", len(snaps))
	}

	if startErr := flightrec.Start(); startErr != nil {
		t.Fatalf("flightrec.Start() failed: %v", startErr)
	}
	_, err = guardedTask(task, "boom-started")
	if !errors.As(err, &p) {
		t.Fatalf("started recorder: task returned %v, want *Panic", err)
	}
	snaps := flightrec.Snapshots()
	if len(snaps) != 1 {
		t.Fatalf("started recorder captured %d snapshots, want 1", len(snaps))
	}
	if snaps[0].Trigger != "taskguard-panic" {
		t.Errorf("snapshot trigger = %q, want %q", snaps[0].Trigger, "taskguard-panic")
	}
	if !strings.Contains(snaps[0].Detail, "bgp read") {
		t.Errorf("snapshot detail = %q, want origin containing %q", snaps[0].Detail, "bgp read")
	}
	if snaps[0].Bytes <= 0 {
		t.Errorf("snapshot bytes = %d, want > 0", snaps[0].Bytes)
	}
}

// TestTaskGuardRecordsBadPacketRawFrame verifies that a panic whose Context
// carries RawFrame records the frame in internal/core/badpacket and attaches
// "bad-packet-id" to both the report detail and the structured error log, while
// callers leaving RawFrame nil do not write a bad-packet record or field.
//
// VALIDATES: AC-6 -- Context.RawFrame triggers badpacket.Record with action
// "task-panic" and attaches "bad-packet-id"; nil RawFrame leaves badpacket
// untouched and omits "bad-packet-id".
// PREVENTS: panic-triggering wire frames being lost or nil-RawFrame callers
// polluting the bad-packet ring with empty records.
func TestTaskGuardRecordsBadPacketRawFrame(t *testing.T) {
	t.Run("with RawFrame records badpacket and attaches bad-packet-id", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		restore := crashlog.SetCrashDirForTest(t.TempDir())
		t.Cleanup(restore)

		beforeCount := badpacket.Count()

		var logs bytes.Buffer
		guard := New("bgp", slog.New(slog.NewJSONHandler(&logs, nil)))
		task := guard.Task("read", testRestart)

		raw := []byte{0xff, 0xff, 0x00, 0x13, 0x02}
		func() {
			defer task.Contain(func() Context {
				return Context{
					Unit:        "192.0.2.10",
					MessageType: "UPDATE",
					RawFrame:    raw,
				}
			}, nil)
			panic("bad wire attribute")
		}()

		if got := badpacket.Count(); got != beforeCount+1 {
			t.Fatalf("badpacket.Count() = %d, want %d", got, beforeCount+1)
		}

		snaps := badpacket.Snapshot(1, "bgp")
		if len(snaps) != 1 {
			t.Fatalf("badpacket.Snapshot(1, bgp) len = %d, want 1", len(snaps))
		}
		pkt := snaps[0]
		if pkt.Protocol != "bgp" || pkt.Peer != "192.0.2.10" || pkt.MessageType != "UPDATE" {
			t.Errorf("packet identity = {Protocol:%q Peer:%q MessageType:%q}, want bgp/192.0.2.10/UPDATE",
				pkt.Protocol, pkt.Peer, pkt.MessageType)
		}
		if pkt.Action != "task-panic" || pkt.Reason != "bad wire attribute" {
			t.Errorf("packet outcome = {Action:%q Reason:%q}, want task-panic / bad wire attribute",
				pkt.Action, pkt.Reason)
		}
		if pkt.Length != len(raw) || pkt.Truncated || pkt.Hex != "ffff001302" {
			t.Errorf("packet payload = {Length:%d Truncated:%v Hex:%q}, want %d false ffff001302",
				pkt.Length, pkt.Truncated, pkt.Hex, len(raw))
		}

		records := logRecords(t, &logs)
		if len(records) != 1 {
			t.Fatalf("got %d log lines, want 1", len(records))
		}
		if got := records[0]["bad-packet-id"]; got != pkt.ID {
			t.Errorf("log bad-packet-id = %v, want %q", got, pkt.ID)
		}

		errs := report.Errors(0)
		if len(errs) != 1 {
			t.Fatalf("report.Errors(0) len = %d, want 1", len(errs))
		}
		if got := errs[0].Detail["bad-packet-id"]; got != pkt.ID {
			t.Errorf("report detail bad-packet-id = %v, want %q", got, pkt.ID)
		}
	})

	t.Run("nil RawFrame leaves badpacket untouched", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		restore := crashlog.SetCrashDirForTest(t.TempDir())
		t.Cleanup(restore)

		beforeCount := badpacket.Count()

		var logs bytes.Buffer
		guard := New("bgp", slog.New(slog.NewJSONHandler(&logs, nil)))
		task := guard.Task("read", testRestart)

		_, err := guardedTask(task, "no frame panic")
		_, isPanic := errors.AsType[*Panic](err)
		if !isPanic {
			t.Fatalf("task returned %v, want *Panic", err)
		}

		if got := badpacket.Count(); got != beforeCount {
			t.Fatalf("badpacket.Count() = %d, want unchanged %d", got, beforeCount)
		}
		records := logRecords(t, &logs)
		if len(records) != 1 {
			t.Fatalf("got %d log lines, want 1", len(records))
		}
		if _, has := records[0]["bad-packet-id"]; has {
			t.Errorf("log unexpectedly carries bad-packet-id: %v", records[0]["bad-packet-id"])
		}
		errs := report.Errors(0)
		if len(errs) != 1 {
			t.Fatalf("report.Errors(0) len = %d, want 1", len(errs))
		}
		if _, has := errs[0].Detail["bad-packet-id"]; has {
			t.Errorf("report detail unexpectedly carries bad-packet-id: %v", errs[0].Detail["bad-packet-id"])
		}
	})
}
