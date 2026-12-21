// Design: docs/contributing/committing.md -- the lint report of `./le commit create` and `./le commit push`, which never refuses
//
// Related: verifylint.go -- passPlan, the host pass whose command and environment this file runs
// Related: ../../repo/compiles/change.go -- JudgeChange and InspectTree, the exported trees this file lints
// Related: release.go -- Linter, the golangci-lint this file runs, proved the pinned release
//
// added.go answers one question for the commit tooling: what does golangci-lint
// say about the lines a change adds. It lints the packages those lines sit in,
// in a tree that holds what the change produces, with the host pass of the
// lint matrix (the tree's .golangci.yml and its build tags, the toolchain's
// environment), and keeps only the findings on an added line.

package golint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/go/lintversion"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/job"
)

// ConfigName is the lint configuration a tree MUST hold to be linted.
const ConfigName = configName

// typecheckLinter is the name golangci-lint gives a package that does not
// type-check. Its other linters did not run on that package.
const typecheckLinter = "typecheck"

// AddedState is the answer of one lint of the lines a change adds.
type AddedState uint8

const (
	// AddedUnspecified is the zero value: no lint was asked.
	AddedUnspecified AddedState = iota
	// AddedNotApplicable says the change adds no line to a Go file.
	AddedNotApplicable
	// AddedClean says the packages were linted and no finding sits on an
	// added line.
	AddedClean
	// AddedFindings says at least one finding sits on an added line.
	AddedFindings
	// AddedNotJudged says the lint could not answer. Detail says why.
	AddedNotJudged
)

// Issue is one golangci-lint issue (golangci-lint's own name for it), its
// path relative to the linted tree. Its text is the linter's, not a finding
// le writes: the lint= report that carries it names the fix.
type Issue struct {
	Path    string
	Line    int
	Column  int
	Message string
	Linter  string
}

// String renders the finding as golangci-lint's text format does,
// `path:line:col: message (linter)`, on one line.
func (f *Issue) String() string {
	message, _, _ := strings.Cut(f.Message, "\n")
	var tb textbuf.Buffer
	return tb.Str(f.Path).Byte(':').Int(int64(f.Line)).Byte(':').Int(int64(f.Column)).
		Str(": ").Str(message).Str(" (").Str(f.Linter).Byte(')').String()
}

// lineSpan is one run of added lines, first and last included.
type lineSpan struct {
	first, last int
}

// AddedLines holds, per repository-relative Go file, the spans of lines a
// change adds.
type AddedLines map[string][]lineSpan

// AddedVerdict is what LintAdded answers.
type AddedVerdict struct {
	State AddedState
	// Detail says why the lint is not applicable or was not judged.
	Detail string
	// Packages is every package directory the lint covers, as the `scope`
	// of `./le go lint run` spells them.
	Packages []string
	// Findings holds the findings on added lines, sorted by path and line.
	Findings []Issue
	// Fix is the command that cures a run that was not judged, when the cure
	// is not a second lint: the install line of the pinned golangci-lint for a
	// linter of another release. It is empty otherwise.
	Fix string
}

// AddedRun is one lint of the packages a change adds Go lines to.
type AddedRun struct {
	// Repo is the checkout: its toolchain and its golangci-lint.
	Repo string
	// Tree is the directory to lint: the tree the change produces, with its
	// own .golangci.yml and generated YANG glue.
	Tree string
	// Added is the change's added lines, as ParseAddedLines read them.
	Added AddedLines
	// Linter answers the golangci-lint to run for Repo, proved the pinned
	// release, or the refusal that says why it cannot be: Linter (release.go)
	// in production, a function a test controls otherwise. It MUST be set for
	// a run that reaches the linter.
	Linter func(ctx context.Context, repo string) (job.Tool, error)
}

// AddedBetween answers the lines the change from tree-ish before to tree-ish
// after adds to Go files, from git's zero-context diff of the two.
func AddedBetween(ctx context.Context, repo, before, after string) (AddedLines, error) {
	if strings.HasPrefix(before, "-") {
		return nil, errors.New("lint: a revision cannot start with '-': " + before)
	}
	if strings.HasPrefix(after, "-") {
		return nil, errors.New("lint: a revision cannot start with '-': " + after)
	}
	command := exec.CommandContext(ctx, "git", "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", //nolint:gosec // both revisions are one argv element each and cannot be an option
		"--no-renames", "-U0", before, after, "--", "*.go")
	command.Dir = repo
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("git diff ").Str(before).Byte(' ').Str(after).Str(": ").Err(err).Str(": ").
			Str(strings.TrimSpace(stderr.String())).String())
	}
	return ParseAddedLines(stdout.String())
}

// ParseAddedLines reads a unified diff written with zero context lines
// (`git diff -U0`) and answers, per Go file the diff adds lines to, the spans
// of added lines in the new file. A file the diff deletes, a hunk that only
// removes lines, and a file CI's lint does not reach (wildcardReaches) add
// nothing.
func ParseAddedLines(diff string) (AddedLines, error) {
	added := AddedLines{}
	file := ""
	// header is true between a `diff --git` line and the file's first hunk:
	// only there does a `+++ ` line name the file. Inside a hunk it is an
	// added line whose text begins with "++ ".
	header := false
	for line := range strings.SplitSeq(diff, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			header, file = true, ""
			continue
		}
		if hunk, ok := strings.CutPrefix(line, "@@ "); ok {
			header = false
			if file == "" {
				continue
			}
			span, err := addedSpan(hunk)
			if err != nil {
				return nil, err
			}
			if span.last >= span.first {
				added[file] = append(added[file], span)
			}
			continue
		}
		if !header {
			continue
		}
		name, ok := strings.CutPrefix(line, "+++ ")
		if !ok {
			continue
		}
		name, err := diffPath(name)
		if err != nil {
			return nil, err
		}
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if wildcardReaches(name) {
			file = name
		}
	}
	return added, nil
}

// wildcardReaches answers whether the `./...` CI lints reaches the package
// directory of a repository-relative file. The Go tool leaves out the module's
// vendor tree and every directory skipScopedWalkDir names, so CI reports no
// finding there. golangci-lint still lints such a package when it is named.
func wildcardReaches(file string) bool {
	if strings.HasPrefix(file, "vendor/") {
		return false
	}
	return !slices.ContainsFunc(strings.Split(path.Dir(file), "/"), func(segment string) bool {
		return segment != "." && skipScopedWalkDir(segment)
	})
}

// diffPath reads the new-side path of a `+++` line: "" for a deleted file.
// Git ends a path holding a space with a tab, which is not part of the path.
func diffPath(name string) (string, error) {
	name = strings.TrimSuffix(name, "\t")
	if name == "/dev/null" {
		return "", nil
	}
	if strings.HasPrefix(name, "\"") {
		unquoted, err := strconv.Unquote(name)
		if err != nil {
			return "", errors.New("lint: the diff names a path that does not unquote: " + name)
		}
		name = unquoted
	}
	relative, ok := strings.CutPrefix(name, "b/")
	if !ok {
		return "", errors.New("lint: the diff names a new path without its b/ prefix: " + name)
	}
	return relative, nil
}

// addedSpan reads the new-file range of a hunk header, `-a,b +c,d @@`: lines
// c to c+d-1, where a missing d is one line and a d of zero adds none.
func addedSpan(hunk string) (lineSpan, error) {
	for field := range strings.FieldsSeq(hunk) {
		spec, ok := strings.CutPrefix(field, "+")
		if !ok {
			continue
		}
		startText, countText, counted := strings.Cut(spec, ",")
		start, err := strconv.Atoi(startText)
		if err != nil {
			return lineSpan{}, errors.New("lint: the diff has a hunk header whose new range does not parse: @@ " + hunk)
		}
		count := 1
		if counted {
			count, err = strconv.Atoi(countText)
			if err != nil {
				return lineSpan{}, errors.New("lint: the diff has a hunk header whose new count does not parse: @@ " + hunk)
			}
		}
		return lineSpan{first: start, last: start + count - 1}, nil
	}
	return lineSpan{}, errors.New("lint: the diff has a hunk header with no new range: @@ " + hunk)
}

// Packages answers the package directories the added lines sit in, sorted,
// as `./le go lint run scope` spells them: "./<dir>", or "." for the module
// root.
func (a AddedLines) Packages() []string {
	packages := make([]string, 0, len(a))
	for file := range a {
		dir := path.Dir(file)
		name := "."
		if dir != "." {
			name = "./" + dir
		}
		if !slices.Contains(packages, name) {
			packages = append(packages, name)
		}
	}
	slices.Sort(packages)
	return packages
}

// Select keeps the findings that sit on an added line, sorted by path, line
// and column.
func (a AddedLines) Select(findings []Issue) []Issue {
	var kept []Issue
	for index := range findings {
		finding := &findings[index]
		for _, span := range a[finding.Path] {
			if finding.Line < span.first {
				continue
			}
			if finding.Line > span.last {
				continue
			}
			kept = append(kept, *finding)
			break
		}
	}
	slices.SortFunc(kept, func(x, y Issue) int {
		if order := strings.Compare(x.Path, y.Path); order != 0 {
			return order
		}
		if x.Line != y.Line {
			return x.Line - y.Line
		}
		return x.Column - y.Column
	})
	return kept
}

// LintAdded lints the packages the added lines sit in, in run.Tree, and
// answers the findings on added lines. ctx MUST carry a deadline: it bounds
// golangci-lint, whose own --timeout is set to the time left.
//
// It never returns an error: a run that cannot answer is AddedNotJudged with
// its reason, so a caller cannot read a run that linted nothing as clean.
func LintAdded(ctx context.Context, run AddedRun) AddedVerdict {
	deadline, bounded := ctx.Deadline()
	if !bounded {
		panic("BUG: golint: LintAdded called without a deadline")
	}
	packages := run.Added.Packages()
	if len(packages) == 0 {
		return AddedVerdict{State: AddedNotApplicable, Detail: "no Go file CI lints"}
	}
	verdict := AddedVerdict{Packages: packages}
	if _, err := os.Stat(filepath.Join(run.Tree, configName)); err != nil {
		return verdict.notJudged("the tree holds no " + configName + ", so no configuration names what to lint")
	}
	if run.Linter == nil {
		panic("BUG: golint: LintAdded called without a Linter")
	}
	// The real golangci-lint, past the le shims: the shim would wait for a job
	// slot, and a commit's lint stays outside job admission as its compile does.
	// It is asked for its release before anything else: a linter of another
	// release than the pinned one answers, and its answer differs from CI's.
	linter, err := run.Linter(ctx, run.Repo)
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		verdict = verdict.notJudged(lintversion.Line(refusal))
		verdict.Fix = refusal.Fix()
		return verdict
	}
	if err != nil {
		return verdict.notJudged(err.Error())
	}
	chain, err := gotoolchain.New(run.Repo)
	if err != nil {
		return verdict.notJudged("the lint toolchain could not be derived: " + err.Error())
	}
	report, err := os.CreateTemp(filepath.Dir(run.Tree), "lint-report-*.json")
	if err != nil {
		return verdict.notJudged("the lint report file could not be created: " + err.Error())
	}
	reportPath := report.Name()
	defer func() { _ = os.Remove(reportPath) }()
	if err := report.Close(); err != nil {
		return verdict.notJudged("the lint report file could not be closed: " + err.Error())
	}

	runner := &Runner{root: run.Tree, toolchain: chain}
	pass := runner.passPlan(hostFlavor(), packages, false)
	argv := addedArgv(linter.Path, &pass, reportPath, time.Until(deadline))
	command := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the host pass of the closed lint matrix, over the change's own package directories
	command.Dir = run.Tree
	command.Env = pass.Environment
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	runErr := command.Run()
	if ctx.Err() != nil {
		return verdict.notJudged("golangci-lint did not finish inside its bound")
	}
	if startErr := commandStartError(runErr); startErr != nil {
		return verdict.notJudged("golangci-lint could not start: " + startErr.Error())
	}
	code := processCode(runErr)
	if code == 0 {
		verdict.State = AddedClean
		return verdict
	}
	if code != lintFindings {
		var tb textbuf.Buffer
		return verdict.notJudged(tb.Str("golangci-lint stopped with exit code ").Int(int64(code)).Str(": ").
			Str(firstLine(output.String())).String())
	}
	body, err := os.ReadFile(reportPath) //nolint:gosec // the report file this run created
	if err != nil {
		return verdict.notJudged("golangci-lint's report could not be read: " + err.Error())
	}
	findings, err := ParseReport(body, run.Tree)
	if err != nil {
		return verdict.notJudged(err.Error())
	}
	return verdict.judged(run.Added, findings)
}

// judged answers the verdict over one completed run's findings. A package
// that does not type-check had none of its other linters run, so a typecheck
// finding anywhere makes the run not judged, never clean.
func (v AddedVerdict) judged(added AddedLines, findings []Issue) AddedVerdict {
	for index := range findings {
		if findings[index].Linter == typecheckLinter {
			return v.notJudged("a package does not type-check under the lint configuration, so its linters did not run: " +
				findings[index].String())
		}
	}
	v.Findings = added.Select(findings)
	if len(v.Findings) == 0 {
		v.State = AddedClean
		return v
	}
	v.State = AddedFindings
	return v
}

// notJudged answers a run that could not answer, keeping the packages it was
// asked to lint so the caller can name the run that does.
func (v AddedVerdict) notJudged(reason string) AddedVerdict {
	v.State = AddedNotJudged
	v.Detail = firstLine(reason)
	v.Findings = nil
	return v
}

// hostFlavor is the host base pass: the build the tree's .golangci.yml
// selects, the pass every package is linted under.
func hostFlavor() Flavor {
	for _, flavor := range basePasses() {
		if flavor.Name == passHost {
			return flavor
		}
	}
	panic("BUG: golint: the lint matrix holds no host pass")
}

// addedArgv is the host pass's command with the real linter, every finding
// kept (the per-linter and same-text caps would hide a finding on an added
// line behind older ones), the JSON report written to reportPath and
// golangci-lint's own bound set to the time left, the packages last.
func addedArgv(linter string, pass *PassPlan, reportPath string, left time.Duration) []string {
	flags := pass.Command[1 : len(pass.Command)-len(pass.Packages)]
	argv := make([]string, 0, len(pass.Command)+4)
	argv = append(argv, linter)
	argv = append(argv, flags...)
	argv = append(argv, "--max-issues-per-linter=0", "--max-same-issues=0",
		"--output.json.path="+reportPath, "--timeout="+left.Round(time.Second).String())
	return append(argv, pass.Packages...)
}

// lintReport is the part of golangci-lint's JSON report this file reads.
type lintReport struct {
	Issues []struct {
		FromLinter string
		Text       string
		Pos        struct {
			Filename string
			Line     int
			Column   int
		}
	}
}

// ParseReport reads golangci-lint's JSON report. Each path is made relative to
// tree, the directory the linter ran in, with forward slashes.
func ParseReport(body []byte, tree string) ([]Issue, error) {
	var report lintReport
	if err := json.Unmarshal(body, &report); err != nil {
		return nil, errors.New("golangci-lint's JSON report does not parse: " + err.Error())
	}
	findings := make([]Issue, 0, len(report.Issues))
	for index := range report.Issues {
		issue := &report.Issues[index]
		name := issue.Pos.Filename
		if filepath.IsAbs(name) {
			relative, err := filepath.Rel(tree, name)
			if err != nil {
				return nil, errors.New("golangci-lint named a file outside the linted tree: " + name)
			}
			name = relative
		}
		findings = append(findings, Issue{
			Path: path.Clean(filepath.ToSlash(name)), Line: issue.Pos.Line, Column: issue.Pos.Column,
			Message: issue.Text, Linter: issue.FromLinter,
		})
	}
	return findings, nil
}

// firstLine answers the first non-empty line of text, trimmed.
func firstLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
