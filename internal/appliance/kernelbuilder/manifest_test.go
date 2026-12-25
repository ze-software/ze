package kernelbuilder

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildELF64WithPTNote constructs a minimal valid 64-bit little-endian ELF
// binary with a PT_NOTE program header holding a preceding non-GNU note and an
// NT_GNU_BUILD_ID note.
func buildELF64WithPTNote(t *testing.T, machine elf.Machine, buildID []byte) []byte {
	t.Helper()
	notes := buildTestELFNotes(t, buildID)

	const (
		ehdrSize = 64
		phdrSize = 56
		noteOff  = ehdrSize + phdrSize
	)
	var buf bytes.Buffer
	ehdr := elf.Header64{
		Ident:     [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:      uint16(elf.ET_EXEC),
		Machine:   uint16(machine),
		Version:   uint32(elf.EV_CURRENT),
		Phoff:     ehdrSize,
		Ehsize:    ehdrSize,
		Phentsize: phdrSize,
		Phnum:     1,
	}
	if err := binary.Write(&buf, binary.LittleEndian, &ehdr); err != nil {
		t.Fatal(err)
	}
	phdr := elf.Prog64{
		Type:   uint32(elf.PT_NOTE),
		Flags:  uint32(elf.PF_R),
		Off:    noteOff,
		Filesz: uint64(len(notes)),
		Memsz:  uint64(len(notes)),
		Align:  4,
	}
	if err := binary.Write(&buf, binary.LittleEndian, &phdr); err != nil {
		t.Fatal(err)
	}
	buf.Write(notes)
	return buf.Bytes()
}

// buildELF64WithSHTNote constructs a minimal valid 64-bit little-endian ELF
// binary carrying NT_GNU_BUILD_ID only in an SHT_NOTE section (no PT_NOTE).
func buildELF64WithSHTNote(t *testing.T, machine elf.Machine, buildID []byte) []byte {
	t.Helper()
	notes := buildTestELFNotes(t, buildID)
	shstrtab := []byte("\x00.notes\x00.shstrtab\x00")

	const (
		ehdrSize = 64
		shdrSize = 64
	)
	notesOff := uint64(ehdrSize)
	shstrOff := notesOff + uint64(len(notes))
	shoff := (shstrOff + uint64(len(shstrtab)) + 7) &^ 7

	var buf bytes.Buffer
	ehdr := elf.Header64{
		Ident:     [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:      uint16(elf.ET_EXEC),
		Machine:   uint16(machine),
		Version:   uint32(elf.EV_CURRENT),
		Shoff:     shoff,
		Ehsize:    ehdrSize,
		Shentsize: shdrSize,
		Shnum:     3,
		Shstrndx:  2,
	}
	if err := binary.Write(&buf, binary.LittleEndian, &ehdr); err != nil {
		t.Fatal(err)
	}
	buf.Write(notes)
	buf.Write(shstrtab)
	for uint64(buf.Len()) < shoff {
		buf.WriteByte(0)
	}
	sections := []elf.Section64{
		{},
		{
			Name:      1, // ".notes"
			Type:      uint32(elf.SHT_NOTE),
			Off:       notesOff,
			Size:      uint64(len(notes)),
			Addralign: 4,
		},
		{
			Name:      8, // ".shstrtab"
			Type:      uint32(elf.SHT_STRTAB),
			Off:       shstrOff,
			Size:      uint64(len(shstrtab)),
			Addralign: 1,
		},
	}
	for i := range sections {
		if err := binary.Write(&buf, binary.LittleEndian, &sections[i]); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func buildTestELFNotes(t *testing.T, buildID []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	writeNote := func(name string, noteType uint32, desc []byte) {
		nameBytes := append([]byte(name), 0)
		for _, field := range []uint32{uint32(len(nameBytes)), uint32(len(desc)), noteType} {
			if err := binary.Write(&buf, binary.LittleEndian, field); err != nil {
				t.Fatal(err)
			}
		}
		buf.Write(nameBytes)
		for buf.Len()%4 != 0 {
			buf.WriteByte(0)
		}
		buf.Write(desc)
		for buf.Len()%4 != 0 {
			buf.WriteByte(0)
		}
	}
	// Preceding non-GNU note proves iteration skips unrelated notes.
	writeNote("Linux", 0, []byte{0x07, 0x04, 0x00, 0x00})
	writeNote("GNU", elfNTGNUBuildID, buildID)
	return buf.Bytes()
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// VALIDATES: AC-6, AC-7, AC-15 of spec-show-system-kernel. Emits a complete,
// deterministic kernel-manifest.json for both amd64 and arm64 runtime builds
// from kernel.release, compile.h/utsversion.h, vmlinux ELF NT_GNU_BUILD_ID,
// .config, vmlinuz, and patches/series with explicit security-backport headers
// only, writes kernel-manifest.json before kernel.version, removes the worker
// staging file, and rejects malformed patch series names.
// PREVENTS: missing or non-deterministic build provenance, version-inferred
// CVE claims, stale staging files, or premature kernel.version completion marks.
func TestWriteKernelManifestMatchesBuildArtifacts(t *testing.T) {
	version := pinnedKernelVersion(t)
	sourceDigest, tracked := SourceDigest(version)
	if !tracked {
		t.Fatalf("pinned kernel %s has no tracked digest", version)
	}

	t.Run("amd64-pt-note-and-explicit-backports", func(t *testing.T) {
		root := t.TempDir()
		buildTree := filepath.Join(root, "kbuild")
		outDir := filepath.Join(root, "out")
		patchesDir := filepath.Join(root, "patches")

		amd64BuildID := []byte{
			0xde, 0xad, 0xbe, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab,
			0xcd, 0xef, 0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x80,
		}
		configBytes := []byte("CONFIG_IKCONFIG=y\nCONFIG_IKCONFIG_PROC=y\n")
		vmlinuzBytes := []byte("synthetic-amd64-bzImage-payload")
		patch1Bytes := []byte("From: Ze kernel maintainers\nSubject: [PATCH] net: add feature\n\nPlain feature patch with no CVE headers.\n--- a/net/core/dev.c\n+++ b/net/core/dev.c\n")
		patch2Bytes := []byte("From: Ze security\nSubject: [PATCH 2/2] net: fix bounds check in parser\nCVE: CVE-2026-12345\nUpstream-Commit: 0123456789abcdef0123456789abcdef01234567\nSecurity-Backport: Fix out-of-bounds read in parser\n\n--- a/net/ipv4/route.c\n+++ b/net/ipv4/route.c\n")

		writeFixture(t, buildTree, "include/config/kernel.release", version+"-ze\n")
		writeFixture(t, buildTree, "include/generated/compile.h",
			"#define UTS_MACHINE\t\t\"x86_64\"\n"+
				"#define UTS_VERSION\t\t\"#1 SMP PREEMPT_DYNAMIC Fri Dec 25 00:10:35 UTC 2026\"\n"+
				"#define LINUX_COMPILER\t\t\"gcc (Debian 12.2.0-14) 12.2.0, GNU ld (GNU Binutils for Debian) 2.40\"\n")
		if err := os.WriteFile(filepath.Join(buildTree, "vmlinux"), buildELF64WithPTNote(t, elf.EM_X86_64, amd64BuildID), 0o600); err != nil {
			t.Fatal(err)
		}
		writeFixture(t, outDir, "config", string(configBytes))
		writeFixture(t, outDir, "vmlinuz", string(vmlinuzBytes))
		writeFixture(t, patchesDir, "series", "# ordered runtime patches\n\n0001-feature.patch\n0002-cve-fix.patch\n")
		writeFixture(t, patchesDir, "0001-feature.patch", string(patch1Bytes))
		writeFixture(t, patchesDir, "0002-cve-fix.patch", string(patch2Bytes))

		workerReq := WorkerRequest{
			Version: version, Arch: archAMD64, Profile: "runtime", Modules: modulesYes,
			OutputDir: outDir, PatchesDir: patchesDir,
		}
		if err := writeWorkerManifestMetadata(workerReq, buildTree); err != nil {
			t.Fatalf("writeWorkerManifestMetadata: %v", err)
		}

		buildReq := Request{
			Root: root, Version: version, Arch: archX8664, Profile: "runtime",
			Target: targetRuntime, Modules: modulesYes, OutputDir: outDir,
		}
		if err := writeKernelManifest(outDir, buildReq, backendDocker); err != nil {
			t.Fatalf("writeKernelManifest: %v", err)
		}

		// Staging file must be cleaned up after final manifest publication.
		if _, err := os.Stat(filepath.Join(outDir, workerManifestStagingName)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("staging file survived writeKernelManifest: %v", err)
		}

		raw, err := os.ReadFile(filepath.Join(outDir, ManifestName))
		if err != nil {
			t.Fatalf("read %s: %v", ManifestName, err)
		}
		var got KernelManifest
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal manifest: %v", err)
		}

		if got.SchemaVersion != ManifestSchemaVersion {
			t.Errorf("schema-version = %d, want %d", got.SchemaVersion, ManifestSchemaVersion)
		}
		if got.KernelRelease != version+"-ze" {
			t.Errorf("kernel-release = %q, want %q", got.KernelRelease, version+"-ze")
		}
		if got.Architecture != archAMD64 {
			t.Errorf("architecture = %q, want %q", got.Architecture, archAMD64)
		}
		if wantID := hex.EncodeToString(amd64BuildID); got.BuildID != wantID {
			t.Errorf("build-id = %q, want %q", got.BuildID, wantID)
		}
		if got.BuildDate != "2026-12-25T00:10:35Z" {
			t.Errorf("build-date = %q, want %q", got.BuildDate, "2026-12-25T00:10:35Z")
		}
		if wantCompiler := "gcc (Debian 12.2.0-14) 12.2.0, GNU ld (GNU Binutils for Debian) 2.40"; got.Compiler != wantCompiler {
			t.Errorf("compiler = %q, want %q", got.Compiler, wantCompiler)
		}
		if wantCfg := sha256HexBytes(configBytes); got.ConfigSHA256 != wantCfg {
			t.Errorf("config-sha256 = %q, want %q", got.ConfigSHA256, wantCfg)
		}
		if wantImg := sha256HexBytes(vmlinuzBytes); got.VmlinuzSHA256 != wantImg {
			t.Errorf("vmlinuz-sha256 = %q, want %q", got.VmlinuzSHA256, wantImg)
		}
		if got.UpstreamVersion != version {
			t.Errorf("upstream-version = %q, want %q", got.UpstreamVersion, version)
		}
		if wantURL := kernelTarballURL(version); got.SourceURL != wantURL {
			t.Errorf("source-url = %q, want %q", got.SourceURL, wantURL)
		}
		if got.SourceSHA256 != sourceDigest {
			t.Errorf("source-sha256 = %q, want %q", got.SourceSHA256, sourceDigest)
		}
		if got.Builder != backendDocker || got.Profile != "runtime" {
			t.Errorf("builder=%q profile=%q, want docker/runtime", got.Builder, got.Profile)
		}

		if len(got.Patches) != 2 {
			t.Fatalf("patches len = %d, want 2", len(got.Patches))
		}
		if got.Patches[0].Name != "0001-feature.patch" || got.Patches[0].SHA256 != sha256HexBytes(patch1Bytes) || got.Patches[0].Subject != "net: add feature" {
			t.Errorf("patch[0] = %+v", got.Patches[0])
		}
		if len(got.Patches[0].SecurityBackports) != 0 {
			t.Errorf("unannotated patch[0] recorded security-backports %v", got.Patches[0].SecurityBackports)
		}
		if got.Patches[1].Name != "0002-cve-fix.patch" || got.Patches[1].SHA256 != sha256HexBytes(patch2Bytes) || got.Patches[1].Subject != "net: fix bounds check in parser" {
			t.Errorf("patch[1] = %+v", got.Patches[1])
		}
		if len(got.Patches[1].SecurityBackports) != 1 || got.Patches[1].SecurityBackports[0] != "CVE-2026-12345" {
			t.Errorf("patch[1].security-backports = %v, want [CVE-2026-12345]", got.Patches[1].SecurityBackports)
		}

		if len(got.SecurityBackports) != 1 {
			t.Fatalf("security-backports len = %d, want 1", len(got.SecurityBackports))
		}
		bp := got.SecurityBackports[0]
		if bp.ID != "CVE-2026-12345" || bp.Patch != "0002-cve-fix.patch" || bp.UpstreamCommit != "0123456789abcdef0123456789abcdef01234567" || bp.Description != "Fix out-of-bounds read in parser" {
			t.Errorf("security-backports[0] = %+v", bp)
		}

		wantRev := computeSourceRevision(version, sourceDigest, got.Patches)
		if got.SourceRevision != wantRev || !strings.HasPrefix(got.SourceRevision, "v"+version+"+sha256:") {
			t.Errorf("source-revision = %q, want %q", got.SourceRevision, wantRev)
		}
		reordered := []KernelPatch{got.Patches[1], got.Patches[0]}
		if computeSourceRevision(version, sourceDigest, reordered) == got.SourceRevision {
			t.Error("source-revision did not change when patch order changed")
		}
	})

	t.Run("arm64-sht-note-utsversion-and-empty-backports", func(t *testing.T) {
		root := t.TempDir()
		buildTree := filepath.Join(root, "kbuild")
		outDir := filepath.Join(root, "out")
		patchesDir := filepath.Join(root, "patches")

		arm64BuildID := []byte{
			0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x11, 0x22, 0x33, 0x44,
			0x55, 0x66, 0x77, 0x88, 0x99, 0x00, 0x12, 0x34, 0x56, 0x78,
		}
		writeFixture(t, buildTree, "include/config/kernel.release", version+"-ze\n")
		writeFixture(t, buildTree, "include/generated/compile.h",
			"#define UTS_MACHINE\t\t\"aarch64\"\n"+
				"#define LINUX_COMPILER\t\t\"aarch64-alpine-linux-musl-gcc (Alpine 14.2.0) 14.2.0\"\n")
		writeFixture(t, buildTree, "include/generated/utsversion.h",
			"#define UTS_VERSION \"#1 SMP Tue Oct  6 09:08:07 UTC 2026\"\n")
		if err := os.WriteFile(filepath.Join(buildTree, "vmlinux"), buildELF64WithSHTNote(t, elf.EM_AARCH64, arm64BuildID), 0o600); err != nil {
			t.Fatal(err)
		}
		writeFixture(t, outDir, "config", "CONFIG_ARM64=y\n")
		writeFixture(t, outDir, "vmlinuz", "synthetic-arm64-Image-payload")
		writeFixture(t, patchesDir, "series", "0001-plain.patch\n")
		writeFixture(t, patchesDir, "0001-plain.patch", "Subject: [PATCH] arm64: plain fix\n\nNo security headers.\n--- a/arch/arm64/Makefile\n+++ b/arch/arm64/Makefile\n")

		workerReq := WorkerRequest{
			Version: version, Arch: archARM64, Profile: "runtime", Modules: modulesYes,
			OutputDir: outDir, PatchesDir: patchesDir,
		}
		if err := writeWorkerManifestMetadata(workerReq, buildTree); err != nil {
			t.Fatalf("writeWorkerManifestMetadata: %v", err)
		}
		buildReq := Request{
			Root: root, Version: version, Arch: archAArch64, Profile: "runtime",
			Target: targetRuntime, Modules: modulesYes, OutputDir: outDir,
		}
		if err := writeKernelManifest(outDir, buildReq, backendQEMU); err != nil {
			t.Fatalf("writeKernelManifest: %v", err)
		}

		raw, err := os.ReadFile(filepath.Join(outDir, ManifestName))
		if err != nil {
			t.Fatal(err)
		}
		// Empty security-backports must serialize as [] (never null).
		if !strings.Contains(string(raw), `"security-backports": []`) {
			t.Errorf("manifest did not serialize empty security-backports as []:\n%s", raw)
		}
		var got KernelManifest
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.Architecture != archARM64 {
			t.Errorf("architecture = %q, want %q", got.Architecture, archARM64)
		}
		if wantID := hex.EncodeToString(arm64BuildID); got.BuildID != wantID {
			t.Errorf("build-id = %q, want %q", got.BuildID, wantID)
		}
		if got.BuildDate != "2026-10-06T09:08:07Z" {
			t.Errorf("build-date = %q, want %q", got.BuildDate, "2026-10-06T09:08:07Z")
		}
		if got.Builder != backendQEMU {
			t.Errorf("builder = %q, want %q", got.Builder, backendQEMU)
		}
		if len(got.SecurityBackports) != 0 {
			t.Errorf("security-backports = %+v, want empty (never inferred from kernel version)", got.SecurityBackports)
		}
	})

	t.Run("manifest-written-before-kernel-version-marker", func(t *testing.T) {
		hostIs(t, archAMD64)
		root := t.TempDir()
		writeFixture(t, root, "configs/runtime.config", "CONFIG_A=y\n")
		writeFixture(t, root, "deploy/kernel/builder/Dockerfile", "FROM scratch\n")
		outDir := filepath.Join(root, "out")

		pinHostWithoutAContainerStore(t)
		pinDockerCreateOutput(t)
		oldAvail := commandAvailable
		oldRun := runCommand
		t.Cleanup(func() {
			commandAvailable = oldAvail
			runCommand = oldRun
		})
		commandAvailable = func(name string) bool { return name == backendDocker }

		// First: worker fails to stage manifest metadata -> Build must fail
		// BEFORE writing kernel.version so runtimekernel_publish never adopts
		// a manifest-less staging directory.
		runCommand = func(context.Context, Request, string, ...string) error { return nil }
		req := Request{
			Root: root, Version: version, Arch: archAMD64, Profile: "runtime",
			Builder: backendDocker, Target: targetRuntime, SourceDir: "configs",
			OutputDir: outDir, BuilderDir: "deploy/kernel/builder", CommonDir: "configs",
			Fragments: []string{"configs/runtime.config"}, Stdout: os.Stdout, Stderr: os.Stderr,
		}
		if err := Build(context.Background(), req); err == nil {
			t.Fatal("Build succeeded without worker manifest metadata")
		}
		if _, err := os.Stat(filepath.Join(outDir, ProvenanceName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s was written despite manifest failure: %v", ProvenanceName, err)
		}

		// Second: worker stages metadata -> Build writes kernel-manifest.json
		// and then writes kernel.version last.
		buildTree := filepath.Join(root, "tree")
		writeFixture(t, buildTree, "include/config/kernel.release", version+"-ze\n")
		writeFixture(t, outDir, "config", "CONFIG_A=y\n")
		writeFixture(t, outDir, "vmlinuz", "kernel-bytes")
		runCommand = func(_ context.Context, _ Request, _ string, args ...string) error {
			if len(args) > 0 && args[0] == "start" {
				return writeWorkerManifestMetadata(WorkerRequest{
					Version: version, Arch: archAMD64, Profile: "runtime", Modules: modulesYes,
					OutputDir: outDir, Stdout: io.Discard, Stderr: io.Discard,
				}, buildTree)
			}
			return nil
		}
		if err := Build(context.Background(), req); err != nil {
			t.Fatalf("Build with staged manifest metadata failed: %v", err)
		}
		for _, name := range []string{ManifestName, ProvenanceName} {
			if _, err := os.Stat(filepath.Join(outDir, name)); err != nil {
				t.Errorf("Build did not publish %s: %v", name, err)
			}
		}
		if _, err := os.Stat(filepath.Join(outDir, workerManifestStagingName)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("staging file %s was not removed after Build", workerManifestStagingName)
		}
	})

	t.Run("rejects-malformed-patch-series-names", func(t *testing.T) {
		for _, bad := range []string{"../escape.patch", "nested/dir.patch", `win\sep.patch`, "."} {
			t.Run(bad, func(t *testing.T) {
				patchesDir := t.TempDir()
				writeFixture(t, patchesDir, "series", bad+"\n")
				_, _, err := collectPatchMetadata(patchesDir)
				if err == nil || !strings.Contains(err.Error(), "invalid patch name in series") {
					t.Fatalf("collectPatchMetadata(%q) = %v, want invalid patch name refusal", bad, err)
				}
			})
		}
	})
}
