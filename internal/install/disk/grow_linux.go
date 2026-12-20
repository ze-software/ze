// Design: docs/architecture/appliance/on-device-installer.md -- the installer's calls into the growth leaves
// Related: system.go -- growPermTable and growPermFS, the seams this file fills
// Related: run.go -- where an install runs the two growth steps

//go:build linux

package disk

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
)

func init() {
	growPermTable = sysGrowPermTable
	growPermFS = sysGrowPermFS
}

// sysGrowPermTable reads the size and logical sector size of disk and extends
// its persistent partition entry to the end of the disk through gptdisk.Grow.
func sysGrowPermTable(disk string) (resultErr error) {
	diskBytes, err := blkSizeBytes(disk)
	if err != nil {
		return fmt.Errorf("read disk size of %s: %w", disk, err)
	}
	sectorBytes, err := blkSectorBytes(disk)
	if err != nil {
		return fmt.Errorf("read sector size of %s: %w", disk, err)
	}
	// #nosec G304 -- disk is selected by the installer's target-disk validation.
	file, err := os.OpenFile(filepath.Clean(disk), os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open %s to grow its partition table: %w", disk, err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close %s: %w", disk, cerr))
		}
	}()
	growth, err := gptdisk.Grow(file, gptdisk.Geometry{
		DiskBytes:   diskBytes,
		SectorBytes: sectorBytes,
	}, gptdisk.PersistentPartition)
	if err != nil {
		return fmt.Errorf("grow partition table of %s: %w", disk, err)
	}
	if !growth.Written {
		slog.Info("persistent storage already uses the whole disk", "disk", disk, "bytes", growth.PartitionBytesAfter)
		return nil
	}
	slog.Info("persistent partition table extended",
		"disk", disk,
		"before-bytes", growth.PartitionBytesBefore,
		"after-bytes", growth.PartitionBytesAfter,
	)
	return nil
}

// sysGrowPermFS reads the size and ext4 superblock of partition and grows the
// filesystem mounted on mountPoint to fill the partition through ext4fs.Resize.
func sysGrowPermFS(mountPoint, partition string) error {
	partBytes, err := blkSizeBytes(partition)
	if err != nil {
		return fmt.Errorf("read partition size of %s: %w", partition, err)
	}
	// #nosec G304 -- partition is derived from the installer's validated target disk.
	file, err := os.Open(filepath.Clean(partition))
	if err != nil {
		return fmt.Errorf("open %s to read its ext4 superblock: %w", partition, err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			slog.Warn("close partition device failed", "partition", partition, "error", cerr)
		}
	}()
	sb, err := ext4fs.ReadSuperblock(file)
	if err != nil {
		return fmt.Errorf("read ext4 superblock of %s: %w", partition, err)
	}
	if sb.BlockSize == 0 {
		return fmt.Errorf("read ext4 superblock of %s: block size is zero", partition)
	}
	targetBlocks := partBytes / uint64(sb.BlockSize)
	if targetBlocks <= sb.BlockCount {
		slog.Info("persistent filesystem already fills its partition", "partition", partition, "blocks", sb.BlockCount)
		return nil
	}
	if err := ext4fs.Resize(mountPoint, targetBlocks); err != nil {
		return fmt.Errorf("resize ext4 filesystem of %s mounted on %s: %w", partition, mountPoint, err)
	}
	slog.Info("persistent filesystem grown",
		"partition", partition,
		"before-blocks", sb.BlockCount,
		"after-blocks", targetBlocks,
	)
	return nil
}
