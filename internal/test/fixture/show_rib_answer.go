// Design: docs/functional-tests.md -- the show rib checks, one answer read through ze cli
// Related: show_rib_ndjson_shape_fixture.go -- the ndjson shape check
// Related: show_rib_selected_families_fixture.go -- the winner check of every family
// Related: show_rib_silent_store_fixture.go -- the refusal check of a silent receive store
// Related: bmp_peer_keys_fixture.go -- the monitored peer key check

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const (
	showRIBKeyRoutesTotal    = "routes-total"
	showRIBKeyPrefixesTotal  = "prefixes-total"
	showRIBKeyRoutesSelected = "routes-selected"
)

// showRIBCheckContext bounds every `ze cli` run of one check together, under
// the test's own budget, so the check names the command that did not answer.
func showRIBCheckContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, WaitBudget(80, time.Minute))
}

// showRIBAnswer runs `ze cli -c <command>` once and answers its stdout. It
// never retries: the .ci waited for the state before it started the check, so
// an answer that is wrong now is the verdict.
func showRIBAnswer(ctx context.Context, command string) (string, error) {
	code, stdout, stderr, err := runZeCLICaptured(ctx, command)
	if err != nil {
		return "", fmt.Errorf("run `ze cli -c %s`: %w", command, err)
	}
	if code != 0 {
		return "", fmt.Errorf("`ze cli -c %s` exited %d; stdout: %q; stderr: %q",
			command, code, awaitAnswerTail(stdout), awaitAnswerTail(stderr))
	}
	return stdout, nil
}

// showRIBCheck runs command once and returns what judge says of its stdout,
// with the command named and the end of the answer quoted.
func showRIBCheck(ctx context.Context, command string, judge func(answer string) error) error {
	answer, err := showRIBAnswer(ctx, command)
	if err != nil {
		return err
	}
	if err := judge(answer); err != nil {
		return fmt.Errorf("`ze cli -c %s`: %w; stdout: %q", command, err, awaitAnswerTail(answer))
	}
	return nil
}

// decodeShowRIBAnswer decodes an answer that is one JSON document.
func decodeShowRIBAnswer(answer string, document any) error {
	if err := json.Unmarshal([]byte(answer), document); err != nil {
		return fmt.Errorf("decode the answer: %w", err)
	}
	return nil
}

// holdsValue answers whether a decoded JSON field is present and equals want. A
// field the answer lacks decodes to nil, which equals nothing.
func holdsValue[T comparable](field *T, want T) bool {
	return field != nil && *field == want
}
