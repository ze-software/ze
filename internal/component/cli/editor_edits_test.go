package cli

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// batchEdits changes a value, adds one, makes an entry, deletes an entry, and
// sets a value and deletes it again.
func batchEdits() []contract.Edit {
	peer1 := []string{"bgp", "peer", "peer1"}
	hold := []string{"bgp", "peer", "peer1", "timer"}
	return []contract.Edit{
		{Path: []string{"bgp"}, Leaf: "router-id", Value: "10.99.0.1"},
		{Path: peer1, Leaf: "description", Value: "first"},
		{Path: []string{"bgp", "peer", "peer3", "connection", "remote"}, Leaf: "ip", Value: "3.3.3.3"},
		{Path: []string{"bgp", "peer", "peer2"}, Delete: true},
		{Path: hold, Leaf: "receive-hold-time", Value: "30"},
		{Path: append(hold, "receive-hold-time"), Delete: true},
	}
}

// applyOneByOne records edits as single commands do.
func applyOneByOne(ed *Editor, edits []contract.Edit) error {
	for i := range edits {
		var err error
		if edits[i].Delete {
			err = ed.DeleteByPath(edits[i].Path)
		} else {
			err = ed.SetValue(edits[i].Path, edits[i].Leaf, edits[i].Value)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// TestApplyEditsRecordsWhatSingleEditsRecord applies the same edits to two
// stores, once as a batch and once one by one, over a change made before. Then a
// commit through the API moves one of the values, and each session commits.
//
// VALIDATES: the change files are the same bytes, so each line has the same
// account, origin, time and conflict mark. The trees and the pending changes are
// the same, and both commits report the same conflict.
// PREVENTS: a batch whose changes a commit replays differently, or that
// overwrites a value somebody else committed without asking.
// MUTATION: the call of SetValue in stageEdits replaced by a write to the tree,
// or its flush removed.
func TestApplyEditsRecordsWhatSingleEditsRecord(t *testing.T) {
	type recorded struct {
		state     loadState
		conflicts []string
	}
	for name, open := range map[string]func(storage.Storage, string) (*Editor, error){
		"shared view": NewEditorWithStorage, "isolated view": NewIsolatedEditorWithStorage,
	} {
		t.Run(name, func(t *testing.T) {
			run := func(apply func(*Editor, []contract.Edit) error) recorded {
				configPath := writeTestConfig(t, loadSessionTwoPeers)
				store := newTestTreeStore(t, configPath)
				ed, err := open(store, configPath)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, ed.Close()) })
				session := NewEditSessionAt("thomas", "ssh", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
				ed.SetSession(session)
				require.NoError(t, ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65077"))

				require.NoError(t, apply(ed, batchEdits()))
				got := recorded{state: captureLoadState(t, ed, configPath, session)}
				require.Contains(t, got.state.changeFile, "10.99.0.1")

				api := openDeltaEditor(t, store, configPath)
				require.NoError(t, api.SetValue([]string{"bgp"}, "router-id", "10.88.0.1"))
				_, err = api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
				require.NoError(t, err)
				result, err := ed.CommitSession()
				require.NoError(t, err)
				for i := range result.Conflicts {
					conflict := &result.Conflicts[i]
					require.Equal(t, contract.ConflictStale, conflict.Type)
					got.conflicts = append(got.conflicts, conflict.Path+": "+conflict.PreviousValue+", "+conflict.OtherValue+", "+conflict.MyValue)
				}
				return got
			}

			alone := run(applyOneByOne)
			assert.Contains(t, alone.conflicts, "bgp router-id: 1.2.3.4, 10.88.0.1, 10.99.0.1")
			assert.Equal(t, alone, run((*Editor).ApplyEdits))
		})
	}
}

// TestApplyEditsReadsAndWritesOnce sets one value in each of many entries, and
// deletes one entry.
//
// VALIDATES: the change file and the committed configuration are read at most
// once, and the change file is written once.
// PREVENTS: work that grows with the square of the number of devices of a page.
// MUTATION: ApplyEdits calling SetValue for each edit without the stage.
func TestApplyEditsReadsAndWritesOnce(t *testing.T) {
	configPath := writeTestConfig(t, loadSessionTwoPeers)
	session := NewEditSession("thomas", "ssh")
	store := &countingIOStore{
		Storage: newTestTreeStore(t, configPath), change: ChangePath(configPath, session.User), config: configPath,
	}
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	ed.SetSession(session)

	const peers = 40
	edits := []contract.Edit{{Path: []string{"bgp", "peer", "peer2"}, Delete: true}}
	for i := range peers {
		edits = append(edits, contract.Edit{
			Path: []string{"bgp", "peer", "new" + strconv.Itoa(i), "connection", "remote"}, Leaf: "ip", Value: "10.0.0." + strconv.Itoa(i+1),
		})
	}
	store.changeReads, store.changeWrites, store.configReads = 0, 0, 0
	require.NoError(t, ed.ApplyEdits(edits))
	assert.LessOrEqual(t, store.changeReads, 1)
	assert.LessOrEqual(t, store.configReads, 1)
	assert.Equal(t, 1, store.changeWrites)
	assert.Len(t, ed.PendingChanges(session.ID), peers+1)
}

// TestApplyEditsLeavesNothingAfterError gives a batch whose last edit the editor
// refuses, and one whose write fails.
//
// VALIDATES: the error is that of the edit or of the store, and the change file,
// the tree, the pending changes and the dirty state are what they were, with an
// earlier change among them.
// PREVENTS: half a batch in the candidate, which the next commit applies.
// MUTATION: the restore removed from ApplyEdits; the flush before the last edit.
func TestApplyEditsLeavesNothingAfterError(t *testing.T) {
	configPath := writeTestConfig(t, loadSessionTwoPeers)
	store := &failingChangeWriteStore{Storage: newTestTreeStore(t, configPath), marker: []byte("7.7.7.7")}
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	session := NewEditSession("thomas", "ssh")
	ed.SetSession(session)
	require.NoError(t, ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65077"))
	before := captureLoadState(t, ed, configPath, session)

	refused := append(batchEdits(), contract.Edit{Path: []string{"bgp"}, Leaf: "no-such-setting", Value: "x"})
	require.ErrorContains(t, ed.ApplyEdits(refused), "no-such-setting")
	assert.Equal(t, before, captureLoadState(t, ed, configPath, session))

	unwritten := append(batchEdits(), contract.Edit{Path: []string{"bgp"}, Leaf: "router-id", Value: "7.7.7.7"})
	require.ErrorIs(t, ed.ApplyEdits(unwritten), errChangeMedium)
	assert.Equal(t, before, captureLoadState(t, ed, configPath, session))

	require.NoError(t, ed.ApplyEdits(batchEdits()), "the editor still takes the edits alone")
	assert.NotEqual(t, before, captureLoadState(t, ed, configPath, session))
}

// TestApplyEditsNeedsSession applies edits to an editor nobody has a session in.
//
// VALIDATES: the batch is refused, and the tree is what it was.
// PREVENTS: edits that nobody recorded.
// MUTATION: the session check removed from ApplyEdits.
func TestApplyEditsNeedsSession(t *testing.T) {
	configPath := writeTestConfig(t, loadSessionTwoPeers)
	ed, err := NewEditorWithStorage(newTestTreeStore(t, configPath), configPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })

	before := captureLoadState(t, ed, configPath, nil)
	require.ErrorIs(t, ed.ApplyEdits(batchEdits()), errNoSessionSet)
	assert.Equal(t, before, captureLoadState(t, ed, configPath, nil))
}
