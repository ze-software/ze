// Design: docs/architecture/appliance/builder.md -- root partition size verification for VPP-bundled appliance images.

package appliance

import (
	"encoding/binary"
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	rootAPartitionNumber    = 2
	squashfsBytesUsedOffset = 40
)

// MeasureRootSquashfsBytes reads the SquashFS root-A partition bytes_used field
// and the GPT root-A partition capacity in bytes.
func MeasureRootSquashfsBytes(imgPath string) (usedBytes, partBytes uint64, err error) {
	file, err := os.Open(imgPath) //nolint:gosec // G304: generated image path controlled by appliance builder or test harness
	if err != nil {
		return 0, 0, fmt.Errorf("open image %s: %w", imgPath, err)
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return 0, 0, fmt.Errorf("stat image %s: %w", imgPath, err)
	}
	if info.Size() < 0 {
		return 0, 0, fmt.Errorf("stat image %s: negative size", imgPath)
	}
	table, err := gptdisk.Parse(file, uint64(info.Size()))
	if err != nil {
		return 0, 0, fmt.Errorf("parse GPT in %s: %w", imgPath, err)
	}
	rootPart, ok := table.Partition(rootAPartitionNumber)
	if !ok {
		return 0, 0, fmt.Errorf("GPT partition %d (root-A) missing in %s", rootAPartitionNumber, imgPath)
	}
	partBytes = rootPart.SizeBytes()
	offset := int64(rootPart.OffsetBytes()) //nolint:gosec // bounded by image size
	sb := make([]byte, gptdisk.SectorBytes)
	if _, err := file.ReadAt(sb, offset); err != nil {
		return 0, 0, fmt.Errorf("read squashfs superblock at offset %d: %w", offset, err)
	}
	if binary.LittleEndian.Uint32(sb[:4]) != squashfsMagic {
		return 0, 0, fmt.Errorf("partition %d at offset %d lacks squashfs magic", rootAPartitionNumber, offset)
	}
	usedBytes = binary.LittleEndian.Uint64(sb[squashfsBytesUsedOffset : squashfsBytesUsedOffset+8])
	return usedBytes, partBytes, nil
}

// ValidateRootSize refuses a root filesystem whose SquashFS payload exceeds its
// GPT partition capacity, naming both measured byte counts.
func ValidateRootSize(usedBytes, partBytes uint64, imgPath string) error {
	if usedBytes <= partBytes {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("appliance root filesystem (").Uint(usedBytes).
		Str(" bytes) exceeds root partition (").Uint(partBytes).
		Str(" bytes) in ").Str(imgPath)
	return opererr.New(
		problem.String(),
		"an oversized SquashFS root overruns partition A in the gokrazy disk image",
		"reduce the placed VPP bundle or package payload so the root filesystem fits the partition",
	)
}

// CheckApplianceRootSize verifies that the SquashFS root in imgPath fits in its
// root-A GPT partition.
func CheckApplianceRootSize(imgPath string) error {
	usedBytes, partBytes, err := MeasureRootSquashfsBytes(imgPath)
	if err != nil {
		return err
	}
	return ValidateRootSize(usedBytes, partBytes, imgPath)
}
