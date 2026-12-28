package programbundle

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestCommandUsesBundledLoader(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	m := validTestManifest(payload)
	bundleDir := filepath.Join(t.TempDir(), "example-daemon", "runtime")

	bin, args, err := Command(bundleDir, m, "-c", "/run/example/startup.conf")
	if err != nil {
		t.Fatalf("Command: %v", err)
	}

	wantBin := filepath.Join(bundleDir, "lib", "ld-linux.so.2")
	wantArgs := []string{
		"--library-path",
		filepath.Join(bundleDir, "lib"),
		"--argv0",
		"example-daemon",
		filepath.Join(bundleDir, "bin", "example-daemon"),
		"-c",
		"/run/example/startup.conf",
	}
	if bin != wantBin {
		t.Fatalf("bin = %q, want %q", bin, wantBin)
	}
	if !slices.Equal(args, wantArgs) {
		t.Fatalf("args = %v, want %v", args, wantArgs)
	}
}

func TestCommandForProgramWithoutLoader(t *testing.T) {
	payload := []byte("static-go-stub")
	m := validTestManifest(payload)
	m.Loader = ""
	m.LoaderArgv0 = ""
	m.LibDir = ""
	m.Files = []ManifestFile{
		{Path: "bin/example-daemon", Type: EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: testSHA256(payload)},
	}
	bundleDir := filepath.Join(t.TempDir(), "example-daemon")

	bin, args, err := Command(bundleDir, m, "-c", "/tmp/stub.conf")
	if err != nil {
		t.Fatalf("Command: %v", err)
	}

	wantBin := filepath.Join(bundleDir, "bin", "example-daemon")
	wantArgs := []string{"-c", "/tmp/stub.conf"}
	if bin != wantBin {
		t.Fatalf("bin = %q, want %q", bin, wantBin)
	}
	if !slices.Equal(args, wantArgs) {
		t.Fatalf("args = %v, want %v", args, wantArgs)
	}
}
