// Design: docs/architecture/storage-backends.md -- the private file of retained routes beside the restart record.
// Related: restart_marker.go -- publishes and consumes the record that names the file.
// Related: restart_record.go -- the record's format, with the digest and length of the file.
package storage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// restartRoutesName holds the retained routes of one planned restart. The
// published record names it by digest and length. A file that no record names
// is never read. Unlike the record, it has no reserved space.
const restartRoutesName = "database.gr-routes"

// nameRoutes makes the record name the file that holds routes. routes MUST NOT
// be empty: a zero digest and a zero length name no file.
func (r *restartMarkerRecord) nameRoutes(routes []byte) {
	r.routesDigest = sha256.Sum256(routes)
	r.routesLength = uint64(len(routes))
}

func (r *restartMarkerRecord) namesRoutes() bool { return r.routesLength != 0 }

// validRoutes refuses a record that carries half of a file's identity.
func (r *restartMarkerRecord) validRoutes() bool {
	if r.routesLength == 0 {
		return r.routesDigest == [sha256.Size]byte{}
	}
	return r.routesDigest != [sha256.Size]byte{}
}

func installRestartRoutes(t *treeEncoding, routes []byte) error {
	if err := installBytes(t.folder, t.folder, t.lock, restartRoutesName, routes, t.barrier); err != nil {
		return fmt.Errorf("write the retained routes to %s: %w", filepath.Join(t.folder.Name(), restartRoutesName), err)
	}
	return nil
}

// readRestartRoutes returns the file that record names. The recorded length
// bounds the read, and nothing is returned unless the digest matches.
func readRestartRoutes(parent *os.File, record *restartMarkerRecord) ([]byte, error) {
	file, stat, err := openRestartFile(parent, restartRoutesName, unix.O_RDONLY)
	if err != nil {
		return nil, err
	}
	routes, err := readRestartRoutesFile(file, stat.Size, record)
	if err := errors.Join(err, file.Close()); err != nil {
		return nil, err
	}
	return routes, nil
}

func readRestartRoutesFile(file *os.File, size int64, record *restartMarkerRecord) ([]byte, error) {
	if uint64(size) != record.routesLength { //nolint:gosec // fstat answers no negative size for a regular file
		return nil, fmt.Errorf("%s: the retained routes hold %d bytes and the restart record names %d: %w", file.Name(), size, record.routesLength, ErrCorrupt)
	}
	routes := make([]byte, size)
	if _, err := io.ReadFull(file, routes); err != nil {
		return nil, fmt.Errorf("read the retained routes from %s: %w", file.Name(), err)
	}
	if sha256.Sum256(routes) != record.routesDigest {
		return nil, fmt.Errorf("%s: the retained routes do not match the digest in the restart record: %w", file.Name(), ErrCorrupt)
	}
	return routes, nil
}

// removeRestartRoutes removes the retained routes. It looks first, because a
// read-only filesystem refuses to unlink a name that does not exist.
func removeRestartRoutes(t *treeEncoding) error {
	err := nodeStat(t.folder, restartRoutesName)
	if err == nil {
		err = unix.Unlinkat(int(t.folder.Fd()), restartRoutesName, 0)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("remove the retained routes %s: %w", filepath.Join(t.folder.Name(), restartRoutesName), err)
	}
	return t.barrier(t.folder)
}
