// Design: docs/contributing/running-commands.md -- le development gate answers functional fixture

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

func init() {
	Register("ui/le-dev-gates-answers", uiDriver(runLEDevAnswers))
}

type uiLeDevGatesAnswersCommandAnswer struct {
	code   int
	stdout []byte
	stderr []byte
}

func runLEDevAnswers(ctx context.Context) error {
	// The le child reads the checkout out of its own environment, so this
	// fixture only holds it to the variable being set: an unset one sends the
	// gates at whatever tree the fixture's temporary directory sits under.
	if root, ok := os.LookupEnv("ZE_REPO_ROOT"); !ok || root == "" {
		return uiLeDevGatesAnswersFailf("ZE_REPO_ROOT is not set")
	}
	here, _, err := temporaryLEFixtureWorkspace("le-dev-answers-")
	if err != nil {
		return uiLeDevGatesAnswersFailf("creating fixture directory: %v", err)
	}
	defer os.RemoveAll(here) //nolint:errcheck // fixture cleanup

	binary, err := nativeLEBinary()
	if err != nil {
		return uiLeDevGatesAnswersFailf("%v", err)
	}

	le := func(args ...string) (uiLeDevGatesAnswersCommandAnswer, error) {
		return uiLeDevGatesAnswersExecute(ctx, here, binary, leArgv(args)...)
	}

	// These are the direct page contracts formerly established indirectly by
	// comparing two implementations. Each gate must pass, emit one UTF-8 page
	// ending in a newline, and keep diagnostics empty.
	pages := []struct {
		name string
		args []string
	}{
		{name: gateGokrazyGosum, args: []string{gateGokrazyGosum}},
		{name: "repo arch-map check", args: []string{"repo", "arch-map", actionCheck}},
		{name: "rfc skeletons report", args: []string{gateProtocolSkeleton, actionReport}},
		{name: "rfc skeletons selftest", args: []string{gateProtocolSkeleton, actionSelftest}},
	}
	for _, page := range pages {
		answer, err := le(page.args...)
		if err != nil {
			return err
		}
		if answer.code != 0 {
			return uiLeDevGatesAnswersFailf("%s: this checkout does not pass the gate: %s%s", page.name, answer.stdout, answer.stderr)
		}
		if len(answer.stdout) == 0 || answer.stdout[len(answer.stdout)-1] != '\n' || !utf8.Valid(answer.stdout) {
			return uiLeDevGatesAnswersFailf("%s: the command did not emit its complete UTF-8 page: %q", page.name, answer.stdout)
		}
		if len(answer.stderr) != 0 {
			return uiLeDevGatesAnswersFailf("%s: the command wrote to stderr: %s", page.name, answer.stderr)
		}
		if page.name == "rfc skeletons report" {
			if !bytes.Contains(answer.stdout, []byte("'|' json for detail")) {
				return uiLeDevGatesAnswersFailf("%s: the page does not advertise its data rendering:\n%s", page.name, answer.stdout)
			}
			if bytes.Contains(answer.stdout, []byte("--verbose for detail")) {
				return uiLeDevGatesAnswersFailf("%s: the page advertises an obsolete detail form:\n%s", page.name, answer.stdout)
			}
		}
	}

	// The answer is intentionally checked by shape: concurrent users may alter
	// the shared tree between observations, but they cannot change this prefix
	// contract.
	working, err := le("repo working-tree")
	if err != nil {
		return err
	}
	if working.code != 0 {
		return uiLeDevGatesAnswersFailf("working-tree: the command exited %d: %s%s", working.code, working.stdout, working.stderr)
	}
	if !utf8.Valid(working.stdout) || !bytes.HasPrefix(working.stdout, []byte("working tree: ")) {
		return uiLeDevGatesAnswersFailf("working-tree printed something else: %s", working.stdout)
	}

	// One payload, every rendering.
	report, err := le(gateGokrazyGosum, "|", renderJSON)
	if err != nil {
		return err
	}
	var gosum map[string]any
	if err := json.Unmarshal(report.stdout, &gosum); err != nil {
		return uiLeDevGatesAnswersFailf("`le build gosum | json` did not answer JSON: %v\n%s", err, uiLeDevGatesAnswersPrefix(report.stdout, 400))
	}
	for _, key := range []string{fieldFiles, fieldShared, "conflicts"} {
		if _, found := gosum[key]; !found {
			return uiLeDevGatesAnswersFailf("the gate answered no %q key: %v", key, uiLeDevGatesAnswersSortedKeys(gosum))
		}
	}
	files, ok := gosum["files"].(float64)
	if !ok || files < 1 {
		return uiLeDevGatesAnswersFailf("the gate read %v builddir go.sum files", gosum["files"])
	}
	if !jsonEmpty(gosum["conflicts"]) {
		return uiLeDevGatesAnswersFailf("the gate reported conflicts: %v", gosum["conflicts"])
	}
	for _, rendering := range []string{renderYAML, renderTable} {
		answer, err := le(gateGokrazyGosum, "|", rendering)
		if err != nil {
			return err
		}
		if answer.code != 0 {
			return uiLeDevGatesAnswersFailf("`le build gosum | %s` was refused", rendering)
		}
	}

	// Generated blocks carry their own counts and check mode must not write.
	answer, err := le("repo arch-map", "check", "|", renderJSON)
	if err != nil {
		return err
	}
	var blocks struct {
		Blocks []struct {
			Directories int `json:"directories"`
		} `json:"blocks"`
		Stale   bool `json:"stale"`
		Written bool `json:"written"`
	}
	if err := json.Unmarshal(answer.stdout, &blocks); err != nil {
		return uiLeDevGatesAnswersFailf("`le repo arch-map check | json` did not answer JSON: %v\n%s", err, uiLeDevGatesAnswersPrefix(answer.stdout, 400))
	}
	if len(blocks.Blocks) != 3 {
		return uiLeDevGatesAnswersFailf("arch-map answered %d blocks, want three", len(blocks.Blocks))
	}
	for _, block := range blocks.Blocks {
		if block.Directories <= 0 {
			return uiLeDevGatesAnswersFailf("a generated block counted nothing: %+v", blocks.Blocks)
		}
	}
	if blocks.Stale {
		return uiLeDevGatesAnswersFailf("the architecture lists are stale in this checkout")
	}
	if blocks.Written {
		return uiLeDevGatesAnswersFailf("check mode reported a write")
	}

	// The selftest exposes a row per case, and count acts on those rows.
	answer, err = le(gateProtocolSkeleton, "selftest", "|", renderJSON)
	if err != nil {
		return err
	}
	var cases []struct {
		Passed bool `json:"passed"`
	}
	if err := json.Unmarshal(answer.stdout, &cases); err != nil {
		return uiLeDevGatesAnswersFailf("the selftest did not answer a row list: %v\n%s", err, uiLeDevGatesAnswersPrefix(answer.stdout, 400))
	}
	if len(cases) < 10 {
		return uiLeDevGatesAnswersFailf("the selftest answered %v, want a row per case", cases)
	}
	for _, row := range cases {
		if !row.Passed {
			return uiLeDevGatesAnswersFailf("a selftest case failed: %v", cases)
		}
	}
	counted, err := le(gateProtocolSkeleton, "selftest", "|", "count")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(counted.stdout)) != strconv.Itoa(len(cases)) {
		return uiLeDevGatesAnswersFailf("`| count` answered %q for %d cases", counted.stdout, len(cases))
	}

	// Areas list their actions and whether those actions write.
	listing, err := le("repo arch-map")
	if err != nil {
		return err
	}
	if listing.code != 0 {
		return uiLeDevGatesAnswersFailf("`le repo arch-map` exited %d", listing.code)
	}
	for _, word := range []string{actionCheck, actionUpdate, wordWrites, fieldChecks} {
		if !bytes.Contains(listing.stdout, []byte(word)) {
			return uiLeDevGatesAnswersFailf("the listing does not carry %q:\n%s", word, listing.stdout)
		}
	}

	unknown, err := le("repo arch-map", "nonesuch")
	if err != nil {
		return err
	}
	if unknown.code != 2 {
		return uiLeDevGatesAnswersFailf("an unknown action answered %d, want 2", unknown.code)
	}

	refused, err := le(gateGokrazyGosum, "gokrazy/")
	if err != nil {
		return err
	}
	// 2: the table's parser refuses a word naming no action (D-P3-stray).
	if refused.code != 2 {
		return uiLeDevGatesAnswersFailf("a path argument answered %d, want the parser's refusal 2", refused.code)
	}
	if !bytes.Contains(refused.stderr, []byte("no such action in build gosum: gokrazy/")) {
		return uiLeDevGatesAnswersFailf("the refusal is silent: %q", refused.stderr)
	}
	bare, err := le("repo working-tree", "3")
	if err != nil {
		return err
	}
	// 2: the table's parser refuses the stray word (D-P3-stray).
	if bare.code != 2 {
		return uiLeDevGatesAnswersFailf("a bare number answered %d, want the parser's refusal 2", bare.code)
	}
	nonnumeric, err := le("repo working-tree", "max-areas", "many")
	if err != nil {
		return err
	}
	// 2: max-areas is a uint, so the parser refuses the word (D-P1-validate).
	if nonnumeric.code != 2 {
		return uiLeDevGatesAnswersFailf("a ceiling that is not a number answered %d, want the parser's refusal 2", nonnumeric.code)
	}
	high, err := le("repo working-tree", "max-areas", "99")
	if err != nil {
		return err
	}
	if high.code != 0 {
		return uiLeDevGatesAnswersFailf("a ceiling no tree can exceed still failed")
	}

	help, err := le()
	if err != nil {
		return err
	}
	helpText := append(append([]byte(nil), help.stdout...), help.stderr...)
	for _, command := range []string{gateGokrazyGosum, "repo working-tree", "repo arch-map", gateProtocolSkeleton} {
		if !bytes.Contains(helpText, []byte(command)) {
			return uiLeDevGatesAnswersFailf("`le` does not list %q in its help", command)
		}
	}

	fmt.Println("OK")
	return nil
}

func uiLeDevGatesAnswersExecute(ctx context.Context, dir, name string, args ...string) (uiLeDevGatesAnswersCommandAnswer, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	answer := uiLeDevGatesAnswersCommandAnswer{stdout: stdout.Bytes(), stderr: stderr.Bytes()}
	if err == nil {
		return answer, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return uiLeDevGatesAnswersCommandAnswer{}, ctxErr
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		answer.code = exitErr.ExitCode()
		return answer, nil
	}
	return uiLeDevGatesAnswersCommandAnswer{}, uiLeDevGatesAnswersFailf("running %s: %v", name, err)
}

func uiLeDevGatesAnswersPrefix(value []byte, limit int) []byte {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

func jsonEmpty(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case bool:
		return !value
	case string:
		return value == ""
	case []any:
		return len(value) == 0
	case map[string]any:
		return len(value) == 0
	default:
		return false
	}
}

func uiLeDevGatesAnswersSortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func uiLeDevGatesAnswersFailf(format string, args ...any) error {
	return fmt.Errorf("FAIL: "+format, args...)
}
