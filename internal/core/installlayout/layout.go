// Design: docs/architecture/appliance/release-build.md -- versioned install layout and launcher

// Package installlayout is the single declaration of Ze's versioned install
// layout: the launcher script at <prefix>/bin/ze, the Ze home at
// <prefix>/lib/ze/, one directory per CalVer release (<prefix>/lib/ze/<release>/ze),
// and the optional package-manager marker at <prefix>/share/ze/install-method.
//
// This package is a core leaf library. It imports only the standard library
// and internal/core/* packages so the path resolver, local plugin, systemd
// plugin, update backend, and release tooling all share one declaration.
package installlayout

import (
	_ "embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	// EnvVersion is the Ze env key (ZE_VERSION) that selects an installed
	// release through the launcher and propagates that selection to child
	// processes.
	EnvVersion = "ze.version"

	// LauncherRelPath is the path of the POSIX sh launcher relative to an
	// installation prefix.
	LauncherRelPath = "bin/ze"

	// HomeRelPath is the path of the Ze home holding version directories
	// relative to an installation prefix.
	HomeRelPath = "lib/ze"

	// InstallMethodRelPath is the path of the package-manager marker file
	// relative to an installation prefix.
	InstallMethodRelPath = "share/ze/install-method"

	// BinaryName is the executable name inside each version directory and at
	// the launcher path.
	BinaryName = "ze"

	// InstallMethodDeb identifies a Debian package install.
	InstallMethodDeb = "deb"

	// InstallMethodRPM identifies an RPM package install.
	InstallMethodRPM = "rpm"

	// InstallMethodHomebrew identifies a Homebrew formula install.
	InstallMethodHomebrew = "homebrew"

	binDirName = "bin"
	libDirName = "lib"

	defaultInstallFix = "sudo tar -C / -xzf ze_<release>_linux_<arch>.tar.gz"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         EnvVersion,
	Type:        env.TypeString,
	Description: "Select a specific installed Ze release through the launcher",
})

// LauncherScript holds the exact bytes of the POSIX sh launcher placed at
// <prefix>/bin/ze in every release tarball, DEB, RPM, and Homebrew keg, and
// compared against by ze doctor.
//
//go:embed launcher.sh
var LauncherScript []byte

// VersionEntry describes one valid installed Ze release under a Ze home.
type VersionEntry struct {
	Release    string
	Dir        string
	BinaryPath string
}

// ZeHome returns the Ze home directory (<prefix>/lib/ze) for prefix.
func ZeHome(prefix string) string {
	return filepath.Join(prefix, filepath.FromSlash(HomeRelPath))
}

// VersionDir returns the directory (<prefix>/lib/ze/<release>) for release
// under prefix.
func VersionDir(prefix, release string) string {
	return filepath.Join(ZeHome(prefix), release)
}

// LauncherPath returns the launcher path (<prefix>/bin/ze) for prefix.
func LauncherPath(prefix string) string {
	return filepath.Join(prefix, filepath.FromSlash(LauncherRelPath))
}

// InstallMethodPath returns the install-method marker path
// (<prefix>/share/ze/install-method) for prefix.
func InstallMethodPath(prefix string) string {
	return filepath.Join(prefix, filepath.FromSlash(InstallMethodRelPath))
}

// PrefixFromBinary recognizes a Ze binary in either the versioned install
// layout (<prefix>/lib/ze/<release>/ze, where release satisfies
// version.IsValidRelease) or the launcher path (<prefix>/bin/ze).
//
// For a versioned binary it returns (prefix, release, true). For a launcher
// path it returns (prefix, "", true). For any other path it returns ("", "", false).
func PrefixFromBinary(binaryPath string) (prefix, release string, ok bool) {
	cleaned := filepath.Clean(binaryPath)
	if filepath.Base(cleaned) != BinaryName {
		return "", "", false
	}

	dir := filepath.Dir(cleaned)
	parent := filepath.Base(dir)
	if parent == binDirName {
		return filepath.Dir(dir), "", true
	}

	if !version.IsValidRelease(parent) {
		return "", "", false
	}

	zeDir := filepath.Dir(dir)
	if filepath.Base(zeDir) != BinaryName {
		return "", "", false
	}

	libDir := filepath.Dir(zeDir)
	if filepath.Base(libDir) != libDirName {
		return "", "", false
	}

	return filepath.Dir(libDir), parent, true
}

// ListVersions returns every valid installed release in zeHome, sorted
// newest-first according to version.CompareReleases.
//
// An entry counts as a valid version only when it is a real (non-symlink)
// directory whose name satisfies version.IsValidRelease and contains a regular,
// non-symlink, executable ze binary. Dot-prefixed entries, symlinks, files,
// invalid release names, and directories without a runnable ze are ignored.
//
// If zeHome does not exist, ListVersions returns (nil, nil). Unreadable or
// non-directory zeHome paths return an operator error.
func ListVersions(zeHome string) ([]VersionEntry, error) {
	dirEntries, err := os.ReadDir(zeHome)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("cannot read Ze home ").Str(zeHome)
		return nil, opererr.Wrap(
			err,
			tb.String(),
			"Ze must scan the Ze home directory to discover installed releases",
			"check permissions on "+zeHome+" and retry",
		)
	}

	var versions []VersionEntry
	for _, entry := range dirEntries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !version.IsValidRelease(name) {
			continue
		}

		dir := filepath.Join(zeHome, name)
		realDir, dirErr := isRealDir(dir)
		if dirErr != nil {
			return nil, dirErr
		}
		if !realDir {
			continue
		}

		binPath := filepath.Join(dir, BinaryName)
		runnable, binErr := isRunnableBinary(binPath)
		if binErr != nil {
			return nil, binErr
		}
		if !runnable {
			continue
		}

		versions = append(versions, VersionEntry{
			Release:    name,
			Dir:        dir,
			BinaryPath: binPath,
		})
	}

	slices.SortFunc(versions, func(a, b VersionEntry) int {
		return version.CompareReleases(b.Release, a.Release)
	})
	return versions, nil
}

// SelectVersion mirrors the launcher's version selection rules over zeHome.
//
// When requested is non-empty, it must match an installed version in zeHome;
// otherwise SelectVersion returns an operator error naming requested, zeHome,
// the installed versions, and the command that works. When requested is empty,
// SelectVersion returns the latest installed version, or an operator error when
// no version is installed.
func SelectVersion(zeHome, requested string) (VersionEntry, error) {
	versions, err := ListVersions(zeHome)
	if err != nil {
		return VersionEntry{}, err
	}

	if requested != "" {
		for _, v := range versions {
			if v.Release == requested {
				return v, nil
			}
		}
		return VersionEntry{}, missingRequestedError(zeHome, requested, versions)
	}

	if len(versions) == 0 {
		return VersionEntry{}, noVersionInstalledError(zeHome)
	}
	return versions[0], nil
}

// InstallMethod reads the package-manager marker at
// <prefix>/share/ze/install-method.
//
// When the file does not exist, InstallMethod returns ("", nil). When present,
// its trimmed contents must be "deb", "rpm", or "homebrew"; any unreadable
// marker or unrecognized value returns an operator error.
func InstallMethod(prefix string) (string, error) {
	path := InstallMethodPath(prefix)
	data, err := os.ReadFile(path) //nolint:gosec // caller-controlled install prefix
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("cannot read install-method marker ").Str(path)
		return "", opererr.Wrap(
			err,
			tb.String(),
			"Ze requires a readable install-method marker to determine whether a package manager owns this installation",
			"check permissions on "+path+" or reinstall Ze",
		)
	}

	method := strings.TrimSpace(string(data))
	switch method {
	case InstallMethodDeb, InstallMethodRPM, InstallMethodHomebrew:
		return method, nil
	default:
		var problem textbuf.Buffer
		problem.Str("unknown install method ").Str(quoteValue(method)).Str(" in ").Str(path)
		return "", opererr.New(
			problem.String(),
			"expected deb, rpm, or homebrew in the install-method marker",
			"reinstall Ze from its package or remove the invalid marker at "+path,
		)
	}
}

func isRealDir(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, opererr.Wrap(
			err,
			"cannot inspect version directory "+path,
			"Ze must stat each release entry to reject symlinks and unreadable directories",
			"check permissions on "+path+" and retry",
		)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return false, nil
	}
	return info.Mode().IsDir(), nil
}

func isRunnableBinary(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, opererr.Wrap(
			err,
			"cannot inspect release binary "+path,
			"Ze must stat each release binary to verify it is a regular executable file",
			"check permissions on "+path+" and retry",
		)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return false, nil
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	return info.Mode().Perm()&0o111 != 0, nil
}

func missingRequestedError(zeHome, requested string, versions []VersionEntry) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("ZE_VERSION names '").Str(requested).Str("', which is not installed in ").Str(zeHome)

	if len(versions) == 0 {
		return opererr.New(
			problem.String(),
			"no Ze version is installed in "+zeHome,
			defaultInstallFix,
		)
	}

	var why textbuf.Buffer
	why.Str("installed versions: ")
	for i, v := range versions {
		if i > 0 {
			why.Str(", ")
		}
		why.Str(v.Release)
	}
	return opererr.New(
		problem.String(),
		why.String(),
		"env -u ZE_VERSION ze",
	)
}

func noVersionInstalledError(zeHome string) *opererr.Error {
	return opererr.New(
		"no Ze version is installed in "+zeHome,
		"the launcher needs at least one release directory holding an executable ze binary",
		defaultInstallFix,
	)
}

func quoteValue(s string) string {
	var tb textbuf.Buffer
	tb.Byte('\'').Str(s).Byte('\'')
	return tb.String()
}
