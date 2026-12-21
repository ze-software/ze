// Design: docs/architecture/testing/qemu-integration.md -- the plugin tests whose ze starts as root and drops itself
// Related: privilege_drop_fixture.go -- the steps that read these processes

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	procDirectory = "/proc"
	// daemonCapabilityMask is CAP_NET_BIND_SERVICE (10), CAP_NET_ADMIN (12),
	// CAP_NET_RAW (13) and CAP_BPF (39) as /proc/<pid>/status prints a set. It is
	// written out, not derived from privilege.DaemonCapabilities, so a set that
	// changes there is judged here and does not move the expectation with it.
	daemonCapabilityMask = "0000008000003400"
	// processAncestorsMax bounds the walk from a plugin's child to the daemon:
	// the child, the plugin, a shell around it, the daemon.
	processAncestorsMax  = 8
	forkedPluginPollWait = 100 * time.Millisecond
)

// forkedPluginChild is the command line the test's config gives
// `ze exabgp plugin` to run. It reads its standard input to the end and writes
// nothing to its standard output, so it lives as long as the plugin.
var forkedPluginChild = []string{"dd", "of=/dev/null"}

// dropAccount is the uid and the gid a process or a file belongs to.
type dropAccount struct {
	uid uint32
	gid uint32
}

// parseDropAccount reads one account out of /etc/passwd text. An account that
// is root would make every check after it true of a daemon that never dropped.
func parseDropAccount(passwd, name string) (dropAccount, error) {
	for line := range strings.Lines(passwd) {
		fields := strings.Split(strings.TrimSpace(line), ":")
		if fields[0] != name {
			continue
		}
		if len(fields) < 4 {
			return dropAccount{}, fmt.Errorf("the %s account line holds %d fields", name, len(fields))
		}
		uid, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			return dropAccount{}, fmt.Errorf("the uid of %s: %w", name, err)
		}
		gid, err := strconv.ParseUint(fields[3], 10, 32)
		if err != nil {
			return dropAccount{}, fmt.Errorf("the gid of %s: %w", name, err)
		}
		if uid == 0 {
			return dropAccount{}, fmt.Errorf("the %s account is root: its uid is 0", name)
		}
		if gid == 0 {
			return dropAccount{}, fmt.Errorf("the %s account is root: its gid is 0", name)
		}
		return dropAccount{uid: uint32(uid), gid: uint32(gid)}, nil
	}
	return dropAccount{}, fmt.Errorf("no %s account in /etc/passwd", name)
}

// judgeProcessStatus requires, in one /proc status text, the account as the
// real, effective, saved and file-system id, and exactly the daemon's
// capabilities in each of the four sets. It names every field that differs.
func judgeProcessStatus(status string, account dropAccount) error {
	fields := make(map[string][]string)
	for line := range strings.Lines(status) {
		name, value, found := strings.Cut(line, ":")
		if found {
			fields[name] = strings.Fields(value)
		}
	}
	var uidText, gidText textbuf.Buffer
	uid := uidText.Uint32(account.uid).String()
	gid := gidText.Uint32(account.gid).String()
	mask := []string{daemonCapabilityMask}
	var wrong []error
	for _, check := range []struct {
		name string
		want []string
	}{
		{"Uid", []string{uid, uid, uid, uid}},
		{"Gid", []string{gid, gid, gid, gid}},
		{"CapInh", mask},
		{"CapPrm", mask},
		{"CapEff", mask},
		{"CapAmb", mask},
	} {
		got, present := fields[check.name]
		if !present {
			wrong = append(wrong, fmt.Errorf("no %s field", check.name))
			continue
		}
		if !slices.Equal(got, check.want) {
			wrong = append(wrong, fmt.Errorf("%s=%s want %s", check.name, strings.Join(got, " "), strings.Join(check.want, " ")))
		}
	}
	return errors.Join(wrong...)
}

func checkStatusFile(path string, account dropAccount) error {
	status, err := os.ReadFile(path) //nolint:gosec // a status file under /proc
	if err != nil {
		return err
	}
	if err := judgeProcessStatus(string(status), account); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// checkProcessThreads judges a process and each of its threads, and answers how
// many threads it judged. A thread that ended before it was read is skipped.
func checkProcessThreads(proc string, pid int, account dropAccount) (int, error) {
	directory := filepath.Join(proc, strconv.Itoa(pid))
	if err := checkStatusFile(filepath.Join(directory, "status"), account); err != nil {
		return 0, err
	}
	tasks, err := os.ReadDir(filepath.Join(directory, "task"))
	if err != nil {
		return 0, err
	}
	threads := 0
	for _, task := range tasks {
		err := checkStatusFile(filepath.Join(directory, "task", task.Name(), "status"), account)
		if processEnded(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		threads++
	}
	if threads == 0 {
		return 0, fmt.Errorf("no thread to judge under %s", directory)
	}
	return threads, nil
}

// forkedPlugin is the external plugin the daemon started and the program that
// plugin started in turn.
type forkedPlugin struct {
	plugin int
	child  int
}

// checkForkedPlugin waits until the plugin's child runs, then judges both
// processes while they live. The plugin and its child are forked from a daemon
// that had to drop first, so either one still root shows a late drop.
func checkForkedPlugin(ctx context.Context, proc string, daemon int, account dropAccount) error {
	var forked forkedPlugin
	var found bool
	var findErr error
	Poll(ctx, WaitAttempts(20, forkedPluginPollWait, 100), forkedPluginPollWait, func() bool {
		forked, found, findErr = findForkedPlugin(proc, daemon)
		return found || findErr != nil
	})
	if findErr != nil {
		return findErr
	}
	if !found {
		return fmt.Errorf("no %q runs under an exabgp plugin of daemon %d", strings.Join(forkedPluginChild, " "), daemon)
	}
	for _, process := range []struct {
		label string
		pid   int
	}{{"external plugin", forked.plugin}, {"external plugin's child", forked.child}} {
		if _, err := checkProcessThreads(proc, process.pid, account); err != nil {
			return fmt.Errorf("%s: %w", process.label, err)
		}
	}
	return nil
}

// findForkedPlugin looks for the child by its command line, under a parent that
// is `ze exabgp plugin` and that descends from the daemon. A process that ends
// while it is read is passed over.
func findForkedPlugin(proc string, daemon int) (forkedPlugin, bool, error) {
	entries, err := os.ReadDir(proc)
	if err != nil {
		return forkedPlugin{}, false, err
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue // /proc holds more than processes
		}
		parent, matches, err := forkedPluginOf(proc, pid, daemon)
		if processEnded(err) {
			continue
		}
		if err != nil {
			return forkedPlugin{}, false, err
		}
		if matches {
			return forkedPlugin{plugin: parent, child: pid}, true, nil
		}
	}
	return forkedPlugin{}, false, nil
}

// forkedPluginOf reports whether pid is the child of the daemon's external
// plugin, and answers that plugin.
func forkedPluginOf(proc string, pid, daemon int) (int, bool, error) {
	argv, err := processArgv(proc, pid)
	if err != nil {
		return 0, false, err
	}
	argv[0] = filepath.Base(argv[0])
	// BusyBox's dd splits each operand at its "=" in place, so /proc then lists
	// "of" and "/dev/null" where GNU's dd leaves "of=/dev/null".
	if strings.Join(argv, "=") != strings.Join(forkedPluginChild, "=") {
		return 0, false, nil
	}
	parent, err := processParent(proc, pid)
	if err != nil {
		return 0, false, err
	}
	parentArgv, err := processArgv(proc, parent)
	if err != nil {
		return 0, false, err
	}
	if !slices.Contains(parentArgv, "exabgp") {
		return 0, false, nil
	}
	descends, err := descendsFrom(proc, parent, daemon)
	return parent, descends, err
}

func descendsFrom(proc string, pid, ancestor int) (bool, error) {
	for range processAncestorsMax {
		parent, err := processParent(proc, pid)
		if err != nil {
			return false, err
		}
		if parent == ancestor {
			return true, nil
		}
		// Process 1 has parent 0, and so has a process whose parent is outside
		// this PID namespace.
		if parent == 0 {
			return false, nil
		}
		pid = parent
	}
	return false, nil
}

// processEnded reports whether err says the process was gone when it was read.
func processEnded(err error) bool {
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	return errors.Is(err, syscall.ESRCH)
}

// processArgv answers a process's command line, one word at least. The line of
// a kernel thread is empty, and its one word is.
func processArgv(proc string, pid int) ([]string, error) {
	content, err := os.ReadFile(filepath.Join(proc, strconv.Itoa(pid), "cmdline")) //nolint:gosec // a file under /proc
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(content), "\x00"), "\x00"), nil
}

func processParent(proc string, pid int) (int, error) {
	path := filepath.Join(proc, strconv.Itoa(pid), "status")
	content, err := os.ReadFile(path) //nolint:gosec // a file under /proc
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(content)) {
		value, found := strings.CutPrefix(line, "PPid:")
		if found {
			return strconv.Atoi(strings.TrimSpace(value))
		}
	}
	return 0, fmt.Errorf("%s holds no PPid", path)
}
