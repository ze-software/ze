// Design: docs/architecture/core-design.md -- the functional area
// Detail: run.go -- the run the `gating` action reaches
// Overview: suites.go -- the table every row here is derived from
//
// Every action is derived from the suite table, so dispatch, listing, help, and
// completion share one command surface. A bare `le test functional` answers the
// complete suite catalog, which is what `le test functional list` answers, including
// suites that do not run in the aggregate. `le test functional gating` runs the
// gating suites.
//
// One isolated binary set serves an invocation and is built lazily. The label
// and extra-binary decision are derived before the first suite runs.

package testfunctional

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/setup"
	"github.com/ze-software/ze/internal/test/runner"
)

// listVerb prints the suite table instead of running anything. It is a keyword
// rather than a flag, because the rendering is a pipe operator and the tree is
// the checkout (ai/rules/cli.md).
const listVerb = "list"

// gatingVerb runs the gating suites, which is what a bare `le test functional` used
// to start. It names a RUN LIST and not a suite, so it is dispatched beside the
// suite table rather than added to it. A table row would put it in the catalog,
// in the rerun lines, and in the evidence tiers. Every reader derives those
// from that same table (catalog.go).
const gatingVerb = "gating"

// previewVerb prints the run list a gating run would start for this checkout and
// runs nothing. An operator whose run started fewer suites than they expected
// reads here which suites the suite map ruled out and why, and a run that
// widened says which package it could not answer for.
const previewVerb = "preview"

// session is one invocation of the functional area. It holds the checkout and
// the toolchain it derives at most once, and the isolated binary set it builds
// at most once.
//
// Each is derived on first use rather than before dispatch, because three of
// this area's actions need neither. `list` reads the suite table, and `preview`
// reads the checkout and answers which suites a gating run would start. An
// operator asking either question waits on no Go toolchain probe.
type session struct {
	root    string
	found   bool
	tc      gotoolchain.Toolchain
	probed  bool
	set     BinarySet
	built   bool
	warmed  bool
	label   string
	buildFn func() (BinarySet, error)
	warmFn  func() error
}

// runDoes is the vocabulary verb a suite name and the gating run perform:
// each starts a job whose exit is the job's (leaction.VerbRun).
const runDoes = "run"

// checkout answers the repository root this invocation runs against.
func (s *session) checkout() (string, error) {
	if s.found {
		return s.root, nil
	}
	root, err := lepath.Root()
	if err != nil {
		return "", err
	}
	s.root, s.found = root, true
	return root, nil
}

// toolchain answers the Go toolchain this invocation runs its suites with.
func (s *session) toolchain() (gotoolchain.Toolchain, error) {
	if s.probed {
		return s.tc, nil
	}
	root, err := s.checkout()
	if err != nil {
		return gotoolchain.Toolchain{}, err
	}
	tc, err := gotoolchain.New(root)
	if err != nil {
		return gotoolchain.Toolchain{}, err
	}
	s.tc, s.probed = tc, true
	return tc, nil
}

// binaries answers the set this invocation runs against, building it on first
// use. A command line naming no suite never pays for a build.
func (s *session) binaries() (BinarySet, error) {
	if s.built {
		return s.set, nil
	}
	set, err := s.buildFn()
	if err != nil {
		return BinarySet{}, err
	}
	s.set, s.built = set, true
	return set, nil
}

// warm compiles the packages that .ci commands build inside their own
// per-test deadlines. The aggregate run and the two OSPF suites call it before
// any test starts, preserving the prerequisite that the retired Make targets
// supplied.
func (s *session) warm() error {
	if s.warmed {
		return nil
	}
	if err := s.warmFn(); err != nil {
		return err
	}
	s.warmed = true
	return nil
}

// release removes the set this invocation built, if it built one.
func (s *session) release() {
	if s.built {
		Release(s.set)
	}
}

// areaActions are the three actions that name a RUN LIST or a listing rather
// than a suite. They open the table because they are the three a reader who
// typed the area name is looking for.
//
// They are rows like every suite is a row. Reading them beside the table made
// the area publish three verbs its dispatch did not hold. `le test functional list
// zzprobe` answered "no such action in functional: list", and the help every
// refusal prints named the 32 suites and left these three out.
//
// Each names the whole area, so each is declared Alone: `gating` is 24 suites
// and `list` and `preview` are the catalog and the run list. A line naming one
// of them beside a suite is refused, which is what the area answered before
// they were rows.
func areaActions(s *session) []leaction.Action {
	return []leaction.Action{
		{Verb: listVerb, Summary: "list every functional suite and its budget", Why: "every suite and its budget", Alone: true, Answer: s.runList},
		{Verb: gatingVerb, Heavy: true, Does: runDoes, Summary: "run every gating suite under its own budget", Why: "every gating suite, under its own budget", Alone: true,
			Answer: signalRooted(s.runGating)},
		{Verb: previewVerb,
			Summary: "list the suites a gating run would start",
			Why:     "the suites a gating run would start for this checkout, and why the rest are absent",
			Alone:   true,
			Answer:  s.runPreview},
	}
}

// runList answers the suite table, and reads neither the checkout nor the
// toolchain to do it.
func (s *session) runList() (any, int) { return Catalog(), 0 }

// runPreview answers the run list a gating run would start for this checkout,
// and runs nothing. An operator whose run started fewer suites than they
// expected reads here which suites the suite map ruled out and why.
func (s *session) runPreview() (any, int) {
	root, err := s.checkout()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	plan, err := planRun(root)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return plan.Report, 0
}

// signalRooted answers an action that runs under a context SIGINT and SIGTERM
// cancel, so a stopped run kills its in-flight suite's process group and
// removes what it built instead of dying with them still running.
//
// The first signal cancels ctx and also restores the default handling
// (context.AfterFunc runs stop), so a second Ctrl-C ends le at once when an
// operator will not wait for the group to empty.
func signalRooted(run func(context.Context) (any, int)) func() (any, int) {
	return func() (any, int) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		context.AfterFunc(ctx, stop)
		return run(ctx)
	}
}

// runGating runs the gating suites under their own budgets.
func (s *session) runGating(ctx context.Context) (any, int) {
	if !hostReady() {
		return nil, 1
	}
	tc, err := s.toolchain()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return runGating(ctx, tc)
}

// hostReady reports whether this host can run a functional suite, after
// reporting the refusal when it cannot. Every action that starts a suite asks it
// before the toolchain probe and the build, because a host without the loopback
// addresses the fixtures bind fails at the first fixture that binds one, after
// the whole build.
func hostReady() bool {
	if err := setup.FunctionalHostPreflight(); err != nil {
		leaction.ReportError(err)
		return false
	}
	return true
}

// table builds this invocation's action table: the three area actions, one row
// per suite, and the verifier-only ExaBGP action.
func table(s *session) leaction.Area {
	rows := make([]leaction.Action, 0, len(Suites)+len(areaActions(s))+1)
	rows = append(rows, areaActions(s)...)
	for _, suite := range Suites {
		rows = append(rows, leaction.Action{
			Verb:    suite.Name,
			Heavy:   true,
			Does:    runDoes,
			Summary: suite.Summary,
			Why:     suite.Why,
			Answer:  s.suiteRunner(suite),
		})
	}
	rows = append(rows, leaction.Action{
		Verb:    "exabgp",
		Heavy:   true,
		Does:    runDoes,
		Summary: "run every ExaBGP compatibility case",
		Why:     "build the isolated ze and le test subjects and run every ExaBGP compatibility case",
		Answer:  s.runExaBGP,
	})
	rows = append(rows, leaction.Action{
		Verb:    fleetWebVerb,
		Heavy:   true,
		Does:    runDoes,
		Summary: "run the fleet web browser suites on sample and real builds",
		Why:     "build sample and real ze fleet binaries and run the fleet web browser cases and narrow/keyboard check",
		Answer:  signalRooted(s.runFleetWeb),
	})
	return leaction.New(Area, rows...)
}

// suiteRunner answers the action that runs one suite under its own cap. A
// SIGINT or SIGTERM kills the suite's process group (Execute) and removes its
// raw coverage; Answer's deferred release then removes the set.
func (s *session) suiteRunner(suite Suite) func() (any, int) {
	return signalRooted(func(ctx context.Context) (any, int) {
		if !hostReady() {
			return nil, 1
		}
		tc, err := s.toolchain()
		if err != nil {
			leaction.ReportError(err)
			return nil, 1
		}
		if suite.Warm {
			if err := s.warm(); err != nil {
				leaction.ReportError(err)
				return nil, 1
			}
		}
		set, err := s.binaries()
		if err != nil {
			leaction.ReportError(err)
			return nil, 1
		}
		covers, err := coverRoot(tc.Root)
		if err != nil {
			leaction.ReportError(err)
			return nil, 1
		}
		cover, reduce := suiteCoverage(tc, suite, covers)
		code, seconds, tally := Execute(ctx, tc, suite, set, cover)
		if ctx.Err() != nil {
			if cover != "" {
				removeTree(cover)
			}
			var tb textbuf.Buffer
			return interrupted(tb.Str("during suite ").Str(suite.Name).String(), 0)
		}
		reduce()
		outcome := judgeSuiteOutcome(suite, code, tally)
		reportCode := code
		if outcome.Failed && reportCode == 0 {
			reportCode = runner.ExitExaminedNothing
		}
		if !outcome.Failed && outcome.DeclaredReason != "" {
			reportCode = 0
		}
		return SuiteRun{
			Suite:           suite.Name,
			Budget:          suite.Budget(),
			Seconds:         seconds,
			Code:            reportCode,
			Executed:        outcome.Executed,
			Skipped:         outcome.Skipped,
			ExaminedNothing: outcome.ExaminedNothing,
			DeclaredReason:  outcome.DeclaredReason,
			Expired:         code == killedByBudget,
		}, reportCode
	})
}

func (s *session) runExaBGP() (any, int) {
	if !hostReady() {
		return nil, 1
	}
	root, err := s.checkout()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return runExaBGP(context.Background(), root, nil)
}

func (s *session) runFleetWeb(ctx context.Context) (any, int) {
	root, err := s.checkout()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"Cannot locate the Ze repository root for fleet-web.",
			"fleet-web builds sample and real ze binaries from the checkout root.",
			"Run ./le test functional fleet-web inside the Ze repository checkout"))
		return nil, 1
	}
	return runFleetWeb(ctx, root, nil)
}

// Actions answers the command surface as data, and is what a bare command line
// prints. It is the table and nothing beside it, so a verb a reader sees here
// is a verb this area dispatches.
func Actions() leaction.List { return table(&session{}).Actions() }

// Subs is the one-line hint help renders under the command.
//
// The hint shows the shape of a suite verb instead of all 32 verbs. This area
// differs because leaction usually derives a hint by naming every action. A
// list of 32 names is not a useful hint. The next keyword reveals those names.
func Subs() string {
	var tb textbuf.Buffer
	actions := areaActions(&session{})
	for index := range actions {
		action := &actions[index]
		tb.Str(action.Verb).Str(" (").Str(action.Why).Str(") | ")
	}
	return tb.Str("<suite> | exabgp | fleet-web").String()
}

// Answer is the `le test functional` command.
//
// One table dispatches, lists, helps and refuses. The one word read here is a
// selector after a suite verb (refusedSelector), which the table would refuse
// without naming the command that selects. A line naming one action runs that
// action. A line naming
// several sweeps them in the order they were typed, and stops at the first
// failure.
func Answer(args []string) (any, int) {
	// A bare command line answers the verbs and builds nothing (owner directive,
	// 2026-09-02). A developer who types the area name starts no run and waits
	// on no toolchain probe. The listing names `gating` as the run that name
	// used to start. `list` keeps the suite table, which answers what a suite
	// costs.
	if len(args) == 0 {
		return Actions(), 0
	}
	if refusedSelector(args) {
		return nil, 2
	}

	current := newSession(args)
	defer current.release()
	return table(current).AnswerOrSweep(args, leaction.StopAtFirstFailure)
}

// refusedSelector reports a selector typed after a suite verb, such as
// `le test functional plugin --pattern data-`, and answers true when it did.
// A suite action runs its whole suite under its budget and takes no selector;
// the suite's own runner does (Suite.SelectCommand). Without this the line met
// the table's generic refusal, which names the area's verbs and never the
// command that selects a test. Nothing has run when it answers, so the refusal
// costs no build.
func refusedSelector(args []string) bool {
	suite, ok := suiteForVerb(args[0])
	if !ok {
		return false
	}
	for _, word := range args[1:] {
		if !strings.HasPrefix(word, "-") {
			continue
		}
		var tb textbuf.Buffer
		tb.Str(Area).Byte(' ').Str(suite.Name).Str(" runs the whole suite and takes no selector, got ").Quoted(word).
			Str("; select tests with the suite's own runner: ").Str(suite.SelectCommand()).
			Str(" --pattern TEXT (or --start ID, or ID_OR_NAME...)")
		leaction.ReportError(errors.New(tb.String()))
		return true
	}
	return false
}

// newSession reads the whole command line before anything runs.
// The binary set therefore carries the label and the extra binaries the named
// suites drive.
func newSession(args []string) *session {
	named := make([]Suite, 0, len(args))
	for _, verb := range args {
		if suite, ok := suiteForVerb(verb); ok {
			named = append(named, suite)
		}
	}

	current := &session{label: "functional"}
	if len(named) == 1 {
		current.label = named[0].Name
	}
	// Both closures ask for the toolchain rather than reading current.tc.
	// The field is filled lazily, behind s.probed, so reading it directly
	// hands Prepare and warmCITestPackages a zero Toolchain with an empty
	// Root whenever binaries() or warm() runs before toolchain() does. That
	// is a value neither of them can tell from a real answer, and only the
	// statement order inside suiteRunner kept it populated: an obligation
	// nothing named and no test held.
	current.buildFn = func() (BinarySet, error) {
		tc, err := current.toolchain()
		if err != nil {
			return BinarySet{}, err
		}
		return PrepareFor(tc, current.label, named)
	}
	current.warmFn = func() error {
		tc, err := current.toolchain()
		if err != nil {
			return err
		}
		return warmCITestPackages(tc)
	}
	return current
}

// suiteForVerb accepts the bare suite names printed by the failure rerun and
// their historical "-test" aliases.
func suiteForVerb(verb string) (Suite, bool) {
	name, isAlias := strings.CutSuffix(verb, "-test")
	if !isAlias {
		name = verb
	}
	return SuiteNamed(name)
}
