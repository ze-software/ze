// Design: docs/architecture/storage-backends.md -- bind planned restarts to the local store.
package storage

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// restartID binds immutable source bytes to this private stage and destination.
// Two separately admitted copies of the same backup get distinct identities.
func (r *recoveryOwnership) restartID() [sha256.Size]byte {
	buf := []byte(r.Source)
	buf = append(buf, 0)
	buf = append(buf, r.Digest...)
	buf = binary.BigEndian.AppendUint64(buf, r.TargetDevice)
	buf = binary.BigEndian.AppendUint64(buf, r.TargetInode)
	buf = binary.BigEndian.AppendUint64(buf, r.StageDevice)
	buf = binary.BigEndian.AppendUint64(buf, r.StageInode)
	buf = binary.BigEndian.AppendUint64(buf, r.SnapshotDevice)
	buf = binary.BigEndian.AppendUint64(buf, r.SnapshotInode)
	buf = binary.BigEndian.AppendUint64(buf, r.LockDevice)
	buf = binary.BigEndian.AppendUint64(buf, r.LockInode)
	return sha256.Sum256(buf)
}

// discardRestartFiles durably invalidates any former authorization before
// publishing an independent replacement, even if a directory inode is reused.
// Removing the published name first prevents a surviving stage from arming it.
func discardRestartFiles(parent *os.File) error {
	removed := false
	for _, name := range []string{restartMarkerName, restartStageName, restartRoutesName} {
		err := unix.Unlinkat(int(parent.Fd()), name, 0)
		if err == nil {
			removed = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if removed {
		return parent.Sync()
	}
	return nil
}

// replaceRestartTree runs only after the new tree and the selected source were
// verified. An interrupted import may already have rebound the same record.
func replaceRestartTree(parent *os.File, intent importIntent, recovery *recoveryProof) error {
	if recovery == nil {
		return discardRestartFiles(parent)
	}
	t := &treeEncoding{folder: parent}
	record, err := readRestartPair(parent)
	if errors.Is(err, errMarkerNotReserved) {
		return nil
	}
	if _, ok := errors.AsType[*unknownRestartVersionError](err); ok {
		return discardRestartFiles(parent)
	}
	if err != nil {
		return err
	}
	if record.mode == markerCold {
		return nil
	}
	if recovery.record.restartID() == record.recovery {
		switch record.mode {
		case markerRestored:
			if record.tree == intent.newTree() {
				return nil
			}
			// A crash after the import removes its intent but before the
			// private snapshot is cleaned up can rebuild the same bytes into
			// a second tree. Only this exact still-armed recovery may follow.
			if record.tree == intent.Tree.identity() {
				record.tree = intent.newTree()
				return publishRestartFile(t, &record)
			}
		case markerPendingRestore:
			if record.tree == intent.Tree.identity() {
				record.mode = markerRestored
				record.tree = intent.newTree()
				return publishRestartFile(t, &record)
			}
		case markerCold, markerLocal, markerRunning:
		}
	}
	return discardRestartFiles(parent)
}
