// Design: docs/architecture/core-design.md -- what the source-anchor index answers
// Overview: codetodocs.go -- the walk that fills this in
//
// codetodocs_report.go holds the RENDERING of ai/CODE-TO-DOCS.md and what
// `./le doc index check` answers.
//
// The payload carries the findings rather than a count of them, because a
// finding is what a reader acts on. One key holds rows, so the row operators
// act on the stale references.
//
// Both modes deliberately put IDENTICAL content in the index. The stale table
// appears only in the report. If check and update rendered different index
// content for one tree, the gate would stay stale after the generator ran.

package docindex

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
)

// StaleRef is one document line naming a code path that no longer exists.
type StaleRef struct {
	Path string `json:"path"`
	Doc  string `json:"doc"`
	Line int    `json:"line"`
}

// CodeReport is what the reverse index answers.
type CodeReport struct {
	File string `json:"file"`
	// Paths is how many code paths the anchors name, and Packages how many
	// directories they group into. Both are what the script prints.
	Paths    int `json:"paths"`
	Packages int `json:"packages"`
	// Website counts the website pages a check read. Paths and Packages count
	// the documentation index and leave them out. An update reads no website
	// page and answers none.
	Website *WebsiteReport `json:"website,omitempty"`
	// Stale names every anchor pointing at a path that no longer exists.
	Stale []StaleRef `json:"stale"`
	// Claims names every symbol an anchor names that its file neither declares
	// nor mentions.
	Claims []string `json:"claims"`
	// FileStale says the index file differs from its rendering from the tree.
	FileStale bool `json:"file-stale"`
	// Written says the index file was rewritten by this run.
	Written bool `json:"written"`
	// Generated says a check found no index file and wrote it. The file is
	// derived and untracked, so its absence is not staleness.
	Generated bool `json:"generated"`
}

// Text renders the verdict for a person, in the words the script prints and in
// its order. It ends in a newline.
func (r CodeReport) Text() string {
	var tb textbuf.Buffer

	if r.Written {
		tb.Str("wrote ").Str(r.File).Str(" (").Int(int64(r.Paths)).Str(" code paths, ").
			Int(int64(r.Packages)).Str(" packages)\n")
		return tb.String()
	}

	tb.Str("checked ").Int(int64(r.Paths)).Str(" code paths, ").
		Int(int64(r.Packages)).Str(" packages\n")
	if r.Website != nil {
		tb.Str("checked ").Int(int64(r.Website.Links)).Str(" source links in ").
			Int(int64(r.Website.Pages)).Str(" website pages\n")
	}
	if r.Generated {
		tb.Str("generated ").Str(r.File).Str("; it is derived and not tracked\n")
	}
	if r.FileStale {
		tb.Str("WARNING: ").Str(r.File).Str(" is stale -- run: ./le doc index update\n")
	}

	if len(r.Stale) > 0 {
		tb.Int(int64(len(r.Stale))).Str(" stale references (code path no longer exists)\n")
		tb.Str(r.staleLines())
	}
	if len(r.Claims) > 0 {
		tb.Int(int64(len(r.Claims))).Str(" anchor symbol(s) not declared where named\n")
		for _, claim := range r.Claims {
			tb.Str("  CLAIM: ").Str(claim).Byte('\n')
		}
	}
	if len(r.Stale) == 0 && len(r.Claims) == 0 {
		tb.Str("all references valid\n")
	}
	return tb.String()
}

// staleLines renders the stale references grouped by code path, naming three
// documents apiece and counting the rest.
func (r CodeReport) staleLines() string {
	byPath := map[string][]string{}
	for _, ref := range r.Stale {
		var tb textbuf.Buffer
		byPath[ref.Path] = append(byPath[ref.Path], tb.Str(ref.Doc).Byte(':').Int(int64(ref.Line)).String())
	}

	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	slices.Sort(paths)

	var tb textbuf.Buffer
	for _, path := range paths {
		refs := byPath[path]
		tb.Str("  MISSING: ").Str(path).Byte('\n')
		named := refs
		if len(named) > namedRefs {
			named = named[:namedRefs]
		}
		for _, ref := range named {
			tb.Str("           <- ").Str(ref).Byte('\n')
		}
		if len(refs) > namedRefs {
			tb.Str("           ... and ").Int(int64(len(refs) - namedRefs)).Str(" more\n")
		}
	}
	return tb.String()
}

// renderCodeIndex answers the bytes of ai/CODE-TO-DOCS.md for one index.
//
// The renderer groups entries by package directory, which is how a code editor
// searches. A package with at most three files uses bullets. A larger package
// uses a table because a two-row table costs more to read than it saves.
//
// BOTH shapes print the full path from the checkout root. The table shape
// printed the basename until 2026-09-11, which made the page a rendering a
// reader could not invert: `grep resolve.go` answered five rows from five
// packages with no path on any of them, and the page's own reader had to join
// each row to the package heading above it to guess the path back. The two
// shapes differ in layout and never in what they state.
func renderCodeIndex(index codeIndex) string {
	var tb textbuf.Buffer
	tb.Str("# Code to Documentation Index\n\n")
	tb.Str("<!-- GENERATED by ./le doc index update -- do not edit -->\n")
	tb.Str("<!-- Regenerate: ./le doc index update -->\n\n")
	tb.Str("Built from the union of doc `<!-- source: -->` anchors and Go `// Design:`\n")
	tb.Str("headers. The exact mirror of `ai/DOCS-TO-CODE.md`.\n\n")

	byPackage := groupByPackage(index)
	packages := make([]string, 0, len(byPackage))
	for pkg := range byPackage {
		packages = append(packages, pkg)
	}
	slices.Sort(packages)

	for _, pkg := range packages {
		files := byPackage[pkg]
		paths := make([]string, 0, len(files))
		allDocs := map[string]bool{}
		for path, docs := range files {
			paths = append(paths, path)
			for doc := range docs {
				allDocs[doc] = true
			}
		}
		slices.Sort(paths)

		tb.Str("## `").Str(pkg).Str("/`\n\n")

		if len(files) <= namedInline {
			for _, path := range paths {
				tb.Str("- `").Str(path).Str("` -> ").Str(quotedList(sortedKeys(files[path]))).Byte('\n')
			}
			tb.Byte('\n')
			continue
		}

		tb.Str("Files: ").Int(int64(len(files))).Str(" | Docs: ").Str(quotedList(sortedKeys(allDocs))).Byte('\n')
		tb.Str("\n| File | Docs |\n|------|------|\n")
		for _, path := range paths {
			tb.Str("| `").Str(path).Str("` | ").Str(quotedList(sortedKeys(files[path]))).Str(" |\n")
		}
		tb.Byte('\n')
	}

	// The script joins lines with "\n" and writes no trailing newline. Thus, the
	// file ends with the blank line after the final package. This port preserves
	// that output byte for byte for the comparison.
	return strings.TrimSuffix(tb.String(), "\n")
}

// groupByPackage inverts the index into package -> clean code path -> documents.
// Trailing `:line` suffixes on anchored paths are stripped so rendered rows
// match ai/DOCS-TO-CODE.md and DocumentsByPath.
func groupByPackage(index codeIndex) map[string]map[string]map[string]bool {
	byPackage := map[string]map[string]map[string]bool{}
	for path, refs := range index.Refs {
		clean := lineSuffixRe.ReplaceAllString(path, "")
		pkg := packageDir(clean)
		if byPackage[pkg] == nil {
			byPackage[pkg] = map[string]map[string]bool{}
		}
		if byPackage[pkg][clean] == nil {
			byPackage[pkg][clean] = map[string]bool{}
		}
		for _, ref := range refs {
			byPackage[pkg][clean][ref.Doc] = true
		}
	}
	return byPackage
}

// sortedKeys answers a set's members in order.
func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// quotedList renders a comma-separated list of backquoted names.
func quotedList(names []string) string {
	var tb textbuf.Buffer
	for i, name := range names {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Byte('`').Str(name).Byte('`')
	}
	return tb.String()
}

// CheckCodeIndex judges the anchors of one tree, in its documentation and in
// its website pages. It writes nothing.
func CheckCodeIndex(root string) (CodeReport, error) {
	index, err := buildCodeIndex(root)
	if err != nil {
		return CodeReport{}, err
	}
	report := judgeAnchors(root, index)
	if err := judgeWebsite(root, &report); err != nil {
		return CodeReport{}, err
	}
	return report, nil
}

// CheckCodeIndexFile judges the anchors of one tree, as CheckCodeIndex does,
// and compares ai/CODE-TO-DOCS.md with its merged rendering from the tree, as
// Check does for ai/DOCS-TO-CODE.md.
//
// Anchor validation runs BEFORE mergeDesignEdges so Line: 0 design-header edges
// are never misreported as stale anchors.
//
// The index is generated and gitignored, so a clean checkout holds none. An
// absent file is WRITTEN and reported as generated, never as stale. A present
// file that cannot be read is an error: treating it as absent would rewrite a
// file this run cannot judge.
func CheckCodeIndexFile(root string) (CodeReport, error) {
	index, err := buildCodeIndex(root)
	if err != nil {
		return CodeReport{}, err
	}
	report := judgeAnchors(root, index)
	if err := judgeWebsite(root, &report); err != nil {
		return CodeReport{}, err
	}

	if err := mergeDesignEdges(root, &index); err != nil {
		return CodeReport{}, err
	}
	counts := codeCounts(index)
	report.Paths = counts.Paths
	report.Packages = counts.Packages

	content := renderCodeIndex(index)
	out := filepath.Join(root, filepath.FromSlash(CodeOutputRel))
	current, err := os.ReadFile(out) //nolint:gosec // the index of the tree the caller named
	if errors.Is(err, os.ErrNotExist) {
		if err := derived.WriteAtomic(out, []byte(content)); err != nil {
			return CodeReport{}, err
		}
		report.Generated = true
		return report, nil
	}
	if err != nil {
		return CodeReport{}, err
	}
	report.FileStale = string(current) != content
	return report, nil
}

// judgeAnchors answers the counts of one index, every anchor that names a path
// the tree no longer holds, and every symbol an anchor names that its file
// does not declare.
func judgeAnchors(root string, index codeIndex) CodeReport {
	report := codeCounts(index)
	for _, path := range sortedRefPaths(index) {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err == nil {
			continue
		}
		for _, ref := range index.Refs[path] {
			report.Stale = append(report.Stale, StaleRef{Path: path, Doc: ref.Doc, Line: ref.Line})
		}
	}
	report.Claims = checkAnchors(root, index.Anchors)
	return report
}

// AnchorClaim is one page's anchored claim about one code path: where the claim
// is written, and the symbols it names.
//
// Symbols is what makes a claim answerable. An anchor naming `Sym` is a claim
// about `Sym`, so an edit elsewhere in the same file leaves it true.
type AnchorClaim struct {
	Doc     string   `json:"doc"`
	Line    int      `json:"line"`
	Symbols []string `json:"symbols"`
}

// ClaimsByPath answers, for each code path a page anchors, every claim written
// about it. It reads the tree, not the generated ai/CODE-TO-DOCS.md, so a
// caller judging an uncommitted change sees the anchors as they stand.
//
// This is the same walk CheckCodeIndex reads. That check asks whether an anchor
// still resolves; a caller of this asks the opposite question, which page a
// changed symbol owes an edit to.
func ClaimsByPath(root string) (map[string][]AnchorClaim, error) {
	index, err := buildCodeIndex(root)
	if err != nil {
		return nil, err
	}
	return claimsByPath(index), nil
}

// claimsByPath groups the claims of one index by the code path they are about.
func claimsByPath(index codeIndex) map[string][]AnchorClaim {
	claims := make(map[string][]AnchorClaim, len(index.Refs))
	for _, anchor := range index.Anchors {
		symbols := anchorSymbolTokens(anchor.Descrip)
		for _, path := range anchor.Paths {
			clean := lineSuffixRe.ReplaceAllString(path, "")
			claims[clean] = append(claims[clean], AnchorClaim{Doc: anchor.Doc, Line: anchor.Line, Symbols: symbols})
		}
	}
	return claims
}

// UpdateCodeIndex rewrites ai/CODE-TO-DOCS.md from the merged bidirectional
// edge graph of the tree.
func UpdateCodeIndex(root string) (CodeReport, error) {
	index, err := buildCodeIndex(root)
	if err != nil {
		return CodeReport{}, err
	}
	if err := mergeDesignEdges(root, &index); err != nil {
		return CodeReport{}, err
	}

	out := filepath.Join(root, filepath.FromSlash(CodeOutputRel))
	if err := derived.WriteAtomic(out, []byte(renderCodeIndex(index))); err != nil {
		return CodeReport{}, err
	}

	report := codeCounts(index)
	report.Written = true
	return report, nil
}

// codeCounts answers the two numbers both modes print, deduplicating `:line`
// suffixes so counts match the rows rendered in ai/CODE-TO-DOCS.md.
func codeCounts(index codeIndex) CodeReport {
	paths := map[string]bool{}
	packages := map[string]bool{}
	for path := range index.Refs {
		clean := lineSuffixRe.ReplaceAllString(path, "")
		paths[clean] = true
		packages[packageDir(clean)] = true
	}
	return CodeReport{File: CodeOutputRel, Paths: len(paths), Packages: len(packages)}
}

// sortedRefPaths answers every code path the anchors name, in order.
func sortedRefPaths(index codeIndex) []string {
	paths := make([]string, 0, len(index.Refs))
	for path := range index.Refs {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths
}
