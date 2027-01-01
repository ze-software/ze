package gnmi

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	gpb "github.com/openconfig/gnmi/proto/gnmi"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
)

// testLoginSecret is the secret of a server whose test is not about login.
const testLoginSecret = "test-login-secret"

// testLoginContext answers the context of a client that logs in to such a server.
func testLoginContext(t *testing.T) context.Context {
	t.Helper()
	return metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+testLoginSecret)
}

func treeFunc(t *zeconfig.Tree) func() *zeconfig.Tree { return func() *zeconfig.Tree { return t } }

func testReadCallerContext(ctx context.Context) context.Context {
	return withCallerContext(ctx, callerContext{
		Caller: plugin.CallerIdentity{
			Username: aaa.ReservedSharedAPIUsername,
			Surface:  audit.GNMI,
			ReadOnly: true,
		},
	})
}

func testWriteCallerContext(ctx context.Context) context.Context {
	return withCallerContext(ctx, callerContext{
		Caller: plugin.CallerIdentity{
			Username: aaa.ReservedSharedAPIUsername,
			Surface:  audit.GNMI,
			ReadOnly: false,
		},
	})
}

// startTestServer starts a gNMI server on a random port and waits for it to bind.
func startTestServer(t *testing.T, srv *Server) {
	t.Helper()
	ctx := t.Context()

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ctx) }()

	deadline := time.After(2 * time.Second)
	for {
		if addr := srv.Address(); addr != "" {
			return
		}
		select {
		case <-deadline:
			t.Fatal("server did not bind in time")
		case err := <-errCh:
			t.Fatalf("server failed: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func dialTestServer(t *testing.T, addr string) gpb.GNMIClient {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() }) //nolint:errcheck // test cleanup
	return gpb.NewGNMIClient(conn)
}

// VALIDATES: the gNMI server refuses a call with no login while its message has
// not arrived.
// PREVENTS: a stranger holding a goroutine and a buffer for each call it opens.
func TestGNMIRefusesAStrangerBeforeItsMessage(t *testing.T) {
	srv := NewServer(Config{ListenAddr: "127.0.0.1:0", AuthMode: zeconfig.GNMIAuthModeSecret, Secret: testLoginSecret}, treeFunc(zeconfig.NewTree()), nil, yangloader.DefaultLoader, nil)
	startTestServer(t, srv)
	conn, err := grpc.NewClient(srv.Address(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// A client stream over the unary method sends the headers and no message.
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, "/gnmi.gNMI/Get")
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.RecvMsg(&gpb.GetResponse{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a call that sent only its headers answered %v, want Unauthenticated", err)
	}
}

func TestGNMICapabilitiesWiring(t *testing.T) {
	tree := zeconfig.NewTree()
	srv := NewServer(Config{ListenAddr: "127.0.0.1:0", AuthMode: zeconfig.GNMIAuthModeSecret, Secret: testLoginSecret}, treeFunc(tree), nil, yangloader.DefaultLoader, nil)
	startTestServer(t, srv)

	ctx := testLoginContext(t)
	client := dialTestServer(t, srv.Address())
	resp, err := client.Capabilities(ctx, &gpb.CapabilityRequest{})
	if err != nil {
		t.Fatalf("Capabilities RPC: %v", err)
	}
	if resp.GNMIVersion == "" {
		t.Error("expected non-empty gNMI version")
	}
}

func TestAuthInterceptor(t *testing.T) {
	tree := zeconfig.NewTree()
	srv := NewServer(Config{
		ListenAddr: "127.0.0.1:0",
		AuthMode:   zeconfig.GNMIAuthModeSecret,
		Secret:     "test-secret",
	}, treeFunc(tree), nil, nil, nil)
	startTestServer(t, srv)

	ctx := t.Context()
	client := dialTestServer(t, srv.Address())

	// No auth should fail.
	_, err := client.Capabilities(ctx, &gpb.CapabilityRequest{})
	if err == nil {
		t.Fatal("expected auth error without token")
	}

	// Wrong token should fail.
	badCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer wrong-token")
	_, err = client.Capabilities(badCtx, &gpb.CapabilityRequest{})
	if err == nil {
		t.Fatal("expected auth error with wrong token")
	}

	// Correct token should succeed.
	goodCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer test-secret")
	resp, err := client.Capabilities(goodCtx, &gpb.CapabilityRequest{})
	if err != nil {
		t.Fatalf("expected success with correct token, got: %v", err)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}
}
