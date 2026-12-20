// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: main.go -- dispatches argv[0] basename "sh" to runProbeShell
// Related: register.go -- registers shell-run into extraModes
// Related: confinement_linux.go -- callAnswer and callAboveTheProfile reused by confinement
// Related: limits.go -- formatUint reused so no ze package is linked
//
// Container-side mini-shell for container-5 functional tests. When
// ze-containerprobe is invoked as /bin/sh or with the shell-run subcommand, it
// prints a prompt on a TTY and handles simple deterministic commands without
// linking any ze package.

package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	probeShellPrompt     = "ze-sh$ "
	probeFloodLineSize   = 128
	probeFloodMaxLines   = 1000000
	probeSleepMaxMs      = 3600000
	probeNoisyBytes      = 8192
	probeSelfExe         = "/proc/self/exe"
	probePtsMuxPath      = "/dev/pts/ptmx"
	probePtsLinkTarget   = "/etc/passwd"
	probeProcSelfFD      = "/proc/self/fd"
	probeStatusFile      = "/proc/self/status"
	probeCgroupFile      = "/proc/self/cgroup"
	probeIgnoreHupWait   = time.Second
	probeNoisyAnsiPrefix = "\x1b[31mnoisy-"
	probeNoisyAnsiReset  = "\x1b[0m "
	probeBadUTF8Byte     = 0xff
)

// runProbeShell runs one command when args are given, or an interactive
// line-by-line mini-shell otherwise. It prints probeShellPrompt whenever stdin
// is a terminal and ignores SIGWINCH so window resizes never kill the shell.
func runProbeShell(args []string) int {
	winch := make(chan os.Signal, 4)
	signal.Notify(winch, unix.SIGWINCH)
	defer signal.Stop(winch)

	if len(args) > 0 {
		code, _ := execShellCommand(args, os.Stdin, os.Stdout, os.Stderr)
		return code
	}

	interactive, ttyErr := stdinTTY()
	if ttyErr != nil {
		writeBestEffort(os.Stderr, "ze-sh: tty check: "+ttyErr.Error()+"\n")
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		if interactive {
			writeBestEffort(os.Stdout, probeShellPrompt)
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				if strings.TrimSpace(line) != "" {
					words := strings.Fields(strings.TrimRight(line, "\r\n"))
					if len(words) > 0 {
						code, shouldExit := execShellCommand(words, os.Stdin, os.Stdout, os.Stderr)
						if shouldExit {
							return code
						}
					}
				}
				return 0
			}
			writeBestEffort(os.Stderr, "ze-sh: read error: "+err.Error()+"\n")
			return 1
		}
		words := strings.Fields(strings.TrimRight(line, "\r\n"))
		if len(words) == 0 {
			continue
		}
		code, shouldExit := execShellCommand(words, os.Stdin, os.Stdout, os.Stderr)
		if shouldExit {
			return code
		}
	}
}

// stdinTTY reports whether standard input is a terminal. ENOTTY and EINVAL
// mean stdin is a pipe or file rather than a terminal; any other error is
// returned so callers do not confuse a failed ioctl with a non-terminal.
func stdinTTY() (bool, error) {
	_, err := unix.IoctlGetTermios(0, unix.TCGETS)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, unix.ENOTTY) {
		return false, nil
	}
	if errors.Is(err, unix.EINVAL) {
		return false, nil
	}
	return false, err
}

func writeBestEffort(w io.Writer, text string) {
	if _, err := io.WriteString(w, text); err != nil {
		return
	}
}

// execShellCommand dispatches one mini-shell command and returns its exit code
// and whether the interactive loop should terminate.
func execShellCommand(words []string, stdin io.Reader, stdout, stderr io.Writer) (int, bool) {
	switch words[0] {
	case "echo":
		writeBestEffort(stdout, strings.Join(words[1:], " ")+"\n")
		return 0, false
	case "pid":
		line := "pid=" + strconv.Itoa(os.Getpid()) +
			" ppid=" + strconv.Itoa(os.Getppid()) +
			" uid=" + strconv.Itoa(os.Getuid()) +
			" gid=" + strconv.Itoa(os.Getgid()) + "\n"
		writeBestEffort(stdout, line)
		return 0, false
	case "tty":
		isTTY, err := stdinTTY()
		if err != nil {
			writeBestEffort(stderr, "ze-sh: tty: "+err.Error()+"\n")
			return 1, false
		}
		if isTTY {
			writeBestEffort(stdout, "tty=yes\n")
		} else {
			writeBestEffort(stdout, "tty=no\n")
		}
		return 0, false
	case "size":
		return shellSize(stdout, stderr), false
	case "confinement":
		return shellConfinement(stdout, stderr), false
	case "sleep":
		return shellSleep(words[1:], stderr), false
	case "cat":
		return shellCat(stdin, stdout, stderr), false
	case "flood":
		return shellFlood(words[1:], stdout, stderr), false
	case "stderr":
		writeBestEffort(stderr, strings.Join(words[1:], " ")+"\n")
		return 0, false
	case "check-fds":
		return shellCheckFDs(stdout, stderr), false
	case "poison-pts":
		return shellPoisonPts(stdout), false
	case "ignore-hup":
		shellIgnoreHup(stdout)
		return 0, true
	case "health-file":
		return shellHealthFile(words[1:], stdout, stderr), false
	case "touch":
		return shellTouch(words[1:], stderr), false
	case "rm":
		return shellRm(words[1:], stderr), false
	case "health-noisy":
		return shellHealthNoisy(words[1:], stdout, stderr), false
	case "health-hang-grandchild":
		return shellHealthHangGrandchild(words[1:], stderr), false
	case "exit":
		return shellExit(words[1:], stderr)
	default:
		writeBestEffort(stderr, "ze-sh: unknown command: "+words[0]+"\n")
		return 127, false
	}
}

func shellSize(stdout, stderr io.Writer) int {
	ws, err := unix.IoctlGetWinsize(0, unix.TIOCGWINSZ)
	if err != nil {
		writeBestEffort(stderr, "ze-sh: size: "+err.Error()+"\n")
		return 1
	}
	line := "size=" + formatUint(uint64(ws.Col)) + "x" + formatUint(uint64(ws.Row)) + "\n"
	writeBestEffort(stdout, line)
	return 0
}

func shellConfinement(stdout, stderr io.Writer) int {
	var out strings.Builder
	cgroup, err := os.ReadFile(probeCgroupFile)
	if err != nil {
		writeBestEffort(stderr, "ze-sh: confinement: read cgroup: "+err.Error()+"\n")
		return 1
	}
	out.WriteString("cgroup=" + strings.TrimSpace(string(cgroup)) + "\n")

	status, err := os.ReadFile(probeStatusFile)
	if err != nil {
		writeBestEffort(stderr, "ze-sh: confinement: read status: "+err.Error()+"\n")
		return 1
	}
	capEff := ""
	capBnd := ""
	nnp := ""
	seccomp := ""
	for line := range strings.SplitSeq(string(status), "\n") {
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		trimmed := strings.TrimSpace(value)
		switch key {
		case "CapEff":
			capEff = trimmed
		case "CapBnd":
			capBnd = trimmed
		case "NoNewPrivs":
			nnp = trimmed
		case "Seccomp":
			seccomp = trimmed
		}
	}
	out.WriteString("caps=" + capEff + "\n")
	out.WriteString("cap-effective=" + capEff + "\n")
	out.WriteString("cap-bounding=" + capBnd + "\n")
	out.WriteString("nnp=" + nnp + "\n")
	out.WriteString("seccomp=" + seccomp + "\n")
	out.WriteString("unshare=" + errnoLabel(callAnswer(syscall.SYS_UNSHARE)) + "\n")
	out.WriteString("syscall470=" + errnoLabel(callAnswer(callAboveTheProfile)) + "\n")

	if cwd, err := os.Getwd(); err == nil {
		out.WriteString("cwd=" + cwd + "\n")
	}
	for _, ns := range namespaces {
		link, err := os.Readlink("/proc/self/ns/" + ns)
		if err != nil {
			continue
		}
		out.WriteString("ns-" + ns + "=" + link + "\n")
	}
	writeBestEffort(stdout, out.String())
	return 0
}

func errnoLabel(errno syscall.Errno) string {
	if errno == syscall.EPERM {
		return "EPERM"
	}
	if errno == syscall.ENOSYS {
		return "ENOSYS"
	}
	return formatUint(uint64(errno))
}

func shellSleep(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: sleep <ms>\n")
		return 2
	}
	ms, err := strconv.Atoi(args[0])
	if err != nil {
		writeBestEffort(stderr, "ze-sh: sleep: invalid milliseconds: "+args[0]+"\n")
		return 2
	}
	if ms < 0 {
		writeBestEffort(stderr, "ze-sh: sleep: milliseconds must be 0.."+strconv.Itoa(probeSleepMaxMs)+"\n")
		return 2
	}
	if ms > probeSleepMaxMs {
		writeBestEffort(stderr, "ze-sh: sleep: milliseconds must be 0.."+strconv.Itoa(probeSleepMaxMs)+"\n")
		return 2
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
	return 0
}

func shellCat(stdin io.Reader, stdout, stderr io.Writer) int {
	if _, err := io.Copy(stdout, stdin); err != nil {
		writeBestEffort(stderr, "ze-sh: cat: "+err.Error()+"\n")
		return 1
	}
	return 0
}

func shellFlood(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: flood <lines>\n")
		return 2
	}
	count, err := strconv.Atoi(args[0])
	if err != nil {
		writeBestEffort(stderr, "ze-sh: flood: invalid line count: "+args[0]+"\n")
		return 2
	}
	if count < 0 {
		writeBestEffort(stderr, "ze-sh: flood: line count must be 0.."+strconv.Itoa(probeFloodMaxLines)+"\n")
		return 2
	}
	if count > probeFloodMaxLines {
		writeBestEffort(stderr, "ze-sh: flood: line count must be 0.."+strconv.Itoa(probeFloodMaxLines)+"\n")
		return 2
	}
	writer := bufio.NewWriterSize(stdout, 32*1024)
	var line [probeFloodLineSize]byte
	for i := range line {
		line[i] = 'x'
	}
	line[probeFloodLineSize-1] = '\n'
	for i := range count {
		num := strconv.Itoa(i)
		if len(num) < probeFloodLineSize-2 {
			copy(line[:], num)
			line[len(num)] = ':'
		}
		if _, err := writer.Write(line[:]); err != nil {
			writeBestEffort(stderr, "ze-sh: flood: "+err.Error()+"\n")
			return 1
		}
		if len(num) < probeFloodLineSize-2 {
			for j := range len(num) + 1 {
				line[j] = 'x'
			}
		}
	}
	if err := writer.Flush(); err != nil {
		writeBestEffort(stderr, "ze-sh: flood: "+err.Error()+"\n")
		return 1
	}
	return 0
}

func shellCheckFDs(stdout, stderr io.Writer) int {
	dir, err := os.Open(probeProcSelfFD)
	if err != nil {
		writeBestEffort(stderr, "ze-sh: check-fds: "+err.Error()+"\n")
		return 1
	}
	defer dir.Close() //nolint:errcheck // read-only directory listing

	dirFD := strconv.Itoa(int(dir.Fd()))
	names, err := dir.Readdirnames(-1)
	if err != nil {
		writeBestEffort(stderr, "ze-sh: check-fds: "+err.Error()+"\n")
		return 1
	}
	leaked := 0
	for _, name := range names {
		if name == dirFD {
			continue
		}
		num, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		if num < 3 {
			continue
		}
		target, err := os.Readlink(filepath.Join(probeProcSelfFD, name))
		if err != nil {
			continue
		}
		if fdAllowed(name, target) {
			continue
		}
		writeBestEffort(stdout, "leaked-fd="+name+" target="+target+"\n")
		leaked++
	}
	if leaked > 0 {
		writeBestEffort(stderr, "ze-sh: check-fds: "+strconv.Itoa(leaked)+" unexpected open descriptor(s)\n")
		return 1
	}
	writeBestEffort(stdout, "check-fds=ok\n")
	return 0
}

func shellPoisonPts(stdout io.Writer) int {
	removeErr := os.Remove(probePtsMuxPath)
	if removeErr != nil {
		writeBestEffort(stdout, "poison-pts=remove-failed:"+removeErr.Error()+"\n")
	} else {
		writeBestEffort(stdout, "poison-pts=removed\n")
	}
	if err := os.Symlink(probePtsLinkTarget, probePtsMuxPath); err != nil {
		writeBestEffort(stdout, "poison-pts=symlink-failed:"+err.Error()+"\n")
		return 1
	}
	writeBestEffort(stdout, "poison-pts=symlinked:"+probePtsLinkTarget+"\n")
	return 0
}

// shellIgnoreHup ignores SIGHUP, prints its pid, and loops forever until killed
// so orphan-doctor tests can observe a surviving session process.
func shellIgnoreHup(stdout io.Writer) {
	signal.Ignore(syscall.SIGHUP)
	writeBestEffort(stdout, "ignoring-hup pid="+strconv.Itoa(os.Getpid())+"\n")
	// Intentional infinite loop: ends only when the test or daemon kills the process.
	for {
		time.Sleep(probeIgnoreHupWait)
	}
}

func shellExit(args []string, stderr io.Writer) (int, bool) {
	if len(args) == 0 {
		return 0, true
	}
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: exit <code>\n")
		return 2, false
	}
	code, err := strconv.Atoi(args[0])
	if err != nil {
		writeBestEffort(stderr, "ze-sh: exit: invalid status: "+args[0]+"\n")
		return 2, false
	}
	if code < 0 {
		writeBestEffort(stderr, "ze-sh: exit: status must be 0..255\n")
		return 2, false
	}
	if code > 255 {
		writeBestEffort(stderr, "ze-sh: exit: status must be 0..255\n")
		return 2, false
	}
	return code, true
}

func shellHealthFile(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: health-file <path>\n")
		return 2
	}
	_, err := os.Stat(args[0])
	if err == nil {
		writeBestEffort(stdout, "health=ok\n")
		return 0
	}
	if errors.Is(err, os.ErrNotExist) {
		writeBestEffort(stdout, "health=missing\n")
		return 1
	}
	writeBestEffort(stderr, "ze-sh: health-file: "+err.Error()+"\n")
	return 1
}

func shellTouch(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: touch <path>\n")
		return 2
	}
	file, err := os.OpenFile(args[0], os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // test fixture mini-shell creates the path named by the test
	if err != nil {
		writeBestEffort(stderr, "ze-sh: touch: "+err.Error()+"\n")
		return 1
	}
	if err := file.Close(); err != nil {
		writeBestEffort(stderr, "ze-sh: touch: "+err.Error()+"\n")
		return 1
	}
	return 0
}

func shellRm(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: rm <path>\n")
		return 2
	}
	err := os.Remove(args[0])
	if err == nil {
		return 0
	}
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	writeBestEffort(stderr, "ze-sh: rm: "+err.Error()+"\n")
	return 1
}

func shellHealthNoisy(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: health-noisy <exit-code>\n")
		return 2
	}
	code, err := strconv.Atoi(args[0])
	if err != nil {
		writeBestEffort(stderr, "ze-sh: health-noisy: invalid exit code: "+args[0]+"\n")
		return 2
	}
	if code < 0 {
		writeBestEffort(stderr, "ze-sh: health-noisy: exit code must be 0..255\n")
		return 2
	}
	if code > 255 {
		writeBestEffort(stderr, "ze-sh: health-noisy: exit code must be 0..255\n")
		return 2
	}
	if _, err := stdout.Write(buildNoisyPayload("stdout", 'a')); err != nil {
		writeBestEffort(stderr, "ze-sh: health-noisy: stdout: "+err.Error()+"\n")
		return 1
	}
	if _, err := stderr.Write(buildNoisyPayload("stderr", 'b')); err != nil {
		return 1
	}
	return code
}

func buildNoisyPayload(stream string, fill byte) []byte {
	buf := make([]byte, probeNoisyBytes)
	n := copy(buf, probeNoisyAnsiPrefix)
	n += copy(buf[n:], stream)
	n += copy(buf[n:], probeNoisyAnsiReset)
	buf[n] = probeBadUTF8Byte
	n++
	buf[n] = ' '
	n++
	for i := n; i < probeNoisyBytes-1; i++ {
		buf[i] = fill
	}
	buf[probeNoisyBytes-1] = '\n'
	return buf
}

// shellHealthHangGrandchild spawns a detached session child that inherits
// stdout and stderr while sleeping ms milliseconds, then sleeps ms itself so a
// probe timeout exercises both -pgid termination and bounded pipe draining.
func shellHealthHangGrandchild(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		writeBestEffort(stderr, "ze-sh: usage: health-hang-grandchild <ms>\n")
		return 2
	}
	ms, err := strconv.Atoi(args[0])
	if err != nil {
		writeBestEffort(stderr, "ze-sh: health-hang-grandchild: invalid milliseconds: "+args[0]+"\n")
		return 2
	}
	if ms < 0 {
		writeBestEffort(stderr, "ze-sh: health-hang-grandchild: milliseconds must be 0.."+strconv.Itoa(probeSleepMaxMs)+"\n")
		return 2
	}
	if ms > probeSleepMaxMs {
		writeBestEffort(stderr, "ze-sh: health-hang-grandchild: milliseconds must be 0.."+strconv.Itoa(probeSleepMaxMs)+"\n")
		return 2
	}
	// Dispatch via shell-run because /proc/self/exe does not carry basename "sh".
	cmd := exec.CommandContext(context.Background(), probeSelfExe, "shell-run", "sleep", strconv.Itoa(ms)) // #nosec G204 G702 -- self-exec of the fixture probe inside its container
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		writeBestEffort(stderr, "ze-sh: health-hang-grandchild: start child: "+err.Error()+"\n")
		return 1
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
	if err := cmd.Wait(); err != nil {
		writeBestEffort(stderr, "ze-sh: health-hang-grandchild: wait child: "+err.Error()+"\n")
		return 1
	}
	return 0
}
