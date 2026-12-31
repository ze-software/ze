// Design: docs/architecture/fleet-interface.md -- the device view the pages work on
// Related: source_devices.go -- the facts a view is derived from
// Related: state.go -- DeviceDisplayState
// Related: filter.go, tree.go, table.go, summary.go -- the functions that work on views
//
// A source answers facts in three lists: devices, open alarms and tasks. A
// page needs them joined: the state of each device, how many alarms it has
// open, whether a task targets it, how long it has been up or away. The join
// is made once per request, here, and every tree, table and card of the
// request then reads the same views. That is what keeps a device in the same
// state everywhere on a page, and a count on a card equal to the rows behind
// it.

package fleetui

import (
	"strings"
	"time"
)

// DeviceView is one device with everything derived from its facts at one
// moment. DeriveDevices builds it.
//
// A DeviceView is larger than a function should take by value: pass a
// pointer.
type DeviceView struct {
	Device Device
	// State is the display state, the same wherever the device is shown.
	State DisplayState
	// AlarmsOpen counts the shown open alarms about the device, or holds the state
	// of the part that did not answer them.
	AlarmsOpen           Fact[int]
	AlarmsDegraded       bool
	AlarmsDegradedReason string
	// TasksActive counts the pending and running tasks that target the
	// device, or holds the state of the part that did not answer them.
	TasksActive Fact[int]
	// UptimeKnown reports whether the device is connected and a sample of its
	// present connection says when its host started. Uptime means nothing while it
	// is false.
	UptimeKnown bool
	Uptime      time.Duration
	// SeenKnown reports whether the hub holds when it saw the device. SeenAgo
	// means nothing while it is false. The hub never saw the device then, unless
	// Device.RecordUnreadable says that it cannot tell.
	SeenKnown bool
	// SeenAgo is how long ago the device was last seen: zero for a connected
	// device.
	SeenAgo time.Duration
}

// DeriveDevices joins the three lists a source answers into one view per
// device, in the order of devices, as of now. Missing alarms or tasks give each
// view their state in place of a count.
func DeriveDevices(devices []Device, alarms Fact[[]Alarm], tasks Fact[[]Task], now time.Time) []DeviceView {
	open, _ := alarms.Value()
	alarmsOpen := make(map[string]int, len(open))
	for index := range open {
		if open[index].Hidden() {
			continue
		}
		alarmsOpen[open[index].Device]++
	}

	kept, _ := tasks.Value()
	tasksActive := make(map[string]int)
	for index := range kept {
		task := &kept[index]
		if !task.State.Active() {
			continue
		}
		for _, name := range task.Devices {
			tasksActive[name]++
		}
	}

	views := make([]DeviceView, len(devices))
	for index := range devices {
		device := &devices[index]
		view := &views[index]

		view.Device = *device
		view.State = DeviceDisplayState(device)
		view.AlarmsOpen = factOf(alarms, func([]Alarm) int { return alarmsOpen[device.Name] })
		view.TasksActive = factOf(tasks, func([]Task) int { return tasksActive[device.Name] })
		view.Uptime, view.UptimeKnown = deviceUptime(device, now)
		view.SeenAgo, view.SeenKnown = deviceSeenAgo(device, now)
	}

	return views
}

// alarms answers the count of open alarms known of the device: 0 while the
// alarms are missing. It is for an alarm badge, whose absence claims nothing,
// and for the filter flag and the sort, which are refused while the part gives no
// answer (deviceFromAlarms). A place that draws the count asks AlarmsOpen itself.
func (view *DeviceView) alarms() int {
	count, _ := view.AlarmsOpen.Value()

	return count
}

// busy reports whether a task is known to target the device: false while the
// tasks are missing. It is for a spinner, whose absence claims nothing, and for
// the filter flag, which is refused while the part gives no answer
// (deviceFromTasks).
func (view *DeviceView) busy() bool {
	count, _ := view.TasksActive.Value()

	return count > 0
}

// deviceUptime answers how long the host of the device has run, or false when
// the device is offline or no sample of its present connection says when it
// started (startedAt).
func deviceUptime(device *Device, now time.Time) (time.Duration, bool) {
	if !device.Connection.Connected {
		return 0, false
	}
	startedAt, given := device.startedAt().Value()
	if !given {
		return 0, false
	}

	return now.Sub(startedAt), true
}

// startedAt answers when the host of a connected device started. A sample from
// before the present connection does not tell: the device may have rebooted since,
// so the start time is not reported until the next sample. device MUST be
// connected, because Connection.Since means nothing otherwise.
func (device *Device) startedAt() Fact[time.Time] {
	latest := &device.Latest
	if _, given := latest.StartedAt.Value(); !given {
		return latest.StartedAt
	}
	// refuse-by-default: guards deviceUptime -- the zero Fact is "not reported", which every page writes in words
	if latest.At.Before(device.Connection.Since) {
		return Fact[time.Time]{}
	}

	return latest.StartedAt
}

// uptimeShown answers what a place draws for the uptime: the text write makes
// of it, or the state of the start time that no sample of the present connection
// carries. A device that is offline has no uptime, whatever its last sample said.
func (view *DeviceView) uptimeShown(write func(time.Duration) string) Shown {
	if !view.Device.Connection.Connected {
		return Own("")
	}

	return view.Device.startedAt().Shown(func(time.Time) string { return write(view.Uptime) })
}

// useNow answers figure, a percentage of the last sample of the device, for a
// place that reads it as the use of the device now: a cell, a filter or a sort of
// the devices table. An offline device has no use now, as it has no uptime, so a
// kept figure is no value. A missing figure keeps its state.
func (view *DeviceView) useNow(figure Fact[float64]) Fact[float64] {
	if view.Device.Connection.Connected {
		return figure
	}
	if _, given := figure.Value(); !given {
		return figure
	}

	return None[float64]()
}

// relayRefused reports whether the device said that it grants no profile, so it
// refuses every relayed command. It is false for a grant nobody reported.
func (connection *Connection) relayRefused() bool {
	return connection.RelayProfile.none()
}

// relayProfileUnnamed is what a place draws for a grant that names no profile.
// An empty text would read as a device that grants none.
const relayProfileUnnamed = "granted, with no profile name reported"

// relayProfileShown answers what a place draws for the profile the device grants
// to relayed commands: the profile, refused for a device that grants none, or
// the state of a grant that did not arrive. refused is the place's own words.
func (connection *Connection) relayProfileShown(refused string) Shown {
	if connection.relayRefused() {
		return Own(refused)
	}

	return connection.RelayProfile.Shown(func(profile string) string {
		if profile == "" {
			return relayProfileUnnamed
		}

		return profile
	})
}

// deviceSeenAgo answers how long ago the device was last seen, which is zero
// for a connected device, or false when the hub never saw it.
func deviceSeenAgo(device *Device, now time.Time) (time.Duration, bool) {
	if device.Connection.Connected {
		return 0, true
	}
	if !device.Connection.EverConnected {
		return 0, false
	}

	return now.Sub(device.Connection.LastSeen), true
}

// What a place says of a fact the hub's record of a device would hold, while
// the hub cannot read that record: the short form for a row or a cell, and the
// sentence for a banner, which names the command that says what is wrong.
const (
	wordRecordUnreadable     = "Record unreadable"
	sentenceRecordUnreadable = "The hub cannot read its record of this device, so it cannot say when it last saw it. " +
		"The command ze show doctor on the hub names the record."
)

// recorded answers what a row draws for a fact out of the hub's record: text
// when the hub holds one, never when it knows that there is none, and that the
// record cannot be read when it knows nothing.
func (view *DeviceView) recorded(text, never string) string {
	if text != "" {
		return text
	}
	if view.Device.RecordUnreadable {
		return wordRecordUnreadable
	}

	return never
}

// neverSeen answers what a banner says of a device the hub holds no connection
// of: never, or that the record of the device cannot be read.
func (view *DeviceView) neverSeen(never string) string {
	if view.Device.RecordUnreadable {
		return sentenceRecordUnreadable
	}

	return never
}

// configStatus answers how the configuration state of the device is drawn. The
// hub answers "never fetched" for a device whose record it cannot read, because
// it holds no fetch of it, and that is then not known.
func (view *DeviceView) configStatus() Status {
	if view.fetchUntold() {
		return Status{Tone: ToneNeutral, Word: wordRecordUnreadable}
	}

	return ConfigStatus(view.Device.Config.State)
}

// fetchUntold reports whether nobody can say that the device ever fetched its
// configuration: the hub holds no fetch, and cannot read its record.
func (view *DeviceView) fetchUntold() bool {
	return view.Device.RecordUnreadable && view.Device.Config.State == ConfigStateNeverFetched
}

// Label answers the value of the device's label key, or false when the device
// does not carry it.
func (view *DeviceView) Label(key string) (string, bool) {
	for _, label := range view.Device.Labels {
		if label.Key == key {
			return label.Value, true
		}
	}

	return "", false
}

// contains reports whether the device's name or any of its label values
// holds needle, which MUST be lower case. It is the test of a bare filter
// word and of the tree filter.
func (view *DeviceView) contains(needle string) bool {
	if strings.Contains(strings.ToLower(view.Device.Name), needle) {
		return true
	}
	for _, label := range view.Device.Labels {
		if strings.Contains(strings.ToLower(label.Value), needle) {
			return true
		}
	}

	return false
}

// FindDevice answers the view of the device named name, or
// DeviceUnknownError.
func FindDevice(views []DeviceView, name string) (*DeviceView, error) {
	for index := range views {
		if views[index].Device.Name == name {
			return &views[index], nil
		}
	}

	return nil, DeviceUnknownError(name)
}

// ScopeAlarms answers the alarms about the devices of views, in their order.
// A group page and a device page show these, never the estate's.
func ScopeAlarms(alarms []Alarm, views []DeviceView) []Alarm {
	names := viewNames(views)

	scoped := make([]Alarm, 0, len(alarms))
	for index := range alarms {
		if _, held := names[alarms[index].Device]; held {
			scoped = append(scoped, alarms[index])
		}
	}

	return scoped
}

// ScopeTasks answers the tasks that target at least one device of views, in
// their order.
func ScopeTasks(tasks []Task, views []DeviceView) []Task {
	names := viewNames(views)

	scoped := make([]Task, 0, len(tasks))
	for index := range tasks {
		if targetsAny(&tasks[index], names) {
			scoped = append(scoped, tasks[index])
		}
	}

	return scoped
}

// viewNames answers the set of the device names of views.
func viewNames(views []DeviceView) map[string]struct{} {
	names := make(map[string]struct{}, len(views))
	for index := range views {
		names[views[index].Device.Name] = struct{}{}
	}

	return names
}

// targetsAny reports whether task targets a device of names.
func targetsAny(task *Task, names map[string]struct{}) bool {
	for _, name := range task.Devices {
		if _, held := names[name]; held {
			return true
		}
	}

	return false
}
