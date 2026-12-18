// Design: website/AI.md -- one page per live command, mapping it onto the vendor CLIs
package site

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// VALIDATES: a command-equivalent detail page reads as the published one and
// carries the whole site shell.
//
// The published pair is `show bgp` at gh-pages HEAD 2fa8fa2ad: the command with
// the most curated vendor equivalents, pipe aliases and address fields, so the
// comparison exercises every card the page can carry. Commit 9f45348a7
// published a 481-byte fragment over each of these 396 pages.
func TestACommandEquivalentPageReadsAsThePublishedPage(t *testing.T) {
	paths := commandSurfacePaths(t)

	routes, err := renderCommandEquivalents(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 10 {
		t.Fatalf("the producer claimed %d routes, want one index and nine detail pages", len(routes))
	}
	page := readArtifact(t, paths.Output, equivalentsDirectory+"/show-bgp/"+pageIndexFile)
	for _, chrome := range []string{
		"<title>show bgp - Command Equivalents - Ze</title>",
		`<link rel="canonical" href="https://ze-software.net/reference/command-equivalents/show-bgp/" />`,
		`<link rel="stylesheet" href="../../../assets/site.css" />`,
		`<div id="site-header-mount" data-header-src="../../../assets/header.html"`,
		`<main id="top" class="has-page-sidebar" tabindex="-1">`,
		"<footer>",
	} {
		if !strings.Contains(page, chrome) {
			t.Errorf("the published detail page is missing %q", chrome)
		}
	}

	// One row is removed from the published page before comparing, and it is
	// the one deliberate deviation on this surface. The published Syntax row
	// carried the retired `syntax` value, scraped out of the description prose
	// and cut at the first ". ". Its replacement is a Usage row taken from the
	// command model, which `show bgp` does not have in the published catalog,
	// so the row is absent rather than wrong.
	// The second deliberate deviation is the help split. The published lead was
	// one hard-coded sentence naming the command a second time, and the card's
	// Description body carried the one authored string. The lead is now the
	// command's declared summary, and the body is the long form, which this
	// published catalog predates and does not declare. So the published lead is
	// replaced by the published body, and the body is removed.
	summary := publishedCommandSummary(t, paths, "show bgp")
	got := visibleText(mainContent(t, page))
	published := publishedSyntaxRow.ReplaceAllString(
		readFixture(t, "published-equivalent-show-bgp.html"), "")
	published = publishedDescriptionBody.ReplaceAllString(published, "")
	want := visibleText(mainContent(t, published))
	want = strings.Replace(want, "Command details and vendor equivalents for show bgp.", summary, 1)
	assertPublishedReadingSurvives(t, "the detail page", got, want)

	// The mirror carries the same deviation, plus one label correction: the
	// published page and its own mirror spelled one field "Pipes, on its rows"
	// and "Pipes, on rows". One concept takes one name, so both now read the
	// page's spelling.
	mirror := readArtifact(t, paths.Output, equivalentsDirectory+"/show-bgp/"+pageMirrorFile)
	wantMirror := strings.ReplaceAll(readFixture(t, "published-equivalent-show-bgp.md"),
		"- Pipes, on rows:", "- Pipes, on its rows:")
	wantMirror = strings.ReplaceAll(wantMirror, "- Syntax: `show bgp`\n", "")
	// The help split again: the published mirror wrote the command's own prose
	// after the fact list, and the summary is now the mirror's lede. The
	// paragraph is moved to where the lede is written rather than dropped.
	wantMirror = strings.Replace(wantMirror, "\n"+summary+"\n", "", 1)
	wantMirror = strings.Replace(wantMirror,
		"# `show bgp`\n", "# `show bgp`\n\n"+summary+"\n", 1)
	assertPublishedMirrorSurvives(t, mirror, wantMirror)
}

// publishedCommandSummary answers one command's declared summary as a reader
// meets it: the runs of whitespace collapsed, which is what both the page and
// its mirror write.
func publishedCommandSummary(t *testing.T, paths Paths, path string) string {
	t.Helper()
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	for index := range commands {
		if commands[index].Path == path {
			return strings.Join(strings.Fields(commands[index].ShortHelp), " ")
		}
	}
	t.Fatalf("the fixture catalog holds no command %q", path)
	return ""
}

// assertPublishedReadingSurvives reports the first word of the published page a
// rendered page drops.
//
// The comparison is a subsequence rather than an equality, because the owner
// released the command surfaces from rendered parity on 2026-08-29: they now
// state four fields the published page discarded. Every word the published page
// read must still be read, in the published order, so dropping one still fails;
// a word between two of them is the enrichment and passes.
func assertPublishedReadingSurvives(t *testing.T, subject, got, want string) {
	t.Helper()
	rendered := strings.Fields(got)
	published := strings.Fields(want)
	position := 0
	for index, word := range published {
		for position < len(rendered) && rendered[position] != word {
			position++
		}
		if position == len(rendered) {
			t.Errorf("%s drops %q, which the published page reads after %q",
				subject, word, strings.Join(published[max(0, index-6):index], " "))
			return
		}
		position++
	}
}

// assertPublishedMirrorSurvives reports the first rendered line the mirror
// drops. Both inputs use the site's Markdown renderer so escape spelling may
// differ, but visible prose, markup, links and their order must survive.
func assertPublishedMirrorSurvives(t *testing.T, got, want string) {
	t.Helper()
	renderedHTML, _, err := renderMarkdown([]byte(got))
	if err != nil {
		t.Fatal(err)
	}
	publishedHTML, _, err := renderMarkdown([]byte(want))
	if err != nil {
		t.Fatal(err)
	}
	rendered := strings.Split(renderedHTML, "\n")
	published := strings.Split(publishedHTML, "\n")
	position := 0
	for index, line := range published {
		for position < len(rendered) && rendered[position] != line {
			position++
		}
		if position == len(rendered) {
			t.Errorf("the mirror drops %q, which the published mirror writes after %q",
				line, strings.Join(published[max(0, index-3):index], " / "))
			return
		}
		position++
	}
}

// publishedSyntaxRow matches the detail-card row that carried the retired
// `syntax` value, so a comparison can state that one difference by name.
var publishedSyntaxRow = regexp.MustCompile(`(?s)<div><dt>Syntax</dt>.*?</div>`)

// publishedDescriptionBody matches the detail card's Description block, which
// carried the one authored string before the help split. The block now carries
// the long form, and this published catalog declares none.
var publishedDescriptionBody = regexp.MustCompile(`(?s)<h3>Description</h3><p>.*?</p>`)

// mainOpen matches the element a published page opens its content with.
var mainOpen = regexp.MustCompile(`<main\b[^>]*>`)

// mainContent answers what one page holds between <main> and </main>, which is
// the part a producer writes. The chrome around it is the shared shell and is
// asserted separately.
func mainContent(t *testing.T, page string) string {
	t.Helper()
	opening := mainOpen.FindStringIndex(page)
	if opening == nil {
		t.Fatal("the page carries no <main>")
	}
	closing := strings.Index(page[opening[1]:], "</main>")
	if closing < 0 {
		t.Fatal("the page opens <main> and never closes it")
	}
	return page[opening[1] : opening[1]+closing]
}

// VALIDATES: the index row of each command names the command, its detail page
// and its vendor equivalents.
//
// The Ze cell carries exactly ONE code span holding the registry path, which is
// the identity `id="cmd-eq-<slug>"` already states. The published page put the
// scraped `syntax` value there instead, so 80 rows disagreed with their own
// anchor.
func TestTheEquivalentIndexRowNamesTheCommandAndItsDetailPage(t *testing.T) {
	paths := commandSurfacePaths(t)
	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatal(err)
	}

	index := readArtifact(t, paths.Output, equivalentsIndexDest)
	for _, want := range []string{
		`<tr id="cmd-eq-show-bgp"`,
		`<td class="cmd-eq-ze"><a href="show-bgp/"><code>show bgp</code></a>`,
		`<td class="cmd-eq-detail-link"><a href="show-bgp/">details</a></td>`,
		"<code>show bgp summary</code>",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("the index is missing %q", want)
		}
	}
	mirror := readArtifact(t, paths.Output, equivalentsDirectory+"/"+pageMirrorFile)
	if !strings.Contains(mirror, "| `show bgp` | Read-only |") {
		t.Errorf("the index mirror does not carry the show bgp row:\n%s", mirror)
	}
	if !strings.Contains(mirror, "[details](show-bgp/)") {
		t.Error("the index mirror does not link the detail page")
	}
}

// VALIDATES: a detail page says what a command that declares no backend, no
// task level and no subcommand takes instead.
//
// Each of those three absences is an answer rather than a hole: no backend list
// means every backend implements the command, and no task level means the MCP
// default. A page that left the row out would send a reader to the YANG to
// learn what the blank meant. A level nobody named is published as it stands,
// because inventing a meaning for it would be worse than showing the word.
func TestADetailPageStatesWhatAnUndeclaredCommandTakes(t *testing.T) {
	paths := commandSurfacePaths(t)
	writeCatalog(t, paths.Output, `[{"path":"show test","mode":"read-only",
		"description":"Show the rows of the test table.","task-support":"sometimes"},
		{"path":"show plain","mode":"read-only","description":"Show the plain rows."}]`)
	writeEquivalentMapping(t, paths.Output)

	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatal(err)
	}
	plain := equivalentsDirectory + "/show-plain/"
	page := visibleText(mainContent(t, readArtifact(t, paths.Output, plain+pageIndexFile)))
	mirror := readArtifact(t, paths.Output, plain+pageMirrorFile)
	for _, absence := range []string{
		"any backend",
		"optional: the MCP call is synchronous, which is the default",
		"none: this command takes no subcommand",
		"No command-specific arguments listed.",
	} {
		if !strings.Contains(page, absence) {
			t.Errorf("the detail page does not say %q", absence)
		}
		if !strings.Contains(mirror, absence) {
			t.Errorf("the detail mirror does not say %q", absence)
		}
	}
	unknown := readArtifact(t, paths.Output, equivalentsDirectory+"/show-test/"+pageMirrorFile)
	if !strings.Contains(unknown, "- Task support: sometimes\n") {
		t.Errorf("a task level this site has no wording for is not published as it stands:\n%s", unknown)
	}
}

// VALIDATES: a command the binary no longer has loses its detail page.
//
// Without this the producer stops writing the page, nothing else claims it, and
// the seed carries it into every later build: a route frozen at its last
// content with a fresh timestamp, which is the failure this whole spec exists
// to remove.
func TestARetiredCommandLosesItsDetailPage(t *testing.T) {
	paths := commandSurfacePaths(t)
	retired := filepath.Join(paths.Output, filepath.FromSlash(equivalentsDirectory), "show-retired")
	if err := os.MkdirAll(retired, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(retired, pageIndexFile), []byte("<html>gone</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(retired); !os.IsNotExist(err) {
		t.Errorf("the page of a retired command survived the build: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.Output, filepath.FromSlash(equivalentsDirectory), "show-bgp")); err != nil {
		t.Errorf("a live command lost its page: %v", err)
	}
}

// VALIDATES: a curated intent naming a command the binary does not have stops
// the build.
//
// The whole point of the page is that a migrating operator can type the Ze
// command it names. An intent left behind by a rename would publish a command
// nobody can run, and nothing else in the build would notice.
func TestAStaleCuratedCommandStopsTheBuild(t *testing.T) {
	paths := commandSurfacePaths(t)
	path := filepath.Join(paths.Output, filepath.FromSlash(equivalentsFile))
	if err := os.WriteFile(path, []byte(`{"schema-version":1,
		"vendors":{"vyos":{"label":"VyOS","short-label":"VyOS"}},
		"entries":[{"id":"stale","category":"BGP","intent":"Show peers","ze":["show bgp gone"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := renderCommandEquivalents(paths)
	if err == nil {
		t.Fatal("a stale curated command was published rather than refused")
	}
	if !strings.Contains(err.Error(), "show bgp gone") || !strings.Contains(err.Error(), "stale") {
		t.Errorf("the refusal names neither the entry nor the command: %v", err)
	}
}

// VALIDATES: a curated spelling that selects a view of a live command
// (`show bgp | summary`) is published on that command's detail page, and one
// whose view the command does not answer stops the build.
// PREVENTS: the build refusing every view spelling because the catalog lists
// commands, not command-and-view lines, and a stage naming a view nobody can
// type being published.
func TestACuratedViewOfALiveCommandIsPublishedOnItsPage(t *testing.T) {
	write := func(t *testing.T, paths Paths, spelling string) {
		t.Helper()
		path := filepath.Join(paths.Output, filepath.FromSlash(equivalentsFile))
		mapping := `{"schema-version":1,
			"vendors":{"vyos":{"label":"VyOS","short-label":"VyOS"}},
			"entries":[{"id":"bgp-summary","category":"BGP","intent":"Summarize the BGP peers","ze":["` + spelling + `"],
				"vendors":{"vyos":[{"command":"show ip bgp summary","mode":"operational","confidence":"unknown"}]}}]}`
		if err := os.WriteFile(path, []byte(mapping), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	paths := commandSurfacePaths(t)
	write(t, paths, "show bgp | summary")
	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatalf("a view the live command answers was refused: %v", err)
	}
	page, err := os.ReadFile(filepath.Join(paths.Output, filepath.FromSlash(equivalentsDirectory), "show-bgp", pageIndexFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "show ip bgp summary") {
		t.Error("the show bgp page does not carry the vendor command of the view spelled after its pipe")
	}

	paths = commandSurfacePaths(t)
	write(t, paths, "show bgp | nonesuch")
	_, err = renderCommandEquivalents(paths)
	if err == nil {
		t.Fatal("a view the live command does not answer was published rather than refused")
	}
	for _, want := range []string{"bgp-summary", "show bgp | nonesuch", "nonesuch"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal omits %q: %v", want, err)
		}
	}
}

// VALIDATES: a vendor command citing a source its vendor's documentation list
// does not define stops the build, and the refusal names the entry, the command
// and the id.
//
// sourceLinks drops an id it cannot find, so without this check the detail page
// publishes a "verified" badge with no source behind it. The second document
// proves the check is per vendor: an id another vendor defines is no evidence.
func TestAnUndefinedSourceStopsTheBuild(t *testing.T) {
	for name, ref := range map[string]string{"undefined": "vyos-missing", "another vendor's": "junos-route"} {
		t.Run(name, func(t *testing.T) {
			paths := commandSurfacePaths(t)
			path := filepath.Join(paths.Output, filepath.FromSlash(equivalentsFile))
			mapping := `{"schema-version":1,
				"vendors":{
					"junos-mx":{"label":"Juniper Junos MX","documentation":[{"id":"junos-route","label":"show route","url":"https://example.net/junos"}]},
					"vyos":{"label":"VyOS","documentation":[{"id":"vyos-cli","label":"CLI","url":"https://example.net/vyos"}]}},
				"entries":[{"id":"uncited","category":"BGP","intent":"Show peers","ze":["show bgp"],
					"vendors":{"vyos":[{"command":"show bgp summary","mode":"operational","confidence":"verified","source-refs":["` + ref + `"]}]}}]}`
			if err := os.WriteFile(path, []byte(mapping), 0o644); err != nil {
				t.Fatal(err)
			}

			_, err := renderCommandEquivalents(paths)
			if err == nil {
				t.Fatalf("a command citing the %s source %q was published rather than refused", name, ref)
			}
			for _, want := range []string{"uncited", "show bgp summary", ref, "documentation"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal omits %q: %v", want, err)
				}
			}
		})
	}
}

// VALIDATES: a command citing a document its vendor defines is published.
//
// The counterpart of TestAnUndefinedSourceStopsTheBuild: the same mapping with a
// defined id builds, so the refusal above is the source check and not the
// fixture.
func TestADefinedSourceIsPublished(t *testing.T) {
	paths := commandSurfacePaths(t)
	path := filepath.Join(paths.Output, filepath.FromSlash(equivalentsFile))
	if err := os.WriteFile(path, []byte(`{"schema-version":1,
		"vendors":{"vyos":{"label":"VyOS","documentation":[{"id":"vyos-cli","label":"CLI","url":"https://example.net/vyos"}]}},
		"entries":[{"id":"cited","category":"BGP","intent":"Show peers","ze":["show bgp"],
			"vendors":{"vyos":[{"command":"show bgp summary","mode":"operational","confidence":"verified","source-refs":["vyos-cli"]}]}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatalf("a command citing a defined source was refused: %v", err)
	}
	page := readArtifact(t, paths.Output, equivalentsDirectory+"/show-bgp/"+pageIndexFile)
	if !strings.Contains(page, `href="https://example.net/vyos"`) {
		t.Error("the detail page does not link the cited source")
	}
}

// VALIDATES: the routes these producers claim are exactly the published ones,
// and the arithmetic AC-1 counts lands where the phase says it does.
//
// The two inputs are both taken from gh-pages HEAD 2fa8fa2ad: the 712 published
// routes the coverage check counts, and the 395 command paths the catalog held
// at that commit. A slug rule that renamed one directory would move 395 routes
// at once, and the coverage check would report them as 395 unclaimed pages
// beside 395 new ones with nothing to say they are the same page.
func TestTheCommandSurfacesClaimOnlyPublishedRoutes(t *testing.T) {
	published := make(map[string]bool)
	for route := range strings.SplitSeq(strings.TrimSpace(readFixture(t, "published-routes.txt")), "\n") {
		published[route] = true
	}
	paths := strings.Split(strings.TrimSpace(readFixture(t, "published-command-paths.txt")), "\n")

	claimed := []string{"/reference/cli/", "/" + strings.TrimSuffix(equivalentsIndexDest, pageIndexFile)}
	for _, path := range paths {
		claimed = append(claimed, "/"+equivalentsDirectory+"/"+commandSlug(path)+"/")
	}
	for _, route := range claimed {
		if !published[route] {
			t.Errorf("%s is claimed but was never published", route)
		}
	}
	if len(claimed) != 397 {
		t.Fatalf("the command surfaces claim %d routes, want 397", len(claimed))
	}
	t.Logf("the command surfaces claim %d of the %d published routes, leaving %d for the phases after this one",
		len(claimed), len(published), len(published)-148-len(claimed))
}
