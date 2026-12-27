// Design: docs/architecture/fleet-interface.md -- the data source seam of the fleet interface
// Detail: source_devices.go -- the estate, the device facts, the views and the label edits
// Detail: source_history.go -- the sample history questions
// Detail: source_activity.go -- the alarm and task questions
// Detail: source_config.go -- the configuration, rollout, audit and administration questions
// Detail: source_views.go -- the questions only a device can answer, and the console
// Detail: source_events.go -- the live event subscription
// Detail: source_errors.go -- the failures a source reports, and how a page reads them
// Related: register.go -- the routes that mount only while a source is registered
//
// The fleet pages never read an estate themselves. They ask one source, a
// Parts value, and a build links exactly one: the sample estate under the
// ze_fleet_ui_sample tag today, the source built over the command dispatcher
// later. The pages and their markup stay the same when the source changes.
//
// A source answers facts. Everything a page derives from them (the display
// state, the tree, a filtered and sorted page of a table, the counts on a
// card, a series reduced to the width of a chart) is computed in this package
// by pure functions, so the real source only has to supply facts.

package fleetui

import (
	"errors"
	"sync"
)

// Parts is the data source of the fleet pages: a set with one member per part
// interface, one part per back end of the hub. A question asked of the set is
// answered by the member that declares it. Each method names the pages that ask
// it and the fleet spec expected to answer it for real.
//
// Whoever builds a set MUST fill every member, and MUST NOT change the set once
// it is registered or served, because requests read it without a lock. A nil
// member is a part the source lacks: asking it a question panics, and no page
// checks for one.
//
// Two optional interfaces are looked for, each on one member: Stepper on
// EventPart, and SampleSource on EstatePart.
//
// The implementation of a part MUST be safe for concurrent use: every request
// calls it from its own goroutine. Every answer MUST be the caller's own copy,
// holding no slice or map the source still writes to. Every slice or map answer is
// bounded by the constant its method names, and a source MUST NOT answer more.
//
// No method takes the name of an account. Where an answer belongs to one, it
// is the account of the request's viewer. No ctx carries the viewer yet, and
// the sample source, the only one there is, answers every account the same.
//
// When a source cannot answer, it MUST return an operator error
// (internal/core/opererr) wrapping one of the errors of source_errors.go where
// one fits, and MUST NOT return an empty answer in its place, because the page
// shows the error text to the operator as it is.
type Parts struct {
	EstatePart
	ViewsPart
	LabelEditPart
	InventoryHealthPart
	LatestSamplePart
	RelayGrantPart
	AssignmentPart
	HistoryPart
	ActivityPart
	DeviceConfigPart
	ConfigHistoryPart
	DivergencePart
	RolloutPart
	TemplatePart
	AccessPart
	SettingsPart
	DeviceViewPart
	EventPart
}

// The three ways a registration is refused. Each is a defect of the package
// that registers, never an operating condition.
var (
	errSourceAbsent     = errors.New("the data source is nil")
	errEstateAbsent     = errors.New("the data source has no estate part, which every fleet page reads")
	errSourceRegistered = errors.New("a data source is already registered, and one build links one source")
)

// sourceSlot holds the one data source of a build. The zero value is an empty
// slot, ready for use. Safe for concurrent use.
type sourceSlot struct {
	mu     sync.RWMutex
	source *Parts
}

// register stores the source. It refuses a nil source, a source with no estate
// part and a second source, and leaves the slot as it was when it refuses.
func (slot *sourceSlot) register(source *Parts) error {
	if source == nil {
		return errSourceAbsent
	}
	if source.EstatePart == nil {
		return errEstateAbsent
	}

	slot.mu.Lock()
	defer slot.mu.Unlock()

	if slot.source != nil {
		return errSourceRegistered
	}
	slot.source = source

	return nil
}

// registered answers the source and true, or false when the slot is empty.
// False is what keeps the fleet routes unmounted: see sourceRegistered.
func (slot *sourceSlot) registered() (*Parts, bool) {
	slot.mu.RLock()
	defer slot.mu.RUnlock()

	if slot.source == nil {
		return nil, false
	}

	return slot.source, true
}

// buildSource is the slot of this build. A source package fills it from its
// init(), and nothing empties it.
var buildSource sourceSlot

// MustRegisterSource makes source the data source of this build. Call it from
// init() in the source package's register.go.
//
// It panics on a nil source, on a source with no estate part and on a second
// registration. Each is a defect of the build's composition, found at process
// start, never a state a request can reach.
func MustRegisterSource(source *Parts) {
	if err := buildSource.register(source); err != nil {
		panic("BUG: fleetui.MustRegisterSource: " + err.Error())
	}
}
