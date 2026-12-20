// Design: docs/architecture/container/runtime.md -- bounded health-check probe types and output capture
// Related: shell_linux.go -- Linux runHealthProbe reusing A1 startPipedProcess
// Related: shell_other.go -- non-Linux unsupported stub
// Related: output.go -- outputText and runeCut used to sanitize and cap snippets

package container

import (
	"context"
	"strings"
	"time"
)

// Bounds for health-check probe output capture and post-exit pipe draining.
const (
	healthOutputCapBytes = 4096
	healthDrainGrace     = 250 * time.Millisecond
)

// healthProbeSpec carries the container handle and process defaults required
// to launch one non-terminal health-check probe inside a running container.
type healthProbeSpec struct {
	container       string
	initPid         int
	containerHandle any
	argv            []string
	env             []string
	cwd             string
	uid             uint32
	gid             uint32
}

// healthProbeResult reports the outcome of one bounded health-check probe.
type healthProbeResult struct {
	exitStatus      *int
	signaled        bool
	signal          int
	stdout          string
	stderr          string
	stdoutTruncated bool
	stderrTruncated bool
	timedOut        bool
	canceled        bool
	err             error
}

// healthProbeLauncher starts and reaps one bounded health-check probe inside a
// running container without touching operator shell sessions or metrics.
type healthProbeLauncher interface {
	runHealthProbe(ctx context.Context, spec healthProbeSpec) healthProbeResult
}

// boundedCapture is an io.Writer that retains the first limit bytes written and
// discards any excess bytes without returning an error so writers never stall
// on a full pipe. NOT safe for concurrent use; use one instance per stream.
type boundedCapture struct {
	limit     int
	buf       []byte
	truncated bool
}

func newBoundedCapture(limit int) *boundedCapture {
	return &boundedCapture{limit: limit}
}

func (c *boundedCapture) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	remaining := c.limit - len(c.buf)
	if remaining <= 0 {
		c.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		c.buf = append(c.buf, p[:remaining]...)
		c.truncated = true
		return len(p), nil
	}
	c.buf = append(c.buf, p...)
	return len(p), nil
}

func (c *boundedCapture) String() string {
	return string(c.buf)
}

// formatHealthProbeOutput sanitizes captured probe stdout and stderr via
// outputText, combines them when both are non-empty, and truncates on a UTF-8
// rune boundary to at most endedOutputLineBytesMax bytes.
func formatHealthProbeOutput(stdout, stderr string) string {
	out := sanitizeProbeStream(stdout)
	errOut := sanitizeProbeStream(stderr)
	var combined string
	switch {
	case out != "" && errOut != "":
		combined = "stdout: " + out + " | stderr: " + errOut
	case out != "":
		combined = out
	default:
		combined = errOut
	}
	if len(combined) <= endedOutputLineBytesMax {
		return combined
	}
	return combined[:runeCut([]byte(combined[:endedOutputLineBytesMax]))]
}

func sanitizeProbeStream(raw string) string {
	if raw == "" {
		return ""
	}
	normalized := strings.ReplaceAll(raw, "\r\n", " ")
	normalized = strings.ReplaceAll(normalized, "\n", " ")
	normalized = strings.ReplaceAll(normalized, "\r", " ")
	return strings.TrimSpace(outputText([]byte(normalized)))
}
