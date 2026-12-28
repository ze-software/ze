// Design: docs/architecture/fleet-interface.md -- one registration per part of the fleet data source
// Overview: source.go -- the set of parts the slots fill
// Related: register.go -- the routes that mount only while the estate part is registered
// Related: registry.go -- the panic of a registration no build may make
//
// Each part of the data source has one slot, a member of buildParts.set, and
// one registration, MustRegister followed by the name of the part's interface.
// The package that owns a back end registers its part alone, so no package
// knows which other parts a build links.

package fleetui

import (
	"reflect"
	"sync"
)

// partSlots holds the parts a build registers: each member of set is the slot
// of one part, empty while it is nil. The zero value is ready for use. Safe
// for concurrent use through registered and mustRegisterPart.
type partSlots struct {
	mu  sync.Mutex
	set Parts
}

// buildParts holds the slots of this build. The init() of each back end's
// package fills its own, and nothing empties one.
var buildParts partSlots

// registered answers the registered parts as one set, a copy no later
// registration changes, and true. It answers false while the estate part is
// not registered, whatever other part is: every fleet page reads the estate,
// so that is what keeps the fleet routes unmounted (sourceRegistered).
func (slots *partSlots) registered() (*Parts, bool) {
	slots.mu.Lock()
	defer slots.mu.Unlock()

	if slots.set.EstatePart == nil {
		return nil, false
	}
	set := slots.set

	return &set, true
}

// mustRegisterPart puts part into slot, which MUST be a member of
// buildParts.set. It panics with the name of the part on a nil part and on a
// filled slot, and leaves the slot as it was. Each is a defect of the build's
// composition, found at process start, never a state a request can reach.
func mustRegisterPart[T any](slot *T, part T) {
	const what, subject = "the part", "the data source"
	name := reflect.TypeFor[T]().Name()

	if any(part) == nil {
		registrationBug(what, name, subject, "is nil")
	}

	buildParts.mu.Lock()
	defer buildParts.mu.Unlock()

	if any(*slot) != nil {
		registrationBug(what, name, subject, bugTwice)
	}
	*slot = part
}

// The registrations, one per part, in the order of Parts. Each MUST be called
// from init(), in the register.go of the package that answers the part, and
// panics on a nil part and on a second registration of its part.

// MustRegisterEstatePart registers the part the fleet routes mount with.
func MustRegisterEstatePart(part EstatePart) {
	mustRegisterPart(&buildParts.set.EstatePart, part)
}

// MustRegisterViewsPart registers the tree views and the saved filters.
func MustRegisterViewsPart(part ViewsPart) {
	mustRegisterPart(&buildParts.set.ViewsPart, part)
}

// MustRegisterLabelEditPart registers the label edits.
func MustRegisterLabelEditPart(part LabelEditPart) {
	mustRegisterPart(&buildParts.set.LabelEditPart, part)
}

// MustRegisterInventoryHealthPart registers the inventory and the health of
// the devices.
func MustRegisterInventoryHealthPart(part InventoryHealthPart) {
	mustRegisterPart(&buildParts.set.InventoryHealthPart, part)
}

// MustRegisterLatestSamplePart registers the last sample of the devices.
func MustRegisterLatestSamplePart(part LatestSamplePart) {
	mustRegisterPart(&buildParts.set.LatestSamplePart, part)
}

// MustRegisterRelayGrantPart registers the relay grants of the devices.
func MustRegisterRelayGrantPart(part RelayGrantPart) {
	mustRegisterPart(&buildParts.set.RelayGrantPart, part)
}

// MustRegisterAssignmentPart registers the group and the template of the
// devices.
func MustRegisterAssignmentPart(part AssignmentPart) {
	mustRegisterPart(&buildParts.set.AssignmentPart, part)
}

// MustRegisterHistoryPart registers the sample history.
func MustRegisterHistoryPart(part HistoryPart) {
	mustRegisterPart(&buildParts.set.HistoryPart, part)
}

// MustRegisterActivityPart registers the alarms and the tasks.
func MustRegisterActivityPart(part ActivityPart) {
	mustRegisterPart(&buildParts.set.ActivityPart, part)
}

// MustRegisterDeviceConfigPart registers the configuration the hub holds for
// each device.
func MustRegisterDeviceConfigPart(part DeviceConfigPart) {
	mustRegisterPart(&buildParts.set.DeviceConfigPart, part)
}

// MustRegisterConfigHistoryPart registers the configurations the hub recorded
// and the audit trail.
func MustRegisterConfigHistoryPart(part ConfigHistoryPart) {
	mustRegisterPart(&buildParts.set.ConfigHistoryPart, part)
}

// MustRegisterDivergencePart registers both sides of a diverged configuration.
func MustRegisterDivergencePart(part DivergencePart) {
	mustRegisterPart(&buildParts.set.DivergencePart, part)
}

// MustRegisterRolloutPart registers the staged rollouts.
func MustRegisterRolloutPart(part RolloutPart) {
	mustRegisterPart(&buildParts.set.RolloutPart, part)
}

// MustRegisterTemplatePart registers the configuration templates.
func MustRegisterTemplatePart(part TemplatePart) {
	mustRegisterPart(&buildParts.set.TemplatePart, part)
}

// MustRegisterAccessPart registers the access table.
func MustRegisterAccessPart(part AccessPart) {
	mustRegisterPart(&buildParts.set.AccessPart, part)
}

// MustRegisterSettingsPart registers the fleet settings.
func MustRegisterSettingsPart(part SettingsPart) {
	mustRegisterPart(&buildParts.set.SettingsPart, part)
}

// MustRegisterDeviceViewPart registers what only a device answers, and the
// console.
func MustRegisterDeviceViewPart(part DeviceViewPart) {
	mustRegisterPart(&buildParts.set.DeviceViewPart, part)
}

// MustRegisterEventPart registers the live event subscription.
func MustRegisterEventPart(part EventPart) {
	mustRegisterPart(&buildParts.set.EventPart, part)
}
