// Design: website/AI.md -- data pages and the monthly milestone overview
// Detail: shell.go wraps each body; dependencies.go is the fourth data page and reads go.mod too.
package site

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/feature"
)

// The three data pages register from here. A build discovers them through the
// registry rather than through a call it states by name.
func init() {
	registerProducer(Producer{Name: featuresDirectory, Render: renderFeatures})
	registerProducer(Producer{Name: "milestones", Render: renderMilestones})
	registerProducer(Producer{Name: talksDirectory, Render: renderTalkIndex})
}

// dataDateLayout is the date every data file writes, and displayDateLayout is
// how a reader sees one: "2026-06-11" becomes "11 June 2026".
const (
	dataDateLayout    = "2006-01-02"
	displayDateLayout = "2 January 2006"
)

// legendCategories are the seven topic hues in the order the category filter
// writes them, which is the Features page's own order rather than the order any
// data file happens to use.
//
// A page's legend is a fixed vocabulary: the same seven buttons appear whether
// or not the data has a card in each. Deriving the order from the data would
// reorder the buttons whenever a card moved, and would drop a category the data
// has nothing in yet.
var legendCategories = []string{
	categoryOperate, categoryRouting, categoryServices, categoryAutomate,
	categoryObserve, categorySecure, categoryPlatform,
}

// inlineMarkup converts the two markers a data file may carry into HTML.
//
// A data file holds text plus this vocabulary, never raw HTML, so the whole
// string is escaped first and only then are `code` and **bold** turned into
// tags. A "<" an author typed therefore reaches the reader as a "<".
func inlineMarkup(text string) string {
	escaped := html.EscapeString(text)
	linked := wrapInlineLinks(escaped)
	return wrapInlineMarker(wrapInlineMarker(linked, "`", "<code>", "</code>"), "**", "<strong>", "</strong>")
}

// wrapInlineLinks converts Markdown `[label](url)` spans inside already
// HTML-escaped text into safe `<a href="...">label</a>` tags. Only relative
// paths, fragment links, and https:// URLs are rewritten; any other syntax is
// left unchanged.
func wrapInlineLinks(text string) string {
	var out textbuf.Buffer
	rest := text
	for {
		openBracket := strings.IndexByte(rest, '[')
		if openBracket < 0 {
			out.Str(rest)
			return out.String()
		}
		closeBracket := strings.Index(rest[openBracket+1:], "](")
		if closeBracket <= 0 {
			out.Str(rest[:openBracket+1])
			rest = rest[openBracket+1:]
			continue
		}
		label := rest[openBracket+1 : openBracket+1+closeBracket]
		urlStart := openBracket + 1 + closeBracket + 2
		closeParen := strings.IndexByte(rest[urlStart:], ')')
		if closeParen <= 0 {
			out.Str(rest[:urlStart])
			rest = rest[urlStart:]
			continue
		}
		href := rest[urlStart : urlStart+closeParen]
		if !safeInlineHref(href) {
			out.Str(rest[:urlStart+closeParen+1])
			rest = rest[urlStart+closeParen+1:]
			continue
		}
		out.Str(rest[:openBracket]).Str(`<a href="`).Str(href).Str(`">`).Str(label).Str("</a>")
		rest = rest[urlStart+closeParen+1:]
	}
}

func safeInlineHref(href string) bool {
	if strings.ContainsAny(href, " \t\r\n<>\"'") {
		return false
	}
	for _, prefix := range []string{"https://", "#", "../", "./"} {
		if strings.HasPrefix(href, prefix) {
			return true
		}
	}
	return !strings.Contains(href, ":")
}

// wrapInlineMarker replaces each pair of marker runs with an opening and a
// closing tag. An unpaired marker is left as the reader typed it.
//
// The loop is bounded by the length of the text: each turn consumes at least
// the opening marker, and an unpaired marker returns.
func wrapInlineMarker(text, marker, opening, closing string) string {
	var out textbuf.Buffer
	rest := text
	for {
		start := strings.Index(rest, marker)
		if start < 0 {
			out.Str(rest)
			return out.String()
		}
		after := start + len(marker)
		end := strings.Index(rest[after:], marker)
		if end <= 0 {
			out.Str(rest)
			return out.String()
		}
		out.Str(rest[:start])
		out.Str(opening).Str(rest[after : after+end]).Str(closing)
		rest = rest[after+end+len(marker):]
	}
}

// readSourceJSON decodes one committed data file of the website source tree.
//
// An absent or malformed file is an error rather than an empty page: the file
// IS the page, so a build that cannot read it has nothing to publish and must
// say so by name.
func readSourceJSON(source, name string, target any) error {
	path := filepath.Join(source, "data", name)
	content, err := os.ReadFile(path) //nolint:gosec // a site build reads the checkout it was pointed at
	if err != nil {
		return fmt.Errorf("read data/%s: %w", name, err)
	}
	if err := json.Unmarshal(content, target); err != nil {
		return fmt.Errorf("read data/%s: %w", name, err)
	}
	return nil
}

// displayDate answers the date a reader sees, from the date a data file states.
func displayDate(date string) (string, error) {
	parsed, err := time.Parse(dataDateLayout, date)
	if err != nil {
		return "", fmt.Errorf("date %q: %w", date, err)
	}
	return parsed.Format(displayDateLayout), nil
}

// Where the features page reads and writes.
const (
	featuresDataFile = "features.json"
	// featuresDirectory is where the page publishes, and it is the producer's
	// own name: one page, one directory, one claim.
	featuresDirectory          = "features"
	featuresDest               = featuresDirectory + "/" + pageIndexFile
	featuresRoot               = "../"
	featuresRoute              = "/" + featuresDirectory + "/"
	featureSectionCore         = "core"
	featureSectionComplete     = "complete"
	featureSectionPartial      = "partial"
	featureSectionExperimental = "experimental"
	featureKindProject         = "project"
	featureKindEvidence        = "evidence"
	evidenceHeading            = "Evidence"
)

// featureData preserves the order of cards within each derived maturity
// section. Uncataloged explains why a declaration has no reader-facing card,
// and UncatalogedGuides why no card leads to a published guide.
type featureData struct {
	Sections          []featureSection    `json:"sections"`
	Tasks             map[string]pageLink `json:"tasks"`
	Cards             []featureCard       `json:"cards"`
	Uncataloged       map[string]string   `json:"uncataloged"`
	UncatalogedGuides map[string]string   `json:"uncataloged-guides"`
}

// featureSection is one titled block of the features page. Cards is derived by
// loadFeatureData and is never read from the file.
type featureSection struct {
	ID      string        `json:"id"`
	Heading string        `json:"heading"`
	Lead    string        `json:"lead"`
	Note    string        `json:"note"`
	Cards   []featureCard `json:"-"`
}

// featureCard describes one reader task. ID is a stable catalog anchor,
// independent of the declaration IDs used for maturity and evidence.
// Kind is empty for guides. Project and evidence cards have no guide sidebar.
type featureCard struct {
	ID       string        `json:"id"`
	Kind     string        `json:"kind"`
	Category string        `json:"category"`
	Features []string      `json:"features"`
	Title    string        `json:"title"`
	Summary  string        `json:"summary"`
	Aliases  []string      `json:"aliases"`
	Href     string        `json:"href"`
	TaskIDs  []string      `json:"related,omitempty"`
	External bool          `json:"external"`
	Chips    []featureChip `json:"chips"`
	Bullets  []string      `json:"bullets"`

	Related          []pageLink `json:"-"`
	state            feature.CardState
	declarationNames []string
	sharedMaturity   map[string]bool
}

// featureChip is one badge on a card. Mode marks a chip that states where the
// feature runs rather than what it is, and it takes its own class.
type featureChip struct {
	Text string `json:"text"`
	Mode bool   `json:"mode"`
}

var featureCardID = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// resolveTasks keeps the published dictionary intact. Each guide selects
// its own sidebar order by listing task IDs on its card.
func (data *featureData) resolveTasks() error {
	used := make(map[string]bool, len(data.Tasks))
	for index := range data.Cards {
		card := &data.Cards[index]
		for _, id := range card.TaskIDs {
			task, ok := data.Tasks[id]
			if !ok {
				return fmt.Errorf("feature card %q names unknown task %q", card.ID, id)
			}
			card.Related = append(card.Related, task)
			used[id] = true
		}
	}
	var problems []string
	for id, task := range data.Tasks {
		var problem textbuf.Buffer
		switch {
		case !featureCardID.MatchString(id):
			problems = append(problems, problem.Str("task ").Quoted(id).Str(" needs a lowercase, hyphen-separated id").String())
		case task.External != "" || strings.TrimSpace(task.Href) == "" || strings.TrimSpace(task.Label) == "" || strings.TrimSpace(task.Desc) == "":
			problems = append(problems, problem.Str("task ").Quoted(id).Str(" needs a local href, label and description").String())
		case !used[id]:
			problems = append(problems, problem.Str("unused task ").Quoted(id).String())
		}
	}
	if len(problems) != 0 {
		slices.Sort(problems)
		return fmt.Errorf("related tasks: %s", strings.Join(problems, "; "))
	}
	return nil
}

// validate requires the same searchable overview for every kind of card.
func (card *featureCard) validate(where string) error {
	if strings.TrimSpace(card.Title) == "" {
		return fmt.Errorf("%s: a feature card states no title", where)
	}
	if err := validateSubjectCategory(card.Category); err != nil {
		return fmt.Errorf("%s: feature card %q: %w", where, card.Title, err)
	}
	if strings.TrimSpace(card.Href) == "" {
		return fmt.Errorf("%s: feature card %q links nowhere", where, card.Title)
	}
	if !featureCardID.MatchString(card.ID) {
		return fmt.Errorf("%s: feature card %q needs a lowercase, hyphen-separated id", where, card.Title)
	}
	completeOverview := strings.TrimSpace(card.Summary) != "" && len(card.Bullets) == 3
	if !completeOverview {
		return fmt.Errorf("%s: feature card %q needs a summary and three highlights", where, card.ID)
	}
	if len(card.Aliases) == 0 {
		return fmt.Errorf("%s: feature card %q needs search aliases", where, card.ID)
	}
	fields := []struct {
		name   string
		values []string
	}{{"declaration", card.Features}, {"alias", card.Aliases}, {"highlight", card.Bullets}}
	for _, field := range fields {
		seen := make(map[string]bool, len(field.values))
		for _, value := range field.values {
			key := strings.ToLower(strings.TrimSpace(value))
			uniqueValue := key != "" && !seen[key]
			if !uniqueValue {
				return fmt.Errorf("%s: feature card %q has an empty or repeated %s %q", where, card.ID, field.name, value)
			}
			seen[key] = true
		}
	}
	return card.validateDestination(where)
}

func (card *featureCard) validateDestination(where string) error {
	if card.External {
		return fmt.Errorf("%s: feature card %q needs a local destination", where, card.ID)
	}
	nonGuideLinks := card.Kind != "" && len(card.Related) != 0
	if nonGuideLinks {
		return fmt.Errorf("%s: only guide cards can supply related links, remove them from %q", where, card.ID)
	}
	switch card.Kind {
	case featureKindProject:
		if card.Href != activityDirectory+"/" {
			return fmt.Errorf("%s: project card %q must link to %s/", where, card.ID, activityDirectory)
		}
		return nil
	case featureKindEvidence:
		featurePage := strings.HasPrefix(card.Href, featuresDirectory+"/") && strings.HasSuffix(card.Href, "/")
		if !featurePage {
			return fmt.Errorf("%s: evidence card %q needs a published feature page, got %q", where, card.ID, card.Href)
		}
		return nil
	case "":
		directory, fragment, anchored := strings.Cut(card.Href, "#")
		guidePage := strings.HasPrefix(directory, guideDirectory) && strings.HasSuffix(directory, "/")
		validTarget := guidePage && (!anchored || fragment != "")
		if !validTarget {
			return fmt.Errorf("%s: feature card %q needs a guide or guide heading, got %q", where, card.ID, card.Href)
		}
	default:
		return fmt.Errorf("%s: feature card %q has unknown kind %q", where, card.ID, card.Kind)
	}
	if len(card.Related) == 0 {
		return fmt.Errorf("%s: guide card %q needs related links", where, card.ID)
	}
	links := map[string]bool{card.Href: true}
	for _, link := range card.Related {
		if links[link.Href] {
			return fmt.Errorf("%s: feature card %q repeats link %q", where, card.ID, link.Href)
		}
		links[link.Href] = true
	}
	return nil
}

// status answers the card's CSS maturity class from its derived CardState.
func (card *featureCard) status() string {
	return card.state.Class()
}

// maturityLabel makes each derived card state explicit. The card and its
// mirror publish this same label.
func (card *featureCard) maturityLabel() string {
	return card.state.Label()
}

// action is shared by the visible link, its accessible name and the mirror.
func (card *featureCard) action() string {
	switch card.Kind {
	case featureKindProject:
		return "View project activity"
	case featureKindEvidence:
		return "Explore testing evidence"
	default:
		return "Configure and use"
	}
}

// loadFeatureData reads data/features.json and derives each card's state from
// the declarations under the repository's features/.
//
// Every reader of the feature cards (the page, the facts, the homepage,
// llms.txt) goes through here, so the published count is the count of the cards
// this derivation kept. The file is decoded strictly: a card that still states a
// "status", or a section that still holds its own cards, is a hand-typed
// maturity this build no longer reads, and is refused rather than ignored.
func loadFeatureData(paths Paths) (featureData, error) {
	if paths.featureCatalog != nil {
		return paths.featureCatalog()
	}
	return liveFeatureData(paths)
}

// liveFeatureData also serves individual producers outside a build.
func liveFeatureData(paths Paths) (featureData, error) {
	var data featureData
	where := "data/" + featuresDataFile
	content, err := os.ReadFile(filepath.Join(paths.Source, "data", featuresDataFile)) //nolint:gosec // a site build reads the checkout it was pointed at
	if err != nil {
		return data, fmt.Errorf("read %s: %w", where, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return data, fmt.Errorf("read %s: %w", where, err)
	}
	if err := data.checkSections(); err != nil {
		return data, err
	}
	if err := data.resolveTasks(); err != nil {
		return data, fmt.Errorf("%s: %w", where, err)
	}
	declarations, err := feature.Declared(paths.Repository)
	if err != nil {
		return data, fmt.Errorf("%s: read the feature declarations: %w", where, err)
	}
	byID := feature.ByID(declarations)
	ids := make(map[string]bool)
	uses := make(map[string]int)
	for index := range data.Cards {
		card := &data.Cards[index]
		if err := card.validate(where); err != nil {
			return data, err
		}
		if ids[card.ID] {
			return data, fmt.Errorf("%s: duplicate feature card id %q", where, card.ID)
		}
		ids[card.ID] = true
		state, err := feature.CardMaturity(byID, card.Features)
		if err != nil {
			return data, fmt.Errorf("%s: feature card %q %w", where, card.Title, err)
		}
		card.state = state
		for _, id := range card.Features {
			card.declarationNames = append(card.declarationNames, byID[id].Name)
			uses[id]++
		}
	}
	if err := data.checkCoverage(byID, uses); err != nil {
		return data, fmt.Errorf("%s: %w", where, err)
	}
	for index := range data.Cards {
		card := &data.Cards[index]
		card.sharedMaturity = make(map[string]bool, len(card.Features))
		for _, id := range card.Features {
			card.sharedMaturity[id] = uses[id] > 1
		}
	}
	if err := validateGuideTargets(paths, data.Cards); err != nil {
		return data, fmt.Errorf("%s: %w", where, err)
	}
	if err := data.place(); err != nil {
		return data, err
	}
	return data, nil
}

// The declaration kind alone cannot distinguish an operator task from an
// implementation detail. Require an explicit reason for every omission.
func (data *featureData) checkCoverage(byID map[string]*feature.Declaration, uses map[string]int) error {
	var problems []string
	for id, reason := range data.Uncataloged {
		var problem textbuf.Buffer
		switch {
		case byID[id] == nil:
			problems = append(problems, problem.Str("unknown uncataloged declaration ").Quoted(id).String())
		case uses[id] != 0:
			problems = append(problems, problem.Quoted(id).Str(" appears both on a card and in uncataloged").String())
		case strings.TrimSpace(reason) == "":
			problems = append(problems, problem.Str("uncataloged declaration ").Quoted(id).Str(" needs an explanation").String())
		}
	}
	for id := range byID {
		if uses[id] != 0 {
			continue
		}
		if _, explained := data.Uncataloged[id]; !explained {
			var problem textbuf.Buffer
			problems = append(problems, problem.Str("add ").Quoted(id).Str(" to a card or explain its omission in uncataloged").String())
		}
	}
	if len(problems) != 0 {
		slices.Sort(problems)
		return fmt.Errorf("feature coverage: %s", strings.Join(problems, "; "))
	}
	return nil
}

// checkSections refuses a section with no id or a repeated one.
func (data *featureData) checkSections() error {
	seen := make(map[string]bool, len(data.Sections))
	for _, section := range data.Sections {
		if section.ID == "" {
			return fmt.Errorf("data/%s carries a section with no id", featuresDataFile)
		}
		if seen[section.ID] {
			return fmt.Errorf("data/%s declares two %q sections", featuresDataFile, section.ID)
		}
		seen[section.ID] = true
	}
	return nil
}

// place puts each card in the section its derived state names: core when
// Supported, complete when feature-complete pre-release, partial when named
// scope gaps remain (falling back to experimental for legacy two-section
// fixtures). Card order follows the file within each section.
func (data *featureData) place() error {
	core, err := data.section(featureSectionCore)
	if err != nil {
		return err
	}
	complete, completeErr := data.section(featureSectionComplete)
	partial, partialErr := data.section(featureSectionPartial)
	experimental, expErr := data.section(featureSectionExperimental)
	if completeErr != nil && partialErr != nil && expErr != nil {
		return expErr
	}
	if (completeErr == nil) != (partialErr == nil) {
		if completeErr != nil {
			return completeErr
		}
		return partialErr
	}
	for index := range data.Cards {
		card := data.Cards[index]
		switch card.state {
		case feature.CardSupported, feature.CardStubBacked:
			core.Cards = append(core.Cards, card)
		case feature.CardComplete:
			if complete != nil {
				complete.Cards = append(complete.Cards, card)
			} else {
				experimental.Cards = append(experimental.Cards, card)
			}
		case feature.CardPartial, feature.CardStateUnspecified:
			if partial != nil {
				partial.Cards = append(partial.Cards, card)
			} else {
				experimental.Cards = append(experimental.Cards, card)
			}
		}
	}
	if len(data.Cards) == 0 {
		return fmt.Errorf("data/%s states no shipped or experimental feature, so the published feature count would be zero", featuresDataFile)
	}
	return nil
}

// section answers one section of the file by its id, for place to fill.
func (data *featureData) section(id string) (*featureSection, error) {
	for index := range data.Sections {
		if data.Sections[index].ID == id {
			return &data.Sections[index], nil
		}
	}
	return nil, fmt.Errorf("data/%s declares no %q section", featuresDataFile, id)
}

const featuresHeading = "What Ze can do today."

const featureCardGuide = "A card earns the Complete or Supported badge only when every capability it covers meets that standard. " +
	"Select Configure and use for setup and platform requirements. Evidence links show tests and known limits for each capability."

func featuresLead(count int) string {
	return strconv.Itoa(count) + " cards covering features, tools and project activity for the development version (" + documentationBranch + "), grouped by scope and maturity."
}

// renderFeatures publishes the features page and its mirror.
func renderFeatures(paths Paths) ([]string, error) {
	data, err := loadFeatureData(paths)
	if err != nil {
		return nil, err
	}
	if paths.producerReview {
		if err := refreshFeaturePreviewAssets(paths); err != nil {
			return nil, err
		}
	}
	shipped := data.Cards
	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}

	shell := pageShell{
		Title:       "Features - Ze",
		Description: featuresLead(len(shipped)),
		Root:        featuresRoot,
		Path:        featuresDest,
		Sidebar:     pageSidebar(featuresRoot, featuresDest, links),
	}
	if err := writePublishedPage(paths.Output, featuresDest,
		shell.render(featuresBody(data, shipped)), featuresMirror(data, len(shipped))); err != nil {
		return nil, err
	}
	return []string{featuresRoute}, nil
}

// The header, homepage and llms.txt can render before the catalog. Refresh
// their shared inputs before the first producer runs, using the same cached
// catalog the page will read.
func refreshFeaturePreviewData(paths Paths) error {
	features, err := loadFeatureData(paths)
	if err != nil {
		return err
	}
	files := []string{featuresFile}
	for _, name := range []string{navFile, "data/page-links.json"} {
		if _, err := os.Stat(filepath.Join(paths.Source, filepath.FromSlash(name))); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		files = append(files, name)
	}
	if err := stageSources(paths.Source, paths.Output, files); err != nil {
		return err
	}
	if err := publishDataLinks(paths.Output, files); err != nil {
		return err
	}
	return refreshFeatureFacts(paths.Output, features)
}

func refreshFeaturePreviewAssets(paths Paths) error {
	if err := renderCSS(paths.Source, paths.Output); err != nil {
		return err
	}
	return renderScript(filepath.Join(paths.Source, "assets", "js", "site.js"), filepath.Join(paths.Output, "assets", "site.js"))
}

// featuresBody renders the page under <main>: the hero and its filter legend
// first, then one block for each section in the file's own order.
func featuresBody(data featureData, shipped []featureCard) string {
	counts := make(map[string]int, len(legendCategories))
	for index := range shipped {
		counts[shipped[index].Category]++
	}

	var body textbuf.Buffer
	body.Str("            <section aria-labelledby=\"features-title\">\n")
	body.Str(pageHero(featuresHeading, featuresLead(len(shipped)),
		"Project", ` id="features-title"`, heroClasses)).Byte('\n')
	body.Str("                <div class=\"section-note reveal\">\n")
	body.Str("                    <p>Each card&#39;s color is its category: how the feature fits ").
		Str("into the system. Solid borders mark feature-complete capabilities and dashed borders mark partial ones with named scope gaps. ").
		Str(featureCardGuide).
		Str(" Select a category to filter or a badge for its <a href=\"../reference/feature-status/#terminology\">definition</a>.</p>\n")
	body.Str("                </div>\n")
	body.Str("                <details class=\"feature-maturity-guide reveal\">\n")
	body.Str("                    <summary>What Supported, Stub-backed, Complete and Partial mean</summary>\n")
	body.Str("                    <ul>\n")
	body.Str("                        <li><strong><a href=\"../reference/feature-status/#term-supported\">Supported</a></strong> — full declared scope implemented and every release-bar criterion holds (recorded green real-path tests, recorded third-party interop for protocols, 100% attainable mandatory RFC proof, reviewed docs, and zero open release fix specs).</li>\n")
	body.Str("                        <li><strong><a href=\"../reference/feature-status/#term-complete\">Complete</a> · <a href=\"../reference/feature-status/#term-stub-backed\">Stub-backed</a></strong> — full declared scope is implemented and accepted for the first release, with external-dependency evidence from a stub harness where no live third-party dependency can be tested against.</li>\n")
	body.Str("                        <li><strong><a href=\"../reference/feature-status/#term-complete\">Complete</a> · <a href=\"../reference/feature-status/#term-experimental\">Experimental</a></strong> — full declared scope is implemented and runnable today, while still awaiting all six automated Supported gates.</li>\n")
	body.Str("                        <li><strong><a href=\"../reference/feature-status/#term-partial\">Partial</a> · <a href=\"../reference/feature-status/#term-experimental\">Experimental</a></strong> — working today with specific named scope gaps listed on the feature status page.</li>\n")
	body.Str("                    </ul>\n")
	body.Str("                    <p><a href=\"../reference/feature-status/#terminology\">Read the full status definitions and evidence criteria →</a></p>\n")
	body.Str("                </details>\n")
	body.Str("            </section>\n")
	body.Str(`<div class="feature-catalog"><aside class="feature-filters" aria-label="Feature filters">`).Byte('\n')
	body.Str(`<div class="feature-filter-controls" hidden>`).Byte('\n')
	body.Str(`<div><label for="feature-search">Find a feature</label>`).
		Str(`<input id="feature-search" type="search" placeholder="Search capabilities…" />`).Byte('\n')
	body.Str(`<label for="feature-maturity">Maturity</label><select id="feature-maturity">`).
		Str(`<option value="all">All statuses</option><option value="supported">Supported</option>`).
		Str(`<option value="stub-backed">Complete · Stub-backed</option>`).
		Str(`<option value="complete">Complete · Experimental</option>`).
		Str(`<option value="partial">Partial · Experimental</option></select></div>`).Byte('\n')
	body.Str(`<div><button type="button" data-reset-features>Reset filters</button></div>`).Byte('\n')
	body.Str("</div>\n")
	body.Str("                <div class=\"legend reveal\" role=\"group\" aria-label=\"Filter features by category\">\n")
	for _, category := range legendCategories {
		label := html.EscapeString(categoryLabel(category))
		count := strconv.Itoa(counts[category])
		body.Str("                    <button class=\"cat-").Str(category).Str("\" data-cat=\"").Str(category).
			Str("\" aria-pressed=\"false\" aria-label=\"Filter features by ").Str(label).Str(", ").Str(count).
			Str(" features\">").Str(label).Str(" <span class=\"legend-count\" aria-hidden=\"true\">").Str(count).
			Str("</span></button>\n")
	}
	body.Str("                </div>\n")
	body.Str("</aside>\n<div class=\"feature-results\">\n")
	body.Str("                <p id=\"feature-filter-status\" class=\"feature-filter-status search-status\" aria-live=\"polite\"></p>\n")

	for _, section := range data.Sections {
		// A section no card's derived state places in is not published: its
		// heading and lead describe cards that are not there.
		if len(section.Cards) == 0 {
			continue
		}
		body.Str(featureSectionHTML(section))
		body.Byte('\n')
	}
	body.Str(`<div id="feature-empty" class="catalog-empty" hidden>`).
		Str(`<h2>No matching features</h2><p>Try another term, category or maturity.</p>`).
		Str(`<button type="button" data-reset-features>Reset filters</button></div>`).Byte('\n')
	body.Str("            <section id=\"roadmap\" aria-labelledby=\"roadmap-title\">\n").
		Str("                <h2 id=\"roadmap-title\">Release roadmap</h2>\n").
		Str("                <p>The <a href=\"../project/roadmap/\">release roadmap</a> lists remaining ").
		Str("work for the first release, later improvements, and proposals from the project's recorded plans. ").
		Str("A plan does not mean a feature is ready to use.</p>\n            </section>\n")
	body.Str("</div></div>\n")
	return body.String()
}

// featureSectionHTML renders one titled block: its heading, its lead, its
// optional note, and its cards in the file's own order.
func featureSectionHTML(section featureSection) string {
	var out textbuf.Buffer
	out.Str("            <section id=\"").Str(html.EscapeString(section.ID)).Str("\" aria-labelledby=\"").
		Str(html.EscapeString(section.ID)).Str("-title\" data-cards>\n")
	out.Str("                <div class=\"section-head reveal\">\n")
	out.Str("                    <h2 id=\"").Str(html.EscapeString(section.ID)).Str("-title\">").
		Str(html.EscapeString(section.Heading)).Str("</h2>\n")
	out.Str("                    <p>").Str(html.EscapeString(section.Lead)).Str("</p>\n")
	out.Str("                </div>\n")
	if section.Note != "" {
		out.Str("                <div class=\"section-note reveal\">\n")
		out.Str("                    <p>").Str(inlineMarkup(section.Note)).Str("</p>\n")
		out.Str("                </div>\n")
	}
	out.Str("                <div class=\"cards feature-grid reveal\">\n")
	for index := range section.Cards {
		out.Str(featureCardHTML(&section.Cards[index]))
	}
	out.Str("                </div>\n")
	out.Str("            </section>\n")
	return out.String()
}

// featureCardHTML keeps the guide action ahead of the badges in keyboard
// order, matching the visual order of links on a card.
func featureCardHTML(card *featureCard) string {
	classes := "card feature-card"
	if status := card.status(); status != "" {
		classes += " " + status
	}
	classes += " cat-" + card.Category

	var out textbuf.Buffer
	out.Str("                    <article class=\"").Str(html.EscapeString(classes)).Str("\" data-cat=\"").
		Str(html.EscapeString(card.Category)).Str(`" data-maturity="`).
		Str(html.EscapeString(card.state.String())).Str(`" id="`).Str(html.EscapeString(card.anchor())).
		Str(`" tabindex="-1" aria-label="`).Str(html.EscapeString(card.Title)).Str(`" data-aliases="`).
		Str(html.EscapeString(strings.Join(card.Aliases, " "))).Str("\">\n")
	out.Str("                    <span class=\"cat\">").Str(html.EscapeString(categoryLabel(card.Category))).
		Str("</span>\n")
	out.Str("                    <h3>").Str(html.EscapeString(card.Title)).Str("</h3>\n")
	out.Str(`                    <p class="feature-summary">`).Str(html.EscapeString(card.Summary)).Str("</p>\n")
	out.Str("                    <div class=\"chips\">\n")
	for _, chip := range card.Chips {
		class := compactLabelClass("chip", chip.Text)
		if chip.Mode {
			class = "chip mode"
		}
		out.Str("                    <span class=\"").Str(class).Str("\">").Str(html.EscapeString(chip.Text)).
			Str("</span>\n")
	}
	out.Str("                    </div>\n")
	out.Str("                    <ul>\n")
	for _, bullet := range card.Bullets {
		out.Str("                    <li>").Str(inlineMarkup(bullet)).Str("</li>\n")
	}
	out.Str("                    </ul>\n")
	action := card.action()
	out.Str(`                    <a class="feature-guide" href="`).Str(featuresRoot).Str(html.EscapeString(card.Href)).
		Str(`" aria-label="`).Str(action).Str(" — ").Str(html.EscapeString(card.Title)).
		Str(`">`).Str(action).Str(` <span aria-hidden="true">→</span></a>`).Byte('\n')
	featureCardBadges(&out, card)
	out.Str("                    </article>\n")
	return out.String()
}

func (card *featureCard) evidenceLabel(index int) string {
	if card.sharedMaturity[card.Features[index]] {
		return "Shared maturity and evidence for " + card.declarationNames[index]
	}
	if len(card.Features) > 1 {
		return card.declarationNames[index] + " evidence"
	}
	return evidenceHeading
}

func featureCardBadges(out *textbuf.Buffer, card *featureCard) {
	out.Str(`                    <div class="status">`)
	switch card.state {
	case feature.CardSupported:
		out.Str(`<a class="fs-badge fs-badge-complete" href="../reference/feature-status/#term-complete" title="What Complete means">Complete</a> <a class="fs-badge fs-badge-supported" href="../reference/feature-status/#term-supported" title="What Supported means">Supported</a>`)
	case feature.CardStubBacked:
		out.Str(`<a class="fs-badge fs-badge-complete" href="../reference/feature-status/#term-complete" title="What Complete means">Complete</a> <a class="fs-badge fs-badge-stub" href="../reference/feature-status/#term-stub-backed" title="What Stub-backed means">Stub-backed</a>`)
	case feature.CardComplete:
		out.Str(`<a class="fs-badge fs-badge-complete" href="../reference/feature-status/#term-complete" title="What Complete means">Complete</a> <a class="fs-badge fs-badge-experimental" href="../reference/feature-status/#term-experimental" title="What Experimental means">Experimental</a>`)
	case feature.CardPartial:
		out.Str(`<a class="fs-badge fs-badge-partial" href="../reference/feature-status/#term-partial" title="What Partial means">Partial</a> <a class="fs-badge fs-badge-experimental" href="../reference/feature-status/#term-experimental" title="What Experimental means">Experimental</a>`)
	case feature.CardStateUnspecified:
		out.Str(html.EscapeString(card.maturityLabel()))
	}
	if len(card.Features) > 2 {
		out.Str(` <details class="feature-evidence-list"><summary>Evidence (`).
			Int(int64(len(card.Features))).Str(")</summary>")
	}
	for index, id := range card.Features {
		out.Str(` <a class="feature-evidence" href="`).Str(featuresRoot).
			Str(html.EscapeString(featureEvidenceHref(id))).Byte('"')
		if len(card.Features) == 1 && !card.sharedMaturity[id] {
			out.Str(` aria-label="Evidence for `).Str(html.EscapeString(card.Title)).Byte('"')
		}
		out.Byte('>').Str(html.EscapeString(card.evidenceLabel(index))).Str("</a>")
	}
	if len(card.Features) > 2 {
		out.Str("</details>")
	}
	out.Str("</div>\n")
}

// featuresMirror renders the Markdown sibling from the same data the page uses,
// so the two cannot disagree about what the site ships.
func featuresMirror(data featureData, shipped int) string {
	var mirror textbuf.Buffer
	mirror.Str("# " + featuresHeading + "\n\n")
	mirror.Str(featuresLead(shipped)).Byte(' ').
		Str("Each card's category shows where the feature fits: operate, routing, services, automate, ").
		Str("observe, secure, or ").Str(strings.ToLower(categoryLabel(categoryPlatform))).
		Str(". ").Str(featureCardGuide).Str("\n\n")
	for _, section := range data.Sections {
		if len(section.Cards) == 0 {
			continue
		}
		mirror.Str("## ").Str(section.Heading).Str("\n\n")
		mirror.Str(section.Lead).Str("\n\n")
		if section.Note != "" {
			mirror.Str("> ").Str(section.Note).Str("\n\n")
		}
		for index := range section.Cards {
			card := &section.Cards[index]
			mirror.Str("### ").Str(card.Title).Str("\n\n")
			mirror.Str(mirrorLiteralText.Replace(card.Summary)).Str("\n\n")
			meta := strings.ToLower(categoryLabel(card.Category))
			meta += " / " + card.maturityLabel()
			line := "*" + meta + "*"
			if len(card.Chips) != 0 {
				chips := make([]string, 0, len(card.Chips))
				for _, chip := range card.Chips {
					chips = append(chips, "`"+chip.Text+"`")
				}
				line += " -- " + strings.Join(chips, " ")
			}
			mirror.Str(line).Str("\n\n")
			for _, bullet := range card.Bullets {
				mirror.Str("- ").Str(bullet).Byte('\n')
			}
			mirror.Str("\n[").Str(card.action()).Str("](").Str(siteBase).Str(card.Href).Byte(')')
			for i, id := range card.Features {
				if len(card.Features) > 2 {
					mirror.Str("\n- ")
				} else {
					mirror.Str(" · ")
				}
				mirror.Byte('[').Str(mirrorLiteralText.Replace(card.evidenceLabel(i))).Str("](").
					Str(siteBase).Str(featureEvidenceHref(id)).Byte(')')
			}
			mirror.Str("\n\n")
			for _, link := range card.Related {
				mirror.Str("- [").Str(mirrorLiteralText.Replace(link.Label)).Str("](").Str(siteBase).
					Str(link.Href).Str(") — ").Str(mirrorLiteralText.Replace(link.Desc)).Byte('\n')
			}
			mirror.Byte('\n')
		}
	}
	mirror.Str("## Release roadmap\n\nThe [release roadmap](").Str(siteBase).
		Str("project/roadmap/) lists remaining work for the first release, later improvements, and proposals from the project's recorded plans. ").
		Str("A plan does not mean a feature is ready to use.\n\n")
	return strings.TrimSpace(mirror.String()) + "\n"
}

// Where the milestones page reads and writes.
const (
	milestonesDataFile  = "milestones.json"
	milestonesDirectory = "project/milestones"
	milestonesDest      = milestonesDirectory + "/" + pageIndexFile
	milestonesRoot      = "../../"
	milestonesRoute     = "/" + milestonesDirectory + "/"
)

// milestoneData is data/milestones.json: the page's own lead and one entry for
// each landmark capability.
type milestoneData struct {
	Intro      string      `json:"intro"`
	Milestones []milestone `json:"milestones"`
}

// milestone is one landmark. Blog names the week that announced it, relative to
// the changes directory, and is empty for a milestone no week covers.
type milestone struct {
	Date     string `json:"date"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Blog     string `json:"blog"`
	Blurb    string `json:"blurb"`
}

// milestoneMonth holds one month's key points and update reports. Date is the
// calendar month in YYYY-MM form, which sorts in chronological order.
type milestoneMonth struct {
	Date    string
	Label   string
	Items   []milestone
	Reports []changeWeek
}

// groupMilestones groups key points and reports by their starting month, newest
// first. Equal milestone dates keep the source order. A report spanning two
// months belongs only to the month it started in.
func groupMilestones(milestones []milestone, reports []changeWeek) ([]milestoneMonth, error) {
	months := make(map[string]*milestoneMonth)
	monthFor := func(date string) (*milestoneMonth, error) {
		parsed, err := time.Parse(dataDateLayout, date)
		if err != nil {
			return nil, fmt.Errorf("date %q: %w", date, err)
		}
		key := parsed.Format("2006-01")
		month, found := months[key]
		if !found {
			month = &milestoneMonth{Date: key, Label: parsed.Format("January 2006")}
			months[key] = month
		}
		return month, nil
	}
	sorted := append([]milestone{}, milestones...)
	sort.SliceStable(sorted, func(left, right int) bool {
		return sorted[left].Date > sorted[right].Date
	})
	for _, item := range sorted {
		month, err := monthFor(item.Date)
		if err != nil {
			return nil, fmt.Errorf("data/%s: milestone %q states date %q: %w",
				milestonesDataFile, item.Title, item.Date, err)
		}
		if err := validateSubjectCategory(item.Category); err != nil {
			return nil, fmt.Errorf("data/%s: milestone %q: %w", milestonesDataFile, item.Title, err)
		}
		month.Items = append(month.Items, item)
	}
	seen := make(map[string]bool, len(reports))
	for i := range reports {
		report := &reports[i]
		if seen[report.Slug] {
			continue
		}
		month, err := monthFor(report.CoverageStart)
		if err != nil {
			return nil, fmt.Errorf("update report %q: %w", report.Slug, err)
		}
		seen[report.Slug] = true
		month.Reports = append(month.Reports, *report)
	}
	ordered := make([]milestoneMonth, 0, len(months))
	for _, month := range months {
		ordered = append(ordered, *month)
	}
	sort.SliceStable(ordered, func(left, right int) bool {
		return ordered[left].Date > ordered[right].Date
	})
	return ordered, nil
}

// milestoneReportLabel keeps footer links short; the full coverage range is
// carried by the link's accessible label and title.
func milestoneReportLabel(report *changeWeek) (string, error) {
	parsed, err := time.Parse(dataDateLayout, report.CoverageStart)
	if err != nil {
		return "", fmt.Errorf("update report %q: %w", report.Slug, err)
	}
	return parsed.Format("2 Jan"), nil
}

// milestonesStyle is the timeline's own stylesheet. It is the one page whose
// layout no shared rule covers, so the rules travel with the page that needs
// them rather than growing site.css for a single reader.
const milestonesStyle = `        <style>
            main.has-page-sidebar:has(> .tl-overview) {
                display: block;
                width: min(72rem, calc(100% - 2rem));
                max-width: 72rem;
            }
            .tl-overview { margin: 0 0 1rem; }
            .tl-overview .journey-hero {
                padding: 1.25rem 0;
                margin-bottom: 0.8rem;
                min-height: 0;
            }
            .tl-overview .journey-hero h1 {
                margin: 0;
                font-size: clamp(1.8rem, 3.2vw, 2.5rem);
                color: var(--hero-text);
                background: none;
                -webkit-text-fill-color: currentColor;
            }
            .tl-overview .journey-hero p {
                margin-top: 0.45rem;
                max-width: 52rem;
                font-size: 1rem;
                line-height: 1.5;
            }
            .tl-toolbar {
                display: flex;
                flex-wrap: wrap;
                align-items: center;
                gap: 0.5rem 1rem;
                margin-bottom: 0.5rem;
                font-size: 0.82rem;
                color: var(--muted);
            }
            .tl-toolbar p { margin: 0; }
            .tl-overview .legend { margin: 0; gap: 0.4rem; }
            .tl-timeline {
                display: grid;
                grid-template-columns: repeat(2, minmax(0, 1fr));
                align-items: start;
                gap: 1rem;
            }
            .tl-card {
                min-width: 0;
                padding: 1rem 1.15rem;
                background: var(--bg-soft);
                border: 1px solid var(--line);
                border-radius: 12px;
            }
            .tl-month-title { margin: 0 0 0.8rem; font-size: 1.2rem; scroll-margin-top: 6rem; }
            .tl-section-title {
                margin: 0 0 0.5rem;
                font-size: 0.75rem;
                text-transform: uppercase;
                letter-spacing: 0.06em;
                color: var(--muted);
            }
            .tl-points {
                list-style: none;
                margin: 0;
                padding: 0;
                display: grid;
                gap: 0.5rem;
            }
            .tl-item {
                display: flex;
                flex-wrap: wrap;
                align-items: baseline;
                gap: 0.3rem 0.75rem;
                border-left: 3px solid var(--acc, var(--line-strong));
                padding-left: 0.75rem;
            }
            .tl-item.filtered-out { display: none; }
            .tl-title { font-weight: 600; }
            .tl-cat {
                font-size: 0.68rem;
                font-weight: 700;
                letter-spacing: 0.06em;
                text-transform: uppercase;
                color: var(--acc-deep, var(--muted));
            }
            .tl-no-landmark { margin: 0; color: var(--muted); }
            .tl-reports {
                margin-top: 1rem;
                padding-top: 0.8rem;
                border-top: 1px solid color-mix(in srgb, var(--line-strong) 60%, var(--text));
                display: flex;
                flex-wrap: wrap;
                align-items: baseline;
                gap: 0.5rem 1rem;
            }
            .tl-reports-label { font-size: 0.75rem; color: var(--muted); }
            .tl-link {
                font-size: 0.85rem;
                font-weight: 600;
                text-decoration: none;
            }
            .tl-link:hover { text-decoration: underline; }
            main.has-page-sidebar:has(> .tl-overview) > .page-sidebar {
                position: static;
                top: auto;
                width: auto;
                max-width: none;
                max-height: none;
                margin: 1.25rem 0 0;
                overflow: visible;
            }
            main.has-page-sidebar:has(> .tl-overview) .page-sidebar-nav {
                grid-template-columns: repeat(2, minmax(0, 1fr));
                align-items: start;
                gap: 1.5rem;
            }
            @media (max-width: 760px) {
                .tl-timeline { grid-template-columns: minmax(0, 1fr); }
                .tl-card { padding: 1rem; }
                main.has-page-sidebar:has(> .tl-overview) .page-sidebar-nav {
                    grid-template-columns: minmax(0, 1fr);
                }
            }
        </style>
`

// renderMilestones publishes the timeline page and its mirror.
func renderMilestones(paths Paths) ([]string, error) {
	var data milestoneData
	if err := readSourceJSON(paths.Source, milestonesDataFile, &data); err != nil {
		return nil, err
	}
	if data.Intro == "" {
		return nil, fmt.Errorf("data/%s states no intro", milestonesDataFile)
	}
	vocabulary, err := loadTopicVocabulary(paths.Source)
	if err != nil {
		return nil, err
	}
	reports, err := loadChangeWeeks(paths.Source, vocabulary)
	if err != nil {
		return nil, err
	}
	months, err := groupMilestones(data.Milestones, reports)
	if err != nil {
		return nil, err
	}
	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}

	description := "Landmark features in Ze's development, newest to oldest, with links to every update report."
	shell := pageShell{
		Title:       "Milestones - Ze",
		Description: description,
		Root:        milestonesRoot,
		Path:        milestonesDest,
		ExtraHead:   milestonesStyle,
		Sidebar:     pageSidebar(milestonesRoot, milestonesDest, links),
	}
	body, err := milestonesBody(data, months)
	if err != nil {
		return nil, err
	}
	mirror, err := milestonesMirror(data, months)
	if err != nil {
		return nil, err
	}
	if err := writePublishedPage(paths.Output, milestonesDest, shell.render(body), mirror); err != nil {
		return nil, err
	}
	return []string{milestonesRoute}, nil
}

// milestonesBody renders the page under <main>: the hero and its filter legend,
// then one card per month, newest first.
func milestonesBody(data milestoneData, months []milestoneMonth) (string, error) {
	var body textbuf.Buffer
	body.Str("            <section class=\"tl-overview\" aria-labelledby=\"milestones-title\">\n")
	body.Str("                <div class=\"section-head journey-hero reveal\">\n")
	body.Str("                    <h1 id=\"milestones-title\">Milestones</h1>\n")
	body.Str("                    <p>").Str(html.EscapeString(data.Intro)).Str("</p>\n")
	body.Str("                </div>\n")
	body.Str("                <div class=\"tl-toolbar\"><span>").Int(int64(len(data.Milestones))).
		Str(" milestones</span><p>Select again to clear.</p>\n")
	body.Str("                </div>\n")
	body.Str("                <div class=\"legend reveal\" role=\"group\" aria-label=\"Filter milestones by category\">\n")
	for _, category := range legendCategories {
		body.Str("                    <button class=\"cat-").Str(category).Str("\" data-cat=\"").Str(category).
			Str("\" aria-pressed=\"false\">").Str(html.EscapeString(categoryLabel(category))).Str("</button>\n")
	}
	body.Str("                </div>\n")
	body.Str("            </section>\n\n")

	body.Str("            <section class=\"tl-timeline reveal\" aria-label=\"Milestone timeline\">\n")
	for _, month := range months {
		card, err := milestoneMonthHTML(month)
		if err != nil {
			return "", err
		}
		body.Str(card)
	}
	body.Str("            </section>\n")
	return body.String(), nil
}

// milestoneMonthHTML renders the month's concise overview and report footer.
func milestoneMonthHTML(month milestoneMonth) (string, error) {
	var out textbuf.Buffer
	out.Str("                <article class=\"tl-card tl-month\" data-month=\"").Str(month.Date).
		Str("\" aria-labelledby=\"month-").Str(month.Date).Str("\">\n")
	out.Str("                    <h2 class=\"tl-month-title\" id=\"month-").Str(month.Date).
		Str("\"><time datetime=\"").Str(month.Date).Str("\">").Str(month.Label).Str("</time></h2>\n")
	out.Str("                    <h3 class=\"tl-section-title\">Key points</h3>\n")
	if len(month.Items) == 0 {
		out.Str("                    <p class=\"tl-no-landmark\">No milestone recorded for this month.</p>\n")
	}
	if len(month.Items) > 0 {
		out.Str("                    <ul class=\"tl-points\">\n")
		for _, item := range month.Items {
			category := html.EscapeString(item.Category)
			out.Str("                        <li class=\"tl-item cat-").Str(category).
				Str("\" data-cat=\"").Str(category).Str("\"><span class=\"tl-title\">").
				Str(html.EscapeString(item.Title)).Str("</span><span class=\"tl-cat\">").
				Str(html.EscapeString(strings.ToLower(categoryLabel(item.Category)))).Str("</span></li>\n")
		}
		out.Str("                    </ul>\n")
	}
	if len(month.Reports) > 0 {
		out.Str("                    <footer class=\"tl-reports\"><span class=\"tl-reports-label\">Update reports</span>\n")
		for i := range month.Reports {
			report := &month.Reports[i]
			label, err := milestoneReportLabel(report)
			if err != nil {
				return "", err
			}
			out.Str("                        <a class=\"tl-link\" href=\"../changes/").Str(html.EscapeString(report.Slug)).
				Str("/\" title=\"").Str(html.EscapeString(report.label())).Str("\" aria-label=\"Update report ").
				Str(html.EscapeString(report.label())).Str("\">").Str(label).Str("</a>\n")
		}
		out.Str("                    </footer>\n")
	}
	out.Str("                </article>\n")
	return out.String(), nil
}

// milestonesMirror uses the same monthly groups and concise key points as HTML.
func milestonesMirror(data milestoneData, months []milestoneMonth) (string, error) {
	var mirror textbuf.Buffer
	mirror.Str("# Milestones\n\n")
	mirror.Str(data.Intro).Str("\n\n")
	for _, month := range months {
		mirror.Str("## ").Str(month.Label).Str("\n\n### Key points\n\n")
		if len(month.Items) == 0 {
			mirror.Str("No milestone recorded for this month.\n")
		}
		for _, item := range month.Items {
			mirror.Str("- ").Str(item.Title).Str(" (").Str(strings.ToLower(categoryLabel(item.Category))).Str(")\n")
		}
		if len(month.Reports) > 0 {
			mirror.Str("\n### Update reports\n\n")
			for i := range month.Reports {
				report := &month.Reports[i]
				label, err := milestoneReportLabel(report)
				if err != nil {
					return "", err
				}
				mirror.Str("- [").Str(label).Str("](../changes/").Str(report.Slug).Str("/)\n")
			}
		}
		mirror.Byte('\n')
	}
	return strings.TrimSpace(mirror.String()) + "\n", nil
}

// Where the talks listing reads and writes.
//
// This producer owns the LISTING alone. Every talks/<slug>/ deck is authored,
// bundled by refreshTalks, and frozen: the retired build excluded any talks/
// path whose second segment is not index.html from every pass it ran, and the
// listing is the one page that exclusion lets through.
const (
	talksDataFile  = "talks.json"
	talksDirectory = "talks"
	talksDest      = talksDirectory + "/" + pageIndexFile
	talksRoot      = "../"
	talksRoute     = "/" + talksDirectory + "/"
)

// talkData is data/talks.json: one entry for each presentation, in whatever
// order the file states. The page sorts them.
type talkData struct {
	Talks []talkEntry `json:"talks"`
}

// talkEntry is one presentation. Slug names its deck directory, which this
// producer links and never writes.
type talkEntry struct {
	Slug  string `json:"slug"`
	Venue string `json:"venue"`
	Title string `json:"title"`
	Date  string `json:"date"`
}

// renderTalkIndex publishes the talks listing and its mirror.
func renderTalkIndex(paths Paths) ([]string, error) {
	var data talkData
	if err := readSourceJSON(paths.Source, talksDataFile, &data); err != nil {
		return nil, err
	}
	for _, talk := range data.Talks {
		if talk.Slug == "" || talk.Venue == "" || talk.Title == "" {
			return nil, fmt.Errorf("data/%s: a talk states no slug, venue or title", talksDataFile)
		}
		if _, err := time.Parse(dataDateLayout, talk.Date); err != nil {
			return nil, fmt.Errorf("data/%s: talk %q states date %q: %w",
				talksDataFile, talk.Title, talk.Date, err)
		}
	}

	// Newest first, and stable so two talks on one date keep the file's order.
	talks := append([]talkEntry{}, data.Talks...)
	sort.SliceStable(talks, func(left, right int) bool { return talks[left].Date > talks[right].Date })

	shell := pageShell{
		Title:       "Talks - Ze",
		Description: "Talks and presentations about Ze.",
		Root:        talksRoot,
		Path:        talksDest,
	}
	body, err := talksBody(talks)
	if err != nil {
		return nil, err
	}
	mirror, err := talksMirror(talks)
	if err != nil {
		return nil, err
	}
	if err := writePublishedPage(paths.Output, talksDest, shell.render(body), mirror); err != nil {
		return nil, err
	}
	return []string{talksRoute}, nil
}

// talksBody renders the listing under <main>: one card for each talk, newest
// first, each linking its deck and the standalone download beside it.
func talksBody(talks []talkEntry) (string, error) {
	var body textbuf.Buffer
	body.Str("            <section id=\"talks\" aria-labelledby=\"talks-title\">\n")
	body.Str(pageHero("Talks and presentations.", "Sharing Ze with the community.",
		journeyCommunity, ` id="talks-title"`, heroClasses)).Byte('\n')
	body.Str("                <div class=\"audience reveal\">\n")
	for _, talk := range talks {
		date, err := displayDate(talk.Date)
		if err != nil {
			return "", fmt.Errorf("talk %q: %w", talk.Title, err)
		}
		slug := html.EscapeString(talk.Slug)
		body.Str("                    <article class=\"audience-card\">\n")
		body.Str("                        <a href=\"").Str(slug).Str("/\" class=\"talk-link\">\n")
		body.Str("                            <h3>").Str(html.EscapeString(talk.Venue)).Str("</h3>\n")
		body.Str("                            <p>").Str(html.EscapeString(talk.Title)).Str("</p>\n")
		body.Str("                            <p class=\"talk-date\">").Str(date).Str("</p>\n")
		body.Str("                        </a>\n")
		body.Str("                        <p class=\"talk-alt\"><a href=\"").Str(slug).
			Str("/index-inlined.html\" download>Download standalone HTML deck</a></p>\n")
		body.Str("                    </article>\n")
	}
	body.Str("                </div>\n")
	body.Str("            </section>\n")
	return body.String(), nil
}

// talksMirror renders the Markdown sibling. Its links are absolute, because a
// reader reaches a mirror from anywhere.
func talksMirror(talks []talkEntry) (string, error) {
	var mirror textbuf.Buffer
	mirror.Str("# Talks and presentations.\n\nSharing Ze with the community.\n\n")
	for _, talk := range talks {
		date, err := displayDate(talk.Date)
		if err != nil {
			return "", fmt.Errorf("talk %q: %w", talk.Title, err)
		}
		mirror.Str("## ").Str(talk.Venue).Str("\n\n")
		mirror.Str(talk.Title).Str(" -- ").Str(date).Str("\n\n")
		mirror.Str("[Watch](").Str(siteBase).Str("talks/").Str(talk.Slug).Str("/)\n")
		mirror.Str("[Download standalone HTML deck](").Str(siteBase).Str("talks/").Str(talk.Slug).
			Str("/index-inlined.html)\n\n")
	}
	return strings.TrimSpace(mirror.String()) + "\n", nil
}
