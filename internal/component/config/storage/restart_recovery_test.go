// Design: docs/architecture/storage-backends.md -- planned restart ownership across recovery.
package storage

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// VALIDATES: failure before the exchange leaves a previous grant intact on disk.
// PREVENTS: a rejected update or incomplete consumption clearing a valid publication.
func TestRestartMarkerPrivateFailureKeepsPublishedGrant(t *testing.T) {
	for _, operation := range []string{"prepare", "consume"} {
		for _, fault := range []string{"write", "sync"} {
			t.Run(operation+"-"+fault, func(t *testing.T) {
				dir := t.TempDir()
				live := newTreeStorage(t, dir)
				marker := restartMarkerOwner(t, live)
				now := time.Unix(1800000000, 0)
				expiry := now.Add(time.Minute)
				require.NoError(t, marker.ReserveRestartMarker())
				require.NoError(t, marker.PrepareRestartMarker(expiry, ""))
				tree := storeOf(t, live).tree
				calls := 0
				switch fault {
				case "write":
					tree.restartWriteAt = func(file *os.File, data []byte, offset int64) (int, error) {
						calls++
						n, err := file.WriteAt(data[:len(data)/2], offset)
						return n, errors.Join(err, syscall.ENOSPC)
					}
				case "sync":
					tree.sync = func(file *os.File) error {
						require.Equal(t, restartStageName, filepath.Base(file.Name()))
						calls++
						return syscall.ENOSPC
					}
				}
				switch operation {
				case "prepare":
					require.ErrorIs(t, marker.PrepareRestartMarker(expiry.Add(time.Hour), ""), syscall.ENOSPC)
				case "consume":
					got, err := marker.ConsumeRestartMarker(now)
					require.ErrorIs(t, err, syscall.ENOSPC)
					require.True(t, got.IsZero())
				}
				require.Equal(t, 1, calls, "a failed private write needs no compensating publication")
				require.NoError(t, live.Close())
				next, err := Open(dir)
				require.NoError(t, err)
				defer func() { require.NoError(t, next.Close()) }()
				got, err := restartMarkerOwner(t, next).ConsumeRestartMarker(now)
				require.NoError(t, err)
				require.Equal(t, expiry.Unix(), got.Unix())
			})
		}
	}
}

// VALIDATES: reservation repairs damaged private storage, and grants nothing.
// PREVENTS: a corrupt active record or an incomplete pair inheriting a valid grant.
func TestRestartMarkerRereservationRepairsCold(t *testing.T) {
	for _, damage := range []string{"corrupt active", "short active", "missing stage", "short stage"} {
		t.Run(damage, func(t *testing.T) {
			dir := t.TempDir()
			live := newTreeStorage(t, dir)
			marker := restartMarkerOwner(t, live)
			now := time.Unix(1800000000, 0)
			expiry := now.Add(time.Minute)
			require.NoError(t, marker.ReserveRestartMarker())
			require.NoError(t, marker.PrepareRestartMarker(expiry, ""))
			active := filepath.Join(dir, restartMarkerName)
			stage := filepath.Join(dir, restartStageName)
			switch damage {
			case "corrupt active":
				record, err := os.ReadFile(active)
				require.NoError(t, err)
				record[0] ^= 1
				require.NoError(t, os.WriteFile(active, record, 0o600))
			case "short active":
				require.NoError(t, os.Truncate(active, 1))
			case "missing stage":
				require.NoError(t, os.Remove(stage))
			case "short stage":
				require.NoError(t, os.Truncate(stage, 1))
			}
			got, err := marker.ConsumeRestartMarker(now)
			require.Error(t, err)
			require.True(t, got.IsZero())
			// Interrupt replacement before the first new file can be
			// published. Restoring staging must never revive an old arm.
			storeOf(t, live).tree.sync = func(*os.File) error { return syscall.EIO }
			require.ErrorIs(t, marker.ReserveRestartMarker(), syscall.EIO)
			got, err = marker.ConsumeRestartMarker(now)
			require.NoError(t, err)
			require.True(t, got.IsZero())
			storeOf(t, live).tree.sync = nil
			require.NoError(t, marker.ReserveRestartMarker())
			got, err = marker.ConsumeRestartMarker(now)
			require.NoError(t, err)
			require.True(t, got.IsZero())
			require.NoError(t, marker.PrepareRestartMarker(expiry, ""))
			got, err = marker.ConsumeRestartMarker(now)
			require.NoError(t, err)
			require.Equal(t, expiry.Unix(), got.Unix())
		})
	}
}

// VALIDATES: a replacement at the canonical name cannot use or clear the old grant.
// PREVENTS: a stale handle gaining access after another directory takes the live name.
func TestRestartMarkerChecksCanonicalDirectoryBeforeConsumption(t *testing.T) {
	dir := t.TempDir()
	live := newTreeStorage(t, dir)
	marker := restartMarkerOwner(t, live)
	now := time.Unix(1800000000, 0)
	expiry := now.Add(time.Minute)
	require.NoError(t, marker.ReserveRestartMarker())
	require.NoError(t, marker.PrepareRestartMarker(expiry, ""))
	published := filepath.Join(dir, treeName)
	previous := filepath.Join(dir, "previous")
	require.NoError(t, os.Rename(published, previous))
	require.NoError(t, os.Mkdir(published, 0o700))
	got, err := marker.ConsumeRestartMarker(now)
	require.ErrorIs(t, err, ErrBusy)
	require.True(t, got.IsZero())
	require.NoError(t, live.Close())
	newTree, err := Open(dir)
	require.NoError(t, err)
	got, err = restartMarkerOwner(t, newTree).ConsumeRestartMarker(now)
	require.Error(t, err)
	require.True(t, got.IsZero())
	require.NoError(t, newTree.Close())
	require.NoError(t, os.Rename(published, filepath.Join(dir, "replacement")))
	require.NoError(t, os.Rename(previous, published))
	original, err := Open(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, original.Close()) }()
	got, err = restartMarkerOwner(t, original).ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.Equal(t, expiry.Unix(), got.Unix())
}

// VALIDATES: an offline tree may write its own keys while a daemon owns database.
// PREVENTS: that writer reserving, replacing or consuming the daemon's restart grant.
func TestRestartMarkerRefusesOfflineSibling(t *testing.T) {
	dir := t.TempDir()
	live := newTreeStorage(t, dir)
	siblingPath := filepath.Join(dir, "offline")
	require.NoError(t, os.Mkdir(siblingPath, 0o700))
	sibling, err := OpenTree(siblingPath, true)
	require.NoError(t, err)
	defer func() { require.NoError(t, sibling.Close()) }()
	require.NoError(t, sibling.WriteKey("file/active/offline.conf", []byte("offline config")))
	_, err = RestartMarkerFor(sibling)
	require.ErrorIs(t, err, errors.ErrUnsupported)
	offlineOwner, isMarker := sibling.(RestartMarkerStorage)
	require.True(t, isMarker, "the sibling store answers the restart marker methods")
	offline := defaultTableMarker{offlineOwner}
	require.ErrorIs(t, offline.ReserveRestartMarker(), errors.ErrUnsupported)
	for _, name := range []string{restartMarkerName, restartStageName} {
		require.NoFileExists(t, filepath.Join(dir, name))
	}

	now := time.Unix(1800000000, 0)
	expiry := now.Add(time.Minute)
	liveOwner, err := RestartMarkerFor(live)
	require.NoError(t, err)
	marker := defaultTableMarker{liveOwner}
	require.NoError(t, marker.ReserveRestartMarker())
	require.NoError(t, marker.PrepareRestartMarker(expiry, ""))
	require.ErrorIs(t, offline.PrepareRestartMarker(expiry.Add(time.Hour), ""), errors.ErrUnsupported)
	received, err := offline.ConsumeRestartMarker(now)
	require.ErrorIs(t, err, errors.ErrUnsupported)
	require.True(t, received.IsZero())
	bound := BindConfigSource(sibling, "offline.conf", ConfigSourceStored)
	_, err = NewDaemonRecovery(bound)
	require.ErrorIs(t, err, errors.ErrUnsupported)
	for _, name := range []string{restartMarkerName, restartStageName} {
		path := filepath.Join(dir, name)
		require.ErrorIs(t, WriteConfigFile(sibling, path, []byte("offline config")), errors.ErrUnsupported)
		_, err := CreateBlobPopulated(path, func(Storage) error { return nil }, true)
		require.ErrorIs(t, err, errors.ErrUnsupported)
	}
	received, err = marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.Equal(t, expiry.Unix(), received.Unix())
	received, err = marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, received.IsZero())
}

// VALIDATES: a private recovery carries one unconsumed grant across import and replay.
// PREVENTS: losing the grant during cleanup recovery or giving it to an independent copy.
func TestRestartMarkerFollowsOnlyItsAcceptedSnapshot(t *testing.T) {
	now := time.Unix(1800000000, 0)
	expiry := now.Add(time.Minute)
	for _, mode := range []string{"accepted", "retained", "interrupted-cleanup", "same-bytes-new-stage", "independent"} {
		t.Run(mode, func(t *testing.T) {
			source, dir, path := daemonRecoveryFixture(t)
			owner, err := NewDaemonRecovery(source)
			require.NoError(t, err)
			markerOwner, err := RestartMarkerFor(owner.Borrow())
			require.NoError(t, err)
			marker := defaultTableMarker{markerOwner}
			require.NoError(t, marker.ReserveRestartMarker())
			admission := RecoveryFor(owner.Borrow())
			var firstID string
			prepare := func(id string) error {
				firstID = id
				return marker.PrepareRestartMarker(expiry, id)
			}
			if mode == "same-bytes-new-stage" {
				// The first private copy is discarded. Retaining its marker
				// simulates loss of power during compensation. A second copy
				// of the exact same source bytes must not inherit its grant.
				refused := errors.New("fail after recording the first private copy")
				_, err = admission.StagePath(t.Context(), path, func(id string) error {
					require.NoError(t, prepare(id))
					return refused
				})
				require.ErrorIs(t, err, refused)
				prepare = func(id string) error { //nolint:unparam // the prepare hook's signature; this stage accepts every snapshot
					require.NotEqual(t, firstID, id)
					return nil
				}
			}
			receipt, err := admission.StagePath(t.Context(), path, prepare)
			require.NoError(t, err)
			require.NotEqual(t, firstID, receipt.Digest)
			before, err := marker.ConsumeRestartMarker(now)
			require.NoError(t, err)
			require.True(t, before.IsZero(), "the old tree used a grant bound to a restore")
			stage, err := PendingRecoveryStage(owner.Borrow())
			require.NoError(t, err)
			closed, err := owner.Close()
			require.NoError(t, err)
			switch mode {
			case "accepted", "same-bytes-new-stage":
				require.NoError(t, closed.Apply())
			case "independent":
				require.NoError(t, closed.Discard())
				replacement, restoreErr := RestoreBlob(path, dir)
				require.NoError(t, restoreErr)
				require.NoError(t, replacement.Close())
			case "retained", "interrupted-cleanup":
				// Model a previous process losing its in-memory capability.
				accepted, isAccepted := closed.state.(closedRecoveryAccepted)
				require.True(t, isAccepted, "the closed store retained its accepted recovery")
				if mode == "interrupted-cleanup" {
					restored, err := applyRecoveryStore(accepted.folder, accepted.snapshot)
					require.NoError(t, err)
					require.NoError(t, restored.Close())
				}
				require.NoError(t, accepted.snapshot.source.close())
				require.NoError(t, accepted.folder.Close())
				_, err = ResumeRecovery(filepath.Join(stage, recoveryArtifactName), dir)
				require.NoError(t, err)
			}
			reopened, err := Open(dir)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, reopened.Close()) })
			markerOwner, err = RestartMarkerFor(reopened)
			require.NoError(t, err)
			marker = defaultTableMarker{markerOwner}
			recovered, err := marker.ConsumeRestartMarker(now)
			require.NoError(t, err)
			switch mode {
			case "accepted", "retained", "interrupted-cleanup":
				require.Equal(t, expiry.Unix(), recovered.Unix())
			default:
				require.True(t, recovered.IsZero())
			}
			again, err := marker.ConsumeRestartMarker(now)
			require.NoError(t, err)
			require.True(t, again.IsZero(), "a second startup must have no grant")
		})
	}
}

// VALIDATES: a live backup omits the donor's armed grant.
// PREVENTS: the armed donor being disturbed or its recipient claiming a restart.
func TestRestartMarkerNeverTransfersInBackup(t *testing.T) {
	dir := t.TempDir()
	live := newTreeStorage(t, dir)
	marker := restartMarkerOwner(t, live)
	require.NoError(t, marker.ReserveRestartMarker())
	now := time.Unix(1800000000, 0)
	require.NoError(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""))
	artifact := filepath.Join(t.TempDir(), "saved.zefs")
	_, err := Backup(live, artifact, false)
	require.NoError(t, err)
	blob, err := OpenBlob(artifact, true)
	require.NoError(t, err)
	_, err = RestartMarkerFor(blob)
	require.Error(t, err)
	require.NoError(t, blob.Close())
	target, err := RestoreBlob(artifact, t.TempDir())
	require.NoError(t, err)
	defer func() { require.NoError(t, target.Close()) }()
	got, err := restartMarkerOwner(t, target).ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, got.IsZero())
	donor, err := marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.Equal(t, now.Add(time.Minute).Unix(), donor.Unix())
}

// VALIDATES: only the active name can authorize the next start.
// PREVENTS: replay from a still-armed staging inode after durable consumption.
func TestRestartMarkerIgnoresUnpublishedStage(t *testing.T) {
	dir := t.TempDir()
	source := newTreeStorage(t, dir)
	marker := restartMarkerOwner(t, source)
	require.NoError(t, marker.ReserveRestartMarker())
	now := time.Unix(1800000000, 0)
	require.NoError(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""))
	armed, err := os.ReadFile(filepath.Join(dir, restartMarkerName))
	require.NoError(t, err)
	got, err := marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.Equal(t, now.Add(time.Minute).Unix(), got.Unix())
	// The active inode durably grants nothing. Simulate a future interrupted write
	// leaving a complete armed record in staging, without an exchange.
	stage := filepath.Join(dir, restartStageName)
	require.NoError(t, os.WriteFile(stage, armed, 0o600))
	require.NoError(t, source.Close())
	reopened, err := Open(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, reopened.Close()) }()
	marker = restartMarkerOwner(t, reopened)
	got, err = marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, got.IsZero(), "the previous armed inode under the staging name must not grant another restart")
}

// VALIDATES: a compensating record when the directory refuses to sync an exchanged grant.
// PREVENTS: an unacknowledged restart surviving a close and reopen.
func TestRestartMarkerDirectorySyncFailure(t *testing.T) {
	dir := t.TempDir()
	source := newTreeStorage(t, dir)
	marker := restartMarkerOwner(t, source)
	require.NoError(t, marker.ReserveRestartMarker())
	tree := storeOf(t, source).tree
	failure := errors.New("directory sync refused")
	left := 1
	tree.sync = func(file *os.File) error {
		if file == tree.folder {
			if left > 0 {
				left--
				return failure
			}
		}
		return file.Sync()
	}
	now := time.Unix(1800000000, 0)
	require.ErrorIs(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""), failure)
	require.Zero(t, left)
	require.NoError(t, source.Close())
	reopened, err := Open(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, reopened.Close()) }()
	got, err := restartMarkerOwner(t, reopened).ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, got.IsZero())
}

// VALIDATES: a failed directory sync during consumption cannot authorize a startup.
// PREVENTS: granting before the running record is durable or replay after the compensation is synced.
func TestRestartMarkerConsumeDirectorySyncFailure(t *testing.T) {
	dir := t.TempDir()
	source := newTreeStorage(t, dir)
	marker := restartMarkerOwner(t, source)
	now := time.Unix(1800000000, 0)
	require.NoError(t, marker.ReserveRestartMarker())
	require.NoError(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""))
	tree := storeOf(t, source).tree
	barriers := 0
	tree.sync = func(file *os.File) error {
		if file == tree.folder {
			barriers++
			if barriers == 1 {
				return syscall.EIO
			}
		}
		return file.Sync()
	}
	expiry, err := marker.ConsumeRestartMarker(now)
	require.ErrorIs(t, err, syscall.EIO)
	require.True(t, expiry.IsZero())
	require.Equal(t, 2, barriers, "the compensating record must reach the directory sync")
	require.NoError(t, source.Close())
	reopened, err := Open(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, reopened.Close()) }()
	expiry, err = restartMarkerOwner(t, reopened).ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, expiry.IsZero())
}

// VALIDATES: cancellation while staging releases the private copy before marker preparation.
// PREVENTS: an unaccepted command leaving a restart grant or blocking a later recovery.
func TestRecoveryCanceledAfterStagingDoesNotPrepareMarker(t *testing.T) {
	source, _, path := daemonRecoveryFixture(t)
	owner, err := NewDaemonRecovery(source)
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	prepared := false
	_, err = RecoveryFor(owner.Borrow()).StageWriter(ctx, func(writer io.Writer) error {
		_, err := writer.Write(data)
		cancel()
		return err
	}, func(string) error {
		prepared = true
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, prepared)
	stage, err := PendingRecoveryStage(owner.Borrow())
	require.NoError(t, err)
	require.Empty(t, stage)
	closed, err := owner.Close()
	require.NoError(t, err)
	require.NoError(t, closed.Discard())
}

// VALIDATES: both immutable recovery files are complete before preparation receives their identity.
// PREVENTS: partially streamed backup bytes being visible under the snapshot's published name.
func TestRecoverySnapshotPublishesCompleteFiles(t *testing.T) {
	source, dir, path := daemonRecoveryFixture(t)
	owner, err := NewDaemonRecovery(source)
	require.NoError(t, err)
	input, err := os.ReadFile(path)
	require.NoError(t, err)
	admission := RecoveryFor(owner.Borrow())
	_, err = admission.StageWriter(t.Context(), func(w io.Writer) error {
		n := len(input) / 2
		if _, err := w.Write(input[:n]); err != nil {
			return err
		}
		stages, err := filepath.Glob(filepath.Join(dir, recoveryStagePrefix+"*"))
		require.NoError(t, err)
		require.Len(t, stages, 1)
		for _, name := range []string{recoveryArtifactName, recoveryOwnershipName} {
			_, err = os.Stat(filepath.Join(stages[0], name))
			require.ErrorIs(t, err, os.ErrNotExist, "a partial snapshot is visible as %s", name)
		}
		_, err = w.Write(input[n:])
		return err
	}, func(id string) error {
		stages, err := filepath.Glob(filepath.Join(dir, recoveryStagePrefix+"*"))
		require.NoError(t, err)
		require.Len(t, stages, 1)
		blob, err := os.ReadFile(filepath.Join(stages[0], recoveryArtifactName))
		require.NoError(t, err)
		require.Equal(t, input, blob)
		folder, err := openFolder(stages[0])
		require.NoError(t, err)
		record, err := readRecoveryOwnership(folder)
		require.NoError(t, err)
		require.NoError(t, folder.Close())
		digest := record.restartID()
		require.Equal(t, hex.EncodeToString(digest[:]), id)
		return nil
	})
	require.NoError(t, err)
	closed, err := owner.Close()
	require.NoError(t, err)
	require.NoError(t, closed.Discard())
}

// VALIDATES: a replacement is cold even when its database lock survives.
// PREVENTS: an initialization stage or independent replacement claiming its predecessor's grant.
func TestRestartMarkerIndependentReplacementClearsArmedStore(t *testing.T) {
	dir := t.TempDir()
	live := newTreeStorage(t, dir)
	now := time.Unix(1800000000, 0)
	marker := restartMarkerOwner(t, live)
	require.NoError(t, marker.ReserveRestartMarker())
	require.NoError(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""))
	require.NoError(t, live.Close())
	replaced, err := ReplacePopulated(dir, func(s Storage) error {
		_, err := RestartMarkerFor(s)
		require.Error(t, err, "unpublished candidate obtained the incumbent's reservation")
		return s.WriteKey("file/active/ze.conf", []byte("new"))
	})
	require.NoError(t, err)
	defer func() { require.NoError(t, replaced.Close()) }()
	got, err := restartMarkerOwner(t, replaced).ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, got.IsZero())
	for _, name := range []string{restartMarkerName, restartStageName} {
		_, err := os.Stat(filepath.Join(dir, name))
		require.ErrorIs(t, err, os.ErrNotExist)
	}
}

// VALIDATES: readonly access, aliases and incorrectly protected restart files are refused.
// PREVENTS: mutating an unrelated inode or borrowing another owner's local grant.
func TestRestartMarkerRefusesUntrustedReservations(t *testing.T) {
	for _, mode := range []string{"readonly", "hardlink", "symlink", "permissions"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			live := newTreeStorage(t, dir)
			marker := restartMarkerOwner(t, live)
			require.NoError(t, marker.ReserveRestartMarker())
			stage := filepath.Join(dir, restartStageName)
			other := filepath.Join(t.TempDir(), "other")
			switch mode {
			case "readonly":
				require.NoError(t, live.Close())
				inspection, err := OpenReadOnly(dir, dir)
				require.NoError(t, err)
				defer func() { require.NoError(t, inspection.Close()) }()
				_, err = RestartMarkerFor(inspection)
				require.ErrorIs(t, err, ErrReadOnly)
				return
			case "hardlink":
				require.NoError(t, os.Link(stage, other))
			case "symlink":
				require.NoError(t, os.Rename(stage, other))
				require.NoError(t, os.Symlink(other, stage))
			case "permissions":
				require.NoError(t, os.Chmod(stage, 0o644))
			}
			before, err := os.ReadFile(stage)
			require.NoError(t, err)
			require.Error(t, marker.ReserveRestartMarker())
			require.Error(t, marker.PrepareRestartMarker(time.Now().Add(time.Minute), ""))
			actual, err := os.ReadFile(stage)
			require.NoError(t, err)
			require.Equal(t, before, actual, "unsafe reservation inode was modified")
		})
	}
}

// storeOf answers the file store behind source, failing the test when source
// is another storage.
func storeOf(t *testing.T, source any) *store {
	t.Helper()
	st, isStore := source.(*store)
	require.True(t, isStore, "the storage is not the file store")
	return st
}
