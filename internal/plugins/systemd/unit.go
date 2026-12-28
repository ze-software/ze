// Design: docs/architecture/cli/plugin-modes.md — ze systemd unit file generation

package systemd

import (
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// serviceName is the unit the installer writes. privilege declares it, because
	// DaemonServiceMembership decides from the same name whether the systemd
	// repair applies to a running ze.
	serviceName           = privilege.ServiceUnit
	serviceUser           = "ze"
	serviceGroup          = "ze"
	defaultUnitPath       = "/etc/systemd/system/" + serviceName
	directiveExecStartPre = "ExecStartPre"
	directiveExecReload   = "ExecReload"
)

// writeCapabilities writes the set the unit grants ze, ambient and bounding
// alike: privilege.DaemonCapabilities, space-separated. Why each one is there
// is in internal/core/privilege/capabilities.go.
func writeCapabilities(b *textbuf.Buffer) {
	for i, c := range privilege.DaemonCapabilities() {
		if i > 0 {
			b.Byte(' ')
		}
		b.Str(c.Name)
	}
}

// stopTimeoutSeconds is the TimeoutStopSec every ze unit needs: the drain
// ceiling plus the teardown margin the daemon is held to (pkg/plugin/rpc,
// drain.go), so systemd never kills ze while it drains or tears down. It is
// derived, never copied: BuildUnitFile writes it and checkServiceStop
// (doctor.go) refuses an effective value below it.
const stopTimeoutSeconds = rpc.DrainCeilingSeconds + rpc.DrainTeardownMarginSeconds

// stopKillMode is the KillMode every ze unit needs. systemd's default,
// control-group, sends the stop SIGTERM to every process in the unit's cgroup,
// external plugins included, so each one would die at the start of the drain
// that should reach it. mixed sends SIGTERM to ze alone and keeps the SIGKILL
// at the timeout for the whole cgroup.
const stopKillMode = "mixed"

// UnitSpec describes the paths written into a ze.service unit file.
// BinaryPath MUST be the launcher path (<prefix>/bin/ze).
// WritableZeHome, when non-empty on standalone /usr/local installs (never on
// /usr package installs), emits ReadWritePaths=<WritableZeHome> so the ze
// service user can install new version directories under ProtectSystem=true.
// PackageVPPRuntimeDir, when non-empty on /usr package installs (never reusing
// WritableZeHome), emits ReadWritePaths=<PackageVPPRuntimeDir> for
// /usr/lib/ze/<release>/vpp while keeping root ownership of the release
// directory and binary so LoadKernelModulesPreStep stays admitted.
// LoadKernelModulesPreStep is an explicit fail-closed opt-in (false by default)
// that emits the root-privileged kernel-module loading pre-step before
// ExecStart and SIGHUP ExecReload. It MUST ONLY be set for root-owned /usr
// package installs where /usr/lib/ze is root-owned (never on standalone
// /usr/local installs where user ze owns /usr/local/lib/ze). BuildUnitFile
// also refuses to emit the pre-step whenever WritableZeHome is non-empty.
type UnitSpec struct {
	BinaryPath               string
	ConfigDir                string
	WritableZeHome           string
	PackageVPPRuntimeDir     string
	LoadKernelModulesPreStep bool
}

func (s UnitSpec) emitKernelModulePreStep() bool {
	if !s.LoadKernelModulesPreStep {
		return false
	}
	// Defense in depth: never execute the launcher as root when user ze can
	// write version directories under WritableZeHome.
	return s.WritableZeHome == ""
}

// execStartShell is the shell that starts ze with SIGHUP ignored. ExecReload
// runs it too, so the unit needs no program beyond it and ze.
const execStartShell = "/bin/sh"

// execReloadSIGHUP is the reload command that sends SIGHUP to $MAINPID through
// the shell's builtin kill, avoiding a procps (/bin/kill) dependency.
const execReloadSIGHUP = execStartShell + " -c 'kill -HUP $MAINPID'"

// kernelModuleLoadArgs is the subcommand appended to the launcher binary in
// systemd's root kernel-module loading pre-step.
const kernelModuleLoadArgs = " kernel module load"

// KernelModuleLoadCommand returns the systemd ExecStartPre/ExecReload command
// value (+<binary> kernel module load) that loads required kernel modules as
// root on root-owned /usr package installs before the unprivileged daemon
// starts or reloads.
func KernelModuleLoadCommand(binary string) string {
	var b textbuf.Buffer
	return b.Byte('+').Str(binary).Str(kernelModuleLoadArgs).String()
}

// BuildUnitFile renders the ze.service systemd unit file for spec.
func BuildUnitFile(spec UnitSpec) string {
	emitPreStep := spec.emitKernelModulePreStep()
	var preStepCmd string
	if emitPreStep {
		preStepCmd = KernelModuleLoadCommand(spec.BinaryPath)
	}
	var b textbuf.Buffer
	b.Grow(1024 + len(spec.BinaryPath)*3 + len(spec.ConfigDir)*2 + len(spec.WritableZeHome))
	b.Str("[Unit]\n")
	b.Str("Description=Ze Network OS\n")
	b.Str("After=network-online.target\n")
	b.Str("Wants=network-online.target\n")
	b.Byte('\n')
	b.Str("[Service]\n")
	b.Str("Type=simple\n")
	b.Str("User=ze\n")
	b.Str("Group=ze\n")
	if emitPreStep {
		b.Str("ExecStartPre=")
		b.Str(preStepCmd)
		b.Byte('\n')
	}
	// ze starts with SIGHUP ignored. Go keeps an inherited SIG_IGN for SIGHUP
	// until signal.Notify registers the signal, and ze registers it first thing
	// in main. Without this, a `systemctl reload` that lands during Go package
	// initialization, before any handler can exist, kills the daemon. systemd has
	// no directive that sets a signal to SIG_IGN (IgnoreSIGPIPE= covers SIGPIPE
	// only), so the shell sets it and execs ze, which keeps the main PID.
	// execStartExecutable (doctor.go) reads this shape back.
	b.Str("ExecStart=")
	b.Str(execStartShell)
	b.Str(" -c 'trap \"\" HUP; exec ")
	b.Str(spec.BinaryPath)
	b.Str(" start'\n")
	// The reload uses the shell's builtin kill. /bin/kill comes from procps,
	// which a minimal host (Debian trixie slim) does not install, and systemd
	// then refuses the unit's reload ("Command /bin/kill is not executable").
	// `ze signal reload` is no substitute: it reloads over SSH, so it needs the
	// SSH listener and login credentials, where SIGHUP needs neither. systemd sets
	// MAINPID in the reload's environment, and exec keeps ze as the main PID.
	if emitPreStep {
		b.Str("ExecReload=")
		b.Str(preStepCmd)
		b.Byte('\n')
	}
	b.Str("ExecReload=")
	b.Str(execReloadSIGHUP)
	b.Byte('\n')
	b.Str("Restart=on-failure\n")
	// Intentional in-place restart is successful, but MUST start a new
	// process even under on-failure. Exit 0 remains an ordinary clean stop.
	b.Str("SuccessExitStatus=").Int(rpc.DaemonRestartExitStatus).Byte('\n')
	b.Str("RestartForceExitStatus=").Int(rpc.DaemonRestartExitStatus).Byte('\n')
	b.Str("RestartSec=5\n")
	// The stop drain runs between the SIGTERM and the teardown, so the unit
	// gives ze the whole ceiling plus the margin before the SIGKILL, and
	// signals ze alone so ze can drain its external plugins itself.
	b.Str("TimeoutStopSec=")
	b.Int(stopTimeoutSeconds)
	b.Byte('\n')
	b.Str("KillMode=")
	b.Str(stopKillMode)
	b.Byte('\n')
	b.Str("LimitNOFILE=65536\n")
	b.Str("LimitCORE=infinity\n")
	// The memlock plugin locks the whole ze executable in memory, and the entire
	// mapped size is charged against RLIMIT_MEMLOCK. The systemd default of 8 MiB
	// is smaller than the binary, so the lock would fail under it.
	b.Str("LimitMEMLOCK=infinity\n")
	b.Str("WorkingDirectory=")
	b.Str(spec.ConfigDir)
	b.Byte('\n')
	b.Str("Environment=ZE_CONFIG_DIR=")
	b.Str(spec.ConfigDir)
	b.Byte('\n')
	b.Str("Environment=XDG_RUNTIME_DIR=/run/ze\n")
	b.Str("AmbientCapabilities=")
	writeCapabilities(&b)
	b.Byte('\n')
	b.Str("CapabilityBoundingSet=")
	writeCapabilities(&b)
	b.Byte('\n')
	b.Str("# Host tuning may need CAP_SYS_NICE. Future support for network namespaces may need CAP_SYS_ADMIN.\n")
	b.Str("# Add those capabilities only when the configured feature requires them.\n")
	b.Str("NoNewPrivileges=true\n")
	b.Str("ProtectSystem=true\n")
	if spec.WritableZeHome != "" {
		b.Str("ReadWritePaths=")
		b.Str(spec.WritableZeHome)
		b.Byte('\n')
	} else if spec.PackageVPPRuntimeDir != "" {
		b.Str("ReadWritePaths=")
		b.Str(spec.PackageVPPRuntimeDir)
		b.Byte('\n')
	}
	b.Str("ProtectHome=true\n")
	b.Str("RuntimeDirectory=ze\n")
	b.Byte('\n')
	b.Str("[Install]\n")
	b.Str("WantedBy=multi-user.target\n")
	return b.String()
}
