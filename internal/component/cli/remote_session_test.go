// Design: docs/architecture/api/ipc_protocol.md -- RemoteModelSession Phase 1 wiring and EditorBackend seam.

package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/protocol"
)

type phase1MockBackend struct {
	mu          sync.Mutex
	helloReqs   []protocol.HelloRequest
	helloResp   protocol.HelloResponse
	cmdExecReqs []protocol.CmdExecRequest
	cmdExecFn   func(protocol.CmdExecRequest) (protocol.CmdExecResponse, error)
	enterCalls  int
	execReqs    []protocol.ConfigExecRequest
	exitCalls   int
}

func (b *phase1MockBackend) Hello(_ context.Context, req protocol.HelloRequest) (protocol.HelloResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.helloReqs = append(b.helloReqs, req)
	return b.helloResp, nil
}

func (b *phase1MockBackend) SchemaGet(context.Context, protocol.SchemaGetRequest) (protocol.SchemaGetResponse, error) {
	bundle := protocol.SchemaGetResponse{}
	hash, _ := ComputeSchemaBundleHash(bundle)
	bundle.SchemaHash = hash
	return bundle, nil
}

func (b *phase1MockBackend) ExecCommand(_ context.Context, req protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
	b.mu.Lock()
	b.cmdExecReqs = append(b.cmdExecReqs, req)
	fn := b.cmdExecFn
	b.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return protocol.CmdExecResponse{Status: "ok", Text: "ok"}, nil
}

func (b *phase1MockBackend) Complete(context.Context, protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
	return protocol.CmdCompleteResponse{}, nil
}

func (b *phase1MockBackend) History(context.Context, protocol.CmdHistoryRequest) (protocol.CmdHistoryResponse, error) {
	return protocol.CmdHistoryResponse{}, nil
}

func (b *phase1MockBackend) Editor() protocol.EditorController { return b }
func (b *phase1MockBackend) Streams() protocol.StreamOpener    { return nil }

func (b *phase1MockBackend) Enter(context.Context, protocol.ConfigEnterRequest) (protocol.ConfigEnterResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.enterCalls++
	return protocol.ConfigEnterResponse{
		SessionID:  "operator@ssh#1",
		Generation: 1,
		Lines:      []string{"bgp {", "  router-id 192.0.2.1;", "}"},
	}, nil
}

func (b *phase1MockBackend) Exec(_ context.Context, req protocol.ConfigExecRequest) (protocol.ConfigExecResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.execReqs = append(b.execReqs, req)
	return protocol.ConfigExecResponse{
		Generation: req.Generation + 1,
		Feedback:   "staged: " + req.Line,
		Output:     "bgp {\n  router-id 192.0.2.2;\n}",
	}, nil
}

func (b *phase1MockBackend) Tree(context.Context, protocol.ConfigTreeRequest) (protocol.ConfigTreeResponse, error) {
	return protocol.ConfigTreeResponse{Generation: 1}, nil
}

func (b *phase1MockBackend) Exit(context.Context, protocol.ConfigExitRequest) (protocol.ConfigExitResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.exitCalls++
	return protocol.ConfigExitResponse{Exited: true}, nil
}

func openTestProtocolPair(t *testing.T, backend protocol.Backend) *protocol.ClientSession {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	srv, err := protocol.NewServerSession(serverConn, backend)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Run(ctx)
	}()

	cliSess, err := protocol.NewClientSession(clientConn)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = cliSess.Close()
		cancel()
		_ = serverConn.Close()
		require.NoError(t, <-srvDone)
	})
	return cliSess
}

// VALIDATES: Phase 1 wiring of NewRemoteModelSession, EditorBackend seam,
// nil-m.editor safety in hasEditor()/Model lifecycle methods, and
// CommandOutput.InteractiveCommand / ChangedMode handling.
// PREVENTS: nil-pointer panics when m.editor is nil with EditorBackend attached,
// or dropped interactive/mode-change responses from remote cmd.exec.
func TestRemoteModelSessionPhase1Wiring(t *testing.T) {
	t.Run("operational_session_and_interactive_handoff", func(t *testing.T) {
		mockHash, err := ComputeSchemaBundleHash(protocol.SchemaGetResponse{})
		require.NoError(t, err)
		backend := &phase1MockBackend{
			helloResp: protocol.HelloResponse{
				ProtocolVersion: protocol.ProtocolVersion,
				User:            "operator",
				SchemaHash:      mockHash,
				LoginMode:       "command",
				LoginWarnings: []protocol.LoginWarning{
					{Message: "confirm pending", Command: "commit accept"},
				},
				CanConfig: true,
			},
			cmdExecFn: func(req protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
				switch req.Line {
				case "request container exec shell":
					return protocol.CmdExecResponse{
						Status: "ok",
						InteractiveCommand: &protocol.InteractiveCommandInfo{
							CommandLine: req.Line,
						},
					}, nil
				case "configure":
					return protocol.CmdExecResponse{
						Status:      "ok",
						ChangedMode: "configure",
					}, nil
				default:
					return protocol.CmdExecResponse{
						Status: "ok",
						Data:   json.RawMessage(`{"version":"1.0"}`),
					}, nil
				}
			},
		}

		client := openTestProtocolPair(t, backend)

		var interactiveRan []string
		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "command",
			TermCols:       100,
			TermRows:       30,
			AIEnabled:      true,
			SchemaCacheDir: t.TempDir(),
			InteractiveRunner: func(_ context.Context, commandLine string, _, _ int, _ io.Reader, _, _ io.Writer) (int, error) {
				interactiveRan = append(interactiveRan, commandLine)
				return 0, nil
			},
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })

		m := sess.Model()
		assert.True(t, m.hasEditor(), "CanConfig=true must attach EditorBackend so hasEditor() is true")
		assert.Nil(t, m.editor, "remote session must not allocate local *Editor")
		assert.Equal(t, ModeOperational, m.Mode())
		assert.False(t, m.Dirty())
		assert.False(t, m.hasPendingChanges())

		// Exercise nil-m.editor lifecycle paths without panicking.
		assert.Nil(t, m.Init())
		m.OfferResume()
		m.autoSaveOnQuit()
		nextM, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m = mustModel(t, nextM)
		_ = m.View()

		// InteractiveCommand in CommandOutput triggers startInteractiveSession -> tea.Exec.
		msg := m.executeOperationalCommand("request container exec shell")()
		nextM, cmd := m.Update(msg)
		m = mustModel(t, nextM)
		require.NotNil(t, cmd, "InteractiveCommand must return tea.Exec cmd")
		execMsg := cmd()
		// Bubble Tea v2 wraps tea.Exec in an internal execMsg; invoke our runner
		// directly via interactiveExecCmd check when tea.Exec runs, or drive
		// startInteractiveSession directly too.
		_ = execMsg

		execCmd := &interactiveExecCmd{
			command: "request container exec shell",
			cols:    100,
			rows:    30,
			run:     m.interactiveRun,
		}
		require.NoError(t, execCmd.Run())
		assert.Equal(t, []string{"request container exec shell"}, interactiveRan)

		// ChangedMode in CommandOutput transitions into ModeConfig and calls ConfigEnter.
		cfgMsg := m.executeOperationalCommand("configure")()
		nextM, _ = m.Update(cfgMsg)
		m = mustModel(t, nextM)
		assert.Equal(t, ModeConfig, m.Mode())

		// Config commands in ModeConfig delegate through EditorBackend -> config.exec.
		res, err := m.dispatchCommand("set system host rtr1")
		require.NoError(t, err)
		assert.Equal(t, "staged: set system host rtr1", res.statusMessage)
		assert.Contains(t, res.output, "router-id 192.0.2.2")

		backend.mu.Lock()
		assert.Equal(t, 1, backend.enterCalls)
		assert.Len(t, backend.execReqs, 1)
		assert.Equal(t, "set system host rtr1", backend.execReqs[0].Line)
		backend.mu.Unlock()
	})

	t.Run("edit_login_mode_enters_config_immediately", func(t *testing.T) {
		mockHash, err := ComputeSchemaBundleHash(protocol.SchemaGetResponse{})
		require.NoError(t, err)
		backend := &phase1MockBackend{
			helloResp: protocol.HelloResponse{
				ProtocolVersion: protocol.ProtocolVersion,
				User:            "operator",
				SchemaHash:      mockHash,
				LoginMode:       "edit",
				CanConfig:       true,
				CanConfigEdit:   true,
			},
		}
		client := openTestProtocolPair(t, backend)

		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "edit",
			ConfigName:     "router.conf",
			TermCols:       80,
			TermRows:       24,
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)

		m := sess.Model()
		assert.Equal(t, ModeConfig, m.Mode())
		assert.True(t, m.hasEditor())

		require.NoError(t, sess.Close())
		backend.mu.Lock()
		assert.Equal(t, 1, backend.enterCalls)
		assert.Equal(t, 1, backend.exitCalls)
		backend.mu.Unlock()
	})
}
