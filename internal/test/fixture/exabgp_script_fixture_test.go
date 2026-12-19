package fixture

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	exabgpTestUpdate = `{ "type": "update", "neighbor": { "address": { "peer": "127.0.0.3" }, "message": { "update": { "announce": { "ipv4 unicast": { "192.0.2.3": [ { "nlri": "198.51.100.0/24" } ] } } } } } }`
	exabgpTestState  = `{ "type": "state", "neighbor": { "address": { "peer": "127.0.0.3" }, "state": "198.51.100.0/24" } }`
)

// writeExaBGPTestSteps writes one steps file, with @ standing for dir, and
// answers its path.
func writeExaBGPTestSteps(t *testing.T, dir, name, steps string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(strings.ReplaceAll(steps, "@", dir+"/")), 0o600))
	return path
}

// runExaBGPTestSteps runs steps over a fixed input and answers the status, what
// the script wrote, and its error.
func runExaBGPTestSteps(t *testing.T, dir, steps, input string) (int, string, error) {
	t.Helper()
	parsed, err := loadExaBGPSteps(writeExaBGPTestSteps(t, dir, "script.steps", steps))
	require.NoError(t, err)
	var output bytes.Buffer
	status, err := runExaBGPScript(t.Context(), parsed, strings.NewReader(input), &output)
	return status, output.String(), err
}

func readExaBGPTestFile(t *testing.T, dir, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	return string(content)
}

// TestLoadExaBGPStepsRefuses pins what a steps file may not hold.
//
// VALIDATES: each refusal names the line and its cause, before any step runs.
// PREVENTS: a misspelled or unreachable step that a script skips in silence, so
// the .ci passes without the check its author wrote.
func TestLoadExaBGPStepsRefuses(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps string
		cause string
	}{
		{"nothing", "# only a comment\n\n", "holds no step"},
		{"unknown verb", "sleep 1\n", `line 1 "sleep 1": unknown step`},
		{"line number", "# a\n\nsend x\nanser done\n", `line 4 "anser done"`},
		{"two files", "wait-file a b\n", "want one file name"},
		{"empty send", "send\n", "want `send <line>`"},
		{"no terminator", "answer\n", "want `answer done|error"},
		{"other terminator", "answer ok\n", `never with "ok"`},
		{"answer word", "answer done quickly into f\n", "want `into <file>` at the end"},
		{"answer keyword", "answer done to f\n", `got "to"`},
		{"no line", "lines 0 into f\n", "reads nothing"},
		{"too many lines", "lines 1001 into f\n", "above 1000"},
		{"count is a word", "lines two into f\n", "the count of lines"},
		{"until without file", "until text\n", "want `until <text> into <file>`"},
		{"update without peer", "until-update 10.0.0.0/8 into f\n", "want `until-update"},
		{"update from a name", "until-update 10.0.0.0/8 from edge1 into f\n", "the peer"},
		{"record without file", "record\n", "want `into <file>` at the end"},
		{"mark without touch", "record into f mark text\n", "want `record into"},
		{"once without else", "once f steps\n", "want `once <file> else"},
		{"once names no file", "once f else @absent.steps\n", "read the steps"},
		{"status too large", "exit 256\n", "above 255"},
		{"negative status", "exit -1\n", "below 0"},
		{"drain with a word", "drain all\n", "drain takes no word"},
		{"step after the end", "exit 0\nsend x\n", "never runs: line 1 ends the script"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			_, err := loadExaBGPSteps(writeExaBGPTestSteps(t, dir, "script.steps", tc.steps))
			require.ErrorContains(t, err, tc.cause)
		})
	}
	t.Run("once inside a once file", func(t *testing.T) {
		dir := t.TempDir()
		writeExaBGPTestSteps(t, dir, "later.steps", "once @x else @later.steps\n")
		_, err := loadExaBGPSteps(writeExaBGPTestSteps(t, dir, "script.steps", "once @m else @later.steps\n"))
		require.ErrorContains(t, err, "line 1 is a once step")
	})
}

// TestExaBGPScriptAnswer pins how a command's answer is judged.
//
// VALIDATES: the terminator decides, alone refuses every other line, and an
// input that ends first is a failure.
// PREVENTS: a refused announce read as an accepted one, and an unexpected line
// before the terminator going unseen.
func TestExaBGPScriptAnswer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps string
		input string
		cause string
	}{
		{"done", "send a\nanswer done\nexit 0\n", "done\n", ""},
		{"events before done", "send a\nanswer done\nexit 0\n", exabgpTestUpdate + "\ndone\n", ""},
		{"error expected", "send a\nanswer error\nexit 0\n", "{ \"error\": \"no\" }\nerror\n", ""},
		{"error for done", "send a\nanswer done\n", "error\n", "answered error, want done"},
		{"done for error", "send a\nanswer error\n", "done\n", "answered done, want error"},
		{"alone", "send a\nanswer done alone\nexit 0\n", "done\n", ""},
		{"not alone", "send a\nanswer done alone\n", "warning\ndone\n", "want done alone"},
		{"blank line is not alone", "send a\nanswer done alone\n", "\ndone\n", "want done alone"},
		{"end of input", "send a\nanswer done\n", "working\n", `no answer, read ["working"]: EOF`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, output, err := runExaBGPTestSteps(t, t.TempDir(), tc.steps, tc.input)
			assert.Equal(t, "a\n", output)
			if tc.cause != "" {
				require.ErrorContains(t, err, tc.cause)
				require.ErrorContains(t, err, "line 2")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 0, status)
		})
	}
	t.Run("stored", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "answer error into @answer\n", "why\nerror\n")
		require.NoError(t, err)
		assert.Equal(t, "why\nerror\n", readExaBGPTestFile(t, dir, "answer"))
	})
	t.Run("a refused answer is not stored", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "answer done into @answer\n", "error\n")
		require.Error(t, err)
		assert.NoFileExists(t, filepath.Join(dir, "answer"))
	})
}

// TestExaBGPScriptUntil pins which event a script waits for.
//
// VALIDATES: an event read while an answer was awaited is found, only an UPDATE
// counts, and the first matching UPDATE must come from the named peer.
// PREVENTS: a route that arrived before `done` being waited for until the
// timeout, and a route leaked from another peer read as the expected one.
func TestExaBGPScriptUntil(t *testing.T) {
	const wait = "until-update 198.51.100.0/24 from 127.0.0.3 into @event\nexit 0\n"
	t.Run("kept by an answer", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "send a\nanswer done\n"+wait, exabgpTestUpdate+"\ndone\n")
		require.NoError(t, err)
		assert.Equal(t, exabgpTestUpdate+"\n", readExaBGPTestFile(t, dir, "event"))
	})
	t.Run("arrives later", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, wait, "text 198.51.100.0/24\n\n"+exabgpTestState+"\n"+exabgpTestUpdate+"\n")
		require.NoError(t, err)
		assert.Equal(t, exabgpTestUpdate+"\n", readExaBGPTestFile(t, dir, "event"))
	})
	t.Run("another peer", func(t *testing.T) {
		other := strings.ReplaceAll(exabgpTestUpdate, "127.0.0.3", "127.0.0.2")
		_, _, err := runExaBGPTestSteps(t, t.TempDir(), wait, other+"\n"+exabgpTestUpdate+"\n")
		require.ErrorContains(t, err, "is from 127.0.0.2, want 127.0.0.3")
	})
	t.Run("no peer", func(t *testing.T) {
		_, _, err := runExaBGPTestSteps(t, t.TempDir(), wait, `{ "type": "update", "nlri": "198.51.100.0/24" }`+"\n")
		require.ErrorContains(t, err, "the peer of the event")
	})
	t.Run("broken event", func(t *testing.T) {
		_, _, err := runExaBGPTestSteps(t, t.TempDir(), wait, "{ \"type\": \n")
		require.ErrorContains(t, err, "decode the event")
	})
	t.Run("never", func(t *testing.T) {
		_, _, err := runExaBGPTestSteps(t, t.TempDir(), wait, exabgpTestState+"\n")
		require.ErrorContains(t, err, "it never arrived, 0 kept events and 1 later lines read: EOF")
	})
	t.Run("plain text", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "until route into eor into @line\nexit 0\n", "a\nb route into eor c\n")
		require.NoError(t, err)
		assert.Equal(t, "b route into eor c\n", readExaBGPTestFile(t, dir, "line"))
	})
}

// TestExaBGPScriptUntilConsumes pins that one event answers one step.
//
// VALIDATES: an event an until step took leaves the kept events, and the events
// that no step took stay there in order.
// PREVENTS: a second until for the same text passing on the event the first one
// took, so a route that must arrive twice is proven by one arrival.
func TestExaBGPScriptUntilConsumes(t *testing.T) {
	const steps = "send a\nanswer done\nuntil 198.51.100.0/24 into @first\nuntil 198.51.100.0/24 into @second\nexit 0\n"
	t.Run("one event", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, steps, exabgpTestUpdate+"\ndone\n")
		require.ErrorContains(t, err, "line 4")
		require.ErrorContains(t, err, "it never arrived, 0 kept events")
		assert.Equal(t, exabgpTestUpdate+"\n", readExaBGPTestFile(t, dir, "first"))
		assert.NoFileExists(t, filepath.Join(dir, "second"))
	})
	t.Run("two events", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, steps, exabgpTestUpdate+"\n"+exabgpTestState+"\ndone\n")
		require.NoError(t, err)
		assert.Equal(t, exabgpTestUpdate+"\n", readExaBGPTestFile(t, dir, "first"))
		assert.Equal(t, exabgpTestState+"\n", readExaBGPTestFile(t, dir, "second"))
	})
}

// TestExaBGPScriptWaitFileBudget pins what bounds a wait-file step.
//
// VALIDATES: the wait ends inside the budget the runner gave the test, and its
// failure names the file.
// PREVENTS: a fixed bound that ends a script while the test still has time, or
// that outlives the test, so the runner's kill hides the reason.
func TestExaBGPScriptWaitFileBudget(t *testing.T) {
	t.Cleanup(env.ResetCache) // it runs after Setenv restored the variable
	t.Setenv(runner.TestBudgetEnv, "250ms")
	env.ResetCache()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	steps, err := loadExaBGPSteps(writeExaBGPTestSteps(t, t.TempDir(), "script.steps", "wait-file @absent\n"))
	require.NoError(t, err)
	_, err = runExaBGPScript(ctx, steps, strings.NewReader(""), io.Discard)
	require.ErrorContains(t, err, "a file to wait for never appeared")
	require.ErrorContains(t, err, "absent")
	require.NoError(t, ctx.Err(), "the wait outlived the budget of the test")
}

// TestExaBGPScriptWaitFilesShareOneDeadline pins that a late wait gets no budget
// of its own.
//
// VALIDATES: after the deadline of the script a wait looks once: it passes on a
// file that is there, and names one that is not without spending its attempts.
// Before the deadline a file that arrives later is found.
// PREVENTS: the second wait of a script outliving the test, and attempts that a
// loaded host stretches being the only bound.
func TestExaBGPScriptWaitFilesShareOneDeadline(t *testing.T) {
	t.Cleanup(env.ResetCache) // it runs after Setenv restored the variable
	t.Setenv(runner.TestBudgetEnv, "1h")
	env.ResetCache()
	dir := t.TempDir()
	here := filepath.Join(dir, "here")
	require.NoError(t, os.WriteFile(here, nil, 0o600))
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	late := &exabgpScript{filesDue: time.Now().Add(-time.Second)}
	require.NoError(t, late.awaitFile(ctx, here))
	err := late.awaitFile(ctx, filepath.Join(dir, "absent"))
	require.ErrorContains(t, err, "absent")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, ctx.Err(), "the wait spent its attempts after the deadline")

	steps, err := loadExaBGPSteps(writeExaBGPTestSteps(t, dir, "script.steps", "wait-file @here\nwait-file @later\nexit 0\n"))
	require.NoError(t, err)
	writer := time.AfterFunc(200*time.Millisecond, func() {
		assert.NoError(t, os.WriteFile(filepath.Join(dir, "later"), nil, 0o600))
	})
	defer writer.Stop()
	_, err = runExaBGPScript(ctx, steps, strings.NewReader(""), io.Discard)
	require.NoError(t, err)
}

// TestExaBGPScriptFiles pins the steps that leave a file for the .ci.
//
// VALIDATES: lines keeps exactly its count, record keeps every line and writes
// its marker after the marks arrived in order, ppid appends.
// PREVENTS: a marker released by the second mark alone, which would let a later
// step read a record that is not complete.
func TestExaBGPScriptFiles(t *testing.T) {
	t.Run("lines", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "lines 2 into @two\n", "a\nb\nc\n")
		require.NoError(t, err)
		assert.Equal(t, "a\nb\n", readExaBGPTestFile(t, dir, "two"))
	})
	t.Run("too few lines", func(t *testing.T) {
		_, _, err := runExaBGPTestSteps(t, t.TempDir(), "lines 2 into @two\n", "a\n")
		require.ErrorContains(t, err, "read 1 of 2 lines")
	})
	t.Run("record", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "record into @all mark eor (a b) then end touch @mark\n", "end\neor (a b) end\nend\nlast\n")
		require.NoError(t, err)
		assert.Equal(t, "end\neor (a b) end\nend\nlast\n", readExaBGPTestFile(t, dir, "all"))
		assert.FileExists(t, filepath.Join(dir, "mark"))
	})
	t.Run("record misses the second mark", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "record into @all mark eor then end touch @mark\n", "end\neor end\n")
		require.NoError(t, err)
		assert.NoFileExists(t, filepath.Join(dir, "mark"), "one line satisfies one mark")
	})
	t.Run("ppid", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := runExaBGPTestSteps(t, dir, "ppid into @pids\nppid into @pids\n", "")
		require.NoError(t, err)
		parent := strconv.Itoa(os.Getppid()) + "\n"
		assert.Equal(t, parent+parent, readExaBGPTestFile(t, dir, "pids"))
	})
}

// TestExaBGPScriptEnd pins how a script ends.
//
// VALIDATES: exit carries its status without reading on, once runs the other
// file from the second start, and a script with no ending step reads until its
// input closes or it is signaled.
// PREVENTS: a script that exits while its routes must stay announced, and a
// stopped script reported as a failed one.
func TestExaBGPScriptEnd(t *testing.T) {
	t.Run("exit", func(t *testing.T) {
		input, never := io.Pipe()
		defer never.Close() //nolint:errcheck // an in-memory pipe has no close error
		dir := t.TempDir()
		steps, err := loadExaBGPSteps(writeExaBGPTestSteps(t, dir, "script.steps", "exit 3\n"))
		require.NoError(t, err)
		status, err := runExaBGPScript(t.Context(), steps, input, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, 3, status)
	})
	t.Run("once", func(t *testing.T) {
		dir := t.TempDir()
		writeExaBGPTestSteps(t, dir, "later.steps", "touch-file @second\nexit 0\n")
		const steps = "once @started else @later.steps\ntouch-file @first\nexit 3\n"
		status, _, err := runExaBGPTestSteps(t, dir, steps, "")
		require.NoError(t, err)
		assert.Equal(t, 3, status)
		assert.FileExists(t, filepath.Join(dir, "first"))
		assert.NoFileExists(t, filepath.Join(dir, "second"))
		require.NoError(t, os.Remove(filepath.Join(dir, "first")))

		status, _, err = runExaBGPTestSteps(t, dir, steps, "")
		require.NoError(t, err)
		assert.Equal(t, 0, status)
		assert.FileExists(t, filepath.Join(dir, "second"))
		assert.NoFileExists(t, filepath.Join(dir, "first"))
	})
	t.Run("implicit drain", func(t *testing.T) {
		status, output, err := runExaBGPTestSteps(t, t.TempDir(), "send a\n", "x\ny\n")
		require.NoError(t, err)
		assert.Equal(t, 0, status)
		assert.Equal(t, "a\n", output)
	})
	t.Run("signaled while it drains", func(t *testing.T) {
		input, never := io.Pipe()
		defer never.Close() //nolint:errcheck // an in-memory pipe has no close error
		steps, err := loadExaBGPSteps(writeExaBGPTestSteps(t, t.TempDir(), "script.steps", "drain\n"))
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = runExaBGPScript(ctx, steps, input, io.Discard)
		require.NoError(t, err)
	})
	t.Run("signaled while it waits for an answer", func(t *testing.T) {
		input, never := io.Pipe()
		defer never.Close() //nolint:errcheck // an in-memory pipe has no close error
		steps, err := loadExaBGPSteps(writeExaBGPTestSteps(t, t.TempDir(), "script.steps", "answer done\n"))
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = runExaBGPScript(ctx, steps, input, io.Discard)
		require.ErrorIs(t, err, context.Canceled)
	})
}
