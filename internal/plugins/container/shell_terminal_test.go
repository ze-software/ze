//go:build linux

package container

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestTerminalDescriptorIsVerified validates AC-21: verifyTerminalMaster
// accepts a real PTY master from /dev/ptmx, refuses non-PTY descriptors (a
// regular file and a Unix socket), closes rejected descriptors immediately, and
// names doctor-container-terminal-refused on refusal.
func TestTerminalDescriptorIsVerified(t *testing.T) {
	t.Run("regular file refused and closed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "not-a-pty")
		fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC, 0o600)
		if err != nil {
			t.Fatalf("open temp file: %v", err)
		}
		err = verifyTerminalMaster(fd)
		if err == nil {
			_ = unix.Close(fd)
			t.Fatal("verifyTerminalMaster accepted regular file, want refusal")
		}
		if !strings.Contains(err.Error(), codeTerminalRefused) {
			t.Fatalf("error %q does not name %s", err.Error(), codeTerminalRefused)
		}
		var st unix.Stat_t
		if statErr := unix.Fstat(fd, &st); !errors.Is(statErr, unix.EBADF) {
			t.Fatalf("rejected fd still open after refusal: fstat err = %v, want EBADF", statErr)
		}
	})

	t.Run("unix socket refused and closed", func(t *testing.T) {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			t.Fatalf("socketpair: %v", err)
		}
		t.Cleanup(func() { _ = unix.Close(fds[1]) })
		err = verifyTerminalMaster(fds[0])
		if err == nil {
			_ = unix.Close(fds[0])
			t.Fatal("verifyTerminalMaster accepted unix socket, want refusal")
		}
		if !strings.Contains(err.Error(), codeTerminalRefused) {
			t.Fatalf("error %q does not name %s", err.Error(), codeTerminalRefused)
		}
		var st unix.Stat_t
		if statErr := unix.Fstat(fds[0], &st); !errors.Is(statErr, unix.EBADF) {
			t.Fatalf("rejected fd still open after refusal: fstat err = %v, want EBADF", statErr)
		}
	})

	t.Run("real ptmx master accepted and resized", func(t *testing.T) {
		fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
		if err != nil {
			t.Skipf("cannot open /dev/ptmx in this environment: %v", err)
		}
		defer func() { _ = unix.Close(fd) }()

		if err := verifyTerminalMaster(fd); err != nil {
			t.Fatalf("verifyTerminalMaster rejected real /dev/ptmx master: %v", err)
		}
		if err := resizeTerminal(fd, 80, 24); err != nil {
			t.Fatalf("resizeTerminal(80, 24): %v", err)
		}
		if err := resizeTerminal(fd, 0, 24); err == nil {
			t.Fatal("resizeTerminal accepted cols=0, want error")
		}
		if err := resizeTerminal(fd, 1001, 24); err == nil {
			t.Fatal("resizeTerminal accepted cols=1001, want error")
		}
		if err := resizeTerminal(fd, 80, 0); err == nil {
			t.Fatal("resizeTerminal accepted rows=0, want error")
		}
		if err := resizeTerminal(fd, 80, 1001); err == nil {
			t.Fatal("resizeTerminal accepted rows=1001, want error")
		}
	})

	t.Run("console socket receives verified master and rejects regular file", func(t *testing.T) {
		ptmxFD, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
		if err != nil {
			t.Skipf("cannot open /dev/ptmx in this environment: %v", err)
		}
		defer func() { _ = unix.Close(ptmxFD) }()

		ln, sockPath, cleanup, err := listenConsoleSocket()
		if err != nil {
			t.Fatalf("listenConsoleSocket: %v", err)
		}
		defer cleanup()

		sendErr := make(chan error, 1)
		go func() {
			conn, dialErr := net.DialUnix("unix", nil, &net.UnixAddr{Name: sockPath, Net: "unix"})
			if dialErr != nil {
				sendErr <- dialErr
				return
			}
			defer func() { _ = conn.Close() }()
			oob := unix.UnixRights(ptmxFD)
			_, _, writeErr := conn.WriteMsgUnix([]byte("/dev/ptmx"), oob, nil)
			sendErr <- writeErr
		}()

		master, err := receiveConsoleMaster(ln, 2*time.Second)
		if werr := <-sendErr; werr != nil {
			t.Fatalf("send console fd: %v", werr)
		}
		if err != nil {
			t.Fatalf("receiveConsoleMaster: %v", err)
		}
		defer func() { _ = master.Close() }()
		if master.Name() != "/dev/ptmx" {
			t.Fatalf("master.Name() = %q, want /dev/ptmx", master.Name())
		}

		// Second listener rejects a regular file sent over SCM_RIGHTS.
		ln2, sockPath2, cleanup2, err := listenConsoleSocket()
		if err != nil {
			t.Fatalf("listenConsoleSocket(2): %v", err)
		}
		defer cleanup2()

		reg, err := os.CreateTemp(t.TempDir(), "fake-pty")
		if err != nil {
			t.Fatalf("create temp file: %v", err)
		}
		defer func() { _ = reg.Close() }()

		go func() {
			conn, dialErr := net.DialUnix("unix", nil, &net.UnixAddr{Name: sockPath2, Net: "unix"})
			if dialErr != nil {
				sendErr <- dialErr
				return
			}
			defer func() { _ = conn.Close() }()
			oob := unix.UnixRights(int(reg.Fd()))
			_, _, writeErr := conn.WriteMsgUnix([]byte(reg.Name()), oob, nil)
			sendErr <- writeErr
		}()

		rejected, err := receiveConsoleMaster(ln2, 2*time.Second)
		if werr := <-sendErr; werr != nil {
			t.Fatalf("send fake fd: %v", werr)
		}
		if rejected != nil {
			_ = rejected.Close()
		}
		if err == nil {
			t.Fatal("receiveConsoleMaster accepted regular file, want refusal")
		}
		if !strings.Contains(err.Error(), codeTerminalRefused) {
			t.Fatalf("error %q does not name %s", err.Error(), codeTerminalRefused)
		}
	})
}
