// VALIDATES: a section read record is written only for a section a Read
// returned whole, and stays current until that section's text changes
// (spec-design-needs-owner-approval, AC-4, AC-5,
// the record format both the Read hook and the judge read).
// PREVENTS: credit for a Read that stopped inside the section, and credit that
// survives a decision row added after the read.
package readrecord

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// recordPage is a page with prose, a two-row section, a subsection inside it,
// and a later section.
const recordPage = "# Widget\n\nHow it answers.\n\n## Design decisions\n\n| Decision | It forbids | Source | Date |\n" +
	"|---|---|---|---|\n| One | Two | plan/records/a.md | 2026-08-21 |\n\n### Detail\n\nInside.\n\n" +
	"```\n## Not a heading\n```\n\n## Wire format\n\nJSON.\n"

// TestSectionRecordFollowsTheSection is the record's contract. Method: the
// section spans its heading to its last non-blank line, subsection and fence
// included; a Read cut before the next heading records no read of it; a Read of the
// whole page records it; a row added to the section stales the record, and an
// edit of another section does not.
func TestSectionRecordFollowsTheSection(t *testing.T) {
	section, found := Find(Sections(recordPage), "Design decisions")
	if !found {
		t.Fatal("the section was not found")
	}
	if section.Start != 5 || section.End != 17 {
		t.Fatalf("the section spans lines %d to %d, want 5 to 17", section.Start, section.End)
	}
	if _, found := Find(Sections(recordPage), "Not a heading"); found {
		t.Fatal("a line inside a fence was read as a heading")
	}

	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	lines := strings.Split(strings.TrimSuffix(recordPage, "\n"), "\n")
	cut := strings.Join(lines[:section.End], "\n")
	if err := RecordRead(marker, cut, 1, len(lines)); err != nil {
		t.Fatal(err)
	}
	if read, err := SectionRead(marker, section); err != nil || read {
		t.Fatalf("a Read that stopped before the next heading recorded the section (read %v, err %v)", read, err)
	}

	if err := RecordRead(marker, recordPage, 1, len(lines)); err != nil {
		t.Fatal(err)
	}
	if read, err := SectionRead(marker, section); err != nil || !read {
		t.Fatalf("a whole Read did not record the section (read %v, err %v)", read, err)
	}

	edited := strings.Replace(recordPage, "JSON.", "JSON, always.", 1)
	if same, _ := Find(Sections(edited), "Design decisions"); same.Digest() != section.Digest() {
		t.Fatal("an edit of another section changed this section's digest")
	}
	grown := strings.Replace(recordPage, "2026-08-21 |\n", "2026-08-21 |\n| Three | Four | plan/records/b.md | 2026-11-20 |\n", 1)
	added, _ := Find(Sections(grown), "Design decisions")
	if read, err := SectionRead(marker, added); err != nil || read {
		t.Fatalf("a record of the old section counts for the grown one (read %v, err %v)", read, err)
	}
}

// lastSectionPage is a page whose last section is Design decisions, ending in
// a newline: nine lines, the section lines 5 to 9.
const lastSectionPage = "# Widget\n\nHow it answers.\n\n## Design decisions\n\n| Decision | It forbids |\n" +
	"|---|---|\n| One | Two |\n"

// TestLastSectionReadToTheEndIsRecorded is the record of a section that runs
// to the page's last line. Method: a Read of the whole page records it, both
// when total counts the empty line after the final newline (the Read tool's
// totalLines) and when it does not; a Read that stopped one line short of the
// end does not make SectionRead true under either count.
// PREVENTS: a Design decisions section at the end of a page that no Read can
// ever record, so the edit hook and `le spec design judge` refuse forever.
func TestLastSectionReadToTheEndIsRecorded(t *testing.T) {
	section, found := Find(Sections(lastSectionPage), "Design decisions")
	if !found {
		t.Fatal("the section was not found")
	}
	if section.Start != 5 || section.End != 9 {
		t.Fatalf("the section spans lines %d to %d, want 5 to 9", section.Start, section.End)
	}
	count := strings.Count(lastSectionPage, "\n")
	lines := strings.Split(strings.TrimSuffix(lastSectionPage, "\n"), "\n")
	cut := strings.Join(lines[:len(lines)-1], "\n")
	for _, total := range []int{count + 1, count} {
		whole := filepath.Join(t.TempDir(), ".section-read-page-sess")
		if err := RecordRead(whole, lastSectionPage, 1, total); err != nil {
			t.Fatal(err)
		}
		if read, err := SectionRead(whole, section); err != nil || !read {
			t.Fatalf("a whole Read with total %d did not record the last section (read %v, err %v)", total, read, err)
		}
		short := filepath.Join(t.TempDir(), ".section-read-page-sess")
		if err := RecordRead(short, cut, 1, total); err != nil {
			t.Fatal(err)
		}
		if read, err := SectionRead(short, section); err != nil || read {
			t.Fatalf("a Read one line short with total %d recorded the last section (read %v, err %v)", total, read, err)
		}
	}
}

// TestSectionThroughNamesTheLineToReach is the line a Read must reach to
// record a section. Method: a section closed by a later heading of its level
// or a higher one reaches that heading's line, a subsection closed by the same
// heading reaches it too, and the last section, like the page's title,
// reaches the page's last line; ReadLimit counts the lines from the heading
// through that line.
// PREVENTS: a refusal whose advised Read stops before the closing heading and
// so records nothing.
func TestSectionThroughNamesTheLineToReach(t *testing.T) {
	sections := Sections(recordPage)
	want := []struct {
		heading string
		through int
		limit   int
	}{
		{"Widget", 21, 21},
		{"Design decisions", 19, 15},
		{"Detail", 19, 9},
		{"Wire format", 21, 3},
	}
	for _, row := range want {
		section, found := Find(sections, row.heading)
		if !found {
			t.Fatalf("the section %q was not found", row.heading)
		}
		if section.Through != row.through {
			t.Errorf("section %q reaches line %d, want %d", row.heading, section.Through, row.through)
		}
		if section.ReadLimit() != row.limit {
			t.Errorf("section %q has read limit %d, want %d", row.heading, section.ReadLimit(), row.limit)
		}
	}
	last, _ := Find(Sections(lastSectionPage), "Design decisions")
	if last.Through != 9 || last.ReadLimit() != 5 {
		t.Errorf("the last section reaches line %d with limit %d, want 9 and 5", last.Through, last.ReadLimit())
	}
}

// TestCompleteSectionsAndWholeDigest verifies the pure in-memory helpers shared
// by RecordRead and the Antigravity transcript reader. Method: CompleteSections
// excludes an unclosed trailing section when reachesEnd is false and includes
// it when reachesEnd is true; WholeDigest treats CRLF, LF and missing final
// newline identically while changing when file content changes.
func TestCompleteSectionsAndWholeDigest(t *testing.T) {
	lines := strings.Split(strings.TrimSuffix(recordPage, "\n"), "\n")
	cut := strings.Join(lines[:17], "\n")
	if _, found := Find(CompleteSections(cut, false), "Design decisions"); found {
		t.Error("CompleteSections included an unclosed section when reachesEnd is false")
	}
	if _, found := Find(CompleteSections(recordPage, false), "Design decisions"); !found {
		t.Error("CompleteSections dropped a closed section when reachesEnd is false")
	}
	if _, found := Find(CompleteSections(recordPage, false), "Wire format"); found {
		t.Error("CompleteSections included the unclosed last section when reachesEnd is false")
	}
	if _, found := Find(CompleteSections(recordPage, true), "Wire format"); !found {
		t.Error("CompleteSections dropped the last section when reachesEnd is true")
	}

	base := WholeDigest("# Door\n\nRule.\n")
	if got := WholeDigest("# Door\r\n\r\nRule.\r\n"); got != base {
		t.Errorf("WholeDigest differed on CRLF: got %s, want %s", got, base)
	}
	if got := WholeDigest("# Door\n\nRule."); got != base {
		t.Errorf("WholeDigest differed without trailing newline: got %s, want %s", got, base)
	}
	if got := WholeDigest("# Door\n\nChanged.\n"); got == base {
		t.Error("WholeDigest did not change when content changed")
	}
}

const sampleRFCText = `Network Working Group                                         A. Author
Request for Comments: 9999                                    Example

Table of Contents

   1.  Introduction  . . . . . . . . . . . . . . . . . . . . . . . .   2
   4.  Message Formats . . . . . . . . . . . . . . . . . . . . . . .   2
1. Introduction .... 2

Author                       Standards Track                    [Page 1]
` + "\f" + `
RFC 9999                    Sample Protocol                   August 2026


1.  Introduction

   This document specifies a sample protocol.
   1. Indented list item is not a heading.

4.  Message Formats

   All messages share a common header.
24 octet table row is not a heading.

4.1.  Message Header Format

   The header is 19 octets.

4.1.2.  Extended Header

   Extended messages carry up to 65535 octets.

Author                       Standards Track                    [Page 2]
` + "\f" + `
RFC 9999                    Sample Protocol                   August 2026


Appendix A.  Comparison with Earlier Versions

   Summarizes differences.

Appendix F.1.  Sub-Appendix Details

   Extra operational notes.
`

const sampleUnnumberedText = `**********************************
Network Operating System Interface
**********************************

NOS Installer
=============

First, the installer must update the boot environment.
`

// TestReadrecordTextSectionsAndWholePlainTextRead verifies plain-text RFC/draft
// section parsing, FindTextSection lookup, LineRangeSection boundaries,
// WholeSection, and RecordRead + SectionRead on both whole and partial plain
// text reads (including Assumption A-3 corpus texts when the checkout is
// reachable).
func TestReadrecordTextSectionsAndWholePlainTextRead(t *testing.T) {
	sections := TextSections(sampleRFCText)
	wantHeadings := []string{
		"1. Introduction",
		"4. Message Formats",
		"4.1. Message Header Format",
		"4.1.2. Extended Header",
		"Appendix A. Comparison with Earlier Versions",
		"Appendix F.1. Sub-Appendix Details",
	}
	if len(sections) != len(wantHeadings) {
		t.Fatalf("TextSections found %d sections (%+v), want %d", len(sections), sections, len(wantHeadings))
	}
	for index, want := range wantHeadings {
		if sections[index].Heading != want {
			t.Errorf("section[%d].Heading = %q, want %q", index, sections[index].Heading, want)
		}
	}

	// Hierarchy: section 4 spans 4.1 and 4.1.2 up to Appendix A.
	sec4, found := FindTextSection(sections, "4")
	if !found {
		t.Fatal("FindTextSection(4) missed")
	}
	secAppA, found := FindTextSection(sections, "Appendix A")
	if !found {
		t.Fatal("FindTextSection(Appendix A) missed")
	}
	if sec4.Through != secAppA.Start {
		t.Errorf("section 4 Through = %d, want Appendix A Start %d", sec4.Through, secAppA.Start)
	}

	queries := []struct {
		query string
		want  string
	}{
		{"1", "1. Introduction"},
		{"1.", "1. Introduction"},
		{"Section 4.1", "4.1. Message Header Format"},
		{"§4.1.2", "4.1.2. Extended Header"},
		{"4.1.  Message Header Format", "4.1. Message Header Format"},
		{"4.1 Message Header Format", "4.1. Message Header Format"},
		{"Message Header Format", "4.1. Message Header Format"},
		{"Appendix A", "Appendix A. Comparison with Earlier Versions"},
		{"A", "Appendix A. Comparison with Earlier Versions"},
		{"Appendix F.1", "Appendix F.1. Sub-Appendix Details"},
		{"F.1", "Appendix F.1. Sub-Appendix Details"},
	}
	for _, tc := range queries {
		got, ok := FindTextSection(sections, tc.query)
		if !ok || got.Heading != tc.want {
			t.Errorf("FindTextSection(%q) = (%q, %v), want (%q, true)", tc.query, got.Heading, ok, tc.want)
		}
	}
	for _, missing := range []string{"", "99", "Appendix Z", "Nonexistent"} {
		if got, ok := FindTextSection(sections, missing); ok {
			t.Errorf("FindTextSection(%q) unexpectedly matched %q", missing, got.Heading)
		}
	}

	// LineRangeSection boundary validation.
	totalLines := len(pageLines(sampleRFCText))
	if _, ok := LineRangeSection(sampleRFCText, 0, 5); ok {
		t.Error("LineRangeSection accepted start=0")
	}
	if _, ok := LineRangeSection(sampleRFCText, -1, 5); ok {
		t.Error("LineRangeSection accepted negative start")
	}
	if _, ok := LineRangeSection(sampleRFCText, 5, 3); ok {
		t.Error("LineRangeSection accepted start > through")
	}
	if _, ok := LineRangeSection(sampleRFCText, 1, totalLines+1); ok {
		t.Error("LineRangeSection accepted through > totalLines")
	}
	if _, ok := LineRangeSection("", 1, 1); ok {
		t.Error("LineRangeSection accepted non-empty range on empty text")
	}
	wantLastHeading := "lines " + strconv.Itoa(totalLines) + "-" + strconv.Itoa(totalLines)
	lastOnly, ok := LineRangeSection(sampleRFCText, totalLines, totalLines)
	if !ok || lastOnly.Start != totalLines || lastOnly.Through != totalLines || lastOnly.Heading != wantLastHeading {
		t.Fatalf("LineRangeSection(last, last) = (%+v, %v), want valid single-line section %q", lastOnly, ok, wantLastHeading)
	}
	fullRange, ok := LineRangeSection(sampleRFCText, 1, totalLines)
	if !ok || fullRange.Start != 1 || fullRange.Through != totalLines {
		t.Fatalf("LineRangeSection(1, total) = (%+v, %v), want valid full range", fullRange, ok)
	}

	// WholeSection on unnumbered publisher text.
	wholeUnnumbered := WholeSection(sampleUnnumberedText)
	unnumberedTotal := len(pageLines(sampleUnnumberedText))
	if wholeUnnumbered.Heading != wholeSectionHeading || wholeUnnumbered.Start != 1 || wholeUnnumbered.Through != unnumberedTotal {
		t.Fatalf("WholeSection = %+v, want Heading=%q 1..%d", wholeUnnumbered, wholeSectionHeading, unnumberedTotal)
	}
	if emptyWhole := WholeSection(""); emptyWhole.Heading != wholeSectionHeading || emptyWhole.Start != 0 || emptyWhole.Through != 0 {
		t.Fatalf("WholeSection(empty) = %+v, want zero range", emptyWhole)
	}

	// Whole-file RecordRead on plain text writes span records so SectionRead passes.
	wholeMarker := filepath.Join(t.TempDir(), ".section-read-rfc-whole")
	if err := RecordRead(wholeMarker, sampleRFCText, 1, totalLines+1); err != nil {
		t.Fatalf("RecordRead whole plain text: %v", err)
	}
	for _, sec := range sections {
		read, err := SectionRead(wholeMarker, sec)
		if err != nil || !read {
			t.Errorf("SectionRead(%q) after whole plain-text read = (%v, %v), want (true, nil)", sec.Heading, read, err)
		}
	}
	if read, err := SectionRead(wholeMarker, WholeSection(sampleRFCText)); err != nil || !read {
		t.Errorf("SectionRead(Whole) after whole plain-text read = (%v, %v), want (true, nil)", read, err)
	}
	if read, err := SectionRead(wholeMarker, fullRange); err != nil || !read {
		t.Errorf("SectionRead(fullRange) after whole plain-text read = (%v, %v), want (true, nil)", read, err)
	}

	// Changing a line inside 4.1.2 stales that section while leaving section 1 valid.
	mutatedText := strings.Replace(sampleRFCText, "65535 octets", "4096 octets", 1)
	mutatedSections := TextSections(mutatedText)
	mutated412, _ := FindTextSection(mutatedSections, "4.1.2")
	if read, err := SectionRead(wholeMarker, mutated412); err != nil || read {
		t.Errorf("SectionRead(mutated 4.1.2) = (%v, %v), want (false, nil)", read, err)
	}
	unchanged1, _ := FindTextSection(mutatedSections, "1")
	if read, err := SectionRead(wholeMarker, unchanged1); err != nil || !read {
		t.Errorf("SectionRead(unchanged 1) = (%v, %v), want (true, nil)", read, err)
	}

	// Partial plain-text reads verify only covered sections and combine across calls.
	partialMarker := filepath.Join(t.TempDir(), ".section-read-rfc-partial")
	sec1, _ := FindTextSection(sections, "1")
	sec41, _ := FindTextSection(sections, "4.1")
	sec412, _ := FindTextSection(sections, "4.1.2")
	rfcLines := pageLines(sampleRFCText)
	part1 := strings.Join(rfcLines[sec1.Start-1:sec1.Through], "\n")
	if err := RecordRead(partialMarker, part1, sec1.Start, totalLines); err != nil {
		t.Fatalf("RecordRead partial plain text: %v", err)
	}
	if read, err := SectionRead(partialMarker, sec1); err != nil || !read {
		t.Errorf("SectionRead(1) after reading 1 range = (%v, %v), want (true, nil)", read, err)
	}
	if read, err := SectionRead(partialMarker, sec412); err != nil || read {
		t.Errorf("SectionRead(4.1.2) before reading 4.1.2 = (%v, %v), want (false, nil)", read, err)
	}
	part2 := strings.Join(rfcLines[sec412.Start-1:sec412.Through], "\n")
	if err := RecordRead(partialMarker, part2, sec412.Start, totalLines); err != nil {
		t.Fatalf("RecordRead second partial plain text: %v", err)
	}
	if read, err := SectionRead(partialMarker, sec412); err != nil || !read {
		t.Errorf("SectionRead(4.1.2) after reading 4.1.2 range = (%v, %v), want (true, nil)", read, err)
	}

	// Reading parent section 4.1 covers its child 4.1.2 without covering disjoint Appendix A.
	parentMarker := filepath.Join(t.TempDir(), ".section-read-rfc-parent")
	parentPart := strings.Join(rfcLines[sec41.Start-1:sec41.Through], "\n")
	if err := RecordRead(parentMarker, parentPart, sec41.Start, totalLines); err != nil {
		t.Fatalf("RecordRead parent section plain text: %v", err)
	}
	if read, err := SectionRead(parentMarker, sec41); err != nil || !read {
		t.Errorf("SectionRead(4.1) after reading 4.1 range = (%v, %v), want (true, nil)", read, err)
	}
	if read, err := SectionRead(parentMarker, sec412); err != nil || !read {
		t.Errorf("SectionRead(4.1.2) after reading parent 4.1 range = (%v, %v), want (true, nil)", read, err)
	}
	if read, err := SectionRead(parentMarker, secAppA); err != nil || read {
		t.Errorf("SectionRead(Appendix A) after reading 4.1 range = (%v, %v), want (false, nil)", read, err)
	}

	// Whole-file RecordRead on unnumbered publisher text.
	unnumberedMarker := filepath.Join(t.TempDir(), ".section-read-onie")
	if err := RecordRead(unnumberedMarker, sampleUnnumberedText, 1, unnumberedTotal+1); err != nil {
		t.Fatalf("RecordRead unnumbered text: %v", err)
	}
	if read, err := SectionRead(unnumberedMarker, wholeUnnumbered); err != nil || !read {
		t.Errorf("SectionRead(Whole unnumbered) = (%v, %v), want (true, nil)", read, err)
	}

	// Regression: RecordTextRead on plain text containing column-0 `# ` / `## `
	// lines (such as RFC 8032 Python comments or openconfig-gnmi-authentication.txt)
	// MUST write line spans even on whole-file reads so SectionRead verifies
	// Whole, LineRangeSection, and TextSections.
	hashText := "## Upstream Heading\n\n1.  Protocol Rule\n\n# comment at col 0\n   The rule holds.\n"
	hashMarker := filepath.Join(t.TempDir(), ".section-read-hash-txt")
	if err := RecordTextRead(hashMarker, hashText, 1); err != nil {
		t.Fatalf("RecordTextRead hash text: %v", err)
	}
	if read, err := SectionRead(hashMarker, WholeSection(hashText)); err != nil || !read {
		t.Errorf("SectionRead(Whole hash text) = (%v, %v), want (true, nil)", read, err)
	}
	hashSec1, foundHash1 := FindTextSection(TextSections(hashText), "1")
	if !foundHash1 {
		t.Fatal("FindTextSection(hashText, 1) missed")
	}
	if read, err := SectionRead(hashMarker, hashSec1); err != nil || !read {
		t.Errorf("SectionRead(hash text sec 1) = (%v, %v), want (true, nil)", read, err)
	}
	hashRange, okHashRange := LineRangeSection(hashText, 1, 5)
	if !okHashRange {
		t.Fatal("LineRangeSection(hashText, 1, 5) failed")
	}
	if read, err := SectionRead(hashMarker, hashRange); err != nil || !read {
		t.Errorf("SectionRead(hash text lines 1-5) = (%v, %v), want (true, nil)", read, err)
	}

	// Assumption A-3 corpus validation when running inside the Ze checkout.
	root, err := lepath.Root()
	if err != nil {
		return
	}
	corpusChecks := []struct {
		rel   string
		query string
	}{
		{"standards/rfc/full/rfc4271.txt", "4.1"},
		{"standards/rfc/full/rfc4271.txt", "Appendix A"},
		{"standards/rfc/full/rfc7606.txt", "3"},
		{"standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt", "8.1"},
	}
	for _, tc := range corpusChecks {
		raw, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(tc.rel)))
		if readErr != nil {
			t.Errorf("read corpus file %s: %v", tc.rel, readErr)
			continue
		}
		got, ok := FindTextSection(TextSections(string(raw)), tc.query)
		if !ok {
			t.Errorf("FindTextSection(%s, %q) missed", tc.rel, tc.query)
			continue
		}
		if got.Start < 1 || got.End < got.Start || got.Through < got.End {
			t.Errorf("FindTextSection(%s, %q) invalid bounds: %+v", tc.rel, tc.query, got)
		}
	}
	onieRaw, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash("standards/onie/full/onie-nos-interface.txt")))
	if readErr != nil {
		t.Errorf("read onie-nos-interface.txt: %v", readErr)
	} else {
		onieWhole := WholeSection(string(onieRaw))
		if onieWhole.Start != 1 || onieWhole.Through == 0 {
			t.Errorf("WholeSection(onie-nos-interface.txt) = %+v, want non-empty 1..N", onieWhole)
		}
	}
}

// TestTextReadOfAFileThatOpensWithAByteOrderMark verifies that a Read of a
// plain text which opens with a byte order mark counts as a read of its lines.
//
// VALIDATES: the record of what the Read tool returned, which holds no mark,
// covers line 1 of the file, which holds one.
// PREVENTS: a judge that no read can satisfy, because rfc9293.txt opens with one.
func TestTextReadOfAFileThatOpensWithAByteOrderMark(t *testing.T) {
	const returned = "Internet Engineering Task Force\nSTD: 7\nend"
	section, ok := LineRangeSection("\ufeff"+returned+"\n", 1, 3)
	if !ok {
		t.Fatal("LineRangeSection found no lines")
	}

	marker := filepath.Join(t.TempDir(), "marker")
	if err := RecordTextRead(marker, returned, 1); err != nil {
		t.Fatalf("RecordTextRead: %v", err)
	}
	if read, err := SectionRead(marker, section); err != nil || !read {
		t.Errorf("SectionRead = (%v, %v), want (true, nil)", read, err)
	}

	changed := filepath.Join(t.TempDir(), "changed")
	if err := RecordTextRead(changed, "Another first line\nSTD: 7\nend", 1); err != nil {
		t.Fatalf("RecordTextRead: %v", err)
	}
	if read, err := SectionRead(changed, section); err != nil || read {
		t.Errorf("SectionRead of another text = (%v, %v), want (false, nil)", read, err)
	}
}
