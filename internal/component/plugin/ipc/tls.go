// Design: docs/architecture/api/process-protocol.md — TLS transport for external plugins
// Related: rpc.go — PluginConn typed RPC wrapper
// Related: socketpair.go — package marker for plugin IPC
// Related: ../process/process.go — startExternal calls ExpectPlugin before forking, then Wait
// Related: ../../../../pkg/plugin/sdk/sdk.go — NewFromTLSEnv dials TLS and calls SendAuth
// Related: ../acceptor.go — NewHubAcceptor issues the served leaf from the daemon root

package ipc

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errAuthFailedInvalidToken      = errors.New("auth failed: invalid token")
	errNoListenAddressesConfigured = errors.New("no listen addresses configured")
	errAcceptorStopped             = errors.New("acceptor stopped")

	// errNoTrustAnchor and errTrustAnchorNotPEM refuse a client config that has
	// nothing to validate the engine against. Neither is a fallback: a config
	// with no anchor accepts whatever answered on the address, which is what
	// the certificate authority exists to replace.
	errNoTrustAnchor     = errors.New("no certificate authority root supplied")
	errTrustAnchorNotPEM = errors.New("certificate authority root is not a PEM certificate")

	// errNoCertificateSource refuses a listener with nothing to present. A
	// tls.Config carrying neither Certificates nor GetCertificate fails every
	// handshake with "no certificates configured", one layer away from the
	// caller that built it.
	errNoCertificateSource = errors.New("no certificate source for the TLS listener")
)

// setTCPNoDelay disables Nagle's algorithm on a connection if it wraps a TCP socket.
// Plugin IPC uses small request-response messages where Nagle adds latency
// without batching benefit.
func setTCPNoDelay(conn net.Conn) {
	type tcpConner interface{ NetConn() net.Conn }
	c := conn
	// Unwrap TLS to get the underlying TCP connection.
	if tc, ok := c.(tcpConner); ok {
		c = tc.NetConn()
	}
	if tcp, ok := c.(*net.TCPConn); ok {
		_ = tcp.SetNoDelay(true)
	}
}

// MaxAuthFrameSize is the maximum size of an auth RPC frame (4 KB).
const MaxAuthFrameSize = 4096

// authMethod is the RPC method name for the auth handshake.
const authMethod = "auth"

// authParams is the JSON payload for the #0 auth RPC.
type authParams struct {
	Token string `json:"token"`
	Name  string `json:"name"`
}

// Authenticate reads the first RPC from conn and validates the auth token.
// Returns the plugin name on success. The context deadline controls the
// auth timeout -- unauthenticated connections are closed when ctx expires.
// On failure, the connection is closed and an error is returned.
//
// Uses byte-by-byte reading to avoid buffering ahead into the connection.
// This ensures the underlying net.Conn is clean for the caller to wrap
// in rpc.Conn + MuxConn without data loss from scanner buffering.
func Authenticate(ctx context.Context, conn net.Conn, expectedToken string) (string, error) {
	// Set read deadline from context to enforce auth timeout.
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetReadDeadline(deadline); err != nil {
			conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
			return "", fmt.Errorf("set auth deadline: %w", err)
		}
	}

	// Read auth frame byte-by-byte to avoid buffering ahead.
	// No bufio.Scanner -- prevents stealing data from the production reader.
	line, err := ReadLineRaw(conn, MaxAuthFrameSize)
	if err != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("read auth request: %w", err)
	}

	// Clear deadline after successful read.
	if clearErr := conn.SetReadDeadline(time.Time{}); clearErr != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("clear auth deadline: %w", clearErr)
	}

	id, verb, payload, parseErr := rpc.ParseLine(line)
	if parseErr != nil {
		writeErrorRaw(conn, 0, "malformed auth request")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: %w", parseErr)
	}

	if verb != authMethod {
		writeErrorRaw(conn, id, "expected auth")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: expected method auth, got %q", verb)
	}

	var params authParams
	if err := json.Unmarshal(payload, &params); err != nil {
		writeErrorRaw(conn, id, "malformed auth params")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: malformed params: %w", err)
	}

	got := sha256.Sum256([]byte(params.Token))
	want := sha256.Sum256([]byte(expectedToken))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		writeErrorRaw(conn, id, "auth failed")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", errAuthFailedInvalidToken
	}

	if !ValidPluginName(params.Name) {
		writeErrorRaw(conn, id, "invalid plugin name")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: invalid plugin name %q", params.Name)
	}

	// Send OK response directly (no rpc.Conn to avoid reader goroutine).
	if _, writeErr := conn.Write(append(rpc.FormatOK(id), '\n')); writeErr != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("send auth ok: %w", writeErr)
	}

	return params.Name, nil
}

// AuthenticateWithLookup reads the first RPC from conn and validates the auth token
// using a per-name secret lookup. The lookup function returns the expected secret
// for the given name, or false if the name is unknown. This supports per-client
// secrets where each managed client has its own token.
//
// Falls back to sharedSecret if lookup returns false (plugin connections use shared secret).
// An empty expected token never authenticates: a name the lookup does not know,
// when sharedSecret is empty, is refused with AuthRefusedNoSecret.
func AuthenticateWithLookup(ctx context.Context, conn net.Conn, sharedSecret string, lookup func(name string) (string, bool)) (string, error) {
	return authenticateJudged(ctx, conn, func(name, token string) error {
		return judgeSecret(name, token, sharedSecret, lookup)
	})
}

// judgeSecret answers nil when token is the secret bound to name: the one that
// lookup finds, else sharedSecret. Any other token is an *AuthRefusal.
func judgeSecret(name, token, sharedSecret string, lookup func(name string) (string, bool)) error {
	// Try per-client secret first, fall back to shared secret.
	expectedToken := sharedSecret
	if lookup != nil {
		if clientSecret, found := lookup(name); found {
			expectedToken = clientSecret
		}
	}

	// An empty expected token never authenticates. A caller with no shared
	// secret (the managed config server takes per-client secrets only) leaves
	// expectedToken empty for every name its lookup does not know, and an empty
	// token hashes equal to it: without this refusal any claimed name would
	// connect by sending no token at all.
	if expectedToken == "" {
		return &AuthRefusal{Claimed: name, Cause: AuthRefusedNoSecret}
	}

	got := sha256.Sum256([]byte(token))
	want := sha256.Sum256([]byte(expectedToken))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		return &AuthRefusal{Claimed: name, Cause: AuthRefusedToken}
	}
	return nil
}

// authenticateJudged reads the first RPC from conn and asks judge about the
// name it claims and the token it sends. It answers the name when judge
// answers nil, and the error of judge otherwise. judge MUST NOT put the token
// in its error, which reaches the log. On failure, conn is closed.
func authenticateJudged(ctx context.Context, conn net.Conn, judge func(name, token string) error) (string, error) {
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetReadDeadline(deadline); err != nil {
			conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
			return "", fmt.Errorf("set auth deadline: %w", err)
		}
	}

	line, err := ReadLineRaw(conn, MaxAuthFrameSize)
	if err != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("read auth request: %w", err)
	}

	if clearErr := conn.SetReadDeadline(time.Time{}); clearErr != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("clear auth deadline: %w", clearErr)
	}

	id, verb, payload, parseErr := rpc.ParseLine(line)
	if parseErr != nil {
		writeErrorRaw(conn, 0, "malformed auth request")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: %w", parseErr)
	}

	if verb != authMethod {
		writeErrorRaw(conn, id, "expected auth")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: expected method auth, got %q", verb)
	}

	var params authParams
	if err := json.Unmarshal(payload, &params); err != nil {
		writeErrorRaw(conn, id, "malformed auth params")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: malformed params: %w", err)
	}

	if !ValidPluginName(params.Name) {
		writeErrorRaw(conn, id, "invalid plugin name")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", &AuthRefusal{Claimed: params.Name, Cause: AuthRefusedName}
	}

	if judgeErr := judge(params.Name, params.Token); judgeErr != nil {
		writeErrorRaw(conn, id, "auth failed")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", judgeErr
	}

	if _, writeErr := conn.Write(append(rpc.FormatOK(id), '\n')); writeErr != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("send auth ok: %w", writeErr)
	}

	return params.Name, nil
}

// ReadLineRaw reads bytes one at a time until newline or maxSize.
// Avoids bufio.Scanner to prevent buffering ahead into the connection.
func ReadLineRaw(conn net.Conn, maxSize int) ([]byte, error) {
	buf := make([]byte, 0, 256)
	b := make([]byte, 1)
	for {
		n, err := conn.Read(b)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		if b[0] == '\n' {
			return buf, nil
		}
		buf = append(buf, b[0])
		if len(buf) >= maxSize {
			return nil, fmt.Errorf("auth frame exceeds %d bytes", maxSize)
		}
	}
}

// writeErrorRaw writes an error response directly to conn without creating rpc.Conn.
func writeErrorRaw(conn net.Conn, id uint64, message string) {
	payload := rpc.NewErrorPayload("error", message)
	line := rpc.FormatError(id, payload)
	_, _ = conn.Write(append(line, '\n')) //nolint:errcheck // best-effort error response
}

// SendAuth sends the auth RPC to the engine as #0 auth {"token":"...","name":"..."}.
// Writes directly to conn without creating rpc.Conn (avoids reader goroutine leak).
func SendAuth(_ context.Context, conn net.Conn, token, name string) error {
	params := authParams{Token: token, Name: name}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("marshal auth params: %w", err)
	}

	line := rpc.FormatRequest(0, authMethod, paramsJSON)
	if _, writeErr := conn.Write(append(line, '\n')); writeErr != nil {
		return fmt.Errorf("send auth: %w", writeErr)
	}
	return nil
}

// authenticateWithName reads the first RPC from conn and validates that both
// the auth token and the plugin name match the expected values. This enforces
// name binding: a plugin cannot use its token to impersonate another plugin.
// On failure, the connection is closed and an error is returned.
func authenticateWithName(ctx context.Context, conn net.Conn, expectedToken, expectedName string) (string, error) {
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetReadDeadline(deadline); err != nil {
			conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
			return "", fmt.Errorf("set auth deadline: %w", err)
		}
	}

	line, err := ReadLineRaw(conn, MaxAuthFrameSize)
	if err != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("read auth request: %w", err)
	}

	if clearErr := conn.SetReadDeadline(time.Time{}); clearErr != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("clear auth deadline: %w", clearErr)
	}

	id, verb, payload, parseErr := rpc.ParseLine(line)
	if parseErr != nil {
		writeErrorRaw(conn, 0, "malformed auth request")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: %w", parseErr)
	}

	if verb != authMethod {
		writeErrorRaw(conn, id, "expected auth")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: expected method auth, got %q", verb)
	}

	var params authParams
	if err := json.Unmarshal(payload, &params); err != nil {
		writeErrorRaw(conn, id, "malformed auth params")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: malformed params: %w", err)
	}

	if !ValidPluginName(params.Name) {
		writeErrorRaw(conn, id, "invalid plugin name")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: invalid plugin name %q", params.Name)
	}

	got := sha256.Sum256([]byte(params.Token))
	want := sha256.Sum256([]byte(expectedToken))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		writeErrorRaw(conn, id, "auth failed")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", errAuthFailedInvalidToken
	}

	// Name binding: the presented name must match what the engine expects for this token.
	if params.Name != expectedName {
		writeErrorRaw(conn, id, "auth failed")
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("auth failed: name mismatch (expected %q)", expectedName)
	}

	if _, writeErr := conn.Write(append(rpc.FormatOK(id), '\n')); writeErr != nil {
		conn.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
		return "", fmt.Errorf("send auth ok: %w", writeErr)
	}

	return params.Name, nil
}

// TLSConfigWithRoot returns a TLS client config that validates the server's
// certificate chain against rootPEM and nothing else. rootPEM is the daemon's
// certificate authority root, which reaches an external plugin process in its
// environment and a managed client through its pki ca block.
//
// It FAILS CLOSED. An absent root and an unparsable one each return an error
// and no config, so there is no state in which a caller holds a usable config
// it cannot verify a peer with. The pinning this replaced answered an empty
// fingerprint with InsecureSkipVerify and no comparison, which accepted
// whatever answered on the address.
//
// The returned config sets no ServerName: crypto/tls takes it from the dial
// address, so the leaf's SANs are what the peer is checked against. It also
// applies the RFC 5280 path rules crypto/x509 leaves out (certpath.Enforce).
func TLSConfigWithRoot(rootPEM []byte) (*tls.Config, error) {
	if len(bytes.TrimSpace(rootPEM)) == 0 {
		return nil, errNoTrustAnchor
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(rootPEM) {
		return nil, errTrustAnchorNotPEM
	}

	return certpath.Enforce(&tls.Config{
		RootCAs:          pool,
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: selfcert.DefaultCurvePreferences(),
	}), nil
}

// StartListeners creates TLS listeners on each of the given addresses.
// Returns all listeners on success, or an error if any address fails to bind.
// Returns an error if addrs is empty.
// On error, all successfully created listeners are closed before returning.
//
// getCertificate answers the certificate for EACH handshake, as
// tls.Config.GetCertificate. A fixed Certificates entry was what let a listener
// that outlives one leaf keep presenting the expired one: the leaves Ze issues
// for its own components live 24 hours and a router runs for months.
// plugin.ServingLeaf is the production implementation and reissues on demand.
func StartListeners(addrs []string, getCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)) ([]net.Listener, error) {
	if len(addrs) == 0 {
		return nil, errNoListenAddressesConfigured
	}
	if getCertificate == nil {
		return nil, errNoCertificateSource
	}

	tlsConf := &tls.Config{
		GetCertificate:   getCertificate,
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: selfcert.DefaultCurvePreferences(),
	}

	var listeners []net.Listener
	var lc net.ListenConfig
	for _, addr := range addrs {
		rawLn, err := lc.Listen(context.Background(), "tcp", addr)
		if err != nil {
			// Clean up already-started listeners.
			for _, prev := range listeners {
				prev.Close() //nolint:errcheck,gosec // best-effort cleanup on error path
			}
			return nil, fmt.Errorf("listen %s: %w", addr, err)
		}
		// Wrap the raw TCP socket with sourceaccess.NewListener BEFORE TLS so
		// refused sources are closed before any TLS handshake begins.
		counts := &sourceaccess.Counters{Report: countHubSourceRefusal}
		saLn := sourceaccess.NewListener(rawLn, openHubPolicy(), counts)
		tlsLn := tls.NewListener(saLn, tlsConf)
		listeners = append(listeners, &sourceAccessTLSListener{
			Listener: tlsLn,
			access:   saLn,
			counts:   counts,
		})
	}

	return listeners, nil
}

// maxPendingConns limits concurrent unauthenticated connections.
const maxPendingConns = 32

// PluginAcceptor manages a TLS listener and routes authenticated connections
// to waiting plugin processes. The token of a connection says which copy of a
// plugin connects, so a token and a waiter each belong to one instancekey.Key.
// The server creates one acceptor from the hub config and shares it with all
// external processes.
type PluginAcceptor struct {
	listener     net.Listener
	access       *sourceaccess.Listener
	accessCounts *sourceaccess.Counters
	secret       string
	secretLookup func(name string) (string, bool) // Per-client secret lookup (nil = shared secret only)
	pluginTokens map[instancekey.Key]string       // The random token of each copy of a plugin
	tokenMu      sync.Mutex                       // Protects pluginTokens
	rootPEM      []byte                           // CA root a plugin validates the served leaf against
	pending      sync.Map                         // instancekey.Key -> chan net.Conn
	sem          chan struct{}
	ctx          context.Context
	cancel       context.CancelFunc
}

// NewPluginAcceptor creates an acceptor that authenticates connections on the
// given listener using the shared secret. Call Start() to begin accepting.
// rootPEM is the certificate authority root that issued the listener's leaf;
// startExternal hands it to each child process, which validates the chain
// against it.
func NewPluginAcceptor(listener net.Listener, secret string, rootPEM []byte) *PluginAcceptor {
	ctx, cancel := context.WithCancel(context.Background())
	var access *sourceaccess.Listener
	var counts *sourceaccess.Counters
	switch wrapped := listener.(type) {
	case *sourceAccessTLSListener:
		access = wrapped.access
		counts = wrapped.counts
	default:
		counts = &sourceaccess.Counters{Report: countHubSourceRefusal}
		access = sourceaccess.NewListener(listener, openHubPolicy(), counts)
		listener = access
	}
	return &PluginAcceptor{
		listener:     listener,
		access:       access,
		accessCounts: counts,
		secret:       secret,
		pluginTokens: make(map[instancekey.Key]string),
		rootPEM:      rootPEM,
		sem:          make(chan struct{}, maxPendingConns),
		ctx:          ctx,
		cancel:       cancel,
	}
}

// SetSourceAccess atomically replaces the acceptor's source-access policy
// without rebinding the listener or closing established plugin connections.
// Passing nil fails closed (refuses every subsequent connection). Safe for
// concurrent use.
func (pa *PluginAcceptor) SetSourceAccess(policy *sourceaccess.Policy) {
	pa.access.SetPolicy(policy)
}

// sourceAccessCounters returns the acceptor's source-access refusal counters.
// Safe for concurrent use.
func (pa *PluginAcceptor) sourceAccessCounters() *sourceaccess.Counters {
	return pa.accessCounts
}

// SetSecretLookup sets a per-client secret lookup function.
// When set, auth first checks per-client secrets by name, falling back
// to the shared secret if the name is not found in the lookup.
func (pa *PluginAcceptor) SetSecretLookup(lookup func(name string) (string, bool)) {
	pa.secretLookup = lookup
}

// Addr returns the listener's address (useful when bound to port 0 in tests).
func (pa *PluginAcceptor) Addr() net.Addr {
	return pa.listener.Addr()
}

// Token returns the shared auth token. Used by startExternal to pass via env var.
func (pa *PluginAcceptor) Token() string {
	return pa.secret
}

// TokenForPlugin returns the random token of one copy of a plugin. Generates a
// new 32-byte token on first call for each key; subsequent calls return the
// same token. It answers instancekey.ErrUnstated, and no token, for a key whose
// network instance nobody stated. Safe for concurrent use.
func (pa *PluginAcceptor) TokenForPlugin(key instancekey.Key) (string, error) {
	if err := key.Validate(); err != nil {
		return "", err
	}

	pa.tokenMu.Lock()
	defer pa.tokenMu.Unlock()

	if token, ok := pa.pluginTokens[key]; ok {
		return token, nil
	}

	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return "", fmt.Errorf("generate plugin token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes[:])
	pa.pluginTokens[key] = token
	return token, nil
}

// RootPEM returns the certificate authority root that issued the served leaf.
// It is public material: a plugin process needs it to validate the chain, and
// it carries no private key.
func (pa *PluginAcceptor) RootPEM() []byte {
	return pa.rootPEM
}

// Start begins the accept loop in a goroutine. Each accepted connection is
// authenticated and routed to the matching PluginWaiter.
func (pa *PluginAcceptor) Start() {
	go pa.acceptLoop()
}

// Stop closes the listener and cancels the accept loop.
func (pa *PluginAcceptor) Stop() {
	pa.cancel()
	pa.listener.Close() //nolint:errcheck,gosec // shutdown cleanup
}

// PluginWaiter is one engine-side expectation that one copy of a plugin
// connects back. ExpectPlugin creates it before the plugin process exists, so a
// plugin that dials and authenticates before the engine reaches Wait is held for
// Wait rather than dropped for having no waiter. Not safe for concurrent use:
// one goroutine calls Wait or Cancel, once.
type PluginWaiter struct {
	acceptor *PluginAcceptor
	key      instancekey.Key
	ch       chan net.Conn
}

// ExpectPlugin registers the waiter for the copy that key names. It MUST be
// called before the process that dials back is started, and the caller MUST then
// call Wait, or Cancel when the process never started. A plugin that
// authenticates while no waiter is registered is closed (handleConn), so
// registering after the start loses every plugin that wins the race to the hub.
//
// A key whose network instance nobody stated registers nothing, and Wait
// answers the refusal.
func (pa *PluginAcceptor) ExpectPlugin(key instancekey.Key) *PluginWaiter {
	waiter := &PluginWaiter{acceptor: pa, key: key, ch: make(chan net.Conn, 1)}
	if key.Validate() == nil {
		pa.pending.Store(key, waiter.ch)
	}
	return waiter
}

// Wait blocks until the expected plugin has connected and authenticated, or
// until ctx expires or the acceptor stops. Returns the authenticated
// connection. It answers instancekey.ErrUnstated at once for a key whose network
// instance nobody stated. It MUST be called after ExpectPlugin, at most once.
func (w *PluginWaiter) Wait(ctx context.Context) (net.Conn, error) {
	if err := w.key.Validate(); err != nil {
		return nil, err
	}
	select {
	case conn := <-w.ch:
		w.acceptor.pending.CompareAndDelete(w.key, w.ch)
		return conn, nil
	case <-ctx.Done():
		w.Cancel()
		return nil, ctx.Err()
	case <-w.acceptor.ctx.Done():
		w.Cancel()
		return nil, errAcceptorStopped
	}
}

// Cancel withdraws the waiter, and closes a connection that was delivered to
// it and never taken. A caller whose plugin process failed to start MUST call
// it in place of Wait; Wait calls it when it gives up.
func (w *PluginWaiter) Cancel() {
	// CompareAndDelete leaves a later ExpectPlugin for the same key in place.
	w.acceptor.pending.CompareAndDelete(w.key, w.ch)
	// A connection may have been delivered between the give-up and the
	// delete, so the channel is drained and anything in it closed.
	w.acceptor.drainConnChan(w.ch)
}

// drainConnChan spawns a goroutine that waits for a connection on ch
// and closes it. Uses the acceptor context to avoid leaking the goroutine
// if no connection ever arrives (e.g., plugin process crashed before connecting).
func (pa *PluginAcceptor) drainConnChan(ch chan net.Conn) {
	go func() {
		select {
		case conn, ok := <-ch:
			if ok && conn != nil {
				conn.Close() //nolint:errcheck,gosec // close leaked connection
			}
		case <-pa.ctx.Done():
			// Acceptor stopped; no connection will arrive.
		}
	}()
}

// connectingCopy answers which copy of the plugin name connects with token. The
// token decides, because the message holds no network instance.
//
// A name with a token of its own never falls back to the client secret or to
// the shared secret, so a peer that knows only those cannot take the place of a
// copy that Ze started. Those secrets say nothing of an instance, so a name with
// no token is the copy in the default one.
func (pa *PluginAcceptor) connectingCopy(name, token string) (instancekey.Key, error) {
	owner, issued := pa.copyOfToken(name, token)
	if issued {
		if owner.Validate() != nil {
			return instancekey.Key{}, &AuthRefusal{Claimed: name, Cause: AuthRefusedToken}
		}
		return owner, nil
	}
	if err := judgeSecret(name, token, pa.secret, pa.secretLookup); err != nil {
		return instancekey.Key{}, err
	}
	return instancekey.New(instancekey.Default(), name)
}

// copyOfToken answers the copy of the plugin name that token belongs to, and
// whether Ze issued a token for any copy of that name. The key is the zero Key
// when token belongs to none of them. It compares with the token of every copy,
// so the time it takes does not say which one matched. Safe for concurrent use.
func (pa *PluginAcceptor) copyOfToken(name, token string) (key instancekey.Key, issued bool) {
	got := sha256.Sum256([]byte(token))
	pa.tokenMu.Lock()
	defer pa.tokenMu.Unlock()
	for candidate, expected := range pa.pluginTokens {
		if candidate.Name() != name {
			continue
		}
		issued = true
		want := sha256.Sum256([]byte(expected))
		if subtle.ConstantTimeCompare(got[:], want[:]) == 1 {
			key = candidate
		}
	}
	return key, issued
}

func (pa *PluginAcceptor) acceptLoop() {
	for {
		conn, err := pa.listener.Accept()
		if err != nil {
			if pa.ctx.Err() != nil {
				return // Acceptor stopped.
			}
			slog.Debug("acceptor: accept error", "error", err)
			continue
		}

		// Disable Nagle's algorithm for plugin IPC. Plugin RPCs are
		// small request-response messages; Nagle adds latency without
		// batching benefit.
		setTCPNoDelay(conn)

		// Limit concurrent unauthenticated connections.
		select {
		case pa.sem <- struct{}{}:
			go pa.handleConn(conn)
		case <-pa.ctx.Done():
			conn.Close() //nolint:errcheck,gosec // shutting down
			return
		}
	}
}

// handleConn authenticates one connect-back and hands it to the waiter for the
// plugin it names. A panic while it does so is contained here: the connection
// closes, the semaphore slot is released, and the acceptor keeps serving.
func (pa *PluginAcceptor) handleConn(conn net.Conn) {
	defer func() { <-pa.sem }() // Release semaphore slot.
	defer acceptorPanics().connectBack.Contain(
		func() taskguard.Context {
			return taskguard.Context{Unit: "plugin connect-back from " + conn.RemoteAddr().String()}
		},
		func(*taskguard.Panic) {
			conn.Close() //nolint:errcheck,gosec // the panic is the unit's end; a close error adds nothing
		},
	)

	authCtx, cancel := context.WithTimeout(pa.ctx, 10*time.Second)
	defer cancel()

	// The token of each copy provides natural name binding: it is compared only
	// with the tokens of the name the client claims, so an impersonation attempt
	// matches none of them.
	var key instancekey.Key
	_, err := authenticateJudged(authCtx, conn, func(name, token string) error {
		connecting, refused := pa.connectingCopy(name, token)
		key = connecting
		return refused
	})
	if err != nil {
		// Say something, to the log and to doctor. A guard that denies without
		// speaking does not exist (ai/rules/evidence.md). The commit now
		// refuses a name the form refuses, so this is reached by a config
		// written before that refusal, a process ze did not start, or a stale
		// token. The refusal names the claimed name and never the token.
		reportConnectBackRefused(conn.RemoteAddr().String(), err)
		return // Authenticate already closed conn on failure.
	}

	val, ok := pa.pending.LoadAndDelete(key)
	if !ok {
		// No one waits for this copy: the waiter left in a shutdown race, or the
		// copy is connected already and somebody used its token again. Benign in
		// the first case, so Debug rather than Warn -- but no longer silent.
		slog.Debug("acceptor: authenticated plugin has no waiter", "plugin", key.Name())
		conn.Close() //nolint:errcheck,gosec // unexpected plugin
		return
	}

	ch, chOK := val.(chan net.Conn)
	if !chOK {
		conn.Close() //nolint:errcheck,gosec // type assertion failed
		return
	}

	// Non-blocking send: if the waiter already left (context expired),
	// close the connection instead of leaking it in the channel buffer.
	select {
	case ch <- conn:
		// Delivered to the PluginWaiter.
	case <-pa.ctx.Done():
		conn.Close() //nolint:errcheck,gosec // acceptor stopped
	}
}
