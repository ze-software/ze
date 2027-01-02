package sourceaccess

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errCheckRefused = errors.New("refused by the registered check")

// recordingCheck is a check that refuses every commit and records what it was given.
type recordingCheck struct {
	calls     int
	origin    CommitOrigin
	previous  map[string]any
	candidate map[string]any
}

func (r *recordingCheck) register(t *testing.T) {
	t.Helper()
	t.Cleanup(ReplaceCommitChecksForTest(CommitCheck{
		Name:  "recording",
		Roots: []string{"network"},
		Judge: func(origin CommitOrigin, previous, candidate map[string]any) error {
			r.calls++
			r.origin, r.previous, r.candidate = origin, previous, candidate
			return errCheckRefused
		},
	}))
}

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a registered check judges a commit that
// the source lists permit, with the whole origin and both configs, on a known surface, on
// an unknown one, and with no address.
// PREVENTS: a check that is registered and never asked, and one that is skipped for a
// session whose address is missing.
// MUTATION: return nil instead of runCommitChecks at the end of CheckCommitLockout.
func TestRegisteredCheckJudgesAPermittedCommit(t *testing.T) {
	previous := map[string]any{"network": map[string]any{}}
	candidate := map[string]any{"network": map[string]any{"instance": map[string]any{}}}
	for _, tc := range []struct {
		name   string
		origin CommitOrigin
	}{
		{"known surface", RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:50000", false, true)},
		{"known surface with no address", RemoteCommitOrigin(SurfaceREST, "", "", false, false)},
		{"unknown surface", RemoteCommitOrigin(SurfaceUnspecified, "", "", false, false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var check recordingCheck
			check.register(t)
			require.ErrorIs(t, CheckCommitLockout(tc.origin, previous, candidate), errCheckRefused)
			assert.Equal(t, 1, check.calls)
			assert.Equal(t, tc.origin, check.origin)
			assert.Equal(t, previous, check.previous)
			assert.Equal(t, candidate, check.candidate)
		})
	}
}

// VALIDATES: AC-21 -- a refusal of the source lists stands as it was, and no registered
// check runs after it. The same source lists judge a link-local session without its zone.
// PREVENTS: a check that hides the refusal of a source list, or that asks the kernel about
// a commit that is refused already.
// MUTATION: in CheckCommitLockout, call runCommitChecks before checkSourceLists. For the
// zone, drop WithZone("") in checkKnownRemoteSurface.
func TestSourceListRefusalComesBeforeTheChecks(t *testing.T) {
	candidate := map[string]any{
		"environment": map[string]any{"ssh": map[string]any{"allow-from": []any{"192.0.2.1"}}},
	}
	var check recordingCheck
	check.register(t)

	err := CheckCommitLockout(RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:50000", false, true), nil, candidate)
	require.Error(t, err)
	require.NotErrorIs(t, err, errCheckRefused)
	assert.Contains(t, err.Error(), "this commit would refuse your own address 198.51.100.7 on ssh")

	err = CheckCommitLockout(RemoteCommitOrigin(SurfaceSSH, "alice", "[fe80::7%eth0]:50000", false, true), nil, candidate)
	require.Error(t, err)
	require.NotErrorIs(t, err, errCheckRefused)
	assert.Contains(t, err.Error(), "this commit would refuse your own address fe80::7 on ssh")
	assert.Zero(t, check.calls)

	candidate["environment"] = map[string]any{"ssh": map[string]any{"allow-from": []any{"fe80::7"}}}
	err = CheckCommitLockout(RemoteCommitOrigin(SurfaceSSH, "alice", "[fe80::7%eth0]:50000", false, true), nil, candidate)
	require.ErrorIs(t, err, errCheckRefused, "the source list permits the address, whatever its zone")
}

// VALIDATES: AC-21 -- a confirmed commit and a local console are not judged.
// PREVENTS: a check that refuses the one way the refusal names to go on.
// MUTATION: remove either early return of CheckCommitLockout.
func TestConfirmedAndLocalCommitsAreNotJudged(t *testing.T) {
	var check recordingCheck
	check.register(t)
	remote := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:50000", false, true)

	require.NoError(t, CheckCommitLockout(remote.WithConfirmed(true), nil, map[string]any{}))
	require.NoError(t, CheckCommitLockout(LocalCommitOrigin(), nil, map[string]any{}))
	assert.Zero(t, check.calls)
	require.ErrorIs(t, CheckCommitLockout(remote, nil, map[string]any{}), errCheckRefused)
}

// VALIDATES: AC-21 -- an incomplete check and a name used twice are refused, and the roots
// of every check are answered once, sorted.
// PREVENTS: a registration that panics at the first commit, and one that takes the place
// of another.
// MUTATION: remove any one of the refusals of RegisterCommitCheck, or slices.Compact in
// CommitCheckRoots.
func TestRegisterCommitCheck(t *testing.T) {
	t.Cleanup(ReplaceCommitChecksForTest())
	permit := func(CommitOrigin, map[string]any, map[string]any) error { return nil }

	for name, check := range map[string]CommitCheck{
		"no name":        {Roots: []string{"network"}, Judge: permit},
		"no Judge":       {Name: "a", Roots: []string{"network"}},
		"no block":       {Name: "a", Judge: permit},
		"empty block":    {Name: "a", Roots: []string{""}, Judge: permit},
		"nothing at all": {},
	} {
		require.ErrorIs(t, RegisterCommitCheck(check), ErrInvalidCommitCheck, name)
	}
	assert.Empty(t, CommitCheckRoots())

	require.NoError(t, RegisterCommitCheck(CommitCheck{Name: "b", Roots: []string{"network", "interface"}, Judge: permit}))
	require.NoError(t, RegisterCommitCheck(CommitCheck{Name: "a", Roots: []string{"network"}, Judge: permit}))
	require.ErrorIs(t, RegisterCommitCheck(CommitCheck{Name: "b", Roots: []string{"x"}, Judge: permit}), ErrInvalidCommitCheck)
	assert.Equal(t, []string{"interface", "network"}, CommitCheckRoots())
}
