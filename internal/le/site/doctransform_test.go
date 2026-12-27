// Design: website/AI.md -- each pass over a rendered body, on its own
package site

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestEvidenceCellsLiftCitationsOntoTheirOwnLines covers the comparison
// tables' citation layout.
//
// A comparison table states a claim and the files that prove it in one cell,
// which a reader has to disentangle. The pass lifts the citations out, keeps
// them as code elements so the page's own script still resolves each one, and
// leaves a cell that cites nothing exactly as it was.
func TestEvidenceCellsLiftCitationsOntoTheirOwnLines(t *testing.T) {
	cells := []struct {
		name string
		cell string
		want string
	}{
		{
			name: "a file the sentence names keeps its place",
			cell: "<td>Ze has <code>go.mod</code>; VyOS has Debian/Python package metadata.</td>",
			want: "<td>Ze has <code>go.mod</code>; VyOS has Debian/Python package metadata.</td>",
		},
		{
			name: "an address at the end of a sentence keeps its place",
			cell: "<td>Can upload to <code>ftp://</code> or <code>scp://host/file.tar</code>.</td>",
			want: "<td>Can upload to <code>ftp://</code> or <code>scp://host/file.tar</code>.</td>",
		},
		{
			name: "a verb between two files keeps both",
			cell: "<td><code>a/one.py</code> calls <code>a/two.py</code></td>",
			want: "<td><code>a/one.py</code> calls <code>a/two.py</code></td>",
		},
		{
			name: "a linked file keeps its link",
			cell: `<td>Done. <a href="../x/"><code>a/one.go</code></a></td>`,
			want: `<td>Done. <a href="../x/"><code>a/one.go</code></a></td>`,
		},
		{
			name: "a line range joins the citation it continues",
			cell: "<td>Static routes program the FIB (<code>ze/internal/plugins/static/routes.go:1-15</code>, <code>:24-43</code>).</td>",
			want: `<td>Static routes program the FIB. <span class="ev-src"><span class="ev-ref">` +
				`<code>internal/plugins/static/routes.go:1-15</code>, <code>:24-43</code></span></span></td>`,
		},
		{
			name: "two files after the sentence each take a line",
			cell: "<td>Restarts. <code>a/one.c</code> and <code>b/two.c</code>.</td>",
			want: `<td>Restarts. <span class="ev-src"><span class="ev-ref"><code>a/one.c</code></span>` +
				`<span class="ev-ref"><code>b/two.c</code></span></span></td>`,
		},
		{
			name: "the source button follows the finding and keeps its note",
			cell: `<td>Restarts; <code>a/one.c</code> <details class="comparison-evidence"><span>See <code>b/two.c</code></span></details></td>`,
			want: `<td>Restarts. <details class="comparison-evidence"><span>See <code>b/two.c</code></span></details> ` +
				`<span class="ev-src"><span class="ev-ref"><code>a/one.c</code></span></span></td>`,
		},
		{
			name: "a cell that cites nothing is left alone",
			cell: "<td>Run <code>ze show bgp summary</code> to see the peers.</td>",
			want: "<td>Run <code>ze show bgp summary</code> to see the peers.</td>",
		},
	}
	for _, cell := range cells {
		t.Run(cell.name, func(t *testing.T) {
			if got := relayoutEvidenceCells(cell.cell); got != cell.want {
				t.Errorf("relayout gave\n  %s\nwant\n  %s", got, cell.want)
			}
		})
	}
}

// TestEvidenceCleanupKeepsACharacterReferenceWhole is the regression this pass
// acquired when the renderer changed.
//
// The prose cleanups treat a semicolon as punctuation a lifted citation left
// behind. goldmark writes a quotation mark inside a code span as &quot;, whose
// closing semicolon is not that, and rewriting it publishes the literal text
// &quot to a reader. The retired renderer left the quotation mark alone and so
// never met the case.
func TestEvidenceCleanupKeepsACharacterReferenceWhole(t *testing.T) {
	const cell = `<td>traceroute builds ICMP through <code>net.ListenPacket(&quot;ip4:icmp&quot;, ...)</code>, ` +
		`which the kernel refuses. <code>internal/test/runner/caps_declaration_lint_test.go</code></td>`
	got := relayoutEvidenceCells(cell)
	if strings.Contains(got, "&quot,") || strings.Contains(got, "&quot.") {
		t.Errorf("the cleanup broke a character reference:\n%s", got)
	}
	if strings.Count(got, "&quot;") != 2 {
		t.Errorf("both quotation marks must survive the cleanup:\n%s", got)
	}
	if !strings.Contains(got, `<span class="ev-src">`) {
		t.Errorf("the citation must still move onto its own line:\n%s", got)
	}
}

// VALIDATES: the prose cleanups of an evidence cell leave the markup of the
// prose alone, so a relative link keeps its address.
// PREVENTS: the cleanup that collapses a run of full stops reading the "../"
// of an href as punctuation, which published the RSVP-TE guide link of
// reference/feature-status as ". /. /guides/rsvp-te/", an address that
// resolves nowhere.
func TestEvidenceCleanupKeepsALinkAddressWhole(t *testing.T) {
	const cell = `<td>Interop runs against freeRouter, driven through the ` +
		`<a href="../../guides/rsvp-te/" title="RSVP-TE ; setup">RSVP-TE guide</a>, outside the suites. ` +
		`<code>test/interop-rsvpte/Dockerfile.freertr</code></td>`
	got := relayoutEvidenceCells(cell)
	if !strings.Contains(got, `<a href="../../guides/rsvp-te/" title="RSVP-TE ; setup">RSVP-TE guide</a>`) {
		t.Errorf("the cleanup changed the link:\n%s", got)
	}
	if !strings.Contains(got, `<span class="ev-src">`) {
		t.Errorf("the citation must still move onto its own line:\n%s", got)
	}
}

// TestAVerdictCellTakesItsSymbol pins the visible qualification and the
// accessible name of each symbol. Markup surrounding the verdict stays intact.
func TestAVerdictCellTakesItsSymbol(t *testing.T) {
	cells := map[string]string{
		"<td>Yes</td>":              `<td class="cell-yes"><span role="img" aria-label="Yes">✓</span></td>`,
		"<td>No, not on Linux</td>": `<td class="cell-no"><span role="img" aria-label="No">✕</span>, not on Linux</td>`,
		"<td>Partial</td>":          `<td class="cell-partial"><span role="img" aria-label="Partial">∿</span></td>`,
		`<td>Yes (<a href="/guide/">Linux</a> only)</td>`: `<td class="cell-yes"><span role="img" aria-label="Yes">✓</span> (<a href="/guide/">Linux</a> only)</td>`,
		"<td>N/A</td>":                  `<td class="cell-na">N/A</td>`,
		`<td class="own">Yes</td>`:      `<td class="own">Yes</td>`,
		"<td>Yesterday's counters</td>": "<td>Yesterday's counters</td>",
		"<td>Nothing to report</td>":    "<td>Nothing to report</td>",
		"<td><code>No</code></td>":      "<td><code>No</code></td>",
	}
	const head = "<table><thead><tr><th>Feature</th><th>Ze</th><th>Notes</th></tr></thead><tbody><tr><td>No export</td>"
	const tail = "<td>No extra setup</td></tr></tbody></table>"
	const evidence = "<table><thead><tr><th>Area</th><th>Ze evidence</th></tr></thead><tbody><tr><td>API</td><td>Partial. See the guide.</td></tr></tbody></table>"
	for cell, want := range cells {
		if got := colorCodeCells(head + cell + tail + evidence); got != head+want+tail+evidence {
			t.Errorf("%s rendered in %s, want %s", cell, got, want)
		}
	}
}

// TestALinkThatLeavesTheSiteOpensInANewTab covers the external-link pass. The
// new page must not reach back into this one through window.opener, so every
// outward link states rel="noopener", and a rel the author already wrote
// survives.
func TestALinkThatLeavesTheSiteOpensInANewTab(t *testing.T) {
	links := map[string]string{
		`<a href="https://github.com/ze-software/ze">code</a>`: `<a href="https://github.com/ze-software/ze" target="_blank" rel="noopener">code</a>`,
		`<a href="../guides/rpki/">RPKI</a>`:                   `<a href="../guides/rpki/">RPKI</a>`,
		`<a href="https://ze-software.net/faq/">FAQ</a>`:       `<a href="https://ze-software.net/faq/">FAQ</a>`,
		`<a rel="nofollow" href="https://example.test/">x</a>`: `<a rel="nofollow noopener" href="https://example.test/" target="_blank">x</a>`,
		`<a href="mailto:ze@example.test">mail</a>`:            `<a href="mailto:ze@example.test">mail</a>`,
	}
	for link, want := range links {
		if got := patchExternalLinkTargets(link); got != want {
			t.Errorf("%s became\n  %s\nwant\n  %s", link, got, want)
		}
	}
}

// TestACrossDocumentLinkResolvesToThePublishedPage covers both halves of the
// link rewriting: the rendered page and its Markdown mirror.
//
// A link to another page the manifest publishes must keep the reader on the
// site. Every other relative link must reach the source on the code host,
// because this site publishes no page for it.
func TestACrossDocumentLinkResolvesToThePublishedPage(t *testing.T) {
	manifest := map[string]string{
		"guide/rpki.md":    "guides/rpki",
		"features/srv6.md": "features/srv6",
		"guide/anomaly.md": "guides/anomaly",
	}
	const from = "guides/anomaly"
	const docRel = "guide/anomaly.md"

	body := map[string]string{
		`<a href="rpki.md">RPKI</a>`:                                       `<a href="../rpki/">RPKI</a>`,
		`<a href="rpki.md#caches">caches</a>`:                              `<a href="../rpki/#caches">caches</a>`,
		`<a href="../features/srv6.md">SRv6</a>`:                           `<a href="../../features/srv6/">SRv6</a>`,
		`<a href="../../docs/guide/rpki.md">RPKI via root</a>`:             `<a href="../rpki/">RPKI via root</a>`,
		`<a href="../../third_party/vpp-patches-v26.06/README.md">VPP</a>`: `<a href="` + codeHostBlob + `third_party/vpp-patches-v26.06/README.md" target="_blank" rel="noopener">VPP</a>`,
		`<a href="unpublished.md">gone</a>`:                                `<a href="` + codeHostBlob + `docs/guide/unpublished.md" target="_blank" rel="noopener">gone</a>`, // <!-- doc-links: ignore (the page this case needs the manifest NOT to publish, so a link to it must reach the code host; a resolvable path would test nothing) -->
		`<a href="mcp/">MCP</a>`:                                           `<a href="` + codeHostTree + `docs/guide/mcp" target="_blank" rel="noopener">MCP</a>`,
		`<a href="https://example.test/">out</a>`:                          `<a href="https://example.test/">out</a>`,
		`<a href="#section">here</a>`:                                      `<a href="#section">here</a>`,
	}
	for link, want := range body {
		if got := rewriteDocLinks(link, docRel, manifest, from); got != want {
			t.Errorf("%s became\n  %s\nwant\n  %s", link, got, want)
		}
	}

	mirror := map[string]string{
		"[RPKI](rpki.md)":              "[RPKI](../rpki/index.md)",
		"[caches](rpki.md#caches)":     "[caches](../rpki/index.md#caches)",
		"[gone](unpublished.md)":       "[gone](" + codeHostBlob + "docs/guide/unpublished.md)",
		"[MCP](mcp/)":                  "[MCP](" + codeHostTree + "docs/guide/mcp)",
		"[out](https://example.test/)": "[out](https://example.test/)",
		"[picture](img/graph.png)":     "[picture](" + codeHostBlob + "docs/guide/img/graph.png)",
		// An image is copied beside the page, and code is text.
		"![picture](img/graph.png)":                "![picture](img/graph.png)",
		"[![picture](img/graph.png)](img/big.png)": "[![picture](img/graph.png)](img/big.png)",
		"`[a-z]([a-z-]*)` and [RPKI](rpki.md)":     "`[a-z]([a-z-]*)` and [RPKI](../rpki/index.md)",
		"```\n[a](b.png)\n```\n[RPKI](rpki.md)":    "```\n[a](b.png)\n```\n[RPKI](../rpki/index.md)",
	}
	for link, want := range mirror {
		if got := rewriteDocLinksMarkdown(link, docRel, manifest, from); got != want {
			t.Errorf("%s became\n  %s\nwant\n  %s", link, got, want)
		}
	}
}

// TestADocLinkToAnAuthoredPageStaysOnTheSite covers a guide that links a
// hand-written website page by its repository path, in the rendered page and
// in its Markdown mirror.
//
// The repository path is what resolves when the Markdown is read on the code
// host, so the guide writes that and the site turns it into the published
// route, relative to the guide's own directory two levels down, with the
// fragment kept. A website file the authored producer does not publish goes to
// the code host from both the page and the mirror. The manifest entry is the
// one authoredDocLinks derives for the page, which TestAuthoredDocLinksAreTheAuthoredPages pins.
func TestADocLinkToAnAuthoredPageStaysOnTheSite(t *testing.T) {
	manifest := map[string]string{
		"guide/netlab.md":                   "guides/netlab",
		"../website/labs/netlab/index.html": "labs/netlab",
	}
	const from = "guides/netlab"
	const docRel = "guide/netlab.md"

	body := map[string]string{
		`<a href="../../website/labs/netlab/index.html">lab</a>`:                  `<a href="../../labs/netlab/">lab</a>`,
		`<a href="../../website/labs/netlab/index.html#netlab-run-title">run</a>`: `<a href="../../labs/netlab/#netlab-run-title">run</a>`,
		`<a href="../../website/data/nav.json">nav</a>`:                           `<a href="` + codeHostBlob + `docs/../website/data/nav.json" target="_blank" rel="noopener">nav</a>`,
	}
	for link, want := range body {
		if got := rewriteDocLinks(link, docRel, manifest, from); got != want {
			t.Errorf("%s became\n  %s\nwant\n  %s", link, got, want)
		}
	}

	mirror := map[string]string{
		"[lab](../../website/labs/netlab/index.html)":                  "[lab](../../labs/netlab/)",
		"[run](../../website/labs/netlab/index.html#netlab-run-title)": "[run](../../labs/netlab/#netlab-run-title)",
		"[nav](../../website/data/nav.json)":                           "[nav](" + codeHostBlob + "docs/../website/data/nav.json)",
	}
	for link, want := range mirror {
		if got := rewriteDocLinksMarkdown(link, docRel, manifest, from); got != want {
			t.Errorf("%s became\n  %s\nwant\n  %s", link, got, want)
		}
	}
}

// TestAuthoredDocLinksAreTheAuthoredPages proves the docs link targets for the
// website come from the pages the authored producer publishes, read from the
// real checkout: a published page is keyed by its path from docs/ and answers
// its route, and a website file that is not a page is absent.
func TestAuthoredDocLinksAreTheAuthoredPages(t *testing.T) {
	root := repositoryRoot(t)
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: t.TempDir()}
	links, err := authoredDocLinks(paths)
	if err != nil {
		t.Fatalf("authored doc links: %v", err)
	}
	sources, err := authoredSources(paths.Source)
	if err != nil {
		t.Fatalf("authored sources: %v", err)
	}
	if len(links) != len(sources) {
		t.Errorf("%d link targets for %d authored pages", len(links), len(sources))
	}
	for key, want := range map[string]string{
		"../website/labs/netlab/index.html": "labs/netlab",
		"../website/style-guide/index.html": "style-guide",
	} {
		if got, published := links[key]; !published || got != want {
			t.Errorf("%s answered %q (published %v), want %q", key, got, published, want)
		}
	}
	if route, published := links["../website/data/nav.json"]; published {
		t.Errorf("a data file is no authored page, yet it answered the route %q", route)
	}
}

// TestAJourneyHeroWrapsTheTitleAndItsLead covers the hero block a page opens
// with, including the two shapes the retired renderer recognized and the one
// it left alone.
func TestAJourneyHeroWrapsTheTitleAndItsLead(t *testing.T) {
	withLead := wrapJourneyHero("<h1 id=\"t\">Title</h1>\n<p>The lead.</p>\n<p>Body.</p>", "Guide")
	want := "<div class=\"journey-hero reveal\">\n    <span class=\"journey-eyebrow\">Guide</span>\n" +
		"    <h1 id=\"t\">Title</h1>\n    <p>The lead.</p>\n</div>\n<p>Body.</p>"
	if withLead != want {
		t.Errorf("the hero must carry the title and its lead:\n%s\nwant\n%s", withLead, want)
	}

	titleOnly := wrapJourneyHero("<h1>Title</h1>\n<ul><li>a</li></ul>", "Guide")
	if strings.Contains(titleOnly, "<p>") || !strings.Contains(titleOnly, "<ul>") {
		t.Errorf("a page with no lead paragraph must take a hero with no paragraph:\n%s", titleOnly)
	}

	const noHeading = "<p>This page opens with prose.</p>"
	if got := wrapJourneyHero(noHeading, "Guide"); got != noHeading {
		t.Errorf("a page that opens with no heading has no title to present: %s", got)
	}
}

// TestANumberTokenResolvesFromTheFactsSnapshot covers the {{ze:...}} prose
// tokens: the plain value for a mirror, the marked span for the HTML, the
// refusal of a token whose key the snapshot does not name, and the build that
// has no snapshot yet.
func TestANumberTokenResolvesFromTheFactsSnapshot(t *testing.T) {
	tokens, err := parseSiteFactSnapshot([]byte(`{"tests":{"unit_display":"23,700+"}}`))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := tokens.substitute("Ze runs {{ze:tests.unit_display}} unit tests.", false)
	if err != nil || plain != "Ze runs 23,700+ unit tests." {
		t.Errorf("the mirror takes the plain number: %q %v", plain, err)
	}
	marked, err := tokens.substitute("Ze runs {{ze:tests.unit_display}} unit tests.", true)
	if err != nil || marked != `Ze runs <span data-ze-stat="tests.unit_display">23,700+</span> unit tests.` {
		t.Errorf("the page takes the marked number: %q %v", marked, err)
	}
	if _, err := tokens.substitute("Ze has {{ze:invented-count}} of them.", false); err == nil {
		t.Error("a token whose key the snapshot does not name can never resolve and must be refused")
	}
	nothing, err := siteFactSnapshot{}.substitute("Ze runs {{ze:tests.unit_display}} tests.", false)
	if err != nil || nothing != "Ze runs {{ze:tests.unit_display}} tests." {
		t.Errorf("a build with no snapshot leaves the token alone: %q %v", nothing, err)
	}
}

// TestPageMetadataIsRefusedRatherThanGuessed covers the two front matter
// fields a source can get wrong, where guessing publishes the wrong page.
func TestPageMetadataIsRefusedRatherThanGuessed(t *testing.T) {
	if _, err := pageCategory(sitePage{}, map[string]string{"category": "networking"}); err == nil {
		t.Error("a category the site has no color for must be refused")
	}
	category, err := pageCategory(sitePage{Category: categorySecure}, map[string]string{"category": categoryRouting})
	if err != nil || category != categorySecure {
		t.Errorf("the registry's category wins over the source's: %q %v", category, err)
	}
	if _, err := tableColumnsEnabled(map[string]string{tableColumnsKey: "nope"}); err == nil {
		t.Error("a flag value the vocabulary does not name must be refused, not read as false")
	}
	off, err := tableColumnsEnabled(map[string]string{tableColumnsKey: "off"})
	if err != nil || off {
		t.Errorf("`off` turns the flag off: %v %v", off, err)
	}
	fallback, err := tableColumnsEnabled(map[string]string{})
	if err != nil || !fallback {
		t.Errorf("a source that states nothing keeps the column controls: %v %v", fallback, err)
	}
}

// VALIDATES: internal source-anchor comments are stripped from published docs
// while build directives (terminal-demo, table-columns, site-block) survive.
func TestStripSourceCommentsPreservesDirectives(t *testing.T) {
	input := "Intro line.\n<!-- source: internal/foo.go -- bar -->\n<!-- terminal-demo: bgp -->\n<!-- table-columns: off -->\nBody.\n"
	got := stripSourceComments(input)
	if strings.Contains(got, "internal/foo.go") {
		t.Errorf("source comment leaked into output: %q", got)
	}
	for _, keep := range []string{"<!-- terminal-demo: bgp -->", "<!-- table-columns: off -->", "Intro line.", "Body."} {
		if !strings.Contains(got, keep) {
			t.Errorf("directive or prose lost from output: missing %q in %q", keep, got)
		}
	}
}
