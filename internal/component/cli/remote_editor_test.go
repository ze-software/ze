// Design: docs/architecture/config/yang-config-design.md -- shadow-tree RemoteEditorBackend and Model integration
// Design: docs/architecture/api/ipc_protocol.md -- tree-delta reconstruction and config.tree auto-resync

package cli

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/protocol"
)

type shadowEditorMockBackend struct {
	mu                 sync.Mutex
	lines              []string
	baseline           []string
	gen                uint64
	path               []string
	hints              []protocol.ValidationHint
	recoverable        bool
	adoptable          []protocol.AdoptableSession
	confirmPending     bool
	confirmDeadline    int64
	awaitingConfirm    bool
	pendingConfirmKind string
	opHistory          []string
	cfgHistory         []string

	forceMismatch bool
	execReqs      []protocol.ConfigExecRequest
	treeCalls     atomic.Int32
	enterCalls    atomic.Int32
	exitCalls     atomic.Int32
}

func (b *shadowEditorMockBackend) Hello(context.Context, protocol.HelloRequest) (protocol.HelloResponse, error) {
	bundle := protocol.SchemaGetResponse{}
	hash, _ := ComputeSchemaBundleHash(bundle)
	return protocol.HelloResponse{
		ProtocolVersion:    protocol.ProtocolVersion,
		User:               "operator",
		SchemaHash:         hash,
		SchemaMatch:        true,
		LoginMode:          "edit",
		CanConfig:          true,
		CanConfigEdit:      true,
		RecoverableSecrets: b.recoverable,
		SessionID:          "operator@ssh#shadow",
	}, nil
}

func (b *shadowEditorMockBackend) SchemaGet(context.Context, protocol.SchemaGetRequest) (protocol.SchemaGetResponse, error) {
	bundle := protocol.SchemaGetResponse{}
	hash, _ := ComputeSchemaBundleHash(bundle)
	bundle.SchemaHash = hash
	return bundle, nil
}

func (b *shadowEditorMockBackend) ExecCommand(context.Context, protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
	return protocol.CmdExecResponse{Status: "ok"}, nil
}

func (b *shadowEditorMockBackend) Complete(context.Context, protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
	return protocol.CmdCompleteResponse{}, nil
}

func (b *shadowEditorMockBackend) History(_ context.Context, req protocol.CmdHistoryRequest) (protocol.CmdHistoryResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if req.Mode == modeNameConfig {
		return protocol.CmdHistoryResponse{Entries: slices.Clone(b.cfgHistory)}, nil
	}
	return protocol.CmdHistoryResponse{Entries: slices.Clone(b.opHistory)}, nil
}

func (b *shadowEditorMockBackend) Editor() protocol.EditorController { return b }
func (b *shadowEditorMockBackend) Streams() protocol.StreamOpener    { return nil }

func (b *shadowEditorMockBackend) Enter(context.Context, protocol.ConfigEnterRequest) (protocol.ConfigEnterResponse, error) {
	b.enterCalls.Add(1)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.gen == 0 {
		b.gen = 1
	}
	return protocol.ConfigEnterResponse{
		SessionID:           "operator@ssh#shadow",
		Generation:          b.gen,
		BaselineHash:        protocol.HashLines(b.lines),
		Lines:               slices.Clone(b.lines),
		RecoverableSecrets:  b.recoverable,
		ValidationHints:     slices.Clone(b.hints),
		DiffGutter:          b.diffGutterLocked(),
		AdoptableSessions:   slices.Clone(b.adoptable),
		ConfirmPending:      b.confirmPending,
		ConfirmDeadlineUnix: b.confirmDeadline,
		Path:                slices.Clone(b.path),
	}, nil
}

func (b *shadowEditorMockBackend) Exec(_ context.Context, req protocol.ConfigExecRequest) (protocol.ConfigExecResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.execReqs = append(b.execReqs, req)

	if b.awaitingConfirm {
		b.awaitingConfirm = false
		kind := b.pendingConfirmKind
		b.pendingConfirmKind = ""
		if strings.EqualFold(req.Line, "y") {
			if kind == "discard" {
				b.lines = slices.Clone(b.baseline)
				b.hints = nil
			}
			b.gen++
			return protocol.ConfigExecResponse{
				Generation:      b.gen,
				Path:            slices.Clone(b.path),
				Feedback:        "confirmed: " + kind,
				ShowHints:       req.ShowHints,
				ValidationHints: slices.Clone(b.hints),
				DiffGutter:      b.diffGutterLocked(),
			}, nil
		}
		b.gen++
		return protocol.ConfigExecResponse{
			Generation:      b.gen,
			Path:            slices.Clone(b.path),
			Feedback:        "canceled: " + kind,
			ShowHints:       req.ShowHints,
			ValidationHints: slices.Clone(b.hints),
			DiffGutter:      b.diffGutterLocked(),
		}, nil
	}

	if req.Content != nil {
		b.lines = append(b.lines[:len(b.lines)-1], "  loaded-snippet true;", "}")
		b.gen++
		return protocol.ConfigExecResponse{
			Generation:      b.gen,
			Path:            slices.Clone(req.Path),
			Feedback:        "Configuration merged from terminal",
			ShowHints:       req.ShowHints,
			ValidationHints: slices.Clone(b.hints),
			DiffGutter:      b.diffGutterLocked(),
		}, nil
	}

	var delta *protocol.TreeDelta
	systemPrefix := []string{
		"system {",
		"  host-name edge-router-01;",
		"  domain-name example.net;",
		"  ntp {",
		"    server 192.0.2.10;",
		"    server 192.0.2.11;",
		"    server 192.0.2.12;",
		"  }",
		"  logging {",
		"    level info;",
		"    facility local7;",
		"  }",
		"}",
	}
	switch {
	case b.forceMismatch:
		b.forceMismatch = false
		b.lines = append(slices.Clone(systemPrefix),
			"bgp {",
			"  router-id 192.0.2.99;",
			"  peer edge-new {",
			"  }",
			"  inactive: peer edge1 {",
			"    description primary;",
			"  }",
			"}",
		)
		prevGen := b.gen
		b.gen += 5
		// Deliberate wrong FromGeneration to force client mismatch + config.tree resync.
		delta = &protocol.TreeDelta{
			FromGeneration: prevGen + 3,
			ToGeneration:   b.gen,
			Patches: []protocol.TreePatchOp{{
				Op:          protocol.TreePatchReplace,
				Start:       len(systemPrefix) + 1,
				DeleteCount: 1,
				Lines:       []string{"  router-id 192.0.2.99;"},
			}},
		}
	case req.Line == "set bgp router-id 192.0.2.2":
		b.lines = append(slices.Clone(systemPrefix),
			"bgp {",
			"  router-id 192.0.2.2;",
			"  peer edge1 {",
			"    description primary;",
			"  }",
			"  peer edge2 {",
			"    description backup;",
			"  }",
			"}",
		)
		b.hints = []protocol.ValidationHint{{
			Line:     len(systemPrefix) + 2,
			Severity: "warning",
			Message:  `peer edge1: missing required field "remote as"`,
		}}
		b.gen++
	case req.Line == "delete bgp peer edge2 description":
		b.lines = append(slices.Clone(systemPrefix),
			"bgp {",
			"  router-id 192.0.2.2;",
			"  peer edge1 {",
			"    description primary;",
			"  }",
			"  peer edge2 {",
			"  }",
			"}",
		)
		b.gen++
	case req.Line == "deactivate bgp peer edge1":
		b.lines = append(slices.Clone(systemPrefix),
			"bgp {",
			"  router-id 192.0.2.2;",
			"  inactive: peer edge1 {",
			"    description primary;",
			"  }",
			"  peer edge2 {",
			"  }",
			"}",
		)
		b.gen++
	case req.Line == "insert bgp peer edge2 before edge1":
		b.lines = append(slices.Clone(systemPrefix),
			"bgp {",
			"  router-id 192.0.2.2;",
			"  peer edge2 {",
			"  }",
			"  inactive: peer edge1 {",
			"    description primary;",
			"  }",
			"}",
		)
		b.gen++
	case req.Line == "rename bgp peer edge2 to edge-new":
		b.lines = append(slices.Clone(systemPrefix),
			"bgp {",
			"  router-id 192.0.2.2;",
			"  peer edge-new {",
			"  }",
			"  inactive: peer edge1 {",
			"    description primary;",
			"  }",
			"}",
		)
		b.gen++
	case req.Line == "commit now":
		b.baseline = slices.Clone(b.lines)
		b.hints = nil
		b.gen++
	case req.Line == "rollback 1":
		b.lines = append(slices.Clone(systemPrefix),
			"bgp {",
			"  router-id 192.0.2.1;",
			"  peer edge1 {",
			"    description primary;",
			"  }",
			"}",
		)
		from := b.gen
		b.gen++
		delta = &protocol.TreeDelta{
			FromGeneration: from,
			ToGeneration:   b.gen,
			FullResync:     true,
		}
	case req.Line == "discard saved all":
		b.awaitingConfirm = true
		b.pendingConfirmKind = "discard"
		b.gen++
		return protocol.ConfigExecResponse{
			Generation:      b.gen,
			Path:            slices.Clone(b.path),
			ConfirmPrompt:   "Pending changes. Confirm discard saved draft? [y/N]",
			Feedback:        "Pending changes. Confirm discard saved draft? [y/N]",
			ShowHints:       req.ShowHints,
			ValidationHints: slices.Clone(b.hints),
			DiffGutter:      b.diffGutterLocked(),
		}, nil
	case req.Line == "exit":
		b.gen++
		return protocol.ConfigExecResponse{
			Generation: b.gen,
			Exited:     true,
			Feedback:   "Exited config mode",
			ShowHints:  req.ShowHints,
		}, nil
	default:
		b.gen++
	}

	return protocol.ConfigExecResponse{
		Generation:      b.gen,
		Path:            slices.Clone(b.path),
		Feedback:        "ok: " + req.Line,
		ShowHints:       req.ShowHints,
		ValidationHints: slices.Clone(b.hints),
		DiffGutter:      b.diffGutterLocked(),
		TreeDelta:       delta,
	}, nil
}

func (b *shadowEditorMockBackend) Tree(context.Context, protocol.ConfigTreeRequest) (protocol.ConfigTreeResponse, error) {
	b.treeCalls.Add(1)
	b.mu.Lock()
	defer b.mu.Unlock()
	return protocol.ConfigTreeResponse{
		Generation:      b.gen,
		BaselineHash:    protocol.HashLines(b.lines),
		Lines:           slices.Clone(b.lines),
		ValidationHints: slices.Clone(b.hints),
		DiffGutter:      b.diffGutterLocked(),
		Path:            slices.Clone(b.path),
	}, nil
}

func (b *shadowEditorMockBackend) Exit(context.Context, protocol.ConfigExitRequest) (protocol.ConfigExitResponse, error) {
	b.exitCalls.Add(1)
	return protocol.ConfigExitResponse{Exited: true}, nil
}

func (b *shadowEditorMockBackend) CandidateLines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.lines)
}

func (b *shadowEditorMockBackend) diffGutterLocked() protocol.DiffGutterSummary {
	delta := protocol.ComputeTreeDelta(0, 1, b.baseline, b.lines)
	if delta.FullResync {
		return protocol.DiffGutterSummary{Modified: max(len(b.baseline), len(b.lines))}
	}
	var summary protocol.DiffGutterSummary
	for _, p := range delta.Patches {
		switch p.Op {
		case protocol.TreePatchInsert:
			summary.Added += len(p.Lines)
		case protocol.TreePatchDelete:
			summary.Deleted += p.DeleteCount
		case protocol.TreePatchReplace:
			common := min(p.DeleteCount, len(p.Lines))
			summary.Modified += common
			if len(p.Lines) > p.DeleteCount {
				summary.Added += len(p.Lines) - p.DeleteCount
			} else if p.DeleteCount > len(p.Lines) {
				summary.Deleted += p.DeleteCount - len(p.Lines)
			}
		}
	}
	return summary
}

// VALIDATES: Phase 3 RemoteEditorBackend shadow-tree patch reconstruction across
// set/delete/deactivate/insert/rename/commit/rollback (full-resync), generation
// mismatch auto-resync (R-1), RecoverableSecrets=false mask preservation,
// ConfirmPrompt handling on Model, load terminal paste mode, history hydration,
// adoptable session notice, and 0-RPC local resize/scroll/gutter/search.
// PREVENTS: Shadow tree drift, unmasked secrets on client, stuck confirm prompts,
// or SSH round trips on UI-local operations.
func TestRemoteEditorShadowTreeAndResync(t *testing.T) {
	t.Run("delta_reconstruction_resync_and_zero_rpc_local_ui", func(t *testing.T) {
		initial := []string{
			"system {",
			"  host-name edge-router-01;",
			"  domain-name example.net;",
			"  ntp {",
			"    server 192.0.2.10;",
			"    server 192.0.2.11;",
			"    server 192.0.2.12;",
			"  }",
			"  logging {",
			"    level info;",
			"    facility local7;",
			"  }",
			"}",
			"bgp {",
			"  router-id 192.0.2.1;",
			"  peer edge1 {",
			"    description primary;",
			"  }",
			"  peer edge2 {",
			"    description backup;",
			"  }",
			"}",
		}
		backend := &shadowEditorMockBackend{
			lines:      slices.Clone(initial),
			baseline:   slices.Clone(initial),
			opHistory:  []string{"show bgp"},
			cfgHistory: []string{"show"},
		}
		client := openTestProtocolPair(t, backend)

		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "edit",
			TermCols:       100,
			TermRows:       30,
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })

		m := sess.Model()
		require.Equal(t, ModeConfig, m.Mode())
		assert.False(t, m.Dirty())
		assert.False(t, m.hasPendingChanges())
		assert.Equal(t, []string{"show"}, m.history.Entries())

		// Initial resize renders candidate lines locally with 0 extra RPCs.
		execCountBefore := len(backend.execReqs)
		treeCountBefore := backend.treeCalls.Load()
		nextM, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m = mustModel(t, nextM)
		assert.Contains(t, m.ViewportContent(), "router-id 192.0.2.1;")
		assert.Equal(t, execCountBefore, len(backend.execReqs))
		assert.Equal(t, treeCountBefore, backend.treeCalls.Load())

		// Apply set, delete, deactivate, insert, rename via Model dispatch.
		for _, cmdLine := range []string{
			"set bgp router-id 192.0.2.2",
			"delete bgp peer edge2 description",
			"deactivate bgp peer edge1",
			"insert bgp peer edge2 before edge1",
			"rename bgp peer edge2 to edge-new",
		} {
			msg := m.executeCommand(cmdLine)()
			nextM, _ = m.Update(msg)
			m = mustModel(t, nextM)
		}

		assert.True(t, m.Dirty())
		assert.True(t, m.hasPendingChanges())
		assert.Equal(t, int32(0), backend.treeCalls.Load(), "delta updates should avoid config.tree")
		assert.Contains(t, m.ViewportContent(), "peer edge-new {")
		assert.Contains(t, m.ViewportContent(), "inactive: peer edge1 {")
		assert.NotEmpty(t, m.ValidationWarnings(), "daemon warning hint must sync onto Model")
		assert.Contains(t, m.ViewportContent(), "*   router-id 192.0.2.2;", "diff gutter must mark modified line")

		// Local resize, viewport scroll, and `/` search perform ZERO SSH RPCs.
		backend.mu.Lock()
		execCountBefore = len(backend.execReqs)
		backend.mu.Unlock()
		treeCountBefore = backend.treeCalls.Load()

		nextM, _ = m.Update(tea.WindowSizeMsg{Width: 84, Height: 22})
		m = mustModel(t, nextM)
		nextM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		m = mustModel(t, nextM)
		nextM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
		m = mustModel(t, nextM)

		searchComps := m.searchConfig("edge-new")
		assert.NotEmpty(t, searchComps, "/ search must match shadow lines locally")

		backend.mu.Lock()
		assert.Equal(t, execCountBefore, len(backend.execReqs), "local resize/scroll/search must send 0 config.exec RPCs")
		backend.mu.Unlock()
		assert.Equal(t, treeCountBefore, backend.treeCalls.Load(), "local resize/scroll/search must send 0 config.tree RPCs")

		// Commit updates baselineLines and clears diff gutter + Dirty().
		msg := m.executeCommand("commit now")()
		nextM, _ = m.Update(msg)
		m = mustModel(t, nextM)
		assert.False(t, m.Dirty())
		assert.False(t, m.hasPendingChanges())
		assert.Empty(t, m.ValidationWarnings())
		assert.NotContains(t, m.ViewportContent(), "*   router-id")

		// Rollback emits FullResync: true -> triggers automatic config.tree resync.
		msg = m.executeCommand("rollback 1")()
		nextM, _ = m.Update(msg)
		m = mustModel(t, nextM)
		assert.Equal(t, int32(1), backend.treeCalls.Load(), "FullResync must trigger automatic config.tree")
		assert.True(t, m.Dirty(), "rollback differing from committed baseline must mark dirty")
		assert.Contains(t, m.ViewportContent(), "router-id 192.0.2.1;")

		// Generation mismatch forces automatic config.tree full resync (Risk R-1).
		backend.mu.Lock()
		backend.forceMismatch = true
		backend.mu.Unlock()
		msg = m.executeCommand("set bgp router-id 192.0.2.99")()
		nextM, _ = m.Update(msg)
		m = mustModel(t, nextM)
		assert.Equal(t, int32(2), backend.treeCalls.Load(), "generation mismatch must trigger automatic config.tree")
		assert.Contains(t, m.ViewportContent(), "router-id 192.0.2.99;")
	})

	t.Run("masked_secrets_confirm_prompt_adoptable_and_paste_mode", func(t *testing.T) {
		maskedLines := []string{
			"system {",
			"  authentication {",
			"    user operator {",
			"      password SECRET-DATA;",
			"    }",
			"  }",
			"}",
		}
		backend := &shadowEditorMockBackend{
			lines:       slices.Clone(maskedLines),
			baseline:    slices.Clone(maskedLines),
			recoverable: false,
			adoptable: []protocol.AdoptableSession{{
				SessionID:   "operator@ssh#prev",
				User:        "operator",
				Origin:      "ssh",
				ChangeCount: 2,
			}},
		}
		client := openTestProtocolPair(t, backend)

		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "edit",
			TermCols:       100,
			TermRows:       30,
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })

		m := sess.Model()
		// Adoptable session notice surfaces on entry in config mode.
		assert.Contains(t, m.ViewportContent(), "operator@ssh#prev")
		assert.Contains(t, m.ViewportContent(), "resume session operator@ssh#prev")

		// Masked candidate lines remain untouched when RecoverableSecrets is false.
		hooks, ok := m.editorBackend.(RemoteEditorHooks)
		require.True(t, ok)
		assert.False(t, hooks.RecoverableSecrets())
		assert.Contains(t, strings.Join(hooks.CandidateLines(), "\n"), "SECRET-DATA")
		m.showConfigContent()
		assert.Contains(t, m.ViewportContent(), "SECRET-DATA")

		// ConfirmPrompt surfaces on Model and resolves cleanly with y / n.
		msg := m.executeCommand("discard saved all")()
		nextM, _ := m.Update(msg)
		m = mustModel(t, nextM)
		assert.True(t, m.confirmRemote)
		assert.Equal(t, "Pending changes. Confirm discard saved draft? [y/N]", m.StatusMessage())

		nextM, cmd := m.Update(tea.KeyPressMsg{Text: "y"})
		m = mustModel(t, nextM)
		assert.False(t, m.confirmRemote)
		require.NotNil(t, cmd)
		nextM, _ = m.Update(cmd())
		m = mustModel(t, nextM)
		assert.Equal(t, "confirmed: discard", m.StatusMessage())
		assert.Empty(t, hooks.ConfirmPrompt())

		// Second confirm canceled with 'n'.
		msg = m.executeCommand("discard saved all")()
		nextM, _ = m.Update(msg)
		m = mustModel(t, nextM)
		require.True(t, m.confirmRemote)
		nextM, cmd = m.Update(tea.KeyPressMsg{Text: "n"})
		m = mustModel(t, nextM)
		require.NotNil(t, cmd)
		nextM, _ = m.Update(cmd())
		m = mustModel(t, nextM)
		assert.Equal(t, "canceled: discard", m.StatusMessage())
		assert.Empty(t, hooks.ConfirmPrompt())

		// load terminal accumulates locally and sends Content in a single config.exec RPC.
		backend.mu.Lock()
		execBeforePaste := len(backend.execReqs)
		backend.mu.Unlock()

		msg = m.executeCommand("load terminal absolute merge")()
		nextM, _ = m.Update(msg)
		m = mustModel(t, nextM)
		assert.True(t, m.pasteMode)
		backend.mu.Lock()
		assert.Equal(t, execBeforePaste, len(backend.execReqs), "entering paste mode must issue 0 RPCs")
		backend.mu.Unlock()

		nextM, _ = m.Update(tea.KeyPressMsg{Text: "system host rtr1"})
		m = mustModel(t, nextM)
		nextM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = mustModel(t, nextM)
		nextM, _ = m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		m = mustModel(t, nextM)
		assert.False(t, m.pasteMode)

		backend.mu.Lock()
		require.Equal(t, execBeforePaste+1, len(backend.execReqs))
		lastReq := backend.execReqs[len(backend.execReqs)-1]
		backend.mu.Unlock()
		assert.Equal(t, "load terminal absolute merge", lastReq.Line)
		require.NotNil(t, lastReq.Content)
		assert.Equal(t, "system host rtr1\n", *lastReq.Content)
		assert.Contains(t, m.ViewportContent(), "loaded-snippet true;")
	})
}
