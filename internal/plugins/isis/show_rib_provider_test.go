// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- IS-IS answers show rib isis as a protocol provider
// Related: show_rib_provider.go -- the provider, its rows and the forwarded keys and views under test

package isis

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// ribTestRoutesV4 and ribTestRoutesV6 are the snapshot the provider tests
// read: an IPv4 level-2 route over two equal-cost next hops, an external
// IPv4 route selected on its external metric, an IPv4 route more specific
// than it, an up/down IPv6 route, and an IPv6 route whose only next hop is an
// Up adjacency that cannot forward IPv6.
func ribTestRoutesV4() []spf.RouteSnapshotEntry {
	return []spf.RouteSnapshotEntry{
		{
			Prefix: netip.MustParsePrefix("10.0.0.0/24"), Metric: 20, Level: spf.Level2,
			NextHops: []spf.RouteSnapshotHop{
				{Addr: netip.MustParseAddr("192.0.2.1"), Interface: "eth0"},
				{Addr: netip.MustParseAddr("192.0.2.2"), Interface: "eth1"},
			},
		},
		{
			Prefix: netip.MustParsePrefix("10.1.0.0/16"), Metric: 30, Level: spf.Level1,
			External: true, ExternalMetric: true, InternalMetric: 5,
			NextHops: []spf.RouteSnapshotHop{{Addr: netip.MustParseAddr("192.0.2.1"), Interface: "eth0"}},
		},
		{
			Prefix: netip.MustParsePrefix("10.1.2.0/24"), Metric: 40, Level: spf.Level1,
			NextHops: []spf.RouteSnapshotHop{{Addr: netip.MustParseAddr("192.0.2.2"), Interface: "eth1"}},
		},
	}
}

func ribTestRoutesV6() []spf.RouteSnapshotEntry {
	return []spf.RouteSnapshotEntry{
		{
			Prefix: netip.MustParsePrefix("2001:db8::/32"), Metric: 50, Level: spf.Level2, UpDown: true,
			NextHops: []spf.RouteSnapshotHop{{Addr: netip.MustParseAddr("fe80::2"), Interface: "eth0"}},
		},
		{
			Prefix: netip.MustParsePrefix("2001:db8:1::/48"), Metric: 60, Level: spf.Level1,
			NextHops: []spf.RouteSnapshotHop{{Unsupported: true}},
		},
	}
}

// ribTestAnswer runs the forwarded operations over the test snapshot and
// answers the JSON object the dispatcher would receive.
func ribTestAnswer(t *testing.T, routesV4, routesV6 []spf.RouteSnapshotEntry, pipes ...sdk.PipeOperation) map[string]any {
	t.Helper()
	query, err := parseRIBProviderQuery(pipes)
	require.NoError(t, err, "forwarded operations %+v", pipes)
	raw, err := json.Marshal(ribProviderAnswer(routesV4, routesV6, &query))
	require.NoError(t, err)
	var answer map[string]any
	require.NoError(t, json.Unmarshal(raw, &answer), "answer: %s", raw)
	return answer
}

// ribTestRows answers the rows of an answer, each a JSON object.
func ribTestRows(t *testing.T, answer map[string]any) []map[string]any {
	t.Helper()
	list, ok := answer["routes"].([]any)
	require.True(t, ok, "answer carries a routes list: %v", answer)
	rows := make([]map[string]any, 0, len(list))
	for _, item := range list {
		row, isObject := item.(map[string]any)
		require.True(t, isObject, "a row is an object: %v", item)
		rows = append(rows, row)
	}
	return rows
}

// ribTestPrefix answers a row's prefix, failing the test when it is not text.
func ribTestPrefix(t *testing.T, row map[string]any) string {
	t.Helper()
	prefix, isText := row["prefix"].(string)
	require.True(t, isText, "a row's prefix is text: %v", row)
	return prefix
}

// ribTestAttributes answers a row's attributes, failing the test when they
// are not an object.
func ribTestAttributes(t *testing.T, row map[string]any) map[string]any {
	t.Helper()
	attributes, isObject := row["attributes"].(map[string]any)
	require.True(t, isObject, "a row's attributes are an object: %v", row)
	return attributes
}

// ribTestRowKeys answers each row as "prefix next-hop", the next hop "-" when
// it is null.
func ribTestRowKeys(t *testing.T, answer map[string]any) []string {
	t.Helper()
	var keys []string
	for _, row := range ribTestRows(t, answer) {
		hop, isText := row["next-hop"].(string)
		if !isText {
			hop = "-"
		}
		keys = append(keys, ribTestPrefix(t, row)+" "+hop)
	}
	return keys
}

func limitOp(key, value string) sdk.PipeOperation {
	return sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{key, value}}
}

// VALIDATES: AC-3, AC-11 -- IS-IS registers the isis provider of show rib,
// keyed by its redistribution protocol name, answering through a hidden
// command its plugin declares and a builtin proxy fronts, for ipv4/unicast and
// ipv6/unicast, with no key, view or redirect of its own.
// PREVENTS: a provider keyed by a name the route-protocol kind does not hold,
// a hidden command nothing serves, or a family list wider than what IS-IS
// computes.
func TestISISProtocolProviderDeclared(t *testing.T) {
	provider, found := command.ProtocolProviderFor("show rib", "isis")
	require.True(t, found, "the isis provider of show rib is registered")
	assert.Equal(t, "isis", provider.Protocol)
	assert.Contains(t, redistevents.ProtocolNames(), provider.Protocol,
		"the provider is keyed by a name the redistribution protocol registry holds")
	assert.Equal(t, cmdShowRIBProvider, provider.HiddenCommand)
	assert.Equal(t, []string{"ipv4/unicast", "ipv6/unicast"}, provider.Families)
	assert.Empty(t, provider.Keys, "IS-IS adds no | limit key")
	assert.Empty(t, provider.Views, "IS-IS adds no view")
	assert.Empty(t, provider.Redirect, "IS-IS adds no leftover-word redirect")

	declared := false
	for _, decl := range commandDecls() {
		if decl.Name == cmdShowRIBProvider {
			declared = true
		}
	}
	assert.True(t, declared, "the plugin declares the hidden command it answers on")

	var proxy *plugindispatch.RPCRegistration
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		if r.WireMethod == "ze-isis:show-rib" {
			proxy = &r
		}
	}
	require.NotNil(t, proxy, "a builtin proxy fronts the hidden command")
	assert.Equal(t, cmdShowRIBProvider, proxy.PluginCommand)
	assert.NotNil(t, proxy.Handler)
}

// VALIDATES: AC-1, AC-6 -- the provider answers the show rib routes envelope:
// one flat row per equal-cost next hop, every core key on every row, the core
// fields IS-IS holds no value for null, canonical families, every field of an
// IS-IS route and of its next hop at top level or under attributes, and an
// unsupported hop's next hop and interface null.
// PREVENTS: a lost route fact, a zero written where IS-IS holds no value, a
// nested next-hop list, or a shorthand family.
func TestISISProviderUnifiedEnvelope(t *testing.T) {
	answer := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6())
	rows := ribTestRows(t, answer)
	require.Len(t, rows, 6, "one row per next hop: two for the equal-cost route, one for each other route")

	coreKeys := []string{"prefix", "family", "protocol", "selected", "next-hop", "interface", "distance",
		"metric", "age", "table", "route-type", "hidden", "hidden-reason", "ecmp-paths"}
	for i, row := range rows {
		for _, key := range coreKeys {
			assert.Containsf(t, row, key, "row %d carries the core key %s", i, key)
		}
		assert.Equalf(t, "isis", row["protocol"], "row %d protocol", i)
		assert.Equalf(t, true, row["selected"], "row %d is a path IS-IS chose", i)
		assert.Equalf(t, false, row["hidden"], "row %d is not hidden", i)
		assert.Nilf(t, row["hidden-reason"], "row %d hidden-reason", i)
		assert.Nilf(t, row["distance"], "row %d distance", i)
		assert.Nilf(t, row["age"], "row %d age", i)
		assert.Nilf(t, row["route-type"], "row %d route-type", i)
		assert.Equalf(t, "default", row["table"], "row %d table", i)
		assert.IsTypef(t, map[string]any{}, row["attributes"], "row %d carries attributes", i)
	}

	// The equal-cost route: one row per next hop, each counting the group.
	for i, hop := range []struct{ addr, iface string }{{"192.0.2.1", "eth0"}, {"192.0.2.2", "eth1"}} {
		row := rows[i]
		assert.Equal(t, "10.0.0.0/24", row["prefix"])
		assert.Equal(t, "ipv4/unicast", row["family"])
		assert.Equal(t, hop.addr, row["next-hop"])
		assert.Equal(t, hop.iface, row["interface"])
		assert.InDelta(t, 20, row["metric"], 0)
		assert.InDelta(t, 2, row["ecmp-paths"], 0, "an equal-cost row counts the group")
		attributes := ribTestAttributes(t, row)
		assert.Equal(t, "l2", attributes["level"])
		assert.Equal(t, false, attributes["unsupported"])
	}

	external := rows[2]
	assert.Equal(t, "10.1.0.0/16", external["prefix"])
	assert.Nil(t, external["ecmp-paths"], "a single-next-hop row writes null, never 1")
	externalAttributes := ribTestAttributes(t, external)
	assert.Equal(t, "l1", externalAttributes["level"])
	assert.Equal(t, true, externalAttributes["external"])
	assert.Equal(t, true, externalAttributes["external-metric"])
	assert.InDelta(t, 5, externalAttributes["internal-metric"], 0)
	assert.Equal(t, false, externalAttributes["up-down"])

	internal := ribTestAttributes(t, rows[3])
	assert.NotContains(t, internal, "internal-metric", "an internal-metric route has no internal metric to report")
	assert.Equal(t, false, internal["external"])

	upDown := rows[4]
	assert.Equal(t, "2001:db8::/32", upDown["prefix"])
	assert.Equal(t, "ipv6/unicast", upDown["family"])
	assert.Equal(t, "fe80::2", upDown["next-hop"])
	assert.Equal(t, true, ribTestAttributes(t, upDown)["up-down"])

	unsupported := rows[5]
	assert.Equal(t, "2001:db8:1::/48", unsupported["prefix"])
	assert.Nil(t, unsupported["next-hop"], "an unsupported hop has no next hop: null, never invalid IP")
	assert.Nil(t, unsupported["interface"], "an unsupported hop has no interface: null, never empty")
	assert.Equal(t, true, ribTestAttributes(t, unsupported)["unsupported"])
}

// VALIDATES: AC-2, AC-4 -- each forwarded shared `| limit` key narrows the
// IS-IS rows with the meaning it has on bare show rib: family, longest match
// per family, exact prefix, covering address, longer prefixes, prefix text,
// next hop, protocol, and the main table.
// PREVENTS: a forwarded key read differently from sysrib, or ignored.
func TestISISProviderSharedLimitKeys(t *testing.T) {
	all := []string{"10.0.0.0/24 192.0.2.1", "10.0.0.0/24 192.0.2.2", "10.1.0.0/16 192.0.2.1",
		"10.1.2.0/24 192.0.2.2", "2001:db8::/32 fe80::2", "2001:db8:1::/48 -"}
	tests := []struct {
		name string
		op   sdk.PipeOperation
		want []string
	}{
		{"family ipv6", limitOp(ribrows.KeyFamily, "ipv6/unicast"), []string{"2001:db8::/32 fe80::2", "2001:db8:1::/48 -"}},
		{"family ipv4", limitOp(ribrows.KeyFamily, "ipv4/unicast"), all[:4]},
		{"longest-match ipv4", limitOp(ribrows.KeyLongestMatch, "10.1.2.3"), []string{"10.1.2.0/24 192.0.2.2"}},
		{"longest-match ipv6", limitOp(ribrows.KeyLongestMatch, "2001:db8:1::1"), []string{"2001:db8:1::/48 -"}},
		{"longest-match none", limitOp(ribrows.KeyLongestMatch, "203.0.113.1"), nil},
		{"exact", limitOp(ribrows.KeyExact, "10.1.0.0/16"), []string{"10.1.0.0/16 192.0.2.1"}},
		{"covering", limitOp(ribrows.KeyCovering, "10.1.2.3"), []string{"10.1.0.0/16 192.0.2.1", "10.1.2.0/24 192.0.2.2"}},
		{"longer", limitOp(ribrows.KeyLonger, "10.1.0.0/16"), []string{"10.1.0.0/16 192.0.2.1", "10.1.2.0/24 192.0.2.2"}},
		{"prefix text", limitOp(ribrows.KeyPrefix, "10.1."), []string{"10.1.0.0/16 192.0.2.1", "10.1.2.0/24 192.0.2.2"}},
		{"next-hop", limitOp(ribrows.KeyNextHop, "192.0.2.2"), []string{"10.0.0.0/24 192.0.2.2", "10.1.2.0/24 192.0.2.2"}},
		{"protocol", limitOp(ribrows.KeyProtocol, "isis"), all},
		{"table default", limitOp(ribrows.KeyTable, "default"), all},
		{"table blue", limitOp(ribrows.KeyTable, "blue"), nil},
		{"table-id 254", limitOp(ribrows.KeyTableID, "254"), all},
		{"table-id 1001", limitOp(ribrows.KeyTableID, "1001"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answer := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6(), tt.op)
			assert.Equal(t, tt.want, ribTestRowKeys(t, answer))
			assert.InDelta(t, len(tt.want), answer["routes-total"], 0, "routes-total counts the kept rows")
		})
	}
}

// VALIDATES: AC-4 -- a valid routing table no IS-IS route sits in answers the
// envelope with no row and every counter 0.
// PREVENTS: a table IS-IS has no route in answered with an error or with
// IS-IS's main-table rows.
func TestISISProviderOtherTableAnswersEmptyEnvelope(t *testing.T) {
	answer := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6(), limitOp(ribrows.KeyTable, "blue"))
	assert.Equal(t, []any{}, answer["routes"], "routes is an empty list, never null")
	for _, counter := range []string{"routes-total", "prefixes-total", "routes-selected",
		"routes-ipv4", "routes-ipv6", "routes-l1", "routes-l2"} {
		assert.InDeltaf(t, 0, answer[counter], 0, "%s is 0", counter)
	}
}

// VALIDATES: AC-2, AC-4 -- the forwarded shared views of show rib narrow or
// replace the IS-IS answer as they do on bare show rib: | best keeps every
// row, | hidden none, | ecmp the equal-cost rows, | totals and | histogram
// count per family.
// PREVENTS: a shared view forwarded to IS-IS refused or ignored.
func TestISISProviderSharedViews(t *testing.T) {
	best := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6(), sdk.PipeOperation{Name: ribrows.ViewBest})
	assert.Len(t, ribTestRows(t, best), 6, "every IS-IS row is selected")

	hidden := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6(), sdk.PipeOperation{Name: ribrows.ViewHidden})
	assert.Empty(t, ribTestRows(t, hidden), "IS-IS hides no route it computed")

	ecmp := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6(), sdk.PipeOperation{Name: ribrows.ViewECMP})
	assert.Equal(t, []string{"10.0.0.0/24 192.0.2.1", "10.0.0.0/24 192.0.2.2"}, ribTestRowKeys(t, ecmp))

	totals := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6(), sdk.PipeOperation{Name: ribrows.ViewTotals})
	raw, err := json.Marshal(totals)
	require.NoError(t, err)
	assert.JSONEq(t, `{"totals":[`+
		`{"family":"ipv4/unicast","protocol":"isis","routes-total":4,"prefixes-total":3,"routes-selected":4},`+
		`{"family":"ipv6/unicast","protocol":"isis","routes-total":2,"prefixes-total":2,"routes-selected":2}]}`, string(raw))

	histogram := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6(), sdk.PipeOperation{Name: ribrows.ViewHistogram})
	raw, err = json.Marshal(histogram)
	require.NoError(t, err)
	assert.JSONEq(t, `{"histogram":[`+
		`{"family":"ipv4/unicast","prefix-length":16,"prefixes":1},`+
		`{"family":"ipv4/unicast","prefix-length":24,"prefixes":2},`+
		`{"family":"ipv6/unicast","prefix-length":32,"prefixes":1},`+
		`{"family":"ipv6/unicast","prefix-length":48,"prefixes":1}]}`, string(raw))
}

// VALIDATES: AC-5 -- the envelope counters count rows, distinct routes and
// selected rows, and beside them the per-family and per-level counters count
// routes, never rows: one IPv4 level-2 route over two equal-cost next hops is
// one route and two rows. The generic | status and | summary of show rib read
// these top-level counters (command.topLevelScalars).
// PREVENTS: a per-level or per-family count lost in the move of IS-IS's routes
// to show rib isis, or counted per next hop.
func TestISISProviderStatusSummary(t *testing.T) {
	answer := ribTestAnswer(t, ribTestRoutesV4()[:1], nil)
	want := map[string]float64{
		"prefixes-total": 1, "routes-total": 2, "routes-selected": 2,
		"routes-ipv4": 1, "routes-ipv6": 0, "routes-l2": 1, "routes-l1": 0,
	}
	for counter, value := range want {
		assert.InDeltaf(t, value, answer[counter], 0, "%s", counter)
	}

	full := ribTestAnswer(t, ribTestRoutesV4(), ribTestRoutesV6())
	fullWant := map[string]float64{
		"prefixes-total": 5, "routes-total": 6, "routes-selected": 6,
		"routes-ipv4": 3, "routes-ipv6": 2, "routes-l2": 2, "routes-l1": 3,
	}
	for counter, value := range fullWant {
		assert.InDeltaf(t, value, full[counter], 0, "%s", counter)
	}
}

// VALIDATES: AC-5, AC-6 -- show rib's generic pipes, which the daemon runs
// over the provider's answer once it returns, read the IS-IS answer: | where
// reaches an IS-IS field under attributes, | sort orders by the core metric,
// | count counts the rows, and | summary and | status answer the envelope's
// counters, the IS-IS per-family and per-level counts among them.
// PREVENTS: an IS-IS answer whose shape the generic pipes cannot read, such as
// attributes a dot path does not reach, or counters | summary drops.
func TestISISProviderAnswerTakesGenericPipes(t *testing.T) {
	routesV4 := ribTestRoutesV4()
	// The equal-cost route gets the highest metric, so | sort metric reorders
	// the rows the answer writes in prefix order.
	routesV4[0].Metric = 100
	raw, err := json.Marshal(ribProviderAnswer(routesV4, ribTestRoutesV6(), &ribrows.Query{}))
	require.NoError(t, err)

	run := func(chain string) map[string]any {
		t.Helper()
		format, refusal := command.ProcessStandalonePipesChecked(chain + " | json")
		require.Emptyf(t, refusal, "%s is a valid chain", chain)
		out := format(string(raw))
		var answer map[string]any
		require.NoErrorf(t, json.Unmarshal([]byte(out), &answer), "%s answers JSON: %s", chain, out)
		return answer
	}
	prefixes := func(answer map[string]any) []string {
		t.Helper()
		var kept []string
		for _, row := range ribTestRows(t, answer) {
			kept = append(kept, ribTestPrefix(t, row))
		}
		return kept
	}

	assert.Equal(t, []string{"10.0.0.0/24", "10.0.0.0/24", "2001:db8::/32"},
		prefixes(run("where attributes.level == l2")), "the nested IS-IS level selects the level-2 rows")
	assert.Equal(t, []string{
		"10.1.0.0/16", "10.1.2.0/24", "2001:db8::/32", "2001:db8:1::/48", "10.0.0.0/24", "10.0.0.0/24",
	}, prefixes(run("sort metric")), "the rows sort by the core metric")
	assert.InDelta(t, 6, run("count")["count"], 0, "| count counts the rows, one per next hop")

	counters := map[string]float64{
		"routes-total": 6, "prefixes-total": 5, "routes-selected": 6,
		"routes-ipv4": 3, "routes-ipv6": 2, "routes-l1": 3, "routes-l2": 2,
	}
	for _, view := range []string{"summary", "status"} {
		answer := run(view)
		assert.NotContainsf(t, answer, "routes", "| %s answers the counters, not the rows", view)
		for counter, value := range counters {
			assert.InDeltaf(t, value, answer[counter], 0, "| %s %s", view, counter)
		}
	}
}

// VALIDATES: the security review row "the provider refuses a value that
// reached it unjudged as a Ze defect" -- a shorthand family, an unreadable
// address, a key given twice, an unknown key and an unknown operation are
// refused, never read as no narrowing.
// PREVENTS: an unjudged value answering every IS-IS route.
func TestISISProviderRefusesUnjudgedOperations(t *testing.T) {
	refused := [][]sdk.PipeOperation{
		{limitOp(ribrows.KeyFamily, "ipv6")},
		{limitOp(ribrows.KeyNextHop, "nope")},
		{limitOp(ribrows.KeyExact, "10.1.2.3/16")},
		{limitOp(ribrows.KeyFamily, "ipv4/unicast"), limitOp(ribrows.KeyFamily, "ipv6/unicast")},
		{limitOp("level", "l2")},
		{{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyFamily}}},
		{{Name: "received"}},
		{{Name: ribrows.ViewTotals}, {Name: ribrows.ViewHistogram}},
	}
	for _, pipes := range refused {
		_, err := parseRIBProviderQuery(pipes)
		assert.Errorf(t, err, "operations %+v are refused", pipes)
	}
}

// VALIDATES: AC-1, AC-2 through the plugin's command dispatch -- the hidden
// command answers the routes SPF computed on a running engine, IPv4 and IPv6,
// and a forwarded `| limit family` narrows them.
// PREVENTS: a provider registered with no command case serving it.
func TestISISProviderAnswersThroughExecuteCommand(t *testing.T) {
	eng := newStage4PopulatedEngine(t)

	answer := decodeJSONObject(t, execISISRaw(t, eng, cmdShowRIBProvider, nil))
	byPrefix := make(map[string]map[string]any)
	for _, row := range ribTestRows(t, answer) {
		assert.Equal(t, "isis", row["protocol"])
		byPrefix[ribTestPrefix(t, row)] = row
	}
	require.Contains(t, byPrefix, "198.51.100.0/24")
	require.Contains(t, byPrefix, "2001:db8:2::/48")
	assert.Equal(t, "ipv4/unicast", byPrefix["198.51.100.0/24"]["family"])
	assert.Equal(t, "192.0.2.2", byPrefix["198.51.100.0/24"]["next-hop"])
	assert.Equal(t, "ipv6/unicast", byPrefix["2001:db8:2::/48"]["family"])

	narrowed := decodeJSONObject(t, execISISRaw(t, eng, cmdShowRIBProvider,
		[]sdk.PipeOperation{limitOp(ribrows.KeyFamily, "ipv6/unicast")}))
	for _, row := range ribTestRows(t, narrowed) {
		assert.Equal(t, "ipv6/unicast", row["family"])
	}
	assert.NotEmpty(t, ribTestRows(t, narrowed))
}
