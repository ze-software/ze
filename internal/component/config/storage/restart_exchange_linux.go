// Design: docs/architecture/storage-backends.md -- durable restart marker publication.
package storage

import (
	"os"

	"golang.org/x/sys/unix"
)

func exchangeRestartFiles(folder *os.File) error {
	fd := int(folder.Fd())
	return unix.Renameat2(fd, restartStageName, fd, restartMarkerName, unix.RENAME_EXCHANGE)
}
