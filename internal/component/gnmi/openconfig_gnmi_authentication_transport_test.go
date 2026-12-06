// Design: docs/architecture/api/architecture.md -- OpenConfig gNMI Authentication transport, service, and telemetry conformance tests
// Related: tls.go -- loadTLSCredentials
// Related: server.go -- Server.Serve, checkGNMIListenAddr, Config.tlsNamed
// Related: auth.go -- Server.authUnaryInterceptor, Server.authStreamInterceptor, Server.streamCallerAllowed
// Related: subscribe.go -- Server.Subscribe, Server.handleSubscribeStream

package gnmi

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	ocTestLoopbackAddr   = "127.0.0.1:0"
	ocTestWildcardAddr   = "0.0.0.0:0"
	ocTestUser           = "telemetry"
	ocTestPass           = "tls-secret"
	ocTestWrongPass      = "wrong-secret"
	ocTestRouterID       = "192.0.2.88"
	ocTestRouterIDUpdate = "198.51.100.88"
)

// userPassPerRPCCreds implements grpc credentials.PerRPCCredentials to exercise
// gRPC's built-in per-RPC credential mechanism over TLS.
type userPassPerRPCCreds struct {
	username string
	password string
}

func (c userPassPerRPCCreds) GetRequestMetadata(_ context.Context, _ ...string) (map[string]string, error) {
	return map[string]string{
		"username": c.username,
		"password": c.password,
	}, nil
}

func (userPassPerRPCCreds) RequireTransportSecurity() bool {
	return true
}

func loadCertPool(t *testing.T, certFile string) *x509.CertPool {
	t.Helper()
	pemBytes, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatalf("read certificate %s: %v", certFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		t.Fatalf("append certificate %s to root pool", certFile)
	}
	return pool
}

func waitForNotifierClients(t *testing.T, notifier *ChangeNotifier, want int) {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		notifier.mu.RLock()
		count := len(notifier.clients)
		notifier.mu.RUnlock()
		if count == want {
			return
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			t.Fatalf("subscriber count did not reach %d", want)
		}
	}
}

func serveExpectRefusal(t *testing.T, srv *Server) error {
	t.Helper()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(t.Context()) }()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("Serve returned nil, want refusal error")
		}
		if addr := srv.Address(); addr != "" {
			t.Fatalf("refused Serve bound listener %s", addr)
		}
		return err
	case <-time.After(2 * time.Second):
		srv.Stop()
		t.Fatalf("Serve started listening on %s instead of refusing", srv.Address())
		return nil
	}
}

func newTransportTestAuth() *stubAuthenticator {
	return &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == ocTestUser && req.Password == ocTestPass {
				return aaa.AuthResult{Authenticated: true, Source: "tacacs"}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}
}

func newRouterIDTree() *zeconfig.Tree {
	tree := zeconfig.NewTree()
	bgp := zeconfig.NewTree()
	bgp.Set("router-id", ocTestRouterID)
	tree.SetContainer("bgp", bgp)
	return tree
}

// VALIDATES: operator-installed X.509 PEM certificate and key enable server-authenticated TLS and invalid pairs are refused.
// PREVENTS: broken or mismatched PEM material silently starting an unauthenticated or clear-text listener.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-2 positive -- configuring CertFile and KeyFile installs an X.509 PEM certificate and private key on Server.Serve, enabling server-authenticated TLS 1.2+ gNMI connections that present that exact certificate.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-2 negative -- unreadable, missing, incomplete, or mismatched X.509 PEM certificate and private key files cause Server.Serve to refuse startup with an operator error without binding a listener.
func TestOpenConfigGNMIAuthServerCertKeyInstallation(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "server")
	_, otherKeyFile := writeTestKeyPair(t, dir, "other")
	missingFile := filepath.Join(dir, "missing.pem")

	srv := NewServer(Config{
		ListenAddr:    ocTestLoopbackAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: newTransportTestAuth(),
	}, treeFunc(zeconfig.NewTree()), nil, yangloader.DefaultLoader, nil)
	startTestServer(t, srv)

	if !srv.Status().TLSConfigured {
		t.Fatal("Status().TLSConfigured = false for server with installed PEM certificate and key")
	}

	var presented []byte
	tlsCfg := &tls.Config{
		RootCAs:    loadCertPool(t, certFile),
		MinVersion: tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("server presented no certificate")
			}
			presented = state.PeerCertificates[0].Raw
			return nil
		},
	}
	conn, err := grpc.NewClient(srv.Address(), grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	if err != nil {
		t.Fatalf("dial TLS gNMI server: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ctx := metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass)
	if _, err := gpb.NewGNMIClient(conn).Capabilities(ctx, &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("Capabilities over installed TLS cert failed: %v", err)
	}
	wantPair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatalf("load expected PEM pair: %v", err)
	}
	if !bytes.Equal(presented, wantPair.Certificate[0]) {
		t.Fatal("server presented a certificate different from the installed PEM file")
	}

	invalidPairs := []struct {
		name string
		cert string
		key  string
	}{
		{"missing cert file", missingFile, keyFile},
		{"missing key file", certFile, missingFile},
		{"cert without key", certFile, ""},
		{"key without cert", "", keyFile},
		{"mismatched cert and key", certFile, otherKeyFile},
	}
	for _, tc := range invalidPairs {
		t.Run(tc.name, func(t *testing.T) {
			badSrv := NewServer(Config{
				ListenAddr:    ocTestLoopbackAddr,
				AuthMode:      zeconfig.GNMIAuthModeUser,
				CertFile:      tc.cert,
				KeyFile:       tc.key,
				Authenticator: newTransportTestAuth(),
			}, treeFunc(zeconfig.NewTree()), nil, yangloader.DefaultLoader, nil)
			err := serveExpectRefusal(t, badSrv)
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Fatalf("refusal error = %T (%v), want *opererr.Error", err, err)
			}
		})
	}
}

// VALIDATES: one gRPC service endpoint serves configuration (Get, Set) and telemetry (Subscribe) operations.
// PREVENTS: operations being split across multiple gRPC services or missing RPC registration on gnmi.gNMI.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-6 positive -- Server.Serve registers the single gnmi.gNMI gRPC service exposing Capabilities, Get, Set, and Subscribe on one endpoint, and one client channel executes both configuration (Get, Set) and telemetry (Subscribe) RPCs against it.
func TestOpenConfigGNMIAuthSingleServiceEndpoint(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "single-svc")

	editor := &configSessionEditor{values: make(map[string]string)}
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return editor, nil
	})
	srv := NewServer(Config{
		ListenAddr:    ocTestLoopbackAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: newTransportTestAuth(),
	}, treeFunc(newRouterIDTree()), sessions, yangloader.DefaultLoader, NewChangeNotifier())
	startTestServer(t, srv)

	services := srv.srv.GetServiceInfo()
	if len(services) != 1 {
		t.Fatalf("registered gRPC services = %d (%v), want exactly 1 (gnmi.gNMI)", len(services), services)
	}
	info, ok := services["gnmi.gNMI"]
	if !ok {
		t.Fatalf("registered service map %v does not contain gnmi.gNMI", services)
	}
	methods := make([]string, 0, len(info.Methods))
	for _, m := range info.Methods {
		methods = append(methods, m.Name)
	}
	slices.Sort(methods)
	wantMethods := []string{"Capabilities", "Get", "Set", "Subscribe"}
	if !slices.Equal(methods, wantMethods) {
		t.Fatalf("gnmi.gNMI methods = %v, want %v", methods, wantMethods)
	}

	client := dialTLSTestServer(t, srv.Address(), certFile)
	ctx := metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass)
	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}

	if _, err := client.Capabilities(ctx, &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("Capabilities on single endpoint: %v", err)
	}
	getResp, err := client.Get(ctx, &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}})
	if err != nil {
		t.Fatalf("Get on single endpoint: %v", err)
	}
	if got := getResp.GetNotification()[0].GetUpdate()[0].GetVal().GetStringVal(); got != ocTestRouterID {
		t.Fatalf("Get router-id = %q, want %q", got, ocTestRouterID)
	}
	if _, err := client.Set(ctx, &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: routerIDPath,
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: ocTestRouterIDUpdate}},
		}},
	}); err != nil {
		t.Fatalf("Set on single endpoint: %v", err)
	}
	if !strings.Contains(editor.committedContent, ocTestRouterIDUpdate) {
		t.Fatalf("committed content %q missing %s", editor.committedContent, ocTestRouterIDUpdate)
	}

	stream, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatalf("Subscribe on single endpoint: %v", err)
	}
	if sendErr := stream.Send(&gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{
				Encoding: gpb.Encoding_JSON_IETF,
				Mode:     gpb.SubscriptionList_ONCE,
			},
		},
	}); sendErr != nil {
		t.Fatalf("send Subscribe request: %v", sendErr)
	}
	subResp, recvErr := stream.Recv()
	if recvErr != nil || subResp.GetUpdate() == nil {
		t.Fatalf("Subscribe Recv = (%v, %v), want initial update", subResp, recvErr)
	}
}

// VALIDATES: gNMI leverages gRPC transport credentials and per-RPC credential interceptors across unary and streaming RPCs.
// PREVENTS: unary or streaming RPCs bypassing gRPC authentication interceptors.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-8 positive -- gNMI uses gRPC transport credentials (credentials.NewTLS) and gRPC unary/stream auth interceptors so clients supplying credentials.PerRPCCredentials over TLS authenticate on both unary (Capabilities, Get) and streaming (Subscribe) RPCs.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-8 negative -- over the same TLS gRPC transport, clients without valid gRPC per-RPC credentials (omitted or wrong password) are refused by the gRPC auth interceptors with codes.Unauthenticated on both unary and streaming RPCs.
func TestOpenConfigGNMIAuthLeveragesGRPCAuth(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "grpc-auth")

	srv := NewServer(Config{
		ListenAddr:    ocTestLoopbackAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: newTransportTestAuth(),
	}, treeFunc(newRouterIDTree()), nil, yangloader.DefaultLoader, NewChangeNotifier())
	startTestServer(t, srv)

	tlsCreds := credentials.NewTLS(&tls.Config{
		RootCAs:    loadCertPool(t, certFile),
		MinVersion: tls.VersionTLS12,
	})

	authedConn, err := grpc.NewClient(
		srv.Address(),
		grpc.WithTransportCredentials(tlsCreds),
		grpc.WithPerRPCCredentials(userPassPerRPCCreds{username: ocTestUser, password: ocTestPass}),
	)
	if err != nil {
		t.Fatalf("dial TLS with PerRPCCredentials: %v", err)
	}
	t.Cleanup(func() { _ = authedConn.Close() })
	authedClient := gpb.NewGNMIClient(authedConn)

	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}
	if _, err := authedClient.Capabilities(t.Context(), &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("PerRPCCredentials Capabilities: %v", err)
	}
	if _, err := authedClient.Get(t.Context(), &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}); err != nil {
		t.Fatalf("PerRPCCredentials Get: %v", err)
	}
	subReq := &gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{
				Encoding: gpb.Encoding_JSON_IETF,
				Mode:     gpb.SubscriptionList_ONCE,
			},
		},
	}
	stream, err := authedClient.Subscribe(t.Context())
	if err != nil {
		t.Fatalf("PerRPCCredentials Subscribe: %v", err)
	}
	if sendErr := stream.Send(subReq); sendErr != nil {
		t.Fatalf("PerRPCCredentials Subscribe Send: %v", sendErr)
	}
	if resp, recvErr := stream.Recv(); recvErr != nil || resp.GetUpdate() == nil {
		t.Fatalf("PerRPCCredentials Subscribe Recv = (%v, %v), want initial update", resp, recvErr)
	}

	unauthCases := []struct {
		name string
		opts []grpc.DialOption
	}{
		{
			name: "missing per-RPC credentials",
			opts: []grpc.DialOption{grpc.WithTransportCredentials(tlsCreds)},
		},
		{
			name: "wrong per-RPC credentials",
			opts: []grpc.DialOption{
				grpc.WithTransportCredentials(tlsCreds),
				grpc.WithPerRPCCredentials(userPassPerRPCCreds{username: ocTestUser, password: ocTestWrongPass}),
			},
		},
	}
	for _, tc := range unauthCases {
		t.Run(tc.name, func(t *testing.T) {
			badConn, dialErr := grpc.NewClient(srv.Address(), tc.opts...)
			if dialErr != nil {
				t.Fatalf("dial %s: %v", tc.name, dialErr)
			}
			t.Cleanup(func() { _ = badConn.Close() })
			badClient := gpb.NewGNMIClient(badConn)

			if _, err := badClient.Capabilities(t.Context(), &gpb.CapabilityRequest{}); status.Code(err) != codes.Unauthenticated {
				t.Errorf("Capabilities code = %v (%v), want Unauthenticated", status.Code(err), err)
			}
			if _, err := badClient.Get(t.Context(), &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}); status.Code(err) != codes.Unauthenticated {
				t.Errorf("Get code = %v (%v), want Unauthenticated", status.Code(err), err)
			}
			badStream, openErr := badClient.Subscribe(t.Context())
			if openErr != nil {
				if status.Code(openErr) != codes.Unauthenticated {
					t.Errorf("Subscribe open code = %v (%v), want Unauthenticated", status.Code(openErr), openErr)
				}
				return
			}
			_ = badStream.Send(subReq)
			if _, recvErr := badStream.Recv(); status.Code(recvErr) != codes.Unauthenticated {
				t.Errorf("Subscribe Recv code = %v (%v), want Unauthenticated", status.Code(recvErr), recvErr)
			}
		})
	}
}

// VALIDATES: gNMI enforces TLS 1.2+ encryption, rejects TLS 1.1 and plaintext clients, and refuses non-loopback unencrypted startup.
// PREVENTS: TLS downgrade below 1.2 or unencrypted non-loopback gNMI communication.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-9 positive -- Server.Serve encrypts gNMI communication using TLS 1.2 or later (loadTLSCredentials sets MinVersion: tls.VersionTLS12), completing TLS 1.2 handshakes and authenticated RPCs over the encrypted channel.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-9 negative -- a client restricted to TLS 1.1 fails the TLS handshake against the TLS gNMI listener, a plaintext gRPC client fails against it, and a non-loopback listener without TLS is refused by checkGNMIListenAddr before binding.
func TestOpenConfigGNMIAuthTLS12Encryption(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "tls12")

	srv := NewServer(Config{
		ListenAddr:    ocTestWildcardAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: newTransportTestAuth(),
	}, treeFunc(newRouterIDTree()), nil, yangloader.DefaultLoader, nil)
	startTestServer(t, srv)

	_, port, err := net.SplitHostPort(srv.Address())
	if err != nil {
		t.Fatalf("split bound address %q: %v", srv.Address(), err)
	}
	dialAddr := net.JoinHostPort("127.0.0.1", port)

	var negotiated atomic.Uint32
	tls12Cfg := &tls.Config{
		RootCAs:    loadCertPool(t, certFile),
		MinVersion: tls.VersionTLS12,
		MaxVersion: tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			negotiated.Store(uint32(state.Version))
			return nil
		},
	}
	conn, err := grpc.NewClient(dialAddr, grpc.WithTransportCredentials(credentials.NewTLS(tls12Cfg)))
	if err != nil {
		t.Fatalf("dial TLS 1.2 gNMI server: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ctx := metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass)
	if _, err := gpb.NewGNMIClient(conn).Capabilities(ctx, &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("TLS 1.2 Capabilities failed: %v", err)
	}
	if got := uint16(negotiated.Load()); got != tls.VersionTLS12 {
		t.Fatalf("negotiated TLS protocol = 0x%x, want TLS 1.2 (0x%x)", got, tls.VersionTLS12)
	}

	// TLS 1.1 client must fail the handshake.
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 2 * time.Second},
		Config: &tls.Config{
			MinVersion:         tls.VersionTLS10,
			MaxVersion:         tls.VersionTLS11,
			InsecureSkipVerify: true, //nolint:gosec // testing server rejection of TLS 1.1
		},
	}
	if badConn, tlsErr := dialer.DialContext(t.Context(), "tcp", dialAddr); tlsErr == nil {
		_ = badConn.Close()
		t.Fatal("TLS 1.1 client completed handshake against gNMI server, want refusal")
	}

	// Plaintext gRPC client must fail against the TLS listener.
	plainCtx, plainCancel := context.WithTimeout(ctx, 2*time.Second)
	defer plainCancel()
	if _, plainErr := dialTestServer(t, dialAddr).Capabilities(plainCtx, &gpb.CapabilityRequest{}); plainErr == nil {
		t.Fatal("plaintext gRPC client completed Capabilities against TLS gNMI listener")
	}

	// Non-loopback listener without TLS must be refused before binding.
	unencryptedSrv := NewServer(Config{
		ListenAddr:    ocTestWildcardAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		Authenticator: newTransportTestAuth(),
	}, treeFunc(zeconfig.NewTree()), nil, yangloader.DefaultLoader, nil)
	refusalErr := serveExpectRefusal(t, unencryptedSrv)
	if !strings.Contains(refusalErr.Error(), "requires TLS") {
		t.Fatalf("non-loopback refusal = %q, want substring %q", refusalErr.Error(), "requires TLS")
	}
}

// VALIDATES: a gNMI channel executes RPCs only after TLS encryption is established.
// PREVENTS: RPC handlers executing over an unencrypted or failed-handshake connection.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-10 positive -- a TLS gNMI channel becomes usable for Get RPCs once the TLS 1.2+ handshake completes (HandshakeComplete is true before RPC execution).
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-10 negative -- an unencrypted plaintext gRPC client or a client whose TLS handshake fails (untrusted server certificate) cannot use the gNMI channel and never reaches the Get handler.
func TestOpenConfigGNMIAuthEncryptedBeforeUsable(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "encrypted-before-use")

	tree := newRouterIDTree()
	var treeReads atomic.Int64
	countingTree := func() *zeconfig.Tree {
		treeReads.Add(1)
		return tree
	}

	srv := NewServer(Config{
		ListenAddr:    ocTestLoopbackAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: newTransportTestAuth(),
	}, countingTree, nil, yangloader.DefaultLoader, nil)
	startTestServer(t, srv)

	routerIDPath := &gpb.Path{Elem: []*gpb.PathElem{{Name: "bgp"}, {Name: "router-id"}}}
	getReq := &gpb.GetRequest{Encoding: gpb.Encoding_JSON_IETF, Path: []*gpb.Path{routerIDPath}}
	authedCtx := metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass)

	// Unencrypted plaintext client cannot reach Get.
	plainCtx, plainCancel := context.WithTimeout(authedCtx, 2*time.Second)
	defer plainCancel()
	if _, err := dialTestServer(t, srv.Address()).Get(plainCtx, getReq); err == nil {
		t.Fatal("plaintext Get succeeded against TLS gNMI server")
	}
	if treeReads.Load() != 0 {
		t.Fatalf("plaintext Get reached config tree %d times, want 0", treeReads.Load())
	}

	// Client whose TLS handshake fails (empty RootCAs rejects self-signed server cert) cannot reach Get.
	untrustedConn, err := grpc.NewClient(srv.Address(), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:    x509.NewCertPool(),
		MinVersion: tls.VersionTLS12,
	})))
	if err != nil {
		t.Fatalf("create untrusted TLS client: %v", err)
	}
	t.Cleanup(func() { _ = untrustedConn.Close() })
	untrustedCtx, untrustedCancel := context.WithTimeout(authedCtx, 2*time.Second)
	defer untrustedCancel()
	if _, err := gpb.NewGNMIClient(untrustedConn).Get(untrustedCtx, getReq); err == nil {
		t.Fatal("Get succeeded with failed TLS handshake")
	}
	if treeReads.Load() != 0 {
		t.Fatalf("failed-TLS Get reached config tree %d times, want 0", treeReads.Load())
	}

	// Once TLS 1.2+ handshake completes, Get executes and returns the configured value.
	var encryptedBeforeRPC atomic.Bool
	trustedConn, err := grpc.NewClient(srv.Address(), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:    loadCertPool(t, certFile),
		MinVersion: tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			if state.Version >= tls.VersionTLS12 && treeReads.Load() == 0 {
				encryptedBeforeRPC.Store(true)
			}
			return nil
		},
	})))
	if err != nil {
		t.Fatalf("dial trusted TLS gNMI server: %v", err)
	}
	t.Cleanup(func() { _ = trustedConn.Close() })

	var peerInfo peer.Peer
	resp, err := gpb.NewGNMIClient(trustedConn).Get(authedCtx, getReq, grpc.Peer(&peerInfo))
	if err != nil {
		t.Fatalf("encrypted Get failed: %v", err)
	}
	if !encryptedBeforeRPC.Load() {
		t.Fatal("Get completed without TLS 1.2+ handshake running before RPC")
	}
	tlsInfo, ok := peerInfo.AuthInfo.(credentials.TLSInfo)
	if !ok || !tlsInfo.State.HandshakeComplete || tlsInfo.State.Version < tls.VersionTLS12 {
		t.Fatalf("Get peer AuthInfo = %T (complete=%v, proto=0x%x), want completed TLS 1.2+", peerInfo.AuthInfo, tlsInfo.State.HandshakeComplete, tlsInfo.State.Version)
	}
	if treeReads.Load() != 1 {
		t.Fatalf("encrypted Get read config tree %d times, want 1", treeReads.Load())
	}
	if got := resp.GetNotification()[0].GetUpdate()[0].GetVal().GetStringVal(); got != ocTestRouterID {
		t.Fatalf("Get router-id = %q, want %q", got, ocTestRouterID)
	}
}

// VALIDATES: gNMI never falls back to unencrypted communication on broken TLS config or clear-text client attempts.
// PREVENTS: silent clear-text downgrade when a TLS file is missing, unreadable, partial, or mismatched.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-12 positive -- a valid TLS certificate and key pair starts an encrypted gNMI listener that serves authenticated TLS RPCs.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-12 negative -- broken, partial, or missing TLS material causes Server.Serve to refuse startup without falling back to an unencrypted listener, and a running TLS listener rejects clear-text gRPC clients without downgrading.
func TestOpenConfigGNMIAuthNoUnencryptedFallback(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "no-fallback")
	_, otherKeyFile := writeTestKeyPair(t, dir, "no-fallback-other")
	missingFile := filepath.Join(dir, "absent.pem")

	fallbackCases := []struct {
		name string
		cfg  Config
	}{
		{"cert only", Config{ListenAddr: ocTestLoopbackAddr, AuthMode: zeconfig.GNMIAuthModeUser, CertFile: certFile, Authenticator: newTransportTestAuth()}},
		{"key only", Config{ListenAddr: ocTestLoopbackAddr, AuthMode: zeconfig.GNMIAuthModeUser, KeyFile: keyFile, Authenticator: newTransportTestAuth()}},
		{"unreadable cert", Config{ListenAddr: ocTestLoopbackAddr, AuthMode: zeconfig.GNMIAuthModeUser, CertFile: missingFile, KeyFile: keyFile, Authenticator: newTransportTestAuth()}},
		{"mismatched pair", Config{ListenAddr: ocTestLoopbackAddr, AuthMode: zeconfig.GNMIAuthModeUser, CertFile: certFile, KeyFile: otherKeyFile, Authenticator: newTransportTestAuth()}},
		{"non-loopback without TLS", Config{ListenAddr: ocTestWildcardAddr, AuthMode: zeconfig.GNMIAuthModeUser, Authenticator: newTransportTestAuth()}},
	}
	for _, tc := range fallbackCases {
		t.Run(tc.name, func(t *testing.T) {
			badSrv := NewServer(tc.cfg, treeFunc(zeconfig.NewTree()), nil, yangloader.DefaultLoader, nil)
			_ = serveExpectRefusal(t, badSrv)
		})
	}

	srv := NewServer(Config{
		ListenAddr:    ocTestLoopbackAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: newTransportTestAuth(),
	}, treeFunc(zeconfig.NewTree()), nil, yangloader.DefaultLoader, nil)
	startTestServer(t, srv)

	ctx := metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass)
	if _, err := dialTLSTestServer(t, srv.Address(), certFile).Capabilities(ctx, &gpb.CapabilityRequest{}); err != nil {
		t.Fatalf("TLS Capabilities failed: %v", err)
	}

	clearCtx, clearCancel := context.WithTimeout(ctx, 2*time.Second)
	defer clearCancel()
	if _, err := dialTestServer(t, srv.Address()).Capabilities(clearCtx, &gpb.CapabilityRequest{}); err == nil {
		t.Fatal("clear-text client completed Capabilities against TLS listener (fallback to unencrypted)")
	}
}

// VALIDATES: STREAM telemetry authenticates once at stream open and does not re-authenticate each telemetry message.
// PREVENTS: redundant per-notification username/password AAA calls during an active Subscribe stream.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-21 positive -- an authenticated TLS STREAM Subscribe RPC authenticates credentials once at stream open and delivers multiple telemetry Notification messages without calling Authenticator.Authenticate per message.
func TestOpenConfigGNMIAuthNoPerMessageTelemetryAuth(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "no-per-msg-auth")

	auth := newTransportTestAuth()
	notifier := NewChangeNotifier()
	srv := NewServer(Config{
		ListenAddr:    ocTestLoopbackAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: auth,
	}, treeFunc(newRouterIDTree()), nil, yangloader.DefaultLoader, notifier)
	startTestServer(t, srv)

	client := dialTLSTestServer(t, srv.Address(), certFile)
	streamCtx, cancel := context.WithCancel(metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass))
	defer cancel()

	stream, err := client.Subscribe(streamCtx)
	if err != nil {
		t.Fatalf("open TLS STREAM Subscribe: %v", err)
	}
	if sendErr := stream.Send(&gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{
				Encoding: gpb.Encoding_JSON_IETF,
				Mode:     gpb.SubscriptionList_STREAM,
			},
		},
	}); sendErr != nil {
		t.Fatalf("send STREAM SubscribeRequest: %v", sendErr)
	}
	waitForNotifierClients(t, notifier, 1)

	const messageCount = 5
	for i := range messageCount {
		notifier.Notify(&gpb.Notification{
			Timestamp: int64(i + 1),
			Update: []*gpb.Update{{
				Path: &gpb.Path{Elem: []*gpb.PathElem{{Name: "telemetry"}}},
				Val:  &gpb.TypedValue{Value: &gpb.TypedValue_UintVal{UintVal: uint64(i + 1)}},
			}},
		})
		resp, recvErr := stream.Recv()
		if recvErr != nil {
			t.Fatalf("telemetry message %d Recv failed: %v", i, recvErr)
		}
		if got := resp.GetUpdate().GetUpdate()[0].GetVal().GetUintVal(); got != uint64(i+1) {
			t.Fatalf("telemetry message %d value = %d, want %d", i, got, i+1)
		}
	}

	if calls := auth.callCount(); calls != 1 {
		t.Fatalf("Authenticator.Authenticate calls for %d telemetry messages = %d, want 1 (stream open only)", messageCount, calls)
	}
}

// VALIDATES: telemetry notifications travel only over a previously authenticated encrypted gRPC stream.
// PREVENTS: telemetry leaking over plaintext connections, unauthenticated streams, or streams whose caller authentication was revoked.
//
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-22 positive -- over a TLS 1.2+ gRPC channel, an authenticated STREAM Subscribe RPC receives telemetry Notifications delivered on that encrypted stream.
// RFC requirement: OPENCONFIG-GNMI-AUTHENTICATION-x-22 negative -- plaintext Subscribe clients, unauthenticated TLS Subscribe clients, and previously authenticated local STREAM clients whose credentials are revoked receive no telemetry Notifications and terminate with an error (codes.Unauthenticated for unauthenticated or revoked streams).
func TestOpenConfigGNMIAuthTelemetryOverAuthenticatedTLSStream(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeTestKeyPair(t, dir, "telemetry-stream")

	var mu sync.Mutex
	liveUsers := []aaa.UserCredential{{Name: ocTestUser, UserGeneration: 1}}
	localUsersFn := func() ([]aaa.UserCredential, error) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(liveUsers), nil
	}
	auth := &stubAuthenticator{
		fn: func(req aaa.AuthRequest) (aaa.AuthResult, error) {
			if req.Username == ocTestUser && req.Password == ocTestPass {
				return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal, UserGeneration: 1}, nil
			}
			return aaa.AuthResult{}, aaa.ErrAuthRejected
		},
	}

	notifier := NewChangeNotifier()
	srv := NewServer(Config{
		ListenAddr:    ocTestLoopbackAddr,
		AuthMode:      zeconfig.GNMIAuthModeUser,
		CertFile:      certFile,
		KeyFile:       keyFile,
		Authenticator: auth,
		LocalUsers:    localUsersFn,
	}, treeFunc(newRouterIDTree()), nil, yangloader.DefaultLoader, notifier)
	srv.streamRevocationPeriod = 20 * time.Millisecond
	startTestServer(t, srv)

	streamSubReq := &gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{
				Encoding: gpb.Encoding_JSON_IETF,
				Mode:     gpb.SubscriptionList_STREAM,
			},
		},
	}

	// Negative 1: plaintext Subscribe client against TLS server fails and cannot subscribe.
	plainCtx, plainCancel := context.WithTimeout(
		metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass),
		2*time.Second,
	)
	defer plainCancel()
	if plainStream, err := dialTestServer(t, srv.Address()).Subscribe(plainCtx); err == nil {
		_ = plainStream.Send(streamSubReq)
		if _, recvErr := plainStream.Recv(); recvErr == nil {
			t.Fatal("plaintext Subscribe received telemetry over TLS server")
		}
	}

	// Negative 2: unauthenticated TLS Subscribe client is rejected with Unauthenticated.
	tlsClient := dialTLSTestServer(t, srv.Address(), certFile)
	if unauthStream, err := tlsClient.Subscribe(t.Context()); err == nil {
		_ = unauthStream.Send(streamSubReq)
		if _, recvErr := unauthStream.Recv(); status.Code(recvErr) != codes.Unauthenticated {
			t.Fatalf("unauthenticated TLS Subscribe Recv code = %v (%v), want Unauthenticated", status.Code(recvErr), recvErr)
		}
	} else if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated TLS Subscribe open code = %v (%v), want Unauthenticated", status.Code(err), err)
	}

	// Positive: authenticated TLS STREAM client receives telemetry notification.
	authedCtx, authedCancel := context.WithCancel(metadata.AppendToOutgoingContext(t.Context(), "username", ocTestUser, "password", ocTestPass))
	defer authedCancel()
	stream, err := tlsClient.Subscribe(authedCtx)
	if err != nil {
		t.Fatalf("open authenticated TLS STREAM Subscribe: %v", err)
	}
	if sendErr := stream.Send(streamSubReq); sendErr != nil {
		t.Fatalf("send STREAM request: %v", sendErr)
	}
	waitForNotifierClients(t, notifier, 1)

	notifier.NotifyConfigReload()
	msg, err := stream.Recv()
	if err != nil || msg.GetUpdate() == nil {
		t.Fatalf("authenticated TLS STREAM Recv = (%v, %v), want telemetry notification", msg, err)
	}

	// Negative 3: once caller credentials are revoked, subsequent telemetry is withheld and stream ends with Unauthenticated.
	mu.Lock()
	liveUsers = nil
	mu.Unlock()
	notifier.NotifyConfigReload()
	if _, err := stream.Recv(); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("revoked STREAM Recv code = %v (%v), want Unauthenticated", status.Code(err), err)
	}
}
