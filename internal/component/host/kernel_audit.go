// Design: docs/architecture/host/inventory.md -- kernel audit schema, procfs/sysfs collector, and parsers
// Related: kernel_audit_verify.go -- manifest reader, /lib/modules and /boot probes, and verifier
// Related: kernel_audit_linux.go -- Linux DetectKernelAudit entry point
// Related: kernel_audit_other.go -- non-Linux DetectKernelAudit stub
// Related: show_system_kernel.go -- EvaluateShowSystemKernel view and get evaluator
// Related: kernel_linux.go -- DetectKernel sharing CPU microcode and security-flag helpers

package host

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/redact"
)

const (
	// KernelManifestPath is the fixed root-slot path of the Ze appliance kernel
	// build provenance manifest.
	KernelManifestPath = "/etc/ze/kernel-manifest.json"

	// KernelManifestSchemaVersion is the only manifest schema version accepted.
	KernelManifestSchemaVersion = 1

	// Explicit read bounds for kernel audit files (Risks R-1, R-4, R-5).
	maxKernelManifestBytes   = 1 << 20   // 1 MiB
	maxKernelNotesBytes      = 64 << 10  // 64 KiB
	maxKernelConfigBytes     = 4 << 20   // 4 MiB
	maxKernelMitigationBytes = 4 << 10   // 4 KiB
	maxKernelProcFileBytes   = 64 << 10  // 64 KiB
	maxKernelBootImageBytes  = 128 << 20 // 128 MiB

	// ELF NT_GNU_BUILD_ID note header constants.
	elfNoteHeaderBytes    = 12
	elfNoteTypeGNUBuildID = 3

	// Installation modes reported by KernelAudit.InstallationMode.
	KernelInstallModeAppliance   = "appliance"
	KernelInstallModeHostManaged = "host-managed"

	// Provenance statuses reported by KernelProvenance.Status.
	KernelProvenancePresent   = "present"
	KernelProvenanceAbsent    = "absent"
	KernelProvenanceMalformed = "malformed"

	// Overall verification statuses reported by KernelVerification.Status.
	KernelVerifyVerified     = "verified"
	KernelVerifyMismatch     = "mismatch"
	KernelVerifyUnverifiable = "unverifiable"

	// Per-check verification statuses reported by KernelCheck.Status.
	KernelCheckMatch        = "match"
	KernelCheckMismatch     = "mismatch"
	KernelCheckUnavailable  = "unavailable"
	KernelCheckUnverifiable = "unverifiable"

	// Normalized mitigation statuses reported by KernelMitigation.Status.
	KernelMitigationNotAffected = "not-affected"
	KernelMitigationMitigated   = "mitigated"
	KernelMitigationVulnerable  = "vulnerable"
	KernelMitigationUnknown     = strUnknown

	// Canonical unavailable item paths for runtime collection.
	itemRuntimeRelease      = "runtime.release"
	itemRuntimeVersion      = "runtime.version"
	itemRuntimeCommandLine  = "runtime.command-line"
	itemRuntimeTainted      = "runtime.tainted"
	itemRuntimeMicrocode    = "runtime.microcode-revision"
	itemRuntimeFlags        = "runtime.security-flags"
	itemRuntimeBuildID      = "runtime.build-id"
	itemRuntimeConfigSHA256 = "runtime.config-sha256"
	itemRuntimeMitigations  = "runtime.mitigations"

	// Canonical JSON field names shared by verification and status/summary views.
	kernelFieldRelease      = "release"
	kernelFieldArchitecture = "architecture"
	kernelFieldMachine      = "machine"
	kernelFieldStatus       = "status"
	kernelFieldBuildID      = "build-id"
	kernelFieldConfigSHA256 = "config-sha256"

	kernelArchAMD64      = "amd64"
	kernelArchARM64      = "arm64"
	kernelMachineX8664   = "x86_64"
	kernelMachineAArch64 = "aarch64"
)

var (
	gnuNoteName = []byte("GNU\x00")

	// archSecurityFlags are the CPU flags that reflect kernel-relevant
	// security posture. The set is intentionally small; operators care
	// about "is IBT on" more than the full /proc/cpuinfo flags blob.
	archSecurityFlags = []string{
		"smep", "smap", "ibt", "user_shstk", "ibrs", "ibrs_enhanced", "ssbd",
	}

	weekdayPrefixes = [...]string{
		"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat",
	}
)

// KernelAudit is the typed operational document returned by
// `show system kernel`. Runtime facts read dynamically from `/proc` and `/sys`
// stay strictly separated from build-time provenance read from
// `/etc/ze/kernel-manifest.json`.
type KernelAudit struct {
	InstallationMode string              `json:"installation-mode"`
	Runtime          KernelRuntime       `json:"runtime"`
	Provenance       KernelProvenance    `json:"provenance"`
	Verification     KernelVerification  `json:"verification"`
	Unavailable      []KernelUnavailable `json:"unavailable"`
}

// KernelRuntime holds live facts collected dynamically from `/proc`, `/sys`,
// and `uname` for the currently running Linux kernel.
type KernelRuntime struct {
	Release             string             `json:"release"`
	Version             string             `json:"version"`
	Architecture        string             `json:"architecture"`
	Machine             string             `json:"machine"`
	BuildID             string             `json:"build-id,omitempty"`
	BuildDate           string             `json:"build-date,omitempty"`
	Compiler            string             `json:"compiler,omitempty"`
	ConfigSHA256        string             `json:"config-sha256,omitempty"`
	CommandLine         string             `json:"command-line"`
	CommandLineRedacted bool               `json:"command-line-redacted"`
	Tainted             *uint64            `json:"tainted,omitempty"`
	MicrocodeRevision   string             `json:"microcode-revision,omitempty"`
	SecurityFlags       []string           `json:"security-flags"`
	Mitigations         []KernelMitigation `json:"mitigations"`
}

// KernelMitigation is one dynamically discovered entry under
// `/sys/devices/system/cpu/vulnerabilities/*`.
type KernelMitigation struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// KernelProvenance holds build-time metadata read from
// `/etc/ze/kernel-manifest.json` on Ze appliances. On externally managed hosts
// Status is "absent" and Reason explains why.
type KernelProvenance struct {
	Status            string                   `json:"status"`
	ManifestPath      string                   `json:"manifest-path"`
	Reason            string                   `json:"reason,omitempty"`
	SchemaVersion     int                      `json:"schema-version,omitempty"`
	KernelRelease     string                   `json:"kernel-release,omitempty"`
	Architecture      string                   `json:"architecture,omitempty"`
	BuildID           string                   `json:"build-id,omitempty"`
	BuildDate         string                   `json:"build-date,omitempty"`
	Compiler          string                   `json:"compiler,omitempty"`
	ConfigSHA256      string                   `json:"config-sha256,omitempty"`
	VmlinuzSHA256     string                   `json:"vmlinuz-sha256,omitempty"`
	UpstreamVersion   string                   `json:"upstream-version,omitempty"`
	SourceURL         string                   `json:"source-url,omitempty"`
	SourceSHA256      string                   `json:"source-sha256,omitempty"`
	SourceRevision    string                   `json:"source-revision,omitempty"`
	Builder           string                   `json:"builder,omitempty"`
	Profile           string                   `json:"profile,omitempty"`
	Patches           []KernelPatch            `json:"patches"`
	SecurityBackports []KernelSecurityBackport `json:"security-backports"`
}

// KernelPatch describes one ordered patch applied during the runtime kernel build.
type KernelPatch struct {
	Name              string   `json:"name"`
	SHA256            string   `json:"sha256"`
	Subject           string   `json:"subject,omitempty"`
	SecurityBackports []string `json:"security-backports,omitempty"`
}

// KernelSecurityBackport records one explicit CVE or security backport header
// carried by an applied kernel patch. Backports are never inferred from the
// kernel version string.
type KernelSecurityBackport struct {
	ID             string `json:"id"`
	Patch          string `json:"patch"`
	UpstreamCommit string `json:"upstream-commit,omitempty"`
	Description    string `json:"description,omitempty"`
}

// KernelVerification holds the comparison between running kernel facts,
// build provenance, and installed root/boot artifacts.
type KernelVerification struct {
	Status        string              `json:"status"`
	Checks        []KernelCheck       `json:"checks"`
	Discrepancies []KernelDiscrepancy `json:"discrepancies"`
}

// KernelCheck records the outcome of one verification comparison.
type KernelCheck struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Runtime  string `json:"runtime,omitempty"`
	Expected string `json:"expected,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// KernelDiscrepancy records one concrete mismatch between runtime and expected
// kernel identity or artifacts.
type KernelDiscrepancy struct {
	Field    string `json:"field"`
	Runtime  string `json:"runtime,omitempty"`
	Expected string `json:"expected,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// KernelUnavailable records one kernel audit fact that could not be collected
// or verified, together with the reason.
type KernelUnavailable struct {
	Item   string `json:"item"`
	Reason string `json:"reason"`
}

// DetectKernelAuditFromRootForTest collects a complete KernelAudit snapshot
// under root using only bounded read-only file operations. It exists so
// cross-package tests on non-Linux hosts can drive synthetic `/proc`, `/sys`,
// `/etc/ze/kernel-manifest.json`, `/lib/modules`, and `/boot` trees.
func DetectKernelAuditFromRootForTest(root, arch, machine string, platform PlatformType) (*KernelAudit, error) {
	return detectKernelAuditFromRoot(root, arch, machine, platform)
}

// detectKernelAuditFromRoot collects a complete KernelAudit snapshot by reading
// `/proc`, `/sys`, `/etc/ze/kernel-manifest.json`, `/lib/modules`, and mounted
// `/boot` under root using only bounded read-only file operations.
func detectKernelAuditFromRoot(root, arch, machine string, platform PlatformType) (*KernelAudit, error) {
	if root == "" {
		root = "/"
	}
	if machine == "" {
		machine = archToMachine(arch)
	}

	audit := &KernelAudit{
		Runtime: KernelRuntime{
			Architecture:  arch,
			Machine:       machine,
			SecurityFlags: []string{},
			Mitigations:   []KernelMitigation{},
		},
		Unavailable: []KernelUnavailable{},
	}

	procDir := filepath.Join(root, "proc")
	sysDir := filepath.Join(root, "sys")

	collectKernelProcBasics(procDir, &audit.Runtime, &audit.Unavailable)
	collectKernelCPUFields(filepath.Join(procDir, "cpuinfo"), &audit.Runtime, &audit.Unavailable)

	buildID, buildIDReason := readKernelBuildID(filepath.Join(sysDir, "kernel", "notes"))
	if buildIDReason == "" {
		audit.Runtime.BuildID = buildID
	} else {
		audit.Unavailable = append(audit.Unavailable, KernelUnavailable{
			Item:   itemRuntimeBuildID,
			Reason: buildIDReason,
		})
	}

	configSHA, configReason := readKernelConfigSHA256(filepath.Join(procDir, "config.gz"))
	if configReason == "" {
		audit.Runtime.ConfigSHA256 = configSHA
	} else {
		audit.Unavailable = append(audit.Unavailable, KernelUnavailable{
			Item:   itemRuntimeConfigSHA256,
			Reason: configReason,
		})
	}

	mitigations, mitUnavail := readKernelMitigations(
		filepath.Join(sysDir, "devices", "system", "cpu", "vulnerabilities"),
	)
	audit.Runtime.Mitigations = mitigations
	audit.Unavailable = append(audit.Unavailable, mitUnavail...)

	manifestPath := filepath.Join(root, "etc", "ze", "kernel-manifest.json")
	audit.Provenance = readKernelManifest(manifestPath)
	audit.InstallationMode = classifyKernelInstallMode(platform, audit.Provenance.Status, audit.Runtime.Release, root)

	modules, modulesErr := listInstalledModules(filepath.Join(root, "lib", "modules"))
	bootProbe := probeBootDirectory(root)

	ver, verUnavail := verifyKernelAudit(&audit.Runtime, &audit.Provenance, modules, modulesErr, bootProbe)
	audit.Verification = ver
	audit.Unavailable = append(audit.Unavailable, verUnavail...)

	return audit, nil
}

// parseELFBuildID parses a bounded little-endian ELF note section (such as
// Linux `/sys/kernel/notes`) and returns the lowercase hex `NT_GNU_BUILD_ID`
// descriptor. It handles 4-byte aligned notes on both amd64 and arm64 and
// rejects empty, truncated, or oversized (> 64 KiB) inputs without panicking.
func parseELFBuildID(notes []byte) (string, error) {
	if len(notes) == 0 {
		return "", errors.New("ELF notes are empty")
	}
	if len(notes) > maxKernelNotesBytes {
		return "", errors.New("ELF notes exceed 64 KiB limit")
	}

	offset := 0
	for offset < len(notes) {
		if len(notes)-offset < elfNoteHeaderBytes {
			return "", errors.New("truncated ELF note header")
		}
		nameSz := uint64(binary.LittleEndian.Uint32(notes[offset : offset+4]))
		descSz := uint64(binary.LittleEndian.Uint32(notes[offset+4 : offset+8]))
		noteType := binary.LittleEndian.Uint32(notes[offset+8 : offset+12])
		offset += elfNoteHeaderBytes

		remaining := uint64(len(notes) - offset)
		if nameSz > remaining {
			return "", errors.New("truncated ELF note name")
		}
		nameBytes := notes[offset : offset+int(nameSz)]
		namePadded := (nameSz + 3) &^ 3
		if namePadded > remaining {
			return "", errors.New("truncated ELF note name padding")
		}

		descStart := offset + int(namePadded)
		remAfterName := uint64(len(notes) - descStart)
		if descSz > remAfterName {
			return "", errors.New("truncated ELF note descriptor")
		}
		descBytes := notes[descStart : descStart+int(descSz)]

		if noteType == elfNoteTypeGNUBuildID {
			if bytes.Equal(nameBytes, gnuNoteName) {
				if len(descBytes) == 0 {
					return "", errors.New("GNU build-id note has empty payload")
				}
				return hex.EncodeToString(descBytes), nil
			}
		}

		descPadded := (descSz + 3) &^ 3
		if descPadded > remAfterName {
			return "", errors.New("truncated ELF note descriptor padding")
		}
		offset = descStart + int(descPadded)
	}

	return "", errors.New("NT_GNU_BUILD_ID note not found")
}

// parseProcVersion extracts the compiler/toolchain description and build date
// from a Linux `/proc/version` banner. It handles nested parentheses in GCC
// and Clang compiler strings on both amd64 and arm64, formatting parseable
// timestamps as RFC 3339 UTC and preserving unparseable date strings verbatim.
func parseProcVersion(banner string) (compiler, buildDate string) {
	trimmed := strings.TrimSpace(banner)
	if trimmed == "" {
		return "", ""
	}

	_, end1, ok := findBalancedParenGroup(trimmed, 0)
	if !ok {
		return "", ""
	}
	start2, end2, ok := findBalancedParenGroup(trimmed, end1+1)
	if !ok {
		return "", ""
	}

	compiler = strings.TrimSpace(trimmed[start2+1 : end2])
	remainder := strings.TrimSpace(trimmed[end2+1:])
	buildDate = parseProcVersionBuildDate(remainder)
	return compiler, buildDate
}

// normalizeMitigationStatus maps a raw `/sys/devices/system/cpu/vulnerabilities/*`
// string to one of `not-affected`, `mitigated`, `vulnerable`, or `unknown`.
// Callers keep the verbatim kernel text in `KernelMitigation.Detail`.
func normalizeMitigationStatus(detail string) string {
	lower := strings.ToLower(strings.TrimSpace(detail))
	if lower == "" {
		return KernelMitigationUnknown
	}

	// Strip optional subsystem prefix such as "KVM: " (used by itlb_multihit).
	check := strings.TrimSpace(strings.TrimPrefix(lower, "kvm:"))
	switch {
	case hasMitigationKeyword(check, "not affected"):
		return KernelMitigationNotAffected
	case hasMitigationKeyword(check, "vulnerable"):
		return KernelMitigationVulnerable
	case check == "processor vulnerable":
		return KernelMitigationVulnerable
	case hasMitigationKeyword(check, "mitigation"):
		return KernelMitigationMitigated
	case hasMitigationKeyword(check, "mitigated"):
		return KernelMitigationMitigated
	default:
		return KernelMitigationUnknown
	}
}

func collectKernelProcBasics(procDir string, rt *KernelRuntime, unavailable *[]KernelUnavailable) {
	if raw, ok, reason := readProcTextFile(filepath.Join(procDir, "sys", "kernel", "osrelease"), "/proc/sys/kernel/osrelease"); ok {
		rt.Release = raw
	} else {
		*unavailable = append(*unavailable, KernelUnavailable{Item: itemRuntimeRelease, Reason: reason})
	}

	if raw, ok, reason := readProcTextFile(filepath.Join(procDir, "version"), "/proc/version"); ok {
		rt.Version = raw
		rt.Compiler, rt.BuildDate = parseProcVersion(raw)
	} else {
		*unavailable = append(*unavailable, KernelUnavailable{Item: itemRuntimeVersion, Reason: reason})
	}

	if raw, ok, reason := readProcTextFile(filepath.Join(procDir, "cmdline"), "/proc/cmdline"); ok {
		rt.CommandLine, rt.CommandLineRedacted = redact.KernelCmdline(raw)
	} else {
		*unavailable = append(*unavailable, KernelUnavailable{Item: itemRuntimeCommandLine, Reason: reason})
	}

	if raw, ok, reason := readProcTextFile(filepath.Join(procDir, "sys", "kernel", "tainted"), "/proc/sys/kernel/tainted"); ok {
		val, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			*unavailable = append(*unavailable, KernelUnavailable{
				Item:   itemRuntimeTainted,
				Reason: "invalid kernel taint mask: " + raw,
			})
		} else {
			rt.Tainted = &val
		}
	} else {
		*unavailable = append(*unavailable, KernelUnavailable{Item: itemRuntimeTainted, Reason: reason})
	}
}

func collectKernelCPUFields(cpuinfoPath string, rt *KernelRuntime, unavailable *[]KernelUnavailable) {
	if rev, err := readMicrocodeRevision(cpuinfoPath); err == nil {
		rt.MicrocodeRevision = rev
	} else if !errors.Is(err, fs.ErrNotExist) {
		*unavailable = append(*unavailable, KernelUnavailable{
			Item:   itemRuntimeMicrocode,
			Reason: "unable to read /proc/cpuinfo: " + err.Error(),
		})
	}

	if rawFlags, err := readCPUFlags(cpuinfoPath); err == nil {
		flags := filterSecurityFlags(rawFlags)
		if len(flags) > 0 {
			rt.SecurityFlags = flags
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		*unavailable = append(*unavailable, KernelUnavailable{
			Item:   itemRuntimeFlags,
			Reason: "unable to read /proc/cpuinfo: " + err.Error(),
		})
	}
}

func readProcTextFile(path, label string) (string, bool, string) {
	data, exceeded, err := readBoundedFile(path, maxKernelProcFileBytes)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, label + " not found"
		}
		return "", false, "unable to read " + label + ": " + err.Error()
	}
	if exceeded {
		return "", false, label + " exceeds size limit"
	}
	return strings.TrimSpace(string(data)), true, ""
}

func readKernelBuildID(path string) (string, string) {
	data, exceeded, err := readBoundedFile(path, maxKernelNotesBytes)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", "/sys/kernel/notes not found"
		}
		return "", "unable to read /sys/kernel/notes: " + err.Error()
	}
	if exceeded {
		return "", "ELF notes exceed 64 KiB limit"
	}
	buildID, parseErr := parseELFBuildID(data)
	if parseErr != nil {
		return "", parseErr.Error()
	}
	return buildID, ""
}

func readKernelConfigSHA256(path string) (string, string) {
	f, err := os.Open(path) //nolint:gosec // caller-scoped /proc/config.gz path
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", "/proc/config.gz not found"
		}
		return "", "unable to open /proc/config.gz: " + err.Error()
	}
	defer func() { _ = f.Close() }()
	return hashKernelConfigGZ(f)
}

func hashKernelConfigGZ(r io.Reader) (string, string) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return "", "unable to decompress /proc/config.gz: " + err.Error()
	}
	defer func() { _ = gz.Close() }()

	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(gz, maxKernelConfigBytes+1))
	if err != nil {
		return "", "corrupt /proc/config.gz stream: " + err.Error()
	}
	if n == 0 {
		return "", "decompressed /proc/config.gz is empty"
	}
	if n > maxKernelConfigBytes {
		return "", "decompressed /proc/config.gz exceeds 4 MiB limit"
	}
	return hex.EncodeToString(h.Sum(nil)), ""
}

func readKernelMitigations(dir string) ([]KernelMitigation, []KernelUnavailable) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		reason := "unable to read vulnerability mitigations: " + err.Error()
		if errors.Is(err, fs.ErrNotExist) {
			reason = "/sys/devices/system/cpu/vulnerabilities not found"
		}
		return []KernelMitigation{}, []KernelUnavailable{{
			Item:   itemRuntimeMitigations,
			Reason: reason,
		}}
	}

	mitigations := make([]KernelMitigation, 0, len(entries))
	var unavail []KernelUnavailable
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		detail, readErr := readOneMitigationFile(filepath.Join(dir, name))
		if readErr != nil {
			unavail = append(unavail, KernelUnavailable{
				Item:   itemRuntimeMitigations + "." + name,
				Reason: readErr.Error(),
			})
			continue
		}
		mitigations = append(mitigations, KernelMitigation{
			Name:   name,
			Status: normalizeMitigationStatus(detail),
			Detail: detail,
		})
	}
	return mitigations, unavail
}

func readOneMitigationFile(path string) (string, error) {
	data, exceeded, err := readBoundedFile(path, maxKernelMitigationBytes)
	if err != nil {
		return "", err
	}
	if exceeded {
		return "", errors.New("mitigation entry exceeds 4 KiB limit")
	}
	return strings.TrimSpace(string(data)), nil
}

func classifyKernelInstallMode(platform PlatformType, provStatus, release, root string) string {
	if platform == PlatformGokrazy {
		return KernelInstallModeAppliance
	}
	if provStatus != KernelProvenanceAbsent {
		return KernelInstallModeAppliance
	}
	if kernelrelease.IsZe(release) {
		if ro, err := isRootMountReadOnly(root); err == nil {
			if ro {
				return KernelInstallModeAppliance
			}
		}
	}
	return KernelInstallModeHostManaged
}

func isRootMountReadOnly(root string) (bool, error) {
	data, exceeded, err := readBoundedFile(filepath.Join(root, "proc", "mounts"), maxKernelProcFileBytes)
	if err != nil {
		return false, err
	}
	if exceeded {
		return false, errors.New("/proc/mounts exceeds size limit")
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if fields[1] != "/" {
			continue
		}
		for opt := range strings.SplitSeq(fields[3], ",") {
			if opt == "ro" {
				return true, nil
			}
		}
	}
	return false, nil
}

func readBoundedFile(path string, maxBytes int64) (data []byte, exceeded bool, err error) {
	f, err := os.Open(path) //nolint:gosec // caller-scoped kernel audit path
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()

	buf, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(buf)) > maxBytes {
		return nil, true, nil
	}
	return buf, false, nil
}

func findBalancedParenGroup(s string, from int) (start, end int, ok bool) {
	if from >= len(s) {
		return 0, 0, false
	}
	idx := strings.IndexByte(s[from:], '(')
	if idx < 0 {
		return 0, 0, false
	}
	start = from + idx
	depth := 0
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return start, i, true
			}
		}
	}
	return 0, 0, false
}

func parseProcVersionBuildDate(utsVersion string) string {
	if utsVersion == "" {
		return ""
	}
	rawDate := extractBuildDateSubstring(utsVersion)
	if rawDate == "" {
		return ""
	}
	normalized := collapseSpaces(rawDate)

	// First try layouts carrying an explicit numeric UTC offset or RFC 3339.
	numericLayouts := [...]string{
		time.RFC3339,
		time.RFC1123Z,
		"Mon Jan 2 15:04:05 -0700 2006",
	}
	for _, layout := range numericLayouts {
		if t, err := time.Parse(layout, normalized); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}

	// Named-zone layouts: format as UTC only when the zone is UTC/GMT or has a
	// resolved non-zero offset so unknown abbreviations never silently turn into Z.
	namedLayouts := [...]string{
		"Mon Jan 2 15:04:05 MST 2006",
		time.RFC1123,
	}
	for _, layout := range namedLayouts {
		t, err := time.Parse(layout, normalized)
		if err != nil {
			continue
		}
		zone, offset := t.Zone()
		if zone == "UTC" {
			return t.UTC().Format(time.RFC3339)
		}
		if zone == "GMT" {
			return t.UTC().Format(time.RFC3339)
		}
		if offset != 0 {
			return t.UTC().Format(time.RFC3339)
		}
		return rawDate
	}

	return rawDate
}

func extractBuildDateSubstring(utsVersion string) string {
	for i := range len(utsVersion) {
		if i > 0 {
			if utsVersion[i-1] != ' ' {
				continue
			}
		}
		rest := utsVersion[i:]
		if startsWithWeekday(rest) {
			return strings.TrimSpace(rest)
		}
		if looksLikeISODate(rest) {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func startsWithWeekday(s string) bool {
	if len(s) < 4 {
		return false
	}
	prefix := s[:3]
	sep := s[3]
	if sep != ' ' {
		if sep != ',' {
			return false
		}
	}
	for _, day := range weekdayPrefixes {
		if prefix == day {
			return true
		}
	}
	return false
}

func looksLikeISODate(s string) bool {
	if len(s) < 10 {
		return false
	}
	if s[4] != '-' {
		return false
	}
	if s[7] != '-' {
		return false
	}
	for _, idx := range [...]int{0, 1, 2, 3, 5, 6, 8, 9} {
		if s[idx] < '0' {
			return false
		}
		if s[idx] > '9' {
			return false
		}
	}
	return true
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func hasMitigationKeyword(s, keyword string) bool {
	if !strings.HasPrefix(s, keyword) {
		return false
	}
	if len(s) == len(keyword) {
		return true
	}
	switch s[len(keyword)] {
	case ':', ';', ' ', ',':
		return true
	default:
		return false
	}
}

func archToMachine(arch string) string {
	switch arch {
	case kernelArchAMD64:
		return kernelMachineX8664
	case kernelArchARM64:
		return kernelMachineAArch64
	default:
		return arch
	}
}

// readMicrocodeRevision returns the first `microcode` value found in
// /proc/cpuinfo. All cores report the same revision on uniform CPUs;
// on hybrid parts the first is the boot CPU which is representative.
func readMicrocodeRevision(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // caller-scoped /proc/cpuinfo path
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		k, v, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == "microcode" {
			return strings.TrimSpace(v), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", nil
}

// readCPUFlags returns the first `flags` value found in /proc/cpuinfo
// split on whitespace. All cores share the same flags list on uniform
// CPUs; the boot CPU's flags are representative.
func readCPUFlags(path string) ([]string, error) {
	f, err := os.Open(path) //nolint:gosec // caller-scoped /proc/cpuinfo path
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		k, v, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == "flags" {
			return strings.Fields(strings.TrimSpace(v)), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, nil
}

// filterSecurityFlags keeps only the archSecurityFlags that are
// actually present, sorted for stable JSON output.
func filterSecurityFlags(all []string) []string {
	var out []string
	for _, f := range archSecurityFlags {
		if slices.Contains(all, f) {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}
