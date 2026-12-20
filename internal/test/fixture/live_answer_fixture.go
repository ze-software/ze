// Design: docs/functional-tests.md -- process orchestration, steps that read several daemon answers together
// Related: daemon_await_answer_fixture.go -- the step that waits for one text
// Related: runtime_inspect_check_fixture.go -- a step built on this
// Related: diag_correlation_fixture.go -- a step built on this
// Related: diag_drift_fixture.go -- a step built on this
// Related: subsystem_list_check_fixture.go -- a step built on this

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// liveAskTimeout bounds one `ze cli` round trip when no runner published a
// budget.
const liveAskTimeout = 30 * time.Second

// liveClaim is one fact a step reads in an answer, and whether it holds there.
type liveClaim struct {
	what  string
	holds bool
}

// liveAnswer is what the daemon answered one command.
type liveAnswer struct {
	command string
	code    int
	stdout  string
	stderr  string
}

// require fails on the first claim that does not hold, naming it, the command
// and the answer.
func (a *liveAnswer) require(claims ...liveClaim) error {
	for _, claim := range claims {
		if !claim.holds {
			return fmt.Errorf("`ze cli -c %q`: this does not hold: %s; exit %d; stdout: %q; stderr: %q",
				a.command, claim.what, a.code, awaitAnswerTail(a.stdout), awaitAnswerTail(a.stderr))
		}
	}
	return nil
}

// refused fails unless the command exited with a failure and its output holds
// each of wants. Both are asked: an answer that mentions a bad value and exits
// 0 is not a refusal.
func (a *liveAnswer) refused(wants ...string) error {
	claims := make([]liveClaim, 0, 1+len(wants))
	claims = append(claims, liveClaim{"the daemon refuses it with a failure status", a.code > 0})
	output := a.stdout + "\n" + a.stderr
	for _, want := range wants {
		claims = append(claims, liveClaim{"the refusal says " + want, strings.Contains(output, want)})
	}
	return a.require(claims...)
}

// askLive runs `ze cli -c command` once. A command that ran and failed is an
// answer with its status, and only one that could not run is an error.
func askLive(ctx context.Context, command string) (*liveAnswer, error) {
	askCtx, cancel := context.WithTimeout(ctx, WaitBudget(30, liveAskTimeout))
	defer cancel()
	code, stdout, stderr, err := runZeCLICaptured(askCtx, command)
	if err != nil {
		return nil, fmt.Errorf("run `ze cli -c %q`: %w", command, err)
	}
	return &liveAnswer{command: command, code: code, stdout: stdout, stderr: stderr}, nil
}

// askLiveText is askLive for a command that must succeed.
func askLiveText(ctx context.Context, command string) (*liveAnswer, error) {
	answer, err := askLive(ctx, command)
	if err != nil {
		return nil, err
	}
	if err := answer.require(liveClaim{"it exits 0", answer.code == 0}); err != nil {
		return nil, err
	}
	return answer, nil
}

// askLiveJSON asks command through `| json`, requires success, and decodes the
// answer into value.
func askLiveJSON(ctx context.Context, command string, value any) (*liveAnswer, error) {
	answer, err := askLiveText(ctx, command+" | json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(answer.stdout), value); err != nil {
		return nil, fmt.Errorf("decode the answer of `ze cli -c %q`: %w; stdout: %q",
			answer.command, err, awaitAnswerTail(answer.stdout))
	}
	return answer, nil
}

// requireLiveRefusal asks command once and requires a refusal that says wants.
func requireLiveRefusal(ctx context.Context, command string, wants ...string) error {
	answer, err := askLive(ctx, command)
	if err != nil {
		return err
	}
	return answer.refused(wants...)
}

// requireDiagnosticExplained requires `ze show diagnostic <code>` to succeed
// and to name the code.
func requireDiagnosticExplained(ctx context.Context, code string) error {
	status, stdout, stderr, err := runCaptured(ctx, os.Environ(), "", "ze", "show", "diagnostic", code)
	if err != nil {
		return fmt.Errorf("run `ze show diagnostic %s`: %w", code, err)
	}
	if status != 0 {
		return fmt.Errorf("`ze show diagnostic %s` exited %d; stderr: %q", code, status, awaitAnswerTail(stderr))
	}
	if !strings.Contains(stdout, code) {
		return fmt.Errorf("`ze show diagnostic %s` does not name the code: %q", code, awaitAnswerTail(stdout))
	}
	return nil
}

// isValue answers whether an answer holds the field and the field is want. A
// field the daemon left out is not a zero.
func isValue[T comparable](field *T, want T) bool {
	if field == nil {
		return false
	}
	return *field == want
}

// refuseArguments is the argument check of a step that takes none.
func refuseArguments(step string, args []string) error {
	if len(args) == 0 {
		return nil
	}
	return errors.New(step + " takes no arguments")
}
