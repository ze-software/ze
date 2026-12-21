// Design: docs/architecture/appliance/docker-host.md -- /perm formatted from the shared appliance format
// Related: build.go -- the build that formats the image gok wrote

package dockerhost

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/permformat"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// sparseCopyChunkBytes bounds the copy buffer and defines the granularity at
// which all-zero runs stay sparse holes in the destination image.
const sparseCopyChunkBytes = 1 << 20

// linuxDataTypeGUID is the GPT type of a Linux file system partition, in the
// mixed-endian order it is stored on disk (0FC63DAF-8483-4772-8E79-3D69D8477DE4).
var linuxDataTypeGUID = []byte{0xaf, 0x3d, 0xc6, 0x0f, 0x83, 0x84, 0x72, 0x47, 0x8e, 0x79, 0x3d, 0x69, 0xd8, 0x47, 0x7d, 0xe4}

// lookupE2FSTool resolves an e2fsprogs tool path; tests override it because
// ResolveE2FSTool checks system sbin directories before PATH.
var lookupE2FSTool = appliance.ResolveE2FSTool

// partitionSpan is a partition's place in an image, in bytes.
type partitionSpan struct {
	offset int64
	size   int64
}

// formatPerm formats the image's /perm partition using the shared appliance
// persistent-partition format (internal/appliance/permformat) on every build.
// It runs mkfs.ext4, tune2fs, the Go superblock check, and the required e2fsck
// structural check on a sparse temporary file (tune2fs has no offset option),
// then copies only non-zero chunks into the image at the partition offset read
// from its GPT so sparse holes remain unallocated.
func formatPerm(image string) error {
	span, err := permPartition(image)
	if err != nil {
		return err
	}
	blockCount := span.size / permformat.BlockSize
	if blockCount <= 0 {
		return fmt.Errorf("/perm in %s has size %d bytes, smaller than one %d-byte block", image, span.size, permformat.BlockSize)
	}
	// gok sizes partition 4 to the last usable sector before the 33-sector
	// backup GPT, so the trailing sectors need not fill a whole 4096-byte
	// block. Round down to whole blocks, matching injectZeFS.
	fsSize := blockCount * permformat.BlockSize
	mkfs, err := findE2fsTool(permformat.FormatTool)
	if err != nil {
		return err
	}
	tune2fs, err := findE2fsTool(permformat.QuotaTool)
	if err != nil {
		return err
	}
	e2fsck, err := findE2fsTool(permformat.CheckTool)
	if err != nil {
		return err
	}

	tmpPath := image + ".perm.tmp"
	if err := createSparseFile(tmpPath, fsSize); err != nil {
		return fmt.Errorf("create temporary /perm file %s: %w", tmpPath, err)
	}
	defer os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup of build temp file

	var tb textbuf.Buffer
	blocks := tb.Int(blockCount).String()
	mkfsArgs := append(permformat.FormatArgs(), tmpPath, blocks)
	if output, err := exec.Command(mkfs, mkfsArgs...).CombinedOutput(); err != nil { //nolint:gosec,noctx // local formatter over the build's own image
		return fmt.Errorf("%s over /perm in %s failed: %w: %s", mkfs, image, err, bytes.TrimSpace(output))
	}
	quotaArgs := append(permformat.QuotaStepArgs(), tmpPath)
	if output, err := exec.Command(tune2fs, quotaArgs...).CombinedOutput(); err != nil { //nolint:gosec,noctx // local formatter over the build's own image
		return fmt.Errorf("%s over /perm in %s failed: %w: %s", tune2fs, image, err, bytes.TrimSpace(output))
	}
	if err := verifyPermSuperblock(tmpPath); err != nil {
		return fmt.Errorf("verify /perm superblock in %s: %w", image, err)
	}
	if output, err := exec.Command(e2fsck, "-f", "-n", tmpPath).CombinedOutput(); err != nil { //nolint:gosec,noctx // local checker over the build's own image
		return fmt.Errorf("%s over /perm in %s failed: %w: %s", e2fsck, image, err, bytes.TrimSpace(output))
	}
	if err := copySparseAt(tmpPath, image, span.offset, fsSize); err != nil {
		return fmt.Errorf("copy /perm into %s at offset %d: %w", image, span.offset, err)
	}
	return nil
}

// findE2fsTool answers the path to an e2fsprogs tool, found where
// `ze appliance build` finds it: Homebrew keeps e2fsprogs keg-only, so it is
// not on PATH on a Mac.
func findE2fsTool(name string) (string, error) {
	if path := lookupE2FSTool(name); path != "" {
		return path, nil
	}
	return "", fmt.Errorf("%s is not installed, and the image's /perm needs e2fsprogs 1.43 or later. "+
		"Fix: brew install e2fsprogs (macOS) or install e2fsprogs (Linux)", name)
}

// permPartition reads the GPT through the shared parse and answers partition
// 4, refusing an image whose fourth entry is not a Linux file system
// partition: that rule is the lab image's own.
func permPartition(image string) (partitionSpan, error) {
	file, err := os.Open(image) //nolint:gosec // the image this build wrote
	if err != nil {
		return partitionSpan{}, fmt.Errorf("open %s: %w", image, err)
	}
	defer file.Close() //nolint:errcheck // read-only
	info, err := file.Stat()
	if err != nil {
		return partitionSpan{}, fmt.Errorf("stat %s: %w", image, err)
	}
	if info.Size() < 0 {
		return partitionSpan{}, fmt.Errorf("%s reports a negative size", image)
	}
	table, err := gptdisk.Parse(file, uint64(info.Size()))
	if err != nil {
		return partitionSpan{}, fmt.Errorf("%s has no partition table /perm can be found in: %w", image, err)
	}
	entry, ok := table.Partition(gptdisk.PersistentPartition)
	if !ok {
		return partitionSpan{}, fmt.Errorf("%s's GPT has no partition %d, gokrazy's /perm", image, gptdisk.PersistentPartition)
	}
	if !bytes.Equal(entry.Type[:], linuxDataTypeGUID) {
		return partitionSpan{}, fmt.Errorf("partition %d of %s is not a Linux file system partition, so it is not gokrazy's /perm", gptdisk.PersistentPartition, image)
	}
	return partitionSpan{offset: int64(entry.OffsetBytes()), size: int64(entry.SizeBytes())}, nil //nolint:gosec // bounded by the image's size, which fits int64
}

// createSparseFile creates path with mode 0600 and truncates it to size bytes.
// On failure after creating the file, it removes path so no temporary file leaks.
func createSparseFile(path string, size int64) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600) //nolint:gosec // build-controlled temporary file
	if err != nil {
		return err
	}
	if err := file.Truncate(size); err != nil {
		file.Close()        //nolint:errcheck,gosec // the truncate error is the one reported
		_ = os.Remove(path) //nolint:errcheck // best-effort cleanup of failed temp file
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path) //nolint:errcheck // best-effort cleanup of failed temp file
		return err
	}
	return nil
}

// verifyPermSuperblock reads the ext4 superblock at the start of path and
// checks it against permformat.
func verifyPermSuperblock(path string) error {
	file, err := os.Open(path) //nolint:gosec // temporary file created by formatPerm
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // read-only
	sb, err := ext4fs.ReadSuperblock(file)
	if err != nil {
		return err
	}
	return permformat.VerifySuperblock(sb)
}

// copySparseAt writes only non-zero chunks of srcPath into dstPath starting at
// dstOffset, keeping all-zero runs as sparse holes in dstPath.
// Caller MUST pass a zeroed (freshly allocated sparse) destination span: zero
// chunks in srcPath are skipped rather than overwriting non-zero destination bytes.
func copySparseAt(srcPath, dstPath string, dstOffset, expectedSize int64) error {
	src, err := os.Open(srcPath) //nolint:gosec // temporary file created by formatPerm
	if err != nil {
		return fmt.Errorf("open %s: %w", srcPath, err)
	}
	defer src.Close() //nolint:errcheck // read-only
	srcInfo, err := src.Stat()
	if err != nil {
		return fmt.Errorf("stat %s: %w", srcPath, err)
	}
	if srcInfo.Size() != expectedSize {
		return fmt.Errorf("%s has size %d bytes, want %d", srcPath, srcInfo.Size(), expectedSize)
	}

	dst, err := os.OpenFile(dstPath, os.O_WRONLY, 0) //nolint:gosec // the image this build wrote
	if err != nil {
		return fmt.Errorf("open %s: %w", dstPath, err)
	}
	closed := false
	defer func() {
		if !closed {
			dst.Close() //nolint:errcheck // cleanup on error path
		}
	}()
	dstInfo, err := dst.Stat()
	if err != nil {
		return fmt.Errorf("stat %s: %w", dstPath, err)
	}
	if dstOffset < 0 {
		return fmt.Errorf("destination offset %d is negative", dstOffset)
	}
	if expectedSize > dstInfo.Size()-dstOffset {
		return fmt.Errorf("%s has size %d bytes, smaller than partition end", dstPath, dstInfo.Size())
	}

	buf := make([]byte, sparseCopyChunkBytes)
	var offset int64
	for offset < expectedSize {
		chunkLen := int(min(int64(len(buf)), expectedSize-offset))
		chunk := buf[:chunkLen]
		if _, err := io.ReadFull(src, chunk); err != nil {
			return fmt.Errorf("read %s at offset %d: %w", srcPath, offset, err)
		}
		if bytesAllZero(chunk) {
			offset += int64(chunkLen)
			continue
		}
		if _, err := dst.WriteAt(chunk, dstOffset+offset); err != nil {
			return fmt.Errorf("write %s at offset %d: %w", dstPath, dstOffset+offset, err)
		}
		offset += int64(chunkLen)
	}
	closed = true
	return dst.Close()
}

// bytesAllZero answers whether every byte in chunk is zero.
func bytesAllZero(chunk []byte) bool {
	for _, b := range chunk {
		if b != 0 {
			return false
		}
	}
	return true
}
