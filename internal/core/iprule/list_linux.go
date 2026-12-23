// Design: docs/architecture/policyroute/policy-routing.md -- the l3mdev and local rules
// Related: instance_linux.go -- the l3mdev rule this listing sees
// Related: iprule_linux.go -- the encoders of the other rules

package iprule

import (
	"encoding/binary"
	"fmt"
	"net"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/nldump"
)

// Installed is a rule the kernel holds. netlink.RuleList drops the l3mdev
// attribute, so an l3mdev rule it lists reads as a rule with no table; List keeps
// it. Type holds the action of the rule (unix.FR_ACT_TO_TBL and the others), which
// netlink.RuleList drops too. Unread says that the rule has an attribute this listing
// does not know, so it can match less than the other fields say.
type Installed struct {
	netlink.Rule
	L3mdev bool
	Unread bool
}

// List answers every rule of one family, unix.AF_INET or unix.AF_INET6, in the
// kernel's order. It asks in the network namespace of the calling thread.
func List(family int) ([]Installed, error) {
	if _, err := ruleFamily(family); err != nil {
		return nil, err
	}
	rules, err := nldump.Complete(func() ([]Installed, error) { return dumpRules(family) })
	if err != nil {
		return nil, fmt.Errorf("ip rule list: %w", err)
	}
	return rules, nil
}

func dumpRules(family int) ([]Installed, error) {
	request := nl.NewNetlinkRequest(unix.RTM_GETRULE, unix.NLM_F_DUMP)
	request.AddData(nl.NewIfInfomsg(family))
	messages, err := request.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWRULE)
	if err != nil {
		return nil, err
	}
	rules := make([]Installed, 0, len(messages))
	for _, message := range messages {
		rule, err := decodeRule(message)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// decodeRule reads one RTM_NEWRULE payload: the rule header, which has the layout of
// a route header with the action in the place of the type, and then the attributes.
// An attribute that is not known here is left out and sets Unread, because a rule that
// uses a newer selector then reads as one that matches more than it does.
func decodeRule(message []byte) (Installed, error) {
	if len(message) < unix.SizeofRtMsg {
		return Installed{}, fmt.Errorf("rule message of %d bytes is shorter than its header", len(message))
	}
	header := nl.DeserializeRtMsg(message)
	attributes, err := nl.ParseRouteAttr(message[unix.SizeofRtMsg:])
	if err != nil {
		return Installed{}, fmt.Errorf("rule attributes: %w", err)
	}
	rule := Installed{Rule: *netlink.NewRule()}
	rule.Priority = LocalPriority // The kernel leaves the attribute out for priority 0.
	rule.Family = int(header.Family)
	rule.Tos = uint(header.Tos)
	rule.Type = header.Type
	rule.Invert = header.Flags&netlink.FibRuleInvert != 0
	for i := range attributes {
		kind, value := attributes[i].Attr.Type, attributes[i].Value
		if len(value) < ruleAttributeWidth(kind) {
			return Installed{}, fmt.Errorf("rule attribute %d of %d bytes is too short", kind, len(value))
		}
		rule.setAttribute(header, kind, value)
	}
	return rule, nil
}

// ruleAttributeWidth answers the least number of bytes setAttribute reads of an
// attribute.
func ruleAttributeWidth(kind uint16) int {
	switch kind {
	case nl.FRA_L3MDEV, nl.FRA_PROTOCOL, nl.FRA_IP_PROTO:
		return 1
	case nl.FRA_TABLE, nl.FRA_FWMARK, nl.FRA_FWMASK, nl.FRA_SUPPRESS_PREFIXLEN, nl.FRA_SUPPRESS_IFGROUP,
		nl.FRA_FLOW, nl.FRA_GOTO, nl.FRA_PRIORITY, nl.FRA_SPORT_RANGE, nl.FRA_DPORT_RANGE:
		return 4
	case nl.FRA_TUN_ID, nl.FRA_UID_RANGE:
		return 8
	default:
		return 0
	}
}

func (r *Installed) setAttribute(header *nl.RtMsg, kind uint16, value []byte) {
	native := nl.NativeEndian()
	switch kind {
	case nl.FRA_L3MDEV:
		r.L3mdev = value[0] != 0
	case nl.FRA_PROTOCOL:
		r.Protocol = value[0]
	case nl.FRA_IP_PROTO:
		r.IPProto = int(value[0])
	case nl.FRA_IIFNAME:
		r.IifName = unix.ByteSliceToString(value)
	case nl.FRA_OIFNAME:
		r.OifName = unix.ByteSliceToString(value)
	case nl.FRA_SRC:
		r.Src = &net.IPNet{IP: value, Mask: net.CIDRMask(int(header.Src_len), 8*len(value))}
	case nl.FRA_DST:
		r.Dst = &net.IPNet{IP: value, Mask: net.CIDRMask(int(header.Dst_len), 8*len(value))}
	case nl.FRA_TABLE:
		r.Table = int(native.Uint32(value))
	case nl.FRA_PRIORITY:
		r.Priority = int(native.Uint32(value))
	case nl.FRA_FWMARK:
		r.Mark = native.Uint32(value)
	case nl.FRA_FWMASK:
		mask := native.Uint32(value)
		r.Mask = &mask
	case nl.FRA_FLOW:
		r.Flow = int(native.Uint32(value))
	case nl.FRA_GOTO:
		r.Goto = int(native.Uint32(value))
	case nl.FRA_SUPPRESS_PREFIXLEN:
		r.SuppressPrefixlen = suppressValue(native.Uint32(value))
	case nl.FRA_SUPPRESS_IFGROUP:
		r.SuppressIfgroup = suppressValue(native.Uint32(value))
	case nl.FRA_TUN_ID:
		r.TunID = uint(binary.BigEndian.Uint64(value))
	case nl.FRA_SPORT_RANGE:
		r.Sport = netlink.NewRulePortRange(native.Uint16(value), native.Uint16(value[2:]))
	case nl.FRA_DPORT_RANGE:
		r.Dport = netlink.NewRulePortRange(native.Uint16(value), native.Uint16(value[2:]))
	case nl.FRA_UID_RANGE:
		r.UIDRange = netlink.NewRuleUIDRange(native.Uint32(value), native.Uint32(value[4:]))
	case nl.FRA_PAD:
		// It only aligns the attribute after it.
	default:
		r.Unread = true
	}
}

// suppressValue keeps the -1 with which netlink.Rule says that a suppress selector
// is unset. The kernel sends the same as all ones.
func suppressValue(value uint32) int {
	if value == ^uint32(0) {
		return -1
	}
	return int(value)
}
