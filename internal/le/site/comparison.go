// Design: website/AI.md -- comparison tables and their downloadable evidence.
// Detail: comparisonpages.go puts the tables on their pages and links the pages.
// Related: docs.go renders the expanded Markdown through the normal page pipeline.
package site

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	comparisonDirectory = "data/comparisons/"
	comparisonNOS       = "nos"
	comparisonBGP       = "bgp"
	comparisonIGP       = "igp"
	comparisonDetail    = "Detail"
	comparisonEvidence  = "Evidence"
	reviewedLabel       = "reviewed"
	bgpCSV              = comparisonDirectory + comparisonBGP + ".csv"
	bgpJSON             = comparisonDirectory + comparisonBGP + ".json"
	igpCSV              = comparisonDirectory + comparisonIGP + ".csv"
	igpJSON             = comparisonDirectory + comparisonIGP + ".json"
	nosCSV              = comparisonDirectory + comparisonNOS + ".csv"
	nosJSON             = comparisonDirectory + comparisonNOS + ".json"
	reviewMarker        = "<!-- comparison:review -->"
)

// The two answers that say a product has a feature.
const (
	comparisonYes     = "Yes"
	comparisonPartial = "Partial"
)

// These are input records. Product keys bind cells to columns even when the
// order changes or a table compares only a subset of the implementations.
type comparisonData struct {
	Reviewed string                       `json:"reviewed"`
	Products map[string]comparisonProduct `json:"products"`
	Sources  map[string]string            `json:"sources"`
	Tables   []comparisonTableData        `json:"tables"`
}

type comparisonProduct struct {
	Name string `json:"name"`
	// Model says what kind of system the product is, where a comparison mixes
	// kinds: one implements its protocols, another configures other software.
	Model     string `json:"model"`
	Version   string `json:"version"`
	Reference string `json:"reference"`
}

type comparisonTableData struct {
	ID       string              `json:"id"`
	Title    string              `json:"title"`
	Heading  string              `json:"heading"`
	Area     bool                `json:"area"`
	Products []string            `json:"products"`
	Notes    string              `json:"notes"`
	Rows     []comparisonFeature `json:"rows"`
}

type comparisonFeature struct {
	// Group names the block of the picture this row belongs to. The picture's
	// script reads it from the JSON download. The tables and the CSV leave it out.
	Group   string                    `json:"group"`
	Area    string                    `json:"area"`
	Feature string                    `json:"feature"`
	Example string                    `json:"example"`
	Notes   string                    `json:"notes"`
	Cells   map[string]comparisonCell `json:"cells"`
}

type comparisonCell struct {
	Status        string   `json:"status"`
	Qualification string   `json:"qualification"`
	Explanation   string   `json:"explanation"`
	Source        string   `json:"source"`
	References    []string `json:"references"`
	Version       string   `json:"version"`
	Reviewed      string   `json:"reviewed"`
	Carried       bool     `json:"carried"`
	// With names the software that does the work, for a product that configures
	// other software. It is the product's own name where its own code does it.
	With string `json:"with"`
}

type comparisonOutput struct {
	// views are the pages of the comparison, by destination.
	views                   map[string]*comparisonView
	csv                     string
	stale, carried, missing int
}

var (
	comparisonKey = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	comparisonRef = regexp.MustCompile(`\[([^\]\n]+)\]\[([a-z0-9_-]+)\]`)
	// Explanations are plain text even when they quote Markdown punctuation.
	comparisonText = strings.NewReplacer("\\", "&#92;", "[", "&#91;", "]", "&#93;",
		"`", "&#96;", "*", "&#42;", "_", "&#95;", "~", "&#126;")
)

// comparisonView answers one page of a comparison. The pages share one reading
// of the data, because a table is checked against all of them.
func (renderer *docsRenderer) comparisonView(page *sitePage) (*comparisonView, error) {
	name := page.Comparison
	renderer.comparisonsLock.Lock()
	load := renderer.comparisons[name]
	if load == nil {
		load = sync.OnceValues(func() (comparisonOutput, error) { return renderer.loadComparison(name) })
		renderer.comparisons[name] = load
	}
	renderer.comparisonsLock.Unlock()
	output, err := load()
	if err != nil {
		return nil, err
	}
	view, found := output.views[page.Dest]
	if !found {
		return nil, fmt.Errorf("%s is not a page of the %s comparison in comparePages", page.Dest, name)
	}
	return view, nil
}

// loadComparison assembles the pages of one comparison and writes its
// downloads. A review render normally skips staging. Supply the same JSON
// download as a full render and resolve any site facts in the CSV just as in
// the page mirror.
func (renderer *docsRenderer) loadComparison(name string) (comparisonOutput, error) {
	file := comparisonDirectory + name + ".json"
	raw, err := os.ReadFile(filepath.Join(renderer.paths.Source, file)) //nolint:gosec // The docs manifest names the three comparison files.
	if err != nil {
		return comparisonOutput{}, err
	}
	if renderer.paths.producerReview {
		if err := renderer.comparisonAssets(); err != nil {
			return comparisonOutput{}, err
		}
	}
	family := comparisonFamily(comparePages, name)
	sources := make([]comparisonSource, len(family))
	for index := range family {
		text, err := docsSourceText(renderer.paths.Repository, family[index].Source)
		if err != nil {
			return comparisonOutput{}, err
		}
		sources[index] = comparisonSource{page: family[index], text: string(text)}
	}
	// The page, the CSV and the JSON download cite the same published URLs.
	download, err := versionDataLinks(raw)
	if err != nil {
		return comparisonOutput{}, fmt.Errorf("%s: %w", file, err)
	}
	result, err := renderer.tokens.expandComparison(download, sources, comparisonEntries(comparePages), buildClock().UTC())
	if err != nil {
		return comparisonOutput{}, fmt.Errorf("%s: %w", file, err)
	}
	if err := writeComparisonDownloads(renderer.paths.Output, name, result.csv, string(download)); err != nil {
		return comparisonOutput{}, err
	}
	if result.stale+result.carried+result.missing > 0 {
		var warning textbuf.Buffer
		warning.Str("warning: ").Str(name).Str(" comparison has ").Int(int64(result.stale)).
			Str(" stale reviews, ").Int(int64(result.carried)).Str(" carried entries and ").
			Int(int64(result.missing)).Str(" claims without a direct citation. See review_state and source_url in ").
			Str(comparisonDirectory).Str(name).Str(".csv.\n")
		_, err = os.Stderr.Write(warning.Bytes())
		if err != nil {
			return comparisonOutput{}, err
		}
	}
	return result, nil
}

// publishComparisonAssets gives a review render the style and the scripts of
// the comparison picture. A full build publishes them with every other asset.
func publishComparisonAssets(paths Paths) error {
	if err := renderCSS(paths.Source, paths.Output); err != nil {
		return err
	}
	for _, script := range []string{"site.js", "comparison-picture.js"} {
		if err := renderScript(filepath.Join(paths.Source, "assets", "js", script), filepath.Join(paths.Output, "assets", script)); err != nil {
			return err
		}
	}
	return nil
}

func writeComparisonDownloads(output, name, rows, evidence string) error {
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // Each download reports its own errors.
	if err := checkCopyParent(root, filepath.FromSlash(comparisonDirectory)); err != nil {
		return err
	}
	switch name {
	case comparisonBGP:
		if err := writeNamedArtifact(output, bgpJSON, evidence); err != nil {
			return err
		}
		return writeNamedArtifact(output, bgpCSV, rows)
	case comparisonIGP:
		if err := writeNamedArtifact(output, igpJSON, evidence); err != nil {
			return err
		}
		return writeNamedArtifact(output, igpCSV, rows)
	case comparisonNOS:
		if err := writeNamedArtifact(output, nosJSON, evidence); err != nil {
			return err
		}
		return writeNamedArtifact(output, nosCSV, rows)
	default:
		return fmt.Errorf("unknown comparison %q", name)
	}
}

// expandComparison checks one comparison and answers its pages. sources are its
// pages in order, the entry first. entries are the entry pages of every
// comparison, which each page links.
func (snapshot siteFactSnapshot) expandComparison(raw []byte, sources []comparisonSource, entries []sitePage, now time.Time) (comparisonOutput, error) {
	var data comparisonData
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return comparisonOutput{}, err
	}
	if len(bytes.TrimSpace(raw[decoder.InputOffset():])) != 0 {
		return comparisonOutput{}, fmt.Errorf("unexpected data after comparison object")
	}
	date, err := displayDate(data.Reviewed)
	if err != nil {
		return comparisonOutput{}, err
	}
	if len(data.Tables) == 0 {
		return comparisonOutput{}, fmt.Errorf("supply at least one comparison table")
	}
	drafts, err := draftComparison(sources)
	if err != nil {
		return comparisonOutput{}, err
	}
	if err := placeComparisonTables(drafts, data.Tables); err != nil {
		return comparisonOutput{}, err
	}
	for id, href := range data.Sources {
		if !comparisonKey.MatchString(id) {
			return comparisonOutput{}, fmt.Errorf("invalid source key %q", id)
		}
		link, err := url.ParseRequestURI(href)
		if err != nil {
			return comparisonOutput{}, fmt.Errorf("source %s: %w", id, err)
		}
		switch {
		case link.Scheme != httpsScheme, link.Hostname() == "", strings.ContainsAny(href, " \t\r\n<>"):
			return comparisonOutput{}, fmt.Errorf("source %s needs a complete HTTPS URL", id)
		}
	}
	for id, product := range data.Products {
		switch {
		case strings.TrimSpace(product.Name) == "",
			strings.TrimSpace(product.Version) == "",
			data.Sources[product.Reference] == "":
			return comparisonOutput{}, fmt.Errorf("product %q needs a name, version and project reference", id)
		}
	}
	result := comparisonOutput{views: make(map[string]*comparisonView, len(drafts))}
	var records bytes.Buffer
	writer := csv.NewWriter(&records)
	writer.UseCRLF = true
	if err := writer.Write(comparisonCSVHeader); err != nil {
		return comparisonOutput{}, err
	}
	chrome := comparisonChrome{
		drafts: drafts, entries: entries, name: sources[0].page.Comparison, reviewed: date, products: data.Products,
		tables: make(map[string]*comparisonTableData, len(data.Tables)),
	}
	rendered := make(map[string]string, len(data.Tables))
	for index := range data.Tables {
		table := &data.Tables[index]
		rows, err := data.tableRows(*table, writer, &result, now, snapshot)
		if err != nil {
			return comparisonOutput{}, fmt.Errorf("table %s: %w", table.ID, err)
		}
		chrome.tables[table.ID] = table
		rendered[table.ID] = strings.TrimSpace(renderMarkdownTable(rows))
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return comparisonOutput{}, err
	}
	result.csv = records.String()
	for index := range drafts {
		draft := &drafts[index]
		markdown := chrome.assemble(index)
		for _, id := range draft.tables {
			markdown = strings.Replace(markdown, "<!-- comparison:"+id+" -->", rendered[id], 1)
		}
		if strings.Contains(markdown, "<!-- comparison:") {
			return comparisonOutput{}, fmt.Errorf("%s contains a comparison marker without data", draft.page.Source)
		}
		markdown, err = data.withSources(markdown)
		if err != nil {
			return comparisonOutput{}, fmt.Errorf("%s: %w", draft.page.Source, err)
		}
		view := &comparisonView{title: draft.title, markdown: markdown, earlier: draft.earlier, section: index > 0}
		if view.section {
			view.title += ", " + drafts[0].title
		}
		result.views[draft.page.Dest] = view
	}
	return result, nil
}

// withSources appends the address of every source one page cites.
func (d *comparisonData) withSources(markdown string) (string, error) {
	var body textbuf.Buffer
	body.Str(markdown).Str("\n\n")
	used := make(map[string]bool)
	for _, ref := range comparisonRef.FindAllStringSubmatch(markdown, -1) {
		if d.Sources[ref[2]] == "" {
			return "", fmt.Errorf("unknown Markdown source %q", ref[2])
		}
		used[ref[2]] = true
	}
	for _, key := range slices.Sorted(maps.Keys(used)) {
		body.Byte('[').Str(key).Str("]: ").Str(d.Sources[key]).Byte('\n')
	}
	return body.String(), nil
}

var comparisonCSVHeader = []string{
	"table", "section", "area", "feature", "product", "version", "status", "qualification",
	"notes", "source_url", "project_url", "reviewed", "review_state", "page_reviewed",
	"example_url", "explanation", "evidence_urls", "software",
}

func (d *comparisonData) tableRows(t comparisonTableData, writer *csv.Writer, result *comparisonOutput, now time.Time, snapshot siteFactSnapshot) ([][]string, error) {
	switch {
	case len(t.Products) == 0, len(t.Rows) == 0, t.Heading == "", t.Title == "":
		return nil, fmt.Errorf("supply a title, heading, products and rows")
	}
	head := []string{t.Heading}
	if t.Area {
		head = []string{"Area", t.Heading}
	}
	for i, key := range t.Products {
		p, ok := d.Products[key]
		switch {
		case !ok, slices.Contains(t.Products[:i], key):
			return nil, fmt.Errorf("unknown or repeated product %q", key)
		}
		label := p.Name
		if key != "ze" {
			if t.Heading == rfcColumn || t.Heading == "RFC or feature" {
				label += " " + p.Version
			}
			label = `<span class="concept-software">` + html.EscapeString(label) + "</span>"
		}
		if t.Area {
			label += " evidence"
		}
		head = append(head, label)
	}
	if t.Notes != "" {
		head = append(head, t.Notes)
	}
	rows := [][]string{head}
	for _, finding := range t.Rows {
		switch {
		case strings.TrimSpace(finding.Feature) == "",
			len(finding.Cells) != len(t.Products),
			t.Area != (finding.Area != ""),
			(t.Notes == "" && finding.Notes != ""):
			return nil, fmt.Errorf("row %q does not match the declared columns", finding.Feature)
		}
		if (strings.TrimSpace(finding.Group) == "") != (strings.TrimSpace(t.Rows[0].Group) == "") {
			return nil, fmt.Errorf("row %q: give every row of the table a group, or none of them", finding.Feature)
		}
		label := finding.Feature
		if finding.Example != "" {
			if d.Sources[finding.Example] == "" {
				return nil, fmt.Errorf("%s has unknown example %q", label, finding.Example)
			}
			label = "[" + label + "][" + finding.Example + "]"
		}
		row := []string{label}
		if t.Area {
			row = []string{finding.Area, label}
		}
		for _, key := range t.Products {
			cell, ok := finding.Cells[key]
			if !ok {
				return nil, fmt.Errorf("%s lacks a cell for %s", label, key)
			}
			state, err := cell.reviewState(d, now)
			if err != nil {
				return nil, fmt.Errorf("%s, %s: %w", finding.Feature, key, err)
			}
			switch state {
			case "carried":
				result.carried++
				if cell.Source == "" {
					result.missing++
				}
			case "stale":
				result.stale++
			}
			p := d.Products[key]
			version := p.Version
			if cell.Version != "" {
				version = cell.Version
			}
			fields := make([]string, 0, len(comparisonCSVHeader))
			fields = append(fields, t.ID, t.Title, finding.Area, finding.Feature, p.Name, version,
				cell.Status, cell.Qualification, finding.Notes, d.Sources[cell.Source],
				d.Sources[p.Reference], cell.Reviewed, state, d.Reviewed, d.Sources[finding.Example])
			for i, value := range fields {
				plain, err := snapshot.substitute(value, false)
				if err != nil {
					return nil, err
				}
				fields[i] = comparisonCSVValue(plain)
			}
			keys := make([]string, 0, 1+len(cell.References))
			if cell.Source != "" {
				keys = append(keys, cell.Source)
			}
			keys = append(keys, cell.References...)
			urls := make([]string, len(keys))
			for i, id := range keys {
				urls[i] = d.Sources[id]
			}
			evidence, err := json.Marshal(urls)
			if err != nil {
				return nil, fmt.Errorf("encode evidence for %s, %s: %w", label, key, err)
			}
			fields = append(fields, comparisonCSVText(cell.Explanation), string(evidence), comparisonCSVText(cell.With))
			if err := writer.Write(fields); err != nil {
				return nil, err
			}
			row = append(row, cell.markdown(t.Heading)+cell.software(p.Name)+cell.evidence(p.Name, finding.Feature, keys))
		}
		if t.Notes != "" {
			row = append(row, finding.Notes)
		}
		for i, value := range row {
			if strings.ContainsAny(value, "\n\r") {
				return nil, fmt.Errorf("%s contains a line break", finding.Feature)
			}
			row[i] = strings.ReplaceAll(value, "|", `\|`)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// A project homepage or the example attached to a feature does not constitute
// a citation for every implementation. Preserve earlier undated findings as
// such. A new claim needs both its own source and its own date.
func (c comparisonCell) reviewState(d *comparisonData, now time.Time) (string, error) {
	// A reader checks a finding through its source. Where no source applies,
	// the explanation says why.
	if c.Source == "" {
		if strings.TrimSpace(c.Explanation) == "" {
			return "", fmt.Errorf("supply a source, or an explanation if no source applies")
		}
	} else if d.Sources[c.Source] == "" {
		return "", fmt.Errorf("unknown source %q", c.Source)
	}
	for i, id := range c.References {
		switch {
		case c.Source == "":
			return "", fmt.Errorf("set source before listing additional references")
		case d.Sources[id] == "":
			return "", fmt.Errorf("unknown reference %q, add it to sources or correct its key", id)
		case id == c.Source, slices.Contains(c.References[:i], id):
			return "", fmt.Errorf("remove repeated evidence key %q from references", id)
		}
	}
	switch c.Status {
	case "Not checked", "N/A":
		const invalidReview = "%s cannot be marked reviewed or carried"
		if c.Reviewed != "" {
			return "", fmt.Errorf(invalidReview, c.Status)
		}
		if c.Carried {
			return "", fmt.Errorf(invalidReview, c.Status)
		}
		return c.Status, nil
	case "Unclear":
		if c.Reviewed == "" {
			return "unclear", nil
		}
	case comparisonDetail, comparisonEvidence:
		if strings.TrimSpace(c.Qualification) == "" {
			return "", fmt.Errorf("describe what the evidence covers")
		}
		if c.Status == comparisonEvidence && c.Reviewed == "" {
			return "evidence", nil
		}
	case comparisonYes, "No", comparisonPartial:
	default:
		return "", fmt.Errorf("unknown status %q", c.Status)
	}
	if c.Carried {
		if c.Reviewed != "" {
			return "", fmt.Errorf("a carried claim cannot have a review date")
		}
		return "carried", nil
	}
	if c.Source == "" {
		return "", fmt.Errorf("supply a source for this claim")
	}
	date, err := time.Parse(time.DateOnly, c.Reviewed)
	if err != nil {
		return "", fmt.Errorf("review date: %w", err)
	}
	if c.Reviewed > d.Reviewed {
		return "", fmt.Errorf("review date %s is later than page review %s", c.Reviewed, d.Reviewed)
	}
	if date.AddDate(1, 0, 0).Format(time.DateOnly) < now.Format(time.DateOnly) {
		return "stale", nil
	}
	return reviewedLabel, nil
}

// software says whose code does the work, in the cell and in the picture.
func (c comparisonCell) software(product string) string {
	switch c.With {
	case "":
		return ""
	case product:
		return ` <span class="comparison-with">own code</span>`
	}
	return ` <span class="comparison-with">uses ` + html.EscapeString(c.With) + "</span>"
}

// Native disclosure keeps every link reachable without JavaScript. The
// browser can lift the contents above a horizontally scrolling table.
//
// The first link carries the review date, so a finding with a single source
// adds one short link to its cell in the page and in the Markdown mirror.
func (c comparisonCell) evidence(product, feature string, keys []string) string {
	var note textbuf.Buffer
	note.Str(` <details class="comparison-evidence"><summary aria-label="Evidence for `).
		Str(html.EscapeString(product)).Str(", ").Str(html.EscapeString(feature)).
		Str(`"><span aria-hidden="true">i</span></summary><span class="comparison-note">`).
		Str(comparisonText.Replace(html.EscapeString(c.Explanation)))
	for i, key := range keys {
		if i > 0 {
			note.Str(" [Source ").Int(int64(i + 1)).Str("][").Str(key).Byte(']')
			continue
		}
		if c.Explanation != "" {
			note.Byte(' ')
		}
		note.Str("[Source")
		if c.Reviewed != "" {
			note.Str(". Reviewed ").Str(c.Reviewed)
		}
		note.Str("][").Str(key).Byte(']')
	}
	return note.Str("</span></details>").String()
}

func (c comparisonCell) markdown(heading string) string {
	if heading == rfcColumn || heading == "RFC or feature" {
		if c.Status == comparisonDetail {
			return c.Qualification
		}
		if c.Status == "No" {
			if c.Qualification == "" {
				return "Not implemented"
			}
			if strings.HasPrefix(c.Qualification, "for ") {
				return "Not implemented " + c.Qualification
			}
			return "Not implemented. " + c.Qualification
		}
	}
	switch c.Status {
	case comparisonDetail, comparisonEvidence:
		return c.Qualification
	}
	if c.Qualification == "" {
		return c.Status
	}
	switch {
	case strings.HasPrefix(c.Qualification, "("), strings.HasPrefix(c.Qualification, "in "):
		return c.Status + " " + c.Qualification
	case c.Status == "Unclear":
		return c.Status + ". " + c.Qualification
	default:
		return c.Status + ", " + c.Qualification
	}
}

// Keep code and link labels readable outside Markdown. A spreadsheet must
// treat a leading operator in a description as text.
func comparisonCSVValue(value string) string {
	value = comparisonRef.ReplaceAllString(value, "$1")
	value = searchLinkText.ReplaceAllString(value, "$1")
	value = strings.ReplaceAll(value, "`", "")
	return comparisonCSVText(value)
}

func comparisonCSVText(value string) string {
	if strings.IndexAny(value, "=+-@") == 0 {
		return "'" + value
	}
	return value
}
