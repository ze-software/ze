// Design: docs/architecture/web-interface.md -- looking-glass authentication modes
// Related: auth.go -- authenticateUser, checkSecret

package lg

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/authlimit/authlimittest"
)

const overlapClient = "198.51.100.10:4000"

// newLimitedServer answers a looking glass in auth-mode user over authenticate.
func newLimitedServer(t *testing.T, authenticate func(context.Context, aaa.AuthRequest) (aaa.AuthResult, error)) http.Handler {
	t.Helper()
	srv, err := NewLGServer(LGConfig{
		ListenAddrs:  []ListenAddr{{Addr: "127.0.0.1:0"}},
		AuthMode:     "user",
		Dispatch:     rfc8522MockDispatch(nil),
		RateLimiter:  authlimit.NewDefault(),
		Authenticate: authenticate,
	})
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}
	return srv.server.Handler
}

func basicCode(t *testing.T, handler http.Handler) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
	req.RemoteAddr = overlapClient
	req.Header.Set("Authorization", basicAuthHeader("alice", "pw"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code
}

func formCode(t *testing.T, handler http.Handler) int {
	t.Helper()
	form := url.Values{"username": {"alice"}, "password": {"pw"}}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, lgLoginPath, strings.NewReader(form.Encode()))
	req.RemoteAddr = overlapClient
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code
}

// TestOverlappingLGLoginsAreLimited offers more passwords at once than the
// budget, through each door, to a backend that blocks.
//
// VALIDATES: no more passwords are checked than the budget holds.
// PREVENTS: a client that sends many requests at once checking one password on
// each.
func TestOverlappingLGLoginsAreLimited(t *testing.T) {
	for name, login := range map[string]func(*testing.T, http.Handler) int{
		"Basic Auth": basicCode, "form": formCode,
	} {
		t.Run(name, func(t *testing.T) {
			gate := authlimittest.NewGate(t)
			handler := newLimitedServer(t, func(context.Context, aaa.AuthRequest) (aaa.AuthResult, error) {
				gate.Check()
				return aaa.AuthResult{}, aaa.ErrAuthRejected
			})
			authlimittest.Overlap(t, gate, func() bool {
				return login(t, handler) == http.StatusTooManyRequests
			})
		})
	}
}

// TestUnansweredLGLoginsAreNotCounted offers passwords that no backend judges:
// the only one asked does not answer.
//
// VALIDATES: a login nobody judged uses up no budget.
// PREVENTS: a login that nobody judged counted as a wrong password. A local
// user list that refuses it after the remote server failed is a judgement, and
// counts (aaa.Refused).
func TestUnansweredLGLoginsAreNotCounted(t *testing.T) {
	down := true
	handler := newLimitedServer(t, func(context.Context, aaa.AuthRequest) (aaa.AuthResult, error) {
		if down {
			return aaa.AuthResult{}, errors.New("radius: no answer")
		}
		return aaa.AuthResult{Authenticated: true, Source: "radius"}, nil
	})
	for range 2 * authlimit.DefaultMaxFailures {
		if code := basicCode(t, handler); code != http.StatusUnauthorized {
			t.Fatalf("login while the backend is down: status = %d, want 401", code)
		}
	}
	down = false
	if code := basicCode(t, handler); code != http.StatusOK {
		t.Fatalf("login once the backend is back: status = %d, want 200", code)
	}
}
