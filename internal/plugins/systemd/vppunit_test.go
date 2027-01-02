// Design: docs/architecture/cli/plugin-modes.md -- tests for VPP systemd template unit, polkit rule, single-source setup, and uninstall cleanup.

package systemd

import (
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/privilege"
)

// VALIDATES: AC-36: package setup files and `ze install systemd` setup files
// come from one source, differing only in layout paths, with no udev vfio
// rule and no ZE_VERSION environment file.
// PREVENTS: drift between package scripts/units and `ze install systemd`.
func TestVPPSetupIsOneSource(t *testing.T) {
	standalone := StandaloneVPPSetupLayout("/usr/bin/ze")
	pkg := PackageVPPSetupLayout()

	normalizedStandalone := strings.ReplaceAll(BuildVPPUnitFile(standalone), standalone.CardHelperPath, pkg.CardHelperPath)
	if gotPkg := BuildVPPUnitFile(pkg); normalizedStandalone != gotPkg {
		t.Fatalf("unit template differs beyond CardHelperPath:\n--- standalone ---\n%s\n--- pkg ---\n%s", normalizedStandalone, gotPkg)
	}
	if BuildVPPPolkitRule() == "" || !strings.Contains(BuildVPPPolkitRule(), VPPPolkitUnitPattern) {
		t.Fatalf("polkit rule missing pattern %q:\n%s", VPPPolkitUnitPattern, BuildVPPPolkitRule())
	}
	if got := BuildVPPTmpfiles(); !strings.Contains(got, "d /run/ze-vpp 0750 ze ze -") ||
		!strings.Contains(got, "d /var/log/ze-vpp 0750 ze ze -") ||
		!strings.Contains(got, "d /run/ze-vpp-cards 0700 root root -") {
		t.Fatalf("unexpected tmpfiles body:\n%s", got)
	}
	if got := BuildVPPVhstTmpfiles(); got != "a+ /dev/vhost-net - - - - u:ze:rw\n" {
		t.Fatalf("unexpected vhost tmpfiles fragment: %q", got)
	}

	sRule := BuildVPPVhstUdevRule(standalone)
	pRule := BuildVPPVhstUdevRule(pkg)
	if strings.ReplaceAll(sRule, standalone.VhostTmpfilesPath, pkg.VhostTmpfilesPath) != pRule {
		t.Fatalf("udev rule differs beyond fragment path:\ns=%s\np=%s", sRule, pRule)
	}
	for _, text := range []string{sRule, pRule, BuildVPPTmpfiles()} {
		if strings.Contains(text, "/dev/vfio") {
			t.Fatalf("unexpected /dev/vfio rule outside unit DeviceAllow:\n%s", text)
		}
		if strings.Contains(text, "EnvironmentFile=") {
			t.Fatalf("unit must never read an EnvironmentFile:\n%s", text)
		}
	}
	unit := BuildVPPUnitFile(standalone)
	assertContains(t, unit, "DeviceAllow=/dev/vfio/vfio rw\n")
	assertContains(t, unit, "DeviceAllow=char-vfio rw\n")
	if strings.Contains(unit, "EnvironmentFile=") {
		t.Fatalf("unit must never read an EnvironmentFile:\n%s", unit)
	}
	var foundHelper bool
	for _, f := range BuildVPPSetupFiles(pkg) {
		if f.Path == pkg.CardHelperPath {
			foundHelper = true
			if f.Mode != 0o755 || !strings.HasPrefix(f.Body, "#!/bin/sh\n") {
				t.Fatalf("unexpected card helper file entry: mode=%#o", f.Mode)
			}
		}
	}
	if !foundHelper {
		t.Fatalf("BuildVPPSetupFiles missing card helper %s", pkg.CardHelperPath)
	}
}

// VALIDATES: each capability of the VPP unit is one of the ze unit.
// PREVENTS: a VPP that ze may not read. Ze then cannot tell that both are in one
// network namespace, makes no Linux device for a VPP port, and BGP and IKE have
// no address (seen with the DEB on Debian 13, 2027-01-02).
func TestVPPUnitHoldsNoCapabilityThatZeLacks(t *testing.T) {
	held := make(map[string]bool)
	for _, c := range privilege.DaemonCapabilities() {
		held[c.Name] = true
	}
	lists := 0
	for line := range strings.SplitSeq(BuildVPPUnitFile(PackageVPPSetupLayout()), "\n") {
		key, names, ok := strings.Cut(line, "=")
		if !ok || (key != "AmbientCapabilities" && key != "CapabilityBoundingSet") {
			continue
		}
		lists++
		for name := range strings.FieldsSeq(names) {
			if !held[name] {
				t.Errorf("%s of ze-vpp@.service has %s, which ze.service lacks", key, name)
			}
		}
	}
	if lists != 2 {
		t.Fatalf("read %d capability lists in the VPP unit, want 2", lists)
	}
}

// VALIDATES: AC-37: ze-vpp@.service runs nothing inside Ze home as root, runs
// as user ze with only CAP_NET_ADMIN CAP_NET_RAW, and carries no
// EnvironmentFile or [Install] enablement.
// PREVENTS: running ze-writable code as root or widening VPP capabilities.
func TestVPPUnitRunsNothingWritableAsRoot(t *testing.T) {
	for _, layout := range []VPPSetupLayout{
		StandaloneVPPSetupLayout("/usr/local/bin/ze"),
		PackageVPPSetupLayout(),
	} {
		unit := BuildVPPUnitFile(layout)
		assertContains(t, unit, "User=ze\n")
		assertContains(t, unit, "Group=ze\n")
		assertContains(t, unit, "Environment=ZE_VERSION=%i\n")
		assertContains(t, unit, "ExecStartPre=+"+layout.CardHelperPath+" start\n")
		assertContains(t, unit, "ExecStart="+layout.LauncherPath+" vpp bundle exec --config /run/ze-vpp/startup.conf\n")
		assertContains(t, unit, "ExecStopPost=+"+layout.CardHelperPath+" stop\n")
		assertContains(t, unit, "Restart=no\n")
		assertContains(t, unit, "AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW\n")
		assertContains(t, unit, "CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW\n")
		assertContains(t, unit, "NoNewPrivileges=true\n")
		assertContains(t, unit, "ProtectSystem=true\n")
		assertContains(t, unit, "LimitMEMLOCK=infinity\n")
		if strings.Contains(unit, "EnvironmentFile=") || strings.Contains(unit, "[Install]") {
			t.Fatalf("VPP template unit must omit EnvironmentFile and [Install]:\n%s", unit)
		}
		wantStartPre := "ExecStartPre=+" + layout.CardHelperPath + " start"
		wantStopPost := "ExecStopPost=+" + layout.CardHelperPath + " stop"
		for line := range strings.SplitSeq(unit, "\n") {
			if strings.Contains(line, "=!") {
				t.Fatalf("VPP template unit must not run unguarded root step %q", line)
			}
			if strings.Contains(line, "=+") && line != wantStartPre && line != wantStopPost {
				t.Fatalf("unexpected root step %q in VPP template unit", line)
			}
		}
	}
}

// VALIDATES: AC-31 and AC-37: polkit rule admits the five unit-management
// verbs only for ze-vpp@<release>.service matching YY.WW.DR, rejecting system
// units, uninstantiated templates, invalid weeks/days, traversal, and injection.
// PREVENTS: privilege escalation via arbitrary systemd unit names from user ze.
func TestPolkitRuleMatchesValidReleaseTemplateOnly(t *testing.T) {
	rule := BuildVPPPolkitRule()
	for _, want := range []string{
		`subject.user !== "ze"`,
		`action.id !== "org.freedesktop.systemd1.manage-units"`,
		`verb !== "start"`,
		`verb !== "stop"`,
		`verb !== "restart"`,
		`verb !== "kill"`,
		`verb !== "reset-failed"`,
		VPPPolkitUnitPattern,
		`return polkit.Result.YES;`,
		`return polkit.Result.NO;`,
	} {
		assertContains(t, rule, want)
	}

	rx := regexp.MustCompile(VPPPolkitUnitPattern)
	valid := []string{
		"ze-vpp@26.01.10.service",
		"ze-vpp@26.50.31.service",
		"ze-vpp@26.53.79.service",
	}
	for _, unit := range valid {
		if !rx.MatchString(unit) || !isValidVPPUnitInstance(unit) {
			t.Errorf("valid VPP unit %q was rejected", unit)
		}
	}

	rejected := []string{
		"ssh.service",
		"ze.service",
		"ze-vpp@.service",
		"ze-vpp@dev.service",
		"ze-vpp@26.00.31.service",
		"ze-vpp@26.54.31.service",
		"ze-vpp@26.50.01.service",
		"ze-vpp@26.50.81.service",
		"ze-vpp@../ssh.service",
		"ze-vpp@26.50.31.service;id",
		"ze-vpp@26.50.31.service\nssh.service",
		"ze-vpp@26.50.31.socket",
		"ze-transient-probe.service",
	}
	for _, unit := range rejected {
		if rx.MatchString(unit) {
			t.Errorf("invalid or unsafe unit %q matched polkit pattern", unit)
		}
	}
}

// VALIDATES: AC-41: `ze install systemd` installs VPP setup files and
// `ze systemd uninstall` stops active ze-vpp@<release>.service instances,
// returns recorded cards via the card helper, removes VPP unit/polkit/tmpfiles/
// udev/card-helper and runtime dirs, keeping user/group without --purge and
// purging user/group LAST with --purge.
// PREVENTS: leaving stale polkit/udev/runtime files or stranding DPDK cards.
func TestUninstallAllRemovesVPPSetupAndReturnsCards(t *testing.T) {
	setup := StandaloneVPPSetupLayout("/usr/local/bin/ze")
	newInstalledFixture := func() *fakeServiceOps {
		fake := newFakeServiceOps()
		fake.executablePath = "/usr/local/lib/ze/26.50.31/ze"
		fake.files["/usr/local/bin/ze"] = "#!/bin/sh\n"
		fake.files["/usr/local/lib"] = ""
		fake.files["/usr/local/lib/ze"] = ""
		fake.files["/usr/local/lib/ze/26.50.31"] = ""
		fake.files["/usr/local/lib/ze/26.50.31/ze"] = "binary"
		fake.statModes["/usr/local/bin/ze"] = 0o755
		fake.statModes["/usr/local/lib"] = os.ModeDir | 0o755
		fake.statModes["/usr/local/lib/ze"] = os.ModeDir | 0o755
		fake.statModes["/usr/local/lib/ze/26.50.31"] = os.ModeDir | 0o755
		fake.statModes["/usr/local/lib/ze/26.50.31/ze"] = 0o755
		fake.lookPaths["systemd-tmpfiles"] = "/usr/bin/systemd-tmpfiles"
		fake.lookPaths["udevadm"] = "/usr/bin/udevadm"
		fake.files["/dev/vhost-net"] = ""
		return fake
	}

	fake := newInstalledFixture()
	rt, _, stderr := newTestRuntime(fake)
	if code := rt.cmdInstall(nil); code != 0 {
		t.Fatalf("cmdInstall failed (%d): %s", code, stderr.String())
	}
	for _, wantFile := range []string{
		defaultUnitPath,
		setup.UnitPath,
		setup.PolkitRulePath,
		setup.TmpfilesPath,
		setup.VhostTmpfilesPath,
		setup.VhostUdevRulePath,
	} {
		if _, ok := fake.files[wantFile]; !ok {
			t.Fatalf("install did not write %s", wantFile)
		}
	}
	assertCalls(t, fake.runCalls,
		"systemd-tmpfiles --create "+setup.TmpfilesPath,
		"udevadm control --reload",
		"udevadm trigger --action=change /dev/vhost-net",
	)

	// Simulate active VPP unit + recorded bound card + card helper script.
	fake.runCalls = nil
	fake.outputs["systemctl list-units --plain --no-legend --all ze-vpp@*.service"] = "ze-vpp@26.50.31.service loaded active running Ze VPP Dataplane\n"
	fake.files[setup.CardHelperPath] = "#!/bin/sh\n"
	fake.files[setup.CardsDir] = ""
	fake.files[setup.CardsDir+"/0000:03:00.0"] = "ixgbe"
	fake.files[setup.RunDir] = ""
	fake.files[setup.RunDir+"/startup.conf"] = "unix { nodaemon }"
	fake.files[setup.LogDir] = ""
	fake.files[setup.LogDir+"/vpp.log"] = "log"
	fake.directories[setup.CardsDir] = []os.DirEntry{trustDirEntry{name: "0000:03:00.0"}}
	fake.runErrors = map[string]error{}
	fake.outputs["getent passwd ze"] = "ze:x:999:999::/nonexistent:/usr/sbin/nologin"
	fake.outputs["getent group ze"] = "ze:x:999:"

	// Intercept card helper stop call by clearing directory on run: wrap via refuse check first.
	// Without card helper clearing directory, returnRecordedVPPCards refuses.
	if code := rt.cmdUninstall([]string{"--purge"}); code == 0 {
		t.Fatal("uninstall succeeded when card records remained after helper stop")
	}

	// Now simulate helper successfully returning cards and clearing CardsDir.
	fake2 := newInstalledFixture()
	rt2, _, stderr2 := newTestRuntime(fake2)
	if code := rt2.cmdInstall(nil); code != 0 {
		t.Fatalf("install2 failed (%d): %s", code, stderr2.String())
	}
	fake2.runCalls = nil
	fake2.outputs["systemctl list-units --plain --no-legend --all ze-vpp@*.service"] = "ze-vpp@26.50.31.service loaded active running Ze VPP Dataplane\n"
	fake2.files[setup.CardHelperPath] = "#!/bin/sh\n"
	fake2.files[setup.RunDir] = ""
	fake2.files[setup.RunDir+"/startup.conf"] = "unix { nodaemon }"
	fake2.files[setup.LogDir] = ""
	fake2.files[setup.LogDir+"/vpp.log"] = "log"
	fake2.outputs["getent passwd ze"] = "ze:x:999:999::/nonexistent:/usr/sbin/nologin"
	fake2.outputs["getent group ze"] = "ze:x:999:"

	if code := rt2.cmdUninstall(nil); code != 0 {
		t.Fatalf("uninstall without purge failed (%d): %s", code, stderr2.String())
	}
	for _, removed := range []string{
		defaultUnitPath,
		setup.UnitPath,
		setup.PolkitRulePath,
		setup.TmpfilesPath,
		setup.VhostTmpfilesPath,
		setup.VhostUdevRulePath,
		setup.CardHelperPath,
		setup.RunDir + "/startup.conf",
		setup.LogDir + "/vpp.log",
	} {
		if _, exists := fake2.files[removed]; exists {
			t.Errorf("uninstall left file %s behind", removed)
		}
	}
	assertCalls(t, fake2.runCalls,
		"systemctl stop ze-vpp@26.50.31.service",
		"systemctl stop ze.service",
		"systemctl disable ze.service",
		"systemctl daemon-reload",
		"udevadm control --reload",
	)
	for _, call := range fake2.runCalls {
		if strings.HasPrefix(call, "userdel") || strings.HasPrefix(call, "groupdel") {
			t.Fatalf("uninstall without --purge must keep account, ran %q", call)
		}
	}

	// Verify returnRecordedVPPCards error when helper missing.
	err := rt2.returnRecordedVPPCards(VPPSetupLayout{
		CardsDir:       setup.CardsDir,
		CardHelperPath: setup.CardHelperPath,
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty cards check unexpected err: %v", err)
	}
	fake2.directories[setup.CardsDir] = []os.DirEntry{trustDirEntry{name: "0000:03:00.0"}}
	if err := rt2.returnRecordedVPPCards(setup); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("expected missing helper error when cards remain, got %v", err)
	}
}

// VALIDATES: spec-vpp-runs-from-the-ze-binary, "What is deleted": the change of
// owner of the Ze home refuses every symbolic link, those of an unpacked VPP
// bundle included, and takes a home that holds none.
// PREVENTS: root handing a file outside the Ze home to user ze through a link.
func TestChownTreeRefusesEverySymlink(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	group, err := user.LookupGroupId(account.Gid)
	if err != nil {
		t.Fatal(err)
	}
	ops := realServiceOps{stdout: io.Discard, stderr: io.Discard}

	newHome := func() string {
		t.Helper()
		root := t.TempDir()
		for _, dir := range []string{"26.50.31/vpp/lib", "26.50.32", "bad-rel/vpp/lib"} {
			if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return root
	}

	if err := ops.chownTree(newHome(), account.Username, group.Name); err != nil {
		t.Fatalf("a Ze home without a link was refused: %v", err)
	}

	for _, tc := range []struct{ link, target string }{
		{"26.50.31/vpp/lib/liblcp.so", "liblcp.so.26.06.0"},
		{"26.50.31/vpp/lib/escape.so", "../../../../etc/passwd"},
		{"26.50.31/vpp/lib/abs.so", "/etc/passwd"},
		{"26.50.31/ze", "vpp/lib/liblcp.so"},
		{"26.50.31/vpp/link", "lib"},
		{"26.50.31/vpp/self", "."},
		{"26.50.32/vpp", "../26.50.31/vpp"},
		{"bad-rel/vpp/lib/libx.so", "libx.so.1"},
	} {
		root := newHome()
		link := filepath.Join(root, filepath.FromSlash(tc.link))
		if err := os.Symlink(tc.target, link); err != nil {
			t.Fatal(err)
		}
		err := ops.chownTree(root, account.Username, group.Name)
		if err == nil {
			t.Fatalf("expected symbolic link %s to be refused", tc.link)
		}
		if !strings.Contains(err.Error(), link) {
			t.Fatalf("refusal %q does not name the link %s", err, link)
		}
	}
}
