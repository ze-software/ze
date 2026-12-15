// VALIDATES: every step of the session editor driver that waits for an answer
// (wait, an editor's first frame, a `ze` command against the daemon) fails at
// its own bound, with the step, the session, the text, the bound and the
// session's output in the failure.
// PREVENTS: a wait whose text never appears holding the driver until the
// runner kills the case with SIGKILL, which leaves no transcript.

package fixture

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// sessionEditorTestBound is the short bound the tests give a wait, in place of
// sessionEditorWaitBound, so an expiry is observed in a fraction of a second.
const sessionEditorTestBound = 300 * time.Millisecond

// sessionEditorTestLimit is the most a bounded failure may take in these
// tests: the bound, then the teardown that kills and reaps the client. The
// outer context gets more, so a run that ignores the bound ends on the outer
// context and the test says so.
const sessionEditorTestLimit = 5 * time.Second

// installFakeZe puts a `ze` shell script first on PATH for the test.
func installFakeZe(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ze"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeSilentEditor is a `ze` whose `config edit` draws its first frame and one
// line, then reads its terminal and prints nothing more. Every other
// subcommand (init, cli) answers at once with no output.
const fakeSilentEditor = `#!/bin/sh
if [ "$1" != config ]; then
    exit 0
fi
printf '\033[?1049hready screen line\n'
while IFS= read -r ignored; do :; done
`

// runBoundedScript runs steps against the fake editor with the test bound and
// answers the error. It fails the test when the run took longer than the
// bound allows, or when the outer context, not the bound, ended it.
func runBoundedScript(t *testing.T, script sessionEditorScript, steps []sessionEditorStep) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*sessionEditorTestLimit)
	defer cancel()
	script.env = os.Environ()
	script.waitBound = sessionEditorTestBound
	start := time.Now()
	err := script.run(ctx, steps)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("a wait whose text never appears must fail")
	}
	if ctx.Err() != nil {
		t.Fatalf("the outer context ended the run, not the driver's own bound: %v", err)
	}
	if elapsed > sessionEditorTestLimit {
		t.Fatalf("the run took %s, past the %s bound and its teardown", elapsed, sessionEditorTestBound)
	}
	return err
}

// requireMentions fails the test for each part the failure text does not hold.
func requireMentions(t *testing.T, err error, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("the failure does not mention %q:\n%v", part, err)
		}
	}
}

// TestSessionEditorWaitFailsAtItsBound runs a wait for a text the editor never
// prints. The step fails at the injected bound, names itself, the editor, the
// text and the bound, carries what the editor printed, and ends on the fix.
func TestSessionEditorWaitFailsAtItsBound(t *testing.T) {
	installFakeZe(t, fakeSilentEditor)
	err := runBoundedScript(t, sessionEditorScript{config: "never.conf"}, []sessionEditorStep{
		{verb: sessionEditorWait, text: "ready screen"},
		{verb: sessionEditorWait, text: "never shown"},
	})
	requireMentions(t, err,
		"step 2 (wait)",
		"the driver's own editor",
		`"never shown"`,
		sessionEditorTestBound.String(),
		"ready screen line",
	)
	lines := strings.Split(err.Error(), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "fix: ") {
		t.Errorf("the failure does not end on its fix: %q", last)
	}
}

// TestSessionEditorWaitFailsAtItsBoundInANamedSession runs the same wait in an
// editor an open step started, so the failure names that session.
func TestSessionEditorWaitFailsAtItsBoundInANamedSession(t *testing.T) {
	installFakeZe(t, fakeSilentEditor)
	// open writes the client store of its user in the working directory.
	t.Chdir(t.TempDir())
	err := runBoundedScript(t, sessionEditorScript{port: "1", config: "never.conf"}, []sessionEditorStep{
		{verb: sessionEditorOpen, session: "bob", text: "bob"},
		{verb: sessionEditorWait, session: "bob", text: "ready screen"},
		{verb: sessionEditorWait, session: "bob", text: "never shown"},
	})
	requireMentions(t, err,
		"step 3 (wait)",
		`session "bob"`,
		`"never shown"`,
		sessionEditorTestBound.String(),
		"ready screen line",
	)
}

// TestSessionEditorFirstFrameFailsAtItsBound starts an editor that never
// draws. The driver gives up at the bound instead of waiting for the case.
func TestSessionEditorFirstFrameFailsAtItsBound(t *testing.T) {
	installFakeZe(t, `#!/bin/sh
printf 'starting\n'
while IFS= read -r ignored; do :; done
`)
	err := runBoundedScript(t, sessionEditorScript{config: "never.conf"}, []sessionEditorStep{
		{verb: sessionEditorWait, text: "ready screen"},
	})
	requireMentions(t, err,
		"config editor did not draw its first frame",
		sessionEditorTestBound.String(),
		"starting",
	)
}

// TestSessionEditorDaemonReadFailsAtItsBound runs a `ze` command that never
// answers, as a daemon that took the command and stopped replying. The read
// is killed at its bound and says which command did not answer.
func TestSessionEditorDaemonReadFailsAtItsBound(t *testing.T) {
	installFakeZe(t, `#!/bin/sh
exec sleep 30
`)
	ctx, cancel := context.WithTimeout(t.Context(), 3*sessionEditorTestLimit)
	defer cancel()
	start := time.Now()
	_, err := sessionEditorDaemonRead(ctx, os.Environ(), sessionEditorTestBound, "cli", "-c", "show bgp peer")
	elapsed := time.Since(start)
	if _, expired := errors.AsType[*sessionEditorReadExpired](err); !expired {
		t.Fatalf("a command that never answers must fail at its bound: %v", err)
	}
	if elapsed > sessionEditorTestLimit {
		t.Fatalf("the read took %s, past its %s bound", elapsed, sessionEditorTestBound)
	}
	requireMentions(t, err, "`ze cli -c show bgp peer`", sessionEditorTestBound.String())
}

// TestSessionEditorTailKeepsWholeCharacters cuts a transcript of box-drawing
// characters, three bytes each, at a length that falls inside one. The tail
// starts on a whole character, keeps at most sessionEditorTailOctets, and a
// short transcript is answered whole.
func TestSessionEditorTailKeepsWholeCharacters(t *testing.T) {
	long := "head " + strings.Repeat("╭", sessionEditorTailOctets)
	tail, cut := sessionEditorTail(long)
	if !cut {
		t.Fatal("a transcript longer than the tail must be cut")
	}
	if len(tail) > sessionEditorTailOctets {
		t.Fatalf("tail is %d bytes, more than %d", len(tail), sessionEditorTailOctets)
	}
	if !utf8.ValidString(tail) {
		t.Fatalf("tail starts inside a character: %q", tail[:3])
	}
	if !strings.HasSuffix(long, tail) {
		t.Fatal("tail is not the end of the transcript")
	}
	short := "ready screen line"
	whole, cut := sessionEditorTail(short)
	if cut {
		t.Fatal("a short transcript must not be cut")
	}
	if whole != short {
		t.Fatalf("short transcript changed: %q", whole)
	}
}
