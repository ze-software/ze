// Design: docs/features/ai-first.md -- the readiness check this plugin owns
// Overview: register.go -- the init() that installs the registration below
// Related: unit.go -- the unit file this check reads back
//
// The check lived in internal/component/doctor as checkSystemdServiceInstall
// and the runner reached it by writing its name out. It reads the unit
// `ze install systemd` writes, at the path unit.go declares, so it belongs to
// the package that writes that unit (ai/patterns/registration.md, "Doctor
// Check Registry"): a build without this plugin installs no unit and owes no
// judgement over one.

package systemd

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// doctorServiceUnitEnv points the check at a unit file other than
// defaultUnitPath, for the functional tests that write one under tmpfs.
const doctorServiceUnitEnv = "ze.test.doctor.service-unit"

var _ = env.MustRegister(env.EnvEntry{
	Key:         doctorServiceUnitEnv,
	Type:        env.TypeString,
	Description: "Override ze.service unit path for doctor functional tests",
	Private:     true,
})

// doctorServiceStopEnv names a file holding the `systemctl show` stop settings
// answer the stop check reads in place of the host's systemd, so a functional
// test that sets doctorServiceUnitEnv judges its own unit and never the host's
// ze.service.
const doctorServiceStopEnv = "ze.test.doctor.service-stop"

var _ = env.MustRegister(env.EnvEntry{
	Key:         doctorServiceStopEnv,
	Type:        env.TypeString,
	Description: "File holding the systemctl show stop settings for doctor functional tests",
	Private:     true,
})

// doctorServiceQueryEnv names a file holding the 12-property `systemctl show`
// answer for effective unit discovery, allowing functional tests to exercise
// the live effective-unit path without a host systemd instance.
const doctorServiceQueryEnv = "ze.test.doctor.service-query"

var _ = env.MustRegister(env.EnvEntry{
	Key:         doctorServiceQueryEnv,
	Type:        env.TypeString,
	Description: "File holding the systemctl show effective-unit properties for doctor functional tests",
	Private:     true,
})

const (
	serviceQueryTimeout  = 2 * time.Second
	serviceQueryMaxBytes = 64 * 1024
	vendorUnitPath       = "/usr/lib/systemd/system/" + serviceName
	packageBinPath       = "/usr/bin/ze"
	localShadowBinPath   = "/usr/local/bin/ze"
	unitStateMasked      = "masked"

	directiveExecStart           = "ExecStart"
	directiveUser                = "User"
	directiveGroup               = "Group"
	propLoadState                = "LoadState"
	propFragmentPath             = "FragmentPath"
	propDropInPaths              = "DropInPaths"
	propTimeoutStopUSec          = "TimeoutStopUSec"
	propKillMode                 = "KillMode"
	propRestart                  = "Restart"
	propSuccessExitStatus        = "SuccessExitStatus"
	propRestartForceExitStatus   = "RestartForceExitStatus"
	propRestartPreventExitStatus = "RestartPreventExitStatus"

	serviceShowQueryCmd = "systemctl show -p " + propLoadState + " -p " + propFragmentPath + " -p " + propDropInPaths +
		" -p " + directiveExecStart + " -p " + directiveUser + " -p " + directiveGroup +
		" -p " + propTimeoutStopUSec + " -p " + propKillMode + " -p " + propRestart +
		" -p " + propSuccessExitStatus + " -p " + propRestartForceExitStatus + " -p " + propRestartPreventExitStatus +
		" " + serviceName
)

// The probes the check makes against the host, each a variable so a test can
// stand in a host that lacks the unit, the binary, the user or the group, or
// whose systemd reports other effective settings.
var (
	readServiceUnitFile   = os.ReadFile
	statServiceExecutable = os.Stat
	statServiceUnit       = os.Stat
	statLocalShadow       = func(path string) (os.FileInfo, error) { return statServiceExecutable(path) }
	lookupServiceUser     = user.Lookup
	lookupServiceGroup    = user.LookupGroup
	showServiceStop       = queryServiceStop
	showServiceUnit       = queryServiceUnit
)

// serviceDoctorCheck is the registration register.go installs.
//
// Order 110 reproduces the sequence the doctor runner printed before the check
// moved onto the registry: it ran after the store-integrity check and before
// the machine-id check, registered at 100 and 120
// (internal/component/doctor/doctor_checks.go).
//
// Platforms carries the wildcard on purpose. The check reads the platform off
// its context and answers nothing on gokrazy and in a container, and it still
// runs when detection failed and the platform is nil, which a platform list
// would stop.
func serviceDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "systemd-service",
		Phase:        diagnostic.DoctorPhasePreConfig,
		Order:        110,
		Component:    "systemd",
		Dependencies: []string{"filesystem"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			codeDoctorServiceUnit,
			codeDoctorServiceQuery,
			codeDoctorServiceExecutable,
			codeDoctorServiceUser,
			codeDoctorServiceGroup,
			codeDoctorServiceStop,
			codeDoctorServiceRestart,
		},
		Check: checkServiceInstall,
	}
}

type serviceUnitInfo struct {
	execStartPre       []string
	execStartPreValues []string
	execStart          string
	execReload         []string
	execReloadValues   []string
	readWritePaths     []string
	user               string
	group              string
	workingDir         string
	configDir          string
	execStartValue     string
	unsupported        string
}

// checkServiceInstall inspects the effective systemd unit (and any ordered
// drop-ins) and reports an ExecStartPre, ExecStart, ExecReload, User, Group,
// stop setting, restart policy, or query failure.
//
// When doctorServiceUnitEnv is set, it reads that static unit path and
// doctorServiceStopEnv for offline test compatibility. Otherwise it queries
// systemd once via showServiceUnit. On gokrazy and in a container there is no
// host systemd to read, so those platforms are skipped.
func checkServiceInstall(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	platform := ctx.Platform
	if platform != nil && (platform.Type == host.PlatformGokrazy || platform.Type == host.PlatformContainer) {
		return nil
	}

	if unitPath := env.Get(doctorServiceUnitEnv); unitPath != "" {
		return checkStaticServiceUnit(unitPath)
	}
	return checkEffectiveServiceUnit()
}

func checkStaticServiceUnit(unitPath string) []diagnostic.Diagnostic {
	data, err := readServiceUnitFile(unitPath)
	if err != nil {
		// refuse-by-default: guards serviceDoctorCheck -- an absent unit file means ze systemd service is not installed
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return []diagnostic.Diagnostic{unreadableServiceUnitDiag(unitPath, err)}
	}

	unit := parseServiceUnit(data)
	var diags []diagnostic.Diagnostic
	for _, executable := range unit.execStartPre {
		diags = append(diags, checkServiceExecutable(unitPath, directiveExecStartPre, executable)...)
	}
	diags = append(diags, checkServiceExecutable(unitPath, directiveExecStart, unit.execStart)...)
	for _, executable := range unit.execReload {
		diags = append(diags, checkServiceExecutable(unitPath, directiveExecReload, executable)...)
	}
	diags = append(diags, checkServicePolicy(unitPath)...)
	if unit.user != "" {
		diags = append(diags, checkServiceUser(unitPath, unit.user)...)
	}
	if unit.group != "" {
		diags = append(diags, checkServiceGroup(unitPath, unit.group)...)
	}
	return diags
}

func unreadableServiceUnitDiag(unitPath string, err error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     codeDoctorServiceUnit,
		Fix:      cmdInstallSystemd,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("systemd service unit cannot be read: ").Str(unitPath).Str(": ").Err(err).String(),
		Path:     unitPath,
	}
}

func checkEffectiveServiceUnit() []diagnostic.Diagnostic {
	output, err := showServiceUnit()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return serviceQueryCommandMissing()
		}
		return []diagnostic.Diagnostic{serviceQueryFailure(defaultUnitPath, err)}
	}

	props := parseServiceShowProperties(output)
	if !props.hasLoadState {
		return []diagnostic.Diagnostic{serviceQueryFailure(defaultUnitPath, errors.New("systemctl show output omitted LoadState"))}
	}
	if props.loadState == unitStateNotFound {
		if props.fragmentPath == "" {
			// refuse-by-default: guards serviceDoctorCheck -- LoadState=not-found without FragmentPath means no ze.service is installed
			return nil
		}
		return []diagnostic.Diagnostic{serviceQueryFailure(props.fragmentPath, errors.New("systemctl reported LoadState=not-found with a non-empty FragmentPath"))}
	}
	if props.loadState == unitStateMasked {
		// refuse-by-default: guards serviceDoctorCheck -- an administrator masked ze.service (/dev/null), which must stay silent
		return nil
	}
	if props.fragmentPath == "" {
		return []diagnostic.Diagnostic{serviceQueryFailure(defaultUnitPath, errors.New("systemctl reported no FragmentPath for loaded ze.service"))}
	}

	effectivePath := props.fragmentPath
	var diags []diagnostic.Diagnostic
	var unit serviceUnitInfo
	fragmentReadable := false

	fragmentData, err := readServiceUnitFile(props.fragmentPath)
	if err != nil {
		diags = append(diags, unreadableServiceUnitDiag(props.fragmentPath, err))
	} else {
		fragmentReadable = true
		parseServiceUnitInto(&unit, fragmentData)
	}

	for _, dropInPath := range props.dropInPaths {
		dropInData, dropInErr := readServiceUnitFile(dropInPath)
		if dropInErr != nil {
			diags = append(diags, unreadableServiceUnitDiag(dropInPath, dropInErr))
			continue
		}
		parseServiceUnitInto(&unit, dropInData)
	}

	for _, executable := range unit.execStartPre {
		diags = append(diags, checkServiceExecutable(effectivePath, directiveExecStartPre, executable)...)
	}

	effectiveExec := unit.execStart
	if effectiveExec == "" {
		effectiveExec = parseSystemctlShowExecStart(props.execStart)
	}
	if fragmentReadable || effectiveExec != "" {
		diags = append(diags, checkServiceExecutable(effectivePath, directiveExecStart, effectiveExec)...)
	}

	if effectiveExec == packageBinPath {
		diags = append(diags, checkLocalBinaryShadow()...)
	}

	for _, executable := range unit.execReload {
		diags = append(diags, checkServiceExecutable(effectivePath, directiveExecReload, executable)...)
	}

	diags = append(diags, checkServiceStopOutput(effectivePath, output)...)
	diags = append(diags, checkServiceRestartOutput(effectivePath, output)...)

	effectiveUser := unit.user
	if props.user != "" {
		effectiveUser = props.user
	}
	effectiveGroup := unit.group
	if props.group != "" {
		effectiveGroup = props.group
	}
	if effectiveUser != "" {
		diags = append(diags, checkServiceUser(effectivePath, effectiveUser)...)
	}
	if effectiveGroup != "" {
		diags = append(diags, checkServiceGroup(effectivePath, effectiveGroup)...)
	}
	return diags
}

func checkLocalBinaryShadow() []diagnostic.Diagnostic {
	info, err := statLocalShadow(localShadowBinPath)
	// refuse-by-default: guards checkEffectiveServiceUnit -- absent /usr/local/bin/ze produces no shadow warning
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		var tb textbuf.Buffer
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceExecutable,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.Str("cannot stat ").Str(localShadowBinPath).Str(" while checking PATH shadow: ").Err(err).String(),
			Path:     localShadowBinPath,
			Fix:      "which -a ze",
		}}
	}
	if info.IsDir() {
		return nil
	}
	if info.Mode().Perm()&0o111 == 0 {
		return nil
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorServiceExecutable,
		Severity: diagnostic.SeverityWarning,
		Message: tb.Str("executable ").Str(localShadowBinPath).
			Str(" shadows packaged ").Str(packageBinPath).
			Str(" in default PATH while systemd runs ").Str(packageBinPath).
			Str("; run `which -a ze` to inspect PATH order and remove any redundant /usr/local/bin/ze").String(),
		Path: localShadowBinPath,
		Fix:  "which -a ze",
	}}
}

type serviceShowProperties struct {
	hasLoadState bool
	loadState    string
	fragmentPath string
	dropInPaths  []string
	execStart    string
	user         string
	group        string
}

func parseServiceShowProperties(output []byte) serviceShowProperties {
	var props serviceShowProperties
	for line := range strings.SplitSeq(string(output), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case propLoadState:
			props.hasLoadState = true
			props.loadState = value
		case propFragmentPath:
			props.fragmentPath = value
		case propDropInPaths:
			props.dropInPaths = strings.Fields(value)
		case directiveExecStart:
			props.execStart = value
		case directiveUser:
			props.user = value
		case directiveGroup:
			props.group = value
		}
	}
	return props
}

// parseSystemctlShowExecStart extracts the executable path from a
// `systemctl show -p ExecStart` value, handling both systemd's `{ path=... ;
// argv[]=... ; ... }` format and unit ExecStart expressions.
func parseSystemctlShowExecStart(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "{") {
		return execStartExecutable(trimmed)
	}
	if lastOpen := strings.LastIndex(trimmed, "{"); lastOpen >= 0 {
		trimmed = trimmed[lastOpen+1:]
	}
	trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "}")
	trimmed = strings.TrimSpace(trimmed)

	if _, afterArgv, ok := strings.Cut(trimmed, "argv[]="); ok {
		argv := trimSystemdShowField(afterArgv)
		if executable := execStartExecutable(argv); executable != "" {
			return executable
		}
	}
	if _, afterPath, ok := strings.Cut(trimmed, "path="); ok {
		return firstSystemdCommand(trimSystemdShowField(afterPath))
	}
	return ""
}

func trimSystemdShowField(rest string) string {
	for _, marker := range []string{
		" ; ignore_errors=",
		" ; start_time=",
		" ; stop_time=",
		" ; pid=",
		" ; code=",
		" ; status=",
		" ; argv[]=",
		" ; ",
	} {
		if idx := strings.Index(rest, marker); idx >= 0 {
			rest = rest[:idx]
		}
	}
	rest = strings.TrimSuffix(strings.TrimSpace(rest), " ;")
	return strings.TrimSpace(rest)
}

func parseServiceUnit(data []byte) serviceUnitInfo {
	var unit serviceUnitInfo
	parseServiceUnitInto(&unit, data)
	return unit
}

func parseServiceUnitInto(unit *serviceUnitInfo, data []byte) {
	inService := false
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inService = line == "[Service]"
			continue
		}
		if !inService {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case directiveExecStartPre:
			// ExecStartPre is a list: an empty assignment clears it, and each
			// later line adds one command.
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				unit.execStartPre = nil
				unit.execStartPreValues = nil
				continue
			}
			unit.execStartPre = append(unit.execStartPre, firstSystemdCommand(trimmed))
			unit.execStartPreValues = append(unit.execStartPreValues, trimmed)
		case directiveExecStart:
			unit.execStart = execStartExecutable(value)
			unit.execStartValue = strings.TrimSpace(value)
		case directiveExecReload:
			// ExecReload is a list: an empty assignment clears it, and each
			// later line adds one command.
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				unit.execReload = nil
				unit.execReloadValues = nil
				continue
			}
			unit.execReload = append(unit.execReload, firstSystemdCommand(trimmed))
			unit.execReloadValues = append(unit.execReloadValues, trimmed)
		case "ReadWritePaths":
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				unit.readWritePaths = nil
				continue
			}
			for field := range strings.FieldsSeq(trimmed) {
				unit.readWritePaths = append(unit.readWritePaths, strings.Trim(field, `"`))
			}
		case directiveUser:
			unit.user = strings.TrimSpace(value)
		case directiveGroup:
			unit.group = strings.TrimSpace(value)
		case "WorkingDirectory":
			unit.workingDir = strings.Trim(strings.TrimSpace(value), `"`)
		case "Environment":
			if strings.TrimSpace(value) == "" {
				unit.configDir = ""
			}
			for field := range strings.FieldsSeq(value) {
				setting := strings.Trim(field, `"`)
				if dir, ok := strings.CutPrefix(setting, "ZE_CONFIG_DIR="); ok {
					unit.configDir = dir
				}
			}
		case "EnvironmentFile", "UnsetEnvironment", "PassEnvironment", "RootDirectory", "RootImage", "RootEphemeral", "ExtensionDirectories", "ExtensionImages", "MountImages", "BindPaths", "BindReadOnlyPaths", "TemporaryFileSystem", "ExecStartPost", "ExecCondition", "ExecStop", "ExecStopPost":
			unit.unsupported = strings.TrimSpace(key)
		}
	}
}

// execStartExecutable answers the program an ExecStart line runs. A unit ze
// installs starts ze through `/bin/sh -c 'trap "" HUP; exec <ze> start'`
// (buildUnitFile), and the executable that matters is the one the shell execs,
// not the shell.
func execStartExecutable(value string) string {
	cmd := firstSystemdCommand(value)
	if cmd != execStartShell {
		return cmd
	}
	_, script, ok := strings.Cut(value, "; exec ")
	if !ok {
		return cmd
	}
	return firstSystemdCommand(script)
}

func firstSystemdCommand(value string) string {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return ""
	}
	cmd := strings.Trim(fields[0], `"'`)
	for cmd != "" {
		switch cmd[0] {
		case '-', '+', '!', '@', ':':
			cmd = cmd[1:]
		default:
			return cmd
		}
	}
	return cmd
}

// serviceReinstallFix is the remedy for a unit command ze's installer writes.
const serviceReinstallFix = "; run `sudo ze install systemd --force` and `sudo systemctl daemon-reload`"

// checkServiceExecutable reports a program the directive (ExecStartPre,
// ExecStart, or ExecReload) runs that systemd could not execute.
func checkServiceExecutable(unitPath, directive, executable string) []diagnostic.Diagnostic {
	var tb textbuf.Buffer
	if executable == "" {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceExecutable,
			Fix:      cmdInstallSystemd,
			Severity: diagnostic.SeverityError,
			Message: tb.Str("systemd service unit has no ").Str(directive).Str(" command: ").Str(unitPath).
				Str(serviceReinstallFix).String(),
			Path: unitPath,
		}}
	}
	if !filepath.IsAbs(executable) {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceExecutable,
			Fix:      cmdInstallSystemd,
			Severity: diagnostic.SeverityError,
			Message: tb.Reset().Str("systemd service ").Str(directive).Str(" is not an absolute path: ").Str(executable).
				Str(serviceReinstallFix).String(),
			Path:     unitPath,
			Expected: "absolute executable path",
			Actual:   executable,
		}}
	}
	info, err := statServiceExecutable(executable)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceExecutable,
			Fix:      cmdInstallSystemd,
			Severity: diagnostic.SeverityError,
			Message: tb.Reset().Str("systemd service ").Str(directive).Str(" runs ").Str(executable).
				Str(", which cannot be found, so systemd refuses the command: ").Err(err).Str(serviceReinstallFix).String(),
			Path: executable,
		}}
	}
	if info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceExecutable,
			Fix:      "sudo chmod 0755 " + executable,
			Severity: diagnostic.SeverityError,
			Message: tb.Reset().Str("systemd service ").Str(directive).Str(" runs ").Str(executable).
				Str(", which is not an executable file; run `sudo chmod 0755 ").Str(executable).Str("`").String(),
			Path:     executable,
			Expected: "executable file",
			Actual:   info.Mode().String(),
		}}
	}
	return nil
}

// serviceStopFix is the remedy every stop-settings warning ends with.
const serviceStopFix = "; run `sudo ze install systemd --force` and `sudo systemctl daemon-reload`, " +
	"and remove any drop-in `systemctl cat ze.service` shows overriding it"

// errStopSeamUnset refuses the systemctl query in a run that pointed the
// check at a test unit: the host's own ze.service is not the unit under test.
var errStopSeamUnset = errors.New(doctorServiceUnitEnv + " is set but " + doctorServiceStopEnv +
	" is not, and the host's own ze.service is not the unit under test; name a file holding the `systemctl show` answer in " +
	doctorServiceStopEnv)

var systemctlCommand = func(ctx context.Context) *exec.Cmd {
	return exec.CommandContext(ctx, "systemctl", "show",
		"-p", propLoadState,
		"-p", propFragmentPath,
		"-p", propDropInPaths,
		"-p", directiveExecStart,
		"-p", directiveUser,
		"-p", directiveGroup,
		"-p", propTimeoutStopUSec,
		"-p", propKillMode,
		"-p", propRestart,
		"-p", propSuccessExitStatus,
		"-p", propRestartForceExitStatus,
		"-p", propRestartPreventExitStatus,
		serviceName,
	)
}

type serviceQueryCapError struct {
	limit int
}

func (e *serviceQueryCapError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("systemctl show output exceeded ").Int(int64(e.limit)).Str(" bytes").String()
}

type boundedStderrWriter struct {
	buf []byte
}

func (w *boundedStderrWriter) Write(p []byte) (int, error) {
	const stderrLimit = 4096
	if len(w.buf) < stderrLimit {
		rem := min(len(p), stderrLimit-len(w.buf))
		w.buf = append(w.buf, p[:rem]...)
	}
	return len(p), nil
}

func runBoundedCommand(timeout time.Duration, buildCmd func(context.Context) *exec.Cmd) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := buildCmd(ctx)
	cmd.WaitDelay = 200 * time.Millisecond

	var stderr boundedStderrWriter
	cmd.Stderr = &stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	data, readErr := io.ReadAll(io.LimitReader(stdout, int64(serviceQueryMaxBytes)+1))
	if len(data) > serviceQueryMaxBytes {
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return nil, &serviceQueryCapError{limit: serviceQueryMaxBytes}
	}

	waitErr := cmd.Wait()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, context.DeadlineExceeded
	}
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](waitErr); ok {
			if len(exitErr.Stderr) == 0 && len(stderr.buf) > 0 {
				exitErr.Stderr = stderr.buf
			}
		}
		return nil, waitErr
	}
	return data, nil
}

// queryServiceUnit returns the effective unit property stream for ze.service,
// honoring doctorServiceQueryEnv when functional tests override it.
func queryServiceUnit() ([]byte, error) {
	if path := env.Get(doctorServiceQueryEnv); path != "" {
		data, err := readServiceUnitFile(path)
		if err != nil {
			return nil, err
		}
		if len(data) > serviceQueryMaxBytes {
			return nil, &serviceQueryCapError{limit: serviceQueryMaxBytes}
		}
		return data, nil
	}
	return systemctlShowUnit()
}

// systemctlShowUnit asks systemd for the effective ze.service identity, unit
// paths, execution user/group/command, and stop/restart policy in one bounded
// call (2 s timeout, 64 KiB stdout cap).
func systemctlShowUnit() ([]byte, error) {
	return runBoundedCommand(diagnostic.DoctorProbeTimeout(serviceQueryTimeout), systemctlCommand)
}

func serviceQueryCommandMissing() []diagnostic.Diagnostic {
	for _, candidate := range []string{defaultUnitPath, vendorUnitPath} {
		_, statErr := statServiceUnit(candidate)
		if statErr == nil {
			return []diagnostic.Diagnostic{serviceQueryMissingSystemctl(candidate)}
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return []diagnostic.Diagnostic{serviceQueryFailure(candidate, statErr)}
		}
	}
	// refuse-by-default: guards serviceDoctorCheck -- neither systemctl nor any ze.service unit file exists on this host
	return nil
}

func serviceQueryMissingSystemctl(unitPath string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     codeDoctorServiceQuery,
		Fix:      "sudo rm " + unitPath,
		Severity: diagnostic.SeverityWarning,
		Message: tb.Str("systemctl not found: this host does not run systemd, so the unit at ").Str(unitPath).
			Str(" is never used and its effective policy cannot be read; remove it with `sudo rm ").Str(unitPath).
			Str("`, or install systemd if ze is meant to run under it").String(),
		Path: unitPath,
	}
}

func serviceQueryFailure(unitPath string, err error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("the effective systemd unit for ").Str(serviceName).
		Str(" could not be queried (2 s timeout, 64 KiB cap): ").Err(err)
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
			tb.Str(" (").Str(stderr).Str(")")
		}
	}
	return diagnostic.Diagnostic{
		Code:     codeDoctorServiceQuery,
		Fix:      serviceShowQueryCmd,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("; run `").Str(serviceShowQueryCmd).Str("` to see why").String(),
		Path:     unitPath,
	}
}

// queryServiceStop answers the stop settings systemd applies to ze. A run that
// set doctorServiceUnitEnv judges a unit the test wrote, so its stop settings
// come from the file doctorServiceStopEnv names and never from the host.
func queryServiceStop() ([]byte, error) {
	if path := env.Get(doctorServiceStopEnv); path != "" {
		return readServiceUnitFile(path)
	}
	if env.Get(doctorServiceUnitEnv) != "" {
		return nil, errStopSeamUnset
	}
	return systemctlShowUnit()
}

// stopQueryFailure answers the warning for a stop query that gave no answer.
// A host with no systemctl does not run systemd, so the unit file is stale and
// the only fix is to remove it; any other failure carries systemctl's own
// stderr, which says why ("Failed to connect to system scope bus").
func stopQueryFailure(unitPath string, err error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	if errors.Is(err, exec.ErrNotFound) {
		return diagnostic.Diagnostic{
			Code:     codeDoctorServiceStop,
			Fix:      "sudo rm " + unitPath,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Str("systemctl not found: this host does not run systemd, so the unit at ").Str(unitPath).
				Str(" is never used and its stop settings cannot be read; remove it with `sudo rm ").Str(unitPath).
				Str("`, or install systemd if ze is meant to run under it").String(),
			Path: unitPath,
		}
	}
	tb.Str("the stop settings systemd applies to ").Str(serviceName).
		Str(" cannot be read, so doctor cannot tell whether systemd cuts ze's stop drain short: ").Err(err)
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		if stderr := strings.TrimSpace(string(exitErr.Stderr)); stderr != "" {
			tb.Str(" (").Str(stderr).Str(")")
		}
	}
	return diagnostic.Diagnostic{
		Code:     codeDoctorServiceStop,
		Fix:      "systemctl show -p TimeoutStopUSec -p KillMode " + serviceName,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("; run `systemctl show -p TimeoutStopUSec -p KillMode ").Str(serviceName).Str("` to see why").String(),
		Path:     unitPath,
	}
}

// checkServiceStop reports the stop settings that would cut ze's stop drain
// short: a stop timeout below stopTimeoutSeconds, which lets systemd SIGKILL
// ze mid-drain, and a kill mode other than stopKillMode, which SIGTERMs every
// external plugin before ze drains it (spec-daemon-drain-before-stop AC-15).
// An answer it cannot read is a warning too: silence would claim the settings
// were checked.
func checkServiceStop(unitPath string) []diagnostic.Diagnostic {
	output, err := showServiceStop()
	if err != nil {
		return []diagnostic.Diagnostic{stopQueryFailure(unitPath, err)}
	}
	return checkServiceStopOutput(unitPath, output)
}

func checkServiceStopOutput(unitPath string, output []byte) []diagnostic.Diagnostic {
	var tb textbuf.Buffer
	var timeoutStop, killMode string
	for line := range strings.SplitSeq(string(output), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case propTimeoutStopUSec:
			timeoutStop = value
		case propKillMode:
			killMode = value
		}
	}

	var diags []diagnostic.Diagnostic
	if diag, bad := judgeStopTimeout(unitPath, timeoutStop); bad {
		diags = append(diags, diag)
	}
	if killMode != stopKillMode {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeDoctorServiceStop,
			Fix:      cmdInstallSystemd,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Reset().Str("systemd stops ").Str(serviceName).Str(" with KillMode=").Str(killMode).
				Str(", which sends the stop SIGTERM to every external plugin before ze can drain it").
				Str(serviceStopFix).String(),
			Path:     unitPath,
			Expected: "KillMode=" + stopKillMode,
			Actual:   "KillMode=" + killMode,
		})
	}
	return diags
}

// checkServicePolicy judges stop and restart from one effective systemd
// generation. A drop-in or unreadable manager answer cannot pass from the
// generated fragment alone.
func checkServicePolicy(unitPath string) []diagnostic.Diagnostic {
	output, err := showServiceStop()
	if err != nil {
		var tb textbuf.Buffer
		return []diagnostic.Diagnostic{
			stopQueryFailure(unitPath, err),
			{
				Code: codeDoctorServiceRestart, Severity: diagnostic.SeverityWarning,
				Message: tb.Str("systemd restart policy cannot be read, so an accepted daemon restart may leave ze stopped: ").
					Err(err).Str("; run `systemctl show -p Restart -p SuccessExitStatus -p RestartForceExitStatus -p RestartPreventExitStatus ze.service`").String(),
				Path: unitPath,
				Fix:  "systemctl show -p Restart -p SuccessExitStatus -p RestartForceExitStatus -p RestartPreventExitStatus ze.service",
			},
		}
	}
	diags := checkServiceStopOutput(unitPath, output)
	return append(diags, checkServiceRestartOutput(unitPath, output)...)
}

func checkServiceRestartOutput(unitPath string, output []byte) []diagnostic.Diagnostic {
	properties := make(map[string]string)
	for line := range strings.SplitSeq(string(output), "\n") {
		key, value, assigned := strings.Cut(strings.TrimSpace(line), "=")
		if assigned {
			properties[key] = value
		}
	}
	exit := strconv.Itoa(rpc.DaemonRestartExitStatus)
	valid := properties[propRestart] == "on-failure"
	if properties[propSuccessExitStatus] != exit {
		valid = false
	}
	if properties[propRestartForceExitStatus] != exit {
		valid = false
	}
	if properties[propRestartPreventExitStatus] != "" {
		valid = false
	}
	if valid {
		return nil
	}
	const fix = "sudo ze install systemd --force; sudo systemctl daemon-reload; systemctl cat ze.service"
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code: codeDoctorServiceRestart, Severity: diagnostic.SeverityWarning,
		Message: tb.Str("systemd restart policy does not preserve clean stop, intentional restart and failure recovery; ").
			Str("run `sudo ze install systemd --force` and `sudo systemctl daemon-reload`, then remove overriding drop-ins shown by `systemctl cat ze.service`").String(),
		Path: unitPath, Fix: fix,
		Expected: "Restart=on-failure SuccessExitStatus=" + exit + " RestartForceExitStatus=" + exit + " RestartPreventExitStatus=",
		Actual: "Restart=" + properties[propRestart] + " SuccessExitStatus=" + properties[propSuccessExitStatus] +
			" RestartForceExitStatus=" + properties[propRestartForceExitStatus] + " RestartPreventExitStatus=" + properties[propRestartPreventExitStatus],
	}}
}

// judgeStopTimeout answers the warning for a TimeoutStopUSec value systemd
// reported, and false when the value gives ze its whole stop.
func judgeStopTimeout(unitPath, value string) (diagnostic.Diagnostic, bool) {
	var tb textbuf.Buffer
	stop, unlimited, err := parseSystemdTimespan(value)
	if err != nil {
		return diagnostic.Diagnostic{
			Code:     codeDoctorServiceStop,
			Fix:      "systemctl show -p TimeoutStopUSec " + serviceName,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Str("systemd reported a stop timeout for ").Str(serviceName).Str(" doctor cannot read (TimeoutStopUSec=").
				Str(value).Str("): ").Err(err).Str("; run `systemctl show -p TimeoutStopUSec ").Str(serviceName).
				Str("` and check the unit").String(),
			Path:   unitPath,
			Actual: "TimeoutStopUSec=" + value,
		}, true
	}
	if unlimited {
		return diagnostic.Diagnostic{}, false
	}
	if stop >= stopTimeoutSeconds*time.Second {
		return diagnostic.Diagnostic{}, false
	}
	return diagnostic.Diagnostic{
		Code:     codeDoctorServiceStop,
		Fix:      cmdInstallSystemd,
		Severity: diagnostic.SeverityWarning,
		Message: tb.Str("systemd kills ").Str(serviceName).Str(" ").Str(value).Str(" after the stop signal, below the ").
			Int(stopTimeoutSeconds).Str(" s ze needs to drain (").Int(rpc.DrainCeilingSeconds).Str(" s) and tear down (").
			Int(rpc.DrainTeardownMarginSeconds).Str(" s)").Str(serviceStopFix).String(),
		Path:     unitPath,
		Expected: tb.Reset().Str("TimeoutStopSec>=").Int(stopTimeoutSeconds).String(),
		Actual:   "TimeoutStopUSec=" + value,
	}, true
}

// errTimespan is the refusal of a value parseSystemdTimespan cannot read.
var errTimespan = errors.New("not a systemd time span")

// systemdTimespanUnits are the unit names systemd's format_timespan writes
// (src/basic/time-util.c, systemd 257): y, month, w, d, h, min, s, ms, us. A
// field is split into its number and its unit before the unit is looked up, so
// one unit can never match the tail of another ("3month" ends in "h").
var systemdTimespanUnits = map[string]time.Duration{
	"y":     31557600 * time.Second,
	"month": 2629800 * time.Second,
	"w":     7 * 24 * time.Hour,
	"d":     24 * time.Hour,
	"h":     time.Hour,
	"min":   time.Minute,
	"s":     time.Second,
	"ms":    time.Millisecond,
	"us":    time.Microsecond,
}

// parseSystemdTimespan reads a span as `systemctl show` prints it ("1min 30s",
// "1min 29.999000s", "500ms", "infinity"): fields of a decimal number and a unit, summed. It
// answers unlimited for infinity, and an error for anything else it cannot
// read, never a zero standing in for an answer. The loop is bounded by the
// fields of the value.
func parseSystemdTimespan(value string) (span time.Duration, unlimited bool, err error) {
	if value == "infinity" {
		return 0, true, nil
	}
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return 0, false, errTimespan
	}
	for _, field := range fields {
		part, ok := timespanField(field)
		if !ok {
			return 0, false, errTimespan
		}
		span += part
	}
	return span, false, nil
}

// timespanField reads one "<number><unit>" field of a systemd time span, as
// format_timespan writes it: "1min", "29.999000s", "3month". The number is
// the leading digits and dot, the unit everything after them, and the unit
// must be one systemdTimespanUnits names exactly.
func timespanField(field string) (time.Duration, bool) {
	split := strings.IndexFunc(field, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if split <= 0 {
		return 0, false
	}
	unit, known := systemdTimespanUnits[field[split:]]
	if !known {
		return 0, false
	}
	amount, err := strconv.ParseFloat(field[:split], 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(amount * float64(unit)), true
}

func checkServiceUser(unitPath, name string) []diagnostic.Diagnostic {
	if _, err := lookupServiceUser(name); err != nil {
		var tb textbuf.Buffer
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceUser,
			Fix:      "sudo useradd --system --no-create-home " + name,
			Severity: diagnostic.SeverityError,
			Message:  tb.Str("systemd service user not found: ").Str(name).String(),
			Path:     unitPath,
			Expected: "existing user",
			Actual:   name,
		}}
	}
	return nil
}

func checkServiceGroup(unitPath, name string) []diagnostic.Diagnostic {
	if _, err := lookupServiceGroup(name); err != nil {
		var tb textbuf.Buffer
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceGroup,
			Fix:      "sudo groupadd --system " + name,
			Severity: diagnostic.SeverityError,
			Message:  tb.Str("systemd service group not found: ").Str(name).String(),
			Path:     unitPath,
			Expected: "existing group",
			Actual:   name,
		}}
	}
	return nil
}
