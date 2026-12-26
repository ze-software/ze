// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- OSPF answers show rib ospf as a protocol provider
// Related: show_rib_provider.go -- the provider, its rows and the forwarded keys and views under test

package ospf

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// ospfRibTestSources are the engines the provider tests read: OSPFv2
// Instance 0 with an intra-area route over two equal-cost next hops (each
// protected differently), a TI-LFA protected inter-area route, a tagged
// AS-external type 2 route and an NSSA type 1 route; an OSPFv3 IPv6-unicast
// engine with one route; and an RFC 5838 IPv4-unicast OSPFv3 engine (Instance
// ID 64) holding the OSPFv2 intra-area prefix too.
func ospfRibTestSources() []ribRouteSource {
	area0 := types.AreaID{0, 0, 0, 0}
	area1 := types.AreaID{0, 0, 0, 1}
	origin := types.RouterID{1, 1, 1, 1}
	hop := func(addr, iface string) ospfspf.NextHop {
		return ospfspf.NextHop{Addr: netip.MustParseAddr(addr), Interface: iface}
	}
	v2 := []ospfspf.RouteEntry{
		{
			AreaID: area0, Prefix: netip.MustParsePrefix("10.0.0.0/24"), Metric: 10, Type: ospfspf.RouteIntraArea, Origin: origin,
			NextHops: []ospfspf.NextHop{hop("192.0.2.1", "eth0"), hop("192.0.2.2", "eth1")},
			Backups: []ospfspf.Backup{
				{NextHop: netip.MustParseAddr("192.0.2.3"), Kind: ospfspf.BackupLFA, LinkProtect: true},
				{},
			},
		},
		{
			AreaID: area1, Prefix: netip.MustParsePrefix("10.1.0.0/16"), Metric: 20, Type: ospfspf.RouteInterArea, Origin: origin,
			NextHops: []ospfspf.NextHop{hop("192.0.2.1", "eth0")},
			Backups: []ospfspf.Backup{{
				NextHop: netip.MustParseAddr("192.0.2.4"), RepairLabels: []uint32{16010, 24003},
				NodeProtect: true, LinkProtect: true, Kind: ospfspf.BackupTILFA,
			}},
		},
		{
			AreaID: area0, Prefix: netip.MustParsePrefix("172.16.0.0/16"), Metric: 30, Type: ospfspf.RouteExternalType2, Origin: origin,
			NextHops: []ospfspf.NextHop{hop("192.0.2.5", "eth0")}, Tag: 77, HasTag: true,
		},
		{
			AreaID: area1, Prefix: netip.MustParsePrefix("172.17.0.0/16"), Metric: 40, Type: ospfspf.RouteExternalType1, Origin: origin,
			NextHops: []ospfspf.NextHop{hop("192.0.2.5", "eth0")}, NSSA: true,
		},
	}
	v3IPv6 := []ospfspf.RouteEntry{{
		AreaID: area0, Prefix: netip.MustParsePrefix("2001:db8::/32"), Metric: 50, Type: ospfspf.RouteIntraArea, Origin: origin,
		NextHops: []ospfspf.NextHop{hop("fe80::2", "eth0")},
	}}
	v3IPv4 := []ospfspf.RouteEntry{{
		AreaID: area0, Prefix: netip.MustParsePrefix("10.0.0.0/24"), Metric: 60, Type: ospfspf.RouteIntraArea, Origin: origin,
		NextHops: []ospfspf.NextHop{hop("192.0.2.9", "eth2")},
	}}
	return []ribRouteSource{
		{family: family.IPv4Unicast, version: ribVersionOSPFv2, routes: v2},
		{family: family.IPv6Unicast, version: ribVersionOSPFv3, routes: v3IPv6},
		{family: family.IPv4Unicast, version: ribVersionOSPFv3, instanceID: afIPv4UnicastMin, routes: v3IPv4},
	}
}

// ospfRibTestAnswer runs the forwarded operations over the test sources and
// answers the JSON object the dispatcher would receive.
func ospfRibTestAnswer(t *testing.T, pipes ...sdk.PipeOperation) map[string]any {
	t.Helper()
	query, err := parseRIBProviderQuery(pipes)
	require.NoError(t, err, "forwarded operations %+v", pipes)
	raw, err := json.Marshal(ribProviderAnswer(ospfRibTestSources(), &query))
	require.NoError(t, err)
	var answer map[string]any
	require.NoError(t, json.Unmarshal(raw, &answer), "answer: %s", raw)
	return answer
}

// ospfRibTestRows answers the rows of an answer, each a JSON object.
func ospfRibTestRows(t *testing.T, answer map[string]any) []map[string]any {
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

// ospfRibTestAttributes answers a row's attributes.
func ospfRibTestAttributes(t *testing.T, row map[string]any) map[string]any {
	t.Helper()
	attributes, isObject := row["attributes"].(map[string]any)
	require.True(t, isObject, "a row's attributes are an object: %v", row)
	return attributes
}

// ospfRibTestRowKeys answers each row as "prefix next-hop version".
func ospfRibTestRowKeys(t *testing.T, answer map[string]any) []string {
	t.Helper()
	var keys []string
	for _, row := range ospfRibTestRows(t, answer) {
		prefix, isText := row["prefix"].(string)
		require.True(t, isText, "a row's prefix is text: %v", row)
		hop, isText := row["next-hop"].(string)
		require.True(t, isText, "a row's next hop is text: %v", row)
		version, isNumber := ospfRibTestAttributes(t, row)["version"].(float64)
		require.True(t, isNumber, "a row's version is a number: %v", row)
		keys = append(keys, prefix+" "+hop+" v"+string(rune('0'+int(version))))
	}
	return keys
}

func ospfRibLimit(key, value string) sdk.PipeOperation {
	return sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{key, value}}
}

// VALIDATES: AC-7, AC-8 -- OSPF registers the ospf provider of show rib, keyed
// by its redistribution protocol name, answering through a hidden command its
// plugin declares and a builtin proxy fronts, for the family of every OSPF
// engine, with the fast-reroute view and no key or redirect of its own.
// PREVENTS: a provider keyed by a name the route-protocol kind does not hold,
// a hidden command nothing serves, or a row family `| limit family` refuses.
func TestOSPFProtocolProviderDeclared(t *testing.T) {
	provider, found := command.ProtocolProviderFor("show rib", "ospf")
	require.True(t, found, "the ospf provider of show rib is registered")
	assert.Equal(t, "ospf", provider.Protocol)
	assert.Contains(t, redistevents.ProtocolNames(), provider.Protocol,
		"the provider is keyed by a name the redistribution protocol registry holds")
	assert.Equal(t, cmdShowRIBProvider, provider.HiddenCommand)
	assert.Equal(t, []string{"ipv4/unicast", "ipv4/multicast", "ipv6/unicast", "ipv6/multicast"}, provider.Families,
		"OSPFv2 computes ipv4/unicast and the four RFC 5838 address families of OSPFv3 install into their own families")
	for _, af := range afRangeOrder {
		assert.Contains(t, provider.Families, af.family().String(), "the family of %s is declared", af)
	}
	require.Len(t, provider.Views, 1, "OSPF adds one view")
	assert.Equal(t, "fast-reroute", provider.Views[0].Name)
	assert.Equal(t, command.ArgNone, provider.Views[0].Argument, "the view takes no argument")
	assert.Empty(t, provider.Keys, "OSPF adds no | limit key")
	assert.Empty(t, provider.Redirect, "OSPF adds no leftover-word redirect")

	assert.True(t, slices.ContainsFunc(commandDecls(), func(decl sdk.CommandDecl) bool { return decl.Name == cmdShowRIBProvider }),
		"the plugin declares the hidden command it answers on")

	var proxy *plugindispatch.RPCRegistration
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		if r.WireMethod == "ze-ospf:show-rib" {
			proxy = &r
		}
	}
	require.NotNil(t, proxy, "a builtin proxy fronts the hidden command")
	assert.Equal(t, cmdShowRIBProvider, proxy.PluginCommand)
	assert.NotNil(t, proxy.Handler)
}

// VALIDATES: AC-1, AC-3 -- the provider answers the show rib routes envelope
// over OSPFv2 and OSPFv3 routes together: one flat row per equal-cost next
// hop, every core key on every row, canonical families, ecmp-paths the group
// size or null, selected true, age, distance and hidden-reason null, table
// default, route-type in the rib import vocabulary (nssa-1 for the NSSA route,
// external-2 for the AS-external one) and the OSPF fields under attributes.
// PREVENTS: a lost route fact, a zero written where OSPF holds no value, an
// SPF snapshot name (external-type-2) in route-type, or an OSPFv2 and an
// OSPFv3 IPv4 row for one prefix that cannot be told apart.
func TestOSPFRibRowsCanonicalFamily(t *testing.T) {
	answer := ospfRibTestAnswer(t)
	assert.Equal(t, []string{
		"10.0.0.0/24 192.0.2.1 v2", "10.0.0.0/24 192.0.2.2 v2", "10.0.0.0/24 192.0.2.9 v3",
		"10.1.0.0/16 192.0.2.1 v2", "172.16.0.0/16 192.0.2.5 v2", "172.17.0.0/16 192.0.2.5 v2",
		"2001:db8::/32 fe80::2 v3",
	}, ospfRibTestRowKeys(t, answer), "rows in family then prefix order, one per next hop")
	rows := ospfRibTestRows(t, answer)

	coreKeys := []string{"prefix", "family", "protocol", "selected", "next-hop", "interface", "distance",
		"metric", "age", "table", "route-type", "hidden", "hidden-reason", "ecmp-paths"}
	for i, row := range rows {
		for _, key := range coreKeys {
			assert.Containsf(t, row, key, "row %d carries the core key %s", i, key)
		}
		assert.Equalf(t, "ospf", row["protocol"], "row %d protocol", i)
		assert.Equalf(t, true, row["selected"], "row %d is a path OSPF chose", i)
		assert.Equalf(t, false, row["hidden"], "row %d is not hidden", i)
		assert.Nilf(t, row["hidden-reason"], "row %d hidden-reason", i)
		assert.Nilf(t, row["distance"], "row %d distance", i)
		assert.Nilf(t, row["age"], "row %d age", i)
		assert.Equalf(t, "default", row["table"], "row %d table", i)
		attributes := ospfRibTestAttributes(t, row)
		assert.NotContainsf(t, attributes, "protected", "row %d carries no backup field without | fast-reroute", i)
		assert.NotContainsf(t, attributes, "backup", "row %d carries no backup without | fast-reroute", i)
	}

	for i, hop := range []struct{ addr, iface string }{{"192.0.2.1", "eth0"}, {"192.0.2.2", "eth1"}} {
		row := rows[i]
		assert.Equal(t, "ipv4/unicast", row["family"])
		assert.Equal(t, hop.addr, row["next-hop"])
		assert.Equal(t, hop.iface, row["interface"])
		assert.InDelta(t, 10, row["metric"], 0)
		assert.InDelta(t, 2, row["ecmp-paths"], 0, "an equal-cost row counts the group")
		assert.Equal(t, "intra-area", row["route-type"])
		attributes := ospfRibTestAttributes(t, row)
		assert.Equal(t, "0.0.0.0", attributes["area"])
		assert.Equal(t, "1.1.1.1", attributes["origin"])
		assert.InDelta(t, 2, attributes["version"], 0)
		assert.InDelta(t, 0, attributes["instance-id"], 0)
		assert.NotContains(t, attributes, "tag", "an intra-area route carries no tag")
	}

	v3IPv4 := rows[2]
	assert.Equal(t, "ipv4/unicast", v3IPv4["family"], "an RFC 5838 IPv4-unicast route is ipv4/unicast")
	assert.Nil(t, v3IPv4["ecmp-paths"], "a single-next-hop row writes null, never 1")
	assert.InDelta(t, 3, ospfRibTestAttributes(t, v3IPv4)["version"], 0)
	assert.InDelta(t, 64, ospfRibTestAttributes(t, v3IPv4)["instance-id"], 0)

	assert.Equal(t, "inter-area", rows[3]["route-type"])
	assert.Equal(t, "0.0.0.1", ospfRibTestAttributes(t, rows[3])["area"])

	external := rows[4]
	assert.Equal(t, "external-2", external["route-type"], "the rib import name, never external-type-2")
	assert.InDelta(t, 77, ospfRibTestAttributes(t, external)["tag"], 0, "the external route's tag sits under attributes")

	nssa := rows[5]
	assert.Equal(t, "nssa-1", nssa["route-type"], "an NSSA type 1 external route is nssa-1 (RFC 3101)")
	assert.NotContains(t, ospfRibTestAttributes(t, nssa), "tag", "a route with no tag carries none")

	v3IPv6 := rows[6]
	assert.Equal(t, "ipv6/unicast", v3IPv6["family"])
	assert.Equal(t, "fe80::2", v3IPv6["next-hop"])
	assert.InDelta(t, 3, ospfRibTestAttributes(t, v3IPv6)["version"], 0)
}

// VALIDATES: AC-2 -- `| fast-reroute` writes, on the row of every primary next
// hop, whether SPF computed a backup for it, and for a protected one the
// backup, its RFC 5286 class and, for TI-LFA, the repair label stack; an
// unprotected primary stays listed as unprotected.
// PREVENTS: a dropped unprotected primary, a lost backup field, or a backup
// written on a row whose own primary SPF did not protect.
func TestOSPFRibFastRerouteRows(t *testing.T) {
	answer := ospfRibTestAnswer(t, sdk.PipeOperation{Name: ribViewFastReroute})
	rows := ospfRibTestRows(t, answer)
	require.Len(t, rows, 7, "every primary next hop keeps its row, protected or not")
	for i, row := range rows {
		assert.Containsf(t, ospfRibTestAttributes(t, row), "protected", "row %d says whether it is protected", i)
	}

	lfa := ospfRibTestAttributes(t, rows[0])
	assert.Equal(t, true, lfa["protected"])
	assert.Equal(t, "192.0.2.3", lfa["backup"])
	assert.Equal(t, "link", lfa["backup-class"])
	assert.NotContains(t, lfa, "repair-labels", "a base LFA carries no repair stack")

	unprotected := ospfRibTestAttributes(t, rows[1])
	assert.Equal(t, false, unprotected["protected"])
	assert.NotContains(t, unprotected, "backup")
	assert.NotContains(t, unprotected, "backup-class")
	assert.NotContains(t, unprotected, "repair-labels")

	tilfa := ospfRibTestAttributes(t, rows[3])
	assert.Equal(t, true, tilfa["protected"])
	assert.Equal(t, "192.0.2.4", tilfa["backup"])
	assert.Equal(t, "node+link", tilfa["backup-class"])
	assert.Equal(t, []any{float64(16010), float64(24003)}, tilfa["repair-labels"])

	assert.Equal(t, false, ospfRibTestAttributes(t, rows[6])["protected"], "a route with no backup list is unprotected")

	_, err := parseRIBProviderQuery([]sdk.PipeOperation{{Name: ribViewFastReroute, Args: []string{"x"}}})
	assert.Error(t, err, "a word after | fast-reroute reaching the plugin is refused, never dropped")
}

// VALIDATES: AC-4 -- each forwarded shared `| limit` key narrows the OSPF rows
// with the meaning it has on bare show rib; `| limit table default` keeps every
// row and another routing table answers the empty envelope.
// PREVENTS: a forwarded key read differently from sysrib, or ignored.
func TestOSPFRibSharedLimitKeys(t *testing.T) {
	all := []string{
		"10.0.0.0/24 192.0.2.1 v2", "10.0.0.0/24 192.0.2.2 v2", "10.0.0.0/24 192.0.2.9 v3",
		"10.1.0.0/16 192.0.2.1 v2", "172.16.0.0/16 192.0.2.5 v2", "172.17.0.0/16 192.0.2.5 v2",
		"2001:db8::/32 fe80::2 v3",
	}
	tests := []struct {
		name string
		op   sdk.PipeOperation
		want []string
	}{
		{"family ipv6", ospfRibLimit(ribrows.KeyFamily, "ipv6/unicast"), all[6:]},
		{"family ipv4", ospfRibLimit(ribrows.KeyFamily, "ipv4/unicast"), all[:6]},
		{"longest-match", ospfRibLimit(ribrows.KeyLongestMatch, "10.1.1.1"), []string{"10.1.0.0/16 192.0.2.1 v2"}},
		{"longest-match none", ospfRibLimit(ribrows.KeyLongestMatch, "203.0.113.1"), nil},
		{"exact", ospfRibLimit(ribrows.KeyExact, "10.0.0.0/24"), all[:3]},
		{"covering", ospfRibLimit(ribrows.KeyCovering, "10.1.1.1"), []string{"10.1.0.0/16 192.0.2.1 v2"}},
		{"longer", ospfRibLimit(ribrows.KeyLonger, "10.0.0.0/8"), all[:4]},
		{"prefix text", ospfRibLimit(ribrows.KeyPrefix, "10.0."), all[:3]},
		{"next-hop", ospfRibLimit(ribrows.KeyNextHop, "192.0.2.1"), []string{"10.0.0.0/24 192.0.2.1 v2", "10.1.0.0/16 192.0.2.1 v2"}},
		{"protocol", ospfRibLimit(ribrows.KeyProtocol, "ospf"), all},
		{"table default", ospfRibLimit(ribrows.KeyTable, "default"), all},
		{"table blue", ospfRibLimit(ribrows.KeyTable, "blue"), nil},
		{"table-id 254", ospfRibLimit(ribrows.KeyTableID, "254"), all},
		{"table-id 1001", ospfRibLimit(ribrows.KeyTableID, "1001"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answer := ospfRibTestAnswer(t, tt.op)
			assert.Equal(t, tt.want, ospfRibTestRowKeys(t, answer))
			assert.InDelta(t, len(tt.want), answer["routes-total"], 0, "routes-total counts the kept rows")
		})
	}

	empty := ospfRibTestAnswer(t, ospfRibLimit(ribrows.KeyTable, "blue"))
	assert.Equal(t, []any{}, empty["routes"], "routes is an empty list, never null")
	for _, counter := range []string{"routes-total", "prefixes-total", "routes-selected"} {
		assert.InDeltaf(t, 0, empty[counter], 0, "%s is 0", counter)
	}
}

// VALIDATES: AC-1 through the plugin's command dispatch -- the hidden command
// answers the routes SPF computed on running engines, and the fast-reroute
// view reaches it.
// PREVENTS: a provider registered with no command case serving it.
func TestOSPFRibProviderAnswersThroughExecuteCommand(t *testing.T) {
	v4, inst, v6 := newStage4TestEngines(t)
	for _, pipes := range [][]sdk.PipeOperation{nil, {{Name: ribViewFastReroute}}} {
		status, answer, err := executeOSPFCommand(v4, inst, v6, cmdShowRIBProvider, nil, pipes)
		require.NoError(t, err, "pipes %+v", pipes)
		assert.Equal(t, ospfStatusDone, status)
		raw, err := json.Marshal(answer)
		require.NoError(t, err)
		var envelope map[string]any
		require.NoError(t, json.Unmarshal(raw, &envelope))
		assert.IsType(t, []any{}, envelope["routes"], "the answer is the routes envelope: %s", raw)
	}
}

// VALIDATES: AC-6 -- `route` is a word `show ospf` and `show ospf ipv6` do not
// take: each deleted spelling gets the ordinary refusal, and no fix names a
// replacement.
// PREVENTS: a recogniser of a former spelling, or a former spelling still
// served.
func TestDeletedOSPFRouteSpellings(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	for _, line := range []string{
		"show ospf route",
		"show ospf route fast-reroute",
		"show ospf ipv6 route",
		"show ospf ipv6 route | limit address-family ipv6-unicast",
	} {
		t.Run(line, func(t *testing.T) {
			_, err := command.CanonicalLine(line)
			var refusal *opererr.Error
			require.True(t, errors.As(err, &refusal), "CanonicalLine(%q) = %v, want an operator refusal", line, err)
			assert.NotContains(t, refusal.Fix(), "rib", "the refusal names no replacement")
			assert.NotContains(t, refusal.Fix(), "route", "the refusal names no former spelling")
			assert.False(t, strings.Contains(refusal.Error(), "show rib"), "the refusal names no replacement: %v", refusal)
		})
	}
	for _, decl := range commandDecls() {
		assert.NotContains(t, strings.Fields(decl.Name), "route", "no declared OSPF command takes the word route")
	}
}
