// Design: docs/contributing/committing.md -- the lint report of create and push, which never refuses
//
// Related: compilegate.go -- compileRefusal, whose export the create lint reads
// Related: push.go -- preparePush, which reports the lint of the range it publishes
// Related: ../go/lint/added.go -- LintAdded, the golangci-lint run and the added-line selection

package commit

import (
	"context"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	golint "github.com/ze-software/ze/internal/le/go/lint"
	"github.com/ze-software/ze/internal/le/job"
	repocompiles "github.com/ze-software/ze/internal/le/repo/compiles"
	"github.com/ze-software/ze/internal/le/repo/objects"
)

// The LintState values. None refuses anything: lint never blocks a commit or
// a push (ai/META-DECISIONS.md, "Ze is pre-release"), it is reported so the
// author fixes a finding before CI meets it.
const (
	// lintOK says the packages were linted and no finding sits on an added line.
	lintOK = "ok"
	// lintFound says at least one finding sits on an added line.
	lintFound = "findings"
	// lintNotApplicable says no line is added to a Go file the host lints.
	lintNotApplicable = "not-applicable"
	// lintNotJudged says the lint could not answer. It reads as loudly as a
	// finding, because a silence nobody linted is not a clean result.
	lintNotJudged = "not-judged"
)

const (
	// createLintBound bounds the lint of one commit: the diff, an export of
	// its own when the compile left none, and golangci-lint. A package the
	// size of the BGP reactor takes a few minutes on a warm cache, so five
	// minutes lints it with a few small packages beside it, and a commit holds
	// the session preparing it for at most the compile's four minutes plus
	// this one.
	createLintBound = 5 * time.Minute
	// pushLintBound bounds the lint of the range a push publishes. Thomas
	// prepares a push from his own terminal, and the range can span many
	// commits and packages, so it is three times a commit's bound.
	pushLintBound = 15 * time.Minute
)

// lintAdded is the golangci-lint run over the added lines. A test replaces it
// to answer findings without golangci-lint on PATH.
var lintAdded = golint.LintAdded

// LintState records what the lint of the lines a commit or a push adds
// answered. Its zero value means no lint was asked: an attestation, a tree
// that is not the Ze checkout, a commit the compile refused.
type LintState struct {
	State string `json:"state"`
	// Detail says why the lint is not applicable or was not judged.
	Detail string `json:"detail,omitempty"`
	// Packages is the scope the lint covered, as `./le go lint run scope`
	// spells it.
	Packages []string `json:"packages,omitempty"`
	// Findings holds each finding on an added line,
	// `path:line:col: message (linter)`.
	Findings []string `json:"findings,omitempty"`
	// Fix is the command that cures a lint that was not judged when the cure
	// is not a second lint (golint.AddedVerdict.Fix): the install line of the
	// pinned golangci-lint. The report runs it before the scoped lint.
	Fix string `json:"fix,omitempty"`
}

// label renders the report's `lint=` value. subject names what adds the
// lines: "this commit" or "this push".
func (l *LintState) label(subject string) string {
	var tb textbuf.Buffer
	switch l.State {
	case lintOK:
		return tb.Str("OK (").Int(int64(len(l.Packages))).Str(" package(s))").String()
	case lintFound:
		tb.Str("FINDINGS (").Int(int64(len(l.Findings))).Str(") on lines ").Str(subject).
			Str(" adds; nothing is refused, but GitHub CI's lint stage fails on each one: fix them before the push, then check with: ").
			Str(l.scopeCommand())
		for _, finding := range l.Findings {
			tb.Str("\n  ").Str(finding)
		}
		return tb.String()
	case lintNotApplicable:
		return tb.Str("NOT-APPLICABLE (").Str(l.Detail).Byte(')').String()
	case lintNotJudged:
		tb.Str("NOT-JUDGED (").Str(l.Detail).Str("): lint did NOT run on what ").Str(subject).
			Str(" adds, so its findings are unknown and GitHub CI's lint stage may fail on them; run it with: ")
		if l.Fix != "" {
			tb.Str(l.Fix).Str(" && ")
		}
		return tb.Str(l.scopeCommand()).String()
	}
	panic("BUG: commit: a lint state label does not name: " + l.State)
}

// scopeCommand is the lint run that answers for the packages: the scoped one
// when the packages are known, else the run over the change set.
func (l *LintState) scopeCommand() string {
	if len(l.Packages) == 0 {
		return "./le go lint run changed"
	}
	var tb textbuf.Buffer
	return tb.Str("./le go lint run scope \"").Join(l.Packages, " ").Byte('"').String()
}

// lintChange lints the lines the change from before to after adds. tree is
// an export that already holds after (the compile's), or "" to export one.
// kind identifies the caller ("commit-lint" or "push-lint") for unadmitted
// duration telemetry. It never refuses: every outcome is a LintState.
func lintChange(caller context.Context, root, before, after, tree string, bound time.Duration, kind string) LintState {
	ctx, cancel := context.WithTimeout(caller, bound)
	defer cancel()
	added, err := golint.AddedBetween(ctx, root, before, after)
	if err != nil {
		return LintState{State: lintNotJudged, Detail: "the added lines could not be read: " + lintLine(err.Error())}
	}
	if len(added) == 0 {
		return LintState{State: lintNotApplicable, Detail: "no line added to a Go file"}
	}
	run := golint.AddedRun{Repo: root, Tree: tree, Added: added, Linter: golint.Linter}
	if tree != "" {
		started := time.Now()
		verdict := lintAdded(ctx, run)
		state := lintStateOf(&verdict, bound, ctx.Err() != nil)
		job.RecordUnadmitted(root, kind, state.State, time.Since(started))
		return state
	}
	packages := added.Packages()
	// Asked of git before anything is exported, so a tree with no lint
	// configuration costs one object read and no export.
	_, configured, err := objects.ReadRegularPath(ctx, root, after, golint.ConfigName)
	if err != nil {
		return LintState{State: lintNotJudged, Packages: packages,
			Detail: "the lint configuration could not be read: " + lintLine(err.Error())}
	}
	if !configured {
		return LintState{State: lintNotJudged, Packages: packages,
			Detail: "the tree holds no " + golint.ConfigName + ", so no configuration names what to lint"}
	}
	started := time.Now()
	var state LintState
	err = repocompiles.InspectTree(ctx, root, after, func(ctx context.Context, exported string) {
		run.Tree = exported
		verdict := lintAdded(ctx, run)
		state = lintStateOf(&verdict, bound, ctx.Err() != nil)
	})
	if err == nil {
		job.RecordUnadmitted(root, kind, state.State, time.Since(started))
		return state
	}
	if ctx.Err() != nil {
		job.RecordUnadmitted(root, kind, lintNotJudged, time.Since(started))
		return LintState{State: lintNotJudged, Packages: packages, Detail: lintExpired(bound)}
	}
	return LintState{State: lintNotJudged, Packages: packages,
		Detail: "the tree to lint could not be exported: " + lintLine(err.Error())}
}

// lintStateOf reads one lint verdict. expired says the bound ended the run,
// which the report names in place of the linter's own words.
func lintStateOf(verdict *golint.AddedVerdict, bound time.Duration, expired bool) LintState {
	state := LintState{Packages: verdict.Packages, Detail: verdict.Detail}
	switch verdict.State {
	case golint.AddedClean:
		state.State = lintOK
	case golint.AddedFindings:
		state.State = lintFound
		for index := range verdict.Findings {
			state.Findings = append(state.Findings, verdict.Findings[index].String())
		}
	case golint.AddedNotApplicable:
		state.State = lintNotApplicable
	case golint.AddedNotJudged:
		state.State = lintNotJudged
		state.Fix = verdict.Fix
		if expired {
			state.Detail = lintExpired(bound)
			state.Fix = ""
		}
	case golint.AddedUnspecified:
		state.State = lintNotJudged
		state.Detail = "the lint answered no state"
	}
	if state.State == "" {
		panic("BUG: commit: the lint answered a state lintStateOf does not name")
	}
	return state
}

// lintExpired is the reason of a lint its bound ended.
func lintExpired(bound time.Duration) string {
	return "the lint did not finish inside its " + bound.String() + " bound"
}

// lintLine cuts a reason to the first line a one-line report holds.
func lintLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}
