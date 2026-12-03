//go:build ze_distro

// Design: docs/architecture/appliance/self-update.md -- release archive unpacking, verification, and staging
// Related: selfupdate.go -- selfUpdater orchestration, download, maintenance window, and restart

package system

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	archiveTempPrefix = ".update-archive-"
	stagingDirPrefix  = ".staging-"

	maxArchiveEntries       = 4096
	maxArchiveUnpackedBytes = downloadMaxBytes * 2
	verifyBinaryTimeout     = 10 * time.Second

	envPrefixZeVersion = "ZE_VERSION="

	tarSetuidBit = 0o4000
	tarSetgidBit = 0o2000

	archiveFixRebuilt = "verify the release archive on the update server and re-sign it with ze appliance sign binary <archive> version <v>"
)

type archiveMemberKind uint8

const (
	archiveMemberReject archiveMemberKind = iota
	archiveMemberSkip
	archiveMemberVersionDir
	archiveMemberVersionFile
)

// stageVersionDirectory unpacks the verified release archive at archivePath
// into a dot-prefixed staging directory inside the Ze home, asks the unpacked
// ze binary for its release, and atomically renames the staging directory to
// <zeHome>/<expectedRelease>. Any failure removes the staging directory before
// returning, leaving the running version untouched.
func (su *selfUpdater) stageVersionDirectory(ctx context.Context, archivePath, expectedRelease string) (string, error) {
	if !version.IsValidRelease(expectedRelease) {
		var problem textbuf.Buffer
		problem.Str("signed update statement carries invalid release name ").Str(expectedRelease)
		return "", opererr.New(
			problem.String(),
			"version directory names must satisfy Ze's YY.MM.DD or YY.MM.DD.N release grammar",
			archiveFixRebuilt,
		)
	}

	zeHome, _, err := su.resolveLayout()
	if err != nil {
		return "", err
	}

	destDir := filepath.Join(zeHome, expectedRelease)
	if _, statErr := os.Lstat(destDir); statErr == nil {
		var problem textbuf.Buffer
		problem.Str("release directory ").Str(destDir).Str(" already exists")
		return "", opererr.New(
			problem.String(),
			"self-update installs new releases beside existing ones and never overwrites an installed version directory",
			"ze show version list",
		)
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		if isUnwritableError(statErr) {
			return "", zeHomeUnwritableError(zeHome, statErr)
		}
		var problem textbuf.Buffer
		problem.Str("cannot inspect target release directory ").Str(destDir)
		return "", opererr.Wrap(
			statErr,
			problem.String(),
			"Ze must check whether the target version directory already exists before staging",
			"ze doctor",
		)
	}

	stagingDir, err := os.MkdirTemp(zeHome, stagingDirPrefix+expectedRelease+"-")
	if err != nil {
		if isUnwritableError(err) {
			return "", zeHomeUnwritableError(zeHome, err)
		}
		var problem textbuf.Buffer
		problem.Str("cannot create staging directory in ").Str(zeHome)
		return "", opererr.Wrap(
			err,
			problem.String(),
			"self-update stages new releases in a dot-prefixed directory inside the Ze home before atomic rename",
			"ze doctor",
		)
	}

	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(stagingDir) //nolint:errcheck // best-effort cleanup on refused or failed staging
		}
	}()

	if chmodErr := os.Chmod(stagingDir, 0o755); chmodErr != nil { //nolint:gosec // G302: version directory must be world-readable/executable (0755) for launcher and non-root operators (AC-13, AC-54)
		var problem textbuf.Buffer
		problem.Str("cannot set permissions on staging directory ").Str(stagingDir)
		return "", opererr.Wrap(
			chmodErr,
			problem.String(),
			"version directories must be readable and executable without group or other write bits",
			"ze doctor",
		)
	}

	if err := extractReleaseArchive(archivePath, stagingDir, expectedRelease); err != nil {
		return "", err
	}

	stagedBin := filepath.Join(stagingDir, installlayout.BinaryName)
	if err := validateStagedBinaryFile(stagedBin, expectedRelease); err != nil {
		return "", err
	}

	verifyFn := su.verifyBinaryFunc
	if verifyFn == nil {
		verifyFn = defaultVerifyStagedBinary
	}
	if err := verifyFn(ctx, stagedBin, expectedRelease); err != nil {
		return "", err
	}

	if err := os.Rename(stagingDir, destDir); err != nil {
		if errors.Is(err, syscall.EXDEV) {
			return "", opererr.Wrap(
				err,
				"staging directory and Ze home are on different filesystems",
				"atomic version directory installation requires both paths on one filesystem",
				"ze doctor",
			)
		}
		if isUnwritableError(err) {
			return "", zeHomeUnwritableError(zeHome, err)
		}
		var problem textbuf.Buffer
		problem.Str("cannot publish staged release directory ").Str(destDir)
		return "", opererr.Wrap(
			err,
			problem.String(),
			"the final rename from staging to the release name failed",
			"ze doctor",
		)
	}

	committed = true
	syncDir(zeHome)
	os.Remove(archivePath) //nolint:errcheck // best-effort cleanup of held archive after atomic publication
	return destDir, nil
}

// extractReleaseArchive reads the gzip-compressed tar archive at archivePath
// and unpacks only members inside the expectedRelease version directory into
// stagingDir. The launcher member (usr/local/bin/ze or bin/ze) is skipped and
// never written by the daemon. Any path traversal, disallowed path, symlink,
// hardlink, device node, FIFO, or setuid/setgid bit is refused.
func extractReleaseArchive(archivePath, stagingDir, expectedRelease string) error {
	f, err := os.Open(archivePath) //nolint:gosec // G304: archivePath is a verified temp file created by selfUpdater
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot open downloaded release archive "+archivePath,
			"Ze must read the verified release archive to unpack the version directory",
			"update system firmware apply",
		)
	}
	defer f.Close() //nolint:errcheck // read-only archive handle

	gz, err := gzip.NewReader(f)
	if err != nil {
		return opererr.Wrap(
			err,
			"downloaded update is not a valid gzip release archive",
			"self-update expects a signed release .tar.gz archive",
			archiveFixRebuilt,
		)
	}
	defer gz.Close() //nolint:errcheck // read-only gzip stream

	tr := tar.NewReader(gz)
	remaining := int64(maxArchiveUnpackedBytes)
	entryCount := 0

	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			return nil
		}
		if nextErr != nil {
			return opererr.Wrap(
				nextErr,
				"corrupt tar header in release archive",
				"Ze refused to unpack a malformed release archive",
				archiveFixRebuilt,
			)
		}

		entryCount++
		if entryCount > maxArchiveEntries {
			var problem textbuf.Buffer
			problem.Str("release archive exceeds maximum entry limit of ").Int(maxArchiveEntries)
			return opererr.New(
				problem.String(),
				"Ze bounds archive entry count to refuse archive bombs",
				archiveFixRebuilt,
			)
		}

		if err := extractArchiveEntry(tr, hdr, stagingDir, expectedRelease, &remaining); err != nil {
			return err
		}
	}
}

func extractArchiveEntry(tr *tar.Reader, hdr *tar.Header, stagingDir, expectedRelease string, remaining *int64) error {
	if err := validateArchiveEntryMode(hdr); err != nil {
		return err
	}

	switch hdr.Typeflag {
	case tar.TypeXGlobalHeader:
		return nil
	case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
		var problem textbuf.Buffer
		problem.Str("release archive contains disallowed special file ").Str(hdr.Name)
		return opererr.New(
			problem.String(),
			"device nodes and FIFOs are forbidden in Ze release archives",
			archiveFixRebuilt,
		)
	case tar.TypeSymlink, tar.TypeLink:
		var problem textbuf.Buffer
		problem.Str("release archive contains disallowed link ").Str(hdr.Name).Str(" -> ").Str(hdr.Linkname)
		return opererr.New(
			problem.String(),
			"symbolic links and hard links are forbidden in Ze release archives",
			archiveFixRebuilt,
		)
	case tar.TypeDir:
		kind, relPath, err := classifyArchiveMember(hdr.Name, expectedRelease, true)
		if err != nil {
			return err
		}
		if kind == archiveMemberSkip {
			return nil
		}
		if relPath == "" {
			return nil
		}
		dstDir, err := safeJoinStaging(stagingDir, relPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(dstDir, 0o755); err != nil { //nolint:gosec // G301: version subdirectories must be world-readable/executable (0755) for launcher and non-root operators (AC-13, AC-54)
			var problem textbuf.Buffer
			problem.Str("cannot create staged directory ").Str(relPath)
			return opererr.Wrap(err, problem.String(), "failed to unpack directory inside staging dir", "ze doctor")
		}
		return nil
	case tar.TypeReg:
		kind, relPath, err := classifyArchiveMember(hdr.Name, expectedRelease, false)
		if err != nil {
			return err
		}
		if kind == archiveMemberSkip {
			return nil
		}
		dstPath, err := safeJoinStaging(stagingDir, relPath)
		if err != nil {
			return err
		}
		return writeArchiveFile(tr, hdr, dstPath, remaining)
	default:
		var problem textbuf.Buffer
		problem.Str("release archive contains unsupported entry type for ").Str(hdr.Name)
		return opererr.New(
			problem.String(),
			"Ze release archives may contain only regular files and directories",
			archiveFixRebuilt,
		)
	}
}

func validateArchiveEntryMode(hdr *tar.Header) error {
	if hdr.Mode&tarSetuidBit != 0 {
		var problem textbuf.Buffer
		problem.Str("release archive member ").Str(hdr.Name).Str(" carries setuid mode bit")
		return opererr.New(
			problem.String(),
			"setuid and setgid bits are forbidden in Ze release archives",
			archiveFixRebuilt,
		)
	}
	if hdr.Mode&tarSetgidBit != 0 {
		var problem textbuf.Buffer
		problem.Str("release archive member ").Str(hdr.Name).Str(" carries setgid mode bit")
		return opererr.New(
			problem.String(),
			"setuid and setgid bits are forbidden in Ze release archives",
			archiveFixRebuilt,
		)
	}
	fiMode := hdr.FileInfo().Mode()
	if fiMode&fs.ModeSetuid != 0 {
		var problem textbuf.Buffer
		problem.Str("release archive member ").Str(hdr.Name).Str(" carries setuid mode bit")
		return opererr.New(
			problem.String(),
			"setuid and setgid bits are forbidden in Ze release archives",
			archiveFixRebuilt,
		)
	}
	if fiMode&fs.ModeSetgid != 0 {
		var problem textbuf.Buffer
		problem.Str("release archive member ").Str(hdr.Name).Str(" carries setgid mode bit")
		return opererr.New(
			problem.String(),
			"setuid and setgid bits are forbidden in Ze release archives",
			archiveFixRebuilt,
		)
	}
	return nil
}

func classifyArchiveMember(rawName, expectedRelease string, isDir bool) (archiveMemberKind, string, error) {
	if rawName == "" {
		return archiveMemberReject, "", opererr.New(
			"release archive contains an empty member name",
			"every archive member must carry an explicit relative path inside the release layout",
			archiveFixRebuilt,
		)
	}
	if strings.ContainsRune(rawName, '\x00') {
		return archiveMemberReject, "", disallowedMemberError(rawName, "member path contains a NUL byte")
	}
	if strings.HasPrefix(rawName, "/") {
		return archiveMemberReject, "", disallowedMemberError(rawName, "absolute member paths are forbidden")
	}
	if strings.ContainsRune(rawName, '\\') {
		return archiveMemberReject, "", disallowedMemberError(rawName, "backslash path separators are forbidden")
	}

	trimmed := strings.TrimSuffix(rawName, "/")
	if trimmed == "" {
		return archiveMemberReject, "", disallowedMemberError(rawName, "root directory entries are forbidden")
	}
	for seg := range strings.SplitSeq(trimmed, "/") {
		if seg == "" {
			return archiveMemberReject, "", disallowedMemberError(rawName, "empty path segments are forbidden")
		}
		if seg == "." {
			return archiveMemberReject, "", disallowedMemberError(rawName, "dot path segments are forbidden")
		}
		if seg == ".." {
			return archiveMemberReject, "", disallowedMemberError(rawName, "path traversal outside the version directory is forbidden")
		}
	}

	usrRelDir := "usr/local/lib/ze/" + expectedRelease
	bareRelDir := "lib/ze/" + expectedRelease

	if isDir {
		switch trimmed {
		case "usr", "usr/local", "usr/local/bin", "usr/local/lib", "usr/local/lib/ze",
			"bin", "lib", "lib/ze", usrRelDir, bareRelDir:
			return archiveMemberSkip, "", nil
		}
		if rel, ok := strings.CutPrefix(trimmed, usrRelDir+"/"); ok {
			return archiveMemberVersionDir, rel, nil
		}
		if rel, ok := strings.CutPrefix(trimmed, bareRelDir+"/"); ok {
			return archiveMemberVersionDir, rel, nil
		}
		return archiveMemberReject, "", disallowedMemberError(rawName, "directory lies outside the version directory "+usrRelDir)
	}

	// The archive's launcher member is skipped and never written by the daemon (Q-6 (a), AC-55).
	if trimmed == "usr/local/bin/ze" {
		return archiveMemberSkip, "", nil
	}
	if trimmed == "bin/ze" {
		return archiveMemberSkip, "", nil
	}

	if rel, ok := strings.CutPrefix(trimmed, usrRelDir+"/"); ok {
		return archiveMemberVersionFile, rel, nil
	}
	if rel, ok := strings.CutPrefix(trimmed, bareRelDir+"/"); ok {
		return archiveMemberVersionFile, rel, nil
	}
	return archiveMemberReject, "", disallowedMemberError(rawName, "member lies outside the version directory "+usrRelDir)
}

func disallowedMemberError(name, why string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("release archive contains disallowed member ").Str(name)
	return opererr.New(problem.String(), why, archiveFixRebuilt)
}

func safeJoinStaging(stagingDir, relPath string) (string, error) {
	dst := filepath.Join(stagingDir, filepath.FromSlash(relPath))
	prefix := stagingDir + string(filepath.Separator)
	if !strings.HasPrefix(dst, prefix) {
		return "", disallowedMemberError(relPath, "resolved path escapes the staging directory")
	}
	return dst, nil
}

func writeArchiveFile(tr *tar.Reader, hdr *tar.Header, dstPath string, remaining *int64) error {
	if hdr.Size < 0 {
		return disallowedMemberError(hdr.Name, "negative file size in archive header")
	}
	if hdr.Size > *remaining {
		var problem textbuf.Buffer
		problem.Str("release archive unpacked size exceeds limit at ").Str(hdr.Name)
		return opererr.New(
			problem.String(),
			"Ze bounds unpacked archive size to refuse decompression bombs",
			archiveFixRebuilt,
		)
	}

	parent := filepath.Dir(dstPath)
	if err := os.MkdirAll(parent, 0o755); err != nil { //nolint:gosec // G301: version subdirectories must be world-readable/executable (0755) for launcher and non-root operators (AC-13, AC-54)
		var problem textbuf.Buffer
		problem.Str("cannot create parent directory for ").Str(hdr.Name)
		return opererr.Wrap(err, problem.String(), "failed to prepare staging directory", "ze doctor")
	}

	// Strip group/other write bits so unpacked files always satisfy Q-4 / AC-49.
	mode := fs.FileMode(hdr.Mode).Perm() &^ 0o022
	if mode&0o400 == 0 {
		mode |= 0o400
	}

	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) //nolint:gosec // G304: dstPath is validated within stagingDir
	if err != nil {
		var problem textbuf.Buffer
		problem.Str("cannot create staged file ").Str(hdr.Name)
		return opererr.Wrap(err, problem.String(), "duplicate or unwritable entry inside staging directory", archiveFixRebuilt)
	}

	written, copyErr := io.Copy(f, io.LimitReader(tr, *remaining+1))
	if copyErr != nil {
		f.Close() //nolint:errcheck // best-effort close on copy failure
		var problem textbuf.Buffer
		problem.Str("failed unpacking ").Str(hdr.Name)
		return opererr.Wrap(copyErr, problem.String(), "could not unpack archive member to disk", "ze doctor")
	}
	if written > *remaining {
		f.Close() //nolint:errcheck // best-effort close on size overflow
		var problem textbuf.Buffer
		problem.Str("release archive unpacked size exceeds limit at ").Str(hdr.Name)
		return opererr.New(
			problem.String(),
			"Ze bounds unpacked archive size to refuse decompression bombs",
			archiveFixRebuilt,
		)
	}
	*remaining -= written

	if syncErr := f.Sync(); syncErr != nil {
		f.Close() //nolint:errcheck // best-effort close on sync failure
		var problem textbuf.Buffer
		problem.Str("failed syncing staged file ").Str(hdr.Name)
		return opererr.Wrap(syncErr, problem.String(), "durable staging requires syncing unpacked files before rename", "ze doctor")
	}
	if closeErr := f.Close(); closeErr != nil {
		var problem textbuf.Buffer
		problem.Str("failed closing staged file ").Str(hdr.Name)
		return opererr.Wrap(closeErr, problem.String(), "could not finalize staged file", "ze doctor")
	}
	return nil
}

func validateStagedBinaryFile(stagedBin, expectedRelease string) error {
	info, err := os.Lstat(stagedBin)
	if err != nil {
		var problem textbuf.Buffer
		problem.Str("release archive for ").Str(expectedRelease).Str(" does not contain an executable ze binary")
		return opererr.Wrap(
			err,
			problem.String(),
			"every release archive must unpack usr/local/lib/ze/<release>/ze",
			archiveFixRebuilt,
		)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return disallowedMemberError(installlayout.BinaryName, "staged ze binary must be a regular file, not a symlink")
	}
	if !info.Mode().IsRegular() {
		return disallowedMemberError(installlayout.BinaryName, "staged ze binary must be a regular file")
	}
	if info.Mode().Perm()&0o111 == 0 {
		var problem textbuf.Buffer
		problem.Str("staged ze binary for ").Str(expectedRelease).Str(" is not executable")
		return opererr.New(
			problem.String(),
			"the launcher requires an executable ze binary inside the version directory",
			archiveFixRebuilt,
		)
	}
	return nil
}

// defaultVerifyStagedBinary runs `<stagingDir>/ze version` and checks that the
// unpacked binary reports expectedRelease.
func defaultVerifyStagedBinary(ctx context.Context, binPath, expectedRelease string) error {
	runCtx, cancel := context.WithTimeout(ctx, verifyBinaryTimeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, binPath, "version") //nolint:gosec // G204: binPath is the verified staged binary inside stagingDir
	cmd.Env = envWithoutVersion(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		var problem textbuf.Buffer
		problem.Str("staged ze binary for ").Str(expectedRelease).Str(" failed version self-check")
		return opererr.Wrap(
			err,
			problem.String(),
			"Ze runs `<staging>/ze version` before publishing the version directory so a broken or incompatible binary is never activated",
			archiveFixRebuilt,
		)
	}

	got, ok := parseBinaryVersionOutput(string(out))
	if !ok {
		var problem textbuf.Buffer
		problem.Str("staged ze binary printed unrecognized version output: ").Str(strings.TrimSpace(string(out)))
		return opererr.New(
			problem.String(),
			"expected `ze <release> ...` from `<staging>/ze version`",
			archiveFixRebuilt,
		)
	}
	if got != expectedRelease {
		var problem textbuf.Buffer
		problem.Str("staged ze binary reports version ").Str(got).Str(", expected ").Str(expectedRelease)
		return opererr.New(
			problem.String(),
			"the unpacked binary's release must match the signed update statement before publishing",
			archiveFixRebuilt,
		)
	}
	return nil
}

// parseBinaryVersionOutput extracts the release token from `ze version` output
// ("ze 26.05.20 (built ...)" or "ze 26.05.20 abcdef012345 (built ...)").
func parseBinaryVersionOutput(output string) (string, bool) {
	line := strings.TrimSpace(output)
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", false
	}
	if fields[0] != installlayout.BinaryName {
		return "", false
	}
	return fields[1], true
}

// envWithoutVersion returns a copy of environ with every ZE_VERSION= entry
// removed so restarting through the launcher selects the latest installed release.
func envWithoutVersion(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		if strings.HasPrefix(entry, envPrefixZeVersion) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func isUnwritableError(err error) bool {
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	if errors.Is(err, syscall.EROFS) {
		return true
	}
	if errors.Is(err, syscall.EACCES) {
		return true
	}
	if errors.Is(err, syscall.EPERM) {
		return true
	}
	return false
}

func zeHomeUnwritableError(zeHome string, cause error) *opererr.Error {
	_, owner, zeUserExists, _ := probeZeHomeWritable(zeHome)
	if owner == "" {
		owner = unknownLabel
	}
	var problem textbuf.Buffer
	problem.Str("Ze home ").Str(zeHome).Str(" (owned by ").Str(owner).Str(") is not writable for automatic updates")
	var why textbuf.Buffer
	why.Str("self-update installs new release directories inside the Ze home; hand ownership to the service user with ").
		Str(fixInstallSystemd).Str(" or inspect with ze doctor")
	fix := fixInstallSystemd
	if zeUserExists {
		fix = "sudo chown -R ze:ze " + zeHome
	}
	if cause != nil {
		return opererr.Wrap(cause, problem.String(), why.String(), fix)
	}
	return opererr.New(problem.String(), why.String(), fix)
}

func syncDir(dir string) {
	d, err := os.Open(dir) //nolint:gosec // G304: dir is the resolved Ze home
	if err != nil {
		return
	}
	d.Sync()  //nolint:errcheck // best-effort parent directory sync after rename
	d.Close() //nolint:errcheck // best-effort close of directory handle
}
