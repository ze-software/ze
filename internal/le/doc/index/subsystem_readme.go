// Design: docs/contributing/navigating-the-code.md -- subsystem README.md index and path coverage model
// Related: docstocode.go -- Go // Design: header walker and SkipsDir source population
// Related: codetodocs.go -- doc source-anchor reverse index (AnchoredDocumentsByPath)
// Related: covering_pages.go -- per-path coverage resolution and baseline reader
//
// subsystem_readme.go owns the shared subsystem README.md discovery, parser,
// and path-to-subsystem lookup consumed by doc/coverage, doc/wiring,
// hookruntime, spec/design, arch/doctorcoverage, and arch/errorinventory.
package docindex

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// CoreDesignCatchAll is the cross-cutting catch-all document that never
	// satisfies a subsystem's dedicated primary design document requirement.
	CoreDesignCatchAll = "docs/architecture/core-design.md"

	// CoverageBaselineRel is the checkout-relative path of the shrink-only
	// documentation coverage baseline.
	CoverageBaselineRel = "ai/doc-coverage-baseline.txt"

	// CoverageClassCovered marks a path with full subsystem README.md,
	// dedicated primary design doc, and valid doc coverage.
	CoverageClassCovered = "covered"
	// CoverageClassNominal marks a path linked only to ai/ or standards/rfc/short/
	// pages rather than a dedicated docs/ architecture page.
	CoverageClassNominal = "nominal"
	// CoverageClassCoreDesignOnly marks a path linked only to catch-all
	// docs/architecture/core-design.md.
	CoverageClassCoreDesignOnly = "core-design-only"
	// CoverageClassHardUncovered marks a path with no valid // Design: header
	// and no exact-path or own-directory source anchor.
	CoverageClassHardUncovered = "hard-uncovered"
	// CoverageClassMissingReadme marks a path whose enclosing required
	// subsystem directory lacks a valid README.md or dedicated primary doc.
	CoverageClassMissingReadme = "missing-readme"

	// NoSubsystem is returned by SubsystemOf when a path is invalid, leaves
	// the repository root, or sits at the repository root outside any
	// directory.
	NoSubsystem = "(no subsystem)"

	docsArchitecturePrefix = "docs/architecture/"
	dirInternal            = "internal"
	dirComponent           = "component"
	dirPlugins             = "plugins"
	dirCore                = "core"
	subsystemReadmeName    = "README.md"
	headingPrimaryDesign   = "## Primary design document (read first)"
	headingReadBeforeEdit  = "## What to read before editing"
	headingPackagesHere    = "## Packages here"
	markdownExt            = ".md"
	goExt                  = ".go"
	testGoSuffix           = "_test.go"
	genGoSuffix            = "_gen.go"
	codeGeneratedMarker    = "Code generated"
	externalHTTP           = "http://"
	externalHTTPS          = "https://"
	externalMailto         = "mailto:"
)

// MajorCoreSubsystems are the major subsystems under internal/core/ that each
// carry their own README.md in addition to the internal/core/README.md fallback
// covering leaf helper packages.
// enumeration: exempt (policy: the directories under internal/core that owe a README of their own, not plugins)
var MajorCoreSubsystems = []string{"bgp", "rib", "statestore", "dnsserver", "smart"}

var (
	subsystemParentRoots = [...]string{
		"internal/component",
		"internal/plugins",
		"internal/component/bgp/plugins",
		"cmd",
		"pkg",
	}
	// internalParentExclusions lists immediate children of internal/ that act
	// as parent containers or have dedicated handling (internal/core) rather
	// than being discovered as generic top-level internal/* code trees.
	internalParentExclusions = map[string]bool{
		dirComponent: true,
		dirPlugins:   true,
		dirCore:      true,
	}
	// standaloneRequiredDirs lists fixed code, test, deployment, and example
	// roots that owe a local README.md whenever present on disk.
	standaloneRequiredDirs = [...]string{
		"internal/core",
		"deploy",
		"test",
		"examples/plugin",
	}
	repoPathPrefixes = [...]string{
		"docs/", "ai/", "standards/", "features/", "plan/", "internal/", "cmd/", "pkg/", "test/", "deploy/", "examples/",
	}
	readmeLinkRe = regexp.MustCompile(`\]\(([^)]+)\)`)
	tableSepRe   = regexp.MustCompile(`^:?-+:?$`)
)

// SubsystemReadmeProblem is one structural or link violation found while
// parsing a subsystem README.md.
type SubsystemReadmeProblem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// SubsystemReadme is the parsed representation of a subsystem's local
// README.md index.
type SubsystemReadme struct {
	Path              string                   `json:"path"`
	SubsystemDir      string                   `json:"subsystem-dir"`
	Title             string                   `json:"title"`
	Summary           string                   `json:"summary"`
	PrimaryDesignDoc  string                   `json:"primary-design-doc,omitempty"`
	PrimaryIsCatchAll bool                     `json:"primary-is-catch-all,omitempty"`
	ReadBeforeEditing []string                 `json:"read-before-editing,omitempty"`
	PackagesSection   bool                     `json:"packages-section"`
	Problems          []SubsystemReadmeProblem `json:"problems,omitempty"`
}

// Valid reports whether the subsystem README.md parsed with zero problems and
// declared a valid dedicated primary design document under docs/architecture/.
func (r SubsystemReadme) Valid() bool {
	if len(r.Problems) > 0 {
		return false
	}
	return r.PrimaryDesignDoc != ""
}

// RequiredSubsystemDirs derives every code-tree directory under root that owes
// a local README.md: immediate child directories under internal/component/,
// internal/plugins/, internal/component/bgp/plugins/, cmd/, and pkg/; every
// other immediate child directory under internal/ (excluding component,
// plugins, core, and skipped directories); internal/core and each existing
// major subsystem under internal/core/; and the operational/test/example trees
// deploy, test, and examples/plugin when present on disk.
func RequiredSubsystemDirs(root string) ([]string, error) {
	seen := make(map[string]bool)
	for _, parent := range subsystemParentRoots {
		base := filepath.Join(root, filepath.FromSlash(parent))
		entries, err := os.ReadDir(base)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("reading subsystem parent %s: %w", parent, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			rel := parent + "/" + entry.Name()
			if SkipsDir(rel) {
				continue
			}
			seen[rel] = true
		}
	}

	internalEntries, err := os.ReadDir(filepath.Join(root, dirInternal))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("reading subsystem parent %s: %w", dirInternal, err)
		}
	}
	for _, entry := range internalEntries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if internalParentExclusions[name] {
			continue
		}
		rel := dirInternal + "/" + name
		if SkipsDir(rel) {
			continue
		}
		seen[rel] = true
	}

	for _, rel := range standaloneRequiredDirs {
		info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("inspecting %s: %w", rel, statErr)
		}
		if info.IsDir() {
			seen[rel] = true
		}
	}

	for _, major := range MajorCoreSubsystems {
		rel := "internal/core/" + major
		info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("inspecting %s: %w", rel, statErr)
		}
		if info.IsDir() {
			seen[rel] = true
		}
	}

	out := make([]string, 0, len(seen))
	for dir := range seen {
		out = append(out, dir)
	}
	slices.Sort(out)
	return out, nil
}

// FindSubsystemReadme walks up from relPath to the nearest enclosing required
// subsystem directory and reports its expected README.md path, the subsystem
// directory, and whether README.md exists on disk. When relPath lies under a
// required subsystem directory whose README.md is absent, subsystemDir and
// readmePath are still returned with found == false.
func FindSubsystemReadme(root, relPath string) (readmePath, subsystemDir string, found bool) {
	rel, ok := cleanRepoRel(relPath)
	if !ok {
		return "", "", false
	}

	cur := rel
	if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
		if !info.IsDir() {
			cur = path.Dir(rel)
		}
	} else {
		if !isRequiredSubsystemDir(rel) {
			cur = path.Dir(rel)
		} else if path.Ext(path.Base(rel)) != "" {
			cur = path.Dir(rel)
		}
	}

	for cur != "." && cur != "/" {
		if isRequiredSubsystemDir(cur) {
			readme := cur + "/" + subsystemReadmeName
			return readme, cur, regularFileExists(root, readme)
		}
		next := path.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return "", "", false
}

// SubsystemOf resolves relPath under root to its enclosing required subsystem
// directory. When relPath sits outside every required subsystem directory, it
// falls back to the top-level directory segment of relPath, or NoSubsystem for
// root-level files and invalid or root-escaping paths.
func SubsystemOf(root, relPath string) string {
	rel, ok := cleanRepoRel(relPath)
	if !ok {
		return NoSubsystem
	}
	if _, subDir, _ := FindSubsystemReadme(root, rel); subDir != "" {
		return subDir
	}
	dir := path.Dir(rel)
	if dir == "." {
		return NoSubsystem
	}
	if dir == "/" {
		return NoSubsystem
	}
	top, _, _ := strings.Cut(rel, "/")
	if top == "" {
		return NoSubsystem
	}
	return top
}

// isRequiredSubsystemDir reports whether dir is one of the required code-tree
// directories that owes a local README.md. It stays in exact sync with
// RequiredSubsystemDirs across 1-part (deploy, test), 2-part (cmd/*, pkg/*,
// non-parent internal/*, internal/core, examples/plugin), 3-part
// (internal/component/*, internal/plugins/*, internal/core/<major>), and
// 5-part (internal/component/bgp/plugins/*) paths.
func isRequiredSubsystemDir(dir string) bool {
	if SkipsDir(dir) {
		return false
	}
	if slices.Contains(standaloneRequiredDirs[:], dir) {
		return true
	}
	parts := strings.Split(dir, "/")
	switch len(parts) {
	case 2:
		if parts[1] == "" {
			return false
		}
		switch parts[0] {
		case "cmd", "pkg":
			return true
		case dirInternal:
			return !internalParentExclusions[parts[1]]
		}
	case 3:
		if parts[0] != dirInternal {
			return false
		}
		switch parts[1] {
		case dirComponent, dirPlugins:
			return parts[2] != ""
		case dirCore:
			return slices.Contains(MajorCoreSubsystems, parts[2])
		}
	case 5:
		if parts[0] != dirInternal {
			return false
		}
		if parts[1] != dirComponent {
			return false
		}
		if parts[2] != "bgp" {
			return false
		}
		if parts[3] != dirPlugins {
			return false
		}
		return parts[4] != ""
	}
	return false
}

type readmeSectionLine struct {
	line int
	text string
}

// ParseSubsystemReadme reads and validates a subsystem README.md at readmeRel
// relative to root. Operational errors (invalid path, symlink escape, non-regular
// or unreadable file) return an error; structural and link defects are recorded
// in SubsystemReadme.Problems.
func ParseSubsystemReadme(root, readmeRel string) (SubsystemReadme, error) {
	cleanRel, ok := cleanRepoRel(readmeRel)
	if !ok {
		return SubsystemReadme{}, fmt.Errorf("subsystem README path %q leaves repository root", readmeRel)
	}
	absPath := filepath.Join(root, filepath.FromSlash(cleanRel))
	info, err := os.Stat(absPath)
	if err != nil {
		return SubsystemReadme{}, fmt.Errorf("reading %s: %w", cleanRel, err)
	}
	if !info.Mode().IsRegular() {
		return SubsystemReadme{}, fmt.Errorf("subsystem README path %s is not a regular file", cleanRel)
	}
	resolvedPath, contained := resolveWithinRoot(root, cleanRel)
	if !contained {
		return SubsystemReadme{}, fmt.Errorf("subsystem README path %s escapes repository root via symlink", cleanRel)
	}
	raw, err := os.ReadFile(resolvedPath) //nolint:gosec // validated symlink-contained regular file under root
	if err != nil {
		return SubsystemReadme{}, fmt.Errorf("reading %s: %w", cleanRel, err)
	}

	readmeDir := path.Dir(cleanRel)
	parsed := SubsystemReadme{
		Path:         cleanRel,
		SubsystemDir: readmeDir,
	}

	var (
		titleLine         int
		summaryLines      []string
		seenFirstH2       bool
		currentSection    string
		primaryLine       int
		readBeforeLine    int
		packagesLine      int
		primaryLines      []readmeSectionLine
		readBeforeLines   []readmeSectionLine
		packagesBodyLines []readmeSectionLine
		allBodyLines      []readmeSectionLine
	)

	var fence readmeFence
	for idx, rawLine := range strings.Split(string(raw), "\n") {
		lineNo := idx + 1
		line := strings.TrimRight(rawLine, "\r")
		if fence.step(line) {
			continue
		}
		if fence.active() {
			continue
		}
		trimmed := strings.TrimSpace(line)
		allBodyLines = append(allBodyLines, readmeSectionLine{line: lineNo, text: line})

		if strings.HasPrefix(trimmed, "# ") && !seenFirstH2 && parsed.Title == "" {
			parsed.Title = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			titleLine = lineNo
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			seenFirstH2 = true
			currentSection = trimmed
			switch trimmed {
			case headingPrimaryDesign:
				if primaryLine == 0 {
					primaryLine = lineNo
				}
			case headingReadBeforeEdit:
				if readBeforeLine == 0 {
					readBeforeLine = lineNo
				}
			case headingPackagesHere:
				if packagesLine == 0 {
					packagesLine = lineNo
				}
			}
			continue
		}
		if !seenFirstH2 {
			if parsed.Title != "" && trimmed != "" && !isHTMLCommentLine(trimmed) {
				summaryLines = append(summaryLines, trimmed)
			}
			continue
		}
		switch currentSection {
		case headingPrimaryDesign:
			primaryLines = append(primaryLines, readmeSectionLine{line: lineNo, text: line})
		case headingReadBeforeEdit:
			readBeforeLines = append(readBeforeLines, readmeSectionLine{line: lineNo, text: line})
		case headingPackagesHere:
			packagesBodyLines = append(packagesBodyLines, readmeSectionLine{line: lineNo, text: line})
		}
	}

	parsed.Summary = strings.Join(summaryLines, " ")
	if parsed.Title == "" {
		parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
			Line:    1,
			Message: "missing # <Subsystem> heading",
		})
	}
	if parsed.Summary == "" {
		line := titleLine
		if line == 0 {
			line = 1
		}
		parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
			Line:    line,
			Message: "missing non-empty summary under # heading",
		})
	}

	reportedLinks := make(map[string]bool)
	markReported := func(line int, target string) {
		var tb textbuf.Buffer
		reportedLinks[tb.Int(int64(line)).Byte(':').Str(target).String()] = true
	}
	wasReported := func(line int, target string) bool {
		var tb textbuf.Buffer
		return reportedLinks[tb.Int(int64(line)).Byte(':').Str(target).String()]
	}

	// Validate ## Primary design document (read first).
	if primaryLine == 0 {
		parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
			Line:    1,
			Message: "missing required section " + headingPrimaryDesign,
		})
	} else {
		type candidate struct {
			line     int
			raw      string
			resolved string
			escapes  bool
		}
		var candidates []candidate
		seenCand := make(map[string]bool)
		for _, sl := range primaryLines {
			for _, tok := range extractPathTokens(sl.text) {
				if !strings.HasSuffix(tok.cleaned, markdownExt) {
					continue
				}
				resolved, escapes := resolveReadmeTarget(root, readmeDir, tok.cleaned, tok.isMarkdownLink)
				key := resolved
				if escapes {
					key = tok.raw
				}
				if seenCand[key] {
					continue
				}
				seenCand[key] = true
				candidates = append(candidates, candidate{
					line:     sl.line,
					raw:      tok.raw,
					resolved: resolved,
					escapes:  escapes,
				})
			}
		}

		switch len(candidates) {
		case 0:
			parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
				Line:    primaryLine,
				Message: headingPrimaryDesign + " must name one primary design document under " + docsArchitecturePrefix,
			})
		case 1:
			cand := candidates[0]
			switch {
			case cand.escapes:
				parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
					Line:    cand.line,
					Message: "primary design document " + cand.raw + " leaves the repository root",
				})
				markReported(cand.line, cand.raw)
			case cand.resolved == CoreDesignCatchAll:
				parsed.PrimaryIsCatchAll = true
				parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
					Line:    cand.line,
					Message: "primary design document must not be catch-all " + CoreDesignCatchAll,
				})
			case !strings.HasPrefix(cand.resolved, docsArchitecturePrefix):
				parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
					Line:    cand.line,
					Message: "primary design document " + cand.resolved + " must live under " + docsArchitecturePrefix,
				})
			case !regularFileExists(root, cand.resolved):
				parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
					Line:    cand.line,
					Message: "primary design document " + cand.resolved + " does not exist on disk",
				})
				markReported(cand.line, cand.raw)
			default:
				parsed.PrimaryDesignDoc = cand.resolved
			}
		default:
			parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
				Line: primaryLine,
				Message: headingPrimaryDesign + " must name exactly one primary design document, found " +
					strconv.Itoa(len(candidates)),
			})
		}
	}

	// Validate ## What to read before editing.
	if readBeforeLine == 0 {
		parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
			Line:    1,
			Message: "missing required section " + headingReadBeforeEdit,
		})
	} else {
		tableCount := 0
		docCol := -1
		seenRead := make(map[string]bool)
		for _, sl := range readBeforeLines {
			trimmed := strings.TrimSpace(sl.text)
			if !strings.HasPrefix(trimmed, "|") {
				continue
			}
			tableCount++
			cells := splitMarkdownTableCells(trimmed)
			if tableCount == 1 {
				for idx, cell := range cells {
					if strings.EqualFold(cell, "document") {
						docCol = idx
						break
					}
				}
				if docCol < 0 {
					parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
						Line:    sl.line,
						Message: headingReadBeforeEdit + " table must include a Document column",
					})
				}
				continue
			}
			if tableCount == 2 {
				if isTableSeparatorRow(cells) {
					continue
				}
			}
			if docCol < 0 {
				continue
			}
			if docCol >= len(cells) {
				continue
			}
			docCell := cells[docCol]
			tokens := extractPathTokens(docCell)
			if len(tokens) == 0 {
				if bare := strings.TrimSpace(docCell); looksLikeRepoPath(bare) {
					tokens = []extractedToken{{raw: bare, cleaned: stripFragQuery(bare)}}
				}
			}
			for _, tok := range tokens {
				resolved, escapes := resolveReadmeTarget(root, readmeDir, tok.cleaned, tok.isMarkdownLink)
				if escapes {
					parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
						Line:    sl.line,
						Message: "document " + tok.raw + " in " + headingReadBeforeEdit + " leaves the repository root",
					})
					markReported(sl.line, tok.raw)
					continue
				}
				if !pathExists(root, resolved) {
					parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
						Line:    sl.line,
						Message: "document " + tok.raw + " in " + headingReadBeforeEdit + " does not resolve on disk",
					})
					markReported(sl.line, tok.raw)
					continue
				}
				if !seenRead[resolved] {
					seenRead[resolved] = true
					parsed.ReadBeforeEditing = append(parsed.ReadBeforeEditing, resolved)
				}
			}
		}
		if tableCount == 0 {
			parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
				Line:    readBeforeLine,
				Message: headingReadBeforeEdit + " must include a Document table",
			})
		}
	}

	// Validate ## Packages here.
	if packagesLine == 0 {
		parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
			Line:    1,
			Message: "missing required section " + headingPackagesHere,
		})
	} else {
		hasBody := false
		for _, sl := range packagesBodyLines {
			trimmed := strings.TrimSpace(sl.text)
			if trimmed == "" {
				continue
			}
			if isHTMLCommentLine(trimmed) {
				continue
			}
			hasBody = true
			break
		}
		if hasBody {
			parsed.PackagesSection = true
			subPackages, subErr := listSubsystemGoSubpackages(root, readmeDir)
			if subErr != nil {
				return SubsystemReadme{}, subErr
			}
			if len(subPackages) > 0 {
				tokens := extractPackageSectionTokens(packagesBodyLines)
				if !hasRootPackageEntry(tokens, readmeDir) {
					for _, sub := range subPackages {
						if packageIsMentioned(tokens, readmeDir, sub) {
							continue
						}
						parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
							Line:    packagesLine,
							Message: headingPackagesHere + " does not list sub-package " + sub,
						})
					}
				}
			}
		} else {
			parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
				Line:    packagesLine,
				Message: headingPackagesHere + " must describe the packages in this subsystem",
			})
		}
	}

	// Validate all local markdown links anywhere in the README.md.
	for _, sl := range allBodyLines {
		stripped := stripReadmeInlineCode(sl.text)
		for _, match := range readmeLinkRe.FindAllStringSubmatch(stripped, -1) {
			fields := strings.Fields(strings.TrimSpace(match[1]))
			if len(fields) == 0 {
				continue
			}
			rawTarget := strings.TrimPrefix(strings.TrimSuffix(fields[0], ">"), "<")
			cleaned := stripFragQuery(rawTarget)
			if cleaned == "" {
				continue
			}
			if isExternalLink(cleaned) {
				continue
			}
			if hasLinkPlaceholder(cleaned) {
				continue
			}
			isDir := strings.HasSuffix(cleaned, "/")
			isMD := strings.HasSuffix(cleaned, markdownExt)
			if !isDir && !isMD {
				continue
			}
			if wasReported(sl.line, rawTarget) {
				continue
			}
			resolved, escapes := resolveReadmeTarget(root, readmeDir, cleaned, true)
			if escapes {
				parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
					Line:    sl.line,
					Message: "link " + rawTarget + " leaves the repository root",
				})
				continue
			}
			if !pathExists(root, resolved) {
				parsed.Problems = append(parsed.Problems, SubsystemReadmeProblem{
					Line:    sl.line,
					Message: "link " + rawTarget + " does not resolve on disk",
				})
			}
		}
	}

	return parsed, nil
}

func cleanRepoRel(relPath string) (string, bool) {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return "", false
	}
	slashed := filepath.ToSlash(trimmed)
	if strings.HasPrefix(slashed, "/") {
		return "", false
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." {
		return "", false
	}
	if cleaned == ".." {
		return "", false
	}
	if strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

func resolveWithinRoot(root, rel string) (string, bool) {
	cleaned, ok := cleanRepoRel(rel)
	// refuse-by-default: guards regularFileExists -- invalid paths fail closed as outside the repository root
	if !ok {
		return "", false
	}
	rootAbs, err := filepath.Abs(root)
	// refuse-by-default: guards regularFileExists -- unresolvable root fails closed as uncontained
	if err != nil {
		return "", false
	}
	resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
	// refuse-by-default: guards regularFileExists -- unresolvable root symlink fails closed as uncontained
	if err != nil {
		return "", false
	}
	candidate := filepath.Join(rootAbs, filepath.FromSlash(cleaned))
	resolvedTarget, err := filepath.EvalSymlinks(candidate)
	// refuse-by-default: guards regularFileExists -- missing or broken targets fail closed as uncontained
	if err != nil {
		return "", false
	}
	relToRoot, err := filepath.Rel(resolvedRoot, resolvedTarget)
	// refuse-by-default: guards regularFileExists -- paths without a relative path from root fail closed
	if err != nil {
		return "", false
	}
	if !filepath.IsLocal(relToRoot) {
		return "", false
	}
	if relToRoot == "." {
		return "", false
	}
	return resolvedTarget, true
}

func regularFileExists(root, rel string) bool {
	resolved, ok := resolveWithinRoot(root, rel)
	// refuse-by-default: guards FindSubsystemReadme -- unstatable or root-escaping paths fail closed as absent rather than counting as coverage
	if !ok {
		return false
	}
	info, err := os.Stat(resolved)
	// refuse-by-default: guards FindSubsystemReadme -- unstatable paths fail closed as absent rather than counting as coverage
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

func pathExists(root, rel string) bool {
	resolved, ok := resolveWithinRoot(root, rel)
	// refuse-by-default: guards ParseSubsystemReadme -- unstatable or root-escaping targets fail closed as unresolved links
	if !ok {
		return false
	}
	info, err := os.Stat(resolved)
	// refuse-by-default: guards ParseSubsystemReadme -- unstatable targets fail closed as unresolved links
	if err != nil {
		return false
	}
	if info.IsDir() {
		return true
	}
	return info.Mode().IsRegular()
}

// listSubsystemGoSubpackages returns sorted sub-package paths relative to
// subsystemDir (such as "vpp" or "vpp/sub") that hold at least one non-test
// .go file, skipping ignored directories and nested required subsystem roots.
func listSubsystemGoSubpackages(root, subsystemDir string) ([]string, error) {
	base := filepath.Join(root, filepath.FromSlash(subsystemDir))
	info, err := os.Stat(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("inspecting subsystem directory %s: %w", subsystemDir, err)
	}
	if !info.IsDir() {
		return nil, nil
	}

	hasNonTestGo := make(map[string]bool)
	err = filepath.WalkDir(base, func(abs string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relFromRoot, relErr := filepath.Rel(root, abs)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(relFromRoot)
		if entry.IsDir() {
			if relSlash == subsystemDir {
				return nil
			}
			if SkipsDir(relSlash) {
				return filepath.SkipDir
			}
			if isRequiredSubsystemDir(relSlash) {
				return filepath.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if !strings.HasSuffix(name, goExt) {
			return nil
		}
		if strings.HasSuffix(name, testGoSuffix) {
			return nil
		}
		dirRel := path.Dir(relSlash)
		if dirRel == subsystemDir {
			return nil
		}
		subRel := strings.TrimPrefix(dirRel, subsystemDir+"/")
		hasNonTestGo[subRel] = true
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walking sub-packages of %s: %w", subsystemDir, err)
	}
	if len(hasNonTestGo) == 0 {
		return nil, nil
	}
	return sortedKeys(hasNonTestGo), nil
}

func extractPackageSectionTokens(lines []readmeSectionLine) map[string]bool {
	tokens := make(map[string]bool)
	add := func(raw string) {
		if norm := normalizePackageToken(raw); norm != "" {
			tokens[norm] = true
		}
	}
	for _, sl := range lines {
		trimmed := strings.TrimSpace(sl.text)
		if trimmed == "" {
			continue
		}
		if isHTMLCommentLine(trimmed) {
			continue
		}
		for _, span := range readmeInlineCodeSpans(sl.text) {
			add(span)
		}
		for _, match := range readmeLinkRe.FindAllStringSubmatch(sl.text, -1) {
			fields := strings.Fields(strings.TrimSpace(match[1]))
			if len(fields) > 0 {
				target := strings.TrimPrefix(strings.TrimSuffix(fields[0], ">"), "<")
				add(stripFragQuery(target))
			}
		}
		for field := range strings.FieldsSeq(strings.ReplaceAll(sl.text, "|", " ")) {
			add(strings.Trim(field, "`,;:*_"))
		}
	}
	return tokens
}

func normalizePackageToken(raw string) string {
	tok := strings.TrimSpace(raw)
	if tok == "" {
		return ""
	}
	if tok == "." {
		return "."
	}
	if tok == "./" {
		return "."
	}
	tok = strings.TrimPrefix(tok, "./")
	tok = strings.TrimSuffix(tok, "/")
	return tok
}

func hasRootPackageEntry(tokens map[string]bool, subsystemDir string) bool {
	if tokens["."] {
		return true
	}
	if tokens["(root)"] {
		return true
	}
	return tokens[subsystemDir]
}

func packageIsMentioned(tokens map[string]bool, subsystemDir, subRel string) bool {
	if tokens[subRel] {
		return true
	}
	if tokens[subsystemDir+"/"+subRel] {
		return true
	}
	return tokens[path.Base(subRel)]
}

type extractedToken struct {
	raw            string
	cleaned        string
	isMarkdownLink bool
}

func extractPathTokens(line string) []extractedToken {
	var out []extractedToken
	stripped := stripReadmeInlineCode(line)
	for _, match := range readmeLinkRe.FindAllStringSubmatch(stripped, -1) {
		fields := strings.Fields(strings.TrimSpace(match[1]))
		if len(fields) == 0 {
			continue
		}
		raw := strings.TrimPrefix(strings.TrimSuffix(fields[0], ">"), "<")
		cleaned := stripFragQuery(raw)
		if cleaned == "" {
			continue
		}
		if isExternalLink(cleaned) {
			continue
		}
		if hasLinkPlaceholder(cleaned) {
			continue
		}
		out = append(out, extractedToken{raw: raw, cleaned: cleaned, isMarkdownLink: true})
	}
	for _, span := range readmeInlineCodeSpans(line) {
		raw := strings.TrimSpace(span)
		if raw == "" {
			continue
		}
		if strings.ContainsAny(raw, " \t") {
			continue
		}
		cleaned := stripFragQuery(raw)
		if cleaned == "" {
			continue
		}
		if isExternalLink(cleaned) {
			continue
		}
		if hasLinkPlaceholder(cleaned) {
			continue
		}
		if !looksLikeRepoPath(cleaned) {
			continue
		}
		out = append(out, extractedToken{raw: raw, cleaned: cleaned, isMarkdownLink: false})
	}
	return out
}

func looksLikeRepoPath(tok string) bool {
	if tok == "" {
		return false
	}
	if strings.ContainsAny(tok, " \t") {
		return false
	}
	if strings.HasSuffix(tok, markdownExt) {
		return true
	}
	for _, prefix := range repoPathPrefixes {
		if strings.HasPrefix(tok, prefix) {
			return true
		}
	}
	return false
}

func resolveReadmeTarget(root, readmeDir, target string, isMarkdownLink bool) (resolved string, escapes bool) {
	if strings.HasPrefix(target, "/") {
		return "", true
	}
	trimmed := strings.TrimSuffix(target, "/")
	if trimmed == "" {
		return "", true
	}

	if isMarkdownLink {
		relCandidate := path.Clean(path.Join(readmeDir, trimmed))
		if !escapesRoot(relCandidate) {
			if pathExists(root, relCandidate) {
				return relCandidate, false
			}
			if hasRepoPathPrefix(trimmed) {
				repoCandidate := path.Clean(trimmed)
				if !escapesRoot(repoCandidate) {
					return repoCandidate, false
				}
			}
			return relCandidate, false
		}
		return "", true
	}

	if strings.HasPrefix(trimmed, "./") {
		relCandidate := path.Clean(path.Join(readmeDir, trimmed))
		if escapesRoot(relCandidate) {
			return "", true
		}
		return relCandidate, false
	}
	if strings.HasPrefix(trimmed, "../") {
		relCandidate := path.Clean(path.Join(readmeDir, trimmed))
		if escapesRoot(relCandidate) {
			return "", true
		}
		return relCandidate, false
	}

	repoCandidate := path.Clean(trimmed)
	if escapesRoot(repoCandidate) {
		return "", true
	}
	if pathExists(root, repoCandidate) {
		return repoCandidate, false
	}
	relCandidate := path.Clean(path.Join(readmeDir, trimmed))
	if !escapesRoot(relCandidate) && pathExists(root, relCandidate) {
		return relCandidate, false
	}
	return repoCandidate, false
}

func hasRepoPathPrefix(tok string) bool {
	for _, prefix := range repoPathPrefixes {
		if strings.HasPrefix(tok, prefix) {
			return true
		}
	}
	return false
}

func escapesRoot(cleaned string) bool {
	if cleaned == ".." {
		return true
	}
	return strings.HasPrefix(cleaned, "../")
}

func stripFragQuery(raw string) string {
	if before, _, ok := strings.Cut(raw, "#"); ok {
		raw = before
	}
	if before, _, ok := strings.Cut(raw, "?"); ok {
		raw = before
	}
	return raw
}

func isExternalLink(tok string) bool {
	if strings.HasPrefix(tok, externalHTTP) {
		return true
	}
	if strings.HasPrefix(tok, externalHTTPS) {
		return true
	}
	return strings.HasPrefix(tok, externalMailto)
}

func hasLinkPlaceholder(tok string) bool {
	return strings.ContainsAny(tok, "<>*{")
}

func isHTMLCommentLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "<!--") && strings.HasSuffix(trimmed, "-->")
}

func splitMarkdownTableCells(line string) []string {
	inner := strings.TrimPrefix(strings.TrimSpace(line), "|")
	inner = strings.TrimSuffix(inner, "|")
	var cells []string
	var cell strings.Builder
	escaped := false
	for _, ch := range inner {
		if escaped {
			cell.WriteRune(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '|' {
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
			continue
		}
		cell.WriteRune(ch)
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

func isTableSeparatorRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		if !tableSepRe.MatchString(cell) {
			return false
		}
	}
	return true
}

type readmeFence struct {
	ch     byte
	length int
}

func (f *readmeFence) active() bool { return f.length > 0 }

func (f *readmeFence) step(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !f.active() {
		ch, run := readmeFenceRun(trimmed)
		if run < 3 {
			return false
		}
		rest := trimmed[run:]
		if ch == '`' && strings.ContainsRune(rest, '`') {
			return false
		}
		if ch == '~' && strings.Contains(rest, strings.Repeat("~", run)) {
			return false
		}
		f.ch = ch
		f.length = run
		return true
	}
	ch, run := readmeFenceRun(trimmed)
	if ch != f.ch {
		return false
	}
	if run < f.length {
		return false
	}
	if len(trimmed) != run {
		return false
	}
	f.ch = 0
	f.length = 0
	return true
}

func readmeFenceRun(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	run := 0
	for run < len(trimmed) && trimmed[run] == ch {
		run++
	}
	if run < 3 {
		return 0, 0
	}
	return ch, run
}

func stripReadmeInlineCode(line string) string {
	var out strings.Builder
	out.Grow(len(line))
	for i := 0; i < len(line); {
		if line[i] != '`' {
			out.WriteByte(line[i])
			i++
			continue
		}
		run := 0
		for i+run < len(line) && line[i+run] == '`' {
			run++
		}
		closeIdx := findReadmeClosingBackticks(line[i+run:], run)
		if closeIdx < 0 {
			out.WriteString(line[i : i+run])
			i += run
			continue
		}
		out.WriteByte(' ')
		i += run + closeIdx + run
	}
	return out.String()
}

func readmeInlineCodeSpans(line string) []string {
	var spans []string
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		run := 0
		for i+run < len(line) && line[i+run] == '`' {
			run++
		}
		closeIdx := findReadmeClosingBackticks(line[i+run:], run)
		if closeIdx < 0 {
			i += run
			continue
		}
		spans = append(spans, line[i+run:i+run+closeIdx])
		i += run + closeIdx + run
	}
	return spans
}

func findReadmeClosingBackticks(s string, run int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		if n == run {
			return i
		}
		i += n
	}
	return -1
}
