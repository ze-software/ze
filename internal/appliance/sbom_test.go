// Design: docs/architecture/appliance/build-artifacts.md -- SPDX 2.3 SBOM generation tests.

package appliance

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestSBOMListsBuildInfoModules verifies that writeImageSBOM emits valid SPDX
// 2.3 JSON listing every Go module from Go build info (with version and
// SHA-256 checksum) plus the runtime Linux kernel version, and that its
// returned digest matches the exact written file bytes.
// VALIDATES: AC-22 SPDX 2.3 SBOM module inventory, kernel entry, and SHA-256 binding.
// PREVENTS: missing Go module dependencies or unverified SBOM digests.
func TestSBOMListsBuildInfoModules(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	binaries, err := readBuildInfoFiles([]string{exe})
	if err != nil {
		t.Fatalf("readBuildInfoFiles: %v", err)
	}
	if len(binaries) != 1 || binaries[0].Info == nil {
		t.Fatalf("expected 1 binary with build info, got %+v", binaries)
	}

	sbomPath := filepath.Join(t.TempDir(), "ze-20261202-120000.img.spdx.json")
	digest, err := writeImageSBOM(sbomPath, "ze-20261202-120000.img", archAMD64, binaries, "6.12.5")
	if err != nil {
		t.Fatalf("writeImageSBOM: %v", err)
	}

	raw, err := os.ReadFile(sbomPath)
	if err != nil {
		t.Fatalf("read SBOM file: %v", err)
	}
	sum := sha256.Sum256(raw)
	wantHex := hex.EncodeToString(sum[:])
	if digest.SHA256 != wantHex {
		t.Errorf("SBOM digest = %q, want %q", digest.SHA256, wantHex)
	}
	if digest.Name != filepath.Base(sbomPath) {
		t.Errorf("SBOM name = %q, want %q", digest.Name, filepath.Base(sbomPath))
	}

	var doc spdxDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal SPDX JSON: %v", err)
	}
	if doc.SPDXVersion != "SPDX-2.3" {
		t.Errorf("spdxVersion = %q, want SPDX-2.3", doc.SPDXVersion)
	}
	if doc.DataLicense != "CC0-1.0" {
		t.Errorf("dataLicense = %q, want CC0-1.0", doc.DataLicense)
	}
	if doc.SPDXID != "SPDXRef-DOCUMENT" {
		t.Errorf("SPDXID = %q, want SPDXRef-DOCUMENT", doc.SPDXID)
	}

	pkgsByName := make(map[string]spdxPackage, len(doc.Packages))
	for _, p := range doc.Packages {
		pkgsByName[p.Name] = p
	}

	kernelPkg, ok := pkgsByName["linux-kernel"]
	if !ok {
		t.Fatal("SBOM missing linux-kernel package")
	}
	if kernelPkg.VersionInfo != "6.12.5" {
		t.Errorf("linux-kernel versionInfo = %q, want 6.12.5", kernelPkg.VersionInfo)
	}

	checkedDeps := 0
	for _, dep := range binaries[0].Info.Deps {
		eff := dep
		if dep.Replace != nil {
			eff = dep.Replace
		}
		pkg, found := pkgsByName[eff.Path]
		if !found {
			t.Errorf("SBOM missing Go module %q", eff.Path)
			continue
		}
		if pkg.VersionInfo != eff.Version {
			t.Errorf("module %s versionInfo = %q, want %q", eff.Path, pkg.VersionInfo, eff.Version)
		}
		if eff.Sum != "" && len(pkg.Checksums) == 0 {
			t.Errorf("module %s has Go sum %q but no SPDX checksum", eff.Path, eff.Sum)
		}
		checkedDeps++
	}
	if checkedDeps == 0 {
		t.Error("test binary reported zero Go module dependencies")
	}
}

// buildMinimalSquashFS constructs a minimal SquashFS v4 image matching
// gokrazy's layout (zlib data blocks, uncompressed metadata blocks) with
// one subdirectory per key in dirs (dirName -> fileName -> content).
func buildMinimalSquashFS(t *testing.T, dirs map[string]map[string][]byte) []byte {
	t.Helper()
	const blockSize = 131072
	var out bytes.Buffer
	out.Write(make([]byte, squashfsHeaderBytes))

	var inodeBuf bytes.Buffer
	var dirBuf bytes.Buffer
	var nextInode uint32 = 1

	type entryRef struct {
		name      string
		entryType uint16
		inodeOff  uint16
		inodeNum  uint32
	}

	var rootEntries []entryRef
	for dirName, files := range dirs {
		var subEntries []entryRef
		for fileName, content := range files {
			fileStart := uint32(out.Len())
			var blockSizes []uint32
			for off := 0; off < len(content); off += blockSize {
				chunk := content[off:min(off+blockSize, len(content))]
				var comp bytes.Buffer
				zw := zlib.NewWriter(&comp)
				if _, err := zw.Write(chunk); err != nil {
					t.Fatal(err)
				}
				if err := zw.Close(); err != nil {
					t.Fatal(err)
				}
				if comp.Len() < len(chunk) {
					out.Write(comp.Bytes())
					blockSizes = append(blockSizes, uint32(comp.Len()))
				} else {
					out.Write(chunk)
					blockSizes = append(blockSizes, uint32(len(chunk))|squashfsBlockUncompBit)
				}
			}

			inodeOff := uint16(inodeBuf.Len())
			inodeNum := nextInode
			nextInode++
			// regInodeHeader (32 bytes) + blockSizes
			_ = binary.Write(&inodeBuf, binary.LittleEndian, struct {
				InodeType   uint16
				Mode        uint16
				Uid         uint16
				Gid         uint16
				Mtime       int32
				InodeNumber uint32
				StartBlock  uint32
				Fragment    uint32
				Offset      uint32
				FileSize    uint32
			}{
				InodeType:   squashfsFileType,
				Mode:        0o555,
				InodeNumber: inodeNum,
				StartBlock:  fileStart,
				Fragment:    0xFFFFFFFF,
				FileSize:    uint32(len(content)),
			})
			_ = binary.Write(&inodeBuf, binary.LittleEndian, blockSizes)

			subEntries = append(subEntries, entryRef{
				name:      fileName,
				entryType: squashfsFileType,
				inodeOff:  inodeOff,
				inodeNum:  inodeNum,
			})
		}

		dirOff := dirBuf.Len()
		writeDirBlock := func(entries []entryRef) {
			if len(entries) == 0 {
				return
			}
			_ = binary.Write(&dirBuf, binary.LittleEndian, struct {
				Count       uint32
				StartBlock  uint32
				InodeOffset uint32
			}{
				Count:       uint32(len(entries) - 1),
				StartBlock:  0,
				InodeOffset: entries[0].inodeNum,
			})
			for _, e := range entries {
				_ = binary.Write(&dirBuf, binary.LittleEndian, struct {
					Offset      uint16
					InodeNumber int16
					EntryType   uint16
					Size        uint16
				}{
					Offset:      e.inodeOff,
					InodeNumber: int16(e.inodeNum - entries[0].inodeNum),
					EntryType:   e.entryType,
					Size:        uint16(len(e.name) - 1),
				})
				dirBuf.WriteString(e.name)
			}
		}
		writeDirBlock(subEntries)
		dirLen := dirBuf.Len() - dirOff

		subInodeOff := uint16(inodeBuf.Len())
		subInodeNum := nextInode
		nextInode++
		_ = binary.Write(&inodeBuf, binary.LittleEndian, struct {
			InodeType   uint16
			Mode        uint16
			Uid         uint16
			Gid         uint16
			Mtime       int32
			InodeNumber uint32
			StartBlock  uint32
			Nlink       uint32
			FileSize    uint16
			Offset      uint16
			ParentInode uint32
		}{
			InodeType:   squashfsDirType,
			Mode:        0o555,
			InodeNumber: subInodeNum,
			StartBlock:  0,
			Nlink:       2,
			FileSize:    uint16(dirLen + 3),
			Offset:      uint16(dirOff),
		})
		rootEntries = append(rootEntries, entryRef{
			name:      dirName,
			entryType: squashfsDirType,
			inodeOff:  subInodeOff,
			inodeNum:  subInodeNum,
		})
	}

	rootDirOff := dirBuf.Len()
	if len(rootEntries) > 0 {
		_ = binary.Write(&dirBuf, binary.LittleEndian, struct {
			Count       uint32
			StartBlock  uint32
			InodeOffset uint32
		}{
			Count:       uint32(len(rootEntries) - 1),
			StartBlock:  0,
			InodeOffset: rootEntries[0].inodeNum,
		})
		for _, e := range rootEntries {
			_ = binary.Write(&dirBuf, binary.LittleEndian, struct {
				Offset      uint16
				InodeNumber int16
				EntryType   uint16
				Size        uint16
			}{
				Offset:      e.inodeOff,
				InodeNumber: int16(e.inodeNum - rootEntries[0].inodeNum),
				EntryType:   e.entryType,
				Size:        uint16(len(e.name) - 1),
			})
			dirBuf.WriteString(e.name)
		}
	}
	rootDirLen := dirBuf.Len() - rootDirOff

	rootInodeOff := uint16(inodeBuf.Len())
	rootInodeNum := nextInode
	_ = binary.Write(&inodeBuf, binary.LittleEndian, struct {
		InodeType   uint16
		Mode        uint16
		Uid         uint16
		Gid         uint16
		Mtime       int32
		InodeNumber uint32
		StartBlock  uint32
		Nlink       uint32
		FileSize    uint16
		Offset      uint16
		ParentInode uint32
	}{
		InodeType:   squashfsDirType,
		Mode:        0o555,
		InodeNumber: rootInodeNum,
		StartBlock:  0,
		Nlink:       2,
		FileSize:    uint16(rootDirLen + 3),
		Offset:      uint16(rootDirOff),
	})

	inodeTableStart := int64(out.Len())
	_ = binary.Write(&out, binary.LittleEndian, uint16(inodeBuf.Len())|squashfsMetaUncompBit)
	out.Write(inodeBuf.Bytes())

	dirTableStart := int64(out.Len())
	_ = binary.Write(&out, binary.LittleEndian, uint16(dirBuf.Len())|squashfsMetaUncompBit)
	out.Write(dirBuf.Bytes())

	bytesUsed := int64(out.Len())
	img := out.Bytes()
	binary.LittleEndian.PutUint32(img[0:4], squashfsMagic)
	binary.LittleEndian.PutUint32(img[4:8], rootInodeNum)
	binary.LittleEndian.PutUint32(img[12:16], blockSize)
	binary.LittleEndian.PutUint16(img[20:22], squashfsCompZlib)
	binary.LittleEndian.PutUint16(img[28:30], 4)
	binary.LittleEndian.PutUint64(img[32:40], uint64(rootInodeOff))
	binary.LittleEndian.PutUint64(img[40:48], uint64(bytesUsed))
	binary.LittleEndian.PutUint64(img[64:72], uint64(inodeTableStart))
	binary.LittleEndian.PutUint64(img[72:80], uint64(dirTableStart))
	return img
}

// TestInspectSquashFSRootReadsNoticeAndBinaries verifies the built-in SquashFS
// v4 reader extracts /etc/linux-gpl-notice kernel provenance and (on Linux ELF
// hosts) Go build info directly from a gokrazy SquashFS root filesystem.
// VALIDATES: AC-22 SquashFS root inspection for kernel version and Go binaries.
// PREVENTS: build-time SBOM generation missing root binaries or kernel version.
func TestInspectSquashFSRootReadsNoticeAndBinaries(t *testing.T) {
	dirs := map[string]map[string][]byte{
		"etc": {
			"linux-gpl-notice": []byte("Linux 6.12.9 (Ze runtime kernel)\nLicensed under GPLv2\n"),
		},
	}
	if runtime.GOOS == "linux" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		exeBytes, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		dirs["user"] = map[string][]byte{"ze": exeBytes}
	}

	sqBytes := buildMinimalSquashFS(t, dirs)
	bins, _, kernelVer, err := inspectSquashFSRoot(io.NewSectionReader(bytes.NewReader(sqBytes), 0, int64(len(sqBytes))))
	if err != nil {
		t.Fatalf("inspectSquashFSRoot: %v", err)
	}
	if kernelVer != "6.12.9" {
		t.Errorf("kernelVersion = %q, want 6.12.9", kernelVer)
	}
	if runtime.GOOS == "linux" && len(bins) == 0 {
		t.Error("expected at least 1 Go binary extracted from SquashFS root on Linux")
	}
}
