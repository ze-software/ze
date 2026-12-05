// Design: docs/architecture/config/syntax.md — entries written under one key
// Related: editor_commands.go -- ensureListEntry, RenameListEntry, CopyListEntry
// Related: editor_draft.go -- writeThroughCreate, writeThroughRename, writeThroughCopy

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
)

// testTreeStoreHandle is the store an editor of openTwinPeers reads and the
// config path in it, so a test opens the committed config again.
type testTreeStoreHandle struct {
	store storage.Storage
	path  string
}

// openTwinPeers opens twinPeerConfig in an editor, in a session when session
// is set, and answers the editor and its store's config path.
func openTwinPeers(t *testing.T, session bool) (*Editor, *testTreeStoreHandle) {
	t.Helper()
	configPath := writeTestConfig(t, twinPeerConfig)
	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	if session {
		ed.SetSession(NewEditSession("thomas", "ssh"))
	}
	require.Equal(t, "edge", ed.tree.GetContainer("bgp").ListEntryKey("peer", "edge#1"),
		"the active peer is stored under a generated key")
	return ed, &testTreeStoreHandle{store: store, path: configPath}
}

// committedPeers commits ed's session or saves its tree, reads the config
// back, and answers, for each bgp peer in entry order, its written key,
// whether it is deactivated, its remote ASN and its remote address.
func committedPeers(t *testing.T, ed *Editor, handle *testTreeStoreHandle, session bool) [][4]string {
	t.Helper()
	if session {
		result, err := ed.CommitSession()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
	} else {
		_, err := ed.Save()
		require.NoError(t, err)
	}
	committed, err := NewEditorWithStorage(handle.store, handle.path)
	require.NoError(t, err)
	t.Cleanup(func() { committed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	bgp := committed.tree.GetContainer("bgp")
	var peers [][4]string
	for _, entry := range bgp.GetListOrdered("peer") {
		at := []string{"bgp", "peer", entry.Key}
		valueAt := func(leaf ...string) string {
			return getValueAtPath(committed.tree, committed.schema, append(append([]string{}, at...), leaf...))
		}
		state := "active"
		if entry.Value.IsInactive() {
			state = "inactive"
		}
		peers = append(peers, [4]string{
			bgp.ListEntryKey("peer", entry.Key), state,
			valueAt("session", "asn", "remote"), valueAt("connection", "remote", "ip"),
		})
	}
	return peers
}

// TestCreateOfARepeatOnATypedKey creates, with and without a session, the
// entry a path names by the generated key of a repeat, on a list whose key
// pattern refuses that spelling.
//
// VALIDATES: ensureListEntry, the creator a typed `set` path ending at an
// entry calls (createListEntry), and CreateEntry take the create as the create
// of an entry that exists: no entry is added, and both peers keep their
// activation and values.
// PREVENTS: the create refused because the peer name's pattern refuses the
// generated key, while every other path reaches the repeat.
func TestCreateOfARepeatOnATypedKey(t *testing.T) {
	for _, session := range []bool{false, true} {
		t.Run(map[bool]string{false: "editor", true: "session"}[session], func(t *testing.T) {
			ed, _ := openTwinPeers(t, session)
			require.NoError(t, ed.ensureListEntry([]string{"bgp"}, "peer", []string{"edge#1"}))
			require.NoError(t, ed.CreateEntry([]string{"bgp", "peer", "edge#1"}))
			bgp := ed.tree.GetContainer("bgp")
			peers := bgp.GetListOrdered("peer")
			require.Len(t, peers, 2, "no entry is created")
			assert.True(t, peers[0].Value.IsInactive(), "the peer written first stays deactivated")
			assert.False(t, peers[1].Value.IsInactive(), "the peer written second stays active")
			assert.Equal(t, "edge", bgp.ListEntryKey("peer", peers[1].Key), "the repeat keeps its written key")
			remote := getValueAtPath(ed.tree, ed.schema, []string{"bgp", "peer", peers[1].Key, "session", "asn", "remote"})
			assert.Equal(t, "65002", remote, "the active peer keeps its values")
		})
	}
}

// TestRenameOfARepeatOnATypedKey renames, with and without a session, the
// active peer of a deactivated and active pair written under one name.
//
// VALIDATES: the rename takes the repeat's storage key, and the committed
// config holds the deactivated peer under its name and the renamed peer, with
// its own values, under the new name.
// PREVENTS: a rename refused because the generated key is no peer name, or one
// that renames the deactivated twin.
func TestRenameOfARepeatOnATypedKey(t *testing.T) {
	for _, session := range []bool{false, true} {
		t.Run(map[bool]string{false: "editor", true: "session"}[session], func(t *testing.T) {
			ed, handle := openTwinPeers(t, session)
			require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "edge#1", []string{"core"}))
			assert.Equal(t, [][4]string{
				{"edge", "inactive", "65001", "192.0.2.1"},
				{"core", "active", "65002", "192.0.2.1"},
			}, committedPeers(t, ed, handle, session))
		})
	}
}

// TestCopyOfARepeatOnATypedKey copies, with and without a session, the active
// peer of a deactivated and active pair written under one name, then gives the
// copy its own remote address.
//
// VALIDATES: the copy takes the repeat's storage key and copies the active
// peer's values; both entries written under one name stay as they were.
// PREVENTS: a copy refused because the generated key is no peer name, or one
// that copies the deactivated twin.
func TestCopyOfARepeatOnATypedKey(t *testing.T) {
	for _, session := range []bool{false, true} {
		t.Run(map[bool]string{false: "editor", true: "session"}[session], func(t *testing.T) {
			ed, handle := openTwinPeers(t, session)
			require.NoError(t, ed.CopyListEntry([]string{"bgp"}, "peer", "edge#1", []string{"core"}))
			require.NoError(t, ed.SetValue([]string{"bgp", "peer", "core", "connection", "remote"}, "ip", "192.0.2.2"))
			assert.Equal(t, [][4]string{
				{"edge", "inactive", "65001", "192.0.2.1"},
				{"edge", "active", "65002", "192.0.2.1"},
				{"core", "active", "65002", "192.0.2.2"},
			}, committedPeers(t, ed, handle, session))
		})
	}
}
