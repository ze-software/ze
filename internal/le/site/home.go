// Design: website/AI.md -- the homepage is authored copy around generated data.
// Detail: homebody.go holds the template; facts.go holds the numbers it shows.
package site

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	siteterminaldemo "github.com/ze-software/ze/internal/le/site/terminaldemo"
)

// The homepage registers from here.
func init() {
	registerProducer(Producer{Name: homeProducerName, Render: renderHome})
}

// Where the homepage is published, and which demonstrations it presents.
const (
	homeProducerName = "home"
	homeRoute        = "/"
	homeDest         = pageIndexFile
	// homeRoot is empty because the homepage IS the site root, so every link
	// it carries is already relative to itself.
	homeRoot = ""
	// homeTourDemo is the demonstration the browser showcase link opens.
	homeTourDemo = homeWebDemo
	// homeWebDemo supplies the browser configuration screenshot and transcript.
	homeWebDemo = "web-config"
	// homeManagementDemo starts at the SSH introduction in the recorded session.
	homeManagementDemo  = "zefs-config"
	homeManagementStart = "0:36"
)

// audienceDataFile is the homepage's data file, under website/data/.
const audienceDataFile = "audience.json"

// homeTeasers and homeUpdateTags bound the two lists the momentum band shows.
// Both bounds are the page's, not the data's: a fourth teaser pushes the proof
// strip off a laptop screen, and a fifth tag wraps the card.
const (
	homeTeasers    = 3
	homeUpdateTags = 4
)

// homeSummaryRunes bounds the summaries on the homepage's update report cards.
// The homepage leaves the full introduction to the linked article.
const homeSummaryRunes = 108

// audienceData is website/data/audience.json. Run supplies the homepage trial
// choices in authored order. Who retains the audience inventory but is not
// rendered on the homepage.
type audienceData struct {
	Run []audienceCard `json:"run"`
	Who []audienceCard `json:"who"`
}

// audienceCard is one authored audience entry.
//
// Category identifies the Who card subject; omission is neutral. Who links
// are optional. Run cards require a label, success check and primary link;
// recommendation and secondary link are optional Run-only fields.
type audienceCard struct {
	Title          string        `json:"title"`
	TitleAccent    string        `json:"title_accent,omitempty"`
	Label          string        `json:"label"`
	Category       string        `json:"category"`
	Chips          []string      `json:"chips"`
	Body           string        `json:"body"`
	Link           *audienceLink `json:"link"`
	SecondaryLink  *audienceLink `json:"secondary_link"`
	SuccessLabel   string        `json:"success_label"`
	Success        string        `json:"success"`
	Recommendation string        `json:"recommendation"`
}

// audienceLink is a card's call to action: where it goes, what it says, and the
// smaller line beside it.
type audienceLink struct {
	Href     string `json:"href"`
	Label    string `json:"label"`
	Sublabel string `json:"sublabel"`
}

// renderHome publishes the homepage and its Markdown mirror.
//
// It reads the facts snapshot from the ARTIFACT rather than deriving numbers of
// its own, because refreshNativeSurfaces writes that snapshot before any
// producer runs. One derivation, so the homepage and every page carrying a
// {{ze:...}} token state one number.
func renderHome(paths Paths) ([]string, error) {
	if paths.producerReview {
		if err := renderCSS(paths.Source, paths.Output); err != nil {
			return nil, err
		}
		for _, script := range []string{"router-lab.js", "router-lab-ports.js"} {
			if err := renderScript(filepath.Join(paths.Source, "assets", "js", script), filepath.Join(paths.Output, "assets", script)); err != nil {
				return nil, err
			}
		}
		if err := stageSources(paths.Source, paths.Output, []string{
			"assets/ze-lab-ports.py",
			"assets/vendor/xterm/xterm.mjs",
			"assets/vendor/xterm/addon-fit.mjs",
			"assets/vendor/xterm/xterm.css",
			"assets/vendor/xterm/LICENSE",
			"assets/vendor/xterm/LICENSE-addon-fit",
		}); err != nil {
			return nil, err
		}
	}
	var audience audienceData
	if err := readSourceJSON(paths.Source, audienceDataFile, &audience); err != nil {
		return nil, err
	}
	if len(audience.Run) == 0 {
		return nil, fmt.Errorf("data/%s states no run path, so the homepage would show an empty grid", audienceDataFile)
	}
	features, err := loadFeatureData(paths)
	if err != nil {
		return nil, err
	}
	snapshot, err := loadSiteFactSnapshot(paths.Output)
	if err != nil {
		return nil, err
	}
	vocabulary, err := loadTopicVocabulary(paths.Source)
	if err != nil {
		return nil, err
	}
	weeks, err := loadChangeWeeks(paths.Source, vocabulary)
	if err != nil {
		return nil, err
	}
	hero, err := homeHeroSlots(newDemoCatalog(paths))
	if err != nil {
		return nil, err
	}
	download, err := homeRouterLabDownload(paths.Output)
	imageReady := err == nil
	if errors.Is(err, fs.ErrNotExist) {
		download.summary = "The router lab is unavailable in this build."
	} else if err != nil {
		return nil, fmt.Errorf("measure router lab download: %w", err)
	}
	hero = append(hero, "{router_lab_download}", download.summary, "{router_lab_ready}", strconv.FormatBool(imageReady),
		"{router_lab_sizes}", download.breakdown, "{router_lab_sha256}", download.sha256,
		"{router_lab_cpus}", strconv.Itoa(routerLabCPUs), "{router_lab_memory_mib}", strconv.Itoa(routerLabMemoryMiB))
	releaseProgress, err := homeReleaseProgress(paths)
	if err != nil {
		return nil, err
	}
	hero = append(hero, "{release_progress}", releaseProgress)
	scenarios, err := homeInteropScenarios(paths, snapshot)
	if err != nil {
		return nil, err
	}
	hero = append(hero, "{interop_scenarios}", scenarios)
	testLayerCards, err := homeTestLayers(paths, snapshot)
	if err != nil {
		return nil, err
	}
	hero = append(hero, "{test_layers}", testLayerCards)
	rfcGraphAll, rfcGraphBuilt, err := homeRFCShareGraphs(paths.Output)
	if err != nil {
		return nil, err
	}
	hero = append(hero, "{rfc_graph_all}", rfcGraphAll, "{rfc_graph_built}", rfcGraphBuilt)
	lookup := factLookup{snapshot: snapshot}
	reviewNote := `<span` + homeRFCNonzero(&lookup, "rfc.not_walked_display") + `> Unreviewed requirement lists excluded: ` +
		lookup.marked("rfc.not_walked_display") + ".</span>"
	hero = append(hero, "{rfc_bar_built}", homeRFCBar(&lookup, true), "{rfc_bar_all}", homeRFCBar(&lookup, false),
		"{rfc_review_note}", reviewNote)
	if err := lookup.failure(); err != nil {
		return nil, err
	}

	body, err := homeBody(&audience, features, weeks, hero, snapshot)
	if err != nil {
		return nil, err
	}
	shell := pageShell{
		Title: "Ze - Configuration and Protocol Engine for Internet Infrastructure",
		Description: "Ze is an open-source configuration and protocol engine. The network " +
			"operating system built on it speaks BGP, manages Linux interfaces, " +
			"programs the FIB, and serves config over SSH, web, API, and MCP.",
		SocialDescription: "Open-source configuration and protocol engine with a " +
			"protocol-agnostic core, YANG-modeled subsystems, operator " +
			"interfaces, runnable labs, and an ExaBGP migration path.",
		Root: homeRoot,
		Path: homeDest,
		ExtraHead: demoPlayerHead(homeRoot) +
			"        <link rel=\"alternate\" type=\"application/rss+xml\" title=\"Ze Updates\" href=\"project/changes/feed.xml\" />\n" +
			"        <link rel=\"alternate\" type=\"application/rss+xml\" title=\"Ze Blog\" href=\"blog/feed.xml\" />\n",
	}
	page := shell.render(body)
	mirror, err := homeMirror(page)
	if err != nil {
		return nil, err
	}
	if err := writePublishedPage(paths.Output, homeDest, page, mirror); err != nil {
		return nil, err
	}
	return []string{homeRoute}, nil
}

const (
	routerLabCPUs = 1
	// Leave room for the second full daemon to start while the first is running.
	routerLabMemoryMiB = 384
)

type routerLabDownload struct {
	summary   string
	breakdown string
	sha256    string
}

// homeRouterLabDownload measures the staged files used by an uncached launch.
// Browser caching and compression can reduce the actual transfer.
func homeRouterLabDownload(output string) (routerLabDownload, error) {
	assets := filepath.Join(output, "assets")
	runtime := filepath.Join(assets, "router-lab")
	image, err := os.Stat(filepath.Join(runtime, "unkernel.wasm"))
	if err != nil {
		return routerLabDownload{}, err
	}
	if !image.Mode().IsRegular() {
		return routerLabDownload{}, fmt.Errorf("expected a regular router lab Linux image at %s", image.Name())
	}
	if image.Size() == 0 {
		return routerLabDownload{}, fmt.Errorf("empty router lab Linux image at %s", image.Name())
	}
	total := image.Size()
	for _, asset := range []string{"router-lab/web.mjs", "vendor/xterm/xterm.mjs", "vendor/xterm/addon-fit.mjs", "vendor/xterm/xterm.css"} {
		info, err := os.Stat(filepath.Join(assets, asset))
		if err != nil {
			return routerLabDownload{}, err
		}
		total += info.Size()
	}
	// The SDK imports modules from nested directories, including its worker.
	// The entry module above is counted once and the source notices stay out.
	entryModule := filepath.Join(runtime, "web.mjs")
	err = filepath.WalkDir(runtime, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == entryModule {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".mjs" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return routerLabDownload{}, err
	}
	path := filepath.Join(runtime, "image-sizes.json")
	data, err := os.ReadFile(path) //nolint:gosec // staged router lab artifact
	if errors.Is(err, fs.ErrNotExist) {
		// Images built before the component manifest still run.
		return routerLabDownload{summary: routerLabDownloadSummary(roundedDownloadHundredths(total))}, nil
	}
	if err != nil {
		return routerLabDownload{}, err
	}
	var sizes struct {
		ImageBytes       int64  `json:"imageBytes"`
		KernelBytes      int64  `json:"kernelBytes"`
		FilesystemBytes  int64  `json:"filesystemBytes"`
		ZeBytes          int64  `json:"zeBytes"`
		BaseArchiveBytes int64  `json:"baseArchiveBytes"`
		ConfigBytes      int64  `json:"configBytes"`
		SHA256           string `json:"sha256"`
	}
	if err := json.Unmarshal(data, &sizes); err != nil {
		return routerLabDownload{}, fmt.Errorf("read %s: %w", path, err)
	}
	switch {
	case sizes.ImageBytes != image.Size(),
		sizes.KernelBytes != sizes.ImageBytes-sizes.FilesystemBytes,
		sizes.KernelBytes <= 0,
		sizes.FilesystemBytes <= 0,
		sizes.ZeBytes <= 0,
		sizes.BaseArchiveBytes <= 0,
		sizes.ConfigBytes <= 0:
		return routerLabDownload{}, fmt.Errorf("%s: sizes do not match the staged image; stage the manifest with its image", path)
	}
	digest, err := hex.DecodeString(sizes.SHA256)
	if err != nil {
		return routerLabDownload{}, fmt.Errorf("%s: expected a 64-digit SHA-256 for the staged image: %w", path, err)
	}
	if len(digest) != 32 {
		return routerLabDownload{}, fmt.Errorf("%s: expected a 64-digit SHA-256 for the staged image", path)
	}
	browserBytes := total - image.Size()
	kernel := roundedDownloadHundredths(sizes.KernelBytes)
	filesystem := roundedDownloadHundredths(sizes.FilesystemBytes)
	browser := roundedDownloadHundredths(browserBytes)
	// Add the displayed amounts so the subtotal and total agree with their rows.
	imageSubtotal := kernel + filesystem
	var segments textbuf.Buffer
	segments.Int(sizes.KernelBytes).Str("fr ").Int(sizes.FilesystemBytes).Str("fr ").Int(browserBytes).Str("fr")
	breakdown := strings.NewReplacer(
		"{image}", formatDownloadMB(imageSubtotal),
		"{segments}", segments.String(),
		"{kernel}", formatDownloadMB(kernel), "{filesystem}", formatDownloadMB(filesystem),
		"{browser}", formatDownloadMB(browser), "{ze}", routerLabSize(sizes.ZeBytes),
		"{base}", routerLabSize(sizes.BaseArchiveBytes), "{configs}", routerLabSize(sizes.ConfigBytes),
	).Replace(routerLabSizeTemplate)
	return routerLabDownload{
		summary:   routerLabDownloadSummary(imageSubtotal + browser),
		breakdown: breakdown,
		sha256:    sizes.SHA256,
	}, nil
}

func roundedDownloadHundredths(bytes int64) int64 {
	const bytesPerHundredthMB = 10_000
	return bytes/bytesPerHundredthMB + (bytes%bytesPerHundredthMB+bytesPerHundredthMB/2)/bytesPerHundredthMB
}

func formatDownloadMB(hundredths int64) string {
	var label textbuf.Buffer
	fraction := hundredths % 100
	return label.Int(hundredths / 100).Byte('.').Int(fraction / 10).Int(fraction % 10).Str(" MB").String()
}

func routerLabDownloadSummary(hundredths int64) string {
	return "About " + formatDownloadMB(hundredths) + " to download"
}

func routerLabSize(bytes int64) string {
	if bytes < 1000 {
		var label textbuf.Buffer
		return label.Int(bytes).Str(" B").String()
	}
	unit, divisor := " kB", 1000.0
	if bytes >= 1_000_000 {
		unit, divisor = " MB", 1_000_000
	}
	return strings.TrimSuffix(strconv.FormatFloat(float64(bytes)/divisor, 'f', 1, 64), ".0") + unit
}

// homeMirror answers the homepage's index.md.
//
// It is converted back from the rendered page rather than written a second
// time, because the homepage has no Markdown source: the copy lives in
// homeTemplate and the numbers come from the snapshot. A hand-written mirror
// would be a second statement of both, and the two would drift.
//
// The retired build published no mirror here at all, and `./le site check`
// refuses a published route that carries none, so the homepage was the one
// route the mirror contract never covered.
func homeMirror(page string) (string, error) {
	main, err := extractMain(page)
	if err != nil {
		return "", err
	}
	return htmlToMarkdown(main, pageCanonicalURL(homeDest))
}

// homeHeroSlots answers the homepage's demonstration slots from the selected
// demonstrations and their manifest entries. The management walkthrough keeps the
// complete session available but opens at its SSH introduction.
func homeHeroSlots(catalog *demoCatalog) ([]string, error) {
	mount, err := catalog.heroMount(siteterminaldemo.HeroDemo)
	if err != nil {
		return nil, err
	}
	hero, err := catalog.demo(siteterminaldemo.HeroDemo)
	if err != nil {
		return nil, err
	}
	transcript, err := catalog.demoHref(siteterminaldemo.HeroDemo, homeRoot)
	if err != nil {
		return nil, err
	}
	tour, err := catalog.demoHref(homeTourDemo, homeRoot)
	if err != nil {
		return nil, err
	}
	web, err := catalog.demo(homeWebDemo)
	if err != nil {
		return nil, err
	}
	if web.Kind != demoKindBrowser {
		return nil, fmt.Errorf("homepage web preview %s is a %s recording, and needs a browser recording", homeWebDemo, web.Kind)
	}
	webEntry := catalog.built[homeWebDemo]
	if _, err := catalog.verifyAssets(homeWebDemo, web.Kind, webEntry); err != nil {
		return nil, err
	}
	management, err := catalog.heroMount(homeManagementDemo)
	if err != nil {
		return nil, err
	}
	managementGuide, err := catalog.demoHref(homeManagementDemo, homeRoot)
	if err != nil {
		return nil, err
	}
	managementTranscript := demoAssetURL(homeRoot, homeManagementDemo,
		catalog.built[homeManagementDemo], demoTranscript)
	return []string{
		"{hero_demo}", mount,
		"{hero_demo_file}", html.EscapeString(hero.ID + "." + hero.Kind),
		"{hero_demo_title}", html.EscapeString(hero.Title),
		"{hero_demo_transcript}", html.EscapeString(transcript),
		"{tour_demo_href}", html.EscapeString(tour),
		"{web_demo_poster}", html.EscapeString(demoAssetURL(homeRoot, homeWebDemo, webEntry, demoPoster)),
		"{web_demo_transcript}", html.EscapeString(demoAssetURL(homeRoot, homeWebDemo, webEntry, demoTranscript)),
		"{management_demo}", management,
		"{management_demo_start}", homeManagementStart,
		"{management_demo_guide}", html.EscapeString(managementGuide),
		"{management_demo_transcript}", html.EscapeString(managementTranscript),
	}, nil
}

// homeBody fills the template's slots from manifest media, authored data and
// generated proof spans. The same body supplies the HTML and Markdown mirror.
func homeBody(audience *audienceData, features featureData,
	weeks []changeWeek, hero []string, snapshot siteFactSnapshot,
) (string, error) {
	if snapshot.facts == nil {
		return "", fmt.Errorf("%s is not published yet, so the homepage proof strip has no figures: run ./le site build",
			snapshot.path)
	}
	// The template's own tokens are resolved before the slots are filled, so a
	// card body or a week's intro that spells a token reaches the reader as
	// those characters, the way a slot name in one does.
	template, err := snapshot.substituteHTML(homeTemplate)
	if err != nil {
		return "", err
	}
	runCards, err := homeRunCards(audience.Run)
	if err != nil {
		return "", err
	}
	categoryLinks, err := featureCategoryLinks(snapshot)
	if err != nil {
		return "", err
	}
	slots := append([]string(nil), hero...)
	slots = append(slots,
		"{run_cards}", runCards,
		"{category_links}", categoryLinks,
		"{feature_overview}", homeFeatureOverview(features),
		"{blog_teaser_cards}", blogTeaserCards(weeks),
	)
	if err := everySlotFilled(slots); err != nil {
		return "", err
	}
	// One pass, so a slot's own content can never be substituted again: a card
	// body spelling {run_cards} reaches the reader as those characters.
	return strings.NewReplacer(slots...).Replace(template), nil
}

// homeSlotPattern matches one slot of the homepage template. The digit is
// load-bearing: {e2e_tests} is a slot, and a pattern of letters alone reads
// past it and leaves that one span unguarded.
var homeSlotPattern = regexp.MustCompile(`\{[a-z0-9_]+\}`)

// everySlotFilled refuses a template with a slot the producer does not fill, or
// a producer filling a slot the template does not have.
//
// It reads the TEMPLATE rather than the filled page, because a card body or a
// week's intro may spell braces of its own and that is a reader's text rather
// than a hole in the page.
func everySlotFilled(slots []string) error {
	filled := make(map[string]bool, len(slots)/2)
	for index := 0; index < len(slots); index += 2 {
		filled[slots[index]] = true
	}
	declared := map[string]bool{}
	for _, slot := range homeSlotPattern.FindAllString(homeTemplate, -1) {
		declared[slot] = true
		if !filled[slot] {
			return fmt.Errorf("the homepage template has the slot %s and nothing fills it", slot)
		}
	}
	for slot := range filled {
		if !declared[slot] {
			return fmt.Errorf("the homepage fills the slot %s, which its template does not have", slot)
		}
	}
	return nil
}

// homeRunCards gives each deployment choice the same five rows so the call to
// action stays aligned while its authored description and success check vary.
func homeRunCards(cards []audienceCard) (string, error) {
	var out textbuf.Buffer
	for index := range cards {
		card := &cards[index]
		if err := validateAudienceCard(card); err != nil {
			return "", err
		}
		if _, err := cardCategory(card.Category); err != nil {
			return "", fmt.Errorf("run card %q: %w", card.Title, err)
		}
		if card.Label == "" {
			return "", fmt.Errorf("the run card %q states no label", card.Title)
		}
		if card.SuccessLabel == "" {
			return "", fmt.Errorf("the run card %q states no success label", card.Title)
		}
		if card.Success == "" {
			return "", fmt.Errorf("the run card %q states no success check", card.Title)
		}
		if card.Link == nil {
			return "", fmt.Errorf("the run card %q states no link", card.Title)
		}
		if card.SecondaryLink != nil {
			if card.SecondaryLink.Href == "" {
				return "", fmt.Errorf("the run card %q states a secondary link with no href", card.Title)
			}
			if card.SecondaryLink.Label == "" {
				return "", fmt.Errorf("the run card %q states a secondary link with no label", card.Title)
			}
		}
		out.Str(`                    <article class="index4-choice`)
		if card.Recommendation != "" {
			out.Str(" index4-choice-featured")
		}
		out.Str(`">` + "\n" + `                        <div class="index4-choice-top"><span class="index4-choice-badge">`).
			Str(html.EscapeString(card.Label)).Str("</span>")
		if card.Recommendation != "" {
			out.Str(`<span class="index4-recommendation">`).Str(html.EscapeString(card.Recommendation)).Str("</span>")
		}
		// A longer platform name in the heading can keep its short badge.
		accent := card.TitleAccent
		if accent == "" {
			accent = card.Label
		}
		before, after, found := strings.Cut(card.Title, accent)
		out.Str("</div>\n                        <h3>").Str(html.EscapeString(before))
		if found {
			out.Str("<span>").Str(html.EscapeString(accent)).Str("</span>").Str(html.EscapeString(after))
		} else if card.TitleAccent != "" {
			return "", fmt.Errorf("the run card %q names a title accent %q that its title does not contain", card.Title, accent)
		}
		out.Str("</h3>\n                        <p>").
			Str(html.EscapeString(card.Body)).Str("</p>\n")
		out.Str(`                        <p class="index4-success"><strong>`).Str(html.EscapeString(card.SuccessLabel)).
			Str("</strong>").Str(html.EscapeString(card.Success)).Str("</p>\n")
		if card.SecondaryLink == nil {
			out.Str(`                        <a class="index4-choice-link" href="`).Str(html.EscapeString(card.Link.Href)).
				Str(`">`).Str(html.EscapeString(card.Link.Label)).Str(` <span aria-hidden="true">→</span></a>`)
		} else {
			out.Str(`                        <div class="index4-choice-links">`)
			for _, link := range []*audienceLink{card.Link, card.SecondaryLink} {
				out.Str(`<a href="`).Str(html.EscapeString(link.Href)).Str(`">`).Str(html.EscapeString(link.Label)).Str(" →</a>")
			}
			out.Str("</div>")
		}
		out.Str("\n                    </article>\n")
	}
	return out.String(), nil
}

// audienceCards renders the retained audience inventory in authored order.
func audienceCards(cards []audienceCard) (string, error) {
	rendered := make([]string, 0, len(cards))
	for index := range cards {
		card, err := audienceCardHTML(&cards[index])
		if err != nil {
			return "", err
		}
		rendered = append(rendered, card)
	}
	return strings.Join(rendered, "\n"), nil
}

// validateAudienceCard checks shared authored fields before either grid renders.
func validateAudienceCard(card *audienceCard) error {
	if card.Title == "" {
		return fmt.Errorf("an audience card in data/%s states no title", audienceDataFile)
	}
	if card.Body == "" {
		return fmt.Errorf("the audience card %q states no body", card.Title)
	}
	if card.Link != nil {
		if card.Link.Href == "" {
			return fmt.Errorf("the audience card %q states a link with no href", card.Title)
		}
		if card.Link.Label == "" {
			return fmt.Errorf("the audience card %q states a link with no label", card.Title)
		}
	}
	return nil
}

// audienceCardHTML renders one retained audience card.
//
// A card with no title or no body is refused by name. The retired renderer
// raised a KeyError on the first and published an empty paragraph for the
// second, and an empty card on the homepage is a hole a reader meets before
// anything else on the site.
func audienceCardHTML(card *audienceCard) (string, error) {
	if err := validateAudienceCard(card); err != nil {
		return "", err
	}
	category, err := cardCategory(card.Category)
	if err != nil {
		return "", fmt.Errorf("audience card %q: %w", card.Title, err)
	}
	label := card.Label
	if label == "" {
		label = categoryLabel(category)
	}
	title := html.EscapeString(card.Title)
	action := ""
	if card.Link != nil {
		title = `<a href="` + html.EscapeString(card.Link.Href) + `">` + title + `</a>`
		action = "                        <span class=\"audience-card-cta\">" + html.EscapeString(card.Link.Label) +
			" <small>" + html.EscapeString(card.Link.Sublabel) + "</small></span>\n"
	}

	var out textbuf.Buffer
	out.Reset().Str("                    <article class=\"card audience-card cat-").Str(category).Str("\">\n")
	out.Str("                        <span class=\"cat\">").Str(html.EscapeString(label)).Str("</span>\n")
	out.Str("                        <h3>").Str(title).Str("</h3>\n")
	out.Str("                        <p>\n")
	out.Str("                            ").Str(html.EscapeString(card.Body)).Byte('\n')
	out.Str("                        </p>\n")
	if len(card.Chips) != 0 {
		out.Str("                        <div class=\"chips\">\n")
		for _, chip := range card.Chips {
			out.Str("                            <span class=\"").Str(compactLabelClass("chip", chip)).
				Str("\">").Str(html.EscapeString(chip)).Str("</span>\n")
		}
		out.Str("                        </div>\n")
	}
	out.Str(action)
	out.Str("                    </article>")
	return out.String(), nil
}

// featureCategoryLinks renders the seven category buttons under the features
// summary, each with the number of shipped and experimental cards it holds.
//
// The order is the page's own (legendCategories), never the data's: a list
// derived from the cards reorders its buttons whenever a card moves, and drops
// a category no card carries. Each count is the facts snapshot's
// features.categories.<category>, marked, counted once by
// featureCategoryCounts.
func featureCategoryLinks(snapshot siteFactSnapshot) (string, error) {
	lookup := &factLookup{snapshot: snapshot}
	links := make([]string, 0, len(legendCategories))
	for _, category := range legendCategories {
		links = append(links, "                    <a class=\"cat-"+category+"\" href=\""+
			sectionFeatures+"#"+category+"\">"+html.EscapeString(categoryLabel(category))+" ("+
			lookup.marked("features.categories."+category)+")</a>")
	}
	if err := lookup.failure(); err != nil {
		return "", err
	}
	return strings.Join(links, "\n"), nil
}

// homeFeatureOverview exposes every card's destination, grouped in the same
// category order as the navigation above it. Within a category the data file's
// order is preserved; maturity remains the feature catalog's derived answer.
func homeFeatureOverview(features featureData) string {
	var overview textbuf.Buffer
	for _, category := range legendCategories {
		overview.Str(`<article class="capability cat-`).Str(html.EscapeString(category)).Str(`">`)
		overview.Str(`<div class="capability-title"><h3>`).
			Str(html.EscapeString(categoryLabel(category))).Str("</h3></div>\n")
		overview.Str(`<div class="capability-links">`).Byte('\n')
		for index := range features.Cards {
			card := &features.Cards[index]
			if card.Category != category {
				continue
			}
			overview.Str(`<a href="`).Str(html.EscapeString(card.Href)).Byte('"')
			if card.External {
				overview.Str(` target="_blank" rel="noopener"`)
			}
			overview.Byte('>').Str(html.EscapeString(card.Title)).Str("</a>\n")
		}
		overview.Str(`</div><a class="capability-footer" href="features/#`).Str(html.EscapeString(category)).
			Str(`">View `).Str(html.EscapeString(strings.ToLower(categoryLabel(category)))).
			Str(" features →</a></article>\n")
	}
	return overview.String()
}

// blogTeaserCards renders the three newest weekly updates as cards.
//
// The weeks arrive newest first from loadChangeWeeks, which sorts them with a
// stable sort, so two weeks covering one start date keep their file-name order
// here as they do on the changelog index.
func blogTeaserCards(weeks []changeWeek) string {
	shown := min(homeTeasers, len(weeks))
	cards := make([]string, 0, shown)
	for index := range shown {
		week := weeks[index]
		summary := week.homeSummary
		if summary == "" {
			paragraphEnd := 0
			for line := range strings.Lines(week.Intro) {
				if strings.TrimSpace(line) == "" {
					break
				}
				paragraphEnd += len(line)
			}
			summary = week.Intro[:paragraphEnd]
		}
		if summary == "" {
			summary = "Update report"
		}
		var out textbuf.Buffer
		out.Reset().Str("                    <article class=\"card card-post home-update-card cat-").
			Str(week.cardCategory()).Str("\">\n")
		out.Str("                        <div class=\"home-update-head\">\n")
		out.Str("                            <span class=\"cat\">Update</span>\n")
		out.Str("                            <span class=\"home-update-number\">").
			Str(twoDigits(index + 1)).Str("</span>\n")
		out.Str("                        </div>\n")
		out.Str("                        <p class=\"home-update-date\">").
			Str(html.EscapeString(week.label())).Str("</p>\n")
		out.Str("                        <h3><a href=\"").Str(html.EscapeString(week.route())).
			Str("\">").Str(html.EscapeString(clipSummary(summary))).Str("</a></h3>\n")
		out.Str(homeUpdateTagRow(week.Topics))
		out.Str("                    </article>")
		cards = append(cards, out.String())
	}
	return strings.Join(cards, "\n")
}

// homeUpdateTagRow renders a teaser's tags: up to four, one per category first
// so a card shows the breadth of the week rather than four shades of one
// subject, then the rest of the week's tags in their own order.
func homeUpdateTagRow(topics []changeTopic) string {
	picked := pickHomeUpdateTopics(topics)
	if len(picked) == 0 {
		return ""
	}
	var out textbuf.Buffer
	out.Reset().Str("                        <div class=\"home-update-tags\">\n")
	for _, topic := range picked {
		out.Str("                            <span class=\"home-update-tag cat-").
			Str(html.EscapeString(topic.Category)).Str("\">").Str(html.EscapeString(topic.Label)).Str("</span>\n")
	}
	out.Str("                        </div>\n")
	return out.String()
}

// pickHomeUpdateTopics answers the tags one teaser shows: one per distinct
// category in the week's own order, then whatever is left, up to the card's
// bound.
func pickHomeUpdateTopics(topics []changeTopic) []changeTopic {
	picked := make([]changeTopic, 0, homeUpdateTags)
	seen := map[string]bool{}
	for _, topic := range topics {
		if seen[topic.Category] {
			continue
		}
		seen[topic.Category] = true
		picked = append(picked, topic)
		if len(picked) == homeUpdateTags {
			return picked
		}
	}
	for _, topic := range topics {
		if seen[topic.Category] && !heldTopic(picked, topic) {
			picked = append(picked, topic)
		}
		if len(picked) == homeUpdateTags {
			return picked
		}
	}
	return picked
}

// heldTopic reports whether one topic is already among those picked.
func heldTopic(picked []changeTopic, topic changeTopic) bool {
	for _, held := range picked {
		if held.Key == topic.Key && held.Label == topic.Label {
			return true
		}
	}
	return false
}

// clipSummary answers one line of summary, cut on a word boundary.
//
// The count is in runes rather than bytes, so a summary carrying an accent is
// cut where a reader sees the boundary. A summary already short enough is
// returned with its whitespace collapsed and nothing else changed.
func clipSummary(text string) string {
	collapsed := strings.Join(strings.Fields(text), " ")
	runes := []rune(collapsed)
	if len(runes) <= homeSummaryRunes {
		return collapsed
	}
	cut := string(runes[:homeSummaryRunes])
	if space := strings.LastIndex(cut, " "); space >= 0 {
		cut = cut[:space]
	}
	return strings.TrimRight(cut, ",.;:") + "…"
}

// twoDigits answers a number the teaser cards print with a leading zero, which
// is a position rather than a count and so is never above ninety-nine.
func twoDigits(number int) string {
	if number < 10 {
		return "0" + strconv.Itoa(number)
	}
	return strconv.Itoa(number)
}
