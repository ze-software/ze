// Design: docs/architecture/appliance/on-device-installer.md -- extending the table of an installed disk

package gptdisk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gokrazy/tools/packer"

	"github.com/ze-software/ze/internal/test/gptfixture"
)

// geometry is a 512-byte-sector disk of diskBytes.
func geometry(diskBytes uint64) Geometry {
	return Geometry{DiskBytes: diskBytes, SectorBytes: SectorBytes}
}

// requireUnchangedOutsideEntryFour fails unless the MBR, the header fields
// Grow keeps and every entry byte but entry 4's last sector equal before.
func requireUnchangedOutsideEntryFour(t *testing.T, before, after []byte) {
	t.Helper()
	if !bytes.Equal(before[:SectorBytes], after[:SectorBytes]) {
		t.Error("the MBR changed")
	}
	header := [][2]int{{0, 16}, {20, 24}, {40, 48}, {56, 88}, {92, SectorBytes}}
	for _, span := range header {
		if !bytes.Equal(before[SectorBytes+span[0]:SectorBytes+span[1]], after[SectorBytes+span[0]:SectorBytes+span[1]]) {
			t.Errorf("primary header bytes %d..%d changed", span[0], span[1])
		}
	}
	entries := 2 * SectorBytes
	four := entries + 3*entryBytes
	if !bytes.Equal(before[entries:four+40], after[entries:four+40]) {
		t.Error("entries 1 to 3, or entry 4's type, GUID or first sector, changed")
	}
	if !bytes.Equal(before[four+48:entries+128*entryBytes], after[four+48:entries+128*entryBytes]) {
		t.Error("entry 4's attributes or name, or a later entry, changed")
	}
}

// VALIDATES: on the table the gokrazy packer wrote for a 2 GiB image, on a
// disk of 3 GiB and seven sectors, Grow extends partition 4 to the last
// usable sector lowered to whole 4096-byte blocks, moves the backup to the
// disk's last sector, keeps both copies valid and equal, and changes no other
// byte of the table (AC-1's table).
// PREVENTS: a grown table the kernel or firmware reads differently from the
// image's, or a partition the resized filesystem cannot fill exactly.
func TestGrowExtendsFourthPartition(t *testing.T) {
	const imageBytes = 2 << 30
	const diskBytes = 3<<30 + 7*SectorBytes
	file, err := os.Create(filepath.Join(t.TempDir(), "disk.img"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // a test file
	pack := packer.Pack{UseGPT: true, UseGPTPartuuid: true, Partuuid: 0x2a, FirstPartitionOffsetSectors: 8192}
	if err := pack.Partition(file, imageBytes); err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(diskBytes); err != nil {
		t.Fatal(err)
	}
	before := make([]byte, 34*SectorBytes)
	if _, err := file.ReadAt(before, 0); err != nil {
		t.Fatal(err)
	}
	old, err := Parse(file, diskBytes)
	if err != nil {
		t.Fatal(err)
	}
	oldFour, _ := old.Partition(PersistentPartition)

	growth, err := Grow(file, geometry(diskBytes))
	if err != nil {
		t.Fatalf("Grow: %v", err)
	}
	const diskLast = diskBytes/SectorBytes - 1
	const lastUsable = diskLast - 33
	if !growth.Written || growth.PartitionBytesBefore != oldFour.SizeBytes() || growth.PartitionOffsetBytes != oldFour.OffsetBytes() {
		t.Fatalf("growth %+v, want written from %d bytes at %d", growth, oldFour.SizeBytes(), oldFour.OffsetBytes())
	}
	if growth.PartitionBytesAfter%4096 != 0 || growth.PartitionBytesAfter <= growth.PartitionBytesBefore {
		t.Fatalf("grown partition is %d bytes: not a whole number of 4096-byte blocks, or not larger", growth.PartitionBytesAfter)
	}
	primary, err := Parse(file, diskBytes)
	if err != nil {
		t.Fatalf("the grown primary does not parse: %v", err)
	}
	backup, err := parseAt(file, diskBytes, diskLast)
	if err != nil {
		t.Fatalf("the grown backup at the last sector does not parse: %v", err)
	}
	four, _ := primary.Partition(PersistentPartition)
	if primary.AlternateLBA != diskLast || primary.LastUsableLBA != lastUsable || backup.LastUsableLBA != lastUsable {
		t.Fatalf("grown headers: alternate %d last usable %d and %d, want %d and %d", primary.AlternateLBA, primary.LastUsableLBA, backup.LastUsableLBA, diskLast, lastUsable)
	}
	if four.SizeBytes() != growth.PartitionBytesAfter || four.LastLBA > lastUsable || lastUsable-four.LastLBA >= blockSectors {
		t.Fatalf("grown entry 4 %+v: want %d bytes ending within one block of sector %d", four, growth.PartitionBytesAfter, lastUsable)
	}
	if !equalEntries(primary.Entries, backup.Entries) {
		t.Fatalf("the two copies differ: %+v and %+v", primary.Entries, backup.Entries)
	}
	after := make([]byte, 34*SectorBytes)
	if _, err := file.ReadAt(after, 0); err != nil {
		t.Fatal(err)
	}
	requireUnchangedOutsideEntryFour(t, before, after)
}

func equalEntries(left, right []Entry) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// VALIDATES: a second Grow writes nothing, and a disk the size of the image
// gets no write at all (AC-3).
// PREVENTS: a step repeated at every boot or command that rewrites a table
// with nothing to extend.
func TestGrowIsIdempotent(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	disk := grownImage(layout, 4096)
	if growth, err := Grow(disk, geometry(uint64(len(disk)))); err != nil || !growth.Written {
		t.Fatalf("first Grow = %+v, %v; want a write", growth, err)
	}
	grown := bytes.Clone(disk)
	counted := &stoppingDisk{inner: disk, budget: -1}
	growth, err := Grow(counted, geometry(uint64(len(disk))))
	if err != nil || growth.Written || growth.PartitionBytesAfter != growth.PartitionBytesBefore || counted.written != 0 {
		t.Fatalf("second Grow = %+v, %v, %d sectors written; want no write", growth, err, counted.written)
	}
	if !bytes.Equal(grown, disk) {
		t.Fatal("the second Grow changed the disk")
	}

	exact := &stoppingDisk{inner: memDisk(layout.Image()), budget: -1}
	growth, err = Grow(exact, geometry(layout.DiskSectors*SectorBytes))
	if err != nil || growth.Written || counted.written != 0 || exact.written != 0 {
		t.Fatalf("Grow on a disk the size of the image = %+v, %v, %d sectors written; want no write", growth, err, exact.written)
	}
	if growth.PartitionBytesAfter != (layout.Partitions[3].Last-layout.Partitions[3].First+1)*SectorBytes {
		t.Fatalf("Grow on a disk the size of the image answered %d bytes, not the partition's", growth.PartitionBytesAfter)
	}
}

// VALIDATES: the rewrite stopped after any sector it writes leaves a disk on
// which the primary itself is a valid table, as the kernel needs, and on which
// a reader that holds the primary's entries to their place before the first
// usable sector finds the same partitions in the backup. Partition 4 starts
// where it did and ends at its old or its new last sector, so the filesystem
// is whole, and a second Grow from that stop ends at the byte-for-byte table
// of a run that was never stopped, with the primary's entries at sector 2
// (AC-9, D-5).
// PREVENTS: a write order with an instant at which the kernel reads no
// partition, or a stop the next run cannot finish.
func TestGrowLeavesValidTableAtEveryWrite(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	old := layout.Partitions[3]
	fullDisk := grownImage(layout, 4096)
	full := &stoppingDisk{inner: fullDisk, budget: -1}
	growth, err := Grow(full, geometry(uint64(len(fullDisk))))
	if err != nil {
		t.Fatal(err)
	}
	newLast := old.First + growth.PartitionBytesAfter/SectorBytes - 1
	requirePartitions := func(budget int, copyName string, table Table) {
		t.Helper()
		four, ok := table.Partition(PersistentPartition)
		if !ok || four.FirstLBA != old.First || (four.LastLBA != old.Last && four.LastLBA != newLast) {
			t.Fatalf("stop after %d sectors: the %s copy holds partition 4 %+v, want sectors %d..%d or %d..%d",
				budget, copyName, four, old.First, old.Last, old.First, newLast)
		}
		for index := range 3 {
			entry, _ := table.Partition(index + 1)
			if entry.FirstLBA != layout.Partitions[index].First || entry.LastLBA != layout.Partitions[index].Last {
				t.Fatalf("stop after %d sectors: partition %d moved to %+v", budget, index+1, entry)
			}
		}
	}
	fallbacks := 0
	for budget := range full.written + 1 {
		disk := grownImage(layout, 4096)
		stopped := &stoppingDisk{inner: disk, budget: budget}
		_, err := Grow(stopped, geometry(uint64(len(disk))))
		if budget < full.written && !errors.Is(err, errStopped) {
			t.Fatalf("stop after %d sectors: Grow = %v, want the stop", budget, err)
		}
		primary, err := Parse(disk, uint64(len(disk)))
		if err != nil {
			t.Fatalf("stop after %d of %d sectors: the primary, the one copy the kernel reads, is refused: %v", budget, full.written, err)
		}
		requirePartitions(budget, "primary", primary)
		table, copyName, err := firmwareView(disk, uint64(len(disk)))
		if err != nil {
			t.Fatalf("stop after %d of %d sectors: no valid table: %v", budget, full.written, err)
		}
		if copyName == "backup" {
			fallbacks++
		}
		requirePartitions(budget, copyName, table)

		if _, err := Grow(disk, geometry(uint64(len(disk)))); err != nil {
			t.Fatalf("stop after %d sectors: the next Grow = %v", budget, err)
		}
		tableEnd := 34 * SectorBytes
		if !bytes.Equal(disk[:tableEnd], fullDisk[:tableEnd]) {
			t.Fatalf("stop after %d sectors: the next Grow left another primary than a run that was never stopped", budget)
		}
		backupStart := len(disk) - 33*SectorBytes
		if !bytes.Equal(disk[backupStart:], fullDisk[backupStart:]) {
			t.Fatalf("stop after %d sectors: the next Grow left another backup than a run that was never stopped", budget)
		}
	}
	// Between steps 2 and 4 the primary names the backup's entries: the header
	// alone, then each of the 32 sectors of its own array.
	if fallbacks != 33 {
		t.Fatalf("%d stops left a primary that names the backup's entries, want 33", fallbacks)
	}
}

// recordingDisk records the sectors written before each sync, so a test sees
// what one sync makes durable together.
type recordingDisk struct {
	memDisk
	open  [][2]uint64
	steps [][][2]uint64
}

func (disk *recordingDisk) WriteAt(data []byte, offset int64) (int, error) {
	first := uint64(offset) / SectorBytes //nolint:gosec // a test disk: never negative
	disk.open = append(disk.open, [2]uint64{first, first + uint64(len(data))/SectorBytes - 1})
	return disk.memDisk.WriteAt(data, offset)
}

func (disk *recordingDisk) Sync() error {
	disk.steps = append(disk.steps, disk.open)
	disk.open = nil
	return nil
}

// VALIDATES: Grow writes the primary header it read, then D-5's five steps, the
// sectors of each and nothing more, with a sync after each one.
// PREVENTS: two steps made durable by one sync. A disk may keep the writes
// between two syncs in any order, so the primary's entries could then reach it
// before the header that stopped naming them, which no test that stops after a
// sector shows.
func TestGrowSyncsEachOfItsFiveSteps(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	disk := &recordingDisk{memDisk: grownImage(layout, 4096)}
	if _, err := Grow(disk, geometry(uint64(len(disk.memDisk)))); err != nil {
		t.Fatal(err)
	}
	diskLast := uint64(len(disk.memDisk))/SectorBytes - 1
	imageLast := layout.DiskSectors - 1
	want := [][][2]uint64{
		{{1, 1}}, // the header as read
		{{diskLast - 32, diskLast - 1}, {diskLast, diskLast}},
		{{1, 1}},
		{{2, 33}},
		{{1, 1}},
		{{imageLast - 32, imageLast}},
	}
	if len(disk.open) != 0 {
		t.Errorf("sectors %v were written and never synced", disk.open)
	}
	if !slices.EqualFunc(disk.steps, want, slices.Equal) {
		t.Fatalf("sectors written before each sync: %v, want %v", disk.steps, want)
	}
}

// VALIDATES: after a run whose step 4 was written and whose sync failed, on a
// disk enlarged since by 8 sectors, Grow writes that header again, byte for
// byte, and syncs it before it writes step 1.
// PREVENTS: a step 1 that trusts the header it read. The one on the disk may
// still name the backup's entries, and the new backup lies over them, so a
// power cut could leave a primary whose entries fail their checksum. After a
// sync that failed, another sync may succeed without the data, so the header
// has to be written again.
func TestGrowSyncsAnEarlierRunBeforeItsFirstStep(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	image := grownImage(layout, 4096)
	// The header as read, 33 sectors of step 1, one of step 2, 32 of step 3 and
	// one of step 4: the disk takes the last header and refuses the sync after
	// it.
	const throughStepFour = 1 + 33 + 1 + 32 + 1
	if _, err := Grow(&stoppingDisk{inner: image, budget: throughStepFour}, geometry(uint64(len(image)))); !errors.Is(err, errStopped) {
		t.Fatalf("Grow = %v, want the stop", err)
	}
	stopped, err := Parse(image, uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	if stopped.RewriteInProgress {
		t.Fatalf("a stop after %d sectors left a rewrite in progress, want step 4 written", throughStepFour)
	}

	enlarged := slices.Concat(image, make([]byte, 8*SectorBytes))
	first := memDisk(bytes.Clone(enlarged))
	if _, err := Grow(&stoppingDisk{inner: first, budget: 1}, geometry(uint64(len(first)))); !errors.Is(err, errStopped) {
		t.Fatalf("Grow = %v, want the stop", err)
	}
	if !bytes.Equal(first, enlarged) {
		t.Error("the first sector Grow wrote is not the primary header as it was read")
	}

	disk := &recordingDisk{memDisk: enlarged}
	if _, err := Grow(disk, geometry(uint64(len(disk.memDisk)))); err != nil {
		t.Fatal(err)
	}
	diskLast := uint64(len(disk.memDisk))/SectorBytes - 1
	want := [][][2]uint64{
		{{1, 1}}, // the stopped run's step 4, written again
		{{diskLast - 32, diskLast - 1}, {diskLast, diskLast}},
		{{1, 1}},
		{{2, 33}},
		{{1, 1}},
		{{stopped.AlternateLBA - 32, diskLast - 33}},
	}
	if !slices.EqualFunc(disk.steps, want, slices.Equal) {
		t.Fatalf("sectors written before each sync: %v, want %v", disk.steps, want)
	}
}

// stoppedRewrite answers a grown image whose Grow stopped inside step 3, so
// its primary names the backup's entries.
func stoppedRewrite(t *testing.T, layout gptfixture.Layout) memDisk {
	t.Helper()
	disk := grownImage(layout, 4096)
	if _, err := Grow(&stoppingDisk{inner: disk, budget: 40}, geometry(uint64(len(disk)))); !errors.Is(err, errStopped) {
		t.Fatalf("Grow = %v, want the stop", err)
	}
	table, err := Parse(disk, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	if !table.RewriteInProgress {
		t.Fatal("a stop after 40 sectors did not leave a rewrite in progress")
	}
	return disk
}

// VALIDATES: on a disk stopped inside step 3, Grow writes steps 2 to 4 alone,
// syncs each, and says it wrote; on one that was also enlarged since, by so few
// sectors that the new backup lies over the entries the primary names, or by
// many, it finishes the rewrite first and then extends the table. The resumed
// run can itself be stopped after any sector: the primary still parses.
// PREVENTS: a resumed run that writes the primary's entries while the header
// that stopped naming them may not be on the disk, one that writes the new
// backup over the entries the primary is read through, and one that answers
// "nothing written" for a rewrite it finished.
func TestGrowFinishesAStoppedRewrite(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	old := layout.Partitions[3]
	start := stoppedRewrite(t, layout)
	for _, test := range []struct {
		name  string
		extra uint64
	}{
		{name: "same disk"},
		{name: "enlarged by 8 sectors", extra: 8},
		{name: "enlarged by 4096 sectors", extra: 4096},
	} {
		t.Run(test.name, func(t *testing.T) {
			enlarged := func() memDisk { return append(memDisk(bytes.Clone(start)), make([]byte, test.extra*SectorBytes)...) }
			disk := enlarged()
			diskBytes := uint64(len(disk))
			full := &stoppingDisk{inner: disk, budget: -1}
			growth, err := Grow(full, geometry(diskBytes))
			if err != nil {
				t.Fatal(err)
			}
			if !growth.Written {
				t.Error("Grow finished the rewrite and answered that it wrote nothing")
			}
			if test.extra == 0 {
				if full.written != 34 {
					t.Errorf("Grow wrote %d sectors, want the primary's header, its 32 sectors of entries and its header again", full.written)
				}
				recording := &recordingDisk{memDisk: enlarged()}
				if _, err := Grow(recording, geometry(diskBytes)); err != nil {
					t.Fatal(err)
				}
				want := [][][2]uint64{{{1, 1}}, {{2, 33}}, {{1, 1}}}
				if !slices.EqualFunc(recording.steps, want, slices.Equal) {
					t.Errorf("sectors written before each sync: %v, want %v", recording.steps, want)
				}
			}
			table, err := Parse(disk, diskBytes)
			if err != nil {
				t.Fatal(err)
			}
			if table.RewriteInProgress {
				t.Error("the rewrite is still in progress after Grow")
			}
			diskLast := diskBytes/SectorBytes - 1
			if table.AlternateLBA != diskLast {
				t.Errorf("the primary names sector %d as its backup header, want %d", table.AlternateLBA, diskLast)
			}
			backup, err := parseAt(disk, diskBytes, diskLast)
			if err != nil {
				t.Fatal(err)
			}
			if !equalEntries(table.Entries, backup.Entries) {
				t.Errorf("the two copies differ: %+v and %+v", table.Entries, backup.Entries)
			}
			four, _ := table.Partition(PersistentPartition)
			wantLast := old.First + (diskLast-33-old.First+1)/blockSectors*blockSectors - 1
			if four.LastLBA != wantLast {
				t.Errorf("partition 4 ends at sector %d, want %d", four.LastLBA, wantLast)
			}

			for budget := range full.written {
				again := enlarged()
				if _, err := Grow(&stoppingDisk{inner: again, budget: budget}, geometry(diskBytes)); !errors.Is(err, errStopped) {
					t.Fatalf("resumed run stopped after %d sectors: Grow = %v, want the stop", budget, err)
				}
				table, err := Parse(again, diskBytes)
				if err != nil {
					t.Fatalf("resumed run stopped after %d of %d sectors: the primary is refused: %v", budget, full.written, err)
				}
				four, _ := table.Partition(PersistentPartition)
				if four.FirstLBA != old.First || four.LastLBA < old.Last {
					t.Fatalf("resumed run stopped after %d sectors: partition 4 is %+v", budget, four)
				}
			}
		})
	}
}

// VALIDATES: on a primary in mid-rewrite whose backup header lies eight sectors
// past the end of the entries it names, a gap Parse accepts, the resumed run
// stopped after any sector leaves a primary that parses.
// PREVENTS: a header written again with the sector counted back from the backup
// header, which on such a table is not where the entries are.
func TestGrowFinishesARewriteFromTheEntriesThePrimaryNames(t *testing.T) {
	const gap = 8
	layout := gptfixture.Appliance(1024)
	start := grownImage(layout, gap)
	diskBytes := uint64(len(start))
	binary.LittleEndian.PutUint64(start[SectorBytes+32:], diskBytes/SectorBytes-1)
	nameEntriesAt(start, layout.LastUsable()+1)

	full := &stoppingDisk{inner: memDisk(bytes.Clone(start)), budget: -1}
	if _, err := Grow(full, geometry(diskBytes)); err != nil {
		t.Fatal(err)
	}
	for budget := range full.written + 1 {
		disk := memDisk(bytes.Clone(start))
		_, err := Grow(&stoppingDisk{inner: disk, budget: budget}, geometry(diskBytes))
		if budget < full.written && !errors.Is(err, errStopped) {
			t.Fatalf("stopped after %d sectors: Grow = %v, want the stop", budget, err)
		}
		if _, err := Parse(disk, diskBytes); err != nil {
			t.Fatalf("stopped after %d of %d sectors: the primary is refused: %v", budget, full.written, err)
		}
	}
}

// VALIDATES: the backup copy the image carried is zeroed once the new table
// is in place, and on a disk only eight sectors larger, where the two copies
// overlap, the clearing spares the new backup.
// PREVENTS: a stale backup header inside the grown partition that a GPT tool
// reads as the disk's table, or a clearing that destroys the new backup.
func TestGrowClearsStaleBackup(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	oldLast := layout.DiskSectors - 1
	for _, extra := range []uint64{4096, 8} {
		disk := grownImage(layout, extra)
		if _, err := Grow(disk, geometry(uint64(len(disk)))); err != nil {
			t.Fatalf("grown by %d sectors: %v", extra, err)
		}
		diskLast := uint64(len(disk))/SectorBytes - 1
		if _, err := parseAt(disk, uint64(len(disk)), diskLast); err != nil {
			t.Fatalf("grown by %d sectors: the new backup does not parse: %v", extra, err)
		}
		newBackupStart := diskLast - 32
		for lba := oldLast - 32; lba <= oldLast && lba < newBackupStart; lba++ {
			sector := disk[lba*SectorBytes : (lba+1)*SectorBytes]
			if !bytes.Equal(sector, make([]byte, SectorBytes)) {
				t.Fatalf("grown by %d sectors: stale backup sector %d is not zero", extra, lba)
			}
		}
	}
}

// VALIDATES: a 4096-byte logical sector, a failed checksum, a table without
// partition 4, a partition 4 that is not the last (with a rewrite in progress
// too), a primary whose entries are not at sector 2, and a disk smaller than
// the table are each refused with the reason and no sector written.
// PREVENTS: a write to a disk this code would have to guess about.
func TestGrowRefusesUnsupportedDisk(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	notLast := gptfixture.Appliance(1024)
	notLast.Partitions[3].Last -= 16
	notLast.Partitions = append(notLast.Partitions, gptfixture.Partition{
		Type: gptfixture.TypeLinuxFilesystem, First: notLast.Partitions[3].Last + 1, Last: notLast.Partitions[3].Last + 8,
	})
	noFour := gptfixture.Appliance(1024)
	noFour.Partitions = noFour.Partitions[:3]
	for _, test := range []struct {
		name     string
		disk     memDisk
		geometry func(memDisk) Geometry
		want     error
		reason   string
	}{
		{name: "4096-byte sectors", disk: grownImage(layout, 4096), want: ErrUnsupportedDisk, reason: "logical sector size is 4096 bytes",
			geometry: func(disk memDisk) Geometry { return Geometry{DiskBytes: uint64(len(disk)), SectorBytes: 4096} }},
		{name: "failed checksum", disk: func() memDisk {
			disk := grownImage(layout, 4096)
			disk[SectorBytes+48] ^= 1
			return disk
		}(), want: ErrInvalidTable, reason: "header checksum"},
		{name: "partition 4 not the last", disk: grownImage(notLast, 4096), want: ErrUnsupportedDisk, reason: "partition 5 lies after partition 4"},
		{name: "rewrite in progress, partition 4 not the last", disk: func() memDisk {
			disk := memDisk(notLast.Image())
			nameEntriesAt(disk, notLast.LastUsable()+1)
			return disk
		}(), want: ErrUnsupportedDisk, reason: "partition 5 lies after partition 4"},
		{name: "primary entries not at sector 2", disk: func() memDisk {
			layout := gptfixture.Appliance(1024)
			layout.FirstUsable = 40
			disk := grownImage(layout, 4096)
			copy(disk[5*SectorBytes:], bytes.Clone(disk[2*SectorBytes:34*SectorBytes]))
			nameEntriesAt(disk, 5)
			return disk
		}(), want: ErrUnsupportedDisk, reason: "primary entry array is at sector 5"},
		{name: "no partition 4", disk: grownImage(noFour, 4096), want: ErrUnsupportedDisk, reason: "no partition 4"},
		{name: "disk smaller than the table", disk: memDisk(layout.Image()), want: ErrInvalidTable, reason: "larger than this disk",
			geometry: func(disk memDisk) Geometry { return geometry(uint64(len(disk)) - SectorBytes) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			size := geometry(uint64(len(test.disk)))
			if test.geometry != nil {
				size = test.geometry(test.disk)
			}
			counted := &stoppingDisk{inner: test.disk, budget: -1}
			_, err := Grow(counted, size)
			if !errors.Is(err, test.want) || !strings.Contains(err.Error(), test.reason) {
				t.Fatalf("Grow = %v, want %v with %q", err, test.want, test.reason)
			}
			if counted.written != 0 {
				t.Fatalf("Grow wrote %d sectors before it refused", counted.written)
			}
		})
	}
}

// VALIDATES: on a 3 TiB sparse disk, past 2^32 sectors, partition 4 grows
// to the disk's end with no wrapped sector number, and both copies parse.
// PREVENTS: the packer's 32-bit sector arithmetic (permSize) reaching the
// growth.
func TestGrowBeyondThirtyTwoBitSectors(t *testing.T) {
	const diskBytes = 3 << 40
	layout := gptfixture.Appliance(1024)
	file, err := os.Create(filepath.Join(t.TempDir(), "disk.img"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // a test file
	if err := file.Truncate(diskBytes); err != nil {
		t.Skipf("the test directory's filesystem holds no 3 TiB sparse file: %v", err)
	}
	if err := layout.Write(file); err != nil {
		t.Fatal(err)
	}
	// The fixture wrote its backup at the end of its own size, as an image
	// written raw to a larger disk carries it.
	growth, err := Grow(file, geometry(diskBytes))
	if err != nil {
		t.Fatalf("Grow: %v", err)
	}
	const diskLast = diskBytes/SectorBytes - 1
	table, err := Parse(file, diskBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseAt(file, diskBytes, diskLast); err != nil {
		t.Fatalf("the backup at sector %d does not parse: %v", uint64(diskLast), err)
	}
	four, _ := table.Partition(PersistentPartition)
	want := layout.Partitions[3].First + (diskLast-33-layout.Partitions[3].First+1)/blockSectors*blockSectors - 1
	if four.LastLBA != want || four.LastLBA <= 1<<32 || growth.PartitionBytesAfter != four.SizeBytes() {
		t.Fatalf("partition 4 ends at sector %d (%d bytes), want sector %d", four.LastLBA, growth.PartitionBytesAfter, want)
	}
}
