// Design: docs/architecture/fleet-interface.md -- the devices table of the estate and of a group node, and its side panel
// Related: page_devices.templ -- draws the tab around the table section
// Related: handler_devices_action.go -- the actions of a selection and the route that answers them
// Related: register_devices_pages.go -- registers the pages and the action route
// Related: register_devices.go -- the filter fields and the sort columns the table uses
// Related: table.go -- QueryDevices, which filters, sorts and pages the rows
//
// The Devices tab of the estate and of every group node is one table over the
// devices of its object: the query row, the selection, the table and the
// pager. Filtering, sorting and paging happen here, on the server, so a page
// never holds more rows than it shows, and every link the table draws is an
// address that reproduces the view it opens.

package fleetui

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The names the devices table gives its parts and the tabs it links to.
const (
	// devicesTab is the tab the table is the content of.
	devicesTab = "devices"
	// devicesConsoleTab and devicesConfigTab are the device tabs a row's menu
	// opens.
	devicesConsoleTab = "console"
	devicesConfigTab  = "config"
	// devicesFormID is the id of the bulk form the row checkboxes belong to.
	devicesFormID = "fleet-devices-bulk"
	// devicesFilterID is the id of the filter field.
	devicesFilterID = "fleet-devices-filter"
	devicesTitle    = "Devices"
	// devicesPlaceholder shows the form of a filter in the empty field.
	devicesPlaceholder = "state:degraded,down site:lon"
	// devicesTimeLayout writes an exact time, in a tooltip and in the panel.
	devicesTimeLayout = "2006-01-02 15:04:05 UTC"
)

// The words of the table's headers, the panel's labels and the actions a
// row and the panel share.
const (
	devicesWordCPU         = "CPU"
	devicesWordMemory      = "Memory"
	devicesWordStorage     = "Storage"
	devicesWordUptime      = "Uptime"
	devicesWordDevice      = "Device"
	devicesWordDevices     = "Devices"
	devicesWordGroup       = "Group"
	devicesWordConnection  = "Connection"
	devicesWordState       = "State"
	devicesWordLabels      = "Labels"
	devicesWordVersion     = "Version"
	devicesWordConfig      = "Config"
	devicesWordLastSeen    = "Last seen"
	devicesWordAlarms      = "Alarms"
	devicesWordHealth      = "Health"
	devicesWordName        = "Name"
	devicesWordModel       = "Model"
	devicesWordOpenDevice  = "Open device"
	devicesWordOpenConsole = "Open console"
	devicesWordDiagnostic  = "Run diagnostic"
	devicesWordPushConfig  = "Push config"
	devicesWordLabel       = "Label"
	devicesWordAddress     = "Management address"
	devicesWordReported    = "Reported"
	devicesWordLastSample  = "Last sample"
)

// The words of what a device reports about itself, in its panel, its
// dashboard, its System tab and the tree.
const (
	devicesWordSerial   = "Serial number"
	devicesWordSoftware = "Software version"
)

// devicesLabelJoin joins a label's key and value, as a tag and a
// label:key=value term write them.
const devicesLabelJoin = "="

// devicesLabelItemsMax bounds the items of the assisted Label menu: an estate
// with more label values than this is filtered by typing the term.
const devicesLabelItemsMax = 24

// devicesPanelAlarmsMax is how many open alarms the side panel lists.
const devicesPanelAlarmsMax = 3

// The sentences a refused part of the address adds to its refusal, saying
// what the table shows instead. When a previous valid filter or sort was
// active on the page, it stays in place; a fresh address with no earlier one
// falls back to the unfiltered table or the default order.
const (
	devicesUnfiltered = "The table below shows every device of this page, unfiltered: the page keeps no previous rows to show instead."
	devicesKeptFilter = "The table below keeps the last valid filter."
	devicesUnsorted   = "The table below is in its default order."
	devicesKeptSort   = "The table below keeps the last valid order."
)

// devicesColumn is one column of the table: its stable browser-preference
// key, its header, whether hiding it is locked, and the sort column that orders
// it (empty when sorting is disabled).
type devicesColumn struct {
	col     string
	label   string
	kind    ColumnKind
	key     string
	numeric bool
	locked  bool
}

// devicesColumns column keys referenced by the table and client column picker.
const (
	devicesColumnDevice = "device"
	devicesColumnConfig = "config"
)

// devicesColumns are the columns of the table after the selection, in the
// order deviceCells fills them. The sort keys are the ones register_devices.go
// registers.
var devicesColumns = []devicesColumn{
	{col: devicesColumnDevice, label: devicesWordDevice, kind: ColumnKindText, key: fieldName, locked: true},
	{col: "state", label: devicesWordState, kind: ColumnKindState, key: fieldState, locked: true},
	{col: "labels", label: devicesWordLabels, kind: ColumnKindTag},
	{col: "version", label: devicesWordVersion, kind: ColumnKindText, key: fieldVersion},
	{col: devicesColumnConfig, label: devicesWordConfig, kind: ColumnKindState, key: fieldConfig},
	{col: "uptime", label: devicesWordUptime, kind: ColumnKindTime, key: fieldUptime},
	{col: "last-seen", label: devicesWordLastSeen, kind: ColumnKindTime, key: fieldLastSeen},
	{col: "cpu", label: devicesWordCPU, kind: ColumnKindNumber, key: fieldCPU, numeric: true},
	{col: "memory", label: devicesWordMemory, kind: ColumnKindNumber, key: fieldMemory, numeric: true},
	{col: "alarms", label: devicesWordAlarms, kind: ColumnKindNumber, key: fieldAlarms, numeric: true},
}

// devicesContent builds the Devices tab of the estate or of a group node.
func devicesContent(ctx context.Context, request *PageRequest) (templ.Component, error) {
	view, err := devicesTabView(ctx, request)
	if err != nil {
		return nil, err
	}

	return DevicesTab(view), nil
}

// devicesScope answers the devices the table of the request's object holds:
// every device for the estate, the node's own for a group node. Only those
// two objects have a devices table.
func devicesScope(request *PageRequest) ([]DeviceView, error) {
	address := request.Address

	switch address.Kind {
	case ObjectEstate:
		return request.Snapshot.Views, nil
	case ObjectGroup:
		return groupDevicesIn(request.Snapshot, request.Snapshot.Views, address.Group)
	case ObjectDevice, ObjectTasks, ObjectAdmin:
		return nil, addressUnknown(address.Path())
	case ObjectUnspecified:
		panic(bugAddressKind)
	default:
		panic(bugAddressKind)
	}
}

// devicesTable is one answer of the table: the page of rows, the query that
// produced it, and the refusal of the part of the address the table dropped.
type devicesTable struct {
	answer DeviceAnswer
	// query is the query the rows answer. It differs from the address only
	// where the address was refused.
	query         DeviceQuery
	refusal       string
	filterRefused bool
	sortRefused   bool
	// unfiltered means the filter was refused with no previous valid filter to
	// keep, so the rows are every device of the object and none of them is known
	// to match.
	unfiltered bool
}

// queryDevicesTable answers the page of the table over scope that view asks
// for. A refused filter keeps the previous valid filter when one was carried
// (or drops to unfiltered on a fresh address), and a refused sort keeps the
// previous valid sort (or drops to the default order), each with its refusal.
func queryDevicesTable(snapshot *Snapshot, scope []DeviceView, view ViewParams) (devicesTable, error) {
	table := devicesTable{query: DeviceQuery{Filter: view.Filter, Sort: view.Sort, Page: view.Page, Size: view.Size}}
	refusals := make([]string, 0, 2)

	answer, err := queryDevicesIn(snapshot, scope, table.query)
	if errors.Is(err, ErrFilterRefused) {
		var refusal string
		answer, refusal, err = fallbackDeviceFilter(snapshot, scope, &table, view, err)
		refusals = append(refusals, refusal)
	}
	if errors.Is(err, ErrSortRefused) {
		var refusal string
		answer, refusal, err = fallbackDeviceSort(snapshot, scope, &table, view, err)
		refusals = append(refusals, refusal)
	}
	if err != nil {
		return devicesTable{}, err
	}

	table.answer = answer
	table.refusal = textbuf.New().Join(refusals, " ").Slice()

	return table, nil
}

// fallbackDeviceFilter reruns the previous valid filter when available, or
// drops to the unfiltered table when there is no earlier valid filter.
func fallbackDeviceFilter(
	snapshot *Snapshot, scope []DeviceView, table *devicesTable, view ViewParams, filterErr error,
) (DeviceAnswer, string, error) {
	table.filterRefused = true
	if view.PrevFilter != "" && view.PrevFilter != view.Filter {
		table.query.Filter = view.PrevFilter
		answer, err := queryDevicesIn(snapshot, scope, table.query)
		if !errors.Is(err, ErrFilterRefused) {
			return answer, devicesRefusalText(filterErr, devicesKeptFilter), err
		}
	}

	table.query.Filter = ""
	table.unfiltered = true
	answer, err := queryDevicesIn(snapshot, scope, table.query)

	return answer, devicesRefusalText(filterErr, devicesUnfiltered), err
}

// fallbackDeviceSort reruns the previous valid sort when available, or falls
// back to the default sort order.
func fallbackDeviceSort(
	snapshot *Snapshot, scope []DeviceView, table *devicesTable, view ViewParams, sortErr error,
) (DeviceAnswer, string, error) {
	table.sortRefused = true
	if view.PrevSort.Column != "" && view.PrevSort != view.Sort {
		table.query.Sort = view.PrevSort
		answer, err := queryDevicesIn(snapshot, scope, table.query)
		if !errors.Is(err, ErrSortRefused) {
			return answer, devicesRefusalText(sortErr, devicesKeptSort), err
		}
	}

	table.query.Sort = SortSpec{}
	answer, err := queryDevicesIn(snapshot, scope, table.query)

	return answer, devicesRefusalText(sortErr, devicesUnsorted), err
}

// devicesRefusalText writes a refusal for the query row: what was refused,
// how to write it, and what the table shows instead.
func devicesRefusalText(err error, instead string) string {
	refusal := refusalOf(err)

	return textbuf.New().Str(refusal.Problem()).Str(" Fix: ").Str(refusal.Fix()).Str(". ").Str(instead).Slice()
}

// defaultSavedFilter returns the default saved filter in saved, if any.
func defaultSavedFilter(saved Fact[[]SavedFilter]) (SavedFilter, bool) {
	filters, given := saved.Value()
	if !given {
		return SavedFilter{}, false
	}
	for index := range filters {
		if filters[index].Default {
			return filters[index], true
		}
	}

	return SavedFilter{}, false
}

// devicesTabView fills the Devices tab of the request's object.
func devicesTabView(ctx context.Context, request *PageRequest) (DevicesTabView, error) {
	scope, err := devicesScope(request)
	if err != nil {
		return DevicesTabView{}, err
	}

	saved := partFact(ctx, request.Source.ViewsPart, partViews, ViewsPart.SavedFilters)
	defaultSaved, hasDefault := defaultSavedFilter(saved)
	if hasDefault && request.Address.Kind == ObjectEstate {
		request.hasDefaultFilter = true
	}

	effectiveView := request.Address.View
	if request.hasDefaultFilter && !effectiveView.FilterCleared && effectiveView.Filter == "" {
		effectiveView.Filter = defaultSaved.Filter
	}

	table, err := queryDevicesTable(request.Snapshot, scope, effectiveView)
	if err != nil {
		return DevicesTabView{}, err
	}

	base := devicesBaseView(effectiveView, &table)
	if table.filterRefused || table.sortRefused {
		resolved := request.Address
		resolved.View = base
		// The rows are not those of the default filter, so the address says so, or
		// the next live update would apply it.
		resolved.View.FilterCleared = base.Filter == "" && request.hasDefaultFilter
		request.resolvedAddress = &resolved
		request.replaceURL = true
	}

	bulk, err := devicesBulk(ctx, request, scope, effectiveView.Filter, &table)
	if err != nil {
		return DevicesTabView{}, err
	}

	return DevicesTabView{Section: TableSectionView{
		Title: devicesTitle,
		Query: devicesQueryRow(request, saved, scope, base, effectiveView.Filter, &table),
		Bulk:  bulk,
		Pager: devicesPager(request, base, &table),
		Table: devicesTableView(ctx, request, scope, base, &table),
	}}, nil
}

// devicesBaseView answers the view every link of the table starts from: the
// effective view, with the filter and the sort the rows answer, so a link
// never carries a refused part along. devicesLink says when a link has to name an
// empty filter.
func devicesBaseView(effective ViewParams, table *devicesTable) ViewParams {
	view := effective
	view.Filter = table.query.Filter
	view.FilterCleared = false
	view.Sort = table.query.Sort
	view.Page = table.answer.Page.Number

	return view
}

// devicesLink answers the address of the request's tab under view. When an
// estate account has a default saved filter and view carries an empty filter,
// ?q= is preserved explicitly so clearing does not immediately reapply it.
func devicesLink(request *PageRequest, view ViewParams) string {
	target := request.Address
	target.View = view
	href := target.String()
	if view.Filter == "" && request.hasDefaultFilter {
		if strings.Contains(href, "?") {
			return href + "&" + paramFilter + "="
		}

		return href + "?" + paramFilter + "="
	}

	return href
}

// devicesFilterLink answers the address of the first page of the table under
// filter, with no row open: the rows change, so the open row may be gone.
func devicesFilterLink(request *PageRequest, base ViewParams, filter string) string {
	view := base
	view.Filter = filter
	view.Page = 1
	view.Row = ""

	return devicesLink(request, view)
}

// devicesHidden answers the view parameters of view as the hidden fields of
// a form, without those the form itself sets or resets. The fields are in
// name order, so the markup is the same at every request.
func devicesHidden(view ViewParams, dropped ...string) []HiddenFieldView {
	query := view.Query()
	for _, name := range dropped {
		query.Del(name)
	}

	return hiddenFieldsFromQuery(query)
}

// hiddenFieldsFromQuery converts query parameters to sorted HiddenFieldView pairs.
func hiddenFieldsFromQuery(query map[string][]string) []HiddenFieldView {
	fields := make([]HiddenFieldView, 0, len(query))
	for _, name := range slices.Sorted(maps.Keys(query)) {
		if len(query[name]) == 0 {
			continue
		}
		fields = append(fields, HiddenFieldView{Name: name, Value: query[name][0]})
	}

	return fields
}

// devicesCount writes a count of devices: "1 device", "3 devices".
func devicesCount(count int) string {
	text := textbuf.New().Int(int64(count)).Str(" device")
	if count != 1 {
		text.Byte('s')
	}

	return text.Slice()
}

// devicesQueryRow fills the query row: the filter as the address holds it,
// the assisted menus that write a term into it, the saved filters, and the
// count of the rows the filter keeps out of the object's devices. For a refused
// filter the count says that the devices are not filtered: "44 of 44" would read
// as if each matched.
func devicesQueryRow(
	request *PageRequest, saved Fact[[]SavedFilter], scope []DeviceView, base ViewParams, effectiveFilter string, table *devicesTable,
) *QueryRowView {
	matches := textbuf.New().Int(int64(table.answer.Page.Total)).Str(" of ").
		Int(int64(len(scope))).Byte(' ').Str(devicesSubject).Slice()
	if table.unfiltered {
		matches = devicesCount(len(scope)) + ", unfiltered"
	}

	savedMenu := devicesSavedMenu(request, saved, base)
	hiddenQuery := base.Query()
	hiddenQuery.Del(paramFilter)
	hiddenQuery.Del(paramPage)
	hiddenQuery.Del(paramRow)
	if base.Filter != "" {
		hiddenQuery.Set(paramPrevFilter, base.Filter)
	}

	queryText := request.Address.View.Filter
	if queryText == "" {
		queryText = effectiveFilter
	}

	return &QueryRowView{
		ID:          devicesFilterID,
		Action:      request.Address.Path(),
		Text:        queryText,
		Placeholder: devicesPlaceholder,
		Matches:     matches,
		Refusal:     table.refusal,
		Hidden:      hiddenFieldsFromQuery(hiddenQuery),
		Menus: []MenuView{
			devicesStateMenu(request, base),
			devicesLabelMenu(request, scope, base),
			devicesVersionMenu(request, scope, base),
		},
		Saved: &savedMenu,
		Save: &ActionView{
			Label: "Save", Icon: glyphSave, Form: devicesFormID, Name: devicesFieldAction, Value: devicesActionFilterSave,
			Confirm: devicesSaveConfirm(queryText),
		},
	}
}

// devicesSaveConfirm is the dialog that asks the name to save filter under. It is
// nil with no filter: the action then says that there is none to save.
func devicesSaveConfirm(filter string) *ConfirmView {
	if strings.TrimSpace(filter) == "" {
		return nil
	}

	return &ConfirmView{
		Action: "Save the filter", Targets: filter, Detail: "The filter is saved for your account, under this name.",
		Input: confirmInputFilterName, Value: truncateFilterRunes(filter, devicesFilterNameMax),
	}
}

// devicesStateMenu is the assisted State menu: one item per display state,
// each writing the state term into the filter, and one removing it.
func devicesStateMenu(request *PageRequest, base ViewParams) MenuView {
	states := DisplayStates()
	items := make([]ActionView, 0, len(states)+1)
	for _, state := range states {
		filter := setFixedFilterTerm(base.Filter, fieldState, state.Key())
		items = append(items, ActionView{Label: state.String(), Href: devicesFilterLink(request, base, filter)})
	}
	items = append(items, ActionView{
		Label: "Any state", Href: devicesFilterLink(request, base, RemoveFilterTerm(base.Filter, fieldState)),
	})

	return MenuView{Label: devicesWordState, Icon: glyphFilter, Items: items}
}

// devicesLabelMenu is the assisted Label menu: one item per label value in
// use among the object's devices, each writing the key's term into the
// filter (SetLabelFilterTerm). A pair the filter grammar cannot carry is not
// offered.
func devicesLabelMenu(request *PageRequest, scope []DeviceView, base ViewParams) MenuView {
	fields := DeviceFilters().Fields()
	items := make([]ActionView, 0, devicesLabelItemsMax+1)

	for _, usage := range LabelsInUse(scope) {
		for _, value := range usage.Values {
			if len(items) == devicesLabelItemsMax {
				items = append(items, ActionView{
					Label: "More labels", Disabled: true,
					Reason: "Only the first " + countText(devicesLabelItemsMax) + " labels are listed: type key:value in the filter for another.",
				})

				return MenuView{Label: devicesWordLabel, Icon: ColumnKindTag.Icon(), Items: items}
			}

			filter, carried := SetLabelFilterTerm(base.Filter, fields, usage.Key, value.Value)
			if !carried {
				continue
			}

			label := textbuf.New().Str(usage.Key).Str(devicesLabelJoin).Str(value.Value).
				Str(" (").Int(int64(value.Count)).Byte(')').Slice()
			items = append(items, ActionView{Label: label, Href: devicesFilterLink(request, base, filter)})
		}
	}

	return MenuView{Label: devicesWordLabel, Icon: ColumnKindTag.Icon(), Items: items}
}

// SetLabelFilterTerm answers filter with the term that a row carries the
// label key=value, and whether the filter grammar carries it (SetFilterTerm).
// The short form key:value is written when it reads back as the label: the
// key is not one of fields, the fields of the table, nor the word label or
// has, and the short form carries the pair. Otherwise the long form
// label:key=value is written, which a key holding an equals sign cannot
// carry, since the pair is cut at its first one.
func SetLabelFilterTerm(filter string, fields []string, key, value string) (string, bool) {
	// A key holding the pair separator reads back as another pair in either
	// form, so it is refused before the short form is tried.
	if strings.Contains(key, devicesLabelJoin) {
		return "", false
	}
	if !slices.Contains(fields, key) && key != filterLabelKey && key != filterFlagKey {
		if set, carried := SetFilterTerm(filter, key, value); carried {
			return set, true
		}
	}

	return SetFilterTerm(filter, filterLabelKey, key+devicesLabelJoin+value)
}

// devicesVersionMenu is the assisted Version menu: one item per software
// version the object's devices report, the newest first, and one removing
// the version term. While nobody can read the versions, the menu holds the state
// of the part in their place, and the item that removes the term stays.
func devicesVersionMenu(request *PageRequest, scope []DeviceView, base ViewParams) MenuView {
	versions := Versions(scope)
	items := make([]ActionView, 0, len(versions)+1)
	for _, version := range versions {
		filter, carried := SetFilterTerm(base.Filter, fieldVersion, version)
		if !carried {
			continue
		}
		items = append(items, ActionView{Label: version, Href: devicesFilterLink(request, base, filter)})
	}
	items = append(items, ActionView{
		Label: "Any version", Href: devicesFilterLink(request, base, RemoveFilterTerm(base.Filter, fieldVersion)),
	})

	return MenuView{
		Label: devicesWordVersion, Icon: ColumnKindText.Icon(), Items: items, Missing: deviceFromInventory.missingIn(request.Snapshot, scope),
	}
}

// devicesSavedMenu is the Saved filters menu: each item replaces the whole
// filter with one the views part answers for the account. Without the part, or
// when it fails, the menu holds that state in place of the items.
func devicesSavedMenu(request *PageRequest, saved Fact[[]SavedFilter], base ViewParams) MenuView {
	filters, _ := saved.Value()

	items := make([]ActionView, 0, len(filters))
	for _, filter := range filters {
		items = append(items, ActionView{Label: filter.Name, Href: devicesFilterLink(request, base, filter.Filter)})
	}

	return MenuView{Label: wordFilters, Icon: glyphSave, Items: items, Missing: saved.missing()}
}

// devicesBulk fills the selection of the table: the form the checkboxes
// belong to, the actions of a selection, and the filter, posted along so
// that "every match" names the rows the table matched. The filter is the one the
// address holds (or the applied default filter), a refused one included: the
// action then refuses it too, where an empty filter would act on every device
// the table shows in its place. The levels of the group nobody can tell go along
// too: the action then sees whether the address still means the devices the
// table was drawn over. So do the names of the devices that matched: every match
// acts on none but them.
func devicesBulk(ctx context.Context, request *PageRequest, scope []DeviceView, effectiveFilter string, table *devicesTable) (*BulkView, error) {
	bulkFilter := request.Address.View.Filter
	if bulkFilter == "" {
		bulkFilter = effectiveFilter
	}

	drawn := ""
	if !table.filterRefused {
		filter, err := deviceFilterIn(request.Snapshot, scope, bulkFilter)
		if err != nil {
			return nil, err
		}
		drawn = drawnField(devicesScopeNames(filter.Apply(scope)))
	}

	actions, err := devicesActionViews(ctx, request, devicesPlaceBar, scope)
	if err != nil {
		return nil, err
	}
	moreItems, err := devicesActionViews(ctx, request, devicesPlaceMore, scope)
	if err != nil {
		return nil, err
	}
	var more *MenuView
	if len(moreItems) > 0 {
		more = &MenuView{
			Label: "More",
			Items: moreItems,
		}
	}

	return &BulkView{
		Form:             devicesFormID,
		Action:           devicesActionAddress(request.Address),
		Filter:           bulkFilter,
		Refused:          table.filterRefused,
		Untold:           untoldKeysIn(request.Snapshot, request.Snapshot.Views, request.Address.Group),
		Drawn:            drawn,
		LabelFields:      true,
		DiagnosticFields: true,
		Noun:             devicesSubject,
		Actions:          actions,
		More:             more,
		Total:            table.answer.Page.Total,
	}, nil
}

// devicesPager fills the pagination row.
func devicesPager(request *PageRequest, base ViewParams, table *devicesTable) *PagerView {
	page := table.answer.Page
	hidden := devicesHidden(base, paramSize, paramPage)
	if base.Filter == "" && request.hasDefaultFilter {
		hidden = append(hidden, HiddenFieldView{Name: paramFilter, Value: ""})
	}

	return &PagerView{
		Noun:      devicesSubject,
		FirstHref: devicesPageLink(request, base, 1),
		PrevHref:  devicesPageLink(request, base, max(page.Number-1, 1)),
		NextHref:  devicesPageLink(request, base, min(page.Number+1, page.Pages)),
		LastHref:  devicesPageLink(request, base, page.Pages),
		Action:    request.Address.Path(),
		Hidden:    hidden,
		Page:      page,
	}
}

// devicesPageLink answers the address of page number of the table.
func devicesPageLink(request *PageRequest, base ViewParams, number int) string {
	view := base
	view.Page = number

	return devicesLink(request, view)
}

// devicesTableView fills the table: its headers, one row per device of the
// page, and the state it shows when no device matches. scope is the devices of
// the object, which tell the headers what became of each part.
func devicesTableView(ctx context.Context, request *PageRequest, scope []DeviceView, base ViewParams, table *devicesTable) TableView {
	rows := make([]RowView, 0, len(table.answer.Rows))
	for index := range table.answer.Rows {
		rows = append(rows, devicesRow(ctx, request, base, &table.answer.Rows[index]))
	}

	return TableView{
		Name:       devicesTitle,
		Form:       devicesFormID,
		ColumnsKey: devicesTab,
		Headers:    devicesHeaders(request, scope, base),
		Rows:       rows,
		Empty:      devicesEmpty(request, base),
		Controls:   true,
	}
}

// devicesEmpty is the state of a table with no row: no device matches the
// filter, which a link clears, or the object holds no device.
func devicesEmpty(request *PageRequest, base ViewParams) *StateHeroView {
	if base.Filter == "" {
		return &StateHeroView{Kind: HeroNoData, Sentence: "There is no device here."}
	}

	return &StateHeroView{
		Kind:     HeroNoData,
		Sentence: "No device matches the filter.",
		Detail:   "Change the filter, or clear it to see every device.",
		Action:   &ActionView{Label: wordClearFilter, Icon: glyphClose, Href: devicesFilterLink(request, base, "")},
	}
}

// devicesHeaders fills the header cells. A sortable header links to the
// table sorted by its column, the other way round when it is the sort column
// already, and marks the current sort. The default sort is the first column
// registered, ascending. A sort by a column whose part gave no answer about scope
// is refused (sortOver), so its header is no link and holds the state of the part.
func devicesHeaders(request *PageRequest, scope []DeviceView, base ViewParams) []ColumnHeaderView {
	current := base.Sort.Column
	if current == "" {
		current = DeviceColumns().Keys()[0]
	}

	headers := make([]ColumnHeaderView, 0, len(devicesColumns))
	for _, column := range devicesColumns {
		header := ColumnHeaderView{
			Label: column.label, Kind: column.kind, Numeric: column.numeric,
			Column: column.col, Locked: column.locked,
		}
		if column.key == "" {
			headers = append(headers, header)
			continue
		}
		if header.Missing = DeviceColumns().missingIn(column.key, request.Snapshot, scope); header.Missing != nil {
			headers = append(headers, header)
			continue
		}

		sorted := column.key == current
		view := base
		view.Page = 1
		view.Sort = SortSpec{Column: column.key, Descending: sorted && !base.Sort.Descending}
		header.SortHref = devicesLink(request, view)

		if sorted {
			header.Sort = SortMarkAscending
			if base.Sort.Descending {
				header.Sort = SortMarkDescending
			}
		}
		headers = append(headers, header)
	}

	return headers
}

// devicesRow fills the row of one device. Its eye opens the device in the
// side panel by naming it in the address, and the address that shows it
// marks it opened.
func devicesRow(ctx context.Context, request *PageRequest, base ViewParams, view *DeviceView) RowView {
	name := view.Device.Name
	opened := base
	opened.Row = name

	return RowView{
		ID:      name,
		Name:    name,
		EyeHref: devicesLink(request, opened),
		Cells:   devicesCells(request, view),
		Menu:    devicesMenu(ctx, request, name),
		Opened:  request.Address.View.Row == name,
	}
}

// devicesIcon answers the icon of a device, marked with its state.
func devicesIcon(view *DeviceView) ObjectIconView {
	return ObjectIconView{Icon: iconDevice, Status: DisplayStatus(view.State), Marked: true}
}

// devicesCells fills the cells of one row, in the order of devicesColumns.
func devicesCells(request *PageRequest, view *DeviceView) []CellView {
	device := &view.Device

	return []CellView{
		ObjectCell(devicesIcon(view), Own(device.Name), deviceAddress(request, device.Name).String()),
		StatusCell(DisplayStatus(view.State)),
		TagsCell(devicesRowTags(device)),
		MonoCell(device.Inventory.SoftwareVersion.Shown(ownText)),
		StatusCell(view.configStatus()),
		TextCell(view.uptimeShown(devicesDuration)),
		devicesSeenCell(request, view),
		UsageCell(devicesWordCPU, sampledPercent(view.useNow(device.Latest.CPUPercent))),
		UsageCell(devicesWordMemory, sampledPercent(view.useNow(device.Latest.MemoryPercent))),
		devicesAlarmsCell(request, view),
	}
}

// devicesRowTags answers the labels a row of the table shows: every label but
// the model's, which repeats the device's inventory (the model filter field
// reads the same fact) and is shown in the side panel. Leaving it out keeps
// the Labels column narrow enough for every other column to fit.
func devicesRowTags(device *Device) []TagView {
	tags := make([]TagView, 0, len(device.Labels))
	for _, label := range device.Labels {
		if label.Key == fieldModel {
			continue
		}
		tags = append(tags, TagView{Key: label.Key, Value: Own(label.Value)})
	}

	return tags
}

// devicesTags answers the labels of a device as tags.
func devicesTags(device *Device) []TagView {
	tags := make([]TagView, 0, len(device.Labels))
	for _, label := range device.Labels {
		tags = append(tags, TagView{Key: label.Key, Value: Own(label.Value)})
	}

	return tags
}

// devicesDuration writes a duration in its two largest units: "41d 3h",
// "3h 12m", "12m".
func devicesDuration(age time.Duration) string {
	days := int64(age / (24 * time.Hour))
	hours := int64(age % (24 * time.Hour) / time.Hour)
	minutes := int64(age % time.Hour / time.Minute)

	text := textbuf.New()
	if days > 0 {
		return text.Int(days).Str("d ").Int(hours).Byte('h').Slice()
	}
	if hours > 0 {
		return text.Int(hours).Str("h ").Int(minutes).Byte('m').Slice()
	}

	return text.Int(minutes).Byte('m').Slice()
}

// devicesExact writes an exact time.
func devicesExact(at time.Time) string {
	return at.UTC().Format(devicesTimeLayout)
}

// devicesSeenCell fills the Last seen cell: "now" for a connected device,
// how long ago for one that is not, and a dash for one never seen. When the hub
// cannot read its record of the device, the cell says so in place of the dash.
func devicesSeenCell(request *PageRequest, view *DeviceView) CellView {
	now := request.Snapshot.Now

	if view.Device.Connection.Connected {
		return TimeCell(Own(relativeNow), devicesExact(now))
	}
	if view.SeenKnown {
		return TimeCell(Own(RelativeTime(view.SeenAgo)), devicesExact(now.Add(-view.SeenAgo)))
	}

	return TimeCell(Own(view.recorded("", "")), "")
}

// sampledPercent answers what a usage bar draws for a percentage of a last
// sample: the whole percentage, or the state of one the sample does not carry.
func sampledPercent(percent Fact[float64]) ShownNumber {
	return Number(percent, func(value float64) int {
		// The share of a hundred is always known.
		whole, _ := Percent(value, widthPercentMax)

		return whole
	})
}

// devicesAlarmsLink answers the address of one device's Alarms tab.
func devicesAlarmsLink(request *PageRequest, name string) string {
	target := deviceAddress(request, name)
	target.Tab = activityTabAlarms

	return target.String()
}

// devicesAlarmsCell fills the Alarms cell: the count of open alarms, a link
// to them when there is one, or the state of the missing alarms.
func devicesAlarmsCell(request *PageRequest, view *DeviceView) CellView {
	text := view.AlarmsOpen.Shown(countText)
	if view.alarms() == 0 {
		return NumberCell(text)
	}

	link := devicesAlarmsLink(request, view.Device.Name)
	if link == "" {
		return NumberCell(text)
	}

	return LinkCell(text, link)
}

// devicesTabLink answers the address of one tab of a device.
func devicesTabLink(request *PageRequest, name, tab string) string {
	target := deviceAddress(request, name)
	target.Tab = tab

	return target.String()
}

// devicesMenu is the Actions menu of a row and of the side panel.
func devicesMenu(ctx context.Context, request *PageRequest, name string) *MenuView {
	items := []ActionView{
		{Label: devicesWordOpenDevice, Icon: iconOpen, Href: deviceAddress(request, name).String()},
		{Label: devicesWordOpenConsole, Icon: glyphTerminal, Href: devicesTabLink(request, name, devicesConsoleTab)},
	}
	if diag, ok := devicesSingleDiagnosticAction(ctx, request, name); ok {
		items = append(items, diag)
	}
	items = append(items, ActionView{Label: devicesWordPushConfig, Icon: iconAdmin, Href: devicesTabLink(request, name, devicesConfigTab)})

	return &MenuView{
		Label: actionsMenuWord + " for " + name,
		Items: items,
	}
}

// devicesPanel builds the side panel of the row the address names. A row
// that names no device of the table answers the device's not-found error,
// which the panel shows as its state.
func devicesPanel(ctx context.Context, request *PageRequest) (templ.Component, error) {
	scope, err := devicesScope(request)
	if err != nil {
		return nil, err
	}

	view, err := FindDevice(scope, request.Address.View.Row)
	if err != nil {
		return nil, err
	}

	return PanelContent(devicesPanelView(ctx, request, view)), nil
}

// devicesPanelView fills the side panel of one device.
func devicesPanelView(ctx context.Context, request *PageRequest, view *DeviceView) PanelView {
	name := view.Device.Name
	closed := request.Address
	closed.View.Row = ""

	return PanelView{
		Title:     name,
		CloseHref: closed.String(),
		Icon:      devicesIcon(view),
		Actions: []ActionView{
			{Label: devicesWordOpenDevice, Icon: iconOpen, Href: deviceAddress(request, name).String()},
			{Label: devicesWordOpenConsole, Icon: glyphTerminal, Href: devicesTabLink(request, name, devicesConsoleTab)},
		},
		// The panel is 22rem wide: two actions and the menu hold one row, so
		// running a diagnostic and the rest stay in the menu, which lists them.
		Menu: devicesMenu(ctx, request, name),
		Cards: []PanelCardView{
			{Title: "Identity", Rows: devicesIdentityRows(view)},
			{Title: devicesWordLabels, Rows: []ValueView{{Label: devicesWordLabels, Whole: true, Text: Own(""), Tags: devicesTags(&view.Device)}}},
			{Title: devicesWordConnection, Rows: devicesConnectionRows(request, view)},
			{Title: devicesWordHealth, Rows: devicesHealthRows(request, view)},
			{Title: "Now", Rows: devicesNowRows(request, view)},
			{
				Title: wordOpenAlarms,
				Rows:  devicesAlarmRows(request, name),
				Link:  &LinkView{Label: "All alarms", Href: devicesAlarmsLink(request, name)},
			},
		},
	}
}

// devicesAddress writes an address, or the empty text, drawn as a dash, for
// one not known.
func devicesAddress(addr netip.Addr) string {
	if !addr.IsValid() {
		return ""
	}

	return addr.String()
}

// devicesIdentityRows fills the Identity card: each identifier with its copy
// control. A value of the inventory the device has not reported says so, and one
// nobody could read holds the state of the part.
func devicesIdentityRows(view *DeviceView) []ValueView {
	inventory := &view.Device.Inventory

	return []ValueView{
		{Label: devicesWordName, Text: Own(view.Device.Name), Mono: true, Copy: true},
		{Label: devicesWordState, Status: DisplayStatus(view.State)},
		{Label: devicesWordModel, Text: inventory.Model.Shown(ownText), Copy: true},
		{Label: devicesWordSerial, Text: inventory.Serial.Shown(ownText), Mono: true, Copy: true},
		{Label: devicesWordSoftware, Text: inventory.SoftwareVersion.Shown(ownText), Mono: true, Copy: true},
		{Label: devicesWordAddress, Text: inventory.ManagementAddr.Shown(devicesAddress), Mono: true, Copy: true},
	}
}

// devicesConnectionRows fills the Connection card: since when the device is
// connected, or when it was last seen; where it connects from; the profile it
// grants to relayed commands; and its last configuration fetch.
func devicesConnectionRows(request *PageRequest, view *DeviceView) []ValueView {
	connection := &view.Device.Connection
	config := &view.Device.Config

	rows := make([]ValueView, 0, 6)
	if connection.Connected {
		rows = append(rows, ValueView{Label: "Connected since", Text: Own(devicesExact(connection.Since))})
	} else {
		seen := ""
		if view.SeenKnown {
			seen = devicesExact(request.Snapshot.Now.Add(-view.SeenAgo))
		}
		rows = append(rows, ValueView{Label: devicesWordLastSeen, Text: Own(view.recorded(seen, ""))})
	}

	fetched := ""
	if config.Fetched {
		fetched = devicesExact(config.LastFetch)
	}

	return append(rows,
		ValueView{Label: "Source address", Text: Own(devicesAddress(connection.SourceAddr)), Mono: true, Copy: true},
		relayProfileRow(connection),
		ValueView{Label: "Last configuration fetch", Text: Own(view.recorded(fetched, ""))},
		ValueView{Label: "Fetch result", Text: Own(view.recorded(config.LastFetchResult, ""))},
		ValueView{Label: wordConfigTitle, Status: view.configStatus()},
	)
}

// devicesHealthRows fills the Health card: one row per component the device
// reported, with its state word. The card of an offline device opens with the note
// of when they were reported. While nobody can read the report, one row holds the
// state of the part.
func devicesHealthRows(request *PageRequest, view *DeviceView) []ValueView {
	if missing := view.Device.Inventory.unanswered(); missing != nil {
		return []ValueView{{Label: devicesWordHealth, Text: *missing}}
	}
	if !view.Device.HealthReported {
		return []ValueView{{Label: devicesWordHealth, Text: Own(wordNotReported)}}
	}
	if len(view.Device.Health) == 0 {
		return []ValueView{{Label: devicesWordHealth, Text: Own("No component reported")}}
	}

	rows := make([]ValueView, 0, len(view.Device.Health)+1)
	if note := reportedNote(request, view); note != "" {
		rows = append(rows, devicesNoteRow(Own(note)))
	}
	for _, component := range view.Device.Health {
		rows = append(rows, ValueView{Label: component.Name, Status: HealthStatus(component.State)})
	}

	return rows
}

// devicesNoteRow answers the row that opens a card of values an offline device
// reported. It stands across the card, and only a screen reader reads its label.
func devicesNoteRow(note Shown) ValueView {
	return ValueView{Label: devicesWordReported, Whole: true, Text: note}
}

// devicesNowRows fills the Now card: when the hub received the last sample, the
// usage bars of that sample and the uptime, each of which says on its own that the
// sample does not carry it. The time shows that a sample is old, also that of a
// connected device that stopped sampling. The card of an offline device opens with
// the note that its values are old, unless it never sent a sample. While nobody can
// read the samples, each row holds the state of the part.
func devicesNowRows(request *PageRequest, view *DeviceView) []ValueView {
	latest := &view.Device.Latest
	note := reportedNote(request, view)

	rows := make([]ValueView, 0, 6)
	var sampled Shown
	if missing := latest.StartedAt.unanswered(); missing != nil {
		sampled = *missing
		if note != "" {
			rows = append(rows, devicesNoteRow(*missing))
		}
	} else if latest.Reported {
		sampled = Own(RelativeTime(request.Snapshot.Now.Sub(latest.At)) + " (" + exactTime(latest.At) + ")")
		if note != "" {
			rows = append(rows, devicesNoteRow(Own(note)))
		}
	}

	return append(rows,
		ValueView{Label: devicesWordLastSample, Text: sampled},
		ValueView{Label: devicesWordCPU, Usage: devicesUsageBar(devicesWordCPU, latest.CPUPercent)},
		ValueView{Label: devicesWordMemory, Usage: devicesUsageBar(devicesWordMemory, latest.MemoryPercent)},
		ValueView{Label: devicesWordStorage, Usage: devicesUsageBar(devicesWordStorage, latest.StoragePercent)},
		ValueView{Label: devicesWordUptime, Text: view.uptimeShown(devicesDuration)},
	)
}

// devicesUsageBar answers the usage bar of a percentage of the last sample.
func devicesUsageBar(name string, percent Fact[float64]) *UsageBarView {
	return &UsageBarView{Name: name, Percent: sampledPercent(percent)}
}

// devicesAlarmRows fills the Open alarms card: the most severe open alarms of
// the device, the most severe first, or the state of the missing alarms.
func devicesAlarmRows(request *PageRequest, name string) []ValueView {
	alarms, given := request.Snapshot.Alarms.Value()
	if !given {
		return []ValueView{{Label: devicesWordAlarms, Text: *request.Snapshot.Alarms.missing()}}
	}

	own := make([]Alarm, 0, devicesPanelAlarmsMax)
	hiddenByCause := make(map[string][]Alarm)
	for index := range alarms {
		if alarms[index].Device != name {
			continue
		}
		if alarms[index].Hidden() {
			hiddenByCause[alarms[index].HiddenBehindID] = append(hiddenByCause[alarms[index].HiddenBehindID], alarms[index])
			continue
		}
		own = append(own, alarms[index])
	}
	if len(own) == 0 {
		if degraded, _ := alarmsDegraded(request); degraded {
			return []ValueView{{Label: devicesWordAlarms, Text: Own(alarmsIncompleteDetail)}}
		}

		return []ValueView{{Label: devicesWordAlarms, Text: Own("No alarm open")}}
	}

	top := TopAlarms(own, devicesPanelAlarmsMax)
	rows := make([]ValueView, 0, len(top))
	for index := range top {
		label := top[index].Summary
		if label == "" {
			label = top[index].Kind
		}
		rows = append(rows, ValueView{Label: label, Status: AlarmStatus(top[index].Severity)})
		children := hiddenByCause[top[index].ID]
		orderedChildren := sortAlarms(children)
		for c := range orderedChildren {
			childLabel := orderedChildren[c].Summary
			if childLabel == "" {
				childLabel = orderedChildren[c].Kind
			}
			rows = append(rows, ValueView{
				Label:  "Hidden behind this: " + childLabel,
				Status: AlarmStatus(orderedChildren[c].Severity),
			})
		}
	}

	return rows
}
