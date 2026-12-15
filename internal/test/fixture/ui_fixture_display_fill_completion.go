// Design: docs/architecture/cli/command-completion.md -- CLI display-fill tab completion functional fixture

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
)

const readQuantum = 100 * time.Millisecond

var displayFillANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b[()][A-Z0-9]|\x1b[=>]`)

func init() {
	Register("ui/display-fill-completion", uiDriver(displayFillCompletion))
}

type displayFillProcess struct {
	cmd     *exec.Cmd
	done    chan struct{}
	waitErr error
}

func displayFillCompletion(ctx context.Context) error {
	var hash bytes.Buffer
	passwd := exec.CommandContext(ctx, "ze", "passwd")
	passwd.Stdin = strings.NewReader("secret\n")
	passwd.Stdout = &hash
	passwd.Stderr = os.Stderr
	if err := passwd.Run(); err != nil {
		return fmt.Errorf("ze passwd: %w", err)
	}
	passwordHash := strings.TrimSpace(hash.String())

	config := `bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
    group transit {
        peer peer1 {
            connection {
                remote {
                    ip 192.0.2.1
                }
                local {
                    ip 127.0.0.1
                }
            }
            session {
                asn {
                    remote 65001
                }
            }
        }
    }
}

system {
    authentication {
        user ci {
            password "` + passwordHash + `"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`
	work, err := os.MkdirTemp("", "ze-ui-display-fill-completion-")
	if err != nil {
		return fmt.Errorf("create fixture directory: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup
	configPath := filepath.Join(work, "peers.conf")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		return fmt.Errorf("write peers.conf: %w", err)
	}

	sshAddr := filepath.Join(work, "ssh.addr")
	readyFile := filepath.Join(work, "ready")

	bgpPort, err := uiFreeTCPPort()
	if err != nil {
		return err
	}
	daemonEnv := displayFillEnvironment(os.Environ(), map[string]string{
		envSSHEphemeral: sshAddr,
		envReadyFile:    readyFile,
		envConfigDir:    work,
		envTestBGPPort:  strconv.Itoa(bgpPort),
	})

	var daemonStdout, daemonStderr bytes.Buffer
	daemonCmd := exec.CommandContext(ctx, "ze", "-f", configPath) //nolint:gosec // the fixture chooses the program and its arguments
	daemonCmd.Dir = work
	daemonCmd.Stdin = os.Stdin
	daemonCmd.Stdout = &daemonStdout
	daemonCmd.Stderr = &daemonStderr
	daemonCmd.Env = daemonEnv
	daemon, err := displayFillStart(daemonCmd)
	if err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}
	defer displayFillStop(daemon, syscall.SIGTERM, 5*time.Second)

	ready, err := displayFillPoll(ctx, WaitAttempts(50, 100*time.Millisecond, 200), 100*time.Millisecond, func() (bool, error) {
		if displayFillExited(daemon) {
			return false, fmt.Errorf("daemon exited early\nstdout:\n%s\nstderr:\n%s", daemonStdout.String(), daemonStderr.String())
		}
		return displayFillExists(sshAddr) && displayFillExists(readyFile), nil
	})
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("daemon did not become ready")
	}

	addrBytes, err := os.ReadFile(sshAddr) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read ssh.addr: %w", err)
	}
	addr := strings.TrimSpace(string(addrBytes))
	host, port, found := strings.CutLast(addr, ":")
	if !found {
		return fmt.Errorf("invalid SSH address %q", addr)
	}

	cliEnv := displayFillEnvironment(os.Environ(), map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: "ci",
		envSSHPassword: valueSecret,
		envConfigDir:   work,
		envTerm:        termXterm,
		envNoColor:     "1",
	})

	// `show bgp peer` declares name, group, remote-as, state and uptime among
	// its peer-row columns (bgpPeerRowColumns,
	// internal/component/bgp/plugins/cmd/peer/peer.go).
	first, err := displayFillTabAfter(ctx, cliEnv, "show bgp peer | select ", fieldName, columnGroup, columnRemoteAS, columnState, columnUptime)
	if err != nil {
		return err
	}
	for _, name := range []string{fieldName, columnGroup, columnRemoteAS, columnState, columnUptime} {
		if !strings.Contains(first, name) {
			return fmt.Errorf("tab after `| select ` did not offer %q:\n%s", name, first)
		}
	}

	// The match is on the last token typed, so a second field completes too,
	// and the one already typed is gone from the list.
	second, err := displayFillTabAfter(ctx, cliEnv, "show bgp peer | select state ", fieldName, columnGroup, columnRemoteAS, columnUptime)
	if err != nil {
		return err
	}
	for _, name := range []string{fieldName, columnGroup, columnRemoteAS, columnUptime} {
		if !strings.Contains(second, name) {
			return fmt.Errorf("tab after a first field did not offer %q:\n%s", name, second)
		}
	}

	// `| fill` completes its keywords and never a field name. `overall` was
	// removed because it required buffering every rendered cell before the
	// first row could be written; it must not be offered.
	ways, err := displayFillTabAfter(ctx, cliEnv, "show bgp peer | fill ", "alpha", "reverse")
	if err != nil {
		return err
	}
	for _, word := range []string{"alpha", "reverse"} {
		if !strings.Contains(ways, word) {
			return fmt.Errorf("tab after `| fill ` did not offer %q:\n%s", word, ways)
		}
	}
	if strings.Contains(ways, "overall") {
		return fmt.Errorf("`| fill` still offers the removed `overall`:\n%s", ways)
	}
	for _, name := range []string{columnRemoteAS, columnUptime} {
		if strings.Contains(ways, name) {
			return fmt.Errorf("`| fill` offered the field name %q:\n%s", name, ways)
		}
	}

	fmt.Println("OK")
	return nil
}

func displayFillTabAfter(ctx context.Context, env []string, text string, offered ...string) (string, error) {
	master, slave, err := displayFillOpenPTY()
	if err != nil {
		return "", fmt.Errorf("open pseudo-terminal: %w", err)
	}
	defer master.Close() //nolint:errcheck // fixture teardown

	clientCmd := exec.CommandContext(ctx, "ze", "cli")
	clientCmd.Stdin = slave
	clientCmd.Stdout = slave
	clientCmd.Stderr = slave
	clientCmd.Env = env
	clientCmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	client, err := displayFillStart(clientCmd)
	closeErr := slave.Close()
	if err != nil {
		return "", fmt.Errorf("start ze cli: %w", err)
	}
	defer displayFillStop(client, syscall.SIGINT, 3*time.Second)
	if closeErr != nil {
		return "", fmt.Errorf("close pseudo-terminal slave: %w", closeErr)
	}

	if _, err := displayFillReadUntil(ctx, master, client, sessionCommandPrompt); err != nil {
		return "", err
	}
	if err := displayFillWrite(ctx, master, []byte(text)); err != nil {
		return "", fmt.Errorf("write command to ze cli: %w", err)
	}
	if _, err := displayFillReadAvailable(ctx, master, time.Now().Add(5*time.Second)); err != nil {
		return "", err
	}
	if err := displayFillWrite(ctx, master, []byte{'\t'}); err != nil {
		return "", fmt.Errorf("write Tab to ze cli: %w", err)
	}
	screen, err := displayFillReadUntil(ctx, master, client, offered...)
	if err != nil {
		return "", err
	}
	return displayFillANSI.ReplaceAllString(screen, ""), nil
}

// displayFillReadUntil reads this turn's output until every wanted word is
// present. A quiet terminal is not evidence that startup or completion ended.
// The ten-second deadline bounds an absent offer; an exited client fails early.
func displayFillReadUntil(ctx context.Context, master *os.File, client *displayFillProcess, wanted ...string) (string, error) {
	deadline := time.Now().Add(10 * time.Second)
	var screen strings.Builder
	for time.Now().Before(deadline) {
		chunk, err := displayFillReadAvailable(ctx, master, deadline)
		if err != nil {
			return screen.String(), err
		}
		screen.WriteString(displayFillANSI.ReplaceAllString(chunk, ""))
		complete := true
		for _, word := range wanted {
			if !strings.Contains(screen.String(), word) {
				complete = false
				break
			}
		}
		if complete {
			return screen.String(), nil
		}
		if displayFillExited(client) {
			return screen.String(), fmt.Errorf("ze cli exited before its screen held %q:\n%s", wanted, screen.String())
		}
	}
	return screen.String(), fmt.Errorf("ze cli screen never held %q before the deadline:\n%s", wanted, screen.String())
}

func displayFillStart(cmd *exec.Cmd) (*displayFillProcess, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &displayFillProcess{cmd: cmd, done: make(chan struct{})}
	go func() {
		p.waitErr = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func displayFillExited(p *displayFillProcess) bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func displayFillStop(p *displayFillProcess, firstSignal os.Signal, timeout time.Duration) {
	if displayFillExited(p) {
		return
	}
	_ = p.cmd.Process.Signal(firstSignal)
	if displayFillWait(p, timeout) {
		return
	}
	_ = p.cmd.Process.Kill()
	_ = displayFillWait(p, timeout)
}

func displayFillWait(p *displayFillProcess, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.done:
		return true
	case <-timer.C:
		return false
	}
}

func displayFillPoll(ctx context.Context, attempts int, delay time.Duration, check func() (bool, error)) (bool, error) {
	for range attempts {
		ok, err := check()
		if err != nil || ok {
			return ok, err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return false, ctx.Err()
		case <-timer.C:
		}
	}
	return false, nil
}

func displayFillExists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func displayFillEnvironment(base []string, updates map[string]string) []string {
	return childEnvironment(base, updates)
}

// displayFillOpenPTY allocates a pseudo-terminal pair and sizes it.
//
// The allocation goes through creack/pty because the ioctl numbers that do it
// are per-kernel. This function open-coded Linux's: TIOCSPTLCK 0x40045431,
// TIOCGPTN 0x80045430 and TIOCSWINSZ 0x5414, with the slave named
// /dev/pts/<n>. macOS grants and names its slave through TIOCPTYGRANT,
// TIOCPTYUNLK and TIOCPTYGNAME instead, so the first ioctl there returned
// ENOTTY and this whole test failed with "inappropriate ioctl for device" on
// every darwin host. Nothing it asserts is Linux-only: the completion it reads
// comes from the column registry, so the fixture owed a portable terminal
// rather than a platform gate.
func displayFillOpenPTY() (*os.File, *os.File, error) {
	// Every caller's terminal is 200 columns by 50 rows.
	const (
		displayFillPTYCols = 200
		displayFillPTYRows = 50
	)
	master, slave, err := pty.Open()
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (*os.File, *os.File, error) {
		_ = slave.Close()
		_ = master.Close()
		return nil, nil, err
	}
	if err := pty.Setsize(master, &pty.Winsize{Rows: displayFillPTYRows, Cols: displayFillPTYCols}); err != nil {
		return fail(err)
	}
	// The master must sit in Go's poller, which honors the read and write
	// deadlines that displayFillReadAvailable and displayFillWrite set. The
	// poller parks a Read that meets EAGAIN until the next byte arrives, so the
	// deadline is the only bound: without one, a client that went quiet held
	// this fixture until the runner killed it. The *os.File pty.Open returns
	// cannot take a deadline on every platform: on darwin it wraps the
	// descriptor with os.NewFile while the descriptor is blocking, so the file
	// never joins the poller, and SetReadDeadline answers "file type does not
	// support deadline" whatever mode the descriptor is put in later. A
	// duplicate made nonblocking before os.NewFile sees it joins the poller on
	// darwin and Linux alike, so the fixture reads and writes through that.
	fd, err := syscall.Dup(int(master.Fd()))
	if err != nil {
		return fail(fmt.Errorf("duplicate the pseudo-terminal master: %w", err))
	}
	syscall.CloseOnExec(fd)
	if err := syscall.SetNonblock(fd, true); err != nil {
		_ = syscall.Close(fd)
		return fail(fmt.Errorf("make the pseudo-terminal master nonblocking: %w", err))
	}
	polled := os.NewFile(uintptr(fd), master.Name())
	_ = master.Close() // the duplicate keeps the terminal open
	return polled, slave, nil
}

// displayFillReadAvailable collects what the client writes until it has been
// quiet for readQuantum after a first byte, or until the deadline passes.
//
// Each Read carries a read deadline no later than readQuantum from now, so a
// silent client returns control here at that pace: the poller would otherwise
// park the Read until the next byte, which a client waiting for input never
// sends (see displayFillOpenPTY).
func displayFillReadAvailable(ctx context.Context, master *os.File, deadline time.Time) (string, error) {
	var result bytes.Buffer
	buf := make([]byte, 65536)
	var lastRead time.Time
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := master.SetReadDeadline(displayFillNextDeadline(deadline)); err != nil {
			return "", fmt.Errorf("set pseudo-terminal read deadline: %w", err)
		}
		n, err := master.Read(buf)
		if n > 0 {
			_, _ = result.Write(buf[:n])
			lastRead = time.Now()
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			// EOF and EIO are both normal when the slave side closes.
			break
		}
		if !lastRead.IsZero() && time.Since(lastRead) >= readQuantum {
			break
		}
	}
	return strings.ToValidUTF8(result.String(), "�"), nil
}

// displayFillNextDeadline is the deadline for one Read: readQuantum from now,
// or the overall deadline when that comes first.
func displayFillNextDeadline(deadline time.Time) time.Time {
	next := time.Now().Add(readQuantum)
	if deadline.Before(next) {
		return deadline
	}
	return next
}

// displayFillWrite writes all of data, retrying a Write that its deadline cut
// short until ctx ends. A full terminal buffer drains as the client reads, so a
// retry is the normal answer to a slow client rather than an error.
func displayFillWrite(ctx context.Context, master *os.File, data []byte) error {
	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := master.SetWriteDeadline(time.Now().Add(readQuantum)); err != nil {
			return fmt.Errorf("set pseudo-terminal write deadline: %w", err)
		}
		n, err := master.Write(data)
		data = data[n:]
		if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			continue
		}
		return err
	}
	return nil
}

var _ io.Reader = (*os.File)(nil)
