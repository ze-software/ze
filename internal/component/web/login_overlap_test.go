// Design: docs/architecture/web-interface.md -- Authentication and session management
// Related: auth.go -- SessionStore.checkLogin

package web

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/authlimit/authlimittest"
)

// gatedAuthenticator refuses every password once its gate opens.
type gatedAuthenticator struct{ gate *authlimittest.Gate }

func (g gatedAuthenticator) Authenticate(authz.AuthRequest) (authz.AuthResult, error) {
	g.gate.Check()
	return authz.AuthResult{}, authz.ErrAuthRejected
}

// silentAuthenticator is a backend that cannot judge a password.
type silentAuthenticator struct{}

func (silentAuthenticator) Authenticate(authz.AuthRequest) (authz.AuthResult, error) {
	return authz.AuthResult{}, errors.New("radius: no answer")
}

// TestOverlappingWebLoginsAreLimited offers more passwords at once than the
// budget, through each door, to a backend that blocks.
//
// VALIDATES: no more passwords are checked than the budget holds, and the page
// that answers the others says that logins are still being checked.
// PREVENTS: a client that sends many requests at once checking one password on
// each.
func TestOverlappingWebLoginsAreLimited(t *testing.T) {
	t.Run("Basic Auth", func(t *testing.T) {
		gate := authlimittest.NewGate(t)
		pages := authMiddleware(NewSessionStore(nil), gatedAuthenticator{gate}, okHandler())
		authlimittest.Overlap(t, gate, func() bool {
			return basicRequest(t, pages, limitedClient, wrongPassword).Code == http.StatusTooManyRequests
		})
	})
	t.Run("form", func(t *testing.T) {
		gate := authlimittest.NewGate(t)
		login := loginHandler(NewSessionStore(nil), gatedAuthenticator{gate})
		authlimittest.Overlap(t, gate, func() bool {
			answer := formLogin(t, login, limitedClient, wrongPassword)
			return answer.Code == http.StatusTooManyRequests
		})
	})
	t.Run("notice", func(t *testing.T) {
		store := NewSessionStore(nil)
		for range authlimit.DefaultMaxFailures {
			attempt, refusal := store.loginLimiter.Begin(t.Context(), limitedClient, time.Now())
			require.Nil(t, refusal)
			t.Cleanup(attempt.Release)
		}
		answer := formLogin(t, loginHandler(store, silentAuthenticator{}), limitedClient, rightPassword)
		assert.Equal(t, http.StatusTooManyRequests, answer.Code)
		assert.Equal(t, "1", answer.Header().Get("Retry-After"))
		assert.Contains(t, answer.Body.String(), Translate(LocaleEnglish, webLoginBusyNoticeKey))
	})
}

// TestServedPagesHoldNoSlot opens more pages inside one another than the budget
// holds, each with an accepted credential.
//
// VALIDATES: an accepted login gives its slot back before its page is served.
// PREVENTS: a few open event streams locking their own client out.
func TestServedPagesHoldNoSlot(t *testing.T) {
	var pages http.Handler
	open := 0
	pages = authMiddleware(NewSessionStore(nil), &countingAuthenticator{}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		open++
		if open < 2*authlimit.DefaultMaxFailures {
			assert.Equal(t, http.StatusOK, basicRequest(t, pages, limitedClient, rightPassword).Code)
		}
		w.WriteHeader(http.StatusOK)
	}))
	assert.Equal(t, http.StatusOK, basicRequest(t, pages, limitedClient, rightPassword).Code)
	assert.Equal(t, 2*authlimit.DefaultMaxFailures, open)
}

// TestUnansweredWebLoginsAreNotCounted offers passwords that no backend judges:
// the only one asked does not answer.
//
// VALIDATES: a login nobody judged uses up no budget.
// PREVENTS: a login that nobody judged counted as a wrong password. A local
// user list that refuses it after the remote server failed is a judgement, and
// counts (aaa.Refused).
func TestUnansweredWebLoginsAreNotCounted(t *testing.T) {
	store := NewSessionStore(nil)
	down := authMiddleware(store, silentAuthenticator{}, okHandler())
	for range 2 * authlimit.DefaultMaxFailures {
		require.Equal(t, http.StatusUnauthorized, basicRequest(t, down, limitedClient, rightPassword).Code)
	}
	back := authMiddleware(store, &countingAuthenticator{}, okHandler())
	assert.Equal(t, http.StatusOK, basicRequest(t, back, limitedClient, rightPassword).Code)
}

// TestLoggedUsernameIsBounded refuses a login whose username is very long, at
// each door.
//
// VALIDATES: the log keeps the start of the username and its length.
// PREVENTS: a client that has not logged in choosing the size of a log line.
func TestLoggedUsernameIsBounded(t *testing.T) {
	var out bytes.Buffer
	original := logger
	logger = slog.New(slog.NewTextHandler(&out, nil))
	t.Cleanup(func() { logger = original })

	username := strings.Repeat("u", 5000)
	store := NewSessionStore(nil)
	request := func(target, body string) *http.Request {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(body))
		require.NoError(t, err)
		req.RemoteAddr = limitedClient
		return req
	}
	form := request("/login", "username="+username+"&password=wrong")
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginHandler(store, &countingAuthenticator{}).ServeHTTP(httptest.NewRecorder(), form)
	basic := request("/", "")
	basic.SetBasicAuth(username, wrongPassword)
	authMiddleware(store, &countingAuthenticator{}, okHandler()).ServeHTTP(httptest.NewRecorder(), basic)

	assert.Equal(t, 2, strings.Count(out.String(), "5000 bytes total"))
	assert.NotContains(t, out.String(), strings.Repeat("u", 1000))
}
