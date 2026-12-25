//go:build linux

// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (Fix B)
// Overview: runner_exec.go -- runOrchestrated enters a per-test netns before spawning ze
// Related: netns_linux_test.go -- validates the fork-inherits-netns assumption (A-5)

package runner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"runtime"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// enterTestNetns locks the calling goroutine to its OS thread, switches it into
// a fresh named network namespace, and brings loopback up inside it. It returns
// a restore closure (call via defer) and the inode of the ORIGINAL (host)
// network namespace, which the runner passes to ze as the R-2 host-safety gate
// reference (see refuseHostNetnsFirewall in the firewall backend).
//
// It mirrors internal/component/iface/integration_helpers_linux_test.go's
// withNetNS, but returns an error instead of skipping so the runner can fail the
// suite loudly (AC-4) rather than silently pass: a kernel-networking suite that cannot get
// its own namespace must never fall through and program the host firewall.
//
// The thread stays locked for the whole test lifetime: ze, ze-peer, and compiled
// fixture helpers are fork+exec'd from this goroutine and inherit the thread's
// netns (assumption A-5, validated by TestNetnsLaunchChildInheritsNamespace), so they share one
// throwaway namespace and reach each other over 127.0.0.1. restore() must run on
// the same thread, so callers MUST defer it (never hand it to another goroutine).
func enterTestNetns(name string) (restore func(), hostInode uint64, err error) {
	runtime.LockOSThread()

	orig, err := netns.Get()
	if err != nil {
		runtime.UnlockOSThread()
		return nil, 0, fmt.Errorf("get current network namespace: %w", err)
	}

	var st unix.Stat_t
	if err := unix.Fstat(int(orig), &st); err != nil {
		orig.Close() //nolint:errcheck // best-effort close on cleanup/error path
		runtime.UnlockOSThread()
		return nil, 0, fmt.Errorf("stat host network namespace: %w", err)
	}
	hostInode = st.Ino

	// Best-effort: clear a stale namespace of the same name left by a prior test
	// that was SIGKILLed before its restore ran. Per-test names derive from the
	// recycled port, so a leaked bind-mount would otherwise fail NewNamed with
	// EEXIST on a later same-named test. Names are unique per concurrent test
	// (port), so this never removes a live peer's namespace.
	netns.DeleteNamed(name) //nolint:errcheck // best-effort; absent name is fine

	if err := shareNetnsDir(netnsDir); err != nil {
		orig.Close() //nolint:errcheck // best-effort close on cleanup/error path
		runtime.UnlockOSThread()
		return nil, 0, err
	}

	newNS, err := netns.NewNamed(name)
	if err != nil {
		orig.Close() //nolint:errcheck // best-effort close on cleanup/error path
		runtime.UnlockOSThread()
		return nil, 0, fmt.Errorf("create per-test network namespace %q (needs CAP_SYS_ADMIN; run the kernel-networking suites under sudo with ZE_TEST_NETNS=1): %w", name, err)
	}

	// 127.0.0.1 is dead until loopback is up: ze binds its API/BGP listeners and
	// ze-peer connects to them over 127.0.0.1:rec.Port. The netlink socket binds
	// to this locked thread's (new) namespace, so lo is brought up inside it.
	if err := bringLoopbackUp(); err != nil {
		_ = netns.Set(orig)
		orig.Close()            //nolint:errcheck // best-effort close on cleanup/error path
		newNS.Close()           //nolint:errcheck // best-effort close on cleanup/error path
		netns.DeleteNamed(name) //nolint:errcheck // best-effort cleanup on error path
		runtime.UnlockOSThread()
		return nil, 0, fmt.Errorf("bring loopback up in per-test network namespace %q: %w", name, err)
	}

	restore = func() {
		if setErr := netns.Set(orig); setErr != nil {
			logger().Warn("restore original network namespace", "netns", name, "error", setErr)
		}
		orig.Close()  //nolint:errcheck // best-effort close on cleanup/error path
		newNS.Close() //nolint:errcheck // best-effort close on cleanup/error path
		if delErr := netns.DeleteNamed(name); delErr != nil {
			logger().Warn("delete per-test network namespace", "netns", name, "error", delErr)
		}
		runtime.UnlockOSThread()
	}
	return restore, hostInode, nil
}

// netnsDir holds the file of each named network namespace, for the netns package
// and for `ip netns`.
const netnsDir = "/run/netns"

// shareNetnsDir makes dir a shared mount of its own, which is what `ip netns add`
// makes of it when it is not one yet. `ip` does that with a recursive bind of the
// directory over itself, so a namespace file that is mounted there already gets a
// second mount, hidden under the first. The runner then unmounts only the first,
// the file stays busy, and the next test with the same name cannot start. A
// directory that is shared before the first namespace is left alone by `ip`.
//
// The lock on dir keeps two runners from binding it at the same time, where the
// second would do to the first what `ip` does.
func shareNetnsDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // the mode that `ip netns` gives it, for users who list namespaces
		return fmt.Errorf("create the directory of the named network namespaces: %w", err)
	}
	lock, err := os.Open(dir) //nolint:gosec // a fixed path, or the directory of a test
	if err != nil {
		return fmt.Errorf("open %s to lock it: %w", dir, err)
	}
	defer lock.Close() //nolint:errcheck // a read-only handle; closing it releases the lock
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return fmt.Errorf("lock %s: %w", dir, err)
	}
	err = unix.Mount("", dir, "none", unix.MS_SHARED|unix.MS_REC, "")
	if err == nil {
		return nil
	}
	// EINVAL is the answer for a directory that is not a mount point.
	if !errors.Is(err, unix.EINVAL) {
		return fmt.Errorf("share the mounts of %s: %w", dir, err)
	}
	if err := unix.Mount(dir, dir, "none", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return fmt.Errorf("mount %s over itself: %w", dir, err)
	}
	if err := unix.Mount("", dir, "none", unix.MS_SHARED|unix.MS_REC, ""); err != nil {
		return fmt.Errorf("share the mounts of %s: %w", dir, err)
	}
	return nil
}

// provisionNetnsLinks creates each requested interface inside the current
// thread's network namespace, assigns its address (when set), and brings it up.
// It runs after enterTestNetns on the same locked OS thread, so the netlink socket
// binds to the per-test namespace and nothing reaches the host. A link
// that a policy-routing next-hop routes through must exist and carry a connected
// subnet before ze applies config, or RouteAdd fails with "network is
// unreachable" (that is exactly what left test/policy 005 red).
//
// A spec with no Peer becomes a dummy: it gives the namespace an interface and a
// connected route, and nothing more. A spec WITH a Peer becomes a veth pair with
// both ends in this namespace, so a frame broadcast from one end arrives on the
// other. That is the only shape in which a daemon and a client can exchange real
// Ethernet frames, which is what PPPoE discovery (RFC 2516) is made of. A
// non-zero VLAN adds an 802.1Q sub-interface over every end created.
//
// Failure is fatal to the test: a missing interface means the daemon cannot
// reach the state the test asserts, so surfacing the error is honest where a
// silent skip would hide a real regression.
func provisionNetnsLinks(links []NetnsLinkSpec) error {
	for _, l := range links {
		if err := addNetnsLink(l); err != nil {
			return err
		}
		// The address belongs to the near end only. A veth peer is the far side of
		// the segment, and a test that wants it addressed says so with its own spec.
		if err := setUpNetnsLink(l.Name, l.Address); err != nil {
			return err
		}
		if l.Peer != "" {
			if err := setUpNetnsLink(l.Peer, netip.Prefix{}); err != nil {
				return err
			}
		}
		if l.VLAN == 0 {
			continue
		}
		for _, parent := range []string{l.Name, l.Peer} {
			if parent == "" {
				continue
			}
			if err := addNetnsVLAN(parent, l.VLAN); err != nil {
				return err
			}
		}
	}
	return nil
}

// addNetnsLink creates the link (or link pair) a spec describes. Both ends of a
// veth are created by the single LinkAdd, so the peer needs no call of its own.
func addNetnsLink(l NetnsLinkSpec) error {
	var link netlink.Link
	if l.Peer == "" {
		link = &netlink.Dummy{Name: l.Name}
	} else {
		link = &netlink.Veth{Name: l.Name, PeerName: l.Peer}
	}
	if err := netlink.LinkAdd(link); err != nil {
		return fmt.Errorf("create netns link %q: %w", l.Name, err)
	}
	return nil
}

// addNetnsVLAN creates <parent>.<tag> over an existing link and brings it up.
// The parent must already be up: an 802.1Q sub-interface of a down parent stays
// operationally down, and a socket bound to it receives nothing.
func addNetnsVLAN(parent string, tag uint16) error {
	parentLink, err := netlink.LinkByName(parent)
	if err != nil {
		return fmt.Errorf("find netns link %q to attach vlan %d: %w", parent, tag, err)
	}
	var nb textbuf.Buffer
	name := nb.Str(parent).Byte('.').Int(int64(tag)).String()
	vlan := &netlink.Vlan{
		Name:         name,
		ParentIndex:  parentLink.Attrs().Index,
		VlanId:       int(tag),
		VlanProtocol: netlink.VLAN_PROTOCOL_8021Q,
	}
	if err := netlink.LinkAdd(vlan); err != nil {
		return fmt.Errorf("create netns vlan link %q: %w", name, err)
	}
	return setUpNetnsLink(name, netip.Prefix{})
}

// setUpNetnsLink assigns an optional address to an existing link and brings it
// up. An invalid prefix means "no address", which is the common case for the far
// end of a veth and for every VLAN sub-interface.
func setUpNetnsLink(name string, addr netip.Prefix) error {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return fmt.Errorf("find netns link %q after create: %w", name, err)
	}
	if addr.IsValid() {
		parsed, parseErr := netlink.ParseAddr(addr.String())
		if parseErr != nil {
			return fmt.Errorf("parse address %q for netns link %q: %w", addr, name, parseErr)
		}
		if err := netlink.AddrAdd(link, parsed); err != nil {
			return fmt.Errorf("add address %q to netns link %q: %w", addr, name, err)
		}
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("bring netns link %q up: %w", name, err)
	}
	return nil
}

// bringLoopbackUp sets the "lo" link up in the current thread's namespace.
func bringLoopbackUp() error {
	lo, err := netlink.LinkByName("lo")
	if err != nil {
		return fmt.Errorf("find lo: %w", err)
	}
	if err := netlink.LinkSetUp(lo); err != nil {
		return fmt.Errorf("set lo up: %w", err)
	}
	return nil
}

// loopbackUsableWait bounds the wait for a new loopback address to accept a listener,
// and loopbackUsablePoll is the time between two tries.
const (
	loopbackUsableWait = 10 * time.Second
	loopbackUsablePoll = 5 * time.Millisecond
)

// provisionNetnsLoopback puts each address on the "lo" link of the current
// thread's namespace, as a host address. It runs after enterTestNetns on the same
// locked OS thread. It returns when each address accepts a listener: the kernel ends
// the tentative state of a new address in a worker of its own, on loopback too, and a
// bind before that is refused.
func provisionNetnsLoopback(addresses []net.IP) error {
	if len(addresses) == 0 {
		return nil
	}
	lo, err := netlink.LinkByName("lo")
	if err != nil {
		return fmt.Errorf("find lo: %w", err)
	}
	for _, ip := range addresses {
		host := net.IPNet{IP: ip, Mask: net.CIDRMask(8*len(ip), 8*len(ip))}
		if err := netlink.AddrAdd(lo, &netlink.Addr{IPNet: &host}); err != nil {
			return fmt.Errorf("add %s to the loopback of the per-test network namespace: %w", ip, err)
		}
	}
	deadline := time.Now().Add(loopbackUsableWait)
	for _, ip := range addresses {
		for !loopbackBindable(ip) {
			if time.Now().After(deadline) {
				return fmt.Errorf("the loopback of the per-test network namespace has %s, but no listener opened on it within %s", ip, loopbackUsableWait)
			}
			time.Sleep(loopbackUsablePoll)
		}
	}
	return nil
}

// testNetnsName derives a filesystem-safe, per-test-unique namespace name. The
// port is unique per concurrently-running test (see ports.go), so distinct tests
// in the 20-way pool never collide on a named-netns bind-mount path.
func testNetnsName(nick string, port int) string {
	var tb textbuf.Buffer
	tb.Str("ze-t-")
	for _, r := range nick {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			tb.Byte(byte(r))
		default:
			tb.Byte('_')
		}
	}
	// Namespace names live at /run/netns/<name>; keep them short and unique.
	name := tb.String()
	if len(name) > 40 {
		name = name[:40]
	}
	var pb textbuf.Buffer
	return pb.Str(name).Byte('-').Int(int64(port)).String()
}

// netnsDialContext answers a DialContext whose socket is opened inside the
// named per-test namespace. enterTestNetns moves only the test's locked
// thread, and net/http dials from a goroutine of its own
// (Transport.dialConnFor) on whatever thread the scheduler picks, so an
// http= check against a daemon listening on the namespace's 127.0.0.1 reached
// the host's loopback instead and was refused. The dial locks its own thread,
// enters the namespace for socket and connect, then restores the thread
// before it unlocks it. A socket keeps the namespace it was created in, so the
// connection stays in the test's namespace after the thread leaves it.
//
// FallbackDelay is negative so a name that resolves to both families is
// dialed serially on this thread: the dual-stack racer starts goroutines of
// its own, which would dial from the host namespace again.
func netnsDialContext(name string) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		target, err := netns.GetFromName(name)
		if err != nil {
			return nil, fmt.Errorf("open per-test network namespace %q for an HTTP check: %w", name, err)
		}
		defer target.Close() //nolint:errcheck // a read-only namespace handle, nothing to flush

		runtime.LockOSThread()
		orig, err := netns.Get()
		if err != nil {
			runtime.UnlockOSThread()
			return nil, fmt.Errorf("read the dialing thread's network namespace: %w", err)
		}
		defer orig.Close() //nolint:errcheck // a read-only namespace handle, nothing to flush

		if err := netns.Set(target); err != nil {
			runtime.UnlockOSThread()
			return nil, fmt.Errorf("enter per-test network namespace %q for an HTTP check: %w", name, err)
		}
		dialer := net.Dialer{FallbackDelay: -1}
		conn, dialErr := dialer.DialContext(ctx, network, address)
		if err := netns.Set(orig); err != nil {
			// The thread is still in the test namespace, so it stays locked:
			// the runtime ends a locked thread when its goroutine exits,
			// rather than handing it to another goroutine.
			if conn != nil {
				_ = conn.Close() //nolint:errcheck // the restore error is the one reported
			}
			return nil, fmt.Errorf("leave per-test network namespace %q after an HTTP dial: %w", name, err)
		}
		runtime.UnlockOSThread()
		return conn, dialErr
	}
}
