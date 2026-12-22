// Design: docs/architecture/web-interface.md -- RFC 6585 Section 4 looking-glass 429 Cache-Control: no-store tests
// Related: ../../core/authlimit/http.go -- SetRefusalHeaders sets Retry-After and Cache-Control: no-store on every looking-glass 429
// RFC 6585 -- see standards/rfc/short/rfc6585.md

package lg

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/authlimit"
)

// TestLGRefusedLoginLimitAnswerIsNoStore proves that every looking-glass HTTP
// 429 Too Many Requests refused-login answer carries Retry-After (whole
// delay-seconds) and Cache-Control: no-store, rejects the 11th failure before
// invoking the AAA chain, isolates distinct client IPs, and does not count
// successful logins against the budget.
//
// VALIDATES: AC-13, AC-27, RFC6585-4-1 -- 11th refused login within the window
// from one IP (across ephemeral source ports) returns HTTP 429 with
// Retry-After and Cache-Control: no-store on /lg/* (POST /lg/login and Basic
// Auth), /api/looking-glass/*, and /.well-known/looking-glass/* in both user
// and secret modes, increments ze_lg_login_refused_total{reason="limit"}, and
// skips calling Authenticate once limited.
// PREVENTS: a cache storing a 429 refusal or online password guessing invoking
// bcrypt past DefaultMaxFailures.
//
// RFC requirement: RFC6585-4-1 positive -- every HTTP 429 refused-login response the looking glass sends on /lg/*, /api/looking-glass/*, and /.well-known/looking-glass/* carries Cache-Control: no-store beside its Retry-After header.
func TestLGRefusedLoginLimitAnswerIsNoStore(t *testing.T) {
	reg := bindTestLGMetrics(t)

	t.Run("user_mode_all_three_surfaces", func(t *testing.T) {
		authCalls := 0
		srv, err := NewLGServer(LGConfig{
			ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
			AuthMode:    "user",
			Dispatch:    rfc8522MockDispatch(nil),
			RateLimiter: authlimit.NewDefault(),
			Authenticate: func(_ context.Context, req aaa.AuthRequest) (aaa.AuthResult, error) {
				authCalls++
				if req.Username == "alice" && req.Password == "good-pw" {
					return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
				}
				return aaa.AuthResult{}, aaa.ErrAuthRejected
			},
			LocalUsers: func() ([]aaa.UserCredential, error) {
				return []aaa.UserCredential{{Name: "alice", UserGeneration: 1}}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewLGServer: %v", err)
		}

		// Successful logins do not consume the failure budget.
		for i := range authlimit.DefaultMaxFailures + 2 {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
			req.RemoteAddr = "198.51.100.10:" + strconv.Itoa(1000+i)
			req.Header.Set("Authorization", basicAuthHeader("alice", "good-pw"))
			srv.server.Handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("successful login %d status = %d, want 200", i+1, rec.Code)
			}
		}

		// First 10 refused logins from 198.51.100.10 (varying source ports) invoke Authenticate.
		authCallsBefore := authCalls
		for i := range authlimit.DefaultMaxFailures {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
			req.RemoteAddr = "198.51.100.10:" + strconv.Itoa(2000+i)
			req.Header.Set("Authorization", basicAuthHeader("alice", "bad-pw"))
			srv.server.Handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("failure %d status = %d, want 401", i+1, rec.Code)
			}
		}
		if authCalls != authCallsBefore+authlimit.DefaultMaxFailures {
			t.Fatalf("Authenticate called %d times, want %d", authCalls-authCallsBefore, authlimit.DefaultMaxFailures)
		}

		// 11th attempt on every route family returns 429 with Retry-After and Cache-Control: no-store
		// WITHOUT invoking Authenticate.
		limitBefore := reg.counterVecs["ze_lg_login_refused_total"].Value(lgRefusedReasonLimit)
		authCallsAtLimit := authCalls

		assert429 := func(t *testing.T, rec *httptest.ResponseRecorder, wantJSON, wantJSend bool) {
			t.Helper()
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want 429; body=%s", rec.Code, rec.Body.String())
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
				t.Fatalf("Cache-Control = %q, want %q", cc, "no-store")
			}
			ra := rec.Header().Get("Retry-After")
			secs, convErr := strconv.Atoi(ra)
			if convErr != nil || secs < 1 {
				t.Fatalf("Retry-After = %q, want positive integer delay-seconds", ra)
			}
			if wantJSend {
				assertJSendKeys(t, decodeJSend(t, rec), jsendError)
			} else if wantJSON {
				if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
					t.Fatalf("Content-Type = %q, want application/json", ct)
				}
			}
		}

		// (a) /api/looking-glass/*
		recAPI := httptest.NewRecorder()
		reqAPI := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
		reqAPI.RemoteAddr = "198.51.100.10:9001"
		reqAPI.Header.Set("Authorization", basicAuthHeader("alice", "bad-pw"))
		srv.server.Handler.ServeHTTP(recAPI, reqAPI)
		assert429(t, recAPI, true, false)

		// (b) /.well-known/looking-glass/*
		recRFC := httptest.NewRecorder()
		reqRFC := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.well-known/looking-glass/v1/routers", http.NoBody)
		reqRFC.RemoteAddr = "198.51.100.10:9002"
		reqRFC.Header.Set("Authorization", basicAuthHeader("alice", "bad-pw"))
		srv.server.Handler.ServeHTTP(recRFC, reqRFC)
		assert429(t, recRFC, true, true)

		// (c) /lg/peers (Basic Auth)
		recUI := httptest.NewRecorder()
		reqUI := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/lg/peers", http.NoBody)
		reqUI.RemoteAddr = "198.51.100.10:9003"
		reqUI.Header.Set("Authorization", basicAuthHeader("alice", "bad-pw"))
		srv.server.Handler.ServeHTTP(recUI, reqUI)
		assert429(t, recUI, false, false)

		// (d) POST /lg/login (form login)
		form := url.Values{"username": {"alice"}, "password": {"bad-pw"}}
		recForm := httptest.NewRecorder()
		reqForm := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/lg/login", strings.NewReader(form.Encode()))
		reqForm.RemoteAddr = "198.51.100.10:9004"
		reqForm.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		srv.server.Handler.ServeHTTP(recForm, reqForm)
		assert429(t, recForm, false, false)
		if !strings.Contains(recForm.Body.String(), lgRateLimitNotice) {
			t.Fatalf("rate-limited POST /lg/login body missing notice: %s", recForm.Body.String())
		}

		if authCalls != authCallsAtLimit {
			t.Fatalf("Authenticate invoked %d times after rate limit was reached", authCalls-authCallsAtLimit)
		}
		if after := reg.counterVecs["ze_lg_login_refused_total"].Value(lgRefusedReasonLimit); after != limitBefore+4 {
			t.Fatalf("limit refusal counter = %v, want %v", after, limitBefore+4)
		}

		// Distinct client IP is unaffected.
		recOther := httptest.NewRecorder()
		reqOther := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
		reqOther.RemoteAddr = "198.51.100.99:9005"
		reqOther.Header.Set("Authorization", basicAuthHeader("alice", "good-pw"))
		srv.server.Handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusOK {
			t.Fatalf("distinct IP status = %d, want 200", recOther.Code)
		}
	})

	t.Run("secret_mode_429_carries_no_store", func(t *testing.T) {
		srv, err := NewLGServer(LGConfig{
			ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
			AuthMode:    "secret",
			Secret:      "good-secret",
			Dispatch:    rfc8522MockDispatch(nil),
			RateLimiter: authlimit.NewDefault(),
		})
		if err != nil {
			t.Fatalf("NewLGServer: %v", err)
		}
		for i := range authlimit.DefaultMaxFailures {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.well-known/looking-glass/v1/routers", http.NoBody)
			req.RemoteAddr = "203.0.113.50:" + strconv.Itoa(3000+i)
			req.Header.Set("Authorization", "Bearer wrong")
			srv.server.Handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("secret failure %d status = %d, want 401", i+1, rec.Code)
			}
		}
		rec11 := httptest.NewRecorder()
		req11 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.well-known/looking-glass/v1/routers", http.NoBody)
		req11.RemoteAddr = "203.0.113.50:4000"
		req11.Header.Set("Authorization", "Bearer good-secret")
		srv.server.Handler.ServeHTTP(rec11, req11)
		if rec11.Code != http.StatusTooManyRequests {
			t.Fatalf("11th secret attempt status = %d, want 429", rec11.Code)
		}
		if cc := rec11.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("secret 429 Cache-Control = %q, want no-store", cc)
		}
		if ra := rec11.Header().Get("Retry-After"); ra == "" {
			t.Fatal("secret 429 missing Retry-After")
		}
		assertJSendKeys(t, decodeJSend(t, rec11), jsendError)
	})
}
