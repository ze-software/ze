// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: plugin_fixture_session_editor.go -- the session editor driver whose waits these bound

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// sessionEditorWaitBound is the longest one step waits for an answer: a wait
// for its text, an editor for its first frame, and one `ze` command run against
// the daemon (each read of has, lacks and hold, and stop). Without it a text
// that never appears holds the driver until the runner kills the whole case
// with SIGKILL, which prints nothing, so the failure carries no transcript.
//
// It is 60 seconds because a 20-second bound once expired while the editor
// wrote its durable config under load (commit fa795bf224), and the runner
// widens a test budget three times under parallel load
// (runner.ParallelTimeoutHeadroom): 20 seconds widened the same way. It stays
// a third of the 3-minute budget a 60-second test gets in a parallel run, so
// the step reports before the runner kills the case. No script waits on a
// timed event longer than a few seconds, so no step takes its own bound.
const sessionEditorWaitBound = 60 * time.Second

// sessionEditorTailOctets is how much of a session's output a wait that
// expired shows: the end of the screen is where the step was looking.
const sessionEditorTailOctets = 4096

// sessionEditorWaitExpired is a wait whose text did not appear within its
// bound while the case was still running.
type sessionEditorWaitExpired struct {
	needle string
	bound  time.Duration
}

// waitFor reads this editor's output until needle appears, for at most bound,
// and keeps the output after the needle for the next wait. A bound that
// expires while ctx is live answers *sessionEditorWaitExpired. When ctx ends
// first, the case ran out rather than the step, so its own error is answered.
func (session *sessionEditorSession) waitFor(ctx context.Context, needle string, bound time.Duration) error {
	stepCtx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	var err error
	session.pending, err = sessionEditorWaitFor(stepCtx, session.terminal, session.pending, &session.transcript, needle)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &sessionEditorWaitExpired{needle: needle, bound: bound}
	}
	return err
}

// sessionEditorSessionLabel names a session in a failure: its script name, or
// the editor the driver opened from its own arguments.
func sessionEditorSessionLabel(name string) string {
	if name == "" {
		return "the driver's own editor"
	}
	return "session " + strconv.Quote(name)
}

// sessionEditorWaitFailure is the report of a wait step whose text never
// appeared: the step, the session, the text, the bound, and the end of what
// that session showed, with the fix on the last line.
func sessionEditorWaitFailure(number int, session *sessionEditorSession, expired *sessionEditorWaitExpired) error {
	label := sessionEditorSessionLabel(session.name)
	tail, cut := sessionEditorTail(session.transcript.String())
	heading := "--- all output of " + label + " ---"
	if cut {
		heading = "--- the last " + strconv.Itoa(len(tail)) + " bytes of output of " + label + " ---"
	}
	return fmt.Errorf("step %d (wait) in %s: the text %q did not appear within %s.\n"+
		"A wait reads the editor's output for at most %s, so a text that never comes fails here, before the runner kills the test with no output.\n"+
		"%s\n%s\n--- end of output ---\n"+
		"fix: compare the text after `wait` on script step %d with the output above. The editor redraws only the part of a line that changed, so a status line can arrive as its changed tail alone",
		number, label, expired.needle, expired.bound, expired.bound, heading, tail, number)
}

// sessionEditorTail answers the end of transcript, at most
// sessionEditorTailOctets long and starting on a whole character, and whether
// it left anything out.
func sessionEditorTail(transcript string) (string, bool) {
	if len(transcript) <= sessionEditorTailOctets {
		return transcript, false
	}
	start := len(transcript) - sessionEditorTailOctets
	for start < len(transcript) {
		if utf8.RuneStart(transcript[start]) {
			break
		}
		start++
	}
	return transcript[start:], true
}

// sessionEditorReadExpired is a `ze` command run against the daemon that gave
// no answer within its bound while the case was still running.
type sessionEditorReadExpired struct {
	command string
	bound   time.Duration
}

// sessionEditorDaemonRead runs one `ze` command against the daemon and gives
// it bound to answer. A command still running at the bound is killed and
// answers *sessionEditorReadExpired, so a daemon that stops replying fails the
// step rather than holding it until the runner kills the case.
func sessionEditorDaemonRead(ctx context.Context, env []string, bound time.Duration, args ...string) (string, error) {
	readCtx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	output, err := runCommandProcess04(readCtx, env, nil, args...)
	if err == nil {
		return output, nil
	}
	if ctx.Err() != nil {
		return output, err
	}
	if errors.Is(readCtx.Err(), context.DeadlineExceeded) {
		return output, &sessionEditorReadExpired{command: strings.Join(args, " "), bound: bound}
	}
	return output, err
}
