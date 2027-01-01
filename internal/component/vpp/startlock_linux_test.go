//go:build linux

// Design: docs/architecture/vpp-direct-start.md -- what Linux itself proves about a start command.
package vpp

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/crashlog"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// startLockChildVariable makes the test binary the start command of the test: it takes
// the lock at that path and becomes another program.
const startLockChildVariable = "ZE_TEST_START_LOCK"

// VALIDATES: AC-26: the start lock lives across a real execve of a program with threads. It
// then names the process that the start command became, without a start record and with one
// that cannot be read. A second start command starts nothing beside it. The lock ends with
// that process.
// PREVENTS: a second VPP beside one that a killed ze left loading.
func TestStartLockLivesAcrossExec(t *testing.T) {
	if path := os.Getenv(startLockChildVariable); path != "" {
		if _, err := takeStartLock(path); err != nil {
			t.Fatal(err)
		}
		runtime.GC() // A descriptor that Go could close by itself would end the lock.
		t.Fatal(crashlog.Exec("/bin/sleep", []string{"sleep", "60"}, os.Environ()))
	}
	record := filepath.Join(t.TempDir(), vppStartRecordFile)
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestStartLockLivesAcrossExec$") //nolint:gosec // the test binary itself
	child.Env = append(os.Environ(), startLockChildVariable+"="+startLockBeside(record))
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- child.Wait() }()
	pid := child.Process.Pid
	deadline := time.Now().Add(20 * time.Second)
	for {
		name, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
		if err == nil && strings.TrimSpace(string(name)) == "sleep" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the start command did not become the program: %q, %v", name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	requireFound := func(when string) {
		t.Helper()
		process, found, err := runningOwnVPP(record)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if process == nil {
			t.Fatalf("%s the lock names nobody after the execve", when)
		}
		defer process.release() //nolint:errcheck // Read-only.
		if found.PID != pid {
			t.Errorf("%s the lock names the process %d, want %d", when, found.PID, pid)
		}
	}
	requireFound("without a start record")
	if err := os.WriteFile(record, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	requireFound("with an unreadable start record")

	second := startVPPCommand{confPath: writeTestStartupConf(t, "", "acl_plugin.so"), startRecordPath: record, stderr: io.Discard}
	refusal := refusalOf(t, second.run())
	if want := "VPP is not started: another VPP of Ze loads or runs already (process " + strconv.Itoa(pid) + ")"; refusal.Message != want {
		t.Errorf("a second start command says %q\nwant %q", refusal.Message, want)
	}

	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err == nil {
		t.Error("the killed process ended without an error")
	}
	process, _, err := runningOwnVPP(record)
	if err != nil || process != nil {
		t.Errorf("after the end of that process the lock answers %v and %v", process, err)
	}
	lock, err := takeStartLock(startLockBeside(record))
	if err != nil {
		t.Fatalf("the next start command cannot take the lock: %v", err)
	}
	if err := lock.release(); err != nil {
		t.Error(err)
	}
}

// VALIDATES: AC-26: a number in the start record that a thread of another process has now
// names an ended process.
// PREVENTS: a VPP that is never started again, because Ze cannot tell what that number is.
func TestThreadNumberIsNoProcess(t *testing.T) {
	number, leave := make(chan int), make(chan struct{})
	defer close(leave)
	// One thread, for the life of the test. The main thread of the test binary can be the
	// one that runs it, so a second one is asked for then.
	hold := func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		number <- unix.Gettid()
		<-leave
	}
	go hold()
	thread := <-number
	if thread == os.Getpid() {
		go hold()
		thread = <-number
	}
	process, err := openProcess(thread)
	if !errors.Is(err, errProcessEnded) {
		t.Errorf("the number of a thread gives %v and %v, want that the process ended", process, err)
	}
}

// VALIDATES: without systemd, what VPP prints goes to a file that stays when ze is killed,
// and not into the pipe that ze reads. A start that failed names the file, and the next
// start keeps it.
// PREVENTS: a VPP that outlives ze and ends with SIGPIPE at its next message.
func TestVPPPrintsIntoAFile(t *testing.T) {
	m := newLifecycleTestManager(t, testRecoverySettings())
	interval := vppStartPollInterval
	t.Cleanup(func() { vppStartPollInterval = interval })
	vppStartPollInterval = 10 * time.Millisecond
	// It lives long enough for Ze to take it as its child.
	m.vppCommand = []string{"/bin/sh", "-c", "echo to-stdout; echo to-stderr >&2; sleep 0.3; exit 3"}
	path := filepath.Join(m.confDir, vppOutputFile)
	for range 2 {
		_, err := m.startExecVPPInstance(t.Context(), "", vppevents.EventConnected)
		if err == nil {
			t.Fatal("a program that ends at once counts as a VPP")
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("the failed start does not name %s: %v", path, err)
		}
	}
	for _, name := range []string{path, filepath.Join(m.confDir, vppOutputBeforeFile)} {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if string(text) != "to-stdout\nto-stderr\n" {
			t.Errorf("%s holds %q", name, text)
		}
	}
}
