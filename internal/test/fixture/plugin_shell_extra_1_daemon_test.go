package fixture

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// extra1ChildMode names what the child process of these tests does.
const extra1ChildMode = "FIXTURE_DAEMON_CHILD"

const extra1ChildRuns = "the child runs"

// TestExtra1DaemonChild is no test of its own. It is the process the tests below
// start in place of ze.
func TestExtra1DaemonChild(t *testing.T) {
	switch os.Getenv(extra1ChildMode) {
	case "dies":
		os.Exit(3)
	case "hangs":
		if _, err := os.Stderr.WriteString(extra1ChildRuns + "\n"); err != nil {
			os.Exit(4)
		}
		<-time.After(time.Minute)
		os.Exit(5)
	default:
		t.Skip("only the tests of this file start it, in a process of its own")
	}
}

func startExtra1Child(t *testing.T, mode string) *extra1Daemon {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "child.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), binary, "-test.run=^TestExtra1DaemonChild$")
	command.Env = append(os.Environ(), extra1ChildMode+"="+mode)
	command.Stderr = logFile
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	daemon := newExtra1Daemon(command, logFile, logPath)
	t.Cleanup(daemon.stop)
	return daemon
}

// VALIDATES: the wait for a start ends when the daemon is dead, and says how it ended.
// PREVENTS: a dead daemon that reads as a slow one after the whole wait.
func TestAwaitStartEndsAtOnceWhenTheDaemonDied(t *testing.T) {
	daemon := startExtra1Child(t, "dies")
	const attempts = 600
	looks := 0
	err := daemon.awaitStart(t.Context(), attempts, 100*time.Millisecond, "served", func() bool {
		looks++
		return false
	})
	if err == nil {
		t.Fatal("the wait succeeded for a daemon that died")
	}
	if !strings.Contains(err.Error(), "the daemon ended (exit status 3) and had not served") {
		t.Fatalf("the error does not say how the daemon ended: %v", err)
	}
	if looks == attempts {
		t.Fatalf("the wait used all of its %d attempts", attempts)
	}
}

// VALIDATES: a daemon that runs and does not serve, or does not stop, leaves its
// goroutines in its log, and the error says that it still ran.
// PREVENTS: a hang with no evidence, and a hang that reads as a dead daemon.
func TestADaemonThatHangsLeavesItsGoroutines(t *testing.T) {
	for _, tc := range []struct {
		name string
		wait func(daemon *extra1Daemon) error
	}{
		{"start", func(daemon *extra1Daemon) error {
			return daemon.awaitStart(t.Context(), 2, time.Millisecond, "served", func() bool { return false })
		}},
		{"end", func(daemon *extra1Daemon) error { return daemon.awaitEnd(t.Context(), time.Millisecond) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			daemon := startExtra1Child(t, "hangs")
			// The Go runtime of the child has its signal handlers once this line is there.
			err := daemon.awaitStart(t.Context(), 600, 100*time.Millisecond, "written its first line", func() bool {
				return strings.Contains(daemon.contents(), extra1ChildRuns)
			})
			if err != nil {
				t.Fatalf("%v\n%s", err, daemon.contents())
			}
			err = tc.wait(daemon)
			if err == nil {
				t.Fatal("the wait succeeded for a daemon that hangs")
			}
			if !strings.Contains(err.Error(), "the daemon still ran after") {
				t.Fatalf("the error does not say that the daemon still ran: %v", err)
			}
			if log := daemon.contents(); !strings.Contains(log, "TestExtra1DaemonChild") {
				t.Fatalf("the log has no stack of the goroutine that hangs:\n%s", log)
			}
		})
	}
}
