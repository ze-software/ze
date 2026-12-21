//go:build linux

// Design: docs/architecture/iface/management.md -- shared pure-netlink helpers for bond functional fixtures
// Related: register_iface_bond_linux.go -- fixture name registrations
// Related: iface_bond_fixture_linux.go -- LACP apply, MTU/MAC, min-links, member move, and reload drivers
// Related: iface_bond_dhcp_linux.go -- composition driver with in-process DHCPv4 responder

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// bondPollDelay is the polling cadence shared by all bond fixture waits.
	bondPollDelay = 100 * time.Millisecond

	// Daemon reload outcome phrases (cmd/ze/hub/main_reload.go).
	bondReloadAcceptedLine = "sighup reload complete"
	bondReloadRefusedLine  = "reload error:"

	// Linux UAPI attribute absent from vendored github.com/vishvananda/netlink/nl.
	bondIFLAADLACPActive = 29

	// IEEE 802.1AX LACP port state bitmask flags.
	bondLACPStateCollecting   uint16 = 1 << 4
	bondLACPStateDistributing uint16 = 1 << 5

	// lacpTokenCollecting and lacpTokenDistributing match formatLACPPortState.
	lacpTokenCollecting   = "collecting"
	lacpTokenDistributing = "distributing"

	bondLinkType = "bond"
)

// bondPeerNS holds an anonymous peer network namespace and its netlink handle.
// Callers MUST call Close when done so both handles release cleanly.
type bondPeerNS struct {
	ns     netns.NsHandle
	handle *netlink.Handle
}

// newBondPeerNS creates an isolated anonymous network namespace without
// changing the calling goroutine's namespace. The temporary OS-thread switch
// is restored before returning; if restoring fails, the thread stays locked so
// Go discards it rather than scheduling other goroutines into the peer netns.
func newBondPeerNS() (*bondPeerNS, error) {
	runtime.LockOSThread()
	origNS, err := netns.Get()
	if err != nil {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("get current netns: %w", err)
	}
	ns, err := netns.New()
	if err != nil {
		_ = origNS.Close()
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("create peer netns: %w", err)
	}
	if setErr := netns.Set(origNS); setErr != nil {
		_ = origNS.Close()
		_ = ns.Close()
		return nil, fmt.Errorf("restore original netns: %w", setErr)
	}
	_ = origNS.Close()
	runtime.UnlockOSThread()

	handle, err := netlink.NewHandleAt(ns, unix.NETLINK_ROUTE)
	if err != nil {
		_ = ns.Close()
		return nil, fmt.Errorf("open peer netlink handle: %w", err)
	}
	return &bondPeerNS{ns: ns, handle: handle}, nil
}

// Close releases the netlink handle and anonymous namespace handle.
// Close MUST be called once the caller finishes using the peer namespace.
func (p *bondPeerNS) Close() {
	if p == nil {
		return
	}
	if p.handle != nil {
		p.handle.Close()
	}
	if p.ns.IsOpen() {
		_ = p.ns.Close()
	}
}

func mustParseBondMAC(s string) net.HardwareAddr {
	mac, err := net.ParseMAC(s)
	if err != nil {
		panic("BUG: fixture: invalid bond MAC literal " + s + ": " + err.Error())
	}
	return mac
}

// addBondVethPair creates local<->peer in the current namespace, optionally
// assigning localMAC to local and moving peer into peerNS. Both ends stay
// accessible by name in their respective namespaces and are brought up only
// when requested.
func addBondVethPair(local, peer string, localMAC net.HardwareAddr, peerNS *bondPeerNS, bringUpPeer bool) error {
	veth := &netlink.Veth{
		Name:         local,
		PeerName:     peer,
		HardwareAddr: localMAC,
	}
	if err := netlink.LinkAdd(veth); err != nil {
		return fmt.Errorf("add veth %s<->%s: %w", local, peer, err)
	}
	if peerNS == nil {
		if bringUpPeer {
			return setBondLinkUp(peer)
		}
		return nil
	}
	peerLink, err := netlink.LinkByName(peer)
	if err != nil {
		return fmt.Errorf("lookup peer end %s: %w", peer, err)
	}
	if err := netlink.LinkSetNsFd(peerLink, int(peerNS.ns)); err != nil {
		return fmt.Errorf("move %s to peer netns: %w", peer, err)
	}
	if bringUpPeer {
		return setPeerLinkUp(peerNS.handle, peer)
	}
	return nil
}

func setBondLinkUp(name string) error {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return fmt.Errorf("find %s: %w", name, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("bring %s up: %w", name, err)
	}
	return nil
}

func setPeerLinkUp(h *netlink.Handle, name string) error {
	link, err := h.LinkByName(name)
	if err != nil {
		return fmt.Errorf("find peer %s: %w", name, err)
	}
	if err := h.LinkSetUp(link); err != nil {
		return fmt.Errorf("bring peer %s up: %w", name, err)
	}
	return nil
}

func setPeerLinkDown(h *netlink.Handle, name string) error {
	link, err := h.LinkByName(name)
	if err != nil {
		return fmt.Errorf("find peer %s: %w", name, err)
	}
	if err := h.LinkSetDown(link); err != nil {
		return fmt.Errorf("bring peer %s down: %w", name, err)
	}
	return nil
}

func deleteBondLink(name string) error {
	link, err := netlink.LinkByName(name)
	if err != nil {
		if _, notFound := errors.AsType[netlink.LinkNotFoundError](err); notFound {
			return nil
		}
		return fmt.Errorf("find %s to delete: %w", name, err)
	}
	if err := netlink.LinkDel(link); err != nil {
		if _, notFound := errors.AsType[netlink.LinkNotFoundError](err); notFound {
			return nil
		}
		return fmt.Errorf("delete %s: %w", name, err)
	}
	return nil
}

func bondCleanupLinks(names ...string) {
	for _, name := range names {
		_ = deleteBondLink(name)
	}
}

func createPeerBond(h *netlink.Handle, name string, rate netlink.BondLacpRate, members ...string) error {
	bond := netlink.NewLinkBond(netlink.LinkAttrs{Name: name})
	bond.Mode = netlink.BOND_MODE_802_3AD
	bond.LacpRate = rate
	bond.Miimon = 100
	if err := h.LinkAdd(bond); err != nil {
		return fmt.Errorf("create peer bond %s: %w", name, err)
	}
	bondLink, err := h.LinkByName(name)
	if err != nil {
		return fmt.Errorf("lookup peer bond %s: %w", name, err)
	}
	for _, member := range members {
		if err := enslavePeerMember(h, bondLink, member); err != nil {
			return err
		}
	}
	if err := h.LinkSetUp(bondLink); err != nil {
		return fmt.Errorf("bring peer bond %s up: %w", name, err)
	}
	return nil
}

func enslavePeerMember(h *netlink.Handle, bondLink netlink.Link, member string) error {
	link, err := h.LinkByName(member)
	if err != nil {
		return fmt.Errorf("lookup peer member %s: %w", member, err)
	}
	if err := h.LinkSetDown(link); err != nil {
		return fmt.Errorf("set peer member %s down: %w", member, err)
	}
	if err := h.LinkSetMaster(link, bondLink); err != nil {
		return fmt.Errorf("enslave peer member %s: %w", member, err)
	}
	return nil
}

// bondLinkInfo holds decoded netlink.Bond metadata alongside raw rtnetlink
// attributes absent from vendored github.com/vishvananda/netlink.
type bondLinkInfo struct {
	bond          *netlink.Bond
	hasLACPActive bool
	lacpActive    uint8
}

func getLinkRawRTM(name string) ([]byte, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return nil, err
	}
	req := nl.NewNetlinkRequest(unix.RTM_GETLINK, 0)
	msg := nl.NewIfInfomsg(unix.AF_UNSPEC)
	msg.Index = int32(link.Attrs().Index) //nolint:gosec // kernel ifindex is a positive int32
	req.AddData(msg)
	msgs, err := req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWLINK)
	if err != nil {
		return nil, fmt.Errorf("RTM_GETLINK %s: %w", name, err)
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("RTM_GETLINK %s returned empty response", name)
	}
	headerLen := unix.SizeofIfInfomsg
	if len(msgs[0]) < headerLen {
		return nil, fmt.Errorf("RTM_GETLINK %s truncated message (%d bytes)", name, len(msgs[0]))
	}
	return msgs[0][headerLen:], nil
}

func readBondLinkInfo(name string) (bondLinkInfo, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return bondLinkInfo{}, err
	}
	bond, ok := link.(*netlink.Bond)
	if !ok {
		return bondLinkInfo{}, fmt.Errorf("%s is %T, want *netlink.Bond", name, link)
	}
	out := bondLinkInfo{bond: bond}
	raw, err := getLinkRawRTM(name)
	if err != nil {
		return out, err
	}
	data, ok := extractLinkInfoAttr(raw, nl.IFLA_INFO_KIND, bondLinkType, nl.IFLA_INFO_DATA)
	if !ok {
		return out, fmt.Errorf("RTM_GETLINK %s missing bond IFLA_INFO_DATA", name)
	}
	attrs, err := nl.ParseRouteAttr(data)
	if err != nil {
		return out, fmt.Errorf("parse IFLA_INFO_DATA on %s: %w", name, err)
	}
	for _, attr := range attrs {
		if attr.Attr.Type == bondIFLAADLACPActive && len(attr.Value) >= 1 {
			out.hasLACPActive = true
			out.lacpActive = attr.Value[0]
		}
	}
	return out, nil
}

func bondSlaveLACPStates(name string) (actor, partner uint16, ok bool, err error) {
	raw, err := getLinkRawRTM(name)
	if err != nil {
		return 0, 0, false, err
	}
	data, found := extractLinkInfoAttr(raw, nl.IFLA_INFO_SLAVE_KIND, bondLinkType, nl.IFLA_INFO_SLAVE_DATA)
	if !found {
		return 0, 0, false, nil
	}
	attrs, err := nl.ParseRouteAttr(data)
	if err != nil {
		return 0, 0, false, fmt.Errorf("parse IFLA_INFO_SLAVE_DATA on %s: %w", name, err)
	}
	native := nl.NativeEndian()
	hasActor := false
	hasPartner := false
	for _, attr := range attrs {
		switch attr.Attr.Type {
		case nl.IFLA_BOND_SLAVE_AD_ACTOR_OPER_PORT_STATE:
			if len(attr.Value) >= 1 {
				actor = uint16(attr.Value[0])
				hasActor = true
			}
		case nl.IFLA_BOND_SLAVE_AD_PARTNER_OPER_PORT_STATE:
			if len(attr.Value) >= 2 {
				partner = native.Uint16(attr.Value[:2])
				hasPartner = true
			}
		}
	}
	return actor, partner, hasActor && hasPartner, nil
}

func extractLinkInfoAttr(raw []byte, kindAttr uint16, wantKind string, payloadAttr uint16) ([]byte, bool) {
	top, err := nl.ParseRouteAttr(raw)
	if err != nil {
		return nil, false
	}
	for _, attr := range top {
		if attr.Attr.Type != unix.IFLA_LINKINFO {
			continue
		}
		entries, err := nl.ParseRouteAttr(attr.Value)
		if err != nil {
			return nil, false
		}
		var kind string
		var payload []byte
		for _, entry := range entries {
			if entry.Attr.Type == kindAttr {
				kind = strings.TrimSuffix(string(entry.Value), "\x00")
			}
			if entry.Attr.Type == payloadAttr {
				payload = entry.Value
			}
		}
		if kind == wantKind && payload != nil {
			return payload, true
		}
	}
	return nil, false
}

func lacpStateIsCD(state uint16) bool {
	want := bondLACPStateCollecting | bondLACPStateDistributing
	return state&want == want
}

func lacpStateStringHas(state, token string) bool {
	if state == "" {
		return false
	}
	return slices.Contains(strings.Split(state, ","), token)
}

func linkHasCarrier(name string) (bool, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return false, err
	}
	return link.Attrs().RawFlags&unix.IFF_LOWER_UP != 0, nil
}

func linkMasterName(name string) (string, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return "", err
	}
	masterIdx := link.Attrs().MasterIndex
	if masterIdx == 0 {
		return "", nil
	}
	master, err := netlink.LinkByIndex(masterIdx)
	if err != nil {
		return "", fmt.Errorf("lookup master index %d of %s: %w", masterIdx, name, err)
	}
	return master.Attrs().Name, nil
}

func waitBondMembersCD(ctx context.Context, bondName string, members []string, attempts int) error {
	lastDetail := ""
	ok := Poll(ctx, attempts, bondPollDelay, func() bool {
		for _, member := range members {
			actor, partner, found, err := bondSlaveLACPStates(member)
			if err != nil {
				lastDetail = member + ": " + err.Error()
				return false
			}
			if !found {
				lastDetail = member + ": missing LACP slave state"
				return false
			}
			if !lacpStateIsCD(actor) {
				var tb textbuf.Buffer
				lastDetail = tb.Str(member).Str(": actor=0x").Hex([]byte{byte(actor >> 8), byte(actor)}).Str(" partner=0x").Hex([]byte{byte(partner >> 8), byte(partner)}).String()
				return false
			}
			if !lacpStateIsCD(partner) {
				var tb textbuf.Buffer
				lastDetail = tb.Str(member).Str(": actor=0x").Hex([]byte{byte(actor >> 8), byte(actor)}).Str(" partner=0x").Hex([]byte{byte(partner >> 8), byte(partner)}).String()
				return false
			}
		}
		carrier, err := linkHasCarrier(bondName)
		if err != nil {
			lastDetail = bondName + ": " + err.Error()
			return false
		}
		if !carrier {
			lastDetail = bondName + ": carrier down"
			return false
		}
		return true
	})
	if !ok {
		return fmt.Errorf("%s never reached collecting+distributing with carrier up (last: %s)", bondName, lastDetail)
	}
	return nil
}

func waitBondMemberCDOnly(ctx context.Context, member string, attempts int) error {
	lastDetail := ""
	ok := Poll(ctx, attempts, bondPollDelay, func() bool {
		actor, partner, found, err := bondSlaveLACPStates(member)
		if err != nil {
			lastDetail = err.Error()
			return false
		}
		if !found {
			lastDetail = "missing LACP slave state"
			return false
		}
		if !lacpStateIsCD(actor) {
			var tb textbuf.Buffer
			lastDetail = tb.Str("actor=0x").Hex([]byte{byte(actor >> 8), byte(actor)}).Str(" partner=0x").Hex([]byte{byte(partner >> 8), byte(partner)}).String()
			return false
		}
		if !lacpStateIsCD(partner) {
			var tb textbuf.Buffer
			lastDetail = tb.Str("actor=0x").Hex([]byte{byte(actor >> 8), byte(actor)}).Str(" partner=0x").Hex([]byte{byte(partner >> 8), byte(partner)}).String()
			return false
		}
		return true
	})
	if !ok {
		return fmt.Errorf("member %s never reached collecting+distributing (last: %s)", member, lastDetail)
	}
	return nil
}

func linkIPv4CIDRs(name string) ([]string, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return nil, err
	}
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V4)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		out = append(out, addr.IPNet.String())
	}
	return out, nil
}

func linkHasIPv6LinkLocal(name string) (bool, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return false, err
	}
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V6)
	if err != nil {
		return false, err
	}
	for _, addr := range addrs {
		if addr.IP.IsLinkLocalUnicast() {
			return true, nil
		}
	}
	return false, nil
}

// bondDaemon bundles a fixture-owned ze process and its scratch directory.
// Callers MUST call stop to terminate ze and delete scratch files.
type bondDaemon struct {
	process    *fixtureProcess
	workDir    string
	configDir  string
	configPath string
	readyPath  string
}

func startBondDaemon(ctx context.Context, prefix, config string, attempts int) (*bondDaemon, error) {
	workDir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	configDir, err := os.MkdirTemp(workDir, prefix)
	if err != nil {
		return nil, err
	}
	configPath := filepath.Join(configDir, "bond.conf")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		_ = os.RemoveAll(configDir)
		return nil, err
	}
	readyPath := filepath.Join(configDir, fileDaemonReady)
	env := miscEnvironment(map[string]string{envConfigDir: configDir, envReadyFile: readyPath})
	proc, err := startFixtureProcess(ctx, env, "ze", actionStart, configPath)
	if err != nil {
		_ = os.RemoveAll(configDir)
		return nil, fmt.Errorf("start ze: %w", err)
	}
	d := &bondDaemon{
		process:    proc,
		workDir:    workDir,
		configDir:  configDir,
		configPath: configPath,
		readyPath:  readyPath,
	}
	if !waitForFile(ctx, readyPath, attempts, bondPollDelay) {
		out := proc.output.String()
		d.stop()
		return nil, fmt.Errorf("daemon wrote no ready file: %s", out)
	}
	return d, nil
}

// stop terminates ze cleanly and removes its temporary config directory.
func (d *bondDaemon) stop() {
	if d == nil {
		return
	}
	stopFixtureProcess(d.process, 5*time.Second)
	_ = os.RemoveAll(d.configDir)
}

// stopAfterShutdown waits up to grace for ze to exit cleanly (for example
// after an Observe plugin dispatches request quiesce and request shutdown)
// and falls back to stop if it has not exited in time.
func (d *bondDaemon) stopAfterShutdown(grace time.Duration) {
	if d == nil {
		return
	}
	if d.process != nil && d.process.command.Process != nil {
		timer := time.NewTimer(grace)
		select {
		case status := <-d.process.done:
			timer.Stop()
			_ = d.process.exit(status)
			_ = os.RemoveAll(d.configDir)
			return
		case <-timer.C:
		}
	}
	d.stop()
}

// reload writes config over the running daemon's file, sends SIGHUP, and waits
// until bondReloadAcceptedLine appears one more time than before the signal.
// Any new bondReloadRefusedLine fails immediately with daemon output.
func (d *bondDaemon) reload(ctx context.Context, config string, attempts int) error {
	beforeOK := strings.Count(d.process.output.String(), bondReloadAcceptedLine)
	beforeErr := strings.Count(d.process.output.String(), bondReloadRefusedLine)
	if err := os.WriteFile(d.configPath, []byte(config), 0o600); err != nil {
		return err
	}
	if err := syscall.Kill(d.process.command.Process.Pid, syscall.SIGHUP); err != nil {
		return fmt.Errorf("signal ze SIGHUP: %w", err)
	}
	refused := false
	ok := Poll(ctx, attempts, bondPollDelay, func() bool {
		out := d.process.output.String()
		if strings.Count(out, bondReloadRefusedLine) > beforeErr {
			refused = true
			return true
		}
		return strings.Count(out, bondReloadAcceptedLine) > beforeOK
	})
	if refused {
		return fmt.Errorf("reload was refused: %s", d.process.output.String())
	}
	if !ok {
		return fmt.Errorf("reload never printed %q: %s", bondReloadAcceptedLine, d.process.output.String())
	}
	return nil
}

func bondReport(line string) error {
	var tb textbuf.Buffer
	return tb.Str(line).Byte('\n').StdOut()
}
