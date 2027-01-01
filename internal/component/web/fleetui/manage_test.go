package fleetui

import (
	"bytes"
	"context"
	"encoding/csv"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The configuration texts of the manage tests: the version before, the one
// the hub holds, and the device's own edit of a diverged device.
const (
	manageVersionOld    = "a3f9"
	manageVersionNew    = "b2c4"
	manageVersionDevice = "c71e"
	manageConfigOld     = "bgp {\n    peer core {\n        hold-time 90;\n    }\n}\n"
	manageConfigNew     = "bgp {\n    peer core {\n        hold-time 180;\n    }\n}\n"
	manageConfigDevice  = "bgp {\n    peer core {\n        hold-time 30;\n        passive;\n    }\n}\n"
	manageRolloutPaused = "edge-refresh"
	manageRolloutDone   = "core-timers"
	managePauseReason   = "Batch 2 crossed its failure threshold: 1 of 2 devices failed."
	manageSummaryNew    = "Raise the hold time to 180 seconds"
	manageSummaryOld    = "First configuration"
	manageSummaryStart  = "Start edge-refresh"
)

// manageSource is the test source of fixture_source_test.go, answering also
// the configuration, rollout, audit and administration questions.
type manageSource struct {
	*testSource
}

// newManageSource answers a manage source over the test estate.
func newManageSource() *manageSource {
	return &manageSource{testSource: newTestSource()}
}

func (source *manageSource) DeviceConfig(_ context.Context, device string) (DeviceConfig, error) {
	return DeviceConfig{Device: device, Version: manageVersionNew, Text: manageConfigNew}, nil
}

func (source *manageSource) ConfigVersions(context.Context, string) (ConfigVersions, error) {
	return ConfigVersions{Versions: []ConfigVersion{
		{Version: manageVersionNew, Current: true, At: testNow.Add(-time.Hour), Actor: "alice", Summary: manageSummaryNew, Result: ConfigVersionResultApplied, Readable: true},
		{Version: manageVersionOld, At: testNow.Add(-48 * time.Hour), Actor: "bob", Summary: manageSummaryOld, Result: ConfigVersionResultApplied, Readable: true},
	}}, nil
}

func (source *manageSource) ConfigVersion(_ context.Context, device, version string) (VersionDetail, error) {
	switch version {
	case manageVersionNew:
		return VersionDetail{
			Version:         ConfigVersion{Version: manageVersionNew, Current: true, At: testNow.Add(-time.Hour), Actor: "alice", Summary: manageSummaryNew, Result: ConfigVersionResultApplied, Readable: true},
			PreviousVersion: manageVersionOld,
			Text:            manageConfigNew,
			Changes:         []ConfigChange{{Path: "bgp peer core hold-time", Kind: DiffChanged, Old: "90", New: "180"}},
		}, nil
	case manageVersionOld:
		return VersionDetail{
			Version: ConfigVersion{Version: manageVersionOld, At: testNow.Add(-48 * time.Hour), Actor: "bob", Summary: manageSummaryOld, Result: ConfigVersionResultApplied, Readable: true},
			Text:    manageConfigOld,
		}, nil
	}

	return VersionDetail{}, versionUnknown(device, version)
}

func (source *manageSource) Divergence(_ context.Context, device string) (Divergence, error) {
	if device != rsAms01 {
		return Divergence{}, DeviceUnknownError(device)
	}

	return Divergence{
		Device: rsAms01, HubVersion: manageVersionOld, DeviceVersion: manageVersionDevice,
		Changes:  Given(3),
		EditedAt: time.Date(2026, 11, 18, 2, 14, 0, 0, time.UTC),
		Diff: []ConfigChange{
			{Path: "bgp peer core hold-time", Kind: DiffChanged, Old: "90", New: "30"},
			{Path: "bgp peer core passive", Kind: DiffAdded},
		},
	}, nil
}

func (source *manageSource) Rollouts(context.Context) ([]Rollout, error) {
	return []Rollout{manageRollout(manageRolloutPaused), manageRollout(manageRolloutDone)}, nil
}

// manageRollout answers one of the two rollouts of the tests.
func manageRollout(name string) Rollout {
	if name == manageRolloutPaused {
		return Rollout{
			Name: name, Target: "role:edge", State: RolloutStatePaused, Actor: "alice",
			Started: testNow.Add(-2 * time.Hour), BatchesTotal: 3, BatchesDone: 1, DevicesTotal: 3, DevicesDone: 1,
			PauseReason: managePauseReason,
		}
	}

	return Rollout{
		Name: name, Target: "role:core", State: RolloutStateComplete, Actor: "bob",
		Started: testNow.Add(-24 * time.Hour), BatchesTotal: 1, BatchesDone: 1, DevicesTotal: 1, DevicesDone: 1,
	}
}

func (source *manageSource) Rollout(_ context.Context, name string) (RolloutDetail, error) {
	if name == manageRolloutDone {
		return RolloutDetail{
			Rollout: manageRollout(name),
			Batches: []RolloutBatch{{Number: 1, State: RolloutStateComplete}},
			Devices: []RolloutDevice{{Device: coreLon01, Batch: 1, Result: RolloutResultApplied, Answer: "commit 7", Answered: true, At: testNow.Add(-23 * time.Hour)}},
		}, nil
	}
	if name != manageRolloutPaused {
		return RolloutDetail{}, DeviceUnknownError(name)
	}

	return RolloutDetail{
		Rollout: manageRollout(name),
		Batches: []RolloutBatch{
			{Number: 1, State: RolloutStateComplete}, {Number: 2, State: RolloutStatePaused}, {Number: 3, State: RolloutStatePending},
		},
		Devices: []RolloutDevice{
			{Device: edgeLon01, Batch: 1, Result: RolloutResultApplied, Answer: "commit 12", Answered: true, At: testNow.Add(-time.Hour)},
			{Device: cpe0113, Batch: 2, Result: RolloutResultRejected, Answer: "commit refused: unknown leaf", Answered: true, At: testNow.Add(-30 * time.Minute)},
			{Device: edgeLon02, Batch: 3, Result: RolloutResultWaiting},
		},
		PauseDevices: []string{cpe0113},
	}, nil
}

func (source *manageSource) AuditEntries(context.Context, AuditQuery) (AuditPage, error) {
	return AuditPage{Entries: []AuditEntry{
		{ID: "A-3", At: testNow.Add(-time.Hour), Actor: "alice", Event: "config-push", Target: edgeLon01, Devices: 1, Result: AuditResultSucceeded, Summary: manageSummaryNew, TaskID: "T-1"},
		{ID: "A-2", At: testNow.Add(-3 * time.Hour), Actor: "bob", Event: "rollout-start", Target: "role:edge", Devices: 3, Result: AuditResultStarted, Summary: manageSummaryStart},
		{ID: "A-1", At: testNow.Add(-48 * time.Hour), Actor: "bob", Event: "config-push", Target: edgeLon01, Devices: 1, Result: AuditResultSucceeded, Summary: manageSummaryOld},
	}}, nil
}

func (source *manageSource) Templates(context.Context) ([]Template, error) {
	return []Template{{Name: "edge-base", Groups: []string{"edge"}, Devices: 2, Changed: testNow.Add(-24 * time.Hour), Actor: "alice"}}, nil
}

func (source *manageSource) AccessProfiles(context.Context) ([]AccessProfile, error) {
	all := AccessGrant{Scope: AccessScopeAll}
	none := AccessGrant{Scope: AccessScopeNone}

	return []AccessProfile{
		{Name: "admin", FleetMode: all, Console: all, Diagnostics: all, ConfigPush: all, Rollouts: all},
		{Name: "viewer", FleetMode: all, Console: none, Diagnostics: none, ConfigPush: none, Rollouts: none},
	}, nil
}

func (source *manageSource) Settings(context.Context) (Settings, error) {
	return Settings{
		OfflineAlarmDelay:   Given(7 * 24 * time.Hour),
		CPUAlarmPercent:     Given(90.0),
		MemoryAlarmPercent:  Given(90.0),
		StorageAlarmPercent: Given(90.0),
		ResourceAlarmDelay:  Given(5 * time.Minute),
		FinishedTasksKept:   Given(13),
		EventStreamsMax:     Given(64),
	}, nil
}

func (source *manageSource) HistoryUsage(context.Context) (HistoryUsage, error) {
	return HistoryUsage{
		Retention: 30 * 24 * time.Hour, SizeBytes: 512 << 20, CapBytes: 2 << 30, WholeHub: true, Oldest: testNow.Add(-30 * 24 * time.Hour),
		Largest: []HistoryDeviceUsage{{Device: edgeLon01, SizeBytes: 64 << 20}},
	}, nil
}

func (source *manageSource) SavedFilters(context.Context) ([]SavedFilter, error) {
	return []SavedFilter{{Name: "London edges", Filter: "site:lon role:edge", Default: true}}, nil
}

// manageHandler answers the page handler over the manage source, with the
// pages this build registered.
func manageHandler() *fleetHandler {
	return &fleetHandler{source: partsOf(newManageSource()), pages: &registeredPages}
}

// manageRequest builds the request of the page at target over the manage
// source.
func manageRequest(t *testing.T, target string) *PageRequest {
	t.Helper()

	request, err := NewPageRequest(context.Background(), partsOf(newManageSource()), testAddress(t, target), testUser)
	require.NoError(t, err)

	return request
}

// manageBody asks the page handler for target and answers the body, which
// MUST come with 200.
func manageBody(t *testing.T, target string) string {
	t.Helper()

	recorder := getFleet(t, manageHandler(), target)
	require.Equal(t, http.StatusOK, recorder.Code, "page %s", target)

	return recorder.Body.String()
}

// TestManageConfigTabShowsStateAndHistory asks for an in-sync device's
// Config tab.
//
// VALIDATES: the state line, the configuration text and the history table
// with every version the hub holds.
// PREVENTS: a Config tab that renders the shell with an empty content.
func TestManageConfigTabShowsStateAndHistory(t *testing.T) {
	body := manageBody(t, "/fleet/device/"+edgeLon01+"/config/")

	assert.Contains(t, body, ConfigStateInSync.String())
	assert.Contains(t, body, "hold-time 180;")
	assert.Contains(t, body, manageSummaryNew)
	assert.Contains(t, body, manageSummaryOld)
	assert.Contains(t, body, "Roll back to this version")
}

// TestManageDivergenceRestoreWaitsForTheDiff builds the divergence of a
// diverged device with and without the opened difference.
//
// VALIDATES: AC-3 -- the banner, the diff with the hub on the left, and the
// destructive resolution disabled until the address carries the opened
// divergence row.
// PREVENTS: a control that discards the device's edit before anyone saw it.
func TestManageDivergenceRestoreWaitsForTheDiff(t *testing.T) {
	path := "/fleet/device/" + rsAms01 + "/config/"
	assert.Contains(t, manageBody(t, path), rsAms01+" was edited locally while out of the fleet")

	source := newManageSource()
	divergence, err := source.Divergence(context.Background(), rsAms01)
	require.NoError(t, err)

	closed := divergenceView(manageRequest(t, path), &divergence)
	assert.True(t, closed.Restore.Disabled, "restore is offered before the diff was opened")
	assert.NotEmpty(t, closed.Restore.Reason)
	assert.False(t, closed.Keep.Disabled)
	assert.Empty(t, closed.Diff.Rows)

	opened := divergenceView(manageRequest(t, path+"?sub="+divergenceSub), &divergence)
	assert.False(t, opened.Restore.Disabled)
	require.NotNil(t, opened.Restore.Confirm)
	assert.Equal(t, rsAms01, opened.Restore.Confirm.Expect)
	assert.Contains(t, opened.Diff.LeftTitle, manageVersionOld)
	assert.Contains(t, opened.Diff.RightTitle, manageVersionDevice)
	assert.NotEmpty(t, opened.Diff.Rows)
}

// TestManageOfflineConfigIsReadOnly asks for an offline device's Config tab.
//
// VALIDATES: AC-2 -- the banner says why the configuration is read-only and
// when the device was last seen, Edit is disabled with the reason, and the
// history stays readable.
// PREVENTS: an editor offered for a device the hub cannot reach.
func TestManageOfflineConfigIsReadOnly(t *testing.T) {
	body := manageBody(t, "/fleet/device/"+coreAms01+"/config/")

	assert.Contains(t, body, coreAms01+" is offline, so its configuration is read-only.")
	assert.Contains(t, body, "6 days ago")
	assert.Contains(t, body, "the hub cannot change its configuration until it connects again")
	assert.Contains(t, body, manageSummaryOld)
}

// TestManageRolloutsTableListsBoth asks for the estate's Rollouts tab.
//
// VALIDATES: the table lists both rollouts with their state words.
// PREVENTS: a table that drops a finished rollout.
func TestManageRolloutsTableListsBoth(t *testing.T) {
	body := manageBody(t, "/fleet/estate/rollouts/")

	assert.Contains(t, body, manageRolloutPaused)
	assert.Contains(t, body, manageRolloutDone)
	assert.Contains(t, body, RolloutStatePaused.String())
	assert.Contains(t, body, RolloutStateComplete.String())
	assert.Contains(t, body, "2 of 2 rollouts")
}

// TestManagePausedRolloutNamesTheCause asks for the paused rollout's page.
//
// VALIDATES: AC-5 -- the page states why it paused, links the device that
// caused it, and offers Resume and Abort.
// PREVENTS: a paused rollout whose reason the operator must look for.
func TestManagePausedRolloutNamesTheCause(t *testing.T) {
	body := manageBody(t, "/fleet/estate/rollouts/?id="+manageRolloutPaused)

	assert.Contains(t, body, "Batch 2 crossed its failure threshold")
	assert.Contains(t, body, "/fleet/device/"+cpe0113+"/dashboard/")
	assert.Contains(t, body, "Resume")
	assert.Contains(t, body, "Abort")
}

// TestManageRolloutPreviewCounts resolves two targets over the test estate.
//
// VALIDATES: AC-4 -- the connected count a target changes, the offline count
// it skips, and the batches of the connected devices.
// PREVENTS: a rollout that counts an offline device it cannot change.
func TestManageRolloutPreviewCounts(t *testing.T) {
	ams, err := rolloutPreview(testViews(), "site:ams", 50)
	require.NoError(t, err)
	assert.Equal(t, 1, ams.Connected)
	assert.Equal(t, 1, ams.Offline)
	require.Len(t, ams.Batches, 1)
	assert.Equal(t, rsAms01, ams.Batches[0].Devices)

	estate, err := rolloutPreview(testViews(), "", 50)
	require.NoError(t, err)
	assert.Equal(t, 6, estate.Connected)
	assert.Equal(t, 1, estate.Offline)
	assert.Len(t, estate.Batches, 2)
}

// TestManageAuditFilterNarrows asks for the audit page with a filter.
//
// VALIDATES: AC-6 -- exactly the matching entries, from the address.
// PREVENTS: a filter the audit page ignores.
func TestManageAuditFilterNarrows(t *testing.T) {
	body := manageBody(t, "/fleet/admin/audit/?q=actor%3Abob")

	assert.Contains(t, body, manageSummaryStart)
	assert.Contains(t, body, manageSummaryOld)
	assert.NotContains(t, body, manageSummaryNew)
	assert.Contains(t, body, "2 of 3 entries")
}

// TestManageAuditExportCSV asks the export for the filtered entries as CSV.
//
// VALIDATES: AC-6 -- the export has its content type, a header row, and the
// filtered entries newest first.
// PREVENTS: an export of the whole trail under a filtered page.
func TestManageAuditExportCSV(t *testing.T) {
	recorder := getFleet(t, newAuditExportHandler(partsOf(newManageSource())), AuditExportPath+"?format=csv&q=actor%3Abob")
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "text/csv; charset=utf-8", recorder.Header().Get("Content-Type"))

	records, err := csv.NewReader(strings.NewReader(recorder.Body.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 3)
	assert.Equal(t, auditColumns, records[0])
	assert.Equal(t, "A-2", records[1][0])
	assert.Equal(t, "A-1", records[2][0])
}

// TestManageAuditExportCSVRunsNoFormula exports entries whose text starts a
// spreadsheet formula.
//
// VALIDATES: each cell that starts with = + - @, a tab or a carriage return
// is written as text, prefixed with a single quote; other cells are kept as
// they are.
// PREVENTS: CSV injection, where a summary a device or an operator wrote
// runs as a formula on the machine of whoever opens the export.
func TestManageAuditExportCSVRunsNoFormula(t *testing.T) {
	entries := []AuditEntry{{
		ID: "A-9", At: testNow, Actor: "@bob", Event: "+event", Target: "-target",
		Devices: 1, Result: AuditResultSucceeded, Summary: `=HYPERLINK("http://example.com","x")`, TaskID: "\tT-1",
	}, {
		ID: "A-8", At: testNow, Actor: "alice", Event: "config-push", Target: edgeLon01,
		Devices: 1, Result: AuditResultSucceeded, Summary: "\rcarried", TaskID: "T-2",
	}}

	var body bytes.Buffer
	require.NoError(t, writeAuditCSV(&body, entries))

	records, err := csv.NewReader(&body).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 3)
	assert.Equal(t, "'@bob", records[1][2])
	assert.Equal(t, "'+event", records[1][3])
	assert.Equal(t, "'-target", records[1][4])
	assert.Equal(t, `'=HYPERLINK("http://example.com","x")`, records[1][7])
	assert.Equal(t, "'\tT-1", records[1][8])
	assert.Equal(t, "alice", records[2][2], "a cell that starts no formula is kept")
	assert.Equal(t, "'\rcarried", records[2][7])
}

// TestManageAdminPagesAnswer asks for every administration page of the
// family.
//
// VALIDATES: each page answers 200 with its table's own content.
// PREVENTS: an administration page that is registered and fails to build.
func TestManageAdminPagesAnswer(t *testing.T) {
	pages := map[string]string{
		tabAdminDevices:   "Declared devices",
		tabAdminLabels:    "route-server",
		tabAdminTreeViews: "Levels, in order",
		tabAdminFilters:   "London edges",
		tabAdminTemplates: "edge-base",
		tabAdminAccess:    "Relayed diagnostics",
		tabAdminHistory:   "Devices using most",
		tabAdminSettings:  "Offline alarm delay",
		tabAdminAudit:     "Audit trail",
	}
	for tab, content := range pages {
		t.Run(tab, func(t *testing.T) {
			assert.Contains(t, manageBody(t, "/fleet/admin/"+tab+"/"), content)
		})
	}
}

// usageHistory is a history part that answers one usage.
type usageHistory struct {
	HistoryPart
	usage HistoryUsage
}

func (part usageHistory) HistoryUsage(context.Context) (HistoryUsage, error) {
	return part.usage, nil
}

// historyPageBody answers the History page over a part that answers usage.
func historyPageBody(t *testing.T, usage HistoryUsage) string {
	t.Helper()

	parts := partsOf(newManageSource())
	parts.HistoryPart = usageHistory{usage: usage}
	recorder := getFleet(t, &fleetHandler{source: parts, pages: &registeredPages}, "/fleet/admin/history/")
	require.Equal(t, http.StatusOK, recorder.Code)

	return recorder.Body.String()
}

// TestManageHistoryWithoutASample asks for the History page of a hub that holds
// no sample.
//
// VALIDATES: AC-9 -- the page says that there is no sample, beside the size
// against the cap of the whole hub.
// PREVENTS: "Oldest sample" as an age counted from year 1.
func TestManageHistoryWithoutASample(t *testing.T) {
	body := historyPageBody(t, HistoryUsage{Retention: 7 * 24 * time.Hour, CapBytes: 2 << 30, WholeHub: true})

	assert.Contains(t, body, ">No sample yet<")
	assert.Contains(t, body, ">0.0 B of 2.0 GiB<")
	assert.NotContains(t, body, "0001-01-01")
}

// TestManageHistoryOfSomeDevices asks for the History page as an account that
// reads some devices only.
//
// VALIDATES: AC-9 -- the page shows the size alone, with no cap and no bar, and
// says that the figures are of the account's devices.
// PREVENTS: the account's own bytes against a cap of 0, and a partial total
// called the total of the hub.
func TestManageHistoryOfSomeDevices(t *testing.T) {
	body := historyPageBody(t, HistoryUsage{
		Retention: 7 * 24 * time.Hour, SizeBytes: 96 << 20, Oldest: testNow.Add(-time.Hour),
		Largest: []HistoryDeviceUsage{{Device: edgeLon01, SizeBytes: 64 << 20}},
	})

	assert.Contains(t, body, ">96.0 MiB<")
	assert.Contains(t, body, historyCoversDevices)
	assert.NotContains(t, body, "of 0.0 B")
	assert.NotContains(t, body, "History size against its cap")
	assert.NotContains(t, body, "of the whole hub")

	body = historyPageBody(t, HistoryUsage{Retention: 7 * 24 * time.Hour})
	assert.Contains(t, body, "The history holds no sample of a device this account can read.")
}

// TestManageHistoryOfTheWholeHub asks for the History page as an account that
// sees the whole hub.
//
// VALIDATES: AC-9 -- the page shows the size against the cap, in words and as a
// bar, and says that the figures are of the whole hub.
// PREVENTS: a total with nothing that says what it covers, and a size hidden
// behind its own bar.
func TestManageHistoryOfTheWholeHub(t *testing.T) {
	body := manageBody(t, "/fleet/admin/history/")

	assert.Contains(t, body, ">512.0 MiB of 2.0 GiB<")
	assert.Contains(t, body, "History size against its cap 25%")
	assert.Contains(t, body, historyCoversHub)
	assert.NotContains(t, body, historyCoversDevices)
}

// TestManageDeviceJoinHidesTheSecret asks for the panel of a device being
// added.
//
// VALIDATES: AC-8 -- the panel shows the block the device needs to join, and
// the secret only as a placeholder.
// PREVENTS: a secret shown again once it is set.
func TestManageDeviceJoinHidesTheSecret(t *testing.T) {
	body := manageBody(t, "/fleet/admin/devices/?id=edge-new-01")

	assert.Contains(t, body, "client edge-new-01 {")
	assert.Contains(t, body, "the secret set for edge-new-01 on the hub")
}

// TestManageActionAnswersThePrototypeToast posts a roll back to the manage
// action.
//
// VALIDATES: an action answers the out-of-band toast that names it, and an
// action nobody declared answers an error toast.
// PREVENTS: an action that looks done in a prototype that changes nothing.
func TestManageActionAnswersThePrototypeToast(t *testing.T) {
	target := actionPath + manageActionName + "/device/" + edgeLon01 + "/config/"

	done := postAction(t, newManageSource(), target, url.Values{paramItem: {"rollback" + manageActionSep + edgeLon01}})
	assert.Contains(t, done, prototypeNothing)
	assert.Contains(t, done, "hx-swap-oob")
	assert.Contains(t, done, "Roll back to this version on "+edgeLon01)

	unknown := postAction(t, newManageSource(), target, url.Values{paramItem: {"explode" + manageActionSep + "all"}})
	assert.Contains(t, unknown, "has no action named")
}

// TestManageDiffLines diffs two short texts.
//
// VALIDATES: common lines are same, a replaced line is changed, an extra
// line is added, each with its line numbers.
// PREVENTS: a diff that misaligns the two columns.
func TestManageDiffLines(t *testing.T) {
	rows := DiffLines("a\nb\nc\n", "a\nx\nc\nd\n")

	require.Len(t, rows, 4)
	assert.Equal(t, DiffRowView{Left: "a", Right: "a", LeftNumber: 1, RightNumber: 1, Kind: DiffSame}, rows[0])
	assert.Equal(t, DiffRowView{Left: "b", Right: "x", LeftNumber: 2, RightNumber: 2, Kind: DiffChanged}, rows[1])
	assert.Equal(t, DiffRowView{Left: "c", Right: "c", LeftNumber: 3, RightNumber: 3, Kind: DiffSame}, rows[2])
	assert.Equal(t, DiffRowView{Right: "d", RightNumber: 4, Kind: DiffAdded}, rows[3])
}

// TestManageActionQuotesAtMostAnEcho posts a manage action item whose key
// and target are far longer than a toast quotes.
//
// VALIDATES: the toast quotes the key and the target cut by echoText.
// PREVENTS: a toast that echoes the whole posted item.
func TestManageActionQuotesAtMostAnEcho(t *testing.T) {
	long := strings.Repeat("x", 4096)
	echo := strings.Repeat("x", echoMax) + echoEllipsis

	request := manageRequest(t, "/fleet/estate/rollouts/?sub="+newRolloutSub)

	unknown, err := manageActionAnswer(t.Context(), request, url.Values{paramItem: {long}})
	require.NoError(t, err)
	assert.Contains(t, unknown.Message, echo)
	assert.Less(t, len(unknown.Message), 200)

	for _, key := range slices.Sorted(maps.Keys(manageActions)) {
		if key == "rename-filter" {
			_, err := manageActionAnswer(t.Context(), request, url.Values{
				paramItem: {key + manageActionSep + long},
				"name":    {long},
			})
			require.ErrorIs(t, err, ErrObjectUnknown)
			assert.Contains(t, err.Error(), echo)
			assert.NotContains(t, err.Error(), echo[:echoMax]+"x")
			continue
		}
		known, err := manageActionAnswer(t.Context(), request, url.Values{paramItem: {key + manageActionSep + long}})
		require.NoError(t, err, "action %s", key)
		assert.Contains(t, known.Detail, echo, "action %s", key)
		assert.NotContains(t, known.Detail, echo[:echoMax]+"x", "action %s", key)
	}
}

// unknownDivergenceSource reports a divergence whose count and diff the hub
// could not compute, and a version whose detail cannot be shown.
type unknownDivergenceSource struct {
	*manageSource
}

func (source *unknownDivergenceSource) Divergence(_ context.Context, device string) (Divergence, error) {
	if device != rsAms01 {
		return Divergence{}, DeviceUnknownError(device)
	}

	return Divergence{
		Device:          rsAms01,
		HubVersion:      manageVersionOld,
		DeviceVersion:   manageVersionDevice,
		DiffUnavailable: "The stored configuration could not be parsed.",
	}, nil
}

func (source *unknownDivergenceSource) ConfigVersions(context.Context, string) (ConfigVersions, error) {
	return ConfigVersions{Versions: []ConfigVersion{
		{Version: manageVersionNew, Current: true, Summary: manageSummaryNew, Result: ConfigVersionResultNotFetched},
		{Version: manageVersionOld, Summary: manageSummaryOld, Result: ConfigVersionResultApplied},
	}}, nil
}

func (source *unknownDivergenceSource) ConfigVersion(_ context.Context, device, version string) (VersionDetail, error) {
	if version != manageVersionNew {
		return VersionDetail{}, versionUnknown(device, version)
	}

	return VersionDetail{
		Version:         ConfigVersion{Version: manageVersionNew, Current: true, Summary: manageSummaryNew, Result: ConfigVersionResultNotFetched},
		PreviousVersion: manageVersionOld,
		Unavailable:     "The version exceeds 1 MiB and is not shown.",
	}, nil
}

func (source *unknownDivergenceSource) AccessProfiles(context.Context) ([]AccessProfile, error) {
	return []AccessProfile{
		{
			Name:        "ops-subset",
			FleetMode:   AccessGrant{Scope: AccessScopeAll},
			Console:     AccessGrant{Scope: AccessScopeNotAvailable},
			Diagnostics: AccessGrant{Scope: AccessScopeSome, Devices: 3},
			ConfigPush:  AccessGrant{Scope: AccessScopeSome, Devices: 2},
			Rollouts:    AccessGrant{Scope: AccessScopeNone},
		},
	}, nil
}

// TestManagePartUnrecordedAndScopedAnswers verifies AC-16 and AC-20 behaviors
// added with WP 3e: unknown divergence counts never render as zero, unavailable
// diffs keep Restore disabled and surface the hub's reason, unrecorded actors
// and times render "Not recorded", and access cells distinguish all four
// scopes.
func TestManagePartUnrecordedAndScopedAnswers(t *testing.T) {
	src := &unknownDivergenceSource{manageSource: newManageSource()}
	handler := &fleetHandler{source: partsOf(src), pages: &registeredPages}

	// Unanswered Changes never reads as zero; unavailable diff disables Restore
	// even after opening the divergence view.
	configClosed := manageBodyOver(t, handler, "/fleet/device/"+rsAms01+"/config/")
	assert.Contains(t, configClosed, "The number of changes is not known.")
	assert.NotContains(t, configClosed, "0 changes")
	assert.Contains(t, configClosed, "The stored configuration could not be parsed.")

	configOpened := manageBodyOver(t, handler, "/fleet/device/"+rsAms01+"/config/?sub="+divergenceSub)
	assert.Contains(t, configOpened, "The stored configuration could not be parsed.")
	openedReq, err := NewPageRequest(t.Context(), partsOf(src), testAddress(t, "/fleet/device/"+rsAms01+"/config/?sub="+divergenceSub), testUser)
	require.NoError(t, err)
	div, err := src.Divergence(t.Context(), rsAms01)
	require.NoError(t, err)
	openedView := divergenceView(openedReq, &div)
	assert.True(t, openedView.Restore.Disabled)
	assert.Contains(t, openedView.Restore.Reason, "cannot be shown")

	// Device dashboard card uses the same non-zero wording.
	dash := manageBodyOver(t, handler, "/fleet/device/"+rsAms01+"/dashboard/")
	assert.Contains(t, dash, "The number of changes is not known.")
	assert.NotContains(t, dash, "0 change")

	// Unrecorded actor/time in version table and side panel, plus unavailable
	// version diff reason.
	assert.Contains(t, configClosed, "Not recorded")
	versionPanel := manageBodyOver(t, handler, "/fleet/device/"+rsAms01+"/config/?id="+manageVersionNew)
	assert.Contains(t, versionPanel, "Not recorded")
	assert.Contains(t, versionPanel, "The version exceeds 1 MiB and is not shown.")

	// Access table scopes: Every device, Some devices (N), No device, Not available.
	accessBody := manageBodyOver(t, handler, "/fleet/admin/"+tabAdminAccess+"/")
	assert.Contains(t, accessBody, "Every device")
	assert.Contains(t, accessBody, "Some devices (3)")
	assert.Contains(t, accessBody, "Some devices (2)")
	assert.Contains(t, accessBody, "No device")
	assert.Contains(t, accessBody, wordNotAvailable)
}

func manageBodyOver(t *testing.T, handler *fleetHandler, target string) string {
	t.Helper()

	recorder := getFleet(t, handler, target)
	require.Equal(t, http.StatusOK, recorder.Code, "page %s", target)

	return recorder.Body.String()
}
