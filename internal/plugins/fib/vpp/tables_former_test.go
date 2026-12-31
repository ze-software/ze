// Design: docs/architecture/fib/fib-depth-4-srv6.md -- what stays in a former main table after a restart
// Related: doctor_srv6.go -- the fib-vpp-srv6 findings these tests read
// Related: tables.go -- finishReplayWindow, formerSteeringLocked and removeFormerMain
// Related: tables_srv6_test.go -- the model, the writer and the clean-up itself

package fibvpp

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/sr"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
)

// formerTableState is VPP and the store after a writer with the main table in
// VPP table 0 steered steeredPrefix and instancePrefix, both main routes.
func formerTableState(t *testing.T, store srv6StateStore) *srModelChannel {
	t.Helper()
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))
	ch := newSRv6Model(0, 7)
	f := openSRv6Writer(ch, store, 0)
	f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable), steerChange(instancePrefix, testMainTable)))
	require.Len(t, ch.steers, 2)
	return ch
}

// requireFormerWarning checks that the one finding is the warning for
// steeredPrefix in VPP table 0.
func requireFormerWarning(t *testing.T, f *fibVPP) {
	t.Helper()
	findings, err := answerDoctorCheck(srv6CheckName, f, nil)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeSRv6FormerTable, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Contains(t, findings[0].Message, "10.4.0.0/16 stays in IP table 0")
	assert.Equal(t, "vppctl sr steer del l3 10.4.0.0/16 fib-table 0, then sudo systemctl restart ze", findings[0].Fix)
}

// TestVPPSRv6SteeringLeftInFormerTableIsReported restarts with table-id 7 and
// announces one of the two prefixes steered in table 0.
//
// VALIDATES: AC-25 -- the steering of the prefix no message names stays. Once
// the replay had its time, doctor names the prefix, its table and the command
// that removes the steering, until the prefix is announced or the fix is made.
// PREVENTS: steering that captures traffic for ever and that nothing reports.
func TestVPPSRv6SteeringLeftInFormerTableIsReported(t *testing.T) {
	left := srv6RouteKey{prefix: steeredPrefix, table: 0}
	moved := srv6RouteKey{prefix: instancePrefix, table: 7}
	restarted := func(t *testing.T) (*srModelChannel, srv6StateStore, *fibVPP) {
		t.Helper()
		store := newSRv6TestStore(t)
		ch := formerTableState(t, store)
		f := openSRv6Writer(ch, store, 7)
		f.processEvent(makeBatch(steerChange(instancePrefix, testMainTable)))
		require.Equal(t, map[srv6RouteKey]uint32{left: 0, moved: 7}, steering(t, ch))
		assert.Empty(t, srv6DoctorFindings(f), "the replay can still announce the prefix")
		f.finishReplayWindow()
		requireFormerWarning(t, f)
		return ch, store, f
	}

	t.Run("announced again", func(t *testing.T) {
		ch, _, f := restarted(t)
		ch.fail = "sr_steering_add_del"
		f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
		findings := srv6DoctorFindings(f)
		require.Len(t, findings, 1, "a refused announcement is reported, not a prefix nobody announced")
		assert.Equal(t, codeSRv6Refused, findings[0].Code)

		f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
		assert.Equal(t, map[srv6RouteKey]uint32{{prefix: steeredPrefix, table: 7}: 7, moved: 7}, steering(t, ch))
		assert.Empty(t, srv6DoctorFindings(f))
	})

	t.Run("removed by hand", func(t *testing.T) {
		ch, store, _ := restarted(t)
		// What the vppctl command of the fix does to VPP.
		ch.steers = slices.DeleteFunc(ch.steers, func(s sr.SrSteeringAddDel) bool { return s.TableID == 0 })
		f := openSRv6Writer(ch, store, 7)
		f.finishReplayWindow()
		assert.Empty(t, srv6DoctorFindings(f))
		keys, err := store.ListKeys(srv6StatePrefix)
		require.NoError(t, err)
		assert.NotContains(t, keys, srv6RouteStateKey(left), "the restart forgets the record")
		assert.Contains(t, keys, srv6RouteStateKey(moved))
		assert.Len(t, ch.policies, 1, "the policy of table 0 goes with its last steering")
	})
}

// TestVPPSRv6FormerTableWarningWaitsForTheReplay runs the writer over steering
// left in table 0, with no route to announce.
//
// VALIDATES: AC-38 -- doctor says nothing for labelSweepDelay, then reports the
// steering, also when no route arrived to restore the ownership records.
// PREVENTS: a warning for every prefix during the replay after a restart, and a
// writer whose run never ends the wait.
func TestVPPSRv6FormerTableWarningWaitsForTheReplay(t *testing.T) {
	previous := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	setFibVPPEventBus(&syncBus{})
	store := &srRPCBoundedStore{files: make(map[string][]byte)}
	ch := formerTableState(t, store)
	seed := openSRv6Writer(ch, store, 0)
	seed.processEvent(makeBatch(withdrawChange(instancePrefix, testMainTable)))
	require.Len(t, ch.steers, 1)

	synctest.Test(t, func(t *testing.T) {
		f := openSRv6Writer(ch, store, 7)
		ctx, cancel := context.WithCancel(t.Context())
		go f.run(ctx, false)
		answerFirstReplay(t, f)
		time.Sleep(labelSweepDelay - time.Second)
		synctest.Wait()
		assert.Empty(t, srv6DoctorFindings(f))
		time.Sleep(2 * time.Second)
		synctest.Wait()
		requireFormerWarning(t, f)
		cancel()
		synctest.Wait()
	})
}

// TestVPPSRv6FailedFormerCleanupFinding announces a prefix whose steering in
// the former table cannot be removed.
//
// VALIDATES: AC-38 -- the finding says the old steering can still forward, and
// a clean-up that failed only after the steering went leaves no finding.
// PREVENTS: "it is not forwarding via SRv6" for a prefix the old and the new
// steering both forward.
func TestVPPSRv6FailedFormerCleanupFinding(t *testing.T) {
	store := newSRv6TestStore(t)
	ch := formerTableState(t, store)
	f := openSRv6Writer(ch, store, 7)
	require.NoError(t, f.restoreSRv6())
	at := slices.IndexFunc(ch.steers, func(s sr.SrSteeringAddDel) bool { return s.Prefix == toVPPPrefix(steeredPrefix) })
	require.GreaterOrEqual(t, at, 0)
	owned := ch.steers[at].BsidAddr
	ch.steers[at].BsidAddr = toIP6Address(netip.MustParseAddr("fd02::99"))

	f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
	assert.True(t, f.srv6Installed[srv6RouteKey{prefix: steeredPrefix, table: 7}])
	findings := srv6DoctorFindings(f)
	require.Len(t, findings, 1)
	assert.Equal(t, codeSRv6Refused, findings[0].Code)
	assert.Contains(t, findings[0].Message, "10.4.0.0/16 in its former IP table 0 could not be removed")
	assert.Contains(t, findings[0].Message, "VPP can still forward the prefix through it")
	assert.NotContains(t, findings[0].Message, "not forwarding")

	ch.steers[at].BsidAddr = owned
	f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
	assert.Empty(t, srv6DoctorFindings(f))

	ch.fail = "sr_policy_del" // the last steering of table 0 goes, then its policy is refused once
	f.processEvent(makeBatch(steerChange(instancePrefix, testMainTable)))
	assert.Equal(t, map[srv6RouteKey]uint32{
		{prefix: steeredPrefix, table: 7}: 7, {prefix: instancePrefix, table: 7}: 7}, steering(t, ch))
	assert.Empty(t, srv6DoctorFindings(f))
}

// TestVPPSRv6RefusalFindingSaysWhatStillForwards refuses the plain route that
// should replace SRv6 steering.
//
// VALIDATES: the finding says VPP can still forward through the steering that
// the failed replacement left in place.
// PREVENTS: "it is not forwarding via SRv6" while the steering is there.
func TestVPPSRv6RefusalFindingSaysWhatStillForwards(t *testing.T) {
	ch := newSRv6Model(0, 7)
	f := openSRv6Writer(ch, newSRv6TestStore(t), 7)
	f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
	f.backend = &mockBackend{err: errors.New("injected IP replacement failure")}
	f.processEvent(makeBatch(incomingChange{Action: routeaction.Update, Prefix: steeredPrefix,
		TableID: testMainTable, NextHop: netip.MustParseAddr("192.0.2.1")}))
	require.Len(t, ch.steers, 1)
	findings := srv6DoctorFindings(f)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "VPP can still forward it through the SRv6 steering it holds")
	assert.NotContains(t, findings[0].Message, "not forwarding")
}

// TestVPPSRv6MissingTableFixNamesTheCommand steers into a table VPP does not
// hold, once per address family.
//
// VALIDATES: AC-22, R-9 -- the finding's fix is the command that creates the
// table for the family of the prefix, then the restart.
// PREVENTS: a fix that names the restart alone, which meets the same refusal.
func TestVPPSRv6MissingTableFixNamesTheCommand(t *testing.T) {
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))
	for prefix, want := range map[string]string{
		"10.4.0.0/16":      "vppctl ip table add 1003, then sudo systemctl restart ze",
		"2001:db8:10::/48": "vppctl ip6 table add 1003, then sudo systemctl restart ze",
	} {
		f := openSRv6Writer(newSRv6Model(0, 7), newSRv6TestStore(t), 7)
		f.processEvent(makeBatch(steerChange(netip.MustParsePrefix(prefix), 1003)))
		findings := srv6DoctorFindings(f)
		require.Len(t, findings, 1)
		assert.Equal(t, want, findings[0].Fix)
		assert.NotContains(t, findings[0].Message, "fix:", "the finding carries one fix")
	}
}

// TestVPPInstanceTakesOverMainFallback announces an instance route where an
// older Ze kept a fallback record of the main table.
//
// VALIDATES: AC-25, R-13 -- the record names the instance from then on, for a
// plain and for a labeled route, and the next main change of the prefix removes
// nothing from the VPP table of the instance.
// PREVENTS: an instance losing its route because main used that VPP table once.
func TestVPPInstanceTakesOverMainFallback(t *testing.T) {
	const instance = 1500
	key := srv6RouteKey{prefix: steeredPrefix, table: instance}
	for name, labels := range map[string][]uint32{"plain": nil, "labeled": {300}} {
		t.Run(name, func(t *testing.T) {
			ch, store := newSRv6Model(0, 7, instance), newSRv6TestStore(t)
			seed := newGovppSRv6Backend(ch, instance, store, defaultTestSRv6Locators())
			require.NoError(t, seed.restore())
			require.NoError(t, seed.saveFallback(&srv6Fallback{Prefix: steeredPrefix, Table: instance,
				NextHop: "192.0.2.1", MPLS: labels != nil, Confirmed: true}))

			f := openSRv6Writer(ch, store, 7)
			plain, pushes := &mockBackend{}, &mockMPLSBackend{}
			f.backend, f.mplsBackend = plain, pushes
			f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, Prefix: steeredPrefix, TableID: instance,
				NextHop: netip.MustParseAddr("192.0.2.1"), Labels: labels}))
			data, err := store.ReadKey(srv6PrefixStateKey("fallback", key))
			require.NoError(t, err)
			var record srv6Fallback
			require.NoError(t, json.Unmarshal(data, &record))
			assert.Equal(t, srv6Fallback{Prefix: steeredPrefix, Table: instance, RouteTable: instance,
				NextHop: "192.0.2.1", MPLS: labels != nil, Confirmed: true}, record)

			f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, Prefix: steeredPrefix,
				TableID: testMainTable, NextHop: netip.MustParseAddr("192.0.2.2")}))
			assert.Len(t, plain.adds, 1, "the main route is installed")
			assert.Empty(t, plain.dels)
			assert.Empty(t, plain.richDels)
			assert.Empty(t, pushes.delTables)
			kept, err := store.ReadKey(srv6PrefixStateKey("fallback", key))
			require.NoError(t, err)
			assert.Equal(t, data, kept)
		})
	}
}
