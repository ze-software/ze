//go:build linux

// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the address worker that owns the timed pass
// Related: final_entry_retry.go -- retryRefusedFinalEntries, the timed pass under test
// Related: final_entry_retry_test.go -- the same recovery through the worker, over a fake dataplane
// Related: ../dataplane/xfrm_linux.go -- InstallPolicy, whose request the kernel refuses here and then takes

package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/test/userns"
)

// The kernel's request for the XFRM defaults of a network namespace, and the value it
// answers for a direction that drops what no policy matches (include/uapi/linux/xfrm.h:
// XFRM_MSG_GETDEFAULT, XFRM_USERPOLICY_BLOCK).
const (
	finalEntryGetDefault   = 0x28
	finalEntryDefaultBlock = 1
)

// joinedRefusals is an error that joins several, as installUnmatchedAtStart answers one
// for each part of the final entry the kernel refused.
type joinedRefusals interface {
	error
	Unwrap() []error
}

// VALIDATES: AC-1 against the real kernel, and the spec's assumptions A-1 and A-2. The
// kernel answers EPERM to every part of the node-wide final entry when the calling thread
// has no effective CAP_NET_ADMIN, the start goes on and records it, and the timed pass
// installs the whole entry once the thread has the capability again: the kernel's own dump
// then holds an inbound and an outbound wildcard discard for each address family, and its
// forwarding default is block. Installing the accepted entry again changes neither, and
// releasing the SPD afterwards gives the namespace back the default it had at first.
// METHOD: run the engine's own start and timed pass on one locked thread, in a user and
// network namespace of the test's own. Drop the effective capability before the start and
// raise it after. Read the kernel through a dump of the test's own, not through Ze's reader.
// The address worker is not here: it is another goroutine, a capability belongs to one
// thread, and TestFinalEntryRetriedAfterStart covers it.
// PREVENTS: a retry that passes over a fake dataplane and that the real kernel refuses, or
// that adds a second entry, or loses the namespace's original default, on each pass.
//
// It never skips: the namespace grants every privilege it needs, so a refused step is a
// failure. With -v its log lines name the kernel's refusals and the entries dumped.
func TestFinalEntryRetryInstallsAgainstTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// Never unlocked: the runtime then ends the thread with this goroutine, so no other
	// goroutine can run on a thread whose capabilities this test changed.
	runtime.LockOSThread()

	resetSPDLeft(t)
	if err := dataplane.Load("kernel"); err != nil {
		t.Fatalf("load the xfrm backend: %v", err)
	}
	t.Cleanup(func() {
		if err := dataplane.CloseBackend(); err != nil {
			t.Errorf("close the xfrm backend: %v", err)
		}
	})
	dp := dataplane.Get()
	logged := &ikeGuardLog{}
	state := applyTestState(t)
	state.log = slog.New(slog.NewTextHandler(logged, nil))
	cfg := lifecycleConfig(t)
	cfg.UnmatchedByDefault = false
	cfg.Policies = nil
	// The guard of `deny` attaches to the host's cgroup2 root, which a user namespace of
	// the test's own has no privilege over.
	cfg.ApplicationOverride = ipsec.ApplicationOverrideAllow

	originalDefault := finalEntryForwardDefault(t)
	if originalDefault == finalEntryDefaultBlock {
		t.Fatal("the new namespace already blocks forwarding by default, so the test cannot see Ze set it")
	}

	if err := finalEntrySetNetAdmin(false); err != nil {
		t.Fatalf("drop the effective CAP_NET_ADMIN: %v", err)
	}
	startErr := state.applyConfig(cfg, applyStartup)
	if err := finalEntrySetNetAdmin(true); err != nil {
		t.Fatalf("raise the effective CAP_NET_ADMIN again: %v", err)
	}
	if startErr != nil {
		t.Fatalf("the start refused the IPsec block over its final entry: %v", startErr)
	}
	wantEveryPartRefusedWithEPERM(t, state)
	if state.discardInForce.Load() {
		t.Fatal("the engine records a discard in force that the kernel refused")
	}
	if findings := answerSPDInstall(state); len(findings) != 1 || findings[0].Code != codeDoctorIPsecSPDCatchAllMissing {
		t.Fatalf("after the refused start the doctor check answered %+v, want one %s", findings, codeDoctorIPsecSPDCatchAllMissing)
	}
	if held := finalEntryKernelDump(t); len(held) != 0 {
		t.Fatalf("the kernel holds %d policies after refusing every install, want none:\n%s", len(held), finalEntryRows(held))
	}

	state.retryRefusedFinalEntries()

	if state.unmatchedRefused != nil {
		t.Fatalf("the thread has CAP_NET_ADMIN again and the timed pass was still refused: %v", state.unmatchedRefused)
	}
	installed := finalEntryKernelDump(t)
	wantKernelFinalEntries(t, installed)
	if got := finalEntryForwardDefault(t); got != finalEntryDefaultBlock {
		t.Fatalf("the namespace's forwarding default is %d after the timed pass, want %d (block)", got, finalEntryDefaultBlock)
	}
	if !state.discardInForce.Load() {
		t.Fatal("the timed pass installed the discard and the engine does not record it in force")
	}
	if findings := answerSPDInstall(state); len(findings) != 0 {
		t.Fatalf("the doctor still reports a final entry the kernel holds: %+v", findings)
	}
	wantOneRecoveryLine(t, logged.String(), "`vpn ipsec unmatched discard`")
	t.Logf("the timed pass installed the final entry, and the kernel dumps:\n%s", finalEntryRows(installed))

	inForce, err := state.assertUnmatched(dp, dataplane.SPActionDiscard, applyStartup)
	if err != nil {
		t.Fatalf("install the accepted final entry again: %v", err)
	}
	if !inForce {
		t.Fatalf("the kernel refused the final entry it already holds: %v", state.unmatchedRefused)
	}
	if again := finalEntryRows(finalEntryKernelDump(t)); again != finalEntryRows(installed) {
		t.Fatalf("installing the accepted final entry again changed the kernel's SPD, from:\n%s\nto:\n%s", finalEntryRows(installed), again)
	}
	if got := finalEntryForwardDefault(t); got != finalEntryDefaultBlock {
		t.Fatalf("installing the accepted final entry again moved the forwarding default to %d, want %d (block)", got, finalEntryDefaultBlock)
	}

	state.releaseSPD(dp, state.log)
	if left := finalEntryKernelDump(t); len(left) != 0 {
		t.Fatalf("the release left %d policies in the kernel:\n%s", len(left), finalEntryRows(left))
	}
	if got := finalEntryForwardDefault(t); got != originalDefault {
		t.Fatalf("the release left the forwarding default at %d, want %d, the value before the first install", got, originalDefault)
	}
}

// wantEveryPartRefusedWithEPERM fails unless the start recorded one refusal for the
// forwarding default and one for each of the four entries, inbound and outbound for each
// address family, and the kernel answered EPERM to each.
func wantEveryPartRefusedWithEPERM(t *testing.T, state *ikeEngineState) {
	t.Helper()
	if state.unmatchedRefused == nil {
		t.Fatal("the kernel took the final entry from a thread with no effective CAP_NET_ADMIN, so there is nothing to retry")
	}
	joined, ok := errors.AsType[joinedRefusals](state.unmatchedRefused)
	if !ok {
		t.Fatalf("the recorded refusal joins no answers of the kernel: %v", state.unmatchedRefused)
	}
	refusals := joined.Unwrap()
	if want := 1 + 2*len(spdFamilies); len(refusals) != want {
		t.Fatalf("the start recorded %d refusals, want %d: %v", len(refusals), want, state.unmatchedRefused)
	}
	for _, refusal := range refusals {
		if !errors.Is(refusal, unix.EPERM) {
			t.Fatalf("a part of the final entry was refused with another answer than EPERM: %v", refusal)
		}
		t.Logf("the kernel refused the start with EPERM: %v", refusal)
	}
}

// wantKernelFinalEntries fails unless held is exactly the node-wide final entry: for each
// address family one inbound and one outbound discard of the wildcard, ranked last, with no
// protocol, interface, if_id or template.
func wantKernelFinalEntries(t *testing.T, held []netlink.XfrmPolicy) {
	t.Helper()
	missing := map[string]bool{}
	for _, family := range spdFamilies {
		wildcard := anyNetFor(family)
		for _, dir := range []netlink.Dir{netlink.XFRM_DIR_IN, netlink.XFRM_DIR_OUT} {
			missing[fmt.Sprintf("%v src %v dst %v", dir, wildcard, wildcard)] = true
		}
	}
	for i := range held {
		p := &held[i]
		selector := fmt.Sprintf("%v src %v dst %v", p.Dir, p.Src, p.Dst)
		if !missing[selector] {
			t.Fatalf("the kernel holds an entry that is no part of the final entry, or holds one twice: %s\nthe whole dump:\n%s", selector, finalEntryRows(held))
		}
		delete(missing, selector)
		if p.Action != netlink.XFRM_POLICY_BLOCK || p.Priority != dataplane.PriorityUnmatched {
			t.Fatalf("the kernel holds %s with action %v at priority %d, want block at %d", selector, p.Action, p.Priority, dataplane.PriorityUnmatched)
		}
		if p.Proto != 0 || p.Ifindex != 0 || p.Ifid != 0 || len(p.Tmpls) != 0 {
			t.Fatalf("the kernel holds a narrower entry than the final one:\n%s", finalEntryRows(held))
		}
	}
	if len(missing) != 0 {
		t.Fatalf("the timed pass left these parts of the final entry out of the kernel: %v\nthe whole dump:\n%s", missing, finalEntryRows(held))
	}
}

// finalEntryKernelDump answers every policy the kernel holds in the test's namespace. The
// calling thread MUST have the effective CAP_NET_ADMIN, which the kernel asks of a dump too.
func finalEntryKernelDump(t *testing.T) []netlink.XfrmPolicy {
	t.Helper()
	policies, err := netlink.XfrmPolicyList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatalf("dump the kernel's SPD: %v", err)
	}
	return policies
}

// finalEntryRows writes each policy of held on a line of its own, the kernel's index
// included, in a fixed order, so two dumps of one SPD read the same.
func finalEntryRows(held []netlink.XfrmPolicy) string {
	rows := make([]string, 0, len(held))
	for i := range held {
		p := &held[i]
		rows = append(rows, fmt.Sprintf("  %v src %v dst %v proto %d %v priority %d ifindex %d if_id %d templates %d icmp %t index %d",
			p.Dir, p.Src, p.Dst, p.Proto, p.Action, p.Priority, p.Ifindex, p.Ifid, len(p.Tmpls), p.ICMP, p.Index))
	}
	slices.Sort(rows)
	return strings.Join(rows, "\n")
}

// finalEntryForwardDefault answers what the kernel does with forwarded traffic no policy
// matches in the test's namespace. The answer opens with one octet for each direction, in
// the order in, fwd, out.
func finalEntryForwardDefault(t *testing.T) uint8 {
	t.Helper()
	req := nl.NewNetlinkRequest(finalEntryGetDefault, unix.NLM_F_REQUEST)
	req.AddRawData([]byte{0, 0, 0})
	messages, err := req.Execute(unix.NETLINK_XFRM, finalEntryGetDefault)
	if err != nil {
		t.Fatalf("read the namespace's XFRM defaults: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("the kernel answered %d messages for its XFRM defaults, want 1", len(messages))
	}
	if len(messages[0]) < 3 {
		t.Fatalf("the kernel answered %d octets for its XFRM defaults, want at least 3", len(messages[0]))
	}
	return messages[0][1]
}

// finalEntrySetNetAdmin sets or clears the effective CAP_NET_ADMIN of the calling thread
// alone, and reads it back. The permitted bit stays, which is what lets the thread raise the
// effective one again. The caller MUST have locked its goroutine to the thread.
func finalEntrySetNetAdmin(effective bool) error {
	const netAdmin = uint32(1) << unix.CAP_NET_ADMIN
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	if err := unix.Capget(&header, &data[0]); err != nil {
		return fmt.Errorf("capget: %w", err)
	}
	if data[0].Permitted&netAdmin == 0 {
		return errors.New("the thread has no CAP_NET_ADMIN in its permitted set")
	}
	data[0].Effective &^= netAdmin
	if effective {
		data[0].Effective |= netAdmin
	}
	if err := unix.Capset(&header, &data[0]); err != nil {
		return fmt.Errorf("capset: %w", err)
	}
	if err := unix.Capget(&header, &data[0]); err != nil {
		return fmt.Errorf("capget after capset: %w", err)
	}
	if got := data[0].Effective&netAdmin != 0; got != effective {
		return fmt.Errorf("the effective CAP_NET_ADMIN reads %t after it was set to %t", got, effective)
	}
	return nil
}
