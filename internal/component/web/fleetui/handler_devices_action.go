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

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The fields the bulk form posts. TableActions names the selection fields:
// row once per checked row, all, set while the selection is every row the
// filter matches, and untold once per level of the page's group whose part gave
// no answer when the form was drawn.
const (
	devicesFieldAction = "action"
	devicesFieldRow    = "row"
	devicesFieldAll    = "all"
	devicesFieldUntold = "untold"
	// devicesAllMatches is the value of devicesFieldAll while the selection
	// is every match.
	devicesAllMatches = "1"
)

// devicesActionName is the registered action of a devices table's
// selection. The path of the table's page follows it in the action's
// address, so the action knows which object's devices the selection and the
// filter are about.
const devicesActionName = "devices"

// devicesActionFilterSave is the action of the Save control of the query
// row. It posts the bulk form, which carries the filter, and needs no
// selected row.
const devicesActionFilterSave = "filter-save"

const (
	devicesFilterNameField = "filter_name"
	devicesFilterNameMax   = 64
)

// devicesPrototypeWord is the message of every action the prototype answers.
const devicesPrototypeWord = "The prototype changed nothing"

// devicesToastNamesMax is how many device names a toast lists before it
// counts the others.
const devicesToastNamesMax = 5

// devicesCountToken stands for the number of selected devices in the text a
// destructive confirmation asks the operator to type. The count is known in
// the browser only, so the confirm dialog's script writes it in.
const devicesCountToken = "{count}"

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
	// devicesPlaceDestructive is the part of the More menu listed last and
	// apart, whose actions are confirmed by typing the count of devices.
	devicesPlaceDestructive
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
}

// devicesActions are the actions of a selection, in the order the table
// lists them. The three diagnostics are read-only sample tools.
var devicesActions = []devicesAction{
	{key: "label-add", label: "Add label", icon: glyphPlus, detail: devicesLabelDetail, place: devicesPlaceBar, labelEdit: true},
	{key: "label-remove", label: "Remove label", icon: glyphClose, detail: devicesLabelDetail, place: devicesPlaceBar, labelEdit: true},
	{
		key: "config-push", label: devicesWordPushConfig, icon: iconAdmin, place: devicesPlaceBar,
		detail: "A rollout of the hub's configuration starts, with the selected devices as its target.",
	},
	{
		key: "diagnostic-version", label: "Run diagnostic: show version", icon: glyphTerminal,
		detail: devicesDiagnosticDetail, place: devicesPlaceMore,
	},
	{
		key: "diagnostic-health", label: "Run diagnostic: show health", icon: glyphTerminal,
		detail: devicesDiagnosticDetail, place: devicesPlaceMore,
	},
	{
		key: "diagnostic-peers", label: "Run diagnostic: show bgp", icon: glyphTerminal,
		detail: devicesDiagnosticDetail, place: devicesPlaceMore,
	},
	{
		key: "estate-remove", label: "Remove from the estate", icon: glyphTrash, place: devicesPlaceDestructive,
		detail: "The hub forgets the devices: each must enroll again to come back.",
	},
}

// view answers the action as the table draws it: a button of the bulk form,
// enabled while a row is selected, that asks for confirmation first. The
// confirmation of a label edit says when source has no part to carry it out.
func (action *devicesAction) view(source *Parts) ActionView {
	confirm := &ConfirmView{Action: action.label, Targets: "The selected devices", Detail: action.detail}
	if action.labelEdit {
		confirm.Missing = missingPart(source.LabelEditPart, partLabelEdit)
	}
	if action.place == devicesPlaceDestructive {
		confirm.Destructive = true
		confirm.Expect = devicesCountToken
	}

	return ActionView{
		Label: action.label, Icon: action.icon, Form: devicesFormID,
		Name: devicesFieldAction, Value: action.key, Bulk: true, Confirm: confirm,
	}
}

// devicesActionViews answers the actions the table draws at place, over source.
func devicesActionViews(source *Parts, place devicesPlace) []ActionView {
	views := make([]ActionView, 0, len(devicesActions))
	for index := range devicesActions {
		if devicesActions[index].place != place {
			continue
		}
		views = append(views, devicesActions[index].view(source))
	}

	return views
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
			Detail:  "Select at least one row, then choose " + action.label + " again.",
		}, nil
	}
	// After the selection is judged, so a filter nobody can apply is refused for
	// what it is.
	if action.labelEdit {
		// The sample estate stores nothing, so its toast already says so.
		if _, sample := request.Source.EstatePart.(SampleSource); !sample {
			return ToastView{}, devicesNoLabelPosted()
		}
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

// devicesNoLabelPosted is the refusal of a label action. The dialog has no field
// for a label yet, so no post of the table says which one was meant.
func devicesNoLabelPosted() error {
	return opererr.New("Labels cannot be edited from this page yet.",
		"The action names no label, so nothing was changed and nothing waits for a commit.",
		"in the configuration editor, set bus hub server <server> client <device> label <key> value <value>, then commit")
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
// name every device of the table.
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
		matched := filter.Apply(scope)
		names := make([]string, 0, len(matched))
		for index := range matched {
			names = append(names, matched[index].Device.Name)
		}

		return names, nil, nil
	}

	rows := form[devicesFieldRow]
	if len(rows) > DevicesMax {
		return nil, nil, devicesSelectionTooLarge(len(rows))
	}

	held := make(map[string]struct{}, len(scope))
	for index := range scope {
		held[scope[index].Device.Name] = struct{}{}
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
