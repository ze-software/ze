// Design: docs/architecture/appliance/on-device-installer.md -- pre-write disk judgment mapping

package disk

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bootcode"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/gptfixture"
	"github.com/ze-software/ze/internal/thirdparty/fat"
)

// memDisk is an in-memory gptdisk.Disk recording every write, sync, and optional
// injected read/write failure.
type memDisk struct {
	data          []byte
	writes        []memWrite
	syncCount     int
	failReadAtLBA uint64
	hasFailRead   bool
	failReadErr   error
	failWriteNth  int
	failWriteErr  error
	writeCalls    int
}

type memWrite struct {
	offset int64
	data   []byte
	syncAt int
}

func newMemDisk(data []byte) *memDisk {
	return &memDisk{data: bytes.Clone(data)}
}

func (d *memDisk) ReadAt(p []byte, off int64) (int, error) {
	if d.hasFailRead {
		failOff := int64(d.failReadAtLBA * gptdisk.SectorBytes)
		if off <= failOff && off+int64(len(p)) > failOff {
			return 0, d.failReadErr
		}
	}
	if off < 0 || off >= int64(len(d.data)) {
		return 0, io.EOF
	}
	n := copy(p, d.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (d *memDisk) WriteAt(p []byte, off int64) (int, error) {
	d.writeCalls++
	if d.failWriteNth > 0 && d.writeCalls == d.failWriteNth {
		return 0, d.failWriteErr
	}
	if off < 0 || off+int64(len(p)) > int64(len(d.data)) {
		return 0, errors.New("write out of bounds")
	}
	d.writes = append(d.writes, memWrite{offset: off, data: bytes.Clone(p), syncAt: d.syncCount})
	return copy(d.data[off:], p), nil
}

func (d *memDisk) Sync() error {
	d.syncCount++
	return nil
}

func loadSuperblockFixture(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "core", "ext4fs", "testdata", "superblock-metadata-csum.bin")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read superblock fixture: %v", err)
	}
	if len(data) != 1024 {
		t.Fatalf("fixture len = %d, want 1024", len(data))
	}
	return data
}

func makeExtSuperblock(t *testing.T, label string, withMetadataCsum bool) []byte {
	t.Helper()
	sb := bytes.Clone(loadSuperblockFixture(t))
	clear(sb[0x78 : 0x78+16])
	copy(sb[0x78:0x78+16], label)
	ro := binary.LittleEndian.Uint32(sb[0x64:])
	if withMetadataCsum {
		ro |= ext4fs.ROCompatMetadataCsum
		binary.LittleEndian.PutUint32(sb[0x64:], ro)
		sb[0x175] = 1
		table := crc32.MakeTable(crc32.Castagnoli)
		csum := ^crc32.Checksum(sb[:0x3FC], table)
		binary.LittleEndian.PutUint32(sb[0x3FC:], csum)
	} else {
		ro &^= ext4fs.ROCompatMetadataCsum
		binary.LittleEndian.PutUint32(sb[0x64:], ro)
		sb[0x175] = 0
		binary.LittleEndian.PutUint32(sb[0x3FC:], 0)
	}
	return sb
}

func buildBootFAT(t *testing.T, bootGUID [16]byte) []byte {
	t.Helper()
	id := bootcode.FormatGPTPartUUID(bootGUID)
	cmdline := "console=tty1 root=PARTUUID=" + id + "/PARTNROFF=1 ro " + strings.Repeat(" ", 16) + "\n"
	loader := "title gokrazy\nlinux /vmlinuz\noptions " + cmdline
	var buf bytes.Buffer
	fw, err := fat.NewWriter(&buf)
	if err != nil {
		t.Fatalf("fat.NewWriter: %v", err)
	}
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if err := fw.Mkdir("/loader", now); err != nil {
		t.Fatal(err)
	}
	if err := fw.Mkdir("/loader/entries", now); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		bootcode.CmdlinePath:     cmdline,
		bootcode.LoaderEntryPath: loader,
	} {
		w, err := fw.File(name, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := fw.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fixtureImageOpts struct {
	host        uint32
	diskGUID    [16]byte
	bootSectors uint64
	rootSectors uint64
	permSectors uint64
	rootAFill   byte
	rootBFill   byte
	mbrSeed     byte
	permSB      []byte
}

func buildFixtureImage(t *testing.T, opts fixtureImageOpts) ([]byte, gptfixture.Layout) {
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
	if opts.rootAFill == 0 {
		opts.rootAFill = 0xA1
	}
	if opts.rootBFill == 0 {
		opts.rootBFill = 0xB2
	}
	if opts.mbrSeed == 0 {
		opts.mbrSeed = 0x50
	}
	diskGUID := opts.diskGUID
	if diskGUID == ([16]byte{}) {
		diskGUID = [16]byte{0xaa, 0xbb, 0xcc, 0xdd, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	}
	bootFirst := bootcode.PackerBootStartLBA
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
		DiskGUID:    diskGUID,
		DiskSectors: permLast + 1 + 32 + 1,
		Partitions: []gptfixture.Partition{
			{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(opts.host, 1), First: bootFirst, Last: bootLast, Name: "boot"},
			{Type: gptfixture.TypeLinuxRootAMD64, GUID: gptfixture.GokrazyGUID(opts.host, 2), First: rootAFirst, Last: rootALast, Name: "rootA"},
			{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(opts.host, 3), First: rootBFirst, Last: rootBLast, Name: "rootB"},
			{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(opts.host, 4), First: permFirst, Last: permLast, Name: "perm"},
		},
	}
	img := layout.Image()
	for i := range 440 {
		img[i] = byte(int(opts.mbrSeed) + (i % 17))
	}
	bootBytes := buildBootFAT(t, layout.Partitions[0].GUID)
	copy(img[bootFirst*gptdisk.SectorBytes:], bootBytes)
	copy(img[rootAFirst*gptdisk.SectorBytes:], bytes.Repeat([]byte{opts.rootAFill}, int(opts.rootSectors*gptdisk.SectorBytes)))
	copy(img[rootBFirst*gptdisk.SectorBytes:], bytes.Repeat([]byte{opts.rootBFill}, int(opts.rootSectors*gptdisk.SectorBytes)))
	sb := opts.permSB
	if sb == nil {
		sb = loadSuperblockFixture(t)
	}
	copy(img[permFirst*gptdisk.SectorBytes+1024:], sb)
	// Fill trailing perm sectors with recognizable non-zero sentinel bytes.
	permDataOff := int(permFirst*gptdisk.SectorBytes) + 2048
	permEndOff := int((permLast + 1) * gptdisk.SectorBytes)
	for i := permDataOff; i < permEndOff; i++ {
		img[i] = byte(0x70 ^ (i % 31))
	}
	return img, layout
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return textbuf.StringHex(sum[:])
}

func writeGzipImageAndSHA(t *testing.T, dir, name string, raw []byte) (string, string) {
	t.Helper()
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(dir, name+".gz")
	if err := os.WriteFile(imgPath, gzBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	shaPath := imgPath + ".sha256"
	if err := os.WriteFile(shaPath, []byte(sha256Hex(gzBuf.Bytes())+"  "+name+".gz\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return imgPath, shaPath
}

func newStubDiskPath(t *testing.T) string {
	t.Helper()
	diskPath := filepath.Join(t.TempDir(), "sda")
	if err := os.WriteFile(partitionPath(diskPath, 4), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return diskPath
}

func stubDiskSeams(t *testing.T, disk *memDisk, diskPath string) {
	t.Helper()
	oldSelect, oldJudge := selectTargetDisk, judgeTargetDisk
	oldOpen, oldHTTPWhole, oldHTTPUpd := openTargetDisk, writeHTTPWholeImage, updateHTTPInPlace
	oldISOWhole, oldISOUpd, oldLocate := writeISOWholeImage, updateISOInPlace, locateISOMedia
	oldMount, oldUmount, oldSync := mountFS, umountFS, syncFS
	oldReboot, oldPoweroff, oldReread := rebootFS, poweroffFS, blkRereadPart
	oldGrowTbl, oldGrowFS, oldPerm, oldPrompt := growPermTable, growPermFS, permMount, promptReformat
	oldSize, oldSector := blkSizeBytes, blkSectorBytes
	oldOpenSequence, oldSequence := openDiskSequence, deviceSequence
	oldOpenSize, oldOpenSector := openDiskSizeBytes, openDiskSectorBytes

	t.Cleanup(func() {
		openDiskSizeBytes, openDiskSectorBytes = oldOpenSize, oldOpenSector
		openDiskSequence, deviceSequence = oldOpenSequence, oldSequence
		selectTargetDisk, judgeTargetDisk = oldSelect, oldJudge
		openTargetDisk, writeHTTPWholeImage, updateHTTPInPlace = oldOpen, oldHTTPWhole, oldHTTPUpd
		writeISOWholeImage, updateISOInPlace, locateISOMedia = oldISOWhole, oldISOUpd, oldLocate
		mountFS, umountFS, syncFS = oldMount, oldUmount, oldSync
		rebootFS, poweroffFS, blkRereadPart = oldReboot, oldPoweroff, oldReread
		growPermTable, growPermFS, permMount, promptReformat = oldGrowTbl, oldGrowFS, oldPerm, oldPrompt
		blkSizeBytes, blkSectorBytes = oldSize, oldSector
	})

	selectTargetDisk = func(string, []string, string) (string, error) { return diskPath, nil }
	openTargetDisk = func(string) (gptdisk.Disk, func() error, error) {
		return disk, func() error { return nil }, nil
	}
	openDiskSequence = func(gptdisk.Disk) (uint64, error) { return 1, nil }
	deviceSequence = func(string) (uint64, error) { return 1, nil }
	openDiskSizeBytes = func(gptdisk.Disk) (uint64, error) { return uint64(len(disk.data)), nil }
	openDiskSectorBytes = func(gptdisk.Disk) (uint32, error) { return gptdisk.SectorBytes, nil }
	blkSizeBytes = func(string) (uint64, error) { return uint64(len(disk.data)), nil }
	blkSectorBytes = func(string) (uint32, error) { return gptdisk.SectorBytes, nil }
	judgeTargetDisk = defaultJudgeTargetDisk
	writeHTTPWholeImage = defaultWriteHTTPWholeImage
	updateHTTPInPlace = defaultUpdateHTTPInPlace
	writeISOWholeImage = defaultWriteISOWholeImage
	updateISOInPlace = defaultUpdateISOInPlace
	locateISOMedia = func(string, string) (*isoMedia, error) {
		return &isoMedia{sourceDev: "/dev/sr0", sourceDisk: "sr0", mountPoint: isoMount}, nil
	}
	mountFS = func(_, _, _ string, _ bool) error { return nil }
	umountFS = func(string) error { return nil }
	syncFS = func() {}
	rebootFS = func() {}
	poweroffFS = func() {}
	blkRereadPart = func(string) error { return nil }
	growPermTable = func(string) error { return nil }
	growPermFS = func(_, _ string) error { return nil }
	permMount = filepath.Join(t.TempDir(), "perm")
	promptReformat = func(string) (bool, bool) { return false, false }
}

func TestJudgeTargetDiskMapsEveryPlacementAnswer(t *testing.T) {
	img, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	geom := gptdisk.Geometry{DiskBytes: uint64(len(img)), SectorBytes: gptdisk.SectorBytes}
	permOff := int(layout.Partitions[3].First * gptdisk.SectorBytes)

	t.Run("blank disk", func(t *testing.T) {
		blank := make([]byte, len(img))
		dec := judgeDisk(newMemDisk(blank), "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
		if dec.action != actionFirstInstall || !strings.Contains(dec.consoleMsg, "holds no Ze install") {
			t.Fatalf("got action=%v msg=%q", dec.action, dec.consoleMsg)
		}
	})

	t.Run("usable run primary", func(t *testing.T) {
		dec := judgeDisk(newMemDisk(img), "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
		if dec.action != actionUpdate || !strings.Contains(dec.consoleMsg, "keeping the persistent partition /dev/sda4") {
			t.Fatalf("got action=%v msg=%q", dec.action, dec.consoleMsg)
		}
	})

	t.Run("usable run torn primary repaired from backup", func(t *testing.T) {
		torn := bytes.Clone(img)
		torn[gptdisk.SectorBytes+16] ^= 0xff
		dec := judgeDisk(newMemDisk(torn), "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
		if dec.action != actionRepairAndUpdate || !strings.Contains(dec.consoleMsg, "writing the primary table again from the backup") {
			t.Fatalf("got action=%v msg=%q", dec.action, dec.consoleMsg)
		}
	})

	t.Run("first-install mark resumes under refuse", func(t *testing.T) {
		d := bytes.Clone(img)
		mark, lba := gptdisk.BuildMark(gptdisk.MarkFirstInstall, layout.DiskGUID, layout.Partitions[3].First)
		copy(d[lba*gptdisk.SectorBytes:], mark)
		dec := judgeDisk(newMemDisk(d), "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
		if dec.action != actionResumeFirstInstall || dec.markKind != gptdisk.MarkFirstInstall {
			t.Fatalf("got action=%v markKind=%v", dec.action, dec.markKind)
		}
	})

	t.Run("interrupted reformat mark", func(t *testing.T) {
		d := bytes.Clone(img)
		mark, lba := gptdisk.BuildMark(gptdisk.MarkReformat, layout.DiskGUID, layout.Partitions[3].First)
		copy(d[lba*gptdisk.SectorBytes:], mark)
		ref := judgeDisk(newMemDisk(d), "/dev/sda", geom, installarg.ModeRefuse, sourceISO)
		if ref.action != actionRefuse || !strings.Contains(ref.fixLine, "./bin/ze-host appliance iso --reformat accept") {
			t.Fatalf("refuse: got action=%v fix=%q", ref.action, ref.fixLine)
		}
		acc := judgeDisk(newMemDisk(d), "/dev/sda", geom, installarg.ModeAccept, sourceISO)
		if acc.action != actionReformat || acc.markKind != gptdisk.MarkReformat {
			t.Fatalf("accept: got action=%v markKind=%v", acc.action, acc.markKind)
		}
	})

	t.Run("unusable kinds", func(t *testing.T) {
		foreignMark, _ := gptdisk.BuildMark(gptdisk.MarkFirstInstall, [16]byte{9, 9, 9}, layout.Partitions[3].First)
		cases := []struct {
			name string
			sb   []byte
			want string
		}{
			{name: "no checksum", sb: makeExtSuperblock(t, "perm", false), want: "no metadata checksum"},
			{name: "zeros", sb: make([]byte, 1024), want: "only zeros"},
			{name: "foreign mark", sb: foreignMark, want: "another disk's in-progress mark"},
			{name: "other content", sb: bytes.Repeat([]byte{0xCC}, 1024), want: "unrecognized content"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := bytes.Clone(img)
				clear(d[permOff : permOff+2048])
				copy(d[permOff+1024:], tc.sb)
				ref := judgeDisk(newMemDisk(d), "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
				if ref.action != actionRefuse || !strings.Contains(ref.consoleMsg, tc.want) {
					t.Fatalf("refuse: action=%v msg=%q want %q", ref.action, ref.consoleMsg, tc.want)
				}
				if !strings.Contains(ref.fixLine, "set service image-server reformat accept") {
					t.Fatalf("fix line = %q", ref.fixLine)
				}
				acc := judgeDisk(newMemDisk(d), "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
				if acc.action != actionReformat || acc.markKind != gptdisk.MarkReformat {
					t.Fatalf("accept: action=%v mark=%v", acc.action, acc.markKind)
				}
			})
		}
	})

	t.Run("lone boot partition", func(t *testing.T) {
		lone := gptfixture.WithForeign([]gptfixture.Partition{
			{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x11223344, 1), First: 64, Last: 191, Name: "boot"},
		}, 512).Image()
		g := gptdisk.Geometry{DiskBytes: uint64(len(lone)), SectorBytes: gptdisk.SectorBytes}
		dec := judgeDisk(newMemDisk(lone), "/dev/sda", g, installarg.ModeRefuse, sourceHTTP)
		if dec.action != actionFirstInstall || !strings.Contains(dec.consoleMsg, "only the boot partition an uninstall left") {
			t.Fatalf("got action=%v msg=%q", dec.action, dec.consoleMsg)
		}
	})

	t.Run("ze outside run usable refused under accept", func(t *testing.T) {
		parts := []gptfixture.Partition{
			layout.Partitions[0],
			layout.Partitions[1],
			layout.Partitions[3], // rootB missing -> LayoutZeOutsideRun, entry 3 is perm GUID part 4
		}
		outside := gptfixture.WithForeign(parts, 128).Image()
		copy(outside[parts[2].First*gptdisk.SectorBytes+1024:], loadSuperblockFixture(t))
		g := gptdisk.Geometry{DiskBytes: uint64(len(outside)), SectorBytes: gptdisk.SectorBytes}
		dec := judgeDisk(newMemDisk(outside), "/dev/sda", g, installarg.ModeAccept, sourceHTTP)
		if dec.action != actionRefuse || !strings.Contains(dec.consoleMsg, "can be used, so it is kept") {
			t.Fatalf("got action=%v msg=%q", dec.action, dec.consoleMsg)
		}
	})

	t.Run("ze outside run unusable follows mode", func(t *testing.T) {
		parts := []gptfixture.Partition{
			layout.Partitions[0],
			layout.Partitions[1],
			layout.Partitions[3],
		}
		outside := gptfixture.WithForeign(parts, 128).Image()
		g := gptdisk.Geometry{DiskBytes: uint64(len(outside)), SectorBytes: gptdisk.SectorBytes}
		ref := judgeDisk(newMemDisk(outside), "/dev/sda", g, installarg.ModeRefuse, sourceHTTP)
		if ref.action != actionRefuse {
			t.Fatalf("refuse: got action=%v", ref.action)
		}
		acc := judgeDisk(newMemDisk(outside), "/dev/sda", g, installarg.ModeAccept, sourceHTTP)
		if acc.action != actionReformat {
			t.Fatalf("accept: got action=%v", acc.action)
		}
	})

	t.Run("non-512 sector disk", func(t *testing.T) {
		blank4k := make([]byte, 8*4096)
		g4k := gptdisk.Geometry{DiskBytes: uint64(len(blank4k)), SectorBytes: 4096}
		dec := judgeDisk(newMemDisk(blank4k), "/dev/sda", g4k, installarg.ModeRefuse, sourceHTTP)
		if dec.action != actionRefuse || !strings.Contains(dec.consoleMsg, "4096-byte sectors") {
			t.Fatalf("blank 4k: got action=%v msg=%q", dec.action, dec.consoleMsg)
		}
		gpt4k := bytes.Clone(blank4k)
		copy(gpt4k[4096:], "EFI PART")
		ref := judgeDisk(newMemDisk(gpt4k), "/dev/sda", g4k, installarg.ModeAccept, sourceHTTP)
		if ref.action != actionRefuse || !strings.Contains(ref.consoleMsg, "4096-byte sectors") {
			t.Fatalf("gpt 4k: got action=%v msg=%q", ref.action, ref.consoleMsg)
		}
	})

	t.Run("512-byte unreadable GPT inspects head for mark", func(t *testing.T) {
		badBoth := bytes.Clone(img)
		badBoth[gptdisk.SectorBytes+16] ^= 0xff
		badBoth[len(badBoth)-gptdisk.SectorBytes+16] ^= 0xff
		// Zero sector 0 case too.
		zeroMBR := bytes.Clone(badBoth)
		clear(zeroMBR[:gptdisk.SectorBytes])
		for _, tc := range []struct {
			name string
			raw  []byte
		}{
			{name: "protective MBR bad checksums", raw: badBoth},
			{name: "zeroed MBR bad checksums", raw: zeroMBR},
		} {
			dec := judgeDisk(newMemDisk(tc.raw), "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
			if dec.action != actionInspectHeadForMark {
				t.Fatalf("%s: got action=%v, want actionInspectHeadForMark", tc.name, dec.action)
			}
		}
		// Missing 0x55AA signature with 0xEE record elsewhere.
		noSig := make([]byte, len(img))
		noSig[446+4] = 0xee
		binary.LittleEndian.PutUint32(noSig[446+8:446+12], 10)
		dec := judgeDisk(newMemDisk(noSig), "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
		if dec.action != actionInspectHeadForMark {
			t.Fatalf("noSig 0xEE: got action=%v, want actionInspectHeadForMark", dec.action)
		}
	})

	t.Run("read error refused under accept", func(t *testing.T) {
		fd := newMemDisk(img)
		fd.hasFailRead = true
		fd.failReadAtLBA = 1
		fd.failReadErr = errors.New("input/output error")
		dec := judgeDisk(fd, "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
		if dec.action != actionRefuse || !strings.Contains(dec.consoleMsg, "sector 1") {
			t.Fatalf("read error: action=%v msg=%q", dec.action, dec.consoleMsg)
		}
	})
}
