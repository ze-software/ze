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

	growth, err := Grow(file, geometry(diskBytes), PersistentPartition)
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
	if growth, err := Grow(disk, geometry(uint64(len(disk))), PersistentPartition); err != nil || !growth.Written {
		t.Fatalf("first Grow = %+v, %v; want a write", growth, err)
	}
	grown := bytes.Clone(disk)
	counted := &stoppingDisk{inner: disk, budget: -1}
	growth, err := Grow(counted, geometry(uint64(len(disk))), PersistentPartition)
	if err != nil || growth.Written || growth.PartitionBytesAfter != growth.PartitionBytesBefore || counted.written != 0 {
		t.Fatalf("second Grow = %+v, %v, %d sectors written; want no write", growth, err, counted.written)
	}
	if !bytes.Equal(grown, disk) {
		t.Fatal("the second Grow changed the disk")
	}

	exact := &stoppingDisk{inner: memDisk(layout.Image()), budget: -1}
	growth, err = Grow(exact, geometry(layout.DiskSectors*SectorBytes), PersistentPartition)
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
	growth, err := Grow(full, geometry(uint64(len(fullDisk))), PersistentPartition)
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
		_, err := Grow(stopped, geometry(uint64(len(disk))), PersistentPartition)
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

		if _, err := Grow(disk, geometry(uint64(len(disk))), PersistentPartition); err != nil {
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
	if _, err := Grow(disk, geometry(uint64(len(disk.memDisk))), PersistentPartition); err != nil {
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
	if _, err := Grow(&stoppingDisk{inner: image, budget: throughStepFour}, geometry(uint64(len(image))), PersistentPartition); !errors.Is(err, errStopped) {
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
	if _, err := Grow(&stoppingDisk{inner: first, budget: 1}, geometry(uint64(len(first))), PersistentPartition); !errors.Is(err, errStopped) {
		t.Fatalf("Grow = %v, want the stop", err)
	}
	if !bytes.Equal(first, enlarged) {
		t.Error("the first sector Grow wrote is not the primary header as it was read")
	}

	disk := &recordingDisk{memDisk: enlarged}
	if _, err := Grow(disk, geometry(uint64(len(disk.memDisk))), PersistentPartition); err != nil {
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
	if _, err := Grow(&stoppingDisk{inner: disk, budget: 40}, geometry(uint64(len(disk))), PersistentPartition); !errors.Is(err, errStopped) {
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
			growth, err := Grow(full, geometry(diskBytes), PersistentPartition)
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
				if _, err := Grow(recording, geometry(diskBytes), PersistentPartition); err != nil {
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
				if _, err := Grow(&stoppingDisk{inner: again, budget: budget}, geometry(diskBytes), PersistentPartition); !errors.Is(err, errStopped) {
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
	if _, err := Grow(full, geometry(diskBytes), PersistentPartition); err != nil {
		t.Fatal(err)
	}
	for budget := range full.written + 1 {
		disk := memDisk(bytes.Clone(start))
		_, err := Grow(&stoppingDisk{inner: disk, budget: budget}, geometry(diskBytes), PersistentPartition)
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
		if _, err := Grow(disk, geometry(uint64(len(disk))), PersistentPartition); err != nil {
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
// the named partition, a partition that is not the last (with a rewrite in
// progress too), a primary whose entries are not at sector 2, a non-positive
// partition number, and a disk smaller than the table are each refused with
// the reason and no sector written; growing entry 6 beside preceding entries
// succeeds and reports Partition == 6, while entry 6 with entry 7 after it is
// refused.
// PREVENTS: a write to a disk this code would have to guess about, or a
// hardcoded partition 4 assumption that breaks relocated layouts.
func TestGrowRefusesUnsupportedDisk(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	notLast := gptfixture.Appliance(1024)
	notLast.Partitions[3].Last -= 16
	notLast.Partitions = append(notLast.Partitions, gptfixture.Partition{
		Type: gptfixture.TypeLinuxFilesystem, First: notLast.Partitions[3].Last + 1, Last: notLast.Partitions[3].Last + 8,
	})
	noFour := gptfixture.Appliance(1024)
	noFour.Partitions = noFour.Partitions[:3]
	relocated := func(withSeventh bool) gptfixture.Layout {
		const step = 2048
		rel := gptfixture.Layout{EntryCount: 128, FirstUsable: 34}
		types := [6][16]byte{
			gptfixture.TypeLinuxFilesystem, gptfixture.TypeLinuxFilesystem,
			gptfixture.TypeEFISystem, gptfixture.TypeLinuxRootAMD64,
			gptfixture.TypeLinuxFilesystem, gptfixture.TypeLinuxFilesystem,
		}
		for index, kind := range types {
			first := uint64(step * (index + 1))
			rel.Partitions = append(rel.Partitions, gptfixture.Partition{
				Type: kind, GUID: [16]byte{0x60, 0xc2, 0x4c, 0xc1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, byte(index + 1)},
				First: first, Last: first + step - 1,
			})
		}
		last := rel.Partitions[5].Last
		if withSeventh {
			last += 16
			rel.Partitions = append(rel.Partitions, gptfixture.Partition{
				Type: gptfixture.TypeLinuxFilesystem, First: rel.Partitions[5].Last + 1, Last: last,
			})
		}
		rel.DiskSectors = last + 2 + 32 + 1
		return rel
	}
	for _, test := range []struct {
		name      string
		disk      memDisk
		geometry  func(memDisk) Geometry
		partition int
		want      error
		reason    string
	}{
		{name: "4096-byte sectors", disk: grownImage(layout, 4096), partition: PersistentPartition, want: ErrUnsupportedDisk, reason: "logical sector size is 4096 bytes",
			geometry: func(disk memDisk) Geometry { return Geometry{DiskBytes: uint64(len(disk)), SectorBytes: 4096} }},
		{name: "failed checksum", disk: func() memDisk {
			disk := grownImage(layout, 4096)
			disk[SectorBytes+48] ^= 1
			return disk
		}(), partition: PersistentPartition, want: ErrInvalidTable, reason: "header checksum"},
		{name: "partition 4 not the last", disk: grownImage(notLast, 4096), partition: PersistentPartition, want: ErrUnsupportedDisk, reason: "partition 5 lies after partition 4"},
		{name: "rewrite in progress, partition 4 not the last", disk: func() memDisk {
			disk := memDisk(notLast.Image())
			nameEntriesAt(disk, notLast.LastUsable()+1)
			return disk
		}(), partition: PersistentPartition, want: ErrUnsupportedDisk, reason: "partition 5 lies after partition 4"},
		{name: "primary entries not at sector 2", disk: func() memDisk {
			layout := gptfixture.Appliance(1024)
			layout.FirstUsable = 40
			disk := grownImage(layout, 4096)
			copy(disk[5*SectorBytes:], bytes.Clone(disk[2*SectorBytes:34*SectorBytes]))
			nameEntriesAt(disk, 5)
			return disk
		}(), partition: PersistentPartition, want: ErrUnsupportedDisk, reason: "primary entry array is at sector 5"},
		{name: "no partition 4", disk: grownImage(noFour, 4096), partition: PersistentPartition, want: ErrUnsupportedDisk, reason: "no partition 4"},
		{name: "partition 6 with partition 7 after it", disk: grownImage(relocated(true), 4096), partition: 6, want: ErrUnsupportedDisk, reason: "partition 7 lies after partition 6"},
		{name: "partition 0", disk: grownImage(layout, 4096), partition: 0, want: ErrUnsupportedDisk, reason: "partition number 0 is not positive"},
		{name: "partition -1", disk: grownImage(layout, 4096), partition: -1, want: ErrUnsupportedDisk, reason: "partition number -1 is not positive"},
		{name: "disk smaller than the table", disk: memDisk(layout.Image()), partition: PersistentPartition, want: ErrInvalidTable, reason: "larger than this disk",
			geometry: func(disk memDisk) Geometry { return geometry(uint64(len(disk)) - SectorBytes) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			size := geometry(uint64(len(test.disk)))
			if test.geometry != nil {
				size = test.geometry(test.disk)
			}
			counted := &stoppingDisk{inner: test.disk, budget: -1}
			_, err := Grow(counted, size, test.partition)
			if !errors.Is(err, test.want) || !strings.Contains(err.Error(), test.reason) {
				t.Fatalf("Grow = %v, want %v with %q", err, test.want, test.reason)
			}
			if counted.written != 0 {
				t.Fatalf("Grow wrote %d sectors before it refused", counted.written)
			}
		})
	}
	t.Run("entry 6 beside preceding entries", func(t *testing.T) {
		rel := relocated(false)
		disk := grownImage(rel, 4096)
		diskBytes := uint64(len(disk))
		growth, err := Grow(disk, geometry(diskBytes), 6)
		if err != nil {
			t.Fatalf("Grow(entry 6): %v", err)
		}
		if !growth.Written || growth.Partition != 6 || growth.PartitionBytesAfter <= growth.PartitionBytesBefore {
			t.Fatalf("growth = %+v, want written Partition == 6 and larger", growth)
		}
		table, err := Parse(disk, diskBytes)
		if err != nil {
			t.Fatalf("Parse after Grow(entry 6): %v", err)
		}
		six, ok := table.Partition(6)
		if !ok || six.SizeBytes() != growth.PartitionBytesAfter {
			t.Fatalf("partition 6 = %+v (ok=%v), want %d bytes", six, ok, growth.PartitionBytesAfter)
		}
	})
}

// VALIDATES: PrimaryCopy answers, from the backup table alone, every byte of the
// primary header and entries it is a copy of.
// PREVENTS: a stopped install over a disk of Ze being taken for another system
// because a sector of the old table is not recognized.
func TestPrimaryCopyIsThePrimaryTable(t *testing.T) {
	img := gptfixture.Appliance(1024).Image()
	diskBytes := uint64(len(img))
	backup, err := parseAt(bytes.NewReader(img), diskBytes, diskBytes/SectorBytes-1)
	if err != nil {
		t.Fatal(err)
	}
	if got := PrimaryCopy(backup); !bytes.Equal(got, img[SectorBytes:34*SectorBytes]) {
		t.Errorf("PrimaryCopy answers %d bytes that are not sectors 1 to 33 of the disk", len(got))
	}
}

// VALIDATES: RewritePrimaryFromBackup repairs a torn primary header using
// steps 2 to 4 alone (each synced, with no backup or partition sector
// written), leaves a primary that matches the backup, leaves a valid backup
// or rewrite-in-progress/whole primary after stopping at every sector write,
// and refuses unsupported sector size or invalid backup tables with no write.
// PREVENTS: a repair that writes backup or partition sectors, leaves Grow
// silently repairing torn primaries, or trusts a malformed backup table.
func TestRewritePrimaryFromBackupWritesStepsTwoToFour(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	makeGrown := func(t *testing.T) memDisk {
		t.Helper()
		disk := grownImage(layout, 4096)
		if _, err := Grow(disk, geometry(uint64(len(disk))), PersistentPartition); err != nil {
			t.Fatal(err)
		}
		return disk
	}
	t.Run("repairs torn primary with steps two to four", func(t *testing.T) {
		disk := makeGrown(t)
		diskBytes := uint64(len(disk))
		diskLast := diskBytes/SectorBytes - 1
		backupBefore, err := parseAt(disk, diskBytes, diskLast)
		if err != nil {
			t.Fatal(err)
		}
		// Corrupt the primary header checksum.
		disk[SectorBytes+48] ^= 1

		if _, err := Parse(disk, diskBytes); !errors.Is(err, ErrInvalidTable) {
			t.Fatalf("Parse on torn primary = %v, want ErrInvalidTable", err)
		}
		growCounted := &stoppingDisk{inner: disk, budget: -1}
		if _, err := Grow(growCounted, geometry(diskBytes), PersistentPartition); !errors.Is(err, ErrInvalidTable) {
			t.Fatalf("Grow on torn primary = %v, want ErrInvalidTable", err)
		}
		if growCounted.written != 0 {
			t.Fatalf("Grow wrote %d sectors on torn primary", growCounted.written)
		}

		recording := &recordingDisk{memDisk: bytes.Clone(disk)}
		if err := RewritePrimaryFromBackup(recording, geometry(diskBytes)); err != nil {
			t.Fatalf("RewritePrimaryFromBackup: %v", err)
		}
		want := [][][2]uint64{{{1, 1}}, {{2, 33}}, {{1, 1}}}
		if len(recording.open) != 0 {
			t.Errorf("sectors %v were written and never synced", recording.open)
		}
		if !slices.EqualFunc(recording.steps, want, slices.Equal) {
			t.Fatalf("sectors written before each sync: %v, want %v", recording.steps, want)
		}
		primary, err := Parse(recording.memDisk, diskBytes)
		if err != nil {
			t.Fatalf("Parse after repair: %v", err)
		}
		if primary.RewriteInProgress {
			t.Fatal("primary still marked RewriteInProgress after repair")
		}
		if primary.FirstUsableLBA != backupBefore.FirstUsableLBA || primary.LastUsableLBA != backupBefore.LastUsableLBA || primary.AlternateLBA != diskLast {
			t.Fatalf("repaired primary bounds (%d, %d, alt=%d), want (%d, %d, alt=%d)",
				primary.FirstUsableLBA, primary.LastUsableLBA, primary.AlternateLBA,
				backupBefore.FirstUsableLBA, backupBefore.LastUsableLBA, diskLast)
		}
		if !bytes.Equal(primary.entries, backupBefore.entries) {
			t.Fatal("repaired primary entries do not match backup byte-for-byte")
		}
	})

	t.Run("stop after every sector write", func(t *testing.T) {
		start := makeGrown(t)
		diskBytes := uint64(len(start))
		diskLast := diskBytes/SectorBytes - 1
		start[SectorBytes+48] ^= 1
		full := &stoppingDisk{inner: memDisk(bytes.Clone(start)), budget: -1}
		if err := RewritePrimaryFromBackup(full, geometry(diskBytes)); err != nil {
			t.Fatal(err)
		}
		if full.written != 34 {
			t.Fatalf("RewritePrimaryFromBackup wrote %d sectors, want 34", full.written)
		}
		for budget := range full.written + 1 {
			disk := memDisk(bytes.Clone(start))
			err := RewritePrimaryFromBackup(&stoppingDisk{inner: disk, budget: budget}, geometry(diskBytes))
			if budget < full.written && !errors.Is(err, errStopped) {
				t.Fatalf("stop after %d sectors: RewritePrimaryFromBackup = %v, want the stop", budget, err)
			}
			if _, backupErr := parseAt(disk, diskBytes, diskLast); backupErr != nil {
				t.Fatalf("stop after %d sectors: backup became invalid: %v", budget, backupErr)
			}
			table, parseErr := Parse(disk, diskBytes)
			if budget == 0 {
				if !errors.Is(parseErr, ErrInvalidTable) {
					t.Fatalf("stop after 0 sectors: Parse = %v, want ErrInvalidTable", parseErr)
				}
				continue
			}
			if parseErr != nil {
				t.Fatalf("stop after %d of %d sectors: Parse = %v, want RewriteInProgress or whole primary", budget, full.written, parseErr)
			}
			if budget < full.written && !table.RewriteInProgress {
				t.Fatalf("stop after %d of %d sectors: RewriteInProgress = false, want true", budget, full.written)
			}
			if budget == full.written && table.RewriteInProgress {
				t.Fatalf("stop after all %d sectors: RewriteInProgress = true, want false", full.written)
			}
		}
	})

	resealAt := func(disk memDisk, lba uint64) {
		header := disk[lba*SectorBytes : (lba+1)*SectorBytes]
		binary.LittleEndian.PutUint32(header[16:20], headerChecksum(header))
	}
	for _, test := range []struct {
		name     string
		setup    func(t *testing.T) memDisk
		geometry func(memDisk) Geometry
		want     error
		reason   string
	}{
		{name: "4096-byte sectors", setup: makeGrown, want: ErrUnsupportedDisk, reason: "logical sector size is 4096 bytes",
			geometry: func(disk memDisk) Geometry { return Geometry{DiskBytes: uint64(len(disk)), SectorBytes: 4096} }},
		{name: "disk not whole sectors", setup: makeGrown, want: ErrInvalidTable, reason: "not a whole number",
			geometry: func(disk memDisk) Geometry { return geometry(uint64(len(disk)) - 1) }},
		{name: "too few sectors", setup: makeGrown, want: ErrInvalidTable, reason: "too few for a GPT header",
			geometry: func(memDisk) Geometry { return geometry(SectorBytes) }},
		{name: "invalid backup table", setup: func(t *testing.T) memDisk {
			disk := makeGrown(t)
			disk[len(disk)-SectorBytes+48] ^= 1
			return disk
		}, want: ErrInvalidTable, reason: "header checksum"},
		{name: "backup AlternateLBA not 1", setup: func(t *testing.T) memDisk {
			disk := makeGrown(t)
			diskLast := uint64(len(disk))/SectorBytes - 1
			binary.LittleEndian.PutUint64(disk[diskLast*SectorBytes+32:], 2)
			resealAt(disk, diskLast)
			return disk
		}, want: ErrInvalidTable, reason: "not sector 1"},
		{name: "backup entries not right after LastUsableLBA", setup: func(t *testing.T) memDisk {
			disk := makeGrown(t)
			diskLast := uint64(len(disk))/SectorBytes - 1
			lastUsable := binary.LittleEndian.Uint64(disk[diskLast*SectorBytes+48:])
			binary.LittleEndian.PutUint64(disk[diskLast*SectorBytes+48:], lastUsable-1)
			resealAt(disk, diskLast)
			return disk
		}, want: ErrInvalidTable, reason: "not right after the last usable sector"},
		{name: "no room for primary entries", setup: func(t *testing.T) memDisk {
			disk := makeGrown(t)
			diskLast := uint64(len(disk))/SectorBytes - 1
			binary.LittleEndian.PutUint64(disk[diskLast*SectorBytes+40:], 33)
			resealAt(disk, diskLast)
			return disk
		}, want: ErrInvalidTable, reason: "runs into the first usable sector"},
	} {
		t.Run(test.name, func(t *testing.T) {
			disk := test.setup(t)
			size := geometry(uint64(len(disk)))
			if test.geometry != nil {
				size = test.geometry(disk)
			}
			counted := &stoppingDisk{inner: disk, budget: -1}
			err := RewritePrimaryFromBackup(counted, size)
			if !errors.Is(err, test.want) || !strings.Contains(err.Error(), test.reason) {
				t.Fatalf("RewritePrimaryFromBackup = %v, want %v with %q", err, test.want, test.reason)
			}
			if counted.written != 0 {
				t.Fatalf("RewritePrimaryFromBackup wrote %d sectors before it refused", counted.written)
			}
		})
	}
}

// VALIDATES: IsPartitionGrown shares planGrowth with Grow: image-sized and
// grown tables answer true, smaller-than-disk and RewriteInProgress tables
// answer false, and a missing partition returns ErrUnsupportedDisk.
// PREVENTS: host status probes drifting from Grow's own bounds and rewrite
// state checks.
func TestIsPartitionGrown(t *testing.T) {
	layout := gptfixture.Appliance(1024)
	t.Run("image-sized", func(t *testing.T) {
		disk := memDisk(layout.Image())
		table, err := Parse(disk, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		grown, err := IsPartitionGrown(table, PersistentPartition)
		if err != nil || !grown {
			t.Fatalf("IsPartitionGrown = %v, %v; want true, nil", grown, err)
		}
	})
	t.Run("grown", func(t *testing.T) {
		disk := grownImage(layout, 4096)
		if _, err := Grow(disk, geometry(uint64(len(disk))), PersistentPartition); err != nil {
			t.Fatal(err)
		}
		table, err := Parse(disk, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		grown, err := IsPartitionGrown(table, PersistentPartition)
		if err != nil || !grown {
			t.Fatalf("IsPartitionGrown = %v, %v; want true, nil", grown, err)
		}
	})
	t.Run("smaller than disk", func(t *testing.T) {
		disk := grownImage(layout, 4096)
		table, err := Parse(disk, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		grown, err := IsPartitionGrown(table, PersistentPartition)
		if err != nil || grown {
			t.Fatalf("IsPartitionGrown = %v, %v; want false, nil", grown, err)
		}
	})
	t.Run("rewrite in progress", func(t *testing.T) {
		disk := stoppedRewrite(t, layout)
		table, err := Parse(disk, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		grown, err := IsPartitionGrown(table, PersistentPartition)
		if err != nil || grown {
			t.Fatalf("IsPartitionGrown = %v, %v; want false, nil", grown, err)
		}
	})
	t.Run("missing partition", func(t *testing.T) {
		disk := memDisk(layout.Image())
		table, err := Parse(disk, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		grown, err := IsPartitionGrown(table, 9)
		if !errors.Is(err, ErrUnsupportedDisk) || grown {
			t.Fatalf("IsPartitionGrown = %v, %v; want false, ErrUnsupportedDisk", grown, err)
		}
	})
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
	growth, err := Grow(file, geometry(diskBytes), PersistentPartition)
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

func makeRelocatedFixture(permSectors, extraSectors uint64) gptfixture.Layout {
	const step = 2048
	foreign1 := gptfixture.Partition{Type: gptfixture.TypeEFISystem, GUID: [16]byte{0xf1}, First: step, Last: 2*step - 1}
	foreign2 := gptfixture.Partition{Type: gptfixture.TypeLinuxFilesystem, GUID: [16]byte{0xf2}, First: 2 * step, Last: 3*step - 1}
	boot := gptfixture.Partition{Type: gptfixture.TypeEFISystem, GUID: [16]byte{0x01}, First: 3 * step, Last: 4*step - 1}
	rootA := gptfixture.Partition{Type: gptfixture.TypeLinuxRootAMD64, GUID: [16]byte{0x02}, First: 4 * step, Last: 5*step - 1}
	rootB := gptfixture.Partition{Type: gptfixture.TypeLinuxFilesystem, GUID: [16]byte{0x03}, First: 5 * step, Last: 6*step - 1}
	permFirst := uint64(6 * step)
	permLast := permFirst + permSectors - 1
	return gptfixture.Layout{
		DiskSectors: permLast + 2 + 32 + 1 + extraSectors,
		EntryCount:  128,
		FirstUsable: 34,
		DiskGUID:    [16]byte{0xaa},
		Partitions:  []gptfixture.Partition{foreign1, foreign2, boot, rootA, rootB, {Type: gptfixture.TypeLinuxFilesystem, GUID: [16]byte{0x04}, First: permFirst, Last: permLast}},
	}
}

// VALIDATES: AC-6 of spec-onie-6-relative-runtime: Grow extends the entry
// number it is given (4 on a whole disk, 6 after two foreign partitions) and
// reports that number in Growth.Partition while preserving foreign and earlier
// entries byte for byte.
// PREVENTS: hardcoding entry 4 in Grow or modifying foreign partitions on a
// shared disk.
func TestGrowExtendsTheEntryItIsGiven(t *testing.T) {
	t.Run("entry-4", func(t *testing.T) {
		layout := gptfixture.Appliance(1024)
		layout.DiskSectors += 512
		disk := memDisk(layout.Image())
		before := slices.Clone(disk)
		growth, err := Grow(disk, geometry(uint64(len(disk))), PersistentPartition)
		if err != nil {
			t.Fatalf("Grow(4): %v", err)
		}
		if growth.Partition != PersistentPartition || !growth.Written {
			t.Fatalf("growth = %+v, want Partition=4 Written=true", growth)
		}
		requireUnchangedOutsideEntryFour(t, before, disk)
	})

	t.Run("entry-6", func(t *testing.T) {
		layout := makeRelocatedFixture(1024, 512)
		disk := memDisk(layout.Image())
		before := slices.Clone(disk)
		growth, err := Grow(disk, geometry(uint64(len(disk))), 6)
		if err != nil {
			t.Fatalf("Grow(6): %v", err)
		}
		if growth.Partition != 6 || !growth.Written {
			t.Fatalf("growth = %+v, want Partition=6 Written=true", growth)
		}
		table, err := Parse(disk, uint64(len(disk)))
		if err != nil {
			t.Fatalf("Parse after Grow(6): %v", err)
		}
		entry6, ok := table.Partition(6)
		if !ok {
			t.Fatal("entry 6 missing after Grow(6)")
		}
		const diskLastOffset = 33
		wantLast := layout.Partitions[5].First + (uint64(len(disk))/SectorBytes-1-diskLastOffset-layout.Partitions[5].First+1)/blockSectors*blockSectors - 1
		if entry6.LastLBA != wantLast || growth.PartitionBytesAfter != entry6.SizeBytes() {
			t.Fatalf("entry 6 last = %d (%d bytes), want %d", entry6.LastLBA, growth.PartitionBytesAfter, wantLast)
		}
		// Entries 1..5 and entry 6's type/GUID/first LBA must be unchanged.
		entries := 2 * SectorBytes
		six := entries + 5*entryBytes
		if !bytes.Equal(before[entries:six+40], disk[entries:six+40]) {
			t.Error("entries 1..5 or entry 6 header changed")
		}
		if !bytes.Equal(before[six+48:entries+128*entryBytes], disk[six+48:entries+128*entryBytes]) {
			t.Error("entry 6 attributes/name or a later entry changed")
		}
		if !bytes.Equal(before[:SectorBytes], disk[:SectorBytes]) {
			t.Error("MBR changed")
		}
	})
}

// VALIDATES: AC-6 and boundary tests of spec-onie-6-relative-runtime: Grow
// refuses an entry that is not last, zero, or past entry count before any
// write.
// PREVENTS: overwriting a foreign partition following the persistent entry or
// indexing outside the GPT entry array.
func TestGrowRefusesAnEntryThatIsNotLast(t *testing.T) {
	layout := makeRelocatedFixture(1024, 512)
	trailing := layout.Partitions[5]
	trailing.GUID = [16]byte{0x07}
	trailing.First = trailing.Last + 1
	trailing.Last = trailing.First + 1023
	layout.Partitions = append(layout.Partitions, trailing)
	layout.DiskSectors = trailing.Last + 2 + 32 + 1 + 512
	base := layout.Image()

	for _, tc := range []struct {
		name string
		part int
	}{
		{name: "not-last-entry-6", part: 6},
		{name: "zero", part: 0},
		{name: "negative", part: -1},
		{name: "past-entry-count", part: 129},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := memDisk(slices.Clone(base))
			before := slices.Clone(disk)
			if _, err := Grow(disk, geometry(uint64(len(disk))), tc.part); !errors.Is(err, ErrUnsupportedDisk) {
				t.Fatalf("Grow(%d) err = %v, want ErrUnsupportedDisk", tc.part, err)
			}
			if !bytes.Equal(before, disk) {
				t.Fatalf("Grow(%d) modified disk on refusal", tc.part)
			}
		})
	}
}
