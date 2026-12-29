//go:build ze_web

// Design: docs/architecture/web-interface.md -- the audit row of a discard in the browser
// Related: editor_adapter.go -- TakeDiscardAudit, which the web package looks for

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
)

// TestWebDiscardSavedThroughHubEditor clears an unreadable saved draft through
// the editor that the daemon gives to its web interface.
//
// VALIDATES: the draft goes, and the text of the audit row names its users.
// PREVENTS: an adapter without TakeDiscardAudit. It still compiles, and the
// browser of a real daemon then refuses `discard saved all`.
func TestWebDiscardSavedThroughHubEditor(t *testing.T) {
	fixture := newWebEditorRecoveryFixture(t)
	draft := cli.DraftPath("config.conf")
	require.NoError(t, fixture.store.WriteFile(draft, []byte("# ze-draft\n"+
		"#bob @ssh %2026-01-01T00:00:00Z set bgp router-id 192.0.2.9\n"+
		"set bgp no-such-setting hidden\n"), 0o600))

	outcome, err := fixture.manager(t).DiscardPending("alice", contract.DiscardRequest{Saved: true, Force: true})
	require.NoError(t, err)
	assert.Contains(t, outcome.Taken, "cleared the unreadable saved draft")
	assert.Contains(t, outcome.Taken, "bob")
	assert.NotContains(t, outcome.Taken, "hidden")
	assert.False(t, fixture.store.Exists(draft))
}
