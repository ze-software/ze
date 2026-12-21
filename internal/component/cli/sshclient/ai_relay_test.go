// Design: docs/architecture/ai-assistant.md -- reverse SSH AI relay tests
package sshclient

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

const (
	testAIKeyEnvVar = "ZE_TEST_AI_RELAY_API_KEY"
	testAIKeyValue  = "synthetic-laptop-token-001" // secret-scan: allow
	testAIModelName = "qwen2.5:32b"
)

// TestRelayStripsAuthAndPreventsSSRF verifies credential stripping and laptop
// injection, absolute-URL and path-traversal refusals, cross-origin redirect
// blocking vs same-origin redirect forwarding, and the 4-channel concurrency
// cap.
//
// VALIDATES: AC-8 -- reverse SSH AI relay security boundaries.
// PREVENTS: router-supplied auth headers reaching upstream LLMs, SSRF via
// absolute URLs or .. traversal, API key leakage across cross-origin
// redirects, or unbounded concurrent relay channels.
func TestRelayStripsAuthAndPreventsSSRF(t *testing.T) {
	t.Setenv(testAIKeyEnvVar, testAIKeyValue)

	var crossOriginSawAuth atomic.Bool
	otherOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" {
			crossOriginSawAuth.Store(true)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "other-origin") //nolint:errcheck // test fixture response
	}))
	t.Cleanup(otherOrigin.Close)

	holdCh := make(chan struct{})
	enteredHold := make(chan struct{}, 8)
	var releaseHoldOnce sync.Once
	releaseHold := func() { releaseHoldOnce.Do(func() { close(holdCh) }) }
	t.Cleanup(releaseHold)

	var lastAuth atomic.Value
	var lastXAPIKey atomic.Value
	var lastProxyAuth atomic.Value
	var lastPath atomic.Value

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/echo":
			lastAuth.Store(r.Header.Get("Authorization"))
			lastXAPIKey.Store(r.Header.Get("X-Api-Key"))
			lastProxyAuth.Store(r.Header.Get("Proxy-Authorization"))
			lastPath.Store(r.URL.RequestURI())
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true}`) //nolint:errcheck // test fixture response
		case "/v1/redirect-cross":
			http.Redirect(w, r, otherOrigin.URL+"/stolen", http.StatusFound)
		case "/v1/redirect-same":
			http.Redirect(w, r, "/v1/echo?redirected=1", http.StatusFound)
		case "/v1/hold":
			enteredHold <- struct{}{}
			select {
			case <-holdCh:
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "released") //nolint:errcheck // test fixture response
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)

	baseURL, err := url.Parse(upstream.URL + "/v1")
	if err != nil {
		t.Fatalf("parse baseURL: %v", err)
	}
	aiCfg := &AIForwardConfig{
		Provider:   AIProviderOpenAICompat,
		BaseURL:    baseURL,
		Model:      testAIModelName,
		APIKeyEnv:  testAIKeyEnvVar,
		HTTPClient: upstream.Client(),
	}

	pair := startInProcessSSH(t)
	cleanup, err := RegisterAIRelay(t.Context(), pair.client, aiCfg)
	if err != nil {
		t.Fatalf("RegisterAIRelay: %v", err)
	}
	t.Cleanup(cleanup)

	t.Run("strips router auth headers and injects laptop token", func(t *testing.T) {
		rawReq := "GET /echo?limit=1 HTTP/1.1\r\n" +
			"Host: ze-ai-relay.invalid\r\n" +
			"Authorization: Bearer router-spoofed\r\n" + // secret-scan: allow
			"X-Api-Key: router-key\r\n" +
			"Proxy-Authorization: Basic cm91dGVy\r\n" + // secret-scan: allow
			"\r\n"
		status, body := doRawRelayRequest(t, pair.serverConn, rawReq)
		if status != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%q)", status, body)
		}
		wantAuth := "Bearer " + testAIKeyValue
		if got, _ := lastAuth.Load().(string); got != wantAuth {
			t.Errorf("upstream Authorization = %q, want %q", got, wantAuth)
		}
		if got, _ := lastXAPIKey.Load().(string); got != "" {
			t.Errorf("upstream X-Api-Key = %q, want empty", got)
		}
		if got, _ := lastProxyAuth.Load().(string); got != "" {
			t.Errorf("upstream Proxy-Authorization = %q, want empty", got)
		}
		if got, _ := lastPath.Load().(string); got != "/v1/echo?limit=1" {
			t.Errorf("upstream RequestURI = %q, want /v1/echo?limit=1", got)
		}
	})

	t.Run("rejects absolute URL and path traversal with HTTP 400", func(t *testing.T) {
		cases := []struct {
			name   string
			target string
		}{
			{name: "absolute URL", target: "http://169.254.169.254/latest/meta-data/"},
			{name: "scheme-relative URL", target: "//evil.example/v1/echo"},
			{name: "parent traversal", target: "/../admin"},
			{name: "nested traversal", target: "/v1/../../secret"},
			{name: "encoded traversal", target: "/%2e%2e/secret"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rawReq := "GET " + tc.target + " HTTP/1.1\r\nHost: ze-ai-relay.invalid\r\n\r\n"
				status, body := doRawRelayRequest(t, pair.serverConn, rawReq)
				if status != http.StatusBadRequest {
					t.Errorf("target %q: status = %d, want 400 (body=%q)", tc.target, status, body)
				}
				if !strings.Contains(body, tc.target) {
					t.Errorf("target %q: refusal body %q does not name rejected target", tc.target, body)
				}
			})
		}
	})

	t.Run("rejects cross-origin redirect with HTTP 403 and allows same-origin redirect", func(t *testing.T) {
		rawCross := "GET /redirect-cross HTTP/1.1\r\nHost: ze-ai-relay.invalid\r\n\r\n"
		status, body := doRawRelayRequest(t, pair.serverConn, rawCross)
		if status != http.StatusForbidden {
			t.Fatalf("cross-origin redirect status = %d, want 403 (body=%q)", status, body)
		}
		if !strings.Contains(body, otherOrigin.URL+"/stolen") {
			t.Errorf("cross-origin refusal %q does not name redirect target %s", body, otherOrigin.URL+"/stolen")
		}
		if crossOriginSawAuth.Load() {
			t.Fatal("laptop credential leaked to cross-origin redirect target")
		}

		rawSame := "GET /redirect-same HTTP/1.1\r\nHost: ze-ai-relay.invalid\r\n\r\n"
		status, body = doRawRelayRequest(t, pair.serverConn, rawSame)
		if status != http.StatusOK {
			t.Fatalf("same-origin redirect status = %d, want 200 (body=%q)", status, body)
		}
		wantAuth := "Bearer " + testAIKeyValue
		if got, _ := lastAuth.Load().(string); got != wantAuth {
			t.Errorf("same-origin redirect Authorization = %q, want %q", got, wantAuth)
		}
		if got, _ := lastPath.Load().(string); got != "/v1/echo?redirected=1" {
			t.Errorf("same-origin redirect path = %q, want /v1/echo?redirected=1", got)
		}
	})

	t.Run("enforces max 4 concurrent channels and rejects 5th", func(t *testing.T) {
		openHeld := make([]gossh.Channel, 0, MaxAIConcurrentChannels)
		for range MaxAIConcurrentChannels {
			ch, reqs, err := pair.serverConn.OpenChannel(ChannelTypeAIForward, nil)
			if err != nil {
				t.Fatalf("open held channel: %v", err)
			}
			go gossh.DiscardRequests(reqs)
			if _, err := io.WriteString(ch, "GET /hold HTTP/1.1\r\nHost: ze-ai-relay.invalid\r\n\r\n"); err != nil {
				ch.Close() //nolint:errcheck // test cleanup
				t.Fatalf("write hold request: %v", err)
			}
			openHeld = append(openHeld, ch)
		}
		t.Cleanup(func() {
			releaseHold()
			for _, ch := range openHeld {
				ch.Close() //nolint:errcheck // test cleanup
			}
		})

		waitTimer := time.NewTimer(5 * time.Second)
		defer waitTimer.Stop()
		for range MaxAIConcurrentChannels {
			select {
			case <-enteredHold:
			case <-waitTimer.C:
				t.Fatal("timed out waiting for held relay channels to reach upstream")
			}
		}

		extra, extraReqs, err := pair.serverConn.OpenChannel(ChannelTypeAIForward, nil)
		if err == nil {
			go gossh.DiscardRequests(extraReqs)
			extra.Close() //nolint:errcheck // test cleanup
			t.Fatal("5th concurrent AI relay channel succeeded, want ResourceShortage rejection")
		}
		openErr, ok := errors.AsType[*gossh.OpenChannelError](err)
		if !ok {
			t.Fatalf("5th channel error type = %T, want *gossh.OpenChannelError: %v", err, err)
		}
		if openErr.Reason != gossh.ResourceShortage {
			t.Errorf("5th channel rejection reason = %v, want ResourceShortage", openErr.Reason)
		}

		releaseHold()
		for _, ch := range openHeld {
			resp, err := http.ReadResponse(bufio.NewReader(ch), nil)
			if err != nil {
				t.Errorf("read held response: %v", err)
				continue
			}
			_, _ = io.Copy(io.Discard, resp.Body) //nolint:errcheck // drain fixture response
			resp.Body.Close()                     //nolint:errcheck // test cleanup
		}
	})
}

// TestRelayStreamsSSEChunks proves the reverse SSH AI relay flushes each SSE
// chunk immediately without buffering the full response body.
//
// VALIDATES: AC-1, AC-8 -- streaming HTTP/SSE relay semantics.
// PREVENTS: io.ReadAll or response buffering stalling token streaming until
// upstream completion.
func TestRelayStreamsSSEChunks(t *testing.T) {
	firstChunkSeen := make(chan struct{})
	var closeSeenOnce sync.Once
	markFirstSeen := func() { closeSeenOnce.Do(func() { close(firstChunkSeen) }) }
	t.Cleanup(markFirstSeen)

	sseServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no flusher", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: first\n\n") //nolint:errcheck // test fixture SSE chunk
		flusher.Flush()

		select {
		case <-firstChunkSeen:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "data: second\n\n") //nolint:errcheck // test fixture SSE chunk
		flusher.Flush()
	}))
	t.Cleanup(sseServer.Close)

	baseURL, err := url.Parse(sseServer.URL)
	if err != nil {
		t.Fatalf("parse sseServer URL: %v", err)
	}
	pair := startInProcessSSH(t)
	cleanup, err := RegisterAIRelay(t.Context(), pair.client, &AIForwardConfig{
		Provider:   AIProviderOpenAICompat,
		BaseURL:    baseURL,
		Model:      testAIModelName,
		HTTPClient: sseServer.Client(),
	})
	if err != nil {
		t.Fatalf("RegisterAIRelay: %v", err)
	}
	t.Cleanup(cleanup)

	httpClient := newRelayHTTPClient(pair.serverConn)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ze-ai-relay.invalid/chat/completions", http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("relay SSE Do: %v", err)
	}
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	reader := bufio.NewReader(resp.Body)
	line1, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read first SSE chunk: %v", err)
	}
	if line1 != "data: first\n" {
		t.Fatalf("first SSE line = %q, want %q", line1, "data: first\n")
	}
	// Release chunk 2 only after chunk 1 has arrived over the SSH channel.
	markFirstSeen()

	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read remaining SSE stream: %v", err)
	}
	if !strings.Contains(string(rest), "data: second\n") {
		t.Fatalf("remaining SSE body = %q, want data: second", string(rest))
	}
}

// TestZeCLIAISessionHandshakeAndRelay verifies over a real in-process SSH
// session that only the three non-secret ZE_AI_* env hints are sent before
// shell start and that the reverse SSH channel completes a full HTTP round-trip
// to a fake LLM server.
//
// VALIDATES: AC-1, AC-3 -- Setenv handshake confidentiality and end-to-end
// reverse channel relay.
// PREVENTS: base-url or API keys leaking in SSH Setenv requests or reverse
// channel handler registration racing after session.Shell().
func TestZeCLIAISessionHandshakeAndRelay(t *testing.T) {
	t.Setenv(testAIKeyEnvVar, testAIKeyValue)

	var seenAuth atomic.Value
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"`+testAIModelName+`","reply":"ok"}`) //nolint:errcheck // test fixture response
	}))
	t.Cleanup(fakeLLM.Close)

	baseURL, err := url.Parse(fakeLLM.URL + "/v1")
	if err != nil {
		t.Fatalf("parse fakeLLM URL: %v", err)
	}
	aiCfg := &AIForwardConfig{
		Provider:   AIProviderOpenAICompat,
		BaseURL:    baseURL,
		Model:      testAIModelName,
		APIKeyEnv:  testAIKeyEnvVar,
		HTTPClient: fakeLLM.Client(),
	}

	envCh := make(chan map[string]string, 1)
	pair := startInProcessSSHWithSession(t, envCh)
	cleanup, err := RegisterAIRelay(t.Context(), pair.client, aiCfg)
	if err != nil {
		t.Fatalf("RegisterAIRelay: %v", err)
	}
	t.Cleanup(cleanup)

	session, err := pair.client.NewSession()
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() { session.Close() }) //nolint:errcheck // test cleanup

	if err := sendAISessionEnv(session, aiCfg); err != nil {
		t.Fatalf("sendAISessionEnv: %v", err)
	}
	if err := session.Shell(); err != nil {
		t.Fatalf("Shell: %v", err)
	}

	recorded := <-envCh
	if len(recorded) != 3 {
		t.Fatalf("Setenv sent %d keys (%v), want exactly 3", len(recorded), recorded)
	}
	if recorded[EnvAIForward] != AIForwardEnabled {
		t.Errorf("%s = %q, want %q", EnvAIForward, recorded[EnvAIForward], AIForwardEnabled)
	}
	if recorded[EnvAIProvider] != AIProviderOpenAICompat {
		t.Errorf("%s = %q, want %q", EnvAIProvider, recorded[EnvAIProvider], AIProviderOpenAICompat)
	}
	if recorded[EnvAIModel] != testAIModelName {
		t.Errorf("%s = %q, want %q", EnvAIModel, recorded[EnvAIModel], testAIModelName)
	}
	for k, v := range recorded {
		if strings.Contains(v, fakeLLM.URL) {
			t.Errorf("Setenv key %q leaked base-url %q", k, v)
		}
		if strings.Contains(v, testAIKeyValue) {
			t.Errorf("Setenv key %q leaked API key", k)
		}
	}

	httpClient := newRelayHTTPClient(pair.serverConn)
	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"http://ze-ai-relay.invalid/chat/completions",
		strings.NewReader(`{"messages":[]}`),
	)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer router-untrusted") // secret-scan: allow

	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("relay Do: %v", err)
	}
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read relay response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%q)", resp.StatusCode, string(body))
	}
	if got, _ := seenAuth.Load().(string); got != "Bearer "+testAIKeyValue {
		t.Errorf("fakeLLM Authorization = %q, want %q", got, "Bearer "+testAIKeyValue)
	}
	if !strings.Contains(string(body), `"reply":"ok"`) {
		t.Errorf("response body = %q, want reply ok", string(body))
	}
}

type sshTestPair struct {
	client     *gossh.Client
	serverConn *gossh.ServerConn
}

type sshServerResult struct {
	conn  *gossh.ServerConn
	chans <-chan gossh.NewChannel
	reqs  <-chan *gossh.Request
	err   error
}

func startInProcessSSH(t *testing.T) sshTestPair {
	t.Helper()
	return startInProcessSSHWithSession(t, nil)
}

func startInProcessSSHWithSession(t *testing.T, envCh chan<- map[string]string) sshTestPair {
	t.Helper()
	signer := hostKeyTestSigner(t)
	// Use a loopback TCP pair rather than net.Pipe because SSH client and server
	// write version banners simultaneously before reading, which deadlocks on an
	// unbuffered synchronous pipe.
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	defer ln.Close() //nolint:errcheck // test fixture listener

	serverPipeCh := make(chan net.Conn, 1)
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			serverPipeCh <- conn
		}
		close(serverPipeCh)
	}()

	dialer := net.Dialer{Timeout: 5 * time.Second}
	clientPipe, err := dialer.DialContext(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial loopback: %v", err)
	}
	serverPipe, ok := <-serverPipeCh
	if !ok {
		clientPipe.Close() //nolint:errcheck // test cleanup
		t.Fatal("accept loopback failed")
	}
	t.Cleanup(func() {
		clientPipe.Close() //nolint:errcheck // test cleanup
		serverPipe.Close() //nolint:errcheck // test cleanup
	})

	serverCfg := &gossh.ServerConfig{NoClientAuth: true}
	serverCfg.AddHostKey(signer)

	serverDone := make(chan sshServerResult, 1)
	go acceptTestSSHServer(serverPipe, serverCfg, serverDone)

	clientCfg := &gossh.ClientConfig{
		User:            "operator",
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // in-process net.Pipe test fixture
		Timeout:         5 * time.Second,
	}
	clientConn, clientChans, clientReqs, err := gossh.NewClientConn(clientPipe, "pipe", clientCfg)
	if err != nil {
		t.Fatalf("NewClientConn: %v", err)
	}
	client := gossh.NewClient(clientConn, clientChans, clientReqs)

	srv := <-serverDone
	if srv.err != nil {
		client.Close() //nolint:errcheck // test cleanup
		t.Fatalf("NewServerConn: %v", srv.err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go discardTestSSHRequests(&wg, srv.reqs)
	go serveTestSSHSessions(&wg, srv.chans, envCh)
	t.Cleanup(func() {
		client.Close()   //nolint:errcheck // test cleanup
		srv.conn.Close() //nolint:errcheck // test cleanup
		wg.Wait()
	})

	return sshTestPair{client: client, serverConn: srv.conn}
}

func acceptTestSSHServer(conn net.Conn, cfg *gossh.ServerConfig, out chan<- sshServerResult) {
	sc, chans, reqs, err := gossh.NewServerConn(conn, cfg)
	out <- sshServerResult{conn: sc, chans: chans, reqs: reqs, err: err}
}

func discardTestSSHRequests(wg *sync.WaitGroup, reqs <-chan *gossh.Request) {
	defer wg.Done()
	gossh.DiscardRequests(reqs)
}

func serveTestSSHSessions(wg *sync.WaitGroup, chans <-chan gossh.NewChannel, envCh chan<- map[string]string) {
	defer wg.Done()
	for proposed := range chans {
		if proposed.ChannelType() != "session" {
			proposed.Reject(gossh.UnknownChannelType, "unexpected channel") //nolint:errcheck // test fixture
			continue
		}
		ch, reqs, err := proposed.Accept()
		if err != nil {
			continue
		}
		handleTestSSHSession(reqs, envCh)
		ch.Close() //nolint:errcheck // test fixture
	}
}

func handleTestSSHSession(reqs <-chan *gossh.Request, envCh chan<- map[string]string) {
	recorded := make(map[string]string)
	for req := range reqs {
		switch req.Type {
		case "env":
			var envReq struct{ Name, Value string }
			if err := gossh.Unmarshal(req.Payload, &envReq); err != nil {
				req.Reply(false, nil) //nolint:errcheck // test fixture
				continue
			}
			recorded[envReq.Name] = envReq.Value
			req.Reply(true, nil) //nolint:errcheck // test fixture
		case "shell":
			if envCh != nil {
				envCh <- recorded
			}
			req.Reply(true, nil) //nolint:errcheck // test fixture
		default:
			req.Reply(false, nil) //nolint:errcheck // test fixture
		}
	}
}

func doRawRelayRequest(t *testing.T, serverConn *gossh.ServerConn, rawReq string) (int, string) {
	t.Helper()
	ch, reqs, err := serverConn.OpenChannel(ChannelTypeAIForward, nil)
	if err != nil {
		t.Fatalf("OpenChannel: %v", err)
	}
	t.Cleanup(func() { ch.Close() }) //nolint:errcheck // test cleanup
	go gossh.DiscardRequests(reqs)

	if _, err := io.WriteString(ch, rawReq); err != nil {
		t.Fatalf("write raw request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(ch), nil)
	if err != nil {
		t.Fatalf("ReadResponse: %v", err)
	}
	defer resp.Body.Close() //nolint:errcheck // test cleanup
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp.StatusCode, string(body)
}

func newRelayHTTPClient(serverConn *gossh.ServerConn) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				ch, reqs, err := serverConn.OpenChannel(ChannelTypeAIForward, nil)
				if err != nil {
					return nil, err
				}
				go gossh.DiscardRequests(reqs)
				return &sshChannelConn{Channel: ch}, nil
			},
		},
	}
}

type sshChannelConn struct {
	gossh.Channel
}

func (c *sshChannelConn) LocalAddr() net.Addr              { return sshDummyAddr("ssh-relay-local") }
func (c *sshChannelConn) RemoteAddr() net.Addr             { return sshDummyAddr("ssh-relay-remote") }
func (c *sshChannelConn) SetDeadline(time.Time) error      { return nil }
func (c *sshChannelConn) SetReadDeadline(time.Time) error  { return nil }
func (c *sshChannelConn) SetWriteDeadline(time.Time) error { return nil }

type sshDummyAddr string

func (a sshDummyAddr) Network() string { return "ssh-channel" }
func (a sshDummyAddr) String() string  { return string(a) }
