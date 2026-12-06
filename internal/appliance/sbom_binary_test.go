// Design: docs/architecture/appliance/build-artifacts.md -- deterministic SPDX 2.3 binary SBOM generation.
// VALIDATES: spec-release-package-lifecycle AC-5 — WriteBinarySBOM emits deterministic
// SPDX 2.3 JSON from Go build info using an explicit creation timestamp, binary
// SHA-256, sorted Go module packages, and atomic file publication.
// PREVENTS: wall-clock timestamps breaking SBOM reproducibility or omitting binary/module provenance.
package appliance

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

func TestWriteBinarySBOMDeterministic(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	info, err := buildinfo.ReadFile(exe)
	if err != nil {
		t.Fatalf("buildinfo.ReadFile: %v", err)
	}
	wantBinSHA, err := fileSHA256Hex(exe)
	if err != nil {
		t.Fatalf("fileSHA256Hex: %v", err)
	}

	const releaseVersion = "26.12.06"
	createdAt := time.Date(2026, 12, 6, 14, 15, 16, 0, time.UTC)

	outA := filepath.Join(t.TempDir(), "run-a", "ze_linux_amd64.spdx.json")
	outB := filepath.Join(t.TempDir(), "run-b-longer-path", "other.spdx.json")

	sumA, err := WriteBinarySBOM(exe, outA, releaseVersion, createdAt)
	if err != nil {
		t.Fatalf("WriteBinarySBOM(A): %v", err)
	}
	sumB, err := WriteBinarySBOM(exe, outB, releaseVersion, createdAt)
	if err != nil {
		t.Fatalf("WriteBinarySBOM(B): %v", err)
	}
	if sumA != sumB {
		t.Errorf("returned SBOM SHA-256 differs: %q vs %q", sumA, sumB)
	}

	rawA, err := os.ReadFile(outA)
	if err != nil {
		t.Fatalf("read %s: %v", outA, err)
	}
	rawB, err := os.ReadFile(outB)
	if err != nil {
		t.Fatalf("read %s: %v", outB, err)
	}
	if !bytes.Equal(rawA, rawB) {
		t.Fatalf("SBOM outputs across two paths are not byte-identical:\nA:\n%s\nB:\n%s", rawA, rawB)
	}
	if !bytes.HasSuffix(rawA, []byte("\n")) {
		t.Error("written SBOM JSON must end with a trailing newline")
	}

	actualSum := sha256.Sum256(rawA)
	wantSBOMSHA := hex.EncodeToString(actualSum[:])
	if sumA != wantSBOMSHA {
		t.Errorf("returned SBOM SHA-256 = %q, want %q", sumA, wantSBOMSHA)
	}

	var doc spdxDocument
	if err := json.Unmarshal(rawA, &doc); err != nil {
		t.Fatalf("unmarshal SPDX JSON: %v", err)
	}
	if doc.SPDXVersion != spdxVersion23 {
		t.Errorf("spdxVersion = %q, want %q", doc.SPDXVersion, spdxVersion23)
	}
	if doc.DataLicense != spdxDataLicense {
		t.Errorf("dataLicense = %q, want %q", doc.DataLicense, spdxDataLicense)
	}
	if doc.SPDXID != spdxDocumentID {
		t.Errorf("SPDXID = %q, want %q", doc.SPDXID, spdxDocumentID)
	}
	wantCreated := createdAt.UTC().Format(time.RFC3339)
	if doc.CreationInfo.Created != wantCreated {
		t.Errorf("creationInfo.created = %q, want %q", doc.CreationInfo.Created, wantCreated)
	}
	wantNamespaceToken := createdAt.UTC().Format("20060102T150405Z")
	for _, token := range []string{releaseVersion, wantBinSHA, wantNamespaceToken} {
		if !strings.Contains(doc.DocumentNamespace, token) {
			t.Errorf("documentNamespace %q missing %q", doc.DocumentNamespace, token)
		}
	}

	binName := filepath.Base(exe)
	pkgsByName := make(map[string]spdxPackage, len(doc.Packages))
	pkgsByID := make(map[string]spdxPackage, len(doc.Packages))
	for _, pkg := range doc.Packages {
		pkgsByName[pkg.Name] = pkg
		pkgsByID[pkg.SPDXID] = pkg
	}
	binPkg, ok := pkgsByName[binName]
	if !ok {
		t.Fatalf("SBOM missing main binary package %q", binName)
	}
	if binPkg.VersionInfo != releaseVersion {
		t.Errorf("binary versionInfo = %q, want %q", binPkg.VersionInfo, releaseVersion)
	}
	if len(binPkg.Checksums) != 1 {
		t.Fatalf("binary checksums count = %d, want 1 (%+v)", len(binPkg.Checksums), binPkg.Checksums)
	}
	if binPkg.Checksums[0].Algorithm != spdxAlgorithmSHA256 {
		t.Errorf("binary checksum algorithm = %q, want %q", binPkg.Checksums[0].Algorithm, spdxAlgorithmSHA256)
	}
	if binPkg.Checksums[0].ChecksumValue != wantBinSHA {
		t.Errorf("binary checksum value = %q, want %q", binPkg.Checksums[0].ChecksumValue, wantBinSHA)
	}

	if len(info.Deps) == 0 {
		t.Fatal("test executable reported zero Go module dependencies")
	}
	var modNames []string
	for _, pkg := range doc.Packages {
		if strings.HasPrefix(pkg.SPDXID, "SPDXRef-GoMod-") {
			modNames = append(modNames, pkg.Name)
		}
	}
	if len(modNames) == 0 {
		t.Fatal("SBOM contains zero Go module packages")
	}
	if !slices.IsSorted(modNames) {
		t.Errorf("Go module packages are not sorted lexicographically")
	}
	for _, dep := range info.Deps {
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
		if eff.Sum != "" {
			if len(pkg.Checksums) == 0 {
				t.Errorf("module %s has Go sum %q but no SPDX checksum", eff.Path, eff.Sum)
			}
		}
	}

	hasDescribes := false
	containsMods := make(map[string]bool)
	for _, rel := range doc.Relationships {
		if rel.SPDXElementID == spdxDocumentID {
			if rel.RelationshipType == spdxRelDescribes && rel.RelatedSPDXElement == binPkg.SPDXID {
				hasDescribes = true
			}
		}
		if rel.SPDXElementID == binPkg.SPDXID {
			if rel.RelationshipType == spdxRelContains {
				if target, exists := pkgsByID[rel.RelatedSPDXElement]; exists {
					containsMods[target.Name] = true
				}
			}
		}
	}
	if !hasDescribes {
		t.Errorf("SBOM missing %s DESCRIBES %s relationship", spdxDocumentID, binPkg.SPDXID)
	}
	for _, modName := range modNames {
		if !containsMods[modName] {
			t.Errorf("SBOM missing binary CONTAINS relationship for module %q", modName)
		}
	}

	laterAt := createdAt.Add(2 * time.Minute)
	outC := filepath.Join(t.TempDir(), "later.spdx.json")
	if _, err := WriteBinarySBOM(exe, outC, releaseVersion, laterAt); err != nil {
		t.Fatalf("WriteBinarySBOM(later): %v", err)
	}
	rawC, err := os.ReadFile(outC)
	if err != nil {
		t.Fatalf("read %s: %v", outC, err)
	}
	var docC spdxDocument
	if err := json.Unmarshal(rawC, &docC); err != nil {
		t.Fatalf("unmarshal later SPDX JSON: %v", err)
	}
	if docC.CreationInfo.Created != laterAt.UTC().Format(time.RFC3339) {
		t.Errorf("later creationInfo.created = %q, want %q", docC.CreationInfo.Created, laterAt.UTC().Format(time.RFC3339))
	}
	if docC.DocumentNamespace == doc.DocumentNamespace {
		t.Errorf("documentNamespace did not change when createdAt changed: %q", docC.DocumentNamespace)
	}
}

func TestWriteBinarySBOMRefusals(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	nonGoPath := filepath.Join(dir, "not-a-go-binary")
	if err := os.WriteFile(nonGoPath, []byte("plain text"), 0o600); err != nil {
		t.Fatalf("write non-Go file: %v", err)
	}

	cases := []struct {
		name      string
		binPath   string
		outPath   string
		createdAt time.Time
	}{
		{name: "empty binary path", binPath: "", outPath: filepath.Join(dir, "a.spdx.json"), createdAt: now},
		{name: "empty out path", binPath: exe, outPath: "", createdAt: now},
		{name: "zero timestamp", binPath: exe, outPath: filepath.Join(dir, "b.spdx.json"), createdAt: time.Time{}},
		{name: "non-Go binary", binPath: nonGoPath, outPath: filepath.Join(dir, "c.spdx.json"), createdAt: now},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := WriteBinarySBOM(tc.binPath, tc.outPath, "26.12.06", tc.createdAt); err == nil {
				t.Fatal("WriteBinarySBOM succeeded, want *opererr.Error refusal")
			} else if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("error is %T, want *opererr.Error", err)
			}
		})
	}
}
