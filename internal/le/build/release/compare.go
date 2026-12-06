// Design: docs/architecture/appliance/release-build.md -- RPM signature-header skipping and local-vs-CI hash list comparison.
// Related: build.go -- Rebuild writes hashes.json; github.go -- Publish gates release publication on CompareHashLists (AC-12, AC-27, AC-29, R-9).
package buildrelease

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	rpmLeadSize          = 96
	rpmHeaderIntroSize   = 16
	rpmHeaderIndexSize   = 16
	rpmSignaturePadAlign = 8

	maxRPMHeaderEntries  = 1_000_000
	maxRPMHeaderDataSize = 64 * 1024 * 1024

	rpmFileSuffix = ".rpm"
)

var (
	rpmLeadMagic   = [...]byte{0xed, 0xab, 0xee, 0xdb}
	rpmHeaderMagic = [...]byte{0x8e, 0xad, 0xe8, 0x01, 0x00, 0x00, 0x00, 0x00}
)

// HashRPMWithoutSignatureHeader computes the lowercase hex SHA-256 digest of
// an RPM stream over `lead || main_header || payload`, skipping ONLY the
// 8-byte-padded signature header immediately following the 96-byte lead
// (AC-12, AC-27). Signed and unsigned builds of the same RPM produce identical
// digests because OpenPGP RPM signatures live exclusively in the signature
// header.
func HashRPMWithoutSignatureHeader(r io.Reader) (string, error) {
	if r == nil {
		return "", errors.New("RPM reader is nil")
	}

	var lead [rpmLeadSize]byte
	if _, err := io.ReadFull(r, lead[:]); err != nil {
		return "", errors.New("truncated RPM lead: " + err.Error())
	}
	if !bytes.Equal(lead[:len(rpmLeadMagic)], rpmLeadMagic[:]) {
		return "", errors.New("invalid RPM lead magic")
	}

	var sigIntro [rpmHeaderIntroSize]byte
	if _, err := io.ReadFull(r, sigIntro[:]); err != nil {
		return "", errors.New("truncated RPM signature header intro: " + err.Error())
	}
	if !bytes.Equal(sigIntro[:len(rpmHeaderMagic)], rpmHeaderMagic[:]) {
		return "", errors.New("invalid RPM signature header magic")
	}

	nindex := binary.BigEndian.Uint32(sigIntro[8:12])
	hsize := binary.BigEndian.Uint32(sigIntro[12:16])
	if nindex > maxRPMHeaderEntries {
		return "", errors.New("RPM signature header index count exceeds limit")
	}
	if hsize > maxRPMHeaderDataSize {
		return "", errors.New("RPM signature header data size exceeds limit")
	}

	sigDataLen := uint64(nindex)*rpmHeaderIndexSize + uint64(hsize)
	pad := (rpmSignaturePadAlign - (sigDataLen % rpmSignaturePadAlign)) % rpmSignaturePadAlign
	skipLen := sigDataLen + pad
	if _, err := io.CopyN(io.Discard, r, int64(skipLen)); err != nil { //nolint:gosec // bounded by maxRPMHeaderEntries and maxRPMHeaderDataSize
		return "", errors.New("truncated RPM signature header body: " + err.Error())
	}

	var mainMagic [len(rpmHeaderMagic)]byte
	if _, err := io.ReadFull(r, mainMagic[:]); err != nil {
		return "", errors.New("truncated RPM main header magic: " + err.Error())
	}
	if !bytes.Equal(mainMagic[:], rpmHeaderMagic[:]) {
		return "", errors.New("invalid RPM main header magic after signature header")
	}

	h := sha256.New()
	_, _ = h.Write(lead[:])
	_, _ = h.Write(mainMagic[:])
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// HashRPMFileWithoutSignatureHeader opens path and returns its signature-free
// RPM SHA-256 digest via HashRPMWithoutSignatureHeader.
func HashRPMFileWithoutSignatureHeader(path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // caller supplies built RPM artifact path
	if err != nil {
		return "", err
	}
	defer file.Close() //nolint:errcheck // read-only RPM input
	return HashRPMWithoutSignatureHeader(file)
}

// ReadHashList reads and decodes a JSON HashList file written by `rebuild`.
func ReadHashList(path string) (HashList, error) {
	data, err := os.ReadFile(path) //nolint:gosec // caller supplies hashes.json path
	if err != nil {
		return HashList{}, opererr.Wrap(
			err,
			"cannot read hash list "+path,
			"Publishing requires reading the CI rebuild hash list.",
			"verify "+path+" exists and is readable",
		)
	}
	var list HashList
	if err := json.Unmarshal(data, &list); err != nil {
		return HashList{}, opererr.Wrap(
			err,
			"cannot parse hash list "+path,
			"The CI rebuild hash list must be valid JSON emitted by le build release rebuild.",
			"inspect "+path,
		)
	}
	return list, nil
}

// isSignatureOrMetaFile reports files in dist/<T>/ that are maintainer-only
// signing outputs or manifests rather than unsigned reproducible build
// artifacts compared against CI's hashes.json.
func isSignatureOrMetaFile(name string) bool {
	switch name {
	case ChecksumsFile,
		ChecksumsSigFile,
		ReleaseManifestFile,
		ReleaseManifestSigFile,
		SHA256SUMSFile,
		SHA256SUMSSigFile,
		HashListFile:
		return true
	}
	if strings.HasSuffix(name, updateStatementSuffix) {
		return true
	}
	if strings.HasSuffix(name, updateStatementSigSuffix) {
		return true
	}
	return false
}

// hashArtifactForComparison hashes one built artifact for local-vs-CI
// comparison, skipping the OpenPGP signature header for .rpm files.
func hashArtifactForComparison(path string) (string, error) {
	if strings.HasSuffix(path, rpmFileSuffix) {
		return HashRPMFileWithoutSignatureHeader(path)
	}
	return FileSHA256(path)
}

// LocalHashList builds the comparable HashList from built artifacts in dir,
// hashing .rpm files past their signature header and skipping maintainer-only
// signature/manifest files so the artifact set matches CI's `rebuild` output.
func LocalHashList(dir, tag, commitFull, goVersion string) (HashList, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return HashList{}, opererr.Wrap(
			err,
			"cannot read local release artifact directory "+dir,
			"Publishing compares local built artifacts against the CI rebuild hash list.",
			"le build release build tag "+tag,
		)
	}
	hashes := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if isSignatureOrMetaFile(name) {
			continue
		}
		sum, hashErr := hashArtifactForComparison(filepath.Join(dir, name))
		if hashErr != nil {
			return HashList{}, opererr.Wrap(
				hashErr,
				"cannot hash local release artifact "+name,
				"Every local release artifact must be hashed for comparison with CI.",
				"verify "+filepath.Join(dir, name)+" is a valid built artifact",
			)
		}
		hashes[name] = sum
	}
	return HashList{
		Tag:       tag,
		Commit:    commitFull,
		GoVersion: goVersion,
		Hashes:    hashes,
	}, nil
}

// CompareHashLists compares the maintainer's local HashList against the CI
// rebuild witness HashList (AC-27, AC-29, R-9). Any difference in tag, commit,
// Go version, asset set (missing or extra), or artifact digest returns an
// *opererr.Error naming EVERY differing field or artifact with both local and
// CI values.
func CompareHashLists(local, ci HashList) error {
	var diffs []string

	if local.Tag != ci.Tag {
		diffs = append(diffs, formatMismatch("tag", local.Tag, ci.Tag))
	}
	if local.Commit != ci.Commit {
		diffs = append(diffs, formatMismatch("commit", local.Commit, ci.Commit))
	}
	if local.GoVersion != ci.GoVersion {
		diffs = append(diffs, formatMismatch("go-version", local.GoVersion, ci.GoVersion))
	}

	if len(local.Hashes) == 0 {
		diffs = append(diffs, "artifacts: local=<empty> ci=<non-empty or empty>")
	}
	if len(ci.Hashes) == 0 {
		diffs = append(diffs, "artifacts: local=<non-empty or empty> ci=<empty>")
	}

	allNames := make([]string, 0, len(local.Hashes)+len(ci.Hashes))
	seen := make(map[string]bool, len(local.Hashes)+len(ci.Hashes))
	for name := range local.Hashes {
		seen[name] = true
		allNames = append(allNames, name)
	}
	for name := range ci.Hashes {
		if !seen[name] {
			seen[name] = true
			allNames = append(allNames, name)
		}
	}
	slices.Sort(allNames)

	for _, name := range allNames {
		localSum, inLocal := local.Hashes[name]
		ciSum, inCI := ci.Hashes[name]
		if !inCI {
			diffs = append(diffs, formatMismatch(name, localSum, "<missing>"))
			continue
		}
		if !inLocal {
			diffs = append(diffs, formatMismatch(name, "<missing>", ciSum))
			continue
		}
		if localSum != ciSum {
			diffs = append(diffs, formatMismatch(name, localSum, ciSum))
		}
	}

	if len(diffs) == 0 {
		return nil
	}

	var problem textbuf.Buffer
	problem.Str("release hash list mismatch between local build and CI rebuild (")
	problem.Int(int64(len(diffs))).Str(" difference(s)): ")
	problem.Str(strings.Join(diffs, "; "))

	tag := local.Tag
	if tag == "" {
		tag = ci.Tag
	}
	fix := "gh run list --workflow " + ReleaseRebuildWorkflow
	if tag != "" {
		fix = "gh run list --workflow " + ReleaseRebuildWorkflow + " && ./le build release rebuild tag " + tag
	}
	return opererr.New(
		problem.String(),
		"Publishing is refused because the CI rebuild witness did not reproduce the local build byte for byte; the draft release stays a draft.",
		fix,
	)
}

func formatMismatch(field, localVal, ciVal string) string {
	var tb textbuf.Buffer
	tb.Str(field).Str(": local=").Str(localVal).Str(" ci=").Str(ciVal)
	return tb.String()
}
