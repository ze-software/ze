package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func captureInterface04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	for _, check := range []struct {
		command string
		want    []string
	}{
		{"show capture interface nonexistent-iface-xyz-99", []string{"interface not found", "not available"}},
		{"show capture interface", []string{"required argument missing: iface", "not available"}},
	} {
		status, value, err := command04(ctx, p, check.command)
		if err != nil {
			return err
		}
		if status != statusError {
			return fmt.Errorf("%s: expected error, got %s", check.command, status)
		}
		text := fmt.Sprint(value)
		if !strings.Contains(text, check.want[0]) && !strings.Contains(text, check.want[1]) {
			return fmt.Errorf("%s: unexpected error message: %v", check.command, value)
		}
		fmt.Fprintf(os.Stderr, "OK: %s rejected: %v\n", check.command, value)
	}
	return nil
}

func clearDNS04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	for _, check := range []struct{ command, action string }{
		{"clear dns cache all", "clear-all"},
		{"clear dns cache stats", "reset-stats"},
		{"clear dns cache record localhost", "delete-entry"},
	} {
		data, err := requireDone04(ctx, p, check.command)
		if err != nil {
			return err
		}
		if data["action"] != check.action {
			return fmt.Errorf("%s: action=%v, want %s", check.command, data["action"], check.action)
		}
		fmt.Fprintf(os.Stderr, "OK: %s -> action=%s\n", check.command, check.action)
	}
	// The bare prefix acts on nothing: it is refused, and the refusal names
	// the explicit everything form (ai/rules/cli.md).
	status, value, err := command04(ctx, p, "clear dns cache")
	if err != nil {
		return err
	}
	if status != statusError {
		return fmt.Errorf("clear dns cache: expected a refusal, got %s: %v", status, value)
	}
	if text := fmt.Sprint(value); !strings.Contains(text, "clear dns cache all") {
		return fmt.Errorf("clear dns cache: refusal does not name clear dns cache all: %s", text)
	}
	os.Stderr.WriteString("OK: clear dns cache refused, names clear dns cache all\n") //nolint:errcheck // progress line for the test log
	return nil
}

func grammarActionFirst04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	for _, command := range []string{"request commit start canonical-test", "request commit show canonical-test", "request commit rollback canonical-test"} {
		if _, err := requireDone04(ctx, p, command); err != nil {
			return err
		}
	}
	// The name before the action is a first word that is no action: refused
	// as any word the grammar does not take, with no spelling built from it.
	status, value, err := command04(ctx, p, "request commit name-first-test start")
	if err != nil {
		return err
	}
	if status != statusError {
		return fmt.Errorf("request commit name-first-test start: expected a refusal, got %s: %v", status, value)
	}
	refusal := fmt.Sprint(value)
	if !strings.Contains(refusal, `unknown commit action "name-first-test"`) {
		return fmt.Errorf("request commit name-first-test start: refusal does not name the first word as an unknown action: %s", refusal)
	}
	if strings.Contains(refusal, "start name-first-test") {
		return fmt.Errorf("request commit name-first-test start: refusal names a spelling built from the typed words: %s", refusal)
	}
	list, err := requireDone04(ctx, p, "request commit list")
	if err != nil {
		return err
	}
	if number04(list["count"]) != 0 {
		return fmt.Errorf("expected 0 commits, got %v", list["count"])
	}
	if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
		data, err := requireDone04(ctx, p, "show bgp")
		return err == nil && number04(findPeer04(data)["eor-sent"]) >= 1
	}) {
		return errors.New("ze did not send the End-of-RIB to peer1 before shutdown")
	}
	fmt.Fprintln(os.Stderr, "OK: action-first commit grammar runs, name-first refused")
	return nil
}

func logShow04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	data, err := requireDone04(ctx, p, "show log levels")
	if err != nil {
		return err
	}
	levels, ok := data["levels"].(map[string]any)
	if !ok || number04(data["count"]) < 1 {
		return fmt.Errorf("invalid log levels: %v", data)
	}
	fmt.Fprintf(os.Stderr, "OK: log levels returned %d subsystems\n", len(levels))
	return nil
}

func logSet04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	data, err := requireDone04(ctx, p, "show log levels")
	if err != nil {
		return err
	}
	levels, _ := data["levels"].(map[string]any)
	if len(levels) == 0 {
		return errors.New("no subsystems in log levels")
	}
	names := make([]string, 0, len(levels))
	for name := range levels {
		names = append(names, name)
	}
	slices.Sort(names)
	name := names[0]
	if _, err := requireDone04(ctx, p, "request log level "+name+" debug"); err != nil {
		return err
	}
	changed, err := requireDone04(ctx, p, "show log levels")
	if err != nil {
		return err
	}
	newLevels, _ := changed["levels"].(map[string]any)
	if newLevels[name] != logLevelDebug {
		return fmt.Errorf("%s level is %v, expected debug", name, newLevels[name])
	}
	status, _, err := command04(ctx, p, "request log level nonexistent info")
	if err != nil {
		return err
	}
	if status != statusError {
		return errors.New("expected error for unknown subsystem")
	}
	fmt.Fprintf(os.Stderr, "OK: %s level changed to debug and unknown subsystem rejected\n", name)
	return nil
}

func metricsListData04(ctx context.Context, p *sdk.Plugin) (map[string]any, []string, error) {
	data, err := requireDone04(ctx, p, "show metrics list")
	if err != nil {
		return nil, nil, err
	}
	names := stringSlice04(data["names"])
	if _, ok := data["names"].([]any); !ok {
		return data, nil, fmt.Errorf("names not a list: %v", data)
	}
	return data, names, nil
}

func requireNames04(names, required []string) error {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	var missing []string
	for _, name := range required {
		if _, ok := set[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) != 0 {
		return fmt.Errorf("missing metrics: %v", missing)
	}
	return nil
}
func waitMetricsNames04(ctx context.Context, p *sdk.Plugin, required []string) ([]string, error) {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return nil, err
	}
	_, value, err := pollCommand04(ctx, p, 40, "show metrics list", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		names := stringSlice04(data["names"])
		return status == statusDone && requireNames04(names, required) == nil
	})
	if err != nil {
		return nil, err
	}
	data, _ := value.(map[string]any)
	names := stringSlice04(data["names"])
	if err := requireNames04(names, required); err != nil {
		return nil, err
	}
	return names, nil
}

func metricsList04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	data, names, err := metricsListData04(ctx, p)
	if err != nil {
		return err
	}
	if int(number04(data["count"])) != len(names) {
		return fmt.Errorf("count mismatch: %v != %d", data["count"], len(names))
	}
	fmt.Fprintf(os.Stderr, "OK: metrics list returned %d names\n", len(names))
	return nil
}

func metricsListDeep04(ctx context.Context, p *sdk.Plugin) error {
	required := []string{
		"ze_peer_sessions_established_total", "ze_peer_session_flaps_total", metricPeerStateTransitions,
		"ze_peer_notifications_sent_total", "ze_peer_notifications_received_total", "ze_peer_session_duration_seconds",
		"ze_bgp_connect_retry_counter", "ze_forward_congestion_events_total", "ze_forward_congestion_resumed_total",
		metricPoolUsedRatio, "ze_bgp_overflow_items", "ze_bgp_overflow_ratio", "ze_config_reloads_total",
		"ze_config_reload_errors_total", "ze_peers_added_total", "ze_peers_removed_total", "ze_wire_bytes_received_total",
		"ze_wire_bytes_sent_total", "ze_wire_read_errors_total", "ze_wire_write_errors_total",
	}
	names, err := waitMetricsNames04(ctx, p, required)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "OK: metrics list contains all %d deep metrics (total: %d)\n", len(required), len(names))
	return nil
}

func metricsPluginHealth04(ctx context.Context, p *sdk.Plugin) error {
	required := []string{"ze_plugin_status", "ze_plugin_restarts_total", "ze_plugin_events_delivered_total"}
	if _, err := waitMetricsNames04(ctx, p, required); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: metrics list contains all 3 plugin health metrics")
	return nil
}

func metricsText04(ctx context.Context, p *sdk.Plugin) (string, error) {
	data, err := requireDone04(ctx, p, "show metrics values")
	if err != nil {
		return "", err
	}
	text, _ := data["metrics"].(string)
	if text == "" {
		return "", fmt.Errorf("empty metrics text: %v", data)
	}
	return text, nil
}

func metricsShow04(ctx context.Context, p *sdk.Plugin) error {
	// The peer block of cli-metrics-show expects an End-of-RIB, so this
	// scenario may not finish before the session that sends it: the daemon
	// shuts down when this returns, and under load it was tearing the
	// connection down before ze had sent its OPEN. The peer then reported
	// "read OPEN: EOF" and failed a run whose own assertion had passed.
	// metricsDeepShow04, in this file, has always waited.
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	text, err := metricsText04(ctx, p)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "OK: metrics values returned %d bytes\n", len(text))
	return nil
}

func metricsDeepShow04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	required := []string{
		"ze_peer_sessions_established_total", metricPeerStateTransitions, metricPoolUsedRatio,
		"ze_config_reloads_total", "ze_peers_added_total", "ze_peers_removed_total", "ze_wire_bytes_received_total",
		"ze_wire_bytes_sent_total", "ze_uptime_seconds", "ze_peers_configured",
	}
	_, value, err := pollCommand04(ctx, p, 40, "show metrics values", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		text, _ := data["metrics"].(string)
		if status != statusDone || text == "" {
			return false
		}
		for _, name := range required {
			if !strings.Contains(text, name) {
				return false
			}
		}
		return true
	})
	if err != nil {
		return err
	}
	data, _ := value.(map[string]any)
	text, _ := data["metrics"].(string)
	fmt.Fprintf(os.Stderr, "OK: deep instrumentation metrics present in %d bytes\n", len(text))
	return nil
}

func runCommandPeer04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	data, err := requireDone04(ctx, p, "show bgp")
	if err != nil {
		return err
	}
	found := false
	for _, row := range mapSlice04(data["peers"]) {
		if row[fieldAddress] == addrLoopback {
			found = true
			break
		}
	}
	if !found {
		return errors.New("127.0.0.1 not in peers")
	}
	fmt.Fprintln(os.Stderr, "OK: peer list via CLI dispatch verified")
	return nil
}

func runCommand04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	status, value, err := command04(ctx, p, "help")
	if err != nil {
		return err
	}
	if status != statusDone || value == nil {
		return fmt.Errorf("empty help response or status=%s", status)
	}
	encoded, _ := json.Marshal(value)
	if !strings.Contains(string(encoded), "peer") {
		return errors.New(`"peer" not found in help data`)
	}
	fmt.Fprintln(os.Stderr, "OK: help command dispatched with peer commands")
	return nil
}

func summaryShow04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	data, err := requireDone04(ctx, p, "show bgp")
	if err != nil {
		return err
	}
	if _, ok := data["peers-configured"]; !ok {
		return errors.New("no peers-configured in summary")
	}
	fmt.Fprintf(os.Stderr, "OK: summary via CLI dispatch has %v peer(s)\n", data["peers-configured"])
	return nil
}

func commitRejectPlugin04(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %v", args)
	}
	declaration := &sdk.Registration{WantsConfig: []string{namespaceBGP}}
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	p, err := newObserver("fixture-cli-reject-04")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // fixture teardown
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		for _, section := range sections {
			if section.Root == namespaceBGP && strings.Contains(section.Data, "2.2.2.2") {
				fmt.Fprintln(os.Stderr, "OK: rejecting candidate router-id 2.2.2.2")
				return errors.New("reject router-id 2.2.2.2")
			}
		}
		return nil
	})
	if err := declareObserverAppliesNothing(p); err != nil {
		return err
	}
	return p.Run(ctx, declaration)
}

func cliCommitDriver04(reject bool) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 1 {
			return errors.New("usage: commit driver <ssh-port>")
		}
		clientDir, err := filepath.Abs("client-db")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(clientDir, 0o750); err != nil {
			return err
		}
		env := overrideEnv04(os.Environ(),
			"ZE_CONFIG_DIR="+clientDir,
			"ZE_SSH_PASSWORD=testpass",
			"ZE_SSH_HOST=127.0.0.1",
			"ZE_SSH_PORT="+args[0],
			"ZE_SSH_USERNAME=admin",
			"NO_COLOR=1",
			"TERM=xterm",
		)
		initInput := fmt.Sprintf("admin\ntestpass\n127.0.0.1\n%s\n\n", args[0])
		if _, err := runCommandProcess04(ctx, env, strings.NewReader(initInput), "init"); err != nil {
			return err
		}
		var last string
		if !Poll(ctx, 50, 200*time.Millisecond, func() bool {
			output, err := runCommandProcess04(ctx, env, nil, "cli", "-c", "show version")
			last = output
			return err == nil
		}) {
			return fmt.Errorf("daemon did not become reachable: %s", last)
		}
		config := "cli-commit.conf"
		if reject {
			config = "cli-commit-reject.conf"
		}
		if err := driveEditor04(ctx, env, config, reject); err != nil {
			return err
		}
		if _, err := runCommandProcess04(ctx, env, nil, "cli", "-c", "show version"); err != nil {
			return err
		}
		if reject {
			fmt.Fprintln(os.Stderr, "OK: CLI commit rejected candidate and daemon stayed reachable")
		} else {
			fmt.Fprintln(os.Stderr, "OK: CLI commit promoted candidate and daemon applied router-id")
		}
		return nil
	}
}

// runCommandProcess04 runs one ze subcommand with env and input, and answers its
// combined output.
func runCommandProcess04(ctx context.Context, env []string, input io.Reader, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "ze", args...) //nolint:gosec // the fixture chooses the arguments
	cmd.Env = env
	cmd.Stdin = input
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	if err != nil {
		return output.String(), fmt.Errorf("ze %v: %w\n%s", args, err, output.String())
	}
	return output.String(), nil
}

func overrideEnv04(base []string, values ...string) []string {
	keys := make([]string, len(values))
	for i, value := range values {
		keys[i], _, _ = strings.Cut(value, "=")
	}
	// The runner exports dotted keys, which outrank uppercase aliases.
	return append(env.Without(base, keys...), values...)
}

// driveEditor04 opens config in the TUI editor over a PTY, commits it, and
// answers the failure with the transcript in its text.
func driveEditor04(ctx context.Context, env []string, config string, reject bool) error {
	cmd := exec.CommandContext(ctx, "ze", "config", argEdit, config) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Env = env
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 120})
	if err != nil {
		return err
	}
	defer terminal.Close() //nolint:errcheck // fixture teardown
	defer func() {
		if cmd.ProcessState == nil {
			_, _ = killSessionEditor(cmd, terminal) //nolint:errcheck // fixture teardown after a failed step
		}
	}()
	frame, err := readPTYUntil04(terminal, nil, false, "\x1b[?1049h", "╭")
	if err != nil {
		return fmt.Errorf("config editor did not draw its first frame: %w\n%s", err, frame)
	}
	var transcript bytes.Buffer
	transcript.WriteString(frame)
	send := func(command string, receipts ...string) error {
		if _, err := terminal.WriteString(command + "\r"); err != nil {
			return fmt.Errorf("config editor closed before command %q: %w\n%s", command, err, transcript.String())
		}
		deadline, cancel := context.WithTimeout(ctx, ptyReadTimeout04)
		defer cancel()
		// Begin at this command. Keep only the unread suffix between its
		// ordered receipts, including when both arrived in the same frame.
		var pending []byte
		for _, receipt := range receipts {
			pending, err = sessionEditorWaitFor(deadline, terminal, pending, &transcript, receipt)
			if err != nil {
				return fmt.Errorf("config editor after %q: %w\n%s", command, err, transcript.String())
			}
		}
		return nil
	}
	if err := send("set bgp router-id 2.2.2.2", "► set bgp router-id 2.2.2.2"); err != nil {
		return err
	}
	if reject {
		const refusal = "reject router-id 2.2.2.2"
		if err := send("commit now", "commit failed:", refusal); err != nil {
			return err
		}
		if err := send("show | errors", "Reload errors:", refusal); err != nil {
			return err
		}
		if err := send("discard all", "Session changes discarded"); err != nil {
			return err
		}
	} else {
		if _, err := terminal.WriteString("commit now\r"); err != nil {
			return fmt.Errorf("%w\n%s", err, transcript.String())
		}
		tail, err := waitForActiveEditorCommit04(ctx, terminal, config)
		transcript.WriteString(tail)
		if err != nil {
			return fmt.Errorf("%w\n%s", err, transcript.String())
		}
	}
	if _, err := terminal.WriteString("quit\r"); err != nil {
		return fmt.Errorf("%w\n%s", err, transcript.String())
	}
	tail, err := readPTYUntil04(terminal, nil, true)
	transcript.WriteString(tail)
	if err != nil {
		return fmt.Errorf("config editor did not exit after quit: %w\n%s", err, transcript.String())
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("config editor exited: %w\n%s", err, transcript.String())
	}
	return nil
}

// waitForActiveEditorCommit04 waits for the active router-id and for this
// commit's visible completion. The daemon can publish before the editor
// finishes the command, when typing quit would still request confirmation.
func waitForActiveEditorCommit04(ctx context.Context, terminal *os.File, config string) (string, error) {
	deadline, finish := context.WithTimeout(ctx, ptyReadTimeout04)
	defer finish()
	wait, cancel := context.WithCancel(deadline)
	published := make(chan error, 1)
	go pollActiveEditorCommit04(wait, cancel, config, published)

	tail, readErr := readPTYUntilContext04(wait, terminal, nil, false)
	cancel()
	commitErr := <-published
	if readErr != nil && !errors.Is(readErr, context.Canceled) {
		return tail, errors.Join(fmt.Errorf("reading editor after commit now: %w", readErr), commitErr)
	}
	if commitErr != nil {
		return tail, commitErr
	}

	// The reader started after commit now. Its tail may already contain the
	// whole completion or end halfway through it. Earlier screens do not count.
	const completion = "Session committed: 1 change(s) applied and reloaded"
	tail, readErr = readPTYUntilContext04(deadline, terminal, []byte(tail), false, completion)
	if readErr != nil {
		return tail, fmt.Errorf("router-id published but editor did not show %q: %w", completion, readErr)
	}
	return tail, nil
}

// pollActiveEditorCommit04 cancels the reader when the active slot changes.
// The reader cancels this poll on terminal closure and joins it via published.
func pollActiveEditorCommit04(ctx context.Context, cancel context.CancelFunc, config string, published chan<- error) {
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		err := storageAssertActive(config)
		if err == nil {
			published <- nil
			return
		}
		select {
		case <-ctx.Done():
			published <- fmt.Errorf("editor did not publish committed router-id: %w", errors.Join(err, ctx.Err()))
			return
		case <-tick.C:
		}
	}
}

// ptyReadTimeout04 bounds one readPTYUntil04 wait for the next needle.
const ptyReadTimeout04 = 20 * time.Second

func readPTYUntil04(file *os.File, initial []byte, eofOK bool, needles ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ptyReadTimeout04)
	defer cancel()
	buf, err := readPTYUntilContext04(ctx, file, initial, eofOK, needles...)
	if errors.Is(err, context.DeadlineExceeded) {
		return buf, errors.New("output deadline expired")
	}
	return buf, err
}

// readPTYUntilContext04 shares the PTY matcher while its caller owns the wait's
// lifetime. The session-editor driver bounds each wait with
// sessionEditorWaitBound, which is wide enough for a durable commit under load,
// rather than with the 20-second ptyReadTimeout04 that once expired during one.
func readPTYUntilContext04(ctx context.Context, file *os.File, initial []byte, eofOK bool, needles ...string) (string, error) {
	buf := append([]byte(nil), initial...)
	pollFD := []unix.PollFd{{Fd: int32(file.Fd()), Events: unix.POLLIN}}
	chunk := make([]byte, 65536)
	for {
		for _, needle := range needles {
			if bytes.Contains(buf, []byte(needle)) {
				return string(buf), nil
			}
		}
		if err := ctx.Err(); err != nil {
			return string(buf), err
		}
		// Poll periodically so cancellation also ends a silent PTY wait.
		wait := 100 * time.Millisecond
		if deadline, bounded := ctx.Deadline(); bounded {
			wait = min(wait, time.Until(deadline))
		}
		ready, err := unix.Poll(pollFD, max(1, int(wait.Milliseconds())))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return string(buf), err
		}
		if ready == 0 {
			continue
		}
		n, err := file.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
		}
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}
			if eofOK && (errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed)) {
				return string(buf), nil
			}
			var opErr *os.PathError
			if eofOK && errors.As(err, &opErr) {
				return string(buf), nil
			}
			return string(buf), err
		}
	}
}

// commitEndPeerRows04 ends two commits that match an established peer and one
// that never connects, and reads what the command answers for each peer.
//
// The first commit withdraws a route announced to the established peer alone.
// The RIB takes that withdrawal, and has none to take for the other peer, so
// nothing is lost and the command answers done.
//
// The second announces a route and asks for an End-of-RIB. The peer that is
// down has manual-eor, so no later session sends it that marker: a loss, which
// answers error. The sentence is all a plugin receives of an error answer
// (responseToDispatchOutput in internal/component/plugin/server/dispatch.go,
// then answerValue in pkg/plugin/sdk/sdk_engine.go), so it must name the peer
// that lost work and why, and not the other. The .ci holds the wire.
func commitEndPeerRows04(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}
	if _, err := requireDone04(ctx, p, "send bgp "+peerAddress04+
		" update text origin igp local-preference 100 nhop 101.1.101.1 nlri add 10.55.0.0/24"); err != nil {
		return err
	}
	if err := waitPeerRoutes04(ctx, p, 1); err != nil {
		return err
	}

	if _, err := requireDone04(ctx, p, "request commit start peer-rows"); err != nil {
		return err
	}
	queued, err := requireDone04(ctx, p, "request commit withdraw peer-rows route 10.55.0.0/24")
	if err != nil {
		return err
	}
	if number04(queued["withdrawals"]) != 1 {
		return fmt.Errorf("commit holds %v withdrawals, want 1", queued["withdrawals"])
	}
	ended, err := requireDone04(ctx, p, "request commit end peer-rows")
	if err != nil {
		return err
	}

	if err := checkCommitPeerRows04(ended); err != nil {
		return err
	}
	if err := waitPeerRoutes04(ctx, p, 2); err != nil {
		return err
	}

	for _, line := range []string{
		"request commit start peer-loss",
		"request commit announce peer-loss peer * text origin igp local-preference 100 nhop 101.1.101.1 nlri add 10.59.0.0/24",
	} {
		if _, err := requireDone04(ctx, p, line); err != nil {
			return err
		}
	}
	status, value, err := command04(ctx, p, "request commit eor peer-loss")
	if err != nil {
		return err
	}
	if status != statusError {
		return fmt.Errorf("commit eor answered %s, want %s: nothing will send the End-of-RIB of the peer that is down", status, statusError)
	}
	sentence, _ := value.(string)
	// The advice after the failures repeats the address, so the address alone
	// would not show that the failure names its peer.
	if !strings.Contains(sentence, " not carried in full by: "+commitReportDownPeer04+" (not-established)") {
		return fmt.Errorf("commit eor did not name the peer that lost its End-of-RIB and why: %q", sentence)
	}
	if strings.Contains(sentence, peerAddress04) {
		return fmt.Errorf("commit eor named the peer that lost nothing: %q", sentence)
	}

	_, err = os.Stderr.WriteString("OK: commit end answered one row per peer\n")
	return err
}

// checkCommitPeerRows04 holds the answer of the first commit of
// commitEndPeerRows04 to one row for each peer, in address order.
func checkCommitPeerRows04(ended map[string]any) error {
	rows := mapSlice04(ended["peers"])
	if len(rows) != 2 {
		return fmt.Errorf("commit end answered %d peer rows, want 2: %v", len(rows), ended)
	}
	for i, want := range []struct {
		address, name   string
		established     bool
		counted, reason string
	}{
		{peerAddress04, peerNameOne, true, "withdrawals-decided-by-rib", "rib-decides"},
		{commitReportDownPeer04, commitReportDownPeerName04, false, "withdrawals-not-owed", "nothing-to-withdraw"},
	} {
		row := rows[i]
		if row["address"] != want.address {
			return fmt.Errorf("peer row %d is for %v, want %s: %v", i, row["address"], want.address, rows)
		}
		if row["name"] != want.name {
			return fmt.Errorf("the row of %s is named %v, want %s", want.address, row["name"], want.name)
		}
		state, _ := row["state"].(string)
		if state == "" {
			return fmt.Errorf("the row of %s does not state the session: %v", want.address, row)
		}
		if (state == "established") != want.established {
			return fmt.Errorf("the row of %s states session %s, want established %t", want.address, state, want.established)
		}
		for _, key := range []string{
			"routes-withdrawn", "withdrawals-waiting", "withdrawals-decided-by-rib",
			"withdrawals-not-owed", "withdrawals-kept-by-rib", "withdrawals-lost",
		} {
			count := 0.0
			if key == want.counted {
				count = 1
			}
			got, present := row[key]
			if !present {
				return fmt.Errorf("the row of %s has no %s: %v", want.address, key, row)
			}
			if number04(got) != count {
				return fmt.Errorf("the row of %s has %s %v, want %v: %v", want.address, key, got, count, row)
			}
		}
		if reasons := stringSlice04(row["reasons"]); !slices.Equal(reasons, []string{want.reason}) {
			return fmt.Errorf("the row of %s gives reasons %v, want %s", want.address, reasons, want.reason)
		}
	}
	return nil
}

// commitAnnounceHeldUntilEnd04 holds one route in a commit it rolls back and
// one in a commit it ends, and sends a third at once in between.
//
// The .ci asserts the wire: the route sent at once comes first and the ended
// commit's route after it, so a held route that left early, or a rolled-back
// one that left at all, breaks the sequence. This driver holds what the peer
// cannot see: `show` names the held route, and `end` counts it as announced.
func commitAnnounceHeldUntilEnd04(ctx context.Context, p *sdk.Plugin) error {
	const attributes = "origin igp local-preference 100 nhop 101.1.101.1 nlri add "

	if err := waitPeerEOR04(ctx, p); err != nil {
		return err
	}

	for _, line := range []string{
		"request commit start dropped",
		"request commit announce dropped peer " + peerAddress04 + " text " + attributes + "10.56.0.0/24",
		"request commit rollback dropped",
		"request commit start released",
		"request commit announce released peer " + peerAddress04 + " text " + attributes + "10.57.0.0/24",
	} {
		if _, err := requireDone04(ctx, p, line); err != nil {
			return err
		}
	}

	held, err := requireDone04(ctx, p, "request commit show released")
	if err != nil {
		return err
	}
	rows := mapSlice04(held["announcements"])
	if len(rows) != 1 {
		return fmt.Errorf("commit show lists %d announcements, want 1: %v", len(rows), held)
	}
	routes := stringSlice04(rows[0]["routes"])
	if len(routes) != 1 {
		return fmt.Errorf("commit show names %d routes, want 1: %v", len(routes), routes)
	}
	if !strings.Contains(routes[0], "10.57.0.0/24") {
		return fmt.Errorf("commit show names route %s, want 10.57.0.0/24", routes[0])
	}

	if _, err := requireDone04(ctx, p, "send bgp "+peerAddress04+" update text "+attributes+"10.58.0.0/24"); err != nil {
		return err
	}
	if err := waitPeerRoutes04(ctx, p, 1); err != nil {
		return err
	}

	ended, err := requireDone04(ctx, p, "request commit end released")
	if err != nil {
		return err
	}
	if number04(ended["routes-announced"]) != 1 {
		return fmt.Errorf("commit end announced %v routes, want 1: %v", ended["routes-announced"], ended)
	}
	if err := waitPeerRoutes04(ctx, p, 2); err != nil {
		return err
	}

	_, err = os.Stderr.WriteString("OK: held announcement left only at commit end: " + routes[0] + "\n")
	return err
}

// waitPeerRoutes04 waits until the peer was sent exactly want UPDATEs that are
// not an End-of-RIB.
func waitPeerRoutes04(ctx context.Context, p *sdk.Plugin, want float64) error {
	_, _, err := pollCommand04(ctx, p, 20, "show bgp", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		peer := findPeer04(data)
		return status == statusDone && peer != nil && number04(peer["updates-sent"])-number04(peer["eor-sent"]) == want
	})
	return err
}

// commitReportDownPeer04 is the second configured peer of
// test/plugin/commit-end-peer-rows.ci. Nothing listens on it, so it is
// matched by the selector and never establishes.
const (
	commitReportDownPeer04     = "127.0.0.2"
	commitReportDownPeerName04 = "peer2"
)
