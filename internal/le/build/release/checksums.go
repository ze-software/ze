// Design: docs/architecture/appliance/release-build.md -- release checksum manifest.
// Related: build.go -- writes checksums.txt covering every built release asset.
package buildrelease

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// ChecksumsFile is the canonical SHA-256 manifest filename in dist/<T>/.
	ChecksumsFile = "checksums.txt"
	// ChecksumsSigFile is the detached GPG signature over ChecksumsFile.
	ChecksumsSigFile = "checksums.txt.asc"
)

// ChecksumEntry pairs an asset filename with its lowercase hex SHA-256 digest.
type ChecksumEntry struct {
	Name   string
	SHA256 string
}

// FileSHA256 computes the lowercase hexadecimal SHA-256 digest of the file at path.
func FileSHA256(path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // caller supplies built artifact path
	if err != nil {
		return "", err
	}
	defer file.Close() //nolint:errcheck // read-only input file

	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FormatChecksums renders entries in sha256sum format ("<hex>  <name>\n"),
// sorted lexicographically by filename.
func FormatChecksums(entries []ChecksumEntry) string {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b ChecksumEntry) int {
		return cmp.Compare(a.Name, b.Name)
	})
	var tb textbuf.Buffer
	for _, entry := range sorted {
		tb.Str(entry.SHA256).Str("  ").Str(entry.Name).Byte('\n')
	}
	return tb.String()
}

// WriteChecksums hashes each named file in dir (excluding checksums.txt and
// checksums.txt.asc), sorts entries by filename, and atomically writes
// dir/checksums.txt. Returns the full path of the written manifest.
func WriteChecksums(dir string, files []string) (string, error) {
	seen := make(map[string]bool, len(files))
	names := make([]string, 0, len(files))
	for _, name := range files {
		if name == ChecksumsFile {
			continue
		}
		if name == ChecksumsSigFile {
			continue
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	if len(names) == 0 {
		return "", opererr.New(
			"cannot write "+ChecksumsFile+": no release assets were supplied",
			"A release checksum manifest must list at least one built artifact.",
			targetsCommand,
		)
	}
	slices.Sort(names)

	entries := make([]ChecksumEntry, 0, len(names))
	for _, name := range names {
		sum, err := FileSHA256(filepath.Join(dir, name))
		if err != nil {
			return "", opererr.Wrap(
				err,
				"cannot hash release artifact "+name,
				"Every release artifact must be readable when building "+ChecksumsFile+".",
				"verify "+filepath.Join(dir, name)+" exists and is readable",
			)
		}
		entries = append(entries, ChecksumEntry{Name: name, SHA256: sum})
	}

	destPath := filepath.Join(dir, ChecksumsFile)
	content := FormatChecksums(entries)
	if err := writeFileAtomically(destPath, func(w io.Writer) error {
		_, writeErr := io.WriteString(w, content)
		return writeErr
	}); err != nil {
		return "", opererr.Wrap(
			err,
			"cannot write "+destPath,
			"Release verification depends on a complete "+ChecksumsFile+" manifest.",
			"check write permissions on "+dir,
		)
	}
	return destPath, nil
}

// ParseChecksumsFile parses a sha256sum manifest written by WriteChecksums
// into ordered ChecksumEntry rows, refusing empty or malformed lines.
func ParseChecksumsFile(path string) ([]ChecksumEntry, error) {
	data, err := os.ReadFile(path) //nolint:gosec // caller supplies checksums.txt path
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot read "+path,
			"Release draft upload and publish checks require "+ChecksumsFile+".",
			"verify "+path+" was produced by ./le build release build",
		)
	}
	var entries []ChecksumEntry
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		sum, name, ok := strings.Cut(line, "  ")
		if !ok {
			return nil, opererr.New(
				"malformed line in "+path+": "+line,
				"Every line in "+ChecksumsFile+" must follow `<sha256>  <filename>` format.",
				"regenerate "+ChecksumsFile+" with ./le build release build",
			)
		}
		trimmedSum := strings.TrimSpace(sum)
		trimmedName := strings.TrimSpace(name)
		if len(trimmedSum) != 64 {
			return nil, opererr.New(
				"invalid SHA-256 digest in "+path+" for "+trimmedName,
				"Every entry in "+ChecksumsFile+" must carry a 64-character hexadecimal SHA-256 digest.",
				"regenerate "+ChecksumsFile+" with ./le build release build",
			)
		}
		if trimmedName == "" {
			return nil, opererr.New(
				"missing filename in "+path,
				"Every entry in "+ChecksumsFile+" must name a release artifact.",
				"regenerate "+ChecksumsFile+" with ./le build release build",
			)
		}
		entries = append(entries, ChecksumEntry{Name: trimmedName, SHA256: trimmedSum})
	}
	if len(entries) == 0 {
		return nil, opererr.New(
			path+" contains no release checksum entries",
			"A release checksum manifest must list at least one built artifact.",
			"regenerate "+ChecksumsFile+" with ./le build release build",
		)
	}
	return entries, nil
}
