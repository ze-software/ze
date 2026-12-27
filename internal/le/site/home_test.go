// Design: website/AI.md -- the homepage is authored copy around six data slots
package site

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	siteterminaldemo "github.com/ze-software/ze/internal/le/site/terminaldemo"
)

// The homepage needs the guide links and heading IDs. Keep those inputs
// small in its synthetic repository. Catalog tests read the full guides.
var homeGuideOutlines = map[string]string{
	"guides/appliance/":              "## Persistent storage",
	"guides/bfd/":                    "## Enabling BFD on a BGP peer",
	"guides/bgp-peering/":            "## Exchange SRv6 routes",
	"guides/cli/":                    "## Choose an output format",
	"guides/command-reference/":      "## show host\n\n## show host trend",
	"guides/ipsec/":                  "## Path MTU of a tunnel",
	"guides/monitoring/":             "## Prometheus Metrics",
	"guides/mrt-analysis/":           "## Daemon MRT Recording",
	"guides/operations/":             "## Crash Capture",
	"guides/plugins/":                "## Reporting a Setup Outcome",
	"guides/production-diagnostics/": "## Quick Reference\n\n## Support Archive",
	"guides/system-readiness/":       "## Runtime show health",
	"guides/ubuntu-build-install/":   "## 2. Build Ze",
	"guides/ze-install/":             "## Appliance ISO Install",
	"guides/configuration-model/":    "## Protocol Event Capture\n\n## PKI Certificate Store\n\n## Interface Configuration\n\n## Sysctl Configuration\n\n## DNS Name Servers\n\n## ExaBGP Migration",
}

// homeFixture provides stable structured data, controlled articles and weeks,
// and recorded hero media. Authored website copy is not a golden oracle.
func homeFixture(t *testing.T) Paths {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "website")
	// The fixture copies raw topic data; it needs no derived RFC artifacts.
	repository, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}

	copyFixture(t, filepath.Join("testdata", "published-audience.json"),
		filepath.Join(source, "data", audienceDataFile))
	copyFixture(t, filepath.Join("testdata", "published-features.json"),
		filepath.Join(source, "data", featuresDataFile))
	copyFeatureInputs(t, source, root, homeGuideOutlines)
	// The countdown to the first release reads its components from the source
	// and its history from the plan tree git holds.
	writeHomeReleaseFixture(t, root, source)
	// The ring draws the last full year, so the history reaches further back. The
	// commit is empty, and dated so by its author alone: the countdown reads the
	// plan tree and never sees it.
	releaseFixtureGit(t, root, "", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty",
		"--date=2025-01-02T10:00:00Z", "-m", "Before the last year")
	writeArtifactFile(t, source, "data/"+milestonesDataFile, `{"intro":"i","milestones":[]}`)
	for _, name := range []string{"front.html", "front.css", "front.js", "front.json", "use-cases.html", "use-cases.css"} {
		copyFixture(t, filepath.Join(repository, "website", drawnSource, name), filepath.Join(source, drawnSource, name))
	}
	// The scenario card names its areas from the checkout's own areas file.
	copyFixture(t, filepath.Join(repository, "website", "data", interopAreasFile),
		filepath.Join(source, "data", interopAreasFile))
	copyFixture(t, filepath.Join(repository, "website", "data", "topics.json"),
		filepath.Join(source, "data", "topics.json"))
	writeArtifactFile(t, source, homeBinaryMapFile, `{"tree":{"name":"Ze","parts":[{"name":"a.go","size":1600000}]}}`)
	writeArtifactFile(t, source, homeLeMapFile, `{"tree":{"name":"le","parts":[{"name":"a.go","size":2700000}]}}`)
	writeArtifactFile(t, source, blogSourceDirectory+"/reference-from-the-system.md", blogRenderingSource)
	writeArtifactFile(t, source, blogSourceDirectory+"/older.md",
		blogPostSource("Older article", "2026-08-04"))
	for _, week := range append(homeFixtureWeeks(), "2026-07-27") {
		intro := "Changes for " + week + "."
		if week == "2026-08-17" {
			intro = homeLongWeekIntro
		}
		writeArtifactFile(t, source, changesSourceDirectory+"/"+week+markdownExtension,
			strings.Replace(weekSource(week, "BGP, CLI"), "The intro.", intro, 1))
	}

	output := t.TempDir()
	writeHeroDemo(t, root, output)
	writeArtifactFile(t, output, factsFile, publishedFactsSnapshot)
	return Paths{Repository: root, Source: source, Output: output}
}

// changeHomeRunCard changes an authored input that the current homepage
// actually renders, preserving its other fields and the remaining choices.
func changeHomeRunCard(t *testing.T, paths Paths, change func(*audienceCard)) {
	t.Helper()
	var audience audienceData
	if err := readSourceJSON(paths.Source, audienceDataFile, &audience); err != nil {
		t.Fatal(err)
	}
	if len(audience.Run) == 0 {
		t.Fatal("the homepage fixture has no Run card to change")
	}
	change(&audience.Run[0])
	content, err := json.Marshal(audience)
	if err != nil {
		t.Fatal(err)
	}
	writeSourceData(t, paths, audienceDataFile, string(content))
}

// homeLongWeekIntro crosses the summary boundary before the eighteenth word.
// The expected clipped text is stated independently at the rendered consumer.
const homeLongWeekIntro = "One two three four five six seven eight nine ten eleven twelve " +
	"thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty."

// homeFixtureWeeks are the three weeks the controlled homepage must tease,
// excluding the fourth, older input.
func homeFixtureWeeks() []string {
	return []string{"2026-08-17", "2026-08-10", "2026-08-03"}
}

const fixtureHomeRFCReport = "release/master/quality/rfc-compliance/?rfc=rfc4271,rfc7606#rfc-list"

// publishedFactsSnapshot is data/site-facts.json as gh-pages 2fa8fa2ad
// published it, cut to the numbers the proof strip shows.
//
// These are rendering inputs, not claims about the checkout's current counts.
// Facts freshness is checked against re-derivation elsewhere. The expanded
// interoperability inventory is controlled rendering input for the current
// homepage, not a claim about what gh-pages 2fa8fa2ad published.
//
// The five proof-share keys are the exception: that build published two
// absolute counts and no share at all, so there is nothing to carry forward.
// The five are internally consistent with the published ones beside them: 1,609
// proven of 2,966 gated MUSTs over the 140 RFCs Ze implements, inside the 2,972
// that build gated across its 171 enrolled RFCs. not_walked_display is a
// fixture value: that build published no count of unwalked RFCs. So are the
// three keys of the share over what Ze builds, which no build had published
// then: 966 of the 2,966 not built leaves 2,000 built, and 1,609 of 2,000 is
// 80.5%.
const publishedFactsSnapshot = `{
  "cli_commands": 499,
  "plugin_registrations": 96,
  "repo": {"go_source_lines": 1567454, "go_source_lines_display": "1.57 million",
           "go_test_lines": 1839367, "go_test_lines_display": "1.84 million",
           "go_vendor_lines": 1999450, "go_vendor_lines_display": "2.00 million"},
  "features": {"categories": {"automate": 7, "observe": 9, "operate": 6, "platform": 6,
               "routing": 9, "secure": 6, "services": 9}},
  "interop": {"target_display": "13", "targets": 13, "scenarios": 399, "suite_count": 8,
    "protocols": {"bgp": 144, "ospfv2": 36, "ospfv3": 20, "isis": 14, "bfd": 5,
      "bmp": 4, "rpki": 3, "vrrp": 2, "dns": 2, "dhcpv4": 3, "dhcpv6": 2,
      "ldp": 3, "as112": 6, "gtsm": 1, "ipsec": 85, "l2tp": 13, "pppoe": 16,
      "radius": 12, "rsvpte": 10, "topology": 18, "other": 0}},
  "rfc": {"enrolled_display": "171", "gated_must_display": "2,972",
          "must_kept_display": "2,966", "implemented_display": "140",
          "inspected_display": "171", "not_walked_display": "31",
          "must_built_display": "2,000", "must_not_built_display": "966",
          "not_walked": 31,
          "report_url": "` + fixtureHomeRFCReport + `",
          "bars": {
            "ze-proven": {"display": "1,600", "built_width": 80, "all_width": 53.9447},
            "os-verified": {"display": "9", "built_width": 0.45, "all_width": 0.3034},
            "proof-pending": {"display": "200", "built_width": 10, "all_width": 6.7431},
            "os-gap": {"display": "99", "built_width": 4.95, "all_width": 3.3378},
            "exclusion-unchecked": {"display": "90", "built_width": 4.5, "all_width": 3.0344},
            "not-assessed": {"display": "2", "built_width": 0.1, "all_width": 0.0674},
            "not-built": {"display": "966", "built_width": 0, "all_width": 32.5691}},
          "proven_display": "1,609", "proven_percent": "54.2", "proven_built_percent": "80.5"},
  "tests": {"e2e_display": "1,700+", "fuzz_display": "78", "unit_display": "23,700+"}
}`

// writeHeroDemo lays down the recorded demonstration the homepage hero replays,
// under the id the page names. The media goes in the artifact tree, which is
// where a render writes it and where the catalog reads it.
func writeHeroDemo(t *testing.T, root, output string) {
	t.Helper()
	media := filepath.Join(output, "assets", "demos")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "demos", "terminal"), 0o755); err != nil {
		t.Fatal(err)
	}
	const cast = `{"version":2,"width":137,"height":36}` + "\n" +
		`[0.5,"o","ze> "]` + "\n" +
		`[12.5,"o","done\r\n"]` + "\n"
	writeDemoAsset(t, media, siteterminaldemo.HeroDemo+".cast", cast)
	writeDemoAsset(t, media, siteterminaldemo.HeroDemo+".txt", "ze> show bgp summary\nPeer 192.0.2.1 established\n")
	writeDemoAsset(t, media, "zefs-config.cast", cast)
	writeDemoAsset(t, media, "zefs-config.txt", "ze# show | compare\nze# commit now\nSession committed\n")
	writeDemoAsset(t, media, homeTourDemo+".webp", "fixture browser screenshot")
	writeDemoAsset(t, media, homeTourDemo+".txt", "Edit the hostname, review the diff and commit.\n")
	writeDemoJSON(t, filepath.Join(root, "demos", "terminal", "manifest.json"), map[string]any{
		"schema":       2,
		"renderer":     map[string]any{"name": "ze-demo", "version": "3", "image": "img", "platform": "linux/native"},
		"gallery-page": "guide/terminal-demonstrations.md",
		"demos": []any{map[string]any{
			"id": siteterminaldemo.HeroDemo, "title": "Live BGP dashboard", "description": "Operate BGP from the dashboard.",
			"page": "guide/quickstart.md", "anchor": "dashboard", "platform": "portable",
			"kind": "terminal", "engine": "ze-demo", "source": "tape", "validate": "check",
		}, map[string]any{
			"id": homeTourDemo, "title": "Web tour", "description": "Commit from the browser.",
			"page": "guide/quickstart.md", "anchor": "web-tour", "platform": "portable",
			"kind": "browser", "engine": "playwright", "source": "run.cjs", "validate": "check",
		}, map[string]any{
			"id": "zefs-config", "title": "Fixture SSH walkthrough", "description": "Commit over SSH.",
			"page": "guide/quickstart.md", "anchor": "fixture-ssh", "platform": "portable",
			"kind": "terminal", "engine": "ze-demo", "source": "tape", "validate": "check",
		}},
	})
	writeDemoJSON(t, filepath.Join(media, "manifest.json"), map[string]any{
		"schema":   2,
		"renderer": map[string]any{"name": "ze-demo", "version": "3", "image": "img", "platform": "linux/native"},
		"demos": map[string]any{siteterminaldemo.HeroDemo: map[string]any{
			"release": "26.35.41",
			"assets": map[string]any{
				"cast":       demoAssetRecord(t, media, siteterminaldemo.HeroDemo+".cast"),
				"transcript": demoAssetRecord(t, media, siteterminaldemo.HeroDemo+".txt"),
			},
		}, homeTourDemo: map[string]any{
			"release": "26.35.41",
			"assets": map[string]any{
				"poster":     demoAssetRecord(t, media, homeTourDemo+".webp"),
				"transcript": demoAssetRecord(t, media, homeTourDemo+".txt"),
			},
		}, "zefs-config": map[string]any{
			"release": "26.35.41",
			"assets": map[string]any{
				"cast":       demoAssetRecord(t, media, "zefs-config.cast"),
				"transcript": demoAssetRecord(t, media, "zefs-config.txt"),
			},
		}},
	})
}

// TestHomeManagementWalkthrough verifies that the homepage publishes the SSH
// recording and its transcript from verified media, separate from the dashboard.
func TestHomeManagementWalkthrough(t *testing.T) {
	paths := homeFixture(t)
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, homeDest)
	for _, want := range []string{
		`class="why-lead-copy"`,
		`class="why-demo"`,
		`data-cast-start="0:36"`,
		`aria-label="Fixture SSH walkthrough"`,
		`assets/demos/zefs-config.cast?v=`,
		`assets/demos/zefs-config.txt?v=`,
		`href="release/master/guides/quickstart/#fixture-ssh"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("homepage lacks management walkthrough wiring %s", want)
		}
	}
	if got := strings.Count(page, "data-terminal-demo-player"); got != 2 {
		t.Errorf("homepage has %d terminal players, want SSH walkthrough and dashboard", got)
	}
	if err := os.WriteFile(filepath.Join(paths.Output, "assets", "demos", "zefs-config.cast"), []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := renderHome(paths); err == nil {
		t.Error("homepage accepted a changed SSH recording with an invalid digest")
	}
}

// renderHomeFixture builds the homepage and answers the page and its mirror.
func renderHomeFixture(t *testing.T) (page, mirror string) {
	t.Helper()
	paths := homeFixture(t)
	routes, err := renderHome(paths)
	if err != nil {
		t.Fatalf("render the homepage: %v", err)
	}
	if len(routes) != 1 || routes[0] != homeRoute {
		t.Fatalf("the homepage claimed %v, want [%s]", routes, homeRoute)
	}
	return readArtifact(t, paths.Output, homeDest), readArtifact(t, paths.Output, pageMirrorFile)
}

// VALIDATES: the start card's build-time half. The build measures exactly the
// three terminal assets a first launch downloads and renders their bytes, the
// nightly base URL and the guest's mapped host name, and marks every row the
// page fills from the nightly descriptors, each reading "The size is being
// read" with no number: the rows the browser downloads before Linux boots, then
// the rows the guest downloads after, each group under its subtotal, then the
// total. The card names no Ze version and holds no version name: the guest
// prints the version in its startup log. A build without the terminal assets
// disables Start.
// TestRouterLabDownloadSizeFromNightly (browsertest) checks the page-load half:
// the rows, the subtotal, the total and the bar the ruling fixes.
// PREVENTS: a size the build cannot know, the image's, the SDK's or Ze's,
// written into the card, and the terminal size staying stale after its assets
// change.
func TestHomeRouterLabDownloadSize(t *testing.T) {
	paths := homeFixture(t)
	render := func() string {
		t.Helper()
		if _, err := renderHome(paths); err != nil {
			t.Fatal(err)
		}
		return readArtifact(t, paths.Output, homeDest)
	}
	missing := render()
	if !strings.Contains(missing, `data-lab-ready="false"`) || !strings.Contains(missing, "The router lab is unavailable in this build.") {
		t.Fatal("homepage offered a lab without its staged terminal assets")
	}
	if strings.Contains(missing, `class="router-lab-sizes"`) {
		t.Fatal("homepage showed a size breakdown without its staged terminal assets")
	}
	if strings.Contains(missing, `id="router-lab-ze"`) {
		t.Fatal("homepage start card names a Ze version; the guest prints it in the startup log")
	}
	stage := func(name string, size int64) {
		t.Helper()
		writeArtifactFile(t, paths.Output, name, "")
		if err := os.Truncate(filepath.Join(paths.Output, name), size); err != nil {
			t.Fatal(err)
		}
	}
	for name, size := range map[string]int64{
		"assets/vendor/xterm/xterm.mjs":     100_000,
		"assets/vendor/xterm/addon-fit.mjs": 5_000,
		"assets/vendor/xterm/xterm.css":     2_000,
		// Files the build must not count: the emulator files an older build
		// staged, its size record, and the terminal's licence.
		"assets/router-lab/unkernel.wasm":    1_500_000,
		"assets/router-lab/web.mjs":          100_000,
		"assets/router-lab/image-sizes.json": 200,
		"assets/vendor/xterm/LICENSE":        1_000,
	} {
		stage(name, size)
	}
	page := render()
	start := strings.Index(page, `<div class="router-lab-intro">`)
	end := strings.Index(page, `<div class="router-lab-console"`)
	if start < 0 || end < start {
		t.Fatal("homepage lost its router lab start card")
	}
	card := page[start:end]
	reading := `">` + routerLabSizeReading + `</dd>`
	for _, want := range []string{
		`data-lab-ready="true"`, `data-cpus="1" data-memory-mib="384"`, "1 vCPU · 384 MiB guest RAM",
		`data-nightly-base="` + nightlyBaseURL + `"`, `data-nightly-host="` + nightlyHostName + `"`,
		`data-terminal-bytes="107000"`, `<p id="router-lab-download">The download size is being read</p>`,
		`aria-label="Download, before Linux boots"`, `aria-label="Download, after Linux boots, and the total"`, `aria-label="Included in the VM image"`, "<h3>Inside the guest, unpacked</h3>",
		`<div class="router-lab-download-bar" aria-hidden="true">`,
		`<span class="router-lab-size-kernel"></span>`, `<span class="router-lab-size-filesystem"></span>`,
		`<span class="router-lab-size-browser"></span>`, `<span class="router-lab-size-ze"></span>`,
		`<span class="router-lab-size-configs"></span>`,
		`VM image subtotal</dt><dd data-router-lab-size="image` + reading,
		`Kernel + Wasm wrapper</dt><dd data-router-lab-size="kernel` + reading,
		`Guest filesystem (gzip)</dt><dd data-router-lab-size="filesystem` + reading,
		`Browser SDK + terminal</dt><dd data-router-lab-size="browser` + reading,
		`Ze arm64 archive</dt><dd data-router-lab-size="ze-archive` + reading,
		`Lab configurations archive</dt><dd data-router-lab-size="configs-archive` + reading,
		`Ze binary</dt><dd data-router-lab-size="ze-binary` + reading,
		`Base tools (BusyBox, strace, free, top)</dt><dd data-router-lab-size="base` + reading,
		`Ze configurations</dt><dd data-router-lab-size="configs` + reading,
		`Before boot, by your browser</dt><dd data-router-lab-size="before-boot` + reading,
		`aria-label="Downloaded by your browser before Linux boots"`,
		`After boot, by the guest</dt><dd data-router-lab-size="after-boot` + reading,
		`aria-label="Downloaded by the guest after Linux boots"`,
		`Total</dt><dd data-router-lab-size="total` + reading,
	} {
		if !strings.Contains(card, want) {
			t.Errorf("homepage start card missing %q", want)
		}
	}
	// What the browser downloads before Linux boots (the VM image and the
	// browser assets) comes first, then what the guest downloads after it
	// boots (Ze and its configurations), then the total.
	order := []string{"before-boot", "image", "kernel", "filesystem", "browser", "after-boot", "ze-archive", "configs-archive", "total"}
	last := -1
	for _, part := range order {
		at := strings.Index(card, `data-router-lab-size="`+part+`"`)
		if at <= last {
			t.Errorf("start card row %s is missing or out of order; want the rows in the order %v", part, order)
		}
		last = at
	}
	// The build knows no size of the image, the SDK or Ze, and no Ze version:
	// no figure, no bar proportion, no image digest and no version of its own.
	// The card names no Ze version at all, not even a line the page fills:
	// the guest prints the version of the Ze it runs in its startup log.
	for _, never := range []string{" MB", " kB", " B<", "grid-template-columns", "data-image-sha256", "?v=", `id="router-lab-ze"`} {
		if strings.Contains(card, never) {
			t.Errorf("homepage start card carries %q, a size or version the build cannot know", never)
		}
	}
	// A Ze version name, old or new form; the card's nightly base attributes
	// (data-nightly-base, data-nightly-host) are not one.
	if version := regexp.MustCompile(`(preview-[0-9a-f]{12}|nightly-\d\d\.\d\d\.\d\d)`).FindString(card); version != "" {
		t.Errorf("homepage start card carries the Ze version %q, which the build cannot know", version)
	}
	stage("assets/vendor/xterm/xterm.css", 3_000)
	if !strings.Contains(render(), `data-terminal-bytes="108000"`) {
		t.Fatal("homepage kept the old terminal size after a staged terminal asset changed")
	}
}

// VALIDATES: the homepage wires its generated week links into HTML and
// Markdown. Articles remain available through the blog's actual renderer;
// removing the homepage's news band does not remove their links or escaping.
func TestTheHomepageLinksItsGeneratedNews(t *testing.T) {
	paths := homeFixture(t)
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	page, mirror := readArtifact(t, paths.Output, homeDest), readArtifact(t, paths.Output, pageMirrorFile)
	body, err := extractMain(page)
	if err != nil {
		t.Fatal(err)
	}
	targets := linkTargets(body)
	for _, route := range []string{
		"project/changes/2026-08-17/",
		"project/changes/2026-08-10/",
		"project/changes/2026-08-03/",
	} {
		if !slices.Contains(targets, route) {
			t.Errorf("the homepage does not link %s", route)
		}
		if !strings.Contains(mirror, "]("+siteBase+route+")") {
			t.Errorf("the homepage mirror does not preserve the absolute link for %s", route)
		}
	}
	for _, route := range []string{"blog/older/", "project/changes/2026-07-27/"} {
		if slices.Contains(targets, route) {
			t.Errorf("the homepage selected an older input %s", route)
		}
	}
	if strings.Contains(body, "<renderer>") {
		t.Error("the authored article title became homepage markup")
	}
	if _, err := renderBlog(paths); err != nil {
		t.Fatal(err)
	}
	blog := readArtifact(t, paths.Output, blogIndexDest)
	blogMirror := readArtifact(t, paths.Output, blogDirectory+"/"+pageMirrorFile)
	if !slices.Contains(linkTargets(blog), "reference-from-the-system/") {
		t.Error("the blog index lost the article removed from the homepage's news band")
	}
	if !strings.Contains(blogMirror, "](reference-from-the-system/index.md)") {
		t.Error("the blog index mirror lost the article's Markdown destination")
	}
	if strings.Contains(blog, "<renderer>") {
		t.Error("the authored article title became blog markup")
	}
}

// demoAssetURLPattern matches the version query one demo asset URL carries. The
// value is the first ten characters of the recording's digest, so it moves with
// the recording rather than with the page.
var demoAssetURLPattern = regexp.MustCompile(`(assets/demos/[a-z0-9-]+\.(?:cast|txt))\?v=[0-9a-f]+`)

// linkTargets answers every address one fragment links, in document order, with
// the demo recordings' digests normalised away.
func linkTargets(fragment string) []string {
	var targets []string
	tokenizer := xhtml.NewTokenizer(strings.NewReader(fragment))
	for {
		// Projects hrefs from opening anchors; other tokens cannot contribute link targets.
		//exhaustive:ignore
		switch tokenizer.Next() {
		case xhtml.ErrorToken:
			return targets
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, hasAttributes := tokenizer.TagName()
			if string(name) != "a" {
				continue
			}
			for hasAttributes {
				var key, value []byte
				key, value, hasAttributes = tokenizer.TagAttr()
				if string(key) == "href" {
					targets = append(targets, demoAssetURLPattern.ReplaceAllString(string(value), "$1"))
				}
			}
		case xhtml.TextToken, xhtml.EndTagToken, xhtml.CommentToken, xhtml.DoctypeToken:
			// A link is an opening tag and nothing else carries an href.
		}
	}
}

// firstMismatch answers the two strings cut to where they first differ, with
// enough after the cut to read the mismatch.
//
// It works on characters rather than on lines, because visibleText answers one
// long line: mirror_test.go's firstDifference would report "line 1" and print
// both whole pages.
func firstMismatch(got, want string) (string, string) {
	limit := min(len(got), len(want))
	for index := range limit {
		if got[index] != want[index] {
			start := max(index-60, 0)
			return got[start:min(index+80, len(got))], want[start:min(index+80, len(want))]
		}
	}
	return got[min(limit, len(got)):], want[min(limit, len(want)):]
}

// VALIDATES: the proof strip carries one span for each published number, each
// naming the fact it shows and carrying that fact's value, and the RFC card
// states each of its two shares with both populations it is drawn from.
//
// The attribute is what lets a reader check the number against the snapshot it
// came from, and visibleText cannot see an attribute, so this reads the markup.
// PREVENTS: the card publishing an absolute count with no denominator, which
// counts obligations JUDGED and is read as obligations MET (owner directive,
// 2026-09-01).
func TestTheHomepageProofStripCarriesItsStatSpans(t *testing.T) {
	page, _ := renderHomeFixture(t)
	spans := []string{
		markedFact("tests.unit_display", "23,700+"), markedFact("tests.e2e_display", "1,700+"),
		markedFact("tests.fuzz_display", "78"), markedFact("interop.target_display", "13"),
		markedFact("rfc.proven_display", "1,609"), markedFact("rfc.must_kept_display", "2,966"),
		markedFact("rfc.proven_percent", "54.2"), markedFact("rfc.implemented_display", "140"),
		markedFact("rfc.not_walked_display", "31"),
		// Both shares give the proven count and denominator, and the history
		// names the all-requirements percentage a second time.
		markedFact("rfc.proven_percent", "54.2"),
		markedFact("rfc.proven_display", "1,609"), markedFact("rfc.must_not_built_display", "966"),
		markedFact("rfc.proven_built_percent", "80.5"), markedFact("rfc.must_built_display", "2,000"),
	}
	// A built category has a count inside each bar and one legend entry.
	// The unbuilt category appears only in the second bar and its legend.
	for segment, count := range map[string]string{
		"ze-proven": "1,600", "os-verified": "9", "proof-pending": "200",
		"os-gap": "99", "exclusion-unchecked": "90", "not-assessed": "2", "not-built": "966",
	} {
		copies := 3
		if segment == "not-built" {
			copies = 2
		}
		for range copies {
			spans = append(spans, markedFact("rfc.bars."+segment+".display", count))
		}
	}

	for key, count := range map[string]string{
		"bgp": "144", "ospfv2": "36", "ospfv3": "20", "isis": "14", "bfd": "5", "bmp": "4",
		"rpki": "3", "vrrp": "2", "dns": "2", "dhcpv4": "3", "dhcpv6": "2", "ldp": "3",
		"as112": "6", "gtsm": "1", "ipsec": "85", "l2tp": "13", "pppoe": "16", "radius": "12",
		"rsvpte": "10", "topology": "18",
	} {
		spans = append(spans, markedFact("interop.protocols."+key, count))
	}
	// The scenario total appears in the card's large figure and its All
	// scenarios line. The suite count appears once, in the tile.
	for range 2 {
		spans = append(spans, markedFact("interop.scenarios", "399"))
	}
	// The suite count stands alone, and the caption of the requirement squares states the total beside the proof bar.
	spans = append(spans, markedFact("interop.suite_count", "8"), markedFact("rfc.must_kept_display", "2,966"))
	strip := sliceBetween(t, page, `<section id="proof"`, `<div class="interop-strip"`)
	wantCopies := make(map[string]int)
	for _, span := range spans {
		wantCopies[span]++
	}
	for span, want := range wantCopies {
		if got := strings.Count(strip, span); got != want {
			t.Errorf("the proof section carries %d copies of %s, want %d", got, span, want)
		}
	}
	if count := strings.Count(strip, `data-ze-stat=`); count != len(spans) {
		t.Errorf("the proof section carries %d stat spans, want %d", count, len(spans))
	}
	// The category buttons carry one marked count each, outside the strip.
	categories := strings.Count(page, `data-ze-stat="features.categories.`)
	if categories != len(legendCategories) {
		t.Errorf("the category buttons carry %d stat spans, want %d", categories, len(legendCategories))
	}
	// Three hero figures and two reference counts remain outside the proof section.
	const otherMetrics = 5
	if count := strings.Count(page, `data-ze-stat=`) - categories - len(spans); count != otherMetrics {
		t.Errorf("the homepage carries %d stat spans outside the proof strip and the category buttons, want three hero and two reference figures (%d)",
			count, otherMetrics)
	}
}

// VALIDATES: a fact the snapshot does not state stops the build by name, rather
// than publishing a blank where a number belongs.
func TestAFactTheSnapshotLostStopsTheHomepage(t *testing.T) {
	paths := homeFixture(t)
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(publishedFactsSnapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	rfc, ok := snapshot["rfc"].(map[string]any)
	if !ok {
		t.Fatal("the fixture has no RFC facts object")
	}
	delete(rfc, "proven_display")
	content, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	writeArtifactFile(t, paths.Output, factsFile, string(content))
	_, err = renderHome(paths)
	if err == nil {
		t.Fatal("a snapshot with no proven count published a homepage with a blank")
	}
	if !strings.Contains(err.Error(), "rfc.proven_display") {
		t.Errorf("the refusal says %q, which does not name the fact it is missing", err)
	}
}

// VALIDATES: the homepage trial choices keep the data file's own order.
//
// The order is the author's argument about what a reader should try first. A
// sort here would reorder it whenever a card's title changed.
func TestTheHomepageCardsKeepTheDataFilesOwnOrder(t *testing.T) {
	paths := homeFixture(t)
	page, _ := renderHomeFixture(t)
	var audience audienceData
	if err := readSourceJSON(paths.Source, audienceDataFile, &audience); err != nil {
		t.Fatal(err)
	}
	if len(audience.Run) != 4 {
		t.Fatalf("the audience file holds %d run cards, want 4", len(audience.Run))
	}
	previous := 0
	for _, card := range audience.Run {
		at := strings.Index(page, ">"+card.Title+"</h3>")
		if at < 0 {
			at = strings.Index(page, ">"+card.Title+"</a></h3>")
		}
		if at < 0 {
			t.Fatalf("the homepage shows no card titled %q", card.Title)
		}
		if at < previous {
			t.Errorf("the card %q is published before the one that precedes it in the data file", card.Title)
		}
		previous = at
	}
}

// VALIDATES: the feature category buttons follow the PAGE's own category order
// and each states the number of shipped and experimental cards it holds.
//
// A list derived from the data reorders its buttons whenever a card moves, and
// drops a category no card carries.
func TestTheFeatureCategoryLinksFollowThePagesOwnOrder(t *testing.T) {
	if got := categoryLabel(categoryPlatform); got != "Setup" {
		t.Errorf("the category display label is %q, want Setup", got)
	}
	paths := homeFixture(t)
	var features featureData
	if err := readSourceJSON(paths.Source, featuresDataFile, &features); err != nil {
		t.Fatal(err)
	}
	// The counts are derived from the cards once, by the snapshot's producer,
	// and the buttons show the snapshot's values: both halves are checked.
	derived := featureCategoryCounts(features)
	stated := map[string]int{"automate": 7, "observe": 9, "operate": 6, "platform": 6,
		"routing": 9, "secure": 6, "services": 9}
	if !maps.Equal(derived, stated) {
		t.Errorf("the snapshot counts the fixture's categories as %v, want %v", derived, stated)
	}
	snapshot, err := loadSiteFactSnapshot(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	links, err := featureCategoryLinks(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Operate (" + markedFact("features.categories.operate", "6") + ")",
		"Routing (" + markedFact("features.categories.routing", "9") + ")",
		"Services (" + markedFact("features.categories.services", "9") + ")",
		"Automate (" + markedFact("features.categories.automate", "7") + ")",
		"Observe (" + markedFact("features.categories.observe", "9") + ")",
		"Secure (" + markedFact("features.categories.secure", "6") + ")",
		"Setup (" + markedFact("features.categories.platform", "6") + ")",
	}
	previous := 0
	for _, label := range want {
		at := strings.Index(links, ">"+label+"</a>")
		if at < 0 {
			t.Fatalf("the features summary shows no %q button:\n%s", label, links)
		}
		if at < previous {
			t.Errorf("the %q button is out of the page's own category order", label)
		}
		previous = at
	}
	if got := strings.Count(links, "<a class="); got != len(legendCategories) {
		t.Errorf("the features summary shows %d buttons, want %d", got, len(legendCategories))
	}
	group := sliceBetween(t, homeFeatureOverview(features), `<article class="capability cat-platform">`, "</article>")
	for _, want := range []string{
		`<h3>Setup</h3>`,
		`href="features/#platform">View setup features →</a>`,
	} {
		if !strings.Contains(group, want) {
			t.Errorf("the category overview is missing %q", want)
		}
	}
}

// VALIDATES: the homepage's current update cards take the newest weeks and
// clip on a word boundary. The newest article remains first on the blog index,
// with its escaped title and authored index description.
func TestTheNewestArticleAndWeekReachTheirCurrentPages(t *testing.T) {
	paths := homeFixture(t)
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	page, mirror := readArtifact(t, paths.Output, homeDest), readArtifact(t, paths.Output, pageMirrorFile)
	const clipped = "One two three four five six seven eight nine ten eleven twelve " +
		"thirteen fourteen fifteen sixteen seventeen…"
	for _, want := range []string{
		`<p class="home-update-date">2026-08-17 – 2026-08-23 (1 week)</p>`,
		`<h3><a href="project/changes/2026-08-17/">` + clipped + `</a></h3>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the homepage's update cards do not carry %s", want)
		}
	}
	if strings.Contains(page, homeLongWeekIntro) {
		t.Error("the homepage published the unclipped weekly intro")
	}
	if !strings.Contains(mirror, clipped) {
		t.Error("the homepage mirror lost the clipped weekly summary")
	}
	if _, err := renderBlog(paths); err != nil {
		t.Fatal(err)
	}
	blog := readArtifact(t, paths.Output, blogIndexDest)
	for _, text := range []string{"A &lt;renderer&gt; &amp; its sources", "An index description, not the deck."} {
		if !strings.Contains(blog, text) {
			t.Errorf("the blog index lost %s", text)
		}
	}
	newer := strings.Index(blog, `href="reference-from-the-system/"`)
	older := strings.Index(blog, `href="older/"`)
	if newer < 0 {
		t.Fatal("the blog index lost its newest article")
	}
	if older < newer {
		t.Error("the blog index does not put its newest article before the older article")
	}
}

// VALIDATES: a summary is cut on a word boundary, in runes, and a summary that
// already fits is left alone.
func TestASummaryIsCutOnAWordBoundary(t *testing.T) {
	short := "One line that already fits."
	if got := clipSummary(short); got != short {
		t.Errorf("a short summary was changed: got %q", got)
	}
	if got := clipSummary("  spaced   out\n text "); got != "spaced out text" {
		t.Errorf("whitespace was not collapsed: got %q", got)
	}
	long := strings.Repeat("mesure ", 30)
	cut := clipSummary(long)
	if !strings.HasSuffix(cut, "…") {
		t.Errorf("a long summary was not marked as cut: %q", cut)
	}
	if runes := len([]rune(cut)); runes > homeSummaryRunes+1 {
		t.Errorf("a cut summary is %d runes long, want at most %d", runes, homeSummaryRunes+1)
	}
	if strings.Contains(strings.TrimSuffix(cut, "…"), "mesur\u00a0") {
		t.Errorf("the cut fell inside a word: %q", cut)
	}
	accented := strings.Repeat("é", homeSummaryRunes+20)
	if runes := len([]rune(clipSummary(accented))); runes > homeSummaryRunes+1 {
		t.Errorf("an accented summary was cut by bytes rather than by runes: %d runes", runes)
	}
}

// VALIDATES: a teaser shows one tag per category first, so a card states the
// breadth of a week rather than four shades of one subject.
func TestATeaserShowsOneTagPerCategoryFirst(t *testing.T) {
	topics := []changeTopic{
		{Key: "BGP", Label: "BGP", Category: categoryRouting},
		{Key: "Route Server", Label: "Route Server", Category: categoryRouting},
		{Key: "RPKI", Label: "RPKI", Category: categoryRouting},
		{Key: "CLI", Label: "CLI", Category: categoryOperate},
		{Key: "IPsec", Label: "IPsec", Category: categorySecure},
	}
	picked := pickHomeUpdateTopics(topics)
	if len(picked) != homeUpdateTags {
		t.Fatalf("a teaser shows %d tags, want %d", len(picked), homeUpdateTags)
	}
	if picked[0].Key != "BGP" || picked[1].Key != "CLI" || picked[2].Key != "IPsec" {
		t.Errorf("the first three tags are %q, %q, %q, want one per category",
			picked[0].Key, picked[1].Key, picked[2].Key)
	}
	if picked[3].Key != "Route Server" {
		t.Errorf("the fourth tag is %q, want the week's next tag in its own order", picked[3].Key)
	}
	if got := len(pickHomeUpdateTopics(topics[:1])); got != 1 {
		t.Errorf("a week with one tag shows %d, want 1", got)
	}
	if got := len(pickHomeUpdateTopics(nil)); got != 0 {
		t.Errorf("a week with no tag shows %d, want none", got)
	}
}

// VALIDATES: the newest week is the one open under the row of dates, and a week
// shows its points with the subject of each set apart.
func TestTheTeasersOpenOnTheNewestWeekAndShowItsPoints(t *testing.T) {
	weeks := []changeWeek{{Slug: "2026-08-17", Intro: "New."}, {Slug: "2026-08-10", Intro: "Old."}}
	points, err := homePoints("routing/BGP: a <rule> changed. | secure/VPN: it checks more: the name too.")
	if err != nil {
		t.Fatal(err)
	}
	weeks[0].homePoints = points
	newest, older, _ := strings.Cut(blogTeaserCards(weeks), "</article>")
	if !strings.Contains(newest, " checked>") || strings.Contains(older, " checked>") {
		t.Error("the newest week is not the only one open")
	}
	for _, want := range []string{
		`<li class="cat-routing"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="` + homePointIcons[categoryRouting] + `"/></svg>`,
		"<strong>BGP</strong> <small>Routing</small> <span>a &lt;rule&gt; changed.</span></li>",
		"<strong>VPN</strong> <small>Secure</small> <span>it checks more: the name too.</span></li>",
	} {
		if !strings.Contains(newest, want) {
			t.Errorf("the newest week does not show %s", want)
		}
	}
	for _, wrong := range []string{"routing/BGP: fine. | no subject", "BGP: no category", "unknown/BGP: no icon"} {
		if _, err := homePoints(wrong); err == nil {
			t.Errorf("the points %q are accepted", wrong)
		}
	}
	for _, category := range categoryFilterOrder {
		if homePointIcons[category] == "" {
			t.Errorf("the category %s has no icon", category)
		}
	}
}

// VALIDATES: the three teasers are the three newest weeks, numbered from one.
// These weeks cover BGP and CLI, so every card remains neutral while the chips
// retain each subject's own category.
func TestTheTeasersAreTheThreeNewestWeeks(t *testing.T) {
	page, _ := renderHomeFixture(t)
	cards := strings.Split(page, `<article class="card card-post home-update-card `)[1:]
	if len(cards) != homeTeasers {
		t.Fatalf("the homepage shows %d teasers, want %d", len(cards), homeTeasers)
	}
	for index, week := range homeFixtureWeeks() {
		card, _, _ := strings.Cut(cards[index], "</article>")
		if !strings.HasPrefix(card, `cat-meta">`) {
			t.Errorf("teaser %d is not neutral for its mixed topics", index+1)
		}
		if !strings.Contains(card, `<span class="home-update-number">0`+strconv.Itoa(index+1)+`</span>`) {
			t.Errorf("teaser %d is not numbered %02d", index+1, index+1)
		}
		end := []string{"2026-08-23", "2026-08-16", "2026-08-09"}[index]
		if !strings.Contains(card, week+" – "+end+" (1 week)") {
			t.Errorf("teaser %d does not name the week %s", index+1, week)
		}
		for _, subject := range []string{`cat-routing">BGP`, `cat-operate">CLI`} {
			if !strings.Contains(card, subject) {
				t.Errorf("teaser %d lost topic %s", index+1, subject)
			}
		}
	}
}

// VALIDATES: a homepage no page can be made from is refused by name, rather
// than published with a hole a reader meets before anything else on the site.
func TestAHomepageInputNoPageCanBeMadeFromIsRefused(t *testing.T) {
	for _, refusal := range []struct {
		what   string
		break_ func(t *testing.T, paths Paths)
		says   string
	}{
		{"an audience file with no run path", func(t *testing.T, paths Paths) {
			writeFixtureFile(t, filepath.Join(paths.Source, "data", audienceDataFile),
				`{"run":[],"who":[{"title":"T","body":"B"}]}`)
		}, "states no run path"},
		{"a card with no body", func(t *testing.T, paths Paths) {
			writeFixtureFile(t, filepath.Join(paths.Source, "data", audienceDataFile),
				`{"run":[{"title":"Run it","body":""}],"who":[{"title":"T","body":"B"}]}`)
		}, "states no body"},
		{"a card whose link has no label", func(t *testing.T, paths Paths) {
			writeFixtureFile(t, filepath.Join(paths.Source, "data", audienceDataFile),
				`{"run":[{"title":"Run it","body":"B","link":{"href":"labs/"}}],
				  "who":[{"title":"T","body":"B"}]}`)
		}, "no label"},
		{"a run card with no title", func(t *testing.T, paths Paths) {
			changeHomeRunCard(t, paths, func(card *audienceCard) { card.Title = "" })
		}, "states no title"},
		{"a hero recording the manifest does not name", func(t *testing.T, paths Paths) {
			writeDemoJSON(t, filepath.Join(paths.Repository, "demos", "terminal", "manifest.json"), map[string]any{
				"schema":       2,
				"renderer":     map[string]any{"name": "ze-demo", "version": "3", "image": "img", "platform": "linux/native"},
				"gallery-page": "guide/terminal-demonstrations.md",
				"demos": []any{map[string]any{
					"id": "other", "title": "Other", "description": "Other.",
					"page": "guide/quickstart.md", "anchor": "other", "platform": "portable",
					"kind": "terminal", "engine": "ze-demo", "source": "tape", "validate": "check",
				}},
			})
		}, "unknown terminal demo: " + siteterminaldemo.HeroDemo},
	} {
		t.Run(refusal.what, func(t *testing.T) {
			paths := homeFixture(t)
			refusal.break_(t, paths)
			if _, err := renderHome(paths); err == nil {
				t.Fatalf("%s published a homepage instead of stopping the build", refusal.what)
			} else if !strings.Contains(err.Error(), refusal.says) {
				t.Errorf("%s said %q, which does not name %q", refusal.what, err, refusal.says)
			}
		})
	}
}

// VALIDATES: the template and the producer agree about the slots, in both
// directions, and a reader's own braces are not mistaken for one.
//
// A slot nobody fills publishes its own name to a reader. A slot the template
// lost leaves its content off the page with nothing to notice, which is the
// shape of the defect this whole spec exists to fix.
func TestTheTemplateAndTheProducerAgreeAboutEverySlot(t *testing.T) {
	names := homeSlotPattern.FindAllString(homeTemplate, -1)
	pairs := make([]string, 0, 2*len(names))
	for _, name := range names {
		pairs = append(pairs, name, "")
	}
	if err := everySlotFilled(pairs); err != nil {
		t.Errorf("the template's own slots were refused: %v", err)
	}
	if err := everySlotFilled([]string{"{hero_demo}", ""}); err == nil {
		t.Error("a template slot nothing fills was published as its own name")
	}
	if err := everySlotFilled(append(append([]string{}, pairs...), "{invented}", "")); err == nil {
		t.Error("a slot the template does not have was accepted")
	}

	// A reader's own braces are text, not a slot.
	paths := homeFixture(t)
	changeHomeRunCard(t, paths, func(card *audienceCard) {
		card.Title = "A {template} in prose"
		card.Body = "Braces {like_this} are text."
	})
	if _, err := renderHome(paths); err != nil {
		t.Errorf("a run card carrying braces stopped the build: %v", err)
	}
	page := readArtifact(t, paths.Output, homeDest)
	for _, text := range []string{"A {template} in prose", "Braces {like_this} are text."} {
		if !strings.Contains(page, text) {
			t.Errorf("the run card's braces did not reach the reader: %s", text)
		}
	}
}

// VALIDATES: the hero replays the recording the manifest names, sized from the
// recording itself, and a recording that is not a terminal one is refused.
//
// The hero used to spell its asset paths and digests by hand, which made it a
// fourth place the asset set was written down and the only one no render could
// correct.
func TestTheHeroReplaysTheRecordingTheManifestNames(t *testing.T) {
	paths := homeFixture(t)
	mount, err := newDemoCatalog(paths).heroMount(siteterminaldemo.HeroDemo)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`data-cols="137"`, `data-rows="36"`,
		`aria-label="Live BGP dashboard"`,
		`assets/demos/` + siteterminaldemo.HeroDemo + `.cast?v=`,
		`assets/demos/` + siteterminaldemo.HeroDemo + `.txt?v=`,
	} {
		if !strings.Contains(mount, want) {
			t.Errorf("the hero mount does not carry %s:\n%s", want, mount)
		}
	}

	video := homeFixture(t)
	manifest := filepath.Join(video.Repository, "demos", "terminal", "manifest.json")
	content, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(content, &decoded); err != nil {
		t.Fatal(err)
	}
	demos, listed := decoded["demos"].([]any)
	if !listed || len(demos) == 0 {
		t.Fatalf("the fixture manifest lists no demonstration: %v", decoded["demos"])
	}
	first, isObject := demos[0].(map[string]any)
	if !isObject {
		t.Fatalf("the fixture manifest's first demonstration is not an object: %v", demos[0])
	}
	first["kind"] = "video"
	writeDemoJSON(t, manifest, decoded)
	if _, err := newDemoCatalog(video).heroMount(siteterminaldemo.HeroDemo); err == nil {
		t.Error("a video recording was mounted in the hero's terminal frame")
	} else if !strings.Contains(err.Error(), "replays a terminal") {
		t.Errorf("the refusal says %q, which does not say the frame replays a terminal", err)
	}
}

// VALIDATES: the homepage carries the shared page shell and a Markdown mirror
// beside it, which the retired build published for every route but this one.
//
// `./le site check` refuses a published route with no mirror, so the homepage
// was the one route the mirror contract never covered.
func TestTheHomepageCarriesTheShellAndItsMirror(t *testing.T) {
	paths := homeFixture(t)
	changeHomeRunCard(t, paths, func(card *audienceCard) { card.Title = "A <renderer> & its sources" })
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	page, mirror := readArtifact(t, paths.Output, homeDest), readArtifact(t, paths.Output, pageMirrorFile)
	for _, want := range []string{
		"<!doctype html>", `<script id="theme-bootstrap">`,
		`<title>Ze - Configuration and Protocol Engine for Internet Infrastructure</title>`,
		`<link rel="canonical" href="https://ze-software.net/" />`,
		`<meta property="og:url" content="https://ze-software.net/" />`,
		`<link rel="stylesheet" href="assets/site.css" />`,
		`<link rel="stylesheet" href="assets/vendor/asciinema-player.css" />`,
		`<div id="site-header-mount" data-header-src="assets/header.html"`,
		"<noscript>", `<main id="top" class="site-main-wide" tabindex="-1">`,
		"<footer>", `<span class="footer-published">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the homepage carries no %s", want)
		}
	}
	mirrorText := markdownVisibleText(t, mirror)
	for _, want := range []string{
		"A <renderer> & its sources", "2026-08-17 – 2026-08-23 (1 week)",
	} {
		if !strings.Contains(mirrorText, want) {
			t.Errorf("the homepage mirror does not carry %q", want)
		}
	}
	if strings.Contains(mirror, "<article") || strings.Contains(mirror, "<section") {
		t.Error("the homepage mirror carries page markup rather than Markdown")
	}
}

// TestTheHomepageShowcaseKeepsItsImagesAndRecording checks the no-script
// consumer: every screenshot is available, while the recorded demonstration
// opens the showcase as its first, selected panel with its transcript.
func TestTheHomepageShowcaseKeepsItsImagesAndRecording(t *testing.T) {
	page, mirror := renderHomeFixture(t)
	for _, panel := range []string{"product-terminal", "ssh-walkthrough", "product-routes", "product-web", "product-editor", "product-dashboard"} {
		if !strings.Contains(page, `id="`+panel+`" data-product-panel>`) {
			t.Errorf("the screenshot %s is absent or hidden before JavaScript runs", panel)
		}
		if !strings.Contains(page, `aria-controls="`+panel+`"`) {
			t.Errorf("the screenshot %s has no labeled selector", panel)
		}
	}
	lab := sliceBetween(t, page, `id="browser-lab"`, `class="hero-lab-preface"`)
	actions := sliceBetween(t, lab, `<div class="hero-actions">`, "</div>")
	targets := linkTargets(actions)
	for _, want := range []struct{ label, href string }{
		{"Watch the BGP dashboard", "release/master/demos/terminal/#live-bgp-dashboard"},
		{"Linux quickstart", "release/master/guides/quickstart/"},
		{"All demos", "release/master/demos/terminal/"},
	} {
		if !slices.Contains(targets, want.href) {
			t.Errorf("the browser lab actions lack a direct link to %s", want.href)
		}
		if !strings.Contains(mirror, "["+want.label+" ↗]("+pageCanonicalURL(want.href)+")") {
			t.Errorf("the homepage mirror lacks the %s link to %s", want.label, want.href)
		}
	}
	if !strings.Contains(page, `data-cols="137"`) || !strings.Contains(page, `data-rows="36"`) {
		t.Error("the product screenshots displaced the manifest-derived recording")
	}
	terminal := strings.Index(page, `id="product-terminal" data-product-panel>`)
	routes := strings.Index(page, `id="product-routes" data-product-panel>`)
	player := strings.Index(page, `data-cols="137"`)
	if terminal < 0 || terminal >= player || player >= routes {
		t.Error("the recording is not the showcase's first panel, ahead of the looking glass")
	}
	if !strings.Contains(page, `aria-controls="product-terminal" aria-pressed="true"`) {
		t.Error("the recording's tab is not the one selected when the page opens")
	}
	for _, phrase := range []string{"SSH server, CLI", "connect to Ze itself and never to a Linux shell"} {
		if !strings.Contains(page, phrase) || !strings.Contains(mirror, phrase) {
			t.Errorf("the page and its mirror do not explain %q", phrase)
		}
	}
}

// TestHomeWebPreviewUsesVerifiedMedia proves the browser panel follows the
// manifest and refuses corrupted media rather than publishing an old link.
func TestHomeWebPreviewUsesVerifiedMedia(t *testing.T) {
	page, _ := renderHomeFixture(t)
	for _, want := range []string{
		`title="Web configuration">Web</button>`,
		`>CLI editor</button>`,
		`href="assets/demos/` + homeWebDemo + `.webp?v=`,
		`<img src="assets/demos/` + homeWebDemo + `.webp?v=`,
		`assets/demos/` + homeWebDemo + `.txt?v=`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the browser configuration preview does not carry %s", want)
		}
	}
	if strings.Contains(page, "<video") {
		t.Error("the homepage published encoded video instead of a screenshot")
	}
	paths := homeFixture(t)
	screenshot := filepath.Join(paths.Output, "assets", "demos", homeWebDemo+".webp")
	content, err := os.ReadFile(screenshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(content) == 0 {
		t.Fatal("the browser screenshot fixture is empty")
	}
	content[0] ^= 1 // Keep the byte count so only digest verification can reject it.
	if err := os.WriteFile(screenshot, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := renderHome(paths); err == nil {
		t.Error("the homepage published a browser preview whose screenshot disagreed with its manifest")
	} else if !errors.Is(err, siteterminaldemo.ErrAssetMismatch) {
		t.Errorf("the corrupted browser screenshot was refused for the wrong reason: %v", err)
	}
}

// VALIDATES: the home producer claims exactly the root it wrote, with both
// page and mirror artifacts. renderHomeFixture checks this producer answer.
func TestTheHomeProducerClaimsTheSiteRoot(t *testing.T) {
	renderHomeFixture(t)
}

// VALIDATES: spec-terminal-demo-showcase AC-8. The hero's file name, caption,
// player label and transcript link, and the tour link in the browser panel, come from
// HeroDemo and homeTourDemo plus their manifest entries: a fixture manifest
// with its own title, page and anchor reaches the rendered homepage, and the
// authored template names no demonstration id or anchor of the real manifest.
// PREVENTS: a hero pointed at a new recording that still shows the old one's
// caption and links to the old one's transcript.
func TestHomeHeroDerivesFromTheManifest(t *testing.T) {
	paths := homeFixture(t)
	manifestPath := filepath.Join(paths.Repository, "demos", "terminal", "manifest.json")
	var manifest map[string]any
	readDemoJSON(t, manifestPath, &manifest)
	hero, isObject := manifest["demos"].([]any)[0].(map[string]any)
	if !isObject {
		t.Fatal("the fixture manifest's first demonstration is not an object")
	}
	hero["title"] = "Fixture hero caption"
	hero["anchor"] = "fixture-hero-anchor"
	writeDemoJSON(t, manifestPath, manifest)

	if _, err := renderHome(paths); err != nil {
		t.Fatalf("render the homepage: %v", err)
	}
	page := readArtifact(t, paths.Output, homeDest)
	destination, err := docsDestination("guide/quickstart.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<span>" + siteterminaldemo.HeroDemo + ".terminal</span>",
		`<strong id="hero-demo-title">Fixture hero caption</strong>`,
		`aria-label="Fixture hero caption"`,
		`<a href="release/master/` + destination + `/#fixture-hero-anchor">Read transcript</a>`,
		`<a href="release/master/` + destination + `/#web-tour">Watch the web configuration demo →</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the homepage carries no %s", want)
		}
	}
}

// readDemoJSON decodes one manifest into value.
func readDemoJSON(t *testing.T, path string, value any) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, value); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: the counting history states the earlier denominator and explains
// why a passing test stopped being enough to count an RFC requirement as proven.
func TestTheHomepageRFCCardSaysWhatTheOldFigureCounted(t *testing.T) {
	page, _ := renderHomeFixture(t)
	panel := sliceBetween(t, page, `aria-labelledby="index4-rfc-title"`, `</article>`)
	history := visibleText(sliceBetween(t, panel, `<summary>How the percentages have changed</summary>`, `</details>`))
	for _, want := range []string{
		"Until 31 October 2026, a requirement counted as proven if it had a passing test.",
		"We now also check that the test fails when the behavior breaks.",
		"The total covered all mandatory requirements, including annotated ones, and excluded summary rows.",
	} {
		if !strings.Contains(history, want) {
			t.Errorf("the homepage RFC counting history lacks %q", want)
		}
	}
}

// VALIDATES: the homepage links the published nightly builds site from the hero
// status line and the evaluation paths list, derived from nightlyBaseURL.
// PREVENTS: the nightly builds site being unreachable from the Ze homepage.
func TestHomeLinksToNightlyBuilds(t *testing.T) {
	page, mirror := renderHomeFixture(t)
	hero := sliceBetween(t, page, `<p class="hero-status">`, `</p>`)
	other := sliceBetween(t, page, `<div class="index4-other-paths">`, `</div>`)
	for label, section := range map[string]string{"hero status": hero, "other evaluation paths": other} {
		if !strings.Contains(section, `href="`+nightlyBaseURL+`"`) {
			t.Errorf("homepage %s lacks a link to %s:\n%s", label, nightlyBaseURL, section)
		}
	}
	if !strings.Contains(mirror, `](`+nightlyBaseURL+`)`) {
		t.Errorf("homepage Markdown mirror lacks a link to %s", nightlyBaseURL)
	}
}
