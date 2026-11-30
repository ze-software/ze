// VALIDATES: a Read of the Go style guide records its sections the way a Read
// of any other markdown page does, so `le spec design judge` finds the record
// of a style guide section a spec's Design documents row cites.
// PREVENTS: the refusal of 2026-11-29, where a judge read the cheat sheet
// section, then the whole guide, and the judge action still answered "this
// agent has not read 1 section(s)": the Read hook kept only the whole-read
// marker for a gated document, and the judge asks for the section record.
package hookruntime

import (
	"testing"

	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// guideSectionHeading is the section a Design documents row cites, with the
// parenthesis the real heading carries.
const guideSectionHeading = "Ze Go cheat sheet (write this on the first draft)"

// guideSectionsText is a style guide of 13 lines: the cited section is lines
// 5 to 9, and the heading that ends it is line 11.
const guideSectionsText = "# Ze Go Style\n\nThe standard.\n\n## " + guideSectionHeading + "\n\n" +
	"| Need | Write |\n|------|-------|\n| Build text | textbuf |\n" +
	"\n## The rules a reader applies\n\nRules.\n"

// guideSectionRead answers what `le spec design judge` answers for the cited
// section of the style guide and agent: the lookup of sectionRead in
// internal/le/spec/design/judge.go, over readrecord.Stores.
func guideSectionRead(t *testing.T, root, agent string) bool {
	t.Helper()
	fingerprint, err := lepath.AgentFingerprint(decisionsSession, agent)
	if err != nil {
		t.Fatal(err)
	}
	section, found := readrecord.Find(readrecord.Sections(guideSectionsText), guideSectionHeading)
	if !found {
		t.Fatalf("the fixture guide holds no section %q", guideSectionHeading)
	}
	for _, store := range readrecord.Stores(root) {
		read, err := readrecord.SectionRead(readrecord.SectionMarker(store.Dir, store.Key(styleGuidePath), fingerprint), section)
		if err != nil {
			t.Fatal(err)
		}
		if read {
			return true
		}
	}
	return false
}

// guideWholeRead reports whether the style gate's whole-read marker exists
// for agent.
func guideWholeRead(t *testing.T, root, agent string) bool {
	t.Helper()
	fingerprint, err := lepath.AgentFingerprint(decisionsSession, agent)
	if err != nil {
		t.Fatal(err)
	}
	return recorded(readrecord.WholeReadMarker(readrecord.SessionDir(root), styleGuidePath, fingerprint))
}

// TestStyleGuideReadRecordsItsSections drives the Read hook entry point over
// the style guide. Method: with no read the judge's lookup answers unread; a
// subagent's Read of the section's advised range (heading through the heading
// that ends it) records the section and leaves the whole-read marker
// unwritten, so the Go edit gate still owes the whole guide; another agent
// stays unread; a Read of the whole guide records the section and the marker.
func TestStyleGuideReadRecordsItsSections(t *testing.T) {
	const judge, other = "judge-agent", "other-agent"

	ranged := t.TempDir()
	writeFixtureFile(t, ranged, styleGuidePath, guideSectionsText)
	if guideSectionRead(t, ranged, judge) {
		t.Fatal("the section counts as read before any Read of the guide")
	}
	readPageRange(t, ranged, judge, styleGuidePath, guideSectionsText, 5, 11)
	if !guideSectionRead(t, ranged, judge) {
		t.Fatal("a Read of lines 5 to 11 of the style guide left its cheat sheet section unread for the judge")
	}
	if guideWholeRead(t, ranged, judge) {
		t.Fatal("a Read of part of the style guide wrote the whole-read marker the Go edit gate asks for")
	}
	if guideSectionRead(t, ranged, other) {
		t.Fatal("one agent's Read of the section counts for another agent")
	}

	whole := t.TempDir()
	writeFixtureFile(t, whole, styleGuidePath, guideSectionsText)
	readWholePage(t, whole, judge, styleGuidePath, guideSectionsText)
	if !guideSectionRead(t, whole, judge) {
		t.Fatal("a Read of the whole style guide left its cheat sheet section unread for the judge")
	}
	if !guideWholeRead(t, whole, judge) {
		t.Fatal("a Read of the whole style guide wrote no whole-read marker")
	}
}
