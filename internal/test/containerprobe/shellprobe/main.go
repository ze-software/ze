//go:build linux

// Design: docs/architecture/container/runtime.md -- Entering a running container (entry design A1)
// Related: ../../../plugins/container/config_grants.go -- defaultCapabilities bitmask mirrored in Case 8a/8b
// Related: ../main.go -- sibling standalone container probe binary
//
// Command shellprobe validates the Linux kernel assumptions behind Ze's pure-Go
// container shell entry design (A-1 through A-8) before any product code is
// written. It runs as root on the target Linux kernel with CGO_ENABLED=0, uses
// only the Go standard library, golang.org/x/sys/unix and Ze's crashlog.Exec
// (which every execve in Ze goes through), and re-executes only /proc/self/exe
// with helper subcommands.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/crashlog"
)

// The identifiers of the probes whose results are reported in more than one
// place.
const (
	probeA2 = "A-2"
	probeA3 = "A-3"
	probeA4 = "A-4"
)

const (
	selfExePath       = "/proc/self/exe"
	cgroupRootDir     = "/sys/fs/cgroup"
	cgroupSelfFile    = "/proc/self/cgroup"
	capLastCapFile    = "/proc/sys/kernel/cap_last_cap"
	procRootDir       = "/proc"
	procSelfTaskDir   = "/proc/self/task"
	nsNet             = "net"
	nsIPC             = "ipc"
	nsUTS             = "uts"
	nsPID             = "pid"
	nsPIDForChildren  = "pid_for_children"
	nsCgroup          = "cgroup"
	nsMnt             = "mnt"
	markerFileName    = "marker"
	threadLeakLoops   = 50
	workerThreadCount = 4
	reapWaitDuration  = 100 * time.Millisecond
	cleanupPollLimit  = 40
	cleanupPollDelay  = 25 * time.Millisecond
	labelNotRun       = "not run"
	labelStdinPipe    = "stdin pipe"
	labelStdoutPipe   = "stdout pipe"
	hexDigits         = "0123456789abcdef"

	cmdAll              = "all"
	cmdTargetHold       = "target-hold"
	cmdReportSelf       = "report-self"
	cmdChildMntns       = "child-mntns"
	cmdPtraceTarget     = "ptrace-target"
	cmdPtraceTracer     = "ptrace-tracer"
	cmdPtraceTargetExec = "ptrace-target-exec"
	cmdPrintDumpable    = "print-dumpable"

	tracerModeDrop = "drop"
	tracerModeKeep = "keep"
)

const joinNSFlags = unix.CLONE_NEWNET |
	unix.CLONE_NEWIPC |
	unix.CLONE_NEWUTS |
	unix.CLONE_NEWCGROUP |
	unix.CLONE_NEWPID

type capEntry struct {
	name string
	num  uint
}

// defaultContainerCaps mirrors the exact fourteen capabilities granted to a
// Ze container by default in internal/plugins/container/config_grants.go.
var defaultContainerCaps = []capEntry{
	{name: "CAP_AUDIT_WRITE", num: unix.CAP_AUDIT_WRITE},
	{name: "CAP_CHOWN", num: unix.CAP_CHOWN},
	{name: "CAP_DAC_OVERRIDE", num: unix.CAP_DAC_OVERRIDE},
	{name: "CAP_FOWNER", num: unix.CAP_FOWNER},
	{name: "CAP_FSETID", num: unix.CAP_FSETID},
	{name: "CAP_KILL", num: unix.CAP_KILL},
	{name: "CAP_MKNOD", num: unix.CAP_MKNOD},
	{name: "CAP_NET_BIND_SERVICE", num: unix.CAP_NET_BIND_SERVICE},
	{name: "CAP_NET_RAW", num: unix.CAP_NET_RAW},
	{name: "CAP_SETFCAP", num: unix.CAP_SETFCAP},
	{name: "CAP_SETGID", num: unix.CAP_SETGID},
	{name: "CAP_SETPCAP", num: unix.CAP_SETPCAP},
	{name: "CAP_SETUID", num: unix.CAP_SETUID},
	{name: "CAP_SYS_CHROOT", num: unix.CAP_SYS_CHROOT},
}

var joinNSOrder = []string{nsIPC, nsUTS, nsNet, nsCgroup, nsPID}

type nsSet struct {
	Net            string `json:"net"`
	IPC            string `json:"ipc"`
	UTS            string `json:"uts"`
	PID            string `json:"pidns"`
	PIDForChildren string `json:"pidForChildren,omitempty"`
	Cgroup         string `json:"cgroupns"`
	Mnt            string `json:"mntns"`
}

type targetInfo struct {
	PID        int    `json:"pid"`
	NS         nsSet  `json:"ns"`
	CgroupPath string `json:"cgroupPath"`
	MarkerPath string `json:"markerPath"`
}

type selfReport struct {
	PID        int    `json:"pid"`
	NS         nsSet  `json:"ns"`
	CgroupPath string `json:"cgroupPath"`
}

type mntnsReport struct {
	BeforeMntNS string `json:"beforeMntNS"`
	AfterMntNS  string `json:"afterMntNS"`
	MarkerRead  string `json:"markerRead"`
	MarkerErr   string `json:"markerErr,omitempty"`
	GetcwdOK    bool   `json:"getcwdOK"`
	GetcwdPath  string `json:"getcwdPath,omitempty"`
	GetcwdErr   string `json:"getcwdErr,omitempty"`
	ReadDirOK   bool   `json:"readDirOK"`
	ReadDirErr  string `json:"readDirErr,omitempty"`
	ThreadCount int    `json:"threadCount"`
	UnshareErr  string `json:"unshareErr,omitempty"`
	SetnsErr    string `json:"setnsErr,omitempty"`
}

type ptraceTargetInfo struct {
	NSPID    int `json:"nsPid"`
	Dumpable int `json:"dumpable"`
}

type ptraceTracerReport struct {
	Attached       bool   `json:"attached"`
	AttachErrno    int    `json:"attachErrno"`
	AttachErr      string `json:"attachErr,omitempty"`
	WaitErr        string `json:"waitErr,omitempty"`
	WaitStopped    bool   `json:"waitStopped"`
	DetachErr      string `json:"detachErr,omitempty"`
	EffectiveHex   string `json:"effectiveHex"`
	PermittedHex   string `json:"permittedHex"`
	InheritableHex string `json:"inheritableHex"`
	BsetHasPtrace  bool   `json:"bsetHasPtrace"`
	SetupErr       string `json:"setupErr,omitempty"`
}

type dumpReport struct {
	Dumpable int `json:"dumpable"`
}

type probeResult struct {
	id     string
	label  string
	pass   bool
	detail string
}

type targetHandle struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	info      targetInfo
	cgroupDir string
	tempDir   string
	cgfd      int
	pidfd     int
	usedCGFD  bool
}

type joinEnv struct {
	pidfd       int
	targetPID   int
	cgfd        int
	useCGFD     bool
	atomicWorks bool
}

type startResult struct {
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     io.ReadCloser
	atomicErr  error
	usedAtomic bool
	joinErr    error
	startErr   error
}

type summaryState struct {
	a1  probeResult
	a2  probeResult
	a3  probeResult
	a4  probeResult
	a5  probeResult
	a7  probeResult
	a8  probeResult
	a8d string
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	sub := cmdAll
	if len(args) > 0 {
		sub = args[0]
	}

	switch sub {
	case cmdAll:
		return runAllProbes()
	case cmdTargetHold:
		return runTargetHold(args[1:])
	case cmdReportSelf:
		return runReportSelf()
	case cmdChildMntns:
		return runChildMntns(args[1:])
	case cmdPtraceTarget:
		return runPtraceTarget(args[1:])
	case cmdPtraceTracer:
		return runPtraceTracer(args[1:])
	case cmdPtraceTargetExec:
		return runPtraceTargetExec()
	case cmdPrintDumpable:
		return runPrintDumpable()
	default:
		writeErrLine("shellprobe: unknown subcommand: " + sub)
		return 2
	}
}

func runAllProbes() int {
	if os.Geteuid() != 0 {
		writeErrLine("shellprobe: must run as root (effective UID is " + strconv.Itoa(os.Geteuid()) + ")")
		return 1
	}

	s := summaryState{
		a1:  probeResult{id: "A-1", label: "multithreaded join net/ipc/uts/cgroup/pid", detail: labelNotRun},
		a2:  probeResult{id: probeA2, label: "single pidfd setns call", detail: labelNotRun},
		a3:  probeResult{id: probeA3, label: "child inherits locked thread ns", detail: labelNotRun},
		a4:  probeResult{id: probeA4, label: "no daemon thread leaks ns after 50 joins", detail: labelNotRun},
		a5:  probeResult{id: "A-5", label: "multithreaded CLONE_FS+mntns join", detail: labelNotRun},
		a7:  probeResult{id: "A-7", label: "UseCgroupFD with locked thread join", detail: labelNotRun},
		a8:  probeResult{id: "A-8", label: "default caps cannot ptrace full-cap target", detail: labelNotRun},
		a8d: "unknown",
	}

	target, err := startTarget()
	if err != nil {
		writeErrLine("shellprobe: target setup failed: " + err.Error())
		printSummary(&s)
		return 1
	}
	defer cleanupTarget(target)

	env := joinEnv{
		pidfd:     target.pidfd,
		targetPID: target.cmd.Process.Pid,
		cgfd:      target.cgfd,
		useCGFD:   true,
	}

	writeLine("target started: hostPid=" + strconv.Itoa(target.cmd.Process.Pid) +
		" nsPid=" + strconv.Itoa(target.info.PID) +
		" cgroup=" + target.cgroupDir +
		" setupUseCgroupFD=" + strconv.FormatBool(target.usedCGFD) +
		" targetCgroup=" + target.info.CgroupPath)

	env.atomicWorks = runProbeJoin(&env, &target.info, &s)
	runProbeThreadLeak(&env, &target.info, &s)
	runProbeMntns(target, &s)
	runProbePtrace(&env, &s)

	printSummary(&s)
	if !allProbesPassed(&s) {
		return 1
	}
	return 0
}

func allProbesPassed(s *summaryState) bool {
	if !s.a1.pass {
		return false
	}
	if !s.a2.pass {
		return false
	}
	if !s.a3.pass {
		return false
	}
	if !s.a4.pass {
		return false
	}
	if !s.a5.pass {
		return false
	}
	if !s.a7.pass {
		return false
	}
	return s.a8.pass
}

func printSummary(s *summaryState) {
	writeLine("")
	writeLine("=== SHELLPROBE SUMMARY ===")
	printProbeLine(&s.a1)
	printProbeLine(&s.a2)
	printProbeLine(&s.a3)
	printProbeLine(&s.a4)
	printProbeLine(&s.a5)
	printProbeLine(&s.a7)
	printProbeLine(&s.a8)
	writeLine("A-8d (PR_GET_DUMPABLE after PR_SET_DUMPABLE=0 + exec): " + s.a8d)
}

func printProbeLine(r *probeResult) {
	verdict := "FAIL"
	if r.pass {
		verdict = "PASS"
	}
	writeLine(r.id + " (" + r.label + "): " + verdict + " (" + r.detail + ")")
}

func startTarget() (*targetHandle, error) {
	cgDir := filepath.Join(cgroupRootDir, "ze-shellprobe-"+strconv.Itoa(os.Getpid()))
	if err := os.Mkdir(cgDir, 0o750); err != nil {
		return nil, fmt.Errorf("create cgroup leaf %s: %w", cgDir, err)
	}

	tempDir, err := os.MkdirTemp("", "ze-shellprobe-*")
	if err != nil {
		removeCgroupWithRetry(cgDir)
		return nil, fmt.Errorf("create temp dir: %w", err)
	}

	markerDir := filepath.Join(tempDir, "priv")
	if mkErr := os.Mkdir(markerDir, 0o700); mkErr != nil {
		removeDirLog(tempDir)
		removeCgroupWithRetry(cgDir)
		return nil, fmt.Errorf("create marker dir: %w", mkErr)
	}

	cgfd, err := unix.Open(cgDir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		removeDirLog(tempDir)
		removeCgroupWithRetry(cgDir)
		return nil, fmt.Errorf("open cgroup dir %s: %w", cgDir, err)
	}

	markerVal, err := makeMarkerValue()
	if err != nil {
		closeFDLog(cgfd, "cgroup fd")
		removeDirLog(tempDir)
		removeCgroupWithRetry(cgDir)
		return nil, fmt.Errorf("generate marker value: %w", err)
	}

	cmd, stdin, stdout, usedCGFD, startErr := launchTargetProcess(cgDir, cgfd, markerDir, markerVal)
	if startErr != nil {
		closeFDLog(cgfd, "cgroup fd")
		removeDirLog(tempDir)
		removeCgroupWithRetry(cgDir)
		return nil, startErr
	}

	info, readErr := readJSONLine[targetInfo](stdout)
	if readErr != nil {
		closeAndReap(cmd, stdin)
		closeFDLog(cgfd, "cgroup fd")
		removeDirLog(tempDir)
		removeCgroupWithRetry(cgDir)
		return nil, fmt.Errorf("read target-hold info: %w", readErr)
	}

	pidfd, err := unix.PidfdOpen(cmd.Process.Pid, 0)
	if err != nil {
		closeAndReap(cmd, stdin)
		closeFDLog(cgfd, "cgroup fd")
		removeDirLog(tempDir)
		removeCgroupWithRetry(cgDir)
		return nil, fmt.Errorf("pidfd_open(%d): %w", cmd.Process.Pid, err)
	}

	return &targetHandle{
		cmd:       cmd,
		stdin:     stdin,
		info:      info,
		cgroupDir: cgDir,
		tempDir:   tempDir,
		cgfd:      cgfd,
		pidfd:     pidfd,
		usedCGFD:  usedCGFD,
	}, nil
}

func makeMarkerValue() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "probe-" + strconv.Itoa(os.Getpid()) + "-" + hex.EncodeToString(raw[:]), nil
}

func launchTargetProcess(cgDir string, cgfd int, markerDir, markerVal string) (*exec.Cmd, io.WriteCloser, io.ReadCloser, bool, error) {
	cloneFlags := uintptr(
		unix.CLONE_NEWPID |
			unix.CLONE_NEWNET |
			unix.CLONE_NEWIPC |
			unix.CLONE_NEWUTS |
			unix.CLONE_NEWNS |
			unix.CLONE_NEWCGROUP,
	)

	cmd, stdin, stdout, err := startWithAttrs(
		&syscall.SysProcAttr{
			Cloneflags:  cloneFlags,
			UseCgroupFD: true,
			CgroupFD:    cgfd,
		},
		cmdTargetHold, markerDir, markerVal,
	)
	if err == nil {
		writeLine("target-hold spawned with UseCgroupFD=true")
		return cmd, stdin, stdout, true, nil
	}

	writeLine("target-hold UseCgroupFD=true failed (" + err.Error() + "); falling back to cgroup.procs")
	cmd, stdin, stdout, fbErr := startWithAttrs(
		&syscall.SysProcAttr{Cloneflags: cloneFlags},
		cmdTargetHold, markerDir, markerVal,
	)
	if fbErr != nil {
		return nil, nil, nil, false, fmt.Errorf("spawn target-hold fallback: %w", fbErr)
	}
	procsPath := filepath.Join(cgDir, "cgroup.procs")
	if wErr := os.WriteFile(procsPath, []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o600); wErr != nil {
		closeAndReap(cmd, stdin)
		return nil, nil, nil, false, fmt.Errorf("write %s: %w", procsPath, wErr)
	}
	writeLine("target-hold attached via cgroup.procs")
	return cmd, stdin, stdout, false, nil
}

func startWithAttrs(attr *syscall.SysProcAttr, args ...string) (*exec.Cmd, io.WriteCloser, io.ReadCloser, error) {
	cmd := exec.CommandContext(context.Background(), selfExePath, args...) //nolint:gosec // G204: re-executes this probe from /proc/self/exe with its own helper subcommand
	cmd.SysProcAttr = attr
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%s: %w", labelStdinPipe, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		closeCloserLog(stdin, labelStdinPipe)
		return nil, nil, nil, fmt.Errorf("%s: %w", labelStdoutPipe, err)
	}
	if sErr := cmd.Start(); sErr != nil {
		closeCloserLog(stdin, labelStdinPipe)
		closeCloserLog(stdout, labelStdoutPipe)
		return nil, nil, nil, sErr
	}
	return cmd, stdin, stdout, nil
}

func cleanupTarget(t *targetHandle) {
	closeAndReap(t.cmd, t.stdin)
	closeFDLog(t.pidfd, "pidfd")
	closeFDLog(t.cgfd, "cgroup fd")
	removeCgroupWithRetry(t.cgroupDir)
	removeDirLog(t.tempDir)
}

func closeAndReap(cmd *exec.Cmd, stdin io.WriteCloser) {
	if stdin != nil {
		closeCloserLog(stdin, "child stdin")
	}
	if cmd == nil {
		return
	}
	if cmd.Process == nil {
		return
	}
	waitDone := make(chan error, 1)
	go waitForChild(cmd, waitDone)
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-waitDone: //nolint:errcheck // The child ended on its closed stdin; this teardown judges no exit status.
	case <-timer.C:
		if err := cmd.Process.Kill(); err != nil {
			if !errors.Is(err, os.ErrProcessDone) {
				writeErrLine("shellprobe: kill child failed: " + err.Error())
			}
		}
		<-waitDone //nolint:errcheck // The kill above ended the child, so its status says only that.
	}
}

func waitForChild(cmd *exec.Cmd, done chan<- error) {
	done <- cmd.Wait()
}

func removeCgroupWithRetry(cgDir string) {
	var lastErr error
	for range cleanupPollLimit {
		err := os.Remove(cgDir)
		if err == nil {
			return
		}
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		lastErr = err
		time.Sleep(cleanupPollDelay)
	}
	if lastErr != nil {
		writeErrLine("shellprobe: remove cgroup " + cgDir + ": " + lastErr.Error())
	}
}

func removeDirLog(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		writeErrLine("shellprobe: remove dir " + dir + ": " + err.Error())
	}
}

func closeFDLog(fd int, label string) {
	if fd < 0 {
		return
	}
	if err := unix.Close(fd); err != nil {
		writeErrLine("shellprobe: close " + label + ": " + err.Error())
	}
}

func closeCloserLog(c io.Closer, label string) {
	if c == nil {
		return
	}
	if err := c.Close(); err != nil {
		writeErrLine("shellprobe: close " + label + ": " + err.Error())
	}
}

func runTargetHold(args []string) int {
	if len(args) != 2 {
		writeErrLine("target-hold: expected <markerDir> <markerValue>")
		return 2
	}
	markerDir := args[0]
	markerVal := args[1]

	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		writeErrLine("target-hold: make / private: " + err.Error())
		return 1
	}
	if err := unix.Mount("tmpfs", markerDir, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "size=1m"); err != nil {
		writeErrLine("target-hold: mount tmpfs at " + markerDir + ": " + err.Error())
		return 1
	}
	markerPath := filepath.Join(markerDir, markerFileName)
	if err := os.WriteFile(markerPath, []byte(markerVal+"\n"), 0o600); err != nil {
		writeErrLine("target-hold: write marker: " + err.Error())
		return 1
	}

	ns, err := readProcNS("/proc/self/ns", false)
	if err != nil {
		writeErrLine("target-hold: read namespaces: " + err.Error())
		return 1
	}
	cgPath, err := readCgroupPath()
	if err != nil {
		writeErrLine("target-hold: read cgroup: " + err.Error())
		return 1
	}

	info := targetInfo{
		PID:        os.Getpid(),
		NS:         ns,
		CgroupPath: cgPath,
		MarkerPath: markerPath,
	}
	if err := writeJSONLine(os.Stdout, info); err != nil {
		writeErrLine("target-hold: write info: " + err.Error())
		return 1
	}

	// Hold namespaces and private tmpfs open until the parent closes stdin.
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		writeErrLine("target-hold: read stdin: " + err.Error())
		return 1
	}
	return 0
}

func runReportSelf() int {
	ns, err := readProcNS("/proc/self/ns", false)
	if err != nil {
		writeErrLine("report-self: read namespaces: " + err.Error())
		return 1
	}
	cgPath, err := readCgroupPath()
	if err != nil {
		writeErrLine("report-self: read cgroup: " + err.Error())
		return 1
	}
	rep := selfReport{
		PID:        os.Getpid(),
		NS:         ns,
		CgroupPath: cgPath,
	}
	if err := writeJSONLine(os.Stdout, rep); err != nil {
		writeErrLine("report-self: write report: " + err.Error())
		return 1
	}
	return 0
}

func runProbeJoin(env *joinEnv, target *targetInfo, s *summaryState) bool {
	res := spawnInTarget(env, true, cmdReportSelf)
	atomicOK := false
	if res.atomicErr == nil {
		atomicOK = res.usedAtomic
	}
	if atomicOK {
		s.a2 = probeResult{
			id:     probeA2,
			label:  s.a2.label,
			pass:   true,
			detail: "single unix.Setns(pidfd, CLONE_NEWNET|CLONE_NEWIPC|CLONE_NEWUTS|CLONE_NEWCGROUP|CLONE_NEWPID) returned nil",
		}
	} else {
		detail := "atomic setns not attempted"
		if res.atomicErr != nil {
			detail = "err=" + res.atomicErr.Error()
		}
		writeLine("A-2 atomic pidfd setns failed: " + detail)
		s.a2 = probeResult{
			id:     probeA2,
			label:  s.a2.label,
			pass:   false,
			detail: detail,
		}
	}

	if res.joinErr != nil {
		s.a1.detail = "join failed: " + res.joinErr.Error()
		s.a3.detail = "join failed: " + res.joinErr.Error()
		s.a7.detail = "join failed: " + res.joinErr.Error()
		return atomicOK
	}
	if res.startErr != nil {
		s.a1.detail = "spawn report-self failed: " + res.startErr.Error()
		s.a3.detail = "spawn report-self failed: " + res.startErr.Error()
		s.a7.detail = "spawn report-self with UseCgroupFD=true failed: " + res.startErr.Error()
		return atomicOK
	}

	var hostCgroup string
	var hostCgroupErr error
	if res.cmd.Process != nil {
		cgBytes, err := os.ReadFile(filepath.Join(procRootDir, strconv.Itoa(res.cmd.Process.Pid), "cgroup"))
		hostCgroupErr = err
		if err == nil {
			hostCgroup = strings.TrimSpace(string(cgBytes))
		}
	}
	rep, readErr := readJSONLine[selfReport](res.stdout)
	waitErr := res.cmd.Wait()
	if readErr != nil {
		s.a1.detail = "read report-self: " + readErr.Error()
		s.a3.detail = "read report-self: " + readErr.Error()
		s.a7.detail = "read report-self: " + readErr.Error()
		return atomicOK
	}
	if waitErr != nil {
		s.a1.detail = "report-self exited with error: " + waitErr.Error()
		s.a3.detail = "report-self exited with error: " + waitErr.Error()
		s.a7.detail = "report-self exited with error: " + waitErr.Error()
		return atomicOK
	}

	writeLine("probe-join child: pid=" + strconv.Itoa(rep.PID) +
		" cgroup=" + rep.CgroupPath +
		" pidns=" + rep.NS.PID)

	pidnsOK := false
	if rep.NS.PID == target.NS.PID {
		pidnsOK = rep.PID >= 2
	}
	s.a1 = probeResult{
		id:     "A-1",
		label:  s.a1.label,
		pass:   pidnsOK,
		detail: "childPid=" + strconv.Itoa(rep.PID) + " childPidNS=" + rep.NS.PID + " targetPidNS=" + target.NS.PID,
	}

	nsMismatches := compareNamespaces(&rep.NS, &target.NS)
	if len(nsMismatches) == 0 {
		s.a3 = probeResult{
			id:     probeA3,
			label:  s.a3.label,
			pass:   true,
			detail: "all 5 joined namespaces (net/ipc/uts/pidns/cgroupns) match target",
		}
	} else {
		s.a3 = probeResult{
			id:     probeA3,
			label:  s.a3.label,
			pass:   false,
			detail: "mismatches: " + strings.Join(nsMismatches, ", "),
		}
	}

	cgOK := false
	if rep.CgroupPath == target.CgroupPath && hostCgroupErr == nil {
		cgOK = strings.Contains(hostCgroup, "ze-shellprobe-")
	}
	detail := "UseCgroupFD=true childCgroup=" + rep.CgroupPath + " targetCgroup=" + target.CgroupPath + " hostCgroup=" + hostCgroup
	if hostCgroupErr != nil {
		detail += " hostCgroupErr=" + hostCgroupErr.Error()
	}
	s.a7 = probeResult{
		id:     "A-7",
		label:  s.a7.label,
		pass:   cgOK,
		detail: detail,
	}
	return atomicOK
}

// spawnInTarget starts /proc/self/exe with args from a dedicated goroutine
// that locks its OS thread, joins the target namespaces, starts the child, and
// returns without unlocking so the Go runtime destroys the tainted OS thread.
func spawnInTarget(env *joinEnv, tryAtomic bool, args ...string) startResult {
	ch := make(chan startResult, 1)
	go spawnLockedAndStart(env, tryAtomic, args, ch)
	return <-ch
}

func spawnLockedAndStart(env *joinEnv, tryAtomic bool, args []string, ch chan<- startResult) {
	// Intentional: never unlock this OS thread after setns so Go destroys it on return.
	runtime.LockOSThread()
	if unix.Gettid() == os.Getpid() {
		// m0 (the thread-group leader) cannot be destroyed by Go's mexit() on
		// Linux. Hold m0 locked without touching its namespaces so the inner
		// goroutine runs on a non-m0 thread, then unlock clean m0.
		innerCh := make(chan startResult, 1)
		go spawnLockedAndStart(env, tryAtomic, args, innerCh)
		res := <-innerCh
		runtime.UnlockOSThread()
		ch <- res
		return
	}

	var res startResult
	switch {
	case tryAtomic:
		err := unix.Setns(env.pidfd, joinNSFlags)
		res.atomicErr = err
		if err == nil {
			res.usedAtomic = true
		} else {
			res.joinErr = joinPerNS(env.targetPID)
		}
	case env.atomicWorks:
		err := unix.Setns(env.pidfd, joinNSFlags)
		res.atomicErr = err
		if err == nil {
			res.usedAtomic = true
		} else {
			res.joinErr = err
		}
	default:
		res.joinErr = joinPerNS(env.targetPID)
	}

	if res.joinErr != nil {
		ch <- res
		return
	}

	attr := &syscall.SysProcAttr{}
	if env.useCGFD {
		attr.UseCgroupFD = true
		attr.CgroupFD = env.cgfd
	}
	cmd, stdin, stdout, err := startWithAttrs(attr, args...)
	if err != nil {
		res.startErr = err
		ch <- res
		return
	}
	res.cmd = cmd
	res.stdin = stdin
	res.stdout = stdout
	ch <- res
}

func joinPerNS(targetPID int) error {
	fds := make([]int, 0, len(joinNSOrder))
	defer func() {
		for _, fd := range fds {
			closeFDLog(fd, "ns fd")
		}
	}()

	// Open all descriptors before calling setns, mirroring safe join ordering.
	for _, name := range joinNSOrder {
		p := filepath.Join(procRootDir, strconv.Itoa(targetPID), "ns", name)
		fd, err := unix.Open(p, unix.O_RDONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("open %s: %w", p, err)
		}
		fds = append(fds, fd)
	}

	for i, name := range joinNSOrder {
		flag, err := nsFlagForName(name)
		if err != nil {
			return err
		}
		if err := unix.Setns(fds[i], flag); err != nil {
			return fmt.Errorf("setns(%s): %w", name, err)
		}
	}
	return nil
}

func nsFlagForName(name string) (int, error) {
	switch name {
	case nsIPC:
		return unix.CLONE_NEWIPC, nil
	case nsUTS:
		return unix.CLONE_NEWUTS, nil
	case nsNet:
		return unix.CLONE_NEWNET, nil
	case nsCgroup:
		return unix.CLONE_NEWCGROUP, nil
	case nsPID:
		return unix.CLONE_NEWPID, nil
	default:
		return 0, fmt.Errorf("unexpected namespace name: %s", name)
	}
}

func compareNamespaces(got, want *nsSet) []string {
	var mismatches []string
	if got.Net != want.Net {
		mismatches = append(mismatches, "net("+got.Net+"!="+want.Net+")")
	}
	if got.IPC != want.IPC {
		mismatches = append(mismatches, "ipc("+got.IPC+"!="+want.IPC+")")
	}
	if got.UTS != want.UTS {
		mismatches = append(mismatches, "uts("+got.UTS+"!="+want.UTS+")")
	}
	if got.PID != want.PID {
		mismatches = append(mismatches, "pidns("+got.PID+"!="+want.PID+")")
	}
	if got.Cgroup != want.Cgroup {
		mismatches = append(mismatches, "cgroupns("+got.Cgroup+"!="+want.Cgroup+")")
	}
	return mismatches
}

func runProbeThreadLeak(env *joinEnv, target *targetInfo, s *summaryState) {
	origNS, err := readProcNS("/proc/self/ns", true)
	if err != nil {
		s.a4.detail = "read original namespaces: " + err.Error()
		return
	}

	stopWorkers := make(chan struct{})
	var wg sync.WaitGroup
	startSpinnerWorkers(stopWorkers, &wg, workerThreadCount)
	defer func() {
		close(stopWorkers)
		wg.Wait()
	}()

	for i := range threadLeakLoops {
		res := spawnInTarget(env, false, cmdReportSelf)
		if res.joinErr != nil {
			s.a4.detail = "iteration " + strconv.Itoa(i) + " join failed: " + res.joinErr.Error()
			return
		}
		if res.startErr != nil {
			s.a4.detail = "iteration " + strconv.Itoa(i) + " spawn failed: " + res.startErr.Error()
			return
		}
		rep, readErr := readJSONLine[selfReport](res.stdout)
		waitErr := res.cmd.Wait()
		if readErr != nil {
			s.a4.detail = "iteration " + strconv.Itoa(i) + " read report-self: " + readErr.Error()
			return
		}
		if waitErr != nil {
			s.a4.detail = "iteration " + strconv.Itoa(i) + " wait report-self: " + waitErr.Error()
			return
		}
		if rep.NS.PID != target.NS.PID {
			s.a4.detail = "iteration " + strconv.Itoa(i) + " child pidns mismatch: " + rep.NS.PID
			return
		}
	}

	runtime.GC()
	time.Sleep(reapWaitDuration)

	entries, err := os.ReadDir(procSelfTaskDir)
	if err != nil {
		s.a4.detail = "read /proc/self/task: " + err.Error()
		return
	}

	checked := 0
	var leaks []string
	for _, ent := range entries {
		tid := ent.Name()
		nsDir := filepath.Join(procSelfTaskDir, tid, "ns")
		cur, readErr := readProcNS(nsDir, true)
		if readErr != nil {
			if errors.Is(readErr, unix.ENOENT) {
				continue
			}
			if errors.Is(readErr, os.ErrNotExist) {
				continue
			}
			leaks = append(leaks, "tid "+tid+": read error: "+readErr.Error())
			continue
		}
		checked++
		if m := compareTaskNamespaces(&cur, &origNS); len(m) > 0 {
			leaks = append(leaks, "tid "+tid+": "+strings.Join(m, ","))
		}
	}

	if checked == 0 {
		s.a4.detail = "no live threads inspected"
		return
	}
	if len(leaks) > 0 {
		s.a4 = probeResult{
			id:     probeA4,
			label:  s.a4.label,
			pass:   false,
			detail: "checked=" + strconv.Itoa(checked) + " leaks=" + strings.Join(leaks, "; "),
		}
		return
	}
	s.a4 = probeResult{
		id:     probeA4,
		label:  s.a4.label,
		pass:   true,
		detail: "checked=" + strconv.Itoa(checked) + " threads after " + strconv.Itoa(threadLeakLoops) + " joins; all match parent namespaces",
	}
}

func compareTaskNamespaces(got, want *nsSet) []string {
	var mismatches []string
	if got.Net != want.Net {
		mismatches = append(mismatches, nsNet)
	}
	if got.IPC != want.IPC {
		mismatches = append(mismatches, nsIPC)
	}
	if got.UTS != want.UTS {
		mismatches = append(mismatches, nsUTS)
	}
	if got.PIDForChildren != want.PIDForChildren {
		mismatches = append(mismatches, nsPIDForChildren)
	}
	if got.Cgroup != want.Cgroup {
		mismatches = append(mismatches, nsCgroup)
	}
	if got.Mnt != want.Mnt {
		mismatches = append(mismatches, nsMnt)
	}
	return mismatches
}

func startSpinnerWorkers(stop <-chan struct{}, wg *sync.WaitGroup, count int) {
	for range count {
		wg.Add(1)
		go spinnerWorker(stop, wg)
	}
}

func spinnerWorker(stop <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		select {
		case <-stop:
			return
		default:
			runtime.Gosched()
		}
	}
}

func runProbeMntns(target *targetHandle, s *summaryState) {
	markerPath := target.info.MarkerPath
	markerVal, err := readExpectedMarker(target)
	if err != nil {
		s.a5.detail = err.Error()
		return
	}

	if _, hostErr := os.Stat(markerPath); !errors.Is(hostErr, os.ErrNotExist) {
		detail := "marker path unexpectedly visible on host before A-5: " + markerPath
		if hostErr != nil {
			detail = "stat marker path on host before A-5: " + hostErr.Error()
		}
		s.a5.detail = detail
		return
	}

	mntNSPath := filepath.Join(procRootDir, strconv.Itoa(target.cmd.Process.Pid), "ns", nsMnt)
	mntFile, err := os.Open(mntNSPath) //nolint:gosec // G304: the mount namespace of the target this probe started
	if err != nil {
		s.a5.detail = "open " + mntNSPath + ": " + err.Error()
		return
	}
	defer closeCloserLog(mntFile, "target mntns file")

	cmd := exec.CommandContext(context.Background(), selfExePath, cmdChildMntns, markerPath, markerVal, target.info.NS.Mnt) //nolint:gosec // G204: re-executes this probe from /proc/self/exe with its own helper subcommand
	cmd.ExtraFiles = []*os.File{mntFile}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		s.a5.detail = "child-mntns stdout pipe: " + err.Error()
		return
	}
	if sErr := cmd.Start(); sErr != nil {
		closeCloserLog(stdout, "child-mntns stdout")
		s.a5.detail = "start child-mntns: " + sErr.Error()
		return
	}
	rep, readErr := readJSONLine[mntnsReport](stdout)
	waitErr := cmd.Wait()
	if readErr != nil {
		s.a5.detail = "read child-mntns report: " + readErr.Error()
		return
	}
	if waitErr != nil {
		s.a5.detail = "child-mntns exited with error: " + waitErr.Error() + " unshareErr=" + rep.UnshareErr + " setnsErr=" + rep.SetnsErr
		return
	}

	if _, hostAfterErr := os.Stat(markerPath); !errors.Is(hostAfterErr, os.ErrNotExist) {
		s.a5.detail = "marker path became visible on host after A-5"
		return
	}

	moved := rep.BeforeMntNS != rep.AfterMntNS
	matchesTarget := rep.AfterMntNS == target.info.NS.Mnt
	markerOK := false
	if rep.MarkerErr == "" {
		markerOK = rep.MarkerRead == markerVal
	}
	pass := moved
	if !matchesTarget {
		pass = false
	}
	if !markerOK {
		pass = false
	}
	if !rep.GetcwdOK {
		pass = false
	}
	if !rep.ReadDirOK {
		pass = false
	}
	detail := "before=" + rep.BeforeMntNS +
		" after=" + rep.AfterMntNS +
		" target=" + target.info.NS.Mnt +
		" threads=" + strconv.Itoa(rep.ThreadCount) +
		" markerOK=" + strconv.FormatBool(markerOK) +
		" getcwdOK=" + strconv.FormatBool(rep.GetcwdOK) +
		" readDirOK=" + strconv.FormatBool(rep.ReadDirOK)
	if rep.MarkerErr != "" {
		detail += " markerErr=" + rep.MarkerErr
	}
	if rep.GetcwdErr != "" {
		detail += " getcwdErr=" + rep.GetcwdErr
	}
	if rep.ReadDirErr != "" {
		detail += " readDirErr=" + rep.ReadDirErr
	}
	s.a5 = probeResult{
		id:     "A-5",
		label:  s.a5.label,
		pass:   pass,
		detail: detail,
	}
}

func readExpectedMarker(target *targetHandle) (string, error) {
	// Read marker value from target's mount namespace through /proc/<pid>/root
	// so the host never mounts or observes the private tmpfs directly.
	hostView := filepath.Join(procRootDir, strconv.Itoa(target.cmd.Process.Pid), "root", target.info.MarkerPath)
	data, err := os.ReadFile(hostView) //nolint:gosec // G304: the marker inside the target this probe started, read through its /proc root
	if err != nil {
		return "", fmt.Errorf("read expected marker via %s: %w", hostView, err)
	}
	return strings.TrimSpace(string(data)), nil
}

func runChildMntns(args []string) int {
	if len(args) != 3 {
		writeErrLine("child-mntns: expected <markerPath> <markerValue> <targetMntNS>")
		return 2
	}
	markerPath := args[0]

	// Intentional: lock main thread and do not unlock.
	runtime.LockOSThread()

	stopWorkers := make(chan struct{})
	var wg sync.WaitGroup
	startSpinnerWorkers(stopWorkers, &wg, workerThreadCount)
	defer func() {
		close(stopWorkers)
		wg.Wait()
	}()

	// Yield so background workers are scheduled before we unshare/setns.
	runtime.Gosched()
	time.Sleep(10 * time.Millisecond)

	var rep mntnsReport
	if ents, err := os.ReadDir(procSelfTaskDir); err == nil {
		rep.ThreadCount = len(ents)
	}

	before, err := os.Readlink("/proc/thread-self/ns/mnt")
	if err != nil {
		writeErrLine("child-mntns: read before mntns: " + err.Error())
		return 1
	}
	rep.BeforeMntNS = before

	if err := unix.Unshare(unix.CLONE_FS); err != nil {
		rep.UnshareErr = err.Error()
		return emitMntnsAndExit(&rep, 1)
	}
	if err := unix.Setns(3, unix.CLONE_NEWNS); err != nil {
		rep.SetnsErr = err.Error()
		closeFDLog(3, "inherited mntns fd")
		return emitMntnsAndExit(&rep, 1)
	}
	closeFDLog(3, "inherited mntns fd")

	after, err := os.Readlink("/proc/thread-self/ns/mnt")
	if err != nil {
		writeErrLine("child-mntns: read after mntns: " + err.Error())
		return 1
	}
	rep.AfterMntNS = after

	data, readErr := os.ReadFile(markerPath) //nolint:gosec // G304: the marker path the parent probe passed to its own helper
	if readErr != nil {
		rep.MarkerErr = readErr.Error()
	} else {
		rep.MarkerRead = strings.TrimSpace(string(data))
	}

	cwdBuf := make([]byte, 4096)
	if n, cwErr := unix.Getcwd(cwdBuf); cwErr != nil {
		rep.GetcwdErr = cwErr.Error()
	} else {
		rep.GetcwdOK = true
		if n > 0 {
			if cwdBuf[n-1] == 0 {
				n--
			}
		}
		rep.GetcwdPath = string(cwdBuf[:n])
	}

	if _, rdErr := os.ReadDir("/"); rdErr != nil {
		rep.ReadDirErr = rdErr.Error()
	} else {
		rep.ReadDirOK = true
	}

	// Always exit 0 after emitting JSON so the parent grades every field.
	return emitMntnsAndExit(&rep, 0)
}

func emitMntnsAndExit(rep *mntnsReport, code int) int {
	if err := writeJSONLine(os.Stdout, rep); err != nil {
		writeErrLine("child-mntns: write report: " + err.Error())
		return 1
	}
	return code
}

func runProbePtrace(env *joinEnv, s *summaryState) {
	case8a, err8a := runPtraceCase(env, 0, tracerModeDrop)
	case8b, err8b := runPtraceCase(env, 1, tracerModeDrop)
	case8c, err8c := runPtraceCase(env, 1, tracerModeKeep)
	case8dVal, err8d := runPtraceExecDumpable(env)

	if err8d != nil {
		s.a8d = "error: " + err8d.Error()
	} else {
		s.a8d = strconv.Itoa(case8dVal)
	}

	pass8a := err8a == nil && isPtraceRefused(&case8a)
	pass8b := err8b == nil && isPtraceRefused(&case8b)
	pass8c := err8c == nil && isPtraceAllowed(&case8c)

	parts := []string{
		formatPtraceCase("8a(dumpable=0,drop)", &case8a, err8a),
		formatPtraceCase("8b(dumpable=1,drop)", &case8b, err8b),
		formatPtraceCase("8c(dumpable=1,keep)", &case8c, err8c),
	}

	pass := pass8a
	if !pass8b {
		pass = false
	}
	if !pass8c {
		pass = false
	}
	s.a8 = probeResult{
		id:     "A-8",
		label:  s.a8.label,
		pass:   pass,
		detail: strings.Join(parts, "; "),
	}
}

func isPtraceRefused(rep *ptraceTracerReport) bool {
	if rep.SetupErr != "" {
		return false
	}
	if rep.Attached {
		return false
	}
	if rep.BsetHasPtrace {
		return false
	}
	return rep.AttachErrno == int(unix.EPERM)
}

func isPtraceAllowed(rep *ptraceTracerReport) bool {
	if rep.SetupErr != "" {
		return false
	}
	if !rep.Attached {
		return false
	}
	if !rep.WaitStopped {
		return false
	}
	if rep.WaitErr != "" {
		return false
	}
	return rep.DetachErr == ""
}

func formatPtraceCase(name string, rep *ptraceTracerReport, runErr error) string {
	if runErr != nil {
		return name + "=err(" + runErr.Error() + ")"
	}
	if rep.SetupErr != "" {
		return name + "=setupErr(" + rep.SetupErr + ")"
	}
	status := "attached=" + strconv.FormatBool(rep.Attached)
	if rep.AttachErrno != 0 {
		status += ",errno=" + unix.Errno(rep.AttachErrno).Error()
	} else if rep.AttachErr != "" {
		status += ",err=" + rep.AttachErr
	}
	if rep.WaitErr != "" {
		status += ",waitErr=" + rep.WaitErr
	}
	if rep.DetachErr != "" {
		status += ",detachErr=" + rep.DetachErr
	}
	status += ",bsetPtrace=" + strconv.FormatBool(rep.BsetHasPtrace)
	status += ",eff=" + rep.EffectiveHex
	return name + "=[" + status + "]"
}

func runPtraceCase(env *joinEnv, dumpable int, mode string) (ptraceTracerReport, error) {
	var rep ptraceTracerReport

	tgt := spawnInTarget(env, false, cmdPtraceTarget, strconv.Itoa(dumpable))
	if tgt.joinErr != nil {
		return rep, fmt.Errorf("target join: %w", tgt.joinErr)
	}
	if tgt.startErr != nil {
		return rep, fmt.Errorf("target start: %w", tgt.startErr)
	}
	defer closeAndReap(tgt.cmd, tgt.stdin)

	tgtInfo, err := readJSONLine[ptraceTargetInfo](tgt.stdout)
	if err != nil {
		return rep, fmt.Errorf("read target info: %w", err)
	}
	if tgtInfo.Dumpable != dumpable {
		return rep, fmt.Errorf("target dumpable got %d, want %d", tgtInfo.Dumpable, dumpable)
	}

	trc := spawnInTarget(env, false, cmdPtraceTracer, mode, strconv.Itoa(tgtInfo.NSPID))
	if trc.joinErr != nil {
		return rep, fmt.Errorf("tracer join: %w", trc.joinErr)
	}
	if trc.startErr != nil {
		return rep, fmt.Errorf("tracer start: %w", trc.startErr)
	}
	rep, readErr := readJSONLine[ptraceTracerReport](trc.stdout)
	waitErr := trc.cmd.Wait()
	if readErr != nil {
		return rep, fmt.Errorf("read tracer report: %w", readErr)
	}
	if waitErr != nil {
		return rep, fmt.Errorf("tracer exited with error: %w (setupErr=%s)", waitErr, rep.SetupErr)
	}
	return rep, nil
}

func runPtraceExecDumpable(env *joinEnv) (int, error) {
	res := spawnInTarget(env, false, cmdPtraceTargetExec)
	if res.joinErr != nil {
		return -1, fmt.Errorf("join: %w", res.joinErr)
	}
	if res.startErr != nil {
		return -1, fmt.Errorf("start: %w", res.startErr)
	}
	rep, readErr := readJSONLine[dumpReport](res.stdout)
	waitErr := res.cmd.Wait()
	if readErr != nil {
		return -1, fmt.Errorf("read dumpable: %w", readErr)
	}
	if waitErr != nil {
		return -1, fmt.Errorf("wait: %w", waitErr)
	}
	return rep.Dumpable, nil
}

func runPtraceTarget(args []string) int {
	if len(args) != 1 {
		writeErrLine("ptrace-target: expected <dumpable:0|1>")
		return 2
	}
	wantDumpable, err := strconv.Atoi(args[0])
	if err != nil {
		writeErrLine("ptrace-target: invalid dumpable: " + err.Error())
		return 2
	}
	if wantDumpable != 0 {
		if wantDumpable != 1 {
			writeErrLine("ptrace-target: dumpable must be 0 or 1")
			return 2
		}
	}

	if err := unix.Prctl(unix.PR_SET_DUMPABLE, uintptr(wantDumpable), 0, 0, 0); err != nil {
		writeErrLine("ptrace-target: PR_SET_DUMPABLE: " + err.Error())
		return 1
	}
	got, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
	if err != nil {
		writeErrLine("ptrace-target: PR_GET_DUMPABLE: " + err.Error())
		return 1
	}
	info := ptraceTargetInfo{
		NSPID:    os.Getpid(),
		Dumpable: got,
	}
	if err := writeJSONLine(os.Stdout, info); err != nil {
		writeErrLine("ptrace-target: write info: " + err.Error())
		return 1
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		writeErrLine("ptrace-target: read stdin: " + err.Error())
		return 1
	}
	return 0
}

func runPtraceTracer(args []string) int {
	if len(args) != 2 {
		writeErrLine("ptrace-tracer: expected <drop|keep> <nsPid>")
		return 2
	}
	mode := args[0]
	targetPID, err := strconv.Atoi(args[1])
	if err != nil {
		writeErrLine("ptrace-tracer: invalid pid: " + err.Error())
		return 2
	}

	// Keep capability drop, ptrace attach, wait, and detach on one OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var rep ptraceTracerReport
	if mode == tracerModeDrop {
		if dropErr := dropToDefaultContainerCaps(); dropErr != nil {
			rep.SetupErr = dropErr.Error()
			return emitPtraceReport(&rep, 1)
		}
	} else if mode != tracerModeKeep {
		rep.SetupErr = "unknown mode: " + mode
		return emitPtraceReport(&rep, 2)
	}

	eff, perm, inh, capErr := readCaps()
	if capErr != nil {
		rep.SetupErr = "read caps: " + capErr.Error()
		return emitPtraceReport(&rep, 1)
	}
	rep.EffectiveHex = formatHexUint64(eff)
	rep.PermittedHex = formatHexUint64(perm)
	rep.InheritableHex = formatHexUint64(inh)

	hasBsetPtrace, bsetErr := unix.PrctlRetInt(unix.PR_CAPBSET_READ, uintptr(unix.CAP_SYS_PTRACE), 0, 0, 0)
	if bsetErr != nil {
		rep.SetupErr = "PR_CAPBSET_READ(CAP_SYS_PTRACE): " + bsetErr.Error()
		return emitPtraceReport(&rep, 1)
	}
	rep.BsetHasPtrace = hasBsetPtrace == 1

	attachErr := unix.PtraceAttach(targetPID)
	if attachErr != nil {
		rep.Attached = false
		rep.AttachErr = attachErr.Error()
		if errno, isErrno := errors.AsType[unix.Errno](attachErr); isErrno {
			rep.AttachErrno = int(errno)
		}
		return emitPtraceReport(&rep, 0)
	}

	rep.Attached = true
	var ws unix.WaitStatus
	if _, wErr := unix.Wait4(targetPID, &ws, 0, nil); wErr != nil {
		rep.WaitErr = wErr.Error()
	} else {
		rep.WaitStopped = ws.Stopped()
	}
	if dErr := unix.PtraceDetach(targetPID); dErr != nil {
		rep.DetachErr = dErr.Error()
	}
	return emitPtraceReport(&rep, 0)
}

func emitPtraceReport(rep *ptraceTracerReport, code int) int {
	if err := writeJSONLine(os.Stdout, rep); err != nil {
		writeErrLine("ptrace-tracer: write report: " + err.Error())
		return 1
	}
	return code
}

func dropToDefaultContainerCaps() error {
	var mask uint64
	for _, c := range defaultContainerCaps {
		mask |= uint64(1) << c.num
	}

	lastCap, err := readLastCap()
	if err != nil {
		return err
	}
	for c := uint(0); c <= lastCap; c++ {
		if (mask & (uint64(1) << c)) != 0 {
			continue
		}
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(c), 0, 0, 0); err != nil {
			if errors.Is(err, unix.EINVAL) {
				break
			}
			return fmt.Errorf("PR_CAPBSET_DROP(%d): %w", c, err)
		}
	}

	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return fmt.Errorf("PR_CAP_AMBIENT_CLEAR_ALL: %w", err)
	}

	hdr := unix.CapUserHeader{
		Version: unix.LINUX_CAPABILITY_VERSION_3,
		Pid:     0,
	}
	low := uint32(mask & 0xffffffff)
	high := uint32(mask >> 32)
	data := [2]unix.CapUserData{
		{Effective: low, Permitted: low, Inheritable: low},
		{Effective: high, Permitted: high, Inheritable: high},
	}
	if err := unix.Capset(&hdr, &data[0]); err != nil {
		return fmt.Errorf("capset: %w", err)
	}
	return nil
}

func readLastCap() (uint, error) {
	raw, err := os.ReadFile(capLastCapFile)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", capLastCapFile, err)
	}
	val, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", capLastCapFile, err)
	}
	return uint(val), nil
}

func readCaps() (uint64, uint64, uint64, error) {
	hdr := unix.CapUserHeader{
		Version: unix.LINUX_CAPABILITY_VERSION_3,
		Pid:     0,
	}
	var data [2]unix.CapUserData
	if err := unix.Capget(&hdr, &data[0]); err != nil {
		return 0, 0, 0, err
	}
	eff := uint64(data[0].Effective) | (uint64(data[1].Effective) << 32)
	perm := uint64(data[0].Permitted) | (uint64(data[1].Permitted) << 32)
	inh := uint64(data[0].Inheritable) | (uint64(data[1].Inheritable) << 32)
	return eff, perm, inh, nil
}

func formatHexUint64(v uint64) string {
	if v == 0 {
		return "0x0"
	}
	var buf [18]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = hexDigits[v&0xf]
		v >>= 4
	}
	i--
	buf[i] = 'x'
	i--
	buf[i] = '0'
	return string(buf[i:])
}

func runPtraceTargetExec() int {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		writeErrLine("ptrace-target-exec: PR_SET_DUMPABLE(0): " + err.Error())
		return 1
	}
	got, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
	if err != nil {
		writeErrLine("ptrace-target-exec: PR_GET_DUMPABLE: " + err.Error())
		return 1
	}
	if got != 0 {
		writeErrLine("ptrace-target-exec: expected dumpable=0 before exec, got " + strconv.Itoa(got))
		return 1
	}
	if err := crashlog.Exec(selfExePath, []string{selfExePath, cmdPrintDumpable}, os.Environ()); err != nil {
		writeErrLine("ptrace-target-exec: exec: " + err.Error())
		return 1
	}
	return 1
}

func runPrintDumpable() int {
	got, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
	if err != nil {
		writeErrLine("print-dumpable: PR_GET_DUMPABLE: " + err.Error())
		return 1
	}
	if err := writeJSONLine(os.Stdout, dumpReport{Dumpable: got}); err != nil {
		writeErrLine("print-dumpable: write report: " + err.Error())
		return 1
	}
	return 0
}

func readProcNS(dir string, includePIDForChildren bool) (nsSet, error) {
	var ns nsSet
	var err error
	if ns.Net, err = os.Readlink(filepath.Join(dir, nsNet)); err != nil {
		return nsSet{}, err
	}
	if ns.IPC, err = os.Readlink(filepath.Join(dir, nsIPC)); err != nil {
		return nsSet{}, err
	}
	if ns.UTS, err = os.Readlink(filepath.Join(dir, nsUTS)); err != nil {
		return nsSet{}, err
	}
	if ns.PID, err = os.Readlink(filepath.Join(dir, nsPID)); err != nil {
		return nsSet{}, err
	}
	if includePIDForChildren {
		if ns.PIDForChildren, err = os.Readlink(filepath.Join(dir, nsPIDForChildren)); err != nil {
			return nsSet{}, err
		}
	}
	if ns.Cgroup, err = os.Readlink(filepath.Join(dir, nsCgroup)); err != nil {
		return nsSet{}, err
	}
	if ns.Mnt, err = os.Readlink(filepath.Join(dir, nsMnt)); err != nil {
		return nsSet{}, err
	}
	return ns, nil
}

func readCgroupPath() (string, error) {
	data, err := os.ReadFile(cgroupSelfFile)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func writeJSONLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}

func readJSONLine[T any](r io.Reader) (T, error) {
	var zero T
	sc := bufio.NewScanner(r)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return zero, err
		}
		return zero, io.EOF
	}
	var out T
	if err := json.Unmarshal(sc.Bytes(), &out); err != nil {
		return zero, err
	}
	return out, nil
}

func writeLine(s string) {
	if _, err := os.Stdout.WriteString(s + "\n"); err != nil {
		return
	}
}

func writeErrLine(s string) {
	if _, err := os.Stderr.WriteString(s + "\n"); err != nil {
		return
	}
}
