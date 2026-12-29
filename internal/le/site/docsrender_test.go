// Design: website/AI.md -- a page the docs producer publishes reads as the page it replaces
package site

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// renderOnePage publishes one page of the real checkout into a temporary
// artifact and answers the page and its Markdown mirror.
//
// The sources are the repository's own, not a fixture, because the parity
// target is the page the retired renderer made FROM THOSE SOURCES. The output
// is temporary, so nothing this test does can reach the published site.
func renderOnePage(t *testing.T, page sitePage) (html, mirror string) {
	t.Helper()
	root := repositoryRoot(t)
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: t.TempDir()}
	renderer, err := newDocsRenderer(paths)
	if err != nil {
		t.Fatalf("renderer: %v", err)
	}
	if err := renderer.render(page); err != nil {
		t.Fatalf("render %s: %v", page.Source, err)
	}
	published := filepath.Join(paths.Output, filepath.FromSlash(versionPath(page.Dest)))
	content, err := os.ReadFile(published)
	if err != nil {
		t.Fatalf("read the published page: %v", err)
	}
	sibling, err := os.ReadFile(filepath.Join(filepath.Dir(published), pageMirrorFile))
	if err != nil {
		t.Fatalf("read the published mirror: %v", err)
	}
	return string(content), string(sibling)
}

// anomalyPage is the manifest row the parity fixtures were taken from:
// docs/guide/anomaly.md, published at guides/anomaly/.
var anomalyPage = sitePage{
	Source:   "docs/guide/anomaly.md",
	Dest:     "guides/anomaly/" + pageIndexFile,
	Desc:     "Ze documentation: guide/anomaly.md",
	Category: categorySecure,
	DocRel:   "guide/anomaly.md",
}

// TestDocsProducerRendersAManifestRoute is the Wiring Test row for the docs
// pipeline, and the evidence for AC-4.
//
// It compares the recorded article and its feature sidebar with a full
// render of the same manifest row. Every word, link label and destination
// must survive in order, including the selected feature and evidence IDs.
func TestDocsProducerRendersAManifestRoute(t *testing.T) {
	page, mirror := renderOnePage(t, anomalyPage)
	published := readTestdata(t, "published-guides-anomaly.html")

	content, err := extractMain(page)
	if err != nil {
		t.Fatalf("extract main from the rendered page: %v", err)
	}
	reference, err := extractMain(published)
	if err != nil {
		t.Fatalf("extract main from the published page: %v", err)
	}
	wantWords, wantLinks := readablePage(t, reference)
	gotWords, gotLinks := readablePage(t, content)
	if strings.Join(wantWords, " ") != strings.Join(gotWords, " ") {
		t.Errorf("the page reads differently:\n%s", firstDifference(
			strings.Join(wantWords, "\n"), strings.Join(gotWords, "\n")))
	}
	if len(wantLinks) != len(gotLinks) {
		t.Fatalf("the page must carry %d links, not %d", len(wantLinks), len(gotLinks))
	}
	for index, want := range wantLinks {
		got := gotLinks[index]
		if want.label != got.label {
			t.Errorf("link %d must read %q, not %q", index, want.label, got.label)
		}
		if !sameLinkTarget(want.href, got.href) {
			t.Errorf("link %d must reach %q, not %q", index, want.href, got.href)
		}
	}

	// The chrome AC-3 names, on a page a producer wrote rather than on a
	// shell built by hand.
	for _, chrome := range []string{
		`<link rel="canonical" href="https://ze-software.net/release/master/guides/anomaly/"`,
		`Anomaly Detection - Ze</title>`,
		`<section class="md-content reveal cat-secure">`,
		`<span class="journey-eyebrow">Guide</span>`,
		`<nav class="doc-toc" aria-labelledby="doc-toc-title">`,
		`class="has-page-sidebar"`,
		`<aside class="page-sidebar"`,
	} {
		if !strings.Contains(page, chrome) {
			t.Errorf("the published page must carry %s", chrome)
		}
	}

	// AC-5: the mirror sits beside the page and reads as the published one.
	wantMirror := readTestdata(t, "published-guides-anomaly.md")
	if normalizeMirror(wantMirror) != normalizeMirror(mirror) {
		t.Errorf("the Markdown mirror reads differently:\n%s",
			firstDifference(normalizeMirror(wantMirror), normalizeMirror(mirror)))
	}
}

// sameLinkTarget reports whether two link targets reach one place.
//
// Only local table-of-contents fragments can differ. On 2026-08-29 the owner
// accepted goldmark's different slugs because it builds both those links and
// their headings. The sidebar must name the exact target on another page.
func sameLinkTarget(want, got string) bool {
	if !strings.HasPrefix(want, "#") {
		return want == got
	}
	wantPath, wantFragment, wantHas := strings.Cut(want, "#")
	gotPath, gotFragment, gotHas := strings.Cut(got, "#")
	if wantPath != gotPath || wantHas != gotHas {
		return false
	}
	return (wantFragment == "") == (gotFragment == "")
}

// normalizeMirror answers a mirror with the differences a reader cannot see
// removed: trailing spaces, and blank lines at either end.
func normalizeMirror(mirror string) string {
	lines := strings.Split(mirror, "\n")
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// TestEveryPageTakesTheEyebrowThePublishedPageCarries covers the label
// derivation over the whole population rather than over one page.
//
// The eyebrow comes from four different rules -- the registry states it, the
// source family implies it, the published section implies it, or the page key
// is title-cased -- and a page landing in the wrong branch is a visible change
// no single-page test would find. The published pages are the answer key.
func TestEveryPageTakesTheEyebrowThePublishedPageCarries(t *testing.T) {
	// The RFC status page's source is the one the other tests over this checkout
	// already derived.
	shareCheckoutDerivations(t)
	labels := publishedEyebrows(t)
	pages, err := docsProducerPages()
	if err != nil {
		t.Fatalf("pages: %v", err)
	}
	for _, page := range pages {
		want, published := labels[page.Dest]
		if !published {
			t.Errorf("%s has no published eyebrow to check against", page.Dest)
			continue
		}
		metadata, _, err := parseFrontMatter(readSource(t, page.Source))
		if err != nil {
			t.Errorf("%s: front matter: %v", page.Source, err)
			continue
		}
		if got := journeyLabel(page, metadata); got != want {
			t.Errorf("%s takes the eyebrow %q, and the published page reads %q", page.Dest, got, want)
		}
	}
}

// readSource answers the same source the docs producer reads, including a
// derived page whose registered producer replaces a generated file.
func readSource(t *testing.T, source string) []byte {
	t.Helper()
	content, err := docsSourceText(repositoryRoot(t), source)
	if err != nil {
		t.Fatalf("read %s: %v", source, err)
	}
	return content
}

// publishedEyebrows answers the eyebrow each of this producer's 152 pages
// carried at gh-pages 2fa8fa2ad, the last commit the retired renderers made.
// legal/, project/ai-development/, guides/docker/ and guides/ai-agent/ are the pages added
// since; each line is the eyebrow the first local build that rendered it
// carried, so it guards against drift rather than answering from a published
// page. guides/netlab/ took the line of labs/netlab/ when the netlab how-to
// moved under guides/ and an authored lab page took its old route, so the
// count is unchanged.
//
// It is committed rather than read from the sibling worktree so the answer key
// is the PUBLISHED page rather than whatever a later build left there.
func publishedEyebrows(t *testing.T) map[string]string {
	t.Helper()
	labels := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(readTestdata(t, "published-eyebrows.txt")), "\n") {
		destination, label, separated := strings.Cut(line, "\t")
		if !separated || label == "" {
			t.Fatalf("the eyebrow fixture line %q must read `dest<TAB>label`", line)
		}
		labels[destination] = label
	}
	if len(labels) != 169 {
		t.Fatalf("the eyebrow fixture names %d pages, want the 148 recovered pages plus legal/, project/ai-development/, guides/docker/, guides/ai-agent/, the 5 non-BGP use-case pages, guides/dataplane-features/ and 11 more guides", len(labels))
	}
	labels["guides/ssh-ai-assistant/index.html"] = "Guide"
	labels["guides/network-instances/index.html"] = "Guide"
	labels["guides/fleet-interface/index.html"] = "Guide"
	labels["compare/igp/index.html"] = "Compare"
	for _, page := range comparisonSectionPages {
		labels[page+pageIndexFile] = "Compare"
	}
	for _, page := range sourceComparisonPages {
		labels[page+pageIndexFile] = "Compare"
	}
	return labels
}

// TestACodeSpanHoldingAPipeStaysInOneTableCell is the source convention the
// renderer change made necessary, checked on the real page that carries it.
//
// GFM splits a table row on every unescaped pipe, inside a code span or not,
// so `rpf-check strict|loose|disable` written bare in a table breaks the cell
// in three and shows the reader the backticks. The retired renderer did not
// split, so the sources were written bare. The fix is `\|` in the SOURCE,
// which is one-time, rather than a renderer that stops following GFM, which
// would be permanent.
//
// The escape belongs ONLY inside a table. A `\|` that reaches the reader says
// one of two things went wrong. Either the escape was written in paragraph
// text, or a row carrying one fell out of its table.
//
// Until 2026-09-13 docs/features.md held the second. Two rows had their
// trailing `<!-- source: -->` anchors wrapped onto lines of their own. GFM ends
// a table at the first line that is not a row, so 82 feature rows after them
// were published as one paragraph of raw pipes. 46 table rows reached the
// reader where 128 do now. The rows were joined back onto one line each.
func TestACodeSpanHoldingAPipeStaysInOneTableCell(t *testing.T) {
	page, _ := renderOnePage(t, sitePage{
		Source: "docs/features.md",
		Dest:   "reference/feature-status/" + pageIndexFile,
		Desc:   "Ze documentation: features.md",
		DocRel: "features.md",
	})
	for _, span := range []string{
		"<code>rpf-check strict|loose|disable</code>",
		"<code>| log | resolve</code>",
		"<code>| first N</code>",
		"<code>clear irr asn|as-set</code>",
	} {
		if !strings.Contains(page, span) {
			t.Errorf("the published page must carry %s whole", span)
		}
	}
	if strings.Contains(page, `\|`) {
		t.Errorf("no published page shows a reader a backslash before a pipe")
	}
}

// TestTheFAQPublishesEveryAnswerAsADisclosure covers the real authored FAQ
// through the docs producer, including its Markdown mirror. Blank lines inside
// indented raw HTML used to turn ten answers into three escaped code blocks.
func TestTheFAQPublishesEveryAnswerAsADisclosure(t *testing.T) {
	var faq sitePage
	for _, page := range oneShotPages {
		if page.Source == "website/faq/faq.md" {
			faq = page
			break
		}
	}
	if faq.Source == "" {
		t.Fatal("the FAQ must remain in the docs manifest")
	}
	source := string(readSource(t, faq.Source))
	page, mirror := renderOnePage(t, faq)
	cardPattern := regexp.MustCompile(`(?s)<details class="faq-card\b[^>]*>.*?</details>`)
	wantCards := cardPattern.FindAllString(source, -1)
	gotCards := cardPattern.FindAllString(page, -1)
	if len(wantCards) != 14 {
		t.Fatalf("the authored FAQ must carry all 14 answers, got %d", len(wantCards))
	}
	if len(gotCards) != len(wantCards) {
		t.Errorf("the published FAQ must carry %d interactive answers, got %d", len(wantCards), len(gotCards))
	}
	if strings.Contains(page, "<pre") || strings.Contains(page, "&lt;details") {
		t.Error("the FAQ must not publish its answer cards as escaped code")
	}
	mirrorHTML, _, err := renderMarkdown([]byte(mirror))
	if err != nil {
		t.Fatalf("render FAQ mirror: %v", err)
	}
	mirrorWordList, _ := readablePage(t, mirrorHTML)
	mirrorWords := strings.Join(mirrorWordList, " ")
	idPattern := regexp.MustCompile(`\bid="[^"]+"`)
	for index, want := range wantCards {
		wantWords, wantLinks := readablePage(t, want)
		if !strings.Contains(mirrorWords, strings.Join(wantWords, " ")) {
			t.Errorf("answer %d must remain readable in the Markdown mirror", index+1)
		}
		if index >= len(gotCards) {
			continue
		}
		got := gotCards[index]
		if idPattern.FindString(got) != idPattern.FindString(want) {
			t.Errorf("answer %d must retain its authored anchor", index+1)
		}
		gotWords, gotLinks := readablePage(t, got)
		if !slices.Equal(gotWords, wantWords) {
			t.Errorf("answer %d must retain every authored word", index+1)
		}
		for i, link := range wantLinks {
			// Global pages are two levels farther away from the published FAQ.
			switch link.href {
			case "../contribute/", "../contribute/guide/", "../license/", "../security/",
				"../project/ai-development/", "../project/changes/", "../project/first-release/", "../project/roadmap/":
				wantLinks[i].href = "../../" + link.href
			}
		}
		if !slices.Equal(gotLinks, wantLinks) {
			t.Errorf("answer %d must retain every authored link", index+1)
		}
	}
}
