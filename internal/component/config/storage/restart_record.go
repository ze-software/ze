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

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	restartMarkerName = "database.gr-state"
	restartStageName  = "database.gr-stage"
	restartRecordSize = 4096
	restartMagic      = "ZGR2"
	restartSumOffset  = restartRecordSize - sha256.Size

	// MaxGRRestartSeconds is the maximum RFC 4724 12-bit Graceful Restart time.
	MaxGRRestartSeconds uint16 = 4095

	restartVRFTableFirst uint32 = 1000
	restartVRFTableLast  uint32 = 1999
	restartTableSlots           = 1 + int(restartVRFTableLast-restartVRFTableFirst+1) // table 254 + 1000..1999
	restartTablesOffset         = 72
)

func isRestartFile(name string) bool { return name == restartMarkerName || name == restartStageName }

var errMarkerNotReserved = errors.New("restart marker storage is not reserved")

// The new name is visible but may not survive a crash. Only this outcome
// needs a compensating publication. Every preceding step changes staging alone.
var errRestartExchangeNotSynced = errors.New("the exchanged restart record could not be synced to its directory")

// unknownRestartVersionError reports an intact restart record carrying a
// checksum-valid header whose magic differs from restartMagic (for example,
// an older ZGR1 record or a future ZGR3 record). Consumers log at WARN and
// cold-start; reservation replaces the pair cold.
type unknownRestartVersionError struct {
	path    string
	version string
}

func (e *unknownRestartVersionError) Error() string {
	var tb textbuf.Buffer
	return tb.Str(e.path).Str(": unknown restart record version ").Quoted(e.version).Str(": ").Str(ErrCorrupt.Error()).String()
}

func (e *unknownRestartVersionError) Unwrap() error { return ErrCorrupt }

type restartMarkerMode byte

const (
	markerCold restartMarkerMode = iota
	markerLocal
	markerPendingRestore
	markerRestored
)

// ZGR2 wire layout (4096 bytes fixed, big-endian):
//
//	[0:4]       magic ("ZGR2")
//	[4]         mode (0=cold, 1=local, 2=pending-restore, 3=restored)
//	[5:8]       reserved (zero)
//	[8:16]      sequence (uint64)
//	[16:24]     tree device identity (uint64)
//	[24:32]     tree inode identity (uint64)
//	[32:40]     router restart Unix timestamp (int64 seconds)
//	[40:72]     private recovery identity (SHA-256 digest)
//	[72:74]     default table (254) GR restart seconds (uint16, 0..4095)
//	[74:2074]   VRF tables 1000..1999 GR restart seconds (1000 x uint16, 0..4095)
//	[2074:4064] reserved (zero)
//	[4064:4096] SHA-256 checksum over bytes [0:4064]
type restartMarkerRecord struct {
	mode      restartMarkerMode
	sequence  uint64
	tree      nodeIdentity
	restartAt int64
	recovery  [sha256.Size]byte
	tables    [restartTableSlots]uint16
}

func restartTableSlot(tableID uint32) (int, bool) {
	if tableID == networkinstance.DefaultTableID {
		return 0, true
	}
	if iprule.VRFTables.Contains(tableID) {
		return 1 + int(tableID-iprule.VRFTables.First), true
	}
	return 0, false
}

func restartSlotTableID(slot int) uint32 {
	if slot == 0 {
		return networkinstance.DefaultTableID
	}
	return iprule.VRFTables.First + uint32(slot-1)
}

// Marker files are always written at their full reserved size. The checksum
// covers the entire payload including its version and reserved bytes.
func (r *restartMarkerRecord) encode() [restartRecordSize]byte {
	var data [restartRecordSize]byte
	copy(data[:4], restartMagic)
	data[4] = byte(r.mode)
	binary.BigEndian.PutUint64(data[8:16], r.sequence)
	binary.BigEndian.PutUint64(data[16:24], r.tree.Device)
	binary.BigEndian.PutUint64(data[24:32], r.tree.Inode)
	binary.BigEndian.PutUint64(data[32:40], uint64(r.restartAt))
	copy(data[40:72], r.recovery[:])
	for i := range restartTableSlots {
		off := restartTablesOffset + i*2
		binary.BigEndian.PutUint16(data[off:off+2], r.tables[i])
	}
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
	if !bytes.Equal(sum[:], data[restartSumOffset:]) {
		return r, fmt.Errorf("%s: invalid restart record checksum: %w", file.Name(), ErrCorrupt)
	}
	magic := string(data[:4])
	if magic != restartMagic {
		return r, &unknownRestartVersionError{path: file.Name(), version: magic}
	}
	r.mode = restartMarkerMode(data[4])
	r.sequence = binary.BigEndian.Uint64(data[8:16])
	r.tree = nodeIdentity{Device: binary.BigEndian.Uint64(data[16:24]), Inode: binary.BigEndian.Uint64(data[24:32])}
	r.restartAt = int64(binary.BigEndian.Uint64(data[32:40]))
	copy(r.recovery[:], data[40:72])
	for i := range restartTableSlots {
		off := restartTablesOffset + i*2
		r.tables[i] = binary.BigEndian.Uint16(data[off : off+2])
	}
	if !r.valid() {
		return restartMarkerRecord{}, fmt.Errorf("%s: invalid restart record state: %w", file.Name(), ErrCorrupt)
	}
	return r, nil
}

func (r *restartMarkerRecord) hasAnyTable() bool {
	for i := range restartTableSlots {
		if r.tables[i] != 0 {
			return true
		}
	}
	return false
}

func (r *restartMarkerRecord) validTables() bool {
	for i := range restartTableSlots {
		if r.tables[i] > MaxGRRestartSeconds {
			return false
		}
	}
	return true
}

func (r *restartMarkerRecord) valid() bool {
	if !r.validTables() {
		return false
	}
	switch r.mode {
	case markerCold:
		if r.restartAt != 0 {
			return false
		}
		if r.recovery != [sha256.Size]byte{} {
			return false
		}
		if r.tree != (nodeIdentity{}) {
			return false
		}
		return !r.hasAnyTable()
	case markerLocal:
		if r.tree.Inode == 0 {
			return false
		}
		if r.recovery != [sha256.Size]byte{} {
			return false
		}
		return r.validTimestamp()
	case markerPendingRestore, markerRestored:
		if r.tree.Inode == 0 {
			return false
		}
		if r.recovery == [sha256.Size]byte{} {
			return false
		}
		return r.validTimestamp()
	default:
		return false
	}
}

func (r *restartMarkerRecord) validTimestamp() bool {
	if r.restartAt > 0 {
		return true
	}
	if r.restartAt < 0 {
		return false
	}
	return r.hasAnyTable()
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
	initial := (&restartMarkerRecord{}).encode()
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

func publishRestartFile(t *treeEncoding, record *restartMarkerRecord) error {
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
	return publishRestartFile(t, &restartMarkerRecord{})
}
