// Design: docs/architecture/api/architecture.md -- gRPC config session delta merge and Aborted conflict tests
// Related: server.go -- zeConfigServiceImpl.CommitSession, sessionStatusError

package grpc

import (
	"context"
	"errors"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	grpcRouterIDPath = "bgp router-id"
	grpcPeerDescPath = "bgp peer peer1 description"
)

type grpcDeltaStore struct {
	mu        sync.Mutex
	committed map[string]string
}

func newGRPCDeltaStore(initial map[string]string) *grpcDeltaStore {
	return &grpcDeltaStore{committed: maps.Clone(initial)}
}

func (s *grpcDeltaStore) snapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.committed)
}

func (s *grpcDeltaStore) newEditor() *grpcDeltaEditor {
	base := s.snapshot()
	return &grpcDeltaEditor{
		store:   s,
		base:    base,
		working: maps.Clone(base),
		delta:   make(map[string]string),
	}
}

type grpcDeltaEditor struct {
	store   *grpcDeltaStore
	base    map[string]string
	working map[string]string
	delta   map[string]string
}

func (e *grpcDeltaEditor) EnableDeltaTracking() {}

func (e *grpcDeltaEditor) SetValue(path []string, key, value string) error {
	fullPath := strings.Join(append(slices.Clone(path), key), " ")
	e.working[fullPath] = value
	e.delta[fullPath] = value
	return nil
}

func (e *grpcDeltaEditor) DeleteByPath(fullPath []string) error {
	key := strings.Join(fullPath, " ")
	delete(e.working, key)
	e.delta[key] = ""
	return nil
}

func (e *grpcDeltaEditor) Diff() string {
	return serializeGRPCMap(e.working)
}

func (e *grpcDeltaEditor) OriginalContent() string {
	return serializeGRPCMap(e.base)
}

func (e *grpcDeltaEditor) WorkingContent() string {
	return serializeGRPCMap(e.working)
}

func (e *grpcDeltaEditor) prepareCommit(validate func(previous, candidate string) error) (map[string]string, string, error) {
	latest := e.store.snapshot()
	keys := make([]string, 0, len(e.delta))
	for k := range e.delta {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var conflicts []contract.Conflict
	for _, k := range keys {
		baseVal, baseHad := e.base[k]
		curVal, curHad := latest[k]
		if baseHad != curHad || baseVal != curVal {
			conflicts = append(conflicts, contract.Conflict{
				Path:          k,
				Type:          contract.ConflictStale,
				PreviousValue: baseVal,
				OtherValue:    curVal,
				MyValue:       e.delta[k],
			})
		}
	}
	if len(conflicts) > 0 {
		return nil, "", &contract.ConflictError{Conflicts: conflicts}
	}

	merged := maps.Clone(latest)
	maps.Copy(merged, e.delta)
	latestContent := serializeGRPCMap(latest)
	mergedContent := serializeGRPCMap(merged)
	if validate != nil {
		if err := validate(latestContent, mergedContent); err != nil {
			return nil, "", err
		}
	}
	return merged, mergedContent, nil
}

func (e *grpcDeltaEditor) CommitDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) ([]string, error) {
	merged, _, err := e.prepareCommit(validate)
	if err != nil {
		return nil, err
	}
	e.store.mu.Lock()
	e.store.committed = maps.Clone(merged)
	e.store.mu.Unlock()
	e.base = maps.Clone(merged)
	e.working = maps.Clone(merged)
	e.delta = make(map[string]string)
	return nil, nil
}

func (e *grpcDeltaEditor) VerifyDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	_, candidate, err = e.prepareCommit(validate)
	if err != nil {
		return "", "", err
	}
	return serializeGRPCMap(e.store.snapshot()), candidate, nil
}

func (e *grpcDeltaEditor) StageDeltaCandidate(
	_ time.Time,
	_ sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (string, string, []string, error) {
	merged, mergedContent, err := e.prepareCommit(validate)
	if err != nil {
		return "", "", nil, err
	}
	e.store.mu.Lock()
	e.store.committed = maps.Clone(merged)
	e.store.mu.Unlock()
	return mergedContent, "v-grpc", nil, nil
}

func (e *grpcDeltaEditor) ClearCandidate() error             { return nil }
func (e *grpcDeltaEditor) MarkCommittedContent(string) error { return nil }
func (e *grpcDeltaEditor) Discard() error {
	e.working = maps.Clone(e.base)
	e.delta = make(map[string]string)
	return nil
}

func serializeGRPCMap(values map[string]string) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(" = ")
		b.WriteString(values[k])
		b.WriteByte('\n')
	}
	return b.String()
}

func startGRPCDeltaClient(t *testing.T, store *grpcDeltaStore) (zepb.ZeConfigServiceClient, *api.ConfigSessionManager) {
	t.Helper()
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return store.newEditor(), nil
	})
	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication(fixtureToken, nil, nil),
	}, testEngine(), sessions)
	require.NoError(t, err)

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	serveBackground(srv.srv, ln)
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })

	return zepb.NewZeConfigServiceClient(conn), sessions
}

// TestGRPCConfigSessionCommitConflictAndMerge verifies gRPC CommitSession
// auto-merges disjoint edits, maps stale conflicts to codes.Aborted with a
// 3-part operator error (even when Force is true) while keeping the session
// open, and maps merged-candidate validation failures to codes.InvalidArgument.
//
// VALIDATES: AC-1, AC-3, AC-8, AC-14 -- gRPC delta auto-merge, codes.Aborted
// conflict mapping, Force refusal, and codes.InvalidArgument validation errors.
// PREVENTS: gRPC config commits silently overwriting concurrent edits, mapping
// stale conflicts to InvalidArgument, or allowing Force to bypass conflicts.
func TestGRPCConfigSessionCommitConflictAndMerge(t *testing.T) {
	authCtx := func(t *testing.T) context.Context {
		t.Helper()
		return metadata.NewOutgoingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+fixtureToken))
	}

	t.Run("disjoint gRPC CommitSession calls auto-merge", func(t *testing.T) {
		store := newGRPCDeltaStore(map[string]string{
			grpcRouterIDPath: "10.0.0.1",
			grpcPeerDescPath: "old",
		})
		cfg, _ := startGRPCDeltaClient(t, store)
		ctx := authCtx(t)

		sessA, err := cfg.EnterSession(ctx, &zepb.Empty{})
		require.NoError(t, err)
		sessB, err := cfg.EnterSession(ctx, &zepb.Empty{})
		require.NoError(t, err)

		_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{
			SessionId: sessA.GetSessionId(),
			Path:      []string{"bgp", "router-id"},
			Value:     "10.0.0.2",
		})
		require.NoError(t, err)
		_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{
			SessionId: sessB.GetSessionId(),
			Path:      []string{"bgp", "peer", "peer1", "description"},
			Value:     "transit",
		})
		require.NoError(t, err)

		_, err = cfg.CommitSession(ctx, &zepb.CommitRequest{SessionId: sessA.GetSessionId()})
		require.NoError(t, err)
		_, err = cfg.CommitSession(ctx, &zepb.CommitRequest{SessionId: sessB.GetSessionId()})
		require.NoError(t, err)

		got := store.snapshot()
		assert.Equal(t, "10.0.0.2", got[grpcRouterIDPath])
		assert.Equal(t, "transit", got[grpcPeerDescPath])
	})

	t.Run("overlapping gRPC CommitSession returns Aborted and ignores Force", func(t *testing.T) {
		store := newGRPCDeltaStore(map[string]string{
			grpcPeerDescPath: "old",
		})
		cfg, _ := startGRPCDeltaClient(t, store)
		ctx := authCtx(t)

		sessA, err := cfg.EnterSession(ctx, &zepb.Empty{})
		require.NoError(t, err)
		sessB, err := cfg.EnterSession(ctx, &zepb.Empty{})
		require.NoError(t, err)

		_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{
			SessionId: sessA.GetSessionId(),
			Path:      []string{"bgp", "peer", "peer1", "description"},
			Value:     "from-a",
		})
		require.NoError(t, err)
		_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{
			SessionId: sessB.GetSessionId(),
			Path:      []string{"bgp", "peer", "peer1", "description"},
			Value:     "from-b",
		})
		require.NoError(t, err)

		_, err = cfg.CommitSession(ctx, &zepb.CommitRequest{SessionId: sessA.GetSessionId()})
		require.NoError(t, err)

		for _, force := range []bool{false, true} {
			_, commitErr := cfg.CommitSession(ctx, &zepb.CommitRequest{
				SessionId: sessB.GetSessionId(),
				Force:     force,
			})
			require.Error(t, commitErr, "Force=%v must still refuse stale conflict", force)
			assert.Equal(t, codes.Aborted, status.Code(commitErr))

			msg := status.Convert(commitErr).Message()
			refusal, incomplete := opererr.FromRendered(msg)
			require.NoError(t, incomplete, "gRPC Aborted conflict message must be a 3-part opererr: %q", msg)
			assert.Contains(t, refusal.Problem(), grpcPeerDescPath)
			assert.Contains(t, refusal.Fix(), "DiscardSession")
			assert.Contains(t, refusal.Fix(), "GetRunningConfig")
			assert.Contains(t, refusal.Fix(), "EnterSession")

			assert.Equal(t, "from-a", store.snapshot()[grpcPeerDescPath])
			_, diffErr := cfg.DiffSession(ctx, &zepb.SessionRequest{SessionId: sessB.GetSessionId()})
			require.NoError(t, diffErr, "session B must remain open after Aborted conflict")
		}

		_, discardErr := cfg.DiscardSession(ctx, &zepb.SessionRequest{SessionId: sessB.GetSessionId()})
		require.NoError(t, discardErr)
	})

	t.Run("validation failure on merged candidate returns InvalidArgument", func(t *testing.T) {
		store := newGRPCDeltaStore(map[string]string{
			grpcRouterIDPath: "10.0.0.1",
			grpcPeerDescPath: "old",
		})
		cfg, sessions := startGRPCDeltaClient(t, store)
		sessions.SetValidationHook(func(_, candidate string) error {
			if strings.Contains(candidate, "10.0.0.2") && strings.Contains(candidate, "invalid-merged") {
				return errors.New("merged config failed validation")
			}
			return nil
		})
		ctx := authCtx(t)

		sessA, err := cfg.EnterSession(ctx, &zepb.Empty{})
		require.NoError(t, err)
		sessB, err := cfg.EnterSession(ctx, &zepb.Empty{})
		require.NoError(t, err)

		_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{
			SessionId: sessA.GetSessionId(),
			Path:      []string{"bgp", "router-id"},
			Value:     "10.0.0.2",
		})
		require.NoError(t, err)
		_, err = cfg.CommitSession(ctx, &zepb.CommitRequest{SessionId: sessA.GetSessionId()})
		require.NoError(t, err)

		_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{
			SessionId: sessB.GetSessionId(),
			Path:      []string{"bgp", "peer", "peer1", "description"},
			Value:     "invalid-merged",
		})
		require.NoError(t, err)
		_, commitErr := cfg.CommitSession(ctx, &zepb.CommitRequest{SessionId: sessB.GetSessionId()})
		require.Error(t, commitErr)
		assert.Equal(t, codes.InvalidArgument, status.Code(commitErr))
		assert.Contains(t, commitErr.Error(), "commit validation")
		assert.Equal(t, "old", store.snapshot()[grpcPeerDescPath])
	})
}
