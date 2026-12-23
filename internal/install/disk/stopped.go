// Design: docs/architecture/appliance/on-device-installer.md -- a stopped whole-image write, found by its mark when the primary table cannot be read
// Related: judge.go -- the whole-image writer, which calls this once it knows the image's table
// Related: content.go -- the answer a disk with other data needs

package disk

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"

	"github.com/ze-software/ze/internal/core/fetch"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	mbrTypeProtective = 0xee // the record that covers a GPT
	mbrTypeFATLBA     = 0x0c // the record the gokrazy packer gives the boot partition
	protectiveLBA     = 1
)

// refuseWrite logs the refusal ref and answers it as an error that ends the
// retries of the download.
func refuseWrite(ref *diskDecision) error {
	slog.Error(ref.consoleMsg, "fix", ref.fixLine)
	return fmt.Errorf("%s: %w", ref.consoleMsg, fetch.ErrNoRetry)
}

// resolveMark decides for a disk that a stopped whole-image write can have left
// without a primary table that can be read. Only the image says where a stopped
// write of it left its mark, so the judgment waits for the image. head is the
// first sectors of the image, image its table, and permFirst the first sector of
// its persistent partition.
//
// A nil answer allows the write, and the outcome is recorded in decision: a
// retry of the download then neither reads the mark nor asks again.
func (decision *diskDecision) resolveMark(disk io.ReaderAt, head []byte, image *gptdisk.Table, permFirst uint64) error {
	res := decision.judgeMark(disk, head, image, permFirst)
	if res.action == actionRefuse {
		return refuseWrite(&res)
	}
	decision.action = res.action
	decision.markKind = res.markKind
	slog.Info(res.consoleMsg)
	return nil
}

// judgeMark is the decision that resolveMark records.
func (decision *diskDecision) judgeMark(disk io.ReaderAt, head []byte, image *gptdisk.Table, permFirst uint64) diskDecision {
	diskPath, geom := decision.diskPath, decision.geometry
	source, mode := decision.source, decision.reformatMode
	withoutMark := func() diskDecision {
		if decision.otherData != "" {
			return resolveOtherData(diskPath, decision.otherData, mode, source, geom, &decision.judgment)
		}
		return unreadableGPTRefusal(diskPath, decision.judgment.PrimaryFault, decision.judgment.BackupFault, source, mode, geom)
	}

	firstMark, markLBA := gptdisk.BuildMark(gptdisk.MarkFirstInstall, image.DiskGUID, permFirst)
	reformatMark, _ := gptdisk.BuildMark(gptdisk.MarkReformat, image.DiskGUID, permFirst)
	if (markLBA+1)*gptdisk.SectorBytes > geom.DiskBytes {
		return withoutMark()
	}
	existing := make([]byte, gptdisk.SectorBytes)
	if _, err := disk.ReadAt(existing, int64(markLBA*gptdisk.SectorBytes)); err != nil { //nolint:gosec // bounded by DiskBytes above
		return sectorReadRefusal(diskPath, markLBA, err, source, mode, geom)
	}
	stoppedFirstInstall := bytes.Equal(existing, firstMark)
	if !stoppedFirstInstall {
		if !bytes.Equal(existing, reformatMark) {
			return withoutMark()
		}
	}

	// The mark outlives whatever was done to the disk since, so the rest of the
	// disk is judged too.
	scan, err := gptdisk.ScanGPTEntries(disk, geom.DiskBytes, geom.SectorBytes)
	if err != nil {
		return errToReadRefusal(diskPath, err, source, mode, geom)
	}
	other := scan
	other.MBRRecords = recordsNotOfZe(&scan, image)
	if ref, refused := checkMSDOSRecordsForONIE(disk, diskPath, geom, &other, source, mode); refused {
		return ref
	}
	if !stoppedFirstInstall {
		partPath := partitionPath(diskPath, gptdisk.PersistentPartition)
		return resolveUnusable(diskPath, partPath, source, mode, geom, &decision.judgment, true, "")
	}

	left := leftByFirstInstall(head, &decision.judgment, &other)
	left.disk = disk
	left.sectors[markLBA] = append(left.sectors[markLBA], firstMark)
	offset, hasData, err := firstDataByte(left, geom)
	if err != nil {
		return errToReadRefusal(diskPath, err, source, mode, geom)
	}
	if hasData {
		found := decision.describeBesideFirstInstall(image, &other, offset)
		return resolveOtherData(diskPath, found, mode, source, geom, &decision.judgment)
	}
	return diskDecision{
		action:     actionResumeFirstInstall,
		markKind:   gptdisk.MarkFirstInstall,
		consoleMsg: "the last install on " + diskPath + " did not finish: writing the whole image again",
	}
}

// stoppedInstall reads a disk with every sector that a stopped first install
// leaves as zeros, so that what firstDataByte finds in it is someone else's.
type stoppedInstall struct {
	disk io.ReaderAt
	// sectors is the contents such an install leaves in a sector, beside zeros.
	sectors map[uint64][][]byte
	// owned is the first and last sector of each range that is Ze's whatever it
	// holds.
	owned [][2]uint64
}

// leftByFirstInstall answers what a first install leaves when it stops
// before the first sector of the image, head, is written. By then it has written its mark,
// which the caller adds, and some of the sectors of the image's table, in any
// order. After that sector the primary table can be read, and judgeRunLayout
// decides.
//
// A first install starts without an answer only on a blank disk or over a lone
// boot partition of Ze. What the second one holds is known only from a backup
// table that passed its checks: that table, the primary it is a copy of, the
// boot partition, and the first sector while other, the records that are not of
// Ze, are all unused.
func leftByFirstInstall(head []byte, j *gptdisk.Judgment, other *gptdisk.ScanResult) *stoppedInstall {
	left := &stoppedInstall{sectors: make(map[uint64][][]byte)}
	left.addFrom(0, head)
	if j.Copy != gptdisk.TableCopyBackup {
		return left
	}
	if len(j.Table.Entries) != 1 {
		return left
	}
	boot := &j.Table.Entries[0]
	if !isZeBoot(boot) {
		return left
	}
	primary := gptdisk.PrimaryCopy(j.Table)
	left.addFrom(1, primary)
	last := j.Table.DiskSectors - 1
	tableSectors := uint64(len(primary)) / gptdisk.SectorBytes
	left.owned = append(left.owned, [2]uint64{boot.FirstLBA, boot.LastLBA}, [2]uint64{last - tableSectors + 1, last})
	if describeMBRPartitions(other.MBRRecords) == "" {
		left.owned = append(left.owned, [2]uint64{0, 0})
	}
	return left
}

// addFrom records data as contents of the sectors from first on.
func (left *stoppedInstall) addFrom(first uint64, data []byte) {
	for sector := range uint64(len(data)) / gptdisk.SectorBytes {
		content := data[sector*gptdisk.SectorBytes:][:gptdisk.SectorBytes]
		left.sectors[first+sector] = append(left.sectors[first+sector], content)
	}
}

// ReadAt reads whole sectors: off MUST be a multiple of the sector size.
func (left *stoppedInstall) ReadAt(p []byte, off int64) (int, error) {
	n, err := left.disk.ReadAt(p, off)
	for at := 0; at < n; at += gptdisk.SectorBytes {
		content := p[at:min(at+gptdisk.SectorBytes, n)]
		if left.holds(uint64(off+int64(at))/gptdisk.SectorBytes, content) { //nolint:gosec // an offset ReadAt accepted is not negative
			clear(content)
		}
	}
	return n, err
}

// holds reports whether a stopped first install can have left content in sector.
func (left *stoppedInstall) holds(sector uint64, content []byte) bool {
	for _, span := range left.owned {
		if sector < span[0] {
			continue
		}
		if sector <= span[1] {
			return true
		}
	}
	for _, own := range left.sectors[sector] {
		if bytes.Equal(content, own) {
			return true
		}
	}
	return false
}

// recordsNotOfZe answers the MBR records of scan with those a Ze image or a
// lone Ze boot partition brings set to unused: the protective record, and the
// packer's record of the boot partition.
func recordsNotOfZe(scan *gptdisk.ScanResult, image *gptdisk.Table) [4]gptdisk.MBRRecord {
	boots := make(map[uint64]bool)
	for _, entries := range [][]gptdisk.Entry{image.Entries, scan.Entries} {
		for i := range entries {
			if isZeBoot(&entries[i]) {
				boots[entries[i].FirstLBA] = true
			}
		}
	}
	records := scan.MBRRecords
	for i := range records {
		record := &records[i]
		own := false
		switch record.Type {
		case mbrTypeProtective:
			own = record.FirstLBA == protectiveLBA
		case mbrTypeFATLBA:
			own = boots[uint64(record.FirstLBA)]
		}
		if own {
			*record = gptdisk.MBRRecord{Number: record.Number}
		}
	}
	return records
}

// describeBesideFirstInstall completes "<disk> holds ..." for a disk with the
// mark of a stopped first install of image and data that no such install leaves,
// the first of it at byte offset. It names partitions when any are left to name.
// other is the scan of the disk with the MBR records that are not of Ze.
func (decision *diskDecision) describeBesideFirstInstall(image *gptdisk.Table, other *gptdisk.ScanResult, offset uint64) string {
	var tb textbuf.Buffer
	tb.Str("a first install of Ze that did not finish, and ")
	if records := describeMBRPartitions(other.MBRRecords); records != "" {
		return tb.Str(records).String()
	}
	// A judgment that names no layout holds no run, so every end is compared.
	beside := entriesNotIn(&gptdisk.Judgment{Table: *image}, entriesNotIn(&decision.judgment, other.Entries))
	if len(beside) > 0 {
		return tb.Str("a damaged partition table that names ").Str(describeGPTPartitions(beside)).String()
	}
	return tb.Str("data that an install of Ze does not leave (the first of it at byte ").Uint(offset).Byte(')').String()
}

// isZeBoot reports whether entry is a boot partition of Ze: its ID carries the
// gokrazy packer's prefix and partition number 1, for any appliance.
func isZeBoot(entry *gptdisk.Entry) bool {
	if entry.Type != gptdisk.TypeEFISystem {
		if entry.Type != gptdisk.TypeExtendedBootLoader {
			return false
		}
	}
	id := entry.GUID
	if id[15] != 1 {
		return false
	}
	// gptdisk recognizes the prefix only together with the persistent number.
	id[15] = gptdisk.PersistentPartition
	return gptdisk.IsGokrazyPersistentGUID(id)
}
