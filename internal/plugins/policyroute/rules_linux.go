// Design: docs/architecture/policyroute/policy-routing.md -- netlink route and ip rule management

package policyroute

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"reflect"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

type linuxRuleManager struct {
	handle *netlink.Handle
}

func newRuleManager() (*linuxRuleManager, error) {
	h, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("policyroute: netlink handle: %w", err)
	}
	return &linuxRuleManager{handle: h}, nil
}

func (rm *linuxRuleManager) close() {
	if rm.handle != nil {
		rm.handle.Close()
	}
}

func encodeIPRule(r ipRuleSpec) (*netlink.Rule, error) {
	rule, err := r.markRule().Rule()
	if err != nil {
		return nil, err
	}
	if r.IsV6 {
		rule.Family = unix.AF_INET6
	}
	return rule, nil
}

// applyIPRules installs the fwmark rules for each required address family. The
// base encoding, and why it starts from netlink.NewRule(), lives in
// internal/core/iprule (Mark.Rule).
func (rm *linuxRuleManager) applyIPRules(rules []ipRuleSpec) error {
	for _, r := range rules {
		rule, err := encodeIPRule(r)
		if err != nil {
			return fmt.Errorf("ip rule add (mark 0x%x table %d): %w", r.Mark, r.Table, err)
		}
		if err := rm.handle.RuleAdd(rule); err != nil {
			return fmt.Errorf("ip rule add (mark 0x%x table %d): %w", r.Mark, r.Table, err)
		}
	}
	return nil
}

// removeIPRules deletes each rule and goes on after a failure. A rule the kernel does not
// hold is no failure.
func (rm *linuxRuleManager) removeIPRules(rules []ipRuleSpec) error {
	var failed []error
	for _, r := range rules {
		rule, err := encodeIPRule(r)
		if err == nil {
			err = rm.handle.RuleDel(rule)
		}
		if err == nil {
			continue
		}
		if errors.Is(err, unix.ENOENT) {
			continue
		}
		failed = append(failed, fmt.Errorf("ip rule del (mark 0x%x table %d): %w", r.Mark, r.Table, err))
	}
	return errors.Join(failed...)
}

// applyAutoRoutes makes each next hop the default route of its auto table. The answer is
// errNextHopUnreachable when the kernel has no connected route to the next hop, or the
// interface of that route is down. A route with a member names it, so no other interface
// can supply the gateway, and it is unreachable while the member is not in an instance.
// Each route MUST carry a next hop.
func (rm *linuxRuleManager) applyAutoRoutes(routes []autoRouteSpec) error {
	for _, r := range routes {
		gw := r.NextHop.As4()
		route := &netlink.Route{
			Gw:       gw[:],
			Table:    int(r.Table),
			Protocol: rtproto.PolicyRoute,
		}
		unreachable := []error{unix.ENETUNREACH, unix.EHOSTUNREACH, unix.ENETDOWN}
		if r.Member != "" {
			index, _, err := rm.memberLink(r.Member)
			if err != nil {
				return fmt.Errorf("route replace (table %d via %s dev %s): %w", r.Table, r.NextHop, r.Member, err)
			}
			route.LinkIndex = index
			// The answer for a gateway that no address of the named interface reaches.
			unreachable = append(unreachable, unix.EINVAL)
		}
		if err := rm.handle.RouteReplace(route); err != nil {
			err = fmt.Errorf("route replace (table %d via %s): %w", r.Table, r.NextHop, err)
			for _, answer := range unreachable {
				if errors.Is(err, answer) {
					return fmt.Errorf("%w: %w", errNextHopUnreachable, err)
				}
			}
			return err
		}
	}
	return nil
}

// memberLink answers the kernel index of a member of a network instance and whether it is
// administratively up. member is its configured name. The error is errNextHopUnreachable
// when it has no device or the kernel does not have it in an instance yet.
func (rm *linuxRuleManager) memberLink(member string) (int, bool, error) {
	device, err := iface.ResolveDevice(member)
	if err != nil {
		return 0, false, fmt.Errorf("%w: %w", errNextHopUnreachable, err)
	}
	inside, err := vrfnet.InstanceLinks()
	if err != nil {
		return 0, false, err
	}
	links, err := nldump.Complete(rm.handle.LinkList)
	if err != nil {
		return 0, false, fmt.Errorf("list the interfaces: %w", err)
	}
	for _, link := range links {
		attributes := link.Attrs()
		if attributes.Name != device {
			continue
		}
		if _, isMember := inside[attributes.Index]; isMember {
			return attributes.Index, attributes.Flags&net.FlagUp != 0, nil
		}
	}
	return 0, false, fmt.Errorf("%w: interface %s is not in its network instance", errNextHopUnreachable, member)
}

// removeAutoRoutes deletes the default route policy routing put in each table, and goes on
// after a failure. A route the kernel does not hold is no failure. A route with no next
// hop matches whatever next hop the table's route has.
func (rm *linuxRuleManager) removeAutoRoutes(routes []autoRouteSpec) error {
	var failed []error
	for _, r := range routes {
		route := &netlink.Route{
			Dst:      &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
			Table:    int(r.Table),
			Protocol: rtproto.PolicyRoute,
		}
		if r.NextHop.IsValid() {
			gw := r.NextHop.As4()
			route.Gw = gw[:]
		}
		err := rm.handle.RouteDel(route)
		if err == nil {
			continue
		}
		if errors.Is(err, unix.ESRCH) {
			continue
		}
		if errors.Is(err, unix.ENOENT) {
			continue
		}
		failed = append(failed, fmt.Errorf("route del (table %d): %w", r.Table, err))
	}
	return errors.Join(failed...)
}

// held answers what policy routing has in the kernel, whoever installed it: this process,
// or an earlier one that crashed or stopped under `flush-on-shutdown false`. An install
// moves from that and not from a record, so it also finds what the kernel did not let go
// before. The used numbers count every rule and route in the ranges, whatever program
// wrote it.
func (rm *linuxRuleManager) held() (*translationResult, usedNumbers, error) {
	used := usedNumbers{marks: make(map[uint32]bool), tables: make(map[uint32]bool)}
	rules, err := nldump.Complete(func() ([]netlink.Rule, error) { return rm.handle.RuleList(netlink.FAMILY_ALL) })
	if err != nil {
		return nil, usedNumbers{}, fmt.Errorf("list the ip rules of policy routing: %w", err)
	}
	found := &translationResult{}
	for i := range rules {
		if rules[i].Mark >= fwmarkBase && rules[i].Mark <= fwmarkMax {
			used.marks[rules[i].Mark] = true
		}
		if rules[i].Table > 0 && iprule.PolicyRouteAutoTables.Contains(uint32(rules[i].Table)) {
			used.tables[uint32(rules[i].Table)] = true
		}
		if spec, ours := policyIPRule(&rules[i]); ours {
			found.IPRules = append(found.IPRules, spec)
		}
	}
	members, err := instanceLinkNames()
	if err != nil {
		return nil, usedNumbers{}, err
	}
	for _, family := range []uint8{unix.AF_INET, unix.AF_INET6} {
		routes, err := nldump.Complete(func() ([]autoTableRoute, error) { return dumpAutoTables(family) })
		if err != nil {
			return nil, usedNumbers{}, fmt.Errorf("list the next-hop routes of policy routing: %w", err)
		}
		for _, route := range routes {
			used.tables[route.Table] = true
			if route.ours {
				route.Member = members[route.link]
				found.AutoRoutes = append(found.AutoRoutes, route.autoRouteSpec)
			}
		}
	}
	return found, used, nil
}

// instanceLinkNames answers the device name of each link of a network instance, by its
// index. It lists no link on a router with no instance.
func instanceLinkNames() (map[int]string, error) {
	inside, err := vrfnet.InstanceLinks()
	if err != nil {
		return nil, err
	}
	if len(inside) == 0 {
		return nil, nil //nolint:nilnil // no network instances means empty link map
	}
	links, err := nldump.Complete(netlink.LinkList)
	if err != nil {
		return nil, fmt.Errorf("list the interfaces: %w", err)
	}
	names := make(map[int]string, len(inside))
	for _, link := range links {
		if _, isMember := inside[link.Attrs().Index]; isMember {
			names[link.Attrs().Index] = link.Attrs().Name
		}
	}
	return names, nil
}

// autoTableRoute is a route in one of the auto tables. ours says that it is a default
// route with the protocol number of policy routing, and link is the index of its interface.
type autoTableRoute struct {
	autoRouteSpec
	ours bool
	link int
}

// dumpAutoTables answers every route of one family in the auto tables. It reads the
// messages itself, because the list function of the netlink library decodes each route of
// each table before it filters, and a router can hold a million of them.
func dumpAutoTables(family uint8) ([]autoTableRoute, error) {
	request := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
	header := nl.NewRtMsg()
	header.Family = family
	header.Table = unix.RT_TABLE_UNSPEC
	header.Protocol = unix.RTPROT_UNSPEC
	header.Type = unix.RTN_UNSPEC
	request.AddData(header)

	var routes []autoTableRoute
	var broken error
	err := request.ExecuteIter(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE, func(message []byte) bool {
		if len(message) < unix.SizeofRtMsg {
			broken = fmt.Errorf("route message of %d bytes is shorter than its header", len(message))
			return false
		}
		header := nl.DeserializeRtMsg(message)
		// The kernel gives this number to each table above 255, and the real one follows
		// in an attribute.
		if header.Table != unix.RT_TABLE_COMPAT {
			return true
		}
		// A cached copy of a route, made for one destination.
		if header.Flags&unix.RTM_F_CLONED != 0 {
			return true
		}
		attributes, err := nl.ParseRouteAttr(message[unix.SizeofRtMsg:])
		if err != nil {
			broken = fmt.Errorf("route attributes: %w", err)
			return false
		}
		var route autoTableRoute
		for i := range attributes {
			value := attributes[i].Value
			switch attributes[i].Attr.Type {
			case unix.RTA_TABLE:
				if len(value) >= 4 {
					route.Table = nl.NativeEndian().Uint32(value)
				}
			case unix.RTA_GATEWAY:
				if gateway, ok := netip.AddrFromSlice(value); ok {
					route.NextHop = gateway
				}
			case unix.RTA_OIF:
				if len(value) >= 4 {
					route.link = int(nl.NativeEndian().Uint32(value))
				}
			}
		}
		if !iprule.PolicyRouteAutoTables.Contains(route.Table) {
			return true
		}
		route.ours = family == unix.AF_INET && header.Dst_len == 0 && header.Protocol == rtproto.PolicyRoute
		routes = append(routes, route)
		return true
	})
	if err != nil {
		return nil, err
	}
	return routes, broken
}

// addressesUp answers the IPv4 addresses of member while it is administratively up and in
// its instance, and with no member those of every such interface of the default instance.
// An interface that is down keeps its addresses, and the kernel reaches nothing over it.
func (rm *linuxRuleManager) addressesUp(member string) (map[netip.Addr]bool, error) {
	up := make(map[int]bool)
	if member != "" {
		index, isUp, err := rm.memberLink(member)
		if errors.Is(err, errNextHopUnreachable) {
			return nil, nil //nolint:nilnil // unreachable member has no up addresses
		}
		if err != nil {
			return nil, err
		}
		up[index] = isUp
	} else {
		links, err := nldump.Complete(rm.handle.LinkList)
		if err != nil {
			return nil, fmt.Errorf("list the interfaces: %w", err)
		}
		inside, err := vrfnet.InstanceLinks()
		if err != nil {
			return nil, err
		}
		for _, link := range links {
			_, isMember := inside[link.Attrs().Index]
			up[link.Attrs().Index] = !isMember && link.Attrs().Flags&net.FlagUp != 0
		}
	}
	addresses, err := nldump.Complete(func() ([]netlink.Addr, error) { return rm.handle.AddrList(nil, netlink.FAMILY_V4) })
	if err != nil {
		return nil, fmt.Errorf("list the interface addresses: %w", err)
	}
	held := make(map[netip.Addr]bool, len(addresses))
	for i := range addresses {
		if !up[addresses[i].LinkIndex] {
			continue
		}
		if address, ok := netip.AddrFromSlice(addresses[i].IP.To4()); ok {
			held[address] = true
		}
	}
	return held, nil
}

// policyIPRule answers the spec a kernel rule was installed from, and false for
// a rule policy routing did not install. Ours is exactly what encodeIPRule
// builds for a mark in the range reserved for policy routing: a rule with any
// other selector is somebody else's, whatever its mark.
func policyIPRule(rule *netlink.Rule) (ipRuleSpec, bool) {
	if rule.Mark < fwmarkBase {
		return ipRuleSpec{}, false
	}
	if rule.Mark > fwmarkMax {
		return ipRuleSpec{}, false
	}
	if rule.Mask == nil {
		return ipRuleSpec{}, false
	}
	if rule.Table <= 0 {
		return ipRuleSpec{}, false
	}
	spec := ipRuleSpec{
		Priority: rule.Priority,
		Mark:     rule.Mark,
		Mask:     *rule.Mask,
		Table:    uint32(rule.Table),
		IsV6:     rule.Family == unix.AF_INET6,
	}
	built, err := encodeIPRule(spec)
	// refuse-by-default: guards held -- a rule this build cannot encode is not one it installed
	if err != nil {
		return ipRuleSpec{}, false
	}
	return spec, reflect.DeepEqual(rule, built)
}
