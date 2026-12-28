// Design: docs/architecture/cli/plugin-modes.md -- effective service policy.

package systemd

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	packageInstallPrefix       = "/usr"
	errExecStartPreUnsupported = "ze.service directive ExecStartPre can change execution or config ownership; preserve the unit and inspect systemctl cat ze.service"
	errExecReloadUnsupported   = "ze.service directive ExecReload can change execution or config ownership; preserve the unit and inspect systemctl cat ze.service"
)

type nativeLoadState uint8

const (
	nativeUnitAbsent nativeLoadState = iota + 1
	nativeUnitLoaded
)

type nativeUnitIdentity struct {
	state    nativeLoadState
	fragment string
	dropins  []string
}

func (service nativeService) effectiveUnit() (nativeUnitIdentity, error) {
	data, err := service.rt.ops.output("systemctl", "show", "--property=LoadState", "--property=FragmentPath", "--property=DropInPaths", serviceName)
	if err != nil {
		return nativeUnitIdentity{}, fmt.Errorf("read effective ze.service policy: %w; inspect systemctl show ze.service before retrying", err)
	}
	var load, fragment, dropins string
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		switch key {
		case "LoadState":
			load = value
			seen[key] = true
		case "FragmentPath":
			fragment = value
			seen[key] = true
		case "DropInPaths":
			dropins = value
			seen[key] = true
		}
	}
	for _, property := range []string{"LoadState", "FragmentPath", "DropInPaths"} {
		if !seen[property] {
			return nativeUnitIdentity{}, fmt.Errorf("systemd did not report %s for ze.service; inspect systemctl show ze.service before retrying", property)
		}
	}
	identity := nativeUnitIdentity{fragment: fragment, dropins: strings.Fields(dropins)}
	switch load {
	case unitStateNotFound:
		identity.state = nativeUnitAbsent
		if fragment != "" {
			return nativeUnitIdentity{}, errors.New("systemd reports an absent Ze unit with an existing fragment; inspect systemctl show ze.service before retrying")
		}
	case "loaded":
		identity.state = nativeUnitLoaded
		if fragment != service.rt.unitPath {
			return nativeUnitIdentity{}, fmt.Errorf("effective Ze service comes from %s; preserve that owner and inspect systemctl cat ze.service", fragment)
		}
	default:
		return nativeUnitIdentity{}, fmt.Errorf("effective Ze service is %s; preserve its policy and inspect systemctl show ze.service", load)
	}
	for _, path := range identity.dropins {
		if !filepath.IsAbs(path) {
			return nativeUnitIdentity{}, errors.New("systemd reported an unsupported drop-in path; inspect systemctl cat ze.service")
		}
		if containsUnitPathUnsafeChar(path) {
			return nativeUnitIdentity{}, errors.New("systemd drop-in paths contain unsupported escapes; inspect systemctl cat ze.service")
		}
	}
	return identity, nil
}

func (service nativeService) readNativePolicy(path string) ([]byte, error) {
	if err := service.trustedExecutable(path); err != nil {
		return nil, err
	}
	info, err := service.rt.ops.lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("service policy %s is not regular; inspect systemctl cat ze.service", path)
	}
	if err := service.trustedNode(path, info); err != nil {
		return nil, err
	}
	return service.rt.ops.readFile(path)
}

func isPackageLauncher(binary string) bool {
	return binary == installlayout.LauncherPath(packageInstallPrefix)
}

func validateNativePolicy(data []byte, binary, configDir string, allowRootPreStep bool) error {
	return validateNativePolicyWithReason(data, binary, configDir, allowRootPreStep, nil)
}

func validateNativePolicyWithReason(data []byte, binary, configDir string, allowRootPreStep bool, rootPackageErr error) error {
	unit := parseServiceUnit(data)
	if unit.unsupported != "" {
		return fmt.Errorf("ze.service directive %s can change execution or config ownership; preserve the unit and inspect systemctl cat ze.service", unit.unsupported)
	}
	if err := validateNativePreStep(unit, binary, allowRootPreStep, rootPackageErr); err != nil {
		return err
	}
	if err := validateNativeReload(unit, binary, allowRootPreStep, rootPackageErr); err != nil {
		return err
	}
	if unit.execStartValue != binary+" start" {
		if unit.execStartValue != execStartShell+" -c 'trap \"\" HUP; exec "+binary+" start'" {
			return errors.New("ze.service start command has unsupported arguments; preserve the unit and inspect systemctl cat ze.service")
		}
	}
	return matchNativeUnit(unit, binary, configDir)
}

// admitsKernelModulePreStep reports whether a unit for binary is permitted to
// carry Ze's root-privileged kernel-module pre-step (Q-5 (a)). Only verified
// root-owned /usr package installs with no ReadWritePaths sandbox relaxation
// (other than the single release VPP bundle runtime path /usr/lib/ze/<release>/vpp)
// are admitted.
func admitsKernelModulePreStep(unit serviceUnitInfo, binary string, allowRootPreStep bool) bool {
	if !allowRootPreStep {
		return false
	}
	if !isPackageLauncher(binary) {
		return false
	}
	if len(unit.readWritePaths) == 0 {
		return true
	}
	if len(unit.readWritePaths) != 1 {
		return false
	}
	return isValidPackageVPPRuntimePath(unit.readWritePaths[0])
}

func isValidPackageVPPRuntimePath(path string) bool {
	if path == "" {
		return false
	}
	if containsUnitPathUnsafeChar(path) {
		return false
	}
	if strings.Contains(path, "..") {
		return false
	}
	if filepath.Clean(path) != path {
		return false
	}
	const prefix = "/usr/lib/ze/"
	const suffix = "/vpp"
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok {
		return false
	}
	release, ok := strings.CutSuffix(rest, suffix)
	if !ok {
		return false
	}
	if strings.Contains(release, "/") {
		return false
	}
	return version.IsValidRelease(release)
}

func validateNativePreStep(unit serviceUnitInfo, binary string, allowRootPreStep bool, rootPackageErr error) error {
	if len(unit.execStartPreValues) == 0 {
		return nil
	}
	if len(unit.execStartPreValues) != 1 {
		return errors.New(errExecStartPreUnsupported)
	}
	if unit.execStartPreValues[0] != KernelModuleLoadCommand(binary) {
		return errors.New(errExecStartPreUnsupported)
	}
	if !admitsKernelModulePreStep(unit, binary, allowRootPreStep) {
		return rootPreStepRefusal(directiveExecStartPre, rootPackageErr)
	}
	return nil
}

func validateNativeReload(unit serviceUnitInfo, binary string, allowRootPreStep bool, rootPackageErr error) error {
	if len(unit.execReloadValues) == 0 {
		return nil
	}
	want := KernelModuleLoadCommand(binary)
	if isPackagedReloadSequence(unit.execReloadValues, want) {
		if !admitsKernelModulePreStep(unit, binary, allowRootPreStep) {
			return rootPreStepRefusal(directiveExecReload, rootPackageErr)
		}
		return nil
	}
	for _, value := range unit.execReloadValues {
		if value == want {
			return errors.New(errExecReloadUnsupported)
		}
		if hasSystemdPrivilegePrefix(value) {
			return errors.New(errExecReloadUnsupported)
		}
	}
	return nil
}

func isPackagedReloadSequence(values []string, wantPreStep string) bool {
	if len(values) != 2 {
		return false
	}
	if values[0] != wantPreStep {
		return false
	}
	return values[1] == execReloadSIGHUP
}

func rootPreStepRefusal(directive string, rootPackageErr error) error {
	if rootPackageErr != nil {
		return fmt.Errorf("ze.service directive %s runs as root and is only allowed for root-owned /usr package installs (%w); preserve the unit and inspect systemctl cat ze.service", directive, rootPackageErr)
	}
	return fmt.Errorf("ze.service directive %s runs as root and is only allowed for root-owned /usr package installs; preserve the unit and inspect systemctl cat ze.service", directive)
}

// hasSystemdPrivilegePrefix reports whether a systemd Exec* command value
// carries a privilege-elevation prefix (+ or !) before its executable path.
func hasSystemdPrivilegePrefix(value string) bool {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return false
	}
	cmd := strings.Trim(fields[0], `"'`)
	for i := range len(cmd) {
		switch cmd[i] {
		case '+', '!':
			return true
		case '-', '@', ':':
			continue
		default:
			return false
		}
	}
	return false
}
