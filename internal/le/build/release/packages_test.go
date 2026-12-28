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
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cavaliergopher/cpio"
	"github.com/google/rpmpack"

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
	comps, err := fakeDeterministicCompletions(t.Context(), "", TagMetadata{Tag: testBuildTag}, binPath)
	if err != nil {
		t.Fatalf("fakeDeterministicCompletions: %v", err)
	}
	return PackageOptions{
		Tag:         testBuildTag,
		Target:      target,
		BinaryPath:  binPath,
		License:     []byte("Apache License 2.0\n"),
		Readme:      []byte("# Ze Network OS\n"),
		ModulesTxt:  []byte("# github.com/google/rpmpack v0.7.1\n## explicit; go 1.24\n# golang.org/x/crypto v0.58.0\n"),
		Launcher:    installlayout.LauncherScript,
		Completions: comps,
		CommitTime:  time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
	}
}

// VALIDATES: Debian's copyright file identifies the licence named in NOTICE.
// PREVENTS: a package declaring a different licence from the text it ships.
func TestDebCopyrightNamesZeLicense(t *testing.T) {
	const heading = "GNU AFFERO GENERAL PUBLIC LICENSE"
	copyright := string(RenderPackageCopyright([]byte(heading), nil))
	if !strings.Contains(copyright, "\nCopyright: 2025-2026 Thomas Mangin\n") {
		t.Errorf("wrong copyright holder in Debian copyright:\n%s", copyright)
	}
	if !strings.Contains(copyright, "\nLicense: AGPL-3.0-only\n") {
		t.Errorf("wrong licence declaration in Debian copyright:\n%s", copyright)
	}
	if !strings.Contains(copyright, "\n "+heading+"\n") {
		t.Error("Debian copyright omitted the supplied licence text")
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
			"Depends: passwd\n",
			"Recommends: systemd\n",
		} {
			if !strings.Contains(control, wantLine) {
				t.Errorf("%s deb control missing %q:\n%s", target.Pair(), wantLine, control)
			}
		}
		for _, scriptName := range []string{"./preinst", "./postinst", "./prerm", "./postrm"} {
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

		commonPaths := map[string]int64{
			"/usr/bin/ze":                                  archiveExecMode,
			"/usr/lib/systemd/system/ze.service":           archiveFileMode,
			"/usr/lib/sysusers.d/ze.conf":                  archiveFileMode,
			"/usr/lib/tmpfiles.d/ze-package.conf":          archiveFileMode,
			"/usr/lib/tmpfiles.d/ze.conf":                  archiveFileMode,
			"/usr/lib/ze/" + testBuildTag + "/LICENSE":     archiveFileMode,
			"/usr/lib/ze/" + testBuildTag + "/README.md":   archiveFileMode,
			"/usr/lib/ze/" + testBuildTag + "/ze":          archiveExecMode,
			"/usr/share/bash-completion/completions/ze":    archiveFileMode,
			"/usr/share/fish/vendor_completions.d/ze.fish": archiveFileMode,
			"/usr/share/ze/install-method":                 archiveFileMode,
		}
		debExtra := map[string]int64{
			"/usr/share/doc/ze/copyright":           archiveFileMode,
			"/usr/share/zsh/vendor-completions/_ze": archiveFileMode,
		}
		rpmExtra := map[string]int64{
			"/usr/lib/systemd/system-preset/50-ze.preset": archiveFileMode,
			"/usr/share/licenses/ze/LICENSE":              archiveFileMode,
			"/usr/share/zsh/site-functions/_ze":           archiveFileMode,
		}
		if len(deb.dataFiles) != len(commonPaths)+len(debExtra) {
			t.Errorf("%s deb file count = %d, want %d", target.Pair(), len(deb.dataFiles), len(commonPaths)+len(debExtra))
		}
		if len(rpm.cpioFiles) != len(commonPaths)+len(rpmExtra) {
			t.Errorf("%s rpm file count = %d, want %d", target.Pair(), len(rpm.cpioFiles), len(commonPaths)+len(rpmExtra))
		}
		for absPath, wantMode := range commonPaths {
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
		for absPath, wantMode := range debExtra {
			debEntry, ok := deb.dataFiles["."+absPath]
			if !ok {
				t.Errorf("%s deb missing %s", target.Pair(), absPath)
			} else if debEntry.mode != wantMode {
				t.Errorf("%s deb %s mode = %o, want %o", target.Pair(), absPath, debEntry.mode, wantMode)
			}
		}
		for absPath, wantMode := range rpmExtra {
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

		// RPM must own ONLY Ze-specific dirs, never system directories.
		for _, forbiddenDir := range []string{
			"/usr",
			"/usr/bin",
			"/usr/lib",
			"/usr/lib/systemd/system",
			"/usr/lib/systemd/system-preset",
			"/usr/lib/sysusers.d",
			"/usr/lib/tmpfiles.d",
			"/usr/share",
			"/usr/share/doc",
			"/usr/share/licenses",
		} {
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

type rpmHeaderTag struct {
	rpmType int32
	count   int32
	data    []byte
}

func parseRPMMainHeaderTags(t *testing.T, mainHeader []byte) map[int32]rpmHeaderTag {
	t.Helper()
	if len(mainHeader) < rpmHeaderIntroSize {
		t.Fatalf("main header too short: %d", len(mainHeader))
	}
	nIndex := int(binary.BigEndian.Uint32(mainHeader[8:12]))
	storeOff := rpmHeaderIntroSize + nIndex*rpmHeaderIndexSize
	if storeOff > len(mainHeader) {
		t.Fatalf("rpm index exceeds main header: %d > %d", storeOff, len(mainHeader))
	}
	store := mainHeader[storeOff:]
	tags := make(map[int32]rpmHeaderTag, nIndex)
	for i := range nIndex {
		entry := mainHeader[rpmHeaderIntroSize+i*rpmHeaderIndexSize : rpmHeaderIntroSize+(i+1)*rpmHeaderIndexSize]
		tag := int32(binary.BigEndian.Uint32(entry[0:4]))
		rpmType := int32(binary.BigEndian.Uint32(entry[4:8]))
		offset := int32(binary.BigEndian.Uint32(entry[8:12]))
		count := int32(binary.BigEndian.Uint32(entry[12:16]))
		if offset < 0 || int(offset) >= len(store) {
			continue
		}
		tags[tag] = rpmHeaderTag{
			rpmType: rpmType,
			count:   count,
			data:    store[offset:],
		}
	}
	return tags
}

func readRPMTagString(t *testing.T, tags map[int32]rpmHeaderTag, tag int32) string {
	t.Helper()
	entry, ok := tags[tag]
	if !ok {
		t.Fatalf("missing RPM header tag %d", tag)
	}
	idx := bytes.IndexByte(entry.data, 0)
	if idx < 0 {
		t.Fatalf("unterminated string in RPM header tag %d", tag)
	}
	return string(entry.data[:idx])
}

func readRPMTagStringArray(t *testing.T, tags map[int32]rpmHeaderTag, tag int32) []string {
	t.Helper()
	entry, ok := tags[tag]
	if !ok {
		t.Fatalf("missing RPM header tag %d", tag)
	}
	out := make([]string, 0, entry.count)
	pos := 0
	for range entry.count {
		rel := bytes.IndexByte(entry.data[pos:], 0)
		if rel < 0 {
			t.Fatalf("truncated string array in RPM header tag %d", tag)
		}
		out = append(out, string(entry.data[pos:pos+rel]))
		pos += rel + 1
	}
	return out
}

func readRPMTagUint32Array(t *testing.T, tags map[int32]rpmHeaderTag, tag int32) []uint32 {
	t.Helper()
	entry, ok := tags[tag]
	if !ok {
		t.Fatalf("missing RPM header tag %d", tag)
	}
	need := int(entry.count) * 4
	if len(entry.data) < need {
		t.Fatalf("truncated uint32 array in RPM header tag %d", tag)
	}
	out := make([]uint32, entry.count)
	for i := range entry.count {
		out[i] = binary.BigEndian.Uint32(entry.data[i*4 : (i+1)*4])
	}
	return out
}

func TestDebAndRPMPayloadAndScriptsComplete(t *testing.T) {
	const (
		rpmTagPrein      = 1023
		rpmTagPostin     = 1024
		rpmTagPreun      = 1025
		rpmTagPostun     = 1026
		rpmTagFileFlags  = 1037
		rpmTagRequires   = 1049
		rpmTagPreinProg  = 1085
		rpmTagBasenames  = 1117
		rpmTagDirindexes = 1116
		rpmTagDirnames   = 1118
		rpmTagRecommends = 5046
	)

	target, err := LookupTarget(osLinux, archAMD64)
	if err != nil {
		t.Fatalf("LookupTarget: %v", err)
	}

	origMask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(origMask) })

	dirA := t.TempDir()
	optsA := makePackageTestOptions(t, target)
	optsA.GPGSigner = nil
	debA := filepath.Join(dirA, DebName(testBuildTag, target))
	rpmUnsignedA := filepath.Join(dirA, RPMName(testBuildTag, target))
	if err := WriteDebPackage(debA, &optsA); err != nil {
		t.Fatalf("WriteDebPackage(A): %v", err)
	}
	if err := WriteRPMPackage(t.Context(), rpmUnsignedA, &optsA); err != nil {
		t.Fatalf("WriteRPMPackage(A): %v", err)
	}

	syscall.Umask(0o077)
	dirB := t.TempDir()
	optsB := makePackageTestOptions(t, target)
	optsB.GPGSigner = nil
	debB := filepath.Join(dirB, DebName(testBuildTag, target))
	rpmUnsignedB := filepath.Join(dirB, RPMName(testBuildTag, target))
	if err := WriteDebPackage(debB, &optsB); err != nil {
		t.Fatalf("WriteDebPackage(B): %v", err)
	}
	if err := WriteRPMPackage(t.Context(), rpmUnsignedB, &optsB); err != nil {
		t.Fatalf("WriteRPMPackage(B): %v", err)
	}

	// Verify byte-for-byte reproducibility across builds and umasks.
	debBytesA, err := os.ReadFile(debA)
	if err != nil {
		t.Fatalf("read debA: %v", err)
	}
	debBytesB, err := os.ReadFile(debB)
	if err != nil {
		t.Fatalf("read debB: %v", err)
	}
	if !bytes.Equal(debBytesA, debBytesB) {
		t.Error("DEB package is not byte-identical across two builds")
	}
	rpmBytesA, err := os.ReadFile(rpmUnsignedA)
	if err != nil {
		t.Fatalf("read rpmUnsignedA: %v", err)
	}
	rpmBytesB, err := os.ReadFile(rpmUnsignedB)
	if err != nil {
		t.Fatalf("read rpmUnsignedB: %v", err)
	}
	if !bytes.Equal(rpmBytesA, rpmBytesB) {
		t.Error("unsigned RPM package is not byte-identical across two builds")
	}

	// Verify signed vs unsigned RPM signature-header-free identity.
	signedOpts := optsA
	signedOpts.GPGSigner = &fakeGPGSigner{binarySig: bytes.Repeat([]byte{0x42}, 192)}
	rpmSigned := filepath.Join(dirA, "signed.rpm")
	if err := WriteRPMPackage(t.Context(), rpmSigned, &signedOpts); err != nil {
		t.Fatalf("WriteRPMPackage(signed): %v", err)
	}
	sumUnsigned, err := HashRPMFileWithoutSignatureHeader(rpmUnsignedA)
	if err != nil {
		t.Fatalf("HashRPMFileWithoutSignatureHeader(unsigned): %v", err)
	}
	sumSigned, err := HashRPMFileWithoutSignatureHeader(rpmSigned)
	if err != nil {
		t.Fatalf("HashRPMFileWithoutSignatureHeader(signed): %v", err)
	}
	if sumUnsigned != sumSigned {
		t.Errorf("signed vs unsigned RPM differs past signature header: %s vs %s", sumUnsigned, sumSigned)
	}

	deb := readDebPackage(t, debA)
	rpm := readRPMPackage(t, rpmUnsignedA)
	scripts := PackageMaintainerScripts()

	// Verify sysusers.d, tmpfiles.d, preset, and shell completion contents + zero 'le' roots.
	wantSysusers := "g ze - -\nu ze - \"Ze Network OS\" /etc/ze /usr/sbin/nologin\n"
	wantTmpfilesZe := "d /etc/ze 0700 ze ze -\n"
	wantTmpfilesPkg := "d /var/lib/ze-package 0700 root root -\n"
	wantPreset := "enable ze.service\n"

	for _, check := range []struct {
		name string
		deb  string
		rpm  string
		want []byte
	}{
		{"sysusers.d", "./usr/lib/sysusers.d/ze.conf", "/usr/lib/sysusers.d/ze.conf", []byte(wantSysusers)},
		{"tmpfiles-ze", "./usr/lib/tmpfiles.d/ze.conf", "/usr/lib/tmpfiles.d/ze.conf", []byte(wantTmpfilesZe)},
		{"tmpfiles-pkg", "./usr/lib/tmpfiles.d/ze-package.conf", "/usr/lib/tmpfiles.d/ze-package.conf", []byte(wantTmpfilesPkg)},
		{"bash-comp", "./usr/share/bash-completion/completions/ze", "/usr/share/bash-completion/completions/ze", optsA.Completions.Bash},
		{"fish-comp", "./usr/share/fish/vendor_completions.d/ze.fish", "/usr/share/fish/vendor_completions.d/ze.fish", optsA.Completions.Fish},
		{"zsh-comp", "./usr/share/zsh/vendor-completions/_ze", "/usr/share/zsh/site-functions/_ze", optsA.Completions.Zsh},
	} {
		if got := deb.dataFiles[check.deb].body; !bytes.Equal(got, check.want) {
			t.Errorf("deb %s (%s) mismatch:\ngot:\n%s\nwant:\n%s", check.name, check.deb, got, check.want)
		}
		if got := rpm.cpioFiles[check.rpm].body; !bytes.Equal(got, check.want) {
			t.Errorf("rpm %s (%s) mismatch:\ngot:\n%s\nwant:\n%s", check.name, check.rpm, got, check.want)
		}
	}
	if got := rpm.cpioFiles["/usr/lib/systemd/system-preset/50-ze.preset"].body; !bytes.Equal(got, []byte(wantPreset)) {
		t.Errorf("rpm 50-ze.preset = %q, want %q", got, wantPreset)
	}
	if got := rpm.cpioFiles["/usr/share/licenses/ze/LICENSE"].body; !bytes.Equal(got, optsA.License) {
		t.Errorf("rpm LICENSE = %q, want %q", got, optsA.License)
	}
	if err := ValidatePackageCompletions(PackageCompletions{
		Bash: deb.dataFiles["./usr/share/bash-completion/completions/ze"].body,
		Zsh:  deb.dataFiles["./usr/share/zsh/vendor-completions/_ze"].body,
		Fish: deb.dataFiles["./usr/share/fish/vendor_completions.d/ze.fish"].body,
	}); err != nil {
		t.Errorf("packaged completions failed validation: %v", err)
	}

	// Verify zero VPP, repo configs/keys, or /etc/ze config/secrets in DEB and RPM.
	checkForbiddenPayload := func(kind string, absPaths []string) {
		t.Helper()
		for _, p := range absPaths {
			lower := strings.ToLower(p)
			if strings.Contains(lower, "vpp") {
				t.Errorf("%s payload contains forbidden VPP path %s", kind, p)
			}
			if strings.HasPrefix(lower, "/etc/ze") {
				t.Errorf("%s payload contains forbidden /etc/ze path %s", kind, p)
			}
			if strings.HasPrefix(lower, "/etc/apt") || strings.HasPrefix(lower, "/etc/yum") || strings.HasSuffix(lower, ".asc") || strings.HasSuffix(lower, ".gpg") {
				t.Errorf("%s payload contains forbidden repo config/key path %s", kind, p)
			}
		}
	}
	debAbsPaths := make([]string, 0, len(deb.dataFiles))
	for p := range deb.dataFiles {
		debAbsPaths = append(debAbsPaths, strings.TrimPrefix(p, "."))
	}
	rpmAbsPaths := make([]string, 0, len(rpm.cpioFiles))
	for p := range rpm.cpioFiles {
		rpmAbsPaths = append(rpmAbsPaths, p)
	}
	checkForbiddenPayload("deb", debAbsPaths)
	checkForbiddenPayload("rpm", rpmAbsPaths)

	// Verify DEB control maintainer scripts byte-equality and metadata.
	for name, wantScript := range map[string]string{
		"./preinst":  scripts.PreInstall,
		"./postinst": scripts.PostInstall,
		"./prerm":    scripts.PreRemove,
		"./postrm":   scripts.PostRemove,
	} {
		entry := deb.controlFiles[name]
		if entry.mode != archiveExecMode {
			t.Errorf("deb %s mode = %o, want %o", name, entry.mode, archiveExecMode)
		}
		if string(entry.body) != wantScript {
			t.Errorf("deb %s differs from PackageMaintainerScripts()", name)
		}
	}

	// Verify RPM binary header tags: Requires, Recommends, %pre/%post/%preun/%postun, and %license flag.
	tags := parseRPMMainHeaderTags(t, rpm.mainHeaderRaw)
	requires := readRPMTagStringArray(t, tags, rpmTagRequires)
	for _, wantReq := range []string{"/bin/sh", "shadow-utils"} {
		if !slices.Contains(requires, wantReq) {
			t.Errorf("rpm Requires = %v, missing %q", requires, wantReq)
		}
	}
	recommends := readRPMTagStringArray(t, tags, rpmTagRecommends)
	if !slices.Contains(recommends, "systemd") {
		t.Errorf("rpm Recommends = %v, missing systemd", recommends)
	}
	if got := readRPMTagString(t, tags, rpmTagPreinProg); got != "/bin/sh" {
		t.Errorf("rpm PreinProg = %q, want /bin/sh", got)
	}
	if got := readRPMTagString(t, tags, rpmTagPrein); got != scripts.PreInstall {
		t.Error("rpm Prein differs from PackageMaintainerScripts().PreInstall")
	}
	if got := readRPMTagString(t, tags, rpmTagPostin); got != scripts.PostInstall {
		t.Error("rpm Postin differs from PackageMaintainerScripts().PostInstall")
	}
	if got := readRPMTagString(t, tags, rpmTagPreun); got != scripts.PreRemove {
		t.Error("rpm Preun differs from PackageMaintainerScripts().PreRemove")
	}
	if got := readRPMTagString(t, tags, rpmTagPostun); got != scripts.PostRemove {
		t.Error("rpm Postun differs from PackageMaintainerScripts().PostRemove")
	}

	basenames := readRPMTagStringArray(t, tags, rpmTagBasenames)
	dirIndexes := readRPMTagUint32Array(t, tags, rpmTagDirindexes)
	dirNames := readRPMTagStringArray(t, tags, rpmTagDirnames)
	fileFlags := readRPMTagUint32Array(t, tags, rpmTagFileFlags)
	if len(basenames) != len(dirIndexes) {
		t.Fatalf("rpm file index length mismatch: basenames=%d dirIndexes=%d", len(basenames), len(dirIndexes))
	}
	if len(basenames) != len(fileFlags) {
		t.Fatalf("rpm file index length mismatch: basenames=%d fileFlags=%d", len(basenames), len(fileFlags))
	}
	for _, wantDir := range []string{
		"./usr/",
		"./usr/bin/",
		"./usr/lib/sysusers.d/",
		"./usr/lib/tmpfiles.d/",
		"./usr/share/bash-completion/completions/",
		"./usr/share/fish/vendor_completions.d/",
		"./usr/share/zsh/vendor-completions/",
	} {
		if _, ok := deb.dataDirs[wantDir]; !ok {
			t.Errorf("deb missing parent directory header %q", wantDir)
		}
	}
	foundLicenseFlag := false
	for i, base := range basenames {
		full := dirNames[dirIndexes[i]] + base
		if full == "/usr/share/licenses/ze/LICENSE" {
			foundLicenseFlag = true
			if fileFlags[i] != uint32(rpmpack.LicenceFile) {
				t.Errorf("rpm %s file flag = %d, want %d (rpmpack.LicenceFile)", full, fileFlags[i], rpmpack.LicenceFile)
			}
		} else if fileFlags[i] != uint32(rpmpack.GenericFile) {
			t.Errorf("rpm %s file flag = %d, want %d (GenericFile)", full, fileFlags[i], rpmpack.GenericFile)
		}
	}
	if !foundLicenseFlag {
		t.Error("rpm file index missing /usr/share/licenses/ze/LICENSE")
	}
}

// VALIDATES: spec-vpp-embedded-runtime AC-24 and AC-37: a VPP-enabled release
// package carries exact single-source VPP setup files, preserves the root
// kernel-module pre-step alongside ReadWritePaths=/usr/lib/ze/<T>/vpp, documents
// bundled VPP licenses in /usr/share/doc/ze/copyright, and refuses any VPP
// binary, library, or plugin member.
// PREVENTS: shipping loose VPP binaries/libraries in DEB/RPM or dropping the
// kernel-module pre-step on /usr packages.
func TestPackageHoldsNoVPPFile(t *testing.T) {
	target, err := LookupTarget(osLinux, archAMD64)
	if err != nil {
		t.Fatalf("LookupTarget: %v", err)
	}
	dir := t.TempDir()
	opts := makePackageTestOptions(t, target)
	opts.IncludeVPP = true
	opts.VPPLicenses = []VPPComponentLicense{
		{Component: "vpp", License: "Apache-2.0", Copyright: "FD.io", Text: "Apache License 2.0"},
		{Component: "glibc", License: "LGPL-2.1-or-later", Copyright: "FSF", Text: "GNU LGPL 2.1"},
	}

	debPath := filepath.Join(dir, DebName(testBuildTag, target))
	if err := WriteDebPackage(debPath, &opts); err != nil {
		t.Fatalf("WriteDebPackage: %v", err)
	}
	rpmPath := filepath.Join(dir, RPMName(testBuildTag, target))
	if err := WriteRPMPackage(t.Context(), rpmPath, &opts); err != nil {
		t.Fatalf("WriteRPMPackage: %v", err)
	}

	wantUnit := PackageUnitContentForRelease(testBuildTag)
	if !bytes.Contains(wantUnit, []byte("ReadWritePaths=/usr/lib/ze/"+testBuildTag+"/vpp\n")) {
		t.Fatalf("package unit missing dedicated ReadWritePaths:\n%s", wantUnit)
	}
	if !bytes.Contains(wantUnit, []byte("ExecStartPre="+systemd.KernelModuleLoadCommand("/usr/bin/ze")+"\n")) {
		t.Fatalf("package unit lost kernel module pre-step:\n%s", wantUnit)
	}

	deb := readDebPackage(t, debPath)
	rpm := readRPMPackage(t, rpmPath)

	if got := deb.dataFiles["./usr/lib/systemd/system/ze.service"].body; !bytes.Equal(got, wantUnit) {
		t.Errorf("deb ze.service mismatch:\ngot:\n%s\nwant:\n%s", got, wantUnit)
	}
	if got := rpm.cpioFiles["/usr/lib/systemd/system/ze.service"].body; !bytes.Equal(got, wantUnit) {
		t.Errorf("rpm ze.service mismatch:\ngot:\n%s\nwant:\n%s", got, wantUnit)
	}

	setupFiles := systemd.BuildVPPSetupFiles(systemd.PackageVPPSetupLayout())
	allowedVPP := make(map[string]bool, len(setupFiles))
	for _, f := range setupFiles {
		allowedVPP[f.Path] = true
		debEntry, ok := deb.dataFiles["."+f.Path]
		if !ok {
			t.Errorf("deb missing VPP setup file %s", f.Path)
		} else if debEntry.body == nil || string(debEntry.body) != f.Body {
			t.Errorf("deb setup file %s body mismatch", f.Path)
		}
		rpmEntry, ok := rpm.cpioFiles[f.Path]
		if !ok {
			t.Errorf("rpm missing VPP setup file %s", f.Path)
		} else if string(rpmEntry.body) != f.Body {
			t.Errorf("rpm setup file %s body mismatch", f.Path)
		}
	}

	for _, pkgCopyright := range [][]byte{
		deb.dataFiles["./usr/share/doc/ze/copyright"].body,
		rpm.cpioFiles["/usr/share/doc/ze/copyright"].body,
	} {
		text := string(pkgCopyright)
		for _, want := range []string{"Component: vpp", "Apache-2.0", "Component: glibc", "LGPL-2.1-or-later"} {
			if !strings.Contains(text, want) {
				t.Errorf("/usr/share/doc/ze/copyright missing %q:\n%s", want, text)
			}
		}
	}

	// Verify no forbidden VPP binary, library, or plugin path entered either payload.
	checkAllowed := func(kind string, absPath string) {
		t.Helper()
		lower := strings.ToLower(absPath)
		if strings.HasSuffix(lower, ".so") || strings.Contains(lower, "/vpp_plugins/") {
			t.Errorf("%s unexpectedly shipped shared library/plugin %s", kind, absPath)
		}
		if strings.Contains(lower, "vpp") && !allowedVPP[absPath] {
			t.Errorf("%s shipped non-setup VPP member %s", kind, absPath)
		}
	}
	for p := range deb.dataFiles {
		checkAllowed("deb", strings.TrimPrefix(p, "."))
	}
	for p := range rpm.cpioFiles {
		checkAllowed("rpm", p)
	}

	// Verify validatePackageFilePath refuses VPP binaries, libs, and plugins even when IncludeVPP is true.
	for _, forbidden := range []string{
		"/usr/bin/vpp",
		"/usr/lib/ze/" + testBuildTag + "/vpp/runtime/bin/vpp",
		"/usr/lib/ze/" + testBuildTag + "/vpp/runtime/lib/vpp_plugins/acl_plugin.so",
		"/usr/lib/ze/vpp-bundle.tar.zst",
		"/usr/lib/x86_64-linux-gnu/libvppinfra.so",
	} {
		if err := validatePackageFilePath(forbidden, true); err == nil {
			t.Errorf("validatePackageFilePath(%q, true) succeeded; want refusal", forbidden)
		}
	}
}
