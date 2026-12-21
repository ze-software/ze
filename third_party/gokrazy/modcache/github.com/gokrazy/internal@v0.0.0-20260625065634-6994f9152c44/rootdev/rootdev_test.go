package rootdev

import (
	"encoding/binary"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gokrazy/internal/gpt"
)

func buildGPTDisk(entryCount int, bootEntry int, bootGUID [16]byte) []byte {
	const sectorSize = 512
	const entrySize = 128
	arraySectors := (entryCount*entrySize + sectorSize - 1) / sectorSize
	disk := make([]byte, (2+arraySectors)*sectorSize)
	copy(disk[sectorSize:], "EFI PART")
	binary.LittleEndian.PutUint64(disk[sectorSize+72:sectorSize+80], 2)
	binary.LittleEndian.PutUint32(disk[sectorSize+80:sectorSize+84], uint32(entryCount))
	binary.LittleEndian.PutUint32(disk[sectorSize+84:sectorSize+88], entrySize)
	off := 2*sectorSize + (bootEntry-1)*entrySize
	copy(disk[off+16:off+32], bootGUID[:])
	return disk
}

func TestRootdevFindsABootIDAtAnyEntry(t *testing.T) {
	origCmdline := cmdlineFile
	origSys := sysBlockDir
	origDev := devDir
	t.Cleanup(func() {
		cmdlineFile = origCmdline
		sysBlockDir = origSys
		devDir = origDev
	})

	bootGUID := [16]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x01}
	bootID := gpt.GUIDFromBytes(bootGUID[:])

	for _, base := range []int{1, 3, 6} {
		t.Run(fmt.Sprintf("base-%d", base), func(t *testing.T) {
			sys := t.TempDir()
			dev := t.TempDir()
			sysBlockDir = sys
			devDir = dev

			diskPath := filepath.Join(dev, "sda")
			if err := os.WriteFile(diskPath, buildGPTDisk(128, base, bootGUID), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(diskPath, filepath.Join(sys, "sda")); err != nil {
				t.Fatal(err)
			}

			setCmdline(t, fmt.Sprintf("root=PARTUUID=%s/PARTNROFF=1", bootID))
			if got := BlockDevice(); got != diskPath {
				t.Fatalf("BlockDevice() = %q, want %q", got, diskPath)
			}
			if got := ActiveRootPartition(); got != Root2 {
				t.Fatalf("ActiveRootPartition() = %d, want %d", got, Root2)
			}
			if got := InactiveRootPartition(); got != Root3 {
				t.Fatalf("InactiveRootPartition() = %d, want %d", got, Root3)
			}
			for _, num := range []int{Boot, Root2, Root3, Perm} {
				want := fmt.Sprintf("%s%d", diskPath, base+num-1)
				if got := Partition(num); got != want {
					t.Errorf("Partition(%d) = %q, want %q", num, got, want)
				}
			}

			// Active root slot 3 (PARTNROFF=2).
			setCmdline(t, fmt.Sprintf("root=PARTUUID=%s/PARTNROFF=2", bootID))
			if got := ActiveRootPartition(); got != Root3 {
				t.Fatalf("ActiveRootPartition() = %d, want %d", got, Root3)
			}
			if got := InactiveRootPartition(); got != Root2 {
				t.Fatalf("InactiveRootPartition() = %d, want %d", got, Root2)
			}
		})
	}

	// Two disks carrying the same boot ID: the last disk walked wins (R-3).
	t.Run("last-matching-disk-wins", func(t *testing.T) {
		sys := t.TempDir()
		dev := t.TempDir()
		sysBlockDir = sys
		devDir = dev

		for _, name := range []string{"sda", "sdb"} {
			diskPath := filepath.Join(dev, name)
			if err := os.WriteFile(diskPath, buildGPTDisk(128, 6, bootGUID), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(diskPath, filepath.Join(sys, name)); err != nil {
				t.Fatal(err)
			}
		}
		setCmdline(t, fmt.Sprintf("root=PARTUUID=%s/PARTNROFF=1", bootID))
		want := filepath.Join(dev, "sdb")
		if got := BlockDevice(); got != want {
			t.Fatalf("BlockDevice() = %q, want last disk %q", got, want)
		}
	})

	// Missing boot ID panics with PARTUUID=<lower> not found (AC-11).
	t.Run("missing-boot-id", func(t *testing.T) {
		sys := t.TempDir()
		dev := t.TempDir()
		sysBlockDir = sys
		devDir = dev

		missingGUID := [16]byte{0xde, 0xad, 0xbe, 0xef, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01}
		missingID := gpt.GUIDFromBytes(missingGUID[:])
		setCmdline(t, fmt.Sprintf("root=PARTUUID=%s/PARTNROFF=1", missingID))

		defer func() {
			rec := recover()
			want := fmt.Sprintf("PARTUUID=%s not found", strings.ToLower(missingID))
			if rec == nil || fmt.Sprint(rec) != want {
				t.Fatalf("panic = %v, want %q", rec, want)
			}
		}()
		_ = BlockDevice()
	})
}

func setCmdline(t *testing.T, part string) {
	t.Helper()
	f, err := ioutil.TempFile("", "rootdevtest")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	t.Cleanup(func() { os.Remove(f.Name()) })
	if _, err := fmt.Fprintf(f, "console=tty1 %s ro\n", part); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	cmdlineFile = f.Name()
	// TODO: call find()
}

func TestBlockDevice(t *testing.T) {
	for _, tt := range []struct {
		cmdline string
		want    string
	}{
		{"root=/dev/mmcblk0p2", "/dev/mmcblk0"},
		{"root=/dev/sda2", "/dev/sda"},
		{"ubd0=/dev/loop0p3", "/dev/loop0"},
		// {"root=PARTUUID=2e18c40c-02", "/dev/sda"},
	} {
		t.Run(tt.cmdline, func(t *testing.T) {
			setCmdline(t, tt.cmdline)
			if got, want := BlockDevice(), tt.want; got != want {
				t.Errorf("MustFind() = %v, want %v", got, want)
			}
		})
	}
}

func TestActiveRootPartition(t *testing.T) {
	for _, tt := range []struct {
		cmdline string
		want    int
	}{
		{"root=/dev/mmcblk0p2", 2},
		{"root=/dev/sda2", 2},
		{"ubd0=/dev/loop0p3", 3},
		// {"root=PARTUUID=2e18c40c-02", 2},
	} {
		t.Run(tt.cmdline, func(t *testing.T) {
			setCmdline(t, tt.cmdline)
			if got, want := ActiveRootPartition(), tt.want; got != want {
				t.Errorf("ActiveRootPartition() = %v, want %v", got, want)
			}
		})
	}
}

func TestInactiveRootPartition(t *testing.T) {
	setCmdline(t, "root=/dev/mmcblk0p2")
	if got, want := InactiveRootPartition(), 3; got != want {
		t.Errorf("InactiveRootPartition() = %v, want %v", got, want)
	}
}

func TestPartition(t *testing.T) {
	for _, tt := range []struct {
		cmdline string
		want    string
	}{
		{"root=/dev/mmcblk0p2", "/dev/mmcblk0p3"},
		{"root=/dev/sda2", "/dev/sda3"},
		{"ubd0=/dev/loop0p3", "/dev/loop0p3"},
		// {"root=PARTUUID=2e18c40c-02", "/dev/sda3"},
	} {
		t.Run(tt.cmdline, func(t *testing.T) {
			setCmdline(t, tt.cmdline)
			const partNum = 3
			if got, want := Partition(partNum), tt.want; got != want {
				t.Errorf("Partition(%d) = %v, want %v", partNum, got, want)
			}
		})
	}
}

func TestPartitionCmdline(t *testing.T) {
	for _, tt := range []struct {
		cmdline string
		want    string
	}{
		{"root=/dev/mmcblk0p2", "/dev/mmcblk0p3"},
		{"root=/dev/sda2", "/dev/sda3"},
		{"ubd0=/dev/loop0p3", "/dev/loop0p3"},
		{"root=PARTUUID=2e18c40c-02", "PARTUUID=2e18c40c-03"},
	} {
		t.Run(tt.cmdline, func(t *testing.T) {
			setCmdline(t, tt.cmdline)
			const partNum = 3
			if got, want := PartitionCmdline(partNum), tt.want; got != want {
				t.Errorf("PartitionCmdline(%d) = %v, want %v", partNum, got, want)
			}
		})
	}
}
