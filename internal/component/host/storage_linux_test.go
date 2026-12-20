//go:build linux

package host

import (
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ze-software/ze/internal/core/projquota"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

// VALIDATES: AC-8 — `show host storage` lists block devices with
// name, size-bytes, model, serial, transport, rotational, and NVMe
// firmware where applicable. Partitions are excluded.
func TestDetectStorage_BlockDevices(t *testing.T) {
	d := &Detector{Root: "testdata/n100-4x-igc"}
	s, err := d.DetectStorage()
	if err != nil {
		t.Fatalf("DetectStorage: %v", err)
	}
	if got, want := len(s.Devices), 2; got != want {
		t.Fatalf("len(Devices) = %d, want %d (partitions should be excluded)", got, want)
	}
	var nvme, sda *StorageDevice
	for i := range s.Devices {
		switch s.Devices[i].Name {
		case "nvme0n1":
			nvme = &s.Devices[i]
		case "sda":
			sda = &s.Devices[i]
		}
	}
	if nvme == nil {
		t.Fatal("nvme0n1 not found")
	}
	if nvme.Transport != "nvme" {
		t.Errorf("nvme Transport = %q, want nvme", nvme.Transport)
	}
	if nvme.Rotational {
		t.Error("nvme Rotational = true, want false")
	}
	if nvme.Model != "BKHD NVME-128G" {
		t.Errorf("nvme Model = %q", nvme.Model)
	}
	// 250069680 sectors * 512 = 128035676160 bytes (~128 GB).
	if got, want := nvme.SizeBytes, uint64(250069680)*512; got != want {
		t.Errorf("nvme SizeBytes = %d, want %d", got, want)
	}
	if nvme.NVMeFirmware != "1A3B5C7D" {
		t.Errorf("nvme firmware = %q, want 1A3B5C7D", nvme.NVMeFirmware)
	}
	if sda == nil {
		t.Fatal("sda not found")
	}
	if sda.Transport != "sata" {
		t.Errorf("sda Transport = %q, want sata", sda.Transport)
	}
	if !sda.Rotational {
		t.Error("sda Rotational = false, want true")
	}
	if got, want := sda.SizeBytes, uint64(1953525168)*512; got != want {
		t.Errorf("sda SizeBytes = %d, want %d", got, want)
	}
	if sda.NVMeFirmware != "" {
		t.Errorf("sda NVMeFirmware = %q, want empty (not NVMe)", sda.NVMeFirmware)
	}
}

// VALIDATES: transport classification covers common prefixes and
// defaults to "unknown" for unrecognized names.
func TestClassifyTransport(t *testing.T) {
	cases := []struct{ name, want string }{
		{"nvme0n1", "nvme"},
		{"nvme1n1", "nvme"},
		{"sda", "sata"},
		{"sdb", "sata"},
		{"mmcblk0", "mmc"},
		{"vda", "virtio"},
		{"loop0", "unknown"},
		{"", "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyTransport(tc.name); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

type persistentFixtureOpts struct {
	mountinfo    string
	diskSectors  uint64
	partSectors  uint64
	diskImage    []byte
	fsBlocks     uint32
	corruptExt4  bool
	omitPartSize bool
}

func makeExt4SuperblockImage(blocks uint32) []byte {
	const (
		sbOffset         = 1024
		sbSize           = 1024
		blocksLoOffset   = 0x04
		logBlockSizeOff  = 0x18
		magicOff         = 0x38
		ext4Magic        = 0xEF53
		logBlockSize4KiB = 2
	)
	img := make([]byte, sbOffset+sbSize)
	binary.LittleEndian.PutUint32(img[sbOffset+blocksLoOffset:], blocks)
	binary.LittleEndian.PutUint32(img[sbOffset+logBlockSizeOff:], logBlockSize4KiB)
	binary.LittleEndian.PutUint16(img[sbOffset+magicOff:], ext4Magic)
	return img
}

func writeFixtureFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func newPersistentFixtureDetector(t *testing.T, opts persistentFixtureOpts) *Detector {
	t.Helper()
	root := t.TempDir()
	writeFixtureFile(t, filepath.Join(root, "proc", "self", "mountinfo"), []byte(opts.mountinfo))
	writeFixtureFile(t, filepath.Join(root, "sys", "class", "block", "sda", "size"), []byte(strconv.FormatUint(opts.diskSectors, 10)+"\n"))
	writeFixtureFile(t, filepath.Join(root, "sys", "class", "block", "sda", "queue", "logical_block_size"), []byte("512\n"))
	writeFixtureFile(t, filepath.Join(root, "sys", "class", "block", "sda4", "partition"), []byte("4\n"))
	if !opts.omitPartSize {
		writeFixtureFile(t, filepath.Join(root, "sys", "class", "block", "sda4", "size"), []byte(strconv.FormatUint(opts.partSectors, 10)+"\n"))
	}
	if opts.diskImage != nil {
		writeFixtureFile(t, filepath.Join(root, "dev", "sda"), opts.diskImage)
	}
	if opts.corruptExt4 {
		writeFixtureFile(t, filepath.Join(root, "dev", "sda4"), make([]byte, 2048))
	} else {
		writeFixtureFile(t, filepath.Join(root, "dev", "sda4"), makeExt4SuperblockImage(opts.fsBlocks))
	}
	return &Detector{
		Root: root,
		probeQuota: func(string) projquota.Status {
			return projquota.Status{State: projquota.StateEnforced}
		},
	}
}

func markGPTRewriteInProgress(img []byte, lastUsable uint64) []byte {
	out := make([]byte, len(img))
	copy(out, img)
	const headerOff = 512
	binary.LittleEndian.PutUint64(out[headerOff+72:headerOff+80], lastUsable+1)
	clear(out[headerOff+16 : headerOff+20])
	crc := crc32.ChecksumIEEE(out[headerOff : headerOff+92])
	binary.LittleEndian.PutUint32(out[headerOff+16:headerOff+20], crc)
	return out
}

// VALIDATES: AC-1, AC-4, AC-6, AC-7 — DetectStorage populates Persistent with
// device, disk-bytes, partition-bytes, filesystem-bytes, growth, and
// project-quota when /perm is mounted, reports not-grown for a larger disk,
// a rewrite in progress, or an unexpanded filesystem, and omits Persistent
// when nothing is mounted on /perm.
// PREVENTS: incorrect growth reporting or missing persistent storage state in
// `show host storage`.
func TestDetectStoragePersistentObject(t *testing.T) {
	const (
		rootLine     = "25 1 8:2 / / ro,relatime shared:1 - squashfs /dev/sda2 ro\n"
		permLine     = "36 25 8:4 / /perm rw,relatime shared:2 - ext4 /dev/sda4 rw\n"
		permSectors  = 1024
		ext4BlockLen = 4096
		fullBlocks   = uint32(permSectors * gptfixture.SectorBytes / ext4BlockLen)
	)
	baseLayout := gptfixture.Appliance(permSectors)
	grownImg := baseLayout.Image()

	t.Run("grown", func(t *testing.T) {
		det := newPersistentFixtureDetector(t, persistentFixtureOpts{
			mountinfo:   rootLine + permLine,
			diskSectors: baseLayout.DiskSectors,
			partSectors: permSectors,
			diskImage:   grownImg,
			fsBlocks:    fullBlocks,
		})
		s, err := det.DetectStorage()
		if err != nil {
			t.Fatalf("DetectStorage: %v", err)
		}
		if s.Persistent == nil {
			t.Fatal("Persistent = nil, want non-nil")
		}
		p := s.Persistent
		if p.Device != "/dev/sda4" {
			t.Errorf("Device = %q, want /dev/sda4", p.Device)
		}
		if p.DiskBytes != baseLayout.DiskSectors*gptfixture.SectorBytes {
			t.Errorf("DiskBytes = %d, want %d", p.DiskBytes, baseLayout.DiskSectors*gptfixture.SectorBytes)
		}
		if p.PartitionBytes != permSectors*gptfixture.SectorBytes {
			t.Errorf("PartitionBytes = %d, want %d", p.PartitionBytes, permSectors*gptfixture.SectorBytes)
		}
		if p.FilesystemBytes != uint64(fullBlocks)*ext4BlockLen {
			t.Errorf("FilesystemBytes = %d, want %d", p.FilesystemBytes, uint64(fullBlocks)*ext4BlockLen)
		}
		if p.Growth != PersistentGrowthGrown {
			t.Errorf("Growth = %v, want %v", p.Growth, PersistentGrowthGrown)
		}
		if p.GrowthError != "" {
			t.Errorf("GrowthError = %q, want empty", p.GrowthError)
		}
		if p.ProjectQuota != "enforced" {
			t.Errorf("ProjectQuota = %q, want enforced", p.ProjectQuota)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if doc["growth"] != "grown" {
			t.Errorf("json growth = %v, want grown", doc["growth"])
		}
		if doc["project-quota"] != "enforced" {
			t.Errorf("json project-quota = %v, want enforced", doc["project-quota"])
		}
		if _, exists := doc["growth-error"]; exists {
			t.Errorf("json unexpectedly contains growth-error: %s", raw)
		}
	})

	t.Run("not-grown when disk is larger", func(t *testing.T) {
		largerSectors := baseLayout.DiskSectors + 64
		largerImg := make([]byte, largerSectors*gptfixture.SectorBytes)
		copy(largerImg, grownImg)
		det := newPersistentFixtureDetector(t, persistentFixtureOpts{
			mountinfo:   rootLine + permLine,
			diskSectors: largerSectors,
			partSectors: permSectors,
			diskImage:   largerImg,
			fsBlocks:    fullBlocks,
		})
		s, err := det.DetectStorage()
		if err != nil {
			t.Fatalf("DetectStorage: %v", err)
		}
		if s.Persistent == nil {
			t.Fatal("Persistent = nil, want non-nil")
		}
		p := s.Persistent
		if p.Growth != PersistentGrowthNotGrown {
			t.Errorf("Growth = %v, want %v", p.Growth, PersistentGrowthNotGrown)
		}
		if p.DiskBytes != largerSectors*gptfixture.SectorBytes {
			t.Errorf("DiskBytes = %d, want %d", p.DiskBytes, largerSectors*gptfixture.SectorBytes)
		}
		if p.PartitionBytes != permSectors*gptfixture.SectorBytes {
			t.Errorf("PartitionBytes = %d, want %d", p.PartitionBytes, permSectors*gptfixture.SectorBytes)
		}
		if p.FilesystemBytes != uint64(fullBlocks)*ext4BlockLen {
			t.Errorf("FilesystemBytes = %d, want %d", p.FilesystemBytes, uint64(fullBlocks)*ext4BlockLen)
		}
	})

	t.Run("not-grown when rewrite in progress", func(t *testing.T) {
		det := newPersistentFixtureDetector(t, persistentFixtureOpts{
			mountinfo:   rootLine + permLine,
			diskSectors: baseLayout.DiskSectors,
			partSectors: permSectors,
			diskImage:   markGPTRewriteInProgress(grownImg, baseLayout.LastUsable()),
			fsBlocks:    fullBlocks,
		})
		s, err := det.DetectStorage()
		if err != nil {
			t.Fatalf("DetectStorage: %v", err)
		}
		if s.Persistent == nil {
			t.Fatal("Persistent = nil, want non-nil")
		}
		p := s.Persistent
		if p.Growth != PersistentGrowthNotGrown {
			t.Errorf("Growth = %v, want %v", p.Growth, PersistentGrowthNotGrown)
		}
		if p.DiskBytes == 0 || p.PartitionBytes == 0 || p.FilesystemBytes == 0 {
			t.Errorf("expected all three sizes populated, got %+v", p)
		}
	})

	t.Run("not-grown when filesystem is smaller than partition", func(t *testing.T) {
		smallerBlocks := fullBlocks - 1
		det := newPersistentFixtureDetector(t, persistentFixtureOpts{
			mountinfo:   rootLine + permLine,
			diskSectors: baseLayout.DiskSectors,
			partSectors: permSectors,
			diskImage:   grownImg,
			fsBlocks:    smallerBlocks,
		})
		s, err := det.DetectStorage()
		if err != nil {
			t.Fatalf("DetectStorage: %v", err)
		}
		if s.Persistent == nil {
			t.Fatal("Persistent = nil, want non-nil")
		}
		p := s.Persistent
		if p.Growth != PersistentGrowthNotGrown {
			t.Errorf("Growth = %v, want %v", p.Growth, PersistentGrowthNotGrown)
		}
		if p.DiskBytes != baseLayout.DiskSectors*gptfixture.SectorBytes {
			t.Errorf("DiskBytes = %d, want %d", p.DiskBytes, baseLayout.DiskSectors*gptfixture.SectorBytes)
		}
		if p.PartitionBytes != permSectors*gptfixture.SectorBytes {
			t.Errorf("PartitionBytes = %d, want %d", p.PartitionBytes, permSectors*gptfixture.SectorBytes)
		}
		if p.FilesystemBytes != uint64(smallerBlocks)*ext4BlockLen {
			t.Errorf("FilesystemBytes = %d, want %d", p.FilesystemBytes, uint64(smallerBlocks)*ext4BlockLen)
		}
	})

	t.Run("absent when perm is not mounted", func(t *testing.T) {
		det := newPersistentFixtureDetector(t, persistentFixtureOpts{
			mountinfo:   rootLine,
			diskSectors: baseLayout.DiskSectors,
			partSectors: permSectors,
			diskImage:   grownImg,
			fsBlocks:    fullBlocks,
		})
		s, err := det.DetectStorage()
		if err != nil {
			t.Fatalf("DetectStorage: %v", err)
		}
		if s.Persistent != nil {
			t.Fatalf("Persistent = %+v, want nil when /perm is not mounted", s.Persistent)
		}
	})
}

// VALIDATES: AC-11 — when /perm is mounted and sysfs size or the ext4
// superblock cannot be read, DetectStorage returns a Persistent object with
// device, growth="unknown", growth-error, and no size fields in Go or JSON.
// PREVENTS: unreadable persistent storage reading as absent or grown, or
// leaking unmeasured zero sizes.
func TestShowHostStorageReportsAnUnreadableStateAsUnknown(t *testing.T) {
	const (
		rootLine    = "25 1 8:2 / / ro,relatime shared:1 - squashfs /dev/sda2 ro\n"
		permLine    = "36 25 8:4 / /perm rw,relatime shared:2 - ext4 /dev/sda4 rw\n"
		permSectors = 1024
		fullBlocks  = uint32(permSectors * gptfixture.SectorBytes / 4096)
	)
	baseLayout := gptfixture.Appliance(permSectors)
	grownImg := baseLayout.Image()

	cases := []struct {
		name string
		opts persistentFixtureOpts
	}{
		{
			name: "missing sysfs size",
			opts: persistentFixtureOpts{
				mountinfo:    rootLine + permLine,
				diskSectors:  baseLayout.DiskSectors,
				partSectors:  permSectors,
				diskImage:    grownImg,
				fsBlocks:     fullBlocks,
				omitPartSize: true,
			},
		},
		{
			name: "corrupt ext4 superblock",
			opts: persistentFixtureOpts{
				mountinfo:   rootLine + permLine,
				diskSectors: baseLayout.DiskSectors,
				partSectors: permSectors,
				diskImage:   grownImg,
				corruptExt4: true,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			det := newPersistentFixtureDetector(t, tc.opts)
			s, err := det.DetectStorage()
			if err != nil {
				t.Fatalf("DetectStorage: %v", err)
			}
			if s.Persistent == nil {
				t.Fatal("Persistent = nil, want unknown object")
			}
			p := s.Persistent
			if p.Device != "/dev/sda4" {
				t.Errorf("Device = %q, want /dev/sda4", p.Device)
			}
			if p.Growth != PersistentGrowthUnknown {
				t.Errorf("Growth = %v, want %v", p.Growth, PersistentGrowthUnknown)
			}
			if p.GrowthError == "" {
				t.Error("GrowthError = empty, want non-empty cause")
			}
			if p.DiskBytes != 0 || p.PartitionBytes != 0 || p.FilesystemBytes != 0 {
				t.Errorf("expected zero sizes for unknown state, got %+v", p)
			}
			raw, err := json.Marshal(p)
			if err != nil {
				t.Fatalf("json.Marshal: %v", err)
			}
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			if doc["growth"] != "unknown" {
				t.Errorf("json growth = %v, want unknown", doc["growth"])
			}
			if doc["device"] != "/dev/sda4" {
				t.Errorf("json device = %v, want /dev/sda4", doc["device"])
			}
			if errText, ok := doc["growth-error"].(string); !ok || errText == "" {
				t.Errorf("json growth-error = %v, want non-empty string", doc["growth-error"])
			}
			for _, omitted := range []string{"disk-bytes", "partition-bytes", "filesystem-bytes"} {
				if _, exists := doc[omitted]; exists {
					t.Errorf("json unexpectedly contains %q: %s", omitted, raw)
				}
			}
		})
	}
}
