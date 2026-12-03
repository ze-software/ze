// Design: docs/architecture/cli/plugin-modes.md -- native installation lifecycle.

package local

import (
	"bufio"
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
// tarball and launcher (Q-1 (a), AC-52).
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
// directory and itself after this command exits 0 (AC-43, AC-52, L-5).
func RunUninstallAll(args []string) int {
	rt, err := nativeDefaults()
	if err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err, "Native removal is unavailable", "Use a Linux host and the selected Ze executable.", "ze help uninstall"))
		return exitError
	}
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
	prefix := fs.String("prefix", "/usr/local", "Installation prefix")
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
		return exitOK
	}
	existing, err := target.preflight(rt.source)
	if err != nil {
		return rt.refuse(err)
	}
	if err := packageStateOwnership(target.configDir); err != nil {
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
			return rt.refuse(err)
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
	fs := flag.NewFlagSet("uninstall all", flag.ContinueOnError)
	fs.SetOutput(rt.stderr)
	prefix := fs.String("prefix", "/usr/local", "Installation prefix")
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
	target, err := selectNativeTarget(*prefix)
	if err != nil {
		return rt.refuse(err)
	}
	rt.configDir = target.configDir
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
			return rt.refuse(err)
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
	} else {
		_, _ = fmt.Fprintln(rt.stdout, "preserved state:", target.configDir)
	}
	_, _ = fmt.Fprintln(rt.stdout, "service removed; launcher will delete version directories in", target.zeHome)
	return exitOK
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
	if prefix == "/usr" {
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
	return packageMarkerOwnership(installlayout.InstallMethodPath("/usr"))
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
