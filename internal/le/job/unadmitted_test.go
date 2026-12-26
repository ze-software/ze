// Design: docs/architecture/core-design.md -- telemetry for compilation outside job admission
package job

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRecordUnadmittedAppendsSanitizedRows proves RecordUnadmitted writes
// 4-column tab-separated telemetry rows under tmp/.ze-unadmitted-duration.txt.
//
// VALIDATES: RecordUnadmitted creates tmp/ as needed, appends rows with kind,
// whole-second duration, UTC timestamp, and sanitized detail, clamps negative
// durations to 0, and ignores empty root or kind without failing.
// PREVENTS: unadmitted compilation generators (post-edit lint, commit compile,
// commit/push lint, launcher builds) remaining invisible to load diagnostics or
// emitting malformed rows with embedded tabs or newlines.
func TestRecordUnadmittedAppendsSanitizedRows(t *testing.T) {
	root := t.TempDir()
	RecordUnadmitted("", "commit-compile", "ignored", time.Second)
	RecordUnadmitted(root, "", "ignored", time.Second)
	RecordUnadmitted(root, "post-edit-lint", "./internal/le/job\textra\nline", 4500*time.Millisecond)
	RecordUnadmitted(root, "commit-compile", "ok", -2*time.Second)

	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(UnadmittedDurationFile)))
	if err != nil {
		t.Fatalf("read unadmitted duration file: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d rows, want 2:\n%s", len(lines), raw)
	}

	first := strings.Split(lines[0], "\t")
	if len(first) != 4 {
		t.Fatalf("first row has %d columns, want 4: %q", len(first), lines[0])
	}
	if first[0] != "post-edit-lint" || first[1] != "4" || first[3] != "./internal/le/job extra line" {
		t.Errorf("first row = %q, want kind=post-edit-lint seconds=4 detail='./internal/le/job extra line'", first)
	}
	if _, parseErr := time.Parse("2006-01-02T15:04:05Z", first[2]); parseErr != nil {
		t.Errorf("first row timestamp %q is not UTC RFC3339: %v", first[2], parseErr)
	}

	second := strings.Split(lines[1], "\t")
	if len(second) != 4 {
		t.Fatalf("second row has %d columns, want 4: %q", len(second), lines[1])
	}
	if second[0] != "commit-compile" || second[1] != "0" || second[3] != "ok" {
		t.Errorf("second row = %q, want kind=commit-compile seconds=0 detail=ok", second)
	}
}
