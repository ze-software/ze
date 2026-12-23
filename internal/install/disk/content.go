// Design: docs/architecture/appliance/on-device-installer.md -- what a disk with no Ze install holds, and who may erase it
// Related: judge.go -- the judgment that calls this for every disk that is not a Ze run

package disk

import (
	"bytes"
	"io"
	"log/slog"
	"slices"

	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// blankProbeBytes is how much of each end of a disk must be zero before the
	// disk is called blank. Filesystem, LVM, RAID, LUKS and ZFS signatures sit
	// within the first or last 512 KiB of the device they are written on. The
	// window is wider so that a partition starting at 1 MiB or 4 MiB, on a disk
	// whose partition table was cleared, is seen too.
	blankProbeBytes = 16 << 20

	// partitionsNamedMax bounds the partitions one message names. A GPT holds
	// up to 128.
	partitionsNamedMax = 8
)

// firstDataByte answers the offset of the first byte that is not zero in the
// first and last blankProbeBytes of the disk. found false means both ends are
// zero throughout. A read that fails is an error, never an answer.
func firstDataByte(disk io.ReaderAt, geom gptdisk.Geometry) (offset uint64, found bool, err error) {
	headEnd, tailStart := geom.DiskBytes, geom.DiskBytes
	if geom.DiskBytes > 2*blankProbeBytes {
		headEnd, tailStart = blankProbeBytes, geom.DiskBytes-blankProbeBytes
	}
	buf := make([]byte, streamBufBytes)
	for at := uint64(0); at < geom.DiskBytes; {
		end := headEnd
		if at >= tailStart {
			end = geom.DiskBytes
		}
		chunk := buf[:min(uint64(len(buf)), end-at)]
		n, readErr := disk.ReadAt(chunk, int64(at)) //nolint:gosec // bounded by DiskBytes, which the kernel gives as a signed size
		for i, b := range chunk[:n] {
			if b != 0 {
				return at + uint64(i), true, nil
			}
		}
		// ReadAt may answer io.EOF beside a chunk it filled, at the disk's end.
		if n < len(chunk) {
			return 0, false, &gptdisk.SectorReadError{Sector: (at + uint64(n)) / uint64(geom.SectorBytes), Cause: readErr}
		}
		at += uint64(n)
		if at == headEnd {
			at = tailStart
		}
	}
	return 0, false, nil
}

// judgeDiskWithoutGPT decides for a disk that announces no GPT. The caller MUST
// have run checkMSDOSRecordsForONIE on scan first. Without the MBR signature
// the records are not named as partitions: whatever sector 0 holds is data,
// which firstDataByte finds.
func judgeDiskWithoutGPT(disk io.ReaderAt, diskPath string, geom gptdisk.Geometry, mode installarg.Mode, source string, j *gptdisk.Judgment, scan *gptdisk.ScanResult) diskDecision {
	if scan.HasMBRSig {
		if found := describeMBRPartitions(scan.MBRRecords); found != "" {
			return resolveOtherData(diskPath, found, mode, source, geom, j)
		}
	}
	offset, hasData, err := firstDataByte(disk, geom)
	if err != nil {
		return errToReadRefusal(diskPath, err, source, mode, geom)
	}
	var tb textbuf.Buffer
	if hasData {
		found := tb.Str("data outside any partition table (the first of it at byte ").Uint(offset).
			Str("), such as a filesystem, LVM or RAID written on the whole disk").String()
		stopped, readErr := startsLikeStoppedInstall(disk, offset/gptdisk.SectorBytes)
		if readErr != nil {
			return errToReadRefusal(diskPath, readErr, source, mode, geom)
		}
		if !stopped {
			return resolveOtherData(diskPath, found, mode, source, geom, j)
		}
		return diskDecision{
			action:       actionInspectHeadForMark,
			judgment:     *j,
			otherData:    found,
			reformatMode: mode,
			source:       source,
			diskPath:     diskPath,
			geometry:     geom,
		}
	}
	msg := tb.Str(diskPath).Str(" holds no Ze install, no partition table and no data at either end: writing the whole image").String()
	return diskDecision{
		action:       actionFirstInstall,
		judgment:     *j,
		markKind:     gptdisk.MarkFirstInstall,
		consoleMsg:   msg,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
}

// startsLikeStoppedInstall reports whether sector, the first one with data on a
// disk that announces no GPT, can be all that a first install of Ze left there:
// the partition entries of a Ze image, whose header did not reach the disk, or
// its mark. Every other disk is judged before the image is asked for.
func startsLikeStoppedInstall(disk io.ReaderAt, sector uint64) (bool, error) {
	content := make([]byte, gptdisk.SectorBytes)
	if _, err := disk.ReadAt(content, int64(sector*gptdisk.SectorBytes)); err != nil { //nolint:gosec // the caller read this sector
		return false, &gptdisk.SectorReadError{Sector: sector, Cause: err}
	}
	if sector == 2 {
		const entryBytes = 128
		persistent := content[(gptdisk.PersistentPartition-1)*entryBytes:]
		return gptdisk.IsGokrazyPersistentGUID([16]byte(persistent[16:32])), nil
	}
	// The mark holds the image's disk ID at byte 32, and stands in the third
	// sector of the persistent partition.
	mark, _ := gptdisk.BuildMark(gptdisk.MarkFirstInstall, [16]byte(content[32:48]), sector-2)
	return bytes.Equal(content, mark), nil
}

// acceptFixLine is the fix of every refusal that ze.reformat=accept lifts: each
// way to give that answer, and how to keep the disk instead.
func acceptFixLine(source, diskPath string) string {
	var tb textbuf.Buffer
	return tb.Str("to erase ").Str(diskPath).Str(" and install Ze on it, ").
		Str(acceptRoutes(source)).Str(", and start the installer again; to keep what ").
		Str(diskPath).Str(" holds, name another disk with ze.target").String()
}

// acceptRoutes names each way to give the answer ze.reformat=accept to an
// install from source.
func acceptRoutes(source string) string {
	// The one-command provisioning server writes its own configuration, so its
	// operator gives the answer as a flag.
	remoteFix := ""
	if source == sourceHTTP {
		remoteFix = "` on the install server, or start `ze-host install remote` there with `--reformat accept"
	}
	var tb textbuf.Buffer
	return tb.Str("run `").Str(reformatFixLine(source)).Str(remoteFix).
		Str("`, or put ze.reformat=accept on the installer's kernel command line").String()
}

// entriesBesideTable answers the entries of either raw GPT copy that the table
// of j does not hold. The scan reads a copy whose checksum fails, so a torn
// primary that names another system's partitions is seen beside the backup the
// judgment took.
func entriesBesideTable(disk io.ReaderAt, geom gptdisk.Geometry, j *gptdisk.Judgment) ([]gptdisk.Entry, error) {
	scan, err := gptdisk.ScanGPTEntries(disk, geom.DiskBytes, geom.SectorBytes)
	if err != nil {
		return nil, err
	}
	return entriesNotIn(j, scan.Entries), nil
}

// entriesNotIn answers each of scanned that the table of j does not hold, once.
func entriesNotIn(j *gptdisk.Judgment, scanned []gptdisk.Entry) []gptdisk.Entry {
	var beside []gptdisk.Entry
	for i := range scanned {
		entry := &scanned[i]
		held := false
		for k := range j.Table.Entries {
			if !samePartition(&j.Table.Entries[k], entry) {
				continue
			}
			if endsAgree(j, &j.Table.Entries[k], entry) {
				held = true
				break
			}
		}
		for k := range beside {
			if held {
				break
			}
			if samePartition(&beside[k], entry) {
				held = beside[k].LastLBA == entry.LastLBA
			}
		}
		if !held {
			beside = append(beside, *entry)
		}
	}
	return beside
}

// samePartition reports whether two entries name one partition, wherever each
// says that it ends.
func samePartition(a, b *gptdisk.Entry) bool {
	if a.Type != b.Type {
		return false
	}
	if a.GUID != b.GUID {
		return false
	}
	return a.FirstLBA == b.FirstLBA
}

// endsAgree reports whether the two copies agree on where a partition ends. held
// is its entry in the table of j, and other its entry in a raw copy.
//
// The persistent partition of a Ze run may end later in the backup:
// gptdisk.Grow writes the backup first and never shrinks, so a growth stopped
// between its two copies leaves that. No other write of Ze moves an end.
func endsAgree(j *gptdisk.Judgment, held, other *gptdisk.Entry) bool {
	if held.LastLBA == other.LastLBA {
		return true
	}
	if j.Layout != gptdisk.LayoutRun {
		return false
	}
	if held.Number != j.Run.PersistentEntry {
		return false
	}
	if j.Copy == gptdisk.TableCopyBackup {
		return other.LastLBA < held.LastLBA
	}
	return other.LastLBA > held.LastLBA
}

// readPrimaryHeader reads the sector of the primary GPT header.
func readPrimaryHeader(disk io.ReaderAt) ([]byte, error) {
	header := make([]byte, gptdisk.SectorBytes)
	if _, err := disk.ReadAt(header, gptdisk.SectorBytes); err != nil {
		return nil, &gptdisk.SectorReadError{Sector: 1, Cause: err}
	}
	return header, nil
}

func hasGPTSignature(header []byte) bool {
	return bytes.Equal(header[:8], []byte("EFI PART"))
}

// readableSectors reads an entry sector that fails as zeros, which is an array
// of unused entries, and keeps the first failure. The MBR and the primary
// header still fail: without them nothing says what the primary table names.
// Every read of a scan is one sector. NOT safe for concurrent use.
type readableSectors struct {
	disk   io.ReaderAt
	failed *gptdisk.SectorReadError
}

func (r *readableSectors) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.disk.ReadAt(p, off)
	if err == nil {
		return n, nil
	}
	if off < 2*gptdisk.SectorBytes {
		return n, err
	}
	if r.failed == nil {
		r.failed = &gptdisk.SectorReadError{Sector: uint64(off) / gptdisk.SectorBytes, Cause: err}
	}
	clear(p)
	return len(p), nil
}

// damagedPrimary is what is left of a primary table that failed its checks,
// beside a backup that passed them.
type damagedPrimary struct {
	// array is the used entries at sector 2, which the repair writes over.
	array []gptdisk.Entry
	// lost is the partitions the backup does not hold, or holds with another
	// end: writing the primary again from the backup would lose them.
	lost []gptdisk.Entry
	// unreadable is the first entry sector that could not be read, or nil. The
	// entries of the other sectors still count.
	unreadable *gptdisk.SectorReadError
	// sameDisk says that the header still has its signature and the disk ID of
	// the backup, so both copies were written as one table.
	sameDisk bool
}

// readDamagedPrimary reads the damaged primary table of a disk whose judgment j
// was made from the backup. It reads both the array the primary header names
// and the sectors the repair writes over, since a header that lost its
// signature names nothing.
//
// Bytes that name no place for a partition on this disk are not one where a
// damaged header points its array at file data. At sector 2 they count: only a
// partition table belongs there, so they are what another system wrote over it,
// such as the superblock of a RAID.
//
// No stopped write of Ze's own leaves a lost entry. An in-place update never
// writes the table. gptdisk.Grow and gptdisk.RewritePrimaryFromBackup give both
// copies the same entries but for the end of the persistent partition, which
// endsAgree allows. TestStoppedTableWriteOfZeNeedsNoAnswer stops them after
// every part.
func readDamagedPrimary(disk io.ReaderAt, geom gptdisk.Geometry, j *gptdisk.Judgment) (damagedPrimary, error) {
	reader := &readableSectors{disk: disk}
	scan, err := gptdisk.ScanGPTEntries(reader, geom.DiskBytes, geom.SectorBytes)
	if err != nil {
		return damagedPrimary{}, err
	}
	array, err := gptdisk.ScanPrimaryArray(reader, j.Table)
	if err != nil {
		return damagedPrimary{}, err
	}
	header, err := readPrimaryHeader(disk)
	if err != nil {
		return damagedPrimary{}, err
	}
	primary := damagedPrimary{array: array, unreadable: reader.failed}
	if hasGPTSignature(header) {
		primary.sameDisk = bytes.Equal(header[56:72], j.Table.DiskGUID[:])
	}
	primary.lost = entriesNotIn(j, array)
	atSector2 := len(primary.lost)
	// entriesNotIn keeps the order and answers an entry once, so what follows
	// the first atSector2 is only in the array the header names.
	beside := entriesNotIn(j, slices.Concat(array, scan.Entries))[atSector2:]
	for i := range beside {
		entry := &beside[i]
		if entry.FirstLBA < j.Table.FirstUsableLBA {
			continue
		}
		if entry.FirstLBA >= j.Table.DiskSectors {
			continue
		}
		if entry.LastLBA < entry.FirstLBA {
			continue
		}
		primary.lost = append(primary.lost, *entry)
	}
	return primary, nil
}

// repairLosesNothing reports whether the primary table can be written again from
// the backup without an answer.
//
// A sector that cannot be read may name another system. It is taken for Ze's
// own only when the header beside it still says that both copies are one table.
func (primary *damagedPrimary) repairLosesNothing() bool {
	if len(primary.lost) > 0 {
		return false
	}
	return primary.unreadable == nil || primary.sameDisk
}

// describeBeside completes "<disk> holds ..." for a disk whose judged table
// holds lead and whose other copy names beside. A partition that table holds
// too is in beside only because the copies disagree on its end.
func describeBeside(lead string, beside []gptdisk.Entry, table *gptdisk.Table) string {
	var others, moved []gptdisk.Entry
	for i := range beside {
		entry := &beside[i]
		if slices.ContainsFunc(table.Entries, func(held gptdisk.Entry) bool { return samePartition(&held, entry) }) {
			moved = append(moved, *entry)
			continue
		}
		others = append(others, *entry)
	}
	var tb textbuf.Buffer
	tb.Str(lead)
	if len(others) > 0 {
		tb.Str(", while another copy of its partition table names ").Str(describeGPTPartitions(others))
	}
	if len(moved) > 0 {
		tb.Str(", while the two copies of its partition table disagree on where a partition ends: ").Str(describeGPTPartitions(moved))
	}
	return tb.String()
}

// describeUncertainTable answers what the disk holds when the judged table may
// not be the disk's own: it was read from the backup copy, which another
// system's tools can leave behind, or the other copy names partitions it does
// not hold. It answers "" when both copies agree with the judged table. lead
// says what the judged table holds.
//
// A first install over a lone boot partition of Ze that stopped after the image's
// table answers "" too, since nobody may be there to answer: it leaves the old
// table of that boot partition as the backup. One stopped inside that table has
// no primary that can be read, and resolveMark decides.
func describeUncertainTable(disk io.ReaderAt, geom gptdisk.Geometry, j *gptdisk.Judgment, lead string) (string, error) {
	beside, err := entriesBesideTable(disk, geom, j)
	if err != nil {
		return "", err
	}
	if len(beside) > 0 {
		if isLoneBootLeftBehind(j, beside) {
			return "", nil
		}
		return describeBeside(lead, beside, &j.Table), nil
	}
	if j.Copy == gptdisk.TableCopyBackup {
		var tb textbuf.Buffer
		return tb.Str(lead).Str(", read from the backup partition table because the primary one is damaged, so the disk may hold another system").String(), nil
	}
	return "", nil
}

// isLoneBootLeftBehind reports whether beside, which the backup names and the
// primary does not, is the lone boot partition a first install was stopped
// over. Its ID and size are those of the appliance that was there before.
func isLoneBootLeftBehind(j *gptdisk.Judgment, beside []gptdisk.Entry) bool {
	if j.Persistent.Kind != gptdisk.PersistentFirstInstallMark {
		return false
	}
	if j.Copy == gptdisk.TableCopyBackup {
		return false
	}
	if len(beside) != 1 {
		return false
	}
	return isZeBoot(&beside[0])
}

// resolveOtherData applies the operator's ze.reformat answer to a disk that
// holds something other than a Ze install. found says what, and completes the
// sentence "<disk> holds ...". The caller MUST have run the ONIE guard first.
//
// An accepted erase carries the reformat mark, so one that is stopped part way
// asks for the answer again, as a stopped reformat of a Ze disk does.
func resolveOtherData(diskPath, found string, mode installarg.Mode, source string, geom gptdisk.Geometry, j *gptdisk.Judgment) diskDecision {
	decision := diskDecision{
		judgment:     *j,
		reformatMode: mode,
		source:       source,
		diskPath:     diskPath,
		geometry:     geom,
	}
	var tb textbuf.Buffer
	holds := tb.Str(diskPath).Str(" holds ").Str(found).
		Str(". Installing Ze erases the whole disk, and everything on it is lost").String()

	authority := ""
	switch mode {
	case installarg.ModeAccept:
		authority = "ze.reformat=accept was given"
	case installarg.ModeAsk:
		accepted, interactive := promptReformat(tb.Reset().Str(holds).Str(". Erase ").Str(diskPath).Str("? [y/N]:").String())
		if accepted {
			authority = "the operator accepted"
		}
		if !interactive {
			slog.Info("non-interactive console: refusing to erase the disk under ze.reformat=ask", "disk", diskPath)
		}
	case installarg.ModeRefuse, installarg.ModeUnspecified:
	default:
		// An unknown answer is no acceptance: the disk is refused below.
	}

	if authority == "" {
		decision.action = actionRefuse
		decision.consoleMsg = tb.Reset().Str(holds).Str(". Nothing was written to ").Str(diskPath).Byte('.').String()
		decision.fixLine = acceptFixLine(source, diskPath)
		return decision
	}
	decision.action = actionReformat
	decision.markKind = gptdisk.MarkReformat
	decision.consoleMsg = tb.Reset().Str(holds).Str(". ").Str(authority).Str(": erasing ").
		Str(diskPath).Str(" and writing the whole image").String()
	return decision
}

// describeGPTPartitions names the partitions of a GPT for a message. A
// partition name is text another system wrote, so it is printed quoted.
func describeGPTPartitions(entries []gptdisk.Entry) string {
	if len(entries) == 0 {
		return "a partition table with no partition in it"
	}
	var tb textbuf.Buffer
	for i, entry := range entries {
		if i == partitionsNamedMax {
			tb.Str(" and ").Int(int64(len(entries) - i)).Str(" more")
			break
		}
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str("partition ").Int(int64(entry.Number))
		if name := entry.NameString(); name != "" {
			tb.Byte(' ').Quoted(name)
		}
	}
	return tb.String()
}

// describeMBRPartitions names the partitions of an MBR for a message, and
// answers "" when none of the four records is used.
func describeMBRPartitions(records [4]gptdisk.MBRRecord) string {
	var tb textbuf.Buffer
	for _, record := range records {
		if record.Type == 0 {
			continue
		}
		if tb.Len() > 0 {
			tb.Str(", ")
		}
		tb.Str("MBR partition ").Int(int64(record.Number)).Str(" of type 0x").Hex([]byte{record.Type})
	}
	return tb.String()
}
