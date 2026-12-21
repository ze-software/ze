// Design: docs/architecture/appliance/on-device-installer.md -- placement of an appliance run on a shared GPT disk
// Overview: gptdisk.go -- GPT parsing and validation
// Overview: grow.go -- the five-step synced tableCopies writer

package gptdisk

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/ze-software/ze/internal/core/bootcode"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ReformatAnswer is the operator's answer for a persistent partition that
// cannot be used. Its zero value is neither choice and is refused before any
// read.
type ReformatAnswer uint8

const (
	ReformatAnswerUnspecified ReformatAnswer = iota
	ReformatRefuse
	ReformatAccept
)

// BootPartitionType selects the GPT partition type GUID written for the boot
// entry of a first install.
type BootPartitionType uint8

const (
	BootTypeUnspecified BootPartitionType = iota
	BootTypeEFISystem
	BootTypeExtendedBootLoader
)

// The GPT partition type GUIDs in on-disk mixed-endian byte order.
var (
	// TypeEFISystem is C12A7328-F81F-11D2-BA4B-00A0C93EC93B.
	TypeEFISystem = [16]byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0x00, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b}
	// TypeExtendedBootLoader is BC13C2FF-59E6-4262-A352-B275FD6F7172.
	TypeExtendedBootLoader = [16]byte{0xff, 0xc2, 0x13, 0xbc, 0xe6, 0x59, 0x62, 0x42, 0xa3, 0x52, 0xb2, 0x75, 0xfd, 0x6f, 0x71, 0x72}
)

// gokrazyGUIDPrefix is the first 10 bytes of every gokrazy partition GUID
// (60c24cc1-f3f9-427a-8199 in on-disk mixed-endian order).
var gokrazyGUIDPrefix = [10]byte{0xc1, 0x4c, 0xc2, 0x60, 0xf9, 0xf3, 0x7a, 0x42, 0x81, 0x99}

// In-progress mark texts, padded with zero bytes to 32 bytes.
const (
	markTextFieldBytes = 32
	markDiskIDOffset   = 32
	markFirstLBAOffset = 48
	markFirstLBABytes  = 8
	markTextFirst      = "ze-first-install-in-progress-v1"
	markTextReformat   = "ze-reformat-in-progress-v1"

	// permSuperblockSector is the 0-based 512-byte sector inside the
	// persistent partition where ext4 stores its superblock start (byte 1024).
	permSuperblockSector = 2
	// imageHeadSectors covers MBR (sector 0), primary header (sector 1), and
	// the maximum 128-entry primary array (sectors 2..33).
	imageHeadSectors = 34
	streamCopyBufLen = 64 * 1024
)

// GUID returns the on-disk GPT type GUID for t.
func (t BootPartitionType) GUID() ([16]byte, bool) {
	switch t {
	case BootTypeEFISystem:
		return TypeEFISystem, true
	case BootTypeExtendedBootLoader:
		return TypeExtendedBootLoader, true
	case BootTypeUnspecified:
		return [16]byte{}, false
	default:
		return [16]byte{}, false
	}
}

// MarkKind identifies one of the two in-progress marks placement writes into
// the persistent partition's third sector.
type MarkKind uint8

const (
	MarkFirstInstall MarkKind = iota + 1
	MarkReformat
)

// TableCopy names which GPT copy Judge read.
type TableCopy uint8

const (
	TableCopyNone TableCopy = iota
	TableCopyPrimary
	TableCopyIntermediatePrimary
	TableCopyBackup
)

// DiskLayout classifies what Ze entries Judge found on the disk alone.
type DiskLayout uint8

const (
	LayoutNoZe DiskLayout = iota
	LayoutLoneBoot
	LayoutRun
	LayoutZeOutsideRun
)

// TableWriteKind records what Place wrote of the partition table.
type TableWriteKind uint8

const (
	TableWriteNone TableWriteKind = iota
	TableWriteAppend
	TableWritePrimaryFromBackup
	TableWriteFinishIntermediate
)

// PersistentAction records what Place found and scheduled for the persistent
// partition.
type PersistentAction uint8

const (
	PersistentActionFirstInstall PersistentAction = iota + 1
	PersistentActionKept
	PersistentActionResumedFirstInstall
	PersistentActionReformatted
)

// PersistentKind classifies what a run's persistent superblock sector holds.
type PersistentKind uint8

const (
	PersistentUnspecified PersistentKind = iota
	PersistentUsable
	PersistentFirstInstallMark
	PersistentZeros
	PersistentForeignMark
	PersistentInterruptedReformat
	PersistentOtherContent
	PersistentNoChecksum
	PersistentUnreadable
)

// String returns a stable name for k.
func (k PersistentKind) String() string {
	switch k {
	case PersistentUnspecified:
		return "unspecified"
	case PersistentUsable:
		return "usable"
	case PersistentFirstInstallMark:
		return "first-install-mark"
	case PersistentZeros:
		return "zeros"
	case PersistentForeignMark:
		return "foreign-mark"
	case PersistentInterruptedReformat:
		return "interrupted-reformat"
	case PersistentOtherContent:
		return "other-content"
	case PersistentNoChecksum:
		return "superblock-without-checksum"
	case PersistentUnreadable:
		return "unreadable"
	default:
		return "unknown-" + strconv.Itoa(int(k))
	}
}

// PersistentJudgment describes the state of a run's persistent partition.
type PersistentJudgment struct {
	Kind  PersistentKind
	Cause error
}

// Run describes a validated four-entry Ze run on disk.
type Run struct {
	Entries         [4]Entry
	BootGUID        [16]byte
	PersistentEntry int
	Shift           int64
}

// Judgment is the read-only assessment of a disk's partition table and
// persistent superblock.
type Judgment struct {
	Copy            TableCopy
	PrimaryFault    error
	BackupFault     error
	Table           Table
	Layout          DiskLayout
	Entry           int
	FailedCondition string
	Run             Run
	Persistent      PersistentJudgment
}

// BootReplacement replaces a 36-byte boot partition ID inside the boot
// partition image while streaming it to disk.
type BootReplacement struct {
	Offset int64
	Length int64
	Value  string
}

// Plan describes the writes Perform executes for an image stream.
type Plan struct {
	PersistentAction  PersistentAction
	PersistentFound   PersistentKind
	TableWrite        TableWriteKind
	PersistentEntry   int
	WritePersistent   bool
	WriteReformatMark bool
	ReformatMark      []byte
	ReformatMarkLBA   uint64
	TargetEntries     [4]Entry
	BootGUID          [16]byte
	BootReplacements  [2]BootReplacement
	ImageEntries      [4]Entry
	HasImageEntries   bool
}

// Placement sentinel errors.
var (
	ErrInvalidPlacementInput = errors.New("gptdisk: invalid placement input")
	ErrNoRoom                = errors.New("gptdisk: insufficient free space for appliance run")
	ErrForeignZePartition    = errors.New("gptdisk: gokrazy partition outside a valid run")
	ErrInvalidImage          = errors.New("gptdisk: invalid appliance image")
	ErrPersistentUnusable    = errors.New("gptdisk: persistent partition cannot be used")
	ErrCannotUpdate          = errors.New("gptdisk: disk cannot be updated in place")
	ErrInvalidEntry          = errors.New("gptdisk: invalid partition entry number")
)

// NoRoomError reports the sector span and size needed when a run does not fit.
type NoRoomError struct {
	FreeFirstLBA  uint64
	FreeLastLBA   uint64
	FreeSectors   uint64
	NeededSectors uint64
}

func (e *NoRoomError) Error() string {
	var tb textbuf.Buffer
	tb.Str(ErrNoRoom.Error()).
		Str(": free sectors ").Uint(e.FreeFirstLBA).Str("..").Uint(e.FreeLastLBA).
		Str(" (").Uint(e.FreeSectors).Str(" sectors), need ").Uint(e.NeededSectors).Str(" sectors")
	return tb.String()
}

func (e *NoRoomError) Unwrap() error { return ErrNoRoom }

// PersistentUnusableError reports what Place found in a run's persistent
// partition when ReformatRefuse was given.
type PersistentUnusableError struct {
	Disk  [16]byte
	Entry int
	Found PersistentKind
	Cause error
}

func (e *PersistentUnusableError) Error() string {
	var tb textbuf.Buffer
	tb.Str(ErrPersistentUnusable.Error()).
		Str(": disk ").Hex(e.Disk[:]).
		Str(" entry ").Int(int64(e.Entry)).
		Str(" kind ").Str(e.Found.String())
	if e.Cause != nil {
		tb.Str(": ").Str(e.Cause.Error())
	}
	return tb.String()
}

func (e *PersistentUnusableError) Unwrap() error {
	return e.Cause
}

func (e *PersistentUnusableError) Is(target error) bool {
	return target == ErrPersistentUnusable
}

// BuildMark returns the 512-byte in-progress mark sector for kind, diskID, and
// permFirstLBA, and the target LBA (the persistent partition's third sector).
func BuildMark(kind MarkKind, diskID [16]byte, permFirstLBA uint64) ([]byte, uint64) {
	sector := make([]byte, SectorBytes)
	switch kind {
	case MarkFirstInstall:
		copy(sector[:markTextFieldBytes], markTextFirst)
	case MarkReformat:
		copy(sector[:markTextFieldBytes], markTextReformat)
	default:
		panic("BUG: gptdisk: unknown MarkKind " + strconv.Itoa(int(kind)))
	}
	copy(sector[markDiskIDOffset:markDiskIDOffset+16], diskID[:])
	binary.LittleEndian.PutUint64(sector[markFirstLBAOffset:markFirstLBAOffset+markFirstLBABytes], permFirstLBA)
	// Bytes 56..511 stay zero, including ext4's s_magic offset (56..57).
	return sector, permFirstLBA + permSuperblockSector
}

// JudgePersistent reads the persistent superblock sector at entryNumber in
// table and classifies it against BuildMark and ext4fs.ReadSuperblock.
func JudgePersistent(disk io.ReaderAt, geometry Geometry, table Table, entryNumber int) (PersistentJudgment, error) {
	if geometry.SectorBytes != SectorBytes {
		return PersistentJudgment{}, fmt.Errorf("%w: its logical sector size is %d bytes, and the appliance's table is written in %d-byte sectors",
			ErrUnsupportedDisk, geometry.SectorBytes, SectorBytes)
	}
	if entryNumber < 1 {
		return PersistentJudgment{}, fmt.Errorf("%w: entry %d is below 1", ErrInvalidEntry, entryNumber)
	}
	if entryNumber > int(table.EntryCount) {
		return PersistentJudgment{}, fmt.Errorf("%w: entry %d exceeds table entry count %d", ErrInvalidEntry, entryNumber, table.EntryCount)
	}
	entry, ok := table.Partition(entryNumber)
	if !ok {
		return PersistentJudgment{}, fmt.Errorf("%w: entry %d is unused", ErrInvalidEntry, entryNumber)
	}
	// LINUX-EXT4-DISK-LAYOUT Section Layout: "The superblock will start at offset 1024 bytes, whichever block that happens to be (usually 0)."
	sbSection := io.NewSectionReader(disk, int64(entry.OffsetBytes()), int64(entry.SizeBytes())) //nolint:gosec // bounded by disk size
	sb, err := ext4fs.ReadSuperblock(sbSection)
	if err == nil {
		// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x400 - This filesystem supports metadata checksumming."
		if sb.MetadataCsumFeature {
			return PersistentJudgment{Kind: PersistentUsable}, nil
		}
		return PersistentJudgment{Kind: PersistentNoChecksum}, nil
	}
	if !errors.Is(err, ext4fs.ErrNotExt4) {
		return PersistentJudgment{Kind: PersistentUnreadable, Cause: err}, nil
	}
	raw, readErr := readSector(disk, entry.FirstLBA+permSuperblockSector)
	if readErr != nil {
		return PersistentJudgment{Kind: PersistentUnreadable, Cause: readErr}, nil //nolint:nilerr // readErr is recorded on PersistentJudgment.Cause, not returned as a JudgePersistent failure
	}
	return classifyNonExt4MarkSector(raw, table.DiskGUID, entry.FirstLBA), nil
}

func classifyNonExt4MarkSector(raw []byte, diskID [16]byte, permFirstLBA uint64) PersistentJudgment {
	firstMark, _ := BuildMark(MarkFirstInstall, diskID, permFirstLBA)
	if bytes.Equal(raw, firstMark) {
		return PersistentJudgment{Kind: PersistentFirstInstallMark}
	}
	reformatMark, _ := BuildMark(MarkReformat, diskID, permFirstLBA)
	if bytes.Equal(raw, reformatMark) {
		return PersistentJudgment{Kind: PersistentInterruptedReformat}
	}
	allZero := true
	for _, b := range raw {
		if b != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		return PersistentJudgment{Kind: PersistentZeros}
	}
	if isForeignMark(raw) {
		return PersistentJudgment{Kind: PersistentForeignMark}
	}
	return PersistentJudgment{Kind: PersistentOtherContent}
}

func isForeignMark(raw []byte) bool {
	if len(raw) != SectorBytes {
		return false
	}
	var firstText [markTextFieldBytes]byte
	copy(firstText[:], markTextFirst)
	var reformatText [markTextFieldBytes]byte
	copy(reformatText[:], markTextReformat)
	if !bytes.Equal(raw[:markTextFieldBytes], firstText[:]) && !bytes.Equal(raw[:markTextFieldBytes], reformatText[:]) {
		return false
	}
	for _, b := range raw[markFirstLBAOffset+markFirstLBABytes:] {
		if b != 0 {
			return false
		}
	}
	return true
}

// Judge reads the disk's GPT and classifies its layout and (when a whole Ze
// run exists) its persistent superblock without reading any image byte or
// writing to the disk.
func Judge(disk io.ReaderAt, geometry Geometry) (Judgment, error) {
	if geometry.SectorBytes != SectorBytes {
		return Judgment{}, fmt.Errorf("%w: its logical sector size is %d bytes, and the appliance's table is written in %d-byte sectors",
			ErrUnsupportedDisk, geometry.SectorBytes, SectorBytes)
	}
	var j Judgment
	table, err := Parse(disk, geometry.DiskBytes)
	if err == nil {
		if table.RewriteInProgress {
			j.Copy = TableCopyIntermediatePrimary
		} else {
			j.Copy = TableCopyPrimary
		}
		j.Table = table
	} else {
		if !errors.Is(err, ErrInvalidTable) {
			return Judgment{}, err
		}
		j.PrimaryFault = err
		diskLast := geometry.DiskBytes/SectorBytes - 1
		backup, backupErr := parseAt(disk, geometry.DiskBytes, diskLast)
		if backupErr != nil {
			if !errors.Is(backupErr, ErrInvalidTable) {
				return Judgment{}, backupErr
			}
			j.Copy = TableCopyNone
			j.BackupFault = backupErr
			return j, nil
		}
		j.Copy = TableCopyBackup
		j.Table = backup
	}
	classifyLayout(&j)
	if j.Layout == LayoutRun {
		pers, err := JudgePersistent(disk, geometry, j.Table, j.Run.PersistentEntry)
		if err != nil {
			return Judgment{}, err
		}
		j.Persistent = pers
	}
	return j, nil
}

func isGokrazyGUID(guid [16]byte) bool {
	return bytes.Equal(guid[:10], gokrazyGUIDPrefix[:]) && guid[14] == 0x00
}

// IsGokrazyPersistentGUID reports whether guid carries the gokrazy packer's
// prefix and persistent partition number (4).
func IsGokrazyPersistentGUID(guid [16]byte) bool {
	return isGokrazyGUID(guid) && gokrazyPart(guid) == PersistentPartition
}

func gokrazyHost(guid [16]byte) uint32 {
	return binary.BigEndian.Uint32(guid[10:14])
}

func gokrazyPart(guid [16]byte) byte {
	return guid[15]
}

func classifyLayout(j *Judgment) {
	var zeEntries []Entry
	for _, e := range j.Table.Entries {
		if isGokrazyGUID(e.GUID) {
			zeEntries = append(zeEntries, e)
		}
	}
	if len(zeEntries) == 0 {
		j.Layout = LayoutNoZe
		return
	}
	if run, ok := findValidRun(j.Table.Entries, zeEntries); ok {
		j.Layout = LayoutRun
		j.Run = run
		return
	}
	if len(zeEntries) == 1 && gokrazyPart(zeEntries[0].GUID) == 1 {
		lone := zeEntries[0]
		reason := checkLoneBootConditions(j.Table, lone)
		if reason == "" {
			j.Layout = LayoutLoneBoot
			j.Entry = lone.Number
			return
		}
		j.Layout = LayoutZeOutsideRun
		j.Entry = lone.Number
		j.FailedCondition = reason
		return
	}
	j.Layout = LayoutZeOutsideRun
	j.Entry = zeEntries[0].Number
	j.FailedCondition = "gokrazy partition IDs do not form a whole last run"
}

func findValidRun(all, ze []Entry) (Run, bool) {
	if len(ze) != 4 {
		return Run{}, false
	}
	host := gokrazyHost(ze[0].GUID)
	baseNum := ze[0].Number
	for i := range 4 {
		if ze[i].Number != baseNum+i {
			return Run{}, false
		}
		if gokrazyHost(ze[i].GUID) != host {
			return Run{}, false
		}
		if gokrazyPart(ze[i].GUID) != byte(i+1) {
			return Run{}, false
		}
		if i > 0 && ze[i].FirstLBA <= ze[i-1].LastLBA {
			return Run{}, false
		}
	}
	for _, other := range all {
		if other.Number >= baseNum && other.Number <= baseNum+3 {
			continue
		}
		if other.LastLBA >= ze[0].FirstLBA {
			return Run{}, false
		}
	}
	return Run{
		Entries:         [4]Entry{ze[0], ze[1], ze[2], ze[3]},
		BootGUID:        ze[0].GUID,
		PersistentEntry: ze[3].Number,
		Shift:           int64(ze[0].FirstLBA) - int64(bootcode.PackerBootStartLBA), //nolint:gosec // boot LBA fits int64
	}, true
}

func checkLoneBootConditions(table Table, lone Entry) string {
	if lone.Type != TypeEFISystem && lone.Type != TypeExtendedBootLoader {
		return "lone boot partition type is neither EFI System nor Extended Boot Loader"
	}
	for _, other := range table.Entries {
		if other.Number == lone.Number {
			continue
		}
		if other.LastLBA >= lone.FirstLBA {
			return "another partition lies at or after the lone boot partition by sector"
		}
	}
	if lone.Number+3 > int(table.EntryCount) {
		return "fewer than three entry numbers remain after the lone boot partition"
	}
	for offset := 1; offset <= 3; offset++ {
		if _, used := table.Partition(lone.Number + offset); used {
			return "one of the three entry numbers after the lone boot partition is already in use"
		}
	}
	return ""
}

// UpdatePlan returns an in-place update Plan for a judged disk holding a
// usable Ze run read from the primary or intermediate primary GPT. Every other
// judgment is refused with ErrCannotUpdate naming what was found.
func UpdatePlan(j *Judgment) (Plan, error) {
	if j == nil {
		return Plan{}, fmt.Errorf("%w: nil judgment", ErrCannotUpdate)
	}
	switch j.Copy {
	case TableCopyPrimary, TableCopyIntermediatePrimary:
	case TableCopyNone:
		return Plan{}, fmt.Errorf("%w: no valid partition table", ErrCannotUpdate)
	case TableCopyBackup:
		return Plan{}, fmt.Errorf("%w: usable run was read from backup beside a torn primary", ErrCannotUpdate)
	default:
		return Plan{}, fmt.Errorf("%w: unknown table copy %d", ErrCannotUpdate, j.Copy)
	}
	switch j.Layout {
	case LayoutRun:
	case LayoutNoZe:
		return Plan{}, fmt.Errorf("%w: disk holds no Ze run", ErrCannotUpdate)
	case LayoutLoneBoot:
		return Plan{}, fmt.Errorf("%w: disk holds only a lone boot partition at entry %d", ErrCannotUpdate, j.Entry)
	case LayoutZeOutsideRun:
		return Plan{}, fmt.Errorf("%w: entry %d: %s", ErrCannotUpdate, j.Entry, j.FailedCondition)
	default:
		return Plan{}, fmt.Errorf("%w: unknown disk layout %d", ErrCannotUpdate, j.Layout)
	}
	switch j.Persistent.Kind {
	case PersistentUsable:
	case PersistentUnspecified,
		PersistentFirstInstallMark,
		PersistentZeros,
		PersistentForeignMark,
		PersistentInterruptedReformat,
		PersistentOtherContent,
		PersistentNoChecksum,
		PersistentUnreadable:
		return Plan{}, fmt.Errorf("%w: entry %d persistent partition is %s", ErrCannotUpdate, j.Run.PersistentEntry, j.Persistent.Kind.String())
	default:
		return Plan{}, fmt.Errorf("%w: unknown persistent kind %d", ErrCannotUpdate, j.Persistent.Kind)
	}
	return Plan{
		PersistentAction: PersistentActionKept,
		PersistentFound:  PersistentUsable,
		TableWrite:       TableWriteNone,
		PersistentEntry:  j.Run.PersistentEntry,
		WritePersistent:  false,
		TargetEntries:    j.Run.Entries,
		BootGUID:         j.Run.BootGUID,
		HasImageEntries:  false,
	}, nil
}

// Place judges disk, validates image, writes a first-install mark and GPT when
// laying a new run, and returns the Plan that Perform executes.
//
// ONIE-NOS-INTERFACE: "An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements."
func Place(disk Disk, geometry Geometry, image io.ReaderAt, imageBytes uint64, reformat ReformatAnswer, bootType BootPartitionType) (Plan, error) {
	if reformat != ReformatRefuse {
		if reformat != ReformatAccept {
			return Plan{}, fmt.Errorf("%w: reformat answer is required", ErrInvalidPlacementInput)
		}
	}
	bootTypeGUID, ok := bootType.GUID()
	if !ok {
		return Plan{}, fmt.Errorf("%w: boot partition type is required", ErrInvalidPlacementInput)
	}
	if geometry.SectorBytes != SectorBytes {
		return Plan{}, fmt.Errorf("%w: its logical sector size is %d bytes, and the appliance's table is written in %d-byte sectors",
			ErrUnsupportedDisk, geometry.SectorBytes, SectorBytes)
	}
	j, err := Judge(disk, geometry)
	if err != nil {
		return Plan{}, err
	}
	if j.Copy == TableCopyNone {
		return Plan{}, fmt.Errorf("%w: primary: %w; backup: %w", ErrInvalidTable, j.PrimaryFault, j.BackupFault)
	}
	imgEntries, err := parseImageEntries(image, imageBytes)
	if err != nil {
		return Plan{}, err
	}
	locs, err := validateImageBootRootArgs(image, imgEntries[0])
	if err != nil {
		return Plan{}, err
	}

	var plan Plan
	switch j.Layout {
	case LayoutRun:
		plan, err = placeOnExistingRun(&j, image, &imgEntries, reformat)
	case LayoutZeOutsideRun:
		return Plan{}, fmt.Errorf("%w: entry %d: %s", ErrForeignZePartition, j.Entry, j.FailedCondition)
	case LayoutNoZe, LayoutLoneBoot:
		plan, err = placeFirstInstall(disk, &j, image, &imgEntries, bootTypeGUID)
	default:
		return Plan{}, fmt.Errorf("%w: unknown disk layout %d", ErrInvalidPlacementInput, j.Layout)
	}
	if err != nil {
		return Plan{}, err
	}
	bootID := bootcode.FormatGPTPartUUID(plan.BootGUID)
	plan.BootReplacements = [2]BootReplacement{
		{Offset: locs.Cmdline.Offset, Length: locs.Cmdline.Length, Value: bootID},
		{Offset: locs.LoaderEntry.Offset, Length: locs.LoaderEntry.Length, Value: bootID},
	}
	return plan, nil
}

func placeOnExistingRun(j *Judgment, image io.ReaderAt, imgEntries *[4]Entry, reformat ReformatAnswer) (Plan, error) {
	switch j.Persistent.Kind {
	case PersistentUsable:
		if err := checkSameBootAndRootSizes(&j.Run.Entries, imgEntries); err != nil {
			return Plan{}, err
		}
		return Plan{
			PersistentAction: PersistentActionKept,
			PersistentFound:  PersistentUsable,
			TableWrite:       TableWriteNone,
			PersistentEntry:  j.Run.PersistentEntry,
			WritePersistent:  false,
			TargetEntries:    j.Run.Entries,
			BootGUID:         j.Run.BootGUID,
			ImageEntries:     *imgEntries,
			HasImageEntries:  true,
		}, nil
	case PersistentFirstInstallMark:
		if err := validateImagePermSuperblock(image, imgEntries[3]); err != nil {
			return Plan{}, err
		}
		if err := checkFitsRunEntries(&j.Run.Entries, imgEntries); err != nil {
			return Plan{}, err
		}
		return Plan{
			PersistentAction: PersistentActionResumedFirstInstall,
			PersistentFound:  PersistentFirstInstallMark,
			TableWrite:       TableWriteNone,
			PersistentEntry:  j.Run.PersistentEntry,
			WritePersistent:  true,
			TargetEntries:    j.Run.Entries,
			BootGUID:         j.Run.BootGUID,
			ImageEntries:     *imgEntries,
			HasImageEntries:  true,
		}, nil
	case PersistentUnspecified,
		PersistentZeros,
		PersistentForeignMark,
		PersistentInterruptedReformat,
		PersistentOtherContent,
		PersistentNoChecksum,
		PersistentUnreadable:
		if reformat == ReformatRefuse {
			return Plan{}, &PersistentUnusableError{
				Disk:  j.Table.DiskGUID,
				Entry: j.Run.PersistentEntry,
				Found: j.Persistent.Kind,
				Cause: j.Persistent.Cause,
			}
		}
		if err := validateImagePermSuperblock(image, imgEntries[3]); err != nil {
			return Plan{}, err
		}
		if err := checkFitsRunEntries(&j.Run.Entries, imgEntries); err != nil {
			return Plan{}, err
		}
		mark, markLBA := BuildMark(MarkReformat, j.Table.DiskGUID, j.Run.Entries[3].FirstLBA)
		return Plan{
			PersistentAction:  PersistentActionReformatted,
			PersistentFound:   j.Persistent.Kind,
			TableWrite:        TableWriteNone,
			PersistentEntry:   j.Run.PersistentEntry,
			WritePersistent:   true,
			WriteReformatMark: true,
			ReformatMark:      mark,
			ReformatMarkLBA:   markLBA,
			TargetEntries:     j.Run.Entries,
			BootGUID:          j.Run.BootGUID,
			ImageEntries:      *imgEntries,
			HasImageEntries:   true,
		}, nil
	default:
		return Plan{}, fmt.Errorf("%w: unknown persistent kind %d", ErrInvalidPlacementInput, j.Persistent.Kind)
	}
}

// placeFirstInstall appends Ze's four partitions after foreign entries (or
// drops a lone Ze boot partition and lays the run from its entry and first
// sector), writing and syncing the first-install mark before updating the GPT
// through tableCopies in five synced steps.
//
// ONIE-NOS-INTERFACE: "An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements."
func placeFirstInstall(disk Disk, j *Judgment, image io.ReaderAt, imgEntries *[4]Entry, bootTypeGUID [16]byte) (Plan, error) {
	if j.Copy != TableCopyPrimary {
		return Plan{}, fmt.Errorf("%w: first install requires a valid primary table", ErrInvalidTable)
	}
	if j.Table.entriesLBA != primaryEntriesLBA {
		return Plan{}, fmt.Errorf("%w: primary entry array is at sector %d, want sector %d", ErrUnsupportedDisk, j.Table.entriesLBA, primaryEntriesLBA)
	}
	if err := checkNoDuplicateImageGUIDs(j, imgEntries); err != nil {
		return Plan{}, err
	}
	if err := validateImagePermSuperblock(image, imgEntries[3]); err != nil {
		return Plan{}, err
	}

	baseEntry, startLBA := firstInstallOrigin(j)
	if baseEntry+3 > int(j.Table.EntryCount) {
		return Plan{}, fmt.Errorf("%w: entry array holds %d entries, cannot place 4 entries starting at %d", ErrNoRoom, j.Table.EntryCount, baseEntry)
	}
	diskLast := j.Table.DiskSectors - 1
	entrySectors := j.Table.entrySectors()
	newLastUsable := diskLast - entrySectors - 1
	var needed uint64
	for i := range 4 {
		needed += imgEntries[i].LastLBA - imgEntries[i].FirstLBA + 1
	}
	var freeSectors uint64
	if newLastUsable >= startLBA {
		freeSectors = newLastUsable - startLBA + 1
	}
	if freeSectors < needed {
		return Plan{}, &NoRoomError{
			FreeFirstLBA:  startLBA,
			FreeLastLBA:   newLastUsable,
			FreeSectors:   freeSectors,
			NeededSectors: needed,
		}
	}

	var target [4]Entry
	curLBA := startLBA
	for i := range 4 {
		length := imgEntries[i].LastLBA - imgEntries[i].FirstLBA + 1
		e := Entry{
			Number:     baseEntry + i,
			Type:       imgEntries[i].Type,
			GUID:       imgEntries[i].GUID,
			FirstLBA:   curLBA,
			LastLBA:    curLBA + length - 1,
			Attributes: imgEntries[i].Attributes,
			Name:       imgEntries[i].Name,
		}
		if i == 0 {
			e.Type = bootTypeGUID
		}
		target[i] = e
		curLBA += length
	}

	// Write and sync the first-install mark in free space (or the dropped lone
	// boot partition) before modifying the partition table.
	mark, markLBA := BuildMark(MarkFirstInstall, j.Table.DiskGUID, target[3].FirstLBA)
	if err := writeSectors(disk, markLBA, mark); err != nil {
		return Plan{}, fmt.Errorf("write first-install mark: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return Plan{}, fmt.Errorf("sync first-install mark: %w", err)
	}

	copies := copiesOf(j.Table)
	for i := range 4 {
		encodeEntry(copies.entries[(target[i].Number-1)*entryBytes:target[i].Number*entryBytes], target[i])
	}
	if err := copies.writePrimaryHeader(disk, j.Table.entriesLBA); err != nil {
		return Plan{}, fmt.Errorf("make partition table durable before append: %w", err)
	}
	copies.backupLBA = diskLast
	copies.lastUsable = newLastUsable
	if err := copies.writeBackup(disk); err != nil {
		return Plan{}, err
	}
	if err := copies.writePrimary(disk); err != nil {
		return Plan{}, err
	}
	if err := clearStaleBackupRange(disk, j.Table.AlternateLBA, diskLast, entrySectors, copies.backupEntriesLBA()); err != nil {
		return Plan{}, err
	}

	return Plan{
		PersistentAction: PersistentActionFirstInstall,
		TableWrite:       TableWriteAppend,
		PersistentEntry:  target[3].Number,
		WritePersistent:  true,
		TargetEntries:    target,
		BootGUID:         target[0].GUID,
		ImageEntries:     *imgEntries,
		HasImageEntries:  true,
	}, nil
}

func firstInstallOrigin(j *Judgment) (baseEntry int, startLBA uint64) {
	if j.Layout == LayoutLoneBoot {
		lone, _ := j.Table.Partition(j.Entry)
		return j.Entry, lone.FirstLBA
	}
	maxEntry := 0
	highestLBA := j.Table.FirstUsableLBA - 1
	for _, e := range j.Table.Entries {
		if e.Number > maxEntry {
			maxEntry = e.Number
		}
		if e.LastLBA > highestLBA {
			highestLBA = e.LastLBA
		}
	}
	return maxEntry + 1, highestLBA + 1
}

func encodeEntry(dst []byte, e Entry) {
	clear(dst)
	copy(dst[0:16], e.Type[:])
	copy(dst[16:32], e.GUID[:])
	binary.LittleEndian.PutUint64(dst[32:40], e.FirstLBA)
	binary.LittleEndian.PutUint64(dst[40:48], e.LastLBA)
	binary.LittleEndian.PutUint64(dst[48:56], e.Attributes)
	copy(dst[56:128], e.Name[:])
}

func checkNoDuplicateImageGUIDs(j *Judgment, imgEntries *[4]Entry) error {
	for _, e := range j.Table.Entries {
		if j.Layout == LayoutLoneBoot && e.Number == j.Entry {
			continue
		}
		for i := range imgEntries {
			if e.GUID == imgEntries[i].GUID {
				return fmt.Errorf("%w: entry %d carries image partition GUID %s", ErrForeignZePartition, e.Number, hex.EncodeToString(e.GUID[:]))
			}
		}
	}
	return nil
}

func parseImageEntries(image io.ReaderAt, imageBytes uint64) ([4]Entry, error) {
	var out [4]Entry
	table, err := Parse(image, imageBytes)
	if err != nil {
		return out, fmt.Errorf("%w: parse image GPT: %w", ErrInvalidImage, err)
	}
	if len(table.Entries) != 4 {
		return out, fmt.Errorf("%w: image has %d partitions, want 4", ErrInvalidImage, len(table.Entries))
	}
	for i := range 4 {
		e := table.Entries[i]
		if e.Number != i+1 {
			return out, fmt.Errorf("%w: image partition %d sits at entry %d", ErrInvalidImage, i+1, e.Number)
		}
		if !isGokrazyGUID(e.GUID) {
			return out, fmt.Errorf("%w: image partition %d does not carry a gokrazy GUID", ErrInvalidImage, i+1)
		}
		if gokrazyPart(e.GUID) != byte(i+1) {
			return out, fmt.Errorf("%w: image partition %d carries gokrazy part number %d", ErrInvalidImage, i+1, gokrazyPart(e.GUID))
		}
		if i > 0 {
			if gokrazyHost(e.GUID) != gokrazyHost(out[0].GUID) {
				return out, fmt.Errorf("%w: image partition %d host ID differs from boot partition", ErrInvalidImage, i+1)
			}
			if e.FirstLBA <= out[i-1].LastLBA {
				return out, fmt.Errorf("%w: image partitions are not in ascending order", ErrInvalidImage)
			}
		}
		out[i] = e
	}
	return out, nil
}

func validateImageBootRootArgs(image io.ReaderAt, boot Entry) (bootcode.RootArgLocations, error) {
	bootBytes := make([]byte, boot.SizeBytes())
	if _, err := image.ReadAt(bootBytes, int64(boot.OffsetBytes())); err != nil { //nolint:gosec // bounded by image size
		return bootcode.RootArgLocations{}, fmt.Errorf("%w: read image boot partition: %w", ErrInvalidImage, err)
	}
	return bootcode.FindRootArgs(bootBytes, boot.GUID)
}

func validateImagePermSuperblock(image io.ReaderAt, perm Entry) error {
	section := io.NewSectionReader(image, int64(perm.OffsetBytes()), int64(perm.SizeBytes())) //nolint:gosec // bounded by image size
	sb, err := ext4fs.ReadSuperblock(section)
	if err != nil {
		return fmt.Errorf("%w: image persistent partition: %w", ErrInvalidImage, err)
	}
	// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x400 - This filesystem supports metadata checksumming."
	if !sb.MetadataCsumFeature {
		return fmt.Errorf("%w: image persistent partition lacks metadata_csum", ErrInvalidImage)
	}
	return nil
}

func checkSameBootAndRootSizes(run, img *[4]Entry) error {
	for i := range 3 {
		if run[i].SizeBytes() != img[i].SizeBytes() {
			return fmt.Errorf("%w: partition %d size %d differs from run size %d", ErrInvalidImage, i+1, img[i].SizeBytes(), run[i].SizeBytes())
		}
	}
	return nil
}

func checkFitsRunEntries(run, img *[4]Entry) error {
	if err := checkSameBootAndRootSizes(run, img); err != nil {
		return err
	}
	if img[3].SizeBytes() > run[3].SizeBytes() {
		return fmt.Errorf("%w: persistent partition size %d exceeds run size %d", ErrInvalidImage, img[3].SizeBytes(), run[3].SizeBytes())
	}
	return nil
}

// Perform reads image once in order, validates its header and boot root
// argument before the first write, writes the plan's partitions (holding the
// persistent superblock sector until after a sync), drains image to EOF, and
// returns the image's first 440 bytes of MBR boot code. It never writes sector 0.
func Perform(plan *Plan, disk Disk, image io.Reader) ([]byte, error) {
	head := make([]byte, imageHeadSectors*SectorBytes)
	if _, err := io.ReadFull(image, head); err != nil {
		return nil, fmt.Errorf("%w: read image header: %w", ErrInvalidImage, err)
	}
	if len(head) < bootcode.CodeBytes {
		return nil, fmt.Errorf("%w: image header shorter than MBR boot code", ErrInvalidImage)
	}
	altLBA := binary.LittleEndian.Uint64(head[SectorBytes+32 : SectorBytes+40])
	imgBytes := (altLBA + 1) * SectorBytes
	imgEntries, err := parseImageEntries(bytes.NewReader(head), imgBytes)
	if err != nil {
		return nil, err
	}
	if plan.HasImageEntries {
		for i := range 4 {
			if imgEntries[i].FirstLBA != plan.ImageEntries[i].FirstLBA {
				return nil, fmt.Errorf("%w: image stream table differs from planned table at partition %d", ErrInvalidImage, i+1)
			}
			if imgEntries[i].LastLBA != plan.ImageEntries[i].LastLBA {
				return nil, fmt.Errorf("%w: image stream table differs from planned table at partition %d", ErrInvalidImage, i+1)
			}
		}
	} else if err := checkSameBootAndRootSizes(&plan.TargetEntries, &imgEntries); err != nil {
		return nil, err
	}

	mbrCode := bytes.Clone(head[:bootcode.CodeBytes])
	pos := int64(len(head))

	// Read and skip any gap before the boot partition, then buffer boot whole.
	pos, err = discardTo(image, pos, int64(imgEntries[0].OffsetBytes())) //nolint:gosec // bounded by image size
	if err != nil {
		return nil, err
	}
	bootBuf := make([]byte, imgEntries[0].SizeBytes())
	if _, err := io.ReadFull(image, bootBuf); err != nil {
		return nil, fmt.Errorf("%w: read boot partition from stream: %w", ErrInvalidImage, err)
	}
	pos += int64(len(bootBuf))

	locs, err := bootcode.FindRootArgs(bootBuf, imgEntries[0].GUID)
	if err != nil {
		return nil, err
	}
	newID := bootcode.FormatGPTPartUUID(plan.BootGUID)
	copy(bootBuf[locs.Cmdline.Offset:locs.Cmdline.Offset+locs.Cmdline.Length], newID)
	copy(bootBuf[locs.LoaderEntry.Offset:locs.LoaderEntry.Offset+locs.LoaderEntry.Length], newID)

	// Steps 1 and 2 are complete; no further stream validation refusal occurs.
	if plan.WriteReformatMark {
		if err := writeSectors(disk, plan.ReformatMarkLBA, plan.ReformatMark); err != nil {
			return nil, fmt.Errorf("write reformat mark: %w", err)
		}
		if err := disk.Sync(); err != nil {
			return nil, fmt.Errorf("sync reformat mark: %w", err)
		}
	}

	if _, err := disk.WriteAt(bootBuf, int64(plan.TargetEntries[0].OffsetBytes())); err != nil { //nolint:gosec // bounded by disk size
		return nil, fmt.Errorf("write boot partition: %w", err)
	}

	buf := make([]byte, streamCopyBufLen)
	for i := 1; i <= 2; i++ {
		pos, err = discardTo(image, pos, int64(imgEntries[i].OffsetBytes())) //nolint:gosec // bounded by image size
		if err != nil {
			return nil, err
		}
		if err := copyStreamRange(image, disk, buf, int64(plan.TargetEntries[i].OffsetBytes()), int64(imgEntries[i].SizeBytes())); err != nil { //nolint:gosec // bounded by disk size
			return nil, fmt.Errorf("write partition %d: %w", i+1, err)
		}
		pos += int64(imgEntries[i].SizeBytes()) //nolint:gosec // bounded by image size
	}

	_, err = discardTo(image, pos, int64(imgEntries[3].OffsetBytes())) //nolint:gosec // bounded by image size
	if err != nil {
		return nil, err
	}

	var heldSBSector []byte
	if plan.WritePersistent {
		const sbStartOff = permSuperblockSector * SectorBytes
		permOff := int64(plan.TargetEntries[3].OffsetBytes()) //nolint:gosec // bounded by disk size
		permSize := int64(imgEntries[3].SizeBytes())          //nolint:gosec // bounded by image size
		if permSize < sbStartOff+SectorBytes {
			return nil, fmt.Errorf("%w: persistent partition smaller than superblock sector", ErrInvalidImage)
		}
		if err := copyStreamRange(image, disk, buf, permOff, sbStartOff); err != nil {
			return nil, fmt.Errorf("write persistent prefix: %w", err)
		}
		heldSBSector = make([]byte, SectorBytes)
		if _, err := io.ReadFull(image, heldSBSector); err != nil {
			return nil, fmt.Errorf("hold persistent superblock sector: %w", err)
		}
		tailOff := int64(sbStartOff + SectorBytes)
		if err := copyStreamRange(image, disk, buf, permOff+tailOff, permSize-tailOff); err != nil {
			return nil, fmt.Errorf("write persistent tail: %w", err)
		}
	} else {
		if _, err := io.CopyN(io.Discard, image, int64(imgEntries[3].SizeBytes())); err != nil { //nolint:gosec // bounded by image size
			return nil, fmt.Errorf("discard persistent partition: %w", err)
		}
	}

	if _, err := io.Copy(io.Discard, image); err != nil {
		return nil, fmt.Errorf("drain image stream: %w", err)
	}
	if err := disk.Sync(); err != nil {
		return nil, fmt.Errorf("sync before final superblock write: %w", err)
	}
	if plan.WritePersistent {
		sbOff := int64(plan.TargetEntries[3].OffsetBytes()) + permSuperblockSector*SectorBytes //nolint:gosec // bounded by disk size
		if _, err := disk.WriteAt(heldSBSector, sbOff); err != nil {
			return nil, fmt.Errorf("write persistent superblock sector: %w", err)
		}
		if err := disk.Sync(); err != nil {
			return nil, fmt.Errorf("sync after final superblock write: %w", err)
		}
	}
	return mbrCode, nil
}

func discardTo(r io.Reader, cur, target int64) (int64, error) {
	if target < cur {
		return cur, fmt.Errorf("%w: image stream offset %d precedes current position %d", ErrInvalidImage, target, cur)
	}
	if target == cur {
		return cur, nil
	}
	if _, err := io.CopyN(io.Discard, r, target-cur); err != nil {
		return cur, fmt.Errorf("%w: skip image gap: %w", ErrInvalidImage, err)
	}
	return target, nil
}

func copyStreamRange(r io.Reader, dst io.WriterAt, buf []byte, dstOff, length int64) error {
	var written int64
	for written < length {
		want := min(int64(len(buf)), length-written)
		n, err := io.ReadFull(r, buf[:want])
		if err != nil {
			return err
		}
		if _, err := dst.WriteAt(buf[:n], dstOff+written); err != nil {
			return err
		}
		written += int64(n)
	}
	return nil
}
