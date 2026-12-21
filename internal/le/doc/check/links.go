// Design: docs/architecture/core-design.md -- native documentation link verification
// Overview: actions.go -- the callable documentation action table.
// Detail: citation.go -- the ignore markers and path resolution the sweep applies.
// Detail: names.go -- hook and checker name resolution.
// Detail: repository.go -- bounded Git populations and ignored paths.
// Related: internal/le/doc/citation/citation.go -- the shared path-reference grammar.

package doccheck

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/doc/citation"
	docwiring "github.com/ze-software/ze/internal/le/doc/wiring"
)

const baselineRel = "internal/le/doc/check/testdata/doc_citation_baseline.txt"
const baselineGrowthShown = 10

type citationPair struct {
	citer  string
	target string
}

type deadCitation struct {
	citer  string
	line   int
	target string
}

type brokenReference struct {
	where  string
	target string
}

// linkReport is the ordered answer of the complete links gate.
type linkReport struct {
	Warnings []string `json:"warnings"`
	Errors   []string `json:"errors"`
	Summary  string   `json:"summary"`
}

// Text preserves the producer's warning, fatal, and summary ordering.
func (r linkReport) Text() string {
	var out textbuf.Buffer
	for _, warning := range r.Warnings {
		out.Str(warning).Byte('\n')
	}
	for _, finding := range r.Errors {
		out.Str(finding).Byte('\n')
	}
	if len(r.Errors) > 0 {
		out.Int(int64(len(r.Errors))).
			Str(" broken reference(s) -- fix the reference, or mark the line ").
			Str("`<!-- doc-links: ignore (reason) -->`\n")
		return out.String()
	}
	out.Str(r.Summary).Byte('\n')
	return out.String()
}

// checkLinks runs all five document-link checks over root.
func checkLinks(root string) (linkReport, error) {
	broken, err := checkMarkdown(root, false)
	if err != nil {
		return linkReport{}, err
	}
	ignoredFindings, err := dropGenerated(root, broken)
	if err != nil {
		return linkReport{}, err
	}

	designFindings, err := docwiring.DesignReferences(root)
	if err != nil {
		return linkReport{}, fmt.Errorf("checking Design references: %w", err)
	}
	errorsFound := make([]string, 0, len(ignoredFindings)+len(designFindings))
	errorsFound = append(errorsFound, ignoredFindings...)
	errorsFound = append(errorsFound, designFindings...)

	nameFindings, err := checkHookNames(root, false)
	if err != nil {
		return linkReport{}, fmt.Errorf("checking hook names: %w", err)
	}
	errorsFound = append(errorsFound, nameFindings...)

	sweep, err := sweepTracked(root, false)
	if err != nil {
		return linkReport{}, err
	}
	baseline, err := loadBaseline(root)
	if err != nil {
		return linkReport{}, err
	}
	citationFindings, warnings, err := baselineFindings(root, sweep.dead, baseline, false, true)
	if err != nil {
		return linkReport{}, err
	}
	errorsFound = append(errorsFound, sweep.unreadable...)
	errorsFound = append(errorsFound, sweep.markers...)
	errorsFound = append(errorsFound, citationFindings...)

	formatFindings, err := baselineFormatProblems(root)
	if err != nil {
		return linkReport{}, err
	}
	errorsFound = append(errorsFound, formatFindings...)
	growthFindings, err := checkBaselineGrowth(root, baseline)
	if err != nil {
		return linkReport{}, err
	}
	errorsFound = append(errorsFound, growthFindings...)

	summary := "every path reference resolves"
	if len(baseline) > 0 {
		var tb textbuf.Buffer
		tb.Str(summary).Str(" (").Int(int64(len(baseline))).Str(" citation pair(s) baselined")
		if len(warnings) > 0 {
			tb.Str(", ").Int(int64(len(warnings))).Str(" stale baseline entry(s)")
		}
		summary = tb.Byte(')').String()
	}
	return linkReport{Warnings: warnings, Errors: errorsFound, Summary: summary}, nil
}

func markdownCorpus(root string) ([]string, error) {
	var files []string
	for _, pattern := range citation.CorpusGlobs {
		matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil {
			return nil, fmt.Errorf("expanding markdown corpus %s: %w", pattern, err)
		}
		slices.Sort(matches)
		for _, match := range matches {
			rel, err := filepath.Rel(root, match)
			if err != nil {
				return nil, fmt.Errorf("relativizing markdown corpus path %s: %w", match, err)
			}
			rel = filepath.ToSlash(rel)
			if rel != "ai/CODE-TO-DOCS.md" {
				files = append(files, rel)
			}
		}
	}
	return files, nil
}

func checkMarkdown(root string, _ bool) (broken []brokenReference, err error) {
	files, err := markdownCorpus(root)
	if err != nil {
		return nil, err
	}
	repository, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("opening repository root: %w", err)
	}
	defer func() {
		err = errors.Join(err, repository.Close())
	}()
	var tb textbuf.Buffer

	for _, rel := range files {
		body, err := repository.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			return nil, fmt.Errorf("reading markdown corpus %s: %w", rel, err)
		}
		for index, line := range strings.Split(string(body), "\n") {
			if suppressed(line) {
				continue
			}
			for _, target := range citation.Paths(root, line) {
				resolves, err := pathResolves(root, target)
				if err != nil {
					return nil, fmt.Errorf("resolving %s from %s: %w", target, rel, err)
				}
				if !resolves {
					broken = append(broken, brokenReference{
						where:  tb.Reset().Str(rel).Byte(':').Int(int64(index + 1)).Str(": broken path reference").String(),
						target: target,
					})
				}
			}
		}
	}
	return broken, nil
}

func dropGenerated(root string, broken []brokenReference) ([]string, error) {
	targets := make([]string, 0, len(broken))
	for _, finding := range broken {
		targets = append(targets, finding.target)
	}
	ignored, err := checkIgnored(root, targets)
	if err != nil {
		return nil, err
	}
	findings := make([]string, 0, len(broken))
	var tb textbuf.Buffer
	for _, finding := range broken {
		if targetIgnored(ignored, finding.target) {
			continue
		}
		findings = append(findings, tb.Reset().Str(finding.where).Str(": ").Str(finding.target).String())
	}
	return findings, nil
}
func targetIgnored(ignored map[string]bool, target string) bool {
	if ignored[target] {
		return true
	}
	return ignored[strings.TrimSuffix(target, "/")]
}

type trackedSweep struct {
	unreadable []string
	markers    []string
	dead       []deadCitation
}

func sweepTracked(root string, _ bool) (result trackedSweep, err error) {
	files, err := trackedFiles(root)
	if err != nil {
		return trackedSweep{}, err
	}
	corpusFiles, err := markdownCorpus(root)
	if err != nil {
		return trackedSweep{}, err
	}
	corpus := make(map[string]bool, len(corpusFiles))
	for _, rel := range corpusFiles {
		corpus[rel] = true
	}
	var tb textbuf.Buffer
	unreadable, err := walkTracked(root, files, sweepExcluded, func(rel string, raw []byte) error {
		readMarkers := strings.Contains(string(raw), "doc-links: ignore")
		readCitations := !corpus[rel]
		if citation.Excluded(rel) {
			readCitations = false
		}
		if !readMarkers {
			if !readCitations {
				return nil
			}
		}
		text := strings.ToValidUTF8(string(raw), "�")
		for index, line := range strings.Split(text, "\n") {
			lineNo := index + 1
			if readMarkers {
				for _, tail := range ignoreMarkers(line) {
					if markerReason(tail) == "" {
						result.markers = append(result.markers, tb.Reset().
							Str(rel).Byte(':').Int(int64(lineNo)).
							Str(": doc-links: ignore marker states no reason -- write it as ").
							Str("`<!-- doc-links: ignore (why this path cannot resolve) -->`, ").
							Str("or delete the marker and fix the reference it hides").String())
					}
				}
			}
			if !readCitations {
				continue
			}
			if suppressed(line) {
				continue
			}
			for _, target := range citation.Paths(root, line) {
				resolves, err := pathResolves(root, target)
				if err != nil {
					return fmt.Errorf("resolving %s from %s: %w", target, rel, err)
				}
				if !resolves {
					result.dead = append(result.dead, deadCitation{citer: rel, line: lineNo, target: target})
				}
			}
		}
		return nil
	})
	if err != nil {
		return trackedSweep{}, err
	}
	for _, file := range unreadable {
		result.unreadable = append(result.unreadable, tb.Reset().
			Str(file.rel).Str(": cannot read for the tracked-file sweep: ").Err(file.err).
			Str(" -- every marker and every path reference it carries would go unchecked").String())
	}
	return result, nil
}

func sweepExcluded(rel string) bool {
	if rel == "internal/le/doc/check/links.go" {
		return true
	}
	if rel == "internal/le/doc/check/links_test.go" {
		return true
	}
	return strings.HasPrefix(rel, creditTextsPrefix)
}

// creditTextsPrefix holds the licence and notice files of the modules ze links,
// copied byte for byte (docs/architecture/third-party-credits.md). A path in one
// names a file of its own project, so no sweep of Ze's words reads them.
const creditTextsPrefix = "internal/core/credits/data/texts/"

func loadBaseline(root string) (map[citationPair]bool, error) {
	body, err := readRepositoryFile(root, baselineRel)
	if errors.Is(err, os.ErrNotExist) {
		return make(map[citationPair]bool), nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading citation baseline: %w", err)
	}
	return parseBaseline(string(body)), nil
}

func parseBaseline(text string) map[citationPair]bool {
	pairs := make(map[citationPair]bool)
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		citer, target, _ := strings.Cut(line, "\t")
		pairs[citationPair{citer: strings.TrimSpace(citer), target: strings.TrimSpace(target)}] = true
	}
	return pairs
}

func baselineFormatProblems(root string) ([]string, error) {
	body, err := readRepositoryFile(root, baselineRel)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading citation baseline format: %w", err)
	}
	var findings []string
	var tb textbuf.Buffer
	for index, line := range strings.Split(string(body), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(trimmed, "\t") {
			continue
		}
		findings = append(findings, tb.Reset().Str(baselineRel).Byte(':').
			Int(int64(index+1)).Str(": baseline line has no TAB: ").Str(trimmed).
			Str(" -- write it as `<citing file><TAB><target path>`, or delete it").String())
	}
	return findings, nil
}

func baselineFindings(root string, dead []deadCitation, baseline map[citationPair]bool,
	_ bool, drift bool,
) ([]string, []string, error) {
	uniqueTargets := make(map[string]bool)
	for _, found := range dead {
		uniqueTargets[found.target] = true
	}
	targets := make([]string, 0, len(uniqueTargets))
	for target := range uniqueTargets {
		targets = append(targets, target)
	}
	slices.Sort(targets)
	ignored, err := checkIgnored(root, targets)
	if err != nil {
		return nil, nil, err
	}
	live := make([]deadCitation, 0, len(dead))
	var findings []string
	var tb textbuf.Buffer
	for _, found := range dead {
		if targetIgnored(ignored, found.target) {
			continue
		}
		live = append(live, found)
		if baseline[citationPair{citer: found.citer, target: found.target}] {
			continue
		}
		findings = append(findings, tb.Reset().Str(found.citer).Byte(':').
			Int(int64(found.line)).Str(": dead path reference: ").Str(found.target).
			Str(" -- repair the reference, or mark the line ").
			Str("`<!-- doc-links: ignore (why this path cannot resolve) -->`").String())
	}
	if !drift {
		return findings, nil, nil
	}
	seen := make(map[citationPair]bool, len(live))
	for _, found := range live {
		seen[citationPair{citer: found.citer, target: found.target}] = true
	}
	stale := make([]citationPair, 0)
	for pair := range baseline {
		if !seen[pair] {
			stale = append(stale, pair)
		}
	}
	sort.Slice(stale, func(i, j int) bool {
		if stale[i].citer != stale[j].citer {
			return stale[i].citer < stale[j].citer
		}
		return stale[i].target < stale[j].target
	})
	warnings := make([]string, 0, len(stale))
	for _, pair := range stale {
		warnings = append(warnings, tb.Reset().Str("WARN ").Str(baselineRel).Str(": ").
			Str(pair.citer).Str(" no longer cites ").Str(pair.target).
			Str(" -- delete the entry, so the baseline shrinks").String())
	}
	return findings, warnings, nil
}

func checkBaselineGrowth(root string, current map[citationPair]bool) ([]string, error) {
	head, exists, err := headBaseline(root)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	added := make([]citationPair, 0)
	for pair := range current {
		if !head[pair] {
			added = append(added, pair)
		}
	}
	if len(added) == 0 {
		return nil, nil
	}
	sort.Slice(added, func(i, j int) bool {
		if added[i].citer != added[j].citer {
			return added[i].citer < added[j].citer
		}
		return added[i].target < added[j].target
	})
	shown := min(len(added), baselineGrowthShown)
	var tb textbuf.Buffer
	tb.Str(baselineRel).Str(": ").Int(int64(len(added))).
		Str(" baseline pair(s) are new against HEAD -- the baseline is shrink-only:\n")
	for _, pair := range added[:shown] {
		tb.Str("  ").Str(pair.citer).Str(" -> ").Str(pair.target).Byte('\n')
	}
	if len(added) > shown {
		tb.Str("  ... and ").Int(int64(len(added) - shown)).Str(" more\n")
	}
	tb.Str("Repair each citation, or mark its line ").
		Str("`<!-- doc-links: ignore (why this path cannot resolve) -->`. ").
		Str("Never regenerate the baseline to absorb it")
	return []string{tb.String()}, nil
}

func headBaseline(root string) (map[citationPair]bool, bool, error) {
	var tb textbuf.Buffer
	_, err := gitOutput(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("checking baseline HEAD: %w", err)
	}
	_, err = gitOutput(root, "cat-file", "-e",
		tb.Str("HEAD:").Str(baselineRel).Slice())
	if err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("checking baseline at HEAD: %w", err)
	}
	body, err := gitOutput(root, "show", tb.Reset().Str("HEAD:").Str(baselineRel).Slice())
	if err != nil {
		return nil, false, fmt.Errorf("reading baseline at HEAD: %w", err)
	}
	return parseBaseline(string(body)), true, nil
}
