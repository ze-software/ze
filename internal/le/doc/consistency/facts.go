// Design: docs/architecture/README.md -- the page format: where an observed fact lives
// Detail: factschange.go -- the change-set check over the fact rows a commit adds or changes
// Related: decisions.go -- the table parser and the path rule both sections share
//
// facts.go owns the `## Facts` section of a design page: its parser, the
// judgment of one row, and the `facts` tree check over every page under
// docs/architecture/ and every other page a `// Design:` header names. A fact
// is written when research finds it, before any code exists, so the walk does
// not wait for a header to name the page.
package docconsistency

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/repo/objects"
)

// FactsHeading is the heading of the section, a whole line, at most once per
// page.
const FactsHeading = "## Facts"

// factColumns are the section's table columns, in order.
var factColumns = []string{"Fact", "Source", "Status", "Date"}

// architectureDir is the tree whose every page may carry facts, named by a
// header or not.
const architectureDir = "docs/architecture"

// The two words a Status cell opens with, each followed by a colon and text.
const (
	statusVerified   = "verified"
	statusUnverified = "unverified"
)

// sourceForms names the three forms a Source entry takes, for every fix line
// about a Source.
const sourceForms = "name where the fact was observed: a path from the repository root, optionally followed by a function name; " +
	"a commit id this repository holds; or an upstream source as its URL, the revision read, and the file or function, " +
	"separated by spaces (https://github.com/<owner>/<repo> <revision> <file or function>)"

// externalForm is the fix of a malformed external Source entry.
const externalForm = "write the URL, the revision read, and the file or function, separated by spaces " +
	"(https://github.com/<owner>/<repo> <revision> <file or function>)"

// factPathFixes are a fact Source's path problems: it names where the fact was
// observed, which may be a file or a directory.
var factPathFixes = pathFixes{
	missing: "resolves to no file or directory of the checkout; fix: " + sourceForms,
}

// FactStatus is what a row's Status cell says of the fact's evidence. The zero
// value is a cell of neither form, which no caller may read as verified.
type FactStatus int

const (
	// FactStatusUnspecified is a Status cell of neither form.
	FactStatusUnspecified FactStatus = iota
	// FactVerified is `verified: <how it was verified>`.
	FactVerified
	// FactUnverified is `unverified: <what settles it>`.
	FactUnverified
)

// FactRow is one row of a page's Facts table, as the page writes it.
type FactRow struct {
	// Line is the row's 1-based line in the page; Number its 1-based row in
	// the table.
	Line   int
	Number int
	// The four cells, trimmed; a cell the row does not hold is "".
	Fact   string
	Source string
	Status string
	Date   string
	// cells is every cell the row holds, so a row of the wrong width is
	// judged as written, and two rows are the same row only when every cell is.
	cells []string
}

// key is the row's identity: every cell, trimmed.
func (r FactRow) key() string {
	return strings.Join(r.cells, "\x00")
}

// Verification answers the Status cell's form: verified or unverified, each
// with text after the colon, or FactStatusUnspecified for any other cell.
func (r FactRow) Verification() FactStatus {
	word, detail, found := strings.Cut(r.Status, ":")
	if !found {
		return FactStatusUnspecified
	}
	if strings.TrimSpace(detail) == "" {
		return FactStatusUnspecified
	}
	switch strings.TrimSpace(word) {
	case statusVerified:
		return FactVerified
	case statusUnverified:
		return FactUnverified
	}
	return FactStatusUnspecified
}

// FactsSection is a page's Facts section. A page with no heading answers a
// section whose Headings is empty: it records no fact, which is no problem.
type FactsSection struct {
	// Headings is the line of every FactsHeading the page carries; the first
	// is the section, any other is a problem.
	Headings []int
	Rows     []FactRow
	// Problems is what is wrong with the section's shape; a row's cells are
	// JudgeFactRow's.
	Problems []SectionProblem
}

// Present answers whether the page carries the section.
func (s FactsSection) Present() bool { return len(s.Headings) != 0 }

// ParseFacts reads the Facts section of a page's text, as parseTableSection
// reads a section, and refuses a section with no row.
func ParseFacts(text string) FactsSection {
	table := parseTableSection(text, FactsHeading, factColumns)
	section := FactsSection{Headings: table.headings, Problems: table.problems}
	for _, row := range table.rows {
		section.Rows = append(section.Rows, factFromCells(row))
	}
	if section.Present() && len(section.Rows) == 0 {
		section.Problems = append(section.Problems, SectionProblem{Line: section.Headings[0],
			Text: "holds no fact row, which claims that nothing was observed about the page's subject; fix: remove the section, " +
				"since a page with no recorded fact carries none (" + pageFormat + ")"})
	}
	return section
}

// factFromCells builds a FactRow from one table line, whatever its number of
// cells.
func factFromCells(line tableLine) FactRow {
	row := FactRow{Line: line.line, Number: line.number, cells: line.cells}
	fields := []*string{&row.Fact, &row.Source, &row.Status, &row.Date}
	for position, field := range fields {
		if position < len(line.cells) {
			*field = line.cells[position]
		}
	}
	return row
}

// JudgeFactRow answers every way one row breaks the page format: a cell it
// lacks, an empty Fact or Source, a Source entry of none of the three forms
// or one that does not resolve, a Status of neither form, and a Date that is
// not YYYY-MM-DD.
func JudgeFactRow(root string, row FactRow) []SectionProblem {
	label := "row " + strconv.Itoa(row.Number) + " "
	problem := func(text string) SectionProblem { return SectionProblem{Line: row.Line, Text: label + text} }
	if len(row.cells) != len(factColumns) {
		return []SectionProblem{problem("holds " + strconv.Itoa(len(row.cells)) + " cells; fix: write the four cells " +
			strings.Join(factColumns, ", ") + " (" + pageFormat + ")")}
	}
	var problems []SectionProblem
	if row.Fact == "" {
		problems = append(problems, problem("names no Fact; fix: write the one statement observed about the page's subject"))
	}
	if row.Source == "" {
		problems = append(problems, problem("names no Source; fix: "+sourceForms))
	}
	for _, entry := range sourceEntries(row.Source) {
		if text := factSourceProblem(root, entry); text != "" {
			problems = append(problems, problem("Source "+strconv.Quote(entry)+" "+text))
		}
	}
	if row.Verification() == FactStatusUnspecified {
		problems = append(problems, problem("Status "+strconv.Quote(row.Status)+" is neither "+statusVerified+": <how> nor "+
			statusUnverified+": <what settles it>; fix: write "+statusVerified+": and how the fact was verified, or "+
			statusUnverified+": and what would settle it"))
	}
	if _, err := time.Parse(time.DateOnly, row.Date); err != nil {
		problems = append(problems, problem("Date "+strconv.Quote(row.Date)+" is not YYYY-MM-DD; fix: write the day the fact was observed or last verified"))
	}
	return problems
}

// factSourceProblem answers what is wrong with one Source entry, or "" when it
// takes one of the three forms and resolves: an external source, a commit
// this repository holds, or a checkout path whose first word resolves.
func factSourceProblem(root, entry string) string {
	if externalSource(entry) {
		return externalSourceProblem(entry)
	}
	if commitID.MatchString(entry) {
		if _, err := objects.Resolve(context.Background(), root, entry); err != nil {
			return "is no commit this repository holds (" + err.Error() + "); fix: " + sourceForms
		}
		return ""
	}
	pathWord, _, _ := strings.Cut(entry, " ")
	return pathProblem(root, pathWord, factPathFixes)
}

// externalSource answers whether entry opens with an http or https URL.
func externalSource(entry string) bool {
	if strings.HasPrefix(entry, "https://") {
		return true
	}
	return strings.HasPrefix(entry, "http://")
}

// externalSourceProblem judges an external entry: a URL with a host, then a
// revision, then the file or function.
func externalSourceProblem(entry string) string {
	words := strings.Fields(entry)
	link, err := url.Parse(words[0])
	if err != nil {
		return "is no URL (" + err.Error() + "); fix: " + externalForm
	}
	if link.Host == "" {
		return "names no host in its URL; fix: " + externalForm
	}
	if len(words) < 2 {
		return "names no revision; fix: " + externalForm
	}
	if len(words) < 3 {
		return "names no file or function; fix: " + externalForm
	}
	return ""
}

// checkFacts judges the Facts section of every page under docs/architecture/
// and of every page in designPages (checkDesignRefs answers them): each shape
// problem and each row problem is a facts error naming the page. A page with
// no section is reported as nothing: it records no fact.
func (c *checker) checkFacts(designPages []string) {
	pages := map[string]bool{}
	for _, page := range designPages {
		pages[page] = true
	}
	for _, page := range c.architecturePages() {
		pages[page] = true
	}
	for _, page := range sortedKeys(pages) {
		text, err := os.ReadFile(c.path(page))
		if err != nil {
			c.unreadable(page, 0, "cannot read, so its Facts section was not checked", err)
			continue
		}
		section := ParseFacts(string(text))
		for _, problem := range section.Problems {
			c.report(SeverityError, "facts", page, problem.Line, "the section "+problem.Text)
		}
		for _, row := range section.Rows {
			for _, problem := range JudgeFactRow(c.root, row) {
				c.report(SeverityError, "facts", page, problem.Line, problem.Text)
			}
		}
	}
}

// architecturePages answers every markdown page under docs/architecture/,
// relative to the root. A path the walk cannot read is reported and the walk
// goes on, so an unreadable directory is never read as one with no page.
func (c *checker) architecturePages() []string {
	top := c.path(architectureDir)
	// Guard: a checkout that holds no docs/architecture/ (every fixture tree
	// of this package) has no page there to judge, which is the answer rather
	// than a failure to look; any other Stat failure reaches the walk below,
	// which reports it.
	if _, err := os.Stat(top); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var pages []string
	walkErr := filepath.WalkDir(top, func(path string, entry fs.DirEntry, err error) error {
		rel, relErr := filepath.Rel(c.root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		// refuse-by-default: guards architecturePages -- the error is reported as unreadable above the return, and nil keeps the walk over the readable rest
		if err != nil {
			c.unreadable(rel, 0, "cannot read, so no Facts section under this path was checked", err)
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(rel, ".md") {
			pages = append(pages, rel)
		}
		return nil
	})
	if walkErr != nil {
		c.unreadable(architectureDir, 0, "the walk stopped, so the Facts sections under it were not all checked", walkErr)
	}
	return pages
}
