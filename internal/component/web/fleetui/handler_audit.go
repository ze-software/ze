// Design: docs/architecture/fleet-interface.md -- the audit administration page and its export
// Related: page_admin.templ -- draws the administration pages, the audit page among them
// Related: handler_config.go -- the version diff an entry that changed a configuration shows
//
// The audit page is read-only: no control on it edits or removes an entry.
// Its filter takes the fields actor, event, device and result, and the time
// terms after and before, which the time range menu writes. The export
// answers the same filtered entries as CSV or JSON, at most auditExportMax.
// Without the config-history part the page shows its state and no export link,
// and the export is refused: an empty file would say that nothing happened.

package fleetui

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The export of the audit trail.
const (
	// AuditExportPath is the address of the export. Its query holds the
	// filter as q and the format as format.
	AuditExportPath = fleetPath + "export/audit"
	// auditExportMax is the most entries one export holds: the most one
	// answer of the source holds.
	auditExportMax  = AuditEntriesMax
	paramFormat     = "format"
	auditFormatCSV  = "csv"
	auditFormatJSON = "json"
	auditTermAfter  = "after"
	auditTermBefore = "before"
	auditTimeLayout = "2006-01-02T15:04"
	auditDayLayout  = "2006-01-02"
	auditNoun       = "entries"
)

// auditWordActor labels who made a change, in the audit trail and on every
// page that records one: a configuration version, a template, a rollout, a
// task.
const auditWordActor = "Actor"

// auditWordResult labels how a change ended, in the audit trail, a rollout
// and a task.
const auditWordResult = "Result"

// wordTime labels when an entry, a version, a log line or a batch happened.
const wordTime = "Time"

// wordSummary labels the one line that says what a change did.
const wordSummary = "Summary"

// auditFilters is the filter grammar of the audit table, without the time
// terms, which parseAuditQuery reads itself. Its fields are registered from
// the family's register file.
var auditFilters = NewFilterSchema[AuditEntry]("audit entries", auditBare, nil)

// auditBare reports whether an entry's summary, target or actor holds a bare
// word.
func auditBare(row *AuditEntry, needle string) bool {
	for _, text := range []string{row.Summary, row.Target, row.Actor, row.Event} {
		if strings.Contains(strings.ToLower(text), needle) {
			return true
		}
	}

	return false
}

// registerAuditFields registers the filter fields of the audit table.
func registerAuditFields() {
	auditFilters.MustRegisterField(TextField("actor", nil, func(row *AuditEntry) string { return row.Actor }))
	auditFilters.MustRegisterField(TextField("event", nil, func(row *AuditEntry) string { return row.Event }))
	auditFilters.MustRegisterField(TextField("device", nil, func(row *AuditEntry) string { return row.Target }))
	auditFilters.MustRegisterField(TextField("result", auditResultKeys[1:], func(row *AuditEntry) string { return row.Result.Key() }))
}

// auditQuery is a parsed audit filter: the field terms, and the time bounds
// of its after and before terms.
type auditQuery struct {
	filter    Filter[AuditEntry]
	after     time.Time
	before    time.Time
	hasAfter  bool
	hasBefore bool
}

// parseAuditQuery reads an audit filter. The after and before terms take a
// day or a minute, in the hub's time zone written as UTC; every other term
// goes to the audit grammar.
func parseAuditQuery(text string) (auditQuery, error) {
	terms := strings.Fields(text)
	if len(terms) > FilterTermsMax {
		_, err := auditFilters.Parse(text, nil)
		return auditQuery{}, err
	}

	query := auditQuery{}
	rest := make([]string, 0, len(terms))
	for _, term := range terms {
		name, value, _ := strings.Cut(term, ":")
		if name == auditTermAfter {
			at, err := parseAuditTime(term, value)
			if err != nil {
				return auditQuery{}, err
			}
			query.after, query.hasAfter = at, true
			continue
		}
		if name == auditTermBefore {
			at, err := parseAuditTime(term, value)
			if err != nil {
				return auditQuery{}, err
			}
			query.before, query.hasBefore = at, true
			continue
		}
		rest = append(rest, term)
	}

	filter, err := auditFilters.Parse(textbuf.New().Join(rest, " ").String(), nil)
	if err != nil {
		return auditQuery{}, err
	}
	query.filter = filter

	return query, nil
}

// parseAuditTime reads the value of a time term.
func parseAuditTime(term, value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, auditTimeLayout, auditDayLayout} {
		at, err := time.Parse(layout, value)
		if err == nil {
			return at, nil
		}
	}

	return time.Time{}, opererr.Wrap(ErrFilterRefused,
		textbuf.New().Str("The term ").Quoted(term).Str(" does not give a time.").String(),
		"A time term keeps the entries after or before a day or a minute, so a value that is not one cannot be applied.",
		"write after:2026-11-18 or before:2026-11-18T10:00")
}

// match reports whether an entry holds every term and falls inside the time
// bounds.
func (query *auditQuery) match(entry *AuditEntry) bool {
	if !query.filter.Match(entry) {
		return false
	}
	if query.hasAfter && !entry.At.After(query.after) {
		return false
	}
	if query.hasBefore && !entry.At.Before(query.before) {
		return false
	}

	return true
}

// apply answers the entries the query keeps, newest first.
func (query *auditQuery) apply(entries []AuditEntry) []AuditEntry {
	kept := make([]AuditEntry, 0, len(entries))
	for index := range entries {
		if query.match(&entries[index]) {
			kept = append(kept, entries[index])
		}
	}
	slices.SortStableFunc(kept, func(a, b AuditEntry) int { return b.At.Compare(a.At) })

	return kept
}

func auditAllEntries(part ConfigHistoryPart, ctx context.Context) (AuditPage, error) {
	return part.AuditEntries(ctx, AuditQuery{})
}

// auditContent builds the audit page: the filtered table, newest first, with
// the time range menu and the export links. While the entries are missing, their
// state stands in place of the rows, the counts and the export links.
func auditContent(ctx context.Context, request *PageRequest) (templ.Component, error) {
	held := partFact(ctx, request.Source.ConfigHistoryPart, partConfigHistory, auditAllEntries)
	auditPage, given := held.Value()
	entries := auditPage.Entries
	missing := held.missing()

	view := request.Address.View
	query := &QueryRowView{
		ID: "fleet-audit-query", Action: request.Address.Path(), Text: view.Filter,
		Placeholder: "Filter entries: actor:alice event:config-push device:edge-lon-01 result:failed after:2026-11-18",
		Hidden:      treeViewHidden(request),
		Menus:       []MenuView{auditRangeMenu(request)},
		Missing:     missing,
	}

	matched := []AuditEntry{}
	parsed, refused := parseAuditQuery(view.Filter)
	if refused != nil {
		query.Refusal = refusalText(refused)
	} else {
		matched = parsed.apply(entries)
	}
	query.Matches = textbuf.New().Int(int64(len(matched))).Str(" of ").Int(int64(len(entries))).Str(" entries").String()

	page := Paginate(len(matched), view.Page, view.Size)
	shown := PageRows(matched, page)

	rows := make([]RowView, 0, len(shown))
	for index := range shown {
		rows = append(rows, auditRow(request, &shown[index]))
	}

	pager := auditPager(request, page)
	pager.Missing = missing

	exports := []LinkView{}
	if given {
		exports = auditExports(view.Filter)
	}

	return AdminPage(AdminPageView{
		Exports:       exports,
		ExportMissing: missing,
		ExportNote: textbuf.New().Str("An export holds the filtered entries, newest first, at most ").
			Int(auditExportMax).Str(".").String(),
		Table: TableSectionView{
			Title: "Audit trail", Query: query, Pager: pager,
			Table: TableView{
				Name: "Audit trail",
				Headers: []ColumnHeaderView{
					{Label: wordTime, Kind: ColumnKindTime}, {Label: auditWordActor, Kind: ColumnKindText},
					{Label: "Event", Kind: ColumnKindText}, {Label: "Device or target", Kind: ColumnKindText},
					{Label: auditWordResult, Kind: ColumnKindState}, {Label: wordSummary, Kind: ColumnKindText},
				},
				Rows:     rows,
				Missing:  missing,
				Controls: true,
				Empty:    &StateHeroView{Kind: HeroNoData, Sentence: "No audit entry matches the filter."},
			},
		},
		Form: manageForm(request),
	}), nil
}

// auditRow answers the row of one entry.
func auditRow(request *PageRequest, entry *AuditEntry) RowView {
	target := TextCell(Own(entry.Target))
	if _, err := FindDevice(request.Snapshot.Views, entry.Target); err == nil {
		target = LinkCell(Own(entry.Target), deviceTabHref(request, entry.Target, tabDeviceDashboard))
	}

	return RowView{
		ID: entry.ID, Name: entry.Event + " " + entry.ID,
		EyeHref: rowAddress(request, entry.ID),
		Opened:  request.Address.View.Row == entry.ID,
		Cells: []CellView{
			whenCell(request, entry.At), TextCell(Own(entry.Actor)), MonoCell(Own(entry.Event)),
			target, StatusCell(AuditResultStatus(entry.Result)), TextCell(Own(entry.Summary)),
		},
	}
}

// auditRangeMenu answers the time range menu: each item writes the after
// term into the filter, and the last removes both time terms.
func auditRangeMenu(request *PageRequest) MenuView {
	filter := RemoveFilterTerm(request.Address.View.Filter, auditTermBefore)
	now := request.Snapshot.Now.UTC()

	item := func(label, text string) ActionView {
		address := request.Address
		address.View.Filter = text
		address.View.Page = 0
		address.View.Row = ""

		return ActionView{Label: label, Href: address.String()}
	}

	return MenuView{Label: wordTime, Items: []ActionView{
		item("Last hour", setFixedFilterTerm(filter, auditTermAfter, now.Add(-time.Hour).Format(auditTimeLayout))),
		item("Last day", setFixedFilterTerm(filter, auditTermAfter, now.Add(-24*time.Hour).Format(auditTimeLayout))),
		item("Last week", setFixedFilterTerm(filter, auditTermAfter, now.Add(-7*24*time.Hour).Format(auditTimeLayout))),
		item("Any time", RemoveFilterTerm(filter, auditTermAfter)),
	}}
}

// auditPager answers the pagination row of the audit table.
func auditPager(request *PageRequest, page PageWindow) *PagerView {
	at := func(number int) string {
		address := request.Address
		address.View.Page = number
		address.View.Row = ""

		return address.String()
	}

	return &PagerView{
		Noun: auditNoun, Page: page, Action: request.Address.Path(), Hidden: treeViewHidden(request),
		FirstHref: at(1), PrevHref: at(max(page.Number-1, 1)),
		NextHref: at(min(page.Number+1, page.Pages)), LastHref: at(page.Pages),
	}
}

// auditExports answers the two export links of the filtered entries.
func auditExports(filter string) []LinkView {
	link := func(format string) string {
		query := url.Values{}
		query.Set(paramFormat, format)
		if filter != "" {
			query.Set(paramFilter, filter)
		}

		return withQuery(AuditExportPath, query)
	}

	return []LinkView{{Label: "Export CSV", Href: link(auditFormatCSV)}, {Label: "Export JSON", Href: link(auditFormatJSON)}}
}

// auditPanel builds the side panel of an entry: the whole entry, the task it
// belongs to, and the diff when it changed a device's configuration, which
// is when the device's history holds a version recorded at the entry's time.
// While the entries are missing, nobody can say what the address names, so the
// panel holds their state alone.
func auditPanel(ctx context.Context, request *PageRequest) (templ.Component, error) {
	held := partFact(ctx, request.Source.ConfigHistoryPart, partConfigHistory, auditAllEntries)
	if missing := held.missing(); missing != nil {
		return PanelContent(PanelView{CloseHref: rowAddress(request, ""), Missing: missing}), nil
	}
	auditPage, _ := held.Value()
	entries := auditPage.Entries

	wanted := request.Address.View.Row
	index := -1
	for at := range entries {
		if entries[at].ID == wanted {
			index = at
		}
	}
	if index < 0 {
		return nil, opererr.Wrap(ErrObjectUnknown,
			textbuf.New().Str("The audit trail holds no entry ").Quoted(wanted).Str(".").String(),
			"The address names an entry the hub does not keep, so there is nothing to show.",
			"open the audit page and choose an entry from its table")
	}
	entry := &entries[index]

	rows := []ValueView{
		{Label: "Entry", Text: Own(entry.ID), Mono: true, Copy: true},
		{Label: wordTime, Text: Own(whenText(request, entry.At))},
		{Label: auditWordActor, Text: Own(entry.Actor)},
		{Label: "Event", Text: Own(entry.Event), Mono: true},
		{Label: "Device or target", Text: Own(entry.Target)},
		{Label: devicesWordDevices, Text: Own(countText(entry.Devices))},
		{Label: auditWordResult, Status: AuditResultStatus(entry.Result)},
		{Label: wordSummary, Text: Own(entry.Summary)},
	}
	if entry.TaskID != "" {
		task := Address{Kind: ObjectTasks, View: ViewParams{Row: entry.TaskID, TreeView: request.Address.View.TreeView}}
		rows = append(rows, ValueView{Label: "Task", Text: Own(entry.TaskID), Href: task.String()})
	}

	view := PanelDiffView{Panel: PanelView{
		Title: entry.Event, CloseHref: rowAddress(request, ""),
		Cards: []PanelCardView{{Title: "Entry", Rows: rows}},
	}}

	var err error
	view.Diff, view.Missing, err = auditDiff(ctx, request, entry)
	if err != nil {
		return nil, err
	}

	return PanelWithDiff(view), nil
}

// auditDiff answers the configuration diff of an entry, and nil for an entry
// that changed no configuration: one about no single device of the estate, or
// one whose device's history holds no version recorded at the entry's time. The
// oldest version has no earlier one, and answers nil. When the versions or their
// texts cannot be read, it answers their state.
func auditDiff(ctx context.Context, request *PageRequest, entry *AuditEntry) (*DiffView, *Shown, error) {
	_, err := FindDevice(request.Snapshot.Views, entry.Target)
	if errors.Is(err, ErrObjectUnknown) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}

	held := configVersions(ctx, request, entry.Target)
	if missing := held.missing(); missing != nil {
		return nil, missing, nil
	}
	list, _ := held.Value()
	versions := list.Versions

	for index := range versions {
		if !versions[index].At.Equal(entry.At) {
			continue
		}
		compared, diffErr := versionDiff(ctx, request, entry.Target, versions, versions[index].Version)
		if diffErr != nil {
			return nil, nil, diffErr
		}

		return compared.diff, compared.missing, nil
	}

	return nil, nil, nil
}

// auditExport answers the filtered audit entries as CSV or JSON. It is the
// handler of AuditExportPath.
type auditExport struct {
	source *Parts
}

// newAuditExportHandler answers the export handler over source.
func newAuditExportHandler(source *Parts) http.Handler {
	return &auditExport{source: source}
}

// auditRecord is one entry as the JSON export writes it.
type auditRecord struct {
	ID      string    `json:"id"`
	At      time.Time `json:"time"`
	Actor   string    `json:"actor"`
	Event   string    `json:"event"`
	Target  string    `json:"target"`
	Devices int       `json:"devices"`
	Result  string    `json:"result"`
	Summary string    `json:"summary"`
	TaskID  string    `json:"task,omitempty"`
}

// auditColumns is the header row of the CSV export.
var auditColumns = []string{"id", "time", "actor", "event", "target", "devices", "result", "summary", "task"}

func (export *auditExport) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	format := query.Get(paramFormat)
	if !slices.Contains([]string{auditFormatCSV, auditFormatJSON}, format) {
		answerRefusal(w, auditFormatRefused(format), http.StatusBadRequest)
		return
	}

	parsed, err := parseAuditQuery(query.Get(paramFilter))
	if err != nil {
		answerRefusal(w, err, http.StatusBadRequest)
		return
	}

	if export.source.ConfigHistoryPart == nil {
		refusal := partNotAvailable("The audit export")
		answerRefusal(w, refusal, refusalStatus(refusal))
		return
	}
	auditPage, err := export.source.AuditEntries(r.Context(), AuditQuery{})
	if err != nil {
		answerRefusal(w, err, refusalStatus(err))
		return
	}

	kept := parsed.apply(auditPage.Entries)
	kept = kept[:min(len(kept), auditExportMax)]

	var body bytes.Buffer
	contentType := "text/csv; charset=utf-8"
	if format == auditFormatJSON {
		contentType = "application/json"
		err = writeAuditJSON(&body, kept)
	} else {
		err = writeAuditCSV(&body, kept)
	}
	if err != nil {
		answerRefusal(w, err, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\"audit."+format+"\"")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	w.Write(body.Bytes()) //nolint:errcheck // the answer is committed; a failed write means the browser left
}

// csvFormulaLeads are the first characters that make a spreadsheet read a
// CSV cell as a formula: equals, plus, minus, at, tab and carriage return.
const csvFormulaLeads = "=+-@\t\r"

// csvCell answers text as a cell no spreadsheet runs: a cell that would start
// a formula is prefixed with a single quote, which a spreadsheet shows as
// text. The audit trail carries text from devices and operators, so a cell
// such as "=HYPERLINK(...)" would otherwise run on the reader's machine.
func csvCell(text string) string {
	if text != "" && strings.IndexByte(csvFormulaLeads, text[0]) >= 0 {
		return "'" + text
	}

	return text
}

// writeAuditCSV writes the header row, then one row per entry, every cell
// through csvCell.
func writeAuditCSV(body *bytes.Buffer, entries []AuditEntry) error {
	writer := csv.NewWriter(body)
	if err := writer.Write(auditColumns); err != nil {
		return err
	}
	for index := range entries {
		entry := &entries[index]
		record := []string{
			entry.ID, entry.At.UTC().Format(time.RFC3339), entry.Actor, entry.Event, entry.Target,
			countText(entry.Devices), entry.Result.Key(), entry.Summary, entry.TaskID,
		}
		for cell := range record {
			record[cell] = csvCell(record[cell])
		}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	writer.Flush()

	return writer.Error()
}

// writeAuditJSON writes the entries as one JSON array.
func writeAuditJSON(body *bytes.Buffer, entries []AuditEntry) error {
	records := make([]auditRecord, 0, len(entries))
	for index := range entries {
		entry := &entries[index]
		records = append(records, auditRecord{
			ID: entry.ID, At: entry.At.UTC(), Actor: entry.Actor, Event: entry.Event, Target: entry.Target,
			Devices: entry.Devices, Result: entry.Result.Key(), Summary: entry.Summary, TaskID: entry.TaskID,
		})
	}

	return json.NewEncoder(body).Encode(records)
}

// auditFormatRefused is the refusal for an export format that is not csv or
// json.
func auditFormatRefused(format string) error {
	return opererr.New(
		textbuf.New().Str("The audit export has no format ").Quoted(format).Str(".").String(),
		"The export writes the filtered entries as CSV or JSON only.",
		"ask "+AuditExportPath+"?format=csv or ?format=json")
}
