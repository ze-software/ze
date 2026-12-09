//go:build linux

// Design: docs/architecture/bgp/interface-event-reactions.md -- RFC 2545 shared-prefix loss and restore re-advertisement.
// Related: register_rfc2545_condition_flip_linux.go -- registers the driver and status observer.
// Related: plugin_fixture_scoped_peer_prefix_linux.go -- retained-TCP prefix flip pattern.
package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	rfc2545FlipPeer          = "2001:db8:5750::2"
	rfc2545FlipLocal         = "2001:db8:5750::1"
	rfc2545FlipBound         = "2001:db8:5750::1/128"
	rfc2545FlipCover         = "2001:db8:5750::100/64"
	rfc2545FlipRouterAddr    = "2001:db8:5750::2/64"
	rfc2545FlipSourcePeer    = "2001:db8:5759::9"
	rfc2545FlipSourceLocal   = "2001:db8:5759::1/64"
	rfc2545FlipSourceAddr    = "2001:db8:5759::9/64"
	rfc2545FlipSourceV4Local = "192.0.2.1/24"
	rfc2545FlipSourceV4Addr  = "192.0.2.9/24"
	rfc2545FlipWirePrefix    = "flip-wire-"
	rfc2545FlipStatusPrefix  = "flip-status-"
	rfc2545FlipModeForked    = "forked"
	rfc2545FlipLinkSender    = "sp"
	rfc2545FlipLinkRouter    = "p0"
	rfc2545FlipLinkSource    = "sn"
	rfc2545FlipLinkFar       = "n0"
	rfc2545FlipLoopback      = "lo"
	rfc2545FlipV6Family      = "ipv6/unicast"
	rfc2545FlipV4Family      = "ipv4/unicast"
	rfc2545FlipSubjectV6Hex  = "3020010db85760"
	rfc2545FlipControlV6Hex  = "3020010db85761"
	rfc2545FlipControlV4Hex  = "18c63364"
	rfc2545FlipHostMask      = "/128"
	rfc2545FlipTriggerCmd    = "update text origin igp nhop 2001:db8:5759::1 mp ipv6/unicast add 2001:db8:5799::/48"
	rfc2545FlipDeadline      = 95 * time.Second
)

func rfc2545FlipReplayCmd(fam string) string {
	return ribevents.ReplayRoutesCommand + " " + rfc2545FlipPeer + " 0 family " + fam
}

var rfc2545FlipSentinels = [2]string{"2001:db8:5751::1", "2001:db8:5752::1"}

// rfc2545FlipLog preserves daemon output and recognizes complete listener-start
// and listener-stop log lines for the two configured loopback sentinels. Safe
// for concurrent stdout/stderr copiers. Each line is bounded; overflow fails.
type rfc2545FlipLog struct {
	mu        sync.Mutex
	sink      io.Writer
	line      [16384]byte
	used      int
	listeners [2]bool
	removals  [2]bool
}

func (o *rfc2545FlipLog) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, err := o.sink.Write(data); err != nil {
		return 0, err
	}
	for _, value := range data {
		if value == '\n' {
			line := o.line[:o.used]
			if bytes.Contains(line, []byte(`msg="iface: address added, starting listeners"`)) {
				if bytes.Contains(line, []byte("subsystem=bgp.reactor ")) {
					for index, sentinel := range rfc2545FlipSentinels {
						if bytes.Contains(line, []byte("address="+sentinel+" ")) {
							o.listeners[index] = true
						}
					}
				}
			}
			if bytes.Contains(line, []byte(`msg="iface: address removed, stopping listener"`)) {
				if bytes.Contains(line, []byte("subsystem=bgp.reactor ")) {
					for index, sentinel := range rfc2545FlipSentinels {
						if bytes.Contains(line, []byte("address="+sentinel+" ")) {
							o.removals[index] = true
						}
					}
				}
			}
			o.used = 0
			continue
		}
		if o.used == len(o.line) {
			return 0, errors.New("rfc2545-condition-flip daemon output exceeded bounded line length")
		}
		o.line[o.used] = value
		o.used++
	}
	return len(data), nil
}

func (o *rfc2545FlipLog) listener(index int) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.listeners[index]
}

func (o *rfc2545FlipLog) removed(index int) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.removals[index]
}

// rfc2545ConditionFlipDriver removes and restores a real shared global IPv6 /64
// prefix while keeping the recipient's TCP session alive on its /128 bound
// address and explicit link host route. Every child is reaped before owned
// namespaces are removed.
func rfc2545ConditionFlipDriver(ctx context.Context, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, rfc2545FlipDeadline)
	defer cancel()
	forked := false
	if len(args) > 0 {
		if args[0] == rfc2545FlipModeForked {
			forked = true
			args = args[1:]
		}
	}
	plan, err := parseNetnsRunArgs(args)
	if err != nil {
		return err
	}
	if len(plan.peers) != 2 {
		return errors.New("rfc2545-condition-flip needs exactly one recipient peer and one source peer")
	}
	if plan.peers[0].namespace != clampedRoleRouter {
		return errors.New("rfc2545-condition-flip first peer must be the recipient in router")
	}
	if plan.peers[1].namespace != clampedRoleFar {
		return errors.New("rfc2545-condition-flip second peer must be the source in far")
	}
	if plan.peers[1].after == "" {
		return errors.New("rfc2545-condition-flip source peer must wait for recipient establishment")
	}
	runtime.LockOSThread()
	orig, err := netns.Get()
	if err != nil {
		return err
	}
	defer orig.Close() //nolint:errcheck // cleanup after all children have been reaped
	var topology jointSubnetTopology
	defer topology.path.remove()
	if err := topology.create(plan.prefix, orig); err != nil {
		return err
	}
	if err := rfc2545FlipTopology(&topology.path); err != nil {
		return err
	}
	return rfc2545FlipRun(ctx, plan, &topology.path, orig, forked)
}

// rfc2545FlipTopology builds the three-namespace topology with automatic IPv6
// link-local generation disabled so no unrelated /64 masks prefix removal.
func rfc2545FlipTopology(path *clampedPath) error {
	for _, pair := range []jointSubnetLink{
		{path.sender, path.router, rfc2545FlipLinkSender, rfc2545FlipLinkRouter},
		{path.sender, path.far, rfc2545FlipLinkSource, rfc2545FlipLinkFar},
	} {
		veth := &netlink.Veth{
			Name:          pair.leftName,
			PeerName:      pair.rightName,
			PeerNamespace: netlink.NsFd(int(pair.right.ns)),
		}
		if err := pair.left.handle.LinkAdd(veth); err != nil {
			return fmt.Errorf("rfc2545-condition-flip create %s/%s: %w", pair.leftName, pair.rightName, err)
		}
		for _, end := range []struct {
			owner *testNetns
			name  string
		}{
			{pair.left, pair.leftName},
			{pair.right, pair.rightName},
		} {
			link, err := end.owner.handle.LinkByName(end.name)
			if err != nil {
				return err
			}
			if err := end.owner.handle.LinkSetIP6AddrGenMode(link, bfdLinkLocalAddrGenModeNone); err != nil {
				return err
			}
			if err := end.owner.configureLink(end.name, 1500); err != nil {
				return err
			}
		}
	}
	for _, entry := range []struct {
		owner     *testNetns
		link      string
		addresses []string
	}{
		{path.sender, rfc2545FlipLoopback, []string{rfc2545FlipSentinels[0] + rfc2545FlipHostMask, rfc2545FlipSentinels[1] + rfc2545FlipHostMask}},
		{path.sender, rfc2545FlipLinkSender, []string{rfc2545FlipBound, rfc2545FlipCover}},
		{path.router, rfc2545FlipLinkRouter, []string{rfc2545FlipRouterAddr}},
		{path.sender, rfc2545FlipLinkSource, []string{rfc2545FlipSourceLocal}},
		{path.far, rfc2545FlipLinkFar, []string{rfc2545FlipSourceAddr}},
	} {
		if err := entry.owner.addAddrsNoDAD(entry.link, entry.addresses...); err != nil {
			return err
		}
	}
	for _, entry := range []struct {
		owner   *testNetns
		link    string
		address string
	}{
		{path.sender, rfc2545FlipLinkSource, rfc2545FlipSourceV4Local},
		{path.far, rfc2545FlipLinkFar, rfc2545FlipSourceV4Addr},
	} {
		link, err := entry.owner.handle.LinkByName(entry.link)
		if err != nil {
			return err
		}
		parsed, err := netlink.ParseAddr(entry.address)
		if err != nil {
			return err
		}
		if err := entry.owner.handle.AddrAdd(link, parsed); err != nil {
			return fmt.Errorf("rfc2545-condition-flip add %s on %s: %w", entry.address, entry.link, err)
		}
	}
	link, err := path.sender.handle.LinkByName(rfc2545FlipLinkSender)
	if err != nil {
		return err
	}
	peerNet, err := netlink.ParseIPNet(rfc2545FlipPeer + rfc2545FlipHostMask)
	if err != nil {
		return err
	}
	if err := path.sender.handle.RouteAdd(&netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       peerNet,
		Scope:     netlink.SCOPE_LINK,
	}); err != nil {
		return fmt.Errorf("rfc2545-condition-flip retain peer TCP host route: %w", err)
	}
	if err := rfc2545FlipSentinelState(path.sender, true); err != nil {
		return err
	}
	return rfc2545FlipKernelState(path.sender, true)
}

// rfc2545FlipRemoveSentinels deletes both startup loopback sentinels. The
// caller MUST await both daemon listener-removal logs before reusing either
// sentinel as a post-refresh barrier.
func rfc2545FlipRemoveSentinels(sender *testNetns) error {
	link, err := sender.handle.LinkByName(rfc2545FlipLoopback)
	if err != nil {
		return err
	}
	for _, sentinel := range rfc2545FlipSentinels {
		address, err := netlink.ParseAddr(sentinel + rfc2545FlipHostMask)
		if err != nil {
			return err
		}
		if err := sender.handle.AddrDel(link, address); err != nil {
			return err
		}
	}
	return rfc2545FlipSentinelState(sender, false)
}

// rfc2545FlipSentinelState reads back the exact loopback sentinel addresses.
func rfc2545FlipSentinelState(sender *testNetns, present bool) error {
	link, err := sender.handle.LinkByName(rfc2545FlipLoopback)
	if err != nil {
		return err
	}
	addresses, err := sender.handle.AddrList(link, netlink.FAMILY_V6)
	if err != nil {
		return err
	}
	for _, sentinel := range rfc2545FlipSentinels {
		found := false
		want := netip.MustParseAddr(sentinel)
		for _, address := range addresses {
			addr, ok := netip.AddrFromSlice(address.IP)
			if !ok {
				return fmt.Errorf("rfc2545-condition-flip unreadable sentinel address %v", address)
			}
			if addr.Unmap() != want {
				continue
			}
			ones, bits := address.Mask.Size()
			if ones != 128 {
				return fmt.Errorf("rfc2545-condition-flip sentinel %s has prefix length %d", sentinel, ones)
			}
			if bits != 128 {
				return fmt.Errorf("rfc2545-condition-flip sentinel %s has address width %d", sentinel, bits)
			}
			if address.Flags&unix.IFA_F_TENTATIVE != 0 {
				return fmt.Errorf("rfc2545-condition-flip sentinel %s is tentative", sentinel)
			}
			found = true
		}
		if found != present {
			return fmt.Errorf("rfc2545-condition-flip sentinel %s present=%t, want %t", sentinel, found, present)
		}
	}
	return nil
}

// rfc2545FlipChange removes or restores the covering /64 prefix on sp, reads
// back the kernel state, and adds the loopback listener sentinel to fence
// addressSync's link-scope refresh.
func rfc2545FlipChange(sender *testNetns, present bool, sentinel string) error {
	link, err := sender.handle.LinkByName(rfc2545FlipLinkSender)
	if err != nil {
		return err
	}
	address, err := netlink.ParseAddr(rfc2545FlipCover)
	if err != nil {
		return err
	}
	if present {
		if err := sender.addAddrsNoDAD(rfc2545FlipLinkSender, rfc2545FlipCover); err != nil {
			return err
		}
	} else {
		if err := sender.handle.AddrDel(link, address); err != nil {
			return err
		}
	}
	if err := rfc2545FlipKernelState(sender, present); err != nil {
		return err
	}
	return sender.addAddrsNoDAD(rfc2545FlipLoopback, sentinel+rfc2545FlipHostMask)
}

// rfc2545FlipKernelState verifies both the shared /64 prefix condition and the
// independent /128 address and host route that keep TCP alive.
func rfc2545FlipKernelState(sender *testNetns, present bool) error {
	addresses, err := sender.handle.AddrList(nil, netlink.FAMILY_V6)
	if err != nil {
		return err
	}
	bound := false
	covered := false
	peer := netip.MustParseAddr(rfc2545FlipPeer)
	wantBound := netip.MustParsePrefix(rfc2545FlipBound)
	for _, address := range addresses {
		addr, ok := netip.AddrFromSlice(address.IP)
		if !ok {
			return fmt.Errorf("rfc2545-condition-flip unreadable kernel address %v", address)
		}
		ones, _ := address.Mask.Size()
		prefix := netip.PrefixFrom(addr.Unmap(), ones)
		if prefix == wantBound {
			bound = true
		}
		if prefix.Contains(peer) {
			covered = true
		}
	}
	if !bound {
		return fmt.Errorf("rfc2545-condition-flip lost bound address %s", rfc2545FlipBound)
	}
	if covered != present {
		return fmt.Errorf("rfc2545-condition-flip kernel membership=%t, want %t", covered, present)
	}
	link, err := sender.handle.LinkByName(rfc2545FlipLinkSender)
	if err != nil {
		return err
	}
	destination := &net.IPNet{IP: net.ParseIP(rfc2545FlipPeer), Mask: net.CIDRMask(128, 128)}
	routes, err := sender.handle.RouteListFiltered(netlink.FAMILY_V6, &netlink.Route{Dst: destination}, netlink.RT_FILTER_DST)
	if err != nil {
		return err
	}
	for index := range routes {
		route := &routes[index]
		if route.Dst == nil {
			continue
		}
		if !route.Dst.IP.Equal(destination.IP) {
			continue
		}
		ones, bits := route.Dst.Mask.Size()
		if ones != 128 {
			continue
		}
		if bits != 128 {
			continue
		}
		if route.LinkIndex != link.Attrs().Index {
			continue
		}
		if route.Family != netlink.FAMILY_V6 {
			continue
		}
		if route.Table != unix.RT_TABLE_MAIN {
			continue
		}
		if route.Type != unix.RTN_UNICAST {
			continue
		}
		if len(route.Gw) != 0 {
			continue
		}
		return nil
	}
	return fmt.Errorf("rfc2545-condition-flip lost explicit host route %s on %s", destination, rfc2545FlipLinkSender)
}

// rfc2545FlipRun drives the recipient, speaker daemon, and single source peer
// across initial advertisement, shared-prefix removal, shared-prefix
// restoration, and optional forked-store withdrawal verification.
func rfc2545FlipRun(ctx context.Context, plan *netnsRunPlan, path *clampedPath, orig netns.NsHandle, forked bool) error {
	watched := &watchedProcesses{exits: make(chan processExit, 3)}
	defer watched.stop()
	var outputs [2]jointSubnetOutput
	if err := startJointSubnetPeer(ctx, plan.peers[0], path.router, orig, &outputs[0], watched); err != nil {
		return err
	}
	log := &rfc2545FlipLog{sink: os.Stdout}
	command, err := scopedPrefixStartDaemon(ctx, plan, path.sender, orig, log)
	if err != nil {
		return err
	}
	watched.watch(command, "rfc2545-condition-flip speaker", true)
	if err := scopedPrefixAwait(ctx, watched, func() (bool, error) {
		return peerFileExists(plan.peers[1].after)
	}); err != nil {
		return err
	}
	if err := rfc2545FlipRemoveSentinels(path.sender); err != nil {
		return err
	}
	for index, sentinel := range rfc2545FlipSentinels {
		if err := scopedPrefixAwait(ctx, watched, func() (bool, error) {
			return log.removed(index), nil
		}); err != nil {
			return fmt.Errorf("rfc2545-condition-flip no startup listener removal for %s: %w", sentinel, err)
		}
	}
	if err := startJointSubnetPeer(ctx, plan.peers[1], path.far, orig, &outputs[1], watched); err != nil {
		return err
	}
	if err := scopedPrefixAwait(ctx, watched, func() (bool, error) {
		return peerFileExists(rfc2545FlipStatusPrefix + "1")
	}); err != nil {
		return fmt.Errorf("rfc2545-condition-flip phase 1 wire/status fence: %w", err)
	}
	for flip := range 2 {
		sentinel := rfc2545FlipSentinels[flip]
		restore := flip == 1
		if err := rfc2545FlipChange(path.sender, restore, sentinel); err != nil {
			return err
		}
		if err := scopedPrefixAwait(ctx, watched, func() (bool, error) {
			return log.listener(flip), nil
		}); err != nil {
			return fmt.Errorf("rfc2545-condition-flip no post-refresh listener fence for %s: %w", sentinel, err)
		}
		netnsSay("REFRESH-FENCED: ", sentinel)
		statusFile := rfc2545FlipStatusPrefix + strconv.Itoa(flip+2)
		if err := scopedPrefixAwait(ctx, watched, func() (bool, error) {
			return peerFileExists(statusFile)
		}); err != nil {
			return fmt.Errorf("rfc2545-condition-flip phase %d wire/status fence: %w", flip+2, err)
		}
	}
	if forked {
		if err := scopedPrefixAwait(ctx, watched, func() (bool, error) {
			return peerFileExists(rfc2545FlipStatusPrefix + "4")
		}); err != nil {
			return fmt.Errorf("rfc2545-condition-flip phase 4 forked withdrawal fence: %w", err)
		}
	}
	if err := scopedPrefixAwait(ctx, watched, func() (bool, error) {
		for index := range outputs {
			passed, err := outputs[index].verdict()
			if err != nil {
				return false, err
			}
			if !passed {
				return false, nil
			}
		}
		return true, nil
	}); err != nil {
		return err
	}
	watched.stop()
	for index := range outputs {
		if _, err := outputs[index].verdict(); err != nil {
			return err
		}
	}
	netnsSay("WIRE-PASSED: rfc2545 shared prefix loss/restore re-advertised in place on one TCP connection")
	return nil
}

// rfc2545ConditionFlipStatusDriver checks peer TCP identity after each wire
// fence and, in forked mode, verifies forked bgp-adj-rib-in family-scoped
// replay provenance and post-flip live withdrawal cleanup.
func rfc2545ConditionFlipStatusDriver(ctx context.Context, args []string) error {
	forked := false
	if len(args) > 1 {
		return errors.New("rfc2545-condition-flip-status takes at most one argument (forked)")
	}
	if len(args) == 1 {
		if args[0] != rfc2545FlipModeForked {
			return fmt.Errorf("rfc2545-condition-flip-status unknown argument %q", args[0])
		}
		forked = true
	}
	return Observe(ctx, "rfc2545-condition-flip-status", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		var localPort, remotePort any
		for phase := range 3 {
			wireFile := rfc2545FlipWirePrefix + strconv.Itoa(phase+1)
			if err := rfc2545FlipWaitFile(ctx, wireFile); err != nil {
				return err
			}
			var err error
			localPort, remotePort, err = rfc2545FlipCheckPeerDetail(ctx, plugin, phase+1, localPort, remotePort)
			if err != nil {
				return err
			}
			if err := os.WriteFile(rfc2545FlipStatusPrefix+strconv.Itoa(phase+1), nil, 0o600); err != nil {
				return err
			}
		}
		if forked {
			if err := rfc2545FlipVerifyForkedStoreBeforeWithdraw(ctx, plugin); err != nil {
				return err
			}
			if _, _, err := plugin.UpdateRoute(ctx, rfc2545FlipSourcePeer, rfc2545FlipTriggerCmd); err != nil {
				return fmt.Errorf("rfc2545-condition-flip trigger source withdrawal: %w", err)
			}
			if err := rfc2545FlipWaitFile(ctx, rfc2545FlipWirePrefix+"4"); err != nil {
				return err
			}
			if err := rfc2545FlipWaitForkedStoreCleared(ctx, plugin); err != nil {
				return err
			}
			if _, _, err := rfc2545FlipCheckPeerDetail(ctx, plugin, 4, localPort, remotePort); err != nil {
				return err
			}
			netnsSay("FORKED-WITHDRAW-VERIFIED: live withdrawal cleared forked store without resurrection")
			if err := os.WriteFile(rfc2545FlipStatusPrefix+"4", nil, 0o600); err != nil {
				return err
			}
		}
		// The outer fixture owns completion and joins both held peers.
		<-ctx.Done()
		return nil
	})
}

func rfc2545FlipWaitFile(ctx context.Context, name string) error {
	var fileErr error
	if !Poll(ctx, 1000, clampedPeerPoll, func() bool {
		present, err := peerFileExists(name)
		if err != nil {
			fileErr = err
			return true
		}
		return present
	}) {
		return fmt.Errorf("rfc2545-condition-flip missing wire fence %s", name)
	}
	return fileErr
}

func rfc2545FlipCheckPeerDetail(ctx context.Context, plugin *sdk.Plugin, phase int, localPort, remotePort any) (any, any, error) {
	status, data, err := dispatchMap(ctx, plugin, "show bgp | limit peer receive | extensive")
	if err != nil {
		return nil, nil, err
	}
	if status != statusDone {
		return nil, nil, fmt.Errorf("rfc2545-condition-flip phase %d peer detail status=%s", phase, status)
	}
	peers, ok := data["peers"].([]any)
	if !ok {
		return nil, nil, errors.New("rfc2545-condition-flip peer detail missing peers list")
	}
	var row map[string]any
	for _, entry := range peers {
		candidate, isMap := entry.(map[string]any)
		if isMap && candidate[columnAddress] == rfc2545FlipPeer {
			row = candidate
			break
		}
	}
	if row == nil {
		return nil, nil, fmt.Errorf("rfc2545-condition-flip peer detail missing recipient %s", rfc2545FlipPeer)
	}
	for key, want := range map[string]any{
		"local-ip":                  rfc2545FlipLocal,
		fieldState:                  stateEstablished,
		fieldConnectionsEstablished: float64(1),
		"connections-dropped":       float64(0),
	} {
		if row[key] != want {
			return nil, nil, fmt.Errorf("rfc2545-condition-flip phase %d %s=%v, want %v", phase, key, row[key], want)
		}
	}
	if phase == 1 {
		localPort, remotePort = row["local-port"], row["remote-port"]
		if localPort == nil {
			return nil, nil, errors.New("rfc2545-condition-flip local TCP port missing")
		}
		if remotePort == nil {
			return nil, nil, errors.New("rfc2545-condition-flip remote TCP port missing")
		}
		return localPort, remotePort, nil
	}
	if row["local-port"] != localPort {
		return nil, nil, fmt.Errorf("rfc2545-condition-flip phase %d local TCP port changed", phase)
	}
	if row["remote-port"] != remotePort {
		return nil, nil, fmt.Errorf("rfc2545-condition-flip phase %d remote TCP port changed", phase)
	}
	return localPort, remotePort, nil
}

func rfc2545FlipVerifyForkedStoreBeforeWithdraw(ctx context.Context, plugin *sdk.Plugin) error {
	var v6Page ribevents.ReplayPage
	status, err := Dispatch(ctx, plugin, rfc2545FlipReplayCmd(rfc2545FlipV6Family), &v6Page)
	if err != nil {
		return err
	}
	if status != statusDone {
		return fmt.Errorf("rfc2545-condition-flip forked ipv6 replay-routes status=%s", status)
	}
	if v6Page.Family != rfc2545FlipV6Family {
		return fmt.Errorf("rfc2545-condition-flip forked ipv6 replay-routes family=%q, want %q", v6Page.Family, rfc2545FlipV6Family)
	}
	if v6Page.IngestedMsgID != nil {
		return fmt.Errorf("rfc2545-condition-flip forked store unexpectedly set aggregate ingested-msg-id=%d", *v6Page.IngestedMsgID)
	}
	if v6Page.More {
		return errors.New("rfc2545-condition-flip forked ipv6 replay-routes unexpectedly reported more=true")
	}
	if v6Page.LastCursor == "" {
		return errors.New("rfc2545-condition-flip forked ipv6 replay-routes missing last-cursor")
	}
	if len(v6Page.Routes) != 1 {
		return fmt.Errorf("rfc2545-condition-flip forked ipv6 replay-routes count=%d, want 1", len(v6Page.Routes))
	}
	if !strings.EqualFold(v6Page.Routes[0].NLRIHex, rfc2545FlipSubjectV6Hex) {
		return fmt.Errorf("rfc2545-condition-flip forked ipv6 replay-routes nlri=%q, want %q", v6Page.Routes[0].NLRIHex, rfc2545FlipSubjectV6Hex)
	}
	if v6Page.Routes[0].MsgID == 0 {
		return errors.New("rfc2545-condition-flip forked ipv6 replay-routes lost nonzero original receive msg-id")
	}

	var v4Page ribevents.ReplayPage
	status, err = Dispatch(ctx, plugin, rfc2545FlipReplayCmd(rfc2545FlipV4Family), &v4Page)
	if err != nil {
		return err
	}
	if status != statusDone {
		return fmt.Errorf("rfc2545-condition-flip forked ipv4 replay-routes status=%s", status)
	}
	if v4Page.Family != rfc2545FlipV4Family {
		return fmt.Errorf("rfc2545-condition-flip forked ipv4 replay-routes family=%q, want %q", v4Page.Family, rfc2545FlipV4Family)
	}
	if len(v4Page.Routes) != 1 {
		return fmt.Errorf("rfc2545-condition-flip forked ipv4 replay-routes count=%d, want 1", len(v4Page.Routes))
	}
	if !strings.EqualFold(v4Page.Routes[0].NLRIHex, rfc2545FlipControlV4Hex) {
		return fmt.Errorf("rfc2545-condition-flip forked ipv4 replay-routes nlri=%q, want %q", v4Page.Routes[0].NLRIHex, rfc2545FlipControlV4Hex)
	}
	if v4Page.Routes[0].MsgID == 0 {
		return errors.New("rfc2545-condition-flip forked ipv4 replay-routes lost nonzero original receive msg-id")
	}
	netnsSay("FORKED-STORE-VERIFIED: nonzero msg-id, absent aggregate watermark, family-scoped tuple replay")
	return nil
}

func rfc2545FlipWaitForkedStoreCleared(ctx context.Context, plugin *sdk.Plugin) error {
	var lastErr error
	ok := Poll(ctx, 100, clampedPeerPoll, func() bool {
		var page ribevents.ReplayPage
		status, err := Dispatch(ctx, plugin, rfc2545FlipReplayCmd(rfc2545FlipV6Family), &page)
		if err != nil {
			lastErr = err
			return false
		}
		if status != statusDone {
			lastErr = fmt.Errorf("replay-routes status=%s", status)
			return false
		}
		if len(page.Routes) != 1 {
			lastErr = fmt.Errorf("replay-routes count=%d, want 1 post-withdrawal control", len(page.Routes))
			return false
		}
		if !strings.EqualFold(page.Routes[0].NLRIHex, rfc2545FlipControlV6Hex) {
			lastErr = fmt.Errorf("replay-routes nlri=%q, want %q", page.Routes[0].NLRIHex, rfc2545FlipControlV6Hex)
			return false
		}
		if page.Routes[0].MsgID == 0 {
			lastErr = errors.New("post-withdrawal control missing nonzero receive msg-id")
			return false
		}
		lastErr = nil
		return true
	})
	if !ok {
		return fmt.Errorf("rfc2545-condition-flip forked store did not clear withdrawn route: %w", lastErr)
	}
	return nil
}
