// Design: docs/architecture/appliance/build-artifacts.md -- SPDX 2.3 SBOM generation from Go build info and kernel provenance.
// Related: statement.go, cmd_build.go.

package appliance

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

const (
	spdxVersion23          = "SPDX-2.3"
	spdxDataLicense        = "CC0-1.0"
	spdxDocumentID         = "SPDXRef-DOCUMENT"
	spdxNoAssertion        = "NOASSERTION"
	spdxCreatorTool        = "Tool: ze-appliance-builder"
	spdxBinaryCreatorTool  = "Tool: ze-release-builder"
	spdxNamespaceURI       = "https://ze-software.net/spdx/appliance/"
	spdxBinaryNamespaceURI = "https://ze-software.net/spdx/binary/"
	spdxRelContains        = "CONTAINS"
	spdxRelDescribes       = "DESCRIBES"
	spdxAlgorithmSHA256    = "SHA256"

	squashfsMagic           = 0x73717368
	squashfsHeaderBytes     = 96
	squashfsMetaBlockMax    = 8192
	squashfsMetaUncompBit   = 0x8000
	squashfsBlockUncompBit  = 1 << 24
	squashfsCompZlib        = 1
	squashfsDirType         = 1
	squashfsFileType        = 2
	squashfsLDirType        = 8
	squashfsLRegType        = 9
	squashfsMaxWalkDepth    = 32
	squashfsMaxEntries      = 65536
	squashfsMaxNoticeBytes  = 64 * 1024
	squashfsMaxDataBlockLen = 1024 * 1024
)

// errSquashFSSkipFile marks a regular file inside a SquashFS image that is
// intentionally excluded from SBOM binary extraction (fragmented, empty,
// out-of-range block offset, or a non-Go ELF such as busybox).
var errSquashFSSkipFile = errors.New("squashfs file skipped for SBOM inspection")

// sbomBinary carries one Go binary discovered inside an appliance image or
// supplied directly by a caller, together with its parsed Go build info.
type sbomBinary struct {
	Name string
	Info *debug.BuildInfo
}

type spdxDocument struct {
	SPDXVersion       string             `json:"spdxVersion"`
	DataLicense       string             `json:"dataLicense"`
	SPDXID            string             `json:"SPDXID"`
	Name              string             `json:"name"`
	DocumentNamespace string             `json:"documentNamespace"`
	CreationInfo      spdxCreationInfo   `json:"creationInfo"`
	Packages          []spdxPackage      `json:"packages"`
	Relationships     []spdxRelationship `json:"relationships"`
}

type spdxCreationInfo struct {
	Created  string   `json:"created"`
	Creators []string `json:"creators"`
}

type spdxPackage struct {
	SPDXID           string         `json:"SPDXID"`
	Name             string         `json:"name"`
	VersionInfo      string         `json:"versionInfo,omitempty"`
	DownloadLocation string         `json:"downloadLocation"`
	FilesAnalyzed    bool           `json:"filesAnalyzed"`
	Checksums        []spdxChecksum `json:"checksums,omitempty"`
	ExternalRefs     []spdxExtRef   `json:"externalRefs,omitempty"`
	Comment          string         `json:"comment,omitempty"`
}

type spdxChecksum struct {
	Algorithm     string `json:"algorithm"`
	ChecksumValue string `json:"checksumValue"`
}

type spdxExtRef struct {
	ReferenceCategory string `json:"referenceCategory"`
	ReferenceType     string `json:"referenceType"`
	ReferenceLocator  string `json:"referenceLocator"`
}

type spdxRelationship struct {
	SPDXElementID      string `json:"spdxElementId"`
	RelationshipType   string `json:"relationshipType"`
	RelatedSPDXElement string `json:"relatedSpdxElement"`
}

// readBuildInfoFiles reads Go build info from each named binary path.
func readBuildInfoFiles(paths []string) ([]sbomBinary, error) {
	binaries := make([]sbomBinary, 0, len(paths))
	for _, p := range paths {
		info, err := buildinfo.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read Go build info from %s: %w", p, err)
		}
		binaries = append(binaries, sbomBinary{
			Name: filepath.Base(p),
			Info: info,
		})
	}
	return binaries, nil
}

type goModKey struct {
	path    string
	version string
}

// WriteBinarySBOM generates a deterministic SPDX 2.3 JSON SBOM for the Go
// binary at binaryPath using createdAt (never wall-clock time), atomically
// writes it to outPath (mode 0644), and returns the written file's lowercase
// hex SHA-256 digest.
func WriteBinarySBOM(binaryPath, outPath, version string, createdAt time.Time) (string, error) {
	if strings.TrimSpace(binaryPath) == "" {
		return "", opererr.New(
			"cannot write binary SBOM: binary path is empty",
			"Generating a binary SPDX SBOM requires a compiled Go executable path.",
			"pass a built ze binary path to WriteBinarySBOM",
		)
	}
	if strings.TrimSpace(outPath) == "" {
		return "", opererr.New(
			"cannot write binary SBOM: output path is empty",
			"Generating a binary SPDX SBOM requires a destination .spdx.json path.",
			"pass an output .spdx.json path to WriteBinarySBOM",
		)
	}
	if createdAt.IsZero() {
		return "", opererr.New(
			"cannot write binary SBOM: creation timestamp is zero",
			"Deterministic release SBOMs require an explicit UTC timestamp rather than wall-clock time.",
			"pass the tagged commit timestamp to WriteBinarySBOM",
		)
	}

	info, err := buildinfo.ReadFile(binaryPath)
	if err != nil {
		return "", opererr.Wrap(
			err,
			"cannot read Go build info from "+binaryPath,
			"Generating a pure-Go binary SPDX SBOM requires embedded Go build info.",
			"verify "+binaryPath+" is a compiled Go executable",
		)
	}
	binSHA256, err := fileSHA256Hex(binaryPath)
	if err != nil {
		return "", opererr.Wrap(
			err,
			"cannot hash binary "+binaryPath+" for SBOM",
			"Every binary SPDX SBOM records the SHA-256 checksum of its executable.",
			"verify "+binaryPath+" is readable",
		)
	}

	binName := filepath.Base(binaryPath)
	binVer := strings.TrimSpace(version)
	if binVer == "" {
		binVer = info.Main.Version
	}
	if binVer == "" {
		binVer = "devel"
	}

	createdUTC := createdAt.UTC()
	createdRFC3339 := createdUTC.Format(time.RFC3339)
	createdCompact := createdUTC.Format("20060102T150405Z")

	var idBuf textbuf.Buffer
	idBuf.Reset()
	binPkgID := idBuf.Str("SPDXRef-Binary-").Str(sanitizeSPDXID(binName)).String()

	var nsBuf textbuf.Buffer
	nsBuf.Reset()
	namespace := nsBuf.Str(spdxBinaryNamespaceURI).
		Str(sanitizeSPDXID(binName)).Byte('-').
		Str(sanitizeSPDXID(binVer)).Byte('-').
		Str(binSHA256).Byte('-').
		Str(createdCompact).String()

	packages := []spdxPackage{
		{
			SPDXID:           binPkgID,
			Name:             binName,
			VersionInfo:      binVer,
			DownloadLocation: spdxNoAssertion,
			FilesAnalyzed:    false,
			Checksums: []spdxChecksum{
				{Algorithm: spdxAlgorithmSHA256, ChecksumValue: binSHA256},
			},
			Comment: "Go binary (" + info.GoVersion + ", main=" + info.Main.Path + ")",
		},
	}
	relationships := []spdxRelationship{
		{
			SPDXElementID:      spdxDocumentID,
			RelationshipType:   spdxRelDescribes,
			RelatedSPDXElement: binPkgID,
		},
	}

	seenMods := make(map[goModKey]*debug.Module)
	collectGoBuildInfoModules(info, seenMods)
	packages, relationships = appendGoModuleSPDXPackages(binPkgID, seenMods, packages, relationships)

	doc := spdxDocument{
		SPDXVersion:       spdxVersion23,
		DataLicense:       spdxDataLicense,
		SPDXID:            spdxDocumentID,
		Name:              binName,
		DocumentNamespace: namespace,
		CreationInfo: spdxCreationInfo{
			Created:  createdRFC3339,
			Creators: []string{spdxBinaryCreatorTool},
		},
		Packages:      packages,
		Relationships: relationships,
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil { //nolint:gosec // release output directory must be traversable
		return "", opererr.Wrap(
			err,
			"cannot create SBOM output directory "+filepath.Dir(outPath),
			"Writing a binary SPDX SBOM requires a writable destination directory.",
			"check directory permissions on "+filepath.Dir(outPath),
		)
	}
	return marshalAndWriteSPDXDocument(outPath, &doc)
}

// writeImageSBOM emits an SPDX 2.3 JSON document listing every Go module of
// every Go binary in binaries (with version and checksum) plus the runtime
// Linux kernel version, publishes it atomically to sbomPath, and returns its
// SBOMDigest for inclusion in ImageStatement.
func writeImageSBOM(sbomPath, imageName, arch string, binaries []sbomBinary, kernelVersion string) (updatesig.SBOMDigest, error) {
	now := imageSignNowFn().UTC().Format(time.RFC3339)
	imagePkgID := "SPDXRef-Image-" + sanitizeSPDXID(imageName)

	packages := []spdxPackage{
		{
			SPDXID:           imagePkgID,
			Name:             imageName,
			DownloadLocation: spdxNoAssertion,
			FilesAnalyzed:    false,
			Comment:          "Ze appliance disk image (" + arch + ")",
		},
	}
	relationships := []spdxRelationship{
		{
			SPDXElementID:      spdxDocumentID,
			RelationshipType:   spdxRelDescribes,
			RelatedSPDXElement: imagePkgID,
		},
	}

	kVer := strings.TrimSpace(kernelVersion)
	if kVer == "" {
		kVer = defaultKernelVersion
	}
	const kernelPkgID = "SPDXRef-Linux-Kernel"
	packages = append(packages, spdxPackage{
		SPDXID:           kernelPkgID,
		Name:             "linux-kernel",
		VersionInfo:      kVer,
		DownloadLocation: spdxNoAssertion,
		FilesAnalyzed:    false,
		Comment:          "Ze runtime Linux kernel (" + arch + ")",
	})
	relationships = append(relationships, spdxRelationship{
		SPDXElementID:      imagePkgID,
		RelationshipType:   spdxRelContains,
		RelatedSPDXElement: kernelPkgID,
	})

	seenMods := make(map[goModKey]*debug.Module)
	sortedBinaries := make([]sbomBinary, 0, len(binaries))
	sortedBinaries = append(sortedBinaries, binaries...)
	slices.SortFunc(sortedBinaries, func(a, b sbomBinary) int {
		return strings.Compare(a.Name, b.Name)
	})

	for idx, bin := range sortedBinaries {
		if bin.Info == nil {
			continue
		}
		var idBuf textbuf.Buffer
		idBuf.Reset()
		binID := idBuf.Str("SPDXRef-Binary-").Int(int64(idx + 1)).Byte('-').Str(sanitizeSPDXID(bin.Name)).String()
		binVer := bin.Info.Main.Version
		if binVer == "" {
			binVer = "devel"
		}
		packages = append(packages, spdxPackage{
			SPDXID:           binID,
			Name:             bin.Name,
			VersionInfo:      binVer,
			DownloadLocation: spdxNoAssertion,
			FilesAnalyzed:    false,
			Comment:          "Go binary (" + bin.Info.GoVersion + ", main=" + bin.Info.Main.Path + ")",
		})
		relationships = append(relationships, spdxRelationship{
			SPDXElementID:      imagePkgID,
			RelationshipType:   spdxRelContains,
			RelatedSPDXElement: binID,
		})

		collectGoBuildInfoModules(bin.Info, seenMods)
	}

	packages, relationships = appendGoModuleSPDXPackages(imagePkgID, seenMods, packages, relationships)

	doc := spdxDocument{
		SPDXVersion:       spdxVersion23,
		DataLicense:       spdxDataLicense,
		SPDXID:            spdxDocumentID,
		Name:              imageName,
		DocumentNamespace: spdxNamespaceURI + sanitizeSPDXID(imageName) + "-" + sanitizeSPDXID(now),
		CreationInfo: spdxCreationInfo{
			Created:  now,
			Creators: []string{spdxCreatorTool},
		},
		Packages:      packages,
		Relationships: relationships,
	}

	sumHex, err := marshalAndWriteSPDXDocument(sbomPath, &doc)
	if err != nil {
		return updatesig.SBOMDigest{}, err
	}
	return updatesig.SBOMDigest{
		SHA256: sumHex,
		Name:   filepath.Base(sbomPath),
	}, nil
}

func collectGoBuildInfoModules(info *debug.BuildInfo, seenMods map[goModKey]*debug.Module) {
	if info.Main.Path != "" {
		mainMod := info.Main
		k := goModKey{path: mainMod.Path, version: mainMod.Version}
		if _, ok := seenMods[k]; !ok {
			cp := mainMod
			seenMods[k] = &cp
		}
	}
	for _, dep := range info.Deps {
		effective := dep
		if dep.Replace != nil {
			effective = dep.Replace
		}
		k := goModKey{path: effective.Path, version: effective.Version}
		if _, ok := seenMods[k]; !ok {
			cp := *effective
			seenMods[k] = &cp
		}
	}
}

func appendGoModuleSPDXPackages(
	parentPkgID string,
	seenMods map[goModKey]*debug.Module,
	packages []spdxPackage,
	relationships []spdxRelationship,
) ([]spdxPackage, []spdxRelationship) {
	modKeys := make([]goModKey, 0, len(seenMods))
	for k := range seenMods {
		modKeys = append(modKeys, k)
	}
	slices.SortFunc(modKeys, func(a, b goModKey) int {
		if c := strings.Compare(a.path, b.path); c != 0 {
			return c
		}
		return strings.Compare(a.version, b.version)
	})

	for idx, k := range modKeys {
		mod := seenMods[k]
		var idBuf textbuf.Buffer
		idBuf.Reset()
		pkgID := idBuf.Str("SPDXRef-GoMod-").Int(int64(idx + 1)).Byte('-').Str(sanitizeSPDXID(mod.Path)).String()
		pkg := spdxPackage{
			SPDXID:           pkgID,
			Name:             mod.Path,
			VersionInfo:      mod.Version,
			DownloadLocation: spdxNoAssertion,
			FilesAnalyzed:    false,
			ExternalRefs: []spdxExtRef{
				{
					ReferenceCategory: "PACKAGE-MANAGER",
					ReferenceType:     "purl",
					ReferenceLocator:  "pkg:golang/" + mod.Path + "@" + mod.Version,
				},
			},
		}
		if mod.Sum != "" {
			pkg.Comment = "go-sum: " + mod.Sum
			if hexDigest, ok := decodeGoModuleSumHex(mod.Sum); ok {
				pkg.Checksums = []spdxChecksum{
					{Algorithm: spdxAlgorithmSHA256, ChecksumValue: hexDigest},
				}
			}
		}
		packages = append(packages, pkg)
		relationships = append(relationships, spdxRelationship{
			SPDXElementID:      parentPkgID,
			RelationshipType:   spdxRelContains,
			RelatedSPDXElement: pkgID,
		})
	}
	return packages, relationships
}

func marshalAndWriteSPDXDocument(sbomPath string, doc *spdxDocument) (string, error) {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal SPDX SBOM: %w", err)
	}
	data = append(data, '\n')

	if err := writeFileAtomic(sbomPath, data, 0o644); err != nil {
		return "", err
	}

	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func fileSHA256Hex(filePath string) (string, error) {
	f, err := os.Open(filePath) //nolint:gosec // caller supplies binary or SBOM path
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only input

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// decodeGoModuleSumHex converts a Go module checksum ("h1:<base64>") into a
// 64-character lowercase SHA-256 hex digest suitable for SPDX checksums.
func decodeGoModuleSumHex(sum string) (string, bool) {
	b64, ok := strings.CutPrefix(sum, "h1:")
	if !ok {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", false
	}
	if len(raw) != sha256.Size {
		return "", false
	}
	return hex.EncodeToString(raw), true
}

func sanitizeSPDXID(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		ch := s[i]
		isValid := (ch >= 'A' && ch <= 'Z') ||
			(ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '.' || ch == '-'
		if isValid {
			b.WriteByte(ch)
		} else {
			b.WriteByte('-')
		}
	}
	out := b.String()
	if out == "" {
		return "unknown"
	}
	return out
}

// inspectImageForSBOM opens imgPath, locates its SquashFS root partition via
// readPushImage, and extracts Go build info for every Go binary in the root
// filesystem together with the ze binary version and Linux kernel version.
func inspectImageForSBOM(imgPath string) (binaries []sbomBinary, zeVersion, kernelVersion string, err error) {
	f, err := os.Open(imgPath) //nolint:gosec // appliance image path
	if err != nil {
		return nil, "", "", fmt.Errorf("open image %s: %w", imgPath, err)
	}
	defer f.Close() //nolint:errcheck // read-only

	parts, err := readPushImage(f)
	if err != nil {
		return nil, "", "", err
	}
	return inspectSquashFSRoot(parts.root)
}

// hashExistingSBOM computes the SBOMDigest of an already-written .spdx.json
// file beside an image.
func hashExistingSBOM(sbomPath string) (updatesig.SBOMDigest, error) {
	sumHex, err := fileSHA256Hex(sbomPath)
	if err != nil {
		return updatesig.SBOMDigest{}, err
	}
	return updatesig.SBOMDigest{
		SHA256: sumHex,
		Name:   filepath.Base(sbomPath),
	}, nil
}

type squashfsSuperblock struct {
	blockSize      uint32
	compression    uint16
	rootInode      uint64
	bytesUsed      int64
	inodeTable     int64
	directoryTable int64
}

type squashfsReader struct {
	r       *io.SectionReader
	sb      squashfsSuperblock
	entries int
}

// inspectSquashFSRoot walks a gokrazy SquashFS v4 root partition and extracts
// Go build info from every ELF Go binary, plus the ze version and Linux kernel
// version when present. Minimal synthetic fixtures whose inode/directory tables
// are unset return empty results without error.
func inspectSquashFSRoot(root *io.SectionReader) (binaries []sbomBinary, zeVersion, kernelVersion string, err error) {
	if root.Size() < squashfsHeaderBytes {
		return nil, "", "", nil
	}
	var hdr [squashfsHeaderBytes]byte
	if _, err := root.ReadAt(hdr[:], 0); err != nil {
		return nil, "", "", fmt.Errorf("read squashfs superblock: %w", err)
	}
	if binary.LittleEndian.Uint32(hdr[0:4]) != squashfsMagic {
		return nil, "", "", errors.New("root partition is not SquashFS")
	}
	sb := squashfsSuperblock{
		blockSize:      binary.LittleEndian.Uint32(hdr[12:16]),
		compression:    binary.LittleEndian.Uint16(hdr[20:22]),
		rootInode:      binary.LittleEndian.Uint64(hdr[32:40]),
		bytesUsed:      int64(binary.LittleEndian.Uint64(hdr[40:48])), //nolint:gosec // checked below
		inodeTable:     int64(binary.LittleEndian.Uint64(hdr[64:72])), //nolint:gosec // checked below
		directoryTable: int64(binary.LittleEndian.Uint64(hdr[72:80])), //nolint:gosec // checked below
	}

	// Synthetic push fixtures only populate the 96-byte superblock header and
	// leave inode/directory tables at zero.
	if sb.inodeTable < squashfsHeaderBytes {
		return nil, "", "", nil
	}
	if sb.directoryTable < sb.inodeTable {
		return nil, "", "", nil
	}
	if sb.directoryTable >= root.Size() {
		return nil, "", "", nil
	}
	if sb.blockSize == 0 {
		return nil, "", "", errors.New("squashfs block size is zero")
	}
	if sb.blockSize > squashfsMaxDataBlockLen {
		return nil, "", "", fmt.Errorf("squashfs block size %d exceeds maximum", sb.blockSize)
	}

	sr := &squashfsReader{r: root, sb: sb}
	rootBlock := uint32(sb.rootInode >> 16)
	rootOff := uint16(sb.rootInode & 0xFFFF)

	if err := sr.walkDir("", rootBlock, rootOff, 0, &binaries, &zeVersion, &kernelVersion); err != nil {
		return nil, "", "", err
	}
	return binaries, zeVersion, kernelVersion, nil
}

func (sr *squashfsReader) walkDir(
	dirPath string,
	inodeBlock uint32,
	inodeOff uint16,
	depth int,
	binaries *[]sbomBinary,
	zeVersion *string,
	kernelVersion *string,
) error {
	if depth > squashfsMaxWalkDepth {
		return errors.New("squashfs directory nesting exceeds maximum depth")
	}
	if dirPath == "/lib/modules" {
		return nil
	}

	mr, err := sr.newMetaReader(sr.sb.inodeTable+int64(inodeBlock), int(inodeOff))
	if err != nil {
		return err
	}
	var hdr [16]byte
	if err := mr.readFull(hdr[:]); err != nil {
		return err
	}
	inodeType := binary.LittleEndian.Uint16(hdr[0:2])

	var dirStartBlock uint32
	var dirSize uint32
	var dirOffset uint16
	switch inodeType {
	case squashfsDirType:
		var d [16]byte
		if err := mr.readFull(d[:]); err != nil {
			return err
		}
		dirStartBlock = binary.LittleEndian.Uint32(d[0:4])
		dirSize = uint32(binary.LittleEndian.Uint16(d[8:10]))
		dirOffset = binary.LittleEndian.Uint16(d[10:12])
	case squashfsLDirType:
		var d [24]byte
		if err := mr.readFull(d[:]); err != nil {
			return err
		}
		dirSize = binary.LittleEndian.Uint32(d[4:8])
		dirStartBlock = binary.LittleEndian.Uint32(d[8:12])
		dirOffset = binary.LittleEndian.Uint16(d[18:20])
	default:
		return fmt.Errorf("expected directory inode at %q, got type %d", dirPath, inodeType)
	}

	if dirSize <= 3 {
		return nil
	}
	rem := int(dirSize - 3)
	dmr, err := sr.newMetaReader(sr.sb.directoryTable+int64(dirStartBlock), int(dirOffset))
	if err != nil {
		return err
	}

	for rem > 0 {
		if rem < 12 {
			return errors.New("truncated squashfs directory header")
		}
		var dh [12]byte
		if err := dmr.readFull(dh[:]); err != nil {
			return err
		}
		rem -= 12

		count := int(binary.LittleEndian.Uint32(dh[0:4])) + 1
		startBlock := binary.LittleEndian.Uint32(dh[4:8])
		for range count {
			sr.entries++
			if sr.entries > squashfsMaxEntries {
				return errors.New("squashfs entry count exceeds maximum")
			}
			if rem < 8 {
				return errors.New("truncated squashfs directory entry")
			}
			var de [8]byte
			if err := dmr.readFull(de[:]); err != nil {
				return err
			}
			rem -= 8
			entryOff := binary.LittleEndian.Uint16(de[0:2])
			entryType := binary.LittleEndian.Uint16(de[4:6])
			nameLen := int(binary.LittleEndian.Uint16(de[6:8])) + 1
			if nameLen > rem {
				return errors.New("truncated squashfs entry name")
			}
			nameBytes := make([]byte, nameLen)
			if err := dmr.readFull(nameBytes); err != nil {
				return err
			}
			rem -= nameLen

			childPath := path.Join("/", dirPath, string(nameBytes))
			switch entryType {
			case squashfsDirType, squashfsLDirType:
				if err := sr.walkDir(childPath, startBlock, entryOff, depth+1, binaries, zeVersion, kernelVersion); err != nil {
					return err
				}
			case squashfsFileType, squashfsLRegType:
				if err := sr.inspectFile(childPath, startBlock, entryOff, binaries, zeVersion, kernelVersion); err != nil {
					if errors.Is(err, errSquashFSSkipFile) {
						continue
					}
					return err
				}
			}
		}
	}
	return nil
}

func (sr *squashfsReader) inspectFile(
	filePath string,
	inodeBlock uint32,
	inodeOff uint16,
	binaries *[]sbomBinary,
	zeVersion *string,
	kernelVersion *string,
) error {
	fr, err := sr.openFile(inodeBlock, inodeOff)
	if err != nil {
		return err
	}

	if filePath == "/etc/linux-gpl-notice" {
		if fr.size <= squashfsMaxNoticeBytes {
			buf := make([]byte, fr.size)
			if _, readErr := fr.ReadAt(buf, 0); readErr == nil {
				if kv := parseKernelVersionFromNotice(string(buf)); kv != "" {
					*kernelVersion = kv
				}
			}
		}
		return nil
	}

	if fr.size < 64 {
		return nil
	}
	var magic [4]byte
	if _, err := fr.ReadAt(magic[:], 0); err != nil {
		return fmt.Errorf("read %s header: %w", filePath, err)
	}
	if !bytes.Equal(magic[:], []byte{0x7f, 'E', 'L', 'F'}) {
		return nil
	}

	info, err := buildinfo.Read(fr)
	if err != nil {
		return fmt.Errorf("%w: %w", errSquashFSSkipFile, err)
	}

	*binaries = append(*binaries, sbomBinary{
		Name: filePath,
		Info: info,
	})
	if *zeVersion == "" && isZeBinary(filePath, info) {
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			*zeVersion = info.Main.Version
		}
	}
	return nil
}

func isZeBinary(filePath string, info *debug.BuildInfo) bool {
	if path.Base(filePath) == "ze" {
		return true
	}
	return info.Main.Path == "github.com/ze-software/ze"
}

func parseKernelVersionFromNotice(notice string) string {
	for line := range strings.SplitSeq(notice, "\n") {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, "Linux "); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return fields[0]
			}
		}
	}
	return ""
}

func (sr *squashfsReader) openFile(inodeBlock uint32, inodeOff uint16) (*squashfsFileReader, error) {
	mr, err := sr.newMetaReader(sr.sb.inodeTable+int64(inodeBlock), int(inodeOff))
	if err != nil {
		return nil, err
	}
	var hdr [16]byte
	if err := mr.readFull(hdr[:]); err != nil {
		return nil, err
	}
	inodeType := binary.LittleEndian.Uint16(hdr[0:2])

	var startBlock int64
	var fileSize int64
	var frag uint32
	switch inodeType {
	case squashfsFileType:
		var f [16]byte
		if err := mr.readFull(f[:]); err != nil {
			return nil, err
		}
		startBlock = int64(binary.LittleEndian.Uint32(f[0:4]))
		frag = binary.LittleEndian.Uint32(f[4:8])
		fileSize = int64(binary.LittleEndian.Uint32(f[12:16]))
	case squashfsLRegType:
		var f [40]byte
		if err := mr.readFull(f[:]); err != nil {
			return nil, err
		}
		startBlock = int64(binary.LittleEndian.Uint64(f[0:8])) //nolint:gosec // bounded by image size
		fileSize = int64(binary.LittleEndian.Uint64(f[8:16]))  //nolint:gosec // bounded by image size
		frag = binary.LittleEndian.Uint32(f[28:32])
	default:
		return nil, fmt.Errorf("unexpected squashfs inode type %d for regular file", inodeType)
	}

	// Gokrazy's squashfs writer sets noFrag (0xFFFFFFFF); skip fragmented files
	// from non-gokrazy images rather than failing.
	if frag != 0xFFFFFFFF {
		return nil, errSquashFSSkipFile
	}
	if fileSize <= 0 {
		return nil, errSquashFSSkipFile
	}
	if startBlock < squashfsHeaderBytes {
		return nil, errSquashFSSkipFile
	}
	if startBlock >= sr.r.Size() {
		return nil, errSquashFSSkipFile
	}

	bs := int64(sr.sb.blockSize)
	numBlocks := int((fileSize + bs - 1) / bs)
	blockSizes := make([]uint32, numBlocks)
	blockOffsets := make([]int64, numBlocks)
	raw := make([]byte, numBlocks*4)
	if err := mr.readFull(raw); err != nil {
		return nil, err
	}
	curOff := startBlock
	for i := range numBlocks {
		sz := binary.LittleEndian.Uint32(raw[i*4 : (i+1)*4])
		blockSizes[i] = sz
		blockOffsets[i] = curOff
		curOff += int64(sz & 0x00FFFFFF)
	}

	return &squashfsFileReader{
		sr:           sr,
		size:         fileSize,
		blockSize:    bs,
		blockSizes:   blockSizes,
		blockOffsets: blockOffsets,
		cachedIdx:    -1,
	}, nil
}

type squashfsFileReader struct {
	sr           *squashfsReader
	size         int64
	blockSize    int64
	blockSizes   []uint32
	blockOffsets []int64
	cachedIdx    int
	cachedData   []byte
}

func (f *squashfsFileReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative read offset")
	}
	if off >= f.size {
		return 0, io.EOF
	}
	total := 0
	for total < len(p) && off < f.size {
		idx := int(off / f.blockSize)
		blk, err := f.loadBlock(idx)
		if err != nil {
			return total, err
		}
		inOff := int(off % f.blockSize)
		if inOff >= len(blk) {
			return total, io.EOF
		}
		n := copy(p[total:], blk[inOff:])
		total += n
		off += int64(n)
	}
	if total < len(p) {
		return total, io.EOF
	}
	return total, nil
}

func (f *squashfsFileReader) loadBlock(idx int) ([]byte, error) {
	if idx == f.cachedIdx {
		return f.cachedData, nil
	}
	if idx < 0 {
		return nil, io.EOF
	}
	if idx >= len(f.blockSizes) {
		return nil, io.EOF
	}
	expectedLen := f.blockSize
	rem := f.size - int64(idx)*f.blockSize
	if rem < expectedLen {
		expectedLen = rem
	}

	desc := f.blockSizes[idx]
	rawLen := int(desc & 0x00FFFFFF)
	if rawLen == 0 {
		f.cachedIdx = idx
		f.cachedData = make([]byte, expectedLen)
		return f.cachedData, nil
	}

	raw := make([]byte, rawLen)
	if _, err := f.sr.r.ReadAt(raw, f.blockOffsets[idx]); err != nil {
		return nil, err
	}
	if desc&squashfsBlockUncompBit != 0 {
		f.cachedIdx = idx
		f.cachedData = raw
		return f.cachedData, nil
	}
	if f.sr.sb.compression != squashfsCompZlib {
		return nil, fmt.Errorf("unsupported squashfs compression %d", f.sr.sb.compression)
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	out, readErr := io.ReadAll(io.LimitReader(zr, f.blockSize+1))
	closeErr := zr.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	f.cachedIdx = idx
	f.cachedData = out
	return f.cachedData, nil
}

type squashfsMetaReader struct {
	sr      *squashfsReader
	diskOff int64
	chunk   []byte
	pos     int
}

func (sr *squashfsReader) newMetaReader(diskOff int64, offsetInChunk int) (*squashfsMetaReader, error) {
	mr := &squashfsMetaReader{sr: sr, diskOff: diskOff}
	if err := mr.nextChunk(); err != nil {
		return nil, err
	}
	if offsetInChunk < 0 {
		return nil, errors.New("squashfs metadata offset out of bounds")
	}
	if offsetInChunk > len(mr.chunk) {
		return nil, errors.New("squashfs metadata offset out of bounds")
	}
	mr.pos = offsetInChunk
	return mr, nil
}

func (mr *squashfsMetaReader) nextChunk() error {
	var hdr [2]byte
	if _, err := mr.sr.r.ReadAt(hdr[:], mr.diskOff); err != nil {
		return err
	}
	rawHdr := binary.LittleEndian.Uint16(hdr[:])
	diskLen := int(rawHdr & 0x7FFF)
	if diskLen == 0 {
		return fmt.Errorf("invalid squashfs metadata block length %d", diskLen)
	}
	if diskLen > squashfsMetaBlockMax {
		return fmt.Errorf("invalid squashfs metadata block length %d", diskLen)
	}
	raw := make([]byte, diskLen)
	if _, err := mr.sr.r.ReadAt(raw, mr.diskOff+2); err != nil {
		return err
	}
	mr.diskOff += int64(2 + diskLen)
	mr.pos = 0
	if rawHdr&squashfsMetaUncompBit != 0 {
		mr.chunk = raw
		return nil
	}
	if mr.sr.sb.compression != squashfsCompZlib {
		return fmt.Errorf("unsupported squashfs metadata compression %d", mr.sr.sb.compression)
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	out, readErr := io.ReadAll(io.LimitReader(zr, squashfsMetaBlockMax+1))
	closeErr := zr.Close()
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	mr.chunk = out
	return nil
}

func (mr *squashfsMetaReader) readFull(dst []byte) error {
	filled := 0
	for filled < len(dst) {
		if mr.pos >= len(mr.chunk) {
			if err := mr.nextChunk(); err != nil {
				return err
			}
		}
		n := copy(dst[filled:], mr.chunk[mr.pos:])
		mr.pos += n
		filled += n
	}
	return nil
}
