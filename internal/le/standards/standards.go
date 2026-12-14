// Design: docs/contributing/spec-workflow.md -- governing standard path and prefix declarations
// Related: derive.go -- deriving governing standards from test carriers, READMEs, and lineage
//
// Package standards is a pure-leaf package owning the single declaration for
// standard requirement-ID prefixes, tracked standards/ path validation, and
// governing-standard derivation. It imports only the Go standard library,
// internal/core/textbuf, and internal/le/rfc/graph so spec tooling, read
// ledgers, hooks, and the RFC conformance package can share it without cycles.
package standards

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	standardsDir       = "standards"
	standardsPrefix    = "standards/"
	publisherRFC       = "rfc"
	publisherReference = "reference"
	dirShort           = "short"
	dirFull            = "full"
	dirDrafts          = "drafts"
	markdownSuffix     = ".md"
	textSuffix         = ".txt"
)

// RequirementPrefix answers the requirement-ID prefix for a summary stem:
// rfc7606 -> RFC7606, draft-foo-bar -> DRAFT-FOO-BAR,
// onie-nos-interface -> ONIE-NOS-INTERFACE.
func RequirementPrefix(stem string) string { return strings.ToUpper(stem) }

// ValidLedgerPath reports whether rel is a clean checkout-relative Markdown
// path or a tracked normative full-text path under standards/.
func ValidLedgerPath(rel string) bool {
	if !isCleanRelPath(rel) {
		return false
	}
	if strings.HasSuffix(rel, markdownSuffix) {
		return path.Base(rel) != markdownSuffix
	}
	return IsStandardsFullText(rel)
}

// IsStandardsFullText reports whether rel is a tracked normative full-text
// standard path: standards/rfc/full/<name>.txt,
// standards/rfc/drafts/<name>.txt, or standards/<publisher>/full/<name>.txt
// (excluding standards/reference/ and standards/rfc/declined/).
func IsStandardsFullText(rel string) bool {
	_, _, ok := FullTextStem(rel)
	return ok
}

// ContractStem extracts (publisher, stem, true) when document is a normative
// summary path matching standards/<publisher>/short/<stem>.md for any
// single-segment publisher other than reference (excluding
// standards/rfc/declined/).
func ContractStem(document string) (publisher, stem string, ok bool) {
	if !isCleanRelPath(document) {
		return "", "", false
	}
	rest, underStandards := strings.CutPrefix(document, standardsPrefix)
	if !underStandards {
		return "", "", false
	}
	pub, afterPub, hasPub := strings.Cut(rest, "/")
	if !hasPub {
		return "", "", false
	}
	if pub == "" {
		return "", "", false
	}
	if pub == publisherReference {
		return "", "", false
	}
	kind, file, hasKind := strings.Cut(afterPub, "/")
	if !hasKind {
		return "", "", false
	}
	if kind != dirShort {
		return "", "", false
	}
	if strings.ContainsRune(file, '/') {
		return "", "", false
	}
	name, isMD := strings.CutSuffix(file, markdownSuffix)
	if !isMD {
		return "", "", false
	}
	if name == "" {
		return "", "", false
	}
	return pub, name, true
}

// FullTextStem extracts (publisher, stem, true) when document is a tracked
// normative full-text path matching standards/rfc/full/<stem>.txt,
// standards/rfc/drafts/<stem>.txt, or standards/<publisher>/full/<stem>.txt
// (excluding standards/reference/, standards/rfc/declined/, XML drafts, and
// license sidecars).
func FullTextStem(document string) (publisher, stem string, ok bool) {
	if !isCleanRelPath(document) {
		return "", "", false
	}
	rest, underStandards := strings.CutPrefix(document, standardsPrefix)
	if !underStandards {
		return "", "", false
	}
	pub, afterPub, hasPub := strings.Cut(rest, "/")
	if !hasPub {
		return "", "", false
	}
	if pub == "" {
		return "", "", false
	}
	if pub == publisherReference {
		return "", "", false
	}
	kind, file, hasKind := strings.Cut(afterPub, "/")
	if !hasKind {
		return "", "", false
	}
	if strings.ContainsRune(file, '/') {
		return "", "", false
	}
	name, isTxt := strings.CutSuffix(file, textSuffix)
	if !isTxt {
		return "", "", false
	}
	if name == "" {
		return "", "", false
	}
	if pub == publisherRFC {
		if kind == dirFull {
			return pub, name, true
		}
		if kind == dirDrafts {
			return pub, name, true
		}
		return "", "", false
	}
	if kind != dirFull {
		return "", "", false
	}
	return pub, name, true
}

// ResolvePaths locates the existing regular summary and full-text files under
// root for (publisher, stem), confined strictly inside root. A missing summary
// or missing full text returns "" for that slot rather than failing.
func ResolvePaths(root, publisher, stem string) (summaryPath, fullTextPath string) {
	if root == "" {
		return "", ""
	}
	if !isSingleSegment(publisher) {
		return "", ""
	}
	if !isSingleSegment(stem) {
		return "", ""
	}
	if publisher == publisherReference {
		return "", ""
	}
	var tb textbuf.Buffer
	summaryCandidate := tb.Str(standardsPrefix).Str(publisher).Byte('/').Str(dirShort).Byte('/').
		Str(stem).Str(markdownSuffix).String()
	if regularFileInsideRoot(root, summaryCandidate) {
		summaryPath = summaryCandidate
	}
	if publisher == publisherRFC {
		fullCandidate := tb.Reset().Str(standardsPrefix).Str(publisherRFC).Byte('/').Str(dirFull).Byte('/').
			Str(stem).Str(textSuffix).String()
		if regularFileInsideRoot(root, fullCandidate) {
			return summaryPath, fullCandidate
		}
		draftCandidate := tb.Reset().Str(standardsPrefix).Str(publisherRFC).Byte('/').Str(dirDrafts).Byte('/').
			Str(stem).Str(textSuffix).String()
		if regularFileInsideRoot(root, draftCandidate) {
			return summaryPath, draftCandidate
		}
		return summaryPath, ""
	}
	fullCandidate := tb.Reset().Str(standardsPrefix).Str(publisher).Byte('/').Str(dirFull).Byte('/').
		Str(stem).Str(textSuffix).String()
	if regularFileInsideRoot(root, fullCandidate) {
		fullTextPath = fullCandidate
	}
	return summaryPath, fullTextPath
}

func regularFileInsideRoot(root, rel string) bool {
	if root == "" {
		return false
	}
	if !isCleanRelPath(rel) {
		return false
	}
	candidate := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(candidate)
	// refuse-by-default: guards ResolvePaths -- an absent, dangling, or unstatable candidate cannot be resolved as an existing standard file
	if err != nil {
		return false
	}
	if !info.Mode().IsRegular() {
		return false
	}
	inside, err := pathInsideRoot(root, candidate)
	// refuse-by-default: guards ResolvePaths -- a candidate whose symlink chain cannot be resolved inside root is rejected as absent
	if err != nil {
		return false
	}
	return inside
}

func pathInsideRoot(root, candidate string) (bool, error) {
	absRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, err
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(absRoot, resolved)
	if err != nil {
		return false, err
	}
	if rel == "." {
		return false, nil
	}
	if rel == ".." {
		return false, nil
	}
	var prefixBuf textbuf.Buffer
	parentPrefix := prefixBuf.Str("..").Byte(filepath.Separator).String()
	return !strings.HasPrefix(rel, parentPrefix), nil
}

func isCleanRelPath(rel string) bool {
	if rel == "" {
		return false
	}
	if strings.TrimSpace(rel) != rel {
		return false
	}
	if hasControlByte(rel) {
		return false
	}
	if strings.ContainsRune(rel, '\\') {
		return false
	}
	if strings.HasPrefix(rel, "/") {
		return false
	}
	cleaned := path.Clean(rel)
	if cleaned != rel {
		return false
	}
	if cleaned == "." {
		return false
	}
	if cleaned == ".." {
		return false
	}
	return !strings.HasPrefix(cleaned, "../")
}

func isSingleSegment(segment string) bool {
	if segment == "" {
		return false
	}
	if strings.TrimSpace(segment) != segment {
		return false
	}
	if hasControlByte(segment) {
		return false
	}
	if strings.ContainsAny(segment, "/\\") {
		return false
	}
	if segment == "." {
		return false
	}
	return segment != ".."
}

func hasControlByte(text string) bool {
	for index := range len(text) {
		ch := text[index]
		if ch < 0x20 {
			return true
		}
		if ch == 0x7f {
			return true
		}
	}
	return false
}
