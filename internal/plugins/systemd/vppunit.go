// Design: docs/architecture/cli/plugin-modes.md -- single-source VPP systemd template unit, polkit rule, tmpfiles, and udev rules.

package systemd

import (
	_ "embed"
	"regexp"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

//go:embed vppcard.sh
var vppCardHelperScript string

const (
	// VPPPolkitUnitPattern restricts polkit authorization to instantiated Ze
	// VPP template units carrying a valid YY.WW.DR release identifier.
	VPPPolkitUnitPattern = `^ze-vpp@[0-9]{2}\.(0[1-9]|[1-4][0-9]|5[0-3])\.[1-7][0-9]\.service$`

	vppUnitTemplateName = "ze-vpp@.service"
	vppUnitPrefix       = "ze-vpp@"
	vppUnitSuffix       = ".service"
	vppRunDirDefault    = "/run/ze-vpp"
	vppLogDirDefault    = "/var/log/ze-vpp"
	vppCardsDirDefault  = "/run/ze-vpp-cards"
)

var vppUnitInstancePattern = regexp.MustCompile(VPPPolkitUnitPattern)

// VPPSetupLayout holds the concrete host paths where VPP systemd setup files
// and runtime directories live for either a standalone install (`ze install
// systemd`) or a distribution package (`/usr`).
type VPPSetupLayout struct {
	LauncherPath      string
	UnitPath          string
	PolkitRulePath    string
	TmpfilesPath      string
	VhostUdevRulePath string
	VhostTmpfilesPath string
	CardHelperPath    string
	RunDir            string
	LogDir            string
	CardsDir          string
}

// VPPSetupFile describes one rendered host setup file produced from a single
// source for both `ze install systemd` and distribution packages.
type VPPSetupFile struct {
	Path string
	Mode uint32
	Body string
}

// BuildVPPCardHelper returns the root-owned POSIX /bin/sh card helper script
// invoked by ze-vpp@.service ExecStartPre=+ and ExecStopPost=+ (`N-10 (a)`).
func BuildVPPCardHelper() string {
	return vppCardHelperScript
}

// BuildVPPSetupFiles returns every host VPP setup file rendered for layout
// in deterministic path order.
func BuildVPPSetupFiles(layout VPPSetupLayout) []VPPSetupFile {
	const setupFileMode = 0o644
	const helperFileMode = 0o755
	return []VPPSetupFile{
		{Path: layout.UnitPath, Mode: setupFileMode, Body: BuildVPPUnitFile(layout)},
		{Path: layout.PolkitRulePath, Mode: setupFileMode, Body: BuildVPPPolkitRule()},
		{Path: layout.TmpfilesPath, Mode: setupFileMode, Body: BuildVPPTmpfiles()},
		{Path: layout.VhostTmpfilesPath, Mode: setupFileMode, Body: BuildVPPVhstTmpfiles()},
		{Path: layout.VhostUdevRulePath, Mode: setupFileMode, Body: BuildVPPVhstUdevRule(layout)},
		{Path: layout.CardHelperPath, Mode: helperFileMode, Body: BuildVPPCardHelper()},
	}
}

// StandaloneVPPSetupLayout returns the host setup paths installed by
// `ze install systemd` for launcherPath.
func StandaloneVPPSetupLayout(launcherPath string) VPPSetupLayout {
	return VPPSetupLayout{
		LauncherPath:      launcherPath,
		UnitPath:          "/etc/systemd/system/" + vppUnitTemplateName,
		PolkitRulePath:    "/etc/polkit-1/rules.d/50-ze-vpp.rules",
		TmpfilesPath:      "/etc/tmpfiles.d/ze-vpp.conf",
		VhostUdevRulePath: "/etc/udev/rules.d/99-ze-vhost-net.rules",
		VhostTmpfilesPath: "/usr/local/libexec/ze-vhost-net.tmpfiles",
		CardHelperPath:    "/usr/local/libexec/ze-vpp-cards",
		RunDir:            vppRunDirDefault,
		LogDir:            vppLogDirDefault,
		CardsDir:          vppCardsDirDefault,
	}
}

// PackageVPPSetupLayout returns the host setup paths shipped inside Linux DEB
// and RPM packages under /usr.
func PackageVPPSetupLayout() VPPSetupLayout {
	return VPPSetupLayout{
		LauncherPath:      packageBinPath,
		UnitPath:          "/usr/lib/systemd/system/" + vppUnitTemplateName,
		PolkitRulePath:    "/usr/share/polkit-1/rules.d/50-ze-vpp.rules",
		TmpfilesPath:      "/usr/lib/tmpfiles.d/ze-vpp.conf",
		VhostUdevRulePath: "/usr/lib/udev/rules.d/99-ze-vhost-net.rules",
		VhostTmpfilesPath: "/usr/lib/ze/vpp-vhost-net.tmpfiles",
		CardHelperPath:    "/usr/lib/ze/vpp-cards",
		RunDir:            vppRunDirDefault,
		LogDir:            vppLogDirDefault,
		CardsDir:          vppCardsDirDefault,
	}
}

// BuildVPPUnitFile renders the unprivileged ze-vpp@.service template unit for
// layout. It runs the launcher's `vpp bundle exec` subcommand as user ze with
// only CAP_NET_ADMIN and CAP_NET_RAW, and carries no EnvironmentFile or
// [Install] section.
//
// VPP MUST NOT get a capability that the ze unit lacks (privilege.DaemonCapabilities):
// Linux lets a process read another one only when it holds all of its
// capabilities. Ze reads the network namespace of VPP before it makes the Linux
// device of a VPP port, and without that device neither BGP nor IKE has an
// address. VPP locks its memory under LimitMEMLOCK=infinity, without
// CAP_IPC_LOCK.
func BuildVPPUnitFile(layout VPPSetupLayout) string {
	runDir := layout.RunDir
	if runDir == "" {
		runDir = vppRunDirDefault
	}
	cardHelper := layout.CardHelperPath
	if cardHelper == "" {
		cardHelper = StandaloneVPPSetupLayout(layout.LauncherPath).CardHelperPath
	}
	var b textbuf.Buffer
	b.Grow(900 + len(layout.LauncherPath) + len(runDir) + len(cardHelper)*2)
	b.Str("[Unit]\n")
	b.Str("Description=Ze VPP Dataplane (%i)\n")
	b.Str("After=network-pre.target\n")
	b.Byte('\n')
	b.Str("[Service]\n")
	b.Str("Type=simple\n")
	b.Str("User=ze\n")
	b.Str("Group=ze\n")
	b.Str("Environment=ZE_VERSION=%i\n")
	b.Str("ExecStartPre=+").Str(cardHelper).Str(" start\n")
	b.Str("ExecStart=")
	b.Str(layout.LauncherPath)
	b.Str(" vpp bundle exec --config ")
	b.Str(runDir)
	b.Str("/startup.conf\n")
	b.Str("ExecStopPost=+").Str(cardHelper).Str(" stop\n")
	b.Str("Restart=no\n")
	b.Str("LimitNOFILE=65536\n")
	b.Str("LimitCORE=infinity\n")
	b.Str("LimitMEMLOCK=infinity\n")
	b.Str("AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW\n")
	b.Str("CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW\n")
	b.Str("NoNewPrivileges=true\n")
	b.Str("ProtectSystem=true\n")
	b.Str("ProtectHome=true\n")
	b.Str("DeviceAllow=/dev/net/tun rw\n")
	b.Str("DeviceAllow=/dev/vhost-net rw\n")
	b.Str("DeviceAllow=/dev/vfio/vfio rw\n")
	b.Str("DeviceAllow=char-vfio rw\n")
	return b.String()
}

// BuildVPPPolkitRule renders the polkit JavaScript rule allowing user ze to
// start, stop, restart, kill, and reset-failed instantiated ze-vpp@<release>
// units whose release matches the YY.WW.DR grammar.
func BuildVPPPolkitRule() string {
	var b textbuf.Buffer
	b.Str("polkit.addRule(function(action, subject) {\n")
	b.Str("    if (subject.user !== \"ze\") {\n")
	b.Str("        return polkit.Result.NOT_HANDLED;\n")
	b.Str("    }\n")
	b.Str("    if (action.id !== \"org.freedesktop.systemd1.manage-units\") {\n")
	b.Str("        return polkit.Result.NOT_HANDLED;\n")
	b.Str("    }\n")
	b.Str("    var verb = action.lookup(\"verb\");\n")
	b.Str("    if (verb !== \"start\" && verb !== \"stop\" && verb !== \"restart\" && verb !== \"kill\" && verb !== \"reset-failed\") {\n")
	b.Str("        return polkit.Result.NOT_HANDLED;\n")
	b.Str("    }\n")
	b.Str("    var unit = action.lookup(\"unit\");\n")
	b.Str("    if (/").Str(VPPPolkitUnitPattern).Str("/.test(unit)) {\n")
	b.Str("        return polkit.Result.YES;\n")
	b.Str("    }\n")
	b.Str("    return polkit.Result.NO;\n")
	b.Str("});\n")
	return b.String()
}

// BuildVPPTmpfiles renders the tmpfiles.d configuration creating /run/ze-vpp,
// /var/log/ze-vpp, and root-only /run/ze-vpp-cards.
func BuildVPPTmpfiles() string {
	var b textbuf.Buffer
	b.Str("d /run/ze-vpp 0750 ze ze -\n")
	b.Str("d /var/log/ze-vpp 0750 ze ze -\n")
	b.Str("d /run/ze-vpp-cards 0700 root root -\n")
	return b.String()
}

// BuildVPPVhstTmpfiles renders the non-tmpfiles.d ACL fragment applied on
// /dev/vhost-net udev events so user ze gains rw access without altering the
// device node's kernel group or permissions.
func BuildVPPVhstTmpfiles() string {
	return "a+ /dev/vhost-net - - - - u:ze:rw\n"
}

// BuildVPPVhstUdevRule renders the udev rule applying layout.VhostTmpfilesPath
// when /dev/vhost-net appears or changes. No udev rule is emitted for /dev/vfio.
func BuildVPPVhstUdevRule(layout VPPSetupLayout) string {
	var b textbuf.Buffer
	b.Str(`SUBSYSTEM=="misc", KERNEL=="vhost-net", ACTION=="add|change", RUN+="/usr/bin/systemd-tmpfiles --create `)
	b.Str(layout.VhostTmpfilesPath)
	b.Str("\"\n")
	return b.String()
}

func isValidVPPUnitInstance(unit string) bool {
	if !vppUnitInstancePattern.MatchString(unit) {
		return false
	}
	release := strings.TrimSuffix(strings.TrimPrefix(unit, vppUnitPrefix), vppUnitSuffix)
	return version.IsValidRelease(release)
}
