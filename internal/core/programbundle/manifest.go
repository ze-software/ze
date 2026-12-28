// Design: docs/architecture/core-design.md -- self-contained program bundle manifest format.
package programbundle

import (
	"archive/tar"
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const (
	// ManifestFileName names the manifest file stored inside a bundle archive
	// and cached beside it.
	ManifestFileName = "manifest.json"
	// ManifestSchemaVersion is the current supported manifest schema version.
	ManifestSchemaVersion = 1

	// EntryTypeFile and EntryTypeSymlink classify entries recorded in Manifest.Files.
	EntryTypeFile    = "file"
	EntryTypeSymlink = "symlink"

	permMask = 0o7777
	shaHex   = 64
)

var zstdMagic = [4]byte{0x28, 0xb5, 0x2f, 0xfd}

// Manifest describes a self-contained program bundle: identity, execution
// layout, every packed file and symlink, and licence attribution.
type Manifest struct {
	SchemaVersion int               `json:"schema_version"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	SourceCommit  string            `json:"source_commit"`
	PatchDigest   string            `json:"patch_digest"`
	Arch          string            `json:"arch"`
	Platform      string            `json:"platform,omitempty"`
	Entry         string            `json:"entry"`
	Loader        string            `json:"loader,omitempty"`
	LoaderArgv0   string            `json:"loader_argv0,omitempty"`
	LibDir        string            `json:"lib_dir,omitempty"`
	PluginDir     string            `json:"plugin_dir,omitempty"`
	Files         []ManifestFile    `json:"files"`
	Licences      []ManifestLicence `json:"licences,omitempty"`
}

// ManifestFile records one regular file or symbolic link in a bundle archive.
type ManifestFile struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	Mode   uint32 `json:"mode"`
	Size   int64  `json:"size,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Target string `json:"target,omitempty"`
}

// ManifestLicence records the copyright text and optional upstream source
// archive for a component distributed inside the bundle.
type ManifestLicence struct {
	Component string `json:"component"`
	Licence   string `json:"licence"`
	TextPath  string `json:"text_path"`
	SourceTar string `json:"source_tar,omitempty"`
}

// ParseManifest decodes and validates a JSON-encoded bundle manifest.
func ParseManifest(data []byte) (*Manifest, error) {
	if len(data) == 0 {
		return nil, errors.New("program bundle manifest is empty")
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse program bundle manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// UnpackedBytes returns the sum of regular file byte sizes listed in the manifest.
func (m *Manifest) UnpackedBytes() uint64 {
	if m == nil {
		return 0
	}
	var total uint64
	for _, f := range m.Files {
		if f.Type != EntryTypeFile {
			continue
		}
		if f.Size <= 0 {
			continue
		}
		total += uint64(f.Size)
	}
	return total
}

// Validate checks schema version, required fields, relative clean paths, file
// hashes, and symlink containment inside the bundle root.
func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("program bundle manifest is nil")
	}
	if m.SchemaVersion != ManifestSchemaVersion {
		return fmt.Errorf("unsupported program bundle schema version %d (want %d)", m.SchemaVersion, ManifestSchemaVersion)
	}
	for _, field := range []struct {
		name, value string
	}{
		{name: "name", value: m.Name},
		{name: "version", value: m.Version},
		{name: "source_commit", value: m.SourceCommit},
		{name: "patch_digest", value: m.PatchDigest},
		{name: "arch", value: m.Arch},
	} {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("program bundle manifest missing %s", field.name)
		}
	}
	if err := validateRelPath(m.Entry); err != nil {
		return fmt.Errorf("program bundle manifest entry %q: %w", m.Entry, err)
	}
	for _, opt := range []struct {
		name, value string
	}{
		{name: "loader", value: m.Loader},
		{name: "lib_dir", value: m.LibDir},
		{name: "plugin_dir", value: m.PluginDir},
	} {
		if opt.value != "" {
			if err := validateRelPath(opt.value); err != nil {
				return fmt.Errorf("program bundle manifest %s %q: %w", opt.name, opt.value, err)
			}
		}
	}
	byPath, err := validateManifestFiles(m.Files)
	if err != nil {
		return err
	}
	if _, ok := byPath[m.Entry]; !ok {
		return fmt.Errorf("program bundle manifest entry %q is absent from files list", m.Entry)
	}
	if m.Loader != "" {
		if _, ok := byPath[m.Loader]; !ok {
			return fmt.Errorf("program bundle manifest loader %q is absent from files list", m.Loader)
		}
	}
	for _, lic := range m.Licences {
		if strings.TrimSpace(lic.Component) == "" {
			return errors.New("program bundle manifest licence entry requires component and licence")
		}
		if strings.TrimSpace(lic.Licence) == "" {
			return errors.New("program bundle manifest licence entry requires component and licence")
		}
		if err := validateRelPath(lic.TextPath); err != nil {
			return fmt.Errorf("program bundle manifest licence text_path %q: %w", lic.TextPath, err)
		}
		if lic.SourceTar != "" {
			if err := validateRelPath(lic.SourceTar); err != nil {
				return fmt.Errorf("program bundle manifest licence source_tar %q: %w", lic.SourceTar, err)
			}
		}
	}
	return nil
}

func validateManifestFiles(files []ManifestFile) (map[string]ManifestFile, error) {
	if len(files) == 0 {
		return nil, errors.New("program bundle manifest lists no files")
	}
	byPath := make(map[string]ManifestFile, len(files))
	for _, file := range files {
		if err := validateRelPath(file.Path); err != nil {
			return nil, fmt.Errorf("program bundle file %q: %w", file.Path, err)
		}
		if file.Path == ManifestFileName {
			return nil, fmt.Errorf("program bundle files list must not name %s", ManifestFileName)
		}
		if _, dup := byPath[file.Path]; dup {
			return nil, fmt.Errorf("duplicate program bundle file path %q", file.Path)
		}
		if err := validateManifestEntry(file); err != nil {
			return nil, err
		}
		byPath[file.Path] = file
	}
	return byPath, nil
}

func validateManifestEntry(file ManifestFile) error {
	switch file.Type {
	case EntryTypeFile:
		if file.Size <= 0 {
			return fmt.Errorf("program bundle file %q has non-positive size %d", file.Path, file.Size)
		}
		if !isLowerHexSHA256(file.SHA256) {
			return fmt.Errorf("program bundle file %q has invalid sha256 %q", file.Path, file.SHA256)
		}
		if file.Target != "" {
			return fmt.Errorf("program bundle regular file %q sets symlink target", file.Path)
		}
	case EntryTypeSymlink:
		if file.Target == "" {
			return fmt.Errorf("program bundle symlink %q has empty target", file.Path)
		}
		if file.Size != 0 {
			return fmt.Errorf("program bundle symlink %q sets size or digest", file.Path)
		}
		if file.SHA256 != "" {
			return fmt.Errorf("program bundle symlink %q sets size or digest", file.Path)
		}
		if err := validateSymlinkTarget(file.Path, file.Target); err != nil {
			return fmt.Errorf("program bundle symlink %q: %w", file.Path, err)
		}
	default:
		return fmt.Errorf("program bundle file %q has unsupported type %q", file.Path, file.Type)
	}
	return nil
}

// ValidateArchive opens archivePath (plain tar or zstd-compressed tar), refuses
// hard links, empty files, unsupported tar entry types, path traversal, or
// duplicates, parses manifest.json inside the archive, and verifies every file
// and symlink matches the manifest exactly.
func ValidateArchive(archivePath string) (*Manifest, error) {
	file, err := os.Open(archivePath) //nolint:gosec // G304: archivePath is a bundle archive selected by caller.
	if err != nil {
		return nil, fmt.Errorf("open program bundle archive %s: %w", archivePath, err)
	}
	defer file.Close() //nolint:errcheck // Read-only validation.

	br := bufio.NewReader(file)
	var r io.Reader = br
	if magic, peekErr := br.Peek(len(zstdMagic)); peekErr == nil && [4]byte(magic) == zstdMagic {
		zr, zerr := zstd.NewReader(br)
		if zerr != nil {
			return nil, fmt.Errorf("open zstd stream in %s: %w", archivePath, zerr)
		}
		defer zr.Close()
		r = zr
	}
	return validateTarStream(tar.NewReader(r), archivePath)
}

type observedEntry struct {
	typ    string
	mode   uint32
	size   int64
	sha256 string
	target string
}

func validateTarStream(tr *tar.Reader, archivePath string) (*Manifest, error) {
	seen := make(map[string]observedEntry)
	var manifestBytes []byte
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read program bundle archive %s: %w", archivePath, err)
		}
		if err := readTarEntry(tr, hdr, seen, &manifestBytes); err != nil {
			return nil, err
		}
	}
	if len(manifestBytes) == 0 {
		return nil, fmt.Errorf("program bundle archive %s omits %s", archivePath, ManifestFileName)
	}
	manifest, err := ParseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	if err := matchObservedEntries(manifest, seen); err != nil {
		return nil, err
	}
	return manifest, nil
}

func readTarEntry(tr *tar.Reader, hdr *tar.Header, seen map[string]observedEntry, manifestBytes *[]byte) error {
	clean, err := cleanArchivePath(hdr.Name, hdr.Typeflag == tar.TypeDir)
	if err != nil {
		return err
	}
	switch hdr.Typeflag {
	case tar.TypeDir:
		if _, dup := seen[clean]; dup {
			return fmt.Errorf("program bundle archive has duplicate path %q", clean)
		}
		seen[clean] = observedEntry{typ: "dir", mode: uint32(hdr.Mode & permMask)} //nolint:gosec // G115: masked to 12 permission bits.
		return nil
	case tar.TypeLink:
		return fmt.Errorf("program bundle archive contains hard link %q -> %q (refused for image packer compatibility)", clean, hdr.Linkname)
	case tar.TypeReg:
		return readRegularTarEntry(tr, hdr, clean, seen, manifestBytes)
	case tar.TypeSymlink:
		if _, dup := seen[clean]; dup {
			return fmt.Errorf("program bundle archive has duplicate path %q", clean)
		}
		if err := validateSymlinkTarget(clean, hdr.Linkname); err != nil {
			return fmt.Errorf("program bundle archive symlink %q: %w", clean, err)
		}
		seen[clean] = observedEntry{
			typ:    EntryTypeSymlink,
			mode:   uint32(hdr.Mode & permMask), //nolint:gosec // G115: masked to 12 permission bits.
			target: hdr.Linkname,
		}
		return nil
	default:
		return fmt.Errorf("program bundle archive %q has unsupported tar type %q", clean, hdr.Typeflag)
	}
}

func readRegularTarEntry(tr *tar.Reader, hdr *tar.Header, clean string, seen map[string]observedEntry, manifestBytes *[]byte) error {
	if _, dup := seen[clean]; dup {
		return fmt.Errorf("program bundle archive has duplicate path %q", clean)
	}
	if hdr.Size <= 0 {
		return fmt.Errorf("program bundle archive contains empty file %q (refused for image packer compatibility)", clean)
	}
	if clean == ManifestFileName {
		data, err := io.ReadAll(io.LimitReader(tr, 4<<20))
		if err != nil {
			return fmt.Errorf("read %s from archive: %w", ManifestFileName, err)
		}
		*manifestBytes = data
		seen[clean] = observedEntry{typ: ManifestFileName, mode: uint32(hdr.Mode & permMask), size: int64(len(data))} //nolint:gosec // G115: masked to 12 permission bits.
		return nil
	}
	hasher := sha256.New()
	n, err := io.Copy(hasher, tr)
	if err != nil {
		return fmt.Errorf("hash %q in archive: %w", clean, err)
	}
	seen[clean] = observedEntry{
		typ:    EntryTypeFile,
		mode:   uint32(hdr.Mode & permMask), //nolint:gosec // G115: masked to 12 permission bits.
		size:   n,
		sha256: hex.EncodeToString(hasher.Sum(nil)),
	}
	return nil
}

func matchObservedEntries(manifest *Manifest, seen map[string]observedEntry) error {
	expected := make(map[string]ManifestFile, len(manifest.Files))
	for _, f := range manifest.Files {
		expected[f.Path] = f
		obs, ok := seen[f.Path]
		if !ok {
			return fmt.Errorf("program bundle archive omits manifest entry %q", f.Path)
		}
		if obs.typ != f.Type {
			return fmt.Errorf("program bundle entry %q has archive type %q, want %q", f.Path, obs.typ, f.Type)
		}
		if obs.mode != f.Mode&permMask {
			return fmt.Errorf("program bundle entry %q has mode %#o, want %#o", f.Path, obs.mode, f.Mode&permMask)
		}
		if f.Type == EntryTypeFile {
			if obs.size != f.Size {
				return fmt.Errorf("program bundle file %q size mismatch (archive %d, manifest %d)", f.Path, obs.size, f.Size)
			}
			if obs.sha256 != f.SHA256 {
				return fmt.Errorf("program bundle file %q digest mismatch (archive %s, manifest %s)", f.Path, obs.sha256, f.SHA256)
			}
		} else if obs.target != f.Target {
			return fmt.Errorf("program bundle symlink %q points to %q, want %q", f.Path, obs.target, f.Target)
		}
	}
	for p, obs := range seen {
		if obs.typ == "dir" {
			continue
		}
		if obs.typ == ManifestFileName {
			continue
		}
		if _, ok := expected[p]; !ok {
			return fmt.Errorf("program bundle archive contains unlisted entry %q", p)
		}
	}
	return nil
}

func cleanArchivePath(raw string, isDir bool) (string, error) {
	if raw == "." {
		return "", fmt.Errorf("program bundle archive contains dot-slash path %q (refused for image packer compatibility)", raw)
	}
	if strings.HasPrefix(raw, "./") {
		return "", fmt.Errorf("program bundle archive contains dot-slash path %q (refused for image packer compatibility)", raw)
	}
	trimmed := raw
	if isDir {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	if err := validateRelPath(trimmed); err != nil {
		return "", fmt.Errorf("program bundle archive path %q: %w", raw, err)
	}
	return trimmed, nil
}

func validateRelPath(p string) error {
	if p == "" {
		return errors.New("must be a non-empty relative path")
	}
	if p == "." {
		return errors.New("must be a non-empty relative path")
	}
	if strings.HasPrefix(p, "/") {
		return errors.New("must be a clean relative slash path")
	}
	if strings.Contains(p, "\\") {
		return errors.New("must be a clean relative slash path")
	}
	if strings.ContainsRune(p, 0) {
		return errors.New("must be a clean relative slash path")
	}
	cleaned := path.Clean(p)
	if cleaned != p {
		return errors.New("must not escape root or contain unnormalized segments")
	}
	if cleaned == ".." {
		return errors.New("must not escape root or contain unnormalized segments")
	}
	if strings.HasPrefix(cleaned, "../") {
		return errors.New("must not escape root or contain unnormalized segments")
	}
	return nil
}

func validateSymlinkTarget(linkPath, target string) error {
	if target == "" {
		return errors.New("symlink target is empty")
	}
	if strings.HasPrefix(target, "/") {
		return errors.New("symlink target must stay relative to bundle root")
	}
	if strings.Contains(target, "\\") {
		return errors.New("symlink target must stay relative to bundle root")
	}
	if strings.ContainsRune(target, 0) {
		return errors.New("symlink target must stay relative to bundle root")
	}
	resolved := path.Clean(path.Join(path.Dir(linkPath), target))
	if resolved == "." {
		return fmt.Errorf("symlink target %q escapes bundle root", target)
	}
	if resolved == ".." {
		return fmt.Errorf("symlink target %q escapes bundle root", target)
	}
	if strings.HasPrefix(resolved, "../") {
		return fmt.Errorf("symlink target %q escapes bundle root", target)
	}
	return nil
}

func isLowerHexSHA256(s string) bool {
	if len(s) != shaHex {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isHexLower := c >= 'a' && c <= 'f'
		if !isDigit && !isHexLower {
			return false
		}
	}
	return true
}
