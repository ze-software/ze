// Design: docs/architecture/api/architecture.md -- Management commit lockout guard gRPC tests
// Related: server.go -- zeConfigServiceImpl.CommitSession

package grpc

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	_ "github.com/ze-software/ze/internal/component/api/grpc/yang"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

type grpcLockoutEditor struct {
	previous  map[string]any
	candidate map[string]any
	committed bool
}

func (e *grpcLockoutEditor) EnableDeltaTracking()                    {}
func (e *grpcLockoutEditor) SetValue([]string, string, string) error { return nil }
func (e *grpcLockoutEditor) DeleteByPath([]string) error             { return nil }
func (e *grpcLockoutEditor) Diff() string                            { return "+change\n" }
func (e *grpcLockoutEditor) CommitDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) ([]string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return nil, err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return nil, err
	}
	e.committed = true
	return nil, nil
}
func (e *grpcLockoutEditor) VerifyDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return "", "", err
	}
	return e.OriginalContent(), e.WorkingContent(), nil
}

func (e *grpcLockoutEditor) StageDeltaCandidate(_ time.Time, origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (string, string, []string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", nil, err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return "", "", nil, err
	}
	e.committed = true
	return "", "v1", nil, nil
}
func (e *grpcLockoutEditor) ClearCandidate() error             { return nil }
func (e *grpcLockoutEditor) MarkCommittedContent(string) error { return nil }
func (e *grpcLockoutEditor) Discard() error                    { return nil }
func (e *grpcLockoutEditor) OriginalContent() string           { return "" }
func (e *grpcLockoutEditor) WorkingContent() string            { return "" }
func (e *grpcLockoutEditor) LockoutConfigMaps() (map[string]any, map[string]any, error) {
	return e.previous, e.candidate, nil
}

func grpcCommitContext(ctx context.Context, peerAddr string) context.Context {
	caller := api.CallerIdentity{
		Username:   "admin",
		Surface:    audit.GRPC,
		RemoteAddr: peerAddr,
	}
	ctx = context.WithValue(ctx, callerKey, caller)
	if peerAddr != "" {
		tcpAddr, err := net.ResolveTCPAddr("tcp", peerAddr)
		if err == nil {
			ctx = peer.NewContext(ctx, &peer.Peer{Addr: tcpAddr})
		}
	}
	return ctx
}

// VALIDATES: AC-19 -- gRPC CommitSession reads the committing RPC's live peer
// address from peer.FromContext, refuses direct and group-only self-lockout
// pointing to a confirmed-capable session, and refuses missing peer identity on
// gRPC access changes while permitting unrelated edits.
// PREVENTS: gRPC config commits locking out the committing peer or bypassing
// the guard when peer identity is absent.
func TestGRPCCommitSessionLockoutGuard(t *testing.T) {
	t.Run("direct self-lockout refused using live peer address", func(t *testing.T) {
		ed := &grpcLockoutEditor{
			candidate: map[string]any{
				"environment": map[string]any{
					"api-server": map[string]any{
						"grpc": map[string]any{"allow-from": []any{"192.0.2.1"}},
					},
				},
			},
		}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
		svc := &zeConfigServiceImpl{sessions: sessions}

		enterResp, err := svc.EnterSession(grpcCommitContext(t.Context(), "192.0.2.1:50000"), &zepb.Empty{})
		require.NoError(t, err)

		// Commit arrives from excluded peer 198.51.100.7.
		_, err = svc.CommitSession(grpcCommitContext(t.Context(), "198.51.100.7:50001"), &zepb.CommitRequest{
			SessionId: enterResp.GetSessionId(),
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "grpc")
		assert.Contains(t, err.Error(), "from an SSH or web session")
		assert.False(t, ed.committed)

		// Commit from admitted peer 192.0.2.1 succeeds.
		_, err = svc.CommitSession(grpcCommitContext(t.Context(), "192.0.2.1:50002"), &zepb.CommitRequest{
			SessionId: enterResp.GetSessionId(),
		})
		require.NoError(t, err)
		assert.True(t, ed.committed)
	})

	t.Run("group-only edit excluding gRPC peer refuses", func(t *testing.T) {
		ed := &grpcLockoutEditor{
			previous: map[string]any{
				"policy": map[string]any{
					"address-group": map[string]any{
						"ops": map[string]any{"cidr": []any{"198.51.100.0/24"}},
					},
				},
				"environment": map[string]any{
					"api-server": map[string]any{
						"grpc": map[string]any{"allow-from": []any{"@ops"}},
					},
				},
			},
			candidate: map[string]any{
				"policy": map[string]any{
					"address-group": map[string]any{
						"ops": map[string]any{"cidr": []any{"192.0.2.0/24"}},
					},
				},
				"environment": map[string]any{
					"api-server": map[string]any{
						"grpc": map[string]any{"allow-from": []any{"@ops"}},
					},
				},
			},
		}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
		svc := &zeConfigServiceImpl{sessions: sessions}

		enterResp, err := svc.EnterSession(grpcCommitContext(t.Context(), "198.51.100.7:50010"), &zepb.Empty{})
		require.NoError(t, err)
		_, err = svc.CommitSession(grpcCommitContext(t.Context(), "198.51.100.7:50011"), &zepb.CommitRequest{
			SessionId: enterResp.GetSessionId(),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "grpc")
		assert.False(t, ed.committed)
	})

	t.Run("missing peer identity refuses gRPC access edit and allows unrelated edit", func(t *testing.T) {
		unsafeEd := &grpcLockoutEditor{
			candidate: map[string]any{
				"environment": map[string]any{
					"api-server": map[string]any{
						"grpc": map[string]any{"allow-from": []any{"192.0.2.1"}},
					},
				},
			},
		}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return unsafeEd, nil })
		svc := &zeConfigServiceImpl{sessions: sessions}
		enterResp, err := svc.EnterSession(grpcCommitContext(t.Context(), ""), &zepb.Empty{})
		require.NoError(t, err)
		_, err = svc.CommitSession(grpcCommitContext(t.Context(), ""), &zepb.CommitRequest{
			SessionId: enterResp.GetSessionId(),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "grpc")
		assert.False(t, unsafeEd.committed)

		safeEd := &grpcLockoutEditor{
			candidate: map[string]any{"bgp": map[string]any{"router-id": "10.0.0.1"}},
		}
		safeSessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return safeEd, nil })
		safeSvc := &zeConfigServiceImpl{sessions: safeSessions}
		safeEnter, err := safeSvc.EnterSession(grpcCommitContext(t.Context(), ""), &zepb.Empty{})
		require.NoError(t, err)
		_, err = safeSvc.CommitSession(grpcCommitContext(t.Context(), ""), &zepb.CommitRequest{
			SessionId: safeEnter.GetSessionId(),
		})
		require.NoError(t, err)
		assert.True(t, safeEd.committed)
	})
}
