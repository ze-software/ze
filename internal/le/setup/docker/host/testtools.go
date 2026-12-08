// Design: docs/architecture/appliance/docker-host.md -- the functional tests' tools the image carries
// Related: extrafiles.go -- the extra files tar these members are written into
// Related: pins.go -- the pins the two archives are fetched and checked against

package dockerhost

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const (
	// pythonPinName is the download of the pin file the image's Python is.
	pythonPinName = "python"
	// exabgpPinName is the download of the pin file the image's ExaBGP is.
	exabgpPinName = "exabgp"
	// pythonGuestDir is the prefix of the image's Python.
	pythonGuestDir = guestLibDir + "/python"
	// pythonInstallPrefix is the installed tree inside python-build-standalone's
	// full archive, beside the build objects the image does not carry.
	pythonInstallPrefix = "python/install/"
	// pythonConfigDirPrefix starts the name of the library directory holding
	// the static library and the build configuration, `config-<series>-<triple>`.
	pythonConfigDirPrefix = "config-"
	// exabgpSourcePrefix is the package inside ExaBGP's source archive, under
	// the archive's one top-level directory.
	exabgpSourcePrefix = "src/exabgp/"
	// exabgpEntryModule is the file of the module ExaBGP's pyproject.toml
	// names as its `exabgp` script, `exabgp.application.main:main`, which
	// exabgpLauncher imports.
	exabgpEntryModule = "application/main.py"
	// exabgpLauncherMember is the image's `exabgp` command.
	exabgpLauncherMember = pythonGuestDir + "/bin/exabgp"
	// exabgpLauncher is what pip writes for that script, started by the
	// image's own interpreter whatever PATH holds.
	exabgpLauncher = "#!/" + pythonGuestDir + "/bin/python3\n" +
		"import sys\n\n" +
		"from exabgp.application.main import main\n\n" +
		"if __name__ == \"__main__\":\n" +
		"    sys.exit(main())\n"
)

// pythonLibraryLeftOut are the directories of Python's library the image
// leaves out: the interpreter's own test suite, pip and its installer (the
// image installs nothing at run time), and the Tk programs, whose Tcl and Tk
// the image does not carry.
var pythonLibraryLeftOut = []string{"test", "site-packages", "ensurepip", "idlelib", "tkinter", "turtledemo"}

// testTools are the sum-checked archives of the functional tests' tools,
// test-only contents of the image.
type testTools struct {
	// pythonArchive is python-build-standalone's static full archive for the
	// arch, a zstd-compressed tar.
	pythonArchive string
	// pythonSeries is that Python's <major>.<minor>, which names its binary
	// and its library directory.
	pythonSeries string
	// exabgpArchive is ExaBGP's source archive, a gzip-compressed tar.
	exabgpArchive string
}

// memberWriter writes regular-file members into the extra files tar, creating
// each directory once, parents first, 0755 root: gokrazy's root has none of
// them.
type memberWriter struct {
	archive *tar.Writer
	dirs    map[string]bool
}

// dir writes name and every parent the tar does not hold yet.
func (w *memberWriter) dir(name string) error {
	created := ""
	for element := range strings.SplitSeq(name, "/") {
		created = path.Join(created, element)
		if w.dirs[created] {
			continue
		}
		if err := w.archive.WriteHeader(rootHeader(created+"/", tar.TypeDir, 0o755, 0)); err != nil {
			return err
		}
		w.dirs[created] = true
	}
	return nil
}

// file writes one regular-file member of size bytes read from reader, under
// its directory.
func (w *memberWriter) file(reader io.Reader, size int64, name string, mode int64) error {
	if err := w.dir(path.Dir(name)); err != nil {
		return err
	}
	return copyMember(w.archive, reader, size, name, mode)
}

// pythonSeries answers the <major>.<minor> of a pinned Python version, such
// as 3.12 for 3.12.16.
func pythonSeries(pins *Pins, pin Pin) (string, error) {
	major, rest, found := strings.Cut(pin.Version, ".")
	if !found {
		return "", pythonVersionRefusal(pins, pin)
	}
	minor, _, found := strings.Cut(rest, ".")
	if !found {
		return "", pythonVersionRefusal(pins, pin)
	}
	if !isDecimal(major) {
		return "", pythonVersionRefusal(pins, pin)
	}
	if !isDecimal(minor) {
		return "", pythonVersionRefusal(pins, pin)
	}
	return major + "." + minor, nil
}

// pythonVersionRefusal names a Python pin whose version the image cannot
// read its library directory from.
func pythonVersionRefusal(pins *Pins, pin Pin) error {
	return fmt.Errorf("pin file %s: python version %q is not <major>.<minor>.<patch>, so the image cannot name Python's library directory. "+
		"Fix: write the version of the release the url names, such as 3.12.16", pins.Path(), pin.Version)
}

// isDecimal answers whether s is one or more ASCII digits.
func isDecimal(s string) bool {
	if s == "" {
		return false
	}
	for _, digit := range s {
		if digit < '0' {
			return false
		}
		if digit > '9' {
			return false
		}
	}
	return true
}

// copyTestTools writes the functional tests' tools: the static Python under
// pythonGuestDir, ExaBGP in its site-packages, and the `exabgp` command.
func copyTestTools(members *memberWriter, tools testTools) error {
	if err := copyPython(members, tools); err != nil {
		return err
	}
	if err := copyExaBGP(members, tools); err != nil {
		return err
	}
	launcher := strings.NewReader(exabgpLauncher)
	return members.file(launcher, launcher.Size(), exabgpLauncherMember, 0o755)
}

// copyPython copies the interpreter, as bin/python3, and its library out of
// python-build-standalone's static full archive. The interpreter is one
// static binary holding every extension module, so the library is Python
// source alone.
func copyPython(members *memberWriter, tools testTools) error {
	file, err := os.Open(tools.pythonArchive) //nolint:gosec // the sum-checked Python archive
	if err != nil {
		return fmt.Errorf("open %s: %w", tools.pythonArchive, err)
	}
	defer file.Close() //nolint:errcheck // read-only
	unzipped, err := zstd.NewReader(file)
	if err != nil {
		return fmt.Errorf("read %s: %w", tools.pythonArchive, err)
	}
	defer unzipped.Close()

	interpreter := pythonInstallPrefix + "bin/python" + tools.pythonSeries
	library := pythonInstallPrefix + "lib/python" + tools.pythonSeries + "/"
	guestLibrary := pythonGuestDir + "/lib/python" + tools.pythonSeries + "/"
	reader := tar.NewReader(unzipped)
	interpreterCopied := false
	modules := 0
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", tools.pythonArchive, err)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean(header.Name)
		if name == interpreter {
			if err := members.file(reader, header.Size, pythonGuestDir+"/bin/python3", 0o755); err != nil {
				return err
			}
			interpreterCopied = true
			continue
		}
		relative, inLibrary := strings.CutPrefix(name, library)
		if !inLibrary {
			continue
		}
		if pythonLibraryMemberLeftOut(relative) {
			continue
		}
		if err := members.file(reader, header.Size, guestLibrary+relative, memberMode(header)); err != nil {
			return err
		}
		modules++
	}
	if !interpreterCopied {
		return fmt.Errorf("%s holds no %s, so it is not python-build-standalone's static full archive of Python %s. "+
			"Fix: check the python url and version in %s", tools.pythonArchive, interpreter, tools.pythonSeries, PinFile)
	}
	if modules == 0 {
		return fmt.Errorf("%s holds no file under %s, so its Python has no library. "+
			"Fix: check the python url and version in %s", tools.pythonArchive, library, PinFile)
	}
	return nil
}

// pythonLibraryMemberLeftOut answers whether a library file, named from the
// library directory, lies in a directory the image leaves out.
func pythonLibraryMemberLeftOut(relative string) bool {
	top, _, nested := strings.Cut(relative, "/")
	if !nested {
		return false
	}
	if strings.HasPrefix(top, pythonConfigDirPrefix) {
		return true
	}
	return slices.Contains(pythonLibraryLeftOut, top)
}

// copyExaBGP copies ExaBGP's package out of its source archive into the
// site-packages of the image's Python. ExaBGP declares no dependency, so the
// package and the interpreter are all it runs on.
func copyExaBGP(members *memberWriter, tools testTools) error {
	file, err := os.Open(tools.exabgpArchive) //nolint:gosec // the sum-checked ExaBGP archive
	if err != nil {
		return fmt.Errorf("open %s: %w", tools.exabgpArchive, err)
	}
	defer file.Close() //nolint:errcheck // read-only
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("read %s: %w", tools.exabgpArchive, err)
	}

	guestPackage := pythonGuestDir + "/lib/python" + tools.pythonSeries + "/site-packages/exabgp/"
	reader := tar.NewReader(unzipped)
	entryCopied := false
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", tools.exabgpArchive, err)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		_, inside, nested := strings.Cut(path.Clean(header.Name), "/")
		if !nested {
			continue
		}
		relative, inPackage := strings.CutPrefix(inside, exabgpSourcePrefix)
		if !inPackage {
			continue
		}
		if err := members.file(reader, header.Size, guestPackage+relative, memberMode(header)); err != nil {
			return err
		}
		if relative == exabgpEntryModule {
			entryCopied = true
		}
	}
	if !entryCopied {
		return fmt.Errorf("%s holds no %s%s, the module the image's exabgp command starts, so it is not a source archive of ExaBGP. "+
			"Fix: check the exabgp url in %s", tools.exabgpArchive, exabgpSourcePrefix, exabgpEntryModule, PinFile)
	}
	return nil
}

// memberMode is the mode a copied member gets: executable by everyone when
// its source is executable by anyone, readable by everyone otherwise.
func memberMode(header *tar.Header) int64 {
	if header.Mode&0o111 != 0 {
		return 0o755
	}
	return 0o644
}
