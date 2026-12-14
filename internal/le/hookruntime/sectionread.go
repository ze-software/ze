// Design: docs/architecture/core-design.md -- native edit hook policy
// Related: writeedit.go -- unreadDoors owes the sections this file finds, beside the doors
// Related: specdoors.go -- writeSpecDoorsRead hands it the spec an edit leaves, and owes the doors it derives
// Related: lifecycle.go -- hookSourceRead calls recordSectionRead for a markdown Read
//
// sectionread.go owns the Design decisions read: which pages an edit owes it
// for, the record a Read of a page leaves, and whether that record is current
// (spec-design-needs-owner-approval, AC-1 to AC-7).
// The record's format is readrecord's, which `le spec design judge` reads too.
package hookruntime

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
	specdesign "github.com/ze-software/ze/internal/le/spec/design"
	"github.com/ze-software/ze/internal/le/standards"
)

// architecturePages is the tree whose anchored pages are design
// documentation; the guides and feature pages the index also anchors are not.
// Matches spec/design/documents.go.
const architecturePages = "docs/architecture/"

// decisionsSectionName is the Design decisions heading as readrecord names a
// section: its text without the #s.
var decisionsSectionName = strings.TrimPrefix(docconsistency.DecisionsHeading, "## ")

// designPage is one page whose Design decisions section an edit may owe, and
// what made it owed: the file whose `// Design:` header names it, or "" for a
// page a spec names itself.
type designPage struct {
	page string
	via  string
}

// owedSection is one Design decisions section this context holds no current
// record of: its page (checkout-relative), its first and last lines, the Read
// calls that record it, and the file that links the page ("" when a spec names
// the page itself). advice is readrecord's Section.ReadAdvice: Reads from the
// section's heading through the heading that ends it, or the page's last line
// (Section.Through), one Read when the section fits one, else parts each under
// the Read tool's cap, which readrecord.SectionRead combines.
type owedSection struct {
	page   string
	start  int
	end    int
	advice string
	via    string
}

// owedReading is what a context must read before an edit: the doors it has
// not read whole, as checkout.name spells them, and the Design decisions
// sections it holds no current record of.
type owedReading struct {
	doors    []string
	sections []owedSection
}

// empty reports that nothing is owed.
func (owed owedReading) empty() bool {
	return len(owed.doors) == 0 && len(owed.sections) == 0
}

// sectionReadMarker names the append-only file holding this context's section
// reads of page, checkout-relative in checkout. It answers "" when the session
// or the agent cannot be named, and every caller reads "" as no record.
func sectionReadMarker(ctx context, checkout documentCheckout, page string) string {
	id := resolvedSessionID(ctx)
	if id == "" {
		return ""
	}
	fingerprint, err := lepath.AgentFingerprint(id, ctx.payload.AgentID)
	if err != nil {
		return ""
	}
	return readrecord.SectionMarker(readrecord.SessionDir(ctx.root), checkout.markerKey(page), fingerprint)
}

// recordSectionRead records every section a Read of a markdown page returned
// whole, and the lines a Read of part of the page returned, from the text the
// Read returned (readrecord.RecordRead), never from a later read of the file. The returned file must be the page the call named, in
// the checkout it lies in (gatedCheckout), so a copy of a page kept elsewhere
// records under its own path, which no header names. A Read hook never blocks
// the read it follows, so it answers 0 whatever happens.
func recordSectionRead(ctx context) int {
	if ctx.tool != toolRead {
		return 0
	}
	checkout, page, inside := gatedCheckout(ctx, absolutePath(ctx))
	if !inside {
		return 0
	}
	var response struct {
		Type string `json:"type"`
		File struct {
			Path       string  `json:"filePath"`
			Content    *string `json:"content"`
			StartLine  *int    `json:"startLine"`
			TotalLines int     `json:"totalLines"`
		} `json:"file"`
	}
	if err := json.Unmarshal(ctx.payload.ToolResponse, &response); err != nil {
		return 0
	}
	if response.Type != readResponseTypeText {
		return 0
	}
	if response.File.Content == nil {
		return 0
	}
	if response.File.StartLine == nil {
		return 0
	}
	returned := response.File.Path
	if !filepath.IsAbs(returned) {
		returned = filepath.Join(ctx.root, returned)
	}
	returnedCheckout, returnedPage, returnedInside := gatedCheckout(ctx, returned)
	if !returnedInside || returnedCheckout != checkout || returnedPage != page {
		return 0
	}
	marker := sectionReadMarker(ctx, checkout, page)
	if marker == "" {
		return 0
	}
	// refuse-by-default: guards hookSourceRead -- a Read hook never blocks; failing to create the marker directory leaves the section owed
	if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
		return 0
	}
	start := max(1, *response.File.StartLine)
	if standards.IsStandardsFullText(page) {
		//nolint:errcheck // a Read hook never blocks; a record not written leaves the section owed, and the next judge refusal names it
		_ = readrecord.RecordTextRead(marker, *response.File.Content, start)
		return 0
	}
	//nolint:errcheck // a Read hook never blocks; a record not written leaves the section owed, and the next edit's refusal names it
	_ = readrecord.RecordRead(marker, *response.File.Content, start, response.File.TotalLines)
	return 0
}

// editedFilePages answers the pages bound to file (checkout-relative), the
// code file an edit writes: every `// Design:` line from the file on disk and
// from the text the edit proposes (AC-2), plus every docs/architecture/ page
// anchoring file via `<!-- source: -->` (docindex.AnchoredDocumentsByPath). A page the
// proposed header names that does not exist refuses the edit (AC-7), so a
// header cannot be written to link no page; a page only the disk copy names
// that does not exist is owed nothing, so the edit that corrects such a header
// passes. A header, index, or page that cannot be read refuses: the gate is
// fail-closed.
func editedFilePages(ctx context, checkout documentCheckout, file string) ([]designPage, *verdict) {
	disk, err := speccitation.DeclaredDesignDocuments(checkout.root, file)
	if err != nil {
		return nil, unreadableHeader(checkout, file, err)
	}
	var pages []designPage
	for _, page := range disk {
		pages = appendDesignPage(pages, designPage{page: page, via: file})
	}
	anchored, err := docindex.AnchoredDocumentsByPath(checkout.root)
	if err != nil {
		return nil, &verdict{2, "❌ BLOCKED: the document index for " + checkout.name(file) + " cannot be derived: " + err.Error() +
			".\n  Why: the edit gate reads source anchors under docs/architecture/ to find design decisions that bind this file, and is fail-closed.\n" +
			"  Fix: repair what the error names, then retry.\n  ai/rules/architecture.md"}
	}
	for _, page := range anchored[file] {
		if strings.HasPrefix(page, architecturePages) {
			pages = appendDesignPage(pages, designPage{page: page, via: file})
		}
	}
	current, err := os.ReadFile(absolutePath(ctx)) //nolint:gosec // the path the edit itself names
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, unreadableHeader(checkout, file, err)
	}
	proposed, known := proposedSpec(ctx, string(current))
	if !known {
		// The Edit's old_string is not in the file, so the tool refuses the
		// edit itself and no proposed header exists to judge.
		return pages, nil
	}
	for _, link := range docconsistency.DesignHeader(proposed) {
		exists, err := pageExists(checkout, link.Page)
		if err != nil {
			return nil, unreadablePage(checkout, link.Page, err)
		}
		if !exists {
			return nil, danglingHeader(checkout, file, link)
		}
		pages = appendDesignPage(pages, designPage{page: link.Page, via: file})
	}
	return pages, nil
}

// specDesignPages answers the pages a spec edit owes: exactly the pages
// `./le spec design documents` derives for the spec (specdesign.DerivedPages),
// and no others (ai/META-DECISIONS.md, "How agents work": "that list is the
// whole reading the spec owes"), the doors among them included. text is the
// spec as the edit leaves it, derived once: the pages the spec owes are those
// derived "from those directories", the ones it declares, so a subsystem the
// edit removes owes nothing, and the spec on disk is not derived beside it. An
// empty text derives nothing; unreadDoors still owes system.md. A page or a
// source file the spec merely mentions, in Current Behavior or in prose, owes
// nothing unless the derivation lists it. A derived page the checkout does not
// hold owes nothing (unreadSections, doorindex.Index.Holds). A derivation that
// fails refuses: the gate cannot name what it would leave unread.
func specDesignPages(checkout documentCheckout, file, text string) ([]designPage, *verdict) {
	if text == "" {
		return nil, nil
	}
	derived, err := specdesign.DerivedPages(checkout.root, file, text)
	if err != nil {
		return nil, &verdict{2, "❌ BLOCKED: the design pages " + checkout.name(file) + " owes cannot be derived: " + err.Error() +
			".\n  Why: a spec edit owes the Design decisions section of each page `./le spec design documents` derives for the spec,\n" +
			"  and a gate that cannot derive them would let the edit through with those decisions unread.\n" +
			"  Fix: repair what the error names, then check the derivation and retry:\n" +
			"  ./le spec design documents spec " + checkout.name(file) + "\n  ai/rules/architecture.md"}
	}
	var pages []designPage
	for _, page := range derived {
		pages = appendDesignPage(pages, designPage{page: page.Document})
	}
	return pages, nil
}

// appendDesignPage appends page unless pages already holds its page, so the
// first file that linked it is the one a refusal names.
func appendDesignPage(pages []designPage, page designPage) []designPage {
	for _, held := range pages {
		if held.page == page.page {
			return pages
		}
	}
	return append(pages, page)
}

// unreadSections answers each Design decisions section among pages that this
// context holds no current record of. A page that does not exist, or that
// carries no section, owes nothing and says nothing: it records no owner
// decision. A page or a record that cannot be read refuses, and so does a page
// whose section the two readers place on different lines: the gate is
// fail-closed.
func unreadSections(ctx context, checkout documentCheckout, pages []designPage) ([]owedSection, *verdict) {
	var owed []owedSection
	for _, linked := range pages {
		body, err := os.ReadFile(filepath.Join(checkout.root, filepath.FromSlash(linked.page))) //nolint:gosec // a checkout-relative page a header or the spec names
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, unreadablePage(checkout, linked.page, err)
		}
		text := string(body)
		decisions := docconsistency.ParseDecisions(text)
		if !decisions.Present() {
			continue
		}
		sections := readrecord.Sections(text)
		section, found := readrecord.Find(sections, decisionsSectionName)
		if !found || section.Start != decisions.Headings[0] {
			return nil, &verdict{2, "❌ BLOCKED: " + checkout.name(linked.page) + ": its " + docconsistency.DecisionsHeading +
				" section cannot be placed on its lines, so no read of it can be judged.\n" +
				"  Why: the gate owes the section's exact lines and binds a read to their digest.\n" +
				"  Fix: run ./le doc consistency and correct the section it names, then retry.\n  ai/rules/architecture.md"}
		}
		read, err := readrecord.SectionRead(sectionReadMarker(ctx, checkout, linked.page), section)
		if err != nil {
			return nil, &verdict{2, "❌ BLOCKED: the record of this context's reads of " + checkout.name(linked.page) +
				" cannot be read: " + err.Error() + "\n  Why: the gate is fail-closed, so an unreadable record is no read.\n" +
				"  Fix: read the section again with the Read tool, then retry.\n  ai/rules/architecture.md"}
		}
		if read {
			continue
		}
		owed = append(owed, owedSection{
			page: linked.page, start: section.Start, end: section.End,
			advice: section.ReadAdvice(), via: linked.via,
		})
	}
	return owed, nil
}

// pageExists reports whether page, checkout-relative, is a file of checkout. A
// page that leaves the checkout, or names a directory, is no page. A lookup
// that fails for another reason than absence is an error, never "absent".
func pageExists(checkout documentCheckout, page string) (bool, error) {
	if !insideRoot(filepath.ToSlash(filepath.Clean(page))) {
		return false, nil
	}
	info, err := os.Stat(filepath.Join(checkout.root, filepath.FromSlash(page)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

// danglingHeader is the refusal of an edit whose proposed header names a page
// that does not exist (AC-7).
func danglingHeader(checkout documentCheckout, file string, link docconsistency.DesignLink) *verdict {
	return &verdict{2, "❌ BLOCKED: " + checkout.name(file) + ": its // Design: header names " + link.Page + ", which does not exist:\n" +
		"    " + link.Line + "\n" +
		"  Why: the header links a file to the page that documents it and holds Thomas's decisions about it; a link to no page binds the file to nothing.\n" +
		"  Fix: correct the header to name the page that documents this file, then retry.\n  ai/rules/architecture.md"}
}

// unreadableHeader is the refusal of an edit whose file's header cannot be read.
func unreadableHeader(checkout documentCheckout, file string, err error) *verdict {
	return &verdict{2, "❌ BLOCKED: the // Design: header of " + checkout.name(file) + " cannot be read: " + err.Error() +
		"\n  Why: the gate reads the header to name the design decisions the file is bound by, and is fail-closed.\n" +
		"  Fix: make the file readable, then retry.\n  ai/rules/architecture.md"}
}

// unreadablePage is the refusal of an edit owing a page that cannot be read.
func unreadablePage(checkout documentCheckout, page string, err error) *verdict {
	return &verdict{2, "❌ BLOCKED: " + checkout.name(page) + " cannot be read: " + err.Error() +
		"\n  Why: a // Design: header or the spec names it, and the gate cannot tell whether it records a decision.\n" +
		"  Fix: restore the page from git or make it readable, then retry.\n  ai/rules/architecture.md"}
}

// writeSectionLines appends to tb one list line per owed section: the page,
// the section and its lines, the Reads that clear it (owedSection.advice), and,
// for a page a file other than subject links, that file.
func writeSectionLines(tb *textbuf.Buffer, checkout documentCheckout, subject string, sections []owedSection) {
	for _, section := range sections {
		tb.Str("  - ").Str(checkout.name(section.page)).Str(", ").Str(docconsistency.DecisionsHeading).
			Str(" (lines ").Str(strconv.Itoa(section.start)).Str(" to ").Str(strconv.Itoa(section.end)).
			Str("): ").Str(section.advice)
		if section.via != "" && section.via != subject {
			tb.Str(" (the // Design: page of ").Str(checkout.name(section.via)).Byte(')')
		}
		tb.Byte('\n')
	}
}
