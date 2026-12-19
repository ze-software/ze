// Design: docs/functional-tests.md -- process orchestration, a signal sent to one plugin's process
// Related: register_signal_plugin.go -- the registration of this step
// Related: daemon_await_exit_fixture.go -- daemonProcessState, which reads whether a process ended

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	signalPluginUsage   = "usage: daemon/signal-plugin <name> KILL|STOP|CONT"
	signalPluginCommand = "show system subsystem list | json"
	// signalPluginExternal is the process-mode of a plugin the daemon forked.
	signalPluginExternal = "external"
	signalPluginDelay    = 50 * time.Millisecond
)

// subsystemListAnswer is the part of `show system subsystem list | json` that
// says which process serves an endpoint. The daemon writes a pid only for a
// plugin that runs as its own process.
type subsystemListAnswer struct {
	Subsystems []struct {
		Name        string `json:"name"`
		ProcessMode string `json:"process-mode"`
		PID         int    `json:"pid"`
	} `json:"subsystems"`
}

// pluginSignal answers the signal a word names.
func pluginSignal(word string) (syscall.Signal, error) {
	switch word {
	case "KILL":
		return syscall.SIGKILL, nil
	case "STOP":
		return syscall.SIGSTOP, nil
	case "CONT":
		return syscall.SIGCONT, nil
	default: // an author can write any word
		return 0, fmt.Errorf("signal %q; %s", word, signalPluginUsage)
	}
}

// pluginProcessID answers the pid the daemon reports for the plugin name. It
// refuses a plugin that runs inside the daemon, which has no process of its own
// to signal, and a pid of 1 or below, which names init or a process group.
func pluginProcessID(answer, name string) (int, error) {
	var list subsystemListAnswer
	if err := json.Unmarshal([]byte(answer), &list); err != nil {
		return 0, fmt.Errorf("decode the answer of `%s`: %w", signalPluginCommand, err)
	}
	for _, row := range list.Subsystems {
		if row.Name != name {
			continue
		}
		if row.ProcessMode != signalPluginExternal {
			return 0, fmt.Errorf("plugin %s does not run as its own process: process-mode is %q", name, row.ProcessMode)
		}
		if row.PID <= 1 {
			return 0, fmt.Errorf("plugin %s has no process to signal: pid is %d", name, row.PID)
		}
		return row.PID, nil
	}
	return 0, fmt.Errorf("the daemon lists no plugin %s: %s", name, awaitAnswerTail(answer))
}

// signalPlugin implements `le test fixture daemon/signal-plugin <name>
// KILL|STOP|CONT`. It reads the plugin's pid from the daemon once and signals
// that process. After KILL it returns once the process ended. How the daemon
// records that end is a state of its own, and a test waits for it with
// daemon/await-answer.
func signalPlugin(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(signalPluginUsage)
	}
	name, word := args[0], args[1]
	signal, err := pluginSignal(word)
	if err != nil {
		return err
	}
	readCtx, cancel := context.WithTimeout(ctx, WaitBudget(50, 30*time.Second))
	defer cancel()
	code, stdout, stderr, err := runCaptured(readCtx, os.Environ(), "", "ze", "cli", "-c", signalPluginCommand)
	if err != nil {
		return fmt.Errorf("run `ze cli -c %s`: %w", signalPluginCommand, err)
	}
	if code != 0 {
		return fmt.Errorf("`ze cli -c %s` exited %d; stdout: %q; stderr: %q",
			signalPluginCommand, code, awaitAnswerTail(stdout), awaitAnswerTail(stderr))
	}
	pid, err := pluginProcessID(stdout, name)
	if err != nil {
		return err
	}
	if err := syscall.Kill(pid, signal); err != nil {
		return fmt.Errorf("send %s to plugin %s, pid %d: %w", word, name, pid, err)
	}
	if signal == syscall.SIGKILL {
		if err := awaitProcessEnd(ctx, pid); err != nil {
			return fmt.Errorf("plugin %s: %w", name, err)
		}
	}
	var tb textbuf.Buffer
	return tb.Str("signalled ").Str(name).Byte(' ').Str(word).Str(" pid=").Int(int64(pid)).Byte('\n').StdOut() //nolint:misspell // the word the .ci files assert on
}

// awaitProcessEnd returns once pid names no process, or a zombie, which runs no
// more code and waits for its parent to read its status.
func awaitProcessEnd(ctx context.Context, pid int) error {
	var state string
	var stateErr error
	ended := Poll(ctx, WaitAttempts(50, signalPluginDelay, 600), signalPluginDelay, func() bool {
		state, stateErr = daemonProcessState(ctx, pid)
		if stateErr != nil {
			return false
		}
		if state == "" {
			return true
		}
		return strings.HasPrefix(state, "Z")
	})
	if ended {
		return nil
	}
	if stateErr != nil {
		return fmt.Errorf("read the state of pid %d: %w", pid, stateErr)
	}
	return fmt.Errorf("pid %d never ended: state %q", pid, state)
}
