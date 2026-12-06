package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func init() {
	Register("ui/le-placement-answers", uiDriver(lePlacementAnswers))
}

var leANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

type leCommandResult struct {
	code   int
	stdout string
	stderr string
}

func lePlacementAnswers(ctx context.Context) error {
	root := os.Getenv("ZE_REPO_ROOT")
	if root == "" {
		return errors.New("FAIL: ZE_REPO_ROOT is not set")
	}

	var err error
	root, err = filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("FAIL: resolving ZE_REPO_ROOT: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("FAIL: resolving the checkout: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("FAIL: stating the checkout: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("FAIL: ZE_REPO_ROOT is not a directory: %s", root)
	}

	work, err := os.MkdirTemp("", "le-placement-answers-")
	if err != nil {
		return fmt.Errorf("FAIL: creating fixture directory: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup

	work, err = filepath.EvalSymlinks(work)
	if err != nil {
		return fmt.Errorf("FAIL: resolving fixture directory: %w", err)
	}
	if lePathIsWithin(root, work) {
		return fmt.Errorf("FAIL: fixture directory %s is inside the checkout", work)
	}

	binary, err := nativeLEBinary()
	if err != nil {
		return fmt.Errorf("FAIL: %w", err)
	}

	command := func(args ...string) (leCommandResult, error) {
		return leRun(ctx, root, binary, leArgv(args)...)
	}

	// The checkout is expected to satisfy every placement gate. Valid gate
	// pages are data on stdout; stderr remains reserved for diagnostics.
	if _, err := leExpectSuccessfulPage(command, "./le ai digest", areaDigest); err != nil {
		return err
	}
	if _, err := leExpectSuccessfulPage(command, "./le repo check tree", "repo", actionCheck, checkRepositoryTree); err != nil {
		return err
	}
	if _, err := leExpectSuccessfulPage(command, "./le repo check", "repo", "check"); err != nil {
		return err
	}
	if _, err := leExpectSuccessfulPage(command, "./le arch tier check", areaTier, "check"); err != nil {
		return err
	}
	if _, err := leExpectSuccessfulPage(command, "./le arch tier selftest", areaTier, "selftest"); err != nil {
		return err
	}
	if _, err := leExpectSuccessfulPage(command, "arch tier report", areaTier, "report"); err != nil {
		return err
	}

	// Run the report again for its coverage assertions. This also verifies that
	// a read-only gate is stable across consecutive invocations.
	audit, err := leExpectSuccessfulPage(command, "arch tier report coverage", areaTier, "report")
	if err != nil {
		return err
	}
	areas := strings.Count(audit.stdout, "\nAREA: ")
	if areas != 3 {
		return fmt.Errorf("FAIL: the audit covered %d registries, want three", areas)
	}
	if strings.Count(audit.stdout, "\n  ") <= 100 {
		return errors.New("FAIL: the audit lists almost no subsystem, so the result is vacuous")
	}

	// Each payload must pass through the command engine's rendering operators.
	renders := []struct {
		args   []string
		marker string
	}{
		{[]string{areaDigest, "|", renderJSON}, `"anchors"`},
		{[]string{areaDigest, "|", renderYAML}, "digests:"},
		{[]string{areaRepository, actionCheck, checkRepositoryTree, "|", renderJSON}, `"findings"`},
		{[]string{areaRepository, actionCheck, checkRepositoryTree, "|", renderYAML}, "issues:"},
		{[]string{areaTier, actionCheck, "|", renderJSON}, `"checks"`},
		{[]string{areaTier, actionReport, "|", renderJSON}, `"module"`},
		{[]string{areaTier, "|", renderTable}, "update"},
		{[]string{areaRepository, "|", renderTable}, actionUpdate},
	}
	for _, render := range renders {
		got, err := command(render.args...)
		if err != nil {
			return err
		}
		if got.code != 0 && got.code != 1 {
			return fmt.Errorf("FAIL: %q exited %d: %s", render.args, got.code, got.stderr)
		}
		if !strings.Contains(got.stdout, render.marker) {
			return fmt.Errorf("FAIL: %q did not render %q:\n%s", render.args, render.marker, got.stdout)
		}
	}

	// count selects the only list in the payload. The expected count comes from
	// the checks the producer itself rendered, so adding a check to the gate does
	// not redden this fixture, while a count operator that counted the wrong
	// thing (the payload's own keys, or nothing) still does.
	if err := leExpectCheckCount(command); err != nil {
		return err
	}

	// Refusals retain the status the command engine assigns and identify the
	// reason on stderr. A single-gate area runs its gate bare and publishes it
	// as the `check` action (D-P3-bare), so a stray word reaches the action
	// table, whose parser refuses it with the usage code 2 and names the area
	// (D-P3-stray, spec-le-cli-usability).
	refused, err := command(areaDigest, "nope")
	if err != nil {
		return err
	}
	if refused.code != 2 {
		return fmt.Errorf("FAIL: a stray word after a single-gate command exited %d, want 2", refused.code)
	}
	if !strings.Contains(refused.stderr, "no such action in "+areaDigest) {
		return fmt.Errorf("FAIL: the refusal does not say why: %s", refused.stderr)
	}

	refused, err = command(areaRepository, "nope")
	if err != nil {
		return err
	}
	if refused.code != 2 {
		return fmt.Errorf("FAIL: an unknown action exited %d, want 2", refused.code)
	}
	if !strings.Contains(refused.stderr, "no such action in repo") {
		return fmt.Errorf("FAIL: the refusal does not name the area: %s", refused.stderr)
	}

	refused, err = command(areaTier, "check", "extra")
	if err != nil {
		return err
	}
	if refused.code != 2 {
		return fmt.Errorf("FAIL: a value after an action exited %d, want 2", refused.code)
	}

	// Help is intentionally allowed on either stream because the command engine
	// writes an unpiped page to stderr.
	listed, err := command("--help")
	if err != nil {
		return err
	}
	page := listed.stdout + listed.stderr
	for _, name := range []string{areaDigest, areaRepository, areaTier} {
		if !strings.Contains(page, "\n  "+name+" ") {
			return fmt.Errorf("FAIL: `le --help` does not list %s:\n%s", name, page)
		}
	}

	fmt.Println("PASS: the three placement gates satisfy their checkout contract")
	return nil
}

// leExpectCheckCount proves that `arch tier check | count` counts the checks
// list. The want is the length of the checks list the JSON render carries, and
// it must differ from the payload's top-level key count, or a count operator
// that counted the keys would pass unnoticed.
func leExpectCheckCount(command func(...string) (leCommandResult, error)) error {
	rendered, err := command(areaTier, actionCheck, "|", renderJSON)
	if err != nil {
		return err
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rendered.stdout), &payload); err != nil {
		return fmt.Errorf("FAIL: the check JSON does not decode: %w\n%s", err, rendered.stdout)
	}
	var checks []json.RawMessage
	if err := json.Unmarshal(payload["checks"], &checks); err != nil {
		return fmt.Errorf("FAIL: the check JSON carries no checks list: %w\n%s", err, rendered.stdout)
	}
	if len(checks) == 0 {
		return errors.New("FAIL: the check JSON lists no check, so the count is vacuous")
	}
	if len(checks) == len(payload) {
		return fmt.Errorf("FAIL: the check lists %d checks and its payload has %d keys, so the count cannot tell them apart", len(checks), len(payload))
	}

	counted, err := command(areaTier, actionCheck, "|", pipeCount)
	if err != nil {
		return err
	}
	want := strconv.Itoa(len(checks))
	if strings.TrimSpace(counted.stdout) != want {
		return fmt.Errorf("FAIL: the check reports %q checks, want %s", strings.TrimSpace(counted.stdout), want)
	}
	return nil
}

func leExpectSuccessfulPage(command func(...string) (leCommandResult, error), name string, args ...string) (leCommandResult, error) {
	got, err := command(args...)
	if err != nil {
		return leCommandResult{}, err
	}
	if got.code != 0 {
		return leCommandResult{}, fmt.Errorf("FAIL: %s exited %d\nstdout:\n%sstderr:\n%s", name, got.code, got.stdout, got.stderr)
	}
	if got.stderr != "" {
		return leCommandResult{}, fmt.Errorf("FAIL: %s wrote a diagnostic on success:\n%s", name, got.stderr)
	}
	if strings.TrimSpace(leANSI.ReplaceAllString(got.stdout, "")) == "" {
		return leCommandResult{}, fmt.Errorf("FAIL: %s rendered an empty page", name)
	}
	return got, nil
}

func leRun(ctx context.Context, dir, executable string, args ...string) (leCommandResult, error) {
	cmd := exec.CommandContext(ctx, executable, args...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Dir = dir
	cmd.Env = os.Environ()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result := leCommandResult{
		code:   0,
		stdout: stdout.String(),
		stderr: stderr.String(),
	}
	if err == nil {
		return result, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return leCommandResult{}, fmt.Errorf("FAIL: %s was interrupted: %w", executable, ctxErr)
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		result.code = exitErr.ExitCode()
		return result, nil
	}
	return leCommandResult{}, fmt.Errorf("FAIL: executing %s: %w", executable, err)
}

func lePathIsWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
