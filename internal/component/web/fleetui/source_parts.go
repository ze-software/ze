// Design: docs/architecture/fleet-interface.md -- one registration per part of the fleet data source, and the join of the device facts
// Overview: source.go -- the set of parts the slots fill
// Related: source_devices.go -- the estate part and the four device-fact parts the join asks
// Related: source_views.go -- the device view part, whose system the join completes
// Related: register.go -- the routes that mount only while the estate part is registered
// Related: registry.go -- the panic of a registration no build may make
// Related: register_doctor_codes.go -- the event code of a device-fact part that failed
//
// Each part of the data source has one slot, a member of buildParts.set, and
// one registration, MustRegister followed by the name of the part's interface.
// The package that owns a back end registers its part alone, so no package
// knows which other parts a build links. The set joins their answers about one
// device, by the device's name.

package fleetui

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// partLog logs a device-fact part that failed. The pages show the error of each
// of the four. The log and the event of partFailed hold the cause too, so it is
// found with no page open.
var partLog = slogutil.LazyLoggerWithDesc("web.fleet", "Fleet interface")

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

// The join. Parts answers Devices, Device and DeviceSystem itself, over the
// members that declare them, so every reader of a set gets the facts of every
// part and none can reach the estate part's answer by the same call.
//
// A device-fact part that is absent or that fails gives no fact. Every field of
// the inventory, the hardware, every figure of the last sample, the relay grant,
// the group and the template then hold the state of their part, so a page says why
// it shows none. The health has no state of its own: Inventory.unanswered answers
// it. A failure is reported (partFailed) and never fails the answer, because the
// estate part alone says which devices exist.

// joinedPart names a device-fact part.
type joinedPart struct {
	// name is the kebab-case name of the part, as a missing value holds it.
	name string
	// facts is what the part answers, in the words of its failure event. It is
	// the subject of that event, so one part leaves one event per window.
	facts string
}

// The four device-fact parts.
var (
	joinedInventory   = joinedPart{name: partInventoryHealth, facts: "the inventory and health"}
	joinedSamples     = joinedPart{name: partLatestSample, facts: "the last samples"}
	joinedGrants      = joinedPart{name: partRelayGrant, facts: "the relay grants"}
	joinedAssignments = joinedPart{name: partAssignment, facts: "the groups and templates"}
)

// devicePartStates holds the batch state of each device-fact part as
// DevicesWithStates read them, so callers with a Snapshot know each part's
// status even when the estate has zero devices.
type devicePartStates struct {
	inventory  Fact[struct{}]
	samples    Fact[struct{}]
	grants     Fact[struct{}]
	assignment Fact[struct{}]
}

// Devices answers every device the estate part holds, in its order, with the
// facts each device-fact part answers under the device's name. A name the
// estate does not hold is ignored. Each part is asked once.
func (parts *Parts) Devices(ctx context.Context) ([]Device, error) {
	devices, _, err := parts.devicesWithStates(ctx)

	return devices, err
}

// devicesWithStates is Devices together with the batch status of each
// device-fact part.
func (parts *Parts) devicesWithStates(ctx context.Context) ([]Device, devicePartStates, error) {
	devices, err := parts.EstatePart.Devices(ctx)
	if err != nil {
		return nil, devicePartStates{}, err
	}

	reports := joinFact(ctx, parts.InventoryHealthPart, joinedInventory, InventoryHealthPart.InventoryHealth)
	samples := joinFact(ctx, parts.LatestSamplePart, joinedSamples, LatestSamplePart.LatestSamples)
	grants := joinFact(ctx, parts.RelayGrantPart, joinedGrants, RelayGrantPart.RelayGrants)
	assignments := joinFact(ctx, parts.AssignmentPart, joinedAssignments, AssignmentPart.Assignments)

	for index := range devices {
		device := &devices[index]
		facts := joinedFacts{
			report:     namedFact(reports, device.Name),
			sample:     namedFact(samples, device.Name),
			grant:      namedFact(grants, device.Name),
			assignment: namedFact(assignments, device.Name),
		}
		facts.fill(device)
	}

	states := devicePartStates{
		inventory:  partState(reports),
		samples:    partState(samples),
		grants:     partState(grants),
		assignment: partState(assignments),
	}

	return devices, states, nil
}

// Device answers one device of the estate part, with the facts Devices gives
// it. An unknown name is the estate part's DeviceUnknownError.
func (parts *Parts) Device(ctx context.Context, name string) (Device, error) {
	device, err := parts.EstatePart.Device(ctx, name)
	if err != nil {
		return Device{}, err
	}

	facts := joinedFacts{
		report:     joinFactOf(ctx, parts.InventoryHealthPart, joinedInventory, name, InventoryHealthPart.InventoryHealthOf),
		sample:     joinFactOf(ctx, parts.LatestSamplePart, joinedSamples, name, LatestSamplePart.LatestSampleOf),
		grant:      joinFactOf(ctx, parts.RelayGrantPart, joinedGrants, name, RelayGrantPart.RelayGrantOf),
		assignment: joinFactOf(ctx, parts.AssignmentPart, joinedAssignments, name, AssignmentPart.AssignmentOf),
	}
	facts.fill(&device)

	return device, nil
}

// DeviceSystem answers the resources and the clock the device view part reads
// from the device, with the hardware of the device's inventory, or the state of
// the inventory-health part when that gave no answer. When the device does not
// answer, the error is the device view part's. That part MUST be
// registered: PageRequest.deviceSystem asks only then.
func (parts *Parts) DeviceSystem(ctx context.Context, device string) (DeviceSystem, error) {
	system, err := parts.DeviceViewPart.DeviceSystem(ctx, device)
	if err != nil {
		return DeviceSystem{}, err
	}

	report := joinFactOf(ctx, parts.InventoryHealthPart, joinedInventory, device, InventoryHealthPart.InventoryHealthOf)
	system.Hardware = joinedHardware(&report)

	return system, nil
}

// joinedFacts is what the device-fact parts answer for one device, each with
// what became of its part.
type joinedFacts struct {
	report     Fact[InventoryHealth]
	sample     Fact[LatestSample]
	grant      Fact[RelayGrant]
	assignment Fact[Assignment]
}

// fill writes the facts into device. It writes every field a device-fact part
// owns, so a value the estate part left in one never reaches a page.
func (facts *joinedFacts) fill(device *Device) {
	report := joinedReport(&facts.report)
	device.Inventory = report.Inventory
	device.HealthReported = report.HealthReported
	device.Health = report.Health

	assignment := joinedAssignment(&facts.assignment)
	device.Group = assignment.Group
	device.Config.Template = assignment.Template

	device.Latest = joinedSample(&facts.sample)
	device.Connection.RelayProfile = joinedRelayProfile(facts.grant)
}

// joinedReport answers the inventory and the health of a device. An empty text and
// the invalid address of a report that arrived read as not reported. When the part
// gave no answer, neither is reported and each field of the inventory holds the
// state of the part.
func joinedReport(fact *Fact[InventoryHealth]) InventoryHealth {
	if report, given := fact.Value(); given {
		inventory := &report.Inventory
		inventory.Model = reportedValue(inventory.Model)
		inventory.Serial = reportedValue(inventory.Serial)
		inventory.SoftwareVersion = reportedValue(inventory.SoftwareVersion)
		inventory.Build = reportedValue(inventory.Build)
		inventory.Kernel = reportedValue(inventory.Kernel)
		inventory.ManagementAddr = reportedValue(inventory.ManagementAddr)

		return report
	}

	text := stateOf[string](*fact)

	return InventoryHealth{Inventory: Inventory{
		Model:           text,
		Serial:          text,
		SoftwareVersion: text,
		Build:           text,
		Kernel:          text,
		ManagementAddr:  stateOf[netip.Addr](*fact),
	}}
}

// reportedValue answers fact, or a fact nobody reported in place of one that gives
// the zero of its type. A part that breaks the rule of Inventory and gives an empty
// text then cannot make a page say that a value is known to be absent.
func reportedValue[T comparable](fact Fact[T]) Fact[T] {
	value, given := fact.Value()
	if !given {
		return fact
	}

	var empty T
	if value == empty {
		return Fact[T]{}
	}

	return fact
}

// unanswered answers the state of the inventory-health part when it gave no
// answer, or nil when it answered, for a device that reported nothing too. One
// part answers the inventory and the health, so it speaks for the health of the
// device as well, which has no fact of its own.
func (inventory *Inventory) unanswered() *Shown {
	// Every field of an inventory no part answered holds the state of the part.
	return inventory.SoftwareVersion.unanswered()
}

// joinedHardware answers the hardware of a device's inventory, which is an empty
// list for a device that reported none, or the state of the part.
func joinedHardware(fact *Fact[InventoryHealth]) Fact[[]HardwareItem] {
	report, given := fact.Value()
	if !given {
		return stateOf[[]HardwareItem](*fact)
	}

	return Given(report.Hardware)
}

// joinedSample answers the last sample of a device. When the part gave no
// answer, no sample is reported and each figure holds the state of the part.
func joinedSample(fact *Fact[LatestSample]) LatestSample {
	if sample, given := fact.Value(); given {
		return sample
	}

	percent, size, count := stateOf[float64](*fact), stateOf[uint64](*fact), stateOf[int](*fact)

	return LatestSample{
		StartedAt:           stateOf[time.Time](*fact),
		CPUPercent:          percent,
		MemoryPercent:       percent,
		StoragePercent:      percent,
		Load:                percent,
		MemoryUsedBytes:     size,
		MemoryTotalBytes:    size,
		StorageUsedBytes:    size,
		StorageTotalBytes:   size,
		TrafficInBps:        size,
		TrafficOutBps:       size,
		PeersEstablished:    count,
		PeersDown:           count,
		PeersAdminDown:      count,
		InterfacesUp:        count,
		InterfacesDown:      count,
		InterfacesAdminDown: count,
	}
}

// joinedRelayProfile answers the profile a device grants to relayed commands,
// as Connection.RelayProfile holds it: None for a device that grants none, and
// not reported for one that did not say.
func joinedRelayProfile(fact Fact[RelayGrant]) Fact[string] {
	grant, given := fact.Value()
	if !given {
		return stateOf[string](fact)
	}
	if !grant.Reported {
		return Fact[string]{}
	}
	if !grant.RelayGranted {
		return None[string]()
	}

	return Given(grant.RelayProfile)
}

// joinedAssignment answers the group and the template of a device, each None for
// a device known to have none, and not reported when nobody said. When the part
// gave no answer, both hold its state.
func joinedAssignment(fact *Fact[Assignment]) Assignment {
	assignment, given := fact.Value()
	if !given {
		state := stateOf[string](*fact)

		return Assignment{Group: state, Template: state}
	}

	return Assignment{Group: assignedName(assignment.Group), Template: assignedName(assignment.Template)}
}

// assignedName answers name, or None in place of an empty one. A part that breaks
// the rule of Assignment and gives an empty name then cannot make a page link to a
// template with no name.
func assignedName(name Fact[string]) Fact[string] {
	if text, given := name.Value(); given && text == "" {
		return None[string]()
	}

	return name
}

// joinFact is partFact for a device-fact part. The join reports a failure too
// (partFailed), because every page asks these parts and not every page has a
// place for the error. A value a part answers beside its error is dropped.
func joinFact[P, F any](ctx context.Context, part P, joined joinedPart, ask func(P, context.Context) (F, error)) Fact[F] {
	fact := partFact(ctx, part, joined.name, ask)
	if err := fact.failed(); err != nil {
		partFailed(ctx, joined.facts, err)
	}

	return fact
}

// joinFactOf answers what joinFact does for a question about one device.
func joinFactOf[P, F any](
	ctx context.Context, part P, joined joinedPart, name string, ask func(P, context.Context, string) (F, error),
) Fact[F] {
	return joinFact(ctx, part, joined, func(part P, ctx context.Context) (F, error) { return ask(part, ctx, name) })
}

// namedFact answers the fact of the device named name out of a batch. A device
// the batch does not hold has the zero value: it reported nothing.
func namedFact[F any](batch Fact[map[string]F], name string) Fact[F] {
	return factOf(batch, func(facts map[string]F) F { return facts[name] })
}

// The names of the parts whose answers partFact marks, as the class of a missing
// value writes them.
const (
	partViews           = "views"
	partInventoryHealth = "inventory-health"
	partLatestSample    = "latest-sample"
	partRelayGrant      = "relay-grant"
	partAssignment      = "assignment"
	partHistory         = "history"
	partTemplate        = "template"
	partAccess          = "access"
	partSettings        = "settings"
	partActivity        = "activity"
	partConfigHistory   = "config-history"
	partRollout         = "rollout"
	partDeviceConfig    = "device-config"
	partDivergence      = "divergence"
	partDeviceView      = "device-view"
	partLabelEdit       = "label-edit"
)

// partFact answers what ask answers of part, as a fact that says what became of
// the part: not available when no part is registered, failed with the error the
// part answered, given otherwise. name is the kebab-case name of the part. The
// page shows the error itself, so none is logged here. joinFact logs that of a
// device-fact part.
func partFact[P, F any](ctx context.Context, part P, name string, ask func(P, context.Context) (F, error)) Fact[F] {
	if any(part) == nil {
		return notAvailableFact[F](name)
	}

	answer, err := ask(part, ctx)
	if err != nil {
		if errors.Is(err, ErrPartNotAvailable) {
			return notAvailableFact[F](name)
		}

		return failedFact[F](name, err)
	}

	return Given(answer)
}

// missingPart answers the state of a part this hub does not have, or nil for one
// it has. It is for a place that asks the part nothing when it is drawn, because
// the part is asked only once the operator acts there: a terminal, a dialog.
func missingPart[P any](part P, name string) *Shown {
	if any(part) != nil {
		return nil
	}

	return notAvailableFact[struct{}](name).missing()
}

// partObject is partFact for a question about one object an address names: a
// task, a rollout. An object the part does not hold is no failure of the part. It
// is answered as the error, which the page shows as the not-found state.
func partObject[P, F any](
	ctx context.Context, part P, name string, ask func(P, context.Context) (F, error),
) (Fact[F], error) {
	fact := partFact(ctx, part, name, ask)
	if errors.Is(fact.failure, ErrObjectUnknown) {
		return Fact[F]{}, fact.failure
	}

	return fact, nil
}

// partCard is partFact for a dashboard card or a section whose every line comes
// from one part. The card of a part that fails is the failed state with its
// retry, as for any source of a card, so a failure is answered as the error.
func partCard[P, F any](
	ctx context.Context, part P, name string, ask func(P, context.Context) (F, error),
) (Fact[F], error) {
	fact := partFact(ctx, part, name, ask)
	if fact.failure != nil {
		return Fact[F]{}, fact.failure
	}

	return fact, nil
}

// partEventWindow is how long one failing device-fact part stays one event.
// Every page of every account meets the same failure.
const partEventWindow = 10 * time.Minute

// partFailed logs and raises facts the pages could not read, once for each
// part in partEventWindow. An account that may not read the facts, and a
// request whose browser left, are no fault of the part: each leaves a debug
// line only.
func partFailed(ctx context.Context, facts string, cause error) {
	if FailureOf(cause) == FailureUnauthorized {
		partLog().Debug("the account may not read these device facts", "facts", facts, "error", cause)
		return
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		partLog().Debug("the request ended before its device facts were read", "facts", facts, "error", cause)
		return
	}

	reason, fix := cause.Error(), exampleShowDoctor
	if refusal, ok := errors.AsType[*opererr.Error](cause); ok {
		reason = refusal.Problem()
		if evidence := refusal.Unwrap(); evidence != nil {
			reason += " " + evidence.Error()
		}
		if len(refusal.Fix()) <= report.FixMax {
			fix = refusal.Fix()
		}
	}

	message := textbuf.New().Str("The fleet pages cannot read ").Str(facts).
		Str(" of the devices, so they show these facts as missing until the read succeeds. Cause: ").Str(reason).Slice()
	if report.RaiseErrorFixOnce("fleet-ui", codeDoctorFleetFactsUnreadable, facts,
		report.FitMessage(message), fix, partEventWindow) {
		partLog().Warn("the fleet pages cannot read device facts and show them as missing",
			"code", codeDoctorFleetFactsUnreadable, "facts", facts, "fix", fix, "error", cause)
	}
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
