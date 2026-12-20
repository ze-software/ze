// Design: docs/architecture/container/runtime.md -- health-check probe modes and host verifiers

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestShellHealthSubcommands checks the container-side mini-shell health helpers.
//
// VALIDATES: health-file reports missing/ok with exit 1/0, touch creates the
// file, rm deletes it and ignores ENOENT, and health-noisy writes >4 KiB with
// ANSI escape bytes and invalid UTF-8 to both streams while returning its exit code.
// PREVENTS: broken fixture commands causing false reds or vacuous AC-8 output tests.
func TestShellHealthSubcommands(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "healthy")

	var out, errBuf bytes.Buffer
	code, shouldExit := execShellCommand([]string{"health-file", marker}, nil, &out, &errBuf)
	if shouldExit {
		t.Fatal("health-file requested shell exit")
	}
	if code != 1 {
		t.Fatalf("health-file missing exit=%d, want 1", code)
	}
	if !strings.Contains(out.String(), "health=missing") {
		t.Fatalf("health-file missing stdout=%q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code, _ = execShellCommand([]string{"touch", marker}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("touch exit=%d stderr=%q", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code, _ = execShellCommand([]string{"health-file", marker}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("health-file present exit=%d stderr=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "health=ok") {
		t.Fatalf("health-file present stdout=%q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code, _ = execShellCommand([]string{"rm", marker}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("rm present exit=%d stderr=%q", code, errBuf.String())
	}
	code, _ = execShellCommand([]string{"rm", marker}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("rm missing exit=%d, want 0", code)
	}

	out.Reset()
	errBuf.Reset()
	code, _ = execShellCommand([]string{"health-noisy", "7"}, nil, &out, &errBuf)
	if code != 7 {
		t.Fatalf("health-noisy exit=%d, want 7", code)
	}
	if out.Len() <= 4096 {
		t.Fatalf("health-noisy stdout len=%d, want >4096", out.Len())
	}
	if errBuf.Len() <= 4096 {
		t.Fatalf("health-noisy stderr len=%d, want >4096", errBuf.Len())
	}
	if !bytes.Contains(out.Bytes(), []byte("\x1b[31m")) {
		t.Fatal("health-noisy stdout missing ANSI escape sequence")
	}
	if utf8.Valid(out.Bytes()) {
		t.Fatal("health-noisy stdout unexpectedly valid UTF-8")
	}
	if !bytes.Contains(errBuf.Bytes(), []byte("\x1b[31m")) {
		t.Fatal("health-noisy stderr missing ANSI escape sequence")
	}
	if utf8.Valid(errBuf.Bytes()) {
		t.Fatal("health-noisy stderr unexpectedly valid UTF-8")
	}
}

// TestHealthWaitDecodingAndMatching checks row decoding, predicates, and
// snapshot invariance checks used by the health-check .ci suite.
//
// VALIDATES: array and envelope JSON decode, status=absent checks both health
// and health-check omission, last-exit-status=absent, same-run pid/since,
// check-after timestamp ordering, and isCleanOutput control/UTF-8 rejection.
// PREVENTS: brittle predicate bugs or false passes on dirty output.
func TestHealthWaitDecodingAndMatching(t *testing.T) {
	rawArray := `[{"name":"shell-hc","state":"running","health":"healthy","process-id":42,"since":"2026-12-20T00:00:00Z","health-check":{"command":"/bin/sh health-noisy 0","interval":2,"timeout":1,"retries":2,"status":"healthy","consecutive-failures":0,"last-check":"2026-12-20T00:00:05Z","last-exit-status":0,"last-output":"noisy ok"}}]`
	row, found, err := decodeHealthRow([]byte(rawArray), "shell-hc")
	if err != nil {
		t.Fatalf("decodeHealthRow array: %v", err)
	}
	if !found {
		t.Fatal("decodeHealthRow array missed shell-hc")
	}

	snapPath := filepath.Join(t.TempDir(), "run.snap")
	if err := saveHealthSnapshot(snapPath, &row); err != nil {
		t.Fatalf("saveHealthSnapshot: %v", err)
	}

	spec, err := parseHealthWaitSpec("shell-hc", []string{
		"state=running",
		"status=healthy",
		"failures=0",
		"interval=2",
		"retries=2",
		"last-exit-status=0",
		"last-output=noisy",
		"last-output-max-bytes=200",
		"last-output-clean=true",
		"last-check=present",
		"same-run=" + snapPath,
	})
	if err != nil {
		t.Fatalf("parseHealthWaitSpec: %v", err)
	}
	if reason := matchHealthRow(&row, &spec); reason != "" {
		t.Fatalf("matchHealthRow unexpected mismatch: %s", reason)
	}

	specAfter, err := parseHealthWaitSpec("shell-hc", []string{"check-after=" + snapPath})
	if err != nil {
		t.Fatalf("parseHealthWaitSpec check-after: %v", err)
	}
	if reason := matchHealthRow(&row, &specAfter); reason == "" {
		t.Fatal("check-after unexpectedly matched identical timestamp")
	}
	rowLater := row
	detailLater := *row.HealthCheck
	detailLater.LastCheck = "2026-12-20T00:00:07Z"
	rowLater.HealthCheck = &detailLater
	if reason := matchHealthRow(&rowLater, &specAfter); reason != "" {
		t.Fatalf("check-after rejected newer timestamp: %s", reason)
	}

	rawAbsent := `{"containers":[{"name":"shell-hc","state":"running","process-id":42,"since":"2026-12-20T00:00:00Z"}]}`
	absentRow, found, err := decodeHealthRow([]byte(rawAbsent), "shell-hc")
	if err != nil {
		t.Fatalf("decodeHealthRow envelope: %v", err)
	}
	if !found {
		t.Fatal("decodeHealthRow envelope missed shell-hc")
	}
	specAbsent, err := parseHealthWaitSpec("shell-hc", []string{"status=absent", "same-run=" + snapPath})
	if err != nil {
		t.Fatalf("parseHealthWaitSpec absent: %v", err)
	}
	if reason := matchHealthRow(&absentRow, &specAbsent); reason != "" {
		t.Fatalf("matchHealthRow absent mismatch: %s", reason)
	}

	if isCleanOutput("bad\x1b[31m") {
		t.Fatal("isCleanOutput accepted ESC byte")
	}
	if isCleanOutput("bad\xffbyte") {
		t.Fatal("isCleanOutput accepted invalid UTF-8")
	}
	if !isCleanOutput("ok\tclean") {
		t.Fatal("isCleanOutput rejected tab")
	}

	if firstContained("metric_a 1\n", []string{"metric_b", "metric_a"}) != "metric_a" {
		t.Fatal("firstContained missed metric_a")
	}
	if holdsDoctorFinding(`{"code":"doctor-container-unhealthy","message":"container other is unhealthy"}`, "doctor-container-unhealthy", "container shell-hc ") {
		t.Fatal("holdsDoctorFinding matched wrong container")
	}
	rows, err := decodeSessionRows([]byte(`[{"id":1,"container":"shell-hc","user":"admin"}]`))
	if err != nil {
		t.Fatalf("decodeSessionRows error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("decodeSessionRows len=%d, want 1", len(rows))
	}
	if rows[0].Container != "shell-hc" {
		t.Fatalf("decodeSessionRows container=%q, want shell-hc", rows[0].Container)
	}
}
