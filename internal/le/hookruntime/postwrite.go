// Design: docs/architecture/core-design.md -- native post-edit hook policy
package hookruntime

import (
	stdcontext "context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	leexec "github.com/ze-software/ze/internal/le/exec"
	"github.com/ze-software/ze/internal/le/gitenv"
	"github.com/ze-software/ze/internal/le/go/lintversion"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/heavytool"
	"github.com/ze-software/ze/internal/le/job"
	specjournal "github.com/ze-software/ze/internal/le/spec/journal"
)

func existingGo(ctx context, skipTest bool) bool {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
		return false
	}
	if !strings.HasSuffix(ctx.path, ".go") {
		return false
	}
	if skipTest && strings.HasSuffix(ctx.path, "_test.go") {
		return false
	}
	info, err := os.Stat(absolutePath(ctx))
	return err == nil && info.Mode().IsRegular()
}

func readEdited(ctx context) string {
	body, err := os.ReadFile(absolutePath(ctx))
	if err != nil {
		return ""
	}
	return string(body)
}

// generatedMarkerRE is the line Go defines for generated source. One line, at
// the start of a line, exactly as `go generate` specifies it.
var generatedMarkerRE = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// postLintPackage returns the single-package pattern for the edited file:
// "." for a module-root file, "./<dir>" otherwise. It deliberately omits "/..."
// because postLintVerdict judges only the edited file, and a recursive pattern
// makes an edit in a parent directory lint every subpackage beneath it.
func postLintPackage(relative string) string {
	dir := filepath.ToSlash(filepath.Dir(relative))
	if dir == "." {
		return "."
	}
	return "./" + dir
}

// postLintCommand builds the golangci-lint run over the edited file's package.
//
// --allow-parallel-runners skips golangci-lint's machine-wide lock so an edit
// hook never blocks behind or dies against a sibling linter inside its 60s
// budget. -j caps workers to one job's core share (gotoolchain.CoresPerJob).
//
// --new-from-rev makes golangci-lint's revgrep run `git status` and `git diff`
// on lint's own context, and its 30s timeout SIGKILLs them. Killed while
// refreshing the index, they left an empty .git/index.lock that blocked every
// session's git writes (three times on 2026-10-23/24), so the environment tells
// git to skip that optional refresh.
//
// linter is the real golangci-lint with the environment `le exec` gives it
// (postLinter), never the shim, so the run is this hook's own child and its
// budget's SIGKILL ends the linter itself.
func postLintCommand(timeout stdcontext.Context, linter job.Tool, module, relative string) *exec.Cmd {
	command := exec.CommandContext(timeout, linter.Path, "run", "-j", strconv.Itoa(gotoolchain.CoresPerJob()), "--allow-parallel-runners", "--new-from-rev=HEAD", "--timeout=30s", postLintPackage(relative)) //nolint:gosec // the real golangci-lint from PATH, run on the package the developer just edited
	command.Dir = module
	command.Env = gitenv.ReadOnlyPatch(linter.Environ)
	return command
}

// formatErrorsMax bounds the syntax errors formatVerdict prints: the first one
// is usually the cause of the rest.
const formatErrorsMax = 5

// formatVerdict reads the post-edit gofmt run. gofmt refuses a file it cannot
// parse, so its failure is the one check a subagent's edit gets that the file
// is valid Go: the edit is refused with gofmt's own lines, which name the line
// and column. A run that ended because its time ran out judged nothing, and the
// lint after it does not run, so it says so in a blocking verdict, the only one
// that reaches the agent. It answers nil for a file gofmt formatted.
func formatVerdict(file, output string, runErr error, expired bool) *verdict {
	if runErr == nil {
		return nil
	}
	if expired {
		return &verdict{2, yellow + "⚠ gofmt did not finish on " + file + " in 30s, so its syntax and its lint are unchecked" + reset + "\n" +
			"  -- The edit is on disk. The machine is likely overloaded: ./le job report shows what runs.\n" +
			"  -- To check the file later: ./le go style check path " + file}
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) > formatErrorsMax {
		lines = lines[:formatErrorsMax]
	}
	return &verdict{2, red + bold + "✘ gofmt cannot format " + file + reset + "\n  " + strings.Join(lines, "\n  ") +
		"\n  " + runErr.Error() + "\n  -- The edit is on disk, unformatted. Fix the first error named above and edit the file again."}
}

// postLinter resolves the linter the post-edit lint runs, for the edited
// module. The golangci-lint on PATH is most often the shim `le setup` writes,
// and the shim starts `le exec golangci-lint`, which waits for a job slot and
// runs the linter inside it (job.HoldTool). The post-edit lint stays outside
// job admission: it is the main thread's own check of the file it just wrote,
// bounded by postLintBudget and -j (gotoolchain.CoresPerJob) with
// --allow-parallel-runners, and a wait for a slot on every Go edit would spend
// that budget behind a test run. So it resolves the tool the way `le exec`
// does (leexec.Program: the tool the first shim on PATH records, so this lint
// runs the binary the shim runs, or else PATH with the shims skipped; the
// per-user caches; the checkout's GOROOT) and runs it directly. The cost: this lint is never a row
// of `./le job report`, and it can run beside a slot's work.
func postLinter(module string) (job.Tool, error) {
	return leexec.Program(module, []string{heavytool.Linter}, os.Environ())
}

// ze point: quality/linting/fix-lint-issues-never-disable-a-linter
// postFormatGo formats the edited Go file, then refuses the main thread's edit
// while the linter still reports an issue in its package. A generated file is
// left as its generator wrote it: formatting one here writes a shape the
// generator will never reproduce, and the output check that compares the two
// then reads the file as out of date with nothing in the tree to explain why.
//
// A subagent's edit (fromSubagent) is formatted and never linted: the lint is
// heavy work outside job admission, and heavy work starts in the main thread.
// It answers no verdict for the lint, so the changed-code lint of that package
// is owed by the agent's report, as its start text says (subagentCallRules).
func postFormatGo(ctx context) *verdict {
	if !existingGo(ctx, false) {
		return nil
	}
	if generatedMarkerRE.MatchString(readEdited(ctx)) {
		return nil
	}
	module := filepath.Dir(absolutePath(ctx))
	for module != filepath.Dir(module) {
		if _, err := os.Stat(filepath.Join(module, "go.mod")); err == nil {
			break
		}
		module = filepath.Dir(module)
	}
	if _, err := os.Stat(filepath.Join(module, "go.mod")); err != nil {
		return nil
	}
	if binary, err := exec.LookPath("gofmt"); err == nil {
		timeout, cancel := stdcontext.WithTimeout(stdcontext.Background(), 30*time.Second)
		command := exec.CommandContext(timeout, binary, "-w", absolutePath(ctx)) //nolint:gosec // gofmt from PATH, run on the file the developer just edited
		output, runErr := command.CombinedOutput()
		expired := timeout.Err() != nil
		cancel()
		if refusal := formatVerdict(ctx.path, string(output), runErr, expired); refusal != nil {
			return refusal
		}
	}
	if binary, err := exec.LookPath("goimports"); err == nil {
		timeout, cancel := stdcontext.WithTimeout(stdcontext.Background(), 30*time.Second)
		command := exec.CommandContext(timeout, binary, "-local", "github.com/ze-software/ze", "-format-only", "-w", absolutePath(ctx)) //nolint:gosec // goimports from PATH, run on the file the developer just edited
		_, _ = command.CombinedOutput()
		cancel()
	}
	if fromSubagent(ctx) {
		return nil
	}
	relative, _ := filepath.Rel(module, absolutePath(ctx))
	pkg := postLintPackage(relative)
	linter, err := postLinter(module)
	if err != nil {
		return lintNotRun(pkg, "golangci-lint could not be resolved past the le shims", err.Error(), "./le setup tools")
	}
	if refusal := postLintRelease(stdcontext.Background(), lintversion.Run, linter, module, pkg); refusal != nil {
		return refusal
	}
	waitStart := time.Now()
	releaseSlot, slotErr := acquirePostLintSlot(ctx.root, postLintWaitBudget)
	waitTook := time.Since(waitStart)
	if slotErr != nil {
		job.RecordUnadmitted(ctx.root, "post-edit-lint", postLintTelemetryDetail(pkg, "slot-full", waitTook, 0), waitTook)
		return lintNotRun(pkg, slotErr.Error(), "", "")
	}
	defer releaseSlot()
	runStart := time.Now()
	timeout, cancel := stdcontext.WithTimeout(stdcontext.Background(), postLintBudget)
	output, runErr := postLintCommand(timeout, linter, module, relative).CombinedOutput()
	expired := timeout.Err() != nil
	cancel()
	runTook := time.Since(runStart)
	totalTook := waitTook + runTook
	job.RecordUnadmitted(ctx.root, "post-edit-lint", postLintTelemetryDetail(pkg, postLintOutcome(runErr, expired), waitTook, runTook), totalTook)
	return postLintVerdict(pkg, filepath.ToSlash(relative), string(output), runErr, expired)
}

func postLintTelemetryDetail(pkg, outcome string, waitTook, runTook time.Duration) string {
	var tb textbuf.Buffer
	return tb.Str(pkg).Str(" outcome=").Str(outcome).
		Str(" wait=").Int(int64(waitTook / time.Second)).Str("s run=").Int(int64(runTook / time.Second)).Byte('s').String()
}

func postLintOutcome(runErr error, expired bool) string {
	if expired {
		return "timeout"
	}
	if runErr == nil {
		return "ok"
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) && exitErr.ExitCode() == lintIssuesFound {
		return "issues"
	}
	return "error"
}

const (
	// postLintMaxConcurrent bounds how many unadmitted post-edit golangci-lint
	// processes run at the same time across all sessions sharing this checkout.
	// Without a cap, concurrent edits stack unbounded parallel linters on top
	// of admitted jobs and commit gates.
	postLintMaxConcurrent = 2
	// postLintWaitBudget bounds how long a post-edit lint waits for one of the
	// concurrent slots before reporting lintNotRun instead of piling onto an
	// overloaded host.
	postLintWaitBudget = 15 * time.Second
	// postLintSlotPoll is how often a waiting post-edit lint retries the
	// non-blocking slot flocks.
	postLintSlotPoll = 50 * time.Millisecond
)

// acquirePostLintSlot claims one of postLintMaxConcurrent advisory flock slots
// under <root>/tmp/.ze-postlint-slot-<i>.lock (following a symlinked tmp/).
// When <root>/tmp does not exist as a directory (minimal unit-test fixtures),
// it returns a no-op release so fixture tests stay free of extra directories.
func acquirePostLintSlot(root string, wait time.Duration) (func(), error) {
	if root == "" {
		return func() {}, nil
	}
	tmpDir := filepath.Join(root, "tmp")
	info, err := os.Stat(tmpDir)
	if errors.Is(err, os.ErrNotExist) {
		return func() {}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", tmpDir, err)
	}
	if !info.IsDir() {
		return func() {}, nil
	}
	deadline := time.Now().Add(wait)
	for {
		for slot := range postLintMaxConcurrent {
			lockPath := filepath.Join(tmpDir, ".ze-postlint-slot-"+strconv.Itoa(slot)+".lock")
			release, ok := tryPostLintSlot(lockPath)
			if ok {
				return release, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%d other post-edit lints held all slots for %s", postLintMaxConcurrent, wait)
		}
		time.Sleep(postLintSlotPoll)
	}
}

func tryPostLintSlot(lockPath string) (func(), bool) {
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // lock path is constructed under root/tmp
	if err != nil {
		return nil, false
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // file descriptor fits an int
		_ = file.Close()
		return nil, false
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) //nolint:gosec // file descriptor fits an int
		_ = file.Close()
	}, true
}

// postLintRelease answers nil when linter is the golangci-lint release the
// repository pins, and otherwise the "lint did NOT run" verdict, whose reason
// names the installed and pinned releases and whose fix is CI's install line
// run in module (lintversion.Check). A linter of another release runs and
// answers, and its answer differs from CI's: v2.14.0 printed "0 issues" on
// code CI's v2.15.0 refused, so its silence is not a pass. ask is
// lintversion.Run; a test answers without a binary.
func postLintRelease(ctx stdcontext.Context, ask lintversion.Ask, linter job.Tool, module, pkg string) *verdict {
	refusal := lintversion.Check(ctx, ask, linter.Path, linter.Environ, module)
	if refusal == nil {
		return nil
	}
	return lintNotRun(pkg, lintversion.Line(refusal), "", refusal.Fix())
}

// postLintBudget is how long the post-edit lint may take, the wait for
// golangci-lint's machine-wide lock included. The hook's own timeout in
// .claude/settings.json is 90s, so the verdict is written before it fires.
const postLintBudget = 60 * time.Second

// lintIssuesFound is golangci-lint's exit code for a run that completed and
// found issues (pkg/exitcodes IssuesFound). Every other non-zero code is a run
// that did not complete: a failure, its own timeout, a load error.
const lintIssuesFound = 1

// postLintVerdict reads one post-edit lint run. Only a clean exit is a pass and
// only exit 1 is a list of issues; a run killed at the budget, stopped at its
// own timeout or failed before analysis is said as a run that did NOT happen.
// Before this distinction a killed run printed nothing and read as clean, so
// the author was told nothing about a package no linter had looked at.
//
// The run covers the whole package, but only the edited file's issues block.
// --new-from-rev=HEAD reports every uncommitted change in the package, and in
// this shared checkout most of those are another session's: blocking on them
// handed one agent another agent's work, in its context, on every edit. A
// package that does not build blocks whichever file broke it, because an edit
// here can break a sibling file, and a broken package build is everyone's.
func postLintVerdict(pkg, file, output string, runErr error, expired bool) *verdict {
	if expired {
		return lintNotRun(pkg, "it ran past "+postLintBudget.String()+", most often waiting behind another session's lint", output, "")
	}
	if runErr == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) {
		return lintNotRun(pkg, runErr.Error(), output, "")
	}
	if exitErr.ExitCode() != lintIssuesFound {
		return lintNotRun(pkg, "golangci-lint stopped with "+exitErr.String(), output, "")
	}
	if lintTypecheckRE.MatchString(output) {
		// A compile failure is one multi-line issue whose first line names
		// whichever file golangci-lint loaded first, so it cannot be judged
		// by file. The package does not build, which blocks every author.
		lines := make([]string, 0, 4)
		lines = append(lines, yellow+"⚠ lint: "+pkg+" does not build"+reset)
		for line := range strings.SplitSeq(output, "\n") {
			if lintIssueRE.MatchString(line) && len(lines) < 4 {
				lines = append(lines, "  "+dim+line+reset)
			}
		}
		return &verdict{2, strings.Join(lines, "\n")}
	}
	headers := lintIssueRE.FindAllStringSubmatch(output, -1)
	if len(headers) == 0 {
		// Exit 1 with no issue line this parser recognizes: the output format
		// moved under it. Blocking with the raw text is the answer that cannot
		// pass a package nobody judged.
		return lintNotRun(pkg, "its issues could not be read from the output", output, "")
	}
	owned := make([]string, 0, len(headers))
	foreign := 0
	for _, header := range headers {
		if header[1] == file {
			owned = append(owned, header[0])
			continue
		}
		foreign++
	}
	if len(owned) == 0 {
		// Code 0 reaches the person watching, never the agent's context.
		return &verdict{0, dim + "lint: " + file + " is clean; " + strconv.Itoa(foreign) + " issue(s) in other changed files of " + pkg + reset}
	}
	const maxDisplayedLintIssues = 15
	shown := min(maxDisplayedLintIssues, len(owned))
	lines := make([]string, 0, shown+2)
	lines = append(lines, yellow+"⚠ lint: "+strconv.Itoa(len(owned))+" issue(s) in "+file+reset)
	for _, header := range owned[:shown] {
		lines = append(lines, "  "+dim+header+reset)
	}
	if len(owned) > shown {
		lines = append(lines, "  "+dim+"... and "+strconv.Itoa(len(owned)-shown)+" more issue(s)"+reset)
	}
	return &verdict{2, strings.Join(lines, "\n")}
}

// lintIssueRE matches the first line of one golangci-lint text-format issue,
// `path.go:line:col: message (linter)`, capturing the path. The source excerpt
// and caret lines that follow it, and the closing per-linter summary, never
// match, so each issue is counted once.
var lintIssueRE = regexp.MustCompile(`(?m)^([^\s:]+\.go):\d+(?::\d+)?: .*$`)

// lintTypecheckRE matches the closing summary's typecheck row, `* typecheck: N`,
// the one place a compile failure names its linter on a line of its own.
var lintTypecheckRE = regexp.MustCompile(`(?m)^\* typecheck: \d+`)

// lintNotRun is the verdict for a lint run that did not complete. It blocks
// (code 2) because only a blocking post-tool verdict reaches the agent, and an
// agent that is not told keeps reading the silence as a pass. fix replaces the
// default command when the cure is not a rerun.
func lintNotRun(pkg, why, output, fix string) *verdict {
	if fix == "" {
		fix = "./le go lint run scope \"" + pkg + "\""
	}
	lines := make([]string, 0, 5)
	lines = append(lines, yellow+"⚠ lint did NOT run on "+pkg+": "+why+reset)
	for line := range strings.SplitSeq(output, "\n") {
		if line != "" && len(lines) < 4 {
			lines = append(lines, "  "+dim+line+reset)
		}
	}
	lines = append(lines, "  Run: "+fix)
	return &verdict{2, strings.Join(lines, "\n")}
}

// ze point: none -- the 1,000-line advisory is Go style guidance outside the rule corpus
// postFileSize reports a Go file past the 1,000-line advisory.
func postFileSize(ctx context) *verdict {
	if !existingGo(ctx, true) {
		return nil
	}
	text := readEdited(ctx)
	lines := strings.Count(text, "\n")
	if lines <= 1000 {
		return nil
	}
	return &verdict{1, fmt.Sprintf("%s%s⚠️  File too large: %s (%d lines > 1000)%s", red, bold, filepath.Base(ctx.path), lines, reset)}
}

// ze point: none -- the deferral-language advisory has no one rule point that states its heuristic
// postDeferral reports deferral language in a document that is not a deferral.
func postDeferral(ctx context) *verdict {
	path := filepath.ToSlash(ctx.path)
	if !strings.HasSuffix(path, ".md") || strings.Contains(path, ".claude/memory/") || strings.Contains(path, claudePlanDir) || strings.Contains(path, "tmp/session/") || strings.Contains(path, "plan/learned/") {
		return nil
	}
	content := stringInput(ctx.input, "new_string")
	if ctx.tool == toolWrite {
		content = stringInput(ctx.input, "content")
	}
	for _, phrase := range []string{"deferred to", "deferred for", "defer to", "out of scope", "future work", "future spec", "handle later", "address later", "skip for now", "skipping for now", "postpone", "not yet implemented", "not yet wired"} {
		if strings.Contains(strings.ToLower(content), phrase) {
			return &verdict{1, yellow + bold + "  Deferral language detected in " + filepath.Base(path) + reset + "\n  " + yellow + "Pattern: '" + phrase + "'" + reset + "\n  " + yellow + "Write the remainder as its own spec, in the bucket that work belongs to, and name that spec here." + reset}
		}
	}
	return nil
}

// ze point: none -- journal row validation is defined by the journal format, not a rule point
// postJournal reports a journal file that ./le commit create would refuse.
func postJournal(ctx context) *verdict {
	path := filepath.ToSlash(ctx.path)
	if !regexp.MustCompile(`(^|/)plan/journal/.+\.md$`).MatchString(path) || strings.HasSuffix(path, "/README.md") {
		return nil
	}
	report, err := specjournal.ValidateFile(ctx.root, ctx.path)
	if err != nil {
		return &verdict{1, yellow + bold + "⚠ journal: native validation could not run, so " + filepath.Base(path) + " was NOT checked" + reset + "\n  " + yellow + err.Error() + reset}
	}
	if report.ExitCode() == 0 {
		return nil
	}
	return &verdict{1, yellow + bold + "⚠ journal: " + filepath.Base(path) + " is not commit-readable" + reset + "\n" + report.Text() + "  " + yellow + "./le commit create blocks the same file." + reset}
}

// ze point: none -- RFC header placement is Go style guidance outside the rule corpus
// postRFCHeader reports a file citing RFCs with no // RFC: header.
func postRFCHeader(ctx context) *verdict {
	if !existingGo(ctx, false) {
		return nil
	}
	base := filepath.Base(ctx.path)
	if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_gen.go") || oneOf(base, "register.go", "embed.go", "doc.go") {
		return nil
	}
	text := readEdited(ctx)
	head := strings.Join(strings.Split(text, "\n")[:min(10, len(strings.Split(text, "\n")))], "\n")
	if strings.Contains(head, "// RFC:") || len(regexp.MustCompile(`RFC \d{4}|rfc\d{4}`).FindAllString(text, -1)) < 2 {
		return nil
	}
	return &verdict{0, yellow + "⚠ " + base + " references RFCs but has no // RFC: standards/rfc/short/rfcNNNN.md header" + reset}
}

// ze point: none -- test-file documentation is Go style guidance outside the rule corpus
// postTestDocs reports a test file with no VALIDATES:/PREVENTS: comment.
func postTestDocs(ctx context) *verdict {
	if !strings.HasSuffix(ctx.path, "_test.go") || !existingGo(ctx, false) {
		return nil
	}
	text := readEdited(ctx)
	if regexp.MustCompile(`(?m)^func Test[A-Z]`).MatchString(text) && !strings.Contains(text, "VALIDATES:") && !strings.Contains(text, "PREVENTS:") {
		return &verdict{0, yellow + "⚠️  Test file without documentation: " + filepath.Base(ctx.path) + " (add VALIDATES:/PREVENTS: comments)" + reset}
	}
	return nil
}

// ze point: none -- fuzz-test discovery is an advisory with no bound rule point
// postFuzz reports a wire parser whose package carries no fuzz target.
func postFuzz(ctx context) *verdict {
	if !existingGo(ctx, true) {
		return nil
	}
	path := filepath.ToSlash(ctx.path)
	if !anyContains(path, "/message/", "/nlri/", "/attribute/", "/capability/") {
		return nil
	}
	text := readEdited(ctx)
	if !regexp.MustCompile(`(?m)^func (?:\([^)]+\) )?Parse[A-Z]`).MatchString(text) {
		return nil
	}
	entries, _ := filepath.Glob(filepath.Join(filepath.Dir(absolutePath(ctx)), "*_test.go"))
	for _, entry := range entries {
		body, _ := os.ReadFile(entry) //nolint:gosec // a *_test.go path this hook globbed beside the edited file
		if regexp.MustCompile(`(?m)^func Fuzz[A-Z]`).Match(body) {
			return nil
		}
	}
	return &verdict{0, yellow + "⚠️  Wire format parsing without fuzz tests: " + filepath.Base(ctx.path) + reset}
}

// ze point: none -- vague-name detection is Go style guidance outside the rule corpus
// postVague reports a vague variable name in the edited Go file.
func postVague(ctx context) *verdict {
	if !existingGo(ctx, true) {
		return nil
	}
	if regexp.MustCompile(`(^|[^A-Za-z0-9_])(Data|Info|Result|Item|Thing|Temp|Tmp|Val|Obj)[ \t]+[A-Za-z0-9_]+[ \t]*=`).MatchString(readEdited(ctx)) {
		return &verdict{0, yellow + "⚠️  Vague variable names detected in " + filepath.Base(ctx.path) + reset}
	}
	return nil
}

// ze point: none -- boundary-test discovery is an advisory with no bound rule point
// postBoundary reports numeric validation whose sibling test names no boundary.
func postBoundary(ctx context) *verdict {
	if !existingGo(ctx, true) {
		return nil
	}
	if !regexp.MustCompile(`if .* (>|<|>=|<=) (?:[0-9]|0x)|return .*?(Invalid.*Range|OutOfBounds|Exceeds)`).MatchString(readEdited(ctx)) {
		return nil
	}
	testPath := strings.TrimSuffix(absolutePath(ctx), ".go") + "_test.go"
	body, err := os.ReadFile(testPath) //nolint:gosec // the sibling test of the file the tool just edited
	if err != nil {
		return &verdict{0, yellow + "⚠️  Numeric validation but no test file: " + filepath.Base(testPath) + reset}
	}
	if !regexp.MustCompile(`(?i)boundary|invalid.*above|invalid.*below|max.*valid|min.*valid`).Match(body) {
		return &verdict{0, yellow + "⚠️  Numeric validation but no boundary tests in " + filepath.Base(testPath) + reset}
	}
	return nil
}

// ze point: principles/directives/a-wrong-value-must-not-look-like-a-right-one
// postInvalidateDerived removes every derived artifact the written file feeds.
//
// A derived artifact is a pure function of the tree, so the moment one of its
// inputs moves, the file on disk answers about a tree that no longer exists and
// nothing says so. Removing it makes the staleness LOUD: the next reader either
// rebuilds it (preMaterializeDerived) or meets an absent file, and neither is a
// wrong answer wearing the shape of a right one.
//
// Which artifacts a path feeds is the registry's answer, not this function's.
// Nothing here names an artifact, so a fourth one is a derived.Register call in
// its own package and no edit to this file.
//
// The removal is derived.Artifact.Remove, which holds the checkout's
// derived-artifact lock, so it waits for another session's rebuild in flight
// rather than removing a directory that rebuild is writing into. The wait is
// bounded by invalidateLockWait (bash.go), inside this hook's harness timeout,
// and a removal that gave up is reported as a stale artifact not removed,
// never left silent: with code 2, the one post-tool code that reaches the
// agent that made the edit.
func postInvalidateDerived(ctx context) *verdict {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
		return nil
	}
	if ctx.path == "" {
		return nil
	}
	written := relativePath(ctx)
	if written == "" || strings.HasPrefix(written, "../") {
		return nil
	}
	return invalidateFed(ctx.root, written, derived.All(), invalidateLockWait)
}

// invalidateFed is postInvalidateDerived over a given set of artifacts and
// lock wait (invalidateLockWait, bash.go), so a test can drive the removal
// against a rebuild it controls and a lock it holds. written is relative to
// root, in slash form. The removal is derived.Invalidate, the one the spec
// move asks too; this half only words its outcome as the hook's verdict.
func invalidateFed(root, written string, artifacts []derived.Artifact, wait time.Duration) *verdict {
	// Saving the edited file again runs this invalidation again, so that is
	// the step a refusal names.
	outcome := derived.Invalidate(root, []string{written}, artifacts, wait,
		func(string) string { return "save " + written + " again" })
	if len(outcome.Refused) == 0 {
		if len(outcome.Removed) == 0 {
			return nil
		}
		return &verdict{0, dim + "derived: removed " + strings.Join(outcome.Removed, ", ") +
			" (rebuilt when a command names one)" + reset}
	}
	// One verdict carries both halves. An author told only about the refusal
	// cannot tell whether the rest of the pass ran.
	//
	// Code 2, whatever the refusal: every one leaves a file on disk that
	// describes the tree from before this edit, and the next reader's Whole
	// says yes to it, so a later grep answers about the old tree with nothing
	// said. Only a blocking post-tool verdict reaches the agent that made the
	// edit (lintNotRun); code 1 reaches the user alone. The edit itself has
	// already landed, so code 2 here refuses nothing. The removed line comes
	// first, so a refusal's fix stays the last line of the message.
	message := ""
	if len(outcome.Removed) != 0 {
		message = dim + "derived: removed " + strings.Join(outcome.Removed, ", ") + reset + "\n"
	}
	message += yellow + bold + "⚠ derived: " + strings.Join(outcome.Refused, "\n  ") + reset
	return &verdict{2, message}
}
