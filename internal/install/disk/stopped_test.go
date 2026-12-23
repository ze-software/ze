// Design: docs/architecture/appliance/on-device-installer.md -- a stopped install of Ze resumes alone, and never over another system

package disk

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/bootcode"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

// loneBootDisk is what an uninstall leaves: a disk that holds only the boot
// partition of another appliance, of another size than the fixture image's.
func loneBootDisk() []byte {
	return gptDiskOf([]gptfixture.Partition{{
		Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x99887766, 1),
		First: bootcode.PackerBootStartLBA, Last: bootcode.PackerBootStartLBA + 99, Name: "boot",
	}}).Image()
}

// stoppedBeforeMBR writes over start what an install of img leaves when it
// stops after the image's table and before the image's first sector.
func stoppedBeforeMBR(start, img []byte, layout *gptfixture.Layout, kind gptdisk.MarkKind) []byte {
	raw := bytes.Clone(start)
	mark, lba := gptdisk.BuildMark(kind, layout.DiskGUID, layout.Partitions[3].First)
	copy(raw[lba*gptdisk.SectorBytes:], mark)
	copy(raw[gptdisk.SectorBytes:tableHeadBytes], img[gptdisk.SectorBytes:tableHeadBytes])
	return raw
}

// markOffset is the byte where an install of the image of layout puts its mark.
func markOffset(layout *gptfixture.Layout) uint64 {
	_, lba := gptdisk.BuildMark(gptdisk.MarkFirstInstall, layout.DiskGUID, layout.Partitions[3].First)
	return lba * gptdisk.SectorBytes
}

// withBadHeaders breaks the checksum of both headers of raw.
func withBadHeaders(raw []byte) []byte {
	bad := bytes.Clone(raw)
	bad[gptdisk.SectorBytes+16] ^= 0xff
	bad[len(bad)-gptdisk.SectorBytes+16] ^= 0xff
	return bad
}

// TestFirstInstallMarkResumesOnlyOnADiskOfZe runs the HTTP install whole over
// disks that carry the mark of a stopped first install and no table that can be
// read.
//
// VALIDATES: a disk with nothing but that install, or a lone boot partition of
// Ze under it, is written under refuse without a question. One that another
// system was put on since is written only when accepted, and one of ONIE's
// never. Data that names no partition counts as another system.
// PREVENTS: a mark that outlived the install erasing a later system.
func TestFirstInstallMarkResumesOnlyOnADiskOfZe(t *testing.T) {
	img, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	blank := make([]byte, otherDataSectors*gptdisk.SectorBytes)
	stopped := stoppedBeforeMBR(blank, img, &layout, gptdisk.MarkFirstInstall)

	// withMBROf puts an MBR partition table over the stopped install, with an
	// ext4 filesystem of the given name in its partition.
	withMBROf := func(volume string) []byte {
		raw := bytes.Clone(stopped)
		mbr := gptfixture.MSDOSDisk(1, []gptfixture.MSDOSRecord{{Type: 0x83, FirstLBA: 128, Sectors: 4096}})
		copy(raw, mbr)
		copy(raw[128*gptdisk.SectorBytes+1024:], makeExtSuperblock(t, volume, true))
		return raw
	}
	withFirstSector := bytes.Clone(stopped)
	copy(withFirstSector, "\xebboot code")

	// Another system was installed over the stopped install, and then both of
	// its tables were cleared: only its protective MBR and its files are left.
	zapped := bytes.Clone(blank)
	copy(zapped[:gptdisk.SectorBytes], gptDiskOf(nil).Image())
	copy(zapped[1<<20+1024:], makeExtSuperblock(t, "debian-root", true))
	onlyMark := stoppedBeforeMBR(blank, make([]byte, tableHeadBytes), &layout, gptdisk.MarkFirstInstall)
	copy(zapped[markOffset(&layout):], onlyMark[markOffset(&layout):][:gptdisk.SectorBytes])

	// The first install stopped before a sector of its table reached the disk.
	// Then the whole disk was given to a RAID, whose superblock is at byte 4096.
	loneBoot := loneBootDisk()
	withRAID := bytes.Clone(loneBoot)
	copy(withRAID[markOffset(&layout):], onlyMark[markOffset(&layout):][:gptdisk.SectorBytes])
	copy(withRAID[4096:], "\xfc\x4e\x2b\xa9\x01")
	withRAIDZeroMBR := bytes.Clone(withRAID)
	clear(withRAIDZeroMBR[:gptdisk.SectorBytes])

	// Only the header of the image's table reached the disk.
	loneBootHeader := bytes.Clone(loneBoot)
	copy(loneBootHeader[markOffset(&layout):], onlyMark[markOffset(&layout):][:gptdisk.SectorBytes])
	copy(loneBootHeader[gptdisk.SectorBytes:2*gptdisk.SectorBytes], img[gptdisk.SectorBytes:])
	loneBootWithData := bytes.Clone(loneBootHeader)
	copy(loneBootWithData[1<<20+1024:], makeExtSuperblock(t, "data", true))

	// A GPT disk of another system has the protective record alone.
	foreign := gptDiskOf(foreignPartitions()).Image()
	clear(foreign[446:462])
	mark, markLBA := gptdisk.BuildMark(gptdisk.MarkFirstInstall, layout.DiskGUID, layout.Partitions[3].First)
	copy(foreign[markLBA*gptdisk.SectorBytes:], mark)

	const (
		resumes = "resumes"
		asks    = "asks"
		refuses = "refuses"
	)
	host, port, _ := startRealImageHTTPServer(t, img)
	for _, tc := range []struct {
		name   string
		raw    []byte
		result string
		want   string
	}{
		{name: "blank disk stopped before the MBR", raw: stopped, result: resumes, want: "did not finish: writing the whole image again"},
		{name: "blank disk stopped after the mark", raw: onlyMark, result: resumes, want: "did not finish: writing the whole image again"},
		{name: "lone boot stopped before the entries", raw: loneBootHeader, result: resumes, want: "did not finish: writing the whole image again"},
		{name: "lone boot stopped before the entries, and data outside it", raw: loneBootWithData, result: asks, want: "data that an install of Ze does not leave (the first of it at byte 1049"},
		{name: "lone boot with both headers bad", raw: withBadHeaders(stoppedBeforeMBR(loneBoot, img, &layout, gptdisk.MarkFirstInstall)), result: asks, want: `a damaged partition table that names partition 1 "boot"`},
		{name: "tables of another system cleared", raw: zapped, result: asks, want: "data that an install of Ze does not leave (the first of it at byte 1049"},
		{name: "RAID over a lone boot", raw: withRAID, result: asks, want: "a damaged partition table that names partition 25"},
		{name: "RAID over a lone boot, first sector cleared", raw: withRAIDZeroMBR, result: asks, want: "a damaged partition table that names"},
		{name: "MBR of another system", raw: withMBROf("debian-root"), result: asks, want: "MBR partition 1 of type 0x83"},
		{name: "MBR of ONIE", raw: withMBROf("ONIE-BOOT"), result: refuses, want: "ONIE-BOOT"},
		{name: "data in the first sector", raw: withFirstSector, result: asks, want: "data that an install of Ze does not leave (the first of it at byte 0)"},
		{name: "GPT of another system with both headers bad", raw: withBadHeaders(foreign), result: asks, want: `partition 2 "debian-root"`},
	} {
		for _, reformat := range []string{installarg.ValueRefuse, installarg.ValueAccept} {
			t.Run(tc.name+"/"+reformat, func(t *testing.T) {
				disk := newMemDisk(tc.raw)
				stubDiskSeams(t, disk, newStubDiskPath(t))
				promptReformat = func(text string) (bool, bool) {
					t.Errorf("the install asked %q", text)
					return false, false
				}
				capture := captureDefaultSlog(t)
				code := runHTTP(installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: reformat})

				told := false
				for _, rec := range capture.snapshot() {
					if strings.Contains(rec.msg, tc.want) {
						told = true
					}
				}
				if !told {
					t.Errorf("no message contains %q, got %+v", tc.want, capture.snapshot())
				}
				written := tc.result == resumes
				if tc.result == asks {
					written = reformat == installarg.ValueAccept
				}
				if written {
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
			})
		}
	}
}

// TestStoppedFirstInstallNeedsNoAnswer stops a first install after every write,
// on a blank disk and over the lone boot partition of another appliance. A disk
// keeps the sectors of one write in any order, so a stop inside the image's
// table leaves any of its sectors without the others.
//
// VALIDATES: under refuse, the next run finishes the install, or updates it when
// the last write was done.
// PREVENTS: a remote install that stops for good because the old table of the
// boot partition is still at the end of the disk, or because the entries of the
// image reached the disk before their header.
func TestStoppedFirstInstallNeedsNoAnswer(t *testing.T) {
	geom := gptdisk.Geometry{DiskBytes: otherDataSectors * gptdisk.SectorBytes, SectorBytes: gptdisk.SectorBytes}
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	verified := func() error { return nil }

	for _, tc := range []struct {
		name  string
		start []byte
	}{
		{name: "blank disk", start: make([]byte, geom.DiskBytes)},
		{name: "lone boot of another appliance", start: loneBootDisk()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorded := newMemDisk(tc.start)
			first := judgeDisk(recorded, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
			if first.action != actionFirstInstall {
				t.Fatalf("action = %v, want actionFirstInstall; msg = %q", first.action, first.consoleMsg)
			}
			if err := writeWholeImageFromStream(recorded, bytes.NewReader(img), verified, &first); err != nil {
				t.Fatal(err)
			}
			disk := newMemDisk(tc.start)
			resumed, inspected := 0, 0
			for index, write := range recorded.writes {
				// Only the sectors that the write changes can be missing after it.
				var changed []int
				if write.offset == gptdisk.SectorBytes {
					for at := 0; at < len(write.data); at += gptdisk.SectorBytes {
						if !bytes.Equal(write.data[at:at+gptdisk.SectorBytes], disk.data[write.offset+int64(at):][:gptdisk.SectorBytes]) {
							changed = append(changed, at)
						}
					}
					if len(changed) != 2 {
						t.Fatalf("the table write changes sectors at %v, want the header and one sector of entries", changed)
					}
				}
				before := bytes.Clone(disk.data[write.offset:][:len(write.data)])
				subsets := 1 << len(changed)
				for missing := range subsets {
					copy(disk.data[write.offset:], write.data)
					for bit, at := range changed {
						if missing&(1<<bit) != 0 {
							copy(disk.data[write.offset+int64(at):][:gptdisk.SectorBytes], before[at:])
						}
					}
					dec := judgeDisk(disk, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
					switch dec.action {
					case actionUpdate, actionFirstInstall:
					case actionResumeFirstInstall:
						resumed++
					case actionInspectHeadForMark:
						inspected++
						again := newMemDisk(disk.data)
						if err := writeWholeImageFromStream(again, bytes.NewReader(img), verified, &dec); err != nil {
							t.Fatalf("write %d stopped with changed sectors %b missing: %v", index, missing, err)
						}
						assertDiskSliceEqual(t, "resumed install", again.data[:len(img)], img)
					case actionRefuse, actionReformat, actionRepairAndUpdate:
						t.Fatalf("write %d stopped with changed sectors %b missing: action = %v, msg = %q", index, missing, dec.action, dec.consoleMsg)
					}
				}
				copy(disk.data[write.offset:], write.data)
			}
			if resumed == 0 {
				t.Fatal("no stop was resumed, so this proves nothing about the mark")
			}
			if inspected == 0 {
				t.Fatal("no stop left a table that cannot be read, so this proves nothing about the sectors")
			}
			last := judgeDisk(disk, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
			if last.action != actionUpdate {
				t.Fatalf("finished install: action = %v, want actionUpdate", last.action)
			}
		})
	}
}

// VALIDATES: a whole primary header over the entries of nothing, beside the
// table of a lone boot partition of Ze, still needs an answer.
// PREVENTS: the wiped table of another system being taken for a stopped
// install of Ze.
func TestWholeHeaderWithoutTheBootEntryNeedsAnAnswer(t *testing.T) {
	raw := loneBootDisk()
	foreign := gptDiskOf(foreignPartitions()).Image()
	copy(raw[gptdisk.SectorBytes:2*gptdisk.SectorBytes], foreign[gptdisk.SectorBytes:2*gptdisk.SectorBytes])
	clear(raw[2*gptdisk.SectorBytes : tableHeadBytes])
	geom := gptdisk.Geometry{DiskBytes: uint64(len(raw)), SectorBytes: gptdisk.SectorBytes}
	disk := newMemDisk(raw)
	dec := judgeDisk(disk, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
	if dec.action != actionInspectHeadForMark {
		t.Fatalf("action = %v, want actionInspectHeadForMark; msg = %q", dec.action, dec.consoleMsg)
	}
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	err := writeWholeImageFromStream(disk, bytes.NewReader(img), func() error { return nil }, &dec)
	if err == nil {
		t.Fatal("the image was written without an answer")
	}
	if !strings.Contains(err.Error(), "read from the backup partition table") {
		t.Errorf("error = %q, want it to say where the boot partition was read", err)
	}
	if len(disk.writes) != 0 {
		t.Fatalf("expected 0 writes, got %d", len(disk.writes))
	}
}

// TestDownloadRetryDoesNotAskAgain cuts the first download of an accepted erase
// short, as a slow answer at the prompt does, and declines any later question.
//
// VALIDATES: the operator is asked once, and the retry writes the image.
// PREVENTS: a second question whose refusal says that nothing was written, over
// a disk that the first attempt already changed.
func TestDownloadRetryDoesNotAskAgain(t *testing.T) {
	img, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	disk := newMemDisk(withBadHeaders(stoppedBeforeMBR(img, img, &layout, gptdisk.MarkReformat)))
	stubDiskSeams(t, disk, newStubDiskPath(t))
	asked := 0
	promptReformat = func(string) (bool, bool) {
		asked++
		return asked == 1, true
	}
	geom := gptdisk.Geometry{DiskBytes: uint64(len(disk.data)), SectorBytes: gptdisk.SectorBytes}
	dec := judgeDisk(disk, "/dev/sda", geom, installarg.ModeAsk, sourceHTTP)
	if dec.action != actionInspectHeadForMark {
		t.Fatalf("action = %v, want actionInspectHeadForMark", dec.action)
	}
	verified := func() error { return nil }
	short := io.LimitReader(bytes.NewReader(img), int64(len(img)/2))
	if err := writeWholeImageFromStream(disk, short, verified, &dec); err == nil {
		t.Fatal("the short download passed for a whole image")
	}
	if err := writeWholeImageFromStream(disk, bytes.NewReader(img), verified, &dec); err != nil {
		t.Fatalf("the retry failed: %v", err)
	}
	if asked != 1 {
		t.Errorf("the operator was asked %d times, want once", asked)
	}
	assertDiskSliceEqual(t, "written image", disk.data, img)
}

// TestRecordsWithoutMBRSignature clears the 55 AA of a disk whose first record
// points at no ext filesystem, as a vendor's FAT diagnostics partition is.
//
// VALIDATES: the disk is refused under accept, with a fix that also serves a
// filesystem on the whole disk. A disk whose first bytes prove that sector 0 is
// no MBR follows ze.reformat.
// PREVENTS: an accepted install erasing a diagnostics partition of a switch
// that lost its MBR signature.
func TestRecordsWithoutMBRSignature(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start string
		want  installAction
	}{
		{name: "FAT diagnostics partition", want: actionRefuse},
		{name: "unknown first bytes", start: "\xfa\x31\xc0", want: actionRefuse},
		{name: "LUKS", start: "LUKS\xba\xbe", want: actionReformat},
		{name: "XFS", start: "XFSB", want: actionReformat},
		{name: "SquashFS", start: "hsqs", want: actionReformat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := gptfixture.MSDOSDisk(128, []gptfixture.MSDOSRecord{{Type: mbrTypeFATLBA, FirstLBA: 34, Sectors: 64}})
			clear(raw[510:512])
			copy(raw, tc.start)
			geom := gptdisk.Geometry{DiskBytes: uint64(len(raw)), SectorBytes: gptdisk.SectorBytes}
			dec := judgeDisk(newMemDisk(raw), "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
			if dec.action != tc.want {
				t.Fatalf("action = %v, want %v; msg = %q", dec.action, tc.want, dec.consoleMsg)
			}
			if tc.want != actionRefuse {
				return
			}
			if !strings.Contains(dec.consoleMsg, "record 1") {
				t.Errorf("msg = %q, want it to name record 1", dec.consoleMsg)
			}
			if !strings.Contains(dec.fixLine, "clear the first sector of the disk") {
				t.Errorf("fix = %q, want it to serve a disk with no partition", dec.fixLine)
			}
		})
	}
}
