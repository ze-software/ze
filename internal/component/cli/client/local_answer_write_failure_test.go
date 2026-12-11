package client

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

// TestEmitLocalResultWriteFailureExitsNonzero asks whether `ze cli -c` exits
// non-zero, and says why, when a locally served answer cannot be written to
// stdout.
//
// VALIDATES: emitLocalResult answers 1 when command.WriteAnswer fails, even
// for a handler that answered 0, and the failure reaches stderr in the words
// the daemon route uses ("command output could not be completed").
// PREVENTS: a truncated or lost local answer (a closed pipe, a full disk
// under `> file`) reported as a whole one with exit 0, because the write's
// error was dropped.
func TestEmitLocalResultWriteFailureExitsNonzero(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	var code int
	stderr := captureOutput(t, true, func() {
		saved := os.Stdout
		// The pipe's descriptor is neither 1 nor 2, so a write to it returns
		// EPIPE rather than raising SIGPIPE.
		os.Stdout = writer
		defer func() { os.Stdout = saved }()
		code = emitLocalResult("show test", "answer\n", 0, nil)
	})
	if err := writer.Close(); err != nil {
		t.Error(err)
	}
	if code != 1 {
		t.Errorf("emitLocalResult with stdout closed: exit %d; want 1", code)
	}
	if !strings.Contains(stderr, "error: command output could not be completed: ") {
		t.Errorf("emitLocalResult with stdout closed wrote %q on stderr; want the output failure named", stderr)
	}
	if !strings.Contains(stderr, syscall.EPIPE.Error()) {
		t.Errorf("emitLocalResult with stdout closed wrote %q on stderr; want the broken-pipe cause", stderr)
	}
}
