// Design: docs/architecture/container/runtime.md -- bounded health-check probe output capture and sanitization
// Related: health_probe.go -- boundedCapture, formatHealthProbeOutput

package container

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestHealthCheckOutputBoundedAndSanitized validates AC-8: boundedCapture caps
// retained bytes at 4 KiB while discarding excess bytes without error, and
// formatHealthProbeOutput strips control characters, replaces invalid UTF-8,
// and truncates on a UTF-8 rune boundary to at most 200 bytes.
func TestHealthCheckOutputBoundedAndSanitized(t *testing.T) {
	capBuf := newBoundedCapture(healthOutputCapBytes)
	big := bytes.Repeat([]byte("a"), healthOutputCapBytes+512)
	n, err := capBuf.Write(big)
	if err != nil {
		t.Fatalf("Write returned unexpected error: %v", err)
	}
	if n != len(big) {
		t.Fatalf("Write n = %d, want %d", n, len(big))
	}
	if !capBuf.truncated {
		t.Fatal("truncated = false, want true")
	}
	if len(capBuf.String()) != healthOutputCapBytes {
		t.Fatalf("retained len = %d, want %d", len(capBuf.String()), healthOutputCapBytes)
	}

	// Additional write after cap still succeeds and discards.
	extra := []byte("ignored")
	if n, err = capBuf.Write(extra); err != nil || n != len(extra) {
		t.Fatalf("second Write = (%d, %v), want (%d, nil)", n, err, len(extra))
	}
	if len(capBuf.String()) != healthOutputCapBytes {
		t.Fatalf("retained len grew to %d", len(capBuf.String()))
	}

	// Exact fit does not mark truncated.
	exact := newBoundedCapture(4)
	if _, err = exact.Write([]byte("abcd")); err != nil {
		t.Fatalf("exact Write error: %v", err)
	}
	if exact.truncated {
		t.Fatal("exact fit marked truncated")
	}

	// Control characters and invalid UTF-8 are sanitized.
	sanitized := formatHealthProbeOutput("\x1b[31mfail\x1b[0m\n", "bad\xffbyte\r\n")
	if strings.ContainsRune(sanitized, '\x1b') {
		t.Errorf("sanitized output still contains ESC: %q", sanitized)
	}
	if strings.ContainsRune(sanitized, '\n') || strings.ContainsRune(sanitized, '\r') {
		t.Errorf("sanitized output still contains newline: %q", sanitized)
	}
	if !utf8.ValidString(sanitized) {
		t.Errorf("sanitized output is not valid UTF-8: %q", sanitized)
	}
	if !strings.Contains(sanitized, "stdout: [31mfail[0m") {
		t.Errorf("sanitized stdout missing expected text: %q", sanitized)
	}
	if !strings.Contains(sanitized, "stderr: bad\uFFFDbyte") {
		t.Errorf("sanitized stderr missing replacement rune: %q", sanitized)
	}

	// Only stdout or only stderr omits the opposite label.
	if got := formatHealthProbeOutput("ok\n", ""); got != "ok" {
		t.Errorf("stdout-only = %q, want %q", got, "ok")
	}
	if got := formatHealthProbeOutput("", "boom\n"); got != "boom" {
		t.Errorf("stderr-only = %q, want %q", got, "boom")
	}
	if got := formatHealthProbeOutput("\n\x1b\n", ""); got != "" {
		t.Errorf("control-only = %q, want empty", got)
	}

	// Multi-byte UTF-8 rune spanning byte 200 is cut cleanly at <= 200 bytes.
	longUTF8 := strings.Repeat("a", endedOutputLineBytesMax-1) + "é" + "tail"
	cut := formatHealthProbeOutput(longUTF8, "")
	if len(cut) > endedOutputLineBytesMax {
		t.Fatalf("cut len = %d, exceeds %d", len(cut), endedOutputLineBytesMax)
	}
	if !utf8.ValidString(cut) {
		t.Fatalf("cut is invalid UTF-8: %q", cut)
	}
	if len(cut) != endedOutputLineBytesMax-1 {
		t.Fatalf("cut len = %d, want %d (before multi-byte rune)", len(cut), endedOutputLineBytesMax-1)
	}
}
