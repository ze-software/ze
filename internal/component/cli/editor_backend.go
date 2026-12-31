// Design: docs/architecture/config/yang-config-design.md -- EditorBackend seam for local and remote editors
// Related: editor_transport.go -- (*Editor).ExecuteConfigCommand implementation.
// Related: remote_editor.go -- RemoteEditorBackend adapter over protocol.ClientSession.

package cli

import (
	"context"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
)

// EditorBackend executes configuration editor commands against either a local
// *Editor or a remote daemon editor over the ze-cli protocol.
type EditorBackend interface {
	ExecuteConfigCommand(contract.ConfigCommandRequest) (contract.ConfigCommandResult, error)
}

var _ EditorBackend = (*Editor)(nil)

// RemoteEditorHooks exposes session lifecycle and shadow-tree state queries for
// remote EditorBackend implementations without changing *Editor or breaking
// existing Model tests.
type RemoteEditorHooks interface {
	EditorBackend
	EnterConfig(ctx context.Context) error
	ExitConfig(ctx context.Context) error
	FetchHistory(ctx context.Context, mode EditorMode, limit int) ([]string, error)
	Dirty() bool
	HasPendingChanges() bool
	CandidateLines() []string
	BaselineLines() ([]string, bool)
	ValidationHints() []protocol.ValidationHint
	DiffGutterEnabled() bool
	RecoverableSecrets() bool
	AdoptableNotice() string
	ConfirmPrompt() string
	Exited() bool
	Path() []string
	ConfirmStatus() (pending bool, deadlineUnix int64)
	SearchSetView() string
}

// SetEditorBackend installs an EditorBackend on the model (such as a remote
// ze-cli editor adapter). When set, hasEditor() reports true even when m.editor
// is nil.
func (m *Model) SetEditorBackend(b EditorBackend) {
	m.editorBackend = b
	if b != nil {
		m.showHints = true
	}
}

// ConfigCompletionProvider supplies YANG-driven config-mode completions
// when no local *Editor / *Completer is attached.
type ConfigCompletionProvider interface {
	CompleteConfig(input string, contextPath []string) []Completion
}

// SetConfigCompleter installs a ConfigCompletionProvider on the model for
// remote or cached YANG configuration completion.
func (m *Model) SetConfigCompleter(cc ConfigCompletionProvider) {
	m.configCompleter = cc
}
