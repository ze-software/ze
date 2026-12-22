package site

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// plainFigureSnapshot states a snapshot with one value of each shape the guard
// matches, one under the raw threshold, and a source sentence it must ignore.
const plainFigureSnapshot = `{
  "_sources": {"cli_commands": "1,234 commands counted by the binary"},
  "cli_commands": 490,
  "config_sections": 99,
  "github_stars": 100,
  "interop": {"scenarios": 137, "scenarios_display": "130+"},
  "rfc": {"requirements_display": "4,744"},
  "tests": {"unit": 23712, "unit_display": "23,700+"}
}`

// VALIDATES: AC-7, the wiring row for ./le site check. An artifact whose page
// shows a snapshot display string, or a value of 100 or more beside its unit
// word, outside a marker is refused, naming the page, the figure and the key;
// the same artifact with every figure marked passes.
//
// The method lays the artifact down twice and asks checkPlainFigures, which
// runCheck reports as plain-figures, and the report's exit status for each.
func TestSiteCheckRefusesAPublishedValueOutsideItsMarker(t *testing.T) {
	plain := t.TempDir()
	writeArtifactFile(t, plain, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, plain, "quality/index.html", `<!doctype html><html><head>
<title>Ze runs 23,700+ unit tests</title>
<meta name="description" content="130+ interop scenarios">
</head><body><main>
<p>Ze answers 490 commands and 23,712 unit tests.</p>
<p>It holds 4,744 requirements and 100 stars.</p>
<p>In 2026 Ze had 490 of them, 1490 commands, 99 sections, 34,744 rows and v4,744.1.</p>
<pre>490 commands</pre><code>23,700+</code><script>"130+"</script>
<p><span data-ze-stat="cli_commands">490</span> commands, <span data-ze-rfc="rfc4271:proven">4,744</span>.</p>
</main></body></html>`)

	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), plain)
	if err != nil {
		t.Fatal(err)
	}
	findings := check.Figures
	want := []plainFigure{
		{Page: "quality/index.html", Figure: "23,700+", Key: "tests.unit_display"},
		{Page: "quality/index.html", Figure: "130+", Key: "interop.scenarios_display"},
		{Page: "quality/index.html", Figure: "490", Key: "cli_commands"},
		{Page: "quality/index.html", Figure: "23,712", Key: "tests.unit"},
		{Page: "quality/index.html", Figure: "100", Key: "github_stars"},
		{Page: "quality/index.html", Figure: "4,744", Key: "rfc.requirements_display"},
	}
	if !slices.Equal(findings, want) {
		t.Errorf("the check found\n%v\nwant\n%v", findings, want)
	}
	if (&checkReport{PlainFigures: findings}).exit() != 1 {
		t.Error("a page showing a plain published value must fail the site check")
	}

	marked := t.TempDir()
	writeArtifactFile(t, marked, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, marked, "quality/index.html", `<!doctype html><html><head>
<title>Ze unit tests</title>
</head><body><main>
<p>Ze answers <span data-ze-stat="cli_commands">490</span> commands and
<span data-ze-stat="tests.unit_display"><b>23,700+</b></span> unit tests.</p>
<p>It holds <span data-ze-rfc="rfc4271:requirements">4,744</span> requirements.</p>
</main></body></html>`)
	check, err = checkPlainFigures(ratchetSource(t, noRatchetedPages), marked)
	if err != nil {
		t.Fatal(err)
	}
	findings = check.Figures
	if len(findings) != 0 {
		t.Errorf("a page with every figure marked was refused: %v", findings)
	}
	if (&checkReport{PlainFigures: findings}).exit() != 0 {
		t.Error("a page with every figure marked must pass the site check")
	}
}

// VALIDATES: an RFC identifier in a title can equal the published requirement
// count. Only the identifier is exempt, including in link preview attributes.
func TestSiteCheckDistinguishesRFCNumbersFromRequirementCounts(t *testing.T) {
	const page = "quality/rfc-compliance/rfc7947/index.html"
	output := t.TempDir()
	writeArtifactFile(t, output, factsFile, `{"rfc":{"requirements":7947},"tests":{"fuzz_display":"100+"}}`)
	writeArtifactFile(t, output, page, `<!doctype html><html><head>
<title>RFC 7947 requirements and tests</title>
<meta property="og:title" content="RFC 7947 requirements and tests">
<meta name="twitter:title" content="RFC 7947 requirements and tests">
</head><body><main>
<p>(RFCs&nbsp;7947 requirements)</p>
<p>RFC 7947 requirements and 7947 requirements in total.</p>
<p>OtherRFC 7947 requirements.</p>
<p>RFC: 7947 requirements.</p>
<p>RFC 7,947 requirements and RFC 100+ fuzz tests.</p>
</main></body></html>`)
	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), output)
	if err != nil {
		t.Fatal(err)
	}
	plainCount := plainFigure{Page: page, Figure: "7947", Key: "rfc.requirements"}
	want := []plainFigure{
		plainCount, plainCount, plainCount,
		{Page: page, Figure: "7,947", Key: "rfc.requirements"},
		{Page: page, Figure: "100+", Key: "tests.fuzz_display"},
	}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("plain counts among RFC citations = %v, want %v", check.Figures, want)
	}
}

// noRatchetedPages is a ratchet file that lists no page, the state the RFC
// section's website phase leaves.
const noRatchetedPages = `{"pages": []}`

// ratchetReason is the reason every ratcheted page carries today.
const ratchetReason = "server-written RFC figures until spec-rfc-figures-sectioned-presentation's website phase"

// ratchetSource lays down a website source tree holding one ratchet file and
// answers its root.
func ratchetSource(t *testing.T, ratchet string) string {
	t.Helper()
	source := t.TempDir()
	writeArtifactFile(t, source, plainFigureRatchetFile, ratchet)
	return source
}

// ratchetedPage is one ratchet entry as the committed file spells it.
func ratchetedPage(page string) string {
	return `{"page": "` + page + `", "reason": "` + ratchetReason + `"}`
}

// VALIDATES: AC-8. An RFC page listed in the committed ratchet file is not
// refused for its plain figures. A listed page that no longer carries one is
// refused as a stale entry, so the list only shrinks. An unlisted RFC page is
// refused like any other page. The check never writes the list, and a list
// naming a page outside the RFC section, a page twice, a page with no reason,
// or a field it does not know is refused by name, as is a missing list.
//
// The method lays down one artifact with three RFC pages and checks it against
// ratchet files of each shape, comparing the findings, the stale entries, the
// report's exit status and the ratchet bytes after the check.
func TestSiteCheckHonoursAndShrinksTheRFCRatchet(t *testing.T) {
	const (
		index   = "quality/rfc-compliance/index.html"
		detail  = "quality/rfc-compliance/rfc4271/index.html"
		profile = "quality/rfc-compliance/profiles/index.html"
	)
	output := t.TempDir()
	writeArtifactFile(t, output, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, output, versionPath(index), `<!doctype html><html><body><p>It holds 4,744 requirements.</p></body></html>`)
	writeArtifactFile(t, output, versionPath(detail), `<!doctype html><html><body><p>Ze answers 490 commands.</p></body></html>`)
	writeArtifactFile(t, output, versionPath(profile), `<!doctype html><html><body><p>No figure here.</p></body></html>`)

	ratchet := `{"pages": [` + ratchetedPage(index) + `, ` + ratchetedPage(profile) + `]}`
	source := ratchetSource(t, ratchet)
	check, err := checkPlainFigures(source, output)
	if err != nil {
		t.Fatal(err)
	}
	wantFigures := []plainFigure{{Page: versionPath(detail), Figure: "490", Key: "cli_commands"}}
	if !slices.Equal(check.Figures, wantFigures) {
		t.Errorf("the check found\n%v\nwant\n%v: a listed page is not refused, an unlisted RFC page is", check.Figures, wantFigures)
	}
	if !slices.Equal(check.StaleRatchet, []string{versionPath(profile)}) {
		t.Errorf("stale ratchet entries %v, want [%s]: a listed page with no plain figure is stale", check.StaleRatchet, versionPath(profile))
	}
	report := checkReport{PlainFigures: check.Figures, StaleRatchet: check.StaleRatchet}
	if report.exit() != 1 {
		t.Error("an unlisted RFC page with a plain figure, or a stale entry, must fail the site check")
	}
	if (&checkReport{StaleRatchet: check.StaleRatchet}).exit() != 1 {
		t.Error("a stale ratchet entry alone must fail the site check")
	}
	written, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(plainFigureRatchetFile)))
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != ratchet {
		t.Errorf("the check rewrote the ratchet file:\n%s", written)
	}

	writeArtifactFile(t, output, versionPath(detail), `<!doctype html><html><body><p>Ze answers <span data-ze-rfc="rfc4271:commands">490</span> commands.</p></body></html>`)
	check, err = checkPlainFigures(ratchetSource(t, `{"pages": [`+ratchetedPage(index)+`]}`), output)
	if err != nil {
		t.Fatal(err)
	}
	if len(check.Figures) != 0 {
		t.Errorf("a listed page and a marked page were refused: %v", check.Figures)
	}
	if len(check.StaleRatchet) != 0 {
		t.Errorf("a listed page that still carries a plain figure was called stale: %v", check.StaleRatchet)
	}
	if (&checkReport{PlainFigures: check.Figures, StaleRatchet: check.StaleRatchet}).exit() != 0 {
		t.Error("an artifact whose only plain figures sit on listed RFC pages must pass the site check")
	}

	refusals := []struct {
		name    string
		ratchet string
		names   string
	}{
		{"a page outside the RFC section", `{"pages": [` + ratchetedPage("quality/index.html") + `]}`, "quality/index.html"},
		{"the same page twice", `{"pages": [` + ratchetedPage(index) + `, ` + ratchetedPage(index) + `]}`, index},
		{"a page with no reason", `{"pages": [{"page": "` + index + `", "reason": ""}]}`, index},
		{"a field the list does not hold", `{"pages": [], "exempt": ["quality/index.html"]}`, "exempt"},
	}
	for _, refusal := range refusals {
		t.Run(refusal.name, func(t *testing.T) {
			_, err := checkPlainFigures(ratchetSource(t, refusal.ratchet), output)
			if err == nil {
				t.Fatalf("a ratchet listing %s was accepted", refusal.name)
			}
			if !strings.Contains(err.Error(), refusal.names) {
				t.Errorf("the refusal %q does not name %q", err, refusal.names)
			}
		})
	}
	_, err = checkPlainFigures(t.TempDir(), output)
	if err == nil {
		t.Fatal("a source with no ratchet file was accepted")
	}
	if !strings.Contains(err.Error(), plainFigureRatchetFile) {
		t.Errorf("the refusal %q does not name %s", err, plainFigureRatchetFile)
	}
}

// VALIDATES: AC-9. An element carrying data-ze-rfc="<stem>:<field>" is
// marked, the same as data-ze-stat: the figures inside it, nested markup and
// text attributes included, are not refused, on an RFC page and on any other.
//
// The method lays down the same two pages with and without the RFC marker and
// asks the check for each: the marked pair passes, and the unmarked pair names
// each figure, so the pass is the marker's doing.
func TestSiteCheckAcceptsTheRFCMarker(t *testing.T) {
	const (
		home   = "index.html"
		detail = "quality/rfc-compliance/rfc4271/index.html"
	)
	marked := t.TempDir()
	writeArtifactFile(t, marked, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, marked, home, `<!doctype html><html><body>
<p><span data-ze-rfc="rfc4271:requirements">4,744</span> requirements.</p></body></html>`)
	writeArtifactFile(t, marked, detail, `<!doctype html><html><body>
<p><span data-ze-rfc="rfc4271:tests" title="23,700+ unit tests"><b>23,700+</b></span> unit tests.</p></body></html>`)
	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), marked)
	if err != nil {
		t.Fatal(err)
	}
	if len(check.Figures) != 0 {
		t.Errorf("figures inside data-ze-rfc were refused: %v", check.Figures)
	}
	if (&checkReport{PlainFigures: check.Figures, StaleRatchet: check.StaleRatchet}).exit() != 0 {
		t.Error("a page whose figures sit inside data-ze-rfc must pass the site check")
	}

	plain := t.TempDir()
	writeArtifactFile(t, plain, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, plain, home, `<!doctype html><html><body>
<p><span data-ze-field="rfc4271:requirements">4,744</span> requirements.</p></body></html>`)
	writeArtifactFile(t, plain, detail, `<!doctype html><html><body>
<p><span title="23,700+ unit tests"><b>23,700+</b></span> unit tests.</p></body></html>`)
	check, err = checkPlainFigures(ratchetSource(t, noRatchetedPages), plain)
	if err != nil {
		t.Fatal(err)
	}
	want := []plainFigure{
		{Page: home, Figure: "4,744", Key: "rfc.requirements_display"},
		{Page: detail, Figure: "23,700+", Key: "tests.unit_display"},
		{Page: detail, Figure: "23,700+", Key: "tests.unit_display"},
	}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("without the marker the check found\n%v\nwant\n%v", check.Figures, want)
	}
}

// VALIDATES: AC-12. An element carrying data-ze-history="<subject>:<field>"
// is marked, the same as data-ze-stat and data-ze-rfc: a figure inside it is
// not refused, even where it equals a site-facts value.
//
// The method lays down one page with and one without the history marker and
// asks the check for each: the marked page passes, and the unmarked page names
// the figure, so the pass is the marker's doing.
func TestHistoryMarkedFigureIsNotPlain(t *testing.T) {
	const page = "project/activity/index.html"
	marked := t.TempDir()
	writeArtifactFile(t, marked, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, marked, page, `<!doctype html><html><body>
<p><span data-ze-history="total:lines">4,744</span> lines.</p></body></html>`)
	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), marked)
	if err != nil {
		t.Fatal(err)
	}
	if len(check.Figures) != 0 {
		t.Errorf("a figure inside data-ze-history was refused: %v", check.Figures)
	}

	plain := t.TempDir()
	writeArtifactFile(t, plain, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, plain, page, `<!doctype html><html><body>
<p><span data-ze-size="total:lines">4,744</span> lines.</p></body></html>`)
	check, err = checkPlainFigures(ratchetSource(t, noRatchetedPages), plain)
	if err != nil {
		t.Fatal(err)
	}
	want := []plainFigure{{Page: page, Figure: "4,744", Key: "rfc.requirements_display"}}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("without the marker the check found\n%v\nwant\n%v", check.Figures, want)
	}
}

// VALIDATES: an element carrying data-ze-rfc-bar="<subject>:<bar>" is marked,
// the same as data-ze-rfc: rfc-figures.js fills the bar's text from
// data/rfc/<stem>.json, so a figure inside it is not refused, even where it
// equals a site-facts value.
// PREVENTS: the site check refusing the RFC compliance page's MUST bar once a
// site-facts value (rfc.must_not_built_display) equals one of its counts.
//
// The method lays down one page with and one without the bar marker and asks
// the check for each: the marked page passes, and the unmarked page names the
// figure, so the pass is the marker's doing.
func TestRFCBarMarkedFigureIsNotPlain(t *testing.T) {
	const page = "quality/rfc-compliance/index.html"
	marked := t.TempDir()
	writeArtifactFile(t, marked, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, marked, page, `<!doctype html><html><body>
<div data-ze-rfc-bar="enrolled:must">Ze verified 4,744</div></body></html>`)
	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), marked)
	if err != nil {
		t.Fatal(err)
	}
	if len(check.Figures) != 0 {
		t.Errorf("a figure inside data-ze-rfc-bar was refused: %v", check.Figures)
	}

	plain := t.TempDir()
	writeArtifactFile(t, plain, factsFile, plainFigureSnapshot)
	writeArtifactFile(t, plain, page, `<!doctype html><html><body>
<div data-ze-bar="enrolled:must">Ze verified 4,744</div></body></html>`)
	check, err = checkPlainFigures(ratchetSource(t, noRatchetedPages), plain)
	if err != nil {
		t.Fatal(err)
	}
	want := []plainFigure{{Page: page, Figure: "4,744", Key: "rfc.requirements_display"}}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("without the marker the check found\n%v\nwant\n%v", check.Figures, want)
	}
}

// A display string whose only significant digit is its first, such as "100+",
// reads as "a hundred or more" in any prose, so the guard matches it only
// beside its key's unit word, the way it matches a whole number. A display
// string with a second significant digit, such as "230+", still reads as
// nothing but that figure and is matched wherever it stands. The site check
// refused a talk slide's "100+ days" and two pages' "100+ scenarios" as copies
// of tests.fuzz_display once the fuzz count rounded to "100+".
//
// The method publishes a round display string and a non-round one, lays down a
// page showing the round one beside an unrelated word, beside its unit word,
// and inside its marker, and the non-round one in bare prose: only the copy
// beside the unit word and the bare non-round figure are refused, so the round
// rule passes the coincidence and still refuses a real plain copy.
func TestARoundDisplayFigureIsMatchedOnlyBesideItsUnitWord(t *testing.T) {
	const page = "talks/netmcr-2026-04/index.html"
	output := t.TempDir()
	writeArtifactFile(t, output, factsFile, `{
  "interop": {"scenarios_display": "230+"},
  "tests": {"fuzz_display": "100+"}
}`)
	writeArtifactFile(t, output, page, `<!doctype html><html><body><main>
<h2>The Story ... so far (100+ days)</h2>
<p>The suite holds 100+ scenarios and 100+ fuzz targets.</p>
<p><span data-ze-stat="tests.fuzz_display">100+</span> fuzz targets back it.</p>
<p>The lab runs 230+ of them.</p>
</main></body></html>`)
	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), output)
	if err != nil {
		t.Fatal(err)
	}
	want := []plainFigure{
		{Page: page, Figure: "100+", Key: "tests.fuzz_display"},
		{Page: page, Figure: "230+", Key: "interop.scenarios_display"},
	}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("the check found\n%v\nwant\n%v", check.Figures, want)
	}
}

// A round display string is a copy when a word of its unit's stem stands
// within four words of it in the same clause, not only as the very next word:
// "1,000+ Go packages", "100+ Go fuzz targets", "100+ fuzzers" and "200+ tests
// in the editor" each show a current fact as plain text. Prose about something
// else still passes: a talk's "100+ days" ends its clause at the bracket, and
// "100+ scenarios" carries no unit word of any round fact.
//
// The method publishes three round facts, lays down one paragraph per phrasing
// and asks the check: each copy is refused under its key, and the two prose
// paragraphs add nothing, so the window is what catches the copies and the
// clause and figure stops are what spare the prose.
func TestARoundDisplayFigureIsMatchedNearItsUnitWord(t *testing.T) {
	const page = "features/interoperability-testing/index.html"
	output := t.TempDir()
	writeArtifactFile(t, output, factsFile, `{
  "go_packages_display": "1,000+",
  "tests": {"editor_display": "200+", "fuzz_display": "100+"}
}`)
	writeArtifactFile(t, output, page, `<!doctype html><html><body><main>
<p>Ze builds 1,000+ Go packages.</p>
<p>It carries 100+ Go fuzz targets.</p>
<p>It carries 100+ fuzzers.</p>
<p>It runs 200+ tests in the editor.</p>
<h2>The Story ... so far (100+ days)</h2>
<p>The suite holds 100+ scenarios.</p>
</main></body></html>`)
	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), output)
	if err != nil {
		t.Fatal(err)
	}
	want := []plainFigure{
		{Page: page, Figure: "1,000+", Key: "go_packages_display"},
		{Page: page, Figure: "100+", Key: "tests.fuzz_display"},
		{Page: page, Figure: "100+", Key: "tests.fuzz_display"},
		{Page: page, Figure: "200+", Key: "tests.editor_display"},
	}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("the check found\n%v\nwant\n%v", check.Figures, want)
	}
}

// A key that ends in an index names no unit word, so the guard never matches
// its value beside the index. The health section keys every figure of a
// composed sentence by its position (health.<metric>.detail.<n>), and the
// proof-density detail states the years its definition changed: matched
// against "15", the year was refused on every page whose footer was stamped
// "Published 27 October 2026 15:52 UTC".
//
// The method publishes a snapshot holding two indexed year figures and one
// unit-worded control, lays down a page whose footers carry those stamps and
// whose prose shows the control beside its unit word, and asks the check: only
// the control is refused, so the pass is the index rule's doing and the guard
// still refuses a real plain figure on the same page.
func TestAnIndexedFigureIsNotMatchedBesideItsIndex(t *testing.T) {
	const page = "code-of-conduct/index.html"
	output := t.TempDir()
	writeArtifactFile(t, output, factsFile, `{
  "cli_commands": 490,
  "health": {"rfc-proof-density": {"detail": {"12": "2026", "15": "2026", "2": "4752"}}}
}`)
	writeArtifactFile(t, output, page, `<!doctype html><html><body><main>
<p>Ze answers 490 commands, and 4752 2 rows.</p>
<footer><span class="footer-published">Published 27 October 2026 15:52 UTC</span>
<span class="footer-published">Published 30 October 2026 12:24 UTC</span></footer>
</main></body></html>`)
	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), output)
	if err != nil {
		t.Fatal(err)
	}
	want := []plainFigure{{Page: page, Figure: "490", Key: "cli_commands"}}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("the check found\n%v\nwant\n%v", check.Figures, want)
	}
}

// VALIDATES: the plain-figure walk judges what the site publishes. A page kept
// under tmp/, the artifact's unpublished directory (the fleet interface
// demonstration lives at tmp/fleet-demo/), is not scanned, while a page outside
// it and the shared header under assets/, which every page shows, still are.
// PREVENTS: ./le site check refusing a review page nobody can reach from the
// published site, and a skip so wide it stops judging the shared header.
//
// The method lays one artifact down with the same plain figure in each of the
// three places, and compares what checkPlainFigures, the check runCheck
// reports as plain-figures, finds against the two published files alone.
func TestPlainFiguresSkipUnpublishedDirectories(t *testing.T) {
	output := t.TempDir()
	writeArtifactFile(t, output, factsFile, plainFigureSnapshot)
	const plainPage = `<!doctype html><html><head><title>Ze</title></head><body><main>
<p>Ze answers 490 commands.</p>
</main></body></html>`
	writeArtifactFile(t, output, "quality/index.html", plainPage)
	writeArtifactFile(t, output, sharedHeaderFile, `<nav><a href="__ZE_SITE_ROOT__">Ze answers 490 commands</a></nav>`)
	writeArtifactFile(t, output, "tmp/fleet-demo/index.html", plainPage)
	writeArtifactFile(t, output, "tmp/fleet-demo/frame.html", plainPage)

	check, err := checkPlainFigures(ratchetSource(t, noRatchetedPages), output)
	if err != nil {
		t.Fatal(err)
	}
	want := []plainFigure{
		{Page: sharedHeaderFile, Figure: "490", Key: "cli_commands"},
		{Page: "quality/index.html", Figure: "490", Key: "cli_commands"},
	}
	if !slices.Equal(check.Figures, want) {
		t.Errorf("the check found\n%v\nwant\n%v", check.Figures, want)
	}
}
