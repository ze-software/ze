package command

import (
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
)

// answerWriteFailureReport is the stderr line a failed answer write owes.
const answerWriteFailureReport = "error: command output could not be completed: "

// withClosedStdout runs fn with os.Stdout the write end of a pipe whose read
// end is already closed, so every write to it fails with EPIPE, as when the
// reader of `ze ... | head` has exited, and answers fn's code and what it
// wrote on stderr. The pipe's descriptor is neither 1 nor 2, so the runtime
// returns the error rather than raising SIGPIPE.
func withClosedStdout(t *testing.T, fn func() int) (code int, stderr string) {
	t.Helper()
	outReader, outWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := outReader.Close(); err != nil {
		t.Fatal(err)
	}
	errReader, errWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	savedOut, savedErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outWriter, errWriter
	code = fn()
	os.Stdout, os.Stderr = savedOut, savedErr
	outWriter.Close() //nolint:errcheck // the test's own pipe, already broken
	if err := errWriter.Close(); err != nil {
		t.Fatal(err)
	}
	errOut, err := io.ReadAll(errReader)
	if err != nil {
		t.Fatal(err)
	}
	return code, string(errOut)
}

// assertWriteFailureReported fails unless stderr names the failed write and
// its cause.
func assertWriteFailureReported(t *testing.T, route, stderr string) {
	t.Helper()
	if !strings.Contains(stderr, answerWriteFailureReport) {
		t.Errorf("%s with stdout closed wrote %q on stderr; want %q", route, stderr, answerWriteFailureReport)
	}
	if !strings.Contains(stderr, syscall.EPIPE.Error()) {
		t.Errorf("%s with stdout closed wrote %q on stderr; want the broken-pipe cause", route, stderr)
	}
}

// TestChainAnswerWriteFailureExitsNonzero asks whether `ze <verb> | json`
// exits non-zero, and says why, when its answer cannot be written to stdout.
//
// VALIDATES: printChainAnswer answers 1 when WriteAnswer fails, and the
// failure and its cause reach stderr.
// PREVENTS: a truncated or lost answer (a closed pipe, a full disk under
// `> file`) reported as a whole one with exit 0, because the write's error
// was dropped.
func TestChainAnswerWriteFailureExitsNonzero(t *testing.T) {
	registerChainProbes(t, func(ValidatedArgs) LocalAnswer {
		return LocalAnswer{Payload: map[string]any{"probes": []map[string]any{{"name": "one"}}}}
	}, func(ValidatedArgs) int { return 0 })

	handler, args, err := LookupLocal(strings.Fields(chainProbePath+" | json"), func(string) (bool, error) { return false, nil })
	if err != nil || handler == nil {
		t.Fatalf("LookupLocal(%q) = %v, %v; want the probe's handler", chainProbePath, handler, err)
	}
	code, stderr := withClosedStdout(t, func() int { return InvokeLocal(chainProbePath, handler, args) })
	if code != 1 {
		t.Errorf("ze %s | json with stdout closed: exit %d; want 1", chainProbePath, code)
	}
	assertWriteFailureReported(t, "ze "+chainProbePath+" | json", stderr)
}

// TestRenderLocalAnswerWriteFailureExitsNonzero asks whether the default
// renderer of the plain `ze <verb>` route exits non-zero, and says why, when
// its answer, or a Blob's bytes, cannot be written to stdout.
//
// VALIDATES: RenderLocalAnswer answers 1 on a failed write of a rendered
// answer and of a Blob, and reports each on stderr.
// PREVENTS: the route without a chain dropping the write error the chain
// route reports, so two spellings of one command disagree on a full disk.
func TestRenderLocalAnswerWriteFailureExitsNonzero(t *testing.T) {
	registerChainProbes(t, func(ValidatedArgs) LocalAnswer { return LocalAnswer{} }, func(ValidatedArgs) int { return 0 })

	payload := map[string]any{"probes": []map[string]any{{"name": "one"}}}
	code, stderr := withClosedStdout(t, func() int { return RenderLocalAnswer(chainProbePath, payload) })
	if code != 1 {
		t.Errorf("RenderLocalAnswer with stdout closed: exit %d; want 1", code)
	}
	assertWriteFailureReported(t, "RenderLocalAnswer", stderr)

	code, stderr = withClosedStdout(t, func() int { return RenderLocalAnswer(chainProbePath, Blob("stored bytes")) })
	if code != 1 {
		t.Errorf("RenderLocalAnswer of a Blob with stdout closed: exit %d; want 1", code)
	}
	assertWriteFailureReported(t, "RenderLocalAnswer of a Blob", stderr)
}

// TestWriteAnswerReportsAFailedWrite asks whether WriteAnswer returns the
// error of a write that failed, and nil for an empty answer it never writes.
//
// VALIDATES: WriteAnswer, the one printer of every locally served answer,
// answers its write's outcome so each caller can exit non-zero.
// PREVENTS: the error being swallowed at the shared printer, where no caller
// can see it.
func TestWriteAnswerReportsAFailedWrite(t *testing.T) {
	var writeErr, emptyErr error
	withClosedStdout(t, func() int {
		writeErr = WriteAnswer("answer")
		emptyErr = WriteAnswer("")
		return 0
	})
	if writeErr == nil {
		t.Error("WriteAnswer to a closed stdout returned nil; want the write's error")
	}
	if emptyErr != nil {
		t.Errorf("WriteAnswer of an empty answer returned %v; want nil: nothing is written", emptyErr)
	}
}
