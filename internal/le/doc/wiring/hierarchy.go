// Design: docs/architecture/core-design.md -- hierarchical documentation completeness gate
// Detail: hierarchy_subsystem.go -- subsystem code README.md hierarchy check
//
// hierarchy.go implements `le doc check hierarchy` and the hierarchy stage of
// `le doc check all`: door-base target resolution, docs/ and non-docs index
// tree README coverage, local README link validation, docs/README.md
// reachability, and ai/INDEX.md path resolution.

package docwiring

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/doc/doorindex"
)

const (
	hierarchyCheckDoorTargets      = "door-targets"
	hierarchyCheckReadmeCoverage   = "readme-coverage"
	hierarchyCheckReadmeLinks      = "readme-links"
	hierarchyCheckRootReachability = "root-reachability"
	hierarchyCheckIndexPaths       = "index-paths"
	hierarchyCheckSubsystemReadme  = "subsystem-readme"
	docsRootDir                    = "docs"
	docsRootReadme                 = "docs/README.md"
	indexDocPath                   = "ai/INDEX.md"
	readmeFileName                 = "README.md"
	markdownExt                    = ".md"
	whyDoorTarget                  = "agents and hooks resolve subsystem doors from ai/doors/ door-base headers"
	whyReadmeCoverage              = "agents discover documentation pages by traversing directory README.md indexes"
	whyRootReachability            = "every page under docs/ must be reachable from docs/README.md through directory README.md files"
	whyReadmeLinks                 = "broken links in a directory README.md break hierarchical documentation discovery"
	whyIndexPaths                  = "ai/INDEX.md paths must resolve from the repository root so readers can open cited docs directly"
	whySubsystemReadme             = "every required subsystem directory needs a local README.md naming its dedicated primary design document under docs/architecture/ so humans and agents find the architecture before changing code"
)

var (
	hierarchyMarkdownLinkRe = regexp.MustCompile(`\]\(([^)]+)\)`)
	hierarchyIgnoreMarkerRe = regexp.MustCompile(`doc-links:\s*ignore`)
	// nonDocsIndexTrees are the non-docs/ documentation directories whose
	// README.md must link every non-gitignored markdown sibling (and, for
	// standards/, every immediate child directory containing markdown).
	nonDocsIndexTrees = [...]struct {
		dir            string
		checkChildDirs bool
	}{
		{dir: "ai/patterns", checkChildDirs: false},
		{dir: "ai/doors", checkChildDirs: false},
		{dir: "ai/digests", checkChildDirs: false},
		{dir: "standards", checkChildDirs: true},
	}
)

// HierarchyFinding is one documentation hierarchy invariant violation.
type HierarchyFinding struct {
	Check   string `json:"check"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// HierarchyReport is the structured answer of `le doc check hierarchy`.
type HierarchyReport struct {
	Findings []HierarchyFinding `json:"findings"`
	Summary  string             `json:"summary"`
}

// Text renders the hierarchy report for a person.
func (r HierarchyReport) Text() string {
	var out textbuf.Buffer
	for _, finding := range r.Findings {
		out.Str(finding.Check).Str(": ").Str(finding.Path).Str(": ").Str(finding.Message).Byte('\n')
	}
	if len(r.Findings) > 0 {
		out.Int(int64(len(r.Findings))).Str(" documentation hierarchy finding(s)\n")
		return out.String()
	}
	out.Str(r.Summary).Byte('\n')
	return out.String()
}

// Hierarchy runs the documentation hierarchy gate over root and returns its
// structured report with exit code 0 (clean), 1 (findings), or 2 (operational
// error).
func Hierarchy(root string) (any, int) {
	report, err := CheckHierarchy(root)
	if err != nil {
		return errorPage(err), 2
	}
	if len(report.Findings) > 0 {
		return report, 1
	}
	return report, 0
}

// CheckHierarchy verifies documentation hierarchy invariants over root:
// every ai/doors door-base target resolves on disk, every docs/ directory
// holding non-gitignored markdown has a README.md linking its direct markdown
// files and child directories, every local markdown/directory link in checked
// README.md files resolves on disk, docs/README.md reaches every non-gitignored
// markdown file under docs/ through directory README.md files, non-docs index
// trees (ai/patterns, ai/doors, ai/digests, standards) cover their siblings,
// and every backticked markdown path in ai/INDEX.md resolves from root.
func CheckHierarchy(root string) (HierarchyReport, error) {
	findings := []HierarchyFinding{}

	doorFindings, err := checkDoorTargets(root)
	if err != nil {
		return HierarchyReport{}, err
	}
	findings = append(findings, doorFindings...)

	docsFindings, err := checkDocsHierarchy(root)
	if err != nil {
		return HierarchyReport{}, err
	}
	findings = append(findings, docsFindings...)

	treeFindings, err := checkNonDocsIndexTrees(root)
	if err != nil {
		return HierarchyReport{}, err
	}
	findings = append(findings, treeFindings...)

	indexFindings, err := checkIndexPaths(root)
	if err != nil {
		return HierarchyReport{}, err
	}
	findings = append(findings, indexFindings...)

	subsystemFindings, err := checkSubsystemReadmes(root)
	if err != nil {
		return HierarchyReport{}, err
	}
	findings = append(findings, subsystemFindings...)

	summary := "documentation hierarchy is complete"
	if len(findings) > 0 {
		var tb textbuf.Buffer
		summary = tb.Int(int64(len(findings))).Str(" documentation hierarchy finding(s)").String()
	}
	return HierarchyReport{Findings: findings, Summary: summary}, nil
}

// checkDoorTargets verifies that every door under ai/doors loads cleanly and
// that every path in its door-base header resolves on disk under root.
func checkDoorTargets(root string) ([]HierarchyFinding, error) {
	doors, err := doorindex.Load(root)
	if err != nil {
		if headerErr, ok := errors.AsType[*doorindex.HeaderError](err); ok {
			return []HierarchyFinding{{
				Check: hierarchyCheckDoorTargets,
				Path:  withLine(headerErr.Page, 1),
				Message: opererr.New(
					headerErr.Reason,
					whyDoorTarget,
					"repair the <!-- door-base: ... --> header in "+headerErr.Page+" and run ./le doc check hierarchy",
				).Error(),
			}}, nil
		}
		if errors.Is(err, doorindex.ErrDoorsMissing) {
			return []HierarchyFinding{{
				Check: hierarchyCheckDoorTargets,
				Path:  doorindex.Dir,
				Message: opererr.New(
					err.Error(),
					whyDoorTarget,
					"restore ai/doors/ door pages and run ./le doc check hierarchy",
				).Error(),
			}}, nil
		}
		return nil, fmt.Errorf("loading doors for hierarchy check: %w", err)
	}
	var findings []HierarchyFinding
	for _, problem := range doors.ValidateTargets(root) {
		findings = append(findings, HierarchyFinding{
			Check: hierarchyCheckDoorTargets,
			Path:  withLine(problem.Page, 1),
			Message: opererr.New(
				problem.Reason,
				whyDoorTarget,
				"update the <!-- door-base: ... --> paths in "+problem.Page+" and run ./le doc check hierarchy",
			).Error(),
		})
	}
	return findings, nil
}

// checkDocsHierarchy verifies directory README coverage, local README link
// validity, and root reachability across all non-gitignored markdown files
// under docs/.
func checkDocsHierarchy(root string) ([]HierarchyFinding, error) {
	docsBase := filepath.Join(root, docsRootDir)
	if _, err := os.Stat(docsBase); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []HierarchyFinding{{
				Check: hierarchyCheckReadmeCoverage,
				Path:  docsRootDir,
				Message: opererr.New(
					"docs/ directory does not exist",
					whyReadmeCoverage,
					"create docs/README.md and run ./le doc check hierarchy",
				).Error(),
			}}, nil
		}
		return nil, fmt.Errorf("inspecting %s: %w", docsRootDir, err)
	}

	allMarkdown, err := walkMarkdownUnder(root, docsBase)
	if err != nil {
		return nil, fmt.Errorf("walking %s: %w", docsRootDir, err)
	}

	ignored, err := hierarchyIgnored(root, allMarkdown)
	if err != nil {
		return nil, err
	}

	docsFiles := make([]string, 0, len(allMarkdown))
	for _, rel := range allMarkdown {
		if ignored[rel] {
			continue
		}
		docsFiles = append(docsFiles, rel)
	}

	docSet := make(map[string]bool, len(docsFiles))
	dirsWithDocs := make(map[string]bool)
	directFiles := make(map[string][]string)
	for _, rel := range docsFiles {
		docSet[rel] = true
		dir := path.Dir(rel)
		if path.Base(rel) != readmeFileName {
			directFiles[dir] = append(directFiles[dir], rel)
		}
		for cur := dir; cur != "." && cur != "/"; cur = path.Dir(cur) {
			dirsWithDocs[cur] = true
			if cur == docsRootDir {
				break
			}
		}
	}

	dirs := make([]string, 0, len(dirsWithDocs))
	for dir := range dirsWithDocs {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)

	childDirs := make(map[string][]string)
	for _, dir := range dirs {
		if dir == docsRootDir {
			continue
		}
		parent := path.Dir(dir)
		childDirs[parent] = append(childDirs[parent], dir)
	}

	readmeTargets := make(map[string]map[string]bool, len(dirs))
	var findings []HierarchyFinding

	for _, dir := range dirs {
		readme := dir + "/" + readmeFileName
		if !docSet[readme] {
			findings = append(findings, HierarchyFinding{
				Check: hierarchyCheckReadmeCoverage,
				Path:  dir,
				Message: opererr.New(
					"directory contains markdown documentation without README.md",
					whyReadmeCoverage,
					"add "+readme+" linking every document and child directory here, then run ./le doc check hierarchy",
				).Error(),
			})
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(readme))) //nolint:gosec // readme is a checked docs/ path under root
		if readErr != nil {
			return nil, fmt.Errorf("reading %s: %w", readme, readErr)
		}
		text := string(raw)
		targets := readmeLinks(root, dir, docsRootDir, text)
		readmeTargets[readme] = targets

		linkFindings, linkErr := checkReadmeLocalLinks(root, readme, dir, text)
		if linkErr != nil {
			return nil, linkErr
		}
		findings = append(findings, linkFindings...)

		for _, file := range directFiles[dir] {
			if targets[file] {
				continue
			}
			base := path.Base(file)
			findings = append(findings, HierarchyFinding{
				Check: hierarchyCheckReadmeCoverage,
				Path:  withLine(readme, 1),
				Message: opererr.New(
					"does not link "+base,
					whyReadmeCoverage,
					"link "+base+" from "+readme+" and run ./le doc check hierarchy",
				).Error(),
			})
		}
		for _, child := range childDirs[dir] {
			childReadme := child + "/" + readmeFileName
			if targets[child] {
				continue
			}
			if targets[childReadme] {
				continue
			}
			base := path.Base(child)
			findings = append(findings, HierarchyFinding{
				Check: hierarchyCheckReadmeCoverage,
				Path:  withLine(readme, 1),
				Message: opererr.New(
					"does not link child directory "+base+"/",
					whyReadmeCoverage,
					"link "+base+"/ or "+base+"/README.md from "+readme+" and run ./le doc check hierarchy",
				).Error(),
			})
		}
	}

	reachabilityFindings := checkRootReachability(docsFiles, docSet, dirsWithDocs, readmeTargets)
	findings = append(findings, reachabilityFindings...)
	return findings, nil
}

// checkNonDocsIndexTrees verifies README coverage and local link validity for
// ai/patterns, ai/doors, ai/digests, and standards when present under root.
func checkNonDocsIndexTrees(root string) ([]HierarchyFinding, error) {
	var findings []HierarchyFinding
	for _, spec := range nonDocsIndexTrees {
		treeFindings, err := checkOneIndexTree(root, spec.dir, spec.checkChildDirs)
		if err != nil {
			return nil, err
		}
		findings = append(findings, treeFindings...)
	}
	return findings, nil
}

func checkOneIndexTree(root, treeDir string, checkChildDirs bool) ([]HierarchyFinding, error) {
	base := filepath.Join(root, filepath.FromSlash(treeDir))
	info, err := os.Stat(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("inspecting %s: %w", treeDir, err)
	}
	if !info.IsDir() {
		return nil, nil
	}

	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", treeDir, err)
	}

	var directMD []string
	var subdirs []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			if checkChildDirs {
				subdirs = append(subdirs, treeDir+"/"+name)
			}
			continue
		}
		if strings.HasSuffix(name, markdownExt) {
			directMD = append(directMD, treeDir+"/"+name)
		}
	}
	slices.Sort(directMD)
	slices.Sort(subdirs)

	ignoredFiles, err := hierarchyIgnored(root, directMD)
	if err != nil {
		return nil, err
	}
	siblings := make([]string, 0, len(directMD))
	hasReadme := false
	readme := treeDir + "/" + readmeFileName
	for _, rel := range directMD {
		if ignoredFiles[rel] {
			continue
		}
		if rel == readme {
			hasReadme = true
			continue
		}
		siblings = append(siblings, rel)
	}

	var childDirsWithMD []string
	for _, child := range subdirs {
		hasMD, err := dirHasNonIgnoredMarkdown(root, child)
		if err != nil {
			return nil, err
		}
		if hasMD {
			childDirsWithMD = append(childDirsWithMD, child)
		}
	}

	if len(siblings) == 0 && len(childDirsWithMD) == 0 {
		return nil, nil
	}
	if !hasReadme {
		return []HierarchyFinding{{
			Check: hierarchyCheckReadmeCoverage,
			Path:  treeDir,
			Message: opererr.New(
				"directory contains markdown documentation without README.md",
				whyReadmeCoverage,
				"add "+readme+" linking every document here, then run ./le doc check hierarchy",
			).Error(),
		}}, nil
	}

	raw, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(readme))) //nolint:gosec // checked repository index README under root
	if readErr != nil {
		return nil, fmt.Errorf("reading %s: %w", readme, readErr)
	}
	text := string(raw)
	targets := readmeLinks(root, treeDir, treeDir, text)

	findings, err := checkReadmeLocalLinks(root, readme, treeDir, text)
	if err != nil {
		return nil, err
	}

	for _, file := range siblings {
		if targets[file] {
			continue
		}
		name := path.Base(file)
		findings = append(findings, HierarchyFinding{
			Check: hierarchyCheckReadmeCoverage,
			Path:  withLine(readme, 1),
			Message: opererr.New(
				"does not link "+name,
				whyReadmeCoverage,
				"link "+name+" from "+readme+" and run ./le doc check hierarchy",
			).Error(),
		})
	}
	for _, child := range childDirsWithMD {
		childReadme := child + "/" + readmeFileName
		if targets[child] {
			continue
		}
		if targets[childReadme] {
			continue
		}
		name := path.Base(child)
		findings = append(findings, HierarchyFinding{
			Check: hierarchyCheckReadmeCoverage,
			Path:  withLine(readme, 1),
			Message: opererr.New(
				"does not link child directory "+name+"/",
				whyReadmeCoverage,
				"link "+name+"/ or "+name+"/README.md from "+readme+" and run ./le doc check hierarchy",
			).Error(),
		})
	}
	return findings, nil
}

func dirHasNonIgnoredMarkdown(root, relDir string) (bool, error) {
	allMD, err := walkMarkdownUnder(root, filepath.Join(root, filepath.FromSlash(relDir)))
	if err != nil {
		return false, fmt.Errorf("walking %s: %w", relDir, err)
	}
	if len(allMD) == 0 {
		return false, nil
	}
	ignored, err := hierarchyIgnored(root, allMD)
	if err != nil {
		return false, err
	}
	for _, rel := range allMD {
		if !ignored[rel] {
			return true, nil
		}
	}
	return false, nil
}

func walkMarkdownUnder(root, base string) ([]string, error) {
	var allMarkdown []string
	walkErr := filepath.WalkDir(base, func(abs string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if abs != base && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), markdownExt) {
			return nil
		}
		rel, relErr := filepath.Rel(root, abs)
		if relErr != nil {
			return relErr
		}
		allMarkdown = append(allMarkdown, filepath.ToSlash(rel))
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	slices.Sort(allMarkdown)
	return allMarkdown, nil
}

// checkRootReachability walks links starting at docs/README.md through
// directory README.md files and reports any non-gitignored markdown file under
// docs/ that is not reached.
func checkRootReachability(
	docsFiles []string,
	docSet map[string]bool,
	dirsWithDocs map[string]bool,
	readmeTargets map[string]map[string]bool,
) []HierarchyFinding {
	if !docSet[docsRootReadme] {
		return []HierarchyFinding{{
			Check: hierarchyCheckRootReachability,
			Path:  withLine(docsRootReadme, 1),
			Message: opererr.New(
				"root index docs/README.md is missing, so documentation pages are unreachable from root",
				whyRootReachability,
				"create docs/README.md and run ./le doc check hierarchy",
			).Error(),
		}}
	}

	reached := map[string]bool{docsRootReadme: true}
	visited := map[string]bool{docsRootReadme: true}
	queue := []string{docsRootReadme}

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for target := range readmeTargets[current] {
			if docSet[target] {
				reached[target] = true
				if path.Base(target) == readmeFileName && !visited[target] {
					visited[target] = true
					queue = append(queue, target)
				}
			}
			if !dirsWithDocs[target] {
				continue
			}
			childReadme := target + "/" + readmeFileName
			if !docSet[childReadme] {
				continue
			}
			reached[childReadme] = true
			if !visited[childReadme] {
				visited[childReadme] = true
				queue = append(queue, childReadme)
			}
		}
	}

	var findings []HierarchyFinding
	for _, file := range docsFiles {
		if reached[file] {
			continue
		}
		findings = append(findings, HierarchyFinding{
			Check: hierarchyCheckRootReachability,
			Path:  withLine(file, 1),
			Message: opererr.New(
				"unreachable from docs/README.md through directory README.md files",
				whyRootReachability,
				"link "+file+" from its directory README.md and parent READMEs, then run ./le doc check hierarchy",
			).Error(),
		})
	}
	return findings
}

// checkReadmeLocalLinks validates that every local markdown (.md) or directory
// (trailing /) link in a checked README.md resolves on disk (or is gitignored).
func checkReadmeLocalLinks(root, readme, readmeDir, text string) ([]HierarchyFinding, error) {
	type linkRef struct {
		line   int
		target string
		probe  string
	}
	var findings []HierarchyFinding
	var missing []linkRef
	var missingProbes []string
	var fence markdownFence

	for index, line := range strings.Split(text, "\n") {
		if fence.step(line) {
			continue
		}
		if fence.active() {
			continue
		}
		if hierarchySuppressed(line) {
			continue
		}
		lineNo := index + 1
		stripped := stripInlineCode(line)
		for _, match := range hierarchyMarkdownLinkRe.FindAllStringSubmatch(stripped, -1) {
			fields := strings.Fields(strings.TrimSpace(match[1]))
			if len(fields) == 0 {
				continue
			}
			raw := strings.TrimPrefix(strings.TrimSuffix(fields[0], ">"), "<")
			target := stripFragmentAndQuery(raw)
			if target == "" {
				continue
			}
			if isExternalURL(target) {
				continue
			}
			if hasPlaceholderChar(target) {
				continue
			}
			isDirLink := strings.HasSuffix(target, "/")
			isMDLink := strings.HasSuffix(target, markdownExt)
			if !isDirLink {
				if !isMDLink {
					continue
				}
			}
			if path.IsAbs(target) {
				findings = append(findings, HierarchyFinding{
					Check: hierarchyCheckReadmeLinks,
					Path:  withLine(readme, lineNo),
					Message: opererr.New(
						"link "+target+" starts with /",
						whyReadmeLinks,
						"rewrite "+target+" in "+readme+" relative to "+readmeDir+" and run ./le doc check hierarchy",
					).Error(),
				})
				continue
			}
			trimmed := strings.TrimSuffix(target, "/")
			cleaned := path.Clean(path.Join(readmeDir, trimmed))
			if leavesRepoRoot(cleaned) {
				findings = append(findings, HierarchyFinding{
					Check: hierarchyCheckReadmeLinks,
					Path:  withLine(readme, lineNo),
					Message: opererr.New(
						"link "+target+" leaves the repository root",
						whyReadmeLinks,
						"replace "+target+" in "+readme+" with a path inside the repository and run ./le doc check hierarchy",
					).Error(),
				})
				continue
			}
			info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(cleaned)))
			if statErr == nil {
				if isDirLink && !info.IsDir() {
					findings = append(findings, HierarchyFinding{
						Check: hierarchyCheckReadmeLinks,
						Path:  withLine(readme, lineNo),
						Message: opererr.New(
							"link "+target+" ends with / but resolves to a file",
							whyReadmeLinks,
							"remove the trailing / from "+target+" in "+readme+" and run ./le doc check hierarchy",
						).Error(),
					})
				}
				continue
			}
			if !errors.Is(statErr, os.ErrNotExist) {
				if !errors.Is(statErr, syscall.ENOTDIR) {
					return nil, fmt.Errorf("inspecting %s linked from %s:%d: %w", cleaned, readme, lineNo, statErr)
				}
			}
			probe := cleaned
			if isDirLink {
				probe = cleaned + "/"
			}
			missing = append(missing, linkRef{line: lineNo, target: target, probe: probe})
			missingProbes = append(missingProbes, probe)
		}
	}

	ignored, err := hierarchyIgnored(root, missingProbes)
	if err != nil {
		return nil, err
	}
	for _, ref := range missing {
		bare := strings.TrimSuffix(ref.probe, "/")
		if ignored[ref.probe] {
			continue
		}
		if ignored[bare] {
			continue
		}
		findings = append(findings, HierarchyFinding{
			Check: hierarchyCheckReadmeLinks,
			Path:  withLine(readme, ref.line),
			Message: opererr.New(
				"link "+ref.target+" does not resolve on disk",
				whyReadmeLinks,
				"update or remove the broken link "+ref.target+" in "+readme+" and run ./le doc check hierarchy",
			).Error(),
		})
	}
	return findings, nil
}

// checkIndexPaths verifies that every non-placeholder backticked markdown path
// in ai/INDEX.md resolves from the repository root (or is a gitignored
// generated artifact).
func checkIndexPaths(root string) ([]HierarchyFinding, error) {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(indexDocPath))) //nolint:gosec // constant tracked path under root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []HierarchyFinding{{
				Check: hierarchyCheckIndexPaths,
				Path:  withLine(indexDocPath, 1),
				Message: opererr.New(
					"ai/INDEX.md does not exist",
					whyIndexPaths,
					"restore ai/INDEX.md and run ./le doc check hierarchy",
				).Error(),
			}}, nil
		}
		return nil, fmt.Errorf("reading %s: %w", indexDocPath, err)
	}

	type indexRef struct {
		line   int
		target string
	}
	var missing []indexRef
	var missingTargets []string
	var findings []HierarchyFinding
	var fence markdownFence

	for index, line := range strings.Split(string(raw), "\n") {
		if fence.step(line) {
			continue
		}
		if fence.active() {
			continue
		}
		if hierarchySuppressed(line) {
			continue
		}
		lineNo := index + 1
		for _, span := range inlineCodeSpans(line) {
			tok := strings.TrimSpace(span)
			if tok == "" {
				continue
			}
			if strings.ContainsAny(tok, " \t") {
				continue
			}
			if isExternalURL(tok) {
				continue
			}
			tok = stripFragmentAndQuery(tok)
			if !strings.HasSuffix(tok, markdownExt) {
				continue
			}
			if hasPlaceholderChar(tok) {
				continue
			}
			cleaned := path.Clean(tok)
			if path.IsAbs(tok) {
				findings = append(findings, indexPathFinding(lineNo, tok))
				continue
			}
			if leavesRepoRoot(cleaned) {
				findings = append(findings, indexPathFinding(lineNo, tok))
				continue
			}
			info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(cleaned)))
			if statErr == nil {
				if !info.IsDir() {
					continue
				}
			} else {
				if !errors.Is(statErr, os.ErrNotExist) {
					if !errors.Is(statErr, syscall.ENOTDIR) {
						return nil, fmt.Errorf("inspecting %s referenced in %s:%d: %w", cleaned, indexDocPath, lineNo, statErr)
					}
				}
			}
			missing = append(missing, indexRef{line: lineNo, target: tok})
			missingTargets = append(missingTargets, cleaned)
		}
	}

	ignored, err := hierarchyIgnored(root, missingTargets)
	if err != nil {
		return nil, err
	}
	for _, ref := range missing {
		cleaned := path.Clean(ref.target)
		if ignored[cleaned] {
			continue
		}
		findings = append(findings, indexPathFinding(ref.line, ref.target))
	}
	return findings, nil
}

func indexPathFinding(line int, target string) HierarchyFinding {
	return HierarchyFinding{
		Check: hierarchyCheckIndexPaths,
		Path:  withLine(indexDocPath, line),
		Message: opererr.New(
			"backticked markdown path "+target+" does not resolve from repository root",
			whyIndexPaths,
			"write the full repository-relative path for "+target+" in ai/INDEX.md and run ./le doc check hierarchy",
		).Error(),
	}
}

// readmeLinks extracts every path under treeRoot linked by a markdown link or
// backtick span in text, resolved relative to readmeDir first (falling back to
// treeRoot-prefixed repository-relative paths when no readmeDir-relative file
// exists).
func readmeLinks(root, readmeDir, treeRoot, text string) map[string]bool {
	targets := make(map[string]bool)
	var fence markdownFence
	for line := range strings.SplitSeq(text, "\n") {
		if fence.step(line) {
			continue
		}
		if fence.active() {
			continue
		}
		stripped := stripInlineCode(line)
		for _, match := range hierarchyMarkdownLinkRe.FindAllStringSubmatch(stripped, -1) {
			fields := strings.Fields(strings.TrimSpace(match[1]))
			if len(fields) == 0 {
				continue
			}
			token := strings.TrimPrefix(strings.TrimSuffix(fields[0], ">"), "<")
			if resolved, ok := resolveDocLink(root, readmeDir, treeRoot, token); ok {
				targets[resolved] = true
			}
		}
		for _, span := range inlineCodeSpans(line) {
			token := strings.TrimSpace(span)
			if token == "" {
				continue
			}
			if strings.ContainsAny(token, " \t") {
				continue
			}
			if resolved, ok := resolveDocLink(root, readmeDir, treeRoot, token); ok {
				targets[resolved] = true
			}
		}
	}
	return targets
}

func resolveDocLink(root, readmeDir, treeRoot, raw string) (string, bool) {
	target := stripFragmentAndQuery(raw)
	if target == "" {
		return "", false
	}
	if isExternalURL(target) {
		return "", false
	}
	if hasPlaceholderChar(target) {
		return "", false
	}
	if path.IsAbs(target) {
		return "", false
	}
	trimmed := strings.TrimSuffix(target, "/")
	if trimmed == "" {
		return "", false
	}
	relCandidate := path.Clean(path.Join(readmeDir, trimmed))
	resolved := relCandidate
	if trimmed == treeRoot || strings.HasPrefix(trimmed, treeRoot+"/") {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(relCandidate))); err != nil {
			resolved = path.Clean(trimmed)
		}
	}
	if resolved == treeRoot {
		return resolved, true
	}
	if strings.HasPrefix(resolved, treeRoot+"/") {
		return resolved, true
	}
	return "", false
}

// markdownFence tracks CommonMark fenced code block state: opening fence
// character ('`' or '~') and run length (>= 3). Single-line spans such as
// “` ```foo``` “` do not open a block, and only a closing fence of at least the
// same run length of the same character with no trailing content closes it.
type markdownFence struct {
	ch     byte
	length int
}

func (f *markdownFence) active() bool { return f.length > 0 }

func (f *markdownFence) step(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !f.active() {
		ch, run := leadingFenceRun(trimmed)
		if run < 3 {
			return false
		}
		rest := trimmed[run:]
		if ch == '`' {
			if strings.ContainsRune(rest, '`') {
				return false
			}
		}
		if ch == '~' {
			if strings.Contains(rest, strings.Repeat("~", run)) {
				return false
			}
		}
		f.ch = ch
		f.length = run
		return true
	}
	ch, run := leadingFenceRun(trimmed)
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

func leadingFenceRun(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' {
		if ch != '~' {
			return 0, 0
		}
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

// stripInlineCode replaces inline backtick code spans with spaces so markdown
// links written inside inline code are not parsed as live links.
func stripInlineCode(line string) string {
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
		closeIdx := findClosingBackticks(line[i+run:], run)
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

// inlineCodeSpans extracts the text inside each balanced CommonMark backtick
// code span on line. Multi-backtick spans match their exact opening run length
// so subsequent single-backtick spans on the same line stay aligned.
func inlineCodeSpans(line string) []string {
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
		closeIdx := findClosingBackticks(line[i+run:], run)
		if closeIdx < 0 {
			i += run
			continue
		}
		spans = append(spans, line[i+run:i+run+closeIdx])
		i += run + closeIdx + run
	}
	return spans
}

func findClosingBackticks(s string, run int) int {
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

func stripFragmentAndQuery(raw string) string {
	if before, _, hasAnchor := strings.Cut(raw, "#"); hasAnchor {
		raw = before
	}
	if before, _, hasQuery := strings.Cut(raw, "?"); hasQuery {
		raw = before
	}
	return raw
}

func isExternalURL(token string) bool {
	if strings.HasPrefix(token, "http://") {
		return true
	}
	if strings.HasPrefix(token, "https://") {
		return true
	}
	return strings.HasPrefix(token, "mailto:")
}

func hasPlaceholderChar(token string) bool {
	return strings.ContainsAny(token, "<>*{")
}

func leavesRepoRoot(cleaned string) bool {
	if cleaned == ".." {
		return true
	}
	return strings.HasPrefix(cleaned, "../")
}

func withLine(rel string, line int) string {
	var tb textbuf.Buffer
	return tb.Str(rel).Byte(':').Int(int64(line)).String()
}

// hierarchySuppressed reports whether line carries a valid HTML suppression
// marker `<!-- doc-links: ignore (<non-empty reason>) -->` outside inline code.
func hierarchySuppressed(line string) bool {
	clean := stripInlineCode(line)
	for {
		start := strings.Index(clean, "<!--")
		if start < 0 {
			return false
		}
		clean = clean[start+len("<!--"):]
		end := strings.Index(clean, "-->")
		if end < 0 {
			return false
		}
		comment := clean[:end]
		clean = clean[end+len("-->"):]
		marker := hierarchyIgnoreMarkerRe.FindStringIndex(comment)
		if marker == nil {
			continue
		}
		tail := comment[marker[1]:]
		open := strings.IndexByte(tail, '(')
		if open < 0 {
			continue
		}
		closeIdx := strings.IndexByte(tail[open+1:], ')')
		if closeIdx < 0 {
			continue
		}
		if strings.TrimSpace(tail[open+1:open+1+closeIdx]) != "" {
			return true
		}
	}
}

// hierarchyIgnored answers which paths in paths are ignored by git at root.
// Regular file paths (without trailing "/") are probed as files only; directory
// paths (ending with "/") are probed both with and without the trailing slash
// so directory-only gitignore rules never falsely ignore regular markdown files.
// When root has no .git entry (such as a non-git test fixture directory),
// nothing is treated as gitignored so tests do not depend on an enclosing repo.
func hierarchyIgnored(root string, paths []string) (map[string]bool, error) {
	ignored := make(map[string]bool)
	if len(paths) == 0 {
		return ignored, nil
	}
	// refuse-by-default: guards CheckHierarchy -- non-git directories (such as
	// t.TempDir fixtures) carry no .gitignore rules, so treating nothing as
	// ignored checks every file instead of querying an enclosing repository.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ignored, nil
		}
		return nil, fmt.Errorf("inspecting .git under %s: %w", root, err)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolving repository root %s: %w", root, err)
	}
	asked := make([]string, 0, len(paths))
	for _, p := range paths {
		if bare, ok := strings.CutSuffix(p, "/"); ok {
			asked = append(asked, bare, p)
			continue
		}
		asked = append(asked, p)
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", absRoot, "check-ignore", "-z", "--stdin") //nolint:gosec // fixed git check-ignore query scoped to root
	cmd.Env = append(withoutHierarchyGitEnv(os.Environ()), "GIT_CEILING_DIRECTORIES="+filepath.Dir(absRoot))
	var input textbuf.Buffer
	input.Join(asked, "\x00").Byte(0)
	cmd.Stdin = strings.NewReader(input.Slice())
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nil, fmt.Errorf("checking gitignored documentation paths: %w", err)
		}
		if exit.ExitCode() != 1 {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, fmt.Errorf("checking gitignored documentation paths: %w", ctx.Err())
			}
			return nil, fmt.Errorf("checking gitignored documentation paths: %w", err)
		}
	}
	for token := range bytes.SplitSeq(out, []byte{0}) {
		if len(token) == 0 {
			continue
		}
		answer := filepath.ToSlash(string(token))
		ignored[answer] = true
	}
	return ignored, nil
}

func withoutHierarchyGitEnv(environ []string) []string {
	kept := make([]string, 0, len(environ))
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "GIT_CEILING_DIRECTORIES", "GIT_DIR", "GIT_WORK_TREE":
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}
