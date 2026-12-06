// VALIDATES: spec-release-build AC-12, AC-13, AC-14, AC-15, AC-16, AC-27,
// AC-34, AC-56, F-2 — .deb and .rpm packages carry the exact versioned layout
// (/usr/bin/ze launcher, /usr/lib/ze/<T>/{ze,LICENSE,README.md}, systemd unit
// byte-equal to systemd.BuildUnitFile, /usr/share/ze/install-method,
// /usr/share/doc/ze/copyright, embedded maintainer scripts, zero vpp/, exact
// DebArch/RPMArch mapping), share one launcher byte-for-byte with the tarball,
// and real signed vs unsigned RPMs hash identically past the signature header.
// PREVENTS: divergent launcher or systemd unit text between packages and
// runtime builders, owning Fedora system directories, shipping VPP files in
// release 1, or signature-dependent RPM comparison mismatches.
package buildrelease

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cavaliergopher/cpio"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/plugins/systemd"
)

type parsedTarFile struct {
	mode int64
	body []byte
}

type parsedDeb struct {
	debianBinary string
	controlFiles map[string]parsedTarFile
	dataDirs     map[string]int64
	dataFiles    map[string]parsedTarFile
}

type parsedRPM struct {
	mainHeaderRaw []byte
	cpioFiles     map[string]parsedTarFile
	cpioDirs      map[string]int64
}

func readDebPackage(t *testing.T, path string) parsedDeb {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read deb %s: %v", path, err)
	}
	if !bytes.HasPrefix(raw, []byte(arMagicHeader)) {
		t.Fatalf("%s missing GNU ar magic header", path)
	}

	arMembers := make(map[string][]byte)
	pos := len(arMagicHeader)
	for pos < len(raw) {
		if pos+arHeaderSize > len(raw) {
			t.Fatalf("%s truncated ar header at %d", path, pos)
		}
		hdr := raw[pos : pos+arHeaderSize]
		if hdr[58] != '`' || hdr[59] != '\n' {
			t.Fatalf("%s invalid ar header magic at %d", path, pos)
		}
		name := strings.TrimSpace(string(hdr[0:arNameWidth]))
		sizeStr := strings.TrimSpace(string(hdr[48 : 48+arSizeWidth]))
		size, err := strconv.Atoi(sizeStr)
		if err != nil {
			t.Fatalf("%s invalid ar size %q: %v", path, sizeStr, err)
		}
		pos += arHeaderSize
		if pos+size > len(raw) {
			t.Fatalf("%s truncated ar member %s", path, name)
		}
		arMembers[name] = raw[pos : pos+size]
		pos += size
		if size%2 != 0 {
			pos++
		}
	}

	out := parsedDeb{
		debianBinary: string(arMembers["debian-binary"]),
		controlFiles: make(map[string]parsedTarFile),
		dataDirs:     make(map[string]int64),
		dataFiles:    make(map[string]parsedTarFile),
	}

	readTarGzInto := func(blob []byte, dirs map[string]int64, files map[string]parsedTarFile) {
		t.Helper()
		gz, err := gzip.NewReader(bytes.NewReader(blob))
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer gz.Close() //nolint:errcheck // test gzip reader
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("tar next: %v", err)
			}
			if hdr.Typeflag == tar.TypeDir {
				if dirs != nil {
					dirs[hdr.Name] = hdr.Mode
				}
				continue
			}
			body, err := io.ReadAll(tr)
			if err != nil {
				t.Fatalf("read tar member %s: %v", hdr.Name, err)
			}
			files[hdr.Name] = parsedTarFile{mode: hdr.Mode, body: body}
		}
	}

	readTarGzInto(arMembers["control.tar.gz"], nil, out.controlFiles)
	readTarGzInto(arMembers["data.tar.gz"], out.dataDirs, out.dataFiles)
	return out
}

func readRPMPackage(t *testing.T, path string) parsedRPM {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read rpm %s: %v", path, err)
	}
	if len(raw) < rpmLeadSize+rpmHeaderIntroSize {
		t.Fatalf("rpm %s too short", path)
	}
	if !bytes.Equal(raw[:len(rpmLeadMagic)], rpmLeadMagic[:]) {
		t.Fatalf("rpm %s bad lead magic", path)
	}

	// Skip signature header (8-byte padded).
	sigOff := rpmLeadSize
	if !bytes.Equal(raw[sigOff:sigOff+len(rpmHeaderMagic)], rpmHeaderMagic[:]) {
		t.Fatalf("rpm %s bad signature header magic", path)
	}
	sigNIndex := binary.BigEndian.Uint32(raw[sigOff+8 : sigOff+12])
	sigHSize := binary.BigEndian.Uint32(raw[sigOff+12 : sigOff+16])
	sigDataLen := uint64(sigNIndex)*rpmHeaderIndexSize + uint64(sigHSize)
	sigPad := (rpmSignaturePadAlign - (sigDataLen % rpmSignaturePadAlign)) % rpmSignaturePadAlign
	mainOff := sigOff + rpmHeaderIntroSize + int(sigDataLen+sigPad)

	// Parse main header bounds.
	if !bytes.Equal(raw[mainOff:mainOff+len(rpmHeaderMagic)], rpmHeaderMagic[:]) {
		t.Fatalf("rpm %s bad main header magic at %d", path, mainOff)
	}
	mainNIndex := binary.BigEndian.Uint32(raw[mainOff+8 : mainOff+12])
	mainHSize := binary.BigEndian.Uint32(raw[mainOff+12 : mainOff+16])
	mainLen := rpmHeaderIntroSize + int(uint64(mainNIndex)*rpmHeaderIndexSize+uint64(mainHSize))
	payloadOff := mainOff + mainLen

	gz, err := gzip.NewReader(bytes.NewReader(raw[payloadOff:]))
	if err != nil {
		t.Fatalf("rpm %s gzip payload: %v", path, err)
	}
	defer gz.Close() //nolint:errcheck // test gzip reader

	cr := cpio.NewReader(gz)
	out := parsedRPM{
		mainHeaderRaw: raw[mainOff:payloadOff],
		cpioFiles:     make(map[string]parsedTarFile),
		cpioDirs:      make(map[string]int64),
	}
	for {
		hdr, err := cr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("rpm %s cpio next: %v", path, err)
		}
		if hdr.Mode.IsDir() {
			out.cpioDirs[hdr.Name] = int64(hdr.Mode & 0o777)
			continue
		}
		body, err := io.ReadAll(cr)
		if err != nil {
			t.Fatalf("rpm %s read cpio %s: %v", path, hdr.Name, err)
		}
		out.cpioFiles[hdr.Name] = parsedTarFile{
			mode: int64(hdr.Mode & 0o777),
			body: body,
		}
	}
	return out
}

func makePackageTestOptions(t *testing.T, target Target) PackageOptions {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "ze")
	binBytes := []byte("ELF-synthetic-ze-binary-" + target.Pair() + "\n")
	if err := os.WriteFile(binPath, binBytes, 0o755); err != nil { //nolint:gosec // synthetic executable fixture
		t.Fatalf("write binary: %v", err)
	}
	return PackageOptions{
		Tag:        testBuildTag,
		Target:     target,
		BinaryPath: binPath,
		License:    []byte("Apache License 2.0\n"),
		Readme:     []byte("# Ze Network OS\n"),
		ModulesTxt: []byte("# github.com/google/rpmpack v0.7.1\n## explicit; go 1.24\n# golang.org/x/crypto v0.58.0\n"),
		Launcher:   installlayout.LauncherScript,
		CommitTime: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
	}
}

func TestPackagePayload(t *testing.T) {
	// Verify all 4 Linux architectures derive DebArch/RPMArch from targets.go (AC-14, AC-34).
	wantLinuxArches := map[string][2]string{
		archAMD64: {"amd64", "x86_64"},
		archARM64: {"arm64", "aarch64"},
		archARM:   {"armhf", "armv7hl"},
		arch386:   {"i386", "i686"},
	}
	for _, target := range AllTargets() {
		if target.OS != osLinux {
			continue
		}
		want, ok := wantLinuxArches[target.Arch]
		if !ok {
			t.Fatalf("unexpected Linux arch %q in AllTargets()", target.Arch)
		}
		if got := DebName(testBuildTag, target); got != "ze_"+testBuildTag+"_"+want[0]+".deb" {
			t.Errorf("DebName(%s) = %q, want arch %q", target.Pair(), got, want[0])
		}
		if got := RPMName(testBuildTag, target); got != "ze-"+testBuildTag+"-1."+want[1]+".rpm" {
			t.Errorf("RPMName(%s) = %q, want arch %q", target.Pair(), got, want[1])
		}

		dir := t.TempDir()
		opts := makePackageTestOptions(t, target)
		debPath := filepath.Join(dir, DebName(testBuildTag, target))
		if err := WriteDebPackage(debPath, &opts); err != nil {
			t.Fatalf("WriteDebPackage(%s): %v", target.Pair(), err)
		}
		rpmPath := filepath.Join(dir, RPMName(testBuildTag, target))
		if err := WriteRPMPackage(t.Context(), rpmPath, &opts); err != nil {
			t.Fatalf("WriteRPMPackage(%s): %v", target.Pair(), err)
		}

		deb := readDebPackage(t, debPath)
		if deb.debianBinary != "2.0\n" {
			t.Errorf("%s debian-binary = %q, want 2.0\\n", target.Pair(), deb.debianBinary)
		}
		control := string(deb.controlFiles["./control"].body)
		for _, wantLine := range []string{
			"Package: ze\n",
			"Version: " + testBuildTag + "\n",
			"Architecture: " + want[0] + "\n",
		} {
			if !strings.Contains(control, wantLine) {
				t.Errorf("%s deb control missing %q:\n%s", target.Pair(), wantLine, control)
			}
		}
		for _, scriptName := range []string{"./postinst", "./prerm", "./postrm"} {
			entry, exists := deb.controlFiles[scriptName]
			if !exists {
				t.Errorf("%s deb missing control script %s", target.Pair(), scriptName)
				continue
			}
			if entry.mode != archiveExecMode {
				t.Errorf("%s deb %s mode = %o, want %o", target.Pair(), scriptName, entry.mode, archiveExecMode)
			}
		}
		if got := string(deb.dataFiles["./usr/share/ze/install-method"].body); got != "deb\n" {
			t.Errorf("%s deb install-method = %q, want deb\\n", target.Pair(), got)
		}

		rpm := readRPMPackage(t, rpmPath)
		if got := string(rpm.cpioFiles["/usr/share/ze/install-method"].body); got != "rpm\n" {
			t.Errorf("%s rpm install-method = %q, want rpm\\n", target.Pair(), got)
		}
		if !bytes.Contains(rpm.mainHeaderRaw, []byte(want[1])) {
			t.Errorf("%s rpm main header missing arch %q", target.Pair(), want[1])
		}
		if !bytes.Contains(rpm.mainHeaderRaw, []byte("groupadd --system ze")) {
			t.Errorf("%s rpm main header missing embedded postinstall script", target.Pair())
		}

		// Verify exact 7 payload files + modes + copyright content + zero VPP in both DEB and RPM.
		wantPaths := map[string]int64{
			"/usr/bin/ze":                                archiveExecMode,
			"/usr/lib/systemd/system/ze.service":         archiveFileMode,
			"/usr/lib/ze/" + testBuildTag + "/LICENSE":   archiveFileMode,
			"/usr/lib/ze/" + testBuildTag + "/README.md": archiveFileMode,
			"/usr/lib/ze/" + testBuildTag + "/ze":        archiveExecMode,
			"/usr/share/doc/ze/copyright":                archiveFileMode,
			"/usr/share/ze/install-method":               archiveFileMode,
		}
		if len(deb.dataFiles) != len(wantPaths) {
			t.Errorf("%s deb file count = %d, want %d", target.Pair(), len(deb.dataFiles), len(wantPaths))
		}
		if len(rpm.cpioFiles) != len(wantPaths) {
			t.Errorf("%s rpm file count = %d, want %d", target.Pair(), len(rpm.cpioFiles), len(wantPaths))
		}
		for absPath, wantMode := range wantPaths {
			debEntry, ok := deb.dataFiles["."+absPath]
			if !ok {
				t.Errorf("%s deb missing %s", target.Pair(), absPath)
			} else if debEntry.mode != wantMode {
				t.Errorf("%s deb %s mode = %o, want %o", target.Pair(), absPath, debEntry.mode, wantMode)
			}
			rpmEntry, ok := rpm.cpioFiles[absPath]
			if !ok {
				t.Errorf("%s rpm missing %s", target.Pair(), absPath)
			} else if rpmEntry.mode != wantMode {
				t.Errorf("%s rpm %s mode = %o, want %o", target.Pair(), absPath, rpmEntry.mode, wantMode)
			}
		}

		// Verify bundled modules appear in copyright and NO VPP appears anywhere (AC-14, AC-56).
		copyright := string(deb.dataFiles["./usr/share/doc/ze/copyright"].body)
		for _, wantMod := range []string{"github.com/google/rpmpack v0.7.1", "golang.org/x/crypto v0.58.0"} {
			if !strings.Contains(copyright, wantMod) {
				t.Errorf("%s copyright missing bundled module %q:\n%s", target.Pair(), wantMod, copyright)
			}
		}
		if strings.Contains(strings.ToLower(copyright), "vpp") {
			t.Errorf("%s copyright unexpectedly mentions VPP:\n%s", target.Pair(), copyright)
		}

		// RPM must own ONLY Ze-specific dirs, never Fedora system directories.
		for _, forbiddenDir := range []string{"/usr", "/usr/bin", "/usr/lib", "/usr/lib/systemd/system", "/usr/share", "/usr/share/doc"} {
			if _, owned := rpm.cpioDirs[forbiddenDir]; owned {
				t.Errorf("%s rpm must not own system directory %s", target.Pair(), forbiddenDir)
			}
		}
	}
}

func TestPackageUnitMatchesSystemdBuilder(t *testing.T) {
	target, err := LookupTarget(osLinux, archAMD64)
	if err != nil {
		t.Fatalf("LookupTarget: %v", err)
	}
	dir := t.TempDir()
	opts := makePackageTestOptions(t, target)

	debPath := filepath.Join(dir, DebName(testBuildTag, target))
	if err := WriteDebPackage(debPath, &opts); err != nil {
		t.Fatalf("WriteDebPackage: %v", err)
	}
	rpmPath := filepath.Join(dir, RPMName(testBuildTag, target))
	if err := WriteRPMPackage(t.Context(), rpmPath, &opts); err != nil {
		t.Fatalf("WriteRPMPackage: %v", err)
	}

	wantUnit := []byte(systemd.BuildUnitFile(systemd.UnitSpec{
		BinaryPath:               "/usr/bin/ze",
		ConfigDir:                "/etc/ze",
		LoadKernelModulesPreStep: true,
	}))
	if bytes.Contains(wantUnit, []byte("ReadWritePaths=")) {
		t.Fatalf("package unit must not contain ReadWritePaths=:\n%s", wantUnit)
	}
	wantPreStep := systemd.KernelModuleLoadCommand("/usr/bin/ze")
	wantStartPre := "ExecStartPre=" + wantPreStep + "\n"
	wantReloadPre := "ExecReload=" + wantPreStep + "\n"
	wantReloadHUP := "ExecReload=/bin/sh -c 'kill -HUP $MAINPID'\n"
	unitText := string(wantUnit)
	if !strings.Contains(unitText, wantStartPre) {
		t.Fatalf("package unit missing %q:\n%s", wantStartPre, unitText)
	}
	reloadPreIdx := strings.Index(unitText, wantReloadPre)
	reloadHUPIdx := strings.Index(unitText, wantReloadHUP)
	if reloadPreIdx < 0 || reloadHUPIdx < 0 || reloadPreIdx >= reloadHUPIdx {
		t.Fatalf("package unit must emit %q before %q:\n%s", wantReloadPre, wantReloadHUP, unitText)
	}

	deb := readDebPackage(t, debPath)
	if got := deb.dataFiles["./usr/lib/systemd/system/ze.service"].body; !bytes.Equal(got, wantUnit) {
		t.Errorf("deb ze.service differs from systemd.BuildUnitFile:\ngot:\n%s\nwant:\n%s", got, wantUnit)
	}

	rpm := readRPMPackage(t, rpmPath)
	if got := rpm.cpioFiles["/usr/lib/systemd/system/ze.service"].body; !bytes.Equal(got, wantUnit) {
		t.Errorf("rpm ze.service differs from systemd.BuildUnitFile:\ngot:\n%s\nwant:\n%s", got, wantUnit)
	}
}

func TestLauncherIsOneFile(t *testing.T) {
	target, err := LookupTarget(osLinux, archAMD64)
	if err != nil {
		t.Fatalf("LookupTarget: %v", err)
	}
	dir := t.TempDir()
	opts := makePackageTestOptions(t, target)

	tarPath := filepath.Join(dir, ArchiveName(testBuildTag, target))
	if err := WriteArchive(tarPath, &ArchiveInput{
		Tag:        opts.Tag,
		Target:     opts.Target,
		BinaryPath: opts.BinaryPath,
		License:    opts.License,
		Readme:     opts.Readme,
		Launcher:   opts.Launcher,
		CommitTime: opts.CommitTime,
	}); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	debPath := filepath.Join(dir, DebName(testBuildTag, target))
	if err := WriteDebPackage(debPath, &opts); err != nil {
		t.Fatalf("WriteDebPackage: %v", err)
	}
	rpmPath := filepath.Join(dir, RPMName(testBuildTag, target))
	if err := WriteRPMPackage(t.Context(), rpmPath, &opts); err != nil {
		t.Fatalf("WriteRPMPackage: %v", err)
	}

	_, tarEntries := readTarGzEntries(t, tarPath)
	var tarLauncher []byte
	for i := range tarEntries {
		if tarEntries[i].hdr.Name == "usr/local/bin/ze" {
			tarLauncher = tarEntries[i].body
			break
		}
	}
	deb := readDebPackage(t, debPath)
	rpm := readRPMPackage(t, rpmPath)

	want := installlayout.LauncherScript
	if !bytes.Equal(tarLauncher, want) {
		t.Error("tarball launcher differs from installlayout.LauncherScript")
	}
	if !bytes.Equal(deb.dataFiles["./usr/bin/ze"].body, want) {
		t.Error("deb launcher differs from installlayout.LauncherScript")
	}
	if !bytes.Equal(rpm.cpioFiles["/usr/bin/ze"].body, want) {
		t.Error("rpm launcher differs from installlayout.LauncherScript")
	}
}

func TestRealRPMSignedAndUnsignedHashIdentically(t *testing.T) {
	target, err := LookupTarget(osLinux, archAMD64)
	if err != nil {
		t.Fatalf("LookupTarget: %v", err)
	}
	dir := t.TempDir()

	unsignedOpts := makePackageTestOptions(t, target)
	unsignedOpts.GPGSigner = nil
	unsignedPath := filepath.Join(dir, "unsigned.rpm")
	if err := WriteRPMPackage(t.Context(), unsignedPath, &unsignedOpts); err != nil {
		t.Fatalf("WriteRPMPackage(unsigned): %v", err)
	}

	signedOpts := unsignedOpts
	signedOpts.GPGSigner = &fakeGPGSigner{binarySig: bytes.Repeat([]byte{0x99}, 256)}
	signedPath := filepath.Join(dir, "signed.rpm")
	if err := WriteRPMPackage(t.Context(), signedPath, &signedOpts); err != nil {
		t.Fatalf("WriteRPMPackage(signed): %v", err)
	}

	unsignedRaw, err := os.ReadFile(unsignedPath)
	if err != nil {
		t.Fatalf("read unsigned.rpm: %v", err)
	}
	signedRaw, err := os.ReadFile(signedPath)
	if err != nil {
		t.Fatalf("read signed.rpm: %v", err)
	}
	if bytes.Equal(unsignedRaw, signedRaw) {
		t.Fatal("signed and unsigned RPMs have identical raw bytes; expected OpenPGP signature header tags")
	}

	unsignedHash, err := HashRPMFileWithoutSignatureHeader(unsignedPath)
	if err != nil {
		t.Fatalf("HashRPMFileWithoutSignatureHeader(unsigned): %v", err)
	}
	signedHash, err := HashRPMFileWithoutSignatureHeader(signedPath)
	if err != nil {
		t.Fatalf("HashRPMFileWithoutSignatureHeader(signed): %v", err)
	}
	if unsignedHash != signedHash {
		t.Fatalf("real signed vs unsigned RPM hashes differ past signature header:\nunsigned=%s\nsigned  =%s", unsignedHash, signedHash)
	}
}
