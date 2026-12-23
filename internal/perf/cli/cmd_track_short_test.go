// Design: docs/architecture/system-architecture.md -- le perf track subcommand tests

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: `le perf track --check` with one run to read fails and says it
// cannot detect a regression yet, whether the history holds one run or --last
// narrows it to one.
// PREVENTS: a nightly job that compares nothing and reports no regression.
func TestTrackCheckRefusesASingleRun(t *testing.T) {
	// No t.Parallel() -- captureStderr modifies global os.Stderr.
	const run = `{"dut-name":"ze","family":"ipv4/unicast","convergence-ms":1000,"convergence-stddev-ms":50,"throughput-avg":50000,"throughput-avg-stddev":1000,"latency-p99-ms":10,"latency-p99-stddev-ms":2}` + "\n"

	for _, row := range []struct {
		name, history string
		arguments     []string
	}{
		{"one recorded run", run, []string{"--check"}},
		{"a window of one run", run + run, []string{"--check", "--last", "1"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.ndjson")
			if err := os.WriteFile(path, []byte(row.history), 0o600); err != nil {
				t.Fatalf("writing NDJSON: %v", err)
			}

			var code int

			stderr := captureStderr(t, func() {
				code = cmdTrack(append(row.arguments, path))
			})

			if code == 0 {
				t.Errorf("the check passed with nothing to compare; stderr: %s", stderr)
			}

			if !strings.Contains(stderr, "cannot detect a regression yet") {
				t.Errorf("stderr does not say that no comparison ran: %s", stderr)
			}

			if strings.Contains(stderr, "no regressions detected") {
				t.Errorf("stderr reports a comparison that did not run: %s", stderr)
			}
		})
	}
}
