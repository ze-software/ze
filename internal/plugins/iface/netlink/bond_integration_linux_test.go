//go:build integration && linux

// Design: docs/architecture/iface/management.md -- real-kernel bonding and LACP integration tests
// Related: bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember
// Related: bond_rtnetlink_linux.go -- raw rtnetlink bond attribute encoding and decoding
// Related: kernelcap_linux.go -- bondInterfaceProbe
// Related: show_linux.go -- GetInterface, ListInterfaces

package ifacenetlink

import (
	"errors"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	bondTestPollInterval = 100 * time.Millisecond
	bondTestLACPTimeout  = 15 * time.Second
	bondTestStateTimeout = 5 * time.Second

	lacpFlagCollecting   = "collecting"
	lacpFlagDistributing = "distributing"

	bondModeActiveBackup = "active-backup"
	bondLACPRateFast     = "fast"
	bondLACPModePassive  = "passive"
)

// withBondNetNS runs fn inside a fresh anonymous network namespace with a new
// netlinkBackend. Every caller runs userns.Enter first, which grants
// CAP_NET_ADMIN inside the user namespace.
func withBondNetNS(t *testing.T, fn func(b *netlinkBackend)) {
	t.Helper()
	runtime.LockOSThread()
	unlocked := false
	unlock := func() {
		if !unlocked {
			runtime.UnlockOSThread()
			unlocked = true
		}
	}

	origNS, err := netns.Get()
	if err != nil {
		unlock()
		t.Fatalf("get current namespace: %v", err)
	}
	newNS, err := netns.New()
	if err != nil {
		origNS.Close() //nolint:errcheck // best-effort cleanup
		unlock()
		t.Fatalf("create local namespace: %v", err)
	}
	t.Cleanup(func() {
		if setErr := netns.Set(origNS); setErr != nil {
			t.Errorf("restore original namespace: %v", setErr)
		}
		origNS.Close() //nolint:errcheck // best-effort cleanup
		newNS.Close()  //nolint:errcheck // best-effort cleanup
		unlock()
	})

	b := &netlinkBackend{}
	// Registered after namespace restore so LIFO cleanup closes b inside newNS.
	t.Cleanup(func() {
		if closeErr := b.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	fn(b)
}

// newPeerNetNS creates an isolated anonymous network namespace on a dedicated
// locked OS thread that exits without unlocking, preventing other goroutines
// from being scheduled into peer.
func newPeerNetNS(t *testing.T) netns.NsHandle {
	t.Helper()
	type nsResult struct {
		ns  netns.NsHandle
		err error
	}
	ch := make(chan nsResult, 1)
	go func() {
		runtime.LockOSThread()
		peer, err := netns.New()
		if err != nil {
			runtime.UnlockOSThread()
			ch <- nsResult{err: err}
			return
		}
		// Keep the OS thread locked while returning so the runtime destroys it
		// instead of scheduling another goroutine into peer.
		ch <- nsResult{ns: peer}
	}()
	res := <-ch
	if res.err != nil {
		t.Fatalf("create peer namespace: %v", res.err)
	}
	t.Cleanup(func() {
		res.ns.Close() //nolint:errcheck // best-effort cleanup
	})
	return res.ns
}

func createBondOrSkip(t *testing.T, b *netlinkBackend, spec iface.BondSpec) {
	t.Helper()
	err := b.CreateBond(spec)
	if err == nil {
		return
	}
	if errors.Is(err, unix.EOPNOTSUPP) {
		t.Skipf("kernel lacks CONFIG_BONDING: %v", err)
	}
	t.Fatalf("CreateBond(%q): %v", spec.Name, err)
}

func addVethPairLocal(t *testing.T, localName, peerName string) {
	t.Helper()
	veth := &netlink.Veth{
		Name:     localName,
		PeerName: peerName,
	}
	if err := netlink.LinkAdd(veth); err != nil {
		t.Fatalf("add veth pair %s<->%s: %v", localName, peerName, err)
	}
}

func addVethPairAcrossNS(t *testing.T, localName, peerName string, peerNS netns.NsHandle) {
	t.Helper()
	addVethPairLocal(t, localName, peerName)
	peer, err := netlink.LinkByName(peerName)
	if err != nil {
		t.Fatalf("lookup peer veth %q: %v", peerName, err)
	}
	if err := netlink.LinkSetNsFd(peer, int(peerNS)); err != nil {
		t.Fatalf("move %q to peer namespace: %v", peerName, err)
	}
}

func linkSetUpLocal(t *testing.T, name string) {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("lookup %q: %v", name, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatalf("set %q up: %v", name, err)
	}
}

func pollBondUntil(t *testing.T, timeout time.Duration, desc string, fn func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(bondTestPollInterval)
	defer ticker.Stop()

	for {
		ok, detail := fn()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s (last: %s)", timeout, desc, detail)
		}
		<-ticker.C
	}
}

func bondMemberByName(info *iface.BondInfo, name string) (iface.BondMemberInfo, bool) {
	if info == nil {
		return iface.BondMemberInfo{}, false
	}
	for i := range info.Members {
		if info.Members[i].Name == name {
			return info.Members[i], true
		}
	}
	return iface.BondMemberInfo{}, false
}

func bondStateHasToken(state, want string) bool {
	if state == "" {
		return false
	}
	for token := range strings.SplitSeq(state, ",") {
		if token == want {
			return true
		}
	}
	return false
}

func bondMemberCollectingDistributing(info *iface.BondInfo, name string) bool {
	member, ok := bondMemberByName(info, name)
	if !ok {
		return false
	}
	if !bondStateHasToken(member.ActorState, lacpFlagCollecting) {
		return false
	}
	return bondStateHasToken(member.ActorState, lacpFlagDistributing)
}

func linkCarrierUp(t *testing.T, name string) (bool, netlink.LinkOperState, uint32) {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("LinkByName(%q): %v", name, err)
	}
	attrs := link.Attrs()
	lowerUp := attrs.RawFlags&unix.IFF_LOWER_UP != 0
	up := lowerUp && attrs.OperState == netlink.OperUp
	return up, attrs.OperState, attrs.RawFlags
}

func requireBondInterface(t *testing.T, b *netlinkBackend, name string) *iface.InterfaceInfo {
	t.Helper()
	info, err := b.GetInterface(name)
	if err != nil {
		t.Fatalf("GetInterface(%q): %v", name, err)
	}
	if info.Bond == nil {
		t.Fatalf("GetInterface(%q).Bond is nil", name)
	}
	return info
}

func requireNetlinkBond(t *testing.T, name string) *netlink.Bond {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("LinkByName(%q): %v", name, err)
	}
	bond, ok := link.(*netlink.Bond)
	if !ok {
		t.Fatalf("link %q has type %q, want %q", name, link.Type(), linkTypeBond)
	}
	return bond
}

func linkIPv6LinkLocals(t *testing.T, name string) []net.IP {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("LinkByName(%q): %v", name, err)
	}
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V6)
	if err != nil {
		t.Fatalf("AddrList(%q, v6): %v", name, err)
	}
	var out []net.IP
	for _, addr := range addrs {
		if addr.IP.IsLinkLocalUnicast() {
			out = append(out, addr.IP)
		}
	}
	return out
}

func assertMemberMaster(t *testing.T, memberName string, wantMaster int) {
	t.Helper()
	link, err := netlink.LinkByName(memberName)
	if err != nil {
		t.Fatalf("LinkByName(%q): %v", memberName, err)
	}
	if got := link.Attrs().MasterIndex; got != wantMaster {
		t.Fatalf("member %q MasterIndex = %d, want %d", memberName, got, wantMaster)
	}
}

// TestBondKernelCapProbeIntegration exercises bondInterfaceProbe against the
// running kernel inside a throwaway network namespace.
// VALIDATES: bondInterfaceProbe reports StatePresent on a CONFIG_BONDING kernel
// and skips cleanly when unprivileged (StateUnknown).
// PREVENTS: shipping a kernel probe that falsely reports StateAbsent or
// StateUnknown on a kernel with CONFIG_BONDING enabled.
func TestBondKernelCapProbeIntegration(t *testing.T) {
	got := bondInterfaceProbe()
	if got.State == kernelcap.StateUnknown {
		t.Skipf("bondInterfaceProbe unavailable in this environment: %v", got.Reason)
	}
	if got.State == kernelcap.StateAbsent {
		t.Fatalf("bondInterfaceProbe returned StateAbsent (%v); expected StatePresent on a CONFIG_BONDING=y kernel", got.Reason)
	}
	if got.State != kernelcap.StatePresent {
		t.Fatalf("bondInterfaceProbe returned %s (%v), want StatePresent", got.State, got.Reason)
	}
}

// TestBondLACPPeerAndMinLinksIntegration negotiates IEEE 802.3ad LACP against
// a real Linux bonding peer in a second network namespace and tests min-links
// enforcement against both a silent partner and a carrier-down member.
// VALIDATES: AC-1, AC-3, AC-14, A-4, and Fact F-1 (bond_3ad_set_carrier) on a
// real Linux kernel with zero /proc reads.
// PREVENTS: carrier coming up below min-links on a crossed-strand or silent
// partner, missing AD_INFO/slave state readback, fabricated LACPDU counters,
// or broken IFLA_BOND_AD_LACP_ACTIVE passive mode support.
func TestBondLACPPeerAndMinLinksIntegration(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withBondNetNS(t, func(b *netlinkBackend) {
		peerNS := newPeerNetNS(t)
		peerHandle, err := netlink.NewHandleAt(peerNS, unix.NETLINK_ROUTE)
		if err != nil {
			t.Fatalf("open peer netlink handle: %v", err)
		}
		t.Cleanup(func() { peerHandle.Close() })

		addVethPairAcrossNS(t, "zbl0", "zbp0", peerNS)
		addVethPairAcrossNS(t, "zbl1", "zbp1", peerNS)

		// Peer bond starts with only zbp0 enslaved; zbp1 stays carrier-up and
		// unbonded so zbl1 sees carrier with a silent partner.
		peerBond := netlink.NewLinkBond(netlink.LinkAttrs{Name: "bondp0"})
		peerBond.Mode = netlink.BOND_MODE_802_3AD
		peerBond.LacpRate = netlink.BOND_LACP_RATE_FAST
		peerBond.Miimon = 100
		if err := peerHandle.LinkAdd(peerBond); err != nil {
			if errors.Is(err, unix.EOPNOTSUPP) {
				t.Skipf("kernel lacks CONFIG_BONDING: %v", err)
			}
			t.Fatalf("create peer bond bondp0: %v", err)
		}
		peerBondLink, err := peerHandle.LinkByName("bondp0")
		if err != nil {
			t.Fatalf("lookup peer bond bondp0: %v", err)
		}
		zbp0, err := peerHandle.LinkByName("zbp0")
		if err != nil {
			t.Fatalf("lookup zbp0: %v", err)
		}
		if err := peerHandle.LinkSetDown(zbp0); err != nil {
			t.Fatalf("set zbp0 down: %v", err)
		}
		if err := peerHandle.LinkSetMaster(zbp0, peerBondLink); err != nil {
			t.Fatalf("enslave zbp0: %v", err)
		}
		if err := peerHandle.LinkSetUp(peerBondLink); err != nil {
			t.Fatalf("set bondp0 up: %v", err)
		}
		zbp1, err := peerHandle.LinkByName("zbp1")
		if err != nil {
			t.Fatalf("lookup zbp1: %v", err)
		}
		if err := peerHandle.LinkSetUp(zbp1); err != nil {
			t.Fatalf("set zbp1 up: %v", err)
		}

		spec := iface.BondSpec{
			Name:        "bond0",
			Mode:        iface.BondMode8023AD,
			HashPolicy:  iface.BondHashPolicyLayer23,
			LACPRate:    iface.BondLACPRateFast,
			LACPMode:    iface.BondLACPModeActive,
			MinLinks:    2,
			Miimon:      100,
			MiimonSet:   true,
			MinLinksSet: true,
		}
		createBondOrSkip(t, b, spec)
		if err := b.BondAddMember("bond0", "zbl0", spec); err != nil {
			t.Fatalf("BondAddMember(zbl0): %v", err)
		}
		if err := b.BondAddMember("bond0", "zbl1", spec); err != nil {
			t.Fatalf("BondAddMember(zbl1): %v", err)
		}
		if err := b.SetAdminUp("bond0"); err != nil {
			t.Fatalf("SetAdminUp(bond0): %v", err)
		}

		// Wait until zbl0 reaches collecting+distributing while zbl1 remains
		// carrier-up with a silent partner; min-links 2 MUST hold bond0 down.
		pollBondUntil(t, bondTestLACPTimeout, "zbl0 collecting+distributing", func() (bool, string) {
			info := requireBondInterface(t, b, "bond0")
			m, ok := bondMemberByName(info.Bond, "zbl0")
			if !ok {
				return false, "zbl0 missing"
			}
			return bondMemberCollectingDistributing(info.Bond, "zbl0"), "actor=" + m.ActorState
		})
		carrier, oper, flags := linkCarrierUp(t, "bond0")
		if carrier {
			t.Fatalf("bond0 rose carrier-up with only 1 collecting member and min-links 2 (oper=%s flags=0x%x)", oper, flags)
		}
		if flags&unix.IFF_LOWER_UP != 0 {
			t.Fatalf("bond0 reports IFF_LOWER_UP with only 1 collecting member and min-links 2 (flags=0x%x)", flags)
		}

		// Now enslave zbp1 into bondp0 so both strands negotiate LACP.
		if err := peerHandle.LinkSetDown(zbp1); err != nil {
			t.Fatalf("set zbp1 down before enslave: %v", err)
		}
		if err := peerHandle.LinkSetMaster(zbp1, peerBondLink); err != nil {
			t.Fatalf("enslave zbp1: %v", err)
		}
		if err := peerHandle.LinkSetUp(zbp1); err != nil {
			t.Fatalf("set zbp1 up after enslave: %v", err)
		}

		pollBondUntil(t, bondTestLACPTimeout, "both members collecting+distributing and bond0 carrier-up", func() (bool, string) {
			info := requireBondInterface(t, b, "bond0")
			if !bondMemberCollectingDistributing(info.Bond, "zbl0") {
				m, _ := bondMemberByName(info.Bond, "zbl0")
				return false, "zbl0 actor=" + m.ActorState
			}
			if !bondMemberCollectingDistributing(info.Bond, "zbl1") {
				m, _ := bondMemberByName(info.Bond, "zbl1")
				return false, "zbl1 actor=" + m.ActorState
			}
			up, op, fl := linkCarrierUp(t, "bond0")
			if !up {
				return false, "bond0 oper=" + op.String() + " flags=" + net.Flags(fl).String()
			}
			return true, ""
		})

		info := requireBondInterface(t, b, "bond0")
		if info.State != iface.LinkStateUp {
			t.Errorf("GetInterface(bond0).State = %q, want %q", info.State, iface.LinkStateUp)
		}
		if info.Bond.AggregatorID == 0 {
			t.Errorf("bond0 AggregatorID = 0, want non-zero")
		}
		if info.Bond.ActorKey == 0 {
			t.Errorf("bond0 ActorKey = 0, want non-zero")
		}
		if info.Bond.PartnerKey == 0 {
			t.Errorf("bond0 PartnerKey = 0, want non-zero")
		}
		if info.Bond.PartnerMAC == "" {
			t.Errorf("bond0 PartnerMAC is empty, want partner MAC")
		}
		for _, memberName := range []string{"zbl0", "zbl1"} {
			m, ok := bondMemberByName(info.Bond, memberName)
			if !ok {
				t.Errorf("member %q missing from GetInterface(bond0).Bond.Members", memberName)
				continue
			}
			if m.ActorState == "" {
				t.Errorf("member %q ActorState is empty", memberName)
			}
			if m.PartnerState == "" {
				t.Errorf("member %q PartnerState is empty", memberName)
			}
			if m.LACPDURx != nil {
				t.Errorf("member %q LACPDURx = %v, want nil on kernel backend", memberName, *m.LACPDURx)
			}
			if m.LACPDUTx != nil {
				t.Errorf("member %q LACPDUTx = %v, want nil on kernel backend", memberName, *m.LACPDUTx)
			}
		}

		// Drop zbp1 so zbl1 loses carrier; bond0 MUST drop carrier under min-links 2.
		if err := peerHandle.LinkSetDown(zbp1); err != nil {
			t.Fatalf("set zbp1 down for carrier-loss test: %v", err)
		}
		pollBondUntil(t, bondTestLACPTimeout, "bond0 carrier-down after zbp1 down", func() (bool, string) {
			up, op, fl := linkCarrierUp(t, "bond0")
			if up {
				return false, "bond0 still up oper=" + op.String()
			}
			if fl&unix.IFF_LOWER_UP != 0 {
				return false, "bond0 still has IFF_LOWER_UP"
			}
			return true, ""
		})

		// Restore zbp1 and verify bond0 recovers carrier-up.
		if err := peerHandle.LinkSetUp(zbp1); err != nil {
			t.Fatalf("set zbp1 back up: %v", err)
		}
		pollBondUntil(t, bondTestLACPTimeout, "bond0 carrier-up recovery after zbp1 up", func() (bool, string) {
			up, op, _ := linkCarrierUp(t, "bond0")
			if !up {
				return false, "bond0 oper=" + op.String()
			}
			return true, ""
		})

		// Verify IFLA_BOND_AD_LACP_ACTIVE=0 (passive) round-trips through rtnetlink (A-4).
		passiveSpec := iface.BondSpec{
			Name:     "bondp",
			Mode:     iface.BondMode8023AD,
			LACPRate: iface.BondLACPRateFast,
			LACPMode: iface.BondLACPModePassive,
		}
		createBondOrSkip(t, b, passiveSpec)
		passiveInfo := requireBondInterface(t, b, "bondp")
		if passiveInfo.Bond.LACPMode != bondLACPModePassive {
			t.Fatalf("bondp LACPMode = %q, want %q", passiveInfo.Bond.LACPMode, bondLACPModePassive)
		}
	})
}

// TestBondStaticModesAndReloadFlagsIntegration creates each static bonding mode
// and exercises live, BOND_OPTFLAG_IFDOWN, and BOND_OPTFLAG_NOSLAVES updates
// through UpdateBond.
// VALIDATES: AC-2, AC-16, and Fact F-1 (bond_options.c reload flag classes).
// PREVENTS: silent no-op reloads or wrong mode/option encoding over rtnetlink.
func TestBondStaticModesAndReloadFlagsIntegration(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withBondNetNS(t, func(b *netlinkBackend) {
		addVethPairLocal(t, "zbs0", "zbs0p")
		addVethPairLocal(t, "zbs1", "zbs1p")
		linkSetUpLocal(t, "zbs0p")
		linkSetUpLocal(t, "zbs1p")

		abSpec := iface.BondSpec{
			Name:               "bondab",
			Mode:               iface.BondModeActiveBackup,
			PrimaryReselect:    iface.BondPrimaryReselectFailure,
			PrimaryReselectSet: true,
			Miimon:             100,
			MiimonSet:          true,
		}
		createBondOrSkip(t, b, abSpec)
		if err := b.BondAddMember("bondab", "zbs0", abSpec); err != nil {
			t.Fatalf("BondAddMember(zbs0): %v", err)
		}
		if err := b.BondAddMember("bondab", "zbs1", abSpec); err != nil {
			t.Fatalf("BondAddMember(zbs1): %v", err)
		}
		abSpec.Primary = "zbs0"
		if err := b.UpdateBond(abSpec); err != nil {
			t.Fatalf("UpdateBond(bondab primary=zbs0): %v", err)
		}
		abInfo := requireBondInterface(t, b, "bondab")
		if abInfo.Bond.Mode != bondModeActiveBackup {
			t.Errorf("bondab Mode = %q, want %q", abInfo.Bond.Mode, bondModeActiveBackup)
		}
		if abInfo.Bond.Primary != "zbs0" {
			t.Errorf("bondab Primary = %q, want zbs0", abInfo.Bond.Primary)
		}
		abNL := requireNetlinkBond(t, "bondab")
		if abNL.PrimaryReselect != netlink.BOND_PRIMARY_RESELECT_FAILURE {
			t.Errorf("bondab PrimaryReselect = %v, want failure", abNL.PrimaryReselect)
		}
		if abNL.Miimon != 100 {
			t.Errorf("bondab Miimon = %d, want 100", abNL.Miimon)
		}

		xorSpec := iface.BondSpec{
			Name:          "bondxor",
			Mode:          iface.BondModeBalanceXOR,
			HashPolicy:    iface.BondHashPolicyLayer34,
			HashPolicySet: true,
		}
		createBondOrSkip(t, b, xorSpec)
		xorInfo := requireBondInterface(t, b, "bondxor")
		if xorInfo.Bond.Mode != "balance-xor" {
			t.Errorf("bondxor Mode = %q, want balance-xor", xorInfo.Bond.Mode)
		}
		if xorInfo.Bond.HashPolicy != "layer3+4" {
			t.Errorf("bondxor HashPolicy = %q, want layer3+4", xorInfo.Bond.HashPolicy)
		}

		bcSpec := iface.BondSpec{Name: "bondbc", Mode: iface.BondModeBroadcast}
		createBondOrSkip(t, b, bcSpec)
		bcInfo := requireBondInterface(t, b, "bondbc")
		if bcInfo.Bond.Mode != "broadcast" {
			t.Errorf("bondbc Mode = %q, want broadcast", bcInfo.Bond.Mode)
		}

		rrSpec := iface.BondSpec{Name: "bondrr", Mode: iface.BondModeBalanceRR}
		createBondOrSkip(t, b, rrSpec)
		rrInfo := requireBondInterface(t, b, "bondrr")
		if rrInfo.Bond.Mode != "balance-rr" {
			t.Errorf("bondrr Mode = %q, want balance-rr", rrInfo.Bond.Mode)
		}

		// Reload matrix on an 802.3ad bond with two enslaved members.
		addVethPairLocal(t, "zbr0", "zbr0p")
		addVethPairLocal(t, "zbr1", "zbr1p")
		linkSetUpLocal(t, "zbr0p")
		linkSetUpLocal(t, "zbr1p")

		rlSpec := iface.BondSpec{
			Name:                  "bondrl",
			Mode:                  iface.BondMode8023AD,
			HashPolicy:            iface.BondHashPolicyLayer23,
			MinLinks:              0,
			LACPRate:              iface.BondLACPRateSlow,
			LACPMode:              iface.BondLACPModeActive,
			LACPSystemPriority:    65535,
			LACPSystemPrioritySet: true,
			LACPSelect:            iface.BondLACPSelectStable,
			FailOverMac:           iface.BondFailOverMacNone,
			Miimon:                100,
			MiimonSet:             true,
		}
		createBondOrSkip(t, b, rlSpec)
		if err := b.BondAddMember("bondrl", "zbr0", rlSpec); err != nil {
			t.Fatalf("BondAddMember(zbr0): %v", err)
		}
		if err := b.BondAddMember("bondrl", "zbr1", rlSpec); err != nil {
			t.Fatalf("BondAddMember(zbr1): %v", err)
		}
		if err := b.SetAdminUp("bondrl"); err != nil {
			t.Fatalf("SetAdminUp(bondrl): %v", err)
		}
		bondIdx := requireNetlinkBond(t, "bondrl").Attrs().Index

		// Live update: hash-policy, min-links, system-priority, miimon without admin-down.
		rlSpec.HashPolicy = iface.BondHashPolicyLayer34
		rlSpec.MinLinks = 1
		rlSpec.MinLinksSet = true
		rlSpec.LACPSystemPriority = 4096
		rlSpec.Miimon = 200
		if err := b.UpdateBond(rlSpec); err != nil {
			t.Fatalf("live UpdateBond(bondrl): %v", err)
		}
		rlInfo := requireBondInterface(t, b, "bondrl")
		if rlInfo.Bond.HashPolicy != "layer3+4" {
			t.Errorf("live HashPolicy = %q, want layer3+4", rlInfo.Bond.HashPolicy)
		}
		if rlInfo.Bond.MinLinks != 1 {
			t.Errorf("live MinLinks = %d, want 1", rlInfo.Bond.MinLinks)
		}
		// Linux 7.3.0-ze bond_changelink accepts IFLA_BOND_AD_ACTOR_SYS_PRIO (24)
		// live with ACK 0, while bond_fill_info omits attrs 24-26 from
		// RTM_NEWLINK IFLA_INFO_DATA dumps (docs/architecture/iface/management.md).
		if rlInfo.Bond.SystemPriority != 0 && rlInfo.Bond.SystemPriority != 4096 {
			t.Errorf("live SystemPriority = %d, want 0 (omitted) or 4096", rlInfo.Bond.SystemPriority)
		}
		rlNL := requireNetlinkBond(t, "bondrl")
		if rlNL.Miimon != 200 {
			t.Errorf("live Miimon = %d, want 200", rlNL.Miimon)
		}
		if rlNL.Attrs().Flags&net.FlagUp == 0 {
			t.Errorf("bondrl dropped admin-up during live update")
		}
		assertMemberMaster(t, "zbr0", bondIdx)
		assertMemberMaster(t, "zbr1", bondIdx)

		// IFDOWN update: lacp rate, lacp mode, lacp select while members stay enslaved.
		if err := b.SetAdminDown("bondrl"); err != nil {
			t.Fatalf("SetAdminDown(bondrl) for IFDOWN update: %v", err)
		}
		rlSpec.LACPRate = iface.BondLACPRateFast
		rlSpec.LACPMode = iface.BondLACPModePassive
		rlSpec.LACPSelect = iface.BondLACPSelectBandwidth
		if err := b.UpdateBond(rlSpec); err != nil {
			t.Fatalf("IFDOWN UpdateBond(bondrl): %v", err)
		}
		if err := b.SetAdminUp("bondrl"); err != nil {
			t.Fatalf("SetAdminUp(bondrl) after IFDOWN update: %v", err)
		}
		assertMemberMaster(t, "zbr0", bondIdx)
		assertMemberMaster(t, "zbr1", bondIdx)
		rlInfo = requireBondInterface(t, b, "bondrl")
		if rlInfo.Bond.LACPRate != bondLACPRateFast {
			t.Errorf("IFDOWN LACPRate = %q, want %q", rlInfo.Bond.LACPRate, bondLACPRateFast)
		}
		if rlInfo.Bond.LACPMode != bondLACPModePassive {
			t.Errorf("IFDOWN LACPMode = %q, want %q", rlInfo.Bond.LACPMode, bondLACPModePassive)
		}
		if rlInfo.Bond.LACPSelect != "bandwidth" {
			t.Errorf("IFDOWN LACPSelect = %q, want bandwidth", rlInfo.Bond.LACPSelect)
		}

		// NOSLAVES update: release members, admin-down, change mode and fail-over-mac, re-enslave.
		if err := b.BondDelMember("zbr0"); err != nil {
			t.Fatalf("BondDelMember(zbr0): %v", err)
		}
		if err := b.BondDelMember("zbr1"); err != nil {
			t.Fatalf("BondDelMember(zbr1): %v", err)
		}
		if err := b.SetAdminDown("bondrl"); err != nil {
			t.Fatalf("SetAdminDown(bondrl) for NOSLAVES update: %v", err)
		}
		rlSpec.Mode = iface.BondModeActiveBackup
		rlSpec.FailOverMac = iface.BondFailOverMacActive
		rlSpec.FailOverMacSet = true
		if err := b.UpdateBond(rlSpec); err != nil {
			t.Fatalf("NOSLAVES UpdateBond(bondrl): %v", err)
		}
		if err := b.BondAddMember("bondrl", "zbr0", rlSpec); err != nil {
			t.Fatalf("re-enslave zbr0: %v", err)
		}
		if err := b.BondAddMember("bondrl", "zbr1", rlSpec); err != nil {
			t.Fatalf("re-enslave zbr1: %v", err)
		}
		if err := b.SetAdminUp("bondrl"); err != nil {
			t.Fatalf("SetAdminUp(bondrl) after NOSLAVES update: %v", err)
		}
		rlInfo = requireBondInterface(t, b, "bondrl")
		if rlInfo.Bond.Mode != bondModeActiveBackup {
			t.Errorf("NOSLAVES Mode = %q, want %q", rlInfo.Bond.Mode, bondModeActiveBackup)
		}
		rlNL = requireNetlinkBond(t, "bondrl")
		if rlNL.FailOverMac != netlink.BOND_FAIL_OVER_MAC_ACTIVE {
			t.Errorf("NOSLAVES FailOverMac = %v, want active", rlNL.FailOverMac)
		}
		assertMemberMaster(t, "zbr0", bondIdx)
		assertMemberMaster(t, "zbr1", bondIdx)
	})
}

// TestBondMACAndLinkLocalIntegration verifies MAC adoption/preservation, MTU
// propagation, member release, explicit bond MAC override, and IPv6
// link-local suppression across enslaved members.
// VALIDATES: AC-5, AC-6, AC-7, AC-9, AC-21, A-3, and Fact F-1.
// PREVENTS: duplicate IPv6 link-local addresses on enslaved ports, bond MAC
// churn on member append, lost explicit MAC override, or missed MTU sync.
func TestBondMACAndLinkLocalIntegration(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withBondNetNS(t, func(b *netlinkBackend) {
		addVethPairLocal(t, "zbm0", "zbm0p")
		addVethPairLocal(t, "zbm1", "zbm1p")
		addVethPairLocal(t, "zbm2", "zbm2p")
		linkSetUpLocal(t, "zbm0p")
		linkSetUpLocal(t, "zbm1p")
		linkSetUpLocal(t, "zbm2p")

		zbm0, err := netlink.LinkByName("zbm0")
		if err != nil {
			t.Fatalf("lookup zbm0: %v", err)
		}
		origMAC0 := zbm0.Attrs().HardwareAddr.String()
		if origMAC0 == "" {
			t.Fatal("zbm0 has empty initial MAC")
		}

		// Bring zbm0 up and check whether the kernel assigns an fe80::/64 link-local.
		linkSetUpLocal(t, "zbm0")
		sawLinkLocal := false
		deadline := time.Now().Add(bondTestStateTimeout)
		ticker := time.NewTicker(bondTestPollInterval)
		defer ticker.Stop()
		for {
			if len(linkIPv6LinkLocals(t, "zbm0")) > 0 {
				sawLinkLocal = true
				break
			}
			if time.Now().After(deadline) {
				break
			}
			<-ticker.C
		}
		if !sawLinkLocal {
			t.Logf("kernel did not assign fe80::/64 to zbm0 before enslave (IPv6 may be disabled); AC-21 link-local flush precondition not triggered")
		}

		spec0 := iface.BondSpec{
			Name:      "bond0",
			Mode:      iface.BondMode8023AD,
			LACPRate:  iface.BondLACPRateFast,
			LACPMode:  iface.BondLACPModeActive,
			Miimon:    100,
			MiimonSet: true,
		}
		createBondOrSkip(t, b, spec0)
		if err := b.BondAddMember("bond0", "zbm0", spec0); err != nil {
			t.Fatalf("BondAddMember(zbm0): %v", err)
		}
		if got := linkIPv6LinkLocals(t, "zbm0"); len(got) != 0 {
			t.Fatalf("zbm0 still holds IPv6 link-local addresses %v after BondAddMember (AC-21)", got)
		}
		bond0MAC, err := b.GetMACAddress("bond0")
		if err != nil {
			t.Fatalf("GetMACAddress(bond0): %v", err)
		}
		if bond0MAC != origMAC0 {
			t.Fatalf("bond0 MAC = %q after enslaving zbm0, want %q (A-3)", bond0MAC, origMAC0)
		}

		if err := b.BondAddMember("bond0", "zbm1", spec0); err != nil {
			t.Fatalf("BondAddMember(zbm1): %v", err)
		}
		if err := b.BondAddMember("bond0", "zbm2", spec0); err != nil {
			t.Fatalf("BondAddMember(zbm2): %v", err)
		}
		if err := b.SetAdminUp("bond0"); err != nil {
			t.Fatalf("SetAdminUp(bond0): %v", err)
		}
		pollBondUntil(t, bondTestStateTimeout, "zbm0 carrier up under bond0", func() (bool, string) {
			up, op, _ := linkCarrierUp(t, "zbm0")
			if !up {
				return false, "zbm0 oper=" + op.String()
			}
			return true, ""
		})
		if got := linkIPv6LinkLocals(t, "zbm0"); len(got) != 0 {
			t.Fatalf("zbm0 regained IPv6 link-local addresses %v while enslaved and up (AC-21)", got)
		}

		bond0MAC, err = b.GetMACAddress("bond0")
		if err != nil {
			t.Fatalf("GetMACAddress(bond0) after append: %v", err)
		}
		if bond0MAC != origMAC0 {
			t.Fatalf("bond0 MAC changed to %q after appending zbm1/zbm2, want %q (AC-6, A-3)", bond0MAC, origMAC0)
		}

		if err := b.SetMTU("bond0", 9000); err != nil {
			t.Fatalf("SetMTU(bond0, 9000): %v", err)
		}
		for _, name := range []string{"bond0", "zbm0", "zbm1", "zbm2"} {
			link, err := netlink.LinkByName(name)
			if err != nil {
				t.Fatalf("LinkByName(%q): %v", name, err)
			}
			if got := link.Attrs().MTU; got != 9000 {
				t.Errorf("%s MTU = %d, want 9000 (AC-5)", name, got)
			}
		}

		if err := b.BondDelMember("zbm2"); err != nil {
			t.Fatalf("BondDelMember(zbm2): %v", err)
		}
		assertMemberMaster(t, "zbm2", 0)

		const explicitMAC = "02:aa:bb:cc:dd:ee"
		spec1 := iface.BondSpec{
			Name:      "bond1",
			Mode:      iface.BondModeActiveBackup,
			Miimon:    100,
			MiimonSet: true,
		}
		createBondOrSkip(t, b, spec1)
		if err := b.SetMACAddress("bond1", explicitMAC); err != nil {
			t.Fatalf("SetMACAddress(bond1, %s): %v", explicitMAC, err)
		}
		if err := b.BondAddMember("bond1", "zbm2", spec1); err != nil {
			t.Fatalf("BondAddMember(bond1, zbm2): %v", err)
		}
		bond1MAC, err := b.GetMACAddress("bond1")
		if err != nil {
			t.Fatalf("GetMACAddress(bond1): %v", err)
		}
		if bond1MAC != explicitMAC {
			t.Fatalf("bond1 MAC = %q after enslaving zbm2, want explicit %q (AC-7, A-3)", bond1MAC, explicitMAC)
		}
	})
}

// TestBondLACPPassiveAndSlowRatePeerIntegration negotiates IEEE 802.3ad LACP
// with Ze configured as passive + slow-rate against an active slow-rate Linux
// kernel bonding peer in a second network namespace.
// VALIDATES: AC-1 (slow rate, passive/active), A-4 (IFLA_BOND_AD_LACP_ACTIVE=0)
// on a real Linux 7.3.0-ze kernel.
// PREVENTS: passive mode failing to respond to active peer LACPDUs or slow
// rate readback disagreeing with the kernel.
func TestBondLACPPassiveAndSlowRatePeerIntegration(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withBondNetNS(t, func(b *netlinkBackend) {
		peerNS := newPeerNetNS(t)
		peerHandle, err := netlink.NewHandleAt(peerNS, unix.NETLINK_ROUTE)
		if err != nil {
			t.Fatalf("open peer netlink handle: %v", err)
		}
		t.Cleanup(func() { peerHandle.Close() })

		addVethPairAcrossNS(t, "zbs0", "zsp0", peerNS)
		addVethPairAcrossNS(t, "zbs1", "zsp1", peerNS)

		peerBond := netlink.NewLinkBond(netlink.LinkAttrs{Name: "bondps0"})
		peerBond.Mode = netlink.BOND_MODE_802_3AD
		peerBond.LacpRate = netlink.BOND_LACP_RATE_SLOW
		peerBond.Miimon = 100
		if err := peerHandle.LinkAdd(peerBond); err != nil {
			t.Fatalf("create peer bond bondps0: %v", err)
		}
		peerBondLink, err := peerHandle.LinkByName("bondps0")
		if err != nil {
			t.Fatalf("lookup peer bond bondps0: %v", err)
		}
		for _, member := range []string{"zsp0", "zsp1"} {
			link, lErr := peerHandle.LinkByName(member)
			if lErr != nil {
				t.Fatalf("lookup %s: %v", member, lErr)
			}
			if dErr := peerHandle.LinkSetDown(link); dErr != nil {
				t.Fatalf("set %s down: %v", member, dErr)
			}
			if mErr := peerHandle.LinkSetMaster(link, peerBondLink); mErr != nil {
				t.Fatalf("enslave %s: %v", member, mErr)
			}
		}
		if err := peerHandle.LinkSetUp(peerBondLink); err != nil {
			t.Fatalf("set bondps0 up: %v", err)
		}

		spec := iface.BondSpec{
			Name:        "bondp",
			Mode:        iface.BondMode8023AD,
			HashPolicy:  iface.BondHashPolicyLayer23,
			LACPRate:    iface.BondLACPRateSlow,
			LACPRateSet: true,
			LACPMode:    iface.BondLACPModePassive,
			LACPModeSet: true,
			MinLinks:    1,
			MinLinksSet: true,
			Miimon:      100,
			MiimonSet:   true,
		}
		if err := b.CreateBond(spec); err != nil {
			t.Fatalf("CreateBond(bondp): %v", err)
		}
		if err := b.BondAddMember("bondp", "zbs0", spec); err != nil {
			t.Fatalf("BondAddMember(zbs0): %v", err)
		}
		if err := b.BondAddMember("bondp", "zbs1", spec); err != nil {
			t.Fatalf("BondAddMember(zbs1): %v", err)
		}
		if err := b.SetAdminUp("bondp"); err != nil {
			t.Fatalf("SetAdminUp(bondp): %v", err)
		}

		info := requireBondInterface(t, b, "bondp")
		if info.Bond.LACPMode != "passive" {
			t.Fatalf("bondp LACPMode = %q, want passive", info.Bond.LACPMode)
		}
		if info.Bond.LACPRate != "slow" {
			t.Fatalf("bondp LACPRate = %q, want slow", info.Bond.LACPRate)
		}

		deadline := time.Now().Add(40 * time.Second)
		for time.Now().Before(deadline) {
			cur := requireBondInterface(t, b, "bondp")
			if bondMemberCollectingDistributing(cur.Bond, "zbs0") && bondMemberCollectingDistributing(cur.Bond, "zbs1") {
				up, _, _ := linkCarrierUp(t, "bondp")
				if up {
					return
				}
			}
			time.Sleep(250 * time.Millisecond)
		}
		cur := requireBondInterface(t, b, "bondp")
		t.Fatalf("passive slow-rate bondp did not reach collecting+distributing on both members: %+v", cur.Bond)
	})
}
