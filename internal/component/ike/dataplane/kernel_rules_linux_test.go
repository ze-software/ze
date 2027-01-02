// Related: kernel_rules_linux.go -- checkOldKernelRules
// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-3: the doctor reports rules in the
// kernel that no IPsec engine uses, and says so when it cannot tell.
// PREVENTS: a router that drops traffic by rules that nobody names, a false alarm beside a
// running engine, and a silence that reads as "no rules" when Ze may not look.

//go:build linux

package dataplane

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/test/userns"
)

func TestDoctorReportsKernelRulesThatNobodyUses(t *testing.T) {
	some := kernelRules{drops: []netlink.XfrmPolicy{{Index: int(PolicyIndexFirst)}}}
	engine := RulesHolder{PID: 812, Process: "ze", User: "ze", Trusted: true}
	stranger := RulesHolder{PID: 977, Process: "python3", User: "mallory"}
	tests := []struct {
		name     string
		holder   *RulesHolder
		rules    kernelRules
		err      error
		inDaemon bool
		severity diagnostic.Severity
		say      string
		fix      string
	}{
		{name: "nobody uses them", rules: some, severity: diagnostic.SeverityWarning, say: "no IPsec engine uses them",
			fix: "sudo systemctl start ze\nor, to send this traffic without protection:\nsudo ze ipsec hold remove"},
		{name: "a running Ze without IPsec", rules: some, inDaemon: true, severity: diagnostic.SeverityWarning, say: "no IPsec engine uses them",
			fix: "correct `vpn ipsec` and commit\nor, to send this traffic without protection:\nsudo ze ipsec hold remove"},
		{name: "another user has the name", holder: &stranger, rules: some, severity: diagnostic.SeverityWarning,
			say: "process 977 (python3) of user mallory", fix: "ps -fp 977"},
		{name: "no right to read", err: fmt.Errorf("list: %w", unix.EPERM), severity: diagnostic.SeverityInfo,
			say: "cannot read the IPsec rules", fix: "sudo ze doctor"},
		{name: "an engine uses them", holder: &engine, rules: some},
		{name: "an engine, and no right to read", holder: &engine, err: unix.EPERM},
		{name: "a daemon without the right to read", inDaemon: true, err: unix.EPERM},
		{name: "no rules"},
		{name: "another user has the name, and no rules", holder: &stranger},
		{name: "a kernel without XFRM", err: unix.EPROTONOSUPPORT},
		{name: "another failure", err: errors.New("broken")},
	}
	holderAsk, rulesAsk := doctorRulesHolder, doctorKernelRules
	t.Cleanup(func() { doctorRulesHolder, doctorKernelRules = holderAsk, rulesAsk })
	for i := range tests {
		tt := &tests[i]
		t.Run(tt.name, func(t *testing.T) {
			doctorRulesHolder = func() (RulesHolder, bool) {
				if tt.holder == nil {
					return RulesHolder{}, false
				}
				return *tt.holder, true
			}
			doctorKernelRules = func() (kernelRules, error) { return tt.rules, tt.err }
			got := checkOldKernelRules(tt.inDaemon)
			if tt.say == "" {
				if len(got) != 0 {
					t.Fatalf("the doctor reports %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Code != codeDoctorIPsecOldRulesKept || got[0].Severity != tt.severity {
				t.Fatalf("the doctor reports %+v, want one %s", got, tt.severity)
			}
			if !strings.Contains(got[0].Message, tt.say) {
				t.Errorf("the finding does not say %q: %s", tt.say, got[0].Message)
			}
			if got[0].Fix != tt.fix {
				t.Errorf("the fix is %q, want %q", got[0].Fix, tt.fix)
			}
		})
	}
}

// METHOD: an engine starts while the doctor reads the kernel, and makes the rules that it reads.
func TestDoctorReportsNoRulesOfAnEngineThatStarts(t *testing.T) {
	holderAsk, rulesAsk := doctorRulesHolder, doctorKernelRules
	t.Cleanup(func() { doctorRulesHolder, doctorKernelRules = holderAsk, rulesAsk })
	started := false
	doctorRulesHolder = func() (RulesHolder, bool) { return RulesHolder{Trusted: started}, started }
	doctorKernelRules = func() (kernelRules, error) {
		started = true
		return kernelRules{drops: []netlink.XfrmPolicy{{Index: int(PolicyIndexFirst)}}}, nil
	}
	if got := checkOldKernelRules(false); len(got) != 0 {
		t.Errorf("the doctor reports %+v", got)
	}
}

// VALIDATES: a kernel without the request for the forwarding default loses its rules like any
// other, and a refusal of that request leaves the rules that drop for the next try.
// PREVENTS: a host that keeps rules because its kernel is old, and a refusal after which the
// command finds nothing any more although the kernel still drops what it forwards.
// METHOD: a stand-in for the kernel. The namespace keeps the sign apart from that of the host.
func TestRemovalAndTheForwardingDefault(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	shortenRulesWatch(t)
	list, del, read := xfrmPolicyList, xfrmPolicyDel, xfrmDefaultsRead
	t.Cleanup(func() { xfrmPolicyList, xfrmPolicyDel, xfrmDefaultsRead = list, del, read })
	hosts := mustCIDR(t, "198.18.10.0/24")
	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) {
		return []netlink.XfrmPolicy{
			{Src: hosts, Dst: hosts, Index: int(PolicyIndexFirst), Action: netlink.XFRM_POLICY_ALLOW},
			{Src: hosts, Dst: hosts, Index: int(PolicyIndexFirst + policyIndexStep), Action: netlink.XFRM_POLICY_BLOCK},
		}, nil
	}
	for name, tt := range map[string]struct {
		answer  error
		refused bool
		gone    int
	}{
		"an old kernel":  {answer: fmt.Errorf("read: %w", unix.EINVAL), gone: 2},
		"no right to it": {answer: fmt.Errorf("read: %w", unix.EPERM), refused: true, gone: 1},
	} {
		deletes := 0
		xfrmPolicyDel = func(*netlink.XfrmPolicy) error { deletes++; return nil }
		xfrmDefaultsRead = func() (xfrmPolicyDefaults, error) { return xfrmPolicyDefaults{}, tt.answer }
		removed, err := RemoveKernelRules(func() {})
		if (err != nil) != tt.refused {
			t.Errorf("%s: the removal answers %v", name, err)
		}
		if deletes != tt.gone || len(removed.Policies) != tt.gone {
			t.Errorf("%s: %d rules went and %d are listed, want %d", name, deletes, len(removed.Policies), tt.gone)
		}
		if removed.ForwardingAccepted {
			t.Errorf("%s: the answer claims a new forwarding default", name)
		}
	}
}

// METHOD: a kernel whose policies are at the end of the range, one of them at the front too.
func TestPolicyIndexGoesAroundPastThoseInUse(t *testing.T) {
	old := xfrmPolicyList
	t.Cleanup(func() { xfrmPolicyList = old })
	last := PolicyIndexLast - policyIndexStep + 1
	lists := 0
	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) {
		lists++
		return []netlink.XfrmPolicy{
			{Index: 8}, {Index: int(PolicyIndexFirst) + 1}, {Index: int(last - policyIndexStep)},
		}, nil
	}
	var x policyIndexes
	for i, want := range []uint32{last, PolicyIndexFirst + policyIndexStep, PolicyIndexFirst + 2*policyIndexStep} {
		got, err := x.take(netlink.XFRM_DIR_OUT)
		if err != nil {
			t.Fatal(err)
		}
		if got != want+uint32(netlink.XFRM_DIR_OUT) {
			t.Errorf("index %d of this Ze is %d, want %d", i+1, got, want+uint32(netlink.XFRM_DIR_OUT))
		}
		if !PolicyIndexIsZes(got) {
			t.Errorf("index %d is outside the range", got)
		}
	}
	if lists != 2 {
		t.Errorf("the kernel was listed %d times, want once at the start and once at the end of the range", lists)
	}
}

// shortenRulesWatch makes the removal watch for a moment, in a test that is not about the watch.
func shortenRulesWatch(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { rulesWatch = RulesWatch })
	rulesWatch = rulesSignPause
}

// VALIDATES: AC-2: a removal stops before an engine that waits for the sign gives up, and gives
// the sign back. What is left is there for the next run.
// PREVENTS: a slow removal that takes out the rules of an engine that started meanwhile.
// METHOD: the clock of the limit runs out during the first delete.
func TestRemovalStopsAtItsLimit(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	if rulesWorkMax >= RulesSignWait {
		t.Errorf("a removal works for %s, and an engine waits for %s only", rulesWorkMax, RulesSignWait)
	}
	shortenRulesWatch(t)
	list, del, now := xfrmPolicyList, xfrmPolicyDel, rulesNow
	t.Cleanup(func() { xfrmPolicyList, xfrmPolicyDel, rulesNow = list, del, now })
	clock := time.Now()
	rulesNow = func() time.Time { return clock }
	hosts := mustCIDR(t, "198.18.10.0/24")
	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) {
		rule := netlink.XfrmPolicy{Src: hosts, Dst: hosts, Index: int(PolicyIndexFirst), Action: netlink.XFRM_POLICY_ALLOW}
		return []netlink.XfrmPolicy{rule, rule, rule}, nil
	}
	deletes := 0
	xfrmPolicyDel = func(*netlink.XfrmPolicy) error {
		deletes++
		clock = clock.Add(rulesWorkMax)
		return nil
	}

	removed, err := RemoveKernelRules(func() {})
	if !errors.Is(err, errRulesWorkOver) {
		t.Errorf("the removal answers %v, want that it gives way", err)
	}
	if deletes != 1 || len(removed.Policies) != 1 {
		t.Errorf("%d deletes, and %d rules listed, want one of each", deletes, len(removed.Policies))
	}
	// The two other changes of the kernel, each begun after the limit.
	over := workTime{end: clock}
	writes := 0
	read, write := xfrmDefaultsRead, xfrmDefaultWrite
	states, stateDel := xfrmStateList, xfrmStateDel
	t.Cleanup(func() {
		xfrmDefaultsRead, xfrmDefaultWrite = read, write
		xfrmStateList, xfrmStateDel = states, stateDel
	})
	xfrmDefaultsRead = func() (xfrmPolicyDefaults, error) { return xfrmPolicyDefaults{fwd: xfrmDefaultBlock}, nil }
	xfrmDefaultWrite = func(xfrmDefaultAction) error { writes++; return nil }
	xfrmStateList = func(int) ([]netlink.XfrmState, error) {
		return []netlink.XfrmState{{Src: hosts.IP, Dst: hosts.IP, Mode: netlink.XFRM_MODE_TUNNEL}}, nil
	}
	xfrmStateDel = func(*netlink.XfrmState) error { writes++; return nil }
	tunnel := netlink.XfrmPolicy{Tmpls: []netlink.XfrmPolicyTmpl{{Src: hosts.IP, Dst: hosts.IP, Mode: netlink.XFRM_MODE_TUNNEL}}}
	if err := removed.acceptForwarding(over); !errors.Is(err, errRulesWorkOver) {
		t.Errorf("after the limit the forwarding default answers %v", err)
	}
	if err := removed.takeSAsOf(over, []netlink.XfrmPolicy{tunnel}); !errors.Is(err, errRulesWorkOver) {
		t.Errorf("after the limit the SAs answer %v", err)
	}
	if writes != 0 {
		t.Errorf("%d changes of the kernel after the limit", writes)
	}
	if holder, held := findRulesHolder(); held {
		t.Errorf("%s still has the sign", holder)
	}
}

// VALIDATES: an engine that starts beside another holder takes the sign soon after that one ends,
// and early enough for the watch of the command.
// PREVENTS: a running engine whose rules a command takes out.
func TestEngineGetsTheSignAfterTheOtherHolder(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	stranger, err := takeRulesSign(0)
	if err != nil {
		t.Fatal(err)
	}
	b := &xfrmBackend{}
	b.SignRules(AwaitRulesSign(kernelBackend, 0))
	// sleep(no-signal): a try that fails shows nowhere. The other holder stays past the first try of the engine, so that the
	// engine gets the sign only when it goes on after a try that failed.
	time.Sleep(rulesSignRetry + rulesSignRetry/2)
	if b.sign.listening() != nil {
		t.Fatal("two processes have the sign")
	}
	stranger.Close()
	if _, held := watchRulesSign(RulesWatch / 2); !held {
		t.Error("the engine has no sign, and half of the time that the command watches is over")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if _, held := findRulesHolder(); held {
		t.Error("the sign is still taken after the engine ended")
	}
}

// VALIDATES: the close of a sign that was never taken ends its goroutine.
// PREVENTS: a closed backend that takes the sign later, so that no command works any more.
func TestCloseEndsTheTriesForTheSign(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	stranger, err := takeRulesSign(0)
	if err != nil {
		t.Fatal(err)
	}
	sign := AwaitRulesSign(kernelBackend, 0)
	sign.Close()
	select {
	case <-sign.done:
	default:
		t.Error("the close returned, and the goroutine runs on")
	}
	stranger.Close()
	if holder, held := watchRulesSign(2 * rulesSignRetry); held {
		t.Errorf("%s took the sign after its close", holder)
	}
}
