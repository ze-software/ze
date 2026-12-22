// Design: website/AI.md -- the site searches itself in the reader's browser
// Detail: the index has a record per page and per guide or configuration section.
// Related: config.go publishes the configuration tree this file indexes section by section.
package site

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The search page and its index are written together, after every page
// producer, because the index is a walk over the Markdown mirror of every
// published page.
func init() {
	registerDerivedProducer(Producer{Name: "search", Render: renderSearch})
}

// Where the search page and its index are published, and how far the page sits
// from the site root.
const (
	searchDirectory = "search"
	searchDest      = searchDirectory + "/" + pageIndexFile
	searchRoot      = "../"
	searchIndexFile = "data/search-index.json"
	searchTitle     = "Search - Ze"
	searchLead      = "Search across all of Ze's documentation and pages. Everything runs in " +
		"your browser: nothing you type is sent anywhere."
	searchDescription = "Search across all of Ze's documentation and pages, in your browser."
)

// searchBodyCap bounds one page's indexed body, and searchConfigBodyCap bounds
// one configuration section's.
//
// The browser downloads the whole index. Keep ordinary page previews short.
// Guide sections get their own records. Configuration sections list names
// first so their larger cap trims only prose.
const (
	searchBodyCap       = 8000
	searchBulkBodyCap   = 1600
	searchConfigBodyCap = 12000
)

// searchBodyLimit answers the body rune cap for one published directory.
// The many generated RFC and command detail pages get shorter excerpts.
func searchBodyLimit(directory string) int {
	if strings.HasPrefix(directory, "quality/rfc-compliance/") && directory != "quality/rfc-compliance/profiles" {
		return searchBulkBodyCap
	}
	if strings.HasPrefix(directory, equivalentsDirectory+"/") {
		return searchBulkBodyCap
	}
	return searchBodyCap
}

// configurationReferenceDirectory is indexed directly from the published schema.
//
// Its Markdown mirror is a single dump of the whole YANG tree, well past the
// page cap, so one capped record buried every configuration term in it: a
// search for a section name found nothing. Each section is indexed instead,
// deep-linked to the hash the in-page explorer routes on.
const configurationReferenceDirectory = "reference/configuration"

// searchRecord is one entry of the browser's index.
//
// The field order is published: the file is one record per line so a content
// change reads as a changed line rather than as a replaced file, and a struct
// states an order where a map states none. Title and DisplayTitle carry one
// value each because the page's script reads the display pair and the matcher
// reads the other.
type searchRecord struct {
	Title          string `json:"title"`
	DisplayTitle   string `json:"displayTitle"`
	URL            string `json:"url"`
	Section        string `json:"section"`
	DisplaySection string `json:"displaySection"`
	Text           string `json:"text"`
}

// newSearchRecord keeps the configuration index's existing inline-Markdown
// normalization for its title and section metadata.
func newSearchRecord(title, url, section, text string) searchRecord {
	title = stripMarkdown(title)
	section = stripMarkdown(section)
	return searchRecord{
		Title: title, DisplayTitle: title,
		URL:     url,
		Section: section, DisplaySection: section,
		Text: text,
	}
}

// renderSearch publishes the search page, its mirror and the index the page
// reads, and answers the one route it writes.
//
// The page is written BEFORE the walk, so the search page is in its own index.
// The retired renderer wrote it after, and the record for it existed only
// because the previous artifact seeded the mirror back in.
func renderSearch(paths Paths) ([]string, error) {
	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}
	if err := writeSearchPage(paths.Output, links); err != nil {
		return nil, err
	}
	records, err := searchRecords(paths.Output)
	if err != nil {
		return nil, err
	}
	if err := writeNamedArtifact(paths.Output, searchIndexFile, searchIndexJSON(records)); err != nil {
		return nil, err
	}
	return []string{"/" + searchDirectory + "/"}, nil
}

// writeSearchPage publishes the search page and the Markdown mirror beside it.
func writeSearchPage(output string, links pageLinks) error {
	var body textbuf.Buffer
	body.Reset().Str(`            <section class="md-content reveal" aria-labelledby="search-title">`).Byte('\n')
	body.Str(pageHero("Search", searchLead, "Site search", ` id="search-title"`, heroClasses)).Byte('\n')
	body.Str(`                <div class="cli-search-wrap">`).Byte('\n')
	body.Str(`                    <input id="site-search" type="search" autocomplete="off"`).Byte('\n')
	body.Str(`                        autofocus aria-label="Search the site"`).Byte('\n')
	body.Str(`                        placeholder="Search the site `).
		Str(`(e.g. flowspec, quickstart, RPKI, exabgp)..." />`).Byte('\n')
	body.Str("                </div>\n")
	body.Str(`                <p id="search-status" class="search-status" aria-live="polite"></p>`).Byte('\n')
	body.Str(`                <ol id="search-results" class="search-results"></ol>`).Byte('\n')
	body.Str(`                <noscript><p>JavaScript is disabled. Browse from the `).
		Str(`<a href="`).Str(searchRoot).Str(`docs/">documentation hub</a> instead.</p></noscript>`).Byte('\n')
	body.Str("            </section>\n")

	shell := pageShell{
		Title:       searchTitle,
		Description: searchDescription,
		Root:        searchRoot,
		Path:        searchDest,
		Sidebar:     pageSidebar(searchRoot, searchDirectory+"/", links),
	}
	return writePublishedPage(output, searchDest, shell.render(body.String()), searchMirror())
}

// searchMirror is the search page as a reader without JavaScript reads it: what
// the page does, what it reads, and where to go instead.
func searchMirror() string {
	return "# Search\n\nSearch across all of Ze's documentation and pages. This page runs the " +
		"search in your browser against [" + searchIndexFile + "](" + searchRoot + searchIndexFile + "), " +
		"a JSON index of every page's Markdown mirror. It needs JavaScript; with it " +
		"off, browse from the [documentation hub](" + searchRoot + "docs/) instead.\n"
}

// searchRecords answers every record of the index, ordered by URL.
//
// The walk order is the artifact's own path order and the sort is STABLE, so
// two records sharing a URL keep the order they were discovered in. The sort
// alone does not decide the file, which is why the walk is sorted first.
func searchRecords(output string) ([]searchRecord, error) {
	records, err := pageSearchRecords(output)
	if err != nil {
		return nil, err
	}
	configRecords, err := configSearchRecords(output)
	if err != nil {
		return nil, err
	}
	records = append(records, configRecords...)
	sortSearchRecords(records)
	return records, nil
}

// sortSearchRecords orders one index by URL and keeps the order two records
// sharing one URL were discovered in.
//
// The sort is STABLE because the discovery it orders is already sorted: the
// page mirrors arrive in path order and the configuration sections in name
// order. A tie is therefore an order the walk STATES, and sort.Slice would
// discard it for whatever partition its pivots chose.
func sortSearchRecords(records []searchRecord) {
	sort.SliceStable(records, func(left, right int) bool { return records[left].URL < records[right].URL })
}

// pageSearchRecords indexes each published Markdown mirror and guide section.
func pageSearchRecords(output string) ([]searchRecord, error) {
	var mirrors []string
	err := filepath.WalkDir(output, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			relative, relErr := filepath.Rel(output, path)
			if relErr != nil {
				return relErr
			}
			name := filepath.ToSlash(relative)
			if unpublishedDirectories[name] {
				return filepath.SkipDir
			}
			if isReleaseDirectory(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() != pageMirrorFile {
			return nil
		}
		relative, relErr := filepath.Rel(output, path)
		if relErr != nil {
			return relErr
		}
		mirrors = append(mirrors, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(mirrors)

	// The configuration reference is indexed by section (configSearchRecords).
	mirrors = slices.DeleteFunc(mirrors, func(mirror string) bool {
		return searchDirectoryOf(mirror) == configurationReferenceDirectory
	})

	// Every mirror is rendered whole to read its text, and each one is
	// independent of the others. Each record keeps the place of its mirror, so
	// the order is the sorted one.
	records := make([][]searchRecord, len(mirrors))
	if err := inParallel(len(mirrors), func(index int) error {
		page, err := mirrorSearchRecords(output, mirrors[index])
		records[index] = page
		return err
	}); err != nil {
		return nil, err
	}
	return slices.Concat(records...), nil
}

// Search labels, excerpt limits and the configuration exception use the
// logical directory. Only the result URL carries the documentation version.
func searchDirectoryOf(mirror string) string {
	directory := strings.TrimSuffix(mirror, pageMirrorFile)
	return strings.Trim(logicalRoute("/"+directory), "/")
}

// mirrorSearchRecords keeps the page itself searchable even when a query
// spans sections. Individual guide results land directly on the matching task.
func mirrorSearchRecords(output, mirror string) ([]searchRecord, error) {
	directory := searchDirectoryOf(mirror)
	path := filepath.Join(output, filepath.FromSlash(mirror))
	content, err := os.ReadFile(path) //nolint:gosec // the artifact this build just wrote
	if err != nil {
		return nil, err
	}
	title, err := searchMirrorText(searchTitleOf(string(content), directory))
	if err != nil {
		return nil, fmt.Errorf("search mirror %s title: %w", mirror, err)
	}
	markup, headings, err := renderMarkdown(content)
	if err != nil {
		return nil, fmt.Errorf("render search mirror %s: %w", mirror, err)
	}
	body, err := searchHTMLText(markup)
	if err != nil {
		return nil, fmt.Errorf("search mirror %s body: %w", mirror, err)
	}
	section := stripMarkdown(searchSectionOf(directory))
	page := searchRecord{
		Title: title, DisplayTitle: title,
		URL:     searchURLOf(directory),
		Section: section, DisplaySection: section,
		Text: capRunes(body, searchBodyLimit(directory)),
	}
	// Command schemas can fill the whole excerpt before the first vendor
	// command. Keep the actual mappings even for those long schemas.
	if strings.HasPrefix(directory, equivalentsDirectory+"/") {
		if before, mappings, found := strings.Cut(body, "Vendor equivalents "); found {
			page.Text = strings.TrimSpace(capRunes(before, searchBulkBodyCap)) + " Vendor equivalents " + mappings
		}
	}
	if !strings.HasPrefix(directory+"/", guideDirectory) {
		return []searchRecord{page}, nil
	}
	if !slices.ContainsFunc(headings, func(h docHeading) bool { return h.Level >= 2 }) {
		return []searchRecord{page}, nil
	}
	return guideSearchRecords(filepath.Join(filepath.Dir(path), pageIndexFile), page)
}

// guideSearchRecords takes its targets from the published reading body.
// The mirror can contain extra headings for sidebar links that have no
// matching anchor. The outline and sidebar must not pollute the results.
func guideSearchRecords(path string, page searchRecord) ([]searchRecord, error) {
	content, err := os.ReadFile(path) //nolint:gosec // the guide beside the published mirror
	if err != nil {
		return nil, err
	}
	doc, err := xhtml.Parse(bytes.NewReader(content))
	if err != nil {
		return nil, fmt.Errorf("parse guide %s: %w", path, err)
	}
	for node := range doc.Descendants() {
		if node.Type != xhtml.ElementNode {
			continue
		}
		for _, attr := range node.Attr {
			if attr.Key != "class" {
				continue
			}
			if slices.Contains(strings.Fields(attr.Val), "doc-body") {
				return guideSectionRecords(node, page)
			}
		}
	}
	return nil, fmt.Errorf("index guide %s: missing reading body", path)
}

// guideSectionRecords reads each heading through the next one. The page
// excerpt is bounded, but each section keeps all its searchable commands.
func guideSectionRecords(body *xhtml.Node, page searchRecord) ([]searchRecord, error) {
	records := []searchRecord{page}
	var fragment bytes.Buffer
	for node := body.FirstChild; node != nil; {
		id := guideHeadingID(node)
		if id == "" {
			node = node.NextSibling
			continue
		}
		fragment.Reset()
		if err := xhtml.Render(&fragment, node); err != nil {
			return nil, fmt.Errorf("render heading %s: %w", id, err)
		}
		label, err := searchHTMLText(fragment.String())
		if err != nil {
			return nil, fmt.Errorf("read heading %s: %w", id, err)
		}
		fragment.Reset()
		node = node.NextSibling
		for node != nil && guideHeadingID(node) == "" {
			if err := xhtml.Render(&fragment, node); err != nil {
				return nil, fmt.Errorf("render section %s: %w", id, err)
			}
			node = node.NextSibling
		}
		text, err := searchHTMLText(fragment.String())
		if err != nil {
			return nil, fmt.Errorf("read section %s: %w", id, err)
		}
		records = append(records, searchRecord{
			Title: label, DisplayTitle: label,
			URL:     page.URL + "#" + id,
			Section: page.Title, DisplaySection: page.Title,
			Text: text,
		})
	}
	return records, nil
}

func guideHeadingID(node *xhtml.Node) string {
	if node.Type != xhtml.ElementNode {
		return ""
	}
	switch node.Data {
	case "h2", "h3", "h4", "h5", "h6":
		for _, attr := range node.Attr {
			if attr.Key == "id" {
				return attr.Val
			}
		}
	}
	return ""
}

// searchMirrorText reads Markdown as a reader does before the browser prints
// the index as escaped HTML. Tokenization decodes prose once and preserves the
// entity-looking text that the Markdown renderer kept literal inside code.
func searchMirrorText(markdown string) (string, error) {
	body, _, err := renderMarkdown([]byte(markdown))
	if err != nil {
		return "", err
	}
	return searchHTMLText(body)
}

func searchHTMLText(body string) (string, error) {
	var text textbuf.Buffer
	text.Reset()
	tokenizer := xhtml.NewTokenizer(strings.NewReader(body))
	skipped := ""
	for {
		switch tokenizer.Next() {
		case xhtml.ErrorToken:
			if errors.Is(tokenizer.Err(), io.EOF) {
				return strings.Join(strings.Fields(text.String()), " "), nil
			}
			return "", tokenizer.Err()
		case xhtml.TextToken:
			if skipped == "" {
				text.Write(tokenizer.Text())
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, hasAttributes := tokenizer.TagName()
			tag := string(name)
			if skipped != "" {
				continue
			}
			if tag == htmlTagScript {
				skipped = tag
				continue
			}
			if tag == htmlTagStyle {
				skipped = tag
				continue
			}
			if searchTextBoundary(tag) {
				text.Byte(' ')
			}
			if tag == htmlTagImg {
				for hasAttributes {
					var key, value []byte
					key, value, hasAttributes = tokenizer.TagAttr()
					if string(key) == "alt" {
						text.Write(value)
					}
				}
			}
		case xhtml.EndTagToken:
			name, _ := tokenizer.TagName()
			tag := string(name)
			if skipped != "" {
				if tag == skipped {
					skipped = ""
				}
				continue
			}
			if searchTextBoundary(tag) {
				text.Byte(' ')
			}
		case xhtml.CommentToken, xhtml.DoctypeToken:
			// Neither contributes reader-visible search text.
		default:
			// The tokenizer's token set is open; unknown tokens add no text.
		}
	}
}

// searchTextBoundary separates the block and table tags the Markdown renderer
// emits. Other tags are inline or transparent, so punctuation stays adjacent.
func searchTextBoundary(tag string) bool {
	switch tag {
	case "blockquote", "br", "h1", "h2", "h3", "h4", "h5", "h6", "hr",
		"li", "ol", "p", "pre", htmlTagTable, "td", "th", "tr", "ul":
		return true
	default:
		return false
	}
}

// configSearchRecords answers one record for the configuration reference and
// one for each of its top-level sections.
func configSearchRecords(output string) ([]searchRecord, error) {
	_, tree, err := readConfigTree(output)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(tree))
	for name := range tree {
		names = append(names, name)
	}
	slices.Sort(names)

	records := make([]searchRecord, 0, len(names)+1)
	url := searchURLOf(configurationReferenceDirectory)
	landing := "The complete Ze configuration as one searchable tree of sections, generated " +
		"from the YANG schema. Sections: " + strings.Join(names, ", ") + "."
	records = append(records, newSearchRecord("Configuration Reference",
		url, configurationReferenceDirectory,
		capRunes(landing, searchBodyCap)))
	for _, name := range names {
		node := tree[name]
		var heads, descriptions []string
		flattenConfigSection(&node, &heads, &descriptions)
		body := strings.Join(slices.Concat(heads, descriptions), " ")
		records = append(records, newSearchRecord(name,
			url+"#"+name, configurationReferenceDirectory,
			capRunes(body, searchConfigBodyCap)))
	}
	return records, nil
}

// flattenConfigSection collects one configuration subtree into two buckets.
//
// heads takes every node's own line and its type, which are the compact terms
// an operator searches for. descriptions takes the prose. The caller joins
// heads before descriptions, so the section cap only ever trims prose.
//
// The recursion is bounded by the depth of the YANG tree, which this build
// generated from the schema in the same checkout.
func flattenConfigSection(node *configNode, heads, descriptions *[]string) {
	*heads = append(*heads, configNodeHead(node))
	if node.Type != "" {
		*heads = append(*heads, node.Type)
	}
	if node.ShortHelp != "" {
		*descriptions = append(*descriptions, strings.Join(strings.Fields(node.ShortHelp), " "))
	}
	if node.Description != "" {
		*descriptions = append(*descriptions, strings.Join(strings.Fields(node.Description), " "))
	}
	for index := range node.Children {
		flattenConfigSection(&node.Children[index], heads, descriptions)
	}
}

// searchIndexJSON answers the published index: valid JSON, one record per line.
//
// One record per line keeps a content change to the lines that changed. A
// minified single line would make every edit read as a full-file replacement.
func searchIndexJSON(records []searchRecord) string {
	if len(records) == 0 {
		return "[]\n"
	}
	var index textbuf.Buffer
	index.Reset().Str("[\n")
	for position := range records {
		if position != 0 {
			index.Str(",\n")
		}
		index.Str(searchRecordJSON(records[position]))
	}
	index.Str("\n]\n")
	return index.String()
}

// searchRecordJSON answers one record as one compact JSON object.
//
// HTML escaping is turned off because this is a data file rather than a page:
// the encoder writes "<" for "<" by default, which would spell every angle
// bracket a configuration node's head carries as an escape a reader must decode.
func searchRecordJSON(record searchRecord) string {
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(record); err != nil {
		panic("BUG: site.searchRecordJSON: a record has no JSON encoding: " + err.Error())
	}
	return strings.TrimRight(line.String(), "\n")
}

// searchURLOf answers the site-relative URL of one page directory, empty for
// the site root.
func searchURLOf(directory string) string {
	if directory == "" || directory == "." {
		return ""
	}
	return versionPath(directory + "/")
}

// searchSectionOf answers the section a page belongs to, which is its first
// path segment, or Home for the site root.
func searchSectionOf(directory string) string {
	if directory == "" {
		return "Home"
	}
	first, _, _ := strings.Cut(directory, "/")
	return first
}

// searchTitleOf answers a page's title: its first heading, or the last segment
// of its directory when it carries none.
func searchTitleOf(mirror, directory string) string {
	if match := firstHeading.FindStringSubmatch(mirror); match != nil {
		return match[1]
	}
	if directory == "" {
		return "Ze"
	}
	return directory[strings.LastIndex(directory, "/")+1:]
}

// These passes preserve the configuration index's existing normalization of
// inline Markdown in title and section metadata. Page mirrors instead use
// searchMirrorText, which distinguishes literal prose from code content.
var (
	searchComment     = regexp.MustCompile(`(?s)<!--.*?-->`)
	searchFence       = regexp.MustCompile("(?m)^```.*$")
	searchLinkText    = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	searchHeadingMark = regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s*`)
)

// stripMarkdown normalizes configuration-index metadata: no comments or
// fences, link text without its target, no heading marks or emphasis, and one
// space between words. Its existing normalization contract remains separate
// from page mirrors' reader-visible Markdown conversion.
//
// Each pattern runs only over a text holding the literal it cannot match
// without, and the last three separator passes share one byte loop.
func stripMarkdown(text string) string {
	if strings.Contains(text, "<!--") {
		text = searchComment.ReplaceAllString(text, " ")
	}
	if strings.Contains(text, "```") {
		text = searchFence.ReplaceAllString(text, " ")
	}
	if strings.Contains(text, "](") {
		text = searchLinkText.ReplaceAllString(text, "$1")
	}
	if strings.Contains(text, "#") {
		text = searchHeadingMark.ReplaceAllString(text, "")
	}
	return strings.TrimSpace(collapseSearchSeparators(text))
}

// collapseSearchSeparators turns each run of separator bytes into one space. A
// separator is a table pipe, an inline markup byte from "*`_>", or a byte RE2's
// `\s` matches (tab, newline, form feed, carriage return, space).
//
// It is the three passes that ran in this order, in one: every pipe became a
// space, every run of markup bytes one space, then every run of whitespace one
// space. A run mixing the three ends as one space either way, and every byte is
// ASCII, so no multi-byte character is split.
func collapseSearchSeparators(text string) string {
	var collapsed strings.Builder
	collapsed.Grow(len(text))
	inRun := false
	for index := range len(text) {
		char := text[index]
		if strings.IndexByte("|*`_>\t\n\f\r ", char) >= 0 {
			if !inRun {
				collapsed.WriteByte(' ')
			}
			inRun = true
			continue
		}
		inRun = false
		collapsed.WriteByte(char)
	}
	return collapsed.String()
}

// capRunes answers the first cap characters of a text.
//
// The unit is the character rather than the byte, so a cut never lands inside
// one: a body ending in a replacement character is what a byte cut publishes.
func capRunes(text string, cap int) string {
	runes := []rune(text)
	if len(runes) <= cap {
		return text
	}
	return string(runes[:cap])
}
