// Design: docs/architecture/storage-backends.md -- private, bounded restart record.
package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const (
	restartMarkerName = "database.gr-state"
	restartStageName  = "database.gr-stage"
	restartRecordSize = 4096
	restartMagic      = "ZGR1"
	restartSumOffset  = restartRecordSize - sha256.Size
)

func isRestartFile(name string) bool { return name == restartMarkerName || name == restartStageName }

var errMarkerNotReserved = errors.New("restart marker storage is not reserved")

// The new name is visible but may not survive a crash. Only this outcome
// needs a compensating publication. Every preceding step changes staging alone.
var errRestartExchangeNotSynced = errors.New("the exchanged restart record could not be synced to its directory")

type restartMarkerMode byte

const (
	markerCold restartMarkerMode = iota
	markerLocal
	markerPendingRestore
	markerRestored
)

type restartMarkerRecord struct {
	mode     restartMarkerMode
	sequence uint64
	tree     nodeIdentity
	expiry   int64
	recovery [sha256.Size]byte
}

// Marker files are always written at their full reserved size. The checksum
// covers the entire payload including its version and reserved bytes.
func (r restartMarkerRecord) encode() [restartRecordSize]byte {
	var data [restartRecordSize]byte
	copy(data[:4], restartMagic)
	data[4] = byte(r.mode)
	binary.BigEndian.PutUint64(data[8:16], r.sequence)
	binary.BigEndian.PutUint64(data[16:24], r.tree.Device)
	binary.BigEndian.PutUint64(data[24:32], r.tree.Inode)
	binary.BigEndian.PutUint64(data[32:40], uint64(r.expiry))
	copy(data[40:72], r.recovery[:])
	sum := sha256.Sum256(data[:restartSumOffset])
	copy(data[restartSumOffset:], sum[:])
	return data
}

func readRestartRecord(file *os.File) (restartMarkerRecord, error) {
	var r restartMarkerRecord
	var data [restartRecordSize]byte
	if _, err := io.ReadFull(file, data[:]); err != nil {
		return r, err
	}
	sum := sha256.Sum256(data[:restartSumOffset])
	if string(data[:4]) != restartMagic {
		return r, fmt.Errorf("%s: unknown restart record version: %w", file.Name(), ErrCorrupt)
	}
	if !bytes.Equal(sum[:], data[restartSumOffset:]) {
		return r, fmt.Errorf("%s: invalid restart record checksum: %w", file.Name(), ErrCorrupt)
	}
	r.mode = restartMarkerMode(data[4])
	r.sequence = binary.BigEndian.Uint64(data[8:16])
	r.tree = nodeIdentity{Device: binary.BigEndian.Uint64(data[16:24]), Inode: binary.BigEndian.Uint64(data[24:32])}
	r.expiry = int64(binary.BigEndian.Uint64(data[32:40]))
	copy(r.recovery[:], data[40:72])
	if !r.valid() {
		return restartMarkerRecord{}, fmt.Errorf("%s: invalid restart record state: %w", file.Name(), ErrCorrupt)
	}
	return r, nil
}

func (r restartMarkerRecord) valid() bool {
	switch r.mode {
	case markerCold:
		return r.expiry == 0 && r.recovery == [sha256.Size]byte{} && r.tree == (nodeIdentity{})
	case markerLocal:
		return r.expiry > 0 && r.tree.Inode != 0 && r.recovery == [sha256.Size]byte{}
	case markerPendingRestore, markerRestored:
		return r.expiry > 0 && r.tree.Inode != 0 && r.recovery != [sha256.Size]byte{}
	}
	return false
}

func openRestartRecord(parent *os.File, name string, flags int) (*os.File, error) {
	path := filepath.Join(parent.Name(), name)
	fd, err := unix.Openat(int(parent.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open restart record", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(fd), path)
	if err := secureNode(file, false); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	switch {
	case stat.Nlink != 1:
		err = fmt.Errorf("%s: restart record has more than one link: %w", path, ErrPermissions)
	case stat.Size != restartRecordSize:
		err = fmt.Errorf("%s: restart record has the wrong size: %w", path, ErrCorrupt)
	case stat.Blocks < restartRecordSize/512:
		err = fmt.Errorf("%s: the restart file has insufficient allocated blocks: %w", path, ErrCorrupt)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func readNamedRestartRecord(parent *os.File, name string) (restartMarkerRecord, error) {
	file, err := openRestartRecord(parent, name, unix.O_RDONLY)
	if err != nil {
		return restartMarkerRecord{}, err
	}
	record, err := readRestartRecord(file)
	return record, errors.Join(err, file.Close())
}

// The active name alone grants a restart. Verify the private staging inode
// can still receive the mandatory cold publication, without reading its bytes.
func readRestartPair(parent *os.File) (restartMarkerRecord, error) {
	active, err := readNamedRestartRecord(parent, restartMarkerName)
	if errors.Is(err, fs.ErrNotExist) {
		return restartMarkerRecord{}, errMarkerNotReserved
	}
	if err != nil {
		return restartMarkerRecord{}, err
	}
	stage, err := openRestartRecord(parent, restartStageName, unix.O_RDWR)
	if err != nil {
		return restartMarkerRecord{}, err
	}
	return active, stage.Close()
}

func reserveRestartFiles(t *treeEncoding) error {
	_, err := readRestartPair(t.folder)
	if err == nil {
		return t.barrier(t.folder)
	}
	switch {
	case errors.Is(err, errMarkerNotReserved), errors.Is(err, ErrCorrupt), errors.Is(err, fs.ErrNotExist):
	default:
		return err
	}
	// Security checks precede size/allocation checks in openRestartRecord.
	// A missing, corrupt or short private file can be replaced. Both names
	// must pass ownership, mode and link checks before changing either one.
	for _, name := range []string{restartMarkerName, restartStageName} {
		file, err := openRestartRecord(t.folder, name, unix.O_RDONLY)
		switch {
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, ErrCorrupt):
			continue
		case err != nil:
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	// If an armed active name has lost its staging partner, making a new
	// stage beside it could revive the grant after a crash. Retire both
	// names durably before provisioning the complete cold pair.
	if err := discardRestartFiles(t.folder); err != nil {
		return err
	}
	initial := restartMarkerRecord{}.encode()
	for _, name := range []string{restartStageName, restartMarkerName} {
		if err := installBytes(t.folder, t.folder, t.lock, name, initial[:], t.barrier); err != nil {
			return err
		}
	}
	// Exercise the actual atomic exchange and allocation before promising
	// that either inode can be used for a subsequent publication.
	if err := exchangeRestartFiles(t.folder); err != nil {
		return errors.Join(err, discardRestartFiles(t.folder))
	}
	if err := t.barrier(t.folder); err != nil {
		return err
	}
	_, err = readRestartPair(t.folder)
	return err
}

func publishRestartFile(t *treeEncoding, record restartMarkerRecord) error {
	current, err := readNamedRestartRecord(t.folder, restartMarkerName)
	if err != nil {
		return err
	}
	if current.sequence == math.MaxUint64 {
		return errors.New("restart marker sequence exhausted")
	}
	record.sequence = current.sequence + 1
	data := record.encode()
	file, err := openRestartRecord(t.folder, restartStageName, unix.O_RDWR)
	if err != nil {
		return err
	}
	writeAt := (*os.File).WriteAt
	if t.restartWriteAt != nil {
		writeAt = t.restartWriteAt
	}
	n, err := writeAt(file, data[:], 0)
	if err == nil {
		if n != len(data) {
			err = io.ErrShortWrite
		}
	}
	if err == nil {
		err = t.barrier(file)
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := exchangeRestartFiles(t.folder); err != nil {
		return err
	}
	if err := t.barrier(t.folder); err != nil {
		return errors.Join(errRestartExchangeNotSynced, err)
	}
	return nil
}

func makeRestartFileCold(t *treeEncoding) error {
	return publishRestartFile(t, restartMarkerRecord{})
}
