// Design: docs/architecture/cli/error-surface.md -- a refusal of several lines in the editor

package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: a rejected reload keeps the cause and fix in the viewport and
// uses only the problem on the feedback row.
// PREVENTS: clipping a storage conflict at the right edge of that row.
// METHOD: drive commit now through each editor with a long storage error
// and inspect the resulting model before any follow-up command.
func TestCommitReloadFailureUsesViewport(t *testing.T) {
	for _, name := range []string{"file", "session"} {
		t.Run(name, func(t *testing.T) {
			f := newWindowFixture(t)
			const baseline = "system { host edge-one; }\n"
			require.NoError(t, f.store.WriteFile(f.configPath, []byte(baseline), 0o600))
			f.reloadErr = opererr.Wrap(errors.New("explicit config changed externally"),
				"the change could not be saved", strings.Repeat("long explanation ", 10), "run ze doctor")
			var model *Model
			if name == "session" {
				model = f.model(t, "alice")
			} else {
				ed, err := NewEditorWithStorage(f.store, f.configPath)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, ed.Close()) })
				ed.SetReloadNotifier(func() error { return f.reloadErr })
				m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
				require.NoError(t, err)
				model = &m
			}
			t.Cleanup(func() { require.NoError(t, model.Close()) })
			require.NoError(t, model.editor.SetValue([]string{"system"}, "host", "edge-two"))
			commit := model.executeCommand("commit now")
			next, _ := model.Update(commit())
			result := mustModel(t, next)
			require.Equal(t, "commit failed: the change could not be saved", result.StatusMessage())
			require.Equal(t, "commit failed: "+f.reloadErr.Error(), result.ViewportContent())
			require.Equal(t, baseline, f.active(t))
		})
	}
}
