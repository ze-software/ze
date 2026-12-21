// Design: docs/architecture/README.md -- the page format: a decision row binds the source files its commit changes
// Overview: decisionschange.go -- the change-set check over Design decisions rows
//
// decisionsbinding.go enforces two invariants on commits that add a
// `## Design decisions` row:
//  1. A new decision row MUST NOT be placed on a non-design page
//     (`docs/features/` or `docs/guide/`), because the pre-edit hook
//     (internal/le/hookruntime/sectionread.go) and spec derivation
//     (internal/le/spec/design/documents.go) ignore `<!-- source: -->` anchors
//     outside `docs/architecture/` and exclude those trees.
//  2. Every shipped Go or YANG source file changed in the same commit MUST be
//     bound to one of the pages where the commit added a decision row, either
//     by its `// Design:` header (for `.go`) or by a `<!-- source: -->` anchor
//     on a `docs/architecture/` page (for `.go` and `.yang`), so future edits
//     cannot bypass the decision.
package docconsistency

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

const (
	// architecturePagesTree is the docs subtree whose `<!-- source: -->`
	// anchors bind code edits and spec derivation (matches
	// internal/le/hookruntime/sectionread.go and
	// internal/le/spec/design/documents.go).
	architecturePagesTree = "docs/architecture/"

	goFileSuffix   = ".go"
	yangFileSuffix = ".yang"
)

// notDecisionPages are the documentation subtrees that hold operator guides
// and feature overviews rather than architecture design pages (matches
// notDesignPages in internal/le/spec/design/documents.go).
var notDecisionPages = []string{"docs/guide/", "docs/features/"}

// shippedSourceRoots are the product trees: the code of the shipped programs
// and every tree of this repository they import. It is the one declaration,
// read by two checks. A decision page added in a commit must bind the
// non-test, non-fixture Go and YANG files the commit changes in them, and the
// RFC citation check of internal/le/rfc judges the Go in them.
//
// TestShippedTreesHoldWhatShippedCodeImports compares it with the imports, so
// a tree the product starts to import cannot be left out.
var shippedSourceRoots = []string{
	"api/proto/",
	"cmd/ze/",
	"cmd/ze-installer/",
	"cmd/ze-serial-shell/",
	"internal/appliance/",
	"internal/component/",
	"internal/core/",
	"internal/exabgp/",
	"internal/graph/",
	"internal/install/",
	"internal/mrt/",
	"internal/plugins/",
	"internal/thirdparty/",
	"pkg/",
}

// ShippedSourceRoots answers the product trees, each a root-relative path that
// ends in a slash. The caller owns the slice it returns.
func ShippedSourceRoots() []string { return slices.Clone(shippedSourceRoots) }

// anchorPathRoots are the repository path prefixes recognized as full paths in
// `<!-- source: -->` comments. It is the one declaration: the anchor index of
// internal/le/doc/index/codetodocs.go reads it through HasAnchorPathRoot, so
// the binding check and the index split an anchor into the same paths.
//
// `third_party/` is a root because the files Ze keeps there (shell build
// scripts, Python, patches, vendored Go) carry no `// Design:` header the
// index reads, so an anchor is the only edge that can cover one of them.
// `website/` is a root for the same reason: its scripts, styles and data
// files (website/serve-website.sh among them) carry no such header either.
var anchorPathRoots = []string{
	"go.mod",
	"internal/",
	"cmd/",
	"pkg/",
	"test/",
	"standards/",
	"third_party/",
	"website/",
}

var (
	sourceAnchorRe     = regexp.MustCompile(`<!--\s*source:\s*(.+?)\s*-->`)
	sourceAnchorSepRe  = regexp.MustCompile(`\s+(?:--|-|\x{2014})\s+`)
	sourceLineSuffixRe = regexp.MustCompile(`:\d+$`)
)

// isNotDecisionPage reports whether page sits in a non-design documentation
// tree where `## Design decisions` rows are not derived for specs or anchored
// code.
func isNotDecisionPage(page string) bool {
	for _, prefix := range notDecisionPages {
		if strings.HasPrefix(page, prefix) {
			return true
		}
	}
	return false
}

// isShippedDecisionTarget reports whether filePath is a non-test, non-fixture
// shipped Go or YANG source file that must be bound to a decision page added
// in the same commit.
func isShippedDecisionTarget(filePath string) bool {
	if IsShippedGo(filePath) {
		return true
	}
	return strings.HasSuffix(filePath, yangFileSuffix) && isShippedNonFixture(filePath)
}

// IsShippedGo reports whether filePath, root-relative and slash-separated, is
// a Go file of a product tree that is neither a test nor a fixture.
func IsShippedGo(filePath string) bool {
	if !strings.HasSuffix(filePath, goFileSuffix) {
		return false
	}
	if strings.HasSuffix(filePath, "_test.go") {
		return false
	}
	return isShippedNonFixture(filePath)
}

// isShippedNonFixture reports whether filePath lies in a product tree and
// outside every testdata directory.
func isShippedNonFixture(filePath string) bool {
	if strings.Contains("/"+filePath, "/testdata/") {
		return false
	}
	return hasShippedSourceRoot(filePath)
}

// hasShippedSourceRoot reports whether filePath lives under one of
// shippedSourceRoots.
func hasShippedSourceRoot(filePath string) bool {
	for _, prefix := range shippedSourceRoots {
		if strings.HasPrefix(filePath, prefix) {
			return true
		}
	}
	return false
}

// isGeneratedGo reports whether text carries a standard generated-file banner
// in its leading comment header (before the first non-header line), so
// generated composition roots and YANG wrappers are not asked for hand-written
// `// Design:` headers while string literals inside code cannot spoof it.
func isGeneratedGo(text string) bool {
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if !headerLine(line) {
			return false
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "// Code generated ") {
			if strings.Contains(trimmed, "DO NOT EDIT") {
				return true
			}
		}
		if strings.HasPrefix(trimmed, "// DO NOT EDIT") {
			return true
		}
	}
	return false
}

// unboundDecisionSources checks that every shipped Go or YANG file carried by
// change is bound to at least one page in addedPages, either via a
// `// Design:` header (for `.go` files) or via a `<!-- source: -->` anchor on
// a `docs/architecture/` page (for `.go` and `.yang` files). It returns one
// finding line per unbound file.
func unboundDecisionSources(change changecheck.Change, addedPages []string) ([]string, error) {
	if len(addedPages) == 0 {
		return nil, nil
	}
	anchored := map[string]bool{}
	for _, page := range addedPages {
		if !strings.HasPrefix(page, architecturePagesTree) {
			continue
		}
		after, _, err := change.After(page)
		if err != nil {
			return nil, err
		}
		for anchoredPath := range sourceAnchorPaths(after) {
			anchored[anchoredPath] = true
		}
	}

	var unbound []string
	for _, filePath := range change.Paths {
		if !isShippedDecisionTarget(filePath) {
			continue
		}
		after, ok, err := change.After(filePath)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		isGo := strings.HasSuffix(filePath, goFileSuffix)
		if isGo {
			if isGeneratedGo(after) {
				continue
			}
		}
		if anchored[filePath] {
			continue
		}
		if isGo {
			if linksAnyDesignPage(after, addedPages) {
				continue
			}
		}
		unbound = append(unbound, filePath+": not bound to "+strings.Join(addedPages, ", "))
	}
	return unbound, nil
}

// linksAnyDesignPage reports whether a Go file's `// Design:` header names at
// least one page in pages.
func linksAnyDesignPage(text string, pages []string) bool {
	for _, link := range DesignHeader(text) {
		if slices.Contains(pages, link.Page) {
			return true
		}
	}
	return false
}

// sourceAnchorPaths extracts every normalized repository file path anchored by
// `<!-- source: ... -->` comments in markdown, matching the segment and
// relative-path rules of internal/le/doc/index/codetodocs.go.
func sourceAnchorPaths(markdown string) map[string]bool {
	out := map[string]bool{}
	for _, match := range sourceAnchorRe.FindAllStringSubmatch(markdown, -1) {
		if len(match) < 2 {
			continue
		}
		for rawSegment := range strings.SplitSeq(match[1], ";") {
			seg := strings.TrimSpace(rawSegment)
			if seg == "" {
				continue
			}
			parts := sourceAnchorSepRe.Split(seg, 2)
			segPaths := strings.TrimSpace(parts[0])
			lastDir := ""
			for token := range strings.SplitSeq(segPaths, ",") {
				part := strings.TrimSpace(token)
				if part == "" {
					continue
				}
				resolved := resolveAnchorPath(part, lastDir)
				if resolved == "" {
					continue
				}
				if HasAnchorPathRoot(part) {
					if dir, _, found := strings.CutLast(part, "/"); found {
						lastDir = dir
					}
				}
				clean := stripAnchorLineSuffix(resolved)
				if clean != "" {
					out[clean] = true
				}
			}
		}
	}
	return out
}

// resolveAnchorPath resolves a full path or a filename relative to lastDir.
func resolveAnchorPath(part, lastDir string) string {
	if HasAnchorPathRoot(part) {
		return part
	}
	if lastDir == "" {
		return ""
	}
	if strings.HasPrefix(part, "/") {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str(lastDir).Byte('/').Str(part).String()
}

// HasAnchorPathRoot reports whether part, a token of a `<!-- source: -->`
// comment, names a path from the repository root: it starts with one of
// anchorPathRoots. A token without one is relative to the previous full path's
// directory.
func HasAnchorPathRoot(part string) bool {
	for _, prefix := range anchorPathRoots {
		if strings.HasPrefix(part, prefix) {
			return true
		}
	}
	return false
}

// stripAnchorLineSuffix removes an optional trailing `:digits` line number
// from a source anchor path.
func stripAnchorLineSuffix(raw string) string {
	if !strings.ContainsRune(raw, ':') {
		return raw
	}
	return sourceLineSuffixRe.ReplaceAllString(raw, "")
}
