// Design: docs/architecture/config/change-file-structural-ops.md -- a refusal over a saved draft or a change file shows none of its text
// Related: editor_unread_text.go -- unreadText

package cli

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

const unreadSecret = "synthetic-secret-7f31"

// unreadSecretLines are lines that the parser refuses, each for another reason.
var unreadSecretLines = map[string]string{
	"open quote":    `set system authentication user carol plaintext-password "` + unreadSecret,
	"unknown field": "set system authentication user carol " + unreadSecret + " 1",
	"unknown name":  "set " + unreadSecret + " 1",
	"unknown word":  unreadSecret + " system host router",
}

func captureDraftLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logged bytes.Buffer
	logger := draftLogger
	draftLogger = slogutil.LoggerWithOutput("cli.editor.draft", "debug", &logged)
	t.Cleanup(func() { draftLogger = logger })
	return &logged
}

// TestUnreadableDraftShowsNoText breaks a line of a saved draft that holds a
// secret.
//
// VALIDATES: the notice, the status line, the refusals and the log name the line
// and the command that clears the draft, and hold nothing of the line.
// PREVENTS: a password on the screen of whoever opens the editor.
func TestUnreadableDraftShowsNoText(t *testing.T) {
	for name, line := range unreadSecretLines {
		t.Run(name, func(t *testing.T) {
			logged := captureDraftLog(t)
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
			require.NoError(t, ed.SaveDraft())
			good := savedDraftText(t, ed)
			require.NoError(t, ed.store.WriteFile(DraftPath(ed.originalPath), []byte(good+line+"\n"), 0o600))

			ed.draftMtime = time.Unix(1, 0)
			changed, status := ed.checkDraftChanged()
			require.True(t, changed)
			require.False(t, ed.LoadDraft())
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.8"))
			_, commitErr := ed.CommitSession()
			require.Error(t, commitErr)
			_, _, showErr := ed.savedDraftToShow()
			require.Error(t, showErr)

			number := "line " + strconv.Itoa(strings.Count(good, "\n")+1) + ":"
			for where, text := range map[string]string{
				"status": status, "notice": ed.DraftNotice(), "commit": commitErr.Error(),
				"show": showErr.Error(), "log": logged.String(),
			} {
				assert.NotContains(t, text, unreadSecret, where)
				assert.Contains(t, text, number, where)
				assert.Contains(t, text, savedDraftClear, where)
				assert.Contains(t, text, DraftPath(ed.originalPath), where)
			}
		})
	}
}

// TestUnreadableChangeFileShowsNoText does the same with a change file, beside a
// saved draft that can be read.
//
// VALIDATES: the refusals and the log name the file, the line and the command
// that drops the changes, and hold nothing of the line.
// PREVENTS: a password that was never saved in the answer to a save.
func TestUnreadableChangeFileShowsNoText(t *testing.T) {
	for name, line := range unreadSecretLines {
		t.Run(name, func(t *testing.T) {
			logged := captureDraftLog(t)
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
			require.NoError(t, ed.SaveDraft())
			path := ChangePath(ed.originalPath, ed.session.User)
			require.NoError(t, ed.store.WriteFile(path, []byte(line+"\n"), 0o600))

			require.True(t, ed.LoadDraft(), "what is saved is still shown")
			setErr := ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.8")
			require.ErrorIs(t, setErr, errChangeFileUnparsable)
			saveErr := ed.SaveDraft()
			require.ErrorIs(t, saveErr, errChangeFileUnparsable)
			for where, text := range map[string]string{
				"edit": setErr.Error(), "save": saveErr.Error(), "log": logged.String(),
			} {
				assert.NotContains(t, text, unreadSecret, where)
				assert.Contains(t, text, path, where)
				assert.Contains(t, text, "line 1:", where)
				assert.Contains(t, text, "discard all", where)
			}
			_, _, err := ed.readChangeFileContent(ed.store, path)
			require.ErrorContains(t, err, "line 1:")
			assert.NotContains(t, err.Error(), unreadSecret)
		})
	}
}
