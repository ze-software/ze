// Design: docs/architecture/core-design.md -- le's native development gates
// Related: anchors_report.go -- structured document-owner findings

package speccitation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
)

// bulletStart is a list item's dash, with its indentation and the blanks
// after it.
var bulletStart = regexp.MustCompile(`^\s*-\s+`)

// descriptionSeparators end the path list of a file bullet when they stand
// between two back-quoted spans, outside every parenthesis: the template
// writes ` - ` before the description, and specs also write ` -- ` and an em
// dash with a blank on each side. A colon straight after a span ends it too
// (descriptionColon).
var descriptionSeparators = [...]string{" - ", " -- ", " \u2014 "}

// descriptionColon starts a description when it follows a span at once
// (- `x.go`: `symbol`), unlike a colon in the path list's own prose (one file
// per rule: `a.go`, `b.go`).
const descriptionColon = ":"

// BulletPaths answers every path of line's path list, in order, when line is
// a list item that opens with a back-quoted span. The path list is the spans
// before the description, which starts at a descriptionSeparators entry or at
// a colon right after a span (- `a.go`, `b.go` - calls `c.go`). Two kinds of
// span name no file of the spec and are not answered: one of the description,
// and one inside a parenthesis (- `x.md` (declared by `y.go`)), each naming
// what the file uses or why it is listed. A span with no slash after a span
// with one is a file beside it, the way the plan abbreviates a bullet's later
// files (- `a/b/c.go`, `d.go` names a/b/d.go), and is answered resolved. A
// slashless span with no path before it is answered as written: it names a
// file at the checkout root (`README.md`, `Makefile`), never a file to drop.
// A span is answered whatever it holds; the caller keeps the paths it wants.
// The loop consumes line, so it ends.
func BulletPaths(line string) []string {
	item := bulletStart.FindStringIndex(line)
	if item == nil {
		return nil
	}
	rest := line[item[1]:]
	if !strings.HasPrefix(rest, "`") {
		return nil
	}
	var paths []string
	directory := ""
	depth := 0
	for {
		opened := strings.IndexByte(rest, '`')
		if opened < 0 {
			return paths
		}
		var describing bool
		depth, describing = readProse(rest[:opened], depth)
		if describing {
			return paths
		}
		closed := strings.IndexByte(rest[opened+1:], '`')
		if closed < 0 {
			return paths
		}
		span := rest[opened+1 : opened+1+closed]
		rest = rest[opened+1+closed+1:]
		if depth != 0 {
			continue
		}
		if span == "" {
			continue
		}
		if strings.Contains(span, "/") {
			paths = append(paths, span)
			directory = bulletDirectory(span)
		} else {
			paths = append(paths, besideDirectory(directory, span))
		}
		if strings.HasPrefix(rest, descriptionColon) {
			return paths
		}
	}
}

// FileSectionPaths answers the paths one line of a Files to Modify or Files to
// Create section names: a bullet's path list (BulletPaths), or, for a table
// row, the path list of its first cell, read as a bullet's, since an older
// spec also writes the section as a table whose first column is the file
// (| `a/b.go`, `c.go` | what changes |). A header row and a separator row
// open with no back-quoted span, so they name nothing, and nor does any other
// line.
func FileSectionPaths(line string) []string {
	cell, isRow := firstTableCell(line)
	if !isRow {
		return BulletPaths(line)
	}
	return BulletPaths("- " + cell)
}

// firstTableCell answers the first cell of line when line is a table row:
// the text after its opening pipe up to the next pipe outside back quotes,
// trimmed. The loop is bounded by the line's length.
func firstTableCell(line string) (string, bool) {
	rest, isRow := strings.CutPrefix(strings.TrimSpace(line), "|")
	if !isRow {
		return "", false
	}
	inCode := false
	for index := range len(rest) {
		if rest[index] == '`' {
			inCode = !inCode
			continue
		}
		if rest[index] != '|' {
			continue
		}
		if inCode {
			continue
		}
		return strings.TrimSpace(rest[:index]), true
	}
	return strings.TrimSpace(rest), true
}

// readProse reads prose, the text between two spans of a bullet, from
// parenthesis depth depth. It answers the depth the prose leaves, and whether
// a description separator stands in it outside every parenthesis. A closing
// parenthesis with none open is prose. The loop is bounded by the prose's
// length.
func readProse(prose string, depth int) (int, bool) {
	for index := range len(prose) {
		if prose[index] == '(' {
			depth++
			continue
		}
		if prose[index] == ')' {
			depth = max(0, depth-1)
			continue
		}
		if depth != 0 {
			continue
		}
		for _, separator := range descriptionSeparators {
			if strings.HasPrefix(prose[index:], separator) {
				return depth, true
			}
		}
	}
	return depth, false
}

// bulletDirectory answers the directory a later slashless span of the bullet
// lies in: full itself when it names a directory (a trailing slash), else the
// directory holding it. MUST be called with a span holding a slash.
func bulletDirectory(full string) string {
	if trimmed, isDirectory := strings.CutSuffix(full, "/"); isDirectory {
		return trimmed
	}
	return full[:strings.LastIndexByte(full, '/')]
}

// besideDirectory answers name, a slashless span, in directory: as written
// when no path came before it in the bullet ("", the checkout root).
func besideDirectory(directory, name string) string {
	if directory == "" {
		return name
	}
	return directory + "/" + name
}

var sourcePrefixes = [...]string{
	"internal/", "cmd/", "pkg/", "test/", "standards/", "tools/", "demos/",
	"website/", "deploy/", "gokrazy/", "contrib/", "etc/", "examples/", ".github/",
}
var sourceSuffixes = [...]string{
	".go", ".ci", ".et", ".wb", ".yang", ".templ", ".json", ".yaml", ".yml", ".toml",
}

// AuditAnchors reads one spec and reports design documents that its source
// files declare or mention: the files its file sections name, and the tracked
// source files under the directories its Subsystems changed section declares.
// A document a named file declares changes the verdict. A mention is advisory,
// and so is a document a file under a declared directory declares: such a
// spec names no file, and the pages its change makes wrong are found when it
// is implemented.
func AuditAnchors(root, spec string) (AnchorReport, error) {
	specPath := filepath.FromSlash(spec)
	if !filepath.IsAbs(specPath) {
		specPath = filepath.Join(root, specPath)
	}
	body, err := os.ReadFile(specPath) //nolint:gosec // specPath is a spec under the checkout root, joined from it above
	if err != nil {
		return AnchorReport{}, fmt.Errorf("read spec %s: %w", spec, err)
	}
	index, err := loadDocumentIndex(root)
	if err != nil {
		return AnchorReport{}, err
	}
	// An empty index is refused rather than reported. Every mention below is
	// read out of it, so an index that answered nothing would produce a clean
	// audit that checked nothing, and a caller cannot tell that from a spec
	// with no findings (ai/rules/principles.md).
	if len(index) == 0 {
		return AnchorReport{}, fmt.Errorf(
			"no documentation under docs/ carries a source anchor, so no document edge could " +
				"be derived and this audit would pass without checking anything")
	}

	text := string(body)
	named := specSourceFiles(text)
	subsystems, err := SpecSubsystemSources(root, text)
	if err != nil {
		return AnchorReport{}, err
	}
	files := slices.Clone(named)
	for _, subsystem := range subsystems {
		for _, file := range subsystem.Files {
			if !slices.Contains(files, file) {
				files = append(files, file)
			}
		}
	}
	findings := anchorFindings{owners: map[string][]string{}, subsystemOwners: map[string][]string{}, mentions: map[string][]string{}}
	for _, source := range files {
		declared, err := DeclaredDesignDocuments(root, source)
		if err != nil {
			return AnchorReport{}, err
		}
		unnamedOwners := findings.subsystemOwners
		if slices.Contains(named, source) {
			unnamedOwners = findings.owners
		}
		for _, owner := range declared {
			if !strings.Contains(text, owner) {
				unnamedOwners[owner] = append(unnamedOwners[owner], source)
			}
		}
		for _, document := range index[source] {
			if slices.Contains(declared, document) {
				continue
			}
			if strings.Contains(text, document) {
				continue
			}
			findings.mentions[document] = append(findings.mentions[document], source)
		}
	}
	return anchorReport(spec, files, findings), nil
}

// anchorFindings is what the audit found for each document, by the source
// files that tie it to the spec: owners a named file declares, which change
// the verdict, owners a file under a declared directory declares, and
// mentions, which are advisory.
type anchorFindings struct {
	owners          map[string][]string
	subsystemOwners map[string][]string
	mentions        map[string][]string
}

// DeclaredDesignDocuments answers every design page the header of relative, a
// checkout-relative file, names: every page docconsistency.DesignHeader, the
// header rule `./le doc consistency` judges headers by, reads from it, in
// header order without repetition. It reads the header alone
// (docconsistency.ReadDesignHeader), never the rest of the file, because a
// declared directory expands to every tracked source file under it.
//
// A file that does not exist answers nothing with no error, and this is a
// named guard: a file the spec creates has no header yet, so it links no page
// until it is written. Any other read failure is an error, never "no page",
// because a caller owes a verdict on every page the answer leaves out.
func DeclaredDesignDocuments(root, relative string) ([]string, error) {
	file, err := os.Open(filepath.Join(root, filepath.FromSlash(relative))) //nolint:gosec // relative came from the spec under root
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the // Design: header of %s: %w", relative, err)
	}
	defer file.Close() //nolint:errcheck // a read-only file; the header read below reports any read failure
	links, err := docconsistency.ReadDesignHeader(file)
	if err != nil {
		return nil, fmt.Errorf("read the // Design: header of %s: %w", relative, err)
	}
	var pages []string
	for _, link := range links {
		if !slices.Contains(pages, link.Page) {
			pages = append(pages, link.Page)
		}
	}
	return pages, nil
}

// SpecSourceFiles answers the source files a spec's Files to Modify and Files
// to Create bullets and table rows name, every source path of each one's path
// list (FileSectionPaths), in the spec's order: the files whose headers link the design
// pages an older spec owes. A spec written from the current template names no
// file; SpecSubsystemSources answers the files under the directories it
// declares, and a reader of the pages a spec owes takes both.
func SpecSourceFiles(text string) []string { return specSourceFiles(text) }

// loadDocumentIndex answers which documents anchor each code path.
//
// It calls the generator rather than parsing ai/CODE-TO-DOCS.md, which is that
// map RENDERED for a person. The rendering groups by package and drops a path
// into a package heading plus a basename, so the parse that read it back saw
// only the rows rendered as a table: a package of three files or fewer renders
// as bullets, and 674 of the tree's 2,537 code paths were invisible to this
// audit. A reader that reconstructs what a renderer dropped is a second
// declaration of the fact, and it disagreed with the first (ai/rules/principles.md).
func loadDocumentIndex(root string) (map[string][]string, error) {
	index, err := docindex.DocumentsByPath(root)
	if err != nil {
		return nil, fmt.Errorf("derive the document index for %s: %w", root, err)
	}
	return index, nil
}

func specSourceFiles(text string) []string {
	var files []string
	for _, path := range SpecFileSectionPaths(text) {
		if isSourcePath(path) {
			files = append(files, path)
		}
	}
	return files
}

// SpecFileSectionPaths answers every path the Files to Modify and Files to
// Create sections of text name (FileSectionPaths), in order, whatever each
// names: a source file, a directory, a page, a script. SpecSourceFiles keeps
// the source files among them; the derivation also owes the doors covering the
// others, as it owes the doors of a declared directory with no source file.
func SpecFileSectionPaths(text string) []string {
	var paths []string
	inFiles := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			inFiles = isSpecFilesHeading(line)
			continue
		}
		if strings.HasPrefix(line, "### ") {
			inFiles = false
			continue
		}
		if !inFiles {
			continue
		}
		paths = append(paths, FileSectionPaths(line)...)
	}
	return paths
}

func isSpecFilesHeading(line string) bool {
	if strings.HasPrefix(line, "## Files to Modify") {
		return true
	}
	return strings.HasPrefix(line, "## Files to Create")
}

func isSourcePath(path string) bool {
	prefix := false
	for _, candidate := range sourcePrefixes {
		if strings.HasPrefix(path, candidate) {
			prefix = true
			break
		}
	}
	if !prefix {
		return false
	}
	for _, suffix := range sourceSuffixes {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

func anchorReport(spec string, files []string, findings anchorFindings) AnchorReport {
	return AnchorReport{
		Spec: spec, Files: files,
		Owners:          sortedFindings(findings.owners),
		SubsystemOwners: sortedFindings(findings.subsystemOwners),
		Mentions:        sortedFindings(findings.mentions),
	}
}

// sortedFindings answers found as findings in document order. An empty map
// answers nil, so an AnchorReport field with no finding encodes as JSON null,
// as it always has.
func sortedFindings(found map[string][]string) []AnchorFinding {
	if len(found) == 0 {
		return nil
	}
	findings := make([]AnchorFinding, 0, len(found))
	for _, document := range sortedDocuments(found) {
		findings = append(findings, AnchorFinding{Document: document, Sources: found[document]})
	}
	return findings
}

func sortedDocuments(found map[string][]string) []string {
	documents := make([]string, 0, len(found))
	for document := range found {
		documents = append(documents, document)
	}
	slices.Sort(documents)
	return documents
}
