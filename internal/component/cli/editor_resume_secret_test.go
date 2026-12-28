// Design: docs/architecture/config/change-file-structural-ops.md -- the text about a replaced value masks a secret
// Related: editor_resume_notice.go -- tellReplaced

package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestDraftMarkerResumeMasksSecrets lets two sessions set the password of one
// user, and resumes the older from the later. The later one also renames an
// entry that the older one deletes, so the rebuild has something to log.
//
// VALIDATES: AC-17: the answer of `resume session` names the setting with both
// values masked, the notice log holds neither of them, and nor does any log
// line, debug included. The answer says it, so the notice does not come again.
// PREVENTS: a credential in clear in a text about a replaced value.
func TestDraftMarkerResumeMasksSecrets(t *testing.T) {
	const olderKey, laterKey = "older-key-51c7-tail", "later-key-90ab-tail"
	carol := []string{"system", "authentication", "user", "carol"}
	var logged bytes.Buffer
	logger := draftLogger
	draftLogger = slogutil.LoggerWithOutput("cli.editor.draft", "debug", &logged)
	t.Cleanup(func() { draftLogger = logger })

	store, configPath := resumeTestStore(t)
	older, ed := resumeAt(t, store, configPath, 1), resumeAt(t, store, configPath, 2)
	require.NoError(t, older.SetValue(carol, "plaintext-password", olderKey))
	require.NoError(t, ed.SetValue(carol, "plaintext-password", laterKey))
	savedReuseMove(t, older, "rename", "target", "moved")
	savedReuseMove(t, ed, "rename", "sibling", "elsewhere")
	require.NoError(t, older.DeleteByPath(savedReuseDummy("sibling")))

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	result, err := model.dispatchCommand("resume session all")
	require.NoError(t, err)

	log := resumeFileText(t, store, DiscardNoticePath(configPath, "thomas"))
	require.NotEmpty(t, log)
	assert.Contains(t, result.output, "the change of the later session was kept")
	assert.Contains(t, result.output, "user carol plaintext-password "+config.SecretDataPlaceholder)
	require.NotEmpty(t, logged.String(), "the operation that does not fit is logged")
	for name, text := range map[string]string{
		"answer": result.output, "status": result.statusMessage, "notice log": log, "log": logged.String(),
	} {
		assert.NotContains(t, text, olderKey, name)
		assert.NotContains(t, text, laterKey, name)
		assert.NotContains(t, text, "$9$", name)
	}
	assert.Empty(t, ed.TakeDiscardNotice(), "the answer said it")
}
