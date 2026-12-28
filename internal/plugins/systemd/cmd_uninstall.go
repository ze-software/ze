// Design: docs/architecture/cli/plugin-modes.md — ze systemd uninstall: remove unit + account

package systemd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
)

func (rt *serviceRuntime) installVPPSetup(binaryPath string) error {
	layout := rt.vppSetupLayout(binaryPath)
	files := []struct {
		path string
		body string
	}{
		{path: layout.UnitPath, body: BuildVPPUnitFile(layout)},
		{path: layout.PolkitRulePath, body: BuildVPPPolkitRule()},
		{path: layout.TmpfilesPath, body: BuildVPPTmpfiles()},
		{path: layout.VhostTmpfilesPath, body: BuildVPPVhstTmpfiles()},
		{path: layout.VhostUdevRulePath, body: BuildVPPVhstUdevRule(layout)},
	}
	for _, f := range files {
		if err := rt.ops.mkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			return fmt.Errorf("create directory for %s: %w", f.path, err)
		}
		if err := rt.ops.writeFile(f.path, []byte(f.body), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", f.path, err)
		}
	}
	if _, err := rt.ops.lookPath("systemd-tmpfiles"); err == nil {
		if err := rt.ops.run("systemd-tmpfiles", "--create", layout.TmpfilesPath); err != nil {
			return err
		}
	}
	if _, err := rt.ops.lookPath("udevadm"); err == nil {
		if err := rt.ops.run("udevadm", "control", "--reload"); err != nil {
			return err
		}
		if _, statErr := rt.ops.stat("/dev/vhost-net"); statErr == nil {
			if err := rt.ops.run("udevadm", "trigger", "--action=change", "/dev/vhost-net"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (rt *serviceRuntime) cmdUninstall(args []string) int {
	var purge bool

	fs := newFlagSet("systemd uninstall", rt.stderr, func() { uninstallUsageTo(rt.stderr) })
	fs.BoolVar(&purge, "purge", false, "Also remove the ze user and group")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}
	if fs.NArg() != 0 {
		writeln(rt.stderr, "error: ze systemd uninstall takes no positional arguments")
		fs.Usage()
		return exitError
	}

	if !rt.requireSystemd() || !rt.requireRoot() {
		return exitError
	}
	unitMissing := false
	if _, err := rt.ops.stat(rt.unitPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			writef(rt.stderr, "error: checking %s: %v\n", rt.unitPath, err)
			return exitError
		}
		unitMissing = true
	}

	if unitMissing {
		if err := rt.uninstallVPPSetup(); err != nil {
			writef(rt.stderr, "error: %v\n", err)
			return exitError
		}
		writeln(rt.stderr, "service is not installed")
		if purge {
			return rt.purgeServiceAccount()
		}
		return exitOK
	}

	if err := rt.ops.run("systemctl", "stop", serviceName); err != nil {
		writeln(rt.stderr, opererr.Wrap(err, "Ze service removal stopped before deleting files", "The service could not be stopped. Its unit is retained.", "sudo systemctl stop ze.service"))
		return exitError
	}
	if err := rt.ops.run("systemctl", "disable", serviceName); err != nil {
		writef(rt.stderr, "error: %v\n", err)
		return exitError
	}
	if err := rt.uninstallVPPSetup(); err != nil {
		writef(rt.stderr, "error: %v\n", err)
		return exitError
	}
	if err := rt.ops.remove(rt.unitPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			writef(rt.stderr, "error: removing %s: %v\n", rt.unitPath, err)
			return exitError
		}
	}
	if err := rt.ops.run("systemctl", "daemon-reload"); err != nil {
		writef(rt.stderr, "error: %v\n", err)
		return exitError
	}

	writeln(rt.stderr, "service uninstalled")
	if purge {
		return rt.purgeServiceAccount()
	}
	return exitOK
}

func (rt *serviceRuntime) uninstallVPPSetup() error {
	if err := rt.stopActiveVPPUnits(); err != nil {
		return err
	}
	layout := rt.vppSetupLayout("")
	if err := rt.returnRecordedVPPCards(layout); err != nil {
		return err
	}
	removedVPPFile := false
	for _, path := range []string{
		layout.PolkitRulePath,
		layout.UnitPath,
		layout.TmpfilesPath,
		layout.VhostUdevRulePath,
		layout.VhostTmpfilesPath,
		layout.CardHelperPath,
	} {
		if path == "" {
			continue
		}
		err := rt.ops.remove(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("remove %s: %w", path, err)
		}
		removedVPPFile = true
	}
	if removedVPPFile {
		if _, err := rt.ops.lookPath("udevadm"); err == nil {
			if err := rt.ops.run("udevadm", "control", "--reload"); err != nil {
				return err
			}
		}
	}
	for _, dir := range []string{layout.RunDir, layout.CardsDir, layout.LogDir} {
		if dir == "" {
			continue
		}
		if err := rt.ops.removeAll(dir); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("remove %s: %w", dir, err)
			}
		}
	}
	return nil
}

func (rt *serviceRuntime) stopActiveVPPUnits() error {
	out, err := rt.ops.output("systemctl", "list-units", "--plain", "--no-legend", "--all", vppUnitPrefix+"*"+vppUnitSuffix)
	if err != nil {
		return fmt.Errorf("list active VPP units: %w", err)
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		unit := fields[0]
		if !isValidVPPUnitInstance(unit) {
			continue
		}
		if err := rt.ops.run("systemctl", "stop", unit); err != nil {
			return fmt.Errorf("stop VPP unit %s: %w", unit, err)
		}
	}
	return nil
}

func (rt *serviceRuntime) returnRecordedVPPCards(layout VPPSetupLayout) error {
	entries, err := rt.ops.readDir(layout.CardsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect recorded VPP cards in %s: %w", layout.CardsDir, err)
	}
	if len(entries) == 0 {
		return nil
	}
	if _, statErr := rt.ops.stat(layout.CardHelperPath); statErr != nil {
		return fmt.Errorf("VPP cards remain recorded in %s, but card helper %s is unavailable: %w", layout.CardsDir, layout.CardHelperPath, statErr)
	}
	if err := rt.ops.run(layout.CardHelperPath, "stop"); err != nil {
		return fmt.Errorf("return VPP cards with %s: %w", layout.CardHelperPath, err)
	}
	remaining, err := rt.ops.readDir(layout.CardsDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("verify returned VPP cards in %s: %w", layout.CardsDir, err)
		}
	}
	if len(remaining) > 0 {
		return fmt.Errorf("VPP card records still remain in %s after %s stop", layout.CardsDir, layout.CardHelperPath)
	}
	return nil
}

func (rt *serviceRuntime) purgeServiceAccount() int {
	code := exitOK
	userExisted := false
	if _, err := rt.ops.output("getent", "passwd", serviceUser); err == nil {
		userExisted = true
		if err := rt.deleteUser(); err != nil {
			writef(rt.stderr, "error: %v\n", err)
			writeln(rt.stderr, "error: skipping group removal (user still exists)")
			return exitError
		}
		writef(rt.stderr, "user %s removed\n", serviceUser)
	}
	if _, err := rt.ops.output("getent", "group", serviceGroup); err == nil {
		if err := rt.deleteGroup(); err != nil {
			writef(rt.stderr, "error: %v\n", err)
			code = exitError
		} else {
			writef(rt.stderr, "group %s removed\n", serviceGroup)
		}
	} else if userExisted {
		writef(rt.stderr, "group %s already removed\n", serviceGroup)
	}
	return code
}

func uninstallUsageTo(w io.Writer) {
	p := helpfmt.Page{
		Command:   "ze systemd uninstall",
		ShortHelp: "Stop, disable, and remove ze.service",
		Usage:     []string{"ze systemd uninstall [--purge]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: "--purge", Desc: "Also remove the ze user and group"},
			}},
		},
		Examples: []string{
			"sudo ze systemd uninstall",
			"sudo ze systemd uninstall --purge",
		},
	}
	p.WriteTo(w, false)
}
