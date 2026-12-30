// Design: docs/guide/graceful-restart.md -- max-stale-time, the limit on a received Long-Lived Stale Time
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, Session Resets
// Related: gr_stale_time_limit.go -- the limit and the one place that applies it
// Related: real_rib_test.go -- registered RIB engine
package gr

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	limitPeerName = "upstream"
	// limitLogLine is the start of the line that reports a lowered time.
	limitLogLine = "long-lived stale time of the peer lowered"
)

// limitConfig is one peer that lists IPv4 unicast under long-lived. limit is its
// max-stale-time, or empty when the operator writes none.
func limitConfig(limit string) []sdk.ConfigSection {
	entry := map[string]any{grStaleTimeLeaf: "3600"}
	if limit != "" {
		entry[maxStaleTimeLeaf] = limit
	}
	return limitSection("", map[string]any{"peer": map[string]any{limitPeerName: limitBlock(entry)}})
}

// limitBlock is a peer or a group whose graceful-restart block lists IPv4 unicast
// under long-lived with the given entry.
func limitBlock(entry map[string]any) map[string]any {
	return map[string]any{"session": map[string]any{
		"family": map[string]any{"ipv4/unicast": map[string]any{}, "ipv6/unicast": map[string]any{}},
		"capability": map[string]any{grConfigName: map[string]any{
			grShortLivedNode: map[string]any{},
			grLongLivedNode:  map[string]any{grFamilyNode: map[string]any{"ipv4/unicast": entry}},
		}},
	}}
}

// limitSection is the bgp block of one network instance as the engine delivers it.
func limitSection(instance string, bgp map[string]any) []sdk.ConfigSection {
	root, document := configRootBGP, map[string]any{"bgp": bgp}
	if instance != "" {
		root = instanceRootBGP
		document = map[string]any{"network": map[string]any{"instance": map[string]any{instance: document}}}
	}
	data, err := json.Marshal(document)
	if err != nil {
		panic("BUG: limit test configuration: " + err.Error())
	}
	return []sdk.ConfigSection{{Root: root, NetworkInstance: instance, Data: string(data)}}
}

// limitSession records what the two OPENs of source exchanged: cap from the peer,
// and a Long-Lived Stale Time of received seconds for IPv4 unicast on both sides.
func limitSession(gp *grPlugin, source grSource, cap *grPeerCap, received uint32) {
	cap.connectionID = source.connectionID
	gp.mu.Lock()
	st := gp.ensureStateForInstanceLocked(source.networkInstance)
	st.peerCaps[source.owner] = cap
	st.peerLLGRCaps[source.owner] = &llgrPeerCap{connectionID: source.connectionID, Families: []llgrCapFamily{
		{Family: family.IPv4Unicast, ForwardState: true, LLST: received},
	}}
	gp.mu.Unlock()
	declareLocalLLGR(gp, source, family.IPv4Unicast)
}

// limitState delivers a session state of source on one of the two production
// event paths, with the peer and group names the engine puts in each event.
func limitState(t *testing.T, gp *grPlugin, source grSource, name, group, state string, structured bool) {
	t.Helper()
	reason := ""
	if state == "down" {
		reason = rpc.ReasonTCPFailure
	}
	if structured {
		kind := rpc.SessionStateUp
		if state == "down" {
			kind = rpc.SessionStateDown
		}
		require.NoError(t, gp.handleStructuredEvent(&rpc.StructuredEvent{
			NetworkInstance: source.networkInstance, PeerAddress: source.peer(), PeerName: name, PeerGroup: group,
			PeerOwner: source.owner, ConnectionID: source.connectionID,
			EventType: rpc.EventKindState, State: kind, Reason: reason,
		}))
		return
	}
	peer := map[string]any{"name": name, "remote": map[string]any{"address": source.peer(), "as": 65001}}
	if group != "" {
		peer["group"] = group
	}
	event, err := json.Marshal(map[string]any{"type": "bgp", "bgp": map[string]any{
		"network-instance": source.networkInstance,
		"peer-owner":       source.owner, "connection-id": strconv.FormatUint(source.connectionID, 10),
		"message": map[string]any{"type": "state"}, "peer": peer, "state": state, "reason": reason,
	}})
	require.NoError(t, err)
	require.NoError(t, gp.handleEvent(string(event)))
}

// limitRetained reports whether the cycle of source still holds IPv4 unicast.
func limitRetained(gp *grPlugin, source grSource) bool {
	return slices.Contains(gp.state.retainedFamilies(source), family.IPv4Unicast)
}

// TestRFC9494ReceivedStaleTimeIsLimited loses a session whose peer sent a
// Long-Lived Stale Time and measures, on a fake clock, how long the plugin keeps
// the stale IPv4 routes, what it tells bgp-rib and what it logs.
//
// RFC 9494 Section 4.2: "The timers received in the Long-Lived Graceful Restart
// Capability SHOULD be modifiable by local configuration, which may impose an
// upper bound, a lower bound, or both on their respective values."
// RFC 9494 Section 4.2: "The value of a Long-Lived Stale Time in the capability
// received from a neighbor MAY be reduced by local configuration."
//
// RFC requirement: RFC9494-4.2-11 positive -- a received time above max-stale-time, or above its default of one day, runs for the limit.
// RFC requirement: RFC9494-4.2-11 negative -- a received time at or below max-stale-time runs as the peer sent it.
// RFC requirement: RFC9494-4.2-12 positive -- max-stale-time 60 reduces 16777215 to 60 seconds, and 0 reduces it to no long-lived period.
// RFC requirement: RFC9494-4.2-12 negative -- max-stale-time never raises a shorter received time, and the received capability stays as sent.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-13 (a) to (e) and its reload.
// PREVENTS: a peer that is gone holding its routes in Ze for 194 days, a limit
// that bgp-rib does not learn, and a reload that changes a running timer.
func TestRFC9494ReceivedStaleTimeIsLimited(t *testing.T) {
	const oneDay = 86400
	cases := []struct {
		name           string
		limit          string
		received, kept uint32
		lowered        bool
	}{
		{"a limit of 60", "60", llgrStaleTimeMax, 60, true},
		{"b no limit written", "", llgrStaleTimeMax, oneDay, true},
		{"c limit of 0", "0", llgrStaleTimeMax, 0, true},
		{"d largest limit", "16777215", llgrStaleTimeMax, llgrStaleTimeMax, false},
		{"e shorter than the limit", "60", 30, 30, false},
		{"equal to the limit", "60", 60, 60, false},
	}
	entries := []struct {
		name string
		// listed is the one family of the GR capability the peer sent.
		listed grCapFamily
		// restart is the conventional period of IPv4 unicast.
		restart time.Duration
	}{
		{"after the Restart Time", famIPv4, 3 * time.Second},
		{"at the loss", famIPv6, 0},
	}
	withGRLoggerRestored(t)
	for _, tc := range cases {
		for _, entry := range entries {
			for _, path := range rfc9494Paths {
				t.Run(tc.name+"/"+entry.name+"/"+path.name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						var logs bytes.Buffer
						SetLogger(slogutil.LoggerWithOutput(grSubsystem, "info", &logs))
						gp, rec := newRecordedGRPlugin()
						defer gp.stopAllInstances()
						require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(limitConfig(tc.limit)))
						source := grFixtureSource(t, testPeer, 701, 41)
						limitSession(gp, source, testCap(3, entry.listed), tc.received)

						limitState(t, gp, source, limitPeerName, "", "down", path.structured)
						synctest.Wait()
						assert.Equal(t, tc.received, gp.peerLLGRCaps[source.owner].Families[0].LLST, "the received capability stays as the peer sent it")

						kept := time.Duration(tc.kept) * time.Second
						if end := entry.restart + kept; end == 0 {
							assert.False(t, limitRetained(gp, source), "a family with no period of either kind is not retained")
						} else {
							<-time.After(end - time.Nanosecond)
							synctest.Wait()
							assert.True(t, limitRetained(gp, source), "the routes go too early")
							<-time.After(time.Nanosecond)
							synctest.Wait()
							assert.False(t, limitRetained(gp, source), "the routes outlive the limit")
							assert.True(t, slices.ContainsFunc(rec.all(), func(command string) bool {
								return strings.HasPrefix(command, "request bgp rib source purge-stale") && strings.HasSuffix(command, "family ipv4/unicast")
							}), "bgp-rib is told to purge the family")
						}

						marks := slices.DeleteFunc(rec.all(), func(command string) bool { return !strings.Contains(command, "long-lived-remaining") })
						if tc.kept == 0 {
							assert.Empty(t, marks, "no long-lived period begins")
						} else {
							require.Len(t, marks, 1)
							assert.Contains(t, marks[0], "long-lived-remaining "+strconv.FormatInt(int64(kept), 10)+" ", "bgp-rib gets the lowered time")
						}

						if !tc.lowered {
							assert.NotContains(t, logs.String(), limitLogLine)
							return
						}
						require.Equal(t, 1, strings.Count(logs.String(), limitLogLine), logs.String())
						for line := range strings.SplitSeq(logs.String(), "\n") {
							if !strings.Contains(line, limitLogLine) {
								continue
							}
							for _, want := range []string{testPeer, limitPeerName, "ipv4/unicast", "received-seconds=16777215", "limit-seconds=" + strconv.FormatUint(uint64(tc.kept), 10)} {
								assert.Contains(t, line, want)
							}
						}
					})
				})
			}
		}
	}

	// bgp-gr stops after the loss, so the timer of bgp-rib alone removes the route.
	t.Run("bgp-rib alone keeps the limit", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp, rib := newGRWithRealRIB(t)
			require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(limitConfig("4")))
			limitSession(gp, rib.source, testCap(0, famIPv4), llgrStaleTimeMax)
			rib.received("18c63364", grReceivedAttrs)
			limitState(t, gp, rib.source, limitPeerName, "", "down", true)
			synctest.Wait()
			rib.down()
			gp.state.stopAll()

			<-time.After(4*time.Second - time.Nanosecond)
			synctest.Wait()
			requireLLGRStale(t, rib, llgrRouteOfFirst)
			<-time.After(time.Nanosecond)
			synctest.Wait()
			require.Empty(t, rib.routes(llgrRouteOfFirst))
		})
	})

	// RFC 9494 Section 4.2: "If a Long-Lived Stale Time timer is running for routes
	// with a given AFI/SAFI received from a peer, it MUST NOT be updated (other than
	// by manual operator intervention) until the peer has established and
	// synchronized a new session."
	t.Run("a reload applies at the next loss", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var logs bytes.Buffer
			SetLogger(slogutil.LoggerWithOutput(grSubsystem, "info", &logs))
			gp, _ := newRecordedGRPlugin()
			defer gp.stopAllInstances()
			tx := gp.newRuntimeConfigTx(&filterapitest.Notifier{})
			require.NoError(t, tx.Configure(limitConfig("10")))
			deadlineOf := func(source grSource) time.Time {
				t.Helper()
				synctest.Wait() // a Restart Time of zero ends in a timer callback
				deadline, running := gp.state.llgrDeadline(source, family.IPv4Unicast)
				require.True(t, running, "the long-lived timer runs")
				return deadline
			}

			first := grFixtureSource(t, testPeer, 701, 41)
			limitSession(gp, first, testCap(0, famIPv4), llgrStaleTimeMax)
			limitState(t, gp, first, limitPeerName, "", "down", true)
			original := deadlineOf(first)
			require.Equal(t, time.Now().Add(10*time.Second), original)

			require.NoError(t, tx.Verify(limitConfig("20")))
			require.NoError(t, tx.Apply())
			assert.Equal(t, original, deadlineOf(first), "the reload leaves the running timer alone")

			// The peer is lost again before its End-of-RIB: the same timer goes on.
			<-time.After(4 * time.Second)
			logs.Reset()
			second := grFixtureSource(t, testPeer, 701, 42)
			limitSession(gp, second, testCap(0, famIPv4), llgrStaleTimeMax)
			limitState(t, gp, second, limitPeerName, "", "up", true)
			limitState(t, gp, second, limitPeerName, "", "down", true)
			assert.Equal(t, original, deadlineOf(second), "a timer that runs is not started again")
			assert.NotContains(t, logs.String(), limitLogLine, "no time was lowered for a timer that goes on")

			// The peer synchronizes, so the next loss starts a new timer.
			third := grFixtureSource(t, testPeer, 701, 43)
			limitSession(gp, third, testCap(0, famIPv4), llgrStaleTimeMax)
			limitState(t, gp, third, limitPeerName, "", "up", true)
			gp.handleEOREvent(third, map[string]any{"eor": map[string]any{"family": "ipv4/unicast"}})
			require.False(t, gp.state.peerActive(third), "End-of-RIB ended the cycle")
			limitState(t, gp, third, limitPeerName, "", "down", true)
			assert.Equal(t, time.Now().Add(20*time.Second), deadlineOf(third), "the new limit applies")
			assert.Equal(t, 1, strings.Count(logs.String(), limitLogLine), logs.String())
			assert.Contains(t, logs.String(), "limit-seconds=20")
		})
	})
}

// TestMaxStaleTimeOfPeerGroupRangeAndInstance loses one session of each kind of
// neighbor and reads the time the state machine took for it.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-13: the graceful-restart
// block of a peer replaces that of its group, a member of a listen range gets the
// limit of its group, and each network instance has its own limits.
// PREVENTS: a limit that only a peer with its own block gets, and the limit of a
// peer in one network instance ruling a peer of the same name in another.
func TestMaxStaleTimeOfPeerGroupRangeAndInstance(t *testing.T) {
	limited := func(limit string) map[string]any {
		return limitBlock(map[string]any{grStaleTimeLeaf: "3600", maxStaleTimeLeaf: limit})
	}
	core, ixp := limited("200"), limited("300")
	core["peer"] = map[string]any{
		"own":      limited("100"),
		"inherits": map[string]any{},
		"replaces": limitBlock(map[string]any{grStaleTimeLeaf: "3600"}),
	}
	ixp["connection"] = map[string]any{"remote": map[string]any{"ip": "dynamic"}}
	sections := slices.Concat(
		limitSection("", map[string]any{
			// A peer and a group can have the same name.
			"peer":  map[string]any{"ixp": limited("500")},
			"group": map[string]any{"core": core, "ixp": ixp},
		}),
		limitSection("red", map[string]any{"peer": map[string]any{"ixp": limited("400")}}))

	for _, path := range rfc9494Paths {
		t.Run(path.name, func(t *testing.T) {
			gp, _ := newRecordedGRPlugin()
			t.Cleanup(gp.stopAllInstances)
			tx := gp.newRuntimeConfigTx(&filterapitest.Notifier{})
			require.NoError(t, tx.Configure(sections))
			took := func(owner uint64, instance, name, group string) uint32 {
				t.Helper()
				source, err := newGRSourceInInstance(instance, "10.0.0.2", owner, 41)
				require.NoError(t, err)
				limitSession(gp, source, testCap(120, famIPv4), llgrStaleTimeMax)
				limitState(t, gp, source, name, group, "down", path.structured)
				mgr := gp.stateManagerFor(instance)
				mgr.mu.Lock()
				defer mgr.mu.Unlock()
				require.NotNil(t, mgr.peers[owner], "the loss started a cycle")
				return mgr.peers[owner].llgrCap.Families[0].LLST
			}
			assert.Equal(t, uint32(100), took(1, "", "own", "core"), "the peer's own block")
			assert.Equal(t, uint32(200), took(2, "", "inherits", "core"), "the block of its group")
			assert.Equal(t, uint32(86400), took(3, "", "replaces", "core"), "its own block, which states no limit")
			assert.Equal(t, uint32(300), took(4, "", "dyn-10.0.0.2", "ixp"), "a member of a listen range")
			assert.Equal(t, uint32(500), took(5, "", "ixp", ""), "a peer with the name of a group")
			assert.Equal(t, uint32(400), took(6, "red", "ixp", ""), "the same name in another network instance")

			// A delivery that names one instance keeps the limits of the others.
			require.NoError(t, tx.Verify(limitSection("red", map[string]any{"peer": map[string]any{"ixp": limited("600")}})))
			require.NoError(t, tx.Apply())
			assert.Equal(t, uint32(600), took(7, "red", "ixp", ""))
			assert.Equal(t, uint32(100), took(8, "", "own", "core"))

			peer, err := newGRPeer("10.0.0.2", 1)
			require.NoError(t, err)
			gp.onPeerRemoved(peer)
			assert.NotContains(t, gp.configuredPeers, uint64(1), "a removed peer leaves nothing behind")
		})
	}
}

// TestMaxStaleTimeRange loads max-stale-time from configuration text at each edge
// of its range, and reads the limit the plugin installs and the code-71 value it
// declares.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects, Boundary Tests, max-stale-time
// 0..16777215, and the default of one day.
// PREVENTS: a value the 24-bit field cannot hold, a limit that changes what the
// peer sees on the wire, and a default that differs from the YANG module.
func TestMaxStaleTimeRange(t *testing.T) {
	entryConfig := func(entry string) string {
		return grConfig([]string{"ipv4/unicast"}, "\t\t\t\t\tlong-lived { family { "+entry+" } }\n")
	}
	for _, tc := range []struct {
		name, entry string
		want        uint32
	}{
		{"unset", "ipv4/unicast { stale-time 3600; }", 86400},
		{"smallest", "ipv4/unicast { stale-time 3600; max-stale-time 0; }", 0},
		{"largest", "ipv4/unicast { stale-time 3600; max-stale-time 16777215; }", 16777215},
		{"one line without a limit", "ipv4/unicast 3600;", 86400},
		{"one line with a limit", "ipv4/unicast 3600 60;", 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := entryConfig(tc.entry)
			payload, declared := llgrPayloadForConfig(t, text)
			require.True(t, declared)
			assert.Equal(t, "00010100000e10", payload, "code 71 carries stale-time and never the limit")

			gp := &grPlugin{}
			require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(bgpSection(deliverBGPSection(t, text))))
			limits := gp.staleLimitsOf("", grConfiguredPeer{name: "peer1"})
			require.Contains(t, limits, family.IPv4Unicast)
			assert.Equal(t, tc.want, limits.of(family.IPv4Unicast))
		})
	}

	for _, value := range []string{"-1", "16777216", "ten"} {
		_, err := zeconfig.LoadConfig(entryConfig("ipv4/unicast { stale-time 3600; max-stale-time "+value+"; }"), "test.conf", nil)
		require.ErrorContains(t, err, value, "the schema refuses %s", value)

		// The plugin refuses the same values when no schema stood in front of it.
		block := limitBlock(map[string]any{grStaleTimeLeaf: "3600", maxStaleTimeLeaf: value})
		err = refuseUncarriedGRSections(limitSection("", map[string]any{"peer": map[string]any{limitPeerName: block}}))
		require.ErrorContains(t, err, "max-stale-time")
		require.ErrorContains(t, err, limitPeerName)
	}

	schema, err := zeconfig.YANGSchema()
	require.NoError(t, err)
	node, err := schema.Lookup("bgp/peer/session/capability/graceful-restart/long-lived/family/max-stale-time")
	require.NoError(t, err)
	leaf, ok := node.(*zeconfig.LeafNode)
	require.True(t, ok)
	assert.Equal(t, strconv.Itoa(maxStaleTimeDefault), leaf.Default, "the plugin and its YANG module state one default")
}

// TestMaxStaleTimeChangeOwesNoFilterNotice reloads only max-stale-time.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-13: a changed limit waits
// for the next loss.
// PREVENTS: a reload of the limit making the reactor send the routes of the peer again.
func TestMaxStaleTimeChangeOwesNoFilterNotice(t *testing.T) {
	configOf := func(limit string) grRuntimeConfig {
		cfg, present, err := parseGRRuntimeConfigOver(grRuntimeConfig{}, limitConfig(limit))
		require.NoError(t, err)
		require.True(t, present)
		return cfg
	}
	before, after := configOf("60"), configOf("120")
	require.NotEqual(t, before, after, "the reload is a change the transaction installs")
	assert.Equal(t, filterapi.DefinitionChange{}, changedAdvertiseStale(before, after))
}
