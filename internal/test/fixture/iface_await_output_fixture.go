// Design: docs/functional-tests.md -- fixtures that read what the kernel holds
// Related: register_iface_await_output.go -- the registrations
// Related: plugin_fixture_session_editor.go -- sessionEditorHoldRead, the hold that holdOutput runs

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	awaitOutputUsage = "usage: iface/await-output <seconds> <text> <command> [<argument>...]"
	holdOutputUsage  = "usage: iface/hold-output <seconds> <text> <command> [<argument>...]"
	tcpSilentUsage   = "usage: iface/tcp-silent <address> <port>"

	awaitOutputDelay      = 100 * time.Millisecond
	awaitOutputSecondsMax = 120
	// tcpSilentWait is how long a connection may take before it counts as
	// unanswered. A working link of a test answers in well under this.
	tcpSilentWait = 2 * time.Second
)

// awaitOutput runs a command of the host until its output holds a text, and
// fails when that takes longer than the given seconds. The bound is part of what
// a .ci asserts: it says that the state came early enough.
func awaitOutput(ctx context.Context, args []string) error {
	bound, text, argv, err := outputCheckArgs(args, awaitOutputUsage)
	if err != nil {
		return err
	}
	waitCtx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	start := time.Now()
	last := "the command did not finish once"
	shown := Poll(waitCtx, int(bound/awaitOutputDelay), awaitOutputDelay, func() bool {
		code, stdout, stderr, runErr := runCaptured(waitCtx, os.Environ(), "", argv...)
		if waitCtx.Err() != nil {
			return false // The bound ended this run, so keep the one before it.
		}
		if runErr != nil {
			last = runErr.Error()
			return false
		}
		last = "exit " + strconv.Itoa(code) + "\n" + stdout + stderr
		if code != 0 {
			return false
		}
		return strings.Contains(stdout, text)
	})
	if !shown {
		return fmt.Errorf("`%s` did not show %q within %s; last run: %s", strings.Join(argv, " "), text, bound, last)
	}
	_, err = os.Stdout.WriteString("OK: " + text + " after " + time.Since(start).Round(time.Millisecond).String() + "\n")
	return err
}

// holdOutput runs a command of the host again and again for the given seconds,
// and fails at the first run whose output does not hold a text, or that fails.
// It proves that a state did not leave, where awaitOutput waits for one to come.
func holdOutput(ctx context.Context, args []string) error {
	duration, text, argv, err := outputCheckArgs(args, holdOutputUsage)
	if err != nil {
		return err
	}
	command := strings.Join(argv, " ")
	err = sessionEditorHoldRead(ctx, command, text, true, duration, sessionEditorHoldInterval, func() (string, error) {
		code, stdout, stderr, runErr := runCaptured(ctx, os.Environ(), "", argv...)
		if runErr != nil {
			return "", runErr
		}
		if code != 0 {
			return "", fmt.Errorf("exit %d: %s%s", code, stdout, stderr)
		}
		return stdout, nil
	})
	if err != nil {
		return err
	}
	_, err = os.Stdout.WriteString("OK: " + text + " in every run for " + duration.String() + "\n")
	return err
}

// outputCheckArgs reads `<seconds> <text> <command> [<argument>...]`.
func outputCheckArgs(args []string, usage string) (time.Duration, string, []string, error) {
	if len(args) < 3 {
		return 0, "", nil, errors.New(usage)
	}
	seconds, err := strconv.Atoi(args[0])
	if err != nil {
		return 0, "", nil, fmt.Errorf("read the seconds: %w; %s", err, usage)
	}
	if seconds < 1 {
		return 0, "", nil, fmt.Errorf("the seconds are %d, and the least is 1; %s", seconds, usage)
	}
	if seconds > awaitOutputSecondsMax {
		return 0, "", nil, fmt.Errorf("the seconds are %d, and the most is %d; %s", seconds, awaitOutputSecondsMax, usage)
	}
	if args[1] == "" {
		return 0, "", nil, errors.New("an empty text is in every output; " + usage)
	}
	return time.Duration(seconds) * time.Second, args[1], args[2:], nil
}

// tcpSilent opens one TCP connection and succeeds when nothing answers it. A
// host that accepts or refuses the connection can be reached, so both fail.
func tcpSilent(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(tcpSilentUsage)
	}
	target := net.JoinHostPort(args[0], args[1])
	dialer := net.Dialer{Timeout: tcpSilentWait}
	conn, err := dialer.DialContext(ctx, protocolTCP, target)
	if err == nil {
		_ = conn.Close() //nolint:errcheck // a probe socket
		return fmt.Errorf("%s accepted a connection, want no answer", target)
	}
	failure, isNet := errors.AsType[net.Error](err)
	if !isNet {
		return fmt.Errorf("%s: %w, want no answer", target, err)
	}
	if !failure.Timeout() {
		return fmt.Errorf("%s: %w, want no answer", target, err)
	}
	_, err = os.Stdout.WriteString("OK: " + target + " did not answer\n")
	return err
}
