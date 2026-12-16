// Design: docs/contributing/navigating-the-code.md -- subsystem README and design-doc read gates
// Overview: docsread.go -- registered pre-edit, Bash, and subagent doc-read checks
//
// docsread_paths.go holds coverage resolution, plan/brief repository path
// extraction, rollout mode selection, ledger/citation matching, and STE
// message formatters shared by writeDocsCovered, writeDocsRead, and
// agentDocsRead.
package hookruntime

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
)

const (
	docsBlockedLabel       = "BLOCKED:"
	docsWarnLabel          = "WARN:"
	docsBaselineSwitchNote = "This becomes a refusal when ./le doc coverage report shows no uncovered subsystem or file."
	docsSessionFixLine     = "Set CLAUDE_CODE_SESSION_ID to the parent session id, then try again."
	docsRuleRef            = "ai/rules/documentation.md"
	docsReadmeName         = "README.md"
	docsArchPrefix         = "docs/architecture/"
	docsDraftPrefix        = "test/draft/"
	docsCodeGenMarker      = "Code generated"
	docsGenGoSuffix        = "_gen.go"
	docsGoExt              = ".go"
	docsTestGoSuffix       = "_test.go"
	docsDocGoName          = "doc.go"
	docsTemplExt           = ".templ"
	docsShExt              = ".sh"
	internalDirSegment     = "internal"
)

// docsGateOutcome holds the rollout mode (warn while baseline is non-empty,
// block once empty) resolved once from ai/doc-coverage-baseline.txt.
type docsGateOutcome struct {
	code       int
	label      string
	switchNote string
}

// docsPathUnread groups unread required pages and optional advisory pages under
// one referenced repository path for plan-write verdicts.
type docsPathUnread struct {
	path     string
	unread   []string
	advisory []string
}

// docsBriefGap records missing spawner reads and missing prompt citations for
// one repository path referenced in a subagent brief.
type docsBriefGap struct {
	path    string
	unread  []string
	uncited []string
}

var (
	// strikethroughSpan matches markdown strikethrough spans (`~~...~~`) so
	// struck-out paths in plan prose are not treated as active references.
	strikethroughSpan = regexp.MustCompile(`~~[^~]*~~`)

	// docsSourcePrefixes are the repository trees where a not-yet-created path
	// named in a plan or subagent brief is resolved via its nearest existing
	// ancestor directory.
	docsSourcePrefixes = [...]string{"internal/", "cmd/", "pkg/", "test/"}
)

// resolveDocsGateMode inspects ai/doc-coverage-baseline.txt under root to pick
// warning mode (exit 1) when the baseline holds entries or blocking mode
// (exit 2) when empty or absent.
func resolveDocsGateMode(root string) (docsGateOutcome, error) {
	_, hasEntries, err := docindex.BaselineEntries(root)
	if err != nil {
		return docsGateOutcome{}, err
	}
	if hasEntries {
		return docsGateOutcome{
			code:       1,
			label:      docsWarnLabel,
			switchNote: docsBaselineSwitchNote,
		}, nil
	}
	return docsGateOutcome{
		code:  2,
		label: docsBlockedLabel,
	}, nil
}

// docsHeaderLine formats line 1 of a docs gate verdict, applying ANSI bold red
// or bold yellow only when slogutil.UseColor(os.Stderr) enables terminal color.
func docsHeaderLine(code int, text string) string {
	if !slogutil.UseColor(os.Stderr) {
		return text
	}
	if code == 1 {
		return yellow + bold + text + reset
	}
	return red + bold + text + reset
}

// docsBaselineErrorVerdict builds a fail-closed verdict when
// ai/doc-coverage-baseline.txt exists but cannot be read.
func docsBaselineErrorVerdict(root string, err error) *verdict {
	var tb textbuf.Buffer
	tb.Str(docsHeaderLine(2, docsBlockedLabel+" could not read "+docindex.CoverageBaselineRel+": "+err.Error())).Byte('\n')
	tb.Str("  Why: the doc-read gate reads ").Str(docindex.CoverageBaselineRel).Str(" to decide warn vs block mode and fails closed on read errors.\n")
	tb.Str("  Fix: make ").Str(filepath.Join(root, filepath.FromSlash(docindex.CoverageBaselineRel))).Str(" readable, or regenerate it with ./le doc coverage baseline write, then try again.\n")
	tb.Str("  ").Str(docsRuleRef)
	return &verdict{2, tb.String()}
}

// docsGateErrorVerdict builds a fail-closed verdict for an operational failure
// inside the docs gate, honoring the rollout mode when the baseline is readable.
func docsGateErrorVerdict(root, problem, fix string) *verdict {
	mode, err := resolveDocsGateMode(root)
	if err != nil {
		mode = docsGateOutcome{code: 2, label: docsBlockedLabel}
	}
	var tb textbuf.Buffer
	tb.Str(docsHeaderLine(mode.code, mode.label+" "+problem)).Byte('\n')
	tb.Str("  Why: the doc-read gate fails closed when required documentation metadata cannot be inspected.\n")
	tb.Str("  Fix: ").Str(fix).Byte('\n')
	if mode.switchNote != "" {
		tb.Str("  ").Str(mode.switchNote).Byte('\n')
	}
	tb.Str("  ").Str(docsRuleRef)
	return &verdict{mode.code, tb.String()}
}

// missingDocsSessionVerdict returns the fail-closed verdict when no usable
// session/agent fingerprint can be resolved to locate the doc-read ledger.
func missingDocsSessionVerdict(mode docsGateOutcome, subject string) *verdict {
	var tb textbuf.Buffer
	tb.Str(docsHeaderLine(mode.code, mode.label+" cannot resolve this session id to check doc reads for "+subject+".")).Byte('\n')
	tb.Str("  Why: the doc-read gate tracks reads per agent under tmp/session/.doc-read-<fingerprint> and fails closed without a usable session id.\n")
	tb.Str("  Fix: ").Str(docsSessionFixLine).Byte('\n')
	if mode.switchNote != "" {
		tb.Str("  ").Str(mode.switchNote).Byte('\n')
	}
	tb.Str("  ").Str(docsRuleRef)
	return &verdict{mode.code, tb.String()}
}

// isDocsCodeTarget reports whether rel (checkout-relative slash path) is a code
// file subject to writeDocsCovered and writeDocsRead.
func isDocsCodeTarget(rel string) bool {
	if !isDocsCodeExt(rel) {
		return false
	}
	if strings.HasPrefix(rel, docsDraftPrefix) {
		return false
	}
	return !inSkippedDocDir(rel)
}

// isDocsCodeExt reports whether rel carries one of the code file extensions
// governed by the documentation coverage and read gates (.go, .yang, .templ,
// .ci, .et, .wb, .sh).
func isDocsCodeExt(rel string) bool {
	if codeFile(rel) {
		return true
	}
	if functionalTestFormat(rel) {
		return true
	}
	return path.Ext(rel) == docsShExt
}

// inSkippedDocDir reports whether any ancestor directory of rel is skipped by
// docindex.SkipsDir (vendor, tmp, testdata, node_modules, dot-dirs, cache).
func inSkippedDocDir(rel string) bool {
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if docindex.SkipsDir(dir) {
			return true
		}
	}
	return false
}

// isGeneratedGoTarget reports whether a Go edit targets a generated file (by
// `_gen.go` suffix or a leading `Code generated` marker on disk or in a Write
// payload). Generated Go files owe no doc reads; writeGenerated handles them.
func isGeneratedGoTarget(ctx context, root, rel string) bool {
	if !strings.HasSuffix(rel, docsGoExt) {
		return false
	}
	if strings.HasSuffix(rel, docsGenGoSuffix) {
		return true
	}
	if ctx.tool == toolWrite {
		firstLine, _, _ := strings.Cut(stringInput(ctx.input, "content"), "\n")
		if strings.Contains(firstLine, docsCodeGenMarker) {
			return true
		}
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	file, err := os.Open(abs) //nolint:gosec // checkout-relative path validated by gatedCheckout
	// refuse-by-default: guards writeDocsCovered -- an absent or unreadable file is not exempted as generated
	if err != nil {
		return false
	}
	defer file.Close() //nolint:errcheck // read-only first-line inspection
	reader := bufio.NewReader(file)
	firstLine, err := reader.ReadString('\n')
	// refuse-by-default: guards writeDocsCovered -- an unreadable file header is not exempted as generated
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	return strings.Contains(firstLine, docsCodeGenMarker)
}

// resolveCodePathCoverage computes coverage for a code file being written or
// edited. For non-test, non-doc.go, non-generated .go files whose proposed
// content can be constructed, it replaces DeclaredPages from the proposed
// // Design: header and restricts AnchorPages for not-yet-existing files to
// exact-path and own-directory anchors (never inheriting ancestor anchors or
// sibling // Design: headers). For .templ files, it replaces DeclaredPages
// only when the proposed text carries valid // Design: links, otherwise
// retaining CoveringPagesWithCache's own-dir anchor or nearest enclosing
// package fallback. In both cases it rebuilds RequiredPages and recomputes
// Covered and Class through docindex.BuildRequiredPages and
// docindex.ClassifyPathCoverage. A _test.go file goes to
// newTestFileCoverage.
func resolveCodePathCoverage(
	ctx context,
	checkout documentCheckout,
	rel string,
	anchored map[string][]string,
	readmes map[string]docindex.SubsystemReadme,
) (docindex.PathCoverage, error) {
	if anchored == nil {
		var err error
		anchored, err = docindex.AnchoredDocumentsByPath(checkout.root)
		if err != nil {
			return docindex.PathCoverage{}, err
		}
	}
	cov, err := resolvePathCoverage(checkout.root, rel, anchored, readmes)
	if err != nil {
		return docindex.PathCoverage{}, err
	}
	ext := path.Ext(rel)
	if ext != docsGoExt && ext != docsTemplExt {
		return cov, nil
	}
	if strings.HasSuffix(rel, docsTestGoSuffix) {
		return newTestFileCoverage(ctx, checkout.root, rel, cov)
	}
	if path.Base(rel) == docsDocGoName {
		return cov, nil
	}
	if isGeneratedGoTarget(ctx, checkout.root, rel) {
		return cov, nil
	}
	proposed, ok := proposedEditContent(ctx)
	// refuse-by-default: guards checkCodeDocsRead -- an Edit whose old_string does not match keeps on-disk coverage
	if !ok {
		return cov, nil
	}
	proposedDeclared := validatedDesignPages(checkout.root, proposed)
	includeAnchors := false
	if ext == docsTemplExt {
		if len(proposedDeclared) > 0 {
			cov.DeclaredPages = proposedDeclared
		} else if len(cov.AnchorPages) > 0 {
			includeAnchors = true
		}
	} else {
		cov.DeclaredPages = proposedDeclared
		abs := filepath.Join(checkout.root, filepath.FromSlash(rel))
		if _, statErr := os.Stat(abs); errors.Is(statErr, fs.ErrNotExist) {
			cov.AnchorPages = ownPathAnchorPages(checkout.root, rel, anchored)
		} else if statErr != nil {
			return docindex.PathCoverage{}, statErr
		}
	}
	cov.RequiredPages = docindex.BuildRequiredPages(
		cov.SubsystemReadme, cov.PrimaryDesignDoc, cov.DeclaredPages, cov.AnchorPages, includeAnchors,
	)
	cov.Covered, cov.Class = docindex.ClassifyPathCoverage(rel, cov)
	return cov, nil
}

// newTestFileCoverage adds the proposed // Design: pages of a _test.go file
// the Write creates to the coverage docindex gave it. docindex covers a test
// file by its own header together with its stem file's pages, or else the
// pages of its package's production files; a file not yet on disk has no own
// header there, so in a package that holds only tests (internal/le/site/
// browsertest) a new test file was hard uncovered whatever its header named.
// The proposed header adds pages and drops none, so the new file is covered as
// it will be once written. An existing test file keeps its on-disk coverage,
// as before: its stem file and package still cover it, and an edit that
// rewrites its header changes no page they give it.
func newTestFileCoverage(ctx context, root, rel string, cov docindex.PathCoverage) (docindex.PathCoverage, error) {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	_, statErr := os.Stat(abs)
	if statErr == nil {
		return cov, nil
	}
	if !errors.Is(statErr, fs.ErrNotExist) {
		return docindex.PathCoverage{}, statErr
	}
	proposed, ok := proposedEditContent(ctx)
	// refuse-by-default: guards writeDocsCovered -- a proposal that cannot be built adds no page, so the file keeps the coverage docindex gave it
	if !ok {
		return cov, nil
	}
	for _, page := range validatedDesignPages(root, proposed) {
		if !slices.Contains(cov.DeclaredPages, page) {
			cov.DeclaredPages = append(cov.DeclaredPages, page)
		}
	}
	cov.RequiredPages = docindex.BuildRequiredPages(
		cov.SubsystemReadme, cov.PrimaryDesignDoc, cov.DeclaredPages, cov.AnchorPages, false,
	)
	cov.Covered, cov.Class = docindex.ClassifyPathCoverage(rel, cov)
	return cov, nil
}

// codeEditOwedPages returns the pages a code edit of rel owes and the
// candidates its refusal lists as advisory. A production file owes
// cov.RequiredPages, which resolveCodePathCoverage narrowed to its own
// // Design: header, and lists its anchor pages. A _test.go file owes what a
// production file of its package owes: the subsystem README.md, the primary
// design doc, and the pages its own // Design: header names. docindex gives a
// test file its stem file's pages too, or, with no stem file, the pages every
// production file of the package declares; for the BGP reactor that union is
// some 44 cross-cutting pages. Those stay in cov for writeDocsCovered, and here
// they join the anchor pages as advisory.
func codeEditOwedPages(ctx context, root, rel string, cov docindex.PathCoverage) (required, candidates []string) {
	if !strings.HasSuffix(rel, docsTestGoSuffix) {
		return cov.RequiredPages, cov.AnchorPages
	}
	candidates = slices.Concat(cov.DeclaredPages, cov.AnchorPages)
	proposed, ok := proposedEditContent(ctx)
	// An Edit whose old_string does not match keeps the on-disk coverage, as
	// resolveCodePathCoverage does for a production file.
	if !ok {
		return cov.RequiredPages, candidates
	}
	own := validatedDesignPages(root, proposed)
	required = docindex.BuildRequiredPages(cov.SubsystemReadme, cov.PrimaryDesignDoc, own, nil, false)
	return required, candidates
}

// validatedDesignPages extracts deduplicated, checkout-contained regular file
// paths from // Design: headers in content.
func validatedDesignPages(root, content string) []string {
	var pages []string
	for _, link := range docconsistency.DesignHeader(content) {
		cleaned := path.Clean(filepath.ToSlash(link.Page))
		if !insideRoot(cleaned) {
			continue
		}
		target := filepath.Join(root, filepath.FromSlash(cleaned))
		if !regularFileInsideRoot(root, target) {
			continue
		}
		if !slices.Contains(pages, cleaned) {
			pages = append(pages, cleaned)
		}
	}
	return pages
}

// ownPathAnchorPages returns sorted, existing anchor pages targeting rel
// directly or its own directory (never an ancestor directory).
func ownPathAnchorPages(root, rel string, anchored map[string][]string) []string {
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
			if seen[doc] {
				continue
			}
			if !regularFileInsideRoot(root, filepath.Join(root, filepath.FromSlash(doc))) {
				continue
			}
			seen[doc] = true
		}
	}
	addKey(rel)
	dir := path.Dir(rel)
	if dir != "" && dir != "." {
		addKey(dir)
		addKey(dir + "/")
	}
	if len(seen) == 0 {
		return nil
	}
	pages := make([]string, 0, len(seen))
	for doc := range seen {
		pages = append(pages, doc)
	}
	slices.Sort(pages)
	return pages
}

// proposedEditContent returns the resulting file text for Write, Edit, or
// MultiEdit, reading the existing file on disk when reconstructing Edit or
// MultiEdit.
func proposedEditContent(ctx context) (string, bool) {
	if ctx.tool == toolWrite {
		return stringInput(ctx.input, "content"), true
	}
	current, err := os.ReadFile(absolutePath(ctx)) //nolint:gosec // edit hook reads the target path it was invoked on
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	return proposedSpec(ctx, string(current))
}

// resolvePathCoverage calls docindex.CoveringPagesWithCache (or CoveringPages
// when anchored is nil) and, when a non-required code subtree (such as
// internal/le/<area>/, cmd/<name>/, or pkg/<name>/) carries a local README.md
// on disk, parses it so its README.md and declared primary design doc are
// included in RequiredPages.
func resolvePathCoverage(
	root, rel string,
	anchored map[string][]string,
	readmes map[string]docindex.SubsystemReadme,
) (docindex.PathCoverage, error) {
	var (
		cov docindex.PathCoverage
		err error
	)
	if anchored == nil {
		cov, err = docindex.CoveringPages(root, rel)
	} else {
		cov, err = docindex.CoveringPagesWithCache(root, rel, anchored, readmes)
	}
	if err != nil {
		return docindex.PathCoverage{}, err
	}
	if cov.SubsystemReadme != "" {
		return cov, nil
	}
	if cov.SubsystemDir != "" {
		return cov, nil
	}
	readmeRel, subDir, found := findLocalCodeReadme(root, rel)
	// refuse-by-default: guards checkPlanDocsRead -- a path without an optional local README keeps docindex coverage
	if !found {
		return cov, nil
	}
	parsed, ok := readmes[readmeRel]
	if !ok {
		parsed, err = docindex.ParseSubsystemReadme(root, readmeRel)
		if err != nil {
			return docindex.PathCoverage{}, err
		}
		if readmes != nil {
			readmes[readmeRel] = parsed
		}
	}
	cov.SubsystemDir = subDir
	cov.SubsystemReadme = readmeRel
	cov.ReadmeProblems = parsed.Problems
	if parsed.PrimaryDesignDoc != "" {
		cov.PrimaryDesignDoc = parsed.PrimaryDesignDoc
	}
	cov.RequiredPages = prependUniquePages(cov.RequiredPages, cov.SubsystemReadme, cov.PrimaryDesignDoc)
	if !cov.Covered && cov.PrimaryDesignDoc != "" && len(cov.ReadmeProblems) == 0 {
		if cov.Class == docindex.CoverageClassCoreDesignOnly {
			cov.Covered = true
		}
	}
	return cov, nil
}

// findLocalCodeReadme walks up from rel inside a code tree (internal/, cmd/,
// pkg/) looking for an existing local README.md below the repository root.
func findLocalCodeReadme(root, rel string) (readmeRel, subDir string, found bool) {
	if !anyPrefix(rel, "internal/", "cmd/", "pkg/") {
		return "", "", false
	}
	cur := rel
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || !info.IsDir() {
		cur = path.Dir(rel)
	}
	for cur != "." && cur != "/" {
		if !strings.Contains(cur, "/") {
			break
		}
		candidate := cur + "/" + docsReadmeName
		if regularFileInsideRoot(root, filepath.Join(root, filepath.FromSlash(candidate))) {
			return candidate, cur, true
		}
		next := path.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return "", "", false
}

// prependUniquePages returns head entries (skipping empty strings) followed by
// existing entries, deduplicated in first-seen order.
func prependUniquePages(existing []string, head ...string) []string {
	out := make([]string, 0, len(head)+len(existing))
	for _, page := range head {
		if page == "" {
			continue
		}
		if slices.Contains(out, page) {
			continue
		}
		out = append(out, page)
	}
	for _, page := range existing {
		if page == "" {
			continue
		}
		if slices.Contains(out, page) {
			continue
		}
		out = append(out, page)
	}
	return out
}

// pageIsRead reports whether page is recorded for ctx in either the per-agent
// markdown read ledger or the per-agent whole-read marker.
func pageIsRead(ctx context, checkout documentCheckout, ledger map[string]bool, page string) bool {
	if ledger[checkout.markerKey(page)] {
		return true
	}
	marker := documentReadMarker(ctx, checkout, page)
	if marker == "" {
		return false
	}
	return recorded(marker)
}

// collectUnreadPages returns the subset of required pages not yet recorded as
// read in ctx's ledger or whole-read markers.
func collectUnreadPages(ctx context, checkout documentCheckout, ledger map[string]bool, required []string) []string {
	var unread []string
	for _, page := range required {
		if pageIsRead(ctx, checkout, ledger, page) {
			continue
		}
		unread = append(unread, page)
	}
	return unread
}

// collectAdvisoryPages returns the candidate pages not already listed in
// required, each once, in first-seen order. A code edit passes its anchor
// pages; a plan edit passes the declared // Design: pages and the anchor pages.
func collectAdvisoryPages(candidates, required []string) []string {
	var advisory []string
	for _, page := range candidates {
		if slices.Contains(required, page) {
			continue
		}
		if slices.Contains(advisory, page) {
			continue
		}
		advisory = append(advisory, page)
	}
	return advisory
}

// collectUncitedPages returns required pages that are not named as a path
// reference in prompt.
func collectUncitedPages(prompt string, checkout documentCheckout, required []string) []string {
	var uncited []string
	for _, page := range required {
		if promptMentionsPath(prompt, page) {
			continue
		}
		if checkout.label != "" && promptMentionsPath(prompt, checkout.name(page)) {
			continue
		}
		uncited = append(uncited, page)
	}
	return uncited
}

// promptMentionsPath reports whether prompt names target as a bounded path
// token (allowing leading `/` for absolute paths or `./`, allowing a trailing
// sentence-ending `.` not followed by a path-ident byte, and rejecting a prefix
// match against a longer filename such as `README.md.bak`).
func promptMentionsPath(prompt, target string) bool {
	if target == "" {
		return false
	}
	search := prompt
	for {
		idx := strings.Index(search, target)
		if idx < 0 {
			return false
		}
		beforeOK := idx == 0 || !isPathIdentBefore(search[idx-1])
		end := idx + len(target)
		afterOK := isPathBoundaryAfter(search, end)
		if beforeOK && afterOK {
			return true
		}
		search = search[idx+1:]
	}
}

func isPathIdentBefore(ch byte) bool {
	if ch >= 'a' && ch <= 'z' {
		return true
	}
	if ch >= 'A' && ch <= 'Z' {
		return true
	}
	if ch >= '0' && ch <= '9' {
		return true
	}
	return ch == '_' || ch == '-'
}

func isPathIdentAfter(ch byte) bool {
	if isPathIdentBefore(ch) {
		return true
	}
	return ch == '/'
}

func isPathBoundaryAfter(text string, end int) bool {
	if end >= len(text) {
		return true
	}
	ch := text[end]
	if ch == '.' {
		if end+1 >= len(text) {
			return true
		}
		return !isPathIdentBefore(text[end+1])
	}
	return !isPathIdentAfter(ch)
}

// addedEditText returns the newly written text of a Write, Edit, or MultiEdit:
// `content` for Write, `new_string` only for Edit, and joined `new_string`
// fields for MultiEdit.
func addedEditText(ctx context) string {
	switch ctx.tool {
	case toolWrite:
		return stringInput(ctx.input, "content")
	case toolEdit:
		return stringInput(ctx.input, "new_string")
	case toolMultiEdit:
		edits, _ := ctx.input["edits"].([]any)
		var joined textbuf.Buffer
		for _, raw := range edits {
			edit, _ := raw.(map[string]any)
			value := stringInput(edit, "new_string")
			if value == "" {
				continue
			}
			if joined.Len() != 0 {
				joined.Byte('\n')
			}
			joined.Str(value)
		}
		return joined.String()
	default:
		return ""
	}
}

// extractCheckedRepoPaths extracts deduplicated, checkout-contained repository
// paths from prose (plans or subagent prompts), skipping `remove` lines,
// inline `remove <path>` operands, struck-out spans, URLs, and paths outside
// the checkout or without an existing source ancestor.
func extractCheckedRepoPaths(root, text string) []string {
	rootPrefix := filepath.ToSlash(filepath.Clean(root)) + "/"
	var (
		paths []string
		seen  = make(map[string]bool)
	)
	for rawLine := range strings.SplitSeq(text, "\n") {
		if isRemoveLine(rawLine) {
			continue
		}
		line := stripRemoveClause(rawLine)
		line = strikethroughSpan.ReplaceAllString(line, " ")
		for word := range strings.FieldsSeq(line) {
			if hasURLScheme(word) {
				continue
			}
			for token := range strings.FieldsFuncSeq(word, notPathRune) {
				candidate, ok := normalizeCheckedRepoPath(root, rootPrefix, token)
				if !ok {
					continue
				}
				if seen[candidate] {
					continue
				}
				seen[candidate] = true
				paths = append(paths, candidate)
			}
		}
	}
	return paths
}

// isRemoveLine reports whether line is an actual file-deletion command (`rm`,
// `git rm`) or a `remove`/`delete` bullet whose immediately following token is
// a repository path (contains `/`), so deleted targets do not force
// documentation reads while plain English sentences remain checked.
func isRemoveLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	for _, bullet := range []string{"- [ ] ", "- [x] ", "- [X] ", "- ", "* ", "+ "} {
		if cut, ok := strings.CutPrefix(trimmed, bullet); ok {
			trimmed = strings.TrimSpace(cut)
			break
		}
	}
	lower := strings.ToLower(trimmed)
	for _, cmdPrefix := range []string{"rm ", "git rm "} {
		if strings.HasPrefix(lower, cmdPrefix) {
			return true
		}
	}
	for _, prefix := range []string{"remove ", "remove:", "removed ", "removed:", "delete ", "delete:", "deleted ", "deleted:"} {
		if !strings.HasPrefix(lower, prefix) {
			continue
		}
		rest := strings.TrimSpace(trimmed[len(prefix):])
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return false
		}
		token := strings.Trim(fields[0], "`\"'")
		if hasURLScheme(token) {
			return false
		}
		return strings.Contains(token, "/")
	}
	return false
}

// stripRemoveClause removes trailing `remove <path>...` arguments from
// `./le commit create` command lines such as
// `./le commit create ... remove path/to/file`.
func stripRemoveClause(line string) string {
	lower := strings.ToLower(line)
	idx := strings.Index(lower, " remove ")
	if idx < 0 {
		return line
	}
	if !strings.Contains(lower[:idx], "le commit create") {
		return line
	}
	return line[:idx]
}

// hasURLScheme reports whether word holds a URI scheme (http://, https://,
// mailto:) that should not be parsed as a repository path.
func hasURLScheme(word string) bool {
	lower := strings.ToLower(word)
	if strings.Contains(lower, "://") {
		return true
	}
	return strings.HasPrefix(lower, "mailto:")
}

// normalizeCheckedRepoPath validates that token names a clean repository path
// staying inside root that either exists on disk under root or sits under a
// known source prefix with an existing ancestor directory below root.
func normalizeCheckedRepoPath(root, rootPrefix, token string) (string, bool) {
	cleaned := strings.TrimPrefix(token, rootPrefix)
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.TrimRight(cleaned, ".")
	cleaned = strings.TrimSuffix(cleaned, "/")
	if !strings.Contains(cleaned, "/") {
		return "", false
	}
	if strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	cleaned = path.Clean(cleaned)
	if !insideRoot(cleaned) {
		return "", false
	}
	if strings.HasPrefix(cleaned, docsDraftPrefix) {
		return "", false
	}
	if inSkippedDocDir(cleaned) {
		return "", false
	}
	if docindex.SkipsDir(cleaned) {
		return "", false
	}
	abs := filepath.Join(root, filepath.FromSlash(cleaned))
	if _, err := os.Stat(abs); err == nil {
		if !pathStaysInsideRoot(root, abs) {
			return "", false
		}
		return cleaned, true
	}
	if !hasDocsSourcePrefix(cleaned) {
		return "", false
	}
	if !hasExistingSourceAncestor(root, cleaned) {
		return "", false
	}
	return cleaned, true
}

// pathStaysInsideRoot verifies that an existing path does not escape root via
// symlinks.
func pathStaysInsideRoot(root, abs string) bool {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	// refuse-by-default: guards normalizeCheckedRepoPath -- an unresolvable root cannot prove containment
	if err != nil {
		return false
	}
	resolvedPath, err := filepath.EvalSymlinks(abs)
	// refuse-by-default: guards normalizeCheckedRepoPath -- an unresolvable symlink cannot prove containment
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedPath)
	// refuse-by-default: guards normalizeCheckedRepoPath -- an unrelatable path is outside root
	if err != nil {
		return false
	}
	return insideRoot(filepath.ToSlash(rel))
}

func hasDocsSourcePrefix(rel string) bool {
	for _, prefix := range docsSourcePrefixes {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

// hasExistingSourceAncestor reports whether a not-yet-created path under a
// source prefix has an existing ancestor directory below the checkout root.
func hasExistingSourceAncestor(root, rel string) bool {
	for cur := path.Dir(rel); cur != "." && cur != "/"; cur = path.Dir(cur) {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(cur)))
		if err == nil && info.IsDir() {
			return pathStaysInsideRoot(root, filepath.Join(root, filepath.FromSlash(cur)))
		}
	}
	return false
}

// proposedPrimaryDesignPath derives the suggested dedicated primary design
// document path under docs/architecture/<area>/<name>.md for subsystem.
func proposedPrimaryDesignPath(subsystem string) string {
	parts := strings.Split(strings.Trim(subsystem, "/"), "/")
	switch {
	case len(parts) >= 5 && parts[0] == internalDirSegment && parts[1] == "component" && parts[2] == "bgp" && parts[3] == "plugins":
		return docsArchPrefix + "bgp/" + parts[4] + ".md"
	case len(parts) >= 3 && parts[0] == internalDirSegment && parts[1] == "component":
		return docsArchPrefix + "component/" + parts[2] + ".md"
	case len(parts) >= 3 && parts[0] == internalDirSegment && parts[1] == "plugins":
		return docsArchPrefix + "plugins/" + parts[2] + ".md"
	case len(parts) >= 3 && parts[0] == internalDirSegment && parts[1] == "core":
		return docsArchPrefix + "core/" + parts[2] + ".md"
	case subsystem == "internal/core":
		return docsArchPrefix + "core/" + docsReadmeName
	case len(parts) >= 3 && parts[0] == internalDirSegment && parts[1] == "le":
		return docsArchPrefix + "le/" + parts[2] + ".md"
	case len(parts) >= 2:
		return docsArchPrefix + parts[len(parts)-2] + "/" + parts[len(parts)-1] + ".md"
	default:
		name := path.Base(subsystem)
		if name == "" || name == "." {
			name = "subsystem"
		}
		return docsArchPrefix + name + "/" + name + ".md"
	}
}

// formatDocsCoveredMessage builds the STE verdict for an uncovered subsystem or
// file. A path inside a required subsystem whose README.md or dedicated
// primary design doc is missing or invalid is refused for that, naming the
// proposed README.md and design doc. Any other uncovered path (a valid
// subsystem, or a tree such as third_party/ that owes none, as
// docindex.ClassifyPathCoverage judges it) is refused for having no covering
// page, naming the header or anchor that covers it. Both end with the
// `./le doc coverage path <path>` command.
func formatDocsCoveredMessage(checkout documentCheckout, rel string, cov *docindex.PathCoverage, mode docsGateOutcome) string {
	var tb textbuf.Buffer
	if docindex.SubsystemIndexValid(*cov) {
		tb.Str(docsHeaderLine(mode.code, mode.label+" "+checkout.name(rel)+" has no covering design document under docs/architecture/.")).Byte('\n')
		tb.Str("  Why: an agent finds the design of a file through its // Design: header or a page's <!-- source: --> anchor, and this file has neither.\n")
		tb.Str("  Fix: name a docs/architecture/ page in the file's // Design: header (Go, .templ), or name the file or its directory in a <!-- source: --> anchor on that page, then inspect coverage:\n")
		tb.Str("    ./le doc coverage path ").Str(checkout.name(rel)).Byte('\n')
		if mode.switchNote != "" {
			tb.Str("  ").Str(mode.switchNote).Byte('\n')
		}
		tb.Str("  ").Str(docsRuleRef)
		return tb.String()
	}

	subsystem := cov.SubsystemDir
	proposedReadme := subsystem + "/" + docsReadmeName
	proposedDesign := proposedPrimaryDesignPath(subsystem)
	tb.Str(docsHeaderLine(mode.code, mode.label+" "+checkout.name(subsystem)+" has no README.md or dedicated primary design doc under docs/architecture/.")).Byte('\n')
	tb.Str("  Why: every subsystem needs a local index and dedicated design doc so agents and humans find the architecture before changing code.\n")
	if len(cov.ReadmeProblems) > 0 {
		tb.Str("  README issues:\n")
		for _, problem := range cov.ReadmeProblems {
			tb.Str("    - ").Str(checkout.name(cov.SubsystemReadme)).Str(": ").Str(problem.Message).Byte('\n')
		}
	}
	tb.Str("  Fix: add the local subsystem index and dedicated primary design doc, then inspect coverage:\n")
	tb.Str("    - ").Str(checkout.name(proposedReadme)).Byte('\n')
	tb.Str("    - ").Str(checkout.name(proposedDesign)).Byte('\n')
	tb.Str("    ./le doc coverage path ").Str(checkout.name(rel)).Byte('\n')
	if mode.switchNote != "" {
		tb.Str("  ").Str(mode.switchNote).Byte('\n')
	}
	tb.Str("  ").Str(docsRuleRef)
	return tb.String()
}

// formatCodeUnreadMessage builds the STE verdict for a code edit missing
// required subsystem README.md, primary design doc, or // Design: reads.
func formatCodeUnreadMessage(checkout documentCheckout, rel string, unread, advisory []string, mode docsGateOutcome) string {
	var tb textbuf.Buffer
	tb.Str(docsHeaderLine(mode.code, mode.label+" you did not read the subsystem index or design doc for "+checkout.name(rel)+".")).Byte('\n')
	tb.Str("  Why: reading the subsystem README and primary design doc before editing prevents contradicting existing mechanisms.\n")
	tb.Str("  Fix: read each required page with the Read tool (or cat <page>), then try again:\n")
	for _, page := range unread {
		tb.Str("    - ").Str(checkout.name(page)).Byte('\n')
	}
	if len(advisory) > 0 {
		tb.Str("  Advisory cross-cutting pages (optional):\n")
		for _, page := range advisory {
			tb.Str("    - ").Str(checkout.name(page)).Byte('\n')
		}
	}
	if mode.switchNote != "" {
		tb.Str("  ").Str(mode.switchNote).Byte('\n')
	}
	tb.Str("  ").Str(docsRuleRef)
	return tb.String()
}

// formatPlanUnreadMessage builds one grouped STE verdict listing unread
// required pages (subsystem README.md and primary design doc) under each
// repository path named in a plan Write or Edit, followed by that path's
// declared // Design: and anchor pages as optional reading.
func formatPlanUnreadMessage(checkout documentCheckout, rel string, groups []docsPathUnread, mode docsGateOutcome) string {
	var tb textbuf.Buffer
	tb.Str(docsHeaderLine(mode.code, mode.label+" you did not read the subsystem index or design doc for paths named in "+checkout.name(rel)+".")).Byte('\n')
	tb.Str("  Why: reading each referenced subsystem README and primary design doc before authoring a plan prevents designing over existing mechanisms.\n")
	tb.Str("  Fix: read each required page with the Read tool (or cat <page>), then try again:\n")
	for _, group := range groups {
		tb.Str("    ").Str(checkout.name(group.path)).Str(":\n")
		for _, page := range group.unread {
			tb.Str("      - ").Str(checkout.name(page)).Byte('\n')
		}
		if len(group.advisory) > 0 {
			tb.Str("      Advisory cross-cutting pages (optional):\n")
			for _, page := range group.advisory {
				tb.Str("        - ").Str(checkout.name(page)).Byte('\n')
			}
		}
	}
	if mode.switchNote != "" {
		tb.Str("  ").Str(mode.switchNote).Byte('\n')
	}
	tb.Str("  ").Str(docsRuleRef)
	return tb.String()
}

// formatAgentBriefMessage builds one grouped STE verdict for a subagent spawn
// missing spawner reads or prompt citations for referenced repository paths.
func formatAgentBriefMessage(checkout documentCheckout, gaps []docsBriefGap, mode docsGateOutcome) string {
	var tb textbuf.Buffer
	tb.Str(docsHeaderLine(mode.code, mode.label+" subagent brief is missing required subsystem doc reads or prompt citations.")).Byte('\n')
	tb.Str("  Why: the spawner must read the subsystem README (and a named file's Design pages), and the brief must name the README and primary design doc so the subagent reads them before delegated work begins.\n")
	for _, gap := range gaps {
		tb.Str("    ").Str(checkout.name(gap.path)).Str(":\n")
		if len(gap.unread) > 0 {
			tb.Str("      Unread by spawner:\n")
			for _, page := range gap.unread {
				tb.Str("        - ").Str(checkout.name(page)).Byte('\n')
			}
		}
		if len(gap.uncited) > 0 {
			tb.Str("      Not named in brief prompt:\n")
			for _, page := range gap.uncited {
				tb.Str("        - ").Str(checkout.name(page)).Byte('\n')
			}
		}
	}
	tb.Str("  Fix: read each unread required page in this session, name each required page in the brief prompt so the subagent reads it, then try again.\n")
	if mode.switchNote != "" {
		tb.Str("  ").Str(mode.switchNote).Byte('\n')
	}
	tb.Str("  ").Str(docsRuleRef)
	return tb.String()
}
