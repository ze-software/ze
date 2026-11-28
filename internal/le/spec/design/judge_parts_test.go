// VALIDATES: `le spec design judge` advises a section too large for one read
// in parts, under Claude Code and under Antigravity, and counts the reads of
// those parts together, so a judge that followed the advice records its
// verdict; a part left unread leaves the section owed.
// PREVENTS: the judge refusal met on the Design decisions section of
// docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md (lines 46 to 1050, about
// 29,000 tokens): read in two Reads, it was still "not read", and the one
// Read it advised was over the Read tool's cap, so no judge could judge a
// spec citing it.
package specdesign_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/doc/readrecord"
)

// largeWidgetPageText is the widget page with 1,500 lines of prose inside its
// Design decisions section, about 100 KB, after the decision row.
func largeWidgetPageText() string {
	var page strings.Builder
	page.WriteString("# Widget\n\nHow the widget answers.\n\n## Design decisions\n\n" +
		"| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
		"| " + widgetDecision + " | Rendering text in the widget | " + widgetRecord + " | 2026-08-21 |\n\n")
	for index := range 1500 {
		page.WriteString("Line ")
		page.WriteString(strconv.Itoa(index))
		page.WriteString(" of the decisions keeps this section larger than one read returns.\n")
	}
	page.WriteString("\n## Wire format\n\nThe answer is JSON.\n")
	return page.String()
}

// refusalParts answers the first and last line of each read the refusal line
// for the widget page advises, from pattern's two numbers; lastIsLimit says
// the second number is a line count (Read's limit) rather than a last line
// (read_file's EndLine).
func refusalParts(t *testing.T, refusal string, pattern *regexp.Regexp, lastIsLimit bool) [][2]int {
	t.Helper()
	for line := range strings.SplitSeq(refusal, "\n") {
		if !strings.Contains(line, widgetPage+", Design decisions") {
			continue
		}
		if !strings.Contains(line, "parts, which count together") {
			t.Fatalf("the refusal advises no parts for a section too large for one read: %q", line)
		}
		var parts [][2]int
		for _, match := range pattern.FindAllStringSubmatch(line, -1) {
			first, err := strconv.Atoi(match[1])
			if err != nil {
				t.Fatal(err)
			}
			last, err := strconv.Atoi(match[2])
			if err != nil {
				t.Fatal(err)
			}
			if lastIsLimit {
				last = first + last - 1
			}
			parts = append(parts, [2]int{first, last})
		}
		if len(parts) < 2 {
			t.Fatalf("the refusal advises %d read(s), want parts: %q", len(parts), line)
		}
		return parts
	}
	t.Fatalf("the refusal does not name %s: %q", widgetPage, refusal)
	return nil
}

// recordPartRead records, through the writer the Read hook uses, agent's Read
// of lines first to last of page, the widget page, in root's tmp/session.
func recordPartRead(t *testing.T, root, agent, page string, first, last int) {
	t.Helper()
	sessionDir := readrecord.SessionDir(root)
	if err := os.MkdirAll(sessionDir, 0o750); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(page, "\n"), "\n")
	content := strings.Join(lines[first-1:last], "\n")
	marker := readrecord.SectionMarker(sessionDir, widgetPage, judgeSession+"+"+agent)
	if err := readrecord.RecordRead(marker, content, first, len(lines)); err != nil {
		t.Fatalf("record the Read of lines %d to %d: %v", first, last, err)
	}
}

// TestJudgeCombinesTheAdvisedPartsOfALargeSection is the Claude Code side.
// Method: over the widget spec whose page section is about 100 KB, a judge
// with no read is refused with the section advised in parts; with every part
// but the last recorded, it is still refused; with the last recorded too, its
// verdict is recorded.
func TestJudgeCombinesTheAdvisedPartsOfALargeSection(t *testing.T) {
	root := widgetRoot(t)
	page := largeWidgetPageText()
	writeTree(t, root, map[string]string{widgetPage: page})
	useJudge(t, "judge-agent")

	text, code := runJudge(t, "refuse", "the widget renders text the page forbids")
	if code != 2 {
		t.Fatalf("a judge with no read answered %d, want 2:\n%s", code, text)
	}
	parts := refusalParts(t, text, regexp.MustCompile(`offset (\d+) and limit (\d+)`), true)

	for _, part := range parts[:len(parts)-1] {
		recordPartRead(t, root, "judge-agent", page, part[0], part[1])
	}
	text, code = runJudge(t, "refuse", "the widget renders text the page forbids")
	if code != 2 {
		t.Fatalf("a judge that left the last part unread answered %d, want 2:\n%s", code, text)
	}
	requireAbsent(t, root, judgedRecord)

	last := parts[len(parts)-1]
	recordPartRead(t, root, "judge-agent", page, last[0], last[1])
	text, code = runJudge(t, "refuse", "the widget renders text the page forbids")
	if code != 0 {
		t.Fatalf("a judge that read every advised part answered %d, want 0:\n%s", code, text)
	}
}

// TestAntigravityJudgeCombinesTheAdvisedPartsOfALargeSection is the
// Antigravity side. Method: the same page; the refusal advises read_file
// parts by StartLine and EndLine; a transcript whose read_file calls return
// exactly those parts, beside a whole read of the door, records the verdict.
func TestAntigravityJudgeCombinesTheAdvisedPartsOfALargeSection(t *testing.T) {
	root := widgetRoot(t)
	page := largeWidgetPageText()
	writeTree(t, root, map[string]string{widgetPage: page})
	appData := t.TempDir()
	useAntigravity(t, appData, agyConvID)
	writeAgyTranscript(t, appData, "transcript_full.jsonl", nil, false)

	text, code := runJudge(t, "refuse", "the widget renders text the page forbids")
	if code != 2 {
		t.Fatalf("an Antigravity judge with no read answered %d, want 2:\n%s", code, text)
	}
	parts := refusalParts(t, text, regexp.MustCompile(`StartLine (\d+) and EndLine (\d+)`), false)

	doorText, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(widgetDoor)))
	if err != nil {
		t.Fatal(err)
	}
	total := strings.Count(page, "\n")
	calls := []agyTestCall{{name: "read_file", path: filepath.Join(root, filepath.FromSlash(widgetDoor)), content: agyFormatWhole(string(doorText))}}
	for _, part := range parts {
		calls = append(calls, agyTestCall{
			name: "read_file", path: filepath.Join(root, filepath.FromSlash(widgetPage)),
			content: agyFormatShowing(page, part[0], part[1], total),
		})
	}
	writeAgyTranscript(t, appData, "transcript_full.jsonl", calls, false)
	text, code = runJudge(t, "refuse", "the widget renders text the page forbids")
	if code != 0 {
		t.Fatalf("an Antigravity judge that read every advised part answered %d, want 0:\n%s", code, text)
	}
}
