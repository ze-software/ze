// Design: docs/architecture/api/architecture.md -- gNMI authentication
// Related: auth.go -- checkUserAuth

package gnmi

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/authlimit/authlimittest"
)

// newLimitedServer answers a gNMI server in auth-mode user over authenticate.
func newLimitedServer(authenticate func(aaa.AuthRequest) (aaa.AuthResult, error)) *Server {
	return NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: &stubAuthenticator{fn: authenticate},
		RateLimiter:   authlimit.NewDefault(),
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
}

// TestOverlappingGNMILoginsAreLimited makes more calls at once than the budget
// against a backend that blocks.
//
// VALIDATES: no more passwords are checked than the budget holds.
// PREVENTS: a client that makes many calls at once checking one password on
// each.
func TestOverlappingGNMILoginsAreLimited(t *testing.T) {
	gate := authlimittest.NewGate(t)
	srv := newLimitedServer(func(aaa.AuthRequest) (aaa.AuthResult, error) {
		gate.Check()
		return aaa.AuthResult{}, aaa.ErrAuthRejected
	})
	ctx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "alice", "password", "wrong")), "192.0.2.50", 40000)
	authlimittest.Overlap(t, gate, func() bool {
		_, err := srv.checkAuth(ctx)
		return status.Code(err) == codes.ResourceExhausted
	})
}

// TestUnansweredGNMILoginsAreNotCounted makes calls that no backend judges: the
// only one asked does not answer.
//
// VALIDATES: a login nobody judged uses up no budget.
// PREVENTS: a login that nobody judged counted as a wrong password. A local
// user list that refuses it after the remote server failed is a judgement, and
// counts (aaa.Refused).
func TestUnansweredGNMILoginsAreNotCounted(t *testing.T) {
	down := true
	srv := newLimitedServer(func(aaa.AuthRequest) (aaa.AuthResult, error) {
		if down {
			return aaa.AuthResult{}, errors.New("radius: no answer")
		}
		return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
	})
	ctx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "alice", "password", "right")), "192.0.2.50", 40000)
	for range 2 * authlimit.DefaultMaxFailures {
		if _, err := srv.checkAuth(ctx); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("login while the backend is down: code = %v, want Unauthenticated", status.Code(err))
		}
	}
	down = false
	if _, err := srv.checkAuth(ctx); err != nil {
		t.Fatalf("login once the backend is back: %v", err)
	}
}
