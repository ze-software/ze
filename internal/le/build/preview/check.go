// Design: docs/contributing/preview-artifacts.md -- portable preview verification.
package buildpreview

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/buildinfo"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/installlayout"
)

func inspectBinary(path, arch string, source Source, version string) error {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return err
	}
	if info.GoVersion != source.Toolchain {
		return fmt.Errorf("binary toolchain %s differs from %s", info.GoVersion, source.Toolchain)
	}
	settings := map[string]string{}
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	for key, want := range map[string]string{"GOOS": targetOS, "GOARCH": arch, "CGO_ENABLED": "0", "-trimpath": "true"} {
		if settings[key] != want {
			return fmt.Errorf("binary %s = %q, expected %q", key, settings[key], want)
		}
	}
	tags := strings.FieldsFunc(settings["-tags"], func(r rune) bool { return r == ',' || r == ' ' })
	wantTags := slices.Clone(source.Tags)
	slices.Sort(tags)
	slices.Sort(wantTags)
	if !slices.Equal(tags, wantTags) {
		return fmt.Errorf("binary feature inventory differs: %v versus %v", tags, wantTags)
	}
	file, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // read-only file
	// Trimpath intentionally omits linker flags from Go's build settings.
	// Read the stamped Go string variables from ELF instead of executing a
	// foreign target or trusting a separately written declaration.
	for symbol, want := range map[string]string{"main.version": version, "main.commit": source.Commit, "main.buildDate": source.BuildDate} {
		got, err := elfString(file, symbol)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("binary %s = %q, expected %q", symbol, got, want)
		}
	}
	for _, program := range file.Progs {
		if program.Type == elf.PT_INTERP {
			return errors.New("preview binary depends on a dynamic interpreter")
		}
	}
	return inspectVPP(file, arch, source)
}

func elfString(file *elf.File, name string) (string, error) {
	const stringHeader = 16 // address and length
	value, found, err := elfVariable(file, name, stringHeader)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("preview identity symbol %s is absent", name)
	}
	if value.Size() > 1024 {
		return "", errors.New("oversized preview identity string")
	}
	body, err := io.ReadAll(value)
	return string(body), err
}

// elfSliceSum answers the SHA-256 of the bytes that the Go []byte variable name
// holds when the program starts, and false when the binary has no such variable.
func elfSliceSum(file *elf.File, name string) (sum string, found bool, err error) {
	const sliceHeader = 24 // address, length and capacity
	value, found, err := elfVariable(file, name, sliceHeader)
	if err != nil {
		return "", false, err
	}
	if !found {
		return "", false, nil
	}
	sum, err = readerSum(value)
	return sum, true, err
}

// elfVariable answers the bytes a Go string or slice variable points to, read
// from the file, and false when the symbol table has no variable of that name.
// headerSize is the size of the variable itself: its address and length come
// first in both layouts.
func elfVariable(file *elf.File, name string, headerSize uint64) (*io.SectionReader, bool, error) {
	symbols, err := file.Symbols()
	if err != nil {
		return nil, false, err
	}
	for _, symbol := range symbols {
		if symbol.Name != name {
			continue
		}
		if file.Class != elf.ELFCLASS64 {
			return nil, false, errors.New("the preview binary is not a 64-bit ELF file")
		}
		if symbol.Size != headerSize {
			return nil, false, fmt.Errorf("unsupported layout of the Go variable %s in the preview binary", name)
		}
		field, err := elfBytes(file, symbol.Value, headerSize)
		if err != nil {
			return nil, false, err
		}
		header, err := io.ReadAll(field)
		if err != nil {
			return nil, false, err
		}
		value, err := elfBytes(file, file.ByteOrder.Uint64(header[:8]), file.ByteOrder.Uint64(header[8:16]))
		return value, true, err
	}
	return nil, false, nil
}

// elfBytes answers a reader over size bytes at a virtual address, which must lie
// in one section that has its bytes in the file.
func elfBytes(file *elf.File, address, size uint64) (*io.SectionReader, error) {
	for _, section := range file.Sections {
		if section.Type == elf.SHT_NOBITS {
			continue
		}
		if section.Flags&elf.SHF_ALLOC == 0 {
			continue
		}
		if address >= section.Addr && address-section.Addr <= section.Size && size <= section.Size-(address-section.Addr) {
			return io.NewSectionReader(section, int64(address-section.Addr), int64(size)), nil //nolint:gosec // G115: both lie within the section size checked above
		}
	}
	return nil, fmt.Errorf("the address %x of a preview variable is absent from ELF", address)
}

// platformArtifact reports whether artifact names a platform a preview is built
// for, or names none and is of a kind that belongs to no platform.
func platformArtifact(artifact Artifact) bool {
	switch artifact.Kind {
	case kindVPPPin, kindVPPSource:
		return artifact.OS == "" && artifact.Arch == ""
	}
	return artifact.OS == targetOS && (artifact.Arch == archAMD64 || artifact.Arch == archARM64)
}

func check(output string, inspect func(string, string, Source, string) error) (Manifest, error) {
	var manifest Manifest
	body, err := regularFile(output, "manifest.json", bundleMetadataLimit)
	if err != nil {
		return manifest, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return manifest, errors.New("preview manifest has trailing content")
	}
	if manifest.Schema != 1 || manifest.Channel != "preview" || manifest.Published || len(manifest.Source.Commit) != 40 || len(manifest.Source.Digest) != 64 {
		return manifest, errors.New("invalid preview manifest identity")
	}
	index, err := versionIndex(manifest.Version)
	if err != nil {
		return manifest, err
	}
	version, err := previewVersion(manifest.Source, index)
	if err != nil {
		return manifest, err
	}
	if manifest.Version != version {
		return manifest, errors.New("preview version differs from source identity")
	}
	if sourceDigest(inputDigest(manifest.Source.Inputs), manifest.Source.Toolchain, manifest.Source.Tags) != manifest.Source.Digest {
		return manifest, errors.New("preview selected-input inventory differs from source digest")
	}
	licenseSum, err := inputSum(manifest.Source, licenseName)
	if err != nil {
		return manifest, err
	}
	if _, err := inputSum(manifest.Source, modulesName); err != nil {
		return manifest, err
	}
	checksums, err := regularFile(output, "SHA256SUMS", bundleMetadataLimit)
	if err != nil {
		return manifest, err
	}
	expected := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(checksums), "\n"), "\n") {
		sum, file, found := strings.Cut(line, "  ")
		if !found || !safeName(file) || len(sum) != 64 || expected[file] != "" {
			return manifest, fmt.Errorf("invalid preview checksum line %q", line)
		}
		expected[file] = sum
	}
	allowed := map[string]bool{"manifest.json": true, "SHA256SUMS": true}
	binaries := map[string]string{}
	archives := map[string]string{}
	packages := map[string]string{}
	var labBinary, vppPin string
	vppSources := map[string]string{}
	dockerArtifacts := map[string]Artifact{}
	for _, artifact := range manifest.Artifacts {
		if !safeName(artifact.File) {
			return manifest, fmt.Errorf("unsafe preview artifact name %q", artifact.File)
		}
		if allowed[artifact.File] {
			return manifest, fmt.Errorf("repeated preview artifact %s", artifact.File)
		}
		if !platformArtifact(artifact) {
			return manifest, fmt.Errorf("preview artifact %s names the platform %q/%q, which its kind %q cannot have", artifact.File, artifact.OS, artifact.Arch, artifact.Kind)
		}
		allowed[artifact.File] = true
		if expected[artifact.File] != artifact.SHA256 {
			return manifest, fmt.Errorf("checksum declaration differs for %s", artifact.File)
		}
		if err := verifySum(output, artifact.File, artifact.SHA256); err != nil {
			return manifest, err
		}
		switch artifact.Kind {
		case "binary":
			if binaries[artifact.Arch] != "" {
				return manifest, errors.New("repeated binary target")
			}
			binaries[artifact.Arch] = artifact.File
			if err := inspect(filepath.Join(output, artifact.File), artifact.Arch, manifest.Source, manifest.Version); err != nil {
				return manifest, fmt.Errorf("%s: %w", artifact.File, err)
			}
		case kindArchive:
			if archives[artifact.Arch] != "" {
				return manifest, errors.New("repeated archive target")
			}
			archives[artifact.Arch] = artifact.File
		case "deb":
			if artifact.File != binaryName(version, artifact.Arch)+".deb" {
				return manifest, fmt.Errorf("unexpected Debian package name %s", artifact.File)
			}
			packages[artifact.Arch] = artifact.File
		case kindLabBinary:
			if labBinary != "" {
				return manifest, errors.New("repeated router lab binary")
			}
			if artifact.Arch != labArch {
				return manifest, fmt.Errorf("the router lab binary is for %s, and the lab emulates %s", artifact.Arch, labArch)
			}
			if artifact.File != labBinaryName(version) {
				return manifest, fmt.Errorf("unexpected router lab binary name %s", artifact.File)
			}
			labBinary = artifact.File
			if err := inspect(filepath.Join(output, artifact.File), artifact.Arch, manifest.Source.withoutVPP(), manifest.Version); err != nil {
				return manifest, fmt.Errorf("%s: %w", artifact.File, err)
			}
		case kindVPPPin:
			if vppPin != "" {
				return manifest, errors.New("repeated VPP pin")
			}
			vppPin = artifact.File
		case kindVPPSource:
			vppSources[artifact.File] = artifact.SHA256
		case "docker":
			dockerArtifacts[artifact.File] = artifact
		default:
			return manifest, fmt.Errorf("unknown preview artifact kind %q", artifact.Kind)
		}
	}
	if len(expected) != len(manifest.Artifacts)+1 {
		return manifest, errors.New("checksum population differs from manifest")
	}
	if err := verifySum(output, "manifest.json", expected["manifest.json"]); err != nil {
		return manifest, err
	}
	if labBinary == "" {
		return manifest, errors.New("missing the router lab binary without VPP")
	}
	pin, err := checkVPPOffer(output, vppPin, vppSources, manifest.Source)
	if err != nil {
		return manifest, err
	}
	for _, arch := range []string{archAMD64, archARM64} {
		if binaries[arch] == "" || archives[arch] == "" {
			return manifest, fmt.Errorf("incomplete Linux %s preview", arch)
		}
		if err := checkArchive(filepath.Join(output, archives[arch]), filepath.Join(output, binaries[arch]), packageVersion(version), licenseSum); err != nil {
			return manifest, fmt.Errorf("%s: %w", archives[arch], err)
		}
		if packages[arch] == "" {
			return manifest, fmt.Errorf("missing Linux %s Debian package", arch)
		}
		if err := checkDeb(filepath.Join(output, packages[arch]), packageVersion(version), arch, expected[binaries[arch]], licenseSum, pin.Licenses); err != nil {
			return manifest, fmt.Errorf("%s: %w", packages[arch], err)
		}
	}
	if len(manifest.Images) != len(dockerArtifacts) || (len(manifest.Images) != 0 && len(manifest.Images) != 2) {
		return manifest, errors.New("incomplete preview image population")
	}
	roles := map[string]bool{}
	imageFiles := map[string]bool{}
	for _, image := range manifest.Images {
		artifact, found := dockerArtifacts[image.File]
		if !found {
			return manifest, fmt.Errorf("no Docker artifact for preview image %s", image.File)
		}
		if imageFiles[image.File] {
			return manifest, fmt.Errorf("repeated preview image file %s", image.File)
		}
		if image.OS != artifact.OS {
			return manifest, fmt.Errorf("preview image OS differs from %s", image.File)
		}
		if image.Arch != artifact.Arch {
			return manifest, fmt.Errorf("preview image architecture differs from %s", image.File)
		}
		if !validImageDigest(image.ID) {
			return manifest, fmt.Errorf("invalid preview image ID for %s", image.File)
		}
		if roles[image.Role] {
			return manifest, fmt.Errorf("repeated preview image role %q", image.Role)
		}
		if image.Role != "deployment" && image.Role != "lab" {
			return manifest, fmt.Errorf("unknown preview image role %q", image.Role)
		}
		if !slices.Equal(image.Tags, manifest.Source.Tags) {
			return manifest, fmt.Errorf("%s image build tags differ from the preview source", image.Role)
		}
		if err := checkImageVersion(image.VersionOutput, manifest.Version, image.Arch, manifest.Source); err != nil {
			return manifest, fmt.Errorf("%s: %w", image.Role, err)
		}
		roles[image.Role] = true
		imageFiles[image.File] = true
		if err := checkDockerArchive(filepath.Join(output, image.File), image); err != nil {
			return manifest, fmt.Errorf("%s: %w", image.File, err)
		}
	}
	entries, err := os.ReadDir(output)
	if err != nil {
		return manifest, err
	}
	for _, entry := range entries {
		if !allowed[entry.Name()] {
			return manifest, fmt.Errorf("unexpected file in preview bundle: %s", entry.Name())
		}
	}
	return manifest, nil
}

func inputSum(source Source, name string) (string, error) {
	var sum string
	for _, input := range source.Inputs {
		if input.Path != name {
			continue
		}
		if sum != "" {
			return "", fmt.Errorf("repeated %s in preview source inputs", name)
		}
		if len(input.SHA256) != 64 {
			return "", fmt.Errorf("invalid %s hash in preview source inputs", name)
		}
		sum = input.SHA256
	}
	if sum == "" {
		return "", fmt.Errorf("missing %s in preview source inputs", name)
	}
	return sum, nil
}

func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, "\\\r\n")
}

// bundleMetadataLimit is archiveJSONLimit, the ceiling a Docker archive's
// JSON metadata gets, applied to the bundle's own manifest.json and
// SHA256SUMS. The check reads each of them whole into memory, and it runs on
// bundles nobody here built, so a crafted bundle must not make it read an
// unbounded file. A bundle this tool prepared stays far below it.
const bundleMetadataLimit int64 = archiveJSONLimit

// regularFile reads the regular file name in the bundle directory root,
// reading at most limit bytes. A longer file is refused with the size-limit
// error, never truncated. limit MUST be positive.
func regularFile(root, name string, limit int64) ([]byte, error) {
	if !safeName(name) {
		return nil, errors.New("unsafe preview artifact path")
	}
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("preview artifact %s is not a regular file", name)
	}
	file, err := os.Open(path) //nolint:gosec // G304: safeName confines name to the bundle directory the caller named, and Lstat proved a regular file
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // read-only file
	// One byte past the limit tells a file of exactly limit bytes from a
	// longer one: N reaches zero only once more than limit bytes were read.
	limited := &io.LimitedReader{R: file, N: limit + 1}
	body, err := io.ReadAll(limited)
	if limited.N <= 0 {
		return nil, fmt.Errorf("preview %s is larger than its size limit of %d bytes, which a bundle this tool prepared never reaches; prepare a new bundle with ./le build preview run output <new directory>", name, limit)
	}
	if err != nil {
		return nil, err
	}
	return body, nil
}

func verifySum(root, name, want string) error {
	if !safeName(name) || len(want) != 64 {
		return errors.New("invalid preview checksum")
	}
	info, err := os.Lstat(filepath.Join(root, name))
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("preview artifact %s is not a regular file", name)
	}
	sum, err := fileSum(filepath.Join(root, name))
	if err != nil {
		return err
	}
	if sum != want {
		return fmt.Errorf("preview checksum mismatch: %s", name)
	}
	return nil
}

// archiveSizeLimit is layerSizeLimit, the ceiling a Docker layer gets,
// applied to a preview archive: it bounds the decompressed bytes checkArchive
// reads, the whole gzip stream past the tar end marker included. The check
// runs on bundles nobody here built, so a small crafted archive must not cost
// unbounded CPU and time.
const archiveSizeLimit = layerSizeLimit

func checkArchive(path, binary, release, licenseSum string) error {
	return checkArchiveWithin(path, binary, release, licenseSum, archiveSizeLimit)
}

// errUnexpectedArchiveEntry refuses an archive entry that is not one regular file, owned by
// root, of the four a preview archive holds, each once.
var errUnexpectedArchiveEntry = errors.New("preview archive contains unexpected files or ownership")

// checkArchiveWithin verifies that the preview archive holds release in the
// installed layout: the launcher this checkout embeds, binary, and the licence
// licenseSum names. It reads at most limit decompressed bytes. Every read of
// the stream (the tar headers, the hashed launcher, ze and LICENSE entries,
// the skipped README and the final drain)
// goes through one limited reader, so a stream longer than limit is refused
// with the size-limit error wherever it ran out. limit MUST be positive.
func checkArchiveWithin(path, binary, release, licenseSum string, limit int64) error {
	members := membersOf(release)
	launcherSum, err := readerSum(bytes.NewReader(installlayout.LauncherScript))
	if err != nil {
		return err
	}
	file, err := os.Open(path) //nolint:gosec // G304: check joins a manifest name safeName confines to the bundle directory the caller named
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // read-only file
	zip, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer zip.Close() //nolint:errcheck // read side; the trailing io.Copy reports any stream error
	// One byte past the limit tells a stream of exactly limit bytes from a
	// longer one: N reaches zero only once more than limit bytes were read.
	// An exhausted reader answers io.EOF, which the tar reader turns into a
	// short read or a clean end, so N is checked before any of those answers.
	limited := &io.LimitedReader{R: zip, N: limit + 1}
	oversized := func() error {
		return fmt.Errorf("preview archive exceeds its size limit of %d decompressed bytes", limit)
	}
	archive := tar.NewReader(limited)
	seen := map[string]bool{}
	want, err := fileSum(binary)
	if err != nil {
		return err
	}
	for {
		header, err := archive.Next()
		if limited.N <= 0 {
			return oversized()
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if seen[header.Name] {
			return errUnexpectedArchiveEntry
		}
		switch header.Name {
		case members.launcher, members.license, members.readme, members.binary:
		default:
			return errUnexpectedArchiveEntry
		}
		if header.Typeflag != tar.TypeReg {
			return errUnexpectedArchiveEntry
		}
		if header.Uid != 0 {
			return errUnexpectedArchiveEntry
		}
		if header.Gid != 0 {
			return errUnexpectedArchiveEntry
		}
		seen[header.Name] = true
		if header.Name != members.readme {
			// A sparse entry's holes are filled with zeros that never pass
			// through the limited reader, so the declared size is what bounds
			// the hash. Skipped bodies are never expanded: Next discards them
			// by their physical size, which the limited reader counts. A
			// negative size never reaches here: archive/tar answers ErrHeader
			// for one, the sparse real size included.
			if header.Size > limit {
				return oversized()
			}
			sum, err := readerSum(archive)
			if limited.N <= 0 {
				return oversized()
			}
			if err != nil {
				return err
			}
			switch header.Name {
			case members.license:
				if sum != licenseSum {
					return errors.New("preview archive LICENSE differs from the captured licence")
				}
				if header.Mode != 0o644 {
					return errors.New("preview archive LICENSE has the wrong mode")
				}
			case members.launcher:
				if sum != launcherSum {
					return errors.New("preview archive launcher differs from Ze's install launcher")
				}
				if header.Mode != 0o755 {
					return errors.New("preview archive launcher has the wrong mode")
				}
			case members.binary:
				if sum != want {
					return errors.New("preview archive binary differs")
				}
				if header.Mode != 0o755 {
					return errors.New("preview archive binary has the wrong mode")
				}
			}
		}
	}
	if len(seen) != archiveMemberCount {
		return errors.New("preview archive is incomplete")
	}
	// Consume the rest of the stream and the gzip trailer, within the same
	// limit, so a truncated or corrupt archive cannot pass and trailing data
	// cannot run the check unbounded.
	_, err = io.Copy(io.Discard, limited)
	if limited.N <= 0 {
		return oversized()
	}
	return err
}
