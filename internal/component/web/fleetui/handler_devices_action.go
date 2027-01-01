// Design: docs/architecture/fleet-interface.md -- the actions of a devices table's selection
// Related: handler_devices.go -- the table that draws these actions
// Related: register_devices_pages.go -- registers the action
// Related: handler_action.go -- the action route that answers it
//
// A selection of the devices table is acted on through one action. In
// the prototype nothing changes anything: each action answers a toast that
// names the action and the devices it would have acted on.

package fleetui

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The fields the bulk form posts. TableActions names the selection fields:
// row once per checked row, all, set while the selection is every row the
// filter matches, untold once per level of the page's group whose part gave
// no answer when the form was drawn, and drawn, the names of the devices that
// matched then (drawnField).
const (
	devicesFieldAction     = "action"
	devicesFieldRow        = "row"
	devicesFieldAll        = "all"
	devicesFieldUntold     = "untold"
	devicesFieldDrawn      = "drawn"
	devicesFieldLabelKey   = "label_key"
	devicesFieldLabelValue = "label_value"
	devicesFieldTool       = "tool"
	devicesFieldDevice     = "device"
	// devicesAllMatches is the value of devicesFieldAll while the selection
	// is every match.
	devicesAllMatches = "1"
)

// labelReviewActionName is the registered action of the Review and commit
// control in the pending change bar, and reviewConfigPage is the web editor
// review page it navigates to.
const (
	labelReviewActionName = "label-review"
	reviewConfigPage      = "/config/commit/"
)

// devicesActionName is the registered action of a devices table's
// selection. The path of the table's page follows it in the action's
// address, so the action knows which object's devices the selection and the
// filter are about.
const devicesActionName = "devices"

// devicesActionFilterSave is the action of the Save control of the query
// row. It posts the bulk form, which carries the filter, and needs no
// selected row.
const (
	devicesActionFilterSave = "filter-save"
	devicesActionPushConfig = "config-push"
	devicesActionDiagnostic = "diagnostic"
)

const devicesDiagnosticLimit = 200

const (
	devicesFilterNameField = "filter_name"
	devicesFilterNameMax   = 64
)

// devicesPrototypeWord is the message of every action the prototype answers.
const devicesPrototypeWord = "The prototype changed nothing"

// devicesToastNamesMax is how many device names a toast lists before it
// counts the others.
const devicesToastNamesMax = 5

// devicesDiagnosticDetail is what the confirmation of a diagnostic says.
const devicesDiagnosticDetail = "A read-only command: it creates a task with one result per device, and changes nothing on the devices."

// devicesLabelDetail is what the confirmation of a label edit says.
const devicesLabelDetail = "The label edit is staged in your candidate configuration on the hub: nothing changes until it is committed."

// devicesPlace is where the table draws an action of a selection. The zero
// value is not a place.
type devicesPlace uint8

// The places of an action.
const (
	// The zero value is left unnamed, so no action can carry it as a place.
	_ devicesPlace = iota
	// devicesPlaceBar is the table actions row.
	devicesPlaceBar
	// devicesPlaceMore is the routine part of the More menu.
	devicesPlaceMore
)

// devicesAction is one action of a selection of devices. The table draws it
// and the action route answers it, both from devicesActions. labelEdit marks the
// actions the label edit part carries out.
type devicesAction struct {
	key       string
	label     string
	icon      string
	detail    string
	place     devicesPlace
	labelEdit bool
	noConfirm bool
}

// devicesActions are the actions of a selection, in the order the table
// lists them.
var devicesActions = []devicesAction{
	{key: confirmInputLabelAdd, label: "Add label", icon: glyphPlus, detail: devicesLabelDetail, place: devicesPlaceBar, labelEdit: true},
	{key: confirmInputLabelRemove, label: "Remove label", icon: glyphClose, detail: devicesLabelDetail, place: devicesPlaceBar, labelEdit: true},
	{
		key: devicesActionPushConfig, label: devicesWordPushConfig, icon: iconAdmin, place: devicesPlaceBar, noConfirm: true,
	},
	{
		key: devicesActionDiagnostic, label: devicesWordDiagnostic, icon: glyphTerminal,
		detail: devicesDiagnosticDetail, place: devicesPlaceMore,
	},
}

// view answers the action as the table draws it: a button of the bulk form,
// enabled while a row is selected. Actions that mutate state carry Confirm
// settings; navigation actions like Push config omit Confirm so pressing them
// submits directly without confirmation.
func (action *devicesAction) view(source *Parts) ActionView {
	var confirm *ConfirmView
	if !action.noConfirm {
		confirm = &ConfirmView{Action: action.label, Targets: "The selected devices", Detail: action.detail}
		if action.labelEdit {
			confirm.Missing = missingPart(source.LabelEditPart, partLabelEdit)
			if _, sample := source.EstatePart.(SampleSource); !sample {
				switch action.key {
				case confirmInputLabelAdd:
					confirm.Input = confirmInputLabelAdd
				case confirmInputLabelRemove:
					confirm.Input = confirmInputLabelRemove
				}
			}
		}
	}

	return ActionView{
		Label: action.label, Icon: action.icon, Form: devicesFormID,
		Name: devicesFieldAction, Value: action.key, Bulk: true, Confirm: confirm,
	}
}

func devicesScopeNames(scope []DeviceView) []string {
	names := make([]string, len(scope))
	for i := range scope {
		names[i] = scope[i].Device.Name
	}

	return names
}

// devicesActionViews answers the actions the table draws at place for request,
// omitting controls the viewer's authorization profile cannot run.
func devicesActionViews(ctx context.Context, request *PageRequest, place devicesPlace, scope []DeviceView) ([]ActionView, error) {
	views := make([]ActionView, 0, len(devicesActions))
	for index := range devicesActions {
		action := &devicesActions[index]
		if action.place != place {
			continue
		}
		if action.key == confirmInputLabelAdd && !request.mayEditConfig(plugin.ConfigAuthSet) {
			continue
		}
		if action.key == confirmInputLabelRemove && !request.mayEditConfig(plugin.ConfigAuthDelete) {
			continue
		}
		if action.key == devicesActionPushConfig {
			allowed, err := request.mayPushConfig()
			if err != nil {
				return nil, err
			}
			if !allowed {
				continue
			}
		}
		view := action.view(request.Source)
		if action.key == devicesActionDiagnostic {
			tools, missing := request.diagnosticToolsFor(ctx, devicesScopeNames(scope))
			if missing == nil && len(tools) == 0 {
				continue
			}
			input := confirmInputDiagnostic
			if missing != nil {
				input = ""
			}
			view.Confirm = &ConfirmView{
				Action:  action.label,
				Targets: "{count} selected devices",
				Detail:  action.detail,
				Input:   input,
				Tools:   tools,
				Missing: missing,
			}
		}
		views = append(views, view)
	}

	return views, nil
}

func devicesSingleDiagnosticAction(ctx context.Context, request *PageRequest, name string) (ActionView, bool) {
	tools, missing := request.diagnosticToolsFor(ctx, []string{name})
	if missing == nil && len(tools) == 0 {
		return ActionView{}, false
	}
	input := confirmInputDiagnostic
	if missing != nil {
		input = ""
	}

	return ActionView{
		Label: devicesWordDiagnostic,
		Icon:  iconTasks,
		Form:  devicesFormID,
		Name:  devicesFieldAction,
		Value: devicesActionDiagnostic,
		Confirm: &ConfirmView{
			Action:  devicesWordDiagnostic,
			Targets: name,
			Detail:  devicesDiagnosticDetail,
			Input:   input,
			Device:  name,
			Tools:   tools,
			Missing: missing,
		},
	}, true
}

// devicesActionAddress answers the address the bulk form of the table at
// address posts to. The form carries the view's fields itself, so the
// address carries the page and no view.
func devicesActionAddress(address Address) string {
	address.View = ViewParams{}

	return ActionAddress(devicesActionName, address)
}

// devicesActionAnswer is the action of a devices table's selection. An
// address that names a page with no devices table wraps ErrAddressUnknown.
func devicesActionAnswer(ctx context.Context, request *PageRequest, form url.Values) (ToastView, error) {
	if err := devicesTableOf(request.Address); err != nil {
		return ToastView{}, err
	}

	return devicesActionToast(ctx, request, form)
}

// devicesTableOf refuses an address that is not the Devices tab of the
// estate or of a group node, the two pages with a devices table.
func devicesTableOf(address Address) error {
	if address.Tab != devicesTab {
		return devicesUnknownTab(address.Path())
	}

	switch address.Kind {
	case ObjectEstate, ObjectGroup:
		return nil
	case ObjectDevice, ObjectTasks, ObjectAdmin:
		return devicesUnknownTab(address.Path())
	case ObjectUnspecified:
		panic(bugAddressKind)
	default:
		panic(bugAddressKind)
	}
}

// devicesActionToast answers the toast of one posted action: what the
// prototype would have done, to how many devices, naming them. An action
// carried out on its targets is SelectionDone, so the page unticks the rows;
// a refusal and a selection with no target leave them as they are.
func devicesActionToast(ctx context.Context, request *PageRequest, form url.Values) (ToastView, error) {
	key := form.Get(devicesFieldAction)
	if key == devicesActionFilterSave {
		return devicesFilterSaveToast(ctx, request, form)
	}

	action, err := devicesActionOf(key)
	if err != nil {
		return ToastView{}, err
	}

	scope, err := devicesScope(request)
	if err != nil {
		return ToastView{}, err
	}

	if action.key == devicesActionDiagnostic {
		return devicesDiagnosticToast(ctx, request, scope, form)
	}

	if form.Get(devicesFieldAll) == devicesAllMatches {
		if err := devicesGroupAsDrawn(request, form[devicesFieldUntold]); err != nil {
			return ToastView{}, err
		}
	}

	targets, skipped, err := devicesTargets(request.Snapshot, scope, form)
	if err != nil {
		return ToastView{}, err
	}
	if len(targets) == 0 {
		return ToastView{
			Level:   ToastWarning,
			Message: "No device was selected.",
			Detail:  devicesNoTargetDetail(action.label, skipped),
		}, nil
	}
	// After the selection is judged, so a filter nobody can apply is refused for
	// what it is.
	if action.labelEdit {
		// The sample estate stores nothing, so its toast already says so.
		if _, sample := request.Source.EstatePart.(SampleSource); !sample {
			return devicesLabelToast(ctx, request, action, targets, skipped, form)
		}
	}
	if action.key == devicesActionPushConfig {
		return devicesPushConfigToast(ctx, request, targets, skipped)
	}

	detail := textbuf.New().Str(action.label).Str(", ").Str(devicesCount(len(targets))).Str(": ")
	devicesNames(detail, targets)
	detail.Byte('.')
	if len(skipped) > 0 {
		detail.Str(" Skipped, because no longer in this table: ")
		devicesNames(detail, skipped)
		detail.Byte('.')
	}

	return ToastView{
		Level: ToastInformational, Message: devicesPrototypeWord, Detail: detail.Slice(),
		SelectionDone: true,
	}, nil
}

// devicesNoTargetDetail says what to do when an action has no device to run on, and
// which selected devices left the table.
func devicesNoTargetDetail(label string, skipped []string) string {
	detail := "Select at least one row, then choose " + label + " again."
	if len(skipped) == 0 {
		return detail
	}

	return devicesSkippedMessage(skipped) + " " + detail
}

func deviceInScope(scope []DeviceView, name string) bool {
	for i := range scope {
		if scope[i].Device.Name == name {
			return true
		}
	}

	return false
}

func devicesDiagnosticToast(ctx context.Context, request *PageRequest, scope []DeviceView, form url.Values) (ToastView, error) {
	tool := strings.TrimSpace(form.Get(devicesFieldTool))
	if tool == "" {
		return ToastView{}, devicesNoToolPosted()
	}

	single := strings.TrimSpace(form.Get(devicesFieldDevice))
	var (
		targets      []string
		tableSkipped []string
		err          error
	)
	if single == "" {
		if form.Get(devicesFieldAll) == devicesAllMatches {
			if err := devicesGroupAsDrawn(request, form[devicesFieldUntold]); err != nil {
				return ToastView{}, err
			}
		}
		targets, tableSkipped, err = devicesTargets(request.Snapshot, scope, form)
		if err != nil {
			return ToastView{}, err
		}
		if len(targets) == 0 {
			return ToastView{
				Level:   ToastWarning,
				Message: "No device was selected.",
				Detail:  devicesNoTargetDetail(devicesWordDiagnostic, tableSkipped),
			}, nil
		}
	} else {
		if !deviceInScope(scope, single) {
			return ToastView{
				Level:   ToastWarning,
				Message: "The device " + echoText(single) + " is no longer in this table.",
				Detail:  "Reload the page and try again.",
			}, nil
		}
		targets = []string{single}
	}

	runnable := make([]string, 0, len(targets))
	var unquotable []string
	for _, dev := range targets {
		if configtext.QuoteCommandWord(dev) != dev {
			unquotable = append(unquotable, dev)
			continue
		}
		runnable = append(runnable, dev)
	}
	if len(runnable) == 0 {
		detail := textbuf.New().Str("Skipped, because the device name holds whitespace or requires quoting (run in terminal: request fleet command device <name> run \"<line>\"): ")
		devicesNames(detail, unquotable)
		detail.Byte('.')
		return ToastView{
			Level:   ToastWarning,
			Message: "No runnable device was selected.",
			Detail:  detail.Slice(),
		}, nil
	}
	if len(runnable) > devicesDiagnosticLimit {
		return ToastView{}, devicesDiagnosticTooMany(len(runnable))
	}
	if request.Source.ActivityPart == nil {
		return ToastView{}, partNotAvailable("Running diagnostics")
	}

	task, err := request.Source.ActivityPart.RunDiagnostic(ctx, tool, runnable)
	if err != nil {
		return ToastView{}, err
	}

	detail := textbuf.New().Str("Started ").Str(echoText(tool)).Str(" on ").Str(devicesCount(len(runnable))).Str(": ")
	devicesNames(detail, runnable)
	detail.Byte('.')
	if len(tableSkipped) > 0 {
		detail.Str(" Skipped, because no longer in this table: ")
		devicesNames(detail, tableSkipped)
		detail.Byte('.')
	}
	if len(unquotable) > 0 {
		detail.Str(" Skipped, because the name requires quoting (run in terminal with request fleet command device <name> run \"<line>\"): ")
		devicesNames(detail, unquotable)
		detail.Byte('.')
	}

	taskView := linkView(request)
	taskView.Row = task.ID
	link := &LinkView{Label: wordOpenTask, Href: Address{Kind: ObjectTasks, View: taskView}.String()}

	return ToastView{
		Level:         ToastSuccess,
		Message:       "Started task " + task.ID + ".",
		Detail:        detail.Slice(),
		Link:          link,
		SelectionDone: single == "",
	}, nil
}

func devicesNoToolPosted() error {
	return opererr.New("No diagnostic tool was chosen.",
		"Run diagnostic requires choosing one registered read-only diagnostic tool.",
		"open Run diagnostic, choose a tool, and confirm")
}

func devicesDiagnosticTooMany(count int) error {
	return opererr.New(
		textbuf.New().Str("The selection holds ").Int(int64(count)).Str(" devices, more than the 200 devices a diagnostic run takes.").Slice(),
		"A single diagnostic task targets at most 200 devices so authorization and audit bounds hold.",
		"narrow the filter, select fewer devices, or run request fleet command label <label> run \"<line>\" in a terminal")
}

// devicesLabelToast stages a label addition or removal on a real hub via
// LabelEditPart and answers with the staged and skipped summary.
func devicesLabelToast(ctx context.Context, request *PageRequest, action *devicesAction, targets, tableSkipped []string, form url.Values) (ToastView, error) {
	if request.Source.LabelEditPart == nil {
		return ToastView{}, partNotAvailable("Label editing")
	}

	labelKey := strings.TrimSpace(form.Get(devicesFieldLabelKey))
	labelValue := strings.TrimSpace(form.Get(devicesFieldLabelValue))
	if labelKey == "" {
		return ToastView{}, devicesNoLabelPosted()
	}
	if action.key == confirmInputLabelAdd && labelValue == "" {
		return ToastView{}, devicesNoLabelValuePosted()
	}

	var (
		edit LabelEdit
		err  error
	)
	if action.key == confirmInputLabelAdd {
		edit, err = request.Source.LabelEditPart.SetLabel(ctx, targets, Label{Key: labelKey, Value: labelValue})
	} else {
		edit, err = request.Source.LabelEditPart.RemoveLabel(ctx, targets, labelKey)
	}
	if err != nil {
		return ToastView{}, err
	}

	detail := textbuf.New()
	if len(edit.Staged) > 0 {
		detail.Str(action.label).Str(" ").Str(echoText(labelKey))
		if action.key == confirmInputLabelAdd {
			detail.Str("=").Str(echoText(labelValue))
		}
		detail.Str(" on ").Str(devicesCount(len(edit.Staged))).Str(": ")
		devicesNames(detail, edit.Staged)
		detail.Byte('.')
	}
	if len(tableSkipped) > 0 {
		if detail.Len() > 0 {
			detail.Byte(' ')
		}
		detail.Str("Skipped, because no longer in this table: ")
		devicesNames(detail, tableSkipped)
		detail.Byte('.')
	}
	for _, skip := range edit.Skipped {
		if detail.Len() > 0 {
			detail.Byte(' ')
		}
		detail.Str("Skipped ").Str(echoText(skip.Device)).Str(": ").Str(skip.Reason)
	}

	if len(edit.Staged) == 0 {
		return ToastView{
			Level:   ToastWarning,
			Message: "No label change was staged.",
			Detail:  detail.Slice(),
		}, nil
	}

	if detail.Len() > 0 {
		detail.Byte(' ')
	}
	detail.Str("Use Review and commit to apply pending changes.")

	return ToastView{
		Level:          ToastSuccess,
		Message:        "Staged label change on " + devicesCount(len(edit.Staged)) + ".",
		Detail:         detail.Slice(),
		SelectionDone:  true,
		RefreshPending: true,
	}, nil
}

// labelReviewActionAnswer drops the caller's pending label edits for undeclared
// devices before opening /config/commit/, recording discarded entries in audit.
func labelReviewActionAnswer(ctx context.Context, request *PageRequest, _ url.Values) (ToastView, error) {
	if request.Source.LabelEditPart == nil {
		return ToastView{}, partNotAvailable("Reviewing label changes")
	}

	dropped, err := request.Source.LabelEditPart.DropUndeclaredLabelEdits(ctx)
	if err != nil {
		return ToastView{}, err
	}

	toast := ToastView{Level: ToastInformational, Redirect: reviewConfigPage}
	if len(dropped) > 0 {
		detail := "dropped undeclared fleet label edits: " + strings.Join(dropped, ", ")
		toast.Message = "Dropped label edits for removed devices: " + strings.Join(dropped, ", ") + "."
		if rec := request.viewer.Recorder(); rec != nil {
			_ = rec.Record(audit.Entry{
				Timestamp:  request.Snapshot.Now.UTC(),
				Actor:      request.viewer.Identity().Username,
				RemoteAddr: request.viewer.Identity().RemoteAddr,
				Surface:    audit.Web,
				Action:     audit.ActionConfigDiscard,
				Detail:     detail,
				Outcome:    audit.OutcomeSuccess,
			})
		}
	}

	return toast, nil
}

// devicesPushConfigToast validates that every selected device belongs to one
// and the same staged configuration group, then redirects to the new rollout
// form targeting that whole group.
func devicesPushConfigToast(ctx context.Context, request *PageRequest, targets, skipped []string) (ToastView, error) {
	allowed, err := request.mayPushConfig()
	if err != nil {
		return ToastView{}, err
	}
	if !allowed {
		return ToastView{}, commandDenied(rolloutPrepareCommand, errors.New("permission denied"))
	}

	viewsByName := make(map[string]*DeviceView, len(request.Snapshot.Views))
	for index := range request.Snapshot.Views {
		viewsByName[request.Snapshot.Views[index].Device.Name] = &request.Snapshot.Views[index]
	}

	noGroup := []string{}
	groups := []string{}
	seenGroups := map[string]struct{}{}
	for _, name := range targets {
		view := viewsByName[name]
		if view == nil {
			continue
		}
		if view.Device.Group.unanswered() != nil {
			if err := view.Device.Group.failed(); err != nil {
				return ToastView{}, err
			}
			return ToastView{}, partNotAvailable("Device groups")
		}
		group, known := view.Device.Group.Value()
		if !known {
			noGroup = append(noGroup, name)
			continue
		}
		if group == "" {
			noGroup = append(noGroup, name)
			continue
		}
		if _, seen := seenGroups[group]; !seen {
			seenGroups[group] = struct{}{}
			groups = append(groups, group)
		}
	}

	if len(noGroup) > 0 {
		return ToastView{}, pushConfigUngroupedError(noGroup, skipped)
	}
	if len(groups) > 1 {
		return ToastView{}, pushConfigMultipleGroupsError(groups, skipped)
	}
	if len(groups) == 0 {
		return ToastView{}, partNotAvailable("Device groups")
	}

	group := groups[0]
	staged, err := request.Source.EstatePart.StagedGroups(ctx)
	if err != nil {
		return ToastView{}, err
	}
	if !slices.Contains(staged, group) {
		return ToastView{}, pushConfigUnstagedError(group, skipped)
	}

	filter, carried := SetFilterTerm("", fieldGroup, group)
	if !carried {
		return ToastView{}, pushConfigUncarriedGroupError(group)
	}
	target := rolloutFormAddress(request, filter)
	target.View.Selected = len(targets)

	toast := ToastView{Redirect: target.String()}
	if len(skipped) > 0 {
		toast.Level = ToastInformational
		toast.Message = devicesSkippedMessage(skipped)
	}

	return toast, nil
}

func appendSkippedWhy(why *textbuf.Buffer, skipped []string) {
	if len(skipped) == 0 {
		return
	}
	why.Str(" Skipped, because no longer in this table: ")
	devicesNames(why, skipped)
	why.Byte('.')
}

func devicesSkippedMessage(skipped []string) string {
	text := textbuf.New().Str("Skipped, because no longer in this table: ")
	devicesNames(text, skipped)
	text.Byte('.')

	return text.Slice()
}

func pushConfigUngroupedError(devices, skipped []string) error {
	problem := textbuf.New().Str(devicesCount(len(devices))).Str(" in no configuration group: ")
	devicesNames(problem, devices)
	problem.Byte('.')

	why := textbuf.New().Str("A rollout targets one whole configuration group, so every selected device must belong to one.")
	appendSkippedWhy(why, skipped)

	return opererr.New(problem.Slice(), why.Slice(),
		"select the devices of one group, or edit the configuration of the device itself")
}

func pushConfigMultipleGroupsError(groups, skipped []string) error {
	problem := textbuf.New().Str("The selected devices belong to ").Int(int64(len(groups))).Str(" groups: ")
	devicesNames(problem, groups)
	problem.Byte('.')

	why := textbuf.New().Str("A rollout targets one whole configuration group, never a mixed selection.")
	appendSkippedWhy(why, skipped)

	return opererr.New(problem.Slice(), why.Slice(),
		"choose one group in the tree and start the rollout there")
}

func pushConfigUnstagedError(group string, skipped []string) error {
	problem := textbuf.New().Str("The group ").Quoted(group).Str(" is not a staged group.").Slice()

	why := textbuf.New().Str("Without a rollout block, a commit already sends its configuration to every device of the group.")
	appendSkippedWhy(why, skipped)

	fix := textbuf.New().Str("add a bus hub group ").Str(group).Str(" rollout block in the configuration editor").Slice()

	return opererr.New(problem, why.Slice(), fix)
}

func pushConfigUncarriedGroupError(group string) error {
	problem := textbuf.New().Str("The group ").Quoted(group).Str(" cannot be named in a rollout filter.").Slice()

	return opererr.New(problem,
		"The filter grammar cannot carry this group name, so the rollout form cannot target it.",
		"open the Rollouts tab and choose the target there")
}

// devicesNoLabelPosted is the refusal of a label action posted with no key.
func devicesNoLabelPosted() error {
	return opererr.New("No label key was named.",
		"The label action requires a label key, so nothing was changed and nothing waits for a commit.",
		"choose Add label or Remove label, enter the label key, and confirm")
}

// devicesNoLabelValuePosted is the refusal of Add label posted with no value.
func devicesNoLabelValuePosted() error {
	return opererr.New("No label value was named.",
		"Add label requires both a key and a value, so nothing was changed and nothing waits for a commit.",
		"choose Add label, enter both the label key and value, and confirm")
}

// devicesGroupAsDrawn refuses every match of a group address that means other
// devices than it did when the table was drawn. A level with no value holds every
// device while its part gives no answer, and the devices that lack the key
// otherwise, so one address names two sets. drawn holds the keys of the levels
// nobody could tell then, as the form posts them. A form that posts none is
// refused while a level cannot be told now, so a field left out never widens an
// action. Checked rows are named, so they need no such check.
func devicesGroupAsDrawn(request *PageRequest, drawn []string) error {
	group := request.Address.Group
	now := untoldKeysIn(request.Snapshot, request.Snapshot.Views, group)

	for index := range group {
		key := group[index].Key
		untold := slices.Contains(now, key)
		if untold == slices.Contains(drawn, key) {
			continue
		}

		why := textbuf.New()
		if untold {
			why.Str("The hub cannot tell the ").Str(key).
				Str(" of any device now, so the group holds every device it could hold, and the table did not say so when it was read.")
		} else {
			why.Str("The hub could not tell the ").Str(key).
				Str(" of any device when the table was read, and it can now, so the group holds only the devices that have none.")
		}

		return opererr.New(
			textbuf.New().Str("Every match in the group ").Quoted(groupName(group)).
				Str(" may no longer be the devices this table listed.").Slice(),
			why.Str(" Nothing was done.").Slice(),
			"reload the page, check the devices it lists, then select every match and choose the action again")
	}

	return nil
}

// devicesNames writes at most devicesToastNamesMax names, each as echoText
// quotes it, since a skipped name is posted text the estate does not hold,
// then the count of the others.
func devicesNames(text *textbuf.Buffer, names []string) {
	shown := min(len(names), devicesToastNamesMax)
	for index, name := range names[:shown] {
		if index > 0 {
			text.Str(", ")
		}
		text.Str(echoText(name))
	}
	if len(names) > shown {
		text.Str(", and ").Int(int64(len(names) - shown)).Str(" more")
	}
}

// devicesActionOf answers the action key names.
func devicesActionOf(key string) (*devicesAction, error) {
	for index := range devicesActions {
		if devicesActions[index].key == key {
			return &devicesActions[index], nil
		}
	}

	return nil, opererr.New(
		textbuf.New().Str("The action ").Quoted(echoText(key)).Str(" is not an action of the devices table.").Slice(),
		"The table posts the actions of its buttons and menus, and this one names none of them, so nothing was done.",
		"choose the action from the table's buttons and menus")
}

// devicesTargets answers the devices a selection names: every device of the
// table the posted filter matches, when the selection is every match, or
// the checked rows. A checked row the table no longer holds, a device
// removed meanwhile, is skipped and answered apart, so the rest of the
// action still goes ahead.
//
// A refused filter refuses the whole selection, checked rows included: the
// operator chose them on a page whose rows do not match the filter it shows.
// Every match with no filter field is refused: read as an empty filter, it would
// name every device of the table. It names the devices that matched when the table
// was drawn and still do. One that stopped matching is skipped and answered apart,
// and one that started to is left alone, because the operator never saw it.
func devicesTargets(snapshot *Snapshot, scope []DeviceView, form url.Values) ([]string, []string, error) {
	everyMatch := form.Get(devicesFieldAll) == devicesAllMatches
	if everyMatch && !form.Has(paramFilter) {
		return nil, nil, devicesNoFilterPosted()
	}

	filter, err := deviceFilterIn(snapshot, scope, form.Get(paramFilter))
	if err != nil {
		return nil, nil, err
	}
	if everyMatch {
		drawn, err := devicesDrawn(form)
		if err != nil {
			return nil, nil, err
		}

		return devicesSplit(drawn, filter.Apply(scope))
	}

	return devicesSplit(form[devicesFieldRow], scope)
}

// devicesSplit answers the names of rows that views holds, each once, and apart
// those it does not hold.
func devicesSplit(rows []string, views []DeviceView) ([]string, []string, error) {
	if len(rows) > DevicesMax {
		return nil, nil, devicesSelectionTooLarge(len(rows))
	}

	held := make(map[string]struct{}, len(views))
	for index := range views {
		held[views[index].Device.Name] = struct{}{}
	}

	seen := make(map[string]struct{}, len(rows))
	targets := make([]string, 0, len(rows))
	var skipped []string
	for _, name := range rows {
		if _, twice := seen[name]; twice {
			continue
		}
		seen[name] = struct{}{}

		if _, in := held[name]; in {
			targets = append(targets, name)
			continue
		}
		skipped = append(skipped, name)
	}

	return targets, skipped, nil
}

// drawnField writes names as the one field the bulk form posts them in: each escaped,
// so that a space ends a name.
func drawnField(names []string) string {
	escaped := make([]string, len(names))
	for index, name := range names {
		escaped[index] = url.QueryEscape(name)
	}

	return textbuf.New().Join(escaped, " ").Slice()
}

// devicesDrawn reads the names of the devices that matched when the table was
// drawn. A form that posts none of it is refused, so a field left out never widens
// an action.
func devicesDrawn(form url.Values) ([]string, error) {
	if !form.Has(devicesFieldDrawn) {
		return nil, devicesDrawnRefused("does not say which devices the table listed")
	}

	names := strings.Fields(form.Get(devicesFieldDrawn))
	if len(names) > DevicesMax {
		return nil, devicesSelectionTooLarge(len(names))
	}
	for index, escaped := range names {
		name, err := url.QueryUnescape(escaped)
		if err != nil {
			return nil, devicesDrawnRefused("holds a device name that cannot be read")
		}
		names[index] = name
	}

	return names, nil
}

// devicesDrawnRefused is the refusal of every match whose form, as what says, does
// not name the devices the operator was shown.
func devicesDrawnRefused(what string) error {
	return opererr.New(
		textbuf.New().Str("The action asks for every match, and ").Str(what).Str(".").Slice(),
		"Other devices may match now, so nothing was done.",
		"reload the page, check the devices it lists, then select every match and choose the action again")
}

// devicesNoFilterPosted is the refusal of every match without the filter that
// says what matches.
func devicesNoFilterPosted() error {
	return opererr.New(
		"The action asks for every match, and names no filter.",
		"Without the filter nobody can tell which devices were meant, so nothing was done.",
		textbuf.New().Str("post the filter as the field ").Quoted(paramFilter).Str(", empty for every device of the table").Slice())
}

// devicesSelectionTooLarge is the refusal of a selection of more rows than
// an estate holds.
func devicesSelectionTooLarge(count int) error {
	return opererr.New(
		textbuf.New().Str("The selection holds ").Int(int64(count)).Str(" rows, more than the ").
			Int(int64(DevicesMax)).Str(" devices an estate holds.").Slice(),
		"A selection that large was not made by the table, so nothing was done.",
		"select every match instead of selecting rows")
}

// devicesFilterNotSaved is what the Save control answers for a filter it takes.
const devicesFilterNotSaved = "The filter was not saved."

// devicesFilterSaveToast answers the toast of the Save control. When ViewsPart
// is wired and persists saved filters, it saves the validated filter for the
// viewer's account; otherwise it keeps the not-stored informational toast. A
// filter the devices table would refuse, one longer than FilterLengthMax
// characters included, is refused as the table refuses it.
func devicesFilterSaveToast(ctx context.Context, request *PageRequest, form url.Values) (ToastView, error) {
	filter := strings.TrimSpace(form.Get(paramFilter))
	if filter == "" {
		return ToastView{Level: ToastWarning, Message: "There is no filter to save.", Detail: "Type a filter first, then save it."}, nil
	}

	scope, err := devicesScope(request)
	if err != nil {
		return ToastView{}, err
	}
	if _, err := deviceFilterIn(request.Snapshot, scope, filter); err != nil {
		return ToastView{}, err
	}

	name := strings.TrimSpace(form.Get(devicesFilterNameField))
	if name == "" {
		name = truncateFilterRunes(filter, devicesFilterNameMax)
	}

	if request.Source.ViewsPart != nil {
		err := request.Source.ViewsPart.SaveFilter(ctx, name, filter)
		if err == nil {
			detail := textbuf.New().Str("Saved ").Quoted(echoText(name)).Str(" for your account.").Slice()

			return ToastView{Level: ToastSuccess, Message: "Filter saved.", Detail: detail}, nil
		}
		if !errors.Is(err, ErrPartNotAvailable) {
			return ToastView{}, err
		}
	}

	detail := textbuf.New().Str("Save filter ").Quoted(echoText(filter)).
		Str(": this hub cannot store a filter yet, so nothing was stored.").Slice()

	return ToastView{Level: ToastInformational, Message: devicesFilterNotSaved, Detail: detail}, nil
}

func truncateFilterRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	count := 0
	for index := range text {
		if count == limit {
			return text[:index]
		}
		count++
	}

	return text
}

// devicesUnknownTab is the refusal of an action posted for a page that has
// no devices table.
func devicesUnknownTab(path string) error {
	return opererr.Wrap(ErrAddressUnknown,
		textbuf.New().Str("The page ").Quoted(path).Str(" has no devices table.").Slice(),
		"Only the Devices tab of the estate and of a group node acts on a selection of devices, so nothing was done.",
		"open "+fleetPath+"estate/"+devicesTab+"/")
}
