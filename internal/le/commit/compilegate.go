// Design: docs/contributing/committing.md -- the scoped compile `./le commit create` runs last
//
// Related: ../repo/compiles/change.go -- JudgeChange, which exports and compiles the tree the commit produces
// Related: snapshot.go -- prospectiveTree, the two trees the compile compares

package commit

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/job"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	repocompiles "github.com/ze-software/ze/internal/le/repo/compiles"
)

// CompileState records what the scoped compile answered for the prepared
// commit. Its zero value means no compile gate judges this commit: an
// attestation, or a tree that is not the Ze checkout.
type CompileState struct {
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// The CompileState values. A commit that breaks a package has none: it is
// refused and never prepared.
const (
	// compileOK says the packages the commit reaches compile with it.
	compileOK = "ok"
	// compileNotApplicable says the commit carries nothing the host compiles.
	compileNotApplicable = "not-applicable"
	// compileNotJudged says the compile could not answer. The commit is
	// prepared: a run that judged nothing has found no break the commit adds.
	compileNotJudged = "not-judged"
	// compileSkipped says no-compile gave the reason not to compile.
	compileSkipped = "skipped"
)

// ciCompiles closes a report that leaves the answer to the pushed commit.
const ciCompiles = "; GitHub CI compiles the pushed commit"

// label renders the create report's `compile=` value.
func (c CompileState) label() string {
	return strings.ToUpper(c.State) + " (" + c.Detail + ")"
}

// compileRefusal refuses a commit that breaks a package: one that compiled in
// the tree the commit starts from (before) and does not in the tree it
// produces (tree), among the packages its Go files sit in and the packages
// that import those. Both trees are the prospective ones every content gate
// reads, so earlier blocks of the same script, hunks blobs and removals are
// all in them, and the working tree is never compiled.
//
// It is not a red check (ai/META-DECISIONS.md, "Ze is pre-release"). A
// package already broken before the commit is reported and never refuses,
// and a compile that cannot answer (no toolchain, an expired bound, a change
// too wide to scope) is reported as not judged and never refuses either:
// only a break the commit itself introduces stands.
//
// It runs last, after every gate that reads no compiler, so a commit another
// gate refuses pays for no compile. The lint of the lines the commit adds runs
// after the compile, in the compile's own export when the compile ran to an
// answer (lintChange); a commit the compile refuses pays for no lint, and the
// lint itself never refuses.
func compileRefusal(root string, options *Options, paths, removed, carriedWhole, hunkPaths []string, content prospectiveContent) (CompileState, LintState, error) {
	if reason := strings.TrimSpace(options.NoCompile); reason != "" {
		return CompileState{State: compileSkipped, Detail: keywordNoCompile + ": " + reason},
			lintChange(context.Background(), root, content.before, content.tree, "", createLintBound, "commit-lint"), nil
	}
	var lint LintState
	var lintTook time.Duration
	started := time.Now()
	verdict := repocompiles.JudgeChange(context.Background(), repocompiles.Change{
		Repo:   root,
		Before: content.before,
		After:  content.tree,
		Paths:  slices.Concat(paths, removed),
		Candidates: func() ([]string, error) {
			return unselectedPaths(root, carriedWhole, removed, hunkPaths, content)
		},
		Inspect: func(ctx context.Context, tree string) {
			lintStart := time.Now()
			lint = lintChange(ctx, root, content.before, content.tree, tree, createLintBound, "commit-lint")
			lintTook = time.Since(lintStart)
		},
	})
	if verdict.State != repocompiles.ChangeNotApplicable {
		job.RecordUnadmitted(root, "commit-compile", compileTelemetryDetail(verdict.State), time.Since(started)-lintTook)
	}
	switch verdict.State {
	case repocompiles.ChangeBreaks:
		return CompileState{}, LintState{}, compileBreak(&verdict, hunkPaths)
	case repocompiles.ChangeCompiles:
		if lint.State == "" {
			// The export could not be put back to the tree the commit
			// produces, so the lint exports its own.
			lint = lintChange(context.Background(), root, content.before, content.tree, "", createLintBound, "commit-lint")
		}
		return CompileState{State: compileOK, Detail: compiledDetail(&verdict)}, lint, nil
	case repocompiles.ChangeNotApplicable:
		return CompileState{State: compileNotApplicable, Detail: verdict.Detail + skippedDetail(verdict.Skipped)},
			LintState{State: lintNotApplicable, Detail: verdict.Detail}, nil
	case repocompiles.ChangeNotJudged:
		if lint.State == "" {
			// The compile did not reach a ready export (or could not restore
			// it to after), so the lint exports its own.
			lint = lintChange(context.Background(), root, content.before, content.tree, "", createLintBound, "commit-lint")
		}
		return CompileState{State: compileNotJudged, Detail: verdict.Detail + ciCompiles}, lint, nil
	case repocompiles.ChangeUnspecified:
		return CompileState{State: compileNotJudged, Detail: "the compile answered no state" + ciCompiles},
			lintChange(context.Background(), root, content.before, content.tree, "", createLintBound, "commit-lint"), nil
	}
	panic("BUG: commit: the scoped compile answered a state compileRefusal does not name")
}

func compileTelemetryDetail(state repocompiles.ChangeState) string {
	switch state {
	case repocompiles.ChangeCompiles:
		return compileOK
	case repocompiles.ChangeBreaks:
		return "breaks"
	case repocompiles.ChangeNotJudged:
		return compileNotJudged
	case repocompiles.ChangeNotApplicable:
		return compileNotApplicable
	case repocompiles.ChangeUnspecified:
		return "unspecified"
	default:
		return "unknown"
	}
}

// unselectedPaths answers every path the working tree changed that neither
// this commit carries whole or removes, nor an earlier block of the same script
// carries or removes. A hunks path of this commit stays in the answer: its
// working-tree file holds the hunks the commit leaves behind, and one of them
// can be the missing piece.
func unselectedPaths(root string, carriedWhole, removed, hunkPaths []string, content prospectiveContent) ([]string, error) {
	changed, err := repochanged.WorkingTreePaths(root)
	if err != nil {
		return nil, err
	}
	var earlier []string
	if content.script != "" {
		earlier, err = scriptPaths(content.scriptPath, content.script)
		if err != nil {
			return nil, err
		}
	}
	var unselected []string
	for _, path := range changed {
		if slices.Contains(carriedWhole, path) {
			continue
		}
		if slices.Contains(removed, path) {
			continue
		}
		if slices.Contains(earlier, path) {
			if !slices.Contains(hunkPaths, path) {
				continue
			}
		}
		unselected = append(unselected, path)
	}
	return unselected, nil
}

// compiledDetail says what compiled, and what the verdict does not cover.
func compiledDetail(verdict *repocompiles.ChangeVerdict) string {
	var tb textbuf.Buffer
	tb.Int(int64(verdict.Packages)).Str(" package(s) and their tests compile on HEAD plus this commit")
	if len(verdict.AlreadyBroken) != 0 {
		// Reported, never refused: the commit did not break them. The host and
		// the tag set are named because a package for another operating system
		// fails here without being a red.
		tb.Str("; not compiling before it either, on this host and tag set: ").Join(verdict.AlreadyBroken, ", ")
	}
	return tb.Str(skippedDetail(verdict.Skipped)).String()
}

// skippedDetail names the changed Go files no package compiled on this host.
func skippedDetail(skipped []string) string {
	if len(skipped) == 0 {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("; not compiled on this host or under its tags: ").Join(skipped, ", ").String()
}

// compileBreak is the refusal: the packages the commit breaks, what the
// compiler said of each, and the create line that carries the missing files.
func compileBreak(verdict *repocompiles.ChangeVerdict, hunkPaths []string) error {
	names := make([]string, 0, len(verdict.Broken))
	var said textbuf.Buffer
	for _, broken := range verdict.Broken {
		name := broken.Package
		if broken.Added {
			// Nothing compiled before a package the commit adds whole, so
			// "compile without it" does not describe it.
			name += " (added by this commit, and it does not compile)"
		}
		names = append(names, name)
		said.Byte('\n').Str(broken.Package).Str(":\n")
		if broken.Output == "" {
			said.Str("not compiled, because a package it imports does not compile")
			continue
		}
		said.Str(broken.Output)
	}
	var problem textbuf.Buffer
	problem.Str("this commit breaks ").Int(int64(len(names))).
		Str(" package(s) that compile without it: ").Join(names, ", ")

	why := "HEAD plus the selected files is the tree every other session and GitHub CI build, " +
		"and it does not compile these packages, with their tests, while HEAD does"
	fix := "./le commit create ... file <each file the packages above need>"
	if len(verdict.Missing) != 0 {
		why += missingWhy(verdict, hunkPaths)
		fix = missingFix(verdict.Missing, hunkPaths)
	}
	return opererr.Wrap(errors.New(said.String()), problem.String(), why, fix)
}

// missingWhy says how the missing files were found, and what to do with one
// the commit already selects by hunks.
func missingWhy(verdict *repocompiles.ChangeVerdict, hunkPaths []string) string {
	var tb textbuf.Buffer
	if verdict.MissingExact {
		tb.Str("; with these unselected files of the working tree added they compile, and each one is needed: ")
	} else {
		tb.Str("; with these unselected files of the working tree added they compile, though not every one may be needed: ")
	}
	tb.Join(verdict.Missing, ", ")
	for _, path := range hunkPaths {
		if slices.Contains(verdict.Missing, path) {
			quoted := quoteFixPath(path)
			tb.Str("; ").Str(path).Str(" is selected by " + keywordHunks +
				", and a hunk the patch leaves out is needed: replace " + keywordHunks + " ").
				Str(quoted).Str(" <patch> with " + keywordFile + " ").Str(quoted).Str(", or add the hunk to the patch")
		}
	}
	return tb.String()
}

// missingFix builds the fix line for the missing files. A path already
// selected by hunks cannot also be passed with file, so it advises replacing
// hunks <path> <patch> with file <path> (or updating the patch) rather than
// adding file beside hunks.
func missingFix(missing, hunkPaths []string) string {
	var replacements []string
	var added []string
	for _, path := range missing {
		quoted := quoteFixPath(path)
		if slices.Contains(hunkPaths, path) {
			replacements = append(replacements, keywordHunks+" "+quoted+" <patch> with "+keywordFile+" "+quoted)
			continue
		}
		added = append(added, quoted)
	}
	var command textbuf.Buffer
	if len(replacements) == 0 {
		command.Str("./le commit create ...")
		for _, path := range added {
			command.Str(" " + keywordFile + " ").Str(path)
		}
		return command.String()
	}
	command.Str("replace ").Join(replacements, ", ").
		Str(" (or add the needed hunk to the patch) in ./le commit create ...")
	for _, path := range added {
		command.Str(" " + keywordFile + " ").Str(path)
	}
	return command.String()
}

// quoteFixPath returns path as a shell word on a fix line, leaving plain
// repository paths unquoted and quoting any path containing whitespace or
// shell metacharacters.
func quoteFixPath(path string) string {
	if path == "" {
		return shellQuote(path)
	}
	if strings.ContainsAny(path, " \t\n\r'\"\\$`!&|;()<>*?[]{}#~") {
		return shellQuote(path)
	}
	return path
}
