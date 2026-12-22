// Design: docs/architecture/api/architecture.md -- gNMI authentication
// Related: auth.go -- checkSecretAuth, checkUserAuth

package gnmi

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/authlimit"
)

const (
	limitTestIP     = "192.0.2.50"
	limitTestSecret = "right-secret"
)

func newSecretServer(secret string) *Server {
	return NewServer(Config{
		ListenAddr:  "127.0.0.1:0",
		AuthMode:    zeconfig.GNMIAuthModeSecret,
		Secret:      secret,
		RateLimiter: authlimit.NewDefault(),
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
}

// loginCode answers the code of one call of the limited client that carries md.
func loginCode(t *testing.T, srv *Server, md metadata.MD) codes.Code {
	t.Helper()
	_, err := srv.checkAuth(ctxWithPeer(metadata.NewIncomingContext(t.Context(), md), limitTestIP, 40000))
	return status.Code(err)
}

// TestGNMISecretCheckTakesASlot offers the right shared secret while every slot
// of its client is held.
//
// VALIDATES: the secret is not checked when the checks in flight fill the
// budget, and it is accepted once one of them ends.
// PREVENTS: overlapping calls in auth-mode secret that each check one guess.
func TestGNMISecretCheckTakesASlot(t *testing.T) {
	srv := newSecretServer(limitTestSecret)
	held := make([]*authlimit.Attempt, 0, authlimit.DefaultMaxFailures)
	for range authlimit.DefaultMaxFailures {
		attempt, refusal := srv.rateLimiter.Begin(t.Context(), limitTestIP+":40000", time.Now())
		if refusal != nil {
			t.Fatalf("slot %d refused", len(held)+1)
		}
		held = append(held, attempt)
	}
	right := metadata.Pairs("authorization", "Bearer "+limitTestSecret)
	if code := loginCode(t, srv, right); code != codes.ResourceExhausted {
		t.Fatalf("right secret with every slot held: code = %v, want ResourceExhausted", code)
	}
	held[0].Release()
	if code := loginCode(t, srv, right); code != codes.OK {
		t.Fatalf("right secret with a free slot: code = %v, want OK", code)
	}
	for _, attempt := range held[1:] {
		attempt.Release()
	}
}

// TestGNMIUncheckedLoginsAreNotCounted makes calls that check no credential.
//
// VALIDATES: a call that offers none, and one nothing can check, use up no
// budget.
// PREVENTS: a client that polls without a credential locking out the right one
// from its address.
func TestGNMIUncheckedLoginsAreNotCounted(t *testing.T) {
	user := func() *Server {
		return newLimitedServer(func(aaa.AuthRequest) (aaa.AuthResult, error) {
			return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
		})
	}
	noChain := user()
	noChain.config.Authenticator = nil
	rightUser := metadata.Pairs("username", "alice", "password", "right")
	rightSecret := metadata.Pairs("authorization", "Bearer "+limitTestSecret)
	for _, tc := range []struct {
		name      string
		srv       *Server
		unchecked metadata.MD
	}{
		{"user mode, no credential", user(), metadata.MD{}},
		{"user mode, no authenticator", noChain, rightUser},
		{"secret mode, no credential", newSecretServer(limitTestSecret), metadata.MD{}},
		{"secret mode, no secret set", newSecretServer(""), rightSecret},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 * authlimit.DefaultMaxFailures {
				if code := loginCode(t, tc.srv, tc.unchecked); code != codes.Unauthenticated {
					t.Fatalf("unchecked call: code = %v, want Unauthenticated", code)
				}
			}
			attempt, refusal := tc.srv.rateLimiter.Begin(t.Context(), limitTestIP+":40000", time.Now())
			if refusal != nil {
				t.Fatal("the unchecked calls used up the budget")
			}
			attempt.Release()
		})
	}
}

// TestLimitedGNMILoginIsLogged keeps calling past the limit in each auth-mode.
//
// VALIDATES: the calls past the limit write one line, under the code and the
// surface.
// PREVENTS: a client locked out with nothing in the log.
func TestLimitedGNMILoginIsLogged(t *testing.T) {
	for name, tc := range map[string]struct {
		srv   *Server
		wrong metadata.MD
	}{
		"user": {newLimitedServer(func(aaa.AuthRequest) (aaa.AuthResult, error) {
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		}), metadata.Pairs("username", "alice", "password", "wrong")},
		"secret": {newSecretServer(limitTestSecret), metadata.Pairs("authorization", "Bearer wrong")},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			previous := logger
			logger = slog.New(slog.NewTextHandler(&out, nil))
			t.Cleanup(func() { logger = previous })
			for range authlimit.DefaultMaxFailures + 3 {
				loginCode(t, tc.srv, tc.wrong)
			}
			if got := strings.Count(out.String(), "code="+authlimit.CodeLoginLimited+" surface=gnmi"); got != 1 {
				t.Fatalf("limited-login lines = %d, want 1:\n%s", got, out.String())
			}
		})
	}
}
