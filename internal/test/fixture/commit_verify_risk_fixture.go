// Design: docs/architecture/config/transaction-protocol.md -- end-to-end risk-warning fixture
// Related: plugin_fixture_04_cli.go -- shared PTY and SSH driver helpers
// Related: register_commit_verify_risk.go -- registers this fixture's plugin and driver

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/creack/pty"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func commitVerifyRiskPlugin(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %v", args)
	}
	declaration := &sdk.Registration{WantsConfig: []string{namespaceBGP}}
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	p, err := newObserver("fixture-commit-verify-risk")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // fixture teardown
	p.OnConfigVerifyWithContext(func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		for _, section := range sections {
			if section.Root != namespaceBGP {
				continue
			}
			if !strings.Contains(section.Data, "2.2.2.2") {
				continue
			}
			if origin == nil {
				return nil, nil
			}
			if origin.Surface != programSSH {
				return nil, nil
			}
			return []rpc.VerifyWarning{
				{
					Code:     "bgp-mgmt-path",
					Severity: rpc.VerifyWarningSeverityRisk,
					Subject:  "router-id 2.2.2.2",
					Message:  "candidate change affects remote ssh management path",
					Fix:      "commit confirmed 60",
				},
			}, nil
		}
		return nil, nil
	})
	if err := declareObserverAppliesNothing(p); err != nil {
		return err
	}
	return p.Run(ctx, declaration)
}

func commitVerifyRiskDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: commit-verify-risk-driver <ssh-port>")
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
	var initBuf textbuf.Buffer
	initInput := initBuf.Str("admin\ntestpass\n127.0.0.1\n").Str(args[0]).Str("\n\n").String()
	if _, err := runCommandProcess04(ctx, env, strings.NewReader(initInput), "init"); err != nil {
		return err
	}
	var last string
	if !Poll(ctx, 50, 200*time.Millisecond, func() bool {
		output, pollErr := runCommandProcess04(ctx, env, nil, "cli", "-c", "show version")
		last = output
		// refuse-by-default: guards driveCommitVerifyRiskEditor -- Poll retries until the daemon answers; exhaustion returns an error with last output
		return pollErr == nil
	}) {
		return fmt.Errorf("daemon did not become reachable: %s", last)
	}
	if err := driveCommitVerifyRiskEditor(ctx, env, "commit-verify-risk.conf"); err != nil {
		return err
	}
	if _, err := runCommandProcess04(ctx, env, nil, "cli", "-c", "show version"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: commit verify surfaced live risk warning, plain commit now aborted, commit confirmed applied")
	return nil
}

func requireUnchangedRouterID(config, stage string) error {
	raw, readErr := os.ReadFile(config) //nolint:gosec // test fixture reads its own staged config path
	if readErr != nil {
		return fmt.Errorf("read %s after %s: %w", config, stage, readErr)
	}
	text := string(raw)
	if !strings.Contains(text, "router-id 1.2.3.4") {
		return fmt.Errorf("%s lost original router-id in %s:\n%s", stage, config, text)
	}
	if strings.Contains(text, "router-id 2.2.2.2") {
		return fmt.Errorf("%s mutated %s:\n%s", stage, config, text)
	}
	return nil
}

func driveCommitVerifyRiskEditor(ctx context.Context, env []string, config string) error {
	cmd := exec.CommandContext(ctx, "ze", "config", argEdit, config) //nolint:gosec // fixture selects arguments
	cmd.Env = env
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 120})
	if err != nil {
		return err
	}
	defer terminal.Close() //nolint:errcheck // fixture teardown
	defer func() {
		if cmd.ProcessState == nil {
			_, _ = killSessionEditor(cmd, terminal) //nolint:errcheck // fixture teardown after failure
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
	if err := send("commit verify", "nothing was applied", "[risk]", "bgp-mgmt-path", "fix: commit confirmed 60"); err != nil {
		return err
	}
	if err := requireUnchangedRouterID(config, "commit verify"); err != nil {
		return err
	}
	if err := send("commit now", "bgp-mgmt-path", "commit confirmed", "failed: config verify failed:"); err != nil {
		return err
	}
	if err := requireUnchangedRouterID(config, "refused commit now"); err != nil {
		return err
	}
	if _, err := terminal.WriteString("commit confirmed 60\r"); err != nil {
		return fmt.Errorf("%w\n%s", err, transcript.String())
	}
	tail, err := waitForConfirmedEditorCommit(ctx, terminal, config)
	transcript.WriteString(tail)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, transcript.String())
	}
	if err := send("commit accept", "saved permanently."); err != nil {
		return err
	}
	if _, err := terminal.WriteString("quit\r"); err != nil {
		return fmt.Errorf("%w\n%s", err, transcript.String())
	}
	tail, err = readPTYUntil04(terminal, nil, true)
	transcript.WriteString(tail)
	if err != nil {
		return fmt.Errorf("config editor did not exit after quit: %w\n%s", err, transcript.String())
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("config editor exited: %w\n%s", err, transcript.String())
	}
	return nil
}

// waitForConfirmedEditorCommit waits for the confirmed commit's active slot and
// its countdown banner. Unlike commit now, Bubble Tea may coalesce the transient
// "Session committed:" status line before flushing the countdown frame.
func waitForConfirmedEditorCommit(ctx context.Context, terminal *os.File, config string) (string, error) {
	deadline, finish := context.WithTimeout(ctx, ptyReadTimeout04)
	defer finish()
	wait, cancel := context.WithCancel(deadline)
	published := make(chan error, 1)
	go pollActiveEditorCommit04(wait, cancel, config, published)

	tail, readErr := readPTYUntilContext04(wait, terminal, nil, false)
	cancel()
	commitErr := <-published
	if readErr != nil && !errors.Is(readErr, context.Canceled) {
		return tail, errors.Join(fmt.Errorf("reading editor after commit confirmed: %w", readErr), commitErr)
	}
	if commitErr != nil {
		return tail, commitErr
	}

	const confirmPrefix = "Confirm within "
	const confirmAction = "Use 'commit accept' or 'commit abort'."
	tail, readErr = readPTYUntilContext04(deadline, terminal, []byte(tail), false, confirmPrefix)
	if readErr != nil {
		return tail, fmt.Errorf("router-id published but editor did not show %q: %w", confirmPrefix, readErr)
	}
	tail, readErr = readPTYUntilContext04(deadline, terminal, []byte(tail), false, confirmAction)
	if readErr != nil {
		return tail, fmt.Errorf("router-id published but editor did not show %q: %w", confirmAction, readErr)
	}
	return tail, nil
}
