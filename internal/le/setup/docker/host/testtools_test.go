// Design: docs/architecture/appliance/docker-host.md -- the functional tests' tools the image carries.

package dockerhost

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// archiveFile is one regular file of a fixture archive.
type archiveFile struct {
	name string
	mode int64
	body string
}

// tarBytes answers an uncompressed tar of files, in order, with no directory
// member, as the upstream archives of Python and ExaBGP's package files are.
func tarBytes(t *testing.T, files []archiveFile) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := tar.NewWriter(&buffer)
	for _, file := range files {
		header := &tar.Header{Name: file.name, Mode: file.mode, Size: int64(len(file.body)), Typeflag: tar.TypeReg}
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(file.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// pythonArchiveFiles are the members of a small python-build-standalone
// static full archive of Python 3.12: the installed tree, with the
// directories the image leaves out, beside the build objects.
func pythonArchiveFiles() []archiveFile {
	return []archiveFile{
		{"python/install/bin/python3.12", 0o755, "python interpreter"},
		{"python/install/bin/pip3", 0o755, "pip launcher"},
		{"python/install/lib/python3.12/os.py", 0o644, "# os"},
		{"python/install/lib/python3.12/json/__init__.py", 0o644, "# json"},
		{"python/install/lib/python3.12/test/test_os.py", 0o644, "# the interpreter's tests"},
		{"python/install/lib/python3.12/site-packages/pip/__init__.py", 0o644, "# pip"},
		{"python/install/lib/python3.12/config-3.12-aarch64-linux-musl/libpython3.12.a", 0o644, "static library"},
		{"python/install/lib/tcl9.0/init.tcl", 0o644, "# tcl"},
		{"python/build/Modules/_io/fileio.o", 0o644, "build object"},
	}
}

// zstdBytes compresses data as python-build-standalone's archives are.
func zstdBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zipped, err := zstd.NewWriter(&buffer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zipped.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// gzipBytes compresses data as a GitHub source archive is.
func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zipped := gzip.NewWriter(&buffer)
	if _, err := zipped.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// pythonArchive is the fixture Python archive.
func pythonArchive(t *testing.T) []byte {
	t.Helper()
	return zstdBytes(t, tarBytes(t, pythonArchiveFiles()))
}

// exabgpArchiveFiles are the members of a small ExaBGP source archive: the
// package under the archive's one top-level directory, beside files that are
// not the package.
func exabgpArchiveFiles() []archiveFile {
	const top = "exabgp-0123456789abcdef/"
	return []archiveFile{
		{top + "pyproject.toml", 0o644, "[project]"},
		{top + "src/exabgp/__init__.py", 0o644, "# exabgp"},
		{top + "src/exabgp/application/main.py", 0o644, "def main(): return 0"},
		{top + "src/exabgp/py.typed", 0o644, ""},
		{top + "tests/unit/test_main.py", 0o644, "# ExaBGP's tests"},
	}
}

// exabgpArchive is the fixture ExaBGP archive.
func exabgpArchive(t *testing.T) []byte {
	t.Helper()
	return gzipBytes(t, tarBytes(t, exabgpArchiveFiles()))
}

// testToolArchives writes both fixture archives and answers them as the
// build hands them to the extra files tar.
func testToolArchives(t *testing.T) testTools {
	t.Helper()
	dir := t.TempDir()
	python := filepath.Join(dir, "python.tar.zst")
	writeFile(t, python, pythonArchive(t))
	exabgp := filepath.Join(dir, "exabgp.tar.gz")
	writeFile(t, exabgp, exabgpArchive(t))
	return testTools{pythonArchive: python, pythonSeries: "3.12", exabgpArchive: exabgp}
}

// readTarBody answers the bytes of one member of the tar at path.
func readTarBody(t *testing.T, path, member string) []byte {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only test file
	reader := tar.NewReader(file)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			t.Fatalf("%s holds no %s", path, member)
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name != member {
			continue
		}
		body, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
}

// TestDockerHostTestToolPayload builds the image through the recording
// builder and reads the extra files tar gok packs, the image's real contents.
//
// VALIDATES: the guest carries what a functional test that runs a Python
// helper, a `#!/usr/bin/env -S python3 -I` plugin or ExaBGP needs: the static
// interpreter as bin/python3, its library, ExaBGP in its site-packages, the
// exabgp command pip would write, and GNU env.
// PREVENTS: an image whose python3 has no library, an exabgp command that
// starts a module the image does not hold, and the interpreter's test suite,
// pip, the static library or the build objects carried into every image.
func TestDockerHostTestToolPayload(t *testing.T) {
	repo := fakeRepo(t)
	recorder := newRecordingBuilder(t)
	_, err := recorder.build(context.Background(), buildRequest{
		repo: repo, arch: "arm64", pins: fullPins(t), sizeGiB: imageSizeGiBDefault,
	})
	if err != nil {
		t.Fatal(err)
	}
	tarPath := filepath.Join(repo, "deploy", "appliance", "docker-host", "extrafiles_arm64.tar")
	members := readTar(t, tarPath)

	library := pythonGuestDir + "/lib/python3.12/"
	carried := map[string]int64{
		guestLibDir + "/env":                                 0o755,
		pythonGuestDir + "/bin/python3":                      0o755,
		exabgpLauncherMember:                                 0o755,
		library + "os.py":                                    0o644,
		library + "json/__init__.py":                         0o644,
		library + "site-packages/exabgp/__init__.py":         0o644,
		library + "site-packages/exabgp/application/main.py": 0o644,
		library + "site-packages/exabgp/py.typed":            0o644,
		pythonGuestDir + "/":                                 0o755,
		pythonGuestDir + "/bin/":                             0o755,
		library + "json/":                                    0o755,
		library + "site-packages/exabgp/application/":        0o755,
	}
	for name, mode := range carried {
		header, found := members[name]
		if !found {
			t.Errorf("extra files lack %s", name)
			continue
		}
		if header.Mode != mode {
			t.Errorf("%s mode = %o, want %o", name, header.Mode, mode)
		}
		if header.Uid != 0 {
			t.Errorf("%s uid = %d, want root", name, header.Uid)
		}
		if header.Gid != 0 {
			t.Errorf("%s gid = %d, want root", name, header.Gid)
		}
	}
	for name := range members {
		for _, leftOut := range []string{"/test/", "/pip", "/config-", "/tcl9.0/", "/build/", "/tests/", "pyproject.toml"} {
			if strings.Contains(name, leftOut) {
				t.Errorf("extra files carry %s, which the image leaves out (%s)", name, leftOut)
			}
		}
	}

	launcher := string(readTarBody(t, tarPath, exabgpLauncherMember))
	if want := "#!/usr/lib/ze-docker-host/python/bin/python3\n"; !strings.HasPrefix(launcher, want) {
		t.Errorf("the exabgp command starts %q, want the image's own interpreter %q", launcher, want)
	}
	if want := "from exabgp.application.main import main"; !strings.Contains(launcher, want) {
		t.Errorf("the exabgp command %q does not start ExaBGP's declared script (%s)", launcher, want)
	}
}

// TestTestToolsRefuseAnArchiveThatIsNotTheirs hands the extra files tar an
// archive of each tool that lacks what the image runs, and requires a refusal
// naming the pin to check.
//
// VALIDATES: a pin whose url names another archive (the dynamic Python build,
// another release series, a repository that is not ExaBGP) stops the build.
// PREVENTS: an image whose python3 or exabgp link points at nothing, found
// only when a test in the guest fails to start.
func TestTestToolsRefuseAnArchiveThatIsNotTheirs(t *testing.T) {
	cases := []struct {
		name   string
		python []archiveFile
		exabgp []archiveFile
		want   string
	}{
		{
			name:   "python of another series",
			python: []archiveFile{{"python/install/bin/python3.15", 0o755, "x"}, {"python/install/lib/python3.15/os.py", 0o644, "x"}},
			exabgp: exabgpArchiveFiles(),
			want:   "check the python url and version",
		},
		{
			name:   "python with no library",
			python: []archiveFile{{"python/install/bin/python3.12", 0o755, "x"}},
			exabgp: exabgpArchiveFiles(),
			want:   "has no library",
		},
		{
			name:   "an archive that is not ExaBGP",
			python: pythonArchiveFiles(),
			exabgp: []archiveFile{{"other-1.0/src/other/__init__.py", 0o644, "x"}},
			want:   "check the exabgp url",
		},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		tools := testTools{
			pythonArchive: filepath.Join(dir, "python.tar.zst"),
			pythonSeries:  "3.12",
			exabgpArchive: filepath.Join(dir, "exabgp.tar.gz"),
		}
		writeFile(t, tools.pythonArchive, zstdBytes(t, tarBytes(t, tc.python)))
		writeFile(t, tools.exabgpArchive, gzipBytes(t, tarBytes(t, tc.exabgp)))
		members := &memberWriter{archive: tar.NewWriter(io.Discard), dirs: map[string]bool{}}
		err := copyTestTools(members, tools)
		if err == nil {
			t.Errorf("%s: the extra files tar accepted it", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: refusal %q does not say %q", tc.name, err, tc.want)
		}
		if !strings.Contains(err.Error(), PinFile) {
			t.Errorf("%s: refusal %q does not name the pin file", tc.name, err)
		}
	}
}

// toolPins writes a pin file whose test tool sums are the ones given.
func toolPins(t *testing.T, pythonARM64, pythonAMD64, exabgp string) *Pins {
	t.Helper()
	sum := strings.Repeat("a", 64)
	body := `{"builder": "alpine@sha256:` + strings.Repeat("b", 64) + `",
"downloads": [
 {"name": "docker", "version": "29.9.2", "arch": "arm64", "url": "https://example.invalid/docker-arm64.tgz", "sha256": "` + sum + `"},
 {"name": "docker", "version": "29.9.2", "arch": "amd64", "url": "https://example.invalid/docker-amd64.tgz", "sha256": "` + sum + `"},
 {"name": "python", "version": "3.12.16", "arch": "arm64", "url": "https://example.invalid/python-arm64.tar.zst", "sha256": "` + pythonARM64 + `"},
 {"name": "python", "version": "3.12.16", "arch": "amd64", "url": "https://example.invalid/python-amd64.tar.zst", "sha256": "` + pythonAMD64 + `"},
 {"name": "exabgp", "version": "0123456789abcdef", "url": "https://example.invalid/0123456789abcdef.tar.gz", "sha256": "` + exabgp + `"}],
"sources": []}`
	path := filepath.Join(t.TempDir(), "binaries.json")
	writeFile(t, path, []byte(body))
	pins, err := LoadPins(path)
	if err != nil {
		t.Fatalf("LoadPins: %v", err)
	}
	return pins
}

// TestImageKeyCoversTheTestTools changes one test tool pin at a time and
// compares the arm64 image key with the unchanged one.
//
// VALIDATES: a new Python or ExaBGP pin gives a new image key, so the cached
// image is not booted with the old tools; a download with no arch serves
// every arch; a pin of the other arch leaves this arch's key alone.
// PREVENTS: a bumped test tool that no guest ever runs, because the cache
// still answers the image built before the bump.
func TestImageKeyCoversTheTestTools(t *testing.T) {
	sumA, sumB := strings.Repeat("c", 64), strings.Repeat("d", 64)
	inputs := KeyInputs{Arch: "arm64", KernelKey: "kernel", SourceDigest: "source"}
	key := func(pins *Pins) string {
		t.Helper()
		answer, err := ImageKey(pins, inputs)
		if err != nil {
			t.Fatalf("ImageKey: %v", err)
		}
		return answer
	}
	base := key(toolPins(t, sumA, sumA, sumA))
	if other := key(toolPins(t, sumB, sumA, sumA)); other == base {
		t.Error("a new arm64 Python pin kept the arm64 image key")
	}
	if other := key(toolPins(t, sumA, sumA, sumB)); other == base {
		t.Error("a new ExaBGP pin kept the arm64 image key")
	}
	if other := key(toolPins(t, sumA, sumB, sumA)); other != base {
		t.Error("a new amd64 Python pin changed the arm64 image key")
	}

	pins := toolPins(t, sumA, sumB, sumA)
	for _, arch := range pinArches {
		pin, err := pins.Download(exabgpPinName, arch)
		if err != nil {
			t.Fatalf("the download with no arch does not serve %s: %v", arch, err)
		}
		if pin.Arch != "" {
			t.Errorf("%s got the exabgp entry of arch %q, want the one with no arch", arch, pin.Arch)
		}
	}
	amd64, err := pins.Download(pythonPinName, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if amd64.SHA256 != sumB {
		t.Errorf("amd64 got the Python pin %s, want its own %s", amd64.SHA256, sumB)
	}
}

// TestPythonSeries reads the library directory's series from a pinned
// version, and refuses a version that names none.
//
// VALIDATES: 3.12.16 names python3.12, and a version with no minor or patch
// part, or one that is not numbers, is refused with the pin file's path.
// PREVENTS: a mistyped version copying no library, or one outside the
// archive's install tree.
func TestPythonSeries(t *testing.T) {
	pins := toolPins(t, strings.Repeat("c", 64), strings.Repeat("c", 64), strings.Repeat("c", 64))
	cases := []struct {
		version string
		want    string
	}{
		{"3.12.16", "3.12"},
		{"3.15.2", "3.15"},
		{"3.12", ""},
		{"3", ""},
		{"three.12.1", ""},
		{"3.x.1", ""},
		{"../3.1", ""},
	}
	for _, tc := range cases {
		got, err := pythonSeries(pins, Pin{Name: pythonPinName, Version: tc.version})
		if tc.want == "" {
			if err == nil {
				t.Errorf("version %q was read as series %q, want a refusal", tc.version, got)
				continue
			}
			if !strings.Contains(err.Error(), pins.Path()) {
				t.Errorf("version %q: refusal %q does not name the pin file", tc.version, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("version %q: %v", tc.version, err)
			continue
		}
		if got != tc.want {
			t.Errorf("version %q series = %q, want %q", tc.version, got, tc.want)
		}
	}
}

// exabgpTestCarrier is the functional test that runs real ExaBGP as its BGP
// peer in the guest, from the repository root. It declares the ExaBGP commit
// and the Python series it is proven against.
const exabgpTestCarrier = "test/plugin/bgpls-vpn-exabgp-single.ci"

// TestPinnedTestToolsAreTheOnesTheTestNames reads the repository's pin file
// and the functional test that runs ExaBGP, and compares what the image
// carries with what that test says it runs against.
//
// VALIDATES: the image's `exabgp` is the commit the test's uv fallback names
// and its header calls its oracle, on the Python series that fallback names;
// both arches carry one Python; every source the static recipe builds is
// pinned.
// PREVENTS: the test's pin bumped while the guest still runs the old ExaBGP,
// so a guest run proves a statement about a commit it never ran.
func TestPinnedTestToolsAreTheOnesTheTestNames(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "..")
	pins, err := LoadPins(filepath.Join(root, PinFile))
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := os.ReadFile(filepath.Join(root, exabgpTestCarrier))
	if err != nil {
		t.Fatal(err)
	}

	exabgp, err := pins.Download(exabgpPinName, archAMD64)
	if err != nil {
		t.Fatal(err)
	}
	commit := regexp.MustCompile(`exabgp @ git\+https://github\.com/Exa-Networks/exabgp@([0-9a-f]{40})`).FindSubmatch(carrier)
	if commit == nil {
		t.Fatalf("%s no longer names an ExaBGP commit for uv: update this test to read its new pin", exabgpTestCarrier)
	}
	if exabgp.Version != string(commit[1]) {
		t.Errorf("%s pins exabgp %s, but %s runs against %s: bump both together", PinFile, exabgp.Version, exabgpTestCarrier, commit[1])
	}
	if !strings.Contains(exabgp.URL, exabgp.Version) {
		t.Errorf("the exabgp url %s does not name its version %s", exabgp.URL, exabgp.Version)
	}

	series := regexp.MustCompile(`uv run --no-project --python (\d+\.\d+)`).FindSubmatch(carrier)
	if series == nil {
		t.Fatalf("%s no longer names a Python series for uv: update this test to read its new pin", exabgpTestCarrier)
	}
	for _, arch := range pinArches {
		python, err := pins.Download(pythonPinName, arch)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pythonSeries(pins, python)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(series[1]) {
			t.Errorf("%s pins Python %s for %s, but %s runs ExaBGP on %s", PinFile, python.Version, arch, exabgpTestCarrier, series[1])
		}
		if !strings.Contains(python.URL, python.Version) {
			t.Errorf("the %s python url %s does not name its version %s", arch, python.URL, python.Version)
		}
	}

	sources := map[string]bool{}
	for _, source := range pins.Sources() {
		sources[source.Name] = true
	}
	for _, name := range staticSourceNames {
		if !sources[name] {
			t.Errorf("%s pins no %s source, which the static recipe builds", PinFile, name)
		}
	}
}
