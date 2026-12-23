// Design: docs/architecture/appliance/on-device-installer.md -- a usable Ze install in the backup table, beside a damaged primary one

package disk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

const tableHeadBytes = 34 * gptdisk.SectorBytes

// withDamagedHead puts the first 34 sectors of start over raw and breaks the
// checksum of their header, so that only the backup table of raw can be read.
func withDamagedHead(raw, start []byte) []byte {
	damaged := bytes.Clone(raw)
	copy(damaged[:tableHeadBytes], start[:tableHeadBytes])
	damaged[gptdisk.SectorBytes+16] ^= 0xff
	return damaged
}

// withClearedHeader zeroes the primary header of raw and leaves its entries.
func withClearedHeader(raw []byte) []byte {
	cleared := bytes.Clone(raw)
	clear(cleared[gptdisk.SectorBytes : 2*gptdisk.SectorBytes])
	return cleared
}

// TestOtherSystemInDamagedPrimaryIsErasedOnlyWhenAccepted runs the HTTP install
// whole over a disk whose backup table holds a usable Ze install and whose
// damaged primary table names another system.
//
// VALIDATES: without an acceptance the disk stays byte for byte as it was, and
// the message names the other system, the Ze install and the loss of both. With
// one the whole image is written.
// PREVENTS: the repair of the primary table destroying another system's table
// without a question.
func TestOtherSystemInDamagedPrimaryIsErasedOnlyWhenAccepted(t *testing.T) {
	installed, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x55667788, rootAFill: 0xC1})
	damaged := withDamagedHead(installed, gptDiskOf(foreignPartitions()).Image())
	host, port, _ := startRealImageHTTPServer(t, img)

	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{name: "header checksum fails", raw: damaged},
		{name: "header cleared", raw: withClearedHeader(damaged)},
	} {
		for _, answer := range []struct {
			name       string
			reformat   string
			accepted   bool
			wantErased bool
		}{
			{name: "refuse", reformat: installarg.ValueRefuse},
			{name: "absent", reformat: ""},
			{name: "ask declined", reformat: installarg.ValueAsk},
			{name: "ask accepted", reformat: installarg.ValueAsk, accepted: true, wantErased: true},
			{name: "accept", reformat: installarg.ValueAccept, wantErased: true},
		} {
			t.Run(tc.name+"/"+answer.name, func(t *testing.T) {
				disk := newMemDisk(tc.raw)
				stubDiskSeams(t, disk, newStubDiskPath(t))
				promptReformat = func(string) (bool, bool) { return answer.accepted, true }
				capture := captureDefaultSlog(t)
				code := runHTTP(installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: answer.reformat})

				told := ""
				for _, rec := range capture.snapshot() {
					if strings.Contains(rec.msg, "everything on it is lost") {
						told = rec.msg
					}
				}
				for _, want := range []string{"a usable Ze install", `partition 2 "debian-root"`, "also erases that Ze install and its configuration"} {
					if !strings.Contains(told, want) {
						t.Errorf("message = %q, want it to contain %q", told, want)
					}
				}
				if answer.wantErased {
					if code != 0 {
						t.Fatalf("runHTTP = %d, want 0; logs=%+v", code, capture.snapshot())
					}
					assertDiskSliceEqual(t, "written image", disk.data[:len(img)], img)
					return
				}
				if code != 1 {
					t.Fatalf("runHTTP = %d, want 1", code)
				}
				if len(disk.writes) != 0 {
					t.Fatalf("expected 0 writes, got %d", len(disk.writes))
				}
				assertDiskSliceEqual(t, "disk", disk.data, tc.raw)
			})
		}
	}
}

// VALIDATES: ONIE's partitions, named only by a primary table whose header was
// cleared, refuse the install under accept.
// PREVENTS: an acceptance that erases ONIE because the backup table holds Ze.
func TestONIEInDamagedPrimaryIsRefusedUnderAccept(t *testing.T) {
	installed, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	raw := withClearedHeader(withDamagedHead(installed, gptfixture.ONIEBIOS(64).Image()))
	geom := gptdisk.Geometry{DiskBytes: uint64(len(raw)), SectorBytes: gptdisk.SectorBytes}
	dec := judgeDisk(newMemDisk(raw), "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
	if dec.action != actionRefuse {
		t.Fatalf("action = %v, want actionRefuse; msg = %q", dec.action, dec.consoleMsg)
	}
	if !strings.Contains(dec.consoleMsg, "ONIE-BOOT") {
		t.Fatalf("msg = %q, want it to name ONIE-BOOT", dec.consoleMsg)
	}
}

// VALIDATES: a damaged primary table that names nothing but the partitions of
// the backup is repaired under refuse, and a sector that cannot be read is
// named in the message.
// PREVENTS: a damaged table of Ze's own making a remote install stop.
func TestDamagedPrimaryWithoutOtherSystemIsRepaired(t *testing.T) {
	img, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	edited := func(edit func(raw []byte)) []byte {
		raw := withDamagedHead(img, img)
		edit(raw)
		return raw
	}
	for _, tc := range []struct {
		name       string
		raw        []byte
		unreadable uint64
		want       string
	}{
		{name: "header checksum fails", raw: withDamagedHead(img, img)},
		{name: "header cleared", raw: withClearedHeader(img)},
		{name: "header and entries cleared", raw: edited(func(raw []byte) { clear(raw[gptdisk.SectorBytes:tableHeadBytes]) })},
		{name: "last entries torn", raw: edited(func(raw []byte) { clear(raw[2*gptdisk.SectorBytes+256 : tableHeadBytes]) })},
		{name: "header points at file data", raw: edited(func(raw []byte) {
			binary.LittleEndian.PutUint64(raw[gptdisk.SectorBytes+72:], layout.Partitions[1].First)
		})},
		{name: "entry sector cannot be read", raw: withDamagedHead(img, img), unreadable: 2, want: "sector 2 could not be read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := newMemDisk(tc.raw)
			if tc.unreadable != 0 {
				disk.hasFailRead = true
				disk.failReadAtLBA = tc.unreadable
				disk.failReadErr = errors.New("input/output error")
			}
			geom := gptdisk.Geometry{DiskBytes: uint64(len(tc.raw)), SectorBytes: gptdisk.SectorBytes}
			dec := judgeDisk(disk, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
			if dec.action != actionRepairAndUpdate {
				t.Fatalf("action = %v, want actionRepairAndUpdate; msg = %q", dec.action, dec.consoleMsg)
			}
			if !strings.Contains(dec.consoleMsg, tc.want) {
				t.Fatalf("msg = %q, want it to contain %q", dec.consoleMsg, tc.want)
			}
		})
	}
}

// VALIDATES: the other system is still seen when one sector of the primary's
// entries cannot be read, and nothing is repaired over it.
// PREVENTS: a read error hiding the partitions of the readable sectors.
func TestUnreadableSectorDoesNotHideOtherSystem(t *testing.T) {
	installed, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	disk := newMemDisk(withDamagedHead(installed, gptDiskOf(foreignPartitions()).Image()))
	disk.hasFailRead = true
	disk.failReadAtLBA = 20
	disk.failReadErr = errors.New("input/output error")
	geom := gptdisk.Geometry{DiskBytes: uint64(len(disk.data)), SectorBytes: gptdisk.SectorBytes}
	for _, mode := range []installarg.Mode{installarg.ModeRefuse, installarg.ModeAccept} {
		dec := judgeDisk(disk, "/dev/sda", geom, mode, sourceHTTP)
		if dec.action != actionRefuse {
			t.Fatalf("mode %s: action = %v, want actionRefuse; msg = %q", mode, dec.action, dec.consoleMsg)
		}
	}
}

// runAfter is the table of a disk where a whole Ze run follows the two
// partitions of before, so that its persistent partition is entry 6.
func runAfter(before []gptfixture.Partition) gptfixture.Layout {
	partitions := slices.Clone(before)
	for i, kind := range [][16]byte{gptfixture.TypeEFISystem, gptfixture.TypeLinuxRootAMD64, gptfixture.TypeLinuxFilesystem, gptfixture.TypeLinuxFilesystem} {
		first := uint64(1024 + 64*i)
		partitions = append(partitions, gptfixture.Partition{
			Type: kind, GUID: gptfixture.GokrazyGUID(0x99887766, byte(i+1)), First: first, Last: first + 63,
		})
	}
	return gptDiskOf(partitions)
}

// withUsablePersistent answers the disk of layout with a filesystem in its last
// partition, which makes the run on it a usable install.
func withUsablePersistent(t *testing.T, layout *gptfixture.Layout) []byte {
	t.Helper()
	raw := layout.Image()
	perm := layout.Partitions[len(layout.Partitions)-1]
	copy(raw[perm.First*gptdisk.SectorBytes+1024:], loadSuperblockFixture(t))
	return raw
}

// TestCopiesThatDisagreeOnAnEnd damages a primary table in which one partition
// ends elsewhere than in the backup.
//
// VALIDATES: the repair needs an answer, and the message names the partition
// and the disagreement. Only a persistent partition that ends later in the
// backup, as a stopped growth leaves it, is repaired without one, whatever its
// entry number.
// PREVENTS: the repair shrinking or moving a partition that another tool
// resized.
func TestCopiesThatDisagreeOnAnEnd(t *testing.T) {
	_, whole := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	whole.DiskSectors = otherDataSectors
	beside := runAfter(foreignPartitions())
	for _, tc := range []struct {
		name   string
		layout gptfixture.Layout
		entry  int
		grows  bool // whether the partition ends later in the primary
		want   string
	}{
		{name: "root ends earlier in the primary", layout: whole, entry: 2, want: `partition 2 "rootA"`},
		{name: "root ends later in the primary", layout: whole, entry: 2, grows: true, want: `partition 2 "rootA"`},
		{name: "persistent ends later in the primary", layout: whole, entry: 4, grows: true, want: `partition 4 "perm"`},
		{name: "persistent ends later in the backup", layout: whole, entry: 4},
		{name: "persistent entry 6 ends later in the backup", layout: beside, entry: 6},
		{name: "entry 4 is not the persistent one", layout: beside, entry: 4, want: "partition 4 "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := withUsablePersistent(t, &tc.layout)
			primary := tc.layout
			primary.Partitions = slices.Clone(tc.layout.Partitions)
			if tc.grows {
				primary.Partitions[tc.entry-1].Last += 8
			} else {
				primary.Partitions[tc.entry-1].Last -= 8
			}
			raw = withDamagedHead(raw, primary.Image())
			geom := gptdisk.Geometry{DiskBytes: uint64(len(raw)), SectorBytes: gptdisk.SectorBytes}
			dec := judgeDisk(newMemDisk(raw), "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
			if tc.want == "" {
				if dec.action != actionRepairAndUpdate {
					t.Fatalf("action = %v, want actionRepairAndUpdate; msg = %q", dec.action, dec.consoleMsg)
				}
				return
			}
			if dec.action != actionRefuse {
				t.Fatalf("action = %v, want actionRefuse; msg = %q", dec.action, dec.consoleMsg)
			}
			for _, want := range []string{"the two copies of its partition table disagree on where a partition ends", tc.want} {
				if !strings.Contains(dec.consoleMsg, want) {
					t.Errorf("msg = %q, want it to contain %q", dec.consoleMsg, want)
				}
			}
		})
	}
}

// TestUnreadableEntriesOfAnotherTable fails the read of sector 2, which holds
// the first entries, on a disk whose primary header is not of Ze's table.
//
// VALIDATES: the disk is refused under every answer, and the message names the
// sector and the way through, with its exception for a switch.
// PREVENTS: a sector that cannot be read passing for an empty one, and an
// acceptance erasing a partition of ONIE's that only that sector names.
func TestUnreadableEntriesOfAnotherTable(t *testing.T) {
	installed, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	foreign := withDamagedHead(installed, gptDiskOf(foreignPartitions()).Image())
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{name: "header of another disk", raw: foreign},
		{name: "header cleared", raw: withClearedHeader(foreign)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := newMemDisk(tc.raw)
			disk.hasFailRead = true
			disk.failReadAtLBA = 2
			disk.failReadErr = errors.New("input/output error")
			geom := gptdisk.Geometry{DiskBytes: uint64(len(tc.raw)), SectorBytes: gptdisk.SectorBytes}
			for _, mode := range []installarg.Mode{installarg.ModeRefuse, installarg.ModeAccept} {
				dec := judgeDisk(disk, "/dev/sda", geom, mode, sourceHTTP)
				if dec.action != actionRefuse {
					t.Fatalf("mode %s: action = %v, want actionRefuse; msg = %q", mode, dec.action, dec.consoleMsg)
				}
				if !strings.Contains(dec.consoleMsg, "sector 2 could not be read") {
					t.Errorf("mode %s: msg = %q, want it to name sector 2", mode, dec.consoleMsg)
				}
				for _, want := range []string{"clear its first and last 34 sectors from another system", "On a switch that came with ONIE do not clear the disk"} {
					if !strings.Contains(dec.fixLine, want) {
						t.Errorf("mode %s: fix = %q, want it to contain %q", mode, dec.fixLine, want)
					}
				}
			}
		})
	}
}

// VALIDATES: a damaged header that points at file data is repaired when those
// bytes read as an entry that starts inside the partition table itself.
// PREVENTS: file data stopping a remote install as if it were another system.
func TestFileDataBelowTheFirstUsableSectorIsNoPartition(t *testing.T) {
	raw, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	rootA := layout.Partitions[1].First
	entry := raw[rootA*gptdisk.SectorBytes:][:128]
	binary.LittleEndian.PutUint64(entry[32:], 10)
	binary.LittleEndian.PutUint64(entry[40:], 20)
	damaged := withDamagedHead(raw, raw)
	binary.LittleEndian.PutUint64(damaged[gptdisk.SectorBytes+72:], rootA)
	geom := gptdisk.Geometry{DiskBytes: uint64(len(damaged)), SectorBytes: gptdisk.SectorBytes}
	dec := judgeDisk(newMemDisk(damaged), "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
	if dec.action != actionRepairAndUpdate {
		t.Fatalf("action = %v, want actionRepairAndUpdate; msg = %q", dec.action, dec.consoleMsg)
	}
}

// VALIDATES: a RAID superblock at byte 4096, over the primary table of a usable
// Ze install whose backup was left behind, stops the install under refuse. It
// reads as entries that name no place for a partition.
// PREVENTS: the repair and the update writing over a member of a RAID.
func TestRAIDOverAUsableInstallIsNotRepaired(t *testing.T) {
	raw, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	superblock := raw[4096:][:256]
	clear(superblock)
	copy(superblock, "\xfc\x4e\x2b\xa9\x01")
	copy(superblock[32:], "router:0")
	geom := gptdisk.Geometry{DiskBytes: uint64(len(raw)), SectorBytes: gptdisk.SectorBytes}
	dec := judgeDisk(newMemDisk(raw), "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
	if dec.action != actionRefuse {
		t.Fatalf("action = %v, want actionRefuse; msg = %q", dec.action, dec.consoleMsg)
	}
	if !strings.Contains(dec.consoleMsg, "names partition 25") {
		t.Fatalf("msg = %q, want it to name entry 25", dec.consoleMsg)
	}
}

// TestRepairKeepsONIEAsThePrimaryListsIt damages the primary table of a switch
// whose backup table holds a usable Ze install beside ONIE's partitions.
//
// VALIDATES: the table is repaired only when the primary still lists each
// partition of ONIE's with the same bytes. Otherwise accept is refused too, and
// the message says what the damaged copy shows.
// PREVENTS: a stale backup removing a partition of ONIE's or bringing back its
// old entry.
func TestRepairKeepsONIEAsThePrimaryListsIt(t *testing.T) {
	layout := runAfter([]gptfixture.Partition{
		{Type: gptfixture.TypeONIEBoot, GUID: [16]byte{0x22, 15: 2}, First: 64, Last: 127, Name: "ONIE-BOOT"},
		gptfixture.DiagPartition("ACME-DIAG", 128, 1023),
	})
	raw := withUsablePersistent(t, &layout)
	const entries = 2 * gptdisk.SectorBytes
	for _, tc := range []struct {
		name       string
		edit       func(raw []byte)
		unreadable bool
		want       []string
	}{
		{name: "same entries", edit: func([]byte) {}},
		{name: "ONIE-BOOT entry cleared", edit: func(raw []byte) { clear(raw[entries : entries+128]) }, want: []string{"ONIE-BOOT", "no longer lists it"}},
		{name: "all entries cleared", edit: func(raw []byte) { clear(raw[entries:tableHeadBytes]) }, want: []string{"ONIE-BOOT", "no longer lists it"}},
		{name: "ONIE-BOOT flags changed", edit: func(raw []byte) { raw[entries+48] ^= 1 }, want: []string{"ONIE-BOOT", "disagree on it"}},
		{name: "diagnostics flags changed", edit: func(raw []byte) { raw[entries+128+48] ^= 1 }, want: []string{"ACME-DIAG", "disagree on it"}},
		{name: "entries cannot be read", edit: func([]byte) {}, unreadable: true, want: []string{"ONIE-BOOT", "cannot be read whole"}},
	} {
		for _, mode := range []installarg.Mode{installarg.ModeRefuse, installarg.ModeAccept} {
			t.Run(tc.name+"/"+mode.String(), func(t *testing.T) {
				damaged := withDamagedHead(raw, raw)
				tc.edit(damaged)
				disk := newMemDisk(damaged)
				if tc.unreadable {
					disk.hasFailRead = true
					disk.failReadAtLBA = 2
					disk.failReadErr = errors.New("input/output error")
				}
				geom := gptdisk.Geometry{DiskBytes: uint64(len(damaged)), SectorBytes: gptdisk.SectorBytes}
				dec := judgeDisk(disk, "/dev/sda", geom, mode, sourceHTTP)
				if tc.want == nil {
					if dec.action != actionRepairAndUpdate {
						t.Fatalf("action = %v, want actionRepairAndUpdate; msg = %q", dec.action, dec.consoleMsg)
					}
					return
				}
				if dec.action != actionRefuse {
					t.Fatalf("action = %v, want actionRefuse; msg = %q", dec.action, dec.consoleMsg)
				}
				for _, want := range tc.want {
					if !strings.Contains(dec.consoleMsg, want) {
						t.Errorf("msg = %q, want it to contain %q", dec.consoleMsg, want)
					}
				}
				if dec.fixLine != fixONIEInstaller {
					t.Errorf("fix = %q, want the fix for a disk that holds ONIE", dec.fixLine)
				}
			})
		}
	}
}

// VALIDATES: a partition that only the damaged primary names as a vendor's
// diagnostics, with the type, ID and ends the backup gives it too, refuses the
// repair under every answer.
// PREVENTS: the repair taking the -DIAG name from a partition of ONIE's.
func TestRepairKeepsTheDiagnosticsNameOfThePrimary(t *testing.T) {
	backup := runAfter([]gptfixture.Partition{gptfixture.DiagPartition("ACME", 128, 1023)})
	primary := runAfter([]gptfixture.Partition{gptfixture.DiagPartition("ACME-DIAG", 128, 1023)})
	raw := withDamagedHead(withUsablePersistent(t, &backup), primary.Image())
	geom := gptdisk.Geometry{DiskBytes: uint64(len(raw)), SectorBytes: gptdisk.SectorBytes}
	for _, mode := range []installarg.Mode{installarg.ModeRefuse, installarg.ModeAccept} {
		dec := judgeDisk(newMemDisk(raw), "/dev/sda", geom, mode, sourceHTTP)
		if dec.action != actionRefuse {
			t.Fatalf("mode %s: action = %v, want actionRefuse; msg = %q", mode, dec.action, dec.consoleMsg)
		}
		if !strings.Contains(dec.consoleMsg, `"ACME-DIAG"`) {
			t.Errorf("mode %s: msg = %q, want it to name ACME-DIAG", mode, dec.consoleMsg)
		}
		if dec.fixLine != fixONIEInstaller {
			t.Errorf("mode %s: fix = %q, want the fix for a disk that holds ONIE", mode, dec.fixLine)
		}
	}
}

// TestStoppedTableWriteOfZeNeedsNoAnswer stops each writer of the table on an
// installed disk after every part of every write: a single sector after each of
// its first bytes, which hold the whole header, and a longer write after each
// sector.
//
// VALIDATES: under refuse, every such disk is updated, or repaired and updated.
// PREVENTS: a stopped growth or repair of Ze's own table, also over a backup
// table of other partition sizes, being taken for another system.
func TestStoppedTableWriteOfZeNeedsNoAnswer(t *testing.T) {
	const diskBytes = otherDataSectors * gptdisk.SectorBytes
	geom := gptdisk.Geometry{DiskBytes: diskBytes, SectorBytes: gptdisk.SectorBytes}
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	_, otherSizes := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344, rootSectors: 96})
	onDisk := func(raw []byte) []byte {
		if len(raw) < len(img) {
			t.Fatalf("the disk holds %d bytes, below the image of %d", len(raw), len(img))
		}
		copy(raw, img)
		return raw
	}
	otherSizes.DiskSectors = otherDataSectors
	grow := func(disk gptdisk.Disk) error {
		_, err := gptdisk.Grow(disk, geom, gptdisk.PersistentPartition)
		return err
	}
	grown := newMemDisk(onDisk(make([]byte, diskBytes)))
	if err := grow(grown); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		start []byte
		write func(disk gptdisk.Disk) error
	}{
		{name: "growth", start: onDisk(make([]byte, diskBytes)), write: grow},
		{name: "growth over a backup of other sizes", start: onDisk(otherSizes.Image()), write: grow},
		{name: "repair", start: withDamagedHead(grown.data, grown.data), write: func(disk gptdisk.Disk) error {
			return gptdisk.RewritePrimaryFromBackup(disk, geom)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorded := newMemDisk(tc.start)
			if err := tc.write(recorded); err != nil {
				t.Fatal(err)
			}
			disk := newMemDisk(tc.start)
			repairs := 0
			for index, write := range recorded.writes {
				cuts := []int{len(write.data)}
				if len(write.data) == gptdisk.SectorBytes {
					for cut := range 96 {
						cuts = append(cuts, cut)
					}
				}
				for cut := gptdisk.SectorBytes; cut < len(write.data); cut += gptdisk.SectorBytes {
					cuts = append(cuts, cut)
				}
				before := bytes.Clone(disk.data[write.offset : write.offset+int64(len(write.data))])
				for _, cut := range cuts {
					copy(disk.data[write.offset:], before)
					copy(disk.data[write.offset:], write.data[:cut])
					dec := judgeDisk(disk, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
					switch dec.action {
					case actionUpdate:
					case actionRepairAndUpdate:
						repairs++
					case actionRefuse, actionFirstInstall, actionResumeFirstInstall, actionReformat, actionInspectHeadForMark:
						t.Fatalf("write %d stopped after %d bytes: action = %v, msg = %q", index, cut, dec.action, dec.consoleMsg)
					}
				}
				copy(disk.data[write.offset:], write.data)
			}
			if repairs == 0 {
				t.Fatal("no stop left a damaged primary table, so this proves nothing about the repair")
			}
		})
	}
}
