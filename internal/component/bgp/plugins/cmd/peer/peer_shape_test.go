package peer

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The children of `show bgp` that another in-tree package declares for itself.
const (
	cmdBgpRib  = "show bgp rib"
	cmdBgpIRR  = "show bgp irr"
	cmdBgpRS   = "show bgp rs"
	cmdBgpRPKI = "show bgp rpki"
)

// showBGPBranchCases preserves the original branch regression cases independently
// of the implementation. The composition-root tests derive the live population.
var showBGPBranchCases = []string{
	"show bgp adj-rib-in",
	"show bgp decode",
	"show bgp encode",
	"show bgp health",
	"show bgp healthcheck",
	"show bgp irr",
	"show bgp rib",
	"show bgp rpki",
	"show bgp rs",
	"show bgp update-delay",
}

// childOwnDeclarations names each child of `show bgp` whose own package
// declares for it, and what that package declares.
//
// Every other case resolves NOTHING through the parent inheritance boundary.
// A child that declares for itself does not contradict
// that: an empty declaration is a floor and never overrides a value
// (declarationRegistry.declare in
// internal/component/command/column_order.go), so the two agree whatever order
// the packages initialize in. Each entry names the package that owns the value.
var childOwnDeclarations = map[string]struct {
	shape         command.AnswerShape
	addressFields []string
	owner         string
}{
	// internal/component/bgp/plugins/cmd/rib/rib.go
	cmdBgpRib: {command.ShapeTab, []string{fieldAddress, fieldPeer, "best-peer", "next-hop"}, "the rib command plugin"},
	// internal/component/bgp/plugins/filter_irr/cmd_irr.go. Its rows hold
	// addresses only inside an array, which neither transform decorates, so it
	// declares a shape and no address field.
	cmdBgpIRR: {command.ShapeTab, nil, "the IRR filter plugin"},
	// internal/component/bgp/plugins/rs/register.go. The daemon serves the
	// command through a builtin proxy, so the plugin declares the shape its
	// Stage 1 message sends in-core too: rows of tracked peers, each holding
	// the peer's IP under address.
	cmdBgpRS: {command.ShapeTab, []string{fieldAddress}, "the route server plugin"},
	// internal/component/bgp/plugins/rpki/register.go, for the same reason:
	// rows of RTR cache servers, each holding the server's IP under address.
	cmdBgpRPKI: {command.ShapeTab, []string{fieldAddress}, "the RPKI plugin"},
	// internal/component/bgp/plugins/healthcheck/register_shapes.go, for the
	// same reason: rows of probes, none of whose fields holds an address.
	"show bgp healthcheck": {command.ShapeTab, nil, "the healthcheck plugin"},
	// update_delay.go, in this package: `show bgp update-delay` answers ONE
	// record of nine scalars and no rows, so it declares `doc` rather than the
	// nothing every plugin-answered branch declares. No field of it holds an
	// address, so it declares an empty address-field list beside the shape.
	cmdBgpUpdateDelay: {command.ShapeDoc, nil, "update_delay.go, in this package"},
}

// TestDeclaredShapesReachTheRegistry proves the declaration is wired: the
// command declares its shape in its own register path and the core registry
// answers for it, with no core package naming the command.
func TestDeclaredShapesReachTheRegistry(t *testing.T) {
	// `show bgp` carries its peer rows beside the aggregate keys, read against
	// a declared column order.
	if shape, declared := command.ShapeForCommand(cmdBgpPeer); !declared || shape != command.ShapeTab {
		t.Errorf("%s = %v/%v, want tab/declared", cmdBgpPeer, shape, declared)
	}

	// A branch under `show bgp` that declares nothing of its own resolves NONE,
	// so it does not inherit `tab` and get published as supporting row
	// operators over an answer with no rows in it.
	//
	// The branches in childOwnDeclarations resolve a shape, and it is not an
	// inheritance: each is declared on that exact path by the package that owns
	// the command. Those packages reach this test binary through
	// internal/component/plugin/all.
	for _, child := range showBGPBranchCases {
		shape, declared := command.ShapeForCommand(child)
		own, declaresItself := childOwnDeclarations[child]
		if declaresItself {
			if !declared || shape != own.shape {
				t.Errorf("%s = %v/%v, want %v/declared from %s", child, shape, declared, own.shape, own.owner)
			}
			continue
		}
		if declared {
			t.Errorf("%s inherits a shape; a child of show bgp that declares nothing must resolve none", child)
		}
	}
}

// TestShowBgpChildrenDeclareNoAddressField proves no path under `show bgp`
// inherits the address fields that `show bgp` declares. The population is the
// original branch regression cases (including retired paths `show bgp peer` and
// `show bgp health`, which must not inherit their parent's fields). A separate
// composition-root regression derives every currently registered branch.
//
// An address-field list resolves by the longest registered prefix
// (commandRegistry.lookup in internal/component/command/column_order.go), so a
// child that declares nothing reads its parent's list. `| resolve` and
// `| origin` would then be published and accepted over an answer holding no
// address field, and each would decorate nothing.
func TestShowBgpChildrenDeclareNoAddressField(t *testing.T) {
	for _, path := range showBGPBranchCases {
		fields := command.AddressFieldsForCommand(path)
		// A path whose own package names the fields of its answer that hold an
		// address resolves those. The empty declaration this package makes is a
		// floor and never overrides them (declarationRegistry.declare in
		// internal/component/command/column_order.go).
		if own, declaresItself := childOwnDeclarations[path]; declaresItself {
			if strings.Join(fields, ",") != strings.Join(own.addressFields, ",") {
				t.Errorf("%s = %v, want %v from %s", path, fields, own.addressFields, own.owner)
			}
			continue
		}
		if len(fields) > 0 {
			t.Errorf("%s declares address fields %v; it inherits them from show bgp and its answer holds none", path, fields)
		}
	}

	// The parent still declares its own: every peer row holds its IP under
	// "address" and its local bind address under "local-ip" when known, so
	// blanking the children must not blank either.
	fields := command.AddressFieldsForCommand(cmdBgpPeer)
	if !slices.Equal(fields, []string{fieldAddress, fieldLocalIP}) {
		t.Errorf("%s = %v, want [%s %s]", cmdBgpPeer, fields, fieldAddress, fieldLocalIP)
	}
}

// TestPeerListRefusesResolveAndAnswersCount drives `| count` over `show bgp`
// through ProcessPipesDefaultFormatChecked, verifying that the peers array
// shape counts rows accurately. (`| resolve` refusal for zero-address-field
// children is covered by TestPeerHistoryRefusesResolve, while `show bgp`
// declares address fields for its peer rows and views.)
func TestPeerListRefusesResolveAndAnswersCount(t *testing.T) {
	_, format, errMsg := command.ProcessPipesDefaultFormatChecked(cmdBgpPeer+" | count", "")
	if errMsg != "" {
		t.Fatalf("%s | count = %q, want it accepted: the answer holds rows", cmdBgpPeer, errMsg)
	}

	// The chain being accepted is not the whole of it: `| count` must still
	// answer the number of peers. The fixture is the shape handleBgpOverview
	// writes, which is peer rows in an array under a "peers" envelope.
	//
	// No address in the fixture holds the digit 3, and no row holds the word
	// the state carries, so an answer that passed the payload through rather
	// than counting it fails both checks.
	answer := format(`{"peers":[{"address":"10.0.0.1","state":"idle"},{"address":"10.0.0.4","state":"idle"},{"address":"10.0.0.7","state":"idle"}]}`)
	if !strings.Contains(answer, "3") {
		t.Errorf("%s | count over three peers = %q, want it to answer 3", cmdBgpPeer, answer)
	}
	if strings.Contains(answer, "idle") {
		t.Errorf("%s | count = %q, want the count alone rather than the rows", cmdBgpPeer, answer)
	}
}

// showBgpPaths answers every `show bgp` command an IN-TREE package registers,
// derived from the RPC registry and the YANG command tree rather than listed
// here. A path added later is covered without this file being edited.
//
// Two kinds of `show bgp` command are outside the derived set, and neither is
// dropped by accident:
//
//   - The commands under `show bgp adj-rib-in`. A plugin PROCESS registers
//     those at runtime as plugin names, so no RPCRegistration carries them and
//     no in-core package declares for them. Each declares for itself in its
//     Stage 1 message, through CommandDecl.Shape (pkg/plugin/rpc/types.go) and
//     RegisterPluginShapes (internal/component/command/answer_shape.go). A path
//     that gains an in-core proxy enters this set on its own, and its plugin
//     then declares the same shape from init() through
//     command.RegisterDeclaredShapes, as `show bgp rs`, `show bgp rpki` and
//     `show bgp healthcheck` do.
//   - `show bgp decode` and `show bgp encode`. internal/component/bgp/cli
//     registers those with command.MustRegisterLocalData, not as an
//     RPCRegistration, so AllBuiltinRPCs does not carry them; the daemon
//     serves the same data handler under their YANG path. They answer data, so
//     their answers reach the pipe layer, and pipeOperationsFor
//     (internal/plugins/help/help_command.go, through command.PipeLayerReached
//     and command.PipeOperations) publishes their pipe operations. Whether each
//     declares an answer shape is not judged by this test.
func showBgpPaths(t *testing.T) []string {
	t.Helper()

	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "the YANG command tree is what maps a wire method to the path an operator types")

	// Every alias, not the shortest one: the registry resolves the STRING the
	// operator typed, so each spelling has to declare for itself.
	wireToPaths := yang.WireMethodToPaths(loader)

	paths := make([]string, 0, 16)
	for _, rpc := range pluginserver.AllBuiltinRPCs() {
		for _, path := range wireToPaths[rpc.WireMethod] {
			if strings.HasPrefix(path, "show bgp ") {
				paths = append(paths, path)
			}
		}
	}
	slices.Sort(paths)
	require.NotEmpty(t, paths, "no show bgp command was derived; the registry or the YANG tree is not loaded")
	return paths
}

// TestEveryShowBgpPathDeclaresAShape holds every in-tree `show bgp` command to
// declaring what its answer holds.
//
// VALIDATES: AC-20.
// PREVENTS: a command reaching no pre-dispatch refusal and publishing nothing.
// validateDeclaredShape skips its shape test at `if !declared`
// (internal/component/command/pipe.go), so an undeclared command accepts every
// ROW operator until its answer is in hand, and `ze help command '|' json` gives
// each one `"available": "with-rows"` rather than naming what it supports
// (genericAvailability, read by command.PipeOperations in
// internal/component/command/pipe_operations.go). Only the two address
// operators are refused without a declaration, because no answer says a field
// of it holds an address.
//
// The population is DERIVED (showBgpPaths), so a `show bgp` command added later
// fails this test until it declares.
func TestEveryShowBgpPathDeclaresAShape(t *testing.T) {
	for _, path := range showBgpPaths(t) {
		shape, declared := command.ShapeForCommand(path)
		if !declared {
			t.Errorf("%q declares no answer shape", path)
			continue
		}

		// ShapeTab means "rows read against the column names this command
		// declares", so a tab declaration with no column order names nothing
		// for the renderer to read the rows against.
		if shape == command.ShapeTab && len(command.ColumnsForCommand(path)) == 0 {
			t.Errorf("%q declares %s and no column order", path, shape)
		}
	}
}

// TestDeclaredColumnsExistInPayload holds every column name this package
// declares to being a key its handler writes.
//
// VALIDATES: AC-21.
// PREVENTS: the one failure with no signal. A declared name the payload never
// carries orders nothing, and it publishes a field that does not exist to
// `| display <partial>` completion. Nothing fails when it is wrong.
//
// Each case runs the REAL handler over a peer carrying every optional field, so
// the keys compared against are the keys the producing function writes rather
// than a fixture somebody kept in step by hand.
func TestDeclaredColumnsExistInPayload(t *testing.T) {
	establishedAt := time.Date(2026, 12, 1, 13, 42, 0, 0, time.UTC)
	peer := fullyPopulatedPeer()
	peer.State = plugin.PeerStateConnecting
	peer.FSMState = fsmstate.Idle
	peer.StateReason = plugin.PeerStateReasonConnectRefused
	peer.ReasonDetail = "connection refused"
	peer.NextRetry = time.Date(2026, 12, 3, 12, 0, 11, 0, time.UTC)
	peer.NegotiatedFamilies = []family.Family{family.IPv4Unicast}
	peer.EstablishedAt = establishedAt
	peer.WireMessagesMeasured = true
	peer.SessionMessagesMeasured = true
	peer.IncomingQueueMeasured = true
	peer.OutgoingQueueMeasured = true
	peer.OutgoingBufferMeasured = true

	mergeOverviewRIB := func(resp *plugin.Response) {
		in, out := 6, 3
		counts := map[string]ribRouteCount{
			peer.Address.String(): {In: 7, Out: 3, AcceptedPrefixes: &in, SentPrefixes: &out},
		}
		// `show bgp peer` answers the rows themselves.
		if rows, ok := resp.Data.(plugin.Slice[plugin.Map]); ok {
			if len(rows) > 0 {
				mergeRibRouteCounts(rows[0], peer.Address.String(), counts)
			}
			return
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			return
		}
		if peers, ok := data["peers"].(plugin.Slice[plugin.Map]); ok && len(peers) > 0 {
			mergeRibRouteCounts(peers[0], peer.Address.String(), counts)
		}
		rib := parseRIBSummary([]byte(`{"rib-entries":7,"rib-record-bytes":512,"table-version":7}`))
		mergeRIBTableStats(data, rib)
	}

	// The record `show bgp` declares one order for is answered in three parts:
	// bare `show bgp`, `| summary` and `| status` each write some of its keys.
	bgpRecords := func(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		union := plugin.Map{}
		for _, args := range []command.ValidatedArgs{commandtest.Args(), peerViewArgs(pipeOpSummary), peerViewArgs(pipeOpStatus)} {
			resp, err := handleBgpOverview(ctx, args)
			if err != nil {
				return resp, err
			}
			mergeOverviewRIB(resp)
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok)
			for key, value := range data {
				union[key] = value
			}
		}
		return &plugin.Response{Status: plugin.StatusDone, Data: union}, nil
	}

	cases := []struct {
		name       string
		path       string
		orderIndex int
		args       command.ValidatedArgs
		handler    peerRowHandler
		record     func(*testing.T, *plugin.Response) map[string]any
		mergeRIB   bool
	}{
		// `| extensive` went: the `show bgp peer` row is the detailed row.
		// `| capabilities` and `| statistics` are `| select` aliases over it
		// and declare no order of their own.
		{cmdBgpPeer + " peer row", cmdBgpPeer, 0, familyLimitArgs(family.IPv4Unicast), handleBgpPeers, firstListRow, true},
		{cmdBgp + " records", cmdBgp, 0, commandtest.Args(), bgpRecords, rootObject, false},
		{cmdBgp + " peer row", cmdBgp, 1, commandtest.Args(), handleBgpOverview, arrayRowOf("peers"), true},
		{cmdBgp + " | summary row", cmdBgp, 2, peerViewArgs(pipeOpSummary), handleBgpOverview, arrayRowOf("peers"), true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reactor := &mockReactor{
				peers: []plugin.PeerInfo{peer},
				stats: plugin.ReactorStats{PeerCount: 1, RouterID: 0x0a000001, LocalAS: 65000, PeerRecordSizeBytes: 256},
				history: map[string][]plugin.FSMTransitionRecord{
					peer.Address.String(): {{
						From: "OpenConfirm", To: "Established",
						Timestamp: time.Now().UTC(), Reason: "keepalive received",
					}},
				},
			}
			ctx := newTestContext(reactor)
			ctx.Peer = peer.Address.String()

			resp, err := tc.handler(ctx, tc.args)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status, "handler answered %q", resp.Error)
			if tc.mergeRIB {
				mergeOverviewRIB(resp)
			}

			row := tc.record(t, resp)
			orders := command.ColumnsForCommand(tc.path)
			require.Greater(t, len(orders), tc.orderIndex, "%s declares %d column orders, need index %d", tc.path, len(orders), tc.orderIndex)

			for _, name := range orders[tc.orderIndex] {
				_, written := row[name]
				assert.True(t, written, "%s declares column %q; the handler writes %v", tc.name, name, sortedKeys(row))
			}
		})
	}
}

// TestDeclaredAddressFieldsHoldAnAddress holds every address field this package
// declares to naming a value `| resolve` and `| origin` can act on.
//
// VALIDATES: AC-12, and the naming half of the Critical Review Checklist.
// PREVENTS: publishing `| resolve` over a field it decorates nothing in.
// resolveJSON and originJSON (internal/component/command/pipe_resolve.go,
// pipe_origin.go) decorate a map value that is a string passing
// netip.ParseAddr, and NOTHING else: an array element is walked past, and a
// prefix string fails to parse. A declaration is a gate rather than a selector,
// so a field the transforms cannot reach accepts the operator and answers the
// payload unchanged.
func TestDeclaredAddressFieldsHoldAnAddress(t *testing.T) {
	peer := fullyPopulatedPeer()

	type viewCase struct {
		args    command.ValidatedArgs
		handler peerRowHandler
		record  func(*testing.T, *plugin.Response) map[string]any
	}
	cases := []struct {
		path  string
		views []viewCase
	}{
		{
			path: cmdBgpPeer,
			views: []viewCase{
				{commandtest.Args(), handleBgpPeers, firstListRow},
				{peerViewArgs(pipeOpHistory), handleBgpPeers, arrayRowOf("transitions")},
				{peerViewArgs(pipeOpSessionFacts), handleBgpPeers, arrayRowOf("peers")},
			},
		},
		{
			path: cmdBgp,
			views: []viewCase{
				{commandtest.Args(), handleBgpOverview, arrayRowOf("peers")},
				{peerViewArgs(pipeOpSummary), handleBgpOverview, arrayRowOf("peers")},
				{peerViewArgs(pipeOpStatus), handleBgpOverview, arrayRowOf("peers")},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			reactor := &mockReactor{
				peers: []plugin.PeerInfo{peer},
				history: map[string][]plugin.FSMTransitionRecord{
					peer.Address.String(): {{
						From: "OpenConfirm", To: "Established",
						Timestamp: time.Now().UTC(), Reason: "keepalive received",
					}},
				},
			}
			fields := command.AddressFieldsForCommand(tc.path)
			require.NotEmpty(t, fields, "%s declares no address field", tc.path)
			seen := make(map[string]bool, len(fields))

			for _, view := range tc.views {
				ctx := newTestContext(reactor)
				ctx.Peer = peer.Address.String()

				resp, err := view.handler(ctx, view.args)
				require.NoError(t, err)
				row := view.record(t, resp)

				for _, name := range fields {
					value, written := row[name]
					if !written {
						continue
					}
					seen[name] = true
					text, isString := value.(string)
					require.True(t, isString, "%s: %q holds %T, and only a string value is decorated", tc.path, name, value)
					_, err := netip.ParseAddr(text)
					assert.NoError(t, err, "%s: %q holds %q, which netip.ParseAddr refuses, so neither transform decorates it", tc.path, name, text)
				}
			}
			for _, name := range fields {
				require.True(t, seen[name], "%s declares address field %q, which none of its views wrote", tc.path, name)
			}
		})
	}
}

// TestDetailColumnOrderBeatsStatisticsForMinimalPeer proves that the unified
// `show bgp` column order puts peer identity/AS fields ahead of traffic
// counters for a minimal anonymous peer.
func TestDetailColumnOrderBeatsStatisticsForMinimalPeer(t *testing.T) {
	minimal := plugin.PeerInfo{
		Address:            netip.MustParseAddr("192.0.2.1"),
		PeerAS:             rpc.RemoteASOf(65001),
		LocalAS:            65000,
		RouterID:           0xC0000201,
		PeerType:           "external",
		State:              plugin.PeerStateEstablished,
		Uptime:             time.Minute,
		UpdatesReceived:    5,
		UpdatesSent:        3,
		KeepalivesReceived: 10,
		KeepalivesSent:     10,
	}
	ctx := newTestContext(&mockReactor{peers: []plugin.PeerInfo{minimal}})

	resp, err := handleBgpPeers(ctx, commandtest.Args())
	require.NoError(t, err)
	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)

	_, format, errMsg := command.ProcessPipesDefaultFormatChecked(cmdBgpPeer+" | text", "")
	require.Empty(t, errMsg)
	rendered := format(string(encoded))

	// `| text` heads local-as with its declared label (bgpPeerColumnLabels);
	// updates-received declares none and keeps its key.
	localASLabel := bgpPeerColumnLabels[fieldLocalAS]
	require.NotEmpty(t, localASLabel, "local-as declares a label")
	localASIdx := strings.Index(rendered, localASLabel)
	updatesIdx := strings.Index(rendered, "updates-received")
	require.NotEqual(t, -1, localASIdx, "rendered detail missing local-as (%q):\n%s", localASLabel, rendered)
	require.NotEqual(t, -1, updatesIdx, "rendered detail missing updates-received:\n%s", rendered)
	assert.Less(t, localASIdx, updatesIdx, "minimal detail must follow detail column order (local-as before updates-received):\n%s", rendered)
}

// TestPeerCapabilitiesAndStatisticsSupportResolve proves `| resolve` decorates
// the peer address field ("address") on `| capabilities` and `| statistics`
// for `show bgp`.
func TestPeerCapabilitiesAndStatisticsSupportResolve(t *testing.T) {
	cases := []struct {
		command   string
		payload   string
		wantField string
	}{
		{
			command:   "show bgp peer | capabilities | resolve | json compact",
			payload:   `{"peers":[{"address":"192.0.2.1","state":"Established"}]}`,
			wantField: `"address-name"`,
		},
		{
			command:   "show bgp peer | limit peer 192.0.2.1 | capabilities | resolve | json compact",
			payload:   `{"peers":[{"address":"192.0.2.1","state":"Established"}]}`,
			wantField: `"address-name"`,
		},
		{
			command:   "show bgp peer | limit peer 192.0.2.1 | statistics | resolve | json compact",
			payload:   `{"peers":[{"address":"192.0.2.1","state":"Established"}]}`,
			wantField: `"address-name"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			_, format, errMsg := command.ProcessPipesDefaultFormatChecked(tc.command, "")
			require.Empty(t, errMsg)
			out := format(tc.payload)
			assert.Contains(t, out, tc.wantField, "resolve did not decorate %s: %s", tc.wantField, out)
		})
	}
}

// TestPeerHistoryRefusesResolve drives AC-7 through the surface an operator
// reaches.
//
// VALIDATES: AC-7, AC-13.
// PREVENTS: a zero-address-field child under `show bgp` being offered
// `| resolve`, and `| first 1` failing to slice transition rows on
// `show bgp peer | history`. Under Stage 3, `show bgp peer | history` carries "address"
// on every transition row, while surviving children `show bgp update-delay` and
// `show bgp irr` declare no address fields and must refuse `| resolve`.
func TestPeerHistoryRefusesResolve(t *testing.T) {
	for _, child := range []string{cmdBgpUpdateDelay, cmdBgpIRR} {
		_, _, errMsg := command.ProcessPipesDefaultFormatChecked(child+" | resolve", "")
		require.NotEmpty(t, errMsg, "%s | resolve was accepted; no field holds an address", child)
		assert.Contains(t, errMsg, "resolve")
		assert.Contains(t, errMsg, "IP address")
	}

	// `| first 1` acts on rows and the transitions ARE rows, so it is accepted
	// on `show bgp peer | history` and answers the first transition alone.
	_, format, errMsg := command.ProcessPipesDefaultFormatChecked(cmdBgpPeer+" | history | first 1", "")
	require.Empty(t, errMsg, "%s | history | first 1 was refused; the answer holds transition rows", cmdBgpPeer)

	answer := format(`{"count":2,"transitions":[` +
		`{"address":"10.0.0.1","from":"Idle","to":"Connect","reason":"start"},` +
		`{"address":"10.0.0.1","from":"Connect","to":"Active","reason":"retry"}]}`)
	assert.Contains(t, answer, "start")
	assert.NotContains(t, answer, "retry", "| first 1 kept the second transition")
}

// fullyPopulatedPeer is one peer carrying every optional field the peer
// handlers write, so a declared column name that only a configured peer
// produces is still compared against a payload that has it.
func fullyPopulatedPeer() plugin.PeerInfo {
	return plugin.PeerInfo{
		Address:                 netip.MustParseAddr("192.0.2.1"),
		Name:                    "edge1",
		PeerHostname:            "edge1-peer",
		PeerDomainName:          "example.net",
		GroupName:               "transit",
		PeerAS:                  rpc.RemoteASOf(65001),
		LocalAS:                 65000,
		RouterID:                0xC0000201,
		PeerType:                "external",
		State:                   plugin.PeerStateEstablished,
		Uptime:                  5 * time.Minute,
		ReceiveHoldTime:         90 * time.Second,
		SendHoldTime:            90 * time.Second,
		KeepaliveTime:           30 * time.Second,
		ConnectRetry:            5 * time.Second,
		Connect:                 true,
		Accept:                  true,
		LocalAddress:            netip.MustParseAddr("192.0.2.2"),
		LocalPort:               179,
		RemotePort:              54321,
		UpdatesReceived:         10,
		UpdatesSent:             11,
		KeepalivesReceived:      12,
		KeepalivesSent:          13,
		EORReceived:             1,
		EORSent:                 1,
		OpensReceived:           1,
		OpensSent:               1,
		NotificationsReceived:   0,
		NotificationsSent:       0,
		RefreshReceived:         0,
		RefreshSent:             0,
		ConnectionsEstablished:  2,
		ConnectionsDropped:      1,
		FlapCount:               1,
		ConnectRetryCounter:     3,
		NegotiationComplete:     true,
		NegotiatedASN4:          true,
		NegotiatedRouteRefresh:  true,
		NegotiatedHoldTime:      90 * time.Second,
		NegotiatedKeepaliveTime: 30 * time.Second,
		LastNotifTime:           time.Now().UTC().Add(-time.Hour),
		LastNotifCode:           6,
		LastNotifSubcode:        2,
		LastNotifDirection:      plugin.NotifSent,
	}
}

// rootObject returns the top-level JSON object of a handler response.
func rootObject(t *testing.T, resp *plugin.Response) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	return decoded
}

// firstListRow answers the first row of an answer that is the list of rows
// itself, as `show bgp peer` answers, taken through the JSON encoding.
func firstListRow(t *testing.T, resp *plugin.Response) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal(encoded, &rows), "the answer is not a list of rows: %s", encoded)
	require.NotEmpty(t, rows)
	return rows[0]
}

// arrayRowOf answers the first row of an answer whose rows are an array.
func arrayRowOf(envelope string) func(*testing.T, *plugin.Response) map[string]any {
	return func(t *testing.T, resp *plugin.Response) map[string]any {
		t.Helper()
		rows := decodedEnvelope(t, resp, envelope)
		list, isList := rows.([]any)
		require.True(t, isList, "%q holds %T, want an array of rows", envelope, rows)
		require.NotEmpty(t, list)
		record, isRecord := list[0].(map[string]any)
		require.True(t, isRecord)
		return record
	}
}

// decodedEnvelope takes an answer through the JSON encoding an operator's chain
// reads it after, so a key that only the encoding produces is present and a
// typed value that the encoding changes is compared in its encoded form.
func decodedEnvelope(t *testing.T, resp *plugin.Response, envelope string) any {
	t.Helper()

	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	rows, held := decoded[envelope]
	require.True(t, held, "the answer holds no %q: %s", envelope, encoded)
	return rows
}

// sortedKeys names a record's keys for a failure message.
func sortedKeys(row map[string]any) []string {
	names := make([]string, 0, len(row))
	for name := range row {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// TestPeerDetailShowsEmptyPolicyFinal exercises the detail handler with a
// configured empty policy and an automatic-only policy, then reads its JSON.
func TestPeerDetailShowsEmptyPolicyFinal(t *testing.T) {
	peer := fullyPopulatedPeer()
	peer.ImportPolicy = &plugin.PolicyInfo{Final: "deny"}
	peer.ExportPolicy = &plugin.PolicyInfo{Filters: []string{"rfc:no-self-as"}}
	ctx := newTestContext(&mockReactor{peers: []plugin.PeerInfo{peer}})
	resp, err := handleBgpPeers(ctx, peerLimitArgs(peer.Address.String()))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	row := firstListRow(t, resp)
	require.Equal(t, map[string]any{"filters": nil, "final": "deny"}, row["import-policy"])
	require.Equal(t, map[string]any{"filters": []any{"rfc:no-self-as"}}, row["export-policy"])
}

// TestPeerDetailShowsRFC8212DefaultFinal checks that peer detail keeps the
// RFC 8212 marker on a default reject and an undetermined final, so an operator
// can tell a reject nobody configured from one they did. Method: run the detail
// handler over a peer carrying both and read its JSON.
func TestPeerDetailShowsRFC8212DefaultFinal(t *testing.T) {
	peer := fullyPopulatedPeer()
	peer.ImportPolicy = &plugin.PolicyInfo{Final: plugin.PolicyFinalReject, FinalSource: plugin.PolicyFinalSourceRFC8212}
	peer.ExportPolicy = &plugin.PolicyInfo{Filters: []string{"rfc:no-self-as"}, Final: plugin.PolicyFinalUndetermined}
	ctx := newTestContext(&mockReactor{peers: []plugin.PeerInfo{peer}})
	resp, err := handleBgpPeers(ctx, peerLimitArgs(peer.Address.String()))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	row := firstListRow(t, resp)
	require.Equal(t, map[string]any{"filters": nil, "final": "deny", "final-source": "rfc8212"}, row["import-policy"])
	require.Equal(t, map[string]any{"filters": []any{"rfc:no-self-as"}, "final": "undetermined"}, row["export-policy"])
}
