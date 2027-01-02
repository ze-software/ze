// VALIDATES: spec-release-package-lifecycle AC-6, AC-7 — embedded Debian/RPM
// maintainer scripts are strict POSIX /bin/sh (sh -n / dash -n clean), enforce
// pre-unpack identity and unit safety gates, manage crash-safe
// /var/lib/ze-package/transaction.json (0600, schema=1) across retries and
// upgrades, respect /dev/null masks, policy-rc.d, RPM presets, and non-PID1
// containers, preserve /etc/ze on remove/erase, and delete it only on DEB purge
// while keeping locked ze:ze.
// PREVENTS: bashisms breaking Debian dash, clobbering /etc/ze or custom
// drop-ins on upgrade, unmasking admin /dev/null masks, starting disabled or
// policy-blocked units, losing transaction state across retries, or deleting
// operator state on remove/erase.
package buildrelease

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type packageTransactionState struct {
	Schema             int    `json:"schema"`
	Manager            string `json:"manager"`
	Action             string `json:"action"`
	OldVersion         string `json:"old-version"`
	NewVersion         string `json:"new-version"`
	PriorActive        string `json:"prior-active"`
	PriorUnitFileState string `json:"prior-unit-file-state"`
	Stage              string `json:"stage"`
}

func TestPackageMaintainerScriptsInvariants(t *testing.T) {
	scripts := PackageMaintainerScripts()

	for name, body := range map[string]string{
		"preinstall.sh":  scripts.PreInstall,
		"postinstall.sh": scripts.PostInstall,
		"preremove.sh":   scripts.PreRemove,
		"postremove.sh":  scripts.PostRemove,
	} {
		if !strings.HasPrefix(body, "#!/bin/sh\n") {
			t.Errorf("%s must start with #!/bin/sh", name)
		}
		if !strings.Contains(body, "set -eu") {
			t.Errorf("%s must enable set -eu", name)
		}
		for _, bashism := range []string{"[[ ", "local ", "set -o pipefail", "function "} {
			if strings.Contains(body, bashism) {
				t.Errorf("%s contains non-POSIX construct %q", name, bashism)
			}
		}
	}

	// Pre-install identity gate, fresh unit conflict / mask check, and transaction state.
	for _, want := range []string{
		"getent passwd ze",
		"getent group ze",
		"/dev/null",
		"/var/lib/ze-package/transaction.json",
		`"schema":1`,
		"abort-upgrade",
	} {
		if !strings.Contains(scripts.PreInstall, want) {
			t.Errorf("preinstall.sh missing %q", want)
		}
	}

	// Post-install identity creation, automatic bootstrap, preset/policy-rc.d, and single transition.
	for _, want := range []string{
		"systemd-sysusers",
		"groupadd --system ze",
		"useradd --system --gid ze",
		"systemd-tmpfiles",
		"init --automatic",
		"chroot --userspec=",
		"policy-rc.d",
		"systemctl daemon-reload",
		"systemctl preset ze.service",
		"systemctl enable ze.service",
		"systemctl start ze.service",
		"systemctl restart ze.service",
	} {
		if !strings.Contains(scripts.PostInstall, want) {
			t.Errorf("postinstall.sh missing %q", want)
		}
	}

	// Pre-remove handles Debian ("remove") and RPM ("0") removal args while respecting masks.
	for _, want := range []string{
		"remove)",
		"systemctl stop ze.service",
		"systemctl disable ze.service",
		"/dev/null",
	} {
		if !strings.Contains(scripts.PreRemove, want) {
			t.Errorf("preremove.sh missing %q", want)
		}
	}

	// Post-remove reloads systemd, cleans transaction.json on remove/abort, purges only on DEB purge, and keeps ze:ze.
	for _, want := range []string{
		"systemctl daemon-reload",
		"remove|0)",
		"abort-install|abort-upgrade)",
		"purge)",
	} {
		if !strings.Contains(scripts.PostRemove, want) {
			t.Errorf("postremove.sh missing %q", want)
		}
	}
	for _, forbidden := range []string{"userdel", "groupdel", "deluser", "delgroup"} {
		if strings.Contains(scripts.PostRemove, forbidden) {
			t.Errorf("postremove.sh must not delete system user/group (%q)", forbidden)
		}
	}
}

type scriptSandbox struct {
	t          *testing.T
	root       string
	mockBin    string
	hostBinDir string
	mockState  string
	callsLog   string
	scripts    map[string]string
}

func newScriptSandbox(t *testing.T, withPID1 bool) *scriptSandbox {
	t.Helper()
	root := t.TempDir()
	mockBin := filepath.Join(root, "mockbin")
	hostBinDir := filepath.Join(root, "hostbin")
	mockState := filepath.Join(root, "mockstate")
	varLibDir := filepath.Join(root, "var", "lib")
	etcSystemdDir := filepath.Join(root, "etc", "systemd", "system")
	usrBinDir := filepath.Join(root, "usr", "bin")
	usrSbinDir := filepath.Join(root, "usr", "sbin")
	sysusersDir := filepath.Join(root, "usr", "lib", "sysusers.d")
	tmpfilesDir := filepath.Join(root, "usr", "lib", "tmpfiles.d")
	scriptsDir := filepath.Join(root, "scripts")
	systemdRunDir := filepath.Join(root, "run", "systemd", "system")

	for _, dir := range []string{
		mockBin,
		hostBinDir,
		mockState,
		varLibDir,
		etcSystemdDir,
		usrBinDir,
		usrSbinDir,
		sysusersDir,
		tmpfilesDir,
		scriptsDir,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // sandbox test dir
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	populateHostPOSIXBinDir(t, hostBinDir)
	if withPID1 {
		if err := os.MkdirAll(systemdRunDir, 0o755); err != nil { //nolint:gosec // sandbox PID1 marker
			t.Fatalf("mkdir systemd run dir: %v", err)
		}
	}

	writeFile := func(rel, body string, mode os.FileMode) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.WriteFile(full, []byte(body), mode); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	writeFile("usr/lib/sysusers.d/ze.conf", pkgSysusersContent, 0o644)
	writeFile("usr/lib/tmpfiles.d/ze.conf", pkgTmpfilesZeContent, 0o644)
	writeFile("usr/lib/tmpfiles.d/ze-package.conf", pkgTmpfilesPkgContent, 0o644)
	writeFile("mockstate/active", "inactive\n", 0o600)
	writeFile("mockstate/unit-file-state", "not-found\n", 0o600)
	writeFile("mockstate/load-state", "loaded\n", 0o600)
	writeFile("mockstate/preset-enabled", "1\n", 0o600)

	callsLog := filepath.Join(mockState, "calls.log")
	etcZeDir := filepath.Join(root, "etc", "ze")
	stateDir := filepath.Join(varLibDir, "ze-package")
	stateFile := filepath.Join(stateDir, "transaction.json")
	etcUnit := filepath.Join(etcSystemdDir, "ze.service")
	policyRcd := filepath.Join(usrSbinDir, "policy-rc.d")
	sysusersConf := filepath.Join(sysusersDir, "ze.conf")
	tmpfilesZeConf := filepath.Join(tmpfilesDir, "ze.conf")
	tmpfilesPkgConf := filepath.Join(tmpfilesDir, "ze-package.conf")
	zeBin := filepath.Join(usrBinDir, "ze")

	// Mock ze binary implementing `init --automatic`.
	writeFile("usr/bin/ze", `#!/bin/sh
set -eu
printf 'ze %s\n' "$*" >> "`+callsLog+`"
if [ -f "`+mockState+`/fail-ze" ]; then
  echo "injected ze failure" >&2
  exit 1
fi
if [ "${1:-}" = "init" ] && [ "${2:-}" = "--automatic" ]; then
  cfg="${ZE_CONFIG_DIR:-`+etcZeDir+`}"
  if [ -f "$cfg/database/marker" ]; then
    exit 0
  fi
  mkdir -p "$cfg/database/meta"
  printf 'automatic-db\n' > "$cfg/database/marker"
  printf 'lock\n' > "$cfg/database.lock"
  chmod 0700 "$cfg" "$cfg/database" "$cfg/database/meta"
  chmod 0600 "$cfg/database/marker" "$cfg/database.lock"
  exit 0
fi
exit 1
`, 0o755)

	writeFile("mockbin/chown", `#!/bin/sh
set -eu
printf 'chown %s\n' "$*" >> "`+callsLog+`"
exit 0
`, 0o755)

	writeFile("mockbin/getent", `#!/bin/sh
set -eu
db="${1:-}"
key="${2:-}"
f="`+mockState+`/${db}"
if [ ! -f "$f" ]; then
  exit 2
fi
line="$(grep "^${key}:" "$f" || true)"
if [ -z "$line" ]; then
  exit 2
fi
printf '%s\n' "$line"
`, 0o755)

	writeFile("mockbin/groupadd", `#!/bin/sh
set -eu
printf 'groupadd %s\n' "$*" >> "`+callsLog+`"
grp=""
for a in "$@"; do
  grp="$a"
done
printf '%s:x:998:\n' "$grp" >> "`+mockState+`/group"
`, 0o755)

	writeFile("mockbin/useradd", `#!/bin/sh
set -eu
printf 'useradd %s\n' "$*" >> "`+callsLog+`"
usr=""
home="/etc/ze"
shell="/usr/sbin/nologin"
prev=""
for a in "$@"; do
  case "$prev" in
    --home-dir) home="$a" ;;
    --shell) shell="$a" ;;
  esac
  prev="$a"
  usr="$a"
done
printf '%s:x:998:998:Ze Network OS:%s:%s\n' "$usr" "$home" "$shell" >> "`+mockState+`/passwd"
`, 0o755)

	writeFile("mockbin/passwd", `#!/bin/sh
set -eu
printf 'passwd %s\n' "$*" >> "`+callsLog+`"
if [ "${1:-}" = "-l" ]; then
  printf '%s\n' "${2:-}" > "`+mockState+`/locked"
fi
`, 0o755)

	writeFile("mockbin/usermod", `#!/bin/sh
set -eu
printf 'usermod %s\n' "$*" >> "`+callsLog+`"
if [ "${1:-}" = "-L" ]; then
  printf '%s\n' "${2:-}" > "`+mockState+`/locked"
fi
`, 0o755)

	writeFile("mockbin/systemd-sysusers", `#!/bin/sh
set -eu
printf 'systemd-sysusers %s\n' "$*" >> "`+callsLog+`"
if [ ! -f "`+mockState+`/group" ] || ! grep -q '^ze:' "`+mockState+`/group"; then
  printf 'ze:x:998:\n' >> "`+mockState+`/group"
fi
if [ ! -f "`+mockState+`/passwd" ] || ! grep -q '^ze:' "`+mockState+`/passwd"; then
  printf 'ze:x:998:998:Ze Network OS:/etc/ze:/usr/sbin/nologin\n' >> "`+mockState+`/passwd"
fi
`, 0o755)

	writeFile("mockbin/systemd-tmpfiles", `#!/bin/sh
set -eu
printf 'systemd-tmpfiles %s\n' "$*" >> "`+callsLog+`"
mkdir -p "`+etcZeDir+`" "`+stateDir+`"
chmod 0700 "`+etcZeDir+`" "`+stateDir+`"
`, 0o755)

	writeFile("mockbin/udevadm", `#!/bin/sh
set -eu
printf 'udevadm %s\n' "$*" >> "`+callsLog+`"
exit 0
`, 0o755)

	writeFile("mockbin/sleep", `#!/bin/sh
exit 0
`, 0o755)

	writeFile("mockbin/systemctl", `#!/bin/sh
set -eu
printf 'systemctl %s\n' "$*" >> "`+callsLog+`"
if [ -f "`+mockState+`/fail-systemctl" ]; then
  echo "injected systemctl failure" >&2
  exit 1
fi
sub="${1:-}"
shift || true
case "$sub" in
  daemon-reload)
    exit 0
    ;;
  list-units)
    if [ -f "`+mockState+`/vpp-units" ]; then
      cat "`+mockState+`/vpp-units"
    fi
    exit 0
    ;;
  show)
    prop=""
    for a in "$@"; do
      case "$a" in
        --property=*) prop="${a#--property=}" ;;
      esac
    done
    case "$prop" in
      ActiveState) cat "`+mockState+`/active" ;;
      UnitFileState) cat "`+mockState+`/unit-file-state" ;;
      LoadState) cat "`+mockState+`/load-state" ;;
    esac
    ;;
  is-active)
    unit=""
    for a in "$@"; do
      case "$a" in
        -*) ;;
        *) unit="$a" ;;
      esac
    done
    case "$unit" in
      ze-vpp@*.service)
        [ -f "`+mockState+`/vpp-active-unit" ] && [ "$(cat "`+mockState+`/vpp-active-unit")" = "$unit" ]
        ;;
      *)
        cur="$(cat "`+mockState+`/active")"
        [ "$cur" = "active" ]
        ;;
    esac
    ;;
  is-enabled)
    cur="$(cat "`+mockState+`/unit-file-state")"
    [ "$cur" = "enabled" ]
    ;;
  enable)
    printf 'enabled\n' > "`+mockState+`/unit-file-state"
    ;;
  disable)
    printf 'disabled\n' > "`+mockState+`/unit-file-state"
    ;;
  preset)
    if [ "$(cat "`+mockState+`/preset-enabled")" = "1" ]; then
      printf 'enabled\n' > "`+mockState+`/unit-file-state"
    else
      printf 'disabled\n' > "`+mockState+`/unit-file-state"
    fi
    ;;
  start|restart)
    printf 'active\n' > "`+mockState+`/active"
    ;;
  stop)
    unit=""
    for a in "$@"; do
      case "$a" in
        -*) ;;
        *) unit="$a" ;;
      esac
    done
    case "$unit" in
      ze-vpp@*.service)
        rm -f "`+mockState+`/vpp-active-unit" "`+mockState+`/vpp-units"
        ;;
      *)
        printf 'inactive\n' > "`+mockState+`/active"
        ;;
    esac
    ;;
esac
`, 0o755)

	writeFile("mockbin/rpm", `#!/bin/sh
set -eu
if [ -f "`+mockState+`/rpm-old-version" ]; then
  cat "`+mockState+`/rpm-old-version"
  exit 0
fi
printf 'package ze is not installed\n'
exit 1
`, 0o755)

	writeFile("mockbin/setpriv", `#!/bin/sh
set -eu
printf 'setpriv %s\n' "$*" >> "`+callsLog+`"
while [ $# -gt 0 ]; do
  case "$1" in
    --reuid=*|--regid=*|--clear-groups) shift ;;
    --) shift; break ;;
    *) break ;;
  esac
done
exec "$@"
`, 0o755)

	writeFile("mockbin/chroot", `#!/bin/sh
set -eu
printf 'chroot %s\n' "$*" >> "`+callsLog+`"
while [ $# -gt 0 ]; do
  case "$1" in
    --userspec=*) shift ;;
    /) shift; break ;;
    *) break ;;
  esac
done
exec "$@"
`, 0o755)

	zeLibDir := filepath.Join(root, "usr", "lib", "ze")
	vppCardHelper := filepath.Join(root, "usr", "lib", "ze", "vpp-cards")
	priorVPPFile := filepath.Join(stateDir, "prior-vpp-unit")
	vppUnit := filepath.Join(root, "usr", "lib", "systemd", "system", "ze-vpp@.service")
	vppTmpfilesConf := filepath.Join(root, "usr", "lib", "tmpfiles.d", "ze-vpp.conf")
	vppVhostTmpfiles := filepath.Join(root, "usr", "lib", "ze", "vpp-vhost-net.tmpfiles")
	vppRunDir := filepath.Join(root, "run", "ze-vpp")
	vppLogDir := filepath.Join(root, "var", "log", "ze-vpp")
	vppCardsDir := filepath.Join(root, "run", "ze-vpp-cards")

	// Materialize sandbox-scoped copies of all 4 scripts replacing only literal root paths.
	rawScripts := PackageMaintainerScripts()
	replacer := strings.NewReplacer(
		`STATE_DIR="/var/lib/ze-package"`, `STATE_DIR="`+stateDir+`"`,
		`STATE_FILE="/var/lib/ze-package/transaction.json"`, `STATE_FILE="`+stateFile+`"`,
		`PRIOR_VPP_FILE="/var/lib/ze-package/prior-vpp-unit"`, `PRIOR_VPP_FILE="`+priorVPPFile+`"`,
		`CONFIG_DIR="/etc/ze"`, `CONFIG_DIR="`+etcZeDir+`"`,
		`ZE_LIB_DIR="/usr/lib/ze"`, `ZE_LIB_DIR="`+zeLibDir+`"`,
		`VPP_CARD_HELPER="/usr/lib/ze/vpp-cards"`, `VPP_CARD_HELPER="`+vppCardHelper+`"`,
		`VPP_UNIT="/usr/lib/systemd/system/ze-vpp@.service"`, `VPP_UNIT="`+vppUnit+`"`,
		`VPP_TMPFILES_CONF="/usr/lib/tmpfiles.d/ze-vpp.conf"`, `VPP_TMPFILES_CONF="`+vppTmpfilesConf+`"`,
		`VPP_VHOST_TMPFILES="/usr/lib/ze/vpp-vhost-net.tmpfiles"`, `VPP_VHOST_TMPFILES="`+vppVhostTmpfiles+`"`,
		`VPP_RUN_DIR="/run/ze-vpp"`, `VPP_RUN_DIR="`+vppRunDir+`"`,
		`VPP_LOG_DIR="/var/log/ze-vpp"`, `VPP_LOG_DIR="`+vppLogDir+`"`,
		`VPP_CARDS_DIR="/run/ze-vpp-cards"`, `VPP_CARDS_DIR="`+vppCardsDir+`"`,
		`ETC_UNIT="/etc/systemd/system/ze.service"`, `ETC_UNIT="`+etcUnit+`"`,
		`SYSTEMD_RUN_DIR="/run/systemd/system"`, `SYSTEMD_RUN_DIR="`+systemdRunDir+`"`,
		`POLICY_RCD="/usr/sbin/policy-rc.d"`, `POLICY_RCD="`+policyRcd+`"`,
		`SYSUSERS_CONF="/usr/lib/sysusers.d/ze.conf"`, `SYSUSERS_CONF="`+sysusersConf+`"`,
		`TMPFILES_ZE_CONF="/usr/lib/tmpfiles.d/ze.conf"`, `TMPFILES_ZE_CONF="`+tmpfilesZeConf+`"`,
		`TMPFILES_PKG_CONF="/usr/lib/tmpfiles.d/ze-package.conf"`, `TMPFILES_PKG_CONF="`+tmpfilesPkgConf+`"`,
		`ZE_BIN="/usr/bin/ze"`, `ZE_BIN="`+zeBin+`"`,
	)
	scriptPaths := make(map[string]string, 4)
	for name, body := range map[string]string{
		"preinstall":  rawScripts.PreInstall,
		"postinstall": rawScripts.PostInstall,
		"preremove":   rawScripts.PreRemove,
		"postremove":  rawScripts.PostRemove,
	} {
		outPath := filepath.Join(root, "scripts", name+".sh")
		if err := os.WriteFile(outPath, []byte(replacer.Replace(body)), 0o755); err != nil { //nolint:gosec // executable sandbox test script
			t.Fatalf("write sandbox script %s: %v", name, err)
		}
		scriptPaths[name] = outPath
	}

	return &scriptSandbox{
		t:          t,
		root:       root,
		mockBin:    mockBin,
		hostBinDir: hostBinDir,
		mockState:  mockState,
		callsLog:   callsLog,
		scripts:    scriptPaths,
	}
}

func (s *scriptSandbox) run(scriptName string, args ...string) (string, error) {
	s.t.Helper()
	shBin := filepath.Join(s.hostBinDir, "sh")
	cmd := exec.CommandContext(s.t.Context(), shBin, append([]string{s.scripts[scriptName]}, args...)...) //nolint:gosec // sandbox test script execution
	cmd.Env = []string{
		"PATH=" + s.mockBin + ":" + s.hostBinDir,
		"LC_ALL=C",
		"LANG=C",
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (s *scriptSandbox) mustRun(scriptName string, args ...string) string {
	s.t.Helper()
	out, err := s.run(scriptName, args...)
	if err != nil {
		s.t.Fatalf("%s %v failed: %v\n%s", scriptName, args, err, out)
	}
	return out
}

func (s *scriptSandbox) statePath() string {
	return filepath.Join(s.root, "var", "lib", "ze-package", "transaction.json")
}

func (s *scriptSandbox) configDir() string {
	return filepath.Join(s.root, "etc", "ze")
}

func (s *scriptSandbox) etcUnit() string {
	return filepath.Join(s.root, "etc", "systemd", "system", "ze.service")
}

func (s *scriptSandbox) calls() string {
	s.t.Helper()
	raw, err := os.ReadFile(s.callsLog)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (s *scriptSandbox) clearCalls() {
	s.t.Helper()
	_ = os.Remove(s.callsLog) //nolint:errcheck // reset test log
}

func (s *scriptSandbox) readState() packageTransactionState {
	s.t.Helper()
	raw, err := os.ReadFile(s.statePath())
	if err != nil {
		s.t.Fatalf("read transaction.json: %v", err)
	}
	var st packageTransactionState
	if err := json.Unmarshal(raw, &st); err != nil {
		s.t.Fatalf("unmarshal transaction.json: %v\n%s", err, raw)
	}
	return st
}

func populateHostPOSIXBinDir(t *testing.T, hostBinDir string) {
	t.Helper()
	// Expose ONLY standard POSIX utilities in the sandbox PATH so removing a
	// stub (systemd-sysusers, systemd-tmpfiles, systemctl, setpriv, chroot, etc.)
	// never falls through to real host binaries on Linux.
	tools := []string{
		"sh",
		"awk",
		"sed",
		"mkdir",
		"rmdir",
		"chmod",
		"mv",
		"rm",
		"cat",
		"readlink",
		"id",
		"stat",
		"cp",
		"dirname",
		"basename",
		"tr",
		"grep",
		"head",
		"tail",
		"wc",
		"mktemp",
		"printf",
		"sleep",
		"test",
		"[",
		"true",
		"false",
		"env",
		"find",
	}
	for _, tool := range tools {
		resolved, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("resolve POSIX utility %q: %v", tool, err)
		}
		absPath, err := filepath.Abs(resolved)
		if err != nil {
			t.Fatalf("resolve absolute path for %q (%q): %v", tool, resolved, err)
		}
		if err := os.Symlink(absPath, filepath.Join(hostBinDir, tool)); err != nil {
			t.Fatalf("symlink %s -> %s: %v", tool, absPath, err)
		}
	}
}

func TestMaintainerScriptsPOSIXAndTransactions(t *testing.T) {
	// 1. Validate unmodified scripts pass sh -n (and dash -n when dash is installed).
	scripts := PackageMaintainerScripts()
	syntaxDir := t.TempDir()
	dashPath, hasDash := "", false
	if p, err := exec.LookPath("dash"); err == nil {
		dashPath = p
		hasDash = true
	}
	for name, body := range map[string]string{
		"preinstall.sh":  scripts.PreInstall,
		"postinstall.sh": scripts.PostInstall,
		"preremove.sh":   scripts.PreRemove,
		"postremove.sh":  scripts.PostRemove,
	} {
		path := filepath.Join(syntaxDir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if out, err := exec.CommandContext(t.Context(), "sh", "-n", path).CombinedOutput(); err != nil { //nolint:gosec // syntax check embedded script
			t.Fatalf("sh -n %s failed: %v\n%s", name, err, out)
		}
		if hasDash {
			if out, err := exec.CommandContext(t.Context(), dashPath, "-n", path).CombinedOutput(); err != nil { //nolint:gosec // syntax check embedded script with dash
				t.Fatalf("dash -n %s failed: %v\n%s", name, err, out)
			}
		}
	}

	// 2. Fresh DEB install (sysusers/tmpfiles, ze init --automatic, enable+start, cleanup).
	t.Run("fresh deb install", func(t *testing.T) {
		sb := newScriptSandbox(t, true)
		sb.mustRun("preinstall", "install", "", "26.49.71")
		st := sb.readState()
		if st.Schema != 1 || st.Manager != "deb" || st.Action != "install" || st.NewVersion != "26.49.71" || st.Stage != "preinst" {
			t.Fatalf("unexpected preinst state: %+v", st)
		}
		info, err := os.Stat(sb.statePath())
		if err != nil {
			t.Fatalf("stat transaction.json: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("transaction.json mode = %o, want 0600", info.Mode().Perm())
		}
		dirInfo, err := os.Stat(filepath.Dir(sb.statePath()))
		if err != nil {
			t.Fatalf("stat state dir: %v", err)
		}
		if dirInfo.Mode().Perm() != 0o700 {
			t.Errorf("state dir mode = %o, want 0700", dirInfo.Mode().Perm())
		}

		sb.mustRun("postinstall", "configure")
		if _, err := os.Stat(sb.statePath()); !os.IsNotExist(err) {
			t.Errorf("transaction.json survived completed install")
		}
		if _, err := os.Stat(filepath.Join(sb.configDir(), "database", "marker")); err != nil {
			t.Errorf("expected automatic database created: %v", err)
		}
		calls := sb.calls()
		for _, want := range []string{
			"ze init --automatic",
			"systemctl daemon-reload",
			"systemctl enable ze.service",
			"systemctl start ze.service",
		} {
			if !strings.Contains(calls, want) {
				t.Errorf("calls missing %q:\n%s", want, calls)
			}
		}
	})

	// 3. Fresh RPM install (groupadd/useradd fallback without systemd-sysusers, preset+start, setpriv when root).
	t.Run("fresh rpm install fallback and root drop", func(t *testing.T) {
		sb := newScriptSandbox(t, true)
		if err := os.Remove(filepath.Join(sb.mockBin, "systemd-sysusers")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(sb.mockBin, "systemd-tmpfiles")); err != nil {
			t.Fatal(err)
		}
		hostID := filepath.Join(sb.hostBinDir, "id")
		if err := os.WriteFile(filepath.Join(sb.mockBin, "id"), []byte("#!/bin/sh\nif [ \"${1:-}\" = \"-u\" ]; then echo 0; exit 0; fi\n\""+hostID+"\" \"$@\"\n"), 0o755); err != nil { //nolint:gosec // mock id=0
			t.Fatal(err)
		}
		sb.mustRun("preinstall", "1")
		sb.mustRun("postinstall", "1")
		calls := sb.calls()
		for _, want := range []string{
			"groupadd --system ze",
			"useradd --system --gid ze",
			"passwd -l ze",
			"setpriv --reuid=998 --regid=998 --clear-groups",
			"ze init --automatic",
			"systemctl preset ze.service",
			"systemctl start ze.service",
		} {
			if !strings.Contains(calls, want) {
				t.Errorf("calls missing %q:\n%s", want, calls)
			}
		}

		// Minimal container without setpriv/runuser/su falls back to chroot --userspec.
		sbChroot := newScriptSandbox(t, true)
		if err := os.Remove(filepath.Join(sbChroot.mockBin, "setpriv")); err != nil {
			t.Fatal(err)
		}
		hostIDChroot := filepath.Join(sbChroot.hostBinDir, "id")
		if err := os.WriteFile(filepath.Join(sbChroot.mockBin, "id"), []byte("#!/bin/sh\nif [ \"${1:-}\" = \"-u\" ]; then echo 0; exit 0; fi\n\""+hostIDChroot+"\" \"$@\"\n"), 0o755); err != nil { //nolint:gosec // mock id=0
			t.Fatal(err)
		}
		sbChroot.mustRun("preinstall", "1")
		sbChroot.mustRun("postinstall", "1")
		chrootCalls := sbChroot.calls()
		if strings.Contains(chrootCalls, "setpriv ") {
			t.Errorf("unexpected setpriv call after removal:\n%s", chrootCalls)
		}
		if !strings.Contains(chrootCalls, "chroot --userspec=998:998 /") {
			t.Errorf("calls missing chroot --userspec fallback:\n%s", chrootCalls)
		}
		if !strings.Contains(chrootCalls, "ze init --automatic") {
			t.Errorf("calls missing ze init --automatic under chroot fallback:\n%s", chrootCalls)
		}
		if _, err := os.Stat(filepath.Join(sbChroot.configDir(), "database", "marker")); err != nil {
			t.Errorf("expected automatic database created under chroot fallback: %v", err)
		}
	})

	// 4. Preinst rejects incompatible existing ze user/group before unpack.
	t.Run("preinst rejects incompatible ze identity", func(t *testing.T) {
		cases := []struct {
			name   string
			passwd string
			group  string
		}{
			{"uid zero", "ze:x:0:998::/etc/ze:/usr/sbin/nologin\n", "ze:x:998:\n"},
			{"missing group", "ze:x:998:998::/etc/ze:/usr/sbin/nologin\n", ""},
			{"gid mismatch", "ze:x:998:999::/etc/ze:/usr/sbin/nologin\n", "ze:x:998:\n"},
			{"interactive shell", "ze:x:998:998::/etc/ze:/bin/bash\n", "ze:x:998:\n"},
			{"group only gid zero", "", "ze:x:0:\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				sb := newScriptSandbox(t, true)
				if tc.passwd != "" {
					if err := os.WriteFile(filepath.Join(sb.mockState, "passwd"), []byte(tc.passwd), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if tc.group != "" {
					if err := os.WriteFile(filepath.Join(sb.mockState, "group"), []byte(tc.group), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				out, err := sb.run("preinstall", "install")
				if err == nil {
					t.Fatalf("preinstall accepted %s:\n%s", tc.name, out)
				}
				if _, statErr := os.Stat(sb.statePath()); !os.IsNotExist(statErr) {
					t.Errorf("preinstall wrote transaction.json despite identity rejection")
				}
			})
		}
	})

	// 5. Fresh regular/symlink unit conflict rejected; /dev/null mask preserved across full lifecycle.
	t.Run("unit conflict vs dev null mask", func(t *testing.T) {
		sb := newScriptSandbox(t, true)
		if err := os.WriteFile(sb.etcUnit(), []byte("[Unit]\n"), 0o644); err != nil { //nolint:gosec // unmanaged unit fixture
			t.Fatal(err)
		}
		if _, err := sb.run("preinstall", "install"); err == nil {
			t.Fatal("preinstall accepted regular unmanaged /etc/systemd/system/ze.service")
		}

		sbMask := newScriptSandbox(t, true)
		if err := os.Symlink("/dev/null", sbMask.etcUnit()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sbMask.mockState, "load-state"), []byte("masked\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		sbMask.mustRun("preinstall", "install")
		sbMask.mustRun("postinstall", "configure")
		target, err := os.Readlink(sbMask.etcUnit())
		if err != nil || target != "/dev/null" {
			t.Fatalf("mask link lost or changed: target=%q err=%v", target, err)
		}
		calls := sbMask.calls()
		for _, forbidden := range []string{"systemctl unmask", "systemctl enable", "systemctl preset", "systemctl start", "systemctl restart"} {
			if strings.Contains(calls, forbidden) {
				t.Errorf("masked postinstall unexpectedly ran %q:\n%s", forbidden, calls)
			}
		}
		sbMask.clearCalls()
		sbMask.mustRun("preremove", "remove")
		if strings.Contains(sbMask.calls(), "systemctl disable") {
			t.Errorf("masked preremove unexpectedly ran systemctl disable:\n%s", sbMask.calls())
		}
	})

	// 6. policy-rc.d exit 101 and RPM preset denial suppress start.
	t.Run("policy-rc.d and preset denial suppress start", func(t *testing.T) {
		sbDeb := newScriptSandbox(t, true)
		policyPath := filepath.Join(sbDeb.root, "usr", "sbin", "policy-rc.d")
		if err := os.WriteFile(policyPath, []byte("#!/bin/sh\nexit 101\n"), 0o755); err != nil { //nolint:gosec // test policy-rc.d
			t.Fatal(err)
		}
		sbDeb.mustRun("preinstall", "install")
		sbDeb.mustRun("postinstall", "configure")
		calls := sbDeb.calls()
		if !strings.Contains(calls, "systemctl enable ze.service") {
			t.Errorf("expected enable even when policy-rc.d denies start:\n%s", calls)
		}
		if strings.Contains(calls, "systemctl start ze.service") {
			t.Errorf("policy-rc.d 101 failed to suppress systemctl start:\n%s", calls)
		}

		sbRPM := newScriptSandbox(t, true)
		if err := os.WriteFile(filepath.Join(sbRPM.mockState, "preset-enabled"), []byte("0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		sbRPM.mustRun("preinstall", "1")
		sbRPM.mustRun("postinstall", "1")
		callsRPM := sbRPM.calls()
		if !strings.Contains(callsRPM, "systemctl preset ze.service") {
			t.Errorf("expected systemctl preset:\n%s", callsRPM)
		}
		if strings.Contains(callsRPM, "systemctl start ze.service") {
			t.Errorf("RPM preset denial failed to suppress systemctl start:\n%s", callsRPM)
		}
	})

	// 7. Non-PID1 container succeeds without invoking systemctl.
	t.Run("non-PID1 container", func(t *testing.T) {
		sb := newScriptSandbox(t, false)
		sb.mustRun("preinstall", "install")
		sb.mustRun("postinstall", "configure")
		sb.mustRun("preremove", "remove")
		sb.mustRun("postremove", "remove")
		if strings.Contains(sb.calls(), "systemctl") {
			t.Errorf("non-PID1 container invoked systemctl:\n%s", sb.calls())
		}
	})

	// 8. Upgrade preserves /etc/ze, enablement, restarts once when active, skips when inactive, and recovers across crash+retry.
	t.Run("upgrade and crash retry recovery", func(t *testing.T) {
		sb := newScriptSandbox(t, true)
		if err := os.MkdirAll(filepath.Join(sb.configDir(), "database"), 0o700); err != nil {
			t.Fatal(err)
		}
		customMarker := []byte("operator-preserved-config\n")
		if err := os.WriteFile(filepath.Join(sb.configDir(), "database", "custom.conf"), customMarker, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sb.mockState, "active"), []byte("active\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sb.mockState, "unit-file-state"), []byte("disabled\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		// Simulate DEB upgrade crashing inside postinstall after preinst + postrm upgrade.
		sb.mustRun("preremove", "upgrade", "26.49.71")
		sb.mustRun("preinstall", "upgrade", "26.49.41", "26.49.71")
		sb.mustRun("postremove", "upgrade", "26.49.71")
		if _, err := os.Stat(sb.statePath()); err != nil {
			t.Fatalf("postremove upgrade wrongly deleted transaction.json: %v", err)
		}

		// Inject failure during first postinstall attempt.
		if err := os.WriteFile(filepath.Join(sb.mockState, "fail-systemctl"), []byte("1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := sb.run("postinstall", "configure", "26.49.41"); err == nil {
			t.Fatal("expected postinstall failure when systemctl fails")
		}
		st := sb.readState()
		if st.Schema != 1 || st.Action != "upgrade" || st.PriorActive != "active" || st.OldVersion != "26.49.41" {
			t.Fatalf("unexpected state kept after crash: %+v", st)
		}

		// Simulate service becoming inactive mid-crash; retry MUST keep original prior-active="active".
		if err := os.WriteFile(filepath.Join(sb.mockState, "active"), []byte("inactive\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(sb.mockState, "fail-systemctl")); err != nil {
			t.Fatal(err)
		}
		sb.clearCalls()
		sb.mustRun("preinstall", "upgrade", "26.49.41", "26.49.71")
		stRetry := sb.readState()
		if stRetry.PriorActive != "active" || stRetry.Action != "upgrade" {
			t.Fatalf("retry overwrote prior snapshot: %+v", stRetry)
		}
		sb.mustRun("postinstall", "configure", "26.49.41")

		calls := sb.calls()
		if strings.Contains(calls, "ze init --automatic") {
			t.Errorf("upgrade invoked ze init --automatic:\n%s", calls)
		}
		if strings.Contains(calls, "systemctl enable") || strings.Contains(calls, "systemctl disable") {
			t.Errorf("upgrade modified enablement:\n%s", calls)
		}
		if gotCount := strings.Count(calls, "systemctl restart ze.service"); gotCount != 1 {
			t.Errorf("systemctl restart count = %d, want 1:\n%s", gotCount, calls)
		}
		gotMarker, err := os.ReadFile(filepath.Join(sb.configDir(), "database", "custom.conf"))
		if err != nil || !bytes.Equal(gotMarker, customMarker) {
			t.Errorf("upgrade mutated /etc/ze/database/custom.conf: got=%q err=%v", gotMarker, err)
		}

		// Inactive prior state on RPM upgrade must NOT start ze.service.
		sbInactive := newScriptSandbox(t, true)
		if err := os.WriteFile(filepath.Join(sbInactive.mockState, "rpm-old-version"), []byte("26.49.41\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		sbInactive.mustRun("preinstall", "2")
		if st := sbInactive.readState(); st.OldVersion != "26.49.41" || st.PriorActive != "inactive" {
			t.Fatalf("unexpected RPM upgrade state: %+v", st)
		}
		sbInactive.mustRun("postinstall", "2")
		sbInactive.mustRun("preremove", "1")
		sbInactive.mustRun("postremove", "1")
		if strings.Contains(sbInactive.calls(), "systemctl start") || strings.Contains(sbInactive.calls(), "systemctl restart") || strings.Contains(sbInactive.calls(), "systemctl stop") {
			t.Errorf("inactive RPM upgrade touched service run state:\n%s", sbInactive.calls())
		}
	})

	// 9. Boundary and symlink safety checks.
	t.Run("schema boundary and symlink refusal", func(t *testing.T) {
		for _, badSchema := range []string{"0", "2"} {
			sb := newScriptSandbox(t, false)
			stateDir := filepath.Dir(sb.statePath())
			if err := os.MkdirAll(stateDir, 0o700); err != nil {
				t.Fatal(err)
			}
			badJSON := `{"schema":` + badSchema + `,"manager":"deb","action":"install","old-version":"","new-version":"","prior-active":"inactive","prior-unit-file-state":"not-found","stage":"preinst"}` + "\n"
			if err := os.WriteFile(sb.statePath(), []byte(badJSON), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := sb.run("postinstall", "configure"); err == nil {
				t.Errorf("postinstall accepted invalid schema %s", badSchema)
			}
		}

		sbSym := newScriptSandbox(t, false)
		targetDir := t.TempDir()
		if err := os.Symlink(targetDir, filepath.Join(sbSym.root, "var", "lib", "ze-package")); err != nil {
			t.Fatal(err)
		}
		if _, err := sbSym.run("preinstall", "install"); err == nil {
			t.Error("preinstall accepted symlinked /var/lib/ze-package")
		}
	})

	// 10. Remove/erase preserves /etc/ze; abort cleans state; DEB purge removes /etc/ze and state dir while preserving ze:ze.
	t.Run("remove erase abort and deb purge", func(t *testing.T) {
		sb := newScriptSandbox(t, true)
		sb.mustRun("preinstall", "install")
		sb.mustRun("postinstall", "configure")
		sb.clearCalls()

		// Simulate DEB remove -> /etc/ze survives.
		sb.mustRun("preremove", "remove")
		sb.mustRun("postremove", "remove")
		if _, err := os.Stat(filepath.Join(sb.configDir(), "database", "marker")); err != nil {
			t.Errorf("deb remove deleted /etc/ze/database: %v", err)
		}
		calls := sb.calls()
		if !strings.Contains(calls, "systemctl stop ze.service") || !strings.Contains(calls, "systemctl disable ze.service") {
			t.Errorf("deb remove did not stop+disable ze.service:\n%s", calls)
		}

		// Simulate DEB abort-upgrade cleans leftover transaction.json.
		sb.mustRun("preinstall", "upgrade", "26.49.41", "26.49.71")
		sb.mustRun("postremove", "abort-upgrade", "26.49.41")
		if _, err := os.Stat(sb.statePath()); !os.IsNotExist(err) {
			t.Errorf("abort-upgrade did not clean transaction.json")
		}

		// Simulate DEB purge removes /etc/ze and /var/lib/ze-package while keeping ze:ze user/group.
		sb.mustRun("postremove", "purge")
		if _, err := os.Stat(sb.configDir()); !os.IsNotExist(err) {
			t.Errorf("deb purge did not delete /etc/ze")
		}
		if _, err := os.Stat(filepath.Dir(sb.statePath())); !os.IsNotExist(err) {
			t.Errorf("deb purge did not delete /var/lib/ze-package")
		}
		if _, err := os.Stat(filepath.Join(sb.mockState, "passwd")); err != nil {
			t.Errorf("deb purge removed ze passwd state: %v", err)
		}
	})
}

func seedVPPPackageSandbox(t *testing.T, sb *scriptSandbox, oldRel, newRel string) (oldManifest, newDir string) {
	t.Helper()
	systemdDir := filepath.Join(sb.root, "usr", "lib", "systemd", "system")
	if err := os.MkdirAll(systemdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(systemdDir, "ze-vpp@.service"), []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldRuntime := filepath.Join(sb.root, "usr", "lib", "ze", oldRel, "vpp")
	if err := os.MkdirAll(oldRuntime, 0o750); err != nil {
		t.Fatal(err)
	}
	oldManifest = filepath.Join(oldRuntime, "manifest.json")
	if err := os.WriteFile(oldManifest, []byte(`{"version":"26.06"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	newDir = filepath.Join(sb.root, "usr", "lib", "ze", newRel)
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "ze"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sb.mockState, "active"), []byte("active\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sb.mockState, "vpp-units"), []byte("ze-vpp@"+oldRel+".service loaded active running Ze VPP\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sb.mockState, "vpp-active-unit"), []byte("ze-vpp@"+oldRel+".service\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return oldManifest, newDir
}

// VALIDATES: spec-vpp-runs-from-the-ze-binary AC-12: a DEB and an RPM upgrade
// while VPP runs restart ze.service once, and create, own, wait for, stop and
// delete nothing of VPP. The files an older Ze unpacked stay for the VPP that
// was started from them.
// PREVENTS: an upgrade that stops VPP before the new Ze adopts or replaces it,
// or that fails because VPP did not start.
func TestPackageUpgradeTouchesNoVPPFolder(t *testing.T) {
	const oldRel, newRel = "26.48.61", "26.49.41"
	for _, tc := range []struct {
		name  string
		steps [][]string
	}{
		{"deb", [][]string{
			{"preremove", "upgrade", newRel},
			{"preinstall", "upgrade", oldRel, newRel},
			{"postremove", "upgrade", newRel},
			{"postinstall", "configure", oldRel},
		}},
		{"rpm", [][]string{
			{"preinstall", "2"},
			{"postinstall", "2"},
			{"preremove", "1"},
			{"postremove", "1"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sb := newScriptSandbox(t, true)
			oldManifest, newDir := seedVPPPackageSandbox(t, sb, oldRel, newRel)
			if err := os.WriteFile(filepath.Join(sb.mockState, "rpm-old-version"), []byte(oldRel+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, step := range tc.steps {
				sb.mustRun(step[0], step[1:]...)
			}

			calls := sb.calls()
			if got := strings.Count(calls, "systemctl restart ze.service"); got != 1 {
				t.Errorf("systemctl restart ze.service ran %d times, want 1:\n%s", got, calls)
			}
			if strings.Contains(calls, "ze-vpp@") {
				t.Errorf("the upgrade asked systemd about a VPP unit:\n%s", calls)
			}
			if _, err := os.Lstat(filepath.Join(newDir, "vpp")); !os.IsNotExist(err) {
				t.Errorf("the upgrade made %s/vpp (lstat error %v)", newRel, err)
			}
			if _, err := os.Stat(oldManifest); err != nil {
				t.Errorf("the upgrade deleted the files of the running VPP: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(sb.root, "var", "lib", "ze-package", "prior-vpp-unit")); !os.IsNotExist(err) {
				t.Errorf("the upgrade recorded the VPP unit (lstat error %v)", err)
			}
		})
	}
}

// VALIDATES: spec-vpp-runs-from-the-ze-binary AC-12: a DEB upgrade that dpkg
// aborts creates, owns and deletes no <release>/vpp, and asks systemd nothing
// about a VPP unit. The files a running VPP was started from stay.
// PREVENTS: an aborted upgrade that takes the files away from the running VPP.
func TestAbortedUpgradeTouchesNoVPPFolder(t *testing.T) {
	const oldRel, newRel = "26.48.61", "26.49.41"
	sb := newScriptSandbox(t, true)
	oldManifest, newDir := seedVPPPackageSandbox(t, sb, oldRel, newRel)

	sb.mustRun("preinstall", "upgrade", oldRel, newRel)
	sb.mustRun("postinstall", "abort-upgrade", oldRel)
	sb.mustRun("postremove", "abort-upgrade", oldRel)

	if _, err := os.Stat(oldManifest); err != nil {
		t.Errorf("the aborted upgrade deleted the files of the running VPP: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(newDir, "vpp")); !os.IsNotExist(err) {
		t.Errorf("the aborted upgrade made %s/vpp (lstat error %v)", newRel, err)
	}
	calls := sb.calls()
	if strings.Contains(calls, "ze-vpp@") {
		t.Errorf("the aborted upgrade asked systemd about a VPP unit:\n%s", calls)
	}
	for line := range strings.SplitSeq(calls, "\n") {
		if strings.HasPrefix(line, "chown ") && strings.Contains(line, "/vpp") {
			t.Errorf("the aborted upgrade changed the owner of a VPP path: %s", line)
		}
	}
}

// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart, "The command": a removal takes the
// IPsec rules of a ze that was killed out of the kernel, after it stopped ze.service, and goes
// on when that fails. An upgrade leaves them for the next ze.
// PREVENTS: a host without ze that drops traffic by the rules of ze.
func TestPackageRemovalTakesTheIPsecRulesOut(t *testing.T) {
	const command = "ze ipsec hold remove"
	if script := PackageMaintainerScripts().PreRemove; !strings.Contains(script, "\"$ZE_BIN\" ipsec hold remove || true\n") {
		t.Error("the removal hides the list of the rules that went")
	}
	sb := newScriptSandbox(t, true)
	sb.mustRun("preremove", "remove")
	calls := sb.calls()
	stop, remove := strings.Index(calls, "systemctl stop ze.service"), strings.Index(calls, command)
	if stop < 0 || remove < stop {
		t.Errorf("the removal did not run %q after the stop of ze.service:\n%s", command, calls)
	}

	sb.clearCalls()
	sb.mustRun("preremove", "upgrade", "26.49.71")
	if strings.Contains(sb.calls(), command) {
		t.Errorf("an upgrade took the IPsec rules out:\n%s", sb.calls())
	}

	sb.clearCalls()
	if err := os.WriteFile(filepath.Join(sb.mockState, "fail-ze"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sb.mustRun("preremove", "0")
	if !strings.Contains(sb.calls(), "systemctl disable ze.service") {
		t.Errorf("a refusal of ze stopped the removal:\n%s", sb.calls())
	}
}

// VALIDATES: spec-vpp-embedded-runtime AC-35: a removal stops the active VPP
// unit, returns the cards, deletes VPP's run and log folders and keeps /etc/ze.
// PREVENTS: VPP or its cards left behind by a removal.
func TestPackageRemovalStopsVPPAndKeepsConfig(t *testing.T) {
	const oldRel, newRel = "26.48.61", "26.49.41"
	sb := newScriptSandbox(t, true)
	_, newDir := seedVPPPackageSandbox(t, sb, oldRel, newRel)
	for _, dir := range []string{"etc/ze", "run/ze-vpp", "var/log/ze-vpp", "run/ze-vpp-cards"} {
		if err := os.MkdirAll(filepath.Join(sb.root, filepath.FromSlash(dir)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	cardMock := filepath.Join(sb.root, "usr", "lib", "ze", "vpp-cards")
	cardScript := "#!/bin/sh\necho \"vpp-cards $*\" >> \"" + sb.callsLog + "\"\n"
	if err := os.WriteFile(cardMock, []byte(cardScript), 0o755); err != nil { //nolint:gosec // sandbox mock script
		t.Fatal(err)
	}

	sb.mustRun("preremove", "remove")
	if !strings.Contains(sb.calls(), "systemctl stop ze-vpp@"+oldRel+".service") {
		t.Errorf("preremove did not stop the active VPP unit:\n%s", sb.calls())
	}
	if !strings.Contains(sb.calls(), "vpp-cards stop") {
		t.Errorf("preremove did not invoke the VPP card helper:\n%s", sb.calls())
	}
	if err := os.Remove(filepath.Join(newDir, "ze")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cardMock); err != nil {
		t.Fatal(err)
	}
	sb.mustRun("postremove", "remove")
	for _, gone := range []string{"run/ze-vpp", "var/log/ze-vpp", "run/ze-vpp-cards"} {
		if _, err := os.Stat(filepath.Join(sb.root, filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Errorf("postremove left %s behind", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(sb.root, "etc", "ze")); err != nil {
		t.Errorf("postremove removed /etc/ze: %v", err)
	}
}
