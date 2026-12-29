// Design: docs/architecture/behavior/peer-lifecycle.md -- a commit ends the retention it no longer permits
// Related: retention_withdrawn.go -- endWithdrawnRetention
// Related: llgr_down_writer_test.go -- llgrDownLiveRouter, the real bgp-gr and bgp-rib
// Related: retained_purge_announce_test.go -- registerRetainer, retentionSteps

package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// longLivedScopes is what a peer's configuration permits with families under
// `long-lived`, as the registration of the real bgp-gr reads it.
func longLivedScopes(t *testing.T, families ...string) []retention.Scope {
	t.Helper()
	listed := make(map[string]any, len(families))
	for _, name := range families {
		listed[name] = map[string]any{"stale-time": "3600"}
	}
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65000, 0x01020301)
	require.NoError(t, applyNegotiationConfig("peer", map[string]any{"capability": map[string]any{
		"graceful-restart": map[string]any{"long-lived": map[string]any{"family": listed}},
	}}, settings))
	return settings.RetentionScopes
}

// setRetentionScopes writes scopes on peer as its configuration would have.
func setRetentionScopes(peer *Peer, scopes []retention.Scope) {
	peer.mu.Lock()
	defer peer.mu.Unlock()
	peer.settings.RetentionScopes = scopes
}

// commitPeerSettings commits edit on the settings of peer through the decision and
// the journaled swap a reload uses, and releases the commit's export reconcile.
func commitPeerSettings(t *testing.T, r *Reactor, peer *Peer, edit func(*PeerSettings)) error {
	t.Helper()
	current := peer.settingsSnapshot()
	next := *current
	edit(&next)
	apply, reason := peerSettingsSwapPlan(current, &next, peer.currentSession())
	require.Empty(t, reason, "precondition: the edit restarts no session")
	journal := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: "tx-retention", deadline: time.Now().Add(30 * time.Second)}
	err := (&reactorAPIAdapter{r: r}).swapPeerSettingsJournaled([]peerSettingsSwap{{
		key: next.PeerKey(), next: &next, apply: apply,
	}}, journal)
	if err != nil {
		require.Empty(t, journal.Rollback())
		r.CompleteExportReconcileTx("tx-retention", false)
		return err
	}
	journal.Discard()
	r.CompleteExportReconcileTx("tx-retention", true)
	return nil
}

// retainedSource announces 10.0.3.0/24 from the source of the live router, closes its
// TCP connection and waits until the route is at level. rows reads the route store.
func retainedSource(t *testing.T, restart uint16, level uint8) (source, receiver *lowLivePeer, rows func() []llgrWriterRoute) {
	t.Helper()
	peers, srv := llgrDownLiveRouter(t, restart)
	source, receiver = peers[0], peers[1]
	t.Cleanup(func() {
		// Stop GR timers before the SDK and sockets are released.
		for _, peer := range peers {
			peer.peer.reactor.notifyPeerClosed(peer.peer, closeWithReason(rpc.ReasonPeerRemoved))
		}
	})
	setRetentionScopes(source.peer, longLivedScopes(t, "ipv4/unicast"))
	raw := []byte{24, 10, 0, 3}
	source.send(t, message.PackTo(&message.Update{
		PathAttributes: []byte{
			0x40, 1, 1, 0, // ORIGIN: IGP.
			0x40, 2, 0, // AS_PATH: empty iBGP path.
			0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP: source.
			0x40, 5, 4, 0, 0, 0, 100, // LOCAL_PREF.
		},
		NLRI: raw,
	}, nil))
	lowEventually(t, func() bool {
		announced, _, _ := llgrDownWire(t, receiver, raw)
		return announced == 1
	}, "the route on the receiver's TCP connection")
	rows = func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", source.peer.addrString) }
	require.NoError(t, source.remote.Close())
	lowEventually(t, func() bool {
		stored := rows()
		return len(stored) == 1 && stored[0].Attributes.StaleLevel == level && source.peer.currentSession() == nil
	}, "the retained route")
	return source, receiver, rows
}

// TestLongLivedRemovalWithdrawsTheRetainedRoutes commits the removal of `long-lived`
// from a source that is down and in its long-lived period, through the real bgp-gr
// and bgp-rib.
//
// VALIDATES: RFC 9494 Section 5: "They MUST require affirmative configuration per
// AFI/SAFI in order to enable them." The route is gone when the swap returns, and
// a receiver with LLGR, which still held it, has it withdrawn. The answer is the same
// when another neighbor keeps `long-lived`.
// PREVENTS: routes that stay retained once the last `long-lived` took the export step
// for them out of every chain, and leave as ordinary routes.
// MUTATION: swapPeerJournaledWithGraphDiff without endWithdrawnRetention.
func TestLongLivedRemovalWithdrawsTheRetainedRoutes(t *testing.T) {
	for name, anotherKeepsIt := range map[string]bool{"the last neighbor": false, "another neighbor keeps it": true} {
		t.Run(name, func(t *testing.T) {
			source, receiver, rows := retainedSource(t, 0, 2)
			if anotherKeepsIt {
				setRetentionScopes(receiver.peer, longLivedScopes(t, "ipv4/unicast"))
			}
			raw := []byte{24, 10, 0, 3}
			lowEventually(t, func() bool {
				_, stale, _ := llgrDownWire(t, receiver, raw)
				return stale == 1
			}, "the stale route on the receiver's TCP connection")
			before, _, _ := llgrDownWire(t, receiver, raw)

			require.NoError(t, commitPeerSettings(t, source.peer.reactor, source.peer, func(next *PeerSettings) {
				next.RetentionScopes = nil
			}))
			require.Empty(t, rows(), "the route outlived the setting that let Ze keep it")
			lowEventually(t, func() bool {
				_, _, withdrawn := llgrDownWire(t, receiver, raw)
				return withdrawn == 1
			}, "the withdrawal on the receiver's TCP connection")
			after, _, _ := llgrDownWire(t, receiver, raw)
			require.Equal(t, before, after, "the commit announced a retained route")
		})
	}
}

// TestLongLivedRemovalLeavesTheRestartTime commits the same removal while the route is
// in the ordinary restart time.
//
// VALIDATES: the route stays at stale level 1, and goes when the restart time ends. It
// never reaches the long-lived level.
// PREVENTS: a commit that ends the ordinary graceful restart, which has its own
// configuration, and a long-lived period that begins with no configuration for it.
// MUTATION: retainedPurge.arguments without the stale level, or endLongLived without
// the write to state.llgrCap.
func TestLongLivedRemovalLeavesTheRestartTime(t *testing.T) {
	source, _, rows := retainedSource(t, 3, 1)
	require.NoError(t, commitPeerSettings(t, source.peer.reactor, source.peer, func(next *PeerSettings) {
		next.RetentionScopes = nil
	}))
	stored := rows()
	require.Len(t, stored, 1, "the commit ended the ordinary restart time")
	require.Equal(t, uint8(1), stored[0].Attributes.StaleLevel)
	lowEventually(t, func() bool {
		stored := rows()
		if len(stored) == 0 {
			return true
		}
		require.Equal(t, uint8(1), stored[0].Attributes.StaleLevel, "a long-lived period began")
		return false
	}, "the end of the restart time")
}

// TestUnrelatedCommitKeepsTheRetainedRoutes commits another setting of the source, and
// a family it does not retain, in its long-lived period.
//
// VALIDATES: the route stays at the long-lived level.
// PREVENTS: any commit on a neighbor that is down ending its retention.
// MUTATION: Withdrawn answers current whatever next holds.
func TestUnrelatedCommitKeepsTheRetainedRoutes(t *testing.T) {
	source, _, rows := retainedSource(t, 0, 2)
	setRetentionScopes(source.peer, longLivedScopes(t, "ipv4/unicast", "ipv6/unicast"))
	require.NoError(t, commitPeerSettings(t, source.peer.reactor, source.peer, func(next *PeerSettings) {
		next.Description = "edited"
	}))
	require.NoError(t, commitPeerSettings(t, source.peer.reactor, source.peer, func(next *PeerSettings) {
		next.RetentionScopes = longLivedScopes(t, "ipv4/unicast")
	}))
	stored := rows()
	require.Len(t, stored, 1)
	require.Equal(t, uint8(2), stored[0].Attributes.StaleLevel)
}

// TestLongLivedRemovalOnAGroupReachesItsMember reloads a listen-range group without
// `long-lived` while its member is in the long-lived period.
//
// VALIDATES: a member follows the group as a configured neighbor follows its own
// settings: its route is gone, and the member itself stays.
// PREVENTS: a group edit that reaches only the members that connect after it.
// MUTATION: hotSwappableSettings without RetentionScopes, which restarts the member.
func TestLongLivedRemovalOnAGroupReachesItsMember(t *testing.T) {
	lab, srv, group := retainingLab(t)
	lab.r.mu.Lock()
	group.Settings.RetentionScopes = longLivedScopes(t, "ipv4/unicast")
	lab.r.mu.Unlock()
	stored := func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", asChangeAddr.String()) }
	member := lab.loseRestartingNeighbor(t, stored, []byte{
		2, 8, 64, 6, 0, 0, 0, 1, 1, 0x80,
		2, 9, 71, 7, 0, 1, 1, 0x80, 0, 0, 60, // LLST: 60 seconds.
	})
	lowEventually(t, func() bool {
		rows := stored()
		return len(rows) == 1 && rows[0].Attributes.StaleLevel == 2
	}, "the long-lived period")

	settings := *group.Settings
	settings.RetentionScopes = nil
	next := &DynamicGroupConfig{GroupName: group.GroupName, Ranges: group.Ranges, MaxPeers: group.MaxPeers, Settings: &settings}
	journal := sdk.NewJournal()
	require.NoError(t, (&reactorAPIAdapter{r: lab.r}).reconcileDynamicGroupsJournaled([]*DynamicGroupConfig{next}, "test", journal))
	journal.Discard()
	require.Empty(t, stored())
	require.True(t, memberPresent(lab.r, member), "the group edit removed the member")
}

// TestInstanceGroupClosesAMemberItNoLongerRetains installs the groups of a network
// instance again, first unchanged and then without `long-lived`.
//
// VALIDATES: the member stays through the first and is removed by the second, as the
// instance's reconcile removes a configured neighbor that changed.
// PREVENTS: a member of a group in a VRF that keeps its retained routes after the
// group stopped permitting them.
// MUTATION: SetDynamicGroupsInInstance without keepsRetention.
func TestInstanceGroupClosesAMemberItNoLongerRetains(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	require.NoError(t, r.ConfigureInstance("blue", 100, "blue", nil, &Config{LocalAS: 65001, RouterID: 0x01020301}))
	group := newTestDynamicGroup("ix", []string{"192.0.2.0/24"}, 10)
	group.Settings.NetworkInstance = "blue"
	group.Settings.RetentionScopes = longLivedScopes(t, "ipv4/unicast")
	r.SetDynamicGroupsInInstance("blue", []*DynamicGroupConfig{group})
	r.mu.Lock()
	_, err := r.createDynamicPeerInInstance("blue", group, netip.MustParseAddr("192.0.2.7"))
	r.mu.Unlock()
	require.NoError(t, err)

	r.SetDynamicGroupsInInstance("blue", []*DynamicGroupConfig{group})
	require.Len(t, r.PeersInInstance("blue"), 1)
	settings := *group.Settings
	settings.RetentionScopes = nil
	r.SetDynamicGroupsInInstance("blue", []*DynamicGroupConfig{{GroupName: "ix", Ranges: group.Ranges, MaxPeers: 10, Settings: &settings}})
	require.Empty(t, r.PeersInInstance("blue"))
}

// TestInstanceGroupClosesAMemberBuiltBeforeTheRetention gives `long-lived` to a group
// of a network instance after its member was built, and then takes it away.
//
// VALIDATES: the member stays when the group gains the setting, and is removed when the
// group loses it.
// PREVENTS: a member whose next OPEN carried the setting, and which keeps its retained
// routes after the group stopped permitting them, because its own settings never had it.
// MUTATION: keepsRetention without the loop over previous.
func TestInstanceGroupClosesAMemberBuiltBeforeTheRetention(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	require.NoError(t, r.ConfigureInstance("blue", 100, "blue", nil, &Config{LocalAS: 65001, RouterID: 0x01020301}))
	group := newTestDynamicGroup("ix", []string{"192.0.2.0/24"}, 10)
	group.Settings.NetworkInstance = "blue"
	r.SetDynamicGroupsInInstance("blue", []*DynamicGroupConfig{group})
	r.mu.Lock()
	_, err := r.createDynamicPeerInInstance("blue", group, netip.MustParseAddr("192.0.2.7"))
	r.mu.Unlock()
	require.NoError(t, err)

	install := func(scopes []retention.Scope) {
		settings := *group.Settings
		settings.RetentionScopes = scopes
		r.SetDynamicGroupsInInstance("blue", []*DynamicGroupConfig{{GroupName: "ix", Ranges: group.Ranges, MaxPeers: 10, Settings: &settings}})
	}
	install(longLivedScopes(t, "ipv4/unicast"))
	require.Len(t, r.PeersInInstance("blue"), 1)
	install(nil)
	require.Empty(t, r.PeersInInstance("blue"))
}

// TestRefusedCommitKeepsTheMembersOfAnInstanceGroup undoes a commit that added
// `long-lived` to a group of a network instance.
//
// VALIDATES: a member built before the commit stays through the undo, and one built from
// the refused group is closed.
// PREVENTS: a refused commit that resets every session of the group.
// MUTATION: the undo in reconcileInstanceWithJournal with SetDynamicGroupsInInstance.
func TestRefusedCommitKeepsTheMembersOfAnInstanceGroup(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	require.NoError(t, r.ConfigureInstance("blue", 100, "blue", nil, &Config{LocalAS: 65001, RouterID: 0x01020301}))
	group := newTestDynamicGroup("ix", []string{"192.0.2.0/24"}, 10)
	group.Settings.NetworkInstance = "blue"
	r.SetDynamicGroupsInInstance("blue", []*DynamicGroupConfig{group})
	member := func(from *DynamicGroupConfig, address string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		_, err := r.createDynamicPeerInInstance("blue", from, netip.MustParseAddr(address))
		require.NoError(t, err)
	}
	member(group, "192.0.2.7")

	settings := *group.Settings
	settings.RetentionScopes = longLivedScopes(t, "ipv4/unicast")
	refused := &DynamicGroupConfig{GroupName: "ix", Ranges: group.Ranges, MaxPeers: 10, Settings: &settings}
	r.SetInstanceTreeReloadFunc(func(string, map[string]any, map[string]any) ([]*PeerSettings, Globals, UpdateDelay, []*DynamicGroupConfig, error) {
		return nil, Globals{LocalAS: 65001, RouterID: 0x01020301}, UpdateDelay{}, []*DynamicGroupConfig{refused}, nil
	})
	j := &internalJournal{}
	require.NoError(t, r.reconcileInstanceWithJournal("blue", 100, "blue", nil, map[string]any{}, false, j))
	member(refused, "192.0.2.8")
	require.Len(t, r.PeersInInstance("blue"), 2)

	require.Empty(t, j.Rollback())
	left := r.PeersInInstance("blue")
	require.Len(t, left, 1)
	require.Equal(t, netip.MustParseAddr("192.0.2.7"), left[0].Settings().Address)
}

// instanceRIB is a RIB fixture that records the network instance of each command, in
// front of its words. refuse, when set, is its answer to the purge.
type instanceRIB struct {
	mu     sync.Mutex
	lines  []string
	refuse error
}

func (rib *instanceRIB) seen() []string {
	rib.mu.Lock()
	defer rib.mu.Unlock()
	return slices.Clone(rib.lines)
}

// instanceRIBLab runs rib beside a plugin that retains paths, and answers the reactor
// and a peer of the network instance red that permits a long-lived retention.
func instanceRIBLab(t *testing.T, rib *instanceRIB, steps *retentionSteps) (*Reactor, *Peer) {
	t.Helper()
	const name = "instance-purge-rib"
	registerRetainer(t, steps)
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "red", TableID: 101}}
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name: name, Description: "RIB fixture that records the instance of a command",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, command string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
				rib.mu.Lock()
				defer rib.mu.Unlock()
				rib.lines = append(rib.lines, instance.Name+": "+command+" "+strings.Join(args, " "))
				if command == ribevents.QueryRetainedCommand {
					return rpc.StatusDone, map[string]any{"stale-routes": 1}, nil
				}
				if rib.refuse != nil {
					return rpc.StatusError, nil, rib.refuse
				}
				return rpc.StatusDone, map[string]any{"purged": 1}, nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				Commands: []sdk.CommandDecl{
					{Name: ribevents.QueryRetainedCommand, Instance: true},
					{Name: retainedPurgeCommand, Instance: true},
				},
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	require.NoError(t, r.ConfigureInstance("red", 101, "red", nil, &Config{LocalAS: 65001, RouterID: 0x01020301}))
	srv := policyFinalPluginServer(t, r, announceRetainer, name)
	proc := srv.ProcessManager().Get(name)
	require.NotNil(t, proc)
	require.NotNil(t, proc.Bridge())
	lowEventually(t, proc.Bridge().HasExecuteCommand, "the commands of the RIB fixture")

	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	settings.NetworkInstance = "red"
	settings.RetentionScopes = longLivedScopes(t, "ipv4/unicast", "ipv6/unicast")
	peer := NewPeer(settings)
	peer.reactor = r
	r.mu.Lock()
	r.putPeerInInstanceLocked("red", settings.PeerKey(), peer)
	r.mu.Unlock()
	return r, peer
}

// TestLongLivedRemovalInANetworkInstance takes one family off `long-lived` for a peer
// of a network instance.
//
// VALIDATES: the plugin that retains the paths is told the setting and that family,
// before bgp-rib purges it in the peer's own instance, from the long-lived level up.
// No command reaches the default instance.
// PREVENTS: the purge of the default instance's peer at the same address, while the
// peer of the VRF keeps its routes.
// MUTATION: purgeStaleLine without Instance.
func TestLongLivedRemovalInANetworkInstance(t *testing.T) {
	rib, steps := &instanceRIB{}, &retentionSteps{}
	r, peer := instanceRIBLab(t, rib, steps)
	require.NoError(t, commitPeerSettings(t, r, peer, func(next *PeerSettings) {
		next.RetentionScopes = longLivedScopes(t, "ipv6/unicast")
	}))
	require.Equal(t, []string{"red: request bgp rib purge-retained 192.0.2.1 ipv4/unicast 2"}, rib.seen())
	require.Equal(t, []string{"announced", "settled"}, steps.steps())
	require.Equal(t, "session capability graceful-restart long-lived", steps.ended.Setting())
	require.Equal(t, []family.Family{family.IPv4Unicast}, steps.ended.Families())
}

// TestRetentionCommandsNameTheNetworkInstance purges every retained path of a peer of
// a network instance, then asks what is retained of it.
//
// VALIDATES: both commands run in the instance of the peer, and the commands Ze
// tells the operator name it.
// PREVENTS: an import policy change, or another AS at the address, that purges the
// default instance's peer, and an idle member of a VRF removed because the default
// instance retains nothing for its address.
// MUTATION: purgeStaleLine or retainsPaths without Instance.
func TestRetentionCommandsNameTheNetworkInstance(t *testing.T) {
	rib := &instanceRIB{}
	r, peer := instanceRIBLab(t, rib, &retentionSteps{})
	require.NoError(t, r.purgeRetained(peer))
	retained, err := r.retainsPaths(peer)
	require.NoError(t, err)
	require.True(t, retained)
	require.Equal(t, []string{
		"red: request bgp rib purge-retained 192.0.2.1",
		"red: " + ribevents.QueryRetainedCommand + " 192.0.2.1",
	}, rib.seen())
	require.Equal(t, "ze network instance red request bgp rib purge-stale 192.0.2.1", wholePurge(peer).fix())
	require.Equal(t, "ze network instance red show rib bgp | received | limit peer 192.0.2.1 | status", retainedShowFix("red", "192.0.2.1"))
}

// TestLongLivedRemovalRefusalNamesTheSetting has the retaining plugin and bgp-rib
// refuse, on a commit that removes `long-lived`.
//
// VALIDATES: the commit is refused and rolled back. The text names the peer, the
// setting, the families and the purge to run again, and holds one fix.
// PREVENTS: a refusal that blames the import policy, and a commit answered as applied
// while the routes can still be advertised.
// MUTATION: withdrawnRetentionRefusal replaced by retainedPurgeRefusal.
func TestLongLivedRemovalRefusalNamesTheSetting(t *testing.T) {
	rib := &instanceRIB{refuse: errors.New("a destination refused the withdrawal")}
	r, peer := instanceRIBLab(t, rib, &retentionSteps{settle: errors.New("a store kept its rows")})
	before := peer.settingsSnapshot().RetentionScopes
	err := commitPeerSettings(t, r, peer, func(next *PeerSettings) { next.RetentionScopes = nil })
	require.Error(t, err)
	text := err.Error()
	require.Contains(t, text, "peer 192.0.2.1: `session capability graceful-restart long-lived` no longer lists ipv4/unicast, ipv6/unicast")
	require.Contains(t, text, "a store kept its rows")
	require.Contains(t, text, "a destination refused the withdrawal")
	require.Contains(t, text, "then run ze network instance red request bgp rib purge-stale 192.0.2.1 ipv4/unicast 2 && "+
		"ze network instance red request bgp rib purge-stale 192.0.2.1 ipv6/unicast 2")
	require.Equal(t, 1, strings.Count(text, "fix: "), text)
	require.Equal(t, before, peer.settingsSnapshot().RetentionScopes, "the refused commit kept its settings")
}
