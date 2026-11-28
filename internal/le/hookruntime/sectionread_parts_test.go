// VALIDATES: the edit gate's refusal for a Design decisions section too large
// for one Read advises parts, each under the Read tool's cap, and the Read
// hook's records of those parts, taken together, clear the section; a part
// left unread leaves it owed.
// PREVENTS: a refusal whose advised Read the Read tool itself refuses ("File
// content (29391 tokens) exceeds maximum allowed tokens (25000)"), so an edit
// of a file whose design page holds such a section is refused forever.
package hookruntime

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// advisedPart matches one Read a refusal advises: its offset and its limit.
var advisedPart = regexp.MustCompile(`offset (\d+) and limit (\d+)`)

// largeDecisionsPageText is the design page with 1,500 lines of prose inside
// its Design decisions section, about 100 KB, then the closing section.
func largeDecisionsPageText() string {
	var page strings.Builder
	page.WriteString("# Widget\n\nHow the widget answers.\n\n" + decisionsHeading + "\n\n" +
		"| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
		"| The widget answers data and the surface renders it | Rendering text in the widget | plan/records/widget.md | 2026-08-21 |\n\n")
	for index := range 1500 {
		page.WriteString("Line ")
		page.WriteString(strconv.Itoa(index))
		page.WriteString(" of the decisions keeps this section larger than one Read returns.\n")
	}
	page.WriteString("\n## Wire format\n\nThe answer is JSON.\n")
	return page.String()
}

// advisedParts answers the offset and the last line of each Read the refusal
// line for the page advises.
func advisedParts(t *testing.T, message string) [][2]int {
	t.Helper()
	for line := range strings.SplitSeq(message, "\n") {
		if !strings.Contains(line, decisionsPage) {
			continue
		}
		if !strings.Contains(line, "parts, which count together") {
			t.Fatalf("the refusal advises no parts for a section too large for one Read: %q", line)
		}
		var parts [][2]int
		for _, match := range advisedPart.FindAllStringSubmatch(line, -1) {
			offset, err := strconv.Atoi(match[1])
			if err != nil {
				t.Fatal(err)
			}
			limit, err := strconv.Atoi(match[2])
			if err != nil {
				t.Fatal(err)
			}
			parts = append(parts, [2]int{offset, offset + limit - 1})
		}
		return parts
	}
	t.Fatalf("the refusal does not name %s: %q", decisionsPage, message)
	return nil
}

// TestDesignPageGateAdvisesALargeSectionInParts is the large section through
// the real hooks. Method: the page's section is about 100 KB; the edit is
// refused with the section advised in parts; the Read hook sees a Read of
// every part but the last, and the edit is still refused; once it sees the
// last part, the edit passes.
func TestDesignPageGateAdvisesALargeSectionInParts(t *testing.T) {
	root := t.TempDir()
	writeDecisionsFixture(t, root)
	page := largeDecisionsPageText()
	writeFixtureFile(t, root, decisionsPage, page)

	code, message := editMessage(t, root, decisionsEditPayload("", decisionsCodeFile))
	if code != 2 {
		t.Fatalf("an edit owing the large section exited %d, want 2: %q", code, message)
	}
	parts := advisedParts(t, message)
	if len(parts) < 2 {
		t.Fatalf("the refusal advises %d Read(s), want parts: %q", len(parts), message)
	}
	lines := strings.Split(strings.TrimSuffix(page, "\n"), "\n")
	for _, part := range parts {
		if octets := len(strings.Join(lines[part[0]-1:part[1]], "\n")); octets > 31000 {
			t.Fatalf("an advised part, lines %d to %d, returns %d bytes, more than one Read should", part[0], part[1], octets)
		}
	}

	for _, part := range parts[:len(parts)-1] {
		readPageRange(t, root, "", decisionsPage, page, part[0], part[1])
	}
	requireDecisionsOwed(t, root)
	last := parts[len(parts)-1]
	readPageRange(t, root, "", decisionsPage, page, last[0], last[1])
	requireDecisionsCleared(t, root, "")
}

// TestDesignPageGateOwesAChangedLineAfterPartialReads is the freshness through
// the hooks. Method: two Reads that split the small section clear it; a word
// changed in the section's decision row owes it again.
func TestDesignPageGateOwesAChangedLineAfterPartialReads(t *testing.T) {
	root := t.TempDir()
	writeDecisionsFixture(t, root)
	readPageRange(t, root, "", decisionsPage, decisionsPageText, 5, 7)
	readPageRange(t, root, "", decisionsPage, decisionsPageText, 8, 11)
	requireDecisionsCleared(t, root, "")

	changed := strings.Replace(decisionsPageText, "Rendering text in the widget", "Rendering any text in the widget", 1)
	writeFixtureFile(t, root, decisionsPage, changed)
	requireDecisionsOwed(t, root)
}
