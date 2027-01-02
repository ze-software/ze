//go:build integration && linux

// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-2: the command changes nothing beside
// a holder of the sign, and names it. In another network namespace it works.
// PREVENTS: a command that takes the rules of a running engine away, and a sign that reaches
// into another network namespace.
// METHOD: the real kernel backend with its sign, the real command, and network namespaces.

package cmd

import (
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/test/userns"
)

// putZesRule writes one rule with the mark of Ze's IPsec, as an engine leaves it.
func putZesRule(t *testing.T) {
	t.Helper()
	_, src, _ := net.ParseCIDR("198.18.10.0/24") //nolint:errcheck // a constant
	_, dst, _ := net.ParseCIDR("198.18.20.0/24") //nolint:errcheck // a constant
	if err := netlink.XfrmPolicyUpdate(&netlink.XfrmPolicy{
		Src: src, Dst: dst, Dir: netlink.XFRM_DIR_OUT, Action: netlink.XFRM_POLICY_BLOCK,
		Priority: 100, Index: int(dataplane.PolicyIndexFirst) + int(netlink.XFRM_DIR_OUT),
	}); err != nil {
		t.Fatalf("put a rule in: %v", err)
	}
}

func requireRules(t *testing.T, step string, want int) {
	t.Helper()
	policies, err := netlink.XfrmPolicyList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatal(err)
	}
	if len(policies) != want {
		t.Errorf("%s: the kernel has %d rules, want %d", step, len(policies), want)
	}
}

func typeRealHoldRemove() (code int, stdout, stderr string) {
	var out, problems strings.Builder
	code = runHoldRemove([]string{"hold", "remove"}, &out, &problems, dataplane.RemoveKernelRules)
	return code, out.String(), problems.String()
}

// listenAsAnotherUser takes the sign as user 65534. The kernel notes the user of the thread
// that listens, so no second process is needed.
func listenAsAnotherUser(t *testing.T) *net.UnixListener {
	t.Helper()
	const keep = ^uintptr(0)
	become := func(uid uintptr) {
		if _, _, errno := unix.RawSyscall(unix.SYS_SETRESUID, keep, uid, keep); errno != 0 {
			t.Fatalf("become user %d: %v", uid, errno)
		}
	}
	become(65534)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: "@ze-ipsec-kernel-rules", Net: "unix"})
	become(0)
	if err != nil {
		t.Fatalf("take the sign as another user: %v", err)
	}
	return listener
}

//ze:guest-root
func TestHoldRemoveRefusesBesideTheEngine(t *testing.T) {
	if !userns.EnterAsRoot(t) {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	self := "process " + strconv.Itoa(os.Getpid())

	putZesRule(t)
	if err := dataplane.Load("kernel"); err != nil {
		t.Fatal(err)
	}
	signer, ok := dataplane.Get().(dataplane.RulesSigner)
	if !ok {
		t.Fatal("the kernel backend cannot take the sign")
	}
	signer.SignRules(dataplane.AwaitRulesSign("kernel", 0))

	code, _, stderr := typeRealHoldRemove()
	if code != 1 || !strings.Contains(stderr, self) || !strings.Contains(stderr, "delete vpn ipsec\ncommit") {
		t.Errorf("beside an engine: exit %d, %s", code, stderr)
	}
	requireRules(t, "beside an engine", 1)

	home, err := netns.Get()
	if err != nil {
		t.Fatal(err)
	}
	defer home.Close() //nolint:errcheck // test teardown
	other, err := netns.New()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close() //nolint:errcheck // test teardown
	putZesRule(t)
	if code, stdout, stderr := typeRealHoldRemove(); code != 0 || !strings.Contains(stdout, "removed policy out discard") {
		t.Errorf("in another network namespace: exit %d, %s%s", code, stdout, stderr)
	}
	requireRules(t, "in another network namespace", 0)
	if err := netns.Set(home); err != nil {
		t.Fatal(err)
	}
	requireRules(t, "back beside the engine", 1)

	if err := dataplane.CloseBackend(); err != nil {
		t.Fatal(err)
	}
	stranger := listenAsAnotherUser(t)
	code, _, stderr = typeRealHoldRemove()
	if code != 1 || !strings.Contains(stderr, self) || !strings.Contains(stderr, "cannot tell") {
		t.Errorf("beside another user: exit %d, %s", code, stderr)
	}
	if !strings.Contains(stderr, "nobody") && !strings.Contains(stderr, "65534") {
		t.Errorf("the refusal does not name the other user: %s", stderr)
	}
	requireRules(t, "beside another user", 1)
	if err := stranger.Close(); err != nil {
		t.Fatal(err)
	}

	if code, stdout, stderr := typeRealHoldRemove(); code != 0 {
		t.Errorf("with the name free: exit %d, %s%s", code, stdout, stderr)
	}
	requireRules(t, "with the name free", 0)
}

// TestHoldRemoveRefusesWhenTheEngineTakesTheSignMeanwhile runs the command at the moment when
// nobody has the sign although an engine runs: another process had it when the engine started.
func TestHoldRemoveRefusesWhenTheEngineTakesTheSignMeanwhile(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	putZesRule(t)
	other, err := net.ListenUnix("unix", &net.UnixAddr{Name: "@ze-ipsec-kernel-rules", Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	if err := dataplane.Load("kernel"); err != nil {
		t.Fatal(err)
	}
	signer, ok := dataplane.Get().(dataplane.RulesSigner)
	if !ok {
		t.Fatal("the kernel backend cannot take the sign")
	}
	signer.SignRules(dataplane.AwaitRulesSign("kernel", 0))
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := typeRealHoldRemove()
	if code != 1 || !strings.Contains(stderr, "process "+strconv.Itoa(os.Getpid())) {
		t.Errorf("while the engine tries for the sign: exit %d, %s", code, stderr)
	}
	if !strings.Contains(stderr, "watches for 5 seconds") {
		t.Errorf("the command found the sign taken at once, so the test proves nothing: %s", stderr)
	}
	requireRules(t, "while the engine tries for the sign", 1)
	if err := dataplane.CloseBackend(); err != nil {
		t.Fatal(err)
	}
}
