// Design: website/AI.md -- a comparison is an entry page and one page for each section
// Overview: comparison.go -- checks the data and renders the tables these pages hold
// Related: docsmanifest.go -- comparePages, the one declaration of the pages and their order
// Related: docs.go -- renders each page this file assembles
package site

import (
	"errors"
	"fmt"
	"html"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// comparisonOverview labels the entry page in the row that links the
	// pages of its comparison.
	comparisonOverview = "Overview"
	comparisonReviewID = "review"
	// comparisonHere marks the comparison a section page belongs to, for aria-current.
	comparisonHere = "true"

	// These marks divide a page for layout: the links and the picture take the
	// full width, and the text takes the reading layout. Neither is published.
	comparisonTextMark = "<!-- comparison-text -->"
	comparisonEndMark  = "<!-- comparison-end -->"

	comparisonNotice = `<p><b>AI wrote this comparison.</b> We apologise for any mistakes. ` + //nolint:misspell // the owner approved this British spelling
		`<a href="` + repositoryURL + `/issues">Report one</a> and we will correct it. ` +
		`Ze is pre-release: a yes for Ze means the feature exists, not that production use has proven it.</p>`

	comparisonFilter = `<div class="compare-tools" data-compare-filter>
  <label class="compare-field">Find in this page
    <input type="search" data-compare-search autocomplete="off" placeholder="a feature, a product or a word" />
  </label>
  <p class="compare-status" data-compare-status aria-live="polite"></p>
</div>`
)

var comparisonMarker = regexp.MustCompile(`<!-- comparison:([a-z0-9][a-z0-9_-]*) -->`)

// comparisonSource is one page of a comparison and the text its author wrote.
type comparisonSource struct {
	page sitePage
	text string
}

// comparisonDraft is one page while its comparison is put together.
type comparisonDraft struct {
	page  sitePage
	title string
	// lead is the paragraph under the title. Only the entry page writes one: a
	// section page states the size of its first table there.
	lead string
	text string
	// tables are the tables the text places, in reading order.
	tables []string
	// holds are the ids of the page's headings.
	holds []string
	// earlier are the ids of the headings on the pages before this one.
	earlier map[string]bool
}

// comparisonView is one assembled page.
type comparisonView struct {
	title    string
	markdown string
	// earlier are the heading ids this page leaves to the pages before it, so
	// one id names one heading of the whole comparison. An address written when
	// the comparison was a single page keeps its meaning.
	earlier map[string]bool
	// section says the page holds one section rather than the entry.
	section bool
}

// comparisonFamily answers the pages of one comparison in their declared
// order. The first one is the entry.
func comparisonFamily(pages []sitePage, name string) []sitePage {
	var family []sitePage
	for index := range pages {
		if pages[index].Comparison == name {
			family = append(family, pages[index])
		}
	}
	return family
}

// comparisonEntries answers the entry page of each comparison, in order.
func comparisonEntries(pages []sitePage) []sitePage {
	var entries []sitePage
	seen := map[string]bool{"": true}
	for index := range pages {
		if name := pages[index].Comparison; !seen[name] {
			seen[name] = true
			entries = append(entries, pages[index])
		}
	}
	return entries
}

// draftComparison reads the title, the text and the heading ids of each page.
func draftComparison(sources []comparisonSource) ([]comparisonDraft, error) {
	if len(sources) == 0 {
		return nil, errors.New("comparePages names no page for this comparison")
	}
	earlier := map[string]bool{}
	drafts := make([]comparisonDraft, len(sources))
	for index := range sources {
		source := &sources[index]
		draft := &drafts[index]
		opening, text, _ := strings.Cut(source.text, "\n\n")
		title, titled := strings.CutPrefix(opening, "# ")
		if !titled {
			return nil, fmt.Errorf("%s: open the page with a # title and a blank line", source.page.Source)
		}
		*draft = comparisonDraft{page: source.page, title: title, text: text, earlier: maps.Clone(earlier)}
		if index == 0 {
			draft.lead, draft.text, _ = strings.Cut(text, "\n\n")
		}
		_, headings, err := renderMarkdownAfter([]byte(source.text), draft.earlier)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", source.page.Source, err)
		}
		for _, heading := range headings {
			earlier[heading.ID] = true
			draft.holds = append(draft.holds, heading.ID)
		}
	}
	return drafts, nil
}

// placeComparisonTables finds the page of every table. A table with no page
// would disappear from the website, and one with two would give its picture and
// its links two answers.
func placeComparisonTables(drafts []comparisonDraft, tables []comparisonTableData) error {
	pages := map[string][]string{}
	for index := range drafts {
		draft := &drafts[index]
		for _, marker := range comparisonMarker.FindAllStringSubmatch(draft.text, -1) {
			pages[marker[1]] = append(pages[marker[1]], draft.page.Source)
			if marker[1] != comparisonReviewID {
				draft.tables = append(draft.tables, marker[1])
			}
		}
		if index > 0 && len(draft.tables) == 0 {
			return fmt.Errorf("%s places no table, and a section page opens with one", draft.page.Source)
		}
	}
	if !slices.Equal(pages[comparisonReviewID], []string{drafts[0].page.Source}) {
		return fmt.Errorf("place %s once, in %s", reviewMarker, drafts[0].page.Source)
	}
	delete(pages, comparisonReviewID)
	for index := range tables {
		id := tables[index].ID
		if !comparisonKey.MatchString(id) {
			return fmt.Errorf("invalid table id %q", id)
		}
		switch places := pages[id]; len(places) {
		case 0:
			return fmt.Errorf("table %q has no page: place <!-- comparison:%s --> in one page of the comparison", id, id)
		case 1:
			delete(pages, id)
		default:
			return fmt.Errorf("table %q is placed %d times, in %s: keep one marker", id, len(places), strings.Join(places, " and "))
		}
	}
	if unknown := slices.Sorted(maps.Keys(pages)); len(unknown) > 0 {
		return fmt.Errorf("%s places table %q, which the data does not hold", pages[unknown[0]][0], unknown[0])
	}
	return nil
}

// comparisonChrome is what the pages of one comparison share.
type comparisonChrome struct {
	drafts []comparisonDraft
	// entries are the entry pages of every comparison.
	entries []sitePage
	name    string
	// reviewed is the date of the last review, as a reader sees it.
	reviewed string
	tables   map[string]*comparisonTableData
	products map[string]comparisonProduct
}

// assemble answers the Markdown of one page, with its tables still marked.
func (chrome *comparisonChrome) assemble(index int) string {
	draft := &chrome.drafts[index]
	sections := len(chrome.drafts) > 1
	var page textbuf.Buffer
	page.Str("# ").Str(draft.title).Str("\n\n")
	if index == 0 {
		page.Str(draft.lead)
	} else {
		first := chrome.tables[draft.tables[0]]
		page.Int(int64(len(first.Rows))).Str(" entries across ").Int(int64(len(first.Products))).
			Str(" products, each with a source or an explanation.")
	}
	page.Str("\n\n").Str(chrome.entryRow(&draft.page))
	if sections {
		page.Str("\n\n").Str(chrome.sectionRow(index))
	}
	page.Str("\n\n<div class=\"cmp-notice\">").Str(comparisonNotice).Str(chrome.models(draft)).Str("</div>")
	if sections {
		page.Str("\n\n").Str(`<div class="comparison-picture" data-comparison-picture`)
		if index > 0 {
			page.Str(`="`).Str(draft.tables[0]).Byte('"')
		}
		page.Str("></div>")
	}
	page.Str("\n\n").Str(comparisonTextMark).Str("\n\n")
	if index == 0 {
		before, after, _ := strings.Cut(draft.text, reviewMarker)
		return page.Str(before).Str(chrome.review(&draft.page)).
			Str("\n\nHover over a finding or select its info button for the review date, the sources and any explanation. ").
			Str("The CSV includes review dates where available. A blank date means no individual review was recorded. ").
			Str("Project links give background.\n\n").
			Str(strings.TrimLeft(after, " \n")).String()
	}
	return page.Str(comparisonFilter).Str("\n\n").Str(strings.TrimSpace(draft.text)).
		Str("\n\n").Str(chrome.review(&draft.page)).
		Str("\n\n").Str(comparisonEndMark).Str("\n\n").Str(chrome.turn(index)).String()
}

// models says how each product of a page works, for the products that state it.
// Without it a Yes reads the same for a router that implements a protocol and
// one that configures another program.
func (chrome *comparisonChrome) models(draft *comparisonDraft) string {
	var list textbuf.Buffer
	seen := map[string]bool{}
	for _, table := range draft.tables {
		for _, key := range chrome.tables[table].Products {
			model := chrome.products[key].Model
			if seen[key] {
				continue
			}
			if model == "" {
				continue
			}
			seen[key] = true
			list.Str("<li><b>").Str(html.EscapeString(chrome.products[key].Name)).Str("</b> ").Str(html.EscapeString(model)).Str("</li>")
		}
	}
	if len(seen) == 0 {
		return ""
	}
	return `<ul class="cmp-models">` + list.String() + "</ul>"
}

// review states the review date and links the downloads. The picture reads
// the JSON this line links, so every page of a comparison carries it.
func (chrome *comparisonChrome) review(page *sitePage) string {
	prefix := page.root() + comparisonDirectory + chrome.name
	return "**Last reviewed " + chrome.reviewed + ".** [Download CSV](" + prefix + ".csv) · [Download JSON](" + prefix + ".json)"
}

// entryRow links the comparisons to each other.
func (chrome *comparisonChrome) entryRow(from *sitePage) string {
	var row textbuf.Buffer
	row.Str(`<nav class="cmp-tabs sets" aria-label="Comparisons">`)
	for index := range chrome.entries {
		entry := &chrome.entries[index]
		current := ""
		if entry.Comparison == from.Comparison {
			current = comparisonHere
		}
		if entry.Dest == from.Dest {
			current = "page"
		}
		row.Str("\n").Str(comparisonLink(from, entry, entry.Tab, current, ""))
	}
	return row.Str("\n</nav>").String()
}

// sectionRow links the pages of this comparison. Each link names the tables
// and the headings its page holds, which is what the picture's script reads to
// link a section title and to send on an address of the former single page.
func (chrome *comparisonChrome) sectionRow(at int) string {
	from := &chrome.drafts[at].page
	var row textbuf.Buffer
	row.Str(`<nav class="cmp-tabs parts" aria-label="Sections of this comparison">`)
	for index := range chrome.drafts {
		draft := &chrome.drafts[index]
		label, holds, current := comparisonOverview, "", ""
		if index > 0 {
			label = draft.page.Tab
			holds = ` data-tables="` + strings.Join(draft.tables, " ") + `" data-holds="` + strings.Join(draft.holds, " ") + `"`
		}
		if index == at {
			current = "page"
		}
		row.Str("\n").Str(comparisonLink(from, &draft.page, label, current, holds))
	}
	return row.Str("\n</nav>").String()
}

// turn links the page before and the page after one section.
func (chrome *comparisonChrome) turn(at int) string {
	from := &chrome.drafts[at].page
	step := func(word string, to int) string {
		title := comparisonOverview
		if to > 0 {
			title = chrome.drafts[to].title
		}
		return "\n" + `<a href="` + comparisonHref(from, &chrome.drafts[to].page) + `"><small>` + word + "</small> " + html.EscapeString(title) + "</a>"
	}
	links := step("Previous", at-1)
	if at+1 < len(chrome.drafts) {
		links += step("Next", at+1)
	} else {
		links += step("Back to", 0)
	}
	return `<nav class="cmp-turn" aria-label="Previous and next section">` + links + "\n</nav>"
}

// comparisonLink answers one link of a row. current is the aria-current value,
// or empty for a page the reader is not on.
func comparisonLink(from, to *sitePage, label, current, attributes string) string {
	if current != "" {
		attributes += ` aria-current="` + current + `"`
	}
	return `<a href="` + comparisonHref(from, to) + `"` + attributes + ">" + html.EscapeString(label) + "</a>"
}

func comparisonHref(from, to *sitePage) string {
	return relativeRoute(to.destinationDirectory(), from.destinationDirectory()) + "/"
}

// layout arranges a rendered page whose title already has its hero. The entry
// keeps the contents list beside its text. A section is short and mostly
// tables, so its text takes the whole width.
func (view *comparisonView) layout(body, contents string) (string, error) {
	top, text, marked := strings.Cut(body, comparisonTextMark)
	if !marked {
		return "", errors.New("the rendered comparison lost the mark before its text")
	}
	if !view.section {
		return top + docReadingLayout(contents, text), nil
	}
	text, turn, marked := strings.Cut(text, comparisonEndMark)
	if !marked {
		return "", errors.New("the rendered comparison lost the mark after its text")
	}
	return top + `<div class="doc-body">` + text + "</div>\n" + turn, nil
}
