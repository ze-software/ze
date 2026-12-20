// Design: docs/architecture/testing/qemu-integration.md -- the appliance storage growth proof

package testqemu

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// VALIDATES: assertPersistentStorageGrown accepts a grown persistent storage
// report whose filesystem matches its partition and is strictly smaller than
// its disk, and rejects missing, not-grown, unknown, zero-sized, mismatched,
// or malformed payloads.
func TestAssertPersistentStorageGrown(t *testing.T) {
	valid := `{"devices":[{"name":"vda","size-bytes":2684354560}],"persistent":{"device":"/dev/vda4","disk-bytes":2684354560,"partition-bytes":1526726656,"filesystem-bytes":1526726656,"growth":"grown","project-quota":"enforced"}}`
	got, err := assertPersistentStorageGrown(valid)
	if err != nil {
		t.Fatalf("assertPersistentStorageGrown(valid): %v", err)
	}
	if got.DiskBytes != 2684354560 || got.PartitionBytes != 1526726656 || got.FilesystemBytes != 1526726656 {
		t.Fatalf("unexpected decoded sizes: %+v", got)
	}

	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "invalid-json", raw: `{`, want: "decode"},
		{name: "trailing-data", raw: valid + ` {}`, want: "trailing data"},
		{name: "omitted-persistent", raw: `{"devices":[]}`, want: "omitted persistent storage"},
		{name: "not-grown", raw: `{"persistent":{"disk-bytes":2000,"partition-bytes":1000,"filesystem-bytes":1000,"growth":"not-grown"}}`, want: `growth "not-grown"`},
		{name: "unknown-growth", raw: `{"persistent":{"growth":"unknown","growth-error":"probe failed"}}`, want: "probe failed"},
		{name: "zero-disk", raw: `{"persistent":{"disk-bytes":0,"partition-bytes":1000,"filesystem-bytes":1000,"growth":"grown"}}`, want: "zero disk-bytes"},
		{name: "zero-partition", raw: `{"persistent":{"disk-bytes":2000,"partition-bytes":0,"filesystem-bytes":0,"growth":"grown"}}`, want: "zero partition-bytes"},
		{name: "zero-fs", raw: `{"persistent":{"disk-bytes":2000,"partition-bytes":1000,"filesystem-bytes":0,"growth":"grown"}}`, want: "zero filesystem-bytes"},
		{name: "fs-mismatch", raw: `{"persistent":{"disk-bytes":2000,"partition-bytes":1000,"filesystem-bytes":900,"growth":"grown"}}`, want: "filesystem-bytes 900"},
		{name: "part-not-below-disk", raw: `{"persistent":{"disk-bytes":1000,"partition-bytes":1000,"filesystem-bytes":1000,"growth":"grown"}}`, want: "partition-bytes 1000 >= disk-bytes 1000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := assertPersistentStorageGrown(tc.raw)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

// VALIDATES: assertPersistentStorageNotGrown accepts a not-grown persistent
// storage report whose filesystem is strictly smaller than its disk, and
// rejects missing, grown, unknown, zero-sized, or full-disk payloads.
func TestAssertPersistentStorageNotGrown(t *testing.T) {
	valid := `{"persistent":{"device":"/dev/vda4","disk-bytes":2684354560,"partition-bytes":989855744,"filesystem-bytes":989855744,"growth":"not-grown","project-quota":"absent"}}`
	got, err := assertPersistentStorageNotGrown(valid)
	if err != nil {
		t.Fatalf("assertPersistentStorageNotGrown(valid): %v", err)
	}
	if got.Growth != "not-grown" || got.FilesystemBytes != 989855744 {
		t.Fatalf("unexpected decoded state: %+v", got)
	}

	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "omitted-persistent", raw: `{}`, want: "omitted persistent storage"},
		{name: "grown", raw: `{"persistent":{"disk-bytes":2000,"partition-bytes":1500,"filesystem-bytes":1500,"growth":"grown"}}`, want: `growth "grown"`},
		{name: "zero-disk", raw: `{"persistent":{"disk-bytes":0,"partition-bytes":1000,"filesystem-bytes":1000,"growth":"not-grown"}}`, want: "zero disk-bytes"},
		{name: "zero-partition", raw: `{"persistent":{"disk-bytes":2000,"partition-bytes":0,"filesystem-bytes":1000,"growth":"not-grown"}}`, want: "zero partition-bytes"},
		{name: "zero-fs", raw: `{"persistent":{"disk-bytes":2000,"partition-bytes":1000,"filesystem-bytes":0,"growth":"not-grown"}}`, want: "zero filesystem-bytes"},
		{name: "fs-not-below-disk", raw: `{"persistent":{"disk-bytes":1000,"partition-bytes":1000,"filesystem-bytes":1000,"growth":"not-grown"}}`, want: "filesystem-bytes 1000 >= disk-bytes 1000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := assertPersistentStorageNotGrown(tc.raw)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

// VALIDATES: doctor storage helpers require the exact warning/fix finding
// before growth and reject any lingering doctor-storage-not-grown entry after.
func TestAssertDoctorStorageChecks(t *testing.T) {
	notGrown := `{"diagnostics":[{"code":"doctor-storage-not-grown","severity":"warning","message":"smaller than disk","fix":"request system storage grow"}]}`
	if err := assertDoctorStorageNotGrown(notGrown); err != nil {
		t.Fatalf("assertDoctorStorageNotGrown(valid): %v", err)
	}
	if err := assertDoctorStorageGrown(notGrown); err == nil {
		t.Fatal("assertDoctorStorageGrown accepted a lingering finding")
	}

	empty := `{"diagnostics":[]}`
	if err := assertDoctorStorageGrown(empty); err != nil {
		t.Fatalf("assertDoctorStorageGrown(empty): %v", err)
	}
	if err := assertDoctorStorageNotGrown(empty); err == nil || !strings.Contains(err.Error(), "did not report") {
		t.Fatalf("expected missing finding error, got %v", err)
	}

	wrongSeverity := `{"diagnostics":[{"code":"doctor-storage-not-grown","severity":"error","message":"m","fix":"request system storage grow"}]}`
	if err := assertDoctorStorageNotGrown(wrongSeverity); err == nil || !strings.Contains(err.Error(), "severity") {
		t.Fatalf("expected severity error, got %v", err)
	}

	wrongFix := `{"diagnostics":[{"code":"doctor-storage-not-grown","severity":"warning","message":"m","fix":"show host | storage"}]}`
	if err := assertDoctorStorageNotGrown(wrongFix); err == nil || !strings.Contains(err.Error(), "fix") {
		t.Fatalf("expected fix error, got %v", err)
	}

	missingArray := `{}`
	if err := assertDoctorStorageNotGrown(missingArray); err == nil || !strings.Contains(err.Error(), "omitted a diagnostics array") {
		t.Fatalf("expected omitted diagnostics error, got %v", err)
	}
	if err := assertDoctorStorageGrown(missingArray); err == nil || !strings.Contains(err.Error(), "omitted a diagnostics array") {
		t.Fatalf("expected omitted diagnostics error, got %v", err)
	}
}

// VALIDATES: grow result and size-preservation helpers distinguish a real
// resize from an idempotent second run and detect changed sizes across reboot.
func TestAssertStorageGrowResultsAndSizes(t *testing.T) {
	first := `{"changed":true,"message":"persistent storage grown to the size of its disk","device":"/dev/vda4","disk-bytes":2684354560,"partition-bytes-before":989855744,"partition-bytes-after":1526726656,"filesystem-bytes-before":989855744,"filesystem-bytes-after":1526726656,"duration-ms":42}`
	if err := assertStorageGrowChanged(first); err != nil {
		t.Fatalf("assertStorageGrowChanged(first): %v", err)
	}
	if err := assertStorageGrowUnchanged(first); err == nil {
		t.Fatal("assertStorageGrowUnchanged accepted changed=true")
	}

	second := `{"changed":false,"message":"persistent storage already uses the whole disk","device":"/dev/vda4","disk-bytes":2684354560,"partition-bytes-before":1526726656,"partition-bytes-after":1526726656,"filesystem-bytes-before":1526726656,"filesystem-bytes-after":1526726656,"duration-ms":5}`
	if err := assertStorageGrowUnchanged(second); err != nil {
		t.Fatalf("assertStorageGrowUnchanged(second): %v", err)
	}
	if err := assertStorageGrowChanged(second); err == nil {
		t.Fatal("assertStorageGrowChanged accepted changed=false")
	}

	wrongMsg := `{"changed":false,"message":"no-op"}`
	if err := assertStorageGrowUnchanged(wrongMsg); err == nil || !strings.Contains(err.Error(), storageAlreadyGrownMessage) {
		t.Fatalf("expected already-grown message error, got %v", err)
	}

	noPartGrowth := `{"changed":true,"partition-bytes-before":1000,"partition-bytes-after":1000,"filesystem-bytes-before":900,"filesystem-bytes-after":1000}`
	if err := assertStorageGrowChanged(noPartGrowth); err == nil || !strings.Contains(err.Error(), "partition-bytes-after") {
		t.Fatalf("expected partition growth error, got %v", err)
	}

	noFSGrowth := `{"changed":true,"partition-bytes-before":1000,"partition-bytes-after":2000,"filesystem-bytes-before":1000,"filesystem-bytes-after":1000}`
	if err := assertStorageGrowChanged(noFSGrowth); err == nil || !strings.Contains(err.Error(), "filesystem-bytes-after") {
		t.Fatalf("expected filesystem growth error, got %v", err)
	}

	want := persistentStorageJSON{DiskBytes: 2684354560, PartitionBytes: 1526726656, FilesystemBytes: 1526726656}
	if err := assertPersistentSizesEqual(want, want, "after reboot"); err != nil {
		t.Fatalf("assertPersistentSizesEqual(equal): %v", err)
	}
	if err := assertPersistentSizesEqual(want, persistentStorageJSON{DiskBytes: 1, PartitionBytes: want.PartitionBytes, FilesystemBytes: want.FilesystemBytes}, "after reboot"); err == nil {
		t.Fatal("expected disk-bytes mismatch error")
	}
	if err := assertPersistentSizesEqual(want, persistentStorageJSON{DiskBytes: want.DiskBytes, PartitionBytes: 1, FilesystemBytes: want.FilesystemBytes}, "after reboot"); err == nil {
		t.Fatal("expected partition-bytes mismatch error")
	}
	if err := assertPersistentSizesEqual(want, persistentStorageJSON{DiskBytes: want.DiskBytes, PartitionBytes: want.PartitionBytes, FilesystemBytes: 1}, "after reboot"); err == nil {
		t.Fatal("expected filesystem-bytes mismatch error")
	}
}

// VALIDATES: reboot marker decoders extract boot-time-unix and uptime-seconds
// strictly and reject trailing data.
func TestDecodeRebootMarkers(t *testing.T) {
	bt, err := decodeKernelBootTime(`{"release":"7.3.0-ze","boot-time-unix":1766260000}`)
	if err != nil {
		t.Fatalf("decodeKernelBootTime: %v", err)
	}
	if bt != 1766260000 {
		t.Fatalf("boot-time-unix = %d, want 1766260000", bt)
	}
	if _, err := decodeKernelBootTime(`{"boot-time-unix":1} extra`); err == nil {
		t.Fatal("expected trailing data error from decodeKernelBootTime")
	}

	up, err := decodeHostUptime(`{"uptime-seconds":42,"healthy":true}`)
	if err != nil {
		t.Fatalf("decodeHostUptime: %v", err)
	}
	if up != 42 {
		t.Fatalf("uptime-seconds = %d, want 42", up)
	}
	if _, err := decodeHostUptime(`{"uptime-seconds":42} extra`); err == nil {
		t.Fatal("expected trailing data error from decodeHostUptime")
	}
}

// VALIDATES: replayPermJournal invokes e2fsck with -E journal_only -y <perm>,
// accepts exit codes 0 and 1, fails on other exit codes with the exit code and
// command output, and fails when e2fsck is missing.
func TestReplayPermJournal(t *testing.T) {
	const (
		perm         = "/tmp/import-perm.img"
		e2fsckName   = "e2fsck"
		e2fsckPath   = "/sbin/e2fsck"
		notFoundText = "not found"
	)
	wantArgs := []string{"-E", "journal_only", "-y", perm}
	lookE2fsck := func(name string) (string, error) {
		if name == e2fsckName {
			return e2fsckPath, nil
		}
		return "", errors.New(notFoundText)
	}

	for _, code := range []int{0, 1} {
		t.Run("exit-"+strconv.Itoa(code), func(t *testing.T) {
			installer := installTestInstaller(t, InstallKindHTTP)
			installer.ops.Look = lookE2fsck
			var gotSpec commandSpec
			installer.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
				gotSpec = spec
				return commandResult{Code: code}, nil
			}
			if err := installer.replayPermJournal(context.Background(), perm); err != nil {
				t.Fatalf("replayPermJournal(exit %d): %v", code, err)
			}
			if gotSpec.Name != e2fsckPath {
				t.Fatalf("tool = %q, want %s", gotSpec.Name, e2fsckPath)
			}
			if !slices.Equal(gotSpec.Args, wantArgs) {
				t.Fatalf("args = %v, want %v", gotSpec.Args, wantArgs)
			}
		})
	}

	t.Run("exit-4", func(t *testing.T) {
		installer := installTestInstaller(t, InstallKindHTTP)
		installer.ops.Look = lookE2fsck
		var gotSpec commandSpec
		installer.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
			gotSpec = spec
			return commandResult{Code: 4, Stdout: "out:", Stderr: "bad superblock"}, nil
		}
		err := installer.replayPermJournal(context.Background(), perm)
		if err == nil {
			t.Fatal("expected error for exit code 4, got nil")
		}
		if !slices.Equal(gotSpec.Args, wantArgs) {
			t.Fatalf("args = %v, want %v", gotSpec.Args, wantArgs)
		}
		for _, want := range []string{"exit 4", "out:", "bad superblock"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), want)
			}
		}
	})

	t.Run("missing-e2fsck", func(t *testing.T) {
		installer := installTestInstaller(t, InstallKindHTTP)
		installer.ops.Getenv = func(string) string { return "" }
		installer.ops.Look = func(string) (string, error) { return "", errors.New(notFoundText) }
		installer.ops.Run = func(context.Context, commandSpec) (commandResult, error) {
			t.Fatal("unexpected command execution when e2fsck is missing")
			return commandResult{}, nil
		}
		err := installer.replayPermJournal(context.Background(), perm)
		if err == nil {
			t.Fatal("expected error for missing e2fsck, got nil")
		}
		if !strings.Contains(err.Error(), e2fsckName) {
			t.Fatalf("error = %q, want mention of %s", err.Error(), e2fsckName)
		}
	})
}
