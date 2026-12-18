// Design: docs/architecture/config/apply-ordering.md -- a consumer of what a started protocol creates
// Related: reload_tx.go -- splitActivateOnly
// Related: routing_activate_test.go -- TestReloadActivatesAutoLoadedRoutingProtocolThatDecomposes

package server

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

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
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	savedOperations := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(savedOperations) })

	const (
		root     = "activate-consume"
		protocol = "test-consume-protocol"
		tracker  = "test-consume-tracker"
		produce  = transaction.ConfigOperationType("add-neighbor")
		consume  = transaction.ConfigOperationType("track-neighbor")
	)
	edge := transaction.ResourceRef{Kind: transaction.ResourcePeer, Peer: "edge"}

	var mu sync.Mutex
	var events []string
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	require.NoError(t, transaction.RegisterOperationDecomposer(root, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		return []transaction.ConfigOperation{
			{
				ID: "track-edge", Root: req.Root, Owner: tracker, Type: consume, Verb: transaction.VerbCreate,
				Target:   transaction.ResourceRef{Kind: "test-record", Name: "edge"},
				Consumes: []transaction.ResourceRef{edge},
			},
			{
				ID: "add-neighbor-edge", Root: req.Root, Owner: protocol, Type: produce, Verb: transaction.VerbCreate,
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
				WantsConfig:        []string{root},
				RoutingDistanceKey: distanceKey,
				ConfigOperations:   []sdk.ConfigOperationDecl{{Root: root, Operations: []sdk.ConfigOperationType{operation}}},
			}); err != nil {
				return 1
			}
			return 0
		}
	}
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name: protocol, Description: "routing protocol the reload starts", ConfigRoots: []string{root},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		RunEngine:       run(protocol, produce, "ospf"),
	}))
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name: tracker, Description: "plugin that tracks a neighbor", ConfigRoots: []string{root},
		RunEngine: run(tracker, consume, ""),
	}))

	s, spawner := newBootTestServer(t, &ServerConfig{}, map[string]any{})
	s.SetClock(newRoutingFakeClock())
	require.NoError(t, startBootTestServer(t, s, spawner))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx, finish := s.DeferReloadAcceptance(ctx)
	require.NoError(t, s.ReloadConfig(ctx, map[string]any{
		root: map[string]any{"neighbor": map[string]any{"edge": map[string]any{}}},
	}))
	require.NoError(t, finish(true))

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"activate:" + protocol, "operation:track-edge"}, events)
}
