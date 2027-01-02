// Design: docs/research/vpp-deployment-reference.md -- VPP BondEthernet and LACP binary API backend
// Overview: ifacevpp.go -- vppBackendImpl, bondMu/bondMembers tracking map
// Related: verify_lacp.go -- verifyLACPPluginTree checks vpp.plugins.lacp for 802.3ad bonds

package ifacevpp

import (
	"fmt"
	"net"
	"slices"
	"strings"

	"go.fd.io/govpp/binapi/bond"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lacp"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

// getActiveVPPStartMethod is the seam ifacevpp uses to read the start method
// of the running VPP Manager. Tests override it directly.
var getActiveVPPStartMethod = vppcomp.GetActiveVPPStartMethod

// ShouldDrainBonds reports whether clean daemon shutdown should gracefully
// detach 802.3ad LACP members from VPP bonds. Only exec-managed VPP stops
// drain (Ze stops VPP too); under systemd, VPP outlives Ze across daemon
// restarts.
func (b *vppBackendImpl) ShouldDrainBonds() bool {
	method, active := getActiveVPPStartMethod()
	return active && method == vppcomp.StartMethodExec
}

// CreateBond creates a VPP BondEthernet interface using bond_create2, refusing
// any kernel-only bond attribute under exact-or-reject.
func (b *vppBackendImpl) CreateBond(spec iface.BondSpec) error {
	if err := iface.ValidateIfaceName(spec.Name); err != nil {
		return fmt.Errorf("ifacevpp: create bond: %w", err)
	}
	if err := validateVPPBondSpec(spec); err != nil {
		return err
	}
	mode, lb, err := mapVPPBondModeAndLB(spec)
	if err != nil {
		return err
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.ensureChannel(); err != nil {
		return err
	}
	if _, exists := b.names.lookupIndex(spec.Name); exists {
		return fmt.Errorf("ifacevpp: bond %q: %w", spec.Name, iface.ErrInterfaceExists)
	}

	req := &bond.BondCreate2{
		Mode: mode,
		Lb:   lb,
		ID:   ^uint32(0),
	}
	reply := &bond.BondCreate2Reply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: BondCreate2 %q: %w", spec.Name, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: BondCreate2 %q retval=%d", spec.Name, reply.Retval)
	}
	idx := reply.SwIfIndex
	vppName := spec.Name
	if details, err := b.dumpBondByIndex(idx); err == nil && details != nil {
		if n := trimCString(details.InterfaceName); n != "" {
			vppName = n
		}
	}
	b.names.Add(spec.Name, uint32(idx), vppName)
	name := spec.Name
	b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		return on.deleteBond(name, verified)
	})
	return b.finishCreateLocked(name, iface.TypeBond, idx)
}

// deleteBond deletes the bond at idx and forgets its members.
func (b *vppBackendImpl) deleteBond(name string, idx interface_types.InterfaceIndex) error {
	r := &bond.BondDeleteReply{}
	if err := b.ch.SendRequest(&bond.BondDelete{SwIfIndex: idx}).ReceiveReply(r); err != nil {
		return fmt.Errorf("ifacevpp: BondDelete %q: %w", name, err)
	}
	if r.Retval != 0 {
		return fmt.Errorf("ifacevpp: BondDelete %q retval=%d", name, r.Retval)
	}
	b.clearBondMembers(name)
	return nil
}

// UpdateBond refuses in-place updates because VPP's bond API has no update
// message; config apply uses detach/reattach or delete/recreate instead.
func (b *vppBackendImpl) UpdateBond(spec iface.BondSpec) error {
	return opererr.New(
		"VPP bond "+spec.Name+" cannot be updated in place",
		"VPP's bond binary API provides no in-place update message for bond parameters",
		"let config reload recreate the bond or remove and re-add interface bond "+spec.Name,
	)
}

// BondAddMember attaches portName to bondName using bond_add_member.
// An interface that currently holds an LCP pair is refused.
func (b *vppBackendImpl) BondAddMember(bondName, portName string, spec iface.BondSpec) error {
	if err := iface.ValidateIfaceName(bondName); err != nil {
		return fmt.Errorf("ifacevpp: bond add member: bond: %w", err)
	}
	if err := iface.ValidateIfaceName(portName); err != nil {
		return fmt.Errorf("ifacevpp: bond add member: port: %w", err)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	portIdx, _, err := b.resolveVerifiedLocked(portName)
	if err != nil {
		return fmt.Errorf("bond member %q: %w", portName, err)
	}
	paired, err := b.hasLCPHost(portName)
	if err != nil {
		return fmt.Errorf("bond member %q: %w", portName, err)
	}
	if paired {
		return opererr.New(
			"cannot add "+portName+" to bond "+bondName+" while "+portName+" holds an LCP host pair",
			"VPP bond members cannot carry a Linux Control Plane shadow pair; mirror the bond instead",
			"remove the LCP pair on "+portName+" before adding it to bond "+bondName,
		)
	}
	bondIdx, _, err := b.resolveVerifiedLocked(bondName)
	if err != nil {
		return fmt.Errorf("bond %q: %w", bondName, err)
	}
	req := &bond.BondAddMember{
		SwIfIndex:     portIdx,
		BondSwIfIndex: bondIdx,
		IsPassive:     spec.LACPMode == iface.BondLACPModePassive,
		IsLongTimeout: spec.LACPRate != iface.BondLACPRateFast,
	}
	reply := &bond.BondAddMemberReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: BondAddMember %q->%q: %w", portName, bondName, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: BondAddMember %q->%q retval=%d", portName, bondName, reply.Retval)
	}
	b.recordBondMember(portName, bondName)
	return nil
}

// BondDelMember detaches portName from its parent VPP bond using bond_detach_member.
func (b *vppBackendImpl) BondDelMember(portName string) error {
	if err := iface.ValidateIfaceName(portName); err != nil {
		return fmt.Errorf("ifacevpp: bond del member: %w", err)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	portIdx, _, err := b.resolveVerifiedLocked(portName)
	if err != nil {
		return fmt.Errorf("bond member %q: %w", portName, err)
	}
	reply := &bond.BondDetachMemberReply{}
	if err := b.ch.SendRequest(&bond.BondDetachMember{SwIfIndex: portIdx}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: BondDetachMember %q: %w", portName, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: BondDetachMember %q retval=%d", portName, reply.Retval)
	}
	b.deleteBondMember(portName)
	return nil
}

func validateVPPBondSpec(spec iface.BondSpec) error {
	name := spec.Name
	if spec.MinLinksSet {
		return vppBondUnsupported(name, "min-links")
	}
	if spec.MinLinks > 0 {
		return vppBondUnsupported(name, "min-links")
	}
	if spec.Primary != "" {
		return vppBondUnsupported(name, "primary")
	}
	if spec.PrimaryReselectSet {
		return vppBondUnsupported(name, "primary-reselect")
	}
	if spec.FailOverMacSet {
		return vppBondUnsupported(name, "fail-over-mac")
	}
	if spec.MiimonSet {
		return vppBondUnsupported(name, "miimon")
	}
	if spec.UpDelaySet {
		return vppBondUnsupported(name, "up-delay")
	}
	if spec.DownDelaySet {
		return vppBondUnsupported(name, "down-delay")
	}
	if spec.LACPSystemPrioritySet {
		return vppBondUnsupported(name, "lacp system-priority")
	}
	if spec.LACPSelectSet {
		return vppBondUnsupported(name, "lacp select")
	}
	return nil
}

func vppBondUnsupported(bondName, leaf string) error {
	return opererr.New(
		"interface bond "+bondName+" "+leaf+" is not supported on backend vpp",
		"VPP's bond_create2 and bond_add_member APIs expose no field for "+leaf,
		"remove "+leaf+" from interface bond "+bondName+" or use backend kernel",
	)
}

func mapVPPBondModeAndLB(spec iface.BondSpec) (bond.BondMode, bond.BondLbAlgo, error) {
	mode := spec.Mode
	if mode == iface.BondModeUnspecified {
		mode = iface.BondMode8023AD
	}
	switch mode {
	case iface.BondMode8023AD:
		lb, err := mapVPPHashPolicy(spec.Name, spec.HashPolicy)
		return bond.BOND_API_MODE_LACP, lb, err
	case iface.BondModeBalanceXOR:
		lb, err := mapVPPHashPolicy(spec.Name, spec.HashPolicy)
		return bond.BOND_API_MODE_XOR, lb, err
	// These modes hash nothing. VPP picks their load balance itself, and refuses the values that
	// name it (RR, BC and AB) with "Invalid argument".
	case iface.BondModeActiveBackup:
		return bond.BOND_API_MODE_ACTIVE_BACKUP, bond.BOND_API_LB_ALGO_L2, nil
	case iface.BondModeBroadcast:
		return bond.BOND_API_MODE_BROADCAST, bond.BOND_API_LB_ALGO_L2, nil
	case iface.BondModeBalanceRR:
		return bond.BOND_API_MODE_ROUND_ROBIN, bond.BOND_API_LB_ALGO_L2, nil
	case iface.BondModeUnspecified:
		return 0, 0, fmt.Errorf("ifacevpp: bond %q: mode is unspecified", spec.Name)
	default:
		return 0, 0, fmt.Errorf("ifacevpp: bond %q: unsupported mode %q", spec.Name, mode.String())
	}
}

func mapVPPHashPolicy(bondName string, policy iface.BondHashPolicy) (bond.BondLbAlgo, error) {
	switch policy {
	case iface.BondHashPolicyUnspecified, iface.BondHashPolicyLayer23:
		return bond.BOND_API_LB_ALGO_L23, nil
	case iface.BondHashPolicyLayer2:
		return bond.BOND_API_LB_ALGO_L2, nil
	case iface.BondHashPolicyLayer34:
		return bond.BOND_API_LB_ALGO_L34, nil
	case iface.BondHashPolicyEncap23, iface.BondHashPolicyEncap34, iface.BondHashPolicyVLANSrcMAC:
		return 0, vppBondUnsupported(bondName, "hash-policy "+policy.String())
	default:
		return 0, fmt.Errorf("ifacevpp: bond %q: unsupported hash-policy %q", bondName, policy.String())
	}
}

func (b *vppBackendImpl) recordBondMember(portName, bondName string) {
	b.bondMu.Lock()
	defer b.bondMu.Unlock()
	if b.bondMembers == nil {
		b.bondMembers = make(map[string]string)
	}
	b.bondMembers[portName] = bondName
}

func (b *vppBackendImpl) deleteBondMember(portName string) {
	b.bondMu.Lock()
	defer b.bondMu.Unlock()
	delete(b.bondMembers, portName)
}

func (b *vppBackendImpl) clearBondMembers(bondName string) {
	b.bondMu.Lock()
	defer b.bondMu.Unlock()
	for port, owner := range b.bondMembers {
		if owner == bondName {
			delete(b.bondMembers, port)
		}
	}
}

func (b *vppBackendImpl) bondMemberOwner(name string) (string, bool) {
	b.bondMu.Lock()
	defer b.bondMu.Unlock()
	owner, ok := b.bondMembers[name]
	return owner, ok
}

// fillBondMaster sets info.MasterIndex when this interface is a recorded member
// of a VPP bond. adoptKept, fillBondInfos, and BondAddMember keep bondMembers
// current, so GetLink and GetInterface report bond membership without an extra
// VPP round-trip, letting portInBond skip already-enslaved members on restart.
func (b *vppBackendImpl) fillBondMaster(info *iface.InterfaceInfo) {
	if info.MasterIndex != 0 {
		return
	}
	portName := info.Name
	if zeName, ok := b.names.lookupName(uint32(info.Index)); ok && zeName != "" {
		portName = zeName
	}
	bondName, ok := b.bondMemberOwner(portName)
	if !ok && portName != info.Name {
		bondName, ok = b.bondMemberOwner(info.Name)
	}
	if !ok {
		return
	}
	bondIdx, known := b.names.lookupIndex(bondName)
	if !known {
		bondIdx, known = b.names.lookupNativeIndex(bondName)
	}
	if known {
		info.MasterIndex = int(bondIdx)
	}
}

func (b *vppBackendImpl) refuseIfBondMember(name, role string) error {
	if owner, ok := b.bondMemberOwner(name); ok {
		return opererr.New(
			"cannot attach "+role+" to "+name+" while it is a member of bond "+owner,
			"enslaved VPP bond members cannot hold independent "+role+" roles",
			"attach "+role+" to bond "+owner+" instead, or remove "+name+" from bond "+owner,
		)
	}
	return nil
}

// hasLCPHost reports whether VPP holds an LCP pair on the interface called name,
// whoever made it. VPP takes no bond member that has one.
func (b *vppBackendImpl) hasLCPHost(name string) (bool, error) {
	if err := b.readPairsOnce(); err != nil {
		return false, err
	}
	_, paired := b.lcpHost(name)
	return paired, nil
}

func (b *vppBackendImpl) dumpBonds() ([]bond.SwBondInterfaceDetails, error) {
	ctx := b.ch.SendMultiRequest(&bond.SwBondInterfaceDump{SwIfIndex: allSwIfIndex})
	var out []bond.SwBondInterfaceDetails
	for {
		d := &bond.SwBondInterfaceDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwBondInterfaceDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, *d)
	}
	return out, nil
}

func (b *vppBackendImpl) dumpBondByIndex(idx interface_types.InterfaceIndex) (*bond.SwBondInterfaceDetails, error) {
	ctx := b.ch.SendMultiRequest(&bond.SwBondInterfaceDump{SwIfIndex: idx})
	var found *bond.SwBondInterfaceDetails
	for {
		d := &bond.SwBondInterfaceDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwBondInterfaceDump(%d): %w", idx, err)
		}
		if last {
			break
		}
		if d.SwIfIndex == idx {
			copyDetail := *d
			found = &copyDetail
		}
	}
	return found, nil
}

func (b *vppBackendImpl) dumpBondMembers(bondIdx interface_types.InterfaceIndex) ([]bond.SwMemberInterfaceDetails, error) {
	ctx := b.ch.SendMultiRequest(&bond.SwMemberInterfaceDump{SwIfIndex: bondIdx})
	var out []bond.SwMemberInterfaceDetails
	for {
		d := &bond.SwMemberInterfaceDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwMemberInterfaceDump(%d): %w", bondIdx, err)
		}
		if last {
			break
		}
		out = append(out, *d)
	}
	return out, nil
}

func (b *vppBackendImpl) dumpLACPDetails() ([]lacp.SwInterfaceLacpDetails, error) {
	ctx := b.ch.SendMultiRequest(&lacp.SwInterfaceLacpDump{})
	var out []lacp.SwInterfaceLacpDetails
	for {
		d := &lacp.SwInterfaceLacpDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwInterfaceLacpDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, *d)
	}
	return out, nil
}

// fillBondInfos enriches any bond InterfaceInfo rows in infos with VPP bond
// mode/lb metadata, member lists, and (for 802.3ad bonds) LACP state read
// from sw_interface_lacp_dump.
func (b *vppBackendImpl) fillBondInfos(infos []iface.InterfaceInfo) {
	hasBond := false
	indexToRow := make(map[int]int, len(infos))
	for i := range infos {
		indexToRow[infos[i].Index] = i
		if infos[i].Type == iface.TypeBond {
			hasBond = true
		}
	}
	if !hasBond {
		return
	}
	bonds, err := b.dumpBonds()
	if err != nil {
		logger().Warn("ifacevpp: could not dump bond interfaces", "err", err, "code", iface.CodeDoctorIfaceStateUnread)
		return
	}
	if len(bonds) == 0 {
		return
	}
	needLACP := false
	for i := range bonds {
		if bonds[i].Mode == bond.BOND_API_MODE_LACP {
			needLACP = true
			break
		}
	}
	var lacpByIdx map[uint32]lacp.SwInterfaceLacpDetails
	lacpUnread := false
	if needLACP {
		if lacpRows, lErr := b.dumpLACPDetails(); lErr != nil {
			lacpUnread = true
			logger().Warn("ifacevpp: could not dump LACP state", "err", lErr, "code", iface.CodeDoctorIfaceStateUnread)
		} else {
			lacpByIdx = make(map[uint32]lacp.SwInterfaceLacpDetails, len(lacpRows))
			for i := range lacpRows {
				lacpByIdx[uint32(lacpRows[i].SwIfIndex)] = lacpRows[i]
			}
		}
	}
	for i := range bonds {
		bd := &bonds[i]
		rowIdx, ok := indexToRow[int(bd.SwIfIndex)]
		if !ok {
			continue
		}
		bi := &iface.BondInfo{
			Mode:       vppBondModeString(bd.Mode),
			HashPolicy: vppBondLBString(bd.Lb),
			// Without its LACP state, a member of an 802.3ad bond would read as active.
			MembersUnread: lacpUnread && bd.Mode == bond.BOND_API_MODE_LACP,
		}
		bondName := infos[rowIdx].Name
		if zeName, found := b.names.lookupName(uint32(bd.SwIfIndex)); found && zeName != "" {
			bondName = zeName
		}
		members, mErr := b.dumpBondMembers(bd.SwIfIndex)
		if mErr != nil {
			bi.MembersUnread = true
			logger().Warn("ifacevpp: could not dump bond members", "bond", bondName, "err", mErr, "code", iface.CodeDoctorIfaceStateUnread)
		} else {
			for j := range members {
				m := &members[j]
				memberName := trimCString(m.InterfaceName)
				if zeName, found := b.names.lookupName(uint32(m.SwIfIndex)); found && zeName != "" {
					memberName = zeName
				}
				if mRow, found := indexToRow[int(m.SwIfIndex)]; found {
					infos[mRow].MasterIndex = int(bd.SwIfIndex)
				}
				if memberName != "" {
					b.recordBondMember(memberName, bondName)
				}
				mi := iface.BondMemberInfo{
					Name:  memberName,
					State: "active",
				}
				if bd.Mode == bond.BOND_API_MODE_LACP {
					if m.IsLongTimeout {
						bi.LACPRate = "slow"
					} else {
						bi.LACPRate = "fast"
					}
					if m.IsPassive {
						bi.LACPMode = "passive"
					} else {
						bi.LACPMode = "active"
					}
				}
				if ld, found := lacpByIdx[uint32(m.SwIfIndex)]; found {
					mi.ActorSystemID = net.HardwareAddr(ld.ActorSystem[:]).String()
					mi.PartnerSystemID = net.HardwareAddr(ld.PartnerSystem[:]).String()
					mi.ActorKey = ld.ActorKey
					mi.PartnerKey = ld.PartnerKey
					mi.ActorState = iface.FormatLACPPortState(uint16(ld.ActorState))
					mi.PartnerState = iface.FormatLACPPortState(uint16(ld.PartnerState))
					if ld.ActorState&0x30 != 0x30 {
						mi.State = "standby"
					}
				}
				bi.Members = append(bi.Members, mi)
			}
			slices.SortFunc(bi.Members, func(a, c iface.BondMemberInfo) int {
				return strings.Compare(a.Name, c.Name)
			})
		}
		infos[rowIdx].Bond = bi
	}
}

func vppBondModeString(mode bond.BondMode) string {
	switch mode {
	case bond.BOND_API_MODE_LACP:
		return mode8023AD
	case bond.BOND_API_MODE_ACTIVE_BACKUP:
		return "active-backup"
	case bond.BOND_API_MODE_XOR:
		return "balance-xor"
	case bond.BOND_API_MODE_BROADCAST:
		return "broadcast"
	case bond.BOND_API_MODE_ROUND_ROBIN:
		return "balance-rr"
	default:
		return mode.String()
	}
}

func vppBondLBString(lb bond.BondLbAlgo) string {
	switch lb {
	case bond.BOND_API_LB_ALGO_L2:
		return "layer2"
	case bond.BOND_API_LB_ALGO_L23:
		return "layer2+3"
	case bond.BOND_API_LB_ALGO_L34:
		return "layer3+4"
	case bond.BOND_API_LB_ALGO_RR:
		return "round-robin"
	case bond.BOND_API_LB_ALGO_BC:
		return "broadcast"
	case bond.BOND_API_LB_ALGO_AB:
		return "active-backup"
	default:
		return lb.String()
	}
}
