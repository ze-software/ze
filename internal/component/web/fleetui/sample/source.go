// Design: docs/architecture/fleet-interface.md -- the sample data source of the review build
// Detail: estate.go -- the devices of the sample estate, as tables
// Detail: history.go -- the week of samples, generated per request
// Detail: activity.go -- the alarms and the tasks
// Detail: rollout.go -- the rollouts and the audit trail
// Detail: config.go -- the configuration texts, their versions, and the administration answers
// Detail: views.go -- what a sample device answers through the relay
// Detail: console.go -- the commands the sample console answers
// Detail: script.go -- the scripted events and the state they change
// Related: register/register.go -- the registration of this source as every part of a build
//
// Package sample answers the fleet pages from a fixed estate, so the interface
// can be opened and judged before any real estate exists. Importing it
// registers nothing: New builds a source for a caller to serve, and the
// register sub-package registers one as every part. Only a build made with
// the ze_fleet_ui_sample tag links that sub-package, and no shipped build sets
// that tag: sample data in a shipped build would be shown as real. le links
// this package to record the pages, because le is development tooling.
//
// The estate is written as tables. Every time in them is an age, measured
// back from the moment the source was made, so "last seen" and a chart range
// read the same whenever the build is started. The only state that changes is
// the script's: see script.go.
package sample

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
)

// estateName is the name of the sample hub, and so of the sample estate.
const estateName = "hub-lon-01"

// Stepper is the stepped mode of the sample script. The fleet package finds it
// by a type assertion on the event part of the source, for its prototype-only
// routes, and a source that is not the sample one does not have it.
type Stepper interface {
	// Step applies the next event of the script, publishes it, and answers
	// it. It also holds the script, as Hold does. After Close it refuses.
	Step() (fleetui.Event, error)
	// Hold stops the timer from advancing the script, for good. A test calls
	// it before it opens a page, so no event arrives that it did not step.
	Hold()
}

// The interfaces the sample source fills beside the parts, which Parts checks.
// The fleet package looks for both on a member of the set, so a method that no
// longer matched would hide the script or the "Sample data" tag in silence.
var (
	_ fleetui.Stepper      = (*estate)(nil)
	_ fleetui.SampleSource = (*estate)(nil)
)

// estate is the sample data source. Safe for concurrent use.
//
// It owns one goroutine, the script timer. The sequence is: the first
// Subscribe starts it, each tick applies one event of the script, and Close
// stops it and waits for it. A caller that subscribed MUST call Close when the
// source is no longer used; the registered source of a review build lives as
// long as the process.
type estate struct {
	// clock is the wall clock, and start is what it read when the source was
	// made. Neither changes.
	clock func() time.Time
	start time.Time
	// period is the time between two scripted events in timed mode. It is set
	// before the first Subscribe and never after.
	period time.Duration

	feed fleetui.Feed
	// stop is closed by Close to end the timer, and done is closed by the
	// timer when it has ended.
	stop chan struct{}
	done chan struct{}

	// mu guards every field below.
	mu     sync.Mutex
	script scriptState
	// held reports that the timer no longer advances the script.
	held bool
	// started reports that the timer goroutine was started.
	started bool
	closed  bool
	// busyVersionDone records whether version=1.3.9 already returned its one
	// sample busy answer for AC-26.
	busyVersionDone bool
}

// Source is the sample data source as New answers it: the parts the fleet pages
// ask, the stepped script, and Close. A caller that subscribed, or stepped the
// script, MUST call Close when it no longer uses the source.
type Source interface {
	// Parts answers the source as the set the fleet pages take. Each call
	// builds its own set over the one estate, so a caller may replace a member.
	Parts() *fleetui.Parts
	Stepper
	Close()
}

// New builds the sample source over clock: time.Now for a build, a pinned
// function for a recording or a test. It registers nothing, so two sources can
// be served in one process; the register sub-package registers one.
func New(clock func() time.Time) Source {
	return newEstate(clock)
}

// newEstate builds the sample source. clock is the wall clock: time.Now in a
// build, a fixed function in a test.
func newEstate(clock func() time.Time) *estate {
	start := clock()

	return &estate{
		clock:  clock,
		start:  start,
		period: scriptPeriod,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
		script: newScriptState(start),
	}
}

// Parts answers the sample estate as every part of the fleet pages.
func (source *estate) Parts() *fleetui.Parts {
	return &fleetui.Parts{
		EstatePart:          source,
		ViewsPart:           source,
		LabelEditPart:       source,
		InventoryHealthPart: source,
		LatestSamplePart:    source,
		RelayGrantPart:      source,
		AssignmentPart:      source,
		HistoryPart:         source,
		ActivityPart:        source,
		DeviceConfigPart:    source,
		ConfigHistoryPart:   source,
		DivergencePart:      source,
		RolloutPart:         source,
		TemplatePart:        source,
		AccessPart:          source,
		SettingsPart:        source,
		DeviceViewPart:      source,
		EventPart:           source,
	}
}

// snapshot is everything an answer is computed from: the two clocks and the
// script's state, copied under the lock. The tables never change, so an
// answer built from one snapshot is consistent with itself.
type snapshot struct {
	start  time.Time
	now    time.Time
	script scriptState
}

// snapshot copies the state an answer is computed from.
func (source *estate) snapshot() *snapshot {
	source.mu.Lock()
	defer source.mu.Unlock()

	return &snapshot{start: source.start, now: source.clock(), script: source.script.clone()}
}

// ago answers the moment age before the source was made.
func (snap *snapshot) ago(age time.Duration) time.Time {
	return snap.start.Add(-age)
}

// Close stops the script timer, waits for it, and closes the event feed. A
// second Close does nothing.
func (source *estate) Close() {
	source.mu.Lock()
	if source.closed {
		source.mu.Unlock()
		return
	}
	source.closed = true
	started := source.started
	source.mu.Unlock()

	close(source.stop)
	if started {
		<-source.done
	}
	source.feed.Close()
}

// Now answers the clock of the sample hub.
func (source *estate) Now(context.Context) (time.Time, error) {
	return source.clock(), nil
}

// SampleData marks the estate part as answering an invented estate, which the
// fleet header says with its "Sample data" tag (fleetui.SampleSource).
func (*estate) SampleData() {}

// Estate answers the name of the sample estate.
func (*estate) Estate(context.Context) (fleetui.Estate, error) {
	return fleetui.Estate{Name: estateName}, nil
}

// Devices answers the sample devices, each with the fields of the estate part
// only. A caller that wants their facts asks the set Parts answers. Each call
// builds its own.
func (source *estate) Devices(context.Context) ([]fleetui.Device, error) {
	return devicesAt(source.snapshot()), nil
}

// Device answers one sample device by name, filled as Devices fills it.
func (source *estate) Device(_ context.Context, name string) (fleetui.Device, error) {
	row, err := findRow(name)
	if err != nil {
		return fleetui.Device{}, err
	}

	return deviceAt(row, source.snapshot()), nil
}

// StagedGroups answers the sample groups that carry a staged rollout block,
// leaving other groups unstaged so both answers can be seen.
func (*estate) StagedGroups(context.Context) ([]string, error) {
	return []string{"edge-routers"}, nil
}

// GroupHasHiddenDevices answers false: every sample account sees the whole
// sample estate.
func (*estate) GroupHasHiddenDevices(context.Context, string) (bool, error) {
	return false, nil
}

// TreeViews answers the tree views the sample hub declares.
func (*estate) TreeViews(context.Context) ([]fleetui.TreeView, error) {
	return declaredTreeViews(), nil
}

// SavedFilters answers the same saved filters to every account: the sample
// hub keeps no state of an account.
func (*estate) SavedFilters(context.Context) ([]fleetui.SavedFilter, error) {
	return savedFilters(), nil
}

// SaveFilter refuses: the sample hub stores no filter.
func (*estate) SaveFilter(context.Context, string, string) error {
	return filterWriteRefused()
}

// RenameFilter refuses: the sample hub's saved filters are fixed.
func (*estate) RenameFilter(context.Context, string, string) error {
	return filterWriteRefused()
}

// RemoveFilter refuses: the sample hub's saved filters are fixed.
func (*estate) RemoveFilter(context.Context, string) error {
	return filterWriteRefused()
}

// SetDefaultFilter refuses: the sample hub's saved filters are fixed.
func (*estate) SetDefaultFilter(context.Context, string) error {
	return filterWriteRefused()
}

// SetLabel refuses: the sample hub has no configuration to stage an edit in.
func (*estate) SetLabel(context.Context, []string, fleetui.Label) (fleetui.LabelEdit, error) {
	return fleetui.LabelEdit{}, labelEditRefused()
}

// RemoveLabel refuses: the sample hub has no configuration to stage an edit
// in.
func (*estate) RemoveLabel(context.Context, []string, string) (fleetui.LabelEdit, error) {
	return fleetui.LabelEdit{}, labelEditRefused()
}

// PendingChanges answers zero, which is the true count: the sample hub
// refuses every edit, so none is ever pending.
func (*estate) PendingChanges(context.Context) (int, error) {
	return 0, nil
}

// DropUndeclaredLabelEdits answers that there was none to drop, because the
// sample hub refuses every edit.
func (*estate) DropUndeclaredLabelEdits(context.Context) ([]string, error) {
	return []string{}, nil
}

// InventoryHealth answers what every sample device reported about itself.
func (*estate) InventoryHealth(context.Context) (map[string]fleetui.InventoryHealth, error) {
	return factsByDevice(inventoryHealthAt), nil
}

// InventoryHealthOf answers what one sample device reported about itself.
func (*estate) InventoryHealthOf(_ context.Context, name string) (fleetui.InventoryHealth, error) {
	return factOfDevice(name, inventoryHealthAt), nil
}

// LatestSamples answers the last sample of every sample device.
func (source *estate) LatestSamples(context.Context) (map[string]fleetui.LatestSample, error) {
	snap := source.snapshot()

	return factsByDevice(func(row *deviceRow) fleetui.LatestSample { return latestAt(row, snap) }), nil
}

// LatestSampleOf answers the last sample of one sample device.
func (source *estate) LatestSampleOf(_ context.Context, name string) (fleetui.LatestSample, error) {
	snap := source.snapshot()

	return factOfDevice(name, func(row *deviceRow) fleetui.LatestSample { return latestAt(row, snap) }), nil
}

// RelayGrants answers what every sample device grants to relayed commands.
func (*estate) RelayGrants(context.Context) (map[string]fleetui.RelayGrant, error) {
	return factsByDevice(relayGrantOf), nil
}

// RelayGrantOf answers what one sample device grants to relayed commands.
func (*estate) RelayGrantOf(_ context.Context, name string) (fleetui.RelayGrant, error) {
	return factOfDevice(name, relayGrantOf), nil
}

// Assignments answers the configuration group and template of every sample
// device.
func (*estate) Assignments(context.Context) (map[string]fleetui.Assignment, error) {
	return factsByDevice(assignmentOf), nil
}

// AssignmentOf answers the configuration group and template of one sample
// device.
func (*estate) AssignmentOf(_ context.Context, name string) (fleetui.Assignment, error) {
	return factOfDevice(name, assignmentOf), nil
}

// DeviceSeries answers the generated reduced history of one metric of one device.
func (source *estate) DeviceSeries(
	_ context.Context, device string, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int,
) (fleetui.Series, error) {
	return deviceSeries(source.snapshot(), device, metric, span, maxPoints)
}

// SetSeries answers the generated reduced history of one metric over a set of devices.
func (source *estate) SetSeries(
	_ context.Context, set fleetui.DeviceSet, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int,
) (fleetui.Series, error) {
	if set.Version == sampleBusyVersion && len(set.Labels) == 0 && len(set.LabelsAbsent) == 0 {
		source.mu.Lock()
		already := source.busyVersionDone
		if !already {
			source.busyVersionDone = true
		}
		source.mu.Unlock()
		if !already {
			return fleetui.Series{}, sampleHistoryBusyError()
		}
	}

	return setSeries(source.snapshot(), set, metric, span, maxPoints)
}

// HistoryUsage answers how much the sample history would hold.
func (source *estate) HistoryUsage(context.Context) (fleetui.HistoryUsage, error) {
	return historyUsage(source.snapshot()), nil
}

// Alarms answers one page of open alarms at cursor.
func (source *estate) Alarms(_ context.Context, cursor string) (fleetui.AlarmPage, error) {
	return alarmPageAt(source.snapshot(), cursor), nil
}

// AlarmHistory answers the alarms of one device over the last week.
func (source *estate) AlarmHistory(_ context.Context, device string) (fleetui.AlarmHistory, error) {
	row, err := findRow(device)
	if err != nil {
		return fleetui.AlarmHistory{}, err
	}

	return alarmHistoryAt(source.snapshot(), row.name), nil
}

// Tasks answers the tasks the sample hub keeps.
func (source *estate) Tasks(context.Context) (fleetui.TasksAnswer, error) {
	return tasksAt(source.snapshot()), nil
}

// Task answers one task with its per-device results.
func (source *estate) Task(_ context.Context, id, cursor string) (fleetui.TaskDetail, error) {
	return taskAt(source.snapshot(), id, cursor)
}

// CanCancelTask reports true in the sample build.
func (*estate) CanCancelTask(context.Context) (bool, error) {
	return true, nil
}

// CancelTask stops a running scripted or sample task and publishes EventTaskEnded.
func (source *estate) CancelTask(_ context.Context, id string) (fleetui.Task, error) {
	source.mu.Lock()
	defer source.mu.Unlock()

	now := source.clock()
	for i := range source.script.tasks {
		st := &source.script.tasks[i]
		if st.id != id {
			continue
		}
		if !st.state.Active() {
			return fleetui.Task{}, opererr.New("Task "+id+" is not active.", "Only an active task can be canceled.", "choose an active task")
		}
		st.state = fleetui.TaskStateCanceled
		st.ended = now
		detail := scriptedTask(st)
		source.feed.Publish(fleetui.Event{Kind: fleetui.EventTaskEnded, At: now, Devices: slices.Clone(detail.Task.Devices), Subject: id})
		return detail.Task, nil
	}

	snap := &snapshot{script: source.script.clone(), now: now}
	detail, err := taskAt(snap, id, "")
	if err != nil {
		return fleetui.Task{}, err
	}
	if !detail.Task.State.Active() {
		return fleetui.Task{}, opererr.New("Task "+id+" is not active.", "Only an active task can be canceled.", "choose an active task")
	}
	if source.script.canceledTasks == nil {
		source.script.canceledTasks = make(map[string]time.Time)
	}
	source.script.canceledTasks[id] = now
	detail.Task.State = fleetui.TaskStateCanceled
	detail.Task.CanCancel = false
	detail.Task.Ended = now
	source.feed.Publish(fleetui.Event{Kind: fleetui.EventTaskEnded, At: now, Devices: slices.Clone(detail.Task.Devices), Subject: id})
	return detail.Task, nil
}

// CanRetryTask reports true in the sample build.
func (*estate) CanRetryTask(context.Context) (bool, error) {
	return true, nil
}

// RetryTask starts a child task over the failed devices of id and publishes EventTaskCreated.
func (source *estate) RetryTask(_ context.Context, id string) (fleetui.TaskActionResult, error) {
	source.mu.Lock()
	defer source.mu.Unlock()

	now := source.clock()
	snap := &snapshot{script: source.script.clone(), now: now}
	detail, err := taskAt(snap, id, "")
	if err != nil {
		return fleetui.TaskActionResult{}, err
	}
	if detail.Task.State != fleetui.TaskStateFailed && detail.Task.State != fleetui.TaskStatePartlyFailed {
		return fleetui.TaskActionResult{}, opererr.New("Task "+id+" has not failed.", "Only a failed or partly failed task can be retried.", "choose a failed task")
	}

	var failed []string
	for i := range detail.Results {
		if detail.Results[i].State == fleetui.TaskStateFailed {
			failed = append(failed, detail.Results[i].Device)
		}
	}
	if len(failed) == 0 {
		failed = slices.Clone(detail.Task.Devices)
	}
	target := strings.Join(failed, ", ")
	created := source.script.appendTask(scriptTask{
		kind:    detail.Task.Kind,
		target:  target,
		devices: failed,
		retryOf: id,
		started: now,
		state:   fleetui.TaskStateRunning,
	})
	child := scriptedTask(created).Task
	source.feed.Publish(fleetui.Event{Kind: fleetui.EventTaskCreated, At: now, Devices: slices.Clone(failed), Subject: child.ID})
	return fleetui.TaskActionResult{Task: child}, nil
}

// DiagnosticTools answers the sample read-only diagnostic tools.
func (*estate) DiagnosticTools(context.Context) ([]fleetui.DiagnosticTool, error) {
	return sampleDiagnosticTools(), nil
}

// RunDiagnostic starts a demonstrative diagnostic task in the sample build.
func (source *estate) RunDiagnostic(_ context.Context, tool string, devices []string) (fleetui.Task, error) {
	selected, ok := sampleDiagnosticTool(tool)
	if !ok {
		return fleetui.Task{}, opererr.New("Unknown diagnostic tool "+tool+".",
			"No read-only diagnostic tool carries that identifier in the sample estate.",
			"choose a listed diagnostic tool")
	}
	if len(devices) == 0 {
		return fleetui.Task{}, opererr.New("Select at least one device.",
			"A diagnostic run needs at least one target device.",
			"tick one or more devices and run the diagnostic again")
	}
	if len(devices) > sampleDiagnosticLimit {
		return fleetui.Task{}, opererr.New("Cannot target more than 200 devices at once.",
			"Diagnostic runs target at most 200 devices per task.",
			"narrow the filter or selection before starting the diagnostic")
	}

	source.mu.Lock()
	defer source.mu.Unlock()

	now := source.clock()
	created := source.script.appendTask(scriptTask{
		kind:    kindDiagnostic,
		target:  selected.Command,
		devices: slices.Clone(devices),
		started: now,
		state:   fleetui.TaskStateRunning,
	})
	task := scriptedTask(created).Task
	source.feed.Publish(fleetui.Event{
		Kind:    fleetui.EventTaskCreated,
		At:      now,
		Devices: slices.Clone(devices),
		Subject: task.ID,
	})

	return task, nil
}

const sampleDiagnosticLimit = 200

// DeviceConfig answers the configuration the sample hub holds for a device.
func (*estate) DeviceConfig(_ context.Context, device string) (fleetui.DeviceConfig, error) {
	row, err := findRow(device)
	if err != nil {
		return fleetui.DeviceConfig{}, err
	}

	return deviceConfig(row), nil
}

// ConfigVersions answers the versions the sample hub has held for a device.
func (source *estate) ConfigVersions(_ context.Context, device string) (fleetui.ConfigVersions, error) {
	row, err := findRow(device)
	if err != nil {
		return fleetui.ConfigVersions{}, err
	}

	return configVersions(row, source.snapshot()), nil
}

// ConfigVersion answers one version of a device's configuration, with its
// masked text and its masked changes against the version before it.
func (source *estate) ConfigVersion(_ context.Context, device, version string) (fleetui.VersionDetail, error) {
	row, err := findRow(device)
	if err != nil {
		return fleetui.VersionDetail{}, err
	}

	return versionDetail(row, source.snapshot(), version)
}

// Divergence answers the masked changes of the diverged device's configuration.
func (source *estate) Divergence(_ context.Context, device string) (fleetui.Divergence, error) {
	row, err := findRow(device)
	if err != nil {
		return fleetui.Divergence{}, err
	}

	return divergenceOf(row, source.snapshot())
}

// Rollouts answers the rollouts.
func (source *estate) Rollouts(context.Context) ([]fleetui.Rollout, error) {
	return rolloutsAt(source.snapshot()), nil
}

// Rollout answers one rollout with its batches and devices.
func (source *estate) Rollout(_ context.Context, name string) (fleetui.RolloutDetail, error) {
	return rolloutAt(source.snapshot(), name)
}

// AuditEntries answers one page of the sample audit trail matching query.
func (source *estate) AuditEntries(_ context.Context, query fleetui.AuditQuery) (fleetui.AuditPage, error) {
	return auditPageAt(source.snapshot(), query), nil
}

// Templates answers the configuration templates.
func (source *estate) Templates(context.Context) ([]fleetui.Template, error) {
	return templatesAt(source.snapshot()), nil
}

// AccessProfiles answers the access table.
func (*estate) AccessProfiles(context.Context) ([]fleetui.AccessProfile, error) {
	return accessProfiles(), nil
}

// Settings answers the fleet settings of the sample hub.
func (*estate) Settings(context.Context) (fleetui.Settings, error) {
	return settings(), nil
}

// DeviceSystem answers the hardware, the resources and the clock of a device.
func (source *estate) DeviceSystem(_ context.Context, device string) (fleetui.DeviceSystem, error) {
	snap := source.snapshot()

	row, err := reach(snap, device)
	if err != nil {
		return fleetui.DeviceSystem{}, err
	}

	return systemAt(row, snap), nil
}

// DeviceInterfaces answers the interfaces of a device.
func (source *estate) DeviceInterfaces(_ context.Context, device string) ([]fleetui.Interface, error) {
	snap := source.snapshot()

	row, err := reach(snap, device)
	if err != nil {
		return nil, err
	}

	return interfacesAt(row, snap), nil
}

// DevicePeers answers the BGP peers of a device.
func (source *estate) DevicePeers(_ context.Context, device string) ([]fleetui.Peer, error) {
	snap := source.snapshot()

	row, err := reach(snap, device)
	if err != nil {
		return nil, err
	}

	return peersAt(row, snap), nil
}

// DeviceFamilies answers the BGP summary of a device. The device that runs
// the oldest release does not answer it.
func (source *estate) DeviceFamilies(_ context.Context, device string) ([]fleetui.FamilySummary, error) {
	snap := source.snapshot()

	row, err := reach(snap, device)
	if err != nil {
		return nil, err
	}
	if row.release == releaseOldest {
		return nil, viewUnsupported(row)
	}

	return familiesAt(row), nil
}

// DeviceAdjacencies answers the adjacencies of the other routing protocols a
// device runs. A device that runs none answers an empty list.
func (source *estate) DeviceAdjacencies(
	_ context.Context, device string,
) ([]fleetui.ProtocolAdjacencies, error) {
	snap := source.snapshot()

	row, err := reach(snap, device)
	if err != nil {
		return nil, err
	}

	return adjacenciesAt(row, snap), nil
}

// DeviceLogs answers the recent log lines of a device.
func (source *estate) DeviceLogs(_ context.Context, device string) ([]fleetui.LogLine, error) {
	snap := source.snapshot()

	row, err := reach(snap, device)
	if err != nil {
		return nil, err
	}

	return logsAt(row, snap), nil
}

// Console answers one of the commands the sample console knows, the same to
// every account.
func (source *estate) Console(_ context.Context, device, command string) (fleetui.ConsoleAnswer, error) {
	snap := source.snapshot()

	row, err := reach(snap, device)
	if err != nil {
		return fleetui.ConsoleAnswer{}, err
	}

	return consoleAnswer(row, snap, command)
}

// Subscribe opens a subscription to the scripted events, and starts the
// script timer when it is the first.
func (source *estate) Subscribe(ctx context.Context) (*fleetui.Subscription, error) {
	source.mu.Lock()
	refused := source.script.streamsBlocked > 0
	source.mu.Unlock()
	if refused {
		return nil, opererr.Wrap(fleetui.ErrStreamsFull, "Live updates are not available for this page.",
			"The sample script is holding new live streams until the next step restores them.",
			"step the sample script again, then reload")
	}

	source.startScript()

	account := ""
	if viewer, err := fleetui.ViewerOf(ctx); err == nil {
		account = viewer.Identity().Username
	}
	return source.feed.SubscribeForAccount(account)
}
