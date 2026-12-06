// Design: docs/architecture/appliance/release-build.md -- deterministic release archives.
// Related: build.go -- invokes WriteArchive for every built target binary.
package buildrelease

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	archivePrefix      = "usr/local/"
	archiveLauncherRel = archivePrefix + installlayout.LauncherRelPath
	archiveHomePrefix  = archivePrefix + installlayout.HomeRelPath + "/"
	archiveRootOwner   = "root"
	archiveFileMode    = 0o644
	archiveExecMode    = 0o755
	gzipOSUnknown      = 255
)

// ArchiveInput supplies the files assembled into a deterministic release archive.
type ArchiveInput struct {
	Tag        string
	Target     Target
	BinaryPath string
	License    []byte
	Readme     []byte
	Launcher   []byte
	CommitTime time.Time
}

// ArchiveName returns the canonical release archive filename
// ("ze_<T>_<os>_<arch>.<format>") for tag and target.
func ArchiveName(tag string, target Target) string {
	var tb textbuf.Buffer
	return tb.Str("ze_").Str(tag).Byte('_').Str(target.OS).Byte('_').Str(target.Arch).
		Byte('.').Str(target.ArchiveFormat).String()
}

// WriteArchive dispatches archive assembly according to input.Target.ArchiveFormat.
func WriteArchive(destPath string, input *ArchiveInput) error {
	switch input.Target.ArchiveFormat {
	case archiveTarGz:
		return WriteTarGzArchive(destPath, input)
	case archiveZip:
		return WriteZipArchive(destPath, input)
	default:
		return opererr.New(
			"unsupported archive format "+input.Target.ArchiveFormat+" for target "+input.Target.Pair(),
			"Release archives support only tar.gz and zip formats.",
			targetsCommand,
		)
	}
}

type tarMember struct {
	name     string
	mode     int64
	body     []byte
	filePath string
}

// WriteTarGzArchive writes a byte-reproducible .tar.gz archive for Linux and
// macOS (AC-12, AC-13, AC-56, Q-10(a)). Members are regular files only (no
// directory headers), in fixed order with the version binary last:
//  1. usr/local/bin/ze (0755)
//  2. usr/local/lib/ze/<T>/LICENSE (0644)
//  3. usr/local/lib/ze/<T>/README.md (0644)
//  4. usr/local/lib/ze/<T>/ze (0755)
func WriteTarGzArchive(destPath string, input *ArchiveInput) error {
	if err := validateArchiveInput(input); err != nil {
		return err
	}
	if len(input.Launcher) == 0 {
		return opererr.New(
			"release archive launcher script is empty",
			"Every Unix release archive must include the POSIX launcher script at usr/local/bin/ze.",
			"verify internal/core/installlayout/launcher.sh is embedded",
		)
	}

	var versionPrefix textbuf.Buffer
	versionPrefix.Str(archiveHomePrefix).Str(input.Tag).Byte('/')
	prefix := versionPrefix.String()

	members := []tarMember{
		{name: archiveLauncherRel, mode: archiveExecMode, body: input.Launcher},
		{name: prefix + "LICENSE", mode: archiveFileMode, body: input.License},
		{name: prefix + "README.md", mode: archiveFileMode, body: input.Readme},
		{name: prefix + installlayout.BinaryName, mode: archiveExecMode, filePath: input.BinaryPath},
	}
	for i := range members {
		if err := validateUnixArchiveMemberPath(members[i].name); err != nil {
			return err
		}
	}

	modTime := input.CommitTime.UTC().Truncate(time.Second)
	return writeFileAtomically(destPath, func(w io.Writer) error {
		gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
		if err != nil {
			return err
		}
		gz.Header.ModTime = time.Time{}
		gz.Header.OS = gzipOSUnknown
		gz.Header.Name = ""
		gz.Header.Comment = ""

		tw := tar.NewWriter(gz)
		for i := range members {
			if err := writeTarMember(tw, &members[i], modTime); err != nil {
				return err
			}
		}
		if err := tw.Close(); err != nil {
			return err
		}
		return gz.Close()
	})
}

func writeTarMember(tw *tar.Writer, member *tarMember, modTime time.Time) error {
	if member.filePath == "" {
		hdr := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     member.name,
			Mode:     member.mode,
			Size:     int64(len(member.body)),
			Uid:      0,
			Gid:      0,
			Uname:    archiveRootOwner,
			Gname:    archiveRootOwner,
			ModTime:  modTime,
			Format:   tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(member.body)
		return err
	}

	file, err := os.Open(member.filePath) //nolint:gosec // release build owns the staged binary path
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // read-only binary input

	info, err := file.Stat()
	if err != nil {
		return err
	}
	hdr := &tar.Header{
		Typeflag: tar.TypeReg,
		Name:     member.name,
		Mode:     member.mode,
		Size:     info.Size(),
		Uid:      0,
		Gid:      0,
		Uname:    archiveRootOwner,
		Gname:    archiveRootOwner,
		ModTime:  modTime,
		Format:   tar.FormatUSTAR,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.Copy(tw, file)
	return err
}

// WriteZipArchive writes a byte-reproducible .zip archive for Windows targets
// with deterministic timestamps, explicit modes, no vpp/ entries, and the
// binary last.
func WriteZipArchive(destPath string, input *ArchiveInput) error {
	if err := validateArchiveInput(input); err != nil {
		return err
	}

	members := []tarMember{
		{name: "LICENSE", mode: archiveFileMode, body: input.License},
		{name: "README.md", mode: archiveFileMode, body: input.Readme},
		{name: "ze.exe", mode: archiveExecMode, filePath: input.BinaryPath},
	}
	for i := range members {
		if err := validateRelativeMemberPath(members[i].name); err != nil {
			return err
		}
	}

	// DOS timestamps inside zip headers have 2-second precision.
	modTime := input.CommitTime.UTC().Truncate(2 * time.Second)
	return writeFileAtomically(destPath, func(w io.Writer) error {
		zw := zip.NewWriter(w)
		for i := range members {
			if err := writeZipMember(zw, &members[i], modTime); err != nil {
				return err
			}
		}
		return zw.Close()
	})
}

func writeZipMember(zw *zip.Writer, member *tarMember, modTime time.Time) error {
	hdr := &zip.FileHeader{
		Name:     member.name,
		Method:   zip.Deflate,
		Modified: modTime,
	}
	hdr.SetMode(fs.FileMode(member.mode)) //nolint:gosec // mode is a constant 0644 or 0755

	entryWriter, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	if member.filePath == "" {
		_, err = entryWriter.Write(member.body)
		return err
	}

	file, err := os.Open(member.filePath) //nolint:gosec // release build owns the staged binary path
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // read-only binary input
	_, err = io.Copy(entryWriter, file)
	return err
}

func validateArchiveInput(input *ArchiveInput) error {
	if input == nil {
		return opererr.New(
			"release archive input is nil",
			"Archive creation requires tag, target, binary, and metadata inputs.",
			targetsCommand,
		)
	}
	if _, err := version.ParseRelease(input.Tag); err != nil {
		return err
	}
	if input.BinaryPath == "" {
		return opererr.New(
			"release archive binary path is empty",
			"Every release archive must carry the built ze executable.",
			targetsCommand,
		)
	}
	if len(input.License) == 0 {
		return opererr.New(
			"release archive LICENSE content is empty",
			"Every release archive must include the repository LICENSE file.",
			"verify LICENSE exists in the tagged commit",
		)
	}
	if len(input.Readme) == 0 {
		return opererr.New(
			"release archive README.md content is empty",
			"Every release archive must include the repository README.md file.",
			"verify README.md exists in the tagged commit",
		)
	}
	if input.CommitTime.IsZero() {
		return opererr.New(
			"release archive commit timestamp is zero",
			"Deterministic release archives require the tagged commit's UTC timestamp.",
			"git show -s --format=%cI "+input.Tag+"^{commit}",
		)
	}
	return nil
}

func validateUnixArchiveMemberPath(name string) error {
	if err := validateRelativeMemberPath(name); err != nil {
		return err
	}
	if !strings.HasPrefix(name, archivePrefix) {
		return opererr.New(
			"archive member "+name+" lies outside "+archivePrefix,
			"Release tarball members must stay under usr/local/.",
			targetsCommand,
		)
	}
	return nil
}

func validateRelativeMemberPath(name string) error {
	if name == "" {
		return opererr.New(
			"archive member path is empty",
			"Every archive member must have a non-empty relative path.",
			targetsCommand,
		)
	}
	if strings.HasPrefix(name, "/") {
		return opererr.New(
			"archive member "+name+" starts with a leading slash",
			"Release archive paths must be relative so tar -C / extracts cleanly without warnings.",
			targetsCommand,
		)
	}
	for segment := range strings.SplitSeq(name, "/") {
		if segment == ".." {
			return opererr.New(
				"archive member "+name+" contains parent traversal '..'",
				"Release archives must not contain path traversal segments.",
				targetsCommand,
			)
		}
		if segment == "vpp" {
			return opererr.New(
				"archive member "+name+" contains forbidden vpp/ path",
				"First-release archives must not carry VPP binaries or directories (AC-56).",
				targetsCommand,
			)
		}
	}
	return nil
}

// writeFileAtomically publishes a regular file via a private staging file in
// the destination directory, syncing, applying mode 0644 independent of
// process umask, and renaming atomically into destPath.
func writeFileAtomically(destPath string, writeFn func(io.Writer) error) (err error) {
	dir := filepath.Dir(destPath)
	if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil { //nolint:gosec // release output directory must be traversable
		return mkErr
	}
	stage, err := os.CreateTemp(dir, ".release-stage-*")
	if err != nil {
		return err
	}
	stagePath := stage.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = stage.Close()        //nolint:errcheck // best-effort cleanup on failure
			_ = os.Remove(stagePath) //nolint:errcheck // best-effort cleanup on failure
		}
	}()

	if err := writeFn(stage); err != nil {
		return err
	}
	if err := stage.Sync(); err != nil {
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	if err := os.Chmod(stagePath, archiveFileMode); err != nil { //nolint:gosec // G302: a published release archive is world-readable by design
		return err
	}
	if err := os.Rename(stagePath, destPath); err != nil {
		return err
	}
	renamed = true
	return nil
}
