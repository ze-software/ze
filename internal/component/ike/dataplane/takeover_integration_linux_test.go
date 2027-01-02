//go:build integration && linux

// Related: takeover_linux.go -- the takeover of the kernel backend
// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-2, AC-4, AC-6 and AC-8 in the kernel that
// Ze ships: the next engine finds the rules of a killed one, its SAs go before the first rule, a rule
// with an old selector stays although it has the old index, whatever the selector names, the rest
// goes in the order of the settlement, and a stop leaves nothing. Beside a running engine it changes
// nothing.
// PREVENTS: a takeover that deletes the rule that it just wrote, because both have one index, and a
// second Ze that sends the traffic of the first one in the clear.

package dataplane

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/test/userns"
)

// heldRule is what a test compares of a policy in the kernel.
type heldRule struct {
	index    int
	action   netlink.PolicyAction
	priority int
}

// rulesInKernel answers each policy of the kernel, by the selector as the ledger has it.
func rulesInKernel(t *testing.T) map[policySelectorKey]heldRule {
	t.Helper()
	policies, err := netlink.XfrmPolicyList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatalf("list the policies: %v", err)
	}
	reader := &xfrmBackend{}
	held := make(map[policySelectorKey]heldRule, len(policies))
	for i := range policies {
		p := &policies[i]
		held[reader.oldPolicyKey(p)] = heldRule{index: p.Index, action: p.Action, priority: p.Priority}
	}
	return held
}

func statesInKernel(t *testing.T) int {
	t.Helper()
	held, err := netlink.XfrmStateList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatalf("list the SAs: %v", err)
	}
	return len(held)
}

func forwardDefaultInKernel(t *testing.T) xfrmDefaultAction {
	t.Helper()
	defaults, err := readXFRMDefaults()
	if err != nil {
		t.Fatal(err)
	}
	return defaults.fwd
}

func installInKernel(t *testing.T, b *xfrmBackend, entries ...SPParams) {
	t.Helper()
	for i := range entries {
		if err := b.InstallPolicy(entries[i]); err != nil {
			t.Fatalf("install the entry %d, %s -> %s: %v", i, entries[i].Src, entries[i].Dst, err)
		}
	}
}

func kernelEntry(t *testing.T, dst string, role PolicyRole, action SPAction, priority int) SPParams {
	t.Helper()
	return SPParams{Src: mustCIDR(t, "198.18.10.0/24"), Dst: mustCIDR(t, dst), Dir: SADirOut,
		Action: action, Priority: priority, Role: role}
}

// kernelTunnel is the tunnel entry of owner, and kernelHold its hold.
func kernelTunnel(t *testing.T, owner, dst string, reqID uint32) SPParams {
	t.Helper()
	p := kernelEntry(t, dst, PolicyRoleChildSA, SPActionProtect, 1000)
	p.Proto, p.Mode, p.ReqID, p.Owner = ProtoESP, ModeTunnel, reqID, owner
	p.TunnelSrc, p.TunnelDst = net.ParseIP("10.77.0.1"), net.ParseIP("10.77.0.2")
	return p
}

func kernelHold(t *testing.T, owner, dst string) SPParams {
	t.Helper()
	p := kernelEntry(t, dst, PolicyRoleTunnelHold, SPActionDiscard, PriorityTunnelHold)
	p.Owner = owner
	return p
}

// installKernelSA puts the outbound SA of a tunnel with the reqid 1 in.
func installKernelSA(t *testing.T, b *xfrmBackend) {
	t.Helper()
	if err := b.InstallSA(SAParams{SPI: 0x7e5a0001, Src: net.ParseIP("10.77.0.1"), Dst: net.ParseIP("10.77.0.2"),
		Proto: ProtoESP, Mode: ModeTunnel, ReqID: 1,
		EncAlgo: "aes256", EncKey: make([]byte, 32), AuthAlgo: "sha256", AuthKey: make([]byte, 32)}); err != nil {
		t.Fatal(err)
	}
	if statesInKernel(t) != 1 {
		t.Fatal("the kernel holds no SA, so the test proves nothing")
	}
}

// finalsOfBothFamilies is the final entry of Ze in the kernel: in and out, for IPv4 and IPv6.
func finalsOfBothFamilies(t *testing.T, action SPAction) []SPParams {
	t.Helper()
	four, six := finalCatchAll(action), finalCatchAll(action)
	wide := mustCIDR(t, "::/0")
	for i := range six {
		six[i].Src, six[i].Dst = wide, wide
	}
	return slices.Concat(four, six)
}

// METHOD: one backend writes what an engine with `unmatched discard` and a tunnel has, and is
// dropped as by a kill. A second backend does the steps of a start and of a stop.
func TestLinuxTakeover(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const behind, bypassed, ospfNet = "198.18.20.0/24", "198.18.30.0/24", "198.18.40.0/24"
	killed := &xfrmBackend{}
	if _, err := killed.ApplyForwardDefault(SPActionDiscard); err != nil {
		t.Fatal(err)
	}
	installInKernel(t, killed, kernelTunnel(t, "branch", behind, 1),
		kernelEntry(t, bypassed, PolicyRoleOperator, SPActionBypass, 900),
		kernelEntry(t, ospfNet, PolicyRoleOSPFCatchAll, SPActionDiscard, 50))
	installKernelSA(t, killed)

	next := &xfrmBackend{}
	tookOver, err := next.HoldTunnels(nil, nil)
	if err != nil || !tookOver {
		t.Fatalf("the takeover answers %t, %v", tookOver, err)
	}
	if statesInKernel(t) != 0 {
		t.Error("the SA of the killed engine is there when the first rule goes in")
	}
	if _, err := next.ApplyForwardDefault(SPActionDiscard); err != nil {
		t.Fatal(err)
	}
	if err := next.RemoveOldPasses(); err != nil {
		t.Fatal(err)
	}
	hold := kernelHold(t, "branch", behind)
	before := indexProbesByDst(t)[behind]
	installInKernel(t, next, hold)
	if outcome := next.SettleOldRules(); outcome.TryAgain() {
		t.Errorf("the settlement answers %+v", outcome)
	}
	left := indexProbesByDst(t)
	if left[behind] != before || len(left) != 2 {
		t.Errorf("the kernel holds %v, want the hold with the index %d of the old tunnel, and the entry of OSPFv3", left, before)
	}

	if err := next.RemovePolicyParams(hold); err != nil {
		t.Fatal(err)
	}
	if err := next.ReleaseForwardDefault(); err != nil {
		t.Fatal(err)
	}
	if left = indexProbesByDst(t); len(left) != 1 {
		t.Errorf("after the stop the kernel holds %v, want the entry of OSPFv3 alone", left)
	}
	if forwardDefaultInKernel(t) != xfrmDefaultAccept {
		t.Error("after the stop the kernel still drops what it forwards by default")
	}
}

// METHOD: the selector of an old rule comes back from the kernel in another form than Ze wrote it.
// A killed engine leaves the final entries of both families, and two entries with a port and two
// with an ICMP type. The next engine asks for the final entries, now as a bypass, and for one of
// each two. So each old rule is known by what it names, or the wrong one goes.
func TestLinuxTakeoverKnowsEachSelector(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	https := func(dst string) SPParams {
		p := kernelEntry(t, dst, PolicyRoleOperator, SPActionBypass, 900)
		p.UpperProto, p.DstPort = 6, ExactPortMatch(443)
		return p
	}
	echo := func(dst string) SPParams {
		p := kernelEntry(t, dst, PolicyRoleOperator, SPActionDiscard, 950)
		p.UpperProto, p.SrcPort, p.DstPort = 1, ExactPortMatch(8), ExactPortMatch(0)
		return p
	}
	const stays, gone = "198.18.20.0/24", "198.18.30.0/24"
	killed := &xfrmBackend{}
	installInKernel(t, killed, finalsOfBothFamilies(t, SPActionDiscard)...)
	installInKernel(t, killed, https(stays), https(gone), echo(stays), echo(gone))
	before := rulesInKernel(t)
	if len(before) != 8 {
		t.Fatalf("the kernel holds %d rules, want 8, so the test proves nothing", len(before))
	}

	operator := []SPParams{https(stays), echo(stays)}
	next := &xfrmBackend{}
	if tookOver, err := next.HoldTunnels(nil, operator); err != nil || !tookOver {
		t.Fatalf("the takeover answers %t, %v", tookOver, err)
	}
	finals := finalsOfBothFamilies(t, SPActionBypass)
	installInKernel(t, next, finals...)
	installInKernel(t, next, operator...)
	if err := next.RemoveOldPasses(); err != nil {
		t.Fatal(err)
	}
	if outcome := next.SettleOldRules(); outcome.TryAgain() || outcome.Entries != 2 {
		t.Errorf("the settlement answers %+v, want that 2 rules went", outcome)
	}

	after := rulesInKernel(t)
	wanted := slices.Concat(finals, operator)
	for i := range wanted {
		p := &wanted[i]
		action := netlink.XFRM_POLICY_ALLOW
		if p.Action == SPActionDiscard {
			action = netlink.XFRM_POLICY_BLOCK
		}
		old := before[policyKey(*p)]
		if got := after[policyKey(*p)]; got.action != action || got.index != old.index || got.index == 0 {
			t.Errorf("%s -> %s is %+v after the takeover, want the action %v at the index %d of before", p.Src, p.Dst, got, action, old.index)
		}
	}
	if len(after) != len(wanted) {
		t.Errorf("the kernel holds %d rules, want the %d of the configuration: %v", len(after), len(wanted), after)
	}
}

// wholeRulesInKernel answers each policy of the kernel with everything that the library reads of
// it, except for its index.
func wholeRulesInKernel(t *testing.T) map[policySelectorKey]string {
	t.Helper()
	policies, err := netlink.XfrmPolicyList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatalf("list the policies: %v", err)
	}
	reader := &xfrmBackend{}
	held := make(map[policySelectorKey]string, len(policies))
	for i := range policies {
		policies[i].Index = 0
		held[reader.oldPolicyKey(&policies[i])] = fmt.Sprintf("%+v icmp=%t", policies[i], policies[i].ICMP)
	}
	return held
}

// METHOD: a commit is refused after the takeover had settled, and before the engine was in service.
// The killed engine left one entry of each kind: the final entries of both families, a tunnel, a
// hold, a port and an ICMP type. The refused configuration keeps none of them as it was: some are
// gone, one has the other action, and one is new. Then the kernel is asked for all of it again.
// MUTATION: leave before.tunnels out of the loop in LeaveOldRules, and the tunnel is missing.
func TestRefusedFirstCommitGivesTheKernelItsOldRulesBack(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	https := func(action SPAction) SPParams {
		p := kernelEntry(t, "198.18.30.0/24", PolicyRoleOperator, action, 900)
		p.UpperProto, p.DstPort = 6, ExactPortMatch(443)
		return p
	}
	echo := kernelEntry(t, "198.18.31.0/24", PolicyRoleOperator, SPActionDiscard, 950)
	echo.UpperProto, echo.SrcPort, echo.DstPort = 1, ExactPortMatch(8), ExactPortMatch(0)
	killed := &xfrmBackend{}
	installInKernel(t, killed, finalsOfBothFamilies(t, SPActionDiscard)...)
	installInKernel(t, killed, kernelTunnel(t, "branch", "198.18.20.0/24", 1), kernelHold(t, "away", "198.18.21.0/24"), https(SPActionBypass), echo)
	before, forward := wholeRulesInKernel(t), forwardDefaultInKernel(t)

	operator := []SPParams{https(SPActionDiscard), kernelEntry(t, "198.18.32.0/24", PolicyRoleOperator, SPActionBypass, 910)}
	refused := &xfrmBackend{}
	if tookOver, err := refused.HoldTunnels(nil, operator); err != nil || !tookOver {
		t.Fatalf("the takeover answers %t, %v", tookOver, err)
	}
	installInKernel(t, refused, finalsOfBothFamilies(t, SPActionBypass)...)
	installInKernel(t, refused, operator...)
	if err := refused.RemoveOldPasses(); err != nil {
		t.Fatal(err)
	}
	refused.SettleOldRules()
	if changed := wholeRulesInKernel(t); maps.Equal(changed, before) {
		t.Fatal("the refused configuration changed nothing, so the test proves nothing")
	}

	if stays, err := refused.LeaveOldRules(); err != nil || !stays {
		t.Fatalf("the end answers %t, %v, want that the old rules stay", stays, err)
	}
	after := wholeRulesInKernel(t)
	for key, want := range before {
		if got := after[key]; got != want {
			t.Errorf("an old rule came back as\n%s\nwant\n%s", got, want)
		}
	}
	if len(after) != len(before) {
		t.Errorf("the kernel holds %d rules, want the %d of before: %v", len(after), len(before), after)
	}
	if got := forwardDefaultInKernel(t); got != forward {
		t.Errorf("the forwarding default is %v, want %v as before", got, forward)
	}
}

// METHOD: the file changed between two engines. One of two tunnels is gone, so are a tunnel that was
// down, a bypass of order 900 and a discard of order 950. The requests to the kernel are written
// down on their way.
func TestLinuxTakeoverWithAChangedFile(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const stays, gone, away, bypassed, dropped = "198.18.20.0/24", "198.18.21.0/24", "198.18.22.0/24", "198.18.30.0/24", "198.18.31.0/24"
	killed := &xfrmBackend{}
	installInKernel(t, killed, kernelEntry(t, dropped, PolicyRoleOperator, SPActionDiscard, 950),
		kernelTunnel(t, "gone", gone, 2), kernelHold(t, "away", away), kernelTunnel(t, "stays", stays, 1),
		kernelEntry(t, bypassed, PolicyRoleOperator, SPActionBypass, 900))

	var events []string
	update, del := xfrmPolicyUpdate, xfrmPolicyDel
	t.Cleanup(func() { xfrmPolicyUpdate, xfrmPolicyDel = update, del })
	xfrmPolicyUpdate = func(p *netlink.XfrmPolicy) error {
		events = append(events, "put "+p.Dst.String())
		return update(p)
	}
	xfrmPolicyDel = func(p *netlink.XfrmPolicy) error {
		events = append(events, "delete "+p.Dst.String())
		return del(p)
	}

	next := &xfrmBackend{}
	if tookOver, err := next.HoldTunnels(nil, nil); err != nil || !tookOver {
		t.Fatalf("the takeover answers %t, %v", tookOver, err)
	}
	if err := next.RemoveOldPasses(); err != nil {
		t.Fatal(err)
	}
	installInKernel(t, next, kernelHold(t, "stays", stays))
	if outcome := next.SettleOldRules(); outcome.TryAgain() {
		t.Errorf("the settlement answers %+v", outcome)
	}

	// The two that drop come last, and it does not matter which of them is first.
	if len(events) == 5 {
		slices.Sort(events[3:])
	}
	want := []string{"delete " + bypassed, "put " + stays, "delete " + gone, "delete " + away, "delete " + dropped}
	if !slices.Equal(events, want) {
		t.Errorf("the kernel was asked for\n got %q\nwant %q", events, want)
	}
	if left := indexProbesByDst(t); len(left) != 1 || left[stays] == 0 {
		t.Errorf("the kernel holds %v, want the hold of the tunnel that stays", left)
	}
}

// METHOD: an engine with the real sign runs with a tunnel, its SA, a bypass and the final entries. A
// second backend does every step of a start and of a stop beside it. Then the first one ends, as by a
// kill, and the second one tries again.
func TestTakeoverBesideARunningEngineInTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const behind, bypassed = "198.18.20.0/24", "198.18.30.0/24"
	running := &xfrmBackend{}
	running.SignRules(AwaitRulesSign(kernelBackend, time.Second))
	if !running.sign.taken() {
		t.Fatal("the first engine did not get the sign, so the test proves nothing")
	}
	if _, err := running.ApplyForwardDefault(SPActionDiscard); err != nil {
		t.Fatal(err)
	}
	finals := finalsOfBothFamilies(t, SPActionDiscard)
	installInKernel(t, running, finals...)
	installInKernel(t, running, kernelTunnel(t, "branch", behind, 1), kernelEntry(t, bypassed, PolicyRoleOperator, SPActionBypass, 900))
	installKernelSA(t, running)
	before := rulesInKernel(t)

	second := &xfrmBackend{}
	_, err := second.HoldTunnels(nil, nil)
	inUse, named := errors.AsType[*RulesInUseError](err)
	if !errors.Is(err, ErrTakeoverWaits) || !named {
		t.Fatalf("the takeover answers %v, want that it waits for the engine that runs", err)
	}
	if inUse.Holder.PID != os.Getpid() || !inUse.Holder.Trusted {
		t.Errorf("the takeover names %+v, want the process %d", inUse.Holder, os.Getpid())
	}
	mine := slices.Concat(finalsOfBothFamilies(t, SPActionBypass), []SPParams{kernelHold(t, "branch", behind)})
	for i := range mine {
		if err := second.InstallPolicy(mine[i]); !errors.Is(err, ErrTakeoverWaits) {
			t.Errorf("the entry %d answers %v, want that it waits", i, err)
		}
	}
	if _, err := second.ApplyForwardDefault(SPActionBypass); !errors.Is(err, ErrTakeoverWaits) {
		t.Errorf("the forwarding default answers %v, want that it waits", err)
	}
	if err := second.RemoveOldPasses(); !errors.Is(err, ErrTakeoverWaits) {
		t.Errorf("round 1 answers %v, want that it waits", err)
	}
	if outcome := second.SettleOldRules(); !outcome.Waiting {
		t.Errorf("the settlement answers %+v, want that it waits", outcome)
	}
	for i := range finals {
		if err := second.RemovePolicyParams(finals[i]); err != nil {
			t.Errorf("the final entry %d answers %v at the stop", i, err)
		}
	}
	if err := second.ReleaseForwardDefault(); err != nil {
		t.Error(err)
	}
	if after := rulesInKernel(t); !maps.Equal(after, before) {
		t.Errorf("the rules of the running engine changed from\n%v\nto\n%v", before, after)
	}
	if statesInKernel(t) != 1 || forwardDefaultInKernel(t) != xfrmDefaultBlock {
		t.Errorf("the running engine has %d SAs and the forwarding default %d", statesInKernel(t), forwardDefaultInKernel(t))
	}

	if err := running.Close(); err != nil {
		t.Fatal(err)
	}
	if tookOver, err := second.HoldTunnels(nil, nil); err != nil || !tookOver {
		t.Fatalf("after the other engine ended the takeover answers %t, %v", tookOver, err)
	}
	if err := second.RemoveOldPasses(); err != nil {
		t.Error(err)
	}
	if outcome := second.SettleOldRules(); outcome.TryAgain() {
		t.Errorf("the settlement answers %+v", outcome)
	}
	if left := rulesInKernel(t); len(left) != 0 || statesInKernel(t) != 0 {
		t.Errorf("the kernel still holds %v and %d SAs of the engine that ended", left, statesInKernel(t))
	}
}
