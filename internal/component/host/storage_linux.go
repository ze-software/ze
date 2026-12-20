// Design: docs/architecture/host/inventory.md -- hardware inventory detection
// Related: smart_linux.go — SMART health detection per device

//go:build linux

package host

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/projquota"
)

const storageTransportNVMe = "nvme"

// persistentMountPoint is where an appliance mounts its persistent partition.
const persistentMountPoint = "/perm"

// devDirPrefix is prepended to canonical block-device basenames from sysfs.
const devDirPrefix = "/dev/"

// maxSymlinkHops bounds symlink traversal inside a test Detector.Root.
const maxSymlinkHops = 16

// The fields of one line of /proc/self/mountinfo that name a mount, as
// proc(5) lays them out: the mount point is the fifth field, a field holding
// one hyphen ends the optional fields, the filesystem type is the first field
// after it, and the mount source is the second field after it.
const (
	mountinfoMountPointField = 4
	mountinfoSeparator       = "-"
	mountinfoFSTypeOffset    = 1
	mountinfoSourceOffset    = 2
)

// errPersistentMountSource is what DetectPersistentStorage answers when the
// mount table holds a line for the persistent mount point that does not name
// its source: a line without the separator field, or cut short after it.
var errPersistentMountSource = errors.New("the mount table line for " + persistentMountPoint + " names no mount source")

// ResolvePersistentMount finds the partition mounted on /perm, resolves its
// canonical partition node and parent whole-disk node, and reads their sizes
// and logical block size strictly from sysfs.
//
// It answers ErrNoPersistentStorage when nothing is mounted on /perm. Every
// error returned after /proc/self/mountinfo identifies the mount wraps a
// persistentDeviceError carrying the mount source device.
func (d *Detector) ResolvePersistentMount() (PersistentMount, error) {
	fstype, device, err := d.persistentMountInfo()
	if err != nil {
		return PersistentMount{}, err
	}
	wrap := func(err error) (PersistentMount, error) {
		return PersistentMount{}, &persistentDeviceError{device: device, err: err}
	}

	resolvedPart, err := d.resolveDevicePath(device)
	if err != nil {
		return wrap(fmt.Errorf("resolve device: %w", err))
	}
	partName := filepath.Base(resolvedPart)
	if err := checkBlockName(partName); err != nil {
		return wrap(err)
	}

	base := d.sysfsPath("class/block")
	partDir := filepath.Join(base, partName)
	partNum, err := readStrictPositiveInt(filepath.Join(partDir, "partition"))
	if err != nil {
		return wrap(fmt.Errorf("read partition number: %w", err))
	}
	partSectors, err := readStrictPositiveUint64(filepath.Join(partDir, "size"))
	if err != nil {
		return wrap(fmt.Errorf("read partition size: %w", err))
	}
	if partSectors > math.MaxUint64/gptdisk.SectorBytes {
		return wrap(fmt.Errorf("partition size %d sectors overflows uint64 bytes", partSectors))
	}
	partBytes := partSectors * gptdisk.SectorBytes

	diskName, err := parentDiskName(base, partName)
	if err != nil {
		return wrap(err)
	}
	diskDir := filepath.Join(base, diskName)
	diskSectors, err := readStrictPositiveUint64(filepath.Join(diskDir, "size"))
	if err != nil {
		return wrap(fmt.Errorf("read disk size: %w", err))
	}
	if diskSectors > math.MaxUint64/gptdisk.SectorBytes {
		return wrap(fmt.Errorf("disk size %d sectors overflows uint64 bytes", diskSectors))
	}
	diskBytes := diskSectors * gptdisk.SectorBytes

	sectorBytes, err := readStrictPositiveUint32(filepath.Join(diskDir, "queue", "logical_block_size"))
	if err != nil {
		return wrap(fmt.Errorf("read logical block size: %w", err))
	}

	return PersistentMount{
		Device:      device,
		MountPoint:  persistentMountPoint,
		FSType:      fstype,
		PartDevice:  devDirPrefix + partName,
		DiskDevice:  devDirPrefix + diskName,
		PartNumber:  partNum,
		DiskBytes:   diskBytes,
		PartBytes:   partBytes,
		SectorBytes: sectorBytes,
	}, nil
}

// DetectPersistentStorage reads the persistent storage of an appliance: the
// mount, sysfs disk and partition sizes, the ext4 superblock, the GPT state,
// and the project-quota probe.
//
// It answers ErrNoPersistentStorage when nothing is mounted on the persistent
// mount point, and any other error when the state could not be read: a caller
// MUST NOT read that error as storage that is absent or grown.
func (d *Detector) DetectPersistentStorage() (PersistentStorage, error) {
	pm, err := d.ResolvePersistentMount()
	if err != nil {
		return PersistentStorage{}, err
	}
	wrap := func(err error) (PersistentStorage, error) {
		return PersistentStorage{}, &persistentDeviceError{device: pm.Device, err: err}
	}

	partFile, err := os.Open(d.localPath(pm.PartDevice)) //nolint:gosec // path built from root and resolved sysfs name
	if err != nil {
		return wrap(fmt.Errorf("open partition %s: %w", pm.PartDevice, err))
	}
	defer func() { _ = partFile.Close() }() //nolint:errcheck // read-only file
	sb, err := ext4fs.ReadSuperblock(partFile)
	if err != nil {
		return wrap(err)
	}
	if sb.BlockSize == 0 {
		return wrap(errors.New("ext4 superblock reports zero block size"))
	}
	if sb.BlockCount > math.MaxUint64/uint64(sb.BlockSize) {
		return wrap(fmt.Errorf("ext4 filesystem size (%d * %d) overflows uint64 bytes", sb.BlockSize, sb.BlockCount))
	}
	fsBytes := uint64(sb.BlockSize) * sb.BlockCount

	diskFile, err := os.Open(d.localPath(pm.DiskDevice)) //nolint:gosec // path built from root and resolved sysfs name
	if err != nil {
		return wrap(fmt.Errorf("open disk %s: %w", pm.DiskDevice, err))
	}
	defer func() { _ = diskFile.Close() }() //nolint:errcheck // read-only file
	table, err := gptdisk.Parse(diskFile, pm.DiskBytes)
	if err != nil {
		return wrap(err)
	}
	gptGrown, err := gptdisk.IsPartitionGrown(table, pm.PartNumber)
	if err != nil {
		return wrap(err)
	}
	entry, ok := table.Partition(pm.PartNumber)
	if !ok {
		return wrap(fmt.Errorf("GPT partition %d not found on %s", pm.PartNumber, pm.DiskDevice))
	}

	growth := PersistentGrowthNotGrown
	if isPersistentGrown(table, gptGrown, entry, pm.PartBytes, sb) {
		growth = PersistentGrowthGrown
	}

	probe := d.probeQuota
	if probe == nil {
		probe = projquota.Probe
	}
	quotaStatus := probe(persistentMountPoint)

	return PersistentStorage{
		Device:          pm.Device,
		DiskBytes:       pm.DiskBytes,
		PartitionBytes:  pm.PartBytes,
		FilesystemBytes: fsBytes,
		Growth:          growth,
		ProjectQuota:    quotaStatus.State.String(),
	}, nil
}

func isPersistentGrown(table gptdisk.Table, gptGrown bool, entry gptdisk.Entry, partBytes uint64, sb ext4fs.Superblock) bool {
	if table.RewriteInProgress {
		return false
	}
	if !gptGrown {
		return false
	}
	if entry.SizeBytes() != partBytes {
		return false
	}
	return sb.BlockCount >= partBytes/uint64(sb.BlockSize)
}

// persistentMountInfo answers the filesystem type and mount source of the
// mount on the persistent mount point, from the mount table of the calling
// process. A later line for the same mount point wins, because it is the mount
// that covers the earlier one. The loop is bounded by the mount table the
// kernel printed.
func (d *Detector) persistentMountInfo() (fstype, device string, err error) {
	data, err := os.ReadFile(d.procPath("self", "mountinfo")) //nolint:gosec // path built from root
	if err != nil {
		return "", "", fmt.Errorf("read the mount table: %w", err)
	}
	mounted := false
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) <= mountinfoMountPointField {
			continue
		}
		if fields[mountinfoMountPointField] != persistentMountPoint {
			continue
		}
		separator := slices.Index(fields, mountinfoSeparator)
		if separator < 0 {
			return "", "", errPersistentMountSource
		}
		if separator+mountinfoSourceOffset >= len(fields) {
			return "", "", errPersistentMountSource
		}
		fstype = fields[separator+mountinfoFSTypeOffset]
		device = fields[separator+mountinfoSourceOffset]
		mounted = true
	}
	if !mounted {
		return "", "", ErrNoPersistentStorage
	}
	return fstype, device, nil
}

func (d *Detector) localPath(abs string) string {
	if d.Root == "" {
		return abs
	}
	return filepath.Join(d.Root, strings.TrimPrefix(abs, "/"))
}

// resolveDevicePath resolves symlinks such as /dev/disk/by-partuuid/... to a
// canonical /dev/<name> path. Inside a test Detector.Root it resolves symlinks
// relative to Root without escaping it; if the initial path does not exist in
// Root it returns /dev/<base> so sysfs-only fixtures still reach sysfs reads.
func (d *Detector) resolveDevicePath(device string) (string, error) {
	if d.Root == "" {
		return filepath.EvalSymlinks(device)
	}
	current := d.localPath(device)
	rootClean := filepath.Clean(d.Root)
	for hop := range maxSymlinkHops {
		info, err := os.Lstat(current)
		if err != nil {
			if hop == 0 && errors.Is(err, fs.ErrNotExist) {
				return devDirPrefix + filepath.Base(current), nil
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return devDirPrefix + filepath.Base(current), nil
		}
		target, err := os.Readlink(current)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			current = filepath.Join(rootClean, strings.TrimPrefix(target, "/"))
		} else {
			current = filepath.Clean(filepath.Join(filepath.Dir(current), target))
		}
		if !strings.HasPrefix(current, rootClean+string(os.PathSeparator)) {
			return "", fmt.Errorf("device symlink %s escapes root %s", device, rootClean)
		}
	}
	return "", fmt.Errorf("too many symlinks resolving %s", device)
}

func checkBlockName(name string) error {
	if name == "" {
		return fmt.Errorf("invalid block device name %q", name)
	}
	if name == "." {
		return fmt.Errorf("invalid block device name %q", name)
	}
	if name == ".." {
		return fmt.Errorf("invalid block device name %q", name)
	}
	if name == string(os.PathSeparator) {
		return fmt.Errorf("invalid block device name %q", name)
	}
	return nil
}

// parentDiskName locates the whole-disk sysfs entry that owns partName.
func parentDiskName(base, partName string) (string, error) {
	partPath := filepath.Join(base, partName)
	if target, err := os.Readlink(partPath); err == nil {
		cand := filepath.Base(filepath.Dir(filepath.Clean(target)))
		ok, candErr := isWholeDiskCandidate(base, cand, partName)
		if candErr != nil {
			return "", candErr
		}
		if ok {
			return cand, nil
		}
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", fmt.Errorf("read block device directory %s: %w", base, err)
	}
	bestPrefix := ""
	for _, entry := range entries {
		cand := entry.Name()
		ok, candErr := isWholeDiskCandidate(base, cand, partName)
		if candErr != nil {
			return "", candErr
		}
		if !ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(base, cand, partName)); err == nil {
			return cand, nil
		}
		if strings.HasPrefix(partName, cand) && len(cand) > len(bestPrefix) {
			bestPrefix = cand
		}
	}
	if bestPrefix != "" {
		return bestPrefix, nil
	}
	return "", fmt.Errorf("no parent disk found for partition %s in %s", partName, base)
}

func isWholeDiskCandidate(base, cand, partName string) (bool, error) {
	if cand == "" {
		return false, nil
	}
	if cand == "." {
		return false, nil
	}
	if cand == ".." {
		return false, nil
	}
	if cand == partName {
		return false, nil
	}
	candPath := filepath.Join(base, cand)
	info, err := os.Stat(candPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("stat block device %s: %w", candPath, err)
	}
	if !info.IsDir() {
		return false, nil
	}
	return !isPartition(candPath), nil
}

func readStrictPositiveUint64(path string) (uint64, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path built from root and sysfs name
	if err != nil {
		return 0, err
	}
	text := strings.TrimSpace(string(raw))
	value, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", path, err)
	}
	if value == 0 {
		return 0, fmt.Errorf("%s: expected a positive value, got 0", path)
	}
	return value, nil
}

func readStrictPositiveInt(path string) (int, error) {
	value, err := readStrictPositiveUint64(path)
	if err != nil {
		return 0, err
	}
	if value > math.MaxInt {
		return 0, fmt.Errorf("%s: value %d exceeds int range", path, value)
	}
	return int(value), nil
}

func readStrictPositiveUint32(path string) (uint32, error) {
	value, err := readStrictPositiveUint64(path)
	if err != nil {
		return 0, err
	}
	if value > math.MaxUint32 {
		return 0, fmt.Errorf("%s: value %d exceeds uint32 range", path, value)
	}
	return uint32(value), nil
}

// DetectStorage walks /sys/class/block/ collecting top-level block
// devices (partitions are skipped by testing for the presence of a
// /partition file) and attaches the persistent storage state when /perm is
// mounted or unreadable.
func (d *Detector) DetectStorage() (*StorageInfo, error) {
	base := d.sysfsPath("class/block")
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrUnsupported
		}
		return nil, err
	}
	var devs []StorageDevice
	for _, e := range entries {
		name := e.Name()
		dev := filepath.Join(base, name)
		if isPartition(dev) {
			continue
		}
		devs = append(devs, d.readBlockDevice(name, dev))
	}
	sort.Slice(devs, func(i, j int) bool { return devs[i].Name < devs[j].Name })
	info := &StorageInfo{Devices: devs}
	persistent, err := d.DetectPersistentStorage()
	if err == nil {
		info.Persistent = &persistent
		return info, nil
	}
	if errors.Is(err, ErrNoPersistentStorage) {
		return info, nil
	}
	info.Persistent = &PersistentStorage{
		Device:      persistentDeviceFromError(err),
		Growth:      PersistentGrowthUnknown,
		GrowthError: err.Error(),
	}
	return info, nil
}

// isPartition returns true when <dev>/partition exists — the kernel
// marker for a partition entry (e.g. nvme0n1p2).
func isPartition(dev string) bool {
	_, err := os.Stat(filepath.Join(dev, "partition"))
	return err == nil
}

// readBlockDevice fills one StorageDevice entry from sysfs. Size is
// reported in 512-byte sectors by the kernel and converted to bytes.
func (d *Detector) readBlockDevice(name, dev string) StorageDevice {
	dev512 := readFileInt(filepath.Join(dev, "size")) // sectors
	s := StorageDevice{
		Name:       name,
		SizeBytes:  uint64(dev512) * 512, //nolint:gosec // sector count is non-negative
		Model:      readFileString(filepath.Join(dev, "device", "model")),
		Serial:     readFileString(filepath.Join(dev, "device", "serial")),
		Rotational: readFileInt(filepath.Join(dev, "queue", "rotational")) == 1,
		Transport:  classifyTransport(name),
	}
	if strings.HasPrefix(name, storageTransportNVMe) {
		s.NVMeFirmware = readFileString(filepath.Join(dev, "device", "firmware_rev"))
	}
	s.Smart = d.detectSMART(name)
	return s
}

// classifyTransport picks a transport label from the device name. The
// kernel exposes the real transport in `/sys/class/block/<n>/device/`
// attributes but they vary by bus — name-based classification is
// accurate and portable enough for inventory purposes.
func classifyTransport(name string) string {
	if name == "" {
		return strUnknown
	}
	if strings.HasPrefix(name, storageTransportNVMe) {
		return storageTransportNVMe
	}
	if strings.HasPrefix(name, "sd") {
		return "sata"
	}
	if strings.HasPrefix(name, "mmcblk") {
		return "mmc"
	}
	if strings.HasPrefix(name, "vd") {
		return "virtio"
	}
	return strUnknown
}
