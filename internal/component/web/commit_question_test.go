// Design: docs/architecture/web-interface.md -- Commit, discard, and pending-change handlers
// Related: editor_commit_window.go -- runCommitFrom, verifyCommitFrom, CommitNow
// Related: cli_terminal.go -- terminalCommitOutput, terminalCommandFailed

package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
)

// questionEditor is an editor whose commit is refused over conflicts before it
// is validated.
type questionEditor struct {
	*testEditorAdapter
	err error
}

func (e *questionEditor) CommitCandidate(bool) (string, error) { return "", e.err }
func (e *questionEditor) VerifySession() error                 { return e.err }

func questionManager(t *testing.T, conflicts []contract.Conflict) *EditorManager {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte("# ze config\n"), 0o600))
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	open := testEditorFactory()
	factory := func(store any, path string) (contract.Editor, error) {
		ed, err := open(store, path)
		if err != nil {
			return nil, err
		}
		adapter, ok := ed.(*testEditorAdapter)
		require.True(t, ok)
		return &questionEditor{testEditorAdapter: adapter, err: &contract.ConflictError{Conflicts: conflicts}}, nil
	}
	mgr := NewEditorManager(testConfigStore(t, configPath), configPath, schema, factory, testEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })
	return mgr
}

// TestQuestionListsChanges refuses a web commit over hand-built conflicts, on
// each surface of the web editor.
//
// VALIDATES: the terminal, `commit verify`, CommitNow and the commit modal print
// the sentence, the changes and the fix of the conflict below the heading of the
// surface, and the terminal's answer still counts as a failed command.
// PREVENTS: an `error:` line that names only the paths, and a refused commit
// that the web takes for one that applied.
func TestQuestionListsChanges(t *testing.T) {
	conflicts := []contract.Conflict{{
		Type: contract.ConflictStale, Path: "interface dummy target",
		Problem: "interface dummy target was changed by marie since you deleted it",
		Changes: "- interface dummy target mtu 1400\n+ interface dummy target mtu 1500\n",
		Fix:     "commit now force deletes it anyway, discard interface dummy target keeps it",
	}, {
		Problem:     "the order of interface dummy was changed since you deleted it",
		Fix:         "discard interface dummy keeps it",
		Unforceable: true,
	}}
	const body = "commit refused: interface dummy target was changed by marie since you deleted it\n" +
		"    - interface dummy target mtu 1400\n" +
		"    + interface dummy target mtu 1500\n" +
		"    fix: commit now force deletes it anyway, discard interface dummy target keeps it\n" +
		"commit refused: the order of interface dummy was changed since you deleted it\n" +
		"    fix: discard interface dummy keeps it\n"
	require.Equal(t, body, cli.ConflictsText("", conflicts))

	for _, args := range [][]string{{"now"}, {"now", "force"}, {"verify"}} {
		t.Run("commit "+args[len(args)-1], func(t *testing.T) {
			output := executeTerminalCommit(questionManager(t, conflicts), "testuser", cliCommand{Verb: verbCommit, Args: args})
			assert.Equal(t, "commit conflicts:\n"+body, output)
			assert.True(t, terminalCommandFailed(output), "a refused commit is a failed command")
		})
	}

	t.Run("CommitNow", func(t *testing.T) {
		_, err := questionManager(t, conflicts).CommitNow("testuser")
		require.EqualError(t, err, "commit conflicts:\n"+body)
	})

	t.Run("commit modal", func(t *testing.T) {
		renderer, err := newHubRenderer()
		require.NoError(t, err)
		handler := HandleConfigCommitWithAuthorizerAndAudit(questionManager(t, conflicts), renderer, nil, nil, nil)
		req := authedRequest(t, http.MethodPost, "/config/commit/", nil)
		req.Header.Set("HX-Request", htmxRequestTrue)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Contains(t, rec.Body.String(), "Commit conflicts:\n"+body)
	})
	assert.True(t, terminalCommandFailed(modalConflictsHeading+body))
}
