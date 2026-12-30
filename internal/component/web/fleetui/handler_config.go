// Design: docs/architecture/fleet-interface.md -- the device Config tab, its divergence resolution, and what the manage pages share
// Related: page_config.templ -- draws the tab, its sections and the side panel with a diff
// Related: handler_rollouts.go, handler_audit.go, handler_admin.go -- the other pages of the manage family
// Related: table.go -- deviceFilterOver, which judges the target of a rollout
// Related: register_manage_pages.go -- registers the pages, tabs and fragments of this family
//
// The Config tab reads the configuration the hub holds for one device, its
// history, and, for a diverged device, both sides of the divergence. Nothing
// here changes anything: every action opens the confirm dialog, and its
// request answers a toast saying the prototype changed nothing.

package fleetui

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// configWordVersion labels a version of a device's configuration, not its
// software version.
const configWordVersion = "Version"

// The fragments the manage family registers. Each section of a page that can
// fail on its own is one of them, so it can be fetched again alone.
const (
	fragmentConfigState    = "config-state"
	fragmentConfigText     = "config-text"
	fragmentConfigHistory  = "config-history"
	fragmentDivergence     = "config-divergence"
	fragmentRolloutPreview = "rollout-preview"
)

// The tabs and administration pages of the manage family, as their address
// segments name them.
const (
	tabDeviceConfig     = "config"
	tabEstateRollouts   = "rollouts"
	tabAdminAudit       = "audit"
	tabAdminDevices     = "devices"
	tabAdminLabels      = "labels"
	tabAdminTreeViews   = "tree-views"
	tabAdminFilters     = "filters"
	tabAdminTemplates   = "templates"
	tabAdminAccess      = "access"
	tabAdminHistory     = "history"
	tabAdminSettings    = "settings"
	tabDeviceDashboard  = TabDashboard
	manageActionFormID  = "fleet-manage-actions"
	manageActionSep     = ":"
	exactTimeLayout     = "2006-01-02 15:04:05 MST"
	clockLayout         = "15:04"
	prototypeNothing    = "The prototype changed nothing."
	divergenceSub       = "divergence"
	wordNever           = "never"
	wordConfigTitle     = "Configuration"
	wordHistory         = "History"
	wordStateLine       = "State"
	wordNotRecorded     = "Not recorded"
	wordReadOnlyOffline = "The device is offline: the hub cannot change its configuration until it connects again."
)

// The keys of the two resolutions of a divergence. Each gives up one side.
const (
	keepDeviceKey            = "keep-device"
	restoreHubKey            = "restore-hub"
	savedFilterRenameAction  = "rename-filter"
	savedFilterRemoveAction  = "remove-filter"
	savedFilterDefaultAction = "default-filter"
)

// ErrResolutionRefused means a divergence was not resolved: the device has not
// diverged, or the part of the data source that holds both sides gave no answer.
var ErrResolutionRefused = errors.New("the resolution of the divergence was refused")

// manageActions names every action of the manage family by the key its
// request carries, with the words its toast says it would have done. The
// toast is the whole of what a prototype action does.
var manageActions = map[string]string{
	"edit-config":            "Edit the configuration",
	"rollback":               "Roll back to this version",
	keepDeviceKey:            "Keep the device's changes",
	restoreHubKey:            "Restore the hub's version",
	"pause":                  "Pause the rollout",
	"resume":                 "Resume the rollout",
	"abort":                  "Abort the rollout",
	"force-complete":         "Force the rollout complete",
	rolloutStartKey:          "Start the rollout",
	"add-device":             "Add the device",
	"edit-device":            "Edit the device",
	"remove-device":          "Remove the device",
	"rename-value":           "Rename the label value",
	"remove-key":             "Remove the label key",
	"add-view":               "Add a tree view",
	"move-up":                "Move the level up",
	"move-down":              "Move the level down",
	"remove-view":            "Remove the tree view",
	savedFilterRenameAction:  "Rename the saved filter",
	savedFilterRemoveAction:  "Remove the saved filter",
	savedFilterDefaultAction: "Make the saved filter the default",
	"edit-template":          "Change the template",
	"change-access":          "Change the access of the profile",
	"change-setting":         "Change the setting",
	"change-history":         "Change the history retention",
	"preview-default":        "Preview the template",
}

// manageAction answers an action of the manage family that submits the
// family's action form with key and target, behind confirm.
func manageAction(key, label, target string, confirm *ConfirmView) ActionView {
	return ActionView{
		Label: label, Form: manageActionFormID, Name: paramItem,
		Value: key + manageActionSep + target, Confirm: confirm,
	}
}

// manageActionName is the registered action every manage page's controls
// post to.
const manageActionName = "manage"

// manageForm answers the hidden form every manage action submits: it posts
// to the manage action of the page in hand, whose answer is a toast.
func manageForm(request *PageRequest) ManageFormView {
	return ManageFormView{ID: manageActionFormID, URL: ActionAddress(manageActionName, request.Address)}
}

// manageActionAnswer answers the toast of one prototype action. The item
// field is the action's key and its target. An action nobody declared
// answers an error toast that names it, since the form's answer is swapped
// nowhere else. A rollout over a refused target and a resolution of a divergence
// nobody can read answer the refusal: the page can have been drawn while the part
// still answered.
func manageActionAnswer(ctx context.Context, request *PageRequest, form url.Values) (ToastView, error) {
	key, target, _ := strings.Cut(form.Get(paramItem), manageActionSep)

	word, known := manageActions[key]
	if !known {
		return ToastView{
			Level:   ToastError,
			Message: textbuf.New().Str("The fleet interface has no action named ").Quoted(echoText(key)).Str(".").String(),
			Detail:  "Nothing was done. Reload the page to get its current actions.",
		}, nil
	}
	if key == rolloutStartKey {
		if _, err := deviceFilterOver(request.Snapshot.Views, request.Address.View.Filter); err != nil {
			return ToastView{}, err
		}
	}
	if key == keepDeviceKey || key == restoreHubKey {
		device, err := FindDevice(request.Snapshot.Views, target)
		if errors.Is(err, ErrObjectUnknown) {
			return ToastView{
				Level:   ToastError,
				Message: "The estate holds no device of this name.",
				Detail: textbuf.New().Str(word).Str(" on ").Quoted(echoText(target)).
					Str(" was not done. Reload the page to get its current devices.").String(),
			}, nil
		}
		if err != nil {
			return ToastView{}, err
		}
		if err := divergenceResolvable(ctx, request, device, word); err != nil {
			return ToastView{}, err
		}
	}

	if isSavedFilterAction(key) {
		toast, handled, err := manageSavedFilterAction(ctx, request, key, target, form)
		if err != nil {
			return ToastView{}, err
		}
		if handled {
			return toast, nil
		}
	}

	detail := textbuf.New().Str(word)
	if target != "" {
		detail.Str(" on ").Str(echoText(target))
	}
	detail.Str(" was not done: in the functional interface it goes through the candidate, the diff and the commit.")

	return ToastView{Level: ToastInformational, Message: prototypeNothing, Detail: detail.String()}, nil
}

func isSavedFilterAction(key string) bool {
	return key == savedFilterDefaultAction || key == savedFilterRemoveAction || key == savedFilterRenameAction
}

// manageSavedFilterAction executes saved-filter mutations against ViewsPart on
// live hubs (returning handled=false for SampleSource or ErrPartNotAvailable).
func manageSavedFilterAction(
	ctx context.Context, request *PageRequest, key, target string, form url.Values,
) (ToastView, bool, error) {
	if _, sample := request.Source.EstatePart.(SampleSource); sample {
		return ToastView{}, false, nil
	}
	if request.Source.ViewsPart == nil {
		return ToastView{}, false, nil
	}

	var err error
	var message, detail string
	switch key {
	case savedFilterDefaultAction:
		err = request.Source.ViewsPart.SetDefaultFilter(ctx, target)
		message = "Default filter updated."
		detail = textbuf.New().Quoted(echoText(target)).Str(" is now the default filter for the estate Devices tab.").Slice()
	case savedFilterRemoveAction:
		err = request.Source.ViewsPart.RemoveFilter(ctx, target)
		message = "Saved filter removed."
		detail = textbuf.New().Str("Removed ").Quoted(echoText(target)).Str(" from your saved filters.").Slice()
	case savedFilterRenameAction:
		return manageRenameSavedFilter(ctx, request.Source.ViewsPart, target, strings.TrimSpace(form.Get("name")))
	default:
		return ToastView{}, true, opererr.New(
			"Unknown saved filter action "+echoText(key)+".",
			"Only rename, remove, and set-default saved filter actions are supported.",
			"reload the page and choose an action from the row menu")
	}
	if errors.Is(err, ErrPartNotAvailable) {
		return ToastView{}, false, nil
	}
	if err != nil {
		return ToastView{}, true, err
	}

	return ToastView{Level: ToastSuccess, Message: message, Detail: detail}, true, nil
}

func manageRenameSavedFilter(ctx context.Context, views ViewsPart, target, newName string) (ToastView, bool, error) {
	if newName == "" {
		return ToastView{}, true, opererr.New(
			"No new name was given for the saved filter.",
			"Renaming a saved filter requires the new name.",
			"provide a new name and try again")
	}

	filters, err := views.SavedFilters(ctx)
	if errors.Is(err, ErrPartNotAvailable) {
		return ToastView{}, false, nil
	}
	if err != nil {
		return ToastView{}, true, err
	}

	var matched *SavedFilter
	for index := range filters {
		if filters[index].Name == target {
			matched = &filters[index]
			break
		}
	}
	if matched == nil {
		return ToastView{}, true, opererr.Wrap(ErrObjectUnknown,
			"This account has no saved filter named "+echoText(target)+".",
			"Nothing changed in the account's saved filters.",
			"reload the page to see your current saved filters")
	}

	if err := views.SaveFilter(ctx, newName, matched.Filter); err != nil {
		return ToastView{}, true, err
	}
	if matched.Default {
		if err := views.SetDefaultFilter(ctx, newName); err != nil {
			return ToastView{}, true, err
		}
	}
	if newName != target {
		if err := views.RemoveFilter(ctx, target); err != nil {
			return ToastView{}, true, err
		}
	}

	detail := textbuf.New().Str("Renamed ").Quoted(echoText(target)).Str(" to ").Quoted(echoText(newName)).Byte('.').Slice()

	return ToastView{Level: ToastSuccess, Message: "Saved filter renamed.", Detail: detail}, true, nil
}

// divergenceResolvable refuses a resolution of the divergence of device unless
// the divergence part answers both sides now. word names the resolution. A device
// that has not diverged is refused too.
func divergenceResolvable(ctx context.Context, request *PageRequest, device *DeviceView, word string) error {
	if name := device.Device.Name; device.Device.Config.State != ConfigStateDiverged {
		return opererr.Wrap(ErrResolutionRefused, name+" has not diverged.",
			textbuf.New().Quoted(word).Str(" gives up one side of a divergence, and this device has none, so nothing was done.").Slice(),
			"reload the page to see the state of its configuration")
	}

	held, err := divergenceOf(ctx, request, device)
	if err != nil {
		return err
	}
	if held.missing() == nil {
		return nil
	}

	cause := held.failed()
	fix := "try again once the difference can be read"
	if cause == nil {
		fix = "upgrade the hub to a release that answers them, then try again"
	}

	return partRefused(ErrResolutionRefused, textbuf.New().Quoted(word).Str(" on ").Str(device.Device.Name),
		"both sides of the divergence", cause,
		"Without them nobody can tell which changes would be lost, so nothing was done.", fix)
}

// rowAddress answers the address of the page in hand with row opened.
func rowAddress(request *PageRequest, row string) string {
	address := request.Address
	address.View.Row = row

	return address.String()
}

// subAddress answers the address of the page in hand with its sub parameter
// set to sub.
func subAddress(request *PageRequest, sub string) string {
	address := request.Address
	address.View.Sub = sub

	return address.String()
}

// deviceTabHref answers the address of one tab of a device.
func deviceTabHref(request *PageRequest, device, tab string) string {
	return Address{Kind: ObjectDevice, Device: device, Tab: tab, View: linkView(request)}.String()
}

// whenCell answers the cell of a time, relative to the hub's clock.
func whenCell(request *PageRequest, at time.Time) CellView {
	return TimeCell(Own(RelativeTime(request.Snapshot.Now.Sub(at))), at.Format(exactTimeLayout))
}

// whenText answers a time as a page writes it beside a word: relative, then
// exact.
func whenText(request *PageRequest, at time.Time) string {
	return textbuf.New().Str(RelativeTime(request.Snapshot.Now.Sub(at))).Str(" (").
		Str(at.Format(exactTimeLayout)).Byte(')').String()
}

// sectionOf runs one section builder and answers the section, drawn as the
// failure state when the builder fails, so one section's failure leaves the
// others standing.
func sectionOf(ctx context.Context, request *PageRequest, title, fragment string, build FragmentBuilder) ManageSectionView {
	body, err := build(ctx, request, "")
	if err != nil {
		body = failureHero(request, err)
	}

	return ManageSectionView{Title: title, Name: fragment, Body: body}
}

// configDevice answers the device the Config tab of request belongs to.
func configDevice(request *PageRequest) (*DeviceView, error) {
	return FindDevice(request.Snapshot.Views, request.Address.Device)
}

// configContent builds the Config tab of a device: the offline banner, the
// divergence when the device is diverged, the state line, the configuration
// text and the history.
func configContent(ctx context.Context, request *PageRequest) (templ.Component, error) {
	device, err := configDevice(request)
	if err != nil {
		return nil, err
	}

	view := ConfigTabView{Form: manageForm(request)}
	if !device.Device.Connection.Connected {
		banner := offlineBanner(request, device)
		view.Offline = &banner
	}

	if device.Device.Config.State == ConfigStateDiverged {
		view.Sections = append(view.Sections,
			sectionOf(ctx, request, "Divergence", fragmentDivergence, divergenceFragment))
	}

	view.Sections = append(view.Sections,
		sectionOf(ctx, request, wordStateLine, fragmentConfigState, configStateFragment),
		sectionOf(ctx, request, wordConfigTitle, fragmentConfigText, configTextFragment),
		sectionOf(ctx, request, wordHistory, fragmentConfigHistory, configHistoryFragment),
	)

	return ConfigTab(view), nil
}

// offlineBanner answers the banner of a device the hub cannot reach.
func offlineBanner(request *PageRequest, device *DeviceView) CalloutView {
	seen := device.neverSeen("The hub has never seen it.")
	if device.SeenKnown {
		seen = textbuf.New().Str("It was last seen ").Str(RelativeTime(device.SeenAgo)).Str(", at ").
			Str(request.Snapshot.Now.Add(-device.SeenAgo).Format(exactTimeLayout)).Str(".").String()
	}

	return CalloutView{
		Title: device.Device.Name + " is offline, so its configuration is read-only.",
		Text:  "The hub cannot change a disconnected device's configuration. " + seen + " The history below stays readable.",
	}
}

// configStateFragment answers the state line and the source of a device's
// configuration.
func configStateFragment(_ context.Context, request *PageRequest, _ string) (templ.Component, error) {
	device, err := configDevice(request)
	if err != nil {
		return nil, err
	}

	return KeyValueList(KeyValueListView{Rows: configStateRows(request, device)}), nil
}

// configStateRows answers the rows of the state line. The group of a device with
// its own configuration is left out, because it assigns no template. When nobody
// could tell the template or the group, the row holds the state and stands.
func configStateRows(request *PageRequest, device *DeviceView) []ValueView {
	facts := &device.Device.Config

	fetch := ""
	if facts.Fetched {
		fetch = textbuf.New().Str(whenText(request, facts.LastFetch)).Str(": ").Str(facts.LastFetchResult).String()
	}
	// A device that fetched and whose running version the hub does not hold runs
	// one the hub was not told of: it is not a device with none.
	noVersion := versionText("")
	if facts.Fetched {
		noVersion = wordNotReported
	}
	runs := device.recorded(facts.DeviceVersion, noVersion)

	rows := []ValueView{
		{Label: wordConfigTitle, Status: device.configStatus()},
		{Label: "Device runs", Text: Own(runs), Mono: true, Copy: facts.DeviceVersion != ""},
		{Label: "Hub holds", Text: Own(versionText(facts.HubVersion)), Mono: true, Copy: facts.HubVersion != ""},
		{Label: "Last fetch", Text: Own(device.recorded(fetch, wordNever))},
	}

	if facts.Template.none() {
		return append(rows, ValueView{Label: "Source", Text: Own("Its own configuration")})
	}

	source := ValueView{Label: "Source", Text: facts.Template.Shown(func(name string) string { return "Template " + name })}
	if name, given := facts.Template.Value(); given {
		source.Href = Address{Kind: ObjectAdmin, Tab: tabAdminTemplates, View: ViewParams{Row: name}}.String()
	}
	rows = append(rows, source)
	if !device.Device.Group.none() {
		rows = append(rows, ValueView{Label: devicesWordGroup, Text: device.Device.Group.Shown(ownText)})
	}

	return rows
}

// configVersionNone is the word the state line writes for no version.
const configVersionNone = "none"

// versionText answers a version as the state line writes it.
func versionText(version string) string {
	if version == "" {
		return configVersionNone
	}

	return version
}

// configTextFragment answers the configuration the hub holds for the device,
// read-only, with the Edit action.
func configTextFragment(ctx context.Context, request *PageRequest, _ string) (templ.Component, error) {
	device, err := configDevice(request)
	if err != nil {
		return nil, err
	}

	held, err := partCard(ctx, request.Source.DeviceConfigPart, partDeviceConfig,
		func(part DeviceConfigPart, ctx context.Context) (DeviceConfig, error) {
			return part.DeviceConfig(ctx, device.Device.Name)
		})
	if err != nil {
		return nil, err
	}
	if missing := held.missing(); missing != nil {
		return ConfigText(ConfigTextView{Missing: missing}), nil
	}
	config, _ := held.Value()

	edit := manageAction("edit-config", "Edit", device.Device.Name, nil)
	edit.Icon = glyphEdit
	edit.Confirm = &ConfirmView{
		Action:  "Edit the configuration",
		Targets: device.Device.Name,
		Detail:  "The prototype has no editor: in the functional interface the configuration opens in the YANG editor, with the candidate and the commit bar.",
	}
	if !device.Device.Connection.Connected {
		edit.Disabled = true
		edit.Reason = wordReadOnlyOffline
	}

	return ConfigText(ConfigTextView{Version: config.Version, Text: config.Text, Edit: edit}), nil
}

// configHistoryFragment answers the versions the hub has held for the
// device, newest first, or the state of the missing versions.
func configHistoryFragment(ctx context.Context, request *PageRequest, _ string) (templ.Component, error) {
	device, err := configDevice(request)
	if err != nil {
		return nil, err
	}

	held := configVersions(ctx, request, device.Device.Name)
	list, _ := held.Value()
	versions := list.Versions

	rows := make([]RowView, 0, len(versions))
	for index := range versions {
		version := &versions[index]
		rollback := manageAction("rollback", "Roll back to this version", device.Device.Name+"@"+version.Version,
			&ConfirmView{
				Action:  "Roll back to this version",
				Targets: device.Device.Name + " version " + version.Version,
				Detail:  "The version is staged as a candidate; nothing reaches the device before the commit.",
			})
		if !device.Device.Connection.Connected {
			rollback.Disabled = true
			rollback.Reason = wordReadOnlyOffline
		}

		at := TextCell(Own(wordNotRecorded))
		if !version.At.IsZero() {
			at = whenCell(request, version.At)
		}
		actor := wordNotRecorded
		if version.Actor != "" {
			actor = version.Actor
		}

		rows = append(rows, RowView{
			ID: version.Version, Name: version.Version,
			EyeHref: rowAddress(request, version.Version),
			Opened:  request.Address.View.Row == version.Version,
			Cells: []CellView{
				at, MonoCell(Own(version.Version)), TextCell(Own(actor)),
				TextCell(Own(version.Summary)), StatusCell(ConfigVersionResultStatus(version.Result)),
			},
			Menu: &MenuView{Label: "Actions for version " + version.Version, Items: []ActionView{rollback}},
		})
	}

	return TableSection(TableSectionView{Table: TableView{
		Name: "Configuration versions of " + device.Device.Name,
		Headers: []ColumnHeaderView{
			{Label: wordTime, Kind: ColumnKindTime}, {Label: configWordVersion, Kind: ColumnKindText},
			{Label: auditWordActor, Kind: ColumnKindText}, {Label: wordSummary, Kind: ColumnKindText},
			{Label: "Result on the device", Kind: ColumnKindState},
		},
		Rows:     rows,
		Missing:  held.missing(),
		Controls: true,
		Empty:    &StateHeroView{Kind: HeroNoData, Sentence: "The hub holds no earlier version of this configuration."},
	}}), nil
}

// configVersions answers the versions the hub has held for device, newest
// first, or the state of the config-history part.
func configVersions(ctx context.Context, request *PageRequest, device string) Fact[ConfigVersions] {
	return partFact(ctx, request.Source.ConfigHistoryPart, partConfigHistory,
		func(part ConfigHistoryPart, ctx context.Context) (ConfigVersions, error) {
			return part.ConfigVersions(ctx, device)
		})
}

// configVersionDetail answers the masked detail of device at version, or the
// state of the config-history part.
func configVersionDetail(ctx context.Context, request *PageRequest, device, version string) Fact[VersionDetail] {
	return partFact(ctx, request.Source.ConfigHistoryPart, partConfigHistory,
		func(part ConfigHistoryPart, ctx context.Context) (VersionDetail, error) {
			return part.ConfigVersion(ctx, device, version)
		})
}

// divergenceOpened reports whether the address shows the difference of a
// diverged device: the "Review the difference" link sets the sub parameter
// to divergenceSub, and that is the mark that the difference was seen.
func divergenceOpened(request *PageRequest) bool {
	return request.Address.View.Sub == divergenceSub
}

// divergenceOf asks the divergence part for both sides of device, or answers the
// state of the part. A device the part holds no divergence of is the error. An
// address can ask for the divergence of a device that did not diverge, and the
// estate part says so while the divergence part is missing or fails: that is the
// error then, and not the state of the part.
func divergenceOf(ctx context.Context, request *PageRequest, device *DeviceView) (Fact[Divergence], error) {
	name := device.Device.Name

	held, err := partObject(ctx, request.Source.DivergencePart, partDivergence,
		func(part DivergencePart, ctx context.Context) (Divergence, error) {
			return part.Divergence(ctx, name)
		})
	if err != nil {
		return Fact[Divergence]{}, err
	}

	if device.Device.Config.State != ConfigStateDiverged {
		if held.missing() != nil {
			return Fact[Divergence]{}, notDiverged(name)
		}
	}

	return held, nil
}

// divergenceFragment answers the divergence banner, the difference when it
// was opened, and the two resolutions. While the part is missing or fails, the
// banner still says that the device diverged, which the estate part reports.
func divergenceFragment(ctx context.Context, request *PageRequest, _ string) (templ.Component, error) {
	device, err := configDevice(request)
	if err != nil {
		return nil, err
	}

	held, err := divergenceOf(ctx, request, device)
	if err != nil {
		return nil, err
	}

	if missing := held.missing(); missing != nil {
		return DivergenceSection(divergenceMissingView(device.Device.Name, missing)), nil
	}
	divergence, _ := held.Value()

	return DivergenceSection(divergenceView(request, &divergence)), nil
}

// notDiverged is the refusal for the divergence of a device that has none.
func notDiverged(name string) error {
	return opererr.Wrap(ErrObjectUnknown, name+" has not diverged.",
		"The hub does not report this device as holding its own configuration, so there is no divergence to show.",
		"open the device's Config tab to see the state of its configuration")
}

// divergenceTitle is the first line of the banner of the diverged device name.
func divergenceTitle(name string) string {
	return name + " was edited locally while out of the fleet and is holding its own configuration. Nothing has been overwritten."
}

// divergenceMissingView answers the view of the diverged device name while the
// divergence part is missing or fails. Both resolutions are disabled: each gives
// up one side, and neither side can be read.
func divergenceMissingView(name string, missing *Shown) DivergenceView {
	const reason = "The difference cannot be read, so neither side can be chosen."

	keep := manageAction(keepDeviceKey, "Keep the device's changes", name, nil)
	keep.Disabled, keep.Reason = true, reason
	restore := manageAction(restoreHubKey, "Restore the hub's version", name, nil)
	restore.Disabled, restore.Reason = true, reason

	return DivergenceView{
		Banner: CalloutView{Title: divergenceTitle(name), Missing: missing}, Missing: missing, Keep: keep, Restore: restore,
	}
}

// divergenceView answers the view of a divergence: the banner of the spec's
// wireframe, the masked changes from the hub on the left to the device on the
// right, and the resolutions. The destructive one is offered only once the
// difference has been opened and shown.
func divergenceView(request *PageRequest, divergence *Divergence) DivergenceView {
	name := divergence.Device

	bannerText := divergenceBannerText(divergence)
	banner := CalloutView{
		Title: divergenceTitle(name),
		Text:  bannerText,
		Link:  &LinkView{Label: "Review the difference", Href: subAddress(request, divergenceSub)},
	}

	keep := manageAction(keepDeviceKey, "Keep the device's changes", name, &ConfirmView{
		Action:  "Keep the device's changes",
		Targets: name,
		Detail: textbuf.New().Str("The hub's version ").Str(divergence.HubVersion).
			Str(" is replaced by the device's configuration ").Str(divergence.DeviceVersion).Str(".").String(),
	})

	restore := manageAction(restoreHubKey, "Restore the hub's version", name, &ConfirmView{
		Action:  "Restore the hub's version",
		Targets: name,
		Detail: textbuf.New().Str("The hub's version ").Str(divergence.HubVersion).
			Str(" is pushed to the device and its local edit is discarded.").String(),
		Expect:      name,
		Destructive: true,
	})

	opened := divergenceOpened(request)
	if !opened {
		restore.Disabled = true
		restore.Reason = "Review the difference first: this discards the device's local edit, so it is offered once the difference has been opened."
	}

	view := DivergenceView{Banner: banner, Opened: opened, Keep: keep, Restore: restore}
	if opened {
		if divergence.DiffUnavailable == "" {
			view.Diff = DiffView{
				LeftTitle:  "Hub configuration (" + divergence.HubVersion + ")",
				RightTitle: "Device configuration (" + divergence.DeviceVersion + ")",
				Rows:       changeDiffRows(divergence.Diff),
			}
			view.DiffTruncated = divergence.DiffTruncated
		} else {
			view.DiffUnavailable = divergence.DiffUnavailable
			view.Restore.Disabled = true
			view.Restore.Reason = "The difference cannot be shown, so the hub's version cannot be restored from this page."
		}
	}

	return view
}

// divergenceBannerText answers the second line of a divergence banner. An
// unanswered edit count never renders as zero.
func divergenceBannerText(divergence *Divergence) string {
	count, given := divergence.Changes.Value()
	if !given {
		text := textbuf.New().Str("The number of changes is not known.")
		if divergence.DiffUnavailable != "" {
			text.Byte(' ').Str(divergence.DiffUnavailable)
		}

		return text.String()
	}

	text := textbuf.New().Str("Edited: ").Int(int64(count)).Str(changesWord(count))
	if !divergence.EditedAt.IsZero() {
		text.Str(", last at ").Str(divergence.EditedAt.Format(clockLayout))
	}

	return text.Byte('.').String()
}

// changeDiffRows converts masked statement changes from a hub diff into rows
// of the two-column diff component.
func changeDiffRows(changes []ConfigChange) []DiffRowView {
	rows := make([]DiffRowView, 0, len(changes))
	for index := range changes {
		change := &changes[index]
		row := DiffRowView{Kind: change.Kind}
		switch change.Kind {
		case DiffAdded:
			row.Right = formatChangeSide(change.Path, change.New, change.SecretChanged)
		case DiffRemoved:
			row.Left = formatChangeSide(change.Path, change.Old, change.SecretChanged)
		case DiffChanged, DiffSame, DiffUnspecified:
			row.Left = formatChangeSide(change.Path, change.Old, change.SecretChanged)
			row.Right = formatChangeSide(change.Path, change.New, change.SecretChanged)
		}
		rows = append(rows, row)
	}

	return rows
}

// formatChangeSide formats one statement change for one column of a diff.
func formatChangeSide(path, value string, secretChanged bool) string {
	text := path
	if value != "" {
		text = path + ": " + value
	}
	if secretChanged {
		text += " (secret changed)"
	}

	return text
}

// changesWord answers the noun after a count of changes.
func changesWord(count int) string {
	if count == 1 {
		return " change"
	}

	return " changes"
}

// configPanel builds the side panel of the Config tab: the divergence facts
// for the divergence row, and a version with its diff against the version
// before it for any other row. While the versions are missing, the panel holds
// their state under the version the address names.
func configPanel(ctx context.Context, request *PageRequest) (templ.Component, error) {
	device, err := configDevice(request)
	if err != nil {
		return nil, err
	}
	name := device.Device.Name
	closeHref := rowAddress(request, "")

	if divergenceOpened(request) {
		title := "Divergence of " + name
		sides, divergenceErr := divergenceOf(ctx, request, device)
		if divergenceErr != nil {
			return nil, divergenceErr
		}
		if missing := sides.missing(); missing != nil {
			return PanelContent(PanelView{Title: title, CloseHref: closeHref, Missing: missing}), nil
		}
		divergence, _ := sides.Value()

		lastEdit := Own(wordNotRecorded)
		if !divergence.EditedAt.IsZero() {
			lastEdit = Own(whenText(request, divergence.EditedAt))
		}

		return PanelWithDiff(PanelDiffView{Panel: PanelView{
			Title: title, CloseHref: closeHref,
			Cards: []PanelCardView{{Title: "Both sides", Rows: []ValueView{
				{Label: "Hub holds", Text: Own(divergence.HubVersion), Mono: true},
				{Label: "Device holds", Text: Own(divergence.DeviceVersion), Mono: true},
				{Label: "Local edits", Text: divergence.Changes.Shown(countText)},
				{Label: "Last edit", Text: lastEdit},
			}}},
		}}), nil
	}

	wanted := request.Address.View.Row
	held := configVersions(ctx, request, name)
	if missing := held.missing(); missing != nil {
		return PanelContent(PanelView{Title: "Version " + wanted, CloseHref: closeHref, Missing: missing}), nil
	}
	list, _ := held.Value()

	compared, err := versionDiff(ctx, request, name, list.Versions, wanted)
	if err != nil {
		return nil, err
	}
	version := &compared.version

	recordedAt := Own(wordNotRecorded)
	if !version.At.IsZero() {
		recordedAt = Own(whenText(request, version.At))
	}
	actor := wordNotRecorded
	if version.Actor != "" {
		actor = version.Actor
	}

	rows := []ValueView{
		{Label: configWordVersion, Text: Own(version.Version), Mono: true, Copy: true},
		{Label: wordTime, Text: recordedAt},
		{Label: auditWordActor, Text: Own(actor)},
		{Label: wordSummary, Text: Own(version.Summary)},
		{Label: "Result on the device", Status: ConfigVersionResultStatus(version.Result)},
	}
	if version.Answer != "" {
		rows = append(rows, ValueView{Label: "Device answer", Text: Own(version.Answer)})
	}

	return PanelWithDiff(PanelDiffView{
		Panel: PanelView{
			Title: "Version " + version.Version, CloseHref: closeHref,
			Cards: []PanelCardView{{Title: configWordVersion, Rows: rows}},
		},
		Diff:    compared.diff,
		Missing: compared.missing,
		Note:    compared.note,
	}), nil
}

// comparedVersion is one version of a device's configuration, compared with the
// version before it.
type comparedVersion struct {
	version ConfigVersion
	// diff is nil for the oldest version, which has no earlier one, while the
	// detail is missing, or when the hub cannot render the difference.
	diff *DiffView
	// missing is the state of a detail that could not be read, or nil.
	missing *Shown
	// note explains why no diff can be shown or how many changes were left out.
	note string
}

// versionDiff compares the version wanted of a device's configuration with the
// version before it. It refuses a version that is not among versions.
func versionDiff(ctx context.Context, request *PageRequest, device string, versions []ConfigVersion, wanted string) (comparedVersion, error) {
	for index := range versions {
		if versions[index].Version != wanted {
			continue
		}

		compared := comparedVersion{version: versions[index]}
		held := configVersionDetail(ctx, request, device, wanted)
		if compared.missing = held.missing(); compared.missing != nil {
			return compared, nil
		}
		detail, _ := held.Value()

		if detail.Unavailable != "" {
			compared.note = detail.Unavailable
			return compared, nil
		}
		if detail.PreviousVersion == "" && len(detail.Changes) == 0 {
			return compared, nil
		}

		compared.diff = &DiffView{
			LeftTitle: "Version " + detail.PreviousVersion, RightTitle: "Version " + wanted,
			Rows: changeDiffRows(detail.Changes),
		}
		if detail.DiffTruncated > 0 {
			compared.note = countText(detail.DiffTruncated) + " further changes are not shown."
		}

		return compared, nil
	}

	return comparedVersion{}, versionUnknown(device, wanted)
}

// versionUnknown is the refusal for a version the hub does not hold.
func versionUnknown(device, version string) error {
	return opererr.Wrap(ErrObjectUnknown,
		textbuf.New().Str("The hub holds no version ").Quoted(version).Str(" of ").Str(device).Str("'s configuration.").String(),
		"The address names a version that is not in the device's history, so there is no diff to show.",
		"open the device's Config tab and choose a version from its history")
}

// diffCellsMax bounds the table the longest common subsequence of a diff is
// computed in: the product of the line counts of the parts that differ. Past
// it the parts that differ are shown as removed, then added.
const diffCellsMax = 1 << 20

// DiffLines answers the rows of a two-column diff of left against right, line
// by line. A run of removed lines followed by a run of added ones is paired
// into changed lines, so the two columns line up.
func DiffLines(left, right string) []DiffRowView {
	before, after := splitLines(left), splitLines(right)

	head := 0
	for head < len(before) && head < len(after) && before[head] == after[head] {
		head++
	}
	tail := 0
	for tail < len(before)-head && tail < len(after)-head &&
		before[len(before)-1-tail] == after[len(after)-1-tail] {
		tail++
	}

	builder := diffBuilder{}
	for index := range head {
		builder.same(before[index], index+1, index+1)
	}

	middleBefore := before[head : len(before)-tail]
	middleAfter := after[head : len(after)-tail]
	builder.middle(middleBefore, middleAfter, head)

	for index := range tail {
		at := len(before) - tail + index
		builder.same(before[at], at+1, len(after)-tail+index+1)
	}
	builder.flush()

	return builder.rows
}

// splitLines answers the lines of a text, without the empty line after a
// final newline.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}

	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// diffBuilder collects the rows of a diff, holding back removed and added
// lines until a common line or the end pairs them.
type diffBuilder struct {
	rows    []DiffRowView
	removed []DiffRowView
	added   []DiffRowView
}

// same adds a line both sides hold.
func (builder *diffBuilder) same(line string, leftNumber, rightNumber int) {
	builder.flush()
	builder.rows = append(builder.rows, DiffRowView{
		Left: line, Right: line, LeftNumber: leftNumber, RightNumber: rightNumber, Kind: DiffSame,
	})
}

// flush pairs the held removed and added lines into changed lines, then adds
// the rest as they are.
func (builder *diffBuilder) flush() {
	paired := min(len(builder.removed), len(builder.added))
	for index := range paired {
		builder.rows = append(builder.rows, DiffRowView{
			Left: builder.removed[index].Left, LeftNumber: builder.removed[index].LeftNumber,
			Right: builder.added[index].Right, RightNumber: builder.added[index].RightNumber,
			Kind: DiffChanged,
		})
	}
	builder.rows = append(builder.rows, builder.removed[paired:]...)
	builder.rows = append(builder.rows, builder.added[paired:]...)
	builder.removed = builder.removed[:0]
	builder.added = builder.added[:0]
}

// middle adds the lines between the common head and tail, from the longest
// common subsequence while its table fits diffCellsMax. offset is the count
// of lines before them on each side.
func (builder *diffBuilder) middle(before, after []string, offset int) {
	if len(before)*len(after) > diffCellsMax {
		for index, line := range before {
			builder.removed = append(builder.removed, DiffRowView{Left: line, LeftNumber: offset + index + 1, Kind: DiffRemoved})
		}
		for index, line := range after {
			builder.added = append(builder.added, DiffRowView{Right: line, RightNumber: offset + index + 1, Kind: DiffAdded})
		}
		return
	}

	// common[i][j] is the length of the longest common subsequence of
	// before[i:] and after[j:], in one slice of (len(before)+1) rows.
	width := len(after) + 1
	common := make([]int32, (len(before)+1)*width)
	for i, left := range slices.Backward(before) {
		for j, right := range slices.Backward(after) {
			if left == right {
				common[i*width+j] = common[(i+1)*width+j+1] + 1
				continue
			}
			common[i*width+j] = max(common[(i+1)*width+j], common[i*width+j+1])
		}
	}

	i, j := 0, 0
	for i < len(before) && j < len(after) {
		if before[i] == after[j] {
			builder.same(before[i], offset+i+1, offset+j+1)
			i++
			j++
			continue
		}
		if common[(i+1)*width+j] >= common[i*width+j+1] {
			builder.removed = append(builder.removed, DiffRowView{Left: before[i], LeftNumber: offset + i + 1, Kind: DiffRemoved})
			i++
			continue
		}
		builder.added = append(builder.added, DiffRowView{Right: after[j], RightNumber: offset + j + 1, Kind: DiffAdded})
		j++
	}
	for ; i < len(before); i++ {
		builder.removed = append(builder.removed, DiffRowView{Left: before[i], LeftNumber: offset + i + 1, Kind: DiffRemoved})
	}
	for ; j < len(after); j++ {
		builder.added = append(builder.added, DiffRowView{Right: after[j], RightNumber: offset + j + 1, Kind: DiffAdded})
	}
}
