// Design: docs/contributing/navigating-the-code.md -- per-path documentation coverage and baseline reader
// Related: subsystem_readme.go -- subsystem README.md discovery and parser
//
// covering_pages.go resolves the covering documentation pages and required
// reading set for any repository-relative path, and reads the shrink-only
// coverage baseline ai/doc-coverage-baseline.txt.
package docindex

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
)

const docGoFilename = "doc.go"

// PathCoverage describes the documentation coverage and required reading set
// for a single repository-relative path.
type PathCoverage struct {
	Path             string                   `json:"path"`
	SubsystemDir     string                   `json:"subsystem-dir,omitempty"`
	SubsystemReadme  string                   `json:"subsystem-readme,omitempty"`
	PrimaryDesignDoc string                   `json:"primary-design-doc,omitempty"`
	DeclaredPages    []string                 `json:"declared-pages,omitempty"`
	AnchorPages      []string                 `json:"anchor-pages,omitempty"`
	RequiredPages    []string                 `json:"required-pages,omitempty"`
	Covered          bool                     `json:"covered"`
	Class            string                   `json:"class"`
	ReadmeProblems   []SubsystemReadmeProblem `json:"readme-problems,omitempty"`
}

// CoveringPages computes the documentation coverage and required reading set
// for relPath under root, loading source anchors from AnchoredDocumentsByPath.
func CoveringPages(root, relPath string) (PathCoverage, error) {
	anchored, err := AnchoredDocumentsByPath(root)
	if err != nil {
		return PathCoverage{}, err
	}
	return CoveringPagesWithIndex(root, relPath, anchored)
}

// CoveringPagesWithIndex computes PathCoverage for relPath using a precomputed
// AnchoredDocumentsByPath map so batch callers scan markdown anchors once.
func CoveringPagesWithIndex(root, relPath string, anchored map[string][]string) (PathCoverage, error) {
	return CoveringPagesWithCache(root, relPath, anchored, nil)
}

// CoveringPagesWithCache computes PathCoverage using a precomputed anchor map
// and an optional cache of parsed SubsystemReadme values keyed by readme path.
func CoveringPagesWithCache(
	root, relPath string,
	anchored map[string][]string,
	readmes map[string]SubsystemReadme,
) (PathCoverage, error) {
	rel, ok := cleanRepoRel(relPath)
	if !ok {
		return PathCoverage{}, fmt.Errorf("path %q leaves repository root", relPath)
	}

	cov := PathCoverage{Path: rel}

	readmeRel, subDir, found := FindSubsystemReadme(root, rel)
	cov.SubsystemDir = subDir
	if found {
		cov.SubsystemReadme = readmeRel
		parsed, err := loadCachedReadme(root, readmeRel, readmes)
		if err != nil {
			return PathCoverage{}, err
		}
		cov.ReadmeProblems = parsed.Problems
		if parsed.PrimaryDesignDoc != "" {
			cov.PrimaryDesignDoc = parsed.PrimaryDesignDoc
		}
	}

	abs := filepath.Join(root, filepath.FromSlash(rel))
	info, statErr := os.Stat(abs)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return PathCoverage{}, fmt.Errorf("inspecting %s: %w", rel, statErr)
	}

	// Generated .go files owe no reads (writeGenerated already refuses edits).
	if exists && !info.IsDir() && strings.HasSuffix(rel, goExt) {
		gen, err := isGeneratedGoFile(abs, rel)
		if err != nil {
			return PathCoverage{}, err
		}
		if gen {
			cov.Covered = true
			cov.Class = CoverageClassCovered
			return cov, nil
		}
	}

	var declared []string
	var anchorDir string
	useAnchorsAsRequired := false

	switch {
	case !exists:
		anc := nearestExistingAncestorDir(root, rel)
		if anc != "" {
			var err error
			declared, err = packageProductionDesignPages(root, anc)
			if err != nil {
				return PathCoverage{}, err
			}
			anchorDir = anc
		}
		cov.AnchorPages = directAnchorPages(root, rel, anchorDir, anchored, true)
		// A path not on disk that carries a governed file extension is a file
		// a Write is creating, so an anchor naming its own path or its own
		// directory covers it as it will cover the file once written; the
		// nearest existing ancestor directory's anchors still count, as they
		// did. A governed non-Go file owes the anchor pages it is covered by,
		// as an existing one does.
		if strings.HasSuffix(rel, goExt) || isAnchoredNonGoExt(rel) {
			own := directAnchorPages(root, rel, path.Dir(rel), anchored, false)
			pages := slices.Concat(own, cov.AnchorPages)
			slices.Sort(pages)
			cov.AnchorPages = slices.Compact(pages)
			useAnchorsAsRequired = isAnchoredNonGoExt(rel) && len(own) > 0
		}
	case info.IsDir():
		var err error
		declared, err = packageProductionDesignPages(root, rel)
		if err != nil {
			return PathCoverage{}, err
		}
		cov.AnchorPages = directAnchorPages(root, rel, rel, anchored, true)
	case strings.HasSuffix(rel, testGoSuffix):
		var err error
		declared, err = testFileDesignPages(root, rel)
		if err != nil {
			return PathCoverage{}, err
		}
		cov.AnchorPages = directAnchorPages(root, rel, path.Dir(rel), anchored, false)
	case path.Base(rel) == docGoFilename:
		var err error
		declared, err = docGoDesignPages(root, rel)
		if err != nil {
			return PathCoverage{}, err
		}
		cov.AnchorPages = directAnchorPages(root, rel, path.Dir(rel), anchored, false)
	case strings.HasSuffix(rel, goExt):
		var err error
		declared, err = existingFileDesignPages(root, rel)
		if err != nil {
			return PathCoverage{}, err
		}
		cov.AnchorPages = directAnchorPages(root, rel, path.Dir(rel), anchored, false)
	case isAnchoredNonGoExt(rel):
		if strings.HasSuffix(rel, ".templ") {
			var err error
			declared, err = existingFileDesignPages(root, rel)
			if err != nil {
				return PathCoverage{}, err
			}
		}
		cov.AnchorPages = directAnchorPages(root, rel, path.Dir(rel), anchored, false)
		if len(declared) == 0 {
			if len(cov.AnchorPages) > 0 {
				useAnchorsAsRequired = true
			} else {
				var err error
				declared, err = nearestEnclosingPackageDesignPages(root, path.Dir(rel))
				if err != nil {
					return PathCoverage{}, err
				}
			}
		}
	default:
		cov.AnchorPages = directAnchorPages(root, rel, path.Dir(rel), anchored, false)
	}

	cov.DeclaredPages = declared
	cov.RequiredPages = BuildRequiredPages(cov.SubsystemReadme, cov.PrimaryDesignDoc, cov.DeclaredPages, cov.AnchorPages, useAnchorsAsRequired)
	cov.Covered, cov.Class = ClassifyPathCoverage(rel, cov)
	return cov, nil
}

// BaselineEntries reads ai/doc-coverage-baseline.txt under root, ignoring
// blank lines and `#` comments. The boolean is true when the file exists and
// holds at least one entry (used by hooks as the global warn-vs-block switch).
func BaselineEntries(root string) ([]string, bool, error) {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(CoverageBaselineRel))) //nolint:gosec // constant baseline path under checkout root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("reading %s: %w", CoverageBaselineRel, err)
	}
	entries := ParseBaselineText(string(raw))
	return entries, len(entries) > 0, nil
}

// ParseBaselineText parses the non-comment, non-blank entries of a coverage
// baseline file into a sorted, deduplicated slice.
func ParseBaselineText(text string) []string {
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		seen[trimmed] = true
	}
	out := make([]string, 0, len(seen))
	for entry := range seen {
		out = append(out, entry)
	}
	slices.Sort(out)
	return out
}

func loadCachedReadme(root, readmeRel string, cache map[string]SubsystemReadme) (SubsystemReadme, error) {
	if cache != nil {
		if cached, ok := cache[readmeRel]; ok {
			return cached, nil
		}
	}
	parsed, err := ParseSubsystemReadme(root, readmeRel)
	if err != nil {
		return SubsystemReadme{}, err
	}
	if cache != nil {
		cache[readmeRel] = parsed
	}
	return parsed, nil
}

// BuildRequiredPages deduplicates required documentation pages in reading
// order: subsystem README, primary design doc, declared // Design: pages, and
// optionally anchor pages.
func BuildRequiredPages(readme, primary string, declared, anchors []string, includeAnchors bool) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(page string) {
		if page == "" {
			return
		}
		if seen[page] {
			return
		}
		seen[page] = true
		out = append(out, page)
	}
	add(readme)
	add(primary)
	for _, p := range declared {
		add(p)
	}
	if includeAnchors {
		for _, p := range anchors {
			add(p)
		}
	}
	return out
}

// ClassifyPathCoverage computes whether rel is covered and its coverage class
// from cov's subsystem README status, DeclaredPages, and AnchorPages.
func ClassifyPathCoverage(rel string, cov PathCoverage) (covered bool, class string) {
	exemptGo := isExemptGoFilename(path.Base(rel))
	links := make([]string, 0, len(cov.DeclaredPages)+len(cov.AnchorPages))
	links = append(links, cov.DeclaredPages...)
	links = append(links, cov.AnchorPages...)
	hasLink := len(links) > 0

	hasValidSubsystem := SubsystemIndexValid(cov)

	if !hasLink {
		if exemptGo {
			if hasValidSubsystem {
				return true, CoverageClassCovered
			}
			return false, CoverageClassMissingReadme
		}
		return false, CoverageClassHardUncovered
	}

	onlyCoreDesign := true
	hasDedicatedDoc := false
	for _, page := range links {
		if page != CoreDesignCatchAll {
			onlyCoreDesign = false
		}
		if strings.HasPrefix(page, "docs/") && page != CoreDesignCatchAll {
			hasDedicatedDoc = true
		}
	}

	if onlyCoreDesign {
		if cov.SubsystemDir != "" && hasValidSubsystem {
			return true, CoverageClassCoreDesignOnly
		}
		return false, CoverageClassCoreDesignOnly
	}

	if !hasDedicatedDoc {
		if hasValidSubsystem {
			return true, CoverageClassNominal
		}
		return false, CoverageClassNominal
	}

	if hasValidSubsystem {
		return true, CoverageClassCovered
	}
	return false, CoverageClassMissingReadme
}

// SubsystemIndexValid reports whether cov's path has the subsystem index it
// owes. A path outside every required subsystem directory owes none; one inside
// owes a README.md naming a dedicated primary design doc, with no problems.
// ClassifyPathCoverage and the edit gate's refusal text both judge by it, so
// the refusal blames a missing index only where the verdict did.
func SubsystemIndexValid(cov PathCoverage) bool {
	if cov.SubsystemDir == "" {
		return true
	}
	return cov.SubsystemReadme != "" && cov.PrimaryDesignDoc != "" && len(cov.ReadmeProblems) == 0
}

func directAnchorPages(root, rel, dir string, anchored map[string][]string, isDir bool) []string {
	if len(anchored) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	addKey := func(key string) {
		if key == "" {
			return
		}
		if key == "." {
			return
		}
		for _, doc := range anchored[key] {
			if !seen[doc] && regularFileExists(root, doc) {
				seen[doc] = true
			}
		}
	}
	if isDir {
		addKey(dir)
		addKey(dir + "/")
	} else {
		addKey(rel)
		if dir != "" && dir != "." {
			addKey(dir)
			addKey(dir + "/")
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return sortedKeys(seen)
}

func existingFileDesignPages(root, rel string) ([]string, error) {
	file, err := os.Open(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // validated repo-relative path under root
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", rel, err)
	}
	defer file.Close() //nolint:errcheck // read-only header scan

	links, err := docconsistency.ReadDesignHeader(file)
	if err != nil {
		return nil, fmt.Errorf("reading design header of %s: %w", rel, err)
	}
	seen := make(map[string]bool, len(links))
	for _, link := range links {
		cleaned, ok := cleanRepoRel(link.Page)
		if !ok {
			continue
		}
		if regularFileExists(root, cleaned) {
			seen[cleaned] = true
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	return sortedKeys(seen), nil
}

func docGoDesignPages(root, rel string) ([]string, error) {
	seen := make(map[string]bool)
	own, err := existingFileDesignPages(root, rel)
	if err != nil {
		return nil, err
	}
	for _, p := range own {
		seen[p] = true
	}
	pkgPages, err := packageProductionDesignPages(root, path.Dir(rel))
	if err != nil {
		return nil, err
	}
	for _, p := range pkgPages {
		seen[p] = true
	}
	if len(seen) == 0 {
		return nil, nil
	}
	return sortedKeys(seen), nil
}

func testFileDesignPages(root, rel string) ([]string, error) {
	seen := make(map[string]bool)
	own, err := existingFileDesignPages(root, rel)
	if err != nil {
		return nil, err
	}
	for _, p := range own {
		seen[p] = true
	}

	stemRel := strings.TrimSuffix(rel, testGoSuffix) + goExt
	if regularFileExists(root, stemRel) {
		stemPages, err := existingFileDesignPages(root, stemRel)
		if err != nil {
			return nil, err
		}
		if len(stemPages) > 0 {
			for _, p := range stemPages {
				seen[p] = true
			}
			return sortedKeys(seen), nil
		}
	}

	pkgPages, err := packageProductionDesignPages(root, path.Dir(rel))
	if err != nil {
		return nil, err
	}
	for _, p := range pkgPages {
		seen[p] = true
	}
	if len(seen) == 0 {
		return nil, nil
	}
	return sortedKeys(seen), nil
}

func packageProductionDesignPages(root, relDir string) ([]string, error) {
	if relDir == "" {
		return nil, nil
	}
	if relDir == "." {
		return nil, nil
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(relDir)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading package directory %s: %w", relDir, err)
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, goExt) {
			continue
		}
		if strings.HasSuffix(name, testGoSuffix) {
			continue
		}
		if name == docGoFilename {
			continue
		}
		childRel := relDir + "/" + name
		gen, err := isGeneratedGoFile(filepath.Join(root, filepath.FromSlash(childRel)), childRel)
		if err != nil {
			return nil, err
		}
		if gen {
			continue
		}
		pages, err := existingFileDesignPages(root, childRel)
		if err != nil {
			return nil, err
		}
		for _, p := range pages {
			seen[p] = true
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	return sortedKeys(seen), nil
}

func nearestEnclosingPackageDesignPages(root, startDir string) ([]string, error) {
	for cur := startDir; cur != "" && cur != "." && cur != "/"; cur = path.Dir(cur) {
		pages, err := packageProductionDesignPages(root, cur)
		if err != nil {
			return nil, err
		}
		if len(pages) > 0 {
			return pages, nil
		}
		if isRequiredSubsystemDir(cur) {
			break
		}
	}
	return nil, nil
}

func nearestExistingAncestorDir(root, rel string) string {
	for cur := path.Dir(rel); cur != "" && cur != "." && cur != "/"; cur = path.Dir(cur) {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(cur)))
		if err == nil && info.IsDir() {
			return cur
		}
	}
	return ""
}

func isGeneratedGoFile(abs, rel string) (bool, error) {
	if strings.HasSuffix(rel, genGoSuffix) {
		return true, nil
	}
	file, err := os.Open(abs) //nolint:gosec // validated repo path under root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("opening %s: %w", rel, err)
	}
	defer file.Close() //nolint:errcheck // read-only first-line check

	reader := bufio.NewReader(file)
	firstLine, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("reading first line of %s: %w", rel, err)
	}
	return strings.Contains(firstLine, codeGeneratedMarker), nil
}

func isExemptGoFilename(name string) bool {
	switch name {
	case "register.go", "embed.go", docGoFilename, "all.go":
		return true
	}
	return strings.HasSuffix(name, genGoSuffix)
}

func isAnchoredNonGoExt(rel string) bool {
	switch path.Ext(rel) {
	case ".yang", ".ci", ".et", ".wb", ".sh", ".templ":
		return true
	}
	return false
}
