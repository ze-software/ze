// Design: docs/architecture/cli/plugin-modes.md — ze systemd: systemd service management

package systemd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	exitOK    = 0
	exitError = 1

	cmdInstallSystemd = "sudo ze install systemd"

	unitStateActive       = "active"
	unitStateActivating   = "activating"
	unitStateReloading    = "reloading"
	unitStateDeactivating = "deactivating"
	unitStateInactive     = "inactive"
	unitStateFailed       = "failed"
	unitStateNotFound     = "not-found"
)

type serviceOps interface {
	isLinux() bool
	isRoot() bool
	executable() (string, error)
	evalSymlinks(string) (string, error)
	readlink(string) (string, error)
	lookPath(string) (string, error)
	stat(string) (fs.FileInfo, error)
	lstat(string) (fs.FileInfo, error)
	readFile(string) ([]byte, error)
	readDir(string) ([]os.DirEntry, error)
	mkdirAll(string, fs.FileMode) error
	owner(fs.FileInfo) (uint32, error)
	lookupUserUID(string) (uint32, bool, error)
	writeFile(string, []byte, fs.FileMode) error
	remove(string) error
	removeAll(string) error
	run(string, ...string) error
	output(string, ...string) ([]byte, error)
	transferOwnership(string, string, string) error
	chownTree(string, string, string) error
	activeConfigs(string) ([][]byte, error)
}

type serviceRuntime struct {
	stdout     io.Writer
	stderr     io.Writer
	ops        serviceOps
	unitPath   string
	binaryPath string
	vppSetup   *VPPSetupLayout
}

func (rt *serviceRuntime) vppSetupLayout(launcherPath string) VPPSetupLayout {
	if rt.vppSetup != nil {
		layout := *rt.vppSetup
		if layout.LauncherPath == "" {
			layout.LauncherPath = launcherPath
		}
		return layout
	}
	return StandaloneVPPSetupLayout(launcherPath)
}

type realServiceOps struct {
	stdout io.Writer
	stderr io.Writer
}

func defaultRuntime() *serviceRuntime {
	return &serviceRuntime{
		stdout:   os.Stdout,
		stderr:   os.Stderr,
		ops:      realServiceOps{stdout: os.Stdout, stderr: os.Stderr},
		unitPath: defaultUnitPath,
	}
}

func RunInstall(args []string) int   { return defaultRuntime().cmdInstall(args) }
func RunUninstall(args []string) int { return defaultRuntime().cmdUninstall(args) }

func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...) //nolint:errcheck // output
}

func writeln(w io.Writer, args ...any) {
	_, _ = fmt.Fprintln(w, args...) //nolint:errcheck // output
}

func (rt *serviceRuntime) requireSystemd() bool {
	if !rt.ops.isLinux() {
		writeln(rt.stderr, "error: ze systemd requires Linux with systemd")
		return false
	}
	if _, err := rt.ops.lookPath("systemctl"); err != nil {
		writeln(rt.stderr, "error: ze systemd requires systemd: systemctl not found")
		return false
	}
	return true
}

func (rt *serviceRuntime) requireRoot() bool {
	if rt.ops.isRoot() {
		return true
	}
	writeln(rt.stderr, "error: must be run as root")
	return false
}

func (rt *serviceRuntime) resolveBinaryPath() (string, error) {
	if rt.binaryPath != "" {
		if !filepath.IsAbs(rt.binaryPath) {
			return "", errors.New("installation binary path must be absolute")
		}
		if containsUnitPathUnsafeChar(rt.binaryPath) {
			return "", errors.New("installation binary path contains unsafe characters")
		}
		return launcherForBinary(rt.binaryPath), nil
	}
	exe, err := rt.ops.executable()
	if err != nil {
		return "", fmt.Errorf("cannot find own binary: %w", err)
	}
	resolved, err := rt.ops.evalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolving binary path: %w", err)
	}
	if !filepath.IsAbs(resolved) {
		return "", errors.New("resolved binary path is not absolute")
	}
	if containsUnitPathUnsafeChar(resolved) {
		return "", errors.New("resolved binary path contains invalid characters (whitespace, control, or a character systemd or /bin/sh interprets)")
	}
	return launcherForBinary(resolved), nil
}

// launcherForBinary maps a versioned binary (<prefix>/lib/ze/<release>/ze) to
// its prefix launcher (<prefix>/bin/ze) so ExecStart always executes the
// launcher rather than pinning one release directory (AC-44).
func launcherForBinary(binaryPath string) string {
	prefix, release, ok := installlayout.PrefixFromBinary(binaryPath)
	if ok && release != "" {
		return installlayout.LauncherPath(prefix)
	}
	return binaryPath
}

// unitPathShellChars are the characters that systemd (% specifiers, $
// variables, quotes, backslash escapes) or the ExecStart shell (buildUnitFile)
// would interpret inside the unit line, so a path holding one would start
// something other than the path.
const unitPathShellChars = "'\"\\$%;&|<>()`*?[]"

func containsUnitPathUnsafeChar(path string) bool {
	if strings.ContainsAny(path, unitPathShellChars) {
		return true
	}
	for _, r := range path {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func (r realServiceOps) isLinux() bool { return runtime.GOOS == "linux" }

func (r realServiceOps) isRoot() bool { return os.Getuid() == 0 }

func (r realServiceOps) executable() (string, error) { return os.Executable() }

func (r realServiceOps) evalSymlinks(path string) (string, error) { return filepath.EvalSymlinks(path) }

func (r realServiceOps) readlink(path string) (string, error) { return os.Readlink(path) }

func (r realServiceOps) lookPath(name string) (string, error) { return exec.LookPath(name) }

func (r realServiceOps) stat(path string) (fs.FileInfo, error) { return os.Stat(path) }

func (r realServiceOps) lstat(path string) (fs.FileInfo, error) { return os.Lstat(path) }

func (r realServiceOps) readFile(path string) ([]byte, error) {
	return os.ReadFile(path) // #nosec G304 - readNativePolicy validates root ownership, modes and regular paths.
}

func (r realServiceOps) readDir(path string) ([]os.DirEntry, error) { return os.ReadDir(path) }

func (r realServiceOps) mkdirAll(path string, perm fs.FileMode) error {
	return os.MkdirAll(path, perm)
}

func (r realServiceOps) writeFile(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".ze-unit-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName) //nolint:errcheck // best-effort cleanup of staged unit
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close() //nolint:errcheck // already failing on write
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() //nolint:errcheck // already failing on sync
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close() //nolint:errcheck // already failing on chmod
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	committed = true
	return nil
}

func (r realServiceOps) remove(path string) error { return os.Remove(path) }

func (r realServiceOps) removeAll(path string) error { return os.RemoveAll(path) }

func (r realServiceOps) run(name string, args ...string) error {
	cmd := exec.CommandContext(context.Background(), name, args...) // #nosec G204 - command names and args are fixed by service handlers
	cmd.Stdout = r.stdout
	cmd.Stderr = r.stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, textbuf.Join(args, " "), err)
	}
	return nil
}

func (r realServiceOps) output(name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(context.Background(), name, args...) // #nosec G204 - command names and args are fixed by service handlers
	return cmd.Output()
}

func (r realServiceOps) lookupUserUID(username string) (uint32, bool, error) {
	account, err := user.Lookup(username)
	if err != nil {
		if _, ok := errors.AsType[user.UnknownUserError](err); ok {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("lookup user %s: %w", username, err)
	}
	uid, err := strconv.ParseUint(account.Uid, 10, 32)
	if err != nil {
		return 0, false, fmt.Errorf("parse uid %q for %s: %w", account.Uid, username, err)
	}
	return uint32(uid), true, nil
}

func (r realServiceOps) transferOwnership(path, username, groupname string) error {
	uid, gid, err := lookupUserAndGroup(username, groupname)
	if err != nil {
		return err
	}
	return storage.TransferOwnership(path, uid, gid)
}

// chownTree transfers ownership of root and its non-symlink descendants (plus
// safe intra-bundle relative symlinks inside <release>/vpp/runtime) to
// username:groupname without creating store lock files. Used for the Ze home
// (<prefix>/lib/ze) so the ze user can stage and install new version
// directories (Q-3 (a), AC-53). Symlinks outside vpp/runtime or escaping it
// are refused.
func (r realServiceOps) chownTree(root, username, groupname string) error {
	uid, gid, err := lookupUserAndGroup(username, groupname)
	if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			if safeErr := checkSafeBundleSymlink(root, path); safeErr != nil {
				return fmt.Errorf("refusing to chown symbolic link %s: %w", path, safeErr)
			}
		}
		return os.Lchown(path, uid, gid) //nolint:gosec // G122: unsafe symlinks are rejected above and os.Lchown never follows symlinks
	})
}

func checkSafeBundleSymlink(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 4 {
		return errors.New("outside version runtime directory")
	}
	if !version.IsValidRelease(parts[0]) {
		return errors.New("invalid release directory")
	}
	if parts[1] != "vpp" {
		return errors.New("outside vpp directory")
	}
	if parts[2] != "runtime" {
		return errors.New("outside vpp/runtime directory")
	}
	target, err := os.Readlink(path)
	if err != nil {
		return err
	}
	if target == "" {
		return errors.New("empty symlink target")
	}
	if filepath.IsAbs(target) {
		return errors.New("absolute symlink target")
	}
	runtimeRoot := filepath.Join(root, parts[0], "vpp", "runtime")
	dest := filepath.Clean(filepath.Join(filepath.Dir(path), target))
	destRel, err := filepath.Rel(runtimeRoot, dest)
	if err != nil {
		return err
	}
	if destRel == ".." {
		return errors.New("symlink target escapes vpp/runtime")
	}
	if strings.HasPrefix(destRel, "../") {
		return errors.New("symlink target escapes vpp/runtime")
	}
	return nil
}

func lookupUserAndGroup(username, groupname string) (uid, gid int, err error) {
	account, err := user.Lookup(username)
	if err != nil {
		return 0, 0, fmt.Errorf("lookup service user %s: %w", username, err)
	}
	group, err := user.LookupGroup(groupname)
	if err != nil {
		return 0, 0, fmt.Errorf("lookup service group %s: %w", groupname, err)
	}
	uid, err = strconv.Atoi(account.Uid)
	if err != nil {
		return 0, 0, fmt.Errorf("service uid %q: %w", account.Uid, err)
	}
	gid, err = strconv.Atoi(group.Gid)
	if err != nil {
		return 0, 0, fmt.Errorf("service gid %q: %w", group.Gid, err)
	}
	return uid, gid, nil
}

func newFlagSet(name string, stderr io.Writer, usage func()) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = usage
	return fs
}
