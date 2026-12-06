// Design: docs/contributing/testing.md -- scoped lint skips matrix flavors that cannot select any unclaimed file
// Related: verifylint.go -- the planner that queries base passes and prunes remaining flavors
// Related: linuxselect.go -- expressionTags for inspecting parsed build constraints
package golint

import (
	"errors"
	"fmt"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const parentDirPrefix = "../"

// scopedCandidate is one Go source file on disk under the scoped lint patterns.
type scopedCandidate struct {
	rel    string
	absDir string
	name   string
}

// shouldPruneScoped reports whether the current plan may pre-prune additional
// matrix flavors before spawning go list for them.
func (r *Runner) shouldPruneScoped(reportCoverage bool, inputs *planInputs) bool {
	if reportCoverage {
		return false
	}
	if inputs.population.everything {
		return false
	}
	return r.ops.pruneScopedFlavors
}

// planScopedPasses runs the two base passes first, prunes additional matrix
// flavors that cannot select any unclaimed source file under patterns, and
// returns the full ordered pass list matching the unpruned matrix shape.
func (r *Runner) planScopedPasses(base, flavors []Flavor, patterns []string, inputs *planInputs, seen map[string]bool) ([]PassPlan, error) {
	passes := make([]PassPlan, 0, len(base)+len(flavors))
	basePlans, err := r.planScopedBase(base, patterns, inputs, seen)
	if err != nil {
		return nil, err
	}
	passes = append(passes, basePlans...)

	extraPlans, err := r.planScopedExtras(flavors, patterns, inputs, seen)
	if err != nil {
		return nil, err
	}
	passes = append(passes, extraPlans...)
	return passes, nil
}

func (r *Runner) planScopedBase(base []Flavor, patterns []string, inputs *planInputs, seen map[string]bool) ([]PassPlan, error) {
	passes := make([]PassPlan, 0, len(base))
	if r.ops.listWorkers > 1 && len(base) > 1 {
		results := r.queryFlavorsParallel(base, patterns)
		for index, flavor := range base {
			pass, err := r.reduceBaseFlavor(flavor, results[index], patterns, inputs, seen)
			if err != nil {
				return nil, err
			}
			passes = append(passes, pass)
		}
		return passes, nil
	}
	for _, flavor := range base {
		packages, files, read, err := r.goList(flavor, patterns)
		res := flavorQueryResult{packages: packages, files: files, read: read, err: err}
		pass, err := r.reduceBaseFlavor(flavor, res, patterns, inputs, seen)
		if err != nil {
			return nil, err
		}
		passes = append(passes, pass)
	}
	return passes, nil
}

func (r *Runner) planScopedExtras(flavors []Flavor, patterns []string, inputs *planInputs, seen map[string]bool) ([]PassPlan, error) {
	needed, neededIndex, pruned := selectScopedFlavors(r, patterns, seen, flavors)
	passes := make([]PassPlan, 0, len(flavors))
	if len(needed) == 0 {
		if pruned {
			if inputErr := r.checkPlanningInputs(inputs, "scoped-flavor-prune"); inputErr != nil {
				return nil, inputErr
			}
		}
		for _, flavor := range flavors {
			passes = append(passes, r.passPlan(flavor, nil, true))
		}
		return passes, nil
	}

	var results []flavorQueryResult
	if r.ops.listWorkers > 1 && len(needed) > 1 {
		results = r.queryFlavorsParallel(needed, patterns)
	}

	nextNeeded := 0
	for index, flavor := range flavors {
		if nextNeeded >= len(neededIndex) {
			passes = append(passes, r.passPlan(flavor, nil, true))
			continue
		}
		if neededIndex[nextNeeded] != index {
			passes = append(passes, r.passPlan(flavor, nil, true))
			continue
		}
		var res flavorQueryResult
		if results != nil {
			res = results[nextNeeded]
		} else {
			packages, files, read, err := r.goList(flavor, patterns)
			res = flavorQueryResult{packages: packages, files: files, read: read, err: err}
		}
		nextNeeded++
		pass, err := r.reduceExtraFlavor(flavor, res, inputs, seen)
		if err != nil {
			return nil, err
		}
		passes = append(passes, pass)
	}
	return passes, nil
}

func (r *Runner) reduceBaseFlavor(flavor Flavor, res flavorQueryResult, patterns []string, inputs *planInputs, seen map[string]bool) (PassPlan, error) {
	inputs.population.add(res.read)
	if inputErr := r.checkPlanningInputs(inputs, flavor.Name); inputErr != nil {
		return PassPlan{}, errors.Join(res.err, inputErr)
	}
	if res.err != nil {
		return PassPlan{}, res.err
	}
	if len(res.packages) == 0 {
		return PassPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
	}
	if len(res.files) == 0 {
		return PassPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
	}
	for file := range res.files {
		seen[file] = true
	}
	return r.passPlan(flavor, patterns, false), nil
}

func (r *Runner) reduceExtraFlavor(flavor Flavor, res flavorQueryResult, inputs *planInputs, seen map[string]bool) (PassPlan, error) {
	inputs.population.add(res.read)
	if inputErr := r.checkPlanningInputs(inputs, flavor.Name); inputErr != nil {
		return PassPlan{}, errors.Join(res.err, inputErr)
	}
	if res.err != nil {
		return PassPlan{}, res.err
	}
	if len(res.packages) == 0 {
		return PassPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
	}
	if len(res.files) == 0 {
		return PassPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
	}
	scope := unclaimedPackages(res.packages, seen)
	for file := range res.files {
		seen[file] = true
	}
	return r.passPlan(flavor, scope, len(scope) == 0), nil
}

// selectScopedFlavors narrows the additional matrix flavors for a scoped plan
// to those that can select at least one Go source file on disk not yet claimed
// by earlier passes. When pruning is disabled, GOENV is customized, or patterns
// cannot be bounded to checkout directories on disk, it returns every flavor
// unchanged with pruned=false.
func selectScopedFlavors(r *Runner, patterns []string, seen map[string]bool, flavors []Flavor) (needed []Flavor, neededIndex []int, pruned bool) {
	if !r.ops.pruneScopedFlavors {
		return flavors, allFlavorIndices(len(flavors)), false
	}
	if os.Getenv("GOENV") != "" {
		return flavors, allFlavorIndices(len(flavors)), false
	}
	candidates, ok := collectScopedCandidates(r.root, patterns)
	if !ok {
		return flavors, allFlavorIndices(len(flavors)), false
	}
	unclaimed := make([]scopedCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !seen[candidate.rel] {
			unclaimed = append(unclaimed, candidate)
		}
	}
	if len(unclaimed) == 0 {
		return nil, nil, true
	}
	needed = make([]Flavor, 0, len(flavors))
	neededIndex = make([]int, 0, len(flavors))
	for index, flavor := range flavors {
		if flavorCanSelectAny(flavor, r.effectiveTags(flavor), unclaimed) {
			needed = append(needed, flavor)
			neededIndex = append(neededIndex, index)
		}
	}
	return needed, neededIndex, true
}

func allFlavorIndices(count int) []int {
	indices := make([]int, count)
	for index := range count {
		indices[index] = index
	}
	return indices
}

// collectScopedCandidates lists every Go source file on disk under bounded
// checkout-relative patterns (".", "./<dir>", "./<dir>/", "./<dir>/..."). It
// returns (nil, false) for unbounded patterns (such as "./..."), non-local
// import paths, active Go workspaces, symlinked directories, root escapes,
// unreadable directories, or empty matches so the planner falls back to
// querying every flavor.
func collectScopedCandidates(root string, patterns []string) ([]scopedCandidate, bool) {
	if len(patterns) == 0 {
		return nil, false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, false
	}
	absRoot = filepath.Clean(absRoot)
	activeWork, err := hasActiveGoWorkspace(absRoot)
	if err != nil {
		return nil, false
	}
	if activeWork {
		return nil, false
	}

	seenRel := make(map[string]bool)
	candidates := make([]scopedCandidate, 0)
	addCandidate := func(absDir, name string) error {
		absFile := filepath.Join(absDir, name)
		rel, relErr := filepath.Rel(absRoot, absFile)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return errors.New("candidate path resolved to checkout root")
		}
		if rel == ".." {
			return errors.New("candidate path escaped checkout root")
		}
		if strings.HasPrefix(rel, parentDirPrefix) {
			return errors.New("candidate path escaped checkout root")
		}
		if seenRel[rel] {
			return nil
		}
		seenRel[rel] = true
		candidates = append(candidates, scopedCandidate{
			rel:    rel,
			absDir: absDir,
			name:   name,
		})
		return nil
	}

	for _, pattern := range patterns {
		relDir, tree, ok := parseBoundedScopePattern(pattern)
		if !ok {
			return nil, false
		}
		absDir := filepath.Join(absRoot, filepath.FromSlash(relDir))
		if _, inside := checkoutDir(absRoot, absDir); !inside {
			return nil, false
		}
		if tree {
			if err := walkScopedTree(absRoot, absDir, addCandidate); err != nil {
				return nil, false
			}
			continue
		}
		if err := readScopedDir(absDir, addCandidate); err != nil {
			return nil, false
		}
	}
	if len(candidates) == 0 {
		return nil, false
	}
	return candidates, true
}

func hasActiveGoWorkspace(absRoot string) (bool, error) {
	gowork := os.Getenv("GOWORK")
	if gowork == "off" {
		return false, nil
	}
	if gowork != "" {
		return true, nil
	}
	info, err := os.Stat(filepath.Join(absRoot, "go.work"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return !info.IsDir(), nil
}

func parseBoundedScopePattern(pattern string) (relDir string, tree, ok bool) {
	if pattern == "." {
		return ".", false, true
	}
	rest, hasPrefix := strings.CutPrefix(pattern, "./")
	if !hasPrefix {
		return "", false, false
	}
	if !strings.Contains(rest, "...") {
		clean := path.Clean(rest)
		if clean == ".." {
			return "", false, false
		}
		if strings.HasPrefix(clean, parentDirPrefix) {
			return "", false, false
		}
		return clean, false, true
	}
	base, hasTree := strings.CutSuffix(rest, "/...")
	if !hasTree {
		return "", false, false
	}
	if strings.Contains(base, "...") {
		return "", false, false
	}
	clean := path.Clean(base)
	if clean == "." {
		return "", false, false
	}
	if clean == ".." {
		return "", false, false
	}
	if strings.HasPrefix(clean, parentDirPrefix) {
		return "", false, false
	}
	return clean, true, true
}

func readScopedDir(absDir string, add func(absDir, name string) error) error {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !isScopedSourceFile(name) {
			continue
		}
		regular, err := isRegularCandidate(filepath.Join(absDir, name), entry)
		if err != nil {
			return err
		}
		if !regular {
			continue
		}
		if err := add(absDir, name); err != nil {
			return err
		}
	}
	return nil
}

func walkScopedTree(absRoot, absDir string, add func(absDir, name string) error) error {
	rootInfo, err := os.Lstat(absDir)
	if err != nil {
		return err
	}
	if !rootInfo.IsDir() {
		return errors.New("scoped tree root is not a real directory")
	}
	topVendor := filepath.Join(absRoot, "vendor")
	return filepath.WalkDir(absDir, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			info, statErr := os.Stat(current)
			if statErr != nil {
				return statErr
			}
			if info.IsDir() {
				return errors.New("scoped tree contains symlinked directory")
			}
		}
		if entry.IsDir() {
			if current == topVendor {
				return filepath.SkipDir
			}
			if current != absDir && skipScopedWalkDir(entry.Name()) {
				return filepath.SkipDir
			}
			if current != absRoot {
				nested, modErr := hasNestedGoMod(current)
				if modErr != nil {
					return modErr
				}
				if nested {
					return filepath.SkipDir
				}
			}
			return nil
		}
		name := entry.Name()
		if !isScopedSourceFile(name) {
			return nil
		}
		regular, regErr := isRegularCandidate(current, entry)
		if regErr != nil {
			return regErr
		}
		if !regular {
			return nil
		}
		return add(filepath.Dir(current), name)
	})
}

func skipScopedWalkDir(name string) bool {
	if name == "testdata" {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	return strings.HasPrefix(name, "_")
}

func hasNestedGoMod(dir string) (bool, error) {
	info, err := os.Stat(filepath.Join(dir, "go.mod"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return !info.IsDir(), nil
}

// isScopedSourceFile restricts candidates to Go files because goList records
// only GoFiles, CgoFiles, TestGoFiles, and XTestGoFiles in seen and
// unclaimedPackages.
func isScopedSourceFile(name string) bool {
	return strings.HasSuffix(name, ".go")
}

func isRegularCandidate(absPath string, entry fs.DirEntry) (bool, error) {
	if entry.Type().IsRegular() {
		return true, nil
	}
	if entry.Type()&fs.ModeSymlink == 0 {
		return false, nil
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

func hasToolTagOverrideEnv() bool {
	if os.Getenv("GOEXPERIMENT") != "" {
		return true
	}
	if os.Getenv("GOAMD64") != "" {
		return true
	}
	return os.Getenv("GOARM64") != ""
}

// flavorCanSelectAny reports whether flavor could select at least one unclaimed
// candidate source file under Go's filename-suffix and build-constraint rules.
// Any match error, tool-tag override environment variable, or dotted constraint
// tag (such as go1.N, amd64.v1, arm64.v8.0, or goexperiment.*) is treated as
// selectable so host/target toolchain differences never cause a false skip.
func flavorCanSelectAny(flavor Flavor, effectiveTags []string, unclaimed []scopedCandidate) bool {
	if len(unclaimed) == 0 {
		return false
	}
	if hasToolTagOverrideEnv() {
		return true
	}
	goos := flavor.GOOS
	if goos == "" {
		goos = os.Getenv("GOOS")
	}
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := flavor.GOARCH
	if goarch == "" {
		goarch = os.Getenv("GOARCH")
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	ctxt := build.Default
	ctxt.GOOS = goos
	ctxt.GOARCH = goarch
	ctxt.BuildTags = effectiveTags
	ctxt.UseAllFiles = false

	for _, candidate := range unclaimed {
		ctxt.CgoEnabled = true
		match, err := ctxt.MatchFile(candidate.absDir, candidate.name)
		// refuse-by-default: guards selectScopedFlavors -- an unreadable or malformed file cannot be proven unselected, so the flavor stays queried
		if err != nil {
			return true
		}
		if match {
			return true
		}
		ctxt.CgoEnabled = false
		match, err = ctxt.MatchFile(candidate.absDir, candidate.name)
		// refuse-by-default: guards selectScopedFlavors -- an unreadable or malformed file cannot be proven unselected, so the flavor stays queried
		if err != nil {
			return true
		}
		if match {
			return true
		}
		dotted, err := candidateHasDottedConstraint(candidate)
		// refuse-by-default: guards selectScopedFlavors -- an unparseable build header cannot be proven free of cross-toolchain tags, so the flavor stays queried
		if err != nil {
			return true
		}
		if dotted {
			return true
		}
	}
	return false
}

// candidateHasDottedConstraint reports whether candidate carries any //go:build
// or // +build tag containing a dot (release tags like go1.N, microarchitecture
// tags like amd64.v1 / arm64.v8.0 / riscv64.rva20u64, or goexperiment.*).
// build.Default holds only the host toolchain's ReleaseTags and ToolTags, so
// files carrying dotted tags are kept conservatively rather than pruned.
func candidateHasDottedConstraint(candidate scopedCandidate) (bool, error) {
	filePath := filepath.Join(candidate.absDir, candidate.name)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, nil, parser.PackageClauseOnly|parser.ParseComments)
	if err != nil {
		return false, err
	}
	for _, group := range file.Comments {
		if group.End() >= file.Package {
			continue
		}
		for _, comment := range group.List {
			text := comment.Text
			isConstraint := constraint.IsGoBuild(text) || constraint.IsPlusBuild(text)
			if !isConstraint {
				continue
			}
			expr, parseErr := constraint.Parse(text)
			if parseErr != nil {
				return false, parseErr
			}
			for _, tag := range expressionTags(expr) {
				if strings.Contains(tag, ".") {
					return true, nil
				}
			}
		}
	}
	return false, nil
}
