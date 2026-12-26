// Design: docs/architecture/fib/fib-depth-4-srv6.md -- deterministic locator BSID allocation, live reload, migration, and doctor checks
// Related: srv6.go -- resolveActiveLocator, allocateBSID, steeringMatchesCurrent
// Related: srv6_state.go -- restore indexing of active vs former locator policies
// Related: doctor_srv6.go -- srv6RefusalFix and codeSRv6FormerLocator

package fibvpp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/sr"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/segmentrouting"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestSRv6AllocatorDeterministicSkipsReservedOwnedLiveAndSID verifies that
// allocateBSID starts at host offset 1 (never offset 0), skips the remote
// Service SID, skips owned b.policies entries, skips foreign live VPP policies,
// and handles wide /16 prefixes without overflow.
//
// VALIDATES: AC-2, R-5 -- deterministic sequential BSID allocation skipping
// reserved host 0, remote SID, owned policies, and live VPP policies.
// PREVENTS: allocating host 0, colliding with a foreign VPP policy or remote
// SID, or overflowing uint64 on /16../63 locator prefixes.
func TestSRv6AllocatorDeterministicSkipsReservedOwnedLiveAndSID(t *testing.T) {
	t.Run("skips offset 0, remote SID, foreign live, and owned policies", func(t *testing.T) {
		channel := &srModelChannel{policies: make(map[ip_types.IP6Address]sr.SrPolicyAdd)}
		// Pre-seed a foreign live policy at ::2.
		foreignBSID := netip.MustParseAddr("2001:db8:96::2")
		channel.policies[toIP6Address(foreignBSID)] = sr.SrPolicyAdd{
			BsidAddr: toIP6Address(foreignBSID),
			IsEncap:  true,
			Weight:   1,
			Sids:     sr.Srv6SidList{NumSids: 1, Weight: 1},
		}

		store := newSRv6TestStore(t)
		backend := newGovppSRv6Backend(channel, 0, store, defaultTestSRv6Locators())

		// First route uses a remote Service SID equal to ::1 (first non-zero host).
		// Allocator MUST skip ::0 (network), ::1 (remote SID), and ::2 (foreign live),
		// landing deterministically on ::3.
		sidAtOffsetOne := netip.MustParseAddr("2001:db8:96::1")
		pfx1 := netip.MustParsePrefix("192.0.2.1/32")
		require.NoError(t, backend.addSRv6Steer(pfx1, sidAtOffsetOne, 0))
		require.Len(t, channel.steers, 1)
		got1 := netip.AddrFrom16(channel.steers[0].BsidAddr)
		assert.Equal(t, netip.MustParseAddr("2001:db8:96::3"), got1)
		assert.NotEqual(t, netip.MustParseAddr("2001:db8:96::"), got1, "host offset 0 must never be allocated")
		assert.NotEqual(t, sidAtOffsetOne, got1, "remote Service SID must never be reused as BSID")

		// Second route uses a distinct remote SID outside the locator: allocator
		// picks ::1 (now free since sid != ::1), skipping ::0.
		pfx2 := netip.MustParsePrefix("192.0.2.2/32")
		require.NoError(t, backend.addSRv6Steer(pfx2, netip.MustParseAddr("2001:db8:1::a"), 0))
		require.Len(t, channel.steers, 2)
		assert.Equal(t, netip.MustParseAddr("2001:db8:96::1"), netip.AddrFrom16(channel.steers[1].BsidAddr))

		// Third route uses another distinct remote SID: ::1 (owned), ::2 (foreign),
		// ::3 (owned) are all occupied, so allocator lands deterministically on ::4.
		pfx3 := netip.MustParsePrefix("192.0.2.3/32")
		require.NoError(t, backend.addSRv6Steer(pfx3, netip.MustParseAddr("2001:db8:1::b"), 0))
		require.Len(t, channel.steers, 3)
		assert.Equal(t, netip.MustParseAddr("2001:db8:96::4"), netip.AddrFrom16(channel.steers[2].BsidAddr))
	})

	t.Run("wide /16 locator allocates ::1 without uint64 overflow", func(t *testing.T) {
		channel := &srModelChannel{policies: make(map[ip_types.IP6Address]sr.SrPolicyAdd)}
		backend := newGovppSRv6Backend(channel, 0, newSRv6TestStore(t),
			testSRv6LocatorAtomic(map[string]string{"wide": "2001::/16"}))
		require.NoError(t, backend.addSRv6Steer(netip.MustParsePrefix("192.0.2.10/32"), netip.MustParseAddr("2001:db8:1::a"), 0))
		require.Len(t, channel.steers, 1)
		assert.Equal(t, netip.MustParseAddr("2001::1"), netip.AddrFrom16(channel.steers[0].BsidAddr))
	})
}

// TestSRv6AllocatorExhaustionFailsBeforeMutation verifies exact /126 capacity
// (offsets ::1, ::2, ::3) and proves the 4th distinct SID returns
// *srv6LocatorError BEFORE any savePolicy durable write or SrPolicyAdd VPP RPC.
//
// VALIDATES: AC-2, R-3 -- /126 allocates ::1, ::2, ::3 and refuses the 4th
// before any durable write or VPP RPC.
// PREVENTS: stray planned policy records or zero/colliding BSIDs on exhaustion.
func TestSRv6AllocatorExhaustionFailsBeforeMutation(t *testing.T) {
	channel := &srModelChannel{policies: make(map[ip_types.IP6Address]sr.SrPolicyAdd)}
	store := newSRv6TestStore(t)
	backend := newGovppSRv6Backend(channel, 0, store,
		testSRv6LocatorAtomic(map[string]string{"small": "2001:db8:96::/126"}))

	wantBSIDs := []netip.Addr{
		netip.MustParseAddr("2001:db8:96::1"),
		netip.MustParseAddr("2001:db8:96::2"),
		netip.MustParseAddr("2001:db8:96::3"),
	}
	for i, want := range wantBSIDs {
		pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 51, 100, byte(i + 1)}), 32)
		sid := netip.MustParseAddr("2001:db8:1::" + string(rune('a'+i)))
		require.NoError(t, backend.addSRv6Steer(pfx, sid, 0))
		assert.Equal(t, want, netip.AddrFrom16(channel.steers[i].BsidAddr))
	}

	beforeReq := len(channel.requests)
	beforePolicies := len(channel.policies)
	beforeKeys, err := store.ListKeys(srv6StatePrefix)
	require.NoError(t, err)

	err = backend.addSRv6Steer(netip.MustParsePrefix("198.51.100.4/32"), netip.MustParseAddr("2001:db8:1::d"), 0)
	require.Error(t, err)
	locErr, ok := errors.AsType[*srv6LocatorError](err)
	require.True(t, ok, "error = %T (%v), want *srv6LocatorError", err, err)
	assert.Contains(t, locErr.problem, "small")
	assert.Contains(t, locErr.problem, "2001:db8:96::/126")
	assert.Equal(t, "set segment-routing srv6 locator small prefix <ipv6-prefix>", locErr.fix)

	assert.Equal(t, beforeReq, len(channel.requests), "exhaustion must fail before SrPolicyAdd")
	assert.Equal(t, beforePolicies, len(channel.policies))
	afterKeys, err := store.ListKeys(srv6StatePrefix)
	require.NoError(t, err)
	assert.Equal(t, len(beforeKeys), len(afterKeys), "exhaustion must fail before savePolicy")
}

// TestSRv6LocatorResolutionSingleMultiExplicit verifies active locator
// resolution across 0 locators, 1 locator, >1 locators without selector,
// explicit valid selector, and explicit missing selector.
//
// VALIDATES: AC-2 -- fail-closed locator resolution rules and exact opererr fix
// commands.
// PREVENTS: arbitrary selection when multiple locators exist or silent fallback
// when none is configured.
func TestSRv6LocatorResolutionSingleMultiExplicit(t *testing.T) {
	t.Run("zero locators refuses with set segment-routing fix", func(t *testing.T) {
		cfg := srv6LocatorConfig{}
		_, err := cfg.resolveActiveLocator()
		require.Error(t, err)
		locErr, ok := errors.AsType[*srv6LocatorError](err)
		require.True(t, ok)
		assert.Equal(t, "set segment-routing srv6 locator <name> prefix <ipv6-prefix>", locErr.fix)
		assert.Contains(t, err.Error(), locErr.fix)
	})

	t.Run("single locator auto-selected without explicit selector", func(t *testing.T) {
		cfg := srv6LocatorConfig{
			locators: testSRv6LocatorSet(map[string]string{"local": "2001:db8:96::/64"}),
		}
		loc, err := cfg.resolveActiveLocator()
		require.NoError(t, err)
		assert.Equal(t, "local", loc.Name())
		assert.Equal(t, netip.MustParsePrefix("2001:db8:96::/64"), loc.Prefix())
	})

	t.Run("multiple locators without selector refuses naming sorted candidates", func(t *testing.T) {
		cfg := srv6LocatorConfig{
			locators: testSRv6LocatorSet(map[string]string{
				"zulu":  "2001:db8:98::/64",
				"alpha": "2001:db8:96::/64",
				"mike":  "2001:db8:97::/64",
			}),
		}
		_, err := cfg.resolveActiveLocator()
		require.Error(t, err)
		locErr, ok := errors.AsType[*srv6LocatorError](err)
		require.True(t, ok)
		assert.Contains(t, locErr.problem, "alpha, mike, zulu")
		assert.Equal(t, "set fib vpp srv6 locator <name>", locErr.fix)
	})

	t.Run("explicit selector picks named locator", func(t *testing.T) {
		cfg := srv6LocatorConfig{
			locators: testSRv6LocatorSet(map[string]string{
				"alpha": "2001:db8:96::/64",
				"beta":  "2001:db8:97::/64",
			}),
			selector: "beta",
		}
		loc, err := cfg.resolveActiveLocator()
		require.NoError(t, err)
		assert.Equal(t, "beta", loc.Name())
		assert.Equal(t, netip.MustParsePrefix("2001:db8:97::/64"), loc.Prefix())
	})

	t.Run("explicit selector naming missing locator refuses", func(t *testing.T) {
		cfg := srv6LocatorConfig{
			locators: testSRv6LocatorSet(map[string]string{
				"alpha": "2001:db8:96::/64",
			}),
			selector: "missing",
		}
		_, err := cfg.resolveActiveLocator()
		require.Error(t, err)
		locErr, ok := errors.AsType[*srv6LocatorError](err)
		require.True(t, ok)
		assert.Contains(t, locErr.problem, "missing")
		assert.Contains(t, locErr.problem, "alpha")
		assert.Equal(t, "set fib vpp srv6 locator <name>", locErr.fix)
	})
}

// TestSRv6WithdrawAndIPReplaceSucceedWithoutLocator verifies that removing
// SRv6 locator config never blocks withdrawals or SRv6-to-IP replacements.
//
// VALIDATES: AC-2, R-2 -- delSRv6Steer and replaceSRv6WithIP succeed cleanly
// when no locator is configured.
// PREVENTS: stranding active SRv6 routes if an operator removes the locator
// block before withdrawing or replacing routes.
func TestSRv6WithdrawAndIPReplaceSucceedWithoutLocator(t *testing.T) {
	channel := newSRv6Model(0)
	store := newSRv6TestStore(t)
	locators := defaultTestSRv6Locators()
	ip := &srIPModelBackend{routes: make(map[srv6RouteKey]vppRichRoute)}
	f := newFibVPP(ip)
	f.srv6Backend = newGovppSRv6Backend(channel, 0, store, locators)

	pfxWithdraw := netip.MustParsePrefix("192.0.2.0/24")
	pfxReplace := netip.MustParsePrefix("198.51.100.0/24")
	sid1 := netip.MustParseAddr("2001:db8:1::a")
	sid2 := netip.MustParseAddr("2001:db8:2::b")

	f.processEvent(makeBatch(
		incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: pfxWithdraw, SRv6SID: sid1},
		incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: pfxReplace, SRv6SID: sid2},
	))
	require.Len(t, channel.policies, 2)
	require.Len(t, channel.steers, 2)

	// Remove all locators live.
	locators.Store(&srv6LocatorConfig{})

	// Withdraw pfxWithdraw without a locator -> succeeds and cleans up policy.
	f.processEvent(makeBatch(incomingChange{Action: routeaction.Withdraw, TableID: testMainTable, Prefix: pfxWithdraw}))
	assert.Len(t, channel.steers, 1)
	assert.Len(t, channel.policies, 1)
	assert.Empty(t, srv6DoctorFindings(f))

	// Replace pfxReplace with plain IP without a locator -> succeeds and cleans up policy.
	nh := netip.MustParseAddr("203.0.113.1")
	f.processEvent(makeBatch(incomingChange{Action: routeaction.Update, TableID: testMainTable, Prefix: pfxReplace, NextHop: nh}))
	assert.Empty(t, channel.steers)
	assert.Empty(t, channel.policies)
	assert.Contains(t, ip.routes, srv6RouteKey{prefix: pfxReplace, table: 0})
	assert.Empty(t, srv6DoctorFindings(f))
}

// reloadAllFibVPPSections builds both fib/vpp and segment-routing/srv6 sections
// as reloadConfigSections delivers them to fib-vpp.
func reloadAllFibVPPSections(t *testing.T, previous, candidate map[string]any) []sdk.ConfigSection {
	t.Helper()
	sections, err := config.BuildReloadSections(nil, previous, candidate, []string{configRoot, segmentrouting.SRv6SectionPath}, nil)
	if err != nil {
		t.Fatalf("BuildReloadSections: %v", err)
	}
	return sections
}

func srLocatorTree(fibVPP map[string]any, locators map[string]string) map[string]any {
	tree := map[string]any{}
	if fibVPP != nil {
		tree["fib"] = map[string]any{"vpp": fibVPP}
	}
	if len(locators) > 0 {
		rawLocs := make(map[string]any, len(locators))
		for name, pfx := range locators {
			rawLocs[name] = map[string]any{"prefix": pfx}
		}
		tree["segment-routing"] = map[string]any{
			"srv6": map[string]any{"locator": rawLocs},
		}
	}
	return tree
}

// TestSRv6LocatorLiveReloadAndMigration verifies:
// (1) parseFibVPPSections handles fib/vpp-only, segment-routing/srv6-only,
// combined, and partial-deletion reload shapes without clobbering either root;
// (2) live locator commits never block on fibMu during a slow VPP reconnect;
// (3) changing the active locator live installs new routes in the new locator,
// warns about former-locator policies under doctor-fib-vpp-srv6-former-locator,
// migrates re-announced prefixes make-before-break, releases the old policy at
// refs == 0, and clears the warning.
//
// VALIDATES: AC-2, AC-4, R-4 -- lock-free atomic live reload, make-before-break
// migration, and former-locator doctor lifecycle.
// PREVENTS: live reload blocking on fibMu, partial section clobbering, or
// addSRv6Steer short-circuiting a prefix stuck on a former locator.
func TestSRv6LocatorLiveReloadAndMigration(t *testing.T) {
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))

	t.Run("parseFibVPPSections preserves both roots across reload shapes", func(t *testing.T) {
		locA := map[string]string{"alpha": "2001:db8:96::/64"}
		locAB := map[string]string{"alpha": "2001:db8:96::/64", "beta": "2001:db8:97::/64"}
		fibSel := map[string]any{"table-id": "7", "srv6": map[string]any{"locator": "beta"}}

		// Only segment-routing/srv6 present (no fib/vpp block).
		cfg, present, err := parseFibVPPSections(reloadAllFibVPPSections(t, nil, srLocatorTree(nil, locA)))
		require.NoError(t, err)
		assert.True(t, present)
		assert.Equal(t, uint32(0), cfg.tableID)
		assert.Equal(t, defaultBatchSize, cfg.batchSize)
		assert.Equal(t, "", cfg.srv6Locator)
		assert.Equal(t, []string{"alpha"}, cfg.srv6Locators.Names())

		// Both fib/vpp and segment-routing/srv6 present; only segment-routing/srv6 changed.
		prev := srLocatorTree(fibSel, locA)
		cand := srLocatorTree(fibSel, locAB)
		cfg, present, err = parseFibVPPSections(reloadAllFibVPPSections(t, prev, cand))
		require.NoError(t, err)
		assert.True(t, present)
		assert.Equal(t, uint32(7), cfg.tableID)
		assert.Equal(t, "beta", cfg.srv6Locator)
		assert.Equal(t, []string{"alpha", "beta"}, cfg.srv6Locators.Names())

		// Delete segment-routing/srv6 while fib/vpp stays.
		cfg, present, err = parseFibVPPSections(reloadAllFibVPPSections(t, cand, srLocatorTree(map[string]any{"table-id": "7"}, nil)))
		require.NoError(t, err)
		assert.True(t, present)
		assert.Equal(t, uint32(7), cfg.tableID)
		assert.Equal(t, 0, cfg.srv6Locators.Len())

		// Delete fib/vpp while segment-routing/srv6 stays.
		cfg, present, err = parseFibVPPSections(reloadAllFibVPPSections(t, cand, srLocatorTree(nil, locAB)))
		require.NoError(t, err)
		assert.True(t, present)
		assert.Equal(t, uint32(0), cfg.tableID)
		assert.Equal(t, "", cfg.srv6Locator)
		assert.Equal(t, []string{"alpha", "beta"}, cfg.srv6Locators.Names())
	})

	t.Run("live commit does not block on fibMu and migrates routes make-before-break", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		bus := &syncBus{}
		previousBus := eventBusPtr.Load()
		setFibVPPEventBus(bus)

		channel := newSRv6Model(0)
		store := newSRv6TestStore(t)
		var writerMu sync.Mutex
		var currentWriter *fibVPP
		var openings atomic.Int32
		blockReconnect := make(chan struct{})
		unblockReconnect := sync.OnceFunc(func() { close(blockReconnect) })
		reconnectEntered := make(chan struct{})
		openedFirst := make(chan struct{})

		pluginEnd, engineEnd := net.Pipe()
		mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
		exited := make(chan int, 1)
		go func() {
			exited <- runFibVPPWithOpener(pluginEnd, func(_ *vppcomp.Connector, table uint32, _ srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig]) (*fibVPP, error) {
				n := openings.Add(1)
				if n == 2 {
					close(reconnectEntered)
					<-blockReconnect
					return nil, errors.New("reconnect ended")
				}
				f := newFibVPP(&mockBackend{})
				f.srv6TableID, f.ipTableID = table, table
				f.srv6Backend = newGovppSRv6Backend(channel, table, store, locators)
				writerMu.Lock()
				currentWriter = f
				writerMu.Unlock()
				if n == 1 {
					close(openedFirst)
				}
				return f, nil
			})
		}()
		t.Cleanup(func() {
			unblockReconnect()
			_ = mux.Close()
			_ = engineEnd.Close()
			select {
			case <-exited:
			case <-time.After(10 * time.Second):
				t.Error("fib-vpp did not exit on cleanup")
			}
			cancel()
			eventBusPtr.Store(previousBus)
		})

		answer := func(method string) {
			t.Helper()
			req := <-mux.Requests()
			require.Equal(t, method, req.Method)
			if method == rpc.MethodDeclareRegistration {
				require.NoError(t, mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))
				return
			}
			require.NoError(t, mux.SendOK(ctx, req.ID))
		}
		call := func(method string, input any) {
			t.Helper()
			res, err := mux.CallRPC(ctx, method, input)
			require.NoError(t, err)
			if len(res) > 0 {
				var out rpc.ConfigApplyOutput
				require.NoError(t, json.Unmarshal(res, &out))
				require.Empty(t, out.Error)
			}
		}

		treeA := srLocatorTree(map[string]any{"table-id": "0"}, map[string]string{"locA": "2001:db8:96::/64"})
		treeB := srLocatorTree(map[string]any{"table-id": "0"}, map[string]string{"locB": "2001:db8:97::/64"})

		answer(rpc.MethodDeclareRegistration)
		call("ze-plugin-callback:configure", rpc.ConfigureInput{Sections: reloadAllFibVPPSections(t, nil, treeA)})
		answer("ze-plugin-engine:declare-capabilities")
		call("ze-plugin-callback:share-registry", nil)
		answer("ze-plugin-engine:ready")
		<-openedFirst

		writerMu.Lock()
		f := currentWriter
		writerMu.Unlock()
		require.NotNil(t, f)

		p1 := netip.MustParsePrefix("192.0.2.1/32")
		p2 := netip.MustParsePrefix("192.0.2.2/32")
		p3 := netip.MustParsePrefix("192.0.2.3/32")
		sid := netip.MustParseAddr("2001:db8:1::a")

		// Install p1 and p2 under locA -> both share 2001:db8:96::1.
		f.processEvent(makeBatch(
			incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: p1, SRv6SID: sid},
			incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: p2, SRv6SID: sid},
		))
		require.Len(t, channel.policies, 1)
		oldBSID := netip.MustParseAddr("2001:db8:96::1")
		assert.Contains(t, channel.policies, toIP6Address(oldBSID))
		assert.Empty(t, srv6DoctorFindings(f))

		// Live reload from locA to locB without opening a new writer.
		call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: reloadAllFibVPPSections(t, treeA, treeB)})
		call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{{Root: segmentrouting.SRv6SectionPath}}})
		assert.Equal(t, int32(1), openings.Load(), "locator live reload must not reopen writer")

		// Doctor warns about remaining former-locator BSID 2001:db8:96::1.
		findings := srv6DoctorFindings(f)
		require.Len(t, findings, 1)
		assert.Equal(t, codeSRv6FormerLocator, findings[0].Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
		assert.Contains(t, findings[0].Message, oldBSID.String())
		assert.Contains(t, findings[0].Message, "locB")

		// New route p3 with same SID allocates new policy inside locB (2001:db8:97::1).
		f.processEvent(makeBatch(
			incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: p3, SRv6SID: sid},
		))
		newBSID := netip.MustParseAddr("2001:db8:97::1")
		assert.Len(t, channel.policies, 2)
		assert.Contains(t, channel.policies, toIP6Address(newBSID))

		// Re-announcing p1 migrates make-before-break onto newBSID; oldBSID stays while p2 references it.
		beforeP1 := len(channel.requests)
		f.processEvent(makeBatch(
			incomingChange{Action: routeaction.Update, TableID: testMainTable, Prefix: p1, SRv6SID: sid},
		))
		assert.Equal(t, []string{"sr_steering_add_del"}, channel.requests[beforeP1:],
			"p1 must migrate make-before-break onto existing newBSID without deleting oldBSID")
		assert.Len(t, channel.policies, 2)
		assert.Len(t, srv6DoctorFindings(f), 1, "oldBSID still has p2 referencing it")

		// Re-announcing p2 migrates p2 onto newBSID and deletes oldBSID (refs == 0), clearing the warning.
		beforeP2 := len(channel.requests)
		f.processEvent(makeBatch(
			incomingChange{Action: routeaction.Update, TableID: testMainTable, Prefix: p2, SRv6SID: sid},
		))
		assert.Equal(t, []string{"sr_steering_add_del", "sr_policy_del"}, channel.requests[beforeP2:])
		assert.Len(t, channel.policies, 1)
		assert.Contains(t, channel.policies, toIP6Address(newBSID))
		assert.Empty(t, srv6DoctorFindings(f), "former-locator warning must clear once old policy is released")

		// Verify live commit does NOT block while reconnect holds fibMu.
		reconnected := make(chan error, 1)
		go func() {
			_, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "")
			reconnected <- err
		}()
		<-reconnectEntered
		call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: reloadAllFibVPPSections(t, treeB, treeA)})
		call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{{Root: segmentrouting.SRv6SectionPath}}})
		unblockReconnect()
		require.NoError(t, <-reconnected)
	})
}

// TestSRv6RestoreMidMigrationTwoPoliciesForSameSID proves that restarting while
// one route uses a former-locator policy and another route for the SAME SID
// uses a new-locator policy succeeds cleanly without "multiple owned SRv6
// policies for SID", keeps the former policy owned for forwarding and cleanup,
// reports it under doctor-fib-vpp-srv6-former-locator, and completes migration
// cleanly on re-announcement.
//
// VALIDATES: AC-2, AC-5, R-1 -- mid-migration restore safety.
// PREVENTS: restore() bricking fib-vpp with "multiple owned SRv6 policies for SID"
// after a locator prefix change.
func TestSRv6RestoreMidMigrationTwoPoliciesForSameSID(t *testing.T) {
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))
	channel := newSRv6Model(0)
	store := newSRv6TestStore(t)
	locators := testSRv6LocatorAtomic(map[string]string{"locA": "2001:db8:96::/64"})

	f := newFibVPP(&mockBackend{})
	f.srv6Backend = newGovppSRv6Backend(channel, 0, store, locators)

	p1 := netip.MustParsePrefix("192.0.2.1/32")
	p2 := netip.MustParsePrefix("192.0.2.2/32")
	sid := netip.MustParseAddr("2001:db8:1::a")

	// Install p1 and p2 on locA -> both use 2001:db8:96::1.
	f.processEvent(makeBatch(
		incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: p1, SRv6SID: sid},
		incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: p2, SRv6SID: sid},
	))
	oldBSID := netip.MustParseAddr("2001:db8:96::1")
	require.Contains(t, channel.policies, toIP6Address(oldBSID))

	// Switch to locB and migrate ONLY p1, leaving p2 on oldBSID.
	locators.Store(&srv6LocatorConfig{
		locators: testSRv6LocatorSet(map[string]string{"locB": "2001:db8:97::/64"}),
	})
	f.processEvent(makeBatch(
		incomingChange{Action: routeaction.Update, TableID: testMainTable, Prefix: p1, SRv6SID: sid},
	))
	newBSID := netip.MustParseAddr("2001:db8:97::1")
	require.Len(t, channel.policies, 2)
	require.Contains(t, channel.policies, toIP6Address(oldBSID))
	require.Contains(t, channel.policies, toIP6Address(newBSID))

	// Restart fib-vpp with locB active while BOTH policies exist for the same SID.
	restarted := newFibVPP(&mockBackend{})
	restartedBackend := newGovppSRv6Backend(channel, 0, store, locators)
	restarted.srv6Backend = restartedBackend
	require.NoError(t, restarted.restoreSRv6(), "mid-migration restart must not fail with duplicate-SID error")

	// Only newBSID is indexed in bySID; oldBSID remains owned in policies.
	assert.Contains(t, restartedBackend.policies, oldBSID)
	assert.Contains(t, restartedBackend.policies, newBSID)
	require.NotNil(t, restartedBackend.bySID[sid])
	assert.Equal(t, newBSID, restartedBackend.bySID[sid].BSID)

	// Doctor warns about oldBSID under codeSRv6FormerLocator.
	findings := srv6DoctorFindings(restarted)
	require.Len(t, findings, 1)
	assert.Equal(t, codeSRv6FormerLocator, findings[0].Code)
	assert.Contains(t, findings[0].Message, oldBSID.String())

	// Re-announcing p2 after restart migrates it onto newBSID and deletes oldBSID.
	restarted.processEvent(makeBatch(
		incomingChange{Action: routeaction.Update, TableID: testMainTable, Prefix: p2, SRv6SID: sid},
	))
	assert.Len(t, channel.policies, 1)
	assert.Contains(t, channel.policies, toIP6Address(newBSID))
	assert.NotContains(t, channel.policies, toIP6Address(oldBSID))
	assert.Empty(t, srv6DoctorFindings(restarted))
}

// TestSRv6DoctorReportsLocatorRefusal proves fib-vpp-srv6 reports
// *srv6LocatorError refusals under codeSRv6Refused with exact set remediation
// commands (without duplicating "fix:"), registers codeSRv6FormerLocator in
// diagnostic.Lookup, and clears refusals once a valid locator is configured.
//
// VALIDATES: AC-2 -- doctor diagnostics for unset, ambiguous, and exhausted
// SRv6 locators and code metadata registration.
// PREVENTS: generic restart remedies when the operator must configure or select
// an SRv6 locator.
func TestSRv6DoctorReportsLocatorRefusal(t *testing.T) {
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))
	assert.NotNil(t, diagnostic.Lookup(codeSRv6FormerLocator), "ze show diagnostic describes codeSRv6FormerLocator")

	prefix := netip.MustParsePrefix("192.0.2.0/24")
	sid := netip.MustParseAddr("2001:db8:1::a")

	t.Run("zero locators", func(t *testing.T) {
		channel := newSRv6Model(0)
		locators := testSRv6LocatorAtomic(nil)
		f := newFibVPP(&mockBackend{})
		f.srv6Backend = newGovppSRv6Backend(channel, 0, newSRv6TestStore(t), locators)

		f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: prefix, SRv6SID: sid}))
		findings, err := answerDoctorCheck(srv6CheckName, f, nil)
		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Equal(t, codeSRv6Refused, findings[0].Code)
		assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
		assert.Equal(t, "set segment-routing srv6 locator <name> prefix <ipv6-prefix>", findings[0].Fix)
		assert.NotContains(t, findings[0].Message, "fix:", "doctor message must not duplicate fix:")

		// Configuring a locator and re-announcing clears the refusal.
		locators.Store(&srv6LocatorConfig{
			locators: testSRv6LocatorSet(map[string]string{"local": testSRv6LocatorPrefix}),
		})
		f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: prefix, SRv6SID: sid}))
		findings, err = answerDoctorCheck(srv6CheckName, f, nil)
		require.NoError(t, err)
		assert.Empty(t, findings)
	})

	t.Run("multiple locators without selector", func(t *testing.T) {
		channel := newSRv6Model(0)
		locators := testSRv6LocatorAtomic(map[string]string{
			"beta":  "2001:db8:97::/64",
			"alpha": "2001:db8:96::/64",
		})
		f := newFibVPP(&mockBackend{})
		f.srv6Backend = newGovppSRv6Backend(channel, 0, newSRv6TestStore(t), locators)

		f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: prefix, SRv6SID: sid}))
		findings, err := answerDoctorCheck(srv6CheckName, f, nil)
		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Equal(t, codeSRv6Refused, findings[0].Code)
		assert.Contains(t, findings[0].Message, "alpha, beta")
		assert.Equal(t, "set fib vpp srv6 locator <name>", findings[0].Fix)
		assert.NotContains(t, findings[0].Message, "fix:")
	})

	t.Run("exhausted /126 locator", func(t *testing.T) {
		channel := newSRv6Model(0)
		locators := testSRv6LocatorAtomic(map[string]string{"tiny": "2001:db8:96::/126"})
		f := newFibVPP(&mockBackend{})
		f.srv6Backend = newGovppSRv6Backend(channel, 0, newSRv6TestStore(t), locators)

		for i, s := range []string{"2001:db8:1::1", "2001:db8:1::2", "2001:db8:1::3"} {
			pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), 32)
			f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, TableID: testMainTable, Prefix: pfx, SRv6SID: netip.MustParseAddr(s)}))
		}
		require.Empty(t, srv6DoctorFindings(f))

		f.processEvent(makeBatch(incomingChange{
			Action:  routeaction.Add,
			TableID: testMainTable,
			Prefix:  netip.MustParsePrefix("192.0.2.4/32"),
			SRv6SID: netip.MustParseAddr("2001:db8:1::4"),
		}))
		findings := srv6DoctorFindings(f)
		require.Len(t, findings, 1)
		assert.Equal(t, codeSRv6Refused, findings[0].Code)
		assert.Contains(t, findings[0].Message, "tiny")
		assert.Equal(t, "set segment-routing srv6 locator tiny prefix <ipv6-prefix>", findings[0].Fix)
		assert.NotContains(t, findings[0].Message, "fix:")
	})
}
