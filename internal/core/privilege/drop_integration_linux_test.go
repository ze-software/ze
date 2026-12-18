// Design: docs/architecture/system-architecture.md -- daemon privilege dropping and capabilities without root
// Related: drop_unix.go -- Drop
// Related: capabilities.go -- DaemonCapabilities
// Related: membership.go -- CapabilityRemedy
//
// VALIDATES: privilege.Drop on Linux keeps and narrows CapEff, CapPrm, CapInh,
// and CapAmb to the held subset of privilege.DaemonCapabilities across every OS
// thread (including permanently locked worker threads), propagates those
// capabilities to forked children through CapAmb, allows post-drop kernel XFRM
// installs from a non-main thread, retains a restricted held subset cleanly
// (without CAP_BPF), and refuses before setuid with an *opererr.Error naming
// the affected capabilities and privilege.CapabilityRemedy when securebits
// block keeping or raising them.
// PREVENTS: privilege.Drop clearing every capability to zero at setuid,
// updating only the calling OS thread and missing locked workers such as
// plugin.StartChild's runSpawner, leaving non-daemon root capabilities in
// CapPrm/CapInh, or switching UID silently when capabilities cannot be kept.
// METHOD: privileged QEMU (`//ze:guest-root`, `./le test qemu all`). Each root
// test re-execs this test binary as TestPrivilegeDropHelperProcess in an
// isolated network namespace (`CLONE_NEWNET`) so credential drops, securebit
// locks, bounding-set drops, and XFRM states never mutate the parent test
// process or the guest's SSH transport.

//go:build integration && linux

package privilege_test

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/test/testcond"
)

// Helper subprocess dispatch environment keys and modes.
const (
	dropModeEnv              = "ZE_TEST_PRIVILEGE_DROP_MODE"
	dropModeAllThreads       = "all-threads"
	dropModeRestrictedSubset = "restricted-subset"
	dropModeNoAmbientRaise   = "no-ambient-raise"
	dropModeKeepCapsLocked   = "keep-caps-locked"
	dropModeVerifyAmbient    = "verify-ambient"

	dropExpectUIDEnv  = "ZE_TEST_PRIVILEGE_DROP_EXPECT_UID"
	dropExpectGIDEnv  = "ZE_TEST_PRIVILEGE_DROP_EXPECT_GID"
	dropExpectMaskEnv = "ZE_TEST_PRIVILEGE_DROP_EXPECT_MASK"

	// dropCompletedMarker opens the line every helper logs once all its checks
	// succeed. The parent requires this marker so a helper that ran nothing
	// cannot pass.
	dropCompletedMarker = "privilege-drop: completed:"

	// procSelfStatusPath is the kernel status file for this process.
	procSelfStatusPath = "/proc/self/status"
)

// Linux securebits constants from include/uapi/linux/securebits.h.
// golang.org/x/sys/unix does not declare these bitmasks.
const (
	secbitKeepCapsLocked    = uintptr(1 << 5) // SECURE_KEEP_CAPS_LOCKED
	secbitNoCapAmbientRaise = uintptr(1 << 6) // SECURE_NO_CAP_AMBIENT_RAISE
)

// dropTestAEADKey is a 36-byte rfc4106(gcm(aes)) key (32-byte AES-256 key plus
// 4-byte salt) used to prove kernel XFRM state installation post-drop.
var dropTestAEADKey = []byte("0123456789abcdef0123456789abcdef\x00\x00\x00\x01")

// statusCredentials holds the UID, GID, and capability fields parsed from one
// /proc/<pid>/status or /proc/self/task/<tid>/status file.
type statusCredentials struct {
	uids   [4]int
	gids   [4]int
	capInh uint64
	capPrm uint64
	capEff uint64
	capBnd uint64
	capAmb uint64
}

// lockedWorker owns one permanently OS-locked thread started before
// privilege.Drop, mirroring plugin.StartChild's runSpawner thread.
// Callers MUST close it via stop (registered on t.Cleanup by startLockedWorker).
type lockedWorker struct {
	tid   int
	reqCh chan workerRequest
	done  chan struct{}
}

// workerRequest pairs a closure to run on the locked OS thread with its reply.
type workerRequest struct {
	fn    func() error
	reply chan error
}

// run executes fn on the worker's locked OS thread and returns its error.
func (w *lockedWorker) run(fn func() error) error {
	reply := make(chan error, 1)
	w.reqCh <- workerRequest{fn: fn, reply: reply}
	return <-reply
}

// stop terminates the worker goroutine and waits for it to exit.
func (w *lockedWorker) stop() {
	close(w.reqCh)
	<-w.done
}

// TestDropKeepsDaemonCapabilitiesAllThreads verifies that privilege.Drop keeps
// exact privilege.DaemonCapabilities across every OS thread (including a
// permanently locked secondary OS thread), propagates them to a forked child
// via ambient capabilities, and allows installing a real kernel XFRM state from
// the locked secondary thread after the drop.
//
//ze:guest-root
func TestDropKeepsDaemonCapabilitiesAllThreads(t *testing.T) {
	requireGuestRootCaps(t, false)
	runDropHelper(t, dropModeAllThreads)
}

// TestDropKeepsRestrictedDaemonCapabilitySubset verifies that when the root
// process holds only a subset of privilege.DaemonCapabilities (CAP_BPF dropped
// from CapBnd and CapPrm before Drop), privilege.Drop succeeds, switches
// UID/GID, retains the held subset across every thread's CapEff/CapPrm/CapInh/
// CapAmb, and sheds all non-daemon capabilities.
//
//ze:guest-root
func TestDropKeepsRestrictedDaemonCapabilitySubset(t *testing.T) {
	requireGuestRootCaps(t, true)
	runDropHelper(t, dropModeRestrictedSubset)
}

// TestDropRefusesUnkeepableCapabilities verifies that when securebits prevent
// keeping permitted capabilities or raising ambient capabilities,
// privilege.Drop refuses BEFORE switching UID (leaving UID 0) and returns an
// *opererr.Error naming the affected capabilities and privilege.CapabilityRemedy.
//
//ze:guest-root
func TestDropRefusesUnkeepableCapabilities(t *testing.T) {
	requireGuestRootCaps(t, true)
	t.Run("no-ambient-raise", func(t *testing.T) {
		runDropHelper(t, dropModeNoAmbientRaise)
	})
	t.Run("keep-caps-locked", func(t *testing.T) {
		runDropHelper(t, dropModeKeepCapsLocked)
	})
}

// TestPrivilegeDropHelperProcess is not a standalone test: it is the
// subprocess entry point launched by the guest-root tests above, and returns
// immediately unless dropModeEnv names a mode.
//
// test-asserts-nothing: subprocess entry point; the guest-root tests in this
// file assert its exit status and completion marker.
func TestPrivilegeDropHelperProcess(t *testing.T) {
	mode := os.Getenv(dropModeEnv)
	if mode == "" {
		return
	}

	switch mode {
	case dropModeAllThreads:
		runAllThreadsCheck(t)
	case dropModeRestrictedSubset:
		runRestrictedSubsetCheck(t)
	case dropModeNoAmbientRaise:
		runRefusalCheck(t, secbitNoCapAmbientRaise)
	case dropModeKeepCapsLocked:
		runRefusalCheck(t, secbitKeepCapsLocked)
	case dropModeVerifyAmbient:
		runVerifyAmbientChild(t)
	default:
		t.Fatalf("unknown privilege drop helper mode %q", mode)
	}
	t.Log(dropCompletedMarker + " " + mode)
}

// requireGuestRootCaps skips the test when not running as root with the
// capabilities needed to execute the guest-root privilege-drop scenarios.
func requireGuestRootCaps(t *testing.T, needSetpcap bool) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("requires privileged QEMU (root); run `./le test qemu all`")
	}
	creds, err := readStatusCredentials(procSelfStatusPath)
	if err != nil {
		t.Fatalf("read %s: %v", procSelfStatusPath, err)
	}
	want := daemonCapabilitiesMask()
	if (creds.capEff & want) != want {
		t.Skipf("requires full DaemonCapabilities in CapEff (got %#016x, want bits %#016x); run `./le test qemu all`", creds.capEff, want)
	}
	if needSetpcap {
		if (creds.capEff & (uint64(1) << unix.CAP_SETPCAP)) == 0 {
			t.Skipf("requires CAP_SETPCAP in CapEff (got %#016x) to restrict CapBnd or set securebits; run `./le test qemu all`", creds.capEff)
		}
	}
}

// runDropHelper spawns TestPrivilegeDropHelperProcess in mode inside a fresh
// network namespace and requires exit 0 plus the completion marker.
func runDropHelper(t *testing.T, mode string) {
	t.Helper()
	// The helper drops its uid and then starts itself again, so it runs from a
	// copy the uid it drops to can start.
	cmd := exec.CommandContext(t.Context(), testcond.ExecutableForAnyUser(t),
		"-test.run=^TestPrivilegeDropHelperProcess$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), dropModeEnv+"="+mode)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWNET,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("privilege-drop helper (%s) failed: %v\n%s", mode, err, out)
	}
	wantLine := dropCompletedMarker + " " + mode
	if !strings.Contains(string(out), wantLine) {
		t.Fatalf("privilege-drop helper (%s) exited 0 without reporting %q:\n%s", mode, wantLine, out)
	}
	t.Logf("helper (%s) output:\n%s", mode, out)
}

// runAllThreadsCheck verifies AC-1: multi-threaded Drop, ambient inheritance
// by a forked child, and post-drop XFRM install from a locked secondary thread.
func runAllThreadsCheck(t *testing.T) {
	t.Helper()
	targetUser, targetUID, targetGID := resolveTestUnprivilegedUser(t)
	worker := startLockedWorker(t)

	if err := privilege.Drop(privilege.DropConfig{User: targetUser}); err != nil {
		t.Fatalf("privilege.Drop(%q) failed: %v", targetUser, err)
	}

	wantMask := daemonCapabilitiesMask()
	verifyAllThreadsState(t, targetUID, targetGID, wantMask, worker.tid)
	verifyForkedChildInheritsAmbient(t, targetUID, targetGID, wantMask)

	if err := worker.run(installAndDeleteXFRMState); err != nil {
		t.Fatalf("post-drop XFRM state install on locked worker thread (tid %d) failed: %v", worker.tid, err)
	}
}

// runRestrictedSubsetCheck verifies AC-1 for a restricted root process holding
// DaemonCapabilities minus CAP_BPF.
func runRestrictedSubsetCheck(t *testing.T) {
	t.Helper()
	targetUser, targetUID, targetGID := resolveTestUnprivilegedUser(t)

	dropCapBPFFromAllThreads(t)

	if err := privilege.Drop(privilege.DropConfig{User: targetUser}); err != nil {
		t.Fatalf("privilege.Drop(%q) with restricted subset failed: %v", targetUser, err)
	}

	wantMask := daemonCapabilitiesMask() &^ (uint64(1) << unix.CAP_BPF)
	verifyAllThreadsState(t, targetUID, targetGID, wantMask, 0)
}

// runRefusalCheck verifies AC-2: locking securebits that prevent keeping or
// raising capabilities causes Drop to refuse before setuid with *opererr.Error
// naming the affected capabilities and privilege.CapabilityRemedy.
func runRefusalCheck(t *testing.T, secbit uintptr) {
	t.Helper()
	targetUser, _, _ := resolveTestUnprivilegedUser(t)

	pre, err := readStatusCredentials(procSelfStatusPath)
	if err != nil {
		t.Fatalf("read %s before securebits: %v", procSelfStatusPath, err)
	}
	heldMask := daemonCapabilitiesMask() & pre.capPrm & (pre.capBnd | pre.capInh)
	heldNames := capabilityNamesForMask(heldMask)
	if len(heldNames) == 0 {
		t.Fatalf("expected non-empty held daemon capabilities before Drop, got mask %#016x", heldMask)
	}

	setSecurebitsAllThreads(t, secbit)

	dropErr := privilege.Drop(privilege.DropConfig{User: targetUser})
	if dropErr == nil {
		t.Fatalf("privilege.Drop(%q) succeeded under securebits %#x (uid=%d euid=%d), want refusal *opererr.Error",
			targetUser, secbit, os.Getuid(), os.Geteuid())
	}
	if os.Getuid() != 0 {
		t.Fatalf("uid switched to %d despite refusal; Drop must refuse before irreversible setuid (err=%v)", os.Getuid(), dropErr)
	}
	if os.Geteuid() != 0 {
		t.Fatalf("euid switched to %d despite refusal; Drop must refuse before irreversible setuid (err=%v)", os.Geteuid(), dropErr)
	}

	opErr, ok := errors.AsType[*opererr.Error](dropErr)
	if !ok {
		t.Fatalf("Drop returned %T (%v), want *opererr.Error", dropErr, dropErr)
	}
	errText := opErr.Error()
	for _, name := range heldNames {
		if !strings.Contains(errText, name) {
			t.Errorf("refusal error does not name affected capability %s:\n%s", name, errText)
		}
	}
	wantFix := privilege.CapabilityRemedy(heldNames...)
	if opErr.Fix() != wantFix {
		t.Errorf("refusal Fix() = %q, want %q", opErr.Fix(), wantFix)
	}
}

// runVerifyAmbientChild asserts that a plain forked child inherited the target
// UID/GID and exact ambient capability set without SysProcAttr overrides.
func runVerifyAmbientChild(t *testing.T) {
	t.Helper()
	wantUID, err := strconv.Atoi(os.Getenv(dropExpectUIDEnv))
	if err != nil {
		t.Fatalf("parse %s: %v", dropExpectUIDEnv, err)
	}
	wantGID, err := strconv.Atoi(os.Getenv(dropExpectGIDEnv))
	if err != nil {
		t.Fatalf("parse %s: %v", dropExpectGIDEnv, err)
	}
	wantMask, err := strconv.ParseUint(os.Getenv(dropExpectMaskEnv), 16, 64)
	if err != nil {
		t.Fatalf("parse %s: %v", dropExpectMaskEnv, err)
	}

	if os.Getuid() != wantUID {
		t.Fatalf("forked child uid = %d, want %d", os.Getuid(), wantUID)
	}
	if os.Geteuid() != wantUID {
		t.Fatalf("forked child euid = %d, want %d", os.Geteuid(), wantUID)
	}
	if os.Getgid() != wantGID {
		t.Fatalf("forked child gid = %d, want %d", os.Getgid(), wantGID)
	}
	if os.Getegid() != wantGID {
		t.Fatalf("forked child egid = %d, want %d", os.Getegid(), wantGID)
	}

	creds, err := readStatusCredentials(procSelfStatusPath)
	if err != nil {
		t.Fatalf("read child %s: %v", procSelfStatusPath, err)
	}
	assertCapabilitySetsEqual(t, "forked child", creds, wantMask)
}

// startLockedWorker starts one permanently OS-locked thread and registers its
// shutdown on t.Cleanup.
func startLockedWorker(t *testing.T) *lockedWorker {
	t.Helper()
	w := &lockedWorker{
		reqCh: make(chan workerRequest),
		done:  make(chan struct{}),
	}
	readyCh := make(chan int, 1)
	go func() {
		runtime.LockOSThread()
		defer close(w.done)
		readyCh <- unix.Gettid()
		for req := range w.reqCh {
			req.reply <- req.fn()
		}
	}()
	w.tid = <-readyCh
	t.Cleanup(w.stop)
	return w
}

// verifyAllThreadsState reads every /proc/self/task/*/status file and asserts
// UID, GID, and all four capability sets match wantUID, wantGID, and wantMask.
// When wantWorkerTID > 0, it also asserts that thread was observed and at least
// two OS threads exist.
func verifyAllThreadsState(t *testing.T, wantUID, wantGID int, wantMask uint64, wantWorkerTID int) {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatalf("read /proc/self/task: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("/proc/self/task returned zero threads")
	}

	sawWorker := false
	for _, entry := range entries {
		tid, parseErr := strconv.Atoi(entry.Name())
		if parseErr != nil {
			t.Fatalf("parse tid directory %q: %v", entry.Name(), parseErr)
		}
		if tid == wantWorkerTID {
			sawWorker = true
		}
		statusPath := "/proc/self/task/" + entry.Name() + "/status"
		creds, readErr := readStatusCredentials(statusPath)
		if readErr != nil {
			t.Fatalf("read %s: %v", statusPath, readErr)
		}
		for i, u := range creds.uids {
			if u != wantUID {
				t.Errorf("thread %d uid[%d] = %d, want %d", tid, i, u, wantUID)
			}
		}
		for i, g := range creds.gids {
			if g != wantGID {
				t.Errorf("thread %d gid[%d] = %d, want %d", tid, i, g, wantGID)
			}
		}
		assertCapabilitySetsEqual(t, "thread "+entry.Name(), creds, wantMask)
	}
	if wantWorkerTID > 0 {
		if !sawWorker {
			t.Fatalf("locked worker tid %d not found in /proc/self/task", wantWorkerTID)
		}
		if len(entries) < 2 {
			t.Fatalf("expected at least 2 OS threads in /proc/self/task, found %d", len(entries))
		}
	}
}

// assertCapabilitySetsEqual asserts CapEff, CapPrm, CapInh, and CapAmb all
// equal wantMask.
func assertCapabilitySetsEqual(t *testing.T, subject string, creds statusCredentials, wantMask uint64) {
	t.Helper()
	if creds.capEff != wantMask {
		t.Errorf("%s CapEff = %#016x, want %#016x", subject, creds.capEff, wantMask)
	}
	if creds.capPrm != wantMask {
		t.Errorf("%s CapPrm = %#016x, want %#016x", subject, creds.capPrm, wantMask)
	}
	if creds.capInh != wantMask {
		t.Errorf("%s CapInh = %#016x, want %#016x", subject, creds.capInh, wantMask)
	}
	if creds.capAmb != wantMask {
		t.Errorf("%s CapAmb = %#016x, want %#016x", subject, creds.capAmb, wantMask)
	}
}

// verifyForkedChildInheritsAmbient execs a child copy of this test binary with
// no Credential or AmbientCaps overrides and asserts the child runs as wantUID/
// wantGID with exact wantMask in CapEff/CapPrm/CapInh/CapAmb.
func verifyForkedChildInheritsAmbient(t *testing.T, wantUID, wantGID int, wantMask uint64) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0],
		"-test.run=^TestPrivilegeDropHelperProcess$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(),
		dropModeEnv+"="+dropModeVerifyAmbient,
		dropExpectUIDEnv+"="+strconv.Itoa(wantUID),
		dropExpectGIDEnv+"="+strconv.Itoa(wantGID),
		dropExpectMaskEnv+"="+strconv.FormatUint(wantMask, 16),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ambient-inheritance child failed: %v\n%s", err, out)
	}
	wantLine := dropCompletedMarker + " " + dropModeVerifyAmbient
	if !strings.Contains(string(out), wantLine) {
		t.Fatalf("ambient-inheritance child exited 0 without reporting %q:\n%s", wantLine, out)
	}
}

// installAndDeleteXFRMState installs and deletes one ESP tunnel XFRM state in
// the helper's isolated network namespace, proving CAP_NET_ADMIN is live on the
// calling OS thread.
func installAndDeleteXFRMState() error {
	state := &netlink.XfrmState{
		Src:   net.ParseIP("127.0.0.1"),
		Dst:   net.ParseIP("127.0.0.2"),
		Proto: netlink.XFRM_PROTO_ESP,
		Mode:  netlink.XFRM_MODE_TUNNEL,
		Spi:   0x12345678,
		Aead: &netlink.XfrmStateAlgo{
			Name:   "rfc4106(gcm(aes))",
			Key:    append([]byte(nil), dropTestAEADKey...),
			ICVLen: 128,
		},
	}
	if err := netlink.XfrmStateAdd(state); err != nil {
		return fmt.Errorf("XfrmStateAdd: %w", err)
	}
	if err := netlink.XfrmStateDel(state); err != nil {
		return fmt.Errorf("XfrmStateDel: %w", err)
	}
	return nil
}

// dropCapBPFFromAllThreads removes CAP_BPF from CapBnd, CapPrm, CapEff, and
// CapInh across every OS thread of this process so Drop sees a restricted root
// environment without CAP_BPF regardless of which thread reads /proc/self/status.
func dropCapBPFFromAllThreads(t *testing.T) {
	t.Helper()
	if _, _, errno := syscall.AllThreadsSyscall(syscall.SYS_PRCTL, unix.PR_CAPBSET_DROP, unix.CAP_BPF, 0); errno != 0 {
		t.Fatalf("AllThreadsSyscall(PR_CAPBSET_DROP, CAP_BPF): %v", errno)
	}

	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	if err := unix.Capget(&hdr, &data[0]); err != nil {
		t.Fatalf("Capget: %v", err)
	}
	bpfWordBit := uint32(1) << (unix.CAP_BPF - 32)
	data[1].Effective &^= bpfWordBit
	data[1].Permitted &^= bpfWordBit
	data[1].Inheritable &^= bpfWordBit

	if _, _, errno := syscall.AllThreadsSyscall(
		syscall.SYS_CAPSET,
		uintptr(unsafe.Pointer(&hdr)),
		uintptr(unsafe.Pointer(&data[0])),
		0,
	); errno != 0 {
		t.Fatalf("AllThreadsSyscall(SYS_CAPSET) dropping CAP_BPF: %v", errno)
	}
}

// setSecurebitsAllThreads ORs bit into PR_SET_SECUREBITS across every OS thread
// of this process.
func setSecurebitsAllThreads(t *testing.T, bit uintptr) {
	t.Helper()
	cur, err := unix.PrctlRetInt(unix.PR_GET_SECUREBITS, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("PR_GET_SECUREBITS: %v", err)
	}
	next := uintptr(cur) | bit
	if _, _, errno := syscall.AllThreadsSyscall(syscall.SYS_PRCTL, unix.PR_SET_SECUREBITS, next, 0); errno != 0 {
		t.Fatalf("AllThreadsSyscall(PR_SET_SECUREBITS, %#x): %v", next, errno)
	}
}

// resolveTestUnprivilegedUser finds an existing non-root account in /etc/passwd.
// Standard Linux distros carry nobody (65534); Ze's own docker-host QEMU guest
// (internal/appliance/dockerhost/accounts.go) carries sshd (22) and ze.
func resolveTestUnprivilegedUser(t *testing.T) (name string, uid, gid int) {
	t.Helper()
	for _, candidate := range []string{"nobody", "sshd", "ze"} {
		u, err := user.Lookup(candidate)
		if err != nil {
			continue
		}
		parsedUID, uidErr := strconv.Atoi(u.Uid)
		if uidErr != nil {
			continue
		}
		parsedGID, gidErr := strconv.Atoi(u.Gid)
		if gidErr != nil {
			continue
		}
		if parsedUID <= 0 {
			continue
		}
		if parsedGID <= 0 {
			continue
		}
		return candidate, parsedUID, parsedGID
	}
	t.Fatal("no non-root test user (nobody, sshd, or ze) found in /etc/passwd")
	return "", 0, 0
}

// daemonCapabilitiesMask answers the bitmask of privilege.DaemonCapabilities.
func daemonCapabilitiesMask() uint64 {
	var mask uint64
	for _, c := range privilege.DaemonCapabilities() {
		mask |= uint64(1) << c.Bit
	}
	return mask
}

// capabilityNamesForMask answers the names of privilege.DaemonCapabilities
// present in mask, in DaemonCapabilities order.
func capabilityNamesForMask(mask uint64) []string {
	var names []string
	for _, c := range privilege.DaemonCapabilities() {
		if mask&(uint64(1)<<c.Bit) != 0 {
			names = append(names, c.Name)
		}
	}
	return names
}

// readStatusCredentials reads UID, GID, and capability fields directly from a
// Linux /proc status file without calling into internal/core/privilege parsers.
func readStatusCredentials(path string) (statusCredentials, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return statusCredentials{}, err
	}
	var out statusCredentials
	var sawUID, sawGID, sawInh, sawPrm, sawEff, sawBnd, sawAmb bool
	for line := range strings.SplitSeq(string(raw), "\n") {
		if val, ok := strings.CutPrefix(line, "Uid:\t"); ok {
			out.uids, err = parseFourInts(val)
			if err != nil {
				return statusCredentials{}, fmt.Errorf("%s Uid: %w", path, err)
			}
			sawUID = true
			continue
		}
		if val, ok := strings.CutPrefix(line, "Gid:\t"); ok {
			out.gids, err = parseFourInts(val)
			if err != nil {
				return statusCredentials{}, fmt.Errorf("%s Gid: %w", path, err)
			}
			sawGID = true
			continue
		}
		if val, ok := strings.CutPrefix(line, "CapInh:\t"); ok {
			out.capInh, err = strconv.ParseUint(strings.TrimSpace(val), 16, 64)
			if err != nil {
				return statusCredentials{}, fmt.Errorf("%s CapInh: %w", path, err)
			}
			sawInh = true
			continue
		}
		if val, ok := strings.CutPrefix(line, "CapPrm:\t"); ok {
			out.capPrm, err = strconv.ParseUint(strings.TrimSpace(val), 16, 64)
			if err != nil {
				return statusCredentials{}, fmt.Errorf("%s CapPrm: %w", path, err)
			}
			sawPrm = true
			continue
		}
		if val, ok := strings.CutPrefix(line, "CapEff:\t"); ok {
			out.capEff, err = strconv.ParseUint(strings.TrimSpace(val), 16, 64)
			if err != nil {
				return statusCredentials{}, fmt.Errorf("%s CapEff: %w", path, err)
			}
			sawEff = true
			continue
		}
		if val, ok := strings.CutPrefix(line, "CapBnd:\t"); ok {
			out.capBnd, err = strconv.ParseUint(strings.TrimSpace(val), 16, 64)
			if err != nil {
				return statusCredentials{}, fmt.Errorf("%s CapBnd: %w", path, err)
			}
			sawBnd = true
			continue
		}
		if val, ok := strings.CutPrefix(line, "CapAmb:\t"); ok {
			out.capAmb, err = strconv.ParseUint(strings.TrimSpace(val), 16, 64)
			if err != nil {
				return statusCredentials{}, fmt.Errorf("%s CapAmb: %w", path, err)
			}
			sawAmb = true
		}
	}
	missing := missingStatusFields(sawUID, sawGID, sawInh, sawPrm, sawEff, sawBnd, sawAmb)
	if len(missing) > 0 {
		return statusCredentials{}, fmt.Errorf("%s missing credential fields: %s", path, strings.Join(missing, ", "))
	}
	return out, nil
}

// missingStatusFields lists the required /proc status fields that were absent.
func missingStatusFields(sawUID, sawGID, sawInh, sawPrm, sawEff, sawBnd, sawAmb bool) []string {
	var missing []string
	if !sawUID {
		missing = append(missing, "Uid")
	}
	if !sawGID {
		missing = append(missing, "Gid")
	}
	if !sawInh {
		missing = append(missing, "CapInh")
	}
	if !sawPrm {
		missing = append(missing, "CapPrm")
	}
	if !sawEff {
		missing = append(missing, "CapEff")
	}
	if !sawBnd {
		missing = append(missing, "CapBnd")
	}
	if !sawAmb {
		missing = append(missing, "CapAmb")
	}
	return missing
}

// parseFourInts parses the four whitespace-separated IDs of a /proc status Uid
// or Gid line (real, effective, saved, filesystem).
func parseFourInts(text string) ([4]int, error) {
	fields := strings.Fields(text)
	if len(fields) != 4 {
		return [4]int{}, fmt.Errorf("got %d fields in %q, want 4", len(fields), text)
	}
	var ids [4]int
	for i, f := range fields {
		v, err := strconv.Atoi(f)
		if err != nil {
			return [4]int{}, err
		}
		ids[i] = v
	}
	return ids, nil
}
