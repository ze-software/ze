// Design: docs/architecture/diagnostics/crash-capture.md -- offline crash file CLI
// Related: register.go -- the offline show crashes fallback these drive
// Related: selection.go -- the pipe operations that select a report

package crashes_test

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/crashlog"

	// Link the show crashes registrations the ze binary carries: the YANG
	// argument definitions, and the pipe filters `| latest` and `| limit name`,
	// so the offline route partitions the chain as it does in ze.
	_ "github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/plugins/crashes/cmd"
	_ "github.com/ze-software/ze/internal/plugins/crashes/yang"
)

const (
	olderReport = "crash-20260905-100000.log"
	newerReport = "crash-20260905-110000.log"
	olderMarker = "OLDER-REPORT-BODY"
	newerMarker = "NEWER-REPORT-BODY"
)

// offlineAnswer is what the offline route printed for one line.
type offlineAnswer struct {
	rendered string
	stderr   string
	code     int
	served   bool
}

// withTwoReports stores two crash reports in a fresh crash directory.
func withTwoReports(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	reports := map[string]string{olderReport: olderMarker, newerReport: newerMarker}
	for name, marker := range reports {
		body := "=== Ze Crash Report ===\n" + marker + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write report: %v", err)
		}
	}
	t.Cleanup(crashlog.SetCrashDirForTest(dir))
}

// serveOffline runs line through the route the CLI takes when the daemon did
// not answer, with stderr captured.
func serveOffline(t *testing.T, line string) offlineAnswer {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	saved := os.Stderr
	os.Stderr = writer
	unanswered := func() command.DaemonUnanswered {
		return command.NewDaemonUnanswered("no ze listens at 127.0.0.1:1 (connection refused)", "ze start")
	}
	var result offlineAnswer
	result.rendered, result.code, result.served = command.ServeOfflineDataWithOptions(line, "", command.RenderOptions{}, unanswered)
	os.Stderr = saved
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	printed, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	result.stderr = string(printed)
	if !result.served {
		t.Fatalf("%q was not served by an offline data fallback", line)
	}
	return result
}

// decodeAnswer decodes a `| json` rendering.
func decodeAnswer(t *testing.T, rendered string) map[string]any {
	t.Helper()
	var answer map[string]any
	if err := json.Unmarshal([]byte(rendered), &answer); err != nil {
		t.Fatalf("decode %q: %v", rendered, err)
	}
	return answer
}

// VALIDATES: with the daemon down, `show crashes | limit name <file>` reaches
// the crashes fallback with its selector and answers that one report, and
// `| latest` answers the newest one.
// PREVENTS: the pipe chain being dropped on the way to the offline fallback,
// which answered the full listing for a line that selected one report: a
// silently wrong answer (test/ui/cli-crashes-kernel-kind.ci).
// Method: two stored reports, each selector run through the offline data
// route the CLI takes, and the content of the answer read back.
func TestOfflineShowCrashesHonorsSelectors(t *testing.T) {
	withTwoReports(t)
	cases := []struct {
		name, line, want, notWant string
	}{
		{"limit name", "show crashes | limit name " + olderReport + " | json", olderMarker, newerMarker},
		{"latest", "show crashes | latest | json", newerMarker, olderMarker},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := serveOffline(t, tc.line)
			if result.code != 0 {
				t.Fatalf("exit = %d, want 0; stderr %q", result.code, result.stderr)
			}
			answer := decodeAnswer(t, result.rendered)
			if _, listed := answer["crashes"]; listed {
				t.Fatalf("%q answered the listing: %v", tc.line, answer)
			}
			content, ok := answer["content"].(string)
			if !ok {
				t.Fatalf("answer carries no report content: %v", answer)
			}
			if !strings.Contains(content, tc.want) {
				t.Errorf("content = %q, want the report holding %q", content, tc.want)
			}
			if strings.Contains(content, tc.notWant) {
				t.Errorf("content = %q, holds the other report %q", content, tc.notWant)
			}
			if !strings.Contains(result.stderr, "note: this ze process answered show crashes itself") {
				t.Errorf("stderr = %q, want the note that this process answered", result.stderr)
			}
		})
	}
}

// VALIDATES: with no selector the offline fallback answers the listing, in the
// daemon's shape.
// PREVENTS: a fix for the selectors that loses the listing.
func TestOfflineShowCrashesListsWithNoSelector(t *testing.T) {
	withTwoReports(t)
	result := serveOffline(t, "show crashes | json")
	if result.code != 0 {
		t.Fatalf("exit = %d, want 0; stderr %q", result.code, result.stderr)
	}
	answer := decodeAnswer(t, result.rendered)
	rows, ok := answer["crashes"].([]any)
	if !ok || len(rows) != 2 {
		t.Fatalf("crashes = %v, want the two stored reports", answer["crashes"])
	}
	if _, ok := answer["readiness"].(map[string]any); !ok {
		t.Errorf("the listing carries no readiness block: %v", answer)
	}
}

// VALIDATES: a name no stored report carries is refused, exit 1 and no
// answer, listing the stored reports (AC-13, the owner rule of the `name`
// kind), and two selectors at once are refused without an answer.
// PREVENTS: the offline crash viewer reporting success on a missing report,
// which would mislead an operator inspecting a crash, or a refusal that does
// not say which reports exist.
func TestOfflineShowCrashesRefusesAMissingOrDoubleSelection(t *testing.T) {
	withTwoReports(t)
	missing := serveOffline(t, "show crashes | limit name crash-20000101-000000.log | json")
	if missing.code != 1 {
		t.Errorf("missing report: exit = %d, want 1", missing.code)
	}
	if missing.rendered != "" {
		t.Errorf("missing report answered %q, want no answer", missing.rendered)
	}
	for _, want := range []string{`no stored crash report named "crash-20000101-000000.log"`, olderReport, "ze show crashes"} {
		if !strings.Contains(missing.stderr, want) {
			t.Errorf("missing report: stderr = %q, want it to name %q", missing.stderr, want)
		}
	}
	if strings.Contains(missing.stderr, "note:") {
		t.Errorf("a missing report was followed by the answer note: %q", missing.stderr)
	}

	both := serveOffline(t, "show crashes | latest | limit name "+olderReport)
	if both.code != 1 {
		t.Errorf("two selectors: exit = %d, want 1", both.code)
	}
	if both.rendered != "" {
		t.Errorf("two selectors answered %q, want no answer", both.rendered)
	}
	if !strings.Contains(both.stderr, "give | latest or | limit name, not both") {
		t.Errorf("two selectors: stderr = %q, want the refusal", both.stderr)
	}
}
