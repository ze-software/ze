//go:build linux

// Design: docs/architecture/container/runtime.md -- container shell terminal verification and console socket
// Related: shell_join_linux.go -- entering a running container

package container

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// codeTerminalRefused is registered into diagnostic/codes.go and doctor.go in
// Wave 4B; kept as a local constant here so refusal errors already carry the
// canonical code.
const codeTerminalRefused = "doctor-container-terminal-refused"

const (
	consoleSocketDirPrefix = "ze-con-"
	consoleSocketFilename  = "console.sock"
	consoleMaxNameBytes    = 4096
	consoleMaxRightsFDs    = 8
	terminalDimensionMin   = 1
	terminalDimensionMax   = 1000
)

// listenConsoleSocket creates a mode-0700 temporary directory holding a Unix
// stream listener for libcontainer's console socket handoff. The caller MUST
// invoke the returned cleanup function once the handoff completes or fails.
func listenConsoleSocket() (*net.UnixListener, string, func(), error) {
	dir, err := os.MkdirTemp("", consoleSocketDirPrefix)
	if err != nil {
		return nil, "", nil, fmt.Errorf("create console socket directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // directory needs owner execute bit for Unix socket traversal
		//nolint:errcheck // best-effort cleanup on setup failure
		_ = os.RemoveAll(dir)
		return nil, "", nil, fmt.Errorf("secure console socket directory: %w", err)
	}
	sockPath := filepath.Join(dir, consoleSocketFilename)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sockPath, Net: "unix"})
	if err != nil {
		//nolint:errcheck // best-effort cleanup on setup failure
		_ = os.RemoveAll(dir)
		return nil, "", nil, fmt.Errorf("listen on console socket: %w", err)
	}
	cleanup := func() {
		//nolint:errcheck // best-effort listener close during cleanup
		_ = ln.Close()
		//nolint:errcheck // best-effort temp directory cleanup
		_ = os.RemoveAll(dir)
	}
	return ln, sockPath, cleanup, nil
}

// receiveConsoleMaster accepts one connection on ln within timeout, reads a
// single SCM_RIGHTS file descriptor with MSG_CMSG_CLOEXEC, closes any extra
// descriptors, and verifies the received descriptor is a genuine PTY master.
func receiveConsoleMaster(ln *net.UnixListener, timeout time.Duration) (*os.File, error) {
	if ln == nil {
		return nil, fmt.Errorf("%s: missing console socket listener", codeTerminalRefused)
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("%s: invalid console handoff timeout", codeTerminalRefused)
	}
	deadline := time.Now().Add(timeout)
	if err := ln.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("%s: set console socket deadline: %w", codeTerminalRefused, err)
	}
	conn, err := ln.AcceptUnix()
	if err != nil {
		return nil, fmt.Errorf("%s: accept console socket: %w", codeTerminalRefused, err)
	}
	defer func() {
		//nolint:errcheck // closing accepted console handoff socket
		_ = conn.Close()
	}()
	if err := conn.SetReadDeadline(deadline); err != nil {
		return nil, fmt.Errorf("%s: set console read deadline: %w", codeTerminalRefused, err)
	}

	nameBuf := make([]byte, consoleMaxNameBytes)
	oobBuf := make([]byte, unix.CmsgSpace(4*consoleMaxRightsFDs))
	n, oobn, flags, err := recvmsgCloexec(conn, nameBuf, oobBuf)
	if err != nil {
		return nil, fmt.Errorf("%s: receive console descriptor: %w", codeTerminalRefused, err)
	}

	fds, parseErr := extractRightsFDs(oobBuf[:oobn])
	if flags&unix.MSG_CTRUNC != 0 {
		closeAllFDs(fds)
		return nil, fmt.Errorf("%s: console control message truncated", codeTerminalRefused)
	}
	if parseErr != nil {
		closeAllFDs(fds)
		return nil, fmt.Errorf("%s: parse console control message: %w", codeTerminalRefused, parseErr)
	}
	if len(fds) != 1 {
		closeAllFDs(fds)
		return nil, fmt.Errorf("%s: expected exactly 1 console descriptor, got %d", codeTerminalRefused, len(fds))
	}

	fd := fds[0]
	if err := verifyTerminalMaster(fd); err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), string(nameBuf[:n])), nil
}

func recvmsgCloexec(conn *net.UnixConn, buf, oob []byte) (n, oobn, flags int, err error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, 0, 0, err
	}
	var recvErr error
	controlErr := raw.Read(func(sockFD uintptr) bool {
		for {
			n, oobn, flags, _, recvErr = unix.Recvmsg(int(sockFD), buf, oob, unix.MSG_CMSG_CLOEXEC)
			if errors.Is(recvErr, unix.EINTR) {
				continue
			}
			if errors.Is(recvErr, unix.EAGAIN) {
				return false
			}
			if errors.Is(recvErr, unix.EWOULDBLOCK) {
				return false
			}
			return true
		}
	})
	if controlErr != nil {
		return 0, 0, 0, controlErr
	}
	return n, oobn, flags, recvErr
}

func extractRightsFDs(oob []byte) ([]int, error) {
	scms, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return nil, err
	}
	var fds []int
	var lastErr error
	for _, scm := range scms {
		if scm.Header.Type != unix.SCM_RIGHTS {
			continue
		}
		scmFDs, err := unix.ParseUnixRights(&scm)
		if err != nil {
			lastErr = err
			continue
		}
		fds = append(fds, scmFDs...)
	}
	return fds, lastErr
}

func closeAllFDs(fds []int) {
	for _, fd := range fds {
		//nolint:errcheck // closing rejected or duplicate received descriptors
		_ = unix.Close(fd)
	}
}

// verifyTerminalMaster confirms fd is a real PTY master device (character
// device, supports TCGETS, and supports TIOCGPTN, which distinguishes a PTY
// master from a slave, FIFO, regular file, symlink, or socket). On any failure
// it closes fd immediately and returns an error naming codeTerminalRefused.
func verifyTerminalMaster(fd int) error {
	if fd < 0 {
		return fmt.Errorf("%s: invalid terminal descriptor", codeTerminalRefused)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		//nolint:errcheck // closing rejected descriptor immediately
		_ = unix.Close(fd)
		return fmt.Errorf("%s: stat terminal descriptor: %w", codeTerminalRefused, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR {
		//nolint:errcheck // closing rejected descriptor immediately
		_ = unix.Close(fd)
		return fmt.Errorf("%s: terminal descriptor is not a character device", codeTerminalRefused)
	}
	if _, err := unix.IoctlGetTermios(fd, unix.TCGETS); err != nil {
		//nolint:errcheck // closing rejected descriptor immediately
		_ = unix.Close(fd)
		return fmt.Errorf("%s: terminal descriptor does not support TCGETS: %w", codeTerminalRefused, err)
	}
	if _, err := unix.IoctlGetInt(fd, unix.TIOCGPTN); err != nil {
		//nolint:errcheck // closing rejected descriptor immediately
		_ = unix.Close(fd)
		return fmt.Errorf("%s: terminal descriptor is not a PTY master: %w", codeTerminalRefused, err)
	}
	return nil
}

// resizeTerminal updates the PTY window size for fd after validating that cols
// and rows lie within [1, 1000].
func resizeTerminal(fd, cols, rows int) error {
	if fd < 0 {
		return errors.New("resize terminal: invalid descriptor")
	}
	if cols < terminalDimensionMin {
		return fmt.Errorf("resize terminal: columns %d must be between %d and %d", cols, terminalDimensionMin, terminalDimensionMax)
	}
	if cols > terminalDimensionMax {
		return fmt.Errorf("resize terminal: columns %d must be between %d and %d", cols, terminalDimensionMin, terminalDimensionMax)
	}
	if rows < terminalDimensionMin {
		return fmt.Errorf("resize terminal: rows %d must be between %d and %d", rows, terminalDimensionMin, terminalDimensionMax)
	}
	if rows > terminalDimensionMax {
		return fmt.Errorf("resize terminal: rows %d must be between %d and %d", rows, terminalDimensionMin, terminalDimensionMax)
	}
	ws := &unix.Winsize{
		Row: uint16(rows), //nolint:gosec // bounded above to [1, 1000]
		Col: uint16(cols), //nolint:gosec // bounded above to [1, 1000]
	}
	return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, ws)
}
