// Design: website/AI.md -- the site searches itself in the reader's browser
package site

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// searchArtifact is the artifact the index tests walk: one page mirror at the
// site root, two under it, the configuration reference that is indexed section
// by section instead, and one Markdown file under each directory the walk skips.
var searchArtifact = map[string]string{
	"index.md":                         "# Ze\n\nZe is a **network operating system**.\n",
	"docs/index.md":                    "# Documentation\n\nEvery guide, in one hub.\n",
	"guides/quickstart/index.md":       "# Quickstart\n\nPeer with a neighbor in ten minutes.\n",
	"reference/configuration/index.md": "# Configuration Reference\n\nThe whole YANG tree, dumped.\n",
	"assets/index.md":                  "# Assets\n\nA stylesheet is not a page.\n",
	"data/index.md":                    "# Data\n\nA data file is not a page.\n",
	"tmp/index.md":                     "# Scratch\n\nA build's own scratch is not a page.\n",
}

// searchConfigTree is the published configuration tree the index reads, with
// two top-level sections so the tie between them has a stated order.
const searchConfigTree = `{"bgp":{"kind":"container","description":"BGP speaker configuration.",` +
	`"children":[{"name":"neighbor","kind":"list[name]","description":"One peering session."}]},` +
	`"interface":{"kind":"container","description":"Interface configuration.","children":[]}}`

// searchPaths lays out an artifact carrying searchArtifact and the published
// configuration tree, with a source tree that states no sidebar.
func searchPaths(t *testing.T) Paths {
	t.Helper()
	output := t.TempDir()
	for name, content := range searchArtifact {
		writeArtifactFile(t, output, name, content)
	}
	writeArtifactFile(t, output, configTreeFile, searchConfigTree)
	return Paths{Repository: t.TempDir(), Source: t.TempDir(), Output: output}
}

// publishedSearchIndex answers the index one render wrote, decoded.
func publishedSearchIndex(t *testing.T, output string) []searchRecord {
	t.Helper()
	var records []searchRecord
	if err := json.Unmarshal([]byte(readArtifact(t, output, searchIndexFile)), &records); err != nil {
		t.Fatalf("the published index is not JSON: %v", err)
	}
	return records
}

// TestSearchIndexesVisibleMirrorText indexes a real HTML-derived mirror and
// reads the published JSON so prose is decoded once while code stays literal.
func TestSearchIndexesVisibleMirrorText(t *testing.T) {
	paths := searchPaths(t)
	const fragment = `<h1>A &lt;renderer&gt; &amp; &amp;lt;title&amp;gt;</h1>
<p>Prose &lt;renderer&gt; &amp; &amp;lt;prose&amp;gt;.</p>
<p>Inline <code>&amp;lt;inline&amp;gt; &amp;</code>.</p>
<pre><code>&amp;lt;fenced&amp;gt; &amp;
</code></pre>`
	mirror, err := htmlToMarkdown(fragment, "https://ze-software.net/project/literal-text/")
	if err != nil {
		t.Fatal(err)
	}
	writeArtifactFile(t, paths.Output, "project/literal-text/index.md", mirror)
	if _, err := renderSearch(paths); err != nil {
		t.Fatal(err)
	}
	const title = "A <renderer> & &lt;title&gt;"
	found := false
	var published searchRecord
	for _, record := range publishedSearchIndex(t, paths.Output) {
		if record.URL != "project/literal-text/" {
			continue
		}
		found = true
		published = record
		if record.Title != title || record.DisplayTitle != title {
			t.Errorf("search titles differ from visible Markdown: title=%q display=%q, want %q", record.Title, record.DisplayTitle, title)
		}
		for _, text := range []string{
			title,
			"Prose <renderer> & &lt;prose&gt;.",
			"Inline &lt;inline&gt; &.",
			"&lt;fenced&gt; &",
		} {
			if !strings.Contains(record.Text, text) {
				t.Errorf("search body lacks visible text %q: %q", text, record.Text)
			}
		}
	}
	if !found {
		t.Fatal("published search index omitted the literal-text mirror")
	}
	records, err := pageSearchRecords(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.URL == published.URL {
			if record != published {
				t.Errorf("published JSON changed its reader-text record: got %+v, want %+v", published, record)
			}
			return
		}
	}
	t.Fatal("search index serialization published a record absent from the page walk")
}

// TestSearchMirrorTextPreservesReaderBoundaries checks image labels, link text,
// inline punctuation and block separation without indexing hidden script text.
func TestSearchMirrorTextPreservesReaderBoundaries(t *testing.T) {
	for _, scenario := range []struct {
		name, markdown, text string
	}{
		{
			"image and link labels",
			`Before ![Diagram label](figure.webp) and [link label](guide/).`,
			`Before Diagram label and link label.`,
		},
		{
			"inline adjacency",
			`Run ` + "`show peer`" + `, then **inspect**.`,
			`Run show peer, then inspect.`,
		},
		{
			"block separation",
			"First paragraph.\n\nSecond paragraph.\n\n- One\n- Two\n\n| Field | Value |\n| --- | --- |\n| alpha | beta |\n",
			`First paragraph. Second paragraph. One Two Field Value alpha beta`,
		},
		{
			"script and style contents",
			`<p>Before<script>hidden script</script><style>hidden style</style>after.</p>`,
			`Beforeafter.`,
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			text, err := searchMirrorText(scenario.markdown)
			if err != nil {
				t.Fatal(err)
			}
			if text != scenario.text {
				t.Errorf("search text differs from the reader's text: got %q, want %q", text, scenario.text)
			}
		})
	}
}

// VALIDATES: AC-13 -- the index is built from the ARTIFACT this build wrote:
// one record for every published Markdown mirror, and nothing for a directory
// that publishes no page.
//
// The method seeds one mirror under each directory the walk must skip. A record
// for any of them would mean the index carries a file no reader can open, and
// an index carried forward from the previous build would carry records for
// pages this artifact does not hold at all.
func TestTheSearchIndexCarriesOneRecordForEveryPublishedMirror(t *testing.T) {
	paths := searchPaths(t)

	routes, err := renderSearch(paths)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(routes, []string{"/" + searchDirectory + "/"}) {
		t.Errorf("the search producer claimed %v, want the one page it writes", routes)
	}
	records := publishedSearchIndex(t, paths.Output)
	urls := make([]string, 0, len(records))
	for _, record := range records {
		urls = append(urls, record.URL)
	}
	// The search page is written BEFORE the walk, so it is in its own index.
	want := []string{
		"", "release/master/docs/", "release/master/guides/quickstart/",
		versionPath(configurationReferenceDirectory) + "/",
		versionPath(configurationReferenceDirectory) + "/#bgp",
		versionPath(configurationReferenceDirectory) + "/#interface",
		searchDirectory + "/",
	}
	if !slices.Equal(urls, want) {
		t.Fatalf("the index answers %v, want %v", urls, want)
	}
	for _, record := range records {
		if record.DisplayTitle != record.Title || record.DisplaySection != record.Section {
			t.Errorf("%s states two titles or two sections: %#v", record.URL, record)
		}
	}
	root := records[0]
	if root.Title != "Ze" || root.Section != "Home" {
		t.Errorf("the site root is indexed as %q under %q, want its heading under Home", root.Title, root.Section)
	}
	if !strings.Contains(root.Text, "network operating system") {
		t.Errorf("the site root's body is %q, want the words its mirror states", root.Text)
	}
	if strings.ContainsAny(root.Text, "#*") {
		t.Errorf("the site root's body is %q, want the words a reader types rather than the Markdown", root.Text)
	}
	if section := records[2].Section; section != "guides" {
		t.Errorf("guides/quickstart/ is indexed under %q, want its first path segment", section)
	}
}

// VALIDATES: AC-13 -- the configuration reference is indexed section by
// section, deep-linked to the hash the in-page explorer routes on.
//
// Its Markdown mirror is one dump of the whole YANG tree, well past the page
// cap, so one capped record buried every configuration term in it and a search
// for a section name found nothing.
func TestTheConfigurationReferenceIsIndexedSectionBySection(t *testing.T) {
	paths := searchPaths(t)
	if _, err := renderSearch(paths); err != nil {
		t.Fatal(err)
	}
	records := publishedSearchIndex(t, paths.Output)

	byURL := make(map[string]searchRecord, len(records))
	for _, record := range records {
		byURL[record.URL] = record
	}
	landing := byURL[versionPath(configurationReferenceDirectory)+"/"]
	if landing.Title != "Configuration Reference" {
		t.Errorf("the configuration landing record is titled %q", landing.Title)
	}
	if strings.Contains(landing.Text, "dumped") {
		t.Errorf("the landing record carries the mirror's own body: %q", landing.Text)
	}
	for _, name := range []string{"bgp", "interface"} {
		section := byURL[versionPath(configurationReferenceDirectory)+"/#"+name]
		if section.Title != name {
			t.Errorf("the %s section is titled %q", name, section.Title)
		}
		if !strings.Contains(landing.Text, name) {
			t.Errorf("the landing record does not name the %s section: %q", name, landing.Text)
		}
	}
	if body := byURL[versionPath(configurationReferenceDirectory)+"/#bgp"].Text; !strings.Contains(body, "neighbor <name>") {
		t.Errorf("the bgp section is indexed as %q, want the names its subtree states", body)
	}
}

// VALIDATES: AC-13 -- two records sharing one URL keep the order they were
// discovered in.
//
// No pair of published records shares a URL today: a page mirror is one for
// each directory and a configuration section is one for each name, so the
// artifact cannot produce the tie. That is exactly why the property needs a
// constructed case. sort.Slice is NOT stable, it is one word away from the sort
// this index uses, and nothing derived from the artifact would fail if somebody
// wrote it.
//
// The fixture is forty records because Go sorts twelve or fewer by insertion,
// which is stable by accident: a smaller case would pass against sort.Slice and
// prove nothing. Measured 2026-08-30 -- thirteen records is the smallest size
// at which the two sorts disagree.
func TestTwoSearchRecordsSharingAURLKeepTheDiscoveryOrder(t *testing.T) {
	const records, urls = 40, 4
	discovered := make([]searchRecord, 0, records)
	for position := range records {
		discovered = append(discovered, searchRecord{
			Title: "page " + strconv.Itoa(position),
			URL:   "section-" + strconv.Itoa(position%urls) + "/",
		})
	}
	want := slices.Clone(discovered)

	sortSearchRecords(discovered)

	slices.SortStableFunc(want, func(left, right searchRecord) int { return strings.Compare(left.URL, right.URL) })
	for position := range want {
		if discovered[position] != want[position] {
			t.Fatalf("record %d is %q at %s, want %q; the tie order the walk stated was discarded",
				position, discovered[position].Title, discovered[position].URL, want[position].Title)
		}
	}
}

// VALIDATES: AC-13 -- the index is published as one record per line, in
// ascending URL order.
//
// One record per line keeps a content change to the lines that changed. A
// minified single line would make every edit read as a full-file replacement,
// which is what the site's own diff would then show for a one-word fix.
func TestTheSearchIndexIsOnePublishedRecordPerLine(t *testing.T) {
	paths := searchPaths(t)
	if _, err := renderSearch(paths); err != nil {
		t.Fatal(err)
	}
	published := readArtifact(t, paths.Output, searchIndexFile)
	records := publishedSearchIndex(t, paths.Output)

	lines := strings.Split(strings.TrimSuffix(published, "\n"), "\n")
	if len(lines) != len(records)+2 {
		t.Fatalf("the index carries %d lines for %d records, want one record per line inside a bracket pair",
			len(lines), len(records))
	}
	for position := 1; position < len(records); position++ {
		if records[position-1].URL > records[position].URL {
			t.Errorf("record %d is at %s and record %d at %s; the index is ordered by URL",
				position-1, records[position-1].URL, position, records[position].URL)
		}
	}
	// A data file, not a page: the angle bracket a keyed list's head carries
	// must read as itself rather than as an escape a reader has to decode.
	if !strings.Contains(published, "neighbor <name>") {
		t.Error("the index does not carry the head a keyed list states")
	}
	if strings.Contains(published, `\u003c`) {
		t.Error("the index escapes HTML; it is a data file the page reads, not markup")
	}
}

// VALIDATES: stripMarkdown answers what its seven regexp passes answered.
// METHOD: differential. The passes it shortened are run here in their old
// order over written-out shapes (a mixed run of pipes, markup and whitespace,
// the vertical tab RE2's `\s` does not take, invalid UTF-8, a heading with no
// space, a link with no target) and over every Markdown page under docs/.
// PREVENTS: a search index whose words move because the stripper changed.
func TestStripMarkdownAnswersWhatItsRegexpPassesDid(t *testing.T) {
	markup := regexp.MustCompile("[*`_>]+")
	spaceRuns := regexp.MustCompile(`\s+`)
	previous := func(text string) string {
		text = searchComment.ReplaceAllString(text, " ")
		text = searchFence.ReplaceAllString(text, " ")
		text = searchLinkText.ReplaceAllString(text, "$1")
		text = searchHeadingMark.ReplaceAllString(text, "")
		text = strings.ReplaceAll(text, "|", " ")
		text = markup.ReplaceAllString(text, " ")
		text = spaceRuns.ReplaceAllString(text, " ")
		return strings.TrimSpace(text)
	}
	texts := []string{
		"", " ", "a", "| a | *b* |\n|---|", "x \v y", "a\xff_b", "#Title", "  ## T ##\n\ntext",
		"[a](b) ![c](d) [e]", "<!-- x -->y<!-- open", "```go\ncode\n```\ntext", "a\t\f\r\n b",
		"> quote **bold** `code` __u__", "日本 | 語",
	}
	root := repositoryRoot(t)
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".md") {
			return nil
		}
		content, readErr := os.ReadFile(name)
		if readErr != nil {
			return readErr
		}
		texts = append(texts, string(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := inParallel(len(texts), func(index int) error {
		text := texts[index]
		if got, want := stripMarkdown(text), previous(text); got != want {
			t.Errorf("stripMarkdown(%.60q) = %.60q, the passes answer %.60q", text, got, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
