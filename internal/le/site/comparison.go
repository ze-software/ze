// Design: website/AI.md -- comparison tables and their downloadable evidence.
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
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	comparisonDirectory = "data/comparisons/"
	comparisonIGP       = "igp"
	comparisonDetail    = "Detail"
	comparisonEvidence  = "Evidence"
	reviewedLabel       = "reviewed"
	bgpCSV              = comparisonDirectory + "bgp.csv"
	bgpJSON             = comparisonDirectory + "bgp.json"
	igpCSV              = comparisonDirectory + comparisonIGP + ".csv"
	igpJSON             = comparisonDirectory + comparisonIGP + ".json"
	nosCSV              = comparisonDirectory + "nos.csv"
	nosJSON             = comparisonDirectory + "nos.json"
	reviewMarker        = "<!-- comparison:review -->"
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
	Name      string `json:"name"`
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
}

type comparisonOutput struct {
	markdown, csv           string
	stale, carried, missing int
}

var (
	comparisonKey = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	comparisonRef = regexp.MustCompile(`\[([^\]\n]+)\]\[([a-z0-9_-]+)\]`)
	// Explanations are plain text even when they quote Markdown punctuation.
	comparisonText = strings.NewReplacer("\\", "&#92;", "[", "&#91;", "]", "&#93;",
		"`", "&#96;", "*", "&#42;", "_", "&#95;", "~", "&#126;")
)

// A review render normally skips staging. Supply the same JSON download as a
// full render and resolve any site facts in the CSV just as in the page mirror.
func (renderer *docsRenderer) comparisonSource(name, template string) ([]byte, error) {
	file := comparisonDirectory + name + ".json"
	raw, err := os.ReadFile(filepath.Join(renderer.paths.Source, file)) //nolint:gosec // The docs manifest names the three comparison files.
	if err != nil {
		return nil, err
	}
	// The page, the CSV and the JSON download cite the same published URLs.
	download, err := versionDataLinks(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	result, err := renderer.tokens.expandComparison(download, template, name, buildClock().UTC())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := writeComparisonDownloads(renderer.paths.Output, name, result.csv, string(download)); err != nil {
		return nil, err
	}
	if result.stale+result.carried+result.missing > 0 {
		var warning textbuf.Buffer
		warning.Str("warning: ").Str(name).Str(" comparison has ").Int(int64(result.stale)).
			Str(" stale reviews, ").Int(int64(result.carried)).Str(" carried entries and ").
			Int(int64(result.missing)).Str(" claims without a direct citation. See review_state and source_url in ").
			Str(comparisonDirectory).Str(name).Str(".csv.\n")
		_, err = os.Stderr.Write(warning.Bytes())
		if err != nil {
			return nil, err
		}
	}
	return []byte(result.markdown), nil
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
	case "bgp":
		if err := writeNamedArtifact(output, bgpJSON, evidence); err != nil {
			return err
		}
		return writeNamedArtifact(output, bgpCSV, rows)
	case comparisonIGP:
		if err := writeNamedArtifact(output, igpJSON, evidence); err != nil {
			return err
		}
		return writeNamedArtifact(output, igpCSV, rows)
	case "nos":
		if err := writeNamedArtifact(output, nosJSON, evidence); err != nil {
			return err
		}
		return writeNamedArtifact(output, nosCSV, rows)
	default:
		return fmt.Errorf("unknown comparison %q", name)
	}
}

func (snapshot siteFactSnapshot) expandComparison(raw []byte, template, name string, now time.Time) (comparisonOutput, error) {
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
	if strings.Count(template, reviewMarker) != 1 {
		return comparisonOutput{}, fmt.Errorf("place %s once in the page", reviewMarker)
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
	prefix := "../../" + comparisonDirectory + name
	review := "**Last reviewed " + date + ".** [Download CSV](" + prefix + ".csv) · [Download JSON](" + prefix + ".json)\n\n"
	review += "Hover over a finding or select its info button for the review date, the sources and any explanation. The CSV includes review dates where available. A blank date means no individual review was recorded. Project links give background.\n\n"
	before, after, _ := strings.Cut(template, reviewMarker)
	result := comparisonOutput{markdown: before + review + strings.TrimLeft(after, " \n")}
	var records bytes.Buffer
	writer := csv.NewWriter(&records)
	writer.UseCRLF = true
	if err := writer.Write(comparisonCSVHeader); err != nil {
		return comparisonOutput{}, err
	}
	for _, table := range data.Tables {
		marker := "<!-- comparison:" + table.ID + " -->"
		switch {
		case !comparisonKey.MatchString(table.ID), strings.Count(result.markdown, marker) != 1:
			return comparisonOutput{}, fmt.Errorf("table %q needs one matching marker %s", table.ID, marker)
		}
		rows, err := data.tableRows(table, writer, &result, now, snapshot)
		if err != nil {
			return comparisonOutput{}, fmt.Errorf("table %s: %w", table.ID, err)
		}
		result.markdown = strings.Replace(result.markdown, marker, strings.TrimSpace(renderMarkdownTable(rows)), 1)
	}
	if strings.Contains(result.markdown, "<!-- comparison:") {
		return comparisonOutput{}, fmt.Errorf("page contains a comparison marker without data")
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return comparisonOutput{}, err
	}
	result.csv = records.String()
	var body textbuf.Buffer
	body.Str(result.markdown).Str("\n\n")
	used := make(map[string]bool)
	for _, ref := range comparisonRef.FindAllStringSubmatch(result.markdown, -1) {
		if data.Sources[ref[2]] == "" {
			return comparisonOutput{}, fmt.Errorf("unknown Markdown source %q", ref[2])
		}
		used[ref[2]] = true
	}
	for _, key := range slices.Sorted(maps.Keys(used)) {
		body.Byte('[').Str(key).Str("]: ").Str(data.Sources[key]).Byte('\n')
	}
	result.markdown = body.String()
	return result, nil
}

var comparisonCSVHeader = []string{
	"table", "section", "area", "feature", "product", "version", "status", "qualification",
	"notes", "source_url", "project_url", "reviewed", "review_state", "page_reviewed",
	"example_url", "explanation", "evidence_urls",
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
			fields = append(fields, comparisonCSVText(cell.Explanation), string(evidence))
			if err := writer.Write(fields); err != nil {
				return nil, err
			}
			row = append(row, cell.markdown(t.Heading)+cell.evidence(p.Name, finding.Feature, keys))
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
	case "Yes", "No", "Partial":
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
