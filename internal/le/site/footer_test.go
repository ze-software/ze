// Design: website/AI.md -- the footer carries the page publication stamp
package site

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// authoredPage is one hand-authored page carrying the footer a build replaces.
// The indentation and the stale stamp are both deliberate: a real authored page
// carries the footer of whichever build last wrote it.
const authoredPage = `<!doctype html>
<html lang="en">
    <body>
        <main id="top"><h1>Lab</h1></main>
        <footer>
            <div class="footer-inner">
                <div class="footer-bottom">
                    <a href="../../license/">Ze is AGPLv3 open source.</a>
                </div>
            </div>
        </footer>
    </body>
</html>
`

// stubBuildClock makes a build publish at the given time and restores the wall
// clock when the test ends.
func stubBuildClock(t *testing.T, published time.Time) {
	t.Helper()
	previous := buildClock
	t.Cleanup(func() { buildClock = previous })
	buildClock = func() time.Time { return published }
}

// VALIDATES: the footer carries the license line and the publication stamp, and
// the stamp reads in UTC whatever zone the build machine keeps.
func TestFooterCarriesTheLicenseLineAndTheStamp(t *testing.T) {
	published := time.Date(2026, time.August, 17, 15, 32, 5, 0, time.FixedZone("BST", 3600))
	footer := footerHTML("../../", published)
	if !strings.Contains(footer, `<a href="../../license/">Ze is AGPLv3 open source.</a>`) {
		t.Fatalf("footer lost the license line: %s", footer)
	}
	if !strings.Contains(footer, `<span class="footer-published">Published 17 August 2026 14:32 UTC</span>`) {
		t.Fatalf("footer lost the publication stamp: %s", footer)
	}
}

// VALIDATES: every page names Thomas Mangin as the copyright holder, from the
// first year of Ze to the year the page was published, and links the legal
// notice that says who owns the code and runs the site.
func TestFooterNamesTheCopyrightHolderAndTheLegalNotice(t *testing.T) {
	published := time.Date(2027, time.January, 1, 0, 30, 0, 0, time.FixedZone("CET", 3600))
	footer := footerHTML("../../", published)
	if !strings.Contains(footer, `<span class="footer-copyright">© 2025-2026 Thomas Mangin.</span>`) {
		t.Fatalf("footer lost the copyright line, or read the year outside UTC: %s", footer)
	}
	if !strings.Contains(footer, `<a href="../../legal/">Legal notice</a>`) {
		t.Fatalf("footer lost the legal notice link: %s", footer)
	}
}

// VALIDATES: the root page links the license without a directory prefix, and a
// nested page climbs one level for each directory it sits under.
func TestPageRootClimbsOneLevelPerDirectory(t *testing.T) {
	for _, testCase := range []struct{ page, want string }{
		{"index.html", ""},
		{"labs/index.html", "../"},
		{"labs/appliance-install/index.html", "../../"},
		{"docs/guide/ipsec/index.html", "../../../"},
	} {
		if got := pageRoot(testCase.page); got != testCase.want {
			t.Errorf("pageRoot(%q) = %q, want %q", testCase.page, got, testCase.want)
		}
	}
}

// VALIDATES: a build replaces the whole footer of an already authored page and
// leaves every other byte of that page alone.
func TestPatchFooterStampsAnAlreadyAuthoredPage(t *testing.T) {
	published := time.Date(2026, time.August, 17, 14, 32, 5, 0, time.UTC)
	patched, found := patchFooter([]byte(authoredPage), "../../", published)
	if !found {
		t.Fatal("an authored footer was not found")
	}
	page := string(patched)
	if !strings.Contains(page, `<span class="footer-published">Published 17 August 2026 14:32 UTC</span>`) {
		t.Fatalf("page carries no stamp: %s", page)
	}
	if strings.Count(page, "<footer>") != 1 || strings.Count(page, "</footer>") != 1 {
		t.Fatalf("footer was duplicated rather than replaced: %s", page)
	}
	if !strings.Contains(page, `<main id="top"><h1>Lab</h1></main>`) {
		t.Fatalf("page body was rewritten: %s", page)
	}
}

// VALIDATES: a page with no footer is left exactly as it is, so a build cannot
// invent chrome for a page that carries none.
func TestPatchFooterLeavesAPageWithNoFooter(t *testing.T) {
	page := []byte("<html><body>no chrome</body></html>\n")
	patched, found := patchFooter(page, "", time.Now())
	if found {
		t.Fatal("a footer was reported on a page that carries none")
	}
	if !bytes.Equal(patched, page) {
		t.Fatalf("page was rewritten: %q", patched)
	}
}

// VALIDATES: a page this build did not otherwise change keeps the stamp it was
// published with, a page the build changed keeps its original publication time
// beside the new update timestamp, and a brand-new page carries only the new
// publication stamp.
// PREVENTS: a build that changes three pages rewriting every page on the site,
// or dropping the original publication date when a page is updated.
func TestCarryPublicationStampsKeepsTheStampOfAnUnchangedPage(t *testing.T) {
	previous := t.TempDir()
	next := t.TempDir()
	old := `<span class="footer-published">Published 17 August 2026 14:32 UTC</span>`
	fresh := `<span class="footer-published">Published 29 August 2026 09:00 UTC</span>`
	updated := `<span class="footer-published">Published 17 August 2026 14:32 UTC · Updated 29 August 2026 09:00 UTC</span>`
	write := func(root, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(previous, "quiet/index.html", "<p>same words</p>"+old)
	write(next, "quiet/index.html", "<p>same words</p>"+fresh)
	write(previous, "edited/index.html", "<p>old words</p>"+old)
	write(next, "edited/index.html", "<p>new words</p>"+fresh)
	write(next, "added/index.html", "<p>brand new</p>"+fresh)

	carried, err := carryPublicationStamps(previous, next)
	if err != nil {
		t.Fatal(err)
	}
	if carried != 1 {
		t.Fatalf("carried %d stamps, want 1", carried)
	}
	for _, testCase := range []struct{ page, want string }{
		{"quiet/index.html", old},
		{"edited/index.html", updated},
		{"added/index.html", fresh},
	} {
		content, readErr := os.ReadFile(filepath.Join(next, testCase.page))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !strings.Contains(string(content), testCase.want) {
			t.Errorf("%s carries the wrong stamp: %s", testCase.page, content)
		}
	}
}

// VALIDATES: updated pages carry both their original publication date/time and
// their update timestamp in the footer, unchanged rebuilds carry both verbatim,
// same-minute updates stay single, and blog articles anchor their original
// publication date on article:published_time metadata.
// PREVENTS: an updated page or blog post showing only the rebuild date under
// "Published", which misstates when it was first published.
func TestUpdatedPageFooterCarriesBothPublishedAndUpdated(t *testing.T) {
	articleMeta := `<meta property="article:published_time" content="2026-12-19" />`
	cases := []struct {
		name        string
		previous    string
		fresh       string
		wantStamp   string
		wantChanged bool
		wantCarried bool
	}{
		{
			name:        "first update of existing page",
			previous:    `<p>v1</p><span class="footer-published">Published 19 December 2026 14:46 UTC</span>`,
			fresh:       `<p>v2</p><span class="footer-published">Published 20 December 2026 02:45 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 14:46 UTC · Updated 20 December 2026 02:45 UTC</span>`,
			wantChanged: true,
			wantCarried: false,
		},
		{
			name:        "second update preserves original published time",
			previous:    `<p>v2</p><span class="footer-published">Published 19 December 2026 14:46 UTC · Updated 20 December 2026 01:59 UTC</span>`,
			fresh:       `<p>v3</p><span class="footer-published">Published 20 December 2026 02:45 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 14:46 UTC · Updated 20 December 2026 02:45 UTC</span>`,
			wantChanged: true,
			wantCarried: false,
		},
		{
			name:        "unchanged rebuild carries both timestamps",
			previous:    `<p>v2</p><span class="footer-published">Published 19 December 2026 14:46 UTC · Updated 20 December 2026 01:59 UTC</span>`,
			fresh:       `<p>v2</p><span class="footer-published">Published 20 December 2026 02:45 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 14:46 UTC · Updated 20 December 2026 01:59 UTC</span>`,
			wantChanged: true,
			wantCarried: true,
		},
		{
			name:        "same-minute update stays single stamp",
			previous:    `<p>v1</p><span class="footer-published">Published 19 December 2026 14:46 UTC</span>`,
			fresh:       `<p>v2</p><span class="footer-published">Published 19 December 2026 14:46 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 14:46 UTC</span>`,
			wantChanged: false,
			wantCarried: false,
		},
		{
			name:        "blog article preserves matching published time on update",
			previous:    articleMeta + `<p>v1</p><span class="footer-published">Published 19 December 2026 14:46 UTC</span>`,
			fresh:       articleMeta + `<p>v2</p><span class="footer-published">Published 20 December 2026 02:45 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 14:46 UTC · Updated 20 December 2026 02:45 UTC</span>`,
			wantChanged: true,
			wantCarried: false,
		},
		{
			name:        "blog article repairs mismatched published date on unchanged body",
			previous:    articleMeta + `<p>v1</p><span class="footer-published">Published 20 December 2026 01:59 UTC</span>`,
			fresh:       articleMeta + `<p>v1</p><span class="footer-published">Published 20 December 2026 02:45 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 · Updated 20 December 2026 01:59 UTC</span>`,
			wantChanged: true,
			wantCarried: false,
		},
		{
			name:        "blog article fresh build on later day keeps article date",
			previous:    "",
			fresh:       articleMeta + `<p>v1</p><span class="footer-published">Published 20 December 2026 02:45 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 · Updated 20 December 2026 02:45 UTC</span>`,
			wantChanged: true,
			wantCarried: false,
		},
		{
			name:        "blog article fresh build on same day keeps single timestamp",
			previous:    "",
			fresh:       articleMeta + `<p>v1</p><span class="footer-published">Published 19 December 2026 14:46 UTC</span>`,
			wantStamp:   `<span class="footer-published">Published 19 December 2026 14:46 UTC</span>`,
			wantChanged: false,
			wantCarried: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var prevBytes []byte
			if tc.previous != "" {
				prevBytes = []byte(tc.previous)
			}
			got, changed, carried := reconcileStamp(prevBytes, []byte(tc.fresh))
			if changed != tc.wantChanged {
				t.Fatalf("changed = %v, want %v (got=%q)", changed, tc.wantChanged, got)
			}
			if carried != tc.wantCarried {
				t.Fatalf("carried = %v, want %v", carried, tc.wantCarried)
			}
			result := tc.fresh
			if changed {
				result = string(got)
			}
			if !strings.Contains(result, tc.wantStamp) {
				t.Fatalf("stamp = %q, want %q", result, tc.wantStamp)
			}
		})
	}
}

// VALIDATES: a full build stamps the publication time into the footer of every
// published page, including a hand-authored page that carries no stamp of its
// own.
// PREVENTS: the state of 2026-08-29, where the native build staged authored
// pages verbatim and the published site lost the stamp on 409 pages, because
// the retired Python build was the only thing that had ever written one.
func TestBuildStampsEveryPublishedPage(t *testing.T) {
	stubLiveInputs(t, `[{"path":"show test","short-help":"Show rows","mode":"read-only"}]`)
	// The build stages global pages directly. A versioned lab needs a
	// producer, which deliberately leaves the footer unstamped too.
	const lab = "labs/appliance-install/index.html"
	stubProducers(t, Producer{Name: "labs", Render: func(paths Paths) ([]string, error) {
		page := readLiteralArtifact(t, paths.Source, lab)
		return []string{"/labs/appliance-install/"}, writePublishedPage(paths.Output, lab, page, "# Lab\n")
	}})
	stubBuildClock(t, time.Date(2026, time.August, 29, 11, 51, 0, 0, time.UTC))
	parent := t.TempDir()
	root := filepath.Join(parent, "main")
	source := filepath.Join(root, "website")
	writeFixtureFile(t, filepath.Join(source, filepath.FromSlash(lab)), authoredPage)
	writeFixtureFile(t, filepath.Join(source, "project", "example", "index.html"), authoredPage)
	if err := os.MkdirAll(filepath.Join(root, "ai"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSourceAssets(t, source)
	seedAssets := filepath.Join(parent, "gh-pages", "assets")
	if err := os.MkdirAll(seedAssets, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, asset := range []string{"site.css", "site.js"} {
		if err := os.WriteFile(filepath.Join(seedAssets, asset), []byte("\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, arguments := range [][]string{{"init"}, {"add", "."}} {
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", arguments, err, output)
		}
	}
	commitSiteFixture(t, root)
	report, err := Build(t.Context(), BuildOptions{Repository: root, Output: filepath.Join(parent, "artifact")})
	if err != nil {
		t.Fatal(err)
	}
	if report.Published != "29 August 2026 11:51 UTC" {
		t.Fatalf("build reported %q as its publication time", report.Published)
	}
	for _, tc := range []struct{ page, license string }{
		{"project/example/index.html", "../../license/"},
		{"release/master/labs/appliance-install/index.html", "../../../../license/"},
	} {
		page := readLiteralArtifact(t, filepath.Join(parent, "artifact"), tc.page)
		if !strings.Contains(page, `<span class="footer-published">Published 29 August 2026 11:51 UTC</span>`) {
			t.Fatalf("%s carries no stamp: %s", tc.page, page)
		}
		if !strings.Contains(page, `<a href="`+tc.license+`">Ze is AGPLv3 open source.</a>`) {
			t.Fatalf("%s lost its license line: %s", tc.page, page)
		}
	}
}

// VALIDATES: footerBlock answers the span `(?s)[ \t]*<footer>.*?</footer>`
// matched first, the pattern it replaced.
// METHOD: differential, over written-out shapes (indentation of spaces and
// tabs, a newline before the indentation, two footers, an opening tag with no
// close, a close before any opening) and every page under website/.
// PREVENTS: a stamp written over the wrong bytes of a published page.
func TestFooterBlockAnswersWhatTheFooterPatternMatched(t *testing.T) {
	pattern := regexp.MustCompile(`(?s)[ \t]*<footer>.*?</footer>`)
	pages := []string{
		"", "<footer></footer>", "x\n \t <footer>a</footer>\n<footer>b</footer>", "<footer>open",
		"</footer><footer>x", "a\t<footer>\n</footer>", "<footer><footer></footer></footer>", " \n <footer></footer>",
	}
	root := repositoryRoot(t)
	err := filepath.WalkDir(filepath.Join(root, "website"), func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".html") {
			return nil
		}
		content, readErr := os.ReadFile(name)
		if readErr != nil {
			return readErr
		}
		pages = append(pages, string(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range pages {
		want := pattern.FindStringIndex(page)
		start, end, found := footerBlock([]byte(page))
		if found != (want != nil) {
			t.Errorf("footerBlock(%.60q) found=%v, the pattern matched %v", page, found, want)
			continue
		}
		if found && (start != want[0] || end != want[1]) {
			t.Errorf("footerBlock(%.60q) = [%d,%d], the pattern matched %v", page, start, end, want)
		}
	}
}
