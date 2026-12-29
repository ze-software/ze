// Design: docs/architecture/provisioning/pxe-staging.md -- PXE artifact staging and validation

package provision

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	// defaultPXEDir is the serve root relative to the working directory.
	// --pxe-dir overrides it for both the boot and TFTP directories.
	defaultPXEDir  = "build/pxe"
	defaultTFTPDir = "build/pxe/tftp"
	defaultBootDir = "build/pxe/boot"
	// stagedKernelName is the boot-directory filename the PXE kernel is staged
	// as. It must stay "vmlinuz" so iPXE/GRUB configs and the appliance build
	// pipeline find it; this is the provision package's own constant, distinct
	// from the appliance build-output name "Image" (internal/appliance/cache.go).
	stagedKernelName = "vmlinuz"
	stagedInitrdName = "initrd.img.gz"
)

var ipxeBinaries = []string{"ipxe.pxe", "ipxe.efi"}

var bootArtifactNames = []string{stagedKernelName, stagedInitrdName}

type stagingConfig struct {
	KernelPath string
	InitrdPath string
	IPXEDir    string
	TFTPDir    string
	BootDir    string
}

func (c *stagingConfig) tftpDir() string {
	if c.TFTPDir != "" {
		return c.TFTPDir
	}
	return defaultTFTPDir
}

func (c *stagingConfig) bootDir() string {
	if c.BootDir != "" {
		return c.BootDir
	}
	return defaultBootDir
}

// pxeDirs turns a --pxe-dir root into absolute boot and TFTP serve directories.
// Absolute so the generated ze config does not depend on the forked server's
// working directory. filepath.Abs only fails when the working directory cannot
// be read; in that case the literal root is used so callers still get a usable
// (relative) path rather than an empty one. validateFlags gates the result for
// config safety before it reaches the generated config.
func pxeDirs(pxeDir string) (bootDir, tftpDir string) {
	if pxeDir == "" {
		pxeDir = defaultPXEDir
	}
	root := pxeDir
	if abs, err := filepath.Abs(pxeDir); err == nil {
		root = abs
	}
	return filepath.Join(root, "boot"), filepath.Join(root, "tftp")
}

func stageArtifacts(cfg stagingConfig) error {
	td, bd := cfg.tftpDir(), cfg.bootDir()
	for _, dir := range []string{td, bd} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
	}

	if cfg.KernelPath != "" {
		if err := copyFileIfRegular(cfg.KernelPath, filepath.Join(bd, stagedKernelName)); err != nil {
			return fmt.Errorf("stage kernel: %w", err)
		}
	}
	if cfg.InitrdPath != "" {
		if err := copyFileIfRegular(cfg.InitrdPath, filepath.Join(bd, stagedInitrdName)); err != nil {
			return fmt.Errorf("stage initrd: %w", err)
		}
	}

	if cfg.IPXEDir == "" {
		return nil // validateStaging reports all missing files together.
	}

	// Check the pair before copying either file. An installed image takes
	// precedence even if the corresponding source is still a placeholder.
	var needed []string
	for _, name := range ipxeBinaries {
		err := validateStagedIPXE(filepath.Join(td, name))
		if errors.Is(err, os.ErrNotExist) {
			src := filepath.Join(cfg.IPXEDir, name)
			err = validateIPXEBinary(src, src)
			needed = append(needed, name)
		}
		if err != nil {
			return err
		}
	}
	for _, name := range needed {
		src := filepath.Join(cfg.IPXEDir, name)
		if err := stageIPXE(src, filepath.Join(td, name)); err != nil {
			return fmt.Errorf("stage iPXE binary %s: %w", name, err)
		}
	}

	return nil
}

func validateStaging(cfg stagingConfig) error {
	td, bd := cfg.tftpDir(), cfg.bootDir()
	var missing []string

	for _, name := range bootArtifactNames {
		path := filepath.Join(bd, name)
		if _, err := os.Stat(path); err != nil {
			missing = append(missing, path)
		}
	}

	for _, name := range ipxeBinaries {
		path := filepath.Join(td, name)
		err := validateStagedIPXE(path)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, path)
			continue
		}
		if err != nil {
			return err
		}
	}

	if len(missing) > 0 {
		return &missingArtifactsError{paths: missing}
	}
	return nil
}

const ipxeBuild = "git clone https://github.com/ipxe/ipxe.git && cd ipxe/src && make bin/ipxe.pxe && make bin-x86_64-efi/ipxe.efi"

// validateStagedIPXE follows the TFTP server's resolvePath rule. Only a
// missing directory entry permits a copy. A broken link belongs to the operator.
func validateStagedIPXE(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return validateIPXEBinary(path, path)
	}
	invalid := func(reason string) error {
		var problem textbuf.Buffer
		return opererr.New(problem.Str("invalid iPXE link ").Quoted(path).Str(": ").Str(reason).String(),
			"TFTP can only serve boot images inside its root directory.",
			"Replace this link with the boot image or point it to a file inside the TFTP directory.")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return invalid(err.Error())
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return invalid(err.Error())
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return invalid(err.Error())
	}
	relative, err := filepath.Rel(root, resolved)
	if err != nil {
		return invalid(err.Error())
	}
	if !filepath.IsLocal(relative) {
		return invalid("the target is outside the TFTP directory")
	}
	return validateIPXEBinary(path, resolved)
}

// validateIPXEBinary screens the first 4 KiB for obvious non-images. Only
// booting the target can establish that a build works on its firmware.
func validateIPXEBinary(path, resolved string) error {
	invalid := func(reason string) error {
		var problem textbuf.Buffer
		return opererr.New(problem.Str("invalid iPXE image ").Quoted(path).Str(": ").Str(reason).String(),
			"PXE firmware cannot boot this file. Build iPXE and replace the file with the matching image.",
			ipxeBuild)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return invalid(err.Error())
	}
	if !info.Mode().IsRegular() {
		return invalid("expected a regular file")
	}
	file, err := cliio.OpenReader(resolved)
	if err != nil {
		return invalid(err.Error())
	}
	defer file.Close() //nolint:errcheck // read-only
	var header [4096]byte
	n, err := io.ReadFull(file, header[:])
	if bytes.HasPrefix(header[:n], []byte("iPXE ")) {
		return invalid("the file contains iPXE placeholder text")
	}
	if n < len(header) {
		short := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if short {
			return invalid("an iPXE image must contain at least 4096 bytes")
		}
		return invalid(err.Error())
	}
	if filepath.Base(path) == "ipxe.efi" {
		if !bytes.HasPrefix(header[:], []byte("MZ")) {
			return invalid("the UEFI image must start with MZ")
		}
		return nil
	}
	for _, b := range bytes.TrimRight(header[:], "\x00") {
		switch b {
		case '\t', '\r', '\n':
			continue
		}
		if b < ' ' {
			return nil
		}
		if b > '~' {
			return nil
		}
	}
	return invalid("expected a BIOS binary, found text or padding")
}

type missingArtifactsError struct {
	paths []string
}

func (e *missingArtifactsError) Error() string {
	var b textbuf.Buffer
	b.Str("missing required boot artifacts:")
	for _, p := range e.paths {
		b.Str("\n  ")
		b.Str(p)
	}
	return b.String()
}

func locateIPXEDir() string {
	self, err := os.Executable()
	// refuse-by-default: guards validateStaging -- without a source, both boot images must already exist in TFTP
	if err != nil {
		return ""
	}
	candidate := filepath.Join(filepath.Dir(filepath.Dir(self)), "third_party", "ipxe")
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return ""
}

func copyFileIfRegular(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", src)
	}

	in, err := os.Open(src) //nolint:gosec // src is validated above
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read-only

	out, err := os.Create(dst) //nolint:gosec // dst is a controlled staging path
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close() //nolint:errcheck // cleanup
		return err
	}

	return out.Close()
}

// stageIPXE publishes a complete file without replacing an operator's image
// if it arrived after the source checks.
func stageIPXE(src, dst string) error {
	in, err := cliio.OpenReader(src)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read-only
	out, err := os.CreateTemp(filepath.Dir(dst), ".stage-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name()) //nolint:errcheck // temporary name only

	if _, err := io.Copy(out, in); err != nil {
		out.Close() //nolint:errcheck // cleanup
		return err
	}
	if err := out.Chmod(0o644); err != nil { //nolint:gosec // TFTP boot images are public files readable by an unprivileged server, matching copyFileIfRegular
		out.Close() //nolint:errcheck // cleanup
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// The source may have changed since preflight. Check the bytes that
	// will be published, while reporting the source name to the operator.
	if err := validateIPXEBinary(src, out.Name()); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(dst)) //nolint:gosec // TFTP directory for the exclusive rename
	if err != nil {
		return err
	}
	defer dir.Close() //nolint:errcheck // directory descriptor
	if err := zefs.RenameNoReplace(dir, filepath.Base(out.Name()), filepath.Base(dst)); err != nil {
		if errors.Is(err, os.ErrExist) {
			return validateStagedIPXE(dst)
		}
		return err
	}
	return nil
}
