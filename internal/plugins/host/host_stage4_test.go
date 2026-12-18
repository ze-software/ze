// Design: docs/architecture/host/inventory.md -- Stage 4 Phase 2 Choice C-3(a) offline `show host` pipe parity
// Related: host.go -- offline fallback handler
// Related: register.go -- offline data fallback registration

package host

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	hostinv "github.com/ze-software/ze/internal/component/host"

	// Link host-cmd command registrations (shape, pipe filters, aliases, child boundary)
	// and compiled YANG argument definitions so offline pipe dispatch exercises the exact
	// runtime declarations shipped in `ze`.
	_ "github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/plugins/host-cmd/cmd"
	_ "github.com/ze-software/ze/internal/plugins/host-cmd/yang"
)

type spyOfflineDetector struct {
	mu    sync.Mutex
	calls map[string]int
}

func newSpyOfflineDetector() *spyOfflineDetector {
	return &spyOfflineDetector{calls: make(map[string]int)}
}

func (s *spyOfflineDetector) record(section string) {
	s.mu.Lock()
	s.calls[section]++
	s.mu.Unlock()
}

func (s *spyOfflineDetector) snapshot() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int, len(s.calls))
	maps.Copy(out, s.calls)
	return out
}

func (s *spyOfflineDetector) DetectHost() (*hostinv.HostInfo, error) {
	s.record("host")
	return &hostinv.HostInfo{Hostname: "offline-box", UptimeSeconds: 1200, Timezone: "UTC"}, nil
}

func (s *spyOfflineDetector) DetectPlatform() (*hostinv.PlatformInfo, error) {
	s.record("platform")
	return &hostinv.PlatformInfo{Type: hostinv.PlatformPlainLinux, FDLimitHardMax: 65536}, nil
}

func (s *spyOfflineDetector) DetectKernel() (*hostinv.KernelInfo, error) {
	s.record("kernel")
	return &hostinv.KernelInfo{Release: "6.12.0-offline", Architecture: "amd64", Cmdline: "quiet"}, nil
}

func (s *spyOfflineDetector) DetectCPU() (*hostinv.CPUInfo, error) {
	s.record("cpu")
	return &hostinv.CPUInfo{Vendor: hostinv.CPUVendorAMD, ModelName: "EPYC Test", LogicalCPUs: 16}, nil
}

func (s *spyOfflineDetector) DetectMemory() (*hostinv.MemoryInfo, error) {
	s.record("memory")
	return &hostinv.MemoryInfo{TotalBytes: 8 * 1024 * 1024 * 1024, AvailableBytes: 6 * 1024 * 1024 * 1024}, nil
}

func (s *spyOfflineDetector) DetectNICs() ([]hostinv.NICInfo, error) {
	s.record("nics")
	return []hostinv.NICInfo{
		{Name: "eth0", Driver: "virtio_net", Transport: hostinv.NICTransportPCI, LinkSpeedMbps: 10000, Carrier: true},
		{Name: "eth1", Driver: "virtio_net", Transport: hostinv.NICTransportPCI, LinkSpeedMbps: 0, Carrier: false},
	}, nil
}

func (s *spyOfflineDetector) DetectStorage() (*hostinv.StorageInfo, error) {
	s.record("storage")
	return &hostinv.StorageInfo{
		Devices: []hostinv.StorageDevice{{Name: "vda", SizeBytes: 64 * 1024 * 1024 * 1024, Transport: "virtio"}},
	}, nil
}

func (s *spyOfflineDetector) DetectThermal() (*hostinv.ThermalInfo, error) {
	s.record("thermal")
	return &hostinv.ThermalInfo{Sensors: []hostinv.SensorReading{{Name: "cpu", TempMC: 38000}}}, nil
}

func (s *spyOfflineDetector) DetectDMI() (*hostinv.DMIInfo, error) {
	s.record("dmi")
	return &hostinv.DMIInfo{SystemVendor: "QEMU"}, nil
}

func runOfflineCapture(t *testing.T, input string) (code int, served bool, stdout, stderr string) {
	t.Helper()
	origErr := os.Stderr
	errR, errW, err := os.Pipe()
	require.NoError(t, err)

	os.Stderr = errW

	unanswered := func() command.DaemonUnanswered {
		return command.NewDaemonUnanswered("no ze listens at 127.0.0.1:2222 (connection refused)", "ze start")
	}

	answer, code, served := command.ServeOfflineDataWithOptions(input, "", command.RenderOptions{}, unanswered)

	_ = errW.Close()
	os.Stderr = origErr

	var errBuf bytes.Buffer
	_, _ = io.Copy(&errBuf, errR)
	_ = errR.Close()

	if command.IsPipeError(answer) {
		return 1, served, "", errBuf.String() + answer
	}
	return code, served, answer, errBuf.String()
}

// VALIDATES: spec-cli-command-rationalization-families AC-2, Choice C-3(a) --
// offline `show host` runs the full pipe chain lazily identically to the daemon:
// bare `show host` skips heavy probes, each branch pipe (`| cpu`..`| platform`,
// `| get`) runs only its detector, `| nics | where` composes with generic row
// operators, `| recursive` collects all 9 sections, a word naming no view
// exits 1 with the dispatcher's refusal, which names the word and fixes the line
// with the command's first view (the retired `all` and `nic` included), a lone
// view word (`cpu`, `platform`) runs as its pipe form (AC-9, Choice B), and
// `show host trend` is never shadowed.
// PREVENTS: online/offline divergence on `show host` or silent positional args.
func TestOfflineShowHostPipeParityAndLazyEvaluation(t *testing.T) {
	t.Run("bare show host is lazy and emits offline note", func(t *testing.T) {
		spy := newSpyOfflineDetector()
		t.Cleanup(setOfflineDetectorForTest(spy))

		code, served, stdout, stderr := runOfflineCapture(t, "show host | json")
		require.True(t, served)
		assert.Equal(t, 0, code, "stderr: %s", stderr)
		assert.Contains(t, stderr, "note: this ze process answered show host itself")

		calls := spy.snapshot()
		for _, fast := range []string{"host", "platform", "kernel", "cpu", "memory"} {
			assert.Equal(t, 1, calls[fast])
		}
		for _, heavy := range []string{"nics", "storage", "thermal", "dmi"} {
			assert.Equal(t, 0, calls[heavy])
		}

		var doc map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &doc))
		assert.Contains(t, doc, "host")
		assert.Contains(t, doc, "platform")
	})

	t.Run("branch alias invokes only one detector and supports generic row pipes", func(t *testing.T) {
		spy := newSpyOfflineDetector()
		t.Cleanup(setOfflineDetectorForTest(spy))

		code, served, stdout, stderr := runOfflineCapture(t, "show host | nics | where carrier = true | json")
		require.True(t, served)
		assert.Equal(t, 0, code, "stderr: %s", stderr)
		assert.Equal(t, map[string]int{"nics": 1}, spy.snapshot())

		var doc map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &doc))
		rows, ok := doc["nics"].([]any)
		require.True(t, ok)
		require.Len(t, rows, 1)
		row0, ok := rows[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "eth0", row0["name"])
	})

	t.Run("recursive collects all nine sections", func(t *testing.T) {
		spy := newSpyOfflineDetector()
		t.Cleanup(setOfflineDetectorForTest(spy))

		code, served, stdout, stderr := runOfflineCapture(t, "show host | recursive | json")
		require.True(t, served)
		assert.Equal(t, 0, code, "stderr: %s", stderr)
		for _, sec := range hostinv.TreeBranchNamesForTest() {
			assert.Equal(t, 1, spy.snapshot()[sec], "section %q must be collected under | recursive", sec)
		}

		var doc map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &doc))
		assert.Contains(t, doc, "nics")
		assert.Contains(t, doc, "dmi")
		assert.Contains(t, doc, "storage")
		assert.Contains(t, doc, "thermal")
	})

	t.Run("a word naming no view exits 1 with the views and a pipe fix", func(t *testing.T) {
		spy := newSpyOfflineDetector()
		t.Cleanup(setOfflineDetectorForTest(spy))

		for _, tc := range []struct {
			input       string
			wantProblem string
			wantFix     string
		}{
			// show host declares no default selector, so the fix of a word
			// that is none of its views is the command with its first view. The
			// retired all and nic get the same refusal as any other word: no
			// former spelling is recognized.
			{"show host all", `"show host all" holds the word all, which show host does not take`, "show host | cpu"},
			{"show host nic", `"show host nic" holds the word nic, which show host does not take`, "show host | cpu"},
			{"show host bogus", `"show host bogus" holds the word bogus, which show host does not take`, "show host | cpu"},
		} {
			code, served, stdout, stderr := runOfflineCapture(t, tc.input)
			require.True(t, served, "%s must be served by offline fallback", tc.input)
			assert.Equal(t, 1, code, "%s must exit 1", tc.input)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, tc.wantProblem)
			// The refusal lists the views, so the operator who typed a former
			// spelling reads the view that answers it.
			_, views, listed := strings.Cut(stderr, "its views, typed after a pipe, are ")
			assert.True(t, listed, "%s must list the views, got %q", tc.input, stderr)
			for _, view := range []string{"cpu", "nics", "recursive"} {
				assert.Contains(t, views, view, "%s must name the view %s", tc.input, view)
			}
			// The fix is the last line of the refusal, so the bare command
			// is told apart from a pipe form that starts with it.
			assert.True(t, strings.HasSuffix(strings.TrimRight(stderr, "\n"), "fix: "+tc.wantFix),
				"%s must end its refusal with the fix %q, got %q", tc.input, tc.wantFix, stderr)
			assert.NotContains(t, stderr, "note: this ze process answered", "failed refusal must not emit success note")
		}
		assert.Empty(t, spy.snapshot(), "refused positional args must not run any detector")
	})

	// A line that holds a client flag `show host` does not declare keeps its
	// words as typed in the line reader, so the offline route itself must
	// refuse the flag by name (command.RefuseUndeclaredFlags) before it calls
	// the fallback, rather than answer the overview.
	t.Run("word beside an undeclared flag exits 1 and runs no detector", func(t *testing.T) {
		spy := newSpyOfflineDetector()
		t.Cleanup(setOfflineDetectorForTest(spy))

		for _, input := range []string{"show host all --bogus-flag", "show host bogus --bogus-flag"} {
			code, served, stdout, stderr := runOfflineCapture(t, input)
			require.True(t, served, "%s must be served by offline fallback", input)
			assert.Equal(t, 1, code, "%s must exit 1, stderr: %s", input, stderr)
			assert.Empty(t, stdout, "%s must print no inventory", input)
			assert.Contains(t, stderr, `unexpected flag "--bogus-flag"`, "%s must be refused by the flag's name", input)
			assert.NotContains(t, stderr, "note: this ze process answered", "failed refusal must not emit success note")
		}
		assert.Empty(t, spy.snapshot(), "a refused line must not run any detector")
	})

	// AC-9, Choice B: the offline route runs a lone view word as the daemon
	// route does, as its pipe form.
	t.Run("lone view word runs as its pipe form", func(t *testing.T) {
		for _, view := range []string{"cpu", "platform"} {
			spyWord := newSpyOfflineDetector()
			restoreWord := setOfflineDetectorForTest(spyWord)
			wordCode, wordServed, wordOut, wordErr := runOfflineCapture(t, "show host "+view)
			restoreWord()

			require.True(t, wordServed, "show host %s must be served by offline fallback", view)
			assert.Equal(t, 0, wordCode, "show host %s must exit 0, stderr: %s", view, wordErr)
			assert.Equal(t, map[string]int{view: 1}, spyWord.snapshot(),
				"show host %s must call ONLY detector %q", view, view)

			spyPipe := newSpyOfflineDetector()
			restorePipe := setOfflineDetectorForTest(spyPipe)
			pipeCode, pipeServed, pipeOut, pipeErr := runOfflineCapture(t, "show host | "+view)
			restorePipe()

			require.True(t, pipeServed, "show host | %s must be served by offline fallback", view)
			assert.Equal(t, pipeCode, wordCode, "show host %s must exit as show host | %s does", view, view)
			assert.NotEmpty(t, pipeOut, "show host | %s must print the section", view)
			assert.Equal(t, pipeOut, wordOut, "show host %s must print what show host | %s prints", view, view)
			assert.Equal(t, pipeErr, wordErr, "show host %s must note on stderr what show host | %s notes", view, view)
		}
	})

	t.Run("show host trend is answered by its own fallback, not the show host tree", func(t *testing.T) {
		spy := newSpyOfflineDetector()
		t.Cleanup(setOfflineDetectorForTest(spy))

		// The whole stderr is the trend refusal (trend_offline.go) for the cause
		// runOfflineCapture hands the route. The show host tree would instead
		// refuse "trend" as a retired positional section with pipe guidance, or
		// answer the inventory with the offline note; either breaks equality.
		const wantStderr = "error: show host trend needs the daemon, and " +
			"no ze listens at 127.0.0.1:2222 (connection refused)\n" +
			"the host trend monitor runs inside the daemon and keeps the history of each host resource there, " +
			"so a command the daemon did not answer has no trend to show\n" +
			"fix: ze start\n"

		code, served, stdout, stderr := runOfflineCapture(t, "show host trend")
		require.True(t, served, "show host trend must be served by its own offline data fallback")
		assert.Equal(t, 1, code, "the trend was not answered, so the route must exit 1")
		assert.Empty(t, stdout, "no host inventory may be printed for show host trend")
		assert.Equal(t, wantStderr, stderr)
		assert.Empty(t, spy.snapshot(), "the show host tree must not run any detector for show host trend")
	})
}
