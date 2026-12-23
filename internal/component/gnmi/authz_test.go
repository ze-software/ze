// Design: docs/architecture/api/architecture.md -- gNMI per-RPC authorization, audit actor, and STREAM revocation unit tests
// Related: set.go -- Set pre-session api.AuthorizeConfigWrite and commit actor
// Related: get.go -- Get show config running authorization
// Related: subscribe.go -- Subscribe read authorization and STREAM UserGeneration revocation

package gnmi

import (
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
)

// VALIDATES: AC-3, AC-5 -- Set authorizes every required plugin.ConfigAuth*
// permission (edit, set for updates/replaces, delete for deletes, commit) via
// api.AuthorizeConfigWrite BEFORE calling Sessions.Enter, leaves running config
// unchanged on denial, and records audit.ActionConfigCommit under audit.GNMI
// with the authenticated caller's username (never "gnmi").
// PREVENTS: partial session creation on denied writes or recording a hardcoded
// actor in the audit trail.
func TestGNMISetAuthorizesEveryOperationBeforeTheSession(t *testing.T) {
	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}
	updateReq := &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: routerIDPath,
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: "10.0.0.1"}},
		}},
	}
	deleteReq := &gpb.SetRequest{
		Delete: []*gpb.Path{routerIDPath},
	}
	mixedReq := &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: routerIDPath,
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: "10.0.0.2"}},
		}},
		Delete: []*gpb.Path{routerIDPath},
	}

	denyCases := []struct {
		name        string
		deniedCmd   string
		req         *gpb.SetRequest
		wantChecked []string
		forbidCheck string
	}{
		{
			name:        "deny config edit blocks update",
			deniedCmd:   plugin.ConfigAuthEdit,
			req:         updateReq,
			wantChecked: []string{plugin.ConfigAuthEdit},
			forbidCheck: plugin.ConfigAuthDelete,
		},
		{
			name:        "deny config set blocks update",
			deniedCmd:   plugin.ConfigAuthSet,
			req:         updateReq,
			wantChecked: []string{plugin.ConfigAuthEdit, plugin.ConfigAuthSet},
			forbidCheck: plugin.ConfigAuthDelete,
		},
		{
			name:        "deny config commit blocks update",
			deniedCmd:   plugin.ConfigAuthCommit,
			req:         updateReq,
			wantChecked: []string{plugin.ConfigAuthEdit, plugin.ConfigAuthSet, plugin.ConfigAuthCommit},
			forbidCheck: plugin.ConfigAuthDelete,
		},
		{
			name:        "deny config delete blocks delete",
			deniedCmd:   plugin.ConfigAuthDelete,
			req:         deleteReq,
			wantChecked: []string{plugin.ConfigAuthEdit, plugin.ConfigAuthDelete},
			forbidCheck: plugin.ConfigAuthSet,
		},
		{
			name:        "deny config delete blocks mixed update+delete",
			deniedCmd:   plugin.ConfigAuthDelete,
			req:         mixedReq,
			wantChecked: []string{plugin.ConfigAuthEdit, plugin.ConfigAuthSet, plugin.ConfigAuthDelete},
		},
	}

	for _, tc := range denyCases {
		t.Run(tc.name, func(t *testing.T) {
			var enterCalls atomic.Int64
			editor := &configSessionEditor{values: make(map[string]string)}
			sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
				enterCalls.Add(1)
				return editor, nil
			})
			authz := &stubAuthorizer{
				allowFn: func(_, _, command string, isReadOnly bool) bool {
					if isReadOnly {
						return true
					}
					return command != tc.deniedCmd
				},
			}
			auth := &stubAuthenticator{
				fn: func(_ aaa.AuthRequest) (aaa.AuthResult, error) {
					return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1, Authorizer: authz}, nil
				},
			}
			srv := NewServer(Config{
				ListenAddr:    "127.0.0.1:0",
				AuthMode:      zeconfig.GNMIAuthModeUser,
				Authenticator: auth,
			}, treeFunc(zeconfig.NewTree()), sessions, nil, nil)
			startTestServer(t, srv)

			client := dialTestServer(t, srv.Address())
			ctx := metadata.AppendToOutgoingContext(t.Context(), "username", "alice", "password", "pass")
			_, err := client.Set(ctx, tc.req)
			if status.Code(err) != codes.PermissionDenied {
				t.Fatalf("Set code = %v (%v), want PermissionDenied", status.Code(err), err)
			}
			if got := enterCalls.Load(); got != 0 {
				t.Fatalf("Sessions.Enter factory called %d times on denied Set, want 0", got)
			}
			if editor.committedContent != "" {
				t.Fatalf("denied Set mutated config: %q", editor.committedContent)
			}

			var checked []string
			for _, call := range authz.recordedCalls() {
				checked = append(checked, call.command)
				if call.username != "alice" {
					t.Errorf("Authorize username = %q, want alice", call.username)
				}
				if call.remoteAddr == "" {
					t.Error("Authorize remoteAddr was empty")
				}
			}
			if !slices.Equal(checked, tc.wantChecked) {
				t.Errorf("authorized commands = %v, want %v", checked, tc.wantChecked)
			}
			if tc.forbidCheck != "" && slices.Contains(checked, tc.forbidCheck) {
				t.Errorf("Set unexpectedly required %q for request without that operation", tc.forbidCheck)
			}
		})
	}

	t.Run("authorized user commits and audits under real username", func(t *testing.T) {
		recorder, err := audit.NewMemory(100)
		if err != nil {
			t.Fatalf("create audit log: %v", err)
		}
		editor := &configSessionEditor{values: make(map[string]string)}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
			return editor, nil
		})
		// Deny config delete on an update-only Set to prove unneeded ops are not required.
		authz := &stubAuthorizer{
			allowFn: func(_, _, command string, _ bool) bool {
				return command != plugin.ConfigAuthDelete
			},
		}
		auth := &stubAuthenticator{
			fn: func(_ aaa.AuthRequest) (aaa.AuthResult, error) {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1, Authorizer: authz}, nil
			},
		}
		srv := NewServer(Config{
			ListenAddr:    "127.0.0.1:0",
			AuthMode:      zeconfig.GNMIAuthModeUser,
			Authenticator: auth,
			AuditRecorder: recorder,
		}, treeFunc(zeconfig.NewTree()), sessions, nil, nil)
		startTestServer(t, srv)

		client := dialTestServer(t, srv.Address())
		ctx := metadata.AppendToOutgoingContext(t.Context(), "username", "alice", "password", "pass")
		if _, err := client.Set(ctx, updateReq); err != nil {
			t.Fatalf("authorized update-only Set failed: %v", err)
		}
		if !strings.Contains(editor.committedContent, "bgp.router-id = 10.0.0.1") {
			t.Fatalf("committed content %q missing update", editor.committedContent)
		}

		commits := recorder.Query(audit.Filter{Action: audit.ActionConfigCommit})
		if len(commits) != 1 {
			t.Fatalf("commit audit entries = %d, want 1", len(commits))
		}
		if commits[0].Actor != "alice" {
			t.Errorf("commit actor = %q, want alice", commits[0].Actor)
		}
		if commits[0].Surface != audit.GNMI || commits[0].RemoteAddr == "" {
			t.Errorf("unexpected commit audit entry: %+v", commits[0])
		}
	})

	t.Run("missing caller context fails closed with Unauthenticated", func(t *testing.T) {
		srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeUser}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
		if _, err := srv.Set(t.Context(), updateReq); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("direct Set without callerContext = %v, want Unauthenticated", err)
		}
	})
}

// VALIDATES: AC-4 -- Get and Subscribe (ONCE and STREAM) authorize
// api.CommandShowConfigRunning (isReadOnly=true) through caller.Authorizer
// before reading the config tree, returning PermissionDenied when denied while
// Capabilities remains accessible to any authenticated caller.
// PREVENTS: disclosing running configuration or reversible $9$ secrets to a
// user whose authorization profile denies show config running.
func TestGNMIReadAuthorizedAsRunningConfigRead(t *testing.T) {
	tree := zeconfig.NewTree()
	bgp := zeconfig.NewTree()
	bgp.Set("router-id", "192.0.2.1")
	tree.SetContainer("bgp", bgp)

	var treeReads atomic.Int64
	countingTree := func() *zeconfig.Tree {
		treeReads.Add(1)
		return tree
	}

	allowRead := &stubAuthorizer{
		allowFn: func(_, _, command string, isReadOnly bool) bool {
			return command == api.CommandShowConfigRunning && isReadOnly
		},
	}
	denyRead := &stubAuthorizer{
		allowFn: func(_, _, _ string, _ bool) bool {
			return false
		},
	}
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == "reader" {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1, Authorizer: allowRead}, nil
			}
			return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1, Authorizer: denyRead}, nil
		},
	}

	notifier := NewChangeNotifier()
	srv := NewServer(Config{
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: auth,
		LocalUsers: func() ([]aaa.UserCredential, error) {
			return []aaa.UserCredential{
				{Name: "reader", UserGeneration: 1},
				{Name: "restricted", UserGeneration: 1},
			}, nil
		},
	}, countingTree, nil, nil, notifier)
	startTestServer(t, srv)

	client := dialTestServer(t, srv.Address())
	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}

	// Restricted caller: Capabilities succeeds, Get and Subscribe return PermissionDenied without reading tree.
	restrictedCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "restricted", "password", "pass")
	if _, err := client.Capabilities(restrictedCtx, &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("Capabilities for restricted caller failed: %v", err)
	}
	if _, err := client.Get(restrictedCtx, &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("denied Get code = %v (%v), want PermissionDenied", status.Code(err), err)
	}

	onceStream, err := client.Subscribe(restrictedCtx)
	if err != nil {
		t.Fatalf("open denied Subscribe ONCE: %v", err)
	}
	if sendErr := onceStream.Send(&gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{Encoding: gpb.Encoding_JSON_IETF, Mode: gpb.SubscriptionList_ONCE},
		},
	}); sendErr != nil {
		t.Fatalf("send denied Subscribe ONCE: %v", sendErr)
	}
	if _, recvErr := onceStream.Recv(); status.Code(recvErr) != codes.PermissionDenied {
		t.Fatalf("denied Subscribe ONCE code = %v (%v), want PermissionDenied", status.Code(recvErr), recvErr)
	}

	liveStream, err := client.Subscribe(restrictedCtx)
	if err != nil {
		t.Fatalf("open denied Subscribe STREAM: %v", err)
	}
	if sendErr := liveStream.Send(&gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{Encoding: gpb.Encoding_JSON_IETF, Mode: gpb.SubscriptionList_STREAM},
		},
	}); sendErr != nil {
		t.Fatalf("send denied Subscribe STREAM: %v", sendErr)
	}
	if _, recvErr := liveStream.Recv(); status.Code(recvErr) != codes.PermissionDenied {
		t.Fatalf("denied Subscribe STREAM code = %v (%v), want PermissionDenied", status.Code(recvErr), recvErr)
	}
	if got := treeReads.Load(); got != 0 {
		t.Fatalf("denied Get/Subscribe read config tree %d times, want 0", got)
	}

	// Authorized caller: Get and Subscribe ONCE succeed and record exact Authorize call.
	readerCtx := metadata.AppendToOutgoingContext(t.Context(), "username", "reader", "password", "pass")
	resp, err := client.Get(readerCtx, &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}})
	if err != nil {
		t.Fatalf("authorized Get failed: %v", err)
	}
	if got := resp.GetNotification()[0].GetUpdate()[0].GetVal().GetStringVal(); got != "192.0.2.1" {
		t.Errorf("authorized Get router-id = %q, want 192.0.2.1", got)
	}

	calls := allowRead.recordedCalls()
	if len(calls) != 1 {
		t.Fatalf("allowRead calls = %d, want 1", len(calls))
	}
	if calls[0].username != "reader" || calls[0].command != api.CommandShowConfigRunning || !calls[0].isReadOnly || calls[0].remoteAddr == "" {
		t.Errorf("unexpected read Authorize call: %+v", calls[0])
	}

	// Direct Get without callerContext fails closed.
	if _, directErr := srv.Get(t.Context(), &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}); status.Code(directErr) != codes.Unauthenticated {
		t.Fatalf("direct Get without callerContext = %v, want Unauthenticated", directErr)
	}
}

// VALIDATES: a loopback client that presents no credential is answered
// Unauthenticated on Capabilities, Get, Subscribe and Set in every mode, the
// removed "none" value and an empty one included, and reaches neither the
// authorizer nor a config session.
// PREVENTS: any gNMI mode serving a caller who did not log in, reads included.
// Method: serves each mode through the server's own interceptors on a loopback
// listener the test binds, because Serve opens none for a mode that does not
// authenticate.
func TestGNMIRefusesRequestWithoutLogin(t *testing.T) {
	for _, mode := range []string{zeconfig.GNMIAuthModeUser, zeconfig.GNMIAuthModeSecret, "none", ""} {
		t.Run("mode "+mode, func(t *testing.T) {
			tree := zeconfig.NewTree()
			bgp := zeconfig.NewTree()
			bgp.Set("router-id", "192.0.2.7")
			tree.SetContainer("bgp", bgp)

			var enterCalls atomic.Int64
			editor := &configSessionEditor{values: make(map[string]string)}
			sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
				enterCalls.Add(1)
				return editor, nil
			})
			authz := &stubAuthorizer{allowFn: func(_, _, _ string, _ bool) bool { return true }}
			srv := NewServer(Config{
				ListenAddr: "127.0.0.1:0",
				AuthMode:   mode,
				Secret:     testLoginSecret,
				Authorizer: authz,
			}, treeFunc(tree), sessions, nil, nil)

			var lc net.ListenConfig
			ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("listen: %v", err)
			}
			gs := grpc.NewServer(grpc.UnaryInterceptor(srv.authUnaryInterceptor), grpc.StreamInterceptor(srv.authStreamInterceptor))
			gpb.RegisterGNMIServer(gs, srv)
			served := make(chan error, 1)
			go func() { served <- gs.Serve(ln) }()
			t.Cleanup(func() {
				gs.Stop()
				if err := <-served; err != nil {
					t.Errorf("gRPC server: %v", err)
				}
			})

			client := dialTestServer(t, ln.Addr().String())
			ctx := t.Context()
			routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}

			_, err = client.Capabilities(ctx, &gpb.CapabilityRequest{})
			requireUnauthenticated(t, "Capabilities", err)
			_, err = client.Get(ctx, &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}})
			requireUnauthenticated(t, "Get", err)
			_, err = client.Set(ctx, &gpb.SetRequest{Update: []*gpb.Update{{
				Path: routerIDPath,
				Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: "10.9.9.9"}},
			}}})
			requireUnauthenticated(t, "Set", err)
			stream, err := client.Subscribe(ctx)
			if err != nil {
				t.Fatalf("Subscribe RPC: %v", err)
			}
			_, err = stream.Recv()
			requireUnauthenticated(t, "Subscribe", err)

			if got := enterCalls.Load(); got != 0 {
				t.Fatalf("a client that did not log in opened %d config sessions, want 0", got)
			}
			if editor.committedContent != "" {
				t.Fatalf("a client that did not log in changed the config: %q", editor.committedContent)
			}
			if calls := authz.recordedCalls(); len(calls) != 0 {
				t.Errorf("the authorizer was asked for a client that did not log in: %+v", calls)
			}
		})
	}
}

func requireUnauthenticated(t *testing.T, rpc string, err error) {
	t.Helper()
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("%s with no credential = %v, want Unauthenticated", rpc, err)
	}
}

// VALIDATES: AC-9 -- an open gNMI Subscribe STREAM for a local user ends
// promptly with codes.Unauthenticated without delivering post-reload updates
// when the user is removed or its UserGeneration rotates, stays alive when an
// unrelated local user changes, and never consults LocalUsers for a remote AAA
// backend stream.
// PREVENTS: a removed or rotated operator keeping an open gNMI telemetry stream
// alive across config reloads, or falsely terminating remote AAA streams.
func TestGNMIStreamEndsWhenLocalUserLeaves(t *testing.T) {
	openStream := func(t *testing.T, client gpb.GNMIClient, username string) gpb.GNMI_SubscribeClient {
		t.Helper()
		ctx := metadata.AppendToOutgoingContext(t.Context(), "username", username, "password", "pass")
		stream, err := client.Subscribe(ctx)
		if err != nil {
			t.Fatalf("open Subscribe STREAM for %s: %v", username, err)
		}
		if err := stream.Send(&gpb.SubscribeRequest{
			Request: &gpb.SubscribeRequest_Subscribe{
				Subscribe: &gpb.SubscriptionList{Encoding: gpb.Encoding_JSON_IETF, Mode: gpb.SubscriptionList_STREAM},
			},
		}); err != nil {
			t.Fatalf("send STREAM request for %s: %v", username, err)
		}
		return stream
	}

	waitForSubscribers := func(t *testing.T, notifier *ChangeNotifier, want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			notifier.mu.RLock()
			n := len(notifier.clients)
			notifier.mu.RUnlock()
			if n == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("subscriber count did not reach %d", want)
	}

	t.Run("local user removal terminates stream without delivering post-reload update", func(t *testing.T) {
		var mu sync.Mutex
		liveUsers := []aaa.UserCredential{
			{Name: "alice", UserGeneration: 1},
			{Name: "bob", UserGeneration: 1},
		}
		notifier := NewChangeNotifier()
		auth := &stubAuthenticator{
			fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
			},
		}
		srv := NewServer(Config{
			ListenAddr:    "127.0.0.1:0",
			AuthMode:      zeconfig.GNMIAuthModeUser,
			Authenticator: auth,
			LocalUsers: func() ([]aaa.UserCredential, error) {
				mu.Lock()
				defer mu.Unlock()
				return slices.Clone(liveUsers), nil
			},
		}, treeFunc(zeconfig.NewTree()), nil, nil, notifier)
		srv.streamRevocationPeriod = 20 * time.Millisecond
		startTestServer(t, srv)

		client := dialTestServer(t, srv.Address())
		aliceStream := openStream(t, client, "alice")
		bobStream := openStream(t, client, "bob")
		waitForSubscribers(t, notifier, 2)

		// Pre-reload notification arrives on both streams.
		notifier.NotifyConfigReload()
		if _, err := aliceStream.Recv(); err != nil {
			t.Fatalf("alice pre-reload Recv failed: %v", err)
		}
		if _, err := bobStream.Recv(); err != nil {
			t.Fatalf("bob pre-reload Recv failed: %v", err)
		}

		// Remove alice while keeping bob at generation 1.
		mu.Lock()
		liveUsers = []aaa.UserCredential{{Name: "bob", UserGeneration: 1}}
		mu.Unlock()
		notifier.NotifyConfigReload()

		// Alice's stream MUST end with Unauthenticated and receive NO post-reload update.
		msg, err := aliceStream.Recv()
		if status.Code(err) != codes.Unauthenticated {
			t.Fatalf("alice post-removal Recv = (%v, %v), want codes.Unauthenticated", msg, err)
		}

		// Bob's stream MUST remain alive and receive the reload notification.
		bobMsg, bobErr := bobStream.Recv()
		if bobErr != nil || bobMsg.GetUpdate() == nil {
			t.Fatalf("bob unaffected stream Recv = (%v, %v), want live update", bobMsg, bobErr)
		}
	})

	t.Run("local user generation change terminates idle stream promptly", func(t *testing.T) {
		var mu sync.Mutex
		liveUsers := []aaa.UserCredential{{Name: "alice", UserGeneration: 1}}
		notifier := NewChangeNotifier()
		auth := &stubAuthenticator{
			fn: func(_ aaa.AuthRequest) (aaa.AuthResult, error) {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
			},
		}
		srv := NewServer(Config{
			ListenAddr:    "127.0.0.1:0",
			AuthMode:      zeconfig.GNMIAuthModeUser,
			Authenticator: auth,
			LocalUsers: func() ([]aaa.UserCredential, error) {
				mu.Lock()
				defer mu.Unlock()
				return slices.Clone(liveUsers), nil
			},
		}, treeFunc(zeconfig.NewTree()), nil, nil, notifier)
		srv.streamRevocationPeriod = 20 * time.Millisecond
		startTestServer(t, srv)

		client := dialTestServer(t, srv.Address())
		stream := openStream(t, client, "alice")
		waitForSubscribers(t, notifier, 1)

		// Bump generation without sending any notification (simulating SIGHUP).
		mu.Lock()
		liveUsers = []aaa.UserCredential{{Name: "alice", UserGeneration: 2}}
		mu.Unlock()

		recvDone := make(chan error, 1)
		go func() {
			_, recvErr := stream.Recv()
			recvDone <- recvErr
		}()
		select {
		case recvErr := <-recvDone:
			if status.Code(recvErr) != codes.Unauthenticated {
				t.Fatalf("rotated-generation Recv code = %v (%v), want Unauthenticated", status.Code(recvErr), recvErr)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("idle stream did not terminate after UserGeneration changed")
		}
	})

	t.Run("remote AAA stream ignores local user list", func(t *testing.T) {
		var localCalls atomic.Int64
		notifier := NewChangeNotifier()
		auth := &stubAuthenticator{
			fn: func(_ aaa.AuthRequest) (aaa.AuthResult, error) {
				return aaa.AuthResult{Authenticated: true, Source: "tacacs"}, nil
			},
		}
		srv := NewServer(Config{
			ListenAddr:    "127.0.0.1:0",
			AuthMode:      zeconfig.GNMIAuthModeUser,
			Authenticator: auth,
			LocalUsers: func() ([]aaa.UserCredential, error) {
				localCalls.Add(1)
				return nil, nil
			},
		}, treeFunc(zeconfig.NewTree()), nil, nil, notifier)
		srv.streamRevocationPeriod = 20 * time.Millisecond
		startTestServer(t, srv)

		client := dialTestServer(t, srv.Address())
		stream := openStream(t, client, "remote-ops")
		waitForSubscribers(t, notifier, 1)

		notifier.NotifyConfigReload()
		msg, err := stream.Recv()
		if err != nil || msg.GetUpdate() == nil {
			t.Fatalf("remote AAA stream Recv = (%v, %v), want live update", msg, err)
		}
		if got := localCalls.Load(); got != 0 {
			t.Errorf("remote AAA stream consulted LocalUsers %d times, want 0", got)
		}
	})

	t.Run("login-service set removal revokes non-recovery stream while recovery survives", func(t *testing.T) {
		aaa.SetAcceptedLoginSets(map[string][]string{
			"ops": {loginServiceGNMI, "ssh"},
		})
		t.Cleanup(func() { aaa.SetAcceptedLoginSets(nil) })

		notifier := NewChangeNotifier()
		auth := &stubAuthenticator{
			fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
				if req.Username == "recovery" {
					return aaa.AuthResult{
						Authenticated:  true,
						Source:         aaa.SourceLocal,
						Profiles:       []string{aaa.ReservedRecoveryProfile},
						LoginSet:       "ops",
						UserGeneration: 1,
					}, nil
				}
				return aaa.AuthResult{
					Authenticated:  true,
					Source:         "tacacs",
					LoginSet:       "ops",
					UserGeneration: 0,
				}, nil
			},
		}
		srv := NewServer(Config{
			ListenAddr:    "127.0.0.1:0",
			AuthMode:      zeconfig.GNMIAuthModeUser,
			Authenticator: auth,
			LocalUsers: func() ([]aaa.UserCredential, error) {
				return []aaa.UserCredential{
					{Name: "recovery", Profiles: []string{aaa.ReservedRecoveryProfile}, LoginSet: "ops", UserGeneration: 1},
				}, nil
			},
		}, treeFunc(zeconfig.NewTree()), nil, nil, notifier)
		srv.streamRevocationPeriod = 20 * time.Millisecond
		startTestServer(t, srv)

		client := dialTestServer(t, srv.Address())
		remoteStream := openStream(t, client, "remote-ops")
		recoveryStream := openStream(t, client, "recovery")
		waitForSubscribers(t, notifier, 2)

		// Remove gnmi from the "ops" login-service set.
		aaa.SetAcceptedLoginSets(map[string][]string{
			"ops": {"ssh"},
		})
		notifier.NotifyConfigReload()

		if _, err := remoteStream.Recv(); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("remote stream after LoginSet exclusion = %v, want Unauthenticated", err)
		}
		msg, err := recoveryStream.Recv()
		if err != nil || msg.GetUpdate() == nil {
			t.Fatalf("local recovery stream Recv = (%v, %v), want live update", msg, err)
		}
	})
}
