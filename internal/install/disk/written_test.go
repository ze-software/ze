// Design: docs/architecture/appliance/on-device-installer.md -- the steps after a whole image reach only the disk that was written

package disk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
)

// TestInstallStopsWhenAnotherDiskTakesTheName gives the name of the target disk
// to another disk after the image was written, over HTTP and from an ISO.
//
// VALIDATES: the install stops before the next step that would change the disk
// of that name, and says which name leads to another disk. With the same disk it
// runs both steps and finishes.
// PREVENTS: the growth or the seed mount changing a disk that took the name.
func TestInstallStopsWhenAnotherDiskTakesTheName(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	imgPath, shaPath := writeGzipImageAndSHA(t, t.TempDir(), img)
	host, port, _ := startRealImageHTTPServer(t, img)

	for _, tc := range []struct {
		name       string
		afterWrite uint64 // the disk of the name once the image is written
		afterTable uint64 // and once the kernel reread the table
		failed     error
		wantCode   int
		wantSteps  []string
		wantTold   string
	}{
		{name: "same disk", afterWrite: 1, afterTable: 1, wantSteps: []string{"table", "mount"}},
		{name: "replaced before the growth", afterWrite: 2, afterTable: 2, wantCode: 1, wantTold: "sda is not the disk this installer wrote"},
		{name: "replaced before the mount", afterWrite: 1, afterTable: 2, wantCode: 1, wantSteps: []string{"table"}, wantTold: "sda4 is not the disk this installer wrote"},
		{name: "cannot be checked", failed: errors.New("no such device"), wantCode: 1, wantTold: "sda could not be checked (no such device)"},
	} {
		for _, source := range []string{sourceHTTP, sourceISO} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				disk := newMemDisk(make([]byte, len(img)))
				diskPath := newStubDiskPath(t)
				stubDiskSeams(t, disk, diskPath)
				writeISOWholeImage = func(_, _, target string, decision *diskDecision) error {
					return defaultWriteISOWholeImage(imgPath, shaPath, target, decision)
				}
				named := tc.afterWrite
				deviceSequence = func(string) (uint64, error) { return named, tc.failed }
				var steps []string
				growPermTable = func(string) error { steps = append(steps, "table"); return nil }
				blkRereadPart = func(string) error { named = tc.afterTable; return nil }
				mountFS = func(_, target, _ string, _ bool) error {
					if filepath.Base(target) == "perm" {
						steps = append(steps, "mount")
					}
					return nil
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
				if !slices.Equal(steps, tc.wantSteps) {
					t.Errorf("steps = %v, want %v", steps, tc.wantSteps)
				}
				if tc.wantTold == "" {
					return
				}
				told := false
				for _, rec := range capture.snapshot() {
					if strings.Contains(rec.msg, tc.wantTold) {
						told = rec.attrs["fix"] == writtenDiskLostFix(source, diskPath)
					}
				}
				if !told {
					t.Errorf("no message says %q with its fix, got %+v", tc.wantTold, capture.snapshot())
				}
			})
		}
	}
}

// VALIDATES: a seed that cannot be written ends the install with the fix that
// leads to an installed system with a login.
// PREVENTS: advice to install again over the finished image, which keeps the
// system without a login.
func TestFailedSeedNamesTheFixThatWritesIt(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	host, port, _ := startRealImageHTTPServer(t, img)
	diskPath := newStubDiskPath(t)
	stubDiskSeams(t, newMemDisk(make([]byte, len(img))), diskPath)
	mountFS = func(_, _, _ string, _ bool) error { return errors.New("input/output error") }
	capture := captureDefaultSlog(t)
	if code := runHTTP(installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0"}); code != 1 {
		t.Fatalf("runHTTP = %d, want 1", code)
	}
	fix := ""
	for _, rec := range capture.snapshot() {
		if rec.msg == "database injection failed" {
			fix = rec.attrs["fix"]
		}
	}
	if fix != unfinishedInstallFix(diskPath) {
		t.Fatalf("fix = %q, want the one of an unfinished network install", fix)
	}
}

// VALIDATES: the fix of an unfinished install names the answers of its own
// route, and what following it costs. Once another disk can have the name, it
// also says which disk to leave alone and how to find the written one.
// PREVENTS: advice to clear a disk by a name that leads to another system.
func TestUnfinishedInstallFixNamesItsRoute(t *testing.T) {
	network := []string{"first and last 34 sectors", "set service image-server reformat accept", "--reformat accept", "ze.reformat=accept", "written whole", "everything on it is lost"}
	lost := []string{"had the name /dev/sda when the install started", "Do not clear the disk that has this name now", "model, serial number or size", "ze.target"}
	for _, tc := range []struct {
		name   string
		fix    string
		want   []string
		absent []string
	}{
		{name: "network", fix: unfinishedInstallFix("/dev/sda"), want: network, absent: []string{"appliance iso"}},
		{name: "network, disk lost", fix: writtenDiskLostFix(sourceHTTP, "/dev/sda"), want: append(network, lost...), absent: []string{"appliance iso", "the image is on /dev/sda"}},
		{
			name:   "ISO, disk lost",
			fix:    writtenDiskLostFix(sourceISO, "/dev/sda"),
			want:   append([]string{"start the installer again", "in place", "request system storage grow"}, lost...),
			absent: []string{"image-server", "is lost", "34 sectors"},
		},
	} {
		for _, want := range tc.want {
			if !strings.Contains(tc.fix, want) {
				t.Errorf("%s: fix = %q, want it to contain %q", tc.name, tc.fix, want)
			}
		}
		for _, absent := range tc.absent {
			if strings.Contains(tc.fix, absent) {
				t.Errorf("%s: fix = %q, want it without %q", tc.name, tc.fix, absent)
			}
		}
	}
}

// TestUnfinishedNetworkInstallIsWrittenWholeAfterTheFix follows the fix on a
// disk whose image was written and grown.
//
// VALIDATES: with both ends cleared, an accepted erase writes the disk whole,
// and only then does the install write the seed.
// PREVENTS: a fix that leads to the in-place update, which writes no seed.
func TestUnfinishedNetworkInstallIsWrittenWholeAfterTheFix(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	geom := gptdisk.Geometry{DiskBytes: otherDataSectors * gptdisk.SectorBytes, SectorBytes: gptdisk.SectorBytes}
	grown := newMemDisk(make([]byte, geom.DiskBytes))
	copy(grown.data, img)
	if _, err := gptdisk.Grow(grown, geom, gptdisk.PersistentPartition); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name            string
		clearFromSector uint64
		clearFirst      bool
		clearLast       bool
		want            installAction
	}{
		{name: "nothing cleared", want: actionUpdate},
		{name: "primary table cleared", clearFirst: true, clearFromSector: 1, want: actionRepairAndUpdate},
		{name: "first end cleared", clearFirst: true, want: actionInspectHeadForMark},
		{name: "both ends cleared", clearFirst: true, clearLast: true, want: actionReformat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := newMemDisk(grown.data)
			if tc.clearFirst {
				clear(disk.data[tc.clearFromSector*gptdisk.SectorBytes : tableHeadBytes])
			}
			if tc.clearLast {
				clear(disk.data[len(disk.data)-tableHeadBytes:])
			}
			dec := judgeDisk(disk, "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
			if dec.action != tc.want {
				t.Fatalf("action = %v, want %v; msg = %q", dec.action, tc.want, dec.consoleMsg)
			}
			if dec.action == actionInspectHeadForMark {
				altLBA := binary.LittleEndian.Uint64(img[gptdisk.SectorBytes+32 : gptdisk.SectorBytes+40])
				imgTable, err := gptdisk.Parse(bytes.NewReader(img), (altLBA+1)*gptdisk.SectorBytes)
				if err != nil {
					t.Fatal(err)
				}
				permEntry, ok := imgTable.Partition(gptdisk.PersistentPartition)
				if !ok {
					t.Fatalf("image GPT has no persistent partition %d", gptdisk.PersistentPartition)
				}
				res := dec.judgeMark(disk, img[:imageHeadBytes], &imgTable, permEntry.FirstLBA)
				if res.action != actionRefuse {
					t.Fatalf("judgeMark action = %v, want actionRefuse; msg = %q", res.action, res.consoleMsg)
				}
			}
		})
	}
}

// TestJudgmentDescribesTheOpenDisk makes every question by name fail, then
// changes the answer to the open disk's number after the judgment.
//
// VALIDATES: size and sector size come from the open disk, and the number that
// the later steps compare is the one read at the judgment.
// PREVENTS: a disk that took the name giving its size, or its number, to the
// judgment of another.
func TestJudgmentDescribesTheOpenDisk(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	diskPath := newStubDiskPath(t)
	stubDiskSeams(t, newMemDisk(make([]byte, len(img))), diskPath)
	blkSizeBytes = func(string) (uint64, error) { return 0, errors.New("asked by name") }
	blkSectorBytes = func(string) (uint32, error) { return 0, errors.New("asked by name") }
	openDiskSequence = func(gptdisk.Disk) (uint64, error) { return 7, nil }

	decision := defaultJudgeTargetDisk(diskPath, installarg.ModeRefuse, sourceHTTP)
	if decision.action != actionFirstInstall {
		t.Fatalf("action = %v, want actionFirstInstall; msg = %q", decision.action, decision.consoleMsg)
	}
	openDiskSequence = func(gptdisk.Disk) (uint64, error) { return 9, nil }
	if err := decision.writeWholeImageAndRelease(func(gptdisk.Disk) error { return nil }); err != nil {
		t.Fatal(err)
	}
	deviceSequence = func(string) (uint64, error) { return 7, nil }
	if err := decision.confirmWritten(diskPath); err != nil {
		t.Errorf("the judged disk is not recognized: %v", err)
	}
	deviceSequence = func(string) (uint64, error) { return 9, nil }
	if err := decision.confirmWritten(diskPath); err == nil {
		t.Error("a disk with another number passes for the judged one")
	}
}

// VALIDATES: a disk whose sequence number cannot be read gets no write.
// PREVENTS: an image on a disk that the later steps cannot recognize.
func TestWholeImageNeedsAnIdentifiedDisk(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	host, port, _ := startRealImageHTTPServer(t, img)
	disk := newMemDisk(make([]byte, len(img)))
	stubDiskSeams(t, disk, newStubDiskPath(t))
	openDiskSequence = func(gptdisk.Disk) (uint64, error) { return 0, errors.New("inappropriate ioctl") }
	if code := runHTTP(installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0"}); code != 1 {
		t.Fatalf("runHTTP = %d, want 1", code)
	}
	if len(disk.writes) != 0 {
		t.Fatalf("expected 0 writes, got %d", len(disk.writes))
	}
}
