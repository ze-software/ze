// Design: docs/architecture/ai-assistant.md -- SSH session AI metadata validation and reverse channel dialer tests

package ssh

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
)

// TestSetenvValidationRefusesBadMetadata verifies that parseSessionAIForward
// accepts valid non-secret metadata, stays silent when absent, and disables AI
// forwarding with a warning on malformed or duplicate ZE_AI_* entries while
// parseSessionRequest continues to succeed without refusing ordinary SSH login.
//
// VALIDATES: AC-3 -- non-fatal ZE_AI_* validation separate from login checks.
// PREVENTS: bad AI env hints blocking SSH login or enabling unsupported/invalid
// provider or model metadata.
func TestSetenvValidationRefusesBadMetadata(t *testing.T) {
	model128 := strings.Repeat("m", sshclient.MaxAIModelBytes)
	model129 := strings.Repeat("m", sshclient.MaxAIModelBytes+1)

	cases := []struct {
		name         string
		environ      []string
		wantEnabled  bool
		wantWarning  bool
		wantProvider string
		wantModel    string
		wantWarnSubs []string
	}{
		{
			name:        "absent",
			environ:     []string{"TERM=xterm-256color"},
			wantEnabled: false,
			wantWarning: false,
		},
		{
			name: "valid openai-compatible",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantEnabled: true,
			wantWarning: false,
			wantModel:   "qwen2.5:32b",
		},
		{
			name: "valid 128-byte model",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=" + model128,
			},
			wantEnabled: true,
			wantWarning: false,
			wantModel:   model128,
		},
		{
			name: "forward zero",
			environ: []string{
				sshclient.EnvAIForward + "=0",
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantWarning: true,
		},
		{
			name: "forward true",
			environ: []string{
				sshclient.EnvAIForward + "=true",
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantWarning: true,
		},
		{
			name: "valid anthropic",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderAnthropic,
				sshclient.EnvAIModel + "=claude-sonnet-4-6",
			},
			wantEnabled:  true,
			wantWarning:  false,
			wantProvider: sshclient.AIProviderAnthropic,
			wantModel:    "claude-sonnet-4-6",
		},
		{
			name: "valid openai",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAI,
				sshclient.EnvAIModel + "=gpt-4.1",
			},
			wantEnabled:  true,
			wantWarning:  false,
			wantProvider: sshclient.AIProviderOpenAI,
			wantModel:    "gpt-4.1",
		},
		{
			name: "provider bogus",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=bogus",
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantWarning: true,
			wantWarnSubs: []string{
				sshclient.AIProviderOpenAICompat,
				sshclient.AIProviderAnthropic,
				sshclient.AIProviderOpenAI,
			},
		},
		{
			name: "empty model",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=",
			},
			wantWarning: true,
		},
		{
			name: "129-byte model",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=" + model129,
			},
			wantWarning: true,
		},
		{
			name: "control char newline",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=bad\nmodel",
			},
			wantWarning: true,
		},
		{
			name: "control char nul",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=bad\x00model",
			},
			wantWarning: true,
		},
		{
			name: "control char del",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=bad\x7fmodel",
			},
			wantWarning: true,
		},
		{
			name: "partial missing provider",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantWarning: true,
		},
		{
			name: "partial missing model",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
			},
			wantWarning: true,
		},
		{
			name: "partial missing forward",
			environ: []string{
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantWarning: true,
		},
		{
			name: "duplicate forward",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantWarning: true,
		},
		{
			name: "duplicate provider",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=qwen2.5:32b",
			},
			wantWarning: true,
		},
		{
			name: "duplicate model",
			environ: []string{
				sshclient.EnvAIForward + "=" + sshclient.AIForwardEnabled,
				sshclient.EnvAIProvider + "=" + sshclient.AIProviderOpenAICompat,
				sshclient.EnvAIModel + "=m1",
				sshclient.EnvAIModel + "=m2",
			},
			wantWarning: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseSessionRequest(tc.environ); err != nil {
				t.Fatalf("parseSessionRequest failed for %s: %v", tc.name, err)
			}
			meta, warn := parseSessionAIForward(tc.environ)
			if meta.Enabled != tc.wantEnabled {
				t.Fatalf("Enabled = %v, want %v (warn=%q)", meta.Enabled, tc.wantEnabled, warn)
			}
			if tc.wantWarning {
				if warn == "" {
					t.Fatalf("expected non-empty warning for %s", tc.name)
				}
				for _, sub := range tc.wantWarnSubs {
					if !strings.Contains(warn, sub) {
						t.Errorf("warning %q missing expected substring %q", warn, sub)
					}
				}
			}
			if !tc.wantWarning && warn != "" {
				t.Fatalf("unexpected warning for %s: %q", tc.name, warn)
			}
			if tc.wantEnabled {
				wantProvider := tc.wantProvider
				if wantProvider == "" {
					wantProvider = sshclient.AIProviderOpenAICompat
				}
				if meta.Provider != wantProvider {
					t.Errorf("Provider = %q, want %q", meta.Provider, wantProvider)
				}
				if meta.Model != tc.wantModel {
					t.Errorf("Model = %q, want %q", meta.Model, tc.wantModel)
				}
			}
		})
	}
}

func generateTestHostKeyPEM(t *testing.T) []byte {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ECDSA host key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal ECDSA host key: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func serveTestReverseSSH(srv *ssh.Server, ln net.Listener, done chan<- error) {
	done <- srv.Serve(ln)
}

func handleTestReverseEcho(channels <-chan gossh.NewChannel, wg *sync.WaitGroup, holdUntilClosed chan struct{}) {
	defer wg.Done()
	for newChan := range channels {
		ch, reqs, err := newChan.Accept()
		if err != nil {
			continue
		}
		wg.Add(2)
		go drainTestChannelReqs(wg, reqs)
		go echoOrHoldReverseChannel(wg, ch, holdUntilClosed)
	}
}

func drainTestChannelReqs(wg *sync.WaitGroup, reqs <-chan *gossh.Request) {
	defer wg.Done()
	gossh.DiscardRequests(reqs)
}

func echoOrHoldReverseChannel(wg *sync.WaitGroup, ch gossh.Channel, holdUntilClosed chan struct{}) {
	defer wg.Done()
	defer ch.Close() //nolint:errcheck // test fixture cleanup
	buf := make([]byte, 64)
	n, err := ch.Read(buf)
	if err != nil {
		return
	}
	if string(buf[:n]) == "hold" {
		<-holdUntilClosed
		// Drain until peer closes after ctx cancellation.
		_, _ = io.Copy(io.Discard, ch) //nolint:errcheck // expected close on cancel
		return
	}
	_, _ = ch.Write(buf[:n]) //nolint:errcheck // test fixture echo
}

// TestReverseAIChannelDialerRoundTripAndCancel verifies over an in-process
// loopback charm.land/ssh server and gossh client that newReverseAIChannelDialer
// opens ze-ai-forward@ze-software.com, round-trips bytes, and closes cleanly on
// context cancellation.
//
// VALIDATES: AC-1 -- server-side reverse SSH channel dialer and cancel path.
// PREVENTS: broken ContextKeyConn extraction, leaked SSH channels, or reads
// hanging after turn context cancellation.
func TestReverseAIChannelDialerRoundTripAndCancel(t *testing.T) {
	hostSigner, err := gossh.ParsePrivateKey(generateTestHostKeyPEM(t))
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}

	dialerCh := make(chan func(context.Context, string, string) (net.Conn, error), 1)
	releaseSession := make(chan struct{})
	srv := &ssh.Server{
		Handler: func(sess ssh.Session) {
			dialerCh <- newReverseAIChannelDialer(sess)
			<-releaseSession
		},
	}
	srv.AddHostKey(hostSigner)

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	srvDone := make(chan error, 1)
	go serveTestReverseSSH(srv, ln, srvDone)
	t.Cleanup(func() {
		close(releaseSession)
		_ = srv.Close() //nolint:errcheck // test cleanup
		if serveErr := <-srvDone; serveErr != nil && !errors.Is(serveErr, ssh.ErrServerClosed) {
			t.Errorf("test SSH server exited with error: %v", serveErr)
		}
	})

	clientCfg := &gossh.ClientConfig{
		User:            "operator",
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // loopback test fixture
		Timeout:         5 * time.Second,
	}
	client, err := gossh.Dial("tcp", ln.Addr().String(), clientCfg)
	if err != nil {
		t.Fatalf("gossh.Dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() }) //nolint:errcheck // test cleanup

	channels := client.HandleChannelOpen(sshclient.ChannelTypeAIForward)
	if channels == nil {
		t.Fatal("HandleChannelOpen returned nil")
	}
	holdCh := make(chan struct{})
	var closeHoldOnce sync.Once
	closeHold := func() { closeHoldOnce.Do(func() { close(holdCh) }) }
	t.Cleanup(closeHold)

	var clientWG sync.WaitGroup
	clientWG.Add(1)
	go handleTestReverseEcho(channels, &clientWG, holdCh)
	t.Cleanup(func() {
		closeHold()
		_ = client.Close() //nolint:errcheck // closes channels so handler exits
		clientWG.Wait()
	})

	sess, err := client.NewSession()
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() }) //nolint:errcheck // test cleanup
	if err := sess.Shell(); err != nil {
		t.Fatalf("Shell: %v", err)
	}

	var dialAI func(context.Context, string, string) (net.Conn, error)
	select {
	case dialAI = <-dialerCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server SSH session handler")
	}

	// Round-trip bytes through the reverse channel.
	conn, err := dialAI(t.Context(), "tcp", "ze-ai-relay.invalid:80")
	if err != nil {
		t.Fatalf("dialAI round-trip: %v", err)
	}
	want := "ping-ai-relay"
	if _, err := io.WriteString(conn, want); err != nil {
		_ = conn.Close() //nolint:errcheck // test cleanup
		t.Fatalf("write reverse channel: %v", err)
	}
	gotBuf := make([]byte, len(want))
	if _, err := io.ReadFull(conn, gotBuf); err != nil {
		_ = conn.Close() //nolint:errcheck // test cleanup
		t.Fatalf("read reverse channel: %v", err)
	}
	if string(gotBuf) != want {
		_ = conn.Close() //nolint:errcheck // test cleanup
		t.Fatalf("echo = %q, want %q", string(gotBuf), want)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("Close round-trip conn: %v", err)
	}
	// Second Close is idempotent.
	if err := conn.Close(); err != nil {
		t.Fatalf("second Close round-trip conn: %v", err)
	}

	// Cancel ctx while a read is blocked; read must unblock and close cleanly.
	turnCtx, cancelTurn := context.WithCancel(t.Context())
	heldConn, err := dialAI(turnCtx, "tcp", "ze-ai-relay.invalid:80")
	if err != nil {
		cancelTurn()
		t.Fatalf("dialAI cancel test: %v", err)
	}
	if _, err := io.WriteString(heldConn, "hold"); err != nil {
		cancelTurn()
		_ = heldConn.Close() //nolint:errcheck // test cleanup
		t.Fatalf("write hold: %v", err)
	}

	readErrCh := make(chan error, 1)
	go readUntilError(heldConn, readErrCh)
	cancelTurn()

	select {
	case readErr := <-readErrCh:
		if readErr == nil {
			t.Fatal("blocked read returned nil after ctx cancel, want error/EOF")
		}
		if !errors.Is(readErr, io.EOF) && !strings.Contains(readErr.Error(), "closed") && !strings.Contains(readErr.Error(), "EOF") {
			t.Logf("read unblocked with error: %v", readErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocked read did not unblock after ctx cancellation")
	}
	_ = heldConn.Close() //nolint:errcheck // idempotent cleanup
}

func readUntilError(r io.Reader, out chan<- error) {
	var buf [32]byte
	_, err := r.Read(buf[:])
	out <- err
}

// TestSSHAIInterruptAndDisconnectCleansUp verifies over an in-process loopback
// charm.land/ssh server and gossh client that an abrupt SSH disconnect cancels
// the session context passed to the reverse channel dialer, unblocks an
// in-flight streaming read on the client side, and lets all client channel
// handler goroutines exit cleanly.
//
// VALIDATES: AC-5 -- abrupt SSH disconnect teardown on both server and client.
// PREVENTS: leaked goroutines or hung reverse-channel reads after disconnect.
func TestSSHAIInterruptAndDisconnectCleansUp(t *testing.T) {
	hostSigner, err := gossh.ParsePrivateKey(generateTestHostKeyPEM(t))
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}

	type sessionInfo struct {
		ctx    context.Context
		dialAI func(context.Context, string, string) (net.Conn, error)
	}
	sessCh := make(chan sessionInfo, 1)
	srv := &ssh.Server{
		Handler: func(sess ssh.Session) {
			sessCh <- sessionInfo{
				ctx:    sess.Context(),
				dialAI: newReverseAIChannelDialer(sess),
			}
			<-sess.Context().Done()
		},
	}
	srv.AddHostKey(hostSigner)

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	srvDone := make(chan error, 1)
	go serveTestReverseSSH(srv, ln, srvDone)
	t.Cleanup(func() {
		_ = srv.Close() //nolint:errcheck // test cleanup
		if serveErr := <-srvDone; serveErr != nil && !errors.Is(serveErr, ssh.ErrServerClosed) {
			t.Errorf("test SSH server exited with error: %v", serveErr)
		}
	})

	client, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{
		User:            "operator",
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // loopback test fixture
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("gossh.Dial: %v", err)
	}

	channels := client.HandleChannelOpen(sshclient.ChannelTypeAIForward)
	if channels == nil {
		_ = client.Close() //nolint:errcheck // test cleanup
		t.Fatal("HandleChannelOpen returned nil")
	}

	clientReadErr := make(chan error, 1)
	clientReadStarted := make(chan struct{})
	var clientWG sync.WaitGroup
	clientWG.Go(func() {
		for newChan := range channels {
			ch, reqs, acceptErr := newChan.Accept()
			if acceptErr != nil {
				continue
			}
			clientWG.Add(1)
			go drainTestChannelReqs(&clientWG, reqs)
			clientWG.Go(func() {
				defer ch.Close() //nolint:errcheck // test fixture cleanup
				close(clientReadStarted)
				var buf [64]byte
				_, readErr := ch.Read(buf[:])
				clientReadErr <- readErr
			})
		}
	})

	sess, err := client.NewSession()
	if err != nil {
		_ = client.Close() //nolint:errcheck // test cleanup
		clientWG.Wait()
		t.Fatalf("NewSession: %v", err)
	}
	if err := sess.Shell(); err != nil {
		_ = sess.Close()   //nolint:errcheck // test cleanup
		_ = client.Close() //nolint:errcheck // test cleanup
		clientWG.Wait()
		t.Fatalf("Shell: %v", err)
	}

	var info sessionInfo
	select {
	case info = <-sessCh:
	case <-time.After(5 * time.Second):
		_ = client.Close() //nolint:errcheck // test cleanup
		clientWG.Wait()
		t.Fatal("timed out waiting for server SSH session handler")
	}

	conn, err := info.dialAI(info.ctx, "tcp", "ze-ai-relay.invalid:80")
	if err != nil {
		_ = client.Close() //nolint:errcheck // test cleanup
		clientWG.Wait()
		t.Fatalf("dialAI: %v", err)
	}
	select {
	case <-clientReadStarted:
	case <-time.After(5 * time.Second):
		_ = conn.Close()   //nolint:errcheck // test cleanup
		_ = client.Close() //nolint:errcheck // test cleanup
		clientWG.Wait()
		t.Fatal("client reverse channel read did not start")
	}

	// Abruptly disconnect the SSH client while the reverse channel read is blocked.
	if err := client.Close(); err != nil {
		t.Fatalf("client.Close: %v", err)
	}

	select {
	case <-info.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("server session context was not canceled after abrupt SSH disconnect")
	}

	select {
	case readErr := <-clientReadErr:
		if readErr == nil {
			t.Fatal("client streaming read returned nil after disconnect, want error/EOF")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("client streaming read did not unblock after abrupt SSH disconnect")
	}

	handlersDone := make(chan struct{})
	go func() {
		clientWG.Wait()
		close(handlersDone)
	}()
	select {
	case <-handlersDone:
	case <-time.After(5 * time.Second):
		t.Fatal("client reverse channel handler goroutines did not exit after disconnect")
	}

	_ = conn.Close() //nolint:errcheck // idempotent cleanup
}
