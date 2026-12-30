//go:build integration && linux

// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- real-kernel unit-bound PPP tc proof

package trafficnetlink

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/userns"
)

func createRealPPPUnit(t *testing.T, requestedName string) (*os.File, netlink.Link) {
	t.Helper()
	file, err := os.OpenFile("/dev/ppp", os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open /dev/ppp: %v%s", err, kernelfeature.Explain("CONFIG_PPP"))
	}
	var unitFD int
	conn, err := file.SyscallConn()
	if err != nil {
		_ = file.Close()
		t.Fatalf("syscall conn on /dev/ppp: %v", err)
	}
	if err := conn.Control(func(fd uintptr) { unitFD = int(fd) }); err != nil {
		_ = file.Close()
		t.Fatalf("control on /dev/ppp: %v", err)
	}

	req := nl.NewNetlinkRequest(unix.RTM_NEWLINK, unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	req.AddData(nl.NewIfInfomsg(unix.AF_UNSPEC))
	if requestedName != "" {
		req.AddData(nl.NewRtAttr(unix.IFLA_IFNAME, nl.ZeroTerminated(requestedName)))
	}
	info := nl.NewRtAttr(unix.IFLA_LINKINFO, nil)
	info.AddRtAttr(nl.IFLA_INFO_KIND, nl.NonZeroTerminated("ppp"))
	data := info.AddRtAttr(nl.IFLA_INFO_DATA, nil)
	data.AddRtAttr(unix.IFLA_PPP_DEV_FD, nl.Uint32Attr(uint32(unitFD)))
	req.AddData(info)
	if _, err := req.Execute(unix.NETLINK_ROUTE, 0); err != nil {
		_ = file.Close()
		t.Fatalf("create ppp netlink link %q: %v%s", requestedName, err, kernelfeature.Explain("CONFIG_PPP"))
	}
	link, err := netlink.LinkByName(requestedName)
	if err != nil {
		_ = file.Close()
		t.Fatalf("lookup created ppp link %q: %v", requestedName, err)
	}
	if link.Type() != "ppp" {
		_ = file.Close()
		t.Fatalf("created link %q has type %q, want ppp", requestedName, link.Type())
	}
	return file, link
}

func linkHasTBFRoot(t *testing.T, link netlink.Link, rateBps uint64) bool {
	t.Helper()
	qdiscs, err := netlink.QdiscList(link)
	if err != nil {
		t.Fatalf("list qdiscs on %s: %v", link.Attrs().Name, err)
	}
	for _, q := range qdiscs {
		if q.Attrs().Parent != netlink.HANDLE_ROOT {
			continue
		}
		tbf, ok := q.(*netlink.Tbf)
		if ok && tbf.Rate == rateBps/8 {
			return true
		}
	}
	return false
}

func linkHasIngressPolicer(t *testing.T, link netlink.Link) bool {
	t.Helper()
	filters, err := netlink.FilterList(link, netlink.HANDLE_MIN_INGRESS)
	if err != nil {
		return false
	}
	for _, f := range filters {
		if f.Attrs().Priority == policerFilterPriority {
			return true
		}
	}
	return false
}

// VALIDATES: real Linux kernel tc programming and restoration via ApplyToUnit
// and RestoreOriginalUnit follow a renamed pppN interface by immutable ifindex,
// leave a pppN-name replacement untouched, and cleanly handle deleted units when
// the pppN name has already been reused.
func TestUnitTargetIntegration_RenameAndReuseIsolation(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTrafficNetNS(t, func() {
		fileOrig, linkOrig := createRealPPPUnit(t, "ppp0")
		origClosed := false
		t.Cleanup(func() {
			if !origClosed {
				_ = fileOrig.Close()
			}
		})
		origIndex := uint32(linkOrig.Attrs().Index)
		if err := netlink.LinkSetName(linkOrig, "ppp-orig"); err != nil {
			t.Fatalf("rename ppp0 -> ppp-orig: %v", err)
		}
		linkOrigRenamed, err := netlink.LinkByIndex(int(origIndex))
		if err != nil {
			t.Fatalf("lookup renamed unit %d: %v", origIndex, err)
		}

		// Create a second real PPP unit taking the "ppp0" name.
		fileRepl, linkRepl := createRealPPPUnit(t, "ppp0")
		t.Cleanup(func() { _ = fileRepl.Close() })
		replIndex := uint32(linkRepl.Attrs().Index)
		if replIndex == origIndex {
			t.Fatal("replacement unit unexpectedly shared original ifindex")
		}

		registerSnapshotStore(t)
		b := newBackendWithOps(netlinkOps{}, nil, "boot-integration", nil)
		tgtOrig := traffic.UnitTarget{IfIndex: origIndex, Name: "ppp0"}
		tgtRepl := traffic.UnitTarget{IfIndex: replIndex, Name: "ppp0"}

		// 1. Apply to original by its old name + real ifindex -> must program ppp-orig, not ppp0.
		if err := b.ApplyToUnit(context.Background(), tgtOrig, traffic.InterfaceQoS{
			Qdisc:   traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: 8_000_000},
			Ingress: traffic.NewPolicer(4_000_000),
		}); err != nil {
			t.Fatalf("ApplyToUnit original: %v%s", err, kernelfeature.Explain("CONFIG_NET_SCH_TBF"))
		}
		if !linkHasTBFRoot(t, linkOrigRenamed, 8_000_000) || !linkHasIngressPolicer(t, linkOrigRenamed) {
			t.Fatal("ApplyToUnit did not program TBF + ingress policer on renamed original ppp unit")
		}
		if linkHasTBFRoot(t, linkRepl, 8_000_000) || linkHasIngressPolicer(t, linkRepl) {
			t.Fatal("ApplyToUnit spilled onto replacement ppp0 unit")
		}

		// 2. Program replacement ppp0 at its own rate, then re-program original -> both stay isolated.
		if err := b.ApplyToUnit(context.Background(), tgtRepl, traffic.InterfaceQoS{
			Qdisc:   traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: 16_000_000},
			Ingress: traffic.NewPolicer(8_000_000),
		}); err != nil {
			t.Fatalf("ApplyToUnit replacement: %v", err)
		}
		if err := b.ApplyToUnit(context.Background(), tgtOrig, traffic.InterfaceQoS{
			Qdisc:   traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: 12_000_000},
			Ingress: traffic.NewPolicer(6_000_000),
		}); err != nil {
			t.Fatalf("re-apply original: %v", err)
		}
		if !linkHasTBFRoot(t, linkOrigRenamed, 12_000_000) {
			t.Fatal("re-apply original did not update renamed unit rate")
		}
		if !linkHasTBFRoot(t, linkRepl, 16_000_000) || !linkHasIngressPolicer(t, linkRepl) {
			t.Fatal("re-apply original disturbed replacement ppp0")
		}

		// 3. Restore original -> clears ppp-orig only, replacement ppp0 remains shaped.
		if err := b.RestoreOriginalUnit(context.Background(), tgtOrig); err != nil {
			t.Fatalf("RestoreOriginalUnit original: %v", err)
		}
		if linkHasTBFRoot(t, linkOrigRenamed, 12_000_000) || linkHasIngressPolicer(t, linkOrigRenamed) {
			t.Fatal("RestoreOriginalUnit left shaping on renamed original unit")
		}
		if !linkHasTBFRoot(t, linkRepl, 16_000_000) || !linkHasIngressPolicer(t, linkRepl) {
			t.Fatal("RestoreOriginalUnit removed shaping from replacement ppp0")
		}

		// 4. Delete original unit (keep a snapshot first by re-applying then deleting) and check gone behavior.
		if err := b.ApplyToUnit(context.Background(), tgtOrig, traffic.InterfaceQoS{
			Qdisc:   traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: 8_000_000},
			Ingress: traffic.NewPolicer(4_000_000),
		}); err != nil {
			t.Fatalf("second ApplyToUnit original: %v", err)
		}
		origClosed = true
		if err := fileOrig.Close(); err != nil {
			t.Fatalf("close original /dev/ppp file: %v", err)
		}

		err = b.ApplyToUnit(context.Background(), tgtOrig, traffic.InterfaceQoS{
			Qdisc: traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: 8_000_000},
		})
		if _, missing := errors.AsType[*traffic.MissingInterfaceError](err); !missing {
			t.Fatalf("ApplyToUnit on closed unit = %v, want *traffic.MissingInterfaceError", err)
		}
		if err := b.RestoreOriginalUnit(context.Background(), tgtOrig); err != nil {
			t.Fatalf("RestoreOriginalUnit on closed unit: %v", err)
		}
		if !linkHasTBFRoot(t, linkRepl, 16_000_000) || !linkHasIngressPolicer(t, linkRepl) {
			t.Fatal("RestoreOriginalUnit on closed unit disturbed replacement ppp0")
		}

		// Also verify non-PPP link refusal on a real dummy device.
		dummyCfg := &netlink.Dummy{}
		dummyCfg.Name = "ze_nonppp"
		if err := netlink.LinkAdd(dummyCfg); err != nil {
			t.Fatalf("add dummy: %v", err)
		}
		dummy, err := netlink.LinkByName("ze_nonppp")
		if err != nil {
			t.Fatalf("lookup dummy: %v", err)
		}
		nonPPPErr := b.ApplyToUnit(context.Background(), traffic.UnitTarget{IfIndex: uint32(dummy.Attrs().Index), Name: "ppp0"}, traffic.InterfaceQoS{
			Qdisc: traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: 8_000_000},
		})
		if nonPPPErr == nil || !strings.Contains(nonPPPErr.Error(), "not a ppp unit") {
			t.Fatalf("ApplyToUnit on dummy = %v, want 'not a ppp unit' error", nonPPPErr)
		}
	})
}
