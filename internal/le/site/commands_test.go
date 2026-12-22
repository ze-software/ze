// Design: website/AI.md -- the CLI reference is one published page of the live catalog
package site

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// commandSurfacePaths lays out one artifact carrying the two data files every
// command surface reads.
//
// Both are cut from what gh-pages HEAD 2fa8fa2ad published, and cut together:
// nine commands that between them exercise every branch a row can take, and the
// curated intents whose Ze commands are all inside those nine. Cutting one
// without the other would make the fixture state a curated command the catalog
// does not have, which the renderer refuses by design.
func commandSurfacePaths(t *testing.T) Paths {
	t.Helper()
	root := repositoryRoot(t)
	output := t.TempDir()
	if err := os.MkdirAll(filepath.Join(output, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	copyFixture(t, filepath.Join("testdata", "published-cli-commands.json"),
		filepath.Join(output, filepath.FromSlash(catalogFile)))
	copyFixture(t, filepath.Join("testdata", "published-command-equivalents.json"),
		filepath.Join(output, filepath.FromSlash(equivalentsFile)))
	writeCommandSurfaceFacts(t, output)
	return Paths{Repository: root, Source: filepath.Join(root, "website"), Output: output}
}

// writeCommandSurfaceFacts publishes the facts snapshot the command pages read,
// counted from the catalog and the vendor map in the output by the build's own
// derivation (factsFromCommandSurfaces), so the fixture snapshot and the
// fixture catalog agree the way a real build's do.
func writeCommandSurfaceFacts(t *testing.T, output string) {
	t.Helper()
	facts := siteFacts{Sources: map[string]string{}}
	if err := factsFromCommandSurfaces(output, &facts); err != nil {
		t.Fatal(err)
	}
	content, err := renderSiteFacts(&facts)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeNamedArtifact(output, factsFile, content); err != nil {
		t.Fatal(err)
	}
}

// commandSurfaceLookup reads the snapshot writeCommandSurfaceFacts published.
func commandSurfaceLookup(t *testing.T, output string) *factLookup {
	t.Helper()
	snapshot, err := loadSiteFactSnapshot(output)
	if err != nil {
		t.Fatal(err)
	}
	return &factLookup{snapshot: snapshot}
}

// copyFixture puts one file where a renderer expects to read it.
func copyFixture(t *testing.T, source, target string) {
	t.Helper()
	content, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// visibleText answers the words a reader sees in one HTML fragment, with the
// runs of whitespace collapsed. It is what "reads the same" means: two pages
// that differ in escaping, indentation or attribute quoting answer one string.
func visibleText(fragment string) string {
	var text strings.Builder
	tokenizer := xhtml.NewTokenizer(strings.NewReader(fragment))
	skip := 0
	for {
		// Projects visible text and script/style nesting; other tokens carry no visible text.
		//exhaustive:ignore
		switch tokenizer.Next() {
		case xhtml.ErrorToken:
			return strings.Join(strings.Fields(text.String()), " ")
		case xhtml.StartTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "script" || string(name) == "style" {
				skip++
			}
		case xhtml.EndTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "script" || string(name) == "style" {
				skip--
			}
		case xhtml.TextToken:
			if skip == 0 {
				text.Write(tokenizer.Text())
			}
		default:
			// A self-closing tag, a comment and a doctype each carry no text a
			// reader sees, so they change nothing here.
		}
	}
}

// markdownVisibleText reads a mirror through the site's Markdown renderer, so
// assertions compare the declared text rather than its escape spelling.
func markdownVisibleText(t *testing.T, markdown string) string {
	t.Helper()
	body, _, err := renderMarkdown([]byte(markdown))
	if err != nil {
		t.Fatal(err)
	}
	return visibleText(body)
}

// VALIDATES: the published CLI reference carries the whole site shell.
//
// Commit 9f45348a7 published docvalid's contract fixture over this page: a bare
// "<!doctype html><html><body>" with no head, no title, no stylesheet, no
// header, no sidebar and no footer, cutting it from about 10KB to 481 bytes.
// The method is the one a reader would use: render the page and look for each
// piece of chrome the published page carries.
func TestTheCLIReferencePageCarriesTheFullSiteShell(t *testing.T) {
	paths := commandSurfacePaths(t)

	routes, err := renderCLIReference(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0] != "/reference/cli/" {
		t.Fatalf("the producer claimed %v, want [/reference/cli/]", routes)
	}
	page := readArtifact(t, paths.Output, cliReferenceDest)
	for _, chrome := range []string{
		`<html lang="en">`,
		"<title>CLI Reference - Ze</title>",
		`<meta name="description" content="Every ze command`,
		`<link rel="canonical" href="https://ze-software.net/release/master/reference/cli/" />`,
		`<link rel="stylesheet" href="../../../../assets/site.css" />`,
		`<div id="site-header-mount" data-header-src="../../../../assets/header.html"`,
		`<main id="top" class="has-page-sidebar" tabindex="-1">`,
		`<aside class="page-sidebar"`,
		`<script src="../../../../assets/site.js" defer></script>`,
		"<footer>",
	} {
		if !strings.Contains(page, chrome) {
			t.Errorf("the published CLI reference is missing %q", chrome)
		}
	}
	if _, err := os.Stat(filepath.Join(paths.Output, "release", "master", "reference", "cli", pageMirrorFile)); err != nil {
		t.Errorf("the page carries no Markdown mirror: %v", err)
	}
}

// TestTheCommandDirectoryKeepsEveryGroupReachable verifies that the live
// catalog supplies both navigation and filtering, while every command remains
// in an open native disclosure for readers without JavaScript.
func TestTheCommandDirectoryKeepsEveryGroupReachable(t *testing.T) {
	paths := commandSurfacePaths(t)
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	groups := groupCommands(commands)
	page := cliReferenceBody(commands, groups, commandSurfaceLookup(t, paths.Output))
	for _, group := range groups {
		id := "cli-group-" + commandSlug(group.Label)
		for _, markup := range []string{
			`href="#` + id + `"`,
			`value="` + id + `"`,
			`id="` + id + `" open`,
		} {
			if !strings.Contains(page, markup) {
				t.Errorf("the generated group %q is missing %s", group.Label, markup)
			}
		}
	}
	if rows := len(publishedRow.FindAllString(page, -1)); rows != len(commands) {
		t.Errorf("the directory has %d command rows, want all %d", rows, len(commands))
	}
	for _, hook := range []string{`id="cli-search"`, `id="cli-suggestions"`,
		`id="cli-group-filter"`, `id="cli-filter-status"`, `data-reset-cli`,
		`data-cli-expand="all"`, `data-cli-expand="none"`, `id="cli-empty"`} {
		if !strings.Contains(page, hook) {
			t.Errorf("the directory has no %s control", hook)
		}
	}
}

// publishedRow matches one command row of the published page, and publishedCell
// one of its four cells, so a test can pair a rendered row with the published
// one cell by cell.
var (
	publishedRow  = regexp.MustCompile(`(?s)<tr id="cmd-([a-z0-9-]+)">.*?</tr>`)
	publishedCell = regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
)

// rowCells answers the visible text of each cell of one command row.
func rowCells(row string) []string {
	matches := publishedCell.FindAllStringSubmatch(row, -1)
	cells := make([]string, 0, len(matches))
	for _, match := range matches {
		cells = append(cells, visibleText(match[1]))
	}
	return cells
}

// VALIDATES: each command row reads as the row the published page carries.
//
// The comparison is on VISIBLE TEXT, which is what the owner set as the parity
// target on 2026-08-29: character-reference spelling, whitespace and attribute
// quoting may differ, what a reader sees may not. The fixture pairs the
// published catalog with the published rows, both taken from gh-pages HEAD
// 2fa8fa2ad, so neither side of the comparison is authored here.
//
// The FIRST cell is compared against the command path rather than against the
// published cell, and that is the one deliberate difference on this page. The
// published cell held the retired `syntax` value where the scraper had produced
// one, so 80 rows disagreed with the `id="cmd-<slug-of-path>"` they were
// anchored on. The row now opens with the path it is anchored on, and the
// invocation form is published beside the description from the command model's
// own `usage`.
//
// The THIRD cell is compared as a PREFIX, because the owner released this page
// family from rendered parity on 2026-08-29: the published page discarded four
// fields the live catalog carries, and the cell now states them under the
// description. Everything the published cell read, the cell still reads, in the
// same order and before anything new, so a fact dropped from it still fails
// here. The mode cell and the pipes cell must still match exactly.
func TestACommandRowReadsAsThePublishedRow(t *testing.T) {
	paths := commandSurfacePaths(t)
	if _, err := renderCLIReference(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, cliReferenceDest)
	published := readFixture(t, "published-cli-rows.html")

	rendered := make(map[string][]string)
	for _, match := range publishedRow.FindAllStringSubmatch(page, -1) {
		rendered[match[1]] = rowCells(match[0])
	}
	rows := publishedRow.FindAllStringSubmatch(published, -1)
	if len(rows) == 0 {
		t.Fatal("the published fixture holds no command row")
	}
	for _, match := range rows {
		slug := match[1]
		want := rowCells(match[0])
		got, found := rendered[slug]
		if !found {
			t.Errorf("cmd-%s has no row on the rendered page", slug)
			continue
		}
		if len(got) != 4 || len(want) != 4 {
			t.Errorf("cmd-%s has %d rendered cells and %d published ones, want 4 of each",
				slug, len(got), len(want))
			continue
		}
		if commandSlug(got[0]) != slug {
			t.Errorf("cmd-%s opens with %q, want the registry path it is anchored on", slug, got[0])
		}
		if !strings.HasPrefix(got[2], want[2]) {
			t.Errorf("cmd-%s cell 3 reads as\n  %q\nwhich does not open with the published cell\n  %q",
				slug, got[2], want[2])
		}
		for _, cell := range []int{1, 3} {
			if got[cell] != want[cell] {
				t.Errorf("cmd-%s cell %d reads as\n  %q\nthe published cell reads as\n  %q",
					slug, cell+1, got[cell], want[cell])
			}
		}
	}
}

// VALIDATES: the shared operator table reads as the published one.
//
// The table is the page's contract for the pipe operators: its Available column
// is the union across every command, so `save` reads "Always, Local process
// only" once rather than contradicting itself between rows.
func TestTheOperatorGuideReadsAsThePublishedGuide(t *testing.T) {
	paths := commandSurfacePaths(t)
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		t.Fatal(err)
	}

	got := visibleText(renderOperatorGuide(commands))
	want := visibleText(readFixture(t, "published-cli-operator-guide.html"))
	if got != want {
		t.Errorf("the operator guide reads as\n  %q\nthe published guide reads as\n  %q", got, want)
	}
}

// VALIDATES: a command's usage line is published, and the retired `syntax`
// field is not.
//
// `syntax` was scraped out of each description's "Usage:" sentence and cut at
// the first ". ", so several published values were unbalanced, such as
// `show metrics name <name> [label=value`. The command model states `usage`
// instead, and this test pins that the renderer reads the second and not the
// first.
func TestTheCatalogPublishesUsageAndNotTheScrapedSyntax(t *testing.T) {
	paths := commandSurfacePaths(t)
	writeCatalog(t, paths.Output, `[{"path":"show test","mode":"read-only",
		"short-help":"Show the rows of the test table.",
		"usage":"show test [name <name>]","syntax":"show test [name <name>"}]`)

	if _, err := renderCLIReference(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, cliReferenceDest)
	if !strings.Contains(page, "<code>show test [name &lt;name&gt;]</code>") {
		t.Error("the page does not publish the command model's own usage line")
	}
	if strings.Contains(page, "show test [name &lt;name&gt;<") {
		t.Error("the page published the retired scraped syntax value, cut before its bracket closed")
	}
	if !strings.Contains(page, `<tr id="cmd-show-test"><td><code>show test</code></td>`) {
		t.Error("the row does not open with the registry path it is anchored on")
	}
}

// VALIDATES: an operator whose availability nothing names stops the build.
//
// The qualifier is part of the published contract: a reader who cannot see that
// `match` needs rows will pipe into it and get an error. A catalog that states
// an availability this site has no word for would publish the operator with no
// qualifier at all, which reads as "always".
func TestAnUnknownOperatorAvailabilityStopsTheBuild(t *testing.T) {
	paths := commandSurfacePaths(t)
	writeCatalog(t, paths.Output, `[{"path":"show test","mode":"read-only","pipe-operations":
		[{"name":"json","source":"generic","argument":"optional","class":"global","available":"sometimes","description":"JSON"}]}]`)

	_, err := renderCLIReference(paths)
	if err == nil {
		t.Fatal("an unknown operator availability was published rather than refused")
	}
	if !strings.Contains(err.Error(), "sometimes") || !strings.Contains(err.Error(), "json") {
		t.Errorf("the refusal names neither the operator nor its availability: %v", err)
	}
}

// VALIDATES: a verb with more commands than one table can hold is split by
// subject, and its long tail shares one catch-all.
//
// `show` alone holds 254 commands across 67 subjects. Splitting every subject
// gives dozens of one-row tables and splitting none gives a table nobody can
// scan, so the rule is a threshold in each direction.
func TestAnOversizedVerbSplitsBySubjectWithACatchAll(t *testing.T) {
	commands := make([]catalogCommand, 0, 32)
	for _, path := range []string{"show bgp one", "show bgp two", "show bgp three", "show bgp four"} {
		commands = append(commands, catalogCommand{Path: path, Mode: "read-only"})
	}
	for index := range commandGroupMax {
		commands = append(commands, catalogCommand{Path: "show tail" + string(rune('a'+index)), Mode: "read-only"})
	}

	groups := groupCommands(commands)
	labels := make([]string, 0, len(groups))
	for _, group := range groups {
		labels = append(labels, group.Label)
	}
	if len(groups) != 2 || labels[0] != "show bgp" || labels[1] != "show (other)" {
		t.Fatalf("groups are %v, want [show bgp show (other)]", labels)
	}
	if len(groups[0].Commands) != 4 || len(groups[0].Commands) >= len(groups[1].Commands) {
		t.Errorf("the frequent subject holds %d commands and the tail %d",
			len(groups[0].Commands), len(groups[1].Commands))
	}
}

// writeCatalog replaces the published command catalog of one artifact.
func writeCatalog(t *testing.T, output, catalog string) {
	t.Helper()
	path := filepath.Join(output, filepath.FromSlash(catalogFile))
	if err := os.WriteFile(path, []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readFixture answers one golden file taken from the published site.
func readFixture(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// twoFormCommandCatalog is one command declaring both halves of its help: a
// one-line summary and a long form that shares no substring with it.
//
// The long form is deliberately longer than the 170 characters the retired
// `llms.txt` cut used, so a surface that reintroduced a character budget over
// the wrong field would publish an ellipsis this fixture can see.
const twoFormCommandCatalog = `[{
 "path": "show test",
 "short-help": "Show the rows of the test table.",
 "description": "Each row is one entry of the test table, in the order the table holds them. The count column is what the table has answered since the last clear, and it never restarts on its own.",
 "mode": "read-only",
 "wire-method": "ze-test:rows"
}]`

// VALIDATES: the CLI reference row carries the declared summary and nothing of
// the long form (AC-9).
//
// The row is one line of a table an operator scans, so the long form has no
// place in it. Both halves are declared, so a row that carried the long form
// would be a renderer reading the wrong field rather than a truncation.
func TestPublishedCommandRowUsesSummary(t *testing.T) {
	paths := commandSurfacePaths(t)
	writeCatalog(t, paths.Output, twoFormCommandCatalog)
	if _, err := renderCLIReference(paths); err != nil {
		t.Fatal(err)
	}

	page := readArtifact(t, paths.Output, cliReferenceDest)
	row := publishedRow.FindString(page)
	if row == "" {
		t.Fatalf("the page carries no command row:\n%s", page)
	}
	if !strings.Contains(row, "Show the rows of the test table.") {
		t.Errorf("the row does not carry the declared summary:\n%s", row)
	}
	if strings.Contains(row, "since the last clear") {
		t.Errorf("the row carries the long form, which the detail page renders:\n%s", row)
	}

	mirror := markdownVisibleText(t, readArtifact(t, paths.Output,
		strings.TrimSuffix(cliReferenceDest, pageIndexFile)+pageMirrorFile))
	if !strings.Contains(mirror, "Show the rows of the test table.") {
		t.Error("the reference mirror does not carry the declared summary")
	}
	if strings.Contains(mirror, "since the last clear") {
		t.Error("the reference mirror carries the long form")
	}
}

// TestCommandSurfacesPreserveLiteralHelp renders controlled registry text through
// each Markdown producer and the site's Markdown engine, not a source-text check.
func TestCommandSurfacesPreserveLiteralHelp(t *testing.T) {
	for _, summary := range []string{
		"Plain summary",
		"Select <destination> and <source>.",
		"Keep <strong>literal</strong> &amp; text.",
		"Keep *stars*, _underscores_, `ticks`, [links](https://example.invalid/), and ~tildes~.",
		`Keep \paths and left | right.`,
		"- item",
		"+ item",
		"1. item",
		"---",
	} {
		t.Run(summary, func(t *testing.T) {
			commands := []catalogCommand{{
				Path:        "show test",
				Mode:        "read-only",
				ShortHelp:   summary,
				Description: summary,
				Usage:       "show test <destination>",
			}}
			var llms textbuf.Buffer
			writeLLMSCommands(&llms, &llmsInputs{Commands: commands})
			surfaces := map[string]string{
				"reference": cliReferenceMirror(commands, groupCommands(commands),
					&factLookup{snapshot: factSnapshotOf(t, &siteFacts{CLICommands: 1, CLIGroups: 1})}),
				"llms": llms.String(),
				"detail": equivalentDetailMirror(
					&equivalentMapping{}, &equivalentRow{Command: &commands[0]}, nil,
				),
			}
			for name, markdown := range surfaces {
				t.Run(name, func(t *testing.T) {
					body, _, err := renderMarkdown([]byte(markdown))
					if err != nil {
						t.Fatal(err)
					}
					if got := visibleText(body); !strings.Contains(got, summary) {
						t.Fatalf("literal help lost: want %q in %q", summary, got)
					}
					if !strings.Contains(visibleText(body), commands[0].Usage) {
						t.Fatalf("usage code span lost its placeholder:\n%s", body)
					}
					if name == "detail" {
						if got := strings.Count(visibleText(body), summary); got != 2 {
							t.Fatalf("summary and long help must both survive: got %d copies", got)
						}
					}
					if name == "reference" {
						cells := rowCells(body)
						if len(cells) != 4 {
							t.Fatalf("literal help changed table shape: %v", cells)
						}
					}
				})
			}
		})
	}
}

// VALIDATES: AC-2. The CLI reference and the command-equivalents page publish
// the facts snapshot's command count, never a count of the catalog in hand.
//
// The method states a snapshot that disagrees with the fixture catalog (9999
// commands in 77 groups), renders both pages, and asks each page for the
// snapshot's figures inside their markers, each mirror for them as plain text,
// and every one of the four for no copy of the catalog's own count.
func TestTheCommandCountIsTheSnapshotsNotARecount(t *testing.T) {
	paths := commandSurfacePaths(t)
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	recount := strconv.Itoa(len(commands))
	facts := siteFacts{Sources: map[string]string{}}
	if err := factsFromCommandSurfaces(paths.Output, &facts); err != nil {
		t.Fatal(err)
	}
	facts.CLICommands, facts.CLIGroups = 9999, 77
	content, err := renderSiteFacts(&facts)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeNamedArtifact(paths.Output, factsFile, content); err != nil {
		t.Fatal(err)
	}
	if _, err := renderCLIReference(paths); err != nil {
		t.Fatal(err)
	}
	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatal(err)
	}

	cli := "reference/cli/"
	equivalents := "reference/command-equivalents/"
	for _, want := range []struct{ file, text string }{
		{cli + pageIndexFile, markedFact("cli_commands", "9999") + " commands across " + markedFact("cli_groups", "77")},
		{cli + pageMirrorFile, "9999 commands across 77 groups"},
		{equivalents + pageIndexFile, "<strong>" + markedFact("cli_commands", "9999") + "</strong><span>live Ze commands"},
		{equivalents + pageMirrorFile, "9999 live Ze commands."},
	} {
		page := readArtifact(t, paths.Output, want.file)
		if !strings.Contains(page, want.text) {
			t.Errorf("%s does not state the snapshot's count as %q", want.file, want.text)
		}
		for _, recounted := range []string{recount + " commands", ">" + recount + "<", recount + " live Ze commands"} {
			// A whole figure only: 9999 holds the digits of a catalog of 9.
			if regexp.MustCompile(`(^|[^0-9,])` + regexp.QuoteMeta(recounted)).MatchString(page) {
				t.Errorf("%s states the catalog's own count %q rather than the snapshot's", want.file, recounted)
			}
		}
		if strings.HasSuffix(want.file, pageMirrorFile) && strings.Contains(page, "data-ze-stat") {
			t.Errorf("%s carries a marked span, and a Markdown mirror takes the plain value", want.file)
		}
	}
}

// VALIDATES: the owner rule that no page carries its own copy of a changing
// value, for the per-vendor and per-group counts. Every vendor coverage card,
// the coverage total, every verb summary of the command-equivalents catalog
// and every CLI reference group count is the snapshot's value inside its
// marker, and the CLI mirror takes the plain one.
//
// Method: derive the snapshot from the fixture, overwrite every one of these
// counts with a figure no recount can produce (9000 and up), render both
// pages, and look for each overwritten figure in its marker.
func TestThePerVendorAndPerGroupCountsAreTheSnapshots(t *testing.T) {
	paths := commandSurfacePaths(t)
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := loadEquivalentMapping(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	facts := siteFacts{Sources: map[string]string{}}
	if err := factsFromCommandSurfaces(paths.Output, &facts); err != nil {
		t.Fatal(err)
	}
	if len(facts.Equivalents.Vendors) == 0 || len(facts.Equivalents.Groups) == 0 || len(facts.CLIGroupCommands) == 0 {
		t.Fatalf("the fixture derives no per-vendor or per-group count: %+v", facts.Equivalents)
	}
	figure := 9000
	next := func() int { figure++; return figure }
	for vendor := range facts.Equivalents.Vendors {
		facts.Equivalents.Vendors[vendor] = factsVendorCoverage{Commands: next(), Lines: next()}
	}
	facts.Equivalents.VendorLines = next()
	for group := range facts.Equivalents.Groups {
		facts.Equivalents.Groups[group] = factsEquivalentGroup{Equivalent: next(), Reviewed: next(), Total: next()}
	}
	for group := range facts.CLIGroupCommands {
		facts.CLIGroupCommands[group] = next()
	}
	content, err := renderSiteFacts(&facts)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeNamedArtifact(paths.Output, factsFile, content); err != nil {
		t.Fatal(err)
	}
	if _, err := renderCLIReference(paths); err != nil {
		t.Fatal(err)
	}
	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatal(err)
	}

	equivalents := readArtifact(t, paths.Output, "reference/command-equivalents/"+pageIndexFile)
	marked := func(key string, value int) string { return markedFact(key, strconv.Itoa(value)) }
	var wants []string
	for _, vendor := range mapping.vendorIDs() {
		coverage := facts.Equivalents.Vendors[vendor]
		wants = append(wants,
			"<strong>"+marked(vendorCoverageKey(vendor, "commands"), coverage.Commands)+"</strong>",
			marked(vendorCoverageKey(vendor, "lines"), coverage.Lines)+" command lines")
	}
	wants = append(wants, "<strong>"+marked("equivalents.vendor_lines", facts.Equivalents.VendorLines)+"</strong>")
	rows, _ := mapping.rows(commands)
	for _, group := range groupEquivalentRows(rows) {
		counts := facts.Equivalents.Groups[commandSlug(group.Label)]
		wants = append(wants,
			marked(equivalentGroupKey(group.Label, "equivalent"), counts.Equivalent)+" equivalent, "+
				marked(equivalentGroupKey(group.Label, "reviewed"), counts.Reviewed)+" reviewed, "+
				marked(equivalentGroupKey(group.Label, "total"), counts.Total)+" total")
	}
	for _, want := range wants {
		if !strings.Contains(equivalents, want) {
			t.Errorf("the command-equivalents page does not state the snapshot's %q", want)
		}
	}

	cli := readArtifact(t, paths.Output, "reference/cli/"+pageIndexFile)
	mirror := readArtifact(t, paths.Output, "reference/cli/"+pageMirrorFile)
	for _, group := range groupCommands(commands) {
		count := facts.CLIGroupCommands[commandSlug(group.Label)]
		want := marked(cliGroupKey(group.Label), count)
		if strings.Count(cli, want) != 2 {
			t.Errorf("the CLI reference states %s %d times, want the navigation and the group summary", want, strings.Count(cli, want))
		}
		if plain := "## " + group.Label + " (" + strconv.Itoa(count) + ")"; !strings.Contains(mirror, plain) {
			t.Errorf("the CLI mirror does not state the snapshot's %q", plain)
		}
	}
}
