// Design: docs/architecture/core-design.md -- verifier dependencies as one command
// Overview: verifydeps.go -- plans, execution, and structured reports
package verifydeps

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"
)

// The vocabulary verbs the names of this area perform.
const (
	doesCheck = "check"
	doesRun   = "run"
)

type actionRunner func(context.Context, string, string, verifyengine.Part) (Report, int)

func actionTable(run actionRunner) leaction.Area {
	return leaction.New(Area,
		leaction.Action{
			Verb:    VerbEvidenceVet,
			Does:    doesCheck,
			Summary: "vet the Linux evidence-script packages",
			Why:     "vet the Linux evidence-script package population without feature tags",
			Heavy:   true,
			Answer:  actionAnswer(VerbEvidenceVet, run),
		},
		leaction.Action{
			Verb:    VerbVulnerability,
			Does:    doesCheck,
			Summary: "scan the dependency graph with govulncheck",
			Why:     "scan the Linux/amd64 dependency graph with an installed govulncheck",
			Heavy:   true,
			Answer:  actionAnswer(VerbVulnerability, run),
		},
		leaction.Action{
			Verb:    VerbUnitCached,
			Does:    doesRun,
			Summary: "run the cacheable non-race package pass",
			Why: "run the full cacheable non-race package pass and bare-core compile-out checks; " +
				"part <index> of <count> runs one piece of the packages, and the pieces together run every package; " +
				"it takes keywords, so it runs on its own and is never swept beside another verb",
			Heavy:      true,
			Parameters: partParameters("packages"),
			AnswerArgs: partAnswer(VerbUnitCached, run),
		},
		leaction.Action{
			Verb:    VerbUnitChanged,
			Does:    doesRun,
			Summary: "test and vet the packages the change reaches",
			Why:     "test and vet the packages the change set reaches and run the bare-core compile-out check",
			Heavy:   true,
			Answer:  actionAnswer(VerbUnitChanged, run),
		},
		leaction.Action{
			Verb:    VerbUnitRaceChanged,
			Does:    doesRun,
			Summary: "run the changed groups with race and cgo",
			Why: "derive changed Go groups and run them plus bare-core checks with race and cgo; " +
				"part <index> of <count> runs one piece of the packages, and the pieces together run every package; " +
				"it takes keywords, so it runs on its own and is never swept beside another verb",
			Heavy:      true,
			Parameters: partParameters("groups"),
			AnswerArgs: partAnswer(VerbUnitRaceChanged, run),
		},
		leaction.Action{
			Verb:    VerbAlloc,
			Does:    doesCheck,
			Summary: "enforce hot-path allocation ceilings",
			Why:     "measure registered hot-path benchmarks and enforce their allocs/op ceilings",
			Heavy:   true,
			Answer:  actionAnswer(VerbAlloc, run),
		},
	)
}

// partParameters declares the two keywords that cut a verb's population.
// subject is the word the help calls the members of that population.
func partParameters(subject string) []leaction.Parameter {
	return []leaction.Parameter{
		{Keyword: "part", Kind: leaction.KindUint, Help: "which piece of the " + subject + " this run judges, read with of", Value: "index", Requirement: leaction.Optional},
		{Keyword: "of", Kind: leaction.KindUint, Help: "how many pieces the " + subject + " are split into, read with part", Value: "count", Requirement: leaction.Optional},
	}
}

// partAnswer answers a verb whose population the part keywords cut.
func partAnswer(verb string, run actionRunner) func(leaction.Arguments) (any, int) {
	return func(args leaction.Arguments) (any, int) {
		part, err := partFrom(verb, args)
		if err != nil {
			leaction.ReportError(err)
			return nil, 2
		}
		return answerPart(verb, part, run)
	}
}

func actionAnswer(verb string, run actionRunner) func() (any, int) {
	return func() (any, int) { return answerPart(verb, verifyengine.Uncut(), run) }
}

func answerPart(verb string, part verifyengine.Part, run actionRunner) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, root, verb, part)
}

// partFrom answers the piece of verb's population an invocation runs.
//
// Naming neither keyword runs part 1 of 1, the whole population: the uncut
// population IS one piece, so no number stands for "the caller said nothing".
// Naming one keyword without the other is refused, because "part 2" alone
// cannot say how many pieces the packages were dealt into, and a guess would
// silently run the wrong subset.
func partFrom(verb string, args leaction.Arguments) (verifyengine.Part, error) {
	hasIndex := args.Has("part")
	hasCount := args.Has("of")
	if !hasIndex && !hasCount {
		return verifyengine.Uncut(), nil
	}
	if hasIndex != hasCount {
		return verifyengine.Part{}, fmt.Errorf("a cut pass needs both keywords: %s", partUsage(verb))
	}
	index, err := partNumber(verb, "part", args.One("part"))
	if err != nil {
		return verifyengine.Part{}, err
	}
	count, err := partNumber(verb, "of", args.One("of"))
	if err != nil {
		return verifyengine.Part{}, err
	}
	part := verifyengine.Part{Index: index, Of: count}
	if err := part.Valid(); err != nil {
		return verifyengine.Part{}, fmt.Errorf("%w: %s", err, partUsage(verb))
	}
	return part, nil
}

// partUsage is the line that cuts verb, which every refusal of a cut ends with.
func partUsage(verb string) string {
	return "le " + Area + " " + verb + " part <index> of <count>"
}

// partNumber reads one keyword's value as a counting number.
func partNumber(verb, keyword, declared string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(declared))
	if err != nil {
		return 0, partNumberRefusal(verb, keyword, declared)
	}
	if value < 1 {
		return 0, partNumberRefusal(verb, keyword, declared)
	}
	return value, nil
}

// partNumberRefusal names a keyword whose value is not a counting number.
func partNumberRefusal(verb, keyword, declared string) error {
	return fmt.Errorf("%s needs a whole number of 1 or more, got %q: %s", keyword, declared, partUsage(verb))
}

func metadataOnly() leaction.Area {
	return actionTable(func(context.Context, string, string, verifyengine.Part) (Report, int) {
		return Report{}, 0
	})
}

// Actions returns every gateless verifier verb in execution-table order.
func Actions() leaction.List { return metadataOnly().Actions() }

// Subs returns the one-line action hint for command help.
func Subs() string { return metadataOnly().Subs() }

// Answer is the `le verify deps` command.
func Answer(args []string) (any, int) {
	if len(args) == 0 {
		return Actions(), 0
	}
	return actionTable(Run).AnswerOrSweep(args, leaction.RunEveryAction)
}
