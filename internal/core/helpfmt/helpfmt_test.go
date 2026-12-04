package helpfmt

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestPageWriteColored verifies colored output contains ANSI codes for each role.
//
// VALIDATES: AC-1: section headers, command names, flags get semantic color.
// PREVENTS: Color logic being silently broken.
func TestPageWriteColored(t *testing.T) {
	p := Page{
		Command:   "ze bgp",
		ShortHelp: "BGP protocol tools",
		Usage:     []string{"ze bgp <command> [options]"},
		Sections: []HelpSection{
			{Title: "Commands", Entries: []HelpEntry{
				{Name: "decode", Desc: "Decode BGP message"},
				{Name: "--verbose", Desc: "Enable verbose output"},
			}},
		},
		Examples: []string{"ze bgp decode update <hex>"},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, true)
	out := buf.String()

	// Header "Commands:" should have header style
	assert.Contains(t, out, styleHeader+"Commands:"+colorReset)
	// Command name "ze bgp" should have command style
	assert.Contains(t, out, styleCommand+"ze bgp"+colorReset)
	// Subcommand "decode" should have subcommand style
	assert.Contains(t, out, styleSubcommand)
	// Flag "--verbose" should have flag style
	assert.Contains(t, out, styleFlag)
	// Example should have example style
	assert.Contains(t, out, styleExample)
}

// TestPageWritePlain verifies plain output has no ANSI codes.
//
// VALIDATES: AC-2: NO_COLOR / non-TTY produces clean text.
// PREVENTS: ANSI codes leaking into piped output.
func TestPageWritePlain(t *testing.T) {
	p := Page{
		Command:   "ze bgp",
		ShortHelp: "BGP protocol tools",
		Usage:     []string{"ze bgp <command> [options]"},
		Sections: []HelpSection{
			{Title: "Commands", Entries: []HelpEntry{
				{Name: "decode", Desc: "Decode BGP message"},
			}},
		},
		Examples: []string{"ze bgp decode update <hex>"},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, false)
	out := buf.String()

	assert.NotContains(t, out, "\033[")
	assert.Contains(t, out, "ze bgp")
	assert.Contains(t, out, "Commands:")
	assert.Contains(t, out, "decode")
}

// TestFlagDetection verifies entries starting with - get flag color, not subcommand.
//
// VALIDATES: Flags auto-detected by prefix and colored yellow.
// PREVENTS: Flags rendered in subcommand green.
func TestFlagDetection(t *testing.T) {
	p := Page{
		Command:   "ze test",
		ShortHelp: "test",
		Sections: []HelpSection{
			{Title: "Options", Entries: []HelpEntry{
				{Name: "-v, --verbose", Desc: "Verbose"},
				{Name: "run", Desc: "Run something"},
			}},
		},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, true)
	out := buf.String()

	// Flag should use flag style (padded with trailing spaces inside ANSI)
	assert.Contains(t, out, styleFlag+"-v, --verbose")
	// Subcommand should use subcommand style
	assert.Contains(t, out, styleSubcommand+"run")
}

// TestArgHighlighting verifies angle brackets in usage lines get dim styling.
//
// VALIDATES: Placeholders like <file> are visually distinct.
// PREVENTS: Placeholders blending with literal text.
func TestArgHighlighting(t *testing.T) {
	p := Page{
		Command:   "ze test",
		ShortHelp: "test",
		Usage:     []string{"ze test <file> [options]"},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, true)
	out := buf.String()

	assert.Contains(t, out, styleArg+"<file>"+colorReset)
	assert.Contains(t, out, styleArg+"[options]"+colorReset)
}

// TestEmptySection verifies sections with no entries are omitted.
//
// VALIDATES: Empty sections don't produce blank headers.
// PREVENTS: Orphan section titles in output.
func TestEmptySection(t *testing.T) {
	p := Page{
		Command:   "ze test",
		ShortHelp: "test",
		Sections: []HelpSection{
			{Title: "Empty", Entries: nil},
			{Title: "Full", Entries: []HelpEntry{{Name: "cmd", Desc: "desc"}}},
		},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, false)
	out := buf.String()

	assert.NotContains(t, out, "Empty:")
	assert.Contains(t, out, "Full:")
}

// TestWriteError verifies error output in bold red when color enabled.
//
// VALIDATES: Error messages are visually distinct.
// PREVENTS: Errors blending with normal output.
func TestWriteError(t *testing.T) {
	var buf bytes.Buffer
	WriteError(&buf, true, "file not found: %s", "test.conf")
	out := buf.String()

	assert.Contains(t, out, styleError+"error:"+colorReset)
	assert.Contains(t, out, "file not found: test.conf")
}

// TestWriteHint verifies hint output in yellow when color enabled.
//
// VALIDATES: Hints are visually distinct from errors.
// PREVENTS: Hints looking like normal text.
func TestWriteHint(t *testing.T) {
	var buf bytes.Buffer
	WriteHint(&buf, true, "did you mean '%s'?", "decode")
	out := buf.String()

	assert.Contains(t, out, styleHint+"hint:"+colorReset)
	assert.Contains(t, out, "did you mean 'decode'?")
}

// TestSeeAlso verifies See also section is rendered.
//
// VALIDATES: Cross-references appear in output.
// PREVENTS: SeeAlso field being silently ignored.
func TestSeeAlso(t *testing.T) {
	p := Page{
		Command:   "ze test",
		ShortHelp: "test",
		SeeAlso:   []string{"ze config validate", "ze schema"},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, false)
	out := buf.String()

	assert.Contains(t, out, "See also:")
	assert.Contains(t, out, "ze config validate")
}

// TestPageRendersEachDeclaredHelpTextWhole renders both declared texts and
// asserts neither is shortened. The entry summary keeps its second sentence.
// The long explanation keeps the newlines its author wrote.
//
// VALIDATES: AC-2, AC-4 -- the page shortens nothing it is given.
// PREVENTS: the deleted first-sentence cut coming back. It dropped every word
// after the first full stop on five shipped help pages.
func TestPageRendersEachDeclaredHelpTextWhole(t *testing.T) {
	p := Page{
		Command:     "ze bgp",
		ShortHelp:   "Inspect the BGP protocol engine.",
		Description: "One subtree per session.\nEach answers over the negotiated families.",
		Sections: []HelpSection{{Title: "Commands", Entries: []HelpEntry{
			{Name: "rib", Desc: "Show one row per route. The row carries the next hop."},
		}}},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, false)
	out := buf.String()

	assert.Contains(t, out, "Inspect the BGP protocol engine.")
	assert.Contains(t, out, "  One subtree per session.")
	assert.Contains(t, out, "  Each answers over the negotiated families.")
	assert.Contains(t, out, "Show one row per route. The row carries the next hop.")
}

// TestPageWithoutHelpPrintsNoBodyBlock pins the empty-is-a-floor rule: a
// command nobody wrote an explanation for prints its summary alone.
func TestPageWithoutHelpPrintsNoBodyBlock(t *testing.T) {
	p := Page{Command: "ze bgp", ShortHelp: "Inspect the BGP protocol engine."}

	var buf bytes.Buffer
	p.WriteTo(&buf, false)

	assert.Equal(t, "ze bgp - Inspect the BGP protocol engine.\n\n", buf.String())
}

func TestEntryWidth(t *testing.T) {
	entries := []HelpEntry{
		{Name: "short", Desc: "x"},
		{Name: "a-longer-command-name", Desc: "y"},
	}
	w := entryWidth(entries)
	assert.Equal(t, 21, w)

	small := []HelpEntry{{Name: "hi", Desc: "x"}}
	w = entryWidth(small)
	assert.Equal(t, 16, w)
}

func TestHighlightArgsUnclosed(t *testing.T) {
	got := highlightArgs(true, "ze test <file")
	assert.Contains(t, got, "<file")
	assert.NotContains(t, got, styleArg)

	got = highlightArgs(true, "ze test [opt")
	assert.Contains(t, got, "[opt")
	assert.NotContains(t, got, styleArg)
}

func TestHighlightArgsMultiple(t *testing.T) {
	got := highlightArgs(true, "ze <cmd> [opt] <file>")
	assert.Equal(t, 3, strings.Count(got, styleArg))
	assert.Equal(t, 3, strings.Count(got, colorReset))
}

func TestExamplesSection(t *testing.T) {
	p := Page{
		Command:   "ze test",
		ShortHelp: "test",
		Examples:  []string{"ze test run", "ze test --all"},
	}
	var buf bytes.Buffer
	p.WriteTo(&buf, false)
	out := buf.String()
	assert.Contains(t, out, "Examples:")
	assert.Contains(t, out, "  ze test run\n")
	assert.Contains(t, out, "  ze test --all\n")
}

func TestNoExamplesNoSection(t *testing.T) {
	p := Page{
		Command:   "ze test",
		ShortHelp: "test",
	}
	var buf bytes.Buffer
	p.WriteTo(&buf, false)
	assert.NotContains(t, buf.String(), "Examples:")
}

// TestOutputMatchesLayout verifies the overall layout structure.
//
// VALIDATES: AC-7: output layout matches expected format.
// PREVENTS: Structural regressions.
func TestOutputMatchesLayout(t *testing.T) {
	p := Page{
		Command:   "ze bgp",
		ShortHelp: "BGP protocol tools",
		Usage:     []string{"ze bgp <command> [options]"},
		Sections: []HelpSection{
			{Title: "Commands", Entries: []HelpEntry{
				{Name: "decode <hex>", Desc: "Decode BGP message from hex to JSON"},
			}},
		},
		Examples: []string{"ze bgp decode update <hex>"},
	}

	var buf bytes.Buffer
	p.WriteTo(&buf, false)
	lines := strings.Split(buf.String(), "\n")

	// First line: "command - summary"
	assert.Equal(t, "ze bgp - BGP protocol tools", lines[0])
	// Blank line after header
	assert.Equal(t, "", lines[1])
	// Usage header
	assert.Equal(t, "Usage:", lines[2])
}

// TestPageWrapsUnderTheDescriptionColumn checks that a positive Width wraps
// every entry, the description and the usage line, that a continuation line
// starts under the entry's description column, and that a word longer than the
// room stays whole. Method: render one page at width 40 and read each line.
func TestPageWrapsUnderTheDescriptionColumn(t *testing.T) {
	page := Page{
		Command:     "le probe",
		Description: "one two three four five six seven eight nine ten eleven twelve",
		Usage:       []string{"le probe run alpha <a> beta <b> gamma <c> delta <d>"},
		Sections: []HelpSection{{Title: "Actions", Entries: []HelpEntry{
			{Name: "run", Desc: "first second third fourth fifth sixth seventh"},
			{Name: "long", Desc: "an-unbreakable-token-wider-than-the-room-left"},
		}}},
		Width: 40,
	}
	var out strings.Builder
	page.WriteTo(&out, false)
	column := strings.Repeat(" ", 2+16+1)
	for line := range strings.SplitSeq(out.String(), "\n") {
		if len(line) > 40 && !strings.Contains(line, "an-unbreakable-token") {
			t.Errorf("line of %d columns exceeds the width: %q", len(line), line)
		}
	}
	if !strings.Contains(out.String(), "\n"+column+"fourth fifth sixth\n") {
		t.Errorf("the entry continuation does not start under the description column:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "\n      gamma") && !strings.Contains(out.String(), "\n      <c>") {
		t.Errorf("the usage continuation is not indented under the usage line:\n%s", out.String())
	}
	var whole strings.Builder
	page.Width = 0
	page.WriteTo(&whole, false)
	if !strings.Contains(whole.String(), "  run              first second third fourth fifth sixth seventh\n") {
		t.Errorf("a page with no width must render each entry whole:\n%s", whole.String())
	}
}

// TestSectionSummaryFollowsTheTitleAndWraps proves a section's summary is
// printed on its heading line, after the title, and wraps at the page width
// under the entries' indent, so no heading line exceeds the width. Method:
// render one section with a summary wider than the page, plain.
func TestSectionSummaryFollowsTheTitleAndWraps(t *testing.T) {
	page := Page{
		Command: "le",
		Width:   40,
		Sections: []HelpSection{{
			Title:   "spec",
			Summary: "the spec workflow: claim, track, review and release specs",
			Entries: []HelpEntry{{Name: "claim", Desc: "claim a spec"}},
		}},
	}
	var out strings.Builder
	page.WriteTo(&out, false)
	want := "\nspec: the spec workflow: claim, track,\n  review and release specs\n  claim "
	if !strings.Contains(out.String(), want) {
		t.Errorf("the section heading is not %q:\n%s", want, out.String())
	}
	for line := range strings.SplitSeq(out.String(), "\n") {
		if len(line) > 40 {
			t.Errorf("line of %d columns exceeds 40: %q", len(line), line)
		}
	}
}

// TestHelpFmtRendersFailuresSection verifies that Page.WriteTo renders a
// Failures section with and without Why, wraps lines at Page.Width, applies
// color styling only when color is enabled, and produces byte-identical output
// with no Failures section when Failures is empty.
//
// VALIDATES: AC-1 -- offline help page failure rendering, wrapping, color, and empty omission.
// PREVENTS: missing fix lines, broken wrapping, ANSI leaks under NO_COLOR, or diff on undeclared commands.
func TestHelpFmtRendersFailuresSection(t *testing.T) {
	base := Page{
		Command:   "ze clear bgp rib out-excluding-owner",
		ShortHelp: "Resend Adj-RIB-Out excluding one owner",
		Usage:     []string{"ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]"},
	}

	// Empty Failures must omit the section and match a page with nil Failures byte-for-byte.
	var nilBuf, emptyBuf bytes.Buffer
	base.WriteTo(&nilBuf, false)
	withEmpty := base
	withEmpty.Failures = []FailureEntry{}
	withEmpty.WriteTo(&emptyBuf, false)
	assert.Equal(t, nilBuf.String(), emptyBuf.String())
	assert.NotContains(t, nilBuf.String(), "Failures:")

	// Plain rendering with and without Why.
	withFailures := base
	withFailures.Failures = []FailureEntry{
		{
			Message: "an ordinary destination has no deciding refresh worker",
			Fix:     "ze show bgp rib status",
		},
		{
			Message: "selected output dispatcher failed fatally",
			Why:     "The dispatcher stopped deciding output for every destination, so no refresh can settle.",
			Fix:     "ze request plugin restart <plugin>",
		},
	}

	var plainBuf bytes.Buffer
	withFailures.WriteTo(&plainBuf, false)
	plain := plainBuf.String()
	wantPlain := "ze clear bgp rib out-excluding-owner - Resend Adj-RIB-Out excluding one owner\n\n" +
		"Usage:\n" +
		"  ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]\n\n" +
		"Failures:\n" +
		"  an ordinary destination has no deciding refresh worker\n" +
		"    fix: ze show bgp rib status\n" +
		"  selected output dispatcher failed fatally\n" +
		"    The dispatcher stopped deciding output for every destination, so no refresh can settle.\n" +
		"    fix: ze request plugin restart <plugin>\n\n"
	assert.Equal(t, wantPlain, plain)
	assert.NotContains(t, plain, "\033[")

	// Colored rendering styles heading, failure message, fix label, and placeholder args.
	var colorBuf bytes.Buffer
	withFailures.WriteTo(&colorBuf, true)
	colored := colorBuf.String()
	assert.Contains(t, colored, styleHeader+"Failures:"+colorReset)
	assert.Contains(t, colored, "  "+styleError+"an ordinary destination has no deciding refresh worker"+colorReset)
	assert.Contains(t, colored, "    "+styleHint+"fix:"+colorReset+" ze show bgp rib status")
	assert.Contains(t, colored, "    "+styleHint+"fix:"+colorReset+" ze request plugin restart "+styleArg+"<plugin>"+colorReset)

	// Wrapping at Page.Width keeps every failure line within the column budget.
	wrapped := withFailures
	wrapped.Width = 40
	var wrapBuf bytes.Buffer
	wrapped.WriteTo(&wrapBuf, false)
	_, failuresSection, found := strings.Cut(wrapBuf.String(), "\nFailures:\n")
	if !found {
		t.Fatalf("wrapped output missing Failures section:\n%s", wrapBuf.String())
	}
	for line := range strings.SplitSeq(failuresSection, "\n") {
		if len(line) > 40 {
			t.Errorf("wrapped failure line of %d columns exceeds 40: %q", len(line), line)
		}
	}
	assert.Contains(t, failuresSection, "\n    The dispatcher stopped deciding\n    output for every destination")
	assert.Contains(t, failuresSection, "\n    fix: ze request plugin restart\n      <plugin>")
}
