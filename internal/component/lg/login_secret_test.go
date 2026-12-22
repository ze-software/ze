// Design: docs/architecture/web-interface.md -- looking-glass authentication modes
// Related: auth.go -- checkSecret, authenticateUser

package lg

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/authlimit"
)

const limitTestSecret = "right-secret"

func newLimitTestServer(t *testing.T, cfg LGConfig) *LGServer {
	t.Helper()
	cfg.ListenAddrs = []ListenAddr{{Addr: "127.0.0.1:0"}}
	cfg.Dispatch = rfc8522MockDispatch(nil)
	cfg.RateLimiter = authlimit.NewDefault()
	srv, err := NewLGServer(cfg)
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}
	return srv
}

// authorizedCode answers the status of one request of the limited client. An
// empty authorization sends no header.
func authorizedCode(t *testing.T, srv *LGServer, authorization string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
	req.RemoteAddr = overlapClient
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	srv.server.Handler.ServeHTTP(rec, req)
	return rec.Code
}

// TestLGSecretCheckTakesASlot offers the right shared secret while every slot of
// its client is held.
//
// VALIDATES: the secret is not checked when the checks in flight fill the
// budget, and it is accepted once one of them ends.
// PREVENTS: overlapping requests in auth-mode secret that each check one guess.
func TestLGSecretCheckTakesASlot(t *testing.T) {
	srv := newLimitTestServer(t, LGConfig{AuthMode: "secret", Secret: limitTestSecret})
	held := make([]*authlimit.Attempt, 0, authlimit.DefaultMaxFailures)
	for range authlimit.DefaultMaxFailures {
		attempt, refusal := srv.rateLimiter.Begin(t.Context(), overlapClient, time.Now())
		if refusal != nil {
			t.Fatalf("slot %d refused", len(held)+1)
		}
		held = append(held, attempt)
	}
	if code := authorizedCode(t, srv, "Bearer "+limitTestSecret); code != http.StatusTooManyRequests {
		t.Fatalf("right secret with every slot held: status = %d, want 429", code)
	}
	held[0].Release()
	if code := authorizedCode(t, srv, "Bearer "+limitTestSecret); code != http.StatusOK {
		t.Fatalf("right secret with a free slot: status = %d, want 200", code)
	}
	for _, attempt := range held[1:] {
		attempt.Release()
	}
}

// TestLGUncheckedLoginsAreNotCounted sends requests that check no credential.
//
// VALIDATES: a request in auth-mode secret with no Authorization header, and a
// login nothing can check, use up no budget.
// PREVENTS: a monitor that polls without the secret locking out the right one
// from its address.
func TestLGUncheckedLoginsAreNotCounted(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg           LGConfig
		authorization string
	}{
		"no secret offered": {LGConfig{AuthMode: "secret", Secret: limitTestSecret}, ""},
		"no secret set":     {LGConfig{AuthMode: "secret"}, "Bearer " + limitTestSecret},
		"no authenticator":  {LGConfig{AuthMode: "user"}, basicAuthHeader("alice", "pw")},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newLimitTestServer(t, tc.cfg)
			for range 2 * authlimit.DefaultMaxFailures {
				if code := authorizedCode(t, srv, tc.authorization); code != http.StatusUnauthorized {
					t.Fatalf("unchecked request: status = %d, want 401", code)
				}
			}
			attempt, refusal := srv.rateLimiter.Begin(t.Context(), overlapClient, time.Now())
			if refusal != nil {
				t.Fatal("the unchecked requests used up the budget")
			}
			attempt.Release()
		})
	}
}

// TestLimitedLGLoginIsLogged keeps sending past the limit in each auth-mode.
//
// VALIDATES: the requests past the limit write one line, under the code and the
// surface.
// PREVENTS: a client locked out with nothing in the log.
func TestLimitedLGLoginIsLogged(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg           LGConfig
		authorization string
	}{
		"secret": {LGConfig{AuthMode: "secret", Secret: limitTestSecret}, "Bearer wrong"},
		"user": {LGConfig{AuthMode: "user", Authenticate: func(context.Context, aaa.AuthRequest) (aaa.AuthResult, error) {
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		}}, basicAuthHeader("alice", "wrong")},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			tc.cfg.Logger = slog.New(slog.NewTextHandler(&out, nil))
			srv := newLimitTestServer(t, tc.cfg)
			for range authlimit.DefaultMaxFailures + 3 {
				authorizedCode(t, srv, tc.authorization)
			}
			if got := strings.Count(out.String(), "code="+authlimit.CodeLoginLimited+" surface=looking-glass"); got != 1 {
				t.Fatalf("limited-login lines = %d, want 1:\n%s", got, out.String())
			}
		})
	}
}
