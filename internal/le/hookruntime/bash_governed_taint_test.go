package hookruntime

import (
	"regexp"
	"strings"
	"testing"
)

// TestGovernedTaintCatchesVariablePaths drives the pretool-bash hook with a
// write whose governed path reaches the writer through a variable, a pipe or a
// cd. The method is the hook's own entry point, so the taint sources, the sinks
// and the escape are judged together.
//
// It exists because the guard saw only a literal plan/ beside the write, and a
// `while read` loop over `find plan` rewrote 44 spec files on 2026-09-08. The
// allowed rows prove a read into scratch, a read-only editor and a read after a
// cd stay free.
func TestGovernedTaintCatchesVariablePaths(t *testing.T) {
	tests := []governedCase{
		{"assigned-variable", `f=plan/x.md; sed -i 's/a/b/' "$f"`, true},
		{"assigned-bare-tree", `d="ai/rules"; sed -i 's/a/b/' "$d/commands.md"`, true},
		{"for-loop", `for f in plan/*.md; do sed -i 's/a/b/' "$f"; done`, true},
		{"for-loop-braced", `for f in plan/*.md; do perl -pi -e 's/a/b/' "${f}"; done`, true},
		{"for-loop-quoted-semicolon", `for f in plan/*.md; do sed -i 's/a/b/;s/c/d/' "$f"; done`, true},
		{"for-loop-redirect", `for f in plan/*.md; do sed 's/a/b/' x > "$f"; done`, true},
		{"for-loop-tee", `for f in plan/*.md; do echo x | tee -a "$f"; done`, true},
		{"for-loop-copy", `for f in plan/*.md; do cp new.md "$f"; done`, true},
		{"while-read-pipe", `find plan -name '*.md' | while read -r f; do sed -i 's/a/b/' "$f"; done`, true},
		{"while-read-git-ls-files", `git ls-files ai/rules | while IFS= read -r f; do sed -i 's/a/b/' "$f"; done`, true},
		{"while-read-process-substitution", `while read -r f; do sed -i 's/a/b/' "$f"; done < <(find plan -name x)`, true},
		{"xargs", `find plan/ -name x | xargs sed -i 's/a/b/'`, true},
		{"find-exec", `find plan -name '*.md' -exec sed -i 's/a/b/' {} +`, true},
		{"command-substitution", `sed -i 's/a/b/' $(find plan -name '*.md')`, true},
		{"cd-in-place", `cd plan && sed -i 's/a/b/' x.md`, true},
		{"cd-redirect", `cd ai/rules && echo x >> commands.md`, true},
		// F2: `>&` onto a file through a cd or a variable, which bash writes
		// as `&>`; a descriptor (`2>&1`, `2>&"1"`) and a close (`>&-`) stay free.
		// These lines parse, so the syntax tree reads each `>&` and its target
		// (governedPlainRedirects), whether or not the line is a reader line.
		{"cd-duplicate", `cd plan && echo x >& release/x.md`, true},
		{"cd-duplicate-quoted", `cd plan && echo x >& "release/x.md"`, true},
		{"cd-duplicate-digit-led-name", `cd plan && echo x >&1x.md`, true},
		{"cd-duplicate-dash-led-name", `cd plan && echo x >&-x.md`, true},
		{"variable-duplicate", `d=plan/release; echo x >& "$d"/x.md`, true},
		{"variable-duplicate-braced", `d=plan/release; echo x >&${d}/x.md`, true},
		{"cd-stderr-onto-stdout", `cd plan && awk 1 x.md 2>&1`, false},
		{"cd-stderr-onto-quoted-descriptor", `cd plan && awk 1 x.md 2>&"1"`, false},
		{"cd-close-stdout", `cd plan && awk 1 x.md >&-`, false},
		{"for-loop-over-tmp", `for f in tmp/*.md; do sed -i 's/a/b/' "$f"; done`, false},
		{"read-into-scratch", `S=tmp/session/x/scratch; grep x plan/a.md > "$S/out"`, false},
		{"read-only-editor", `f=plan/x.md; sed -n p "$f"`, false},
		{"while-read-reads", `find plan -name '*.md' | while read -r f; do grep -c x "$f"; done`, false},
		{"cd-read", `cd plan && grep x a.md`, false},
		{"cd-read-discarded", `cd plan && grep x a.md > /dev/null 2>&1`, false},
		{"xargs-over-tmp", `find tmp/planning -name x | xargs sed -i 's/a/b/'`, false},
		{"admitted", `ZE_ADMIT_GOVERNED_WRITE="bulk rename reviewed" for f in plan/*.md; do sed -i 's/a/b/' "$f"; done`, false},
	}
	assertGovernedRefusals(t, tests)
}

// TestGovernedWriteReadsTheLineBashRuns is B1 and B2 of the review of the
// clobber and duplicate routes. It calls bashGovernedWrite alone
// (judgeGuardRows), so another guard's refusal of a here-document or of a `$`
// before a backslash-newline cannot answer for it, and it sits outside the
// verdict corpus (corpusSourceTests), whose table holds HEAD's lines.
// VALIDATES: a line whose tree names fewer commands than bash runs
// (treeMisreadsLine) is judged by its text, as a line that does not parse
// is, a forced overwrite (`>!`, `>&!`) its tree hides included, while one its
// tree shows is still refused; and every route reads the line also with each
// backslash-newline bash joins removed, so an operator or a target split by
// one is read, while a newline after an escaped backslash still ends its
// statement.
// PREVENTS: a clobber into plan/ in a here-document body the parser starts a
// line late (a comment that ends in a backslash), or in a substitution after
// `$` and a backslash-newline, and a `>|`, `>&` or target split across a
// backslash-newline, each writing a governed file unrefused.
func TestGovernedWriteReadsTheLineBashRuns(t *testing.T) {
	judgeGuardRows(t, t.TempDir(), []guardRow{
		// B1: the tree misreads the line.
		{"governed", bashGovernedWrite, "cat <<EOF # \\\nEOF\necho hi >| plan/a.md\nEOF", true},
		{"governed", bashGovernedWrite, "echo \"$\\\n(echo hi >| plan/a.md)\"", true},
		{"governed", bashGovernedWrite, "cat <<EOF # \\\nEOF\necho hi >! plan/a.md\nEOF", true},
		{"governed", bashGovernedWrite, "cat <<EOF # \\\nEOF\necho hi >&! plan/a.md\nEOF", true},
		{"governed", bashGovernedWrite, "echo \"$\\\n(echo hi >! plan/a.md)\"", true},
		{"governed", bashGovernedWrite, "echo \"$\\\n(echo hi >&! plan/a.md)\"", true},
		// Control bytes (\r, \x00) the parser strips or drops must never trust the AST.
		{"governed", bashGovernedWrite, "cat <<EOF # \\\x00\nEOF\necho hi >| plan/a.md\nEOF", true},
		{"governed", bashGovernedWrite, "echo \"$\x00\\\n(echo hi >| plan/a.md)\"", true},
		{"governed", bashGovernedWrite, "cat <<EOF # \\\r\nEOF\necho hi >| plan/a.md\nEOF", true},
		{"governed", bashGovernedWrite, "echo \"$\\\r\n(echo hi >| plan/a.md)\"", true},
		// A forced overwrite the misread tree still shows, onto a target the
		// text routes do not read as governed.
		{"governed", bashGovernedWrite, "echo x >!./plan/a.md # c \\\ntrue", true},
		// B2: a backslash-newline inside or after an operator, or in a target.
		{"governed", bashGovernedWrite, "echo hi >|\\\n plan/a.md", true},
		{"governed", bashGovernedWrite, "echo hi >\\\n| plan/a.md", true},
		{"governed", bashGovernedWrite, "echo hi >\\\n& plan/a.md", true},
		{"governed", bashGovernedWrite, "echo hi > pl\\\nan/a.md", true},
		{"governed", bashGovernedWrite, "echo hi > \\\n plan/a.md", true},
		// A newline after an escaped backslash ends the statement, so the
		// assignment it starts still taints the sed target.
		{"governed", bashGovernedWrite, "echo a\\\\\nf=plan/x.md; sed -i 's/a/b/' \"$f\"", true},
		{"governed", bashGovernedWrite, "grep -n Status \\\n plan/a.md", false},
	})
}

// TestGovernedWriteReadsAwkComparisons calls bashGovernedWrite alone, as the
// main thread and as a subagent after its identity line (hereBodyProbe).
// VALIDATES: a `>` before the first `{` of a bare awk's single-quoted program
// is a comparison, not a redirection, read from the syntax tree on a line
// whose nodes are all of a plain kind, so nothing may give the name awk to
// another program or read the program back as text (awkComparisonsMasked,
// awkMaskDefeated); every other `>` on such a line, and every `>` on any
// other line, is read as before.
// PREVENTS: "Blocked: shell write to plan/ or ai/rules/" for the read-only
// line of 2026-12-04, `cd <root>/plan/journal; ... awk -F'|' 'NR>2{print
// $2...}' ...`, whose `NR>2` the cd route read as a write of `2{print`; and,
// in the other direction, a write into plan/ passing for the same reading:
// through awk's own print, a system() or getline command, a `-v` value, a
// shell, a function or a PATH that gives the name awk to another program
// (bound by an assignment, a loop variable, `[[`, an expansion, a named
// descriptor or `wait -p`), or a shell that runs the masked program as text
// read back through `$_` or `/proc/$$`.
func TestGovernedWriteReadsAwkComparisons(t *testing.T) {
	root := t.TempDir()
	passing := []string{
		"cd " + root + "/plan/journal; head -12 identity-default-hides-a-mapping.md | cut -c1-200; " +
			`awk -F'|' 'NR>2{print $2"|"$3"|"substr($4,1,80)"|"substr($6,1,60)}' identity-default-hides-a-mapping.md | tail -20; ` +
			"echo ---; head -8 two-owners-share-one-name.md | cut -c1-300; echo ---; head -8 field-carries-two-meanings.md | cut -c1-300",
		`cd plan/journal && awk 'NR>2{print $2}' a.md`,
		`cd plan && awk -F: -v n=2 -- 'NR>n && $3>=5' a.md | sort`,
	}
	refused := []string{
		`cd plan && echo x > r/x.md`,
		`cd plan/journal; awk 'NR>2{print $2}' f > out.md`,
		`cd plan && awk '{print > "x.md"}' f`,
		`cd plan && awk 'NR>2{print > "x.md"}' f`,
		`cd plan && awk -v 'c=echo x > y.md' 'BEGIN{system(c)}' f`,
		`cd plan && awk 'system("echo x > y.md")' f`,
		`cd plan && awk '"echo x > y.md" | getline' f`,
		`cd plan && bash -c 'echo x > y.md'`,
		`awk() { eval "$1"; }; cd plan; awk 'echo x >y.md'`,
		`cd plan && PATH=/tmp/x awk 'x>y.md' f`,
		// Each of these may give the name awk to another program first.
		`cd plan && alias awk='sh -c'; awk 'echo x >y.md'`,
		`hash -p /bin/sh awk; cd plan; awk 'echo x >y.md'`,
		`cd plan && eval 'awk() { sh -c "$1"; }'; awk 'echo x >y.md'`,
		`cd plan && export PATH=/tmp/x; awk 'x>y.md' f`,
		`cd plan && path+=(/tmp/x); awk 'x>y.md' f`,
		`cd plan && : ${PATH:=/tmp/x}; awk 'x>y.md' f`,
		`cd plan && awk 'NR>2' f | sh -c 'cat > y.md'`,
		`awk 'NR>2{print}' f > plan/x.md`,
		`awk '{print > "plan/x.md"}' f`,
		// Each of these may read the masked program back as text for a shell.
		`awk 'echo hi>plan/a.md' </dev/null; sh -c "$_"`,
		`cd plan; awk 'echo hi>a.md' </dev/null; echo "$_" | sh`,
		`cd plan && cat /proc/$$/cmdline | sh; awk 'x>y.md' f`,
		// Each of these binds PATH in a node kind that is not plain.
		`for PATH in 0; do :; done; cd plan; awk 'x>y.md' f`,
		`cd plan && select PATH in 0; do break; done; awk 'x>y.md' f`,
		`cd plan && [[ PATH=0 -eq 0 ]]; awk 'x>y.md' f`,
		`cd plan && : ${x:PATH=0}; awk 'x>y.md' f`,
		`cd plan && true {PATH}>/dev/null; awk 'x>y.md' f`,
		`cd plan && wait -p PATH; awk 'x>y.md' f`,
		// zsh precommand modifiers and builtins, and bash test/[ subscript binding.
		`cd plan && noglob eval 'awk() { sh -c "$1"; }'; awk 'echo hi>a.md'`,
		`cd plan && nocorrect eval 'awk() { sh -c "$1"; }'; awk 'echo hi>a.md'`,
		`cd plan && repeat 1 eval 'awk() { sh -c "$1"; }'; awk 'echo hi>a.md'`,
		`cd plan && noglob export PATH=/evil; awk 'echo hi>a.md'`,
		`cd plan && zformat -f PATH %s s:/evil; awk 'echo hi>a.md'`,
		`cd plan && zregexparse PATH p2 "a" "/a/"; awk 'echo hi>a.md'`,
		`cd plan && test -v 'a[PATH=0]'; awk 'x>y.md'`,
		`cd plan && [ -v 'a[PATH=0]' ]; awk 'x>y.md'`,
		// GNU awk strongly-typed regexp constants (@/.../) and pattern-level system/getline.
		`cd plan && printf "x\n" | awk 'system(@/echo hi>a.md/)'`,
		`cd plan && printf "x\n" | awk '@/echo hi>a.md/ | getline'`,
		`cd plan && printf "x\n" | awk 'system(/x>y.md/)'`,
		// Carriage returns and NUL bytes disable AST masking.
		"cd plan && awk 'NR>2{print}' f\x00",
		"cd plan && awk 'NR>2{print}' f\r",
	}
	for _, command := range passing {
		main, subagent := hereBodyProbe(t, root, "bashGovernedWrite", command)
		if main.code != 0 {
			t.Errorf("main thread, %q: refused %q", command, main.message)
		}
		if subagent.code != 0 {
			t.Errorf("subagent, %q: refused %q", command, subagent.message)
		}
	}
	for _, command := range refused {
		main, subagent := hereBodyProbe(t, root, "bashGovernedWrite", command)
		if main.code != 2 {
			t.Errorf("main thread, %q: got code %d, want 2", command, main.code)
		}
		if subagent.code != 2 {
			t.Errorf("subagent, %q: got code %d, want 2", command, subagent.code)
		}
	}
}

// TestGovernedLiteralRouteStepsOverQuotedSemicolon drives the pretool-bash hook
// with a literal governed path behind a quoted word that holds a semicolon.
//
// It exists because the literal routes' argument class stopped at every `;`,
// so `sed -i 's/a/b/;s/c/d/' plan/x.md` ended its segment inside the script
// and wrote the spec unrefused. The quoted-path rows prove the widened class
// still reaches a path inside quotes.
func TestGovernedLiteralRouteStepsOverQuotedSemicolon(t *testing.T) {
	assertGovernedRefusals(t, []governedCase{
		{"sed-quoted-semicolon", `sed -i 's/a/b/;s/c/d/' plan/x.md`, true},
		{"perl-quoted-semicolon", `perl -pi -e 's/a/b/;s/c/d/' "ai/rules/commands.md"`, true},
		{"sed-dot-slash-quoted-path", `sed -i 's/a/b/' "./plan/x.md"`, true},
		{"copy-quoted-semicolon", `cp 'a;b.md' plan/x.md`, true},
		{"sed-then-read", `sed -i 's/a/b/' tmp/x; grep y plan/x.md`, false},
		{"sed-read-only-quoted-semicolon", `sed -n 's/a/b/;p' plan/x.md`, false},
	})
}

// TestGovernedPathStartsAtTheTree drives the pretool-bash hook with paths that
// merely contain plan/ or ai/rules/ and with paths into the real trees.
//
// It exists because every route matched the tree name anywhere in an argument,
// so an in-place edit of internal/le/ai/rules/digest_test.go, and a commit whose
// quoted body described one, were refused as writes to the rule tree on
// 2026-11-19. Only a literal relative path that starts with an ordinary
// directory name is freed. The blocked rows are the spellings a first, wider
// narrowing admitted (found by independent review): a root from an expansion
// or a variable, a path built by a string join, a pattern-filtered file list,
// a hidden-directory worktree, another checkout's absolute path, a brace and a
// non-normalised path.
func TestGovernedPathStartsAtTheTree(t *testing.T) {
	assertGovernedRefusals(t, []governedCase{
		{"sed-nested-ai-rules", `sed -i '' -e 's/a/b/' internal/le/ai/rules/digest_test.go`, false},
		{"perl-nested-plan", `perl -pi -e 's/a/b/' internal/le/plan/x.go`, false},
		{"quoted-nested-path", `sed -i 's/a/b/' "internal/le/ai/rules/x.go"`, false},
		{"python-nested-path", `python3 -c "open('internal/le/ai/rules/x.go','w').write('x')"`, false},
		{"commit-body-prose", `./le commit create subject x body "an in-place sed -i of internal/le/ai/rules/x.go" file y`, false},
		{"assigned-nested", `f=internal/le/plan/x.go; sed -i 's/a/b/' "$f"`, false},
		{"dot-dot-plan", `sed -i 's/a/b/' ../plan/x.md`, true},
		{"dot-slash-ai-rules", `sed -i 's/a/b/' ./ai/rules/x.md`, true},
		{"python-tree-path", `python3 -c "open('plan/x.md','w').write('x')"`, true},
		{"project-dir-expansion", `sed -i 's/a/b/' "$CLAUDE_PROJECT_DIR/plan/x.md"`, true},
		{"pwd-expansion", `sed -i 's/a/b/' $PWD/ai/rules/commands.md`, true},
		{"toplevel-substitution", `perl -pi -e 's/a/b/' "$(git rev-parse --show-toplevel)/plan/x.md"`, true},
		{"tilde-path", `sed -i 's/a/b/' ~/Code/ze/main/plan/x.md`, true},
		{"assigned-root", `R=/srv/ze/main; sed -i 's/a/b/' "$R/plan/x.md"`, true},
		{"python-fstring", `python3 -c "root='.'; open(f'{root}/plan/x.md','w').write('x')"`, true},
		{"python-concat", `python3 -c "import os; open(os.getcwd()+'/plan/x.md','w').write('x')"`, true},
		{"node-template", "node -e \"require('fs').writeFileSync(`${process.cwd()}/plan/x.md`,'x')\"", true},
		{"grep-anchored-feed", `git ls-files | grep '^plan/' | xargs sed -i 's/a/b/'`, true},
		{"find-path-glob", `find . -path '*/plan/*.md' -exec sed -i 's/a/b/' {} +`, true},
		{"worktree-plan", `sed -i 's/a/b/' .claude/worktrees/x/plan/y.md`, true},
		{"other-checkout-absolute", `sed -i 's/a/b/' /srv/other/plan/x.md`, true},
		{"brace-expansion", `sed -i 's/a/b/' {plan/a.md,plan/b.md}`, true},
		{"dot-dot-through-dir", `sed -i 's/a/b/' tmp/../ai/rules/x.md`, true},
		{"dot-dot-after-nested-tree", `sed -i 's/a/b/' internal/le/ai/rules/../../../plan/x.md`, true},
		{"second-path-in-word", `sed -i 's/a/b/' internal/le/plan/a.go,plan/b.md`, true},
		{"dot-slash-nested", `sed -i 's/a/b/' ./internal/le/ai/rules/x.go`, false},
		{"tree-with-nested-name-redirect", `echo x > plan/learned/plan/x.md`, true},
		{"tree-with-nested-name-copy", `cp new.md plan/ai/rules/x.md`, true},
		{"rules-with-nested-plan", `sed -i 's/a/b/' ai/rules/points/plan/x.md`, true},
		{"climb-back-four", `perl -pi -e 's/a/b/' internal/le/ai/rules/../../../../ai/rules/commands.md`, true},
		{"climb-back-into-plan", `sed -i 's/a/b/' internal/plan/../../plan/x.md`, true},
		{"trailing-in-place-fan-out", `find plan -name '*.md' | xargs perl -pe 's/a/b/' -i`, true},
	})
	root := t.TempDir()
	for _, command := range []string{
		`sed -i 's/a/b/' ` + root + `/plan/x.md`,
		`sed -i 's/a/b/' "` + root + `/ai/rules/x.md"`,
		`echo x > ` + root + `/plan/x.md`,
		`cp new.md ` + root + `/ai/rules/x.md`,
	} {
		code, _, message := runHook(t, root, "pretool-bash", map[string]any{
			"tool_name":  "Bash",
			"tool_input": map[string]any{"command": command},
		})
		if code != 2 {
			t.Errorf("a write through the checkout root %q was admitted (code %d): %s", command, code, message)
		}
	}
}

// TestGovernedSinksDeriveFromLiteralRoutes asserts that every literal route the
// taint sinks derive from ends in the governed tree. governedSink returns a
// route that does not unchanged, which keeps the hook narrow but silently
// blinds that sink, so the drift fails here instead.
func TestGovernedSinksDeriveFromLiteralRoutes(t *testing.T) {
	routes := map[string]*regexp.Regexp{
		"governedSed":       governedSed,
		"governedRedirect":  governedRedirect,
		"governedTee":       governedTee,
		"governedCopy":      governedCopy,
		"governedClobber":   governedClobber,
		"governedDuplicate": governedDuplicate,
	}
	for name, route := range routes {
		if !strings.HasSuffix(route.String(), governedPath.String()) {
			t.Errorf("%s = %q does not end in governedPath %q, so its taint sink matches nothing",
				name, route.String(), governedPath.String())
		}
	}
}

// governedCase is one command and whether the governed-write guard refuses it.
type governedCase struct {
	name    string
	command string
	blocked bool
}

// assertGovernedRefusals runs each case through the pretool-bash entry point
// and checks the refusal and its exit code.
func assertGovernedRefusals(t *testing.T, tests []governedCase) {
	t.Helper()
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
