// VALIDATES: spec-fleet-3 AC-7, AC-8, AC-9, AC-10, AC-16, and operator error
// handling for show fleet audit.
// Exercises YANG/command registration (ShapeTab, columns, command-owned pipe
// filters, Tab completion), pipe validation refusals, newest-first ordering,
// device/type/inclusive since+until filtering, generic pipe composition, and
// fail-closed per-device RBAC authorization through a real ManagedServer and
// pluginserver.Dispatcher.
// PREVENTS: missing command or pipe registration, invalid filter inputs
// returning empty slices instead of operator refusals, inclusive time boundary
// off-by-one bugs, nil JSON row slices, or unauthorized callers probing denied
// devices.

package managed

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	testAuditDeviceEdge = "edge-01"
	testAuditDeviceCore = "core-01"
)

func startAuditCommandsServer(
	t *testing.T,
	clk clock.Clock,
	clients ...string,
) (*managedhub.ManagedServer, string) {
	t.Helper()
	root := testRoot(t)
	installCA(t, root)
	secrets := make(map[string]string, len(clients))
	for _, name := range clients {
		secrets[name] = testHubToken
	}
	cfg := managedhub.ManagedServerConfig{
		Authority: root,
		Clock:     clk,
		Listeners: []managedhub.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: secrets,
		}},
		ReadConfig: func(name string) ([]byte, error) { return []byte("router-id " + name + "\n"), nil },
	}
	srv, err := managedhub.NewManagedServer(cfg)
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)
	return srv, srv.Addrs()[0].String()
}

func buildAuditScopeTestStore() *authz.Store {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "edge-audit-only",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet audit($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
	})
	store.AssignProfiles("edge-op", []string{"edge-audit-only"})
	return store
}

// TestFleetAuditCommandRegistrationAndCompletion verifies that show fleet audit
// registers ShapeTab, its envelope and row column orders, its limit, first
// and count operations with the seven limit keys, and Tab completion suggestions.
//
// VALIDATES: spec-fleet-3 AC-7, AC-8, AC-9, AC-10 command surface registration.
// PREVENTS: missing shape, column, or pipe filter registration.
func TestFleetAuditCommandRegistrationAndCompletion(t *testing.T) {
	shape, ok := command.ShapeForCommand(fleetAuditPath)
	require.True(t, ok)
	assert.Equal(t, command.ShapeTab, shape)

	cols := command.ColumnsForCommand(fleetAuditPath)
	require.Len(t, cols, 2)
	assert.Equal(t, command.ColumnOrder{"has-more", "cursor", "entries"}, cols[0])
	assert.Equal(t, command.ColumnOrder{
		"seq", "event-time", "receipt-time", "type", "device", "actor", "surface",
		"outcome", "version", "previous-version", "diagnostic-code", "summary", "metadata",
	}, cols[1])

	filters := command.PipeFiltersForCommand(fleetAuditPath)
	require.Len(t, filters, 3)
	filterArgs := make(map[string]command.PipeArgKind, len(filters))
	var limitKeys []string
	for _, f := range filters {
		filterArgs[f.Name] = f.Argument
		assert.NotEmpty(t, f.Description, f.Name)
		if f.Name == pipeOpLimit {
			limitKeys = f.Keys
		}
	}
	assert.Equal(t, map[string]command.PipeArgKind{
		pipeOpLimit: command.ArgText,
		pipeOpFirst: command.ArgCount,
		pipeOpCount: command.ArgNone,
	}, filterArgs)
	assert.Equal(t, []string{
		pipeOpActor, pipeOpCursor, pipeOpDevice, pipeOpOutcome, pipeOpSince, pipeOpTask, pipeOpType, pipeOpUntil,
	}, limitKeys)

	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	completer := command.NewTreeCompleter(configyang.BuildCommandTree(schema))
	for _, tc := range []struct {
		line string
		want []string
	}{
		{fleetAuditPath + " | lim", []string{"limit"}},
		{fleetAuditPath + " | limit ", []string{"actor", "cursor", "device", "outcome", "since", "task", "type", "until"}},
		{fleetAuditPath + " | limit outcome ", []string{"denied", "error", "holding", "rejected", "success"}},
		{fleetAuditPath + " | act", nil},
		{fleetAuditPath + " | outc", nil},
		{fleetAuditPath + " | dev", nil},
		{fleetAuditPath + " | typ", nil},
		{fleetAuditPath + " | sin", nil},
		{fleetAuditPath + " | unt", nil},
	} {
		var got []string
		for _, s := range completer.Complete(tc.line) {
			got = append(got, s.Text)
		}
		assert.Equal(t, tc.want, got, tc.line)
	}
}

// TestShowFleetAuditNotServingRefusal verifies that show fleet audit returns a
// structured operator error naming ze show doctor when no managed server runs.
//
// VALIDATES: operator refusal contract when the hub is not serving.
// PREVENTS: nil-pointer panics or silent empty responses when not serving.
func TestShowFleetAuditNotServingRefusal(t *testing.T) {
	server := registryDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server}

	resp, err := dispatchWithContext(t, server, ctx, fleetAuditPath)
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "unable to read fleet audit log")
	assert.Contains(t, resp.Error, exampleShowDoctor)
}

// TestShowFleetAuditPipeValidationRefusals verifies that malformed timestamps,
// conflicting device/type filters, duplicate time bounds, reversed intervals,
// invalid event types, and unknown pipe operations are refused with operator
// errors.
//
// VALIDATES: spec-fleet-3 query validation contract.
// PREVENTS: invalid filters silently returning empty slices.
func TestShowFleetAuditPipeValidationRefusals(t *testing.T) {
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	startAuditCommandsServer(t, newTestStepClock(base), testAuditDeviceEdge, testAuditDeviceCore)
	server := registryDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server}

	refusals := []struct {
		line string
		want string
	}{
		{fleetAuditPath + " | limit device edge-01 | limit device core-01", "conflicting fleet audit device filters"},
		{fleetAuditPath + " | limit type config.fetch | limit type config.ack", "conflicting fleet audit type filters"},
		{fleetAuditPath + " | limit type notdotted", "invalid fleet audit event type in | limit type"},
		{fleetAuditPath + " | limit type Bad.Case", "invalid fleet audit event type in | limit type"},
		{fleetAuditPath + " | limit since not-a-timestamp", "invalid RFC 3339 timestamp in | limit since"},
		{fleetAuditPath + " | limit until 2026-99-99", "invalid RFC 3339 timestamp in | limit until"},
		{fleetAuditPath + " | limit since 2026-11-28T00:00:00Z | limit since 2026-11-28T01:00:00Z", "cannot specify since more than once"},
		{fleetAuditPath + " | limit until 2026-11-28T02:00:00Z | limit until 2026-11-28T03:00:00Z", "cannot specify until more than once"},
		{fleetAuditPath + " | limit since 2026-11-28T05:00:00Z | limit until 2026-11-28T04:00:00Z", "reversed fleet audit time range"},
		{fleetAuditPath + " | device edge-01", "unknown pipe"},
	}
	for _, tc := range refusals {
		resp, err := dispatchWithContext(t, server, ctx, tc.line)
		if err != nil {
			assert.Contains(t, err.Error(), tc.want, tc.line)
			continue
		}
		require.NotNil(t, resp, tc.line)
		require.Equal(t, plugin.StatusError, resp.Status, tc.line)
		assert.Contains(t, resp.Error, tc.want, tc.line)
	}

	directCases := []struct {
		name string
		ops  []command.PipeOperation
		want string
	}{
		{
			name: "unknown pipe op",
			ops:  []command.PipeOperation{{Name: "bogus", Args: []string{"x"}}},
			want: "unknown fleet audit pipe operation bogus",
		},
		{
			name: "unknown limit key",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"bogus", "x"}}},
			want: "unknown limit key bogus",
		},
		{
			name: "missing device arg",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpDevice}}},
			want: "pipe filter limit requires <key> <value>",
		},
		{
			name: "empty type arg",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpType, "   "}}},
			want: "pipe filter limit requires a non-empty key and value",
		},
		{
			name: "empty since arg",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpSince, ""}}},
			want: "pipe filter limit requires a non-empty key and value",
		},
		{
			name: "empty until arg",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpUntil, " "}}},
			want: "pipe filter limit requires a non-empty key and value",
		},
	}
	for _, tc := range directCases {
		var args command.ValidatedArgs
		args = args.WithPipeOperations(tc.ops)
		resp, err := handleFleetAudit(ctx, args)
		require.NoError(t, err, tc.name)
		require.NotNil(t, resp, tc.name)
		require.Equal(t, plugin.StatusError, resp.Status, tc.name)
		assert.Contains(t, resp.Error, tc.want, tc.name)
	}
}

// The client can receive the auth reply before the hub records device.connect.
// The registry lock covers the audit append. Wait for it before advancing
// the test clock or flushing the queue.
func waitForAuditDevice(t *testing.T, name string) {
	t.Helper()
	require.Eventually(t, func() bool {
		device, err := managedhub.ManagedDeviceByName(name)
		return err == nil && device.Connected
	}, 5*time.Second, 10*time.Millisecond, "device %s did not connect", name)
}

// TestShowFleetAuditQueryFiltersAndGenericPipes verifies newest-first ordering,
// empty JSON slice encoding, device/type/inclusive since+until filters (including
// non-UTC RFC 3339 offsets), and generic pipe composition against a live
// ManagedServer.
//
// VALIDATES: spec-fleet-3 AC-7, AC-8, AC-9, AC-10.
// PREVENTS: misordered sequences, broken filter predicates, off-by-one time
// bounds, nil row slices, or generic pipe incompatibilities.
func TestShowFleetAuditQueryFiltersAndGenericPipes(t *testing.T) {
	base := time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC)
	clk := newTestStepClock(base)
	srv, addr := startAuditCommandsServer(t, clk, testAuditDeviceEdge, testAuditDeviceCore)
	server := registryDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server}

	type fleetAuditEnvelope struct {
		Entries []fleetAuditRow `json:"entries"`
	}

	// Empty audit log answers an envelope with a non-nil [] entries slice.
	emptyResp, err := dispatchWithContext(t, server, ctx, fleetAuditPath)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, emptyResp.Status)
	emptyRaw, err := plugin.ResponseJSON(emptyResp, nil)
	require.NoError(t, err)
	assert.Equal(t, `{"entries":[],"has-more":false}`, strings.TrimSpace(emptyRaw))

	// Connect edge-01 at t0, fetch + ack at t0+10s, connect core-01 at t0+20s.
	mcEdge := connectReportCommandClient(t, addr, testAuditDeviceEdge)
	waitForAuditDevice(t, testAuditDeviceEdge)
	tFetch := base.Add(10 * time.Second)
	clk.Advance(10 * time.Second)
	fetched, err := FetchConfig(t.Context(), mcEdge, "")
	require.NoError(t, err)
	require.NotEmpty(t, fetched.Version)
	require.NoError(t, SendConfigAck(t.Context(), mcEdge, fleet.ConfigAck{Version: fetched.Version, OK: true}))

	tCore := base.Add(20 * time.Second)
	clk.Advance(10 * time.Second)
	_ = connectReportCommandClient(t, addr, testAuditDeviceCore)
	waitForAuditDevice(t, testAuditDeviceCore)

	require.NoError(t, srv.Audit().Flush(t.Context()))

	// AC-7: newest first (strictly descending Seq).
	allRows := decodePipeData[fleetAuditEnvelope](t, server, ctx, fleetAuditPath).Entries
	require.Len(t, allRows, 4)
	for i := 1; i < len(allRows); i++ {
		assert.Greater(t, allRows[i-1].Seq, allRows[i].Seq, "audit rows must be newest first")
	}
	assert.Equal(t, managedhub.FleetAuditDeviceConnect, allRows[0].Type)
	assert.Equal(t, testAuditDeviceCore, allRows[0].Device)
	assert.Equal(t, managedhub.FleetAuditConfigAck, allRows[1].Type)
	assert.Equal(t, fetched.Version, allRows[1].Version)
	assert.Equal(t, managedhub.FleetAuditConfigFetch, allRows[2].Type)
	assert.Equal(t, managedhub.FleetAuditDeviceConnect, allRows[3].Type)
	assert.Equal(t, testAuditDeviceEdge, allRows[3].Device)

	// AC-8: | limit device edge-01 (and repeated identical filter is idempotent).
	edgeRows := decodePipeData[fleetAuditEnvelope](t, server, ctx, fleetAuditPath+" | limit device "+testAuditDeviceEdge).Entries
	require.Len(t, edgeRows, 3)
	for _, row := range edgeRows {
		assert.Equal(t, testAuditDeviceEdge, row.Device)
	}
	edgeRepeat := decodePipeData[fleetAuditEnvelope](t, server, ctx, fleetAuditPath+" | limit device "+testAuditDeviceEdge+" | limit device "+testAuditDeviceEdge).Entries
	assert.Equal(t, edgeRows, edgeRepeat)

	// AC-9: | limit type config.fetch.
	fetchRows := decodePipeData[fleetAuditEnvelope](t, server, ctx, fleetAuditPath+" | limit type "+managedhub.FleetAuditConfigFetch).Entries
	require.Len(t, fetchRows, 1)
	assert.Equal(t, managedhub.FleetAuditConfigFetch, fetchRows[0].Type)
	assert.Equal(t, testAuditDeviceEdge, fetchRows[0].Device)
	assert.Equal(t, fetched.Version, fetchRows[0].Version)

	// AC-10: inclusive | limit since and | limit until boundaries (including timezone offset).
	sinceRows := decodePipeData[fleetAuditEnvelope](t, server, ctx, fleetAuditPath+" | limit since "+tFetch.Format(time.RFC3339)).Entries
	require.Len(t, sinceRows, 3, "inclusive since must include entries at exact tFetch and later")
	assert.Equal(t, testAuditDeviceCore, sinceRows[0].Device)
	assert.Equal(t, managedhub.FleetAuditConfigAck, sinceRows[1].Type)
	assert.Equal(t, managedhub.FleetAuditConfigFetch, sinceRows[2].Type)

	untilRows := decodePipeData[fleetAuditEnvelope](t, server, ctx, fleetAuditPath+" | limit until "+base.Format(time.RFC3339)).Entries
	require.Len(t, untilRows, 1, "inclusive until must include entry at exact base")
	assert.Equal(t, managedhub.FleetAuditDeviceConnect, untilRows[0].Type)
	assert.Equal(t, testAuditDeviceEdge, untilRows[0].Device)

	// Equal since and until with +02:00 offset selects the exact tCore instant.
	tCoreOffset := tCore.In(time.FixedZone("UTC+2", 2*3600)).Format(time.RFC3339)
	exactRows := decodePipeData[fleetAuditEnvelope](t, server, ctx, fleetAuditPath+" | limit since "+tCoreOffset+" | limit until "+tCoreOffset).Entries
	require.Len(t, exactRows, 1)
	assert.Equal(t, testAuditDeviceCore, exactRows[0].Device)

	// Generic pipe compatibility on ShapeTab rows.
	rawResp, err := dispatchWithContext(t, server, ctx, fleetAuditPath)
	require.NoError(t, err)
	rawJSON, err := plugin.ResponseJSON(rawResp, nil)
	require.NoError(t, err)
	cols := command.ColumnsForCommand(fleetAuditPath)

	_, countOps := command.ParsePipe(fleetAuditPath + " | count")
	countOut, pipeErr := command.ApplyPipes(rawJSON, countOps, nil, cols)
	require.Empty(t, pipeErr)
	var counted map[string]any
	require.NoError(t, json.Unmarshal([]byte(countOut), &counted))
	assert.Equal(t, float64(4), counted["count"])

	for _, tc := range []struct {
		pipe     string
		contains string
	}{
		{"json compact", `"type":"config.fetch"`},
		{"yaml", "event-time:"},
		{"table", "config.fetch"},
		{"first 1 | json compact", `"device":"core-01"`},
	} {
		_, ops := command.ParsePipe(fleetAuditPath + " | " + tc.pipe)
		out, errMsg := command.ApplyPipes(rawJSON, ops, nil, cols)
		require.Empty(t, errMsg, tc.pipe)
		assert.Contains(t, out, tc.contains, tc.pipe)
	}
}

// TestShowFleetAuditPerDeviceAuthorization proves that restricted callers see
// only rows for devices authorized under show fleet device name <device>, cannot
// distinguish denied devices from absent devices via | device, and nil contexts
// fail closed.
//
// VALIDATES: spec-fleet-3 AC-7, AC-16 per-device authorization.
// PREVENTS: cross-device audit leakage or device existence probing.
func TestShowFleetAuditPerDeviceAuthorization(t *testing.T) {
	base := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	clk := newTestStepClock(base)
	srv, addr := startAuditCommandsServer(t, clk, testAuditDeviceEdge, testAuditDeviceCore)

	_ = connectReportCommandClient(t, addr, testAuditDeviceEdge)
	_ = connectReportCommandClient(t, addr, testAuditDeviceCore)
	waitForAuditDevice(t, testAuditDeviceEdge)
	waitForAuditDevice(t, testAuditDeviceCore)
	// Also append a hub-wide entry (empty device) to ensure scoped users cannot read it.
	require.True(t, srv.RecordAudit(managedhub.FleetAuditEntry{
		EventTime: base.Add(time.Second),
		Type:      "template.change",
		Actor:     "admin",
		Surface:   "cli",
		Outcome:   "success",
	}))
	require.NoError(t, srv.Audit().Flush(t.Context()))

	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: buildAuditScopeTestStore()})
	edgeCtx := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}

	type fleetAuditEnvelope struct {
		Entries []fleetAuditRow `json:"entries"`
	}

	// Restricted caller sees only edge-01 rows (no core-01, no hub-wide rows).
	scopedRows := decodePipeData[fleetAuditEnvelope](t, server, edgeCtx, fleetAuditPath).Entries
	require.Len(t, scopedRows, 1)
	assert.Equal(t, testAuditDeviceEdge, scopedRows[0].Device)
	assert.Equal(t, managedhub.FleetAuditDeviceConnect, scopedRows[0].Type)

	// Probing a denied device is refused in the exact same words as an absent
	// device, never answered with no entries.
	requireSameUnknownDeviceRefusal(t, server, edgeCtx, fleetAuditPath+" | limit device")

	// Filtering by type still respects per-device scope.
	connectRows := decodePipeData[fleetAuditEnvelope](t, server, edgeCtx, fleetAuditPath+" | limit type "+managedhub.FleetAuditDeviceConnect).Entries
	require.Len(t, connectRows, 1)
	assert.Equal(t, testAuditDeviceEdge, connectRows[0].Device)

	// Nil CommandContext fails closed with an empty entries envelope.
	nilResp, err := handleFleetAudit(nil, command.ValidatedArgs{})
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, nilResp.Status)
	nilRaw, err := plugin.ResponseJSON(nilResp, nil)
	require.NoError(t, err)
	assert.Equal(t, `{"entries":[],"has-more":false}`, strings.TrimSpace(nilRaw))
}

// TestAuditCommandBounds verifies the page of show fleet audit: at most 1,000
// entries, has-more and cursor beside them, a walk by cursor that holds every
// match once, a count of every match rather than of one page, and refusals that
// answer no rows and tell nothing about a hidden device.
//
// VALIDATES: spec-fleet-ui-6 AC-6 and AC-15, command side.
// PREVENTS: a cut answer that looks whole, a count of one page read as the
// count of the log, and an unknown outcome or a bad cursor answered with rows.
func TestAuditCommandBounds(t *testing.T) {
	base := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	srv, _ := startAuditCommandsServer(t, newTestStepClock(base), testAuditDeviceEdge, testAuditDeviceCore)
	server := registryDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server}

	const actorHub = "service:managed-hub"
	record := func(count int, device, actor, outcome string) {
		t.Helper()
		for i := range count {
			require.True(t, srv.RecordAudit(managedhub.FleetAuditEntry{
				EventTime: base, Type: managedhub.FleetAuditConfigAck, Device: device,
				Actor: actor, Surface: "cli", Outcome: outcome,
			}), "entry %d of %d was dropped", i, count)
			if i%256 == 255 {
				require.NoError(t, srv.Audit().Flush(t.Context()))
			}
		}
		require.NoError(t, srv.Audit().Flush(t.Context()))
	}

	type auditPage struct {
		Entries []fleetAuditRow `json:"entries"`
		HasMore *bool           `json:"has-more"`
		Cursor  *string         `json:"cursor"`
	}
	page := func(caller *plugindispatch.CommandContext, pipes string) auditPage {
		t.Helper()
		got := decodePipeData[auditPage](t, server, caller, fleetAuditPath+pipes)
		require.NotNil(t, got.HasMore, "%s: has-more must always be answered", pipes)
		if *got.HasMore {
			require.NotNil(t, got.Cursor, "%s: a page with more must give its cursor", pipes)
			require.NotEmpty(t, got.Entries, pipes)
			assert.Equal(t, strconv.FormatUint(got.Entries[len(got.Entries)-1].Seq, 10), *got.Cursor, pipes)
		} else {
			assert.Nil(t, got.Cursor, "%s: the last page gives no cursor", pipes)
		}
		return got
	}
	count := func(caller *plugindispatch.CommandContext, pipes string) int {
		t.Helper()
		got := decodePipeData[map[string]json.RawMessage](t, server, caller, fleetAuditPath+pipes+" | count")
		require.Len(t, got, 2, "%s | count answers one count and the pipes it ran, and nothing else: %v", pipes, got)
		require.Contains(t, got, "count", pipes)
		require.Contains(t, got, "pipe", pipes)
		n, err := strconv.Atoi(string(got["count"]))
		require.NoError(t, err, "%s | count must answer a number", pipes)
		return n
	}

	// Exactly 1,000 matches fit one page.
	record(1000, testAuditDeviceEdge, actorHub, managedhub.FleetAuditOutcomeSuccess)
	full := page(ctx, "")
	require.Len(t, full.Entries, 1000)
	assert.False(t, *full.HasMore)

	// One more does not. The page is cut, says so, and the cursor reaches it.
	record(1, testAuditDeviceEdge, actorHub, managedhub.FleetAuditOutcomeRejected)
	cut := page(ctx, "")
	require.Len(t, cut.Entries, 1000)
	require.True(t, *cut.HasMore)
	rest := page(ctx, " | limit cursor "+*cut.Cursor)
	require.Len(t, rest.Entries, 1)
	assert.False(t, *rest.HasMore)
	assert.Equal(t, cut.Entries[999].Seq-1, rest.Entries[0].Seq)
	assert.Equal(t, 1001, count(ctx, ""), "the count is of every match, not of the page")

	// A typed page size at its bounds.
	assert.Len(t, page(ctx, " | first 1000").Entries, 1000)
	one := page(ctx, " | first 1")
	require.Len(t, one.Entries, 1)
	assert.True(t, *one.HasMore)

	// Actor and outcome narrow, alone and together.
	record(3, testAuditDeviceEdge, "alice", managedhub.FleetAuditOutcomeHolding)
	record(2, testAuditDeviceCore, "alice", managedhub.FleetAuditOutcomeError)
	assert.Len(t, page(ctx, " | limit actor alice").Entries, 5)
	rejected := page(ctx, " | limit outcome rejected")
	require.Len(t, rejected.Entries, 1)
	assert.Equal(t, managedhub.FleetAuditOutcomeRejected, rejected.Entries[0].Outcome)
	assert.Len(t, page(ctx, " | limit actor alice | limit outcome error").Entries, 2)

	// An actor of the log whom no other filter selects did nothing of the kind
	// asked for. One the log does not hold is refused, whatever else is typed.
	assert.Empty(t, page(ctx, " | limit actor alice | limit outcome success").Entries)
	assert.Equal(t, 0, count(ctx, " | limit actor alice | limit outcome success"))
	assert.Empty(t, page(ctx, " | limit actor alice | limit cursor 1").Entries)
	for _, pipes := range []string{
		" | limit actor nobody", " | limit actor nobody | count",
		" | limit actor nobody | limit outcome success", " | limit actor nobody | limit cursor 1",
	} {
		resp, err := dispatchWithContext(t, server, ctx, fleetAuditPath+pipes)
		require.NoError(t, err, pipes)
		require.Equal(t, plugin.StatusError, resp.Status, pipes)
		assert.Contains(t, resp.Error, `show fleet audit holds no actor "nobody"`, pipes)
		assert.Contains(t, resp.Error, "the actors those entries name are alice, "+actorHub, pipes)
		assert.Contains(t, resp.Error, "\nfix: "+fleetAuditPath+" | limit actor alice", pipes)
	}

	// The filter holds on every page of a walk, whose pages meet exactly.
	walkFilter := " | limit actor " + actorHub
	var walked []uint64
	next := ""
	for pages := 0; ; pages++ {
		require.Less(t, pages, 10, "the walk does not end")
		got := page(ctx, walkFilter+next+" | first 300")
		for i := range got.Entries {
			assert.Equal(t, actorHub, got.Entries[i].Actor)
			walked = append(walked, got.Entries[i].Seq)
		}
		if !*got.HasMore {
			break
		}
		next = " | limit cursor " + *got.Cursor
	}
	require.Len(t, walked, 1001)
	for i := 1; i < len(walked); i++ {
		require.Equal(t, walked[i-1]-1, walked[i], "the walk skips or repeats an entry at %d", i)
	}

	// Count takes the filters, a cursor, and a page size the operator typed.
	assert.Equal(t, 1001, count(ctx, walkFilter))
	assert.Equal(t, 5, count(ctx, " | limit actor alice"))
	assert.Equal(t, 1, count(ctx, " | limit cursor "+*cut.Cursor))
	assert.Equal(t, 10, count(ctx, " | first 10"))

	// A caller who may read edge-01 only: core-01 is in no row and no count, and
	// naming it is refused as an absent device is, on the count as on the rows.
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: buildAuditScopeTestStore()})
	edgeCtx := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}
	assert.Len(t, page(edgeCtx, " | limit actor alice").Entries, 3)
	assert.Equal(t, 3, count(edgeCtx, " | limit actor alice"))
	assert.Empty(t, page(edgeCtx, " | limit outcome error").Entries)
	assert.Equal(t, 0, count(edgeCtx, " | limit outcome error"))
	refusedText := func(device string) string {
		t.Helper()
		resp, err := dispatchWithContext(t, server, edgeCtx, fleetAuditPath+" | limit device "+device+" | count")
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status, "a count of a device the caller may not see must be refused")
		return strings.ReplaceAll(resp.Error, device, "<device>")
	}
	assert.Equal(t, refusedText(absentFleetDevice), refusedText(deniedFleetDevice))
}

// TestAuditCommandRestrictedCaller verifies that nothing show fleet audit
// answers a caller who may read edge-01 only depends on what core-01 did: the
// end of a page, the cursors refused, and the refusal of an actor.
//
// VALIDATES: spec-fleet-ui-6 AC-15, a hidden device invisible in every answer.
// PREVENTS: has-more true for hidden entries, a cursor bound that measures the
// whole log, and a refusal that names a hidden actor or differs for one.
func TestAuditCommandRestrictedCaller(t *testing.T) {
	base := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	srv, _ := startAuditCommandsServer(t, newTestStepClock(base), testAuditDeviceEdge, testAuditDeviceCore)
	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: buildAuditScopeTestStore()})
	edgeCtx := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}
	record := func(device, actor string, count int) {
		t.Helper()
		for range count {
			require.True(t, srv.RecordAudit(managedhub.FleetAuditEntry{
				EventTime: base, Type: managedhub.FleetAuditConfigAck, Device: device, Actor: actor,
			}))
		}
		require.NoError(t, srv.Audit().Flush(t.Context()))
	}
	refusedText := func(pipes string) string {
		t.Helper()
		resp, err := dispatchWithContext(t, server, edgeCtx, fleetAuditPath+pipes)
		require.NoError(t, err, pipes)
		require.Equal(t, plugin.StatusError, resp.Status, "%s must be refused", pipes)
		return resp.Error
	}
	type auditPage struct {
		Entries []fleetAuditRow `json:"entries"`
		HasMore *bool           `json:"has-more"`
		Cursor  *string         `json:"cursor"`
	}

	// The caller sees no entry yet: every cursor answers the same empty page.
	record(testAuditDeviceCore, "carol", 3) // seq 1 to 3
	for _, cursor := range []string{"1", "3", "4", "999999"} {
		got := decodePipeData[auditPage](t, server, edgeCtx, fleetAuditPath+" | limit cursor "+cursor)
		assert.Empty(t, got.Entries, cursor)
	}
	assert.Contains(t, refusedText(" | limit actor alice"), "you may see no entry now")

	// The page is exactly full, and only hidden entries lie below it.
	record(testAuditDeviceEdge, "alice", 2) // seq 4 and 5
	full := decodePipeData[auditPage](t, server, edgeCtx, fleetAuditPath+" | first 2")
	require.Len(t, full.Entries, 2)
	require.NotNil(t, full.HasMore)
	assert.False(t, *full.HasMore, "hidden entries are not more of this answer")
	assert.Nil(t, full.Cursor)

	// The cursor bound is the caller's own newest entry, before and after
	// core-01 records more.
	for range 2 {
		got := decodePipeData[auditPage](t, server, edgeCtx, fleetAuditPath+" | limit cursor 5")
		assert.Len(t, got.Entries, 1)
		assert.Contains(t, refusedText(" | limit cursor 6"), "invalid fleet audit cursor 6")
		assert.Contains(t, refusedText(" | limit cursor 6 | count"), "invalid fleet audit cursor 6")
		record(testAuditDeviceCore, "carol", 4)
	}

	// A hidden actor and an absent one get the same words, which name neither.
	for _, suffix := range []string{"", " | count"} {
		hidden := refusedText(" | limit actor carol" + suffix)
		absent := refusedText(" | limit actor nobody" + suffix)
		assert.Contains(t, hidden, "the actors those entries name are alice\n")
		assert.Equal(t, strings.ReplaceAll(absent, "nobody", "<actor>"), strings.ReplaceAll(hidden, "carol", "<actor>"))
	}

	// The refusal lists 16 of the visible actors and says how many it left out.
	for i := range 17 {
		record(testAuditDeviceEdge, "user-"+strconv.Itoa(10+i), 1)
	}
	listed := refusedText(" | limit actor nobody")
	assert.Contains(t, listed, "alice, user-10,")
	assert.Contains(t, listed, "user-24, and 2 more")
	assert.NotContains(t, listed, "user-25")
}

// TestAuditCommandRefusesBadPageAndFilterValues verifies each value of the page
// and filter operations show fleet audit refuses, and that the refusal carries
// a problem, a why and a fix.
//
// VALIDATES: spec-fleet-ui-6 AC-15 refusals.
// PREVENTS: a bad cursor, page size or outcome answered with rows or with none.
func TestAuditCommandRefusesBadPageAndFilterValues(t *testing.T) {
	base := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	srv, _ := startAuditCommandsServer(t, newTestStepClock(base), testAuditDeviceEdge)
	for range 5 {
		require.True(t, srv.RecordAudit(managedhub.FleetAuditEntry{
			EventTime: base, Type: managedhub.FleetAuditConfigAck, Device: testAuditDeviceEdge,
		}))
	}
	require.NoError(t, srv.Audit().Flush(t.Context()))
	server := registryDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server}

	for _, tc := range []struct{ pipes, want string }{
		{" | limit outcome bogus", "unknown fleet audit outcome bogus"},
		{" | limit outcome SUCCESS", "unknown fleet audit outcome SUCCESS"},
		{" | limit cursor abc", "invalid fleet audit cursor"},
		{" | limit cursor 0", "invalid fleet audit cursor"},
		{" | limit cursor -1", "invalid fleet audit cursor"},
		{" | limit cursor 99999999999999999999", "invalid fleet audit cursor"},
		{" | limit cursor 6", "invalid fleet audit cursor"},
		{" | limit cursor 6 | count", "invalid fleet audit cursor"},
		{" | limit cursor 3 | limit cursor 2", "cannot specify cursor more than once"},
		{" | first 1001", "invalid fleet audit page size"},
		{" | first 2 | first 3", "cannot specify first more than once"},
		{" | limit actor alice | limit actor bob", "conflicting fleet audit actor filters"},
		{" | limit outcome error | limit outcome success", "conflicting fleet audit outcome filters"},
	} {
		line := fleetAuditPath + tc.pipes
		resp, err := dispatchWithContext(t, server, ctx, line)
		if err != nil {
			_, operator := errors.AsType[*opererr.Error](err)
			require.True(t, operator, "%s: %v is not an operator error", line, err)
		}
		require.NotNil(t, resp, line)
		require.Equal(t, plugin.StatusError, resp.Status, line)
		problem, rest, _ := strings.Cut(resp.Error, "\n")
		assert.Contains(t, problem, tc.want, "%s: the first line states the problem", line)
		why, fix, found := strings.Cut(rest, "\nfix: ")
		require.True(t, found, "%s: the refusal must carry a why and a fix: %s", line, resp.Error)
		assert.NotEmpty(t, why, line)
		assert.True(t, strings.HasPrefix(fix, fleetAuditPath), "%s: the fix must be this command: %s", line, fix)
	}

	// The pipe language refuses a count of zero for every command, before the
	// handler runs, in one line of its own.
	zero, err := dispatchWithContext(t, server, ctx, fleetAuditPath+" | first 0")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "first requires a positive number")
	require.NotNil(t, zero)
	assert.Equal(t, plugin.StatusError, zero.Status)

	// The newest entry's own cursor is one an answer can give.
	got := decodePipeData[struct {
		Entries []fleetAuditRow `json:"entries"`
	}](t, server, ctx, fleetAuditPath+" | limit cursor 5")
	assert.Len(t, got.Entries, 4)
}

// VALIDATES: spec-fleet-ui-9 AC-26 (the link), WP 4c -- show fleet audit
// | limit task <id> returns entries linked to that task inside caller device
// scope, and show fleet task <id> returns matching audit-ids on each target.
func TestFleetAuditLimitTask(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, _ := startAuditCommandsServer(t, clk, testAuditDeviceEdge, testAuditDeviceCore)
	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: buildAuditScopeTestStore()})

	task1, err := srv.Tasks().StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:  managedhub.TaskKindRelayedCommand,
		Actor: "alice",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: testAuditDeviceEdge, State: managedhub.TaskTargetSucceeded},
			{Device: testAuditDeviceCore, State: managedhub.TaskTargetSucceeded},
		},
	})
	require.NoError(t, err)

	require.True(t, srv.RecordAudit(managedhub.FleetAuditEntry{
		EventTime: t0,
		Type:      managedhub.FleetAuditConfigAck,
		Device:    testAuditDeviceEdge,
		Outcome:   managedhub.FleetAuditOutcomeSuccess,
		Metadata:  map[string]string{"task": task1.ID},
	}))
	require.True(t, srv.RecordAudit(managedhub.FleetAuditEntry{
		EventTime: t0.Add(time.Second),
		Type:      managedhub.FleetAuditConfigAck,
		Device:    testAuditDeviceCore,
		Outcome:   managedhub.FleetAuditOutcomeSuccess,
		Metadata:  map[string]string{"task": task1.ID},
	}))
	require.True(t, srv.RecordAudit(managedhub.FleetAuditEntry{
		EventTime: t0.Add(2 * time.Second),
		Type:      managedhub.FleetAuditConfigAck,
		Device:    testAuditDeviceEdge,
		Outcome:   managedhub.FleetAuditOutcomeSuccess,
		Metadata:  map[string]string{"task": "task-99999"},
	}))
	require.NoError(t, srv.Audit().Flush(t.Context()))

	// Restricted caller (edge-op) sees only the edge-01 entry linked to task1.
	edgeCtx := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}
	edgeGot := decodePipeData[struct {
		Entries []fleetAuditRow `json:"entries"`
	}](t, server, edgeCtx, fleetAuditPath+" | limit task "+task1.ID)
	require.Len(t, edgeGot.Entries, 1)
	assert.Equal(t, testAuditDeviceEdge, edgeGot.Entries[0].Device)
	assert.Equal(t, task1.ID, edgeGot.Entries[0].Metadata["task"])

	// Unrestricted caller sees both devices' entries for task1, plus link back on show fleet task.
	openServer := registryDispatcher(t)
	fullGot := decodePipeData[struct {
		Entries []fleetAuditRow `json:"entries"`
	}](t, openServer, &plugindispatch.CommandContext{Server: openServer}, fleetAuditPath+" | limit task "+task1.ID)
	require.Len(t, fullGot.Entries, 2)

	detailGot := decodePipeData[fleetTaskDetailDoc](t, openServer, &plugindispatch.CommandContext{Server: openServer},
		fleetTaskPath+" "+task1.ID)
	require.Len(t, detailGot.Results, 2)
	assert.Equal(t, []string{strconv.FormatUint(fullGot.Entries[1].Seq, 10)}, detailGot.Results[0].AuditIDs)
	assert.Equal(t, []string{strconv.FormatUint(fullGot.Entries[0].Seq, 10)}, detailGot.Results[1].AuditIDs)
}
