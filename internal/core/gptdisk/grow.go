// Design: docs/architecture/appliance/on-device-installer.md -- extending the table of an installed disk
// Overview: gptdisk.go -- the table this file extends, and its validation

package gptdisk

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

// blockSectors is the persistent partition's filesystem block, 4096 bytes, in
// sectors. The grown partition is a whole number of blocks, so the filesystem
// resized to it fills it.
const blockSectors = 4096 / SectorBytes

// ErrUnsupportedDisk is what Grow answers, wrapped with the reason, for a
// disk whose table it must not guess about. Nothing was written.
var ErrUnsupportedDisk = errors.New("the partition table of this disk cannot be extended")

// Disk is the device or image file whose table Grow extends.
type Disk interface {
	io.ReaderAt
	io.WriterAt
	// Sync flushes what was written to stable storage. Grow calls it after
	// each of its steps, and after the header it writes again before them, so
	// no step reaches the disk before what it rests on.
	Sync() error
}

// Geometry is what the caller read from the device before it calls Grow.
type Geometry struct {
	// DiskBytes is the size of the whole disk.
	DiskBytes uint64
	// SectorBytes is the logical sector size of the disk.
	SectorBytes uint32
}

// Growth is what Grow did to the partition.
type Growth struct {
	// Partition is the number of the partition Grow extended.
	Partition int
	// PartitionOffsetBytes is where the partition starts. Grow never moves it.
	PartitionOffsetBytes uint64
	// PartitionBytesBefore is the size of the partition as Grow found it.
	PartitionBytesBefore uint64
	// PartitionBytesAfter is its size when Grow returned: a whole number of
	// 4096-byte blocks when Grow extended it, and PartitionBytesBefore when
	// it did not.
	PartitionBytesAfter uint64
	// Written says Grow wrote the table: it extended it, or it finished the
	// rewrite an earlier run was stopped in, which can leave the partition
	// the size Grow found. It is false when the table already described the
	// whole disk, and then no sector was written.
	Written bool
}

// Grow extends the table of disk so that partition (1-based GPT entry number)
// ends at the disk's last usable sector, lowered to a whole number of
// 4096-byte blocks. The caller names the entry: PersistentPartition (4) after
// a whole image, or the partition mounted on the persistent mount point on a
// relocated device.
//
// It writes the table in five steps and syncs each before the next:
//
//  1. the backup entries and header, in the disk's last sectors
//  2. the primary header, with the grown fields, naming the backup's entries
//  3. the primary's own entries, at sector 2
//  4. the primary header again, naming sector 2
//  5. zeros over the backup copy the image carried
//
// Before step 1 it writes the primary header it read once more and syncs it,
// because a read does not show whether an earlier run's step 4 reached the
// disk.
//
// The kernel reads the backup only through a primary that passed its
// checksums, and reads a primary's entries wherever its header names them
// (the rows on find_valid_gpt and is_gpt_valid in "Facts" of the page above).
// So the primary's own entries are never written while the header names them,
// and each change of what the header says is one write of one sector. A run
// stopped after any sector therefore leaves a primary the kernel reads: the
// old partition before step 2, the grown one from it on. A disk that tears a
// single sector write is the one case this order does not cover.
//
// A primary stopped between steps 2 and 4 is the one Parse marks
// RewriteInProgress. Grow finishes it with steps 2 to 4, then extends the
// table further if the disk was enlarged since. It writes step 2 again because
// a read does not show whether the stopped run's write reached the disk. Step
// 5 of the stopped run is not made up for: the primary no longer names the
// image's backup copy, which lies inside the grown partition, where no reader
// of the table looks.
//
// Everything else stays byte for byte: the MBR, the disk GUID, every
// partition GUID, type and name, every earlier entry and the partition's
// first sector. A table that already describes the whole disk gets no write,
// so a second call writes nothing. The partition never shrinks.
//
// It refuses, before any write, a logical sector size that is not 512, a
// table Parse refuses (a failed checksum, a table larger than the disk), a
// primary whose own entries are not at sector 2, a partition number that is
// not positive, a table without that partition, and a partition that is not
// the last partition.
func Grow(disk Disk, geometry Geometry, partition int) (Growth, error) {
	if geometry.SectorBytes != SectorBytes {
		return Growth{}, fmt.Errorf("%w: its logical sector size is %d bytes, and the appliance's table is written in %d-byte sectors",
			ErrUnsupportedDisk, geometry.SectorBytes, SectorBytes)
	}
	table, err := Parse(disk, geometry.DiskBytes)
	if err != nil {
		return Growth{}, err
	}
	plan, err := planGrowth(table, partition)
	if err != nil {
		return Growth{}, err
	}
	finished := table.RewriteInProgress
	if finished {
		if err := finishRewrite(disk, table); err != nil {
			return Growth{}, fmt.Errorf("finish the partition table rewrite an earlier run left: %w", err)
		}
		if table, err = Parse(disk, geometry.DiskBytes); err != nil {
			return Growth{}, fmt.Errorf("read the finished partition table back: %w", err)
		}
		if plan, err = planGrowth(table, partition); err != nil {
			return Growth{}, err
		}
	}
	if plan.write {
		if err := plan.apply(disk, table); err != nil {
			return Growth{}, err
		}
	}
	plan.growth.Written = finished || plan.write
	return plan.growth, nil
}

// IsPartitionGrown reports whether partition already fills the disk described
// by table, sharing planGrowth with Grow. It returns false when a rewrite is
// still in progress or when Grow would write the table.
func IsPartitionGrown(table Table, partition int) (bool, error) {
	plan, err := planGrowth(table, partition)
	if err != nil {
		return false, err
	}
	if table.RewriteInProgress {
		return false, nil
	}
	if plan.write {
		return false, nil
	}
	return true, nil
}

// RewritePrimaryFromBackup repairs a refused primary header by writing steps 2
// to 4 of Grow alone from a validated backup table at the end of the disk,
// syncing each step. It never writes a backup sector or a partition sector, and
// Grow itself still refuses a torn primary.
func RewritePrimaryFromBackup(disk Disk, geometry Geometry) error {
	if geometry.SectorBytes != SectorBytes {
		return fmt.Errorf("%w: its logical sector size is %d bytes, and the appliance's table is written in %d-byte sectors",
			ErrUnsupportedDisk, geometry.SectorBytes, SectorBytes)
	}
	if geometry.DiskBytes%SectorBytes != 0 {
		return fmt.Errorf("%w: the disk is %d bytes, not a whole number of %d-byte sectors",
			ErrInvalidTable, geometry.DiskBytes, SectorBytes)
	}
	diskSectors := geometry.DiskBytes / SectorBytes
	if diskSectors <= headerLBA {
		return fmt.Errorf("%w: the disk holds %d sectors, too few for a GPT header",
			ErrInvalidTable, diskSectors)
	}
	diskLast := diskSectors - 1
	backup, err := parseAt(disk, geometry.DiskBytes, diskLast)
	if err != nil {
		return err
	}
	if backup.AlternateLBA != headerLBA {
		return fmt.Errorf("%w: the backup header names sector %d as its primary, not sector %d",
			ErrInvalidTable, backup.AlternateLBA, headerLBA)
	}
	if primaryEntriesLBA+backup.entrySectors() > backup.FirstUsableLBA {
		return fmt.Errorf("%w: the primary entry array at sector %d runs into the first usable sector %d",
			ErrInvalidTable, primaryEntriesLBA, backup.FirstUsableLBA)
	}
	if backup.entriesLBA != backup.LastUsableLBA+1 {
		return fmt.Errorf("%w: the backup entry array starts at sector %d, not right after the last usable sector %d",
			ErrInvalidTable, backup.entriesLBA, backup.LastUsableLBA)
	}
	copies := copiesOf(backup)
	copies.backupLBA = diskLast
	if err := copies.writePrimaryHeader(disk, backup.entriesLBA); err != nil {
		return err
	}
	return copies.writePrimaryEntries(disk)
}

// PrimaryCopy answers what a disk whose backup table is backup holds from sector
// 1 when its primary table is whole: the header, then the entry array, as
// RewritePrimaryFromBackup writes them. backup MUST be a table that Judge read
// from the backup copy.
func PrimaryCopy(backup Table) []byte {
	copies := copiesOf(backup)
	copies.backupLBA = backup.DiskSectors - 1
	return append(copies.header(headerLBA, copies.backupLBA, primaryEntriesLBA), copies.entries...)
}

// finishRewrite is steps 2 to 4 on a table that Parse marked
// RewriteInProgress.
//
// The stopped run's step 2 may be in the kernel's cache and not on the disk, so
// the same header is written again and synced before step 3. A sync alone is not
// enough: after one that failed, the next may succeed without the data.
//
// The header names table.entriesLBA, the sector the entries were read from.
// backupEntriesLBA counts back from the backup header, and Parse accepts a gap
// between that header and its entries.
func finishRewrite(disk Disk, table Table) error {
	copies := copiesOf(table)
	if err := copies.writePrimaryHeader(disk, table.entriesLBA); err != nil {
		return err
	}
	return copies.writePrimaryEntries(disk)
}

// growthPlan is the grown table's numbers, computed before any write.
type growthPlan struct {
	growth     Growth
	write      bool
	partition  Entry
	lastLBA    uint64 // the partition's new last sector
	diskLast   uint64 // the disk's last sector: the new backup header
	lastUsable uint64 // the new last usable sector
}

func planGrowth(table Table, partition int) (growthPlan, error) {
	if partition <= 0 {
		return growthPlan{}, fmt.Errorf("%w: partition number %d is not positive", ErrUnsupportedDisk, partition)
	}
	if !table.RewriteInProgress {
		// Step 3 writes the primary's entries at sector 2. A table that keeps
		// them elsewhere left those sectors to something else, such as a boot
		// loader, so they are not this code's to write.
		if table.entriesLBA != primaryEntriesLBA {
			return growthPlan{}, fmt.Errorf("%w: its primary entry array is at sector %d, and the appliance's table keeps it at sector %d",
				ErrUnsupportedDisk, table.entriesLBA, primaryEntriesLBA)
		}
	}
	target, ok := table.Partition(partition)
	if !ok {
		return growthPlan{}, fmt.Errorf("%w: it has no partition %d", ErrUnsupportedDisk, partition)
	}
	for _, entry := range table.Entries {
		if entry.Number != partition && entry.LastLBA >= target.FirstLBA {
			return growthPlan{}, fmt.Errorf("%w: partition %d lies after partition %d, so partition %d is not the last partition",
				ErrUnsupportedDisk, entry.Number, partition, partition)
		}
	}
	plan := growthPlan{partition: target, diskLast: table.DiskSectors - 1}
	// Parse bounded the alternate header by the disk and the backup entries
	// by the old last usable sector, so this is at least the old one.
	plan.lastUsable = plan.diskLast - table.entrySectors() - 1
	plan.lastLBA = target.LastLBA
	if whole := (plan.lastUsable - target.FirstLBA + 1) / blockSectors * blockSectors; whole > 0 {
		plan.lastLBA = max(target.LastLBA, target.FirstLBA+whole-1)
	}
	plan.growth = Growth{
		Partition:            partition,
		PartitionOffsetBytes: target.OffsetBytes(),
		PartitionBytesBefore: target.SizeBytes(),
		PartitionBytesAfter:  (plan.lastLBA - target.FirstLBA + 1) * SectorBytes,
	}
	described := table.AlternateLBA == plan.diskLast && table.LastUsableLBA == plan.lastUsable
	plan.write = !described || plan.lastLBA != target.LastLBA
	return plan, nil
}

// apply writes the grown table in the five steps of Grow.
//
// Before step 1 it writes the primary header again as it was read, and syncs
// it. An earlier run whose step 4 was not synced, or whose sync failed, leaves
// a primary that reads as finished, while the header on the disk may still name
// the backup's entries. On a disk enlarged since by a few sectors, step 1
// writes over those entries. finishRewrite says why a sync alone is not enough.
func (plan growthPlan) apply(disk Disk, table Table) error {
	copies := copiesOf(table)
	if err := copies.writePrimaryHeader(disk, table.entriesLBA); err != nil {
		return fmt.Errorf("make the partition table durable before it is extended: %w", err)
	}
	copies.backupLBA = plan.diskLast
	copies.lastUsable = plan.lastUsable
	at := (plan.partition.Number - 1) * entryBytes
	binary.LittleEndian.PutUint64(copies.entries[at+40:at+48], plan.lastLBA)

	if err := copies.writeBackup(disk); err != nil {
		return err
	}
	if err := copies.writePrimary(disk); err != nil {
		return err
	}
	return plan.clearStaleBackup(disk, table, copies.backupEntriesLBA())
}

// clearStaleBackup is step 5. It zeroes the backup copy at the place the old
// primary pointed to, which now lies inside the grown partition, beyond its
// filesystem. A sector the new backup copy took is left alone: on a disk a
// few sectors larger than the table, the two copies overlap.
func (plan growthPlan) clearStaleBackup(disk Disk, table Table, backupEntries uint64) error {
	return clearStaleBackupRange(disk, table.AlternateLBA, plan.diskLast, table.entrySectors(), backupEntries)
}

func clearStaleBackupRange(disk Disk, oldAlternateLBA, newDiskLast, entrySectors, newBackupEntries uint64) error {
	if oldAlternateLBA == newDiskLast {
		return nil
	}
	first := oldAlternateLBA - entrySectors
	last := min(oldAlternateLBA, newBackupEntries-1)
	if last < first {
		return nil
	}
	if err := writeSectors(disk, first, make([]byte, (last-first+1)*SectorBytes)); err != nil {
		return fmt.Errorf("clear the stale backup partition table: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync the cleared backup partition table: %w", err)
	}
	return nil
}

// tableCopies is the content both copies of one table hold, and where its
// backup header goes. Its methods are steps 1 to 4 of Grow, each ending with a
// sync.
type tableCopies struct {
	original   []byte // the primary header as read, for the fields no step changes
	entries    []byte // the entry array, padded to whole sectors
	arrayBytes int    // the length of the array the header's checksum covers
	lastUsable uint64
	backupLBA  uint64 // the backup header's sector, right after the backup entries
}

// copiesOf answers the copies of table as it was read. The entries are the
// caller's to change.
func copiesOf(table Table) tableCopies {
	copies := tableCopies{
		original:   table.header,
		entries:    make([]byte, table.entrySectors()*SectorBytes),
		arrayBytes: len(table.entries),
		lastUsable: table.LastUsableLBA,
		backupLBA:  table.AlternateLBA,
	}
	copy(copies.entries, table.entries)
	return copies
}

// backupEntriesLBA is where the backup entries start.
func (copies tableCopies) backupEntriesLBA() uint64 {
	return copies.backupLBA - uint64(len(copies.entries)/SectorBytes)
}

// writeBackup is step 1.
func (copies tableCopies) writeBackup(disk Disk) error {
	if err := writeSectors(disk, copies.backupEntriesLBA(), copies.entries); err != nil {
		return fmt.Errorf("write the backup partition entries: %w", err)
	}
	if err := writeSectors(disk, copies.backupLBA, copies.header(copies.backupLBA, headerLBA, copies.backupEntriesLBA())); err != nil {
		return fmt.Errorf("write the backup partition table header: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync the backup partition table: %w", err)
	}
	return nil
}

// writePrimary is steps 2 to 4. It MUST be called after writeBackup: from
// step 2 on the primary is read through the backup's entries.
func (copies tableCopies) writePrimary(disk Disk) error {
	if err := copies.writePrimaryHeader(disk, copies.backupEntriesLBA()); err != nil {
		return err
	}
	return copies.writePrimaryEntries(disk)
}

// writePrimaryEntries is steps 3 and 4. It MUST be called only after a primary
// header that names the backup's entries was written and synced.
func (copies tableCopies) writePrimaryEntries(disk Disk) error {
	if err := writeSectors(disk, primaryEntriesLBA, copies.entries); err != nil {
		return fmt.Errorf("write the primary partition entries: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync the primary partition entries: %w", err)
	}
	return copies.writePrimaryHeader(disk, primaryEntriesLBA)
}

// writePrimaryHeader writes the one sector that names the entries the kernel
// reads.
func (copies tableCopies) writePrimaryHeader(disk Disk, entriesLBA uint64) error {
	if err := writeSectors(disk, headerLBA, copies.header(headerLBA, copies.backupLBA, entriesLBA)); err != nil {
		return fmt.Errorf("write the primary partition table header: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync the primary partition table header: %w", err)
	}
	return nil
}

// header answers a header sector built from the primary as read, with the
// fields a copy at myLBA changes and both checksums.
func (copies tableCopies) header(myLBA, alternateLBA, entriesLBA uint64) []byte {
	sector := make([]byte, SectorBytes)
	copy(sector, copies.original)
	binary.LittleEndian.PutUint64(sector[24:32], myLBA)
	binary.LittleEndian.PutUint64(sector[32:40], alternateLBA)
	binary.LittleEndian.PutUint64(sector[48:56], copies.lastUsable)
	binary.LittleEndian.PutUint64(sector[72:80], entriesLBA)
	binary.LittleEndian.PutUint32(sector[88:92], crc32.ChecksumIEEE(copies.entries[:copies.arrayBytes]))
	binary.LittleEndian.PutUint32(sector[16:20], headerChecksum(sector))
	return sector
}

func writeSectors(disk io.WriterAt, lba uint64, data []byte) error {
	_, err := disk.WriteAt(data, int64(lba*SectorBytes)) //nolint:gosec // lba is below the disk's sector count, which Parse read from a size in bytes
	return err
}
