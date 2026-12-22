// Design: docs/architecture/testing/qemu-integration.md -- the plugin tests whose ze starts as root and drops itself
// Related: register_privilege_drop.go -- the registration of these steps
// Related: privilege_drop_process.go -- the credentials of one process, read from /proc

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// privilegeDropDirectory is the daemon's config directory, and the work
	// directory of each plugin it forks.
	privilegeDropDirectory = "cfg"
	privilegeDropConfig    = "cfg/running.conf"
	privilegeDropPIDFile   = "cfg/daemon.pid"
	privilegeDropDatabase  = "cfg/database"
	privilegeDropCrash     = "cfg/crash"
	privilegeDropRootStore = "rootcfg/database"

	modePrivateDirectory = fs.ModeDir | 0o700
)

// rootStoreRefusal is any of the texts Ze refuses a store it may not open with.
var rootStoreRefusal = regexp.MustCompile(`(?i)unsafe store permissions|permission denied|cannot be opened`)

// privilegeDropStep is one `le test fixture plugin/privilege-drop-...` step. It
// takes no argument, and it judges the sshd account, which Ze's own guest and
// every host with an OpenSSH server has.
func privilegeDropStep(step func(context.Context, dropAccount) error) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("unexpected argument %q: this step takes none", args[0])
		}
		passwd, err := os.ReadFile("/etc/passwd")
		if err != nil {
			return fmt.Errorf("read the accounts: %w", err)
		}
		account, err := parseDropAccount(string(passwd), "sshd")
		if err != nil {
			return err
		}
		return step(ctx, account)
	}
}

// chownTo gives each path to the account.
func chownTo(account dropAccount, paths ...string) error {
	for _, path := range paths {
		if err := os.Chown(path, int(account.uid), int(account.gid)); err != nil {
			return err
		}
	}
	return nil
}

// setupDropDaemon lets the account traverse the work directory, which the
// runner made for root alone, and gives it the config directory.
func setupDropDaemon(_ context.Context, account dropAccount) error {
	return errors.Join(
		os.Chmod(".", 0o711), //nolint:gosec // the account must reach its config directory through it
		chownTo(account, privilegeDropDirectory, privilegeDropConfig),
		os.Chmod(privilegeDropDirectory, 0o700), //nolint:gosec // a directory needs its execute bit
		os.Chmod(privilegeDropConfig, 0o600),
	)
}

// setupDropStore prepares both config directories of the disk-store test: cfg,
// which the account owns, and rootcfg, whose empty store root owns.
func setupDropStore(_ context.Context, account dropAccount) error {
	// zefs opens each ancestor of the store to verify it, so the account needs
	// to read the work directory as well as traverse it. It may not write there.
	if err := os.Chmod(".", 0o755); err != nil { //nolint:gosec // the mode of /etc and /var/lib
		return err
	}
	for _, directory := range []string{privilegeDropCrash, "cli-crash", privilegeDropRootStore, "rootcfg/crash"} {
		// A helper that ran before this step may have made its crash directory.
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(directory, 0o700); err != nil { //nolint:gosec // a directory needs its execute bit
			return err
		}
	}
	root := dropAccount{}
	if err := errors.Join(
		chownTo(account, privilegeDropDirectory, privilegeDropConfig, privilegeDropCrash),
		os.Chmod(privilegeDropDirectory, 0o700), //nolint:gosec // a directory needs its execute bit
		os.Chmod(privilegeDropConfig, 0o600),
		chownTo(root, "rootcfg", privilegeDropRootStore, "rootcfg/running.conf", "rootcfg/crash"),
		os.Chmod("rootcfg", 0o755),              //nolint:gosec // the account must reach the store it is refused
		os.Chmod("rootcfg/running.conf", 0o644), //nolint:gosec // the account must read the config, so the store is what refuses it
	); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: setup uid=").Uint32(account.uid).Str(" gid=").Uint32(account.gid).Byte('\n').StdOut()
}

// droppedDaemon answers the pid the daemon wrote and how many of its threads
// hold the account's credentials. One that does not is an error.
func droppedDaemon(account dropAccount) (pid, threads int, err error) {
	content, err := os.ReadFile(privilegeDropPIDFile)
	if err != nil {
		return 0, 0, fmt.Errorf("read the daemon's pid: %w", err)
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(content)))
	if err != nil {
		return 0, 0, fmt.Errorf("parse %s: %w", privilegeDropPIDFile, err)
	}
	if pid <= 1 {
		return 0, 0, fmt.Errorf("%s names pid %d", privilegeDropPIDFile, pid)
	}
	threads, err = checkProcessThreads(procDirectory, pid, account)
	if err != nil {
		return 0, 0, fmt.Errorf("daemon: %w", err)
	}
	return pid, threads, nil
}

func reportDropped(label string, account dropAccount, pid, threads int) error {
	var tb textbuf.Buffer
	return tb.Str("OK: ").Str(label).Str(" pid=").Int(int64(pid)).
		Str(" uid=").Uint32(account.uid).Str(" gid=").Uint32(account.gid).
		Str(" threads=").Int(int64(threads)).Str(" caps=").Str(daemonCapabilityMask).Byte('\n').StdOut()
}

func checkDropDaemon(_ context.Context, account dropAccount) error {
	pid, threads, err := droppedDaemon(account)
	if err != nil {
		return err
	}
	return reportDropped("daemon", account, pid, threads)
}

// checkDropRestarted judges a daemon that opened the store an earlier start
// left, and the external plugin this start forked.
func checkDropRestarted(ctx context.Context, account dropAccount) error {
	pid, threads, err := droppedDaemon(account)
	if err != nil {
		return err
	}
	if err := checkForkedPlugin(ctx, procDirectory, pid, account); err != nil {
		return err
	}
	return reportDropped("restarted", account, pid, threads)
}

// checkDropStore judges the first start: the processes, then every file the
// daemon made.
func checkDropStore(ctx context.Context, account dropAccount) error {
	pid, threads, err := droppedDaemon(account)
	if err != nil {
		return err
	}
	if err := checkForkedPlugin(ctx, procDirectory, pid, account); err != nil {
		return err
	}
	pending := filepath.Join(privilegeDropCrash, ".pending")
	if err := errors.Join(
		checkOwner(privilegeDropPIDFile, account),
		checkOwnerAndMode(privilegeDropDatabase, account, modePrivateDirectory),
		checkOwnerAndMode(privilegeDropDatabase+".lock", account, 0o600),
		checkOwnerAndMode(pending, account, modePrivateDirectory),
		// The whole directory: the plugin runs inside it, so its relative
		// ZE_CRASH_DIR names cfg/cfg/crash, a tree apart from the daemon's.
		checkTreeOwner(privilegeDropDirectory, account.uid),
	); err != nil {
		return err
	}
	logs, err := filepath.Glob(filepath.Join(pending, "run-*.log"))
	if err != nil {
		return err
	}
	if len(logs) == 0 {
		return fmt.Errorf("no pending crash log under %s", pending)
	}
	// Each audit log exists only once something was written to it: the second
	// holds refused logins alone.
	for _, log := range []string{"cfg/running.audit.jsonl", "cfg/running.audit-refused.jsonl"} {
		if err := checkOwner(log, account); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return reportDropped("first-start", account, pid, threads)
}

func checkDropStopped(_ context.Context, account dropAccount) error {
	if _, err := os.Lstat(privilegeDropPIDFile); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(fmt.Errorf("%s still exists after a clean stop", privilegeDropPIDFile), err)
	}
	written, err := os.Stat(filepath.Join(privilegeDropDatabase, "meta", "test", "drop-write"))
	if err != nil {
		return fmt.Errorf("the write made after the drop: %w", err)
	}
	if !written.Mode().IsRegular() {
		return fmt.Errorf("the write made after the drop is %s, not a file", written.Mode())
	}
	if err := checkTreeOwner(privilegeDropDatabase, account.uid); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: pid-removed-and-store-written\n").StdOut()
}

// checkDropRootStore starts ze against the store root owns, and requires that it
// refuses and leaves the owner and the mode as they were.
func checkDropRootStore(ctx context.Context, _ dropAccount) error {
	directory, err := linkFreeWorkdir()
	if err != nil {
		return err
	}
	ze, err := uiZEBinary()
	if err != nil {
		return err
	}
	const configRoot, crashRoot, user = "ze.config.dir", "ze.crash.dir", "ze.user"
	command := exec.CommandContext(ctx, ze, "start", "rootcfg/running.conf") //nolint:gosec // the ze this run built
	command.Env = append(env.Without(os.Environ(), configRoot, crashRoot, user),
		configRoot+"="+filepath.Join(directory, "rootcfg"),
		crashRoot+"="+filepath.Join(directory, "rootcfg", "crash"),
		user+"=sshd")
	var stderr strings.Builder
	command.Stderr = &stderr
	runErr := command.Run()
	if runErr == nil {
		return errors.New("ze started against a store root owns")
	}
	if _, exited := errors.AsType[*exec.ExitError](runErr); !exited {
		return fmt.Errorf("run ze: %w", runErr)
	}
	if command.ProcessState.ExitCode() < 1 {
		return fmt.Errorf("ze did not refuse, it ended with %s: %s", command.ProcessState, stderr.String())
	}
	if !rootStoreRefusal.MatchString(stderr.String()) {
		return fmt.Errorf("ze refused without a permission error: %s", stderr.String())
	}
	info, err := os.Lstat(privilegeDropRootStore)
	if err != nil {
		return err
	}
	if err := judgeOwner(privilegeDropRootStore, info, 0); err != nil {
		return err
	}
	if info.Mode() != modePrivateDirectory {
		return fmt.Errorf("%s mode=%s want %s", privilegeDropRootStore, info.Mode(), modePrivateDirectory)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: root-store-refused\n").StdOut()
}

// nodeOwner answers the uid and gid of a node.
func nodeOwner(path string, info fs.FileInfo) (dropAccount, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return dropAccount{}, fmt.Errorf("%s: this platform reports no owner", path)
	}
	return dropAccount{uid: stat.Uid, gid: stat.Gid}, nil
}

func judgeOwner(path string, info fs.FileInfo, uid uint32) error {
	owner, err := nodeOwner(path, info)
	if err != nil {
		return err
	}
	if owner.uid != uid {
		return fmt.Errorf("%s owned by uid %d, want %d", path, owner.uid, uid)
	}
	return nil
}

// checkOwner requires both the uid and the gid.
func checkOwner(path string, account dropAccount) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	owner, err := nodeOwner(path, info)
	if err != nil {
		return err
	}
	if owner != account {
		return fmt.Errorf("%s owner=%d:%d want %d:%d", path, owner.uid, owner.gid, account.uid, account.gid)
	}
	return nil
}

// checkOwnerAndMode compares the file type and every mode bit with want.
func checkOwnerAndMode(path string, account dropAccount, want fs.FileMode) error {
	if err := checkOwner(path, account); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode() != want {
		return fmt.Errorf("%s mode=%s want %s", path, info.Mode(), want)
	}
	return nil
}

// checkTreeOwner requires uid on every node from root down, root included.
func checkTreeOwner(root string, uid uint32) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return judgeOwner(path, info, uid)
	})
}
