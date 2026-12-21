// Design: docs/architecture/appliance/installer-initrd.md -- block device ioctls + syscall wiring

//go:build linux

package disk

import (
	"fmt"
	"log/slog"
	"math"

	"golang.org/x/sys/unix"
)

func init() {
	blkRereadPart = sysBlkRereadPart
	blkSizeBytes = sysBlkSizeBytes
	blkSectorBytes = sysBlkSectorBytes
	promptReformat = sysPromptReformat
	syncFS = func() { unix.Sync() }
	rebootFS = func() {
		unix.Sync()
		_ = unix.Reboot(unix.LINUX_REBOOT_CMD_RESTART)
	}
	poweroffFS = func() {
		unix.Sync()
		_ = unix.Reboot(unix.LINUX_REBOOT_CMD_POWER_OFF)
	}
}

func sysBlkRereadPart(disk string) error {
	fd, err := unix.Open(disk, unix.O_RDONLY, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", disk, err)
	}
	defer func() {
		if cerr := unix.Close(fd); cerr != nil {
			slog.Warn("close block device failed", "disk", disk, "error", cerr)
		}
	}()
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKRRPART, 0)
	if errno != 0 {
		return fmt.Errorf("BLKRRPART %s: %w", disk, errno)
	}
	return nil
}

func sysBlkSizeBytes(device string) (uint64, error) {
	fd, err := unix.Open(device, unix.O_RDONLY, 0)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", device, err)
	}
	defer func() {
		if cerr := unix.Close(fd); cerr != nil {
			slog.Warn("close block device failed", "device", device, "error", cerr)
		}
	}()
	size, err := unix.IoctlGetUint64(fd, unix.BLKGETSIZE64)
	if err != nil {
		return 0, fmt.Errorf("BLKGETSIZE64 %s: %w", device, err)
	}
	return size, nil
}

func sysBlkSectorBytes(device string) (uint32, error) {
	fd, err := unix.Open(device, unix.O_RDONLY, 0)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", device, err)
	}
	defer func() {
		if cerr := unix.Close(fd); cerr != nil {
			slog.Warn("close block device failed", "device", device, "error", cerr)
		}
	}()
	size, err := unix.IoctlGetInt(fd, unix.BLKSSZGET)
	if err != nil {
		return 0, fmt.Errorf("BLKSSZGET %s: %w", device, err)
	}
	if size <= 0 {
		return 0, fmt.Errorf("BLKSSZGET %s: invalid logical sector size %d", device, size)
	}
	if uint64(size) > math.MaxUint32 {
		return 0, fmt.Errorf("BLKSSZGET %s: logical sector size %d exceeds uint32", device, size)
	}
	return uint32(size), nil
}
