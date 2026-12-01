// Design: docs/architecture/storage-backends.md -- forced artifact publication.
// Related: blob.go -- populateBlob holds the output lock and syncs after publication.
package storage

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/pkg/zefs"
)

const blobStagePrefix = ".ze-blob-"

func replaceBlob(root *os.Root, folder *os.File, stage, name string) (retErr error) {
	previous, err := openNode(folder, name, false)
	if errors.Is(err, fs.ErrNotExist) {
		return zefs.RenameNoReplace(folder, stage, name)
	}
	if err != nil {
		return err
	}
	defer previous.Close() //nolint:errcheck // Retain the checked inode through publication.
	previousInfo, err := previous.Stat()
	if err != nil {
		return err
	}

	// Copy the old bytes before replacing the name. A hard link would leave
	// the canonical artifact with two links after a crash here and ZeFS
	// refuses in-place writes to such an artifact.
	archive := name + replacedInfix + time.Now().Format("20060102T150405.000000000")
	archiveInfo, err := archiveBlob(root, folder, archive, previous)
	if err != nil {
		return err
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, removeAbortedBlobArchive(root, folder, archive, archiveInfo))
		}
	}()
	if err := folder.Sync(); err != nil {
		return err
	}
	current, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(previousInfo, current) {
		return fmt.Errorf("%w: backup %s changed during replacement: retry after its other writers close it", ErrPermissions, filepath.Join(folder.Name(), name))
	}
	return root.Rename(stage, name)
}

func archiveBlob(root *os.Root, folder *os.File, name string, previous *os.File) (_ os.FileInfo, retErr error) {
	stageName := blobStagePrefix + rand.Text()
	stage, err := root.OpenFile(stageName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, root.Remove(stageName))
		}
	}()
	if err := stage.Chmod(0o600); err != nil {
		return nil, errors.Join(err, stage.Close())
	}
	if _, err := io.Copy(stage, previous); err != nil {
		return nil, errors.Join(err, stage.Close())
	}
	info, statErr := stage.Stat()
	if err := errors.Join(statErr, stage.Sync(), stage.Close()); err != nil {
		return nil, err
	}
	if err := zefs.RenameNoReplace(folder, stageName, name); err != nil {
		return nil, err
	}
	return info, nil
}

func removeAbortedBlobArchive(root *os.Root, folder *os.File, name string, archive os.FileInfo) error {
	current, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(archive, current) {
		return fmt.Errorf("%w: backup archive %s changed while publication stopped: inspect it before retrying", ErrPermissions, filepath.Join(folder.Name(), name))
	}
	if err := root.Remove(name); err != nil {
		return err
	}
	return folder.Sync()
}
