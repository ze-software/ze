// Design: docs/architecture/fleet-interface.md -- the tree views and saved filters of a hub
// Related: register.go -- registers the part
// Related: ../viewer.go -- the viewer, which answers the accepted configuration and identity
// Related: ../yang/ze-fleet-ui-conf.yang -- the tree-view settings this file reads, and their bounds
// Related: pkg/zefs/keys.go -- KeyFleetSavedFilters, where per-account saved filters live

package estate

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

type filterViewer interface {
	Identity() plugin.CallerIdentity
}

const (
	savedFiltersVersion   = 1
	savedFilterAccountMax = 128
	savedFilterNameMax    = 128
)

// savedFiltersMu serializes read-modify-write updates to per-account saved
// filter lists in statestore.
var savedFiltersMu sync.Mutex

type savedFiltersRecord struct {
	Version int                   `json:"version"`
	Filters []fleetui.SavedFilter `json:"filters"`
}

// viewsPart is the views part of a hub (fleetui.ViewsPart). It reads the tree
// views from the configuration the hub runs, at each question, so a commit shows
// with no apply step, and persists each account's saved filters in statestore.
// Safe for concurrent use.
type viewsPart struct{}

// TreeViews answers the tree views the running configuration declares, in its
// order. With no running configuration it answers an operator error.
func (viewsPart) TreeViews(ctx context.Context) ([]fleetui.TreeView, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return declaredTreeViews(viewer.AcceptedConfig())
}

// declaredTreeViews reads the tree views under bus hub. The bounds, the title
// and the levels are not checked again: the module of the settings carries them,
// and no configuration that breaks one is accepted.
func declaredTreeViews(tree *config.Tree) ([]fleetui.TreeView, error) {
	if tree == nil {
		return nil, noRunningConfiguration()
	}

	declared := []fleetui.TreeView{}
	bus := tree.GetContainer("bus")
	if bus == nil {
		return declared, nil
	}
	hub := bus.GetContainer("hub")
	if hub == nil {
		return declared, nil
	}
	for _, entry := range hub.GetListOrdered("tree-view") {
		title, _ := entry.Value.Get("title")
		declared = append(declared, fleetui.TreeView{
			Name: entry.Key, Title: title, Levels: entry.Value.GetSlice("level"),
		})
	}

	return declared, nil
}

// SavedFilters answers the filters saved by the viewer's account, up to
// fleetui.SavedFiltersMax. An unavailable or unreadable store returns an
// operator error, never an empty list.
func (viewsPart) SavedFilters(ctx context.Context) ([]fleetui.SavedFilter, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return savedFiltersOf(viewer)
}

func savedFiltersOf(viewer filterViewer) ([]fleetui.SavedFilter, error) {
	key, err := savedFiltersKey(viewer)
	if err != nil {
		return nil, err
	}

	return readSavedFilters(key)
}

// SaveFilter stores filter under name for the viewer's account, persisting durably
// in statestore before returning nil. A name that holds another filter is refused.
func (viewsPart) SaveFilter(ctx context.Context, name, filter string) error {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return err
	}

	return saveFilterFor(viewer, name, filter)
}

func saveFilterFor(viewer filterViewer, name, filter string) error {
	name = strings.TrimSpace(name)
	filter = strings.TrimSpace(filter)
	if err := validateSavedFilterInput(name, filter); err != nil {
		return err
	}

	key, err := savedFiltersKey(viewer)
	if err != nil {
		return err
	}

	savedFiltersMu.Lock()
	defer savedFiltersMu.Unlock()

	filters, err := readSavedFilters(key)
	if err != nil {
		return err
	}

	if held := savedFilterAt(filters, name); held >= 0 {
		if filters[held].Filter == filter {
			return nil
		}

		return savedFilterNameTaken(&filters[held])
	}
	if len(filters) >= fleetui.SavedFiltersMax {
		return opererr.New(
			"You already have "+strconv.Itoa(fleetui.SavedFiltersMax)+" saved filters.",
			"An account keeps at most "+strconv.Itoa(fleetui.SavedFiltersMax)+" saved filters, so this one was not saved.",
			"remove an existing saved filter before saving a new one")
	}

	return writeSavedFilters(key, append(filters, fleetui.SavedFilter{Name: name, Filter: filter}))
}

// savedFilterAt answers the index of the filter saved under name, or -1.
func savedFilterAt(filters []fleetui.SavedFilter, name string) int {
	return slices.IndexFunc(filters, func(saved fleetui.SavedFilter) bool { return saved.Name == name })
}

// savedFilterNameTaken is the refusal of a name that holds another filter.
func savedFilterNameTaken(held *fleetui.SavedFilter) error {
	return opererr.New(
		"You already have a saved filter named "+strconv.Quote(held.Name)+".",
		"It holds the filter "+strconv.Quote(held.Filter)+", which would be lost, so nothing was saved.",
		"choose another name, or remove that filter first on Administration, Saved filters")
}

// RenameFilter gives the filter saved under name the name newName, with one write,
// so a store that fails leaves the filter as it was, its default mark included.
func (viewsPart) RenameFilter(ctx context.Context, name, newName string) error {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return err
	}

	return renameFilterFor(viewer, name, newName)
}

func renameFilterFor(viewer filterViewer, name, newName string) error {
	name, newName = strings.TrimSpace(name), strings.TrimSpace(newName)

	key, err := savedFiltersKey(viewer)
	if err != nil {
		return err
	}

	savedFiltersMu.Lock()
	defer savedFiltersMu.Unlock()

	filters, err := readSavedFilters(key)
	if err != nil {
		return err
	}
	target := savedFilterAt(filters, name)
	if target < 0 {
		return unknownSavedFilter(name)
	}
	if err := validateSavedFilterInput(newName, filters[target].Filter); err != nil {
		return err
	}
	held := savedFilterAt(filters, newName)
	if held == target {
		return nil
	}
	if held >= 0 {
		return savedFilterNameTaken(&filters[held])
	}
	filters[target].Name = newName

	return writeSavedFilters(key, filters)
}

// RemoveFilter removes the filter saved under name from the viewer's account.
// An unknown name wraps fleetui.ErrObjectUnknown.
func (viewsPart) RemoveFilter(ctx context.Context, name string) error {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return err
	}

	return removeFilterFor(viewer, name)
}

func removeFilterFor(viewer filterViewer, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return opererr.Wrap(fleetui.ErrObjectUnknown,
			"No saved filter name was given.",
			"Nothing was removed from the saved filters.",
			"choose the saved filter to remove")
	}

	key, err := savedFiltersKey(viewer)
	if err != nil {
		return err
	}

	savedFiltersMu.Lock()
	defer savedFiltersMu.Unlock()

	filters, err := readSavedFilters(key)
	if err != nil {
		return err
	}

	target := -1
	for index := range filters {
		if filters[index].Name == name {
			target = index
			break
		}
	}
	if target < 0 {
		return unknownSavedFilter(name)
	}

	filters = slices.Delete(filters, target, target+1)

	return writeSavedFilters(key, filters)
}

// SetDefaultFilter marks the filter saved under name as the default for the
// viewer's account, clearing any previous default. An unknown name wraps
// fleetui.ErrObjectUnknown.
func (viewsPart) SetDefaultFilter(ctx context.Context, name string) error {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return err
	}

	return setDefaultFilterFor(viewer, name)
}

func setDefaultFilterFor(viewer filterViewer, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return opererr.Wrap(fleetui.ErrObjectUnknown,
			"No saved filter name was given.",
			"The default saved filter did not change.",
			"choose the saved filter to make default")
	}

	key, err := savedFiltersKey(viewer)
	if err != nil {
		return err
	}

	savedFiltersMu.Lock()
	defer savedFiltersMu.Unlock()

	filters, err := readSavedFilters(key)
	if err != nil {
		return err
	}

	found := false
	for index := range filters {
		isDefault := filters[index].Name == name
		filters[index].Default = isDefault
		if isDefault {
			found = true
		}
	}
	if !found {
		return unknownSavedFilter(name)
	}

	return writeSavedFilters(key, filters)
}

// savedFiltersKey resolves and validates the per-account ZeFS key.
func savedFiltersKey(viewer filterViewer) (string, error) {
	if viewer == nil {
		return "", fleetui.ErrUnauthorized
	}

	account := viewer.Identity().Username
	if !validSavedFilterAccount(account) {
		return "", opererr.New(
			"This account name cannot hold saved filters.",
			"Saved filter storage requires a single-segment account name without path separators or control characters.",
			"sign in with a standard account name")
	}

	key := zefs.KeyFleetSavedFilters.Key(account)
	if !zefs.KeyFleetSavedFilters.Matches(key) {
		return "", opererr.New(
			"This account name cannot hold saved filters.",
			"Saved filter storage requires a single-segment account name without path separators.",
			"sign in with a standard account name")
	}

	return key, nil
}

// validSavedFilterAccount verifies account fits a single safe ZeFS key segment.
func validSavedFilterAccount(account string) bool {
	if account == "" {
		return false
	}
	if len(account) > savedFilterAccountMax {
		return false
	}
	if account == "." {
		return false
	}
	if account == ".." {
		return false
	}
	if strings.Contains(account, "..") {
		return false
	}
	for index := range len(account) {
		ch := account[index]
		if ch == '/' {
			return false
		}
		if ch == '\\' {
			return false
		}
		if ch < 0x20 {
			return false
		}
		if ch == 0x7f {
			return false
		}
	}

	return true
}

func validateSavedFilterInput(name, filter string) error {
	if name == "" {
		return opererr.New(
			"The saved filter has no name.",
			"Give the filter a name so it can be listed and removed later.",
			"enter a name for the saved filter")
	}
	if utf8.RuneCountInString(name) > savedFilterNameMax {
		return opererr.New(
			"The saved filter name is longer than "+strconv.Itoa(savedFilterNameMax)+" characters.",
			"Long names cannot be stored for an account.",
			"shorten the name to "+strconv.Itoa(savedFilterNameMax)+" characters or fewer")
	}
	if filter == "" {
		return opererr.New(
			"There is no filter to save.",
			"An empty filter cannot be saved.",
			"enter a filter expression before saving")
	}
	if utf8.RuneCountInString(filter) > fleetui.FilterLengthMax {
		return opererr.New(
			"The filter is longer than "+strconv.Itoa(fleetui.FilterLengthMax)+" characters.",
			"Long filters cannot be applied by the devices table.",
			"shorten the filter to "+strconv.Itoa(fleetui.FilterLengthMax)+" characters or fewer")
	}

	return nil
}

func readSavedFilters(key string) ([]fleetui.SavedFilter, error) {
	data, found, err := statestore.Read(key)
	if err != nil {
		return nil, opererr.Wrap(err,
			"Saved filters could not be read from the store.",
			"The store did not answer with this account's saved filters, so none are shown.",
			"ze show doctor")
	}
	// refuse-by-default: guards viewsPart -- an absent statestore key (found == false with err == nil) means this account has saved no filter yet
	if !found {
		return []fleetui.SavedFilter{}, nil
	}
	if len(data) > zefs.FleetSavedFiltersValueMax {
		return nil, opererr.New(
			"The stored saved filters exceed the store limit.",
			"The saved filter record is larger than "+strconv.Itoa(zefs.FleetSavedFiltersValueMax)+" bytes and cannot be read safely.",
			"ze data rm "+key)
	}

	var rec savedFiltersRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, opererr.Wrap(err,
			"The saved filters stored for this account are corrupt.",
			"The JSON record could not be parsed, so saved filters cannot be trusted or modified.",
			"ze data rm "+key)
	}
	if rec.Version != savedFiltersVersion {
		return nil, opererr.New(
			"The saved filters record uses an unsupported format version "+strconv.Itoa(rec.Version)+".",
			"This hub only reads saved filter records of version "+strconv.Itoa(savedFiltersVersion)+".",
			"ze data rm "+key)
	}
	if len(rec.Filters) > fleetui.SavedFiltersMax {
		return nil, opererr.New(
			"The saved filters record holds "+strconv.Itoa(len(rec.Filters))+" filters, more than the "+strconv.Itoa(fleetui.SavedFiltersMax)+" allowed.",
			"The record is out of bounds and cannot be served safely.",
			"ze data rm "+key)
	}
	if rec.Filters == nil {
		return []fleetui.SavedFilter{}, nil
	}

	return rec.Filters, nil
}

func writeSavedFilters(key string, filters []fleetui.SavedFilter) error {
	data, err := json.Marshal(savedFiltersRecord{Version: savedFiltersVersion, Filters: filters})
	if err != nil {
		return opererr.Wrap(err,
			"The saved filters could not be encoded.",
			"Nothing was written to the store.",
			"ze show doctor")
	}
	if len(data) > zefs.FleetSavedFiltersValueMax {
		return opererr.New(
			"The saved filters exceed the "+strconv.Itoa(zefs.FleetSavedFiltersValueMax)+" byte limit.",
			"Nothing was written to the store.",
			"remove or shorten some saved filters")
	}
	if err := statestore.Write(key, data); err != nil {
		return opererr.Wrap(err,
			"The saved filters could not be written to the store.",
			"The change did not reach durable storage.",
			"ze show doctor")
	}

	return nil
}

func unknownSavedFilter(name string) error {
	return opererr.Wrap(fleetui.ErrObjectUnknown,
		"This account has no saved filter named "+strconv.Quote(name)+".",
		"Nothing changed in the account's saved filters.",
		"reload the saved filters list")
}

// noRunningConfiguration is the refusal of a Ze that has accepted no
// configuration, as one started with ze start --web-only.
func noRunningConfiguration() error {
	return opererr.New("This Ze runs no configuration, so its tree views cannot be read.",
		"The tree views are declared under bus hub in the running configuration. The built-in views still work.",
		"ze start --web 3443")
}
