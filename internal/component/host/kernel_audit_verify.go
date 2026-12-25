// Design: docs/architecture/host/inventory.md -- kernel manifest reader, /lib/modules and /boot probes, and verifier
// Related: kernel_audit.go -- KernelAudit types and detectKernelAuditFromRoot

package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// Verification check names.
	checkManifestRelease      = "manifest-release"
	checkManifestArchitecture = "manifest-architecture"
	checkManifestBuildID      = "manifest-build-id"
	checkManifestConfigSHA256 = "manifest-config-sha256"
	checkManifestProvenance   = "manifest-provenance"
	checkInstalledModules     = "installed-modules"
	checkInstalledBootImage   = "installed-boot-image"

	// Canonical unavailable item paths for verification probes.
	itemVerifyModules   = "verification.installed-modules"
	itemVerifyBootImage = "verification.installed-boot-image"

	kernelBootPrefixVmlinuz  = "vmlinuz-"
	kernelBootPrefixVmlinux  = "vmlinux-"
	kernelBootPrefixImage    = "Image-"
	kernelBootPrefixBZImage  = "bzImage-"
	kernelMsgManifestAbsent  = "kernel manifest not found"
	kernelMsgReleaseUnavail  = "running kernel release unavailable"
	kernelMsgMissingModules  = "running kernel release is missing from /lib/modules"
	kernelMsgBootUnavail     = "mounted /boot image unavailable"
	kernelMsgNoBootImage     = "no recognizable kernel image found in /boot"
	kernelMsgManifestMissing = "kernel manifest missing required field(s): "
)

// bootImageProbe captures read-only observations from a mounted `/boot`
// directory. Unmounted or absent `/boot` directories report available=false
// with reason populated; raw block devices are never opened.
type bootImageProbe struct {
	available bool
	reason    string
	images    []bootImageEntry
}

// bootImageEntry describes one readable kernel image file found under `/boot`.
type bootImageEntry struct {
	name    string
	release string
	sha256  string
}

type kernelManifestFile struct {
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
	Builder           string                   `json:"builder,omitempty"`
	Profile           string                   `json:"profile,omitempty"`
	Patches           []KernelPatch            `json:"patches"`
	SecurityBackports []KernelSecurityBackport `json:"security-backports"`
}

// readKernelManifest reads and validates `/etc/ze/kernel-manifest.json` from
// path with a strict 1 MiB byte cap. Missing files return Status "absent";
// empty, unreadable, oversized, invalid JSON, unsupported schema versions, or
// manifests missing required fields return Status "malformed" with Reason set.
func readKernelManifest(path string) KernelProvenance {
	base := KernelProvenance{
		ManifestPath:      KernelManifestPath,
		Patches:           []KernelPatch{},
		SecurityBackports: []KernelSecurityBackport{},
	}

	data, exceeded, err := readBoundedFile(path, maxKernelManifestBytes)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			base.Status = KernelProvenanceAbsent
			base.Reason = kernelMsgManifestAbsent
			return base
		}
		base.Status = KernelProvenanceMalformed
		base.Reason = "unable to read kernel manifest: " + err.Error()
		return base
	}
	if exceeded {
		base.Status = KernelProvenanceMalformed
		base.Reason = "kernel manifest exceeds 1 MiB size limit"
		return base
	}
	if len(data) == 0 {
		base.Status = KernelProvenanceMalformed
		base.Reason = "kernel manifest is empty"
		return base
	}

	var mf kernelManifestFile
	if err := json.Unmarshal(data, &mf); err != nil {
		base.Status = KernelProvenanceMalformed
		base.Reason = "invalid kernel manifest JSON: " + err.Error()
		return base
	}
	if mf.SchemaVersion != KernelManifestSchemaVersion {
		var tb textbuf.Buffer
		tb.Str("unsupported kernel manifest schema-version ").
			Int(int64(mf.SchemaVersion)).
			Str(" (expected ").
			Int(KernelManifestSchemaVersion).
			Byte(')')
		base.Status = KernelProvenanceMalformed
		base.Reason = tb.String()
		return base
	}

	missing := missingManifestFields(&mf)
	if len(missing) > 0 {
		base.Status = KernelProvenanceMalformed
		base.Reason = kernelMsgManifestMissing + textbuf.Join(missing, ", ")
		return base
	}

	patches := mf.Patches
	if patches == nil {
		patches = []KernelPatch{}
	}
	backports := mf.SecurityBackports
	if backports == nil {
		backports = []KernelSecurityBackport{}
	}

	base.Status = KernelProvenancePresent
	base.SchemaVersion = mf.SchemaVersion
	base.KernelRelease = mf.KernelRelease
	base.Architecture = mf.Architecture
	base.BuildID = mf.BuildID
	base.BuildDate = mf.BuildDate
	base.Compiler = mf.Compiler
	base.ConfigSHA256 = mf.ConfigSHA256
	base.VmlinuzSHA256 = mf.VmlinuzSHA256
	base.UpstreamVersion = mf.UpstreamVersion
	base.SourceURL = mf.SourceURL
	base.SourceSHA256 = mf.SourceSHA256
	base.SourceRevision = mf.SourceRevision
	base.Builder = mf.Builder
	base.Profile = mf.Profile
	base.Patches = patches
	base.SecurityBackports = backports
	return base
}

// verifyKernelAudit compares live runtime kernel facts against build
// provenance, `/lib/modules`, and any mounted `/boot` image observations.
// Unmounted `/boot` is recorded as `unavailable` (never `match`); when the
// manifest is present and every manifest check matches with zero discrepancies,
// overall verification status is `verified`.
func verifyKernelAudit(
	rt *KernelRuntime,
	prov *KernelProvenance,
	installedModules []string,
	modulesErr error,
	probe bootImageProbe,
) (KernelVerification, []KernelUnavailable) {
	if rt == nil {
		rt = &KernelRuntime{}
	}
	if prov == nil {
		prov = &KernelProvenance{
			Status:       KernelProvenanceAbsent,
			ManifestPath: KernelManifestPath,
			Reason:       kernelMsgManifestAbsent,
		}
	}

	checks := make([]KernelCheck, 0, 6)
	discrepancies := []KernelDiscrepancy{}
	unavailable := []KernelUnavailable{}

	manifestAllMatch := evaluateManifestChecks(rt, prov, &checks, &discrepancies)
	evaluateInstalledModulesCheck(rt.Release, installedModules, modulesErr, &checks, &discrepancies, &unavailable)
	evaluateBootImageCheck(rt.Release, prov, probe, &checks, &discrepancies, &unavailable)

	status := KernelVerifyUnverifiable
	switch {
	case prov.Status == KernelProvenanceMalformed:
		status = KernelVerifyMismatch
	case len(discrepancies) > 0:
		status = KernelVerifyMismatch
	case prov.Status == KernelProvenancePresent && manifestAllMatch:
		status = KernelVerifyVerified
	}

	return KernelVerification{
		Status:        status,
		Checks:        checks,
		Discrepancies: discrepancies,
	}, unavailable
}

func evaluateManifestChecks(
	rt *KernelRuntime,
	prov *KernelProvenance,
	checks *[]KernelCheck,
	discrepancies *[]KernelDiscrepancy,
) bool {
	switch prov.Status {
	case KernelProvenancePresent:
		okRelease := appendExactFieldCheck(
			checks, discrepancies,
			checkManifestRelease, kernelFieldRelease,
			rt.Release, prov.KernelRelease,
			false,
			"running kernel release differs from manifest",
			"runtime release unavailable",
			"manifest does not specify kernel-release",
		)
		okArch := appendExactFieldCheck(
			checks, discrepancies,
			checkManifestArchitecture, kernelFieldArchitecture,
			rt.Architecture, prov.Architecture,
			false,
			"running kernel architecture differs from manifest",
			"runtime architecture unavailable",
			"manifest does not specify architecture",
		)
		okBuildID := appendExactFieldCheck(
			checks, discrepancies,
			checkManifestBuildID, kernelFieldBuildID,
			rt.BuildID, prov.BuildID,
			true,
			"running kernel build-id differs from manifest",
			"runtime build-id unavailable",
			"manifest does not specify build-id",
		)
		okConfig := appendExactFieldCheck(
			checks, discrepancies,
			checkManifestConfigSHA256, kernelFieldConfigSHA256,
			rt.ConfigSHA256, prov.ConfigSHA256,
			true,
			"running kernel config SHA-256 differs from manifest",
			"runtime config-sha256 unavailable",
			"manifest does not specify config-sha256",
		)
		return okRelease && okArch && okBuildID && okConfig
	case KernelProvenanceMalformed:
		*checks = append(*checks, KernelCheck{
			Name:   checkManifestProvenance,
			Status: KernelCheckMismatch,
			Detail: prov.Reason,
		})
		*discrepancies = append(*discrepancies, KernelDiscrepancy{
			Field:  "provenance",
			Detail: prov.Reason,
		})
		return false
	default:
		reason := prov.Reason
		if reason == "" {
			reason = kernelMsgManifestAbsent
		}
		*checks = append(*checks,
			KernelCheck{Name: checkManifestRelease, Status: KernelCheckUnverifiable, Runtime: rt.Release, Detail: reason},
			KernelCheck{Name: checkManifestArchitecture, Status: KernelCheckUnverifiable, Runtime: rt.Architecture, Detail: reason},
			KernelCheck{Name: checkManifestBuildID, Status: KernelCheckUnverifiable, Runtime: rt.BuildID, Detail: reason},
			KernelCheck{Name: checkManifestConfigSHA256, Status: KernelCheckUnverifiable, Runtime: rt.ConfigSHA256, Detail: reason},
		)
		return false
	}
}

func appendExactFieldCheck(
	checks *[]KernelCheck,
	discrepancies *[]KernelDiscrepancy,
	checkName, fieldName, runtimeVal, expectedVal string,
	caseInsensitive bool,
	mismatchDetail, missingRuntimeDetail, missingExpectedDetail string,
) bool {
	if expectedVal == "" {
		*checks = append(*checks, KernelCheck{
			Name:    checkName,
			Status:  KernelCheckUnverifiable,
			Runtime: runtimeVal,
			Detail:  missingExpectedDetail,
		})
		return false
	}
	if runtimeVal == "" {
		*checks = append(*checks, KernelCheck{
			Name:     checkName,
			Status:   KernelCheckUnverifiable,
			Expected: expectedVal,
			Detail:   missingRuntimeDetail,
		})
		return false
	}
	equal := runtimeVal == expectedVal
	if caseInsensitive {
		equal = strings.EqualFold(runtimeVal, expectedVal)
	}
	if equal {
		*checks = append(*checks, KernelCheck{
			Name:     checkName,
			Status:   KernelCheckMatch,
			Runtime:  runtimeVal,
			Expected: expectedVal,
		})
		return true
	}
	*checks = append(*checks, KernelCheck{
		Name:     checkName,
		Status:   KernelCheckMismatch,
		Runtime:  runtimeVal,
		Expected: expectedVal,
		Detail:   mismatchDetail,
	})
	*discrepancies = append(*discrepancies, KernelDiscrepancy{
		Field:    fieldName,
		Runtime:  runtimeVal,
		Expected: expectedVal,
		Detail:   mismatchDetail,
	})
	return false
}

func evaluateInstalledModulesCheck(
	release string,
	installedModules []string,
	modulesErr error,
	checks *[]KernelCheck,
	discrepancies *[]KernelDiscrepancy,
	unavailable *[]KernelUnavailable,
) {
	if modulesErr != nil {
		reason := "unable to read /lib/modules: " + modulesErr.Error()
		if errors.Is(modulesErr, fs.ErrNotExist) {
			reason = "/lib/modules directory not found"
		}
		*checks = append(*checks, KernelCheck{
			Name:    checkInstalledModules,
			Status:  KernelCheckUnavailable,
			Runtime: release,
			Detail:  reason,
		})
		*unavailable = append(*unavailable, KernelUnavailable{
			Item:   itemVerifyModules,
			Reason: reason,
		})
		return
	}
	if len(installedModules) == 0 {
		const reason = "/lib/modules contains no installed kernel module directories"
		*checks = append(*checks, KernelCheck{
			Name:    checkInstalledModules,
			Status:  KernelCheckUnavailable,
			Runtime: release,
			Detail:  reason,
		})
		*unavailable = append(*unavailable, KernelUnavailable{
			Item:   itemVerifyModules,
			Reason: reason,
		})
		return
	}
	if release == "" {
		*checks = append(*checks, KernelCheck{
			Name:     checkInstalledModules,
			Status:   KernelCheckUnverifiable,
			Expected: textbuf.Join(installedModules, ", "),
			Detail:   kernelMsgReleaseUnavail,
		})
		return
	}
	if slices.Contains(installedModules, release) {
		*checks = append(*checks, KernelCheck{
			Name:     checkInstalledModules,
			Status:   KernelCheckMatch,
			Runtime:  release,
			Expected: release,
			Detail:   "matching module directory found under /lib/modules",
		})
		return
	}
	expected := textbuf.Join(installedModules, ", ")
	*checks = append(*checks, KernelCheck{
		Name:     checkInstalledModules,
		Status:   KernelCheckMismatch,
		Runtime:  release,
		Expected: expected,
		Detail:   kernelMsgMissingModules,
	})
	*discrepancies = append(*discrepancies, KernelDiscrepancy{
		Field:    checkInstalledModules,
		Runtime:  release,
		Expected: expected,
		Detail:   kernelMsgMissingModules,
	})
}

func evaluateBootImageCheck(
	release string,
	prov *KernelProvenance,
	probe bootImageProbe,
	checks *[]KernelCheck,
	discrepancies *[]KernelDiscrepancy,
	unavailable *[]KernelUnavailable,
) {
	if !probe.available {
		recordBootImageUnavailable(probe.reason, checks, unavailable)
		return
	}
	if len(probe.images) == 0 {
		recordBootImageUnavailable(probe.reason, checks, unavailable)
		return
	}

	if prov.Status == KernelProvenancePresent {
		if prov.VmlinuzSHA256 != "" {
			if evaluateBootImageBySHA256(prov.VmlinuzSHA256, probe.images, checks, discrepancies) {
				return
			}
		}
	}

	evaluateBootImageByRelease(release, probe.images, checks, discrepancies, unavailable)
}

func recordBootImageUnavailable(
	reason string,
	checks *[]KernelCheck,
	unavailable *[]KernelUnavailable,
) {
	if reason == "" {
		reason = kernelMsgBootUnavail
	}
	*checks = append(*checks, KernelCheck{
		Name:   checkInstalledBootImage,
		Status: KernelCheckUnavailable,
		Detail: reason,
	})
	*unavailable = append(*unavailable, KernelUnavailable{
		Item:   itemVerifyBootImage,
		Reason: reason,
	})
}

func evaluateBootImageBySHA256(
	expectedSHA string,
	images []bootImageEntry,
	checks *[]KernelCheck,
	discrepancies *[]KernelDiscrepancy,
) bool {
	hashed := make([]bootImageEntry, 0, len(images))
	for _, img := range images {
		if img.sha256 == "" {
			continue
		}
		hashed = append(hashed, img)
		if strings.EqualFold(img.sha256, expectedSHA) {
			*checks = append(*checks, KernelCheck{
				Name:     checkInstalledBootImage,
				Status:   KernelCheckMatch,
				Runtime:  img.sha256,
				Expected: expectedSHA,
				Detail:   "mounted /boot image " + img.name + " matches manifest vmlinuz-sha256",
			})
			return true
		}
	}
	if len(hashed) == 0 {
		return false
	}
	actual := hashed[0].sha256
	detail := "mounted /boot image " + hashed[0].name + " SHA-256 differs from manifest vmlinuz-sha256"
	*checks = append(*checks, KernelCheck{
		Name:     checkInstalledBootImage,
		Status:   KernelCheckMismatch,
		Runtime:  actual,
		Expected: expectedSHA,
		Detail:   detail,
	})
	*discrepancies = append(*discrepancies, KernelDiscrepancy{
		Field:    checkInstalledBootImage,
		Runtime:  actual,
		Expected: expectedSHA,
		Detail:   detail,
	})
	return true
}

func evaluateBootImageByRelease(
	release string,
	images []bootImageEntry,
	checks *[]KernelCheck,
	discrepancies *[]KernelDiscrepancy,
	unavailable *[]KernelUnavailable,
) {
	releases := make([]string, 0, len(images))
	for _, img := range images {
		if img.release == "" {
			continue
		}
		if img.release == release {
			*checks = append(*checks, KernelCheck{
				Name:     checkInstalledBootImage,
				Status:   KernelCheckMatch,
				Runtime:  release,
				Expected: img.release,
				Detail:   "mounted /boot image " + img.name + " matches running release",
			})
			return
		}
		releases = append(releases, img.release)
	}
	if len(releases) == 0 {
		recordBootImageUnavailable("no release-versioned kernel image or manifest digest available to compare /boot", checks, unavailable)
		return
	}
	if release == "" {
		*checks = append(*checks, KernelCheck{
			Name:     checkInstalledBootImage,
			Status:   KernelCheckUnverifiable,
			Expected: textbuf.Join(releases, ", "),
			Detail:   kernelMsgReleaseUnavail,
		})
		return
	}
	expected := textbuf.Join(releases, ", ")
	const detail = "running kernel release does not match installed kernel image(s) in /boot"
	*checks = append(*checks, KernelCheck{
		Name:     checkInstalledBootImage,
		Status:   KernelCheckMismatch,
		Runtime:  release,
		Expected: expected,
		Detail:   detail,
	})
	*discrepancies = append(*discrepancies, KernelDiscrepancy{
		Field:    checkInstalledBootImage,
		Runtime:  release,
		Expected: expected,
		Detail:   detail,
	})
}

func listInstalledModules(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	modules := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		modules = append(modules, entry.Name())
	}
	slices.Sort(modules)
	return modules, nil
}

func probeBootDirectory(root string) bootImageProbe {
	bootDir := filepath.Join(root, "boot")
	entries, err := os.ReadDir(bootDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return bootImageProbe{available: false, reason: "/boot directory not present"}
		}
		return bootImageProbe{available: false, reason: "unable to read /boot: " + err.Error()}
	}
	if len(entries) == 0 {
		return bootImageProbe{available: false, reason: "/boot is empty or unmounted"}
	}

	var images []bootImageEntry
	for _, entry := range entries {
		name := entry.Name()
		ok, release := parseBootImageName(name)
		if !ok {
			continue
		}
		fullPath := filepath.Join(bootDir, name)
		info, statErr := os.Stat(fullPath)
		if statErr != nil {
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		sha, _ := hashBootImageFile(fullPath)
		images = append(images, bootImageEntry{
			name:    name,
			release: release,
			sha256:  sha,
		})
	}
	if len(images) == 0 {
		return bootImageProbe{available: false, reason: kernelMsgNoBootImage}
	}
	return bootImageProbe{available: true, images: images}
}

func parseBootImageName(name string) (ok bool, release string) {
	switch name {
	case "vmlinuz", "vmlinux", "Image", "bzImage":
		return true, ""
	}
	switch {
	case strings.HasPrefix(name, kernelBootPrefixVmlinuz):
		rel := strings.TrimPrefix(name, kernelBootPrefixVmlinuz)
		return rel != "", rel
	case strings.HasPrefix(name, kernelBootPrefixVmlinux):
		rel := strings.TrimPrefix(name, kernelBootPrefixVmlinux)
		return rel != "", rel
	case strings.HasPrefix(name, kernelBootPrefixImage):
		rel := strings.TrimPrefix(name, kernelBootPrefixImage)
		return rel != "", rel
	case strings.HasPrefix(name, kernelBootPrefixBZImage):
		rel := strings.TrimPrefix(name, kernelBootPrefixBZImage)
		return rel != "", rel
	default:
		return false, ""
	}
}

func hashBootImageFile(path string) (string, bool) {
	f, err := os.Open(path) //nolint:gosec // caller-scoped /boot image path
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxKernelBootImageBytes+1))
	if err != nil {
		return "", false
	}
	if n == 0 {
		return "", false
	}
	if n > maxKernelBootImageBytes {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

func missingManifestFields(mf *kernelManifestFile) []string {
	type reqField struct {
		name string
		val  string
	}
	required := [...]reqField{
		{"kernel-release", mf.KernelRelease},
		{kernelFieldArchitecture, mf.Architecture},
		{kernelFieldConfigSHA256, mf.ConfigSHA256},
		{"vmlinuz-sha256", mf.VmlinuzSHA256},
		{"upstream-version", mf.UpstreamVersion},
		{"source-url", mf.SourceURL},
		{"source-sha256", mf.SourceSHA256},
		{"source-revision", mf.SourceRevision},
	}
	missing := make([]string, 0, len(required))
	for _, f := range required {
		if strings.TrimSpace(f.val) == "" {
			missing = append(missing, f.name)
		}
	}
	return missing
}
