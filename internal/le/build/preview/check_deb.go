// Design: docs/contributing/preview-artifacts.md -- inspect a Debian preview without executing or extracting it.
package buildpreview

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/installlayout"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

// A zero mode is invalid. A blank digest denotes generated metadata whose
// source is unavailable to the portable checker.
type debFile struct {
	mode int64
	sum  string
	// suffix is the text the file must end with, after some other text. It is
	// for the copyright file, whose end the checker can derive from the VPP pin.
	suffix string
}

func debContent(mode int64, body string) debFile {
	sum := sha256.Sum256([]byte(body))
	return debFile{mode: mode, sum: hex.EncodeToString(sum[:])}
}

func checkDeb(filename, version, arch, binarySum, licenseSum string, licenses []buildrelease.VPPComponentLicense) error {
	file, err := os.Open(filename) //nolint:gosec // G304: check confines the canonical filename to the bundle
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // read-only file
	if err := debLiteral(file, "!<arch>\n"); err != nil {
		return err
	}
	if err := debMember(file, "debian-binary", func(r io.Reader) error {
		return debLiteral(r, "2.0\n")
	}); err != nil {
		return err
	}
	scripts := buildrelease.PackageMaintainerScripts()
	control := map[string]debFile{
		"./control":  {mode: 0o644},
		"./md5sums":  {mode: 0o644},
		"./postinst": debContent(0o755, scripts.PostInstall),
		"./postrm":   debContent(0o755, scripts.PostRemove),
		"./preinst":  debContent(0o755, scripts.PreInstall),
		"./prerm":    debContent(0o755, scripts.PreRemove),
	}
	if err := debMember(file, "control.tar.gz", func(r io.Reader) error {
		return checkDebTar(r, control, "Package: ze\nVersion: "+version+"\nArchitecture: "+arch+"\n")
	}); err != nil {
		return err
	}
	if err := debMember(file, "data.tar.gz", func(r io.Reader) error {
		return checkDebTar(r, debDataFiles(version, binarySum, licenseSum, licenses), "")
	}); err != nil {
		return err
	}
	return debEnd(file)
}

// debDataFiles answers the exact content of a preview package: the release
// writer's file list for a package that carries VPP, whose copyright file ends
// with the licences of the VPP components.
func debDataFiles(version, binarySum, licenseSum string, licenses []buildrelease.VPPComponentLicense) map[string]debFile {
	dir := "./usr/" + installlayout.HomeRelPath + "/" + version + "/"
	data := map[string]debFile{
		dir + installlayout.BinaryName:                  {mode: 0o755, sum: binarySum},
		dir + licenseName:                               {mode: 0o644, sum: licenseSum},
		dir + "README.md":                               debContent(0o644, debReadme),
		"./usr/bin/ze":                                  debContent(0o755, string(installlayout.LauncherScript)),
		"./usr/share/ze/install-method":                 debContent(0o644, installlayout.InstallMethodDeb+"\n"),
		"./usr/share/doc/ze/copyright":                  {mode: 0o644, suffix: string(buildrelease.RenderVPPComponentLicenses(licenses))},
		"./usr/share/bash-completion/completions/ze":    {mode: 0o644},
		"./usr/share/fish/vendor_completions.d/ze.fish": {mode: 0o644},
		"./usr/share/zsh/vendor-completions/_ze":        {mode: 0o644},
	}
	for name, file := range buildrelease.PackageServiceFilesWithVPP(version) {
		data["."+name] = debContent(file.Mode, string(file.Body))
	}
	for name := range data {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			data["./"+dir+"/"] = debFile{mode: 0o755}
		}
	}
	return data
}

// debSuffix checks the end of a generated text file. It refuses a file that
// holds the suffix alone, because the text before it is Ze's own licence.
func debSuffix(r io.Reader, h *tar.Header, suffix string) error {
	if h.Size > bundleMetadataLimit {
		return fmt.Errorf("the Debian package entry %s is larger than %d bytes", h.Name, bundleMetadataLimit)
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	before, found := strings.CutSuffix(string(body), suffix)
	if !found {
		return fmt.Errorf("the Debian package entry %s does not end with the licences of the VPP components", h.Name)
	}
	if before == "" {
		return fmt.Errorf("the Debian package entry %s does not hold Ze's own licence", h.Name)
	}
	return nil
}

func debLiteral(r io.Reader, want string) error {
	buf := make([]byte, len(want))
	if _, err := io.ReadFull(r, buf); err != nil {
		return err
	}
	if string(buf) != want {
		return fmt.Errorf("invalid Debian package, expected %q", want)
	}
	return nil
}

func debEnd(r io.Reader) error {
	var b [1]byte
	_, err := io.ReadFull(r, b[:])
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("unexpected trailing Debian package content")
}

// WriteDebPackage uses fixed 60-byte ar headers with a ten-byte decimal
// size and one newline of padding after odd-sized members.
func debMember(r io.Reader, name string, check func(io.Reader) error) error {
	var header [60]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return err
	}
	if strings.TrimRight(string(header[:16]), " ") != name {
		return fmt.Errorf("expected Debian member %s", name)
	}
	if string(header[58:]) != "\x60\n" {
		return fmt.Errorf("invalid Debian member header for %s", name)
	}
	size, err := strconv.ParseInt(strings.TrimRight(string(header[48:58]), " "), 10, 64)
	if err != nil {
		return err
	}
	if size <= 0 {
		return fmt.Errorf("invalid size of Debian member %s", name)
	}
	body := &io.LimitedReader{R: r, N: size}
	if err := check(body); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if body.N != 0 {
		return fmt.Errorf("wrong size of Debian member %s", name)
	}
	if size%2 != 0 {
		return debLiteral(r, "\n")
	}
	return nil
}

// Consume one bounded gzip stream and exactly the writer's USTAR inventory.
// Limiting the decompressed stream includes tar headers and padding. USTAR
// excludes sparse holes that could bypass a limit on physical reads.
func checkDebTar(r io.Reader, files map[string]debFile, control string) error {
	compressed := bufio.NewReader(r)
	zip, err := gzip.NewReader(compressed)
	if err != nil {
		return err
	}
	defer zip.Close() //nolint:errcheck // debEnd reads and verifies the gzip trailer
	zip.Multistream(false)
	limit := archiveSizeLimit
	if control != "" {
		limit = bundleMetadataLimit
	}
	limited := &io.LimitedReader{R: zip, N: limit + 1}
	archive := tar.NewReader(limited)
	for range len(files) {
		h, err := archive.Next()
		if err != nil {
			return err
		}
		want, ok := files[h.Name]
		if !ok {
			return fmt.Errorf("unexpected Debian package entry %q", h.Name)
		}
		delete(files, h.Name)
		if h.Format != tar.FormatUSTAR {
			return fmt.Errorf("invalid tar format for %s", h.Name)
		}
		if h.Mode != want.mode {
			return fmt.Errorf("wrong mode for %s", h.Name)
		}
		if h.Uid != 0 {
			return fmt.Errorf("wrong owner for %s", h.Name)
		}
		if h.Gid != 0 {
			return fmt.Errorf("wrong group for %s", h.Name)
		}
		if strings.HasSuffix(h.Name, "/") {
			if h.Size != 0 {
				return fmt.Errorf("nonempty Debian directory entry %s", h.Name)
			}
			if h.Typeflag != tar.TypeDir {
				return fmt.Errorf("expected Debian package directory %s", h.Name)
			}
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("expected regular file %s", h.Name)
		}
		if h.Size <= 0 {
			return fmt.Errorf("empty Debian package file %s", h.Name)
		}
		if h.Name == "./control" {
			if err := debLiteral(archive, control); err != nil {
				return err
			}
		}
		if want.suffix != "" {
			if err := debSuffix(archive, h, want.suffix); err != nil {
				return err
			}
			continue
		}
		if want.sum == "" {
			continue
		}
		sum, err := readerSum(archive)
		if err != nil {
			return err
		}
		if sum != want.sum {
			return fmt.Errorf("unexpected content for Debian package entry %s", h.Name)
		}
	}
	if _, err := archive.Next(); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return errors.New("extra Debian package entry")
	}
	if limited.N <= 0 {
		return errors.New("decompressed size limit exceeded for Debian package")
	}
	if err := debEnd(zip); err != nil {
		return err
	}
	return debEnd(compressed)
}
