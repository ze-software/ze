// Design: website/AI.md -- a new page is reviewed at its own address before it replaces one
// Related: preview.go renders the page this file computes.
// Related: preview_ready_records.go -- the plain words and judgements written by hand
// Related: preview_ready_sources.go -- the test runs, the history and the work left
package site

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/feature"
)

const (
	// readyDays is how far back "what changed" looks.
	readyDays = 30
	// readyComparison is the page that every missing thing comes from.
	readyComparison = "compare/nos/"
	// readyFeatureAnchor opens the anchor of a feature on the status page.
	readyFeatureAnchor = "feature-"
	// readyProduct is the column of the comparison that holds Ze's answers.
	readyProduct = "ze"
)

// readyState is how much of a feature exists. A higher value is a larger claim,
// so min lowers a claim and never raises it.
type readyState uint8

const (
	readyUnspecified readyState = iota
	readyNone
	readyPart
	readyFull
	readyProven
)

// readyStateWords is how the page's script and its style name each state.
// readyPreviewName is the page's name in its sources and its address.
const readyPreviewName = "ready"

// readyNoneWord is the class of an answer that is No. readyPageOrigin marks a
// need that a page states, as against one written for this page.
const (
	readyNoneWord   = "none"
	readyPageOrigin = "page"
)

var readyStateWords = [...]string{readyUnspecified: "", readyNone: readyNoneWord, readyPart: "part", readyFull: "full", readyProven: "proven"}

// readyStateLabels is what a reader sees when the script does not run.
var readyStateLabels = [...]string{
	readyUnspecified: "", readyNone: "missing", readyPart: "built in part",
	readyFull: "built in full, has not passed all our release checks", readyProven: "built in full, and passed all our release checks",
}

// MarshalText writes the word the page's script reads.
func (s readyState) MarshalText() ([]byte, error) {
	return []byte(readyStateWords[s]), nil
}

// readyStateOf keeps "passed all release checks" for a complete feature at the
// supported level. Nothing else reaches it, a recorded test run included.
func readyStateOf(scope feature.Scope, level feature.Level) readyState {
	switch scope {
	case feature.ScopeFuture, feature.ScopeRejected:
		return readyNone
	case feature.ScopePartial:
		return readyPart
	case feature.ScopeComplete:
		if level == feature.LevelSupported {
			return readyProven
		}
		return readyFull
	case feature.ScopeUnspecified:
	}
	panic("BUG: a parsed declaration has no scope")
}

// readyItem is one square of the map. The keys are short because the page
// carries more than two hundred of them.
type readyItem struct {
	Key   string     `json:"k"`
	Name  string     `json:"n"`
	Does  string     `json:"t,omitempty"`
	State readyState `json:"s"`
	Gaps  []string   `json:"g"`
	Level string     `json:"l,omitempty"`
	Area  string     `json:"a,omitempty"`
	Place string     `json:"p"`
	// Before is the state readyDays ago, or readyNew. It is empty when unknown.
	Before string `json:"b,omitempty"`
	Record string `json:"u"`
	Guide  string `json:"d,omitempty"`
	// Have names the other systems that have a thing Ze lacks.
	Have []string `json:"h,omitempty"`
	// Compared marks something Ze has that only the comparison describes.
	Compared bool          `json:"x,omitempty"`
	Interop  *readyInterop `json:"i,omitempty"`
}

// readyChoice is one job a reader can choose, with its needs resolved.
type readyChoice struct {
	ID    string        `json:"id"`
	Label string        `json:"label"`
	Who   string        `json:"who"`
	Page  string        `json:"u"`
	Title string        `json:"t"`
	Needs []readyWanted `json:"needs"`
}

// readyWanted is one need of a job. Name, State and Gaps are set only where the
// job looks at the feature differently from the map of everything.
type readyWanted struct {
	Key     string     `json:"k"`
	Origin  string     `json:"o"`
	Name    string     `json:"n,omitempty"`
	State   readyState `json:"s"`
	Gaps    []string   `json:"g,omitempty"`
	Written string     `json:"w,omitempty"`
	Part    bool       `json:"cut,omitempty"`
}

// readyPage is everything the page's script draws from.
type readyPage struct {
	Date     string `json:"date"`
	Declared int    `json:"declared"`
	// Unproven says that most features are built and almost none are proven.
	Unproven bool          `json:"unproven"`
	Proven   string        `json:"proven,omitempty"`
	Items    []readyItem   `json:"items"`
	Places   []readyPlace  `json:"places"`
	Jobs     []readyChoice `json:"jobs"`
	Areas    []readyArea   `json:"areas"`
	Left     int           `json:"left"`
	// Flow is absent, and Dated false, when the Git history could not answer.
	Flow   *readyFlow `json:"flow,omitempty"`
	Dated  bool       `json:"dated"`
	Note   string     `json:"note,omitempty"`
	Checks string     `json:"checks"`
	Tests  string     `json:"tests"`
}

// readyLinks turns a public path into a link of this page. The script writes
// these links, so the renderer cannot add the release directory to them.
type readyLinks struct {
	root     string
	pages    map[string]bool
	manifest map[string]string
	features map[string]*feature.Declaration
}

func newReadyLinks(paths Paths, root string, features map[string]*feature.Declaration) (*readyLinks, error) {
	manifest, err := docsLinkManifest()
	if err != nil {
		return nil, err
	}
	authored, err := authoredDocLinks(paths)
	if err != nil {
		return nil, err
	}
	maps.Copy(manifest, authored)
	pages, err := previewPublished(paths)
	if err != nil {
		return nil, err
	}
	pages[featureStatusDirectory+"/"] = true
	return &readyLinks{root: root, pages: pages, manifest: manifest, features: features}, nil
}

// to refuses a page that this website does not publish.
func (l *readyLinks) to(target string) (string, error) {
	page, anchor, anchored := strings.Cut(target, "#")
	if !l.pages[page] {
		return "", fmt.Errorf("the website has no page %q", page)
	}
	if id, named := strings.CutPrefix(anchor, readyFeatureAnchor); named {
		if l.features[id] == nil {
			return "", fmt.Errorf("the feature status page has no feature %q", id)
		}
	}
	link := l.root + strings.TrimPrefix(versionRoute("/"+page), "/")
	if anchored {
		link += "#" + anchor
	}
	return link, nil
}

// guide answers the first page the status page links for a feature, or "".
func (l *readyLinks) guide(declaration *feature.Declaration) (string, error) {
	for _, link := range featureDocLinks(declaration, l.manifest) {
		if link.external {
			continue
		}
		page, anchor, anchored := strings.Cut(link.href, "#")
		target := path.Join(featureStatusDirectory, page) + "/"
		if anchored {
			target += "#" + anchor
		}
		return l.to(target)
	}
	return "", nil
}

// readyPreviewSlots answers the computed parts of website/preview/ready.html.
func readyPreviewSlots(paths Paths, root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseHistoryTimeout)
	defer cancel()
	records, err := readReadyRecords(paths.Source)
	if err != nil {
		return nil, err
	}
	declarations, err := feature.Declared(paths.Repository)
	if err != nil {
		return nil, err
	}
	compared, err := readReadyComparison(paths.Source)
	if err != nil {
		return nil, err
	}
	reviewed, err := displayDate(compared.Reviewed)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", nosJSON, err)
	}
	links, err := newReadyLinks(paths, root, feature.ByID(declarations))
	if err != nil {
		return nil, err
	}
	page, err := records.page(declarations, &compared, links)
	if err != nil {
		return nil, fmt.Errorf("website/%s: %w", readyRecordsFile, err)
	}
	if err := page.addInterop(ctx, paths.Repository, declarations, records.Proofs); err != nil {
		return nil, err
	}
	if err := page.addWork(ctx, paths); err != nil {
		return nil, err
	}
	now := buildClock().UTC()
	page.Date = now.Format(displayDateLayout)
	if err := page.addHistory(ctx, paths.Repository, now, records.Notes); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		return nil, err
	}
	return []string{"{data}", string(encoded), "{plain}", page.plain(), "{reviewed}", html.EscapeString(reviewed)}, nil
}

// page joins the hand-written records with the declarations and the comparison.
func (r *readyRecords) page(declarations []feature.Declaration, compared *comparisonData, links *readyLinks) (*readyPage, error) {
	items, err := r.featureItems(declarations, links)
	if err != nil {
		return nil, err
	}
	rows, err := r.comparedItems(compared, links)
	if err != nil {
		return nil, err
	}
	page := &readyPage{Declared: len(items), Places: r.Places, Proven: r.provenNames(items)}
	page.Items = slices.Concat(items, rows)
	counts := page.counts()
	page.Unproven = (counts[readyFull]+counts[readyProven])*2 > page.Declared && counts[readyProven]*20 < page.Declared
	if page.Jobs, err = r.choices(page.Items, links); err != nil {
		return nil, err
	}
	if page.Checks, err = links.to(featureStatusDirectory + "/#term-supported"); err != nil {
		return nil, err
	}
	page.Tests, err = links.to("features/interoperability-testing/")
	return page, err
}

// featureItems answers every declared feature, the ones with plain words first.
func (r *readyRecords) featureItems(declarations []feature.Declaration, links *readyLinks) ([]readyItem, error) {
	items := make([]readyItem, 0, len(declarations))
	worded := map[string]bool{}
	for index := range r.Features {
		words := &r.Features[index]
		declaration := links.features[words.ID]
		if declaration == nil {
			return nil, fmt.Errorf("feature %q: no features/%s.md declares it", words.ID, words.ID)
		}
		worded[words.ID] = true
		item, err := r.featureItem(declaration, words, links)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	for index := range declarations {
		if worded[declarations[index].ID] {
			continue
		}
		item, err := r.featureItem(&declarations[index], nil, links)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// featureItem takes the state from the declaration alone. words is nil for a
// feature nobody has described yet: it keeps its own title and its own gaps.
func (r *readyRecords) featureItem(declaration *feature.Declaration, words *readyWords, links *readyLinks) (readyItem, error) {
	item := readyItem{
		Key: declaration.ID, Name: declaration.Name, State: readyStateOf(declaration.Scope, declaration.Level),
		Level: declaration.Level.String(), Area: declaration.Subsystem, Place: r.placeOfArea(declaration.Subsystem), Gaps: []string{},
	}
	for _, gap := range declaration.ScopeGaps {
		item.Gaps = append(item.Gaps, strings.ReplaceAll(gap, "`", ""))
	}
	if words != nil {
		item.Name, item.Does, item.Place = words.Name, words.Does, words.Place
		// A gap written here is out of date once the feature is complete.
		if item.State < readyFull && len(words.Gaps) > 0 {
			item.Gaps = words.Gaps
		}
	}
	var err error
	if item.Record, err = links.to(featureStatusDirectory + "/#" + readyFeatureAnchor + declaration.ID); err != nil {
		return readyItem{}, err
	}
	if item.Guide, err = links.guide(declaration); err != nil {
		return readyItem{}, fmt.Errorf("feature %q: %w", declaration.ID, err)
	}
	return item, nil
}

// comparedItems answers what the comparison says Ze lacks, and the few things
// Ze has that no declaration covers.
func (r *readyRecords) comparedItems(data *comparisonData, links *readyLinks) ([]readyItem, error) {
	record, err := links.to(readyComparison)
	if err != nil {
		return nil, err
	}
	words := map[string]*readyRow{}
	for index := range r.Compared {
		words[r.Compared[index].Row] = &r.Compared[index]
	}
	found := map[string]readyItem{}
	var unworded []readyItem
	for index := range data.Tables {
		table := &data.Tables[index]
		if strings.HasSuffix(table.ID, "-evidence") {
			continue // these tables explain the answers of the others
		}
		for at := range table.Rows {
			row := &table.Rows[at]
			written := words[row.Feature]
			answer := row.Cells[readyProduct].Status
			if written == nil && answer != "No" {
				continue
			}
			item := readyItem{Key: row.Feature, Name: row.Feature, Place: r.placeOfGroup(row.Group), Record: record, Gaps: []string{}}
			if item.State, err = readyAnswer(answer); err != nil {
				return nil, fmt.Errorf("comparison row %q: %w", row.Feature, err)
			}
			if item.State == readyNone {
				item.Have = readyHave(data, table, row)
			} else {
				item.Compared = true
			}
			if written == nil {
				unworded = append(unworded, item)
				continue
			}
			item.Name, item.Does, item.Place = written.Name, written.Does, written.Place
			if written.Gap != "" {
				item.State, item.Gaps = min(item.State, readyPart), []string{written.Gap}
			}
			found[row.Feature] = item
		}
	}
	items := make([]readyItem, 0, len(found)+len(unworded))
	for index := range r.Compared {
		item, held := found[r.Compared[index].Row]
		if !held {
			return nil, fmt.Errorf("comparison row %q: %s has no such row", r.Compared[index].Row, nosJSON)
		}
		items = append(items, item)
	}
	return append(items, unworded...), nil
}

// readyAnswer reads the answer of the comparison for Ze.
func readyAnswer(answer string) (readyState, error) {
	switch answer {
	case "No":
		return readyNone, nil
	case comparisonPartial:
		return readyPart, nil
	case comparisonYes:
		return readyFull, nil
	}
	return readyUnspecified, fmt.Errorf("its answer for Ze is %q, which is not Yes, Partial or No", answer)
}

// readyHave names the other products that have a row at least in part.
func readyHave(data *comparisonData, table *comparisonTableData, row *comparisonFeature) []string {
	var have []string
	for _, product := range table.Products {
		if product == readyProduct {
			continue
		}
		switch row.Cells[product].Status {
		case comparisonYes, comparisonPartial:
			have = append(have, data.Products[product].Name)
		}
	}
	return have
}

// provenNames names the features that passed all release checks, while they are
// few enough for one sentence.
func (r *readyRecords) provenNames(items []readyItem) string {
	short := map[string]string{}
	for index := range r.Features {
		short[r.Features[index].ID] = r.Features[index].Short
	}
	var names []string
	for index := range items {
		if items[index].State == readyProven {
			names = append(names, cmp.Or(short[items[index].Key], `"`+items[index].Name+`"`))
		}
	}
	if len(names) > 3 {
		return ""
	}
	return strings.Join(names, ", and ")
}

// choices resolves the needs of each job against the items of the page.
func (r *readyRecords) choices(items []readyItem, links *readyLinks) ([]readyChoice, error) {
	known := map[string]*readyItem{}
	for index := range items {
		known[items[index].Key] = &items[index]
	}
	jobs := make([]readyChoice, 0, len(r.Jobs))
	for index := range r.Jobs {
		job := &r.Jobs[index]
		page, err := links.to(job.Page)
		if err != nil {
			return nil, fmt.Errorf("job %q: %w", job.ID, err)
		}
		choice := readyChoice{ID: job.ID, Label: job.Label, Who: job.Who, Page: page, Title: job.Title}
		names := map[string]bool{}
		needs := slices.Concat(job.Needs, r.Base)
		for at := range needs {
			need, origin := &needs[at], readyPageOrigin
			switch {
			case at >= len(job.Needs):
				origin = "base"
			case need.Added:
				origin = "added"
			}
			item := known[need.Use]
			if item == nil {
				return nil, fmt.Errorf("job %q: no feature and no comparison row is named %q", job.ID, need.Use)
			}
			wanted, err := need.resolve(item, origin, links)
			if err != nil {
				return nil, fmt.Errorf("job %q: need %q: %w", job.ID, need.Use, err)
			}
			// The name is the address of the need, so two of them must differ.
			address := readySlug(cmp.Or(need.Name, item.Name))
			if names[address] {
				return nil, fmt.Errorf("job %q: two needs have the address %q", job.ID, address)
			}
			names[address] = true
			choice.Needs = append(choice.Needs, wanted)
		}
		jobs = append(jobs, choice)
	}
	return jobs, nil
}

// resolve answers one need. A job can lower the state of a feature it uses in a
// special way. It can never raise it.
func (n *readyNeed) resolve(item *readyItem, origin string, links *readyLinks) (readyWanted, error) {
	wanted := readyWanted{Key: n.Use, Origin: origin, Name: n.Name, Part: n.Part}
	if n.Gap == "" {
		return wanted, nil
	}
	limit := readyPart
	if n.Missing {
		limit = readyNone
	}
	wanted.State, wanted.Gaps = min(item.State, limit), []string{n.Gap}
	var err error
	wanted.Written, err = links.to(n.Written)
	return wanted, err
}

// counts answers how many declared features are in each state.
func (p *readyPage) counts() [len(readyStateWords)]int {
	var counts [len(readyStateWords)]int
	for index := range p.Items[:p.Declared] {
		counts[p.Items[index].State]++
	}
	return counts
}

// plain is the whole list, for a reader without JavaScript.
func (p *readyPage) plain() string {
	var b textbuf.Buffer
	counts := p.counts()
	b.Str("<p>Ze has ").Int(int64(p.Declared)).Str(" listed features. ").Int(int64(counts[readyFull] + counts[readyProven])).
		Str(" are built in full, and ").Int(int64(counts[readyProven])).Str(" of these have passed all our release checks. ").
		Int(int64(counts[readyPart])).Str(" are built in part. ").
		Int(int64(p.Left)).Str(" pieces of work are left before the first release.</p>\n")
	for _, place := range p.Places {
		b.Str("<h2>").Str(html.EscapeString(place.Name)).Str("</h2>\n<ul>\n")
		for index := range p.Items {
			item := &p.Items[index]
			if item.Place != place.ID {
				continue
			}
			b.Str("<li><b>").Str(html.EscapeString(item.Name)).Str("</b>: ").Str(readyStateLabels[item.State]).Str(". ").
				Str(html.EscapeString(item.Does)).Byte(' ').Str(html.EscapeString(strings.Join(item.Gaps, "; "))).Str("</li>\n")
		}
		b.Str("</ul>\n")
	}
	return b.String()
}
