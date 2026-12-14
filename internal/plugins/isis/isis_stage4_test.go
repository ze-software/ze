// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 structured envelopes, metadata, and pipes for show isis*
// Related: register.go -- commandDecls, pipeDecls, and ChildBoundary registration
// Related: show_views.go -- structured envelopes and pipe handlers
// Related: cmd_show.go -- builtin RPC proxies

package isis

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func registerISISPipesForTest(t *testing.T) {
	t.Helper()
	const owner = "test-isis-stage4"
	var filters []command.PluginPipeFilter
	for _, decl := range pipeDecls() {
		kind, ok := command.PipeArgKindNamed(decl.Argument)
		if !ok {
			t.Fatalf("unknown pipe arg kind %q on %q %q", decl.Argument, decl.Command, decl.Name)
		}
		var keyKinds map[string]string
		for _, kv := range decl.KeyValues {
			if keyKinds == nil {
				keyKinds = make(map[string]string, len(decl.KeyValues))
			}
			keyKinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name:        decl.Name,
				Description: decl.Description,
				Argument:    kind,
				Keys:        decl.Keys,
				KeyKinds:    keyKinds,
			},
		})
	}
	decls := commandDecls()
	if err := rpc.ValidateCommandDeclarations(decls, pipeDecls()); err != nil {
		t.Fatalf("ValidateCommandDeclarations: %v", err)
	}
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	if err := command.RegisterPluginPipeFilters(owner, cmds, filters); err != nil {
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
	// The default selector, as Stage 1 records it, so
	// command.CanonicalLine judges the words typed after a command.
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(decls)); err != nil {
		t.Fatalf("RegisterPluginCommandDeclarations: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(owner) })
}

func newStage4PopulatedEngine(t *testing.T) *engine {
	t.Helper()
	cfgJSON := `{"isis":{` +
		`"net":"49.0001.0000.0000.0001.00",` +
		`"hostname":"ze-r1",` +
		`"interfaces":{"interface":{` +
		`"eth0":{"circuit-type":"point-to-point","metric":"10","address-family":["ipv4-unicast","ipv6-unicast"]},` +
		`"lo":{"passive":"true","metric":"1"}` +
		`}}}}`
	eng := startedEngine(t, cfgJSON)
	t.Cleanup(eng.shutdown)

	area := eng.cfg.NETs[0].AreaID()
	peerSys := types.SystemID{0, 0, 0, 0, 0, 2}

	// Bring up a dual-stack P2P adjacency on eth0 carrying IPv4 (192.0.2.2) and
	// IPv6 link-local (fe80::2) so neighbor and dual-stack SPF next-hops resolve.
	eng.circuitsMu.RLock()
	c := eng.circuitByName["eth0"]
	eng.circuitsMu.RUnlock()
	require.NotNil(t, c, "eth0 circuit must be open")

	var areaScratch [13]byte
	an := area.WriteTo(areaScratch[:], 0)
	areaVal := append([]byte{byte(an)}, areaScratch[:an]...)
	v6LL := netip.MustParseAddr("fe80::2").As16()
	hello := &packet.P2PHello{
		CircuitType:    packet.CircuitL1L2,
		SystemID:       peerSys,
		HoldingTime:    30,
		LocalCircuitID: 1,
		TLVs: []packet.TLV{
			{Type: packet.TLVAreaAddresses, Value: areaVal},
			{Type: packet.TLVProtocolsSupported, Value: []byte{packet.NLPIDIPv4, packet.NLPIDIPv6}},
			{Type: packet.TLVIPInterfaceAddress, Value: []byte{192, 0, 2, 2}},
			{Type: packet.TLVIPv6InterfaceAddress, Value: v6LL[:]},
		},
	}
	hbuf := make([]byte, hello.EncodedLen())
	hn := hello.WriteTo(hbuf, 0)
	tr := c.Receive(adjacency.SNPA{0x02, 0x00, 0x00, 0x00, 0x00, 0x02}, hbuf[:hn])
	require.True(t, tr.SessionUp, "dual-stack P2P adjacency must reach Up")

	// Inject a peer LSP advertising links back to ze-r1, an IPv4 prefix
	// (198.51.100.0/24), an IPv6 prefix (2001:db8:2::/48), and TLV 137 hostname.
	linkBytes := make([]byte, types.SourceIDLen+types.MetricLen+1)
	metric, err := types.NewMetric(10)
	require.NoError(t, err)
	off := types.NewSourceID(eng.cfg.SystemID, 0).WriteTo(linkBytes, 0)
	metric.WriteTo(linkBytes, off)

	v4TLV := packet.ExtendedIPReachTLV{
		Entries: []packet.ExtIPReachEntry{{
			Metric: types.NewPrefixMetric(20),
			Prefix: netip.MustParsePrefix("198.51.100.0/24"),
		}},
	}
	v4Buf := make([]byte, v4TLV.EncodedLen())
	v4TLV.WriteTo(v4Buf, 0)

	v6TLV := packet.IPv6ReachabilityTLV{
		Entries: []packet.IPv6ReachEntry{{
			Metric: types.NewPrefixMetric(30),
			Prefix: netip.MustParsePrefix("2001:db8:2::/48"),
		}},
	}
	v6Buf := make([]byte, v6TLV.EncodedLen())
	v6TLV.WriteTo(v6Buf, 0)

	peerLSP := &packet.LSP{
		PDUType:           packet.PDUTypeL1LSP,
		RemainingLifetime: 1100,
		LSPID:             types.NewLSPID(types.NewSourceID(peerSys, 0), 0),
		SequenceNumber:    1,
		TypeBlock:         packet.LSPFlagISTypeL1 | packet.LSPFlagISTypeL2,
		TLVs: []packet.TLV{
			{Type: packet.TLVAreaAddresses, Value: areaVal},
			{Type: packet.TLVProtocolsSupported, Value: []byte{packet.NLPIDIPv4, packet.NLPIDIPv6}},
			{Type: packet.TLVExtendedISReach, Value: linkBytes},
			{Type: packet.TLVExtendedIPReach, Value: v4Buf[packet.TLVHeaderLen:]},
			{Type: packet.TLVIPv6Reachability, Value: v6Buf[packet.TLVHeaderLen:]},
			{Type: packet.TLVDynamicHostname, Value: []byte("peer-r2")},
		},
	}
	lspBuf := make([]byte, peerLSP.EncodedLen())
	ln := peerLSP.WriteTo(lspBuf, 0)
	decoded, err := packet.DecodePDU(lspBuf[:ln])
	require.NoError(t, err)
	eng.lsdb.Receive(lsdb.Level1, decoded.LSP, lspBuf[:ln], false)
	packet.ReleaseTLVs(decoded.LSP.TLVs)

	// Run SPF synchronously so IPv4 routes, IPv6 routes, and SPF log entries are populated.
	eng.spf.SetSPFLogTrigger("lsdb-change")
	eng.spf.Run()

	return eng
}

func execISISRaw(t *testing.T, eng *engine, cmd string, pipes []sdk.PipeOperation) []byte {
	t.Helper()
	status, data, err := eng.executeCommand(cmd, pipes)
	require.NoError(t, err, "command %q pipes %+v failed", cmd, pipes)
	require.Equal(t, rpc.StatusDone, status, "command %q status", cmd)
	raw, err := json.Marshal(data)
	require.NoError(t, err, "marshal %q", cmd)
	return raw
}

func decodeJSONObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var obj map[string]any
	require.NoError(t, json.Unmarshal(raw, &obj), "payload must be a JSON object: %s", string(raw))
	return obj
}

// VALIDATES: AC-1, both standard views reach the IS-IS handler for each subject.
// PREVENTS: a missing registration silently substituting a generic view for
// the counts and health fields the IS-IS handler computes.
func TestISISStage4StandardViews(t *testing.T) {
	registerISISPipesForTest(t)
	eng := newStage4PopulatedEngine(t)
	for _, tc := range []struct {
		cmd, status, summary string
	}{
		{cmdShowISIS, "healthy", "routes-total"},
		{cmdShowNeighbor, "neighbors-total", "neighbors-total"},
		{cmdShowDatabase, "lsps-total", "lsps-total"},
		{cmdShowRoute, "routes-total", "routes-total"},
		{cmdShowInterface, "interfaces-total", "interfaces-total"},
		{cmdShowHostname, "hostnames-total", "hostnames-total"},
		{cmdShowSPFLog, "runs-total", "runs-total"},
	} {
		for view, field := range map[string]string{"status": tc.status, "summary": tc.summary} {
			t.Run(tc.cmd+" | "+view, func(t *testing.T) {
				line, err := command.ReadDispatchLine(tc.cmd + " | " + view)
				require.NoError(t, err)
				require.NoError(t, line.ResidualRefusal())
				ops := line.DeclaredOperations()
				require.Len(t, ops, 1)
				require.Equal(t, view, ops[0].Name)
				raw := execISISRaw(t, eng, tc.cmd, []sdk.PipeOperation{sdk.PipeOperation(ops[0])})
				answer, text, failure := line.ApplyAnswerStep(string(raw))
				require.Empty(t, failure)
				require.False(t, text)
				require.Contains(t, decodeJSONObject(t, []byte(answer)), field)
			})
		}
	}
}

// VALIDATES: AC-1, AC-13, the family selector uses the IS-IS vocabulary.
// PREVENTS: the default route selector drifting from its explicit typed key.
func TestISISStage4RouteLimitKey(t *testing.T) {
	registerISISPipesForTest(t)
	selector, found := command.DefaultSelectorForCommand(cmdShowRoute)
	require.True(t, found)
	key, ok := selector.Key()
	require.True(t, ok)
	require.Equal(t, "family", key)
	for _, op := range command.PipeFiltersForCommand(cmdShowRoute) {
		if op.Name == "limit" {
			require.Contains(t, op.Keys, key)
			require.Equal(t, "isis-route-family", op.KeyKinds[key])
			return
		}
	}
	t.Fatal("show isis route has no | limit operation")
}

// TestISISStage4DeclarationsAndParity verifies the exact surviving 7 show isis*
// commands, retired command absence across Go/YANG/RPC registries, registry vs
// SDK declaration parity, Stage 1 shape/pipe validation, and ChildBoundary
// isolation.
//
// VALIDATES: spec-cli-command-rationalization-families AC-1 and AC-6 for IS-IS.
// PREVENTS: retired `show isis database detail` or `show isis route ipv6`
// surviving as hidden or registered commands, registry/SDK declaration drift,
// or parent `show isis` pipes leaking to child subjects.
func TestISISStage4DeclarationsAndParity(t *testing.T) {
	registerISISPipesForTest(t)

	// 1. Exact surviving 7 show commands + 2 clear commands in commandDecls().
	wantShow := map[string]struct {
		shape         string
		addressFields []string
	}{
		cmdShowISIS:      {shape: shapeDoc},
		cmdShowNeighbor:  {shape: shapeTab, addressFields: []string{colIPv4, colIPv6}},
		cmdShowDatabase:  {shape: shapeTab},
		cmdShowRoute:     {shape: shapeTab, addressFields: []string{"prefix", colNextHop}},
		cmdShowInterface: {shape: shapeTab},
		cmdShowHostname:  {shape: shapeTab},
		cmdShowSPFLog:    {shape: shapeTab},
	}

	// Whether a command is hidden is its node's ze:hidden, on the node or an
	// ancestor, so each declared command is judged on the registered tree.
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)
	decls := commandDecls()
	showFound := make(map[string]sdk.CommandDecl)
	for i := range decls {
		d := decls[i]
		path := strings.Fields(d.Name)
		require.NotNil(t, command.FindNode(tree, path), "command %q has no node in the registered command schema", d.Name)
		require.False(t, command.HiddenAtPath(tree, path), "command %q must not be hidden", d.Name)
		if strings.HasPrefix(d.Name, "show ") {
			showFound[d.Name] = d
		}
	}
	require.Len(t, showFound, len(wantShow), "surviving show isis* command count must be 7")
	for path, want := range wantShow {
		decl, exists := showFound[path]
		require.True(t, exists, "missing surviving command %q", path)
		require.Equal(t, want.shape, decl.Shape, "command %q shape", path)
		require.NotEmpty(t, decl.Columns, "command %q must declare human-first Columns", path)
		require.Equal(t, want.addressFields, decl.AddressFields, "command %q AddressFields", path)
	}
	for _, retired := range []string{"show isis database detail", "show isis route ipv6"} {
		_, exists := showFound[retired]
		require.False(t, exists, "retired command %q must be removed from commandDecls()", retired)
	}

	// 2. Stage 1 shape conversion succeeds on every declared command.
	shapes, err := command.PluginShapesFromDecls(decls)
	require.NoError(t, err)
	require.Len(t, shapes, len(wantShow))

	// 3. registry.Registration matches commandDecls() and pipeDecls() 100%.
	reg := registry.Lookup(componentName)
	require.NotNil(t, reg, "isis plugin must be registered in registry")
	require.True(t, reflect.DeepEqual(commandDecls(), reg.Commands), "registry.Registration.Commands must match commandDecls()")
	require.True(t, reflect.DeepEqual(pipeDecls(), reg.Pipes), "registry.Registration.Pipes must match pipeDecls()")

	// 4. Builtin RPC registrations contain the 7 surviving show + 2 clear RPCs
	// and omit retired ze-isis:show-database-detail / ze-isis:show-route-ipv6.
	byMethod := make(map[string]pluginserver.RPCRegistration)
	for _, r := range pluginserver.AllBuiltinRPCs() {
		byMethod[r.WireMethod] = r
	}
	for method, wantCmd := range map[string]string{
		"ze-isis:show-isis":       cmdShowISIS,
		"ze-isis:show-neighbor":   cmdShowNeighbor,
		"ze-isis:show-database":   cmdShowDatabase,
		"ze-isis:show-route":      cmdShowRoute,
		"ze-isis:show-interface":  cmdShowInterface,
		"ze-isis:show-hostname":   cmdShowHostname,
		"ze-isis:show-spf-log":    cmdShowSPFLog,
		"ze-isis:clear-adjacency": cmdClearAdjacency,
		"ze-isis:clear-counters":  cmdClearCounters,
	} {
		r, exists := byMethod[method]
		require.True(t, exists, "missing builtin RPC %q", method)
		require.NotNil(t, r.Handler, "nil handler on RPC %q", method)
		require.Equal(t, wantCmd, r.PluginCommand, "PluginCommand mismatch on %q", method)
	}
	for _, retiredMethod := range []string{"ze-isis:show-database-detail", "ze-isis:show-route-ipv6"} {
		_, exists := byMethod[retiredMethod]
		require.False(t, exists, "retired RPC %q must not be registered", retiredMethod)
	}

	// 5. Source ze-isis-cmd.yang declares ze-isis:show-isis and deletes retired nodes.
	yangBytes, err := os.ReadFile("yang/ze-isis-cmd.yang")
	require.NoError(t, err)
	yangText := string(yangBytes)
	require.Contains(t, yangText, `ze:command "ze-isis:show-isis"`)
	require.NotContains(t, yangText, `ze:command "ze-isis:show-database-detail"`)
	require.NotContains(t, yangText, `ze:command "ze-isis:show-route-ipv6"`)

	// 6. ChildBoundary isolates `show isis` from unknown children and from sibling subjects.
	unknownChild := command.DeclaredForCommand("show isis nonexistent")
	require.False(t, unknownChild.ShapeDeclared, "ChildBoundary must prevent show isis shape leaking to unknown child")
	require.Empty(t, unknownChild.Operations, "ChildBoundary must prevent show isis pipes leaking to unknown child")

	// `show isis route` has `| limit family`, while `show isis neighbor` does not.
	routeDecl := command.DeclaredForCommand(cmdShowRoute)
	hasLimitFamily := false
	for _, op := range routeDecl.Operations {
		if op.Name == pipeOpLimit {
			require.Equal(t, command.ArgText, op.Argument)
			require.Equal(t, []string{limitKeyFamily}, op.Keys)
			hasLimitFamily = true
		}
	}
	require.True(t, hasLimitFamily, "show isis route must declare | limit family")

	// Pipe partitioner accepts all declared pipe chains.
	for _, line := range []string{
		"show isis | status",
		"show isis | summary",
		"show isis neighbor | status",
		"show isis neighbor | summary",
		"show isis database | depth 2",
		"show isis database | recursive",
		"show isis database | status",
		"show isis database | summary",
		"show isis route | limit family ipv4",
		"show isis route | limit family ipv6",
		"show isis route | limit family ipv6/unicast",
		"show isis route | status",
		"show isis route | summary",
		"show isis interface | status",
		"show isis interface | summary",
		"show isis hostname | status",
		"show isis hostname | summary",
		"show isis spf-log | status",
		"show isis spf-log | summary",
	} {
		_, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, "")
		require.Empty(t, errMsg, "pipe chain %q unexpectedly refused", line)
	}
}

// TestISISStage4PayloadContractsAndPipes verifies that all 7 surviving
// `show isis*` commands emit named JSON object envelopes passing
// `commandtest.AssertCommandPayloadContract`, implement lazy TLV expansion on
// `show isis database | depth 2` / `| recursive`, narrow routes on
// `show isis route | limit family ipv4|ipv6`, and refuse invalid inputs and
// retired command paths.
//
// VALIDATES: spec-cli-command-rationalization-families AC-1 and AC-6 end-to-end.
// PREVENTS: bare JSON array payloads, eager TLV decoding on bare database
// queries, missing IPv4/IPv6 family narrowing, or silent acceptance of invalid
// family names or retired subcommand paths.
func TestISISStage4PayloadContractsAndPipes(t *testing.T) {
	registerISISPipesForTest(t)
	eng := newStage4PopulatedEngine(t)

	// 1. All 7 surviving commands pass Gate 4 AssertCommandPayloadContract.
	for _, cmd := range []string{
		cmdShowISIS,
		cmdShowNeighbor,
		cmdShowDatabase,
		cmdShowRoute,
		cmdShowInterface,
		cmdShowHostname,
		cmdShowSPFLog,
	} {
		raw := execISISRaw(t, eng, cmd, nil)
		commandtest.AssertCommandPayloadContract(t, cmd, raw)
	}

	// 2. Bare `show isis`, `| status`, `| summary`, and mutual exclusion.
	overview := decodeJSONObject(t, execISISRaw(t, eng, cmdShowISIS, nil))
	require.Equal(t, true, overview["configured"])
	require.Equal(t, "0000.0000.0001", overview["system-id"])
	require.Equal(t, "ze-r1", overview["hostname"])
	require.Equal(t, float64(2), overview["interfaces-total"])
	require.Equal(t, float64(1), overview["interfaces-active"])
	require.Equal(t, float64(1), overview["adjacencies-up"])
	lspsL1, isNumber := overview["lsps-l1"].(float64)
	require.True(t, isNumber, "lsps-l1 = %#v, want a number", overview["lsps-l1"])
	require.GreaterOrEqual(t, lspsL1, float64(2))
	require.Equal(t, float64(1), overview["routes-ipv4"])
	require.Equal(t, float64(1), overview["routes-ipv6"])
	spfRuns, isNumber := overview["spf-runs"].(float64)
	require.True(t, isNumber, "spf-runs = %#v, want a number", overview["spf-runs"])
	require.GreaterOrEqual(t, spfRuns, float64(1))

	statusObj := decodeJSONObject(t, execISISRaw(t, eng, cmdShowISIS, []sdk.PipeOperation{{Name: pipeOpStatus}}))
	require.Equal(t, true, statusObj["configured"])
	require.Equal(t, true, statusObj["healthy"])
	require.Equal(t, float64(1), statusObj["adjacencies-up"])

	summaryObj := decodeJSONObject(t, execISISRaw(t, eng, cmdShowISIS, []sdk.PipeOperation{{Name: pipeOpSummary}}))
	require.Equal(t, true, summaryObj["configured"])
	require.Equal(t, float64(2), summaryObj["routes-total"])
	_, hasNETs := summaryObj["nets"]
	require.False(t, hasNETs, "show isis | summary must stay compact without nets array")

	st, _, err := eng.executeCommand(cmdShowISIS, []sdk.PipeOperation{
		{Name: pipeOpStatus},
		{Name: pipeOpSummary},
	})
	require.Error(t, err)
	require.Equal(t, rpc.StatusError, st)

	// 3. `show isis database`: bare and `| depth 1` stay lazy (no `tlvs`);
	// `| depth 2` and `| recursive` lazily decode and emit `tlvs`.
	bareDB := decodeJSONObject(t, execISISRaw(t, eng, cmdShowDatabase, nil))
	bareLSPs, ok := bareDB["lsps"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, bareLSPs)
	bareRow0, ok := bareLSPs[0].(map[string]any)
	require.True(t, ok)
	_, hasBareTLVs := bareRow0["tlvs"]
	require.False(t, hasBareTLVs, "bare show isis database must stay lazy and omit tlvs")

	depth1DB := decodeJSONObject(t, execISISRaw(t, eng, cmdShowDatabase, []sdk.PipeOperation{
		{Name: pipeOpDepth, Args: []string{"1"}},
	}))
	depth1LSPs, ok := depth1DB["lsps"].([]any)
	require.True(t, ok)
	depth1Row0, ok := depth1LSPs[0].(map[string]any)
	require.True(t, ok)
	_, hasDepth1TLVs := depth1Row0["tlvs"]
	require.False(t, hasDepth1TLVs, "show isis database | depth 1 must omit tlvs")

	for _, pipeSet := range [][]sdk.PipeOperation{
		{{Name: pipeOpDepth, Args: []string{"2"}}},
		{{Name: pipeOpRecursive}},
	} {
		raw := execISISRaw(t, eng, cmdShowDatabase, pipeSet)
		commandtest.AssertCommandPayloadContract(t, cmdShowDatabase, raw)
		detailDB := decodeJSONObject(t, raw)
		detailLSPs, isArr := detailDB["lsps"].([]any)
		require.True(t, isArr)
		require.NotEmpty(t, detailLSPs)
		foundTLVs := false
		for _, item := range detailLSPs {
			row, isObj := item.(map[string]any)
			require.True(t, isObj)
			tlvs, hasTLVs := row["tlvs"].([]any)
			require.True(t, hasTLVs, "expanded database row must include tlvs array")
			if len(tlvs) > 0 {
				foundTLVs = true
			}
		}
		require.True(t, foundTLVs, "expanded database must include decoded TLVs")
	}

	st, _, err = eng.executeCommand(cmdShowDatabase, []sdk.PipeOperation{
		{Name: pipeOpDepth, Args: []string{"0"}},
	})
	require.Error(t, err)
	require.Equal(t, rpc.StatusError, st)

	// 4. `show isis route`: bare returns IPv4 + IPv6; `| limit family` narrows cleanly.
	bareRoutes := decodeJSONObject(t, execISISRaw(t, eng, cmdShowRoute, nil))
	allRoutes, ok := bareRoutes["routes"].([]any)
	require.True(t, ok)
	require.Len(t, allRoutes, 2, "bare show isis route must include both IPv4 and IPv6 routes")

	for _, famArg := range []string{"ipv4", "ipv4/unicast"} {
		raw := execISISRaw(t, eng, cmdShowRoute, []sdk.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyFamily, famArg}},
		})
		commandtest.AssertCommandPayloadContract(t, cmdShowRoute, raw)
		obj := decodeJSONObject(t, raw)
		rows, isArr := obj["routes"].([]any)
		require.True(t, isArr)
		require.Len(t, rows, 1, "limit family %s must return 1 IPv4 route", famArg)
		row0, isObject := rows[0].(map[string]any)
		require.True(t, isObject, "route row = %#v, want an object", rows[0])
		require.Equal(t, familyIPv4, row0["family"])
		require.Equal(t, "198.51.100.0/24", row0["prefix"])
	}

	for _, famArg := range []string{"ipv6", "ipv6/unicast"} {
		raw := execISISRaw(t, eng, cmdShowRoute, []sdk.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyFamily, famArg}},
		})
		commandtest.AssertCommandPayloadContract(t, cmdShowRoute, raw)
		obj := decodeJSONObject(t, raw)
		rows, isArr := obj["routes"].([]any)
		require.True(t, isArr)
		require.Len(t, rows, 1, "limit family %s must return 1 IPv6 route", famArg)
		row0, isObject := rows[0].(map[string]any)
		require.True(t, isObject, "route row = %#v, want an object", rows[0])
		require.Equal(t, familyIPv6, row0["family"])
		require.Equal(t, "2001:db8:2::/48", row0["prefix"])
	}

	// A family the dispatcher did not judge (it refuses `ipv99` by the
	// isis-route-family kind, TestISISRouteFamilyJudgedByDispatcher) is refused
	// by the engine as an internal error, never answered; an unknown limit key
	// is refused too.
	st, _, err = eng.executeCommand(cmdShowRoute, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyFamily, "ipv99"}},
	})
	require.Error(t, err)
	require.Equal(t, rpc.StatusError, st)
	require.Contains(t, err.Error(), "internal error")
	require.Contains(t, err.Error(), "show isis route | limit family ipv6")

	st, _, err = eng.executeCommand(cmdShowRoute, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{"peer", "192.0.2.2"}},
	})
	require.Error(t, err)
	require.Equal(t, rpc.StatusError, st)

	// 5. `| status` and `| summary` across remaining table subjects.
	for _, tc := range []struct {
		cmd        string
		listKey    string
		summaryKey string
	}{
		{cmdShowNeighbor, "neighbors", "neighbors-total"},
		{cmdShowDatabase, "lsps", "lsps-total"},
		{cmdShowRoute, "routes", "routes-total"},
		{cmdShowInterface, "interfaces", "interfaces-total"},
		{cmdShowHostname, "hostnames", "hostnames-total"},
		{cmdShowSPFLog, "entries", "runs-total"},
	} {
		stObj := decodeJSONObject(t, execISISRaw(t, eng, tc.cmd, []sdk.PipeOperation{{Name: pipeOpStatus}}))
		_, hasList := stObj[tc.listKey].([]any)
		require.True(t, hasList, "%s | status must retain %q list", tc.cmd, tc.listKey)
		_, hasCount := stObj[tc.summaryKey]
		require.True(t, hasCount, "%s | status must include %q", tc.cmd, tc.summaryKey)

		sumObj := decodeJSONObject(t, execISISRaw(t, eng, tc.cmd, []sdk.PipeOperation{{Name: pipeOpSummary}}))
		_, sumHasList := sumObj[tc.listKey]
		require.False(t, sumHasList, "%s | summary must omit %q list", tc.cmd, tc.listKey)
		_, sumHasCount := sumObj[tc.summaryKey]
		require.True(t, sumHasCount, "%s | summary must include %q", tc.cmd, tc.summaryKey)
	}

	// 6. `show isis database detail` is refused by the dispatcher, before any
	// handler runs: `detail` is the default `lsp-id` selector's value, which
	// that key's type refuses, so the line gets the ordinary leftover-word
	// refusal with the `| limit lsp-id` form as its fix (AC-10; no former
	// spelling keeps a refusal of its own, the 2026-12-13 row of
	// docs/architecture/api/commands.md), and the engine serves no command of
	// that name.
	_, err = command.CanonicalLine("show isis database detail")
	leftover, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "show isis database detail: want an operator refusal, got %v", err)
	require.Equal(t, `"show isis database detail" holds the word detail, which show isis database does not take`, leftover.Problem())
	require.True(t, strings.HasPrefix(leftover.Why(), "show isis database declares no argument or view that takes them; "), "why %q", leftover.Why())
	require.True(t, strings.HasPrefix(leftover.Fix(), "show isis database | limit "+colLSPID+" "), "fix %q", leftover.Fix())

	st, _, err = eng.executeCommand("show isis database detail", nil)
	require.Error(t, err)
	require.Equal(t, rpc.StatusError, st)
	require.Contains(t, err.Error(), "unknown command")

	// `show isis route ipv6` is no longer refused: `show isis route` declares
	// `family` its default selector, so the dispatcher runs it as its pipe form
	// before the command runs (AC-9), and the engine knows no such command.
	line, err := command.CanonicalLine("show isis route ipv6")
	require.NoError(t, err)
	require.Equal(t, "show isis route | limit family ipv6", line)

	st, _, err = eng.executeCommand("show isis route ipv6", nil)
	require.Error(t, err)
	require.Equal(t, rpc.StatusError, st)
	require.Contains(t, err.Error(), "unknown command")
}
