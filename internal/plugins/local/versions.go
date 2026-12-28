// Design: docs/architecture/cli/plugin-modes.md -- version listing, removal checks, and release verification
// Related: native.go -- native install and complete removal
// Related: internal/core/installlayout/layout.go -- single layout declaration

package local

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/internal/component/cmd/show"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/pkg/updatesig"
	"github.com/ze-software/ze/pkg/updatesig/releasekeys"
)

const (
	appliancePushFix    = "ze appliance push <name>"
	serviceStopFix      = "sudo systemctl stop ze.service"
	serviceStartCommand = "sudo systemctl start ze.service"
	manualDaemonStopFix = "ze signal stop"
	versionListFix      = "ze show version list"

	// maxTarEntries is far above a release archive, which holds a launcher and
	// one version. It is the bound self-update puts on the same archive.
	maxTarEntries = 4096
)

type daemonStatusKind uint8

const (
	daemonStatusNone daemonStatusKind = iota + 1
	daemonStatusKnown
	daemonStatusUnknownService
	daemonStatusUnknown
)

type daemonStatus struct {
	kind          daemonStatusKind
	activeRelease string
	configDir     string
}

type versionRuntime struct {
	executable     func() (string, error)
	evalSymlinks   func(string) (string, error)
	detectPlatform func() (*host.PlatformInfo, error)
	envVersion     func() string
	runningRelease func() string
	service        install.NativeService
	acquireLock    func(configDir string) (io.Closer, error)
	ownerName      func(path string) string
	checkWritable  func(dir string) error
	trustedKeys    func() []updatesig.PublicKey
	probeVPPBundle func(binPath, vppProgramDir string) (string, bool)
	targetOS       string
	targetArch     string
	stdout         io.Writer
	stderr         io.Writer
}

func defaultVersionRuntime() *versionRuntime {
	service, _ := install.Service()
	return &versionRuntime{
		executable:     os.Executable,
		evalSymlinks:   filepath.EvalSymlinks,
		detectPlatform: host.DetectPlatform,
		envVersion:     func() string { return env.Get(installlayout.EnvVersion) },
		runningRelease: version.Release,
		service:        service,
		acquireLock:    storage.AcquireMaintenance,
		ownerName:      fileOwnerName,
		checkWritable:  probeDirWritable,
		trustedKeys:    releasekeys.Keys,
		probeVPPBundle: defaultProbeVPPBundle,
		targetOS:       runtime.GOOS,
		targetArch:     runtime.GOARCH,
		stdout:         os.Stdout,
		stderr:         os.Stderr,
	}
}

// listInstalledVersions is registered with internal/component/cmd/show so both
// `ze show version list` and the daemon RPC `ze-cmd:show-version-list` produce
// identical rows.
func listInstalledVersions(daemonContext bool) ([]show.VersionListRow, error) {
	return defaultVersionRuntime().listVersions(daemonContext)
}

// RunCheckUninstallVersion validates whether a named release can be removed.
// Invoked by launcher.sh before removing the release directory (Q-1 (a), AC-40, AC-52).
func RunCheckUninstallVersion(args []string) int {
	rt := defaultVersionRuntime()
	if _, err := rt.checkUninstallVersion(args); err != nil {
		rt.writeError(err)
		return exitError
	}
	return exitOK
}

// RunUninstallVersion validates and removes one installed release directory.
// When invoked through launcher.sh, the launcher runs `uninstall check-version`
// and removes the directory itself; calling the binary directly reaches here.
func RunUninstallVersion(args []string) int {
	rt := defaultVersionRuntime()
	if slices.ContainsFunc(args, isHelpToken) {
		_, _ = fmt.Fprintln(rt.stderr, "usage: ze uninstall version <release>")
		return exitOK
	}
	plan, err := rt.checkUninstallVersion(args)
	if err != nil {
		rt.writeError(err)
		return exitError
	}
	if err := removeVersionDir(plan.zeHome, plan.release); err != nil {
		rt.writeError(err)
		return exitError
	}
	var msg textbuf.Buffer
	msg.Str("removed release ").Str(plan.release).Str(" from ").Str(plan.zeHome)
	_, _ = fmt.Fprintln(rt.stdout, msg.String())
	return exitOK
}

// RunInstallVerifyRelease verifies a signed release tarball before launcher.sh
// extracts it (Q-2 (c), AC-33, AC-52).
func RunInstallVerifyRelease(args []string) int {
	rt := defaultVersionRuntime()
	if len(args) > 0 && isHelpToken(args[0]) {
		_, _ = fmt.Fprintln(rt.stderr, "usage: ze install verify-release [--trusted-keys <file>] <tarball>")
		return exitOK
	}
	if err := rt.verifyRelease(args); err != nil {
		rt.writeError(err)
		return exitError
	}
	return exitOK
}

// RunInstallReleaseHint answers a request for help anywhere on an `ze install
// release` line, which the launcher passes on, or direct binary invocation
// without the launcher.
func RunInstallReleaseHint(args []string) int {
	if slices.ContainsFunc(args, isHelpToken) {
		_, _ = os.Stdout.WriteString("usage: ze install release <tarball>\n\n" +
			"Adds the version in a release archive beside the installed ones.\n" +
			"The installed Ze first checks the signature files, which must be in the\n" +
			"directory of the archive. Without an installed version nothing is checked,\n" +
			"and a warning says so.\n")
		return exitOK
	}
	_, _ = fmt.Fprintln(os.Stderr, opererr.New(
		"'ze install release' must be invoked through the Ze launcher (<prefix>/bin/ze)",
		"the launcher verifies the archive with the installed Ze binary and extracts it into the installation root",
		"sudo /usr/local/bin/ze install release <tarball>",
	))
	return exitError
}

func (rt *versionRuntime) writeError(err error) {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		_, _ = fmt.Fprintln(rt.stderr, opErr)
		return
	}
	_, _ = fmt.Fprintln(rt.stderr, opererr.Wrap(
		err,
		"Ze version operation did not finish",
		"correct the reported problem before retrying",
		versionListFix,
	))
}

func (rt *versionRuntime) resolvedExecutable() (string, error) {
	exe, err := rt.executable()
	if err != nil {
		return "", opererr.Wrap(
			err,
			"cannot locate the running Ze executable",
			"Ze needs its own executable path to find installed releases",
			"ze doctor",
		)
	}
	resolved, err := rt.evalSymlinks(exe)
	if err == nil {
		return resolved, nil
	}
	return exe, nil
}

func (rt *versionRuntime) detectAppliance() (bool, error) {
	platform, err := rt.detectPlatform()
	if err != nil {
		return false, err
	}
	if platform == nil {
		return false, errors.New("platform detection returned no host information")
	}
	return platform.Type == host.PlatformGokrazy, nil
}

func (rt *versionRuntime) listVersions(daemonContext bool) ([]show.VersionListRow, error) {
	exe, err := rt.resolvedExecutable()
	if err != nil {
		return nil, err
	}

	appliance, platErr := rt.detectAppliance()
	if platErr != nil {
		return nil, opererr.Wrap(
			platErr,
			"cannot determine host platform for installed Ze releases",
			"Ze checks the host platform to distinguish an appliance image from a local installation",
			"ze doctor",
		)
	}
	if appliance {
		running := show.DaemonRunningUnknown
		if daemonContext {
			running = show.DaemonRunningYes
		} else {
			status := rt.probeDaemon(paths.ConfigDirFromBinary(exe), "")
			switch status.kind {
			case daemonStatusNone:
				running = show.DaemonRunningNo
			case daemonStatusKnown:
				running = show.DaemonRunningYes
			case daemonStatusUnknownService, daemonStatusUnknown:
				running = show.DaemonRunningUnknown
			}
		}
		applianceVPPDir := filepath.Join(filepath.Dir(exe), "vpp")
		if folder, folderErr := programbundle.Folder(); folderErr == nil {
			applianceVPPDir = filepath.Join(folder, "vpp")
		}
		vppBundle, vppOnDisk := rt.inspectVPPBundle(exe, applianceVPPDir)
		return []show.VersionListRow{{
			Release:       rt.runningRelease(),
			Latest:        true,
			Selected:      true,
			DaemonRunning: running,
			Owner:         rt.ownerName(exe),
			Path:          exe,
			VPPBundle:     vppBundle,
			VPPOnDisk:     vppOnDisk,
		}}, nil
	}

	if prefix, runningRel, versioned := installlayout.PrefixFromBinary(exe); versioned {
		entries, err := installlayout.ListVersions(installlayout.ZeHome(prefix))
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			method, methodErr := installlayout.InstallMethod(prefix)
			if methodErr == nil && method != "" && len(entries) > 1 {
				// A package install holds one version; if an upgrade is mid-flight,
				// report the active/latest package version as the single row.
				entries = entries[:1]
			}

			selected := rt.envVersion()
			if selected == "" {
				selected = entries[0].Release
			}

			var status daemonStatus
			if daemonContext {
				if runningRel == "" {
					status = daemonStatus{kind: daemonStatusUnknownService}
				} else {
					status = daemonStatus{kind: daemonStatusKnown, activeRelease: runningRel}
				}
			} else {
				configDir := paths.ConfigDirFromBinary(exe)
				status = rt.probeDaemon(configDir, runningRel)
			}

			rows := make([]show.VersionListRow, 0, len(entries))
			for i, entry := range entries {
				binPath := filepath.Join(entry.Dir, installlayout.BinaryName)
				vppDir := filepath.Join(entry.Dir, "vpp")
				vppBundle, vppOnDisk := rt.inspectVPPBundle(binPath, vppDir)
				rows = append(rows, show.VersionListRow{
					Release:       entry.Release,
					Latest:        i == 0,
					Selected:      entry.Release == selected,
					DaemonRunning: daemonStateForRelease(status, entry.Release),
					Owner:         rt.ownerName(entry.Dir),
					Path:          entry.Dir,
					VPPBundle:     vppBundle,
					VPPOnDisk:     vppOnDisk,
				})
			}
			return rows, nil
		}
	}

	return rt.singleBinaryRow(exe, daemonContext), nil
}

func (rt *versionRuntime) singleBinaryRow(exe string, daemonContext bool) []show.VersionListRow {
	running := show.DaemonRunningUnknown
	if daemonContext {
		running = show.DaemonRunningYes
	} else {
		status := rt.probeDaemon(paths.ConfigDirFromBinary(exe), "")
		if status.kind == daemonStatusNone {
			running = show.DaemonRunningNo
		}
	}
	vppBundle, vppOnDisk := rt.inspectVPPBundle(exe, filepath.Join(filepath.Dir(exe), "vpp"))
	return []show.VersionListRow{{
		Release:       rt.runningRelease(),
		Latest:        true,
		Selected:      true,
		DaemonRunning: running,
		Owner:         rt.ownerName(exe),
		Path:          exe,
		VPPBundle:     vppBundle,
		VPPOnDisk:     vppOnDisk,
	}}
}

func (rt *versionRuntime) inspectVPPBundle(binPath, vppProgramDir string) (string, bool) {
	if rt.probeVPPBundle != nil {
		return rt.probeVPPBundle(binPath, vppProgramDir)
	}
	return defaultProbeVPPBundle(binPath, vppProgramDir)
}

func defaultProbeVPPBundle(binPath, vppProgramDir string) (string, bool) {
	onDisk := false
	if vppProgramDir != "" {
		manifestPath := filepath.Join(vppProgramDir, programbundle.RuntimeSubdir, programbundle.ManifestFileName)
		if info, err := os.Lstat(manifestPath); err == nil {
			if info.Mode().IsRegular() {
				onDisk = true
			}
		}
	}
	if binPath == "" {
		return show.VPPBundleNone, onDisk
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "vpp", "bundle", "info", "--json") //nolint:gosec // G204: binPath is the installed ze binary inside version dir
	cleanEnv := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ZE_VERSION=") {
			continue
		}
		cleanEnv = append(cleanEnv, kv)
	}
	cmd.Env = cleanEnv
	out, err := cmd.Output()
	if err != nil {
		return show.VPPBundleNone, onDisk
	}
	var parsed struct {
		Carried      bool   `json:"carried"`
		Version      string `json:"version"`
		SourceCommit string `json:"source_commit"`
		PatchDigest  string `json:"patch_digest"`
	}
	if jsonErr := json.Unmarshal(out, &parsed); jsonErr != nil {
		return show.VPPBundleNone, onDisk
	}
	if !parsed.Carried {
		return show.VPPBundleNone, onDisk
	}
	if parsed.Version == "" {
		return show.VPPBundleNone, onDisk
	}
	if parsed.SourceCommit == "" {
		return show.VPPBundleNone, onDisk
	}
	if parsed.PatchDigest == "" {
		return show.VPPBundleNone, onDisk
	}
	var label textbuf.Buffer
	label.Str(parsed.Version).Str(" commit=").Str(parsed.SourceCommit).Str(" patches=").Str(parsed.PatchDigest)
	return label.String(), onDisk
}

func daemonStateForRelease(status daemonStatus, release string) string {
	switch status.kind {
	case daemonStatusNone:
		return show.DaemonRunningNo
	case daemonStatusKnown:
		if status.activeRelease == release {
			return show.DaemonRunningYes
		}
		return show.DaemonRunningNo
	case daemonStatusUnknownService, daemonStatusUnknown:
		return show.DaemonRunningUnknown
	default:
		return show.DaemonRunningUnknown
	}
}

// probeDaemon determines whether a daemon runs for configDir and, if so, which
// release it runs. It combines storage.AcquireMaintenance with the registered
// NativeService owner and never guesses when either answer is unavailable.
func (rt *versionRuntime) probeDaemon(configDir, _ string) daemonStatus {
	status := daemonStatus{kind: daemonStatusUnknown, configDir: configDir}

	serviceAvailable := false
	serviceRunning := false
	serviceChecked := false
	if rt.service != nil {
		if avail, err := rt.service.Available(); err == nil && avail {
			serviceAvailable = true
			if running, runErr := rt.service.Running(); runErr == nil {
				serviceRunning = running
				serviceChecked = true
			}
		}
	}

	lockBusy := false
	lockFree := false
	if configDir == "" {
		lockFree = true
	} else {
		dbPath := filepath.Join(configDir, storage.TreeName)
		if _, statErr := os.Lstat(dbPath); errors.Is(statErr, os.ErrNotExist) {
			lockFree = true
		} else if statErr == nil {
			guard, lockErr := rt.acquireLock(configDir)
			if lockErr == nil {
				_ = guard.Close() //nolint:errcheck // probe only
				lockFree = true
			} else if errors.Is(lockErr, storage.ErrBusy) {
				lockBusy = true
			}
		}
	}

	if lockFree && !serviceRunning {
		if !serviceAvailable {
			status.kind = daemonStatusNone
			return status
		}
		if serviceChecked {
			status.kind = daemonStatusNone
			return status
		}
	}

	if serviceRunning {
		if rel, known := rt.activeServiceRelease(serviceAvailable); known {
			status.kind = daemonStatusKnown
			status.activeRelease = rel
			return status
		}
		status.kind = daemonStatusUnknownService
		return status
	}
	if lockBusy {
		if rel, known := rt.activeServiceRelease(serviceAvailable); known {
			status.kind = daemonStatusKnown
			status.activeRelease = rel
			return status
		}
		status.kind = daemonStatusUnknown
		return status
	}

	// Lock check was inconclusive (for example EACCES on ze-owned store).
	// Still ask systemd if it can report an active executable.
	if rel, known := rt.activeServiceRelease(serviceAvailable); known {
		status.kind = daemonStatusKnown
		status.activeRelease = rel
		return status
	}
	return status
}

func (rt *versionRuntime) activeServiceRelease(serviceAvailable bool) (string, bool) {
	if !serviceAvailable {
		return "", false
	}
	activeExe, exeErr := rt.service.ActiveExecutable()
	if exeErr != nil {
		return "", false
	}
	if activeExe == "" {
		return "", false
	}
	_, activeRel, ok := installlayout.PrefixFromBinary(activeExe)
	if !ok {
		return "", false
	}
	if activeRel == "" {
		return "", false
	}
	return activeRel, true
}

type uninstallVersionPlan struct {
	zeHome  string
	release string
	dir     string
}

func (rt *versionRuntime) checkUninstallVersion(args []string) (uninstallVersionPlan, error) {
	appliance, platErr := rt.detectAppliance()
	if platErr != nil {
		return uninstallVersionPlan{}, opererr.Wrap(
			platErr,
			"cannot determine host platform before removing a Ze version",
			"Ze checks the host platform to guard appliance images from per-version deletion",
			"ze doctor",
		)
	}
	if appliance {
		return uninstallVersionPlan{}, opererr.New(
			"cannot remove a Ze version on an appliance",
			"an appliance image holds one version and is replaced whole",
			appliancePushFix,
		)
	}

	exe, err := rt.resolvedExecutable()
	if err != nil {
		return uninstallVersionPlan{}, err
	}

	prefix, _, ok := installlayout.PrefixFromBinary(exe)
	if !ok {
		return uninstallVersionPlan{}, opererr.New(
			"this Ze binary is not installed in a versioned layout",
			"version removal applies to installations under <prefix>/lib/ze/<release>/",
			versionListFix,
		)
	}

	if err := checkPackageManagerRefusal(prefix); err != nil {
		return uninstallVersionPlan{}, err
	}

	zeHome := installlayout.ZeHome(prefix)
	entries, err := installlayout.ListVersions(zeHome)
	if err != nil {
		return uninstallVersionPlan{}, err
	}

	if len(args) == 0 {
		return uninstallVersionPlan{}, missingReleaseArgError(entries)
	}
	targetRelease := strings.TrimSpace(args[0])
	if targetRelease == "" {
		return uninstallVersionPlan{}, missingReleaseArgError(entries)
	}
	if len(args) > 1 {
		return uninstallVersionPlan{}, opererr.New(
			"unexpected extra argument '"+args[1]+"' after release '"+args[0]+"'",
			"ze uninstall version removes one release at a time",
			"ze uninstall version "+args[0],
		)
	}

	var matched installlayout.VersionEntry
	found := false
	for _, entry := range entries {
		if entry.Release == targetRelease {
			matched = entry
			found = true
			break
		}
	}
	if !found {
		return uninstallVersionPlan{}, missingVersionError(targetRelease, zeHome, entries)
	}

	configDir := paths.ConfigDirFromBinary(exe)
	if err := rt.checkDaemonAllowsRemoval(configDir, targetRelease); err != nil {
		return uninstallVersionPlan{}, err
	}

	if writeErr := rt.checkDirRemovalPermission(zeHome, matched.Dir, targetRelease); writeErr != nil {
		return uninstallVersionPlan{}, writeErr
	}

	return uninstallVersionPlan{
		zeHome:  zeHome,
		release: matched.Release,
		dir:     matched.Dir,
	}, nil
}

func missingReleaseArgError(entries []installlayout.VersionEntry) error {
	fix := versionListFix
	if len(entries) > 0 {
		fix = "ze uninstall version " + entries[0].Release
	}
	return opererr.New(
		"no release version specified for removal",
		"specify which installed release to remove: ze uninstall version <release>",
		fix,
	)
}

func (rt *versionRuntime) checkDaemonAllowsRemoval(configDir, release string) error {
	status := rt.probeDaemon(configDir, "")
	switch status.kind {
	case daemonStatusNone:
		return nil
	case daemonStatusKnown:
		if status.activeRelease != release {
			return nil
		}
		var problem textbuf.Buffer
		problem.Str("cannot remove release ").Str(release).Str(": ze.service is currently running from it")
		var why textbuf.Buffer
		why.Str("removing a version under a running daemon breaks its plugins; after stopping, run 'ze uninstall version ").
			Str(release).Str("' and '").Str(serviceStartCommand).Byte('\'')
		return opererr.New(problem.String(), why.String(), serviceStopFix)
	case daemonStatusUnknownService:
		var problem textbuf.Buffer
		problem.Str("cannot remove release ").Str(release).Str(": ze.service is running and its active version cannot be determined")
		return opererr.New(
			problem.String(),
			"stop ze.service before removing a release so the running daemon is not disrupted",
			serviceStopFix,
		)
	case daemonStatusUnknown:
		// Distinguish "daemon is running with unknown version" from "lock could
		// not be read because caller is non-root".
		lockBusy := false
		lockPermDenied := false
		if configDir != "" {
			dbPath := filepath.Join(configDir, storage.TreeName)
			if _, statErr := os.Lstat(dbPath); statErr == nil {
				guard, lockErr := rt.acquireLock(configDir)
				switch {
				case lockErr == nil:
					_ = guard.Close() //nolint:errcheck // probe only
				case errors.Is(lockErr, storage.ErrBusy):
					lockBusy = true
				default:
					lockPermDenied = true
				}
			}
		}
		if lockBusy {
			var problem textbuf.Buffer
			problem.Str("cannot remove release ").Str(release).Str(": a Ze daemon owns ").Str(configDir).Str(" and its version cannot be read")
			return opererr.New(
				problem.String(),
				"stop the running Ze daemon before removing any installed release",
				manualDaemonStopFix,
			)
		}
		if lockPermDenied {
			// Cannot inspect store lock as non-root; require elevation.
			var problem textbuf.Buffer
			problem.Str("cannot check whether a daemon owns ").Str(configDir)
			return opererr.New(
				problem.String(),
				"permission is required to inspect the store lock and remove release "+release,
				"sudo ze uninstall version "+release,
			)
		}
		return opererr.New(
			"cannot determine whether a Ze daemon is running release "+release,
			"stop ze.service before removing a release",
			serviceStopFix,
		)
	default:
		return opererr.New(
			"cannot determine whether a Ze daemon is running release "+release,
			"stop ze.service before removing a release",
			serviceStopFix,
		)
	}
}

func (rt *versionRuntime) checkDirRemovalPermission(zeHome, verDir, release string) error {
	if err := rt.checkWritable(zeHome); err != nil {
		owner := rt.ownerName(zeHome)
		var problem textbuf.Buffer
		problem.Str("cannot remove release ").Str(release).Str(": ").Str(zeHome).Str(" is not writable by this user")
		var why textbuf.Buffer
		why.Str("directory ").Str(zeHome).Str(" is owned by ").Str(owner)
		return opererr.New(problem.String(), why.String(), "sudo ze uninstall version "+release)
	}
	if err := rt.checkWritable(verDir); err != nil {
		owner := rt.ownerName(verDir)
		var problem textbuf.Buffer
		problem.Str("cannot remove release ").Str(release).Str(": ").Str(verDir).Str(" is not writable by this user")
		var why textbuf.Buffer
		why.Str("directory ").Str(verDir).Str(" is owned by ").Str(owner)
		return opererr.New(problem.String(), why.String(), "sudo ze uninstall version "+release)
	}
	return nil
}

func checkPackageManagerRefusal(prefix string) error {
	method, err := installlayout.InstallMethod(prefix)
	if err != nil {
		return err
	}
	if method == "" {
		return nil
	}
	return packageRemovalRefusal(method, installlayout.InstallMethodPath(prefix))
}

func packageRemovalRefusal(method, markerPath string) *opererr.Error {
	fix := packageRemoveCommand(method)
	var problem textbuf.Buffer
	problem.Str("this Ze installation is managed by ").Str(method).Str(" (").Str(markerPath).Byte(')')
	return opererr.New(
		problem.String(),
		"the package manager owns these files and must remove or upgrade them",
		fix,
	)
}

func packageRemoveCommand(method string) string {
	switch method {
	case installlayout.InstallMethodDeb:
		return "sudo apt remove ze"
	case installlayout.InstallMethodRPM:
		return "sudo dnf remove ze"
	case installlayout.InstallMethodHomebrew:
		return "brew uninstall ze"
	default:
		return "remove Ze using its system package manager"
	}
}

func packageUpgradeCommand(method string) string {
	switch method {
	case installlayout.InstallMethodDeb:
		return "sudo apt install --only-upgrade ze"
	case installlayout.InstallMethodRPM:
		return "sudo dnf upgrade ze"
	case installlayout.InstallMethodHomebrew:
		return "brew upgrade ze"
	default:
		return "upgrade Ze using its system package manager"
	}
}

func missingVersionError(given, zeHome string, entries []installlayout.VersionEntry) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("release '").Str(given).Str("' is not installed in ").Str(zeHome)
	var why textbuf.Buffer
	if len(entries) == 0 {
		why.Str("no Ze releases are installed in ").Str(zeHome)
	} else {
		why.Str("installed versions: ")
		for i, entry := range entries {
			if i > 0 {
				why.Str(", ")
			}
			why.Str(entry.Release)
		}
	}
	return opererr.New(problem.String(), why.String(), versionListFix)
}

// removeVersionDir atomically hides <zeHome>/<release> under a dot-prefixed
// name and removes it so a half-removed directory is never visible as a version.
func removeVersionDir(zeHome, release string) error {
	return removeVersionDirWith(zeHome, release, os.RemoveAll)
}

// removeVersionDirWith is removeVersionDir with remove deleting each directory.
func removeVersionDirWith(zeHome, release string, remove func(string) error) error {
	if !version.IsValidRelease(release) {
		return opererr.New(
			"invalid release name '"+release+"'",
			"only valid CalVer release directories can be removed",
			versionListFix,
		)
	}
	target := filepath.Join(zeHome, release)
	info, err := os.Lstat(target)
	if err != nil {
		return opererr.Wrap(err, "cannot inspect release directory "+target, "release directory must exist before removal", versionListFix)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return opererr.New("refusing to remove symbolic link "+target, "a valid release directory is never a symbolic link", versionListFix)
	}
	if !info.IsDir() {
		return opererr.New("refusing to remove non-directory "+target, "a valid release entry must be a directory", versionListFix)
	}
	if err := removeReplaced(zeHome, release, remove); err != nil {
		return err
	}

	var hiddenName textbuf.Buffer
	hiddenName.Str(".removing-").Str(release).Byte('-').Int(int64(os.Getpid()))
	hidden := filepath.Join(zeHome, hiddenName.String())
	if err := os.Rename(target, hidden); err != nil {
		return opererr.Wrap(
			err,
			"cannot hide release directory "+target+" before removal",
			"atomic rename requires write permission on "+zeHome,
			"sudo ze uninstall version "+release,
		)
	}
	if err := remove(hidden); err != nil {
		return opererr.Wrap(
			err,
			"cannot delete hidden release directory "+hidden,
			"the release is already hidden from the launcher; clean up the directory manually",
			"sudo rm -rf "+hidden,
		)
	}
	return nil
}

// removeReplaced deletes every copy of release that an interrupted installation
// left as .replaced-<release>.<pid>. The launcher would put such a copy back as
// the release once the release is gone (restore_replaced in launcher.sh), so a
// copy that stays refuses the removal.
func removeReplaced(zeHome, release string, remove func(string) error) error {
	entries, err := os.ReadDir(zeHome)
	if err != nil {
		return opererr.Wrap(err, "cannot look for older copies of release "+release+" in "+zeHome,
			"a copy that stays would come back when the release is removed", "sudo ls -A "+shellArgument(zeHome))
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".replaced-"+release+".") {
			continue
		}
		older := filepath.Join(zeHome, entry.Name())
		if err := remove(older); err != nil {
			launcher := installlayout.LauncherPath(filepath.Dir(filepath.Dir(zeHome)))
			return opererr.Wrap(err,
				"release "+release+" was not removed, because its older copy "+older+" could not be deleted",
				"an interrupted installation left that copy, and a later start would put it back as release "+release,
				"sudo rm -rf "+shellArgument(older)+" && sudo "+shellArgument(launcher)+" uninstall version "+release)
		}
	}
	return nil
}

// verifyRelease verifies a release tarball's signed update statement, SHA-256
// digest, exact size, target OS/arch, and safe archive membership before
// extraction (Q-2 (c), AC-33, AC-52).
func (rt *versionRuntime) verifyRelease(args []string) error {
	appliance, platErr := rt.detectAppliance()
	if platErr != nil {
		return opererr.Wrap(
			platErr,
			"cannot determine host platform before verifying a release tarball",
			"Ze checks the host platform to guard appliance images from tarball installs",
			"ze doctor",
		)
	}
	if appliance {
		return opererr.New(
			"cannot install a release tarball on an appliance",
			"an appliance image is immutable and is replaced whole",
			appliancePushFix,
		)
	}

	if exe, err := rt.resolvedExecutable(); err == nil {
		if prefix, _, ok := installlayout.PrefixFromBinary(exe); ok {
			if method, mErr := installlayout.InstallMethod(prefix); mErr != nil {
				return mErr
			} else if method != "" {
				var problem textbuf.Buffer
				problem.Str("cannot install a tarball over a ").Str(method).Str("-managed Ze installation")
				return opererr.New(
					problem.String(),
					"the package manager owns these files",
					packageUpgradeCommand(method),
				)
			}
		}
	}

	fs := flag.NewFlagSet("install verify-release", flag.ContinueOnError)
	fs.SetOutput(rt.stderr)
	trustedKeysFile := fs.String("trusted-keys", "", "Path to OpenSSH authorized_keys file with trusted release keys")
	if err := fs.Parse(args); err != nil {
		return opererr.Wrap(err, "invalid install verify-release flags", "pass a release tarball path", "ze install release <tarball>")
	}
	if fs.NArg() != 1 {
		return opererr.New(
			"install verify-release requires exactly one release tarball path",
			"provide the downloaded ze_<release>_<os>_<arch>.tar.gz archive",
			"ze install release <tarball>",
		)
	}
	tarballPath := fs.Arg(0)

	keys, err := rt.loadTrustedKeys(*trustedKeysFile)
	if err != nil {
		return err
	}

	stmtBytes, sigBytes, err := readReleaseSidecars(tarballPath)
	if err != nil {
		return err
	}

	verified, err := updatesig.VerifyBinary(stmtBytes, sigBytes, keys)
	if err != nil {
		return opererr.Wrap(
			err,
			"release signature verification failed for "+tarballPath,
			"Ze refuses to extract an archive whose SSHSIG update statement does not verify against trusted release keys",
			"download an official release archive and its matching .statement and .statement.sig files",
		)
	}

	stmt := verified.Statement
	if !version.IsValidRelease(stmt.Version) {
		return opererr.New(
			"signed release statement carries invalid version '"+stmt.Version+"'",
			"release versions must match YY.WW.DR",
			"download an official Ze release archive",
		)
	}
	if stmt.Flavor != updatesig.FlavorDistro {
		return opererr.New(
			"signed release statement flavor is '"+stmt.Flavor+"', expected '"+updatesig.FlavorDistro+"'",
			"only distro release archives can be installed into a versioned layout",
			"download the distro release tarball for this host",
		)
	}
	if stmt.OS != rt.targetOS {
		var problem textbuf.Buffer
		problem.Str("release archive targets OS '").Str(stmt.OS).Str("', but this host runs '").Str(rt.targetOS).Byte('\'')
		return opererr.New(problem.String(), "refusing to install a release built for another operating system", "download the release tarball matching "+rt.targetOS+"/"+rt.targetArch)
	}
	if stmt.Arch != rt.targetArch {
		var problem textbuf.Buffer
		problem.Str("release archive targets arch '").Str(stmt.Arch).Str("', but this host runs '").Str(rt.targetArch).Byte('\'')
		return opererr.New(problem.String(), "refusing to install a release built for another architecture", "download the release tarball matching "+rt.targetOS+"/"+rt.targetArch)
	}

	if err := verifyFileDigestAndSize(tarballPath, stmt.SHA256, stmt.Size); err != nil {
		return err
	}
	return verifyReleaseArchiveMembers(tarballPath, stmt.Version)
}

func (rt *versionRuntime) loadTrustedKeys(keysFile string) ([]updatesig.PublicKey, error) {
	if keysFile != "" {
		data, err := os.ReadFile(keysFile) //nolint:gosec // operator-specified key file
		if err != nil {
			return nil, opererr.Wrap(err, "cannot read trusted keys file "+keysFile, "verification requires readable "+updatesig.SupportedKeyTypesSummary+" public keys", "check permissions on "+keysFile)
		}
		keys, err := updatesig.ParseAuthorizedKeys(data)
		if err != nil {
			return nil, opererr.Wrap(err, "invalid trusted keys file "+keysFile, "only "+updatesig.SupportedKeyTypesSummary+" public keys are accepted", "check "+keysFile)
		}
		if len(keys) == 0 {
			return nil, opererr.New("trusted keys file "+keysFile+" contains no keys", "verification fails closed without at least one trusted "+updatesig.SupportedKeyTypesSummary+" key", "add a valid "+updatesig.SupportedKeyTypesSummary+" release key to "+keysFile)
		}
		return keys, nil
	}
	keys := rt.trustedKeys()
	if len(keys) == 0 {
		return nil, opererr.New(
			"no trusted release signing keys are compiled into this build",
			"without a trusted "+updatesig.SupportedKeyTypesSummary+" key Ze cannot check a release, and 'ze install release' takes no key file. The command below checks the archive against a key file and installs nothing. An official release build carries the keys",
			"ze install verify-release --trusted-keys <keys-file> <tarball>",
		)
	}
	return keys, nil
}

// readReleaseSidecars locates the signed statement and signature beside
// tarballPath. It accepts either:
//   - <tarball>.statement and <tarball>.statement.sig
//   - <stem>.ze-update.json and <stem>.ze-update.json.sig (where <stem> strips .tar.gz)
func readReleaseSidecars(tarballPath string) (stmtBytes, sigBytes []byte, err error) {
	type pair struct {
		stmt string
		sig  string
	}
	candidates := []pair{
		{stmt: tarballPath + ".statement", sig: tarballPath + ".statement.sig"},
	}
	if stem, ok := strings.CutSuffix(tarballPath, ".tar.gz"); ok {
		candidates = append(candidates, pair{
			stmt: stem + ".ze-update.json",
			sig:  stem + ".ze-update.json.sig",
		})
	}

	for _, c := range candidates {
		sData, sErr := os.ReadFile(c.stmt) //nolint:gosec // sidecar beside caller tarball
		if errors.Is(sErr, fs.ErrNotExist) {
			continue
		}
		if sErr != nil {
			return nil, nil, opererr.Wrap(sErr, "cannot read release statement "+c.stmt, "signature verification requires the signed statement sidecar", "check permissions on "+c.stmt)
		}
		sigData, sigErr := os.ReadFile(c.sig) //nolint:gosec // sidecar beside caller tarball
		if sigErr != nil {
			return nil, nil, opererr.Wrap(sigErr, "cannot read release signature "+c.sig, "signature verification requires the matching .sig sidecar beside "+c.stmt, "download "+filepath.Base(c.sig)+" beside "+filepath.Base(tarballPath))
		}
		return sData, sigData, nil
	}

	return nil, nil, opererr.New(
		"missing signed release statement beside "+tarballPath,
		"Ze requires "+filepath.Base(tarballPath)+".statement and .statement.sig (or matching .ze-update.json and .sig) to verify a release before extraction",
		"download the release statement and signature beside "+tarballPath,
	)
}

func verifyFileDigestAndSize(filePath, wantSHA256 string, wantSize int64) error {
	f, err := os.Open(filePath) //nolint:gosec // cliio:allow release tarball needs adjacent sidecar files and two passes (hash then tar inspection), never "-"
	if err != nil {
		return opererr.Wrap(err, "cannot open release archive "+filePath, "Ze must hash the archive before extraction", "check permissions on "+filePath)
	}
	defer f.Close() //nolint:errcheck // read-only file

	h := sha256.New()
	limited := io.LimitReader(f, updatesig.MaxBinarySize+1)
	n, err := io.Copy(h, limited)
	if err != nil {
		return opererr.Wrap(err, "cannot read release archive "+filePath, "hashing the release archive failed", "re-download "+filePath)
	}
	if n != wantSize {
		var problem textbuf.Buffer
		problem.Str("release archive size mismatch for ").Str(filePath).Str(": got ").Int(n).Str(" bytes, signed statement expects ").Int(wantSize)
		return opererr.New(problem.String(), "the archive is truncated or tampered", "re-download "+filepath.Base(filePath)+" from the official release")
	}
	gotSHA := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(gotSHA), []byte(wantSHA256)) != 1 {
		var problem textbuf.Buffer
		problem.Str("SHA-256 mismatch for ").Str(filePath).Str(": got ").Str(gotSHA).Str(", signed statement expects ").Str(wantSHA256)
		return opererr.New(problem.String(), "the archive bytes do not match the signed statement", "re-download "+filepath.Base(filePath)+" from the official release")
	}
	return nil
}

// verifyReleaseArchiveMembers inspects every member of a release .tar.gz before
// extraction, refusing path traversal, absolute paths, members outside
// usr/local/, symlinks, hard links, devices, setuid/setgid bits, and archives
// missing usr/local/lib/ze/<release>/ze.
func verifyReleaseArchiveMembers(tarballPath, release string) error {
	f, err := os.Open(tarballPath) //nolint:gosec // cliio:allow release tarball needs adjacent sidecar files and two passes (hash then tar inspection), never "-"
	if err != nil {
		return opererr.Wrap(err, "cannot open release archive "+tarballPath, "archive safety inspection failed", "check permissions on "+tarballPath)
	}
	defer f.Close() //nolint:errcheck // read-only file

	gz, err := gzip.NewReader(f)
	if err != nil {
		return opererr.Wrap(err, "release archive "+tarballPath+" is not valid gzip", "Ze expects a gzip-compressed tar archive", "re-download "+filepath.Base(tarballPath))
	}
	defer gz.Close() //nolint:errcheck // read-only stream

	tr := tar.NewReader(gz)
	expectedBin := "usr/local/lib/ze/" + release + "/ze"
	allowedDirPrefix := "usr/local/lib/ze/" + release + "/"
	foundBin := false

	for members := 0; ; members++ { // Ends at the end of the archive, or at maxTarEntries.
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return opererr.Wrap(err, "cannot read tar member in "+tarballPath, "archive is corrupted", "re-download "+filepath.Base(tarballPath))
		}
		if members == maxTarEntries {
			var problem textbuf.Buffer
			problem.Str("release archive ").Str(tarballPath).Str(" holds more than ").Int(maxTarEntries).Str(" files and directories")
			return opererr.New(problem.String(), "Ze checks every member before extraction, and a release archive holds far fewer", "download an official release archive")
		}
		if err := validateTarHeader(hdr, tarballPath, allowedDirPrefix); err != nil {
			return err
		}
		clean := path.Clean(hdr.Name)
		if clean == expectedBin {
			if hdr.Typeflag != tar.TypeReg {
				return opererr.New("release member "+clean+" is not a regular file", "the version binary must be a regular executable file", "download an official release archive")
			}
			if hdr.Mode&0o111 == 0 {
				return opererr.New("release member "+clean+" is not executable", "the version binary must carry executable permissions", "download an official release archive")
			}
			foundBin = true
		}
	}

	if !foundBin {
		return opererr.New(
			"release archive "+tarballPath+" does not contain "+expectedBin,
			"the archive does not match the release version declared in its signed statement",
			"download an official release archive",
		)
	}
	return nil
}

func validateTarHeader(hdr *tar.Header, tarballPath, allowedDirPrefix string) error {
	raw := hdr.Name
	if raw == "" {
		return opererr.New("release archive "+tarballPath+" contains an empty member name", "archive member paths must be explicit relative paths under usr/local/", "download an official release archive")
	}
	if strings.HasPrefix(raw, "/") {
		return opererr.New("release archive "+tarballPath+" contains absolute path '"+raw+"'", "release archives must use relative paths without a leading slash", "download an official release archive")
	}
	for part := range strings.SplitSeq(raw, "/") {
		if part == ".." {
			return opererr.New("release archive "+tarballPath+" contains path traversal '"+raw+"'", "archive members must not escape usr/local/", "download an official release archive")
		}
	}

	switch hdr.Typeflag {
	case tar.TypeReg, tar.TypeDir:
	case tar.TypeSymlink, tar.TypeLink:
		return opererr.New("release archive "+tarballPath+" contains link member '"+raw+"'", "links are refused inside release archives", "download an official release archive")
	default:
		return opererr.New("release archive "+tarballPath+" contains unsupported member type for '"+raw+"'", "only regular files and directories are allowed in release archives", "download an official release archive")
	}

	if hdr.Mode&0o6000 != 0 {
		return opererr.New("release archive "+tarballPath+" contains setuid/setgid member '"+raw+"'", "setuid and setgid bits are forbidden in release archives", "download an official release archive")
	}

	clean := path.Clean(raw)
	if hdr.Typeflag == tar.TypeDir {
		if isAllowedReleaseDir(clean, strings.TrimSuffix(allowedDirPrefix, "/")) {
			return nil
		}
		return opererr.New("release archive "+tarballPath+" contains unexpected directory '"+raw+"'", "members must stay within usr/local/bin and "+allowedDirPrefix, "download an official release archive")
	}

	if clean == "usr/local/bin/ze" {
		return nil
	}
	if strings.HasPrefix(clean, allowedDirPrefix) {
		return nil
	}
	return opererr.New(
		"release archive "+tarballPath+" contains member '"+raw+"' outside usr/local/bin/ze and "+allowedDirPrefix,
		"refusing to extract unexpected files into the host filesystem",
		"download an official release archive",
	)
}

func isAllowedReleaseDir(clean, versionDir string) bool {
	switch clean {
	case "usr", "usr/local", "usr/local/bin", "usr/local/lib", "usr/local/lib/ze", versionDir:
		return true
	default:
		return strings.HasPrefix(clean, versionDir+"/")
	}
}

func fileOwnerName(filePath string) string {
	info, err := os.Lstat(filePath)
	if err != nil {
		return show.DaemonRunningUnknown
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return show.DaemonRunningUnknown
	}
	var uidBuf textbuf.Buffer
	uidBuf.Uint(uint64(stat.Uid))
	uidText := uidBuf.String()
	account, err := user.LookupId(uidText)
	if err != nil {
		return uidText
	}
	return account.Username
}

func probeDirWritable(dir string) error {
	tmp, err := os.CreateTemp(dir, ".ze-access-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	closeErr := tmp.Close()
	removeErr := os.Remove(name)
	return errors.Join(closeErr, removeErr)
}

func isHelpToken(arg string) bool {
	if arg == "-h" {
		return true
	}
	return arg == "--help"
}
