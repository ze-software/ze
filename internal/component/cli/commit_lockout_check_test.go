package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- each commit path of the session editor,
// and the maps it gives the API, show a registered check that this commit activates a
// block: the running config is without it and the new config has it.
// PREVENTS: a session that activates a prepared instance and is cut off, because the check
// took the inactive block for one that was active before.
// MUTATION: put ToMap() back in place of config.LockoutMap for previousMap in
// commitSession or in commitSessionCandidate, or for previous in LockoutConfigMaps.
func TestCommitCheckSeesAnActivatedBlock(t *testing.T) {
	errJudged := errors.New("refused by the registered check")
	var previous, candidate map[string]any
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "bgp",
		Roots: []string{"bgp"},
		Judge: func(_ sourceaccess.CommitOrigin, before, after map[string]any) error {
			previous, candidate = before, after
			return errJudged
		},
	}))
	hasPeer := func(root map[string]any) bool {
		bgp, _ := root["bgp"].(map[string]any)
		peers, _ := bgp["peer"].(map[string]any)
		_, present := peers["peer1"]
		return present
	}
	prepared := strings.Replace(testValidBGPConfigSimplePeer, "peer peer1 {", "inactive: peer peer1 {", 1)
	require.NotEqual(t, testValidBGPConfigSimplePeer, prepared)
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true)

	for name, commit := range map[string]func(*Editor) error{
		"commit": func(e *Editor) error {
			_, err := e.CommitSessionWithOrigin(origin)
			return err
		},
		"candidate": func(e *Editor) error {
			_, _, err := e.CommitSessionCandidateWithOrigin(time.Now(), origin)
			return err
		},
		"maps for the API": func(e *Editor) error {
			before, after, err := e.LockoutConfigMaps()
			if err != nil {
				return err
			}
			return sourceaccess.CheckCommitLockout(origin, before, after)
		},
	} {
		t.Run(name, func(t *testing.T) {
			previous, candidate = nil, nil
			f := newLockoutWindowFixture(t, prepared)
			alice := f.model(t, "alice")
			before := f.active(t)
			require.NoError(t, alice.editor.ActivatePath([]string{"bgp", "peer", "peer1"}))

			require.ErrorIs(t, commit(alice.editor), errJudged)
			require.NotNil(t, previous)
			assert.False(t, hasPeer(previous), "the peer was inactive before this commit")
			assert.True(t, hasPeer(candidate), "this commit activates the peer")
			assert.Equal(t, before, f.active(t), "a refused commit writes nothing")
		})
	}
}
