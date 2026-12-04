package lg

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

// startTokenTestServer starts a looking glass gated by the given bearer token
// ("" leaves it open) and returns its base URL and a client.
func startTokenTestServer(t *testing.T, token string) (string, *http.Client) {
	t.Helper()

	mode := "open"
	if token != "" {
		mode = "secret"
	}
	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
		Dispatch:    mockDispatch(),
		AuthMode:    mode,
		Secret:      token,
		RateLimiter: authlimit.New(100, time.Minute, authlimit.MaxTrackedClients),
	})
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	go func() { _ = srv.ListenAndServe(context.Background()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.WaitReady(ctx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	return "http://" + srv.Address(), &http.Client{Timeout: 10 * time.Second}
}

// getWithAuth issues a GET carrying the given Authorization header value; an
// empty header value sends no Authorization header at all.
func getWithAuth(t *testing.T, client *http.Client, url, authHeader string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest %s: %v", url, err)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close() //nolint:errcheck // test
	return resp.StatusCode
}

func TestLGTokenMiddleware(t *testing.T) {
	// VALIDATES: AC-5 -- when a looking-glass token is configured, EVERY /api/
	// and /lg/ route requires a matching bearer token. Driven through the
	// server's real HTTP entry point rather than the middleware function, per
	// ai/rules/evidence.md: a middleware nothing wraps the mux with
	// authenticates nothing.
	// PREVENTS: a token that gates the API but leaves the UI open, or a route
	// registered after the middleware and therefore never gated.
	const token = "lg-s3cret-token"
	base, client := startTokenTestServer(t, token)

	// Routes that must be gated. The two route families are listed because the
	// LG registers them on one mux and a wrapper applied to only one family is
	// the failure this test exists to catch.
	paths := []string{
		"/api/looking-glass/status",
		"/api/looking-glass/protocols/bgp",
		"/api/looking-glass/routes/filtered/peer1",
		"/api/looking-glass/routes/noexport/peer1",
		"/lg/peers",
		"/lg/search",
		"/lg/help",
	}

	for _, p := range paths {
		t.Run("no token rejected "+p, func(t *testing.T) {
			if got := getWithAuth(t, client, base+p, ""); got != http.StatusUnauthorized {
				t.Fatalf("%s without a token: got %d, want 401", p, got)
			}
		})
		t.Run("wrong token rejected "+p, func(t *testing.T) {
			if got := getWithAuth(t, client, base+p, "Bearer wrong-token"); got != http.StatusUnauthorized {
				t.Fatalf("%s with a wrong token: got %d, want 401", p, got)
			}
		})
		t.Run("correct token accepted "+p, func(t *testing.T) {
			if got := getWithAuth(t, client, base+p, "Bearer "+token); got == http.StatusUnauthorized {
				t.Fatalf("%s with the correct token was rejected", p)
			}
		})
	}

	t.Run("malformed authorization rejected", func(t *testing.T) {
		// Not "Bearer <token>": a bare token, a wrong scheme, and the prefix
		// alone must all fail rather than fall through to a prefix-strip that
		// yields an empty token.
		for _, hdr := range []string{token, "Basic " + token, "Bearer", "Bearer ", "Bearer " + token + "x"} {
			got := getWithAuth(t, client, base+"/api/looking-glass/status", hdr)
			if got != http.StatusUnauthorized {
				t.Fatalf("Authorization %q: got %d, want 401", hdr, got)
			}
		}
	})

	t.Run("scheme is case-insensitive", func(t *testing.T) {
		// RFC 7235 Section 2.1: the auth-scheme is case-insensitive. Rejecting
		// `bearer` would fail a conforming client for no security gain. The
		// token after the scheme stays case-sensitive.
		for _, hdr := range []string{"bearer " + token, "BEARER " + token, "BeArEr " + token} {
			if got := getWithAuth(t, client, base+"/api/looking-glass/status", hdr); got == http.StatusUnauthorized {
				t.Fatalf("Authorization %q must be accepted (RFC 7235 2.1 case-insensitive scheme)", hdr)
			}
		}
		if got := getWithAuth(t, client, base+"/api/looking-glass/status", "Bearer "+strings.ToUpper(token)); got != http.StatusUnauthorized {
			t.Fatalf("the token itself must stay case-sensitive, got %d", got)
		}
	})
}

func TestLGWithoutTokenStaysOpen(t *testing.T) {
	// VALIDATES: AC-5 -- the token is OPTIONAL. A looking glass is an
	// intentionally public read-only surface (Key Design Decisions row: LG is
	// exempt from the unauthenticated refusal), so an unset token must leave
	// every route reachable exactly as before.
	// PREVENTS: the auth gate defaulting on and breaking public looking glasses.
	base, client := startTokenTestServer(t, "")
	for _, p := range []string{"/api/looking-glass/status", "/lg/peers"} {
		if got := getWithAuth(t, client, base+p, ""); got == http.StatusUnauthorized {
			t.Fatalf("%s must stay open when no token is configured", p)
		}
	}
}

// testAuditRecorder collects audit entries for unit tests.
type testAuditRecorder struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (r *testAuditRecorder) Record(entry audit.Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, entry)
	return nil
}

func (r *testAuditRecorder) Entries() []audit.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]audit.Entry(nil), r.entries...)
}

// testPermissionDeniedErr satisfies plugin/server's interface{ PermissionDenied() bool }.
type testPermissionDeniedErr struct {
	msg string
}

func (e testPermissionDeniedErr) Error() string          { return e.msg }
func (e testPermissionDeniedErr) PermissionDenied() bool { return true }

// testAuthorizer records authorization checks and identifies which instance was passed.
type testAuthorizer struct {
	id    string
	allow func(command string) bool
}

func (a *testAuthorizer) Authorize(_, _, command string, _ bool) bool {
	if a.allow == nil {
		return true
	}
	return a.allow(command)
}

// testCounterVec captures labeled increments for metrics.Registry tests.
type testCounterVec struct {
	mu     sync.Mutex
	counts map[string]float64
}

type testCounter struct {
	vec   *testCounterVec
	label string
}

func (c testCounter) Inc() {
	c.vec.mu.Lock()
	defer c.vec.mu.Unlock()
	c.vec.counts[c.label]++
}

func (c testCounter) Add(v float64) {
	c.vec.mu.Lock()
	defer c.vec.mu.Unlock()
	c.vec.counts[c.label] += v
}

func (v *testCounterVec) With(labels ...string) metrics.Counter {
	return testCounter{vec: v, label: strings.Join(labels, ",")}
}

func (v *testCounterVec) Delete(labels ...string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	key := strings.Join(labels, ",")
	_, ok := v.counts[key]
	delete(v.counts, key)
	return ok
}

func (v *testCounterVec) Value(label string) float64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.counts[label]
}

type testMetricsRegistry struct {
	mu          sync.Mutex
	counterVecs map[string]*testCounterVec
}

func newTestMetricsRegistry() *testMetricsRegistry {
	return &testMetricsRegistry{counterVecs: make(map[string]*testCounterVec)}
}

func (r *testMetricsRegistry) Counter(_, _ string) metrics.Counter {
	return testCounter{vec: &testCounterVec{counts: make(map[string]float64)}}
}

func (r *testMetricsRegistry) CounterVec(name, _ string, _ []string) metrics.CounterVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := &testCounterVec{counts: make(map[string]float64)}
	r.counterVecs[name] = v
	return v
}

func (r *testMetricsRegistry) Gauge(_, _ string) metrics.Gauge { return nil }
func (r *testMetricsRegistry) GaugeVec(_, _ string, _ []string) metrics.GaugeVec {
	return nil
}
func (r *testMetricsRegistry) Histogram(_, _ string, _ []float64) metrics.Histogram { return nil }
func (r *testMetricsRegistry) HistogramVec(_, _ string, _ []float64, _ []string) metrics.HistogramVec {
	return nil
}

func bindTestLGMetrics(t *testing.T) *testMetricsRegistry {
	t.Helper()
	prev := lgMetricsPtr.Load()
	reg := newTestMetricsRegistry()
	bindLGMetrics(reg)
	t.Cleanup(func() { lgMetricsPtr.Store(prev) })
	return reg
}

func basicAuthHeader(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func TestLGAuthModesOpenSecretAndUser(t *testing.T) {
	// VALIDATES: AC-14, AC-15, AC-16, AC-22 -- empty/unrecognized auth-mode and
	// empty secret fail closed; open and secret modes stamp ReservedSharedAPIUsername
	// with ReadOnly=true and audit.LookingGlass; user mode with nil Authenticate
	// fails closed; refused secret attempts audit under audit.LookingGlass and
	// increment ze_lg_login_refused_total{reason="credential"}.
	// PREVENTS: a missing/typo auth-mode silently opening the looking glass or
	// dispatching zero-value CallerIdentity{}.
	reg := bindTestLGMetrics(t)

	for _, badMode := range []string{"", "bogus", "token", "bearer"} {
		t.Run("fail_closed_mode_"+badMode, func(t *testing.T) {
			dispatched := false
			srv, err := NewLGServer(LGConfig{
				ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
				AuthMode:    badMode,
				Dispatch: func(_ context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
					dispatched = true
					return mockDispatch()(context.Background(), plugin.CallerIdentity{}, cmdBGPOverview)
				},
			})
			if err != nil {
				t.Fatalf("NewLGServer: %v", err)
			}
			for _, path := range []string{"/lg/peers", "/api/looking-glass/protocols/bgp", "/.well-known/looking-glass/v1/routers"} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
				srv.server.Handler.ServeHTTP(rec, req)
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("mode %q path %s: status = %d, want 401", badMode, path, rec.Code)
				}
				if rec.Header().Get("WWW-Authenticate") == "" {
					t.Fatalf("mode %q path %s: missing WWW-Authenticate on 401", badMode, path)
				}
			}
			if dispatched {
				t.Fatalf("mode %q invoked dispatcher despite failing closed", badMode)
			}
		})
	}

	t.Run("open_mode_stamps_shared_identity", func(t *testing.T) {
		sharedAuthz := &testAuthorizer{id: "shared"}
		var gotCaller plugin.CallerIdentity
		srv, err := NewLGServer(LGConfig{
			ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
			AuthMode:    "open",
			Authorizer:  sharedAuthz,
			Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, cmd string) (*plugin.Response, error) {
				gotCaller = caller
				return mockDispatch()(ctx, caller, cmd)
			},
		})
		if err != nil {
			t.Fatalf("NewLGServer: %v", err)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp?user=spoof", http.NoBody)
		req.RemoteAddr = "198.51.100.5:4242"
		srv.server.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("open mode status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if gotCaller.Username != aaa.ReservedSharedAPIUsername {
			t.Errorf("caller username = %q, want %q", gotCaller.Username, aaa.ReservedSharedAPIUsername)
		}
		if !gotCaller.ReadOnly {
			t.Error("caller ReadOnly = false, want true")
		}
		if gotCaller.Surface != audit.LookingGlass {
			t.Errorf("caller Surface = %q, want %q", gotCaller.Surface, audit.LookingGlass)
		}
		if gotCaller.RemoteAddr != "198.51.100.5:4242" {
			t.Errorf("caller RemoteAddr = %q, want 198.51.100.5:4242", gotCaller.RemoteAddr)
		}
		if gotCaller.Authorizer != sharedAuthz {
			t.Error("caller Authorizer was not propagated from LGConfig.Authorizer")
		}
	})

	t.Run("secret_mode_empty_secret_fails_closed", func(t *testing.T) {
		srv, err := NewLGServer(LGConfig{
			ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
			AuthMode:    "secret",
			Secret:      "",
			Dispatch:    mockDispatch(),
		})
		if err != nil {
			t.Fatalf("NewLGServer: %v", err)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
		req.Header.Set("Authorization", "Bearer ")
		srv.server.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("empty secret status = %d, want 401", rec.Code)
		}
	})

	t.Run("secret_mode_validates_audits_and_counts", func(t *testing.T) {
		recAudit := &testAuditRecorder{}
		var gotCaller plugin.CallerIdentity
		srv, err := NewLGServer(LGConfig{
			ListenAddrs:   []ListenAddr{{Addr: "127.0.0.1:0"}},
			AuthMode:      "secret",
			Secret:        "top-secret-value",
			AuditRecorder: recAudit,
			Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, cmd string) (*plugin.Response, error) {
				gotCaller = caller
				return mockDispatch()(ctx, caller, cmd)
			},
		})
		if err != nil {
			t.Fatalf("NewLGServer: %v", err)
		}
		beforeCred := reg.counterVecs["ze_lg_login_refused_total"].Value(lgRefusedReasonCredential)

		badRec := httptest.NewRecorder()
		badReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
		badReq.RemoteAddr = "203.0.113.9:1111"
		badReq.Header.Set("Authorization", "Bearer wrong")
		srv.server.Handler.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong secret status = %d, want 401", badRec.Code)
		}
		if got := badRec.Header().Get("WWW-Authenticate"); got != lgBearerChallenge {
			t.Fatalf("WWW-Authenticate = %q, want %q", got, lgBearerChallenge)
		}
		if after := reg.counterVecs["ze_lg_login_refused_total"].Value(lgRefusedReasonCredential); after != beforeCred+1 {
			t.Fatalf("credential refusal counter = %v, want %v", after, beforeCred+1)
		}
		entries := recAudit.Entries()
		if len(entries) != 1 || entries[0].Surface != audit.LookingGlass || entries[0].Action != audit.ActionAuthFail {
			t.Fatalf("unexpected audit entries: %+v", entries)
		}

		okRec := httptest.NewRecorder()
		okReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
		okReq.RemoteAddr = "203.0.113.9:2222"
		okReq.Header.Set("Authorization", "bearer top-secret-value")
		srv.server.Handler.ServeHTTP(okRec, okReq)
		if okRec.Code != http.StatusOK {
			t.Fatalf("valid secret status = %d, want 200", okRec.Code)
		}
		if gotCaller.Username != aaa.ReservedSharedAPIUsername || !gotCaller.ReadOnly || gotCaller.Surface != audit.LookingGlass {
			t.Fatalf("unexpected secret-mode caller: %+v", gotCaller)
		}
	})

	t.Run("user_mode_nil_authenticate_fails_closed", func(t *testing.T) {
		srv, err := NewLGServer(LGConfig{
			ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
			AuthMode:    "user",
			Dispatch:    mockDispatch(),
		})
		if err != nil {
			t.Fatalf("NewLGServer: %v", err)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
		req.Header.Set("Authorization", basicAuthHeader("alice", "pw"))
		srv.server.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("nil Authenticate Basic status = %d, want 401", rec.Code)
		}
	})
}

func TestLGUserQueryRBACAndASNameDegradation(t *testing.T) {
	// VALIDATES: AC-19 (D-4) -- per-command RBAC enforcement across HTML/HTMX,
	// Birdwatcher JSON, RFC 8522 JSend, and SSE; authenticated caller identity,
	// login authorizer, remote address, and cancellable request context reach the
	// dispatcher; denied resolve cymru asn-name degrades gracefully to bare ASNs
	// with zero DNS warnings.
	// PREVENTS: LG dispatching zero-value CallerIdentity{}, mapping RBAC denial
	// to HTTP 502 or HTTP 200 with empty tables, or failing a page when only
	// optional AS-name decoration is denied.
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	var logBuf bytes.Buffer
	restrictedAuthz := &testAuthorizer{
		id: "bgp-summary-only",
		allow: func(cmd string) bool {
			return cmd == cmdBGPOverview
		},
	}
	noBGPAuthz := &testAuthorizer{
		id:    "deny-all",
		allow: func(string) bool { return false },
	}

	var mu sync.Mutex
	var lastCaller plugin.CallerIdentity
	var lastCtxCancelled bool

	baseDispatch := rfc8522MockDispatch(nil)
	dispatch := func(ctx context.Context, caller plugin.CallerIdentity, cmd string) (*plugin.Response, error) {
		mu.Lock()
		lastCaller = caller
		lastCtxCancelled = ctx.Err() != nil
		mu.Unlock()
		if caller.Authorizer != nil && !caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, cmd, caller.ReadOnly) {
			return nil, testPermissionDeniedErr{msg: cmd + ": permission denied"}
		}
		if strings.HasPrefix(cmd, asNameCommand) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"name": "Should Not Appear"}), nil
		}
		return baseDispatch(ctx, caller, cmd)
	}

	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
		AuthMode:    "user",
		Hostname:    "rbac-lg.example.net",
		Logger:      slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Dispatch:    dispatch,
		Authenticate: func(_ context.Context, req aaa.AuthRequest) (aaa.AuthResult, error) {
			switch req.Username {
			case "summaryonly":
				if req.Password == "pass" {
					return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1, Authorizer: restrictedAuthz}, nil
				}
			case "locked":
				if req.Password == "pass" {
					return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 2, Authorizer: noBGPAuthz}, nil
				}
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
		LocalUsers: func() ([]aaa.UserCredential, error) {
			return []aaa.UserCredential{
				{Name: "summaryonly", UserGeneration: 1},
				{Name: "locked", UserGeneration: 2},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}

	// 1. summaryonly can view /lg/peers (show bgp allowed); resolve cymru asn-name
	// is denied and degrades to bare ASNs without failing the page or warning.
	recPeers := httptest.NewRecorder()
	reqPeers := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/lg/peers?as=spoof", http.NoBody)
	reqPeers.RemoteAddr = "198.51.100.77:5555"
	reqPeers.Header.Set("Authorization", basicAuthHeader("summaryonly", "pass"))
	srv.server.Handler.ServeHTTP(recPeers, reqPeers)
	if recPeers.Code != http.StatusOK {
		t.Fatalf("summaryonly GET /lg/peers status = %d, want 200; body=%s", recPeers.Code, recPeers.Body.String())
	}
	if strings.Contains(recPeers.Body.String(), "Should Not Appear") {
		t.Fatalf("denied resolve cymru asn-name leaked org name into /lg/peers")
	}
	if !strings.Contains(recPeers.Body.String(), "65001") {
		t.Fatalf("/lg/peers missing bare ASN 65001 after AS-name denial")
	}
	if _, warned := asNameWarning(); warned {
		t.Fatalf("denied resolve cymru asn-name raised DNS resolver warning: %+v", report.Warnings())
	}
	if strings.Contains(logBuf.String(), asNameDoctorCode) {
		t.Fatalf("denied resolve cymru asn-name logged WARN: %s", logBuf.String())
	}
	mu.Lock()
	if lastCaller.Username != "summaryonly" || lastCaller.RemoteAddr != "198.51.100.77:5555" || lastCaller.Authorizer != restrictedAuthz || lastCtxCancelled {
		t.Fatalf("unexpected caller at dispatcher: %+v (cancelled=%v)", lastCaller, lastCtxCancelled)
	}
	mu.Unlock()

	// 2. summaryonly is denied RIB/ping routes with HTTP 403 across JSON, JSend, HTML, and HTMX.
	// Birdwatcher JSON:
	recBW := httptest.NewRecorder()
	reqBW := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/looking-glass/routes/peer/10.0.0.1", http.NoBody)
	reqBW.Header.Set("Authorization", basicAuthHeader("summaryonly", "pass"))
	srv.server.Handler.ServeHTTP(recBW, reqBW)
	if recBW.Code != http.StatusForbidden {
		t.Fatalf("denied Birdwatcher routes status = %d, want 403; body=%s", recBW.Code, recBW.Body.String())
	}
	var bwBody map[string]any
	if err := json.Unmarshal(recBW.Body.Bytes(), &bwBody); err != nil {
		t.Fatalf("denied Birdwatcher body not JSON: %v (%s)", err, recBW.Body.String())
	}
	if !strings.Contains(strings.ToLower(getStr(bwBody, "error")), "permission denied") {
		t.Fatalf("denied Birdwatcher error = %q, want permission denied", getStr(bwBody, "error"))
	}

	// RFC 8522 JSend:
	recRFC := httptest.NewRecorder()
	reqRFC := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.well-known/looking-glass/v1/ping/192.0.2.1", http.NoBody)
	reqRFC.Header.Set("Authorization", basicAuthHeader("summaryonly", "pass"))
	srv.server.Handler.ServeHTTP(recRFC, reqRFC)
	if recRFC.Code != http.StatusForbidden {
		t.Fatalf("denied RFC 8522 ping status = %d, want 403; body=%s", recRFC.Code, recRFC.Body.String())
	}
	rfcBody := decodeJSend(t, recRFC)
	assertJSendKeys(t, rfcBody, jsendError)
	if !strings.Contains(strings.ToLower(getStr(rfcBody, "message")), "permission denied") {
		t.Fatalf("denied RFC 8522 message = %q, want permission denied", getStr(rfcBody, "message"))
	}

	// HTML & HTMX routes return 403 (never 200 with empty tables).
	htmlDenied := []struct {
		method string
		target string
		form   string
		user   string
		htmx   bool
	}{
		{http.MethodGet, "/lg/peers", "", "locked", false},
		{http.MethodGet, "/lg/peers", "", "locked", true},
		{http.MethodPost, "/lg/search", "prefix=10.0.0.0/24", "summaryonly", false},
		{http.MethodGet, "/lg/peer/10.0.0.1", "", "summaryonly", false},
		{http.MethodGet, "/lg/peer/10.0.0.1/download", "", "summaryonly", false},
		{http.MethodGet, "/lg/route/detail?prefix=10.0.0.0/24&peer=10.0.0.1", "", "summaryonly", true},
		{http.MethodGet, "/lg/graph?prefix=10.0.0.0/24", "", "summaryonly", false},
	}
	for _, tc := range htmlDenied {
		var bodyReader io.Reader = http.NoBody
		if tc.form != "" {
			bodyReader = strings.NewReader(tc.form)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.target, bodyReader)
		if tc.form != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if tc.htmx {
			req.Header.Set("HX-Request", "true")
		}
		req.Header.Set("Authorization", basicAuthHeader(tc.user, "pass"))
		srv.server.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s (user=%s htmx=%v) status = %d, want 403; body=%s", tc.method, tc.target, tc.user, tc.htmx, rec.Code, rec.Body.String())
		}
		if tc.htmx && !strings.Contains(rec.Body.String(), `class="error-fragment"`) {
			t.Fatalf("HTMX 403 on %s missing error-fragment: %s", tc.target, rec.Body.String())
		}
	}

	// 3. SSE peerStreamBody emits an error row on RBAC denial.
	deniedCtx := withLGCallerContext(t.Context(), lgCallerContext{
		identity: plugin.CallerIdentity{
			Username:   "locked",
			RemoteAddr: "198.51.100.77:5555",
			Surface:    audit.LookingGlass,
			ReadOnly:   true,
			Authorizer: noBGPAuthz,
		},
	})
	sseHTML, err := srv.peerStreamBody(deniedCtx)
	if err != nil {
		t.Fatalf("peerStreamBody: %v", err)
	}
	if !strings.Contains(sseHTML, `class="stream-error"`) || !strings.Contains(strings.ToLower(sseHTML), "permission denied") {
		t.Fatalf("SSE denial row = %q, want stream-error naming permission denied", sseHTML)
	}

	// 4. Context cancellation reaches the dispatcher.
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	recCancel := httptest.NewRecorder()
	reqCancel := httptest.NewRequestWithContext(cancelCtx, http.MethodGet, "/api/looking-glass/protocols/bgp", http.NoBody)
	reqCancel.Header.Set("Authorization", basicAuthHeader("summaryonly", "pass"))
	srv.server.Handler.ServeHTTP(recCancel, reqCancel)
	mu.Lock()
	sawCancelled := lastCtxCancelled
	mu.Unlock()
	if !sawCancelled {
		t.Fatal("cancelled request context did not reach dispatcher")
	}
}

func TestLGEventsStreamEndsOnUserRemoval(t *testing.T) {
	// VALIDATES: AC-18 -- /lg/events SSE stream ends promptly without delivering
	// post-reload events when a local user is removed, has its UserGeneration
	// changed, or loses "looking-glass" from its login-service set; editing an
	// unrelated user keeps the stream alive; remote AAA users are never checked
	// against LocalUsers unless their LoginSet excludes "looking-glass".
	// PREVENTS: a removed/edited local user continuing to receive live BGP state
	// over an open SSE stream after reload.
	aaa.SetAcceptedLoginSets(map[string][]string{
		"lg-set": {loginServiceLG},
	})
	t.Cleanup(func() { aaa.SetAcceptedLoginSets(nil) })

	var usersMu sync.RWMutex
	liveUsers := []aaa.UserCredential{
		{Name: "alice", UserGeneration: 10, LoginSet: "lg-set"},
		{Name: "bob", UserGeneration: 20},
	}
	getUsers := func() ([]aaa.UserCredential, error) {
		usersMu.RLock()
		defer usersMu.RUnlock()
		return append([]aaa.UserCredential(nil), liveUsers...), nil
	}

	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
		AuthMode:    "user",
		Dispatch:    mockDispatch(),
		LocalUsers:  getUsers,
		RateLimiter: authlimit.NewDefault(),
		Authenticate: func(_ context.Context, req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "alice" && req.Password == "pass" {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 10, LoginSet: "lg-set"}, nil
			}
			if req.Username == "remoteop" && req.Password == "pass" {
				return aaa.AuthResult{Authenticated: true, Source: "radius", LoginSet: "lg-set"}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	})
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}
	srv.sseTickInterval = 30 * time.Millisecond
	srv.sseAuthCheckInterval = 15 * time.Millisecond

	// Log alice in to obtain a ze-lg-session cookie.
	form := url.Values{"username": {"alice"}, "password": {"pass"}}
	loginRec := httptest.NewRecorder()
	loginReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/lg/login", strings.NewReader(form.Encode()))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	srv.server.Handler.ServeHTTP(loginRec, loginReq)
	var cookieVal string
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == lgSessionCookieName {
			cookieVal = c.Value
		}
	}
	if cookieVal == "" {
		t.Fatal("expected ze-lg-session cookie from POST /lg/login")
	}

	// Open /lg/events SSE stream for alice in a goroutine.
	streamCtx, streamCancel := context.WithCancel(t.Context())
	defer streamCancel()
	sseRec := httptest.NewRecorder()
	sseReq := httptest.NewRequestWithContext(streamCtx, http.MethodGet, "/lg/events", http.NoBody)
	sseReq.AddCookie(&http.Cookie{Name: lgSessionCookieName, Value: cookieVal})

	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.server.Handler.ServeHTTP(sseRec, sseReq)
	}()

	// Editing unrelated user bob keeps alice's stream and session alive.
	time.Sleep(50 * time.Millisecond)
	usersMu.Lock()
	liveUsers = []aaa.UserCredential{
		{Name: "alice", UserGeneration: 10, LoginSet: "lg-set"},
		{Name: "bob", UserGeneration: 21},
	}
	usersMu.Unlock()

	select {
	case <-done:
		t.Fatal("editing unrelated user bob closed alice's SSE stream")
	case <-time.After(60 * time.Millisecond):
	}

	// Removing alice immediately ends the SSE stream and revokes the cookie.
	usersMu.Lock()
	liveUsers = []aaa.UserCredential{
		{Name: "bob", UserGeneration: 21},
	}
	usersMu.Unlock()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("removing local user alice did not close /lg/events SSE stream")
	}

	// Next HTTP request with alice's cookie is refused (303 to /lg/login).
	afterRec := httptest.NewRecorder()
	afterReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/lg/peers", http.NoBody)
	afterReq.AddCookie(&http.Cookie{Name: lgSessionCookieName, Value: cookieVal})
	srv.server.Handler.ServeHTTP(afterRec, afterReq)
	if afterRec.Code != http.StatusSeeOther {
		t.Fatalf("removed user cookie status = %d, want 303", afterRec.Code)
	}

	// Remote user SSE stream is NOT checked against LocalUsers, but ends when LoginSet excludes "looking-glass".
	remoteCtx, remoteCancel := context.WithCancel(t.Context())
	defer remoteCancel()
	remoteRec := httptest.NewRecorder()
	remoteReq := httptest.NewRequestWithContext(remoteCtx, http.MethodGet, "/lg/events", http.NoBody)
	remoteReq.Header.Set("Authorization", basicAuthHeader("remoteop", "pass"))

	remoteDone := make(chan struct{})
	go func() {
		defer close(remoteDone)
		srv.server.Handler.ServeHTTP(remoteRec, remoteReq)
	}()

	// Even though remoteop is NOT in LocalUsers (and LocalUsers now lacks alice too), stream stays alive.
	select {
	case <-remoteDone:
		t.Fatal("remote AAA user's SSE stream closed despite not being local-anchored")
	case <-time.After(60 * time.Millisecond):
	}

	// Updating LoginSet to exclude "looking-glass" closes the remote stream promptly.
	aaa.SetAcceptedLoginSets(map[string][]string{
		"lg-set": {"ssh"},
	})
	select {
	case <-remoteDone:
	case <-time.After(2 * time.Second):
		t.Fatal("removing looking-glass from LoginSet did not close remote user's SSE stream")
	}
}

// TestLGLoginRedirectStaysOnOrigin proves a successful POST /lg/login never
// redirects off-site, whatever return_to the form carries.
//
// VALIDATES: return_to values that a browser reads as "//evil.example" once it
// drops a tab, or once http.Redirect's path.Clean leaves "/\", fall back to
// /lg/peers on both the 303 Location and the htmx HX-Redirect answer, as do
// values carrying CR, LF or DEL, while a legitimate path with a query is kept.
// PREVENTS: the open redirect of CodeQL go/unvalidated-url-redirection alert
// 571, where return_to=/%09/evil.example passed the same-origin check (it read
// only the first two bytes), url.Parse refused the tab so http.Redirect emitted
// it uncleaned, and the browser stripped the tab and left "//evil.example".
func TestLGLoginRedirectStaysOnOrigin(t *testing.T) {
	bindTestLGMetrics(t)
	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
		AuthMode:    "user",
		Dispatch:    mockDispatch(),
		Authenticate: func(_ context.Context, req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "alice" && req.Password == "correct-pw" {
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

	// encoded is the return_to field exactly as it travels in the form body.
	cases := []struct {
		name    string
		encoded string
		want    string
	}{
		{"tab after leading slash", "/%09/evil.example", lgDefaultReturnTo},
		{"newline after leading slash", "/%0A/evil.example", lgDefaultReturnTo},
		{"carriage return after leading slash", "/%0D/evil.example", lgDefaultReturnTo},
		{"DEL byte", "/%7F/evil.example", lgDefaultReturnTo},
		{"dot then backslash", "/./%5Cevil.example", lgDefaultReturnTo},
		{"dot-dot then backslash", "/lg/../%5Cevil.example", lgDefaultReturnTo},
		{"legitimate path with query kept", "/lg/search?prefix=10.0.0.0%2F24", "/lg/search?prefix=10.0.0.0/24"},
	}
	for _, tc := range cases {
		for _, htmx := range []bool{false, true} {
			name := tc.name
			if htmx {
				name = "htmx " + tc.name
			}
			t.Run(name, func(t *testing.T) {
				body := "username=alice&password=correct-pw&return_to=" + tc.encoded
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/lg/login", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.RemoteAddr = "198.51.100.40:4000"
				if htmx {
					req.Header.Set("HX-Request", "true")
				}
				rec := httptest.NewRecorder()
				srv.server.Handler.ServeHTTP(rec, req)

				if htmx {
					if rec.Code != http.StatusOK {
						t.Fatalf("htmx POST /lg/login status = %d, want 200", rec.Code)
					}
					if got := rec.Header().Get("HX-Redirect"); got != tc.want {
						t.Fatalf("HX-Redirect = %q, want %q", got, tc.want)
					}
					return
				}
				if rec.Code != http.StatusSeeOther {
					t.Fatalf("POST /lg/login status = %d, want 303", rec.Code)
				}
				if got := rec.Header().Get("Location"); got != tc.want {
					t.Fatalf("Location = %q, want %q", got, tc.want)
				}
			})
		}
	}
}
