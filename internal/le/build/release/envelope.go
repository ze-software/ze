// Design: docs/architecture/appliance/release-build.md -- closed direct-release payload manifest and envelope verification.
// Related: build.go -- emits release-manifest.json and SHA256SUMS; checksums.go -- writes SHA256SUMS.
package buildrelease

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// ReleaseManifestFile is the canonical closed release payload manifest in dist/<T>/.
	ReleaseManifestFile = "release-manifest.json"
	// ReleaseManifestSigFile is the detached GPG signature over ReleaseManifestFile.
	ReleaseManifestSigFile = "release-manifest.json.asc"

	releaseManifestSchema = 1
	sha256HexLen          = 64
	posixModeWidth        = 4
	envelopeFixCommand    = "./le build release build"
	envelopeWhyMessage    = "Direct release verification requires a closed, untampered release manifest and SHA256SUMS envelope."
)

// ReleaseManifest records the closed set of built release payload artifacts
// written to release-manifest.json in dist/<T>/.
type ReleaseManifest struct {
	Schema    int                       `json:"schema"`
	Tag       string                    `json:"tag"`
	Commit    string                    `json:"commit"`
	BuildDate string                    `json:"build-date"`
	Artifacts []ReleaseManifestArtifact `json:"artifacts"`
}

// ReleaseManifestArtifact records the exact identity, size, POSIX mode, and
// SHA-256 digest of one payload file inside ReleaseManifest.
type ReleaseManifestArtifact struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
	Size   int64  `json:"size"`
	Mode   string `json:"mode"`
	SHA256 string `json:"sha256"`
}

func envelopeErr(problem string) error {
	return opererr.New(problem, envelopeWhyMessage, envelopeFixCommand)
}

func envelopeWrap(cause error, problem string) error {
	return opererr.Wrap(cause, problem, envelopeWhyMessage, envelopeFixCommand)
}

func manifestWriteErr(reason string) error {
	return envelopeErr("cannot write " + ReleaseManifestFile + ": " + reason)
}

func releaseFilenameErr(reason string) error {
	return envelopeErr("invalid release filename: " + reason)
}

// WriteReleaseManifest stats each supplied artifact in dir, verifies it is a
// regular non-symlink file, sorts entries lexicographically by path, and
// atomically writes release-manifest.json (schema=1).
func WriteReleaseManifest(dir string, meta TagMetadata, artifacts []ArtifactRecord) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", manifestWriteErr("output directory is empty")
	}
	if strings.TrimSpace(meta.Tag) == "" {
		return "", manifestWriteErr("release tag is empty")
	}
	if strings.TrimSpace(meta.Commit) == "" {
		return "", manifestWriteErr("commit SHA is empty")
	}
	if meta.CommitTime.IsZero() {
		return "", manifestWriteErr("commit time is zero")
	}
	if len(artifacts) == 0 {
		return "", manifestWriteErr("no release artifacts were supplied")
	}

	seen := make(map[string]bool, len(artifacts))
	entries := make([]ReleaseManifestArtifact, 0, len(artifacts))
	for _, art := range artifacts {
		if err := validatePayloadFilename(art.Name); err != nil {
			return "", err
		}
		if seen[art.Name] {
			return "", envelopeErr("duplicate release artifact " + art.Name + " for " + ReleaseManifestFile)
		}
		seen[art.Name] = true
		if strings.TrimSpace(art.Kind) == "" {
			return "", envelopeErr("missing artifact kind for " + art.Name + " in " + ReleaseManifestFile)
		}

		fullPath := filepath.Join(dir, art.Name)
		info, err := lstatRegularFile(fullPath)
		if err != nil {
			return "", envelopeWrap(err, "cannot inspect payload "+art.Name+" for "+ReleaseManifestFile)
		}
		sum, err := FileSHA256(fullPath)
		if err != nil {
			return "", envelopeWrap(err, "cannot hash payload "+art.Name+" for "+ReleaseManifestFile)
		}
		if art.SHA256 != "" {
			if art.SHA256 != sum {
				return "", envelopeErr("digest mismatch for " + art.Name + " while writing " + ReleaseManifestFile)
			}
		}

		entries = append(entries, ReleaseManifestArtifact{
			Path:   art.Name,
			Kind:   art.Kind,
			OS:     art.OS,
			Arch:   art.Arch,
			Size:   info.Size(),
			Mode:   formatPOSIXMode(info.Mode().Perm()),
			SHA256: sum,
		})
	}

	slices.SortFunc(entries, func(a, b ReleaseManifestArtifact) int {
		return cmp.Compare(a.Path, b.Path)
	})

	manifest := ReleaseManifest{
		Schema:    releaseManifestSchema,
		Tag:       meta.Tag,
		Commit:    meta.Commit,
		BuildDate: meta.CommitTime.UTC().Truncate(time.Second).Format(time.RFC3339),
		Artifacts: entries,
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", envelopeWrap(err, "cannot marshal "+ReleaseManifestFile)
	}
	body = append(body, '\n')

	destPath := filepath.Join(dir, ReleaseManifestFile)
	if err := writeFileAtomically(destPath, func(w io.Writer) error {
		_, writeErr := w.Write(body)
		return writeErr
	}); err != nil {
		return "", opererr.Wrap(
			err,
			"cannot publish "+destPath,
			envelopeWhyMessage,
			"check write permissions on "+dir,
		)
	}
	return destPath, nil
}

// VerifyReleaseEnvelope enforces closed-set verification over dir:
// release-manifest.json (schema=1) and SHA256SUMS must exist as regular
// non-symlink files, every listed payload file must match disk size and
// SHA-256, SHA256SUMS must cover the exact set of manifest artifacts plus
// release-manifest.json, and no extra non-envelope files may exist in dir.
func VerifyReleaseEnvelope(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return envelopeErr("cannot verify release envelope: directory is empty")
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		return envelopeWrap(err, "cannot inspect release envelope directory "+dir)
	}
	if !dirInfo.IsDir() {
		return envelopeErr("release envelope path " + dir + " is not a directory")
	}

	manifest, manifestSHA, err := readAndVerifyManifest(dir)
	if err != nil {
		return err
	}
	byPath, err := verifyManifestArtifacts(dir, manifest.Artifacts)
	if err != nil {
		return err
	}
	if err := verifySHA256SUMS(dir, manifestSHA, byPath); err != nil {
		return err
	}
	return verifyClosedReleaseDir(dir, byPath)
}

func readAndVerifyManifest(dir string) (ReleaseManifest, string, error) {
	manifestPath := filepath.Join(dir, ReleaseManifestFile)
	if _, err := lstatRegularFile(manifestPath); err != nil {
		return ReleaseManifest{}, "", envelopeWrap(err, "missing or invalid "+ReleaseManifestFile)
	}

	raw, err := os.ReadFile(manifestPath) //nolint:gosec // verified regular non-symlink manifest path
	if err != nil {
		return ReleaseManifest{}, "", envelopeWrap(err, "cannot read "+manifestPath)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var manifest ReleaseManifest
	if err := dec.Decode(&manifest); err != nil {
		return ReleaseManifest{}, "", envelopeWrap(err, "cannot decode "+ReleaseManifestFile)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return ReleaseManifest{}, "", envelopeErr(ReleaseManifestFile + " contains trailing JSON data")
	}

	if manifest.Schema != releaseManifestSchema {
		var tb textbuf.Buffer
		tb.Reset()
		tb.Str("unsupported ").Str(ReleaseManifestFile).Str(" schema version ").Int(int64(manifest.Schema))
		return ReleaseManifest{}, "", opererr.New(
			tb.String(),
			"Release envelope verification supports only schema version 1.",
			envelopeFixCommand,
		)
	}
	if strings.TrimSpace(manifest.Tag) == "" {
		return ReleaseManifest{}, "", envelopeErr(ReleaseManifestFile + " is missing tag")
	}
	if strings.TrimSpace(manifest.Commit) == "" {
		return ReleaseManifest{}, "", envelopeErr(ReleaseManifestFile + " is missing commit")
	}
	if strings.TrimSpace(manifest.BuildDate) == "" {
		return ReleaseManifest{}, "", envelopeErr(ReleaseManifestFile + " is missing build-date")
	}
	if len(manifest.Artifacts) == 0 {
		return ReleaseManifest{}, "", envelopeErr(ReleaseManifestFile + " contains zero artifacts")
	}

	manifestSHA, err := FileSHA256(manifestPath)
	if err != nil {
		return ReleaseManifest{}, "", envelopeWrap(err, "cannot hash "+manifestPath)
	}
	return manifest, manifestSHA, nil
}

func verifyManifestArtifacts(dir string, artifacts []ReleaseManifestArtifact) (map[string]ReleaseManifestArtifact, error) {
	byPath := make(map[string]ReleaseManifestArtifact, len(artifacts))
	prevPath := ""

	for i, art := range artifacts {
		if err := validatePayloadFilename(art.Path); err != nil {
			return nil, err
		}
		if i > 0 {
			if art.Path <= prevPath {
				return nil, opererr.New(
					ReleaseManifestFile+" artifact path "+art.Path+" is not strictly sorted and unique",
					"Manifest artifacts must be unique and strictly sorted lexicographically.",
					envelopeFixCommand,
				)
			}
		}
		prevPath = art.Path

		if strings.TrimSpace(art.Kind) == "" {
			return nil, envelopeErr(ReleaseManifestFile + " entry " + art.Path + " is missing kind")
		}
		if art.Size < 0 {
			return nil, envelopeErr(ReleaseManifestFile + " entry " + art.Path + " has a negative size")
		}
		if !isValidOctalMode(art.Mode) {
			return nil, envelopeErr(ReleaseManifestFile + " entry " + art.Path + " has invalid mode " + art.Mode)
		}
		if !isLowerHexSHA256(art.SHA256) {
			return nil, envelopeErr(ReleaseManifestFile + " entry " + art.Path + " has invalid SHA-256 digest")
		}

		fullPath := filepath.Join(dir, art.Path)
		info, err := lstatRegularFile(fullPath)
		if err != nil {
			return nil, envelopeWrap(err, "payload "+art.Path+" missing or not a regular file")
		}
		if info.Size() != art.Size {
			var problem textbuf.Buffer
			problem.Reset()
			problem.Str("payload ").Str(art.Path).Str(" size mismatch: on disk ").
				Int(info.Size()).Str(" vs manifest ").Int(art.Size)
			return nil, envelopeErr(problem.String())
		}
		diskSHA, err := FileSHA256(fullPath)
		if err != nil {
			return nil, envelopeWrap(err, "cannot compute SHA-256 for "+art.Path)
		}
		if diskSHA != art.SHA256 {
			return nil, envelopeErr("payload " + art.Path + " SHA-256 mismatch against " + ReleaseManifestFile)
		}
		byPath[art.Path] = art
	}
	return byPath, nil
}

func verifySHA256SUMS(dir, manifestSHA string, byPath map[string]ReleaseManifestArtifact) error {
	sumsPath := filepath.Join(dir, SHA256SUMSFile)
	if _, err := lstatRegularFile(sumsPath); err != nil {
		return envelopeWrap(err, "missing or invalid "+SHA256SUMSFile)
	}
	entries, err := ParseChecksumsFile(sumsPath)
	if err != nil {
		return err
	}

	seen := make(map[string]bool, len(entries))
	prevName := ""
	for i, entry := range entries {
		if entry.Name != ReleaseManifestFile {
			if err := validatePayloadFilename(entry.Name); err != nil {
				return err
			}
		}
		if i > 0 {
			if entry.Name <= prevName {
				return opererr.New(
					SHA256SUMSFile+" entry "+entry.Name+" is not strictly sorted and unique",
					SHA256SUMSFile+" must list unique filenames in sorted lexicographical order.",
					envelopeFixCommand,
				)
			}
		}
		prevName = entry.Name

		if !isLowerHexSHA256(entry.SHA256) {
			return envelopeErr(SHA256SUMSFile + " entry " + entry.Name + " has invalid lowercase SHA-256 digest")
		}
		if seen[entry.Name] {
			return envelopeErr("duplicate " + SHA256SUMSFile + " entry " + entry.Name)
		}
		seen[entry.Name] = true

		if entry.Name == ReleaseManifestFile {
			if entry.SHA256 != manifestSHA {
				return envelopeErr(SHA256SUMSFile + " digest for " + ReleaseManifestFile + " does not match disk")
			}
			continue
		}

		art, ok := byPath[entry.Name]
		if !ok {
			return envelopeErr(SHA256SUMSFile + " lists unexpected file " + entry.Name + " absent from " + ReleaseManifestFile)
		}
		if entry.SHA256 != art.SHA256 {
			return envelopeErr(SHA256SUMSFile + " digest for " + entry.Name + " disagrees with " + ReleaseManifestFile)
		}
	}

	if !seen[ReleaseManifestFile] {
		return envelopeErr(SHA256SUMSFile + " is missing required entry " + ReleaseManifestFile)
	}
	for name := range byPath {
		if !seen[name] {
			return envelopeErr(SHA256SUMSFile + " is missing manifest entry " + name)
		}
	}
	return nil
}

func verifyClosedReleaseDir(dir string, byPath map[string]ReleaseManifestArtifact) error {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return envelopeWrap(err, "cannot list release directory "+dir)
	}
	for _, de := range dirEntries {
		name := de.Name()
		fullPath := filepath.Join(dir, name)
		if _, err := lstatRegularFile(fullPath); err != nil {
			return envelopeWrap(err, "release directory entry "+name+" is not a regular non-symlink file")
		}
		if _, inManifest := byPath[name]; inManifest {
			continue
		}
		if isEnvelopeMetaFile(name) {
			continue
		}
		return opererr.New(
			"unexpected untracked file "+name+" in release directory "+dir,
			"A closed release envelope permits only manifest-listed artifacts and recognized envelope files.",
			"remove "+fullPath+" or rebuild the release envelope",
		)
	}
	return nil
}

func isEnvelopeMetaFile(name string) bool {
	switch name {
	case ReleaseManifestFile,
		ReleaseManifestSigFile,
		SHA256SUMSFile,
		SHA256SUMSSigFile,
		ChecksumsFile,
		ChecksumsSigFile,
		HashListFile:
		return true
	default:
		return false
	}
}

func validateEnvelopeFilename(name string) error {
	if name == "" {
		return releaseFilenameErr("empty filename")
	}
	if strings.TrimSpace(name) != name {
		return releaseFilenameErr(name + " has leading or trailing whitespace")
	}
	if name == "." {
		return releaseFilenameErr("'.' is not allowed")
	}
	if name == ".." {
		return releaseFilenameErr("'..' is not allowed")
	}
	if strings.ContainsRune(name, '\x00') {
		return releaseFilenameErr("contains NUL byte")
	}
	if strings.ContainsRune(name, '/') {
		return releaseFilenameErr(name + " contains '/'")
	}
	if strings.ContainsRune(name, '\\') {
		return releaseFilenameErr(name + " contains '\\'")
	}
	if filepath.Clean(name) != name {
		return releaseFilenameErr(name + " is not a clean relative filename")
	}
	return nil
}

func validatePayloadFilename(name string) error {
	if err := validateEnvelopeFilename(name); err != nil {
		return err
	}
	if isEnvelopeMetaFile(name) {
		return envelopeErr("payload list must not self-reference envelope file " + name)
	}
	return nil
}

func lstatRegularFile(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New(path + " is a symlink; release files must be regular files")
	}
	if info.IsDir() {
		return nil, errors.New(path + " is a directory; release files must be regular files")
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(path + " is not a regular file")
	}
	return info, nil
}

func isLowerHexSHA256(s string) bool {
	if len(s) != sha256HexLen {
		return false
	}
	for i := range len(s) {
		b := s[i]
		isDigit := b >= '0' && b <= '9'
		isHexLower := b >= 'a' && b <= 'f'
		if !isDigit && !isHexLower {
			return false
		}
	}
	return true
}

func isOctalDigit(b byte) bool {
	if b < '0' {
		return false
	}
	return b <= '7'
}

func isValidOctalMode(s string) bool {
	if len(s) != posixModeWidth {
		return false
	}
	for i := range len(s) {
		if !isOctalDigit(s[i]) {
			return false
		}
	}
	return true
}

func formatPOSIXMode(perm fs.FileMode) string {
	val := uint(perm) & 0o777
	var buf [posixModeWidth]byte
	buf[0] = '0'
	buf[1] = byte('0' + ((val >> 6) & 0o7))
	buf[2] = byte('0' + ((val >> 3) & 0o7))
	buf[3] = byte('0' + (val & 0o7))
	return string(buf[:])
}
