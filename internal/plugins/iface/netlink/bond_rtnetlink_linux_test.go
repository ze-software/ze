// Design: docs/architecture/iface/management.md -- Unit tests for raw rtnetlink bond decode and kernelcap probe
// Related: bond_rtnetlink_linux.go -- bondInfoFromAttrs, bondSlaveInfoFromAttrs, bondUpdateRequest, bondSetLACPActiveRequest
// Related: kernelcap_linux.go -- bondInterfaceProbe, classifyBondInterfaceProbe, bondInterfaceProbeAdd

//go:build linux

package ifacenetlink

import (
	"net"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// TestBondRawRtnetlinkDecode verifies byte-level encoding and decoding of
// IFLA_BOND_*, IFLA_BOND_AD_LACP_ACTIVE, IFLA_BOND_AD_INFO, and extra
// IFLA_BOND_SLAVE_* attributes, including endianness, widths, and omitted
// kernel LACPDU packet counters.
func TestBondRawRtnetlinkDecode(t *testing.T) {
	// VALIDATES: raw rtnetlink bond master and slave decoding matches Linux UAPI widths/endianness.
	// PREVENTS: silent mis-decoding of IFLA_BOND_AD_LACP_ACTIVE, AD_INFO, or slave state without /proc reads.
	partnerMAC := net.HardwareAddr{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0xee}
	permMAC := net.HardwareAddr{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}

	linkInfo := nl.NewRtAttr(unix.IFLA_LINKINFO, nil)
	linkInfo.AddRtAttr(nl.IFLA_INFO_KIND, nl.ZeroTerminated(linkTypeBond))
	data := linkInfo.AddRtAttr(nl.IFLA_INFO_DATA, nil)
	data.AddRtAttr(nl.IFLA_BOND_MODE, nl.Uint8Attr(uint8(netlink.BOND_MODE_802_3AD)))
	data.AddRtAttr(nl.IFLA_BOND_XMIT_HASH_POLICY, nl.Uint8Attr(uint8(netlink.BOND_XMIT_HASH_POLICY_LAYER3_4)))
	data.AddRtAttr(nl.IFLA_BOND_MIN_LINKS, nl.Uint32Attr(2))
	data.AddRtAttr(nl.IFLA_BOND_AD_LACP_RATE, nl.Uint8Attr(uint8(netlink.BOND_LACP_RATE_FAST)))
	data.AddRtAttr(iflaBondADLACPActive, nl.Uint8Attr(0)) // passive
	data.AddRtAttr(nl.IFLA_BOND_AD_ACTOR_SYS_PRIO, nl.Uint16Attr(4096))
	data.AddRtAttr(nl.IFLA_BOND_AD_SELECT, nl.Uint8Attr(uint8(netlink.BOND_AD_SELECT_BANDWIDTH)))
	data.AddRtAttr(nl.IFLA_BOND_PRIMARY, nl.Uint32Attr(7))
	data.AddRtAttr(nl.IFLA_BOND_PRIMARY_RESELECT, nl.Uint8Attr(uint8(netlink.BOND_PRIMARY_RESELECT_FAILURE)))
	data.AddRtAttr(nl.IFLA_BOND_FAIL_OVER_MAC, nl.Uint8Attr(uint8(netlink.BOND_FAIL_OVER_MAC_ACTIVE)))
	data.AddRtAttr(nl.IFLA_BOND_MIIMON, nl.Uint32Attr(100))
	data.AddRtAttr(nl.IFLA_BOND_UPDELAY, nl.Uint32Attr(200))
	data.AddRtAttr(nl.IFLA_BOND_DOWNDELAY, nl.Uint32Attr(300))

	adInfo := data.AddRtAttr(nl.IFLA_BOND_AD_INFO, nil)
	adInfo.AddRtAttr(nl.IFLA_BOND_AD_INFO_AGGREGATOR, nl.Uint16Attr(3))
	adInfo.AddRtAttr(nl.IFLA_BOND_AD_INFO_NUM_PORTS, nl.Uint16Attr(2))
	adInfo.AddRtAttr(nl.IFLA_BOND_AD_INFO_ACTOR_KEY, nl.Uint16Attr(17))
	adInfo.AddRtAttr(nl.IFLA_BOND_AD_INFO_PARTNER_KEY, nl.Uint16Attr(29))
	adInfo.AddRtAttr(nl.IFLA_BOND_AD_INFO_PARTNER_MAC, partnerMAC)

	got := bondInfoFromAttrs(linkInfo.Serialize())
	if got == nil || got.info == nil {
		t.Fatalf("bondInfoFromAttrs returned nil")
	}
	if got.mode != iface.BondMode8023AD || got.info.Mode != "802.3ad" {
		t.Errorf("mode = (%v, %q), want 802.3ad", got.mode, got.info.Mode)
	}
	if got.hashPolicy != iface.BondHashPolicyLayer34 || got.info.HashPolicy != "layer3+4" {
		t.Errorf("hash-policy = (%v, %q), want layer3+4", got.hashPolicy, got.info.HashPolicy)
	}
	if got.info.MinLinks != 2 {
		t.Errorf("min-links = %d, want 2", got.info.MinLinks)
	}
	if got.lacpRate != iface.BondLACPRateFast || got.info.LACPRate != "fast" {
		t.Errorf("lacp-rate = (%v, %q), want fast", got.lacpRate, got.info.LACPRate)
	}
	if got.lacpMode != iface.BondLACPModePassive || got.info.LACPMode != "passive" {
		t.Errorf("lacp-mode = (%v, %q), want passive", got.lacpMode, got.info.LACPMode)
	}
	if got.info.SystemPriority != 4096 {
		t.Errorf("system-priority = %d, want 4096", got.info.SystemPriority)
	}
	if got.lacpSelect != iface.BondLACPSelectBandwidth || got.info.LACPSelect != "bandwidth" {
		t.Errorf("lacp-select = (%v, %q), want bandwidth", got.lacpSelect, got.info.LACPSelect)
	}
	if got.primaryIndex != 7 || got.primaryReselect != iface.BondPrimaryReselectFailure || got.failOverMac != iface.BondFailOverMacActive {
		t.Errorf("primary/reselect/fom = (%d, %v, %v), want (7, failure, active)", got.primaryIndex, got.primaryReselect, got.failOverMac)
	}
	if got.miimon != 100 || got.upDelay != 200 || got.downDelay != 300 {
		t.Errorf("timers = (%d, %d, %d), want (100, 200, 300)", got.miimon, got.upDelay, got.downDelay)
	}
	if got.info.AggregatorID != 3 || got.info.ActorKey != 17 || got.info.PartnerKey != 29 || got.info.PartnerMAC != partnerMAC.String() {
		t.Errorf("ad-info = agg:%d actorKey:%d partnerKey:%d partnerMAC:%q", got.info.AggregatorID, got.info.ActorKey, got.info.PartnerKey, got.info.PartnerMAC)
	}

	// Verify bondUpdateRequest omits unchanged attributes when current matches.
	sameSpec := iface.BondSpec{
		Name:                  "bond0",
		Mode:                  iface.BondMode8023AD,
		HashPolicy:            iface.BondHashPolicyLayer34,
		MinLinks:              2,
		PrimaryReselect:       iface.BondPrimaryReselectFailure,
		FailOverMac:           iface.BondFailOverMacActive,
		Miimon:                100,
		MiimonSet:             true,
		UpDelay:               200,
		UpDelaySet:            true,
		DownDelay:             300,
		DownDelaySet:          true,
		LACPRate:              iface.BondLACPRateFast,
		LACPMode:              iface.BondLACPModePassive,
		LACPSystemPriority:    4096,
		LACPSystemPrioritySet: true,
		LACPSelect:            iface.BondLACPSelectBandwidth,
	}
	if _, added := bondUpdateRequest(5, sameSpec, 0, got); added {
		t.Errorf("bondUpdateRequest emitted attributes even though current state already matched")
	}

	// Verify bondSetLACPActiveRequest sets NLM_F_ACK without NLM_F_CREATE and sends u8 0 for passive.
	lacpReq := bondSetLACPActiveRequest(5, iface.BondLACPModePassive)
	if lacpReq.Flags&unix.NLM_F_CREATE != 0 {
		t.Errorf("bondSetLACPActiveRequest MUST NOT set NLM_F_CREATE")
	}
	decodedLACP := bondInfoFromAttrs(lacpReq.Serialize()[unix.NLMSG_HDRLEN+unix.SizeofIfInfomsg:])
	if decodedLACP == nil || !decodedLACP.hasLACPActive || decodedLACP.lacpMode != iface.BondLACPModePassive {
		t.Fatalf("bondSetLACPActiveRequest decoded = %+v, want passive", decodedLACP)
	}

	// Verify slave attribute decode including extra UAPI attrs and omitted LACPDU counters.
	slaveLinkInfo := nl.NewRtAttr(unix.IFLA_LINKINFO, nil)
	slaveLinkInfo.AddRtAttr(nl.IFLA_INFO_SLAVE_KIND, nl.ZeroTerminated(linkTypeBond))
	sdata := slaveLinkInfo.AddRtAttr(nl.IFLA_INFO_SLAVE_DATA, nil)
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_STATE, nl.Uint8Attr(uint8(netlink.BondStateActive)))
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_MII_STATUS, nl.Uint8Attr(uint8(netlink.BondLinkUp)))
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_LINK_FAILURE_COUNT, nl.Uint32Attr(4))
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_PERM_HWADDR, permMAC)
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_QUEUE_ID, nl.Uint16Attr(2))
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_AD_AGGREGATOR_ID, nl.Uint16Attr(3))
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_AD_ACTOR_OPER_PORT_STATE, nl.Uint8Attr(0x3f))
	sdata.AddRtAttr(nl.IFLA_BOND_SLAVE_AD_PARTNER_OPER_PORT_STATE, nl.Uint16Attr(0x3d))
	sdata.AddRtAttr(iflaBondSlavePrio, nl.Uint32Attr(uint32(100)))
	sdata.AddRtAttr(iflaBondSlaveActorPortPrio, nl.Uint16Attr(255))
	sdata.AddRtAttr(iflaBondSlaveADChurnActor, nl.Uint8Attr(1))
	sdata.AddRtAttr(iflaBondSlaveADChurnPartner, nl.Uint8Attr(2))

	slave := bondSlaveInfoFromAttrs(slaveLinkInfo.Serialize())
	if slave == nil {
		t.Fatalf("bondSlaveInfoFromAttrs returned nil")
	}
	if slave.info.State != "active" || slave.info.MIIStatus != "up" || slave.info.LinkFailures != 4 {
		t.Errorf("slave state/mii/failures = (%q, %q, %d)", slave.info.State, slave.info.MIIStatus, slave.info.LinkFailures)
	}
	if slave.info.PermanentMAC != permMAC.String() {
		t.Errorf("slave perm-mac = %q, want %q", slave.info.PermanentMAC, permMAC.String())
	}
	if slave.queueID != 2 || slave.info.AggregatorID != 3 {
		t.Errorf("slave queue/agg = (%d, %d), want (2, 3)", slave.queueID, slave.info.AggregatorID)
	}
	if slave.actorStateRaw != 0x3f || slave.partnerStateRaw != 0x3d {
		t.Errorf("slave oper states = (0x%x, 0x%x), want (0x3f, 0x3d)", slave.actorStateRaw, slave.partnerStateRaw)
	}
	if slave.info.ActorState != "activity,timeout,aggregation,sync,collecting,distributing" {
		t.Errorf("actor state string = %q", slave.info.ActorState)
	}
	if slave.info.PartnerState != "activity,aggregation,sync,collecting,distributing" {
		t.Errorf("partner state string = %q", slave.info.PartnerState)
	}
	if !slave.hasPrio || slave.prio != 100 || !slave.hasActorPortPrio || slave.actorPortPrio != 255 {
		t.Errorf("slave prio/port-prio = (%d, %d)", slave.prio, slave.actorPortPrio)
	}
	if !slave.hasChurnActor || slave.churnActorState != 1 || !slave.hasChurnPartner || slave.churnPartnerState != 2 {
		t.Errorf("slave churn = (%d, %d)", slave.churnActorState, slave.churnPartnerState)
	}
	if slave.info.LACPDURx != nil || slave.info.LACPDUTx != nil {
		t.Errorf("kernel backend MUST omit LACPDU counters, got rx=%v tx=%v", slave.info.LACPDURx, slave.info.LACPDUTx)
	}
}

// TestBondKernelCapProbe exercises bondInterfaceProbe via the replaceable
// bondInterfaceProbeAdd seam for nil, EINVAL, ERANGE, EOPNOTSUPP, and EPERM.
func TestBondKernelCapProbe(t *testing.T) {
	// VALIDATES: bond kernelcap probe classification across all rtnetlink outcomes.
	// PREVENTS: misclassifying missing CONFIG_BONDING or permission errors.
	cases := []struct {
		name      string
		err       error
		wantState kernelcap.State
	}{
		{"nil", nil, kernelcap.StatePresent},
		{"einval", unix.EINVAL, kernelcap.StatePresent},
		{"erange", unix.ERANGE, kernelcap.StatePresent},
		{"eopnotsupp", unix.EOPNOTSUPP, kernelcap.StateAbsent},
		{"eperm", unix.EPERM, kernelcap.StateUnknown},
	}

	saved := bondInterfaceProbeAdd
	t.Cleanup(func() { bondInterfaceProbeAdd = saved })

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyBondInterfaceProbe(tc.err); got.State != tc.wantState {
				t.Fatalf("classifyBondInterfaceProbe(%v) = %s, want %s", tc.err, got.State, tc.wantState)
			}
			bondInterfaceProbeAdd = func(_ *netlink.Handle) error { return tc.err }
			got := bondInterfaceProbe()
			if got.State == kernelcap.StateUnknown && tc.wantState != kernelcap.StateUnknown {
				t.Skipf("throwaway probe namespace unavailable: %v", got.Reason)
			}
			if got.State != tc.wantState {
				t.Fatalf("bondInterfaceProbe(%v) = %s (%v), want %s", tc.err, got.State, got.Reason, tc.wantState)
			}
		})
	}
}
