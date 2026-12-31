package host

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: with no daemon, show system kernel log reaches its own fallback,
// which refuses with the cause the route met and that cause's fix, exits 1 and
// prints no payload.
// PREVENTS: the fallback of show system kernel taking the line by its longer
// prefix match and answering a request for the log with the kernel audit.
// Method: the registered fallback, looked up and served as the CLI does when
// the daemon gives no answer, with the audit detector counting its calls.
func TestShowSystemKernelLogOfflineHasItsOwnFallback(t *testing.T) {
	path, covered := command.OfflineFallbackPath([]string{"show", "system", "kernel", "log"})
	if !covered {
		t.Fatal("no offline fallback answers show system kernel log")
	}
	if path != cmdOfflineShowKernelLog {
		t.Errorf("show system kernel log matched the fallback of %q, leaving the rest as its arguments", path)
	}

	det := buildSyntheticOfflineKernelDetector(t)
	t.Cleanup(setOfflineKernelAuditDetectorForTest(det))

	code, served, stdout, stderr := runOfflineCapture(t, "show system kernel log")
	if !served {
		t.Fatal("show system kernel log was not served by the offline route")
	}
	if code != 1 {
		t.Errorf("exit = %d, want 1: the log was not answered", code)
	}
	if stdout != "" {
		t.Errorf("the refusal carries an answer: %q", stdout)
	}
	if det.calls != 0 {
		t.Errorf("the kernel audit ran %d times for a request for the log", det.calls)
	}
	for _, want := range []string{
		"show system kernel log needs the daemon, and no ze listens at 127.0.0.1:2222 (connection refused)",
		"fix: ze start",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to hold %q", stderr, want)
		}
	}
}
