// Design: docs/research/vpp-deployment-reference.md -- VPP systemd unit, polkit readiness checks, and unit naming.

package vpp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	envVPPSystemdMode = "ze.test.vpp.systemd"
	envVPPSystemdRoot = "ze.test.vpp.systemd-root"
	envVPPUnitName    = "ze.test.vpp.unit-name"

	vppUnitTemplateFile    = "ze-vpp@.service"
	vppPolkitRuleFile      = "50-ze-vpp.rules"
	vppStartRecordFile     = "start-record"
	vppInstallFix          = "sudo ze install systemd"
	polkitFix              = "Install polkitd (>= 0.106) and run sudo ze install systemd"
	vppSystemdModeDisabled = "false"
	doctorDepFilesystem    = "filesystem"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPSystemdMode,
	Type:        envTypeString,
	Description: "Override systemd unit supervision mode for tests (on, off)",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPSystemdRoot,
	Type:        envTypeString,
	Description: "Override root prefix for VPP systemd unit and polkit rule checks in tests",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPUnitName,
	Type:        envTypeString,
	Description: "Override ze-vpp@<release>.service unit name for tests",
	Private:     true,
})

var (
	detectVPPPlatformFn = host.DetectPlatform
	systemdLookPathFn   = exec.LookPath
	polkitVersionFn     = queryPolkitVersion
	vppExecutableFn     = os.Executable
)

func vppSystemdRoot() string {
	if root := strings.TrimSpace(env.Get(envVPPSystemdRoot)); root != "" {
		return filepath.Clean(root)
	}
	return "/"
}

func vppUsesSystemdUnit() bool {
	switch strings.ToLower(strings.TrimSpace(env.Get(envVPPSystemdMode))) {
	case "on", "true", "1":
		return true
	case "off", vppSystemdModeDisabled, "0":
		return false
	}
	if runtime.GOOS != "linux" {
		return false
	}
	platform, err := detectVPPPlatformFn()
	if err == nil && platform != nil {
		if platform.Type == host.PlatformGokrazy {
			return false
		}
		if platform.Type == host.PlatformContainer {
			return false
		}
	}
	root := vppSystemdRoot()
	systemdRun := filepath.Join(root, "run", "systemd", "system")
	// refuse-by-default: guards runConfiguredVPPWithRepair -- host without /run/systemd/system uses direct child supervision
	if _, err := os.Stat(systemdRun); err != nil {
		return false
	}
	// refuse-by-default: guards runConfiguredVPPWithRepair -- host without systemctl uses direct child supervision
	if _, err := systemdLookPathFn("systemctl"); err != nil {
		return false
	}
	return true
}

func checkVPPUnitSetup() *bundleRefusalError {
	root := vppSystemdRoot()
	unitFound := false
	for _, rel := range []string{
		filepath.Join("etc", "systemd", "system", vppUnitTemplateFile),
		filepath.Join("usr", "lib", "systemd", "system", vppUnitTemplateFile),
		filepath.Join("lib", "systemd", "system", vppUnitTemplateFile),
	} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			unitFound = true
			break
		}
	}
	if !unitFound {
		return &bundleRefusalError{
			Code:    doctorVPPUnitMissingCode,
			Message: "VPP systemd template unit ze-vpp@.service is missing",
			Fix:     vppInstallFix,
			Cause:   errors.New("ze-vpp@.service not found"),
		}
	}

	ruleFound := false
	for _, rel := range []string{
		filepath.Join("etc", "polkit-1", "rules.d", vppPolkitRuleFile),
		filepath.Join("usr", "share", "polkit-1", "rules.d", vppPolkitRuleFile),
	} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			ruleFound = true
			break
		}
	}
	if !ruleFound {
		return &bundleRefusalError{
			Code:    doctorVPPUnitControlCode,
			Message: "VPP polkit authorization rule " + vppPolkitRuleFile + " is missing",
			Fix:     vppInstallFix,
			Cause:   errors.New("polkit rule missing"),
		}
	}

	verOut, err := polkitVersionFn()
	if err != nil {
		return &bundleRefusalError{
			Code:    doctorVPPUnitControlCode,
			Message: "polkit is unavailable so user ze cannot control ze-vpp@.service",
			Fix:     polkitFix,
			Cause:   err,
		}
	}
	if ok, parseErr := polkitSupportsJSRules(verOut); parseErr != nil {
		return &bundleRefusalError{
			Code:    doctorVPPUnitControlCode,
			Message: "cannot parse polkit version: " + parseErr.Error(),
			Fix:     polkitFix,
			Cause:   parseErr,
		}
	} else if !ok {
		return &bundleRefusalError{
			Code:    doctorVPPUnitControlCode,
			Message: "polkit version " + strings.TrimSpace(verOut) + " is older than 0.106 and lacks JS rules support",
			Fix:     polkitFix,
			Cause:   errors.New("polkit < 0.106"),
		}
	}
	return nil
}

func queryPolkitVersion() (string, error) {
	if _, err := systemdLookPathFn("pkcheck"); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(context.Background(), "pkcheck", "--version")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func polkitSupportsJSRules(versionOutput string) (bool, error) {
	fields := strings.Fields(versionOutput)
	if len(fields) == 0 {
		return false, errors.New("empty polkit version output")
	}
	raw := fields[len(fields)-1]
	majorStr, minorStr, hasDot := strings.Cut(raw, ".")
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return false, fmt.Errorf("unexpected polkit major version %q", majorStr)
	}
	if major > 0 {
		return true, nil
	}
	if !hasDot {
		return false, fmt.Errorf("unexpected polkit version %q without minor component", raw)
	}
	minorPart, _, _ := strings.Cut(minorStr, "-")
	minor, err := strconv.Atoi(minorPart)
	if err != nil {
		return false, fmt.Errorf("unexpected polkit minor version %q", minorStr)
	}
	if major > 0 {
		return true, nil
	}
	return minor >= 106, nil
}

func resolveVPPUnitName() (string, error) {
	if override := strings.TrimSpace(env.Get(envVPPUnitName)); override != "" {
		return override, nil
	}
	exe, err := vppExecutableFn()
	if err == nil {
		resolved, evalErr := filepath.EvalSymlinks(exe)
		if evalErr == nil {
			if _, rel, ok := installlayout.PrefixFromBinary(resolved); ok && version.IsValidRelease(rel) {
				return "ze-vpp@" + rel + ".service", nil
			}
		}
	}
	if rel := strings.TrimSpace(version.Short()); rel != "" {
		for field := range strings.FieldsSeq(rel) {
			if version.IsValidRelease(field) {
				return "ze-vpp@" + field + ".service", nil
			}
		}
	}
	return "", errors.New("ze binary does not carry a YY.WW.DR release name for ze-vpp@<release>.service")
}

func manifestFileSHA256(found *programbundle.FoundBundle) (string, error) {
	if found == nil {
		return "", errors.New("resolved VPP bundle is nil")
	}
	data, err := os.ReadFile(filepath.Clean(filepath.Join(found.Dir, programbundle.ManifestFileName))) //nolint:gosec // G304: validated bundle manifest path
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func vppUnitDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-unit",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        806,
		Component:    componentVPP,
		Dependencies: []string{doctorDepConfigTree, doctorDepFilesystem},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			doctorVPPUnitMissingCode,
			doctorVPPUnitControlCode,
			doctorVPPOutsideUnitCode,
			doctorVPPNotOursCode,
		},
		Check: func(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			var findings []diagnostic.Diagnostic
			warnings := report.Warnings()
			for i := range warnings {
				w := &warnings[i]
				if w.Source != processReportSource {
					continue
				}
				switch w.Code {
				case doctorVPPOutsideUnitCode, doctorVPPNotOursCode:
				default:
					continue
				}
				msg := w.Message
				if detail, ok := w.Detail[reportDetailErrorKey].(string); ok && detail != "" {
					msg += ": " + detail
				}
				findings = append(findings, diagnostic.Diagnostic{
					Code:     w.Code,
					Severity: diagnostic.SeverityWarning,
					Message:  msg,
					Fix:      w.Fix,
				})
			}
			_, ok, treeErr := vppBundleDoctorSettings(ctx)
			if treeErr != nil {
				return findings
			}
			// refuse-by-default: guards vppUnitDoctorCheck -- absent, disabled, or external VPP needs no systemd unit check
			if !ok {
				return findings
			}
			if !vppUsesSystemdUnit() {
				return findings
			}
			refusal := checkVPPUnitSetup()
			if refusal == nil {
				return findings
			}
			return append(findings, diagnostic.Diagnostic{
				Code:     refusal.Code,
				Severity: diagnostic.SeverityError,
				Message:  refusal.Message,
				Fix:      refusal.Fix,
			})
		},
	}
}
