// Design: docs/architecture/fleet-interface.md -- what the devices table and the tree register
// Related: filter.go -- the filter grammar these fields join
// Related: table.go -- the column set these columns join
// Related: tree.go -- the tree levels these levels join
// Related: table_part.go -- the parts these registrations name, and the refusal of one that gave no answer
//
// The devices table registers its filter fields, its filter flags and its
// sortable columns here, and the tree registers the levels that read a field
// of the device. A later feature that adds a field, a column or a level
// registers it from its own register file. Each field, flag, column and level
// names the part of the data source it reads, and one that names none panics.

package fleetui

import (
	"cmp"
	"strings"
)

// devicesSubject names the rows of the devices table in a refusal.
const devicesSubject = "devices"

// The names of the device fields, as a filter term, a sort parameter and a
// tree view spell them.
const (
	fieldName     = "name"
	fieldState    = "state"
	fieldVersion  = "version"
	fieldConfig   = "config"
	fieldGroup    = "group"
	fieldCPU      = "cpu"
	fieldMemory   = "memory"
	fieldUptime   = "uptime"
	fieldLastSeen = "last-seen"
	fieldModel    = "model"
	fieldAlarms   = "alarms"
	fieldHealth   = "health"
)

// healthFilterValues lists the closed set of last-reported health filter values.
var healthFilterValues = []string{enumKeyHealthy, enumKeyDegraded, enumKeyDown, enumKeyUnknown}

// The names of the device flags a has: term takes.
const (
	flagAlarm = "alarm"
	flagTask  = "task"
)

// The filter grammar and the sortable columns of the devices table. init()
// fills both, and nothing removes from either.
var (
	deviceFilters = NewFilterSchema[DeviceView](devicesSubject, (*DeviceView).contains, (*DeviceView).Label).namingParts()
	deviceColumns = NewColumnSet[DeviceView](devicesSubject).namingParts()
)

// The parts of the data source a device view holds facts of, as a field, a flag,
// a column or a tree level names the one it reads.
var (
	// deviceFromEstate is the part the devices come from. The display state is
	// read as one of its facts: while nobody can read the health, the state is
	// Unknown, and a filter, a sort and a tree level then agree with the rows
	// shown.
	deviceFromEstate = &rowPart[DeviceView]{facts: "the devices"}

	deviceFromInventory = &rowPart[DeviceView]{
		facts: joinedInventory.facts,
		// Every field of an inventory no part answered holds the state of the part.
		state:         func(view *DeviceView) Fact[struct{}] { return partState(view.Device.Inventory.SoftwareVersion) },
		snapshotState: func(snapshot *Snapshot) Fact[struct{}] { return snapshot.InventoryHealth },
	}
	deviceFromSamples = &rowPart[DeviceView]{
		facts: joinedSamples.facts,
		// Every figure of a sample no part answered holds the state of the part.
		state:         func(view *DeviceView) Fact[struct{}] { return partState(view.Device.Latest.StartedAt) },
		snapshotState: func(snapshot *Snapshot) Fact[struct{}] { return snapshot.LatestSample },
	}
	deviceFromAssignments = &rowPart[DeviceView]{
		facts:         joinedAssignments.facts,
		state:         func(view *DeviceView) Fact[struct{}] { return partState(view.Device.Group) },
		snapshotState: func(snapshot *Snapshot) Fact[struct{}] { return snapshot.Assignment },
	}

	// One part answers the alarms and the tasks, each at a question of its own,
	// so either can fail alone.
	deviceFromAlarms = &rowPart[DeviceView]{
		facts:         activityFacts,
		state:         func(view *DeviceView) Fact[struct{}] { return partState(view.AlarmsOpen) },
		snapshotState: func(snapshot *Snapshot) Fact[struct{}] { return partState(snapshot.Alarms) },
	}
	deviceFromTasks = &rowPart[DeviceView]{
		facts:         activityFacts,
		state:         func(view *DeviceView) Fact[struct{}] { return partState(view.TasksActive) },
		snapshotState: func(snapshot *Snapshot) Fact[struct{}] { return partState(snapshot.Tasks) },
	}
)

// activityFacts is what the activity part answers, in the words of a refusal.
const activityFacts = "the alarms and tasks"

// DeviceFilters answers the filter grammar of the devices table.
func DeviceFilters() *FilterSchema[DeviceView] {
	return deviceFilters
}

// DeviceColumns answers the sortable columns of the devices table. The first
// is the device's name, the table's default sort.
func DeviceColumns() *ColumnSet[DeviceView] {
	return deviceColumns
}

func init() {
	registerDeviceFields()
	registerDeviceColumns()
	registerDeviceLevels()
}

// registerDeviceFields registers the fields and the flags a devices filter
// may name.
func registerDeviceFields() {
	deviceFilters.MustRegisterField(TextField(fieldName, nil, deviceName).reading(deviceFromEstate))
	deviceFilters.MustRegisterField(TextField(fieldState, displayStateKeys[1:], deviceStateKey).reading(deviceFromEstate))
	deviceFilters.MustRegisterField(TextField(fieldVersion, nil, deviceVersion).reading(deviceFromInventory))
	deviceFilters.MustRegisterField(TextField(fieldConfig, configStateKeys[1:], func(view *DeviceView) string {
		return view.Device.Config.State.Key()
	}).reading(deviceFromEstate))
	deviceFilters.MustRegisterField(TextField(fieldGroup, nil, func(view *DeviceView) string {
		group, _ := view.Device.Group.Value()

		return group
	}).reading(deviceFromAssignments))
	deviceFilters.MustRegisterField(NumberField(fieldCPU, deviceCPU).reading(deviceFromSamples))
	deviceFilters.MustRegisterField(NumberField(fieldMemory, deviceMemory).reading(deviceFromSamples))
	deviceFilters.MustRegisterField(DurationField(fieldUptime, func(view *DeviceView) (float64, bool) {
		return view.Uptime.Seconds(), view.UptimeKnown
	}).reading(deviceFromSamples))
	deviceFilters.MustRegisterField(DurationField(fieldLastSeen, func(view *DeviceView) (float64, bool) {
		return view.SeenAgo.Seconds(), view.SeenKnown
	}).reading(deviceFromEstate))
	deviceFilters.MustRegisterField(TextField(fieldModel, nil, func(view *DeviceView) string {
		model, _ := view.Device.Inventory.Model.Value()

		return model
	}).reading(deviceFromInventory))
	deviceFilters.MustRegisterField(TextField(fieldHealth, healthFilterValues, deviceHealthKey).reading(deviceFromInventory))

	deviceFilters.mustRegisterFlagReading(flagAlarm, deviceFromAlarms, func(view *DeviceView) bool { return view.alarms() > 0 })
	deviceFilters.mustRegisterFlagReading(flagTask, deviceFromTasks, (*DeviceView).busy)
}

// registerDeviceColumns registers the columns the devices table sorts by.
// The name comes first, so it is the default sort.
func registerDeviceColumns() {
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldName, part: deviceFromEstate, Compare: func(a, b *DeviceView) int {
		return strings.Compare(deviceName(a), deviceName(b))
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldState, part: deviceFromEstate, Compare: func(a, b *DeviceView) int {
		return cmp.Compare(a.State.Severity(), b.State.Severity())
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldVersion, part: deviceFromInventory, Compare: func(a, b *DeviceView) int {
		return compareVersions(deviceVersion(a), deviceVersion(b))
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldConfig, part: deviceFromEstate, Compare: func(a, b *DeviceView) int {
		return cmp.Compare(a.Device.Config.State, b.Device.Config.State)
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldUptime, part: deviceFromSamples, Compare: func(a, b *DeviceView) int {
		return compareReported(a.Uptime, a.UptimeKnown, b.Uptime, b.UptimeKnown)
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldLastSeen, part: deviceFromEstate, Compare: func(a, b *DeviceView) int {
		return compareReported(a.SeenAgo, a.SeenKnown, b.SeenAgo, b.SeenKnown)
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldCPU, part: deviceFromSamples, Compare: func(a, b *DeviceView) int {
		return compareSampled(a, b, deviceCPU)
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldMemory, part: deviceFromSamples, Compare: func(a, b *DeviceView) int {
		return compareSampled(a, b, deviceMemory)
	}})
	deviceColumns.MustRegister(Column[DeviceView]{Key: fieldAlarms, part: deviceFromAlarms, Compare: func(a, b *DeviceView) int {
		return cmp.Compare(a.alarms(), b.alarms())
	}})
}

// registerDeviceLevels registers the tree levels that read a field of the
// device: its software version, its display state and its configuration
// group.
func registerDeviceLevels() {
	MustRegisterTreeLevel(TreeLevel{
		Key: fieldVersion,
		Value: func(view *DeviceView) (string, bool) {
			version := deviceVersion(view)
			return version, version != ""
		},
		part: deviceFromInventory,
		// The newest version comes first.
		Compare: func(a, b string) int { return compareVersions(b, a) },
	})
	MustRegisterTreeLevel(TreeLevel{
		Key:   fieldState,
		Value: func(view *DeviceView) (string, bool) { return deviceStateKey(view), true },
		part:  deviceFromEstate,
		// The worst state comes first.
		Compare: func(a, b string) int { return cmp.Compare(stateKeySeverity(b), stateKeySeverity(a)) },
		Title:   stateKeyWord,
	})
	MustRegisterTreeLevel(TreeLevel{
		Key: fieldGroup,
		// While the part answers, a device whose group nobody reported stands among
		// those in no group.
		Value: func(view *DeviceView) (string, bool) { return view.Device.Group.Value() },
		part:  deviceFromAssignments,
	})
}

// deviceName answers the device's name.
func deviceName(view *DeviceView) string {
	return view.Device.Name
}

// deviceStateKey answers the key of the device's display state.
func deviceStateKey(view *DeviceView) string {
	return view.State.Key()
}

// deviceHealthKey answers the key of the device's overall last-reported
// health, or "unknown" when unreported or carrying an unrecognized component state.
func deviceHealthKey(view *DeviceView) string {
	health := DeviceLastHealth(&view.Device)
	if health == HealthStateUnspecified {
		return enumKeyUnknown
	}

	return health.Key()
}

// deviceVersion answers the software version the device reported, for a filter,
// a sort, a tree level and a count, which hold no state. It is empty until the
// device reports its version, and while the inventory-health part gives no
// answer: a filter and a sort are then refused before they read it, and a tree
// level has one node that holds the state of the part. A place that
// shows the version reads the fact itself.
func deviceVersion(view *DeviceView) string {
	version, _ := view.Device.Inventory.SoftwareVersion.Value()

	return version
}

// deviceCPU answers the processor use of the device's last sample, or false
// when the sample does not carry it or the device is offline (useNow).
func deviceCPU(view *DeviceView) (float64, bool) {
	return view.useNow(view.Device.Latest.CPUPercent).Value()
}

// deviceMemory answers the memory use of the device's last sample, or false
// when the sample does not carry it or the device is offline (useNow).
func deviceMemory(view *DeviceView) (float64, bool) {
	return view.useNow(view.Device.Latest.MemoryPercent).Value()
}

// stateKeySeverity answers the severity of the display state a key names.
// The state level only ever holds keys of display states, and a key that
// names none ranks lowest.
func stateKeySeverity(key string) int {
	state, _ := ParseDisplayState(key)
	return state.Severity()
}

// stateKeyWord answers the word of the display state a key names.
func stateKeyWord(key string) string {
	state, _ := ParseDisplayState(key)
	return state.String()
}

// compareReported orders two values that may be unknown. An unknown value
// sorts before every known one, and two unknown values are equal.
func compareReported[N cmp.Ordered](a N, aKnown bool, b N, bKnown bool) int {
	switch {
	case aKnown && bKnown:
		return cmp.Compare(a, b)
	case aKnown:
		return 1
	case bKnown:
		return -1
	}

	return 0
}

// compareSampled orders two devices by one figure of their last sample.
func compareSampled(a, b *DeviceView, figure func(view *DeviceView) (float64, bool)) int {
	valueA, knownA := figure(a)
	valueB, knownB := figure(b)

	return compareReported(valueA, knownA, valueB, knownB)
}
