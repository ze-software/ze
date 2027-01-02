//go:build integration && linux

// Related: kernel_rules_linux.go -- RemoveKernelRules
// Related: rules_sign_linux.go -- the sign, and how an engine waits for it
// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-1, AC-2: the removal takes every rule
// of Ze's IPsec and the SAs that one of them names, and nothing else, and lets the kernel
// forward by default. An engine that starts meanwhile waits for it.
// PREVENTS: the loss of a policy of another program or of OSPFv3, and a router that still
// drops what it forwards after the rules went.
// The integration tag is there because the proof is about the kernel that Ze ships, which the
// guest boots, and not about that of the machine that builds.

package dataplane

import (
	"net"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/test/userns"
)

func TestHoldRemoveTakesZesOwnAlone(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	shortenRulesWatch(t)
	local, peer, stranger := net.ParseIP("10.77.0.1"), net.ParseIP("10.77.0.2"), net.ParseIP("10.77.0.3")
	b := &xfrmBackend{}
	install := func(what string, p SPParams) {
		t.Helper()
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("install %s: %v", what, err)
		}
	}
	installSA := func(spi uint32, src, dst net.IP) {
		t.Helper()
		if err := b.InstallSA(SAParams{
			SPI: spi, Src: src, Dst: dst, Proto: ProtoESP, Mode: ModeTunnel, ReqID: 1,
			EncAlgo: "aes256", EncKey: make([]byte, 32), AuthAlgo: "sha256", AuthKey: make([]byte, 32),
		}); err != nil {
			t.Fatalf("install the SA %#x: %v", spi, err)
		}
	}
	// What an engine with `unmatched discard` and one tunnel leaves when it is killed.
	if _, err := b.ApplyForwardDefault(SPActionDiscard); err != nil {
		t.Fatal(err)
	}
	ours, theirs := mustCIDR(t, "198.18.10.0/24"), mustCIDR(t, "198.18.20.0/24")
	tunnel := SPParams{
		Src: ours, Dst: theirs, Dir: SADirOut, Proto: ProtoESP, Mode: ModeTunnel, ReqID: 1, Priority: 1000,
		TunnelSrc: local, TunnelDst: peer, Owner: "branch", Role: PolicyRoleChildSA,
	}
	install("the tunnel, out", tunnel)
	tunnel.Src, tunnel.Dst, tunnel.Dir = theirs, ours, SADirIn
	tunnel.TunnelSrc, tunnel.TunnelDst = peer, local
	install("the tunnel, in", tunnel)
	install("a bypass", SPParams{
		Src: ours, Dst: mustCIDR(t, "198.18.30.0/24"), Dir: SADirOut, Action: SPActionBypass, Priority: 900, Role: PolicyRoleOperator,
	})
	install("the final entry", SPParams{
		Src: mustCIDR(t, "0.0.0.0/0"), Dst: mustCIDR(t, "0.0.0.0/0"), Dir: SADirOut, Action: SPActionDiscard,
		Priority: PriorityUnmatched, Role: PolicyRoleCatchAll,
	})
	installSA(0x7e5a0001, local, peer)
	installSA(0x7e5a0002, peer, local)

	// What is not Ze's IPsec.
	install("the entry of OSPFv3", SPParams{
		Src: ours, Dst: mustCIDR(t, "198.18.40.0/24"), Dir: SADirOut, Action: SPActionDiscard, Priority: 50, Role: PolicyRoleOSPFCatchAll,
	})
	putIndexProbe(t, "the policy of another program", indexProbePolicy(t, "198.18.50.0/24", 0))
	installSA(0x7e5a0003, local, stranger)

	removed, err := RemoveKernelRules(func() {})
	if err != nil {
		t.Fatal(err)
	}
	if len(removed.Policies) != 4 || len(removed.SAs) != 2 {
		t.Errorf("the answer lists %d policies and %d SAs, want 4 and 2: %+v", len(removed.Policies), len(removed.SAs), removed)
	}
	if first := removed.Policies[0].Action; first != SPActionBypass {
		t.Errorf("the first rule that went has action %d, want the bypass", first)
	}
	if last := removed.Policies[len(removed.Policies)-1].Action; last != SPActionDiscard {
		t.Errorf("the last rule that went has action %d, want the discard", last)
	}
	if !removed.ForwardingAccepted {
		t.Error("the answer does not say that the kernel forwards by default now")
	}
	left := indexProbesByDst(t)
	if len(left) != 2 {
		t.Errorf("the kernel holds %v, want the policies of OSPFv3 and of the other program", left)
	}
	for _, dst := range []string{"198.18.40.0/24", "198.18.50.0/24"} {
		if _, there := left[dst]; !there {
			t.Errorf("the policy to %s is gone, and it was not Ze's IPsec", dst)
		}
	}
	states, err := netlink.XfrmStateList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || uint32(states[0].Spi) != 0x7e5a0003 {
		t.Errorf("the kernel holds %d SAs, want the one that no rule of Ze names", len(states))
	}
	defaults, err := readXFRMDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if defaults.fwd != xfrmDefaultAccept {
		t.Error("the kernel still drops what it forwards by default")
	}

	again, err := RemoveKernelRules(func() { t.Error("without rules the removal waits, and has nothing to wait for") })
	if err != nil || len(again.Policies)+len(again.SAs) != 0 {
		t.Errorf("a second removal answers %+v, %v, want nothing", again, err)
	}
}

// TestHoldRemoveTakesAPolicyWrittenOverOneOfZe holds a documented limit: the kernel keeps the
// index of the policy that another program replaces, so nothing says that it is not Ze's.
func TestHoldRemoveTakesAPolicyWrittenOverOneOfZe(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	shortenRulesWatch(t)
	const over, beside = "198.18.20.0/24", "198.18.21.0/24"
	putIndexProbe(t, "the rule of a killed Ze", indexProbePolicy(t, over, PolicyIndexFirst+uint32(netlink.XFRM_DIR_OUT)))
	foreign := indexProbePolicy(t, over, 0)
	foreign.Action = netlink.XFRM_POLICY_ALLOW
	putIndexProbe(t, "another program over it", foreign)
	putIndexProbe(t, "another program beside it", indexProbePolicy(t, beside, 0))

	removed, err := RemoveKernelRules(func() {})
	if err != nil {
		t.Fatal(err)
	}
	if len(removed.Policies) != 1 || removed.Policies[0].Action != SPActionBypass {
		t.Errorf("the answer lists %+v, want the policy of the other program, so that a person sees it go", removed.Policies)
	}
	left := indexProbesByDst(t)
	if _, there := left[beside]; !there || len(left) != 1 {
		t.Errorf("the kernel holds %v, want the policy beside alone", left)
	}
}

func TestEngineWaitsForTheRemoval(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	command, err := takeRulesSign(0)
	if err != nil {
		t.Fatal(err)
	}
	b := &xfrmBackend{}
	signed := make(chan struct{})
	go func() {
		defer close(signed)
		b.SignRules(AwaitRulesSign(kernelBackend, RulesSignWait))
	}()
	select {
	case <-signed:
		t.Fatal("the engine did not wait for the command")
	case <-time.After(4 * rulesSignPause):
	}
	command.Close()
	<-signed
	if b.sign == nil {
		t.Fatal("the engine has no sign after the command gave it back")
	}
	holder, held := findRulesHolder()
	if !held || !holder.Trusted {
		t.Errorf("the host sees %+v, held %t, want the engine", holder, held)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if _, held := findRulesHolder(); held {
		t.Error("the sign is still taken after the engine ended")
	}
}
