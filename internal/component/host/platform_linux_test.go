//go:build linux

package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectPlatform_Gokrazy(t *testing.T) {
	d := &Detector{Root: "testdata/platform-gokrazy"}
	p, err := d.DetectPlatform()
	if err != nil {
		t.Fatalf("DetectPlatform: %v", err)
	}
	if p.Type != PlatformGokrazy {
		t.Errorf("Type = %v, want gokrazy", p.Type)
	}
	if !p.PermAvailable {
		t.Error("PermAvailable should be true")
	}
}

// TestDetectPlatform_PermOfAnotherUser gives /perm to a user other than the one that
// asks: a directory nobody may write to, on a filesystem mounted read-write.
//
// VALIDATES: PersistentStorageWritable is about the partition, so the user that runs
// ze doctor does not change it.
// PREVENTS: doctor-platform-perm telling an unprivileged user to remount a partition
// that is mounted read-write.
//
// Root may write to any directory, so only a run as another user can fail.
func TestDetectPlatform_PermOfAnotherUser(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "perm"), 0o500); err != nil {
		t.Fatal(err)
	}
	p, err := (&Detector{Root: root}).DetectPlatform()
	if err != nil {
		t.Fatalf("DetectPlatform: %v", err)
	}
	if !p.PersistentStorageWritable {
		t.Error("PersistentStorageWritable is false for a partition mounted read-write")
	}
}

// TestDetectPlatform_PermFollowsItsMount puts /perm on mounts of the running kernel
// and compares the answer with /proc/self/mountinfo. A container mounts /sys
// read-only and / read-write.
//
// VALIDATES: a partition is writable when it is mounted read-write, and not when it
// is mounted read-only or absent.
func TestDetectPlatform_PermFollowsItsMount(t *testing.T) {
	if isMountedReadWrite(filepath.Join(t.TempDir(), "perm")) {
		t.Error("an absent partition reads as mounted read-write")
	}
	mountinfo, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		t.Fatal(err)
	}
	for _, mount := range []string{"/", "/sys"} {
		want := false
		for line := range strings.Lines(string(mountinfo)) {
			// Mount point, mount options, and the superblock options at the end. The
			// last line for a mount point is the mount in use.
			fields := strings.Fields(line)
			if fields[4] == mount {
				want = strings.HasPrefix(fields[5], "rw") && strings.HasPrefix(fields[len(fields)-1], "rw")
			}
		}
		root := t.TempDir()
		if err := os.Symlink(mount, filepath.Join(root, "perm")); err != nil {
			t.Fatal(err)
		}
		p, err := (&Detector{Root: root}).DetectPlatform()
		if err != nil {
			t.Fatalf("DetectPlatform: %v", err)
		}
		if p.PersistentStorageWritable != want {
			t.Errorf("PersistentStorageWritable on %s = %v, want %v", mount, p.PersistentStorageWritable, want)
		}
	}
}

func TestDetectPlatform_Systemd(t *testing.T) {
	d := &Detector{Root: "testdata/platform-systemd"}
	p, err := d.DetectPlatform()
	if err != nil {
		t.Fatalf("DetectPlatform: %v", err)
	}
	if p.Type != PlatformSystemd {
		t.Errorf("Type = %v, want systemd", p.Type)
	}
	if !p.SystemdAvailable {
		t.Error("SystemdAvailable should be true")
	}
}

func TestDetectPlatform_Container(t *testing.T) {
	d := &Detector{Root: "testdata/platform-container"}
	p, err := d.DetectPlatform()
	if err != nil {
		t.Fatalf("DetectPlatform: %v", err)
	}
	if p.Type != PlatformContainer {
		t.Errorf("Type = %v, want container", p.Type)
	}
}

func TestDetectPlatform_ContainerCgroupsV2(t *testing.T) {
	d := &Detector{Root: "testdata/platform-container-cgv2"}
	p, err := d.DetectPlatform()
	if err != nil {
		t.Fatalf("DetectPlatform: %v", err)
	}
	if p.Type != PlatformContainer {
		t.Errorf("Type = %v, want container (cgroups v2 mountinfo detection)", p.Type)
	}
}

func TestDetectPlatform_PlainLinux(t *testing.T) {
	d := &Detector{Root: "testdata/platform-plain"}
	p, err := d.DetectPlatform()
	if err != nil {
		t.Fatalf("DetectPlatform: %v", err)
	}
	if p.Type != PlatformPlainLinux {
		t.Errorf("Type = %v, want plain-linux", p.Type)
	}
}

func TestClassifyPlatform_GokrazySocket(t *testing.T) {
	info := &PlatformInfo{GokrazyUpdateSocket: true}
	got := classifyPlatform(info, "/nonexistent")
	if got != PlatformGokrazy {
		t.Errorf("classifyPlatform = %v, want gokrazy", got)
	}
}

func TestClassifyPlatform_GokrazyPermReadOnly(t *testing.T) {
	info := &PlatformInfo{PermAvailable: true, ReadOnlyRoot: true}
	got := classifyPlatform(info, "/nonexistent")
	if got != PlatformGokrazy {
		t.Errorf("classifyPlatform = %v, want gokrazy", got)
	}
}

func TestClassifyPlatform_SystemdFallback(t *testing.T) {
	info := &PlatformInfo{SystemdAvailable: true}
	got := classifyPlatform(info, "/nonexistent")
	if got != PlatformSystemd {
		t.Errorf("classifyPlatform = %v, want systemd", got)
	}
}

func TestClassifyPlatform_PlainLinuxFallback(t *testing.T) {
	info := &PlatformInfo{}
	got := classifyPlatform(info, "/nonexistent")
	if got != PlatformPlainLinux {
		t.Errorf("classifyPlatform = %v, want plain-linux", got)
	}
}

func TestPlatformTypeString(t *testing.T) {
	cases := []struct {
		p    PlatformType
		want string
	}{
		{PlatformUnknown, "unknown"},
		{PlatformGokrazy, "gokrazy"},
		{PlatformSystemd, "systemd"},
		{PlatformContainer, "container"},
		{PlatformPlainLinux, "plain-linux"},
		{PlatformDarwin, "darwin"},
		{PlatformType(255), "unknown"},
	}
	for _, tc := range cases {
		if got := tc.p.String(); got != tc.want {
			t.Errorf("PlatformType(%d).String() = %q, want %q", tc.p, got, tc.want)
		}
	}
}
