// Design: docs/architecture/appliance/on-device-installer.md -- pre-write disk judgment, ONIE refusal, and whole-image / in-place update writers
// Related: content.go -- what a disk with no Ze install holds, and the answer it needs
// Related: stopped.go -- the mark of a stopped write, read when the primary table cannot be

package disk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/bootcode"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/fetch"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// imageHeadSectors covers the MBR (sector 0), primary GPT header (sector 1),
	// and maximum 128-entry primary entry array (sectors 2..33).
	imageHeadSectors = 34
	imageHeadBytes   = imageHeadSectors * gptdisk.SectorBytes
	streamBufBytes   = 64 * 1024

	fixTargetCheckDisk = "check or replace the disk, or name another disk with ze.target"
	fixONIEInstaller   = "install Ze on another machine, or name another disk with ze.target; Ze has no installer for a disk that holds ONIE yet"
	fixNon512Disk      = "install on a disk with 512-byte sectors: name it with ze.target, or use another machine"
	fixUnreadableMSDOS = "name another disk with ze.target; or remove that partition from another system first, or clear the first sector of the disk when a filesystem on the whole disk leaves no partition to remove. On a switch that came with ONIE do neither, because the partition can be its diagnostics: Ze has no installer for it yet"
)

type installAction uint8

const (
	actionRefuse installAction = iota
	actionFirstInstall
	actionResumeFirstInstall
	actionReformat
	actionUpdate
	actionRepairAndUpdate
	actionInspectHeadForMark
)

type diskDecision struct {
	action       installAction
	judgment     gptdisk.Judgment
	markKind     gptdisk.MarkKind
	consoleMsg   string
	fixLine      string
	reformatMode installarg.Mode
	source       string
	diskPath     string
	geometry     gptdisk.Geometry

	// otherData completes "<disk> holds ..." for actionInspectHeadForMark, when
	// the disk is someone else's unless it carries the image's mark. Empty means
	// that nothing says what the disk holds, and then no answer can erase it.
	otherData string

	// disk is the open disk the judgment read, and every write of the image
	// goes through it. The kernel binds an open disk to the device, not to its
	// name, so a disk that takes diskPath after the judgment is never written.
	// Both fields are nil on a refusal.
	disk      gptdisk.Disk
	closeDisk func() error

	// sequence is the kernel's number of the judged disk, read before the
	// judgment reads the disk, and confirmWritten compares it. sequenceErr says
	// why it could not be read, and then no whole image is written.
	sequence    uint64
	sequenceErr error
}

// release closes the judged disk. A second call does nothing.
func (decision *diskDecision) release() error {
	if decision.closeDisk == nil {
		return nil
	}
	closeDisk := decision.closeDisk
	decision.disk, decision.closeDisk = nil, nil
	if err := closeDisk(); err != nil {
		return fmt.Errorf("close %s: %w", decision.diskPath, err)
	}
	return nil
}

// writeAndRelease runs write over the judged disk, then closes it. A close
// that fails is a write that failed.
func (decision *diskDecision) writeAndRelease(write func(disk gptdisk.Disk) error) error {
	if decision.disk == nil {
		return fmt.Errorf("%s is not open from its judgment, so nothing was written to it: %w", decision.diskPath, fetch.ErrNoRetry)
	}
	return errors.Join(write(decision.disk), decision.release())
}

func reformatFixLine(source string) string {
	if source == sourceISO {
		// The host build has the appliance commands. The spelling is the one of
		// kernelbuilder.HostDriver, which this static binary does not import.
		return "./bin/ze-host appliance iso --reformat accept <name>"
	}
	return "set service image-server reformat accept"
}

func defaultOpenTargetDisk(diskPath string) (gptdisk.Disk, func() error, error) {
	// #nosec G304 -- diskPath is validated by target-disk selection before opening.
	f, err := os.OpenFile(filepath.Clean(diskPath), os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err // it names the call and the path already
	}
	return f, f.Close, nil
}

// defaultJudgeTargetDisk opens the disk, judges it, and hands the open disk
// over in the decision. The caller MUST end a decision that is not a refusal
// with writeAndRelease or release.
func defaultJudgeTargetDisk(diskPath string, mode installarg.Mode, source string) diskDecision {
	disk, closeDisk, err := openTargetDisk(diskPath)
	if err != nil {
		return diskDecision{
			action:     actionRefuse,
			consoleMsg: diskPath + " could not be opened (" + err.Error() + "), so this installer cannot tell what the disk holds. Nothing was written to " + diskPath + ".",
			fixLine:    fixTargetCheckDisk,
			diskPath:   diskPath,
			source:     source,
		}
	}
	decision := judgeOpenDisk(disk, diskPath, mode, source)
	decision.disk, decision.closeDisk = disk, closeDisk
	if decision.action == actionRefuse {
		if err := decision.release(); err != nil {
			slog.Warn("close target disk after judgment failed", "disk", diskPath, "error", err)
		}
	}
	return decision
}

// repairJudgedDisk writes the primary table again from the backup, then judges
// the disk again, both through the open disk of the first judgment. The answer
// holds that disk, and the caller MUST end it as defaultJudgeTargetDisk says.
func repairJudgedDisk(decision *diskDecision) (diskDecision, error) {
	if decision.disk == nil {
		return diskDecision{}, fmt.Errorf("%s is not open from its judgment, so nothing was written to it", decision.diskPath)
	}
	if err := gptdisk.RewritePrimaryFromBackup(decision.disk, decision.geometry); err != nil {
		return diskDecision{}, errors.Join(err, decision.release())
	}
	again := judgeDisk(decision.disk, decision.diskPath, decision.geometry, decision.reformatMode, decision.source)
	again.disk, again.closeDisk = decision.disk, decision.closeDisk
	again.sequence, again.sequenceErr = decision.sequence, decision.sequenceErr
	return again, nil
}

// judgeOpenDisk reads the number, the size and the sector size of the disk from
// its open descriptor: diskPath can lead to another disk by now, and only
// names the disk in messages.
func judgeOpenDisk(disk gptdisk.Disk, diskPath string, mode installarg.Mode, source string) diskDecision {
	sequence, sequenceErr := openDiskSequence(disk)
	diskBytes, err := openDiskSizeBytes(disk)
	if err != nil {
		return diskDecision{
			action:     actionRefuse,
			consoleMsg: diskPath + " size could not be read (" + err.Error() + "), so this installer cannot tell what the disk holds. Nothing was written to " + diskPath + ".",
			fixLine:    fixTargetCheckDisk,
			diskPath:   diskPath,
			source:     source,
		}
	}
	sectorBytes, err := openDiskSectorBytes(disk)
	if err != nil {
		return diskDecision{
			action:     actionRefuse,
			consoleMsg: diskPath + " logical sector size could not be read (" + err.Error() + "), so this installer cannot tell what the disk holds. Nothing was written to " + diskPath + ".",
			fixLine:    fixTargetCheckDisk,
			diskPath:   diskPath,
			source:     source,
		}
	}
	decision := judgeDisk(disk, diskPath, gptdisk.Geometry{DiskBytes: diskBytes, SectorBytes: sectorBytes}, mode, source)
	decision.sequence, decision.sequenceErr = sequence, sequenceErr
	return decision
}

// The four writers below hold the judged disk open across every retry of the
// download.

func defaultWriteHTTPWholeImage(url, _, expectedSHA string, decision *diskDecision) error {
	return decision.writeWholeImageAndRelease(func(disk gptdisk.Disk) error {
		return fetch.Stream(url, expectedSHA, func(r io.Reader, verifySHA func() error) error {
			return writeWholeImageFromStream(disk, r, verifySHA, decision)
		})
	})
}

func defaultUpdateHTTPInPlace(url, expectedSHA string, decision *diskDecision) error {
	return decision.writeAndRelease(func(disk gptdisk.Disk) error {
		return fetch.Stream(url, expectedSHA, func(r io.Reader, verifySHA func() error) error {
			return updateFromStream(disk, decision.diskPath, r, verifySHA, &decision.judgment)
		})
	})
}

func defaultUpdateISOInPlace(imagePath, checksumPath string, decision *diskDecision) error {
	return decision.writeAndRelease(func(disk gptdisk.Disk) error {
		return streamLocalImage(imagePath, checksumPath, func(r io.Reader, verifySHA func() error) error {
			return updateFromStream(disk, decision.diskPath, r, verifySHA, &decision.judgment)
		})
	})
}

func defaultWriteISOWholeImage(imagePath, checksumPath, _ string, decision *diskDecision) error {
	return decision.writeWholeImageAndRelease(func(disk gptdisk.Disk) error {
		return streamLocalImage(imagePath, checksumPath, func(r io.Reader, verifySHA func() error) error {
			return writeWholeImageFromStream(disk, r, verifySHA, decision)
		})
	})
}

func sectorReadRefusal(diskPath string, sector uint64, cause error, source string, mode installarg.Mode, geom gptdisk.Geometry) diskDecision {
	var tb textbuf.Buffer
	msg := tb.Str(diskPath).Str(" returned a read error at sector ").Uint(sector).
		Str(" (").Str(cause.Error()).Str("), so this installer cannot tell what the disk holds. Nothing was written to ").
		Str(diskPath).Byte('.').String()
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   msg,
		fixLine:      fixTargetCheckDisk,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

func errToReadRefusal(diskPath string, err error, source string, mode installarg.Mode, geom gptdisk.Geometry) diskDecision {
	if sre, ok := errors.AsType[*gptdisk.SectorReadError](err); ok {
		return sectorReadRefusal(diskPath, sre.Sector, sre.Cause, source, mode, geom)
	}
	var tb textbuf.Buffer
	msg := tb.Str(diskPath).Str(" returned a read error (").Str(err.Error()).
		Str("), so this installer cannot tell what the disk holds. Nothing was written to ").
		Str(diskPath).Byte('.').String()
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   msg,
		fixLine:      fixTargetCheckDisk,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

// ONIE-NOS-INTERFACE-x-2: "An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements."
// ONIE-NOS-INTERFACE-x-4: "ONIE **owns** everything in “/dev/sda2“. As long as the NOS installer leaves “/dev/sda2“ intact, we are good."
func oniePartitionRefusal(diskPath, name, slotKind string, num int, source string, mode installarg.Mode, geom gptdisk.Geometry) diskDecision {
	var tb textbuf.Buffer
	msg := tb.Str(diskPath).Str(" holds ONIE's partitions (").Str(name).Str(", ").
		Str(slotKind).Byte(' ').Int(int64(num)).
		Str("): writing the whole image would remove ONIE, so nothing was written to ").
		Str(diskPath).Byte('.').String()
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   msg,
		fixLine:      fixONIEInstaller,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

func findONIEInEntries(entries []gptdisk.Entry) (name string, entryNum int, found bool) {
	for i := range entries {
		if label, isONIE := onieLabel(&entries[i]); isONIE {
			return label, entries[i].Number, true
		}
	}
	return "", 0, false
}

// onieLabel answers the name of a partition of ONIE's: ONIE-BOOT itself, or a
// vendor's diagnostics partition.
func onieLabel(entry *gptdisk.Entry) (label string, isONIE bool) {
	label = entry.NameString()
	if entry.Type == gptdisk.TypeONIEBoot {
		if label == "" {
			label = "ONIE-BOOT"
		}
		return label, true
	}
	return label, strings.HasSuffix(label, "-DIAG")
}

// checkRepairKeepsONIE refuses to write the primary table again from backup
// unless each partition of ONIE's that either copy names stands in the other
// too, the same in every byte of its entry. A stale backup could bring back an
// old entry, old flags or an old name of a partition that changed since.
//
// ONIE-NOS-INTERFACE-x-2: "An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements."
func checkRepairKeepsONIE(diskPath string, geom gptdisk.Geometry, backup *gptdisk.Table, primary *damagedPrimary, source string, mode installarg.Mode) (diskDecision, bool) {
	for i := range backup.Entries {
		entry := &backup.Entries[i]
		label, isONIE := onieLabel(entry)
		if !isONIE {
			continue
		}
		// An Entry holds every byte of the entry on the disk, and its number.
		if slices.Contains(primary.array, *entry) {
			continue
		}
		reason := " but the damaged first copy no longer lists it"
		if primary.unreadable != nil {
			reason = " but the damaged first copy cannot be read whole and does not show it"
		}
		if slices.ContainsFunc(primary.array, func(other gptdisk.Entry) bool {
			return other.Number == entry.Number || other.GUID == entry.GUID
		}) {
			reason = " and the two copies of the table disagree on it"
		}
		ref := oniePartitionRefusal(diskPath, label, "entry", entry.Number, source, mode, geom)
		var tb textbuf.Buffer
		ref.consoleMsg = tb.Str("the backup partition table of ").Str(diskPath).Str(" lists ONIE's partition ").Quoted(label).
			Str(" (entry ").Int(int64(entry.Number)).Str("),").Str(reason).
			Str(": repairing the table could remove or change that partition, so nothing was written to ").
			Str(diskPath).Byte('.').String()
		return ref, true
	}
	for i := range primary.array {
		entry := &primary.array[i]
		label, isONIE := onieLabel(entry)
		if !isONIE {
			continue
		}
		if slices.Contains(backup.Entries, *entry) {
			continue
		}
		ref := oniePartitionRefusal(diskPath, label, "entry", entry.Number, source, mode, geom)
		var tb textbuf.Buffer
		ref.consoleMsg = tb.Str("the damaged first partition table of ").Str(diskPath).Str(" lists ONIE's partition ").Quoted(label).
			Str(" (entry ").Int(int64(entry.Number)).
			Str("), but the backup table does not list it the same way: repairing the table could remove or change that partition, so nothing was written to ").
			Str(diskPath).Byte('.').String()
		return ref, true
	}
	return diskDecision{}, false
}

func checkONIEBeforeWholeImage(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, tableEntries []gptdisk.Entry, source string, mode installarg.Mode) (diskDecision, bool) {
	if name, num, found := findONIEInEntries(tableEntries); found {
		return oniePartitionRefusal(diskPath, name, "entry", num, source, mode, geom), true
	}
	scan, err := gptdisk.ScanGPTEntries(disk, geom.DiskBytes, geom.SectorBytes)
	if err != nil {
		return errToReadRefusal(diskPath, err, source, mode, geom), true
	}
	if name, num, found := findONIEInEntries(scan.Entries); found {
		return oniePartitionRefusal(diskPath, name, "entry", num, source, mode, geom), true
	}
	return diskDecision{}, false
}

// wholeDiskSignatures are the first bytes of the formats that prove sector 0 is
// no MBR: each is written on a whole disk, starts at byte 0, where an MBR has
// its boot code, and can hold any bytes in the place of the MBR records.
var wholeDiskSignatures = [][]byte{
	[]byte("LUKS\xba\xbe"), // LUKS 1 and 2
	[]byte("XFSB"),         // XFS
	[]byte("hsqs"),         // SquashFS
}

// isWholeDiskFormat reports whether sector 0 of the disk starts with one of
// wholeDiskSignatures.
func isWholeDiskFormat(disk io.ReaderAt, geom gptdisk.Geometry) (bool, error) {
	first := make([]byte, geom.SectorBytes)
	if _, err := disk.ReadAt(first, 0); err != nil {
		return false, &gptdisk.SectorReadError{Sector: 0, Cause: err}
	}
	return slices.ContainsFunc(wholeDiskSignatures, func(signature []byte) bool {
		return bytes.HasPrefix(first, signature)
	}), nil
}

// checkMSDOSRecordsForONIE refuses a disk whose MBR records name a partition of
// ONIE's, or one whose filesystem cannot be read. A missing 55 AA signature is
// not enough to pass the records over, because a switch can have lost it. They
// are passed over only when sector 0 is proved to be something else.
func checkMSDOSRecordsForONIE(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, scan *gptdisk.ScanResult, source string, mode installarg.Mode) (diskDecision, bool) {
	if !scan.HasMBRSig {
		noMBR, err := isWholeDiskFormat(disk, geom)
		if err != nil {
			return errToReadRefusal(diskPath, err, source, mode, geom), true
		}
		if noMBR {
			return diskDecision{}, false
		}
	}
	for _, rec := range scan.MBRRecords {
		if rec.Type == 0 {
			continue
		}
		sb, err := readMSDOSSuperblock(disk, rec.FirstLBA, geom)
		if err != nil {
			if errors.Is(err, ext4fs.ErrNotExt4) {
				return nonExtMSDOSRefusal(diskPath, rec.Number, source, mode, geom), true
			}
			if errors.Is(err, ext4fs.ErrInvalidChecksum) {
				return nonExtMSDOSRefusal(diskPath, rec.Number, source, mode, geom), true
			}
			failSector := uint64(rec.FirstLBA) + 1024/uint64(geom.SectorBytes)
			return sectorReadRefusal(diskPath, failSector, err, source, mode, geom), true
		}
		if sb.VolumeName == "ONIE-BOOT" {
			return oniePartitionRefusal(diskPath, "ONIE-BOOT", "record", rec.Number, source, mode, geom), true
		}
		if strings.HasSuffix(sb.VolumeName, "-DIAG") {
			return oniePartitionRefusal(diskPath, sb.VolumeName, "record", rec.Number, source, mode, geom), true
		}
	}
	return diskDecision{}, false
}

// readMSDOSSuperblock reads the superblock of the partition that starts at
// firstLBA. A partition the disk ends before is ext4fs.ErrNotExt4.
func readMSDOSSuperblock(disk io.ReaderAt, firstLBA uint32, geom gptdisk.Geometry) (ext4fs.Superblock, error) {
	start := uint64(firstLBA) * uint64(geom.SectorBytes)
	if start > geom.DiskBytes {
		return ext4fs.Superblock{}, fmt.Errorf("the partition starts past the end of the disk: %w", ext4fs.ErrNotExt4)
	}
	if geom.DiskBytes-start < 2048 {
		return ext4fs.Superblock{}, fmt.Errorf("the disk ends inside the superblock: %w", ext4fs.ErrNotExt4)
	}
	if start > math.MaxInt64 {
		return ext4fs.Superblock{}, fmt.Errorf("the partition starts past the largest offset: %w", ext4fs.ErrNotExt4)
	}
	return ext4fs.ReadSuperblock(io.NewSectionReader(disk, int64(start), 2048))
}

func nonExtMSDOSRefusal(diskPath string, recordNum int, source string, mode installarg.Mode, geom gptdisk.Geometry) diskDecision {
	var tb textbuf.Buffer
	msg := tb.Str(diskPath).Str(" holds a partition (record ").Int(int64(recordNum)).
		Str(") whose filesystem this installer cannot read, so it cannot tell whether it is a vendor's diagnostics partition. Nothing was written to ").
		Str(diskPath).Byte('.').String()
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   msg,
		fixLine:      fixUnreadableMSDOS,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

func unreadableGPTRefusal(diskPath string, primaryFault, backupFault error, source string, mode installarg.Mode, geom gptdisk.Geometry) diskDecision {
	var tb textbuf.Buffer
	tb.Str(diskPath).Str(" has a partition table this installer cannot read (primary: ")
	if primaryFault != nil {
		tb.Str(primaryFault.Error())
	} else {
		tb.Str("unreadable")
	}
	tb.Str("; backup: ")
	if backupFault != nil {
		tb.Str(backupFault.Error())
	} else {
		tb.Str("unreadable")
	}
	tb.Str("), so it cannot tell what the disk holds. Nothing was written to ").Str(diskPath).Byte('.')
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   tb.String(),
		fixLine:      clearTableFix(diskPath),
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

// clearTableFix is the fix of a disk whose partition table cannot be read, so
// that no answer to ze.reformat can stand for what it names.
func clearTableFix(diskPath string) string {
	var tb textbuf.Buffer
	return tb.Str("if nothing on ").Str(diskPath).
		Str(" is needed, clear its first and last 34 sectors from another system and start the installer again; to keep what it holds, repair its partition table, or name another disk with ze.target. On a switch that came with ONIE do not clear the disk, because that removes ONIE: Ze has no installer for it yet").String()
}

// unreadableEntriesRefusal refuses a disk whose backup table holds lead while
// sector, in the entries of the damaged primary table, cannot be read.
//
// ONIE-NOS-INTERFACE-x-2: "An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements."
func unreadableEntriesRefusal(diskPath, lead string, sector uint64, source string, mode installarg.Mode, geom gptdisk.Geometry) diskDecision {
	var tb textbuf.Buffer
	msg := tb.Str(diskPath).Str(" holds ").Str(lead).Str(", but in the damaged first copy of that table sector ").Uint(sector).
		Str(" could not be read, and it can name another system or a partition of ONIE's. Nothing was written to ").
		Str(diskPath).Byte('.').String()
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   msg,
		fixLine:      clearTableFix(diskPath),
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

// sectorSizeRefusal refuses a disk whose sectors are not 512 bytes, a blank one
// too. The image's table counts in 512-byte sectors, so neither firmware nor
// kernel would find a partition on the installed disk.
func sectorSizeRefusal(diskPath string, source string, mode installarg.Mode, geom gptdisk.Geometry) diskDecision {
	var tb textbuf.Buffer
	msg := tb.Str(diskPath).Str(" has ").Uint(uint64(geom.SectorBytes)).
		Str("-byte sectors, and the partition table of a Ze image is laid out for 512-byte sectors, so the installed disk could not start. Nothing was written to ").
		Str(diskPath).Byte('.').String()
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   msg,
		fixLine:      fixNon512Disk,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

func persistentUnusableReason(p gptdisk.PersistentJudgment) string {
	switch p.Kind {
	case gptdisk.PersistentNoChecksum:
		return "its superblock has no metadata checksum"
	case gptdisk.PersistentZeros:
		return "it holds only zeros"
	case gptdisk.PersistentForeignMark:
		return "it holds another disk's in-progress mark"
	case gptdisk.PersistentOtherContent:
		return "it holds unrecognized content"
	case gptdisk.PersistentUnreadable:
		if p.Cause != nil {
			return "its superblock could not be read (" + p.Cause.Error() + ")"
		}
		return "its superblock could not be read"
	case gptdisk.PersistentInterruptedReformat:
		// The mark names a partition here. Beside another system it can come
		// from a reformat of Ze's partitions alone.
		return "the last accepted reformat did not finish"
	case gptdisk.PersistentFirstInstallMark:
		return "an install that did not finish"
	case gptdisk.PersistentUnspecified, gptdisk.PersistentUsable:
		return p.Kind.String()
	default:
		return p.Kind.String()
	}
}

func resolveUnusable(
	diskPath, partPath, source string,
	mode installarg.Mode,
	geom gptdisk.Geometry,
	j *gptdisk.Judgment,
	interruptedReformat bool,
	reason string,
) diskDecision {
	// The mark says an accepted whole-disk erase stopped. What the disk held
	// before it, a Ze install or another system, is no longer known.
	var tb textbuf.Buffer
	var problem, question, outcome string
	if interruptedReformat {
		problem = tb.Str("the last accepted erase of ").Str(diskPath).Str(" did not finish").String()
		question = tb.Reset().Str("Erase ").Str(diskPath).Str(" again and write the whole image?").String()
		outcome = tb.Reset().Str("erasing ").Str(diskPath).Str(" again").String()
	} else {
		problem = tb.Str("the persistent partition ").Str(partPath).Str(" cannot be used: ").Str(reason).String()
		question = tb.Reset().Str("Reformat ").Str(partPath).Str(" and lose its contents?").String()
		outcome = "reformatting it, and its contents are lost"
	}
	decision := diskDecision{
		judgment:     *j,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
	accept := func(answer string) diskDecision {
		decision.action = actionReformat
		decision.markKind = gptdisk.MarkReformat
		decision.consoleMsg = tb.Reset().Str(problem).Str(". ").Str(answer).Str(": ").Str(outcome).String()
		return decision
	}
	switch mode {
	case installarg.ModeAccept:
		return accept("ze.reformat=accept was given")
	case installarg.ModeAsk:
		accepted, interactive := promptReformat(tb.Reset().Str(problem).Str(". ").Str(question).Str(" [y/N]:").String())
		if accepted {
			return accept("Operator accepted reformat")
		}
		if !interactive {
			slog.Info("non-interactive console: refusing reformat under ze.reformat=ask", "disk", diskPath, "partition", partPath)
		}
	case installarg.ModeRefuse, installarg.ModeUnspecified:
		// Refused below, as any answer that accepts nothing is.
	}
	decision.action = actionRefuse
	decision.consoleMsg = tb.Reset().Str(problem).Str(". Nothing was written to ").Str(diskPath).Byte('.').String()
	decision.fixLine = acceptFixLine(source, diskPath)
	return decision
}

func judgeDisk(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, mode installarg.Mode, source string) diskDecision {
	if geom.SectorBytes != gptdisk.SectorBytes {
		return sectorSizeRefusal(diskPath, source, mode, geom)
	}

	j, err := gptdisk.Judge(disk, geom)
	if err != nil {
		return errToReadRefusal(diskPath, err, source, mode, geom)
	}

	if j.Copy == gptdisk.TableCopyNone {
		scan, scanErr := gptdisk.ScanGPTEntries(disk, geom.DiskBytes, geom.SectorBytes)
		if scanErr != nil {
			return errToReadRefusal(diskPath, scanErr, source, mode, geom)
		}
		if !scan.AnnouncesGPT {
			if ref, refused := checkMSDOSRecordsForONIE(disk, diskPath, geom, &scan, source, mode); refused {
				return ref
			}
			return judgeDiskWithoutGPT(disk, diskPath, geom, mode, source, &j, &scan)
		}
		if name, num, found := findONIEInEntries(scan.Entries); found {
			return oniePartitionRefusal(diskPath, name, "entry", num, source, mode, geom)
		}
		return diskDecision{
			action:       actionInspectHeadForMark,
			judgment:     j,
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	}

	switch j.Layout {
	case gptdisk.LayoutRun:
		return judgeRunLayout(disk, diskPath, geom, mode, source, &j)
	case gptdisk.LayoutNoZe:
		if ref, refused := checkONIEBeforeWholeImage(disk, diskPath, geom, j.Table.Entries, source, mode); refused {
			return ref
		}
		return resolveOtherData(diskPath, describeGPTPartitions(j.Table.Entries), mode, source, geom, &j)
	case gptdisk.LayoutLoneBoot:
		if ref, refused := checkONIEBeforeWholeImage(disk, diskPath, geom, j.Table.Entries, source, mode); refused {
			return ref
		}
		// Placement calls a boot partition lone when no other Ze partition is
		// there. Another system's partitions may stand before it.
		if len(j.Table.Entries) > 1 {
			return resolveOtherData(diskPath, describeGPTPartitions(j.Table.Entries), mode, source, geom, &j)
		}
		uncertain, err := describeUncertainTable(disk, geom, &j, "a boot partition of Ze and no other partition of Ze")
		if err != nil {
			return errToReadRefusal(diskPath, err, source, mode, geom)
		}
		if uncertain != "" {
			if j.Copy != gptdisk.TableCopyBackup {
				return resolveOtherData(diskPath, uncertain, mode, source, geom, &j)
			}
			return diskDecision{
				action:       actionInspectHeadForMark,
				judgment:     j,
				otherData:    uncertain,
				reformatMode: mode,
				source:       source,
				diskPath:     diskPath,
				geometry:     geom,
			}
		}
		scan, err := gptdisk.ScanGPTEntries(disk, geom.DiskBytes, geom.SectorBytes)
		if err != nil {
			return errToReadRefusal(diskPath, err, source, mode, geom)
		}
		var tb textbuf.Buffer
		if records := describeMBRPartitions(recordsNotOfZe(&scan, &j.Table)); records != "" {
			return resolveOtherData(diskPath, tb.Str("a boot partition of Ze beside ").Str(records).String(), mode, source, geom, &j)
		}
		msg := tb.Str(diskPath).Str(" holds only the boot partition an uninstall left (entry ").
			Int(int64(j.Entry)).Str("), and no configuration: writing the whole image").String()
		return diskDecision{
			action:       actionFirstInstall,
			judgment:     j,
			markKind:     gptdisk.MarkFirstInstall,
			consoleMsg:   msg,
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	case gptdisk.LayoutZeOutsideRun:
		return judgeZeOutsideRun(disk, diskPath, geom, mode, source, &j)
	default:
		return unreadableGPTRefusal(diskPath, j.PrimaryFault, j.BackupFault, source, mode, geom)
	}
}

func judgeRunLayout(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, mode installarg.Mode, source string, j *gptdisk.Judgment) diskDecision {
	partPath := partitionPath(diskPath, j.Run.PersistentEntry)
	if j.Persistent.Kind == gptdisk.PersistentUsable {
		var tb textbuf.Buffer
		if j.Copy == gptdisk.TableCopyBackup {
			primary, err := readDamagedPrimary(disk, geom, j)
			if err != nil {
				return errToReadRefusal(diskPath, err, source, mode, geom)
			}
			// ONIE-NOS-INTERFACE-x-2
			if ref, refused := checkRepairKeepsONIE(diskPath, geom, &j.Table, &primary, source, mode); refused {
				return ref
			}
			lead := tb.Str("a usable Ze install, read from the backup partition table (its configuration is on ").Str(partPath).Byte(')').String()
			if !primary.repairLosesNothing() {
				if ref, refused := checkONIEBeforeWholeImage(&readableSectors{disk: disk}, diskPath, geom, slices.Concat(j.Table.Entries, primary.lost), source, mode); refused {
					return ref
				}
				// A partition of ONIE's can be in the sector that cannot be read, so
				// no answer erases the disk.
				if primary.unreadable != nil {
					return unreadableEntriesRefusal(diskPath, lead, primary.unreadable.Sector, source, mode, geom)
				}
				found := tb.Reset().Str(describeBeside(lead, primary.lost, &j.Table)).
					Str(". Erasing the disk also erases that Ze install and its configuration").String()
				return resolveOtherData(diskPath, found, mode, source, geom, j)
			}
			tb.Reset().Str("the primary partition table of ").Str(diskPath).Str(" is damaged")
			if primary.unreadable != nil {
				tb.Str(" (sector ").Uint(primary.unreadable.Sector).Str(" could not be read)")
			}
			msg := tb.Str(" and its backup holds the Ze install: writing the primary table again from the backup; keeping the persistent partition ").
				Str(partPath).Str(": its configuration, keys and identity stay; writing the boot partition and both root slots").String()
			return diskDecision{
				action:       actionRepairAndUpdate,
				judgment:     *j,
				consoleMsg:   msg,
				reformatMode: mode,
				source:       source,
				diskPath:     diskPath,
				geometry:     geom,
			}
		}
		msg := tb.Str("keeping the persistent partition ").Str(partPath).
			Str(" of the Ze install on ").Str(diskPath).
			Str(": its configuration, keys and identity stay; writing the boot partition and both root slots").String()
		return diskDecision{
			action:       actionUpdate,
			judgment:     *j,
			consoleMsg:   msg,
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	}

	if ref, refused := checkONIEBeforeWholeImage(disk, diskPath, geom, j.Table.Entries, source, mode); refused {
		return ref
	}
	// Ze's whole-image writer leaves four entries and no other, so a run with
	// entries beside it shares the disk with another system.
	if len(j.Table.Entries) > len(j.Run.Entries) {
		var tb textbuf.Buffer
		found := tb.Str("a Ze install that cannot be kept (").Str(partPath).Str(": ").
			Str(persistentUnusableReason(j.Persistent)).Str(") beside other partitions: ").
			Str(describeGPTPartitions(j.Table.Entries)).String()
		return resolveOtherData(diskPath, found, mode, source, geom, j)
	}
	// A stopped erase asks again whatever the table says, in its own words.
	if j.Persistent.Kind == gptdisk.PersistentInterruptedReformat {
		return resolveUnusable(diskPath, partPath, source, mode, geom, j, true, "")
	}
	var tb textbuf.Buffer
	lead := tb.Str("a Ze install that cannot be kept (").Str(partPath).Str(": ").
		Str(persistentUnusableReason(j.Persistent)).Byte(')').String()
	uncertain, err := describeUncertainTable(disk, geom, j, lead)
	if err != nil {
		return errToReadRefusal(diskPath, err, source, mode, geom)
	}
	if uncertain != "" {
		return resolveOtherData(diskPath, uncertain, mode, source, geom, j)
	}
	if j.Persistent.Kind == gptdisk.PersistentFirstInstallMark {
		return diskDecision{
			action:       actionResumeFirstInstall,
			judgment:     *j,
			markKind:     gptdisk.MarkFirstInstall,
			consoleMsg:   "the last install on " + diskPath + " did not finish: writing the whole image again",
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	}
	return resolveUnusable(diskPath, partPath, source, mode, geom, j, false, persistentUnusableReason(j.Persistent))
}

func judgeZeOutsideRun(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, mode installarg.Mode, source string, j *gptdisk.Judgment) diskDecision {
	checked := make(map[int]bool)
	candidates := make([]int, 0, 2)
	if _, ok := j.Table.Partition(gptdisk.PersistentPartition); ok {
		candidates = append(candidates, gptdisk.PersistentPartition)
		checked[gptdisk.PersistentPartition] = true
	}
	for _, e := range j.Table.Entries {
		if !gptdisk.IsGokrazyPersistentGUID(e.GUID) {
			continue
		}
		if checked[e.Number] {
			continue
		}
		candidates = append(candidates, e.Number)
		checked[e.Number] = true
	}
	for _, entryNum := range candidates {
		pj, err := gptdisk.JudgePersistent(disk, geom, j.Table, entryNum)
		if err != nil {
			return errToReadRefusal(diskPath, err, source, mode, geom)
		}
		if pj.Kind == gptdisk.PersistentUsable {
			partPath := partitionPath(diskPath, entryNum)
			var tb textbuf.Buffer
			msg := tb.Str(diskPath).Str(" holds Ze partitions that are not one whole install (").
				Str(j.FailedCondition).Str("), and its persistent partition ").Str(partPath).
				Str(" can be used, so it is kept: nothing was written to ").Str(diskPath).Byte('.').String()
			return diskDecision{
				action:       actionRefuse,
				judgment:     *j,
				consoleMsg:   msg,
				fixLine:      "copy the configuration off " + partPath + ", or install on another disk with ze.target",
				reformatMode: mode,
				source:       source,
				diskPath:     diskPath,
				geometry:     geom,
			}
		}
	}
	if ref, refused := checkONIEBeforeWholeImage(disk, diskPath, geom, j.Table.Entries, source, mode); refused {
		return ref
	}
	var tb textbuf.Buffer
	found := tb.Str("Ze partitions that are not one whole install (").Str(j.FailedCondition).Str("): ").
		Str(describeGPTPartitions(j.Table.Entries)).String()
	return resolveOtherData(diskPath, found, mode, source, geom, j)
}

func writeWholeImageFromStream(disk gptdisk.Disk, r io.Reader, verifySHA func() error, decision *diskDecision) error {
	head := make([]byte, imageHeadBytes)
	if _, err := io.ReadFull(r, head); err != nil {
		return fmt.Errorf("read image header: %w", err)
	}
	altLBA := binary.LittleEndian.Uint64(head[gptdisk.SectorBytes+32 : gptdisk.SectorBytes+40])
	if altLBA == 0 {
		return fmt.Errorf("invalid image GPT alternate LBA 0: %w", fetch.ErrNoRetry)
	}
	if altLBA >= math.MaxUint64/gptdisk.SectorBytes {
		return fmt.Errorf("image GPT alternate LBA %d overflows disk size: %w", altLBA, fetch.ErrNoRetry)
	}
	imgTable, err := gptdisk.Parse(bytes.NewReader(head), (altLBA+1)*gptdisk.SectorBytes)
	if err != nil {
		return fmt.Errorf("parse image GPT header: %w: %w", err, fetch.ErrNoRetry)
	}
	permEntry, ok := imgTable.Partition(gptdisk.PersistentPartition)
	if !ok {
		return fmt.Errorf("image GPT has no persistent partition %d: %w", gptdisk.PersistentPartition, fetch.ErrNoRetry)
	}

	if decision.action == actionInspectHeadForMark {
		if err := decision.resolveMark(disk, head, &imgTable, permEntry.FirstLBA); err != nil {
			return err
		}
	}
	markKind := decision.markKind
	if markKind != gptdisk.MarkFirstInstall {
		if markKind != gptdisk.MarkReformat {
			markKind = gptdisk.MarkFirstInstall
		}
	}

	mark, markLBA := gptdisk.BuildMark(markKind, imgTable.DiskGUID, permEntry.FirstLBA)
	sbStart := int64(markLBA * gptdisk.SectorBytes) //nolint:gosec // image partition offset
	sbEnd := sbStart + gptdisk.SectorBytes

	if _, err := disk.WriteAt(mark, sbStart); err != nil {
		return fmt.Errorf("write in-progress mark at sector %d: %w", markLBA, err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync in-progress mark: %w", err)
	}
	if _, err := disk.WriteAt(head[gptdisk.SectorBytes:], gptdisk.SectorBytes); err != nil {
		return fmt.Errorf("write image GPT header and entries: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync image GPT header and entries: %w", err)
	}
	if _, err := disk.WriteAt(head[:gptdisk.SectorBytes], 0); err != nil {
		return fmt.Errorf("write image MBR sector: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync image MBR sector: %w", err)
	}

	heldSBSector := make([]byte, gptdisk.SectorBytes)
	heldRead := 0
	buf := make([]byte, streamBufBytes)
	pos := int64(imageHeadBytes)
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			if err := writeChunkHoldingSector(disk, buf[:n], pos, sbStart, sbEnd, heldSBSector, &heldRead); err != nil {
				return err
			}
			pos += int64(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("read image stream: %w", readErr)
		}
	}
	if heldRead != gptdisk.SectorBytes {
		return fmt.Errorf("image ended before persistent superblock sector %d (read %d of %d bytes)", markLBA, heldRead, gptdisk.SectorBytes)
	}
	if err := verifySHA(); err != nil {
		return err
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync before final superblock write: %w", err)
	}
	if _, err := disk.WriteAt(heldSBSector, sbStart); err != nil {
		return fmt.Errorf("write final persistent superblock sector %d: %w", markLBA, err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync after final superblock write: %w", err)
	}
	return nil
}

func writeChunkHoldingSector(disk gptdisk.Disk, chunk []byte, pos, sbStart, sbEnd int64, held []byte, heldRead *int) error {
	chunkEnd := pos + int64(len(chunk))
	if pos < sbStart {
		beforeEnd := min(chunkEnd, sbStart)
		if _, err := disk.WriteAt(chunk[:beforeEnd-pos], pos); err != nil {
			return fmt.Errorf("write image at %d: %w", pos, err)
		}
	}
	if chunkEnd > sbStart && pos < sbEnd {
		ovStart := max(pos, sbStart)
		ovEnd := min(chunkEnd, sbEnd)
		copy(held[ovStart-sbStart:ovEnd-sbStart], chunk[ovStart-pos:ovEnd-pos])
		*heldRead += int(ovEnd - ovStart)
	}
	if chunkEnd > sbEnd {
		afterStart := max(pos, sbEnd)
		if _, err := disk.WriteAt(chunk[afterStart-pos:], afterStart); err != nil {
			return fmt.Errorf("write image at %d: %w", afterStart, err)
		}
	}
	return nil
}

func updateFromStream(disk gptdisk.Disk, diskPath string, r io.Reader, verifySHA func() error, j *gptdisk.Judgment) error {
	plan, err := gptdisk.UpdatePlan(j)
	if err != nil {
		return fmt.Errorf("%w: %w", err, fetch.ErrNoRetry)
	}
	mbrCode, err := gptdisk.Perform(&plan, disk, r)
	if err != nil {
		if errors.Is(err, gptdisk.ErrInvalidImage) {
			partPath := partitionPath(diskPath, j.Run.PersistentEntry)
			var tb textbuf.Buffer
			msg := tb.Str(diskPath).Str(" holds a Ze install that cannot be updated in place (").
				Str(err.Error()).Str("); its persistent partition ").Str(partPath).
				Str(" can be used and is kept, and nothing was written").String()
			slog.Error(msg)
			return fmt.Errorf("%w: %w", err, fetch.ErrNoRetry)
		}
		return err
	}
	if err := verifySHA(); err != nil {
		return err
	}
	if j.Run.Shift < 0 {
		return fmt.Errorf("negative run shift %d on %s: %w", j.Run.Shift, diskPath, fetch.ErrNoRetry)
	}
	retargeted, err := bootcode.Retarget(mbrCode, uint64(j.Run.Shift))
	if err != nil {
		return fmt.Errorf("retarget MBR boot code: %w", err)
	}
	if _, err := disk.WriteAt(retargeted, 0); err != nil {
		return fmt.Errorf("write MBR boot code: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return fmt.Errorf("sync MBR boot code: %w", err)
	}
	return nil
}
