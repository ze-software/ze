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
	"reflect"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// partLog logs a device-fact part that failed. The page shows no error for
// one, so the log and the event of partFailed are where its cause stands.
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
// A device-fact part that is absent or that fails gives no fact: the fields it
// owns are the zero values, whose Reported flag, where they have one, is
// false. A failure is reported (partFailed) and never fails the answer, because
// the estate part alone says which devices exist.

// What each device-fact part answers, in the words of its failure event. Each
// is the subject of that event, so one part leaves one event per window.
const (
	factsInventory   = "the inventory and health"
	factsSamples     = "the last samples"
	factsGrants      = "the relay grants"
	factsAssignments = "the groups and templates"
)

// Devices answers every device the estate part holds, in its order, with the
// facts each device-fact part answers under the device's name. A name the
// estate does not hold is ignored. Each part is asked once.
func (parts *Parts) Devices(ctx context.Context) ([]Device, error) {
	devices, err := parts.EstatePart.Devices(ctx)
	if err != nil {
		return nil, err
	}

	reports := askPart(ctx, parts.InventoryHealthPart, factsInventory, InventoryHealthPart.InventoryHealth)
	samples := askPart(ctx, parts.LatestSamplePart, factsSamples, LatestSamplePart.LatestSamples)
	grants := askPart(ctx, parts.RelayGrantPart, factsGrants, RelayGrantPart.RelayGrants)
	assignments := askPart(ctx, parts.AssignmentPart, factsAssignments, AssignmentPart.Assignments)

	for index := range devices {
		device := &devices[index]
		facts := joinedFacts{
			report:     reports[device.Name],
			sample:     samples[device.Name],
			grant:      grants[device.Name],
			assignment: assignments[device.Name],
		}
		facts.fill(device)
	}

	return devices, nil
}

// Device answers one device of the estate part, with the facts Devices gives
// it. An unknown name is the estate part's DeviceUnknownError.
func (parts *Parts) Device(ctx context.Context, name string) (Device, error) {
	device, err := parts.EstatePart.Device(ctx, name)
	if err != nil {
		return Device{}, err
	}

	facts := joinedFacts{
		report:     askPartOf(ctx, parts.InventoryHealthPart, factsInventory, name, InventoryHealthPart.InventoryHealthOf),
		sample:     askPartOf(ctx, parts.LatestSamplePart, factsSamples, name, LatestSamplePart.LatestSampleOf),
		grant:      askPartOf(ctx, parts.RelayGrantPart, factsGrants, name, RelayGrantPart.RelayGrantOf),
		assignment: askPartOf(ctx, parts.AssignmentPart, factsAssignments, name, AssignmentPart.AssignmentOf),
	}
	facts.fill(&device)

	return device, nil
}

// DeviceSystem answers the resources and the clock the device view part reads
// from the device, with the hardware of the device's inventory. When the
// device does not answer, the error is the device view part's. That part MUST be
// registered: PageRequest.deviceSystem asks only then.
func (parts *Parts) DeviceSystem(ctx context.Context, device string) (DeviceSystem, error) {
	system, err := parts.DeviceViewPart.DeviceSystem(ctx, device)
	if err != nil {
		return DeviceSystem{}, err
	}

	inventory := askPartOf(ctx, parts.InventoryHealthPart, factsInventory, device, InventoryHealthPart.InventoryHealthOf)
	system.Hardware = inventory.Hardware

	return system, nil
}

// joinedFacts is what the device-fact parts answer for one device.
type joinedFacts struct {
	report     InventoryHealth
	sample     LatestSample
	grant      RelayGrant
	assignment Assignment
}

// fill writes the facts into device. It writes every field a device-fact part
// owns, so a value the estate part left in one never reaches a page. A grant
// nobody reported gives neither the grant nor its profile.
func (facts *joinedFacts) fill(device *Device) {
	device.Inventory = facts.report.Inventory
	device.HealthReported = facts.report.HealthReported
	device.Health = facts.report.Health

	device.Latest = facts.sample

	device.Connection.RelayGranted = false
	device.Connection.RelayProfile = ""
	if facts.grant.Reported {
		device.Connection.RelayGranted = facts.grant.RelayGranted
		device.Connection.RelayProfile = facts.grant.RelayProfile
	}

	device.Group = facts.assignment.Group
	device.Config.Template = facts.assignment.Template
}

// askPart answers what ask answers of part. It answers the zero value for a
// part that is absent, and for one that answers an error, which it hands to
// partFailed. A value a part answers beside its error is dropped. facts says
// what the part answers, in one of the words above.
func askPart[P, F any](ctx context.Context, part P, facts string, ask func(P, context.Context) (F, error)) F {
	var none F
	if any(part) == nil {
		return none
	}

	answer, err := ask(part, ctx)
	if err != nil {
		partFailed(ctx, facts, err)
		return none
	}

	return answer
}

// The names of the parts whose answers partFact marks, as the class of a missing
// value writes them.
const (
	partViews         = "views"
	partHistory       = "history"
	partTemplate      = "template"
	partAccess        = "access"
	partSettings      = "settings"
	partActivity      = "activity"
	partConfigHistory = "config-history"
	partRollout       = "rollout"
	partDeviceConfig  = "device-config"
	partDivergence    = "divergence"
	partDeviceView    = "device-view"
	partLabelEdit     = "label-edit"
)

// partFact answers what ask answers of part, as a fact that says what became of
// the part: not available when no part is registered, failed with the error the
// part answered, given otherwise. name is the kebab-case name of the part. The
// page shows the error itself, so none is logged.
func partFact[P, F any](ctx context.Context, part P, name string, ask func(P, context.Context) (F, error)) Fact[F] {
	if any(part) == nil {
		return notAvailableFact[F](name)
	}

	answer, err := ask(part, ctx)
	if err != nil {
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

// askPartOf answers what askPart does for a question about one device.
func askPartOf[P, F any](
	ctx context.Context, part P, facts, name string, ask func(P, context.Context, string) (F, error),
) F {
	return askPart(ctx, part, facts, func(part P, ctx context.Context) (F, error) { return ask(part, ctx, name) })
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
