// Design: docs/architecture/appliance/on-device-installer.md -- placement of an appliance run on a shared GPT disk

package gptdisk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bootcode"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/test/gptfixture"
	"github.com/ze-software/ze/internal/thirdparty/fat"
)

// placeTestDisk is an in-memory 512-byte-sector Disk that records every read,
// write, and sync, and lets tests stop or inspect exact write ordering.
type placeTestDisk struct {
	data      []byte
	reads     int
	writes    []writeRecord
	syncCount int
}

type writeRecord struct {
	offset int64
	data   []byte
	syncAt int
}

func newPlaceTestDisk(data []byte) *placeTestDisk {
	return &placeTestDisk{data: bytes.Clone(data)}
}

func (d *placeTestDisk) ReadAt(p []byte, off int64) (int, error) {
	d.reads++
	if off < 0 || off >= int64(len(d.data)) {
		return 0, errors.New("read out of bounds")
	}
	return copy(p, d.data[off:]), nil
}

func (d *placeTestDisk) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(p)) > int64(len(d.data)) {
		return 0, errors.New("write out of bounds")
	}
	d.writes = append(d.writes, writeRecord{
		offset: off,
		data:   bytes.Clone(p),
		syncAt: d.syncCount,
	})
	return copy(d.data[off:], p), nil
}

func (d *placeTestDisk) Sync() error {
	d.syncCount++
	return nil
}

func (d *placeTestDisk) resetCounters() {
	d.reads = 0
	d.writes = nil
	d.syncCount = 0
}

func loadPermSuperblockFixture(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join("..", "ext4fs", "testdata", "superblock-metadata-csum.bin")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read superblock fixture: %v", err)
	}
	if len(data) != 1024 {
		t.Fatalf("fixture len = %d, want 1024", len(data))
	}
	return data
}

func buildTestBootFAT(t *testing.T, bootGUID [16]byte, mutate func(files map[string]string)) []byte {
	t.Helper()
	id := bootcode.FormatGPTPartUUID(bootGUID)
	cmdline := "console=tty1 root=PARTUUID=" + id + "/PARTNROFF=1 ro " + strings.Repeat(" ", 16) + "\n"
	loader := "title gokrazy\nlinux /vmlinuz\noptions " + cmdline
	files := map[string]string{
		bootcode.CmdlinePath:     cmdline,
		bootcode.LoaderEntryPath: loader,
	}
	if mutate != nil {
		mutate(files)
	}
	var buf bytes.Buffer
	fw, err := fat.NewWriter(&buf)
	if err != nil {
		t.Fatalf("fat.NewWriter: %v", err)
	}
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if err := fw.Mkdir("/loader", now); err != nil {
		t.Fatalf("Mkdir /loader: %v", err)
	}
	if err := fw.Mkdir("/loader/entries", now); err != nil {
		t.Fatalf("Mkdir /loader/entries: %v", err)
	}
	for name, body := range files {
		w, err := fw.File(name, now)
		if err != nil {
			t.Fatalf("File %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("Write %s: %v", name, err)
		}
	}
	if err := fw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	return buf.Bytes()
}

type testImageOpts struct {
	host        uint32
	bootSectors uint64
	rootSectors uint64
	permSectors uint64
	bootRaw     []byte
	permSB      []byte
	noPermSB    bool
}

func buildTestImage(t *testing.T, opts testImageOpts) []byte {
	t.Helper()
	if opts.bootSectors == 0 {
		opts.bootSectors = 128
	}
	if opts.rootSectors == 0 {
		opts.rootSectors = 64
	}
	if opts.permSectors == 0 {
		opts.permSectors = 64
	}
	bootFirst := uint64(64)
	bootLast := bootFirst + opts.bootSectors - 1
	rootAFirst := bootLast + 1
	rootALast := rootAFirst + opts.rootSectors - 1
	rootBFirst := rootALast + 1
	rootBLast := rootBFirst + opts.rootSectors - 1
	permFirst := rootBLast + 1
	permLast := permFirst + opts.permSectors - 1
	layout := gptfixture.Layout{
		EntryCount:  128,
		FirstUsable: 34,
		DiskGUID:    [16]byte{0xaa, 0xbb, 0xcc, 0xdd, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12},
		DiskSectors: permLast + 1 + 32 + 1,
		Partitions: []gptfixture.Partition{
			{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(opts.host, 1), First: bootFirst, Last: bootLast, Name: "boot"},
			{Type: gptfixture.TypeLinuxRootAMD64, GUID: gptfixture.GokrazyGUID(opts.host, 2), First: rootAFirst, Last: rootALast, Name: "rootA"},
			{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(opts.host, 3), First: rootBFirst, Last: rootBLast, Name: "rootB"},
			{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(opts.host, 4), First: permFirst, Last: permLast, Name: "perm"},
		},
	}
	img := layout.Image()
	// Put recognizable MBR boot code in bytes 0..439.
	for i := range 440 {
		img[i] = byte(0x50 + (i % 17))
	}
	bootBytes := opts.bootRaw
	if bootBytes == nil {
		bootBytes = buildTestBootFAT(t, layout.Partitions[0].GUID, nil)
	}
	if len(bootBytes) > int(opts.bootSectors*SectorBytes) {
		t.Fatalf("boot FAT %d bytes exceeds boot partition %d bytes", len(bootBytes), opts.bootSectors*SectorBytes)
	}
	copy(img[bootFirst*SectorBytes:], bootBytes)
	copy(img[rootAFirst*SectorBytes:], bytes.Repeat([]byte{0xA1}, int(opts.rootSectors*SectorBytes)))
	copy(img[rootBFirst*SectorBytes:], bytes.Repeat([]byte{0xB2}, int(opts.rootSectors*SectorBytes)))
	if !opts.noPermSB {
		sb := opts.permSB
		if sb == nil {
			sb = loadPermSuperblockFixture(t)
		}
		copy(img[permFirst*SectorBytes+1024:], sb)
	}
	return img
}

func foreignONIEPartitions() []gptfixture.Partition {
	return []gptfixture.Partition{
		{
			Type:  gptfixture.TypeGRUBBoot,
			GUID:  [16]byte{0x11, 0x11, 0x11, 0x11, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1},
			First: 34,
			Last:  65,
			Name:  "GRUB-BOOT",
		},
		{
			Type:  gptfixture.TypeONIEBoot,
			GUID:  [16]byte{0x22, 0x22, 0x22, 0x22, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2},
			First: 66,
			Last:  129,
			Name:  "ONIE-BOOT",
		},
		{
			Type:       gptfixture.TypeLinuxFilesystem,
			GUID:       [16]byte{0x33, 0x33, 0x33, 0x33, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 3},
			First:      130,
			Last:       161,
			Attributes: 1,
			Name:       "ACME-DIAG",
		},
	}
}

func seedForeignData(disk []byte, parts []gptfixture.Partition) {
	for i, part := range parts {
		fill := byte(0xD0 + i)
		for off := part.First * SectorBytes; off < (part.Last+1)*SectorBytes; off++ {
			disk[off] = fill ^ byte(off%251)
		}
	}
}

// TestPlaceAfterForeignPartitions verifies placement appends Ze's four
// partitions after GRUB-BOOT, ONIE-BOOT, and ACME-DIAG without modifying any
// foreign entry or foreign sector.
//
// RFC requirement: ONIE-NOS-INTERFACE-x-2 positive -- the diagnostics partition entry and its sectors remain byte-for-byte identical after placement and Perform.
// RFC requirement: ONIE-NOS-INTERFACE-x-4 positive -- the ONIE-BOOT entry and its sectors remain byte-for-byte identical after placement and Perform.
func TestPlaceAfterForeignPartitions(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 0x11223344})
	needed := uint64(128 + 64 + 64 + 64)
	foreign := foreignONIEPartitions()
	layout := gptfixture.WithForeign(foreign, needed+16)
	raw := layout.Image()
	seedForeignData(raw, foreign)
	beforeForeign := bytes.Clone(raw)

	disk := newPlaceTestDisk(raw)
	geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}
	plan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place: %v", err)
	}
	if plan.TableWrite != TableWriteAppend {
		t.Fatalf("TableWrite = %v, want TableWriteAppend", plan.TableWrite)
	}
	if plan.PersistentAction != PersistentActionFirstInstall || plan.PersistentEntry != 7 {
		t.Fatalf("got action=%v entry=%d, want FirstInstall entry=7", plan.PersistentAction, plan.PersistentEntry)
	}
	mbrCode, err := Perform(&plan, disk, bytes.NewReader(img))
	if err != nil {
		t.Fatalf("Perform: %v", err)
	}
	if !bytes.Equal(mbrCode, img[:440]) {
		t.Fatal("returned MBR boot code does not match image bytes 0..439")
	}
	// MBR sector 0 must never be written by Place or Perform.
	if !bytes.Equal(disk.data[:SectorBytes], beforeForeign[:SectorBytes]) {
		t.Fatal("sector 0 (MBR) was modified")
	}
	// Foreign partition sectors must remain byte for byte identical.
	for _, part := range foreign {
		start := part.First * SectorBytes
		end := (part.Last + 1) * SectorBytes
		if !bytes.Equal(disk.data[start:end], beforeForeign[start:end]) {
			t.Errorf("foreign partition %s sectors [%d:%d] modified", part.Name, part.First, part.Last)
		}
	}
	// Both GPT copies must parse and keep foreign entries intact.
	primary, err := Parse(disk, geom.DiskBytes)
	if err != nil {
		t.Fatalf("Parse primary after Place: %v", err)
	}
	backup, err := parseAt(disk, geom.DiskBytes, geom.DiskBytes/SectorBytes-1)
	if err != nil {
		t.Fatalf("parseAt backup after Place: %v", err)
	}
	if len(primary.Entries) != 7 || len(backup.Entries) != 7 {
		t.Fatalf("got %d primary / %d backup entries, want 7", len(primary.Entries), len(backup.Entries))
	}
	for i := range 3 {
		if primary.Entries[i].Number != i+1 ||
			primary.Entries[i].Type != foreign[i].Type ||
			primary.Entries[i].GUID != foreign[i].GUID ||
			primary.Entries[i].FirstLBA != foreign[i].First ||
			primary.Entries[i].LastLBA != foreign[i].Last ||
			primary.Entries[i].Attributes != foreign[i].Attributes {
			t.Errorf("foreign entry %d changed: %+v", i+1, primary.Entries[i])
		}
	}
	// Confirm the appended run starts at entry 4, sector 162, and has a whole superblock.
	if primary.Entries[3].Number != 4 || primary.Entries[3].FirstLBA != 162 {
		t.Errorf("appended boot entry = %+v, want number=4 first=162", primary.Entries[3])
	}
	for i := range 4 {
		wantGUID := gptfixture.GokrazyGUID(0x11223344, byte(i+1))
		if primary.Entries[3+i].GUID != wantGUID {
			t.Errorf("entry %d GUID = %x, want %x", 4+i, primary.Entries[3+i].GUID, wantGUID)
		}
	}
	perm := primary.Entries[6]
	if _, err := ext4fs.ReadSuperblock(ioSection(disk.data, perm)); err != nil {
		t.Fatalf("persistent superblock after Perform invalid: %v", err)
	}
}

func ioSection(disk []byte, entry Entry) *bytes.Reader {
	return bytes.NewReader(disk[entry.OffsetBytes() : entry.OffsetBytes()+entry.SizeBytes()])
}

// TestPlaceRefusesWithoutRoom verifies AC-7: one sector short of room refuses
// before any write, leaving ONIE-BOOT and diagnostics partitions untouched.
//
// RFC requirement: ONIE-NOS-INTERFACE-x-2 negative -- refuses before writing when no room exists beside a diagnostics partition.
// RFC requirement: ONIE-NOS-INTERFACE-x-4 negative -- refuses before writing when no room exists beside ONIE-BOOT.
func TestPlaceRefusesWithoutRoom(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 0x11223344})
	needed := uint64(128 + 64 + 64 + 64)
	foreign := foreignONIEPartitions()
	layout := gptfixture.WithForeign(foreign, needed-1)
	raw := layout.Image()
	seedForeignData(raw, foreign)
	disk := newPlaceTestDisk(raw)
	geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}

	_, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if !errors.Is(err, ErrNoRoom) {
		t.Fatalf("err = %v, want ErrNoRoom", err)
	}
	var roomErr *NoRoomError
	if !errors.As(err, &roomErr) {
		t.Fatalf("err %v is not *NoRoomError", err)
	}
	if roomErr.FreeSectors != needed-1 || roomErr.NeededSectors != needed {
		t.Errorf("NoRoomError = %+v, want free=%d needed=%d", roomErr, needed-1, needed)
	}
	if len(disk.writes) != 0 {
		t.Fatalf("expected 0 writes on refusal, got %d", len(disk.writes))
	}
	if !bytes.Equal(disk.data, raw) {
		t.Fatal("disk bytes changed on refusal")
	}
}

func TestPlaceRefusesAnImageWithoutARootArgument(t *testing.T) {
	bootGUID := gptfixture.GokrazyGUID(0x55667788, 1)
	otherID := bootcode.FormatGPTPartUUID(gptfixture.GokrazyGUID(0xdeadbeef, 1))
	badBoots := []struct {
		name string
		raw  []byte
	}{
		{name: "not FAT", raw: bytes.Repeat([]byte{0xcc}, 128*SectorBytes)},
		{name: "missing cmdline", raw: buildTestBootFAT(t, bootGUID, func(f map[string]string) { delete(f, bootcode.CmdlinePath) })},
		{name: "missing loader entry", raw: buildTestBootFAT(t, bootGUID, func(f map[string]string) { delete(f, bootcode.LoaderEntryPath) })},
		{name: "no root= in cmdline", raw: buildTestBootFAT(t, bootGUID, func(f map[string]string) { f[bootcode.CmdlinePath] = "console=tty1\n" })},
		{name: "two root= in cmdline", raw: buildTestBootFAT(t, bootGUID, func(f map[string]string) {
			f[bootcode.CmdlinePath] = "root=PARTUUID=" + otherID + "/PARTNROFF=1 root=PARTUUID=" + otherID + "/PARTNROFF=1\n"
		})},
		{name: "wrong boot ID", raw: buildTestBootFAT(t, bootGUID, func(f map[string]string) {
			f[bootcode.CmdlinePath] = "root=PARTUUID=" + otherID + "/PARTNROFF=1\n"
		})},
	}

	foreign := foreignONIEPartitions()
	needed := uint64(128 + 64 + 64 + 64)
	noZeRaw := gptfixture.WithForeign(foreign, needed+16).Image()

	// Also build a disk that already holds a valid run.
	goodImg := buildTestImage(t, testImageOpts{host: 0x55667788})
	runRaw := gptfixture.WithForeign(foreign, needed+16).Image()
	runDisk := newPlaceTestDisk(runRaw)
	geom := Geometry{DiskBytes: uint64(len(runRaw)), SectorBytes: SectorBytes}
	p, err := Place(runDisk, geom, bytes.NewReader(goodImg), uint64(len(goodImg)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("seed run Place: %v", err)
	}
	if _, err := Perform(&p, runDisk, bytes.NewReader(goodImg)); err != nil {
		t.Fatalf("seed run Perform: %v", err)
	}

	for _, tc := range badBoots {
		t.Run("no-ze/"+tc.name, func(t *testing.T) {
			img := buildTestImage(t, testImageOpts{host: 0x55667788, bootRaw: tc.raw})
			disk := newPlaceTestDisk(noZeRaw)
			_, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			if !errors.Is(err, bootcode.ErrInvalidBootRootArg) {
				t.Fatalf("err = %v, want ErrInvalidBootRootArg", err)
			}
			if len(disk.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(disk.writes))
			}
		})
		t.Run("with-run/"+tc.name, func(t *testing.T) {
			img := buildTestImage(t, testImageOpts{host: 0x55667788, bootRaw: tc.raw})
			disk := newPlaceTestDisk(runDisk.data)
			_, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			if !errors.Is(err, bootcode.ErrInvalidBootRootArg) {
				t.Fatalf("err = %v, want ErrInvalidBootRootArg", err)
			}
			if len(disk.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(disk.writes))
			}
		})
	}
}

func TestPlaceTakesABootPartitionAnUninstallLeft(t *testing.T) {
	for _, tc := range []struct {
		name    string
		oldHost uint32
		newHost uint32
	}{
		{name: "same hostname", oldHost: 0x11223344, newHost: 0x11223344},
		{name: "different hostname", oldHost: 0xaaaaaaaa, newHost: 0xbbbbbbbb},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := buildTestImage(t, testImageOpts{host: tc.newHost})
			foreign := foreignONIEPartitions()[:2]
			lone := gptfixture.Partition{
				Type:  gptfixture.TypeEFISystem,
				GUID:  gptfixture.GokrazyGUID(tc.oldHost, 1),
				First: 130,
				Last:  257,
				Name:  "boot",
			}
			raw := gptfixture.WithForeign(append(foreign, lone), 512).Image()
			disk := newPlaceTestDisk(raw)
			geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}

			plan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			if err != nil {
				t.Fatalf("Place: %v", err)
			}
			if plan.TableWrite != TableWriteAppend || !plan.WritePersistent || plan.PersistentEntry != 6 {
				t.Fatalf("unexpected plan: %+v", plan)
			}
			// Mark write must precede table writes and be synced.
			markSectorLBA := uint64(130+128+64+64) + 2
			if len(disk.writes) == 0 || disk.writes[0].offset != int64(markSectorLBA*SectorBytes) {
				t.Fatalf("first write was not the in-progress mark at sector %d", markSectorLBA)
			}
			if disk.writes[1].syncAt <= disk.writes[0].syncAt {
				t.Fatal("mark write was not synced before table write")
			}

			// Stopping before Perform leaves the mark on disk; a second Place resumes it.
			disk2 := newPlaceTestDisk(disk.data)
			resumed, err := Place(disk2, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			if err != nil {
				t.Fatalf("resume Place: %v", err)
			}
			if resumed.PersistentAction != PersistentActionResumedFirstInstall || resumed.TableWrite != TableWriteNone {
				t.Fatalf("unexpected resume plan: %+v", resumed)
			}

			if _, err := Perform(&plan, disk, bytes.NewReader(img)); err != nil {
				t.Fatalf("Perform: %v", err)
			}
			parsed, err := Parse(disk, geom.DiskBytes)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(parsed.Entries) != 6 || parsed.Entries[2].Number != 3 || parsed.Entries[2].FirstLBA != 130 {
				t.Fatalf("unexpected entries: %+v", parsed.Entries)
			}
			if parsed.Entries[2].GUID != gptfixture.GokrazyGUID(tc.newHost, 1) {
				t.Errorf("boot GUID = %x, want image's %x", parsed.Entries[2].GUID, gptfixture.GokrazyGUID(tc.newHost, 1))
			}
		})
	}
}

func TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 0x01020304})
	needed := uint64(128 + 64 + 64 + 64)

	for _, tc := range []struct {
		name     string
		size     uint64
		bootType [16]byte
		free     uint64
		wantErr  error
	}{
		{name: "smaller EFI System exact fit", size: 32, bootType: gptfixture.TypeEFISystem, free: needed - 32},
		{name: "larger XBOOTLDR exact fit", size: 200, bootType: gptfixture.TypeExtendedBootLoader, free: needed - 200},
		{name: "one sector short", size: 128, bootType: gptfixture.TypeEFISystem, free: needed - 128 - 1, wantErr: ErrNoRoom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lone := gptfixture.Partition{
				Type:  tc.bootType,
				GUID:  gptfixture.GokrazyGUID(0x99887766, 1),
				First: 34,
				Last:  34 + tc.size - 1,
				Name:  "boot",
			}
			raw := gptfixture.WithForeign([]gptfixture.Partition{lone}, tc.free).Image()
			disk := newPlaceTestDisk(raw)
			geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}
			_, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if re, ok := errors.AsType[*NoRoomError](err); ok {
					if re.FreeFirstLBA != 34 || re.FreeSectors != needed-1 || re.NeededSectors != needed {
						t.Errorf("NoRoomError = %+v, want first=34 free=%d needed=%d", re, needed-1, needed)
					}
				}
				if len(disk.writes) != 0 {
					t.Fatalf("expected 0 writes on refusal, got %d", len(disk.writes))
				}
				return
			}
			if err != nil {
				t.Fatalf("Place: %v", err)
			}
		})
	}

	// ONIE's EFI system partition followed by ONIE-BOOT is never taken as a lone Ze boot partition.
	t.Run("ONIE ESP with ONIE-BOOT after it stays foreign", func(t *testing.T) {
		esp := gptfixture.Partition{
			Type:  gptfixture.TypeEFISystem,
			GUID:  gptfixture.GokrazyGUID(0x11111111, 1),
			First: 34,
			Last:  65,
			Name:  "EFI",
		}
		onie := gptfixture.Partition{
			Type:  gptfixture.TypeONIEBoot,
			GUID:  [16]byte{2, 2, 2, 2},
			First: 66,
			Last:  129,
			Name:  "ONIE-BOOT",
		}
		raw := gptfixture.WithForeign([]gptfixture.Partition{esp, onie}, needed+32).Image()
		j, err := Judge(newPlaceTestDisk(raw), Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes})
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		if j.Layout != LayoutZeOutsideRun {
			t.Fatalf("Layout = %v, want LayoutZeOutsideRun", j.Layout)
		}
		// Non-gokrazy EFI system partition is ignored as foreign (LayoutNoZe).
		foreignESP := esp
		foreignESP.GUID = [16]byte{9, 9, 9, 9}
		raw2 := gptfixture.WithForeign([]gptfixture.Partition{foreignESP, onie}, needed+32).Image()
		j2, err := Judge(newPlaceTestDisk(raw2), Geometry{DiskBytes: uint64(len(raw2)), SectorBytes: SectorBytes})
		if err != nil {
			t.Fatalf("Judge foreign ESP: %v", err)
		}
		if j2.Layout != LayoutNoZe {
			t.Fatalf("Layout = %v, want LayoutNoZe", j2.Layout)
		}
	})

	// Boundary: entry number of lone boot partition at entryCount-3 vs entryCount-2.
	t.Run("entry count boundary", func(t *testing.T) {
		makeDiskWithLoneAt := func(entryNum int) []byte {
			layout := gptfixture.WithForeign(nil, needed+64)
			raw := layout.Image()
			// Write lone boot directly into slot entryNum-1.
			array := raw[2*SectorBytes : 2*SectorBytes+128*entryBytes]
			slot := array[(entryNum-1)*entryBytes : entryNum*entryBytes]
			copy(slot[0:16], gptfixture.TypeEFISystem[:])
			g := gptfixture.GokrazyGUID(0x44444444, 1)
			copy(slot[16:32], g[:])
			binary.LittleEndian.PutUint64(slot[32:40], 34)
			binary.LittleEndian.PutUint64(slot[40:48], 65)
			// Recompute header and backup CRCs via tableCopies helper.
			d := newPlaceTestDisk(raw)
			hdr := bytes.Clone(raw[SectorBytes : 2*SectorBytes])
			tc := tableCopies{
				original:   hdr,
				entries:    bytes.Clone(array),
				arrayBytes: len(array),
				lastUsable: layout.LastUsable(),
				backupLBA:  layout.DiskSectors - 1,
			}
			_ = tc.writeBackup(d)
			_ = tc.writePrimary(d)
			return d.data
		}

		// Last valid: 125 (128-3)
		okRaw := makeDiskWithLoneAt(125)
		jOK, err := Judge(newPlaceTestDisk(okRaw), Geometry{DiskBytes: uint64(len(okRaw)), SectorBytes: SectorBytes})
		if err != nil {
			t.Fatalf("Judge 125: %v", err)
		}
		if jOK.Layout != LayoutLoneBoot || jOK.Entry != 125 {
			t.Fatalf("entry 125: got layout=%v entry=%d, want LoneBoot 125", jOK.Layout, jOK.Entry)
		}

		// Invalid above: 126 (128-2)
		badRaw := makeDiskWithLoneAt(126)
		jBad, err := Judge(newPlaceTestDisk(badRaw), Geometry{DiskBytes: uint64(len(badRaw)), SectorBytes: SectorBytes})
		if err != nil {
			t.Fatalf("Judge 126: %v", err)
		}
		if jBad.Layout != LayoutZeOutsideRun || jBad.Entry != 126 {
			t.Fatalf("entry 126: got layout=%v entry=%d, want ZeOutsideRun 126", jBad.Layout, jBad.Entry)
		}
	})

	// Refusal on invalid lone boot partition type.
	t.Run("invalid type refused", func(t *testing.T) {
		bad := gptfixture.Partition{
			Type:  gptfixture.TypeLinuxFilesystem,
			GUID:  gptfixture.GokrazyGUID(0x33333333, 1),
			First: 34,
			Last:  65,
		}
		raw := gptfixture.WithForeign([]gptfixture.Partition{bad}, needed+32).Image()
		j, err := Judge(newPlaceTestDisk(raw), Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes})
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		if j.Layout != LayoutZeOutsideRun || j.FailedCondition == "" {
			t.Fatalf("got layout=%v cond=%q, want ZeOutsideRun with condition", j.Layout, j.FailedCondition)
		}
	})
}

func TestPlaceWritesTheBootTypeItIsGiven(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 0x0a0b0c0d})
	needed := uint64(128 + 64 + 64 + 64)
	foreign := foreignONIEPartitions()

	t.Run("missing boot type refused before read", func(t *testing.T) {
		disk := newPlaceTestDisk(gptfixture.WithForeign(foreign, needed+16).Image())
		_, err := Place(disk, Geometry{DiskBytes: uint64(len(disk.data)), SectorBytes: SectorBytes}, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeUnspecified)
		if !errors.Is(err, ErrInvalidPlacementInput) {
			t.Fatalf("err = %v, want ErrInvalidPlacementInput", err)
		}
		if disk.reads != 0 || len(disk.writes) != 0 {
			t.Fatalf("expected 0 reads/writes, got reads=%d writes=%d", disk.reads, len(disk.writes))
		}
	})

	t.Run("missing reformat answer refused before read", func(t *testing.T) {
		disk := newPlaceTestDisk(gptfixture.WithForeign(foreign, needed+16).Image())
		_, err := Place(disk, Geometry{DiskBytes: uint64(len(disk.data)), SectorBytes: SectorBytes}, bytes.NewReader(img), uint64(len(img)), ReformatAnswerUnspecified, BootTypeEFISystem)
		if !errors.Is(err, ErrInvalidPlacementInput) {
			t.Fatalf("err = %v, want ErrInvalidPlacementInput", err)
		}
		if disk.reads != 0 || len(disk.writes) != 0 {
			t.Fatalf("expected 0 reads/writes, got reads=%d writes=%d", disk.reads, len(disk.writes))
		}
	})

	for _, bt := range []BootPartitionType{BootTypeEFISystem, BootTypeExtendedBootLoader} {
		wantType, _ := bt.GUID()
		raw := gptfixture.WithForeign(foreign, needed+16).Image()
		disk := newPlaceTestDisk(raw)
		geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}
		plan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, bt)
		if err != nil {
			t.Fatalf("Place(%v): %v", bt, err)
		}
		if _, err := Perform(&plan, disk, bytes.NewReader(img)); err != nil {
			t.Fatalf("Perform(%v): %v", bt, err)
		}
		table, err := Parse(disk, geom.DiskBytes)
		if err != nil {
			t.Fatalf("Parse(%v): %v", bt, err)
		}
		if table.Entries[3].Type != wantType {
			t.Errorf("boot type = %x, want %x", table.Entries[3].Type, wantType)
		}

		// Update given the opposite boot type must write no table and preserve the existing boot type.
		other := BootTypeExtendedBootLoader
		if bt == BootTypeExtendedBootLoader {
			other = BootTypeEFISystem
		}
		disk.resetCounters()
		updPlan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, other)
		if err != nil {
			t.Fatalf("update Place: %v", err)
		}
		if updPlan.TableWrite != TableWriteNone || len(disk.writes) != 0 {
			t.Fatalf("update wrote table: tableWrite=%v writes=%d", updPlan.TableWrite, len(disk.writes))
		}
		tableAfter, _ := Parse(disk, geom.DiskBytes)
		if tableAfter.Entries[3].Type != wantType {
			t.Errorf("update changed boot type to %x, want %x", tableAfter.Entries[3].Type, wantType)
		}
	}
}

// TestPlaceSyncsBeforeTheLastCopy verifies Perform writes the superblock's
// fourth sector (containing s_checksum) before a sync, and writes the third
// sector (512 bytes, containing s_magic) last, followed by a second sync.
//
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-19 positive -- the 1024-byte superblock spans sectors 2 and 3; sector 3 is synced before sector 2 is written last and synced again.
func TestPlaceSyncsBeforeTheLastCopy(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 0x01020304})
	needed := uint64(128 + 64 + 64 + 64)
	raw := gptfixture.WithForeign(foreignONIEPartitions(), needed+16).Image()
	disk := newPlaceTestDisk(raw)
	geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}

	plan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place: %v", err)
	}
	disk.resetCounters()
	if _, err := Perform(&plan, disk, bytes.NewReader(img)); err != nil {
		t.Fatalf("Perform: %v", err)
	}
	if len(disk.writes) == 0 {
		t.Fatal("Perform recorded no writes")
	}
	last := disk.writes[len(disk.writes)-1]
	sbSector3Off := int64(plan.TargetEntries[3].OffsetBytes() + 1024)
	sbSector4Off := sbSector3Off + SectorBytes
	if last.offset != sbSector3Off || len(last.data) != SectorBytes {
		t.Fatalf("last write = offset %d len %d, want offset %d len %d", last.offset, len(last.data), sbSector3Off, SectorBytes)
	}
	if disk.syncCount <= last.syncAt {
		t.Fatal("expected a final sync after the last superblock sector write")
	}
	if last.syncAt == 0 {
		t.Fatal("expected a sync before the last superblock sector write")
	}
	wroteSector4BeforeSync := false
	for _, w := range disk.writes[:len(disk.writes)-1] {
		if w.offset <= sbSector4Off && w.offset+int64(len(w.data)) >= sbSector4Off+SectorBytes {
			if w.syncAt < last.syncAt {
				wroteSector4BeforeSync = true
			}
		}
	}
	if !wroteSector4BeforeSync {
		t.Fatal("superblock fourth sector (s_checksum) was not written and synced before the third sector")
	}
}

// TestPlaceMarkIsNeverASuperblock verifies neither mark sector contains the
// ext4 magic signature at offset 1024+0x38.
//
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Layout-1 positive -- reading the partition at offset 1024 reaches the mark sector.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-6 positive -- bytes 56..57 (0x38) of both marks are zero, so ReadSuperblock returns ErrNotExt4.
func TestPlaceMarkIsNeverASuperblock(t *testing.T) {
	diskID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	for _, kind := range []MarkKind{MarkFirstInstall, MarkReformat} {
		sector, lba := BuildMark(kind, diskID, 1000)
		if lba != 1002 {
			t.Fatalf("BuildMark lba = %d, want 1002", lba)
		}
		if len(sector) != SectorBytes {
			t.Fatalf("BuildMark len = %d, want %d", len(sector), SectorBytes)
		}
		if sector[56] != 0 || sector[57] != 0 {
			t.Fatalf("mark kind %v has non-zero magic bytes %x %x", kind, sector[56], sector[57])
		}
		part := make([]byte, 2048)
		copy(part[1024:], sector)
		if _, err := ext4fs.ReadSuperblock(bytes.NewReader(part)); !errors.Is(err, ext4fs.ErrNotExt4) {
			t.Fatalf("ReadSuperblock(mark %v) = %v, want ErrNotExt4", kind, err)
		}
	}
}

// TestPlaceRefusesAnImageWithoutAPersistentFilesystem verifies AC-17: images
// lacking ext4, metadata_csum, or a valid checksum are refused whenever the
// plan writes the persistent partition, and accepted on an update.
//
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16 positive -- a valid metadata_csum superblock allows a first install.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16 negative -- a superblock lacking metadata_csum (bit 0x400) or failing its checksum is refused before any write.
func TestPlaceRefusesAnImageWithoutAPersistentFilesystem(t *testing.T) {
	fixture := loadPermSuperblockFixture(t)
	noCsum := bytes.Clone(fixture)
	ro := binary.LittleEndian.Uint32(noCsum[0x64:])
	binary.LittleEndian.PutUint32(noCsum[0x64:], ro&^uint32(ext4fs.ROCompatMetadataCsum))
	badCsum := bytes.Clone(fixture)
	badCsum[0x3fc] ^= 0xff

	badImages := []struct {
		name    string
		img     []byte
		wantErr error
	}{
		{name: "no ext4", img: buildTestImage(t, testImageOpts{host: 1, noPermSB: true}), wantErr: ext4fs.ErrNotExt4},
		{name: "no metadata_csum", img: buildTestImage(t, testImageOpts{host: 1, permSB: noCsum}), wantErr: ErrInvalidImage},
		{name: "bad checksum", img: buildTestImage(t, testImageOpts{host: 1, permSB: badCsum}), wantErr: ext4fs.ErrInvalidChecksum},
	}

	needed := uint64(128 + 64 + 64 + 64)
	foreign := foreignONIEPartitions()
	freshRaw := gptfixture.WithForeign(foreign, needed+16).Image()
	geom := Geometry{DiskBytes: uint64(len(freshRaw)), SectorBytes: SectorBytes}

	// Build a usable installed disk.
	goodImg := buildTestImage(t, testImageOpts{host: 1})
	usableDisk := newPlaceTestDisk(freshRaw)
	p, err := Place(usableDisk, geom, bytes.NewReader(goodImg), uint64(len(goodImg)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("seed Place: %v", err)
	}
	if _, err := Perform(&p, usableDisk, bytes.NewReader(goodImg)); err != nil {
		t.Fatalf("seed Perform: %v", err)
	}

	for _, tc := range badImages {
		t.Run("first-install/"+tc.name, func(t *testing.T) {
			disk := newPlaceTestDisk(freshRaw)
			_, err := Place(disk, geom, bytes.NewReader(tc.img), uint64(len(tc.img)), ReformatRefuse, BootTypeEFISystem)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if len(disk.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(disk.writes))
			}
		})
		t.Run("update-ignores-image-perm/"+tc.name, func(t *testing.T) {
			disk := newPlaceTestDisk(usableDisk.data)
			plan, err := Place(disk, geom, bytes.NewReader(tc.img), uint64(len(tc.img)), ReformatRefuse, BootTypeEFISystem)
			if err != nil {
				t.Fatalf("update Place refused image: %v", err)
			}
			if plan.WritePersistent || plan.PersistentAction != PersistentActionKept {
				t.Fatalf("unexpected update plan: %+v", plan)
			}
		})
	}
}

func TestPlaceRefusesASectorSizeOtherThan512(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 1})
	raw := gptfixture.WithForeign(foreignONIEPartitions(), 512).Image()
	for _, size := range []uint32{0, 511, 513, 4096} {
		disk := newPlaceTestDisk(raw)
		_, err := Place(disk, Geometry{DiskBytes: uint64(len(raw)), SectorBytes: size}, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
		if !errors.Is(err, ErrUnsupportedDisk) {
			t.Errorf("sector size %d: err = %v, want ErrUnsupportedDisk", size, err)
		}
		if disk.reads != 0 || len(disk.writes) != 0 {
			t.Errorf("sector size %d: expected 0 reads/writes, got reads=%d writes=%d", size, disk.reads, len(disk.writes))
		}
	}
}

func TestJudgeReadsOnlyTheDisk(t *testing.T) {
	needed := uint64(128 + 64 + 64 + 64)
	foreign := foreignONIEPartitions()
	freshRaw := gptfixture.WithForeign(foreign, needed+16).Image()
	geom := Geometry{DiskBytes: uint64(len(freshRaw)), SectorBytes: SectorBytes}

	disk := newPlaceTestDisk(freshRaw)
	j, err := Judge(disk, geom)
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if len(disk.writes) != 0 {
		t.Fatalf("Judge wrote %d times", len(disk.writes))
	}
	if j.Copy != TableCopyPrimary || j.Layout != LayoutNoZe {
		t.Fatalf("got copy=%v layout=%v, want Primary NoZe", j.Copy, j.Layout)
	}

	// Build a run and verify Judge reports its shift and PersistentUsable.
	img := buildTestImage(t, testImageOpts{host: 0x01020304})
	p, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place: %v", err)
	}
	if _, err := Perform(&p, disk, bytes.NewReader(img)); err != nil {
		t.Fatalf("Perform: %v", err)
	}
	disk.resetCounters()
	jRun, err := Judge(disk, geom)
	if err != nil {
		t.Fatalf("Judge run: %v", err)
	}
	if len(disk.writes) != 0 {
		t.Fatalf("Judge wrote %d times on run", len(disk.writes))
	}
	wantShift := int64(162) - int64(bootcode.PackerBootStartLBA)
	if jRun.Layout != LayoutRun || jRun.Run.PersistentEntry != 7 || jRun.Run.Shift != wantShift || jRun.Persistent.Kind != PersistentUsable {
		t.Fatalf("unexpected run judgment: %+v (want shift %d)", jRun, wantShift)
	}

	// Non-512 sector size refused before any read.
	disk.resetCounters()
	if _, err := Judge(disk, Geometry{DiskBytes: geom.DiskBytes, SectorBytes: 4096}); !errors.Is(err, ErrUnsupportedDisk) || disk.reads != 0 {
		t.Fatalf("Judge 4096: err=%v reads=%d", err, disk.reads)
	}
}

func TestPlaceActsOnTheJudgment(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 0x11223344})
	needed := uint64(128 + 64 + 64 + 64)
	raw := gptfixture.WithForeign(foreignONIEPartitions(), needed+16).Image()
	disk := newPlaceTestDisk(raw)
	geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}

	j, err := Judge(disk, geom)
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	plan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place: %v", err)
	}
	if j.Layout == LayoutNoZe && plan.PersistentAction != PersistentActionFirstInstall {
		t.Fatalf("expected FirstInstall from NoZe judgment, got %+v", plan)
	}
}

func TestMarkBuilderIsTheMarkPlacementWrites(t *testing.T) {
	diskID := [16]byte{0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x80, 0x90, 0xa0, 0xb0, 0xc0, 0xd0, 0xe0, 0xf0, 0x01}
	first, firstLBA := BuildMark(MarkFirstInstall, diskID, 500)
	reformat, reformatLBA := BuildMark(MarkReformat, diskID, 500)
	if firstLBA != 502 || reformatLBA != 502 {
		t.Fatalf("got LBAs %d/%d, want 502", firstLBA, reformatLBA)
	}
	if bytes.Equal(first[:32], reformat[:32]) {
		t.Fatal("first-install and reformat marks must differ in text field")
	}
	if !bytes.Equal(first[32:], reformat[32:]) {
		t.Fatal("first-install and reformat marks must match outside text field")
	}

	img := buildTestImage(t, testImageOpts{host: 0x01020304})
	raw := gptfixture.WithForeign(foreignONIEPartitions(), 512).Image()
	disk := newPlaceTestDisk(raw)
	geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}
	plan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place: %v", err)
	}
	wantMark, wantLBA := BuildMark(MarkFirstInstall, diskID, plan.TargetEntries[3].FirstLBA)
	gotMark := disk.data[wantLBA*SectorBytes : (wantLBA+1)*SectorBytes]
	if !bytes.Equal(gotMark, wantMark) {
		t.Fatal("mark written by Place does not match BuildMark byte for byte")
	}
	jFirst, err := Judge(disk, geom)
	if err != nil {
		t.Fatalf("Judge first mark: %v", err)
	}
	if jFirst.Persistent.Kind != PersistentFirstInstallMark {
		t.Fatalf("got %v, want PersistentFirstInstallMark", jFirst.Persistent.Kind)
	}

	// Replace with reformat mark and verify Judge reports interrupted reformat.
	refMark, _ := BuildMark(MarkReformat, diskID, plan.TargetEntries[3].FirstLBA)
	copy(disk.data[wantLBA*SectorBytes:], refMark)
	jRef, err := Judge(disk, geom)
	if err != nil {
		t.Fatalf("Judge reformat mark: %v", err)
	}
	if jRef.Persistent.Kind != PersistentInterruptedReformat {
		t.Fatalf("got %v, want PersistentInterruptedReformat", jRef.Persistent.Kind)
	}
}

func TestPlaceRecognisesOnlyAWholeZeRun(t *testing.T) {
	// Missing partition 4 -> not a whole run.
	incomplete := []gptfixture.Partition{
		{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(1, 1), First: 34, Last: 65},
		{Type: gptfixture.TypeLinuxRootAMD64, GUID: gptfixture.GokrazyGUID(1, 2), First: 66, Last: 97},
		{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(1, 3), First: 98, Last: 129},
	}
	raw := gptfixture.WithForeign(incomplete, 512).Image()
	j, err := Judge(newPlaceTestDisk(raw), Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes})
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if j.Layout != LayoutZeOutsideRun {
		t.Fatalf("incomplete run layout = %v, want LayoutZeOutsideRun", j.Layout)
	}

	// Mismatched host part -> not a whole run.
	mixed := append(append([]gptfixture.Partition(nil), incomplete...), gptfixture.Partition{
		Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(2, 4), First: 130, Last: 161,
	})
	rawMixed := gptfixture.WithForeign(mixed, 512).Image()
	jMixed, err := Judge(newPlaceTestDisk(rawMixed), Geometry{DiskBytes: uint64(len(rawMixed)), SectorBytes: SectorBytes})
	if err != nil {
		t.Fatalf("Judge mixed: %v", err)
	}
	if jMixed.Layout != LayoutZeOutsideRun {
		t.Fatalf("mixed host layout = %v, want LayoutZeOutsideRun", jMixed.Layout)
	}
}

func TestPlaceRefusesAGokrazyIDOutsideTheLastRun(t *testing.T) {
	img := buildTestImage(t, testImageOpts{host: 0x01020304})
	parts := []gptfixture.Partition{
		{Type: gptfixture.TypeGRUBBoot, GUID: [16]byte{1}, First: 34, Last: 65},
		{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(7, 1), First: 66, Last: 97},
		{Type: gptfixture.TypeLinuxRootAMD64, GUID: gptfixture.GokrazyGUID(7, 2), First: 98, Last: 129},
		{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(7, 3), First: 130, Last: 161},
		{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(7, 4), First: 162, Last: 193},
		{Type: gptfixture.TypeLinuxFilesystem, GUID: [16]byte{9}, First: 194, Last: 225},
	}
	raw := gptfixture.WithForeign(parts, 512).Image()
	disk := newPlaceTestDisk(raw)
	geom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}

	_, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if !errors.Is(err, ErrForeignZePartition) {
		t.Fatalf("err = %v, want ErrForeignZePartition", err)
	}
	if len(disk.writes) != 0 {
		t.Fatalf("expected 0 writes, got %d", len(disk.writes))
	}
}

func makeInstalledRunDisk(t *testing.T, host uint32, permExtraSectors uint64) (disk *placeTestDisk, geom Geometry, table Table, run Run) {
	t.Helper()
	foreign := foreignONIEPartitions()
	img := buildTestImage(t, testImageOpts{host: host})
	base := gptfixture.WithForeign(foreign, 2048).Image()
	seedForeignData(base, foreign)
	disk = newPlaceTestDisk(base)
	geom = Geometry{DiskBytes: uint64(len(base)), SectorBytes: SectorBytes}
	plan, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("initial Place: %v", err)
	}
	if _, err := Perform(&plan, disk, bytes.NewReader(img)); err != nil {
		t.Fatalf("initial Perform: %v", err)
	}
	if permExtraSectors > 0 {
		grown := make([]byte, len(disk.data)+int(permExtraSectors*SectorBytes))
		copy(grown, disk.data)
		disk = newPlaceTestDisk(grown)
		geom = Geometry{DiskBytes: uint64(len(grown)), SectorBytes: SectorBytes}
		if _, err := Grow(disk, geom, plan.PersistentEntry); err != nil {
			t.Fatalf("Grow: %v", err)
		}
	}
	j, err := Judge(disk, geom)
	if err != nil {
		t.Fatalf("Judge installed run: %v", err)
	}
	if j.Layout != LayoutRun {
		t.Fatalf("layout = %v, want LayoutRun", j.Layout)
	}
	disk.resetCounters()
	return disk, geom, j.Table, j.Run
}

func makeSuperblockWithoutChecksum(t *testing.T) []byte {
	t.Helper()
	sb := bytes.Clone(loadPermSuperblockFixture(t))
	roCompat := binary.LittleEndian.Uint32(sb[0x64:0x68])
	roCompat &^= ext4fs.ROCompatMetadataCsum
	binary.LittleEndian.PutUint32(sb[0x64:0x68], roCompat)
	return sb
}

func makeSuperblockBadChecksum(t *testing.T) []byte {
	t.Helper()
	sb := bytes.Clone(loadPermSuperblockFixture(t))
	sb[0x10] ^= 0x40
	return sb
}

func makeSuperblockBadChecksumType(t *testing.T) []byte {
	t.Helper()
	sb := bytes.Clone(loadPermSuperblockFixture(t))
	sb[0x175] = 2
	return sb
}

func makeSuperblockBadBlockLog(t *testing.T) []byte {
	t.Helper()
	sb := makeSuperblockWithoutChecksum(t)
	binary.LittleEndian.PutUint32(sb[0x18:0x1C], 9)
	return sb
}

type unusableSectorCase struct {
	name      string
	sector    []byte
	wantKind  PersistentKind
	wantCause bool
}

func unusableSectorCases(t *testing.T, diskID [16]byte, permFirstLBA uint64) []unusableSectorCase {
	t.Helper()
	var otherDiskID [16]byte
	copy(otherDiskID[:], diskID[:])
	otherDiskID[0] ^= 0xFF

	firstWrongDisk, _ := BuildMark(MarkFirstInstall, otherDiskID, permFirstLBA)
	firstWrongLBA, _ := BuildMark(MarkFirstInstall, diskID, permFirstLBA+8)
	firstDirtyTail, _ := BuildMark(MarkFirstInstall, diskID, permFirstLBA)
	firstDirtyTail[511] = 0x01

	reformatMark, _ := BuildMark(MarkReformat, diskID, permFirstLBA)
	reformatWrongDisk, _ := BuildMark(MarkReformat, otherDiskID, permFirstLBA)
	reformatWrongLBA, _ := BuildMark(MarkReformat, diskID, permFirstLBA+8)
	reformatDirtyTail, _ := BuildMark(MarkReformat, diskID, permFirstLBA)
	reformatDirtyTail[200] = 0x42

	destroyedMagic := bytes.Clone(loadPermSuperblockFixture(t)[:SectorBytes])
	destroyedMagic[0x38] = 0x00
	destroyedMagic[0x39] = 0x00

	noCsum := makeSuperblockWithoutChecksum(t)
	badCsum := makeSuperblockBadChecksum(t)

	return []unusableSectorCase{
		{name: "zeros", sector: make([]byte, SectorBytes), wantKind: PersistentZeros},
		{name: "destroyed-magic", sector: destroyedMagic, wantKind: PersistentOtherContent},
		{name: "first-mark-wrong-disk", sector: firstWrongDisk, wantKind: PersistentForeignMark},
		{name: "first-mark-wrong-lba", sector: firstWrongLBA, wantKind: PersistentForeignMark},
		{name: "first-mark-dirty-tail", sector: firstDirtyTail, wantKind: PersistentOtherContent},
		{name: "reformat-mark-whole", sector: reformatMark, wantKind: PersistentInterruptedReformat},
		{name: "reformat-mark-wrong-disk", sector: reformatWrongDisk, wantKind: PersistentForeignMark},
		{name: "reformat-mark-wrong-lba", sector: reformatWrongLBA, wantKind: PersistentForeignMark},
		{name: "reformat-mark-dirty-tail", sector: reformatDirtyTail, wantKind: PersistentOtherContent},
		{name: "no-metadata-csum", sector: noCsum[:SectorBytes], wantKind: PersistentNoChecksum},
		{name: "bad-checksum", sector: badCsum[:SectorBytes], wantKind: PersistentUnreadable, wantCause: true},
	}
}

func writePermSuperblockSector(disk *placeTestDisk, perm Entry, raw []byte) {
	off := int(perm.OffsetBytes() + permSuperblockSector*SectorBytes)
	clear(disk.data[off : off+1024])
	copy(disk.data[off:], raw)
}

func primaryAndBackupTableBytes(disk *placeTestDisk, geom Geometry) (primary, backup []byte) {
	total := len(disk.data)
	backupStart := total - 33*SectorBytes
	_ = geom
	return bytes.Clone(disk.data[SectorBytes : 34*SectorBytes]), bytes.Clone(disk.data[backupStart:])
}

type failingReadDisk struct {
	*placeTestDisk
	failAtLBA uint64
	failOnNth int
	hits      int
	err       error
}

func (d *failingReadDisk) ReadAt(p []byte, off int64) (int, error) {
	start := uint64(off) / SectorBytes
	end := uint64(off+int64(len(p))-1) / SectorBytes
	if d.failAtLBA >= start {
		if d.failAtLBA <= end {
			d.hits++
			if d.hits >= d.failOnNth {
				return 0, d.err
			}
		}
	}
	return d.placeTestDisk.ReadAt(p, off)
}

type readOnlyRecordDisk struct {
	data   []byte
	reads  []readRange
	writes int
}

type readRange struct {
	off int64
	n   int
}

func (d *readOnlyRecordDisk) ReadAt(p []byte, off int64) (int, error) {
	d.reads = append(d.reads, readRange{off: off, n: len(p)})
	if off < 0 {
		return 0, errors.New("negative offset")
	}
	if off >= int64(len(d.data)) {
		return 0, errors.New("offset past end")
	}
	return copy(p, d.data[off:]), nil
}

func (d *readOnlyRecordDisk) WriteAt(p []byte, off int64) (int, error) {
	d.writes++
	return 0, errors.New("unexpected write")
}

func (d *readOnlyRecordDisk) Sync() error {
	d.writes++
	return errors.New("unexpected sync")
}

type sequentialImageReader struct {
	data   []byte
	pos    int64
	maxPos int64
}

func (r *sequentialImageReader) Read(p []byte) (int, error) {
	if r.pos >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += int64(n)
	if r.pos > r.maxPos {
		r.maxPos = r.pos
	}
	return n, nil
}

func TestPlaceUpdatesARunInPlace(t *testing.T) {
	for _, answer := range []ReformatAnswer{ReformatRefuse, ReformatAccept} {
		disk, geom, _, run := makeInstalledRunDisk(t, 0x11112222, 64)
		// Write distinctive persistent data to prove no byte of /perm changes.
		permStart := int(run.Entries[3].OffsetBytes())
		permEnd := permStart + int(run.Entries[3].SizeBytes())
		for i := permStart + 4096; i < permEnd; i++ {
			disk.data[i] = byte(0x73 ^ (i % 97))
		}
		permBefore := bytes.Clone(disk.data[permStart:permEnd])
		primaryBefore, backupBefore := primaryAndBackupTableBytes(disk, geom)

		newImg := buildTestImage(t, testImageOpts{host: 0x11112222})
		plan, err := Place(disk, geom, bytes.NewReader(newImg), uint64(len(newImg)), answer, BootTypeEFISystem)
		if err != nil {
			t.Fatalf("answer=%d Place: %v", answer, err)
		}
		if plan.TableWrite != TableWriteNone {
			t.Fatalf("TableWrite = %v, want TableWriteNone", plan.TableWrite)
		}
		if plan.WritePersistent {
			t.Fatal("update plan must not write persistent partition")
		}
		if plan.PersistentAction != PersistentActionKept {
			t.Fatalf("PersistentAction = %v, want PersistentActionKept", plan.PersistentAction)
		}
		if plan.PersistentEntry != run.PersistentEntry {
			t.Fatalf("PersistentEntry = %d, want %d", plan.PersistentEntry, run.PersistentEntry)
		}
		if len(disk.writes) != 0 {
			t.Fatalf("Place wrote %d times, want 0", len(disk.writes))
		}

		// Perform update and also verify resuming cleanly after simulated partial update.
		for _, stage := range []string{"fresh", "after-boot-write", "partial-rootA", "partial-rootB"} {
			copyDisk := newPlaceTestDisk(disk.data)
			switch stage {
			case "after-boot-write":
				copy(copyDisk.data[run.Entries[0].OffsetBytes():], bytes.Repeat([]byte{0xEE}, 1024))
			case "partial-rootA":
				copy(copyDisk.data[run.Entries[1].OffsetBytes():], bytes.Repeat([]byte{0xEE}, 4096))
			case "partial-rootB":
				copy(copyDisk.data[run.Entries[2].OffsetBytes():], bytes.Repeat([]byte{0xEE}, 4096))
			}
			p, err := Place(copyDisk, geom, bytes.NewReader(newImg), uint64(len(newImg)), answer, BootTypeEFISystem)
			if err != nil {
				t.Fatalf("stage %s Place: %v", stage, err)
			}
			if _, err := Perform(&p, copyDisk, bytes.NewReader(newImg)); err != nil {
				t.Fatalf("stage %s Perform: %v", stage, err)
			}
			pAfter, bAfter := primaryAndBackupTableBytes(copyDisk, geom)
			if !bytes.Equal(primaryBefore, pAfter) {
				t.Fatalf("stage %s changed primary GPT", stage)
			}
			if !bytes.Equal(backupBefore, bAfter) {
				t.Fatalf("stage %s changed backup GPT", stage)
			}
			if !bytes.Equal(permBefore, copyDisk.data[permStart:permEnd]) {
				t.Fatalf("stage %s modified persistent partition bytes", stage)
			}
		}
	}
}

func TestPlaceUpdateNamesTheRunsBootID(t *testing.T) {
	disk, geom, _, run := makeInstalledRunDisk(t, 0x10203040, 0)
	primaryBefore, backupBefore := primaryAndBackupTableBytes(disk, geom)

	// Image built under a different hostname.
	otherImg := buildTestImage(t, testImageOpts{host: 0xAABBCCDD})
	otherTable, err := Parse(bytes.NewReader(otherImg), uint64(len(otherImg)))
	if err != nil {
		t.Fatalf("Parse otherImg: %v", err)
	}
	imgBoot := otherImg[otherTable.Entries[0].OffsetBytes() : otherTable.Entries[0].OffsetBytes()+otherTable.Entries[0].SizeBytes()]
	locs, err := bootcode.FindRootArgs(imgBoot, otherTable.Entries[0].GUID)
	if err != nil {
		t.Fatalf("FindRootArgs otherImg: %v", err)
	}

	plan, err := Place(disk, geom, bytes.NewReader(otherImg), uint64(len(otherImg)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place otherImg: %v", err)
	}
	if _, err := Perform(&plan, disk, bytes.NewReader(otherImg)); err != nil {
		t.Fatalf("Perform otherImg: %v", err)
	}

	wantBoot := bytes.Clone(imgBoot)
	runBootID := bootcode.FormatGPTPartUUID(run.BootGUID)
	copy(wantBoot[locs.Cmdline.Offset:locs.Cmdline.Offset+locs.Cmdline.Length], runBootID)
	copy(wantBoot[locs.LoaderEntry.Offset:locs.LoaderEntry.Offset+locs.LoaderEntry.Length], runBootID)

	gotBoot := disk.data[run.Entries[0].OffsetBytes() : run.Entries[0].OffsetBytes()+run.Entries[0].SizeBytes()]
	if !bytes.Equal(gotBoot, wantBoot) {
		t.Fatal("written boot partition does not match image with only the two root ID ranges replaced")
	}
	pAfter, bAfter := primaryAndBackupTableBytes(disk, geom)
	if !bytes.Equal(primaryBefore, pAfter) {
		t.Fatal("update changed primary GPT")
	}
	if !bytes.Equal(backupBefore, bAfter) {
		t.Fatal("update changed backup GPT")
	}

	// Same hostname image leaves boot partition byte-for-byte equal to image's.
	sameImg := buildTestImage(t, testImageOpts{host: 0x10203040})
	sameTable, err := Parse(bytes.NewReader(sameImg), uint64(len(sameImg)))
	if err != nil {
		t.Fatalf("Parse sameImg: %v", err)
	}
	wantSameBoot := sameImg[sameTable.Entries[0].OffsetBytes() : sameTable.Entries[0].OffsetBytes()+sameTable.Entries[0].SizeBytes()]
	samePlan, err := Place(disk, geom, bytes.NewReader(sameImg), uint64(len(sameImg)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place sameImg: %v", err)
	}
	if _, err := Perform(&samePlan, disk, bytes.NewReader(sameImg)); err != nil {
		t.Fatalf("Perform sameImg: %v", err)
	}
	gotSameBoot := disk.data[run.Entries[0].OffsetBytes() : run.Entries[0].OffsetBytes()+run.Entries[0].SizeBytes()]
	if !bytes.Equal(gotSameBoot, wantSameBoot) {
		t.Fatal("same-hostname update changed boot partition bytes")
	}
}

func TestPlaceRefusesAnUpdateOfAnotherSize(t *testing.T) {
	disk, geom, table, run := makeInstalledRunDisk(t, 0x33445566, 0)

	mismatchCases := []struct {
		name string
		opts testImageOpts
	}{
		{name: "boot-size-differs", opts: testImageOpts{host: 0x33445566, bootSectors: 160}},
		{name: "root-size-differs", opts: testImageOpts{host: 0x33445566, rootSectors: 96}},
	}
	for _, tc := range mismatchCases {
		t.Run(tc.name, func(t *testing.T) {
			disk.resetCounters()
			img := buildTestImage(t, tc.opts)
			_, err := Place(disk, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			if !errors.Is(err, ErrInvalidImage) {
				t.Fatalf("err = %v, want ErrInvalidImage", err)
			}
			if !strings.Contains(err.Error(), "size") {
				t.Fatalf("err = %q, expected sizes named", err.Error())
			}
			if len(disk.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(disk.writes))
			}
		})
	}

	// Persistent partition larger than run's entry refused on resumed first install and accepted reformat.
	largerPerm := buildTestImage(t, testImageOpts{host: 0x33445566, permSectors: 96})
	for _, tc := range []struct {
		name   string
		mark   MarkKind
		answer ReformatAnswer
	}{
		{name: "resumed-first-install-perm-too-large", mark: MarkFirstInstall, answer: ReformatRefuse},
		{name: "accepted-reformat-perm-too-large", mark: MarkReformat, answer: ReformatAccept},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newPlaceTestDisk(disk.data)
			mark, _ := BuildMark(tc.mark, table.DiskGUID, run.Entries[3].FirstLBA)
			writePermSuperblockSector(d, run.Entries[3], mark)
			d.resetCounters()
			_, err := Place(d, geom, bytes.NewReader(largerPerm), uint64(len(largerPerm)), tc.answer, BootTypeEFISystem)
			if !errors.Is(err, ErrInvalidImage) {
				t.Fatalf("err = %v, want ErrInvalidImage", err)
			}
			if !strings.Contains(err.Error(), "persistent partition size") {
				t.Fatalf("err = %q, expected persistent partition sizes named", err.Error())
			}
			if len(d.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(d.writes))
			}
		})
	}
}

// TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark checks
// every non-usable sector shape under ReformatRefuse.
//
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16 positive -- a superblock lacking RO_COMPAT_METADATA_CSUM (0x400) is refused as PersistentNoChecksum rather than accepted as a finished install.
func TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark(t *testing.T) {
	baseDisk, geom, table, run := makeInstalledRunDisk(t, 0x44556677, 0)
	img := buildTestImage(t, testImageOpts{host: 0x44556677})

	for _, tc := range unusableSectorCases(t, table.DiskGUID, run.Entries[3].FirstLBA) {
		if tc.wantCause {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			d := newPlaceTestDisk(baseDisk.data)
			writePermSuperblockSector(d, run.Entries[3], tc.sector)
			d.resetCounters()

			_, err := Place(d, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			refusal, ok := errors.AsType[*PersistentUnusableError](err)
			if !ok {
				t.Fatalf("err = %v (%T), want *PersistentUnusableError", err, err)
			}
			if refusal.Found != tc.wantKind {
				t.Fatalf("Found = %v, want %v", refusal.Found, tc.wantKind)
			}
			if len(d.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(d.writes))
			}
		})
	}
}

func TestPlaceRefusalCarriesWhatItFound(t *testing.T) {
	baseDisk, geom, table, run := makeInstalledRunDisk(t, 0x55667788, 0)
	img := buildTestImage(t, testImageOpts{host: 0x55667788})
	injected := errors.New("injected media error")

	reformatMark, _ := BuildMark(MarkReformat, table.DiskGUID, run.Entries[3].FirstLBA)
	foreignMark, _ := BuildMark(MarkFirstInstall, [16]byte{0xFF}, run.Entries[3].FirstLBA)
	noCsum := makeSuperblockWithoutChecksum(t)
	other := make([]byte, SectorBytes)
	other[0] = 0xAA

	cases := []struct {
		name     string
		sector   []byte
		failRead bool
		wantKind PersistentKind
	}{
		{name: "zeros", sector: make([]byte, SectorBytes), wantKind: PersistentZeros},
		{name: "foreign-mark", sector: foreignMark, wantKind: PersistentForeignMark},
		{name: "interrupted-reformat", sector: reformatMark, wantKind: PersistentInterruptedReformat},
		{name: "other-content", sector: other, wantKind: PersistentOtherContent},
		{name: "no-checksum", sector: noCsum[:SectorBytes], wantKind: PersistentNoChecksum},
		{name: "unreadable", failRead: true, wantKind: PersistentUnreadable},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := newPlaceTestDisk(baseDisk.data)
			if !tc.failRead {
				writePermSuperblockSector(d, run.Entries[3], tc.sector)
			}
			d.resetCounters()
			var target Disk = d
			if tc.failRead {
				target = &failingReadDisk{
					placeTestDisk: d,
					failAtLBA:     run.Entries[3].FirstLBA + permSuperblockSector,
					failOnNth:     1,
					err:           injected,
				}
			}
			_, err := Place(target, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			if err == nil {
				t.Fatal("expected refusal error, got nil")
			}
			for _, candidate := range []error{err, errors.Join(errors.New("wrapped"), err)} {
				refusal, ok := errors.AsType[*PersistentUnusableError](candidate)
				if !ok {
					t.Fatalf("errors.AsType failed on %v", candidate)
				}
				if refusal.Found != tc.wantKind {
					t.Fatalf("Found = %v, want %v", refusal.Found, tc.wantKind)
				}
				if refusal.Disk != table.DiskGUID {
					t.Fatalf("Disk = %x, want %x", refusal.Disk, table.DiskGUID)
				}
				if refusal.Entry != run.PersistentEntry {
					t.Fatalf("Entry = %d, want %d", refusal.Entry, run.PersistentEntry)
				}
				if !errors.Is(candidate, ErrPersistentUnusable) {
					t.Fatalf("errors.Is(%v, ErrPersistentUnusable) = false, want true", candidate)
				}
				if tc.failRead {
					if !errors.Is(candidate, injected) {
						t.Fatalf("expected injected cause under %v", candidate)
					}
				} else {
					if refusal.Cause != nil {
						t.Fatalf("Cause = %v, want nil", refusal.Cause)
					}
					if refusal.Unwrap() != nil {
						t.Fatalf("Unwrap() = %v, want nil", refusal.Unwrap())
					}
				}
			}
		})
	}
}

func TestPlaceRefusesAnUnreadablePersistentPartition(t *testing.T) {
	baseDisk, geom, _, run := makeInstalledRunDisk(t, 0x66778899, 0)
	img := buildTestImage(t, testImageOpts{host: 0x66778899})
	sbLBA := run.Entries[3].FirstLBA + permSuperblockSector
	firstReadErr := errors.New("first read failed")
	secondReadErr := errors.New("second read failed")

	t.Run("first-read-error", func(t *testing.T) {
		d := newPlaceTestDisk(baseDisk.data)
		fd := &failingReadDisk{placeTestDisk: d, failAtLBA: sbLBA, failOnNth: 1, err: firstReadErr}
		_, err := Place(fd, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
		refusal, ok := errors.AsType[*PersistentUnusableError](err)
		if !ok {
			t.Fatalf("err = %v, want *PersistentUnusableError", err)
		}
		if refusal.Found != PersistentUnreadable {
			t.Fatalf("Found = %v, want PersistentUnreadable", refusal.Found)
		}
		if !errors.Is(err, firstReadErr) {
			t.Fatalf("err = %v, want cause %v", err, firstReadErr)
		}
		if len(d.writes) != 0 {
			t.Fatalf("expected 0 writes, got %d", len(d.writes))
		}
	})

	t.Run("bad-block-log", func(t *testing.T) {
		d := newPlaceTestDisk(baseDisk.data)
		writePermSuperblockSector(d, run.Entries[3], makeSuperblockBadBlockLog(t))
		d.resetCounters()
		_, err := Place(d, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
		refusal, ok := errors.AsType[*PersistentUnusableError](err)
		if !ok {
			t.Fatalf("err = %v, want *PersistentUnusableError", err)
		}
		if refusal.Found != PersistentUnreadable {
			t.Fatalf("Found = %v, want PersistentUnreadable", refusal.Found)
		}
		if refusal.Cause == nil {
			t.Fatal("expected non-nil cause for invalid superblock")
		}
		if len(d.writes) != 0 {
			t.Fatalf("expected 0 writes, got %d", len(d.writes))
		}
	})

	for _, tc := range []struct {
		name string
		sb   []byte
	}{
		{name: "bad-checksum", sb: makeSuperblockBadChecksum(t)},
		{name: "bad-checksum-type", sb: makeSuperblockBadChecksumType(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newPlaceTestDisk(baseDisk.data)
			writePermSuperblockSector(d, run.Entries[3], tc.sb)
			d.resetCounters()
			_, err := Place(d, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			refusal, ok := errors.AsType[*PersistentUnusableError](err)
			if !ok {
				t.Fatalf("err = %v, want *PersistentUnusableError", err)
			}
			if refusal.Found != PersistentUnreadable {
				t.Fatalf("Found = %v, want PersistentUnreadable", refusal.Found)
			}
			if !errors.Is(err, ext4fs.ErrInvalidChecksum) {
				t.Fatalf("err = %v, want ErrInvalidChecksum cause", err)
			}
			if len(d.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(d.writes))
			}
		})
	}

	t.Run("second-read-error", func(t *testing.T) {
		d := newPlaceTestDisk(baseDisk.data)
		writePermSuperblockSector(d, run.Entries[3], make([]byte, SectorBytes))
		d.resetCounters()
		fd := &failingReadDisk{placeTestDisk: d, failAtLBA: sbLBA, failOnNth: 2, err: secondReadErr}
		_, err := Place(fd, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
		refusal, ok := errors.AsType[*PersistentUnusableError](err)
		if !ok {
			t.Fatalf("err = %v, want *PersistentUnusableError", err)
		}
		if refusal.Found != PersistentUnreadable {
			t.Fatalf("Found = %v, want PersistentUnreadable", refusal.Found)
		}
		if !errors.Is(err, secondReadErr) {
			t.Fatalf("err = %v, want cause %v", err, secondReadErr)
		}
		if len(d.writes) != 0 {
			t.Fatalf("expected 0 writes, got %d", len(d.writes))
		}
	})
}

func TestJudgePersistentAtAGivenEntry(t *testing.T) {
	baseDisk, geom, table, run := makeInstalledRunDisk(t, 0x778899AA, 0)

	// Identical classification on a run entry and on a non-run Ze layout entry 4.
	nonRunParts := []gptfixture.Partition{
		{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(5, 1), First: 34, Last: 65},
		{Type: gptfixture.TypeLinuxRootAMD64, GUID: gptfixture.GokrazyGUID(5, 2), First: 66, Last: 97},
		// root B intentionally missing.
		{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(5, 4), First: 130, Last: 193},
	}
	nonRunLayout := gptfixture.Layout{
		EntryCount:  128,
		FirstUsable: 34,
		DiskGUID:    table.DiskGUID,
		DiskSectors: 512,
		Partitions:  nonRunParts,
	}
	nonRunRaw := nonRunLayout.Image()
	nonRunTable, err := Parse(bytes.NewReader(nonRunRaw), uint64(len(nonRunRaw)))
	if err != nil {
		t.Fatalf("Parse nonRunRaw: %v", err)
	}
	nonRunGeom := Geometry{DiskBytes: uint64(len(nonRunRaw)), SectorBytes: SectorBytes}
	nonRunPerm := nonRunTable.Entries[2] // entry 3 holds GUID part 4

	for _, tc := range unusableSectorCases(t, table.DiskGUID, run.Entries[3].FirstLBA) {
		t.Run(tc.name, func(t *testing.T) {
			d := newPlaceTestDisk(baseDisk.data)
			writePermSuperblockSector(d, run.Entries[3], tc.sector)
			d.resetCounters()
			j, err := Judge(d, geom)
			if err != nil {
				t.Fatalf("Judge: %v", err)
			}
			ro := &readOnlyRecordDisk{data: d.data}
			got, err := JudgePersistent(ro, geom, table, run.PersistentEntry)
			if err != nil {
				t.Fatalf("JudgePersistent run: %v", err)
			}
			if got.Kind != j.Persistent.Kind {
				t.Fatalf("Kind = %v, want %v", got.Kind, j.Persistent.Kind)
			}
			if ro.writes != 0 {
				t.Fatalf("JudgePersistent wrote %d times", ro.writes)
			}
			wantOff := int64(run.Entries[3].OffsetBytes() + permSuperblockSector*SectorBytes)
			for _, r := range ro.reads {
				if r.off != wantOff {
					t.Fatalf("JudgePersistent read offset %d, want only superblock offset %d", r.off, wantOff)
				}
			}

			// Non-run disk carrying the same sector (rebuilt with its own LBA for mark cases).
			nrSector := tc.sector
			if tc.name == "reformat-mark-whole" {
				nrSector, _ = BuildMark(MarkReformat, nonRunTable.DiskGUID, nonRunPerm.FirstLBA)
			}
			nrDisk := newPlaceTestDisk(nonRunRaw)
			writePermSuperblockSector(nrDisk, nonRunPerm, nrSector)
			nrRO := &readOnlyRecordDisk{data: nrDisk.data}
			nrGot, err := JudgePersistent(nrRO, nonRunGeom, nonRunTable, nonRunPerm.Number)
			if err != nil {
				t.Fatalf("JudgePersistent non-run: %v", err)
			}
			if nrGot.Kind != tc.wantKind {
				if !strings.HasPrefix(tc.name, "first-mark-") && !strings.HasPrefix(tc.name, "reformat-mark-") {
					t.Fatalf("non-run Kind = %v, want %v", nrGot.Kind, tc.wantKind)
				}
			}
		})
	}

	// Boundary checks refused before any read.
	ro := &readOnlyRecordDisk{data: baseDisk.data}
	for _, entryNum := range []int{0, int(table.EntryCount) + 1, 8} {
		ro.reads = nil
		_, err := JudgePersistent(ro, geom, table, entryNum)
		if !errors.Is(err, ErrInvalidEntry) {
			t.Fatalf("entry %d: err = %v, want ErrInvalidEntry", entryNum, err)
		}
		if len(ro.reads) != 0 {
			t.Fatalf("entry %d performed %d reads, want 0", entryNum, len(ro.reads))
		}
	}
	ro.reads = nil
	_, err = JudgePersistent(ro, Geometry{DiskBytes: geom.DiskBytes, SectorBytes: 4096}, table, run.PersistentEntry)
	if !errors.Is(err, ErrUnsupportedDisk) {
		t.Fatalf("4096 sector: err = %v, want ErrUnsupportedDisk", err)
	}
	if len(ro.reads) != 0 {
		t.Fatalf("4096 sector performed %d reads, want 0", len(ro.reads))
	}

	// Last valid boundary: entry EntryCount (128), used, is judged cleanly.
	lastEntryTable := table
	lastEntry := Entry{
		Number:   int(table.EntryCount),
		Type:     TypeEFISystem,
		GUID:     gptfixture.GokrazyGUID(9, 4),
		FirstLBA: run.Entries[3].FirstLBA,
		LastLBA:  run.Entries[3].LastLBA,
	}
	lastEntryTable.Entries = append(append([]Entry(nil), table.Entries...), lastEntry)
	gotLast, err := JudgePersistent(baseDisk, geom, lastEntryTable, int(table.EntryCount))
	if err != nil {
		t.Fatalf("last entry JudgePersistent: %v", err)
	}
	if gotLast.Kind != PersistentUsable {
		t.Fatalf("last entry Kind = %v, want PersistentUsable", gotLast.Kind)
	}
}

func TestUpdatePlanOnlyForAUsableRun(t *testing.T) {
	_, _, table, run := makeInstalledRunDisk(t, 0x8899AABB, 0)

	for _, copyKind := range []TableCopy{TableCopyPrimary, TableCopyIntermediatePrimary} {
		j := Judgment{
			Copy:       copyKind,
			Table:      table,
			Layout:     LayoutRun,
			Run:        run,
			Persistent: PersistentJudgment{Kind: PersistentUsable},
		}
		plan, err := UpdatePlan(&j)
		if err != nil {
			t.Fatalf("copy=%v UpdatePlan: %v", copyKind, err)
		}
		if plan.PersistentAction != PersistentActionKept {
			t.Fatalf("PersistentAction = %v, want PersistentActionKept", plan.PersistentAction)
		}
		if plan.WritePersistent {
			t.Fatal("UpdatePlan must not write persistent partition")
		}
		if plan.PersistentEntry != run.PersistentEntry {
			t.Fatalf("PersistentEntry = %d, want %d", plan.PersistentEntry, run.PersistentEntry)
		}
		if plan.BootGUID != run.BootGUID {
			t.Fatalf("BootGUID = %x, want %x", plan.BootGUID, run.BootGUID)
		}
	}

	refused := []struct {
		name string
		j    Judgment
	}{
		{name: "copy-none", j: Judgment{Copy: TableCopyNone}},
		{name: "copy-backup", j: Judgment{Copy: TableCopyBackup, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentUsable}}},
		{name: "layout-no-ze", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutNoZe}},
		{name: "layout-lone-boot", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutLoneBoot, Entry: 1}},
		{name: "layout-outside-run", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutZeOutsideRun, Entry: 2, FailedCondition: "incomplete"}},
		{name: "perm-first-mark", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentFirstInstallMark}}},
		{name: "perm-zeros", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentZeros}}},
		{name: "perm-foreign-mark", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentForeignMark}}},
		{name: "perm-interrupted-reformat", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentInterruptedReformat}}},
		{name: "perm-other-content", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentOtherContent}}},
		{name: "perm-no-csum", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentNoChecksum}}},
		{name: "perm-unreadable", j: Judgment{Copy: TableCopyPrimary, Layout: LayoutRun, Run: run, Persistent: PersistentJudgment{Kind: PersistentUnreadable}}},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			j := tc.j
			_, err := UpdatePlan(&j)
			if !errors.Is(err, ErrCannotUpdate) {
				t.Fatalf("err = %v, want ErrCannotUpdate", err)
			}
		})
	}
}

func TestCopyReadsTheImageOnceInOrder(t *testing.T) {
	// 1. Update plan.
	disk, geom, _, run := makeInstalledRunDisk(t, 0x01020304, 0)
	updateImg := buildTestImage(t, testImageOpts{host: 0x09080706})
	j, err := Judge(disk, geom)
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	updatePlan, err := UpdatePlan(&j)
	if err != nil {
		t.Fatalf("UpdatePlan: %v", err)
	}
	primaryBefore, backupBefore := primaryAndBackupTableBytes(disk, geom)
	permStart := int(run.Entries[3].OffsetBytes())
	permEnd := permStart + int(run.Entries[3].SizeBytes())
	permBefore := bytes.Clone(disk.data[permStart:permEnd])
	sector0Before := bytes.Clone(disk.data[:SectorBytes])

	seq := &sequentialImageReader{data: updateImg}
	mbrCode, err := Perform(&updatePlan, disk, seq)
	if err != nil {
		t.Fatalf("Perform update: %v", err)
	}
	if seq.pos != int64(len(updateImg)) {
		t.Fatalf("read %d bytes, want %d", seq.pos, len(updateImg))
	}
	if !bytes.Equal(mbrCode, updateImg[:bootcode.CodeBytes]) {
		t.Fatal("returned MBR boot code differs from image's first 440 bytes")
	}
	pAfter, bAfter := primaryAndBackupTableBytes(disk, geom)
	if !bytes.Equal(primaryBefore, pAfter) {
		t.Fatal("update modified primary GPT")
	}
	if !bytes.Equal(backupBefore, bAfter) {
		t.Fatal("update modified backup GPT")
	}
	if !bytes.Equal(permBefore, disk.data[permStart:permEnd]) {
		t.Fatal("update modified persistent partition")
	}
	if !bytes.Equal(sector0Before, disk.data[:SectorBytes]) {
		t.Fatal("update modified sector 0")
	}
	if disk.syncCount < 1 {
		t.Fatalf("expected at least 1 sync on update, got %d", disk.syncCount)
	}

	// 2. First install plan.
	raw := gptfixture.WithForeign(foreignONIEPartitions(), 2048).Image()
	firstDisk := newPlaceTestDisk(raw)
	firstGeom := Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes}
	firstImg := buildTestImage(t, testImageOpts{host: 0x0A0B0C0D})
	firstPlan, err := Place(firstDisk, firstGeom, bytes.NewReader(firstImg), uint64(len(firstImg)), ReformatRefuse, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place first: %v", err)
	}
	seqFirst := &sequentialImageReader{data: firstImg}
	if _, err := Perform(&firstPlan, firstDisk, seqFirst); err != nil {
		t.Fatalf("Perform first: %v", err)
	}
	if seqFirst.pos != int64(len(firstImg)) {
		t.Fatalf("first install read %d bytes, want %d", seqFirst.pos, len(firstImg))
	}

	// 3. Accepted reformat plan.
	writePermSuperblockSector(firstDisk, firstPlan.TargetEntries[3], make([]byte, SectorBytes))
	reformatPlan, err := Place(firstDisk, firstGeom, bytes.NewReader(firstImg), uint64(len(firstImg)), ReformatAccept, BootTypeEFISystem)
	if err != nil {
		t.Fatalf("Place reformat: %v", err)
	}
	seqRef := &sequentialImageReader{data: firstImg}
	if _, err := Perform(&reformatPlan, firstDisk, seqRef); err != nil {
		t.Fatalf("Perform reformat: %v", err)
	}
	if seqRef.pos != int64(len(firstImg)) {
		t.Fatalf("reformat read %d bytes, want %d", seqRef.pos, len(firstImg))
	}
}

func TestCopyRefusesBeforeItsFirstWrite(t *testing.T) {
	baseDisk, geom, table, run := makeInstalledRunDisk(t, 0x12345678, 0)
	j, err := Judge(baseDisk, geom)
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	updatePlan, err := UpdatePlan(&j)
	if err != nil {
		t.Fatalf("UpdatePlan: %v", err)
	}

	t.Run("size-mismatch", func(t *testing.T) {
		d := newPlaceTestDisk(baseDisk.data)
		d.resetCounters()
		img := buildTestImage(t, testImageOpts{host: 0x12345678, bootSectors: 160})
		if _, err := Perform(&updatePlan, d, bytes.NewReader(img)); !errors.Is(err, ErrInvalidImage) {
			t.Fatalf("err = %v, want ErrInvalidImage", err)
		}
		if len(d.writes) != 0 {
			t.Fatalf("expected 0 writes, got %d", len(d.writes))
		}
	})

	t.Run("wrong-partition-order", func(t *testing.T) {
		d := newPlaceTestDisk(baseDisk.data)
		d.resetCounters()
		badOrder := gptfixture.Layout{
			EntryCount:  128,
			FirstUsable: 34,
			DiskGUID:    table.DiskGUID,
			DiskSectors: 512,
			Partitions: []gptfixture.Partition{
				{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x12345678, 1), First: 64, Last: 191},
				// Swap gokrazy part numbers 2 and 3.
				{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(0x12345678, 3), First: 192, Last: 255},
				{Type: gptfixture.TypeLinuxRootAMD64, GUID: gptfixture.GokrazyGUID(0x12345678, 2), First: 256, Last: 319},
				{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(0x12345678, 4), First: 320, Last: 383},
			},
		}.Image()
		if _, err := Perform(&updatePlan, d, bytes.NewReader(badOrder)); !errors.Is(err, ErrInvalidImage) {
			t.Fatalf("err = %v, want ErrInvalidImage", err)
		}
		if len(d.writes) != 0 {
			t.Fatalf("expected 0 writes, got %d", len(d.writes))
		}
	})

	t.Run("head-differs-from-plan", func(t *testing.T) {
		d := newPlaceTestDisk(baseDisk.data)
		goodImg := buildTestImage(t, testImageOpts{host: 0x12345678})
		plan, err := Place(d, geom, bytes.NewReader(goodImg), uint64(len(goodImg)), ReformatRefuse, BootTypeEFISystem)
		if err != nil {
			t.Fatalf("Place: %v", err)
		}
		otherHeadImg := buildTestImage(t, testImageOpts{host: 0x12345678, bootSectors: 160})
		d.resetCounters()
		if _, err := Perform(&plan, d, bytes.NewReader(otherHeadImg)); !errors.Is(err, ErrInvalidImage) {
			t.Fatalf("err = %v, want ErrInvalidImage", err)
		}
		if len(d.writes) != 0 {
			t.Fatalf("expected 0 writes, got %d", len(d.writes))
		}
	})

	t.Run("reformat-missing-root-arg-writes-no-mark", func(t *testing.T) {
		d := newPlaceTestDisk(baseDisk.data)
		writePermSuperblockSector(d, run.Entries[3], make([]byte, SectorBytes))
		goodImg := buildTestImage(t, testImageOpts{host: 0x12345678})
		plan, err := Place(d, geom, bytes.NewReader(goodImg), uint64(len(goodImg)), ReformatAccept, BootTypeEFISystem)
		if err != nil {
			t.Fatalf("Place reformat: %v", err)
		}
		badBoot := buildTestBootFAT(t, gptfixture.GokrazyGUID(0x12345678, 1), func(files map[string]string) {
			files[bootcode.CmdlinePath] = "console=tty1 ro\n"
		})
		badImg := buildTestImage(t, testImageOpts{host: 0x12345678, bootRaw: badBoot})
		d.resetCounters()
		if _, err := Perform(&plan, d, bytes.NewReader(badImg)); !errors.Is(err, bootcode.ErrInvalidBootRootArg) {
			t.Fatalf("err = %v, want ErrInvalidBootRootArg", err)
		}
		if len(d.writes) != 0 {
			t.Fatalf("expected 0 writes (not even reformat mark), got %d", len(d.writes))
		}
	})
}

func TestPlaceReformatsOnlyWithTheOperatorsAnswer(t *testing.T) {
	baseDisk, geom, table, run := makeInstalledRunDisk(t, 0xCAFEBABE, 0)
	img := buildTestImage(t, testImageOpts{host: 0xCAFEBABE})

	// Unspecified answer refused before any read.
	ro := &readOnlyRecordDisk{data: baseDisk.data}
	if _, err := Place(ro, geom, bytes.NewReader(img), uint64(len(img)), ReformatAnswerUnspecified, BootTypeEFISystem); !errors.Is(err, ErrInvalidPlacementInput) {
		t.Fatalf("unspecified answer err = %v, want ErrInvalidPlacementInput", err)
	}
	if len(ro.reads) != 0 {
		t.Fatalf("unspecified answer read %d times, want 0", len(ro.reads))
	}

	// Usable partition kept under both answers.
	for _, ans := range []ReformatAnswer{ReformatRefuse, ReformatAccept} {
		d := newPlaceTestDisk(baseDisk.data)
		p, err := Place(d, geom, bytes.NewReader(img), uint64(len(img)), ans, BootTypeEFISystem)
		if err != nil {
			t.Fatalf("usable ans=%d Place: %v", ans, err)
		}
		if p.PersistentAction != PersistentActionKept {
			t.Fatalf("usable ans=%d PersistentAction = %v, want kept", ans, p.PersistentAction)
		}
		if p.WritePersistent {
			t.Fatalf("usable ans=%d must not write persistent", ans)
		}
	}

	// Every unusable kind: refuse writes nothing; accept plans without writing,
	// writes reformat mark first + sync, then all four partitions with superblock sector last + sync.
	for _, tc := range unusableSectorCases(t, table.DiskGUID, run.Entries[3].FirstLBA) {
		t.Run(tc.name, func(t *testing.T) {
			d := newPlaceTestDisk(baseDisk.data)
			writePermSuperblockSector(d, run.Entries[3], tc.sector)
			d.resetCounters()

			_, refuseErr := Place(d, geom, bytes.NewReader(img), uint64(len(img)), ReformatRefuse, BootTypeEFISystem)
			refusal, ok := errors.AsType[*PersistentUnusableError](refuseErr)
			if !ok {
				t.Fatalf("refuse err = %v, want *PersistentUnusableError", refuseErr)
			}
			if refusal.Found != tc.wantKind {
				t.Fatalf("refuse Found = %v, want %v", refusal.Found, tc.wantKind)
			}
			if len(d.writes) != 0 {
				t.Fatalf("refuse wrote %d times, want 0", len(d.writes))
			}

			plan, err := Place(d, geom, bytes.NewReader(img), uint64(len(img)), ReformatAccept, BootTypeEFISystem)
			if err != nil {
				t.Fatalf("accept Place: %v", err)
			}
			if len(d.writes) != 0 {
				t.Fatalf("accept Place itself wrote %d times, want 0", len(d.writes))
			}
			if plan.PersistentAction != PersistentActionReformatted {
				t.Fatalf("PersistentAction = %v, want PersistentActionReformatted", plan.PersistentAction)
			}
			if plan.PersistentFound != tc.wantKind {
				t.Fatalf("PersistentFound = %v, want %v", plan.PersistentFound, tc.wantKind)
			}
			if !plan.WriteReformatMark {
				t.Fatal("expected WriteReformatMark = true")
			}
			if !plan.WritePersistent {
				t.Fatal("expected WritePersistent = true")
			}

			if _, err := Perform(&plan, d, bytes.NewReader(img)); err != nil {
				t.Fatalf("accept Perform: %v", err)
			}
			if len(d.writes) < 2 {
				t.Fatalf("expected >= 2 writes, got %d", len(d.writes))
			}
			wantSBOFF := int64(run.Entries[3].OffsetBytes() + permSuperblockSector*SectorBytes)
			if d.writes[0].offset != wantSBOFF {
				t.Fatalf("first write offset = %d, want reformat mark at %d", d.writes[0].offset, wantSBOFF)
			}
			wantMark, _ := BuildMark(MarkReformat, table.DiskGUID, run.Entries[3].FirstLBA)
			if !bytes.Equal(d.writes[0].data, wantMark) {
				t.Fatal("first write is not the reformat mark")
			}
			if d.writes[1].syncAt <= d.writes[0].syncAt {
				t.Fatal("reformat mark was not synced before next write")
			}
			last := d.writes[len(d.writes)-1]
			if last.offset != wantSBOFF {
				t.Fatalf("last write offset = %d, want superblock sector at %d", last.offset, wantSBOFF)
			}
			if last.syncAt <= d.writes[len(d.writes)-2].syncAt {
				t.Fatal("superblock sector was not held until after a sync")
			}
		})
	}

	// First-install mark resumes under both answers.
	for _, ans := range []ReformatAnswer{ReformatRefuse, ReformatAccept} {
		d := newPlaceTestDisk(baseDisk.data)
		firstMark, _ := BuildMark(MarkFirstInstall, table.DiskGUID, run.Entries[3].FirstLBA)
		writePermSuperblockSector(d, run.Entries[3], firstMark)
		plan, err := Place(d, geom, bytes.NewReader(img), uint64(len(img)), ans, BootTypeEFISystem)
		if err != nil {
			t.Fatalf("first-install mark ans=%d Place: %v", ans, err)
		}
		if plan.PersistentAction != PersistentActionResumedFirstInstall {
			t.Fatalf("first-install mark ans=%d action = %v, want resumed", ans, plan.PersistentAction)
		}
		if plan.WriteReformatMark {
			t.Fatalf("first-install mark ans=%d must not write reformat mark", ans)
		}
	}
}

func TestReadMBRRecordsAndScanGPTEntries(t *testing.T) {
	// ReadMBRRecords over MSDOS fixture.
	msdos := gptfixture.MSDOSDisk(128, []gptfixture.MSDOSRecord{
		{Type: 0x83, FirstLBA: 34, Sectors: 64},
	})
	recs, hasSig, err := ReadMBRRecords(bytes.NewReader(msdos))
	if err != nil {
		t.Fatalf("ReadMBRRecords: %v", err)
	}
	if !hasSig {
		t.Fatal("expected MBR signature")
	}
	if recs[0].Type != 0x83 || recs[0].FirstLBA != 34 || recs[0].Sectors != 64 || recs[0].Number != 1 {
		t.Fatalf("unexpected record 0: %+v", recs[0])
	}

	// Non-GPT MSDOS disk does not announce GPT.
	scanMSDOS, err := ScanGPTEntries(bytes.NewReader(msdos), uint64(len(msdos)), SectorBytes)
	if err != nil {
		t.Fatalf("ScanGPTEntries MSDOS: %v", err)
	}
	if scanMSDOS.AnnouncesGPT {
		t.Fatal("plain MSDOS disk must not announce GPT")
	}

	// ONIE BIOS fixture with broken header checksum still scans ONIE-BOOT and GRUB-BOOT.
	onieRaw := gptfixture.ONIEBIOS(256).Image()
	onieRaw[SectorBytes+16] ^= 0xFF // corrupt primary header checksum
	scanONIE, err := ScanGPTEntries(bytes.NewReader(onieRaw), uint64(len(onieRaw)), SectorBytes)
	if err != nil {
		t.Fatalf("ScanGPTEntries ONIE: %v", err)
	}
	if !scanONIE.AnnouncesGPT {
		t.Fatal("ONIE disk should announce GPT")
	}
	foundONIE := false
	for _, e := range scanONIE.Entries {
		if e.Type == gptfixture.TypeONIEBoot && e.NameString() == "ONIE-BOOT" {
			foundONIE = true
		}
	}
	if !foundONIE {
		t.Fatal("ScanGPTEntries did not find ONIE-BOOT with NameString")
	}

	// Boundary: entryCount == 256 is capped at 128; entrySize != 128 ignored; out-of-bounds array ignored.
	capped := bytes.Clone(onieRaw)
	binary.LittleEndian.PutUint32(capped[SectorBytes+80:SectorBytes+84], 256)
	binary.LittleEndian.PutUint32(capped[len(capped)-SectorBytes+84:len(capped)-SectorBytes+88], 256) // backup bad entry size
	scanCap, err := ScanGPTEntries(bytes.NewReader(capped), uint64(len(capped)), SectorBytes)
	if err != nil {
		t.Fatalf("ScanGPTEntries capped: %v", err)
	}
	if len(scanCap.Entries) != 2 {
		t.Fatalf("got %d entries, want 2 from primary (backup ignored)", len(scanCap.Entries))
	}

	oob := bytes.Clone(onieRaw)
	binary.LittleEndian.PutUint64(oob[SectorBytes+72:SectorBytes+80], uint64(len(oob)/SectorBytes)+10)
	binary.LittleEndian.PutUint64(oob[len(oob)-SectorBytes+72:len(oob)-SectorBytes+80], uint64(len(oob)/SectorBytes)+10)
	scanOOB, err := ScanGPTEntries(bytes.NewReader(oob), uint64(len(oob)), SectorBytes)
	if err != nil {
		t.Fatalf("ScanGPTEntries oob: %v", err)
	}
	if len(scanOOB.Entries) != 0 {
		t.Fatalf("expected 0 entries when arrays lie outside disk, got %d", len(scanOOB.Entries))
	}

	// 4096-byte disk announcing GPT via EFI PART at logical sector 1 returns AnnouncesGPT=true with no entries.
	disk4k := make([]byte, 4*4096)
	copy(disk4k[4096:], "EFI PART")
	scan4k, err := ScanGPTEntries(bytes.NewReader(disk4k), uint64(len(disk4k)), 4096)
	if err != nil {
		t.Fatalf("ScanGPTEntries 4k: %v", err)
	}
	if !scan4k.AnnouncesGPT || len(scan4k.Entries) != 0 {
		t.Fatalf("4k scan = %+v, want AnnouncesGPT=true and 0 entries", scan4k)
	}

	// Read error returns *SectorReadError naming exact failing sector.
	readErr := errors.New("media fault")
	fd := &failingReadDisk{
		placeTestDisk: newPlaceTestDisk(onieRaw),
		failAtLBA:     1,
		failOnNth:     1,
		err:           readErr,
	}
	_, err = ScanGPTEntries(fd, uint64(len(onieRaw)), SectorBytes)
	sre, ok := errors.AsType[*SectorReadError](err)
	if !ok {
		t.Fatalf("err = %v, want *SectorReadError", err)
	}
	if sre.Sector != 1 || !errors.Is(err, readErr) {
		t.Fatalf("SectorReadError = %+v, want sector 1 wrapping media fault", sre)
	}
}

func TestJudgeWrapsTableReadErrorsAsSectorReadError(t *testing.T) {
	raw := gptfixture.ONIEBIOS(256).Image()
	readErr := errors.New("disk I/O fault")
	for _, failLBA := range []uint64{0, 1, 2} {
		fd := &failingReadDisk{
			placeTestDisk: newPlaceTestDisk(raw),
			failAtLBA:     failLBA,
			failOnNth:     1,
			err:           readErr,
		}
		_, err := Judge(fd, Geometry{DiskBytes: uint64(len(raw)), SectorBytes: SectorBytes})
		sre, ok := errors.AsType[*SectorReadError](err)
		if !ok {
			t.Fatalf("failLBA=%d: err = %v, want *SectorReadError", failLBA, err)
		}
		if sre.Sector != failLBA || !errors.Is(err, readErr) {
			t.Fatalf("failLBA=%d: got SectorReadError=%+v, want sector %d wrapping %v", failLBA, sre, failLBA, readErr)
		}
	}
}
