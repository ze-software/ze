// Design: docs/architecture/config/apply-ordering.md -- a consumer of what a started protocol creates
// Related: reload_tx.go -- splitActivateOnly
// Related: routing_activate_test.go -- TestReloadActivatesAutoLoadedRoutingProtocolThatDecomposes

package server

import (
	"context"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	consumeRoot     = "activate-consume"
	consumeProtocol = "test-consume-protocol"
	consumeTracker  = "test-consume-tracker"
)

// newPeerConsumerServer answers a booted server on which adding consumeRoot
// starts two plugins: a routing protocol that owns the root and creates the
// neighbor "edge" when it activates, and a tracker that owns the operation
// track-edge, which consumes that neighbor and targets target. The returned
// function answers what both plugins ran, in order.
func newPeerConsumerServer(t *testing.T, target transaction.ResourceRef) (*Server, func() []string) {
	t.Helper()
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	savedOperations := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(savedOperations) })

	const (
		produce = transaction.ConfigOperationType("add-neighbor")
		consume = transaction.ConfigOperationType("track-neighbor")
	)
	edge := transaction.ResourceRef{Kind: transaction.ResourcePeer, Peer: "edge"}

	var mu sync.Mutex
	var events []string
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	require.NoError(t, transaction.RegisterOperationDecomposer(consumeRoot, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		return []transaction.ConfigOperation{
			{
				ID: "track-edge", Root: req.Root, Owner: consumeTracker, Type: consume, Verb: transaction.VerbCreate,
				Target:   target,
				Consumes: []transaction.ResourceRef{edge},
			},
			{
				ID: "add-neighbor-edge", Root: req.Root, Owner: consumeProtocol, Type: produce, Verb: transaction.VerbCreate,
				Target: edge, Produces: []transaction.ResourceRef{edge},
			},
		}, nil
	}))

	// run answers every operation callback the same way for both plugins.
	run := func(name string, operation sdk.ConfigOperationType, distanceKey string) func(net.Conn) int {
		return func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			if distanceKey != "" {
				p.OnRoutingActivate(func(context.Context) error {
					record("activate:" + name)
					return nil
				})
			}
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
				record("apply:" + name)
				return nil
			})
			p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
			p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
				record("operation:" + input.Operation.ID)
				return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
			})
			p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig:        []string{consumeRoot},
				RoutingDistanceKey: distanceKey,
				ConfigOperations:   []sdk.ConfigOperationDecl{{Root: consumeRoot, Operations: []sdk.ConfigOperationType{operation}}},
			}); err != nil {
				return 1
			}
			return 0
		}
	}
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name: consumeProtocol, Description: "routing protocol the reload starts", ConfigRoots: []string{consumeRoot},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		RunEngine:       run(consumeProtocol, produce, "ospf"),
	}))
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name: consumeTracker, Description: "plugin that tracks a neighbor", ConfigRoots: []string{consumeRoot},
		RunEngine: run(consumeTracker, consume, ""),
	}))

	s, spawner := newBootTestServer(t, &ServerConfig{}, map[string]any{})
	s.SetClock(newRoutingFakeClock())
	require.NoError(t, startBootTestServer(t, s, spawner))
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(events)
	}
}

// peerConsumerTree is the candidate that adds consumeRoot with its neighbor.
func peerConsumerTree() map[string]any {
	return map[string]any{
		consumeRoot: map[string]any{"neighbor": map[string]any{"edge": map[string]any{}}},
	}
}

// TestReloadRunsAPeerConsumerAfterTheStartedProtocol drives a live reload that
// adds one config root. A routing protocol owns the root and creates a neighbor
// when it activates, and a second plugin owns an operation that consumes that
// neighbor, the shape of a plugin that tracks a BGP peer of a `bgp { }` block
// the same commit adds.
//
// VALIDATES: the consuming operation is applied after the protocol activated.
// PREVENTS: the consumer running against a peer that does not exist yet, with
// nothing logged, because the operation that produced the peer was dropped.
func TestReloadRunsAPeerConsumerAfterTheStartedProtocol(t *testing.T) {
	s, events := newPeerConsumerServer(t, transaction.ResourceRef{Kind: "test-record", Name: "edge"})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx, finish := s.DeferReloadAcceptance(ctx)
	require.NoError(t, s.ReloadConfig(ctx, peerConsumerTree()))
	require.NoError(t, finish(true))

	require.Equal(t, []string{"activate:" + consumeProtocol, "operation:track-edge"}, events())
}

// TestReloadRefusesAPeerConsumerThatCannotWaitForTheStartedProtocol drives the
// same reload with a consumer that adds an address. Addressing is applied before
// any routing protocol activates, so this consumer cannot run after the neighbor
// it needs.
//
// VALIDATES: the reload is refused and names both ends of the order it cannot
// give, with no operation applied and the protocol not activated.
// PREVENTS: the consumer applied against a neighbor that does not exist yet, in
// a reload that reports success.
func TestReloadRefusesAPeerConsumerThatCannotWaitForTheStartedProtocol(t *testing.T) {
	s, events := newPeerConsumerServer(t, transaction.ResourceRef{Kind: transaction.ResourceAddress, Address: "192.0.2.1/24"})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := s.ReloadConfig(ctx, peerConsumerTree())
	require.ErrorContains(t, err, "routing priority conflicts with dependency section-apply-"+consumeProtocol+" -> track-edge")
	ran := events()
	require.NotContains(t, ran, "operation:track-edge")
	require.NotContains(t, ran, "activate:"+consumeProtocol)
}
