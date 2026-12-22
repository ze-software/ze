//go:build ze_ssh && ze_ai

// Design: docs/architecture/ai-assistant.md -- end-to-end SSH reverse relay and candidate staging test

package hub

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	charmssh "charm.land/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/ai"
	_ "github.com/ze-software/ze/internal/component/bgp/yang" // Register BGP schema for candidate_set test.
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
)

const e2eInitialBGPConfig = `bgp {
  router-id 1.2.3.4;
  session {
    asn {
      local 65000;
    }
  }
  peer edge1 {
    connection {
      remote {
        ip 192.0.2.1;
      }
    }
    session {
      asn {
        remote 65001;
      }
    }
    timer {
      receive-hold-time 90;
    }
  }
}
`

type e2eAllowAllAuthorizer struct{}

func (e2eAllowAllAuthorizer) Authorize(string, string, string, bool) bool { return true }

// TestSSHAIEndToEndStagesCandidateWithoutCommit exercises the full path from
// cli.Model through aiFactoryForSession, ai.RegisteredRunner(), a loopback
// charm.land/ssh reverse channel, sshclient.RegisterAIRelay, and a fake
// OpenAI-compatible SSE server. It proves BGP peer edits stage in candidate
// with show config diff displayed while the committed config stays untouched.
//
// VALIDATES: AC-1, AC-4, AC-5 -- end-to-end SSH AI relay, Fantasy runner,
// candidate_set/validate/diff marshaling, and strict staging-only invariant.
// PREVENTS: integration breaks between hub tool bridge, SSH reverse relay,
// Fantasy openaicompat runner, and cli.Model aiView.
func TestSSHAIEndToEndStagesCandidateWithoutCommit(t *testing.T) {
	// Opening the config editor publishes the process's external module set.
	t.Cleanup(yangloader.ResetPublishedModulesForTest())
	require.NotNil(t, ai.RegisteredRunner(), "ze_ai runner must be registered via register_ai.go init()")

	var step atomic.Int32
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // drain request body
		switch step.Add(1) {
		case 1:
			writeE2ESSEToolCall(w, "call_1", "candidate_set", `{"statement":"bgp peer edge2 connection remote ip 192.0.2.2"}`)
		case 2:
			writeE2ESSEToolCall(w, "call_2", "candidate_set", `{"statement":"bgp peer edge2 session asn remote 65002"}`)
		case 3:
			writeE2ESSEToolCall(w, "call_3", "candidate_validate", `{}`)
		case 4:
			writeE2ESSEToolCall(w, "call_4", "candidate_diff", `{}`)
		default:
			writeE2ESSEText(w, "Staged BGP peer edge2 (192.0.2.2, AS 65002). Review show config diff and run commit.")
		}
	}))
	t.Cleanup(fakeLLM.Close)

	hostSigner, err := gossh.ParsePrivateKey(generateE2EHostKeyPEM(t))
	require.NoError(t, err)

	dialerCh := make(chan func(context.Context, string, string) (net.Conn, error), 1)
	releaseSession := make(chan struct{})
	srv := &charmssh.Server{
		Handler: func(sess charmssh.Session) {
			dialerCh <- newE2EReverseDialer(sess)
			<-releaseSession
		},
	}
	srv.AddHostKey(hostSigner)

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Serve(ln) }()
	t.Cleanup(func() {
		close(releaseSession)
		_ = srv.Close() //nolint:errcheck // test cleanup
		if serveErr := <-srvDone; serveErr != nil && !errors.Is(serveErr, charmssh.ErrServerClosed) {
			t.Errorf("test SSH server exited with error: %v", serveErr)
		}
	})

	client, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{
		User:            "operator",
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // loopback test fixture
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() }) //nolint:errcheck // test cleanup

	baseURL, err := url.Parse(fakeLLM.URL + "/v1")
	require.NoError(t, err)
	cleanupRelay, err := sshclient.RegisterAIRelay(t.Context(), client, &sshclient.AIForwardConfig{
		Provider: sshclient.AIProviderOpenAICompat,
		BaseURL:  baseURL,
		Model:    "test-model",
	})
	require.NoError(t, err)
	t.Cleanup(cleanupRelay)

	sess, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Close() }) //nolint:errcheck // test cleanup
	require.NoError(t, sess.Shell())

	var dialAI func(context.Context, string, string) (net.Conn, error)
	select {
	case dialAI = <-dialerCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSH session reverse dialer")
	}

	configPath := filepath.Join(t.TempDir(), "ze.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(e2eInitialBGPConfig), 0o600))

	ed, err := cli.NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() }) //nolint:errcheck // test cleanup

	m, err := cli.NewModel(ed, cli.FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

	var executedCmds []string
	var execMu sync.Mutex
	fakeExec := func(cmdline string) (*plugin.RenderedResponse, error) {
		execMu.Lock()
		executedCmds = append(executedCmds, cmdline)
		execMu.Unlock()
		return &plugin.RenderedResponse{Output: "ok"}, nil
	}

	m.SetViewFactory(cli.ViewKeyAI, aiFactoryForSession(fakeExec, &aiSessionContext{
		Enabled:    true,
		Provider:   sshclient.AIProviderOpenAICompat,
		Model:      "test-model",
		DialAI:     dialAI,
		Username:   "operator",
		Authorizer: e2eAllowAllAuthorizer{},
	}))

	// Submit via the real config-editor prompt (`run request ai prompt ...`), which
	// dispatches through resolveView -> openTypedView -> startAIView.
	cmd := typeAndEnterLine(t, &m, "run request ai prompt add bgp peer edge2 192.0.2.2 remote-as 65002")
	require.NotNil(t, cmd, "startAIView must return a poll timer command")

	pumpModelTimers(t, &m, cmd, 10*time.Second)

	vp := m.ViewportContent()
	assert.Contains(t, vp, "Staged BGP peer edge2")
	assert.Contains(t, vp, "show config diff")
	assert.Contains(t, vp, "192.0.2.2")
	assert.Contains(t, vp, "65002")
	assert.Contains(t, ed.Diff(), "192.0.2.2", "peer 192.0.2.2 must be staged in candidate")

	execMu.Lock()
	for _, cmdline := range executedCmds {
		assert.NotContains(t, strings.ToLower(cmdline), "commit", "AI executed commit command: %q", cmdline)
	}
	execMu.Unlock()

	onDisk, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, e2eInitialBGPConfig, string(onDisk), "committed/original config file must remain unchanged")
}

// TestSSHAIActionCommandRequiresInteractiveConfirm verifies end-to-end over a
// loopback SSH reverse relay and Fantasy openaicompat runner that an
// operational action command requested via ze_execute triggers an interactive
// [y/N] confirmation prompt in cli.Model: pressing 'n' denies it without
// calling the executor, and pressing 'y' on a second action executes it once.
//
// VALIDATES: AC-4 -- end-to-end interactive confirmation for operational action commands.
// PREVENTS: AI-initiated action commands executing without operator approval on
// the real SSH/Fantasy/Bubble Tea path.
func TestSSHAIActionCommandRequiresInteractiveConfirm(t *testing.T) {
	// Opening the config editor publishes the process's external module set.
	t.Cleanup(yangloader.ResetPublishedModulesForTest())
	require.NotNil(t, ai.RegisteredRunner(), "ze_ai runner must be registered via register_ai.go init()")

	var step atomic.Int32
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // drain request body
		switch step.Add(1) {
		case 1:
			writeE2ESSEToolCall(w, "call_deny", "ze_execute", `{"command":"clear bgp peer edge1"}`)
		case 2:
			writeE2ESSEToolCall(w, "call_allow", "ze_execute", `{"command":"request peer edge1 flush"}`)
		default:
			writeE2ESSEText(w, "Denied clear and ran approved flush.")
		}
	}))
	t.Cleanup(fakeLLM.Close)

	hostSigner, err := gossh.ParsePrivateKey(generateE2EHostKeyPEM(t))
	require.NoError(t, err)

	dialerCh := make(chan func(context.Context, string, string) (net.Conn, error), 1)
	releaseSession := make(chan struct{})
	srv := &charmssh.Server{
		Handler: func(sess charmssh.Session) {
			dialerCh <- newE2EReverseDialer(sess)
			<-releaseSession
		},
	}
	srv.AddHostKey(hostSigner)

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Serve(ln) }()
	t.Cleanup(func() {
		close(releaseSession)
		_ = srv.Close() //nolint:errcheck // test cleanup
		if serveErr := <-srvDone; serveErr != nil && !errors.Is(serveErr, charmssh.ErrServerClosed) {
			t.Errorf("test SSH server exited with error: %v", serveErr)
		}
	})

	client, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{
		User:            "operator",
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // loopback test fixture
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() }) //nolint:errcheck // test cleanup

	baseURL, err := url.Parse(fakeLLM.URL + "/v1")
	require.NoError(t, err)
	cleanupRelay, err := sshclient.RegisterAIRelay(t.Context(), client, &sshclient.AIForwardConfig{
		Provider: sshclient.AIProviderOpenAICompat,
		BaseURL:  baseURL,
		Model:    "test-model",
	})
	require.NoError(t, err)
	t.Cleanup(cleanupRelay)

	sess, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Close() }) //nolint:errcheck // test cleanup
	require.NoError(t, sess.Shell())

	var dialAI func(context.Context, string, string) (net.Conn, error)
	select {
	case dialAI = <-dialerCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSH session reverse dialer")
	}

	configPath := filepath.Join(t.TempDir(), "ze.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(e2eInitialBGPConfig), 0o600))

	ed, err := cli.NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() }) //nolint:errcheck // test cleanup

	m, err := cli.NewModel(ed, cli.FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

	var executedCmds []string
	var execMu sync.Mutex
	fakeExec := func(cmdline string) (*plugin.RenderedResponse, error) {
		execMu.Lock()
		executedCmds = append(executedCmds, cmdline)
		execMu.Unlock()
		return &plugin.RenderedResponse{Output: "ok"}, nil
	}

	m.SetViewFactory(cli.ViewKeyAI, aiFactoryForSession(fakeExec, &aiSessionContext{
		Enabled:    true,
		Provider:   sshclient.AIProviderOpenAICompat,
		Model:      "test-model",
		DialAI:     dialAI,
		Username:   "operator",
		Authorizer: e2eAllowAllAuthorizer{},
	}))

	cmd := typeAndEnterLine(t, &m, "run request ai prompt clear and flush edge1")
	require.NotNil(t, cmd)

	responded := make(map[string]bool)
	deadline := time.Now().Add(10 * time.Second)
	for cmd != nil && time.Now().Before(deadline) {
		msg := cmd()
		if timer, ok := msg.(cli.TimerMsg); ok {
			msg = timer.Wait()
		}
		if msg == nil {
			cmd = nil
			break
		}
		updated, next := m.Update(msg)
		model, ok := updated.(cli.Model)
		require.True(t, ok, "Update must return cli.Model")
		m = model
		cmd = next

		vp := m.ViewportContent()
		if !responded["clear"] && strings.Contains(vp, "Allow AI to run: clear bgp peer edge1 [y/N]?") {
			responded["clear"] = true
			updated, _ = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
			model, ok = updated.(cli.Model)
			require.True(t, ok, "Update must return cli.Model")
			m = model
		}
		if !responded["flush"] && strings.Contains(vp, "Allow AI to run: request peer edge1 flush [y/N]?") {
			responded["flush"] = true
			updated, _ = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
			model, ok = updated.(cli.Model)
			require.True(t, ok, "Update must return cli.Model")
			m = model
		}
	}
	require.Nil(t, cmd, "AI turn timer loop did not terminate before timeout")
	require.True(t, responded["clear"], "expected confirmation prompt for clear bgp peer edge1")
	require.True(t, responded["flush"], "expected confirmation prompt for request peer edge1 flush")

	execMu.Lock()
	assert.Equal(t, []string{"request peer edge1 flush"}, executedCmds)
	execMu.Unlock()

	vp := m.ViewportContent()
	assert.Contains(t, vp, "no (denied)")
	assert.Contains(t, vp, "yes")
	assert.Contains(t, vp, "Denied clear and ran approved flush.")
}

func typeAndEnterLine(t *testing.T, m *cli.Model, line string) tea.Cmd {
	t.Helper()
	for _, r := range line {
		updated, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		next, ok := updated.(cli.Model)
		require.True(t, ok, "Update must return cli.Model")
		*m = next
	}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next, ok := updated.(cli.Model)
	require.True(t, ok, "Update must return cli.Model")
	*m = next
	return cmd
}

func pumpModelTimers(t *testing.T, m *cli.Model, cmd tea.Cmd, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for cmd != nil && time.Now().Before(deadline) {
		msg := cmd()
		if timer, ok := msg.(cli.TimerMsg); ok {
			msg = timer.Wait()
		}
		if msg == nil {
			cmd = nil
			break
		}
		updated, next := m.Update(msg)
		model, ok := updated.(cli.Model)
		require.True(t, ok, "Update must return cli.Model")
		*m = model
		cmd = next
	}
	require.Nil(t, cmd, "AI turn timer loop did not terminate before timeout")
}

func newE2EReverseDialer(sess charmssh.Session) func(context.Context, string, string) (net.Conn, error) {
	sshConn, _ := sess.Context().Value(charmssh.ContextKeyConn).(gossh.Conn)
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		if sshConn == nil {
			return nil, errors.New("missing underlying gossh.Conn")
		}
		ch, reqs, err := sshConn.OpenChannel(sshclient.ChannelTypeAIForward, nil)
		if err != nil {
			return nil, err
		}
		go gossh.DiscardRequests(reqs)
		conn := &e2eChannelConn{Channel: ch}
		go func() {
			<-ctx.Done()
			_ = conn.Close() //nolint:errcheck // close reverse channel on context cancel
		}()
		return conn, nil
	}
}

type e2eChannelConn struct {
	gossh.Channel
	closeOnce sync.Once
	closeErr  error
}

func (c *e2eChannelConn) Close() error {
	c.closeOnce.Do(func() { c.closeErr = c.Channel.Close() })
	return c.closeErr
}

func (c *e2eChannelConn) LocalAddr() net.Addr              { return e2eAddr("ssh-server") }
func (c *e2eChannelConn) RemoteAddr() net.Addr             { return e2eAddr("ssh-client") }
func (c *e2eChannelConn) SetDeadline(time.Time) error      { return nil }
func (c *e2eChannelConn) SetReadDeadline(time.Time) error  { return nil }
func (c *e2eChannelConn) SetWriteDeadline(time.Time) error { return nil }

type e2eAddr string

func (a e2eAddr) Network() string { return "ssh-reverse" }
func (a e2eAddr) String() string  { return string(a) }

func generateE2EHostKeyPEM(t *testing.T) []byte {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func writeE2ESSEToolCall(w http.ResponseWriter, callID, name, argsJSON string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	chunk := map[string]any{
		"id":      "chatcmpl-" + callID,
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "test-model",
		"choices": []map[string]any{
			{
				"index": 0,
				"delta": map[string]any{
					"role": "assistant",
					"tool_calls": []map[string]any{
						{
							"index": 0,
							"id":    callID,
							"type":  "function",
							"function": map[string]any{
								"name":      name,
								"arguments": argsJSON,
							},
						},
					},
				},
				"finish_reason": nil,
			},
		},
	}
	finish := map[string]any{
		"id":      "chatcmpl-" + callID,
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "test-model",
		"choices": []map[string]any{
			{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": "tool_calls",
			},
		},
	}
	writeE2ESSEJSON(w, chunk)
	writeE2ESSEJSON(w, finish)
	_, _ = io.WriteString(w, "data: [DONE]\n\n") //nolint:errcheck // test SSE fixture
	if flusher != nil {
		flusher.Flush()
	}
}

func writeE2ESSEText(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	chunk := map[string]any{
		"id":      "chatcmpl-text",
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "test-model",
		"choices": []map[string]any{
			{
				"index": 0,
				"delta": map[string]any{
					"role":    "assistant",
					"content": text,
				},
				"finish_reason": nil,
			},
		},
	}
	finish := map[string]any{
		"id":      "chatcmpl-text",
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "test-model",
		"choices": []map[string]any{
			{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": "stop",
			},
		},
	}
	writeE2ESSEJSON(w, chunk)
	writeE2ESSEJSON(w, finish)
	_, _ = io.WriteString(w, "data: [DONE]\n\n") //nolint:errcheck // test SSE fixture
	if flusher != nil {
		flusher.Flush()
	}
}

func writeE2ESSEJSON(w http.ResponseWriter, payload any) {
	raw, _ := json.Marshal(payload)    //nolint:errcheck // static map payload in test fixture
	_, _ = io.WriteString(w, "data: ") //nolint:errcheck // test SSE fixture
	_, _ = w.Write(raw)                //nolint:errcheck // test SSE fixture
	_, _ = io.WriteString(w, "\n\n")   //nolint:errcheck // test SSE fixture
}
