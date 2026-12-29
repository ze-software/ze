package fleetui

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
)

// joinTestSource is a source whose devices and device facts a test states one
// by one. Each device-fact part answers its map, and failed beside it when it
// is set, so a join that reads the facts of a failed part shows them. While
// failing names a part, that part alone fails. asked counts the questions of
// the device-fact parts and of DeviceSystem.
type joinTestSource struct {
	*testSource
	devices     []Device
	reports     map[string]InventoryHealth
	samples     map[string]LatestSample
	grants      map[string]RelayGrant
	assignments map[string]Assignment
	failed      error
	failing     string
	system      DeviceSystem
	systemErr   error
	asked       map[string]int
}

// answers counts one question of part, and answers the error beside its facts.
func (source *joinTestSource) answers(part, question string) error {
	source.asked[question]++
	if source.failing != "" && source.failing != part {
		return nil
	}

	return source.failed
}

func (source *joinTestSource) Devices(context.Context) ([]Device, error) {
	return slices.Clone(source.devices), nil
}

func (source *joinTestSource) Device(_ context.Context, name string) (Device, error) {
	for index := range source.devices {
		if source.devices[index].Name == name {
			return source.devices[index], nil
		}
	}

	return Device{}, DeviceUnknownError(name)
}

func (*joinTestSource) StagedGroups(context.Context) ([]string, error) {
	return []string{}, nil
}

func (*joinTestSource) GroupHasHiddenDevices(context.Context, string) (bool, error) {
	return false, nil
}

func (source *joinTestSource) InventoryHealth(context.Context) (map[string]InventoryHealth, error) {
	return source.reports, source.answers("InventoryHealthPart", "InventoryHealth")
}

func (source *joinTestSource) InventoryHealthOf(_ context.Context, name string) (InventoryHealth, error) {
	return source.reports[name], source.answers("InventoryHealthPart", "InventoryHealthOf")
}

func (source *joinTestSource) LatestSamples(context.Context) (map[string]LatestSample, error) {
	return source.samples, source.answers("LatestSamplePart", "LatestSamples")
}

func (source *joinTestSource) LatestSampleOf(_ context.Context, name string) (LatestSample, error) {
	return source.samples[name], source.answers("LatestSamplePart", "LatestSampleOf")
}

func (source *joinTestSource) RelayGrants(context.Context) (map[string]RelayGrant, error) {
	return source.grants, source.answers("RelayGrantPart", "RelayGrants")
}

func (source *joinTestSource) RelayGrantOf(_ context.Context, name string) (RelayGrant, error) {
	return source.grants[name], source.answers("RelayGrantPart", "RelayGrantOf")
}

func (source *joinTestSource) Assignments(context.Context) (map[string]Assignment, error) {
	return source.assignments, source.answers("AssignmentPart", "Assignments")
}

func (source *joinTestSource) AssignmentOf(_ context.Context, name string) (Assignment, error) {
	return source.assignments[name], source.answers("AssignmentPart", "AssignmentOf")
}

func (source *joinTestSource) DeviceSystem(context.Context, string) (DeviceSystem, error) {
	source.asked["DeviceSystem"]++

	return source.system, source.systemErr
}

// joinOutsider is a name every device-fact part of newJoinSource answers and
// its estate does not hold.
const joinOutsider = "ghost-01"

// newJoinSource answers a source over two connected devices, of which the
// estate part fills its own fields only. Every device-fact part answers
// edge-lon-01, the second device, and joinOutsider, and nothing for
// edge-lon-02.
func newJoinSource() *joinTestSource {
	device := func(name, version string) Device {
		return Device{
			Name: name, Labels: testLabels("site=lon"), SecretSet: true,
			Connection: Connection{
				Connected: true, Since: testNow.Add(-time.Hour), EverConnected: true,
				SourceAddr: netip.MustParseAddr("192.0.2.7"),
			},
			Config: ConfigFacts{
				State: ConfigStateInSync, HubVersion: version, DeviceVersion: version,
				Fetched: true, LastFetch: testNow.Add(-time.Minute), LastFetchResult: "applied",
			},
		}
	}
	told := InventoryHealth{
		Inventory: Inventory{
			Reported: true, Model: Given("ze-1000"), Serial: Given("S-1"), SoftwareVersion: Given("1.4.2"),
			ManagementAddr: Given(netip.MustParseAddr("192.0.2.1")),
		},
		HealthReported: true,
		Health:         []HealthComponent{{Name: "bgp", State: HealthStateHealthy}},
		Hardware:       []HardwareItem{{Kind: "processor", Description: "4 cores"}},
	}
	sample := LatestSample{
		Reported: true, At: testNow, StartedAt: Given(testNow.Add(-24 * time.Hour)), CPUPercent: Given(71.0), PeersEstablished: Given(3),
	}
	grant := RelayGrant{Reported: true, RelayGranted: true, RelayProfile: testRelayProfile}
	assignment := Assignment{Group: Given("edge"), Template: Given("edge-standard")}

	return &joinTestSource{
		testSource:  newTestSource(),
		asked:       map[string]int{},
		devices:     []Device{device(edgeLon02, "b2"), device(edgeLon01, "a1")},
		reports:     map[string]InventoryHealth{edgeLon01: told, joinOutsider: told},
		samples:     map[string]LatestSample{edgeLon01: sample, joinOutsider: sample},
		grants:      map[string]RelayGrant{edgeLon01: grant, joinOutsider: grant},
		assignments: map[string]Assignment{edgeLon01: assignment, joinOutsider: assignment},
	}
}

// joinParts is each device-fact part under its name: how a test takes it out
// of a set, the fields it gives a device of newJoinSource, and what those fields
// hold while the part is absent, for a nil error, or failed with the error.
var joinParts = []struct {
	name    string
	remove  func(*Parts)
	fill    func(*joinTestSource, *Device)
	missing func(*Device, error)
}{
	{
		name:   "InventoryHealthPart",
		remove: func(set *Parts) { set.InventoryHealthPart = nil },
		fill: func(source *joinTestSource, device *Device) {
			told := source.reports[device.Name]
			device.Inventory = told.Inventory
			device.HealthReported = told.HealthReported
			device.Health = told.Health
		},
		missing: func(device *Device, err error) { device.Inventory = joinMissingInventory(err) },
	},
	{
		name:   "LatestSamplePart",
		remove: func(set *Parts) { set.LatestSamplePart = nil },
		fill: func(source *joinTestSource, device *Device) {
			device.Latest = source.samples[device.Name]
		},
		missing: func(device *Device, err error) { device.Latest = joinMissingSample(err) },
	},
	{
		name:   "RelayGrantPart",
		remove: func(set *Parts) { set.RelayGrantPart = nil },
		fill: func(source *joinTestSource, device *Device) {
			device.Connection.RelayProfile = Given(source.grants[device.Name].RelayProfile)
		},
		missing: func(device *Device, err error) {
			device.Connection.RelayProfile = joinMissing[string]("relay-grant", err)
		},
	},
	{
		name:   "AssignmentPart",
		remove: func(set *Parts) { set.AssignmentPart = nil },
		fill: func(source *joinTestSource, device *Device) {
			device.Group = source.assignments[device.Name].Group
			device.Config.Template = source.assignments[device.Name].Template
		},
		missing: func(device *Device, err error) {
			device.Group = joinMissing[string]("assignment", err)
			device.Config.Template = joinMissing[string]("assignment", err)
		},
	},
}

// joinMissing answers a fact of an absent part, for a nil error, or of one that
// failed with err.
func joinMissing[T any](part string, err error) Fact[T] {
	if err == nil {
		return notAvailableFact[T](part)
	}

	return failedFact[T](part, err)
}

// joinMissingInventory answers the inventory of a device while the
// inventory-health part is absent, or failed with err: nothing was reported, and
// every field holds the state of the part.
func joinMissingInventory(err error) Inventory {
	const part = "inventory-health"

	return Inventory{
		Model:           joinMissing[string](part, err),
		Serial:          joinMissing[string](part, err),
		SoftwareVersion: joinMissing[string](part, err),
		Build:           joinMissing[string](part, err),
		Kernel:          joinMissing[string](part, err),
		ManagementAddr:  joinMissing[netip.Addr](part, err),
	}
}

// joinMissingSample answers the last sample of a device while the latest-sample
// part is absent, or failed with err: no sample arrived, and every figure holds
// the state of the part.
func joinMissingSample(err error) LatestSample {
	const part = "latest-sample"

	return LatestSample{
		StartedAt:           joinMissing[time.Time](part, err),
		CPUPercent:          joinMissing[float64](part, err),
		MemoryPercent:       joinMissing[float64](part, err),
		StoragePercent:      joinMissing[float64](part, err),
		Load:                joinMissing[float64](part, err),
		MemoryUsedBytes:     joinMissing[uint64](part, err),
		MemoryTotalBytes:    joinMissing[uint64](part, err),
		StorageUsedBytes:    joinMissing[uint64](part, err),
		StorageTotalBytes:   joinMissing[uint64](part, err),
		TrafficInBps:        joinMissing[uint64](part, err),
		TrafficOutBps:       joinMissing[uint64](part, err),
		PeersEstablished:    joinMissing[int](part, err),
		PeersDown:           joinMissing[int](part, err),
		PeersAdminDown:      joinMissing[int](part, err),
		InterfacesUp:        joinMissing[int](part, err),
		InterfacesDown:      joinMissing[int](part, err),
		InterfacesAdminDown: joinMissing[int](part, err),
	}
}

// joinWithout answers a copy of devices as they read while each part of names is
// absent, for a nil error, or failed with err.
func joinWithout(devices []Device, err error, names ...string) []Device {
	without := slices.Clone(devices)
	for _, part := range joinParts {
		if !slices.Contains(names, part.name) {
			continue
		}
		for index := range without {
			part.missing(&without[index], err)
		}
	}

	return without
}

// joinPartNames answers the names of the device-fact parts, but for except.
func joinPartNames(except string) []string {
	names := []string{}
	for _, part := range joinParts {
		if part.name != except {
			names = append(names, part.name)
		}
	}

	return names
}

// requireJoined asserts that the snapshot of set, and its answer for each one
// device, are the devices of want, in their order and field by field.
func requireJoined(t *testing.T, set *Parts, want []Device) {
	t.Helper()

	snapshot, err := ReadSnapshot(t.Context(), set)
	require.NoError(t, err)
	joined := make([]Device, 0, len(snapshot.Views))
	for index := range snapshot.Views {
		joined = append(joined, snapshot.Views[index].Device)
	}
	require.Equal(t, want, joined)

	for index := range want {
		one, oneErr := set.Device(t.Context(), want[index].Name)
		require.NoError(t, oneErr)
		require.Equal(t, want[index], one, "one device answers what the batch does")
	}
}

// getSetPage answers the body of a page over set, with the pages of this
// build. The page MUST answer 200.
func getSetPage(t *testing.T, set *Parts, target string) string {
	t.Helper()

	answer := getFleet(t, &fleetHandler{source: set, pages: &registeredPages}, target)
	require.Equal(t, http.StatusOK, answer.Code, "the page %s", target)

	return answer.Body.String()
}

// TestJoinFillsDeviceFactsByName joins the estate with each device-fact part
// alone, and then with the four together.
//
// VALIDATES: AC-13 -- a device carries exactly the fields of the part that
// answered for its name, and no field of another part changes: the fields of the
// inventory, the figures of the last sample, the relay grant, the group and the
// template hold the state of their own absent part. A device the part does not
// answer keeps them not reported; the devices and their order are the
// estate's; one device answers what the batch does; and no device has a known
// uptime without the part that answers the last samples. A grant nobody
// reported is not reported, and a device that grants no profile is None. A device
// known to have no group and no template is None, and so is one whose part gives
// an empty name.
// PREVENTS: a fact shown on the wrong device, a part that writes a field
// another part answers, a grant nobody reported read as a refusal, and an
// assignment nobody reported read as no group.
func TestJoinFillsDeviceFactsByName(t *testing.T) {
	for kept := range joinParts {
		t.Run(joinParts[kept].name, func(t *testing.T) {
			source := newJoinSource()
			set := partsOf(source)
			for index := range joinParts {
				if index != kept {
					joinParts[index].remove(set)
				}
			}

			bare := joinWithout(source.devices, nil, joinPartNames(joinParts[kept].name)...)
			want := slices.Clone(bare)
			joinParts[kept].fill(source, &want[1])
			require.NotEqual(t, bare, want, "the part gives a fact, so the comparison proves something")
			requireJoined(t, set, want)
		})
	}

	t.Run("every part", func(t *testing.T) {
		source := newJoinSource()
		want := slices.Clone(source.devices)
		for index := range joinParts {
			joinParts[index].fill(source, &want[1])
		}
		requireJoined(t, partsOf(source), want)
	})

	t.Run("a grant nobody reported", func(t *testing.T) {
		source := newJoinSource()
		source.grants = map[string]RelayGrant{edgeLon01: {RelayGranted: true, RelayProfile: testRelayProfile}}

		device, err := partsOf(source).Device(t.Context(), edgeLon01)
		require.NoError(t, err)
		assert.Equal(t, Fact[string]{}, device.Connection.RelayProfile)
	})

	t.Run("a device that grants no profile", func(t *testing.T) {
		source := newJoinSource()
		source.grants = map[string]RelayGrant{edgeLon01: {Reported: true}}

		device, err := partsOf(source).Device(t.Context(), edgeLon01)
		require.NoError(t, err)
		assert.Equal(t, None[string](), device.Connection.RelayProfile)
	})

	for name, assignment := range map[string]Assignment{
		"a device with no group and no template": {Group: None[string](), Template: None[string]()},
		"an empty group and an empty template":   {Group: Given(""), Template: Given("")},
	} {
		t.Run(name, func(t *testing.T) {
			source := newJoinSource()
			source.assignments = map[string]Assignment{edgeLon01: assignment}

			device, err := partsOf(source).Device(t.Context(), edgeLon01)
			require.NoError(t, err)
			assert.Equal(t, None[string](), device.Group)
			assert.Equal(t, None[string](), device.Config.Template)
		})
	}

	t.Run("an assignment nobody reported", func(t *testing.T) {
		device, err := partsOf(newJoinSource()).Device(t.Context(), edgeLon02)
		require.NoError(t, err)
		assert.Equal(t, Fact[string]{}, device.Group)
		assert.Equal(t, Fact[string]{}, device.Config.Template)
	})

	// The estate part of this source answers samples too, which it may not.
	t.Run("no uptime without the sample part", func(t *testing.T) {
		set := partsOf(newTestSource())
		set.LatestSamplePart = nil

		snapshot, err := ReadSnapshot(t.Context(), set)
		require.NoError(t, err)
		require.Len(t, snapshot.Views, len(testDevices()))
		for index := range snapshot.Views {
			view := &snapshot.Views[index]
			assert.False(t, view.UptimeKnown, view.Device.Name)
		}
	})
}

// TestJoinIgnoresNameOutsideEstate has every device-fact part answer a name
// the estate does not hold.
//
// VALIDATES: AC-13 -- the name is no device of the snapshot, it stands nowhere
// on the devices page, whose rows are the estate's, and asking for it as one
// device is refused as unknown.
// PREVENTS: a removed device that comes back through a sample the hub kept.
func TestJoinIgnoresNameOutsideEstate(t *testing.T) {
	set := partsOf(newJoinSource())

	snapshot, err := ReadSnapshot(t.Context(), set)
	require.NoError(t, err)
	assert.Equal(t, []string{edgeLon02, edgeLon01}, namesOf(snapshot.Views))

	body := getSetPage(t, set, devicesTestPath)
	assert.Contains(t, body, edgeLon01)
	assert.NotContains(t, body, joinOutsider)

	_, err = set.Device(t.Context(), joinOutsider)
	requireRefusal(t, err, ErrObjectUnknown)
}

// TestAbsentHealthPartLeavesUnknown reads the test estate with no inventory
// and health part. Its estate part answers healthy devices all the same, which
// is a report it may not make.
//
// VALIDATES: AC-9 -- without a health part every connected device is Unknown,
// but the diverged one, whose state comes from the estate part; the offline
// one stays offline; the uptime, which comes from the last sample, stays known;
// and the page renders.
// PREVENTS: a device called healthy that nobody has judged.
func TestAbsentHealthPartLeavesUnknown(t *testing.T) {
	set := partsOf(newTestSource())
	set.InventoryHealthPart = nil

	snapshot, err := ReadSnapshot(t.Context(), set)
	require.NoError(t, err)

	states := map[string]DisplayState{}
	uptimes := map[string]bool{}
	for index := range snapshot.Views {
		view := &snapshot.Views[index]
		states[view.Device.Name] = view.State
		uptimes[view.Device.Name] = view.UptimeKnown
		assert.False(t, view.Device.HealthReported, view.Device.Name)
		assert.False(t, view.Device.Inventory.Reported, view.Device.Name)
	}
	// The start time is a figure of the last sample, so the uptime stays.
	assert.True(t, uptimes[edgeLon01], "connected, with a sample")
	assert.False(t, uptimes[coreAms01], "offline")
	assert.False(t, uptimes[cpe0200], "connected, with no sample")
	assert.Equal(t, map[string]DisplayState{
		edgeLon01: DisplayStateUnknown,
		edgeLon02: DisplayStateUnknown,
		coreLon01: DisplayStateUnknown,
		coreAms01: DisplayStateOffline,
		rsAms01:   DisplayStateDiverged,
		cpe0113:   DisplayStateUnknown,
		cpe0200:   DisplayStateUnknown,
	}, states)

	getSetPage(t, set, devicesTestPath)
}

// TestAbsentHealthPartKeepsTheTreeWarning builds the tree of two healthy
// devices, with the inventory and health part and without it.
//
// VALIDATES: AC-9 -- the count of a node takes the warning color when nobody
// has judged its devices, and does not when each is healthy.
// PREVENTS: a tree that reads as all well because the health part is absent.
func TestAbsentHealthPartKeepsTheTreeWarning(t *testing.T) {
	source := newJoinSource()
	source.reports[edgeLon02] = source.reports[edgeLon01]
	set := partsOf(source)

	attention := func() bool {
		snapshot, err := ReadSnapshot(t.Context(), set)
		require.NoError(t, err)
		tree, err := BuildTree(testEstateName, TreeView{Name: "flat"}, snapshot.Views)
		require.NoError(t, err)

		return tree.Root.Attention
	}

	assert.False(t, attention(), "both devices are healthy")
	set.InventoryHealthPart = nil
	assert.True(t, attention(), "Unknown is not healthy")
}

// TestDeviceFactPartErrorGivesNoFact has the device-fact parts answer facts
// and an error at once.
//
// VALIDATES: a part that failed gives none of its facts, those beside its
// error included, so every Reported flag is false. The fields of the inventory,
// the figures of the last sample, the relay grant, the group and the template hold
// the error, and the devices are otherwise the ones of the estate part. The snapshot does not fail and the page renders.
// PREVENTS: one back end's failure that takes every fleet page down, half an
// answer shown as a whole one, and a failed read shown as "Not reported".
func TestDeviceFactPartErrorGivesNoFact(t *testing.T) {
	source := newJoinSource()
	source.failed = opererr.New("The samples cannot be read.", "The store is closed.", "restart the hub")
	set := partsOf(source)

	requireJoined(t, set, joinWithout(source.devices, source.failed, joinPartNames("")...))
	assert.Contains(t, getSetPage(t, set, devicesTestPath), edgeLon01)
}

// failingSampleOf is a latest-sample part that answers its batch, and fails for
// the one device named name.
type failingSampleOf struct {
	LatestSamplePart
	name string
	err  error
}

func (part failingSampleOf) LatestSampleOf(ctx context.Context, name string) (LatestSample, error) {
	if name == part.name {
		return LatestSample{}, part.err
	}

	return part.LatestSamplePart.LatestSampleOf(ctx, name)
}

// TestOneDeviceFailsAlone asks for single devices while the latest-sample part
// fails for one of them. The pages ask for the batch, so no page shows it.
//
// VALIDATES: the figures of that device hold the error, and its relay grant and
// the figures of another device keep what their parts answered.
// PREVENTS: the failure of one question read as a device with no sample, or
// spread to a device that was answered.
func TestOneDeviceFailsAlone(t *testing.T) {
	failure := opererr.New("The sample cannot be read.", "The store is closed.", "restart the hub")
	source := newJoinSource()
	set := partsOf(source)
	set.LatestSamplePart = failingSampleOf{LatestSamplePart: source, name: edgeLon01, err: failure}

	device, err := set.Device(t.Context(), edgeLon01)
	require.NoError(t, err)
	assert.Equal(t, joinMissingSample(failure), device.Latest)
	assert.Equal(t, Given(testRelayProfile), device.Connection.RelayProfile)

	device, err = set.Device(t.Context(), edgeLon02)
	require.NoError(t, err)
	assert.Equal(t, LatestSample{}, device.Latest, "the part answered, and the device never sent a sample")
}

// TestOnePartErrorKeepsTheOtherFacts has each device-fact part fail alone.
//
// VALIDATES: the facts of the failed part are gone, its error stands in every
// field of the device that holds a fact of that part, and the facts of the other
// three stay, in the batch and for one device.
// PREVENTS: a failed sample read that blanks the health of the estate.
func TestOnePartErrorKeepsTheOtherFacts(t *testing.T) {
	for broken := range joinParts {
		t.Run(joinParts[broken].name, func(t *testing.T) {
			source := newJoinSource()
			source.failing = joinParts[broken].name
			source.failed = opererr.New("The facts cannot be read.", "The store is closed.", "restart the hub")

			want := joinWithout(source.devices, source.failed, joinParts[broken].name)
			for index := range joinParts {
				if index != broken {
					joinParts[index].fill(source, &want[1])
				}
			}
			requireJoined(t, partsOf(source), want)
		})
	}
}

// TestEachPartIsAskedOncePerRequest counts the questions of one snapshot, and
// of one System tab, whose identity, hardware and resources sections all show
// what the device answers.
//
// VALIDATES: a snapshot asks each device-fact part for its batch once and for
// no single device; the System tab adds one question to the device and one to
// the inventory part about that device, whatever the number of its sections,
// so the inventory part is asked twice: the batch, then the one device.
// PREVENTS: a page whose cost grows with the devices of the estate or with the
// sections it shows.
func TestEachPartIsAskedOncePerRequest(t *testing.T) {
	want := map[string]int{"InventoryHealth": 1, "LatestSamples": 1, "RelayGrants": 1, "Assignments": 1}

	source := newJoinSource()
	_, err := ReadSnapshot(t.Context(), partsOf(source))
	require.NoError(t, err)
	assert.Equal(t, want, source.asked)

	source = newJoinSource()
	source.system = DeviceSystem{Time: testNow}
	getSetPage(t, partsOf(source), deviceTarget(edgeLon01, tabDeviceSystem))
	want["DeviceSystem"] = 1
	want["InventoryHealthOf"] = 1
	assert.Equal(t, want, source.asked)
}

// fleetFactEvents answers the report-bus events of device facts the pages
// could not read, by subject.
func fleetFactEvents() map[string][]report.Issue {
	events := map[string][]report.Issue{}
	issues := report.Errors(0)
	for index := range issues {
		if issues[index].Code == codeDoctorFleetFactsUnreadable {
			events[issues[index].Subject] = append(events[issues[index].Subject], issues[index])
		}
	}

	return events
}

// TestDeviceFactPartErrorRaisesOneEvent reads the devices twice over parts that
// fail, then once over parts whose error is longer than an event holds.
//
// VALIDATES: each failed part leaves one event, which names its facts, what
// the pages show, the cause and the fix of the part's own error; an event with
// a long cause is cut, not lost, and its fix is ze show doctor when the cause
// has none.
// PREVENTS: a failure no doctor report shows, and one that fills the event
// ring with every page an operator opens.
func TestDeviceFactPartErrorRaisesOneEvent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	source := newJoinSource()
	source.failed = opererr.Wrap(errors.New("input/output error"),
		"The store cannot be read.", "Its facts are not available.", "ze show data check")
	for range 2 {
		_, err := partsOf(source).Devices(t.Context())
		require.NoError(t, err)
	}

	events := fleetFactEvents()
	require.Len(t, events, len(joinParts))
	for facts, raised := range events {
		require.Len(t, raised, 1, facts)
		assert.Equal(t, "The fleet pages cannot read "+facts+" of the devices, so they show these facts as missing "+
			"until the read succeeds. Cause: The store cannot be read. input/output error", raised[0].Message)
		assert.Equal(t, "ze show data check", raised[0].Fix)
	}

	report.ResetForTest()
	source.failed = errors.New(strings.Repeat("x", 2*report.MessageMax))
	_, err := partsOf(source).Devices(t.Context())
	require.NoError(t, err)
	events = fleetFactEvents()
	require.Len(t, events, len(joinParts))
	for facts, raised := range events {
		assert.Equal(t, exampleShowDoctor, raised[0].Fix, facts)
	}
}

// TestRefusedOrCanceledPartRaisesNoEvent has every device-fact part refuse the
// viewer, and then fail because the browser left.
//
// VALIDATES: neither raises an event, and neither gives a fact: every field that
// holds a fact of a part holds the error in its place.
// PREVENTS: an account with few rights, or a closed browser tab, reported to
// the operator as a broken hub.
func TestRefusedOrCanceledPartRaisesNoEvent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	source := newJoinSource()
	source.failed = opererr.Wrap(ErrUnauthorized, "You may not read samples.", "Your profile refuses it.", "ask for the right")
	requireJoined(t, partsOf(source), joinWithout(source.devices, source.failed, joinPartNames("")...))
	assert.Empty(t, fleetFactEvents(), "a refusal")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	source.failed = ctx.Err()
	devices, err := partsOf(source).Devices(ctx)
	require.NoError(t, err)
	assert.Equal(t, joinWithout(source.devices, source.failed, joinPartNames("")...), devices)
	assert.Empty(t, fleetFactEvents(), "a request that ended")
}

// TestDeviceSystemJoinsHardwareFromInventoryPart asks for the system of a
// device whose own answer names other hardware than its inventory.
//
// VALIDATES: the hardware is the inventory part's and the resources and the
// clock are the device's; without the inventory part, or with it failing, the
// hardware holds the state of that part and the rest stands; an inventory with no
// hardware is an empty list; a device that does not answer is refused with its
// own error.
// PREVENTS: a System tab whose hardware has two owners, and a device said to have
// no hardware because nobody could read its inventory.
func TestDeviceSystemJoinsHardwareFromInventoryPart(t *testing.T) {
	answered := DeviceSystem{Time: testNow, Resources: Resources{CPUPercent: Given(12.0), MemoryTotalBytes: Given(uint64(8 << 30))}}
	newSource := func() *joinTestSource {
		source := newJoinSource()
		source.system = answered
		source.system.Hardware = Given([]HardwareItem{{Kind: "processor", Description: "the device's own words"}})

		return source
	}

	source := newSource()
	system, err := partsOf(source).DeviceSystem(t.Context(), edgeLon01)
	require.NoError(t, err)
	want := answered
	want.Hardware = Given([]HardwareItem{{Kind: "processor", Description: "4 cores"}})
	assert.Equal(t, want, system)

	system, err = partsOf(newSource()).DeviceSystem(t.Context(), edgeLon02)
	require.NoError(t, err)
	want.Hardware = Given[[]HardwareItem](nil)
	assert.Equal(t, want, system, "the part answered, and holds no hardware of the device")

	absent := partsOf(newSource())
	absent.InventoryHealthPart = nil
	system, err = absent.DeviceSystem(t.Context(), edgeLon01)
	require.NoError(t, err)
	want.Hardware = joinMissing[[]HardwareItem]("inventory-health", nil)
	assert.Equal(t, want, system)

	failing := newSource()
	failing.failed = opererr.New("The inventory cannot be read.", "The store is closed.", "restart the hub")
	system, err = partsOf(failing).DeviceSystem(t.Context(), edgeLon01)
	require.NoError(t, err)
	want.Hardware = joinMissing[[]HardwareItem]("inventory-health", failing.failed)
	assert.Equal(t, want, system)

	silent := newSource()
	silent.systemErr = opererr.Wrap(ErrDeviceOffline, edgeLon01+" is offline.", "It holds no connection.", "wait for it")
	_, err = partsOf(silent).DeviceSystem(t.Context(), edgeLon01)
	assert.Equal(t, silent.systemErr, err)
}

// TestGroupScopeReadsJoinedFacts opens the scope of a live event stream on the
// node of a software version, which only the inventory part answers.
//
// VALIDATES: the members a stream follows are those of the page it follows: a
// node of a fact part's field holds the devices that part names.
// PREVENTS: a group page that never updates, because its stream read devices
// with no facts.
func TestGroupScopeReadsJoinedFacts(t *testing.T) {
	address := Address{
		Kind: ObjectGroup, Tab: TabDashboard, Group: []GroupLevel{{Key: fieldVersion, Value: "1.4.2"}},
	}

	scope, err := newEventScope(t.Context(), partsOf(newJoinSource()), address)
	require.NoError(t, err)
	assert.Equal(t, map[string]struct{}{edgeLon01: {}}, scope.members)
}
