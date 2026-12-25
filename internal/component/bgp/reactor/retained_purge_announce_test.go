// Design: docs/architecture/behavior/peer-lifecycle.md -- the purge of a peer's retained paths
// Related: source_policy_reload.go -- runRetainedPurge, announceRetentionEnded
// Related: retained_purge_refusal_test.go -- the refusals of bgp-rib itself
// Related: llgr_down_writer_test.go -- llgrDownLiveRouter, the LLGR cycle of the last test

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

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	announceRetainer = "retained-purge-retainer"
	announceRIB      = "retained-purge-rib"
)

// retentionSteps is what a purge did, in order, and what the plugins answer.
type retentionSteps struct {
	mu      sync.Mutex
	seen    []string
	ended   retention.Ended
	apply   error // the answer of the retainer's event handler
	settle  error // the answer of its first settlement; the next ones succeed
	settled bool
	refuse  error // the answer of the RIB fixture to the purge
}

func (s *retentionSteps) steps() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

func (s *retentionSteps) event(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	envelope, matched := retention.AcceptsEnded(text)
	if !matched {
		return errors.New("the retainer received another event: " + text)
	}
	ended, err := retention.DecodeEnded(envelope)
	if err != nil {
		return err
	}
	s.ended = ended
	s.seen = append(s.seen, "announced")
	return s.apply
}

func (s *retentionSteps) settlement(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, "settled")
	if s.settled {
		return nil
	}
	s.settled = true
	return s.settle
}

func (s *retentionSteps) purge() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, "purged")
	return s.refuse
}

// registerRetainer registers announceRetainer, a plugin that retains paths and
// answers the end of a retention from steps. The test's end restores the registry.
func registerRetainer(t *testing.T, steps *retentionSteps) {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	receives := []rpc.MessageReceiveDecl{{Message: retention.Namespace + ":" + retention.EndedEventType}}
	require.NoError(t, registry.Register(registry.Registration{
		Name: announceRetainer, Description: "plugin fixture that retains paths", Receives: receives,
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(announceRetainer, conn)
			p.SetEnvelope(true)
			p.OnEvent(steps.event)
			p.OnEventSettlement(steps.settlement)
			if err := p.Run(context.Background(), &sdk.Registration{Receives: receives}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
}

// announceLab runs a plugin that retains paths beside one that holds the purge
// command, and answers the reactor and a peer that is not Established.
func announceLab(t *testing.T, steps *retentionSteps) (*Reactor, *Peer) {
	t.Helper()
	registerRetainer(t, steps)
	require.NoError(t, registry.Register(registry.Registration{
		Name: announceRIB, Description: "RIB fixture that purges",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(announceRIB, conn)
			p.OnExecuteCommand(func(string, string, []string, string, []sdk.PipeOperation) (string, any, error) {
				if err := steps.purge(); err != nil {
					return rpc.StatusError, nil, err
				}
				return rpc.StatusDone, map[string]any{"purged": 1}, nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				Commands: []sdk.CommandDecl{{Name: retainedPurgeCommand}},
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	srv := policyFinalPluginServer(t, r, announceRetainer, announceRIB)
	proc := srv.ProcessManager().Get(keytest.Default(announceRIB))
	require.NotNil(t, proc)
	require.NotNil(t, proc.Bridge())
	lowEventually(t, proc.Bridge().HasExecuteCommand, "purge-stale callback published")
	return r, NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301))
}

// TestRetainedPurgeAnnouncesTheEndFirst purges a peer's retained paths beside a
// plugin that retains them too.
//
// VALIDATES: the plugin is told the original peer owner and the address, and its
// deferred work is done, before bgp-rib purges.
// PREVENTS: bgp-gr acting later on a cycle bgp-rib no longer has, and the rows of
// the departed peer kept by the plugins bgp-gr tells.
func TestRetainedPurgeAnnouncesTheEndFirst(t *testing.T) {
	steps := &retentionSteps{}
	r, peer := announceLab(t, steps)
	require.NoError(t, r.purgeRetained(peer))
	require.Equal(t, []string{"announced", "settled", "purged"}, steps.steps())
	require.Equal(t, peer.sourceOwner, steps.ended.Owner())
	require.Equal(t, "192.0.2.1", steps.ended.Address().String())
}

// TestImportRemovalAnnouncesTheEndBeforeThePurge commits the removal of the last
// import policy that accepts the routes of a peer with no session.
//
// VALIDATES: spec-irr-policy-per-session AC-57, its second trigger: the plugins
// that retain the peer's paths applied the end before bgp-rib purged, and the
// published policy rejects the peer's routes.
// PREVENTS: a commit that purges bgp-rib alone and leaves the cycle and the copies
// of the other plugins.
// MUTATION: swapImportFalling calls purgeStalePaths in place of purgeRetained.
func TestImportRemovalAnnouncesTheEndBeforeThePurge(t *testing.T) {
	steps := &retentionSteps{}
	r, peer := announceLab(t, steps)
	accept, err := filterapi.NewPolicy(nil, routepolicy.FinalAccept)
	require.NoError(t, err)
	peer.settings.ImportPolicy = accept
	peer.reactor = r
	key := peer.settings.PeerKey()
	r.mu.Lock()
	r.peers[key] = peer
	r.mu.Unlock()
	require.NotEqual(t, PeerStateEstablished, peer.State())

	next := peer.settingsSnapshot()
	next.ImportPolicy = filterapi.Policy{}
	copyImport := func(dst, src *PeerSettings) { dst.ImportPolicy = src.ImportPolicy }
	journal := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: "tx-import-removed", deadline: time.Now().Add(30 * time.Second)}
	require.NoError(t, (&reactorAPIAdapter{r: r}).swapPeerSettingsJournaled([]peerSettingsSwap{{
		key: key, next: next, apply: copyImport}}, journal))
	journal.Discard()

	require.Equal(t, []string{"announced", "settled", "purged"}, steps.steps())
	require.Equal(t, peer.sourceOwner, steps.ended.Owner())
	require.False(t, peer.ImportPolicy().CanAccept(true), "the commit left an accepting import policy")
}

// TestRetainedPurgeRunsAfterARefusedEnd has the retaining plugin refuse.
//
// VALIDATES: bgp-rib purges all the same, and the purge still fails with the
// plugin's refusal, whose one fix is the last line. The next purge succeeds. When
// bgp-rib refuses too, the text carries both refusals and the purge to run again.
// PREVENTS: stale paths that no timer removes any more, a purge answered as done
// while a plugin still holds the paths, and a refusal that tells the operator a
// command that cannot help.
func TestRetainedPurgeRunsAfterARefusedEnd(t *testing.T) {
	const (
		ribIsClean = "bgp-rib holds none of those paths any more"
		purgeAgain = "then run ze request bgp rib purge-stale 192.0.2.1"
	)
	t.Run("settlement", func(t *testing.T) {
		steps := &retentionSteps{settle: errors.New("a store kept its rows")}
		r, peer := announceLab(t, steps)
		err := r.purgeRetained(peer)
		require.Error(t, err)
		require.True(t, strings.HasSuffix(err.Error(), "\nfix: ze request quiesce"), err.Error())
		require.Equal(t, 1, strings.Count(err.Error(), "fix: "), err.Error())
		require.Contains(t, err.Error(), "a store kept its rows")
		require.Contains(t, err.Error(), ribIsClean)
		require.Contains(t, err.Error(), "those of the peers its refusal names, or of 192.0.2.1 when it names none")
		require.NotContains(t, err.Error(), purgeAgain)
		require.Equal(t, []string{"announced", "settled", "purged"}, steps.steps())
		require.NoError(t, r.purgeRetained(peer))
	})
	t.Run("application", func(t *testing.T) {
		steps := &retentionSteps{apply: errors.New("the event was not applied")}
		r, peer := announceLab(t, steps)
		err := r.purgeRetained(peer)
		require.Error(t, err)
		require.True(t, strings.HasSuffix(err.Error(), "\nfix: ze request plugin restart "+announceRetainer), err.Error())
		require.Equal(t, 1, strings.Count(err.Error(), "fix: "), err.Error())
		require.Equal(t, []string{"announced", "purged"}, steps.steps())
	})
	t.Run("settlement and purge", func(t *testing.T) {
		steps := &retentionSteps{settle: errors.New("a store kept its rows"), refuse: errors.New("a destination refused the withdrawal")}
		r, peer := announceLab(t, steps)
		err := r.purgeRetained(peer)
		require.Error(t, err)
		require.Contains(t, err.Error(), "a store kept its rows")
		require.Contains(t, err.Error(), "a destination refused the withdrawal")
		require.Contains(t, err.Error(), purgeAgain)
		require.NotContains(t, err.Error(), ribIsClean)
		require.Equal(t, 1, strings.Count(err.Error(), "fix: "), err.Error())
		require.True(t, strings.HasSuffix(err.Error(), "\nfix: ze request quiesce"), err.Error())
	})
}

// TestRetainedPurgeNeedsAnAnnouncement purges for a peer the event cannot name.
//
// VALIDATES: no plugin was told, so no cycle lost its timers, and bgp-rib keeps
// the paths those timers end.
// PREVENTS: a purge under a cycle that goes on, whose later commands bgp-rib
// refuses.
func TestRetainedPurgeNeedsAnAnnouncement(t *testing.T) {
	steps := &retentionSteps{}
	r, peer := announceLab(t, steps)
	peer.sourceOwner = 0
	require.ErrorContains(t, r.purgeRetained(peer), "the end of the retention was not announced")
	require.Empty(t, steps.steps())
}

// TestRetainedPurgeAfterARefusedEndLeavesNoLLGRPath ends the retention of a peer
// in its LLGR period, through the real bgp-gr and bgp-rib, beside a plugin whose
// settlement refuses.
//
// VALIDATES: RFC 9494 Section 4.2: "The interval for which they are retained is
// limited by the sum of the Restart Time in the received Graceful Restart
// Capability and the Long-Lived Stale Time in the received Long-Lived Graceful
// Restart Capability." bgp-gr dropped the cycle and its Long-Lived Stale Time
// timer, and bgp-rib holds no stale path all the same.
// PREVENTS: LLGR-stale paths kept and advertised without a limit.
func TestRetainedPurgeAfterARefusedEndLeavesNoLLGRPath(t *testing.T) {
	steps := &retentionSteps{settle: errors.New("a store kept its rows")}
	registerRetainer(t, steps)
	peers, srv := llgrDownLiveRouter(t, 0, announceRetainer)
	source := peers[0]
	t.Cleanup(func() {
		// Stop GR timers before the SDK and sockets are released.
		for _, peer := range peers {
			peer.peer.reactor.notifyPeerClosed(peer.peer, closeWithReason(rpc.ReasonPeerRemoved))
		}
	})
	source.send(t, message.PackTo(&message.Update{
		PathAttributes: []byte{
			0x40, 1, 1, 0, // ORIGIN: IGP.
			0x40, 2, 0, // AS_PATH: empty iBGP path.
			0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP: source.
			0x40, 5, 4, 0, 0, 0, 100, // LOCAL_PREF.
		},
		NLRI: []byte{24, 10, 0, 3},
	}, nil))
	stored := func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", source.peer.addrString) }
	lowEventually(t, func() bool { return len(stored()) == 1 }, "the received route")
	require.NoError(t, source.remote.Close())
	lowEventually(t, func() bool {
		rows := stored()
		return len(rows) == 1 && rows[0].Attributes.StaleLevel == 2
	}, "the LLGR period of the route")

	err := source.peer.reactor.purgeRetained(source.peer)
	require.Error(t, err)
	require.Contains(t, err.Error(), "a store kept its rows")
	require.Equal(t, []string{"announced", "settled"}, steps.steps())
	require.Empty(t, stored(), "no timer is left to remove it")
}
