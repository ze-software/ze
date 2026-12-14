// Design: docs/contributing/spec-workflow.md -- the spec's Design documents section
// Related: specfile.go -- reads the spec the derivation starts from
// Related: check.go -- judges the spec's table against this derivation
//
// documents.go derives the design pages a spec's ## Design documents answers
// to: each declared subsystem's enclosing README.md and dedicated primary
// docs/architecture/ design document when present, plus every design page the
// files of its subsystems, or the files it names, link
// (spec-design-needs-owner-approval, AC-13), with every decision row those
// pages carry, which the judge holds to a verdict, and lists the fact rows of
// those pages, which the spec may cite and owes nothing. A derived page owes a
// row only when it carries a decision row: a page with nothing to say about
// the change gets a row only for a section the design relies on or departs
// from.
package specdesign

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	"github.com/ze-software/ze/internal/le/doc/doorindex"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/rfc/graph"
	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
	"github.com/ze-software/ze/internal/le/standards"
)

// architecturePages is the tree whose anchored pages are design
// documentation; the guides and feature pages the index also anchors are not.
const architecturePages = "docs/architecture/"

// notDesignPages are the trees of docs/ that hold no design documentation: a
// page the spec modifies there owes no row unless a header links it.
var notDesignPages = []string{"docs/guide/", "docs/features/"}

// owedPage is one design page derived for the spec, with what derived it.
type owedPage struct {
	Document    string   `json:"document"`
	DerivedFrom []string `json:"derived-from"`
	// OwesRow reports whether the page carries a decision row: only such a
	// page owes a row, since each of its decision rows owes a verdict. A page
	// with none owes a row only for a section the design relies on or departs
	// from, which the derivation cannot know.
	OwesRow bool `json:"owes-row"`
	// Missing is a page a header names that the checkout does not hold:
	// still refused without a row, so the header is corrected rather than the
	// page dropped, since nobody can tell whether it carries a decision row.
	Missing bool `json:"missing,omitempty"`
}

// needsRow reports whether the check refuses the table for giving the page no
// row: one that carries a decision row, or one the checkout does not hold,
// whose header is corrected.
func (p owedPage) needsRow() bool {
	if p.Missing {
		return true
	}
	return p.OwesRow
}

// owedDecision is one decision row of a derived page: the spec owes it a row
// of its own.
type owedDecision struct {
	Document string `json:"document"`
	Line     int    `json:"line"`
	Decision string `json:"decision"`
	Date     string `json:"date"`
	// Derived names the page row it hangs from.
	DerivedFrom []string `json:"derived-from"`
}

// availableFact is one fact row of a derived page. The spec owes it nothing:
// it cites the facts its design relies on, as a Facts row, and the list says
// which are there to cite and how far each was checked.
type availableFact struct {
	Document string `json:"document"`
	Line     int    `json:"line"`
	Fact     string `json:"fact"`
	Status   string `json:"status"`
}

// owedStandard is one governing standard derived for a spec's declared
// subsystems or files from RFC requirement test tags, subsystem README
// references, and RFC updates/obsoletes lineage.
type owedStandard struct {
	Publisher   string   `json:"publisher"`
	Stem        string   `json:"stem"`
	Summary     string   `json:"summary,omitempty"`
	FullText    string   `json:"full-text,omitempty"`
	Relation    string   `json:"relation"`
	DerivedFrom []string `json:"derived-from"`
}

// derivation is the answer of `le spec design documents`.
type derivation struct {
	Spec      string          `json:"spec"`
	Pages     []owedPage      `json:"pages"`
	Decisions []owedDecision  `json:"decisions"`
	Facts     []availableFact `json:"facts"`
	Standards []owedStandard  `json:"standards,omitempty"`
	// modified is the pages the spec itself changes, which the check refuses
	// as silent: its Files to Modify pages, then the tracked pages under each
	// directory Subsystems changed declares.
	modified []string
	// lineage holds the in-process RFC updates/obsoletes graph loaded by
	// derive so checkSpec and judgedSections reuse it without reloading.
	lineage *graph.Graph
}

// What a page line of the derivation says the page owes.
const (
	pageOwesRow   = "owes a row, a verdict on each of its decision rows"
	pageOwesNoRow = "owes no row unless the design relies on or departs from it"
)

// Text renders the derivation for a person: one line per page, saying whether
// it owes a row, one per decision, each with what derived it.
func (d derivation) Text() string {
	var tb textbuf.Buffer
	tb.Str(d.Spec).Str(": ").Str(strconv.Itoa(len(d.Pages))).Str(" design pages, ").
		Str(strconv.Itoa(len(d.Decisions))).Str(" decision rows owe a verdict in ## ").Str(documentsHeading).
		Str("; a page with no decision row owes a row only for a section the design relies on or departs from\n")
	for _, page := range d.Pages {
		tb.Str("  ").Str(page.Document)
		if page.Missing {
			tb.Str(" (does not exist)")
		}
		tb.Str("  (").Str(strings.Join(page.DerivedFrom, "; ")).Str(")")
		switch {
		case page.Missing:
			tb.Str(": correct the header that names it\n")
		case page.OwesRow:
			tb.Str(": ").Str(pageOwesRow).Byte('\n')
		default:
			tb.Str(": ").Str(pageOwesNoRow).Byte('\n')
		}
	}
	for _, decision := range d.Decisions {
		tb.Str("  ").Str(decision.Document).Str(", ").Str(decisionsSection).Str(", decision of ").
			Str(decision.Date).Str(": \"").Str(decision.Decision).Str("\"\n")
	}
	if len(d.Facts) > 0 {
		tb.Int(int64(len(d.Facts))).Str(" facts of these pages are available to cite as a ").Str(factsSection).
			Str(" row; none owes a verdict\n")
		for _, fact := range d.Facts {
			tb.Str("  ").Str(fact.Document).Str(", ").Str(factsSection).Str(": \"").Str(fact.Fact).Str("\" (").
				Str(fact.Status).Str(")\n")
		}
	}
	if len(d.Standards) > 0 {
		tb.Int(int64(len(d.Standards))).Str(" governing standards derived for this spec (").
			Str(standards.RelationDirect).Str(", ").Str(standards.RelationObsoletes).Str(", ").
			Str(standards.RelationUpdates).Str("):\n")
		for _, std := range d.Standards {
			tb.Str("  ").Str(std.Stem).Str(" [").Str(std.Relation).Str("]")
			if std.Summary != "" {
				tb.Str(" summary=").Str(std.Summary)
			}
			if std.FullText != "" {
				tb.Str(" full-text=").Str(std.FullText)
			}
			if len(std.DerivedFrom) > 0 {
				tb.Str("  (").Join(std.DerivedFrom, "; ").Byte(')')
			}
			tb.Byte('\n')
		}
	}
	return tb.String()
}

// derive computes the pages spec answers to, and which of them owe a row,
// from the checkout at root: the system door; for each declared subsystem
// whose enclosing subsystem README.md exists, that README.md and the dedicated
// primary docs/architecture/ design document it names; for each source file of
// the spec, every page its `// Design:` header names, every architecture page
// the doc index anchors to it, and the doors covering it; every design page
// the spec modifies; then every decision row of those pages. The spec's source
// files are those Files to Modify and Files to Create name, then the tracked
// source files under each directory Subsystems changed declares, so one
// derivation serves both forms of spec. A declared directory under which the
// checkout tracks no source file owes the doors covering it (and its enclosing
// subsystem README.md and primary design document when present) and nothing
// else, and a path a file section names that is no source file (a directory, a
// script) owes the doors covering it and nothing else. The pages the spec
// modifies are the pages its Files to Modify names, then the tracked pages
// under each declared directory, so a spec that declares a docs/ directory
// owes its design pages and may not be silent on them, as one that names them
// does.
func derive(root string, spec specFile) (derivation, error) {
	doors, err := doorindex.Load(root)
	if err != nil {
		return derivation{}, fmt.Errorf("load the doors: %w", err)
	}
	// An empty index is an answer here, not a failure: the anchored pages
	// add to the header pages, which are derived without it, and a checkout
	// whose docs/ carries no anchor links no page by anchor.
	index, err := docindex.AnchoredDocumentsByPath(root)
	if err != nil {
		return derivation{}, fmt.Errorf("derive the document index: %w", err)
	}
	result := derivation{Spec: spec.relative, modified: spec.modifiedPages()}
	add := func(page, why string) {
		for position := range result.Pages {
			if result.Pages[position].Document != page {
				continue
			}
			if !slices.Contains(result.Pages[position].DerivedFrom, why) {
				result.Pages[position].DerivedFrom = append(result.Pages[position].DerivedFrom, why)
			}
			return
		}
		result.Pages = append(result.Pages, owedPage{Document: page, DerivedFrom: []string{why}})
	}
	add(doorindex.SystemDoor, "the door every change reads")
	files := speccitation.SpecSourceFiles(spec.text)
	subsystems, err := speccitation.SpecSubsystemSources(root, spec.text)
	if err != nil {
		return derivation{}, err
	}
	var readmePaths []string
	for _, subsystem := range subsystems {
		if len(subsystem.Files) == 0 {
			for _, door := range doors.Covering(subsystem.Directory) {
				add(door, "the door covering "+subsystem.Directory+", a declared subsystem with no tracked source file")
			}
		}
		if readmePath, _, found := docindex.FindSubsystemReadme(root, subsystem.Directory); found {
			add(readmePath, "the subsystem README covering "+subsystem.Directory)
			parsed, err := docindex.ParseSubsystemReadme(root, readmePath)
			if err != nil {
				return derivation{}, fmt.Errorf("parse subsystem README: %w", err)
			}
			// ParseSubsystemReadme populates PrimaryDesignDoc only when it is
			// an existing non-catch-all file under docs/architecture/.
			if parsed.PrimaryDesignDoc != "" {
				add(parsed.PrimaryDesignDoc, "the primary design document of "+subsystem.Directory+" ("+readmePath+")")
			}
			for _, docPath := range parsed.ReadBeforeEditing {
				if !slices.Contains(readmePaths, docPath) {
					readmePaths = append(readmePaths, docPath)
				}
			}
		}
		files = append(files, subsystem.Files...)
		for _, page := range subsystem.Pages {
			if !slices.Contains(result.modified, page) {
				result.modified = append(result.modified, page)
			}
		}
	}
	for _, file := range files {
		pages, err := speccitation.DeclaredDesignDocuments(root, file)
		if err != nil {
			return derivation{}, err
		}
		for _, page := range pages {
			add(page, "the // Design: page of "+file)
		}
		for _, page := range index[file] {
			if strings.HasPrefix(page, architecturePages) {
				add(page, "anchored to "+file)
			}
		}
		for _, door := range doors.Covering(file) {
			add(door, "the door covering "+file)
		}
	}
	// A path a file section names that is no source file (a directory, a
	// script, a text file) has no header to read, so, like a declared
	// directory with no source file, it owes the doors covering it and no page.
	for _, named := range speccitation.SpecFileSectionPaths(spec.text) {
		if slices.Contains(files, named) {
			continue
		}
		for _, door := range doors.Covering(path.Clean(named)) {
			add(door, "the door covering "+named+", a path the spec's file sections name that is no source file")
		}
	}
	for _, page := range result.modified {
		if designPage(page) {
			add(page, "a page this spec modifies")
		}
	}
	if err := result.addPageRows(root); err != nil {
		return derivation{}, err
	}
	lineage, err := graph.LoadLineage(root)
	if err != nil {
		return derivation{}, fmt.Errorf("load RFC lineage: %w", err)
	}
	result.lineage = lineage
	derivedStandards, err := standards.DeriveForFiles(root, files, readmePaths, lineage)
	if err != nil {
		return derivation{}, fmt.Errorf("derive governing standards: %w", err)
	}
	if len(derivedStandards) > 0 {
		result.Standards = make([]owedStandard, 0, len(derivedStandards))
		for _, std := range derivedStandards {
			result.Standards = append(result.Standards, owedStandard{
				Publisher:   std.Publisher,
				Stem:        std.Stem,
				Summary:     std.Summary,
				FullText:    std.FullText,
				Relation:    std.Relation,
				DerivedFrom: std.DerivedFrom,
			})
		}
	}
	return result, nil
}

// designPage reports whether a page the spec modifies is design
// documentation: a door, or a page under docs/ outside the guides and the
// feature pages.
func designPage(page string) bool {
	if strings.HasPrefix(page, doorindex.Dir+"/") {
		return true
	}
	if !strings.HasPrefix(page, "docs/") {
		return false
	}
	for _, tree := range notDesignPages {
		if strings.HasPrefix(page, tree) {
			return false
		}
	}
	return true
}

// addPageRows reads every derived page once and adds a decision for each row
// of its Design decisions section and an available fact for each row of its
// Facts section. A page the checkout does not hold is marked Missing; one
// that cannot be read is an error, never a page with no decision.
func (d *derivation) addPageRows(root string) error {
	for position := range d.Pages {
		page := d.Pages[position].Document
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(page))) //nolint:gosec // a checkout-relative page a header or the spec names
		if errors.Is(err, os.ErrNotExist) {
			d.Pages[position].Missing = true
			continue
		}
		if err != nil {
			return fmt.Errorf("read the design page %s: %w", page, err)
		}
		text := string(body)
		decisions := docconsistency.ParseDecisions(text).Rows
		d.Pages[position].OwesRow = len(decisions) != 0
		for _, row := range decisions {
			d.Decisions = append(d.Decisions, owedDecision{
				Document: page, Line: row.Line, Decision: row.Decision, Date: row.Date,
				DerivedFrom: d.Pages[position].DerivedFrom,
			})
		}
		for _, row := range docconsistency.ParseFacts(text).Rows {
			d.Facts = append(d.Facts, availableFact{Document: page, Line: row.Line, Fact: row.Fact, Status: row.Status})
		}
	}
	return nil
}
