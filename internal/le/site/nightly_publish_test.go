// Design: third_party/unkernel/README.md -- the nightly site the publication steps write
// Related: nightly_carry_test.go -- the carry-forward and the site index

package site

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	buildpreview "github.com/ze-software/ze/internal/le/build/preview"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	nightlyBuildJSON  = "build.json"
	nightlyChecksums  = "SHA256SUMS"
	nightlyIndexHTML  = "index.html"
	nightlyLabImage   = "unkernel-base.wasm"
	nightlyLabRecord  = "unkernel-base.json"
	nightlyIdentity   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	nightlyBuildDir   = "0123456789ab"
	nightlyImageLimit = 100 * 1024 * 1024
	nightlyLabArchive = "ze-linux-arm64-lab.tar.gz"
)

// nightlyRoot answers the checkout the publication script lives in.
func nightlyRoot(t *testing.T) string {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// nightlyRun runs one command of third_party/unkernel/nightly.py with env
// added to the test's environment, and answers its combined output.
func nightlyRun(t *testing.T, env []string, args ...string) (string, error) {
	t.Helper()
	script := filepath.Join(nightlyRoot(t), "third_party", "unkernel", "nightly.py")
	command := exec.CommandContext(t.Context(), "python3", append([]string{"-I", script}, args...)...)
	command.Env = append(os.Environ(), env...)
	output, err := command.CombinedOutput()
	return string(output), err
}

// nightlyGit runs a git read in the checkout and answers its trimmed output.
func nightlyGit(t *testing.T, args ...string) (string, error) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", nightlyRoot(t)}, args...)...)
	output, err := command.Output()
	return strings.TrimSpace(string(output)), err
}

func nightlyHead(t *testing.T) string {
	t.Helper()
	head, err := nightlyGit(t, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("read the checkout's commit: %v", err)
	}
	return head
}

func nightlySum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func nightlyFileSum(t *testing.T, path string) string {
	t.Helper()
	// The boundary test hashes a 100 MiB image, so stream it.
	file, err := os.Open(path) //nolint:gosec // a file under the test's own temporary directory
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func nightlyWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// nightlyFiles answers every regular file under root as a sorted list of
// slash-separated relative paths.
func nightlyFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

// nightlyTarGz packs files, in the order given, into a gzip tar archive.
func nightlyTarGz(t *testing.T, names []string, files map[string][]byte) []byte {
	t.Helper()
	var packed bytes.Buffer
	zip := gzip.NewWriter(&packed)
	archive := tar.NewWriter(zip)
	for _, name := range names {
		data := files[name]
		if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	return packed.Bytes()
}

// nightlyChecksumLines parses a SHA256SUMS file into name and digest,
// failing on any line not in sha256sum's format.
func nightlyChecksumLines(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a file the script wrote under the test's temporary directory
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`^([0-9a-f]{64}) {2}(\S+)$`)
	sums := map[string]string{}
	for text := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		matched := line.FindStringSubmatch(text)
		if matched == nil {
			t.Fatalf("%s holds the line %q, not in sha256sum's format", path, text)
		}
		if _, repeated := sums[matched[2]]; repeated {
			t.Fatalf("%s lists %s twice", path, matched[2])
		}
		sums[matched[2]] = matched[1]
	}
	return sums
}

// nightlyCheckSums checks that root's SHA256SUMS lists every other file of
// root with its digest, and nothing else.
func nightlyCheckSums(t *testing.T, root string) {
	t.Helper()
	sums := nightlyChecksumLines(t, filepath.Join(root, nightlyChecksums))
	var listed []string
	for name, digest := range sums {
		listed = append(listed, name)
		if got := nightlyFileSum(t, filepath.Join(root, filepath.FromSlash(name))); got != digest {
			t.Errorf("SHA256SUMS lists %s as %s, the file has %s", name, digest, got)
		}
	}
	slices.Sort(listed)
	want := slices.DeleteFunc(nightlyFiles(t, root), func(name string) bool { return name == nightlyChecksums })
	if !slices.Equal(listed, want) {
		t.Errorf("SHA256SUMS lists %v, the directory holds %v", listed, want)
	}
}

type nightlyFile struct {
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// nightlyCheckEntries checks that every entry names a file of root with its
// size and digest, in the order of names.
func nightlyCheckEntries(t *testing.T, root string, entries []nightlyFile, names []string) {
	t.Helper()
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name)
		path := filepath.Join(root, filepath.FromSlash(entry.Name))
		info, err := os.Stat(path)
		if err != nil {
			t.Errorf("build.json lists %s: %v", entry.Name, err)
			continue
		}
		if info.Size() != entry.Bytes {
			t.Errorf("build.json gives %s %d bytes, the file has %d", entry.Name, entry.Bytes, info.Size())
		}
		if sum := nightlyFileSum(t, path); sum != entry.SHA256 {
			t.Errorf("build.json gives %s the SHA-256 %s, the file has %s", entry.Name, entry.SHA256, sum)
		}
	}
	if !slices.Equal(got, names) {
		t.Errorf("build.json lists the files %v, want %v", got, names)
	}
}

// nightlyDecode reads a build.json into value, refusing any key value lacks.
func nightlyDecode(t *testing.T, path string, value any) {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a file the script wrote under the test's temporary directory
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// nightlyBundle is a preview bundle laid out as ./le build preview run writes
// one: per-architecture binaries and archives, the lab's binary, the VPP pin and
// its source archive, manifest.json and SHA256SUMS. The lab's binary is a real
// arm64 ELF executable (nightlyArm64ELF), which publish-ze strips for the lab
// archive. The arm64 binary people install holds other bytes.
type nightlyBundle struct {
	dir       string
	manifest  []byte
	archives  map[string]string
	labBinary []byte
}

// nightlyArm64ELF builds a small Go program for linux/arm64 with the patched
// toolchain and answers the binary: a real arm64 ELF executable with a symbol
// table and compressed DWARF, laid out by Go's linker as the preview's ze is,
// its section header table inside the first PT_LOAD segment and its .bss and
// .noptrbss SHT_NOBITS (third_party/unkernel/README.md, Facts, the preview
// ELF and SHT_NOBITS rows). The test fails when that layout is not there, so
// a strip test never runs on a fixture that lacks what it checks.
func nightlyArm64ELF(t *testing.T) []byte {
	t.Helper()
	toolchain, err := gotoolchain.New(nightlyRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	nightlyWrite(t, filepath.Join(dir, "main.go"), []byte("package main\n\nvar version = \"dev\"\n\nvar counted [4096]int\n\nfunc main() {\n\tcounted[len(version)]++\n\tprintln(version, counted[3])\n}\n"))
	program := filepath.Join(dir, "ze")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-buildvcs=false", "-o", program, "main.go") //nolint:gosec // the test owns its fixture, output and compiler arguments
	build.Dir = dir
	build.Env = append(toolchain.EnvironmentContext(t.Context(), gotoolchain.EnvOptions{GOOS: "linux", GOARCH: "arm64"}),
		"GO111MODULE=off", "GOWORK=off", "GOENV=off", "GOFLAGS=-trimpath", "GOEXPERIMENT=", "GOARM64=v8.0", "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile the arm64 fixture binary: %v\n%s", err, output)
	}
	data, err := os.ReadFile(program) //nolint:gosec // the binary the test just built
	if err != nil {
		t.Fatal(err)
	}
	file, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the arm64 fixture binary is not an ELF file: %v", err)
	}
	if file.Machine != elf.EM_AARCH64 || file.Class != elf.ELFCLASS64 || file.ByteOrder != binary.LittleEndian {
		t.Fatalf("the fixture binary is %v %v %v, want a 64-bit little-endian arm64 ELF file", file.Machine, file.Class, file.ByteOrder)
	}
	if file.Section(".symtab") == nil {
		t.Fatal("the arm64 fixture binary has no .symtab, so the strip has nothing to remove")
	}
	nobits := 0
	for _, section := range file.Sections {
		if section.Type == elf.SHT_NOBITS && section.Flags&elf.SHF_ALLOC != 0 {
			nobits++
		}
	}
	if nobits == 0 {
		t.Fatal("the arm64 fixture binary has no alloc SHT_NOBITS section, so the check that skips them is not exercised")
	}
	sectionTable := binary.LittleEndian.Uint64(data[40:48])
	inFirstLoad := false
	for _, prog := range file.Progs {
		if prog.Type != elf.PT_LOAD {
			continue
		}
		inFirstLoad = prog.Off == 0 && sectionTable < prog.Filesz
		break
	}
	if !inFirstLoad {
		t.Fatalf("the arm64 fixture binary's section header table at %d is not in its first loaded segment, as the preview's ze holds it", sectionTable)
	}
	return data
}

// writeNightlyBundle writes a bundle prepared at commit, from uncommitted
// changes when dirty is set.
func writeNightlyBundle(t *testing.T, commit string, dirty bool) nightlyBundle {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	digest := strings.Repeat("ab", 32)
	source := buildpreview.Source{
		Commit:    commit,
		Dirty:     dirty,
		Digest:    digest,
		BuildDate: "2026-12-16T01:02:03Z",
		Toolchain: "go1.27.4",
		Tags:      []string{"ze_core", "ze_vpp_runtime"},
		VPP:       &buildpreview.VPP{Version: nightlyVPPVersion},
		Inputs:    []buildpreview.Input{{Path: "go.mod", SHA256: strings.Repeat("cd", 32)}},
	}
	// The name the preview producer gives a clean build of 2026-12-16, the
	// first of Wednesday of ISO week 51.
	version := "nightly-26.51.30"
	if dirty {
		version += "-dirty"
	}
	manifest := buildpreview.Manifest{Schema: 1, Channel: "preview", Version: version, Source: source}
	bundle := nightlyBundle{dir: dir, archives: map[string]string{}, labBinary: nightlyArm64ELF(t)}
	// publish-ze copies both archives and strips only the lab's binary.
	binaries := map[string][]byte{"amd64": bytes.Repeat([]byte{'a'}, 3001), "arm64": bytes.Repeat([]byte{'b'}, 3002)}
	for _, arch := range []string{"amd64", "arm64"} {
		name := "ze-" + version + "-linux-" + arch
		program := binaries[arch]
		// The preview producer's own layout: the launcher, then the version's files.
		const versionDir = "usr/local/lib/ze/26.51.30/"
		archive := nightlyTarGz(t, []string{nightlyLauncher, versionDir + "LICENSE", versionDir + "README.md", versionDir + "ze"}, map[string][]byte{
			nightlyLauncher: []byte("#!/bin/sh\n"), versionDir + "LICENSE": []byte("licence\n"),
			versionDir + "README.md": []byte("install " + arch + "\n"), versionDir + "ze": program,
		})
		nightlyWrite(t, filepath.Join(dir, name), program)
		nightlyWrite(t, filepath.Join(dir, name+".tar.gz"), archive)
		manifest.Artifacts = append(manifest.Artifacts,
			buildpreview.Artifact{File: name, Kind: "binary", OS: "linux", Arch: arch, SHA256: nightlySum(program)},
			buildpreview.Artifact{File: name + ".tar.gz", Kind: "archive", OS: "linux", Arch: arch, SHA256: nightlySum(archive)})
		bundle.archives[arch] = name + ".tar.gz"
	}
	for _, extra := range []struct {
		artifact buildpreview.Artifact
		data     []byte
	}{
		{buildpreview.Artifact{File: "ze-" + version + "-linux-arm64-lab", Kind: "lab-binary", OS: "linux", Arch: "arm64"}, bundle.labBinary},
		{buildpreview.Artifact{File: "vpp-bundle.json", Kind: "vpp-pin"}, nightlyVPPPin(t)},
		{buildpreview.Artifact{File: nightlyVPPSource, Kind: "vpp-source"}, []byte(nightlyVPPSourceBody)},
	} {
		nightlyWrite(t, filepath.Join(dir, extra.artifact.File), extra.data)
		extra.artifact.SHA256 = nightlySum(extra.data)
		manifest.Artifacts = append(manifest.Artifacts, extra.artifact)
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, '\n')
	bundle.manifest = body
	nightlyWrite(t, filepath.Join(dir, "manifest.json"), bundle.manifest)
	var sums strings.Builder
	for _, artifact := range manifest.Artifacts {
		sums.WriteString(artifact.SHA256)
		sums.WriteString("  ")
		sums.WriteString(artifact.File)
		sums.WriteString("\n")
	}
	sums.WriteString(nightlySum(bundle.manifest))
	sums.WriteString("  manifest.json\n")
	nightlyWrite(t, filepath.Join(dir, nightlyChecksums), []byte(sums.String()))
	return bundle
}

type nightlyZeBuild struct {
	Project             string        `json:"project"`
	Version             string        `json:"version"`
	Commit              string        `json:"commit"`
	BuildDate           string        `json:"build-date"`
	Files               []nightlyFile `json:"files"`
	ZeBinaryBytes       int64         `json:"ze-binary-bytes"`
	LabConfigBytes      int64         `json:"lab-config-bytes"`
	PreviewManifestNote string        `json:"preview-manifest-note"`
	VPPVersion          string        `json:"vpp-version"`
	VPPSources          []nightlyVPP  `json:"vpp-sources"`
}

// nightlyLabConfigs answers the entries of the lab configs archive: each
// path with its mode, and each file's content.
func nightlyLabConfigs(t *testing.T, path string) (map[string]int64, map[string]string) {
	t.Helper()
	file, err := os.Open(path) //nolint:gosec // a file the script wrote under the test's temporary directory
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	zip, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	archive := tar.NewReader(zip)
	modes := map[string]int64{}
	contents := map[string]string{}
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Uid != 0 || header.Gid != 0 {
			t.Errorf("%s is owned by %d:%d, want 0:0", header.Name, header.Uid, header.Gid)
		}
		modes[header.Name] = header.Mode
		if header.Typeflag == tar.TypeReg {
			data, err := io.ReadAll(archive)
			if err != nil {
				t.Fatal(err)
			}
			contents[header.Name] = string(data)
		}
	}
	return modes, contents
}

// VALIDATES: AC-1 and AC-10, the Ze publication step on a checked preview
// bundle writes ze/ as the site layout declares: fixed-name archives byte for
// byte the versioned ones, the lab's stripped arm64 archive, the lab configs
// derived from the quickstart of the bundle's commit, the preview manifest
// unchanged, build.json, index.html generated from it, and SHA256SUMS over
// every other file. The bundle's arm64 binary is a real arm64 ELF executable,
// stripped by the real llvm-strip found as publish-ze finds it (LLVM_CONFIG,
// or the llvm-config on PATH); the lab archive holds the arm64 archive's
// members, every one byte for byte but ze, whose strip meets the invariant
// nightlyCheckStripped states, and ze-binary-bytes is that ze's size.
// PREVENTS: a nightly whose fixed names, checksums or descriptor disagree with
// the bundle the preview producer checked, and a lab Ze that is anything but
// the checked binary less its debug sections, .symtab and .strtab.
func TestNightlySiteLayout(t *testing.T) {
	commit := nightlyHead(t)
	bundle := writeNightlyBundle(t, commit, false)
	site := filepath.Join(t.TempDir(), "site")
	if output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site); err != nil {
		t.Fatalf("publish-ze: %v\n%s", err, output)
	}
	ze := filepath.Join(site, "ze")
	want := []string{nightlyChecksums, nightlyBuildJSON, nightlyIndexHTML, "preview-manifest.json",
		"ze-lab-configs.tar.gz", "ze-linux-amd64.tar.gz", "ze-linux-arm64.tar.gz", nightlyLabArchive, nightlyVPPSource}
	slices.Sort(want)
	if got := nightlyFiles(t, ze); !slices.Equal(got, want) {
		t.Fatalf("ze/ holds %v, want %v", got, want)
	}
	if got := nightlyFiles(t, site); len(got) != len(want) {
		t.Errorf("the site holds %v, want only the ze/ directory", got)
	}
	for arch, versioned := range bundle.archives {
		published, err := os.ReadFile(filepath.Join(ze, "ze-linux-"+arch+".tar.gz")) //nolint:gosec // test output
		if err != nil {
			t.Fatal(err)
		}
		original, err := os.ReadFile(filepath.Join(bundle.dir, versioned)) //nolint:gosec // test fixture
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(published, original) {
			t.Errorf("ze-linux-%s.tar.gz differs from the bundle's %s", arch, versioned)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(ze, "preview-manifest.json")) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifest, bundle.manifest) {
		t.Errorf("preview-manifest.json differs from the bundle's manifest.json")
	}
	nightlyCheckSums(t, ze)

	modes, configs := nightlyLabConfigs(t, filepath.Join(ze, "ze-lab-configs.tar.gz"))
	// A tar directory entry's name ends in a slash. The guest image created
	// these directories 755 and the launcher starts each daemon in its own.
	wantModes := map[string]int64{"etc/ze-lab/": 0o755, "etc/ze-lab/Ze1/": 0o755, "etc/ze-lab/Ze1/ze.conf": 0o600,
		"etc/ze-lab/Ze2/": 0o755, "etc/ze-lab/Ze2/ze.conf": 0o600}
	if len(modes) != len(wantModes) {
		t.Errorf("the lab configs archive holds %v, want %v", modes, wantModes)
	}
	for name, mode := range wantModes {
		if got, found := modes[name]; !found || got != mode {
			t.Errorf("the lab configs archive holds %s with mode %o (present %v), want %o", name, got, found, mode)
		}
	}
	verifier := `password "$2a$10$d3UTIlix5z62bXW6nMuDvOpMVCpSQI1oXx1KcHgHTOzh8CcBwFMsS"`
	for router, markers := range map[string][]string{
		"Ze1": {"host Ze1", "port 2200", "peer Ze2 {", "connect false", verifier},
		"Ze2": {"host Ze2", "port 2222", "peer Ze1 {", "accept false", verifier},
	} {
		config := configs["etc/ze-lab/"+router+"/ze.conf"]
		for _, marker := range markers {
			if !strings.Contains(config, marker) {
				t.Errorf("the %s lab config lacks %q:\n%s", router, marker, config)
			}
		}
		if strings.Contains(config, "plaintext-password") {
			t.Errorf("the %s lab config keeps the quickstart's plaintext password", router)
		}
	}

	var build nightlyZeBuild
	nightlyDecode(t, filepath.Join(ze, nightlyBuildJSON), &build)
	version := "nightly-26.51.30"
	if build.Project != "ze" || build.Version != version || build.Commit != commit || build.BuildDate != "2026-12-16T01:02:03Z" {
		t.Errorf("build.json names %q %q %q %q, want ze %q %q 2026-12-16T01:02:03Z",
			build.Project, build.Version, build.Commit, build.BuildDate, version, commit)
	}
	nightlyCheckEntries(t, ze, build.Files, []string{"ze-linux-amd64.tar.gz", "ze-linux-arm64.tar.gz",
		nightlyLabArchive, "ze-lab-configs.tar.gz", "preview-manifest.json", nightlyVPPSource})
	stripped := nightlyCheckLabArchive(t, filepath.Join(bundle.dir, bundle.archives["arm64"]), filepath.Join(ze, nightlyLabArchive))
	nightlyCheckStripped(t, bundle.labBinary, stripped)
	if build.ZeBinaryBytes != int64(len(stripped)) {
		t.Errorf("build.json gives the lab's ze %d bytes, the lab archive's stripped ze has %d", build.ZeBinaryBytes, len(stripped))
	}
	configBytes := int64(len(configs["etc/ze-lab/Ze1/ze.conf"]) + len(configs["etc/ze-lab/Ze2/ze.conf"]))
	if build.LabConfigBytes != configBytes {
		t.Errorf("build.json gives the lab configs %d bytes, the archive holds %d", build.LabConfigBytes, configBytes)
	}
	for _, phrase := range []string{"preview-manifest.json", `"published": false`, "not a signed release", "unsigned development build"} {
		if !strings.Contains(build.PreviewManifestNote, phrase) {
			t.Errorf("preview-manifest-note lacks %q: %s", phrase, build.PreviewManifestNote)
		}
	}

	page, err := os.ReadFile(filepath.Join(ze, nightlyIndexHTML)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	text := string(page)
	phrases := []string{"unsigned development build", "<code>main</code>", "rebuilt each night", "It is not a release",
		build.Commit, build.Version, build.BuildDate, "sha256sum --check", "sudo /usr/local/bin/ze install",
		"<code>" + nightlyLabArchive + "</code> is the homepage router lab", "it is not the download to install",
		strings.NewReplacer(`"`, "&quot;", "'", "&#x27;").Replace(build.PreviewManifestNote)}
	for _, entry := range build.Files {
		phrases = append(phrases, `href="`+entry.Name+`"`, entry.SHA256, ">"+strconv.FormatInt(entry.Bytes, 10)+"<")
	}
	for _, phrase := range phrases {
		if !strings.Contains(text, phrase) {
			t.Errorf("ze/index.html lacks %q", phrase)
		}
	}
	nightlyCheckWebsiteDesign(t, "ze/index.html", text)
	nightlyCheckZeDownloads(t, text, build.Files)
}

// nightlyCheckZeDownloads checks the download section ze/index.html opens
// with: both Linux builds, each named by its platform in words, a plain link
// to its archive that needs no script, its size and SHA-256; the commands
// that fetch, verify and install each one; and the router lab's files kept
// out of the choice and described in the full list as the router lab's.
func nightlyCheckZeDownloads(t *testing.T, page string, files []nightlyFile) {
	t.Helper()
	start := strings.Index(page, `<h2 id="download">`)
	verify := strings.Index(page, `<h2 id="verify-and-install">`)
	list := strings.Index(page, `<h2 id="files">`)
	if start < 0 || verify < start || list < verify {
		t.Fatalf("ze/index.html does not open with its download section, then the install steps, then the file list")
	}
	downloads, install := page[start:verify], page[verify:list]
	entries := map[string]nightlyFile{}
	for _, entry := range files {
		entries[entry.Name] = entry
	}
	for name, platform := range map[string]string{
		"ze-linux-amd64.tar.gz": "Linux x86-64 (amd64)",
		"ze-linux-arm64.tar.gz": "Linux 64-bit ARM (arm64)",
	} {
		entry, found := entries[name]
		if !found {
			t.Fatalf("build.json lists no %s", name)
		}
		hundredths := (entry.Bytes + 9999) / 10000
		size := strconv.FormatInt(hundredths/100, 10) + "." + strconv.FormatInt(100+hundredths%100, 10)[1:] + " MB"
		for _, want := range []string{"<h3>" + platform + "</h3>", `<a class="button primary" href="` + name + `" download>`,
			size, entry.SHA256} {
			if !strings.Contains(downloads, want) {
				t.Errorf("the download section of ze/index.html lacks %q for %s", want, name)
			}
		}
		// Every command waits on the one before it, so a failed checksum stops
		// the install.
		const then = " &amp;&amp;\n"
		steps := "/ze/SHA256SUMS" + then + "curl -fLO https://nightly.ze-software.net/ze/" + name + then +
			"sha256sum --check --ignore-missing SHA256SUMS" + then + "sudo tar -C / -xzf " + name + then +
			"/usr/local/bin/ze version" + then + "sudo /usr/local/bin/ze install</code>"
		for _, want := range []string{"<h3>" + platform + "</h3>", steps} {
			if !strings.Contains(install, want) {
				t.Errorf("the install steps of ze/index.html lack %q for %s", want, name)
			}
		}
	}
	if !strings.Contains(downloads, "Ze runs on Linux, and these 2 archives are its only builds.") {
		t.Errorf("the download section of ze/index.html does not say that Ze runs on Linux and these are its only builds")
	}
	// Both choices are always there: nothing in the section waits on script
	// or hides a choice, whatever computer the reader browses from.
	for _, never := range []string{nightlyLabArchive, "ze-lab-configs.tar.gz", "<script", "hidden", "<noscript"} {
		if strings.Contains(downloads, never) {
			t.Errorf("the download section of ze/index.html holds %q", never)
		}
	}
	if !strings.Contains(page[list:], `href="`+nightlyLabArchive+`">`+nightlyLabArchive+`</a></td><td>The router lab&#x27;s stripped arm64 Ze, without VPP, not for installing</td>`) {
		t.Errorf("the file list of ze/index.html does not describe %s as the router lab's", nightlyLabArchive)
	}
}

// VALIDATES: the Ze publication step refuses a bundle whose archive no longer
// matches its checksum, and writes no ze/ directory.
// PREVENTS: publishing an archive the preview checker would refuse.
func TestNightlyZeRefusesUncheckedBundle(t *testing.T) {
	bundle := writeNightlyBundle(t, nightlyHead(t), false)
	nightlyWrite(t, filepath.Join(bundle.dir, bundle.archives["arm64"]), []byte("changed after the check"))
	site := filepath.Join(t.TempDir(), "site")
	output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site)
	if err == nil {
		t.Fatalf("publish-ze accepted a changed archive:\n%s", output)
	}
	for _, phrase := range []string{"is not a checked bundle", "./le build preview check path " + bundle.dir} {
		if !strings.Contains(output, phrase) {
			t.Errorf("the refusal lacks %q:\n%s", phrase, output)
		}
	}
	if entries, err := os.ReadDir(site); err == nil && len(entries) != 0 {
		t.Errorf("a refused publication left %v in the site", entries)
	}
}

// nightlyTarMembers answers the names of a gzip tar archive's members, in
// order, and each regular file's content.
func nightlyTarMembers(t *testing.T, path string) ([]string, map[string][]byte) {
	t.Helper()
	file, err := os.Open(path) //nolint:gosec // a file under the test's temporary directories
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	zip, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	archive := tar.NewReader(zip)
	var names []string
	contents := map[string][]byte{}
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		names = append(names, header.Name)
		if header.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		contents[header.Name] = data
	}
	return names, contents
}

// nightlyLauncher is the launcher's member name in a preview archive.
const nightlyLauncher = "usr/local/bin/ze"

// nightlyCheckLabArchive checks that the lab archive holds the version's files
// of the arm64 archive in the same order, each at the archive's root, where
// the launcher of a published lab image unpacks ze from, and each byte for
// byte but ze. It answers the lab archive's ze.
func nightlyCheckLabArchive(t *testing.T, arm64, lab string) []byte {
	t.Helper()
	stored, want := nightlyTarMembers(t, arm64)
	gotNames, got := nightlyTarMembers(t, lab)
	var wantNames []string
	for _, name := range stored {
		if name != nightlyLauncher {
			wantNames = append(wantNames, filepath.Base(name))
		}
	}
	if !slices.Equal(gotNames, wantNames) {
		t.Errorf("%s holds the members %v, want the version's files %v", nightlyLabArchive, gotNames, wantNames)
	}
	for path, data := range want {
		name := filepath.Base(path)
		if name == "ze" {
			continue
		}
		if !bytes.Equal(got[name], data) {
			t.Errorf("%s's %s differs from the arm64 archive's", nightlyLabArchive, name)
		}
	}
	stripped, found := got["ze"]
	if !found {
		t.Fatalf("%s holds no ze", nightlyLabArchive)
	}
	return stripped
}

// nightlyStripField reports whether offset lies in a field of the ELF header
// llvm-strip rewrites: e_shoff (8 bytes at 40), e_shnum and e_shstrndx (2
// bytes each at 60 and 62).
func nightlyStripField(offset uint64) bool {
	for _, field := range [][2]uint64{{40, 48}, {60, 64}} {
		if offset < field[0] {
			continue
		}
		if offset < field[1] {
			return true
		}
	}
	return false
}

// nightlyCheckStripped checks the lab's ze against the checked binary it was
// stripped from, as AC-10 states: no .symtab and no .debug_* section,
// smaller, the program header table byte for byte, every loaded byte the
// checked binary's but e_shoff, e_shnum and e_shstrndx, and every section
// carrying the alloc flag that has bytes in the file byte for byte. The
// SHT_NOBITS sections (.bss, .noptrbss) occupy no byte of the file and
// debug/elf refuses their data, so they are skipped.
func nightlyCheckStripped(t *testing.T, checked, stripped []byte) {
	t.Helper()
	original, err := elf.NewFile(bytes.NewReader(checked))
	if err != nil {
		t.Fatalf("the checked arm64 binary: %v", err)
	}
	lab, err := elf.NewFile(bytes.NewReader(stripped))
	if err != nil {
		t.Fatalf("the lab archive's ze is not an ELF file: %v", err)
	}
	for _, section := range lab.Sections {
		if section.Type == elf.SHT_SYMTAB || section.Name == ".symtab" {
			t.Errorf("the lab's ze still holds a symbol table (%s)", section.Name)
		}
		if strings.HasPrefix(section.Name, ".debug_") {
			t.Errorf("the lab's ze still holds the debug section %s", section.Name)
		}
	}
	if len(stripped) >= len(checked) {
		t.Errorf("the lab's ze has %d bytes, not fewer than the checked binary's %d", len(stripped), len(checked))
	}
	phoff := binary.LittleEndian.Uint64(checked[32:40])
	phend := phoff + uint64(binary.LittleEndian.Uint16(checked[54:56]))*uint64(binary.LittleEndian.Uint16(checked[56:58]))
	if !bytes.Equal(stripped[phoff:phend], checked[phoff:phend]) {
		t.Error("the lab's ze changes the program header table")
	}
	size := uint64(len(stripped))
	for _, prog := range original.Progs {
		if prog.Type != elf.PT_LOAD {
			continue
		}
		end := prog.Off + prog.Filesz
		if end > size {
			t.Errorf("the lab's ze ends at %d, inside the loaded segment ending at %d", size, end)
			continue
		}
		for offset := prog.Off; offset < end; offset++ {
			if nightlyStripField(offset) {
				continue
			}
			if stripped[offset] != checked[offset] {
				t.Errorf("the lab's ze changes the loaded byte at offset %d", offset)
				break
			}
		}
	}
	for _, section := range original.Sections {
		if section.Flags&elf.SHF_ALLOC == 0 {
			continue
		}
		if section.Type == elf.SHT_NOBITS {
			continue
		}
		mate := lab.Section(section.Name)
		if mate == nil {
			t.Errorf("the lab's ze drops the alloc section %s", section.Name)
			continue
		}
		want, err := section.Data()
		if err != nil {
			t.Fatalf("read %s of the checked binary: %v", section.Name, err)
		}
		got, err := mate.Data()
		if err != nil {
			t.Fatalf("read %s of the lab's ze: %v", section.Name, err)
		}
		if mate.Offset != section.Offset {
			t.Errorf("the lab's ze moves the alloc section %s from offset %d to %d", section.Name, section.Offset, mate.Offset)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("the lab's ze changes the alloc section %s", section.Name)
		}
	}
}

// nightlyExecutable writes a script the publication runs.
func nightlyExecutable(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { //nolint:gosec // G306: a stub nightly.py must execute
		t.Fatal(err)
	}
}

// nightlyRequireNoProject checks that a refused publication left the site
// without a project directory, or any other entry.
func nightlyRequireNoProject(t *testing.T, site string) {
	t.Helper()
	if entries, err := os.ReadDir(site); err == nil && len(entries) != 0 {
		t.Errorf("a refused publication left %v in the site", entries)
	}
}

// VALIDATES: AC-10, publish-ze without an llvm-strip: LLVM_CONFIG names an
// llvm-config whose --bindir holds no llvm-strip, so publish-ze exits
// non-zero, names LLVM_CONFIG, the directory it looked in and
// install-toolchain.sh, and leaves no ze/ directory in the site.
// PREVENTS: a nightly that publishes no lab archive, or the full one in its
// place, when its Ze job has no LLVM.
func TestNightlyZeRefusesWithoutStrip(t *testing.T) {
	bundle := writeNightlyBundle(t, nightlyHead(t), false)
	bindir := t.TempDir()
	config := filepath.Join(t.TempDir(), "llvm-config")
	nightlyExecutable(t, config, "#!/bin/sh\nprintf '%s\\n' '"+bindir+"'\n")
	site := filepath.Join(t.TempDir(), "site")
	output, err := nightlyRun(t, []string{"LLVM_CONFIG=" + config}, "publish-ze", bundle.dir, site)
	if err == nil {
		t.Fatalf("publish-ze published with no llvm-strip in %s:\n%s", bindir, output)
	}
	for _, phrase := range []string{
		bindir + ", the --bindir of " + config, "holds no llvm-strip", "LLVM_CONFIG", "install-toolchain.sh",
	} {
		if !strings.Contains(output, phrase) {
			t.Errorf("the refusal lacks %q:\n%s", phrase, output)
		}
	}
	nightlyRequireNoProject(t, site)
}

// VALIDATES: AC-10, publish-ze refuses a stripped copy that breaks the strip
// invariant. LLVM_CONFIG names an llvm-config whose --bindir holds an
// llvm-strip that runs the real one, found by nightly.py's own
// find_llvm_strip, then changes its output in one way per case: a loaded byte
// of .text, outside the three ELF header fields the strip rewrites; a byte of
// the program header table; or a kept .symtab (--strip-debug in place of
// --strip-all). Each run exits non-zero, names the condition the copy breaks,
// and leaves no ze/ directory in the site.
// PREVENTS: a lab Ze that is not the checked binary less only the sections no
// segment loads reaching visitors.
func TestNightlyZeRefusesAnAlteredStrip(t *testing.T) {
	bundle := writeNightlyBundle(t, nightlyHead(t), false)
	checked := bundle.labBinary
	file, err := elf.NewFile(bytes.NewReader(checked))
	if err != nil {
		t.Fatal(err)
	}
	text := file.Section(".text")
	if text == nil {
		t.Fatal("the arm64 fixture binary has no .text")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	unkernel := filepath.Join(nightlyRoot(t), "third_party", "unkernel")
	// The real llvm-strip is the one publish-ze would find in the test's own
	// environment: LLVM_CONFIG when it is set, the llvm-config on PATH when not.
	realConfig, realSet := os.LookupEnv("LLVM_CONFIG")
	for _, change := range []struct {
		name, kind string
		offset     uint64
		refusal    string
	}{
		{"loaded byte", "byte", text.Offset + 16, "changes the loaded byte at offset " + strconv.FormatUint(text.Offset+16, 10)},
		{"program header", "byte", binary.LittleEndian.Uint64(checked[32:40]) + 48, "changes the program header table"},
		{"symbol table", "symtab", 0, "still holds a symbol table (.symtab)"},
	} {
		t.Run(change.name, func(t *testing.T) {
			bindir := t.TempDir()
			nightlyExecutable(t, filepath.Join(bindir, "llvm-strip"), "#!"+python+" -I\n"+
				"import os, subprocess, sys\n"+
				"sys.path.insert(0, "+strconv.Quote(unkernel)+")\n"+
				"import nightly\n"+
				"real = os.environ.pop(\"NIGHTLY_TEST_LLVM_CONFIG\", None)\n"+
				"os.environ.pop(\"LLVM_CONFIG\", None)\n"+
				"if real is not None:\n"+
				"    os.environ[\"LLVM_CONFIG\"] = real\n"+
				"try:\n"+
				"    strip = nightly.find_llvm_strip()\n"+
				"except nightly.Refusal as refusal:\n"+
				"    sys.exit(f\"the test's llvm-strip found no real one: {refusal}\")\n"+
				"arguments = sys.argv[1:]\n"+
				"if "+strconv.Quote(change.kind)+" == \"symtab\":\n"+
				"    arguments = [\"--strip-debug\" if word == \"--strip-all\" else word for word in arguments]\n"+
				"subprocess.run([strip, *arguments], check=True)\n"+
				"if "+strconv.Quote(change.kind)+" == \"byte\":\n"+
				"    with open(arguments[arguments.index(\"-o\") + 1], \"r+b\") as stream:\n"+
				"        stream.seek("+strconv.FormatUint(change.offset, 10)+")\n"+
				"        old = stream.read(1)[0]\n"+
				"        stream.seek("+strconv.FormatUint(change.offset, 10)+")\n"+
				"        stream.write(bytes([old ^ 0xFF]))\n")
			config := filepath.Join(t.TempDir(), "llvm-config")
			nightlyExecutable(t, config, "#!/bin/sh\nprintf '%s\\n' '"+bindir+"'\n")
			env := []string{"LLVM_CONFIG=" + config}
			if realSet {
				env = append(env, "NIGHTLY_TEST_LLVM_CONFIG="+realConfig)
			}
			site := filepath.Join(t.TempDir(), "site")
			output, err := nightlyRun(t, env, "publish-ze", bundle.dir, site)
			if err == nil {
				t.Fatalf("publish-ze accepted a strip that %s:\n%s", change.refusal, output)
			}
			for _, phrase := range []string{"The lab's stripped copy of", change.refusal} {
				if !strings.Contains(output, phrase) {
					t.Errorf("the refusal lacks %q:\n%s", phrase, output)
				}
			}
			nightlyRequireNoProject(t, site)
		})
	}
}

// nightlyLab is a lab build directory laid out as build.sh and build-image.sh
// write one, its image record naming nightlyIdentity, and the toolchain stubs
// the publication reads versions from.
type nightlyLab struct {
	dir string
	env []string
}

func writeNightlyLab(t *testing.T, imageBytes int64) nightlyLab {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "lab")
	dist := filepath.Join(dir, "dist")
	starter := func(spawn, inline string) []byte {
		return []byte("export function " + spawn + "() {\n  return new Worker(" + inline +
			"(stub), { type: \"module\" });\n}\n")
	}
	for name, data := range map[string][]byte{
		"web.mjs":                  []byte("export * from \"./web/worker.mjs\";\n"),
		"web/worker.mjs":           starter("spawnWebWorker", "inlineWorkerUrl"),
		"web/cpu.mjs":              starter("spawnWebCpu", "inlineCpuUrl"),
		"web/wasi.mjs":             starter("spawnWebWasi", "inlineWasiUrl"),
		"web/web-worker-entry.mjs": []byte("// kernel worker entry\n"),
		"web/web-cpu-entry.mjs":    []byte("// cpu worker entry\n"),
		"core/load.mjs":            []byte("export const load = 1;\n"),
		"LICENSE":                  []byte("Apache\n"),
		"LICENSE-MIT":              []byte("MIT\n"),
		"THIRD-PARTY.md":           []byte("third parties\n"),
		"LICENSE-BusyBox":          []byte("GPL-2.0\n"),
		"LICENSE-strace":           []byte("LGPL-2.1-or-later\n"),
		"NOTICE-strace":            []byte("strace copyright\n"),
		"SOURCE.md":                []byte("source\n"),
		"unkernel.wasm":            []byte("upstream's bundled kernel"),
	} {
		nightlyWrite(t, filepath.Join(dist, filepath.FromSlash(name)), data)
	}
	image := filepath.Join(dist, nightlyLabImage)
	nightlyWrite(t, image, nil)
	if err := os.Truncate(image, imageBytes); err != nil {
		t.Fatal(err)
	}
	filesystem := imageBytes / 2
	nightlyWriteRecord(t, dir, map[string]any{
		"labIdentity": nightlyIdentity, "sha256": nightlyFileSum(t, image), "imageBytes": imageBytes,
		"kernelBytes":     imageBytes - filesystem,
		"filesystemBytes": filesystem, "baseArchiveBytes": 1985388,
	})
	tools := filepath.Join(dir, "toolchain")
	for name, version := range map[string]string{"llvm-config": "22.1.8", "zig": "0.16.0",
		"wasm-opt": "wasm-opt version 133 (version_133)", "node": "v24.11.0"} {
		path := filepath.Join(tools, name)
		nightlyWrite(t, path, []byte("#!/bin/sh\necho '"+version+"'\n"))
		if err := os.Chmod(path, 0o700); err != nil { //nolint:gosec // G302: a toolchain stub the script must execute
			t.Fatal(err)
		}
	}
	return nightlyLab{dir: dir, env: []string{
		"LLVM_CONFIG=" + filepath.Join(tools, "llvm-config"),
		"ZIG=" + filepath.Join(tools, "zig"),
		"WASM_OPT=" + filepath.Join(tools, "wasm-opt"),
		"PATH=" + tools + string(os.PathListSeparator) + os.Getenv("PATH"),
	}}
}

func nightlyWriteRecord(t *testing.T, lab string, record map[string]any) {
	t.Helper()
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	nightlyWrite(t, filepath.Join(lab, "dist", nightlyLabRecord), data)
}

type nightlyLabBuild struct {
	Project        string            `json:"project"`
	Version        string            `json:"version"`
	BuildDirectory string            `json:"build-directory"`
	Commit         string            `json:"commit"`
	BuildDate      string            `json:"build-date"`
	Toolchain      map[string]string `json:"toolchain"`
	Image          struct {
		Path             string `json:"path"`
		SHA256           string `json:"sha256"`
		ImageBytes       int64  `json:"image-bytes"`
		KernelBytes      int64  `json:"kernel-bytes"`
		FilesystemBytes  int64  `json:"filesystem-bytes"`
		BaseArchiveBytes int64  `json:"base-archive-bytes"`
	} `json:"image"`
	SDK struct {
		Bytes   int64    `json:"bytes"`
		Entry   string   `json:"entry"`
		Modules []string `json:"modules"`
	} `json:"sdk"`
	Files []nightlyFile `json:"files"`
}

// nightlyAncestor answers whether commit a is commit b or one of its ancestors.
func nightlyAncestor(t *testing.T, a, b string) bool {
	t.Helper()
	_, err := nightlyGit(t, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// VALIDATES: AC-17 and R-13, the router lab publication step writes one
// router-lab/<build12>/ directory, named by the lab build identity, holding
// the SDK modules, the image, the licence and notice files and SOURCE.md and
// nothing else of the lab build; build.json names that directory with sizes
// matching its files, the SDK's size being the sum of its .mjs files;
// SHA256SUMS covers every file; index.html is generated from build.json.
// PREVENTS: a lab build published without its notices, or a descriptor whose
// sizes or directory disagree with the files the page loads.
func TestNightlyRouterLabLayout(t *testing.T) {
	lab := writeNightlyLab(t, 4096)
	site := filepath.Join(t.TempDir(), "site")
	before := nightlyHead(t)
	output, err := nightlyRun(t, lab.env, "publish-router-lab", lab.dir, site)
	if err != nil {
		t.Fatalf("publish-router-lab: %v\n%s", err, output)
	}
	after := nightlyHead(t)
	root := filepath.Join(site, "router-lab")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var directories []string
	for _, entry := range entries {
		if entry.IsDir() {
			directories = append(directories, entry.Name())
		}
	}
	if !slices.Equal(directories, []string{nightlyBuildDir}) {
		t.Fatalf("router-lab/ holds the directories %v, want exactly %s", directories, nightlyBuildDir)
	}
	published := []string{"LICENSE", "LICENSE-BusyBox", "LICENSE-MIT", "LICENSE-strace", "NOTICE-strace", "SOURCE.md",
		"THIRD-PARTY.md", "core/load.mjs", nightlyLabImage, "web.mjs", "web/cpu.mjs", "web/wasi.mjs",
		"web/web-cpu-entry.mjs", "web/web-worker-entry.mjs", "web/worker.mjs"}
	slices.Sort(published)
	var want []string
	for _, name := range published {
		want = append(want, nightlyBuildDir+"/"+name)
	}
	want = append(want, nightlyChecksums, nightlyBuildJSON, nightlyIndexHTML)
	slices.Sort(want)
	if got := nightlyFiles(t, root); !slices.Equal(got, want) {
		t.Fatalf("router-lab/ holds %v, want %v", got, want)
	}
	for _, name := range published {
		if nightlyFileSum(t, filepath.Join(lab.dir, "dist", filepath.FromSlash(name))) !=
			nightlyFileSum(t, filepath.Join(root, nightlyBuildDir, filepath.FromSlash(name))) {
			t.Errorf("%s/%s differs from the lab build's dist/%s", nightlyBuildDir, name, name)
		}
	}
	nightlyCheckSums(t, root)

	var build nightlyLabBuild
	nightlyDecode(t, filepath.Join(root, nightlyBuildJSON), &build)
	if build.Project != "router-lab" || build.Version != nightlyIdentity || build.BuildDirectory != nightlyBuildDir {
		t.Errorf("build.json names %q %q %q, want router-lab %s %s", build.Project, build.Version, build.BuildDirectory,
			nightlyIdentity, nightlyBuildDir)
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(build.Commit) || !nightlyAncestor(t, before, build.Commit) ||
		!nightlyAncestor(t, build.Commit, after) {
		t.Errorf("build.json names the commit %q, want the checkout's commit between %s and %s", build.Commit, before, after)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`).MatchString(build.BuildDate) {
		t.Errorf("build.json gives the build date %q, want a UTC time", build.BuildDate)
	}
	wantToolchain := map[string]string{"llvm": "22.1.8", "zig": "0.16.0", "binaryen": "wasm-opt version 133 (version_133)",
		"node": "v24.11.0"}
	if len(build.Toolchain) != len(wantToolchain) {
		t.Errorf("build.json records the toolchain %v, want %v", build.Toolchain, wantToolchain)
	}
	for tool, version := range wantToolchain {
		if build.Toolchain[tool] != version {
			t.Errorf("build.json records %s %q, want %q", tool, build.Toolchain[tool], version)
		}
	}
	imagePath := filepath.Join(root, nightlyBuildDir, nightlyLabImage)
	if build.Image.Path != nightlyBuildDir+"/"+nightlyLabImage || build.Image.SHA256 != nightlyFileSum(t, imagePath) ||
		build.Image.ImageBytes != 4096 || build.Image.KernelBytes != 2048 || build.Image.FilesystemBytes != 2048 ||
		build.Image.BaseArchiveBytes != 1985388 {
		t.Errorf("build.json describes the image as %+v", build.Image)
	}
	var sdkBytes int64
	var modules []string
	for _, name := range published {
		if !strings.HasSuffix(name, ".mjs") {
			continue
		}
		info, err := os.Stat(filepath.Join(root, nightlyBuildDir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		sdkBytes += info.Size()
		if name != "web.mjs" {
			modules = append(modules, nightlyBuildDir+"/"+name)
		}
	}
	if build.SDK.Bytes != sdkBytes || build.SDK.Entry != nightlyBuildDir+"/web.mjs" || !slices.Equal(build.SDK.Modules, modules) {
		t.Errorf("build.json describes the SDK as %+v, want %d bytes, %s/web.mjs and %v", build.SDK, sdkBytes,
			nightlyBuildDir, modules)
	}
	nightlyCheckEntries(t, root, build.Files, want[:len(published)])

	page, err := os.ReadFile(filepath.Join(root, nightlyIndexHTML)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	text := string(page)
	phrases := []string{"It is not a release", nightlyIdentity, nightlyBuildDir + "/", build.Commit, build.BuildDate,
		"third_party/unkernel", `href="` + nightlyBuildDir + `/SOURCE.md"`, "22.1.8"}
	for _, entry := range build.Files {
		phrases = append(phrases, `href="`+entry.Name+`"`, entry.SHA256)
	}
	for _, phrase := range phrases {
		if !strings.Contains(text, phrase) {
			t.Errorf("router-lab/index.html lacks %q", phrase)
		}
	}
	nightlyCheckWebsiteDesign(t, "router-lab/index.html", text)
}

// VALIDATES: AC-17, the router lab publication step refuses an image record
// that does not match its image, still records Ze or names no lab build
// identity, a lab build without any one of its licence and notice files or
// SOURCE.md, an SDK whose worker starters still name a worker file, and a
// site that already holds a lab build directory; a refusal leaves the site
// as it found it.
// PREVENTS: an image published beside the wrong sizes, without the notices
// its GPL and LGPL programs need, or with an SDK that cannot start its
// workers from the nightly site.
func TestNightlyRouterLabRefusesMismatch(t *testing.T) {
	type refusal struct {
		name   string
		mutate func(t *testing.T, lab, site string)
		phrase string
	}
	record := func(change func(map[string]any)) func(t *testing.T, lab, site string) {
		return func(t *testing.T, lab, _ string) {
			image := filepath.Join(lab, "dist", nightlyLabImage)
			sizes := map[string]any{"labIdentity": nightlyIdentity, "sha256": nightlyFileSum(t, image),
				"imageBytes": 4096, "kernelBytes": 2048,
				"filesystemBytes": 2048, "baseArchiveBytes": 1985388}
			change(sizes)
			nightlyWriteRecord(t, lab, sizes)
		}
	}
	cases := []refusal{
		{"record digest", record(func(sizes map[string]any) { sizes["sha256"] = strings.Repeat("e", 64) }), "does not match the image"},
		{"record image size", record(func(sizes map[string]any) { sizes["imageBytes"] = 4097 }), "does not match the image"},
		{"record parts", record(func(sizes map[string]any) { sizes["kernelBytes"] = 2047 }), "does not match the image"},
		{"record with Ze", record(func(sizes map[string]any) { sizes["zeBytes"] = 114163872 }), "carries zeBytes"},
		{"record without identity", record(func(sizes map[string]any) { sizes["labIdentity"] = "0123456789ab" }), "has no 64-digit labIdentity"},
		{"another build directory", func(t *testing.T, _, site string) {
			nightlyWrite(t, filepath.Join(site, "router-lab", "aaaaaaaaaaaa", "web.mjs"), []byte("old build\n"))
		}, "already holds the build directory aaaaaaaaaaaa"},
	}
	for _, notice := range []string{"LICENSE", "LICENSE-MIT", "THIRD-PARTY.md", "LICENSE-BusyBox", "LICENSE-strace",
		"NOTICE-strace", "SOURCE.md"} {
		cases = append(cases, refusal{"without " + notice, func(t *testing.T, lab, _ string) {
			if err := os.Remove(filepath.Join(lab, "dist", notice)); err != nil {
				t.Fatal(err)
			}
		}, "has no " + notice})
	}
	for _, starter := range []string{"web/worker.mjs", "web/cpu.mjs", "web/wasi.mjs"} {
		cases = append(cases, refusal{"file worker in " + starter, func(t *testing.T, lab, _ string) {
			nightlyWrite(t, filepath.Join(lab, "dist", filepath.FromSlash(starter)), []byte(
				"export const start = () => new Worker(new URL(\"./web-worker-entry.mjs\", import.meta.url), { type: \"module\" });\n"))
		}, "still starts its worker from a file"})
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			lab := writeNightlyLab(t, 4096)
			site := filepath.Join(t.TempDir(), "site")
			test.mutate(t, lab.dir, site)
			held := nightlySiteEntries(t, site)
			output, err := nightlyRun(t, lab.env, "publish-router-lab", lab.dir, site)
			if err == nil {
				t.Fatalf("publish-router-lab accepted the lab build:\n%s", output)
			}
			if !strings.Contains(output, test.phrase) {
				t.Errorf("the refusal lacks %q:\n%s", test.phrase, output)
			}
			if !strings.Contains(output, "bash third_party/unkernel/build-image.sh") &&
				!strings.Contains(output, "python3 third_party/unkernel/nightly.py") {
				t.Errorf("the refusal names no command that fixes it:\n%s", output)
			}
			if got := nightlySiteEntries(t, site); !slices.Equal(got, held) {
				t.Errorf("a refused publication changed the site from %v to %v", held, got)
			}
		})
	}
}

// nightlySiteEntries answers every path under site, directories included, so
// a refusal that leaves a staging directory behind shows up.
func nightlySiteEntries(t *testing.T, site string) []string {
	t.Helper()
	var entries []string
	if _, err := os.Lstat(site); os.IsNotExist(err) {
		return entries
	}
	err := filepath.WalkDir(site, func(path string, _ fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entries = append(entries, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// VALIDATES: the image size boundary of the router lab publication step, 1
// byte to 100 MiB: an empty image and one byte over 100 MiB are refused, and
// an image of exactly 100 MiB is published.
// PREVENTS: an off-by-one at the limit the image recipe holds the image to.
func TestNightlyRouterLabImageSizeBoundary(t *testing.T) {
	for _, test := range []struct {
		name   string
		bytes  int64
		phrase string
	}{
		{"empty", 0, "is empty"},
		{"over 100 MiB", nightlyImageLimit + 1, "is larger than 100 MiB"},
		{"exactly 100 MiB", nightlyImageLimit, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			lab := writeNightlyLab(t, test.bytes)
			site := filepath.Join(t.TempDir(), "site")
			output, err := nightlyRun(t, lab.env, "publish-router-lab", lab.dir, site)
			if test.phrase == "" {
				if err != nil {
					t.Fatalf("publish-router-lab refused a %d-byte image: %v\n%s", test.bytes, err, output)
				}
				info, err := os.Stat(filepath.Join(site, "router-lab", nightlyBuildDir, nightlyLabImage))
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() != test.bytes {
					t.Errorf("the published image has %d bytes, want %d", info.Size(), test.bytes)
				}
				return
			}
			if err == nil {
				t.Fatalf("publish-router-lab accepted a %d-byte image:\n%s", test.bytes, output)
			}
			if !strings.Contains(output, test.phrase) {
				t.Errorf("the refusal lacks %q:\n%s", test.phrase, output)
			}
			if _, err := os.Stat(filepath.Join(site, "router-lab")); !os.IsNotExist(err) {
				t.Errorf("a refused publication left router-lab/ behind: %v", err)
			}
		})
	}
}

// nightlyQuickstart answers the two quickstart configs at commit, and whether
// git holds them there.
func nightlyQuickstart(t *testing.T, commit string) ([]string, bool) {
	t.Helper()
	var configs []string
	for _, path := range []string{"examples/quickstart/r1.conf", "examples/quickstart/r2.conf"} {
		config, err := nightlyGit(t, "show", commit+":"+path)
		if err != nil {
			return nil, false
		}
		configs = append(configs, config)
	}
	return configs, true
}

// nightlyWorkingQuickstart answers the two quickstart configs of the working
// tree, trimmed as nightlyGit trims what git prints.
func nightlyWorkingQuickstart(t *testing.T) []string {
	t.Helper()
	var configs []string
	for _, name := range []string{"r1.conf", "r2.conf"} {
		data, err := os.ReadFile(filepath.Join(nightlyRoot(t), "examples", "quickstart", name)) //nolint:gosec // the checkout's own quickstart
		if err != nil {
			t.Fatal(err)
		}
		configs = append(configs, strings.TrimSpace(string(data)))
	}
	return configs
}

// VALIDATES: the Ze publication step on a bundle prepared from uncommitted
// changes accepts it after HEAD moved when the working-tree quickstart
// configs are the bundle commit's, and refuses it, naming the file, when a
// config differs from that commit's.
// PREVENTS: a shared checkout, where other sessions commit every few minutes,
// making a local dirty bundle unpublishable, and lab configs that are not
// those of the tree the binaries came from.
func TestNightlyZeDirtyBundleFollowsTheQuickstart(t *testing.T) {
	working := nightlyWorkingQuickstart(t)
	t.Run("HEAD moved, quickstart unchanged", func(t *testing.T) {
		// The bundle's commit is an ancestor of HEAD, never HEAD itself,
		// whose quickstart is the working tree's.
		history, err := nightlyGit(t, "rev-list", "-n", "200", "HEAD~1")
		if err != nil {
			t.Fatalf("list the commits before HEAD: %v", err)
		}
		parent := ""
		for commit := range strings.FieldsSeq(history) {
			if configs, found := nightlyQuickstart(t, commit); found && slices.Equal(configs, working) {
				parent = commit
				break
			}
		}
		if parent == "" {
			t.Fatal("no commit of the last 200 before HEAD holds the working tree's quickstart configs; " +
				"commit the quickstart edit, then run the test again")
		}
		bundle := writeNightlyBundle(t, parent, true)
		site := filepath.Join(t.TempDir(), "site")
		if output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site); err != nil {
			t.Fatalf("publish-ze refused a dirty bundle whose quickstart is unchanged: %v\n%s", err, output)
		}
		_, published := nightlyLabConfigs(t, filepath.Join(site, "ze", "ze-lab-configs.tar.gz"))
		if !strings.Contains(published["etc/ze-lab/Ze1/ze.conf"], "host Ze1") {
			t.Errorf("the published Ze1 config is not derived from the quickstart:\n%s", published["etc/ze-lab/Ze1/ze.conf"])
		}
	})
	t.Run("quickstart differs from the bundle's commit", func(t *testing.T) {
		// The parent of the last commit that changed r1.conf holds another r1.conf.
		changed, err := nightlyGit(t, "log", "-n", "1", "--format=%H", "--", "examples/quickstart/r1.conf")
		if err != nil || changed == "" {
			t.Fatalf("find the last commit that changed r1.conf: %v", err)
		}
		before, err := nightlyGit(t, "rev-parse", changed+"~1")
		if err != nil {
			t.Fatalf("read the parent of %s: %v", changed, err)
		}
		configs, found := nightlyQuickstart(t, before)
		if !found || configs[0] == working[0] {
			t.Fatalf("r1.conf at %s, the parent of the last commit that changed it, is missing or equals the working tree's", before)
		}
		bundle := writeNightlyBundle(t, before, true)
		site := filepath.Join(t.TempDir(), "site")
		output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site)
		if err == nil {
			t.Fatalf("publish-ze accepted a dirty bundle whose quickstart differs from its commit's:\n%s", output)
		}
		for _, phrase := range []string{"examples/quickstart/r1.conf differs from that commit's", "./le build preview run output"} {
			if !strings.Contains(output, phrase) {
				t.Errorf("the refusal lacks %q:\n%s", phrase, output)
			}
		}
		if _, err := os.Stat(filepath.Join(site, "ze")); !os.IsNotExist(err) {
			t.Errorf("a refused publication left ze/ behind: %v", err)
		}
	})
}
