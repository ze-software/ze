// Design: docs/architecture/appliance/gokrazy-build-pins.md -- validates kernel-manifest.json before root-slot placement.
// Related: kernelpkg.go -- addKernelManifest embeds the validated manifest at /etc/ze/kernel-manifest.json.
//
// This validation runs during image assembly rather than kernel builds, so it
// lives in instance and never invalidates cached kernels when wording changes.

package instance

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// readKernelManifest reads and validates <tree>/kernel-manifest.json (bounded
// to 1 MiB) and returns its exact bytes for verbatim placement in the image's
// root slot. Missing, oversized, malformed, or mismatched manifests are refused
// with an actionable cache-entry removal command.
func readKernelManifest(tree, targetArch string) ([]byte, error) {
	path := filepath.Join(tree, kernelbuilder.ManifestName)
	file, err := os.Open(path) //nolint:gosec // G304: manifest file inside the resolved runtime kernel tree
	if err != nil {
		return nil, manifestReadError(err, path, tree)
	}
	defer func() { _ = file.Close() }() //nolint:errcheck // read-only file

	data, err := io.ReadAll(io.LimitReader(file, kernelbuilder.ManifestMaxBytes+1))
	if err != nil {
		return nil, manifestReadError(err, path, tree)
	}
	if len(data) == 0 {
		return nil, manifestInvalidError(path, tree, "file is empty")
	}
	if len(data) > kernelbuilder.ManifestMaxBytes {
		return nil, manifestInvalidError(path, tree, "file exceeds 1 MiB limit")
	}

	var manifest kernelbuilder.KernelManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, manifestParseError(err, path, tree)
	}
	if err := validateKernelManifest(&manifest, path, tree, targetArch); err != nil {
		return nil, err
	}
	return data, nil
}

func validateKernelManifest(m *kernelbuilder.KernelManifest, path, tree, targetArch string) error {
	if m.SchemaVersion != kernelbuilder.ManifestSchemaVersion {
		var tb textbuf.Buffer
		tb.Str("unsupported schema-version ").Int(int64(m.SchemaVersion)).
			Str(" (expected ").Int(kernelbuilder.ManifestSchemaVersion).Byte(')')
		return manifestInvalidError(path, tree, tb.String())
	}
	requiredStrings := []struct {
		field string
		value string
	}{
		{"kernel-release", m.KernelRelease},
		{"architecture", m.Architecture},
		{"config-sha256", m.ConfigSHA256},
		{"vmlinuz-sha256", m.VmlinuzSHA256},
		{"upstream-version", m.UpstreamVersion},
		{"source-url", m.SourceURL},
		{"source-sha256", m.SourceSHA256},
		{"source-revision", m.SourceRevision},
	}
	for _, req := range requiredStrings {
		if req.value == "" {
			var tb textbuf.Buffer
			tb.Str("missing required field ").Str(req.field)
			return manifestInvalidError(path, tree, tb.String())
		}
	}
	requiredDigests := []struct {
		field string
		value string
	}{
		{"config-sha256", m.ConfigSHA256},
		{"vmlinuz-sha256", m.VmlinuzSHA256},
		{"source-sha256", m.SourceSHA256},
	}
	for _, digest := range requiredDigests {
		if !isLowerHexSHA256(digest.value) {
			var tb textbuf.Buffer
			tb.Str("invalid SHA-256 in field ").Str(digest.field)
			return manifestInvalidError(path, tree, tb.String())
		}
	}
	if m.BuildID != "" {
		if !isLowerHex(m.BuildID) {
			return manifestInvalidError(path, tree, "invalid hex value in field build-id")
		}
	}
	if targetArch != "" {
		if m.Architecture != targetArch {
			var tb textbuf.Buffer
			tb.Str("architecture ").Quoted(m.Architecture).Str(" does not match target architecture ").Quoted(targetArch)
			return manifestInvalidError(path, tree, tb.String())
		}
	}
	for _, patch := range m.Patches {
		if patch.Name == "" {
			return manifestInvalidError(path, tree, "patch entry is missing name")
		}
		if !isLowerHexSHA256(patch.SHA256) {
			var tb textbuf.Buffer
			tb.Str("patch ").Quoted(patch.Name).Str(" has invalid sha256")
			return manifestInvalidError(path, tree, tb.String())
		}
	}
	return nil
}

func isLowerHexSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	return isLowerHex(value)
}

func isLowerHex(value string) bool {
	if value == "" {
		return false
	}
	if len(value)%2 != 0 {
		return false
	}
	for i := range len(value) {
		if !isLowerHexByte(value[i]) {
			return false
		}
	}
	return true
}

func isLowerHexByte(ch byte) bool {
	if ch >= '0' && ch <= '9' {
		return true
	}
	return ch >= 'a' && ch <= 'f'
}

const removeCachePrefix = "rm -r "

func manifestReadError(cause error, path, tree string) error {
	var problem textbuf.Buffer
	problem.Str("kernel package cannot read ").Str(path)
	var fix textbuf.Buffer
	fix.Str(removeCachePrefix).Str(tree)
	return opererr.Wrap(
		cause,
		problem.String(),
		"without a valid kernel-manifest.json the appliance image cannot embed verified kernel provenance in the root slot; remove the cache entry so the next build rebuilds the kernel",
		fix.String(),
	)
}

func manifestParseError(cause error, path, tree string) error {
	var problem textbuf.Buffer
	problem.Str("kernel manifest ").Str(path).Str(" is malformed JSON")
	var fix textbuf.Buffer
	fix.Str(removeCachePrefix).Str(tree)
	return opererr.Wrap(
		cause,
		problem.String(),
		"the appliance image cannot embed a corrupted kernel-manifest.json in the root slot; remove the cache entry so the next build rebuilds the kernel",
		fix.String(),
	)
}

func manifestInvalidError(path, tree, detail string) error {
	var problem textbuf.Buffer
	problem.Str("kernel manifest ").Str(path).Str(" is invalid: ").Str(detail)
	var fix textbuf.Buffer
	fix.Str(removeCachePrefix).Str(tree)
	return opererr.New(
		problem.String(),
		"the appliance image requires a complete schema-version 1 kernel-manifest.json in the root slot; remove the cache entry so the next build rebuilds the kernel",
		fix.String(),
	)
}
