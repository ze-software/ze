// Design: docs/architecture/core-design.md -- bundle directory integrity and permission checks.
package programbundle

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const groupWorldWriteBits = 0o022

// VerifyDir checks that bundleDir exists, is not group- or world-writable,
// carries a manifest matching want, matches every regular file (size, mode,
// SHA-256) and symlink, and holds no unlisted files, symlinks, or directories.
func VerifyDir(bundleDir string, want *Manifest) error {
	if strings.TrimSpace(bundleDir) == "" {
		return errors.New("program bundle directory is empty")
	}
	if err := want.Validate(); err != nil {
		return err
	}

	root := filepath.Clean(bundleDir)
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("stat program bundle directory %s: %w", root, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("program bundle path %s is not a directory", root)
	}
	if info.Mode().Perm()&groupWorldWriteBits != 0 {
		return fmt.Errorf("program bundle directory %s is writable by group or others (%#o)", root, info.Mode().Perm())
	}

	manifestPath := filepath.Join(root, ManifestFileName)
	data, err := os.ReadFile(manifestPath) //nolint:gosec // G304: manifest file inside validated bundle root.
	if err != nil {
		return fmt.Errorf("read %s: %w", manifestPath, err)
	}
	installed, err := ParseManifest(data)
	if err != nil {
		return fmt.Errorf("parse %s: %w", manifestPath, err)
	}
	if err := verifyManifestMatch(installed, want); err != nil {
		return err
	}

	for _, entry := range want.Files {
		if entry.Type == EntryTypeSymlink {
			if err := verifySymlinkEntry(root, entry); err != nil {
				return err
			}
			continue
		}
		if err := verifyFileEntry(root, entry); err != nil {
			return err
		}
	}
	return verifyNoUnlistedEntries(root, want)
}

func verifyManifestMatch(got, want *Manifest) error {
	if got.Name != want.Name {
		return fmt.Errorf("bundle manifest name %q does not match expected %q", got.Name, want.Name)
	}
	if got.Version != want.Version {
		return fmt.Errorf("bundle manifest version %q does not match expected %q", got.Version, want.Version)
	}
	if got.SourceCommit != want.SourceCommit {
		return fmt.Errorf("bundle manifest source_commit %q does not match expected %q", got.SourceCommit, want.SourceCommit)
	}
	if got.PatchDigest != want.PatchDigest {
		return fmt.Errorf("bundle manifest patch_digest %q does not match expected %q", got.PatchDigest, want.PatchDigest)
	}
	if got.Arch != want.Arch {
		return fmt.Errorf("bundle manifest arch %q does not match expected %q", got.Arch, want.Arch)
	}
	if got.Platform != want.Platform {
		return fmt.Errorf("bundle manifest platform %q does not match expected %q", got.Platform, want.Platform)
	}
	if got.Entry != want.Entry {
		return fmt.Errorf("bundle manifest entry %q does not match expected %q", got.Entry, want.Entry)
	}
	if got.Loader != want.Loader {
		return fmt.Errorf("bundle manifest loader %q does not match expected %q", got.Loader, want.Loader)
	}
	if got.LibDir != want.LibDir {
		return fmt.Errorf("bundle manifest lib_dir %q does not match expected %q", got.LibDir, want.LibDir)
	}
	if got.PluginDir != want.PluginDir {
		return fmt.Errorf("bundle manifest plugin_dir %q does not match expected %q", got.PluginDir, want.PluginDir)
	}
	if len(got.Files) != len(want.Files) {
		return fmt.Errorf("bundle manifest file count %d does not match expected %d", len(got.Files), len(want.Files))
	}
	return nil
}

func verifyFileEntry(root string, want ManifestFile) error {
	fullPath := filepath.Join(root, filepath.FromSlash(want.Path))
	info, err := os.Lstat(fullPath)
	if err != nil {
		return fmt.Errorf("program bundle missing file %s: %w", want.Path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("program bundle entry %s is not a regular file", want.Path)
	}
	if info.Size() != want.Size {
		return fmt.Errorf("program bundle file %s size is %d, want %d", want.Path, info.Size(), want.Size)
	}
	wantMode := os.FileMode(want.Mode & permMask)
	if info.Mode().Perm() != wantMode.Perm() {
		return fmt.Errorf("program bundle file %s mode is %#o, want %#o", want.Path, info.Mode().Perm(), wantMode.Perm())
	}
	gotSum, err := hashRegularFile(fullPath)
	if err != nil {
		return fmt.Errorf("hash program bundle file %s: %w", want.Path, err)
	}
	if gotSum != want.SHA256 {
		return fmt.Errorf("program bundle file %s checksum %s, want %s", want.Path, gotSum, want.SHA256)
	}
	return nil
}

func verifySymlinkEntry(root string, want ManifestFile) error {
	fullPath := filepath.Join(root, filepath.FromSlash(want.Path))
	info, err := os.Lstat(fullPath)
	if err != nil {
		return fmt.Errorf("program bundle missing symlink %s: %w", want.Path, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("program bundle entry %s is not a symlink", want.Path)
	}
	target, err := os.Readlink(fullPath)
	if err != nil {
		return fmt.Errorf("readlink program bundle symlink %s: %w", want.Path, err)
	}
	if target != want.Target {
		return fmt.Errorf("program bundle symlink %s points to %q, want %q", want.Path, target, want.Target)
	}
	if err := validateSymlinkTarget(want.Path, target); err != nil {
		return fmt.Errorf("program bundle symlink %s: %w", want.Path, err)
	}
	return nil
}

func verifyNoUnlistedEntries(root string, want *Manifest) error {
	expectedFiles := make(map[string]ManifestFile, len(want.Files))
	expectedDirs := make(map[string]struct{})
	for _, f := range want.Files {
		expectedFiles[f.Path] = f
		for dir := path.Dir(f.Path); dir != "." && dir != ""; dir = path.Dir(dir) {
			expectedDirs[dir] = struct{}{}
		}
	}

	return filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, fullPath)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash == "." {
			return nil
		}
		if relSlash == ManifestFileName {
			if d.IsDir() {
				return fmt.Errorf("program bundle %s is a directory", ManifestFileName)
			}
			return nil
		}
		if d.IsDir() {
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("program bundle contains unlisted entry %s", relSlash)
			}
			if _, ok := expectedDirs[relSlash]; !ok {
				return fmt.Errorf("program bundle contains unlisted directory %s", relSlash)
			}
			return nil
		}
		if _, ok := expectedFiles[relSlash]; !ok {
			return fmt.Errorf("program bundle contains unlisted entry %s", relSlash)
		}
		return nil
	})
}

func hashRegularFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: verified relative path under validated bundle root.
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // Read-only digest check.
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
