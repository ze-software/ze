// Design: docs/architecture/config/change-file-structural-ops.md -- a commit asks when a deleted entry changed since
// Related: editor_commit_stale.go -- askDeletion
// Related: editor_load.go -- loadDeletes, which records the deletions of a load
// Related: editor_commit_stale_test.go -- TestDeletionComparedWithHistory, the same for a typed deletion

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
)

// TestLoadedDeletionComparedWithHistory replaces a part of the configuration, or
// all of it, by a load that leaves out an entry, a list or a container.
//
// VALIDATES: AC-31 and A-3 for a load: when a colleague committed a change to what
// the load deletes, the commit is refused, names the node and the colleague, and
// lists the change. Forced, it deletes. When only another part was committed since,
// it asks nothing and deletes.
// PREVENTS: a load that deletes a colleague's committed work in silence, and one
// whose every commit asks because its deletions do not say what they were made over.
func TestLoadedDeletionComparedWithHistory(t *testing.T) {
	onlySibling := draftMarkerWant{"sibling": draftRebuildSibling()}
	for _, tc := range []struct {
		name string
		load func(t *testing.T, ed *Editor)
		node string // What the load deletes.
		left draftMarkerWant
	}{
		{"an entry", func(t *testing.T, ed *Editor) {
			t.Helper()
			loaded := parseLoadInput(t, ed, "interface { dummy sibling { description untouched; mtu 1300; } }")
			require.NoError(t, ed.LoadReplace([]string{"interface"}, loaded.GetContainer("interface")))
		}, "interface dummy target", onlySibling},
		{"an entry, the whole configuration loaded", func(t *testing.T, ed *Editor) {
			t.Helper()
			loaded := parseLoadInput(t, ed, savedReplaySeed)
			loaded.GetContainer("interface").RemoveListEntry("dummy", "target")
			require.NoError(t, ed.LoadReplace(nil, loaded))
		}, "interface dummy target", onlySibling},
		{"a list", func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.LoadReplace([]string{"interface"}, config.NewTree()))
		}, "interface dummy", draftMarkerWant{}},
		{"a container", func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.LoadReplace(nil, parseLoadInput(t, ed, validBGPConfig)))
		}, "interface", draftMarkerWant{}},
	} {
		t.Run(tc.name+", changed", func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := savedReplayEditor(t)
				other := creationReviewOther(t, ed)
				draftRebuildSet(t, other, "target", "mtu", "1500")
				savedReplayCommit(t, other)
				tc.load(t, ed)
				require.Equal(t, []string{"delete " + tc.node}, pendingKinds(ed, ed.session.ID))
				draftMarkerSave(t, ed, saves)

				assert.Equal(t, staleHeading+
					"commit refused: "+tc.node+" was changed by alice since you deleted it\n"+
					"    - interface dummy target mtu 1400\n"+
					"    + interface dummy target mtu 1500\n"+
					"    fix: commit now force deletes it anyway, or discard "+tc.node+" keeps it\n",
					questionRefused(t, ed, staged))
				questionForced(t, ed, staged)
				noteRequireCommitted(t, ed, tc.left, "1.2.3.4")
			})
		})
		t.Run(tc.name+", another part committed", func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := savedReplayEditor(t)
				tc.load(t, ed)
				draftMarkerSave(t, ed, saves)
				staleAPICommit(t, ed, "set bgp router-id 9.9.9.9")
				savedDraftCommit(t, ed, staged)
				noteRequireCommitted(t, ed, tc.left, "9.9.9.9")
			})
		})
	}
}

// TestDeletionBesideRespelledSecret deletes a peer whose key a colleague committed
// again after the session opened, the same key or another one, in the live store
// and in a ZeFS blob.
//
// VALIDATES: AC-31 and A-8, in both kinds of store: the text that the deletion was
// made over is found in the history. The same key in another $9$ spelling is no
// change, so the commit asks nothing and deletes the peer. Another key is one: the
// commit is refused, names the peer and the colleague, and masks both keys.
// PREVENTS: a commit that asks about a secret nobody changed, because its encoding
// is drawn anew each time, and one that cannot compare in a blob.
func TestDeletionBesideRespelledSecret(t *testing.T) {
	peer := []string{"bgp", "peer", "peer1"}
	md5 := []string{"bgp", "peer", "peer1", "connection", "md5"}
	const masked = "bgp peer peer1 connection md5 password " + config.SecretDataPlaceholder + "\n"

	// open answers a session over a peer with an encoded key, and that key.
	open := func(t *testing.T, blob bool) (ed *Editor, spelled string) {
		t.Helper()
		spelled, err := secret.Encode(contestedKeyOpened)
		require.NoError(t, err)
		seed := strings.Replace(savedReplaySeed, "\t\tconnection {\n",
			"\t\tconnection {\n\t\t\tmd5 { password \""+spelled+"\"; }\n", 1)
		require.Contains(t, seed, spelled)
		if blob {
			ed, _, _ = newBlobEditor(t, seed)
		} else {
			ed, _, _ = newLoadSessionEditor(t, seed)
		}
		require.True(t, ed.treeValid)
		return ed, spelled
	}
	// commitKey has alice take the key out and commit, and then commit key. A key
	// set over the same one keeps its spelling, so it has to go first.
	commitKey := func(t *testing.T, other *Editor, key string) {
		t.Helper()
		require.NoError(t, other.DeleteValue(md5, "password"))
		savedReplayCommit(t, other)
		require.NoError(t, other.SetValue(md5, "password", key))
		savedReplayCommit(t, other)
	}
	// deletePeer deletes the peer in the view the session opened, and checks that
	// the commit has two texts to compare.
	deletePeer := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.DeleteByPath(peer))
		require.NotEqual(t, changeBaseCommitted(t, ed), changeBaseMark(t, ed, "delete-entry bgp peer peer1"))
	}
	requireDeleted := func(t *testing.T, ed *Editor) {
		t.Helper()
		assert.Nil(t, walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, peer))
		noteRequireCommitted(t, ed, noteUnswapped(), "1.2.3.4")
	}

	for name, blob := range map[string]bool{"live store": false, "blob": true} {
		t.Run(name+", the same key", func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed, spelled := open(t, blob)
				other := creationReviewOther(t, ed)
				commitKey(t, other, contestedKeyOpened)
				// An encoding can be drawn twice, and then nothing would be respelled.
				for strings.Contains(noteStored(t, ed.store, ed.originalPath), spelled) {
					commitKey(t, other, contestedKeyOpened)
				}
				require.Contains(t, noteStored(t, ed.store, ed.originalPath), "md5 password $9$")
				held, _ := walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, md5).Get("password")
				require.Equal(t, contestedKeyOpened, held)

				deletePeer(t, ed)
				savedDraftCommit(t, ed, staged)
				requireDeleted(t, ed)
			})
		})
		t.Run(name+", another key", func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed, _ := open(t, blob)
				commitKey(t, creationReviewOther(t, ed), contestedKeyTheirs)
				deletePeer(t, ed)
				assert.Equal(t, staleHeading+
					"commit refused: bgp peer peer1 was changed by alice since you deleted it\n"+
					"    - "+masked+"    + "+masked+
					"    fix: commit now force deletes it anyway, or discard bgp peer peer1 keeps it\n",
					questionRefused(t, ed, staged))
				questionForced(t, ed, staged)
				requireDeleted(t, ed)
			})
		})
	}
}
