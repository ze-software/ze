// Design: docs/architecture/config/syntax.md -- entries written under one key, as a plugin reads them
// Related: config.go -- parseNLRIEntries, nlriFamilyName; doctor.go -- watchdogUpdateMapRouteFindings.

package watchdog

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// repeatedFamilyConf writes two lines of one family in one nlri block of a
// watchdog update, so the tree stores the second under a generated key.
const repeatedFamilyConf = `
bgp {
	peer peer1 {
		connection {
			remote { ip 10.0.0.1 }
			local { ip 10.0.0.2 }
		}
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
		}
		update {
			attribute { origin igp; next-hop 1.2.3.4; }
			nlri {
				ipv4/unicast add 10.0.0.0/24;
				ipv4/unicast add 10.0.1.0/24;
			}
			watchdog { name dns; withdraw true; }
		}
	}
}
`

// watchdogSectionsOf lowers tree the two ways the daemon delivers it: the
// plugin map, and the active projection of the running map.
func watchdogSectionsOf(t *testing.T, tree *config.Tree) map[string][]rpc.ConfigSection {
	t.Helper()
	delivered := make(map[string][]rpc.ConfigSection, 2)
	for name, lowered := range map[string]map[string]any{
		"plugin map":  tree.ToPluginMap(),
		"running map": config.ActiveConfigMap(tree.ToRunningMap()),
	} {
		sections, err := config.BuildPluginConfigSections(lowered, []string{configRootBGP})
		require.NoError(t, err, name)
		delivered[name] = sections
	}
	return delivered
}

// TestRepeatedFamilyReachesWatchdogUnderWrittenKey parses a watchdog update
// with two lines of one family, delivers it as the daemon does, and reads the
// pools.
//
// VALIDATES: the delivered nlri map holds the repeat under its generated key
// with the written family in its record, and the watchdog builds both routes
// in that family; the doctor check finds nothing wrong with it.
// PREVENTS: the second line of a family refused as an unknown family
// `ipv4/unicast#1`, or dropped. This guard goes red if the watchdog stops
// reading the record (configvalue.EntryKey) and reads the storage key.
func TestRepeatedFamilyReachesWatchdogUnderWrittenKey(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(repeatedFamilyConf, nil)
	require.NoError(t, err)

	unicast, known := family.LookupFamily("ipv4/unicast")
	require.True(t, known)

	for name, sections := range watchdogSectionsOf(t, tree) {
		require.Len(t, sections, 1, name)
		assert.Contains(t, sections[0].Data, `"ipv4/unicast#1"`, name)
		assert.Contains(t, sections[0].Data, configvalue.ListKeyField, name)

		peerPools, present, err := parseWatchdogSections(sections)
		require.NoError(t, err, name)
		require.True(t, present, name)
		require.NotNil(t, peerPools["10.0.0.1"], name)
		pool := peerPools["10.0.0.1"].getPool("dns")
		require.NotNil(t, pool, name)

		routes := pool.Routes()
		require.Len(t, routes, 2, name)
		prefixes := make([]string, 0, len(routes))
		for _, route := range routes {
			assert.Equal(t, unicast, route.Route.Family, name)
			prefixes = append(prefixes, route.Route.Prefix)
		}
		assert.ElementsMatch(t, []string{"10.0.0.0/24", "10.0.1.0/24"}, prefixes, name)
	}

	assert.Empty(t, checkWatchdogRoutesConfig(registry.DoctorCheckContext{Tree: tree}))
}

// VALIDATES: Only add supplies pool entries, even when a withdrawal names
// the same prefix as another row. The doctor check sees the same routes.
// PREVENTS: A withdrawal reporting a duplicate or becoming an announcement.
func TestWatchdogNLRIOperations(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(repeatedFamilyConf, nil)
	require.NoError(t, err)
	update := tree.GetContainer("bgp").GetList("peer")["peer1"].GetListOrdered("update")[0].Value
	rows := update.GetListOrdered("nlri")
	require.Len(t, rows, 2)
	rows[0].Value.SetLeafListMembers("ipv4-prefix", []string{"10.0.0.0/24", "10.0.1.0/24"})
	rows[1].Value.Set("operation", "del")
	marker := config.NewTree()
	marker.Set("operation", "eor")
	update.AddListEntry("nlri", "ipv4/unicast", marker)

	for name, sections := range watchdogSectionsOf(t, tree) {
		pools, present, err := parseWatchdogSections(sections)
		require.NoError(t, err, name)
		require.True(t, present, name)
		require.NotNil(t, pools["10.0.0.1"], name)
		pool := pools["10.0.0.1"].getPool("dns")
		require.NotNil(t, pool, name)
		require.Len(t, pool.Routes(), 2, name)
	}
	assert.Empty(t, checkWatchdogRoutesConfig(registry.DoctorCheckContext{Tree: tree}))
}

// VALIDATES: Invalid withdrawals are checked before the pool skips them,
// refusing an IPv6 prefix on an ipv4/unicast del row across both lowering
// paths and reporting codeDoctorBGPWatchdogRouteDropped in doctor.
// PREVENTS: Malformed withdrawals silently skipped when building pools.
func TestWatchdogInvalidWithdrawalRejected(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(repeatedFamilyConf, nil)
	require.NoError(t, err)
	update := tree.GetContainer("bgp").GetList("peer")["peer1"].GetListOrdered("update")[0].Value
	rows := update.GetListOrdered("nlri")
	require.Len(t, rows, 2)
	rows[0].Value.SetLeafListMembers("ipv4-prefix", []string{"10.0.0.0/24", "10.0.1.0/24"})
	rows[1].Value.Set("operation", "del")
	marker := config.NewTree()
	marker.Set("operation", "eor")
	update.AddListEntry("nlri", "ipv4/unicast", marker)

	// Invalid withdrawals must be checked before the pool skips them.
	rows[1].Value.SetLeafListMembers("ipv4-prefix", []string{"2001:db8::/32"})
	for name, sections := range watchdogSectionsOf(t, tree) {
		_, _, err := parseWatchdogSections(sections)
		require.ErrorContains(t, err, "ipv4/unicast", name)
	}
	findings := checkWatchdogRoutesConfig(registry.DoctorCheckContext{Tree: tree})
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
}

// TestLiteralHashKeyIsTheFamilyAsWritten delivers an nlri entry whose key the
// tree holds as written, `ipv4/unicast#1`, with no record beside it.
//
// VALIDATES: the watchdog refuses that key as an unknown address family named
// verbatim, at verify and in the doctor check.
// PREVENTS: a key the operator wrote shortened at its last `#`, which turned
// `ipv4/unicast#1` into a route of ipv4/unicast nobody configured.
func TestLiteralHashKeyIsTheFamilyAsWritten(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(repeatedFamilyConf, nil)
	require.NoError(t, err)

	peer := tree.GetContainer("bgp").GetList("peer")["peer1"]
	require.NotNil(t, peer)
	updates := peer.GetListOrdered("update")
	require.Len(t, updates, 1)
	update := updates[0].Value
	update.RemoveList("nlri")
	entry := config.NewTree()
	entry.Set("operation", "add")
	entry.SetLeafListMembers("ipv4-prefix", []string{"10.0.2.0/24"})
	update.AddListEntry("nlri", "ipv4/unicast#1", entry)
	require.Equal(t, "ipv4/unicast#1", update.ListEntryKey("nlri", "ipv4/unicast#1"))

	for name, sections := range watchdogSectionsOf(t, tree) {
		assert.NotContains(t, sections[0].Data, configvalue.ListKeyField, name)
		_, _, err := parseWatchdogSections(sections)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "unknown address family", name)
		assert.Contains(t, err.Error(), "ipv4/unicast#1", name)
	}

	findings := checkWatchdogRoutesConfig(registry.DoctorCheckContext{Tree: tree})
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
	assert.Contains(t, findings[0].Message, "ipv4/unicast#1")
}

// TestMalformedListKeyRecordIsRefused hands the watchdog an nlri entry whose
// reserved field is not the record. No lowering produces it, so the payload is
// written by hand.
//
// VALIDATES: parseConfig refuses the entry and the doctor check reports it.
// PREVENTS: a malformed record read as the storage key, a family nobody wrote.
func TestMalformedListKeyRecordIsRefused(t *testing.T) {
	jsonData := `{"bgp":{"peer":{"peer1":{
		"connection":{"remote":{"ip":"10.0.0.1"}},
		"update":{"default":{
			"attribute":{"origin":"igp","next-hop":"10.0.0.1"},
			"nlri":{"ipv4/unicast#1":{"!list-key":"ipv4/unicast","operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
			"watchdog":{"name":"dns"}}}}}}}`

	_, err := parseConfig(jsonData)
	require.Error(t, err)
	assert.Contains(t, err.Error(), configvalue.ListKeyField)
	assert.Contains(t, err.Error(), "ipv4/unicast#1")

	subtree := map[string]any{"peer": map[string]any{"peer1": map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.1"}},
		"update": map[string]any{"default": map[string]any{
			"nlri": map[string]any{"ipv4/unicast#1": map[string]any{
				configvalue.ListKeyField: "ipv4/unicast",
				"operation":              "add",
				"ipv4-prefix":            []string{"10.0.0.0/24"},
			}},
			"watchdog": map[string]any{"name": "dns"},
		}},
	}}}
	findings := watchdogRouteConfigFindings(subtree)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
	assert.Contains(t, findings[0].Message, configvalue.ListKeyField)
}

// VALIDATES: Malformed NLRI list delivery (non-map value or missing order key
// for multiple entries) returns an operator error carrying fixConfigValidate.
// PREVENTS: Raw configorder.Entries errors reaching operators without a why
// and fix line.
func TestMalformedNLRIListReturnsOperatorError(t *testing.T) {
	cases := map[string]string{
		"non-map": `{"bgp":{"peer":{"peer1":{
			"connection":{"remote":{"ip":"10.0.0.1"}},
			"update":{"default":{
				"attribute":{"origin":"igp","next-hop":"10.0.0.1"},
				"nlri":"not-a-list",
				"watchdog":{"name":"dns"}}}}}}}`,
		"missing-order": `{"bgp":{"peer":{"peer1":{
			"connection":{"remote":{"ip":"10.0.0.1"}},
			"update":{"default":{
				"attribute":{"origin":"igp","next-hop":"10.0.0.1"},
				"nlri":{
					"ipv4/unicast":{"operation":"add","ipv4-prefix":["10.0.0.0/24"]},
					"ipv6/unicast":{"operation":"add","ipv6-prefix":["2001:db8::/32"]}
				},
				"watchdog":{"name":"dns"}}}}}}}`,
	}
	for name, jsonData := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parseConfig(jsonData)
			require.Error(t, err)
			opErr, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "expected *opererr.Error, got %T: %v", err, err)
			assert.Contains(t, opErr.Problem(), "peer 10.0.0.1 watchdog dns")
			assert.Equal(t, fixConfigValidate, opErr.Fix())
		})
	}
}
