// Design: docs/architecture/bgp/healthcheck-plugin.md -- probe shell command execution
// Overview: healthcheck.go -- plugin lifecycle and probe management
package healthcheck

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	maxOutputBytes         = 64 * 1024 // 64KB cap on captured probe output (#9)
	maxFailureSnippetBytes = 256
)

// probeResult describes the outcome of one probe command run.
type probeResult struct {
	ok       bool
	timedOut bool
	failure  string
}

// runProbeCommand executes a shell command and returns true if it exits 0.
// Uses process group isolation and kills the entire group on timeout.
func runProbeCommand(ctx context.Context, command string, timeoutSec uint32) bool {
	return runProbeCommandDetail(ctx, command, timeoutSec).ok
}

// runProbeCommandDetail executes a shell command and returns its outcome,
// timeout state, and last failure reason. A non-zero exit with empty output
// still records its exit status.
func runProbeCommandDetail(ctx context.Context, command string, timeoutSec uint32) probeResult {
	timeout := time.Duration(timeoutSec) * time.Second
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "/bin/sh", "-c", command) //nolint:gosec // admin-controlled config value
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	// Capture output with bounded buffer to prevent unbounded allocation (#9).
	output := &limitedBuffer{max: maxOutputBytes}
	cmd.Stdout = output
	cmd.Stderr = output

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return probeResult{ok: false, failure: "probe canceled"}
		}
		if cmdCtx.Err() != nil {
			reason := textbuf.New().Str("timed out after ").Str(timeout.String()).String()
			logger().Warn("probe timed out",
				"code", codeDoctorBGPHealthcheckDown,
				"command", command,
				"timeout", timeout)
			return probeResult{ok: false, timedOut: true, failure: reason}
		}
		out := strings.TrimSpace(output.String())
		reason := probeFailureReason(err, out)
		if out == "" {
			logger().Warn("probe failed",
				"code", codeDoctorBGPHealthcheckDown,
				"command", command,
				"error", err)
		} else {
			logger().Warn("probe failed",
				"code", codeDoctorBGPHealthcheckDown,
				"command", command,
				"error", err,
				"output", out)
		}
		return probeResult{ok: false, failure: reason}
	}

	if output.Len() > 0 {
		logger().Debug("probe succeeded", "command", command, "output", output.String())
	}
	return probeResult{ok: true}
}

// probeFailureReason formats the failure reason for a non-zero probe exit.
// When the command produces no output, it still records the exit status.
func probeFailureReason(err error, out string) string {
	var tb textbuf.Buffer
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		tb.Str("exit status ").Int(int64(exitErr.ExitCode()))
		if out != "" {
			tb.Str(": ").Str(fitReportText(out, maxFailureSnippetBytes))
		}
		return tb.String()
	}
	tb.Err(err)
	if out != "" {
		tb.Str(": ").Str(fitReportText(out, maxFailureSnippetBytes))
	}
	return tb.String()
}

// limitedBuffer is a write buffer that silently discards data beyond max bytes.
type limitedBuffer struct {
	buf []byte
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.max - len(b.buf)
	if remaining <= 0 {
		return io.Discard.Write(p)
	}
	if len(p) > remaining {
		b.buf = append(b.buf, p[:remaining]...)
		return len(p), nil // report full write to avoid cmd error
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *limitedBuffer) Len() int       { return len(b.buf) }
func (b *limitedBuffer) String() string { return string(b.buf) }
