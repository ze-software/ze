// Design: docs/architecture/api/architecture.md -- what a gRPC caller can use before its login is checked
// Related: rpcguard.go -- the limits these tests drive over a real connection

package rpcguard

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// getMethod is the unary method these tests call.
const getMethod = "/gnmi.gNMI/Get"

// answering serves the gNMI service.
type answering struct {
	gpb.UnimplementedGNMIServer
}

func (*answering) Get(context.Context, *gpb.GetRequest) (*gpb.GetResponse, error) {
	return &gpb.GetResponse{Notification: []*gpb.Notification{{Timestamp: 7}}}, nil
}

// needsToken is a login check as Ze's servers install one.
func needsToken(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	if len(md.Get("token")) == 0 {
		return nil, status.Error(codes.Unauthenticated, "no token")
	}
	return handler(ctx, req)
}

// serve starts a guarded server and answers a client connection to it.
func serve(t *testing.T) (*grpc.Server, *grpc.ClientConn) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer(append(ServerOptions(), grpc.ChainUnaryInterceptor(needsToken))...)
	srv.RegisterService(InterceptBeforeDecode(&gpb.GNMI_ServiceDesc), &answering{})
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	t.Cleanup(func() {
		srv.Stop()
		if err := <-served; err != nil {
			t.Errorf("the server ended with an error: %v", err)
		}
	})
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return srv, conn
}

// VALIDATES: a call with no login is refused while its message has not arrived.
// PREVENTS: a stranger keeping a goroutine and a buffer for each call it opens
// and never finishes.
func TestALoginIsCheckedBeforeTheMessageArrives(t *testing.T) {
	_, conn := serve(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// A client stream over the unary method sends the headers and no message.
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, getMethod)
	if err != nil {
		t.Fatal(err)
	}
	err = stream.RecvMsg(&gpb.GetResponse{})
	if got := status.Code(err); got != codes.Unauthenticated {
		t.Fatalf("a call that sent only its headers answered %v (%v), want Unauthenticated", got, err)
	}
}

// VALIDATES: a call with a login is decoded and served.
func TestAGuardedCallIsServed(t *testing.T) {
	_, conn := serve(t)
	ctx := metadata.AppendToOutgoingContext(t.Context(), "token", "t")
	answer, err := gpb.NewGNMIClient(conn).Get(ctx, &gpb.GetRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.GetNotification()) != 1 {
		t.Fatalf("answer %v", answer)
	}
}

// VALIDATES: metadata past headerOctetsMax is refused.
func TestLongMetadataIsRefused(t *testing.T) {
	_, conn := serve(t)
	ctx := metadata.AppendToOutgoingContext(t.Context(), "token", strings.Repeat("t", 2*headerOctetsMax))
	if _, err := gpb.NewGNMIClient(conn).Get(ctx, &gpb.GetRequest{}); err == nil {
		t.Fatal("a call with 32 KiB of metadata was served")
	}
}

// VALIDATES: a stop ends within its grace while a call never finishes.
// PREVENTS: one client holding up the stop of the whole daemon.
func TestAStopDoesNotWaitForACallThatNeverEnds(t *testing.T) {
	srv, conn := serve(t)
	ctx := metadata.AppendToOutgoingContext(t.Context(), "token", "t")
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, getMethod)
	if err != nil {
		t.Fatal(err)
	}
	// The answer to a second call proves that the server has the first one.
	if _, err := gpb.NewGNMIClient(conn).Get(ctx, &gpb.GetRequest{}); err != nil {
		t.Fatal(err)
	}

	stopped := make(chan struct{})
	go func() {
		StopServer(srv, 50*time.Millisecond)
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the stop waits for a call that never ends")
	}
	if err := stream.RecvMsg(&gpb.GetResponse{}); err == nil {
		t.Fatal("the unfinished call was answered")
	}
}

// VALIDATES: a stop ends about StopGrace after it starts while a client is connected
// and sends nothing.
// PREVENTS: one silent connection holding up the stop of the daemon for two minutes,
// because grpc-go waits for its handshake before it closes anything.
func TestAStopDoesNotWaitForASilentConnection(t *testing.T) {
	srv, conn := serve(t)
	ctx := metadata.AppendToOutgoingContext(t.Context(), "token", "t")
	if _, err := gpb.NewGNMIClient(conn).Get(ctx, &gpb.GetRequest{}); err != nil {
		t.Fatal(err)
	}
	silent, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", conn.Target())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() })
	// The server sends its settings before it reads the client's first bytes, so one
	// byte of them proves that it accepted the connection and waits for this client.
	if err := silent.SetReadDeadline(time.Now().Add(StopGrace)); err != nil {
		t.Fatal(err)
	}
	if _, err := silent.Read(make([]byte, 1)); err != nil {
		t.Fatalf("the server did not take the silent connection: %v", err)
	}

	start := time.Now()
	StopServer(srv, StopGrace)
	if took := time.Since(start); took > StopGrace+2*time.Second {
		t.Errorf("the stop took %s, want about %s", took, StopGrace)
	}
}
