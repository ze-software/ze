// Design: docs/architecture/core-design.md -- the code-to-docs reverse index
// Overview: docstocode.go -- the mirror index, from the same unified edge graph
// Detail: codetodocs_report.go -- what this answers
// Detail: website.go -- the website's own pages, a second population
// Related: subsystem_readme.go -- subsystem README.md index and path coverage model
//
// codetodocs.go builds the mirror of ai/DOCS-TO-CODE.md. It scans
// `<!-- source: -->` anchors across anchorDirs (docs/, ai/patterns/, features/,
// and ai/doors/) and merges Go `// Design:` edges from Build so both indexes
// expose the exact same bidirectional edge graph.
//
// Anchor validation checks only real `<!-- source: -->` anchors and reports two
// forms of claims that nobody can verify: a stale path that no longer exists,
// and a description naming an undeclared symbol. Both use the same report
// terms.
//
// The scan is TEXT rather than a type check: it has no build context, so a
// declaration behind `//go:build linux` is found on any host. It reads
// declarations only -- funcs, methods, types, vars, consts, struct fields,
// interface methods -- and never a function body.

package docindex

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/stringsx"
	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
)

// CodeOutputRel is where the reverse index is written, relative to the tree.
// It is gitignored, so it never appears in `git status` and no committed copy
// can be stale.
const CodeOutputRel = "ai/CODE-TO-DOCS.md"

// docsDir is the primary documentation tree; anchorDirs lists every tree
// whose markdown files carry validated `<!-- source: -->` anchors.
const docsDir = "docs"

var anchorDirs = [...]string{docsDir, "ai/patterns", "features", "ai/doors"}

// namedRefs limits the documents named for a stale path before the report
// counts the rest. namedInline limits the package files listed as bullets
// before the renderer uses a table.
const (
	namedRefs   = 3
	namedInline = 3
)

// These expressions define the scan. Each const is one string literal because
// ai/rules/performance.md bans pattern concatenation. A single literal also
// keeps a regular expression readable.
const (
	// anchorPattern captures the whole content of one source anchor. It is
	// non-greedy, so two anchors on one line are two matches.
	anchorPattern = `<!--\s*source:\s*(.+?)\s*-->`
	// descSepPattern is the separator between a segment's paths and the
	// description of them. Three spellings are accepted, and the em dash is the
	// one a document written in prose carries.
	descSepPattern = `\s+(?:--|-|\x{2014})\s+`
	// symbolClaimPattern matches only a declaration claim: an identifier or a
	// dotted identifier chain. All other descriptions apply to the file. These
	// include phrases, hyphenated binary names, and ranges such as
	// StateIdle..StateEstablished.
	symbolClaimPattern = `^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`
	// lineSuffixPattern is the `:42` that a path CAN carry.
	lineSuffixPattern = `:\d+$`
	// prosePattern is severity rule 1. A single lowercase word -- no capital,
	// no underscore, no dot -- is an English noun in a prose list rather than
	// an identifier. Measured over the whole tree: of 372 claims that resolved
	// against no declaration, 105 are this shape, and every one sampled was
	// prose. The separators keep the rule narrow: `sa_count` and
	// `ze.config.dir` carry no capital either and both name something a
	// document really claims. The cost is priced and accepted: an all-lowercase
	// Go declaration can no longer be claimed by an anchor.
	prosePattern = `^[a-z][a-z0-9]*$`
	// goFuncPattern, goTypeBodyPattern, goTopDeclPattern, goGroupOpenPattern
	// and goMemberPattern read declarations. gofmt puts every top-level
	// declaration at column 0 and closes it at column 0, so indentation alone
	// separates a declaration from a function body.
	goFuncPattern      = `^func\s+(?:\(\s*\w*\s*\*?(?P<recv>[A-Za-z_]\w*)(?:\[[^\]]*\])?\s*\)\s*)?(?P<name>[A-Za-z_]\w*)`
	goTypeBodyPattern  = `^type\s+(?P<name>[A-Za-z_]\w*)(?:\[[^\]]*\])?\s+(?:struct|interface)\s*\{\s*$`
	goTopDeclPattern   = `^(?:type|var|const)\s+(?P<names>[A-Za-z_]\w*(?:\s*,\s*[A-Za-z_]\w*)*)`
	goGroupOpenPattern = `^(?:type|var|const)\s*\(\s*$`
	goMemberPattern    = `^(?P<names>[A-Za-z_]\w*(?:\s*,\s*[A-Za-z_]\w*)*)`
	// wordBoundary is what severity rule 2 wraps a claim in. It is a const so
	// the pattern is built by textbuf rather than by `+` beside a quote.
	wordBoundary = `\b`
)

var (
	anchorRe      = regexp.MustCompile(anchorPattern)
	descSepRe     = regexp.MustCompile(descSepPattern)
	symbolClaimRe = regexp.MustCompile(symbolClaimPattern)
	lineSuffixRe  = regexp.MustCompile(lineSuffixPattern)
	proseRe       = regexp.MustCompile(prosePattern)
	goFuncRe      = regexp.MustCompile(goFuncPattern)
	goTypeBodyRe  = regexp.MustCompile(goTypeBodyPattern)
	goTopDeclRe   = regexp.MustCompile(goTopDeclPattern)
	goGroupOpenRe = regexp.MustCompile(goGroupOpenPattern)
	goMemberRe    = regexp.MustCompile(goMemberPattern)

	anchorSourceToken = []byte("source:")
	anchorOpenToken   = []byte("<!--")
	anchorNewline     = []byte{'\n'}
)

// Segment is one part of a source anchor. It contains the code paths and their
// description.
//
// The description is a CLAIM about those paths, so it stays with them.
// checkAnchors verifies its symbols, and one description covers every path in
// the segment.
type Segment struct {
	Paths       []string
	Description string
}

// Anchor is one segment, with where it was found.
type Anchor struct {
	Doc     string
	Line    int
	Paths   []string
	Descrip string
}

// anchorSegments splits one anchor's content into its segments.
//
// Two formats are handled. Semicolons separate segments, each `paths --
// description`. Commas separate paths inside a segment, and a name that starts
// with no known root is read relative to the last full path's directory, so an
// anchor names two files of one directory without repeating it. The known
// roots are docconsistency's, so the decision binding check splits an anchor
// as this index does.
func anchorSegments(content string) []Segment {
	var segments []Segment
	for raw := range strings.SplitSeq(content, ";") {
		seg := strings.TrimSpace(raw)
		if seg == "" {
			continue
		}

		parts := descSepRe.Split(seg, 2)
		segPath := strings.TrimSpace(parts[0])
		description := ""
		if len(parts) > 1 {
			description = strings.TrimSpace(parts[1])
		}

		var paths []string
		lastDir := ""
		for token := range strings.SplitSeq(segPath, ",") {
			part := strings.TrimSpace(token)
			if part == "" {
				continue
			}
			switch {
			case docconsistency.HasAnchorPathRoot(part):
				paths = append(paths, part)
				if dir, _, found := strings.CutLast(part, "/"); found {
					lastDir = dir
				}
			case lastDir != "" && !strings.HasPrefix(part, "/"):
				var tb textbuf.Buffer
				paths = append(paths, tb.Str(lastDir).Byte('/').Str(part).String())
			}
		}
		if len(paths) > 0 {
			segments = append(segments, Segment{Paths: paths, Description: description})
		}
	}
	return segments
}

// anchorSymbolTokens answers the declaration claims in a description, in order.
//
// The description is a comma-separated list. A token is a claim only when it
// contains a declaration name. A token with a space, hyphen, or other
// non-identifier text is prose and is dropped. The same applies to one
// lowercase word.
func anchorSymbolTokens(description string) []string {
	var claims []string
	for raw := range strings.SplitSeq(description, ",") {
		token := strings.TrimSpace(raw)
		if bare, cut := strings.CutSuffix(token, "()"); cut {
			token = strings.TrimRight(bare, " \t\n\v\f\r")
		}
		if token == "" || !symbolClaimRe.MatchString(token) {
			continue
		}
		if proseRe.MatchString(token) {
			continue
		}
		claims = append(claims, token)
	}
	return claims
}

// declarations is what one Go file declares: the simple names, and the
// Recv.Member names.
type declarations struct {
	Names  map[string]bool
	Dotted map[string]bool
}

// goDeclarations reads the declarations of one Go file's text.
func goDeclarations(text string) declarations {
	decls := declarations{Names: map[string]bool{}, Dotted: map[string]bool{}}
	owner := ""
	inGroup := false

	for line := range strings.SplitSeq(text, "\n") {
		// A blank line separates members inside a declaration body. It opens or
		// closes nothing. Testing column 0 first would treat "" as a top-level
		// line and drop every member after the first blank.
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			owner, inGroup = "", false
			if match := goFuncRe.FindStringSubmatch(line); match != nil {
				name := match[goFuncRe.SubexpIndex("name")]
				decls.Names[name] = true
				if recv := match[goFuncRe.SubexpIndex("recv")]; recv != "" {
					var tb textbuf.Buffer
					decls.Dotted[tb.Str(recv).Byte('.').Str(name).String()] = true
				}
				continue
			}
			if match := goTypeBodyRe.FindStringSubmatch(line); match != nil {
				owner = match[goTypeBodyRe.SubexpIndex("name")]
				decls.Names[owner] = true
				continue
			}
			if goGroupOpenRe.MatchString(line) {
				inGroup = true
				continue
			}
			if match := goTopDeclRe.FindStringSubmatch(line); match != nil {
				for _, name := range splitNames(match[goTopDeclRe.SubexpIndex("names")]) {
					decls.Names[name] = true
				}
			}
			continue
		}
		if owner == "" && !inGroup {
			continue
		}
		member := strings.TrimSpace(line)
		if member == "" || strings.HasPrefix(member, "//") {
			continue
		}
		match := goMemberRe.FindStringSubmatch(member)
		if match == nil {
			continue
		}
		for _, name := range splitNames(match[goMemberRe.SubexpIndex("names")]) {
			decls.Names[name] = true
			if owner != "" {
				var tb textbuf.Buffer
				decls.Dotted[tb.Str(owner).Byte('.').Str(name).String()] = true
			}
		}
	}
	return decls
}

// splitNames answers the trimmed names of a comma-separated declaration list.
//
// stringsx.SplitCount rather than strings.Split: the slice is kept, so the
// count is what sizes it once instead of letting append grow it.
func splitNames(list string) []string {
	parts, count := stringsx.SplitCount(list, ",")
	names := make([]string, 0, count)
	for _, name := range parts {
		names = append(names, strings.TrimSpace(name))
	}
	return names
}

// claimIsDeclared reports whether the anchored files declare what a claim
// names.
//
// A dotted claim resolves when the files declare the member itself, or declare
// the member's name on its own. It does NOT resolve on the prefix: a
// package-qualified call such as events.Register names another package's
// declaration, which these files do not hold.
func claimIsDeclared(claim string, names, dotted map[string]bool) bool {
	if !strings.Contains(claim, ".") {
		return names[claim]
	}
	if dotted[claim] {
		return true
	}
	return names[claim[strings.LastIndex(claim, ".")+1:]]
}

// wordRe caches the whole-word expression for one claim. The same claim appears
// in many anchors, and compiling it once per anchor is the cost this removes.
var wordRe sync.Map

// claimAppearsAsWord reports whether one anchored file's text holds the claim
// as a whole word.
//
// Severity rule 2. If a reader can find the name in the anchored file, the
// anchor is not false even when the file declares nothing by that name. The
// name can appear in a call, receiver member, string key, local, or comment.
// Word boundaries find `Run` inside `p.Run()`. They find `events.Register` only
// inside that exact dotted text.
func claimAppearsAsWord(claim string, texts []string) bool {
	var re *regexp.Regexp
	if cached, ok := wordRe.Load(claim); ok {
		re = cached.(*regexp.Regexp) //nolint:errcheck,forcetypeassert // the map holds only what this function stores
	} else {
		var tb textbuf.Buffer
		compiled, err := regexp.Compile(tb.Str(wordBoundary).Str(regexp.QuoteMeta(claim)).Str(wordBoundary).String())
		if err != nil {
			// A claim that cannot be made into an expression is one this rule
			// cannot demote, so it stays a finding rather than passing.
			return false
		}
		wordRe.Store(claim, compiled)
		re = compiled
	}
	return slices.ContainsFunc(texts, re.MatchString)
}

// checkAnchors verifies that every symbol a source anchor names is declared
// where it points.
//
// A path that does not exist is left to the stale-reference check, which
// already owns it. A claim the files do not declare is reported only when their
// text does not hold it either, which is severity rule 2.
//
// It FAILS CLOSED when it cannot read a file. An unreadable anchored file is a
// finding, not a pass. Its unresolved claims are UNKNOWN rather than absent.
// Otherwise, "not declared" would itself be a false claim about unread text.
func checkAnchors(root string, anchors []Anchor) []string {
	problems := []string{}
	// path -> the declarations and the text, or a zero entry with read=false
	// when the file cannot be read. The text is cached beside the declarations
	// so rule 2 costs no second read.
	type cached struct {
		decls declarations
		text  string
		read  bool
	}
	seen := map[string]cached{}

	for _, anchor := range anchors {
		claims := anchorSymbolTokens(anchor.Descrip)
		if len(claims) == 0 {
			continue
		}

		var goPaths []string
		for _, path := range anchor.Paths {
			clean := lineSuffixRe.ReplaceAllString(path, "")
			if !strings.HasSuffix(clean, ".go") {
				continue
			}
			if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(clean))); err != nil || info.IsDir() {
				continue
			}
			goPaths = append(goPaths, clean)
		}
		if len(goPaths) == 0 {
			continue
		}

		names, dotted := map[string]bool{}, map[string]bool{}
		var texts, unreadable []string
		for _, path := range goPaths {
			entry, known := seen[path]
			if !known {
				body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path))) //nolint:gosec // a path an anchor in this tree names
				if err != nil {
					entry = cached{}
				} else {
					entry = cached{decls: goDeclarations(string(body)), text: string(body), read: true}
				}
				seen[path] = entry
			}
			if !entry.read {
				unreadable = append(unreadable, path)
				continue
			}
			for name := range entry.decls.Names {
				names[name] = true
			}
			for name := range entry.decls.Dotted {
				dotted[name] = true
			}
			texts = append(texts, entry.text)
		}

		for _, path := range unreadable {
			problems = append(problems, unreadableLine(anchor, path))
		}

		where := strings.Join(goPaths, ", ")
		for _, claim := range claims {
			switch {
			case claimIsDeclared(claim, names, dotted):
			case len(unreadable) > 0:
			case claimAppearsAsWord(claim, texts):
			default:
				problems = append(problems, undeclaredLine(anchor, where, claim))
			}
		}
	}
	return problems
}

// unreadableLine renders the finding for an anchored file that this run cannot
// read.
func unreadableLine(anchor Anchor, path string) string {
	var tb textbuf.Buffer
	return tb.Str(anchor.Doc).Byte(':').Int(int64(anchor.Line)).Str(": source anchor ").Str(path).
		Str(": cannot read the anchored file, so its symbols are unverifiable").String()
}

// undeclaredLine renders the finding for a claim the anchored files neither
// declare nor mention.
func undeclaredLine(anchor Anchor, where, claim string) string {
	var tb textbuf.Buffer
	return tb.Str(anchor.Doc).Byte(':').Int(int64(anchor.Line)).Str(": source anchor ").Str(where).
		Str(" names '").Str(claim).Str("', which is not declared there").String()
}

// packageDir answers the package directory a code path belongs to.
func packageDir(path string) string {
	if strings.HasSuffix(path, "/") {
		return strings.TrimRight(path, "/")
	}
	if dir, _, found := strings.CutLast(path, "/"); found {
		return dir
	}
	return path
}

// filterGitignored drops the paths git ignores, keeping the order.
//
// ai/CODE-TO-DOCS.md is derived from docs/. That tree also contains gitignored
// research output on machines with local research files. An index of that
// output is not reproducible: one measured host had 1439 code paths, while a
// clean checkout had 1438.
//
// When git is unavailable or the tree is not a repository, the unfiltered list
// remains usable. This deliberate fallback lets the generator run where git is
// unrelated to the index request.
//
// Git is asked about root itself and never about a repository that encloses
// it. A tree under an enclosing checkout's ignored directory (a functional
// test's working directory under tmp/) is otherwise judged by that checkout's
// rules, which ignore every page in it, so the index answered no anchor at all
// and read as a tree with none. GIT_CEILING_DIRECTORIES stops the discovery at
// root, and GIT_DIR and GIT_WORK_TREE, which a git hook exports and which
// bypass the discovery, are dropped from the child's environment.
//
// dirs names the trees rels were read from, and git lists the ignored files of
// those trees alone.
func filterGitignored(root string, dirs, rels []string) []string {
	if len(rels) == 0 {
		return rels
	}
	absolute, err := filepath.Abs(root)
	// refuse-by-default: guards buildCodeIndex -- when root cannot be resolved to an absolute path, fall back to unfiltered docs
	if err != nil {
		return rels
	}

	existingDirs := make([]string, 0, len(dirs))
	for _, relDir := range dirs {
		info, statErr := os.Stat(filepath.Join(absolute, filepath.FromSlash(relDir)))
		if statErr == nil && info.IsDir() {
			existingDirs = append(existingDirs, relDir)
		}
	}
	if len(existingDirs) == 0 {
		return rels
	}

	args := make([]string, 0, 11+len(existingDirs))
	args = append(args, "-C", absolute, "--no-optional-locks", "-c", "core.quotepath=false",
		"ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--")
	args = append(args, existingDirs...)
	cmd := exec.Command("git", args...) //nolint:gosec,noctx // a build tool queries the checkout it was pointed at
	cmd.Env = append(withoutGitDiscovery(os.Environ()), "GIT_CEILING_DIRECTORIES="+filepath.Dir(absolute))
	out, err := cmd.Output()
	// refuse-by-default: guards buildCodeIndex -- non-git trees and environments without git fall back to unfiltered docs
	if err != nil {
		return rels
	}
	if len(out) == 0 {
		return rels
	}

	ignored := map[string]bool{}
	var ignoredDirs []string
	for token := range bytes.SplitSeq(out, []byte{0}) {
		if len(token) == 0 {
			continue
		}
		entry := filepath.ToSlash(string(token))
		if strings.HasSuffix(entry, "/") {
			ignoredDirs = append(ignoredDirs, entry)
			continue
		}
		ignored[entry] = true
	}
	kept := make([]string, 0, len(rels))
	for _, rel := range rels {
		if ignored[rel] {
			continue
		}
		if hasIgnoredDirPrefix(rel, ignoredDirs) {
			continue
		}
		kept = append(kept, rel)
	}
	return kept
}

// hasIgnoredDirPrefix reports whether rel lies under any gitignored directory
// prefix (ending in `/`), such as an ignored nested git repository that
// `git ls-files` reports as a directory entry rather than enumerating its files.
func hasIgnoredDirPrefix(rel string, dirs []string) bool {
	for _, dir := range dirs {
		if strings.HasPrefix(rel, dir) {
			return true
		}
	}
	return false
}

// withoutGitDiscovery answers environ without the variables that decide which
// repository git discovers, so the ceiling filterGitignored sets is the only
// one in force.
func withoutGitDiscovery(environ []string) []string {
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

// codeIndex is the reverse index: one entry per code path, with the documents
// that anchor it.
type codeIndex struct {
	// Refs maps a code path to the documents and lines that name it.
	Refs map[string][]Ref
	// Anchors is every anchor segment found, in document order, so the symbol
	// check reads this rather than walking docs/ a second time.
	Anchors []Anchor
}

// Ref is one place a document names a code path.
type Ref struct {
	Doc  string
	Line int
}

// buildCodeIndex reads every markdown file under anchorDirs and inverts the
// source anchors it finds.
func buildCodeIndex(root string) (codeIndex, error) {
	index := newCodeIndex()

	docs, err := markdownFiles(root)
	if err != nil {
		return codeIndex{}, err
	}

	for _, rel := range filterGitignored(root, anchorDirs[:], docs) {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // a markdown file of the tree the caller named
		if err != nil {
			return codeIndex{}, err
		}
		index.addPage(rel, body)
	}
	index.sortAllRefs()
	return index, nil
}

// newCodeIndex answers an index that holds no page yet.
func newCodeIndex() codeIndex { return codeIndex{Refs: map[string][]Ref{}} }

// addPage inverts the source anchors of one page into the index. Each page is
// added once, and the caller calls sortAllRefs after the last one.
func (index *codeIndex) addPage(doc string, body []byte) {
	if !bytes.Contains(body, anchorSourceToken) {
		return
	}
	if !bytes.Contains(body, anchorOpenToken) {
		return
	}
	number := 0
	for line := range bytes.SplitSeq(body, anchorNewline) {
		number++
		if !bytes.Contains(line, anchorSourceToken) {
			continue
		}
		if !bytes.Contains(line, anchorOpenToken) {
			continue
		}
		for _, match := range anchorRe.FindAllStringSubmatch(string(line), -1) {
			for _, segment := range anchorSegments(match[1]) {
				index.addSegment(doc, number, segment)
			}
		}
	}
}

// addSegment records one anchor segment. A line that names one path twice is
// one reference to it. Lines are read in order, so the reference such a line
// already made is the last one the path holds.
func (index *codeIndex) addSegment(doc string, line int, segment Segment) {
	index.Anchors = append(index.Anchors,
		Anchor{Doc: doc, Line: line, Paths: segment.Paths, Descrip: segment.Description})
	ref := Ref{Doc: doc, Line: line}
	for _, path := range segment.Paths {
		refs := index.Refs[path]
		if len(refs) > 0 && refs[len(refs)-1] == ref {
			continue
		}
		index.Refs[path] = append(refs, ref)
	}
}

// sortAllRefs puts the references of every path in document and line order.
func (index *codeIndex) sortAllRefs() {
	for path := range index.Refs {
		sortRefs(index.Refs[path])
	}
}

// mergeDesignEdges merges every Go `// Design:` edge from Build(root) into
// index.Refs, deduplicated per (clean file, doc) using Line: 0. Callers that
// validate `<!-- source: -->` anchors MUST call judgeAnchors before
// mergeDesignEdges so Line: 0 design-header edges are never misreported as
// stale anchors.
func mergeDesignEdges(root string, index *codeIndex) error {
	refs, err := Build(root)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		return nil
	}
	if index.Refs == nil {
		index.Refs = map[string][]Ref{}
	}

	existing := make(map[string]map[string]bool, len(index.Refs))
	for path, list := range index.Refs {
		clean := lineSuffixRe.ReplaceAllString(path, "")
		if existing[clean] == nil {
			existing[clean] = make(map[string]bool, len(list))
		}
		for _, r := range list {
			existing[clean][r.Doc] = true
		}
	}

	touched := make(map[string]bool)
	for _, ref := range refs {
		if existing[ref.File][ref.Doc] {
			continue
		}
		if existing[ref.File] == nil {
			existing[ref.File] = map[string]bool{}
		}
		existing[ref.File][ref.Doc] = true
		index.Refs[ref.File] = append(index.Refs[ref.File], Ref{Doc: ref.Doc, Line: 0})
		touched[ref.File] = true
	}
	for path := range touched {
		sortRefs(index.Refs[path])
	}
	return nil
}

// DocumentsByPath answers every code path linked to documentation (by either a
// `<!-- source: -->` anchor or a Go `// Design:` header), with the documents
// that name it, sorted and without repetition. Trailing `:line` suffixes on
// anchored paths are stripped so keys match ClaimsByPath and checkout-relative
// file paths.
//
// This is the reverse index as a MODEL. ai/CODE-TO-DOCS.md is a RENDERING of
// this map for a person to read and to grep, so a reader that needs the map
// calls this rather than parsing that rendering back into one
// (ai/rules/principles.md, declare once).
func DocumentsByPath(root string) (map[string][]string, error) {
	index, err := buildCodeIndex(root)
	if err != nil {
		return nil, err
	}
	if err := mergeDesignEdges(root, &index); err != nil {
		return nil, err
	}
	return documentsByPath(index), nil
}

// AnchoredDocumentsByPath answers every code path anchored by a doc
// `<!-- source: -->` comment without walking Go sources. Callers that already
// read the target file's own `// Design:` header (such as the per-edit hook)
// use this to add anchored design pages without scanning every Go file in the
// checkout on each edit.
func AnchoredDocumentsByPath(root string) (map[string][]string, error) {
	index, err := buildCodeIndex(root)
	if err != nil {
		return nil, err
	}
	return documentsByPath(index), nil
}

func documentsByPath(index codeIndex) map[string][]string {
	sets := make(map[string]map[string]bool, len(index.Refs))
	for path, refs := range index.Refs {
		clean := path
		if strings.ContainsRune(path, ':') {
			clean = lineSuffixRe.ReplaceAllString(path, "")
		}
		if sets[clean] == nil {
			sets[clean] = make(map[string]bool, len(refs))
		}
		for _, ref := range refs {
			sets[clean][ref.Doc] = true
		}
	}

	out := make(map[string][]string, len(sets))
	for path, seen := range sets {
		out[path] = sortedKeys(seen)
	}
	return out
}

// sortRefs orders one path's references by document then line, which is the
// order the stale report prints them in.
func sortRefs(refs []Ref) {
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Doc != refs[j].Doc {
			return refs[i].Doc < refs[j].Doc
		}
		return refs[i].Line < refs[j].Line
	})
}

// markdownFiles answers every .md file under anchorDirs (docs/, ai/patterns/,
// features/, and ai/doors/), sorted by its path.
//
// A whole-path sort replaces a per-directory sort. The anchors and the findings
// use this same order.
func markdownFiles(root string) ([]string, error) {
	var found []string
	for _, relDir := range anchorDirs {
		base := filepath.Join(root, filepath.FromSlash(relDir))
		// A tree missing an anchor dir holds no anchors there, which is an
		// ANSWER rather than a failure: the honest reverse index for it is
		// empty. Returning ErrNotExist conflated "nothing to scan" with
		// "cannot scan".
		if _, err := os.Stat(base); errors.Is(err, os.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			found = append(found, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(found)
	return found, nil
}

// IsAnchorSource reports whether writing path can change the `<!-- source: -->`
// edges of the generated doc indexes. path is relative to the checkout root, in
// slash form.
//
// The anchor scan reads every markdown file markdownFiles answers (docs/,
// ai/patterns/, features/, and ai/doors/).
//
// A gitignored page is dropped by the generator and accepted here, because
// filterGitignored costs one git child process and this predicate is asked on
// every edit. The cost of accepting one is a rebuild the next read pays for
// once; the cost of the git call is paid by every write in the session.
func IsAnchorSource(path string) bool {
	if !strings.HasSuffix(path, ".md") {
		return false
	}
	for _, relDir := range anchorDirs {
		if strings.HasPrefix(path, relDir+"/") {
			return true
		}
	}
	return false
}
