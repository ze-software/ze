// Design: third_party/unkernel/README.md -- the nightly site's pages wear the Ze website's design
// Related: nightly_publish_test.go -- the Ze and router lab publication steps
// Related: nightly_carry_test.go -- the carry-forward and the site index

package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	nightlyClassAttribute = regexp.MustCompile(`class="([^"]*)"`)
	nightlyPageStyle      = regexp.MustCompile(`(?s)<style>(.*?)</style>`)
	nightlyThemeIcon      = regexp.MustCompile(`<svg class="theme-icon-[a-z]+"[^\n]*</svg>`)
	// What site.js's applyTheme and initThemeToggle declare, which the nightly
	// pages' toggle script copies: the storage key, the button's two labels
	// and the theme-color value of each theme.
	siteThemeStorageKey = regexp.MustCompile(`var THEME_STORAGE_KEY = "([^"]+)";`)
	siteThemeLabels     = regexp.MustCompile(`var label = dark \? "([^"]+)" : "([^"]+)";`)
	siteThemeColors     = regexp.MustCompile(`theme === "dark" \? "(#[0-9a-fA-F]+)" : "(#[0-9a-fA-F]+)"`)
)

// siteScriptClass is the class site.js puts on the root element before
// anything else, which the website's stylesheet reads before it shows the
// theme toggle.
const siteScriptClass = `document.documentElement.classList.add("js");`

// nightlyThemeScript answers what the nightly pages' toggle script must carry
// for it to behave as site.js's theme toggle: the script class, the storage
// key it saves the choice under, the two labels and the theme colors, and the
// dark theme color the page's head starts with, each
// read from site.js, so a change there turns this check red until the copy in
// nightly.py follows.
func nightlyThemeScript(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(nightlyRoot(t), "website", "assets", "js", "site.js"))
	if err != nil {
		t.Fatalf("read the website's script: %v", err)
	}
	script := string(data)
	if !strings.Contains(script, siteScriptClass) {
		t.Fatalf("site.js no longer runs %s, which the nightly pages' toggle script copies", siteScriptClass)
	}
	key := siteThemeStorageKey.FindStringSubmatch(script)
	labels := siteThemeLabels.FindStringSubmatch(script)
	colors := siteThemeColors.FindStringSubmatch(script)
	if key == nil || labels == nil || colors == nil {
		t.Fatal("site.js no longer declares its theme storage key, toggle labels and theme colors in the form " +
			"this test reads; update siteThemeStorageKey, siteThemeLabels and siteThemeColors to its new form")
	}
	return []string{
		`root.classList.add("js")`,
		`localStorage.setItem("` + key[1] + `"`,
		`"` + labels[1] + `":"` + labels[2] + `"`,
		`dark?"` + colors[1] + `":"` + colors[2] + `"`,
		// The head's theme-color, which a reader without script keeps: the
		// page opens dark, so it is the dark theme's.
		`<meta name="theme-color" content="` + colors[1] + `">`,
	}
}

// nightlyWebsiteCSS answers every stylesheet source of the website, which the
// site build bundles into assets/site.css.
func nightlyWebsiteCSS(t *testing.T) string {
	t.Helper()
	sources, err := filepath.Glob(filepath.Join(nightlyRoot(t), "website", "assets", "css", "*.css"))
	if err != nil {
		t.Fatalf("read the website's stylesheets: %v", err)
	}
	if len(sources) == 0 {
		t.Fatal("found no website stylesheet under website/assets/css")
	}
	var css strings.Builder
	for _, source := range sources {
		data, err := os.ReadFile(source) //nolint:gosec // the checkout's own stylesheet
		if err != nil {
			t.Fatal(err)
		}
		css.Write(data)
	}
	return css.String()
}

// nightlyCheckWebsiteDesign checks that one page nightly.py wrote wears the
// website's design as the website declares it: the stylesheet and fonts at the
// address the website's pages link them, the logo the header brand shows, the
// mascot the homepage shows, the theme bootstrap every website page runs, the
// icons of its theme toggle and what the toggle's script does in site.js (the
// script class, the storage key, the labels and the theme colors, the only
// colors the page's script names). Every class the page uses is the website's,
// or one of the page's own nightly- classes its inline style defines, and
// that style names no color of its own, only the website's tokens.
func nightlyCheckWebsiteDesign(t *testing.T, name, page string) {
	t.Helper()
	icons := nightlyThemeIcon.FindAllString(navThemeToggle, -1)
	if len(icons) != 2 {
		t.Fatalf("navThemeToggle holds %d theme icons, want the moon and the sun", len(icons))
	}
	declared := append([]string{
		`href="` + siteBase + `assets/site.css"`,
		`href="` + siteBase + fontStylesheet + `"`,
		`src="` + siteBase + `assets/ze.svg"`,
		`src="` + siteBase + `assets/zeledon.svg"`,
		strings.TrimSpace(themeBootstrap),
		`data-theme-toggle`,
		`<header class="site-header">`, `<footer>`,
	}, icons...)
	declared = append(declared, nightlyThemeScript(t)...)
	for _, want := range declared {
		if !strings.Contains(page, want) {
			t.Errorf("%s lacks %q, which the website declares", name, want)
		}
	}
	for _, asset := range []string{"ze.svg", "zeledon.svg"} {
		if _, err := os.Stat(filepath.Join(nightlyRoot(t), "website", "assets", asset)); err != nil {
			t.Errorf("%s links the website's assets/%s, which the website no longer carries: %v", name, asset, err)
		}
	}
	style := nightlyPageStyle.FindStringSubmatch(page)
	if style == nil {
		t.Fatalf("%s carries no inline style for its own layout", name)
	}
	if strings.Contains(style[1], "#") {
		t.Errorf("%s's inline style names a color of its own instead of a website token:\n%s", name, style[1])
	}
	website := nightlyWebsiteCSS(t)
	for _, attribute := range nightlyClassAttribute.FindAllStringSubmatch(page, -1) {
		for class := range strings.FieldsSeq(attribute[1]) {
			defined := website
			if strings.HasPrefix(class, "nightly-") {
				defined = style[1]
			}
			if !strings.Contains(defined, "."+class) {
				t.Errorf("%s uses the class %s, which neither the website's stylesheets nor its own style define", name, class)
			}
		}
	}
}

// VALIDATES: the site index page wears the website's design and offers direct
// plain links to both Linux architecture archives plus the Ze verify/install section.
// PREVENTS: a nightly page drawn in a second design that drifts from the
// website, or one that names a website address, class or theme contract the
// website no longer declares.
func TestNightlyPagesWearTheWebsite(t *testing.T) {
	site := t.TempDir()
	data, err := json.Marshal(map[string]any{"project": "ze", "version": "nightly-26.51.30",
		"commit": strings.Repeat("1", 40), "build-date": "2026-12-16T01:02:03Z", "files": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	nightlyWrite(t, filepath.Join(site, "ze", nightlyBuildJSON), data)
	if output, err := nightlyRun(t, nil, "index", site); err != nil {
		t.Fatalf("index: %v\n%s", err, output)
	}
	page, err := os.ReadFile(filepath.Join(site, nightlyIndexHTML)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	nightlyCheckWebsiteDesign(t, "index.html", string(page))
	for _, want := range []string{
		`<a class="button primary" href="ze/ze-linux-amd64.tar.gz" download>Download ze-linux-amd64.tar.gz</a>`,
		`<a class="button primary" href="ze/ze-linux-arm64.tar.gz" download>Download ze-linux-arm64.tar.gz</a>`,
		`href="ze/#verify-and-install"`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
}

// VALIDATES: the nightly site index displays both Linux architecture downloads
// directly with their sizes and checksums, shows a day-based display version for
// router-lab instead of a raw 64-digit hex digest, renders 10-character short
// commit links to the full 40-character GitHub commit, and keeps table columns
// unwrapped with un-underlined buttons.
// PREVENTS: a landing page hiding architecture downloads behind a single link,
// wrapping router-lab or commit cells, or showing an unreadable 64-digit hex
// string as router-lab's version.
func TestNightlyIndexDisplaysDownloadsShortCommitsAndLabDayVersion(t *testing.T) {
	site := t.TempDir()
	commit := "6d3b23db3aabe5c07016bc9d0c6f79f12c1b00f3"
	shortCommit := commit[:10]
	amd64Sum := strings.Repeat("a", 64)
	arm64Sum := strings.Repeat("b", 64)
	zeBuild, err := json.Marshal(map[string]any{
		"project":    "ze",
		"version":    "nightly-26.51.40",
		"commit":     commit,
		"build-date": "2026-12-17T10:55:35Z",
		"files": []map[string]any{
			{"name": "ze-linux-amd64.tar.gz", "bytes": 86_964_366, "sha256": amd64Sum},
			{"name": "ze-linux-arm64.tar.gz", "bytes": 79_719_291, "sha256": arm64Sum},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	labBuild, err := json.Marshal(map[string]any{
		"project":    "router-lab",
		"version":    nightlyIdentity,
		"commit":     commit,
		"build-date": "2026-12-17T11:15:28Z",
		"files":      []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	nightlyWrite(t, filepath.Join(site, "ze", nightlyBuildJSON), zeBuild)
	nightlyWrite(t, filepath.Join(site, "router-lab", nightlyBuildJSON), labBuild)
	if output, err := nightlyRun(t, nil, "index", site); err != nil {
		t.Fatalf("index: %v\n%s", err, output)
	}
	raw, err := os.ReadFile(filepath.Join(site, nightlyIndexHTML)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	nightlyCheckWebsiteDesign(t, "index.html", page)
	for _, want := range []string{
		`<h2>Projects</h2>`,
		`<a class="button primary" href="ze/ze-linux-amd64.tar.gz" download>Download ze-linux-amd64.tar.gz</a>`,
		`<a class="button primary" href="ze/ze-linux-arm64.tar.gz" download>Download ze-linux-arm64.tar.gz</a>`,
		`86.97 MB (86,964,366 bytes)`,
		`79.72 MB (79,719,291 bytes)`,
		`<code class="nightly-hash">` + amd64Sum + `</code>`,
		`<code class="nightly-hash">` + arm64Sum + `</code>`,
		`<td class="nightly-nowrap"><a href="router-lab/">router-lab</a></td>`,
		`<td class="nightly-nowrap"><code title="Lab build identity: ` + nightlyIdentity + `">nightly-26.51.4</code></td>`,
		`<a href="https://github.com/ze-software/ze/commit/` + commit + `" title="` + commit + `"><code>` + shortCommit + `</code></a>`,
		`.nightly-page a.button { text-decoration: none; }`,
		`.nightly-nowrap { white-space: nowrap; }`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	for _, never := range []string{
		`<code>` + nightlyIdentity + `</code>`,
		`<code>` + commit + `</code>`,
	} {
		if strings.Contains(page, never) {
			t.Errorf("index.html displays raw full hex %q instead of the readable form", never)
		}
	}
}
