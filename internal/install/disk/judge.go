// Design: docs/architecture/appliance/on-device-installer.md -- pre-write disk judgment, ONIE refusal, and whole-image / in-place update writers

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
	fixONIEInstaller   = "install Ze on this switch with the ONIE installer: build it with `ze appliance onie <name>` and give its URL to `onie-nos-install` at the ONIE prompt"
	fixNon512GPT       = "install on a disk with 512-byte sectors; on a switch, use the ONIE installer (`ze appliance onie <name>`)"
	fixUnreadableMSDOS = "on a switch, use the ONIE installer (`ze appliance onie <name>`); on another machine, remove that partition first or name another disk with ze.target"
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
}

func reformatFixLine(source string) string {
	if source == sourceISO {
		return "ze appliance iso --reformat accept <name>"
	}
	return "set service image-server reformat accept"
}

func defaultOpenTargetDisk(diskPath string) (gptdisk.Disk, func() error, error) {
	// #nosec G304 -- diskPath is validated by target-disk selection before opening.
	f, err := os.OpenFile(filepath.Clean(diskPath), os.O_RDWR, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", diskPath, err)
	}
	return f, f.Close, nil
}

func defaultJudgeTargetDisk(diskPath string, mode installarg.Mode, source string) diskDecision {
	diskBytes, err := blkSizeBytes(diskPath)
	if err != nil {
		return diskDecision{
			action:     actionRefuse,
			consoleMsg: diskPath + " size could not be read (" + err.Error() + "), so this installer cannot tell what the disk holds. Nothing was written to " + diskPath + ".",
			fixLine:    fixTargetCheckDisk,
			diskPath:   diskPath,
			source:     source,
		}
	}
	sectorBytes, err := blkSectorBytes(diskPath)
	if err != nil {
		return diskDecision{
			action:     actionRefuse,
			consoleMsg: diskPath + " logical sector size could not be read (" + err.Error() + "), so this installer cannot tell what the disk holds. Nothing was written to " + diskPath + ".",
			fixLine:    fixTargetCheckDisk,
			diskPath:   diskPath,
			source:     source,
		}
	}
	// #nosec G304 -- diskPath is validated by target-disk selection before opening.
	f, err := os.Open(filepath.Clean(diskPath))
	if err != nil {
		return diskDecision{
			action:     actionRefuse,
			consoleMsg: diskPath + " could not be opened (" + err.Error() + "), so this installer cannot tell what the disk holds. Nothing was written to " + diskPath + ".",
			fixLine:    fixTargetCheckDisk,
			diskPath:   diskPath,
			source:     source,
		}
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			slog.Warn("close target disk after judgment failed", "disk", diskPath, "error", cerr)
		}
	}()
	return judgeDisk(f, diskPath, gptdisk.Geometry{DiskBytes: diskBytes, SectorBytes: sectorBytes}, mode, source)
}

func defaultRepairPrimaryTable(diskPath string, geom gptdisk.Geometry) (resultErr error) {
	disk, closeDisk, err := openTargetDisk(diskPath)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := closeDisk(); cerr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close %s: %w", diskPath, cerr))
		}
	}()
	return gptdisk.RewritePrimaryFromBackup(disk, geom)
}

func defaultWriteHTTPWholeImage(url, diskPath, expectedSHA string, decision *diskDecision) error {
	return fetch.Stream(url, expectedSHA, func(r io.Reader, verifySHA func() error) error {
		return withTargetDisk(diskPath, func(disk gptdisk.Disk) error {
			return writeWholeImageFromStream(disk, r, verifySHA, decision)
		})
	})
}

func defaultUpdateHTTPImage(url, diskPath, expectedSHA string, j *gptdisk.Judgment) error {
	return fetch.Stream(url, expectedSHA, func(r io.Reader, verifySHA func() error) error {
		return withTargetDisk(diskPath, func(disk gptdisk.Disk) error {
			return updateFromStream(disk, diskPath, r, verifySHA, j)
		})
	})
}

func defaultWriteISOWholeImage(imagePath, checksumPath, diskPath string, decision *diskDecision) error {
	return streamLocalImage(imagePath, checksumPath, func(r io.Reader, verifySHA func() error) error {
		return withTargetDisk(diskPath, func(disk gptdisk.Disk) error {
			return writeWholeImageFromStream(disk, r, verifySHA, decision)
		})
	})
}

func defaultUpdateISOImage(imagePath, checksumPath, diskPath string, j *gptdisk.Judgment) error {
	return streamLocalImage(imagePath, checksumPath, func(r io.Reader, verifySHA func() error) error {
		return withTargetDisk(diskPath, func(disk gptdisk.Disk) error {
			return updateFromStream(disk, diskPath, r, verifySHA, j)
		})
	})
}

func withTargetDisk(diskPath string, fn func(disk gptdisk.Disk) error) (resultErr error) {
	disk, closeDisk, err := openTargetDisk(diskPath)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := closeDisk(); cerr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close %s: %w", diskPath, cerr))
		}
	}()
	return fn(disk)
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
	for _, e := range entries {
		if e.Type == gptdisk.TypeONIEBoot {
			label := e.NameString()
			if label == "" {
				label = "ONIE-BOOT"
			}
			return label, e.Number, true
		}
		if label := e.NameString(); strings.HasSuffix(label, "-DIAG") {
			return label, e.Number, true
		}
	}
	return "", 0, false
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

func checkMSDOSRecordsForONIE(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, records [4]gptdisk.MBRRecord, source string, mode installarg.Mode) (diskDecision, bool) {
	for _, rec := range records {
		if rec.Type == 0 {
			continue
		}
		partOff := uint64(rec.FirstLBA) * uint64(geom.SectorBytes)
		if partOff > geom.DiskBytes {
			return nonExtMSDOSRefusal(diskPath, rec.Number, source, mode, geom), true
		}
		if geom.DiskBytes-partOff < 2048 {
			return nonExtMSDOSRefusal(diskPath, rec.Number, source, mode, geom), true
		}
		if partOff > math.MaxInt64 {
			return nonExtMSDOSRefusal(diskPath, rec.Number, source, mode, geom), true
		}
		sb, err := ext4fs.ReadSuperblock(io.NewSectionReader(disk, int64(partOff), 2048))
		if err != nil {
			if errors.Is(err, ext4fs.ErrNotExt4) {
				return nonExtMSDOSRefusal(diskPath, rec.Number, source, mode, geom), true
			}
			if errors.Is(err, ext4fs.ErrInvalidChecksum) {
				return nonExtMSDOSRefusal(diskPath, rec.Number, source, mode, geom), true
			}
			failSector := (partOff + 1024) / uint64(geom.SectorBytes)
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
	var fixTB textbuf.Buffer
	fix := fixTB.Str("repair the partition table of ").Str(diskPath).
		Str(", or name another disk with ze.target; on a switch, use the ONIE installer (`ze appliance onie <name>`)").String()
	return diskDecision{
		action:       actionRefuse,
		consoleMsg:   tb.String(),
		fixLine:      fix,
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
		return "it was being reformatted"
	case gptdisk.PersistentUnspecified, gptdisk.PersistentUsable, gptdisk.PersistentFirstInstallMark:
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
	var tb textbuf.Buffer
	switch mode {
	case installarg.ModeAccept:
		if interruptedReformat {
			tb.Str("the last reformat of ").Str(partPath).
				Str(", accepted by the operator, did not finish. ze.reformat=accept was given: reformatting it again")
		} else {
			tb.Str("the persistent partition ").Str(partPath).Str(" cannot be used: ").Str(reason).
				Str(". ze.reformat=accept was given: reformatting it, and its contents are lost")
		}
		return diskDecision{
			action:       actionReformat,
			judgment:     *j,
			markKind:     gptdisk.MarkReformat,
			consoleMsg:   tb.String(),
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	case installarg.ModeAsk:
		var pTB textbuf.Buffer
		if interruptedReformat {
			pTB.Str("the persistent partition ").Str(partPath).
				Str(" was being reformatted and cannot be used. Reformat ").Str(partPath).Str(" and lose its contents? [y/N]:")
		} else {
			pTB.Str("the persistent partition ").Str(partPath).Str(" cannot be used: ").Str(reason).
				Str(". Reformat ").Str(partPath).Str(" and lose its contents? [y/N]:")
		}
		accepted, interactive := promptReformat(pTB.String())
		if accepted {
			var accTB textbuf.Buffer
			if interruptedReformat {
				accTB.Str("the last reformat of ").Str(partPath).
					Str(" did not finish. Operator accepted reformat: reformatting it again")
			} else {
				accTB.Str("the persistent partition ").Str(partPath).Str(" cannot be used: ").Str(reason).
					Str(". Operator accepted reformat: reformatting it, and its contents are lost")
			}
			return diskDecision{
				action:       actionReformat,
				judgment:     *j,
				markKind:     gptdisk.MarkReformat,
				consoleMsg:   accTB.String(),
				reformatMode: mode,
				source:       source,
				diskPath:     diskPath,
				geometry:     geom,
			}
		}
		if interruptedReformat {
			tb.Str("the persistent partition ").Str(partPath).
				Str(" was being reformatted and cannot be used. Nothing was written to ").Str(diskPath).Byte('.')
		} else {
			tb.Str("the persistent partition ").Str(partPath).Str(" cannot be used: ").Str(reason).
				Str(". Nothing was written to ").Str(diskPath).Byte('.')
		}
		if !interactive {
			slog.Info("non-interactive console: refusing reformat under ze.reformat=ask", "disk", diskPath, "partition", partPath)
		}
		return diskDecision{
			action:       actionRefuse,
			judgment:     *j,
			consoleMsg:   tb.String(),
			fixLine:      reformatFixLine(source),
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	case installarg.ModeRefuse, installarg.ModeUnspecified:
		if interruptedReformat {
			tb.Str("the persistent partition ").Str(partPath).
				Str(" was being reformatted and cannot be used. Nothing was written to ").Str(diskPath).Byte('.')
		} else {
			tb.Str("the persistent partition ").Str(partPath).Str(" cannot be used: ").Str(reason).
				Str(". Nothing was written to ").Str(diskPath).Byte('.')
		}
		return diskDecision{
			action:       actionRefuse,
			judgment:     *j,
			consoleMsg:   tb.String(),
			fixLine:      reformatFixLine(source),
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	default:
		if interruptedReformat {
			tb.Str("the persistent partition ").Str(partPath).
				Str(" was being reformatted and cannot be used. Nothing was written to ").Str(diskPath).Byte('.')
		} else {
			tb.Str("the persistent partition ").Str(partPath).Str(" cannot be used: ").Str(reason).
				Str(". Nothing was written to ").Str(diskPath).Byte('.')
		}
		return diskDecision{
			action:       actionRefuse,
			judgment:     *j,
			consoleMsg:   tb.String(),
			fixLine:      reformatFixLine(source),
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	}
}

func judgeDisk(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, mode installarg.Mode, source string) diskDecision {
	if geom.SectorBytes != gptdisk.SectorBytes {
		return judgeNon512Disk(disk, diskPath, geom, mode, source)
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
			if ref, refused := checkMSDOSRecordsForONIE(disk, diskPath, geom, scan.MBRRecords, source, mode); refused {
				return ref
			}
			return diskDecision{
				action:       actionFirstInstall,
				judgment:     j,
				markKind:     gptdisk.MarkFirstInstall,
				consoleMsg:   diskPath + " holds no Ze install: writing the whole image",
				reformatMode: mode,
				source:       source,
				diskPath:     diskPath,
				geometry:     geom,
			}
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
		return diskDecision{
			action:       actionFirstInstall,
			judgment:     j,
			markKind:     gptdisk.MarkFirstInstall,
			consoleMsg:   diskPath + " holds no Ze install: writing the whole image",
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	case gptdisk.LayoutLoneBoot:
		if ref, refused := checkONIEBeforeWholeImage(disk, diskPath, geom, j.Table.Entries, source, mode); refused {
			return ref
		}
		var tb textbuf.Buffer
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

func judgeNon512Disk(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, mode installarg.Mode, source string) diskDecision {
	scan, err := gptdisk.ScanGPTEntries(disk, geom.DiskBytes, geom.SectorBytes)
	if err != nil {
		return errToReadRefusal(diskPath, err, source, mode, geom)
	}
	if scan.AnnouncesGPT {
		var tb textbuf.Buffer
		msg := tb.Str(diskPath).Str(" has ").Uint(uint64(geom.SectorBytes)).
			Str("-byte sectors and a partition table this installer cannot read, so it cannot tell what the disk holds. Nothing was written to ").
			Str(diskPath).Byte('.').String()
		return diskDecision{
			action:       actionRefuse,
			consoleMsg:   msg,
			fixLine:      fixNon512GPT,
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	}
	if ref, refused := checkMSDOSRecordsForONIE(disk, diskPath, geom, scan.MBRRecords, source, mode); refused {
		return ref
	}
	var tb textbuf.Buffer
	msg := tb.Str(diskPath).Str(" has ").Uint(uint64(geom.SectorBytes)).
		Str("-byte sectors, so it holds no Ze install: writing the whole image").String()
	return diskDecision{
		action:       actionFirstInstall,
		markKind:     gptdisk.MarkFirstInstall,
		consoleMsg:   msg,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

func judgeRunLayout(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, mode installarg.Mode, source string, j *gptdisk.Judgment) diskDecision {
	partPath := partitionPath(diskPath, j.Run.PersistentEntry)
	if j.Persistent.Kind == gptdisk.PersistentUsable {
		var tb textbuf.Buffer
		if j.Copy == gptdisk.TableCopyBackup {
			msg := tb.Str("the primary partition table of ").Str(diskPath).
				Str(" is damaged and its backup holds the Ze install: writing the primary table again from the backup; keeping the persistent partition ").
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
	if j.Persistent.Kind == gptdisk.PersistentInterruptedReformat {
		return resolveUnusable(diskPath, partPath, source, mode, geom, j, true, "")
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
	partPath := partitionPath(diskPath, gptdisk.PersistentPartition)
	return resolveUnusable(diskPath, partPath, source, mode, geom, j, false, j.FailedCondition)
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

	markKind := decision.markKind
	if decision.action == actionInspectHeadForMark {
		firstMark, markLBA := gptdisk.BuildMark(gptdisk.MarkFirstInstall, imgTable.DiskGUID, permEntry.FirstLBA)
		reformatMark, _ := gptdisk.BuildMark(gptdisk.MarkReformat, imgTable.DiskGUID, permEntry.FirstLBA)
		if (markLBA+1)*gptdisk.SectorBytes > decision.geometry.DiskBytes {
			ref := unreadableGPTRefusal(decision.diskPath, decision.judgment.PrimaryFault, decision.judgment.BackupFault, decision.source, decision.reformatMode, decision.geometry)
			slog.Error(ref.consoleMsg, "fix", ref.fixLine)
			return fmt.Errorf("%s: %w", ref.consoleMsg, fetch.ErrNoRetry)
		}
		existing := make([]byte, gptdisk.SectorBytes)
		if _, readErr := disk.ReadAt(existing, int64(markLBA*gptdisk.SectorBytes)); readErr != nil { //nolint:gosec // bounded by DiskBytes above
			ref := sectorReadRefusal(decision.diskPath, markLBA, readErr, decision.source, decision.reformatMode, decision.geometry)
			slog.Error(ref.consoleMsg, "fix", ref.fixLine)
			return fmt.Errorf("%s: %w", ref.consoleMsg, fetch.ErrNoRetry)
		}
		switch {
		case bytes.Equal(existing, firstMark):
			markKind = gptdisk.MarkFirstInstall
			slog.Info("the last install on " + decision.diskPath + " did not finish: writing the whole image again")
		case bytes.Equal(existing, reformatMark):
			partPath := partitionPath(decision.diskPath, gptdisk.PersistentPartition)
			res := resolveUnusable(decision.diskPath, partPath, decision.source, decision.reformatMode, decision.geometry, &decision.judgment, true, "")
			if res.action == actionRefuse {
				slog.Error(res.consoleMsg, "fix", res.fixLine)
				return fmt.Errorf("%s: %w", res.consoleMsg, fetch.ErrNoRetry)
			}
			markKind = gptdisk.MarkReformat
			slog.Info(res.consoleMsg)
		default:
			ref := unreadableGPTRefusal(decision.diskPath, decision.judgment.PrimaryFault, decision.judgment.BackupFault, decision.source, decision.reformatMode, decision.geometry)
			slog.Error(ref.consoleMsg, "fix", ref.fixLine)
			return fmt.Errorf("%s: %w", ref.consoleMsg, fetch.ErrNoRetry)
		}
	}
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
