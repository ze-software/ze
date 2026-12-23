//go:build linux

package trafficnetlink

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/userns"
)

func withTrafficNetNS(t *testing.T, fn func()) {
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
		t.Fatalf("get the current network namespace: %v", err)
	}

	nsName := trafficNetNSName(t.Name())
	newNS, err := netns.NewNamed(nsName)
	if err != nil {
		origNS.Close() //nolint:errcheck // best-effort cleanup
		unlock()
		t.Fatalf("create the test network namespace: %v", err)
	}

	t.Cleanup(func() {
		if restoreErr := netns.Set(origNS); restoreErr != nil {
			t.Errorf("failed to restore original namespace: %v", restoreErr)
		}
		origNS.Close()            //nolint:errcheck // best-effort cleanup
		newNS.Close()             //nolint:errcheck // best-effort cleanup
		netns.DeleteNamed(nsName) //nolint:errcheck // best-effort cleanup
		unlock()
	})

	fn()
}

func trafficNetNSName(testName string) string {
	name := strings.NewReplacer("/", "_", " ", "_", "(", "", ")", "").Replace(testName)
	if len(name) > 8 {
		name = name[len(name)-8:]
	}
	return "zetc_" + name
}

func addTrafficVeth(t *testing.T, name, peer string) netlink.Link {
	t.Helper()

	if err := netlink.LinkAdd(&netlink.Veth{Name: name, PeerName: peer}); err != nil {
		t.Fatalf("add veth %q/%q: %v", name, peer, err)
	}
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("link %q: %v", name, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatalf("set %q up: %v", name, err)
	}
	peerLink, err := netlink.LinkByName(peer)
	if err != nil {
		t.Fatalf("link %q: %v", peer, err)
	}
	if err := netlink.LinkSetUp(peerLink); err != nil {
		t.Fatalf("set %q up: %v", peer, err)
	}
	return link
}

// movePeerToNetNS moves the veth peer into a throwaway namespace of its own and
// gives it addr there.
//
// Without this both ends live in ONE namespace, so the peer's address is a LOCAL
// address and Linux routes traffic to it over loopback -- it never egresses the
// interface under test, and its qdisc counts nothing. TestCS6ClassifyNetns
// asserted on a control-class packet count that could therefore only ever be
// zero; the root qdisc reported 0 packets, which is what identified the topology
// rather than the classifier.
//
// The caller must already be inside withTrafficNetNS (OS thread locked).
func movePeerToNetNS(t *testing.T, peer string, addr *netlink.Addr) {
	t.Helper()

	// testNS is the namespace withTrafficNetNS put us in, and every later
	// netns.Set here returns to it. Its fd must outlive this function: the
	// cleanup below uses it. Closing it on return (a plain `defer`) leaves the
	// cleanup setting a closed fd, which reports as "bad file descriptor".
	testNS, err := netns.Get()
	if err != nil {
		t.Fatalf("get current namespace: %v", err)
	}

	nsName := trafficNetNSName(t.Name()) + "_peer"
	peerNS, err := netns.NewNamed(nsName)
	if err != nil {
		testNS.Close() //nolint:errcheck // best-effort cleanup
		t.Fatalf("create the peer network namespace: %v", err)
	}
	// NewNamed switches us into the new namespace; go back before touching the
	// peer link, which is still in the original one.
	if setErr := netns.Set(testNS); setErr != nil {
		testNS.Close() //nolint:errcheck // best-effort cleanup
		t.Fatalf("restore namespace after creating %s: %v", nsName, setErr)
	}
	t.Cleanup(func() {
		if restoreErr := netns.Set(testNS); restoreErr != nil {
			t.Errorf("restore namespace: %v", restoreErr)
		}
		testNS.Close()            //nolint:errcheck // best-effort cleanup
		peerNS.Close()            //nolint:errcheck // best-effort cleanup
		netns.DeleteNamed(nsName) //nolint:errcheck // best-effort cleanup
	})

	peerLink, err := netlink.LinkByName(peer)
	if err != nil {
		t.Fatalf("link %q: %v", peer, err)
	}
	if err := netlink.LinkSetNsFd(peerLink, int(peerNS)); err != nil {
		t.Fatalf("move %q into %s: %v", peer, nsName, err)
	}

	if err := netns.Set(peerNS); err != nil {
		t.Fatalf("enter peer namespace: %v", err)
	}
	defer func() {
		if restoreErr := netns.Set(testNS); restoreErr != nil {
			t.Fatalf("restore namespace after peer setup: %v", restoreErr)
		}
	}()

	inNS, err := netlink.LinkByName(peer)
	if err != nil {
		t.Fatalf("link %q inside %s: %v", peer, nsName, err)
	}
	if err := netlink.LinkSetUp(inNS); err != nil {
		t.Fatalf("set %q up inside %s: %v", peer, nsName, err)
	}
	if err := netlink.AddrAdd(inNS, addr); err != nil {
		t.Fatalf("addr add %q inside %s: %v", peer, nsName, err)
	}
}

func replaceRootFQ(t *testing.T, link netlink.Link) {
	t.Helper()

	qdisc := &netlink.Fq{
		LinkIndex: link.Attrs().Index,
		Handle:    0,
		Parent:    netlink.HANDLE_ROOT,
		Pacing:    1,
		Quantum:   1514,
	}
	if err := netlink.QdiscReplace(qdisc); err != nil {
		t.Fatalf("install original fq qdisc: %v", err)
	}
}

func rootQdiscTypeInKernel(t *testing.T, ifaceName string) string {
	t.Helper()

	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		t.Fatalf("link %q: %v", ifaceName, err)
	}
	qdiscs, err := netlink.QdiscList(link)
	if err != nil {
		t.Fatalf("list qdiscs for %q: %v", ifaceName, err)
	}
	root, err := rootQdisc(qdiscs)
	if err != nil {
		t.Fatalf("root qdisc for %q: %v", ifaceName, err)
	}
	return root.Type()
}

// VALIDATES: P1 traffic-control -- real kernel qdisc snapshot survives backend restart.
// PREVENTS: removing traffic-control restoring synthetic fq_codel instead of the original qdisc.
func TestNetlinkIntegration_RestoreOriginalQdiscAfterRestart(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTrafficNetNS(t, func() {
		const ifaceName = "ze_tc0"
		link := addTrafficVeth(t, ifaceName, "ze_tc1")
		replaceRootFQ(t, link)
		if got := rootQdiscTypeInKernel(t, ifaceName); got != "fq" {
			t.Fatalf("initial root qdisc = %q, want fq", got)
		}

		registerSnapshotStore(t)
		b := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)
		desired := map[string]traffic.InterfaceQoS{
			ifaceName: {
				Interface: ifaceName,
				Qdisc: traffic.Qdisc{
					Type:         traffic.QdiscHTB,
					DefaultClass: "default",
					Classes: []traffic.TrafficClass{
						{Name: "default", Rate: 1_000_000, Ceil: 1_000_000},
					},
				},
			},
		}
		if err := b.Apply(context.Background(), desired); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if got := rootQdiscTypeInKernel(t, ifaceName); got != qdiscTypeHTB {
			t.Fatalf("applied root qdisc = %q, want htb", got)
		}
		loaded, err := loadTCSnapshots()
		if err != nil {
			t.Fatalf("load snapshots after Apply: %v", err)
		}
		if len(loaded) == 0 {
			t.Fatal("no snapshot persisted after Apply")
		}
		restarted := newBackendWithOps(netlinkOps{}, nil, "boot-1", loaded)
		if err := restarted.RestoreOriginal(context.Background(), ifaceName); err != nil {
			t.Fatalf("RestoreOriginal after restart: %v", err)
		}
		if got := rootQdiscTypeInKernel(t, ifaceName); got != "fq" {
			t.Fatalf("restored root qdisc = %q, want fq", got)
		}
		remaining, err := loadTCSnapshots()
		if err != nil {
			t.Fatalf("load snapshots after restore: %v", err)
		}
		if len(remaining) != 0 {
			t.Fatalf("snapshots still persisted after restore = %v, want empty", remaining)
		}
	})
}

// rootInKernel reads the root qdisc of a device back from the kernel.
func rootInKernel(t *testing.T, link netlink.Link) netlink.Qdisc {
	t.Helper()

	qdiscs, err := netlink.QdiscList(link)
	if err != nil {
		t.Fatalf("list qdiscs for %q: %v", link.Attrs().Name, err)
	}
	root, err := rootQdisc(qdiscs)
	if err != nil {
		t.Fatalf("root qdisc for %q: %v", link.Attrs().Name, err)
	}
	return root
}

// VALIDATES: a multi-queue device that is up, whose mq root the kernel made itself,
// is shaped and released with no step by the operator. The kernel makes mq again,
// and Ze shapes the device again.
// PREVENTS: a multi-queue card that Ze refuses or that a release leaves without mq.
//
// The device is a tap. The kernel gives a veth and a dummy noqueue, whatever their
// number of queues.
func TestNetlinkIntegration_KernelMakesTheMultiQueueRootAgain(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	if _, err := os.Stat("/dev/net/tun"); errors.Is(err, os.ErrNotExist) {
		t.Skip("this kernel has no tun driver")
	}
	withTrafficNetNS(t, func() {
		const ifaceName = "ze_tc12"
		tap := &netlink.Tuntap{Mode: netlink.TUNTAP_MODE_TAP, Flags: netlink.TUNTAP_MULTI_QUEUE_DEFAULTS, NonPersist: true, Queues: 2}
		tap.Name = ifaceName
		if err := netlink.LinkAdd(tap); err != nil {
			t.Fatalf("add a tap with two queues: %v", err)
		}
		t.Cleanup(func() {
			for _, queue := range tap.Fds {
				queue.Close() //nolint:errcheck // best-effort cleanup
			}
		})
		link, err := netlink.LinkByName(ifaceName)
		if err != nil {
			t.Fatalf("link %q: %v", ifaceName, err)
		}
		if err := netlink.LinkSetUp(link); err != nil {
			t.Fatalf("set %q up: %v", ifaceName, err)
		}
		mustBeKernelMQ := func(when string) {
			t.Helper()
			root := rootInKernel(t, link)
			if root.Type() != "mq" {
				t.Fatalf("the root %s is %q, want mq", when, root.Type())
			}
			if got := root.Attrs().Handle; got != 0 {
				t.Fatalf("the mq root %s has handle %#x, want 0, the one of the kernel's own", when, got)
			}
		}
		mustBeKernelMQ("before Ze")

		registerSnapshotStore(t)
		b := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)
		for range 2 {
			if err := b.Apply(t.Context(), desiredTBF(ifaceName)); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if got := rootQdiscTypeInKernel(t, ifaceName); got != qdiscTypeTBF {
				t.Fatalf("applied root qdisc = %q, want tbf", got)
			}
			if err := b.RestoreOriginal(t.Context(), ifaceName); err != nil {
				t.Fatalf("RestoreOriginal: %v", err)
			}
			mustBeKernelMQ("after the release")
		}
	})
}

// VALIDATES: the kernel gets an installed root of the kind the config sets back as a
// new qdisc: without Ze's handle 1:0, and with its own parameters.
// PREVENTS: Linux changing Ze's root in place, which keeps 1:0 for fq and answers
// EINVAL for fq_codel.
func TestNetlinkIntegration_RestoreInstalledRootOfTheSameKind(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for kind, original := range map[traffic.QdiscType]func(index int) netlink.Qdisc{
		traffic.QdiscFQ: func(index int) netlink.Qdisc {
			return &netlink.Fq{QdiscAttrs: rootAttrs(index), Pacing: 1, Quantum: 9000}
		},
		traffic.QdiscFQCodel: func(index int) netlink.Qdisc {
			return &netlink.FqCodel{QdiscAttrs: rootAttrs(index), Flows: 512, Quantum: 9000}
		},
	} {
		t.Run(original(0).Type(), func(t *testing.T) {
			withTrafficNetNS(t, func() {
				const ifaceName = "ze_tc8"
				link := addTrafficVeth(t, ifaceName, "ze_tc9")
				if err := netlink.QdiscReplace(original(link.Attrs().Index)); err != nil {
					t.Fatalf("install the original root: %v", err)
				}
				before := rootInKernel(t, link)

				registerSnapshotStore(t)
				b := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)
				desired := map[string]traffic.InterfaceQoS{ifaceName: {Interface: ifaceName, Qdisc: traffic.Qdisc{Type: kind}}}
				if err := b.Apply(t.Context(), desired); err != nil {
					t.Fatalf("Apply: %v", err)
				}
				if got := rootInKernel(t, link).Attrs().Handle; got != tcHandle(0) {
					t.Fatalf("the root Ze installed has handle %#x, want 1:0", got)
				}

				if err := b.RestoreOriginal(t.Context(), ifaceName); err != nil {
					t.Fatalf("RestoreOriginal: %v", err)
				}
				after := rootInKernel(t, link)
				if after.Attrs().Handle == tcHandle(0) {
					t.Error("the released root still has Ze's handle 1:0")
				}
				if after.Type() != before.Type() {
					t.Errorf("the released root is %q, want %q", after.Type(), before.Type())
				}
				if got := quantumOf(after); got != 9000 {
					t.Errorf("the released root has quantum %d, want the original 9000", got)
				}

				next := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)
				if err := next.Apply(t.Context(), desired); err != nil {
					t.Errorf("Apply of the next Ze: %v", err)
				}
			})
		})
	}
}

// VALIDATES: on a multi-queue device, the command that Ze's refusals name gives a
// root that Ze accepts and restores.
// PREVENTS: a guide and an error that send the operator to the next refusal.
func TestNetlinkIntegration_FQRootMakesAMultiQueueDeviceUsable(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTrafficNetNS(t, func() {
		const ifaceName = "ze_tc10"
		if err := netlink.LinkAdd(&netlink.Veth{Name: ifaceName, NumTxQueues: 2, PeerName: "ze_tc11"}); err != nil {
			t.Fatalf("add a veth with two queues: %v", err)
		}
		link, err := netlink.LinkByName(ifaceName)
		if err != nil {
			t.Fatalf("link %q: %v", ifaceName, err)
		}
		index := link.Attrs().Index
		if err := netlink.QdiscReplace(&netlink.GenericQdisc{QdiscAttrs: rootAttrs(index), QdiscType: "mq"}); err != nil {
			t.Fatalf("install an mq root: %v", err)
		}
		registerSnapshotStore(t)
		b := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)

		err = b.Apply(t.Context(), desiredTBF(ifaceName))
		if err == nil {
			t.Fatal("Apply over mq = nil, want a refusal")
		}
		qdiscs, listErr := netlink.QdiscList(link)
		if listErr != nil {
			t.Fatalf("list qdiscs for %q: %v", ifaceName, listErr)
		}
		if want := replaceRootFix(ifaceName, qdiscs); !strings.Contains(err.Error(), want) {
			t.Errorf("Apply over mq = %v, want one that names %q", err, want)
		}

		// What replaceRootFix does.
		fix := &netlink.Fq{QdiscAttrs: rootAttrs(index), Pacing: 1}
		fix.Attrs().Handle = netlink.MakeHandle(2, 0)
		if err := netlink.QdiscReplace(fix); err != nil {
			t.Fatalf("replace the mq root: %v", err)
		}
		if err := b.Apply(t.Context(), desiredTBF(ifaceName)); err != nil {
			t.Fatalf("Apply over fq: %v", err)
		}
		if err := b.RestoreOriginal(t.Context(), ifaceName); err != nil {
			t.Fatalf("RestoreOriginal: %v", err)
		}
		if got := rootQdiscTypeInKernel(t, ifaceName); got != "fq" {
			t.Errorf("restored root qdisc = %q, want fq", got)
		}
	})
}

// ingressPolicerInKernel reads the police action the kernel holds at the
// backend's priority on an interface's ingress hook. It reports ok=false when
// no policer is installed there.
func ingressPolicerInKernel(t *testing.T, ifaceName string) (rateBytesPerSec uint32, ok bool) {
	t.Helper()

	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		t.Fatalf("link %q: %v", ifaceName, err)
	}
	filters, err := netlink.FilterList(link, netlink.HANDLE_MIN_INGRESS)
	if err != nil {
		t.Fatalf("list ingress filters for %q: %v", ifaceName, err)
	}
	for _, f := range filters {
		matchall, isMatchAll := f.(*netlink.MatchAll)
		if !isMatchAll || matchall.Priority != policerFilterPriority {
			continue
		}
		for _, action := range matchall.Actions {
			if police, isPolice := action.(*netlink.PoliceAction); isPolice {
				return police.Rate, true
			}
		}
	}
	return 0, false
}

// ingressFilterPresent reports whether the ingress hook holds a filter at the
// given priority.
func ingressFilterPresent(t *testing.T, ifaceName string, priority uint16) bool {
	t.Helper()

	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		t.Fatalf("link %q: %v", ifaceName, err)
	}
	filters, err := netlink.FilterList(link, netlink.HANDLE_MIN_INGRESS)
	if err != nil {
		t.Fatalf("list ingress filters for %q: %v", ifaceName, err)
	}
	for _, f := range filters {
		if f.Attrs().Priority == priority {
			return true
		}
	}
	return false
}

// VALIDATES: the subscriber upload rate reaches the kernel, and leaves it again
// on teardown.
//
// Goal: prove the ingress policer is really installed, not merely translated.
// Method: apply an InterfaceQoS carrying an Ingress policer to a veth in a
// throwaway namespace, then read the police action back out of the kernel by
// listing the ingress hook. A unit test over the translator proves the netlink message
// is well formed; only this proves the kernel accepted it.
//
// PREVENTS: a return to the state where upload-rate was stored, reported by
// `show l2tp shaper`, and enforced by nothing.
func TestNetlinkIntegration_IngressPolicerReachesTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTrafficNetNS(t, func() {
		const ifaceName = "ze_tc4"
		link := addTrafficVeth(t, ifaceName, "ze_tc5")
		replaceRootFQ(t, link)

		registerSnapshotStore(t)
		b := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)
		desired := map[string]traffic.InterfaceQoS{
			ifaceName: {
				Interface: ifaceName,
				Qdisc: traffic.Qdisc{
					Type:         traffic.QdiscHTB,
					DefaultClass: "default",
					Classes: []traffic.TrafficClass{
						{Name: "default", Rate: 10_000_000, Ceil: 10_000_000},
					},
				},
				Ingress: traffic.NewPolicer(8_000_000),
			},
		}
		if err := b.Apply(context.Background(), desired); err != nil {
			t.Fatalf("Apply: %v%s", err, kernelfeature.Explain("CONFIG_NET_ACT_POLICE"))
		}

		classes, err := netlink.ClassList(link, tcHandle(0))
		if err != nil {
			t.Fatalf("read kernel HTB classes: %v", err)
		}
		if len(classes) != 1 {
			t.Fatalf("kernel HTB class count = %d, want 1", len(classes))
		}
		htb, ok := classes[0].(*netlink.HtbClass)
		if !ok {
			t.Fatalf("kernel class type = %T, want HTB", classes[0])
		}
		if htb.Rate != 1_250_000 {
			t.Fatalf("kernel HTB rate = %d bytes/s, want 1250000 (10 Mbit/s)", htb.Rate)
		}
		if htb.Ceil != 1_250_000 {
			t.Fatalf("kernel HTB ceil = %d bytes/s, want 1250000 (10 Mbit/s)", htb.Ceil)
		}
		t.Logf("kernel HTB rate=%d bytes/s ceil=%d bytes/s", htb.Rate, htb.Ceil)

		rate, ok := ingressPolicerInKernel(t, ifaceName)
		if !ok {
			t.Fatal("the kernel holds no police action on the ingress hook: the upload rate is enforced by nothing")
		}
		// The kernel carries the policed rate in bytes per second.
		if rate != 1_000_000 {
			t.Fatalf("kernel police rate = %d bytes/s, want 1000000 (8 Mbit/s)", rate)
		}
		t.Logf("kernel ingress police rate=%d bytes/s", rate)

		if err := b.RestoreOriginal(context.Background(), ifaceName); err != nil {
			t.Fatalf("RestoreOriginal: %v", err)
		}
		if _, stillThere := ingressPolicerInKernel(t, ifaceName); stillThere {
			t.Fatal("the police action survived teardown: the next session on this interface inherits it")
		}
	})
}

// VALIDATES: the policer coexists with the two other owners of the clsact hook.
//
// Goal: prove that installing a subscriber policer does not disturb a filter
// another subsystem put on the same qdisc, and that removing the policer leaves
// that filter in place. The mirror path owns priority 1 and flow-export
// sampling owns priority 100; the policer is the third owner.
//
// Method: install a matchall filter at priority 1 by hand, standing in for the
// mirror, then apply and tear down the policer around it.
func TestNetlinkIntegration_IngressPolicerLeavesOtherHookOwnersAlone(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTrafficNetNS(t, func() {
		const ifaceName = "ze_tc6"
		link := addTrafficVeth(t, ifaceName, "ze_tc7")
		replaceRootFQ(t, link)
		linkIndex := link.Attrs().Index

		if err := netlink.QdiscAdd(ingressClsactQdisc(linkIndex)); err != nil {
			t.Fatalf("pre-create clsact qdisc: %v", err)
		}
		neighbor := &netlink.MatchAll{
			LinkIndex: linkIndex,
			Parent:    netlink.HANDLE_MIN_INGRESS,
			Priority:  1,
			Protocol:  unix.ETH_P_ALL,
			Actions: []netlink.Action{
				&netlink.GenericAction{Action: netlink.TC_ACT_PIPE},
			},
		}
		if err := netlink.FilterAdd(neighbor); err != nil {
			t.Fatalf("install the stand-in mirror filter: %v%s", err, kernelfeature.Explain("CONFIG_NET_ACT_GACT"))
		}

		registerSnapshotStore(t)
		b := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)
		desired := map[string]traffic.InterfaceQoS{
			ifaceName: {
				Interface: ifaceName,
				Qdisc: traffic.Qdisc{
					Type:         traffic.QdiscHTB,
					DefaultClass: "default",
					Classes:      []traffic.TrafficClass{{Name: "default", Rate: 1_000_000, Ceil: 1_000_000}},
				},
				Ingress: traffic.NewPolicer(2_000_000),
			},
		}
		if err := b.Apply(context.Background(), desired); err != nil {
			t.Fatalf("Apply: %v%s", err, kernelfeature.Explain("CONFIG_NET_ACT_POLICE"))
		}
		if !ingressFilterPresent(t, ifaceName, 1) {
			t.Fatal("installing the policer removed the other subsystem's filter")
		}
		if _, ok := ingressPolicerInKernel(t, ifaceName); !ok {
			t.Fatal("no policer installed beside the existing filter")
		}

		if err := b.RestoreOriginal(context.Background(), ifaceName); err != nil {
			t.Fatalf("RestoreOriginal: %v", err)
		}
		if !ingressFilterPresent(t, ifaceName, 1) {
			t.Fatal("removing the policer took the other subsystem's filter with it")
		}
	})
}

// VALIDATES: a u32 filter of protocol ip at the priority of the ingress policer refuses
// the upload limit before Ze changes the device, and the command of the refusal makes
// the device usable.
// PREVENTS: a raw EINVAL of the kernel after Ze replaced the root, and a command that
// Linux refuses because the filter has another kind or protocol than it names.
func TestNetlinkIntegration_ForeignIngressFilterIsRefused(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTrafficNetNS(t, func() {
		const ifaceName = "ze_tc12"
		link := addTrafficVeth(t, ifaceName, "ze_tc13")
		replaceRootFQ(t, link)
		index := link.Attrs().Index
		if err := netlink.QdiscAdd(ingressClsactQdisc(index)); err != nil {
			t.Fatalf("add the clsact qdisc: %v", err)
		}
		if err := netlink.FilterAdd(&netlink.U32{
			LinkIndex: index,
			Parent:    netlink.HANDLE_MIN_INGRESS,
			Priority:  policerFilterPriority,
			Protocol:  unix.ETH_P_IP,
			Actions:   []netlink.Action{&netlink.GenericAction{Action: netlink.TC_ACT_PIPE}},
		}); err != nil {
			t.Fatalf("add the u32 filter: %v%s", err, kernelfeature.Explain("CONFIG_NET_CLS_U32"))
		}
		registerSnapshotStore(t)
		b := newBackendWithOps(netlinkOps{}, nil, "boot-1", nil)

		err := b.Apply(t.Context(), desiredBoth(ifaceName))
		refused, ok := errors.AsType[*traffic.RefusedInterfaceError](err)
		if !ok {
			t.Fatalf("Apply = %v, want a traffic.RefusedInterfaceError", err)
		}
		if want := "tc filter del dev " + ifaceName + " ingress prio 200"; refused.Fix != want {
			t.Errorf("the fix is %q, want %q", refused.Fix, want)
		}
		if got := rootQdiscTypeInKernel(t, ifaceName); got != "fq" {
			t.Errorf("the root after the refusal is %q, want fq", got)
		}

		// What that command asks of the kernel: a priority, no kind and no protocol.
		fix := nl.NewNetlinkRequest(unix.RTM_DELTFILTER, unix.NLM_F_ACK)
		fix.AddData(&nl.TcMsg{
			Family:  nl.FAMILY_ALL,
			Ifindex: int32(index),
			Parent:  netlink.HANDLE_MIN_INGRESS,
			Info:    netlink.MakeHandle(policerFilterPriority, 0),
		})
		if _, err := fix.Execute(unix.NETLINK_ROUTE, 0); err != nil {
			t.Fatalf("delete the filter at the priority: %v", err)
		}
		if err := b.Apply(t.Context(), desiredBoth(ifaceName)); err != nil {
			t.Fatalf("Apply after the command: %v", err)
		}
		if err := b.RestoreOriginal(t.Context(), ifaceName); err != nil {
			t.Fatalf("RestoreOriginal: %v", err)
		}
	})
}
