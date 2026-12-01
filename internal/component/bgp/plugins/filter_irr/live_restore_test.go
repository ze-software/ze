// Design: docs/architecture/bgp/filter-irr.md -- live restore replaces one complete evaluator snapshot.
// Related: stored.go -- an earlier native read must lose publication after restore.

package filter_irr

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: AC-7 keeps the accepted BGP trie when an earlier read for the same ASN and AS-SET finishes.
// PREVENTS: preserving peer config identity from letting an obsolete native list replace restored policy.
func TestBGPIRRLiveRestoreDiscardsEarlierStoredRead(t *testing.T) {
	native := newFakeConsumerState()
	native.storeList(t, "AS-RESTORE", "192.0.2.0/24")
	plug := storedPlugin(native, map[uint32]string{65001: "AS-RESTORE"})
	staged := newFakeConsumerState()
	staged.raise()
	staged.storeList(t, "AS-RESTORE", "198.51.100.0/24")

	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	native.onGet = func(key string) {
		if strings.HasPrefix(key, "meta/irr-data/") {
			close(entered)
			<-release
		}
	}
	go func() {
		plug.reader.read(t.Context(), func(readTarget) bool { return true })
		close(finished)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("previous reader did not reach the dataset")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, plug.prepareRestore(ctx, "restore", parseIRRConfig(irrConfigFor("AS-RESTORE")), staged))
	assert.Equal(t, sdk.FilterReject, announceFor(plug, "65001", "198.51.100.0/24"))
	require.NoError(t, plug.applyRestore(ctx, "restore"))
	require.NoError(t, plug.commitRestore(ctx, "restore"))
	require.NoError(t, plug.completeRestore(ctx, "restore", true))
	unblock()
	select {
	case <-finished:
	case <-ctx.Done():
		t.Fatal("previous reader did not finish")
	}
	assert.Equal(t, sdk.FilterAccept, announceFor(plug, "65001", "198.51.100.0/24"))
	assert.Equal(t, sdk.FilterReject, announceFor(plug, "65001", "192.0.2.0/24"))
}

// VALIDATES: AC-1 restores the saved AS-SET binding and list for a bare ASN.
// PREVENTS: evaluating the ASN against the unrelated list its destination binding previously selected.
func TestBGPIRRLiveRestoreFollowsSavedBareASNBinding(t *testing.T) {
	const (
		previousSet    = "AS-PREVIOUS"
		restoredSet    = "AS-RESTORED"
		previousPrefix = "192.0.2.0/24"
		restoredPrefix = "198.51.100.0/24"
	)
	native := newFakeConsumerState()
	native.bind(t, previousSet)
	native.storeList(t, previousSet, previousPrefix)
	plug := storedPlugin(native, map[uint32]string{boundASN: ""})
	readStored(plug)
	require.Equal(t, sdk.FilterAccept, announceFor(plug, "65001", previousPrefix))
	require.Equal(t, sdk.FilterReject, announceFor(plug, "65001", restoredPrefix))

	staged := newFakeConsumerState()
	staged.bind(t, restoredSet)
	staged.storeList(t, restoredSet, restoredPrefix)
	ctx := t.Context()
	cfg := parseIRRConfig(irrConfigFor(""))
	require.NoError(t, plug.prepareRestore(ctx, "restore", cfg, staged))
	require.Equal(t, sdk.FilterAccept, announceFor(plug, "65001", previousPrefix))
	require.NoError(t, plug.applyRestore(ctx, "restore"))
	require.NoError(t, plug.commitRestore(ctx, "restore"))
	require.Equal(t, sdk.FilterAccept, announceFor(plug, "65001", restoredPrefix))

	// The store owner materializes the accepted binding and dataset before completion.
	native.storeList(t, restoredSet, restoredPrefix)
	native.bind(t, restoredSet)
	require.NoError(t, plug.completeRestore(ctx, "restore", true))
	assert.Equal(t, sdk.FilterAccept, announceFor(plug, "65001", restoredPrefix))
	assert.Equal(t, sdk.FilterReject, announceFor(plug, "65001", previousPrefix))
}

// VALIDATES: A-4 captures the active saved IRR pointer while the running consumer still enforces an earlier copy.
// PREVENTS: selecting the consumer's lagging copy or importing the older dataset alongside the saved active one.
func TestBGPIRRBackupSelectsSavedPointerBeforeConsumerNotice(t *testing.T) {
	const (
		configName     = "router.conf"
		setName        = "AS-BACKUP"
		previousPrefix = "192.0.2.0/24"
		savedPrefix    = "198.51.100.0/24"
	)
	const configText = `bgp {
		router-id 1.2.3.4;
		peer upstream { session { asn { local 65000; remote 65001; } irr { as-set AS-BACKUP; } } }
	}`
	ctx := t.Context()
	source, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, source.Close()) })
	_, err = storage.RestoreConfig(source, configName, []byte(configText))
	require.NoError(t, err)
	state := backedIRRConsumerState{fakeConsumerState: newFakeConsumerState(), source: source}
	previous := state.publish(t, setName, previousPrefix)
	consumer := storedPlugin(state.fakeConsumerState, map[uint32]string{boundASN: setName})
	consumer.reader.state = state
	readStored(consumer)
	require.Equal(t, sdk.FilterAccept, announceFor(consumer, "65001", previousPrefix))

	// Complete the native pointer flip and leave its notice undelivered.
	saved := state.publish(t, setName, savedPrefix)
	require.Greater(t, saved.Generation, previous.Generation)
	artifact := filepath.Join(t.TempDir(), "lagging-consumer.zefs")
	_, err = storage.Backup(source, artifact, false, zefs.Spare(0))
	require.NoError(t, err)
	require.Equal(t, sdk.FilterAccept, announceFor(consumer, "65001", previousPrefix))
	require.Equal(t, sdk.FilterReject, announceFor(consumer, "65001", savedPrefix))

	selection, err := storage.ReadRestoreSourceWithInputs(ctx, artifact, configName, configName, func(data []byte, roots []string) ([]rpc.ConfigSection, error) {
		tree, err := config.ParseTreeForValidation(string(data))
		if err != nil {
			return nil, err
		}
		return config.BuildPluginConfigSections(tree.ToPluginMap(), roots)
	})
	require.NoError(t, err)
	target, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, target.Close()) })
	_, err = storage.RestoreConfig(target, configName, []byte(configText))
	require.NoError(t, err)
	staged, err := storage.StageLiveFilterRestore(target, configName, selection, "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, staged.Settle()) })
	read := transaction.FilterRestoreReader(func(_ context.Context, key string) ([]byte, bool, error) {
		return staged.Read(pluginName, key)
	})
	captured, err := store.ReadSet(ctx, read, setName)
	require.NoError(t, err)
	assert.Equal(t, saved, captured.Pointer)
	require.Len(t, captured.Dataset.IPv4(), 1)
	assert.Equal(t, savedPrefix, captured.Dataset.IPv4()[0].String())
	_, found, err := read(ctx, previous.DatasetKey(setName))
	require.NoError(t, err)
	assert.False(t, found)
}

// backedIRRConsumerState leaves commands and notice delivery in the fixture
// and reads dataset state from the actual database that Backup walks.
type backedIRRConsumerState struct {
	*fakeConsumerState
	source storage.Storage
}

func (s backedIRRConsumerState) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	value, err := s.source.ReadKey(key)
	if errors.Is(err, fs.ErrNotExist) {
		// refuse-by-default: guards ReadPointer -- the state contract distinguishes absence from a read failure
		return nil, false, nil
	}
	return value, err == nil, err
}

func (s backedIRRConsumerState) publish(t *testing.T, asSet, prefix string) store.Pointer {
	t.Helper()
	s.fakeConsumerState.storeList(t, asSet, prefix)
	pointer, err := store.ReadPointer(t.Context(), s.fakeConsumerState, asSet)
	require.NoError(t, err)
	for _, key := range []string{pointer.DatasetKey(asSet), store.GenerationKey(), store.PointerKey(asSet)} {
		value, found, err := s.fakeConsumerState.StateGet(t.Context(), key)
		require.NoError(t, err)
		require.True(t, found)
		require.NoError(t, s.source.WriteKey(key, value))
	}
	return pointer
}
