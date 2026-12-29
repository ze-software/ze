// Design: docs/architecture/core-design.md -- the unit-test area as one command
// Overview: groups.go -- the named package groups, and what `all` sweeps
//
// A bare `le test unit` lists the actions and runs nothing. `le test unit all`
// runs the whole checkout, then each group whose build tags hide its tests from
// that run. Named actions run in command-line order, and every sweep returns
// the first failure's exit code. `le test unit pkg path <package>...` is the one
// action that takes arguments: it runs alone, admitted (pkg.go).
package testunit

import (
	"io"

	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/job"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/runlog"
)

// allVerb is the word that runs the whole checkout. It is an action beside the
// six groups rather than a row of the table, because it names no component
// group: it runs the population those groups are subsets of.
const allVerb = "all"

// allWhy is the reason the listing and the help print for that word.
const allWhy = "the whole checkout race-instrumented, then each group above whose build tags hide its tests from that run"

type streamRunner func(string, []string, string, []string, io.Writer) int
type rootResolver func() (string, error)

type toolchainLoader func(string) (gotoolchain.Toolchain, error)

func runGroupStream(action string, argv []string, dir string, environ []string, tally io.Writer) int {
	gaterun.Announce(action)
	return gaterun.StreamTee(argv, dir, environ, tally)
}

// table derives dispatch, listing, and help from the group table, with `pkg`
// appended as the action that runs named packages and `all` as the action that
// runs the whole checkout.
func table(tc gotoolchain.Toolchain, run streamRunner) leaction.Area {
	actions := actionsFor(tc, Table(), run)
	// `pkg` sits before `all`, so the help hint still ends by naming the run
	// of the whole checkout.
	actions = append(actions, pkgAction(tc), leaction.Action{
		Verb:    allVerb,
		Summary: "test the whole checkout, race-instrumented",
		Why:     allWhy,
		// `all` runs the population the groups are subsets of, so naming it
		// beside a group runs that group twice: once inside the sweep `all`
		// performs and once beside it. `le test unit all` on its own is
		// unaffected, because Alone is about SHARING a line.
		Alone:  true,
		Answer: allRunner(tc, run),
	})
	return leaction.New(Area, actions...)
}

// actionsFor turns a group population into the actions that run it. The spare
// slots are for the `pkg` and `all` actions its first caller appends.
func actionsFor(tc gotoolchain.Toolchain, rows []Group, run streamRunner) []leaction.Action {
	actions := make([]leaction.Action, 0, len(rows)+2)
	for _, group := range rows {
		actions = append(actions, leaction.Action{
			Verb:    group.Verb,
			Does:    "run",
			Summary: group.Summary,
			Why:     group.Why,
			Answer:  runner(tc, group, run),
		})
	}
	return actions
}

// allRunner runs the whole checkout, then every group whose build tags hide its
// tests from that run. It sweeps an area of its own, so each command is
// reported by name and the first failure's code is answered, which is what a
// named multi-action selection already does.
func allRunner(tc gotoolchain.Toolchain, run streamRunner) func() (any, int) {
	return func() (any, int) {
		actions := actionsFor(tc, allGroups(), run)
		verbs := make([]string, 0, len(actions))
		for index := range actions {
			verbs = append(verbs, actions[index].Verb)
		}
		return leaction.New(Area, actions...).Sweep(verbs, leaction.RunEveryAction)
	}
}

// runner executes one group with the race detector's cgo requirement and the
// test process concurrency cap, reading package counts through PkgReport and
// shared runlog.PackageCounter.
func runner(tc gotoolchain.Toolchain, group Group, run streamRunner) func() (any, int) {
	return func() (any, int) {
		argv := group.Argv(tc)
		var counter runlog.PackageCounter
		code := run(group.Verb, argv, tc.Root, tc.Environment(group.EnvOptions()), &counter)
		_ = counter.Close() //nolint:errcheck // in-memory line flush after child exited
		report := &PkgReport{
			Action: group.Verb,
			Vet:    group.crossTargeted(),
			Job: job.Report{
				Label:   group.Verb,
				Command: argv,
				Code:    code,
			},
		}
		report.applyCounts(counter.Counts(), code)
		return report, report.Code
	}
}

// metadataOnly builds the command surface without reading the checkout.
func metadataOnly() leaction.Area {
	return table(gotoolchain.Toolchain{}, runGroupStream)
}

// Actions returns the command surface as structured data. `all` is one of the
// area's actions, so the listing carries it beside the groups, with the reason
// every other action states.
func Actions() leaction.List {
	return metadataOnly().Actions()
}

// Subs returns the one-line action hint for command help.
func Subs() string {
	return metadataOnly().Subs()
}

// Answer is the `le test unit` command.
func Answer(args []string) (any, int) {
	return answer(args, lepath.Root, gotoolchain.New, runGroupStream)
}

// answer keeps checkout and process seams replaceable by package tests. The
// production path above always uses the repository root, native Go toolchain,
// and streaming group execution.
func answer(args []string, resolveRoot rootResolver, loadToolchain toolchainLoader, run streamRunner) (any, int) {
	// The listing is answered before the checkout is read, so a developer who
	// types the area name to see the groups starts no test run and waits on no
	// toolchain probe (owner directive, 2026-09-02).
	if len(args) == 0 {
		return Actions(), 0
	}

	root, err := resolveRoot()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	tc, err := loadToolchain(root)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}

	// A line that opens with an action taking arguments (`pkg`) is that
	// action's grammar, so it is answered rather than swept. Every other line
	// sweeps as before, a single group and `all` alone included, so their
	// payloads keep the sweep's shape. Area.AnswerOrSweep would answer a
	// one-word line itself and change that shape.
	area := table(tc, run)
	if area.TakesArguments(args[0]) {
		return area.Answer(args)
	}
	return area.Sweep(args, leaction.RunEveryAction)
}
