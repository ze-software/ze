package command

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// chainProbePath and chainPlainPath are synthetic `ze <verb>` commands: the
// first answers data the route renders, the second prints its own answer.
const (
	chainProbePath = "show chain-probe"
	chainPlainPath = "show chain-plain"
)

// registerChainProbes registers the two synthetic commands for one test, with
// a model that declares no leaf, and takes them out again when it ends.
func registerChainProbes(t *testing.T, answer LocalDataHandler, plain LocalHandler) {
	t.Helper()
	replaced := ReplaceArgDefSourceForTest(func(string) ([]ArgDef, error) { return nil, nil })
	if err := RegisterLocalAnswer(chainProbePath, answer, RenderLocalAnswer); err != nil {
		t.Fatal(err)
	}
	if err := RegisterLocal(chainPlainPath, plain); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ReplaceArgDefSourceForTest(replaced)
		local.Lock()
		defer local.Unlock()
		for _, path := range []string{chainProbePath, chainPlainPath} {
			delete(local.handlers, path)
			delete(local.answers, path)
		}
	})
}

// captureLocalStreams runs fn with stdout and stderr captured.
func captureLocalStreams(t *testing.T, fn func() int) (code int, stdout, stderr string) {
	t.Helper()
	outReader, outWriter, err := os.Pipe()
	if err != nil {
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
	if err := outWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := errWriter.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(outReader)
	if err != nil {
		t.Fatal(err)
	}
	errOut, err := io.ReadAll(errReader)
	if err != nil {
		t.Fatal(err)
	}
	return code, string(out), string(errOut)
}

// TestInvokeLocalAppliesTheTypedChain asks whether a pipe chain typed after a
// `ze <verb>` command whose handler answers data renders that answer, as
// `ze cli -c` renders it, and whether a chain typed after a handler that
// prints its own answer is refused before the handler runs.
//
// VALIDATES: item 17 of the CLI rationalization: `ze show interface | json`
// renders JSON on the plain local route; the chain reaches the renderer
// (judgeLocalLine, plainLocalData) and never the handler's arguments.
// PREVENTS: RenderLocalAnswer rendering with an empty chain while the chain
// typed is dropped or read as two words, and a chain silently dropped by a
// handler that cannot apply it.
func TestInvokeLocalAppliesTheTypedChain(t *testing.T) {
	var tokens []string
	plainRan := false
	registerChainProbes(t, func(validated ValidatedArgs) LocalAnswer {
		tokens = validated.Tokens()
		return LocalAnswer{Payload: map[string]any{"probes": []map[string]any{{"name": "one"}, {"name": "two"}}}}
	}, func(ValidatedArgs) int {
		plainRan = true
		return 0
	})

	handler, args, err := LookupLocal(strings.Fields(chainProbePath+" | json"), func(string) (bool, error) { return false, nil })
	if err != nil || handler == nil {
		t.Fatalf("LookupLocal(%q) = %v, %v; want the probe's handler", chainProbePath, handler, err)
	}
	code, stdout, stderr := captureLocalStreams(t, func() int { return InvokeLocal(chainProbePath, handler, args) })
	if code != 0 {
		t.Fatalf("ze %s | json: exit %d, stderr %q", chainProbePath, code, stderr)
	}
	if len(tokens) != 0 {
		t.Errorf("the handler was handed %q; want no token: the chain is no argument", tokens)
	}
	// `| json` unwraps a single-key wrapper holding a list on every route
	// (applyJSON, unwrapSingleKeyArray), so the rows arrive as a bare array,
	// exactly as `ze cli -c` prints them.
	var decoded []map[string]string
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		t.Fatalf("ze %s | json printed %q; want the payload's rows as JSON: %v", chainProbePath, stdout, err)
	}
	if len(decoded) != 2 || decoded[0]["name"] != "one" {
		t.Errorf("JSON answer = %v; want the handler's rows", decoded)
	}

	// The chain may arrive as one argv word (`ze show x '| json'`): it starts
	// with `|`, so it is the chain too.
	code, stdout, stderr = captureLocalStreams(t, func() int {
		return InvokeLocal(chainProbePath, handler, []string{"| json"})
	})
	if code != 0 || json.Unmarshal([]byte(stdout), &decoded) != nil {
		t.Errorf("ze %s '| json': exit %d, stdout %q, stderr %q; want the payload as JSON", chainProbePath, code, stdout, stderr)
	}

	plain, plainArgs, err := LookupLocal(strings.Fields(chainPlainPath+" | json"), func(string) (bool, error) { return false, nil })
	if err != nil || plain == nil {
		t.Fatalf("LookupLocal(%q) = %v, %v; want the plain handler", chainPlainPath, plain, err)
	}
	code, stdout, stderr = captureLocalStreams(t, func() int { return InvokeLocal(chainPlainPath, plain, plainArgs) })
	if code != 1 || plainRan {
		t.Errorf("ze %s | json: exit %d, handler ran %v; want 1 and no run", chainPlainPath, code, plainRan)
	}
	if stdout != "" || !strings.Contains(stderr, "takes no pipe chain") || !strings.Contains(stderr, "fix: ze "+chainPlainPath) {
		t.Errorf("ze %s | json: stdout %q, stderr %q; want the refusal naming the line without the chain", chainPlainPath, stdout, stderr)
	}
}
