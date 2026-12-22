// Design: docs/contributing/gh-pages.md -- Documentation URLs.
package site

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// releaseFiles reads every file under a release directory, by its path there.
func releaseFiles(t *testing.T, directory string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(name)] = string(content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// VALIDATES: a full build and a producer run into an output that holds a
// numbered release prune and stamp the rest of the site, and leave every file
// of the release byte for byte as it was, adding and removing none.
// PREVENTS: a later build of the development documentation restamping a frozen
// page, deleting a file it would not publish today, or clearing the release.
func TestALaterBuildLeavesAReleaseByteIdentical(t *testing.T) {
	stubLiveInputs(t, `[{"path":"show test","short-help":"Show rows","mode":"read-only"}]`)
	body := "first text"
	stubProducers(t, Producer{Name: "guides", Render: func(paths Paths) ([]string, error) {
		writeFooterPage(t, paths.Output, "guides", body, time.Time{})
		return []string{"/guides/"}, nil
	}})
	root, output := siteFixture(t)
	stubBuildClock(t, producerRunPublished)
	if _, err := Build(t.Context(), BuildOptions{Repository: root, Output: output}); err != nil {
		t.Fatal(err)
	}

	const release = "release/26.50.00/"
	for name, content := range map[string]string{
		"guides/index.html": "<!doctype html><html><body><main>first text</main>\n" +
			footerHTML("../../../", producerRunPublished) + "\n</body></html>\n",
		"guides/index.md":         "# Guides\n\n[Docs](/docs/)\n",
		"guides/bare/index.html":  "<!doctype html><html><body>no footer</body></html>\n",
		"guides/img/tour.webm":    "a recording a build trims elsewhere",
		"data/producer-note.json": "{}\n",
	} {
		writeArtifactFile(t, output, release+name, content)
	}
	writeArtifactFile(t, output, "guides/stale/index.html", "an old address")
	frozen := filepath.Join(output, filepath.FromSlash(release))
	before := releaseFiles(t, frozen)
	unchanged := func(when string) {
		t.Helper()
		if after := releaseFiles(t, frozen); !maps.Equal(after, before) {
			t.Fatalf("%s changed the release:\n got %q\nwant %q", when, after, before)
		}
	}

	stubBuildClock(t, producerRunNow)
	body = "second text"
	if _, err := Build(t.Context(), BuildOptions{Repository: root, Output: output}); err != nil {
		t.Fatal(err)
	}
	unchanged("a full build")
	// The same build did prune and stamp what lies outside the release.
	if _, err := os.Lstat(filepath.Join(output, "guides", "stale")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the build pruned nothing: %v", err)
	}
	if page := readArtifact(t, output, "guides/index.html"); !strings.Contains(page, publishedDisplay(producerRunNow)) {
		t.Errorf("the build stamped nothing:\n%s", page)
	}

	body = "third text"
	if _, err := buildProducers(producerBuildOptions{Repository: root, Output: output, Producers: []string{"guides"}}); err != nil {
		t.Fatal(err)
	}
	unchanged("a producer run")
	if page := readArtifact(t, output, "guides/index.html"); !strings.Contains(page, body) {
		t.Errorf("the producer run wrote nothing:\n%s", page)
	}
}

// PREVENTS: moving project pages with the product or nesting master on a second build.
func TestVersionPublicRoutes(t *testing.T) {
	for _, path := range []string{
		"docs/", "guides/ipsec/index.md", "features/", "reference/", "compare/", "use-cases/",
		"architecture/", "developers/", "labs/", "demos/", "quality/", "performance/", "faq/",
		"contribute/developer-setup/", "contribute/documentation-testing/", "contribute/rfc-implementation-guide/", "contribute/testing/",
	} {
		want := "release/master/" + path
		for _, name := range []string{path, "master/" + path, want} {
			if got := versionPath(name); got != want {
				t.Errorf("versionPath(%q) = %q, want %q", name, got, want)
			}
		}
		if got := logicalRoute("/" + want); got != "/"+path {
			t.Errorf("logicalRoute(/%s) = %q", want, got)
		}
	}
	for _, path := range []string{
		"/", "/project/", "/blog/", "/talks/", "/policies/", "/search/", "/contribute/", "/contribute/testing-tools/",
		"/assets/site.css", "/data/nav.json", "/release/ze-release.asc", "/release/26.51.01/guides/ipsec/",
	} {
		if got := versionRoute(path); got != path {
			t.Errorf("moved %q to %q", path, got)
		}
	}
}

// PREVENTS: a producer review rewriting a released page or leaving the preview at /master/.
func TestVersionMigrationPreservesSnapshot(t *testing.T) {
	root := t.TempDir()
	const frozen = "/release/26.51.01/guides/ipsec/"
	const preview = "/master/guides/ipsec/"
	const published = "/release/master/guides/ipsec/"
	claims := []Claim{{Route: frozen}, {Route: preview}}
	for _, claim := range claims {
		writeFixtureFile(t, filepath.Join(root, claim.Route, "index.html"), `<a href="/docs/">Docs</a>`)
		writeFixtureFile(t, filepath.Join(root, claim.Route, "index.md"), "[Docs](/docs/)")
	}
	if err := migrateVersionedPages(root, claims, nil); err != nil {
		t.Fatal(err)
	}
	if claims[0].Route != frozen || claims[1].Route != published {
		t.Fatal(claims)
	}
	for name, want := range map[string]string{
		frozen + "index.html":    `<a href="/docs/">Docs</a>`,
		frozen + "index.md":      "[Docs](/docs/)",
		published + "index.html": `<a href="/release/master/docs/">Docs</a>`,
		published + "index.md":   "[Docs](/release/master/docs/)",
	} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, error %v", name, got, err)
		}
	}
}

// PREVENTS: rewriting example text and external URLs while moving real links across the version boundary.
func TestVersionPageLinks(t *testing.T) {
	const external = "https://example.org/guides/ipsec/"
	const code = siteBase + "docs/"
	const tail = `<pre><code>` + code + `</code></pre><a href="` + external + `">Other</a>`
	const literal = "\n`[Docs](/docs/)`\n```text\n" + code + "\n```\n[Other](" + external + ")"
	page := `<link rel="canonical" href="` + code + `"><a href="` + code + `?q=a#b">Docs</a><img src="../../assets/a.png">` + tail
	mirror := "[Docs](/docs/?q=a#b) [Peer](../peer/) ![Image](../../assets/a.png)" + literal
	html, md, err := versionPageLinks(page, mirror, "/guides/ipsec/")
	if err != nil {
		t.Fatal(err)
	}
	if html != `<link rel="canonical" href="`+siteBase+`release/master/docs/"><a href="../../docs/?q=a#b">Docs</a><img src="../../../../assets/a.png">`+tail {
		t.Errorf("published HTML = %q", html)
	}
	if md != "[Docs](/release/master/docs/?q=a#b) [Peer](../peer/) ![Image](../../../../assets/a.png)"+literal {
		t.Errorf("published Markdown = %q", md)
	}
}
