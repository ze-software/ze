// Design: docs/architecture/appliance/build-artifacts.md -- runtime kernel build manifest.
// Related: worker.go -- RunWorker extracts build-tree facts before deleting workspace.
// Related: recipe.go -- BuildSources hashes this file into the kernel cache key.

package kernelbuilder

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// ManifestName is the machine-readable kernel build manifest emitted beside
	// vmlinuz, config, and kernel.version in a runtime kernel tree, and placed
	// into each appliance root slot at /etc/ze/kernel-manifest.json.
	ManifestName = "kernel-manifest.json"

	// ManifestSchemaVersion is the current schema-version of kernel-manifest.json.
	ManifestSchemaVersion = 1

	// ManifestMaxBytes caps manifest JSON reads at 1 MiB.
	ManifestMaxBytes = 1 << 20

	// workerManifestStagingName is written by RunWorker in OutputDir before
	// workspace cleanup, read by writeKernelManifest on the host, and removed
	// before writeProvenance writes kernel.version.
	workerManifestStagingName = ".kernel-manifest-worker.json"

	maxReleaseBytes       = 4096
	maxCompileHeaderBytes = 64 * 1024
	maxELFNoteBytes       = 64 * 1024
	maxPatchSeriesBytes   = 1 << 20
	maxPatchHeaderBytes   = 64 * 1024

	elfNoteHeaderBytes = 12
	elfNTGNUBuildID    = 3
	elfNoteAlign       = 4
)

// KernelManifest is the machine-readable build provenance emitted beside a
// built runtime kernel (kernel-manifest.json) and embedded into each appliance
// root slot at /etc/ze/kernel-manifest.json.
type KernelManifest struct {
	SchemaVersion     int                      `json:"schema-version"`
	KernelRelease     string                   `json:"kernel-release"`
	Architecture      string                   `json:"architecture"`
	BuildID           string                   `json:"build-id,omitempty"`
	BuildDate         string                   `json:"build-date,omitempty"`
	Compiler          string                   `json:"compiler,omitempty"`
	ConfigSHA256      string                   `json:"config-sha256"`
	VmlinuzSHA256     string                   `json:"vmlinuz-sha256"`
	UpstreamVersion   string                   `json:"upstream-version"`
	SourceURL         string                   `json:"source-url"`
	SourceSHA256      string                   `json:"source-sha256"`
	SourceRevision    string                   `json:"source-revision"`
	Builder           string                   `json:"builder"`
	Profile           string                   `json:"profile"`
	Patches           []KernelPatch            `json:"patches"`
	SecurityBackports []KernelSecurityBackport `json:"security-backports"`
}

// KernelPatch records one ordered patch applied to the upstream Linux tarball.
type KernelPatch struct {
	Name              string   `json:"name"`
	SHA256            string   `json:"sha256"`
	Subject           string   `json:"subject,omitempty"`
	SecurityBackports []string `json:"security-backports,omitempty"`
}

// KernelSecurityBackport records one explicit security backport declared by
// patch headers (CVE:, Upstream-Commit:, Security-Backport:). Entries are
// never inferred from the kernel version string.
type KernelSecurityBackport struct {
	ID             string `json:"id"`
	Patch          string `json:"patch"`
	UpstreamCommit string `json:"upstream-commit,omitempty"`
	Description    string `json:"description,omitempty"`
}

// workerManifestData holds the build-tree facts extracted by RunWorker before
// its deferred workspace removal deletes the compiled tree.
type workerManifestData struct {
	KernelRelease     string                   `json:"kernel-release"`
	BuildID           string                   `json:"build-id,omitempty"`
	BuildDate         string                   `json:"build-date,omitempty"`
	Compiler          string                   `json:"compiler,omitempty"`
	ConfigSHA256      string                   `json:"config-sha256"`
	VmlinuzSHA256     string                   `json:"vmlinuz-sha256"`
	Patches           []KernelPatch            `json:"patches"`
	SecurityBackports []KernelSecurityBackport `json:"security-backports"`
}

// writeWorkerManifestMetadata extracts build-tree metadata before RunWorker
// removes its temporary workspace and stages it in req.OutputDir for Build to
// combine with host-known backend metadata into kernel-manifest.json.
func writeWorkerManifestMetadata(req WorkerRequest, buildTree string) error {
	staged, err := extractWorkerManifestMetadata(req, buildTree)
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(staged, "", "  ")
	if err != nil {
		return fmt.Errorf("encode worker kernel manifest metadata: %w", err)
	}
	encoded = append(encoded, '\n')
	dest := filepath.Join(req.OutputDir, workerManifestStagingName)
	if err := writeFileAtomic(dest, encoded); err != nil {
		return fmt.Errorf("write worker kernel manifest metadata: %w", err)
	}
	return nil
}

// extractWorkerManifestMetadata reads kernel.release, compile.h/utsversion.h,
// vmlinux ELF build-id, emitted config/vmlinuz SHA-256 digests, and ordered
// patch metadata from the compiled tree and output directory.
func extractWorkerManifestMetadata(req WorkerRequest, buildTree string) (workerManifestData, error) {
	releasePath := filepath.Join(buildTree, "include", "config", "kernel.release")
	releaseBytes, err := readBoundedFile(releasePath, maxReleaseBytes)
	if err != nil {
		return workerManifestData{}, fmt.Errorf("read kernel release %s: %w", releasePath, err)
	}
	kernelRelease := strings.TrimSpace(string(releaseBytes))
	if kernelRelease == "" {
		return workerManifestData{}, fmt.Errorf("kernel release file %s is empty", releasePath)
	}

	buildDate, compiler, err := readCompileMetadata(buildTree)
	if err != nil {
		return workerManifestData{}, err
	}

	buildID, err := extractVmlinuxBuildID(filepath.Join(buildTree, "vmlinux"))
	if err != nil {
		return workerManifestData{}, err
	}

	configSHA256, err := FileSHA256(filepath.Join(req.OutputDir, "config"))
	if err != nil {
		return workerManifestData{}, fmt.Errorf("hash emitted kernel config: %w", err)
	}
	vmlinuzSHA256, err := FileSHA256(filepath.Join(req.OutputDir, "vmlinuz"))
	if err != nil {
		return workerManifestData{}, fmt.Errorf("hash emitted vmlinuz: %w", err)
	}

	patches, backports, err := collectPatchMetadata(req.PatchesDir)
	if err != nil {
		return workerManifestData{}, err
	}

	return workerManifestData{
		KernelRelease:     kernelRelease,
		BuildID:           buildID,
		BuildDate:         buildDate,
		Compiler:          compiler,
		ConfigSHA256:      configSHA256,
		VmlinuzSHA256:     vmlinuzSHA256,
		Patches:           patches,
		SecurityBackports: backports,
	}, nil
}

// writeKernelManifest combines the worker's extracted build metadata with the
// verified upstream source declaration, backend, and profile, then writes
// kernel-manifest.json atomically and removes the worker staging file.
// Callers MUST call this before writeProvenance so kernel.version remains the
// final atomic completion marker.
func writeKernelManifest(outputDir string, req Request, backend string) error {
	digest, tracked := SourceDigest(req.Version)
	if !tracked {
		return fmt.Errorf("write kernel manifest: linux %s has no tracked SHA-256 (kernelSourceSHA256), so its source is not one the build verified", req.Version)
	}
	outPath := hostOutputPath(Request{Root: req.Root, OutputDir: outputDir})
	stagingPath := filepath.Join(outPath, workerManifestStagingName)
	raw, err := readBoundedFile(stagingPath, ManifestMaxBytes)
	if err != nil {
		return fmt.Errorf("read worker kernel manifest metadata %s: %w", stagingPath, err)
	}
	var staged workerManifestData
	if err := json.Unmarshal(raw, &staged); err != nil {
		return fmt.Errorf("parse worker kernel manifest metadata %s: %w", stagingPath, err)
	}

	patches := staged.Patches
	if patches == nil {
		patches = make([]KernelPatch, 0)
	}
	backports := staged.SecurityBackports
	if backports == nil {
		backports = make([]KernelSecurityBackport, 0)
	}

	manifest := KernelManifest{
		SchemaVersion:     ManifestSchemaVersion,
		KernelRelease:     staged.KernelRelease,
		Architecture:      workerGOARCH(req.Arch),
		BuildID:           staged.BuildID,
		BuildDate:         staged.BuildDate,
		Compiler:          staged.Compiler,
		ConfigSHA256:      staged.ConfigSHA256,
		VmlinuzSHA256:     staged.VmlinuzSHA256,
		UpstreamVersion:   req.Version,
		SourceURL:         kernelTarballURL(req.Version),
		SourceSHA256:      digest,
		SourceRevision:    computeSourceRevision(req.Version, digest, patches),
		Builder:           backend,
		Profile:           req.Profile,
		Patches:           patches,
		SecurityBackports: backports,
	}
	if err := validateBuiltManifest(&manifest); err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode kernel manifest: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := writeFileAtomic(filepath.Join(outPath, ManifestName), encoded); err != nil {
		return fmt.Errorf("write kernel manifest: %w", err)
	}
	if err := os.Remove(stagingPath); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove worker kernel manifest staging %s: %w", stagingPath, err)
		}
	}
	return nil
}

// validateBuiltManifest enforces the manifest invariants before publication.
func validateBuiltManifest(m *KernelManifest) error {
	if m.SchemaVersion != ManifestSchemaVersion {
		return fmt.Errorf("invalid kernel manifest schema-version %d", m.SchemaVersion)
	}
	if m.KernelRelease == "" {
		return errors.New("kernel manifest missing kernel-release")
	}
	if m.Architecture == "" {
		return errors.New("kernel manifest missing architecture")
	}
	if m.ConfigSHA256 == "" {
		return errors.New("kernel manifest missing config-sha256")
	}
	if m.VmlinuzSHA256 == "" {
		return errors.New("kernel manifest missing vmlinuz-sha256")
	}
	if m.UpstreamVersion == "" {
		return errors.New("kernel manifest missing upstream-version")
	}
	if m.SourceURL == "" {
		return errors.New("kernel manifest missing source-url")
	}
	if m.SourceSHA256 == "" {
		return errors.New("kernel manifest missing source-sha256")
	}
	if m.SourceRevision == "" {
		return errors.New("kernel manifest missing source-revision")
	}
	if m.Builder == "" {
		return errors.New("kernel manifest missing builder")
	}
	if m.Profile == "" {
		return errors.New("kernel manifest missing profile")
	}
	return nil
}

// computeSourceRevision derives a deterministic revision string strictly from
// the verified upstream tarball digest and the ordered patch digests.
func computeSourceRevision(upstreamVersion, sourceSHA256 string, patches []KernelPatch) string {
	var canonical textbuf.Buffer
	canonical.Str("source:").Str(sourceSHA256).Byte('\n')
	for _, patch := range patches {
		canonical.Str(patch.Name).Byte(':').Str(patch.SHA256).Byte('\n')
	}
	sum := sha256.Sum256(canonical.Bytes())
	var rev textbuf.Buffer
	rev.Byte('v').Str(upstreamVersion).Str("+sha256:").Str(hex.EncodeToString(sum[:]))
	return rev.String()
}

// readPatchSeries reads and validates the ordered patch names from patches/series.
func readPatchSeries(patchesDir string) ([]string, error) {
	if patchesDir == "" {
		return nil, nil
	}
	series := filepath.Join(patchesDir, "series")
	data, err := readBoundedFile(series, maxPatchSeriesBytes)
	if err != nil {
		return nil, fmt.Errorf("read patch series: %w", err)
	}
	var names []string
	for raw := range strings.SplitSeq(string(data), "\n") {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "#") {
			continue
		}
		if err := validatePatchName(name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// validatePatchName rejects any patch filename containing path separators or
// parent-directory traversal.
func validatePatchName(name string) error {
	const invalidPatchNameMsg = "invalid patch name in series: %s"
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf(invalidPatchNameMsg, name)
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf(invalidPatchNameMsg, name)
	}
	if name == "." {
		return fmt.Errorf(invalidPatchNameMsg, name)
	}
	return nil
}

// collectPatchMetadata hashes each ordered patch in patchesDir and parses
// Subject and explicit security-backport headers (CVE:, Upstream-Commit:,
// Security-Backport:). Security backports are never inferred from version strings.
func collectPatchMetadata(patchesDir string) ([]KernelPatch, []KernelSecurityBackport, error) {
	patches := make([]KernelPatch, 0)
	backports := make([]KernelSecurityBackport, 0)
	names, err := readPatchSeries(patchesDir)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		path := filepath.Join(patchesDir, name)
		digest, err := FileSHA256(path)
		if err != nil {
			return nil, nil, fmt.Errorf("hash patch %s: %w", path, err)
		}
		subject, cves, commits, explicitBackports, err := parsePatchHeaders(path)
		if err != nil {
			return nil, nil, fmt.Errorf("parse patch headers %s: %w", path, err)
		}
		patchBackports, rollup := buildPatchBackports(name, subject, cves, commits, explicitBackports)
		patches = append(patches, KernelPatch{
			Name:              name,
			SHA256:            digest,
			Subject:           subject,
			SecurityBackports: patchBackports,
		})
		backports = append(backports, rollup...)
	}
	return patches, backports, nil
}

// buildPatchBackports maps explicit patch headers to patch-row identifiers and
// manifest-level security-backports entries.
func buildPatchBackports(patchName, subject string, cves, commits, explicit []string) ([]string, []KernelSecurityBackport) {
	if len(cves) > 0 {
		ids := slices.Clone(cves)
		rows := make([]KernelSecurityBackport, 0, len(cves))
		joinedCommits := strings.Join(commits, ", ")
		joinedDesc := strings.Join(explicit, "; ")
		for idx, id := range cves {
			commit := joinedCommits
			if len(commits) == len(cves) {
				commit = commits[idx]
			}
			desc := joinedDesc
			if len(explicit) == len(cves) {
				desc = explicit[idx]
			}
			if desc == "" {
				desc = subject
			}
			rows = append(rows, KernelSecurityBackport{
				ID:             id,
				Patch:          patchName,
				UpstreamCommit: commit,
				Description:    desc,
			})
		}
		return ids, rows
	}
	if len(explicit) > 0 {
		ids := slices.Clone(explicit)
		rows := make([]KernelSecurityBackport, 0, len(explicit))
		joinedCommits := strings.Join(commits, ", ")
		for idx, entry := range explicit {
			commit := joinedCommits
			if len(commits) == len(explicit) {
				commit = commits[idx]
			}
			desc := subject
			if desc == entry {
				desc = ""
			}
			rows = append(rows, KernelSecurityBackport{
				ID:             entry,
				Patch:          patchName,
				UpstreamCommit: commit,
				Description:    desc,
			})
		}
		return ids, rows
	}
	if len(commits) > 0 {
		ids := slices.Clone(commits)
		rows := make([]KernelSecurityBackport, 0, len(commits))
		for _, commit := range commits {
			rows = append(rows, KernelSecurityBackport{
				ID:             commit,
				Patch:          patchName,
				UpstreamCommit: commit,
				Description:    subject,
			})
		}
		return ids, rows
	}
	return nil, nil
}

// parsePatchHeaders reads the bounded header/commit-message preamble before the
// diff body of a patch file and extracts Subject plus explicit CVE,
// Upstream-Commit, and Security-Backport headers.
func parsePatchHeaders(path string) (subject string, cves, commits, backports []string, err error) {
	file, err := os.Open(path) //nolint:gosec // G304: patch name validated by validatePatchName under caller's PatchesDir
	if err != nil {
		return "", nil, nil, nil, err
	}
	defer func() {
		err = errors.Join(err, file.Close())
	}()

	limited := io.LimitReader(file, maxPatchHeaderBytes)
	scanner := bufio.NewScanner(limited)
	inMailHeaders := true
	inSubject := false
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if isDiffStartLine(line) {
			break
		}
		if inMailHeaders && line == "" {
			inMailHeaders = false
			inSubject = false
			continue
		}
		if inMailHeaders && inSubject && isHeaderContinuation(line) {
			subject = subject + " " + strings.TrimSpace(line)
			continue
		}
		inSubject = false

		key, rawVal, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		val := strings.TrimSpace(rawVal)
		if val == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "subject":
			if subject == "" {
				subject = val
				inSubject = inMailHeaders
			}
		case "cve":
			for item := range strings.SplitSeq(val, ",") {
				trimmed := strings.TrimSpace(item)
				if trimmed != "" && !slices.Contains(cves, trimmed) {
					cves = append(cves, trimmed)
				}
			}
		case "upstream-commit":
			if !slices.Contains(commits, val) {
				commits = append(commits, val)
			}
		case "security-backport":
			if !slices.Contains(backports, val) {
				backports = append(backports, val)
			}
		}
	}
	if scanErr := scanner.Err(); scanErr != nil {
		return "", nil, nil, nil, scanErr
	}
	return cleanPatchSubject(subject), cves, commits, backports, nil
}

func isDiffStartLine(line string) bool {
	if line == "---" {
		return true
	}
	if strings.HasPrefix(line, "--- a/") {
		return true
	}
	if strings.HasPrefix(line, "--- /dev/null") {
		return true
	}
	return strings.HasPrefix(line, "diff --git ")
}

func isHeaderContinuation(line string) bool {
	if line == "" {
		return false
	}
	return line[0] == ' ' || line[0] == '\t'
}

func cleanPatchSubject(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "[PATCH") {
		return s
	}
	_, rest, ok := strings.Cut(s, "]")
	if !ok {
		return s
	}
	return strings.TrimSpace(rest)
}

// readCompileMetadata reads include/generated/compile.h (and
// include/generated/utsversion.h if UTS_VERSION is stored there) to extract
// build-date and compiler. Missing header files leave fields empty without error.
func readCompileMetadata(buildTree string) (buildDate, compiler string, err error) {
	compilePath := filepath.Join(buildTree, "include", "generated", "compile.h")
	compileBytes, err := readOptionalBoundedFile(compilePath, maxCompileHeaderBytes)
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", compilePath, err)
	}
	macros := parseCompileHeaderMacros(compileBytes)
	compiler = macros["LINUX_COMPILER"]
	utsVersion := macros["UTS_VERSION"]

	if utsVersion == "" {
		utsPath := filepath.Join(buildTree, "include", "generated", "utsversion.h")
		utsBytes, utsErr := readOptionalBoundedFile(utsPath, maxCompileHeaderBytes)
		if utsErr != nil {
			return "", "", fmt.Errorf("read %s: %w", utsPath, utsErr)
		}
		utsMacros := parseCompileHeaderMacros(utsBytes)
		utsVersion = utsMacros["UTS_VERSION"]
	}
	if utsVersion != "" {
		buildDate = parseBuildDate(utsVersion)
	}
	return buildDate, compiler, nil
}

// parseCompileHeaderMacros extracts `#define NAME "value"` string macros from a
// Linux Kbuild header file.
func parseCompileHeaderMacros(data []byte) map[string]string {
	macros := make(map[string]string)
	if len(data) == 0 {
		return macros
	}
	for raw := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(raw)
		rest, ok := strings.CutPrefix(line, "#define")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		sep := strings.IndexAny(rest, " \t")
		if sep <= 0 {
			continue
		}
		name := rest[:sep]
		val := strings.TrimSpace(rest[sep:])
		if !strings.HasPrefix(val, `"`) {
			continue
		}
		unquoted, err := strconv.Unquote(val)
		if err != nil {
			continue
		}
		macros[name] = unquoted
	}
	return macros
}

// parseBuildDate converts the trailing timestamp in UTS_VERSION to RFC 3339 UTC
// when parseable, or preserves the trimmed UTS_VERSION string verbatim.
func parseBuildDate(utsVersion string) string {
	trimmed := strings.TrimSpace(utsVersion)
	if trimmed == "" {
		return ""
	}
	if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return parsed.UTC().Format(time.RFC3339)
	}
	fields := strings.Fields(trimmed)
	if len(fields) > 0 {
		if parsed, err := time.Parse(time.RFC3339, fields[len(fields)-1]); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	if len(fields) >= 6 {
		candidate := strings.Join(fields[len(fields)-6:], " ")
		if parsed, err := time.Parse("Mon Jan 2 15:04:05 MST 2006", candidate); err == nil {
			zone, offset := parsed.Zone()
			switch {
			case zone == "UTC", zone == "GMT", offset != 0:
				return parsed.UTC().Format(time.RFC3339)
			}
		}
	}
	return trimmed
}

// extractVmlinuxBuildID reads the lowercase hex NT_GNU_BUILD_ID from vmlinux
// using pure-Go debug/elf over PT_NOTE program headers and SHT_NOTE sections.
// Missing vmlinux returns empty string without error.
func extractVmlinuxBuildID(path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // G304: vmlinux inside the worker's own build tree
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = file.Close() }() //nolint:errcheck // read-only ELF file

	elfFile, err := elf.NewFile(file)
	if err != nil {
		return "", fmt.Errorf("parse ELF %s: %w", path, err)
	}
	defer func() { _ = elfFile.Close() }() //nolint:errcheck // wraps read-only file

	for _, prog := range elfFile.Progs {
		if prog.Type != elf.PT_NOTE {
			continue
		}
		noteData, readErr := readBoundedReader(prog.Open(), maxELFNoteBytes)
		if readErr != nil {
			return "", fmt.Errorf("read PT_NOTE from %s: %w", path, readErr)
		}
		if id, ok := parseELFNotesForBuildID(noteData, elfFile.ByteOrder); ok {
			return id, nil
		}
	}
	for _, sec := range elfFile.Sections {
		if sec.Type != elf.SHT_NOTE {
			continue
		}
		noteData, readErr := readBoundedReader(sec.Open(), maxELFNoteBytes)
		if readErr != nil {
			return "", fmt.Errorf("read SHT_NOTE %s from %s: %w", sec.Name, path, readErr)
		}
		if id, ok := parseELFNotesForBuildID(noteData, elfFile.ByteOrder); ok {
			return id, nil
		}
	}
	return "", nil
}

// parseELFNotesForBuildID scans a bounded ELF note payload (4-byte aligned, per
// Linux vmlinux and GNU binutils) for a GNU NT_GNU_BUILD_ID note.
func parseELFNotesForBuildID(data []byte, order binary.ByteOrder) (string, bool) {
	offset := 0
	for len(data)-offset >= elfNoteHeaderBytes {
		nameSize := order.Uint32(data[offset : offset+4])
		descSize := order.Uint32(data[offset+4 : offset+8])
		noteType := order.Uint32(data[offset+8 : offset+12])
		offset += elfNoteHeaderBytes

		nameAligned := alignUp4(nameSize)
		if nameAligned > uint64(len(data)-offset) {
			return "", false
		}
		nameBytes := data[offset : offset+int(nameSize)]
		offset += int(nameAligned)

		descAligned := alignUp4(descSize)
		if descAligned > uint64(len(data)-offset) {
			return "", false
		}
		descBytes := data[offset : offset+int(descSize)]
		offset += int(descAligned)

		if noteType != elfNTGNUBuildID {
			continue
		}
		if string(bytes.TrimRight(nameBytes, "\x00")) != "GNU" {
			continue
		}
		if len(descBytes) == 0 {
			continue
		}
		return hex.EncodeToString(descBytes), true
	}
	return "", false
}

func alignUp4(n uint32) uint64 {
	return (uint64(n) + (elfNoteAlign - 1)) &^ (elfNoteAlign - 1)
}

func readBoundedReader(r io.Reader, maxBytes int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxBytes))
}

func readBoundedFile(path string, maxBytes int64) ([]byte, error) {
	file, err := os.Open(path) //nolint:gosec // G304: bounded read of a worker/builder artifact path
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }() //nolint:errcheck // read-only file
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file %s exceeds %d-byte limit", path, maxBytes)
	}
	return data, nil
}

func readOptionalBoundedFile(path string, maxBytes int64) ([]byte, error) {
	data, err := readBoundedFile(path, maxBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// writeFileAtomic publishes data to path by writing a private staging file in
// the same directory, syncing it, and renaming it into place.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".kernel-manifest-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName) //nolint:errcheck // best-effort cleanup of staging temp file on error
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	success = true
	return nil
}
