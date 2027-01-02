// Design: docs/architecture/config/yang-config-design.md -- API session in-memory delta tracking unit tests
// Related: editor_delta.go -- StageDeltaCandidate, CommitDelta, deltaStaleConflicts
// Related: editor_delta_record.go -- in-memory mutation recorders

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func openDeltaEditor(t *testing.T, store storage.Storage, configPath string) *Editor {
	t.Helper()
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	ed.EnableDeltaTracking()
	return ed
}

func readActiveTree(t *testing.T, store storage.Storage, configPath string) (*config.Tree, string) {
	t.Helper()
	data, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	text := string(data)
	tree, err := config.ParseTreeWithYANG(text, nil)
	require.NoError(t, err)
	return tree, text
}

func assertNoChangeFiles(t *testing.T, store storage.Storage, configPath string) {
	t.Helper()
	files, err := store.List(filepath.Dir(configPath))
	require.NoError(t, err)
	prefix := changePrefix(configPath)
	for _, f := range files {
		assert.False(t, strings.HasPrefix(filepath.Base(f), prefix),
			"in-memory delta tracking must never create change file %q", f)
	}
}

// TestEditorDeltaDisjointAutoMerge proves AC-1: two API editors opened from the
// same revision R1 edit disjoint paths and commit sequentially; R3 retains both
// changes in stored (StageDeltaCandidate + CommitDelta) and storeless modes,
// without writing any per-user .change.<user> file.
//
// VALIDATES: AC-1 -- disjoint concurrent delta commits auto-merge onto the
// latest committed configuration.
// PREVENTS: whole-snapshot commits overwriting unrelated concurrent changes.
func TestEditorDeltaDisjointAutoMerge(t *testing.T) {
	t.Run("stored StageDeltaCandidate and PromoteCandidate", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.0.0.2"))
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer1"}, "description", "transit-from-b"))

		origin := sourceaccess.LocalCommitOrigin()
		contentA, _, _, err := edA.StageDeltaCandidate(time.Now(), origin, nil)
		require.NoError(t, err)
		require.NoError(t, storage.PromoteCandidate(store, configPath))
		require.NoError(t, edA.MarkCommittedContent(contentA))

		var validatedPrev, validatedCand string
		validate := func(prev, cand string) error {
			validatedPrev = prev
			validatedCand = cand
			return nil
		}
		contentB, _, _, err := edB.StageDeltaCandidate(time.Now().Add(time.Millisecond), origin, validate)
		require.NoError(t, err)
		require.NoError(t, storage.PromoteCandidate(store, configPath))
		require.NoError(t, edB.MarkCommittedContent(contentB))

		assert.Contains(t, validatedPrev, "10.0.0.2", "validate must receive latest committed R2 as previous")
		assert.Contains(t, validatedCand, "10.0.0.2", "validate must receive merged candidate R3 containing A's edit")
		assert.Contains(t, validatedCand, "transit-from-b", "validate must receive merged candidate R3 containing B's edit")

		tree, _ := readActiveTree(t, store, configPath)
		rid, ok := tree.GetContainer("bgp").Get("router-id")
		require.True(t, ok)
		assert.Equal(t, "10.0.0.2", rid)
		desc, ok := tree.GetContainer("bgp").GetList("peer")["peer1"].Get("description")
		require.True(t, ok)
		assert.Equal(t, "transit-from-b", desc)
		assertNoChangeFiles(t, store, configPath)
	})

	t.Run("stored CommitDelta", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.1.0.2"))
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer1"}, "description", "peering-b"))

		origin := sourceaccess.LocalCommitOrigin()
		_, err := edA.CommitDelta(origin, nil)
		require.NoError(t, err)
		_, err = edB.CommitDelta(origin, nil)
		require.NoError(t, err)

		tree, _ := readActiveTree(t, store, configPath)
		rid, _ := tree.GetContainer("bgp").Get("router-id")
		desc, _ := tree.GetContainer("bgp").GetList("peer")["peer1"].Get("description")
		assert.Equal(t, "10.1.0.2", rid)
		assert.Equal(t, "peering-b", desc)
		assertNoChangeFiles(t, store, configPath)
	})

	t.Run("storeless loose-file CommitDelta", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		edA, err := NewLooseFileEditor(nil, configPath)
		require.NoError(t, err)
		t.Cleanup(func() { _ = edA.Close() })
		edA.EnableDeltaTracking()

		edB, err := NewLooseFileEditor(nil, configPath)
		require.NoError(t, err)
		t.Cleanup(func() { _ = edB.Close() })
		edB.EnableDeltaTracking()

		require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.2.0.2"))
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer1"}, "description", "loose-b"))

		origin := sourceaccess.LocalCommitOrigin()
		_, err = edA.CommitDelta(origin, nil)
		require.NoError(t, err)
		_, err = edB.CommitDelta(origin, nil)
		require.NoError(t, err)

		raw, err := os.ReadFile(configPath)
		require.NoError(t, err)
		tree, err := config.ParseTreeWithYANG(string(raw), nil)
		require.NoError(t, err)
		rid, _ := tree.GetContainer("bgp").Get("router-id")
		desc, _ := tree.GetContainer("bgp").GetList("peer")["peer1"].Get("description")
		assert.Equal(t, "10.2.0.2", rid)
		assert.Equal(t, "loose-b", desc)
	})
}

// TestEditorDeltaStaleLeafConflict proves AC-2 and AC-14: overlapping leaf
// edits return *contract.ConflictError with Type ConflictStale and exact
// PreviousValue/OtherValue/MyValue, leave the committed store untouched, keep
// the session delta intact, and still refuse when origin.Force is true.
//
// VALIDATES: AC-2, AC-14 -- stale leaf conflict detection and non-bypassability
// under origin.Force.
// PREVENTS: last-writer-wins silent overwrites and force-flag conflict bypass.
func TestEditorDeltaStaleLeafConflict(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	edA := openDeltaEditor(t, store, configPath)
	edB := openDeltaEditor(t, store, configPath)

	require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.0.0.2"))
	require.NoError(t, edB.SetValue([]string{"bgp"}, "router-id", "10.0.0.3"))

	origin := sourceaccess.LocalCommitOrigin()
	_, err := edA.CommitDelta(origin, nil)
	require.NoError(t, err)

	// StageDeltaCandidate refuses with ConflictStale even when origin.Force is true.
	forcedOrigin := origin.WithForce(true)
	_, _, _, stageErr := edB.StageDeltaCandidate(time.Now(), forcedOrigin, nil)
	require.Error(t, stageErr)
	ce, ok := errors.AsType[*contract.ConflictError](stageErr)
	require.True(t, ok, "expected *contract.ConflictError, got %T: %v", stageErr, stageErr)
	require.Len(t, ce.Conflicts, 1)
	assert.Equal(t, "bgp router-id", ce.Conflicts[0].Path)
	assert.Equal(t, contract.ConflictStale, ce.Conflicts[0].Type)
	assert.Equal(t, "1.2.3.4", ce.Conflicts[0].PreviousValue)
	assert.Equal(t, "10.0.0.2", ce.Conflicts[0].OtherValue)
	assert.Equal(t, "10.0.0.3", ce.Conflicts[0].MyValue)

	// No candidate was staged on refusal.
	cand, _, found, err := storage.ReadCandidateConfig(store, configPath)
	require.NoError(t, err)
	assert.False(t, found, "refused StageDeltaCandidate must not stage a candidate")
	assert.Empty(t, cand, "refused StageDeltaCandidate must not stage a candidate")

	// Session delta remains intact; CommitDelta also refuses (including with Force).
	_, commitErr := edB.CommitDelta(forcedOrigin, nil)
	require.Error(t, commitErr)
	ce2, ok := errors.AsType[*contract.ConflictError](commitErr)
	require.True(t, ok, "expected *contract.ConflictError on retry, got %T: %v", commitErr, commitErr)
	require.Len(t, ce2.Conflicts, 1)
	assert.Equal(t, "10.0.0.3", ce2.Conflicts[0].MyValue)

	// Committed store stays R2.
	tree, _ := readActiveTree(t, store, configPath)
	rid, _ := tree.GetContainer("bgp").Get("router-id")
	assert.Equal(t, "10.0.0.2", rid)
}

// TestEditorDeltaLockoutOnMergedCandidate proves AC-13: Session A commits a
// valid change to policy address-group ops (P1), and Session B commits a
// disjoint change to environment ssh allow-from (P2) that was safe against R1
// but locks out Session B's remote CommitOrigin in the merged R3. Both
// StageDeltaCandidate and CommitDelta must refuse before staging or writing.
//
// VALIDATES: AC-13 -- management commit lockout guard evaluates the merged
// candidate against the latest committed configuration inside the lock.
// PREVENTS: a disjoint auto-merge locking out a remote operator when each edit
// looked safe against its own opening snapshot.
func TestEditorDeltaLockoutOnMergedCandidate(t *testing.T) {
	seed := `policy {
	address-group ops {
		cidr [ 198.51.100.0/24 ];
	}
}
` + testValidBGPConfigSimplePeer

	configPath := writeTestConfig(t, seed)
	store := newTestTreeStore(t, configPath)

	edA := openDeltaEditor(t, store, configPath)
	edB := openDeltaEditor(t, store, configPath)

	// Session A changes @ops to exclude 198.51.100.7 and commits (R2).
	// Safe because environment ssh allow-from does not reference @ops in R1/R2.
	require.NoError(t, edA.DeleteByPath([]string{"policy", "address-group", "ops", "cidr", "198.51.100.0/24"}))
	require.NoError(t, edA.SetValue([]string{"policy", "address-group", "ops"}, "cidr", "192.0.2.0/24"))
	_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)
	_, committedR2 := readActiveTree(t, store, configPath)

	// Session B (opened from R1 where @ops still allowed 198.51.100.0/24)
	// sets environment ssh allow-from @ops: safe against R1, lockout in merged R3!
	require.NoError(t, edB.SetValue([]string{"environment", "ssh"}, "allow-from", "@ops"))
	remoteOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true)

	_, _, _, stageErr := edB.StageDeltaCandidate(time.Now(), remoteOrigin, nil)
	require.Error(t, stageErr)
	assert.Contains(t, stageErr.Error(), "198.51.100.7")
	assert.Contains(t, stageErr.Error(), "ssh")
	cand, _, found, err := storage.ReadCandidateConfig(store, configPath)
	require.NoError(t, err)
	assert.False(t, found, "refused lockout must not stage any candidate")
	assert.Empty(t, cand, "refused lockout must not stage any candidate")

	_, commitErr := edB.CommitDelta(remoteOrigin, nil)
	require.Error(t, commitErr)
	assert.Contains(t, commitErr.Error(), "198.51.100.7")
	assert.Contains(t, commitErr.Error(), "ssh")

	_, activeAfter := readActiveTree(t, store, configPath)
	assert.Equal(t, committedR2, activeAfter, "refused lockout must leave R2 intact")
}

// TestEditorDeltaStructuralConflicts proves AC-5: deleting a container or list
// entry vs editing a child leaf inside it (both directions), and two sessions
// creating the same new list entry with differing values all return
// *contract.ConflictError, while disjoint new list entries auto-merge cleanly.
//
// VALIDATES: AC-5 -- structural ancestor/descendant and concurrent-creation
// stale conflict detection.
// PREVENTS: resurrecting deleted list entries or dropping edits inside a
// deleted section.
func TestEditorDeltaStructuralConflicts(t *testing.T) {
	t.Run("parent deleted while child leaf added or edited", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		// A deletes peer1 and commits.
		require.NoError(t, edA.DeleteByPath([]string{"bgp", "peer", "peer1"}))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		// B adds a brand-new leaf (Previous == "") inside deleted peer1.
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer1"}, "description", "resurrect"))
		_, commitErr := edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.Error(t, commitErr)
		ce, ok := errors.AsType[*contract.ConflictError](commitErr)
		require.True(t, ok, "expected *contract.ConflictError, got %T: %v", commitErr, commitErr)
		require.NotEmpty(t, ce.Conflicts)
		assert.Equal(t, contract.ConflictStale, ce.Conflicts[0].Type)
		assert.Contains(t, ce.Conflicts[0].Path, "peer1")

		tree, _ := readActiveTree(t, store, configPath)
		assert.Nil(t, tree.GetContainer("bgp").GetList("peer")["peer1"], "deleted peer1 must not be resurrected")
	})

	t.Run("child leaf edited while parent deleted", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		// A edits a leaf inside peer1 and commits.
		require.NoError(t, edA.SetValue([]string{"bgp", "peer", "peer1"}, "description", "kept-by-a"))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		// B deletes peer1.
		require.NoError(t, edB.DeleteByPath([]string{"bgp", "peer", "peer1"}))
		_, commitErr := edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.Error(t, commitErr)
		ce, ok := errors.AsType[*contract.ConflictError](commitErr)
		require.True(t, ok, "expected *contract.ConflictError, got %T: %v", commitErr, commitErr)
		require.NotEmpty(t, ce.Conflicts)
		assert.Equal(t, contract.ConflictStale, ce.Conflicts[0].Type)
		assert.Equal(t, "bgp peer peer1", ce.Conflicts[0].Path)

		tree, _ := readActiveTree(t, store, configPath)
		peer1 := tree.GetContainer("bgp").GetList("peer")["peer1"]
		require.NotNil(t, peer1)
		desc, _ := peer1.Get("description")
		assert.Equal(t, "kept-by-a", desc)
	})

	t.Run("two sessions create same new list entry with differing values", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		// A creates peer2 with remote-as 65002; B creates peer2 with description only.
		require.NoError(t, edA.SetValue([]string{"bgp", "peer", "peer2", "session", "asn"}, "remote", "65002"))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer2"}, "description", "from-b"))
		_, commitErr := edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.Error(t, commitErr)
		ce, ok := errors.AsType[*contract.ConflictError](commitErr)
		require.True(t, ok, "expected *contract.ConflictError, got %T: %v", commitErr, commitErr)
		require.NotEmpty(t, ce.Conflicts)
		assert.Equal(t, contract.ConflictStale, ce.Conflicts[0].Type)
		assert.Equal(t, "bgp peer peer2", ce.Conflicts[0].Path)

		tree, _ := readActiveTree(t, store, configPath)
		peer2 := tree.GetContainer("bgp").GetList("peer")["peer2"]
		require.NotNil(t, peer2)
		_, hasDesc := peer2.Get("description")
		assert.False(t, hasDesc, "conflicting peer2 creation must preserve A's entry untouched")
	})

	t.Run("two sessions create disjoint new list entries auto-merge", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		require.NoError(t, edA.SetValue([]string{"bgp", "peer", "peer2"}, "description", "entry-2"))
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer3"}, "description", "entry-3"))

		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)
		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		tree, _ := readActiveTree(t, store, configPath)
		peers := tree.GetContainer("bgp").GetList("peer")
		require.NotNil(t, peers["peer2"])
		require.NotNil(t, peers["peer3"])
		d2, _ := peers["peer2"].Get("description")
		d3, _ := peers["peer3"].Get("description")
		assert.Equal(t, "entry-2", d2)
		assert.Equal(t, "entry-3", d3)
	})
}

// TestEditorDeltaSecretMasking proves AC-7: conflicting ze:sensitive and
// ze:bcrypt leaves mask PreviousValue, OtherValue, and MyValue via
// config.DisplayValueAtPath with zero raw secret or hash leaked, and
// resubmitting the masked placeholder is rejected.
//
// VALIDATES: AC-7 -- fail-closed secret redaction in delta conflicts and
// masked placeholder refusal at commit.
// PREVENTS: plaintext credentials, $9$ secrets, or bcrypt hashes leaking in
// conflict payloads or placeholder strings overwriting live secrets.
func TestEditorDeltaSecretMasking(t *testing.T) {
	t.Run("ze:sensitive md5 password conflict masks all values", func(t *testing.T) {
		const (
			origSecret = "md5-initial-91a8b2"
			secretA    = "md5-from-session-a-77c1"
			secretB    = "md5-from-session-b-88d2"
		)
		seed := strings.Replace(validBGPConfig,
			"\t\tconnection {\n",
			"\t\tconnection {\n\t\t\tmd5 { password "+origSecret+"; }\n", 1)
		require.Contains(t, seed, origSecret)

		configPath := writeTestConfig(t, seed)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		md5Path := []string{"bgp", "peer", "peer1", "connection", "md5"}
		require.NoError(t, edA.SetValue(md5Path, "password", secretA))
		require.NoError(t, edB.SetValue(md5Path, "password", secretB))

		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.Error(t, err)
		ce, ok := errors.AsType[*contract.ConflictError](err)
		require.True(t, ok, "expected *contract.ConflictError, got %T: %v", err, err)
		require.Len(t, ce.Conflicts, 1)
		c := ce.Conflicts[0]
		assert.Equal(t, config.SecretDataPlaceholder, c.PreviousValue)
		assert.Equal(t, config.SecretDataPlaceholder, c.OtherValue)
		assert.Equal(t, config.SecretDataPlaceholder, c.MyValue)
		for _, forbidden := range []string{origSecret, secretA, secretB, "$9$"} {
			assert.NotContains(t, c.PreviousValue, forbidden)
			assert.NotContains(t, c.OtherValue, forbidden)
			assert.NotContains(t, c.MyValue, forbidden)
			assert.NotContains(t, err.Error(), forbidden)
		}
	})

	t.Run("ze:bcrypt plaintext-password conflict masks values and hashes", func(t *testing.T) {
		const (
			passInit = "InitialStrong!2026a"
			passA    = "SessionAStrong!2026b"
			passB    = "SessionBStrong!2026c"
		)
		seed := validBGPConfig + `
system {
	authentication {
		user alice {
			plaintext-password "` + passInit + `"
		}
	}
}
`
		configPath := writeTestConfig(t, seed)
		store := newTestTreeStore(t, configPath)

		// First commit hashes passInit into canonical bcrypt password.
		bootstrap := openDeltaEditor(t, store, configPath)
		_, err := bootstrap.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		userPath := []string{"system", "authentication", "user", "alice"}
		require.NoError(t, edA.SetValue(userPath, "plaintext-password", passA))
		require.NoError(t, edB.SetValue(userPath, "plaintext-password", passB))

		_, err = edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.Error(t, err)
		ce, ok := errors.AsType[*contract.ConflictError](err)
		require.True(t, ok, "expected *contract.ConflictError, got %T: %v", err, err)
		require.Len(t, ce.Conflicts, 1)
		c := ce.Conflicts[0]
		assert.Equal(t, "system authentication user alice password", c.Path)
		assert.Equal(t, config.SecretDataPlaceholder, c.PreviousValue)
		assert.Equal(t, config.SecretDataPlaceholder, c.OtherValue)
		assert.Equal(t, config.SecretDataPlaceholder, c.MyValue)
		for _, forbidden := range []string{passInit, passA, passB, "$2a$", "$2b$"} {
			assert.NotContains(t, c.PreviousValue, forbidden)
			assert.NotContains(t, c.OtherValue, forbidden)
			assert.NotContains(t, c.MyValue, forbidden)
			assert.NotContains(t, err.Error(), forbidden)
		}
	})

	t.Run("resubmitting masked placeholder is rejected", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		ed := openDeltaEditor(t, store, configPath)
		md5Path := []string{"bgp", "peer", "peer1", "connection", "md5"}
		require.NoError(t, ed.SetValue(md5Path, "password", config.SecretDataPlaceholder))

		_, err := ed.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), config.SecretDataPlaceholder)
	})
}

// TestEditorDeltaRepeatedMutationsAndLeafLists proves AC-10: repeated sets on
// one leaf preserve opening Previous, set-then-delete distinguishes existing
// vs newly added leaves, deleting and recreating a list entry in one session
// replays cleanly, leaf-list member edits auto-merge, and no-op sessions commit
// cleanly without overwriting concurrent commits.
//
// VALIDATES: AC-10 -- multi-step in-session delta fidelity and no-op safety.
// PREVENTS: lost opening Previous values, phantom conflicts on reverted/no-op
// edits, and broken leaf-list merges.
func TestEditorDeltaRepeatedMutationsAndLeafLists(t *testing.T) {
	t.Run("repeated sets preserve true opening Previous", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.0.0.9"))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		// B edits router-id three times; opening Previous must stay 1.2.3.4.
		require.NoError(t, edB.SetValue([]string{"bgp"}, "router-id", "10.0.0.2"))
		require.NoError(t, edB.SetValue([]string{"bgp"}, "router-id", "10.0.0.3"))
		require.NoError(t, edB.SetValue([]string{"bgp"}, "router-id", "10.0.0.4"))

		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.Error(t, err)
		ce, ok := errors.AsType[*contract.ConflictError](err)
		require.True(t, ok)
		require.Len(t, ce.Conflicts, 1)
		assert.Equal(t, "1.2.3.4", ce.Conflicts[0].PreviousValue)
		assert.Equal(t, "10.0.0.9", ce.Conflicts[0].OtherValue)
		assert.Equal(t, "10.0.0.4", ce.Conflicts[0].MyValue)
	})

	t.Run("set-then-delete on existing vs newly added leaf", func(t *testing.T) {
		seed := strings.Replace(validBGPConfig,
			"\tpeer peer1 {\n",
			"\tpeer peer1 {\n\t\tdescription \"opening-desc\"\n", 1)
		configPath := writeTestConfig(t, seed)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		// A edits disjoint router-id and commits.
		require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.10.10.10"))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		// B sets then deletes existing leaf description -> deletes it on R2.
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer1"}, "description", "temp-desc"))
		require.NoError(t, edB.DeleteByPath([]string{"bgp", "peer", "peer1", "description"}))

		// B also adds then deletes a brand-new peer2 -> net no-op.
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer2"}, "description", "ephemeral"))
		require.NoError(t, edB.DeleteByPath([]string{"bgp", "peer", "peer2", "description"}))
		require.NoError(t, edB.DeleteByPath([]string{"bgp", "peer", "peer2"}))

		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		tree, _ := readActiveTree(t, store, configPath)
		rid, _ := tree.GetContainer("bgp").Get("router-id")
		assert.Equal(t, "10.10.10.10", rid)
		_, hasDesc := tree.GetContainer("bgp").GetList("peer")["peer1"].Get("description")
		assert.False(t, hasDesc, "existing leaf set-then-deleted must be deleted on merge")
		assert.Nil(t, tree.GetContainer("bgp").GetList("peer")["peer2"])
	})

	t.Run("delete and recreate list entry in same session replays cleanly", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.20.0.1"))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		require.NoError(t, edB.DeleteByPath([]string{"bgp", "peer", "peer1"}))
		require.NoError(t, edB.SetValue([]string{"bgp", "peer", "peer1"}, "description", "rebuilt"))

		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		tree, _ := readActiveTree(t, store, configPath)
		rid, _ := tree.GetContainer("bgp").Get("router-id")
		assert.Equal(t, "10.20.0.1", rid)
		peer1 := tree.GetContainer("bgp").GetList("peer")["peer1"]
		require.NotNil(t, peer1)
		desc, _ := peer1.Get("description")
		assert.Equal(t, "rebuilt", desc)
		assert.Nil(t, peer1.GetContainer("timer"), "deleted peer1 old subtrees must stay deleted")
	})

	t.Run("leaf-list member add and delete auto-merge", func(t *testing.T) {
		seed := `policy {
	address-group nets {
		cidr [ 198.51.100.0/24 192.0.2.0/24 ];
	}
}
` + validBGPConfig
		configPath := writeTestConfig(t, seed)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		cidrPath := []string{"policy", "address-group", "nets"}
		require.NoError(t, edA.SetValue(cidrPath, "cidr", "203.0.113.0/24"))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		require.NoError(t, edB.DeleteByPath([]string{"policy", "address-group", "nets", "cidr", "192.0.2.0/24"}))
		require.NoError(t, edB.SetValue(cidrPath, "cidr", "10.0.0.0/8"))
		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		tree, _ := readActiveTree(t, store, configPath)
		cidrs := tree.GetContainer("policy").GetList("address-group")["nets"].GetMultiValues("cidr")
		assert.ElementsMatch(t, []string{"198.51.100.0/24", "203.0.113.0/24", "10.0.0.0/8"}, cidrs)
	})

	t.Run("no-op session preserves concurrent commits and Discard resets delta", func(t *testing.T) {
		configPath := writeTestConfig(t, validBGPConfig)
		store := newTestTreeStore(t, configPath)

		edA := openDeltaEditor(t, store, configPath)
		edB := openDeltaEditor(t, store, configPath)

		// A updates router-id and commits.
		require.NoError(t, edA.SetValue([]string{"bgp"}, "router-id", "10.30.0.1"))
		_, err := edA.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		// B edits router-id, then discards (clearing delta), then commits as no-op.
		require.NoError(t, edB.SetValue([]string{"bgp"}, "router-id", "10.30.0.99"))
		require.NoError(t, edB.Discard())

		_, err = edB.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)

		tree, _ := readActiveTree(t, store, configPath)
		rid, _ := tree.GetContainer("bgp").Get("router-id")
		assert.Equal(t, "10.30.0.1", rid, "no-op delta commit must never overwrite concurrent commit")
	})
}

// TestCLISessionDetectsStaleConflictAfterAPIDeltaCommit proves AC-6:
// (a) an API delta commit succeeds even while an interactive SSH .change.<user>
// draft holds uncommitted edits on the same leaf (STALE-only for automation);
// (b) when the interactive SSH session later calls CommitSessionCandidate, it
// detects the ConflictStale conflict against the API commit.
//
// VALIDATES: AC-6 -- mixed interactive SSH/Web + API concurrency semantics.
// PREVENTS: abandoned SSH drafts blocking API automation, or interactive UI
// sessions silently overwriting API commits without showing a stale conflict.
func TestCLISessionDetectsStaleConflictAfterAPIDeltaCommit(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	// Interactive SSH session edits bgp router-id (uncommitted in .change.alice).
	sshEd, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sshEd.Close() })
	sshEd.SetSession(NewEditSession("alice", "198.51.100.10"))
	require.NoError(t, sshEd.SetValue([]string{"bgp"}, "router-id", "10.99.0.1"))

	// API delta editor opens from R1, edits the SAME bgp router-id, and commits.
	// Uncommitted SSH drafts must NEVER block automation commits.
	apiEd := openDeltaEditor(t, store, configPath)
	require.NoError(t, apiEd.SetValue([]string{"bgp"}, "router-id", "10.88.0.1"))

	content, _, _, err := apiEd.StageDeltaCandidate(time.Now(), sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)
	require.NoError(t, storage.PromoteCandidate(store, configPath))
	require.NoError(t, apiEd.MarkCommittedContent(content))

	// Interactive SSH session now attempts CommitSessionCandidate and detects
	// the stale conflict against the API commit.
	res, _, err := sshEd.CommitSessionCandidate(time.Now().Add(time.Millisecond))
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Len(t, res.Conflicts, 1)
	assert.Equal(t, contract.ConflictStale, res.Conflicts[0].Type)
	assert.Equal(t, "bgp router-id", res.Conflicts[0].Path)
	assert.Equal(t, "1.2.3.4", res.Conflicts[0].PreviousValue)
	assert.Equal(t, "10.88.0.1", res.Conflicts[0].OtherValue)
	assert.Equal(t, "10.99.0.1", res.Conflicts[0].MyValue)

	// Active config remains the API commit until the interactive operator decides.
	tree, _ := readActiveTree(t, store, configPath)
	rid, _ := tree.GetContainer("bgp").Get("router-id")
	assert.Equal(t, "10.88.0.1", rid)
}
