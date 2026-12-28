// Design: docs/guide/graceful-restart.md -- long-lived stale routes toward a neighbor without LLGR
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, Section 4.6
// Related: gr_advertise_stale.go -- advertise-llgr-stale, the setting under test

package gr

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// staleTestConfig is the configuration most tests here run: a static group and
// a listen range, each with the setting on, and peers that state their own.
const staleTestConfig = `{"bgp":{
	"session":{"asn":{"local":"65000"}},
	"peer":{
		"on":{"session":{"asn":{"remote":"65000"},"advertise-llgr-stale":"enable"}},
		"off":{"session":{"asn":{"remote":"65000"},"advertise-llgr-stale":"disable"}},
		"unset":{"session":{"asn":{"remote":"65000"}}},
		"migrating":{"session":{"asn":{"remote":"64999","migration":"64999"},"advertise-llgr-stale":"enable"}}
	},
	"group":{
		"core":{
			"session":{"asn":{"remote":"65000"},"advertise-llgr-stale":"enable"},
			"peer":{
				"core-inherits":{},
				"core-off":{"session":{"advertise-llgr-stale":"disable"}}
			}
		},
		"edge":{
			"session":{"asn":{"remote":"65000"}},
			"peer":{
				"edge-inherits":{},
				"edge-on":{"session":{"advertise-llgr-stale":"enable"}}
			}
		},
		"range":{
			"connection":{"remote":{"ip":"dynamic"}},
			"session":{"advertise-llgr-stale":"enable"},
			"peer":{
				"range-static-off":{"session":{"asn":{"remote":"65000"},"advertise-llgr-stale":"disable"}}
			}
		}
	}
}}`

func bgpSection(data string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: configRootBGP, Data: data}}
}

// staleTestPlugin returns a plugin whose transaction installed staleTestConfig, and makes
// its settings what the egress step reads. Owner 109 has sent LLGR on
// connection 55.
func staleTestPlugin(t *testing.T) (*grPlugin, *filterapi.DefinitionTx[grRuntimeConfig], *filterapitest.Notifier) {
	t.Helper()
	gp := &grPlugin{}
	notifier := &filterapitest.Notifier{}
	tx := gp.newRuntimeConfigTx(notifier)
	require.NoError(t, tx.Configure(bgpSection(staleTestConfig)))
	setEgressState(&egressFilterState{
		mu:               new(sync.Mutex),
		peerLLGRCaps:     map[uint64]*llgrPeerCap{109: {connectionID: 55}},
		staleAdvertising: &gp.staleAdvertising,
	})
	t.Cleanup(func() { setEgressState(nil) })
	return gp, tx, notifier
}

// advertiseStaleTo turns advertise-llgr-stale on, in the default network
// instance, for the named peers of a state a test built by hand.
func advertiseStaleTo(state *egressFilterState, names ...string) *egressFilterState {
	peers := make(advertiseStalePeers, len(names))
	for _, name := range names {
		peers[configjson.PeerConfigKey{ID: name}] = true
	}
	settings := advertiseStaleSettings{"": peers}
	state.staleAdvertising = &staleAdvertising{}
	state.staleAdvertising.settings.Store(&settings)
	return state
}

func staleDest(owner uint64, name, group string, peerAS uint32, internal bool) filterapi.PeerFilterInfo {
	return filterapi.PeerFilterInfo{
		PeerOwner: owner, ConnectionID: 55, Address: netip.MustParseAddr("10.0.0.2"),
		Name: name, GroupName: group, PeerAS: peerAS, LocalAS: 65000, IsIBGP: internal,
	}
}

// staleRoute is one route at level toward dest, as both transports deliver it.
func staleRoute(name string, dest *filterapi.PeerFilterInfo, level uint8, want rpc.FilterAction, sets []rpc.FilterSet) *llgrCase {
	fields, err := json.Marshal(map[string]any{
		"stale": level, "peer-name": dest.Name, "peer-group": dest.GroupName, "peer-address": dest.Address.String(),
		"peer-owner": dest.PeerOwner, "connection-id": dest.ConnectionID, "peer-as": dest.PeerAS, "local-as": dest.LocalAS, "ibgp": dest.IsIBGP,
	})
	if err != nil {
		panic("BUG: stale route fields: " + err.Error())
	}
	session := policyview.ExportSession(*dest, filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit).
		WithExportMetadata(map[string]any{"stale": level})
	return &llgrCase{name: name, filter: llgrEgressFilterName, payload: ingressTestPlainUpdate(),
		session: session, fields: string(fields), want: want, sets: sets}
}

func addLLGRStaleSet() rpc.FilterSet {
	return rpc.FilterSet{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:6"`)}
}

// section46Sets are what RFC 9494 Section 4.6 asks for on a route sent to an
// internal neighbor without LLGR, with the LLGR_STALE the route owes.
func section46Sets() []rpc.FilterSet {
	return []rpc.FilterSet{
		addLLGRStaleSet(),
		{Field: "attach-no-export", Action: rpc.FilterSetActionSet, Value: json.RawMessage("true")},
		{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:65281"`)},
		{Field: "local-preference", Action: rpc.FilterSetActionSet, Value: json.RawMessage("0")},
	}
}

// TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR checks which neighbor gets
// a long-lived stale route, by its LLGR capability, its session class and
// advertise-llgr-stale, through the engine's view and through a forked call.
//
// RFC requirement: RFC9494-4.3-3 positive -- with no setting, or with disable, the route is withdrawn from an internal neighbor without LLGR as from an external one, and from every neighbor while the plugin's state is not loaded.
// RFC requirement: RFC9494-4.3-3 negative -- a neighbor that sent LLGR gets the route, and a route at stale level 1 is not long-lived, so every neighbor gets it.
// RFC requirement: RFC9494-4.6-1 positive -- with the setting on, a session external in fact still gets a withdrawal, and an RFC 7705 migration session is internal.
// RFC requirement: RFC9494-4.6-2 positive -- the route the setting lets through asks for NO_EXPORT and for the treatment that keeps it.
// RFC requirement: RFC9494-4.6-3 positive -- the route the setting lets through has LOCAL_PREF 0.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-17.
// PREVENTS: a router that does not know LLGR_STALE preferring a stale route
// because the operator turned LLGR on somewhere else.
func TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR(t *testing.T) {
	staleTestPlugin(t)

	internal := staleDest(102, "unset", "", 65000, true)
	external := staleDest(103, "transit", "", 65001, false)
	capable := staleDest(109, "capable", "", 65000, true)
	on := staleDest(104, "on", "", 65000, true)
	off := staleDest(105, "off", "", 65000, true)
	migrating := staleDest(106, "migrating", "", 64999, true)
	onButExternal := staleDest(107, "on", "", 65001, false)

	for _, tc := range []*llgrCase{
		staleRoute("internal, not configured", &internal, 2, rpc.FilterWithdraw, nil),
		staleRoute("internal, disable", &off, 2, rpc.FilterWithdraw, nil),
		staleRoute("external", &external, 2, rpc.FilterWithdraw, nil),
		staleRoute("sent LLGR", &capable, 2, rpc.FilterModify, []rpc.FilterSet{addLLGRStaleSet()}),
		staleRoute("internal, enable", &on, 2, rpc.FilterModify, section46Sets()),
		staleRoute("migration session, enable", &migrating, 2, rpc.FilterModify, section46Sets()),
		staleRoute("enable, session external", &onButExternal, 2, rpc.FilterWithdraw, nil),
		staleRoute("internal, stale level 1", &internal, 1, rpc.FilterAccept, nil),
		staleRoute("external, stale level 1", &external, 1, rpc.FilterAccept, nil),
	} {
		judgeBoth(t, tc)
	}

	setEgressState(nil)
	for _, tc := range []*llgrCase{
		staleRoute("state not loaded: internal, not configured", &internal, 2, rpc.FilterWithdraw, nil),
		staleRoute("state not loaded: internal, enable", &on, 2, rpc.FilterWithdraw, nil),
		staleRoute("state not loaded: external", &external, 2, rpc.FilterWithdraw, nil),
		staleRoute("state not loaded: sent LLGR", &capable, 2, rpc.FilterWithdraw, nil),
		staleRoute("state not loaded: stale level 1", &internal, 1, rpc.FilterAccept, nil),
	} {
		judgeBoth(t, tc)
	}
}

// TestAdvertiseLLGRStaleNamesOnePeer checks that the setting of one peer decides
// nothing for another: two internal neighbors without LLGR, one of them enabled,
// are asked about the same route through LLGREgressFilter itself.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-17 (a), the
// verdict before it becomes a filter's answer.
// PREVENTS: a setting that is on for one neighbor opening Section 4.6 to all.
func TestAdvertiseLLGRStaleNamesOnePeer(t *testing.T) {
	setEgressState(advertiseStaleTo(newTestEgressState(nil), "opted"))
	t.Cleanup(func() { setEgressState(nil) })
	meta := map[string]any{"stale": llgrStaleLevel}

	var opted filterapi.ModAccumulator
	require.True(t, LLGREgressFilter(filterapi.PeerFilterInfo{}, staleDest(102, "opted", "", 65000, true), nil, meta, &opted))
	assert.False(t, opted.IsWithdraw())
	ops := opted.Ops()
	require.Len(t, ops, 2)
	assert.Equal(t, attrCodeCommunity, ops[0].Code)
	assert.Equal(t, communityNoExport[:], ops[0].Buf)
	assert.Equal(t, attrCodeLocalPref, ops[1].Code)
	assert.Equal(t, localPrefZero[:], ops[1].Buf)

	var other filterapi.ModAccumulator
	require.True(t, LLGREgressFilter(filterapi.PeerFilterInfo{}, staleDest(103, "other", "", 65000, true), nil, meta, &other))
	assert.True(t, other.IsWithdraw())
}

// TestAdvertiseLLGRStaleInheritance checks whose value governs a peer: its own,
// then its group's, and for a member of a listen range the range's.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-18 (a) to
// (c), and that each network instance keeps its own settings.
// PREVENTS: a peer that says disable getting stale routes because its group
// says enable, and one VRF's setting answering for a peer of the same name in
// another.
func TestAdvertiseLLGRStaleInheritance(t *testing.T) {
	gp, tx, _ := staleTestPlugin(t)
	enabled := func(instance, name, group string) bool {
		dest := staleDest(102, name, group, 65000, true)
		dest.NetworkInstance = instance
		return gp.staleAdvertising.enabledFor(&dest)
	}
	for _, tc := range []struct {
		name, group string
		want        bool
	}{
		{"on", "", true},
		{"off", "", false},
		{"unset", "", false},
		{"core-inherits", "core", true},
		{"core-off", "core", false},
		{"edge-inherits", "edge", false},
		{"edge-on", "edge", true},
		{"dyn-10.0.0.2", "range", true},
		{"range-static-off", "range", false},
		{"dyn-10.0.0.2", "other-range", false},
	} {
		assert.Equal(t, tc.want, enabled("", tc.name, tc.group), "peer %s group %q", tc.name, tc.group)
	}
	assert.False(t, enabled("red", "on", ""), "the default instance does not answer for another")

	red := func(bgp string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: instanceRootBGP, NetworkInstance: "red",
			Data: `{"network":{"instance":{"red":{"bgp":` + bgp + `}}}}`}}
	}
	require.NoError(t, tx.Verify(red(`{"peer":{"off":{"session":{"advertise-llgr-stale":"enable"}}}}`)))
	require.NoError(t, tx.Apply())
	assert.True(t, enabled("red", "off", ""), "the instance's own setting")
	assert.False(t, enabled("", "off", ""), "the default instance keeps its own")
	assert.True(t, enabled("", "on", ""), "a delivery of one instance keeps the settings of the others")

	require.NoError(t, tx.Verify(red(`{"peer":{"off":{}}}`)))
	require.NoError(t, tx.Apply())
	assert.False(t, enabled("red", "off", ""), "a removed setting is gone")
}

// TestAdvertiseLLGRStaleExternalListenRangeMember checks a listen range with the
// setting on, whose members' AS numbers arrive in their OPENs: the configuration
// is accepted, an external member gets a withdrawal, and the log names it once
// per session.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-18 (c) and (g).
// PREVENTS: one log line per route, and silence about a member the operator
// expects to get stale routes.
func TestAdvertiseLLGRStaleExternalListenRangeMember(t *testing.T) {
	withGRLoggerRestored(t)
	var logs bytes.Buffer
	SetLogger(slogutil.LoggerWithOutput(grSubsystem, "info", &logs))
	require.NoError(t, refuseUncarriedGRSections(bgpSection(staleTestConfig)), "a listen range may have the setting")
	gp, _, _ := staleTestPlugin(t)
	const line = "its session is external"

	member := staleDest(110, "dyn-10.0.0.2", "range", 65001, false)
	first := staleRoute("external member", &member, 2, rpc.FilterWithdraw, nil)
	judgeBoth(t, first)
	judgeBoth(t, first)
	require.Equal(t, 1, strings.Count(logs.String(), line), "one line for four routes of one session: %s", logs.String())
	for _, want := range []string{"dyn-10.0.0.2", "range", "10.0.0.2", "65001"} {
		assert.Contains(t, logs.String(), want)
	}

	member.ConnectionID = 56
	judgeBoth(t, staleRoute("the member's next session", &member, 2, rpc.FilterWithdraw, nil))
	assert.Equal(t, 2, strings.Count(logs.String(), line), "one more line for the next session")

	internal := staleDest(111, "dyn-10.0.0.3", "range", 65000, true)
	judgeBoth(t, staleRoute("internal member", &internal, 2, rpc.FilterModify, section46Sets()))
	unset := staleDest(112, "transit", "", 65001, false)
	judgeBoth(t, staleRoute("external peer with no setting", &unset, 2, rpc.FilterWithdraw, nil))
	assert.Equal(t, 2, strings.Count(logs.String(), line), "no line for a member that gets the route, or a peer that did not ask")

	peer, err := newGRPeer("10.0.0.2", 110)
	require.NoError(t, err)
	gp.onPeerRemoved(peer)
	assert.Empty(t, gp.staleAdvertising.externalNoted, "a removed member leaves nothing behind")
}

// TestAdvertiseLLGRStaleRefusedForExternalPeer checks the refusal of the setting
// on a peer configuration shows to be external, in the function the offline
// validate, the commit and the start share.
//
// RFC requirement: RFC9494-4.6-1 positive -- enable on an external peer is refused, whether the peer or its group states it.
// RFC requirement: RFC9494-4.6-1 negative -- an internal peer, an RFC 7705 migration session, a listen range and disable are accepted.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-18 (d) to (f).
// PREVENTS: a stale route leaving the AS because one line asked for it, and a
// refusal whose fix leaves the group's value in force.
func TestAdvertiseLLGRStaleRefusedForExternalPeer(t *testing.T) {
	bgp := func(body string) string {
		return `{"bgp":{"session":{"asn":{"local":"65000"}},` + body + `}}`
	}
	for _, tc := range []struct {
		name, config string
		problem      []string
		fix          string
	}{
		{"own value", bgp(`"peer":{"transit":{"session":{"asn":{"remote":"65001"},"advertise-llgr-stale":"enable"}}}`),
			[]string{"peer transit (remote AS 65001, local AS 65000)"},
			"delete bgp peer transit session advertise-llgr-stale"},
		{"inherited", bgp(`"group":{"core":{"session":{"advertise-llgr-stale":"enable"},"peer":{"transit":{"session":{"asn":{"remote":"65001"}}}}}}`),
			[]string{"peer transit (remote AS 65001, local AS 65000)"},
			"set bgp group core peer transit session advertise-llgr-stale disable"},
		{"own value under a group that enables too", bgp(`"group":{"core":{"session":{"advertise-llgr-stale":"enable"},"peer":{"transit":{"session":{"asn":{"remote":"65001"},"advertise-llgr-stale":"enable"}}}}}`),
			[]string{"peer transit"},
			"set bgp group core peer transit session advertise-llgr-stale disable"},
		{"own value under a group that does not", bgp(`"group":{"core":{"peer":{"transit":{"session":{"asn":{"remote":"65001"},"advertise-llgr-stale":"enable"}}}}}`),
			[]string{"peer transit"},
			"delete bgp group core peer transit session advertise-llgr-stale"},
		{"two peers, one line each", bgp(`"peer":{
				"b":{"session":{"asn":{"remote":"65002"},"advertise-llgr-stale":"enable"}},
				"a":{"session":{"asn":{"remote":"65001","local":"65010"},"advertise-llgr-stale":"enable"}}}`),
			[]string{"peer a (remote AS 65001, local AS 65010)", "peer b (remote AS 65002, local AS 65000)"},
			"delete bgp peer a session advertise-llgr-stale\ndelete bgp peer b session advertise-llgr-stale"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := refuseUncarriedGRSections(bgpSection(tc.config))
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			for _, want := range tc.problem {
				assert.Contains(t, refusal.Problem(), want)
			}
			assert.Contains(t, refusal.Why(), `RFC 9494 Section 4.6`)
			assert.Contains(t, refusal.Why(), `"The neighbors MUST be internal"`)
			assert.Equal(t, tc.fix, refusal.Fix())

			tx := (&grPlugin{}).newRuntimeConfigTx(&filterapitest.Notifier{})
			assert.EqualError(t, tx.Configure(bgpSection(tc.config)), err.Error(), "the start refuses with the same text")
			assert.EqualError(t, tx.Verify(bgpSection(tc.config)), err.Error(), "the commit refuses with the same text")
		})
	}

	instance := []sdk.ConfigSection{{Root: instanceRootBGP, NetworkInstance: "red", Data: `{"network":{"instance":{"red":{"bgp":{
		"session":{"asn":{"local":"65000"}},
		"peer":{"transit":{"session":{"asn":{"remote":"65001"},"advertise-llgr-stale":"enable"}}}}}}}}`}}
	err := refuseUncarriedGRSections(instance)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red: ")
	assert.Contains(t, err.Error(), "fix: delete network instance red bgp peer transit session advertise-llgr-stale")

	require.NoError(t, refuseUncarriedGRSections(bgpSection(staleTestConfig)),
		"internal peers, a migration session and a listen range")
	require.NoError(t, refuseUncarriedGRSections(bgpSection(bgp(`"group":{"core":{"session":{"advertise-llgr-stale":"enable"},"peer":{
		"transit":{"session":{"asn":{"remote":"65001"},"advertise-llgr-stale":"disable"}}}}}`))), "disable on an external peer")
	require.NoError(t, refuseUncarriedGRSections(bgpSection(bgp(`"peer":{"unknown":{"session":{"advertise-llgr-stale":"enable"}}}`))),
		"a peer with no remote AS is not shown to be external")
}

// TestAdvertiseLLGRStaleChangeIsPublished checks what a reload tells the
// reactor: the change at apply, the peers and groups it reaches at commit, the
// restoration at rollback, and nothing for an edit that changes no peer's value.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-18 (h), the
// plugin's half.
// PREVENTS: a neighbor keeping, or missing, its stale routes until its session
// restarts, and every neighbor being sent its routes again for one peer's edit.
func TestAdvertiseLLGRStaleChangeIsPublished(t *testing.T) {
	_, tx, notifier := staleTestPlugin(t)
	require.Empty(t, notifier.Events(), "the start judged no peer before")
	refs := []string{grPluginName + ":" + llgrEgressFilterName}

	edited := strings.NewReplacer(
		`"off":{"session":{"asn":{"remote":"65000"},"advertise-llgr-stale":"disable"}}`,
		`"off":{"session":{"asn":{"remote":"65000"},"advertise-llgr-stale":"enable"}}`,
		`"connection":{"remote":{"ip":"dynamic"}},
			"session":{"advertise-llgr-stale":"enable"}`,
		`"connection":{"remote":{"ip":"dynamic"}},
			"session":{"advertise-llgr-stale":"disable"}`,
	).Replace(staleTestConfig)
	require.NotEqual(t, staleTestConfig, edited)
	require.NoError(t, tx.Verify(bgpSection(edited)))
	require.Empty(t, notifier.Events(), "a verified candidate decides nothing")
	require.NoError(t, tx.Apply())
	require.NoError(t, tx.Committed(context.Background()))
	assert.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: refs, Phase: bgpevents.FilterDefinitionPhaseApply},
		{Refs: refs, Phase: bgpevents.FilterDefinitionPhaseCommit, Peers: []string{"off"}, Groups: []string{"range"}},
	}, notifier.Events())

	before := len(notifier.Events())
	require.NoError(t, tx.Verify(bgpSection(staleTestConfig)))
	require.NoError(t, tx.Apply())
	require.NoError(t, tx.Rollback())
	require.NoError(t, tx.Committed(context.Background()))
	assert.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: refs, Phase: bgpevents.FilterDefinitionPhaseApply},
		{Refs: refs, Phase: bgpevents.FilterDefinitionPhaseRollback},
	}, notifier.Events()[before:], "a rolled-back edit commits nothing")

	before = len(notifier.Events())
	for name, unrelated := range map[string]string{
		"another leaf":              strings.Replace(edited, `"session":{"asn":{"local":"65000"}}`, `"router-id":"10.0.0.1","session":{"asn":{"local":"65000"}}`, 1),
		"disable on a silent peer":  strings.Replace(edited, `"unset":{"session":{"asn":{"remote":"65000"}}}`, `"unset":{"session":{"asn":{"remote":"65000"},"advertise-llgr-stale":"disable"}}`, 1),
		"a group's value moved in":  strings.Replace(edited, `"core-inherits":{}`, `"core-inherits":{"session":{"advertise-llgr-stale":"enable"}}`, 1),
		"the same configuration":    edited,
		"a graceful-restart family": strings.Replace(edited, `"unset":{"session":{`, `"unset":{"session":{"family":{"ipv4/unicast":{}},"capability":{"graceful-restart":{"long-lived":{"family":{"ipv4/unicast":{"stale-time":60}}}}},`, 1),
	} {
		require.NoError(t, tx.Verify(bgpSection(unrelated)), name)
		require.NoError(t, tx.Apply(), name)
		require.NoError(t, tx.Committed(context.Background()), name)
		assert.Len(t, notifier.Events(), before, name)
	}

	compiled := registry.Lookup(grPluginName)
	require.NotNil(t, compiled)
	assert.Equal(t, grBusSends(), compiled.Sends, "the compiled declaration is the one Stage 1 sends")
	for _, send := range filterapi.DefinitionSends() {
		assert.Contains(t, compiled.Sends, send, "the bus refuses an undeclared emit")
	}
}

// TestAdvertiseStaleSettingsSurviveALostNotice checks that settings the reactor
// was not told about are not the ones the egress step reads.
//
// VALIDATES: the settings and the reactor's export state change together.
// PREVENTS: a refused notice leaving new decisions no neighbor was sent.
func TestAdvertiseStaleSettingsSurviveALostNotice(t *testing.T) {
	gp, tx, notifier := staleTestPlugin(t)
	require.NoError(t, tx.Verify(bgpSection(strings.ReplaceAll(staleTestConfig, `"enable"`, `"disable"`))))
	notifier.FailNext(1)
	require.ErrorIs(t, tx.Apply(), filterapitest.ErrNoticeRefused)
	settings := gp.staleAdvertising.settings.Load()
	require.NotNil(t, settings)
	assert.True(t, (*settings)[""][configjson.PeerConfigKey{ID: "on"}], "%s", strconv.Quote("on"))
}
