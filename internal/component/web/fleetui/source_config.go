// Design: docs/architecture/fleet-interface.md -- the configuration, rollout, audit and administration questions
// Overview: source.go -- the data source seam

package fleetui

import (
	"context"
	"time"
)

// The bounds of the configuration, rollout, audit and administration answers.
const (
	// ConfigTextBytesMax bounds one configuration text.
	ConfigTextBytesMax = 1 << 20
	// ConfigVersionsMax bounds the versions the hub keeps for one device.
	ConfigVersionsMax = 100
	// ConfigChangesMax bounds the changed statements in one diff answer.
	ConfigChangesMax = 1000
	// RolloutsMax bounds the rollouts the hub keeps.
	RolloutsMax = 128
	// RolloutBatchesMax bounds the batches of one rollout.
	RolloutBatchesMax = 100
	// AuditEntriesMax bounds the audit entries one answer holds.
	AuditEntriesMax = 1000
	// TemplatesMax bounds the configuration templates of one hub.
	TemplatesMax = 256
	// AccessProfilesMax bounds the authorization profiles of one hub.
	AccessProfilesMax = 64
)

// DeviceConfigPart answers the configuration the hub holds for a device.
type DeviceConfigPart interface {
	// DeviceConfig answers the configuration the hub holds for one device,
	// at most ConfigTextBytesMax of text.
	// Asked by: the device Config tab. Answered by: fleet-2.
	DeviceConfig(ctx context.Context, device string) (DeviceConfig, error)
}

// ConfigHistoryPart answers what the hub recorded: the versions of a device's
// configuration, their masked text and diff, and pages of the audit trail.
type ConfigHistoryPart interface {
	// ConfigVersions answers the versions the hub has held for one device,
	// at most ConfigVersionsMax, newest first.
	// Asked by: the history section of the device Config tab.
	// Answered by: fleet-ui-6.
	ConfigVersions(ctx context.Context, device string) (ConfigVersions, error)

	// ConfigVersion answers one version of one device's configuration: its
	// masked text and its masked changes against the version before it, at
	// most ConfigTextBytesMax and ConfigChangesMax. An unknown version wraps
	// ErrObjectUnknown.
	// Asked by: the diff in the side panel of a history row and of an audit row.
	// Answered by: fleet-ui-6.
	ConfigVersion(ctx context.Context, device, version string) (VersionDetail, error)

	// AuditEntries answers one page of the audit trail matching query, at
	// most AuditEntriesMax entries, newest first.
	// Asked by: the audit administration page, the Recent changes card, the
	// audit section of the device Tasks tab. Answered by: fleet-ui-6.
	AuditEntries(ctx context.Context, query AuditQuery) (AuditPage, error)
}

// DivergencePart answers how a device's configuration differs from the hub's.
type DivergencePart interface {
	// Divergence answers the masked changes between the hub's configuration
	// and a diverged device's held copy, at most ConfigChangesMax. A device
	// that is not diverged wraps ErrObjectUnknown: there is no divergence to
	// show.
	// Asked by: the divergence banner and diff of the device Dashboard and
	// Config tabs. Answered by: fleet-ui-6.
	Divergence(ctx context.Context, device string) (Divergence, error)
}

// RolloutPart answers the staged pushes of configuration the hub keeps.
type RolloutPart interface {
	// Rollouts answers every rollout the hub keeps, at most RolloutsMax,
	// newest first.
	// Asked by: the estate Rollouts tab, the Rollouts and Needs attention
	// cards. Answered by: fleet-5.
	Rollouts(ctx context.Context) ([]Rollout, error)

	// Rollout answers one rollout with its batches, at most
	// RolloutBatchesMax, and its devices. An unknown name wraps
	// ErrObjectUnknown.
	// Asked by: the rollout page. Answered by: fleet-5.
	Rollout(ctx context.Context, name string) (RolloutDetail, error)
}

// TemplatePart answers the configuration templates of the hub.
type TemplatePart interface {
	// Templates answers the configuration templates, at most TemplatesMax.
	// Asked by: the templates administration page. Answered by: fleet-2.
	Templates(ctx context.Context) ([]Template, error)
}

// AccessPart answers who may do what in the fleet interface.
type AccessPart interface {
	// AccessProfiles answers what each authorization profile may do in the
	// fleet interface, at most AccessProfilesMax.
	// Asked by: the access administration page. Answered by: fleet-ui-6.
	AccessProfiles(ctx context.Context) ([]AccessProfile, error)
}

// SettingsPart answers the fleet settings of the hub.
type SettingsPart interface {
	// Settings answers the fleet settings of the hub.
	// Asked by: the settings administration page. Answered by: fleet-ui-9
	// (hub configuration).
	Settings(ctx context.Context) (Settings, error)
}

// DeviceConfig is the configuration the hub holds for one device.
type DeviceConfig struct {
	Device string
	// Version is the version of Text.
	Version string
	Text    string
}

// ConfigChange is one changed statement between two configuration versions.
type ConfigChange struct {
	Path          string
	Kind          DiffKind
	Old           string
	New           string
	SecretChanged bool
}

// ConfigVersions is the bounded list of versions held for one device.
type ConfigVersions struct {
	Versions  []ConfigVersion
	Truncated bool
}

// ConfigVersion is one version of a device's configuration the hub has held.
type ConfigVersion struct {
	Version string
	Current bool
	Source  string
	At      time.Time
	Actor   string
	Summary string
	// Result is what the device answered when it was sent this version, and
	// Answer the device's words for a refusal. Answer is empty when the
	// device gave none.
	Result     ConfigVersionResult
	Answer     string
	AnsweredAt time.Time
	Readable   bool
}

// VersionDetail is one version of a device's configuration, with its masked
// text and its masked changes against the version before it.
type VersionDetail struct {
	Version         ConfigVersion
	PreviousVersion string
	Text            string
	Changes         []ConfigChange
	DiffTruncated   int
	Unavailable     string
}

// Divergence is both sides of a configuration a device edited locally.
type Divergence struct {
	Device        string
	HubVersion    string
	DeviceVersion string
	// Changes counts the local edits, or is unanswered when the hub could not
	// work out the count.
	Changes Fact[int]
	// EditedAt is when the last local edit was made.
	EditedAt        time.Time
	Diff            []ConfigChange
	DiffTruncated   int
	DiffUnavailable string
	Revert          string
	RevertVoid      string
}

// RolloutState is where a rollout stands. The zero value is not a state.
type RolloutState uint8

const (
	// RolloutStateUnspecified is the invalid zero value.
	RolloutStateUnspecified RolloutState = iota
	// RolloutStatePending means the rollout has not started its first batch.
	RolloutStatePending
	// RolloutStateRolling means a batch is in progress.
	RolloutStateRolling
	// RolloutStatePaused means the rollout stopped between batches and waits
	// for an operator.
	RolloutStatePaused
	// RolloutStateComplete means every batch finished.
	RolloutStateComplete
	// RolloutStateFailed means the rollout stopped on a failure.
	RolloutStateFailed
	// RolloutStateAborted means an operator stopped the rollout.
	RolloutStateAborted
)

var (
	rolloutStateWords = []string{enumWordUnspecified, enumWordPending, "Rolling", "Paused", "Complete", enumWordFailed, "Aborted"}
	rolloutStateKeys  = []string{enumKeyUnspecified, enumKeyPending, "rolling", "paused", "complete", enumKeyFailed, "aborted"}
)

// String answers the word a page shows for the state.
func (state RolloutState) String() string {
	return enumText(rolloutStateWords, state)
}

// Key answers the state's name in a filter.
func (state RolloutState) Key() string {
	return enumText(rolloutStateKeys, state)
}

// ParseRolloutState answers the state a filter names, or false.
func ParseRolloutState(key string) (RolloutState, bool) {
	return enumParse[RolloutState](rolloutStateKeys, key)
}

// Rollout is one staged push of a configuration to many devices, without its
// batches and devices.
type Rollout struct {
	Name string
	// Target says what the devices were chosen from: a filter or a group.
	Target       string
	State        RolloutState
	Actor        string
	Started      time.Time
	BatchesTotal int
	BatchesDone  int
	DevicesTotal int
	DevicesDone  int
	// PauseReason says why the rollout paused, in the hub's own words. It
	// means nothing unless State is RolloutStatePaused.
	PauseReason string
}

// RolloutDetail is one rollout with its batches and devices.
type RolloutDetail struct {
	Rollout Rollout
	// Batches holds every batch in order, at most RolloutBatchesMax.
	Batches []RolloutBatch
	// Devices holds every targeted device, at most DevicesMax.
	Devices []RolloutDevice
	// PauseDevices names the devices that caused the pause.
	PauseDevices []string
}

// RolloutBatch is one batch of a rollout.
type RolloutBatch struct {
	// Number is the batch's position, from one.
	Number int
	State  RolloutState
}

// RolloutDevice is what one device of a rollout answered.
type RolloutDevice struct {
	Device string
	// Batch is the number of the batch the device is in.
	Batch int
	// Result is where the device stands, and Answer the device's answer.
	Result RolloutResult
	Answer string
	// Answered reports whether the device has been sent the configuration.
	Answered bool
	// At is when it answered. It means nothing while Answered is false.
	At time.Time
}

// AuditQuery narrows and pages a request to the hub's audit trail.
type AuditQuery struct {
	Actor   string
	Event   string
	Device  string
	Outcome string
	Since   time.Time
	Until   time.Time
	Cursor  string
	Limit   int
}

// AuditPage is one page of the hub's audit trail.
type AuditPage struct {
	Entries []AuditEntry
	HasMore bool
	Cursor  string
}

// AuditEntry is one permanent record of who did what.
type AuditEntry struct {
	ID    string
	At    time.Time
	Actor string
	Event string
	// Target is the device or the set of devices the event was about.
	Target string
	// Devices counts the devices the event touched.
	Devices int
	Result  AuditResult
	Summary string
	Version string
	// TaskID is the task the entry belongs to. It is empty for an entry no
	// task wrote.
	TaskID string
}

// Template is one configuration template.
type Template struct {
	Name string
	// Groups names the configuration groups assigned to the template.
	Groups []string
	// Devices counts the devices whose configuration comes from it.
	Devices int
	Changed time.Time
	Actor   string
}

// AccessScope says how many declared devices an authorization profile allows
// for one fleet capability. The zero value is not a scope.
type AccessScope uint8

const (
	// AccessScopeUnspecified is the invalid zero value.
	AccessScopeUnspecified AccessScope = iota
	// AccessScopeNone means no declared device is allowed.
	AccessScopeNone
	// AccessScopeSome means some declared devices are allowed.
	AccessScopeSome
	// AccessScopeAll means every declared device is allowed.
	AccessScopeAll
	// AccessScopeNotAvailable means no part answers this capability yet.
	AccessScopeNotAvailable
)

var accessScopeWords = []string{
	enumWordUnspecified, "No device", "Some devices", "Every device", wordNotAvailable,
}

// String answers the word a page shows for the scope.
func (scope AccessScope) String() string {
	return enumText(accessScopeWords, scope)
}

// AccessGrant is what an authorization profile allows for one capability.
type AccessGrant struct {
	Scope   AccessScope
	Devices int
}

// AccessProfile is what one authorization profile may do in the fleet
// interface.
type AccessProfile struct {
	Name        string
	FleetMode   AccessGrant
	Console     AccessGrant
	Diagnostics AccessGrant
	ConfigPush  AccessGrant
	Rollouts    AccessGrant
}

// Settings is the fleet settings of a hub. Any field not answered by the hub
// carries an unreported Fact and renders as "Not reported", never 0.
type Settings struct {
	// OfflineAlarmDelay is how long a device stays without a connection
	// before its offline alarm opens.
	OfflineAlarmDelay Fact[time.Duration]
	// CPUAlarmPercent, MemoryAlarmPercent, and StorageAlarmPercent are the
	// bus hub alarms resource thresholds above which resource alarms open after
	// ResourceAlarmDelay.
	CPUAlarmPercent     Fact[float64]
	MemoryAlarmPercent  Fact[float64]
	StorageAlarmPercent Fact[float64]
	ResourceAlarmDelay  Fact[time.Duration]
	// FinishedTasksKept is how many finished tasks the hub keeps.
	FinishedTasksKept Fact[int]
	// EventStreamsMax is the maximum of live event streams.
	EventStreamsMax Fact[int]
}
