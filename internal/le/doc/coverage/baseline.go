// Design: docs/contributing/navigating-the-code.md -- shrink-only documentation coverage baseline
// Related: coverage.go -- coverage report and uncovered set producer
// Related: actions.go -- CLI baseline write and check actions
//
// baseline.go writes and validates ai/doc-coverage-baseline.txt, refusing
// covered entries left in the baseline, new uncovered subsystems/files/plugins
// absent at HEAD, and baseline growth.
package doccoverage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
)

const (
	violationCoveredInBaseline   = "covered-in-baseline"
	violationMissingFromBaseline = "missing-from-baseline"
	violationNewUncovered        = "new-uncovered"
	violationBaselineGrowth      = "baseline-growth"
	baselineGitTimeout           = 30 * time.Second
)

// BaselineWriteReport is the structured answer of `./le doc coverage baseline write`.
type BaselineWriteReport struct {
	File       string `json:"file"`
	Entries    int    `json:"entries"`
	Subsystems int    `json:"subsystems"`
	Files      int    `json:"files"`
	Registries int    `json:"registries"`
}

// Text renders the baseline write summary for a person.
func (r BaselineWriteReport) Text() string {
	var tb textbuf.Buffer
	tb.Str("wrote ").Str(r.File).Str(" (").Int(int64(r.Entries)).Str(" entries: ").
		Int(int64(r.Subsystems)).Str(" subsystems, ").
		Int(int64(r.Files)).Str(" files, ").
		Int(int64(r.Registries)).Str(" registries)\n")
	return tb.String()
}

// CheckViolation is one baseline ratchet violation found by `./le doc coverage check`.
type CheckViolation struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// CheckReport is the structured answer of `./le doc coverage check`.
type CheckReport struct {
	BaselineFile    string           `json:"baseline-file"`
	BaselineEntries int              `json:"baseline-entries"`
	UncoveredCount  int              `json:"uncovered-count"`
	HasHeadBaseline bool             `json:"has-head-baseline"`
	Violations      []CheckViolation `json:"violations"`
	Summary         string           `json:"summary"`
}

// Text renders the baseline check verdict for a person.
func (r CheckReport) Text() string {
	var tb textbuf.Buffer
	for _, v := range r.Violations {
		tb.Str(v.Kind).Str(": ").Str(v.Path).Str(": ").Str(v.Message).Byte('\n')
	}
	tb.Str(r.Summary).Byte('\n')
	return tb.String()
}

// FailingPaths returns every existing repository-relative path named by
// CheckReport.Violations, deduplicated and in sorted order.
func (r CheckReport) FailingPaths() []string {
	seen := make(map[string]bool)
	var out []string
	for _, v := range r.Violations {
		if strings.Contains(v.Path, ":") {
			continue
		}
		if seen[v.Path] {
			continue
		}
		seen[v.Path] = true
		out = append(out, v.Path)
	}
	slices.Sort(out)
	return out
}

// UncoveredEntries derives the sorted, deduplicated baseline entry list from a
// coverage report: uncovered required subsystem directories, hard-uncovered
// production Go files, and uncovered registry entries not already represented
// by an uncovered subsystem directory.
func UncoveredEntries(report Report) (entries []string, subsystems, files, registries int) {
	seen := make(map[string]bool)
	uncoveredSubsystems := make(map[string]bool)

	for i := range report.Units {
		unit := &report.Units[i]
		if unit.Covered {
			continue
		}
		uncoveredSubsystems[unit.Dir] = true
		if !seen[unit.Dir] {
			seen[unit.Dir] = true
			subsystems++
		}
	}
	for _, file := range report.UncoveredFilePaths {
		if !seen[file] {
			seen[file] = true
			files++
		}
	}
	for _, reg := range report.Registries {
		if reg.Covered {
			continue
		}
		if reg.SubsystemDir != "" && uncoveredSubsystems[reg.SubsystemDir] {
			continue
		}
		key := reg.Kind + ":" + reg.Name
		if !seen[key] {
			seen[key] = true
			registries++
		}
	}

	entries = make([]string, 0, len(seen))
	for entry := range seen {
		entries = append(entries, entry)
	}
	slices.Sort(entries)
	return entries, subsystems, files, registries
}

// WriteBaseline recomputes coverage over root and atomically rewrites
// ai/doc-coverage-baseline.txt.
func WriteBaseline(root string) (BaselineWriteReport, error) {
	sources, err := RegistriesForRoot(root)
	if err != nil {
		return BaselineWriteReport{}, err
	}
	return WriteBaselineWithRegistries(root, sources)
}

// WriteBaselineWithRegistries recomputes coverage using sources and atomically
// writes ai/doc-coverage-baseline.txt.
func WriteBaselineWithRegistries(root string, sources RegistrySources) (BaselineWriteReport, error) {
	report, err := BuildReportWithRegistries(root, sources)
	if err != nil {
		return BaselineWriteReport{}, err
	}
	entries, subsystems, files, registries := UncoveredEntries(report)
	content := renderBaselineFile(entries)
	outPath := filepath.Join(root, filepath.FromSlash(docindex.CoverageBaselineRel))
	if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
		return BaselineWriteReport{}, fmt.Errorf("creating baseline directory: %w", err)
	}
	if err := derived.WriteAtomic(outPath, []byte(content)); err != nil {
		return BaselineWriteReport{}, fmt.Errorf("writing %s: %w", docindex.CoverageBaselineRel, err)
	}
	return BaselineWriteReport{
		File:       docindex.CoverageBaselineRel,
		Entries:    len(entries),
		Subsystems: subsystems,
		Files:      files,
		Registries: registries,
	}, nil
}

func renderBaselineFile(entries []string) string {
	var tb textbuf.Buffer
	tb.Str("# Shrink-only documentation coverage baseline.\n")
	tb.Str("# Generated by ./le doc coverage baseline write -- do not add entries by hand.\n")
	tb.Str("# Clear entries by adding a subsystem README.md + dedicated docs/architecture/ doc or // Design: header.\n")
	for _, entry := range entries {
		tb.Str(entry).Byte('\n')
	}
	return tb.String()
}

// CheckBaseline compares current uncovered subsystems, files, and registries
// against ai/doc-coverage-baseline.txt and HEAD:ai/doc-coverage-baseline.txt.
func CheckBaseline(root string) (CheckReport, error) {
	sources, err := RegistriesForRoot(root)
	if err != nil {
		return CheckReport{}, err
	}
	return CheckBaselineWithRegistries(root, sources)
}

// CheckBaselineWithRegistries runs the shrink-only baseline ratchet using
// explicit registry sources.
func CheckBaselineWithRegistries(root string, sources RegistrySources) (CheckReport, error) {
	report, err := BuildReportWithRegistries(root, sources)
	if err != nil {
		return CheckReport{}, err
	}
	currentEntries, _, _, _ := UncoveredEntries(report)
	currentSet := toStringSet(currentEntries)

	workingEntries, _, err := docindex.BaselineEntries(root)
	if err != nil {
		return CheckReport{}, err
	}
	workingSet := toStringSet(workingEntries)

	headEntries, hasHead, err := headBaselineEntries(root)
	if err != nil {
		return CheckReport{}, err
	}
	headSet := toStringSet(headEntries)

	var violations []CheckViolation

	// (a) Refuse any covered entry still listed in working-tree baseline.
	for _, entry := range workingEntries {
		if currentSet[entry] {
			continue
		}
		violations = append(violations, CheckViolation{
			Kind: violationCoveredInBaseline,
			Path: entry,
			Message: opererr.New(
				entry+" is now covered but still listed in "+docindex.CoverageBaselineRel,
				"the shrink-only baseline must drop covered entries so hooks switch to blocking once coverage reaches 100%",
				"./le doc coverage baseline write",
			).Error(),
		})
	}

	// (b) Refuse any uncovered entry absent from HEAD's baseline (or working
	// baseline when HEAD does not carry the baseline yet), and refuse dropping
	// a still-uncovered entry from the working-tree baseline while it remains
	// uncovered.
	for _, entry := range currentEntries {
		if hasHead {
			if headSet[entry] {
				if !workingSet[entry] {
					violations = append(violations, CheckViolation{
						Kind: violationMissingFromBaseline,
						Path: entry,
						Message: opererr.New(
							entry+" was removed from "+docindex.CoverageBaselineRel+" while still uncovered",
							"still-uncovered entries must remain in ai/doc-coverage-baseline.txt until they are documented",
							"cover "+entry+" or restore "+docindex.CoverageBaselineRel+" with ./le doc coverage baseline write",
						).Error(),
					})
				}
				continue
			}
			violations = append(violations, CheckViolation{
				Kind: violationNewUncovered,
				Path: entry,
				Message: opererr.New(
					entry+" is uncovered and was not in "+docindex.CoverageBaselineRel+" at HEAD",
					"new undocumented subsystems, plugins, or files are refused from day one",
					"add a subsystem README.md + dedicated docs/architecture/ doc or // Design: header, then run ./le doc coverage check",
				).Error(),
			})
			continue
		}
		if workingSet[entry] {
			continue
		}
		violations = append(violations, CheckViolation{
			Kind: violationNewUncovered,
			Path: entry,
			Message: opererr.New(
				entry+" is uncovered and absent from "+docindex.CoverageBaselineRel,
				"every uncovered subsystem, plugin, or file must be fixed or listed in the initial baseline",
				"add documentation for "+entry+" (or bootstrap the initial baseline with ./le doc coverage baseline write)",
			).Error(),
		})
	}

	// (c) Refuse any entry added to working-tree baseline that was absent at HEAD.
	if hasHead {
		for _, entry := range workingEntries {
			if headSet[entry] {
				continue
			}
			violations = append(violations, CheckViolation{
				Kind: violationBaselineGrowth,
				Path: entry,
				Message: opererr.New(
					entry+" was added to "+docindex.CoverageBaselineRel+" but was absent at HEAD",
					"ai/doc-coverage-baseline.txt is shrink-only and must never grow",
					"remove "+entry+" from "+docindex.CoverageBaselineRel+" and document it instead, then run ./le doc coverage check",
				).Error(),
			})
		}
	}

	summary := "documentation coverage baseline check passed"
	if len(violations) > 0 {
		var tb textbuf.Buffer
		summary = tb.Int(int64(len(violations))).Str(" documentation coverage violation(s)").String()
	}
	return CheckReport{
		BaselineFile:    docindex.CoverageBaselineRel,
		BaselineEntries: len(workingEntries),
		UncoveredCount:  len(currentEntries),
		HasHeadBaseline: hasHead,
		Violations:      violations,
		Summary:         summary,
	}, nil
}

// headBaselineEntries reads HEAD:ai/doc-coverage-baseline.txt from the git
// repository at root. When root is not a git repository or HEAD does not hold
// the baseline file yet, it returns (nil, false, nil).
func headBaselineEntries(root string) ([]string, bool, error) {
	// refuse-by-default: guards CheckBaselineWithRegistries -- non-git test
	// fixtures have no HEAD commit to compare against, so only working-tree
	// baseline checks apply there.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("inspecting .git under %s: %w", root, err)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, false, fmt.Errorf("resolving repository root %s: %w", root, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), baselineGitTimeout)
	defer cancel()

	spec := "HEAD:" + docindex.CoverageBaselineRel
	cmd := exec.CommandContext(ctx, "git", "-C", absRoot, "show", spec) //nolint:gosec // fixed git show query scoped to root
	cmd.Env = append(withoutBaselineGitEnv(os.Environ()), "GIT_CEILING_DIRECTORIES="+filepath.Dir(absRoot))
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, false, fmt.Errorf("reading %s: %w", spec, ctx.Err())
		}
		text := string(out)
		if isMissingGitObject(text) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("reading %s: %w: %s", spec, err, strings.TrimSpace(text))
	}
	return docindex.ParseBaselineText(string(out)), true, nil
}

func isMissingGitObject(stderr string) bool {
	if strings.Contains(stderr, "does not exist in") {
		return true
	}
	if strings.Contains(stderr, "exists on disk, but not in") {
		return true
	}
	if strings.Contains(stderr, "invalid object name") {
		return true
	}
	return strings.Contains(stderr, "not a valid object name")
}

func withoutBaselineGitEnv(environ []string) []string {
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

func toStringSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}
