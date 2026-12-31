// Design: docs/research/vpp-deployment-reference.md -- VPP bundle resolution, unpack, repair, removal, and doctor checks.
// Design: docs/architecture/vpp-direct-start.md -- how VPP can start from the bytes in the ze binary, with no unpacking.
package vpp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	envVPPEmbedDir          = "ze.test.vpp.embed-dir"
	envVPPRunDir            = "ze.test.vpp.run-dir"
	systemVPPBinaryPath     = "/usr/bin/vpp"
	bundleArchiveFileName   = "vpp-bundle.tar.zst"
	bundleDoctorFixCommand  = "ze show diagnostic " + doctorVPPBundleDamagedCode
	bundleMissingFixPackage = "Install a Ze build that carries VPP, or on an appliance remove \"vpp\": false from \"image\" in its appliance.json and build the image again, or set ZE_FOLDER to a matching bundle directory"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPEmbedDir,
	Type:        envTypeString,
	Description: "Override embedded VPP manifest/archive directory for tests",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPRunDir,
	Type:        envTypeString,
	Description: "Override VPP runtime config/start-record directory for tests",
	Private:     true,
})

func vppRunDir() string {
	if dir := strings.TrimSpace(env.Get(envVPPRunDir)); dir != "" {
		return filepath.Clean(dir)
	}
	return DefaultRunDir
}

// HasEmbeddedBundle reports whether this binary or test fixture carries an embedded VPP bundle.
func HasEmbeddedBundle() bool {
	if _, ok := EmbeddedBundleManifest(); !ok {
		return false
	}
	if _, ok := EmbeddedBundleArchive(); !ok {
		return false
	}
	return true
}

// EmbeddedBundleManifest returns the manifest JSON bytes of the embedded VPP bundle.
func EmbeddedBundleManifest() ([]byte, bool) {
	if dir := strings.TrimSpace(env.Get(envVPPEmbedDir)); dir != "" {
		data, err := os.ReadFile(filepath.Join(dir, programbundle.ManifestFileName)) //nolint:gosec // G304: test-only fixture override behind Private env key.
		if err != nil {
			return nil, false
		}
		return data, true
	}
	return compiledEmbeddedBundleManifest()
}

// EmbeddedBundleArchive returns the tar.zst archive bytes of the embedded VPP bundle.
func EmbeddedBundleArchive() ([]byte, bool) {
	if dir := strings.TrimSpace(env.Get(envVPPEmbedDir)); dir != "" {
		data, err := os.ReadFile(filepath.Join(dir, bundleArchiveFileName)) //nolint:gosec // G304: test-only fixture override behind Private env key.
		if err != nil {
			return nil, false
		}
		return data, true
	}
	return compiledEmbeddedBundleArchive()
}

func embeddedBundleManifestParsed() (*programbundle.Manifest, bool, error) {
	data, ok := EmbeddedBundleManifest()
	if !ok {
		return nil, false, nil
	}
	m, err := programbundle.ParseManifest(data)
	if err != nil {
		return nil, true, fmt.Errorf("parse embedded VPP bundle manifest: %w", err)
	}
	return m, true, nil
}

type bundleRepairState struct {
	repairsDone int
}

type bundleRefusalError struct {
	Code    string
	Message string
	Fix     string
	Cause   error
}

func (e *bundleRefusalError) Error() string {
	if e.Cause == nil {
		return e.Message
	}
	return e.Message + ": " + e.Cause.Error()
}

func (e *bundleRefusalError) Unwrap() error {
	return e.Cause
}

type resolvedBundle struct {
	Found   *programbundle.FoundBundle
	Command string
	Args    []string
}

var (
	unpackChildFn       = defaultRunUnpackChild
	systemVPPExistsFn   = defaultSystemVPPExists
	verifyBundleDirFn   = programbundle.VerifyDir
	findProgramBundleFn = programbundle.Find
	zeFolderFn          = programbundle.Folder
)

func defaultSystemVPPExists() (bool, error) {
	info, err := os.Stat(systemVPPBinaryPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !info.IsDir(), nil
}

func defaultRunUnpackChild(ctx context.Context, destDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate running ze binary for VPP unpack: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, componentVPP, "bundle", "unpack", "--dest", destDir) //nolint:gosec // G204: invokes current ze binary to unpack embedded bundle.
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err == nil {
		return nil
	}
	if strings.Contains(trimmed, programbundle.ErrInsufficientSpace.Error()) {
		return fmt.Errorf("%w: %s", programbundle.ErrInsufficientSpace, trimmed)
	}
	if strings.Contains(trimmed, programbundle.ErrReadOnlyFS.Error()) {
		return fmt.Errorf("%w: %s", programbundle.ErrReadOnlyFS, trimmed)
	}
	if trimmed == "" {
		return fmt.Errorf("child unpack failed: %w", err)
	}
	return fmt.Errorf("child unpack failed: %s (%w)", trimmed, err)
}

func expectedPinForBundle() (BundlePin, *programbundle.Manifest, error) {
	embedded, hasEmbedded, err := embeddedBundleManifestParsed()
	if err != nil {
		return BundlePin{}, nil, err
	}
	if hasEmbedded {
		return BundlePin{
			Version:      embedded.Version,
			SourceCommit: embedded.SourceCommit,
			PatchDigest:  embedded.PatchDigest,
		}, embedded, nil
	}
	return PinnedBundleIdentity(), nil, nil
}

func checkBundleIdentity(found *programbundle.Manifest, want BundlePin) error {
	if found.Version != want.Version {
		return fmt.Errorf("found bundle (%s, commit %s, patches %s), expected (%s, commit %s, patches %s)",
			found.Version, found.SourceCommit, found.PatchDigest,
			want.Version, want.SourceCommit, want.PatchDigest)
	}
	if found.SourceCommit != want.SourceCommit {
		return fmt.Errorf("found bundle (%s, commit %s, patches %s), expected (%s, commit %s, patches %s)",
			found.Version, found.SourceCommit, found.PatchDigest,
			want.Version, want.SourceCommit, want.PatchDigest)
	}
	if found.PatchDigest != want.PatchDigest {
		return fmt.Errorf("found bundle (%s, commit %s, patches %s), expected (%s, commit %s, patches %s)",
			found.Version, found.SourceCommit, found.PatchDigest,
			want.Version, want.SourceCommit, want.PatchDigest)
	}
	return nil
}

func resolveVPPBundle(ctx context.Context, settings *VPPSettings, repair *bundleRepairState) (resolvedBundle, error) {
	if settings == nil {
		return resolvedBundle{}, nil
	}

	wantPin, wantEmbedded, err := expectedPinForBundle()
	if err != nil {
		return resolvedBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "embedded VPP bundle manifest is invalid",
			Fix:     bundleDoctorFixCommand,
			Cause:   err,
		}
	}

	if wantEmbedded == nil {
		return resolveStaticVPPBundle(wantPin)
	}
	return resolveEmbeddedVPPBundle(ctx, wantPin, wantEmbedded, repair)
}

func resolveStaticVPPBundle(wantPin BundlePin) (resolvedBundle, error) {
	found, err := findProgramBundleFn(componentVPP)
	if err != nil {
		if errors.Is(err, programbundle.ErrNotFound) {
			msg := appendHostVPPStatus("this Ze binary carries no VPP bundle and none is installed in the Ze folder")
			return resolvedBundle{}, &bundleRefusalError{
				Code:    doctorVPPBundleMissingCode,
				Message: msg,
				Fix:     bundleMissingFixPackage,
				Cause:   err,
			}
		}
		return resolvedBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "VPP bundle manifest could not be read",
			Fix:     bundleDoctorFixCommand,
			Cause:   err,
		}
	}

	if idErr := checkBundleIdentity(found.Manifest, wantPin); idErr != nil {
		return resolvedBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleMismatchCode,
			Message: idErr.Error(),
			Fix:     "Rebuild the appliance image or install a Ze build matching " + wantPin.Version + " commit " + wantPin.SourceCommit,
			Cause:   idErr,
		}
	}

	if vErr := verifyBundleDirFn(found.Dir, found.Manifest); vErr != nil {
		return resolvedBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "VPP bundle integrity check failed",
			Fix:     bundleDoctorFixCommand,
			Cause:   vErr,
		}
	}

	bin, args, cmdErr := programbundle.Command(found.Dir, found.Manifest)
	if cmdErr != nil {
		return resolvedBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "VPP bundle command assembly failed",
			Fix:     bundleDoctorFixCommand,
			Cause:   cmdErr,
		}
	}
	return resolvedBundle{Found: found, Command: bin, Args: args}, nil
}

func resolveEmbeddedVPPBundle(
	ctx context.Context,
	wantPin BundlePin,
	wantEmbedded *programbundle.Manifest,
	repair *bundleRepairState,
) (resolvedBundle, error) {
	needUnpack := false
	isRepair := false
	var lastErr error

	found, findErr := findProgramBundleFn(componentVPP)
	if findErr != nil {
		needUnpack = true
		lastErr = findErr
		if !errors.Is(findErr, programbundle.ErrNotFound) {
			isRepair = true
		}
	} else if idErr := checkBundleIdentity(found.Manifest, wantPin); idErr != nil {
		needUnpack = true
		isRepair = true
		lastErr = idErr
	} else if vErr := verifyBundleDirFn(found.Dir, wantEmbedded); vErr != nil {
		needUnpack = true
		isRepair = true
		lastErr = vErr
		logger().Warn("vpp: installed bundle differs from embedded manifest, repairing once",
			"code", doctorVPPBundleDamagedCode, "fix", bundleDoctorFixCommand,
			"dir", found.Dir, "error", vErr)
	}

	if needUnpack {
		if isRepair && repair != nil && repair.repairsDone > 0 {
			return resolvedBundle{}, &bundleRefusalError{
				Code:    doctorVPPBundleDamagedCode,
				Message: "VPP bundle differs from embedded manifest again after automatic repair",
				Fix:     "Inspect " + doctorVPPBundleDamagedCode + " and reinstall the Ze package",
				Cause:   lastErr,
			}
		}
		if isRepair && repair != nil {
			repair.repairsDone++
		}
		folder, fErr := zeFolderFn()
		if fErr != nil {
			return resolvedBundle{}, &bundleRefusalError{
				Code:    doctorVPPFilesWriteCode,
				Message: "cannot determine Ze installation folder for VPP unpack",
				Fix:     "Check installation directory permissions or reinstall Ze",
				Cause:   fErr,
			}
		}
		progDir, pErr := programbundle.ProgramDir(folder, componentVPP)
		if pErr != nil {
			return resolvedBundle{}, &bundleRefusalError{
				Code:    doctorVPPFilesWriteCode,
				Message: "invalid VPP program directory",
				Fix:     "Check Ze installation folder",
				Cause:   pErr,
			}
		}
		if uErr := unpackChildFn(ctx, progDir); uErr != nil {
			return resolvedBundle{}, classifyUnpackRefusal(uErr)
		}

		found, findErr = findProgramBundleFn(componentVPP)
		if findErr != nil {
			return resolvedBundle{}, &bundleRefusalError{
				Code:    doctorVPPBundleDamagedCode,
				Message: "VPP bundle missing after unpack",
				Fix:     bundleDoctorFixCommand,
				Cause:   findErr,
			}
		}
		if vErr := verifyBundleDirFn(found.Dir, wantEmbedded); vErr != nil {
			return resolvedBundle{}, &bundleRefusalError{
				Code:    doctorVPPBundleDamagedCode,
				Message: "VPP bundle failed verification after unpack",
				Fix:     bundleDoctorFixCommand,
				Cause:   vErr,
			}
		}
	}

	bin, args, cmdErr := programbundle.Command(found.Dir, found.Manifest)
	if cmdErr != nil {
		return resolvedBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "VPP bundle command assembly failed",
			Fix:     bundleDoctorFixCommand,
			Cause:   cmdErr,
		}
	}
	return resolvedBundle{Found: found, Command: bin, Args: args}, nil
}

func classifyUnpackRefusal(err error) *bundleRefusalError {
	if errors.Is(err, programbundle.ErrInsufficientSpace) {
		return &bundleRefusalError{
			Code:    doctorVPPFilesWriteCode,
			Message: err.Error(),
			Fix:     "Free disk space on the Ze installation filesystem and recommit or restart",
			Cause:   err,
		}
	}
	if errors.Is(err, programbundle.ErrReadOnlyFS) {
		return &bundleRefusalError{
			Code:    doctorVPPFilesWriteCode,
			Message: err.Error(),
			Fix:     "Install Ze under /usr/local on systems where /usr is mounted read-only",
			Cause:   err,
		}
	}
	return &bundleRefusalError{
		Code:    doctorVPPFilesWriteCode,
		Message: "failed to unpack VPP runtime bundle",
		Fix:     "Check permissions and disk space under the Ze installation folder",
		Cause:   err,
	}
}

func removeVPPBundleRuntime() error {
	if !HasEmbeddedBundle() {
		return nil
	}
	folder, err := zeFolderFn()
	if err != nil {
		return err
	}
	progDir, err := programbundle.ProgramDir(folder, componentVPP)
	if err != nil {
		return err
	}
	runtimeDir := filepath.Join(progDir, programbundle.RuntimeSubdir)
	if _, statErr := os.Lstat(runtimeDir); errors.Is(statErr, os.ErrNotExist) {
		return nil
	}
	return os.RemoveAll(runtimeDir)
}

func vppBundleDoctorSettings(ctx diagnostic.DoctorCheckContext) (bool, error) {
	_, enabled, err := vppDoctorSettings(ctx)
	return enabled, err
}

func vppDoctorSettings(ctx diagnostic.DoctorCheckContext) (*VPPSettings, bool, error) {
	if ctx.Tree == nil {
		return nil, false, nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return nil, false, fmt.Errorf("unexpected doctor config tree type %T", ctx.Tree)
	}
	if tree == nil {
		return nil, false, nil
	}
	vppNode := tree.GetContainer(componentVPP)
	if vppNode == nil {
		return nil, false, nil
	}
	data, err := json.Marshal(vppNode.ToPluginMap())
	if err != nil {
		return nil, false, fmt.Errorf("encode vpp config: %w", err)
	}
	settings, err := ParseSettings(data)
	if err != nil {
		return nil, false, err
	}
	if !settings.Enabled {
		return settings, false, nil
	}
	return settings, true, nil
}

func vppBundleDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-bundle",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        805,
		Component:    componentVPP,
		Dependencies: []string{doctorDepConfigTree, "filesystem"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			doctorVPPBundleMissingCode,
			doctorVPPBundleMismatchCode,
			doctorVPPBundleDamagedCode,
			doctorVPPFilesWriteCode,
		},
		Check: func(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			ok, treeErr := vppBundleDoctorSettings(ctx)
			if treeErr != nil {
				return []diagnostic.Diagnostic{{
					Code:     doctorVPPBundleDamagedCode,
					Severity: diagnostic.SeverityError,
					Message:  "VPP bundle check could not read VPP configuration: " + treeErr.Error(),
					Fix:      validateCmd,
				}}
			}
			// refuse-by-default: guards vppBundleDoctorCheck -- absent or disabled VPP needs no bundle check
			if !ok {
				return nil
			}

			wantPin, wantEmbedded, err := expectedPinForBundle()
			if err != nil {
				return []diagnostic.Diagnostic{{
					Code:     doctorVPPBundleDamagedCode,
					Severity: diagnostic.SeverityError,
					Message:  "embedded VPP bundle manifest is invalid: " + err.Error(),
					Fix:      bundleDoctorFixCommand,
				}}
			}

			found, findErr := findProgramBundleFn(componentVPP)
			if findErr != nil {
				if errors.Is(findErr, programbundle.ErrNotFound) {
					if HasEmbeddedBundle() {
						msg := appendHostVPPStatus("VPP runtime bundle is not yet unpacked into the Ze folder")
						return []diagnostic.Diagnostic{{
							Code:     doctorVPPBundleMissingCode,
							Severity: diagnostic.SeverityWarning,
							Message:  msg,
							Fix:      "Start or reload Ze with vpp enabled true to unpack Ze's VPP bundle",
						}}
					}
					msg := appendHostVPPStatus("this Ze binary carries no VPP bundle and none is installed in the Ze folder")
					return []diagnostic.Diagnostic{{
						Code:     doctorVPPBundleMissingCode,
						Severity: diagnostic.SeverityError,
						Message:  msg,
						Fix:      bundleMissingFixPackage,
					}}
				}
				return []diagnostic.Diagnostic{{
					Code:     doctorVPPBundleDamagedCode,
					Severity: diagnostic.SeverityError,
					Message:  "VPP bundle manifest error: " + findErr.Error(),
					Fix:      bundleDoctorFixCommand,
				}}
			}

			if idErr := checkBundleIdentity(found.Manifest, wantPin); idErr != nil {
				return []diagnostic.Diagnostic{{
					Code:     doctorVPPBundleMismatchCode,
					Severity: diagnostic.SeverityError,
					Message:  idErr.Error(),
					Fix:      "Install or place the VPP bundle matching " + wantPin.Version + " commit " + wantPin.SourceCommit,
				}}
			}

			wantManifest := found.Manifest
			if wantEmbedded != nil {
				wantManifest = wantEmbedded
			}
			if vErr := verifyBundleDirFn(found.Dir, wantManifest); vErr != nil {
				return []diagnostic.Diagnostic{{
					Code:     doctorVPPBundleDamagedCode,
					Severity: diagnostic.SeverityError,
					Message:  vErr.Error(),
					Fix:      bundleDoctorFixCommand,
				}}
			}
			return nil
		},
	}
}

func appendHostVPPStatus(msg string) string {
	exists, err := systemVPPExistsFn()
	if err != nil {
		return msg + " (could not inspect " + systemVPPBinaryPath + ": " + err.Error() + ")"
	}
	if exists {
		return msg + " (" + systemVPPBinaryPath + " is present on host and left unused)"
	}
	return msg
}

func raiseBundleRefusalReport(refusal *bundleRefusalError) {
	if refusal == nil {
		return
	}
	switch refusal.Code {
	case doctorVPPBundleMissingCode:
		report.RaiseWarningFix(processReportSource, doctorVPPBundleMissingCode, componentVPP,
			refusal.Message, refusal.Fix, map[string]any{reportDetailErrorKey: refusal.Error()})
		logger().Error("vpp: bundle missing, leaving VPP stopped",
			"code", doctorVPPBundleMissingCode, "fix", refusal.Fix, "error", refusal.Error())
	case doctorVPPBundleMismatchCode:
		report.RaiseWarningFix(processReportSource, doctorVPPBundleMismatchCode, componentVPP,
			refusal.Message, refusal.Fix, map[string]any{reportDetailErrorKey: refusal.Error()})
		logger().Error("vpp: bundle mismatch, leaving VPP stopped",
			"code", doctorVPPBundleMismatchCode, "fix", refusal.Fix, "error", refusal.Error())
	case doctorVPPFilesWriteCode:
		report.RaiseWarningFix(processReportSource, doctorVPPFilesWriteCode, componentVPP,
			refusal.Message, refusal.Fix, map[string]any{reportDetailErrorKey: refusal.Error()})
		logger().Error("vpp: bundle write failed, leaving VPP stopped",
			"code", doctorVPPFilesWriteCode, "fix", refusal.Fix, "error", refusal.Error())
	case doctorVPPUnitMissingCode:
		report.RaiseWarningFix(processReportSource, doctorVPPUnitMissingCode, componentVPP,
			refusal.Message, refusal.Fix, map[string]any{reportDetailErrorKey: refusal.Error()})
		logger().Error("vpp: systemd template unit missing, leaving VPP stopped",
			"code", doctorVPPUnitMissingCode, "fix", refusal.Fix, "error", refusal.Error())
	case doctorVPPUnitControlCode:
		report.RaiseWarningFix(processReportSource, doctorVPPUnitControlCode, componentVPP,
			refusal.Message, refusal.Fix, map[string]any{reportDetailErrorKey: refusal.Error()})
		logger().Error("vpp: systemd unit control via polkit unavailable, leaving VPP stopped",
			"code", doctorVPPUnitControlCode, "fix", refusal.Fix, "error", refusal.Error())
	default:
		report.RaiseWarningFix(processReportSource, doctorVPPBundleDamagedCode, componentVPP,
			refusal.Message, refusal.Fix, map[string]any{reportDetailErrorKey: refusal.Error()})
		logger().Error("vpp: bundle damaged, leaving VPP stopped",
			"code", doctorVPPBundleDamagedCode, "fix", refusal.Fix, "error", refusal.Error())
	}
}
