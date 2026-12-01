package storage

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

var liveRestoreFixture = zefs.MustRegister(zefs.KeyEntry{Pattern: "meta/restore-live-fixture", Description: "Live restore test generation", Private: true})

func TestLiveFilterRestoreRebasesOnlyAfterFence(t *testing.T) {
	const owner = "restore-live-fixture"
	key := liveRestoreFixture.Key()
	statestore.RegisterPluginKeys(owner, liveRestoreFixture)
	require.NoError(t, RegisterRestoreInputPublisher(owner, func(read func(string) ([]byte, error), values []RestoreNativeValue) ([]RestoreNativeValue, error) {
		current, err := read(key)
		return []RestoreNativeValue{{Key: key, Data: append(current, values[0].Data...)}}, err
	}))
	target := newTreeStorage(t, t.TempDir())
	_, err := RestoreConfig(target, "ze.conf", []byte("previous"))
	require.NoError(t, err)
	require.NoError(t, target.WriteKey(key, []byte("first")))
	selection := RestoreSelection{name: "ze.conf", data: []byte("candidate"), inputs: []restoreInputRecord{{owner: owner, key: key, data: []byte("-saved")}}}
	live, err := StageLiveFilterRestore(target, "ze.conf", selection, "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, live.Settle()) })
	require.NoError(t, target.WriteKey(key, []byte("just-before-fence")))
	value, found, err := live.Read(owner, key)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "-saved", string(value))
	require.NoError(t, live.Rebase())
	value, err = target.ReadKey(key)
	require.NoError(t, err)
	require.Equal(t, "just-before-fence", string(value))
	state, err := live.Publish()
	require.NoError(t, err)
	require.Equal(t, RestoreDurableCandidate, state)
	value, err = target.ReadKey(key)
	require.NoError(t, err)
	require.Equal(t, "just-before-fence-saved", string(value))
	require.NoError(t, target.WriteKey(key, []byte("first-refresh-after-completion")))
	require.NoError(t, live.Settle())
	value, err = target.ReadKey(key)
	require.NoError(t, err)
	require.Equal(t, "first-refresh-after-completion", string(value), "retiring the intent must preserve writes made after the owner resumes")
}

func TestLiveFilterRestoreOldStampInvokesOnlyItsKernelRecovery(t *testing.T) {
	target := newTreeStorage(t, t.TempDir())
	_, err := RestoreConfig(target, "ze.conf", []byte("old config has no firewall"))
	require.NoError(t, err)
	selection := RestoreSelection{name: "ze.conf", data: []byte("candidate"), inputs: []restoreInputRecord{
		{owner: "restore-live-fixture", key: liveRestoreFixture.Key(), data: []byte("saved")},
	}}
	live, err := StageLiveFilterRestore(target, "ze.conf", selection, "kernel")
	require.NoError(t, err)
	require.NotEmpty(t, live.FirewallReceipt())
	require.ErrorIs(t, recoverConfigFilterRestore(target, "ze.conf"), ErrRestoreRecoveryRequired)
	require.NoError(t, live.CheckCandidate())
	refused := errors.New("loss of kernel recovery receipt")
	require.ErrorIs(t, RecoverConfigFilterRestoreBeforeStart(target, "ze.conf", func(backend, receipt string) error {
		require.Equal(t, "kernel", backend)
		require.Equal(t, live.FirewallReceipt(), receipt)
		return refused
	}), refused)
	require.NoError(t, live.CheckCandidate())
	var cleaned bool
	require.NoError(t, RecoverConfigFilterRestoreBeforeStart(target, "ze.conf", func(backend, receipt string) error {
		require.Equal(t, "kernel", backend)
		require.Equal(t, live.FirewallReceipt(), receipt)
		cleaned = true
		return nil
	}))
	require.True(t, cleaned)
	active, err := ReadActiveConfig(target, "ze.conf")
	require.NoError(t, err)
	require.Equal(t, "old config has no firewall", string(active))
	require.Error(t, live.CheckCandidate())
}
