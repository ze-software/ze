//go:build ze_bgp && ze_ssh

// Design: docs/architecture/api/architecture.md -- "API Config Session Delta Commits", the verify
// Related: api.go -- buildAPIShared, the same session factory over the same editor

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const apiVerifyConfig = `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
}
`

// TestAPIVerifyAnswersWhatTheCommitAnswers verifies an API session, over the real
// editor, after another session committed.
//
// VALIDATES: the validation and the live verify get the configuration that the
// commit would publish, with what the other session committed. A change that
// overlaps and a list that shuts the caller out give the refusal of the commit.
// The verify publishes and stages nothing, and the session stays open.
// PREVENTS: `"valid": true` for a session whose commit is refused, because the
// verify judged the configuration as it was when the session opened.
func TestAPIVerifyAnswersWhatTheCommitAnswers(t *testing.T) {
	remote := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, false)
	for _, test := range []struct {
		name    string
		path    []string
		value   string
		refused string
	}{
		{name: "another setting", path: []string{"bgp", "session", "asn", "local"}, value: "65010"},
		{name: "the same setting", path: []string{"bgp", "router-id"}, value: "8.8.8.8", refused: "router-id"},
		{name: "a list without the caller", path: []string{"environment", "ssh", "allow-from"}, value: "192.0.2.1", refused: "198.51.100.7"},
	} {
		t.Run(test.name, func(t *testing.T) {
			const configPath = "ze.conf"
			store, err := storage.Create(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			require.NoError(t, store.WriteFile(configPath, []byte(apiVerifyConfig), 0o600))
			sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
				return cli.NewEditorWithStorage(store, configPath)
			})
			var validated, asked string
			sessions.SetValidationHook(func(_, candidate string) error {
				validated = candidate
				return nil
			})
			sessions.SetVerifyHook(func(_ sourceaccess.CommitOrigin, previous, candidate string) ([]rpc.VerifyWarning, error) {
				assert.Contains(t, previous, "9.9.9.9", "what is committed now")
				asked = candidate
				return nil, nil
			})

			alice, err := sessions.Enter("alice")
			require.NoError(t, err)
			require.NoError(t, sessions.Set(&api.ConfigSetRequest{Username: "alice", SessionID: alice, Path: test.path, Value: test.value}))
			bob, err := sessions.Enter("bob")
			require.NoError(t, err)
			require.NoError(t, sessions.Set(&api.ConfigSetRequest{Username: "bob", SessionID: bob, Path: []string{"bgp", "router-id"}, Value: "9.9.9.9"}))
			require.NoError(t, sessions.Commit(&api.ConfigCommitRequest{Username: "bob", SessionID: bob, Origin: sourceaccess.LocalCommitOrigin()}))
			before, err := storage.ReadActiveConfig(store, configPath)
			require.NoError(t, err)
			validated = ""

			result, verifyErr := sessions.Verify(&api.ConfigVerifyRequest{Username: "alice", SessionID: alice, Origin: remote})
			after, err := storage.ReadActiveConfig(store, configPath)
			require.NoError(t, err)
			assert.Equal(t, string(before), string(after), "a verify publishes nothing")
			_, _, staged, err := storage.ReadCandidateConfig(store, configPath)
			require.NoError(t, err)
			assert.False(t, staged, "a verify stages nothing")

			verified := validated
			commitErr := sessions.Commit(&api.ConfigCommitRequest{Username: "alice", SessionID: alice, Origin: remote})
			if test.refused != "" {
				require.ErrorContains(t, commitErr, test.refused)
				require.EqualError(t, verifyErr, commitErr.Error())
				assert.Empty(t, asked, "the daemon is not asked about a change that is refused")
				return
			}
			require.NoError(t, verifyErr)
			require.NoError(t, commitErr)
			assert.True(t, result.Valid)
			assert.Equal(t, verified, asked, "one text for both checks")
			assert.Contains(t, asked, test.value)
			assert.Contains(t, asked, "9.9.9.9", "what bob committed")
		})
	}
}
