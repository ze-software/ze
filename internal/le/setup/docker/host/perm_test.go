package dockerhost

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/permformat"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

// sectorBytes is the logical sector gok writes the GPT with.
const sectorBytes = gptfixture.SectorBytes

// permFirstLBA is the first sector of the fourth partition writeGPTImage writes.
const permFirstLBA = 2048

// writeGPTImage writes a sparse image with a valid GPT of four partitions,
// the fourth of type permType from permFirstLBA to lastLBA, and the backup copy
// after it, as gok lays the image out.
func writeGPTImage(t *testing.T, lastLBA uint64, permType []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "image.img")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only test file
	layout := gptfixture.Layout{EntryCount: 128, FirstUsable: 34, Partitions: []gptfixture.Partition{
		{Type: gptfixture.TypeEFISystem, First: 40, Last: 47},
		{Type: gptfixture.TypeLinuxRootAMD64, First: 48, Last: 55},
		{Type: gptfixture.TypeLinuxFilesystem, First: 56, Last: 63},
		{First: permFirstLBA, Last: lastLBA},
	}}
	copy(layout.Partitions[3].Type[:], permType)
	// The last usable sector is lastLBA, then 32 sectors of backup entries
	// and the backup header.
	layout.DiskSectors = lastLBA + 1 + 32 + 1
	if err := file.Truncate(int64(layout.DiskSectors * sectorBytes)); err != nil { //nolint:gosec // a small test image
		t.Fatal(err)
	}
	if err := layout.Write(file); err != nil {
		t.Fatal(err)
	}
	return path
}

// VALIDATES: /perm's offset and size are read from the image's GPT entry 4,
// and non-Linux-filesystem or unused fourth entries are refused.
// PREVENTS: formatting at a constant offset that a changed layout moves,
// which would overwrite the root file system.
func TestPermPartitionIsReadFromTheGPT(t *testing.T) {
	image := writeGPTImage(t, 4095, linuxDataTypeGUID)
	span, err := permPartition(image)
	if err != nil {
		t.Fatalf("permPartition: %v", err)
	}
	if span.offset != 2048*sectorBytes || span.size != 2048*sectorBytes {
		t.Fatalf("span %+v, want offset %d size %d", span, 2048*sectorBytes, 2048*sectorBytes)
	}

	// A used fourth entry of another type reaches permPartition's own type
	// rule; an all-zero type is an unused entry, so partition 4 is absent.
	other := writeGPTImage(t, 4095, gptfixture.TypeLinuxRootAMD64[:])
	if _, err := permPartition(other); err == nil || !strings.Contains(err.Error(), "is not a Linux file system partition") {
		t.Errorf("permPartition on a fourth partition that is not a Linux file system = %v, want the type refusal", err)
	}
	unused := writeGPTImage(t, 4095, make([]byte, 16))
	if _, err := permPartition(unused); err == nil || !strings.Contains(err.Error(), "has no partition 4") {
		t.Errorf("permPartition on an unused fourth entry = %v, want the missing-partition refusal", err)
	}
}

// permPartitionSectors is 256 MiB in 512-byte sectors: mke2fs refuses a
// filesystem whose free space is under twice the 64 MiB journal.
const permPartitionSectors = (256 << 20) / sectorBytes

// requireHostE2fsTools resolves mkfs.ext4, tune2fs, and e2fsck on the build
// host and fails the test when any is absent.
func requireHostE2fsTools(t *testing.T) (mkfs, tune2fs, e2fsck string) {
	t.Helper()
	mkfs = appliance.ResolveE2FSTool(permformat.FormatTool)
	tune2fs = appliance.ResolveE2FSTool(permformat.QuotaTool)
	e2fsck = appliance.ResolveE2FSTool(permformat.CheckTool)
	if mkfs == "" || tune2fs == "" || e2fsck == "" {
		t.Fatalf("host e2fsprogs tools required: %s=%q %s=%q %s=%q",
			permformat.FormatTool, mkfs, permformat.QuotaTool, tune2fs, permformat.CheckTool, e2fsck)
	}
	return mkfs, tune2fs, e2fsck
}

// readPartitionSuperblock opens image at span.offset and reads its ext4
// superblock.
func readPartitionSuperblock(t *testing.T, image string, span partitionSpan) ext4fs.Superblock {
	t.Helper()
	file, err := os.Open(image)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only
	sr := io.NewSectionReader(file, span.offset, span.size)
	sb, err := ext4fs.ReadSuperblock(sr)
	if err != nil {
		t.Fatalf("ext4fs.ReadSuperblock at offset %d: %v", span.offset, err)
	}
	return sb
}

// TestFormatPermGivesTheApplianceFormat formats a sparse GPT image with
// gokrazy's four partitions and checks both the resulting superblock and the
// image's allocated disk usage.
//
// VALIDATES: spec D-4, A-12: formatPerm produces the shared permformat
// layout on partition 4 while keeping all-zero runs sparse.
// PREVENTS: the docker-host guest getting a host-default ext4 partition or a
// sparse copy expanding to fill the partition size on disk.
func TestFormatPermGivesTheApplianceFormat(t *testing.T) {
	requireHostE2fsTools(t)
	image := writeGPTImage(t, 2048+permPartitionSectors-1, linuxDataTypeGUID)
	span, err := permPartition(image)
	if err != nil {
		t.Fatalf("permPartition: %v", err)
	}
	if err := formatPerm(image); err != nil {
		t.Fatalf("formatPerm: %v", err)
	}
	sb := readPartitionSuperblock(t, image, span)
	if err := permformat.VerifySuperblock(sb); err != nil {
		t.Fatalf("VerifySuperblock: %v", err)
	}
	info, err := os.Stat(image)
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat.Sys() returned %T, want *syscall.Stat_t", info.Sys())
	}
	allocatedBytes := stat.Blocks * 512
	if allocatedBytes <= 0 {
		t.Fatalf("allocated bytes = %d, want > 0", allocatedBytes)
	}
	if allocatedBytes >= span.size/2 {
		t.Fatalf("sparse image allocated %d bytes for a %d-byte partition, want < %d", allocatedBytes, span.size, span.size/2)
	}
}

// TestFormatPermFormatsAnAlreadyFormattedPartition places a plain ext4
// filesystem without metadata_csum or prjquota in partition 4 and confirms
// formatPerm reformats it to satisfy permformat.VerifySuperblock.
//
// VALIDATES: spec S1, D-4: formatPerm always formats partition 4 rather than
// skipping when an ext4 magic number is already present.
// PREVENTS: an older or plain ext4 filesystem surviving in the lab image.
func TestFormatPermFormatsAnAlreadyFormattedPartition(t *testing.T) {
	mkfs, _, _ := requireHostE2fsTools(t)
	image := writeGPTImage(t, 2048+permPartitionSectors-1, linuxDataTypeGUID)
	span, err := permPartition(image)
	if err != nil {
		t.Fatalf("permPartition: %v", err)
	}
	var offsetBuf, blocksBuf textbuf.Buffer
	offsetOpt := offsetBuf.Str("offset=").Int(span.offset).String()
	blocksArg := blocksBuf.Int(span.size / permformat.BlockSize).String()
	//nolint:gosec,noctx // local test fixture creation with resolved host mkfs.ext4
	if out, err := exec.Command(mkfs, "-q", "-F", "-t", "ext4", "-b", "4096", "-E", offsetOpt, "-O", "none,has_journal,extent", image, blocksArg).CombinedOutput(); err != nil {
		t.Fatalf("create plain ext4 fixture: %v: %s", err, out)
	}
	before := readPartitionSuperblock(t, image, span)
	if err := permformat.VerifySuperblock(before); err == nil {
		t.Fatal("plain ext4 fixture unexpectedly passed permformat.VerifySuperblock before formatPerm")
	}
	if err := formatPerm(image); err != nil {
		t.Fatalf("formatPerm: %v", err)
	}
	after := readPartitionSuperblock(t, image, span)
	if err := permformat.VerifySuperblock(after); err != nil {
		t.Fatalf("VerifySuperblock after reformat: %v", err)
	}
}

// TestFormatPermRefusesAResultWithoutAProperty stubs mkfs.ext4 to omit
// metadata_csum and verifies formatPerm refuses the result naming the missing
// property.
//
// VALIDATES: spec AC-1 / Critical Review: formatPerm rejects a formatted
// partition whose superblock lacks any required permformat property.
// PREVENTS: silently shipping a docker-host image missing metadata checksums
// or quota features.
func TestFormatPermRefusesAResultWithoutAProperty(t *testing.T) {
	realMkfs, realTune2fs, realE2fsck := requireHostE2fsTools(t)
	stubPath := filepath.Join(t.TempDir(), "mkfs-no-csum.sh")
	script := "#!/bin/sh\n" +
		"set -eu\n" +
		"prev=\"\"\n" +
		"last=\"\"\n" +
		"for arg in \"$@\"; do\n" +
		"  prev=\"$last\"\n" +
		"  last=\"$arg\"\n" +
		"done\n" +
		"exec '" + strings.ReplaceAll(realMkfs, "'", "'\\''") + "' -q -F -t ext4 -b 4096 -I 256 -i 16384 -J size=64 " +
		"-O none,has_journal,extent,huge_file,flex_bg,64bit,dir_nlink,extra_isize,resize_inode,sparse_super,large_file,filetype,dir_index,ext_attr,project " +
		"\"$prev\" \"$last\"\n"
	if err := os.WriteFile(stubPath, []byte(script), 0o700); err != nil { //nolint:gosec // executable test stub in TempDir
		t.Fatal(err)
	}
	prevLookup := lookupE2FSTool
	t.Cleanup(func() { lookupE2FSTool = prevLookup })
	lookupE2FSTool = func(name string) string {
		switch name {
		case permformat.FormatTool:
			return stubPath
		case permformat.QuotaTool:
			return realTune2fs
		case permformat.CheckTool:
			return realE2fsck
		default:
			return ""
		}
	}

	image := writeGPTImage(t, 2048+permPartitionSectors-1, linuxDataTypeGUID)
	err := formatPerm(image)
	if err == nil {
		t.Fatal("formatPerm succeeded with a stub mkfs.ext4 that omits metadata_csum")
	}
	if !strings.Contains(err.Error(), "metadata_csum") {
		t.Fatalf("formatPerm error %q does not name missing property metadata_csum", err.Error())
	}
}

// TestFormatPermRefusesAHostWithoutE2fsck verifies formatPerm fails naming
// e2fsck when e2fsck cannot be resolved on the host.
//
// VALIDATES: spec C-6: the structural check is required for the docker-host
// image and a missing e2fsck fails the build naming the tool.
// PREVENTS: an unchecked lab image entering the docker-host cache when e2fsck
// is absent.
func TestFormatPermRefusesAHostWithoutE2fsck(t *testing.T) {
	prevLookup := lookupE2FSTool
	t.Cleanup(func() { lookupE2FSTool = prevLookup })
	lookupE2FSTool = func(name string) string {
		if name == permformat.CheckTool {
			return ""
		}
		return "/nonexistent/" + name
	}

	image := writeGPTImage(t, 2048+permPartitionSectors-1, linuxDataTypeGUID)
	err := formatPerm(image)
	if err == nil {
		t.Fatal("formatPerm succeeded without e2fsck")
	}
	if !strings.Contains(err.Error(), permformat.CheckTool) {
		t.Fatalf("formatPerm error %q does not name %s", err.Error(), permformat.CheckTool)
	}
}

// TestFormatPermRoundsDownTrailingSectors verifies formatPerm rounds a
// partition ending on a non-4096-byte sector boundary down to whole blocks,
// matching gok's 33-sector backup GPT layout.
//
// VALIDATES: ./le setup docker host build formats a real 64 GiB gok image
// whose partition 4 ends 3072 bytes past a 4096-byte block boundary.
// PREVENTS: docker-host image builds failing on sector-aligned partition 4.
func TestFormatPermRoundsDownTrailingSectors(t *testing.T) {
	requireHostE2fsTools(t)
	// Add 6 trailing 512-byte sectors (3072 bytes), matching gok's backup GPT offset.
	image := writeGPTImage(t, 2048+permPartitionSectors-1+6, linuxDataTypeGUID)
	if err := formatPerm(image); err != nil {
		t.Fatalf("formatPerm failed on trailing sectors: %v", err)
	}
	span, err := permPartition(image)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(image) //nolint:gosec // test image in TempDir
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only
	sb, err := ext4fs.ReadSuperblock(io.NewSectionReader(file, span.offset, span.size))
	if err != nil {
		t.Fatalf("read superblock: %v", err)
	}
	if err := permformat.VerifySuperblock(sb); err != nil {
		t.Fatalf("VerifySuperblock failed: %v", err)
	}
	if want := uint64(permPartitionSectors * 512 / permformat.BlockSize); sb.BlockCount != want {
		t.Fatalf("BlockCount = %d, want %d", sb.BlockCount, want)
	}
}
