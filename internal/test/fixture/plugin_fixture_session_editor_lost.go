// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: plugin_fixture_session_editor.go -- the session editor driver whose `lost` step this is

package fixture

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// awaitLost waits until the program ends because its daemon is gone, for at most
// bound, and reaps it. It judges no exit status, because such a program may report
// its loss as an error. A daemon that still answers env's user after that fails the
// step, and so does one that takes the question and never answers it: the program
// then ended for another reason. The probe cannot see a program that ended by
// itself just before its daemon died.
func (session *sessionEditorSession) awaitLost(ctx context.Context, env []string, bound time.Duration) error {
	stepCtx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	tail, err := readPTYUntilContext04(stepCtx, session.terminal, nil, true)
	session.transcript.WriteString(tail)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("the client was still running after %s: %w", bound, err)
	}
	_ = session.cmd.Wait() //nolint:errcheck // a client whose daemon died may end with an error, and the step judges no status
	session.ended = true
	answer, err := sessionEditorDaemonRead(ctx, env, bound, "cli", "-c", sessionEditorProbe)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		return fmt.Errorf("the client ended while its daemon still answers:\n%s", answer)
	}
	if _, expired := errors.AsType[*sessionEditorReadExpired](err); expired {
		return fmt.Errorf("the client ended, and the daemon may still run: %w", err)
	}
	return nil
}
