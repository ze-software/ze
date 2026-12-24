// Design: docs/architecture/appliance/builder.md -- passphrase agent (passphrase-on-socket)

package appliance

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const DefaultAgentDuration = 30 * time.Minute

const (
	// agentAnswerEnd closes the agent's answer: the passphrase, then this byte.
	// An answer without it was cut. A passphrase typed at a terminal ends at
	// the newline, so it never holds one.
	agentAnswerEnd = '\n'
	// agentAnswerMax bounds the whole answer, in octets.
	agentAnswerMax = 64 * 1024
	// agentIOTimeout bounds one exchange, so a suspended agent or client
	// cannot hold the other side.
	agentIOTimeout = 5 * time.Second
	// agentSocketCheck is how often the agent asks whether its socket is
	// still there. StopAgent removes it, and a new agent replaces it.
	agentSocketCheck = 500 * time.Millisecond
)

var (
	errAgentPassphraseEmpty   = errors.New("the passphrase is empty")
	errAgentPassphraseTooLong = errors.New("the passphrase is too long for the agent, which holds less than 64 KiB")
)

// RunAgent serves passphrase to every process of this user that connects to
// the agent socket, until duration passes, a signal arrives, or the socket is
// removed or replaced. Each file is sealed under its own salt, so no derived
// key opens them all: the agent holds the passphrase itself. RunAgent zeroes
// passphrase before it returns.
func RunAgent(passphrase []byte, duration time.Duration) error {
	defer ZeroBytes(passphrase)
	if len(passphrase) == 0 {
		return errAgentPassphraseEmpty
	}
	if len(passphrase) >= agentAnswerMax {
		return errAgentPassphraseTooLong
	}

	sockPath := agentSocketPath()

	if err := os.Remove(sockPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove old socket: %w", err)
	}

	// Set umask to restrict socket permissions before creation (avoids TOCTOU
	// window between Listen and Chmod where another user could connect).
	oldMask := syscall.Umask(0o177)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: sockPath, Net: "unix"})
	syscall.Umask(oldMask)
	if err != nil {
		return fmt.Errorf("listen %s: %w", sockPath, err)
	}
	defer listener.Close() //nolint:errcheck // cleanup

	socket, err := os.Lstat(sockPath)
	if err != nil {
		return fmt.Errorf("inspect socket: %w", err)
	}
	ownsSocket := func() bool {
		current, statErr := os.Lstat(sockPath)
		return statErr == nil && os.SameFile(socket, current)
	}

	answer := make([]byte, 0, len(passphrase)+1)
	answer = append(answer, passphrase...)
	answer = append(answer, agentAnswerEnd)

	fmt.Fprintf(os.Stderr, "agent: listening on %s (expires in %s, PID %d)\n", sockPath, duration, os.Getpid())

	done := make(chan struct{})
	defer close(done)

	go func() {
		reason := waitAgentEnd(ownsSocket, duration, done)
		if reason == "" {
			return
		}
		textbuf.New().Str("agent: ").Str(reason).Byte('\n').StdErr() //nolint:errcheck // progress text
		// Close removes the socket file by path, which must not take the
		// socket of the agent that replaced this one.
		listener.SetUnlinkOnClose(ownsSocket())
		listener.Close() //nolint:errcheck // trigger Accept to return
	}()

	for {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			break
		}
		// A client that gets less than the whole answer reports it.
		conn.SetWriteDeadline(time.Now().Add(agentIOTimeout)) //nolint:errcheck // best-effort
		conn.Write(answer)                                    //nolint:errcheck // best-effort
		conn.Close()                                          //nolint:errcheck // best-effort
	}

	ZeroBytes(answer)
	ZeroBytes(passphrase)
	textbuf.New().Str("agent: passphrase zeroed, agent stopped\n").StdErr() //nolint:errcheck // progress text
	return nil
}

// waitAgentEnd blocks until the agent has a reason to end and answers it in
// words. It answers "" when done closes first, because the agent ended itself.
func waitAgentEnd(ownsSocket func() bool, duration time.Duration, done <-chan struct{}) string {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	check := time.NewTicker(agentSocketCheck)
	defer check.Stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)

	for {
		select {
		case <-timer.C:
			return "expired after " + duration.String()
		case sig := <-sigCh:
			return "received " + sig.String()
		case <-check.C:
			if !ownsSocket() {
				return "socket removed or replaced"
			}
		case <-done:
			return ""
		}
	}
}

// StopAgent removes the agent socket. The PID is not stored, so the agent is
// not signaled: it checks its socket every agentSocketCheck, and it ends and
// zeroes its passphrase when the socket is gone.
func StopAgent() error {
	sockPath := agentSocketPath()
	if _, err := os.Stat(sockPath); err != nil {
		return fmt.Errorf("agent not running (no socket at %s)", sockPath)
	}
	if err := os.Remove(sockPath); err != nil {
		return fmt.Errorf("remove socket: %w", err)
	}
	textbuf.New().Str("agent: socket removed, the agent zeroes its passphrase and exits within a second\n").StdErr() //nolint:errcheck // progress text
	return nil
}
