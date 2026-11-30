// VALIDATES: a section is read once the Reads of its page, taken together,
// returned every line from its heading through the heading that ends it, as
// the lines stand now, and the Reads a refusal advises for a section larger
// than one Read can return are each under the Read tool's cap and together
// record it.
// PREVENTS: a Design decisions section too large for one Read that no agent
// can ever record, so `le spec design judge` and the edit gate refuse forever
// (docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md, 74,194 bytes), and
// credit for partial reads that left a gap or read a line that changed since.
package readrecord

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// pageRange answers lines first to last (1-based, inclusive) of text as the
// Read tool returns them: joined by "\n", with no newline after the last.
func pageRange(text string, first, last int) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	return strings.Join(lines[first-1:last], "\n")
}

// recordRange records a Read of lines first to last of text into marker.
func recordRange(t *testing.T, marker, text string, first, last int) {
	t.Helper()
	total := strings.Count(text, "\n")
	if err := RecordRead(marker, pageRange(text, first, last), first, total); err != nil {
		t.Fatalf("record the Read of lines %d to %d: %v", first, last, err)
	}
}

// requireSectionRead asserts SectionRead's answer for heading of text.
func requireSectionRead(t *testing.T, marker, text, heading string, want bool, what string) {
	t.Helper()
	section, found := Find(Sections(text), heading)
	if !found {
		t.Fatalf("the section %q was not found", heading)
	}
	read, err := SectionRead(marker, section)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if read != want {
		t.Fatalf("%s: SectionRead answered %v, want %v", what, read, want)
	}
}

// TestPartialReadsTogetherRecordTheSection is the combination. Method: of
// recordPage's Design decisions section (lines 5 to 17, closed by line 19), a
// Read of lines 1 to 10 records no section; a second, overlapping Read of
// lines 8 to 19 completes it.
func TestPartialReadsTogetherRecordTheSection(t *testing.T) {
	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, marker, recordPage, 1, 10)
	requireSectionRead(t, marker, recordPage, "Design decisions", false, "after the first part")
	recordRange(t, marker, recordPage, 8, 19)
	requireSectionRead(t, marker, recordPage, "Design decisions", true, "after both overlapping parts")
}

// TestAGapBetweenPartialReadsLeavesTheSectionOwed is the gap. Method: Reads of
// lines 1 to 10 and 12 to 19 leave line 11 unread, so the section is owed; a
// Read of line 11 alone closes the gap. A Read that stops on the section's
// last line, short of the heading that ends it, leaves it owed too.
func TestAGapBetweenPartialReadsLeavesTheSectionOwed(t *testing.T) {
	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, marker, recordPage, 1, 10)
	recordRange(t, marker, recordPage, 12, 19)
	requireSectionRead(t, marker, recordPage, "Design decisions", false, "with line 11 unread")
	recordRange(t, marker, recordPage, 11, 11)
	requireSectionRead(t, marker, recordPage, "Design decisions", true, "once line 11 was read")

	short := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, short, recordPage, 5, 10)
	recordRange(t, short, recordPage, 11, 17)
	requireSectionRead(t, short, recordPage, "Design decisions", false, "with the closing heading unread")
}

// TestALineChangedAfterThePartialReadsOwesTheSection is the freshness. Method:
// two parts record the section; a line of it changed afterwards makes it
// owed, a change to another section leaves it read, and a line inserted
// above it, which moves every line of it, makes it owed: the parts read the
// lines at numbers they no longer stand at.
func TestALineChangedAfterThePartialReadsOwesTheSection(t *testing.T) {
	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, marker, recordPage, 1, 10)
	recordRange(t, marker, recordPage, 11, 19)
	requireSectionRead(t, marker, recordPage, "Design decisions", true, "after both parts")

	changed := strings.Replace(recordPage, "Inside.", "Inside, changed.", 1)
	requireSectionRead(t, marker, changed, "Design decisions", false, "after a line of the section changed")

	elsewhere := strings.Replace(recordPage, "JSON.", "JSON, always.", 1)
	requireSectionRead(t, marker, elsewhere, "Design decisions", true, "after another section changed")

	moved := strings.Replace(recordPage, "How it answers.\n", "How it answers.\nAnd why.\n", 1)
	requireSectionRead(t, marker, moved, "Design decisions", false, "after a line was inserted above it")
}

// TestPartialReadsSplitOnABlankLineLeaveNoGap is the blank line at a part's
// end. Method: line 12 of recordPage is blank, so a Read of lines 1 to 12
// returns text ending in "\n"; with a Read of lines 13 to 19 the section is
// read, so the blank line is recorded rather than dropped.
func TestPartialReadsSplitOnABlankLineLeaveNoGap(t *testing.T) {
	if line := strings.Split(recordPage, "\n")[11]; line != "" {
		t.Fatalf("line 12 of the fixture is %q, want a blank line", line)
	}
	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, marker, recordPage, 1, 12)
	recordRange(t, marker, recordPage, 13, 19)
	requireSectionRead(t, marker, recordPage, "Design decisions", true, "split after a blank line")
}

// TestTheWholeSectionReadStillRecordsIt is the record that stands without
// spans. Method: a Read of the section through its closing heading records
// the section line; a Read of the whole page writes no span line, only
// section lines.
func TestTheWholeSectionReadStillRecordsIt(t *testing.T) {
	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, marker, recordPage, 5, 19)
	section, _ := Find(Sections(recordPage), "Design decisions")
	body, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), section.Digest()+"\t"+section.Heading+"\n") {
		t.Fatalf("a Read of the whole section wrote no section line:\n%s", body)
	}
	requireSectionRead(t, marker, recordPage, "Design decisions", true, "after a Read of the whole section")

	whole := filepath.Join(t.TempDir(), ".section-read-page-sess")
	if err := RecordRead(whole, recordPage, 1, strings.Count(recordPage, "\n")+1); err != nil {
		t.Fatal(err)
	}
	body, err = os.ReadFile(whole)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), spanPrefix) {
		t.Fatalf("a Read of the whole page wrote a span line:\n%s", body)
	}
	requireSectionRead(t, whole, recordPage, "Design decisions", true, "after a Read of the whole page")
}

// TestAReadWiderThanTheAdvisedRangeRecordsTheSection pins that the advised
// range is a minimum, not an exact match: a Read covering it records the
// section however much more it returned. Method: of recordPage's Design
// decisions section, advised as lines 5 to 19, a Read of lines 3 to 20, which
// starts earlier and ends later and stops short of the page's end, records
// it; so do Reads of lines 2 to 12 and 10 to 21, each wider than the range
// at its outer end and neither holding the whole section, so no section line
// is written and the span records alone cover it.
func TestAReadWiderThanTheAdvisedRangeRecordsTheSection(t *testing.T) {
	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, marker, recordPage, 3, 20)
	requireSectionRead(t, marker, recordPage, "Design decisions", true, "after one Read wider at both ends")

	parts := filepath.Join(t.TempDir(), ".section-read-page-sess")
	recordRange(t, parts, recordPage, 2, 12)
	recordRange(t, parts, recordPage, 10, 21)
	requireSectionRead(t, parts, recordPage, "Design decisions", true, "after two Reads each wider at its outer end")
}

// TestASmallSectionIsAdvisedAsOneRead is the advice for a section that fits
// one Read: the offset and limit from its heading through Through, unchanged.
func TestASmallSectionIsAdvisedAsOneRead(t *testing.T) {
	section, _ := Find(Sections(recordPage), "Design decisions")
	parts := section.ReadParts()
	if len(parts) != 1 || parts[0] != (ReadPart{Offset: 5, Limit: 15}) {
		t.Fatalf("the section is advised as %v, want one Read of offset 5 and limit 15", parts)
	}
	if advice := section.ReadAdvice(); advice != "Read it with offset 5 and limit 15" {
		t.Fatalf("the advice is %q", advice)
	}
}

// largePage is a page whose Design decisions section holds 2,400 rows of
// about 100 bytes, several times what one Read returns, then a closing
// section.
func largePage() string {
	var page strings.Builder
	page.WriteString("# Large\n\nIntro.\n\n## Design decisions\n\n| Decision | It forbids | Source | Date |\n|---|---|---|---|\n")
	for index := range 2400 {
		page.WriteString("| Decision ")
		page.WriteString(strconv.Itoa(index))
		page.WriteString(" keeps this section larger than one Read | Nothing | plan/records/a.md | 2026-11-28 |\n")
	}
	page.WriteString("\n## After\n\nDone.\n")
	return page.String()
}

// TestTheAdvisedPartsOfALargeSectionAreSatisfiable is the advice for a
// section too large for one Read. Method: ReadParts covers the heading through
// Through in consecutive parts, each within partOctetsMax and partLinesMax,
// and ReadAdvice names every part and says they count together; recording a
// Read of each part, as advised, records the section, and every record line
// stays inside bufio.Scanner's token limit. One part left unread leaves it
// owed.
func TestTheAdvisedPartsOfALargeSectionAreSatisfiable(t *testing.T) {
	page := largePage()
	section, found := Find(Sections(page), "Design decisions")
	if !found {
		t.Fatal("the section was not found")
	}
	parts := section.ReadParts()
	if len(parts) < 2 {
		t.Fatalf("a %d-byte section is advised as %d Read(s), want parts", len(section.Text), len(parts))
	}
	lines := strings.Split(strings.TrimSuffix(page, "\n"), "\n")
	next := section.Start
	for _, part := range parts {
		if part.Offset != next {
			t.Fatalf("a part starts at line %d, want %d: %v", part.Offset, next, parts)
		}
		// The last part also returns the blank line and the heading that close
		// the section, past End; the bounds are on the section's own text.
		textLast := min(part.Last(), section.End)
		octets := len(strings.Join(lines[part.Offset-1:textLast], "\n"))
		if octets > partOctetsMax {
			t.Errorf("part %v returns %d bytes of the section, over %d", part, octets, partOctetsMax)
		}
		if count := textLast - part.Offset + 1; count > partLinesMax {
			t.Errorf("part %v returns %d lines of the section, over %d", part, count, partLinesMax)
		}
		next = part.Last() + 1
	}
	if next != section.Through+1 {
		t.Fatalf("the parts end at line %d, want %d (Through)", next-1, section.Through)
	}
	advice := section.ReadAdvice()
	if !strings.Contains(advice, strconv.Itoa(len(parts))+" parts, which count together") {
		t.Errorf("the advice does not say the parts count together: %q", advice)
	}
	for _, part := range parts {
		if !strings.Contains(advice, "offset "+strconv.Itoa(part.Offset)+" and limit "+strconv.Itoa(part.Limit)) {
			t.Errorf("the advice does not name part %v: %q", part, advice)
		}
	}

	marker := filepath.Join(t.TempDir(), ".section-read-page-sess")
	for _, part := range parts[:len(parts)-1] {
		recordRange(t, marker, page, part.Offset, part.Last())
	}
	requireSectionRead(t, marker, page, "Design decisions", false, "with the last part unread")
	last := parts[len(parts)-1]
	recordRange(t, marker, page, last.Offset, last.Last())
	requireSectionRead(t, marker, page, "Design decisions", true, "after every advised part")

	// A single Read of more lines than one record line carries.
	recordRange(t, marker, page, 1, 2300)
	file, err := os.Open(marker)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only
	scanner := bufio.NewScanner(file)
	spans := 0
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), spanPrefix) {
			spans++
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("a record line is too long to scan: %v", err)
	}
	if spans < len(parts)+3 {
		t.Fatalf("the record holds %d span lines, want the 2,300-line Read split across several", spans)
	}
	requireSectionRead(t, marker, page, "Design decisions", true, "after a Read wider than one record line")
}
