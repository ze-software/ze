// Design: docs/architecture/testing/tracked-build-gate.md -- the scoped compile of a prospective commit
//
// Related: repositorytrackedbuild.go -- the whole-tree gate whose export, environment and build cache this file reuses
//
// change.go answers one question for `./le commit create`: do the packages a
// commit's Go files reach still compile in the tree the commit produces, where
// they compiled in the tree it starts from. The whole-tree gate (Run) is
// detective: it judges what git already holds. This one is preventive, and it
// stays cheap by compiling only what the change reaches, once, under one tag
// set, and by linking and running nothing.
//
// The tree it compiles is an export of the commit's own content, written by
// export.Commit and removed before the answer is returned. Nothing is edited,
// developed or tested in it, so it is evidence about a commit, as Run's export
// of HEAD is, and never a second place where work happens.

package repocompiles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/repo/export"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	"github.com/ze-software/ze/internal/le/repo/objects"
)

const (
	// changeDeadline bounds one judgement: the export, the generated YANG glue
	// and every compile. A run it ends holds no verdict, so the commit is
	// prepared unjudged and GitHub CI compiles the pushed commit. A change to
	// a package many others import recompiles each importer and will often end
	// here on a cold build cache.
	changeDeadline = 4 * time.Minute

	// changeReachMax is the most packages one judgement compiles. A change
	// that reaches more is a compile of a large part of the module, which no
	// commit pays (ai/META-DECISIONS.md, "How agents work": a repo-wide
	// compile is a whole-tree check).
	changeReachMax = 150

	// missingExactMax is the most unselected files the missing-file search
	// narrows one at a time. Each one costs a compile of the broken packages;
	// above it the search names the whole candidate set.
	missingExactMax = 6

	// outputBytesMax bounds the compiler text kept for one package.
	outputBytesMax = 4000

	// featureManifest is the manifest every Ze tree declares its gate tags
	// in. A tree without one is not a Ze tree this file can pick tags for.
	featureManifest = "feature-gates.txt"

	// changeScratch names this file's export under the session scratch, apart
	// from the whole-tree gate's.
	changeScratch = "commit-compile"

	goSuffix   = ".go"
	yangSuffix = ".yang"
	goModFile  = "go.mod"
)

// ChangeState is the answer of one scoped compile.
type ChangeState uint8

const (
	// ChangeUnspecified is the zero value: no judgement was made.
	ChangeUnspecified ChangeState = iota
	// ChangeNotApplicable says the change carries nothing this host compiles.
	ChangeNotApplicable
	// ChangeCompiles says every reached package that compiled before the
	// change still compiles after it.
	ChangeCompiles
	// ChangeBreaks says at least one package compiled before the change and
	// does not compile after it.
	ChangeBreaks
	// ChangeNotJudged says the compile could not answer. Detail says why.
	ChangeNotJudged
)

// Change is a prospective commit as the scoped compile reads it.
type Change struct {
	// Repo is the checkout whose object store holds both trees.
	Repo string
	// Before is the tree the commit starts from: HEAD, or HEAD with the
	// earlier blocks of the same script applied.
	Before string
	// After is the tree the commit produces.
	After string
	// Paths is every path the commit carries or removes, repo-relative.
	Paths []string
	// Candidates answers the paths the working tree changed that the commit
	// does not carry whole. It is called only when the change breaks a
	// package, to find the files that would make it compile. Nil means the
	// question is not asked.
	Candidates func() ([]string, error)
	// Inspect, when set, is called once with the exported tree holding what
	// the commit produces, after a verdict of ChangeCompiles or ChangeNotJudged
	// (including a compile deadline timeout, once the export and YANG glue
	// succeeded) and before the export is removed. Its ctx is the caller's,
	// free of the compile's bound. `./le commit create` lints the tree there,
	// so a commit pays for one export even when the compile times out. It is
	// not called for ChangeBreaks or ChangeNotApplicable.
	Inspect func(ctx context.Context, tree string)
}

// Breakage is one package the change breaks.
type Breakage struct {
	// Package is the import path.
	Package string
	// Added says the commit adds the package whole, so nothing compiled
	// before it: the break is that what the commit adds does not compile.
	Added bool
	// Output is what the compiler or the package loader said, or empty when
	// the package was only left uncompiled behind another broken one.
	Output string
}

// ChangeVerdict is what JudgeChange answers.
type ChangeVerdict struct {
	State ChangeState
	// Detail says why the change is not applicable or was not judged.
	Detail string
	// Packages counts the packages compiled, each with its tests.
	Packages int
	// Broken holds the packages the change breaks, sorted by import path.
	Broken []Breakage
	// AlreadyBroken holds the reached packages that did not compile before
	// the change either. They never refuse a commit.
	AlreadyBroken []string
	// Skipped holds the changed Go files no package compiled on this host
	// under the tag set, so the verdict says nothing about them.
	Skipped []string
	// Missing holds the unselected working-tree files that make every broken
	// package compile, or nothing when the search could not answer.
	Missing []string
	// MissingExact says every file of Missing is needed. When false, Missing
	// is a set that is enough and may hold more than is needed.
	MissingExact bool
}

// JudgeChange compiles the packages the change reaches in the tree the commit
// produces and, for each one that fails, in the tree it starts from. Only a
// package that compiled before and does not after is the change's break.
//
// It never returns an error: a run that cannot answer is ChangeNotJudged with
// its reason, so a caller cannot read a failed run as a clean one.
func JudgeChange(ctx context.Context, change Change) ChangeVerdict {
	dirs, moved := changedGoDirs(change.Paths)
	if moved != "" {
		var tb textbuf.Buffer
		return changeNotJudged(tb.Str(moved).
			Str(" moves a dependency, which reaches every package, and a commit never compiles the whole module").String())
	}
	if len(dirs) == 0 {
		return ChangeVerdict{State: ChangeNotApplicable, Detail: "the commit carries no Go file"}
	}
	repo, err := filepath.Abs(change.Repo)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	before, err := objects.ResolveTree(ctx, repo, change.Before)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	after, err := objects.ResolveTree(ctx, repo, change.After)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	// Asked of git before anything is exported, so a tree that declares no
	// gate tags costs one object read and no export.
	_, declared, err := objects.ReadRegularPath(ctx, repo, after, featureManifest)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	if !declared {
		return changeNotJudged("the tree the commit produces holds no " + featureManifest + ", so no tag set names what to compile")
	}

	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, changeDeadline)
	defer cancel()
	tree, err := changeTree(repo)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	defer func() {
		if rmErr := os.RemoveAll(tree); rmErr != nil {
			var tb textbuf.Buffer
			tb.Str("compiles: could not remove ").Str(tree).Str(": ").Err(rmErr).Byte('\n').StdErr() //nolint:errcheck // CLI output
		}
	}()

	run := &changeRun{ctx: ctx, repo: repo, tree: tree, before: before, after: after, paths: change.Paths}
	verdict := run.judge(dirs, change.Candidates)
	if verdict.State == ChangeBreaks {
		// judge read the deadline before it called the change broken, so only
		// the missing-file search can have been cut short.
		return verdict
	}
	// A compile the deadline killed fails exactly as a broken package does, so
	// no other verdict reached under an expired deadline is kept. When the
	// export and generated YANG glue already succeeded, hand that tree to
	// Inspect under caller's ctx so lint does not unpack the repository twice.
	if ctx.Err() != nil {
		if run.ready && change.Inspect != nil {
			run.inspect(caller, change.Inspect)
		}
		return deadlineExpired()
	}
	if (verdict.State == ChangeCompiles || verdict.State == ChangeNotJudged) && run.ready && change.Inspect != nil {
		run.inspect(caller, change.Inspect)
	}
	return verdict
}

// InspectTree exports treeish into a fresh directory under the session
// scratch, writes its generated YANG glue, calls inspect with it and removes
// it. It is the export JudgeChange makes, for a caller with no compile to
// share one with: a commit prepared with no-compile or one the compile could
// not judge, and the range a push publishes.
func InspectTree(ctx context.Context, repo, treeish string, inspect func(context.Context, string)) error {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	tree, err := changeTree(repo)
	if err != nil {
		return err
	}
	defer func() {
		if rmErr := os.RemoveAll(tree); rmErr != nil {
			var tb textbuf.Buffer
			tb.Str("compiles: could not remove ").Str(tree).Str(": ").Err(rmErr).Byte('\n').StdErr() //nolint:errcheck // CLI output
		}
	}()
	if err := export.CommitBuildInputs(ctx, repo, treeish, tree); err != nil {
		return err
	}
	if err := export.PrepareCompiledYANG(ctx, tree, changeEnviron(repo)); err != nil {
		return err
	}
	inspect(ctx, tree)
	return nil
}

// changeEnviron is the build environment of an export: the tracked build's,
// on the checkout's shared build cache unless the caller names one.
func changeEnviron(repo string) []string {
	environ := goEnv(Flavor{})
	if os.Getenv("GOCACHE") == "" {
		environ = append(environ, "GOCACHE="+filepath.Join(repo, "cache", "go-cache"))
	}
	return environ
}

// changeTree answers a new, empty directory to export into, under this
// session's scratch as the whole-tree gate's is (scratchTree), and unique to
// the call, so two judgements in one process never share an export.
func changeTree(repo string) (string, error) {
	session, err := lepath.ResolveSession(repo, true)
	if err != nil {
		return "", err
	}
	parent := filepath.Join(repo, session.Scratch, changeScratch)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, "tree-")
}

// deadlineExpired answers a run its bound ended.
func deadlineExpired() ChangeVerdict {
	var tb textbuf.Buffer
	return changeNotJudged(tb.Str("the compile did not finish inside its ").Str(changeDeadline.String()).Str(" bound").String())
}

// changeNotJudged answers a run that could not judge, with its reason cut to
// what a one-line report holds.
func changeNotJudged(reason string) ChangeVerdict {
	return ChangeVerdict{State: ChangeNotJudged, Detail: firstLine(reason)}
}

// changedGoDirs answers the directories of the Go files the change carries or
// removes, sorted, the module root as the empty string. moved names the first
// path that changes the module graph itself: go.mod, go.sum or vendored code
// reaches every package, which is the whole-tree compile a commit does not pay.
func changedGoDirs(paths []string) (dirs []string, moved string) {
	for _, changed := range paths {
		if dependencyPath(changed) {
			return nil, changed
		}
		if !strings.HasSuffix(changed, goSuffix) {
			continue
		}
		dir := path.Dir(changed)
		if dir == "." {
			dir = ""
		}
		if slices.Contains(dirs, dir) {
			continue
		}
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	return dirs, ""
}

// dependencyPath says whether a path declares or holds the module's
// dependencies.
func dependencyPath(changed string) bool {
	if changed == goModFile {
		return true
	}
	if changed == "go.sum" {
		return true
	}
	return strings.HasPrefix(changed, "vendor/")
}

// changeRun is one judgement over one exported tree. NOT safe for concurrent
// use: every step rewrites the tree the next one compiles.
type changeRun struct {
	ctx           context.Context
	repo          string
	tree          string
	before, after string
	paths         []string
	tags          string
	environ       []string
	// holds is the tree the export holds now: after once exported, before
	// while a failing package is compiled as the commit finds it.
	holds string
	// ready is true once both export and PrepareCompiledYANG succeeded, so
	// Inspect can safely reuse the export even if a later compile step times
	// out or is not judged.
	ready bool
	// module is the import path of the module root, read from the listing.
	module string
}

// listedPackage is the part of Go's package description this file reads.
type listedPackage struct {
	ImportPath   string
	ForTest      string
	Export       string
	GoFiles      []string
	CgoFiles     []string
	TestGoFiles  []string
	XTestGoFiles []string
	Imports      []string
	TestImports  []string
	XTestImports []string
	Module       *listedModule
	Error        *listedError
	DepsErrors   []listedError
}

type listedModule struct {
	Path string
}

type listedError struct {
	Pos string
	Err string
}

// The JSON fields each listing asks for. Naming them spares Go the embed and
// build-info scans a whole description costs.
const (
	graphFields   = "-json=ImportPath,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,Imports,TestImports,XTestImports,Module"
	compileFields = "-json=ImportPath,ForTest,Export,GoFiles,CgoFiles,Error,DepsErrors"
)

// refused says the compiler or the loader named a problem with this package.
func (p *listedPackage) refused() bool {
	if p.Error != nil {
		return true
	}
	return len(p.DepsErrors) != 0
}

// compiled says Go produced this package's export data: positive proof that
// it compiled, which the absence of an error is not.
func (p *listedPackage) compiled() bool {
	if p.refused() {
		return false
	}
	return p.Export != ""
}

// failing says this package has source and was not compiled: refused, or left
// behind a dependency that was.
func (p *listedPackage) failing() bool {
	if p.refused() {
		return true
	}
	if p.Export != "" {
		return false
	}
	return len(p.GoFiles)+len(p.CgoFiles) != 0
}

// noBuildableSource says go list found no file this host compiles for this
// non-test package: either the directory holds only external *_test files (no
// error, no GoFiles/CgoFiles, no Export), or every Go file in it was excluded
// by build constraints (go/build.NoGoError). A test variant (ForTest != "")
// never qualifies, because Go emits one only when buildable test files exist.
// A syntax error, missing import, or package-name conflict is not this state:
// those are pre-existing breaks whose Error names the failure.
func (p *listedPackage) noBuildableSource() bool {
	if p.ForTest != "" {
		return false
	}
	if len(p.GoFiles)+len(p.CgoFiles) != 0 {
		return false
	}
	if p.Export != "" {
		return false
	}
	if !p.refused() {
		return true
	}
	if len(p.DepsErrors) != 0 {
		return false
	}
	if p.Error == nil {
		return false
	}
	errText := p.Error.Err
	if strings.HasPrefix(errText, "build constraints exclude all Go files in ") {
		return true
	}
	if strings.HasPrefix(errText, "no Go files in ") {
		return true
	}
	return strings.HasPrefix(errText, "no buildable Go source files in ")
}

// plain answers the import path of the package a record belongs to: itself,
// or the package a test variant ("p [p.test]", "p_test [p.test]", "p.test")
// tests.
func (p *listedPackage) plain() string {
	if p.ForTest != "" {
		return p.ForTest
	}
	name, _, _ := strings.Cut(p.ImportPath, " ")
	return name
}

// said answers what Go reported about this package, empty when nothing.
func (p *listedPackage) said() string {
	var tb textbuf.Buffer
	if p.Error != nil {
		tb.Str(strings.TrimSpace(p.Error.Err)).Byte('\n')
	}
	for _, dependency := range p.DepsErrors {
		tb.Str(strings.TrimSpace(dependency.Err)).Byte('\n')
	}
	return strings.TrimSpace(tb.String())
}

// inspect hands the export to the caller's inspection, as the tree the commit
// produces. A judgement that found a package already broken compiled it again
// as the commit finds it, so the export is put back first; when it cannot be,
// inspect is not called, and the caller sees that no inspection ran.
func (r *changeRun) inspect(caller context.Context, inspect func(context.Context, string)) {
	if r.holds != r.after {
		if err := r.restore(caller, r.after); err != nil {
			return
		}
	}
	inspect(caller, r.tree)
}

// judge runs the steps in order. Each step that cannot answer ends the run as
// not judged, never as a clean compile.
func (r *changeRun) judge(dirs []string, candidates func() ([]string, error)) ChangeVerdict {
	if err := export.CommitBuildInputs(r.ctx, r.repo, r.after, r.tree); err != nil {
		return changeNotJudged(err.Error())
	}
	r.holds = r.after
	// The tag set is the exported tree's own: ze_core and every gate its
	// manifest declares, the set the unit tests of every package build under.
	tags, err := repofeaturetags.DaemonBuildTags(r.tree, coreTag)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	r.tags = tags
	r.environ = changeEnviron(r.repo)
	if err := export.PrepareCompiledYANG(r.ctx, r.tree, r.environ); err != nil {
		return changeNotJudged(err.Error())
	}
	r.ready = true

	graph, complaint := r.list(graphFields, buildPackages)
	if len(graph) == 0 {
		return changeNotJudged("the packages of the tree the commit produces could not be listed: " + complaint)
	}
	r.module = modulePath(graph)
	if r.module == "" {
		return changeNotJudged("go list named no module for the tree the commit produces")
	}
	targets := r.reached(graph, dirs)
	skipped, err := r.uncompiledFiles(graph)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	if len(targets) == 0 {
		return ChangeVerdict{State: ChangeNotApplicable, Skipped: skipped,
			Detail: "no changed Go file belongs to a package this host compiles under the feature tags"}
	}
	if len(targets) > changeReachMax {
		var tb textbuf.Buffer
		return changeNotJudged(tb.Str("the change reaches ").Int(int64(len(targets))).Str(" packages, more than the ").
			Int(changeReachMax).Str(" a commit compiles").String())
	}

	built, complaint := r.compile(targets)
	if len(built) == 0 {
		return changeNotJudged("the reached packages could not be compiled: " + complaint)
	}
	verdict := ChangeVerdict{State: ChangeCompiles, Packages: len(targets), Skipped: skipped}
	failing := failingOf(built)
	if len(failing) == 0 {
		return verdict
	}

	// Something fails after the change. Whether the change broke it is asked
	// of the tree the commit starts from, in the same export, cache and
	// environment, so whatever else is wrong on this host fails both sides.
	if err := r.restore(r.ctx, r.before); err != nil {
		return changeNotJudged(err.Error())
	}
	held, fresh, err := r.heldBefore(failing)
	if err != nil {
		return changeNotJudged(err.Error())
	}
	base := map[string]*listedPackage{}
	if len(held) != 0 {
		records, baseComplaint := r.compile(held)
		if len(records) == 0 {
			return changeNotJudged("the packages could not be compiled as the commit finds them: " + baseComplaint)
		}
		for index := range records {
			base[records[index].ImportPath] = &records[index]
		}
	}
	broken, already, added := splitFailing(failing, base, fresh)
	verdict.AlreadyBroken = already
	if len(broken) == 0 {
		return verdict
	}
	// Both compiles ran to their end, or neither side is evidence.
	if r.ctx.Err() != nil {
		return deadlineExpired()
	}
	verdict.State = ChangeBreaks
	verdict.Broken = breakages(broken, added, complaint)
	if candidates == nil {
		return verdict
	}
	if err := r.restore(r.ctx, r.after); err != nil {
		return verdict
	}
	verdict.Missing, verdict.MissingExact = r.missing(graph, verdict.Broken, candidates)
	return verdict
}

// list runs one `go list -e` in the exported tree and answers the packages it
// described and, beside them, what it complained of. No package at all means
// the listing itself failed, and the complaint then carries the reason.
//
// The child leads its own process group and the deadline kills the group, so
// a compiler Go started does not outlive it.
func (r *changeRun) list(arguments ...string) ([]listedPackage, string) {
	argv := make([]string, 0, 5+len(arguments))
	argv = append(argv, "list", "-e", "-trimpath", "-tags", r.tags)
	argv = append(argv, arguments...)
	cmd := exec.CommandContext(r.ctx, "go", argv...) //nolint:gosec // the tags come from the exported tree's manifest and the packages from its own listing
	cmd.Dir = r.tree
	cmd.Env = r.environ
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, runErr := cmd.Output()
	records, decodeErr := decodeListing(out)
	complaint := strings.TrimSpace(stderr.String())
	if decodeErr != nil {
		var tb textbuf.Buffer
		return nil, tb.Str("go list wrote a package description that does not parse: ").Err(decodeErr).String()
	}
	if len(records) != 0 {
		return records, complaint
	}
	var tb textbuf.Buffer
	tb.Str("go list described no package")
	if runErr != nil {
		tb.Str(": ").Err(runErr)
	}
	if complaint != "" {
		tb.Str(": ").Str(complaint)
	}
	return nil, tb.String()
}

// decodeListing reads the stream of JSON package descriptions go list writes.
func decodeListing(out []byte) ([]listedPackage, error) {
	var records []listedPackage
	decoder := json.NewDecoder(bytes.NewReader(out))
	for {
		var record listedPackage
		err := decoder.Decode(&record)
		if errors.Is(err, io.EOF) {
			return records, nil
		}
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
}

// compile type-checks and compiles packages and their test variants, and
// links and runs nothing: `go list -export -test` asks for each package's
// export data, which only a compile produces. Parallelism is one job's core
// share, so a commit does not take the machine from the other sessions.
func (r *changeRun) compile(packages []string) ([]listedPackage, string) {
	arguments := make([]string, 0, 6+len(packages))
	arguments = append(arguments, "-export", "-test", "-p", strconv.Itoa(gotoolchain.CoresPerJob()), compileFields, "--")
	arguments = append(arguments, packages...)
	records, complaint := r.list(arguments...)
	return bindTestMains(records, packages), complaint
}

// bindTestMains binds each test main Go synthesizes for a named package
// ("<package>.test") to that package via ForTest. Go leaves ForTest empty on
// the synthetic main, so without this binding plain() would read
// "<package>.test" as a package of its own with no earlier state, charging a
// pre-existing test load error to the commit and breaking missing-file lookup.
// Keeping the record bound rather than dropping it catches errors that arise
// only in the generated _testmain.go, such as a malformed TestMain or Test*
// signature.
func bindTestMains(records []listedPackage, packages []string) []listedPackage {
	byMain := make(map[string]string, len(packages))
	for _, name := range packages {
		byMain[name+".test"] = name
	}
	for index := range records {
		if target, isMain := byMain[records[index].ImportPath]; isMain {
			records[index].ForTest = target
		}
	}
	return records
}

// modulePath answers the import path of the module the listed packages
// belong to, or empty when no record names one.
func modulePath(graph []listedPackage) string {
	for index := range graph {
		if graph[index].Module == nil {
			continue
		}
		if graph[index].Module.Path != "" {
			return graph[index].Module.Path
		}
	}
	return ""
}

// importPath answers the import path of a module-relative directory.
func (r *changeRun) importPath(dir string) string {
	if dir == "" {
		return r.module
	}
	return r.module + "/" + dir
}

// dirOf answers the module-relative directory of an import path, and whether
// the path belongs to this module at all.
func (r *changeRun) dirOf(importPath string) (string, bool) {
	if importPath == r.module {
		return "", true
	}
	dir, own := strings.CutPrefix(importPath, r.module+"/")
	return dir, own
}

// reached answers the packages the change can stop compiling: each listed
// package a changed Go file sits in, and each package that imports one of
// those directories from its compiled or its test files.
//
// The imports are matched as written, never against the listed packages: a
// commit that removes a package's last file leaves no package to list, and
// its importers are exactly what has to be compiled. The walk stops at direct
// importers. A break needs the changed name, which needs the import, except
// through a type another package re-exports; following importers of importers
// to catch that would compile most of the module for a core package.
func (r *changeRun) reached(graph []listedPackage, dirs []string) []string {
	changed := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		changed[r.importPath(dir)] = true
	}
	var targets []string
	for index := range graph {
		record := &graph[index]
		if changed[record.ImportPath] {
			targets = append(targets, record.ImportPath)
			continue
		}
		if importsAny(record, changed) {
			targets = append(targets, record.ImportPath)
		}
	}
	slices.Sort(targets)
	return slices.Compact(targets)
}

// importsAny says whether a package imports one of the named import paths.
func importsAny(record *listedPackage, names map[string]bool) bool {
	for _, imports := range [][]string{record.Imports, record.TestImports, record.XTestImports} {
		for _, imported := range imports {
			if names[imported] {
				return true
			}
		}
	}
	return false
}

// uncompiledFiles answers the changed Go files the commit keeps that no
// listed package compiles on this host under the tag set: a file for another
// operating system, a file behind a tag the set lacks, or a file in no
// package. The verdict covers none of them, and says so.
func (r *changeRun) uncompiledFiles(graph []listedPackage) ([]string, error) {
	byPath := make(map[string]*listedPackage, len(graph))
	for index := range graph {
		byPath[graph[index].ImportPath] = &graph[index]
	}
	var skipped []string
	for _, changed := range r.paths {
		if !strings.HasSuffix(changed, goSuffix) {
			continue
		}
		_, err := os.Stat(filepath.Join(r.tree, filepath.FromSlash(changed)))
		if errors.Is(err, os.ErrNotExist) {
			// The commit removes it, so there is nothing left to compile.
			continue
		}
		if err != nil {
			return nil, err
		}
		dir := path.Dir(changed)
		if dir == "." {
			dir = ""
		}
		record, listed := byPath[r.importPath(dir)]
		if !listed {
			skipped = append(skipped, changed)
			continue
		}
		name := path.Base(changed)
		files := slices.Concat(record.GoFiles, record.CgoFiles, record.TestGoFiles, record.XTestGoFiles)
		if !slices.Contains(files, name) {
			skipped = append(skipped, changed)
		}
	}
	slices.Sort(skipped)
	return slices.Compact(skipped), nil
}

// failingOf answers the records that have source and were not compiled.
func failingOf(records []listedPackage) []*listedPackage {
	var failing []*listedPackage
	for index := range records {
		if records[index].failing() {
			failing = append(failing, &records[index])
		}
	}
	return failing
}

// heldBefore splits the packages of the failing records by whether the tree
// the commit starts from holds them, read from the export after restore put
// that tree back. held is compiled there. fresh is what the commit adds
// whole, which has no earlier state to compare with.
func (r *changeRun) heldBefore(failing []*listedPackage) (held []string, fresh map[string]bool, err error) {
	fresh = map[string]bool{}
	seen := map[string]bool{}
	for _, record := range failing {
		name := record.plain()
		if seen[name] {
			continue
		}
		seen[name] = true
		holds, err := r.holdsGoSource(name)
		if err != nil {
			return nil, nil, err
		}
		if holds {
			held = append(held, name)
			continue
		}
		fresh[name] = true
	}
	slices.Sort(held)
	return held, fresh, nil
}

// holdsGoSource says whether the exported tree holds a Go file in the
// directory of a package of this module. A directory the tree does not hold
// holds none. A directory that cannot be read is an error, never "none":
// answering none would call an existing package new and judge it without its
// earlier state.
func (r *changeRun) holdsGoSource(importPath string) (bool, error) {
	dir, own := r.dirOf(importPath)
	if !own {
		return false, nil
	}
	entries, err := os.ReadDir(filepath.Join(r.tree, filepath.FromSlash(dir)))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), goSuffix) {
			return true, nil
		}
	}
	return false, nil
}

// splitFailing decides, for each record that fails after the change, whether
// the change broke it. It broke a record that compiled before. A record that
// did not compile before is already broken and never refuses a commit, and
// neither does one whose earlier state the base compile did not describe.
//
// A test variant the commit adds (a package's first test file) has no earlier
// record of its own and is judged by the package it tests. A package the
// commit adds whole, or one whose directory held no buildable non-test file on
// this host before the change (only build-excluded files, or only external
// *_test files), is broken only when Go named a problem with it: with no
// earlier compile to compare against, an absent export alone proves nothing.
func splitFailing(failing []*listedPackage, base map[string]*listedPackage, fresh map[string]bool) (broken []*listedPackage, already []string, added map[string]bool) {
	added = make(map[string]bool, len(fresh))
	for name := range fresh {
		added[name] = true
	}
	for _, record := range failing {
		name := record.plain()
		if fresh[name] {
			if record.refused() {
				broken = append(broken, record)
			}
			continue
		}
		earlier, judged := base[record.ImportPath]
		if !judged {
			earlier, judged = base[name]
		}
		if !judged {
			already = append(already, name)
			continue
		}
		if earlier.compiled() {
			broken = append(broken, record)
			continue
		}
		if earlier.noBuildableSource() {
			if record.refused() {
				added[name] = true
				broken = append(broken, record)
			}
			continue
		}
		already = append(already, name)
	}
	slices.Sort(already)
	return broken, slices.Compact(already), added
}

// breakages groups the broken records by package and keeps what Go said of
// each. A package Go said nothing about was left uncompiled behind another
// broken one, or refused on stderr alone, so the listing's complaint stands
// in when no record of the run carries any text.
func breakages(broken []*listedPackage, fresh map[string]bool, complaint string) []Breakage {
	said := map[string][]string{}
	var names []string
	for _, record := range broken {
		name := record.plain()
		if _, known := said[name]; !known {
			names = append(names, name)
			said[name] = nil
		}
		text := record.said()
		if text == "" {
			continue
		}
		if slices.Contains(said[name], text) {
			continue
		}
		said[name] = append(said[name], text)
	}
	slices.Sort(names)
	anySaid := false
	result := make([]Breakage, 0, len(names))
	for _, name := range names {
		output := clip(strings.Join(said[name], "\n"))
		if output != "" {
			anySaid = true
		}
		result = append(result, Breakage{Package: name, Added: fresh[name], Output: output})
	}
	if !anySaid {
		result[0].Output = clip(complaint)
	}
	return result
}

// restore rewrites every path of the change to what tree holds: the file's
// content, or no file where tree holds none. That removes what the commit
// adds and puts back what it removes, so the export becomes that tree. A
// changed YANG source changes the generated glue, which is then written
// again.
func (r *changeRun) restore(ctx context.Context, tree string) error {
	regenerate := false
	for _, changed := range r.paths {
		if err := r.place(ctx, tree, changed); err != nil {
			return err
		}
		if strings.HasSuffix(changed, yangSuffix) {
			regenerate = true
		}
	}
	if regenerate {
		if err := export.PrepareCompiledYANG(ctx, r.tree, r.environ); err != nil {
			return err
		}
	}
	r.holds = tree
	return nil
}

// place writes one path of the export as tree holds it.
func (r *changeRun) place(ctx context.Context, tree, changed string) error {
	content, present, err := objects.ReadRegularPath(ctx, r.repo, tree, changed)
	if err != nil {
		return err
	}
	if !present {
		return r.remove(changed)
	}
	return r.write(changed, content)
}

// overlay writes one path of the export as the working tree holds it.
func (r *changeRun) overlay(changed string) error {
	content, err := os.ReadFile(filepath.Join(r.repo, filepath.FromSlash(changed))) //nolint:gosec // a path git reported inside the checkout
	if errors.Is(err, os.ErrNotExist) {
		return r.remove(changed)
	}
	if err != nil {
		return err
	}
	return r.write(changed, content)
}

func (r *changeRun) remove(changed string) error {
	err := os.Remove(filepath.Join(r.tree, filepath.FromSlash(changed)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// write publishes one file of the export by rename, so a compile never reads
// a file half written.
func (r *changeRun) write(changed string, content []byte) error {
	full := filepath.Join(r.tree, filepath.FromSlash(changed))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return err
	}
	staged, err := os.CreateTemp(filepath.Dir(full), ".staged-")
	if err != nil {
		return err
	}
	_, writeErr := staged.Write(content)
	closeErr := staged.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(err, os.Remove(staged.Name()))
	}
	return os.Rename(staged.Name(), full)
}

// missing finds the unselected working-tree files that make every broken
// package compile. The candidates are the unselected Go files in the broken
// packages' own directories and in the directories of the packages they
// import: where a caller left behind, or the definition a selected file
// calls, lives. With all of them written over the export the broken packages
// are compiled again. If they compile, each candidate is taken back out in
// turn and kept out when they still compile, so what is left is needed.
//
// It answers nothing when no candidate exists or the candidates are not
// enough, which is "cannot say", never "nothing is missing".
func (r *changeRun) missing(graph []listedPackage, broken []Breakage, unselected func() ([]string, error)) ([]string, bool) {
	paths, err := unselected()
	if err != nil {
		return nil, false
	}
	near := r.neighborhood(graph, broken)
	var candidates []string
	for _, candidate := range paths {
		if !strings.HasSuffix(candidate, goSuffix) {
			continue
		}
		dir := path.Dir(candidate)
		if dir == "." {
			dir = ""
		}
		if near[dir] {
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) == 0 {
		return nil, false
	}
	slices.Sort(candidates)
	for _, candidate := range candidates {
		if err := r.overlay(candidate); err != nil {
			return nil, false
		}
	}
	packages := make([]string, 0, len(broken))
	for _, one := range broken {
		packages = append(packages, one.Package)
	}
	if !r.compiles(packages) {
		return nil, false
	}
	if len(candidates) > missingExactMax {
		return candidates, false
	}
	var needed []string
	for _, candidate := range candidates {
		if err := r.place(r.ctx, r.after, candidate); err != nil {
			return candidates, false
		}
		if r.compiles(packages) {
			continue
		}
		if err := r.overlay(candidate); err != nil {
			return candidates, false
		}
		needed = append(needed, candidate)
	}
	// A compile the deadline killed reads as "still broken without this
	// file", so a narrowing it cut short is not exact.
	if r.ctx.Err() != nil {
		return candidates, false
	}
	return needed, true
}

// neighborhood answers the module-relative directories a missing file of the
// broken packages can sit in: each package's own, and each one it imports.
func (r *changeRun) neighborhood(graph []listedPackage, broken []Breakage) map[string]bool {
	byPath := make(map[string]*listedPackage, len(graph))
	for index := range graph {
		byPath[graph[index].ImportPath] = &graph[index]
	}
	near := map[string]bool{}
	for _, one := range broken {
		if dir, own := r.dirOf(one.Package); own {
			near[dir] = true
		}
		record, listed := byPath[one.Package]
		if !listed {
			continue
		}
		for _, imported := range slices.Concat(record.Imports, record.TestImports, record.XTestImports) {
			if dir, own := r.dirOf(imported); own {
				near[dir] = true
			}
		}
	}
	return near
}

// compiles says whether every one of packages, with its tests, compiles in
// the export as it stands. A listing that failed answers false.
func (r *changeRun) compiles(packages []string) bool {
	records, _ := r.compile(packages)
	if len(records) == 0 {
		return false
	}
	return len(failingOf(records)) == 0
}

// clip bounds one package's compiler text.
func clip(text string) string {
	text = strings.TrimSpace(text)
	if len(text) <= outputBytesMax {
		return text
	}
	return text[:outputBytesMax] + "\n... (cut)"
}

// firstLine answers the first line of a reason, for a one-line report.
func firstLine(reason string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(reason), "\n")
	return line
}
