// Design: docs/architecture/api/architecture.md -- OpenConfig gNMI Authentication conformance tests
// Related: auth.go -- checkUserAuth, extractUserMetadata, authorizeConfigRead, authStreamInterceptor
// Related: set.go -- Set write authorization via api.AuthorizeConfigWrite

package gnmi

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
)

func dialTLSTestServer(t *testing.T, addr, certFile string) gpb.GNMIClient {
	t.Helper()
	pemBytes, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatalf("read test cert %s: %v", certFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		t.Fatalf("append test cert %s to pool", certFile)
	}
	creds := credentials.NewTLS(&tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	})
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(creds))
	if err != nil {
		t.Fatalf("dial TLS gNMI server %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return gpb.NewGNMIClient(conn)
}

// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-4 positive -- auth-mode user accepts valid username and password gRPC metadata on Capabilities and passes them to the AAA authenticator.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-4 negative -- auth-mode user rejects missing, empty, or invalid username and password gRPC metadata on Capabilities with codes.Unauthenticated.
func TestOpenConfigGNMIAuthUsernamePassword(t *testing.T) {
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "alice" && req.Password == "correct-pass" {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}
	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
	startTestServer(t, srv)
	client := dialTestServer(t, srv.Address())

	validCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "alice", "password", "correct-pass")
	if _, err := client.Capabilities(validCtx, &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("valid username/password Capabilities failed: %v", err)
	}
	if req := auth.lastRequest(); req.Username != "alice" || req.Password != "correct-pass" {
		t.Errorf("authenticator received %+v, want alice/correct-pass", req)
	}

	refused := []metadata.MD{
		nil,
		metadata.Pairs("username", "alice", "password", ""),
		metadata.Pairs("username", "alice", "password", "wrong-pass"),
	}
	for i, md := range refused {
		ctx := t.Context()
		if md != nil {
			ctx = metadata.NewOutgoingContext(ctx, md)
		}
		if _, err := client.Capabilities(ctx, &gpb.CapabilityRequest{}); status.Code(err) != codes.Unauthenticated {
			t.Errorf("case %d Capabilities code = %v (%v), want Unauthenticated", i, status.Code(err), err)
		}
	}
}

// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-5 positive -- auth-mode user passes the authenticated caller username to the AAA Authorizer for Get and permits the read when authorized.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-5 negative -- when the AAA Authorizer denies show config running for that username, Get returns codes.PermissionDenied without reading the config tree.
func TestOpenConfigGNMIAuthUsernameAuthorizesOperations(t *testing.T) {
	tree := zeconfig.NewTree()
	bgp := zeconfig.NewTree()
	bgp.Set("router-id", "192.0.2.10")
	tree.SetContainer("bgp", bgp)

	var reads atomic.Int64
	countingTree := func() *zeconfig.Tree {
		reads.Add(1)
		return tree
	}

	allowAuthz := &stubAuthorizer{
		allowFn: func(username, _, command string, isReadOnly bool) bool {
			return username == "ops" && command == api.CommandShowConfigRunning && isReadOnly
		},
	}
	denyAuthz := &stubAuthorizer{
		allowFn: func(_, _, _ string, _ bool) bool {
			return false
		},
	}
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "ops" {
				return aaa.AuthResult{Authenticated: true, Source: "tacacs", Authorizer: allowAuthz}, nil
			}
			return aaa.AuthResult{Authenticated: true, Source: "tacacs", Authorizer: denyAuthz}, nil
		},
	}

	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
	}, countingTree, nil, nil, nil)
	startTestServer(t, srv)
	client := dialTestServer(t, srv.Address())
	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}

	deniedCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "guest", "password", "pass")
	if _, err := client.Get(deniedCtx, &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("denied Get code = %v (%v), want PermissionDenied", status.Code(err), err)
	}
	if reads.Load() != 0 {
		t.Fatalf("denied Get read config tree %d times, want 0", reads.Load())
	}
	if calls := denyAuthz.recordedCalls(); len(calls) != 1 || calls[0].username != "guest" {
		t.Errorf("denyAuthz calls = %+v, want single call for guest", calls)
	}

	allowedCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "ops", "password", "pass")
	resp, err := client.Get(allowedCtx, &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}})
	if err != nil {
		t.Fatalf("authorized Get failed: %v", err)
	}
	if got := resp.GetNotification()[0].GetUpdate()[0].GetVal().GetStringVal(); got != "192.0.2.10" {
		t.Errorf("Get router-id = %q, want 192.0.2.10", got)
	}
	if calls := allowAuthz.recordedCalls(); len(calls) != 1 || calls[0].username != "ops" {
		t.Errorf("allowAuthz calls = %+v, want single call for ops", calls)
	}
}

// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-17 positive -- over a TLS 1.2+ gNMI channel, Get and Set carrying username and password in each RPC's gRPC metadata authenticate and execute.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-17 negative -- over that same TLS 1.2+ gNMI channel, a Get or Set RPC omitting username and password metadata is rejected with codes.Unauthenticated.
func TestOpenConfigGNMIAuthEncryptedConfigMetadata(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "gnmi")

	tree := zeconfig.NewTree()
	bgp := zeconfig.NewTree()
	bgp.Set("router-id", "192.0.2.20")
	tree.SetContainer("bgp", bgp)

	editor := &configSessionEditor{values: make(map[string]string)}
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return editor, nil
	})
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "alice" && req.Password == "tls-pass" {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}

	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: auth,
	}, treeFunc(tree), sessions, nil, nil)
	startTestServer(t, srv)
	client := dialTLSTestServer(t, srv.Address(), certFile)

	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}
	authedCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "alice", "password", "tls-pass")

	if _, err := client.Get(authedCtx, &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}); err != nil {
		t.Fatalf("TLS authenticated Get failed: %v", err)
	}
	setReq := &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: routerIDPath,
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: "10.0.0.20"}},
		}},
	}
	if _, err := client.Set(authedCtx, setReq); err != nil {
		t.Fatalf("TLS authenticated Set failed: %v", err)
	}

	// Same TLS connection, RPCs without per-message metadata are rejected.
	if _, err := client.Get(t.Context(), &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("TLS unauthenticated Get code = %v (%v), want Unauthenticated", status.Code(err), err)
	}
	if _, err := client.Set(t.Context(), setReq); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("TLS unauthenticated Set code = %v (%v), want Unauthenticated", status.Code(err), err)
	}
}

// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-18 positive -- a user with read-write config permissions commits a Set configuration change.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-18 negative -- a read-only user (allowed show config running, denied config write permissions) is refused Set with codes.PermissionDenied without opening a config session.
func TestOpenConfigGNMIAuthConfigChangesRequireReadWrite(t *testing.T) {
	var enterCalls atomic.Int64
	editor := &configSessionEditor{values: make(map[string]string)}
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		enterCalls.Add(1)
		return editor, nil
	})

	roAuthz := &stubAuthorizer{
		allowFn: func(_, _, command string, isReadOnly bool) bool {
			return isReadOnly && command == api.CommandShowConfigRunning
		},
	}
	rwAuthz := &stubAuthorizer{
		allowFn: func(_, _, _ string, _ bool) bool {
			return true
		},
	}
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "writer" {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1, Authorizer: rwAuthz}, nil
			}
			return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1, Authorizer: roAuthz}, nil
		},
	}

	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
	}, treeFunc(zeconfig.NewTree()), sessions, nil, nil)
	startTestServer(t, srv)
	client := dialTestServer(t, srv.Address())

	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}
	setReq := &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: routerIDPath,
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: "10.0.0.30"}},
		}},
	}

	roCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "viewer", "password", "pass")
	if _, err := client.Set(roCtx, setReq); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("read-only user Set code = %v (%v), want PermissionDenied", status.Code(err), err)
	}
	if enterCalls.Load() != 0 {
		t.Fatalf("read-only Set called Sessions.Enter %d times, want 0", enterCalls.Load())
	}

	rwCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "writer", "password", "pass")
	if _, err := client.Set(rwCtx, setReq); err != nil {
		t.Fatalf("read-write user Set failed: %v", err)
	}
	if !strings.Contains(editor.committedContent, "bgp.router-id = 10.0.0.30") {
		t.Fatalf("committed content %q missing expected update", editor.committedContent)
	}
}

// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-19 positive -- Set authenticates credentials via AAA and checks every required plugin.ConfigAuth* operation against the AAA-returned Authorizer before committing.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-19 negative -- when the AAA-returned Authorizer denies a required config write operation (config commit), Set returns codes.PermissionDenied without entering a config session or committing.
func TestOpenConfigGNMIAuthSetAuthorizesViaAAA(t *testing.T) {
	var enterCalls atomic.Int64
	editor := &configSessionEditor{values: make(map[string]string)}
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		enterCalls.Add(1)
		return editor, nil
	})

	allowAll := &stubAuthorizer{allowFn: func(_, _, _ string, _ bool) bool { return true }}
	denyCommit := &stubAuthorizer{
		allowFn: func(_, _, command string, _ bool) bool {
			return command != plugin.ConfigAuthCommit
		},
	}
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "committer" {
				return aaa.AuthResult{Authenticated: true, Source: "tacacs", Authorizer: allowAll}, nil
			}
			return aaa.AuthResult{Authenticated: true, Source: "tacacs", Authorizer: denyCommit}, nil
		},
	}

	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
	}, treeFunc(zeconfig.NewTree()), sessions, nil, nil)
	startTestServer(t, srv)
	client := dialTestServer(t, srv.Address())

	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}
	setReq := &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: routerIDPath,
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: "10.0.0.40"}},
		}},
	}

	deniedCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "drafter", "password", "pass")
	if _, err := client.Set(deniedCtx, setReq); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("commit-denied Set code = %v (%v), want PermissionDenied", status.Code(err), err)
	}
	if enterCalls.Load() != 0 {
		t.Fatalf("denied Set opened %d sessions, want 0", enterCalls.Load())
	}

	allowedCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "committer", "password", "pass")
	if _, err := client.Set(allowedCtx, setReq); err != nil {
		t.Fatalf("AAA-authorized Set failed: %v", err)
	}
	var ops []string
	for _, call := range allowAll.recordedCalls() {
		ops = append(ops, call.command)
	}
	wantOps := []string{plugin.ConfigAuthEdit, plugin.ConfigAuthSet, plugin.ConfigAuthCommit}
	if !slices.Equal(ops, wantOps) {
		t.Errorf("AAA authorized ops = %v, want %v", ops, wantOps)
	}
}

// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-20 positive -- gNMI issues Service="gnmi" requests to the configured AAA ChainAuthenticator, dispatching to the primary backend and falling through to the secondary backend only on transport error.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-20 negative -- when the configured primary AAA backend explicitly rejects credentials with ErrAuthRejected, the chain stops without querying the secondary backend and gNMI returns codes.Unauthenticated.
func TestOpenConfigGNMIAuthUsesLocalAAAConfig(t *testing.T) {
	var primaryReject atomic.Bool
	primary := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if primaryReject.Load() {
				return aaa.AuthResult{}, aaa.ErrAuthRejected
			}
			return aaa.AuthResult{}, errors.New("tacacs server unreachable")
		},
	}
	secondary := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "alice" && req.Password == "local-pass" {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}
	chain := &aaa.ChainAuthenticator{
		Backends: []aaa.Authenticator{primary, secondary},
	}

	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: chain,
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
	startTestServer(t, srv)
	client := dialTestServer(t, srv.Address())

	ctx := metadata.AppendToOutgoingContext(t.Context(), "username", "alice", "password", "local-pass")

	// Primary unreachable -> chain falls through to configured secondary backend with Service="gnmi".
	if _, err := client.Capabilities(ctx, &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("fallback Capabilities failed: %v", err)
	}
	if primary.callCount() != 1 || secondary.callCount() != 1 {
		t.Fatalf("backend calls = (primary=%d, secondary=%d), want (1, 1)", primary.callCount(), secondary.callCount())
	}
	if primary.lastRequest().Service != loginServiceGNMI || secondary.lastRequest().Service != loginServiceGNMI {
		t.Errorf("services = (%q, %q), want both %q", primary.lastRequest().Service, secondary.lastRequest().Service, loginServiceGNMI)
	}

	// Primary explicit reject -> chain stops without calling secondary.
	primaryReject.Store(true)
	if _, err := client.Capabilities(ctx, &gpb.CapabilityRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("primary-rejected Capabilities code = %v (%v), want Unauthenticated", status.Code(err), err)
	}
	if primary.callCount() != 2 || secondary.callCount() != 1 {
		t.Errorf("after explicit reject backend calls = (primary=%d, secondary=%d), want (2, 1)", primary.callCount(), secondary.callCount())
	}
}

// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-23 positive -- Subscribe RPCs carrying valid username and password metadata authenticate via authStreamInterceptor and deliver notifications.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-23 negative -- Subscribe RPCs with missing or wrong username and password metadata are rejected with codes.Unauthenticated without delivering notifications.
func TestOpenConfigGNMIAuthSubscribeRequiresMetadata(t *testing.T) {
	tree := zeconfig.NewTree()
	bgp := zeconfig.NewTree()
	bgp.Set("router-id", "192.0.2.55")
	tree.SetContainer("bgp", bgp)

	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "telemetry" && req.Password == "sub-pass" {
				return aaa.AuthResult{Authenticated: true, Source: "tacacs"}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}

	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
	}, treeFunc(tree), nil, nil, NewChangeNotifier())
	startTestServer(t, srv)
	client := dialTestServer(t, srv.Address())

	subReq := &gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{
				Encoding: gpb.Encoding_JSON_IETF,
				Mode:     gpb.SubscriptionList_ONCE,
			},
		},
	}

	// Valid credentials receive the initial snapshot update.
	validCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "telemetry", "password", "sub-pass")
	validStream, err := client.Subscribe(validCtx)
	if err != nil {
		t.Fatalf("open authenticated Subscribe: %v", err)
	}
	if sendErr := validStream.Send(subReq); sendErr != nil {
		t.Fatalf("send authenticated Subscribe: %v", sendErr)
	}
	resp, recvErr := validStream.Recv()
	if recvErr != nil || resp.GetUpdate() == nil {
		t.Fatalf("authenticated Subscribe Recv = (%v, %v), want initial update", resp, recvErr)
	}

	// Missing and wrong credentials are refused with Unauthenticated.
	for _, tc := range []struct {
		name string
		md   metadata.MD
	}{
		{"missing metadata", nil},
		{"wrong password", metadata.Pairs("username", "telemetry", "password", "wrong-pass")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.md != nil {
				ctx = metadata.NewOutgoingContext(ctx, tc.md)
			}
			stream, openErr := client.Subscribe(ctx)
			if openErr != nil {
				if status.Code(openErr) == codes.Unauthenticated {
					return
				}
				t.Fatalf("open Subscribe unexpected err: %v", openErr)
			}
			_ = stream.Send(subReq)
			if _, err := stream.Recv(); status.Code(err) != codes.Unauthenticated {
				t.Fatalf("Subscribe Recv code = %v (%v), want Unauthenticated", status.Code(err), err)
			}
		})
	}
}
