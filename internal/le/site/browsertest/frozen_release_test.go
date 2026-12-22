// Design: docs/contributing/gh-pages.md -- Documentation URLs.
// Related: fill_test.go holds the fixture site and the snapshot this test reuses.
package browsertest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// VALIDATES: a page of a numbered release keeps the figures printed on it, and
// the shared menu's documentation links lead into that release. The menu's own
// figure and its links to unversioned pages follow the latest site. A page of
// the development documentation is filled and linked as before.
// PREVENTS: a frozen release page showing figures measured after it was
// published, or a menu that moves its reader to another version.
//
// Method: the page asks for the body's figures before it asks for the menu, and
// both wait on one fetch of the snapshot. Once the menu shows the snapshot's
// value, a body that was going to be filled has been filled.
func TestAReleasePageKeepsItsOwnVersion(t *testing.T) {
	chrome := findChrome(t)
	dir := t.TempDir()
	writeFixtureSite(t, dir)
	latest := snapshot{commands: "512", proven: "3,001", percent: "71.2"}
	menu := strings.Replace(fixtureHeader, "</nav>", `<a id="menu-guides" href="__ZE_SITE_ROOT__release/master/guides/">Guides</a>
        <a id="menu-blog" href="__ZE_SITE_ROOT__blog/">Blog</a>
    </nav>`, 1)
	page := func(version string) []byte {
		return []byte(strings.Replace(fixturePage("../../../"), `id="site-header-mount"`,
			`id="site-header-mount" data-doc-version="`+version+`"`, 1))
	}
	for name, content := range map[string][]byte{
		"assets/header.html":                 []byte(menu),
		strings.TrimPrefix(factsPath, "/"):   latest.json(t),
		"release/26.50.00/guides/index.html": page("release/26.50.00"),
		"release/master/guides/index.html":   page("release/master"),
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()

	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome))
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(t.Context(), options...)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()
	ctx, cancelTimeout := context.WithTimeout(browserCtx, 60*time.Second)
	defer cancelTimeout()

	for _, tc := range []struct {
		version string
		want    pageTexts
	}{
		{"release/26.50.00", pageTexts{Header: "512", BodyCommands: "fallback", BodyProven: "fallback", MeterWidth: "1%"}},
		{"release/master", pageTexts{Header: "512", BodyCommands: "512", BodyProven: "3,001", MeterWidth: "71.2%"}},
	} {
		t.Run(tc.version, func(t *testing.T) {
			if _, err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/"+tc.version+"/guides/")); err != nil {
				t.Fatal(err)
			}
			var got pageTexts
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				var err error
				got, err = chromedp.Run(ctx, chromedp.Evaluate[pageTexts](readTexts))
				if err != nil {
					t.Fatal(err)
				}
				if got.Header == latest.commands {
					break
				}
			}
			if got != tc.want {
				t.Errorf("the page shows %+v, want %+v", got, tc.want)
			}
			links, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](
				`["#menu-guides", "#menu-blog"].map(function (id) { var a = document.querySelector(id); return a ? a.href : "<missing>"; })`))
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{server.URL + "/" + tc.version + "/guides/", server.URL + "/blog/"}; !slices.Equal(links, want) {
				t.Errorf("the menu links to %v, want %v", links, want)
			}
		})
	}
}
