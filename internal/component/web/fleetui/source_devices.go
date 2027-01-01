// Design: docs/architecture/fleet-interface.md -- the estate, the device facts, the views and the label edits
// Overview: source.go -- the data source seam
// Related: state.go -- the display state derived from these facts
// Related: derive.go -- the device view the pages work on

package fleetui

import (
	"context"
	"net/netip"
	"time"
)

// The bounds of the estate, device-fact and views answers.
const (
	// DevicesMax bounds the devices of one estate.
	DevicesMax = 4096
	// LabelsMax bounds the labels of one device.
	LabelsMax = 32
	// HealthComponentsMax bounds the health components of one device. It is the
	// most a health report may hold (fleet.HealthComponentsMax), so no report the
	// hub accepted is cut or refused.
	HealthComponentsMax = 128
	// TreeViewsMax bounds the tree views a hub declares.
	TreeViewsMax = 32
	// TreeLevelsMax bounds the levels of one tree view, and so the depth of
	// the tree and of a group address.
	TreeLevelsMax = 8
	// SavedFiltersMax bounds the saved filters of one account.
	SavedFiltersMax = 64
	// StagedGroupsMax bounds the groups with a staged rollout block.
	StagedGroupsMax = 1024
)

// EstatePart answers which devices the estate holds, and the hub's clock.
// Every page asks it.
type EstatePart interface {
	// Now answers the hub's clock. Every age and every chart range on a page
	// is measured against it, so no page reads the wall clock.
	// Asked by: every page. Answered by: fleet-ui-2.
	Now(ctx context.Context) (time.Time, error)

	// Estate answers what names the estate.
	// Asked by: the shell header and the estate pages.
	// Answered by: fleet-ui-2.
	Estate(ctx context.Context) (Estate, error)

	// Devices answers every device of the estate, at most DevicesMax. It
	// leaves the fields of the four device-fact parts below zero, and a value
	// in one is overwritten: Parts.Devices joins them, and is what a page asks.
	// Asked by: the tree, the devices tables, the estate and group
	// dashboards, the header search, the labels administration page.
	// Answered by: fleet-ui-2.
	Devices(ctx context.Context) ([]Device, error)

	// Device answers one device by name, filled as Devices fills it. An
	// unknown name is DeviceUnknownError.
	// Asked by: no page yet, each finds its device in the answer of Devices.
	// Answered by: fleet-ui-2.
	Device(ctx context.Context, name string) (Device, error)

	// StagedGroups answers the exact names of configuration groups holding an
	// active rollout block in the accepted configuration, at most
	// StagedGroupsMax. When the build schema has no bus/hub/group/rollout
	// node, it answers an operator error wrapping ErrStagedRolloutsUnsupported.
	// Answered by: fleet-ui-2.
	StagedGroups(ctx context.Context) ([]string, error)

	// GroupHasHiddenDevices reports whether group (exact case-sensitive) holds
	// at least one declared device visible to the viewer and at least one
	// declared device the viewer may not read. Answers false when the viewer
	// sees every device of group, or reads no device of group.
	// Answered by: fleet-ui-2.
	GroupHasHiddenDevices(ctx context.Context, group string) (bool, error)
}

// The four device-fact parts below each answer some facts of the devices: a
// batch method for every device, keyed by the device's name, and a method for
// one device. Both MUST answer the same facts for the same device. A device
// the part holds nothing for is absent from the batch, and the method for one
// device answers the zero value for it, without an error: which devices exist
// is the estate part's answer. A batch holds at most DevicesMax devices.
//
// The set asks them, not the pages. Parts.Devices and Parts.Device join each
// answer to the estate's devices by name, and ignore a name the estate does
// not hold. A part that is absent, or that answers an error, gives no fact. The
// fields of the inventory, the hardware, the figures of the last sample, the
// relay grant, the group and the template then hold that state, with the error of
// a part that failed or refused the account, and each page shows it. The error of
// any of the four is also raised as a doctor event, unless it refuses the account
// or the request was canceled.
//
// Inventory fills Device.Inventory, HealthReported and Health, and the hardware
// of a DeviceSystem. The last sample fills Device.Latest. The relay grant fills
// RelayProfile of Device.Connection. The assignment fills Device.Group and
// Device.Config.Template.

// InventoryHealthPart answers what each device reported about its identity,
// its health and its hardware.
type InventoryHealthPart interface {
	// InventoryHealth answers the reports of every device, by name.
	// Answered by: fleet-ui-2.
	InventoryHealth(ctx context.Context) (map[string]InventoryHealth, error)

	// InventoryHealthOf answers the reports of one device. A device that sent
	// none has Inventory.Reported and HealthReported false.
	// Answered by: fleet-ui-2.
	InventoryHealthOf(ctx context.Context, name string) (InventoryHealth, error)
}

// LatestSamplePart answers the last sample of each device.
type LatestSamplePart interface {
	// LatestSamples answers the last sample of every device, by name.
	// Answered by: fleet-ui-2.
	LatestSamples(ctx context.Context) (map[string]LatestSample, error)

	// LatestSampleOf answers the last sample of one device. A device that
	// sent none has Reported false.
	// Answered by: fleet-ui-2.
	LatestSampleOf(ctx context.Context, name string) (LatestSample, error)
}

// RelayGrantPart answers what each device grants to relayed commands.
type RelayGrantPart interface {
	// RelayGrants answers the grant of every device, by name.
	// Answered by: fleet-ui-4.
	RelayGrants(ctx context.Context) (map[string]RelayGrant, error)

	// RelayGrantOf answers the grant of one device. A device whose grant
	// nobody reported has Reported false.
	// Answered by: fleet-ui-4.
	RelayGrantOf(ctx context.Context, name string) (RelayGrant, error)
}

// AssignmentPart answers the configuration group and template of each device.
type AssignmentPart interface {
	// Assignments answers the assignment of every device, by name.
	// Answered by: fleet-2.
	Assignments(ctx context.Context) (map[string]Assignment, error)

	// AssignmentOf answers the assignment of one device.
	// Answered by: fleet-2.
	AssignmentOf(ctx context.Context, name string) (Assignment, error)
}

// ViewsPart answers the tree views of the hub, and keeps the saved filters of
// the viewer's account. No method takes an account, so a caller cannot name
// another one.
type ViewsPart interface {
	// TreeViews answers the tree views the hub's configuration declares, at
	// most TreeViewsMax, each of at most TreeLevelsMax levels. The built-in
	// views are not among them: see BuiltinTreeViews.
	// Asked by: the tree view menu and the tree views administration page.
	// Answered by: fleet-ui-2 (hub configuration).
	TreeViews(ctx context.Context) ([]TreeView, error)

	// SavedFilters answers the filters the viewer's account saved, at most
	// SavedFiltersMax.
	// Asked by: the saved filters menu of the devices table, the target list of
	// the new rollout form and the saved filters administration page.
	// Answered by: fleet-ui-2 (per-account state).
	SavedFilters(ctx context.Context) ([]SavedFilter, error)

	// SaveFilter saves filter under name for the viewer's account. A name that
	// holds another filter is refused, in one step with the save, so two saves at
	// once never replace a filter. Past SavedFiltersMax, or when the store fails,
	// it answers an operator error and saves nothing.
	// Asked by: the Save control of the devices table.
	// Answered by: fleet-ui-2 (per-account state).
	SaveFilter(ctx context.Context, name, filter string) error

	// RenameFilter gives the filter saved under name the name newName, in one
	// step. It keeps its text, its place and its default mark. An unknown name
	// wraps ErrObjectUnknown, and a newName that is taken is refused. After an
	// error nothing changed.
	// Asked by: the saved filters administration page.
	// Answered by: fleet-ui-2 (per-account state).
	RenameFilter(ctx context.Context, name, newName string) error

	// RemoveFilter removes the filter saved under name from the viewer's
	// account. An unknown name wraps ErrObjectUnknown. When the store fails it
	// answers an operator error and removes nothing.
	// Asked by: no page yet. Answered by: fleet-ui-2 (per-account state).
	RemoveFilter(ctx context.Context, name string) error

	// SetDefaultFilter makes the filter saved under name the default of the
	// estate's devices tab for the viewer's account, in place of the one that
	// was. An unknown name wraps ErrObjectUnknown. When the store fails it
	// answers an operator error and changes nothing.
	// Asked by: no page yet. Answered by: fleet-ui-2 (per-account state).
	SetDefaultFilter(ctx context.Context, name string) error
}

// LabelEditPart stages label edits among the viewer's own pending
// configuration changes. It commits nothing: a label changes when the viewer
// commits. No method takes an account, so a caller cannot name another one. An
// error that wraps ErrUnauthorized says that the viewer may not make the change.
//
// No page asks these methods yet.
type LabelEditPart interface {
	// SetLabel stages label on each named device, of which there are at most
	// DevicesMax, and answers what became of each. After an error nothing is
	// staged.
	// Answered by: fleet-ui-2.
	SetLabel(ctx context.Context, devices []string, label Label) (LabelEdit, error)

	// RemoveLabel stages the removal of the label key from each named device,
	// of which there are at most DevicesMax, and answers what became of each.
	// Its errors are those of SetLabel.
	// Answered by: fleet-ui-2.
	RemoveLabel(ctx context.Context, devices []string, key string) (LabelEdit, error)

	// PendingChanges answers how many configuration changes the viewer has
	// pending, those that are no label edit included. A count that cannot be
	// read is an operator error, never zero. It wraps ErrUnauthorized for a
	// viewer who may not commit, and a page then shows no count and no error.
	// Answered by: fleet-ui-2.
	PendingChanges(ctx context.Context) (int, error)

	// DropUndeclaredLabelEdits drops the viewer's staged label edits of each
	// client entry the committed configuration no longer holds, and names the
	// devices, at most DevicesMax. A deactivated entry is still held. It keeps the label edits of an entry for
	// which the viewer has another change pending, such as its creation: the
	// viewer is adding that device. The answer is empty when there was none to
	// drop.
	// Answered by: fleet-ui-2.
	DropUndeclaredLabelEdits(ctx context.Context) ([]string, error)
}

// Estate is what names the set of devices one hub manages. There is one per
// hub.
type Estate struct {
	// Name is the name of the hub, which is the name of the estate.
	Name string
}

// Device is one managed Ze instance, as the hub holds it. It holds facts
// only: the display state is derived by DeviceDisplayState.
//
// A Device is larger than a function should take by value: pass a pointer.
type Device struct {
	Name string
	// Labels are the device's labels, at most LabelsMax, in the order the
	// source gives them. A key appears once.
	Labels []Label
	// Group is the configuration group of the device, the unit that assigns
	// a configuration template. It is None when the device is in none, and it
	// holds the state of the assignment part when that gave no answer.
	Group Fact[string]
	// SecretSet reports whether the hub holds a secret for the device. The
	// secret itself never leaves the hub.
	SecretSet bool
	// RecordUnreadable reports that the hub holds a record of the device and
	// cannot read it. A connection or a fetch the hub then holds nothing about is
	// not known to have never happened, so no place may say "never" for it.
	RecordUnreadable bool
	Connection       Connection
	Config           ConfigFacts
	// HealthReported reports whether a health report has arrived. Health
	// means nothing while it is false. It is false too when the inventory-health
	// part gave no answer, which Inventory.unanswered tells apart.
	HealthReported bool
	// Health holds the components of the last health report, at most
	// HealthComponentsMax.
	Health    []HealthComponent
	Inventory Inventory
	Latest    LatestSample
}

// Label is one key and value attached to a device, such as site=lon.
type Label struct {
	Key   string
	Value string
}

// Connection is the state of a device's managed connection.
type Connection struct {
	// Connected reports whether the device holds a managed connection now.
	Connected bool
	// Since is when the present connection was made. It means nothing while
	// Connected is false.
	Since time.Time
	// EverConnected reports whether the hub has ever seen the device.
	EverConnected bool
	// LastSeen is when the last connection ended. It means nothing while
	// Connected is true or EverConnected is false.
	LastSeen time.Time
	// SourceAddr is the address the device connects from. The invalid Addr
	// means the hub holds none.
	SourceAddr netip.Addr
	// RelayProfile is the profile the device's configuration grants to relayed
	// commands. None is a device that grants no profile, and so refuses them. A
	// grant the device did not report, or whose part gave no answer, is not a
	// refusal: the device still judges each command.
	RelayProfile Fact[string]
}

// ConfigFacts is the state of a device's configuration, as the hub holds it.
type ConfigFacts struct {
	State ConfigState
	// HubVersion is the version the hub holds for the device.
	HubVersion string
	// DeviceVersion is the version the device last said it runs. It is empty
	// when the device never said so.
	DeviceVersion string
	// Template is the name of the template the configuration comes from. It
	// is None when the configuration is the device's own, and it holds the state
	// of the assignment part when that gave no answer.
	Template Fact[string]
	// Fetched reports whether the device has fetched a configuration.
	Fetched bool
	// LastFetch is when the device last fetched. It means nothing while
	// Fetched is false.
	LastFetch time.Time
	// LastFetchResult is the result of that fetch, in the device's words.
	LastFetchResult string
}

// HealthComponent is one component of a device's health report.
type HealthComponent struct {
	Name   string
	State  HealthState
	Detail string
}

// Inventory is what a device is: its hardware and software identity.
type Inventory struct {
	// Reported reports whether the device has sent its inventory. While it is
	// false the part gives no other field. It is false too when the part gave no
	// answer, and each other field then holds the state of the part.
	Reported bool

	// A device can send an inventory that lacks some of these: a host without
	// DMI data has no serial number. The part leaves such a field alone, which
	// then reads as not reported, and MUST NOT give an empty text or the invalid
	// Addr in its place. The join reads those two as not reported all the same.

	Model           Fact[string]
	Serial          Fact[string]
	SoftwareVersion Fact[string]
	Build           Fact[string]
	Kernel          Fact[string]
	// ManagementAddr is the address of the device's own interface.
	ManagementAddr Fact[netip.Addr]
}

// LatestSample is the last sample a device reported. A real sample carries only
// some of its figures, so each figure, the counts and the start time included,
// is a Fact: the part gives those the sample carries, a measured 0 included,
// and leaves the others alone, which then read as not reported.
type LatestSample struct {
	// Reported reports whether a sample has arrived. While it is false, At
	// means nothing, and the part gives no figure. It is false too when the part
	// gave no answer, and each figure then holds the state of the part.
	Reported bool
	// At is when the hub received the sample, on the hub's clock.
	At time.Time
	// StartedAt is when the host of the device started, which its uptime is
	// counted from. It is not when Ze started on it.
	StartedAt Fact[time.Time]

	CPUPercent        Fact[float64]
	MemoryPercent     Fact[float64]
	StoragePercent    Fact[float64]
	Load              Fact[float64]
	MemoryUsedBytes   Fact[uint64]
	MemoryTotalBytes  Fact[uint64]
	StorageUsedBytes  Fact[uint64]
	StorageTotalBytes Fact[uint64]
	TrafficInBps      Fact[uint64]
	TrafficOutBps     Fact[uint64]

	// A device that runs no BGP gives no peer count, and one that runs BGP with
	// no peer gives counts of 0. PeersDown and InterfacesDown leave out what is
	// administratively down only when the sample carries that count too: without
	// it, they include it. A real sample counts physical interfaces only.
	PeersEstablished    Fact[int]
	PeersDown           Fact[int]
	PeersAdminDown      Fact[int]
	InterfacesUp        Fact[int]
	InterfacesDown      Fact[int]
	InterfacesAdminDown Fact[int]
}

// InventoryHealth is what one device reported about its identity, its health
// and its hardware. The zero value is a device that reported nothing.
type InventoryHealth struct {
	Inventory Inventory
	// HealthReported reports whether a health report has arrived. Health
	// means nothing while it is false.
	HealthReported bool
	// Health holds the components of the last health report, at most
	// HealthComponentsMax.
	Health []HealthComponent
	// Hardware holds the device's hardware, at most HardwareItemsMax. It
	// arrives with the inventory.
	Hardware []HardwareItem
}

// RelayGrant is what one device grants to relayed commands. The zero value is
// a grant nobody reported, which is not a refusal.
type RelayGrant struct {
	// Reported reports whether the device said what it grants. The other
	// fields mean nothing while it is false.
	Reported bool
	// RelayGranted reports whether the device's configuration grants a
	// profile to relayed commands.
	RelayGranted bool
	// RelayProfile is the profile the device grants. It means nothing while
	// RelayGranted is false.
	RelayProfile string
}

// Assignment is the configuration group of one device and the template its
// configuration comes from. The zero value is an assignment nobody reported. A
// part MUST answer None for a device it knows to have no group or no template,
// and never an empty name, which the join reads as None.
type Assignment struct {
	// Group is the configuration group, or None when the device is in none.
	Group Fact[string]
	// Template is the name of the template, or None when the configuration is
	// the device's own.
	Template Fact[string]
}

// LabelEdit is what became of one label edit over several devices. Every
// device named in the edit is in Staged or in Skipped, once.
type LabelEdit struct {
	// Staged names the devices whose edit waits for the viewer's commit.
	Staged []string
	// Skipped holds the devices the edit left alone.
	Skipped []LabelSkip
}

// LabelSkip is one device a label edit left alone.
type LabelSkip struct {
	Device string
	// Reason says why, in words a page shows as they are.
	Reason string
}

// TreeView is one way of grouping the estate into a tree: an ordered list of
// level keys, at most TreeLevelsMax. A key is a registered tree level or a
// label key.
type TreeView struct {
	// Name is the view's name in an address.
	Name string
	// Title is what the view menu shows.
	Title  string
	Levels []string
}

// SavedFilter is one filter an account saved under a name.
type SavedFilter struct {
	Name   string
	Filter string
	// Default reports whether the account made it the default of the estate's
	// devices tab.
	Default bool
}
