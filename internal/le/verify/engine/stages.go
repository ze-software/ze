// Design: docs/architecture/testing/verify-freshness-scope.md -- fixed pre-commit stage population
// Package verifyengine orchestrates the native actions that make up full
// verification. The ordered population is declared here rather than discovered
// at run time.
package verifyengine

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// staticcheckParts is the number of pieces the Staticcheck feature matrix is
// cut into, one stage per piece.
//
// One Staticcheck run type-checks the whole module once per matrix row, and the
// matrix has held 38 rows since 2026-07-24, so the undivided stage measured
// 23m36s in CI (run 33450825487) against its own 25-minute bound and hit that
// bound on nearly every other run. Six pieces put 6 or 7 rows in a stage.
//
// Each piece is a heavy stage (HeavyStages), so CI gives each a shard of its
// own. Coverage does not depend on that: every piece runs exactly once whatever
// the shard count is, and only the balance does.
const staticcheckParts = 6

// raceParts is the number of pieces the race pass over the changed packages
// is cut into, one stage per piece.
//
// The pass races the change set, which is the whole tree when a push moves
// go.mod and when a full run published the whole tree. The undivided `verify
// deps unit-race-changed` reached what was then a 120-minute job bound of
// `.github/workflows/verify.yml` before it finished (2026-10-17). The packages
// are dealt by a hash of their import path (verifydeps.dealPackages), so three
// pieces each hold about a third of the packages. Their times differ: 97, 33
// and over 67 minutes in verify run 50208795881.
const raceParts = 3

// cachedParts is the number of pieces the cacheable unit pass is cut into, one
// stage per piece, dealt by the same hash as the race pass.
//
// The undivided `verify deps unit-cached` never finished on a hosted runner: it
// was still testing packages 45 minutes in when verify run 50208795881 reached
// its stage bound, behind lint and a Staticcheck piece on the same shard.
const cachedParts = 2

// unitCachedVerb names the cacheable unit pass, which fastStages leaves out
// whatever number of pieces it is cut into.
const unitCachedVerb = "unit-cached"

// Identity names one native root/action invocation.
type Identity struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

// Stage is one ordered pre-commit action.
type Stage struct {
	Identity Identity `json:"identity"`
	// Whole declares that the stage's action judges its whole subject whatever
	// change scope the run published (publishChangeScope), so a partial
	// population's verdict on it is a full judgement and replaces a full run's
	// red (JudgesInPart, carryForward).
	//
	// The zero value is the safe answer, and it is the default on purpose: a
	// stage a partial population shares with the full population and that does
	// not declare Whole is judged in part there, so its partial green never
	// replaces a full red it did not re-judge. A stage that learns to read the
	// scope therefore needs no edit here to stay correct; only the claim of a
	// full judgement does, and TestAWholeStageReachesNoChangeScopeReader
	// (internal/le) refuses that claim for a stage whose action's own package
	// reads the scope, unless the readers there were reviewed as ones the
	// stage never reaches. That check is package-granular and does not follow
	// imports: a reader in a package the action calls into is not seen, so a
	// Whole claim over such an action rests on the reviewer of the claim.
	Whole bool `json:"whole,omitempty"`
	// Class is what the stage spends to reach its verdict, declared where its
	// population lists it (classed). The push check runs the stages of
	// ClassStructure and no other (CheckStages).
	Class Class `json:"class"`
}

// Class says what a stage spends to reach its verdict: whether it reads the
// checkout and finishes in minutes, or runs tests, compiles the whole module,
// or needs more of the host than the checkout.
//
// It is declared on the stage where its population lists it, so `./le push
// check`, which runs ClassStructure alone, needs no edit when a stage is added:
// the new stage lands on the side its class names. The zero value declares
// nothing and is no answer: CheckStages leaves such a stage out, and
// TestEveryStageDeclaresAClass refuses it, so no stage joins or leaves the push
// check by omission.
type Class uint8

const (
	// ClassUnspecified is a stage that declared no class.
	ClassUnspecified Class = iota
	// ClassStructure judges the checkout's text, its structure or its git
	// history and finishes in minutes with the checkout and the Go toolchain
	// alone: a doc, arch, plugin, config or rule gate, a check that a derived
	// file is current, and the lint of the change set's packages.
	ClassStructure
	// ClassTests runs tests, benchmarks or functional suites.
	ClassTests
	// ClassWholeTree compiles, vets, type-checks or lints the whole module, or
	// one population no change narrows, once or once per feature row: the
	// stages that take a large part of an hour or more on a hosted runner.
	ClassWholeTree
	// ClassHost needs the network, root, a VM or Docker.
	ClassHost
)

// String names the class for a reader.
func (c Class) String() string {
	switch c {
	case ClassStructure:
		return "structure"
	case ClassTests:
		return "tests"
	case ClassWholeTree:
		return "whole-tree"
	case ClassHost:
		return "host"
	case ClassUnspecified:
		return "unspecified"
	}
	return "class-" + strconv.Itoa(int(c))
}

// MarshalText spells the class in the population's JSON by its name.
func (c Class) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// classed declares the class of each stage (Stage.Class). It is the only way a
// stage declares one, so the class is written where the stage is.
func classed(class Class, stages ...Stage) []Stage {
	for index := range stages {
		stages[index].Class = class
	}
	return stages
}

// CheckStages answers the population `./le push check` runs: every stage of
// the full and the changed populations that declares ClassStructure, once, in
// declared order. The selection reads the class and no stage name, so a stage
// added to either population joins it or stays out by the class it declares.
//
// It runs in place over the working tree with the change set published, as
// the fast and changed populations do, so a stage that reads the scope
// judges the change set (RunChecks). That is why the changed population's
// `go lint run changed` is in it and the full population's whole-module
// `go lint run` is not.
func CheckStages() []Stage {
	return structureStages(slices.Concat(fullStages(), changedStages()))
}

// structureStages is CheckStages over the populations it reads, so a test can
// hand it stages nobody declared.
func structureStages(populations []Stage) []Stage {
	var stages []Stage
	for _, current := range populations {
		if current.Class != ClassStructure {
			continue
		}
		if slices.ContainsFunc(stages, func(one Stage) bool { return one.Identity.Name == current.Identity.Name }) {
			continue
		}
		stages = append(stages, current)
	}
	return stages
}

// JudgesInPart reports whether mode's population judges the named stage only
// over its published scope while the full population judges all of it: the
// stage is in both populations and does not declare Whole. Only such a
// stage's full verdict survives a partial run. A cut run's mode
// (`changed-part-1-of-2`, Part.Name) is judged as the population it cut
// (BaseMode), and a mode that names no population is refused, never answered:
// a guessed "full" would let a partial green replace a full red.
func JudgesInPart(mode, name string) (bool, error) {
	base, err := BaseMode(mode)
	if err != nil {
		return false, err
	}
	if base == Mode {
		return false, nil
	}
	return judgesInPart(name, StagesForMode(base), fullStages())
}

// judgesInPart is JudgesInPart over the two populations it compares, so a test
// can add a stage nobody declared. A stage the partial population does not
// hold is not judged by it at all, which is an error rather than an answer.
func judgesInPart(name string, partial, full []Stage) (bool, error) {
	index := slices.IndexFunc(partial, func(one Stage) bool { return one.Identity.Name == name })
	if index < 0 {
		return false, errors.New("the population holds no stage " + name)
	}
	if !slices.ContainsFunc(full, func(one Stage) bool { return one.Identity.Name == name }) {
		return false, nil
	}
	return !partial[index].Whole, nil
}

// BaseMode answers the population a mode names: the mode itself for a
// population StagesForMode knows, or the population a cut run's mode
// (`<base>-part-<i>-of-<n>`, Part.Name) was dealt from. Any other mode is an
// error, because no population answers for it.
func BaseMode(mode string) (string, error) {
	if len(StagesForMode(mode)) > 0 {
		return mode, nil
	}
	refused := errors.New("verify mode " + strconv.Quote(mode) +
		" names no stage population: it is none of full, fast or changed, nor a cut of one (<mode>-part-<i>-of-<n>)")
	base, numbers, isCut := strings.CutLast(mode, "-part-")
	if !isCut {
		return "", refused
	}
	index, count, found := strings.Cut(numbers, "-of-")
	if !found {
		return "", refused
	}
	part, err := parsePart(index, count)
	if err != nil {
		return "", refused
	}
	if len(StagesForMode(base)) == 0 {
		return "", refused
	}
	if part.Name(base) != mode {
		return "", refused
	}
	return base, nil
}

// parsePart reads a cut's index and count as a valid Part.
func parsePart(index, count string) (Part, error) {
	i, err := strconv.Atoi(index)
	if err != nil {
		return Part{}, err
	}
	n, err := strconv.Atoi(count)
	if err != nil {
		return Part{}, err
	}
	part := Part{Index: i, Of: n}
	return part, part.Valid()
}

// staticcheckStages returns one stage per piece of the Staticcheck feature
// matrix. The rows each piece judges are dealt by the matrix itself, so a
// feature gate added to `feature-gates.txt` needs nothing here.
func staticcheckStages() []Stage {
	stages := make([]Stage, 0, staticcheckParts)
	for part := 1; part <= staticcheckParts; part++ {
		stages = append(stages, stage("go staticcheck", "check",
			"part", strconv.Itoa(part), "of", strconv.Itoa(staticcheckParts)))
	}
	return classed(ClassWholeTree, stages...)
}

// cachedStages returns one stage per piece of the cacheable unit pass. Each
// piece lists every package itself and tests its share, so a package added to
// the tree needs nothing here. The pass reads no change scope, so it is
// declared Whole.
func cachedStages() []Stage {
	stages := make([]Stage, 0, cachedParts)
	for part := 1; part <= cachedParts; part++ {
		stages = append(stages, stage("verify deps", unitCachedVerb,
			"part", strconv.Itoa(part), "of", strconv.Itoa(cachedParts)))
	}
	return whole(classed(ClassTests, stages...)...)
}

// raceStages returns one stage per piece of the race pass. Each piece lists
// its population through repochanged.Selector (the published whole tree in
// full mode and CI, or the change set since the anchor in changed/fast mode)
// and runs its hash-dealt share. Because its population varies with the mode's
// scope, each race piece is judged in part (never Whole).
func raceStages() []Stage {
	stages := make([]Stage, 0, raceParts)
	for part := 1; part <= raceParts; part++ {
		stages = append(stages, stage("verify deps", "unit-race-changed",
			"part", strconv.Itoa(part), "of", strconv.Itoa(raceParts)))
	}
	return classed(ClassTests, stages...)
}

// HeavyStages returns the stages that each take a large part of an hour or more
// on a hosted CI runner. They open the full population as one block, and
// `.github/workflows/verify.yml` deals that population round robin over at least
// as many shards as there are stages here, so shard <i> runs heavy stage <i> and
// no shard runs two. TestEachHeavyStageHasAShardOfItsOwn
// (internal/le/workflowcheck) refuses a shard count below the length of this
// list. The block is first, not last, so a light stage added to the population
// moves no heavy stage to another shard, whose caches hold another stage's work.
//
// Measured on 4 cores over the verify runs of 17 and 18 December 2026: lint 68
// minutes, a Staticcheck piece 43 to 67 when it reached a verdict, the undivided
// cached pass over 45 and unfinished, a race piece 33 to 97, the gating suites
// 63 with ui and smoke cut off at their budgets. Every other stage took 11
// minutes or less. A stage that grows past that belongs here, with one more
// shard in the workflow.
func HeavyStages() []Stage {
	return slices.Concat(
		// The whole-module lint. The push check lints the change set's
		// packages through the changed population's stage instead.
		whole(classed(ClassWholeTree, stage("go lint", "run"))...),
		staticcheckStages(),
		cachedStages(),
		raceStages(),
		// The gating suites read the published scope, so they declare no Whole.
		classed(ClassTests, stage(FunctionalCommand, "gating")),
	)
}

// fullStages returns the native verification actions in declared order: the
// heavy stages (HeavyStages), then every other one.
//
// Every stage whose action judges its whole subject whatever scope the run
// published is declared so through whole (Stage.Whole). The Staticcheck parts,
// `arch enumeration check` and the gating suite read the published scope and
// do not claim Whole, which is what makes a partial run's verdict on them a
// partial one. A stage added here without whole is judged in part by any
// partial population that shares it, which is the safe answer.
//
// Every stage also declares its Class through classed, and that class alone
// decides whether `./le push check` runs it (CheckStages).
func fullStages() []Stage {
	light := whole(classed(ClassStructure,
		stage("arch tier", "check"),
		stage("rfc", "check"),
		stage("arch iface-resolution"),
		stage("arch name-resolution", "check"),
		stage("arch exposed-surface", "check"),
		// No metric of Ze is registered outside the one form, and the list of
		// the names that still wait for it holds no name that is gone.
		stage("arch metric-form", "check"),
		stage("plugin boundary", "check"),
		stage("config coercion", "check"),
		stage("deps", "check"),
		stage("arch fs-persistence", "check"),
		stage("cli stdio", "check"),
		stage("config ports", "check"),
		stage("go version-pin", "check"),
		// Every patch of both families against what it was reviewed for: file
		// reads and one go env, so the fast mode keeps it.
		stage("go patch-stamps", "check"),
		stage("config claims"),
		stage("test sensitivity", "check"),
		// Every command, root, demo call site and offline flag obeys the CLI
		// grammar. It judges every registered command whatever the scope, and
		// before it was a stage only the unit tests ran it, so no check run
		// before a push met it.
		stage("cli grammar", "check"),
	)...)
	return slices.Concat(HeavyStages(), light, whole(
		// The whole-tree compile, in every shipped flavor.
		classed(ClassWholeTree, stage("repo compiles", "check"))...,
	), whole(classed(ClassStructure,
		stage("doc wiring"),
		stage("doc check", "all"),
		stage("doc check", "links"),
		// No tracked line names a retired build tag, harness file name or
		// harness variable, and no line cites an le command le does not hold,
		// so a line doing either is a regression.
		stage("doc check", "retired-commands"),
		// Every occurrence of a retired data-plane selector value outside its
		// declared class and line exceptions is converted to kernel, so a line
		// naming one again is a regression (AC-20 of
		// spec-dataplane-compatibility-guard).
		stage("doc check", "retired-selector-values"),
		stage("repo", "check", "tree"),
		stage("plugin imports", "check"),
		// The gated-plugin table is generated from the same manifest and the
		// registrations, so a gate added without regenerating it reddens here.
		stage("plugin gated-table", "check"),
		// A plugin that consumes what only another gate's plugin produces, with
		// no declared edge, runs silently empty in a build without that gate.
		stage("plugin coupling", "check"),
		stage("plugin declarations", "check"),
		// Every registering call of the plugin registry sits in package
		// initialization of a register file, so none can run after the seal.
		stage("plugin registration-sites", "check"),
	)...), classed(ClassStructure,
		// arch enumeration judges the CHANGE SET rather than the tree: the copies
		// already in the tree are `le arch enumeration report`, and this stage's red
		// means the change under test added one (owner decision, 2026-09-14).
		stage("arch enumeration", "check"),
	), whole(classed(ClassStructure,
		// arch compound-guard judges the LINES in the unpushed range, committed or
		// not: the base is the merge base of HEAD and the upstream, or origin/main,
		// read from refs, so this detached worktree answers the same range as its
		// source. A clean pushed checkout judges nothing, correctly, because pushed
		// code was judged before its push. No base exits 2. The tree held about
		// 3,000 splittable || guards in shipped code when it was written, and a
		// package scope would make a neighbor's old guards due on every touch.
		stage("arch compound-guard", "check"),
		// arch refuse-by-default judges the same unpushed LINES against the same
		// base as compound-guard: a changed line that answers a plausible value
		// where the code has no answer (an unmatched switch value or a miss
		// answered as a hit, an ADD-PATH identifier compared with zero, a state
		// answered from a literal). The tree's existing instances are owned by
		// spec-refuse-instead-of-defaulting and listed by `le arch
		// refuse-by-default report`, so a tree scope would red every commit.
		stage("arch refuse-by-default", "check"),
		// arch error-wrap and arch operator-error judge the same unpushed LINES
		// against the same base: a changed wrap that repeats the prefix its
		// error already carries, and a changed return of a registered command
		// handler, RPC handler or config verifier that hands the operator a
		// plain error with no fix. Neither reads the published scope, so each
		// is a full judgement of its subject in every population. The tree's
		// existing instances are `le arch error-wrap report` and `le arch
		// operator-error report`; a tree scope would red every commit
		// (spec-operator-errors-name-the-fix, AC-4).
		stage("arch error-wrap", "check"),
		stage("arch operator-error", "check"),
		stage("yang glue", "check"),
		// No declaration of the shipped YANG modules is written twice. The copies
		// that must stay are a reasoned table the check itself keeps current, so
		// the whole tree is judged whatever the change set holds.
		stage("yang duplicates", "check"),
		stage("repo feature-tags", "check"),
		stage("doc check", "templ-output"),
		stage("web vendor", "check"),
		stage("web assets", "check"),
		stage("doc index", "check"),
		stage("ai rules", "check", "render"),
		stage("ai rules", "check", "condensed"),
		stage("ai rules", "check", "metadata"),
		stage("repo arch-map", "check"),
		stage("test health", "check"),
		stage("site facts", "check"),
		// The committed size history describes HEAD's first-parent history: its
		// rules, its recorded commits, no gap, its line arithmetic, and its
		// newest day measured again at the commit it records. Commits after that
		// one are reported as lag, so it never fails for age. It reads git
		// objects, never the published scope, and exits 2 on a shallow clone.
		stage("site history", "check"),
		stage("web htmx", "check"),
	)...), whole(
		// go vet over the Linux evidence-script packages, a population no
		// change narrows.
		classed(ClassWholeTree, stage("verify deps", "evidence-vet"))...,
	), whole(
		// Every hook golden row and behavioral fixture, run as tests in process.
		classed(ClassTests, stage("ai hooks", "unit"))...,
	), whole(
		// govulncheck reads the vulnerability database over the network.
		classed(ClassHost, stage("verify deps", "vulnerability"))...,
	),
		// The fleet browser suites and narrow/keyboard check read the published
		// change scope, so they sit outside whole(...).
		classed(ClassTests, stage(FunctionalCommand, "fleet-web")),
		whole(classed(ClassTests,
			stage(FunctionalCommand, "exabgp"),
			// The hot-path allocation benchmarks.
			stage("verify deps", "alloc"),
			// ./... skips the regression tests Ze carries in vendor patches.
			stage("test unit", "pkg", "vendor-patches"),
		)...))
}

// fastStages returns the per-edit population: every full stage except the
// three whose subject is the whole tree rather than the edit. Evidence vetting
// and the allocation benchmarks read populations no edit narrows, and the
// cached unit pass covers every package, so what an edit still owes is the
// race pass over its own groups, which the `verify deps/unit-race-changed`
// pieces run in both modes.
//
// Every other stage keeps the identity it holds in full mode, and that is not
// a naming detail. A stage narrows itself or it does not: the Staticcheck
// matrix reads the run's feature-tag answer and judges fewer rows for it
// (gostaticcheck.DeriveScoped), while `go lint/run` reads no
// scope at all and loads the whole module whichever mode called it. Lint is a
// large part of a run's wall clock, so this list makes the population smaller
// without making the run proportionally faster. A stage that learns to narrow
// itself narrows fast mode too, with no edit here, and its Whole claim is then
// refused until it drops it (TestAWholeStageReachesNoChangeScopeReader).
func fastStages() []Stage {
	full := fullStages()
	stages := make([]Stage, 0, len(full))
	for _, current := range full {
		if wholeTreeOnly(current.Identity) {
			continue
		}
		stages = append(stages, current)
	}
	return stages
}

// wholeTreeOnly reports whether a stage judges a population no edit narrows,
// which fastStages leaves out. A piece of the cached pass is one of them
// however many pieces the pass is cut into.
func wholeTreeOnly(identity Identity) bool {
	if identity.Command != "verify deps" {
		return false
	}
	return slices.Contains([]string{"evidence-vet", unitCachedVerb, "alloc"}, identity.Args[0])
}

// changedStages returns the population of `./le verify changed`: the tests and
// the checks of what the change set reaches, and nothing that judges the whole
// tree. Every stage here narrows to the change set and widens only when the
// selector widened, which it says on stderr. Every stage but the race pieces
// reads the scope the run published; the race pieces select their groups from
// the same anchor through the refs, as they do in the full population, and are
// the only stages here declared Whole:
//
//   - `go lint/run/changed` lints the scope's packages
//   - `verify deps/unit-changed` tests the scope's packages under the scope's
//     tags, vets them, and compiles the bare ze_core binary
//   - the Staticcheck matrix judges the rows of the scope's tags
//   - the race pieces race the change set's groups
//   - the gating functional suite runs the suites the suite map selects
//
// It is owner-only; no agent runs any `./le verify` command (AGENTS.md). It is
// admitted through the job slots like any job and is not a release check.
func changedStages() []Stage {
	return slices.Concat(
		// The lint of the scope's packages, which the push check runs too.
		classed(ClassStructure, stage("go lint", "run", "changed")),
		classed(ClassTests, stage("verify deps", "unit-changed")),
		staticcheckStages(),
		raceStages(),
		classed(ClassTests, stage(FunctionalCommand, "gating")),
		classed(ClassTests, stage(FunctionalCommand, "fleet-web")),
	)
}

// whole declares each stage a full judgement in every population that holds
// it (Stage.Whole). It is the only way a stage claims one, so the claim is
// written where the stage is, and TestAWholeStageReachesNoChangeScopeReader
// (internal/le) refuses it for a stage that can reach a reader of the scope.
func whole(stages ...Stage) []Stage {
	for index := range stages {
		stages[index].Whole = true
	}
	return stages
}

// FunctionalCommand is the command every functional suite stage runs. Those
// stages bind the loopback addresses `./le setup` adds, so a caller that starts
// a population holding one checks the host first (verify.HostPreflight).
const FunctionalCommand = "test functional"

// Dealt answers the stages the given part of mode's population runs, or the
// error that says why the mode or the part names no population.
func Dealt(mode string, part Part) ([]Stage, error) {
	population := StagesForMode(mode)
	if len(population) == 0 {
		return nil, errors.New("no verify stages configured for mode " + mode)
	}
	return part.deal(population)
}

// StagesForMode returns a fresh stage population for a supported certificate
// mode. Unknown modes return nil and therefore cannot certify a tree.
func StagesForMode(mode string) []Stage {
	switch mode {
	case Mode:
		return fullStages()
	case FastMode:
		return fastStages()
	case ChangedMode:
		return changedStages()
	default:
		return nil
	}
}

func stage(command string, args ...string) Stage {
	return Stage{Identity: identity(command, args)}
}

func identity(command string, args []string) Identity {
	name := command
	if len(args) > 0 {
		name += "/" + strings.Join(args, "/")
	}
	return Identity{Name: name, Command: command, Args: args}
}
