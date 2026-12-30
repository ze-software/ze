// Design: docs/architecture/storage-backends.md -- private, bounded restart record.
// Related: restart_routes.go -- the retained-routes file that a record names.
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
	restartRecordSize = 8192
	restartMagic      = "ZGR3"
	restartSumOffset  = restartRecordSize - sha256.Size

	// A record of any version opens with its magic and ends with a SHA-256
	// digest of the bytes before it. restartForeignMax bounds the read of a
	// record whose version, and so whose size, this binary does not know.
	restartForeignMin = len(restartMagic) + sha256.Size
	restartForeignMax = 64 * 1024

	// MaxRestartWindowSeconds is the longest restart window of a route table:
	// the largest RFC 4724 Restart Time (12 bits) followed by the largest
	// RFC 9494 Long-Lived Stale Time (24 bits).
	MaxRestartWindowSeconds uint32 = (1<<12 - 1) + (1<<24 - 1)

	restartVRFTableFirst uint32 = 1000
	restartVRFTableLast  uint32 = 1999
	restartTableSlots           = 1 + int(restartVRFTableLast-restartVRFTableFirst+1) // table 254 + 1000..1999
	restartTablesOffset         = 72
	restartDigestOffset         = restartTablesOffset + restartTableSlots*4
	restartLengthOffset         = restartDigestOffset + sha256.Size
)

func isRestartFile(name string) bool {
	switch name {
	case restartMarkerName, restartStageName, restartRoutesName:
		return true
	}
	return false
}

var errMarkerNotReserved = errors.New("restart marker storage is not reserved")

// The new name is visible but may not survive a crash. Only this outcome
// needs a compensating publication. Every preceding step changes staging alone.
var errRestartExchangeNotSynced = errors.New("the exchanged restart record could not be synced to its directory")

// unknownRestartVersionError reports an intact restart record carrying a
// checksum-valid header whose magic differs from restartMagic (for example,
// an older ZGR2 record or a future ZGR4 record). Consumers log at WARN and
// cold-start; reservation replaces the pair with a running one.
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
	// markerRunning says that BGP ran with graceful restart on this database. It
	// carries no window and no routes, so it can grant nothing.
	markerRunning
)

// ZGR3 wire layout (8192 bytes fixed, big-endian):
//
//	[0:4]       magic ("ZGR3")
//	[4]         mode (0=cold, 1=local, 2=pending-restore, 3=restored, 4=running)
//	[5:8]       reserved (zero)
//	[8:16]      sequence (uint64)
//	[16:24]     tree device identity (uint64)
//	[24:32]     tree inode identity (uint64)
//	[32:40]     router restart Unix timestamp (int64 seconds)
//	[40:72]     private recovery identity (SHA-256 digest)
//	[72:76]     default table (254) restart window seconds (uint32, 0..16781310)
//	[76:4076]   VRF tables 1000..1999 restart window seconds (1000 x uint32)
//	[4076:4108] SHA-256 digest of the retained-routes file (zero: no file)
//	[4108:4116] length of the retained-routes file (uint64, zero: no file)
//	[4116:8160] reserved (zero)
//	[8160:8192] SHA-256 checksum over bytes [0:8160]
type restartMarkerRecord struct {
	mode      restartMarkerMode
	sequence  uint64
	tree      nodeIdentity
	restartAt int64
	recovery  [sha256.Size]byte
	tables    [restartTableSlots]uint32
	// The identity of the retained-routes file. Both fields are zero when the
	// record names no file (validRoutes).
	routesDigest [sha256.Size]byte
	routesLength uint64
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
		off := restartTablesOffset + i*4
		binary.BigEndian.PutUint32(data[off:off+4], r.tables[i])
	}
	copy(data[restartDigestOffset:restartLengthOffset], r.routesDigest[:])
	binary.BigEndian.PutUint64(data[restartLengthOffset:restartLengthOffset+8], r.routesLength)
	sum := sha256.Sum256(data[:restartSumOffset])
	copy(data[restartSumOffset:], sum[:])
	return data
}

// readRestartRecord judges the version before the size, because each version
// has a size of its own: an intact record of another version is reported as
// that, and not as damage.
func readRestartRecord(file *os.File, stat *unix.Stat_t) (restartMarkerRecord, error) {
	var r restartMarkerRecord
	if stat.Size < int64(restartForeignMin) {
		return r, restartSizeError(file.Name())
	}
	if stat.Size > restartForeignMax {
		return r, restartSizeError(file.Name())
	}
	data := make([]byte, stat.Size)
	if _, err := io.ReadFull(file, data); err != nil {
		return r, err
	}
	sumOffset := len(data) - sha256.Size
	sum := sha256.Sum256(data[:sumOffset])
	intact := bytes.Equal(sum[:], data[sumOffset:])
	magic := string(data[:len(restartMagic)])
	if magic != restartMagic {
		if intact {
			return r, &unknownRestartVersionError{path: file.Name(), version: magic}
		}
		return r, restartChecksumError(file.Name())
	}
	if err := checkRestartAllocation(file.Name(), stat); err != nil {
		return r, err
	}
	if !intact {
		return r, restartChecksumError(file.Name())
	}
	r.mode = restartMarkerMode(data[4])
	r.sequence = binary.BigEndian.Uint64(data[8:16])
	r.tree = nodeIdentity{Device: binary.BigEndian.Uint64(data[16:24]), Inode: binary.BigEndian.Uint64(data[24:32])}
	r.restartAt = int64(binary.BigEndian.Uint64(data[32:40]))
	copy(r.recovery[:], data[40:72])
	for i := range restartTableSlots {
		off := restartTablesOffset + i*4
		r.tables[i] = binary.BigEndian.Uint32(data[off : off+4])
	}
	copy(r.routesDigest[:], data[restartDigestOffset:restartLengthOffset])
	r.routesLength = binary.BigEndian.Uint64(data[restartLengthOffset : restartLengthOffset+8])
	if !r.valid() {
		return restartMarkerRecord{}, fmt.Errorf("%s: invalid restart record state: %w", file.Name(), ErrCorrupt)
	}
	return r, nil
}

func restartChecksumError(path string) error {
	return fmt.Errorf("%s: invalid restart record checksum: %w", path, ErrCorrupt)
}

func restartSizeError(path string) error {
	return fmt.Errorf("%s: restart record has the wrong size: %w", path, ErrCorrupt)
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
		if r.tables[i] > MaxRestartWindowSeconds {
			return false
		}
	}
	return true
}

func (r *restartMarkerRecord) valid() bool {
	if !r.validTables() {
		return false
	}
	if !r.validRoutes() {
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
		if r.namesRoutes() {
			return false
		}
		return !r.hasAnyTable()
	case markerRunning:
		if r.tree.Inode == 0 {
			return false
		}
		if r.restartAt != 0 {
			return false
		}
		if r.recovery != [sha256.Size]byte{} {
			return false
		}
		if r.namesRoutes() {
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

// openRestartFile opens one private restart file of this owner. It checks the
// type, the mode, the owner and the links, and leaves the size to the caller.
func openRestartFile(parent *os.File, name string, flags int) (*os.File, *unix.Stat_t, error) {
	path := filepath.Join(parent.Name(), name)
	fd, err := unix.Openat(int(parent.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, &os.PathError{Op: "open restart record", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(fd), path)
	if err := secureNode(file, false); err != nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	stat := new(unix.Stat_t)
	if err := unix.Fstat(fd, stat); err != nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	if stat.Nlink != 1 {
		return nil, nil, errors.Join(fmt.Errorf("%s: restart record has more than one link: %w", path, ErrPermissions), file.Close())
	}
	return file, stat, nil
}

// checkRestartAllocation proves that a publication into this inode needs no
// new block, so a full disk cannot refuse it.
func checkRestartAllocation(path string, stat *unix.Stat_t) error {
	if stat.Size != restartRecordSize {
		return restartSizeError(path)
	}
	if stat.Blocks < restartRecordSize/512 {
		return fmt.Errorf("%s: the restart file has insufficient allocated blocks: %w", path, ErrCorrupt)
	}
	return nil
}

func openRestartRecord(parent *os.File, name string, flags int) (*os.File, error) {
	file, stat, err := openRestartFile(parent, name, flags)
	if err != nil {
		return nil, err
	}
	if err := checkRestartAllocation(file.Name(), stat); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func readNamedRestartRecord(parent *os.File, name string) (restartMarkerRecord, error) {
	file, stat, err := openRestartFile(parent, name, unix.O_RDONLY)
	if err != nil {
		return restartMarkerRecord{}, err
	}
	record, err := readRestartRecord(file, stat)
	return record, errors.Join(err, file.Close())
}

// readActiveRestart reads the record of the active name, the only one that says
// anything about the last run. It does not look at the staging inode.
func readActiveRestart(parent *os.File) (restartMarkerRecord, error) {
	active, err := readNamedRestartRecord(parent, restartMarkerName)
	if errors.Is(err, fs.ErrNotExist) {
		return restartMarkerRecord{}, errMarkerNotReserved
	}
	return active, err
}

// readRestartPair reads the active record, and verifies that the private staging
// inode can still receive the next publication, without reading its bytes.
func readRestartPair(parent *os.File) (restartMarkerRecord, error) {
	active, err := readActiveRestart(parent)
	if err != nil {
		return restartMarkerRecord{}, err
	}
	stage, err := openRestartRecord(parent, restartStageName, unix.O_RDWR)
	if err != nil {
		return restartMarkerRecord{}, err
	}
	return active, stage.Close()
}

// reserveRestartFiles leaves an intact pair alone, whatever its mode: it can hold
// a planned restart that is still to be used. A missing or damaged pair is
// created running, because its caller runs BGP with graceful restart.
func reserveRestartFiles(t *treeEncoding) error {
	record, err := readRestartPair(t.folder)
	if err == nil {
		// A planned restart that is still to be used keeps its routes.
		if !record.namesRoutes() {
			if err := removeRestartRoutes(t); err != nil {
				return err
			}
		}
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
	// names durably before provisioning the complete new pair.
	running, err := runningRestart(t)
	if err != nil {
		return err
	}
	if err := discardRestartFiles(t.folder); err != nil {
		return err
	}
	initial := running.encode()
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

// runningRestart answers the record that says BGP ran with graceful restart on
// this database tree.
func runningRestart(t *treeEncoding) (restartMarkerRecord, error) {
	root, err := recoveryIdentity(t.root)
	if err != nil {
		return restartMarkerRecord{}, err
	}
	return restartMarkerRecord{mode: markerRunning, tree: root}, nil
}

// publishRunning replaces the record with a running one. durable says that the
// disk holds it, which can be true beside an error: when the first exchange could
// not be synced, a second publication that is synced settles what the disk holds,
// and the caller still learns of the failure.
func publishRunning(t *treeEncoding) (durable bool, err error) {
	record, err := runningRestart(t)
	if err != nil {
		return false, err
	}
	err = publishRestartFile(t, &record)
	if !errors.Is(err, errRestartExchangeNotSynced) {
		return err == nil, err
	}
	if again := publishRestartFile(t, &record); again != nil {
		return false, errors.Join(err, fmt.Errorf("restart marker durability is indeterminate: %w", again))
	}
	return true, err
}
