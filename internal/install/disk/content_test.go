// Design: docs/architecture/appliance/on-device-installer.md -- a disk that holds other data is erased only on the operator's answer

package disk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

// otherDataSectors is the size of the disks below: a little more than the
// fixture image, and a whole number of 4096-byte sectors.
const otherDataSectors = 9600

// foreignPartitions is the layout of another operating system, before the
// sector where the fixture run beside it starts.
func foreignPartitions() []gptfixture.Partition {
	return []gptfixture.Partition{
		{Type: gptfixture.TypeEFISystem, GUID: [16]byte{0x31, 15: 1}, First: 64, Last: 127, Name: "EFI"},
		{Type: gptfixture.TypeLinuxFilesystem, GUID: [16]byte{0x32, 15: 2}, First: 128, Last: 1023, Name: "debian-root"},
	}
}

// gptDiskOf writes partitions as the table of a disk of otherDataSectors.
func gptDiskOf(partitions []gptfixture.Partition) gptfixture.Layout {
	layout := gptfixture.WithForeign(partitions, 0)
	layout.DiskSectors = otherDataSectors
	return layout
}

// TestInstallErasesOtherDataOnlyWhenAccepted runs the HTTP install whole over
// disks that hold something other than a Ze install.
//
// VALIDATES: such a disk is left byte for byte as it was under refuse, under
// an absent answer and under an ask nobody accepts, with a message that names
// what was found and how to accept, and is written under accept.
// PREVENTS: an install that takes a disk with no Ze partition for a blank one
// and overwrites another operating system without asking.
func TestInstallErasesOtherDataOnlyWhenAccepted(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	const diskBytes = otherDataSectors * gptdisk.SectorBytes
	if len(img) > diskBytes {
		t.Fatalf("fixture image is %d bytes, over the %d-byte disks of this test", len(img), diskBytes)
	}
	withBytes := func(offset int, data []byte) []byte {
		raw := make([]byte, diskBytes)
		copy(raw[offset:], data)
		return raw
	}
	msdosExt4 := gptfixture.MSDOSDisk(otherDataSectors, []gptfixture.MSDOSRecord{{Type: 0x83, FirstLBA: 64, Sectors: 4096}})
	copy(msdosExt4[64*gptdisk.SectorBytes+1024:], makeExtSuperblock(t, "debian-root", true))

	runBeside := foreignPartitions()
	for i, kind := range [][16]byte{gptfixture.TypeEFISystem, gptfixture.TypeLinuxRootAMD64, gptfixture.TypeLinuxFilesystem, gptfixture.TypeLinuxFilesystem} {
		first := uint64(1024 + 64*i)
		runBeside = append(runBeside, gptfixture.Partition{
			Type: kind, GUID: gptfixture.GokrazyGUID(0x99887766, byte(i+1)), First: first, Last: first + 63,
		})
	}
	loneBeside := runBeside[:3]

	// withMark puts an in-progress mark in the persistent partition, which is
	// the last partition of the layout.
	withMark := func(layout gptfixture.Layout, kind gptdisk.MarkKind) []byte {
		raw := layout.Image()
		perm := layout.Partitions[len(layout.Partitions)-1]
		mark, lba := gptdisk.BuildMark(kind, layout.DiskGUID, perm.First)
		copy(raw[lba*gptdisk.SectorBytes:], mark)
		return raw
	}
	// tornBy puts the start of another disk over raw, with a header whose
	// checksum fails, so that only the backup table of raw can be read.
	const headBytes = 34 * gptdisk.SectorBytes
	tornBy := func(raw, start []byte) []byte {
		torn := bytes.Clone(raw)
		copy(torn[:headBytes], start[:headBytes])
		torn[gptdisk.SectorBytes+16] ^= 0xff
		return torn
	}
	foreign := gptDiskOf(foreignPartitions()).Image()
	loneBoot := gptDiskOf([]gptfixture.Partition{
		{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x99887766, 1), First: 64, Last: 191, Name: "boot"},
	}).Image()
	loneBootStaleBackup := bytes.Clone(foreign)
	copy(loneBootStaleBackup[:headBytes], loneBoot[:headBytes])
	loneBootWithRecord := bytes.Clone(loneBoot)
	record := loneBootWithRecord[446+3*16:][:16]
	record[4] = 0x83
	binary.LittleEndian.PutUint32(record[8:], 512)
	binary.LittleEndian.PutUint32(record[12:], 256)
	stoppedFirstInstall := withMark(gptDiskOf(runBeside[2:]), gptdisk.MarkFirstInstall)

	// The bytes of a LUKS header stand where an MBR has its records and its
	// signature. Record 1 then points past the disk, and record 2 inside it.
	luks := bytes.Repeat([]byte{0x5a}, gptdisk.SectorBytes)
	copy(luks, "LUKS\xba\xbe\x00\x02")
	binary.LittleEndian.PutUint32(luks[446+16+8:], 64)

	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{name: "GPT of another system", raw: gptDiskOf(foreignPartitions()).Image(), want: `partition 2 "debian-root"`},
		{name: "MBR with an ext4 partition", raw: msdosExt4, want: "MBR partition 1 of type 0x83"},
		{name: "empty GPT", raw: gptDiskOf(nil).Image(), want: "a partition table with no partition in it"},
		{name: "ext4 on the bare disk", raw: withBytes(1024, makeExtSuperblock(t, "data", true)), want: "data outside any partition table"},
		{name: "LVM label on the bare disk", raw: withBytes(gptdisk.SectorBytes, []byte("LABELONE")), want: "at byte 512"},
		{name: "RAID superblock at the end", raw: withBytes(diskBytes-8192, []byte{0xfc, 0x4e, 0x2b, 0xa9}), want: "data outside any partition table"},
		{name: "partition table cleared", raw: withBytes(1<<20+1024, makeExtSuperblock(t, "root", true)), want: "data outside any partition table"},
		{name: "Ze boot partition beside another system", raw: gptDiskOf(loneBeside).Image(), want: `partition 1 "EFI"`},
		{name: "unusable Ze run beside another system", raw: gptDiskOf(runBeside).Image(), want: "beside other partitions"},
		{name: "stopped first install beside another system", raw: withMark(gptDiskOf(runBeside), gptdisk.MarkFirstInstall), want: `an install that did not finish) beside other partitions: partition 1 "EFI"`},
		{name: "stopped reformat beside another system", raw: withMark(gptDiskOf(runBeside), gptdisk.MarkReformat), want: "the last accepted reformat did not finish) beside other partitions"},
		{name: "lone boot in the backup, another system in the torn primary", raw: tornBy(loneBoot, foreign), want: `another copy of its partition table names partition 1 "EFI", partition 2 "debian-root"`},
		{name: "lone boot in the primary, another system in the backup", raw: loneBootStaleBackup, want: `another copy of its partition table names partition 1 "EFI", partition 2 "debian-root"`},
		{name: "lone boot beside a partition only the MBR names", raw: loneBootWithRecord, want: "a boot partition of Ze beside MBR partition 4 of type 0x83"},
		{name: "lone boot read from the backup alone", raw: tornBy(loneBoot, loneBoot), want: "read from the backup partition table"},
		{name: "stopped first install in the backup, another system in the torn primary", raw: tornBy(stoppedFirstInstall, foreign), want: `an install that did not finish), while another copy of its partition table names partition 1 "EFI"`},
		{name: "stopped first install read from the backup alone", raw: tornBy(stoppedFirstInstall, stoppedFirstInstall), want: "read from the backup partition table"},
		{name: "LUKS on the bare disk", raw: withBytes(0, luks), want: "(the first of it at byte 0)"},
	}
	answers := []struct {
		name        string
		reformat    string
		accepted    bool
		interactive bool
		wantErased  bool
	}{
		{name: "refuse", reformat: installarg.ValueRefuse},
		{name: "absent", reformat: ""},
		{name: "ask non-TTY", reformat: installarg.ValueAsk},
		{name: "ask TTY declined", reformat: installarg.ValueAsk, interactive: true},
		{name: "accept", reformat: installarg.ValueAccept, wantErased: true},
		{name: "ask TTY accepted", reformat: installarg.ValueAsk, accepted: true, interactive: true, wantErased: true},
	}

	host, port, _ := startRealImageHTTPServer(t, img)
	for _, tc := range cases {
		for _, answer := range answers {
			t.Run(tc.name+"/"+answer.name, func(t *testing.T) {
				disk := newMemDisk(tc.raw)
				stubDiskSeams(t, disk, newStubDiskPath(t))
				prompt := ""
				promptReformat = func(text string) (bool, bool) {
					prompt = text
					return answer.accepted, answer.interactive
				}
				capture := captureDefaultSlog(t)
				cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: answer.reformat}
				code := runHTTP(cfg)

				told, fix := false, ""
				for _, rec := range capture.snapshot() {
					if !strings.Contains(rec.msg, tc.want) {
						continue
					}
					if strings.Contains(rec.msg, "everything on it is lost") {
						told = true
						fix = rec.attrs["fix"]
					}
				}
				if !told {
					t.Fatalf("no message names %q and the loss, got %+v", tc.want, capture.snapshot())
				}
				if answer.reformat == installarg.ValueAsk {
					if !strings.Contains(prompt, tc.want) {
						t.Fatalf("prompt = %q, want it to name %q", prompt, tc.want)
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
				for _, want := range []string{"set service image-server reformat accept", "ze.reformat=accept", "ze.target"} {
					if !strings.Contains(fix, want) {
						t.Fatalf("fix = %q, want it to name %q", fix, want)
					}
				}
			})
		}
	}
}

// VALIDATES: a disk of 4096-byte sectors is refused under every answer, blank or
// not, over HTTP and from an ISO, with no byte written and the fix that works.
// PREVENTS: an image whose table no kernel finds on such a disk being written
// over it, and an install that prints the same fix for ever.
func TestDiskOf4096ByteSectorsIsRefused(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	host, port, _ := startRealImageHTTPServer(t, img)
	blank := make([]byte, otherDataSectors*gptdisk.SectorBytes)
	bareExt4 := bytes.Clone(blank)
	copy(bareExt4[1024:], makeExtSuperblock(t, "data", true))
	bareLUKS := bytes.Clone(blank)
	copy(bareLUKS, "LUKS\xba\xbe\x00\x02")
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{name: "blank", raw: blank},
		{name: "ext4 on the bare disk", raw: bareExt4},
		{name: "LUKS on the bare disk", raw: bareLUKS},
	} {
		for _, source := range []string{sourceHTTP, sourceISO} {
			for _, reformat := range []string{installarg.ValueAccept, installarg.ValueRefuse, ""} {
				t.Run(tc.name+"/"+source+"/reformat="+reformat, func(t *testing.T) {
					disk := newMemDisk(tc.raw)
					stubDiskSeams(t, disk, newStubDiskPath(t))
					openDiskSectorBytes = func(gptdisk.Disk) (uint32, error) { return 4096, nil }
					capture := captureDefaultSlog(t)
					var code int
					if source == sourceHTTP {
						code = runHTTP(installConfig{Source: source, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: reformat})
					} else {
						code = runISO(installConfig{Source: source, Image: "ze.img.gz", MediaID: strings.Repeat("0", 32), Reformat: reformat})
					}
					if code != 1 {
						t.Fatalf("install = %d, want 1", code)
					}
					if len(disk.writes) != 0 {
						t.Fatalf("expected 0 writes, got %d", len(disk.writes))
					}
					fix := ""
					for _, rec := range capture.snapshot() {
						if strings.Contains(rec.msg, "4096-byte sectors") {
							fix = rec.attrs["fix"]
						}
					}
					if fix != fixNon512Disk {
						t.Errorf("fix = %q, want the one for a disk with 512-byte sectors; logs=%+v", fix, capture.snapshot())
					}
				})
			}
		}
	}
}

// TestRunISOErasesOtherDataOnlyWhenAccepted runs the ISO install whole over a
// disk of another system.
//
// VALIDATES: the ISO install leaves the disk as it was without an acceptance
// and names the ways an ISO operator has to accept, and writes it with one.
// PREVENTS: an ISO refusal that sends the operator to an image server.
func TestRunISOErasesOtherDataOnlyWhenAccepted(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	imgPath, shaPath := writeGzipImageAndSHA(t, t.TempDir(), "ze.img", img)
	foreign := gptDiskOf(foreignPartitions()).Image()
	for _, tc := range []struct {
		name       string
		reformat   string
		accepted   bool
		wantErased bool
	}{
		{name: "refuse", reformat: installarg.ValueRefuse},
		{name: "ask declined", reformat: installarg.ValueAsk},
		{name: "ask accepted", reformat: installarg.ValueAsk, accepted: true, wantErased: true},
		{name: "accept", reformat: installarg.ValueAccept, wantErased: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := newMemDisk(foreign)
			stubDiskSeams(t, disk, newStubDiskPath(t))
			promptReformat = func(string) (bool, bool) { return tc.accepted, true }
			writeISOWholeImage = func(_, _, target string, decision *diskDecision) error {
				return defaultWriteISOWholeImage(imgPath, shaPath, target, decision)
			}
			capture := captureDefaultSlog(t)
			code := runISO(installConfig{Source: sourceISO, Image: "ze.img.gz", MediaID: strings.Repeat("0", 32), Reformat: tc.reformat})
			if tc.wantErased {
				if code != 0 {
					t.Fatalf("runISO = %d, want 0; logs=%+v", code, capture.snapshot())
				}
				assertDiskSliceEqual(t, "written image", disk.data[:len(img)], img)
				return
			}
			if code != 1 {
				t.Fatalf("runISO = %d, want 1", code)
			}
			if len(disk.writes) != 0 {
				t.Fatalf("expected 0 writes, got %d", len(disk.writes))
			}
			fix := ""
			for _, rec := range capture.snapshot() {
				if strings.Contains(rec.msg, `partition 2 "debian-root"`) {
					fix = rec.attrs["fix"]
				}
			}
			for _, want := range []string{"./bin/ze-host appliance iso --reformat accept <name>", "ze.reformat=accept", "ze.target"} {
				if !strings.Contains(fix, want) {
					t.Errorf("fix = %q, want it to name %q", fix, want)
				}
			}
			for _, other := range []string{"image-server", "install remote"} {
				if strings.Contains(fix, other) {
					t.Errorf("fix = %q names %q, which an ISO install does not have", fix, other)
				}
			}
		})
	}
}

// openedDisk is one open of a target disk. It refuses a write after its close.
type openedDisk struct {
	*memDisk
	closes int
}

func (d *openedDisk) WriteAt(p []byte, off int64) (int, error) {
	if d.closes > 0 {
		return 0, errors.New("write after close")
	}
	return d.memDisk.WriteAt(p, off)
}

// TestInstallWritesOnlyTheDiskItJudged gives the name of the target disk to
// another system's disk as soon as the installer has opened the first one.
//
// VALIDATES: the whole image, the in-place update and the repair of the primary
// table all go through the disk the judgment opened, over HTTP and from an ISO,
// and that disk is closed once, on a refusal too.
// PREVENTS: a disk that took the name after the judgment being overwritten.
func TestInstallWritesOnlyTheDiskItJudged(t *testing.T) {
	oldImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	newImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x55667788, rootAFill: 0xC1})
	torn := bytes.Clone(oldImg)
	torn[gptdisk.SectorBytes+16] ^= 0xff
	foreign := gptDiskOf(foreignPartitions()).Image()
	imgPath, shaPath := writeGzipImageAndSHA(t, t.TempDir(), "ze.img", newImg)
	host, port, _ := startRealImageHTTPServer(t, newImg)

	for _, tc := range []struct {
		name     string
		judged   []byte
		wantCode int
	}{
		{name: "whole image", judged: make([]byte, len(newImg))},
		{name: "in-place update", judged: oldImg},
		{name: "table repair and update", judged: torn},
		{name: "refused", judged: foreign, wantCode: 1},
	} {
		for _, source := range []string{sourceHTTP, sourceISO} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				judged := &openedDisk{memDisk: newMemDisk(tc.judged)}
				usurper := newMemDisk(foreign)
				stubDiskSeams(t, judged.memDisk, newStubDiskPath(t))
				opens := 0
				openTargetDisk = func(string) (gptdisk.Disk, func() error, error) {
					opens++
					if opens > 1 {
						return usurper, func() error { return nil }, nil
					}
					return judged, func() error { judged.closes++; return nil }, nil
				}
				writeISOWholeImage = func(_, _, target string, decision *diskDecision) error {
					return defaultWriteISOWholeImage(imgPath, shaPath, target, decision)
				}
				updateISOInPlace = func(_, _ string, decision *diskDecision) error {
					return defaultUpdateISOInPlace(imgPath, shaPath, decision)
				}
				capture := captureDefaultSlog(t)

				var code int
				if source == sourceHTTP {
					code = runHTTP(installConfig{Source: source, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: installarg.ValueRefuse})
				} else {
					code = runISO(installConfig{Source: source, Image: "ze.img.gz", MediaID: strings.Repeat("0", 32), Reformat: installarg.ValueRefuse})
				}
				if code != tc.wantCode {
					t.Fatalf("install = %d, want %d; logs=%+v", code, tc.wantCode, capture.snapshot())
				}
				if len(usurper.writes) != 0 {
					t.Fatalf("%d writes reached the disk that took the name", len(usurper.writes))
				}
				if opens != 1 {
					t.Errorf("the target disk was opened %d times, want once", opens)
				}
				if judged.closes != 1 {
					t.Errorf("the judged disk was closed %d times, want once", judged.closes)
				}
				wrote := len(judged.writes) > 0
				if wrote != (tc.wantCode == 0) {
					t.Errorf("writes to the judged disk = %d with exit code %d", len(judged.writes), code)
				}
			})
		}
	}
}

// TestONIERecordWithoutMBRSignatureIsRefused clears the 55 AA of an MBR disk
// whose record still points at an ext filesystem.
//
// VALIDATES: the disk is refused under accept, by ONIE's label, by a vendor's
// diagnostics label, and when the filesystem's checksum fails.
// PREVENTS: the records of a disk without a signature being ignored whole,
// which would let an accepted install erase ONIE.
func TestONIERecordWithoutMBRSignatureIsRefused(t *testing.T) {
	badChecksum := makeExtSuperblock(t, "data", true)
	badChecksum[0x3FC] ^= 0xff
	for _, tc := range []struct {
		name string
		sb   []byte
		want string
	}{
		{name: "ONIE-BOOT", sb: makeExtSuperblock(t, "ONIE-BOOT", true), want: "ONIE-BOOT"},
		{name: "diagnostics", sb: makeExtSuperblock(t, "ACME-DIAG", false), want: "ACME-DIAG"},
		{name: "failed checksum", sb: badChecksum, want: "record 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := gptfixture.MSDOSDisk(128, []gptfixture.MSDOSRecord{{Type: 0x83, FirstLBA: 34, Sectors: 64}})
			copy(raw[34*gptdisk.SectorBytes+1024:], tc.sb)
			clear(raw[510:512])
			geom := gptdisk.Geometry{DiskBytes: uint64(len(raw)), SectorBytes: gptdisk.SectorBytes}
			dec := judgeDisk(newMemDisk(raw), "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
			if dec.action != actionRefuse {
				t.Fatalf("action = %v, want actionRefuse; msg = %q", dec.action, dec.consoleMsg)
			}
			if !strings.Contains(dec.consoleMsg, tc.want) {
				t.Fatalf("msg = %q, want it to name %q", dec.consoleMsg, tc.want)
			}
		})
	}
}

// TestStoppedEraseOfOtherDataAsksAgain stops an accepted erase after the image
// was written and before its checksum passed.
//
// VALIDATES: the next run without an acceptance writes nothing, and says that
// the last accepted erase of the disk did not finish.
// PREVENTS: one acceptance standing for a later install, and a message that
// calls another system's disk a persistent partition being reformatted.
func TestStoppedEraseOfOtherDataAsksAgain(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	disk := newMemDisk(gptDiskOf(foreignPartitions()).Image())
	geom := gptdisk.Geometry{DiskBytes: uint64(len(disk.data)), SectorBytes: gptdisk.SectorBytes}

	accepted := judgeDisk(disk, "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
	if accepted.action != actionReformat {
		t.Fatalf("accept: action = %v, want actionReformat", accepted.action)
	}
	stopped := func() error { return errors.New("sha256 mismatch") }
	if err := writeWholeImageFromStream(disk, bytes.NewReader(img), stopped, &accepted); err == nil {
		t.Fatal("expected the checksum failure")
	}
	const stoppedErase = "the last accepted erase of /dev/sda did not finish"
	refused := judgeDisk(disk, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
	if refused.action != actionRefuse {
		t.Fatalf("refuse after a stopped erase: action = %v, want actionRefuse", refused.action)
	}
	if want := stoppedErase + ". Nothing was written to /dev/sda."; refused.consoleMsg != want {
		t.Errorf("refuse after a stopped erase says %q, want %q", refused.consoleMsg, want)
	}
	again := judgeDisk(disk, "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
	if again.action != actionReformat {
		t.Fatalf("accept after a stopped erase: action = %v, want actionReformat", again.action)
	}
	if want := stoppedErase + ". ze.reformat=accept was given: erasing /dev/sda again"; again.consoleMsg != want {
		t.Errorf("accept after a stopped erase says %q, want %q", again.consoleMsg, want)
	}
}

// TestBlankProbeReadErrorIsRefused fails a read past every sector the partition
// table scan reads.
//
// VALIDATES: a disk whose ends cannot be read is refused, also under accept.
// PREVENTS: an unreadable disk being called blank.
func TestBlankProbeReadErrorIsRefused(t *testing.T) {
	disk := newMemDisk(make([]byte, otherDataSectors*gptdisk.SectorBytes))
	disk.hasFailRead = true
	disk.failReadAtLBA = 5000
	disk.failReadErr = errors.New("input/output error")
	geom := gptdisk.Geometry{DiskBytes: uint64(len(disk.data)), SectorBytes: gptdisk.SectorBytes}
	for _, mode := range []installarg.Mode{installarg.ModeAccept, installarg.ModeRefuse} {
		dec := judgeDisk(disk, "/dev/sda", geom, mode, sourceHTTP)
		if dec.action != actionRefuse {
			t.Fatalf("mode %s: action = %v, want actionRefuse", mode, dec.action)
		}
		if !strings.Contains(dec.consoleMsg, "cannot tell what the disk holds") {
			t.Fatalf("mode %s: msg = %q", mode, dec.consoleMsg)
		}
	}
}

// oneByteDisk reads as zeros but for one byte, so a test probes a large disk
// without holding it in memory.
type oneByteDisk struct {
	size int64
	at   int64 // offset of the byte that is not zero, or -1
}

func (d oneByteDisk) ReadAt(p []byte, off int64) (int, error) {
	n := int(min(int64(len(p)), d.size-off))
	clear(p[:n])
	if d.at >= off {
		if d.at < off+int64(n) {
			p[d.at-off] = 1
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// VALIDATES: a byte anywhere in the first or last 16 MiB is seen, at the
// boundaries of both windows and on a disk too small for two windows.
// PREVENTS: a signature at either end of a disk being missed.
func TestFirstDataByteCoversBothEnds(t *testing.T) {
	const large = 5 * blankProbeBytes
	for _, tc := range []struct {
		name  string
		size  int64
		at    int64
		found bool
	}{
		{name: "blank", size: large, at: -1},
		{name: "first byte", size: large, at: 0, found: true},
		{name: "last byte of the first window", size: large, at: blankProbeBytes - 1, found: true},
		{name: "between the windows", size: large, at: blankProbeBytes},
		{name: "last byte between the windows", size: large, at: large - blankProbeBytes - 1},
		{name: "first byte of the last window", size: large, at: large - blankProbeBytes, found: true},
		{name: "last byte", size: large, at: large - 1, found: true},
		{name: "middle of a disk of two windows", size: 2 * blankProbeBytes, at: blankProbeBytes, found: true},
		{name: "middle of a disk one sector over two windows", size: 2*blankProbeBytes + 512, at: blankProbeBytes + 512, found: true},
		{name: "small disk, last byte", size: 4096, at: 4095, found: true},
		{name: "small blank disk", size: 4096, at: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			geom := gptdisk.Geometry{DiskBytes: uint64(tc.size), SectorBytes: gptdisk.SectorBytes}
			offset, found, err := firstDataByte(oneByteDisk{size: tc.size, at: tc.at}, geom)
			if err != nil {
				t.Fatal(err)
			}
			if found != tc.found {
				t.Fatalf("found = %v, want %v", found, tc.found)
			}
			if tc.found {
				if offset != uint64(tc.at) {
					t.Fatalf("offset = %d, want %d", offset, tc.at)
				}
			}
		})
	}
}

// VALIDATES: a message names a bounded number of partitions, and a partition
// name cannot put a control character on the console.
func TestDescribeGPTPartitionsIsBoundedAndQuoted(t *testing.T) {
	entries := make([]gptdisk.Entry, partitionsNamedMax+2)
	for i := range entries {
		entries[i].Number = i + 1
	}
	for i, unit := range utf16.Encode([]rune("a\x1b[2J")) {
		entries[0].Name[2*i] = byte(unit)
	}
	got := describeGPTPartitions(entries)
	if strings.ContainsRune(got, 0x1b) {
		t.Fatalf("message carries a raw escape: %q", got)
	}
	if !strings.HasSuffix(got, "partition 8 and 2 more") {
		t.Fatalf("message = %q, want it to end with the count of the rest", got)
	}
}
