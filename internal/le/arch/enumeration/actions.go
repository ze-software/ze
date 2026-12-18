// Design: docs/architecture/core-design.md -- the enumeration gate, as one command
//
// Overview: enumeration.go -- the walk each action runs
//
// actions.go is the TABLE, and the two exit conventions the area answers with.
// Dispatch, the listing, the help line and the refusals live in
// internal/le/le/action.
//
// The three codes stay apart: 0 for a tree that copies nothing, 1 for one that
// does, and 2 for a run the gate could not make -- a registry that did not
// answer, or a walk that read nothing. A caller that reads them apart keeps
// reading them apart.

package archenumeration

import (
	"errors"
	"fmt"
	pathpkg "path"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"

	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/plugin/gatedtable"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

// area is the name this command is typed as, and the prefix leaction removes
// from each action name to derive its verb.
const area = "arch enumeration"

// actions is the whole command surface.
var actions = leaction.New(area,
	leaction.Action{
		Verb:    "check",
		Summary: "refuse a new literal that copies a live registry",
		Why:     "no literal this change set introduces enumerates what a live registry already holds, so the class stops growing while the copies already in the tree stay visible in report",
		Answer:  runCheck,
	},
	leaction.Action{
		Verb:    "report",
		Summary: "count every literal in the tree that copies a registry",
		Why:     "every literal in the tree that restates a registry, counted by the registry each one copies, for a reader deciding which copy to end first",
		Answer:  runReport,
	},
)

// Actions answers the command surface as data, so the listing, the Subs line
// help renders, and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le arch enumeration` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// runCheck is the `le arch enumeration check` action. It blocks on what the change
// set introduces, and nothing else.
//
// The tree holds 230 copies this gate believes in, which is more than anybody
// can mark before one is fixed, and marking them would make the gate's first
// state mostly suppression (owner decision, 2026-09-14). Judging the change set
// stops the class GROWING, which is what the gate is for, and `report` keeps
// the backlog in the open rather than behind markers.
//
// A gated row is answered and not counted: it is in the report the caller
// reads, and it is zero findings for the exit code, because the test it names
// is what proves the row (report.go, KindGated).
func runCheck() (any, int) {
	found, code := judgeCheckout()
	if code != 0 {
		return nil, code
	}
	tree, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	scope, scopeCode := repochanged.Packages(tree)
	if scopeCode != 0 {
		leaction.ReportError(fmt.Errorf("%w: the change-set selector exited %d", ErrNoChangeSet, scopeCode))
		return nil, 2
	}
	report, err := inChangeSet(found, scope, func() ([]string, error) { return repochanged.WorkingTreePaths(tree) })
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	return report, report.exitCode()
}

// runReport is the `le arch enumeration report` action. It answers every row in the
// tree and exits 0 on them, because a reader deciding what to fix is not a
// gate.
//
// A run the gate could not make still exits 2 here. That code says the walk did
// not happen, which is not a finding count of zero.
func runReport() (any, int) {
	found, code := judgeCheckout()
	if code != 0 {
		return nil, code
	}
	return CheckReport{Scope: "every Go file in the tree", Findings: found}, 0
}

// ErrNoChangeSet names a change set the gate could not read, or one that
// selected nothing.
//
// An empty selection is an error rather than a clean run for the reason this
// whole gate exists: a scoped check that scopes to zero passes everything, and
// it prints what a tree with no new copies prints. A selector that failed
// answers no package, and so does a clean checkout sitting at its anchor: the
// change set is the working tree plus the commits HEAD holds that its upstream
// does not (ResolveAnchor, internal/le/repo/changed/anchor.go), and a fresh
// clone whose branch equals its upstream holds neither. The gate cannot tell
// the two apart from the empty answer, so it refuses both, and a caller that
// wants a judgement points the anchor at the base it means:
// .github/workflows/verify.yml sets the branch's upstream to the tip before the
// push, or the pull request's base.
var ErrNoChangeSet = errors.New("the change set selected nothing")

// inChangeSet answers the findings the change set covers, and says which route
// answered.
//
// Two routes, and which one runs is the selector's call rather than this
// gate's. When the selector says what MOVED, the findings are filtered by
// package, which is the unit it answers in. When it has WIDENED, it is saying
// it cannot tell, and this gate does not read that as "everything is new": the
// tree holds 230 copies that predate every session, and judging them on every
// run is whole-tree blocking wearing a change-set label. So the second route
// asks the same question a different way, from the working tree against HEAD,
// which needs no green baseline and excludes the backlog by construction.
//
// Failing both is exit 2, never a pass. A gate that cannot tell what moved and
// answers "nothing" is the silent zero this gate is named after.
func inChangeSet(found Findings, scope repochanged.ScopeReport, workingTree func() ([]string, error)) (CheckReport, error) {
	widened, reason := widening(scope)
	if !widened {
		if len(scope.Packages) == 0 {
			return CheckReport{}, fmt.Errorf("%w: %s", ErrNoChangeSet, scope.Reason)
		}
		prefixes := make([]string, 0, len(scope.Packages))
		for _, selected := range scope.Packages {
			prefixes = append(prefixes, packagePrefix(selected))
		}
		scoped := make(Findings, 0, len(found))
		for _, finding := range found {
			if finding.Mapping == nil && !anyPrefix(prefixes, pathpkg.Dir(finding.File)) {
				continue
			}
			scoped = append(scoped, finding)
		}
		return CheckReport{Scope: scopePackages(len(scope.Packages)) + mappingScope, Findings: scoped}, nil
	}

	paths, err := workingTree()
	if err != nil {
		return CheckReport{}, fmt.Errorf("%w: the selector widened, so the working tree against HEAD is the only remaining answer, and it could not be read: %w",
			ErrNoChangeSet, err)
	}
	changedFile := make(map[string]bool, len(paths))
	for _, path := range paths {
		changedFile[path] = true
	}
	scoped := make(Findings, 0, len(found))
	for _, finding := range found {
		if finding.Mapping == nil && !changedFile[finding.File] {
			continue
		}
		scoped = append(scoped, finding)
	}
	return CheckReport{Scope: scopeWorkingTree(len(changedFile), reason) + mappingScope, Findings: scoped}, nil
}

// A typedef or grouping in a different module can change any mapped leaf.
const mappingScope = " plus every explicit YANG mapping"

// widening answers whether the selector could tell what moved, and why not.
//
// The flag alone is not the fact, because it does not survive the route this
// gate takes inside a verify run. A run selects the change set ONCE and
// publishes the PACKAGES to a file (repochanged.WriteScopePackages), which carries
// no Widened column, so repochanged.Scope.fromFile hands a widened answer back with
// the flag clear. Every stage of the run then reads `./...` as a narrow answer.
//
// The packages survive that round trip and the flag does not, and the two state
// one fact: `./...` is written by widen (internal/le/repo/changed/scope.go) and by
// failOpen (internal/le/repo/changed/selector.go), and by nothing else. So the
// selection is read for the answer rather than the flag believed.
//
// Reading it the other way is the whole defect this gate's fallback exists to
// prevent. A checkout with no green baseline widens on every run, the gate then
// judges the 230 copies that predate every session, and a gate that is red for
// every session gets disarmed.
func widening(scope repochanged.ScopeReport) (bool, string) {
	if scope.Widened {
		return true, scope.Reason
	}
	for _, selected := range scope.Packages {
		if packagePrefix(selected) != "" {
			continue
		}
		return true, "the published package answer covers the whole checkout, which is what the selector writes when it cannot tell what moved"
	}
	return false, scope.Reason
}

// scopePackages says the check judged the selector's package answer.
func scopePackages(packages int) string {
	var tb textbuf.Buffer
	return tb.Str("the change set the selector answered: ").Int(int64(packages)).Str(" package(s)").String()
}

// scopeWorkingTree says the check fell back to the working tree, and why. The
// reason is the selector's own words, so a reader is told what widened it.
func scopeWorkingTree(files int, reason string) string {
	var tb textbuf.Buffer
	tb.Str("the working tree against HEAD: ").Int(int64(files)).
		Str(" changed file(s). The package selector widened to every package, so it could not say what moved")
	if reason != "" {
		tb.Str(" (").Str(reason).Byte(')')
	}
	return tb.String()
}

// packagePrefix turns one selector entry into the directory prefix it covers.
// `./...` covers the checkout, `./internal/foo/...` covers a subtree, and
// `./internal/foo` covers one package.
func packagePrefix(selected string) string {
	trimmed := strings.TrimPrefix(selected, "./")
	trimmed = strings.TrimSuffix(trimmed, "...")
	return strings.TrimSuffix(trimmed, "/")
}

// anyPrefix reports whether pkgDir is at or under one of the prefixes.
//
// A prefix of "" covers the whole checkout and never reaches here: widening
// reads that selection as the selector saying it cannot tell what moved, and
// the working tree answers instead. Matching on it here would be the match-all
// arm the fallback exists to prevent, so it is not written.
func anyPrefix(prefixes []string, pkgDir string) bool {
	for _, prefix := range prefixes {
		if prefix == "" {
			continue
		}
		if pkgDir == prefix || strings.HasPrefix(pkgDir, prefix+"/") {
			return true
		}
	}
	return false
}

// judgeCheckout is the walk both actions answer from. The command always runs
// walkCheckout. It is a variable because that walk reads the whole tree and the
// whole commit, and depends on nothing but them: the package's tests run the
// actions several times over one checkout, and ask for the walk once
// (generated_test.go, sharedWalk).
var judgeCheckout = walkCheckout

// proveYANGGlue is the proof walkCheckout asks for. The command always runs
// verifiedYANGGlue. It is a variable so a test can refuse the proof.
var proveYANGGlue = verifiedYANGGlue

// walkCheckout runs the gate over the real checkout.
//
// The compiled YANG files are proved first, because that proof only hashes
// files: a stale schema refuses the run before the commit is read for the
// generated plugin list.
func walkCheckout() (Findings, int) {
	tree, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	glue, err := proveYANGGlue(tree)
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	corpora, err := readCorpora()
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	table, err := gatedtable.Check(tree)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"arch enumeration check could not read the generated plugin list",
			"the list must match its registered source before the check can use it",
			"./le plugin gated-table update"))
		return nil, 2
	}
	corpora, err = verifiedPluginCorpora(corpora, table)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"arch enumeration check could not verify the generated plugin list",
			"an unverified list cannot declare which plugin names exist",
			"./le plugin gated-table update"))
		return nil, 2
	}
	return walkTree(tree, corpora, scanFloor, glue)
}

// walkTree runs both walks and answers their rows, or 2 with the reason already
// reported.
//
// The tree, the corpora and the floor are arguments rather than constants
// because each one is a way the run can come back empty, and a test proves each
// refusal on this path: a corpus that did not answer, and a walk that read
// nothing. glue names the proved compiled YANG files the walk does not judge.
func walkTree(tree string, corpora []Corpus, floor int, glue map[string]bool) (Findings, int) {
	if err := checkFloors(corpora); err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	found, err := checkBeside(tree, productRoots(), corpora, floor, glue)
	if errors.Is(err, ErrShortScan) {
		leaction.ReportError(opererr.Wrap(err,
			"arch enumeration check found too few Go files in this checkout to judge it",
			"a checkout that lost its Go files holds no copied list, so it would pass unread",
			"git ls-files --deleted cmd internal pkg"))
		return nil, 2
	}
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"arch enumeration check could not judge the Go files of this checkout",
			"every package must be read and parsed before the check can say that none of them copies a list",
			"gofmt -l cmd internal pkg"))
		return nil, 2
	}
	handCalled, err := handCalledDoctorChecks(tree, doctorCheckFloor)
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	found = append(found, handCalled...)
	found.sort()
	return found, 0
}
