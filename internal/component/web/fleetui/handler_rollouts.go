// Design: docs/architecture/fleet-interface.md -- the Rollouts tab of the estate, a rollout's page and the new rollout form
// Related: page_rollouts.templ -- draws the rollout page, its batch strip and the new rollout form
// Related: handler_config.go -- the action form and the helpers the manage pages share
//
// The registry has no page below a tab, so a rollout's page is the Rollouts
// tab with the rollout's name in its id parameter, drawn across the whole
// content region, and the new rollout form is the same tab with the sub
// parameter newRolloutSub, so no rollout name is taken by the form. The table, a rollout and the form are each reached by an
// address that reproduces them.

package fleetui

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The words of the rollout pages: rolloutsTitle names the rollouts, as a
// page, a tab, a card and a count; rolloutsWordProgress labels how far a
// rollout or a task got.
const (
	rolloutsTitle        = "Rollouts"
	rolloutsWordProgress = "Progress"
	rolloutsWordStarted  = "Started"
)

// newRolloutSub is the sub parameter of the Rollouts tab that shows the new
// rollout form. Its filter parameter is the target of the new rollout.
const newRolloutSub = "new"

// rolloutNewFormID is the id of the new rollout form's fields. The manage
// form posts them with the Start action, so the rollout started is the one
// the operator chose.
const rolloutNewFormID = "fleet-rollout-new"

// rolloutStartKey is the manage action that starts a rollout. The filter of the
// page it is posted from is the target.
const rolloutStartKey = "start-rollout"

// The batch sizes the new rollout form offers, as a percentage of the
// connected devices of the target, and the one it starts with.
var rolloutBatchPercents = []int{10, 25, 50, 100}

const rolloutBatchPercentDefault = 25

// rolloutFilters is the filter grammar of the rollouts table. Its fields are
// registered from the family's register file.
var rolloutFilters = NewFilterSchema[Rollout]("rollouts", rolloutBare, nil)

// rolloutBare reports whether a rollout's name or target holds a bare word.
func rolloutBare(row *Rollout, needle string) bool {
	if strings.Contains(strings.ToLower(row.Name), needle) {
		return true
	}

	return strings.Contains(strings.ToLower(row.Target), needle)
}

// registerRolloutFields registers the filter fields of the rollouts table:
// state, actor and target.
func registerRolloutFields() {
	states := []RolloutState{
		RolloutStatePending, RolloutStateRolling, RolloutStatePaused,
		RolloutStateComplete, RolloutStateFailed, RolloutStateAborted,
	}
	keys := make([]string, 0, len(states))
	for _, state := range states {
		keys = append(keys, state.Key())
	}

	rolloutFilters.MustRegisterField(TextField("state", keys, func(row *Rollout) string { return row.State.Key() }))
	rolloutFilters.MustRegisterField(TextField("actor", nil, func(row *Rollout) string { return row.Actor }))
	rolloutFilters.MustRegisterField(TextField("target", nil, func(row *Rollout) string { return row.Target }))
}

// rolloutsAddress answers the address of the Rollouts tab with row opened
// and filter as its filter.
func rolloutsAddress(request *PageRequest, row, filter string) Address {
	return Address{Kind: ObjectEstate, Tab: tabEstateRollouts, View: ViewParams{
		Row: row, Filter: filter, TreeView: request.Address.View.TreeView,
	}}
}

// rolloutFormAddress answers the address of the new rollout form, targeting
// the devices filter matches.
func rolloutFormAddress(request *PageRequest, filter string) Address {
	return Address{Kind: ObjectEstate, Tab: tabEstateRollouts, View: ViewParams{
		Sub: newRolloutSub, Filter: filter, TreeView: request.Address.View.TreeView,
	}}
}

// treeViewHidden answers the hidden field that keeps the tree view across a
// form, or none for the default view.
func treeViewHidden(request *PageRequest) []HiddenFieldView {
	if !request.Address.View.treeViewChosen() {
		return nil
	}

	return []HiddenFieldView{{Name: paramTreeView, Value: request.Address.View.TreeView}}
}

// refusalText answers a refused filter as the query row writes it under the
// field: what is wrong, then the fix.
func refusalText(err error) string {
	refusal := refusalOf(err)

	return textbuf.New().Str(refusal.Problem()).Str(" Fix: ").Str(refusal.Fix()).Str(".").String()
}

// rolloutsContent builds the Rollouts tab: the table, one rollout's page, or
// the new rollout form, as the sub and the id parameters say.
func rolloutsContent(ctx context.Context, request *PageRequest) (templ.Component, error) {
	if request.Address.View.Sub == newRolloutSub {
		return rolloutForm(ctx, request)
	}
	row := request.Address.View.Row
	if row == "" {
		return rolloutsTable(ctx, request)
	}

	return rolloutPage(ctx, request, row)
}

// rolloutsTable builds the table of every rollout the hub keeps, filtered.
// While the rollouts are missing, their state stands in place of the rows and of
// the count.
func rolloutsTable(ctx context.Context, request *PageRequest) (templ.Component, error) {
	held := partFact(ctx, request.Source.RolloutPart, partRollout, RolloutPart.Rollouts)
	rollouts, _ := held.Value()
	missing := held.missing()

	text := request.Address.View.Filter
	query := &QueryRowView{
		ID: "fleet-rollouts-query", Action: request.Address.Path(), Text: text,
		Placeholder: "Filter rollouts: state:paused actor:alice target:site=lon",
		Hidden:      treeViewHidden(request),
		Missing:     missing,
	}

	matched := []Rollout{}
	filter, refused := rolloutFilters.Parse(text, nil)
	if refused != nil {
		query.Refusal = refusalText(refused)
	} else {
		matched = filter.Apply(rollouts)
	}
	query.Matches = textbuf.New().Int(int64(len(matched))).Str(" of ").Int(int64(len(rollouts))).Str(" rollouts").String()

	rows := make([]RowView, 0, len(matched))
	for index := range matched {
		rollout := &matched[index]
		rows = append(rows, RowView{
			ID: rollout.Name, Name: rollout.Name,
			Cells: []CellView{
				LinkCell(Own(rollout.Name), rolloutsAddress(request, rollout.Name, "").String()),
				TextCell(Own(rollout.Target)),
				StatusCell(rolloutStatus(rollout.State)),
				TextCell(Own(rolloutProgress(rollout))),
				TextCell(Own(rollout.Actor)),
				whenCell(request, rollout.Started),
			},
		})
	}

	create := ActionView{Label: "New rollout", Icon: glyphPlus, Href: rolloutFormAddress(request, "").String()}

	return TableSection(TableSectionView{
		Title: rolloutsTitle, Create: &create, Query: query,
		Table: TableView{
			Name: rolloutsTitle,
			Headers: []ColumnHeaderView{
				{Label: devicesWordName, Kind: ColumnKindText}, {Label: "Target", Kind: ColumnKindText},
				{Label: columnWordState, Kind: ColumnKindState}, {Label: rolloutsWordProgress, Kind: ColumnKindNumber},
				{Label: auditWordActor, Kind: ColumnKindText}, {Label: rolloutsWordStarted, Kind: ColumnKindTime},
			},
			Rows:    rows,
			Missing: missing,
			Empty:   &StateHeroView{Kind: HeroNoData, Sentence: "No rollout matches the filter."},
		},
	}), nil
}

// rolloutProgress answers a rollout's progress as batches and as devices.
func rolloutProgress(rollout *Rollout) string {
	return textbuf.New().Int(int64(rollout.BatchesDone)).Str(" of ").Int(int64(rollout.BatchesTotal)).
		Str(" batches, ").Int(int64(rollout.DevicesDone)).Str(" of ").Int(int64(rollout.DevicesTotal)).
		Str(" devices").String()
}

// rolloutPage builds the page of one rollout: its header and controls, the
// pause banner, the batch strip and the devices table. While the rollouts are
// missing, the page holds their state under the name the address gives. A rollout
// the hub does not keep is the not-found state.
func rolloutPage(ctx context.Context, request *PageRequest, name string) (templ.Component, error) {
	held, err := partObject(ctx, request.Source.RolloutPart, partRollout,
		func(part RolloutPart, ctx context.Context) (RolloutDetail, error) { return part.Rollout(ctx, name) })
	if err != nil {
		return nil, err
	}

	back := LinkView{Label: "All rollouts", Href: rolloutsAddress(request, "", "").String()}
	if missing := held.missing(); missing != nil {
		return RolloutPage(RolloutPageView{Back: back, Name: name, Missing: missing}), nil
	}
	detail, _ := held.Value()
	rollout := &detail.Rollout

	view := RolloutPageView{
		Back:   back,
		Name:   rollout.Name,
		Status: rolloutStatus(rollout.State),
		Facts: QuickInfoView{Card: CardView{Title: "Rollout", Span: 12}, Items: []ValueView{
			{Label: "Target", Text: Own(rollout.Target)},
			{Label: rolloutsWordProgress, Text: Own(rolloutProgress(rollout))},
			{Label: auditWordActor, Text: Own(rollout.Actor)},
			{Label: rolloutsWordStarted, Text: Own(whenText(request, rollout.Started))},
		}},
		Form: manageForm(request),
	}
	view.Controls, view.Destructive = rolloutControls(rollout)

	if rollout.State == RolloutStatePaused {
		view.Pause = rolloutPauseBanner(request, rollout, detail.PauseDevices)
	}

	for _, batch := range detail.Batches {
		view.Batches = append(view.Batches, BatchSegmentView{
			Label: "Batch " + strconv.Itoa(batch.Number), Status: rolloutStatus(batch.State),
		})
	}

	view.Devices = rolloutDevices(request, &detail)

	return RolloutPage(view), nil
}

// rolloutControls answers the controls valid for the rollout's state: the
// routine ones, and apart from them the destructive ones, each confirmed by
// typing the rollout's name.
func rolloutControls(rollout *Rollout) ([]ActionView, []ActionView) {
	name := rollout.Name
	routineAction := func(key, label, detail string) ActionView {
		return manageAction(key, label, name, &ConfirmView{Action: label, Targets: name, Detail: detail})
	}
	destructiveAction := func(key, label, detail string) ActionView {
		return manageAction(key, label, name, &ConfirmView{
			Action: label, Targets: name, Detail: detail, Expect: name, Destructive: true,
		})
	}
	abort := destructiveAction("abort", "Abort", "The batches not started are dropped; the devices already changed keep their configuration.")
	force := destructiveAction("force-complete", "Force complete", "The rollout is marked complete without waiting for the batches still running.")

	switch rollout.State {
	case RolloutStatePending:
		return nil, []ActionView{abort}
	case RolloutStateRolling:
		return []ActionView{routineAction("pause", "Pause", "The rollout stops after the batch in progress.")}, []ActionView{abort, force}
	case RolloutStatePaused:
		return []ActionView{routineAction("resume", "Resume", "The rollout starts its next batch.")}, []ActionView{abort, force}
	case RolloutStateComplete, RolloutStateFailed, RolloutStateAborted:
		return nil, nil
	case RolloutStateUnspecified:
		return nil, nil
	}

	return nil, nil
}

// rolloutPauseBanner answers the callout of a paused rollout: why it paused
// on the first line and, on the second, the device that caused it as the
// callout's link. When several devices caused it, the second line counts
// them and the link opens the devices table filtered to them.
func rolloutPauseBanner(request *PageRequest, rollout *Rollout, causes []string) *CalloutView {
	banner := CalloutView{
		Title: rollout.Name + " paused: " + rollout.PauseReason,
		Text:  "It waits for an operator.",
	}
	if len(causes) == 1 {
		banner.Text = "It waits for an operator. The device that caused the pause:"
		banner.Link = &LinkView{Label: causes[0], Href: deviceTabHref(request, causes[0], tabDeviceDashboard)}
	}
	if len(causes) > 1 {
		banner.Text = "It waits for an operator. " + strconv.Itoa(len(causes)) + " devices caused the pause:"
		banner.Link = &LinkView{Label: "Show them", Href: estateDevicesHref(request, "name:"+strings.Join(causes, ","))}
	}

	return &banner
}

// rolloutDevices answers the devices table of a rollout.
func rolloutDevices(request *PageRequest, detail *RolloutDetail) TableSectionView {
	rows := make([]RowView, 0, len(detail.Devices))
	for index := range detail.Devices {
		device := &detail.Devices[index]

		when := TextCell(Own(""))
		if device.Answered {
			when = whenCell(request, device.At)
		}

		rows = append(rows, RowView{
			ID: device.Device, Name: device.Device,
			Cells: []CellView{
				LinkCell(Own(device.Device), deviceTabHref(request, device.Device, tabDeviceConfig)),
				NumberCell(Own(strconv.Itoa(device.Batch))),
				StatusCell(RolloutResultStatus(device.Result)),
				TextCell(Own(device.Answer)),
				when,
			},
		})
	}

	return TableSectionView{Title: devicesWordDevices, Table: TableView{
		Name: "Devices of " + detail.Rollout.Name,
		Headers: []ColumnHeaderView{
			{Label: devicesWordDevice, Kind: ColumnKindText}, {Label: "Batch", Kind: ColumnKindNumber, Numeric: true},
			{Label: auditWordResult, Kind: ColumnKindState}, {Label: "Device's answer", Kind: ColumnKindText},
			{Label: wordTime, Kind: ColumnKindTime},
		},
		Rows:  rows,
		Empty: &StateHeroView{Kind: HeroNoData, Sentence: "The rollout targets no device."},
	}}
}

// rolloutForm builds the new rollout form over the target the filter
// parameter names: the choices of target, the counts it resolves to, what
// to push, the batch size, the failure threshold, the health gate and the
// preview of the batches.
func rolloutForm(ctx context.Context, request *PageRequest) (templ.Component, error) {
	saved := partFact(ctx, request.Source.ViewsPart, partViews, ViewsPart.SavedFilters)
	filters, _ := saved.Value() // none while missing: the view then holds the state
	choices, untold, err := rolloutTargets(request, filters)
	if err != nil {
		return nil, err
	}

	target := request.Address.View.Filter
	view := RolloutFormView{
		Untold:   untold,
		Back:     LinkView{Label: "All rollouts", Href: rolloutsAddress(request, "", "").String()},
		Target:   targetWords(target),
		Percent:  rolloutBatchPercentDefault,
		Percents: rolloutBatchPercents,
		Choices:  choices,
		Missing:  saved.missing(),
		Query: QueryRowView{
			ID: "fleet-rollout-target", Action: request.Address.Path(), Text: target,
			Placeholder: "Target devices: site:lon role:edge",
			Hidden:      append(treeViewHidden(request), HiddenFieldView{Name: paramSub, Value: newRolloutSub}),
		},
		PreviewURL: FragmentLink(fragmentRolloutPreview, request.Address, ""),
		Form:       manageForm(request),
	}
	view.Form.Include = "#" + rolloutNewFormID
	matched, group, isGroup, err := rolloutMatchedViews(request.Snapshot, request.Snapshot.Views, target)
	if err != nil {
		view.Query.Refusal = refusalText(err)
		view.Preview = RolloutPreviewView{
			Refusal: rolloutTargetRefused,
			Start:   ActionView{Label: "Start", Disabled: true, Reason: rolloutTargetRefused},
		}

		return RolloutForm(view), nil
	}
	if isGroup {
		hidden, err := request.Source.EstatePart.GroupHasHiddenDevices(ctx, group)
		if err != nil {
			return nil, err
		}
		view.Target = rolloutGroupTargetWords(group, len(matched), request.Address.View.Selected, hidden)
	}
	view.Preview = rolloutPreviewFromMatched(target, matched, rolloutBatchPercentDefault)

	return RolloutForm(view), nil
}

// rolloutTargetRefused is what the preview and the Start action of a refused
// target say. The query row above them says why it is refused.
const rolloutTargetRefused = "The target filter is refused, so it names no device."

// targetWords answers the target as the form names it.
func targetWords(filter string) string {
	if filter == "" {
		return "Every device of the estate"
	}

	return "The devices that match " + filter
}

// rolloutTargets answers the targets the form offers: the whole estate, the
// operator's saved filters and the group nodes of the first level of the
// tree view in hand. While the part of that level gives no answer there is no
// group to offer, and it answers what the form says in place of them. It is nil
// otherwise.
func rolloutTargets(request *PageRequest, saved []SavedFilter) ([]LinkView, *RolloutUntoldView, error) {
	choices := []LinkView{{Label: "Every device", Href: rolloutFormAddress(request, "").String()}}
	for _, filter := range saved {
		choices = append(choices, LinkView{
			Label: "Saved filter: " + filter.Name,
			Href:  rolloutFormAddress(request, filter.Filter).String(),
		})
	}

	tree, err := buildTreeIn(request.Snapshot, request.Snapshot.Estate.Name, request.treeView, request.Snapshot.Views)
	if err != nil {
		return nil, nil, err
	}
	var untold *RolloutUntoldView
	for index := range tree.Root.Children {
		node := &tree.Root.Children[index]
		if node.Missing != nil {
			untold = &RolloutUntoldView{Level: node.Title, State: *node.Missing}
		}
		if node.Level.Missing {
			continue
		}
		filter, carried := groupFilter(node.Level)
		if !carried {
			continue // the filter grammar cannot carry this group's value, so no link can name it
		}
		choices = append(choices, LinkView{
			Label: "Group: " + node.Title,
			Href:  rolloutFormAddress(request, filter).String(),
		})
	}

	return choices, untold, nil
}

// groupFilter answers the filter that names the devices under a group node,
// and whether the filter grammar carries it. A registered tree level reads a
// field of the device, so its term names that field. Any other level reads a
// label, so its term is the label term the Label menu writes
// (SetLabelFilterTerm): a short key:value would read a key named like a
// field as that field, the key label as another pair and the key has as a
// flag, and so name other devices than the group holds.
func groupFilter(level GroupLevel) (string, bool) {
	if levelRegistered(level.Key) {
		return SetFilterTerm("", level.Key, level.Value)
	}

	return SetLabelFilterTerm("", DeviceFilters().Fields(), level.Key, level.Value)
}

// rolloutStart answers the Start action, confirmed with the counts of
// devices and batches, and disabled for a target with no connected device.
func rolloutStart(target string, preview *RolloutPreviewView) ActionView {
	if preview.Connected == 0 {
		return ActionView{Label: "Start", Disabled: true, Reason: "The target holds no connected device, so there is nothing to push."}
	}

	targets := textbuf.New().Int(int64(preview.Connected)).Str(" connected devices in ").
		Int(int64(len(preview.Batches))).Str(" batches").String()
	detail := textbuf.New().Int(int64(preview.Offline)).
		Str(" offline devices are skipped. One task is created per batch.").String()

	start := manageAction(rolloutStartKey, "Start", targetWords(target), &ConfirmView{
		Action: "Start the rollout", Targets: targets, Detail: detail,
	})
	start.Icon = glyphPlus

	return start
}

// rolloutPreview resolves a target filter over the estate's devices and
// splits its connected devices into batches of percent of them: the count it
// changes, the count it skips as offline, the devices of each batch, and the
// Start action confirmed with those batches. It refuses the targets the devices
// table refuses as a filter (deviceFilterOver).
func rolloutPreview(views []DeviceView, target string, percent int) (RolloutPreviewView, error) {
	return rolloutPreviewIn(nil, views, target, percent)
}

func rolloutPreviewIn(snapshot *Snapshot, views []DeviceView, target string, percent int) (RolloutPreviewView, error) {
	matched, _, _, err := rolloutMatchedViews(snapshot, views, target)
	if err != nil {
		return RolloutPreviewView{}, err
	}

	return rolloutPreviewFromMatched(target, matched, percent), nil
}

// singleGroupTarget answers the exact group name when filter is one group:<name>
// term without negation or multi-value lists.
func singleGroupTarget(filter string) (string, bool) {
	terms := strings.Fields(filter)
	if len(terms) != 1 {
		return "", false
	}
	field, value, separated := strings.Cut(terms[0], filterFieldSeparator)
	if !separated {
		return "", false
	}
	if !strings.EqualFold(field, fieldGroup) {
		return "", false
	}
	if value == "" {
		return "", false
	}
	if strings.HasPrefix(value, filterNegation) {
		return "", false
	}
	if strings.Contains(value, filterListSeparator) {
		return "", false
	}

	return value, true
}

// rolloutMatchedViews validates target through deviceFilterIn and returns the
// matching views; for a single group:<name> target it preserves exact case.
func rolloutMatchedViews(snapshot *Snapshot, views []DeviceView, target string) ([]DeviceView, string, bool, error) {
	filter, err := deviceFilterIn(snapshot, views, target)
	if err != nil {
		return nil, "", false, err
	}
	if group, isGroup := singleGroupTarget(target); isGroup {
		exact := make([]DeviceView, 0)
		for index := range views {
			assigned, known := views[index].Device.Group.Value()
			if !known {
				continue
			}
			if assigned == group {
				exact = append(exact, views[index])
			}
		}

		return exact, group, true, nil
	}

	return filter.Apply(views), "", false, nil
}

func rolloutGroupTargetWords(group string, groupCount, selected int, hasHidden bool) string {
	text := textbuf.New().Str("The whole group ").Str(group).Str(", ").Str(devicesCount(groupCount)).Byte('.')
	if selected >= 1 && selected <= DevicesMax {
		text.Str(" You selected ").Int(int64(selected)).Str(" of them.")
	}
	if hasHidden {
		text.Str(" This group also holds devices you may not see; the rollout reaches them too.")
	}

	return text.Slice()
}

func rolloutPreviewFromMatched(target string, matched []DeviceView, percent int) RolloutPreviewView {
	connected := []string{}
	offline := 0
	for index := range matched {
		if matched[index].Device.Connection.Connected {
			connected = append(connected, matched[index].Device.Name)
			continue
		}
		offline++
	}

	preview := RolloutPreviewView{Connected: len(connected), Offline: offline, Percent: percent}
	if len(connected) == 0 {
		preview.Start = rolloutStart(target, &preview)
		return preview
	}

	size := max((len(connected)*percent+99)/100, 1)
	for first := 0; first < len(connected); first += size {
		last := min(first+size, len(connected))
		preview.Batches = append(preview.Batches, RolloutBatchPreview{
			Number:  len(preview.Batches) + 1,
			Devices: textbuf.New().Join(connected[first:last], ", ").String(),
		})
	}
	preview.Start = rolloutStart(target, &preview)

	return preview
}

// rolloutPreviewFragment answers the preview of the new rollout form for the
// batch size its item names, as a percentage.
func rolloutPreviewFragment(_ context.Context, request *PageRequest, item string) (templ.Component, error) {
	percent := rolloutBatchPercentDefault
	if item != "" {
		chosen, err := strconv.Atoi(item)
		if err != nil {
			return nil, batchPercentRefused(item)
		}
		if !slices.Contains(rolloutBatchPercents, chosen) {
			return nil, batchPercentRefused(item)
		}
		percent = chosen
	}

	preview, err := rolloutPreviewIn(request.Snapshot, request.Snapshot.Views, request.Address.View.Filter, percent)
	if err != nil {
		return nil, err
	}

	return RolloutPreview(preview), nil
}

// batchPercentRefused is the refusal for a batch size the form does not
// offer.
func batchPercentRefused(item string) error {
	return opererr.New(
		textbuf.New().Str("The batch size ").Quoted(item).Str(" is not one the form offers.").String(),
		"A batch is a share of the connected devices of the target, chosen from the form's list.",
		"choose 10, 25, 50 or 100 percent in the form")
}
