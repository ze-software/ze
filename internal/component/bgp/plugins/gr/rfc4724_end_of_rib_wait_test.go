// Design: docs/guide/graceful-restart.md -- end-of-rib-wait, how long a neighbor that is back keeps its stale routes
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, Procedures for the Receiving Speaker
// Related: gr_end_of_rib_wait.go -- the wait and what ends it
// Related: rfc9494_stale_time_limit_test.go -- the configuration and session helpers used here
// Related: real_rib_test.go -- registered RIB engine
package gr

import (
	"bytes"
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
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// waitLogLine is the start of the line that reports a wait that ended.
	waitLogLine = "no End-of-RIB from the peer within end-of-rib-wait"

	waitPurgeIPv4 = "request bgp rib source purge-stale owner 701 connection 41 family ipv4/unicast"
	waitPurgeIPv6 = "request bgp rib source purge-stale owner 701 connection 41 family ipv6/unicast"
	waitRelease   = "request bgp rib source release-routes owner 701 connection 41"
)

// waitBlock is a peer or a group that carries IPv4 and IPv6 unicast. wait is its
// end-of-rib-wait, or empty when the operator writes none. longLived also lists IPv4
// unicast under long-lived.
func waitBlock(wait string, longLived bool) map[string]any {
	block := map[string]any{grShortLivedNode: map[string]any{}}
	if wait != "" {
		block[endOfRIBWaitLeaf] = wait
	}
	if longLived {
		block[grLongLivedNode] = map[string]any{grFamilyNode: map[string]any{"ipv4/unicast": map[string]any{grStaleTimeLeaf: "3600"}}}
	}
	return map[string]any{"session": map[string]any{
		"family":     map[string]any{"ipv4/unicast": map[string]any{}, "ipv6/unicast": map[string]any{}},
		"capability": map[string]any{grConfigName: block},
	}}
}

func waitConfig(wait string, longLived bool) []sdk.ConfigSection {
	return limitSection("", map[string]any{"peer": map[string]any{limitPeerName: waitBlock(wait, longLived)}})
}

// waitSession records what the two OPENs of source exchanged when neither side sent
// a Long-Lived Graceful Restart Capability.
func waitSession(gp *grPlugin, source grSource, cap *grPeerCap) {
	cap.connectionID = source.connectionID
	gp.mu.Lock()
	gp.peerCaps[source.owner] = cap
	gp.mu.Unlock()
	declareLocalLLGR(gp, source)
}

// waitMark is the command that gives bgp-rib its deadline for one family.
func waitMark(seconds int, fam string) string {
	return "request bgp rib source mark-stale owner 701 connection 41 restart-time " + strconv.Itoa(seconds) + " family " + fam
}

// waitAdvance moves the fake clock and lets every timer callback finish.
func waitAdvance(d time.Duration) {
	<-time.After(d)
	synctest.Wait()
}

// waitLogged answers the lines that report a wait that ended.
func waitLogged(logs *bytes.Buffer) []string {
	var lines []string
	for line := range strings.SplitSeq(logs.String(), "\n") {
		if strings.Contains(line, waitLogLine) {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestEndOfRIBWaitEndsStaleRoutesAfterReturn loses a session whose peer announced a
// Restart Time of 5 seconds, brings it back after 2, and measures on a fake clock when
// the plugin tells bgp-rib to remove the routes that are still stale. bgp-rib got its
// own deadline, the Restart Time plus 5 seconds, at the loss.
//
// RFC 4724 Section 4.2: "To put an upper bound on the amount of time a router retains
// the stale routes, an implementation MAY support a (configurable) timer that imposes
// this upper bound."
//
// RFC requirement: RFC4724-4.2-13 positive -- with end-of-rib-wait 20 and no End-of-RIB from the returned peer, the stale routes of each family still waiting are purged exactly 20 seconds after the return.
// RFC requirement: RFC4724-4.2-13 negative -- the timer removes nothing once the End-of-RIB of each family arrived, once the session was lost again, or for a family in its long-lived period.
// RFC requirement: RFC8538-4.1-2 positive -- with end-of-rib-wait 20 and no End-of-RIB from the returned peer, the stale routes of each family still waiting are purged exactly 20 seconds after the return.
// RFC requirement: RFC8538-4.1-2 negative -- the timer removes nothing once the End-of-RIB of each family arrived, once the session was lost again, or for a family in its long-lived period.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-15 (a) to (c), (e) and (f), and
// a reload that changes end-of-rib-wait while the timer runs.
// PREVENTS: the stale routes of a peer that is back going 10 seconds after the loss
// while the peer still sends its table, or staying for ever when it never says it is done.
func TestEndOfRIBWaitEndsStaleRoutesAfterReturn(t *testing.T) {
	withGRLoggerRestored(t)
	for _, path := range rfc9494Paths {
		first := grFixtureSource(t, testPeer, 701, 41)
		second := grFixtureSource(t, testPeer, 701, 42)
		restarting := func() *grPeerCap { return testCap(5, famIPv4, famIPv6) }

		// lose configures end-of-rib-wait 20 and loses the first session. It answers a
		// reader of the commands sent after the call.
		lose := func(t *testing.T, logs *bytes.Buffer) (*grPlugin, func() []string) {
			t.Helper()
			SetLogger(slogutil.LoggerWithOutput(grSubsystem, "info", logs))
			gp, rec := newRecordedGRPlugin()
			t.Cleanup(gp.stopAllInstances)
			require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(waitConfig("20", false)))
			waitSession(gp, first, restarting())
			limitState(t, gp, first, limitPeerName, "", "down", path.structured)
			synctest.Wait()
			before := len(rec.all())
			return gp, func() []string { return rec.all()[before:] }
		}
		// comeBack returns the session after 2 seconds, with F set for both families.
		comeBack := func(t *testing.T, gp *grPlugin, sent func() []string) {
			t.Helper()
			waitAdvance(2 * time.Second)
			waitSession(gp, second, restarting())
			limitState(t, gp, second, limitPeerName, "", "up", path.structured)
			require.Equal(t, []string{waitMark(20, "ipv4/unicast"), waitMark(20, "ipv6/unicast")}, sent(),
				"bgp-rib gets the new deadline of each family, and no route goes")
		}

		t.Run("a End-of-RIB 15 seconds after the loss/"+path.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				gp, sent := lose(t, &logs)
				comeBack(t, gp, sent)
				waitAdvance(13 * time.Second)
				require.Len(t, sent(), 2, "every stale route is kept until the End-of-RIB")

				gp.handleEOREvent(second, rfc4724EOR(family.IPv4Unicast))
				assert.Equal(t, []string{waitPurgeIPv4}, sent()[2:])
				gp.handleEOREvent(second, rfc4724EOR(family.IPv6Unicast))
				done := []string{waitPurgeIPv4, waitPurgeIPv6, waitRelease}
				assert.Equal(t, done, sent()[2:])

				waitAdvance(time.Minute)
				assert.Equal(t, done, sent()[2:], "the timer removes nothing after the last End-of-RIB")
				assert.Empty(t, waitLogged(&logs))
			})
		})

		t.Run("b no End-of-RIB/"+path.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				gp, sent := lose(t, &logs)
				comeBack(t, gp, sent)
				waitAdvance(20*time.Second - time.Nanosecond)
				require.Len(t, sent(), 2, "the routes go too early")
				waitAdvance(time.Nanosecond)
				assert.Equal(t, []string{waitPurgeIPv4, waitPurgeIPv6, waitRelease}, sent()[2:])
				assert.False(t, gp.state.peerActive(second), "the cycle is over")

				lines := waitLogged(&logs)
				require.Len(t, lines, 1, logs.String())
				for _, want := range []string{testPeer, limitPeerName, "ipv4/unicast", "ipv6/unicast", "wait-seconds=20"} {
					assert.Contains(t, lines[0], want)
				}
			})
		})

		t.Run("b End-of-RIB for one family/"+path.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				gp, sent := lose(t, &logs)
				comeBack(t, gp, sent)
				gp.handleEOREvent(second, rfc4724EOR(family.IPv4Unicast))
				waitAdvance(20 * time.Second)
				assert.Equal(t, []string{waitPurgeIPv4, waitPurgeIPv6, waitRelease}, sent()[2:])
				lines := waitLogged(&logs)
				require.Len(t, lines, 1, logs.String())
				assert.Contains(t, lines[0], "ipv6/unicast")
				assert.NotContains(t, lines[0], "ipv4/unicast", "its End-of-RIB came")
			})
		})

		t.Run("c lost again before the End-of-RIB/"+path.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				gp, sent := lose(t, &logs)
				comeBack(t, gp, sent)
				waitAdvance(5 * time.Second)
				limitState(t, gp, second, limitPeerName, "", "down", path.structured)
				again := []string{
					"request bgp rib source purge-stale owner 701 connection 41",
					"request bgp rib source retain-routes owner 701 connection 42 on-down families ipv4/unicast ipv6/unicast",
					"request bgp rib source mark-stale owner 701 connection 42 restart-time 5",
				}
				require.Equal(t, again, sent()[2:])
				waitAdvance(5*time.Second - time.Nanosecond)
				require.Equal(t, again, sent()[2:], "the new loss starts the Restart Time again")
				waitAdvance(time.Nanosecond)
				again = append(again, "request bgp rib source release-routes owner 701 connection 42")
				require.Equal(t, again, sent()[2:])
				waitAdvance(time.Minute)
				assert.Equal(t, again, sent()[2:], "the timer of the return never fires")
				assert.Empty(t, waitLogged(&logs))
			})
		})

		t.Run("e no return/"+path.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				_, sent := lose(t, &logs)
				waitAdvance(5*time.Second - time.Nanosecond)
				require.Empty(t, sent())
				waitAdvance(time.Nanosecond)
				assert.Equal(t, []string{waitRelease}, sent(), "the Restart Time decides, as before")
				assert.Empty(t, waitLogged(&logs))
			})
		})

		t.Run("f a family in its long-lived period/"+path.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				SetLogger(slogutil.LoggerWithOutput(grSubsystem, "info", &logs))
				gp, rec := newRecordedGRPlugin()
				defer gp.stopAllInstances()
				require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(waitConfig("20", true)))
				// The capability omits IPv4, so its long-lived period of 50 seconds
				// begins at the loss.
				limitSession(gp, first, testCap(5, famIPv6), 50)
				limitState(t, gp, first, limitPeerName, "", "down", path.structured)
				waitAdvance(2 * time.Second)
				deadline, running := gp.state.llgrDeadline(first, family.IPv4Unicast)
				require.True(t, running)

				before := len(rec.all())
				limitSession(gp, second, restarting(), 50)
				limitState(t, gp, second, limitPeerName, "", "up", path.structured)
				require.Equal(t, []string{waitMark(20, "ipv6/unicast")}, rec.all()[before:], "only the family in its Restart Time waits")
				after, running := gp.state.llgrDeadline(first, family.IPv4Unicast)
				require.True(t, running)
				assert.Equal(t, deadline, after, "the return does not move the long-lived deadline")

				waitAdvance(20 * time.Second)
				require.Equal(t, []string{waitPurgeIPv6}, rec.all()[before+1:], "the wait ends for IPv6 alone")
				waitAdvance(28*time.Second - time.Nanosecond)
				require.Len(t, rec.all(), before+2)
				waitAdvance(time.Nanosecond)
				assert.Equal(t, []string{waitPurgeIPv6, waitPurgeIPv4}, rec.all()[before+1:], "50 seconds after the loss")
			})
		})

		t.Run("a reload applies at the next return/"+path.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				SetLogger(slogutil.LoggerWithOutput(grSubsystem, "info", &logs))
				gp, rec := newRecordedGRPlugin()
				defer gp.stopAllInstances()
				tx := gp.newRuntimeConfigTx(&filterapitest.Notifier{})
				require.NoError(t, tx.Configure(waitConfig("20", false)))
				waitSession(gp, first, restarting())
				limitState(t, gp, first, limitPeerName, "", "down", path.structured)
				waitSession(gp, second, restarting())
				limitState(t, gp, second, limitPeerName, "", "up", path.structured)
				waitAdvance(10 * time.Second)

				require.NoError(t, tx.Verify(waitConfig("40", false)))
				require.NoError(t, tx.Apply())
				waitAdvance(10*time.Second - time.Nanosecond)
				require.True(t, gp.state.peerActive(second))
				waitAdvance(time.Nanosecond)
				require.False(t, gp.state.peerActive(second), "the running wait keeps its 20 seconds")

				limitState(t, gp, second, limitPeerName, "", "down", path.structured)
				third := grFixtureSource(t, testPeer, 701, 43)
				waitSession(gp, third, restarting())
				limitState(t, gp, third, limitPeerName, "", "up", path.structured)
				assert.Contains(t, rec.all(), "request bgp rib source mark-stale owner 701 connection 42 restart-time 40 family ipv4/unicast")
				waitAdvance(40*time.Second - time.Nanosecond)
				require.True(t, gp.state.peerActive(third))
				waitAdvance(time.Nanosecond)
				assert.False(t, gp.state.peerActive(third), "the next return waits 40 seconds")
			})
		})
	}
}

// TestReturnedPeerRoutesEndInRIBAlone stops the timers of bgp-gr right after the
// return and reads the routes from the registered RIB engine.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-15 (d): bgp-rib removes the
// stale routes 5 seconds after end-of-rib-wait, counted from the return, and a route
// that was sent again stays fresh.
// PREVENTS: a bgp-gr that stopped leaving the old deadline, which counts from the loss,
// and a new deadline that marks a route the peer sent again.
func TestReturnedPeerRoutesEndInRIBAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gp, rib := newGRWithRealRIB(t)
		require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(waitConfig("4", false)))
		waitSession(gp, rib.source, testCap(2, famIPv4))
		rib.received("18c6336418c63365", grReceivedAttrs)
		limitState(t, gp, rib.source, limitPeerName, "", "down", true)
		rib.down()
		rib.requireStale(llgrRouteOfFirst, 1)
		rib.requireStale(llgrRouteOfSecond, 1)

		waitAdvance(time.Second)
		second := grFixtureSource(t, testPeer, rib.source.owner, 42)
		waitSession(gp, second, testCap(2, famIPv4))
		limitState(t, gp, second, limitPeerName, "", "up", true)
		rib.reconnect(second, 142)
		rib.received("18c63365", grReceivedAttrs)
		gp.state.stopAll()
		rib.requireStale(llgrRouteOfFirst, 1)
		requireFresh(t, rib, llgrRouteOfSecond)

		// The deadline of the loss, 2 + 5 seconds after it, passes on the way.
		waitAdvance(9*time.Second - time.Nanosecond)
		rib.requireStale(llgrRouteOfFirst, 1)
		waitAdvance(time.Nanosecond)
		require.Empty(t, rib.routes(llgrRouteOfFirst))
		requireFresh(t, rib, llgrRouteOfSecond)
	})
}

// TestEndOfRIBWaitOfPeerGroupRangeAndInstance reads the wait of each kind of neighbor.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-15: the graceful-restart block of
// a peer replaces that of its group, a member of a listen range gets the wait of its
// group, and each network instance has its own.
// PREVENTS: a wait that only a peer with its own block gets, and no wait at all for a
// peer without a graceful-restart block.
func TestEndOfRIBWaitOfPeerGroupRangeAndInstance(t *testing.T) {
	core, ixp := waitBlock("200", false), waitBlock("300", false)
	core["peer"] = map[string]any{
		"own":      waitBlock("100", false),
		"inherits": map[string]any{},
		"replaces": waitBlock("", false),
	}
	ixp["connection"] = map[string]any{"remote": map[string]any{"ip": "dynamic"}}
	gp := &grPlugin{}
	assert.Equal(t, uint16(360), gp.endOfRIBWaitFor("", grConfiguredPeer{name: "own"}), "before the first install")
	require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(slices.Concat(
		limitSection("", map[string]any{
			"peer":  map[string]any{"plain": map[string]any{}},
			"group": map[string]any{"core": core, "ixp": ixp},
		}),
		limitSection("red", map[string]any{"peer": map[string]any{"own": waitBlock("400", false)}}))))
	for _, tc := range []struct {
		name, instance, peer, group string
		want                        uint16
	}{
		{"its own block", "", "own", "core", 100},
		{"the block of its group", "", "inherits", "core", 200},
		{"its own block, which states no wait", "", "replaces", "core", 360},
		{"a member of a listen range", "", "dyn-10.0.0.2", "ixp", 300},
		{"no graceful-restart block", "", "plain", "", 360},
		{"another network instance", "red", "own", "", 400},
		{"a peer configuration does not name", "", "gone", "", 360},
	} {
		assert.Equal(t, tc.want, gp.endOfRIBWaitFor(tc.instance, grConfiguredPeer{name: tc.peer, group: tc.group}), tc.name)
	}
}

// TestEndOfRIBWaitRange loads end-of-rib-wait from configuration text at each edge of
// its range, and reads the wait the plugin installs and the code-64 value it declares.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects, Boundary Tests, end-of-rib-wait
// 1..4095, and the default of 360 seconds.
// PREVENTS: a wait of zero, which would drop every stale route at the return, a wait
// that changes what the peer sees on the wire, and a default that differs from the
// YANG module.
func TestEndOfRIBWaitRange(t *testing.T) {
	const shortLived = "\t\t\t\t\tshort-lived { restart-time 120; }\n"
	leaf := func(value string) string { return "\t\t\t\t\t" + endOfRIBWaitLeaf + " " + value + ";\n" }
	for _, tc := range []struct {
		name, body, payload string
		want                uint16
	}{
		{"unset", shortLived, "007800010100", 360},
		{"smallest", shortLived + leaf("1"), "007800010100", 1},
		{"largest", shortLived + leaf("4095"), "007800010100", 4095},
		{"without short-lived", leaf("30"), "0000", 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			section := deliverBGPSection(t, grConfig([]string{"ipv4/unicast"}, tc.body))
			caps := extractGRCapabilities(section)
			require.Len(t, caps, 1)
			assert.Equal(t, tc.payload, caps[0].Payload, "code 64 never carries the wait")

			gp := &grPlugin{}
			require.NoError(t, gp.newRuntimeConfigTx(&filterapitest.Notifier{}).Configure(bgpSection(section)))
			assert.Equal(t, tc.want, gp.endOfRIBWaitFor("", grConfiguredPeer{name: "peer1"}))
		})
	}

	for _, value := range []string{"-1", "0", "4096", "ten"} {
		_, err := zeconfig.LoadConfig(grConfig([]string{"ipv4/unicast"}, shortLived+leaf(value)), "test.conf", nil)
		require.ErrorContains(t, err, value, "the schema refuses %s", value)

		// The plugin refuses the same values when no schema stood in front of it.
		err = refuseUncarriedGRSections(waitConfig(value, false))
		require.ErrorContains(t, err, endOfRIBWaitLeaf)
		require.ErrorContains(t, err, limitPeerName)
	}

	schema, err := zeconfig.YANGSchema()
	require.NoError(t, err)
	node, err := schema.Lookup("bgp/peer/session/capability/graceful-restart/" + endOfRIBWaitLeaf)
	require.NoError(t, err)
	setting, ok := node.(*zeconfig.LeafNode)
	require.True(t, ok)
	assert.Equal(t, strconv.Itoa(endOfRIBWaitDefault), setting.Default, "the plugin and its YANG module state one default")
}

// TestEndOfRIBWaitChangeOwesNoFilterNotice reloads only end-of-rib-wait.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-15: a changed wait applies from
// the next return.
// PREVENTS: a reload of the wait making the reactor send the routes of the peer again.
func TestEndOfRIBWaitChangeOwesNoFilterNotice(t *testing.T) {
	configOf := func(wait string) grRuntimeConfig {
		cfg, present, err := parseGRRuntimeConfigOver(grRuntimeConfig{}, waitConfig(wait, false))
		require.NoError(t, err)
		require.True(t, present)
		return cfg
	}
	before, after := configOf("60"), configOf("120")
	require.NotEqual(t, before, after, "the reload is a change the transaction installs")
	assert.Equal(t, filterapi.DefinitionChange{}, changedAdvertiseStale(before, after))
}
