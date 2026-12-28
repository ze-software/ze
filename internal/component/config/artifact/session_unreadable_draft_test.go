// Design: docs/architecture/web-interface.md -- explicit native saved sessions in artifacts.
package artifact_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestArtifactSessionUnreadableDraftNamesItsCommand resumes a session of an
// artifact whose saved draft has no header, runs the command that the refusal
// prints, and resumes again.
//
// VALIDATES: the refusal ends with one command, which clears the draft of this
// artifact and not that of the daemon's own store.
// PREVENTS: a second fix, `ze show doctor`, after the command that helps.
func TestArtifactSessionUnreadableDraftNamesItsCommand(t *testing.T) {
	fixture := newPolicyHTTP(t, nil, false)
	id := artifactOperationUpload(t, fixture)
	require.NoError(t, fixture.owner.ChangeStore(t.Context(), "alice", id, func(target storage.Storage) error {
		return target.WriteFile(editor.DraftPath("router.conf"), []byte("set bgp router-id 192.0.2.99\n"), 0o600)
	}))
	resume := "request config artifact session resume artifact " + id + " name router.conf"

	refused := artifactOperationCall(t, fixture, resume)
	require.Equal(t, plugin.StatusError, refused.Status)
	lines := strings.Split(refused.Error, "\n")
	require.Len(t, lines, 3, "the problem, the reason and one fix")
	require.Equal(t, "the saved draft router.conf.draft cannot be read", lines[0])
	line, found := strings.CutPrefix(lines[2], "fix: ze ")
	require.True(t, found, lines[2])
	require.Equal(t, "request config artifact key delete artifact "+id+" key file/active/router.conf.draft", line)

	artifactOperationData(t, fixture, line)
	artifactOperationData(t, fixture, resume)
}
