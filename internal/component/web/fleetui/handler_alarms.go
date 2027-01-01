// Design: docs/architecture/fleet-interface.md -- the alarm tabs and the alarm side panel
// Related: register_activity_pages.go -- registers the pages, the fields, the columns and the alarm tabs used here
// Related: handler_tasks.go -- the table helpers the alarm tabs share with the task tabs
// Related: summary.go -- TopAlarms, the dashboard card's order, which this table's default order follows
//
// An Alarms tab lists the alarms open on the devices of its object, the
// estate's own included on the estate, in a table: severity, device, alarm,
// detail, since, duration. The default order is the most severe first, then
// the oldest. Each estate, group node and device has an Alarms tab showing
// the open alarms of its scope. A row's side panel shows the alarm's history
// on its device over the last week and links to the device tab where the
// condition can be examined.

package fleetui

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// alarmsSubject names the rows of the alarm table in a refusal and a count.
const alarmsSubject = "alarms"

// The sortable columns of the alarm table, as a sort parameter names them.
// The severity comes first, so it is the default sort.
const (
	alarmColumnSeverity = "severity"
	alarmColumnDevice   = "device"
	alarmColumnKind     = "kind"
	alarmColumnSince    = "since"
)

// bugAlarmKind is what a refused registration of an alarm kind's tab names.
const bugAlarmKind = "the alarm kind"

// The words the alarm and task pages share: wordDetail labels the sentence
// that says what is wrong, in an alarm and in a health check; wordKind labels
// what an alarm or a task is about.
const (
	wordDetail = "Detail"
	wordKind   = "Kind"
	wordSince  = "Since"
)

// wordOpenAlarms titles the alarms still open, on the alarm page, a dashboard
// and a device's panel.
const (
	wordOpenAlarms      = "Open alarms"
	activityFlagCause   = "cause"
	alarmsDegradedNote  = "The alarm list may be incomplete"
	alarmsHubDeviceName = "This hub"
)

// alarmHistorySpan is how far back the side panel of an alarm shows the
// alarm history of its device.
const alarmHistorySpan = 7 * 24 * time.Hour

// alarmRow is one open alarm with the view of the device it is about, which
// is nil for an alarm of the hub itself. It points into the request's
// snapshot, which outlives the table.
type alarmRow struct {
	Alarm  Alarm
	Device *DeviceView
}

// The filter grammar and the sortable columns of the alarm table. init()
// fills both, and nothing removes from either.
var (
	alarmFilters = NewFilterSchema[alarmRow](alarmsSubject, alarmContains, alarmLabel)
	alarmColumns = NewColumnSet[alarmRow](alarmsSubject)
)

// alarmTabs holds the device tab on which the condition of each alarm kind
// can be examined. Safe for concurrent use.
var alarmTabs struct {
	mu   sync.RWMutex
	tabs map[string]string
}

// mustRegisterAlarmTab registers the device tab of an alarm kind. Call it
// from init() in a register file. It panics on an empty kind or tab and on a
// kind already registered: each is a defect of the build's composition.
func mustRegisterAlarmTab(kind, tab string) {
	if kind == "" {
		registrationBug(bugAlarmKind, kind, alarmsSubject, bugUnnamed)
	}
	if tab == "" {
		registrationBug(bugAlarmKind, kind, alarmsSubject, "names no device tab")
	}

	alarmTabs.mu.Lock()
	defer alarmTabs.mu.Unlock()

	if _, held := alarmTabs.tabs[kind]; held {
		registrationBug(bugAlarmKind, kind, alarmsSubject, bugTwice)
	}
	if alarmTabs.tabs == nil {
		alarmTabs.tabs = make(map[string]string)
	}
	alarmTabs.tabs[kind] = tab
}

// alarmTab answers the device tab registered for an alarm kind, or false.
func alarmTab(kind string) (string, bool) {
	alarmTabs.mu.RLock()
	defer alarmTabs.mu.RUnlock()

	tab, held := alarmTabs.tabs[kind]

	return tab, held
}

// registerAlarmFields registers the fields an alarm filter may name. The
// labels of the alarm's device are fields too, through the schema's label
// reader.
func registerAlarmFields() {
	alarmFilters.MustRegisterField(TextField(activityFieldSeverity, alarmSeverityKeys[1:], func(row *alarmRow) string {
		return row.Alarm.Severity.Key()
	}))
	alarmFilters.MustRegisterField(TextField(activityFieldKind, nil, func(row *alarmRow) string {
		return row.Alarm.Kind
	}))
	alarmFilters.MustRegisterField(TextField(activityFieldDevice, nil, func(row *alarmRow) string {
		return row.Alarm.Device
	}))
	alarmFilters.MustRegisterField(TextField(fieldState, displayStateKeys[1:], func(row *alarmRow) string {
		if row.Device == nil {
			return ""
		}

		return row.Device.State.Key()
	}))
	alarmFilters.MustRegisterFlag(activityFlagCause, func(row *alarmRow) bool {
		return row.Alarm.Hidden()
	})
}

// registerAlarmColumns registers the columns the alarm table sorts by. The
// severity comes first and is the default: the most severe first, then the
// oldest, as the alarms card orders them.
func registerAlarmColumns() {
	alarmColumns.MustRegister(Column[alarmRow]{Key: alarmColumnSeverity, Compare: func(a, b *alarmRow) int {
		if order := cmp.Compare(a.Alarm.Severity, b.Alarm.Severity); order != 0 {
			return order
		}

		return a.Alarm.Since.Compare(b.Alarm.Since)
	}})
	alarmColumns.MustRegister(Column[alarmRow]{Key: alarmColumnDevice, Compare: func(a, b *alarmRow) int {
		return strings.Compare(a.Alarm.Device, b.Alarm.Device)
	}})
	alarmColumns.MustRegister(Column[alarmRow]{Key: alarmColumnKind, Compare: func(a, b *alarmRow) int {
		return strings.Compare(a.Alarm.Kind, b.Alarm.Kind)
	}})
	alarmColumns.MustRegister(Column[alarmRow]{Key: alarmColumnSince, Compare: func(a, b *alarmRow) int {
		return a.Alarm.Since.Compare(b.Alarm.Since)
	}})
}

// alarmContains reports whether an alarm holds a bare word of a filter,
// which arrives in lower case: in its device, its kind, its summary or its
// detail.
func alarmContains(row *alarmRow, needle string) bool {
	for _, text := range []string{row.Alarm.Device, row.Alarm.Kind, row.Alarm.Summary, row.Alarm.Detail} {
		if strings.Contains(strings.ToLower(text), needle) {
			return true
		}
	}

	return false
}

// alarmLabel answers a label of the alarm's device. An alarm of the hub
// itself carries none.
func alarmLabel(row *alarmRow, key string) (string, bool) {
	if row.Device == nil {
		return "", false
	}

	return row.Device.Label(key)
}

// scopedAlarms answers the alarms the page lists, joined with their devices:
// every open alarm on the estate, the hub's own included, and the alarms of
// the group's devices on a group node. It refuses a group no device is in. While
// the alarms are missing it lists none, and the caller shows their state.
func scopedAlarms(request *PageRequest) ([]alarmRow, []DeviceView, error) {
	devices, err := activityDevices(request)
	if err != nil {
		return nil, nil, err
	}

	alarms, _ := request.Snapshot.Alarms.Value()
	if request.Address.Kind != ObjectEstate {
		alarms = ScopeAlarms(alarms, devices)
	}

	views := request.Snapshot.Views
	byName := make(map[string]*DeviceView, len(views))
	for index := range views {
		byName[views[index].Device.Name] = &views[index]
	}

	// An alarm of the hub itself names no device, and one whose device left
	// the estate names one the snapshot does not hold: either row carries no
	// device view, so it has no state and no labels to filter on.
	rows := make([]alarmRow, 0, len(alarms))
	for index := range alarms {
		rows = append(rows, alarmRow{Alarm: alarms[index], Device: byName[alarms[index].Device]})
	}

	return rows, devices, nil
}

func alarmsHasCauseFilter(raw string) bool {
	target := filterFlagKey + filterFieldSeparator + activityFlagCause
	for term := range strings.FieldsSeq(raw) {
		if strings.EqualFold(term, target) {
			return true
		}
	}
	return false
}

func partitionAlarmRows(allRows []alarmRow) (shown, hidden []alarmRow, hiddenByCause map[string]int) {
	hiddenByCause = make(map[string]int)
	for index := range allRows {
		if allRows[index].Alarm.Hidden() {
			hidden = append(hidden, allRows[index])
			hiddenByCause[allRows[index].Alarm.HiddenBehindID]++
			continue
		}
		shown = append(shown, allRows[index])
	}
	return shown, hidden, hiddenByCause
}

func alarmSummaryView(request *PageRequest, shownCount, hiddenCount int) *TableSummaryView {
	missing := request.Snapshot.Alarms.missing()
	alarmsList, hasAlarmsList := request.Snapshot.AlarmsList.Value()
	degraded := hasAlarmsList && alarmsList.Degraded
	if missing != nil && !degraded {
		return nil
	}
	shownAddr := Address{Kind: request.Address.Kind, Group: request.Address.Group, Device: request.Address.Device, Tab: request.Address.Tab, View: linkView(request)}
	hiddenAddr := shownAddr
	hiddenAddr.View.Filter = filterFlagKey + filterFieldSeparator + activityFlagCause

	reason := ""
	if degraded {
		reason = alarmsList.DegradedReason
	}
	return &TableSummaryView{
		ShownText:      countText(shownCount) + " open",
		ShownHref:      shownAddr.String(),
		HiddenText:     countText(hiddenCount) + " hidden behind their cause",
		HiddenHref:     hiddenAddr.String(),
		Degraded:       degraded,
		DegradedNote:   alarmsDegradedNote,
		DegradedReason: reason,
	}
}

// alarmsContent builds the content of an Alarms tab: the table stack over the
// open alarms of the object, filtered, sorted and paged by the address. A
// filter or a sort the table refuses is shown under the field, and the rows
// are then those before it. While the alarms are missing, the table, the counts
// and the menu of their kinds hold their state.
func alarmsContent(_ context.Context, request *PageRequest) (templ.Component, error) {
	allRows, devices, err := scopedAlarms(request)
	if err != nil {
		return nil, err
	}

	shownRows, hiddenRows, hiddenByCause := partitionAlarmRows(allRows)
	hasCause := alarmsHasCauseFilter(request.Address.View.Filter)
	rows := shownRows
	if hasCause {
		rows = hiddenRows
	}

	view := request.Address.View

	kept, refused := rows, make([]error, 0, 2)
	filter, err := alarmFilters.Parse(view.Filter, LabelKeys(devices))
	if err != nil {
		refused = append(refused, err)
	}
	if err == nil {
		kept = filter.Apply(rows)
	}

	sorted, err := alarmColumns.Sort(kept, view.Sort)
	if err != nil {
		refused = append(refused, err)
		sorted, err = alarmColumns.Sort(kept, SortSpec{})
		if err != nil {
			return nil, err
		}
	}

	page := Paginate(len(sorted), view.Page, view.Size)
	missing := request.Snapshot.Alarms.missing()

	matches := activityMatches(len(sorted), len(rows), alarmsSubject)
	kinds := activityFilterMenu(request, wordKind, activityFieldKind, alarmKindsInUse(rows), alarmKindsInUse(rows))
	kinds.Missing = missing
	menus := []MenuView{
		activityFilterMenu(request, "Severity", activityFieldSeverity, alarmSeverityKeys[1:], alarmSeverityWords[1:]), kinds,
	}

	query := activityQuery(request, "fleet-alarms-filter",
		"Filter alarms, as in severity:critical kind:component-down device:edge-lon-04", matches, refusalsText(refused), menus)
	query.Missing = missing
	pager := activityPager(request.Address, page, alarmsSubject)
	pager.Missing = missing
	table := alarmTable(request, PageRows(sorted, page), hiddenByCause, hasCause)
	table.Missing = missing

	return TableSection(TableSectionView{
		Title:   wordOpenAlarms,
		Summary: alarmSummaryView(request, len(shownRows), len(hiddenRows)),
		Query:   query,
		Pager:   pager,
		Table:   table,
	}), nil
}

// alarmKindsInUse answers the kinds of alarms, each once, in text order.
func alarmKindsInUse(rows []alarmRow) []string {
	kinds := make([]string, 0, len(rows))
	for index := range rows {
		kinds = append(kinds, rows[index].Alarm.Kind)
	}
	slices.Sort(kinds)

	return slices.Compact(kinds)
}

func alarmDetailText(alarm *Alarm, hiddenCount int, hasCause bool) string {
	detail := alarm.Detail
	if hasCause && alarm.Hidden() {
		cause := alarm.HiddenBehindSummary
		if cause == "" {
			cause = alarm.HiddenBehindKind
		}
		if cause == "" {
			cause = alarm.HiddenBehindID
		}
		note := "Hidden behind: " + cause
		if detail == "" {
			return note
		}
		return detail + " — " + note
	}
	if hiddenCount > 0 {
		note := countText(hiddenCount) + " hidden behind this"
		if detail == "" {
			return note
		}
		return detail + " — " + note
	}
	return detail
}

// alarmTable answers the table of one page of alarms.
func alarmTable(request *PageRequest, rows []alarmRow, hiddenByCause map[string]int, hasCause bool) TableView {
	table := TableView{
		Name:     wordOpenAlarms,
		Headers:  alarmHeaders(request),
		Rows:     make([]RowView, 0, len(rows)),
		Controls: true,
		Empty:    alarmsEmpty(request),
	}

	now := request.Snapshot.Now
	opened := request.Address.View.Row

	for index := range rows {
		row := &rows[index]
		alarm := &row.Alarm
		detail := alarmDetailText(alarm, hiddenByCause[alarm.ID], hasCause)

		table.Rows = append(table.Rows, RowView{
			ID:      alarm.ID,
			Name:    alarm.Summary,
			EyeHref: activityRowHref(request.Address, alarm.ID),
			Opened:  alarm.ID == opened,
			Cells: []CellView{
				StatusCell(AlarmStatus(alarm.Severity)),
				alarmDeviceCell(request, row),
				TextCell(Own(alarm.Summary)),
				TextCell(Own(detail)),
				TimeCell(Own(RelativeTime(now.Sub(alarm.Since))), activityTime(alarm.Since)),
				TextCell(Own(activityDuration(now.Sub(alarm.Since)))),
			},
		})
	}

	return table
}

// alarmDeviceCell answers the device cell of an alarm: the device's icon with
// its state and its name, linking to it; "This hub" for an alarm of the
// hub itself; the bare name of a device the estate no longer holds.
func alarmDeviceCell(request *PageRequest, row *alarmRow) CellView {
	if row.Alarm.Device == "" {
		return TextCell(Own(alarmsHubDeviceName))
	}
	if row.Device == nil {
		return TextCell(Own(row.Alarm.Device))
	}

	icon := ObjectIconView{Icon: iconDevice, Status: DisplayStatus(row.Device.State), Marked: true}

	return ObjectCell(icon, Own(row.Alarm.Device), deviceAddress(request, row.Alarm.Device).String())
}

// alarmHeaders answers the header cells of the alarm table, each sortable
// one linking to the sort by it, the other way when it is the sort column.
func alarmHeaders(request *PageRequest) []ColumnHeaderView {
	return []ColumnHeaderView{
		alarmHeader(request, "Severity", ColumnKindState, alarmColumnSeverity),
		alarmHeader(request, devicesWordDevice, ColumnKindText, alarmColumnDevice),
		alarmHeader(request, "Alarm", ColumnKindText, alarmColumnKind),
		{Label: wordDetail, Kind: ColumnKindText},
		alarmHeader(request, wordSince, ColumnKindTime, alarmColumnSince),
		{Label: "Duration", Kind: ColumnKindTime},
	}
}

// alarmHeader answers one sortable header cell.
func alarmHeader(request *PageRequest, label string, kind ColumnKind, column string) ColumnHeaderView {
	current := request.Address.View.Sort
	if current.Column == "" {
		current.Column = alarmColumnSeverity
	}

	header := ColumnHeaderView{Label: label, Kind: kind}
	target := request.Address
	target.View.Page = 1
	target.View.Sort = SortSpec{Column: column}

	if current.Column == column {
		header.Sort = SortMarkAscending
		if current.Descending {
			header.Sort = SortMarkDescending
		}
		target.View.Sort.Descending = !current.Descending
	}
	header.SortHref = target.String()

	return header
}

// alarmsIncompleteDetail is what a place with no alarm to show says while the
// alarm list may be incomplete.
const alarmsIncompleteDetail = "The alarm list may be incomplete, so an alarm that is not listed can be open. To see why, run: ze show doctor"

// alarmsEmpty is the state of an alarm table with no row: no match for a
// filter, with the way to clear it, or no alarm open at all. While the list may
// be incomplete, neither says that the devices are well.
func alarmsEmpty(request *PageRequest) *StateHeroView {
	degraded, _ := alarmsDegraded(request)
	if request.Address.View.Filter == "" {
		if degraded {
			return &StateHeroView{Kind: HeroNoData, Sentence: "No open alarm is listed here.", Detail: alarmsIncompleteDetail}
		}

		return &StateHeroView{
			Kind:     HeroNoData,
			Sentence: "No alarm is open here.",
			Detail:   "Every condition the hub watches on these devices is as it should be.",
		}
	}

	cleared := request.Address
	cleared.View.Filter = ""
	cleared.View.Page = 1
	cleared.View.Row = ""

	detail := "The filter keeps none of the alarms open here."
	if degraded {
		detail = alarmsIncompleteDetail
	}

	return &StateHeroView{
		Kind:     HeroNoData,
		Sentence: "No alarms match this filter.",
		Detail:   detail,
		Action:   &ActionView{Label: wordClearFilter, Icon: glyphClose, Href: cleared.String()},
	}
}

// alarmSidePanel builds the side panel of the alarm the address names: the
// alarm, its history on its device over the last week, and the link to the
// device tab where its condition can be examined. While the alarms are missing,
// nobody can say what the address names, so the panel holds their state alone.
func alarmSidePanel(ctx context.Context, request *PageRequest) (templ.Component, error) {
	rows, _, err := scopedAlarms(request)
	if err != nil {
		return nil, err
	}

	closed := request.Address
	closed.View.Row = ""

	if missing := request.Snapshot.Alarms.missing(); missing != nil {
		return PanelContent(PanelView{CloseHref: closed.String(), Missing: missing}), nil
	}

	id := request.Address.View.Row

	var row *alarmRow
	for index := range rows {
		if rows[index].Alarm.ID == id {
			row = &rows[index]
		}
	}
	if row == nil {
		return nil, alarmUnknown(id)
	}

	panel := PanelView{
		Title:     row.Alarm.Summary,
		CloseHref: closed.String(),
		Icon:      ObjectIconView{Icon: iconAlert, Status: AlarmStatus(row.Alarm.Severity), Marked: true},
		Cards:     []PanelCardView{alarmCard(request, row)},
	}

	hiddenChildren := make([]Alarm, 0)
	for index := range rows {
		if rows[index].Alarm.HiddenBehindID == row.Alarm.ID {
			hiddenChildren = append(hiddenChildren, rows[index].Alarm)
		}
	}
	if len(hiddenChildren) > 0 {
		panel.Cards = append(panel.Cards, alarmHiddenChildrenCard(request, hiddenChildren))
	}

	if row.Alarm.Device == "" {
		return PanelContent(panel), nil
	}

	history := partFact(ctx, request.Source.ActivityPart, partActivity,
		func(part ActivityPart, ctx context.Context) (AlarmHistory, error) {
			return part.AlarmHistory(ctx, row.Alarm.Device)
		})
	panel.Cards = append(panel.Cards, alarmHistoryCard(request, row, history))

	return PanelContent(panel), nil
}

// alarmUnknown is the refusal of an alarm the page does not list: it cleared,
// or the address names an alarm of another object.
func alarmUnknown(id string) error {
	problem := textbuf.New().Str("No open alarm here is named ").Quoted(id).Str(".").String()

	return opererr.Wrap(ErrObjectUnknown, problem,
		"The alarm cleared since the address was made, or it belongs to another object, so there are no details to show.",
		"open the alarm again from the table")
}

// alarmCard answers the card of the alarm itself.
func alarmCard(request *PageRequest, row *alarmRow) PanelCardView {
	alarm := &row.Alarm
	now := request.Snapshot.Now

	device := ValueView{Label: devicesWordDevice, Text: Own(alarmsHubDeviceName)}
	if alarm.Device != "" {
		device.Text = Own(alarm.Device)
	}
	if row.Device != nil {
		device = ValueView{
			Label: devicesWordDevice, Text: Own(alarm.Device), Href: deviceAddress(request, alarm.Device).String(), Icon: iconDevice,
		}
	}

	rows := []ValueView{
		{Label: "Severity", Status: AlarmStatus(alarm.Severity)},
		device,
		{Label: wordKind, Text: Own(alarm.Kind), Mono: true},
		{Label: "Alarm", Text: Own(alarm.Summary)},
		{Label: wordDetail, Text: Own(alarm.Detail)},
		{Label: wordSince, Text: Own(activityTime(alarm.Since))},
		{Label: "Open for", Text: Own(activityDuration(now.Sub(alarm.Since)))},
		{Label: "Identifier", Text: Own(alarm.ID), Mono: true, Copy: true},
	}
	if alarm.Hidden() {
		cause := alarm.HiddenBehindSummary
		if cause == "" {
			cause = alarm.HiddenBehindKind
		}
		if cause == "" {
			cause = alarm.HiddenBehindID
		}
		causeTarget := request.Address
		causeTarget.View.Filter = alarmFilterWithoutHasCause(causeTarget.View.Filter)
		causeTarget.View.Page = 1
		causeTarget.View.Row = alarm.HiddenBehindID
		rows = append(rows, ValueView{Label: "Hidden behind", Text: Own(cause), Href: causeTarget.String()})
	}

	return PanelCardView{Title: "Alarm", Rows: rows}
}

func alarmHiddenChildrenCard(request *PageRequest, children []Alarm) PanelCardView {
	ordered := sortAlarms(children)
	now := request.Snapshot.Now
	rows := make([]ValueView, 0, len(ordered))
	for index := range ordered {
		child := &ordered[index]
		target := request.Address
		target.View.Filter = alarmFilterWithHasCause(target.View.Filter)
		target.View.Page = 1
		target.View.Row = child.ID
		rows = append(rows, ValueView{
			Label: child.Kind,
			Text:  Own(child.Summary + " (" + RelativeTime(now.Sub(child.Since)) + ")"),
			Href:  target.String(),
		})
	}
	allTarget := request.Address
	allTarget.View.Filter = alarmFilterWithHasCause(allTarget.View.Filter)
	allTarget.View.Page = 1
	allTarget.View.Row = ""

	return PanelCardView{
		Title: "Hidden behind this alarm",
		Rows:  rows,
		Link:  &LinkView{Label: "View all hidden alarms", Href: allTarget.String()},
	}
}

func alarmFilterWithoutHasCause(raw string) string {
	target := filterFlagKey + filterFieldSeparator + activityFlagCause
	kept := make([]string, 0)
	for term := range strings.FieldsSeq(raw) {
		if !strings.EqualFold(term, target) {
			kept = append(kept, term)
		}
	}
	return strings.Join(kept, " ")
}

func alarmFilterWithHasCause(raw string) string {
	if alarmsHasCauseFilter(raw) {
		return raw
	}
	causeTerm := filterFlagKey + filterFieldSeparator + activityFlagCause
	if raw == "" {
		return causeTerm
	}
	return raw + " " + causeTerm
}

// alarmHistoryCard answers the alarms that opened or were still open on the
// alarm's device over the last week, newest first as the source answers
// them, and the link to the device tab where the condition is examined. A
// missing history shows its state.
func alarmHistoryCard(request *PageRequest, row *alarmRow, answer Fact[AlarmHistory]) PanelCardView {
	now := request.Snapshot.Now
	since := now.Add(-alarmHistorySpan)

	hist, given := answer.Value()
	rows := make([]ValueView, 0, len(hist.Events)+2)
	if given && hist.Degraded {
		note := alarmsDegradedNote
		if hist.DegradedReason != "" {
			note += ": " + hist.DegradedReason
		}
		rows = append(rows, ValueView{Label: "Incomplete history", Text: Own(note)})
	}
	for index := range hist.Events {
		event := &hist.Events[index]
		if event.Cleared && event.ClearedAt.Before(since) {
			continue
		}

		text := textbuf.New().Str(event.Severity.String()).Str(": ").Str(event.Summary)
		if event.Cleared {
			text.Str(", cleared after ").Str(activityDuration(event.ClearedAt.Sub(event.Opened)))
		}
		if !event.Cleared {
			text.Str(", still open")
		}
		switch event.Hidden {
		case AlarmHiddenYes:
			text.Str(", hidden behind a cause")
		case AlarmHiddenUnknown:
			text.Str(", hidden state unknown")
		case AlarmHiddenNo, AlarmHiddenUnspecified:
		}

		rows = append(rows, ValueView{Label: "Opened " + RelativeTime(now.Sub(event.Opened)), Text: Own(text.String())})
	}
	if given && hist.Truncated {
		rows = append(rows, ValueView{Label: "Retention", Text: Own("Older alarm history entries were trimmed.")})
	}
	if len(rows) == 0 {
		text := answer.Shown(func(AlarmHistory) string { return "No alarm opened on this device." })
		rows = append(rows, ValueView{Label: "Last week", Text: text})
	}

	return PanelCardView{
		Title: "History on " + row.Alarm.Device + " over the last week",
		Rows:  rows,
		Link:  alarmExamineLink(request, row),
	}
}

// alarmExamineLink answers the link to the device tab where the condition of
// the alarm can be examined. A kind no feature registered a tab for is
// examined on the device's dashboard, which shows every condition the hub
// holds on the device.
func alarmExamineLink(request *PageRequest, row *alarmRow) *LinkView {
	tab, registered := alarmTab(row.Alarm.Kind)
	if !registered {
		tab = TabDashboard
	}

	target := Address{Kind: ObjectDevice, Device: row.Alarm.Device, Tab: tab, View: linkView(request)}

	return &LinkView{Label: "Examine on the " + tabTitle(target) + " tab", Href: target.String()}
}
