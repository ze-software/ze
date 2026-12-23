// Design: docs/architecture/api/architecture.md -- gNMI authentication, rate limiting, and audit unit tests
// Related: auth.go -- checkAuth, checkUserAuth, checkSecretAuth
// Related: metrics.go -- ze_gnmi_login_refused_total

package gnmi

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/metrics"
)

type stubAuthenticator struct {
	mu       sync.Mutex
	requests []aaa.AuthRequest
	fn       func(aaa.AuthRequest) (aaa.AuthResult, error)
}

func (a *stubAuthenticator) Authenticate(req aaa.AuthRequest) (aaa.AuthResult, error) {
	a.mu.Lock()
	a.requests = append(a.requests, req)
	fn := a.fn
	a.mu.Unlock()
	if fn == nil {
		return aaa.AuthResult{}, aaa.ErrAuthRejected
	}
	return fn(req)
}

func (a *stubAuthenticator) callCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.requests)
}

func (a *stubAuthenticator) lastRequest() aaa.AuthRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.requests) == 0 {
		return aaa.AuthRequest{}
	}
	return a.requests[len(a.requests)-1]
}

type stubAuthorizer struct {
	name    string
	mu      sync.Mutex
	calls   []authzCall
	allowFn func(username, remoteAddr, command string, isReadOnly bool) bool
}

type authzCall struct {
	username   string
	remoteAddr string
	command    string
	isReadOnly bool
}

func (a *stubAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	a.mu.Lock()
	a.calls = append(a.calls, authzCall{
		username:   username,
		remoteAddr: remoteAddr,
		command:    command,
		isReadOnly: isReadOnly,
	})
	fn := a.allowFn
	a.mu.Unlock()
	if fn == nil {
		return true
	}
	return fn(username, remoteAddr, command, isReadOnly)
}

func (a *stubAuthorizer) recordedCalls() []authzCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]authzCall(nil), a.calls...)
}

func ctxWithPeer(ctx context.Context, ip string, port int) context.Context {
	return peer.NewContext(ctx, &peer.Peer{
		Addr: &net.TCPAddr{IP: net.ParseIP(ip), Port: port},
	})
}

func counterVecValue(t *testing.T, reg *metrics.PrometheusRegistry, metricName, labelKey, labelVal string) float64 {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
	reg.Handler().ServeHTTP(rec, req)
	text := rec.Body.String()
	prefix := metricName + `{` + labelKey + `="` + labelVal + `"} `
	for line := range strings.SplitSeq(text, "\n") {
		rest, ok := strings.CutPrefix(line, prefix)
		if !ok {
			continue
		}
		var val float64
		for _, ch := range strings.TrimSpace(rest) {
			if ch >= '0' && ch <= '9' {
				val = val*10 + float64(ch-'0')
			}
		}
		return val
	}
	return 0
}

// VALIDATES: AC-1, AC-10, AC-22 -- auth-mode user reads single non-empty
// lowercase username and password metadata, calls the AAA chain with
// Service="gnmi", propagates the returned Authorizer (external authorizer and
// generation-bound recovery grant) into callerContext, refuses malformed or
// invalid credentials with one uniform Unauthenticated message, audits failures
// under audit.GNMI without password bytes, and increments
// ze_gnmi_login_refused_total{reason="credential"}.
// PREVENTS: user enumeration via differing refusal messages, password leaks in
// audit entries, or dropping the per-login Authorizer/UserGeneration metadata.
func TestGNMIUserLoginReadsUsernameAndPasswordMetadata(t *testing.T) {
	recorder, err := audit.NewMemory(100)
	if err != nil {
		t.Fatalf("create audit memory: %v", err)
	}
	reg := metrics.NewPrometheusRegistry()

	extAuthz := &stubAuthorizer{name: "tacacs-external"}
	recoveryAuthz := &stubAuthorizer{name: "local-recovery"}
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			switch req.Username {
			case "alice":
				if req.Password != "correct-pass" {
					return aaa.AuthResult{}, aaa.ErrAuthRejected
				}
				return aaa.AuthResult{
					Authenticated: true,
					Source:        "tacacs",
					LoginSet:      "ops",
					Authorizer:    extAuthz,
				}, nil
			case "breakglass":
				if req.Password != "recovery-pass" {
					return aaa.AuthResult{}, aaa.ErrAuthRejected
				}
				return aaa.AuthResult{
					Authenticated:  true,
					Source:         aaa.SourceLocal,
					Profiles:       []string{aaa.ReservedRecoveryProfile},
					UserGeneration: 7,
					Authorizer:     recoveryAuthz,
				}, nil
			default:
				return aaa.AuthResult{}, aaa.ErrAuthRejected
			}
		},
	}

	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
		AuditRecorder: recorder,
		RateLimiter:   authlimit.New(50, time.Minute, 128),
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
	srv.SetMetricsRegistry(reg)

	// 1. Valid remote login propagates external authorizer, source, and LoginSet.
	aliceCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "alice", "password", "correct-pass")), "192.0.2.10", 41234)
	authedCtx, err := srv.checkAuth(aliceCtx)
	if err != nil {
		t.Fatalf("valid alice checkAuth failed: %v", err)
	}
	lastReq := auth.lastRequest()
	if lastReq.Service != loginServiceGNMI {
		t.Errorf("AuthRequest.Service = %q, want %q", lastReq.Service, loginServiceGNMI)
	}
	if lastReq.RemoteAddr != "192.0.2.10:41234" {
		t.Errorf("AuthRequest.RemoteAddr = %q, want 192.0.2.10:41234", lastReq.RemoteAddr)
	}
	if lastReq.Local {
		t.Error("AuthRequest.Local = true, want false (fail-closed remote classification)")
	}
	cc, ok := callerFromContext(authedCtx)
	if !ok {
		t.Fatal("authenticated context missing callerContext")
	}
	if cc.Caller.Username != "alice" || cc.Caller.Surface != audit.GNMI || cc.Caller.ReadOnly {
		t.Errorf("unexpected caller identity: %+v", cc.Caller)
	}
	if cc.Caller.Authorizer != extAuthz {
		t.Errorf("caller Authorizer = %v, want exact login Authorizer %v", cc.Caller.Authorizer, extAuthz)
	}
	if cc.AuthSource != "tacacs" || cc.LoginSet != "ops" || cc.IsRecovery {
		t.Errorf("unexpected callerContext metadata: %+v", cc)
	}

	// 2. Valid local recovery login preserves UserGeneration, IsRecovery, and recovery Authorizer.
	recCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "breakglass", "password", "recovery-pass")), "192.0.2.10", 41235)
	recAuthedCtx, err := srv.checkAuth(recCtx)
	if err != nil {
		t.Fatalf("valid recovery checkAuth failed: %v", err)
	}
	recCC, ok := callerFromContext(recAuthedCtx)
	if !ok {
		t.Fatal("recovery context missing callerContext")
	}
	if recCC.AuthSource != aaa.SourceLocal || recCC.UserGeneration != 7 || !recCC.IsRecovery {
		t.Errorf("unexpected recovery callerContext: %+v", recCC)
	}
	if recCC.Caller.Authorizer != recoveryAuthz {
		t.Errorf("recovery Authorizer = %v, want %v", recCC.Caller.Authorizer, recoveryAuthz)
	}

	// 3. All invalid/missing/malformed/wrong/unknown/excluded cases return ONE identical message.
	const secretAttempt = "wrong-secret-must-not-leak-99"
	refusedCases := []struct {
		name      string
		ctx       context.Context
		wantActor string
	}{
		{"no metadata", ctxWithPeer(t.Context(), "192.0.2.11", 50001), ""},
		{"missing username", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("password", secretAttempt)), "192.0.2.11", 50002), ""},
		{"empty username", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("username", "", "password", secretAttempt)), "192.0.2.11", 50003), ""},
		{"missing password", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("username", "alice")), "192.0.2.11", 50004), "alice"},
		{"empty password", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("username", "alice", "password", "")), "192.0.2.11", 50005), "alice"},
		{"multi-valued username", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("username", "alice", "username", "bob", "password", secretAttempt)), "192.0.2.11", 50006), ""},
		{"multi-valued password", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("username", "alice", "password", secretAttempt, "password", "two")), "192.0.2.11", 50007), "alice"},
		{"wrong password", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("username", "alice", "password", secretAttempt)), "192.0.2.11", 50008), "alice"},
		{"unknown user", ctxWithPeer(metadata.NewIncomingContext(t.Context(), metadata.Pairs("username", "ghost", "password", secretAttempt)), "192.0.2.11", 50009), "ghost"},
	}

	var firstMsg string
	for _, tc := range refusedCases {
		t.Run(tc.name, func(t *testing.T) {
			_, authErr := srv.checkAuth(tc.ctx)
			st, isStatus := status.FromError(authErr)
			if !isStatus || st.Code() != codes.Unauthenticated {
				t.Fatalf("checkAuth = %v, want Unauthenticated", authErr)
			}
			if firstMsg == "" {
				firstMsg = st.Message()
			} else if st.Message() != firstMsg {
				t.Errorf("refusal message %q differs from uniform message %q", st.Message(), firstMsg)
			}
			if strings.Contains(st.Message(), secretAttempt) {
				t.Errorf("refusal message leaked password: %q", st.Message())
			}
		})
	}

	entries := recorder.Query(audit.Filter{Action: audit.ActionAuthFail})
	if len(entries) != len(refusedCases) {
		t.Fatalf("audit auth-fail count = %d, want %d", len(entries), len(refusedCases))
	}
	for i, entry := range entries {
		if entry.Surface != audit.GNMI {
			t.Errorf("entry[%d].Surface = %q, want %q", i, entry.Surface, audit.GNMI)
		}
		if entry.Outcome != audit.OutcomeDenied {
			t.Errorf("entry[%d].Outcome = %q, want %q", i, entry.Outcome, audit.OutcomeDenied)
		}
		if strings.Contains(entry.Actor, secretAttempt) || strings.Contains(entry.Detail, secretAttempt) {
			t.Errorf("entry[%d] leaked password bytes: %+v", i, entry)
		}
	}

	gotMetric := counterVecValue(t, reg, "ze_gnmi_login_refused_total", "reason", loginRefusedReasonCredential)
	if gotMetric != float64(len(refusedCases)) {
		t.Errorf("ze_gnmi_login_refused_total{reason=credential} = %v, want %d", gotMetric, len(refusedCases))
	}
}

// VALIDATES: AC-2 -- auth-mode user ALWAYS invokes the AAA chain closure when
// given a non-empty unknown username and password so LocalAuthenticator executes
// its dummy bcrypt comparison and prevents user-existence timing leaks.
// PREVENTS: short-circuiting unknown usernames before the AAA chain.
func TestGNMIUserLoginAlwaysCallsTheChain(t *testing.T) {
	auth := &stubAuthenticator{
		fn: func(_ aaa.AuthRequest) (aaa.AuthResult, error) {
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}
	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)

	unknownCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "no-such-user", "password", "any-pass")), "192.0.2.20", 42000)
	_, err := srv.checkAuth(unknownCtx)
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("checkAuth(unknown) code = %v, want Unauthenticated", status.Code(err))
	}
	if auth.callCount() != 1 {
		t.Fatalf("AAA chain call count = %d, want 1", auth.callCount())
	}
	if got := auth.lastRequest(); got.Username != "no-such-user" || got.Service != loginServiceGNMI {
		t.Errorf("AAA chain request = %+v, want username=no-such-user service=gnmi", got)
	}
}

// VALIDATES: AC-1, AC-6, AC-8 -- fail closed with codes.Unauthenticated when
// AuthMode is user with nil Authenticator, when AuthMode is empty or
// unrecognized, or when AuthMode is secret with an empty Secret. Serve opens no
// listener in the last three, and the login check still refuses on its own.
// PREVENTS: a wiring omission silently admitting unauthenticated gNMI callers.
func TestGNMIRefusesWhenNoChainIsInstalled(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		md   metadata.MD
		// served is true when Serve opens the listener, so the RPC arrives over it.
		served bool
	}{
		{
			name:   "user mode with nil authenticator",
			cfg:    Config{ListenAddr: "127.0.0.1:0", AuthMode: zeconfig.GNMIAuthModeUser},
			md:     metadata.Pairs("username", "alice", "password", "pass"),
			served: true,
		},
		{
			name: "empty auth-mode",
			cfg:  Config{ListenAddr: "127.0.0.1:0"},
			md:   metadata.Pairs("username", "alice", "password", "pass"),
		},
		{
			name: "unrecognized auth-mode",
			cfg:  Config{ListenAddr: "127.0.0.1:0", AuthMode: "legacy"},
			md:   metadata.Pairs("authorization", "Bearer secret"),
		},
		{
			name: "secret mode with empty secret",
			cfg:  Config{ListenAddr: "127.0.0.1:0", AuthMode: zeconfig.GNMIAuthModeSecret},
			md:   metadata.Pairs("authorization", "Bearer "),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder, err := audit.NewMemory(100)
			if err != nil {
				t.Fatalf("create audit log: %v", err)
			}
			reg := metrics.NewPrometheusRegistry()
			tc.cfg.AuditRecorder = recorder
			srv := NewServer(tc.cfg, treeFunc(zeconfig.NewTree()), nil, nil, nil)
			srv.SetMetricsRegistry(reg)
			var rpcErr error
			if tc.served {
				startTestServer(t, srv)
				client := dialTestServer(t, srv.Address())
				ctx := metadata.NewOutgoingContext(t.Context(), tc.md)
				_, rpcErr = client.Capabilities(ctx, &gpb.CapabilityRequest{})
			} else {
				serveErr := srv.Serve(t.Context())
				if serveErr == nil || !strings.Contains(serveErr.Error(), "without authentication") {
					t.Fatalf("Serve = %v, want a refusal to start without authentication", serveErr)
				}
				if addr := srv.Address(); addr != "" {
					t.Fatalf("the refused server listens on %s", addr)
				}
				_, rpcErr = srv.checkAuth(ctxWithPeer(metadata.NewIncomingContext(t.Context(), tc.md), "192.0.2.21", 42001))
			}
			if status.Code(rpcErr) != codes.Unauthenticated {
				t.Fatalf("login code = %v (%v), want Unauthenticated", status.Code(rpcErr), rpcErr)
			}
			if fails := recorder.Query(audit.Filter{Action: audit.ActionAuthFail}); len(fails) != 1 {
				t.Errorf("audit auth-fail count = %d, want 1", len(fails))
			}
			if got := counterVecValue(t, reg, "ze_gnmi_login_refused_total", "reason", loginRefusedReasonCredential); got != 1 {
				t.Errorf("ze_gnmi_login_refused_total{reason=credential} = %v, want 1", got)
			}
		})
	}
}

// VALIDATES: AC-6 -- auth-mode secret accepts Bearer <secret> (case-insensitive
// scheme) and binds aaa.ReservedSharedAPIUsername with ReadOnly=false and the
// configured Authorizer, while rejecting username/password metadata alone.
// PREVENTS: secret-mode requests accepting user metadata or carrying a wrong
// caller identity.
func TestGNMISecretModeUsesSharedAPIIdentity(t *testing.T) {
	recorder, err := audit.NewMemory(100)
	if err != nil {
		t.Fatalf("create audit log: %v", err)
	}
	sharedAuthz := &stubAuthorizer{name: "shared-authz"}
	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeSecret,
		Secret:        "top-secret-value",
		Authorizer:    sharedAuthz,
		AuditRecorder: recorder,
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)

	// Case-insensitive Bearer scheme succeeds with ReservedSharedAPIUsername.
	for _, header := range []string{"Bearer top-secret-value", "bearer top-secret-value", "BEARER top-secret-value"} {
		ctx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
			metadata.Pairs("authorization", header)), "192.0.2.30", 51000)
		authedCtx, authErr := srv.checkAuth(ctx)
		if authErr != nil {
			t.Fatalf("header %q refused: %v", header, authErr)
		}
		cc, ok := callerFromContext(authedCtx)
		if !ok {
			t.Fatalf("header %q missing callerContext", header)
		}
		if cc.Caller.Username != aaa.ReservedSharedAPIUsername {
			t.Errorf("Username = %q, want %q", cc.Caller.Username, aaa.ReservedSharedAPIUsername)
		}
		if cc.Caller.Surface != audit.GNMI || cc.Caller.ReadOnly {
			t.Errorf("unexpected caller identity: %+v", cc.Caller)
		}
		if cc.Caller.Authorizer != sharedAuthz {
			t.Errorf("Authorizer = %v, want %v", cc.Caller.Authorizer, sharedAuthz)
		}
	}

	// username/password metadata alone in secret mode is refused.
	userOnlyCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "alice", "password", "top-secret-value")), "192.0.2.30", 51001)
	if _, authErr := srv.checkAuth(userOnlyCtx); status.Code(authErr) != codes.Unauthenticated {
		t.Fatalf("username/password in secret mode = %v, want Unauthenticated", authErr)
	}
	if fails := recorder.Query(audit.Filter{Action: audit.ActionAuthFail}); len(fails) != 1 {
		t.Errorf("audit auth-fail count = %d, want 1", len(fails))
	}
}

// VALIDATES: AC-13, AC-22 -- after authlimit.DefaultMaxFailures (10) refused
// logins from one remote IP within DefaultWindow, the 11th attempt is rejected
// BEFORE calling the AAA chain with codes.ResourceExhausted and increments
// ze_gnmi_login_refused_total{reason="limit"}, while another remote IP and
// successful logins are unaffected.
// PREVENTS: online password guessing exhausting bcrypt CPU on gNMI.
func TestGNMIRefusedLoginRateLimit(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	var chainCalls atomic.Int64
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			chainCalls.Add(1)
			if req.Username == "alice" && req.Password == "good-pass" {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}

	current := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
		RateLimiter:   authlimit.NewDefault(),
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
	srv.SetMetricsRegistry(reg)
	srv.now = func() time.Time { return current }

	// Successful logins do not consume failure budget.
	for i := range 15 {
		goodCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
			metadata.Pairs("username", "alice", "password", "good-pass")), "192.0.2.50", 30000+i)
		if _, err := srv.checkAuth(goodCtx); err != nil {
			t.Fatalf("valid login %d failed: %v", i, err)
		}
	}
	chainCalls.Store(0)

	// 10 refused logins from 192.0.2.50 across distinct ephemeral source ports.
	for i := range authlimit.DefaultMaxFailures {
		badCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
			metadata.Pairs("username", "alice", "password", "bad-pass")), "192.0.2.50", 40000+i)
		_, err := srv.checkAuth(badCtx)
		if status.Code(err) != codes.Unauthenticated {
			t.Fatalf("attempt %d code = %v, want Unauthenticated", i+1, status.Code(err))
		}
	}
	if got := chainCalls.Load(); got != int64(authlimit.DefaultMaxFailures) {
		t.Fatalf("chain calls after 10 failures = %d, want %d", got, authlimit.DefaultMaxFailures)
	}

	// 11th attempt from same IP is rate-limited BEFORE calling the chain.
	blockedCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "alice", "password", "good-pass")), "192.0.2.50", 49999)
	_, blockedErr := srv.checkAuth(blockedCtx)
	if status.Code(blockedErr) != codes.ResourceExhausted {
		t.Fatalf("11th attempt code = %v (%v), want ResourceExhausted", status.Code(blockedErr), blockedErr)
	}
	if got := chainCalls.Load(); got != int64(authlimit.DefaultMaxFailures) {
		t.Fatalf("rate-limited request still invoked AAA chain: calls = %d, want %d", got, authlimit.DefaultMaxFailures)
	}
	if got := counterVecValue(t, reg, "ze_gnmi_login_refused_total", "reason", loginRefusedReasonLimit); got != 1 {
		t.Errorf("ze_gnmi_login_refused_total{reason=limit} = %v, want 1", got)
	}

	// Another remote IP is unaffected.
	otherIPCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "alice", "password", "good-pass")), "192.0.2.51", 40001)
	if _, err := srv.checkAuth(otherIPCtx); err != nil {
		t.Fatalf("other IP login failed: %v", err)
	}

	// After the window expires, the first IP can authenticate again.
	current = current.Add(authlimit.DefaultWindow)
	recoveredCtx := ctxWithPeer(metadata.NewIncomingContext(t.Context(),
		metadata.Pairs("username", "alice", "password", "good-pass")), "192.0.2.50", 50000)
	if _, err := srv.checkAuth(recoveredCtx); err != nil {
		t.Fatalf("login after window expiry failed: %v", err)
	}
}
