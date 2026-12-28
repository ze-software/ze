// Design: docs/architecture/cli/plugin-modes.md -- native installation lifecycle.

package local

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// defaultPrefix is where a Ze that no package placed is installed.
const defaultPrefix = "/usr/local"

// distributionPrefix belongs to the package manager of the distribution.
const distributionPrefix = "/usr"

type nativeRuntime struct {
	source         string
	stdin          io.Reader
	stdout         io.Writer
	stderr         io.Writer
	bootstrap      func(string) int
	service        install.NativeService
	detectPlatform func() (*host.PlatformInfo, error)
	acquireLock    func(string) (io.Closer, error)
	operation      string
	configDir      string

	// awaitsReport records that the launcher deletes the installation only on
	// installlayout.ExitRemovalComplete.
	awaitsReport bool
}

type nativeTarget struct {
	prefix    string
	binary    string
	zeHome    string
	configDir string
}

func nativeInstallOptions() []helpfmt.HelpEntry   { return nativeOptions("install") }
func nativeUninstallOptions() []helpfmt.HelpEntry { return nativeOptions("uninstall all") }

func nativeOptions(path string) []helpfmt.HelpEntry {
	flags := registry.CommandFlags(path)
	entries := make([]helpfmt.HelpEntry, 0, len(flags))
	for _, option := range flags {
		entries = append(entries, helpfmt.HelpEntry{Name: option.Name, Desc: option.Description})
	}
	return entries
}

// RunNativeInstall initializes the host store and configures the service using
// the owners registered at startup. Binary placement belongs to the release
// tarball and launcher (Q-1 (a), AC-52), so a prefix that holds no launcher or
// no version is refused before anything changes.
func RunNativeInstall(args []string) int {
	rt, err := nativeDefaults()
	if err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err, "Native installation is unavailable", "Use a Linux host and a normal Ze executable.", "ze help install"))
		return exitError
	}
	return rt.install(args)
}

// RunBareUninstallRefusal refuses bare `ze uninstall` and directs the operator
// to the two explicit removal spellings (Q-8 (a)).
func RunBareUninstallRefusal(args []string) int {
	if len(args) > 0 && isHelpToken(args[0]) {
		_, _ = os.Stdout.WriteString("usage: ze uninstall version <release> | ze uninstall all [options]\n")
		return exitOK
	}
	fmt.Fprintln(os.Stderr, opererr.New(
		"bare 'ze uninstall' is refused",
		"specify whether to remove one release ('ze uninstall version <release>') or every release, the launcher, and the service ('ze uninstall all')",
		"ze uninstall version <release>   (or: ze uninstall all)",
	))
	return exitError
}

// RunUninstallAll removes the systemd service (and optionally state with
// --purge) once no daemon is running. The launcher removes every version
// directory and itself only when this command answers
// installlayout.ExitRemovalComplete (AC-43, AC-52, L-5). A binary outside a
// version directory has no launcher, so it answers success and names the files.
func RunUninstallAll(args []string) int {
	rt, err := nativeDefaults()
	if err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err, "Native removal is unavailable", "Use a Linux host and the selected Ze executable.", "ze help uninstall"))
		return exitError
	}
	rt.awaitsReport = installlayout.LauncherAwaitsRemoval()
	return rt.uninstallAll(args)
}

func nativeDefaults() (*nativeRuntime, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("native installation requires Linux; extract a release archive for your platform")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locate this binary: %w; run the selected Ze executable directly", err)
	}
	source, err := filepath.EvalSymlinks(self)
	if err != nil {
		return nil, fmt.Errorf("resolve this binary: %w; run the selected Ze executable directly", err)
	}
	bootstrap, _ := install.Bootstrap()
	service, _ := install.Service()
	return &nativeRuntime{
		source:         source,
		stdin:          os.Stdin,
		stdout:         os.Stdout,
		stderr:         os.Stderr,
		bootstrap:      bootstrap,
		service:        service,
		detectPlatform: host.DetectPlatform,
		acquireLock:    storage.AcquireMaintenance,
	}, nil
}

func (rt *nativeRuntime) detectAppliance() (bool, error) {
	detect := rt.detectPlatform
	if detect == nil {
		detect = host.DetectPlatform
	}
	platform, err := detect()
	if err != nil {
		return false, err
	}
	if platform == nil {
		return false, errors.New("platform detection returned no host information")
	}
	return platform.Type == host.PlatformGokrazy, nil
}

func (rt *nativeRuntime) install(args []string) (code int) {
	rt.operation = "install"
	appliance, platErr := rt.detectAppliance()
	if platErr != nil {
		return rt.refuse(platErr)
	}
	if appliance {
		return rt.refuse(opererr.New(
			"native installation is not available on an appliance",
			"an appliance image holds one version and is replaced whole",
			appliancePushFix,
		))
	}
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(rt.stderr)
	prefix := fs.String("prefix", defaultPrefix, "Installation prefix")
	noService := fs.Bool("no-service", false, "Install for foreground operation without a service")
	dryRun := fs.Bool("dry-run", false, "Show the selected paths without changing them")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}
	if fs.NArg() != 0 {
		return rt.refuse(errors.New("unexpected installation argument; run ze install --help"))
	}
	target, err := selectNativeTarget(*prefix)
	if err != nil {
		return rt.refuse(err)
	}
	rt.configDir = target.configDir
	if *dryRun {
		_, _ = fmt.Fprintln(rt.stdout, "launcher:", target.binary)
		_, _ = fmt.Fprintln(rt.stdout, "ze home:", target.zeHome)
		_, _ = fmt.Fprintln(rt.stdout, "preserve or initialize state:", target.configDir)
		_, _ = io.WriteString(rt.stdout, placementNote(target.prefix))
		return exitOK
	}
	existing, err := target.preflight(rt.source)
	if err != nil {
		return rt.refuse(err)
	}
	if err := packageStateOwnership(target.configDir); err != nil {
		return rt.refuse(err)
	}
	if err := requirePlacedZe(target.prefix); err != nil {
		return rt.refuse(err)
	}
	if !existing {
		if rt.bootstrap == nil {
			return rt.refuse(errors.New("this binary has no initializer; use a normal distro build"))
		}
	}
	service, useService, err := rt.selectedService(*noService)
	if err != nil {
		return rt.refuse(err)
	}
	if useService {
		if err := service.Preflight(target.binary, target.configDir); err != nil {
			return rt.refuse(otherServiceRefusal(err,
				"a host has one ze.service, and installing does not take it over from another installation. The command below installs for foreground operation and leaves that service alone",
				"sudo "+shellArgument(target.binary)+" install --prefix "+shellArgument(target.prefix)+" --no-service"))
		}
	}
	var stopped install.StoppedService
	if useService {
		stopped, err = service.Stop(target.binary, target.configDir)
		if err != nil {
			return rt.refuse(err)
		}
	}
	defer func() {
		if code == exitOK {
			return
		}
		if err := rt.recoverInstall(stopped); err != nil {
			rt.refuse(fmt.Errorf("installation recovery failed: %w; inspect systemctl status ze.service", err))
		}
	}()
	// The service account must traverse a new prefix's config parent after
	// ownership of the private config leaf transfers to it. MkdirAll leaves
	// existing parent permissions unchanged.
	if err := os.MkdirAll(filepath.Dir(target.configDir), 0o755); err != nil { //nolint:gosec // G301: config parent directory must remain traversable (0o755) by the ze service user
		return rt.refuse(err)
	}
	if err := os.MkdirAll(target.configDir, 0o700); err != nil {
		return rt.refuse(err)
	}
	if !existing {
		if code := rt.bootstrap(target.configDir); code != exitOK {
			return code
		}
	}
	if useService {
		if code := stopped.Install(); code != exitOK {
			return code
		}
		_, _ = fmt.Fprintln(rt.stdout, "configured service for launcher:", target.binary)
		_, _ = fmt.Fprintln(rt.stdout, "service status: systemctl status ze.service (a previously inactive service remains inactive)")
		_, _ = fmt.Fprintln(rt.stdout, "connect: sudo -u ze env ZE_CONFIG_DIR="+target.configDir+" XDG_RUNTIME_DIR=/run/ze "+target.binary+" cli")
		return exitOK
	}
	_, _ = fmt.Fprintln(rt.stdout, "initialized state:", target.configDir)
	_, _ = fmt.Fprintln(rt.stdout, "no service was installed; start in the foreground:", target.binary+" start")
	return exitOK
}

// requireOwnPrefix refuses complete removal of a prefix other than the one the
// running version is installed under. When the removal succeeds, the launcher
// that started this version deletes the versions of its own prefix, whatever
// --prefix names, so without this check it would delete the wrong installation.
// A binary outside a version directory was not started by a launcher.
func requireOwnPrefix(source, prefix string) error {
	own, release, _ := installlayout.PrefixFromBinary(source)
	if release == "" {
		return nil
	}
	if own == prefix {
		return nil
	}
	// source has its symbolic links resolved, so a prefix typed through one is
	// compared, and named in the fix, by the directory it leads to.
	resolved, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		resolved = prefix // Absent or unreadable: the refusal names it as typed.
	}
	launcher := installlayout.LauncherPath(resolved)
	fix := "sudo " + shellArgument(launcher) + " uninstall all --prefix " + shellArgument(resolved)
	if own == resolved {
		return opererr.New(
			"the prefix "+prefix+" leads through a symbolic link to "+own,
			"removal acts on real paths only, so that no link can lead it to another installation",
			fix,
		)
	}
	placed, err := isPlacedLauncher(launcher)
	if err != nil {
		return err
	}
	if !placed {
		return opererr.New(
			"no Ze launcher is installed at "+launcher+", so there is no installation to remove under "+prefix,
			"this command removes the Ze installed under "+own+" when you leave out --prefix. The command below lists what the other prefix holds",
			"ls "+shellArgument(installlayout.ZeHome(resolved)),
		)
	}
	return opererr.New(
		"the Ze installed under "+own+" cannot remove the installation under "+prefix,
		"each launcher removes only the versions and the launcher of its own prefix; to remove "+own+" instead, add --prefix "+own,
		fix,
	)
}

// requireReportingLauncher refuses complete removal, its dry run and its help
// when no launcher that waits for installlayout.ExitRemovalComplete started this
// version. An older launcher deletes the installation whenever this command
// succeeds, whatever it was asked, and a self-update places a version and keeps
// the launcher, so the two can differ in age. A version started by its own path
// has no launcher to delete its files.
func (rt *nativeRuntime) requireReportingLauncher() error {
	own, release, _ := installlayout.PrefixFromBinary(rt.source)
	if release == "" {
		return nil
	}
	if rt.awaitsReport {
		return nil
	}
	if err := packageRemoval(own); err != nil {
		return err
	}
	launcher := installlayout.LauncherPath(own)
	// Unreadable and not executable count as outdated: replacing the launcher is
	// right for all three.
	content, readErr := os.ReadFile(launcher) //nolint:gosec // the launcher of this program's own prefix
	runnable, statErr := isPlacedLauncher(launcher)
	if readErr == nil && statErr == nil && runnable && bytes.Equal(content, installlayout.LauncherScript) {
		return opererr.New(
			"Ze "+release+" was not started by its launcher",
			"the launcher deletes the versions and itself after this program removed the service, so a removal starts there. Add the options you gave here to the command below",
			"sudo "+shellArgument(launcher)+" uninstall all",
		)
	}
	return opererr.New(
		"Ze "+release+" was not started by a launcher that can remove it safely",
		"a launcher older than this release deletes every version and itself even after a dry run. The command below replaces "+launcher+
			": use the archive of this release or newer, then run "+launcher+" uninstall all again",
		placementFix(own),
	)
}

// packageRemoval refuses to remove a prefix that a package manager owns, and
// names the command that removes the package. / and /usr are always such
// prefixes, with or without a marker.
func packageRemoval(prefix string) error {
	if err := checkPackageManagerRefusal(prefix); err != nil {
		return err
	}
	if !slices.Contains([]string{"/", distributionPrefix}, prefix) {
		return nil
	}
	launcher := installlayout.LauncherPath(prefix)
	return opererr.New(
		"Ze cannot remove the installation under "+prefix+", which belongs to the distribution",
		"the marker "+installlayout.InstallMethodPath(prefix)+" that names its package manager is missing. The command below prints the package to remove",
		"dpkg -S "+launcher+" || rpm -qf "+launcher,
	)
}

// removalPrefix is the prefix complete removal acts on when --prefix is absent:
// the one the running version is installed under, which its launcher deletes.
func removalPrefix(source string) string {
	own, release, _ := installlayout.PrefixFromBinary(source)
	if release == "" {
		return defaultPrefix
	}
	return own
}

func (rt *nativeRuntime) uninstallAll(args []string) int {
	rt.operation = "uninstall"
	appliance, platErr := rt.detectAppliance()
	if platErr != nil {
		return rt.refuse(platErr)
	}
	if appliance {
		return rt.refuse(opererr.New(
			"complete removal is not available on an appliance",
			"an appliance image holds one version and is replaced whole",
			appliancePushFix,
		))
	}
	if err := rt.requireReportingLauncher(); err != nil {
		return rt.refuse(err)
	}
	own := removalPrefix(rt.source)
	fs := flag.NewFlagSet("uninstall all", flag.ContinueOnError)
	fs.SetOutput(rt.stderr)
	prefix := fs.String("prefix", own, "Installation prefix")
	noService := fs.Bool("no-service", false, "Remove a foreground installation without a service")
	yes := fs.Bool("yes", false, "Confirm removal without a prompt")
	purge := fs.Bool("purge", false, "Also remove the selected config directory and private state")
	dryRun := fs.Bool("dry-run", false, "Show the selected paths without changing them")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}
	if fs.NArg() != 0 {
		return rt.refuse(errors.New("unexpected removal argument; run ze uninstall all --help"))
	}
	if filepath.Clean(*prefix) == own {
		if err := packageRemoval(own); err != nil {
			return rt.refuse(err)
		}
	}
	target, err := selectNativeTarget(*prefix)
	if err != nil {
		return rt.refuse(err)
	}
	rt.configDir = target.configDir
	if err := requireOwnPrefix(rt.source, target.prefix); err != nil {
		return rt.refuse(err)
	}
	if *dryRun {
		_, _ = fmt.Fprintln(rt.stdout, "remove versions:", target.zeHome)
		_, _ = fmt.Fprintln(rt.stdout, "remove launcher:", target.binary)
		_, _ = fmt.Fprintln(rt.stdout, "state:", target.configDir, "purge:", *purge)
		return exitOK
	}
	existing, err := target.preflight(rt.source)
	if err != nil {
		return rt.refuse(err)
	}
	if *purge {
		if err := packageStateOwnership(target.configDir); err != nil {
			return rt.refuse(err)
		}
	}
	service, useService, err := rt.selectedService(*noService)
	if err != nil {
		return rt.refuse(err)
	}
	if useService {
		if err := service.Preflight(target.binary, target.configDir); err != nil {
			fix := "sudo " + shellArgument(target.binary) + " uninstall all --no-service"
			if *purge {
				fix += " --purge"
			}
			return rt.refuse(otherServiceRefusal(err,
				"that service stays, because the other installation needs it. The command below removes only the Ze installed under "+target.prefix,
				fix))
		}
		running, runErr := service.Running()
		if runErr != nil {
			return rt.refuse(opererr.Wrap(
				runErr,
				"cannot inspect whether ze.service is running",
				"complete removal refuses to act unless ze.service is confirmed stopped",
				serviceStopFix,
			))
		}
		if running {
			return rt.refuse(opererr.New(
				"cannot remove Ze while ze.service is running",
				"complete removal does not stop the running service; stop it first and retry",
				serviceStopFix,
			))
		}
	} else if err := rt.refuseStrandedUnit(target, *purge); err != nil {
		return rt.refuse(err)
	}
	var guard io.Closer
	if existing {
		acquire := rt.acquireLock
		if acquire == nil {
			acquire = storage.AcquireMaintenance
		}
		guard, err = acquire(target.configDir)
		if err != nil {
			fix := manualDaemonStopFix
			if useService {
				fix = serviceStopFix
			}
			if errors.Is(err, storage.ErrBusy) {
				return rt.refuse(opererr.New(
					"cannot remove Ze while a daemon owns "+target.configDir,
					"stop the running Ze daemon before removing this installation",
					fix,
				))
			}
			return rt.refuse(err)
		}
		defer guard.Close() //nolint:errcheck // The lock lifetime ends after removal; no store write needs flushing.
	}
	if !*yes {
		_, _ = fmt.Fprintln(rt.stderr, "remove Ze installation:", target.zeHome, "and", target.binary, "(state purge:", *purge, ")")
		_, _ = fmt.Fprintln(rt.stderr, "continue? [y/N]")
		scanner := bufio.NewScanner(rt.stdin)
		if !scanner.Scan() {
			return rt.refuse(errors.New("removal was not confirmed; rerun ze uninstall all when ready"))
		}
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if answer != "y" {
			if answer != "yes" {
				return rt.refuse(errors.New("removal was not confirmed; rerun ze uninstall all when ready"))
			}
		}
	}
	if useService {
		if code := service.Uninstall(target.binary, target.configDir); code != exitOK {
			return code
		}
	}
	if *purge {
		if guard != nil {
			_ = guard.Close() //nolint:errcheck // release lock before removing configDir
		}
		if err := os.RemoveAll(target.configDir); err != nil {
			return rt.refuse(err)
		}
		_, _ = fmt.Fprintln(rt.stdout, "removed state:", target.configDir)
		if err := removeVersionVPPRuntimes(target.zeHome); err != nil {
			return rt.refuse(err)
		}
		if useService {
			if code := service.PurgeAccount(); code != exitOK {
				return code
			}
		}
	} else {
		_, _ = fmt.Fprintln(rt.stdout, "preserved state:", target.configDir)
	}
	if _, release, _ := installlayout.PrefixFromBinary(rt.source); release == "" {
		// No launcher started this binary, so none deletes the files.
		_, _ = fmt.Fprintln(rt.stdout, "this Ze runs from", rt.source, "and not from an installed version, so the installed files stay")
		_, _ = fmt.Fprintln(rt.stdout, "to delete them, run: sudo rm -rf", nativeShellWord(target.zeHome), nativeShellWord(target.binary))
		return exitOK
	}
	_, _ = fmt.Fprintln(rt.stdout, "removal prepared; the launcher", target.binary, "deletes the versions in", target.zeHome, "and itself")
	_, _ = fmt.Fprintln(rt.stdout, "if they are still there afterwards, run: sudo rm -rf", nativeShellWord(target.zeHome), nativeShellWord(target.binary))
	return installlayout.ExitRemovalComplete
}

// removeVersionVPPRuntimes deletes any unpacked <release>/vpp directories
// beneath zeHome before service account purge on `ze uninstall all --purge`.
func removeVersionVPPRuntimes(zeHome string) error {
	entries, err := os.ReadDir(zeHome)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := os.RemoveAll(filepath.Join(zeHome, entry.Name(), "vpp")); err != nil {
			return err
		}
	}
	return nil
}

// otherServiceRefusal explains err with why and fix when the service check found
// a service of another installation, and answers any other err unchanged.
func otherServiceRefusal(err error, why, fix string) error {
	other, ok := errors.AsType[*install.OtherInstallationError](err)
	if !ok {
		return err
	}
	return opererr.New("ze.service belongs to another Ze installation: "+other.Error(), why, fix)
}

// refuseStrandedUnit refuses a removal that leaves ze.service alone, because of
// --no-service or because no systemd runs here, while a unit on disk starts this
// installation. That unit would fail at every boot once the program is gone.
func (rt *nativeRuntime) refuseStrandedUnit(target nativeTarget, purge bool) error {
	if rt.service == nil {
		return nil
	}
	unit, err := rt.service.UnitStarting(target.binary)
	if err != nil {
		return opererr.Wrap(err,
			"cannot tell whether a ze.service unit starts "+target.binary,
			"removing the program and keeping its unit leaves a service that fails at every boot. The command below shows the unit",
			"systemctl cat ze.service")
	}
	if unit == "" {
		return nil
	}
	available, err := rt.service.Available()
	if err != nil {
		return err
	}
	removal := "sudo " + shellArgument(target.binary) + " uninstall all"
	if purge {
		removal += " --purge"
	}
	problem := "the service unit " + unit + " still starts " + target.binary
	if available {
		return opererr.New(problem,
			"removing the program and keeping its unit leaves a service that fails at every boot. Without --no-service, the command below removes both",
			removal)
	}
	return opererr.New(problem,
		"no systemd runs here, as in a chroot, so Ze cannot remove the unit, and without the program the service fails at the next boot. The command below disables and deletes the unit. Then run "+removal,
		"sudo systemctl disable ze.service; sudo rm -f "+shellArgument(unit))
}

func (rt *nativeRuntime) selectedService(disabled bool) (install.NativeService, bool, error) {
	if disabled {
		return nil, false, nil
	}
	if rt.service == nil {
		return nil, false, nil
	}
	available, err := rt.service.Available()
	if err != nil {
		return nil, false, err
	}
	if !available {
		return nil, false, nil
	}
	return rt.service, true, nil
}

func (rt *nativeRuntime) refuse(err error) int {
	if operator, ok := errors.AsType[*opererr.Error](err); ok {
		_, _ = fmt.Fprintln(rt.stderr, operator)
		return exitError
	}
	fix := "ze help " + rt.operation
	if rt.configDir != "" {
		fix = "env ZE_CONFIG_DIR=" + nativeShellWord(rt.configDir) + " ze doctor"
	}
	_, _ = fmt.Fprintln(rt.stderr, opererr.Wrap(err, "Ze "+rt.operation+" did not finish", "Correct the reported path or service problem before retrying the operation.", fix))
	return exitError
}

// shellArgument answers value as one shell word, quoted only when it holds a
// character that a shell could interpret.
func shellArgument(value string) string {
	const plain = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-+:@=,"
	if value == "" {
		return nativeShellWord(value)
	}
	if strings.Trim(value, plain) != "" { // Stops at the first character outside plain.
		return nativeShellWord(value)
	}
	return value
}

func nativeShellWord(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// selectNativeTarget admits only absolute paths with no interpreted components.
func selectNativeTarget(prefix string) (nativeTarget, error) {
	if !filepath.IsAbs(prefix) {
		return nativeTarget{}, errors.New("installation prefix must be absolute; use --prefix /usr/local")
	}
	if strings.ContainsAny(prefix, " \t\r\n\x00'\"\\$%;&|<>()`*?[]") {
		return nativeTarget{}, errors.New("installation prefix contains an unsafe character; choose an absolute path without whitespace or shell characters")
	}
	if slices.Contains(strings.Split(prefix, string(filepath.Separator)), "..") {
		return nativeTarget{}, errors.New("installation prefix contains ..; use its absolute path without parent components")
	}
	prefix = filepath.Clean(prefix)
	if prefix == distributionPrefix {
		return nativeTarget{}, errors.New("/usr belongs to the distribution package manager; use --prefix /usr/local for a standalone installation")
	}
	if prefix == "/" {
		return nativeTarget{}, errors.New("the system binary directories belong to the distribution; use --prefix /usr/local")
	}
	binary := installlayout.LauncherPath(prefix)
	return nativeTarget{
		prefix:    prefix,
		binary:    binary,
		zeHome:    installlayout.ZeHome(prefix),
		configDir: paths.ConfigDirFromBinary(binary),
	}, nil
}

func (target nativeTarget) preflight(source string) (bool, error) {
	for _, path := range []string{target.binary, target.zeHome, target.configDir} {
		if err := nativePath(path); err != nil {
			return false, err
		}
	}
	if info, err := os.Lstat(target.binary); err == nil {
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("selected launcher %s is not a regular file; select a real installation path", target.binary)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if info, err := os.Lstat(target.zeHome); err == nil {
		if !info.IsDir() {
			return false, fmt.Errorf("selected Ze home %s is not a directory; select a real installation path", target.zeHome)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if info, err := os.Lstat(target.configDir); err == nil {
		if !info.IsDir() {
			return false, fmt.Errorf("selected configuration path %s is not a directory; select a real installation path", target.configDir)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := packageOwnership(target.binary, source); err != nil {
		return false, err
	}
	for _, name := range []string{storage.BlobName, "database.import-intent"} {
		path := filepath.Join(target.configDir, name)
		if _, err := os.Lstat(path); err == nil {
			return false, fmt.Errorf("existing import artifact %s requires recovery; complete ze init --from before installing", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	path := filepath.Join(target.configDir, storage.TreeName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("store %s is not a real directory; repair its path before installing", path)
	}
	if info.Mode().Perm() != 0o700 {
		return false, fmt.Errorf("store %s is not private; restore its mode to 0700 before installing", path)
	}
	return true, nil
}

// nativePath refuses a symlink anywhere in a selected path before mutation.
func nativePath(path string) error {
	current := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(path, current), current)
	for i, part := range parts {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		} // The remaining suffix is absent too.
		if err != nil {
			return fmt.Errorf("inspect %s: %w; repair access before installing", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("selected path %s is a symbolic link; select a real installation path", current)
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return fmt.Errorf("selected ancestor %s is not a directory; select a real installation path", current)
			}
		}
	}
	return nil
}

// packageStateOwnership checks the package authority for state shared by the system
// binary prefixes. The package marker has its own canonical path: relocating
// /usr/bin does not transfer ownership of /etc/ze to a standalone installation.
func packageStateOwnership(configDir string) error {
	if configDir != paths.ConfigDirFromBinary("/usr/bin/ze") {
		return nil
	}
	return packageMarkerOwnership(installlayout.InstallMethodPath(distributionPrefix))
}

// packageOwnership checks whether any of the named Ze binaries (in either
// <prefix>/bin/ze or <prefix>/lib/ze/<release>/ze) belongs to a package-managed
// prefix (AC-45).
func packageOwnership(binaries ...string) error {
	for _, binary := range binaries {
		if binary == "" {
			continue
		}
		prefix, ok := prefixForPackageMarker(binary)
		if !ok {
			continue
		}
		marker := installlayout.InstallMethodPath(prefix)
		if err := packageMarkerOwnership(marker); err != nil {
			return err
		}
	}
	return nil
}

func prefixForPackageMarker(binary string) (string, bool) {
	if prefix, _, ok := installlayout.PrefixFromBinary(binary); ok {
		return prefix, true
	}
	dir := filepath.Dir(binary)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		if prefix, _, ok := installlayout.PrefixFromBinary(filepath.Join(resolved, filepath.Base(binary))); ok {
			return prefix, true
		}
		if filepath.Base(resolved) == "bin" {
			return filepath.Dir(resolved), true
		}
	}
	return "", false
}

func packageMarkerOwnership(marker string) error {
	_, err := os.Lstat(marker)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect package ownership %s: %w; repair access before installing", marker, err)
	}
	data, readErr := os.ReadFile(marker) //nolint:gosec // checked package ownership marker
	if readErr == nil {
		method := strings.TrimSpace(string(data))
		switch method {
		case installlayout.InstallMethodDeb, installlayout.InstallMethodRPM, installlayout.InstallMethodHomebrew:
			var problem textbuf.Buffer
			problem.Str("package-managed installation marker ").Str(marker).Str(" exists (").Str(method).Byte(')')
			return opererr.New(
				problem.String(),
				"use the system package manager to upgrade or remove Ze",
				packageRemoveCommand(method),
			)
		}
	}
	return fmt.Errorf("package-managed installation marker %s exists; use its package manager to upgrade or remove Ze", marker)
}
