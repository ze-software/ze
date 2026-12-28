// Design: docs/architecture/core-design.md -- atomic bundle unpack into runtime directory.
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
	"path/filepath"
	"strings"
	"syscall"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/core/diskspace"
)

const (
	// RuntimeSubdir is the directory name under a program directory that holds the unpacked bundle.
	RuntimeSubdir = "runtime"
	// UnpackMarginBytes reserves free-space headroom beyond UnpackedBytes before writing.
	UnpackMarginBytes uint64 = 16 << 20

	stagingPrefix = ".runtime.staging-"
	oldPrefix     = ".runtime.old-"
)

var (
	// ErrInsufficientSpace reports that free disk bytes are below UnpackedBytes plus margin.
	ErrInsufficientSpace = errors.New("insufficient disk space for program bundle unpack")
	// ErrReadOnlyFS reports that the target bundle directory resides on a read-only filesystem.
	ErrReadOnlyFS = errors.New("cannot write program bundle to read-only filesystem")
)

// UnpackOptions controls disk-space probing during Unpack and UnpackFile.
type UnpackOptions struct {
	FreeBytesFn       func(string) (uint64, error)
	MarginBytes       uint64
	SkipDefaultMargin bool
}

// UnpackFile streams archivePath and atomically installs <parentDir>/runtime.
func UnpackFile(parentDir, archivePath string, want *Manifest, opts UnpackOptions) (string, error) {
	file, err := os.Open(archivePath) //nolint:gosec // G304: archive path supplied by caller.
	if err != nil {
		return "", fmt.Errorf("open program bundle archive %s: %w", archivePath, err)
	}
	defer file.Close() //nolint:errcheck // Read-only unpack source.
	return Unpack(parentDir, file, want, opts)
}

// Unpack streams archive (plain tar or zstd-compressed tar) into a hidden
// staging directory beside <parentDir>/runtime, verifies every file and the
// byte total against want, syncs, and atomically renames into place.
func Unpack(parentDir string, archive io.Reader, want *Manifest, opts UnpackOptions) (string, error) {
	return unpackWithHook(parentDir, archive, want, opts, nil)
}

func unpackWithHook(
	parentDir string,
	archive io.Reader,
	want *Manifest,
	opts UnpackOptions,
	onStep func(step string) error,
) (string, error) {
	if strings.TrimSpace(parentDir) == "" {
		return "", errors.New("program bundle parent directory is empty")
	}
	if err := want.Validate(); err != nil {
		return "", err
	}
	if archive == nil {
		return "", errors.New("program bundle archive reader is nil")
	}

	parent := filepath.Clean(parentDir)
	need, err := requiredUnpackBytes(want, opts)
	if err != nil {
		return "", err
	}
	freeFn := opts.FreeBytesFn
	if freeFn == nil {
		freeFn = diskspace.Free
	}
	free, err := freeFn(parent)
	if err != nil {
		return "", fmt.Errorf("check free disk space for %s: %w", parent, err)
	}
	if free < need {
		return "", fmt.Errorf("%w: free=%d need=%d (%s free, %s required)",
			ErrInsufficientSpace, free, need, diskspace.GiB(free), diskspace.GiB(need))
	}

	if err := ensureWritableDir(parent); err != nil {
		return "", err
	}
	if err := reclaimTempRuntimeDirs(parent); err != nil {
		return "", err
	}
	if err := callUnpackHook(onStep, "after-sweep"); err != nil {
		return "", err
	}

	staging, err := os.MkdirTemp(parent, stagingPrefix+"*")
	if err != nil {
		return "", wrapReadOnlyErr(fmt.Errorf("create unpack staging dir in %s: %w", parent, err))
	}
	if err := os.Chmod(staging, 0o755); err != nil { //nolint:gosec // G302: runtime directory must be traversable/readable by non-root users.
		_ = os.RemoveAll(staging)
		return "", fmt.Errorf("chmod unpack staging dir %s: %w", staging, err)
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(staging)
		}
	}()
	if err := callUnpackHook(onStep, "after-stage-dir"); err != nil {
		return "", err
	}

	if err := extractVerifiedArchive(staging, archive, want); err != nil {
		return "", err
	}
	if err := callUnpackHook(onStep, "after-extract"); err != nil {
		return "", err
	}

	if err := VerifyDir(staging, want); err != nil {
		return "", fmt.Errorf("verify unpacked bundle: %w", err)
	}
	if err := syncDir(staging); err != nil {
		return "", fmt.Errorf("sync unpacked bundle %s: %w", staging, err)
	}
	if err := callUnpackHook(onStep, "after-sync"); err != nil {
		return "", err
	}

	dest := filepath.Join(parent, RuntimeSubdir)
	if err := swapRuntimeDir(parent, staging, dest, onStep); err != nil {
		return "", err
	}
	cleanupStaging = false
	return dest, nil
}

func requiredUnpackBytes(want *Manifest, opts UnpackOptions) (uint64, error) {
	margin := opts.MarginBytes
	if !opts.SkipDefaultMargin && opts.MarginBytes == 0 {
		margin = UnpackMarginBytes
	}
	unpacked := want.UnpackedBytes()
	need := unpacked + margin
	if need < unpacked {
		return 0, errors.New("program bundle unpack space requirement overflows uint64")
	}
	return need, nil
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: program bundle parent directory perm 0755.
		return wrapReadOnlyErr(fmt.Errorf("create program bundle directory %s: %w", dir, err))
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("stat program bundle directory %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("program bundle path %s is not a directory", dir)
	}
	return nil
}

func wrapReadOnlyErr(err error) error {
	if errors.Is(err, syscall.EROFS) {
		return fmt.Errorf("%w: %w", ErrReadOnlyFS, err)
	}
	return err
}

func reclaimTempRuntimeDirs(parent string) error {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return wrapReadOnlyErr(fmt.Errorf("list %s: %w", parent, err))
	}
	for _, entry := range entries {
		name := entry.Name()
		isStaging := strings.HasPrefix(name, stagingPrefix)
		isOld := strings.HasPrefix(name, oldPrefix)
		if !isStaging && !isOld {
			continue
		}
		if err := os.RemoveAll(filepath.Join(parent, name)); err != nil {
			return fmt.Errorf("remove leftover runtime dir %s: %w", name, err)
		}
	}
	return nil
}

func extractVerifiedArchive(staging string, archive io.Reader, want *Manifest) error {
	br := bufio.NewReader(archive)
	var r io.Reader = br
	if magic, peekErr := br.Peek(len(zstdMagic)); peekErr == nil && [4]byte(magic) == zstdMagic {
		zr, zerr := zstd.NewReader(br)
		if zerr != nil {
			return fmt.Errorf("open zstd stream for unpack: %w", zerr)
		}
		defer zr.Close()
		r = zr
	}

	expected := make(map[string]ManifestFile, len(want.Files))
	for _, f := range want.Files {
		expected[f.Path] = f
	}
	seen := make(map[string]struct{}, len(want.Files))
	var manifestSeen bool
	var unpackedTotal uint64

	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read bundle tar stream: %w", err)
		}
		clean, err := cleanArchivePath(hdr.Name, hdr.Typeflag == tar.TypeDir)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			dstDir := filepath.Join(staging, filepath.FromSlash(clean))
			if err := os.MkdirAll(dstDir, 0o755); err != nil { //nolint:gosec // G301: extracted bundle directories must remain readable.
				return wrapReadOnlyErr(err)
			}
		case tar.TypeLink:
			return fmt.Errorf("program bundle archive contains hard link %q -> %q (refused for image packer compatibility)", clean, hdr.Linkname)
		case tar.TypeSymlink:
			if err := unpackSymlinkEntry(staging, clean, hdr, expected, seen); err != nil {
				return err
			}
		case tar.TypeReg:
			if clean == ManifestFileName {
				if manifestSeen {
					return fmt.Errorf("program bundle archive has duplicate %s", ManifestFileName)
				}
				if err := unpackManifestEntry(staging, hdr, tr, want); err != nil {
					return err
				}
				manifestSeen = true
				continue
			}
			n, err := unpackRegularEntry(staging, clean, hdr, tr, expected, seen)
			if err != nil {
				return err
			}
			unpackedTotal += n
		default:
			return fmt.Errorf("program bundle archive %q has unsupported tar type %q", clean, hdr.Typeflag)
		}
	}

	if !manifestSeen {
		return fmt.Errorf("program bundle archive omits %s", ManifestFileName)
	}
	wantTotal := want.UnpackedBytes()
	if unpackedTotal != wantTotal {
		return fmt.Errorf("program bundle unpacked size %d disagrees with manifest total %d", unpackedTotal, wantTotal)
	}
	if len(seen) != len(expected) {
		for _, f := range want.Files {
			if _, ok := seen[f.Path]; !ok {
				return fmt.Errorf("program bundle archive omits manifest entry %q", f.Path)
			}
		}
	}
	return nil
}

func unpackSymlinkEntry(staging, clean string, hdr *tar.Header, expected map[string]ManifestFile, seen map[string]struct{}) error {
	if _, dup := seen[clean]; dup {
		return fmt.Errorf("program bundle archive has duplicate path %q", clean)
	}
	wantEntry, ok := expected[clean]
	if !ok {
		return fmt.Errorf("program bundle archive contains unlisted entry %q", clean)
	}
	if wantEntry.Type != EntryTypeSymlink {
		return fmt.Errorf("program bundle entry %q is symlink, manifest expects %q", clean, wantEntry.Type)
	}
	if err := validateSymlinkTarget(clean, hdr.Linkname); err != nil {
		return fmt.Errorf("program bundle symlink %q: %w", clean, err)
	}
	if hdr.Linkname != wantEntry.Target {
		return fmt.Errorf("program bundle symlink %q points to %q, want %q", clean, hdr.Linkname, wantEntry.Target)
	}
	dst := filepath.Join(staging, filepath.FromSlash(clean))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // G301: parent directories inside staging dir.
		return wrapReadOnlyErr(err)
	}
	if err := os.Symlink(hdr.Linkname, dst); err != nil {
		return wrapReadOnlyErr(fmt.Errorf("create symlink %s: %w", clean, err))
	}
	seen[clean] = struct{}{}
	return nil
}

func unpackManifestEntry(staging string, hdr *tar.Header, tr io.Reader, want *Manifest) error {
	if hdr.Size <= 0 {
		return fmt.Errorf("program bundle archive contains empty file %q (refused for image packer compatibility)", ManifestFileName)
	}
	data, err := io.ReadAll(io.LimitReader(tr, 4<<20))
	if err != nil {
		return fmt.Errorf("read %s during unpack: %w", ManifestFileName, err)
	}
	parsed, err := ParseManifest(data)
	if err != nil {
		return err
	}
	if err := verifyManifestMatch(parsed, want); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(parsed, "", "  ")
	if err != nil {
		return err
	}
	_ = encoded
	dst := filepath.Join(staging, ManifestFileName)
	if err := writeAndSyncFile(dst, data, 0o644); err != nil {
		return err
	}
	return nil
}

func unpackRegularEntry(
	staging, clean string,
	hdr *tar.Header,
	tr io.Reader,
	expected map[string]ManifestFile,
	seen map[string]struct{},
) (uint64, error) {
	if hdr.Size <= 0 {
		return 0, fmt.Errorf("program bundle archive contains empty file %q (refused for image packer compatibility)", clean)
	}
	if _, dup := seen[clean]; dup {
		return 0, fmt.Errorf("program bundle archive has duplicate path %q", clean)
	}
	wantEntry, ok := expected[clean]
	if !ok {
		return 0, fmt.Errorf("program bundle archive contains unlisted entry %q", clean)
	}
	if wantEntry.Type != EntryTypeFile {
		return 0, fmt.Errorf("program bundle entry %q is file, manifest expects %q", clean, wantEntry.Type)
	}
	if hdr.Size != wantEntry.Size {
		return 0, fmt.Errorf("program bundle file %q size %d disagrees with manifest size %d", clean, hdr.Size, wantEntry.Size)
	}

	dst := filepath.Join(staging, filepath.FromSlash(clean))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // G301: parent directories inside staging dir.
		return 0, wrapReadOnlyErr(err)
	}
	mode := os.FileMode(wantEntry.Mode & permMask)
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode) //nolint:gosec // G304: verified path under staging root.
	if err != nil {
		return 0, wrapReadOnlyErr(fmt.Errorf("create %s: %w", clean, err))
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), tr)
	if copyErr != nil {
		_ = f.Close()
		return 0, fmt.Errorf("write %s: %w", clean, copyErr)
	}
	if chmodErr := f.Chmod(mode); chmodErr != nil {
		_ = f.Close()
		return 0, fmt.Errorf("chmod %s: %w", clean, chmodErr)
	}
	if syncErr := f.Sync(); syncErr != nil {
		_ = f.Close()
		return 0, fmt.Errorf("sync %s: %w", clean, syncErr)
	}
	if closeErr := f.Close(); closeErr != nil {
		return 0, fmt.Errorf("close %s: %w", clean, closeErr)
	}
	if n != wantEntry.Size {
		return 0, fmt.Errorf("program bundle file %q wrote %d bytes, want %d", clean, n, wantEntry.Size)
	}
	gotSum := hex.EncodeToString(h.Sum(nil))
	if gotSum != wantEntry.SHA256 {
		return 0, fmt.Errorf("program bundle file %q digest %s, want %s", clean, gotSum, wantEntry.SHA256)
	}
	seen[clean] = struct{}{}
	return uint64(n), nil
}

func writeAndSyncFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode) //nolint:gosec // G304: fixed manifest path inside staging dir.
	if err != nil {
		return wrapReadOnlyErr(fmt.Errorf("create %s: %w", path, err))
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return wrapReadOnlyErr(err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func swapRuntimeDir(parent, staging, dest string, onStep func(string) error) error {
	var backup string
	if _, err := os.Lstat(dest); err == nil {
		backupDir, mkErr := os.MkdirTemp(parent, oldPrefix+"*")
		if mkErr != nil {
			return fmt.Errorf("reserve backup path in %s: %w", parent, mkErr)
		}
		_ = os.RemoveAll(backupDir)
		if renErr := os.Rename(dest, backupDir); renErr != nil {
			return fmt.Errorf("move previous runtime %s: %w", dest, renErr)
		}
		backup = backupDir
		if err := callUnpackHook(onStep, "after-move-old"); err != nil {
			_ = os.Rename(backup, dest)
			return err
		}
	}

	if err := os.Rename(staging, dest); err != nil {
		if backup != "" {
			_ = os.Rename(backup, dest)
		}
		return fmt.Errorf("activate runtime directory %s: %w", dest, err)
	}
	_ = syncDir(parent)
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return callUnpackHook(onStep, "after-rename")
}

func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // G304: sync verified staging/parent dir.
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func callUnpackHook(onStep func(string) error, step string) error {
	if onStep == nil {
		return nil
	}
	return onStep(step)
}
