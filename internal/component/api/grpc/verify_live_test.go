// Design: docs/architecture/api/architecture.md -- gRPC verify-only and commit origin tests
// Related: server.go -- zeConfigServiceImpl.VerifySession and CommitSession

package grpc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestCommitVerifyCallsLiveVerifyOnly verifies gRPC VerifySession runs live
// verify-only, returns structured VerifyWarning messages, and keeps the session open.
//
// VALIDATES: AC-8 -- gRPC VerifySession returns valid + warnings without mutating state.
// PREVENTS: gRPC verify closing the session or omitting warnings.
func TestCommitVerifyCallsLiveVerifyOnly(t *testing.T) {
	ed := &grpcLockoutEditor{}
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
	sessions.SetVerifyHook(func(origin sourceaccess.CommitOrigin, _, _ string) ([]rpc.VerifyWarning, error) {
		assert.Equal(t, "198.51.100.7", origin.RemoteAddr.String())
		return []rpc.VerifyWarning{
			{
				Code:     "ospf-mgmt-area",
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  "area 0.0.0.0",
				Message:  "area change affects mgmt route",
				Fix:      "commit confirmed 120",
			},
		}, nil
	})
	svc := &zeConfigServiceImpl{sessions: sessions}
	ctx := grpcCommitContext(t.Context(), "198.51.100.7:50001")
	entered, err := svc.EnterSession(ctx, &zepb.Empty{})
	require.NoError(t, err)

	res, err := svc.VerifySession(ctx, &zepb.SessionRequest{SessionId: entered.GetSessionId()})
	require.NoError(t, err)
	assert.True(t, res.GetValid())
	require.Len(t, res.GetWarnings(), 1)
	assert.Equal(t, "ospf-mgmt-area", res.GetWarnings()[0].GetCode())
	assert.Equal(t, rpc.VerifyWarningSeverityRisk, res.GetWarnings()[0].GetSeverity())
	assert.False(t, ed.committed)

	// Session remains open.
	_, err = svc.DiffSession(ctx, &zepb.SessionRequest{SessionId: entered.GetSessionId()})
	require.NoError(t, err)
}

// TestSurfaceCommitOriginPlumbing verifies gRPC CommitSession plumbs Confirmed
// and Force and ignores spoofed client IP metadata headers.
//
// VALIDATES: AC-9 -- gRPC commit plumbs Confirmed/Force using socket peer addr only.
// PREVENTS: gRPC trusting x-forwarded-for or dropping Force/Confirmed.
func TestSurfaceCommitOriginPlumbing(t *testing.T) {
	ed := &grpcLockoutEditor{}
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
	var got sourceaccess.CommitOrigin
	sessions.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
		got = origin
		return nil
	})
	svc := &zeConfigServiceImpl{sessions: sessions}
	ctx := metadata.NewIncomingContext(
		grpcCommitContext(t.Context(), "198.51.100.7:50001"),
		metadata.Pairs("x-forwarded-for", "203.0.113.99"),
	)
	entered, err := svc.EnterSession(ctx, &zepb.Empty{})
	require.NoError(t, err)

	_, err = svc.CommitSession(ctx, &zepb.CommitRequest{
		SessionId: entered.GetSessionId(),
		Confirmed: true,
		Force:     true,
	})
	require.NoError(t, err)
	assert.Equal(t, sourceaccess.SurfaceGRPC, got.Surface)
	assert.Equal(t, "198.51.100.7", got.RemoteAddr.String())
	assert.True(t, got.Confirmed)
	assert.True(t, got.Force)
}
