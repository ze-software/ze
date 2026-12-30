// Related: bash.go -- the pretool-bash checks
//
// VALIDATES: the governed-document guard sees an in-place edit however its short
// flags are spelled, and still leaves a read of the same tree alone.
// PREVENTS: a clustered flag such as `perl -0pi` writing to plan/ or ai/rules/
// with none of the Write/Edit checks having run.
package hookruntime

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/derived"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	specpath "github.com/ze-software/ze/internal/le/spec/path"

	// The four harness commands the heaviness test reads: two runners
	// that admit, two helper tools that do not.
	_ "github.com/ze-software/ze/internal/le/mock/rpki"
	_ "github.com/ze-software/ze/internal/le/test/bgp"
	_ "github.com/ze-software/ze/internal/le/test/ospf"
	_ "github.com/ze-software/ze/internal/le/test/peer"
)

// TestGovernedWriteCatchesEveryInPlaceFlagSpelling drives the pretool-bash hook
// with one command for each spelling of the in-place flag that sed and perl
// accept. The method is the hook's own entry point rather than the regexp, so a
// change to the guard's wiring cannot leave this green.
func TestGovernedWriteCatchesEveryInPlaceFlagSpelling(t *testing.T) {
	blocked := []struct {
		name    string
		command string
	}{
		{"perl-bare-i", `perl -i -pe 's/a/b/' plan/post-release/engineering/spec-x.md`},
		{"perl-clustered-pi", `perl -pi -e 's/a/b/' plan/post-release/engineering/spec-x.md`},
		{"perl-clustered-0pi", `perl -0pi -e 's/a/b/' plan/post-release/engineering/spec-x.md`},
		{"perl-i-suffix", `perl -i.bak -pe 's/a/b/' plan/post-release/engineering/spec-x.md`},
		{"sed-bare-i", `sed -i 's/a/b/' plan/post-release/engineering/spec-x.md`},
		{"sed-clustered-Ei", `sed -Ei 's/a/b/' plan/post-release/engineering/spec-x.md`},
		{"sed-i-suffix", `sed -i.bak 's/a/b/' ai/rules/commands.md`},
	}
	for _, test := range blocked {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			code, _, message := runHook(t, root, "pretool-bash", map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": test.command},
			})
			if code != 2 {
				t.Fatalf("code = %d, want 2 for %q", code, test.command)
			}
			if !strings.Contains(message, "shell write to plan/ or ai/rules/") {
				t.Errorf("message did not name the guard: %s", message)
			}
		})
	}
}

// TestSpecCurrentBehaviorAcceptsEverySourceKindZeHas drives validateSpec with a
// minimal spec whose Current Behavior section lists one source file, once per
// file kind the repository actually contains. The method is the hook entry
// point, so the extension set and the section walk are exercised together.
//
// It exists because the set was go|sh|rs|ts|js|mk, which is the set a Go and
// shell repository has. Ze is a protocol router: a spec that read a YANG module,
// a .ci fixture or a templ template listed its sources correctly and was still
// refused for listing none.
func TestSpecCurrentBehaviorAcceptsEverySourceKindZeHas(t *testing.T) {
	kinds := []string{
		"internal/component/bgp/reactor/peer.go",
		"internal/component/iface/yang/ze-iface-conf.yang",
		"test/parse/iface-vpp-rejects-dhcp.ci",
		"internal/component/web/page.templ",
		"third_party/vpp-linux-cp/src/lcp_interface.c",
		"api/proto/ze.proto",
		"docs/architecture/core-design.md",
	}
	for _, source := range kinds {
		t.Run(filepath.Ext(source), func(t *testing.T) {
			root := t.TempDir()
			body := specFixture(source)
			path := filepath.Join(root, "plan", "post-release", "engineering", "spec-kind.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, message := runHook(t, root, "validate-spec", map[string]any{
				"tool_name":  "Edit",
				"tool_input": map[string]any{"file_path": path, "new_string": "x"},
			})
			if strings.Contains(message, "Current Behavior section must list") {
				t.Errorf("a spec reading %s was refused for listing no source: %s", source, message)
			}
		})
	}
}

// TestSpecCurrentBehaviorStillRefusesASectionThatListsNothing pins the negative
// half, so the widened extension set cannot be mistaken for dropping the check.
func TestSpecCurrentBehaviorStillRefusesASectionThatListsNothing(t *testing.T) {
	root := t.TempDir()
	body := strings.Replace(specFixture("internal/component/bgp/reactor/peer.go"),
		"- [ ] `internal/component/bgp/reactor/peer.go`", "It was all read carefully.", 1)
	path := filepath.Join(root, "plan", "post-release", "engineering", "spec-kind.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, message := runHook(t, root, "validate-spec", map[string]any{
		"tool_name":  "Edit",
		"tool_input": map[string]any{"file_path": path, "new_string": "x"},
	})
	if !strings.Contains(message, "Current Behavior section must list") {
		t.Fatalf("a Current Behavior section naming no source was accepted: %s", message)
	}
}

// specFixture builds the smallest spec validateSpec accepts, with one source
// bullet in its Current Behavior section.
func specFixture(source string) string {
	return "# Spec: kind\n\n" +
		"| Field | Value |\n|-------|-------|\n| Status | design |\n| Updated | 2026-08-28 |\n\n" +
		"## Task\n\nOne sentence.\n\n" +
		"## Required Reading\n\nNothing.\n\n" +
		"## Current Behavior\n\n- [ ] `" + source + "` - read\n\n" +
		"## Data Flow\n\n### Entry Point\nHere.\n\n### Transformation Path\nThen.\n\n" +
		"### Boundaries Crossed\nOne.\n\n### Integration Points\nNone.\n\n" +
		"## Wiring Test\n\n| Entry | -> | Test |\n|---|---|---|\n| a | -> | b |\n\n" +
		"## 🧪 TDD Test Plan\n\n### Unit Tests\n\n| Test | File |\n|---|---|\n| a | b |\n\n" +
		"## Files to Modify\n\nOne.\n\n## Implementation Steps\n\nOne.\n\n" +
		"## Checklist\n\n- [ ] Tests written\n- [ ] Tests FAIL\n- [ ] Tests PASS\n" +
		"- [ ] `./le verify worktree` passes\n"
}

// TestNolintGuardAllowsTheFormTheStyleGuideRequires drives the write hook with
// each spelling of a nolint directive. The method is the hook entry point, and
// the file path is an ordinary Go source path so writeGoPatterns actually runs.
//
// The allowed half is what matters: `//nolint:<linter> // <reason>` is the form
// `docs/contributing/ze-go-style.md` requires for a deliberate discard, and the
// guard refused it, so the rule blocked the only spelling it exists to permit.
func TestNolintGuardAllowsTheFormTheStyleGuideRequires(t *testing.T) {
	const goPath = "/repo/internal/component/bgp/reactor/peer.go"
	cases := []struct {
		name    string
		content string
		blocked bool
	}{
		{"specific-linter-and-reason", "f, _ := open() //nolint:errcheck // the caller owns the handle\n", false},
		{"two-linters-and-reason", "x := y //nolint:gosec,errcheck // the path is tracked\n", false},
		{"bare", "f, _ := open() //nolint\n", true},
		{"bare-with-prose", "f, _ := open() //nolint // it is fine\n", true},
		{"linter-but-no-reason", "f, _ := open() //nolint:errcheck\n", true},
		{"linter-and-empty-reason", "f, _ := open() //nolint:errcheck //\n", true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
				"tool_name":  "Edit",
				"tool_input": map[string]any{"file_path": goPath, "new_string": test.content},
			})
			refused := strings.Contains(message, "nolint without a specific linter and reason")
			if refused != test.blocked {
				t.Fatalf("content %q: refused = %v (code %d), want %v: %s",
					test.content, refused, code, test.blocked, message)
			}
		})
	}
}

// TestGovernedWriteLeavesReadsAlone pins the negative half. A read of a governed
// tree carries no in-place flag, and the guard must not claim it.
//
// The F1 rows hold a quoted pattern with an operator the clobber and
// duplicate routes read (`>|plan/`, `>|b`, `>|-`, `>&b`): on a line that
// parses, those operators are read from the syntax tree, where a quoted
// pattern is no redirection, so the rows stay reads whether or not the line
// is a reader line (bashGovernedWrite never asks).
func TestGovernedWriteLeavesReadsAlone(t *testing.T) {
	allowed := []struct {
		name    string
		command string
	}{
		{"sed-n-print", `sed -n '1,40p' plan/post-release/engineering/spec-x.md`},
		{"grep", `grep -n Status plan/post-release/engineering/spec-x.md`},
		{"perl-no-in-place", `perl -ne 'print if /Status/' plan/post-release/engineering/spec-x.md`},
		// A reader line: stderr onto stdout after a cd into plan/ writes no file.
		{"stderr-onto-stdout-after-cd", `cd plan && grep -rn Status . 2>&1`},
		{"F1 a pattern holding a clobber before plan/", `grep -rnE '=>|plan/' docs`},
		{"F1 a pattern holding a clobber after a cd", `cd plan && grep -rnE 'a>|b' .`},
		{"F1 a pattern holding a clobber before a dash after a cd", `cd plan && grep -E '=>|->' file`},
		{"F1 a pattern holding a duplicate after a cd", `cd plan && grep -E 'a>&b' .`},
		{"F1 a pattern holding a clobber on a line that is no reader line", `cd plan && ./le x | grep -E 'a>|b'`},
	}
	for _, test := range allowed {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			_, _, message := runHook(t, root, "pretool-bash", map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": test.command},
			})
			if strings.Contains(message, "shell write to plan/ or ai/rules/") {
				t.Errorf("read was refused as a write: %q -> %s", test.command, message)
			}
		})
	}
}

// TestGovernedWriteCatchesEveryScriptRuntime drives the pretool-bash hook with a
// script payload for each runtime the interpreter tier names. The method is the
// hook's own entry point, so the runtime list, the write-call list and the
// escape are judged together.
//
// It exists because the runtime list held perl and ruby alone, so a
// `python3 -c` or `python3 - <<EOF` payload wrote spec files with none of the
// Write/Edit checks having run, and Node had the same hole.
func TestGovernedWriteCatchesEveryScriptRuntime(t *testing.T) {
	tests := []struct {
		name    string
		command string
		blocked bool
	}{
		{"python3-c-open-write", `python3 -c "open('plan/post-release/engineering/spec-x.md','w').write('x')"`, true},
		{"python3-heredoc-write-text", "python3 - <<'EOF'\nfrom pathlib import Path\nPath('plan/post-release/engineering/spec-x.md').write_text('x')\nEOF", true},
		{"python3.12-os-replace", `python3.12 -c "import os; os.replace('scratch/x','ai/rules/commands.md')"`, true},
		{"python-shutil-copy", `python -c "import shutil; shutil.copy('x', 'plan/post-release/engineering/spec-x.md')"`, true},
		{"node-write-file-sync", `node -e "require('fs').writeFileSync('plan/post-release/engineering/spec-x.md', 'x')"`, true},
		{"node-append-file-sync", `node -e "require('fs').appendFileSync('ai/rules/commands.md', 'x')"`, true},
		{"perl-open-truncate-mode", `perl -e 'open(my $f, ">", "plan/post-release/engineering/spec-x.md"); print $f "x"'`, true},
		{"python3-read-plan", `python3 -c "print(open('plan/post-release/engineering/spec-x.md').read())"`, false},
		{"python3-read-ai-rules", `python3 -c "print(open('ai/rules/commands.md').read())"`, false},
		{"node-read-plan", `node -e "console.log(require('fs').readFileSync('plan/post-release/engineering/spec-x.md', 'utf8'))"`, false},
		{"python3-write-admitted", `ZE_ADMIT_GOVERNED_WRITE="reads plan/, writes scratch" python3 -c "open('plan/post-release/engineering/spec-x.md','w').write('x')"`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			code, _, message := runHook(t, root, "pretool-bash", map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": test.command},
			})
			refused := strings.Contains(message, "shell write to plan/ or ai/rules/")
			if refused != test.blocked {
				t.Fatalf("command %q: refused = %v (code %d), want %v: %s",
					test.command, refused, code, test.blocked, message)
			}
			if test.blocked && code != 2 {
				t.Fatalf("command %q: code = %d, want 2", test.command, code)
			}
		})
	}
}

// TestLossyPipeReadsTheTwoWordArea drives the pretool-bash hook with one piped
// command for each side of the area boundary. The method is the hook's own
// entry point, so the tokenizer, the areas' declarations (leroot.HeavyLine)
// and bashLossyPipe are judged together. heavy_declared_test.go links the
// areas these rows name, and stands in for `test unit`.
//
// It exists because `le verify-status` became `le verify status` when the
// commands were grouped, and the guard read only the first word: a certificate
// read piped into `tail` was refused with the message the verification gate
// owns, while nothing in the tree said the area had changed meaning.
func TestLossyPipeReadsTheTwoWordArea(t *testing.T) {
	tests := []struct {
		name    string
		command string
		blocked bool
	}{
		{"verify-gate", `./le verify current | tail -5`, true},
		{"verify-lint", `./le go lint run | grep issues`, true},
		{"verify-deps", `./le verify deps unit-cached | head -20`, true},
		{"verify-status", `./le verify status check | tail -1`, false},
		{"verify-summary", `./le verify summary record | head -2`, false},
		{"ze-le-verify-gate", `ze le verify current | tail -5`, true},
		{"ze-le-verify-status", `ze le verify status check | tail -1`, false},
		{"functional-run", `./le test functional gating | tail -5`, true},
		{"functional-listing", `./le test functional | head -20`, false},
		{"functional-listing-redirected", `./le test functional 2>&1 | head -20`, false},
		{"functional-run-redirected", `./le test functional gating 2>&1 | tail -5`, true},
		{"unit-run", `./le test unit all | tail -5`, true},
		{"unit-listing", `./le test unit | head -20`, false},
		{"integration-run", `./le test integration all | tail -5`, true},
		{"qemu-run", `./le test qemu all | tail -5`, true},
		{"go-other", `./le go extract symbols | head -5`, false},
		{"verify-gate", `./le verify worktree | grep issues`, true},
		{"verify-changed", `./le verify changed | tail -5`, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			code, _, message := runHook(t, root, "pretool-bash", map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": test.command},
			})
			refused := strings.Contains(message, "piping an expensive command's output")
			if refused != test.blocked {
				t.Fatalf("%q: refused = %t code = %d, want refused %t: %s",
					test.command, refused, code, test.blocked, message)
			}
		})
	}
}

// rawRefusalOf drives one Bash payload through the hook's Run, as a session's
// call reaches it, and answers the exit code and the refusal text.
func rawRefusalOf(t *testing.T, command string) (int, string) {
	t.Helper()
	code, _, message := runHook(t, t.TempDir(), "pretool-bash", map[string]any{
		"tool_name":  "Bash",
		"tool_input": map[string]any{"command": command},
	})
	return code, message
}

// TestRawGoTestRefusalNamesTheShortAction is the replacement the raw-job
// refusal writes for a raw go test it can express exactly (AC-7).
//
// VALIDATES: through the hook's Run, a raw go test is refused with exit 2 and
// its Use line is the short package action with each of the caller's packages
// after `path`, in order, and the caller's -run value as `run <regex>`, quoted
// when the shell would read it otherwise. `-race` is dropped because the
// action always sets it.
// PREVENTS: the refusal teaching the tagless long form for the run an agent
// types most, which compiles out every feature-tagged test.
func TestRawGoTestRefusalNamesTheShortAction(t *testing.T) {
	tests := []struct {
		name    string
		command string
		use     string
	}{
		{"one-package", `go test ./internal/x/`, "./le test unit pkg path ./internal/x/"},
		{"two-packages", `go test ./internal/x/ ./internal/y/...`,
			"./le test unit pkg path ./internal/x/ path ./internal/y/..."},
		{"run-separate", `go test -run TestX ./internal/x/`, "./le test unit pkg path ./internal/x/ run TestX"},
		{"run-joined", `go test -run=TestX ./internal/x/`, "./le test unit pkg path ./internal/x/ run TestX"},
		{"run-quoted", `go test -run '^TestX$' ./internal/x/`, "./le test unit pkg path ./internal/x/ run '^TestX$'"},
		{"race-dropped", `go test -race ./internal/x/`, "./le test unit pkg path ./internal/x/"},
		{"import-path", `go test github.com/ze-software/ze/internal/x`,
			"./le test unit pkg path github.com/ze-software/ze/internal/x"},
		{"after-a-reader", `git status && go test ./internal/x/`, "./le test unit pkg path ./internal/x/"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			code, message := rawRefusalOf(t, test.command)
			if code != 2 {
				t.Fatalf("%q: code %d, want 2: %s", test.command, code, message)
			}
			if !strings.Contains(message, "  -- Use: "+test.use+"\n") {
				t.Errorf("%q: the refusal does not use %q: %s", test.command, test.use, message)
			}
			if strings.Contains(message, "./le job run label unit-pkg") {
				t.Errorf("%q: the refusal still teaches the long form: %s", test.command, message)
			}
		})
	}
}

// TestRawGoVetIsRefusedNamingTheShortAction is the raw go vet AC-7 adds.
//
// VALIDATES: a raw go vet is refused with exit 2 and its Use line is the
// short action with `vet`, and a go vet the action cannot express (a flag)
// keeps the long form under the vet-pkg label with the short form named.
// `ZE_ADMIT_RAW` with a reason passes, and a go vet a reader names is text.
// PREVENTS: a raw go vet reaching the box unadmitted, which nothing refused
// before.
func TestRawGoVetIsRefusedNamingTheShortAction(t *testing.T) {
	tests := []struct {
		name    string
		command string
		code    int
		want    []string
	}{
		{"one-package", `go vet ./internal/x/`, 2, []string{"  -- Use: ./le test unit pkg path ./internal/x/ vet\n"}},
		{"two-packages", `go vet ./internal/x/ ./internal/y/`, 2,
			[]string{"  -- Use: ./le test unit pkg path ./internal/x/ path ./internal/y/ vet\n"}},
		{"a-flag", `go vet -printf=false ./internal/x/`, 2, []string{
			"  -- Use: ./le job run label vet-pkg quiet command go vet -printf=false ./internal/x/\n",
			"takes no other flag: ./le test unit pkg path <package> vet\n"}},
		{"admitted-raw", `ZE_ADMIT_RAW="one vet of a fixture" go vet ./internal/x/`, 0, nil},
		{"a-reader", `grep -n "go vet ./internal/x/" f`, 0, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			code, message := rawRefusalOf(t, test.command)
			if code != test.code {
				t.Fatalf("%q: code %d, want %d: %s", test.command, code, test.code, message)
			}
			if test.code == 0 {
				return
			}
			if !strings.Contains(message, "`go vet` run raw, outside job admission") {
				t.Errorf("%q: not the raw-job refusal: %s", test.command, message)
			}
			for _, want := range test.want {
				if !strings.Contains(message, want) {
					t.Errorf("%q: the refusal lacks %q: %s", test.command, want, message)
				}
			}
		})
	}
}

// TestRawGoTestWithAnotherFlagKeepsTheLongForm is the survivor of AC-7: a go
// test the short action cannot express keeps child 1's long admitted form.
//
// VALIDATES: one row per class the action cannot carry (a flag it does not
// supply, a -run value that opens with a dash, a value with a single quote,
// no package, the whole tree, an assignment, a launcher, a directory change)
// answers exit 2, a Use line that is the long admitted form of everything the
// caller typed (an assignment through env, a launcher as typed, the directory
// the line's literal `cd` changes reach as `env -C`, which holds no separator
// the hook's split would cut at), and one line naming the short action.
// PREVENTS: a suggestion that silently drops a flag, an assignment, a
// launcher or a directory change the caller typed, which would run a
// different test than the one typed (review I1).
func TestRawGoTestWithAnotherFlagKeepsTheLongForm(t *testing.T) {
	tests := []struct {
		name    string
		command string
		use     string
	}{
		{"verbose", `go test -v ./internal/x/`, "go test -v ./internal/x/"},
		{"count", `go test -count=1 ./internal/x/`, "go test -count=1 ./internal/x/"},
		{"bench", `go test -bench . ./internal/x/`, "go test -bench . ./internal/x/"},
		{"compile-only", `go test -c ./internal/x/`, "go test -c ./internal/x/"},
		{"cover", `go test -cover ./internal/x/`, "go test -cover ./internal/x/"},
		{"json", `go test -json ./internal/x/`, "go test -json ./internal/x/"},
		{"args", `go test ./internal/x/ -args -update`, "go test ./internal/x/ -args -update"},
		{"tags", `go test -tags ze_bgp ./internal/x/`, "go test -tags ze_bgp ./internal/x/"},
		{"run-twice", `go test -run A -run B ./internal/x/`, "go test -run A -run B ./internal/x/"},
		{"run-dash", `go test -run=-x ./internal/x/`, "go test -run=-x ./internal/x/"},
		{"run-single-quote", `go test -run "it's" ./internal/x/`, `go test -run 'it'\''s' ./internal/x/`},
		{"no-package", `go test`, "go test"},
		{"whole-tree", `go test ./...`, "go test ./..."},
		{"assignment", `GOFLAGS=-count=1 go test ./internal/x/`, "env GOFLAGS=-count=1 go test ./internal/x/"},
		{"launcher", `timeout 60 go test ./internal/x/`, "timeout 60 go test ./internal/x/"},
		{"directory-change", `cd internal && go test ./x/`, "env -C internal go test ./x/"},
		{"two-directory-changes", `cd internal && cd le; go test ./x/`, "env -C internal/le go test ./x/"},
		{"absolute-directory-change", `cd internal && cd /srv/ze && go test ./x/`, "env -C /srv/ze go test ./x/"},
		{"directory-change-and-assignment", `cd internal && GOFLAGS=-count=1 go test ./x/`,
			"env -C internal GOFLAGS=-count=1 go test ./x/"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			code, message := rawRefusalOf(t, test.command)
			if code != 2 {
				t.Fatalf("%q: code %d, want 2: %s", test.command, code, message)
			}
			if !strings.Contains(message, "  -- Use: ./le job run label unit-pkg quiet command "+test.use+"\n") {
				t.Errorf("%q: the refusal lacks the long form of %q: %s", test.command, test.use, message)
			}
			if !strings.Contains(message, "takes no other flag: ./le test unit pkg path <package> [run <regex>]\n") {
				t.Errorf("%q: the refusal does not name the short action: %s", test.command, message)
			}
		})
	}
}

// TestLossyPipeRefusalNamesTheQuietAdmittedForm is the command the
// piped-command refusal teaches (AC-12).
//
// VALIDATES: the refusal shows the caller's own command, its assignments,
// launchers and redirections removed, in the quiet admitted form, and a
// verification command gets the scoped package run instead.
// PREVENTS: the refusal advising a redirect or a tee into a scratch path,
// which ai/rules/commands.md forbids, and telling an agent to run any `./le
// verify` command, which no agent runs (ai/META-DECISIONS.md).
func TestLossyPipeRefusalNamesTheQuietAdmittedForm(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    []string
	}{
		{"go-test", `go test -run TestX ./internal/x/ | tail -5`,
			[]string{"./le job run label unit-pkg quiet command go test -run TestX ./internal/x/\n", "./le test unit pkg path <package>"}},
		// Review I1: a quoted argument holding a bar or a space is advised as
		// the same one argument, the package kept.
		{"quoted-alternation", `go test -run 'TestA|TestB' ./internal/x/ | tail -5`,
			[]string{"./le job run label unit-pkg quiet command go test -run 'TestA|TestB' ./internal/x/\n"}},
		// Review I2: the expensive command advised is the one the filter
		// reads, not the first of the line.
		{"filter-in-a-later-statement", `go test ./a > /dev/null; go test ./b | tail -5`,
			[]string{"./le job run label unit-pkg quiet command go test ./b\n"}},
		{"quoted-space", `go test -run 'Test A$' ./internal/x/ | tail -5`,
			[]string{"./le job run label unit-pkg quiet command go test -run 'Test A$' ./internal/x/\n"}},
		{"go-test-assignment-and-redirect", `GOFLAGS=-count=1 go test ./internal/x/ 2>&1 | grep FAIL`,
			[]string{"./le job run label unit-pkg quiet command go test ./internal/x/\n"}},
		{"lint", `golangci-lint run ./internal/x/ | head -20`,
			[]string{"./le job run label lint quiet command golangci-lint run ./internal/x/\n"}},
		{"le-suite", `./le test functional gating | tail -5`,
			[]string{"./le job run label le-test quiet command ./le test functional gating\n"}},
		{"verify", `./le verify changed | tail -5`,
			[]string{"./le test unit pkg path <package>", "GitHub CI verifies a pushed commit"}},
		{"ze-le-verify", `ze le verify current | tail -5`,
			[]string{"./le test unit pkg path <package>"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			refusal := guardVerdict(bashLossyPipe, t.TempDir(), test.command)
			if refusal == nil || refusal.code != 2 {
				t.Fatalf("%q: verdict %+v, want the piped-command refusal", test.command, refusal)
			}
			for _, want := range test.want {
				if !strings.Contains(refusal.message, want) {
					t.Errorf("%q: the refusal lacks %q: %s", test.command, want, refusal.message)
				}
			}
			for _, banned := range []string{"tee ", `> "$dir`, "le verify", "?"} {
				if strings.Contains(refusal.message, banned) {
					t.Errorf("%q: the refusal holds %q: %s", test.command, banned, refusal.message)
				}
			}
		})
	}
}

// TestSpecValidationReachesEveryReleaseBucket is the fail-open the release
// buckets created.
//
// VALIDATES: a spec in each declared current category is validated.
// PREVENTS: the silent version of no validation at all. The predicate was a
// regex spelling plan/ alone, and a path it did not match returned 0 with no
// output, so this hook reported success over every spec in two of the three
// buckets. The refusal below is what proves the hook READ the file.
func TestSpecValidationReachesEveryReleaseBucket(t *testing.T) {
	for _, bucket := range specpath.Dirs() {
		t.Run(bucket, func(t *testing.T) {
			root := t.TempDir()
			body := strings.Replace(specFixture("internal/component/bgp/reactor/peer.go"),
				"- [ ] `internal/component/bgp/reactor/peer.go`", "It was all read carefully.", 1)
			path := filepath.Join(root, filepath.FromSlash(bucket), "spec-kind.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, message := runHook(t, root, "validate-spec", map[string]any{
				"tool_name":  "Edit",
				"tool_input": map[string]any{"file_path": path, "new_string": "x"},
			})
			if !strings.Contains(message, "Current Behavior section must list") {
				t.Fatalf("a spec under %s was written with no validation: %q", bucket, message)
			}
		})
	}
}

// TestReadingAnAbsentArtifactMaterializesItBeforeTheCommandRuns drives the read
// half of the derived-artifact loop.
//
// A session's edits leave the artifact absent, so the grep that follows would
// read nothing. The hook runs BEFORE the command, which is what makes the
// rebuild reach the command rather than the one after it.
func TestReadingAnAbsentArtifactMaterializesItBeforeTheCommandRuns(t *testing.T) {
	root := derivedFixture(t)
	mapPath := filepath.Join(root, "ai", "PACKAGE-MAP.md")
	if err := os.Remove(mapPath); err != nil {
		t.Fatalf("clear the fixture map: %v", err)
	}

	payload := Payload{
		ToolName:  "Bash",
		ToolInput: map[string]any{"command": "grep -n 'internal/core/x' ai/PACKAGE-MAP.md"},
	}
	code, message, found := Probe("preMaterializeDerived", payload, root)
	if !found {
		t.Fatal("preMaterializeDerived is not registered in nativeHookActions")
	}
	if code != 0 {
		t.Fatalf("the hook refused a grep of a registered artifact: %d %s", code, message)
	}

	body, err := os.ReadFile(mapPath) //nolint:gosec // a fixture path this test built under t.TempDir()
	if err != nil {
		t.Fatalf("the artifact the command names was not built: %v", err)
	}
	if !strings.Contains(string(body), "internal/core/x") {
		t.Errorf("the rebuilt map does not describe the fixture tree: %s", body)
	}
}

// TestArtifactWholeAsksADirectoryArtifactRatherThanStattingIt drives the
// decision the rebuild turns on, over each shape an artifact has.
//
// VALIDATES: an absent path is not whole; a present file with no question of
// its own is; a present DIRECTORY is whole only when its own Complete says the
// run that wrote it finished.
// PREVENTS: the read a stat licenses. A directory exists from the first of its
// files, so a run that stopped half way leaves one that is present and short,
// and the command that follows takes a partial set for the whole answer.
// test/runner/le-rfc-ledger-is-derived.ci drives the same decision through the
// shipped binary, over the real RFC generator.
func TestArtifactWholeAsksADirectoryArtifactRatherThanStattingIt(t *testing.T) {
	root := t.TempDir()
	writeHookFixture(t, root, "family/page.md", "# page\n")
	writeHookFixture(t, root, "family/members/one.md", "# one\n")

	file := derived.Artifact{Path: "family/page.md", Feeds: neverFeeds, Rebuild: neverRebuilds}
	absent := derived.Artifact{Path: "family/gone.md", Feeds: neverFeeds, Rebuild: neverRebuilds}
	finished := derived.Artifact{Path: "family/members", Feeds: neverFeeds, Rebuild: neverRebuilds,
		Complete: func(_ string) bool { return true }}
	unfinished := derived.Artifact{Path: "family/members", Feeds: neverFeeds, Rebuild: neverRebuilds,
		Complete: func(_ string) bool { return false }}

	for _, row := range []struct {
		name     string
		artifact derived.Artifact
		want     bool
	}{
		{"absent", absent, false},
		{"a present file answers its own presence", file, true},
		{"a finished directory", finished, true},
		{"a directory no run finished", unfinished, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			whole, err := row.artifact.Whole(root)
			if err != nil {
				t.Fatalf("Whole(%s): %v", row.artifact.Path, err)
			}
			if whole != row.want {
				t.Errorf("Whole(%s) = %v, want %v", row.artifact.Path, whole, row.want)
			}
		})
	}
}

func neverFeeds(_, _ string) bool { return false }

func neverRebuilds(_ string) error {
	return errors.New("BUG: this fixture's artifact is never rebuilt")
}

// TestMaterializingLeavesAPresentArtifactAlone is the other polarity: a read
// must not WRITE.
//
// A check that rewrote the artifact on every read would mutate the tree for
// every grep in a session, which is the `check-mode-mutates-the-tree` failure
// under a new name. The modification time is the assertion, because a rewrite
// with identical content is still a write.
func TestMaterializingLeavesAPresentArtifactAlone(t *testing.T) {
	root := derivedFixture(t)
	before := artifactStamp(t, root, "ai/PACKAGE-MAP.md")

	payload := Payload{
		ToolName:  "Bash",
		ToolInput: map[string]any{"command": "grep -n 'internal/core/x' ai/PACKAGE-MAP.md"},
	}
	code, message, found := Probe("preMaterializeDerived", payload, root)
	if !found {
		t.Fatal("preMaterializeDerived is not registered in nativeHookActions")
	}
	if code != 0 {
		t.Fatalf("the hook refused a grep of a present artifact: %d %s", code, message)
	}

	if now := artifactStamp(t, root, "ai/PACKAGE-MAP.md"); !now.Equal(before) {
		t.Errorf("reading the artifact rewrote it: %v then %v", before, now)
	}
}

// TestAGrepOverTheDirectoryMaterializesTheArtifact covers the command form a
// session actually types when it does not know which index holds the answer.
//
// `grep -rn X ai/` names every artifact without spelling one, so a check that
// matches the full path alone rebuilds nothing and the recursive grep walks a
// directory the artifacts are missing from. What comes back is "no match",
// which is a wrong answer wearing the shape of a right one.
func TestAGrepOverTheDirectoryMaterializesTheArtifact(t *testing.T) {
	root := derivedFixture(t)
	mapPath := filepath.Join(root, "ai", "PACKAGE-MAP.md")
	if err := os.Remove(mapPath); err != nil {
		t.Fatalf("clear the fixture map: %v", err)
	}

	payload := Payload{
		ToolName:  "Bash",
		ToolInput: map[string]any{"command": "grep -rn 'internal/core/x' ai/"},
	}
	code, message, found := Probe("preMaterializeDerived", payload, root)
	if !found {
		t.Fatal("preMaterializeDerived is not registered in nativeHookActions")
	}
	if code != 0 {
		t.Fatalf("the hook refused a recursive grep of the artifact directory: %d %s", code, message)
	}
	if _, err := os.Stat(mapPath); err != nil {
		t.Errorf("a grep of the directory holding the artifact built nothing: %v", err)
	}
}

// TestBashHookReadsNoHarnessFile proves the pretool hook holds no admission
// of a harness FILE: every harness command is `le test <name>` and no harness
// binary exists (D-8), so a command line that names one of the retired file
// names is not refused as the functional runner. That is also what ended the
// false positive on a grep or a heredoc that merely mentions the name
// (plan/journal/gate-fires-outside-its-population.md). The subject-first
// `le test <suite>` spellings still count as expensive.
//
// VALIDATES: D-8, the hook's harness-file admission is gone.
// PREVENTS: a text search for the retired name refused as a raw test run.
func TestBashHookReadsNoHarnessFile(t *testing.T) {
	refused := func(command string) bool {
		return bashRawHeavy(context{input: map[string]any{"command": command}}) != nil
	}
	for _, command := range []string{
		"grep -n 'le-test bgp' internal/le/hookruntime/bash.go",
		"ze-test bgp plugin 42",
	} {
		if refused(command) {
			t.Errorf("%q was refused as a raw harness run", command)
		}
	}

	for _, command := range []string{
		"./le test functional gating",
		"./le test integration interop",
		"./le test qemu run",
		"./le test unit all",
	} {
		if !commandExpensive(commandSegments(command)[0]) {
			t.Errorf("%q is not read as expensive", command)
		}
	}
	for _, command := range []string{"./le test functional", "./le test unit", "./le test"} {
		if commandExpensive(commandSegments(command)[0]) {
			t.Errorf("the listing %q is read as expensive", command)
		}
	}
}

// TestBashHookReadsHarnessSuitesAsHeavy proves the lossy-pipe refusal reads a
// harness runner as heavy and a helper tool as light, from the registration
// alone: `test bgp` and `test ospf` register their run as admitted
// (harnesstool.RunnerAnswer, SuiteAnswer), `test peer` and `mock rpki` do not.
// It drives bashLossyPipe, the hook's own entry point, over the command text.
//
// VALIDATES: AC-45, the hook half.
// PREVENTS: a suite piped through grep judged by its truncated output, or a
// helper tool's output refused as if it were a suite run.
func TestBashHookReadsHarnessSuitesAsHeavy(t *testing.T) {
	refused := func(command string) bool {
		return bashLossyPipe(context{input: map[string]any{"command": command}}) != nil
	}
	for _, name := range []string{"bgp", "ospf"} {
		if !leroot.Admits("test " + name) {
			t.Fatalf("test %s is not registered as admitted", name)
		}
		command := "./le test " + name + " plugin 42 | grep x"
		if !refused(command) {
			t.Errorf("%q was not refused: a runner area is heavy", command)
		}
	}
	for _, name := range []string{"test peer", "mock rpki"} {
		if leroot.Admits(name) {
			t.Fatalf("%s, a helper tool, is registered as admitted", name)
		}
		if !leroot.Forwards(name) {
			t.Fatalf("%s is not registered, so this case proves nothing", name)
		}
		command := "./le " + name + " --help | grep x"
		if refused(command) {
			t.Errorf("%q was refused: a helper tool is not heavy", command)
		}
	}
}

// testDeletionAsked drives the pretool-bash hook with one command and reports
// whether the test-deletion check asked about it.
func testDeletionAsked(t *testing.T, command string) (bool, string) {
	t.Helper()
	_, _, message := runHook(t, t.TempDir(), "pretool-bash", map[string]any{
		"tool_name":  "Bash",
		"tool_input": map[string]any{"command": command},
	})
	return strings.Contains(message, "Test deletion - the agent cannot approve it"), message
}

// TestTestDeletionFixNamesThePathAndTheRoute is review N1.
//
// VALIDATES: an rm of a test path is refused with a fix line naming that
// path after `remove`; a git checkout that discards test changes is told to
// leave them, never to `remove` the file; the header no longer asks for an
// approval the body says the agent cannot give.
// PREVENTS: a placeholder fix for a path the hook already knows, and a
// deletion route advised for a discard.
func TestTestDeletionFixNamesThePathAndTheRoute(t *testing.T) {
	asked, message := testDeletionAsked(t, "rm internal/x/a_test.go")
	if !asked {
		t.Fatalf("rm of a test path was not refused: %s", message)
	}
	if !strings.Contains(message, "./le commit create ... remove internal/x/a_test.go") {
		t.Errorf("the fix does not name the path: %s", message)
	}
	asked, message = testDeletionAsked(t, "git checkout -- internal/x/a_test.go")
	if !asked {
		t.Fatalf("a discard of test changes was not refused: %s", message)
	}
	if strings.Contains(message, "remove ") {
		t.Errorf("a discard is advised as a removal: %s", message)
	}
	if !strings.Contains(message, "leave the changes in place") {
		t.Errorf("the discard refusal does not say to keep the changes: %s", message)
	}
	if strings.Contains(message, "user approval required") {
		t.Errorf("the header still asks for an approval: %s", message)
	}
}

// TestTestDeletionAsksOnlyForATestPath drives the pretool-bash hook with lines
// that delete a test and lines that do not. The method is the hook entry point,
// so the word split, the delete detection and the path test are judged together.
//
// It exists because the check matched regexps across the whole line: an
// `rm -rf bin/le-hookchk` followed by a `git status` that named
// docs/architecture/testing was asked about as a recursive test deletion. The
// fix narrows what a test PATH is, and the guard judges each simple command by
// what it deletes (TestTestDeletionJudgesEachCommandByWhatItDeletes), so every
// way of reaching an rm of a test, through eval, a loop, a brace group, a
// redirect, a launcher, xargs or a shell handed a line, is still asked about.
func TestTestDeletionAsksOnlyForATestPath(t *testing.T) {
	allowed := []string{
		`cd /Users/thomas/Code/github.com/ze-software/ze/main; rm -rf bin/le-hookchk; git status --short internal/le/commit internal/le/hookruntime docs/contributing/navigating-the-code.md docs/architecture/testing/verify-freshness-scope.md | cat; git diff --stat docs/contributing/navigating-the-code.md docs/architecture/testing/verify-freshness-scope.md`,
		`rm -rf bin/le-latest`,
		`rm -rf docs/architecture/testing/old`,
		`rm -f bin/x && go test ./internal/foo`,
		`rm -rf test/draft/wip.ci`,
		`echo 'rm internal/foo/foo_test.go'`,
		`rm -f bin/x # test/old`,
		`echo 'an unclosed quote with no delete`,
	}
	for _, command := range allowed {
		if asked, message := testDeletionAsked(t, command); asked {
			t.Errorf("%q was asked about as a test deletion: %s", command, message)
		}
	}
	asked := []string{
		`rm -rf internal/foo/foo_test.go`,
		`rm -r test/x`,
		`rm -r test/`,
		`rm -r testdata`,
		`ls; rm internal/x/testdata/y`,
		`rm 'a b_test.go'`,
		`rm "test/plugin/x.ci"`,
		`git rm test/editor/y.et`,
		`git -C /repo rm --cached internal/foo/foo_test.go`,
		`LC_ALL=C rm internal/foo/foo_test.go`,
		`rm -rf bin/x && rm -rf internal/foo/testdata`,
		`(cd internal && rm x/foo_test.go)`,
		`find . -name '*_test.go' | xargs rm`,
		`find internal -name '*_test.go' -exec rm {} +`,
		`sudo /bin/rm -rf /repo/test/x`,
		`git checkout -- internal/foo/foo_test.go`,
		`rm 'unclosed_quote`,
		`rm bin/x \`,
		// A command's words cannot tell a named rm from one a launcher runs,
		// so a command naming rm is judged as deleting, with what its
		// pipeline feeds it.
		`grep -n rm internal/foo/foo_test.go`,
		`git log -- internal/foo/foo_test.go | grep rm`,
		// Ways of reaching an rm that a per-command parser missed.
		`eval rm internal/x/foo_test.go`,
		`if true; then rm internal/x/foo_test.go; fi`,
		`for f in internal/x/*_test.go; do rm "$f"; done`,
		`{ rm internal/x/foo_test.go; }`,
		`! rm internal/x/foo_test.go`,
		`rm internal/x/foo_test.go>/dev/null`,
		`rm 2>&1 internal/x/foo_test.go`,
		`rm -r internal/foo/*test*`,
		`find internal -name '*_test.go' -delete`,
		// Inside internal/ or test/, a directory whose name contains "test".
		`rm -rf internal/component/cli/testing`,
		`rm -rf internal/component/web/testing`,
		`rm -rf internal/le/chaos/selftest`,
		`rm -rf /repo/internal/le/chaos/selftest`,
		// A quoted rm is still the rm the shell runs.
		`'rm' internal/x/foo_test.go`,
		`"rm" -rf internal/component/cli/testing`,
	}
	for _, command := range asked {
		if asked, message := testDeletionAsked(t, command); !asked {
			t.Errorf("%q was not asked about as a test deletion: %s", command, message)
		}
	}
}

// TestTestDeletionJudgesOnlyTheArgumentsOfAPlainRm drives the pretool-bash
// hook with lines whose rm is a plain command beside other commands (AC-14).
//
// VALIDATES: only what an rm reaches is judged, so a scratch delete beside a
// read of a test file passes, a delete whose operand the line does not give
// passes beside a test path another command names, and a plain rm of a test
// is still refused.
// PREVENTS: the per-command reading losing a delete it cannot see in the rm
// itself: a variable the line gives a test path, a substitution naming one,
// find, xargs, a loop, eval, a shell handed a string, a cd, and a reader
// naming rm each still reach the test path.
func TestTestDeletionJudgesOnlyTheArgumentsOfAPlainRm(t *testing.T) {
	allowed := []string{
		`rm -f tmp/session/2026-11-11-021635/scratch/out.log && grep x internal/a_test.go`,
		`rm -f bin/x; cat internal/foo/foo_test.go`,
		`rm -f bin/x && ls test/plugin`,
		`rm -f bin/x bin/y && wc -l internal/foo/foo_test.go | sort`,
		// The test path is grep's or cat's argument, and the rm's operand
		// is a name the line never gives a value or a file it reads.
		`rm -f "$f" && grep x internal/a_test.go`,
		`rm -f $(cat list) && grep x internal/a_test.go`,
		`rm -f x && cat a > internal/a_test.go`,
	}
	for _, command := range allowed {
		if asked, message := testDeletionAsked(t, command); asked {
			t.Errorf("%q was refused as a test deletion: %s", command, message)
		}
	}
	refused := []string{
		`rm -f bin/x && rm internal/a_test.go`,
		`f=internal/a_test.go; rm -f "$f" && grep x internal/a_test.go`,
		`rm -f $(ls internal/*_test.go) && grep x a`,
		`rm -f x && find internal -name '*_test.go' -delete`,
		`rm -f x && find . -name '*_test.go' | xargs rm`,
		`rm -f x; for f in internal/a_test.go; do rm "$f"; done`,
		`rm -f x && eval rm internal/a_test.go`,
		`rm -f x && bash -c 'rm internal/a_test.go'`,
		`rm -f x && cd internal/x_test_dir && rm a.go`,
		`rm -f x && grep -n rm internal/a_test.go`,
		`rm -f x && git rm internal/a_test.go`,
	}
	for _, command := range refused {
		if asked, message := testDeletionAsked(t, command); !asked {
			t.Errorf("%q was not refused as a test deletion: %s", command, message)
		}
	}
}

// commitAndRunScript is the line a session runs to commit through `./le
// commit create` and its printed script in one call: the test paths are
// `file` operands of `./le commit create`, and the one rm removes the spent
// script and message the line read from the output.
const commitAndRunScript = `./le commit create subject "rfc: implemented" body "b" file internal/le/rfc/implemented.go file internal/le/rfc/implemented_test.go file internal/le/site/owner_rulings_test.go > tmp/session/x/scratch/cc.txt 2>&1; S=$(grep -o '^script=.*' tmp/session/x/scratch/cc.txt | cut -d= -f2); M=$(grep -o '^message=.*' tmp/session/x/scratch/cc.txt | cut -d= -f2); if [ -n "$S" ]; then bash "$S" 2>&1 | tail -3; rm -f "$S" "$M"; else head -40 tmp/session/x/scratch/cc.txt; fi`

// TestTestDeletionJudgesEachCommandByWhatItDeletes drives the pretool-bash
// hook with lines where a test path is an argument of one command and a
// delete is another command of the same line.
//
// VALIDATES: a test path counts only when a deleting command reaches it: as
// its own word, through a name the line gives a value (an assignment, a `for`
// loop), through a substitution or an earlier pipeline stage, under a
// directory the line changes to, or in a line handed to a shell. A path that
// is only an argument of another command passes, so committing test files
// and removing the spent commit script in one line passes, and the same line
// with an rm of a test anywhere in it is refused.
// PREVENTS: the false refusal of the commit line (2026-11-23), and the
// per-command reading dropping a delete the line-wide check caught.
func TestTestDeletionJudgesEachCommandByWhatItDeletes(t *testing.T) {
	allowed := []string{
		commitAndRunScript,
		`git ls-tree HEAD internal/a_test.go | git update-index --index-info; rm -f tmp/commit-x.index`,
		`for f in internal/a_test.go internal/b_test.go; do grep -c x "$f"; done; rm -f tmp/session/x/scratch/out.log`,
		`rm -f tmp/session/x/scratch/out.log && mv test/draft/plugin/a.ci test/plugin/a.ci`,
		"cat >> tmp/session/x/scratch/state.md <<'EOF'\nran rm on internal/a_test.go\nEOF",
		"./le commit create subject s body-file - file internal/a_test.go <<'EOF'\nze data rm\nEOF",
		`( rm -f scratch ); grep x internal/a_test.go`,
		`cd x && rm -f scratch && grep x internal/a_test.go`,
	}
	for _, command := range allowed {
		if asked, message := testDeletionAsked(t, command); asked {
			t.Errorf("%q was refused as a test deletion: %s", command, message)
		}
	}
	refused := []string{
		commitAndRunScript + `; rm internal/le/rfc/implemented_test.go`,
		strings.Replace(commitAndRunScript, `rm -f "$S" "$M"`, `rm -f "$S" "$M" internal/le/site/owner_rulings_test.go`, 1),
		`S=internal/le/rfc/implemented_test.go; ./le commit create subject s file a.go; rm -f "$S"`,
		`T=internal/le/rfc; S="$T"/implemented_test.go; rm -f "$S"`,
		`M=$(ls internal/x/*_test.go); rm $M`,
		`for f in internal/a_test.go; do :; done; rm -f $f`,
		`ls internal/x/*_test.go | xargs -r rm -f`,
		`xargs rm <<< internal/x/foo_test.go`,
		"xargs rm <<EOF\ninternal/x/foo_test.go\nEOF",
		`( rm -f internal/a_test.go ); grep x b`,
		`cd test && rm -rf plugin`,
		`bash -c 'rm internal/x/foo_test.go'`,
		`sh -c "eval 'rm internal/x/foo_test.go'"`,
		"bash -s <<'EOF'\nrm -f internal/x/foo_test.go\nEOF",
		"cat <<EOF\n$(rm internal/x/foo_test.go)\nEOF",
		`echo "$(rm -f internal/x/foo_test.go)"`,
	}
	for _, command := range refused {
		if asked, message := testDeletionAsked(t, command); !asked {
			t.Errorf("%q was not refused as a test deletion: %s", command, message)
		}
	}
}

// TestTestDeletionRefusalNamesTheNextAction is what the test-deletion refusal
// tells an agent to do (AC-15).
//
// VALIDATES: the refusal says the agent cannot approve the deletion, names
// the commit route for a tracked test with the real path an rm reaches (the
// placeholder only when the line names no path), tells a git checkout --
// discard to leave the changes in place with no remove route, and sends
// anything else to the main thread (review N1).
// PREVENTS: a refusal that ends in a question an agent cannot answer, hides
// the path it knows, or advises deleting a file whose changes were discarded.
func TestTestDeletionRefusalNamesTheNextAction(t *testing.T) {
	for _, row := range []struct {
		command string
		want    []string
		banned  []string
	}{
		{`rm internal/x/foo_test.go`, []string{"./le commit create ... remove internal/x/foo_test.go"}, nil},
		{`git checkout -- internal/foo/foo_test.go`,
			[]string{"git checkout -- is forbidden (AGENTS.md): leave the changes in place"}, []string{"remove"}},
		{`rm 'unclosed_quote`, []string{"./le commit create ... remove <path>"}, nil},
	} {
		command := row.command
		refusal := guardVerdict(bashTestDeletion, t.TempDir(), command)
		if refusal == nil || refusal.code != 2 {
			t.Fatalf("%q: verdict %+v, want the test-deletion refusal", command, refusal)
		}
		for _, want := range append([]string{
			"cannot approve that",
			"report the path and the reason to the main thread",
		}, row.want...) {
			if !strings.Contains(refusal.message, want) {
				t.Errorf("%q: the refusal lacks %q: %s", command, want, refusal.message)
			}
		}
		for _, banned := range row.banned {
			if strings.Contains(refusal.message, banned) {
				t.Errorf("%q: the refusal holds %q: %s", command, banned, refusal.message)
			}
		}
		if strings.Contains(refusal.message, "?") {
			t.Errorf("%q: the refusal asks a question: %s", command, refusal.message)
		}
	}
}

// TestSpecValidationRefusesObsoletePlacements ensures an old-layout write is
// refused before it can disappear from current discovery.
func TestSpecValidationRefusesObsoletePlacements(t *testing.T) {
	for _, directory := range []string{"plan", "plan/immediate", "plan/pre-release", "plan/to-review"} {
		root := t.TempDir()
		code, _, message := runHook(t, root, "validate-spec", map[string]any{
			"tool_name":  "Write",
			"tool_input": map[string]any{"file_path": filepath.Join(root, directory, "spec-misplaced.md")},
		})
		if code != 2 || !strings.Contains(message, "obsolete spec directory") {
			t.Fatalf("%s: code %d, message %q", directory, code, message)
		}
	}
}

// guardVerdict runs one Bash guard alone over a command and a checkout root,
// and adds the command to the recorded corpus while collectCorpus runs.
func guardVerdict(check hookCheck, root, command string) *verdict {
	recordCorpusLine(command)
	return check(context{root: root, input: map[string]any{"command": command}})
}

// guardVerdictIn is guardVerdict for a tool call the session runs in cwd, the
// directory the hook envelope names.
func guardVerdictIn(check hookCheck, root, cwd, command string) *verdict {
	recordCorpusLine(command)
	return check(context{root: root, input: map[string]any{"command": command}, payload: Payload{Cwd: cwd}})
}

// goBuildTree writes a module under a fresh root: two library packages and one
// main package, the packages the go build tests name.
func goBuildTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for path, body := range map[string]string{
		"go.mod":          "module example.com/probe\n\ngo 1.24\n",
		"internal/x/x.go": "package x\n",
		"internal/y/y.go": "package y\n",
		"cmd/z/main.go":   "package main\n\nfunc main() {}\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// guardRow is one command and whether the guard named must refuse it.
type guardRow struct {
	guard   string
	check   hookCheck
	command string
	refused bool
}

// judgeGuardRows runs each row's guard alone over the row's command.
func judgeGuardRows(t *testing.T, root string, rows []guardRow) {
	t.Helper()
	for _, row := range rows {
		result := guardVerdict(row.check, root, row.command)
		if (result != nil) != row.refused {
			message := ""
			if result != nil {
				message = result.message
			}
			t.Errorf("%s: %q refused = %t, want %t: %s", row.guard, row.command, result != nil, row.refused, message)
		}
	}
}

// TestGuardsIgnoreCommandNamesInsideQuotes drives the build, piped-command,
// raw-job and /tmp guards with a quoted grep pattern that names what each guard
// refuses, and with the real command beside it.
//
// VALIDATES: AC-7. A guard lifts its text refusal on a line of readers
// (readerLine), so a name or a separator inside quotes is text there:
// `grep -n -E 'rebuild|go build' le` is a grep.
// PREVENTS: the guards splitting on `|`, `;` and `&&` blind to quotes, or
// matching `go build` anywhere in the text, which refused every search for the
// rule they enforce. Each pass row was refused before phase 2.
func TestGuardsIgnoreCommandNamesInsideQuotes(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `grep -rn "go build" plan/ | head -5`, false},
		{"build", bashRootBuild, `grep -n -E 'rebuild|go build' le`, false},
		{"build", bashRootBuild, `go build ./cmd/z`, true},
		{"build", bashRootBuild, `time go build ./cmd/z`, true},
		{"pipe", bashLossyPipe, `grep -rn "go build" plan/ | head -5`, false},
		{"pipe", bashLossyPipe, `grep -n 'ok | go test ./x | head -5' f`, false},
		{"pipe", bashLossyPipe, `grep -n 'ok | golangci-lint run | head -5' f`, false},
		{"pipe", bashLossyPipe, `go test ./x | tail -5`, true},
		{"pipe", bashLossyPipe, `echo 'a|b'; go test ./x | tail -5`, true},
		{"raw", bashRawHeavy, `grep -n 'ok; go test ./x' f`, false},
		{"raw", bashRawHeavy, `grep -n 'ok | golangci-lint run' f`, false},
		{"raw", bashRawHeavy, `go test ./x`, true},
		{"raw", bashRawHeavy, `echo 'a;b'; go test ./x`, true},
		{"tmp", bashSystemTmp, `grep -n 'writes /tmp/x' f`, false},
		{"tmp", bashSystemTmp, `echo x > /tmp/y`, true},
	})
	code, _, message := runHook(t, root, "pretool-bash", map[string]any{
		"tool_name":  "Bash",
		"tool_input": map[string]any{"command": `grep -n -E 'rebuild|go build' le`},
	})
	if code != 0 {
		t.Errorf("the hook refused a grep for the build rule: code %d: %s", code, message)
	}
}

// TestGuardsJudgeAnUnparsableLineByItsText drives each changed guard with a
// line the bash parse cannot read, an unclosed quote, or a command
// substitution, and with a string handed to another shell.
//
// VALIDATES: AC-8. Such a line is never a reader line, so each guard judges it
// by its text and refuses what it refused before it judged commands.
// PREVENTS: a guard clearing a command it cannot see, which is the failure that
// matters most: a guard that cannot tell where a word ends must not pass it.
func TestGuardsJudgeAnUnparsableLineByItsText(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `grep 'go build x`, true},
		{"build", bashRootBuild, `x="$(go build ./internal/x)"`, true},
		{"build", bashRootBuild, `bash -c 'go build ./cmd/z'`, true},
		{"pipe", bashLossyPipe, `go test ./x | tail -5 'oops`, true},
		{"pipe", bashLossyPipe, `bash -c 'true'; go test ./x | tail -5`, true},
		{"raw", bashRawHeavy, `go test ./x 'oops`, true},
		{"tmp", bashSystemTmp, `grep 'writes /tmp/x`, true},
		{"tmp", bashSystemTmp, `x="$(cat /tmp/x)"`, true},
		{"build", bashRootBuild, "cat <<EOF\nit's\nEOF\ngo build ./cmd/z", true},
	})
}

// TestGuardsSeeACommandHandedToAShell drives the guards with a command string
// handed to a shell in the shapes a fixed pattern missed: options before -c,
// and a path before the shell's name.
//
// VALIDATES: a shell is no reader, so its line keeps each guard's text
// judgment, which reads a guarded name wherever it stands, inside the quotes
// included. A scoped build handed to a shell is refused too: only a line of
// readers and builds is judged by its words.
// PREVENTS: `/bin/bash -c 'go build ./cmd/ze'` passing as one quoted word.
func TestGuardsSeeACommandHandedToAShell(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `bash -o pipefail -c 'go build ./cmd/z'`, true},
		{"build", bashRootBuild, `bash -e -c 'go build ./cmd/z'`, true},
		{"build", bashRootBuild, `/bin/bash -c 'go build ./cmd/z'`, true},
		{"build", bashRootBuild, `eval 'go build ./cmd/z'`, true},
		{"build", bashRootBuild, `bash -c 'go build ./internal/x'`, true},
		{"tmp", bashSystemTmp, `/bin/sh -c 'cat /tmp/x'`, true},
	})
}

// TestGuardsKeepTheTextVerdictOfHead drives the guards with the lines three
// reviews of phase 2 found cleared by an edit to the text judgment: a quoted
// GOFLAGS value, an assignment whose value names ZE_ADMIT_RAW, and a /tmp
// path after a quote that closes or opens part of a word.
//
// VALIDATES: R1 of the phase 2 brief. The text judgment of every guard is the
// one HEAD carried before phase 2, so each line it refused is refused again.
// PREVENTS: a text judgment loosened to clear a quoted name on one line and
// clearing a real violation on another.
func TestGuardsKeepTheTextVerdictOfHead(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		{"raw", bashRawHeavy, `GOFLAGS="-race -count=1" go test ./internal/x/`, true},
		{"raw", bashRawHeavy, `X="a ZE_ADMIT_RAW=1" go test ./...`, true},
		{"pipe", bashLossyPipe, `GOFLAGS="-a -b" go test ./x | tail`, true},
		{"tmp", bashSystemTmp, `curl -o"/tmp/f" u`, true},
		{"tmp", bashSystemTmp, `go build -o"/tmp/x" .`, true},
		{"tmp", bashSystemTmp, `cat "$EMPTY"/tmp/x`, true},
	})
}

// TestGuardsKeepTheTextVerdictBesideAReaderItsJudgeRefuses drives the guards
// with lines whose only command is a reader carrying an option or a word its
// judge does not admit, each naming a guarded command in its arguments, and
// with the same readers in the shapes their judges admit.
//
// VALIDATES: R2 of the phase 2 brief. A judge is an allow-list: an
// abbreviated long option (`--open=bash`, `--compress=sh`, `--co=sh`), an
// option that runs a program or evaluates a subscript (printf and test -v,
// sed `e`, find -delete, diff -l, rg --pre, gopls execute), a second uniq
// operand and a word the shell expands each leave the line to the text
// judgment, which refuses it.
// PREVENTS: a deny-list judge clearing a line on which the reader runs what
// its argument names.
func TestGuardsKeepTheTextVerdictBesideAReaderItsJudgeRefuses(t *testing.T) {
	root := goBuildTree(t)
	rows := make([]guardRow, 0, 32)
	for _, command := range []string{
		`git grep --open=bash 'go build ./cmd/z'`,
		`git log --ext 'go build ./cmd/z'`,
		`git log -p $_ 'go build ./cmd/z'`,
		`sort --compress=sh 'go build ./cmd/z'`,
		`sort --co=sh 'go build ./cmd/z'`,
		`printf -v 'a[$(go build ./cmd/z)]' v`,
		`printf $_ 'a[$(go build ./cmd/z)]' v`,
		`test -v 'a[$(go build ./cmd/z)]'`,
		`[ -v 'a[$(go build ./cmd/z)]' ]`,
		`sed -n '1e go build ./cmd/z' f`,
		`sed -n 's/x/go build .\/cmd\/z/e' f`,
		`find . -name 'go build' -delete`,
		`diff -l 'go build' f`,
		`diff --pag 'go build' f`,
		`rg --pre=sh 'go build' f`,
		`rg -z 'go build' f`,
		`rg -z 'go build'`,
		`rg -iz 'go build'`,
		`gopls execute 'go build ./cmd/z'`,
		`gopls -remote=auto symbols 'go build'`,
		`uniq 'go build' out`,
		`cat 'go build' > f`,
		`echo 'go build' >> f`,
		`printf 'go build' >| f`,
		`cat 'go build' &> f`,
		`cat 'go build' 2> f`,
		`echo 'go build'\>|sh`,
		`echo 'go build' 'x'\>|sh`,
		`echo "go build>"|sh`,
		`sort 'go build' ~/x`,
	} {
		rows = append(rows, guardRow{"build", bashRootBuild, command, true})
	}
	for _, command := range []string{
		`git grep -n 'go build' -- '*.go'`,
		`git log --oneline -5 --grep 'go build'`,
		`sort -t, -k2 'go build'`,
		`sed -n '/go build/p' f`,
		`sed 's/go build/x/g' f`,
		`rg -n 'go build' -g '*.go'`,
		`find . -name 'go build' -mtime -1`,
		`diff -u 'go build' f`,
		`gopls references -d 'go build'`,
		`printf '%s\n' 'go build'`,
		`test -n 'go build'`,
		`uniq -c 'go build'`,
		`cat 'go build' > /dev/null`,
		`grep 'go build' f 2>&1`,
	} {
		rows = append(rows, guardRow{"build", bashRootBuild, command, false})
	}
	judgeGuardRows(t, root, rows)
}

// TestRootBuildFollowsACdOnlyWhereItRuns drives the build guard with a cd
// before a build, joined by each separator.
//
// VALIDATES: R3 of the phase 2 brief. A cd is followed only when it starts
// the line or follows `;` or a newline, and `;`, `&&` or a newline ends it.
// A cd in a pipeline, behind `&`, after `&&` or `||`, before `||`, inside a
// group, or given -P leaves the directory unknown, so a relative -o is
// refused and only an absolute -o under the checkout's bin/ passes.
// PREVENTS: `cd cmd/z | go build -o ../../bin/z .` resolved from cmd/z while
// the cd ran in a subshell and the build writes two levels above the root.
func TestRootBuildFollowsACdOnlyWhereItRuns(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `cd cmd/z; go build -o ../../bin/z .`, false},
		{"build", bashRootBuild, "cd cmd/z\ngo build -o ../../bin/z .", false},
		{"build", bashRootBuild, `cd cmd/z && go build -o ../../bin/z .`, false},
		{"build", bashRootBuild, `cd cmd/z | go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `cd cmd/z & go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `true && cd cmd/z; go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `true || cd cmd/z; go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `cd cmd/z || go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `{ cd cmd/z; }; go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `cd -P cmd/z; go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `cd cmd/z | go build -o ` + root + `/bin/z .`, false},
		{"build", bashRootBuild, `cd cmd/z & go build -o ` + root + `/cmd/z/z .`, true},
	})
}

// TestRootBuildJudgesAnEnvironmentOrAReplacedInputByItsText drives the build
// guard with variables in front of a build and with the flags that hand the
// go command a program or a replacement for what the hook reads.
//
// VALIDATES: R3 of the phase 2 brief. Only GOFLAGS is read in front of a
// build; any other assignment, and -toolexec, -overlay or -modfile on the
// command line or in GOFLAGS, sends the line to the text judgment, which
// refuses a build with no output under bin/ and passes one with it.
// PREVENTS: `GOOS=windows go build ./x` judged by the packages the hook reads
// under the host's GOOS, where the files the build compiles may differ.
func TestRootBuildJudgesAnEnvironmentOrAReplacedInputByItsText(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `CGO_ENABLED=0 go build ./internal/x`, true},
		{"build", bashRootBuild, `GOOS=linux go build ./internal/x`, true},
		{"build", bashRootBuild, `GOOS=linux GOARCH=arm64 go build ./internal/x`, true},
		{"build", bashRootBuild, `GOEXPERIMENT=x go build ./internal/x`, true},
		{"build", bashRootBuild, `go build -overlay o.json ./internal/x`, true},
		{"build", bashRootBuild, `go build -modfile=alt.mod ./internal/x`, true},
		{"build", bashRootBuild, `GOFLAGS=-modfile=alt.mod go build ./internal/x`, true},
		{"build", bashRootBuild, `GOFLAGS=-v go build ./internal/x`, false},
		{"build", bashRootBuild, `GOOS=linux go build -o bin/z ./cmd/z`, false},
	})
}

// TestRootBuildResolvesSymbolicLinks drives the build guard with a cd through
// a link, an -o through a link, an -o through a link loop, and a bin/ that is
// itself a link out of the checkout.
//
// VALIDATES: R3 of the phase 2 brief. The working directory and the -o path
// are resolved as the kernel resolves them, every link followed, before the
// inside-the-checkout check, and an -o must land in bin/ both as typed and
// cleaned; a link that cannot be resolved refuses the build.
// PREVENTS: `cd lnk && go build -o ../bin/z .` judged as root/bin/z by text
// while the kernel climbs from the link's target and writes cmd/bin/z.
func TestRootBuildResolvesSymbolicLinks(t *testing.T) {
	root := goBuildTree(t)
	outside := t.TempDir()
	for link, target := range map[string]string{
		"lnk":  filepath.Join(root, "cmd", "z"),
		"out":  outside,
		"loop": filepath.Join(root, "loop"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `cd lnk && go build -o ../bin/z .`, true},
		{"build", bashRootBuild, `cd lnk && go build -o ../../bin/z .`, false},
		{"build", bashRootBuild, `go build -o out/z ./cmd/z`, true},
		{"build", bashRootBuild, `go build -o lnk/../bin/z ./cmd/z`, true},
		{"build", bashRootBuild, `go build -o loop/z ./cmd/z`, true},
		{"build", bashRootBuild, `go build -o bin/$X ./cmd/z`, true},
	})
	linked := goBuildTree(t)
	if err := os.Symlink(outside, filepath.Join(linked, "bin")); err != nil {
		t.Fatal(err)
	}
	judgeGuardRows(t, linked, []guardRow{
		{"build", bashRootBuild, `go build -o bin/z ./cmd/z`, true},
	})
}

// TestRootBuildJudgesALineThatWritesAFileByItsText drives the build guard
// with a reader+build line whose redirection writes a file, and with the
// redirections that write only to a descriptor or /dev/null.
//
// VALIDATES: a reader on a build's line could write the package the hook reads
// before the build compiles it, so a line with a build and a redirection to a
// file keeps the text judgment, which refuses a build with no output in bin/.
// PREVENTS: `echo 'package main...' > internal/x/x.go && go build ./internal/x`
// judged as a library compile and writing a binary into the working directory.
func TestRootBuildJudgesALineThatWritesAFileByItsText(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `echo 'package main' > internal/x/x.go && go build ./internal/x`, true},
		{"build", bashRootBuild, `go build ./internal/x > log`, true},
		{"build", bashRootBuild, `cat a >& b; go build ./internal/x`, true},
		{"build", bashRootBuild, `go build ./internal/x 2>&1`, false},
		{"build", bashRootBuild, `go build ./internal/x 2>/dev/null`, false},
		{"build", bashRootBuild, `go build ./internal/x &> /dev/null`, false},
		{"build", bashRootBuild, `grep -c x f > count && go build -o bin/z ./cmd/z`, false},
	})
}

// TestRootBuildRefusesWhatItCannotResolve drives the build guard with builds
// whose packages the hook cannot place: a build after a cd, a build whose
// packages hold no Go file under its tags, and tags set through GOFLAGS.
//
// VALIDATES: a build that resolves no package is refused, a build after an
// earlier cd is refused unless its -o resolves to the checkout's bin/ from
// the directory the cd moved to and the -C directory, an -o the hook cannot
// resolve (a cd to a variable, a cd inside a subshell) is refused, a pushd
// line is judged by its text, and GOFLAGS on the line or in the environment
// sets the tags the package is read with.
// PREVENTS: `cd cmd/ze && go build .` resolved from the checkout root, read as
// a directory with no package and cleared, while it writes cmd/ze/ze.
func TestRootBuildRefusesWhatItCannotResolve(t *testing.T) {
	root := goBuildTree(t)
	for path, body := range map[string]string{
		"internal/w/w.go":    "package w\n",
		"internal/w/main.go": "//go:build probe\n\npackage main\n\nfunc main() {}\n",
		"internal/t/t.go":    "//go:build probe\n\npackage t\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `cd cmd/z && go build .`, true},
		{"build", bashRootBuild, `cd internal && go build ./x`, true},
		{"build", bashRootBuild, `pushd cmd; go build ./z`, true},
		{"build", bashRootBuild, `go build ./internal/t`, true},
		{"build", bashRootBuild, `go build ./internal/w`, false},
		{"build", bashRootBuild, `GOFLAGS=-tags=probe go build ./internal/w`, true},
		{"build", bashRootBuild, `env GOFLAGS=-tags=probe go build ./internal/w`, true},
		{"build", bashRootBuild, `cd cmd/z && go build -o bin/z .`, true},
		{"build", bashRootBuild, `cd cmd/z && go build -o ../../bin/z .`, false},
		{"build", bashRootBuild, `go build -C cmd/z -o bin/z .`, true},
		{"build", bashRootBuild, `go build -C cmd/z -o ../../bin/z .`, false},
		{"build", bashRootBuild, `cd "$X" && go build -o bin/z .`, true},
		{"build", bashRootBuild, `(cd cmd/z) && go build -o ../../bin/z .`, true},
		{"build", bashRootBuild, `go build -o ` + root + `/bin/z ./cmd/z`, false},
		{"build", bashRootBuild, `go build -o ` + root + `/cmd/z/z ./cmd/z`, true},
	})
	t.Setenv("GOFLAGS", "-tags=probe")
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `go build ./internal/w`, true},
	})
}

// TestRootBuildRefusesAWholeTreePatternBySpelling drives the build guard with
// recursive patterns that reach the module root without spelling `./...`.
//
// VALIDATES: a `/...` pattern whose directory, cleaned, is the module root, by
// import path or by path, is a whole-tree build.
// PREVENTS: `go build github.com/ze-software/ze/...` walked as a pattern and
// cleared because it holds more than one package.
func TestRootBuildRefusesAWholeTreePatternBySpelling(t *testing.T) {
	root := goBuildTree(t)
	for _, command := range []string{
		`go build example.com/probe/...`,
		`go build .//...`,
		`go build ./cmd/../...`,
		`go build ` + root + `/...`,
	} {
		result := guardVerdict(bashRootBuild, root, command)
		if result == nil {
			t.Errorf("%q was not refused", command)
			continue
		}
		if !strings.Contains(result.message, "./le repo changed scope print both") {
			t.Errorf("%q: not refused as a whole-tree build: %s", command, result.message)
		}
	}
	if guardVerdict(bashRootBuild, root, `go build $PWD/...`) == nil {
		t.Errorf("a pattern under an unexpanded variable was cleared")
	}
}

// TestRootBuildAllowsPackagesThatProduceNoBinary drives the build guard with
// compiles that write nothing to the working directory.
//
// VALIDATES: AC-9 and owner decision D-4. The go command writes a binary only
// for one main package ("go help build"), so a non-main package and several
// packages pass, by path, by pattern and by import path, as do the -o bin/ and
// session bin/ forms.
// PREVENTS: a scoped compile check refused as a stray binary, which sent agents
// to a whole-tree build the old guard exempted.
func TestRootBuildAllowsPackagesThatProduceNoBinary(t *testing.T) {
	root := goBuildTree(t)
	rows := make([]guardRow, 0, 10)
	for _, command := range []string{
		`go build ./internal/x/`,
		`go build ./internal/x ./internal/y`,
		`go build -tags ze_bgp ./internal/x`,
		`go build ./internal/...`,
		`go build example.com/probe/internal/x`,
		`go build -C internal ./x`,
		`GOFLAGS=-v go build ./internal/x 2>&1`,
		`go build ./cmd/z ./internal/x`,
		`go build -o bin/z ./cmd/z`,
		`go build -o tmp/session/2026-08-10-abc123/bin/z ./cmd/z`,
	} {
		rows = append(rows, guardRow{"build", bashRootBuild, command, false})
	}
	judgeGuardRows(t, root, rows)
}

// TestRootBuildResolvesCDirectoryUnderSymlinkedCheckoutRoot drives the build
// guard with -C builds when the checkout root itself passes through a symbolic
// link, so checkout.root differs from checkout.physical on every platform.
//
// VALIDATES: -C resolves physically (goBuildDirectory), verifies the target
// inside checkout.physical, and re-anchors it onto checkout.root so library
// packages pass while main packages, walked main packages, whole-tree
// patterns, tmp/ walks, nested modules, and symlinks leaving the checkout
// stay refused with accurate relative names.
// PREVENTS: go build -C internal ./x refused whenever checkout.root passes
// through a symlink (such as /var -> /private/var on macOS) because
// goBuildDirectory returned a physical path compared against logical
// checkout.root.
func TestRootBuildResolvesCDirectoryUnderSymlinkedCheckoutRoot(t *testing.T) {
	realRoot := goBuildTree(t)
	writeGoFiles(t, realRoot, map[string]string{
		"tmp/a/a.go":    "package a\n",
		"tmp/b/b.go":    "package b\n",
		"nested/go.mod": "module example.com/nested\n\ngo 1.24\n",
		"nested/a/a.go": "package a\n",
		"nested/b/b.go": "package b\n",
	})
	outside := t.TempDir()
	for link, target := range map[string]string{
		"lnk": filepath.Join(realRoot, "internal"),
		"out": outside,
	} {
		if err := os.Symlink(target, filepath.Join(realRoot, link)); err != nil {
			t.Fatal(err)
		}
	}
	linkRoot := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatal(err)
	}
	judgeGuardRows(t, linkRoot, []guardRow{
		{"build", bashRootBuild, `go build -C internal ./x`, false},
		{"build", bashRootBuild, `go build -C lnk ./x`, false},
		{"build", bashRootBuild, `go build -C out ./x`, true},
		{"build", bashRootBuild, `go build -C cmd ./z`, true},
		{"build", bashRootBuild, `go build -C cmd ./z/...`, true},
		{"build", bashRootBuild, `go build -C tmp ./a/...`, true},
		{"build", bashRootBuild, `go build -C nested ./a ./b`, true},
	})
	wholeTree := guardVerdict(bashRootBuild, linkRoot, `go build -C internal ../...`)
	if wholeTree == nil || !strings.Contains(wholeTree.message, "./le repo changed scope print both") {
		t.Errorf("go build -C internal ../...: want whole-tree refusal, got %+v", wholeTree)
	}
	walkedMain := guardVerdict(bashRootBuild, linkRoot, `go build -C cmd ./z/...`)
	if walkedMain == nil || !strings.Contains(walkedMain.message, "go build -o bin/z ./z") {
		t.Errorf("go build -C cmd ./z/...: want relative ./z advice, got %+v", walkedMain)
	}
}

// TestRootBuildRefusalNamesTheCallersPackage drives the build guard with
// compiles that write a binary outside bin/, and reads the advice.
//
// VALIDATES: AC-10. One main package with no -o, or with -o outside bin/, and a
// build that names no package, are refused, and the advice carries the
// caller's own package in the `go build -o bin/<name> <package>` form.
// PREVENTS: a refusal that names a placeholder the agent must translate, and a
// package the hook cannot resolve being cleared as a library.
func TestRootBuildRefusalNamesTheCallersPackage(t *testing.T) {
	root := goBuildTree(t)
	for _, row := range []struct{ command, advice string }{
		{`go build ./cmd/z`, `go build -o bin/z ./cmd/z`},
		{`GOFLAGS=-v go build ./cmd/z`, `go build -o bin/z ./cmd/z`},
		{`go build -v ./cmd/...`, `go build -o bin/z ./cmd/z`},
		{`go build example.com/probe/cmd/z`, `go build -o bin/z example.com/probe/cmd/z`},
		{`go build -o z ./cmd/z`, `go build -o bin/z ./cmd/z`},
		{`go build ./cmd/missing`, `go build -o bin/missing ./cmd/missing`},
		{`go build`, `names no package`},
	} {
		result := guardVerdict(bashRootBuild, root, row.command)
		if result == nil {
			t.Errorf("%q was not refused", row.command)
			continue
		}
		if !strings.Contains(result.message, "go build without -o bin/") {
			t.Errorf("%q: the refusal does not say what is wrong: %s", row.command, result.message)
		}
		if !strings.Contains(result.message, row.advice) {
			t.Errorf("%q: the refusal does not carry %q: %s", row.command, row.advice, result.message)
		}
	}
}

// TestRootBuildRefusesTheWholeTree drives the build guard with whole-tree
// compiles, with and without an output under bin/.
//
// VALIDATES: AC-11 and owner decision D-4: the guard no longer exempts
// `go build ./...`, and its refusal names the command that finds the packages
// a change reaches.
// PREVENTS: a session compiling the whole tree, the release check's job.
func TestRootBuildRefusesTheWholeTree(t *testing.T) {
	root := goBuildTree(t)
	for _, command := range []string{
		`go build ./...`,
		`go build -o bin/ ./...`,
		`go build -v ./...`,
		`cd internal && go build ./...`,
	} {
		result := guardVerdict(bashRootBuild, root, command)
		if result == nil {
			t.Errorf("%q was not refused", command)
			continue
		}
		if !strings.Contains(result.message, "./le repo changed scope print both") {
			t.Errorf("%q: the refusal does not name the scoped command: %s", command, result.message)
		}
	}
}

// TestBuildTreeRefusalNamesWhatItJudged is the build guard's text path for a
// `...` pattern under one directory (review N5).
//
// VALIDATES: a subtree pattern the text judges (the line does not parse) is
// still refused, and neither the header nor the advice calls it the whole
// tree; the advice still names the scoped command.
// PREVENTS: a refusal that misnames what the caller typed.
func TestBuildTreeRefusalNamesWhatItJudged(t *testing.T) {
	root := goBuildTree(t)
	command := `go build ./internal/x/... 'unterminated`
	result := guardVerdict(bashRootBuild, root, command)
	if result == nil || result.code != 2 {
		t.Fatalf("%q: verdict %+v, want the build refusal", command, result)
	}
	for _, banned := range []string{"whole-tree", "the whole tree is"} {
		if strings.Contains(result.message, banned) {
			t.Errorf("%q: the refusal holds %q: %s", command, banned, result.message)
		}
	}
	for _, want := range []string{"package tree", "./le repo changed scope print both"} {
		if !strings.Contains(result.message, want) {
			t.Errorf("%q: the refusal lacks %q: %s", command, want, result.message)
		}
	}
}

// TestSystemTmpIgnoresATmpDirectoryUnderAnotherPath drives the /tmp guard with
// words whose path holds /tmp under another directory, and with words that
// name the system directory.
//
// VALIDATES: AC-16 as R4 of the phase 2 brief narrows it. On a reader line a
// word, quotes removed, that is /tmp or starts with /tmp/ is refused, and so
// is such a value after `=`, `:` or `,`; a /tmp under a literal parent
// passes, while one under a parent the shell expands stays refused, because
// `"$D"/tmp/x` is /tmp/x when D is empty. `~/` is the home directory, so a tmp
// under it passes while that home is outside /tmp
// (TestSystemTmpRefusesATildeWhoseHomeReachesTmp holds the other homes).
// PREVENTS: `cat foo/tmp/x` refused as the system directory, and a variable
// parent cleared as another directory.
func TestSystemTmpIgnoresATmpDirectoryUnderAnotherPath(t *testing.T) {
	t.Setenv("HOME", "/home/operator")
	root := t.TempDir()
	judgeGuardRows(t, root, []guardRow{
		{"tmp", bashSystemTmp, `cat "$CLAUDE_JOB_DIR"/tmp/x`, true},
		{"tmp", bashSystemTmp, `ls "$HOME"/tmp`, true},
		{"tmp", bashSystemTmp, `cat "${v}/tmp/x"`, true},
		{"tmp", bashSystemTmp, `cat ~/tmp/x`, false},
		{"tmp", bashSystemTmp, `ls build/tmp/x`, false},
		{"tmp", bashSystemTmp, `cat foo/tmp/x`, false},
		{"tmp", bashSystemTmp, `ls ./a/tmp`, false},
		{"tmp", bashSystemTmp, `cat tmp/x`, false},
		{"tmp", bashSystemTmp, `cat /tmp/x`, true},
		{"tmp", bashSystemTmp, `cat "/tmp/x"`, true},
		{"tmp", bashSystemTmp, `ls /tmp`, true},
		{"tmp", bashSystemTmp, `cp a --target-directory=/tmp/x`, true},
		{"tmp", bashSystemTmp, `PATH=/bin:/tmp/bin ls`, true},
		{"tmp", bashSystemTmp, `cat x 2>/tmp/err`, true},
		{"tmp", bashSystemTmp, `cat x >/tmp/f`, true},
		{"tmp", bashSystemTmp, `cat x 2>>/tmp/f`, true},
		{"tmp", bashSystemTmp, `sort </tmp/f`, true},
		// F4: every output operator the governed routes read, written with no
		// blank before /tmp; a `|` alone before /tmp in a pattern is no write.
		{"tmp", bashSystemTmp, `cat x >|/tmp/f`, true},
		{"tmp", bashSystemTmp, `cat x >>|/tmp/f`, true},
		{"tmp", bashSystemTmp, `cat x &>|/tmp/f`, true},
		{"tmp", bashSystemTmp, `cat x >&/tmp/f`, true},
		{"tmp", bashSystemTmp, `cat x >!/tmp/f`, true},
		{"tmp", bashSystemTmp, `awk 1 x | grep -E 'a|/tmp/b'`, false},
	})
}

// writeGoFiles writes each file under root, its directories created.
func writeGoFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, body := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestGuardsJudgeALineThatCanRunAStringByItsText drives the guards with lines
// where a command other than a reader may run a string it was handed: a
// shell by -c, by stdin, by a here-string, a here-document or an rc file, a
// launcher, an interpreter, sed's `e` and `w` commands, awk, eval, a go build
// -toolexec program and a compiler variable.
//
// VALIDATES: a guard lifts its text refusal only on a line readerLine admits,
// so every such line is judged by its text and refused as the text match
// refused it, while a reader line naming the same words passes.
// PREVENTS: the defect class two reviews found: a parse that clears a command
// the text guard refused, because something on the line runs what the parser
// reads as one quoted word. Patching shell after shell does not close it;
// judging every non-reader line by its text does.
func TestGuardsJudgeALineThatCanRunAStringByItsText(t *testing.T) {
	root := goBuildTree(t)
	rows := make([]guardRow, 0, 48)
	for _, command := range []string{
		`bash -c 'go build -o bin/x ./...'`,
		`nice eval 'go build ./cmd/z'`,
		`echo 'go build ./cmd/z' | bash`,
		`echo 'go build ./cmd/z' | sh -s`,
		`bash <<< 'go build ./cmd/z'`,
		"bash <<EOF\ngo build ./cmd/z\nEOF",
		`bash --rcfile f -c 'go build ./cmd/z'`,
		`bash --init-file f -c 'go build ./cmd/z'`,
		`watch -n1 'go build ./cmd/z'`,
		`su -c 'go build ./cmd/z' builder`,
		`script -qc 'go build ./cmd/z' log`,
		`flock lock -c 'go build ./cmd/z'`,
		`ash -c 'go build ./cmd/z'`,
		`mksh -c 'go build ./cmd/z'`,
		`tcsh -c 'go build ./cmd/z'`,
		`python3 -c 'import os; os.system("go build ./cmd/z")'`,
		`sed -n '1e go build ./cmd/z' f`,
		`go build -toolexec 'bash -c "go build ./cmd/z"' ./internal/x`,
		`CC='sh -c x' go build ./internal/x`,
		`go build ./internal/x && bash -c true`,
	} {
		rows = append(rows, guardRow{"build", bashRootBuild, command, true})
	}
	for _, command := range []string{
		`grep eval -- 'go build'`,
		`grep -n 'bash -c go build ./cmd/z' f`,
		`go build ./internal/x && grep -c x f`,
		`sed -n '/go build/p' f`,
	} {
		rows = append(rows, guardRow{"build", bashRootBuild, command, false})
	}
	rows = append(rows,
		guardRow{"tmp", bashSystemTmp, `bash --rcfile f -c 'cat /tmp/x'`, true},
		guardRow{"tmp", bashSystemTmp, `awk '{print > "/tmp/x"}' f`, true},
		guardRow{"tmp", bashSystemTmp, `sed -n 'w /tmp/x' f`, true},
		guardRow{"tmp", bashSystemTmp, `python3 -c 'open("/tmp/x", "w")'`, true},
		guardRow{"tmp", bashSystemTmp, `echo x >"/tmp/y"`, true},
		guardRow{"tmp", bashSystemTmp, `mkdir -p "$D"/tmp/x`, true},
		guardRow{"pipe", bashLossyPipe, `grep -n 'go test ./x | tail' f`, false},
		guardRow{"pipe", bashLossyPipe, `echo 'a|b' | go test ./x | tail -5`, true},
		guardRow{"raw", bashRawHeavy, `grep -n 'eval go test ./x' f`, false},
	)
	judgeGuardRows(t, root, rows)
}

// TestRootBuildStaysInsideTheCheckout drives the build guard with packages
// the hook must not read: an absolute path outside the checkout, the
// filesystem root, the checkout's tmp/ and a module nested below the root.
//
// VALIDATES: a package directory outside the checkout, a `/...` pattern under
// its tmp/, and a directory in a nested module (a go.mod between it and the
// root, in the walk's start directory, or below it) are not resolved, so the
// build is refused, while an absolute path inside the checkout and two
// scratch packages named directly resolve.
// PREVENTS: `go build //...` walking the whole filesystem on a hook call,
// `/proc/self/cwd/internal/../...` slipping past the whole-tree check, and
// scratch or nested-module packages counted as the two that clear a build.
func TestRootBuildStaysInsideTheCheckout(t *testing.T) {
	root := goBuildTree(t)
	writeGoFiles(t, root, map[string]string{
		"tmp/a/a.go":        "package a\n",
		"tmp/b/b.go":        "package b\n",
		"nested/go.mod":     "module example.com/nested\n\ngo 1.24\n",
		"nested/a/a.go":     "package a\n",
		"nested/b/b.go":     "package b\n",
		"inner/mod/go.mod":  "module example.com/inner\n\ngo 1.24\n",
		"inner/mod/a/a.go":  "package a\n",
		"inner/mod/b/b.go":  "package b\n",
		"inner/lib/main.go": "package main\n\nfunc main() {}\n",
	})
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `go build /proc/self/cwd/internal/../...`, true},
		{"build", bashRootBuild, `go build //...`, true},
		{"build", bashRootBuild, `go build ` + filepath.Dir(root), true},
		{"build", bashRootBuild, `go build ./tmp/...`, true},
		{"build", bashRootBuild, `go build ./tmp/a ./tmp/b`, false},
		{"build", bashRootBuild, `go build ./nested/...`, true},
		{"build", bashRootBuild, `go build ./nested/a ./nested/b`, true},
		// The walk meets one main package, inner/lib, and must not count the
		// nested module's two packages as the second.
		{"build", bashRootBuild, `go build ./inner/...`, true},
		{"build", bashRootBuild, `go build ` + root + `/internal/x`, false},
		{"build", bashRootBuild, `go build ` + root + `/internal/...`, false},
	})
}

// TestRootBuildBoundsTheDirectoriesAPatternWalks drives the build guard with
// a `/...` pattern whose two packages lie past goBuildWalkMax directories.
//
// VALIDATES: the walk stops and the build is refused once it has visited
// goBuildWalkMax directories, and the same two packages named directly pass.
// PREVENTS: a hook call whose cost grows with the tree a pattern names.
func TestRootBuildBoundsTheDirectoriesAPatternWalks(t *testing.T) {
	root := goBuildTree(t)
	for index := range goBuildWalkMax {
		if err := os.MkdirAll(filepath.Join(root, "wide", "a"+strconv.Itoa(10000+index)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	writeGoFiles(t, root, map[string]string{
		"wide/z1/z1.go": "package z1\n",
		"wide/z2/z2.go": "package z2\n",
	})
	result := guardVerdict(bashRootBuild, root, `go build ./wide/...`)
	if result == nil {
		t.Fatalf("a walk past %d directories was cleared", goBuildWalkMax)
	}
	if !strings.Contains(result.message, "directories before two packages") {
		t.Errorf("the refusal does not name the walk bound: %s", result.message)
	}
	if verdict := guardVerdict(bashRootBuild, root, `go build ./wide/z1 ./wide/z2`); verdict != nil {
		t.Errorf("two library packages named directly were refused: %s", verdict.message)
	}
}

// TestGuardsKeepTheTextVerdictOutsideTheReaderLine drives every guard with
// the lines of splitterFaultLines (session_identity_test.go), each made to
// carry the command that guard refuses by its text in place of `le x`, or
// after it.
//
// VALIDATES: a guard lifts its text verdict only on a line inside the shell
// reader line the bash parse proves (judgeReaderLine), so each line that is no
// reader line keeps the text verdict, while reader lines still lift it.
// PREVENTS: `cat x{#}; go build ./cmd/z` cleared because the splitter read
// `#}; go build ./cmd/z` as a comment, and every other construct the
// splitter reads differently from bash.
func TestGuardsKeepTheTextVerdictOutsideTheReaderLine(t *testing.T) {
	root := goBuildTree(t)
	guards := []guardRow{
		{"build", bashRootBuild, "go build ./cmd/z", true},
		{"pipe", bashLossyPipe, "go test ./x | tail -5", true},
		{"raw", bashRawHeavy, "go test ./x", true},
		{"tmp", bashSystemTmp, "echo x > /tmp/y", true},
	}
	rows := make([]guardRow, 0, 4*len(splitterFaultLines)+16)
	for _, guard := range guards {
		for _, line := range splitterFaultLines {
			command := line + "\n" + guard.command
			if strings.Contains(line, "le x") {
				command = strings.ReplaceAll(line, "le x", guard.command)
			}
			rows = append(rows, guardRow{guard.guard, guard.check, command, true})
		}
	}
	for _, command := range []string{
		`grep -n "go build" "$dir/x.log"`,
		`grep -n 'go build|x' f`,
		`git log --oneline -3 --grep 'go build'`,
		`grep 'go build' f 2>&1`,
		`sed -n '1,5p' 'go build'`,
		`grep -n "go build\|x" f`,
		`grep -c 'go build' <<< x`,
		`cat a 2>&1; go build ./internal/x`,
	} {
		rows = append(rows, guardRow{"build", bashRootBuild, command, false})
	}
	judgeGuardRows(t, root, rows)
}

// VALIDATES: a build whose words the shell expands (a flag, a GOFLAGS value,
// a package) is judged by its text, because the value the go command reads is
// not the text the hook reads.
// PREVENTS: `echo 'x -toolexec=/path/evil'; go build -tags $_ ./internal/x`
// cleared: bash hands the build the last word of the echo, a -toolexec flag
// that runs a program, while the hook read the tag `$_`.
func TestRootBuildJudgesAnExpandedWordByItsText(t *testing.T) {
	root := goBuildTree(t)
	rows := make([]guardRow, 0, 8)
	for _, command := range []string{
		`echo 'x -toolexec=/path/evil'; go build -tags $_ ./internal/x`,
		`go build -tags=$TAGS ./internal/x`,
		`go build -tags "$TAGS" ./internal/x`,
		`echo -toolexec=x; GOFLAGS=$_ go build ./internal/x`,
		`echo ./cmd/z; go build $_`,
		`go build ./internal/x*`,
		`go build ~/x`,
		// An expanded -o value is refused outright: `bin/$X` leaves bin/ when
		// X holds `../`, though the text judgment allows its spelling.
		`go build -o bin/$X ./cmd/z`,
		`go build -o=bin/$X ./cmd/z`,
		`go build --o "bin/$X" ./cmd/z`,
	} {
		rows = append(rows, guardRow{"build", bashRootBuild, command, true})
	}
	// An expansion outside the -o value keeps HEAD's text verdict.
	rows = append(rows, guardRow{"build", bashRootBuild, `go build -tags "$tags" -o bin/ze ./cmd/ze`, false})
	judgeGuardRows(t, root, rows)
}

// VALIDATES: a guard judges the words bash runs on a line whose split could
// hand it other words: a redirection before a command's words keeps the text
// verdict, and so does a double-quoted backslash bash keeps in a build's -o
// path; an empty quoted word is kept by the parse as grep's pattern, so
// `grep -e ” 'go build ./cmd/z'` is a reader line and lifts the verdict; a
// redirection after the words lifts it too.
// PREVENTS: `<<<cat go build -o /tmp/x ./cmd/z` cleared as the reader cat
// with no build, and `go build -o "\bin/z" ./cmd/z` cleared as a build into
// bin/, while bash writes `\bin/z` in the checkout.
func TestGuardsKeepTheTextVerdictWhereTheSplitMovesAWord(t *testing.T) {
	root := goBuildTree(t)
	rows := []guardRow{
		{"build", bashRootBuild, `<<<cat go build -o /tmp/x ./cmd/z`, true},
		// The parse keeps the empty quoted word as grep's pattern, so the
		// line is a reader line: the quoted build is a file name grep reads
		// (spec-agent-economy-6-shell-parser AC-7).
		{"build", bashRootBuild, `grep -e '' 'go build ./cmd/z'`, false},
		{"build", bashRootBuild, `go build -o "\bin/z" ./cmd/z`, true},
		{"build", bashRootBuild, `grep 'go build' f 2>/dev/null`, false},
		{"build", bashRootBuild, `grep 'go build' f > /dev/null`, false},
	}
	judgeGuardRows(t, root, rows)
}

// TestRootBuildRefusesToolchainFlagsByText drives the build guard's text
// judgment with -toolexec, -overlay and -modfile, joined by `=`, spaced, with
// two dashes and in a GOFLAGS assignment, beside lines that name none.
//
// VALIDATES: AC-34 of spec-agent-economy-6-shell-parser. goBuildText refuses
// a `go build` line that names one of the three flags, whatever its -o, with
// a message that names the flag, says what it makes the toolchain run or
// read, and gives the `go build -o bin/<name> ./cmd/<name>` form; a build
// into bin/ that names none passes, `-mod=` is not `-modfile`, and a reader
// line whose quoted pattern names -toolexec still lifts.
// PREVENTS: `go build -toolexec=x -o bin/y ./cmd/y` admitted as a bin/ build
// while every compile step runs the program x.
func TestRootBuildRefusesToolchainFlagsByText(t *testing.T) {
	root := goBuildTree(t)
	for _, test := range []struct {
		command string
		flag    string
	}{
		{`go build -toolexec=x -o bin/y ./cmd/y`, "-toolexec"},
		{`go build -overlay=o.json -o bin/y ./cmd/y`, "-overlay"},
		{`go build -modfile=m -o bin/y ./cmd/y`, "-modfile"},
		{`go build -toolexec x -o bin/y ./cmd/y`, "-toolexec"},
		{`go build -overlay o.json -o bin/y ./cmd/y`, "-overlay"},
		{`go build -modfile m -o bin/y ./cmd/y`, "-modfile"},
		{`go build --toolexec=x -o bin/y ./cmd/y`, "-toolexec"},
		{`time go build -toolexec=x -o bin/y ./cmd/y`, "-toolexec"},
		{`GOFLAGS=-toolexec=x go build -o bin/y ./cmd/y`, "-toolexec"},
		{`GOFLAGS='-mod=mod -overlay=o.json' go build -o bin/y ./cmd/y`, "-overlay"},
		{`GOFLAGS="-modfile=m" go build -o bin/y ./cmd/y`, "-modfile"},
	} {
		result := guardVerdict(bashRootBuild, root, test.command)
		if result == nil {
			t.Errorf("%q passed, want it refused for %s", test.command, test.flag)
			continue
		}
		if !strings.Contains(result.message, "`"+test.flag+"`") {
			t.Errorf("%q: the refusal does not name %s: %s", test.command, test.flag, result.message)
		}
		if !strings.Contains(result.message, "Use: go build -o bin/<name> ./cmd/<name>") {
			t.Errorf("%q: the refusal does not give the bin/ form: %s", test.command, result.message)
		}
	}
	judgeGuardRows(t, root, []guardRow{
		{"build", bashRootBuild, `go build -o bin/z ./cmd/z`, false},
		{"build", bashRootBuild, `time go build -o bin/z ./cmd/z`, false},
		{"build", bashRootBuild, `time go build -mod=mod -o bin/z ./cmd/z`, false},
		{"build", bashRootBuild, `grep -n 'go build -toolexec=x' f`, false},
	})
	if outcome, advice := goBuildText(`go build -o bin/ze ./cmd/ze`); outcome != goBuildAllowed {
		t.Errorf("goBuildText(`go build -o bin/ze ./cmd/ze`) = %d, want allowed: %s", outcome, advice)
	}
}

// TestSystemTmpTakesABraceAsABoundary drives the /tmp guard's text judgment
// with a /tmp under an unquoted braced variable, beside /tmp under a literal
// parent.
//
// VALIDATES: AC-35 of spec-agent-economy-6-shell-parser. `}` is in the
// boundary class of systemTmp, so `${v}/tmp`, which the shell expands to
// /tmp when v is empty, is refused on a line judged by its text; a literal
// parent keeps the path inside it.
// PREVENTS: `cat ${v}/tmp` passing because the pattern took no `}` as a
// boundary before /tmp.
func TestSystemTmpTakesABraceAsABoundary(t *testing.T) {
	root := t.TempDir()
	judgeGuardRows(t, root, []guardRow{
		{"tmp", bashSystemTmp, `cat ${v}/tmp`, true},
		{"tmp", bashSystemTmp, `cat ${v}/tmp/x`, true},
		{"tmp", bashSystemTmp, `ls ${HOME}/tmp`, true},
		{"tmp", bashSystemTmp, `cat x/tmp/y`, false},
		{"tmp", bashSystemTmp, `cat tmp/x`, false},
		{"tmp", bashSystemTmp, `time cat x/tmp/y`, false},
	})
}

// TestLossyPipeIsRefusedInsideAConstruct is AC-10. Its goal: an expensive
// command piped into a lossy filter is refused wherever the pipeline stands,
// and a pipeline whose expensive command is only an argument, or whose
// filter runs before it, is not. Its method: the guard alone over pipelines
// the text split cuts so that no piece starts with the expensive command or
// with the filter (a loop body, a conditional, a group, a subshell stage, a
// filter inside a group, an assignment in front of the filter, a quoted bar),
// then over survivors that are no reader line.
// VALIDATES: AC-10, the tree judgment OR-ed with the text verdict.
// PREVENTS: a tree judgment that reads only top-level pipelines, that reads
// a compound stage as no command, or that reads an argument as a command.
func TestLossyPipeIsRefusedInsideAConstruct(t *testing.T) {
	judgeGuardRows(t, t.TempDir(), []guardRow{
		{"pipe", bashLossyPipe, `for p in a b; do ./le test unit all | tail -3; done`, true},
		{"pipe", bashLossyPipe, `if true; then go test ./x | tail -5; fi`, true},
		{"pipe", bashLossyPipe, `{ go test -run 'TestA|TestB' ./x | tail -5; }`, true},
		{"pipe", bashLossyPipe, `( go test ./x ) | tail -5`, true},
		{"pipe", bashLossyPipe, `go test ./x | { tail -5; }`, true},
		{"pipe", bashLossyPipe, `x=$(go test ./x | tail -1)`, true},
		{"pipe", bashLossyPipe, `while read -r p; do go vet ./$p |& grep -v ok; done < list`, true},
		{"pipe", bashLossyPipe, `LC_ALL=C go test ./x | LC_ALL=C grep FAIL`, true},
		// Survivors, each on a line that is no reader line.
		{"pipe", bashLossyPipe, `for p in a b; do ./le spec wip | tail -3; done`, false},
		{"pipe", bashLossyPipe, `./le job run label unit-pkg quiet command go test ./x | tail -3`, false},
		{"pipe", bashLossyPipe, `for p in a; do tail -5 f | go test ./$p; done`, false},
		{"pipe", bashLossyPipe, `( ./le spec wip ) | tail -5`, false},
		{"pipe", bashLossyPipe, `go test ./x > /dev/null; ./le spec wip | tail -3`, false},
	})
}

// TestExpensiveActionIsReadFromItsRegistration is hook defect (a) of the
// parity golden's first judgment by the hook (AC-36). Its goal: an le action
// that registered its run as expensive (leroot.RegisterExpensive) is an
// expensive command under every name the program takes, `le`, `./le` and the
// `ze le` personality, and its siblings are not. Its method: a probe action
// registered here, on a probe area whose rows declare nothing
// (heavy_declared_test.go: a registration is read only for a line that
// resolves to a registered command), so the row's verdict depends on the
// registration alone, judged by the guard on a line that is no reader line. The real
// registration, `ai hooks unit`, is proven in its own package
// (TestHookSelftestIsAnExpensiveCommand, internal/le/ai/hooks), which links
// it.
// PREVENTS: an action that runs a selftest and takes no job slot being piped
// through tail, the shape `ze le ai hooks unit | tail -25` had.
func TestExpensiveActionIsReadFromItsRegistration(t *testing.T) {
	leroot.RegisterExpensive("expensive-probe run")
	judgeGuardRows(t, t.TempDir(), []guardRow{
		{"pipe", bashLossyPipe, `./le expensive-probe run | tail -5`, true},
		{"pipe", bashLossyPipe, `ze le expensive-probe run | tail -5`, true},
		{"pipe", bashLossyPipe, `bin/ze le expensive-probe run 2>&1 | grep FAIL`, true},
		{"pipe", bashLossyPipe, `for p in a; do ./le expensive-probe run | tail -5; done`, true},
		{"pipe", bashLossyPipe, `./le expensive-probe list | tail -5`, false},
		{"pipe", bashLossyPipe, `./le expensive-probe | tail -5`, false},
		{"pipe", bashLossyPipe, `ze le expensive | tail -5`, false},
		{"pipe", bashLossyPipe, `./le expensive-probe run`, false},
	})
}

// TestLossyPipeReadsTheDeclarations asks whether the piped-command guard
// classes an le line as expensive from what the area declared where its verb
// registers, and from nothing else. Its method: the probe areas of
// subagent_heavy_test.go, whose verdicts can only come from their
// declarations, then real areas this package links, one per form of
// declaration, each beside a light line of the same area. Every row is judged
// by the guard on a line that is no reader line.
//
// VALIDATES: spec-main-thread-schedules-heavy-work AC-11: the guard answers
// from leroot.HeavyLine, the predicate the heavy-work check asks, for a heavy
// action row, an area registered heavy and an action registered expensive;
// a light action, a listing and a help page of the same area are not
// expensive. A heavy line that only carries a command (leroot.CarrierLine:
// an argv parameter on the row, or an area registered as a carrier) is not
// expensive either, while a pass-through area that is the heavy program is.
// PREVENTS: a second list of heavy areas in the hook, which an action that
// newly declares itself heavy would not join, and the admitted form
// `./le job run ... | tail` refused with advice to wrap it in a second one.
func TestLossyPipeReadsTheDeclarations(t *testing.T) {
	heavyProbe.Do(registerHeavyProbe)
	judgeGuardRows(t, t.TempDir(), []guardRow{
		// Declarations made by a test: a heavy row, an expensive action and
		// an area registered heavy, beside a light row and the listing.
		{"pipe", bashLossyPipe, `./le heavy-probe run | tail -5`, true},
		{"pipe", bashLossyPipe, `ze le heavy-probe run 2>&1 | grep FAIL`, true},
		{"pipe", bashLossyPipe, `./le heavy-probe audit | tail -5`, true},
		{"pipe", bashLossyPipe, `./le heavy-probe-area statistics x | tail -5`, true},
		{"pipe", bashLossyPipe, `./le heavy-probe list | tail -5`, false},
		{"pipe", bashLossyPipe, `./le heavy-probe | tail -5`, false},
		{"pipe", bashLossyPipe, `./le heavy-probe run --help | tail -5`, false},
		// A heavy action row of a real area, beside its light rows.
		{"pipe", bashLossyPipe, `./le go lint run | tail -5`, true},
		{"pipe", bashLossyPipe, `./le rfc check | tail -5`, true},
		{"pipe", bashLossyPipe, `./le rfc next | tail -5`, false},
		{"pipe", bashLossyPipe, `./le verify changed | tail -5`, true},
		{"pipe", bashLossyPipe, `./le verify list | tail -5`, false},
		{"pipe", bashLossyPipe, `./le test functional exabgp | tail -5`, true},
		{"pipe", bashLossyPipe, `./le test functional list | tail -5`, false},
		// A real area registered heavy: every line but its listing and help.
		{"pipe", bashLossyPipe, `./le test qemu netns | tail -5`, true},
		{"pipe", bashLossyPipe, `./le test qemu | tail -5`, false},
		{"pipe", bashLossyPipe, `./le test integration clean | tail -5`, true},
		{"pipe", bashLossyPipe, `./le test integration | tail -5`, false},
		{"pipe", bashLossyPipe, `./le test integration --help | tail -5`, false},
		// A pass-through area that is the heavy program: a suite runner
		// registers as admitted and as no carrier, so its verdict is its own.
		{"pipe", bashLossyPipe, `./le test bgp plugin 42 | tail -5`, true},
		// A carrier runs the command its line names, which is an argument of
		// the pipeline: a heavy row that declares an argv parameter, the
		// probe's and the real `job run`, and an area registered as a carrier,
		// `exec`. None is expensive, heavy as each is.
		{"pipe", bashLossyPipe, `./le heavy-probe haul command go test ./x | tail -5`, false},
		{"pipe", bashLossyPipe, `./le job run label unit-pkg quiet command go test ./x | tail -3`, false},
		{"pipe", bashLossyPipe, `./le exec go version | tail -5`, false},
		{"pipe", bashLossyPipe, `./le exec --help | tail -5`, false},
		// A carrier that declares nothing heavy was never expensive and is
		// unaffected, and a light action beside it stays light.
		{"pipe", bashLossyPipe, `./le heavy-probe carry command go test ./x | tail -5`, false},
		{"pipe", bashLossyPipe, `./le job report | tail -5`, false},
	})
}

// TestScratchGuardLiftsOnAReaderLine is hook defect (b) of the parity
// golden's first judgment by the hook (AC-36). Its goal: the scratch guard
// refuses a write at the tmp/ root, and a reader line writes no file, so a
// write named inside a reader's quoted argument passes while every real
// write, on a line that is then no reader line, is still refused. Its
// method: the predicate first, which must admit each pass row as a reader
// line and put each refused row outside, so every row's verdict comes from
// the lift and not from the text scan; then the guard alone over reader lines
// that name a tmp/ root write in a pattern, and over lines that write one by
// a redirection or a tee. It is the proof the recorded table's reader-line
// rows for `grep -rn '> tmp/out.log' ai/rules` name (readerLineProofs).
// PREVENTS: `grep -rn '> tmp/out.log' ai/rules` refused for its pattern, and
// a lift that also passes a reader's own redirection or a tee.
func TestScratchGuardLiftsOnAReaderLine(t *testing.T) {
	for _, line := range []string{
		`grep -rn '> tmp/out.log' ai/rules`,
		`grep -n 'tee tmp/x.log' f`,
		`for f in a b; do grep -c '>> tmp/y' "$f"; done`,
		`echo 'never > tmp/out.log'`,
	} {
		if _, outside := judgeReaderLine(line, parseCommandLine(line), ""); outside != "" {
			t.Errorf("%q: outside (%s), want a reader line, which the scratch guard lifts on", line, outside)
		}
	}
	for _, line := range []string{
		`grep -rn foo ai/rules > tmp/notes.txt`,
		`echo probe > ./tmp/notes.txt`,
		`grep -n x f 2> tmp/err.log`,
		`grep x f | tee tmp/out.log`,
		`bash -c "./le doc check all > tmp/out.log"`,
	} {
		if _, outside := judgeReaderLine(line, parseCommandLine(line), ""); outside == "" {
			t.Errorf("%q: a reader line, want it outside: it writes a file or runs a shell", line)
		}
	}
	judgeGuardRows(t, t.TempDir(), []guardRow{
		{"scratch", bashScratch, `grep -rn '> tmp/out.log' ai/rules`, false},
		{"scratch", bashScratch, `grep -n 'tee tmp/x.log' f`, false},
		{"scratch", bashScratch, `for f in a b; do grep -c '>> tmp/y' "$f"; done`, false},
		{"scratch", bashScratch, `echo 'never > tmp/out.log'`, false},
		{"scratch", bashScratch, `grep -rn foo ai/rules > tmp/notes.txt`, true},
		{"scratch", bashScratch, `echo probe > ./tmp/notes.txt`, true},
		{"scratch", bashScratch, `grep -n x f 2> tmp/err.log`, true},
		{"scratch", bashScratch, `grep x f | tee tmp/out.log`, true},
		{"scratch", bashScratch, `bash -c "./le doc check all > tmp/out.log"`, true},
	})
}

// TestScratchGuardReadsEveryOutputOperator is F4 of the review of the E1/G1
// change. It sits outside the verdict corpus (corpusSourceTests), whose
// table holds HEAD's lines.
// VALIDATES: the scratch guard refuses a tmp/ root write by every output
// operator the governed routes read: the clobber `|`, `>&` onto a file and
// zsh's `!`, and leaves a descriptor duplicate alone.
// PREVENTS: `echo x >| tmp/out.log`, the spelling the forced-overwrite
// refusal advises, writing ad-hoc scratch unrefused.
func TestScratchGuardReadsEveryOutputOperator(t *testing.T) {
	judgeGuardRows(t, t.TempDir(), []guardRow{
		{"scratch", bashScratch, `echo x >| tmp/out.log`, true},
		{"scratch", bashScratch, `echo x >>| tmp/out.log`, true},
		{"scratch", bashScratch, `echo x &>| tmp/out.log`, true},
		{"scratch", bashScratch, `echo x >& tmp/out.log`, true},
		{"scratch", bashScratch, `echo x >&tmp/out.log`, true},
		{"scratch", bashScratch, `echo x >! tmp/out.log`, true},
		{"scratch", bashScratch, `awk 1 x 2>&1 | grep -c y`, false},
	})
}

// TestHereDocumentToAReaderIsDataToTheScratchGuard is hook defect (c) of
// the parity golden's first judgment by the hook (AC-36). Its goal: on a
// line that parses and runs only readers, a here-document body is data the
// reader prints, so a tmp/ root write written in it is not a write, while
// the line's own redirection targets are still judged; a body handed to a
// shell or an interpreter, a body whose substitution runs a write, and a
// body on a line that runs any command outside the reader set keep their
// text scanned. Its method: the guard alone over both kinds of line.
// PREVENTS: a note appended with `cat >> <file> <<'EOF'` refused for its
// text, and a blanking that hides `cat <<'EOF' | bash` or a substitution's
// write.
func TestHereDocumentToAReaderIsDataToTheScratchGuard(t *testing.T) {
	judgeGuardRows(t, t.TempDir(), []guardRow{
		{"scratch", bashScratch, "cat >> tmp/session/x/state.md <<'EOF'\n  -- never write > tmp/out.log\nEOF", false},
		{"scratch", bashScratch, "cat <<'EOF' >> tmp/session/x/a.md\nuse tee tmp/x.log\nEOF", false},
		{"scratch", bashScratch, "cat <<EOF > tmp/session/x/b.md\n> tmp/out.log $HOME\nEOF", false},
		{"scratch", bashScratch, "cat > tmp/out.log <<'EOF'\nhello\nEOF", true},
		{"scratch", bashScratch, "bash <<'EOF'\n./le doc check all > tmp/out.log\nEOF", true},
		{"scratch", bashScratch, "cat <<'EOF' | bash\n./le doc check all > tmp/out.log\nEOF", true},
		{"scratch", bashScratch, "python3 - <<'EOF'\n# > tmp/out.log\nEOF", true},
		{"scratch", bashScratch, "cat <<EOF > tmp/session/x/c.md\n$(echo x > tmp/out.log)\nEOF", true},
		{"scratch", bashScratch, "X=1 cat <<'EOF' >> tmp/session/x/d.md\n> tmp/out.log\nEOF", true},
		{"scratch", bashScratch, "cat >> tmp/session/x/e.md <<'EOF'\n> tmp/out.log\nEOF\n./le spec current", true},
	})
}
