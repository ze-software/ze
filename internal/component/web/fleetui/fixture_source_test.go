package fleetui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// testEstateName is the name of the test estate.
const testEstateName = "hub-lon-01"

// testUser is the account the page requests of the tests run as.
const testUser = "operator"

// everyPart is what a test double answers: the questions of every part. A
// double embeds it to stand in for the parts it does not answer, and partsOf
// turns the double into the set the pages take.
type everyPart interface {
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

// partsOf answers the set whose every member is source.
func partsOf(source everyPart) *Parts {
	return &Parts{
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

// testSource is a data source over the test estate of fixture_test.go. It
// answers the questions the shell asks: the clock, the estate, the devices,
// the facts of the four device-fact parts, the declared tree views, the saved
// filters, the alarms, the tasks and the event subscription. It embeds
// everyPart to stand in for a whole source, so a question no test planned for
// panics on the nil embedded value instead of answering something empty.
//
// Its Devices fills every fact of a device, which is more than the estate part
// may answer: the join takes the facts of the device-fact parts from their own
// members, whatever Devices holds.
//
// It holds a Feed, so it is used through a pointer.
type testSource struct {
	everyPart
	feed  Feed
	tasks []Task
	// facts answers the devices the device-fact members read their answers
	// from. A double that declares its own Devices MUST set it to that method.
	facts func(context.Context) ([]Device, error)
	// hardware is the hardware every device reported.
	hardware          []HardwareItem
	stagedGroups      []string
	stagedGroupsErr   error
	hiddenGroups      map[string]bool
	hiddenGroupsErr   error
	diagnosticTools   []DiagnosticTool
	noDiagnosticTools bool
	runDiagnostic     func(ctx context.Context, tool string, devices []string) (Task, error)
	customDevices     []Device
}

// newTestSource answers a source over the test estate.
func newTestSource() *testSource {
	source := &testSource{tasks: testTasks()}
	source.facts = source.Devices

	return source
}

func (source *testSource) Now(context.Context) (time.Time, error) {
	return testNow, nil
}

func (source *testSource) Estate(context.Context) (Estate, error) {
	return Estate{Name: testEstateName}, nil
}

func (source *testSource) Devices(context.Context) ([]Device, error) {
	if source.customDevices != nil {
		return source.customDevices, nil
	}

	return testDevices(), nil
}

func (source *testSource) StagedGroups(context.Context) ([]string, error) {
	if source.stagedGroupsErr != nil {
		return nil, source.stagedGroupsErr
	}
	if source.stagedGroups != nil {
		return source.stagedGroups, nil
	}

	return []string{"edge"}, nil
}

func (source *testSource) GroupHasHiddenDevices(_ context.Context, group string) (bool, error) {
	if source.hiddenGroupsErr != nil {
		return false, source.hiddenGroupsErr
	}

	return source.hiddenGroups[group], nil
}

// testFacts answers what fact reads from every device of source, by name.
func testFacts[F any](ctx context.Context, source *testSource, fact func(*Device) F) (map[string]F, error) {
	devices, err := source.facts(ctx)
	if err != nil {
		return nil, err
	}

	facts := make(map[string]F, len(devices))
	for index := range devices {
		facts[devices[index].Name] = fact(&devices[index])
	}

	return facts, nil
}

func (source *testSource) InventoryHealth(ctx context.Context) (map[string]InventoryHealth, error) {
	return testFacts(ctx, source, func(device *Device) InventoryHealth {
		return InventoryHealth{
			Inventory: device.Inventory, HealthReported: device.HealthReported, Health: device.Health,
			Hardware: source.hardware,
		}
	})
}

func (source *testSource) InventoryHealthOf(ctx context.Context, name string) (InventoryHealth, error) {
	facts, err := source.InventoryHealth(ctx)

	return facts[name], err
}

func (source *testSource) LatestSamples(ctx context.Context) (map[string]LatestSample, error) {
	return testFacts(ctx, source, func(device *Device) LatestSample { return device.Latest })
}

// RelayGrants answers a grant nobody reported for a device whose test states
// none: a test says None for a device that refuses.
func (source *testSource) RelayGrants(ctx context.Context) (map[string]RelayGrant, error) {
	return testFacts(ctx, source, func(device *Device) RelayGrant {
		profile, granted := device.Connection.RelayProfile.Value()

		return RelayGrant{
			Reported:     device.Connection.RelayProfile != Fact[string]{},
			RelayGranted: granted, RelayProfile: profile,
		}
	})
}

// Assignments answers None for a group or a template no test states: this part
// knows every device, and a test of one nobody reported uses a double of its own.
func (source *testSource) Assignments(ctx context.Context) (map[string]Assignment, error) {
	known := func(name Fact[string]) Fact[string] {
		if name == (Fact[string]{}) {
			return None[string]()
		}

		return name
	}

	return testFacts(ctx, source, func(device *Device) Assignment {
		return Assignment{Group: known(device.Group), Template: known(device.Config.Template)}
	})
}

func (source *testSource) TreeViews(context.Context) ([]TreeView, error) {
	return []TreeView{}, nil
}

// SavedFilters answers three filters. The last one keeps the devices that do not
// run the newest version the estate reports, and is left out when no device
// reports one.
func (source *testSource) SavedFilters(ctx context.Context) ([]SavedFilter, error) {
	devices, err := source.facts(ctx)
	if err != nil {
		return nil, err
	}

	saved := []SavedFilter{
		{Name: "Needs attention", Filter: "state:degraded,down,offline,diverged"},
		{Name: "London edge", Filter: "site:lon role:edge"},
	}

	views := make([]DeviceView, len(devices))
	for index := range devices {
		views[index].Device = devices[index]
	}
	if versions := Versions(views); len(versions) > 0 {
		saved = append(saved, SavedFilter{Name: "Behind on software", Filter: fieldVersion + ":!" + versions[0]})
	}

	return saved, nil
}

func (*testSource) SaveFilter(context.Context, string, string) error {
	return opererr.Wrap(ErrPartNotAvailable, "Saved filters are not available in testSource.",
		"The test fixture does not persist saved filters.", "use a writable ViewsPart in tests")
}

func (*testSource) RenameFilter(_ context.Context, name, _ string) error {
	return opererr.Wrap(ErrObjectUnknown, "No saved filter is named "+name+".",
		"The test fixture does not persist saved filters.", "use a writable ViewsPart in tests")
}

func (*testSource) RemoveFilter(context.Context, string) error {
	return opererr.Wrap(ErrPartNotAvailable, "Saved filters are not available in testSource.",
		"The test fixture does not persist saved filters.", "use a writable ViewsPart in tests")
}

func (*testSource) SetDefaultFilter(context.Context, string) error {
	return opererr.Wrap(ErrPartNotAvailable, "Saved filters are not available in testSource.",
		"The test fixture does not persist saved filters.", "use a writable ViewsPart in tests")
}

// PendingChanges answers zero pending edits for the test fixture so shell
// rendering omits the pending bar unless a test overrides LabelEditPart.
func (*testSource) PendingChanges(context.Context) (int, error) {
	return 0, nil
}

func (source *testSource) Alarms(context.Context, string) (AlarmPage, error) {
	alarms := testAlarms()
	return AlarmPage{Alarms: alarms, Total: len(alarms), Shown: len(alarms)}, nil
}

func (source *testSource) Tasks(context.Context) (TasksAnswer, error) {
	running := 0
	byState := make(map[TaskState]int)
	for index := range source.tasks {
		if source.tasks[index].State.Active() {
			running++
		}
		byState[source.tasks[index].State]++
	}
	return TasksAnswer{Tasks: source.tasks, Total: len(source.tasks), Running: running, ByState: byState}, nil
}

// Task answers one task of the test estate, with no per-device result: the
// shell's task panel asks it of every row it lists.
func (source *testSource) Task(_ context.Context, id, _ string) (TaskDetail, error) {
	for index := range source.tasks {
		if source.tasks[index].ID == id {
			return TaskDetail{Task: source.tasks[index]}, nil
		}
	}

	return TaskDetail{}, opererr.Wrap(ErrObjectUnknown, "No task is named "+id+".",
		"The test estate keeps no such task.", "ask for a task of testTasks")
}

func (*testSource) CanCancelTask(context.Context) (bool, error) { return true, nil }

func (*testSource) CancelTask(context.Context, string) (Task, error) {
	return Task{}, partNotAvailable("Canceling a task")
}

func (*testSource) CanRetryTask(context.Context) (bool, error) { return true, nil }

func (*testSource) RetryTask(context.Context, string) (TaskActionResult, error) {
	return TaskActionResult{}, partNotAvailable("Retrying a task")
}

func (source *testSource) DiagnosticTools(context.Context) ([]DiagnosticTool, error) {
	if source.noDiagnosticTools {
		return nil, nil
	}
	if source.diagnosticTools != nil {
		return source.diagnosticTools, nil
	}

	return []DiagnosticTool{
		{ID: "system-version", Label: "Version", Command: "show version"},
		{ID: "system-health", Label: "Health", Command: "show health"},
	}, nil
}

func (source *testSource) RunDiagnostic(ctx context.Context, tool string, devices []string) (Task, error) {
	if source.runDiagnostic != nil {
		return source.runDiagnostic(ctx, tool, devices)
	}

	return Task{
		ID:        "T-test-diag",
		Kind:      "diagnostic",
		KindWords: "Diagnostic run",
		Actor:     testUser,
		Target:    tool,
		Devices:   append([]string(nil), devices...),
		State:     TaskStateRunning,
		CanCancel: true,
		Started:   testNow,
	}, nil
}

func (source *testSource) Subscribe(context.Context) (*Subscription, error) {
	return source.feed.Subscribe()
}

// testAddress parses the address of a fleet page, which MUST name one.
func testAddress(t *testing.T, target string) Address {
	t.Helper()

	parsed, err := url.Parse(target)
	require.NoError(t, err)

	address, err := ParseAddress(parsed)
	require.NoError(t, err, "the test address %s must name a page", target)

	return address
}

// testRequest builds the request of the page at target over the test estate,
// with a page registry of its own, which starts empty.
func testRequest(t *testing.T, target string) *PageRequest {
	t.Helper()

	request, err := NewPageRequest(context.Background(), partsOf(newTestSource()), testAddress(t, target), testUser)
	require.NoError(t, err)
	request.pages = &pageRegistry{}

	return request
}

// registerTestPage adds a page to a registry of a test. The global registry
// is never written by a test: a page family may hold the same kind and tab.
func registerTestPage(t *testing.T, registry *pageRegistry, page Page) {
	t.Helper()

	if registry.pages == nil {
		registry.pages = make(map[pageKey]Page)
	}
	registry.pages[pageKey{kind: page.Kind, tab: page.Tab}] = page
}

// sentencePage answers a page builder whose content is one sentence, drawn
// by the state hero, so a test finds the sentence in the answer.
func sentencePage(sentence string) PageBuilder {
	return func(context.Context, *PageRequest) (templ.Component, error) {
		return StateHero(StateHeroView{Kind: HeroNoData, Sentence: sentence}), nil
	}
}

// failingPage answers a page builder that fails with err.
func failingPage(err error) PageBuilder {
	return func(context.Context, *PageRequest) (templ.Component, error) {
		return nil, err
	}
}

// getFleet asks handler for target and answers the recorded response. header
// pairs are set on the request.
func getFleet(t *testing.T, handler http.Handler, target string, header ...string) *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	for index := 0; index+1 < len(header); index += 2 {
		request.Header.Set(header[index], header[index+1])
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	return recorder
}
