// Design: docs/architecture/policyroute/policy-routing.md -- the l3mdev and local rules
// Related: iprule.go -- L3mdev and Local
// Related: iprule_linux.go -- newRule and the other rules
// Related: list_linux.go -- the listing that sees the l3mdev attribute
// Related: command_linux.go -- the command that deletes a rule which stands in the way

package iprule

import (
	"errors"
	"fmt"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// ruleFamily refuses a family that has no unicast routing rules, and answers the
// width the rule header carries.
func ruleFamily(family int) (uint8, error) {
	switch family {
	case unix.AF_INET:
		return unix.AF_INET, nil
	case unix.AF_INET6:
		return unix.AF_INET6, nil
	default:
		return 0, fmt.Errorf("ip rule: unsupported address family %d", family)
	}
}

// request encodes the rule for one rtnetlink command. netlink.Rule has no field for
// the l3mdev attribute, so the message is built here. The rule names no table: the
// kernel refuses one beside the attribute.
func (r L3mdev) request(command, flags int) (*nl.NetlinkRequest, error) {
	family, err := ruleFamily(r.Family)
	if err != nil {
		return nil, err
	}
	request := nl.NewNetlinkRequest(command, flags|unix.NLM_F_ACK)
	request.AddData(&nl.RtMsg{RtMsg: unix.RtMsg{Family: family, Type: unix.FR_ACT_TO_TBL}})
	request.AddData(nl.NewRtAttr(nl.FRA_PRIORITY, nl.Uint32Attr(L3mdevPriority)))
	request.AddData(nl.NewRtAttr(nl.FRA_L3MDEV, nl.Uint8Attr(1)))
	// The protocol of the kernel's own rule. The kernel compares it when it looks for a
	// duplicate, so an add with any other value would put a second rule beside its own. A
	// delete that names it leaves a rule that another program added.
	request.AddData(nl.NewRtAttr(nl.FRA_PROTOCOL, nl.Uint8Attr(unix.RTPROT_KERNEL)))
	return request, nil
}

// Add installs the l3mdev rule. The rule the kernel adds itself is this one, so when
// it is there Add answers nil. A rule that somebody added with another protocol is
// no duplicate to the kernel: a caller that wants one rule reads List first.
func (r L3mdev) Add() error {
	request, err := r.request(unix.RTM_NEWRULE, unix.NLM_F_CREATE|unix.NLM_F_EXCL)
	if err != nil {
		return err
	}
	if _, err := request.Execute(unix.NETLINK_ROUTE, 0); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("ip rule add l3mdev priority %d: %w", L3mdevPriority, err)
	}
	return nil
}

// DeleteFits reports whether the request of Delete fits installed, as Local.DeleteFits
// does.
func (r L3mdev) DeleteFits(installed *Installed) bool {
	if !installed.L3mdev {
		return false
	}
	return installed.fitsDelete(r.Family, L3mdevPriority, unix.RTPROT_KERNEL)
}

// Delete removes one l3mdev rule at L3mdevPriority that has the protocol of the kernel:
// the one the kernel added for an instance, or the one Add put back. A rule the kernel
// does not hold answers nil. The caller MUST check the list as for Local.Delete.
func (r L3mdev) Delete() error {
	request, err := r.request(unix.RTM_DELRULE, 0)
	if err != nil {
		return err
	}
	if _, err := request.Execute(unix.NETLINK_ROUTE, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("ip rule del l3mdev priority %d: %w", L3mdevPriority, err)
	}
	return nil
}

// Is reports whether installed is this rule: at the same priority, for every packet. The
// protocol is not compared, because the rule does the same whoever added it.
func (r L3mdev) Is(installed *Installed) bool {
	if !installed.L3mdev {
		return false
	}
	return installed.isBare(r.Family, L3mdevPriority, netlink.NewRule().Table)
}

// Is reports whether installed is this rule: at the same priority, for every packet and
// to the local table. The protocol is not compared, because the rule does the same
// whoever added it.
func (r Local) Is(installed *Installed) bool {
	if installed.L3mdev {
		return false
	}
	return installed.isBare(r.Family, r.Priority(), unix.RT_TABLE_LOCAL)
}

// isBare reports whether the rule selects every packet of the family for that table. A
// rule with an attribute the listing does not know is none: it can be a selector.
func (r *Installed) isBare(family, priority, table int) bool {
	if r.Unread {
		return false
	}
	bare := *netlink.NewRule()
	bare.Family = family
	bare.Priority = priority
	bare.Table = table
	bare.Type = unix.FR_ACT_TO_TBL
	bare.Protocol = r.Protocol
	return r.Rule == bare
}

// fitsDelete reports whether a delete of the bare rule of this family, priority and
// protocol fits the rule, as the kernel compares them (rule_find in net/core/fib_rules.c,
// read in v6.12). It skips each field the request leaves out, and RTPROT_UNSPEC is no
// protocol. The caller has compared the table, or the l3mdev attribute.
func (r *Installed) fitsDelete(family, priority int, protocol uint8) bool {
	if r.Family != family {
		return false
	}
	if r.Priority != priority {
		return false
	}
	if r.Type != unix.FR_ACT_TO_TBL {
		return false
	}
	if protocol == unix.RTPROT_UNSPEC {
		return true
	}
	return r.Protocol == protocol
}

// Rule encodes the rule of the local table. At LocalPriority it carries the protocol
// of the kernel's own rule, so it is that rule to every reader. At the other place
// it carries the protocol of the interface component, which moves it.
func (r Local) Rule() (*netlink.Rule, error) {
	if _, err := ruleFamily(r.Family); err != nil {
		return nil, err
	}
	rule, err := newRule(r.Priority(), unix.RT_TABLE_LOCAL, r.Family)
	if err != nil {
		return nil, err
	}
	rule.Type = unix.FR_ACT_TO_TBL
	rule.Protocol = unix.RTPROT_KERNEL
	if r.WithInstance {
		rule.Protocol = uint8(rtproto.Iface)
	}
	return rule, nil
}

// Add installs the rule. A rule the kernel already holds answers nil.
func (r Local) Add() error {
	rule, err := r.Rule()
	if err != nil {
		return err
	}
	if err := netlink.RuleAdd(rule); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("ip rule add lookup local priority %d: %w", r.Priority(), err)
	}
	return nil
}

// deleteProtocol answers the protocol a delete names. At LocalPriority it names none, so
// the kernel compares none: a local rule there comes before the l3mdev rule, whoever added
// it. At the other place it names Ze's, because a rule another program put there stays.
func (r Local) deleteProtocol() uint8 {
	if r.WithInstance {
		return uint8(rtproto.Iface)
	}
	return unix.RTPROT_UNSPEC
}

// DeleteFits reports whether the request of Delete fits installed. The kernel removes the
// first rule that fits, and one with a selector fits too, because a delete says what a
// rule has and never what it lacks.
func (r Local) DeleteFits(installed *Installed) bool {
	if installed.Table != unix.RT_TABLE_LOCAL {
		return false
	}
	return installed.fitsDelete(r.Family, r.Priority(), r.deleteProtocol())
}

// Delete removes one rule of the local table at that priority: whoever added it at
// LocalPriority, and only one with the protocol of Ze at the other place. A rule the
// kernel does not hold answers nil.
//
// The caller MUST have the rule in its other place first: without one, no packet reaches
// the router's own addresses. It MUST also know from List that the first rule for which
// DeleteFits is true is one for which Is is true.
func (r Local) Delete() error {
	rule, err := r.Rule()
	if err != nil {
		return err
	}
	rule.Protocol = r.deleteProtocol()
	if err := netlink.RuleDel(rule); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("ip rule del lookup local priority %d: %w", r.Priority(), err)
	}
	return nil
}
