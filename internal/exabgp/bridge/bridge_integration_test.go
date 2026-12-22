//go:build integration

package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Protocol marker constants for startup protocol.
const (
	declareDone    = "declare done"
	capabilityDone = "capability done"
	readyMarker    = "ready"
)

var (
	testZePath     string
	testZeTestPath string
	testTmpDir     string
	testSetupOnce  sync.Once
	testSetupErr   error
)

// TestMain handles setup and cleanup for all integration tests.
func TestMain(m *testing.M) {
	code := m.Run()

	// Cleanup temp directory after all tests complete
	if testTmpDir != "" {
		_ = os.RemoveAll(testTmpDir)
	}

	os.Exit(code)
}

// testBuildMargin is what the builds leave of the test binary's own time, so a
// build that never ends fails with its output instead of the whole binary being
// killed with none.
const testBuildMargin = 30 * time.Second

// setupTestBinaries builds ze and le once for all tests. It MUST be called
// before the context that bounds a bridge is created, so that a cold compile
// spends none of that bound. Its own only bound is the test binary's deadline:
// how long two cold links take is a fact of the machine, not of the bridge.
func setupTestBinaries(t *testing.T) {
	t.Helper()
	testSetupOnce.Do(func() {
		ctx := t.Context()
		if deadline, bounded := t.Deadline(); bounded {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, deadline.Add(-testBuildMargin))
			defer cancel()
		}

		projectRoot, err := findProjectRoot()
		if err != nil {
			testSetupErr = fmt.Errorf("find project root: %w", err)
			return
		}

		testTmpDir, err = os.MkdirTemp("", "ze-integration-*")
		if err != nil {
			testSetupErr = fmt.Errorf("create temp dir: %w", err)
			return
		}

		testZePath = filepath.Join(testTmpDir, "ze")
		// ze_exabgp links `ze exabgp plugin`, the command every test here runs,
		// and feature-gates.txt declares that it requires ze_bgp.
		if testSetupErr = buildTestBinary(ctx, projectRoot, "ze_core,ze_distro,ze_bgp,ze_exabgp", testZePath); testSetupErr != nil {
			return
		}
		testZeTestPath = filepath.Join(testTmpDir, "le")
		if testSetupErr = buildTestBinary(ctx, projectRoot, "ze_le", testZeTestPath); testSetupErr != nil {
			return
		}
		if testSetupErr = startOnce(ctx, t, testZePath, "version"); testSetupErr != nil {
			return
		}
		testSetupErr = startOnce(ctx, t, testZeTestPath, "help")
	})

	if testSetupErr != nil {
		t.Fatal(testSetupErr)
	}
}

// buildTestBinary links ./cmd/ze under tags into path.
func buildTestBinary(ctx context.Context, projectRoot, tags, path string) error {
	//nolint:gosec // Test code, paths from temp dir.
	cmd := exec.CommandContext(ctx, "go", "build", "-tags", tags, "-o", path, "./cmd/ze")
	cmd.Dir = projectRoot
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	// A compiler that outlives a killed go command holds its output open, and
	// the wait for it must end inside testBuildMargin.
	cmd.WaitDelay = 5 * time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("build %s: %w\n%s", filepath.Base(path), errors.Join(err, context.Cause(ctx)), output)
	}
	return nil
}

// startOnce runs a linked binary to its end, so that the cost only its first
// start pays is spent before any test's wait. On a loaded machine the first
// start of a cold ze took 18 seconds and later ones 0.2, against the 2 seconds
// a test gives the bridge for its first line. Every bridge a test starts is
// still timed, so a bridge that is slow on each start still fails. The log
// line says what the first start took, which a later red is judged against.
func startOnce(ctx context.Context, t *testing.T, path, command string) error {
	t.Helper()
	began := time.Now()
	//nolint:gosec // Test code, paths from temp dir.
	cmd := exec.CommandContext(ctx, path, command)
	cmd.WaitDelay = 5 * time.Second
	output, err := cmd.CombinedOutput()
	t.Logf("first start of %s took %s", filepath.Base(path), time.Since(began).Round(time.Millisecond))
	if err != nil {
		return fmt.Errorf("start %s %s: %w\n%s", filepath.Base(path), command, errors.Join(err, context.Cause(ctx)), output)
	}
	return nil
}

// findProjectRoot locates the project root by finding go.mod.
func findProjectRoot() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "list", "-m", "-f", "{{.Dir}}")
	output, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(output)), nil
	}

	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found")
		}
		dir = parent
	}
}

// lineReader provides safe concurrent line reading with timeout.
type lineReader struct {
	lines chan string
	done  chan struct{}
}

func newLineReader(r *bufio.Scanner) *lineReader {
	lr := &lineReader{
		lines: make(chan string, 10),
		done:  make(chan struct{}),
	}

	go func() {
		defer close(lr.lines)
		for r.Scan() {
			select {
			case lr.lines <- r.Text():
			case <-lr.done:
				return
			}
		}
	}()

	return lr
}

func (lr *lineReader) ReadLine(timeout time.Duration) (string, bool) {
	select {
	case line, ok := <-lr.lines:
		return line, ok
	case <-time.After(timeout):
		return "", false
	}
}

func (lr *lineReader) Close() {
	close(lr.done)
}

// stderrCollector safely collects stderr output.
type stderrCollector struct {
	mu   sync.Mutex
	buf  strings.Builder
	done chan struct{}
}

func newStderrCollector(r *bufio.Scanner) *stderrCollector {
	sc := &stderrCollector{done: make(chan struct{})}
	go func() {
		defer close(sc.done)
		for r.Scan() {
			sc.mu.Lock()
			sc.buf.WriteString(r.Text() + "\n")
			sc.mu.Unlock()
		}
	}()
	return sc
}

func (sc *stderrCollector) String() string {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.buf.String()
}

// WaitWithTimeout waits for stderr collection to complete with timeout.
// Returns true if completed, false if timed out.
func (sc *stderrCollector) WaitWithTimeout(timeout time.Duration) bool {
	select {
	case <-sc.done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// StringAfterWait waits briefly for stderr collection then returns output.
// Use this instead of String() to avoid race conditions.
func (sc *stderrCollector) StringAfterWait(timeout time.Duration) string {
	sc.WaitWithTimeout(timeout)
	return sc.String()
}

// sendBridgeEvent delivers one event as the engine does once a plugin is ready:
// body inside the ze-bgp envelope, as the string argument of a deliver-event
// request on the connection's #<id> framing. The bridge drops any other line.
func sendBridgeEvent(t *testing.T, stdin io.Writer, id uint64, body map[string]any) {
	t.Helper()
	event, err := json.Marshal(map[string]any{"type": "bgp", "bgp": body})
	require.NoError(t, err)
	t.Logf("-> %s", event)
	payload, err := json.Marshal(map[string]string{"event": string(event)})
	require.NoError(t, err)
	_, err = fmt.Fprintln(stdin, string(rpc.AppendRequest(nil, id, "ze-plugin-callback:deliver-event", payload)))
	require.NoError(t, err)
}

// readBridgeCommand answers the text of the next command the script caused,
// playing the engine's half of the connection. Each dispatch request is
// answered with a clean terminator, because the bridge holds its next command
// until it is. Two lines are passed over: the ok that acknowledges an event,
// and the flush the bridge itself sends after a batch of routes.
func readBridgeCommand(t *testing.T, stdin io.Writer, reader *lineReader, timeout time.Duration) (string, bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		line, ok := reader.ReadLine(time.Until(deadline))
		if !ok {
			return "", false
		}
		id, verb, payload, err := parseMuxLine(line)
		require.NoError(t, err)
		if verb == "ok" {
			continue
		}
		require.Equal(t, "ze-plugin-engine:dispatch-command", verb)
		var request struct {
			Command string `json:"command"`
		}
		require.NoError(t, json.Unmarshal([]byte(payload), &request))
		answer := strings.TrimRight(string(rpc.AppendAnswerTerminator(nil, id, 0, 0, "")), "\n")
		_, err = fmt.Fprintln(stdin, answer)
		require.NoError(t, err)
		if strings.HasPrefix(request.Command, "request peer ") && strings.HasSuffix(request.Command, " flush") {
			continue
		}
		return request.Command, true
	}
}

// bridgeTestHarness encapsulates a running bridge process for testing.
type bridgeTestHarness struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	reader    *lineReader
	stderrCol *stderrCollector
	t         *testing.T
	// eventID is the request id of the last event sent.
	eventID uint64
}

// bridgeTestLifetime bounds a harness's bridge process from its start, so a
// bridge that hangs is killed.
const bridgeTestLifetime = 15 * time.Second

// newBridgeTestHarness creates and starts a bridge process with the given
// flags. The process is killed bridgeTestLifetime after the binaries are built.
//
// The echo helper parses JSON events, so the bridge is told so. An ExaBGP
// operator declares `encoder json` for such a script, because ExaBGP's default
// is text, and `ze exabgp migrate` writes that leaf as this flag.
func newBridgeTestHarness(t *testing.T, testMode string, flags ...string) *bridgeTestHarness {
	t.Helper()
	setupTestBinaries(t)
	ctx, cancel := context.WithTimeout(context.Background(), bridgeTestLifetime)
	t.Cleanup(cancel)

	args := append([]string{"exabgp", "plugin", "--encoder", "json"}, flags...)
	args = append(args, testZeTestPath, "test", "interop-bgp", "exabgp-api", "echo")

	//nolint:gosec // Test harness, paths from test fixtures.
	cmd := exec.CommandContext(ctx, testZePath, args...)
	cmd.Env = append(os.Environ(), "TEST_MODE="+testMode)

	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)

	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)

	stderr, err := cmd.StderrPipe()
	require.NoError(t, err)

	err = cmd.Start()
	require.NoError(t, err)

	return &bridgeTestHarness{
		cmd:       cmd,
		stdin:     stdin,
		reader:    newLineReader(bufio.NewScanner(stdout)),
		stderrCol: newStderrCollector(bufio.NewScanner(stderr)),
		t:         t,
	}
}

// Close cleans up the harness resources.
func (h *bridgeTestHarness) Close() {
	h.reader.Close()
	_ = h.stdin.Close()
	if h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
	}
	_ = h.cmd.Wait()
}

// CompleteStartup runs through the 5-stage startup protocol.
// Returns the declarations received in stage 1.
func (h *bridgeTestHarness) CompleteStartup() []string {
	h.t.Helper()

	// Stage 1: Read declarations
	var declarations []string
	for {
		line, ok := h.reader.ReadLine(2 * time.Second)
		if !ok {
			h.t.Fatalf("timeout reading declaration, got: %v\nstderr: %s",
				declarations, h.stderrCol.StringAfterWait(100*time.Millisecond))
		}
		declarations = append(declarations, line)
		if line == declareDone {
			break
		}
	}

	// Stage 2: Send config done
	_, err := fmt.Fprintln(h.stdin, "config done") //nolint:errcheck // output
	require.NoError(h.t, err)

	// Stage 3: Read capability done
	for {
		line, ok := h.reader.ReadLine(2 * time.Second)
		if !ok {
			h.t.Fatal("timeout reading capability done")
		}
		if line == capabilityDone {
			break
		}
	}

	// Stage 4: Send registry done
	_, err = fmt.Fprintln(h.stdin, "registry done") //nolint:errcheck // output
	require.NoError(h.t, err)

	// Stage 5: Read ready
	line, ok := h.reader.ReadLine(2 * time.Second)
	require.True(h.t, ok, "timeout reading ready")
	require.Equal(h.t, readyMarker, line)

	return declarations
}

// SendJSON delivers one ze-bgp event body to the bridge.
func (h *bridgeTestHarness) SendJSON(body map[string]any) {
	h.t.Helper()
	h.eventID++
	sendBridgeEvent(h.t, h.stdin, h.eventID, body)
}

// ReadResponse answers the next command the script caused, with timeout.
func (h *bridgeTestHarness) ReadResponse(timeout time.Duration) string {
	h.t.Helper()
	line, ok := readBridgeCommand(h.t, h.stdin, h.reader, timeout)
	if !ok {
		h.t.Fatalf("timeout reading response\nstderr: %s", h.stderrCol.StringAfterWait(100*time.Millisecond))
	}
	h.t.Logf("<- %s", line)
	return line
}

// Stderr returns collected stderr output.
func (h *bridgeTestHarness) Stderr() string {
	return h.stderrCol.StringAfterWait(100 * time.Millisecond)
}

// TestBridgeIntegration_RealPlugin runs the bridge with a real ExaBGP-style plugin.
//
// VALIDATES: Full bridge subprocess works with real plugin translation.
// PREVENTS: Startup protocol failures, JSON translation bugs, command translation bugs.
func TestBridgeIntegration_RealPlugin(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	setupTestBinaries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	//nolint:gosec // Test code, paths from test fixtures.
	bridgeCmd := exec.CommandContext(ctx, testZePath, "exabgp", "plugin", "--encoder", "json",
		"--family", "ipv4/unicast", testZeTestPath, "test", "interop-bgp", "exabgp-api", "echo")
	bridgeCmd.Env = append(os.Environ(), "TEST_MODE=echo")

	stdin, err := bridgeCmd.StdinPipe()
	require.NoError(t, err)

	stdout, err := bridgeCmd.StdoutPipe()
	require.NoError(t, err)

	stderr, err := bridgeCmd.StderrPipe()
	require.NoError(t, err)

	err = bridgeCmd.Start()
	require.NoError(t, err)

	defer func() {
		_ = stdin.Close()
		_ = bridgeCmd.Process.Kill()
		_ = bridgeCmd.Wait()
	}()

	stderrCol := newStderrCollector(bufio.NewScanner(stderr))
	reader := newLineReader(bufio.NewScanner(stdout))
	defer reader.Close()

	// === Stage 1: Read declarations ===
	t.Log("Stage 1: Reading declarations...")
	var declarations []string
	for {
		line, ok := reader.ReadLine(2 * time.Second)
		if !ok {
			t.Fatalf("timeout reading declaration, got: %v\nstderr: %s", declarations, stderrCol.StringAfterWait(100*time.Millisecond))
		}
		t.Logf("  <- %s", line)
		declarations = append(declarations, line)
		if line == declareDone {
			break
		}
	}

	assert.Contains(t, declarations, "declare encoding text")
	assert.Contains(t, declarations, "declare family ipv4 unicast")

	// === Stage 2: Send config done ===
	t.Log("Stage 2: Sending config...")
	_, err = fmt.Fprintln(stdin, "config done") //nolint:errcheck // output
	require.NoError(t, err)

	// === Stage 3: Read capability done ===
	t.Log("Stage 3: Reading capabilities...")
	for {
		line, ok := reader.ReadLine(2 * time.Second)
		if !ok {
			t.Fatal("timeout reading capability done")
		}
		t.Logf("  <- %s", line)
		if line == capabilityDone {
			break
		}
	}

	// === Stage 4: Send registry done ===
	t.Log("Stage 4: Sending registry...")
	_, err = fmt.Fprintln(stdin, "registry done") //nolint:errcheck // output
	require.NoError(t, err)

	// === Stage 5: Read ready ===
	t.Log("Stage 5: Reading ready...")
	line, ok := reader.ReadLine(2 * time.Second)
	require.True(t, ok, "timeout reading ready")
	require.Equal(t, readyMarker, line)

	// === Stage 6: Test announce ===
	t.Log("Stage 6: Testing announce...")

	zebgpEvent := map[string]any{
		"message": map[string]any{"type": "update", "id": 1, "direction": "received"},
		"peer":    map[string]any{"remote": map[string]any{"address": "10.0.0.1", "as": 65001}},
		"update": map[string]any{
			"attr": map[string]any{"origin": "igp"},
			"nlri": map[string]any{"ipv4/unicast": []any{
				map[string]any{"action": "add", "next-hop": "10.0.0.1", "nlri": []any{"192.168.1.0/24"}},
			}},
		},
	}
	sendBridgeEvent(t, stdin, 1, zebgpEvent)

	line, ok = readBridgeCommand(t, stdin, reader, 3*time.Second)
	if !ok {
		t.Fatalf("timeout reading response\nstderr: %s", stderrCol.StringAfterWait(100*time.Millisecond))
	}
	t.Logf("  <- %s", line)

	assert.True(t, strings.HasPrefix(line, "send bgp 10.0.0.1 update text"),
		"expected '''send bgp 10.0.0.1 update text ...''', got: %s", line)
	assert.Contains(t, line, "nhop 10.0.0.1") // Uses actual next-hop from JSON
	assert.Contains(t, line, "nlri add 192.168.1.0/24")

	// === Stage 7: Test withdraw ===
	t.Log("Stage 7: Testing withdraw...")

	withdrawEvent := map[string]any{
		"message": map[string]any{"type": "update", "id": 2, "direction": "received"},
		"peer":    map[string]any{"remote": map[string]any{"address": "10.0.0.1", "as": 65001}},
		"update": map[string]any{
			"nlri": map[string]any{"ipv4/unicast": []any{
				map[string]any{"action": "del", "nlri": []any{"192.168.1.0/24"}},
			}},
		},
	}
	sendBridgeEvent(t, stdin, 2, withdrawEvent)

	line, ok = readBridgeCommand(t, stdin, reader, 3*time.Second)
	if !ok {
		t.Fatalf("timeout reading withdraw response\nstderr: %s", stderrCol.StringAfterWait(100*time.Millisecond))
	}
	t.Logf("  <- %s", line)

	assert.True(t, strings.HasPrefix(line, "send bgp 10.0.0.1 update text"),
		"expected '''send bgp 10.0.0.1 update text ...''', got: %s", line)
	assert.Contains(t, line, "nlri del 192.168.1.0/24")

	t.Log("Integration test passed!")
}

// TestBridgeIntegration_StartupProtocol verifies the 5-stage startup completes.
//
// VALIDATES: Bridge completes startup protocol without hanging.
// PREVENTS: Startup deadlock, missing protocol stages.
func TestBridgeIntegration_StartupProtocol(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	setupTestBinaries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	//nolint:gosec // Test code, paths from test fixtures.
	bridgeCmd := exec.CommandContext(ctx, testZePath, "exabgp", "plugin",
		"--family", "ipv4/unicast",
		"--family", "ipv6/unicast",
		"--route-refresh",
		testZeTestPath, "test", "interop-bgp", "exabgp-api", "echo")
	bridgeCmd.Env = append(os.Environ(), "TEST_MODE=noop")

	stdin, err := bridgeCmd.StdinPipe()
	require.NoError(t, err)

	stdout, err := bridgeCmd.StdoutPipe()
	require.NoError(t, err)

	err = bridgeCmd.Start()
	require.NoError(t, err)

	defer func() {
		_ = stdin.Close()
		_ = bridgeCmd.Process.Kill()
		_ = bridgeCmd.Wait()
	}()

	reader := newLineReader(bufio.NewScanner(stdout))
	defer reader.Close()

	// Stage 1: Read declarations
	var declarations []string
	for {
		line, ok := reader.ReadLine(2 * time.Second)
		require.True(t, ok, "timeout reading declaration")
		declarations = append(declarations, line)
		if line == declareDone {
			break
		}
	}

	assert.Contains(t, declarations, "declare family ipv4 unicast")
	assert.Contains(t, declarations, "declare family ipv6 unicast")

	// Stage 2: Send config done
	_, err = fmt.Fprintln(stdin, "config done") //nolint:errcheck // output
	require.NoError(t, err)

	// Stage 3: Read capability declarations
	var capabilities []string
	for {
		line, ok := reader.ReadLine(2 * time.Second)
		require.True(t, ok, "timeout reading capability")
		capabilities = append(capabilities, line)
		if line == capabilityDone {
			break
		}
	}

	// Verify route-refresh capability (code 2)
	hasRouteRefresh := false
	for _, c := range capabilities {
		if c == "capability hex 2" || strings.HasPrefix(c, "capability hex 2 ") {
			hasRouteRefresh = true
		}
	}
	assert.True(t, hasRouteRefresh, "expected route-refresh capability, got: %v", capabilities)

	// Stage 4: Send registry done
	_, err = fmt.Fprintln(stdin, "registry done") //nolint:errcheck // output
	require.NoError(t, err)

	// Stage 5: Read ready
	line, ok := reader.ReadLine(2 * time.Second)
	require.True(t, ok, "timeout reading ready")
	assert.Equal(t, readyMarker, line)

	t.Log("Startup protocol completed successfully")
}

// TestBridgeIntegration_PluginExit verifies bridge exits cleanly when plugin dies.
//
// VALIDATES: Bridge doesn't hang when plugin exits.
// PREVENTS: Zombie processes, hung tests.
func TestBridgeIntegration_PluginExit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	setupTestBinaries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	//nolint:gosec // Test code, paths from test fixtures.
	bridgeCmd := exec.CommandContext(ctx, testZePath, "exabgp", "plugin", "--encoder", "json",
		"--family", "ipv4/unicast", testZeTestPath, "test", "interop-bgp", "exabgp-api", "echo")
	bridgeCmd.Env = append(os.Environ(), "TEST_MODE=noop")

	stdin, err := bridgeCmd.StdinPipe()
	require.NoError(t, err)

	stdout, err := bridgeCmd.StdoutPipe()
	require.NoError(t, err)

	err = bridgeCmd.Start()
	require.NoError(t, err)

	defer func() {
		_ = stdin.Close()
		_ = bridgeCmd.Process.Kill()
		_ = bridgeCmd.Wait()
	}()

	reader := newLineReader(bufio.NewScanner(stdout))
	defer reader.Close()

	// Complete startup quickly
	for {
		line, ok := reader.ReadLine(2 * time.Second)
		require.True(t, ok, "timeout during startup")
		if line == declareDone {
			break
		}
	}
	_, _ = fmt.Fprintln(stdin, "config done") //nolint:errcheck // output

	for {
		line, ok := reader.ReadLine(2 * time.Second)
		require.True(t, ok, "timeout during startup")
		if line == capabilityDone {
			break
		}
	}
	_, _ = fmt.Fprintln(stdin, "registry done") //nolint:errcheck // output

	line, ok := reader.ReadLine(2 * time.Second)
	require.True(t, ok, "timeout waiting for ready")
	require.Equal(t, readyMarker, line)

	// Send event - plugin exits in noop mode
	sendBridgeEvent(t, stdin, 1, map[string]any{
		"message": map[string]any{"type": "update"},
		"peer":    map[string]any{"remote": map[string]any{"address": "10.0.0.1"}},
		"update": map[string]any{
			"nlri": map[string]any{"ipv4/unicast": []any{
				map[string]any{"action": "add", "nlri": []any{"10.0.0.0/8"}},
			}},
		},
	})

	// Wait for stdout to drain (plugin exited), then close stdin.
	// When the plugin exits, its stdout closes and lineReader's channel drains.
	require.Eventually(t, func() bool {
		_, ok := reader.ReadLine(50 * time.Millisecond)
		return !ok // channel drained or closed means plugin exited
	}, 2*time.Second, time.Millisecond, "plugin should exit after receiving event in noop mode")

	stdin.Close() //nolint:errcheck // test cleanup

	// Bridge should exit without hanging
	done := make(chan error, 1)
	go func() {
		done <- bridgeCmd.Wait()
	}()

	select {
	case err := <-done:
		t.Logf("Bridge exited: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("bridge hung after stdin close")
	}
}

// TestBridgeIntegration_IPv6 verifies IPv6 family translation.
//
// VALIDATES: IPv6 unicast announce/withdraw works correctly.
// PREVENTS: Family string conversion bugs (ipv6/unicast vs ipv6 unicast).
func TestBridgeIntegration_IPv6(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	h := newBridgeTestHarness(t, "echo", "--family", "ipv6/unicast")
	defer h.Close()

	h.CompleteStartup()

	h.SendJSON(map[string]any{
		"message": map[string]any{"type": "update", "direction": "received"},
		"peer":    map[string]any{"remote": map[string]any{"address": "2001:db8::1", "as": 65001}},
		"update": map[string]any{
			"attr": map[string]any{"origin": "igp"},
			"nlri": map[string]any{"ipv6/unicast": []any{
				map[string]any{"action": "add", "next-hop": "2001:db8::1", "nlri": []any{"2001:db8:1::/48"}},
			}},
		},
	})

	line := h.ReadResponse(3 * time.Second)
	assert.Contains(t, line, "send bgp 2001:db8::1")
	assert.Contains(t, line, "mp ipv6/unicast add 2001:db8:1::/48")
}

// TestBridgeIntegration_MultipleNLRI verifies multiple prefixes in single update.
//
// VALIDATES: All NLRIs in an update are processed.
// PREVENTS: Only first NLRI being handled.
func TestBridgeIntegration_MultipleNLRI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	h := newBridgeTestHarness(t, "echo", "--family", "ipv4/unicast")
	defer h.Close()

	h.CompleteStartup()

	h.SendJSON(map[string]any{
		"message": map[string]any{"type": "update", "direction": "received"},
		"peer":    map[string]any{"remote": map[string]any{"address": "10.0.0.1", "as": 65001}},
		"update": map[string]any{
			"attr": map[string]any{"origin": "igp"},
			"nlri": map[string]any{"ipv4/unicast": []any{
				map[string]any{
					"action":   "add",
					"next-hop": "10.0.0.1",
					"nlri":     []any{"192.168.1.0/24", "192.168.2.0/24", "192.168.3.0/24"},
				},
			}},
		},
	})

	// Should receive 3 responses (one per NLRI)
	var responses []string
	for range 3 {
		responses = append(responses, h.ReadResponse(3*time.Second))
	}

	allResponses := strings.Join(responses, "\n")
	assert.Contains(t, allResponses, "192.168.1.0/24")
	assert.Contains(t, allResponses, "192.168.2.0/24")
	assert.Contains(t, allResponses, "192.168.3.0/24")
}

// TestBridgeIntegration_StateMessage verifies state message translation.
//
// VALIDATES: State changes are translated correctly.
// PREVENTS: State messages being dropped or malformed.
func TestBridgeIntegration_StateMessage(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	h := newBridgeTestHarness(t, "log", "--family", "ipv4/unicast")
	defer h.Close()

	h.CompleteStartup()

	h.SendJSON(map[string]any{
		"message": map[string]any{"type": "state", "direction": "received"},
		"peer":    map[string]any{"remote": map[string]any{"address": "10.0.0.1", "as": 65001}},
		"state":   "up",
	})

	// Wait for plugin to process (no command output expected, just log).
	require.Eventually(t, func() bool {
		return strings.Contains(h.Stderr(), "state change: up")
	}, 2*time.Second, time.Millisecond, "plugin should log state change")
}

// TestBridgeIntegration_NotificationMessage verifies notification message translation.
//
// VALIDATES: Notification messages are translated correctly.
// PREVENTS: Notification messages being dropped or malformed.
func TestBridgeIntegration_NotificationMessage(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	h := newBridgeTestHarness(t, "log", "--family", "ipv4/unicast")
	defer h.Close()

	h.CompleteStartup()

	h.SendJSON(map[string]any{
		"message": map[string]any{"type": "notification", "direction": "received"},
		"peer":    map[string]any{"remote": map[string]any{"address": "10.0.0.1", "as": 65001}},
		"notification": map[string]any{
			"code":    6,
			"subcode": 4,
			"data":    "test",
		},
	})

	// Wait for plugin to process.
	require.Eventually(t, func() bool {
		return strings.Contains(h.Stderr(), "notification:")
	}, 2*time.Second, time.Millisecond, "plugin should log notification")
}
