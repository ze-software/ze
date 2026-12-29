// Design: docs/research/vpp-deployment-reference.md -- the Linux side of a VPP interface
// Overview: ifacevpp.go -- vppBackendImpl
// Detail: host_side_state.go -- what the backend records about pairs
// Detail: host_netns.go -- in which namespace a pair goes, and how Ze looks there
// Related: lcp.go -- the request for a pair, and the rule for its name
//
// VPP does not look whether a Linux device has the name of a new pair: it joins
// a TAP that exists, and takes any device for a VLAN. So Ze looks first, in the
// namespace the pair would go in, and asks for no pair where the name is taken.
//
// A port, a VLAN and a tunnel forward without a Linux side, so a pair VPP cannot
// make for one is a fault for ze doctor and no error. A dummy or a bond whose
// pair VPP refuses fails the apply.

package ifacevpp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/gre"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var _ iface.HostSideBackend = (*vppBackendImpl)(nil)

var _ iface.LinuxControlBackend = (*vppBackendImpl)(nil)

// errNoLinuxDevice is an interface that VPP forwards on and Linux does not have.
var errNoLinuxDevice = errors.New("VPP has this interface, and the network namespace of Ze has no Linux device for it (see: ze show doctor)")

// formatSwIfIndex formats a raw sw_if_index value for operator error messages.
func formatSwIfIndex(index int) string {
	var tb textbuf.Buffer
	return tb.Str("sw_if_index ").Int(int64(index)).String()
}

// LinuxControlDevice implements iface.LinuxControlBackend from the cached LCP
// pair records without blocking on the VPP data plane.
func (b *vppBackendImpl) LinuxControlDevice(index int) (iface.LinuxControlDevice, error) {
	if index <= 0 {
		return iface.LinuxControlDevice{}, noLinuxDeviceError(formatSwIfIndex(index),
			"VPP sw_if_index must be greater than zero to map to an LCP Linux control device")
	}
	if uint64(index) >= uint64(allSwIfIndex) {
		return iface.LinuxControlDevice{}, noLinuxDeviceError(formatSwIfIndex(index),
			"VPP sw_if_index is out of range")
	}
	swIdx := interface_types.InterfaceIndex(index)
	label := b.nameAt(swIdx)
	return b.hostSides.ownLinuxDevice(swIdx, label)
}

// syncLCPPairs makes VPP copy the addresses of every paired interface to its
// Linux device. A var, because a unit test has no connector.
var syncLCPPairs = func(ctx context.Context) error {
	connector := vppcomp.GetActiveConnector()
	if connector == nil {
		return fmt.Errorf("ifacevpp: copy addresses to the Linux devices: %w", iface.ErrBackendNotReady)
	}
	generation, err := connector.ConnectionGeneration()
	if err != nil {
		return err
	}
	return vppcomp.SyncLCPPairs(ctx, connector, generation)
}

// enabledLCP answers the LCP settings of the running VPP, and false when LCP is
// off or no VPP component runs.
func enabledLCP() (vppcomp.LCPSettings, bool) {
	settings, running := getActiveLCPSettings()
	return settings, running && settings.Enabled
}

// PrepareHostSides implements iface.HostSideBackend.
func (b *vppBackendImpl) PrepareHostSides() error {
	settings, enabled := enabledLCP()
	// refuse-by-default: guards iface.HostSideBackend -- with LCP off no interface is meant to have a Linux side
	if !enabled {
		return nil
	}
	if err := b.ensureChannel(); err != nil {
		return err
	}
	b.hostSides.begin()
	err := b.ch.CheckCompatiblity(&lcp.LcpItfPairAddDel{}, &lcp.LcpItfPairAddDelReply{})
	if _, absent := errors.AsType[*api.CompatibilityError](err); absent {
		b.hostSides.setNoPlugin(err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("ask whether VPP can make LCP pairs: %w", err)
	}
	place, err := b.decidePairPlace(settings.Netns)
	if err != nil {
		return err
	}
	b.hostSides.setPlace(place)
	return b.readPairs()
}

// readPairs records every pair VPP holds.
func (b *vppBackendImpl) readPairs() error {
	reported, err := b.lcpPairDetails()
	if err != nil {
		return err
	}
	b.hostSides.replace(reported)
	return nil
}

// readPairsOnce records the pairs that VPP held when this backend connected,
// before the first use of a record. An unanswered read is an error. After any
// other failure Ze goes on without the records, as readNames does without names.
func (b *vppBackendImpl) readPairsOnce() error {
	if !b.hostSides.isUnread() {
		return nil
	}
	// refuse-by-default: guards EnsureHostSide -- with LCP off Ze uses no pair, so it needs no record of one
	if _, enabled := enabledLCP(); !enabled {
		return nil
	}
	err := b.readPairs()
	if unanswered(err) {
		return err
	}
	if err != nil {
		logger().Warn("ifacevpp: read the LCP pairs VPP holds", "err", err, "code", iface.CodeDoctorIfaceStateUnread)
	}
	return nil
}

// pairOf answers the pair recorded for the interface called name, with its index.
func (b *vppBackendImpl) pairOf(name string) (interface_types.InterfaceIndex, hostPair, bool) {
	index, known := b.names.lookupIndex(name)
	if !known {
		index, known = b.names.lookupNativeIndex(name)
	}
	if !known {
		return 0, hostPair{}, false
	}
	pair, held := b.hostSides.pair(interface_types.InterfaceIndex(index))
	return interface_types.InterfaceIndex(index), pair, held
}

// lcpHost answers the name of the Linux device recorded for the interface.
func (b *vppBackendImpl) lcpHost(name string) (string, bool) {
	_, pair, held := b.pairOf(name)
	return pair.hostName, held
}

// vlanHostName answers the name of the Linux device of a VLAN: that of its
// parent's actual device, a dot and the VLAN id. configured is the name the
// configuration gives, which differs when somebody else made the pair of the parent.
func vlanHostName(parentDevice, configured string) string {
	dot := strings.LastIndexByte(configured, '.')
	if dot < 0 {
		return configured
	}
	return parentDevice + configured[dot:]
}

// EnsureHostSide implements iface.HostSideBackend.
func (b *vppBackendImpl) EnsureHostSide(req iface.HostSideRequest) (iface.HostSideResult, error) {
	if req.Kind == iface.HostSideUnspecified {
		return iface.HostSideResult{}, fmt.Errorf("ifacevpp: the request for the Linux side of %q names no kind", req.Interface)
	}
	if err := b.refuseIfBondMember(req.Interface, "LCP pair"); err != nil {
		return iface.HostSideResult{}, err
	}
	settings, enabled := enabledLCP()
	// refuse-by-default: guards iface.HostSideBackend -- with LCP off no interface is meant to have a Linux side
	if !enabled {
		return iface.HostSideResult{}, nil
	}
	if req.Kind == iface.HostSideVLAN && !settings.AutoSubint {
		return iface.HostSideResult{}, nil
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	index, _, err := b.resolveVerifiedLocked(req.Interface)
	if err != nil {
		return iface.HostSideResult{}, fmt.Errorf("lcp pair %q: %w", req.Interface, err)
	}
	if req.Kind != iface.HostSideOwned && b.hostSides.pluginAbsent() {
		return iface.HostSideResult{}, nil // doctor-vpp-lcp-plugin says why, once for all of them.
	}
	if _, isPipe := b.pipeByEnd(index); isPipe {
		if err := b.ensurePipeEndBVILocked(req.Interface); err != nil {
			return iface.HostSideResult{}, fmt.Errorf("lcp pair %q: promote pipe to BVI: %w", req.Interface, err)
		}
		index, _, err = b.resolveVerifiedLocked(req.Interface)
		if err != nil {
			return iface.HostSideResult{}, fmt.Errorf("lcp pair %q: %w", req.Interface, err)
		}
		if _, stillPipe := b.pipeByEnd(index); stillPipe {
			return b.refusePair(&req, fmt.Errorf("ifacevpp: pipe end %q cannot carry an LCP pair directly without BVI wrapping", req.Interface))
		}
	}
	if err := b.readPairsOnce(); err != nil {
		return iface.HostSideResult{}, err
	}
	b.hostSides.clearFault(req.Interface)
	if req.Kind == iface.HostSideVLAN {
		if device, paired := b.lcpHost(req.Parent); paired {
			req.HostName = vlanHostName(device, req.HostName)
		}
	}
	if pair, held := b.hostSides.pair(index); held {
		return b.keepPair(&req, index, &pair, settings.Netns)
	}
	return b.makePair(&req, index, settings.Netns)
}

// keepPair answers for an interface that has the pair held in VPP. configured is
// vpp.lcp.netns.
func (b *vppBackendImpl) keepPair(req *iface.HostSideRequest, index interface_types.InterfaceIndex,
	held *hostPair, configured string) (iface.HostSideResult, error) {
	pair := *held
	if pair.hostName == req.HostName {
		if req.Kind == iface.HostSideOwned && configured != "" && pair.netns != configured {
			return iface.HostSideResult{}, fmt.Errorf("ifacevpp: VPP has the pair %q in the network namespace %q, and vpp.lcp.netns names %q; restart VPP",
				pair.hostName, pair.netns, configured)
		}
		pair.owner = ownerZe
	} else {
		if req.Kind != iface.HostSidePort {
			return b.refusePair(req, fmt.Errorf("ifacevpp: VPP already has the pair %q on the interface that Ze wants to pair as %q; delete it with `vppctl lcp delete`, or restart VPP",
				pair.hostName, req.HostName))
		}
		if pair.owner != ownerForeign {
			logger().Info("ifacevpp: the port keeps the Linux device that somebody else made for it",
				"interface", req.Configured, "device", pair.hostName)
		}
		pair.owner = ownerForeign
	}
	pair.kind, pair.configured = req.Kind, req.Configured
	b.hostSides.record(index, &pair)

	result := iface.HostSideResult{Place: iface.HostSideOutOfReach, HostName: pair.hostName, Foreign: pair.owner == ownerForeign}
	place, err := b.placeOfPair(pair.netns, configured)
	if err != nil {
		return iface.HostSideResult{}, err
	}
	if !place.reachable() {
		return result, nil
	}
	err = b.confirmPair(index, &pair, place)
	if unanswered(err) {
		return iface.HostSideResult{}, err
	}
	// refuse-by-default: guards EnsureHostSide -- the pair is there and Ze cannot use it, which the answer says and the fault explains
	if err != nil {
		b.recordFault(req.Interface, &hostSideFault{configured: req.Configured, hostName: pair.hostName, cause: err, kept: true})
		return result, nil //nolint:nilerr // The fault carries the error.
	}
	result.Place = place.side()
	return result, nil
}

// keepFoundPair is keepPair for a pair that was not there when Ze read them all.
// That of a VLAN is one VPP made by itself with the VLAN, so an undo removes it.
func (b *vppBackendImpl) keepFoundPair(req *iface.HostSideRequest, index interface_types.InterfaceIndex,
	held *hostPair, configured string) (iface.HostSideResult, error) {
	result, err := b.keepPair(req, index, held, configured)
	there := err != nil || result.Place != iface.HostSideNone
	result.Made = req.Kind == iface.HostSideVLAN && there
	return result, err
}

// makePair asks VPP for the pair of an interface that has none.
func (b *vppBackendImpl) makePair(req *iface.HostSideRequest, index interface_types.InterfaceIndex,
	configured string) (iface.HostSideResult, error) {
	owned := req.Kind == iface.HostSideOwned
	if !owned && b.hostSides.pluginAbsent() {
		return iface.HostSideResult{}, nil // doctor-vpp-lcp-plugin says why, once for all of them.
	}
	netns := lcpPairNetns(configured)
	if req.Kind == iface.HostSideVLAN {
		_, parent, paired := b.pairOf(req.Parent)
		// refuse-by-default: guards EnsureHostSide -- VPP makes no Linux device for a VLAN whose parent has none
		if !paired {
			b.hostSides.addVLAN(req.Parent, req.Configured)
			return iface.HostSideResult{}, nil
		}
		// The Linux side of a VLAN is a device on its parent's TAP.
		if parent.netns != "" {
			netns = parent.netns
		}
	}
	// refuse-by-default: guards EnsureHostSide -- no device can have the name, and ze doctor says so from the configuration
	if err := checkHostName(req.HostName); err != nil {
		if owned {
			return iface.HostSideResult{}, fmt.Errorf("ifacevpp: lcp host name for %q: %w", req.Interface, err)
		}
		return iface.HostSideResult{}, nil
	}
	if other, taken := b.hostSides.holder(req.HostName, netns, index); taken {
		return b.refusePair(req, fmt.Errorf("ifacevpp: lcp host name %q already used by interface %q", req.HostName, b.nameAt(other)))
	}

	var place pairPlace
	var err error
	if netns == "" {
		place, err = b.currentPairPlace(configured)
	} else {
		place, err = b.placeOfPair(netns, configured)
	}
	if err != nil {
		return iface.HostSideResult{}, err
	}
	if place.reachable() {
		settled, result, err := b.lookBeforePair(req, index, place, configured)
		if settled {
			return result, err
		}
	} else if !owned {
		if place.kind == placeUnopened {
			b.recordFault(req.Interface, &hostSideFault{configured: req.Configured, hostName: req.HostName,
				cause: fmt.Errorf("the network namespace %q does not open: %w", place.netns, place.reason), fix: fixMissingNetns(place.netns)})
		}
		return iface.HostSideResult{}, nil // doctor-vpp-lcp-netns covers the other two, once for all of them.
	}

	hostType, err := b.pairHostType(req, index)
	if err != nil {
		return b.refuseUnlessUnanswered(req, err)
	}
	pair := hostPair{hostName: req.HostName, netns: netns, hostType: hostType, owner: ownerZe, kind: req.Kind, configured: req.Configured}
	err = b.lcpItfPair(true, index, &pair)
	if unanswered(err) {
		// VPP can have made the pair, so the record lets the undo remove it.
		b.hostSides.recordNew(index, &pair)
		return iface.HostSideResult{Made: true}, err
	}
	if err != nil {
		return b.answerRefusedAdd(req, index, configured, err)
	}
	b.hostSides.recordNew(index, &pair)
	return b.settleNewPair(req, index, &pair, place)
}

// answerRefusedAdd answers a request for a new pair that VPP refused.
func (b *vppBackendImpl) answerRefusedAdd(req *iface.HostSideRequest, index interface_types.InterfaceIndex,
	configured string, refusal error) (iface.HostSideResult, error) {
	if errors.Is(refusal, api.VALUE_EXIST) {
		held, paired, err := b.readPair(index)
		if err != nil {
			return b.refuseUnlessUnanswered(req, fmt.Errorf("VPP already has a pair on the interface of %q: %w", req.HostName, err))
		}
		if paired {
			return b.keepFoundPair(req, index, &held, configured)
		}
	}
	if req.Kind != iface.HostSideOwned && tunnelPluginAbsent(refusal) {
		b.hostSides.setNoPlugin(refusal)
		return iface.HostSideResult{}, nil // doctor-vpp-lcp-plugin says why.
	}
	return b.refusePair(req, refusal)
}

// lookBeforePair looks for a Linux device with the wanted name. settled is true
// when the look decides the request, and result and err are then its answer.
func (b *vppBackendImpl) lookBeforePair(req *iface.HostSideRequest, index interface_types.InterfaceIndex,
	place pairPlace, configured string) (settled bool, result iface.HostSideResult, err error) {
	linuxIndex, found, err := lookHostDevice(place.entry(), req.HostName)
	if err != nil {
		if req.Kind == iface.HostSideOwned {
			logger().Warn("ifacevpp: Ze could not look whether a Linux device has the name, and asks VPP for the pair",
				"device", req.HostName, "err", err, "code", codeDoctorVPPLCPPair)
			return false, iface.HostSideResult{}, nil
		}
		result, err = b.refusePair(req, err)
		return true, result, err
	}
	if !found {
		return false, iface.HostSideResult{}, nil
	}
	// VPP can have made the pair of a VLAN by itself since Ze read the pairs.
	pair, paired, err := b.readPair(index)
	if err != nil {
		result, err = b.refuseUnlessUnanswered(req, err)
		return true, result, err
	}
	if paired {
		result, err = b.keepFoundPair(req, index, &pair, configured)
		return true, result, err
	}
	b.recordFault(req.Interface, &hostSideFault{configured: req.Configured, hostName: req.HostName, cause: nameInUse(req.HostName, linuxIndex, place)})
	return true, iface.HostSideResult{}, nil
}

// nameInUse says that a Linux device has the name a pair would get.
func nameInUse(hostName string, linuxIndex int, place pairPlace) error {
	return fmt.Errorf("the Linux device %q (index %d) already exists in %s; give the interface another name in the configuration, or remove the Linux device if nothing uses it",
		hostName, linuxIndex, describePlace(place))
}

func describePlace(place pairPlace) string {
	if place.kind != placeNamed {
		return "the network namespace Ze runs in"
	}
	var tb textbuf.Buffer
	return tb.Str("the network namespace ").Quoted(place.netns).String()
}

// settleNewPair looks for the Linux device of a pair VPP has just made. Two
// namespaces can have one name, one in the file system of Ze and one in that of a
// VPP whose systemd unit has its own, so a device that is not there means that Ze looked in the
// wrong one. The pair of a port, a VLAN or a tunnel then goes.
func (b *vppBackendImpl) settleNewPair(req *iface.HostSideRequest, index interface_types.InterfaceIndex,
	pair *hostPair, place pairPlace) (iface.HostSideResult, error) {
	result := iface.HostSideResult{Place: iface.HostSideOutOfReach, Made: true, HostName: pair.hostName}
	if !place.reachable() {
		return result, nil
	}
	cause := b.confirmPair(index, pair, place)
	if cause == nil {
		result.Place = place.side()
		return result, nil
	}
	if unanswered(cause) {
		return iface.HostSideResult{Made: true}, cause // The undo removes the pair.
	}
	fault := hostSideFault{configured: req.Configured, hostName: pair.hostName, cause: cause, kept: true}
	if req.Kind == iface.HostSideOwned {
		b.recordFault(req.Interface, &fault)
		return result, nil
	}
	_, err := b.deletePair(index, pair)
	if unanswered(err) {
		return iface.HostSideResult{Made: true}, errors.Join(cause, err)
	}
	if err != nil {
		fault.cause = errors.Join(cause, err)
		b.recordFault(req.Interface, &fault)
		return result, nil
	}
	fault.kept = false
	b.recordFault(req.Interface, &fault)
	return iface.HostSideResult{}, nil
}

// confirmPair answers nil when the Linux device VPP reports for the pair is in
// place, with the name and the index VPP reports. It records what VPP reports.
func (b *vppBackendImpl) confirmPair(index interface_types.InterfaceIndex, pair *hostPair, place pairPlace) error {
	if pair.linuxIndex == 0 {
		reported, paired, err := b.readPair(index)
		if err != nil {
			return err
		}
		if !paired {
			return fmt.Errorf("VPP made the pair %q and does not report it", pair.hostName)
		}
		pair.linuxIndex, pair.netns = reported.linuxIndex, reported.netns
		b.hostSides.record(index, pair)
	}
	linuxIndex, found, err := lookHostDevice(place.entry(), pair.hostName)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("VPP reports the Linux device %q with index %d, and there is none in %s", pair.hostName, pair.linuxIndex, describePlace(place))
	}
	if linuxIndex != pair.linuxIndex {
		return fmt.Errorf("VPP reports the Linux device %q with index %d, and the one in %s has index %d, so it is another device",
			pair.hostName, pair.linuxIndex, describePlace(place), linuxIndex)
	}
	return nil
}

// readPair reads the pair VPP holds on the interface at index. paired is false
// when VPP says that there is none.
func (b *vppBackendImpl) readPair(index interface_types.InterfaceIndex) (pair hostPair, paired bool, err error) {
	var details *lcp.LcpItfPairDetails
	err = b.readLCP(context.Background(), func(ctx context.Context, open lcpStreamOpener) (failure error) {
		details, failure = readLCPPairDetails(ctx, index, open)
		return failure
	})
	if errors.Is(err, api.INVALID_SW_IF_INDEX) {
		return hostPair{}, false, nil
	}
	if err != nil {
		return hostPair{}, false, err
	}
	if details.PhySwIfIndex != index {
		return hostPair{}, false, fmt.Errorf("ifacevpp: VPP answered the pair of interface %d for interface %d", details.PhySwIfIndex, index)
	}
	return pairFromDetails(details), true, nil
}

// pairHostType answers TUN for a tunnel that carries no Ethernet, because VPP
// refuses a TAP there, and TAP for every other interface.
func (b *vppBackendImpl) pairHostType(req *iface.HostSideRequest, index interface_types.InterfaceIndex) (lcp.LcpItfHostType, error) {
	if req.Kind != iface.HostSideTunnel {
		return lcp.LCP_API_ITF_HOST_TAP, nil
	}
	details, err := b.dumpByIndex(index)
	if err != nil {
		return lcp.LCP_API_ITF_HOST_TAP, err
	}
	switch vppInterfaceType(details) {
	case vppDevTypeIPIP, vppDevTypeWireguard:
		return lcp.LCP_API_ITF_HOST_TUN, nil
	case vppDevTypeGRE:
		tunnel, found, err := b.greTunnelAt(req.Interface, index)
		if err != nil {
			return lcp.LCP_API_ITF_HOST_TAP, err
		}
		if !found {
			return lcp.LCP_API_ITF_HOST_TAP, fmt.Errorf("ifacevpp: VPP reports no GRE tunnel for %q", req.Interface)
		}
		if tunnel.Type == gre.GRE_API_TUNNEL_TYPE_L3 {
			return lcp.LCP_API_ITF_HOST_TUN, nil
		}
	default: // VXLAN carries Ethernet, as every other tunnel Ze makes does.
	}
	return lcp.LCP_API_ITF_HOST_TAP, nil
}

// refusePair answers a request VPP or Ze refuses: an error for a dummy or a bond,
// and a fault for ze doctor for every other interface.
func (b *vppBackendImpl) refusePair(req *iface.HostSideRequest, cause error) (iface.HostSideResult, error) {
	if req.Kind == iface.HostSideOwned {
		return iface.HostSideResult{}, cause
	}
	b.recordFault(req.Interface, &hostSideFault{configured: req.Configured, hostName: req.HostName, cause: cause})
	return iface.HostSideResult{}, nil
}

// refuseUnlessUnanswered answers a read that failed. Without an answer Ze does
// not know what VPP holds, so that is an error for every interface.
func (b *vppBackendImpl) refuseUnlessUnanswered(req *iface.HostSideRequest, cause error) (iface.HostSideResult, error) {
	if unanswered(cause) {
		return iface.HostSideResult{}, cause
	}
	return b.refusePair(req, cause)
}

func (b *vppBackendImpl) recordFault(name string, fault *hostSideFault) {
	logger().Warn("ifacevpp: the Linux side of an interface is not as it should be", "interface", fault.configured,
		"device", fault.hostName, "kept", fault.kept, "err", fault.cause, "code", codeDoctorVPPLCPPair)
	b.hostSides.setFault(name, fault)
}

// nameAt answers the name of the interface at index, for a message.
func (b *vppBackendImpl) nameAt(index interface_types.InterfaceIndex) string {
	if name, known := b.names.lookupName(uint32(index)); known {
		return name
	}
	var tb textbuf.Buffer
	return tb.Str("sw_if_index ").Int(int64(index)).String()
}

// fixMissingNetns answers the command that makes a namespace Ze cannot open. It
// is empty unless Ze starts VPP itself (exec), because a systemd unit drop-in
// can place VPP in another mount or network namespace.
func fixMissingNetns(name string) string {
	method, active := getActiveVPPStartMethod()
	// refuse-by-default: guards makePair -- VPP is not active, so no one command is known to clear the fault
	if !active {
		return ""
	}
	// refuse-by-default: guards makePair -- only exec guarantees VPP shares Ze's mount and network namespaces
	if method != vppcomp.StartMethodExec {
		return ""
	}
	return "ip netns add " + name
}

// RefuseVLANHostName implements iface.HostSideBackend.
func (b *vppBackendImpl) RefuseVLANHostName(parent, hostName string) error {
	settings, enabled := enabledLCP()
	// refuse-by-default: guards iface.HostSideBackend -- with LCP off no interface is meant to have a Linux side
	if !enabled {
		return nil
	}
	if !settings.AutoSubint {
		return nil
	}
	_, pair, paired := b.pairOf(parent)
	// refuse-by-default: guards iface.HostSideBackend -- VPP makes no Linux device for a VLAN whose parent has none
	if !paired {
		return nil
	}
	if _, exists := b.names.lookupIndex(vlanHostName(parent, hostName)); exists {
		return nil // Nobody makes a VLAN that exists.
	}
	device := vlanHostName(pair.hostName, hostName)
	if checkHostName(device) != nil {
		return nil //nolint:nilerr // VPP makes no device with such a name, and ze doctor reports it.
	}
	place, err := b.placeOfPair(pair.netns, settings.Netns)
	if err != nil {
		return err
	}
	if !place.reachable() {
		return nil // Ze cannot look there.
	}
	linuxIndex, found, err := lookHostDevice(place.entry(), device)
	if err != nil {
		return fmt.Errorf("ifacevpp: a new VLAN on %q: %w", parent, err)
	}
	// refuse-by-default: guards iface.HostSideBackend -- the kernel said that the name is free
	if !found {
		return nil
	}
	return opererr.Wrap(nameInUse(device, linuxIndex, place),
		"cannot make a VLAN on "+parent+" whose Linux device would be "+device,
		"VPP makes the Linux device of a VLAN by itself, and would take the one that has the name",
		"remove the Linux device "+device+" if nothing uses it, or use another VLAN id")
}

// WriteHostSideSetting implements iface.HostSideBackend.
func (b *vppBackendImpl) WriteHostSideSetting(name, leaf, value string) error {
	_, pair, paired := b.pairOf(name)
	if !paired {
		return fmt.Errorf("ifacevpp: write %s for %q: it has no Linux device", leaf, name)
	}
	if pair.owner == ownerForeign {
		return fmt.Errorf("ifacevpp: write %s for %q: Ze did not make its Linux device %q", leaf, name, pair.hostName)
	}
	// Both become parts of a path.
	if err := errors.Join(checkHostName(pair.hostName), checkSettingLeaf(leaf)); err != nil {
		return fmt.Errorf("ifacevpp: write a setting of the Linux device of %q: %w", name, err)
	}
	settings, _ := getActiveLCPSettings()
	place, err := b.placeOfPair(pair.netns, settings.Netns)
	if err != nil {
		return err
	}
	if !place.reachable() {
		return fmt.Errorf("ifacevpp: write %s for %q: Ze cannot reach the network namespace of its Linux device %q", leaf, name, pair.hostName)
	}
	if err := writeHostSetting(place.entry(), pair.hostName, leaf, value); err != nil {
		return fmt.Errorf("ifacevpp: write net.ipv6.conf.%s.%s in %s: %w", pair.hostName, leaf, describePlace(place), err)
	}
	return nil
}

func checkSettingLeaf(leaf string) error {
	if leaf == "" {
		return errors.New("the kernel setting has no name")
	}
	for _, r := range leaf {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789_", r) {
			return fmt.Errorf("%q is not the name of a kernel setting", leaf)
		}
	}
	return nil
}

// FailHostSide implements iface.HostSideBackend.
func (b *vppBackendImpl) FailHostSide(name string, cause error) error {
	index, pair, paired := b.pairOf(name)
	if !paired {
		return fmt.Errorf("ifacevpp: %q has no Linux side that can fail: %w", name, cause)
	}
	fault := hostSideFault{configured: pair.configured, hostName: pair.hostName, cause: cause, kept: true}
	if fault.configured == "" {
		fault.configured = name
	}
	stays := pair.kind == iface.HostSideOwned || pair.owner == ownerForeign
	if stays {
		b.recordFault(name, &fault)
		return nil
	}
	if _, err := b.deletePair(index, &pair); err != nil {
		return err
	}
	fault.kept = false
	b.recordFault(name, &fault)
	return nil
}

// RemoveHostSide implements iface.HostSideBackend.
func (b *vppBackendImpl) RemoveHostSide(name string) (bool, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	_, removed, err := b.removePairLocked(name, true)
	return removed, err
}

// vlanQuiescePoll and vlanQuiesceWait bound how long removePair waits for
// VPP's linux-nl batch loop (default 50ms) to process a Linux VLAN link-down
// notification before deleting the LCP pair and sub-interface.
var (
	vlanQuiescePoll = 10 * time.Millisecond
	vlanQuiesceWait = 500 * time.Millisecond
)

// quiesceVLANPairHost brings a paired VLAN's Linux device administratively down
// and waits for VPP's linux-nl loop to reflect that down state before the LCP
// pair is deleted.
//
// In VPP v26.06 with lcp-auto-subint on, lcp_itf_pair_delete_by_index removes
// the pair from VPP's table before calling rtnl_link_delete on the Linux VLAN
// device. Deleting an UP Linux device emits RTM_NEWLINK (down) before
// RTM_DELLINK; when VPP's batched linux-nl loop processes that RTM_NEWLINK
// after DeleteSubif has removed the VLAN, lcp_router_link_add finds no pair for
// the vif, sees a VLAN on the still-paired parent, and recreates the VLAN and a
// fresh LCP pair. Bringing the Linux VLAN down while its pair still exists lets
// linux-nl consume RTM_NEWLINK cleanly so the subsequent rtnl_link_delete emits
// only RTM_DELLINK.
func (b *vppBackendImpl) quiesceVLANPairHost(index interface_types.InterfaceIndex, pair *hostPair) bool {
	settings, enabled := enabledLCP()
	// refuse-by-default: guards removePair -- with LCP off, linux-nl never recreates VLANs from RTM_NEWLINK
	if !enabled {
		return false
	}
	if !settings.AutoSubint {
		return false
	}
	details, err := b.dumpByIndex(index)
	// refuse-by-default: guards removePair -- without interface details, pair deletion still runs instead of blocking removal
	if err != nil {
		return false
	}
	if details.Type != interface_types.IF_API_TYPE_SUB {
		return false
	}
	vppWasUp := details.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0
	place, err := b.placeOfPair(pair.netns, settings.Netns)
	// refuse-by-default: guards removePair -- an unreachable or unknown pair namespace still lets pair deletion proceed
	if err != nil {
		return false
	}
	if !place.reachable() {
		return false
	}
	linuxWasUp, err := downHostDevice(place.entry(), pair.hostName)
	// refuse-by-default: guards removePair -- a netlink failure to down the Linux VLAN is logged and still lets pair deletion proceed
	if err != nil {
		logger().Warn("ifacevpp: bring down Linux VLAN device before pair deletion",
			"device", pair.hostName, "err", err, "code", codeDoctorVPPLCPPair)
		return false
	}
	if !linuxWasUp {
		return false
	}
	if !vppWasUp {
		return false
	}
	b.waitVLANAdminDown(index)
	return true
}

// waitVLANAdminDown polls VPP until linux-nl processes the Linux link-down
// notification and clears ADMIN_UP on index, or until vlanQuiesceWait elapses.
func (b *vppBackendImpl) waitVLANAdminDown(index interface_types.InterfaceIndex) {
	deadline := time.Now().Add(vlanQuiesceWait)
	for {
		details, err := b.dumpByIndex(index)
		if err != nil {
			return
		}
		if details.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP == 0 {
			return
		}
		if !time.Now().Before(deadline) {
			return
		}
		time.Sleep(vlanQuiescePoll)
	}
}

// removePairLocked removes the pair Ze made for the interface called name, and
// answers it so the caller can make it again. A pair of an earlier Ze is known
// by its name, or by an interface that only Ze can have made. When verify is
// true, the interface identity is verified in VPP before removing the pair so
// a reused sw_if_index cannot have its LCP pair torn down. The caller MUST
// hold opMu.
func (b *vppBackendImpl) removePairLocked(name string, verify bool) (removedPair, bool, error) {
	if err := b.readPairsOnce(); err != nil {
		return removedPair{}, false, err
	}
	index, pair, held := b.pairOf(name)
	if !held {
		b.hostSides.clearFault(name)
		return removedPair{}, false, nil
	}
	switch pair.owner {
	case ownerZe:
	case ownerForeign:
		return removedPair{}, false, nil
	case ownerUndecided:
		ours := pair.hostName == name || b.madeByZe(name)
		if !ours {
			return removedPair{}, false, nil
		}
	}
	if verify {
		verifiedIdx, _, err := b.resolveVerifiedLocked(name)
		if err != nil {
			return removedPair{}, false, err
		}
		index = verifiedIdx
	}
	quiescedUp := b.quiesceVLANPairHost(index, &pair)
	removed, err := b.deletePair(index, &pair)
	if err != nil {
		if quiescedUp {
			err = errors.Join(err, b.setAdminUpLocked(name))
		}
		return removedPair{}, false, err
	}
	b.hostSides.clearFault(name)
	return removedPair{name: name, pair: pair, wasUp: quiescedUp}, removed, nil
}

// deletePair deletes a pair, and drops its record only when VPP holds it no
// longer. removed is false when VPP had none.
func (b *vppBackendImpl) deletePair(index interface_types.InterfaceIndex, pair *hostPair) (removed bool, err error) {
	err = b.lcpItfPair(false, index, pair)
	if errors.Is(err, api.INVALID_SW_IF_INDEX) {
		b.hostSides.forget(index)
		return false, nil
	}
	if unanswered(err) {
		// VPP can have deleted the pair, so the next use of a record reads them again.
		b.hostSides.setUnread()
		return false, err
	}
	if err != nil {
		return false, err
	}
	b.hostSides.forget(index)
	return true, nil
}

// restorePairLocked makes again the pair that removePairLocked answered for
// gone.name. The caller MUST hold opMu.
func (b *vppBackendImpl) restorePairLocked(gone *removedPair) error {
	if gone.wasUp {
		if err := b.setAdminUpLocked(gone.name); err != nil {
			return err
		}
	}
	index, _, err := b.resolveVerifiedLocked(gone.name)
	if err != nil {
		return err
	}
	pair := gone.pair
	if err := b.lcpItfPair(true, index, &pair); err != nil {
		return err
	}
	pair.linuxIndex = 0 // The new device has an index of its own.
	b.hostSides.recordNew(index, &pair)
	return nil
}

// FinishHostSides implements iface.HostSideBackend.
func (b *vppBackendImpl) FinishHostSides() error {
	settings, enabled := enabledLCP()
	// refuse-by-default: guards iface.HostSideBackend -- with LCP off no interface is meant to have a Linux side
	if !enabled {
		return nil
	}
	if settings.Sync {
		if err := b.copyEarlierAddresses(); err != nil {
			return err
		}
	}
	b.hostSides.setCopied()
	return nil
}

// KeepHostSideReasons implements iface.HostSideBackend.
func (b *vppBackendImpl) KeepHostSideReasons(interfaces map[string]bool) {
	b.hostSides.keepFaults(interfaces)
}

// copyEarlierAddresses makes VPP copy addresses to the Linux devices when a new
// pair is on an interface that had one already.
func (b *vppBackendImpl) copyEarlierAddresses() error {
	for _, index := range b.hostSides.uncopiedIndexes() {
		var held iface.InterfaceInfo
		if err := b.fillAddresses(&held, index); err != nil {
			return fmt.Errorf("ifacevpp: read the addresses %q had before its Linux device: %w", b.nameAt(index), err)
		}
		if len(held.Addresses) == 0 {
			continue
		}
		return b.readLCP(context.Background(), func(ctx context.Context, _ lcpStreamOpener) error {
			return syncLCPPairs(ctx)
		})
	}
	return nil
}
