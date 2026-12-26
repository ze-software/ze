// Design: docs/architecture/host/inventory.md -- request system storage grow
// Related: storage_grow_other.go -- the refusal on a system that is not Linux

//go:build linux

package cmd

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
)

var (
	storageGrowLog            = slogutil.Logger("host.cmd")
	storageGrowDetectPlatform = host.DetectPlatform
	storageGrowResolveMount   = host.ResolvePersistentMount
	storageGrowOpenDisk       = func(path string) (*os.File, error) {
		return os.OpenFile(filepath.Clean(path), os.O_RDWR, 0) //nolint:gosec // path comes from host.ResolvePersistentMount sysfs resolution
	}
	storageGrowOpenPart = func(path string) (*os.File, error) {
		return os.Open(filepath.Clean(path)) //nolint:gosec // path comes from host.ResolvePersistentMount sysfs resolution
	}
	storageGrowTable      = gptdisk.Grow
	storageGrowKernelPart = gptdisk.ResizeInKernel
	storageGrowReadSB     = ext4fs.ReadSuperblock
	storageGrowResizeFS   = ext4fs.Resize
)

type storageGrowResult struct {
	Changed               bool   `json:"changed"`
	Message               string `json:"message"`
	Device                string `json:"device"`
	DiskBytes             uint64 `json:"disk-bytes"`
	PartitionBytesBefore  uint64 `json:"partition-bytes-before"`
	PartitionBytesAfter   uint64 `json:"partition-bytes-after"`
	FilesystemBytesBefore uint64 `json:"filesystem-bytes-before"`
	FilesystemBytesAfter  uint64 `json:"filesystem-bytes-after"`
	DurationMS            int64  `json:"duration-ms"`
}

func registerStorageGrow() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-host:request-system-storage-grow",
			Handler:    handleStorageGrow,
		},
	)
}

func refuseStorageGrowNotAppliance() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"cannot grow the persistent storage: this system is not a Ze appliance",
		"only a Ze appliance has a persistent partition that Ze manages",
		fixStorageShow))
}

// handleStorageGrow answers `request system storage grow`.
//
// It verifies this host is a Ze appliance, resolves the persistent partition
// mounted on /perm, extends its GPT entry to the end of its disk, updates the
// kernel's partition size from sysfs's current PartBytes, and grows the
// mounted ext4 filesystem online.
func handleStorageGrow(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	start := time.Now()

	plat, err := storageGrowDetectPlatform()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: platform detection failed",
			"Ze must confirm this system is an appliance before touching any disk",
			fixStorageShow)), nil
	}
	if plat == nil {
		return refuseStorageGrowNotAppliance(), nil
	}
	if plat.Type != host.PlatformGokrazy {
		return refuseStorageGrowNotAppliance(), nil
	}

	pm, err := storageGrowResolveMount()
	if errors.Is(err, host.ErrNoPersistentStorage) {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: nothing is mounted on /perm",
			"only a mounted appliance persistent partition can be grown",
			fixStorageShow)), nil
	}
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: persistent mount could not be resolved",
			"Ze could not resolve the persistent partition and its parent disk",
			fixStorageShow)), nil
	}
	if pm.FSType != "ext4" {
		return plugin.OperatorErrorResponse(opererr.New(
			"cannot grow the persistent storage: "+pm.PartDevice+" uses filesystem "+pm.FSType+", not ext4",
			"online growth supports only ext4 persistent partitions",
			fixStorageShow)), nil
	}
	if pm.PartNumber <= 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"cannot grow the persistent storage: "+pm.PartDevice+" has invalid partition number "+strconv.Itoa(pm.PartNumber),
			"the partition number must be positive to update the GPT table and kernel",
			fixStorageShow)), nil
	}
	if pm.SectorBytes != gptdisk.SectorBytes {
		return plugin.OperatorErrorResponse(opererr.New(
			"cannot grow the persistent storage: "+pm.DiskDevice+" uses "+strconv.Itoa(int(pm.SectorBytes))+"-byte sectors, not 512-byte sectors",
			"the appliance GPT layout requires 512-byte logical sectors",
			fixStorageShow)), nil
	}

	diskFile, err := storageGrowOpenDisk(pm.DiskDevice)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: cannot open disk "+pm.DiskDevice,
			"Ze needs read-write access to the whole disk to update its GPT table",
			fixStorageShow)), nil
	}
	defer func() {
		if closeErr := diskFile.Close(); closeErr != nil {
			storageGrowLog.Warn("close disk after storage grow failed",
				"code", codeDoctorStorageNotGrown,
				"device", pm.DiskDevice,
				"err", closeErr)
		}
	}()

	growth, err := storageGrowTable(diskFile, gptdisk.Geometry{
		DiskBytes:   pm.DiskBytes,
		SectorBytes: pm.SectorBytes,
	}, pm.PartNumber)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: cannot extend partition table on "+pm.DiskDevice,
			"the partition table was refused before modifying the disk",
			fixStorageShow)), nil
	}

	// Seed ResizeInKernel with the kernel's current partition size from sysfs
	// rather than growth.PartitionBytesBefore so a run resumed after a stop
	// between writing the table and updating the kernel still invokes BLKPG.
	kernelGrowth := growth
	kernelGrowth.PartitionBytesBefore = pm.PartBytes
	if err := storageGrowKernelPart(diskFile, kernelGrowth); err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: cannot update kernel size for "+pm.PartDevice,
			"the partition table was updated, so the kernel size does not yet match it",
			fixStorageGrow)), nil
	}

	partFile, err := storageGrowOpenPart(pm.PartDevice)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: cannot open partition "+pm.PartDevice,
			"Ze must read the ext4 superblock before resizing the filesystem",
			fixStorageShow)), nil
	}
	defer partFile.Close() //nolint:errcheck // read-only descriptor opened only to read the superblock

	sb, err := storageGrowReadSB(partFile)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"cannot grow the persistent storage: cannot read ext4 superblock on "+pm.PartDevice,
			"Ze cannot compute the target block count without a valid superblock",
			fixStorageShow)), nil
	}
	if sb.BlockSize == 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"cannot grow the persistent storage: ext4 superblock on "+pm.PartDevice+" reports zero block size",
			"Ze cannot compute the target block count from a zero block size",
			fixStorageShow)), nil
	}
	if sb.BlockCount > math.MaxUint64/uint64(sb.BlockSize) {
		return plugin.OperatorErrorResponse(opererr.New(
			"cannot grow the persistent storage: ext4 filesystem size on "+pm.PartDevice+" overflows uint64 bytes",
			"the superblock reports an invalid block count",
			fixStorageShow)), nil
	}

	fsBytesBefore := uint64(sb.BlockSize) * sb.BlockCount
	targetBlocks := growth.PartitionBytesAfter / uint64(sb.BlockSize)
	fsChanged := false
	if targetBlocks > sb.BlockCount {
		if err := storageGrowResizeFS(pm.MountPoint, targetBlocks); err != nil {
			return plugin.OperatorErrorResponse(opererr.Wrap(err,
				"cannot grow the persistent storage: cannot resize ext4 filesystem on "+pm.MountPoint,
				"the partition is grown, so retry after checking the filesystem state",
				fixStorageGrow)), nil
		}
		fsChanged = true
	}

	fsBytesAfter := fsBytesBefore
	if fsChanged {
		fsBytesAfter = targetBlocks * uint64(sb.BlockSize)
	}

	changed := growth.Written
	if kernelGrowth.PartitionBytesAfter != kernelGrowth.PartitionBytesBefore {
		changed = true
	}
	if fsChanged {
		changed = true
	}

	message := "persistent storage already uses the whole disk"
	if changed {
		message = "persistent storage grown to the size of its disk"
	}
	result := storageGrowResult{
		Changed:               changed,
		Message:               message,
		Device:                pm.PartDevice,
		DiskBytes:             pm.DiskBytes,
		PartitionBytesBefore:  pm.PartBytes,
		PartitionBytesAfter:   growth.PartitionBytesAfter,
		FilesystemBytesBefore: fsBytesBefore,
		FilesystemBytesAfter:  fsBytesAfter,
		DurationMS:            time.Since(start).Milliseconds(),
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(encoded)}, nil
}
