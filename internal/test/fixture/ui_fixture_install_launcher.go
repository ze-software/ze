// Design: docs/architecture/appliance/release-build.md -- versioned install launcher
// Related: register_install_launcher.go -- registration.

package fixture

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

// runInstallLauncherFixture stages the real embedded POSIX sh launcher
// (installlayout.LauncherScript) and either stub or real ze version directories
// under a scratch root for functional launcher and version .ci tests.
//
// Supported subcommands:
//   - setup <root> <release> [<release>...]
//   - add-version <root> <release>
//   - setup-real <root> <release> [<release>...]
//   - add-real-version <root> <release>
func runInstallLauncherFixture(_ context.Context, args []string) error {
	if len(args) < 3 {
		return opererr.New(
			"ui/install-launcher requires a subcommand, scratch root, and at least one release",
			"functional launcher tests must specify which releases to stage under the scratch root",
			"le test fixture ui/install-launcher setup . 26.11.28",
		)
	}

	action := args[0]
	root := args[1]
	releases := args[2:]

	useRealBinary := false
	switch action {
	case "setup", "add-version":
	case "setup-real", "add-real-version":
		useRealBinary = true
	default:
		return opererr.New(
			"unknown ui/install-launcher action "+action,
			"expected setup, add-version, setup-real, or add-real-version",
			"le test fixture ui/install-launcher setup . 26.11.28",
		)
	}

	prefix := filepath.Join(root, "usr", "local")
	if useRealBinary {
		zeBin, err := uiZEBinary()
		if err != nil {
			return opererr.Wrap(err, "cannot locate ze binary for real version staging", "run through ./le test functional ui so ze is built on PATH", "le test functional ui")
		}
		resolved, err := filepath.EvalSymlinks(zeBin)
		if err == nil {
			zeBin = resolved
		}
		return stageLauncherAndRealVersions(prefix, zeBin, releases)
	}
	return stageLauncherAndVersions(prefix, releases)
}

func stageLauncherAndRealVersions(prefix, zeBinary string, releases []string) error {
	launcherPath := installlayout.LauncherPath(prefix)
	if err := os.MkdirAll(filepath.Dir(launcherPath), 0o750); err != nil {
		return opererr.Wrap(err, "cannot create launcher bin directory", "staging scratch root failed", "check permissions on "+prefix)
	}
	if err := writeAtomicFile(launcherPath, installlayout.LauncherScript, 0o755); err != nil {
		return err
	}

	for _, rel := range releases {
		if !version.IsValidRelease(rel) {
			return opererr.New(
				"invalid release "+rel,
				"each staged version directory must be a valid YY.MM.DD or YY.MM.DD.N release",
				"use a valid release such as 26.11.28",
			)
		}
		verDir := installlayout.VersionDir(prefix, rel)
		if err := os.MkdirAll(verDir, 0o750); err != nil {
			return opererr.Wrap(err, "cannot create version directory "+verDir, "staging scratch release failed", "check permissions on "+prefix)
		}
		if err := writeAtomicFile(filepath.Join(verDir, "LICENSE"), []byte("BSD-3-Clause\n"), 0o644); err != nil {
			return err
		}
		if err := writeAtomicFile(filepath.Join(verDir, "README.md"), []byte("Ze "+rel+"\n"), 0o644); err != nil {
			return err
		}
		if err := copyAtomicBinary(zeBinary, filepath.Join(verDir, installlayout.BinaryName)); err != nil {
			return err
		}
	}
	return nil
}

func copyAtomicBinary(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // test fixture copies built ze binary
	if err != nil {
		return opererr.Wrap(err, "cannot open ze binary "+src, "staging real version binary failed", "check permissions on "+src)
	}
	defer in.Close() //nolint:errcheck // read-only source

	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".stage-ze-*")
	if err != nil {
		return opererr.Wrap(err, "cannot create staging file in "+dir, "atomic binary staging failed", "check permissions on "+dir)
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return opererr.Wrap(err, "cannot copy ze binary into "+tmpPath, "staging real version binary failed", "check free space in "+dir)
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return opererr.Wrap(err, "cannot mark staged binary executable "+tmpPath, "version binary must be executable", "check permissions on "+dir)
	}
	if err := tmp.Close(); err != nil {
		return opererr.Wrap(err, "cannot close staged binary "+tmpPath, "closing staged binary failed", "check filesystem health in "+dir)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return opererr.Wrap(err, "cannot rename staged binary to "+dst, "atomic publication failed", "check permissions on "+dir)
	}
	keep = true
	return nil
}

func stageLauncherAndVersions(prefix string, releases []string) error {
	launcherPath := installlayout.LauncherPath(prefix)
	if err := os.MkdirAll(filepath.Dir(launcherPath), 0o750); err != nil {
		return opererr.Wrap(err, "cannot create launcher bin directory", "staging scratch root failed", "check permissions on "+prefix)
	}
	if err := writeAtomicFile(launcherPath, installlayout.LauncherScript, 0o755); err != nil {
		return err
	}

	for _, rel := range releases {
		if !version.IsValidRelease(rel) {
			return opererr.New(
				"invalid release "+rel,
				"each staged version directory must be a valid YY.MM.DD or YY.MM.DD.N release",
				"use a valid release such as 26.11.28",
			)
		}
		if err := stageStubRelease(prefix, rel); err != nil {
			return err
		}
	}
	return nil
}

func stageStubRelease(prefix, release string) error {
	verDir := installlayout.VersionDir(prefix, release)
	if err := os.MkdirAll(verDir, 0o750); err != nil {
		return opererr.Wrap(err, "cannot create version directory "+verDir, "staging scratch release failed", "check permissions on "+prefix)
	}

	var script textbuf.Buffer
	script.Str("#!/bin/sh\n")
	script.Str("printf 'ze ").Str(release).Str(" (ZE_VERSION=%s) args=%s\\n' \"${ZE_VERSION:-}\" \"$*\"\n")

	if err := writeAtomicFile(filepath.Join(verDir, "LICENSE"), []byte("BSD-3-Clause\n"), 0o644); err != nil {
		return err
	}
	if err := writeAtomicFile(filepath.Join(verDir, "README.md"), []byte("Ze "+release+"\n"), 0o644); err != nil {
		return err
	}
	return writeAtomicFile(filepath.Join(verDir, installlayout.BinaryName), []byte(script.String()), 0o755)
}

func writeAtomicFile(dst string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".stage-*")
	if err != nil {
		return opererr.Wrap(err, "cannot create staging file in "+dir, "atomic file publication requires a temporary file in the destination directory", "check permissions on "+dir)
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return opererr.Wrap(err, "cannot write staging file "+tmpPath, "file publication could not write complete contents", "check free space in "+dir)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return opererr.Wrap(err, "cannot set permissions on "+tmpPath, "staged file must carry its target mode before rename", "check permissions on "+dir)
	}
	if err := tmp.Close(); err != nil {
		return opererr.Wrap(err, "cannot close staging file "+tmpPath, "closing staged file failed before rename", "check filesystem health in "+dir)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return opererr.Wrap(err, "cannot rename staging file into "+dst, "atomic publication failed", "check permissions on "+dir)
	}
	keep = true
	return nil
}
