// Design: docs/architecture/iface/management.md -- Raw rtnetlink bond attribute encoding and decoding
// Related: bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember
// Related: counter_linux.go -- consumes bondInfoFromAttrs and bondSlaveInfoFromAttrs

//go:build linux

package ifacenetlink

import (
	"net"
	"strings"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// linkTypeBond is the netlink link type string for bond interfaces.
const linkTypeBond = "bond"

// Linux UAPI attribute numbers from <linux/if_link.h> absent from vendored
// github.com/vishvananda/netlink/nl.
const (
	iflaBondADLACPActive        = 29 // u8: 0 = passive, 1 = active
	iflaBondSlavePrio           = 9  // s32
	iflaBondSlaveActorPortPrio  = 10 // u16
	iflaBondSlaveADChurnActor   = 11 // u8
	iflaBondSlaveADChurnPartner = 12 // u8
)

// IEEE 802.1AX LACP port state bitmask flags.
const (
	lacpStateActivity     = 1 << 0
	lacpStateTimeout      = 1 << 1
	lacpStateAggregation  = 1 << 2
	lacpStateSync         = 1 << 3
	lacpStateCollecting   = 1 << 4
	lacpStateDistributing = 1 << 5
	lacpStateDefaulted    = 1 << 6
	lacpStateExpired      = 1 << 7
)

// bondLinkAttrs holds bond IFLA_INFO_DATA decoded from raw RTM_NEWLINK attrs.
// Typed enum fields beside info allow equality checks without comparing
// formatted String() outputs.
type bondLinkAttrs struct {
	info               *iface.BondInfo
	mode               iface.BondMode
	hashPolicy         iface.BondHashPolicy
	lacpRate           iface.BondLACPRate
	lacpMode           iface.BondLACPMode
	lacpSelect         iface.BondLACPSelect
	primaryIndex       uint32
	primaryReselect    iface.BondPrimaryReselect
	failOverMac        iface.BondFailOverMac
	miimon             uint32
	upDelay            uint32
	downDelay          uint32
	hasMode            bool
	hasHashPolicy      bool
	hasMinLinks        bool
	hasLACPRate        bool
	hasLACPActive      bool
	hasSystemPriority  bool
	hasLACPSelect      bool
	hasPrimary         bool
	hasPrimaryReselect bool
	hasFailOverMac     bool
	hasMiimon          bool
	hasUpDelay         bool
	hasDownDelay       bool
}

// bondSlaveDecoded holds bond IFLA_INFO_SLAVE_DATA decoded from raw RTM_NEWLINK attrs.
// Extra kernel fields not exposed on iface.BondMemberInfo are retained for
// byte-level verification tests.
type bondSlaveDecoded struct {
	info              iface.BondMemberInfo
	queueID           uint16
	actorStateRaw     uint8
	partnerStateRaw   uint16
	prio              int32
	actorPortPrio     uint16
	churnActorState   uint8
	churnPartnerState uint8
	hasPrio           bool
	hasActorPortPrio  bool
	hasChurnActor     bool
	hasChurnPartner   bool
}

func bondModeToNetlink(mode iface.BondMode) (netlink.BondMode, bool) {
	switch mode {
	case iface.BondModeUnspecified:
		return -1, false
	case iface.BondModeBalanceRR:
		return netlink.BOND_MODE_BALANCE_RR, true
	case iface.BondModeActiveBackup:
		return netlink.BOND_MODE_ACTIVE_BACKUP, true
	case iface.BondModeBalanceXOR:
		return netlink.BOND_MODE_BALANCE_XOR, true
	case iface.BondModeBroadcast:
		return netlink.BOND_MODE_BROADCAST, true
	case iface.BondMode8023AD:
		return netlink.BOND_MODE_802_3AD, true
	default:
		panic("BUG: ifacenetlink: unknown iface.BondMode")
	}
}

func bondModeFromNetlink(mode netlink.BondMode) (iface.BondMode, string) {
	switch mode {
	case netlink.BOND_MODE_BALANCE_RR:
		return iface.BondModeBalanceRR, iface.BondModeBalanceRR.String()
	case netlink.BOND_MODE_ACTIVE_BACKUP:
		return iface.BondModeActiveBackup, iface.BondModeActiveBackup.String()
	case netlink.BOND_MODE_BALANCE_XOR:
		return iface.BondModeBalanceXOR, iface.BondModeBalanceXOR.String()
	case netlink.BOND_MODE_BROADCAST:
		return iface.BondModeBroadcast, iface.BondModeBroadcast.String()
	case netlink.BOND_MODE_802_3AD:
		return iface.BondMode8023AD, iface.BondMode8023AD.String()
	case netlink.BOND_MODE_BALANCE_TLB, netlink.BOND_MODE_BALANCE_ALB, netlink.BOND_MODE_UNKNOWN:
		return iface.BondModeUnspecified, mode.String()
	default:
		// Kernel modes are open.
		return iface.BondModeUnspecified, mode.String()
	}
}

func bondHashPolicyToNetlink(policy iface.BondHashPolicy) (netlink.BondXmitHashPolicy, bool) {
	switch policy {
	case iface.BondHashPolicyUnspecified:
		return -1, false
	case iface.BondHashPolicyLayer2:
		return netlink.BOND_XMIT_HASH_POLICY_LAYER2, true
	case iface.BondHashPolicyLayer23:
		return netlink.BOND_XMIT_HASH_POLICY_LAYER2_3, true
	case iface.BondHashPolicyLayer34:
		return netlink.BOND_XMIT_HASH_POLICY_LAYER3_4, true
	case iface.BondHashPolicyEncap23:
		return netlink.BOND_XMIT_HASH_POLICY_ENCAP2_3, true
	case iface.BondHashPolicyEncap34:
		return netlink.BOND_XMIT_HASH_POLICY_ENCAP3_4, true
	case iface.BondHashPolicyVLANSrcMAC:
		return netlink.BOND_XMIT_HASH_POLICY_VLAN_SRCMAC, true
	default:
		panic("BUG: ifacenetlink: unknown iface.BondHashPolicy")
	}
}

func bondHashPolicyFromNetlink(policy netlink.BondXmitHashPolicy) (iface.BondHashPolicy, string) {
	switch policy {
	case netlink.BOND_XMIT_HASH_POLICY_LAYER2:
		return iface.BondHashPolicyLayer2, iface.BondHashPolicyLayer2.String()
	case netlink.BOND_XMIT_HASH_POLICY_LAYER2_3:
		return iface.BondHashPolicyLayer23, iface.BondHashPolicyLayer23.String()
	case netlink.BOND_XMIT_HASH_POLICY_LAYER3_4:
		return iface.BondHashPolicyLayer34, iface.BondHashPolicyLayer34.String()
	case netlink.BOND_XMIT_HASH_POLICY_ENCAP2_3:
		return iface.BondHashPolicyEncap23, iface.BondHashPolicyEncap23.String()
	case netlink.BOND_XMIT_HASH_POLICY_ENCAP3_4:
		return iface.BondHashPolicyEncap34, iface.BondHashPolicyEncap34.String()
	case netlink.BOND_XMIT_HASH_POLICY_VLAN_SRCMAC:
		return iface.BondHashPolicyVLANSrcMAC, iface.BondHashPolicyVLANSrcMAC.String()
	case netlink.BOND_XMIT_HASH_POLICY_UNKNOWN:
		return iface.BondHashPolicyUnspecified, ""
	default:
		// Kernel hash policies are open.
		return iface.BondHashPolicyUnspecified, policy.String()
	}
}

func bondLACPRateToNetlink(rate iface.BondLACPRate) (netlink.BondLacpRate, bool) {
	switch rate {
	case iface.BondLACPRateUnspecified:
		return -1, false
	case iface.BondLACPRateSlow:
		return netlink.BOND_LACP_RATE_SLOW, true
	case iface.BondLACPRateFast:
		return netlink.BOND_LACP_RATE_FAST, true
	default:
		panic("BUG: ifacenetlink: unknown iface.BondLACPRate")
	}
}

func bondLACPRateFromNetlink(rate netlink.BondLacpRate) (iface.BondLACPRate, string) {
	switch rate {
	case netlink.BOND_LACP_RATE_SLOW:
		return iface.BondLACPRateSlow, iface.BondLACPRateSlow.String()
	case netlink.BOND_LACP_RATE_FAST:
		return iface.BondLACPRateFast, iface.BondLACPRateFast.String()
	case netlink.BOND_LACP_RATE_UNKNOWN:
		return iface.BondLACPRateUnspecified, ""
	default:
		// Kernel LACP rates are open.
		return iface.BondLACPRateUnspecified, rate.String()
	}
}

func bondLACPSelectToNetlink(sel iface.BondLACPSelect) (netlink.BondAdSelect, bool) {
	switch sel {
	case iface.BondLACPSelectUnspecified:
		return -1, false
	case iface.BondLACPSelectStable:
		return netlink.BOND_AD_SELECT_STABLE, true
	case iface.BondLACPSelectBandwidth:
		return netlink.BOND_AD_SELECT_BANDWIDTH, true
	case iface.BondLACPSelectCount:
		return netlink.BOND_AD_SELECT_COUNT, true
	default:
		panic("BUG: ifacenetlink: unknown iface.BondLACPSelect")
	}
}

func bondLACPSelectFromNetlink(sel netlink.BondAdSelect) (iface.BondLACPSelect, string) {
	switch sel {
	case netlink.BOND_AD_SELECT_STABLE:
		return iface.BondLACPSelectStable, iface.BondLACPSelectStable.String()
	case netlink.BOND_AD_SELECT_BANDWIDTH:
		return iface.BondLACPSelectBandwidth, iface.BondLACPSelectBandwidth.String()
	case netlink.BOND_AD_SELECT_COUNT:
		return iface.BondLACPSelectCount, iface.BondLACPSelectCount.String()
	default:
		// Kernel AD select values are open.
		return iface.BondLACPSelectUnspecified, sel.String()
	}
}

func bondPrimaryReselectToNetlink(r iface.BondPrimaryReselect) (netlink.BondPrimaryReselect, bool) {
	switch r {
	case iface.BondPrimaryReselectUnspecified:
		return -1, false
	case iface.BondPrimaryReselectAlways:
		return netlink.BOND_PRIMARY_RESELECT_ALWAYS, true
	case iface.BondPrimaryReselectBetter:
		return netlink.BOND_PRIMARY_RESELECT_BETTER, true
	case iface.BondPrimaryReselectFailure:
		return netlink.BOND_PRIMARY_RESELECT_FAILURE, true
	default:
		panic("BUG: ifacenetlink: unknown iface.BondPrimaryReselect")
	}
}

func bondPrimaryReselectFromNetlink(r netlink.BondPrimaryReselect) iface.BondPrimaryReselect {
	switch r {
	case netlink.BOND_PRIMARY_RESELECT_ALWAYS:
		return iface.BondPrimaryReselectAlways
	case netlink.BOND_PRIMARY_RESELECT_BETTER:
		return iface.BondPrimaryReselectBetter
	case netlink.BOND_PRIMARY_RESELECT_FAILURE:
		return iface.BondPrimaryReselectFailure
	default:
		// Kernel primary_reselect values are open.
		return iface.BondPrimaryReselectUnspecified
	}
}

func bondFailOverMacToNetlink(f iface.BondFailOverMac) (netlink.BondFailOverMac, bool) {
	switch f {
	case iface.BondFailOverMacUnspecified:
		return -1, false
	case iface.BondFailOverMacNone:
		return netlink.BOND_FAIL_OVER_MAC_NONE, true
	case iface.BondFailOverMacActive:
		return netlink.BOND_FAIL_OVER_MAC_ACTIVE, true
	case iface.BondFailOverMacFollow:
		return netlink.BOND_FAIL_OVER_MAC_FOLLOW, true
	default:
		panic("BUG: ifacenetlink: unknown iface.BondFailOverMac")
	}
}

func bondFailOverMacFromNetlink(f netlink.BondFailOverMac) iface.BondFailOverMac {
	switch f {
	case netlink.BOND_FAIL_OVER_MAC_NONE:
		return iface.BondFailOverMacNone
	case netlink.BOND_FAIL_OVER_MAC_ACTIVE:
		return iface.BondFailOverMacActive
	case netlink.BOND_FAIL_OVER_MAC_FOLLOW:
		return iface.BondFailOverMacFollow
	default:
		// Kernel fail_over_mac values are open.
		return iface.BondFailOverMacUnspecified
	}
}

func bondSlaveStateName(state uint8) string {
	switch netlink.BondSlaveState(state) {
	case netlink.BondStateActive:
		return "active"
	case netlink.BondStateBackup:
		return "backup"
	default:
		// Kernel slave states are open.
		var tb textbuf.Buffer
		return tb.Int(int64(state)).String()
	}
}

func bondSlaveMIIStatusName(status uint8) string {
	switch netlink.BondSlaveMiiStatus(status) {
	case netlink.BondLinkUp:
		return "up"
	case netlink.BondLinkFail:
		return "going-down"
	case netlink.BondLinkDown:
		return "down"
	case netlink.BondLinkBack:
		return "going-back"
	default:
		// Kernel MII statuses are open.
		var tb textbuf.Buffer
		return tb.Int(int64(status)).String()
	}
}

func formatLACPPortState(state uint16) string {
	if state == 0 {
		return ""
	}
	var tb textbuf.Buffer
	add := func(flag uint16, name string) {
		if state&flag == 0 {
			return
		}
		if tb.Len() > 0 {
			tb.Byte(',')
		}
		tb.Str(name)
	}
	add(lacpStateActivity, "activity")
	add(lacpStateTimeout, "timeout")
	add(lacpStateAggregation, "aggregation")
	add(lacpStateSync, "sync")
	add(lacpStateCollecting, "collecting")
	add(lacpStateDistributing, "distributing")
	add(lacpStateDefaulted, "defaulted")
	add(lacpStateExpired, "expired")
	return tb.String()
}

// bondUpdateRequest builds an RTM_NEWLINK changelink request (no NLM_F_CREATE)
// for the bond at index. When current is non-nil, attributes already matching
// the live kernel state are omitted so live updates never trip
// BOND_OPTFLAG_IFDOWN or BOND_OPTFLAG_NOSLAVES. IFLA_BOND_AD_LACP_ACTIVE is sent
// separately via bondSetLACPActiveRequest so EINVAL/EOPNOTSUPP errors are
// attributed unambiguously.
func bondUpdateRequest(index int, spec iface.BondSpec, primaryIndex int, current *bondLinkAttrs) (*nl.NetlinkRequest, bool) {
	req := nl.NewNetlinkRequest(unix.RTM_NEWLINK, unix.NLM_F_ACK)
	msg := nl.NewIfInfomsg(unix.AF_UNSPEC)
	msg.Index = int32(index) //nolint:gosec // kernel ifindex is a positive int32
	req.AddData(msg)
	linkInfo := nl.NewRtAttr(unix.IFLA_LINKINFO, nil)
	linkInfo.AddRtAttr(nl.IFLA_INFO_KIND, nl.NonZeroTerminated(linkTypeBond))
	data := linkInfo.AddRtAttr(nl.IFLA_INFO_DATA, nil)
	added := false

	addBondModeAttrs(data, spec, current, &added)
	addBondTimerAndMinLinksAttrs(data, spec, current, &added)
	addBondActiveBackupAttrs(data, spec, primaryIndex, current, &added)
	addBondLACPAttrs(data, spec, current, &added)

	req.AddData(linkInfo)
	return req, added
}

func addBondModeAttrs(data *nl.RtAttr, spec iface.BondSpec, current *bondLinkAttrs, added *bool) {
	if mode, ok := bondModeToNetlink(spec.Mode); ok {
		if current == nil || !current.hasMode || current.mode != spec.Mode {
			data.AddRtAttr(nl.IFLA_BOND_MODE, nl.Uint8Attr(uint8(mode))) //nolint:gosec // valid bond mode enum 0..6
			*added = true
		}
	}
	if spec.Mode == iface.BondMode8023AD || spec.Mode == iface.BondModeBalanceXOR {
		if policy, ok := bondHashPolicyToNetlink(spec.HashPolicy); ok {
			if current == nil || !current.hasHashPolicy || current.hashPolicy != spec.HashPolicy {
				data.AddRtAttr(nl.IFLA_BOND_XMIT_HASH_POLICY, nl.Uint8Attr(uint8(policy))) //nolint:gosec // valid hash policy enum 0..5
				*added = true
			}
		}
	}
	if fom, ok := bondFailOverMacToNetlink(spec.FailOverMac); ok {
		if current == nil || !current.hasFailOverMac || current.failOverMac != spec.FailOverMac {
			data.AddRtAttr(nl.IFLA_BOND_FAIL_OVER_MAC, nl.Uint8Attr(uint8(fom))) //nolint:gosec // valid fail_over_mac enum 0..2
			*added = true
		}
	}
}

func addBondTimerAndMinLinksAttrs(data *nl.RtAttr, spec iface.BondSpec, current *bondLinkAttrs, added *bool) {
	if current == nil || !current.hasMinLinks || current.info.MinLinks != spec.MinLinks {
		data.AddRtAttr(nl.IFLA_BOND_MIN_LINKS, nl.Uint32Attr(uint32(spec.MinLinks)))
		*added = true
	}
	if current == nil || !current.hasMiimon || current.miimon != spec.Miimon {
		data.AddRtAttr(nl.IFLA_BOND_MIIMON, nl.Uint32Attr(spec.Miimon))
		*added = true
	}
	if spec.Miimon > 0 || spec.UpDelaySet {
		if current == nil || !current.hasUpDelay || current.upDelay != spec.UpDelay {
			data.AddRtAttr(nl.IFLA_BOND_UPDELAY, nl.Uint32Attr(spec.UpDelay))
			*added = true
		}
	}
	if spec.Miimon > 0 || spec.DownDelaySet {
		if current == nil || !current.hasDownDelay || current.downDelay != spec.DownDelay {
			data.AddRtAttr(nl.IFLA_BOND_DOWNDELAY, nl.Uint32Attr(spec.DownDelay))
			*added = true
		}
	}
}

func addBondActiveBackupAttrs(data *nl.RtAttr, spec iface.BondSpec, primaryIndex int, current *bondLinkAttrs, added *bool) {
	if spec.Mode != iface.BondModeActiveBackup {
		return
	}
	if primaryIndex > 0 {
		wantPrimary := uint32(primaryIndex)
		if current == nil || !current.hasPrimary || current.primaryIndex != wantPrimary {
			data.AddRtAttr(nl.IFLA_BOND_PRIMARY, nl.Uint32Attr(wantPrimary))
			*added = true
		}
	}
	if reselect, ok := bondPrimaryReselectToNetlink(spec.PrimaryReselect); ok {
		if current == nil || !current.hasPrimaryReselect || current.primaryReselect != spec.PrimaryReselect {
			data.AddRtAttr(nl.IFLA_BOND_PRIMARY_RESELECT, nl.Uint8Attr(uint8(reselect))) //nolint:gosec // valid primary_reselect enum 0..2
			*added = true
		}
	}
}

func addBondLACPAttrs(data *nl.RtAttr, spec iface.BondSpec, current *bondLinkAttrs, added *bool) {
	if spec.Mode != iface.BondMode8023AD {
		return
	}
	if rate, ok := bondLACPRateToNetlink(spec.LACPRate); ok {
		if current == nil || !current.hasLACPRate || current.lacpRate != spec.LACPRate {
			data.AddRtAttr(nl.IFLA_BOND_AD_LACP_RATE, nl.Uint8Attr(uint8(rate))) //nolint:gosec // valid lacp_rate enum 0..1
			*added = true
		}
	}
	if spec.LACPSystemPriority >= 1 {
		if current == nil || !current.hasSystemPriority || current.info.SystemPriority != spec.LACPSystemPriority {
			data.AddRtAttr(nl.IFLA_BOND_AD_ACTOR_SYS_PRIO, nl.Uint16Attr(spec.LACPSystemPriority))
			*added = true
		}
	}
	if sel, ok := bondLACPSelectToNetlink(spec.LACPSelect); ok {
		if current == nil || !current.hasLACPSelect || current.lacpSelect != spec.LACPSelect {
			data.AddRtAttr(nl.IFLA_BOND_AD_SELECT, nl.Uint8Attr(uint8(sel))) //nolint:gosec // valid ad_select enum 0..2
			*added = true
		}
	}
}

// bondSetLACPActiveRequest builds an RTM_NEWLINK changelink request carrying
// only IFLA_BOND_AD_LACP_ACTIVE (0 = passive, 1 = active).
func bondSetLACPActiveRequest(index int, mode iface.BondLACPMode) *nl.NetlinkRequest {
	var active uint8 = 1
	if mode == iface.BondLACPModePassive {
		active = 0
	}
	req := nl.NewNetlinkRequest(unix.RTM_NEWLINK, unix.NLM_F_ACK)
	msg := nl.NewIfInfomsg(unix.AF_UNSPEC)
	msg.Index = int32(index) //nolint:gosec // kernel ifindex is a positive int32
	req.AddData(msg)
	linkInfo := nl.NewRtAttr(unix.IFLA_LINKINFO, nil)
	linkInfo.AddRtAttr(nl.IFLA_INFO_KIND, nl.NonZeroTerminated(linkTypeBond))
	data := linkInfo.AddRtAttr(nl.IFLA_INFO_DATA, nil)
	data.AddRtAttr(iflaBondADLACPActive, nl.Uint8Attr(active))
	req.AddData(linkInfo)
	return req
}

// bondInfoFromAttrs decodes IFLA_INFO_DATA for a bond link directly from the
// raw attribute bytes following struct ifinfomsg in an RTM_NEWLINK message.
func bondInfoFromAttrs(attrs []byte) *bondLinkAttrs {
	top, err := nl.ParseRouteAttr(attrs)
	if err != nil {
		return nil
	}
	for _, attr := range top {
		if attr.Attr.Type != unix.IFLA_LINKINFO {
			continue
		}
		return bondInfoFromLinkInfo(attr.Value)
	}
	return nil
}

func bondInfoFromLinkInfo(linkInfo []byte) *bondLinkAttrs {
	entries, err := nl.ParseRouteAttr(linkInfo)
	if err != nil {
		return nil
	}
	var kind string
	var data []byte
	for _, entry := range entries {
		switch entry.Attr.Type {
		case nl.IFLA_INFO_KIND:
			kind = strings.TrimSuffix(string(entry.Value), "\x00")
		case nl.IFLA_INFO_DATA:
			data = entry.Value
		}
	}
	if kind != linkTypeBond {
		return nil
	}
	// refuse-by-default: guards bondInfoFromAttrs -- an RTM_NEWLINK carrying no IFLA_INFO_DATA exposes no bond attributes to decode
	if data == nil {
		return nil
	}
	return parseBondInfoData(data)
}

func parseBondInfoData(data []byte) *bondLinkAttrs {
	bondAttrs, err := nl.ParseRouteAttr(data)
	if err != nil {
		return nil
	}
	out := &bondLinkAttrs{info: &iface.BondInfo{}}
	native := nl.NativeEndian()
	for _, attr := range bondAttrs {
		switch attr.Attr.Type {
		case nl.IFLA_BOND_MODE:
			if len(attr.Value) >= 1 {
				out.mode, out.info.Mode = bondModeFromNetlink(netlink.BondMode(attr.Value[0]))
				out.hasMode = true
			}
		case nl.IFLA_BOND_XMIT_HASH_POLICY:
			if len(attr.Value) >= 1 {
				out.hashPolicy, out.info.HashPolicy = bondHashPolicyFromNetlink(netlink.BondXmitHashPolicy(attr.Value[0]))
				out.hasHashPolicy = true
			}
		case nl.IFLA_BOND_MIN_LINKS:
			if len(attr.Value) >= 4 {
				val := native.Uint32(attr.Value[:4])
				if val <= 0xffff {
					out.info.MinLinks = uint16(val)
				}
				out.hasMinLinks = true
			}
		case nl.IFLA_BOND_AD_LACP_RATE:
			if len(attr.Value) >= 1 {
				out.lacpRate, out.info.LACPRate = bondLACPRateFromNetlink(netlink.BondLacpRate(attr.Value[0]))
				out.hasLACPRate = true
			}
		case iflaBondADLACPActive:
			if len(attr.Value) >= 1 {
				if attr.Value[0] == 0 {
					out.lacpMode = iface.BondLACPModePassive
					out.info.LACPMode = iface.BondLACPModePassive.String()
				} else {
					out.lacpMode = iface.BondLACPModeActive
					out.info.LACPMode = iface.BondLACPModeActive.String()
				}
				out.hasLACPActive = true
			}
		case nl.IFLA_BOND_AD_ACTOR_SYS_PRIO:
			if len(attr.Value) >= 2 {
				out.info.SystemPriority = native.Uint16(attr.Value[:2])
				out.hasSystemPriority = true
			}
		case nl.IFLA_BOND_AD_SELECT:
			if len(attr.Value) >= 1 {
				out.lacpSelect, out.info.LACPSelect = bondLACPSelectFromNetlink(netlink.BondAdSelect(attr.Value[0]))
				out.hasLACPSelect = true
			}
		case nl.IFLA_BOND_PRIMARY:
			if len(attr.Value) >= 4 {
				out.primaryIndex = native.Uint32(attr.Value[:4])
				out.hasPrimary = true
			}
		case nl.IFLA_BOND_PRIMARY_RESELECT:
			if len(attr.Value) >= 1 {
				out.primaryReselect = bondPrimaryReselectFromNetlink(netlink.BondPrimaryReselect(attr.Value[0]))
				out.hasPrimaryReselect = true
			}
		case nl.IFLA_BOND_FAIL_OVER_MAC:
			if len(attr.Value) >= 1 {
				out.failOverMac = bondFailOverMacFromNetlink(netlink.BondFailOverMac(attr.Value[0]))
				out.hasFailOverMac = true
			}
		case nl.IFLA_BOND_MIIMON:
			if len(attr.Value) >= 4 {
				out.miimon = native.Uint32(attr.Value[:4])
				out.hasMiimon = true
			}
		case nl.IFLA_BOND_UPDELAY:
			if len(attr.Value) >= 4 {
				out.upDelay = native.Uint32(attr.Value[:4])
				out.hasUpDelay = true
			}
		case nl.IFLA_BOND_DOWNDELAY:
			if len(attr.Value) >= 4 {
				out.downDelay = native.Uint32(attr.Value[:4])
				out.hasDownDelay = true
			}
		case nl.IFLA_BOND_AD_INFO:
			parseBondADInfo(out.info, attr.Value)
		}
	}
	return out
}

func parseBondADInfo(info *iface.BondInfo, data []byte) {
	adAttrs, err := nl.ParseRouteAttr(data)
	if err != nil {
		return
	}
	native := nl.NativeEndian()
	for _, attr := range adAttrs {
		switch attr.Attr.Type {
		case nl.IFLA_BOND_AD_INFO_AGGREGATOR:
			if len(attr.Value) >= 2 {
				info.AggregatorID = native.Uint16(attr.Value[:2])
			}
		case nl.IFLA_BOND_AD_INFO_ACTOR_KEY:
			if len(attr.Value) >= 2 {
				info.ActorKey = native.Uint16(attr.Value[:2])
			}
		case nl.IFLA_BOND_AD_INFO_PARTNER_KEY:
			if len(attr.Value) >= 2 {
				info.PartnerKey = native.Uint16(attr.Value[:2])
			}
		case nl.IFLA_BOND_AD_INFO_PARTNER_MAC:
			if len(attr.Value) >= 6 {
				info.PartnerMAC = net.HardwareAddr(attr.Value[:6]).String()
			}
		}
	}
}

// bondSlaveInfoFromAttrs decodes IFLA_INFO_SLAVE_DATA for a bond member from
// raw attribute bytes following struct ifinfomsg in an RTM_NEWLINK message.
func bondSlaveInfoFromAttrs(attrs []byte) *bondSlaveDecoded {
	top, err := nl.ParseRouteAttr(attrs)
	if err != nil {
		return nil
	}
	for _, attr := range top {
		if attr.Attr.Type != unix.IFLA_LINKINFO {
			continue
		}
		return bondSlaveInfoFromLinkInfo(attr.Value)
	}
	return nil
}

func bondSlaveInfoFromLinkInfo(linkInfo []byte) *bondSlaveDecoded {
	entries, err := nl.ParseRouteAttr(linkInfo)
	if err != nil {
		return nil
	}
	var slaveKind string
	var slaveData []byte
	for _, entry := range entries {
		switch entry.Attr.Type {
		case nl.IFLA_INFO_SLAVE_KIND:
			slaveKind = strings.TrimSuffix(string(entry.Value), "\x00")
		case nl.IFLA_INFO_SLAVE_DATA:
			slaveData = entry.Value
		}
	}
	if slaveKind != linkTypeBond {
		return nil
	}
	// refuse-by-default: guards bondSlaveInfoFromAttrs -- an RTM_NEWLINK carrying no IFLA_INFO_SLAVE_DATA exposes no bond slave attributes to decode
	if slaveData == nil {
		return nil
	}
	return parseBondSlaveInfoData(slaveData)
}

func parseBondSlaveInfoData(data []byte) *bondSlaveDecoded {
	slaveAttrs, err := nl.ParseRouteAttr(data)
	if err != nil {
		return nil
	}
	out := &bondSlaveDecoded{}
	native := nl.NativeEndian()
	for _, attr := range slaveAttrs {
		switch attr.Attr.Type {
		case nl.IFLA_BOND_SLAVE_STATE:
			if len(attr.Value) >= 1 {
				out.info.State = bondSlaveStateName(attr.Value[0])
			}
		case nl.IFLA_BOND_SLAVE_MII_STATUS:
			if len(attr.Value) >= 1 {
				out.info.MIIStatus = bondSlaveMIIStatusName(attr.Value[0])
			}
		case nl.IFLA_BOND_SLAVE_LINK_FAILURE_COUNT:
			if len(attr.Value) >= 4 {
				out.info.LinkFailures = native.Uint32(attr.Value[:4])
			}
		case nl.IFLA_BOND_SLAVE_PERM_HWADDR:
			if len(attr.Value) >= 6 {
				out.info.PermanentMAC = net.HardwareAddr(attr.Value[:6]).String()
			}
		case nl.IFLA_BOND_SLAVE_QUEUE_ID:
			if len(attr.Value) >= 2 {
				out.queueID = native.Uint16(attr.Value[:2])
			}
		case nl.IFLA_BOND_SLAVE_AD_AGGREGATOR_ID:
			if len(attr.Value) >= 2 {
				out.info.AggregatorID = native.Uint16(attr.Value[:2])
			}
		case nl.IFLA_BOND_SLAVE_AD_ACTOR_OPER_PORT_STATE:
			if len(attr.Value) >= 1 {
				out.actorStateRaw = attr.Value[0]
				out.info.ActorState = formatLACPPortState(uint16(attr.Value[0]))
			}
		case nl.IFLA_BOND_SLAVE_AD_PARTNER_OPER_PORT_STATE:
			if len(attr.Value) >= 2 {
				out.partnerStateRaw = native.Uint16(attr.Value[:2])
				out.info.PartnerState = formatLACPPortState(out.partnerStateRaw)
			}
		case iflaBondSlavePrio:
			if len(attr.Value) >= 4 {
				out.prio = int32(native.Uint32(attr.Value[:4])) //nolint:gosec // kernel s32 attribute
				out.hasPrio = true
			}
		case iflaBondSlaveActorPortPrio:
			if len(attr.Value) >= 2 {
				out.actorPortPrio = native.Uint16(attr.Value[:2])
				out.hasActorPortPrio = true
			}
		case iflaBondSlaveADChurnActor:
			if len(attr.Value) >= 1 {
				out.churnActorState = attr.Value[0]
				out.hasChurnActor = true
			}
		case iflaBondSlaveADChurnPartner:
			if len(attr.Value) >= 1 {
				out.churnPartnerState = attr.Value[0]
				out.hasChurnPartner = true
			}
		}
	}
	return out
}
