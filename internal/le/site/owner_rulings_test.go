// Design: website/AI.md -- owner rulings on the website's look are pinned by a test.
package site

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// A cssRule is one selector list and its declarations, as the stylesheets
// under website/assets/css write it.
type cssRule struct {
	file      string
	selectors []string
	body      string
}

// VALIDATES: each comparison opens with the AI disclosure and a GitHub link
// for reporting inaccuracies, including the canonical BGP comparison.
func TestComparisonPagesExplainAIGeneratedClaims(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	// The generator writes the notice of every page that shows a comparison.
	sources := []string{"docs/comparison.md"}
	output := publishComparisons(t)
	for _, page := range comparePages {
		if page.Comparison == "" {
			sources = append(sources, page.Source)
			continue
		}
		body := readPublished(t, output, versionPath(page.Dest))
		_, opening, _ := strings.Cut(body, "</h1>")
		opening, _, _ = strings.Cut(opening, `<div class="doc-body">`)
		for _, want := range []string{"AI wrote this comparison.", "We apologise for any mistakes.", //nolint:misspell // the published notice's own spelling, asserted verbatim
			"we will correct it", `href="https://github.com/ze-software/ze/issues"`, "Ze is pre-release"} {
			if !strings.Contains(opening, want) {
				t.Errorf("%s lacks %q between its title and its text", page.Dest, want)
			}
		}
	}
	for _, source := range sources {
		content, err := os.ReadFile(filepath.Join(root, source))
		if err != nil {
			t.Fatalf("read %s: %v", source, err)
		}
		paragraphs := strings.SplitN(string(content), "\n\n", 4)
		if len(paragraphs) < 3 || !strings.HasPrefix(paragraphs[2], "> ") {
			t.Errorf("%s has no comparison notice after its introduction", source)
			continue
		}
		for _, want := range []string{"AI-generated comparison", "apologise for any inaccuracies", "misrepresentations", //nolint:misspell // the published notice's own spelling, asserted verbatim
			"will correct confirmed mistakes", "https://github.com/ze-software/ze/issues"} {
			if !strings.Contains(paragraphs[2], want) {
				t.Errorf("%s comparison notice lacks %q", source, want)
			}
		}
	}
}

// readerPages answers the text of the guides, feature pages, use cases and blog
// posts, keyed by repository path. A pattern that matches no file fails the
// test, so a moved directory never reads as a clean one.
func readerPages(t *testing.T) map[string]string {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	pages := make(map[string]string)
	for _, pattern := range []string{
		"docs/guide/*.md", "docs/features/*.md",
		"website/use-cases/*/index.md", "website/blog/posts/*.md",
	} {
		files, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatalf("list %s: %v", pattern, err)
		}
		if len(files) == 0 {
			t.Fatalf("%s matches no page", pattern)
		}
		for _, file := range files {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("read %s: %v", file, err)
			}
			page, err := filepath.Rel(root, file)
			if err != nil {
				t.Fatalf("name %s: %v", file, err)
			}
			pages[page] = string(content)
		}
	}
	return pages
}

// VALIDATES: the pages speak of Intel-based hardware such as a mini PC.
// PREVENTS: a page naming the processor of the machine Thomas tests on.
func TestPagesDoNotNameTheTestHardware(t *testing.T) {
	for page, content := range readerPages(t) {
		if found := testHardwarePattern.FindString(content); found != "" {
			t.Errorf("%s names %q: write \"Intel-based hardware, such as a mini PC\"", page, found)
		}
	}
}

// VALIDATES: a BGP example leaves out each plugin endpoint its configuration
// loads by itself.
// PREVENTS: a reader copying a bus section that changes nothing.
func TestExamplesOmitEndpointsTheConfigurationImplies(t *testing.T) {
	examples := 0
	for page, content := range readerPages(t) {
		for _, fence := range zeFencePattern.FindAllStringSubmatch(content, -1) {
			example := fence[1]
			if !bgpSectionPattern.MatchString(example) {
				continue
			}
			examples++
			for _, endpoint := range bareEndpointPattern.FindAllStringSubmatch(example, -1) {
				plugin := endpoint[1]
				// Only a reject-asn filter loads the path ASN plugin.
				if plugin == "bgp-filter-path-asn" && !strings.Contains(example, "reject-asn") {
					continue
				}
				if slices.Contains(impliedByBGPExamples, plugin) {
					t.Errorf("%s declares the endpoint %s, which its configuration already loads: remove it",
						page, plugin)
				}
			}
		}
	}
	if examples == 0 {
		t.Fatal("no BGP example found, so nothing was checked")
	}
}

// impliedByBGPExamples names the plugins the BGP examples load without a bus
// section. `ze show config source <file> '|' implied` answers it for one file.
var impliedByBGPExamples = []string{
	"bgp-rib", "bgp-adj-rib-in", "bgp-gr", "bgp-rs", "bgp-rpki", "bgp-role",
	"bgp-filter-irr", "bgp-filter-path-asn",
}

var (
	testHardwarePattern = regexp.MustCompile(`(?i)\bN100\b`)
	zeFencePattern      = regexp.MustCompile("(?ms)^```ze\n(.*?)\n```")
	bgpSectionPattern   = regexp.MustCompile(`(?m)^bgp \{`)
	bareEndpointPattern = regexp.MustCompile(`endpoint\s+\S+\s*\{\s*internal\s+([a-z0-9-]+);?\s*\}`)
)

var (
	cssCommentPattern   = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssClassPattern     = regexp.MustCompile(`\.([A-Za-z_][A-Za-z0-9_-]*)`)
	cssUnderlinePattern = regexp.MustCompile(`text-decoration(-line)?\s*:[^;]*underline`)
	cssNoUnderline      = regexp.MustCompile(`text-decoration\s*:\s*none`)
	cssColorPattern     = regexp.MustCompile(`(^|[;\s])color\s*:\s*[^;\s]`)
	htmlClassPattern    = regexp.MustCompile(`class="([^"]+)"`)
	cssSpacePattern     = regexp.MustCompile(`\s+`)
)

// websiteStyleRules reads every stylesheet the site publishes and answers its
// rules. A rule inside an at-rule block is answered like any other: the
// selector is the text between the last two opening braces.
func websiteStyleRules(t *testing.T) []cssRule {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(root, "website", "assets", "css", "*.css"))
	if err != nil {
		t.Fatalf("list the website stylesheets: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no stylesheet under %s/website/assets/css", root)
	}
	var rules []cssRule
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		text := cssCommentPattern.ReplaceAllString(string(content), "")
		for chunk := range strings.SplitSeq(text, "}") {
			parts := strings.Split(chunk, "{")
			if len(parts) < 2 {
				continue
			}
			selector := cssSpacePattern.ReplaceAllString(strings.TrimSpace(parts[len(parts)-2]), " ")
			var selectors []string
			for one := range strings.SplitSeq(selector, ",") {
				selectors = append(selectors, strings.TrimSpace(one))
			}
			rules = append(rules, cssRule{
				file:      filepath.Base(file),
				selectors: selectors,
				body:      parts[len(parts)-1],
			})
		}
	}
	return rules
}

// homeHeroClasses answers every class the homepage hero's markup uses.
func homeHeroClasses(t *testing.T) []string {
	t.Helper()
	start := strings.Index(homeTemplate, `<section class="hero"`)
	if start < 0 {
		t.Fatal("the homepage template holds no hero section")
	}
	end := strings.Index(homeTemplate[start:], "</section>")
	if end < 0 {
		t.Fatal("the homepage hero section is not closed")
	}
	var classes []string
	for _, match := range htmlClassPattern.FindAllStringSubmatch(homeTemplate[start:start+end], -1) {
		classes = append(classes, strings.Fields(match[1])...)
	}
	slices.Sort(classes)
	return slices.Compact(classes)
}

// underlinesInHero reports whether a selector that underlines can match inside
// the hero: it names a hero class, and every class it names is one the hero
// uses, so a rule scoped to another part of the site is left alone.
func underlinesInHero(selector string, inHero []string) bool {
	reachesHero := false
	for _, class := range cssClassPattern.FindAllStringSubmatch(selector, -1) {
		if !slices.Contains(inHero, class[1]) {
			return false
		}
		if class[1] != "site-home" {
			reachesHero = true
		}
	}
	return reachesHero
}

// TestHeroLinksAreNeverUnderlined pins the owner ruling that no link in the
// homepage hero is underlined, in any state, and that a text link stands out
// by color instead (website/AI.md, "Owner rulings").
//
// It reads the published stylesheets and the hero's own markup. It fails when
// either hero-wide rule is gone, and when any rule that can match inside the
// hero underlines.
//
// PREVENTS: an edit that adds or renames a hero element bringing the browser's
// underline back, which happened each time the hero was touched while the
// underline was removed one element at a time.
func TestHeroLinksAreNeverUnderlined(t *testing.T) {
	rules := websiteStyleRules(t)
	inHero := append(homeHeroClasses(t), "site-home")

	var coversEveryLink, colorsTextLinks bool
	for _, rule := range rules {
		if slices.Contains(rule.selectors, ".site-home .hero a") &&
			slices.Contains(rule.selectors, ".site-home .hero a:hover") &&
			slices.Contains(rule.selectors, ".site-home .hero a:focus-visible") &&
			cssNoUnderline.MatchString(rule.body) {
			coversEveryLink = true
		}
		// A selector list is split on commas, so `:where(p, figcaption)`
		// arrives as two entries.
		if slices.Contains(rule.selectors, ".site-home .hero :where(p") &&
			slices.Contains(rule.selectors, "figcaption) a") &&
			cssColorPattern.MatchString(rule.body) && !strings.Contains(rule.body, "inherit") {
			colorsTextLinks = true
		}
	}
	if !coversEveryLink {
		t.Error("no rule removes the underline from every hero link: " +
			"`.site-home .hero a` with its :hover and :focus-visible states must declare `text-decoration: none`")
	}
	if !colorsTextLinks {
		t.Error("no rule colors every hero text link: " +
			"`.site-home .hero :where(p, figcaption) a` must declare a color of its own")
	}

	for _, rule := range rules {
		if !cssUnderlinePattern.MatchString(rule.body) {
			continue
		}
		for _, selector := range rule.selectors {
			if underlinesInHero(selector, inHero) {
				t.Errorf("%s: `%s` underlines inside the homepage hero; the owner ruled that hero links "+
					"are never underlined and stand out by color", rule.file, selector)
			}
		}
	}
}

// TestHeroSaysZeIsSelfContained pins the owner ruling that the front page
// says Ze is self-contained, as a key point beside the other three.
//
// Method: it reads the hero's key-point row out of the homepage template and
// requires "Self-contained" as its first point, so dropping, renaming or
// moving the point turns it red.
func TestHeroSaysZeIsSelfContained(t *testing.T) {
	const opening = `<p class="hero-start-points" aria-label="Key capabilities">`
	start := strings.Index(homeTemplate, opening)
	if start < 0 {
		t.Fatal("the homepage template holds no hero key-point row")
	}
	end := strings.Index(homeTemplate[start:], "</p>")
	if end < 0 {
		t.Fatal("the hero key-point row is not closed")
	}
	points := regexp.MustCompile(`<span>([^<]*)</span>`).FindAllStringSubmatch(homeTemplate[start:start+end], -1)
	if len(points) == 0 || points[0][1] != "Self-contained" {
		t.Errorf("the hero's first key point is not %q (owner ruling, website/AI.md): %v",
			"Self-contained", points)
	}
}

// VALIDATES: each percentage and both of its counts appear under its own
// heading. The page introduces the shipped features first, explains when
// Ze will test the remaining requirements and links the filtered report and
// the RFC coverage map. The Markdown mirror carries the same explanation.
func TestHomeRFCPanelStatesBothSharesAndWhatEachCounts(t *testing.T) {
	page, mirror := renderHomeFixture(t)
	panel := sliceBetween(t, page, `aria-labelledby="index4-rfc-title"`, `</article>`)

	everyMUST := strings.Index(panel, markedFact("rfc.proven_percent", "54.2"))
	builtMUST := strings.Index(panel, markedFact("rfc.proven_built_percent", "80.5"))
	if everyMUST < 0 {
		t.Fatal("the RFC panel does not show the share of every MUST (rfc.proven_percent)")
	}
	if builtMUST < 0 {
		t.Fatal("the RFC panel does not show the share of the MUSTs for what Ze builds (rfc.proven_built_percent)")
	}
	if builtMUST > everyMUST {
		t.Error("the RFC panel must show shipped features first")
	}
	shipped := sliceBetween(t, panel, `<section class="rfc-share" aria-labelledby="rfc-shipped">`, `</section>`)
	all := sliceBetween(t, panel, `<section class="rfc-share" aria-labelledby="rfc-all">`, `</section>`)
	for _, share := range []struct {
		markup, heading, counts string
	}{
		{shipped, "Requirements for features Ze ships", "80.5% 1,609 of 2,000 verified by tests"},
		{all, "All RFC requirements that apply to Ze", "54.2% 1,609 of 2,966 verified by tests"},
	} {
		text := visibleText(share.markup)
		if !strings.Contains(text, share.heading) || !strings.Contains(text, share.counts) {
			t.Errorf("share %q lacks %q or its heading: %s", share.heading, share.counts, text)
		}
	}
	for _, says := range []string{
		"Protocol standards called RFCs use MUST to say what an implementation is required to do.",
		"The larger total includes 966 requirements for features Ze has yet to build.",
		"We will test those requirements when Ze implements the features.",
		"Explore the RFC coverage map",
	} {
		if !strings.Contains(visibleText(panel), says) || !strings.Contains(markdownVisibleText(t, mirror), says) {
			t.Errorf("the RFC card and its mirror must both say %q", says)
		}
	}
	for _, target := range []string{"release/master/quality/rfc-map/", fixtureHomeRFCReport} {
		if !slices.Contains(linkTargets(panel), target) || !strings.Contains(mirror, "]("+siteBase+target+")") {
			t.Errorf("the RFC panel and its mirror must both link to %s", target)
		}
	}
}
